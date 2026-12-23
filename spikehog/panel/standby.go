package panel

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	standbyFileName  = "standby.json"
	standbySyncEvery = 5 * time.Minute
	standbyTimeout   = 20 * time.Second
	// defaultPrimaryPort is the panel's HTTPS port (SPIKEHOG_PANEL_TLS_LISTEN's default).
	defaultPrimaryPort = "8443"
	// maxSyncBytes is a backup document plus its envelope.
	maxSyncBytes = maxBackupBytes + 4<<10
	// clockSkewShown: schedules and overrides follow the clock, so a larger difference is shown.
	clockSkewShown = time.Minute

	standbyActorPrefix = "standby sync from "
)

// The reasons a pairing or a sync fails, as the API's error codes.
const (
	codePrimaryUnreachable = "primary_unreachable"
	codePrimaryNotSpikehog = "primary_not_spikehog"
	codePrimaryChanged     = "primary_changed"
	codePrimaryBadToken    = "primary_bad_token"
	codePrimaryWrongScope  = "primary_wrong_scope"
	codePrimaryFailed      = "primary_failed"
	codeSyncRefused        = "sync_refused"
	codeStandbySelf        = "standby_self"
	codeStandbyManaged     = "standby_managed"
)

var (
	ErrBadPrimaryAddress = errors.New("the primary's address is an IP address or local name, with a port if not 8443")
	ErrBadSyncToken      = errors.New("not an access token")
	ErrBadFingerprint    = errors.New("not a certificate fingerprint")
	ErrNotStandby        = errors.New("this spikehog is not a standby")
	// ErrStandbyManaged is a change to what a standby copies from its primary.
	ErrStandbyManaged = errors.New("this spikehog is a standby: change it on the primary")

	errPinMismatch = errors.New("the primary's certificate authority is not the one paired with")
)

// SyncError is a pairing or sync that failed for a reason the user can act on; Code is the API's error code.
type SyncError struct {
	Code string
	Err  error
}

func (e *SyncError) Error() string { return e.Code + ": " + e.Err.Error() }
func (e *SyncError) Unwrap() error { return e.Err }

func syncErr(code string, err error) error { return &SyncError{Code: code, Err: err} }

// standbyConfig is standby.json: the primary this spikehog copies, with its token (a secret) and pinned CA.
type standbyConfig struct {
	Primary     string    `json:"primary"`
	Token       string    `json:"token"`
	Fingerprint string    `json:"fingerprint"`
	PairedAt    time.Time `json:"pairedAt"`
	// Hash is the last document applied.
	Hash string `json:"hash,omitempty"`
}

// standbyState is how the last syncs went; in memory only.
type standbyState struct {
	LastSync time.Time
	LastTry  time.Time
	Error    string
	Skew     time.Duration
	Release  string
}

// standbyLink is this spikehog's side of being a standby.
type standbyLink struct {
	path string
	// syncMu makes syncs, pairing and unpairing one at a time; mu guards cfg and state for readers.
	syncMu sync.Mutex
	mu     sync.Mutex
	cfg    *standbyConfig
	state  standbyState
}

func loadStandby(panelDir string) (*standbyLink, error) {
	l := &standbyLink{path: filepath.Join(panelDir, standbyFileName)}

	raw, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read %s: %w", standbyFileName, err)
	}

	var cfg standbyConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", standbyFileName, err)
	}

	l.cfg = &cfg

	return l, nil
}

// loadStandbyLogged starts unpaired when standby.json is unreadable: the panel still serves, and pairing
// again writes it anew.
func loadStandbyLogged(panelDir string, log *slog.Logger) *standbyLink {
	l, err := loadStandby(panelDir)
	if err != nil {
		log.Error("loadStandbyLogged: this spikehog starts as no standby", "error", err)

		return &standbyLink{path: filepath.Join(panelDir, standbyFileName)}
	}

	return l
}

// paired returns the primary's address, or "" when this spikehog is not a standby.
func (l *standbyLink) paired() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.cfg == nil {
		return ""
	}

	return l.cfg.Primary
}

func (l *standbyLink) snapshot() (*standbyConfig, standbyState) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.cfg == nil {
		return nil, l.state
	}

	cfg := *l.cfg

	return &cfg, l.state
}

// save writes cfg, or removes the file for nil. Callers hold syncMu.
func (l *standbyLink) save(cfg *standbyConfig) error {
	if cfg == nil {
		if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", standbyFileName, err)
		}
	} else {
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}

		if err := writeFileAtomic(l.path, raw, secretFileMode); err != nil {
			return fmt.Errorf("write %s: %w", standbyFileName, err)
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.cfg, l.state = cfg, standbyState{}

	return nil
}

func (l *standbyLink) recorded(try time.Time, doc *syncDoc, skew time.Duration, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.state.LastTry = try

	if err != nil {
		l.state.Error = codePrimaryFailed
		if se, ok := errors.AsType[*SyncError](err); ok {
			l.state.Error = se.Code
		}

		return
	}

	l.state.LastSync, l.state.Error, l.state.Skew, l.state.Release = try, "", skew, doc.Release
}

// fingerprintPattern: fingerprint's format.
var fingerprintPattern = regexp.MustCompile(`^([0-9A-F]{2}:){31}[0-9A-F]{2}$`)

// Pairing is what the user gives to make this spikehog a standby.
type Pairing struct {
	Address string
	Token   string
	// Fingerprint is the primary's CA as the user confirmed it, from PrimaryFingerprint.
	Fingerprint string
	// Own is this panel's CA fingerprint: a spikehog cannot be its own standby.
	Own string
}

// PrimaryFingerprint is the CA fingerprint of the spikehog at address, for the user to compare before the
// token goes there; own is this panel's.
func (o *Ops) PrimaryFingerprint(ctx context.Context, address, own string) (string, error) {
	primary, err := primaryAddress(address, o.cfg.AllowedHosts)
	if err != nil {
		return "", err
	}

	fp, err := primaryCA(ctx, primary)
	if err != nil {
		return "", err
	}

	if fp == own {
		return "", syncErr(codeStandbySelf, errors.New("that address is this spikehog"))
	}

	return fp, nil
}

// PairStandby makes this spikehog a standby of the primary at p.Address, once its first sync works. The CA
// p.Fingerprint names is pinned: the token goes to no one else.
func (o *Ops) PairStandby(ctx context.Context, p Pairing) error {
	primary, err := primaryAddress(p.Address, o.cfg.AllowedHosts)
	if err != nil {
		return err
	}

	if !strings.HasPrefix(p.Token, TokenPrefix) || strings.ContainsAny(p.Token, " \t\r\n") {
		return ErrBadSyncToken
	}

	if !fingerprintPattern.MatchString(p.Fingerprint) {
		return ErrBadFingerprint
	}

	if p.Own == p.Fingerprint {
		return syncErr(codeStandbySelf, errors.New("that address is this spikehog"))
	}

	o.standby.syncMu.Lock()
	defer o.standby.syncMu.Unlock()

	cfg := &standbyConfig{Primary: primary, Token: p.Token, Fingerprint: p.Fingerprint, PairedAt: time.Now().UTC()}

	if err := o.syncOnce(ctx, cfg); err != nil {
		return err
	}

	o.log.Info("Ops.PairStandby: this spikehog is now a standby", "primary", primary)

	return nil
}

// UnpairStandby makes this spikehog stand alone again; what it copied stays.
func (o *Ops) UnpairStandby() error {
	o.standby.syncMu.Lock()
	defer o.standby.syncMu.Unlock()

	if o.standby.paired() == "" {
		return ErrNotStandby
	}

	if err := o.standby.save(nil); err != nil {
		return err
	}

	o.log.Info("Ops.UnpairStandby: this spikehog stands alone again")

	return nil
}

// SyncStandby copies the primary's document now; a standby does it every standbySyncEvery by itself.
func (o *Ops) SyncStandby(ctx context.Context) error {
	o.standby.syncMu.Lock()
	defer o.standby.syncMu.Unlock()

	cfg, _ := o.standby.snapshot()
	if cfg == nil {
		return ErrNotStandby
	}

	return o.syncOnce(ctx, cfg)
}

// syncOnce fetches the document and applies it when it changed, then saves cfg with its hash. Callers hold
// syncMu.
func (o *Ops) syncOnce(ctx context.Context, cfg *standbyConfig) error {
	start := time.Now()

	doc, err := fetchSyncDoc(ctx, cfg, o.release)
	if err == nil && doc.Hash != cfg.Hash {
		err = o.applySyncDoc(doc, cfg.Primary)
		if err == nil {
			next := *cfg
			next.Hash = doc.Hash
			err = o.standby.save(&next)
		}
	}

	if err != nil {
		o.log.Warn("Ops.syncOnce: the standby did not sync", "primary", cfg.Primary, "error", err)
	}

	end := time.Now()
	skew := doc.At.Sub(start.Add(end.Sub(start) / 2)).Round(time.Second)
	o.standby.recorded(end.UTC(), &doc, skew, err)

	return err
}

// applySyncDoc restores the primary's document as a mirror: what the primary does not have, the standby
// loses. Preferences stay this panel's own, since they change no filtering.
func (o *Ops) applySyncDoc(doc syncDoc, primary string) error {
	b := doc.Backup
	b.Preferences = nil

	_, err := o.restore(b, restoreOptions{actor: standbyActorPrefix + primary, mirror: true})
	if ref, ok := errors.AsType[*BackupRefusedError](err); ok {
		return syncErr(codeSyncRefused, ref)
	}

	return err
}

// watchStandby syncs while this spikehog is a standby.
func (o *Ops) watchStandby(ctx context.Context) {
	ticker := time.NewTicker(standbySyncEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if err := o.SyncStandby(ctx); err != nil && !errors.Is(err, ErrNotStandby) && ctx.Err() == nil {
			o.log.Debug("Ops.watchStandby: will try again", "error", err)
		}
	}
}

// primaryAddress turns what the user typed into host:port: an IP address of this network or a local name
// (the names the panel itself answers to), never a public host the request could be pointed at.
func primaryAddress(in string, allowed []string) (string, error) {
	s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(in), "https://"), "/")
	if s == "" || strings.ContainsAny(s, "/?#@ ") {
		return "", ErrBadPrimaryAddress
	}

	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = strings.Trim(s, "[]"), defaultPrimaryPort
	}

	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", ErrBadPrimaryAddress
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		if !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			return "", ErrBadPrimaryAddress
		}

		return net.JoinHostPort(ip.String(), port), nil
	}

	if strings.Contains(host, ":") || !hostAllowed(host, allowed) {
		return "", ErrBadPrimaryAddress
	}

	return net.JoinHostPort(strings.ToLower(host), port), nil
}

// primaryCA connects to the primary's HTTPS and returns the fingerprint of the CA its certificate comes from.
// Trust starts here: the user compares it with the one the primary's settings show.
func primaryCA(ctx context.Context, primary string) (string, error) {
	var fp string

	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		// the chain is checked below against its own CA, which is then pinned; no public CA issues it
		InsecureSkipVerify: true, //nolint:gosec // VerifyConnection checks the chain against the CA it names
		VerifyConnection: func(cs tls.ConnectionState) error {
			chain := cs.PeerCertificates
			if len(chain) < 2 || !chain[len(chain)-1].IsCA {
				return errors.New("no certificate authority in the chain")
			}

			fp = fingerprint(chain[len(chain)-1].Raw)

			return verifyPinned(chain, fp)
		},
	}

	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: standbyTimeout}, Config: cfg}

	conn, err := dialer.DialContext(ctx, "tcp", primary)
	if err != nil {
		if _, ok := errors.AsType[*net.OpError](err); ok && fp == "" {
			return "", syncErr(codePrimaryUnreachable, err)
		}

		return "", syncErr(codePrimaryNotSpikehog, err)
	}

	_ = conn.Close()

	return fp, nil
}

// verifyPinned checks that the leaf comes from the CA with fingerprint fp, which the chain must carry.
// Host names are not checked: that CA belongs to the one primary.
func verifyPinned(chain []*x509.Certificate, fp string) error {
	if len(chain) < 2 {
		return errPinMismatch
	}

	roots, pinned := x509.NewCertPool(), false

	for _, c := range chain[1:] {
		if fingerprint(c.Raw) == fp {
			roots.AddCert(c)
			pinned = true
		}
	}

	if !pinned {
		return errPinMismatch
	}

	_, err := chain[0].Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})

	return err
}

// pinnedClient talks to the primary over HTTPS, trusting only its pinned CA.
func pinnedClient(fp string) *http.Client {
	return &http.Client{
		Timeout: standbyTimeout,
		Transport: &http.Transport{
			Proxy:             nil, // the primary is in this network
			DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				// trust is the pinned CA alone, checked in VerifyConnection; host names are not part of it
				InsecureSkipVerify: true, //nolint:gosec // VerifyConnection checks the chain against the pinned CA
				VerifyConnection: func(cs tls.ConnectionState) error {
					return verifyPinned(cs.PeerCertificates, fp)
				},
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// fetchSyncDoc asks the primary for its document.
func fetchSyncDoc(ctx context.Context, cfg *standbyConfig, release string) (syncDoc, error) {
	u := "https://" + cfg.Primary + "/api" + syncPath + "?" +
		url.Values{syncFormatParam: {strconv.Itoa(backupVersion)}}.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return syncDoc{}, err
	}

	host, _ := os.Hostname()
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set(syncNameHeader, cleanLabel(host, maxNodeName))
	req.Header.Set(syncReleaseHeader, release)

	resp, err := pinnedClient(cfg.Fingerprint).Do(req)
	if err != nil {
		if errors.Is(err, errPinMismatch) {
			return syncDoc{}, syncErr(codePrimaryChanged, err)
		}

		return syncDoc{}, syncErr(codePrimaryUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSyncBytes+1))
	if err != nil {
		return syncDoc{}, syncErr(codePrimaryUnreachable, err)
	}

	if err := syncStatusError(resp.StatusCode); err != nil {
		return syncDoc{}, err
	}

	return parseSyncDoc(body)
}

func syncStatusError(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return syncErr(codePrimaryBadToken, errors.New("the primary does not know the token"))
	case http.StatusForbidden:
		return syncErr(codePrimaryWrongScope, errors.New("the token's scope is not sync"))
	case http.StatusConflict, http.StatusNotFound: // a release before standbys answers 404
		return syncErr(codeSyncVersion, errors.New("the primary runs another backup version"))
	default:
		return syncErr(codePrimaryFailed, fmt.Errorf("the primary answered %d", status))
	}
}

// parseSyncDoc reads the document; its backup strictly, like a file restored by hand.
func parseSyncDoc(body []byte) (syncDoc, error) {
	if len(body) > maxSyncBytes {
		return syncDoc{}, syncErr(codePrimaryFailed, errors.New("the document is too large"))
	}

	var envelope struct {
		Hash    string          `json:"hash"`
		At      time.Time       `json:"at"`
		Release string          `json:"release"`
		Backup  json.RawMessage `json:"backup"`
	}

	if err := json.Unmarshal(body, &envelope); err != nil || envelope.Hash == "" {
		return syncDoc{}, syncErr(codePrimaryNotSpikehog, errors.New("not a sync document"))
	}

	doc := syncDoc{Hash: envelope.Hash, At: envelope.At, Release: cleanLabel(envelope.Release, maxReleaseLen)}

	dec := json.NewDecoder(bytes.NewReader(envelope.Backup))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&doc.Backup); err != nil {
		return syncDoc{}, syncErr(codeSyncVersion, fmt.Errorf("the backup in it: %w", err))
	}

	if doc.Backup.Version != backupVersion {
		return syncDoc{}, syncErr(codeSyncVersion, errors.New("the primary runs another backup version"))
	}

	return doc, nil
}
