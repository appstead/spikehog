package panel

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

func bedtimeSchedule() *DeviceSchedule {
	return &DeviceSchedule{
		Blocked: []ScheduleWindow{{Days: []string{"tue", "mon", "mon"}, From: "22:00", To: "07:00"}},
		Allow:   []string{"School.Example", "*.school.example", "school.example."},
	}
}

func bedtimeJSON(t *testing.T) string {
	t.Helper()

	b, err := json.Marshal(bedtimeSchedule())
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func kidsWithSchedule(t *testing.T, d *Devices) string {
	t.Helper()

	observe(t, d, seen("192.168.0.10", macA, 0))
	id := idAt(t, d, "192.168.0.10")
	kids := ProfileKids

	if _, err := d.Update(id, DeviceChange{Profile: &kids, Schedule: bedtimeSchedule()}); err != nil {
		t.Fatal(err)
	}

	return id
}

func TestAScheduleIsStoredOneWayAndReachesTheProfilesFile(t *testing.T) {
	d, _ := testDevices(t)
	id := kidsWithSchedule(t, d)

	got := only(t, d).Schedule
	want := &DeviceSchedule{
		Blocked: []ScheduleWindow{{Days: []string{"mon", "tue"}, From: "22:00", To: "07:00"}},
		Allow:   []string{"*.school.example", "school.example"},
	}
	if got == nil || !slices.EqualFunc(got.Blocked, want.Blocked, func(a, b ScheduleWindow) bool {
		return slices.Equal(a.Days, b.Days) && a.From == b.From && a.To == b.To
	}) || !slices.Equal(got.Allow, want.Allow) {
		t.Fatalf("stored %+v, want %+v", got, want)
	}

	doc := d.Profiles()
	for _, e := range doc.Entries {
		if e.Schedule != id {
			t.Errorf("entry %+v must name the device's schedule", e)
		}
	}

	client := rulefile.ParseProfiles(rulefile.RenderProfiles(doc)).Client(macA, "")
	if !client.Scheduled() || client.ModeAt(time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC)) != rulefile.ModeBlocked {
		t.Fatalf("Monday 23:00 is blocked: %+v", client)
	}
}

func TestAnEmptyScheduleRemovesIt(t *testing.T) {
	d, _ := testDevices(t)
	id := kidsWithSchedule(t, d)

	if _, err := d.Update(id, DeviceChange{Schedule: &DeviceSchedule{}}); err != nil {
		t.Fatal(err)
	}

	if only(t, d).Schedule != nil || len(d.Profiles().Schedules) != 0 {
		t.Fatal("no windows and no domains is no schedule")
	}
}

func TestSchedulesAndOverridesAreValidated(t *testing.T) {
	d, _ := testDevices(t)
	id := kidsWithSchedule(t, d)

	bad := []DeviceSchedule{
		{Blocked: []ScheduleWindow{{Days: []string{"monday"}, From: "22:00", To: "07:00"}}},
		{Blocked: []ScheduleWindow{{Days: []string{"mon"}, From: "24:00", To: "07:00"}}},
		{Blocked: []ScheduleWindow{{Days: []string{"mon"}, From: "7:00", To: "08:00"}}},
		{Blocked: []ScheduleWindow{{From: "22:00", To: "07:00"}}},
		{Allow: []string{"com"}},
		{Blocked: make([]ScheduleWindow, maxScheduleWindows+1)},
	}
	for _, s := range bad {
		if _, err := d.Update(id, DeviceChange{Schedule: &s}); !errors.Is(err, ErrBadSchedule) {
			t.Errorf("%+v: got %v, want ErrBadSchedule", s, err)
		}
	}

	for _, o := range []OverrideChange{{Mode: "kids"}, {Mode: "kids", Minutes: 721}, {Mode: "standard", Minutes: 30}} {
		if _, err := d.Update(id, DeviceChange{Override: &o}); !errors.Is(err, ErrBadOverride) {
			t.Errorf("%+v: got %v, want ErrBadOverride", o, err)
		}
	}

	standard := ProfileStandard
	if _, err := d.Update(id, DeviceChange{Profile: &standard, Override: &OverrideChange{Mode: "blocked", Minutes: 30}}); !errors.Is(err, ErrBadOverride) {
		t.Errorf("an override for a standard device: %v", err)
	}

	if s := only(t, d).Schedule; s == nil || len(s.Blocked) != 1 {
		t.Fatal("a refused change keeps the schedule")
	}
}

func TestAnOverrideLeavesTheProfilesFileWhenItEnds(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.10", macA, 0))
	id := idAt(t, d, "192.168.0.10")
	kids := ProfileKids
	now := t0.Add(time.Hour)

	if _, err := d.Update(id, DeviceChange{Profile: &kids, Override: &OverrideChange{Mode: "blocked", Minutes: 30}}); err != nil {
		t.Fatal(err)
	}

	s, ok := d.Profiles().Schedules[id]
	if !ok || s.Override == nil || !s.Override.Until.Equal(now.Add(30*time.Minute)) || s.ModeAt(now) != rulefile.ModeBlocked {
		t.Fatalf("a pause blocks a kids device without a schedule too: %+v", s)
	}

	d.now = func() time.Time { return now.Add(30 * time.Minute) }

	if doc := d.Profiles(); len(doc.Schedules) != 0 || doc.Entries[0].Schedule != "" {
		t.Fatalf("an ended override is no schedule: %+v", doc)
	}
}

func TestScheduleThroughTheAPI(t *testing.T) {
	h := deviceTarget(t)
	id := h.devicesByMAC()[macA]["id"].(string)

	schedule := bedtimeJSON(t)
	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","schedule":`+schedule+`}`)
	expectStatus(t, res, http.StatusOK)

	dev := h.devicesByMAC()[macA]
	if dev["schedule"] == nil || (dev["mode"] != "kids" && dev["mode"] != "blocked") || dev["modeUntil"] == nil {
		t.Fatalf("a scheduled device shows its timetable and mode: %v", dev)
	}
	if !h.profilesFile().Client(macA, "").Scheduled() {
		t.Fatal("the schedule applies at once")
	}

	res, body := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","schedule":{"blocked":[{"days":["mon"],"from":"9","to":"10"}],"allow":[]}}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_schedule" {
		t.Errorf("error = %v", body["error"])
	}

	res, body = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","override":{"mode":"later","minutes":30}}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_override" {
		t.Errorf("error = %v", body["error"])
	}

	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","override":{"mode":"blocked","minutes":30}}`)
	expectStatus(t, res, http.StatusOK)
	if dev := h.devicesByMAC()[macA]; dev["mode"] != "blocked" || dev["override"] == nil {
		t.Fatalf("a pause blocks now: %v", dev)
	}

	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","schedule":{"blocked":[],"allow":[]},"override":{"mode":"","minutes":0}}`)
	expectStatus(t, res, http.StatusOK)
	if dev := h.devicesByMAC()[macA]; dev["schedule"] != nil || dev["override"] != nil || dev["mode"] != nil {
		t.Fatalf("schedule and override removed: %v", dev)
	}

	_, body = h.do(http.MethodGet, "/api/devices", "")
	if clock, _ := body["clock"].(map[string]any); clock["time"] == "" || clock["zone"] == "" {
		t.Fatalf("the host's clock: %v", body["clock"])
	}
}

func TestADevicesFileCarriesTheSchedule(t *testing.T) {
	src := deviceTarget(t)
	id := src.devicesByMAC()[macA]["id"].(string)
	schedule := bedtimeJSON(t)

	res, _ := src.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","schedule":`+schedule+`}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = src.do(http.MethodGet, "/api/devices/export", "")
	expectStatus(t, res, http.StatusOK)

	dst := deviceTarget(t)
	res, _ = dst.do(http.MethodPost, "/api/devices/import", string(res.raw))
	expectStatus(t, res, http.StatusOK)

	if dev := dst.devicesByMAC()[macA]; dev["schedule"] == nil {
		t.Fatalf("the schedule comes along: %v", dev)
	}
	if !dst.profilesFile().Client(macA, "").Scheduled() {
		t.Fatal("and applies at once")
	}
}
