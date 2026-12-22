package panel

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// defaultBlockTTL is Blocky's default blocking.blockTTL (config/blocking.go).
const defaultBlockTTL = 6 * time.Hour

// CacheTimes say how long devices may keep a DNS answer they got from spikehog.
type CacheTimes struct {
	// Blocked is blocking.blockTTL: the TTL of a blocked answer.
	Blocked time.Duration
	// Resolved is caching.maxTime, the cap Blocky puts on every other TTL; 0 means no cap (unknown).
	Resolved time.Duration
}

type blockyTimes struct {
	Blocking struct {
		BlockTTL string `yaml:"blockTTL"`
	} `yaml:"blocking"`
	Caching struct {
		MaxTime string `yaml:"maxTime"`
	} `yaml:"caching"`
}

// ReadCacheTimes reads the TTL settings from Blocky's config.yml. A missing file gives Blocky's defaults.
func ReadCacheTimes(path string) (CacheTimes, error) {
	t := CacheTimes{Blocked: defaultBlockTTL}

	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return t, fmt.Errorf("read %s: %w", path, err)
	}

	var cfg blockyTimes
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return t, fmt.Errorf("parse %s: %w", path, err)
	}

	if cfg.Blocking.BlockTTL != "" {
		if t.Blocked, err = parseBlockyDuration(cfg.Blocking.BlockTTL); err != nil {
			return t, fmt.Errorf("blocking.blockTTL: %w", err)
		}
	}

	if cfg.Caching.MaxTime != "" {
		if t.Resolved, err = parseBlockyDuration(cfg.Caching.MaxTime); err != nil {
			return t, fmt.Errorf("caching.maxTime: %w", err)
		}

		t.Resolved = max(t.Resolved, 0) // below 0 turns the cache off, which caps nothing
	}

	return t, nil
}

// parseBlockyDuration reads a duration the way Blocky does (config/duration.go): a bare number is minutes.
func parseBlockyDuration(s string) (time.Duration, error) {
	if minutes, err := strconv.ParseInt(s, 10, 32); err == nil {
		return time.Duration(minutes) * time.Minute, nil
	}

	return time.ParseDuration(s)
}

type blockyClientGroups struct {
	Blocking struct {
		ClientGroupsBlock map[string][]string `yaml:"clientGroupsBlock"`
	} `yaml:"blocking"`
}

// KidsGroups returns the list groups config.yml gives kids devices (clientGroupsBlock[rulefile.KidsClient]);
// none means the kids profile gives safe search only (a config.yml from before profiles).
func KidsGroups(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var cfg blockyClientGroups
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	return cfg.Blocking.ClientGroupsBlock[rulefile.KidsClient], nil
}

// defaultRefreshPeriod is Blocky's default blocking.loading.refreshPeriod (config/blocking.go).
const defaultRefreshPeriod = 4 * time.Hour

// ListConfig is what config.yml says about the denylists.
type ListConfig struct {
	// Denylists maps a list group to its sources: URLs, files or inline rules.
	Denylists map[string][]string
	// ClientGroups maps a client name ("default", rulefile.KidsClient, …) to the groups it is blocked by.
	ClientGroups map[string][]string
	// RefreshPeriod is how often Blocky downloads the lists again; 0 or less means never.
	RefreshPeriod time.Duration
}

type blockyLists struct {
	Blocking struct {
		Denylists         map[string][]string `yaml:"denylists"`
		ClientGroupsBlock map[string][]string `yaml:"clientGroupsBlock"`
		Loading           struct {
			RefreshPeriod string `yaml:"refreshPeriod"`
		} `yaml:"loading"`
	} `yaml:"blocking"`
}

// ReadListConfig reads the denylists from Blocky's config.yml with settings, the panel's YAML, on top, the
// way Blocky merges the two. A missing file gives no lists.
func ReadListConfig(path string, settings []byte) (ListConfig, error) {
	lc := ListConfig{RefreshPeriod: defaultRefreshPeriod}

	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return lc, nil
	}
	if err != nil {
		return lc, fmt.Errorf("read %s: %w", path, err)
	}

	var cfg blockyLists
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return lc, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := yaml.Unmarshal(settings, &cfg); err != nil {
		return lc, fmt.Errorf("parse the panel's settings: %w", err)
	}

	lc.Denylists = cfg.Blocking.Denylists
	lc.ClientGroups = cfg.Blocking.ClientGroupsBlock

	if p := cfg.Blocking.Loading.RefreshPeriod; p != "" {
		if lc.RefreshPeriod, err = parseBlockyDuration(p); err != nil {
			return lc, fmt.Errorf("blocking.loading.refreshPeriod: %w", err)
		}
	}

	return lc, nil
}
