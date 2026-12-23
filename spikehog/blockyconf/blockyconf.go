// Package blockyconf joins the panel's settings to Blocky's config.yml.
//
// The panel writes the settings it manages to settings.yml in the data volume; config.yml stays the
// user's and read-only. spikehog-dns puts both into one config directory before Blocky starts, and
// restarts Blocky when the settings change, since Blocky reads its config once. This package does not
// import Blocky's config: spikehog-dns stays small on boards with little memory, and checks settings by
// running Blocky's validate command (Supervisor.Validate).
package blockyconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0xERR0R/blocky/spikehog/layout"
)

const (
	// DefaultConfigDir holds the user's config.yml (read-only).
	DefaultConfigDir = layout.ConfigDir
	// EnvConfigDir overrides DefaultConfigDir.
	EnvConfigDir = "SPIKEHOG_CONFIG_DIR"
	// DefaultDataDir is the data directory shared by Blocky and the panel.
	DefaultDataDir = layout.DataDir
	// EnvDataDir overrides DefaultDataDir.
	EnvDataDir = "SPIKEHOG_DATA_DIR"

	configFile = "config.yml"
	// panelFile sorts after config.yml: Blocky merges a config directory in name order, the last one wins.
	panelFile    = "zz-panel.yml"
	settingsFile = "settings.yml"
	markerFile   = "applied.json"
	crashesFile  = "crashes.json"

	dirMode = 0o700
)

// Paths locate the files this package reads and writes.
type Paths struct {
	ConfigDir string
	DataDir   string
}

// PathsFromEnv gives the container's paths, or the directories named by EnvConfigDir and EnvDataDir.
func PathsFromEnv() Paths {
	return Paths{ConfigDir: envOr(EnvConfigDir, DefaultConfigDir), DataDir: envOr(EnvDataDir, DefaultDataDir)}
}

// UserConfig is the user's config.yml.
func (p Paths) UserConfig() string { return filepath.Join(p.ConfigDir, configFile) }

// Settings is the panel's settings.yml.
func (p Paths) Settings() string { return filepath.Join(p.DataDir, "panel", settingsFile) }

// Merged is the directory Blocky reads when the panel has settings: config.yml and the panel's file.
func (p Paths) Merged() string { return filepath.Join(p.DataDir, "blocky") }

// Marker is the file that says which settings the running Blocky uses.
func (p Paths) Marker() string { return filepath.Join(p.Merged(), markerFile) }

// crashes is the file that counts Blocky's crashes; like the marker, not .yml.
func (p Paths) crashes() string { return filepath.Join(p.Merged(), crashesFile) }

// Marker says which settings Blocky was started with. Rejected settings were invalid: Blocky runs on
// config.yml alone, and Error says why.
type Marker struct {
	Hash     string `json:"hash"`
	Rejected bool   `json:"rejected,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Hash identifies a settings file's content; a missing file hashes like an empty one.
func Hash(settings []byte) string {
	sum := sha256.Sum256(settings)

	return hex.EncodeToString(sum[:])
}

// ReadSettings returns the panel's settings file, empty when there is none.
func ReadSettings(p Paths) ([]byte, error) {
	b, err := os.ReadFile(p.Settings())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", p.Settings(), err)
	}

	return b, nil
}

// ReadMarker returns the marker of the running Blocky; ok is false when Blocky was not started by
// spikehog-dns (an older image), so nothing applies the panel's settings.
func ReadMarker(p Paths) (m Marker, ok bool, err error) {
	b, err := os.ReadFile(p.Marker())
	if errors.Is(err, os.ErrNotExist) {
		return m, false, nil
	}
	if err != nil {
		return m, false, fmt.Errorf("read %s: %w", p.Marker(), err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, false, fmt.Errorf("parse %s: %w", p.Marker(), err)
	}

	return m, true, nil
}

// WriteConfigDir writes config.yml and the panel's settings into dir, the way Blocky reads them: as one
// config directory, merged in name order.
func WriteConfigDir(dir string, userConfig, settings []byte) error {
	if err := writeFile(filepath.Join(dir, configFile), userConfig); err != nil {
		return err
	}

	return writeFile(filepath.Join(dir, panelFile), settings)
}

// writeFile replaces path at once, so a reader never sees half a file. A file that already holds data stays,
// so settings in use since the last start also apply on a disk that is full or read-only now.
func writeFile(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create a file next to %s: %w", path, err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()

		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}

	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return fallback
}
