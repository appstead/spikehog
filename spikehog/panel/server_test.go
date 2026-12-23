package panel

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/0xERR0R/blocky/spikehog/layout"
	"github.com/0xERR0R/blocky/spikehog/rulefile"

	"golang.org/x/crypto/bcrypt"
)

// fakeBlocky imitates the parts of Blocky's API the panel calls.
type fakeBlocky struct {
	mu        sync.Mutex
	enabled   bool
	pausedFor string
	stats     bool
	// refreshes counts list refreshes; refreshFails makes them fail. A refresh waits for refreshGate, when
	// set, to close: a download that takes a while.
	refreshes    int
	refreshFails bool
	refreshGate  chan struct{}
	// restarting answers every request with an error, like a Blocky that is starting up.
	restarting bool
	// blockedNames are the names /api/query answers as blocked, with Blocky's reason.
	blockedNames map[string]string
	// blockedFor are more of them for a client name given as an "id-<name>." host: its list groups.
	blockedFor map[string]map[string]string
	// rulesDir, when set, holds the panel's rule files, which /api/query applies first, as rulesresolver does.
	rulesDir string
	// askedAs are the client names /api/query was asked as, "" for none.
	askedAs []string
}

// paused is the duration Blocky was last disabled for; empty if never.
func (f *fakeBlocky) paused() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.pausedFor
}

func (f *fakeBlocky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.restarting {
		http.Error(w, "starting", http.StatusServiceUnavailable)

		return
	}

	switch r.URL.Path {
	case "/api/blocking/status":
		st := BlockingStatus{Enabled: f.enabled}
		if !f.enabled {
			st.AutoEnableInSec = 300
		}
		if err := json.NewEncoder(w).Encode(st); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	case "/api/blocking/disable":
		f.enabled = false
		f.pausedFor = r.URL.Query().Get("duration")
	case "/api/blocking/enable":
		f.enabled = true
	case "/api/stats":
		if !f.stats {
			http.Error(w, "statistics are disabled", http.StatusServiceUnavailable)

			return
		}
		_, _ = w.Write([]byte(`{"summary":{"queries":42},"lists":{"denylist":{"ads":236632,"threats":0}}}`))
	case "/api/query":
		f.query(w, r)
	case "/api/lists/refresh":
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)

			return
		}
		f.refreshes++
		if gate := f.refreshGate; gate != nil {
			f.mu.Unlock() // other calls go on while the lists download
			select {
			case <-gate:
			case <-r.Context().Done():
			}
			f.mu.Lock()
		}
		if f.refreshFails {
			http.Error(w, "download failed", http.StatusInternalServerError)
		}
	default:
		http.NotFound(w, r)
	}
}

// query answers POST /api/query: a name in blockedNames is blocked, any other resolves.
func (f *fakeBlocky) query(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query string `json:"query"`
		Type  string `json:"type"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body.Type != "A" {
		http.Error(w, "bad query", http.StatusBadRequest)

		return
	}

	name := strings.TrimSuffix(body.Query, ".")
	client := ""
	if id, ok := strings.CutPrefix(r.Host, "id-"); ok {
		client, _, _ = strings.Cut(id, ".")
	}
	f.askedAs = append(f.askedAs, client)

	res := QueryResult{Reason: "RESOLVED (https://dns.quad9.net/dns-query)", Response: "A (1.2.3.4)",
		ResponseType: "RESOLVED", ReturnCode: "NOERROR"}
	if reason, ok := f.listReason(name, client); ok {
		res = QueryResult{Reason: reason, Response: "A (0.0.0.0)", ResponseType: "BLOCKED", ReturnCode: "NOERROR"}
	}

	if err := json.NewEncoder(w).Encode(res); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// listReason is why the fake blocks name for client: the user's rules first, then the lists.
func (f *fakeBlocky) listReason(name, client string) (string, bool) {
	if f.rulesDir != "" {
		read := func(file string) rulefile.Set {
			raw, _ := os.ReadFile(filepath.Join(f.rulesDir, file))

			return rulefile.Parse(raw)
		}
		if _, ok := read(rulefile.AllowFile).Match(name); ok {
			return "", false
		}
		if rule, ok := read(rulefile.DenyFile).Match(name); ok {
			return "BLOCKED (" + rulefile.Group + ": " + rule + ")", true
		}
	}

	if reason, ok := f.blockedFor[client][name]; ok {
		return reason, true
	}

	reason, ok := f.blockedNames[name]

	return reason, ok
}

type harness struct {
	t       *testing.T
	cfg     Config
	dataDir string
	srv     *httptest.Server
	client  *http.Client
	blocky  *fakeBlocky
	macs    *fakeNeighbours
	// ops is the server's Ops, for tests that call the operations without HTTP.
	ops *Ops
	// server is the server itself, for tests that change how it was built (HTTPS).
	server *Server
	// tokens is the server's access tokens.
	tokens *Tokens
	// logs is what the server logged.
	logs *logBuffer
	// base replaces srv.URL in requests: the server under another host name (see at).
	base string
}

// logBuffer collects log lines from the server's goroutines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.buf.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.buf.String()
}

// fakeNeighbours stands in for the host's neighbour table.
type fakeNeighbours struct {
	mu    sync.Mutex
	table map[string]string
}

func (f *fakeNeighbours) set(table map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.table = maps.Clone(table)
}

func (f *fakeNeighbours) read() (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return maps.Clone(f.table), nil
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	return newHarnessWith(t, func(*Config) {})
}

// newHarnessWith lets a test change the panel's config before the server starts.
func newHarnessWith(t *testing.T, configure func(*Config)) *harness {
	t.Helper()

	fb := &fakeBlocky{enabled: true}
	blockySrv := httptest.NewServer(fb)
	t.Cleanup(blockySrv.Close)

	cfg := Config{
		DataDir: t.TempDir(), ConfigDir: t.TempDir(), BlockyURL: blockySrv.URL, SessionTTL: time.Hour,
		DNSAddr: "127.0.0.1:1", // nothing answers there
	}
	configure(&cfg)

	auth, err := LoadAuth(cfg.PanelDir())
	if err != nil {
		t.Fatal(err)
	}
	auth.cost = bcrypt.MinCost // most tests log in; the real cost would take a quarter of a second in each

	ui := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "assets/app.js": {Data: []byte("js")}}
	queries, err := NewQueryLog(cfg.QueryLogPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = queries.Close() })

	devices, err := LoadDevices(cfg.PanelDir())
	if err != nil {
		t.Fatal(err)
	}

	rules, err := LoadRules(RulesPathsFor(cfg), rulefile.ProfilesDoc{})
	if err != nil {
		t.Fatal(err)
	}

	macs := &fakeNeighbours{}
	logs := &logBuffer{}

	tokens, err := LoadTokens(cfg.PanelDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	passkeys, err := LoadPasskeys(cfg.PanelDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	s := NewServer(cfg, Deps{
		Auth:       auth,
		Tokens:     tokens,
		Passkeys:   passkeys,
		Blocky:     NewBlocky(blockySrv.URL),
		Queries:    queries,
		Rules:      rules,
		Devices:    devices,
		Neighbours: macs.read,
		UI:         ui,
		Log:        slog.New(slog.NewTextHandler(logs, nil)),
	})
	s.applyWait = 300 * time.Millisecond
	s.activity.ttl = 0 // tests change the query log between requests

	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	jar, _ := cookiejar.New(nil)

	return &harness{t: t, cfg: cfg, dataDir: cfg.DataDir, srv: srv, client: &http.Client{Jar: jar}, macs: macs, blocky: fb, ops: s.Ops, server: s, tokens: tokens, logs: logs}
}

// result is a finished response: the body is already read and closed.
type result struct {
	method, path string
	status       int
	header       http.Header
	raw          []byte
	body         map[string]any
}

func (h *harness) request(method, path, contentType, body string, header http.Header) result {
	h.t.Helper()

	base := h.srv.URL
	if h.base != "" {
		base = h.base
	}

	req, err := http.NewRequestWithContext(h.t.Context(), method, base+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	maps.Copy(req.Header, header)

	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatal(err)
	}

	res := result{method: method, path: path, status: resp.StatusCode, header: resp.Header, raw: raw}
	_ = json.Unmarshal(raw, &res.body) // non-JSON bodies (the UI) leave body nil

	return res
}

// do sends a JSON request (or a bodyless GET). A setup without a "code" gets the server's setup code, as
// its owner would type it; tests of the code itself send their bodies with request.
func (h *harness) do(method, path, body string) (result, map[string]any) {
	h.t.Helper()

	contentType := ""
	if body != "" {
		contentType = "application/json"
	}

	if method == http.MethodPost && path == "/api/setup" {
		body = h.withSetupCode(body)
	}

	res := h.request(method, path, contentType, body, nil)

	return res, res.body
}

// withSetupCode adds the setup code `spikehog-panel serve` would have created to a setup body without one.
func (h *harness) withSetupCode(body string) string {
	h.t.Helper()

	var fields map[string]any
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		return body
	}
	if _, ok := fields["code"]; ok {
		return body
	}

	code, _, err := EnsureSetupCode(h.cfg.PanelDir())
	if err != nil {
		h.t.Fatal(err)
	}
	fields["code"] = code

	raw, err := json.Marshal(fields)
	if err != nil {
		h.t.Fatal(err)
	}

	return string(raw)
}

func expectStatus(t *testing.T, res result, want int) {
	t.Helper()

	if res.status != want {
		t.Fatalf("%s %s: status %d, want %d (%s)", res.method, res.path, res.status, want, res.raw)
	}
}

// The setup and login screens name the commands for this platform (a setup code, a password reset), so
// the session says which platform the panel runs on, before anyone has logged in.
func TestSessionNamesThePlatformBeforeLogin(t *testing.T) {
	h := newHarness(t)

	resp, body := h.do(http.MethodGet, "/api/session", "")
	expectStatus(t, resp, http.StatusOK)

	if body["platform"] != layout.Platform {
		t.Fatalf("session platform = %v, want %q", body["platform"], layout.Platform)
	}
}

func TestSetupLoginLogout(t *testing.T) {
	h := newHarness(t)

	resp, body := h.do(http.MethodGet, "/api/session", "")
	expectStatus(t, resp, http.StatusOK)
	if body["setupRequired"] != true || body["authenticated"] != false {
		t.Fatalf("fresh panel session: %v", body)
	}

	resp, _ = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, resp, http.StatusUnauthorized)

	resp, _ = h.do(http.MethodPost, "/api/login", `{"password":"whatever123"}`)
	expectStatus(t, resp, http.StatusConflict)

	resp, _ = h.do(http.MethodPost, "/api/setup", `{"password":"short"}`)
	expectStatus(t, resp, http.StatusUnprocessableEntity)

	resp, _ = h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusCreated)
	if c := resp.header.Get("Set-Cookie"); !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "SameSite=Strict") {
		t.Fatalf("session cookie flags: %s", c)
	}

	resp, _ = h.do(http.MethodPost, "/api/setup", `{"password":"take over the panel"}`)
	expectStatus(t, resp, http.StatusConflict)

	resp, body = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, resp, http.StatusOK)
	if body["enabled"] != true {
		t.Fatalf("status: %v", body)
	}

	resp, _ = h.do(http.MethodPost, "/api/logout", `{}`)
	expectStatus(t, resp, http.StatusNoContent)

	resp, _ = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, resp, http.StatusUnauthorized)

	resp, _ = h.do(http.MethodPost, "/api/login", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusOK)

	resp, _ = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, resp, http.StatusOK)
}

func TestResetPasswordWhileRunning(t *testing.T) {
	h := newHarness(t)
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	oldCookies := h.client.Jar.Cookies(mustParseURL(t, h.srv.URL))

	// `spikehog-panel reset-password` runs as another process and only deletes the file
	if err := ResetPassword(h.dataDir + "/panel"); err != nil {
		t.Fatal(err)
	}

	res, body := h.do(http.MethodGet, "/api/session", "")
	expectStatus(t, res, http.StatusOK)
	if body["setupRequired"] != true || body["authenticated"] != false {
		t.Fatalf("after reset the running panel must ask for a new password: %v", body)
	}

	res, _ = h.do(http.MethodPost, "/api/setup", `{"password":"a brand new password"}`)
	expectStatus(t, res, http.StatusCreated)

	jar, _ := cookiejar.New(nil)
	jar.SetCookies(mustParseURL(t, h.srv.URL), oldCookies)
	stale := &harness{t: t, srv: h.srv, client: &http.Client{Jar: jar}}

	res, _ = stale.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusUnauthorized)
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func TestLoginLockout(t *testing.T) {
	h := newHarness(t)
	resp, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusCreated)

	for want := loginMaxFailures - 1; want > 0; want-- {
		resp, body := h.do(http.MethodPost, "/api/login", `{"password":"wrong password"}`)
		expectStatus(t, resp, http.StatusUnauthorized)
		if int(body["attemptsLeft"].(float64)) != want {
			t.Fatalf("attemptsLeft %v, want %d", body["attemptsLeft"], want)
		}
	}

	resp, body := h.do(http.MethodPost, "/api/login", `{"password":"wrong password"}`)
	expectStatus(t, resp, http.StatusTooManyRequests)
	if body["retryAfterSec"] != float64(60) || resp.header.Get("Retry-After") != "60" {
		t.Fatalf("lockout answer: %v %s", body, resp.header.Get("Retry-After"))
	}

	// even the right password is refused during the lockout
	resp, _ = h.do(http.MethodPost, "/api/login", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusTooManyRequests)
}

func TestChangePassword(t *testing.T) {
	h := newHarness(t)
	resp, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusCreated)

	resp, body := h.do(http.MethodPost, "/api/password", `{"current":"correct horse battery","next":"short"}`)
	expectStatus(t, resp, http.StatusUnprocessableEntity)
	if body["error"] != "weak_password" {
		t.Fatalf("weak new password: %v", body)
	}

	resp, body = h.do(http.MethodPost, "/api/password", `{"current":"wrong password","next":"a new long password"}`)
	expectStatus(t, resp, http.StatusUnauthorized)
	if body["error"] != "wrong_password" || body["attemptsLeft"] != float64(loginMaxFailures-1) {
		t.Fatalf("wrong current password: %v", body)
	}

	resp, _ = h.do(http.MethodPost, "/api/password", `{"current":"correct horse battery","next":"a new long password"}`)
	expectStatus(t, resp, http.StatusOK)

	// the old password no longer logs in, the new one does
	resp, _ = h.do(http.MethodPost, "/api/login", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusUnauthorized)
	resp, _ = h.do(http.MethodPost, "/api/login", `{"password":"a new long password"}`)
	expectStatus(t, resp, http.StatusOK)
}

func TestChangePasswordLockout(t *testing.T) {
	h := newHarness(t)
	resp, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusCreated)

	wrong := `{"current":"wrong password","next":"a new long password"}`
	for range loginMaxFailures - 1 {
		resp, _ = h.do(http.MethodPost, "/api/password", wrong)
		expectStatus(t, resp, http.StatusUnauthorized)
	}

	resp, body := h.do(http.MethodPost, "/api/password", wrong)
	expectStatus(t, resp, http.StatusTooManyRequests)
	if body["error"] != "locked" || resp.header.Get("Retry-After") != "60" {
		t.Fatalf("lockout answer: %v", body)
	}

	// the right password is refused too, here and at login: the limit is shared
	resp, _ = h.do(http.MethodPost, "/api/password", `{"current":"correct horse battery","next":"a new long password"}`)
	expectStatus(t, resp, http.StatusTooManyRequests)
	resp, _ = h.do(http.MethodPost, "/api/login", `{"password":"correct horse battery"}`)
	expectStatus(t, resp, http.StatusTooManyRequests)
}

func TestPauseResumeAndStats(t *testing.T) {
	h := newHarness(t)
	h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)

	resp, _ := h.do(http.MethodPost, "/api/pause", `{"minutes":0}`)
	expectStatus(t, resp, http.StatusUnprocessableEntity)
	resp, _ = h.do(http.MethodPost, "/api/pause", `{"minutes":5000}`)
	expectStatus(t, resp, http.StatusUnprocessableEntity)

	resp, body := h.do(http.MethodPost, "/api/pause", `{"minutes":5}`)
	expectStatus(t, resp, http.StatusOK)
	if body["enabled"] != false || body["resumesInSec"] != float64(300) || h.blocky.pausedFor != "5m0s" {
		t.Fatalf("pause: %v, blocky got %q", body, h.blocky.pausedFor)
	}

	resp, body = h.do(http.MethodPost, "/api/resume", `{}`)
	expectStatus(t, resp, http.StatusOK)
	if body["enabled"] != true {
		t.Fatalf("resume: %v", body)
	}

	resp, body = h.do(http.MethodGet, "/api/stats", "")
	expectStatus(t, resp, http.StatusServiceUnavailable)
	if body["error"] != "stats_disabled" {
		t.Fatalf("stats disabled: %v", body)
	}

	h.blocky.stats = true
	resp, body = h.do(http.MethodGet, "/api/stats", "")
	expectStatus(t, resp, http.StatusOK)
	if body["summary"].(map[string]any)["queries"] != float64(42) {
		t.Fatalf("stats: %v", body)
	}
}

func TestBlockyDown(t *testing.T) {
	cfg := Config{DataDir: t.TempDir(), SessionTTL: time.Hour}
	auth, _ := LoadAuth(cfg.PanelDir())
	s := NewServer(cfg, Deps{
		Auth:   auth,
		Blocky: NewBlocky("http://127.0.0.1:1"),
		UI:     fstest.MapFS{},
		Log:    slog.New(slog.DiscardHandler),
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	jar, _ := cookiejar.New(nil)
	h := &harness{t: t, cfg: cfg, srv: srv, client: &http.Client{Jar: jar}}
	h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)

	resp, body := h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, resp, http.StatusBadGateway)
	if body["error"] != "blocky_unavailable" {
		t.Fatalf("blocky down: %v", body)
	}
}

func TestCrossSiteWritesRefused(t *testing.T) {
	h := newHarness(t)

	// a plain HTML form post (no JSON) must not reach the handler
	res := h.request(http.MethodPost, "/api/setup", "application/x-www-form-urlencoded",
		"password=correct+horse+battery", nil)
	expectStatus(t, res, http.StatusUnsupportedMediaType)

	res = h.request(http.MethodPost, "/api/setup", "application/json", `{"password":"correct horse battery"}`,
		http.Header{"Origin": {"http://evil.example"}})
	expectStatus(t, res, http.StatusForbidden)

	res, body := h.do(http.MethodGet, "/api/session", "")
	expectStatus(t, res, http.StatusOK)
	if body["setupRequired"] != true {
		t.Fatal("refused requests must not change anything")
	}
}

func TestUIRoutes(t *testing.T) {
	h := newHarness(t)

	for _, p := range []string{"/", "/journal", "/devices/192.168.0.5"} {
		res := h.request(http.MethodGet, p, "", "", nil)
		if res.status != http.StatusOK || string(res.raw) != "<html>app</html>" {
			t.Fatalf("%s: %d %q", p, res.status, res.raw)
		}
		if res.header.Get("Content-Security-Policy") == "" || res.header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s: missing security headers", p)
		}
	}

	res := h.request(http.MethodGet, "/assets/app.js", "", "", nil)
	if !strings.Contains(res.header.Get("Cache-Control"), "immutable") {
		t.Fatal("hashed assets must be cached")
	}

	res, body := h.do(http.MethodGet, "/api/nope", "")
	expectStatus(t, res, http.StatusNotFound)
	if body["error"] != "not_found" {
		t.Fatal("unknown API paths must answer JSON 404, not the app shell")
	}
}

func TestPreferences(t *testing.T) {
	h := newHarness(t)
	h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)

	resp, body := h.do(http.MethodGet, "/api/preferences", "")
	expectStatus(t, resp, http.StatusOK)
	if body["hideAddresses"] != false {
		t.Fatalf("default preferences: %v", body)
	}

	resp, _ = h.do(http.MethodPut, "/api/preferences", `{"hideAddresses":true,"other":1}`)
	expectStatus(t, resp, http.StatusBadRequest)

	resp, body = h.do(http.MethodPut, "/api/preferences", `{"language":"de"}`)
	expectStatus(t, resp, http.StatusUnprocessableEntity)
	if body["error"] != "bad_language" {
		t.Fatalf("an unknown language: %v", body)
	}

	resp, body = h.do(http.MethodPut, "/api/preferences", `{"language":"en"}`)
	expectStatus(t, resp, http.StatusOK)
	if body["language"] != "en" {
		t.Fatalf("the language is kept: %v", body)
	}

	resp, body = h.do(http.MethodPut, "/api/preferences", `{"hideAddresses":true}`)
	expectStatus(t, resp, http.StatusOK)
	if body["hideAddresses"] != true {
		t.Fatalf("saved preferences: %v", body)
	}

	// they are kept on disk
	prefs, err := newPreferencesStore(h.cfg.PanelDir()).Get()
	if err != nil || !prefs.HideAddresses {
		t.Fatalf("preferences after restart: %+v, %v", prefs, err)
	}

	if _, err := os.Stat(filepath.Join(h.cfg.PanelDir(), "settings.yml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a preference must not touch the DNS server's settings")
	}
}

func TestSetupNeedsTheCodeFromTheServer(t *testing.T) {
	h := newHarness(t)
	code, _, err := EnsureSetupCode(h.cfg.PanelDir())
	if err != nil {
		t.Fatal(err)
	}

	for _, body := range []string{
		`{"password":"take over the panel"}`,
		`{"password":"take over the panel","code":""}`,
		`{"password":"take over the panel","code":"AAAAA-AAAAA"}`,
	} {
		res := h.request(http.MethodPost, "/api/setup", "application/json", body, nil)
		expectStatus(t, res, http.StatusForbidden)
		if res.body["error"] != "bad_setup_code" {
			t.Fatalf("setup with %s: %v", body, res.body)
		}
	}

	if _, err := os.Stat(filepath.Join(h.cfg.PanelDir(), authFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused setup must store no password: %v", err)
	}
	if _, body := h.do(http.MethodGet, "/api/session", ""); body["setupRequired"] != true {
		t.Fatalf("after refused setups: %v", body)
	}

	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	res := h.request(http.MethodPost, "/api/setup", "application/json",
		`{"password":"correct horse battery","code":"`+typed+`"}`, nil)
	expectStatus(t, res, http.StatusCreated)

	if _, err := os.Stat(filepath.Join(h.cfg.PanelDir(), setupCodeFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the setup code must be gone once used: %v", err)
	}
	res, _ = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusOK)
}

func TestSetupWithoutAStoredCodeIsRefused(t *testing.T) {
	h := newHarness(t)

	res := h.request(http.MethodPost, "/api/setup", "application/json", `{"password":"correct horse battery","code":""}`, nil)

	expectStatus(t, res, http.StatusForbidden)
	if res.body["error"] != "bad_setup_code" {
		t.Fatalf("setup with no code on the server: %v", res.body)
	}
}

func TestSetupCodeGuessingLocksTheClientOut(t *testing.T) {
	h := newHarness(t)
	code, _, err := EnsureSetupCode(h.cfg.PanelDir())
	if err != nil {
		t.Fatal(err)
	}
	wrong := `{"password":"correct horse battery","code":"AAAAA-AAAAA"}`

	for want := loginMaxFailures - 1; want > 0; want-- {
		res := h.request(http.MethodPost, "/api/setup", "application/json", wrong, nil)
		expectStatus(t, res, http.StatusForbidden)
		if res.body["attemptsLeft"] != float64(want) {
			t.Fatalf("attemptsLeft %v, want %d", res.body["attemptsLeft"], want)
		}
	}

	res := h.request(http.MethodPost, "/api/setup", "application/json", wrong, nil)
	expectStatus(t, res, http.StatusTooManyRequests)
	if res.body["error"] != "locked" || res.body["retryAfterSec"] != float64(60) || res.header.Get("Retry-After") != "60" {
		t.Fatalf("lockout answer: %v %s", res.body, res.header.Get("Retry-After"))
	}

	// even the right code waits out the lockout
	res = h.request(http.MethodPost, "/api/setup", "application/json",
		`{"password":"correct horse battery","code":"`+code+`"}`, nil)
	expectStatus(t, res, http.StatusTooManyRequests)
}
