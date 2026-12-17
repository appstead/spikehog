package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// Preferences are the panel's own choices; Blocky never reads them, so changing one restarts nothing.
type Preferences struct {
	// HideAddresses makes the journal show device names without IP addresses.
	HideAddresses bool `json:"hideAddresses"`
}

// preferencesStore keeps Preferences in panel/preferences.json.
type preferencesStore struct {
	mu   sync.Mutex
	path string
}

func newPreferencesStore(panelDir string) *preferencesStore {
	return &preferencesStore{path: filepath.Join(panelDir, "preferences.json")}
}

// Get returns the saved preferences; a missing file means the defaults.
func (p *preferencesStore) Get() (Preferences, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.read()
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

	return writeFileAtomic(p.path, raw, secretFileMode)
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

	if err := s.prefs.Set(prefs); err != nil {
		s.serverError(w, "save preferences", err)

		return
	}

	writeJSON(w, http.StatusOK, prefs)
}
