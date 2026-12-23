package panel

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Europe/Kyiv on machines without a zoneinfo database

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/querylog"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

type logRow struct {
	ago      time.Duration
	zone     *time.Location
	client   string
	domain   string
	respType string
	reason   string
}

// writeBlockyLog writes rows with Blocky's own query log writer, so the tests pin the real schema
// and time format rather than a copy of them.
func writeBlockyLog(tb testing.TB, path string, now time.Time, rows []logRow) {
	tb.Helper()
	writeBlockyLogNX(tb, path, now, rows, nil)
}

// writeBlockyLogNX is writeBlockyLog with NXDOMAIN answers for the domains in nx.
func writeBlockyLogNX(tb testing.TB, path string, now time.Time, rows []logRow, nx map[string]bool) {
	tb.Helper()
	writeBlockyLogWith(tb, path, now, rows, logOptions{nx: nx})
}

// logOptions vary what writeBlockyLogWith writes: NXDOMAIN answers for the domains in nx, no client name
// (a router that does not answer reverse lookups) for the clients in unnamed, and each row's duration in
// durationMs (3 ms for rows past its end).
type logOptions struct {
	nx, unnamed map[string]bool
	durationMs  []int64
}

func writeBlockyLogWith(tb testing.TB, path string, now time.Time, rows []logRow, opts logOptions) {
	tb.Helper()

	code := func(domain string) string {
		if opts.nx[domain] {
			return "NXDOMAIN"
		}

		return "NOERROR"
	}

	reader, err := NewQueryLog(path)
	if err != nil {
		tb.Fatal(err)
	}
	defer reader.Close()

	count := func() (int, error) {
		page, err := reader.List(tb.Context(), QueryFilter{Limit: MaxQueryLimit})

		return len(page.Items), err
	}

	before, err := count()
	if err != nil {
		tb.Fatal(err)
	}

	w, err := querylog.NewDatabaseWriter(tb.Context(), config.QueryLogTypeSqlite, path, 7, 10*time.Millisecond)
	if err != nil {
		tb.Fatal(err)
	}

	for i, r := range rows {
		names := []string{"dev-" + r.client}
		if opts.unnamed[r.client] {
			names = nil
		}

		duration := int64(3)
		if i < len(opts.durationMs) {
			duration = opts.durationMs[i]
		}

		w.Write(&querylog.LogEntry{
			Start:          now.Add(-r.ago).In(r.zone),
			ClientIP:       r.client,
			ClientNames:    names,
			DurationMs:     duration,
			ResponseReason: r.reason,
			ResponseType:   r.respType,
			ResponseCode:   code(r.domain),
			QuestionType:   "A",
			QuestionName:   r.domain + ".",
			Answer:         "A (1.2.3.4)",
		})
	}

	// the writer connects in the background; wait until every row the panel shows is readable through it
	shown := 0
	for _, r := range rows {
		if r.domain != checkDomain && !strings.HasSuffix(r.domain, "."+rulefile.BrowserCheckDomain) {
			shown++
		}
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		n, err := count()
		if err == nil && n == before+shown {
			break
		}
		if time.Now().After(deadline) {
			tb.Fatalf("rows not written: %d of %d (%v)", n, before+shown, err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := w.Shutdown(ctx); err != nil {
		tb.Fatal(err)
	}
}

func domains(p QueryPage) []string {
	out := make([]string, 0, len(p.Items))
	for _, e := range p.Items {
		out = append(out, e.Domain)
	}

	return out
}

func TestQueryLogMissingFileIsEmpty(t *testing.T) {
	q, err := NewQueryLog(filepath.Join(t.TempDir(), "querylog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	page, err := q.List(t.Context(), QueryFilter{Limit: 10, Since: time.Now().Add(-time.Hour)})
	if err != nil || len(page.Items) != 0 || page.NextCursor != "" {
		t.Fatalf("want an empty page, got %+v, %v", page, err)
	}
}

// kyivLog is a query log written across Kyiv's switch to summer time: at 01:00 UTC on 29 March 2026
// the offset Blocky stores goes from +02:00 to +03:00. list reads it with a 1-hour window by default.
func kyivLog(t *testing.T) (time.Time, func(QueryFilter) QueryPage) {
	t.Helper()

	now, q := kyivQueryLog(t)

	return now, func(f QueryFilter) QueryPage {
		t.Helper()

		if f.Limit == 0 {
			f.Limit = DefaultQueryLimit
		}
		if f.Since.IsZero() {
			f.Since = now.Add(-time.Hour)
		}

		page, err := q.List(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}

		return page
	}
}

// kyivQueryLog writes the log kyivLog reads and returns its clock and a reader for it.
func kyivQueryLog(t *testing.T) (time.Time, *QueryLog) {
	t.Helper()

	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, time.March, 29, 1, 30, 0, 123456789, time.UTC)
	path := filepath.Join(t.TempDir(), "querylog.db")

	writeBlockyLog(t, path, now, []logRow{
		{3 * time.Hour, time.UTC, "192.168.0.10", "old.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Hour + time.Second, kyiv, "192.168.0.12", "before-window.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Hour, kyiv, "192.168.0.12", "window-start.example", "RESOLVED", "RESOLVED (upstream)"},
		{50 * time.Minute, kyiv, "192.168.0.10", "ad.doubleclick.net", "BLOCKED", "BLOCKED (ads: doubleclick.net)"},
		{40 * time.Minute, time.UTC, "192.168.0.11", "evil.example", "BLOCKED",
			"BLOCKED (ads: evil.example, threats: evil.example)"},
		{30 * time.Minute, kyiv, "192.168.0.11", "a_b.example", "CACHED", "CACHED"},
		{20 * time.Minute, time.UTC, "192.168.0.10", "axb.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	q, err := NewQueryLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.Close() })

	return now, q
}

func expectDomains(t *testing.T, page QueryPage, want ...string) {
	t.Helper()

	if got := domains(page); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestQueryLogWindowStartIsInclusiveNewestFirst(t *testing.T) {
	now, list := kyivLog(t)

	expectDomains(t, list(QueryFilter{}),
		"axb.example", "a_b.example", "evil.example", "ad.doubleclick.net", "window-start.example")

	if all := list(QueryFilter{Since: now.Add(-week)}); len(all.Items) != 7 {
		t.Fatalf("7 days must include the older rows: %v", domains(all))
	}
}

func TestQueryLogTimesComeBackInUTC(t *testing.T) {
	now, list := kyivLog(t)

	e := list(QueryFilter{Search: "doubleclick"}).Items[0]
	if e.Time.Location() != time.UTC || !e.Time.Equal(now.Add(-50*time.Minute)) {
		t.Fatalf("time %v, want %v in UTC", e.Time, now.Add(-50*time.Minute))
	}
	if e.ClientName != "dev-192.168.0.10" || e.Type != "A" || e.ResponseCode != "NOERROR" {
		t.Fatalf("fields not mapped: %+v", e)
	}
}

func TestQueryLogBlockedCarriesItsLists(t *testing.T) {
	_, list := kyivLog(t)

	page := list(QueryFilter{Status: StatusBlocked})
	expectDomains(t, page, "evil.example", "ad.doubleclick.net")

	want := []BlockMatch{{List: "ads", Rule: "evil.example"}, {List: "threats", Rule: "evil.example"}}
	if e := page.Items[0]; e.Status != StatusBlocked || !reflect.DeepEqual(e.BlockedBy, want) {
		t.Fatalf("got %+v", e)
	}

	page = list(QueryFilter{Status: StatusAllowed})
	expectDomains(t, page, "axb.example", "a_b.example", "window-start.example")
	if page.Items[0].Status != StatusAllowed || page.Items[0].BlockedBy != nil {
		t.Fatalf("got %+v", page.Items[0])
	}
}

func TestQueryLogThreatsAreBlocksByTheThreatsGroup(t *testing.T) {
	_, list := kyivLog(t)

	page := list(QueryFilter{Status: StatusThreats})
	expectDomains(t, page, "evil.example")
	if page.Items[0].Status != StatusBlocked {
		t.Fatalf("a threat is reported as blocked, got %+v", page.Items[0])
	}
}

func TestQueryLogCountsPerStatus(t *testing.T) {
	now, q := kyivQueryLog(t)

	counts, err := q.Counts(t.Context(), QueryFilter{Since: now.Add(-time.Hour), Status: StatusAllowed, Cursor: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := (QueryCounts{All: 5, Blocked: 2, Threats: 1, Allowed: 3}); counts != want {
		t.Fatalf("got %+v, want %+v (status and cursor are ignored)", counts, want)
	}

	counts, err = q.Counts(t.Context(), QueryFilter{Since: now.Add(-time.Hour), Clients: []string{"192.168.0.10"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := (QueryCounts{All: 2, Blocked: 1, Allowed: 1}); counts != want {
		t.Fatalf("got %+v, want %+v", counts, want)
	}

	empty, err := NewQueryLog(filepath.Join(t.TempDir(), "none.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = empty.Close() })

	if counts, err := empty.Counts(t.Context(), QueryFilter{}); err != nil || counts != (QueryCounts{}) {
		t.Fatalf("no log yet: got %+v, %v", counts, err)
	}
}

func TestQueryLogClientAndSearch(t *testing.T) {
	_, list := kyivLog(t)

	expectDomains(t, list(QueryFilter{Clients: []string{"192.168.0.11"}}), "a_b.example", "evil.example")

	// LIKE wildcards in the search are plain text
	expectDomains(t, list(QueryFilter{Search: "a_b"}), "a_b.example")
	expectDomains(t, list(QueryFilter{Search: "%"}))
}

func TestQueryLogPagesNeitherRepeatNorSkip(t *testing.T) {
	_, list := kyivLog(t)

	first := list(QueryFilter{Limit: 3})
	expectDomains(t, first, "axb.example", "a_b.example", "evil.example")

	cursor, err := strconv.ParseInt(first.NextCursor, 10, 64)
	if err != nil {
		t.Fatalf("cursor %q: %v", first.NextCursor, err)
	}

	second := list(QueryFilter{Limit: 3, Cursor: cursor})
	expectDomains(t, second, "ad.doubleclick.net", "window-start.example")
	if second.NextCursor != "" {
		t.Fatalf("the last page must have no cursor, got %q", second.NextCursor)
	}
}

func TestParseBlockReason(t *testing.T) {
	cases := map[string][]BlockMatch{
		"BLOCKED (ads: doubleclick.net)":                   {{List: "ads", Rule: "doubleclick.net"}},
		"BLOCKED CNAME (threats: evil.example)":            {{List: "threats", Rule: "evil.example"}},
		"BLOCKED (ads: a.example, threats: /^b\\./)":       {{List: "ads", Rule: "a.example"}, {List: "threats", Rule: "/^b\\./"}},
		"BLOCKED (ALLOWLIST ONLY)":                         nil,
		"BLOCKED":                                          nil,
		"RESOLVED (https://dns.quad9.net/dns-query)":       nil,
		"BLOCKED (ads: a.example, malformed without rule)": nil,
	}

	for reason, want := range cases {
		if got := parseBlockReason(reason); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %+v, want %+v", reason, got, want)
		}
	}
}

func TestQueriesEndpoint(t *testing.T) {
	h := newHarness(t)

	res, _ := h.do(http.MethodGet, "/api/queries", "")
	expectStatus(t, res, http.StatusUnauthorized)

	res, _ = h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	for _, bad := range []string{
		"?window=30d", "?status=maybe", "?client=phone", "?limit=0", "?limit=201", "?cursor=-1", "?cursor=x",
	} {
		res, body := h.do(http.MethodGet, "/api/queries"+bad, "")
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != "bad_filter" {
			t.Fatalf("%s: %v", bad, body)
		}
	}

	// no query log yet: an empty list, not an error
	res, body := h.do(http.MethodGet, "/api/queries?status=blocked&window=7d&client=192.168.0.10&limit=10", "")
	expectStatus(t, res, http.StatusOK)
	if items, ok := body["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("got %v", body)
	}

	writeBlockyLog(t, filepath.Join(h.dataDir, "querylog.db"), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "ad.doubleclick.net", "BLOCKED", "BLOCKED (ads: doubleclick.net)"},
	})

	res, body = h.do(http.MethodGet, "/api/queries/counts?window=1h&status=threats", "")
	expectStatus(t, res, http.StatusOK)
	if body["all"] != 1.0 || body["blocked"] != 1.0 || body["threats"] != 0.0 || body["allowed"] != 0.0 {
		t.Fatalf("counts: %v", body)
	}

	res, _ = h.do(http.MethodGet, "/api/queries/counts?window=30d", "")
	expectStatus(t, res, http.StatusUnprocessableEntity)

	res, body = h.do(http.MethodGet, "/api/queries?status=blocked", "")
	expectStatus(t, res, http.StatusOK)

	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("got %v", body)
	}
	if e, _ := items[0].(map[string]any); e["domain"] != "ad.doubleclick.net" || e["status"] != "blocked" {
		t.Fatalf("got %v", e)
	}
}

func TestClearQueryLog(t *testing.T) {
	h := newHarness(t)
	h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)

	// nothing to clear before Blocky writes the log, and clearing must not create it
	res, body := h.do(http.MethodDelete, "/api/queries", `{}`)
	expectStatus(t, res, http.StatusOK)
	if body["deleted"] != 0.0 {
		t.Fatalf("empty log: %v", body)
	}
	path := filepath.Join(h.dataDir, "querylog.db")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("clearing created the log: %v", err)
	}

	writeBlockyLog(t, path, time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "ad.doubleclick.net", "BLOCKED", "BLOCKED (ads: doubleclick.net)"},
		{2 * time.Minute, time.UTC, "192.168.0.11", "github.com", "RESOLVED", "RESOLVED (default)"},
	})
	h.syncDevices()

	// clearing takes the devices' activity with it
	res, body = h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)
	if devices := body["devices"].([]any); len(devices) != 2 || devices[0].(map[string]any)["queriesDay"] != 1.0 {
		t.Fatalf("devices before clearing: %v", body["devices"])
	}

	res, body = h.do(http.MethodDelete, "/api/queries", `{}`)
	expectStatus(t, res, http.StatusOK)
	if body["deleted"] != 2.0 {
		t.Fatalf("deleted: %v", body)
	}

	res, body = h.do(http.MethodGet, "/api/queries/counts?window=1h", "")
	expectStatus(t, res, http.StatusOK)
	if body["all"] != 0.0 {
		t.Fatalf("counts after clearing: %v", body)
	}

	res, body = h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)
	for _, d := range body["devices"].([]any) {
		if q := d.(map[string]any)["queriesDay"]; q != 0.0 {
			t.Fatalf("device activity after clearing: %v", d)
		}
	}

	// Blocky keeps writing to the cleared log
	writeBlockyLog(t, path, time.Now(), []logRow{
		{0, time.UTC, "192.168.0.10", "example.org", "RESOLVED", "RESOLVED (default)"},
	})
	res, body = h.do(http.MethodGet, "/api/queries/counts?window=1h", "")
	expectStatus(t, res, http.StatusOK)
	if body["all"] != 1.0 {
		t.Fatalf("counts after a new entry: %v", body)
	}
}

func TestQueryLogLeavesOutThePanelsOwnCheck(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "querylog.db")

	writeBlockyLog(t, path, now, []logRow{
		{3 * time.Minute, time.UTC, "127.0.0.1", checkDomain, "SPECIAL", "Special-Use Domain Name"},
		{2 * time.Minute, time.UTC, "192.168.0.10", "example.org", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "127.0.0.1", checkDomain, "SPECIAL", "Special-Use Domain Name"},
		{time.Minute, time.UTC, "192.168.0.30", "0123456789abcdef." + rulefile.BrowserCheckDomain, "SPECIAL", "SPIKEHOG CHECK"},
	})

	q, err := NewQueryLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	page, err := q.List(t.Context(), QueryFilter{Limit: MaxQueryLimit})
	if err != nil {
		t.Fatal(err)
	}
	if got := domains(page); !slices.Equal(got, []string{"example.org"}) {
		t.Fatalf("journal: got %v, want the device's query alone", got)
	}

	counts, err := q.Counts(t.Context(), QueryFilter{Since: now.Add(-time.Hour)})
	if err != nil || counts.All != 1 {
		t.Fatalf("counts: got %+v, %v; want the device's query alone", counts, err)
	}

	// the setup check asks whether the browser's machine used spikehog: the probe is not that machine's query
	counts, err = q.Counts(t.Context(), QueryFilter{Since: now.Add(-time.Hour), Clients: []string{"127.0.0.1"}})
	if err != nil || counts.All != 0 {
		t.Fatalf("the machine itself: got %+v, %v; want no queries", counts, err)
	}

	activity, err := q.Activity(t.Context(), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(activity) != 1 || activity[0].IP != "192.168.0.10" {
		t.Fatalf("activity: got %+v, want 192.168.0.10 alone", activity)
	}
}

func TestQueryLogFindsARecentBrowserProbe(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "querylog.db")
	probe := "0123456789abcdef." + rulefile.BrowserCheckDomain

	writeBlockyLog(t, path, now, []logRow{
		{10 * time.Minute, time.UTC, "192.168.0.10", "old0123456789ab." + rulefile.BrowserCheckDomain, "SPECIAL", ""},
		{time.Minute, time.UTC, "192.168.0.10", probe, "SPECIAL", "SPIKEHOG CHECK"},
		{time.Minute, time.UTC, "192.168.0.10", "example.org", "RESOLVED", "RESOLVED (upstream)"},
	})

	q, err := NewQueryLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	since := now.Add(-5 * time.Minute)
	for name, want := range map[string]bool{
		probe: true, "old0123456789ab." + rulefile.BrowserCheckDomain: false, "ffff." + rulefile.BrowserCheckDomain: false,
	} {
		if got, err := q.Asked(t.Context(), name, since); err != nil || got != want {
			t.Errorf("Asked(%s) = %v, %v; want %v", name, got, err, want)
		}
	}
}

func TestQueryLogActivityKeepsTheLatestClientsWhenCapped(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "querylog.db")

	// SQLite groups in address order, so the client that queried last has the largest address
	writeBlockyLog(t, path, now, []logRow{
		{3 * time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{2 * time.Minute, time.UTC, "192.168.0.20", "b.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.30", "c.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	q, err := NewQueryLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	q.maxClients = 2

	list, err := q.Activity(t.Context(), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	ips := make([]string, 0, len(list))
	for _, a := range list {
		ips = append(ips, a.IP)
	}

	slices.Sort(ips)
	if !slices.Equal(ips, []string{"192.168.0.20", "192.168.0.30"}) {
		t.Fatalf("over the cap the clients that queried last are kept: %v", ips)
	}
}

func TestTheJournalOfADeviceHasAllItsAddresses(t *testing.T) {
	h := loggedIn(t)
	h.macs.set(map[string]string{"192.168.0.10": macA, "fd00::10": macA})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "four.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "fd00::10", "six.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.20", "other.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	for id, want := range map[string]int{idAt(t, h.ops.devices, "fd00::10"): 2, "nobody": 0} {
		_, page := h.do(http.MethodGet, "/api/queries?window=1h&device="+id, "")
		_, counts := h.do(http.MethodGet, "/api/queries/counts?window=1h&device="+id, "")

		if items, _ := page["items"].([]any); len(items) != want || counts["all"] != float64(want) {
			t.Errorf("device %s: %d entries, counts %v, want %d", id, len(items), counts, want)
		}
	}
}

func TestTheLogsBoundsAreReadWithoutAScan(t *testing.T) {
	h := newHarness(t)
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	rows, err := h.ops.queries.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+rowidBounds)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id, parent, unused int
			detail             string
		)
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}

		if strings.HasPrefix(detail, "SCAN log_entries") {
			t.Errorf("the whole log is scanned: %s", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
