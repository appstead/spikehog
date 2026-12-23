package rulefile

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ModeBlocked is a kids device's mode inside a blocked window of its schedule: every name answers
// NXDOMAIN except the schedule's allow list. The other mode is ProfileKids.
const ModeBlocked = "blocked"

// Clock is a time of day in minutes after midnight, 0..1439, on the host's wall clock.
type Clock int

const (
	clockLen       = len("15:04")
	minutesPerHour = 60
	daysPerWeek    = 7
)

// ParseClock reads "HH:MM" (24-hour).
func ParseClock(s string) (Clock, error) {
	h, m, ok := strings.Cut(s, ":")
	if !ok || len(s) != clockLen {
		return 0, fmt.Errorf("time %q: want HH:MM", s)
	}

	hours, errH := strconv.Atoi(h)
	minutes, errM := strconv.Atoi(m)

	if errH != nil || errM != nil || hours < 0 || hours > 23 || minutes < 0 || minutes > 59 {
		return 0, fmt.Errorf("time %q: want HH:MM", s)
	}

	return Clock(hours*minutesPerHour + minutes), nil
}

func (c Clock) String() string {
	return fmt.Sprintf("%02d:%02d", int(c)/minutesPerHour, int(c)%minutesPerHour)
}

func clockOf(t time.Time) Clock {
	return Clock(t.Hour()*minutesPerHour + t.Minute())
}

// dayNames is indexed by time.Weekday.
func dayNames() []string {
	return []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
}

// ParseDay reads a day's three-letter English name: "mon".
func ParseDay(s string) (time.Weekday, error) {
	if i := slices.Index(dayNames(), s); i >= 0 {
		return time.Weekday(i), nil
	}

	return 0, fmt.Errorf("day %q: want one of %s", s, strings.Join(dayNames(), ", "))
}

// DayName is the name ParseDay reads.
func DayName(d time.Weekday) string {
	return dayNames()[d%daysPerWeek]
}

// WeekOrder sorts days from Monday: Monday is 0, Sunday 6.
func WeekOrder(d time.Weekday) int {
	return int((d + daysPerWeek - 1) % daysPerWeek)
}

// Window is a weekly time range: from From on each of Days until To, which is on the next day when it is
// not after From (22:00-07:00). From equal to To is a whole day.
type Window struct {
	Days     []time.Weekday
	From, To Clock
}

// Covers reports whether t falls inside w on the wall clock of t's location. A DST change moves no
// window: 22:00 is 22:00 on either side of it.
func (w Window) Covers(t time.Time) bool {
	now := clockOf(t)
	today := t.Weekday()

	if w.From < w.To {
		return slices.Contains(w.Days, today) && now >= w.From && now < w.To
	}

	yesterday := (today + daysPerWeek - 1) % daysPerWeek

	return (slices.Contains(w.Days, today) && now >= w.From) || (slices.Contains(w.Days, yesterday) && now < w.To)
}

func (w Window) String() string {
	days := make([]string, len(w.Days))
	for i, d := range w.Days {
		days[i] = DayName(d)
	}

	return strings.Join(days, ",") + " " + w.From.String() + "-" + w.To.String()
}

// ParseWindow reads what Window.String writes: "mon,tue 22:00-07:00".
func ParseWindow(days, span string) (Window, error) {
	var w Window

	for name := range strings.SplitSeq(days, ",") {
		d, err := ParseDay(name)
		if err != nil {
			return w, err
		}

		if !slices.Contains(w.Days, d) {
			w.Days = append(w.Days, d)
		}
	}

	from, to, ok := strings.Cut(span, "-")
	if !ok {
		return w, fmt.Errorf("window %q: want HH:MM-HH:MM", span)
	}

	var errF, errT error
	w.From, errF = ParseClock(from)
	w.To, errT = ParseClock(to)

	return w, errors.Join(errF, errT)
}

// Override sets a kids device's mode until a time, whatever its schedule says: a pause, or more time.
type Override struct {
	Mode  string
	Until time.Time
}

// Schedule is a kids device's timetable: the windows without internet, the names reachable in them (a
// school site; "example.com" or "*.example.com"), and an override.
type Schedule struct {
	Blocked  []Window
	Allow    []string
	Override *Override
}

// ModeAt is the device's mode at t: ModeBlocked or ProfileKids. Windows are read on the wall clock of t's
// location, which is the host's for time.Now().
func (s Schedule) ModeAt(t time.Time) string {
	if s.Override != nil && t.Before(s.Override.Until) {
		return s.Override.Mode
	}

	for _, w := range s.Blocked {
		if w.Covers(t) {
			return ModeBlocked
		}
	}

	return ProfileKids
}

// changeHorizon bounds NextChange: a weekly schedule changes within a week, or never.
const changeHorizon = 8

// NextChange is the first time after t when ModeAt gives another mode; false when it never does.
func (s Schedule) NextChange(t time.Time) (time.Time, bool) {
	var candidates []time.Time

	if s.Override != nil && t.Before(s.Override.Until) {
		// ModeAt reads the wall clock of its argument's zone; the end may be stored in UTC
		candidates = append(candidates, s.Override.Until.In(t.Location()))
	}

	y, m, d := t.Date()

	for _, w := range s.Blocked {
		for day := -1; day <= changeHorizon; day++ {
			for _, c := range []Clock{w.From, w.To} {
				at := time.Date(y, m, d+day, int(c)/minutesPerHour, int(c)%minutesPerHour, 0, 0, t.Location())
				candidates = append(candidates, at)

				// a wall time a DST change skips: time.Date moves it past the gap, the mode changes when it ends
				if clockOf(at) != c {
					candidates = append(candidates, at.Truncate(time.Hour))
				}
			}
		}
	}

	slices.SortFunc(candidates, func(a, b time.Time) int { return a.Compare(b) })

	now := s.ModeAt(t)
	for _, c := range candidates {
		if c.After(t) && s.ModeAt(c) != now {
			return c, true
		}
	}

	return time.Time{}, false
}

// compiled is a parsed schedule with its allow list ready to match.
type compiled struct {
	Schedule

	allow Set
}

// Client is what the profiles file says about one client.
type Client struct {
	// Profile is ProfileKids, ProfileQuarantine, ProfileIoT, or "" for the default.
	Profile string
	// NoInternet: a quarantined client gets no answers (QuarantineBlock).
	NoInternet bool
	iot        *Set
	// Categories are a kids client's extra list groups (CategoryClient).
	Categories []string
	// PausedUntil: the client gets no answers before then, whatever its profile (BlockPause).
	PausedUntil time.Time
	schedule    *compiled
}

// Paused reports whether the client is paused at t.
func (c Client) Paused(t time.Time) bool {
	return t.Before(c.PausedUntil)
}

// Scheduled reports whether the client has a schedule or an override; its answers should then expire soon.
func (c Client) Scheduled() bool {
	return c.schedule != nil
}

// ModeAt is the client's mode at t: its profile, or ModeBlocked inside a blocked window of its schedule.
func (c Client) ModeAt(t time.Time) string {
	if c.schedule == nil {
		return c.Profile
	}

	return c.schedule.ModeAt(t)
}

// IoTAllows reports whether an iot client may reach name, and the entry of its list that says so.
func (c Client) IoTAllows(name string) (string, bool) {
	if c.iot == nil {
		return "", false
	}

	return c.iot.Match(name)
}

// AllowedWhileBlocked returns the rule of the schedule's allow list that covers name.
func (c Client) AllowedWhileBlocked(name string) (string, bool) {
	if c.schedule == nil {
		return "", false
	}

	return c.schedule.allow.Match(name)
}
