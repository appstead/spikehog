package panel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/0xERR0R/blocky/spikehog/neigh"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// SiteCause says who decides a site check's answer.
type SiteCause string

const (
	// CausePaused: protection is paused, so nothing is blocked.
	CausePaused SiteCause = "paused"
	// CausePause, CauseIoT, CauseQuarantine and CauseSchedule: the device's own settings
	// (rulefile.Client.Decide).
	CausePause      SiteCause = rulefile.BlockPause
	CauseIoT        SiteCause = rulefile.BlockIoT
	CauseQuarantine SiteCause = rulefile.BlockQuarantine
	CauseSchedule   SiteCause = rulefile.BlockSchedule
	// CauseRule: one of the user's block rules (the panel's or config/denylist.txt).
	CauseRule SiteCause = "rule"
	// CauseList: a blocklist group; BlockedBy names it.
	CauseList SiteCause = "list"
	// CauseAllowRule: an allow rule lets the site past the lists.
	CauseAllowRule SiteCause = "allowRule"
	// CauseNone: nothing blocks the site.
	CauseNone SiteCause = "none"
)

// SiteCheck is the answer to "why does this site (not) work", for one device or for any device without a
// profile.
type SiteCheck struct {
	Domain string `json:"domain"`
	// Device is the device asked about; nil for a device without a profile.
	Device  *SiteCheckDevice `json:"device"`
	Blocked bool             `json:"blocked"`
	Cause   SiteCause        `json:"cause"`
	// BlockedBy are the lists or rules that block the site, as the journal shows them.
	BlockedBy []BlockMatch `json:"blockedBy"`
	// Rules are the user's allow and block rules that cover the domain.
	Rules []Rule `json:"rules"`
	// Until is when the device's pause ends (CausePause), or when its schedule lets it back on (CauseSchedule)
	// if it changes within a week.
	Until *time.Time `json:"until,omitempty"`
}

// SiteCheckDevice names the device a check is for.
type SiteCheckDevice struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	IP      string  `json:"ip"`
	Profile Profile `json:"profile"`
}

// CheckSite answers why domain is blocked or not, for the device with deviceID ("" for one without a
// profile), at now. The device's own settings are decided by rulefile.Client.Decide as the DNS server does;
// the lists and rules by Blocky itself, asked once per client name the device has (Blocky logs those
// lookups as queries from the panel's machine).
func (o *Ops) CheckSite(ctx context.Context, input, deviceID string, now time.Time) (SiteCheck, error) {
	domain, err := NormalizeDomain(input)
	if err != nil {
		return SiteCheck{}, err
	}

	domain = strings.TrimPrefix(domain, wildcardPrefix)

	rules, err := o.ListRules()
	if err != nil {
		return SiteCheck{}, err
	}

	check := SiteCheck{Domain: domain, BlockedBy: []BlockMatch{}, Rules: coveringRules(rules.Rules, domain)}

	var (
		client rulefile.Client
		d      storedDevice
	)

	if deviceID != "" {
		var ok bool
		if d, ok = o.devices.Get(deviceID); !ok {
			return SiteCheck{}, ErrDeviceNotFound
		}

		check.Device = &SiteCheckDevice{ID: d.ID, Name: d.Name, IP: d.IP(), Profile: d.profile()}
		client = o.rules.ProfileClient(d.MAC, neigh.Key(net.ParseIP(d.IP())))
	}

	st, err := o.Status(ctx)
	if err != nil {
		return SiteCheck{}, err
	}

	if !st.Enabled {
		check.Cause = CausePaused

		return check, nil
	}

	verdict := client.Decide(domain, now)
	if verdict.Block != "" {
		check.Blocked, check.Cause = true, SiteCause(verdict.Block)
		switch verdict.Block {
		case rulefile.BlockPause:
			until := client.PausedUntil.UTC()
			check.Until = &until
		case rulefile.BlockSchedule:
			check.Until = scheduleEnd(&d, now)
		}

		return check, nil
	}

	return o.checkLists(ctx, check, verdict.ClientNames)
}

// checkLists asks Blocky once per client name ("" when there is none): a block for any of them blocks the
// device, as the union of their list groups does.
func (o *Ops) checkLists(ctx context.Context, check SiteCheck, names []string) (SiteCheck, error) {
	if len(names) == 0 {
		names = []string{""}
	}

	for _, name := range names {
		res, err := o.blocky.Query(ctx, check.Domain, name)
		if err != nil {
			return SiteCheck{}, &BlockyError{Op: "site check", Err: err}
		}

		if res.ResponseType != blockyBlocked {
			continue
		}

		check.Blocked = true

		for _, m := range parseBlockReason(res.Reason) {
			if !slices.Contains(check.BlockedBy, m) {
				check.BlockedBy = append(check.BlockedBy, m)
			}
		}
	}

	switch {
	case check.Blocked && slices.ContainsFunc(check.BlockedBy, byUserRule):
		check.Cause = CauseRule
	case check.Blocked:
		check.Cause = CauseList
	case slices.ContainsFunc(check.Rules, func(r Rule) bool { return r.Action == ActionAllow }):
		check.Cause = CauseAllowRule
	default:
		check.Cause = CauseNone
	}

	return check, nil
}

// byUserRule: a block by the user's rules, which Blocky reports under rulefile.Group.
func byUserRule(m BlockMatch) bool { return m.List == rulefile.Group }

// scheduleEnd is when a kids device's schedule next changes; nil when it does not within a week.
func scheduleEnd(d *storedDevice, now time.Time) *time.Time {
	s, ok := d.timetable(now)
	if !ok {
		return nil
	}

	end, ok := s.NextChange(now)
	if !ok {
		return nil
	}

	end = end.UTC()

	return &end
}

// handleSiteCheck serves GET /api/check/site?domain=…&device=….
func (s *Server) handleSiteCheck(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	check, err := s.CheckSite(r.Context(), q.Get("domain"), q.Get("device"), time.Now())
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, check)
	case errors.Is(err, ErrBadDomain), errors.Is(err, ErrTooBroad):
		s.ruleError(w, "Server.handleSiteCheck", err)
	case errors.Is(err, ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
	default:
		s.writeBlockyError(w, err)
	}
}
