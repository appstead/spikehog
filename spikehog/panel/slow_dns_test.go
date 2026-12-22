package panel

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	quad9      = "tcp+udp:9.9.9.9"
	cloudflare = "https://cloudflare-dns.com/dns-query"
)

// upstreamLog writes n answers from upstream a minute ago, taking ms(i) each.
func upstreamLog(upstream string, n int, ms func(i int) int64) ([]logRow, []int64) {
	rows := make([]logRow, n)
	durations := make([]int64, n)

	for i := range n {
		rows[i] = logRow{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (" + upstream + ")"}
		durations[i] = ms(i)
	}

	return rows, durations
}

func TestUpstreamSpeedsTakeThe95thPercentileOfAnswersFromEachUpstream(t *testing.T) {
	h := newHarness(t)

	// 1..100 ms: the 95th of 100 is 95 ms; of Cloudflare's 40 answers 3 take 900 ms, more than 5 %
	quadRows, quadMs := upstreamLog(quad9, 100, func(i int) int64 { return int64(i + 1) })
	cfRows, cfMs := upstreamLog(cloudflare, 40, func(i int) int64 {
		if i < 3 {
			return 900
		}

		return 5
	})
	// Blocky writes in time order: the answer before the window comes first
	old := []logRow{{20 * time.Minute, time.UTC, "192.168.0.10", "old.example", "RESOLVED", "RESOLVED (" + quad9 + ")"}}
	other := []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "c.example", "CACHED", "CACHED"},
		{time.Minute, time.UTC, "192.168.0.10", "ads.example", "BLOCKED", "BLOCKED (ads: ads.example)"},
	}
	writeBlockyLogWith(t, h.cfg.QueryLogPath(), time.Now(), slices.Concat(old, quadRows, cfRows, other), logOptions{
		durationMs: slices.Concat([]int64{5000}, quadMs, cfMs, []int64{5000, 5000}),
	})

	speeds, err := h.ops.queries.UpstreamSpeeds(t.Context(), time.Now().Add(-slowDNSWindow))
	if err != nil {
		t.Fatal(err)
	}

	want := []UpstreamSpeed{{quad9, 100, 95}, {cloudflare, 40, 900}}
	if !slices.Equal(speeds, want) {
		t.Fatalf("speeds %+v, want %+v", speeds, want)
	}
}

func TestAnUpstreamIsSlowAfterTwoSlowRoundsAndToldOncePerSpell(t *testing.T) {
	w := newSlowDNSWatch()
	now := time.Now()
	slow := []UpstreamSpeed{{quad9, 200, 800}}
	fast := []UpstreamSpeed{{quad9, 200, 40}}

	for i, round := range []struct {
		speeds  []UpstreamSpeed
		told    int
		slowNow bool
	}{
		{slow, 0, false}, // one slow round is a burst
		{slow, 1, true},
		{slow, 0, true}, // still slow: told already
		{fast, 0, false},
		{slow, 0, false},
		{slow, 1, true}, // a new spell is news again
	} {
		told := w.record(round.speeds, now)
		if len(told) != round.told || (len(w.view().Slow) == 1) != round.slowNow {
			t.Fatalf("round %d: told %v, slow %v", i+1, told, w.view().Slow)
		}
	}
}

func TestAQuietOrSlightlySlowUpstreamIsNotSlow(t *testing.T) {
	w := newSlowDNSWatch()

	for range 3 {
		w.record([]UpstreamSpeed{{quad9, slowDNSMinQueries - 1, 2000}, {cloudflare, 500, 300}}, time.Now())
	}

	if v := w.view(); len(v.Slow) != 0 || v.Checked == nil {
		t.Fatalf("view: %+v", v)
	}
}

func TestASlowUpstreamIsNamedOnTheOverviewAndInOneNotification(t *testing.T) {
	h := loggedIn(t)
	channels := h.withChannels()

	res, body := h.do(http.MethodGet, "/api/dns/speed", "")
	expectStatus(t, res, http.StatusOK)
	if len(body["slow"].([]any)) != 0 || body["checked"] != nil {
		t.Fatalf("before the first round: %s", res.raw)
	}

	rows, ms := upstreamLog(quad9, 50, func(int) int64 { return 800 })
	writeBlockyLogWith(t, h.cfg.QueryLogPath(), time.Now(), rows, logOptions{durationMs: ms})

	for range 3 {
		h.ops.slowDNSRound(t.Context(), time.Now())
	}

	res, body = h.do(http.MethodGet, "/api/dns/speed", "")
	expectStatus(t, res, http.StatusOK)
	slow := body["slow"].([]any)
	if len(slow) != 1 || slow[0].(map[string]any)["upstream"] != quad9 || slow[0].(map[string]any)["p95Ms"] != float64(800) {
		t.Fatalf("speed: %s", res.raw)
	}

	var told []string
	for _, m := range channels.messages() {
		if m.path == "/kids-alerts-7f3a" && strings.Contains(m.body, quad9) {
			told = append(told, m.body)
		}
	}

	if len(told) != 1 || !strings.Contains(told[0], "800 мс") {
		t.Fatalf("ntfy messages: %q", told)
	}
}
