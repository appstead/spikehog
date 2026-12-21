package panel

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"time"
)

// randomLabel is a deterministic random label of n characters from base32's alphabet, as DGAs and
// tunnels make.
func randomLabel(r *rand.Rand, n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"

	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[r.IntN(len(alphabet))]
	}

	return string(b)
}

func nxNames(client string, names ...string) []WindowName {
	out := make([]WindowName, 0, len(names))
	for _, n := range names {
		out = append(out, WindowName{Client: client, Name: n, NX: true})
	}

	return out
}

func kinds(found []finding) []string {
	out := make([]string, 0, len(found))
	for _, f := range found {
		out = append(out, f.Kind+":"+f.IP+":"+f.Domain)
	}

	return out
}

func TestManySitesThatDoNotExistAreADGAFinding(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))

	dga := make([]string, 0, 60)
	oneSite := make([]string, 0, 60)
	local := make([]string, 0, 3*60)

	for i := range 60 {
		dga = append(dga, randomLabel(r, 12)+[]string{".com", ".net", ".info"}[i%3])
		oneSite = append(oneSite, randomLabel(r, 8)+".dead-cdn.com")
		local = append(local, randomLabel(r, 10)+".lan", randomLabel(r, 10), "4.3.2.1.in-addr.arpa")
	}

	w := QueryWindow{
		Queries: map[string]int{"10.0.0.1": 70, "10.0.0.2": 70, "10.0.0.3": 200, "10.0.0.4": 1000},
		Names: append(append(append(nxNames("10.0.0.1", dga...), nxNames("10.0.0.2", oneSite...)...),
			nxNames("10.0.0.3", local...)...), nxNames("10.0.0.4", dga...)...),
	}

	found := detectAnomalies(w, nil)
	if len(found) != 1 || found[0].Kind != AnomalyDGA || found[0].IP != "10.0.0.1" {
		// .2: one dead site; .3: local names and reverse lookups; .4: a busy device, 6% of it
		t.Fatalf("found %v, want one dga on 10.0.0.1", kinds(found))
	}
	if found[0].Count != 60 || len(found[0].Examples) != maxAnomalyExamples {
		t.Errorf("count %d, examples %v", found[0].Count, found[0].Examples)
	}
}

func TestLongRandomNamesUnderOneSiteAreATunnel(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))

	tunnel := make([]WindowName, 0, 60+tunnelNames)
	few := make([]WindowName, 0, tunnelNames)
	plain := make([]WindowName, 0, 60)

	for i := range 60 {
		tunnel = append(tunnel, WindowName{Client: "10.0.0.1", Name: randomLabel(r, 40) + ".t.tunnel-test.com"})
		if i < tunnelNames-1 {
			few = append(few, WindowName{Client: "10.0.0.2", Name: randomLabel(r, 40) + ".t.tunnel-test.com"})
		}
		// long but far from random
		plain = append(plain, WindowName{Client: "10.0.0.3",
			Name: fmt.Sprintf("aaaaabbbbbcccccdddddeeeeefffff%02d.cdn.example.com", i)})
	}

	w := QueryWindow{
		Queries: map[string]int{"10.0.0.1": 60, "10.0.0.2": 60, "10.0.0.3": 60},
		Names:   append(append(tunnel, few...), plain...),
	}

	found := detectAnomalies(w, nil)
	if got := kinds(found); len(got) != 1 || got[0] != "tunnel:10.0.0.1:tunnel-test.com" {
		t.Fatalf("found %v, want one tunnel to tunnel-test.com from 10.0.0.1", got)
	}
}

func TestAFloodIsMeasuredAgainstTheDevicesOwnDay(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	w := QueryWindow{Queries: map[string]int{"10.0.0.1": 2000, "10.0.0.2": 2000, "10.0.0.3": 2000, "10.0.0.4": 900}}
	activity := []DeviceActivity{
		// 100 a window over the 143 windows of the day before this one
		{IP: "10.0.0.1", Queries: 2000 + 14300, First: now.Add(-48 * time.Hour)},
		// a busy device: ~400 a window
		{IP: "10.0.0.2", Queries: 2000 + 57200, First: now.Add(-48 * time.Hour)},
		// seen for two hours only: no baseline yet
		{IP: "10.0.0.3", Queries: 2100, First: now.Add(-2 * time.Hour)},
		// quiet, but under the floor
		{IP: "10.0.0.4", Queries: 900 + 100, First: now.Add(-48 * time.Hour)},
	}

	usual := usualQueries(activity, w, now)
	if u := usual["10.0.0.1"]; u < 95 || u > 105 {
		t.Errorf("usual of 10.0.0.1 = %.1f, want about 100", u)
	}
	if _, ok := usual["10.0.0.3"]; ok {
		t.Error("a device seen for two hours has a baseline")
	}

	found := detectAnomalies(w, usual)
	if got := kinds(found); len(got) != 1 || got[0] != "flood:10.0.0.1:" {
		t.Fatalf("found %v, want a flood on 10.0.0.1", got)
	}
	if found[0].Count != 2000 || found[0].Baseline != 100 {
		t.Errorf("count %d, baseline %d", found[0].Count, found[0].Baseline)
	}
}

func TestAFindingGrowsWithinAnHourAndAMuteSilencesIt(t *testing.T) {
	s := newAnomalyStore(t.TempDir())
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	at := func(t time.Time, count int) Anomaly {
		return Anomaly{Kind: AnomalyDGA, Device: "dev1", IP: "10.0.0.1", Count: count,
			First: t.Add(-anomalyWindow), Last: t}
	}

	added, err := s.Record([]Anomaly{at(now, 60)}, now)
	if err != nil || len(added) != 1 {
		t.Fatalf("first: %v, %v", added, err)
	}

	later := now.Add(anomalyWindow)
	if added, _ := s.Record([]Anomaly{at(later, 80)}, later); len(added) != 0 {
		t.Fatalf("10 minutes later: new findings %v, want the old one grown", added)
	}

	items, _, _ := s.List(later)
	if len(items) != 1 || items[0].Count != 80 || !items[0].Last.Equal(later) || !items[0].First.Equal(at(now, 0).First) {
		t.Fatalf("after growing: %+v", items)
	}

	if err := s.Dismiss(items[0].ID, true); err != nil {
		t.Fatal(err)
	}

	again := later.Add(3 * time.Hour)
	if added, _ := s.Record([]Anomaly{at(again, 90)}, again); len(added) != 0 {
		t.Fatalf("muted: new findings %v", added)
	}

	if items, muted, _ := s.List(again); len(items) != 0 || muted != 1 {
		t.Fatalf("muted: items %v, mutes %d", items, muted)
	}

	if err := s.Unmute(); err != nil {
		t.Fatal(err)
	}
	if added, _ := s.Record([]Anomaly{at(again, 90)}, again); len(added) != 1 {
		t.Fatalf("after unmute: new findings %v", added)
	}

	if items, _, _ := s.List(again.Add(anomalyKeep + time.Hour)); len(items) != 0 {
		t.Errorf("a week later: %v", items)
	}

	if err := s.Dismiss("nope", false); !errors.Is(err, ErrAnomalyNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

func TestAnAnomalyPassFindsDGAAndTunnelTrafficAndTellsOnce(t *testing.T) {
	h := loggedIn(t)
	res, _ := h.do(http.MethodPut, "/api/notifications", `{"ntfy":{"url":"`+testNtfyURL+`"}}`)
	expectStatus(t, res, http.StatusOK)
	c := newChannelServer(t)
	h.ops.notify.sender.client = c.client()

	r := rand.New(rand.NewPCG(5, 6))
	nx := map[string]bool{}

	rows := make([]logRow, 0, 2*55+3)
	for i := range 55 {
		site := randomLabel(r, 12) + []string{".com", ".net"}[i%2]
		nx[site] = true
		rows = append(rows,
			logRow{time.Minute, time.UTC, "192.168.0.50", site, "RESOLVED", "RESOLVED (upstream)"},
			logRow{time.Minute, time.UTC, "192.168.0.51", randomLabel(r, 45) + ".t.tunnel-test.com", "RESOLVED",
				"RESOLVED (upstream)"})
	}
	for _, d := range []string{"github.com", "example.com", "wikipedia.org"} {
		rows = append(rows, logRow{time.Minute, time.UTC, "192.168.0.52", d, "RESOLVED", "RESOLVED (upstream)"})
	}

	now := time.Now()
	writeBlockyLogNX(t, h.cfg.QueryLogPath(), now, rows, nx)

	for range 2 {
		if err := h.ops.findAnomalies(t.Context(), now); err != nil {
			t.Fatal(err)
		}
	}

	if msgs := c.messages(); len(msgs) != 2 || !strings.Contains(msgs[0].body+msgs[1].body, "сайтів, яких не існує") ||
		!strings.Contains(msgs[0].body+msgs[1].body, "tunnel-test.com") {
		t.Fatalf("messages: %+v, want one for each finding", msgs)
	}

	res, body := h.do(http.MethodGet, "/api/anomalies", "")
	expectStatus(t, res, http.StatusOK)

	items, _ := body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items: %v", body["items"])
	}

	got := map[string]string{}
	for _, it := range items {
		a, _ := it.(map[string]any)
		got[a["kind"].(string)] = a["ip"].(string)
	}
	if got[AnomalyDGA] != "192.168.0.50" || got[AnomalyTunnel] != "192.168.0.51" {
		t.Fatalf("findings: %v", got)
	}

	first, _ := items[0].(map[string]any)
	res, _ = h.do(http.MethodDelete, "/api/anomalies", `{"id":"`+first["id"].(string)+`","mute":true}`)
	expectStatus(t, res, http.StatusNoContent)

	res, body = h.do(http.MethodGet, "/api/anomalies", "")
	expectStatus(t, res, http.StatusOK)
	if left, _ := body["items"].([]any); len(left) != 1 || body["muted"] != float64(1) {
		t.Errorf("after dismissing with mute: %v", body)
	}

	res, body = h.do(http.MethodDelete, "/api/anomalies", `{"id":"nope"}`)
	expectStatus(t, res, http.StatusNotFound)
	if body["error"] != "anomaly_not_found" {
		t.Errorf("error = %v", body["error"])
	}

	res, _ = h.do(http.MethodDelete, "/api/anomalies/mutes", `{}`)
	expectStatus(t, res, http.StatusNoContent)
}
