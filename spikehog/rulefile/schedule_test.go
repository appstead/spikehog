package rulefile

import (
	"slices"
	"testing"
	"time"
	_ "time/tzdata" // Europe/Kyiv on machines without a zoneinfo database
)

func kyiv(t *testing.T) *time.Location {
	t.Helper()

	loc, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}

	return loc
}

// bedtime blocks Sunday to Thursday nights, 22:00 to 07:00 the next morning.
func bedtime(t *testing.T) Window {
	t.Helper()

	w, err := ParseWindow("sun,mon,tue,wed,thu", "22:00-07:00")
	if err != nil {
		t.Fatal(err)
	}

	return w
}

func TestABlockedWindowCrossesMidnight(t *testing.T) {
	loc := kyiv(t)
	s := Schedule{Blocked: []Window{bedtime(t)}}

	cases := []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 21, 21, 59, 0, 0, loc), ProfileKids}, // Monday evening
		{time.Date(2026, 12, 21, 22, 0, 0, 0, loc), ModeBlocked},
		{time.Date(2026, 12, 22, 6, 59, 0, 0, loc), ModeBlocked}, // Tuesday morning, Monday's night
		{time.Date(2026, 12, 22, 7, 0, 0, 0, loc), ProfileKids},  // the end is exclusive
		{time.Date(2026, 12, 25, 23, 0, 0, 0, loc), ProfileKids}, // Friday night is not in the days
		{time.Date(2026, 12, 26, 6, 0, 0, 0, loc), ProfileKids},  // nor Saturday morning
		{time.Date(2026, 12, 25, 6, 0, 0, 0, loc), ModeBlocked},  // Friday morning: Thursday's night
	}
	for _, c := range cases {
		if got := s.ModeAt(c.at); got != c.want {
			t.Errorf("%s: got %s, want %s", c.at.Format("Mon 15:04"), got, c.want)
		}
	}
}

func TestAWindowFollowsTheWallClockAcrossDST(t *testing.T) {
	loc := kyiv(t)
	s := Schedule{Blocked: []Window{bedtime(t)}}

	// Kyiv moves its clocks from 03:00 to 04:00 on 29 March 2026 (a Sunday) and back on 25 October
	spring := time.Date(2026, 3, 29, 6, 30, 0, 0, loc)
	if s.ModeAt(spring) != ProfileKids {
		t.Error("Saturday night is not in the days, so Sunday morning is free")
	}

	night := time.Date(2026, 3, 29, 22, 30, 0, 0, loc)
	if s.ModeAt(night) != ModeBlocked || s.ModeAt(night.Add(8*time.Hour+29*time.Minute)) != ModeBlocked {
		t.Error("Sunday 22:30 to Monday 06:59 is blocked")
	}

	autumn := time.Date(2026, 10, 25, 22, 0, 0, 0, loc) // Sunday, hours after the change
	end, ok := s.NextChange(autumn)
	if !ok || !end.Equal(time.Date(2026, 10, 26, 7, 0, 0, 0, loc)) {
		t.Errorf("the block ends at 07:00 wall time, got %v", end)
	}

	// the hour 03:00-04:00 does not exist on 29 March; a window ending at 03:30 ends at 04:00 instead
	early, _ := ParseWindow("sat", "23:00-03:30")
	s = Schedule{Blocked: []Window{early}}
	if end, ok := s.NextChange(time.Date(2026, 3, 29, 1, 0, 0, 0, loc)); !ok ||
		!end.Equal(time.Date(2026, 3, 29, 4, 0, 0, 0, loc)) {
		t.Errorf("a skipped end time: got %v", end)
	}
}

func TestAnOverrideWinsUntilItEnds(t *testing.T) {
	loc := kyiv(t)
	now := time.Date(2026, 12, 21, 22, 30, 0, 0, loc)
	s := Schedule{
		Blocked:  []Window{bedtime(t)},
		Override: &Override{Mode: ProfileKids, Until: now.Add(30 * time.Minute)},
	}

	if s.ModeAt(now) != ProfileKids {
		t.Fatal("30 more minutes means no block now")
	}
	if s.ModeAt(now.Add(30*time.Minute)) != ModeBlocked {
		t.Fatal("the override ends by itself")
	}
	if end, ok := s.NextChange(now); !ok || !end.Equal(now.Add(30*time.Minute)) {
		t.Errorf("next change = %v, want the override's end", end)
	}

	s.Override = &Override{Mode: ModeBlocked, Until: time.Date(2026, 12, 21, 16, 0, 0, 0, loc)}
	if s.ModeAt(time.Date(2026, 12, 21, 15, 0, 0, 0, loc)) != ModeBlocked {
		t.Error("a pause blocks outside the windows too")
	}
}

func TestAnOverrideStoredInUTCEndsOnTheLocalWallClock(t *testing.T) {
	loc := kyiv(t)
	now := time.Date(2026, 12, 21, 22, 30, 0, 0, loc)
	// the panel keeps an override's end in UTC: 20:30 UTC is before 22:00, but 22:30 in Kyiv is not
	until := now.Add(30 * time.Minute).UTC()
	s := Schedule{Blocked: []Window{bedtime(t)}, Override: &Override{Mode: ProfileKids, Until: until}}

	if end, ok := s.NextChange(now); !ok || !end.Equal(until) {
		t.Errorf("next change = %v, want the override's end %v", end, until)
	}
}

func TestAScheduleWithoutWindowsNeverChanges(t *testing.T) {
	if _, ok := (Schedule{}).NextChange(time.Now()); ok {
		t.Fatal("no windows, no change")
	}
}

func TestSchedulesRoundTripThroughTheProfilesFile(t *testing.T) {
	until := time.Unix(1_800_000_000, 0)
	raw := RenderProfiles(ProfilesDoc{
		Entries: []ProfileEntry{
			{Profile: ProfileKids, Client: "3c:28:6d:11:22:b0", Schedule: "d1"},
			{Profile: ProfileKids, Client: "192.168.0.20"},
		},
		Schedules: map[string]Schedule{"d1": {
			Blocked:  []Window{bedtime(t)},
			Allow:    []string{"*.school.example"},
			Override: &Override{Mode: ModeBlocked, Until: until},
		}},
	})
	raw = append(raw, []byte("schedule d1 noday 22:00-07:00\noverride d1 maybe 1\nschedule d1 mon 25:00-07:00\n")...)

	p := ParseProfiles(raw)

	c := p.Client("3c:28:6d:11:22:b0", "")
	if !c.Scheduled() || c.Profile != ProfileKids {
		t.Fatalf("got %+v", c)
	}
	if !slices.Equal(c.schedule.Blocked[0].Days, bedtime(t).Days) || len(c.schedule.Blocked) != 1 {
		t.Errorf("windows = %+v; bad lines must be skipped", c.schedule.Blocked)
	}
	if rule, ok := c.AllowedWhileBlocked("www.school.example"); !ok || rule != "*.school.example" {
		t.Errorf("allow list: %q %v", rule, ok)
	}
	if o := c.schedule.Override; o == nil || o.Mode != ModeBlocked || !o.Until.Equal(until) {
		t.Errorf("override = %+v", o)
	}
	if c.ModeAt(until.Add(-time.Minute)) != ModeBlocked {
		t.Error("the override applies")
	}

	if plain := p.Client("", "192.168.0.20"); plain.Scheduled() || plain.ModeAt(until) != ProfileKids {
		t.Errorf("a kids device without a schedule: %+v", plain)
	}
}
