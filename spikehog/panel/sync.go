package panel

import (
	"cmp"
	"context"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// A standby spikehog copies its primary's backup document (GET /api/sync) with an access token of scope sync.
const (
	syncPath = "/sync"
	// syncFormatParam is the standby's backup version: nodes of different versions do not sync.
	syncFormatParam   = "format"
	syncNameHeader    = "X-Spikehog-Name"
	syncReleaseHeader = "X-Spikehog-Release"
	maxStandbys       = 4
	maxNodeName       = 64
	maxReleaseLen     = 32

	codeSyncVersion = "sync_version"
	codeWrongScope  = "wrong_scope"
)

// syncDoc is GET /api/sync's answer.
type syncDoc struct {
	// Hash changes only with what a restore would change, so a standby applies a document once.
	Hash string `json:"hash"`
	// At is the primary's clock, for the standby's skew check.
	At      time.Time  `json:"at"`
	Release string     `json:"release"`
	Backup  backupFile `json:"backup"`
}

// standbySeen is a standby as the primary last heard from it.
type standbySeen struct {
	Address  string    `json:"address"`
	Name     string    `json:"name"`
	Release  string    `json:"release"`
	LastSync time.Time `json:"lastSync"`
	// VersionMismatch: it asked with another backup version, so it copies nothing until both are updated.
	VersionMismatch bool `json:"versionMismatch"`
}

// standbyRegistry keeps the standbys in memory: after a restart each shows again at its next sync.
type standbyRegistry struct {
	// dnsPort is where standbys answer DNS: 53, but for tests.
	dnsPort string

	mu   sync.Mutex
	seen map[string]standbySeen
}

func (r *standbyRegistry) record(s standbySeen) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.seen == nil {
		r.seen = map[string]standbySeen{}
	}

	r.seen[s.Address] = s

	for len(r.seen) > maxStandbys {
		oldest := slices.MinFunc(slices.Collect(maps.Values(r.seen)), func(a, b standbySeen) int {
			return a.LastSync.Compare(b.LastSync)
		})
		delete(r.seen, oldest.Address)
	}
}

func (r *standbyRegistry) list() []standbySeen {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := slices.Collect(maps.Values(r.seen))
	slices.SortFunc(out, func(a, b standbySeen) int { return cmp.Compare(a.Address, b.Address) })

	return out
}

// handleSync serves GET /api/sync to a standby: the backup document, for a token of scope sync only.
func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	tok, ok := s.syncToken(w, r)
	if !ok {
		return
	}

	seen := standbySeen{
		Address: clientAddr(r), Name: cleanLabel(r.Header.Get(syncNameHeader), maxNodeName),
		Release: cleanLabel(r.Header.Get(syncReleaseHeader), maxReleaseLen), LastSync: time.Now().UTC(),
	}

	if format, err := strconv.Atoi(r.URL.Query().Get(syncFormatParam)); err != nil || format != backupVersion {
		seen.VersionMismatch = true
		s.standbys.record(seen)
		writeError(w, http.StatusConflict, codeSyncVersion, "the primary and the standby run different backup versions")

		return
	}

	doc, err := s.syncDocument(time.Now())
	if err != nil {
		s.serverError(w, "make the sync document", err)

		return
	}

	s.standbys.record(seen)
	s.log.Debug("Server.handleSync: a standby synced", "client", seen.Address, "token", tok.Name)
	writeJSON(w, http.StatusOK, doc)
}

// syncToken checks the bearer token: wrong ones count against the client like wrong MCP tokens.
func (s *Server) syncToken(w http.ResponseWriter, r *http.Request) (Token, bool) {
	addr := clientAddr(r)

	if wait := s.mcpLimiter.Locked(addr); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Round(time.Second)/time.Second)))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many wrong tokens; try later")

		return Token{}, false
	}

	secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")

	tok, ok := s.tokens.Verify(secret, time.Now())
	if !ok {
		left, _ := s.mcpLimiter.Fail(addr)
		s.log.Warn("Server.syncToken: wrong access token", "client", addr, "attemptsLeft", left)
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid access token is required")

		return Token{}, false
	}

	s.mcpLimiter.Succeed(addr)

	if tok.Scope != ScopeSync {
		writeError(w, http.StatusForbidden, codeWrongScope, "the token's scope is not sync")

		return Token{}, false
	}

	return tok, true
}

func (o *Ops) syncDocument(now time.Time) (syncDoc, error) {
	b, err := o.Backup(now)
	if err != nil {
		return syncDoc{}, err
	}

	hash, err := b.hash()
	if err != nil {
		return syncDoc{}, err
	}

	return syncDoc{Hash: hash, At: now.UTC(), Release: o.release, Backup: b}, nil
}

// standbyStatus is a standby on the primary's overview: whether it still syncs and answers DNS.
type standbyStatus struct {
	standbySeen

	// DNS is whether it answered a DNS query just now.
	DNS bool `json:"dns"`
}

// Standbys are the standbys that synced since the panel started, each asked for a DNS answer now.
func (o *Ops) Standbys(ctx context.Context) []standbyStatus {
	seen := o.standbys.list()
	out := make([]standbyStatus, len(seen))

	var wg sync.WaitGroup

	for i, st := range seen {
		out[i].standbySeen = st

		wg.Go(func() {
			_, err := o.probeDNSAt(ctx, net.JoinHostPort(st.Address, o.standbys.dnsPort))
			out[i].DNS = err == nil
		})
	}

	wg.Wait()

	return out
}

// cleanLabel keeps a name another machine sent fit for the log and the UI.
func cleanLabel(s string, maxRunes int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return -1
	}, strings.TrimSpace(s))

	if r := []rune(s); len(r) > maxRunes {
		s = string(r[:maxRunes])
	}

	return s
}
