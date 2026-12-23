package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Preferences are the panel's own choices; Blocky never reads them, so changing one restarts nothing.
type Preferences struct {
	// HideAddresses makes the journal show device names without IP addresses.
	HideAddresses bool `json:"hideAddresses"`
	// HTTPSOnly redirects plain HTTP to the panel's HTTPS; it is turned on only from a page served over HTTPS.
	HTTPSOnly bool `json:"httpsOnly"`
	// HSTS tells browsers to use HTTPS alone for a year; it needs HTTPSOnly.
	HSTS bool `json:"hsts"`
	// UpdateCheckOff stops the daily look at the project's releases (update.go).
	UpdateCheckOff bool `json:"updateCheckOff"`
	// Language is the panel's and its messages' language; empty leaves the panel to the browser's and the
	// messages Ukrainian.
	Language string `json:"language,omitempty"`
}

// The languages the panel speaks.
const (
	LangUK = "uk"
	LangEN = "en"
)

func validLanguage(l string) bool { return l == "" || l == LangUK || l == LangEN }

// prefsCacheTTL: every request reads the preferences (httpsOnly); a file edited by hand shows within it.
const prefsCacheTTL = 10 * time.Second

// preferencesStore keeps Preferences in panel/preferences.json.
type preferencesStore struct {
	mu   sync.Mutex
	path string

	cached   Preferences
	cachedAt time.Time
}

func newPreferencesStore(panelDir string) *preferencesStore {
	return &preferencesStore{path: filepath.Join(panelDir, "preferences.json")}
}

// Get returns the saved preferences; a missing file means the defaults.
func (p *preferencesStore) Get() (Preferences, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.cachedAt.IsZero() && time.Since(p.cachedAt) < prefsCacheTTL {
		return p.cached, nil
	}

	prefs, err := p.read()
	if err == nil {
		p.cached, p.cachedAt = prefs, time.Now()
	}

	return prefs, err
}

func (p *preferencesStore) read() (Preferences, error) {
	var prefs Preferences

	raw, err := os.ReadFile(p.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return prefs, nil
	case err != nil:
		return prefs, fmt.Errorf("read %s: %w", p.path, err)
	}

	if err := json.Unmarshal(raw, &prefs); err != nil {
		return prefs, fmt.Errorf("parse %s: %w", p.path, err)
	}

	return prefs, nil
}

// Set saves prefs in place of the saved ones.
func (p *preferencesStore) Set(prefs Preferences) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return fmt.Errorf("encode preferences: %w", err)
	}

	if err := writeFileAtomic(p.path, raw, secretFileMode); err != nil {
		return err
	}

	p.cached, p.cachedAt = prefs, time.Now()

	return nil
}

func (s *Server) handlePreferences(w http.ResponseWriter, _ *http.Request) {
	prefs, err := s.prefs.Get()
	if err != nil {
		s.serverError(w, "read preferences", err)

		return
	}

	writeJSON(w, http.StatusOK, prefs)
}

// handleSetPreferences serves PUT /api/preferences: the body replaces every preference.
func (s *Server) handleSetPreferences(w http.ResponseWriter, r *http.Request) {
	var prefs Preferences
	if !readJSON(w, r, &prefs) {
		return
	}

	cur, err := s.prefs.Get()
	if err != nil {
		s.serverError(w, "read preferences", err)

		return
	}

	// a page served over HTTPS proves this browser can reach it; turned on from plain HTTP, it could lock it out
	turningOn := (prefs.HTTPSOnly && !cur.HTTPSOnly) || (prefs.HSTS && !cur.HSTS)
	if (turningOn && r.TLS == nil) || (prefs.HSTS && !prefs.HTTPSOnly) {
		writeError(w, http.StatusUnprocessableEntity, "https_required",
			"turn httpsOnly on from a page served over HTTPS, and hsts only with httpsOnly")

		return
	}

	if !validLanguage(prefs.Language) {
		writeError(w, http.StatusUnprocessableEntity, "bad_language", "language is uk or en")

		return
	}

	if err := s.prefs.Set(prefs); err != nil {
		s.serverError(w, "save preferences", err)

		return
	}

	writeJSON(w, http.StatusOK, prefs)
}

// AllowHTTP turns HTTPS-only and HSTS off, for a user whose HTTPS stopped working; the running panel
// follows within prefsCacheTTL.
func AllowHTTP(panelDir string) error {
	store := newPreferencesStore(panelDir)

	prefs, err := store.read()
	if err != nil {
		return err
	}

	prefs.HTTPSOnly, prefs.HSTS = false, false

	return store.Set(prefs)
}
