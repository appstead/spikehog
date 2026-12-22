package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	blockyTimeout = 5 * time.Second
	// listRefreshTimeout bounds a list refresh: Blocky downloads every list again and answers when done
	// (a slow board with retrying downloads takes minutes).
	listRefreshTimeout = 10 * time.Minute
	// maxErrorBody caps how much of a Blocky error response is copied into the error message.
	maxErrorBody = 512
)

// ErrStatsDisabled means Blocky runs without `statistics.enable: true`.
var ErrStatsDisabled = errors.New("statistics are disabled in Blocky")

// Blocky is a small client for the parts of Blocky's REST API the panel uses.
type Blocky struct {
	base          string
	client        *http.Client
	refreshClient *http.Client
}

// NewBlocky creates a client for the API at baseURL (without the /api suffix).
func NewBlocky(baseURL string) *Blocky {
	return &Blocky{
		base:          strings.TrimRight(baseURL, "/"),
		client:        &http.Client{Timeout: blockyTimeout},
		refreshClient: &http.Client{Timeout: listRefreshTimeout},
	}
}

// BlockingStatus mirrors Blocky's /api/blocking/status answer.
type BlockingStatus struct {
	Enabled         bool     `json:"enabled"`
	DisabledGroups  []string `json:"disabledGroups,omitempty"`
	AutoEnableInSec int      `json:"autoEnableInSec,omitempty"`
}

// Status returns whether blocking is on and, during a pause, when it comes back.
func (b *Blocky) Status(ctx context.Context) (BlockingStatus, error) {
	var st BlockingStatus

	err := b.getJSON(ctx, "/api/blocking/status", &st)

	return st, err
}

// Pause turns blocking off for d. Blocky turns it back on by itself.
func (b *Blocky) Pause(ctx context.Context, d time.Duration) error {
	q := url.Values{"duration": {d.String()}}

	return b.get(ctx, "/api/blocking/disable?"+q.Encode(), nil)
}

// Resume turns blocking back on.
func (b *Blocky) Resume(ctx context.Context) error {
	return b.get(ctx, "/api/blocking/enable", nil)
}

// Stats returns Blocky's /api/stats document as is.
func (b *Blocky) Stats(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage

	err := b.get(ctx, "/api/stats", func(body io.Reader) error {
		return json.NewDecoder(body).Decode(&raw)
	})

	return raw, err
}

// ListCounts are the entries per list group Blocky holds now (the "lists" part of /api/stats).
type ListCounts struct {
	Denylist map[string]int `json:"denylist"`
}

// ListCounts returns how many entries each denylist group has.
func (b *Blocky) ListCounts(ctx context.Context) (ListCounts, error) {
	var doc struct {
		Lists ListCounts `json:"lists"`
	}

	err := b.getJSON(ctx, "/api/stats", &doc)

	return doc.Lists, err
}

// QueryResult mirrors Blocky's /api/query answer.
type QueryResult struct {
	Reason       string `json:"reason"`
	Response     string `json:"response"`
	ResponseType string `json:"responseType"`
	ReturnCode   string `json:"returnCode"`
}

// Query resolves name (type A) through Blocky's resolvers as a client named client (its list groups in
// clientGroupsBlock); "" asks as the panel's machine, a device without a profile. Blocky takes the name from
// an "id-<client>." host.
func (b *Blocky) Query(ctx context.Context, name, client string) (QueryResult, error) {
	body, err := json.Marshal(map[string]string{"query": name, "type": "A"})
	if err != nil {
		return QueryResult{}, err
	}

	host := ""
	if client != "" {
		host = "id-" + client + ".spikehog.internal"
	}

	var res QueryResult

	req := blockyRequest{method: http.MethodPost, path: "/api/query", body: bytes.NewReader(body), host: host}
	err = b.do(ctx, b.client, req, func(r io.Reader) error { return json.NewDecoder(r).Decode(&res) })

	return res, err
}

// RefreshLists downloads every list again; it returns when Blocky is done.
func (b *Blocky) RefreshLists(ctx context.Context) error {
	return b.send(ctx, b.refreshClient, http.MethodPost, "/api/lists/refresh", nil)
}

func (b *Blocky) getJSON(ctx context.Context, path string, out any) error {
	return b.get(ctx, path, func(body io.Reader) error {
		return json.NewDecoder(body).Decode(out)
	})
}

func (b *Blocky) get(ctx context.Context, path string, decode func(io.Reader) error) error {
	return b.send(ctx, b.client, http.MethodGet, path, decode)
}

func (b *Blocky) send(
	ctx context.Context, client *http.Client, method, path string, decode func(io.Reader) error,
) error {
	return b.do(ctx, client, blockyRequest{method: method, path: path}, decode)
}

// blockyRequest is one call to Blocky's API: body is JSON (nil for none); host, when set, is the Host header.
type blockyRequest struct {
	method, path string
	body         io.Reader
	host         string
}

// do sends the request and decodes a 2xx answer.
func (b *Blocky) do(ctx context.Context, client *http.Client, r blockyRequest, decode func(io.Reader) error) error {
	path := r.path

	req, err := http.NewRequestWithContext(ctx, r.method, b.base+path, r.body)
	if err != nil {
		return err
	}

	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if r.host != "" {
		req.Host = r.host
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("blocky %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusServiceUnavailable && strings.HasPrefix(path, "/api/stats") {
		return ErrStatsDisabled
	}
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))

		return fmt.Errorf("blocky %s: %s: %s", path, resp.Status, strings.TrimSpace(string(msg)))
	}

	if decode == nil {
		_, _ = io.Copy(io.Discard, resp.Body)

		return nil
	}

	if err := decode(resp.Body); err != nil {
		return fmt.Errorf("blocky %s: decode: %w", path, err)
	}

	return nil
}
