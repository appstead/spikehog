package panel

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxSearchLen  = 253 // the longest DNS name
	day           = 24 * time.Hour
	week          = 7 * day
	defaultWindow = "24h"
)

// queryWindow maps the journal's periods to durations; Blocky keeps 7 days (logRetentionDays).
func queryWindow(name string) (time.Duration, bool) {
	switch name {
	case "1h":
		return time.Hour, true
	case "24h":
		return day, true
	case "7d":
		return week, true
	default:
		return 0, false
	}
}

// queryFilter reads the journal's query string. device is a device's id and stands for all its addresses; an
// unknown one has no queries.
func (s *Server) queryFilter(r *http.Request) (QueryFilter, string) {
	f, msg := parseQueryFilter(r.URL.Query(), time.Now())

	if id := strings.TrimSpace(r.URL.Query().Get("device")); id != "" {
		f.Clients = s.devices.AddressesOf(id)
	}

	return f, msg
}

// handleQueries serves GET /api/queries?status=&device=&client=&q=&window=&cursor=&limit= .
func (s *Server) handleQueries(w http.ResponseWriter, r *http.Request) {
	f, msg := s.queryFilter(r)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "bad_filter", msg)

		return
	}

	page, err := s.Queries(r.Context(), f)
	if err != nil {
		s.log.Error("Server.handleQueries: reading the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be read")

		return
	}

	writeJSON(w, http.StatusOK, page)
}

// Queries is one page of the journal, each entry with the name the user gave its device.
func (o *Ops) Queries(ctx context.Context, f QueryFilter) (QueryPage, error) {
	page, err := o.queries.List(ctx, f)
	if err != nil {
		return QueryPage{}, err
	}

	names := o.devices.NamesByIP()
	for i := range page.Items {
		page.Items[i].DeviceName = names[page.Items[i].ClientIP]
	}

	return page, nil
}

// QueryCounts are the journal's counts per status for a filter.
func (o *Ops) QueryCounts(ctx context.Context, f QueryFilter) (QueryCounts, error) {
	return o.queries.Counts(ctx, f)
}

// handleQueryCounts serves GET /api/queries/counts?device=&client=&q=&window= : the journal's tab counts.
func (s *Server) handleQueryCounts(w http.ResponseWriter, r *http.Request) {
	f, msg := s.queryFilter(r)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "bad_filter", msg)

		return
	}

	counts, err := s.QueryCounts(r.Context(), f)
	if err != nil {
		s.log.Error("Server.handleQueryCounts: reading the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be read")

		return
	}

	writeJSON(w, http.StatusOK, counts)
}

type clearedLog struct {
	Deleted int64 `json:"deleted"`
}

// handleClearQueries serves DELETE /api/queries (body {}): deletes the whole journal. Blocky's own
// statistics live in its memory and stay.
func (s *Server) handleClearQueries(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	if !readJSON(w, r, &body) {
		return
	}

	n, err := s.queries.Clear(r.Context())
	if err != nil {
		s.log.Error("Server.handleClearQueries: clearing the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be cleared")

		return
	}

	s.activity.reset()
	s.notify.logCleared()
	s.log.Info("query log cleared", "deleted", n, "client", clientAddr(r))

	// the entries are gone either way; a failed compaction only leaves the file its size
	if err := s.queries.Compact(r.Context()); err != nil {
		s.log.Warn("Server.handleClearQueries: compacting the query log failed", "error", err)
	}

	writeJSON(w, http.StatusOK, clearedLog{Deleted: n})
}

// parseQueryFilter validates the journal's query string. A non-empty message means it is invalid.
func parseQueryFilter(v url.Values, now time.Time) (QueryFilter, string) {
	get := func(k string) string { return strings.TrimSpace(v.Get(k)) }

	f := QueryFilter{Limit: DefaultQueryLimit}

	switch st := QueryStatus(get("status")); st {
	case "", "all":
	case StatusBlocked, StatusAllowed, StatusThreats:
		f.Status = st
	default:
		return f, "status must be blocked, threats, allowed or all"
	}

	if c := get("client"); c != "" {
		addr, err := netip.ParseAddr(c)
		if err != nil {
			return f, "client must be an IP address"
		}

		f.Clients = []string{addr.String()}
	}

	f.Search = strings.ToLower(get("q"))
	if len(f.Search) > maxSearchLen {
		return f, "q is too long"
	}

	window := get("window")
	if window == "" {
		window = defaultWindow
	}

	d, ok := queryWindow(window)
	if !ok {
		return f, "window must be 1h, 24h or 7d"
	}

	f.Since = now.Add(-d)

	return parsePaging(f, get("cursor"), get("limit"))
}

func parsePaging(f QueryFilter, cursor, limit string) (QueryFilter, string) {
	if cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n <= 0 {
			return f, "cursor is invalid"
		}

		f.Cursor = n
	}

	if limit != "" {
		n, err := strconv.Atoi(limit)
		if err != nil || n < 1 || n > MaxQueryLimit {
			return f, "limit must be between 1 and " + strconv.Itoa(MaxQueryLimit)
		}

		f.Limit = n
	}

	return f, ""
}
