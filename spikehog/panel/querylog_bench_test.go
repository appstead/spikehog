package panel

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// benchLogRows is a busy week: ~1.6 queries a second for 7 days.
const benchLogRows = 1_000_000

// largeQueryLog writes benchLogRows entries over the last 7 days in Blocky's schema: 50 clients, 5000
// domains, every 10th query blocked and every 100th by the threats group.
func largeQueryLog(b *testing.B, now time.Time) *QueryLog {
	b.Helper()

	path := filepath.Join(b.TempDir(), "querylog.db")
	writeBlockyLog(b, path, now.Add(-8*day), []logRow{
		{0, time.UTC, "192.168.0.1", "schema.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	db, err := sql.Open("sqlite", queryLogWriteDSN(path))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	start := now.Add(-7 * day).Unix()
	step := float64(7*day/time.Second) / benchLogRows

	_, err = db.ExecContext(b.Context(), `
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO log_entries (request_ts, client_ip, client_name, duration_ms, reason, response_type,
			question_type, question_name, effective_tldp, answer, response_code, hostname)
		SELECT strftime('%Y-%m-%d %H:%M:%S', ? + i * ?, 'unixepoch') || '+00:00',
			'192.168.0.' || (i % 50), 'dev-' || (i % 50), 3,
			CASE WHEN i % 100 = 0 THEN 'BLOCKED (threats: bad' || (i % 5000) || '.example.com)'
			     WHEN i % 10 = 0 THEN 'BLOCKED (ads: d' || (i % 5000) || '.example.com)'
			     ELSE 'RESOLVED (upstream)' END,
			CASE WHEN i % 10 = 0 THEN 'BLOCKED' ELSE 'RESOLVED' END,
			'A', 'd' || (i % 5000) || '.example.com.', 'example.com', 'A (1.2.3.4)', 'NOERROR', 'host'
		FROM n`, benchLogRows, start, step)
	if err != nil {
		b.Fatal(err)
	}

	q, err := NewQueryLog(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = q.Close() })

	return q
}

// BenchmarkQueryLogLarge measures the journal's counts and search, and the devices' activity, on a week of
// a busy network. Run: go test -run '^$' -bench QueryLogLarge -benchtime 5x ./spikehog/panel
func BenchmarkQueryLogLarge(b *testing.B) {
	now := time.Now()
	q := largeQueryLog(b, now)
	week, today := now.Add(-7*day), now.Add(-day)

	b.Run("counts 7d", func(b *testing.B) {
		for b.Loop() {
			if _, err := q.Counts(b.Context(), QueryFilter{Since: week}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("counts 7d search", func(b *testing.B) {
		for b.Loop() {
			if _, err := q.Counts(b.Context(), QueryFilter{Since: week, Search: "d42"}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("counts 24h client", func(b *testing.B) {
		for b.Loop() {
			if _, err := q.Counts(b.Context(), QueryFilter{Since: today, Clients: []string{"192.168.0.7"}}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("page 7d search without match", func(b *testing.B) {
		for b.Loop() {
			if _, err := q.List(b.Context(), QueryFilter{Since: week, Search: "nothing", Limit: DefaultQueryLimit}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("page 7d threats", func(b *testing.B) {
		for b.Loop() {
			if _, err := q.List(b.Context(), QueryFilter{Since: week, Status: StatusThreats, Limit: DefaultQueryLimit}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("activity 24h", func(b *testing.B) {
		for b.Loop() {
			if _, err := q.Activity(b.Context(), today); err != nil {
				b.Fatal(err)
			}
		}
	})
}
