package panel

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const (
	maxScheduleWindows = 14
	maxScheduleAllow   = 50
	maxOverride        = 12 * time.Hour
)

var (
	// ErrBadSchedule is a schedule the panel cannot store; the error says what is wrong.
	ErrBadSchedule = errors.New("invalid schedule")
	// ErrBadOverride is an override with an unknown mode or a length out of range, or more time (kids) for a
	// device that is not a kids device.
	ErrBadOverride = fmt.Errorf("an override is blocked (a pause, any device) or kids (more time, a kids device) "+
		"for 1 to %d minutes", int(maxOverride/time.Minute))
)

// DeviceSchedule is a kids device's timetable as the API and devices.json spell it: the weekly windows
// without internet, and the domains reachable in them.
type DeviceSchedule struct {
	Blocked []ScheduleWindow `json:"blocked"`
	Allow   []string         `json:"allow"`
}

// ScheduleWindow is from From on each of Days until To ("22:00" to "07:00" ends the next morning), on the
// spikehog host's clock. Days are "mon" … "sun".
type ScheduleWindow struct {
	Days []string `json:"days"`
	From string   `json:"from"`
	To   string   `json:"to"`
}

// DeviceOverride sets a device's mode until a time: a pause for any device, or more time for a kids device
// whatever its schedule says.
type DeviceOverride struct {
	// Mode is rulefile.ModeBlocked (a pause: no internet now) or rulefile.ProfileKids (more time).
	Mode  string    `json:"mode"`
	Until time.Time `json:"until"`
}

// OverrideChange starts an override for Minutes from now; an empty Mode ends the current one.
type OverrideChange struct {
	Mode    string `json:"mode"`
	Minutes int    `json:"minutes"`
}

// normalized checks a schedule and spells it one way: days in week order, domains normalized and sorted.
// A schedule with no windows and no domains is none (nil).
func (s DeviceSchedule) normalized() (*DeviceSchedule, error) {
	if len(s.Blocked) > maxScheduleWindows || len(s.Allow) > maxScheduleAllow {
		return nil, fmt.Errorf("%w: at most %d windows and %d domains", ErrBadSchedule, maxScheduleWindows,
			maxScheduleAllow)
	}

	out := DeviceSchedule{Blocked: []ScheduleWindow{}, Allow: []string{}}

	for _, w := range s.Blocked {
		rw, err := rulefile.ParseWindow(strings.Join(w.Days, ","), w.From+"-"+w.To)
		if err != nil || len(w.Days) == 0 {
			return nil, fmt.Errorf("%w: a window needs days (mon … sun) and times HH:MM", ErrBadSchedule)
		}

		out.Blocked = append(out.Blocked, windowOf(rw))
	}

	for _, d := range s.Allow {
		domain, err := NormalizeDomain(d)
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrBadSchedule, d, err)
		}

		if !slices.Contains(out.Allow, domain) {
			out.Allow = append(out.Allow, domain)
		}
	}

	slices.Sort(out.Allow)

	if len(out.Blocked) == 0 && len(out.Allow) == 0 {
		return nil, nil //nolint:nilnil // no schedule is a valid answer, not a missing one
	}

	return &out, nil
}

// windowOf spells a parsed window the API's way, its days in week order from Monday.
func windowOf(w rulefile.Window) ScheduleWindow {
	days := slices.Clone(w.Days)
	slices.SortFunc(days, func(a, b time.Weekday) int { return rulefile.WeekOrder(a) - rulefile.WeekOrder(b) })

	names := make([]string, len(days))
	for i, d := range days {
		names[i] = rulefile.DayName(d)
	}

	return ScheduleWindow{Days: names, From: w.From.String(), To: w.To.String()}
}

// rule is the schedule as rulesresolver reads it; s was normalized, so it parses.
func (s *DeviceSchedule) rule() rulefile.Schedule {
	var out rulefile.Schedule

	if s == nil {
		return out
	}

	for _, w := range s.Blocked {
		if rw, err := rulefile.ParseWindow(strings.Join(w.Days, ","), w.From+"-"+w.To); err == nil {
			out.Blocked = append(out.Blocked, rw)
		}
	}

	out.Allow = slices.Clone(s.Allow)

	return out
}

// override turns a change into an override starting at now; nil ends the current one.
func (c OverrideChange) override(now time.Time) (*DeviceOverride, error) {
	if c.Mode == "" {
		return nil, nil //nolint:nilnil // ending an override is a valid change
	}

	d := time.Duration(c.Minutes) * time.Minute
	if (c.Mode != rulefile.ModeBlocked && c.Mode != rulefile.ProfileKids) || d <= 0 || d > maxOverride {
		return nil, ErrBadOverride
	}

	return &DeviceOverride{Mode: c.Mode, Until: now.Add(d).UTC().Truncate(time.Second)}, nil
}

// lasts checks an override from a file: whether it still lasts at now, or why it is not one.
func (o DeviceOverride) lasts(now time.Time) (bool, error) {
	if (o.Mode != rulefile.ModeBlocked && o.Mode != rulefile.ProfileKids) || o.Until.Sub(now) > maxOverride+time.Hour {
		return false, ErrBadOverride
	}

	return now.Before(o.Until), nil
}

// pausedUntil is when the device's pause ends; false when it is not paused at now.
func (d *storedDevice) pausedUntil(now time.Time) (time.Time, bool) {
	if o := d.activeOverride(now); o != nil && o.Mode == rulefile.ModeBlocked {
		return o.Until, true
	}

	return time.Time{}, false
}

// activeOverride is the device's override while it lasts.
func (d *storedDevice) activeOverride(now time.Time) *DeviceOverride {
	if d.Override == nil || !now.Before(d.Override.Until) {
		return nil
	}

	return d.Override
}

// timetable is what rulesresolver gets for a kids device, and whether it needs one at all.
func (d *storedDevice) timetable(now time.Time) (rulefile.Schedule, bool) {
	o := d.activeOverride(now)
	if d.profile() != ProfileKids || (d.Schedule == nil && o == nil) {
		return rulefile.Schedule{}, false
	}

	s := d.Schedule.rule()
	if o != nil {
		s.Override = &rulefile.Override{Mode: o.Mode, Until: o.Until}
	}

	return s, true
}

// HostClock is the spikehog host's wall clock: schedules run on it.
type HostClock struct {
	// Time is "HH:MM"; Zone is the zone's abbreviation (EET) or its offset.
	Time string `json:"time"`
	Zone string `json:"zone"`
}

func hostClock(now time.Time) HostClock {
	zone, _ := now.Zone()

	return HostClock{Time: now.Format("15:04"), Zone: zone}
}
