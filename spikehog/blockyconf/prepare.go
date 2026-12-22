package blockyconf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// Prepare picks the config Blocky starts with and records the choice in the marker: config.yml alone
// when the panel has no settings or ones that are not even readable, else the merged directory. The panel
// checks settings with Blocky's own loader before saving them; a Blocky that still cannot start with them
// is caught by the Supervisor. It returns the path and the hash of the settings it read.
func Prepare(p Paths, log *slog.Logger) (path, hash string) {
	return prepare(p, log, nil)
}

// ErrNotChecked is what Validate returns when the check gave no verdict: it was cut off, or never ran.
var ErrNotChecked = errors.New("the settings were not checked")

// prepare is Prepare that also rejects a merged config validate fails; a nil validate skips the check.
func prepare(p Paths, log *slog.Logger, validate func(configPath string) error) (path, hash string) {
	settings, err := ReadSettings(p)
	if err != nil {
		log.Error("blockyconf.Prepare: the panel's settings cannot be read; starting with config.yml alone",
			"error", err)

		return p.UserConfig(), ""
	}

	hash = Hash(settings)
	marker := Marker{Hash: hash}

	path, err = merge(p, settings, validate)

	switch {
	case errors.Is(err, ErrNotChecked):
		// slow storage at boot is no reason to drop the user's settings; a Blocky that cannot run with them
		// still ends quickly, and the Supervisor falls back
		log.Warn("blockyconf.Prepare: the panel's settings could not be checked; starting with them", "error", err)
	case err != nil:
		log.Error("blockyconf.Prepare: the panel's settings are not applied; starting with config.yml alone",
			"error", err)

		marker.Rejected = true
		marker.Error = err.Error()
	}

	if err := writeMarker(p, marker); err != nil {
		log.Error("blockyconf.Prepare: cannot record which settings are in use", "error", err)
	}

	return path, hash
}

// Reject records that Blocky runs on config.yml alone although the settings with hash were valid.
func Reject(p Paths, hash, reason string) error {
	return writeMarker(p, Marker{Hash: hash, Rejected: true, Error: reason})
}

func merge(p Paths, settings []byte, validate func(configPath string) error) (string, error) {
	if len(bytes.TrimSpace(settings)) == 0 {
		return p.UserConfig(), nil
	}

	userConfig, err := os.ReadFile(p.UserConfig())
	if err != nil {
		return p.UserConfig(), fmt.Errorf("read %s: %w", p.UserConfig(), err)
	}

	st, err := ParseSettings(settings)
	if err != nil {
		return p.UserConfig(), err
	}

	// only the keys the panel manages reach Blocky: a hand-edited key such as ports.http must not
	// override config.yml
	managed, err := st.Marshal()
	if err != nil {
		return p.UserConfig(), err
	}

	if err := os.MkdirAll(p.Merged(), dirMode); err != nil {
		return p.UserConfig(), fmt.Errorf("create %s: %w", p.Merged(), err)
	}

	if err := WriteConfigDir(p.Merged(), userConfig, managed); err != nil {
		return p.UserConfig(), err
	}

	if validate != nil {
		if err := validate(p.Merged()); err != nil {
			if errors.Is(err, ErrNotChecked) {
				return p.Merged(), err
			}

			return p.UserConfig(), fmt.Errorf("blocky cannot load config.yml with these settings: %w", err)
		}
	}

	return p.Merged(), nil
}

// CheckDir is where the panel builds scratch config directories to check settings in.
func (p Paths) CheckDir() string { return filepath.Join(p.DataDir, ".blocky-check") }

func writeMarker(p Paths, m Marker) error {
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode marker: %w", err)
	}

	if err := os.MkdirAll(p.Merged(), dirMode); err != nil {
		return fmt.Errorf("create %s: %w", p.Merged(), err)
	}

	// not .yml: Blocky reads every YAML file in the merged directory
	return writeFile(p.Marker(), b)
}
