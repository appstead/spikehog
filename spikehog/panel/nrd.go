package panel

import (
	"errors"
	"slices"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

// NRD levels: which list of newly registered domains Blocky blocks for every device.
const (
	NRDOff = "off"
	// NRDGenerated: domains of the last 7 days that look machine-made (DGA); ~650k, +5 MiB.
	NRDGenerated = "generated"
	// NRDAll: every domain of the last 7 days; ~4M, +40-70 MiB and ~60 MB per download.
	NRDAll = "all"
	// NRDCustom: config.yml defines the group itself; only a view, never a change.
	NRDCustom = "custom"
)

// nrdSources are the lists of each level (hagezi's NRD lists, plain domains).
func nrdSources() map[string]string {
	return map[string]string{
		NRDGenerated: "https://cdn.jsdelivr.net/gh/hagezi/nrd@latest/domains/dga7.txt",
		NRDAll:       "https://cdn.jsdelivr.net/gh/hagezi/nrd@latest/domains/nrd7.txt",
	}
}

var errBadNRD = errors.New("nrd must be off, generated or all")

// nrdLevelOf is the level of a config Blocky loaded.
func nrdLevelOf(cfg *config.Config) string {
	if !slices.Contains(defaultGroupsOf(cfg), blockyconf.NRDGroup) {
		return NRDOff
	}

	sources := cfg.Blocking.Denylists[blockyconf.NRDGroup]
	if len(sources) == 1 {
		if level, ok := nrdLevelOfSource(sources[0].String()); ok {
			return level
		}
	}

	return NRDCustom
}

func nrdLevelOfSource(source string) (string, bool) {
	for level, s := range nrdSources() {
		if s == source {
			return level, true
		}
	}

	return "", false
}

// nrdChange sets st's NRD lists and default groups to level; nil changes nothing.
func nrdChange(st *blockyconf.Settings, base settingsBase, level *string) error {
	if level == nil {
		return nil
	}

	switch *level {
	case NRDOff:
		st.NRD = nil
	case NRDGenerated, NRDAll:
		st.NRD = []string{nrdSources()[*level]}
	default:
		return errBadNRD
	}

	// the default groups after the other changes: the settings' own list once it has one
	running := base.defaultGroups
	if st.DefaultGroups != nil {
		running = st.DefaultGroups
	}

	st.DefaultGroups = withGroup(st.DefaultGroups, running, blockyconf.NRDGroup, *level != NRDOff)

	return nil
}

// nrdOfSettings is the level a saved settings file asks for, for a backup; "" when it does not say.
func nrdOfSettings(st blockyconf.Settings) string {
	if len(st.NRD) == 1 {
		if level, ok := nrdLevelOfSource(st.NRD[0]); ok {
			return level
		}
	}

	if st.DefaultGroups != nil && !slices.Contains(st.DefaultGroups, blockyconf.NRDGroup) {
		return NRDOff
	}

	return ""
}
