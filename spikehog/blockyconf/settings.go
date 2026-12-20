package blockyconf

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Settings are the config.yml keys the panel manages. A zero field is not set: config.yml decides.
type Settings struct {
	// Upstreams replace upstreams.groups.default.
	Upstreams []string
	// BlockType is blocking.blockType: zeroIp or nxDomain.
	BlockType string
	// RefreshPeriod is blocking.loading.refreshPeriod.
	RefreshPeriod *time.Duration
	// Rebinding is rebindingProtection.enable.
	Rebinding *bool
	// Prefetching is caching.prefetching.
	Prefetching *bool
	// LogRetentionDays is queryLog.logRetentionDays.
	LogRetentionDays *int
	// DefaultGroups replace blocking.clientGroupsBlock.default: the list groups of devices without a profile.
	DefaultGroups []string
}

// settingsDoc is Settings in config.yml's shape; Blocky merges maps key by key and replaces lists.
type settingsDoc struct {
	Upstreams *struct {
		Groups struct {
			Default []string `yaml:"default"`
		} `yaml:"groups"`
	} `yaml:"upstreams,omitempty"`
	Blocking            *blockingDoc `yaml:"blocking,omitempty"`
	RebindingProtection *struct {
		Enable bool `yaml:"enable"`
	} `yaml:"rebindingProtection,omitempty"`
	Caching *struct {
		Prefetching bool `yaml:"prefetching"`
	} `yaml:"caching,omitempty"`
	QueryLog *struct {
		LogRetentionDays int `yaml:"logRetentionDays"`
	} `yaml:"queryLog,omitempty"`
}

type blockingDoc struct {
	BlockType string `yaml:"blockType,omitempty"`
	Loading   *struct {
		RefreshPeriod string `yaml:"refreshPeriod"`
	} `yaml:"loading,omitempty"`
	ClientGroupsBlock map[string][]string `yaml:"clientGroupsBlock,omitempty"`
}

// defaultClient is clientGroupsBlock's entry for every client without one of its own.
const defaultClient = "default"

const header = "# Written by the spikehog panel (Settings); it overrides the same keys of config.yml.\n"

// ParseSettings reads a settings file the panel wrote; empty input is no settings.
func ParseSettings(b []byte) (Settings, error) {
	var d settingsDoc
	if err := yaml.Unmarshal(b, &d); err != nil {
		return Settings{}, fmt.Errorf("parse settings: %w", err)
	}

	var s Settings

	if d.Upstreams != nil {
		s.Upstreams = d.Upstreams.Groups.Default
	}

	if d.Blocking != nil {
		s.BlockType = d.Blocking.BlockType
		s.DefaultGroups = d.Blocking.ClientGroupsBlock[defaultClient]

		if d.Blocking.Loading != nil {
			p, err := parseDuration(d.Blocking.Loading.RefreshPeriod)
			if err != nil {
				return Settings{}, fmt.Errorf("blocking.loading.refreshPeriod: %w", err)
			}

			s.RefreshPeriod = &p
		}
	}

	if d.RebindingProtection != nil {
		s.Rebinding = &d.RebindingProtection.Enable
	}

	if d.Caching != nil {
		s.Prefetching = &d.Caching.Prefetching
	}

	if d.QueryLog != nil {
		s.LogRetentionDays = &d.QueryLog.LogRetentionDays
	}

	return s, nil
}

// Marshal renders the settings as a config.yml fragment; no settings give a header-only file.
func (s Settings) Marshal() ([]byte, error) {
	var d settingsDoc

	if s.Upstreams != nil {
		d.Upstreams = &struct {
			Groups struct {
				Default []string `yaml:"default"`
			} `yaml:"groups"`
		}{}
		d.Upstreams.Groups.Default = s.Upstreams
	}

	if s.BlockType != "" || s.RefreshPeriod != nil || s.DefaultGroups != nil {
		d.Blocking = &blockingDoc{BlockType: s.BlockType}

		if s.DefaultGroups != nil {
			d.Blocking.ClientGroupsBlock = map[string][]string{defaultClient: s.DefaultGroups}
		}

		if s.RefreshPeriod != nil {
			d.Blocking.Loading = &struct {
				RefreshPeriod string `yaml:"refreshPeriod"`
			}{RefreshPeriod: formatDuration(*s.RefreshPeriod)}
		}
	}

	if s.Rebinding != nil {
		d.RebindingProtection = &struct {
			Enable bool `yaml:"enable"`
		}{Enable: *s.Rebinding}
	}

	if s.Prefetching != nil {
		d.Caching = &struct {
			Prefetching bool `yaml:"prefetching"`
		}{Prefetching: *s.Prefetching}
	}

	if s.LogRetentionDays != nil {
		d.QueryLog = &struct {
			LogRetentionDays int `yaml:"logRetentionDays"`
		}{LogRetentionDays: *s.LogRetentionDays}
	}

	body, err := yaml.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("encode settings: %w", err)
	}
	if strings.TrimSpace(string(body)) == "{}" {
		body = nil
	}

	return append([]byte(header), body...), nil
}

// formatDuration writes whole hours as "6h", the way config.yml spells them.
func formatDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return strconv.FormatInt(int64(d/time.Hour), 10) + "h"
	}

	return d.String()
}

// parseDuration reads a duration the way Blocky does (config/duration.go): a bare number is minutes.
func parseDuration(s string) (time.Duration, error) {
	if minutes, err := strconv.ParseInt(s, 10, 32); err == nil {
		return time.Duration(minutes) * time.Minute, nil
	}

	return time.ParseDuration(s)
}
