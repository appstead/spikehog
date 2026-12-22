package panel

import (
	"strings"
	"testing"
	"time"
)

func TestServerTextsAreUkrainianUntilALanguageIsSaved(t *testing.T) {
	h := loggedIn(t)

	if got := h.ops.lang(); got != LangUK {
		t.Fatalf("an install without a saved language speaks %q", got)
	}

	if err := h.ops.prefs.Set(Preferences{Language: LangEN}); err != nil {
		t.Fatal(err)
	}
	if got := h.ops.lang(); got != LangEN {
		t.Fatalf("after saving English it speaks %q", got)
	}
}

func TestTelegramSpeaksTheSavedLanguage(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	if err := h.ops.prefs.Set(Preferences{Language: LangEN}); err != nil {
		t.Fatal(err)
	}

	quarantinedDevice(t, h)

	msgs := b.called("sendMessage")
	if len(msgs) == 0 || !strings.Contains(msgs[len(msgs)-1]["text"].(string), "a new device in the network") {
		t.Fatalf("messages: %v", msgs)
	}

	buttons := b.buttonsOf(t)
	if len(buttons) != 2 || buttons["Allow"] == "" || buttons["Keep in quarantine"] == "" {
		t.Fatalf("buttons: %v", buttons)
	}

	b.press(buttons["Allow"], testChat, 42)
	h.ops.telegramRound(t.Context())

	if a := b.lastAnswer(t); !strings.HasPrefix(a, "Allowed at ") {
		t.Fatalf("answer: %q", a)
	}
}

func TestKidsTimeSpeaksTheSavedLanguage(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	if err := h.ops.prefs.Set(Preferences{Language: LangEN}); err != nil {
		t.Fatal(err)
	}

	kidsAtBedtime(t, h)
	monday := time.Date(2026, 12, 21, 21, 59, 0, 0, time.Local)
	sent := len(b.called("sendMessage"))

	h.ops.kidsTimeRound(t.Context(), monday)
	h.ops.kidsTimeRound(t.Context(), monday.Add(2*time.Minute))

	msgs := b.called("sendMessage")[sent:]
	if len(msgs) != 1 {
		t.Fatalf("want one message, got %v", msgs)
	}
	if text := msgs[0]["text"].(string); !strings.Contains(text, "“Tablet”") || !strings.Contains(text, "until 07:00") {
		t.Fatalf("message: %q", text)
	}

	now := monday.Add(5 * time.Minute)
	h.ops.devices.now = func() time.Time { return now }
	h.ops.notify.now = h.ops.devices.now
	b.press(b.buttonsOf(t)["+30 min"], testChat, 42)
	h.ops.telegramRound(t.Context())

	if a := b.lastAnswer(t); a != "30 min added at 22:04, until 22:34." {
		t.Fatalf("answer: %q", a)
	}
}

func TestAnomalyTextInEnglish(t *testing.T) {
	a := Anomaly{Kind: AnomalyFlood, IP: "10.0.0.1", Count: 900, Baseline: 40}

	want := "spikehog: Tablet (10.0.0.1) made 900 queries in 10 minutes, where about 40 is usual. " +
		"Look at the device's journal in the panel."
	if got := anomalyText(a, "Tablet", LangEN); got != want {
		t.Fatalf("got %q", got)
	}
}
