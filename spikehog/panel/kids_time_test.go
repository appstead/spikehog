package panel

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// kidsAtBedtime is a kids device named Tablet with bedtimeSchedule (Monday and Tuesday, 22:00 to 07:00).
func kidsAtBedtime(t *testing.T, h *harness) string {
	t.Helper()

	fakeResolver(t, RulesPathsFor(h.cfg).Dir)
	id := newDeviceSeen(t, h)
	name, kids := "Tablet", ProfileKids

	if _, err := h.ops.devices.Update(id, DeviceChange{Name: &name, Profile: &kids, Schedule: bedtimeSchedule()}); err != nil {
		t.Fatal(err)
	}

	return id
}

func TestBedtimeIsToldWithAButtonForMoreTime(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	id := kidsAtBedtime(t, h)
	monday := time.Date(2026, 12, 21, 21, 59, 0, 0, time.Local)
	sent := len(b.called("sendMessage"))

	h.ops.kidsTimeRound(t.Context(), monday)
	h.ops.kidsTimeRound(t.Context(), monday.Add(2*time.Minute))
	h.ops.kidsTimeRound(t.Context(), monday.Add(3*time.Minute))

	msgs := b.called("sendMessage")[sent:]
	if len(msgs) != 1 {
		t.Fatalf("want one message when bedtime starts, got %v", msgs)
	}
	if text := msgs[0]["text"].(string); !strings.Contains(text, "«Tablet»") || !strings.Contains(text, "до 07:00") {
		t.Fatalf("message: %q", text)
	}

	now := monday.Add(5 * time.Minute)
	h.ops.devices.now = func() time.Time { return now }
	h.ops.notify.now = h.ops.devices.now
	b.press(b.buttonsOf(t)["+30 хв"], testChat, 42)
	h.ops.telegramRound(t.Context())

	dev, _ := h.ops.devices.Get(id)
	if o := dev.activeOverride(now); o == nil || o.Mode != rulefile.ProfileKids || !o.Until.Equal(now.Add(30*time.Minute)) {
		t.Fatalf("override: %+v", dev.Override)
	}
	if a := b.lastAnswer(t); a != "Додано 30 хв о 22:04, до 22:34." {
		t.Fatalf("answer: %q", a)
	}
}

func TestBedtimeIsNotToldWhenTheUserAlreadyDecided(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	id := kidsAtBedtime(t, h)
	tuesday := time.Date(2026, 12, 22, 21, 50, 0, 0, time.Local)
	sent := len(b.called("sendMessage"))

	// more time given before bedtime: the device keeps its internet, nothing to tell
	h.ops.devices.now = func() time.Time { return tuesday }
	more := &OverrideChange{Mode: rulefile.ProfileKids, Minutes: 60}
	if _, err := h.ops.devices.Update(id, DeviceChange{Override: more}); err != nil {
		t.Fatal(err)
	}
	h.ops.kidsTimeRound(t.Context(), tuesday)
	h.ops.kidsTimeRound(t.Context(), tuesday.Add(15*time.Minute))

	// the event switched off
	monday := time.Date(2026, 12, 21, 21, 59, 0, 0, time.Local)
	res, _ := h.do(http.MethodPut, "/api/notifications",
		`{"events":{"newDevice":true,"threat":true,"dnsDown":true,"anomaly":true,"report":true,"kidsTime":false}}`)
	expectStatus(t, res, http.StatusOK)
	h.ops.kidsTimeRound(t.Context(), monday)
	h.ops.kidsTimeRound(t.Context(), monday.Add(2*time.Minute))

	if msgs := b.called("sendMessage")[sent:]; len(msgs) != 0 {
		t.Fatalf("messages: %v", msgs)
	}
}

func TestBedtimeIsFoundOnlyAtItsStart(t *testing.T) {
	n := &notifier{kidsBlocked: map[string]bool{}}
	kids := storedDevice{ID: "a", Profile: ProfileKids, Schedule: bedtimeSchedule()}
	plain := storedDevice{ID: "b", Schedule: bedtimeSchedule()}
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local) }

	for _, c := range []struct {
		at   time.Time
		devs []storedDevice
		want int
	}{
		{at(21, 23, 0), []storedDevice{kids, plain}, 0}, // the panel starts during bedtime: no message
		{at(22, 8, 0), []storedDevice{kids, plain}, 0},
		{at(22, 22, 1), []storedDevice{kids, plain}, 1}, // only the kids device
		{at(22, 22, 2), []storedDevice{kids}, 0},
		{at(23, 8, 0), nil, 0}, // removed: forgotten
		{at(23, 22, 1), []storedDevice{kids}, 0},
	} {
		if got := n.kidsStarted(c.devs, c.at); len(got) != c.want {
			t.Fatalf("%s: %d started, want %d", c.at, len(got), c.want)
		}
	}
	if len(n.kidsBlocked) != 1 {
		t.Fatalf("remembered %v", n.kidsBlocked)
	}
}
