package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// slowDNSEvery and slowDNSWindow: each round reads the last 15 minutes of answers from upstreams.
	slowDNSEvery  = 5 * time.Minute
	slowDNSWindow = 15 * time.Minute
	// slowDNSThreshold: an upstream whose 95th percentile is above it is slow for that round. Browsing feels
	// sluggish well before a second; 300 ms is several times what Quad9 or Cloudflare answer in.
	slowDNSThreshold = 300 * time.Millisecond
	// slowDNSRounds: a slow upstream counts only after this many slow rounds in a row, so one burst is quiet.
	slowDNSRounds = 2
	// slowDNSMinQueries: a round with fewer answers from an upstream says nothing about it.
	slowDNSMinQueries = 30
	// maxUpstreams bounds the upstreams one round reads: Blocky asks at most a few, plus conditional ones.
	maxUpstreams = 20

	resolvedPrefix = "RESOLVED ("
)

// UpstreamSpeed is how fast an upstream answered in a window: Upstream as Blocky names it ("tcp+udp:9.9.9.9",
// "https://dns.quad9.net/dns-query"), its answers, and their 95th percentile.
type UpstreamSpeed struct {
	Upstream string `json:"upstream"`
	Queries  int    `json:"queries"`
	P95Ms    int    `json:"p95Ms"`
}

// upstreamSpeedSQL is each upstream's 95th percentile by nearest rank: the ceil(0.95·n)-th of its n answers,
// fastest first. Cached and blocked answers name no upstream; they are left out.
const upstreamSpeedSQL = `
	WITH r AS (
		SELECT reason, duration_ms,
			row_number() OVER (PARTITION BY reason ORDER BY duration_ms) AS k,
			count(*) OVER (PARTITION BY reason) AS n
		FROM log_entries
		WHERE rowid >= ? AND response_type = 'RESOLVED' AND reason LIKE 'RESOLVED (%' AND ` + probesCondition + `
	)
	SELECT reason, n, duration_ms FROM r WHERE k = (n * 95 + 99) / 100
	ORDER BY n DESC LIMIT ?`

// UpstreamSpeeds measures each upstream's answers since since, busiest first.
func (q *QueryLog) UpstreamSpeeds(ctx context.Context, since time.Time) ([]UpstreamSpeed, error) {
	if _, err := os.Stat(q.path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	low, err := q.sinceRowid(ctx, since)
	if err != nil {
		return nil, err
	}

	rows, err := q.db.QueryContext(ctx, upstreamSpeedSQL, append(append([]any{low}, probesArgs()...), maxUpstreams)...)
	if err != nil {
		return nil, fmt.Errorf("query log upstream speeds: %w", err)
	}
	defer rows.Close()

	var out []UpstreamSpeed

	for rows.Next() {
		var (
			reason string
			s      UpstreamSpeed
		)

		if err := rows.Scan(&reason, &s.Queries, &s.P95Ms); err != nil {
			return nil, fmt.Errorf("query log upstream speeds: %w", err)
		}

		s.Upstream = strings.TrimSuffix(strings.TrimPrefix(reason, resolvedPrefix), ")")
		out = append(out, s)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query log upstream speeds: %w", err)
	}

	return out, nil
}

// slowDNSWatch remembers the rounds: how many slow rounds in a row each upstream had, which are slow now,
// and which the user was told about.
type slowDNSWatch struct {
	mu      sync.Mutex
	streak  map[string]int
	slow    []UpstreamSpeed
	told    map[string]bool
	checked time.Time
}

func newSlowDNSWatch() *slowDNSWatch {
	return &slowDNSWatch{streak: map[string]int{}, told: map[string]bool{}}
}

// record counts one round's speeds and returns the upstreams that just became slow. An upstream with too
// few answers, or missing from the round, starts again from zero.
func (w *slowDNSWatch) record(speeds []UpstreamSpeed, now time.Time) []UpstreamSpeed {
	w.mu.Lock()
	defer w.mu.Unlock()

	streak := map[string]int{}
	w.slow = nil

	var fresh []UpstreamSpeed

	for _, s := range speeds {
		if s.Queries < slowDNSMinQueries || time.Duration(s.P95Ms)*time.Millisecond <= slowDNSThreshold {
			continue
		}

		streak[s.Upstream] = w.streak[s.Upstream] + 1
		if streak[s.Upstream] < slowDNSRounds {
			continue
		}

		w.slow = append(w.slow, s)

		if !w.told[s.Upstream] {
			fresh = append(fresh, s)
		}
	}

	// told lasts while the upstream stays slow: the next slow spell is news again
	for u := range w.told {
		if streak[u] < slowDNSRounds {
			delete(w.told, u)
		}
	}

	for _, s := range fresh {
		w.told[s.Upstream] = true
	}

	w.streak, w.checked = streak, now

	return fresh
}

// dnsSpeedView is GET /api/dns/speed: the upstreams slow now, as of the last round.
type dnsSpeedView struct {
	Slow []UpstreamSpeed `json:"slow"`
	// Checked is when the last round ran; nil before the first, 5 minutes after the panel starts.
	Checked *time.Time `json:"checked,omitempty"`
}

func (w *slowDNSWatch) view() dnsSpeedView {
	w.mu.Lock()
	defer w.mu.Unlock()

	v := dnsSpeedView{Slow: append([]UpstreamSpeed{}, w.slow...)}
	if !w.checked.IsZero() {
		checked := w.checked.UTC()
		v.Checked = &checked
	}

	return v
}

// watchSlowDNS runs a round every slowDNSEvery until ctx ends.
func (o *Ops) watchSlowDNS(ctx context.Context) {
	ticker := time.NewTicker(slowDNSEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			o.slowDNSRound(ctx, time.Now())
		}
	}
}

// slowDNSRound measures the upstreams over the last window and tells the user about one that became slow.
func (o *Ops) slowDNSRound(ctx context.Context, now time.Time) {
	speeds, err := o.queries.UpstreamSpeeds(ctx, now.Add(-slowDNSWindow))
	if err != nil {
		o.log.Warn("Ops.slowDNSRound: the query log cannot be read", "error", err)

		return
	}

	lang := o.lang()

	for _, s := range o.slowDNS.record(speeds, now) {
		o.log.Warn("Ops.slowDNSRound: an upstream answers slowly", "upstream", s.Upstream, "p95Ms", s.P95Ms,
			"queries", s.Queries)

		o.notify.notify(ctx, eventSlowDNS, fmt.Sprintf(tr(lang,
			"spikehog: DNS-сервер %s відповідає повільно — %d мс на 5%% найдовших запитів за 15 хвилин. "+
				"Через це сайти відкриваються із затримкою; можна вибрати інший сервер у налаштуваннях.",
			"spikehog: the DNS server %s answers slowly: %d ms for the slowest 5%% of queries in 15 minutes. "+
				"Sites open late because of it; you can pick another server in the settings."),
			s.Upstream, s.P95Ms))
	}
}

// handleDNSSpeed serves GET /api/dns/speed.
func (s *Server) handleDNSSpeed(w http.ResponseWriter, _ *http.Request) {
	v := s.slowDNS.view()
	slices.SortFunc(v.Slow, func(a, b UpstreamSpeed) int { return b.P95Ms - a.P95Ms })

	writeJSON(w, http.StatusOK, v)
}
