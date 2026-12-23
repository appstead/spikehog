package panel

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
	"github.com/0xERR0R/blocky/spikehog/layout"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/go-chi/chi/v5"
)

const (
	// Two names, since a browser drops a plain HTTP cookie that would replace a Secure one of the same name,
	// and cookies ignore the port; __Host- also ties the HTTPS one to this host.
	cookieName       = "spikehog_login"
	secureCookieName = "__Host-spikehog_login"
	maxBodyBytes     = 4 << 10
	maxPause         = 24 * time.Hour

	// img-src lets the setup check load an image from a probe name (rulefile.BrowserCheckDomain), which
	// never resolves: only the DNS lookup it makes matters, and spikehog answers it locally
	contentSecurityPolicy = "default-src 'self'; img-src 'self' data: http://*." + rulefile.BrowserCheckDomain +
		"; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
)

// Server is the panel's HTTP API plus the static web UI: sessions, the password and HTTP on top of Ops.
type Server struct {
	*Ops

	auth     *Auth
	tokens   *Tokens
	passkeys *Passkeys
	// passkeyLogins and passkeyRegs are the open WebAuthn challenges; logins from anyone cannot crowd out
	// a registration.
	passkeyLogins *ceremonies
	passkeyRegs   *ceremonies
	sessions      *Sessions
	limiter       *LoginLimiter
	// mcpLimiter throttles wrong access tokens, apart from wrong passwords.
	mcpLimiter *LoginLimiter
	prefs      *preferencesStore
	// tls is the panel's certificate; nil when HTTPS is off.
	tls *PanelTLS
	ui  fs.FS
}

// Deps are the parts the server is built from.
type Deps struct {
	Auth     *Auth
	Tokens   *Tokens
	Passkeys *Passkeys
	Blocky   *Blocky
	Queries  *QueryLog
	Rules    *Rules
	Devices  *Devices
	// Neighbours overrides the host's neighbour table (tests).
	Neighbours func() (map[string]string, error)
	// UI is the built web UI, index.html at its root.
	UI  fs.FS
	Log *slog.Logger
	// TLS is the panel's certificate; nil when HTTPS is off.
	TLS *PanelTLS
}

// NewServer wires the panel together.
func NewServer(cfg Config, deps Deps) *Server {
	neighbours := deps.Neighbours
	if neighbours == nil {
		neighbours = systemNeighbours
	}

	prefs := newPreferencesStore(cfg.PanelDir())
	s := &Server{
		Ops: &Ops{
			cfg:         cfg,
			blocky:      deps.Blocky,
			queries:     deps.Queries,
			rules:       deps.Rules,
			devices:     deps.Devices,
			activity:    &activityCache{ttl: activityTTL},
			refresher:   &listRefresher{},
			settings:    &settingsStore{paths: blockyconf.Paths{ConfigDir: cfg.ConfigDir, DataDir: cfg.DataDir}},
			neighbours:  neighbours,
			applyWait:   applyWait,
			notify:      newNotifier(cfg.PanelDir(), deps.Log),
			anomalies:   newAnomalyStore(cfg.PanelDir()),
			reportState: newReportState(cfg.PanelDir()),
			nightly:     newNightlyBackups(cfg.PanelDir()),
			prefs:       prefs,
			updates:     newUpdateChecker(releasesURL),
			dhcp:        newDHCPService(cfg.DataDir),
			hostAddrs:   systemHostAddrs,
			slowDNS:     newSlowDNSWatch(),
			standby:     loadStandbyLogged(cfg.PanelDir(), deps.Log),
			standbys:    &standbyRegistry{dnsPort: "53"},
			release:     version,
			log:         deps.Log,
		},
		auth:          deps.Auth,
		tokens:        deps.Tokens,
		passkeys:      deps.Passkeys,
		passkeyLogins: newCeremonies(),
		passkeyRegs:   newCeremonies(),
		sessions:      NewSessions(cfg.SessionTTL),
		limiter:       NewLoginLimiter(),
		mcpLimiter:    NewLoginLimiter(),
		prefs:         prefs,
		ui:            deps.UI,
		tls:           deps.TLS,
	}
	s.settingsSaved = s.refreshCertificate

	return s
}

// refreshCertificate reissues the HTTPS certificate when its names changed: a local name for this machine
// is trusted at once, not at the next hourly refresh.
func (s *Server) refreshCertificate() {
	if s.tls == nil {
		return
	}

	if err := s.tls.Refresh(); err != nil {
		s.log.Error("Server.refreshCertificate: the certificate keeps its names", "error", err)
	}
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(securityHeaders, s.checkHost, s.httpsOnly)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })

	r.Route("/api", func(r chi.Router) {
		r.Use(noStore, sameOriginWrites)

		r.Get("/session", s.handleSession)
		r.Post("/setup", s.handleSetup)
		r.Post("/login", s.handleLogin)
		r.Post("/login/passkey/begin", s.handlePasskeyLoginBegin)
		r.Post("/login/passkey", s.handlePasskeyLogin)
		r.Post("/logout", s.handleLogout)
		r.Get(syncPath, s.handleSync) // a standby's access token, not a session

		r.Group(s.sessionRoutes)

		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
		})
	})

	r.With(noStore).Handle(mcpPath, s.mcpHandler())

	r.Handle("/*", s.uiHandler())

	return r
}

// sessionRoutes are the endpoints that need a session.
func (s *Server) sessionRoutes(r chi.Router) {
	r.Use(s.requireSession, s.standbyReadOnly)

	r.Get("/status", s.handleStatus)
	r.Post("/pause", s.handlePause)
	r.Post("/resume", s.handleResume)
	r.Get("/stats", s.handleStats)
	r.Get("/dns/speed", s.handleDNSSpeed)
	r.Post("/password", s.handlePassword)
	r.Get("/queries", s.handleQueries)
	r.Get("/queries/counts", s.handleQueryCounts)
	r.Delete("/queries", s.handleClearQueries)
	r.Get("/rules", s.handleListRules)
	r.Post("/rules", s.handleSetRule)
	r.Delete("/rules", s.handleRemoveRule)
	r.Get("/lists", s.handleLists)
	r.Post("/lists/refresh", s.handleRefreshLists)
	r.Route("/devices", s.deviceRoutes)
	r.Get("/settings", s.handleSettings)
	r.Put("/settings", s.handleChangeSettings)
	r.Get("/preferences", s.handlePreferences)
	r.Put("/preferences", s.handleSetPreferences)
	r.Get("/backup", s.handleBackup)
	r.Post("/backup", s.handleRestore)
	r.Route("/backup/nightly", s.nightlyBackupRoutes)
	r.Get("/system", s.handleSystem)
	r.Route("/check", s.checkRoutes)
	r.Route("/tokens", s.tokenRoutes)
	r.Route("/notifications", s.notifyRoutes)
	r.Route("/iot", s.iotRoutes)
	r.Route("/anomalies", s.anomalyRoutes)
	r.Get("/report", s.handleReport)
	s.dhcpRoutes(r)
	r.Get("/update", s.handleUpdate)
	r.Post("/update", s.handleStartUpdate)
	r.Route("/passkeys", s.passkeyRoutes)
	r.Route("/standby", s.standbyRoutes)
	r.Get("/tls/ca.crt", s.handleCACert)
}

// ---- session & auth

type sessionInfo struct {
	SetupRequired     bool `json:"setupRequired"`
	Authenticated     bool `json:"authenticated"`
	MinPasswordLength int  `json:"minPasswordLength"`
	// Platform is layout.Platform: the UI shows that platform's commands (setup code, password reset).
	Platform string `json:"platform"`
	// HTTPS is the panel's HTTPS port and CA fingerprint; null when it is off. The fingerprint is public: a
	// user compares it with the installer's before trusting the CA.
	HTTPS *httpsInfo `json:"https"`
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, sessionInfo{
		SetupRequired:     !s.auth.IsSetUp(),
		Authenticated:     s.sessions.Valid(sessionToken(r), s.auth.Version()),
		MinPasswordLength: MinPasswordLength,
		Platform:          layout.Platform,
		HTTPS:             s.httpsInfo(),
	})
}

type passwordBody struct {
	Password string `json:"password"`
}

type setupBody struct {
	Password string `json:"password"`
	// Code is the one-time setup code from the server's console (setup_code.go).
	Code string `json:"code"`
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var body setupBody
	if !readJSON(w, r, &body) {
		return
	}

	if s.auth.IsSetUp() {
		writeError(w, http.StatusConflict, "already_set_up", "password is already set")

		return
	}

	addr := clientAddr(r)
	if wait := s.limiter.Attempt(addr); wait > 0 {
		writeLocked(w, wait)

		return
	}

	if !s.checkSetupCode(w, addr, body.Code) {
		return
	}

	switch err := s.auth.Setup(body.Password); {
	case errors.Is(err, ErrAlreadySetUp):
		writeError(w, http.StatusConflict, "already_set_up", "password is already set")

		return
	case errors.Is(err, ErrWeakPassword):
		writeError(w, http.StatusUnprocessableEntity, "weak_password", err.Error())

		return
	case err != nil:
		s.serverError(w, "setup", err)

		return
	}

	s.limiter.Succeed(addr)
	if err := removeSetupCode(s.cfg.PanelDir()); err != nil {
		// the code no longer opens anything: setup refuses once a password exists
		s.log.Error("Server.handleSetup: keeping a used setup code", "error", err)
	}

	s.log.Info("panel password set")
	s.startSession(w, r, http.StatusCreated)
}

// checkSetupCode compares the code with the stored one and answers the request when they differ.
func (s *Server) checkSetupCode(w http.ResponseWriter, addr, code string) bool {
	stored, err := readSetupCode(s.cfg.PanelDir())
	if err != nil {
		s.serverError(w, "setup", err)

		return false
	}

	if setupCodeMatches(stored, code) {
		return true
	}

	s.refuse(w, addr, refusal{
		status: http.StatusForbidden, code: "bad_setup_code",
		message: "wrong setup code; `spikehog-panel setup-code` on the server shows it",
		log:     "Server.handleSetup: wrong setup code",
	})

	return false
}

// refusal is how a wrong password or setup code is answered and logged.
type refusal struct {
	status  int
	code    string
	message string
	log     string
}

func wrongPassword(message, log string) refusal {
	return refusal{status: http.StatusUnauthorized, code: "wrong_password", message: message, log: log}
}

// refuse counts a wrong secret against the client's limit and answers it; the failure that uses up the
// client's attempts locks it out instead.
func (s *Server) refuse(w http.ResponseWriter, addr string, why refusal) {
	left, lockedFor := s.limiter.Fail(addr)
	s.log.Warn(why.log, "client", addr, "attemptsLeft", left)

	if left == 0 {
		writeLocked(w, lockedFor)

		return
	}

	writeJSON(w, why.status, loginError{Error: why.code, Message: why.message, AttemptsLeft: &left})
}

type loginError struct {
	Error         string `json:"error"`
	Message       string `json:"message"`
	AttemptsLeft  *int   `json:"attemptsLeft,omitempty"`
	RetryAfterSec int    `json:"retryAfterSec,omitempty"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	addr := clientAddr(r)

	var body passwordBody
	if !readJSON(w, r, &body) {
		return
	}

	if !s.auth.IsSetUp() {
		writeError(w, http.StatusConflict, "setup_required", ErrNotSetUp.Error())

		return
	}

	if wait := s.limiter.Attempt(addr); wait > 0 {
		writeLocked(w, wait)

		return
	}

	if !s.auth.Verify(body.Password) {
		s.refuse(w, addr, wrongPassword("wrong password", "panel login failed"))

		return
	}

	s.limiter.Succeed(addr)
	s.startSession(w, r, http.StatusOK)
}

func writeLocked(w http.ResponseWriter, wait time.Duration) {
	secs := int((wait + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeJSON(w, http.StatusTooManyRequests, loginError{
		Error: "locked", Message: "too many wrong passwords", RetryAfterSec: secs,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.sessions.Delete(sessionToken(r))
	http.SetCookie(w, s.cookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
}

type changePasswordBody struct {
	Current string `json:"current"`
	Next    string `json:"next"`
}

// handlePassword serves POST /api/password. A wrong current password counts against the same limit as a
// wrong login, so a stolen session cannot be used to guess the password.
func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	addr := clientAddr(r)

	var body changePasswordBody
	if !readJSON(w, r, &body) {
		return
	}

	if wait := s.limiter.Attempt(addr); wait > 0 {
		writeLocked(w, wait)

		return
	}

	switch err := s.auth.Change(body.Current, body.Next); {
	case errors.Is(err, errWrongPassword):
		s.refuse(w, addr, wrongPassword("current password is wrong", "panel password change: wrong current password"))

		return
	case errors.Is(err, ErrWeakPassword):
		writeError(w, http.StatusUnprocessableEntity, "weak_password", err.Error())

		return
	case err != nil:
		s.serverError(w, "change password", err)

		return
	}

	s.limiter.Succeed(addr)
	s.log.Info("panel password changed, all sessions ended")
	s.sessions.DeleteAll()
	s.startSession(w, r, http.StatusOK)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, status int) {
	token, err := s.sessions.Create(s.auth.Version())
	if err != nil {
		s.serverError(w, "create session", err)

		return
	}

	http.SetCookie(w, s.cookie(r, token, int(s.cfg.SessionTTL/time.Second)))
	writeJSON(w, status, sessionInfo{Authenticated: true, MinPasswordLength: MinPasswordLength, Platform: layout.Platform})
}

func (s *Server) cookie(r *http.Request, value string, maxAge int) *http.Cookie {
	// Secure follows the connection: the panel is usually opened over plain http inside the LAN, where a
	// Secure cookie would never be sent back. HttpOnly and SameSite=Strict always apply.
	return &http.Cookie{ //nolint:gosec // G124: Secure is set whenever the request came over TLS

		Name:     sessionCookie(r),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	}
}

func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.sessions.Valid(sessionToken(r), s.auth.Version()) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "log in first")

			return
		}

		next.ServeHTTP(w, r)
	})
}

// sessionCookie is the name of the session cookie on r's connection.
func sessionCookie(r *http.Request) string {
	if r.TLS != nil {
		return secureCookieName
	}

	return cookieName
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookie(r))
	if err != nil {
		return ""
	}

	return c.Value
}

// ---- protection status & pause

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.Status(r.Context())
	s.writeStatus(w, st, err)
}

type pauseBody struct {
	Minutes int `json:"minutes"`
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	var body pauseBody
	if !readJSON(w, r, &body) {
		return
	}

	st, err := s.Pause(r.Context(), body.Minutes, clientAddr(r))
	if errors.Is(err, ErrBadDuration) {
		writeError(w, http.StatusUnprocessableEntity, "bad_duration", "minutes must be between 1 and 1440")

		return
	}

	s.writeStatus(w, st, err)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	st, err := s.Resume(r.Context(), clientAddr(r))
	s.writeStatus(w, st, err)
}

func (s *Server) writeStatus(w http.ResponseWriter, st protectionStatus, err error) {
	if err != nil {
		s.writeBlockyError(w, err)

		return
	}

	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	raw, err := s.Stats(r.Context())
	if errors.Is(err, ErrStatsDisabled) {
		writeError(w, http.StatusServiceUnavailable, "stats_disabled", "enable `statistics` in config.yml")

		return
	}
	if err != nil {
		s.writeBlockyError(w, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

// ---- web UI

func (s *Server) uiHandler() http.Handler {
	files := http.FileServer(http.FS(s.ui))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}

		if _, err := fs.Stat(s.ui, name); err != nil {
			// client-side routes (/journal, /devices, …) all load the app shell
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}

		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}

		files.ServeHTTP(w, r)
	})
}

// ---- middleware & helpers

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// sameOriginWrites rejects cross-site writes: every state-changing request must be
// JSON (a cross-site HTML form cannot send that without a CORS preflight, which the
// panel never grants) and, when the browser sends an Origin, it must be our host.
func sameOriginWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)

			return
		}

		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request refused")

				return
			}
		}

		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "json_required", "send application/json")

			return
		}

		next.ServeHTTP(w, r)
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(out); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")

		return false
	}

	return true
}

type apiError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, apiError{Error: code, Message: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"internal","message":"internal error"}`, http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

func (s *Server) serverError(w http.ResponseWriter, what string, err error) {
	s.log.Error("panel "+what+" failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

// writeBlockyError answers a failed Ops call that reached Blocky; anything else is an internal error.
func (s *Server) writeBlockyError(w http.ResponseWriter, err error) {
	if be, ok := errors.AsType[*BlockyError](err); ok {
		s.blockyError(w, be.Op, be.Err)

		return
	}

	s.serverError(w, "operation", err)
}

func (s *Server) blockyError(w http.ResponseWriter, what string, err error) {
	s.log.Error("blocky "+what+" failed", "error", err)
	writeError(w, http.StatusBadGateway, "blocky_unavailable", "the DNS service is not responding")
}

func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}
