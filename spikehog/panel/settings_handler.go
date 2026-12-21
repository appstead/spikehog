package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

// Providers the settings screen offers; any other default upstream group is "custom".
const (
	ProviderSecure     = "secure"
	ProviderCloudflare = "cloudflare"
	ProviderGoogle     = "google"
	ProviderCustom     = "custom"
)

// presets are the providers with a fixed server list.
func presets() map[string][]string {
	return map[string][]string{
		ProviderSecure:     {"https://dns.quad9.net/dns-query", "https://security.cloudflare-dns.com/dns-query"},
		ProviderCloudflare: {"https://cloudflare-dns.com/dns-query"},
		ProviderGoogle:     {"https://dns.google/dns-query"},
	}
}

const (
	blockTypeZeroIP   = "zeroIp"
	blockTypeNXDomain = "nxDomain"
	blockTypeCustom   = "custom"

	codeBadSettings = "bad_settings"
	// codeBadLocalName: a local name or its address cannot be used.
	codeBadLocalName = "bad_local_name"
	codeBadUpstream  = "bad_upstream"

	maxCustomServers   = 4
	maxServerLength    = 256
	minRefreshPeriod   = time.Hour
	maxRefreshPeriod   = 7 * 24 * time.Hour
	maxLogRetentionDay = 365

	// dohGroup is config.yml's list group of encrypted DNS servers, which devices could use to go around
	// spikehog; kids devices always get it, the others when the setting blockBypass is on.
	dohGroup = "doh"
)

// Apply states of the panel's settings.
const (
	// ApplyApplied: Blocky runs with the saved settings.
	ApplyApplied = "applied"
	// ApplyPending: Blocky is restarting with them.
	ApplyPending = "pending"
	// ApplyRejected: Blocky could not run with them and runs on config.yml alone.
	ApplyRejected = "rejected"
	// ApplyUnsupported: nothing restarts Blocky (it was not started by spikehog-dns).
	ApplyUnsupported = "unsupported"
)

type settingsView struct {
	Provider string `json:"provider"`
	// Servers are the default upstreams as Blocky spells them.
	Servers          []string `json:"servers"`
	BlockType        string   `json:"blockType"`
	RefreshPeriodSec int      `json:"refreshPeriodSec"`
	Rebinding        bool     `json:"rebinding"`
	Prefetching      bool     `json:"prefetching"`
	LogRetentionDays uint64   `json:"logRetentionDays"`
	// BlockBypass: devices without a profile are blocked from encrypted DNS servers too (dohGroup).
	BlockBypass bool `json:"blockBypass"`
	// BypassAvailable: config.yml has dohGroup (one from before 0.4 does not).
	BypassAvailable bool `json:"bypassAvailable"`
	// NRD is the newly registered domains level: off, generated, all, or custom (config.yml's own group).
	NRD string `json:"nrd"`
	// LocalSuffix and LocalNames are the names the panel gives addresses on the home network (nas.lan).
	LocalSuffix string      `json:"localSuffix"`
	LocalNames  []LocalName `json:"localNames"`
	// LogBytes is the query log's size on disk.
	LogBytes int64  `json:"logBytes"`
	Apply    string `json:"apply"`
}

// settingsChange is a PUT /api/settings body; a missing field keeps its value.
type settingsChange struct {
	Provider         *string  `json:"provider,omitempty"`
	Servers          []string `json:"servers,omitempty"`
	BlockType        *string  `json:"blockType,omitempty"`
	RefreshPeriodSec *int     `json:"refreshPeriodSec,omitempty"`
	Rebinding        *bool    `json:"rebinding,omitempty"`
	Prefetching      *bool    `json:"prefetching,omitempty"`
	LogRetentionDays *int     `json:"logRetentionDays,omitempty"`
	BlockBypass      *bool    `json:"blockBypass,omitempty"`
	NRD              *string  `json:"nrd,omitempty"`
	// LocalNames replace every local name; with LocalSuffix alone, the saved names move to that suffix.
	LocalNames  *[]LocalName `json:"localNames,omitempty"`
	LocalSuffix *string      `json:"localSuffix,omitempty"`
}

// settingsStore serializes changes to the panel's settings.yml.
type settingsStore struct {
	mu    sync.Mutex
	paths blockyconf.Paths
	// probe checks custom upstreams before they are saved; nil is probeUpstreams(upstreamProbeTimeout).
	probe upstreamProbe

	// viewMu guards the last view Blocky's loader gave, keyed by settingsKey: the loader writes a scratch
	// directory, which a read should not do on an SD card.
	viewMu  sync.Mutex
	viewKey string
	view    settingsView
}

// settingsKey identifies config.yml and settings.yml by their content.
func settingsKey(userConfig, settings []byte) string {
	return blockyconf.Hash(userConfig) + blockyconf.Hash(settings)
}

func (s *settingsStore) cachedView(key string) (settingsView, bool) {
	s.viewMu.Lock()
	defer s.viewMu.Unlock()

	return s.view, s.viewKey == key
}

func (s *settingsStore) rememberView(key string, view settingsView) {
	s.viewMu.Lock()
	defer s.viewMu.Unlock()

	s.viewKey, s.view = key, view
}

// errBadSettings is a change Blocky would not accept; its text is for the log only.
var errBadSettings = errors.New("invalid settings")

// handleSettings serves GET /api/settings: what Blocky runs with, and whether the panel's settings apply.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	view, err := s.Settings(r.Context())

	switch {
	case errors.Is(err, errConfigUnreadable):
		s.log.Error("Server.handleSettings: config.yml with the panel's settings cannot be read", "error", err)
		writeError(w, http.StatusInternalServerError, "config_unreadable", "config.yml cannot be read")
	case err != nil:
		s.serverError(w, "read settings", err)
	default:
		writeJSON(w, http.StatusOK, view)
	}
}

// handleChangeSettings serves PUT /api/settings: saves the change; spikehog-dns restarts Blocky with it.
func (s *Server) handleChangeSettings(w http.ResponseWriter, r *http.Request) {
	var change settingsChange
	if !readJSON(w, r, &change) {
		return
	}

	view, err := s.ChangeSettings(r.Context(), change)
	if bad, ok := errors.AsType[*SettingsError](err); ok {
		writeError(w, http.StatusUnprocessableEntity, bad.Code, bad.Message)

		return
	}
	if err != nil {
		s.serverError(w, "change settings", err)

		return
	}

	writeJSON(w, http.StatusOK, view)
}

// errConfigUnreadable: config.yml, with or without the panel's settings, cannot be loaded.
var errConfigUnreadable = errors.New("config.yml cannot be read")

// SettingsError is a settings change refused as invalid: Code and Message are for the user.
type SettingsError struct {
	Code    string
	Message string
}

func (e *SettingsError) Error() string { return e.Code + ": " + e.Message }

// Settings is what Blocky runs with, and whether the panel's settings apply.
func (o *Ops) Settings(ctx context.Context) (settingsView, error) {
	settings, err := blockyconf.ReadSettings(o.settings.paths)
	if err != nil {
		return settingsView{}, err
	}

	view, err := o.settingsView(ctx, settings)
	if err != nil {
		return settingsView{}, fmt.Errorf("%w: %w", errConfigUnreadable, err)
	}

	return view, nil
}

// ChangeSettings saves a change that Blocky accepts; spikehog-dns restarts Blocky with it. A change Blocky
// would refuse is a *SettingsError and saves nothing.
func (o *Ops) ChangeSettings(ctx context.Context, change settingsChange) (settingsView, error) {
	o.settings.mu.Lock()
	defer o.settings.mu.Unlock()

	current, err := blockyconf.ReadSettings(o.settings.paths)
	if err != nil {
		return settingsView{}, fmt.Errorf("read settings: %w", err)
	}

	running, err := o.loadWith(current)
	if errors.Is(err, errBadSettings) {
		// edited by hand into something Blocky rejects: the change starts over from config.yml
		o.log.Warn("Ops.ChangeSettings: the saved settings are invalid and are replaced", "error", err)

		current = nil
		running, _ = o.loadWith(nil)
	}

	next, code, err := applyChange(baseOf(current, running), change)
	if err != nil {
		return settingsView{}, &SettingsError{Code: code, Message: err.Error()}
	}

	cfg, err := o.loadWith(next)
	if err != nil {
		o.log.Warn("Ops.ChangeSettings: Blocky would reject the settings", "error", err)

		return settingsView{}, &SettingsError{Code: codeBadSettings, Message: "the DNS server cannot run with these settings"}
	}

	if err := o.checkCustomUpstreams(ctx, change, cfg); err != nil {
		return settingsView{}, err
	}

	if err := writeFileAtomic(o.settings.paths.Settings(), next, secretFileMode); err != nil {
		return settingsView{}, fmt.Errorf("write settings: %w", err)
	}

	o.log.Info("Ops.ChangeSettings: settings saved; the DNS server restarts with them")
	o.settingsSaved()

	view, err := o.settingsView(ctx, next)
	if err != nil {
		return settingsView{}, fmt.Errorf("read the saved settings: %w", err)
	}

	return view, nil
}

// settingsBase is what a settings change applies to.
type settingsBase struct {
	// current is the saved settings file.
	current []byte
	// defaultGroups are the list groups Blocky gives devices without a profile with current settings.
	defaultGroups []string
	// hasDoH: config.yml defines dohGroup.
	hasDoH bool
}

// baseOf is the base for a change to current, which Blocky loaded as cfg; cfg is nil when it could not.
func baseOf(current []byte, cfg *config.Config) settingsBase {
	base := settingsBase{current: current}
	if cfg != nil {
		base.defaultGroups = defaultGroupsOf(cfg)
		base.hasDoH = len(cfg.Blocking.Denylists[dohGroup]) > 0
	}

	return base
}

// defaultGroupsOf is clientGroupsBlock's default entry of a loaded config.
func defaultGroupsOf(cfg *config.Config) []string {
	return cfg.Blocking.ClientGroupsBlock[upstreamDefaultGroup]
}

// applyChange validates change and returns the new settings file, or the error code and reason.
func applyChange(base settingsBase, change settingsChange) ([]byte, string, error) {
	st, err := blockyconf.ParseSettings(base.current)
	if err != nil {
		// the panel wrote this file; a broken one is replaced rather than kept
		st = blockyconf.Settings{}
	}

	if code, err := upstreamsChange(&st, change); err != nil {
		return nil, code, err
	}

	if change.BlockType != nil {
		if *change.BlockType != blockTypeZeroIP && *change.BlockType != blockTypeNXDomain {
			return nil, codeBadSettings, errors.New("blockType must be zeroIp or nxDomain")
		}

		st.BlockType = *change.BlockType
	}

	if change.RefreshPeriodSec != nil {
		d := time.Duration(*change.RefreshPeriodSec) * time.Second
		if d < minRefreshPeriod || d > maxRefreshPeriod {
			return nil, codeBadSettings, errors.New("refreshPeriodSec must be between 1 hour and 7 days")
		}

		st.RefreshPeriod = &d
	}

	if change.LogRetentionDays != nil {
		if *change.LogRetentionDays < 1 || *change.LogRetentionDays > maxLogRetentionDay {
			return nil, codeBadSettings, fmt.Errorf("logRetentionDays must be 1..%d", maxLogRetentionDay)
		}

		st.LogRetentionDays = change.LogRetentionDays
	}

	if change.Rebinding != nil {
		st.Rebinding = change.Rebinding
	}

	if change.Prefetching != nil {
		st.Prefetching = change.Prefetching
	}

	if err := groupsChange(&st, base, change); err != nil {
		return nil, codeBadSettings, err
	}

	if err := localNamesChange(&st, change.LocalNames, change.LocalSuffix); err != nil {
		return nil, codeBadLocalName, err
	}

	b, err := st.Marshal()
	if err != nil {
		return nil, codeBadSettings, err
	}

	return b, "", nil
}

// upstreamsChange applies a change of provider and servers; it returns the error code with an error.
func upstreamsChange(st *blockyconf.Settings, change settingsChange) (string, error) {
	if change.Provider == nil {
		if change.Servers != nil {
			return codeBadSettings, errors.New("servers need provider custom")
		}

		return "", nil
	}

	ups, code, err := upstreamsFor(*change.Provider, change.Servers)
	if err != nil {
		return code, err
	}

	st.Upstreams = ups

	return "", nil
}

// groupsChange applies the changes to the default groups: encrypted DNS bypass, then newly registered domains.
func groupsChange(st *blockyconf.Settings, base settingsBase, change settingsChange) error {
	var err error
	if st.DefaultGroups, err = bypassGroups(st.DefaultGroups, base, change.BlockBypass); err != nil {
		return err
	}

	return nrdChange(st, base, change.NRD)
}

// bypassGroups is the settings' default groups (saved) with dohGroup switched on or off; nil changes nothing.
func bypassGroups(saved []string, base settingsBase, on *bool) ([]string, error) {
	if on == nil {
		return saved, nil
	}

	// Blocky's loader accepts a group config.yml does not define, and then blocks nothing with it
	if *on && !base.hasDoH {
		return nil, errors.New("config.yml has no " + dohGroup + " list group")
	}

	return withGroup(saved, base.defaultGroups, dohGroup, *on), nil
}

// withGroup adds group to the default groups Blocky runs with, or takes it out. saved is the settings'
// own list: nil while config.yml decides, and it stays as it is when the change would change nothing.
func withGroup(saved, running []string, group string, on bool) []string {
	if slices.Contains(running, group) == on {
		return saved
	}

	if on {
		return append(slices.Clone(running), group)
	}

	out := slices.DeleteFunc(slices.Clone(running), func(g string) bool { return g == group })
	if out == nil {
		out = []string{}
	}

	return out
}

func upstreamsFor(provider string, servers []string) ([]string, string, error) {
	if provider != ProviderCustom {
		ups, ok := presets()[provider]
		if !ok || servers != nil {
			return nil, codeBadSettings, errors.New("unknown provider, or servers without provider custom")
		}

		return ups, "", nil
	}

	if len(servers) == 0 || len(servers) > maxCustomServers {
		return nil, codeBadUpstream, fmt.Errorf("custom needs 1..%d servers", maxCustomServers)
	}

	out := make([]string, 0, len(servers))
	for _, srv := range servers {
		srv = strings.TrimSpace(srv)
		if srv == "" || len(srv) > maxServerLength {
			return nil, codeBadUpstream, errors.New("a server address is empty or too long")
		}
		if _, err := config.ParseUpstream(srv); err != nil {
			return nil, codeBadUpstream, fmt.Errorf("server %q: %w", srv, err)
		}

		out = append(out, srv)
	}

	return out, "", nil
}

// loadWith checks settings with Blocky's loader, on top of config.yml.
func (o *Ops) loadWith(settings []byte) (*config.Config, error) {
	userConfig, err := os.ReadFile(o.settings.paths.UserConfig())
	if err != nil {
		return nil, fmt.Errorf("read config.yml: %w", err)
	}

	return o.load(userConfig, settings)
}

// load runs Blocky's loader and keeps the view of what it accepted, so that reads need not run it again.
func (o *Ops) load(userConfig, settings []byte) (*config.Config, error) {
	cfg, err := loadBlockyConfig(userConfig, settings, o.settings.paths.CheckDir())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errBadSettings, err)
	}

	o.settings.rememberView(settingsKey(userConfig, settings), viewOf(cfg, settings))

	return cfg, nil
}

// settingsView shows what Blocky runs with. Settings it rejects leave it on config.yml alone, so then the
// view is config.yml's, and the apply state says so.
func (o *Ops) settingsView(ctx context.Context, settings []byte) (settingsView, error) {
	view, err := o.loadedView(settings)
	if err != nil {
		return settingsView{}, err
	}

	view.LogBytes = fileSizes(o.cfg.QueryLogPath(), o.cfg.QueryLogPath()+"-wal")
	view.Apply = o.applyState(ctx, settings)

	return view, nil
}

// loadedView is the part of the view that comes from Blocky's loader; it runs only when config.yml or
// settings changed since it last ran.
func (o *Ops) loadedView(settings []byte) (settingsView, error) {
	userConfig, err := os.ReadFile(o.settings.paths.UserConfig())
	if err != nil {
		return settingsView{}, fmt.Errorf("read config.yml: %w", err)
	}

	key := settingsKey(userConfig, settings)
	if view, ok := o.settings.cachedView(key); ok {
		return view, nil
	}

	shown := settings

	cfg, err := o.load(userConfig, settings)
	if errors.Is(err, errBadSettings) {
		o.log.Warn("Ops.settingsView: the saved settings are invalid; showing config.yml", "error", err)

		shown = nil
		cfg, err = o.load(userConfig, nil)
	}
	if err != nil {
		return settingsView{}, err
	}

	view := viewOf(cfg, shown)
	o.settings.rememberView(key, view)

	return view, nil
}

// viewOf is what the settings screen shows of a config Blocky loaded with settings. Local names come from
// settings: config.yml's own customDNS entries are not the panel's to edit.
func viewOf(cfg *config.Config, settings []byte) settingsView {
	servers := make([]string, 0, len(cfg.Upstreams.Groups[upstreamDefaultGroup]))
	for _, u := range cfg.Upstreams.Groups[upstreamDefaultGroup] {
		servers = append(servers, u.String())
	}

	// unreadable settings were replaced by config.yml alone (loadedView), so they show no names either
	st, _ := blockyconf.ParseSettings(settings)
	suffix, names := localNamesOf(st)

	return settingsView{
		LocalSuffix:      suffix,
		LocalNames:       names,
		Provider:         providerOf(servers),
		Servers:          servers,
		BlockType:        blockTypeOf(cfg.Blocking.BlockType),
		RefreshPeriodSec: int(max(time.Duration(cfg.Blocking.Loading.RefreshPeriod), 0) / time.Second),
		Rebinding:        cfg.RebindingProtection.Enable,
		Prefetching:      cfg.Caching.Prefetching,
		LogRetentionDays: cfg.QueryLog.LogRetentionDays,
		BlockBypass:      slices.Contains(defaultGroupsOf(cfg), dohGroup),
		BypassAvailable:  len(cfg.Blocking.Denylists[dohGroup]) > 0,
		NRD:              nrdLevelOf(cfg),
	}
}

const upstreamDefaultGroup = "default"

// providerOf names the provider whose servers are exactly these, in any order.
func providerOf(servers []string) string {
	have := slices.Sorted(slices.Values(servers))

	for name, ups := range presets() {
		want := make([]string, 0, len(ups))
		for _, u := range ups {
			parsed, err := config.ParseUpstream(u)
			if err != nil {
				continue
			}

			want = append(want, parsed.String())
		}

		slices.Sort(want)

		if slices.Equal(have, want) {
			return name
		}
	}

	return ProviderCustom
}

func blockTypeOf(t string) string {
	switch {
	case strings.EqualFold(t, blockTypeZeroIP):
		return blockTypeZeroIP
	case strings.EqualFold(t, blockTypeNXDomain):
		return blockTypeNXDomain
	default:
		return blockTypeCustom
	}
}

// applyState: applied once Blocky started with these settings and answers again.
func (o *Ops) applyState(ctx context.Context, settings []byte) string {
	m, ok, err := blockyconf.ReadMarker(o.settings.paths)
	if err != nil {
		o.log.Warn("Ops.applyState: the DNS server's settings marker cannot be read", "error", err)

		return ApplyPending
	}

	switch {
	case !ok:
		return ApplyUnsupported
	case m.Hash != blockyconf.Hash(settings):
		return ApplyPending
	case m.Rejected:
		return ApplyRejected
	}

	if _, err := o.blocky.Status(ctx); err != nil {
		return ApplyPending
	}

	return ApplyApplied
}

func fileSizes(paths ...string) int64 {
	var total int64

	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			total += fi.Size()
		}
	}

	return total
}
