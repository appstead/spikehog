package panel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/glebarez/go-sqlite" // registers the "sqlite" driver, the one Blocky writes the log with

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const (
	// DefaultQueryLimit and MaxQueryLimit bound one page of the query log.
	DefaultQueryLimit = 50
	MaxQueryLimit     = 200

	queryLogBusyTimeoutMs = 5000
	queryLogMaxConns      = 2
)

// QueryStatus is the user-facing outcome of a DNS query.
type QueryStatus string

const (
	StatusBlocked QueryStatus = "blocked"
	StatusAllowed QueryStatus = "allowed"
	// StatusThreats is a filter only: blocked by the ThreatsGroup list group (entries say "blocked").
	StatusThreats QueryStatus = "threats"
)

// ThreatsGroup is config.yml's list group of phishing and malware feeds; the journal counts its blocks
// as threats.
const ThreatsGroup = "threats"

// threatsCondition matches a block reason naming ThreatsGroup: "BLOCKED (threats: x)" or
// "BLOCKED (ads: x, threats: y)".
const threatsCondition = `(reason LIKE '%(` + ThreatsGroup + `:%' OR reason LIKE '%, ` + ThreatsGroup + `:%')`

// blockyBlocked is Blocky's response type for a query answered by blocking.
const blockyBlocked = "BLOCKED"

// QueryFilter selects a page of the query log. Zero values mean "no filter".
type QueryFilter struct {
	// Status keeps only blocked or only allowed queries.
	Status QueryStatus
	// Clients keeps the queries of these addresses; nil is every address, an empty list none.
	Clients []string
	// Search keeps domains containing this text (case-insensitive).
	Search string
	// Since keeps queries made at or after this time (inclusive, to the second).
	Since time.Time
	// Cursor continues a previous page: only entries older than it (exclusive).
	Cursor int64
	// Limit is the page size, 1..MaxQueryLimit.
	Limit int
}

// QueryEntry is one DNS query as the panel shows it.
type QueryEntry struct {
	ID         int64     `json:"id"`
	Time       time.Time `json:"time"`
	ClientIP   string    `json:"clientIp"`
	ClientName string    `json:"clientName,omitempty"`
	// DeviceName is the name the user gave the device in the panel.
	DeviceName   string       `json:"deviceName,omitempty"`
	Domain       string       `json:"domain"`
	Type         string       `json:"type"`
	Status       QueryStatus  `json:"status"`
	ResponseType string       `json:"responseType"`
	ResponseCode string       `json:"responseCode"`
	DurationMs   int64        `json:"durationMs"`
	Answer       string       `json:"answer,omitempty"`
	Reason       string       `json:"reason"`
	BlockedBy    []BlockMatch `json:"blockedBy,omitempty"`
}

// BlockMatch says which list group blocked a query, and by which rule.
type BlockMatch struct {
	List string `json:"list"`
	Rule string `json:"rule,omitempty"`
}

// QueryPage is one page of the query log, newest first.
type QueryPage struct {
	Items []QueryEntry `json:"items"`
	// NextCursor fetches the next (older) page; empty on the last page.
	NextCursor string `json:"nextCursor,omitempty"`
}

// QueryLog reads Blocky's SQLite query log read-only; Blocky owns the file and schema. Pages go by
// rowid (insertion order): request_ts is local-time text that stops sorting across a DST or TZ change,
// so time bounds become a rowid bound (sinceRowid).
type QueryLog struct {
	path string
	db   *sql.DB
	// maxClients bounds Activity: the most recently active client addresses are kept.
	maxClients int
}

// NewQueryLog prepares a reader for the log at path. The file may not exist yet.
func NewQueryLog(path string) (*QueryLog, error) {
	db, err := sql.Open("sqlite", queryLogDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open query log %s: %w", path, err)
	}

	db.SetMaxOpenConns(queryLogMaxConns)

	return &QueryLog{path: path, db: db, maxClients: maxDevices}, nil
}

// Close releases the database handle.
func (q *QueryLog) Close() error {
	return q.db.Close()
}

// queryLogDSN opens the file read-only, percent-encoding the path the way Blocky does
// (querylog.buildSQLiteDSN), so "?" or "#" in it cannot change the options.
func queryLogDSN(path string) string {
	encoded := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(path)

	return fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(%d)&_pragma=query_only(1)",
		encoded, queryLogBusyTimeoutMs)
}

// queryLogWriteDSN opens the existing file for writing (mode=rw never creates it), for Clear only.
func queryLogWriteDSN(path string) string {
	encoded := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(path)

	return fmt.Sprintf("file:%s?mode=rw&_pragma=busy_timeout(%d)", encoded, queryLogBusyTimeoutMs)
}

// Clear deletes every entry and returns how many went. It is the panel's only write to the log, on a
// connection of its own; Blocky keeps writing meanwhile (WAL), and retries a batch the delete held up.
func (q *QueryLog) Clear(ctx context.Context) (int64, error) {
	return q.write(ctx, func(db *sql.DB) (int64, error) {
		res, err := db.ExecContext(ctx, "DELETE FROM log_entries")
		if err != nil {
			return 0, fmt.Errorf("clear the query log: %w", err)
		}

		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("clear the query log: %w", err)
		}

		return n, nil
	})
}

// Compact gives the space of deleted entries back to the disk. After Clear it is quick: VACUUM copies
// only the rows left.
func (q *QueryLog) Compact(ctx context.Context) error {
	_, err := q.write(ctx, func(db *sql.DB) (int64, error) {
		if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
			return 0, fmt.Errorf("compact the query log: %w", err)
		}
		if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			return 0, fmt.Errorf("checkpoint the query log: %w", err)
		}

		return 0, nil
	})

	return err
}

// write runs fn on a short-lived writable connection; a log Blocky has not created yet needs nothing.
func (q *QueryLog) write(ctx context.Context, fn func(*sql.DB) (int64, error)) (int64, error) {
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}

	db, err := sql.Open("sqlite", queryLogWriteDSN(q.path))
	if err != nil {
		return 0, fmt.Errorf("open query log %s for writing: %w", q.path, err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		return 0, fmt.Errorf("open query log %s for writing: %w", q.path, err)
	}

	return fn(db)
}

// List returns one page of entries matching f, newest first.
func (q *QueryLog) List(ctx context.Context, f QueryFilter) (QueryPage, error) {
	page := QueryPage{Items: []QueryEntry{}}

	// Blocky creates the file with its first flush; until then the log is simply empty.
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return page, nil
	}

	where, args, err := q.conditions(ctx, f)
	if err != nil {
		return page, err
	}

	// one row more than the page tells whether there is a next page
	args = append(args, f.Limit+1)

	//nolint:gosec // G202: only fixed condition strings are joined; every value is a bound argument
	rows, err := q.db.QueryContext(ctx, `
		SELECT rowid, request_ts, client_ip, client_name, duration_ms, reason, response_type,
		       question_type, question_name, answer, response_code
		FROM log_entries
		WHERE `+where+`
		ORDER BY rowid DESC
		LIMIT ?`, args...)
	if err != nil {
		return page, fmt.Errorf("query log: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return page, err
		}

		page.Items = append(page.Items, e)
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("query log: %w", err)
	}

	if len(page.Items) > f.Limit {
		page.Items = page.Items[:f.Limit]
		page.NextCursor = strconv.FormatInt(page.Items[f.Limit-1].ID, 10)
	}

	return page, nil
}

// probesCondition leaves out spikehog's own probes, which are no device's queries: the panel's DNS check
// (checkDomain) and the setup check's browser probes (rulefile.BrowserCheckDomain); probesArgs binds it.
const probesCondition = `question_name <> ? AND question_name NOT LIKE ? ESCAPE '\'`

func probesArgs() []any {
	return []any{checkDomain, "%." + escapeLike(rulefile.BrowserCheckDomain)}
}

// conditions turns f into a WHERE clause of fixed strings and its bound arguments.
func (q *QueryLog) conditions(ctx context.Context, f QueryFilter) (string, []any, error) {
	where := []string{probesCondition}
	args := probesArgs()

	if !f.Since.IsZero() {
		low, err := q.sinceRowid(ctx, f.Since)
		if err != nil {
			return "", nil, err
		}

		where = append(where, "rowid >= ?")
		args = append(args, low)
	}

	if f.Cursor > 0 {
		where = append(where, "rowid < ?")
		args = append(args, f.Cursor)
	}

	switch f.Status {
	case StatusBlocked:
		where = append(where, "response_type = ?")
		args = append(args, blockyBlocked)
	case StatusAllowed:
		where = append(where, "response_type <> ?")
		args = append(args, blockyBlocked)
	case StatusThreats:
		where = append(where, "response_type = ?", threatsCondition)
		args = append(args, blockyBlocked)
	}

	if f.Clients != nil {
		clients, err := json.Marshal(f.Clients)
		if err != nil {
			return "", nil, fmt.Errorf("encode the addresses: %w", err)
		}

		where = append(where, "client_ip IN (SELECT value FROM json_each(?))")
		args = append(args, string(clients))
	}

	if f.Search != "" {
		where = append(where, `question_name LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(f.Search)+"%")
	}

	return strings.Join(where, " AND "), args, nil
}

// rowidBounds asks for each end apart: SQLite reads one end from the table's edge, but both at once by
// scanning a whole index.
const rowidBounds = "SELECT (SELECT min(rowid) FROM log_entries), (SELECT max(rowid) FROM log_entries)"

// sinceRowid returns a rowid such that rows at or above it were made at or after since. It binary
// searches rowids, comparing times inside SQLite, which parses the zone offset Blocky writes.
// Blocky inserts rows in time order, so time grows with rowid; gaps left by the retention cleanup are fine.
func (q *QueryLog) sinceRowid(ctx context.Context, since time.Time) (int64, error) {
	var lo, hi sql.NullInt64
	if err := q.db.QueryRowContext(ctx, rowidBounds).Scan(&lo, &hi); err != nil {
		return 0, fmt.Errorf("query log bounds: %w", err)
	}
	if !lo.Valid {
		return 0, nil
	}

	target := since.Unix()
	low, high := lo.Int64, hi.Int64+1 // the answer is in [low, high]; high means "no row is recent enough"

	for low < high {
		mid := low + (high-low)/2

		var ts int64
		err := q.db.QueryRowContext(ctx, `
			SELECT CAST(strftime('%s', request_ts) AS INTEGER) FROM log_entries
			WHERE rowid >= ? ORDER BY rowid LIMIT 1`, mid).Scan(&ts)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			high = mid
		case err != nil:
			return 0, fmt.Errorf("query log time bound: %w", err)
		case ts >= target:
			high = mid
		default:
			low = mid + 1
		}
	}

	return low, nil
}

func scanEntry(rows *sql.Rows) (QueryEntry, error) {
	var (
		e  QueryEntry
		ts any
	)

	err := rows.Scan(&e.ID, &ts, &e.ClientIP, &e.ClientName, &e.DurationMs, &e.Reason, &e.ResponseType,
		&e.Type, &e.Domain, &e.Answer, &e.ResponseCode)
	if err != nil {
		return e, fmt.Errorf("query log row: %w", err)
	}

	e.Time, err = parseLogTime(ts)
	if err != nil {
		return e, fmt.Errorf("query log row %d: %w", e.ID, err)
	}

	e.Status = StatusAllowed
	if e.ResponseType == blockyBlocked {
		e.Status = StatusBlocked
		e.BlockedBy = parseBlockReason(e.Reason)
	}

	return e, nil
}

// logTimeFormat is how the SQLite driver writes a time.Time (glebarez/go-sqlite, parseTimeFormats[0]).
const logTimeFormat = "2006-01-02 15:04:05.999999999-07:00"

// parseLogTime accepts what the driver returns for a DATETIME column: a parsed time, or the raw
// text when it could not parse it.
func parseLogTime(v any) (time.Time, error) {
	switch t := v.(type) {
	case time.Time:
		return t.UTC(), nil
	case string:
		parsed, err := time.Parse(logTimeFormat, t)
		if err != nil {
			return time.Time{}, fmt.Errorf("request_ts %q: %w", t, err)
		}

		return parsed.UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("request_ts has type %T", v)
	}
}

// blockReasonRE matches Blocky's reason for a blocked query (resolver.renderBlockReason):
// "BLOCKED (ads: doubleclick.net, threats: evil.example)", optionally "BLOCKED CNAME (...)".
var blockReasonRE = regexp.MustCompile(`^BLOCKED(?: [A-Z]+)? \((.+)\)$`)

// parseBlockReason extracts the list groups and rules from a block reason. A reason without
// "group: rule" pairs (such as "BLOCKED (ALLOWLIST ONLY)") yields nothing; the raw reason stays.
func parseBlockReason(reason string) []BlockMatch {
	m := blockReasonRE.FindStringSubmatch(reason)
	if m == nil {
		return nil
	}

	var matches []BlockMatch

	for part := range strings.SplitSeq(m[1], ", ") {
		list, rule, ok := strings.Cut(part, ": ")
		if !ok {
			return nil
		}

		matches = append(matches, BlockMatch{List: list, Rule: rule})
	}

	return matches
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// Asked reports whether a query for name (lower case, no trailing dot) was logged at or after since.
func (q *QueryLog) Asked(ctx context.Context, name string, since time.Time) (bool, error) {
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	low, err := q.sinceRowid(ctx, since)
	if err != nil {
		return false, err
	}

	var n int
	err = q.db.QueryRowContext(ctx,
		"SELECT count(*) FROM (SELECT 1 FROM log_entries WHERE rowid >= ? AND question_name = ? LIMIT 1)",
		low, name).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("query log lookup: %w", err)
	}

	return n > 0, nil
}

// DeviceActivity is one device's queries in a time window, from the query log.
type DeviceActivity struct {
	IP string
	// Hostname is what Blocky's client lookup found (asked from the router); empty when it found nothing.
	Hostname        string
	Queries         int
	Blocked         int
	First, LastSeen time.Time
}

// Activity sums up the queries of each client address since the given time (inclusive, to the second), for
// the maxClients addresses that queried last.
func (q *QueryLog) Activity(ctx context.Context, since time.Time) ([]DeviceActivity, error) {
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	low, err := q.sinceRowid(ctx, since)
	if err != nil {
		return nil, err
	}

	rows, err := q.db.QueryContext(ctx, `
		SELECT g.client_ip, g.name, g.queries, g.blocked, f.request_ts, l.request_ts
		FROM (
			SELECT client_ip, max(client_name) AS name, count(*) AS queries,
			       sum(response_type = ?) AS blocked, min(rowid) AS first_id, max(rowid) AS last_id
			FROM log_entries
			WHERE rowid >= ? AND `+probesCondition+`
			GROUP BY client_ip
			ORDER BY last_id DESC
			LIMIT ?
		) g
		JOIN log_entries f ON f.rowid = g.first_id
		JOIN log_entries l ON l.rowid = g.last_id`, append(append([]any{blockyBlocked, low}, probesArgs()...),
		q.maxClients)...)
	if err != nil {
		return nil, fmt.Errorf("query log activity: %w", err)
	}
	defer rows.Close()

	var out []DeviceActivity

	for rows.Next() {
		var (
			a           DeviceActivity
			name        string
			first, last any
		)

		if err := rows.Scan(&a.IP, &name, &a.Queries, &a.Blocked, &first, &last); err != nil {
			return nil, fmt.Errorf("query log activity: %w", err)
		}

		if a.First, err = parseLogTime(first); err != nil {
			return nil, err
		}
		if a.LastSeen, err = parseLogTime(last); err != nil {
			return nil, err
		}

		// Blocky stores the address itself when the lookup found no name
		if name != a.IP {
			a.Hostname = name
		}

		out = append(out, a)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query log activity: %w", err)
	}

	return out, nil
}

// QueryCounts are the journal's tab counts for one filter, whatever its status.
type QueryCounts struct {
	All     int `json:"all"`
	Blocked int `json:"blocked"`
	Threats int `json:"threats"`
	Allowed int `json:"allowed"`
}

// Counts counts the queries f matches, per status; f.Status and f.Cursor are ignored.
func (q *QueryLog) Counts(ctx context.Context, f QueryFilter) (QueryCounts, error) {
	var c QueryCounts

	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return c, nil
	}

	f.Status, f.Cursor = "", 0

	where, args, err := q.conditions(ctx, f)
	if err != nil {
		return c, err
	}

	args = append([]any{blockyBlocked, blockyBlocked}, args...)

	//nolint:gosec // G701: only fixed condition strings are joined; every value is a bound argument
	err = q.db.QueryRowContext(ctx, `
		SELECT count(*), coalesce(sum(response_type = ?), 0),
		       coalesce(sum(response_type = ? AND `+threatsCondition+`), 0)
		FROM log_entries
		WHERE `+where, args...).Scan(&c.All, &c.Blocked, &c.Threats)
	if err != nil {
		return c, fmt.Errorf("query log counts: %w", err)
	}

	c.Allowed = c.All - c.Blocked

	return c, nil
}

// DomainCount is a name some clients asked for, and how often.
type DomainCount struct {
	Domain  string `json:"domain"`
	Queries int    `json:"queries"`
}

// Domains lists the names clients asked for since the given time and got an answer for (not blocked),
// the limit asked most often first.
func (q *QueryLog) Domains(ctx context.Context, clients []string, since time.Time, limit int) ([]DomainCount, error) {
	if len(clients) == 0 {
		return nil, nil
	}

	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	low, err := q.sinceRowid(ctx, since)
	if err != nil {
		return nil, err
	}

	list, err := json.Marshal(clients)
	if err != nil {
		return nil, fmt.Errorf("query log domains: %w", err)
	}

	args := append(append([]any{low, blockyBlocked}, probesArgs()...), string(list), limit)

	rows, err := q.db.QueryContext(ctx, `
		SELECT lower(rtrim(question_name, '.')) AS name, count(*) AS n FROM log_entries
		WHERE rowid >= ? AND response_type <> ? AND `+probesCondition+`
		  AND client_ip IN (SELECT value FROM json_each(?))
		GROUP BY name ORDER BY n DESC, name LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("query log domains: %w", err)
	}
	defer rows.Close()

	var out []DomainCount

	for rows.Next() {
		var d DomainCount
		if err := rows.Scan(&d.Domain, &d.Queries); err != nil {
			return nil, fmt.Errorf("query log domains: %w", err)
		}

		out = append(out, d)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query log domains: %w", err)
	}

	return out, nil
}

// maxWindowNames bounds the names one anomaly pass reads: a tunnel at full speed fills it in minutes.
const maxWindowNames = 20000

// windowNameLength: shorter names are read only when they got NXDOMAIN; a tunnel's names are long.
const windowNameLength = 35

// QueryWindow is what anomaly detection reads of the query log since a moment: the queries of every
// client address, and the distinct names a client got NXDOMAIN for or that are long. Blocked queries and
// the panel's probes are left out.
type QueryWindow struct {
	Queries map[string]int
	Names   []WindowName
}

// WindowName is one client's name in a QueryWindow; NX: it got NXDOMAIN.
type WindowName struct {
	Client string
	Name   string
	NX     bool
}

// Window reads the QueryWindow since since.
func (q *QueryLog) Window(ctx context.Context, since time.Time) (QueryWindow, error) {
	w := QueryWindow{Queries: map[string]int{}}

	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return w, nil
	}

	low, err := q.sinceRowid(ctx, since)
	if err != nil {
		return w, err
	}

	if err := q.windowQueries(ctx, low, w.Queries); err != nil {
		return w, err
	}

	rows, err := q.db.QueryContext(ctx, `
		SELECT client_ip, lower(rtrim(question_name, '.')) AS name, max(response_code = 'NXDOMAIN')
		FROM log_entries
		WHERE rowid >= ? AND response_type <> ? AND `+probesCondition+`
		  AND (response_code = 'NXDOMAIN' OR length(question_name) >= ?)
		GROUP BY client_ip, name
		LIMIT ?`, append(append([]any{low, blockyBlocked}, probesArgs()...), windowNameLength, maxWindowNames)...)
	if err != nil {
		return w, fmt.Errorf("query log window: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var n WindowName
		if err := rows.Scan(&n.Client, &n.Name, &n.NX); err != nil {
			return w, fmt.Errorf("query log window: %w", err)
		}

		w.Names = append(w.Names, n)
	}

	if err := rows.Err(); err != nil {
		return w, fmt.Errorf("query log window: %w", err)
	}

	return w, nil
}

func (q *QueryLog) windowQueries(ctx context.Context, low int64, into map[string]int) error {
	rows, err := q.db.QueryContext(ctx, `
		SELECT client_ip, count(*) FROM log_entries
		WHERE rowid >= ? AND `+probesCondition+`
		GROUP BY client_ip
		LIMIT ?`, append(append([]any{low}, probesArgs()...), q.maxClients)...)
	if err != nil {
		return fmt.Errorf("query log window counts: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			client string
			n      int
		)
		if err := rows.Scan(&client, &n); err != nil {
			return fmt.Errorf("query log window counts: %w", err)
		}

		into[client] = n
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("query log window counts: %w", err)
	}

	return nil
}
