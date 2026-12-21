package blockyconf

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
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
	// Categories are the list groups kids devices use besides their profile's, in name order: each one is a
	// blocking.denylists group and the clientGroupsBlock entry of its rulefile.CategoryClient.
	Categories []CategoryGroup
	// NRD are the lists of the NRDGroup of newly registered domains; nil leaves it out. Its name goes into
	// DefaultGroups apart, and every kids client name gets it (nrdClients).
	NRD []string
	// LocalNames are customDNS.mapping entries: a full name (nas.lan) to one address. Blocky merges them with
	// config.yml's own mapping name by name.
	LocalNames map[string]string
}

// localNamesTTL is customDNS.customTTL with local names: devices see a changed address within minutes
// rather than Blocky's default hour.
const localNamesTTL = "5m"

// NRDGroup is the list group of newly registered domains.
const NRDGroup = "nrd"

// nrdClients matches every client name of a kids or quarantined device (rulefile.KidsClient and its
// categories): Blocky adds the groups of every name a pattern matches, so their own groups stay.
const nrdClients = rulefile.KidsClient + "*"

// CategoryGroup is a category's list group.
type CategoryGroup struct {
	Name string
	// Sources are its lists; nil when config.yml defines the group itself.
	Sources []string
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
	CustomDNS *customDNSDoc `yaml:"customDNS,omitempty"`
}

type customDNSDoc struct {
	CustomTTL string            `yaml:"customTTL"`
	Mapping   map[string]string `yaml:"mapping"`
}

type blockingDoc struct {
	BlockType string `yaml:"blockType,omitempty"`
	Loading   *struct {
		RefreshPeriod string `yaml:"refreshPeriod"`
	} `yaml:"loading,omitempty"`
	Denylists         map[string][]string `yaml:"denylists,omitempty"`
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
		s.Categories = categoriesOf(d.Blocking)

		if _, ok := d.Blocking.ClientGroupsBlock[nrdClients]; ok {
			s.NRD = d.Blocking.Denylists[NRDGroup]
		}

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

	if d.CustomDNS != nil && len(d.CustomDNS.Mapping) > 0 {
		s.LocalNames = d.CustomDNS.Mapping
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

	if s.BlockType != "" || s.RefreshPeriod != nil || s.DefaultGroups != nil || len(s.Categories) > 0 ||
		s.NRD != nil {
		d.Blocking = &blockingDoc{BlockType: s.BlockType}

		if s.DefaultGroups != nil {
			d.Blocking.ClientGroupsBlock = map[string][]string{defaultClient: s.DefaultGroups}
		}

		d.Blocking.addCategories(s.Categories)
		d.Blocking.addNRD(s.NRD)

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

	if len(s.LocalNames) > 0 {
		d.CustomDNS = &customDNSDoc{CustomTTL: localNamesTTL, Mapping: s.LocalNames}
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

func categoriesOf(b *blockingDoc) []CategoryGroup {
	var out []CategoryGroup

	// the client names of categories start so (rulefile.CategoryClient)
	prefix := rulefile.CategoryClient("")

	for _, client := range slices.Sorted(maps.Keys(b.ClientGroupsBlock)) {
		if name, ok := strings.CutPrefix(client, prefix); ok && name != "" {
			out = append(out, CategoryGroup{Name: name, Sources: b.Denylists[name]})
		}
	}

	return out
}

func (b *blockingDoc) addCategories(cats []CategoryGroup) {
	if len(cats) == 0 {
		return
	}

	if b.ClientGroupsBlock == nil {
		b.ClientGroupsBlock = map[string][]string{}
	}

	for _, c := range cats {
		b.ClientGroupsBlock[rulefile.CategoryClient(c.Name)] = []string{c.Name}

		if c.Sources != nil {
			if b.Denylists == nil {
				b.Denylists = map[string][]string{}
			}

			b.Denylists[c.Name] = c.Sources
		}
	}
}

func (b *blockingDoc) addNRD(sources []string) {
	if sources == nil {
		return
	}

	if b.ClientGroupsBlock == nil {
		b.ClientGroupsBlock = map[string][]string{}
	}

	if b.Denylists == nil {
		b.Denylists = map[string][]string{}
	}

	b.ClientGroupsBlock[nrdClients] = []string{NRDGroup}
	b.Denylists[NRDGroup] = sources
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
