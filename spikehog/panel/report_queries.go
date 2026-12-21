package panel

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"
)

// topBlockedSQL and threatsByClientSQL count blocked queries from a rowid on, grouped by name or by client.
const (
	topBlockedSQL = `
		SELECT lower(rtrim(question_name, '.')) AS k, count(*) AS n FROM log_entries
		WHERE rowid >= ? AND response_type = ? AND ` + probesCondition + `
		GROUP BY k ORDER BY n DESC, k LIMIT ?`
	threatsByClientSQL = `
		SELECT client_ip AS k, count(*) AS n FROM log_entries
		WHERE rowid >= ? AND response_type = ? AND ` + probesCondition + ` AND ` + threatsCondition + `
		GROUP BY k ORDER BY n DESC, k LIMIT ?`
)

// ClientCount is a client address and how many of some queries it made.
type ClientCount struct {
	IP    string
	Count int
}

// Oldest is the time of the oldest query the log keeps; ok is false while it keeps none.
func (q *QueryLog) Oldest(ctx context.Context) (time.Time, bool, error) {
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return time.Time{}, false, nil
	}

	var ts any

	err := q.db.QueryRowContext(ctx, "SELECT request_ts FROM log_entries ORDER BY rowid LIMIT 1").Scan(&ts)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return time.Time{}, false, nil
	case err != nil:
		return time.Time{}, false, fmt.Errorf("query log oldest: %w", err)
	}

	t, err := parseLogTime(ts)
	if err != nil {
		return time.Time{}, false, err
	}

	return t, true, nil
}

// TopBlocked lists the names blocked most often since the given time (inclusive, to the second), the limit
// blocked most first.
func (q *QueryLog) TopBlocked(ctx context.Context, since time.Time, limit int) ([]DomainCount, error) {
	var out []DomainCount

	err := q.blockedGroups(ctx, topBlockedSQL, since, limit, func(rows *sql.Rows) error {
		var d DomainCount
		if err := rows.Scan(&d.Domain, &d.Queries); err != nil {
			return err
		}

		out = append(out, d)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query log top blocked: %w", err)
	}

	return out, nil
}

// ThreatsByClient lists the client addresses with threats blocked since the given time (inclusive, to the
// second), the limit with most first.
func (q *QueryLog) ThreatsByClient(ctx context.Context, since time.Time, limit int) ([]ClientCount, error) {
	var out []ClientCount

	err := q.blockedGroups(ctx, threatsByClientSQL, since, limit, func(rows *sql.Rows) error {
		var c ClientCount
		if err := rows.Scan(&c.IP, &c.Count); err != nil {
			return err
		}

		out = append(out, c)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query log threats by client: %w", err)
	}

	return out, nil
}

// blockedGroups runs query, one of the grouped counts above, for the queries since the given time, and hands
// scan its rows.
func (q *QueryLog) blockedGroups(ctx context.Context, query string, since time.Time, limit int,
	scan func(*sql.Rows) error,
) error {
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return nil
	}

	low, err := q.sinceRowid(ctx, since)
	if err != nil {
		return err
	}

	args := append(append([]any{low, blockyBlocked}, probesArgs()...), limit)

	rows, err := q.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}

	return rows.Err()
}
