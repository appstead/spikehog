package panel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

const (
	backupFormat = "spikehog-backup"
	// backupVersion 2 added the quarantine mode and device overrides; a restore still reads version 1.
	backupVersion = 2
	// maxBackupBytes fits maxRules rules and maxDevices devices with room to spare.
	maxBackupBytes = 4 << 20

	codeBadBackup = "bad_backup"
)

// backupFile is what the panel keeps that a new install cannot find again by itself. The password is
// not in it. On restore a missing field keeps what is there; an empty one empties it.
type backupFile struct {
	Format    string    `json:"format"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt,omitzero"`
	// Rules are the panel's own rules; config/'s stay where they are.
	Rules []backupRule `json:"rules"`
	// Devices are those the user named, typed or gave a profile; a restore adds or updates them.
	Devices []BackupDevice `json:"devices"`
	// Settings are the panel's settings for the DNS server, as PUT /api/settings takes them; {} is
	// config.yml's.
	Settings    *settingsChange `json:"settings"`
	Preferences *Preferences    `json:"preferences"`
	// Quarantine is what new devices get; nil keeps this machine's.
	Quarantine *QuarantineMode `json:"quarantine,omitempty"`
}

type backupRule struct {
	Domain  string     `json:"domain"`
	Action  RuleAction `json:"action"`
	AddedAt time.Time  `json:"addedAt,omitzero"`
}

type restoreResult struct {
	Rules    int  `json:"rules"`
	Devices  int  `json:"devices"`
	Settings bool `json:"settings"`
}

// handleBackup serves GET /api/backup as a file to download.
func (s *Server) handleBackup(w http.ResponseWriter, _ *http.Request) {
	b, err := s.Backup(time.Now())
	if err != nil {
		s.serverError(w, "make the backup", err)

		return
	}

	body, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		s.serverError(w, "encode the backup", err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition",
		`attachment; filename="spikehog-backup-`+b.CreatedAt.Format(time.DateOnly)+`.json"`)
	_, _ = w.Write(body)
}

// Backup is what the panel keeps that a new install cannot find again by itself.
func (o *Ops) Backup(now time.Time) (backupFile, error) {
	b := backupFile{
		Format: backupFormat, Version: backupVersion, CreatedAt: now.UTC(),
		Rules: []backupRule{}, Devices: o.devices.Customized(), Settings: &settingsChange{},
	}

	for _, r := range o.rules.Stored() {
		b.Rules = append(b.Rules, backupRule{Domain: r.Domain, Action: r.Action, AddedAt: r.AddedAt})
	}

	if b.Devices == nil {
		b.Devices = []BackupDevice{}
	}

	raw, err := blockyconf.ReadSettings(o.settings.paths)
	if err != nil {
		return b, fmt.Errorf("read settings: %w", err)
	}

	if st, err := blockyconf.ParseSettings(raw); err != nil {
		o.log.Warn("Ops.Backup: the saved settings are invalid and are left out", "error", err)
	} else {
		b.Settings = changeFromSettings(st)
	}

	prefs, err := o.prefs.Get()
	if err != nil {
		return b, fmt.Errorf("read preferences: %w", err)
	}

	b.Preferences = &prefs

	q := o.devices.Quarantine()
	b.Quarantine = &q

	return b, nil
}

// hash identifies what a backup would change: the times in it move without anything else changing.
func (b backupFile) hash() (string, error) {
	b.CreatedAt = time.Time{}
	b.Devices = slices.Clone(b.Devices)

	for i, d := range b.Devices {
		addrs := make(map[string]time.Time, len(d.Addresses))
		for a := range d.Addresses {
			addrs[a] = time.Time{}
		}

		b.Devices[i].Addresses, b.Devices[i].FirstSeen, b.Devices[i].LastSeen = addrs, time.Time{}, time.Time{}
	}

	raw, err := json.Marshal(b)
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:]), nil
}

// changeFromSettings spells settings the way PUT /api/settings takes them.
func changeFromSettings(st blockyconf.Settings) *settingsChange {
	c := &settingsChange{
		Rebinding: st.Rebinding, Prefetching: st.Prefetching, LogRetentionDays: st.LogRetentionDays,
	}

	if len(st.Upstreams) > 0 {
		parsed := make([]string, 0, len(st.Upstreams))
		for _, u := range st.Upstreams {
			if p, err := config.ParseUpstream(u); err == nil {
				parsed = append(parsed, p.String())
			}
		}

		provider := providerOf(parsed)
		c.Provider = &provider

		if provider == ProviderCustom {
			c.Servers = st.Upstreams
		}
	}

	if st.BlockType != "" {
		c.BlockType = &st.BlockType
	}

	if st.RefreshPeriod != nil {
		sec := int(*st.RefreshPeriod / time.Second)
		c.RefreshPeriodSec = &sec
	}

	if st.DefaultGroups != nil {
		c.BlockBypass = new(slices.Contains(st.DefaultGroups, dohGroup))
	}

	if level := nrdOfSettings(st); level != "" {
		c.NRD = &level
	}

	if len(st.LocalNames) > 0 {
		suffix, names := localNamesOf(st)
		c.LocalSuffix, c.LocalNames = &suffix, &names
	}

	return c
}

// BackupRefusedError is a backup the panel will not put in place; Code is the API's error code.
type BackupRefusedError struct {
	Code   string
	Reason string
}

func (e *BackupRefusedError) Error() string { return e.Reason }

func refused(code, reason string) error { return &BackupRefusedError{Code: code, Reason: reason} }

// handleRestore serves POST /api/backup: puts a backup in place.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	b, ok := readBackup(w, r)
	if !ok {
		return
	}

	res, err := s.Restore(b, clientAddr(r))
	if ref, ok := errors.AsType[*BackupRefusedError](err); ok {
		writeError(w, http.StatusUnprocessableEntity, ref.Code, ref.Reason)

		return
	}

	if err != nil {
		s.serverError(w, "restore the backup", err)

		return
	}

	writeJSON(w, http.StatusOK, res)
}

// Restore puts a backup in place. Everything is checked before anything is written, so only a disk failure
// can leave it half done.
func (o *Ops) Restore(b backupFile, actor string) (restoreResult, error) {
	return o.restore(b, restoreOptions{actor: actor})
}

type restoreOptions struct {
	actor string
	// mirror: devices the backup leaves out lose their settings, so a standby filters as its primary does.
	mirror bool
}

func (o *Ops) restore(b backupFile, opts restoreOptions) (restoreResult, error) {
	if err := checkBackup(b); err != nil {
		return restoreResult{}, err
	}

	o.settings.mu.Lock()
	defer o.settings.mu.Unlock()

	settings, settingsChanged, err := o.restoredSettings(b.Settings)
	if err != nil {
		return restoreResult{}, err
	}

	if err := o.restoreRules(b.Rules); err != nil {
		return restoreResult{}, err
	}

	if _, err := o.devices.Import(b.Devices, opts.mirror); err != nil {
		return restoreResult{}, fmt.Errorf("restore devices: %w", err)
	}

	if b.Quarantine != nil {
		if err := o.devices.SetQuarantine(*b.Quarantine); err != nil {
			return restoreResult{}, fmt.Errorf("restore the quarantine mode: %w", err)
		}
	}

	if settingsChanged {
		if err := writeFileAtomic(o.settings.paths.Settings(), settings, secretFileMode); err != nil {
			return restoreResult{}, fmt.Errorf("restore settings: %w", err)
		}

		o.settingsSaved()
	}

	if err := o.restorePreferences(b.Preferences); err != nil {
		return restoreResult{}, err
	}

	if _, err := o.syncProfiles(); err != nil {
		return restoreResult{}, fmt.Errorf("write profiles: %w", err)
	}

	// the background sync tries again within a minute; the devices are restored either way
	if _, err := o.syncCategoriesLocked(); err != nil {
		o.log.Error("Ops.Restore: giving the DNS server the categories failed", "error", err)
	}

	o.log.Info("backup restored", "rules", len(b.Rules), "devices", len(b.Devices),
		"settingsChanged", settingsChanged, "client", opts.actor)

	return restoreResult{Rules: len(b.Rules), Devices: len(b.Devices), Settings: settingsChanged}, nil
}

// restorePreferences keeps this machine's HTTPS choices: they depend on its own CA being trusted.
func (o *Ops) restorePreferences(p *Preferences) error {
	if p == nil {
		return nil
	}

	restored := *p

	cur, err := o.prefs.Get()
	if err != nil { // HTTPS only stays off: the side that cannot lock anyone out
		o.log.Warn("Ops.Restore: current preferences unreadable; HTTPS only is off", "error", err)
	}

	restored.HTTPSOnly, restored.HSTS = cur.HTTPSOnly, cur.HSTS
	if !validLanguage(restored.Language) {
		restored.Language = cur.Language
	}

	if err := o.prefs.Set(restored); err != nil {
		return fmt.Errorf("restore preferences: %w", err)
	}

	return nil
}

// readBackup decodes a backup from a request.
func readBackup(w http.ResponseWriter, r *http.Request) (backupFile, bool) {
	var b backupFile

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBackupBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&b); err != nil {
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the backup is too large")

			return b, false
		}

		writeError(w, http.StatusUnprocessableEntity, codeBadBackup, "not a spikehog backup")

		return b, false
	}

	return b, true
}

// checkBackup checks what can be checked without the stores.
func checkBackup(b backupFile) error {
	if b.Format != backupFormat || b.Version < 1 || b.Version > backupVersion {
		return refused(codeBadBackup, "not a spikehog backup of a known version")
	}

	if err := checkBackupDevices(b.Devices); err != nil {
		return refused(codeBadBackup, err.Error())
	}

	if b.Quarantine != nil && !b.Quarantine.valid() {
		return refused(codeBadBackup, "unknown quarantine mode")
	}

	return nil
}

// checkBackupDevices says what is wrong with devices from a file, before anything is written.
func checkBackupDevices(devs []BackupDevice) error {
	if len(devs) > maxDevices {
		return errors.New("too many devices")
	}

	for _, d := range devs {
		if _, err := d.stored(); err != nil {
			return fmt.Errorf("device: %w", err)
		}
	}

	return nil
}

// restoredSettings checks the backup's settings with Blocky's loader. changed is false when there are
// none, or they are what is saved: then the DNS server need not restart. Callers hold o.settings.mu.
func (o *Ops) restoredSettings(change *settingsChange) ([]byte, bool, error) {
	if change == nil {
		return nil, false, nil
	}

	// a restore replaces the saved settings, so its change applies to config.yml alone
	base, _ := o.loadWith(nil)

	next, code, err := applyChange(baseOf(nil, base), *change)
	if err != nil {
		return nil, false, refused(code, "settings: "+err.Error())
	}

	if _, err := o.loadWith(next); err != nil {
		o.log.Warn("Ops.Restore: Blocky would reject the backup's settings", "error", err)

		return nil, false, refused(codeBadSettings, "the DNS server cannot run with these settings")
	}

	current, err := blockyconf.ReadSettings(o.settings.paths)
	if err != nil {
		return nil, false, fmt.Errorf("read settings: %w", err)
	}

	return next, !bytes.Equal(current, next), nil
}

// restoreRules replaces the panel's rules unless the backup has none listed.
func (o *Ops) restoreRules(in []backupRule) error {
	if in == nil {
		return nil
	}

	rules := make([]Rule, 0, len(in))
	for _, r := range in {
		rules = append(rules, Rule{Domain: r.Domain, Action: r.Action, AddedAt: r.AddedAt})
	}

	err := o.rules.Replace(rules)

	switch {
	case errors.Is(err, ErrBadDomain), errors.Is(err, ErrTooBroad), errors.Is(err, ErrTooManyRules),
		errors.Is(err, errUnknownAction):
		return refused(codeBadBackup, "rule: "+err.Error())
	case err != nil:
		return fmt.Errorf("restore rules: %w", err)
	}

	return nil
}
