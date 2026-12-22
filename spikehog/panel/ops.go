package panel

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/spikehog/oui"
)

// Ops is what the panel does for a user, apart from HTTP: the web API calls it, and so can other front
// ends. It never reaches Blocky except through Blocky, so Blocky's API stays local.
type Ops struct {
	cfg       Config
	blocky    *Blocky
	queries   *QueryLog
	rules     *Rules
	devices   *Devices
	activity  *activityCache
	refresher *listRefresher
	settings  *settingsStore
	// neighbours maps IP addresses to MAC addresses (the host's neighbour table); vendors names their brands.
	neighbours func() (map[string]string, error)
	vendors    oui.Table
	// applyWait is how long a rule change waits for Blocky to use it.
	applyWait time.Duration
	// profilesMu keeps a profile snapshot and its write together (syncProfiles).
	profilesMu sync.Mutex
	// notify tells the user about new devices, threats and a DNS server that stopped (notify*.go).
	notify *notifier
	// anomalies are the findings of the anomaly passes (anomaly*.go).
	anomalies *anomalyStore
	// reportCache and reportState: the weekly report (report.go).
	reportCache reportCache
	reportState *reportState
	// nightly are the backups the panel writes by itself (nightly_backup.go).
	nightly *nightlyBackups
	// prefs are the panel's own choices, shared with Server; updates is the release check (update.go).
	prefs   *preferencesStore
	updates *updateChecker
	// release is the running release (the build's version).
	release string
	// dhcp is the panel's side of spikehog-dhcp (dhcp.go).
	dhcp *dhcpService
	// slowDNS is the upstreams' speed from round to round (slow_dns.go).
	slowDNS *slowDNSWatch
	// hostAddrs are this machine's addresses (pause.go: its role).
	hostAddrs func() []netip.Addr
	// standby is this spikehog's primary, when it is a standby; standbys, its standbys when it is a primary.
	standby  *standbyLink
	standbys *standbyRegistry
	// settingsSaved runs after settings.yml changed: the HTTPS certificate follows the local names.
	settingsSaved func()
	log           *slog.Logger
}

// ErrBadDuration: a pause must last 1 minute to maxPause.
var ErrBadDuration = errors.New("minutes must be between 1 and 1440")

// BlockyError is a failed call to Blocky's API; Op names the call.
type BlockyError struct {
	Op  string
	Err error
}

func (e *BlockyError) Error() string { return "blocky " + e.Op + ": " + e.Err.Error() }

func (e *BlockyError) Unwrap() error { return e.Err }

type protectionStatus struct {
	// Enabled is false while blocking is paused or switched off.
	Enabled bool `json:"enabled"`
	// ResumesInSec is set during a timed pause.
	ResumesInSec int `json:"resumesInSec,omitempty"`
}

// Status says whether blocking is on, and for how long it stays paused.
func (o *Ops) Status(ctx context.Context) (protectionStatus, error) {
	st, err := o.blocky.Status(ctx)
	if err != nil {
		return protectionStatus{}, &BlockyError{Op: "status", Err: err}
	}

	return protectionStatus{Enabled: st.Enabled, ResumesInSec: st.AutoEnableInSec}, nil
}

// Pause stops blocking for minutes; actor names who asked, for the log.
func (o *Ops) Pause(ctx context.Context, minutes int, actor string) (protectionStatus, error) {
	d := time.Duration(minutes) * time.Minute
	if d <= 0 || d > maxPause {
		return protectionStatus{}, ErrBadDuration
	}

	if err := o.blocky.Pause(ctx, d); err != nil {
		return protectionStatus{}, &BlockyError{Op: "pause", Err: err}
	}

	o.log.Info("protection paused", "minutes", minutes, "client", actor)

	return o.Status(ctx)
}

// Resume turns blocking back on.
func (o *Ops) Resume(ctx context.Context, actor string) (protectionStatus, error) {
	if err := o.blocky.Resume(ctx); err != nil {
		return protectionStatus{}, &BlockyError{Op: "resume", Err: err}
	}

	o.log.Info("protection resumed", "client", actor)

	return o.Status(ctx)
}

// Stats is Blocky's statistics as Blocky sends them; ErrStatsDisabled when config.yml turns them off.
func (o *Ops) Stats(ctx context.Context) (json.RawMessage, error) {
	raw, err := o.blocky.Stats(ctx)
	if errors.Is(err, ErrStatsDisabled) {
		return nil, err
	}
	if err != nil {
		return nil, &BlockyError{Op: "stats", Err: err}
	}

	return raw, nil
}

// topOverview is how many domains and devices each overview list keeps.
const topOverview = 10

// overview is the network at a glance, for an assistant.
type overview struct {
	Protection protectionStatus `json:"protection"`
	// Last24h is absent while Blocky's statistics are off.
	Last24h *dayStats    `json:"last24h,omitempty"`
	Devices DeviceCounts `json:"devices"`
}

type dayStats struct {
	Queries      int     `json:"queries"`
	Blocked      int     `json:"blocked"`
	CacheHitRate float64 `json:"cacheHitRate"`
	// TopDomains, TopBlockedDomains and TopClients are the most frequent, busiest first; a client is an IP
	// address.
	TopDomains        []nameCount `json:"topDomains"`
	TopBlockedDomains []nameCount `json:"topBlockedDomains"`
	TopClients        []nameCount `json:"topClients"`
}

type nameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// blockyStats is the part of Blocky's /api/stats the overview uses.
type blockyStats struct {
	Summary struct {
		Queries      int     `json:"queries"`
		Blocked      int     `json:"blocked"`
		CacheHitRate float64 `json:"cacheHitRate"`
	} `json:"summary"`
	TopDomains        []nameCount `json:"topDomains"`
	TopBlockedDomains []nameCount `json:"topBlockedDomains"`
	TopClients        []nameCount `json:"topClients"`
}

// Overview is protection, the last 24 hours and the device counts.
func (o *Ops) Overview(ctx context.Context) (overview, error) {
	st, err := o.Status(ctx)
	if err != nil {
		return overview{}, err
	}

	ov := overview{Protection: st}

	day, err := o.dayStats(ctx)

	switch {
	case errors.Is(err, ErrStatsDisabled):
	case err != nil:
		return overview{}, err
	default:
		ov.Last24h = &day
	}

	devices, err := o.Devices(ctx)
	if err != nil {
		return overview{}, err
	}

	ov.Devices = devices.Counts

	return ov, nil
}

// dayStats is Blocky's last 24 hours; ErrStatsDisabled while statistics are off.
func (o *Ops) dayStats(ctx context.Context) (dayStats, error) {
	raw, err := o.Stats(ctx)
	if err != nil {
		return dayStats{}, err
	}

	var bs blockyStats
	if err := json.Unmarshal(raw, &bs); err != nil {
		return dayStats{}, &BlockyError{Op: "stats", Err: err}
	}

	return dayStats{
		Queries:           bs.Summary.Queries,
		Blocked:           bs.Summary.Blocked,
		CacheHitRate:      bs.Summary.CacheHitRate,
		TopDomains:        firstN(bs.TopDomains, topOverview),
		TopBlockedDomains: firstN(bs.TopBlockedDomains, topOverview),
		TopClients:        firstN(bs.TopClients, topOverview),
	}, nil
}

func firstN[T any](s []T, n int) []T {
	if s == nil {
		return []T{}
	}

	return s[:min(len(s), n)]
}
