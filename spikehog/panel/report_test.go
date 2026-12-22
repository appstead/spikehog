package panel

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	adsRow    = "BLOCKED (ads: ads.example)"
	threatRow = "BLOCKED (threats: evil.example)"
)

func TestTheWeeklyReportCountsWhatTheJournalShows(t *testing.T) {
	h := loggedIn(t)

	week := 7*day - 30*time.Minute
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{week, time.UTC, "192.168.0.10", "old.example", "RESOLVED", "RESOLVED (upstream)"},
		{3 * day, time.UTC, "192.168.0.10", "ads.example", "BLOCKED", adsRow},
		{2 * day, time.UTC, "192.168.0.11", "ads.example", "BLOCKED", adsRow},
		{day, time.UTC, "192.168.0.11", "tracker.example", "BLOCKED", "BLOCKED (ads: tracker.example)"},
		{time.Hour, time.UTC, "192.168.0.12", "evil.example", "BLOCKED", threatRow},
		{time.Hour, time.UTC, "192.168.0.12", "evil.example", "BLOCKED", threatRow},
		{time.Minute, time.UTC, "192.168.0.10", "phish.example", "BLOCKED", "BLOCKED (threats: phish.example)"},
		{time.Minute, time.UTC, "192.168.0.11", "github.com", "RESOLVED", "RESOLVED (upstream)"},
	})

	res, report := h.do(http.MethodGet, "/api/report", "")
	expectStatus(t, res, http.StatusOK)
	res, journal := h.do(http.MethodGet, "/api/queries/counts?window=7d", "")
	expectStatus(t, res, http.StatusOK)

	if report["queries"] != journal["all"] || report["blocked"] != journal["blocked"] ||
		report["threats"] != journal["threats"] || report["queries"] != float64(8) {
		t.Errorf("report %v / %v / %v, journal %v", report["queries"], report["blocked"], report["threats"], journal)
	}
	if report["partial"] != false {
		t.Error("a log that reaches back 7 days gives a whole report")
	}
	if got := fmt.Sprint(report["topBlocked"]); got != "[map[domain:ads.example queries:2] map[domain:evil.example "+
		"queries:2] map[domain:phish.example queries:1] map[domain:tracker.example queries:1]]" {
		t.Errorf("topBlocked = %s", got)
	}
	if got := fmt.Sprint(report["threatDevices"]); got != "[map[count:2 ip:192.168.0.12] map[count:1 ip:192.168.0.10]]" {
		t.Errorf("threatDevices = %s", got)
	}
}

func TestAShortLogGivesAReportThatSaysItIsPartial(t *testing.T) {
	h := loggedIn(t)
	now := time.Now()
	writeBlockyLog(t, h.cfg.QueryLogPath(), now, []logRow{
		{20 * time.Hour, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	r, err := h.ops.weeklyReport(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}

	if !r.Partial || now.Sub(r.From) > 21*time.Hour {
		t.Errorf("partial %v from %v", r.Partial, r.From)
	}
	if text := reportText(r, time.UTC, LangUK); !strings.Contains(text, "Звіт лише за 1 дн.") {
		t.Errorf("text:\n%s", text)
	}
}

func TestAnEmptyLogGivesAnEmptyReport(t *testing.T) {
	h := loggedIn(t)

	res, body := h.do(http.MethodGet, "/api/report", "")
	expectStatus(t, res, http.StatusOK)

	if body["queries"] != float64(0) || body["partial"] != true || fmt.Sprint(body["topBlocked"]) != "[]" ||
		fmt.Sprint(body["threatDevices"]) != "[]" || fmt.Sprint(body["newDevices"]) != "[]" {
		t.Errorf("report: %v", body)
	}
}

func TestTheReportNamesNewDevicesAndAnomalies(t *testing.T) {
	h := loggedIn(t)
	now := time.Now()
	writeBlockyLog(t, h.cfg.QueryLogPath(), now, []logRow{
		{time.Hour, time.UTC, "192.168.0.30", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.31", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	if _, err := h.ops.anomalies.Record([]Anomaly{{Kind: AnomalyFlood, IP: "192.168.0.31", Count: 900,
		First: now.Add(-10 * time.Minute), Last: now}}, now); err != nil {
		t.Fatal(err)
	}

	r, err := h.ops.weeklyReport(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}

	if r.NewDeviceCount != 2 || r.NewDevices[0].IP != "192.168.0.31" || r.NewDevices[0].ID == "" || r.Anomalies != 1 {
		t.Errorf("new devices %d %+v, anomalies %d", r.NewDeviceCount, r.NewDevices, r.Anomalies)
	}

	text := reportText(r, time.UTC, LangUK)
	for _, want := range []string{"Нових пристроїв: 2 — 192.168.0.31, 192.168.0.30.", "Незвична поведінка пристроїв: 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("text has no %q:\n%s", want, text)
		}
	}
}

func TestTheReportGoesOutOnceAtItsHour(t *testing.T) {
	h := loggedIn(t)
	res, _ := h.do(http.MethodPut, "/api/notifications", `{"ntfy":{"url":"`+testNtfyURL+`"}}`)
	expectStatus(t, res, http.StatusOK)
	c := newChannelServer(t)
	h.ops.notify.sender.client = c.client()

	res, _ = h.do(http.MethodPut, "/api/notifications", `{"report":{"weekday":1,"hour":9}}`)
	expectStatus(t, res, http.StatusOK)

	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	monday := func(d, hh, mm int) time.Time { return time.Date(2026, 12, d, hh, mm, 0, 0, kyiv) }

	for _, at := range []time.Time{
		monday(21, 8, 59), // before its hour
		monday(21, 9, 0),  // sends
		monday(21, 9, 1),  // sent already
		monday(21, 9, 59),
		monday(22, 9, 0), // a Tuesday
	} {
		h.ops.reportRound(t.Context(), at)
	}

	msgs := c.messages()
	if len(msgs) != 1 || !strings.HasPrefix(msgs[0].body, "spikehog · тиждень 14.12–21.12") {
		t.Fatalf("messages: %+v", msgs)
	}

	// a panel that was down for the hour waits for the next week
	h.ops.reportRound(t.Context(), monday(28, 10, 0))
	h.ops.reportRound(t.Context(), time.Date(2027, 1, 4, 9, 30, 0, 0, kyiv))

	if n := len(c.messages()); n != 2 {
		t.Errorf("%d messages, want the next week's only", n)
	}

	res, _ = h.do(http.MethodPut, "/api/notifications",
		`{"events":{"newDevice":true,"threat":true,"dnsDown":true,"anomaly":true,"report":false}}`)
	expectStatus(t, res, http.StatusOK)
	h.ops.reportRound(t.Context(), time.Date(2027, 1, 11, 9, 0, 0, 0, kyiv))

	if n := len(c.messages()); n != 2 {
		t.Error("a report switched off was sent")
	}
}

func TestTheReportTimeIsAWeekdayAndAnHour(t *testing.T) {
	h := loggedIn(t)

	res, body := h.do(http.MethodGet, "/api/notifications", "")
	expectStatus(t, res, http.StatusOK)
	if fmt.Sprint(body["report"]) != "map[hour:9 weekday:1]" {
		t.Errorf("default = %v, want Monday 9:00", body["report"])
	}
	if events, _ := body["events"].(map[string]any); events["report"] != true {
		t.Errorf("events = %v, want the report on", body["events"])
	}

	for _, bad := range []string{`{"weekday":7,"hour":9}`, `{"weekday":-1,"hour":9}`, `{"weekday":1,"hour":24}`} {
		res, body := h.do(http.MethodPut, "/api/notifications", `{"report":`+bad+`}`)
		if res.status != http.StatusUnprocessableEntity || body["error"] != "bad_report_time" {
			t.Errorf("%s: %d %v", bad, res.status, body)
		}
	}

	res, body = h.do(http.MethodPut, "/api/notifications", `{"report":{"weekday":0,"hour":20}}`)
	expectStatus(t, res, http.StatusOK)
	if fmt.Sprint(body["report"]) != "map[hour:20 weekday:0]" {
		t.Errorf("saved = %v", body["report"])
	}
}

func TestTheLastReportSlotFollowsTheLocalClock(t *testing.T) {
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}

	monday9 := ReportSchedule{Weekday: int(time.Monday), Hour: 9}

	for _, tc := range []struct{ now, want time.Time }{
		{time.Date(2026, 12, 21, 9, 0, 0, 0, kyiv), time.Date(2026, 12, 21, 9, 0, 0, 0, kyiv)},
		{time.Date(2026, 12, 21, 8, 59, 0, 0, kyiv), time.Date(2026, 12, 14, 9, 0, 0, 0, kyiv)},
		{time.Date(2026, 12, 27, 23, 0, 0, 0, kyiv), time.Date(2026, 12, 21, 9, 0, 0, 0, kyiv)},
		// across the switch to summer time (29 March): still 9:00 by the clock on the wall
		{time.Date(2026, 3, 30, 9, 5, 0, 0, kyiv), time.Date(2026, 3, 30, 9, 0, 0, 0, kyiv)},
		{time.Date(2026, 3, 30, 8, 0, 0, 0, kyiv), time.Date(2026, 3, 23, 9, 0, 0, 0, kyiv)},
	} {
		if got := monday9.last(tc.now); !got.Equal(tc.want) {
			t.Errorf("last(%v) = %v, want %v", tc.now, got, tc.want)
		}
	}
}

func TestReportTextReadsLikeAMessage(t *testing.T) {
	r := WeeklyReport{
		From: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC),
		Queries: 1234567, Blocked: 123456, Threats: 3,
		TopBlocked:    []DomainCount{{Domain: "ads.example", Queries: 4321}, {Domain: "t.example", Queries: 12}},
		ThreatDevices: []ReportDevice{{Name: "iPad", IP: "192.168.0.5", Count: 2}, {IP: "192.168.0.9", Count: 1}},
	}

	want := "spikehog · тиждень 14.12–21.12\n" +
		"Запитів: 1 234 567, заблоковано 123 456 (10%).\n" +
		"Зупинено загроз: 3 — iPad (2), 192.168.0.9 (1).\n" +
		"Найчастіше блокувалися: ads.example (4 321), t.example (12)."
	if got := reportText(r, time.UTC, LangUK); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	wantEN := "spikehog · week 14 Dec–21 Dec\n" +
		"Queries: 1,234,567, blocked 123,456 (10%).\n" +
		"Threats stopped: 3, on iPad (2), 192.168.0.9 (1).\n" +
		"Blocked most: ads.example (4,321), t.example (12)."
	if got := reportText(r, time.UTC, LangEN); got != wantEN {
		t.Errorf("in English got:\n%s\nwant:\n%s", got, wantEN)
	}

	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1 000", 12345: "12 345", 1000000: "1 000 000"} {
		if got := groupDigits(n, " "); got != want {
			t.Errorf("groupDigits(%d) = %q", n, got)
		}
	}
}

// BenchmarkWeeklyReport builds the report over a week of a busy home network: 1,000,000 queries from 20
// devices, a tenth of them blocked. Run: go test ./spikehog/panel -run '^$' -bench WeeklyReport -benchtime 3x
func BenchmarkWeeklyReport(b *testing.B) {
	dir := b.TempDir()
	path := dir + "/querylog.db"
	now := time.Now()
	writeBlockyLog(b, path, now, []logRow{{time.Minute, time.UTC, "192.168.0.1", "seed.example", "RESOLVED", "R"}})

	db, err := sql.Open("sqlite", queryLogWriteDSN(path))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	const rows = 1_000_000
	start := now.Add(-reportPeriod).Unix()
	if _, err := db.ExecContext(b.Context(), `
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO log_entries (request_ts, client_ip, client_name, duration_ms, reason, response_type,
		                         question_type, question_name, effective_tldp, answer, response_code, hostname)
		SELECT strftime('%Y-%m-%d %H:%M:%S', ? + i * ? / ?, 'unixepoch') || '+00:00',
		       '192.168.0.' || (i % 20), 'dev', 3,
		       CASE WHEN i % 1000 = 0 THEN 'BLOCKED (threats: x)' WHEN i % 10 = 0 THEN 'BLOCKED (ads: x)'
		            ELSE 'RESOLVED (upstream)' END,
		       CASE WHEN i % 10 = 0 THEN 'BLOCKED' ELSE 'RESOLVED' END,
		       'A', 'd' || (i % 2000) || '.example.', 'example', '', 'NOERROR', ''
		FROM n`, rows, start, int64(reportPeriod/time.Second), rows); err != nil {
		b.Fatal(err)
	}

	q, err := NewQueryLog(path)
	if err != nil {
		b.Fatal(err)
	}
	defer q.Close()

	devices, err := LoadDevices(dir)
	if err != nil {
		b.Fatal(err)
	}

	o := &Ops{queries: q, devices: devices, anomalies: newAnomalyStore(dir)}

	b.ResetTimer()

	for range b.N {
		r, err := o.weeklyReport(b.Context(), now)
		if err != nil || r.Queries < rows {
			b.Fatalf("%+v %v", r, err)
		}
	}
}

func TestAReportThatCannotBeBuiltIsTriedAgain(t *testing.T) {
	h := loggedIn(t)
	res, _ := h.do(http.MethodPut, "/api/notifications", `{"ntfy":{"url":"`+testNtfyURL+`"},"report":{"weekday":1,"hour":9}}`)
	expectStatus(t, res, http.StatusOK)
	c := newChannelServer(t)
	h.ops.notify.sender.client = c.client()

	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)

	// the log is there and is no database: reading it fails
	if err := os.WriteFile(h.cfg.QueryLogPath(), []byte(strings.Repeat("not a database ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	h.ops.reportRound(t.Context(), at)
	if n := len(c.messages()); n != 0 {
		t.Fatalf("%d messages without a report", n)
	}

	if err := os.Remove(h.cfg.QueryLogPath()); err != nil {
		t.Fatal(err)
	}
	h.ops.reportRound(t.Context(), at.Add(time.Minute))
	h.ops.reportRound(t.Context(), at.Add(2*time.Minute))

	if n := len(c.messages()); n != 1 {
		t.Fatalf("%d messages, want the report once it could be built", n)
	}
}
