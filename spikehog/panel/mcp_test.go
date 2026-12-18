package panel

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// bearer adds an access token to every request.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)

	return b.next.RoundTrip(r)
}

// mcpToken creates a read-only access token.
func (h *harness) mcpToken() (Token, string) {
	h.t.Helper()

	tok, secret, err := h.tokens.Create("test", ScopeRead, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}

	return tok, secret
}

// mcpClient connects an MCP client with the token, as an assistant would.
func (h *harness) mcpClient(secret string) *mcp.ClientSession {
	h.t.Helper()

	transport := &mcp.StreamableClientTransport{
		Endpoint:             h.srv.URL + mcpPath,
		HTTPClient:           &http.Client{Transport: bearer{token: secret, next: http.DefaultTransport}},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)

	session, err := client.Connect(h.t.Context(), transport, nil)
	if err != nil {
		h.t.Fatalf("connect: %v", err)
	}
	h.t.Cleanup(func() { _ = session.Close() })

	return session
}

// callTool calls a tool without arguments and decodes its structured result into out.
func callTool(t *testing.T, session *mcp.ClientSession, name string, out any) *mcp.CallToolResult {
	t.Helper()

	return callToolWith(t, session, name, nil, out)
}

// callToolWith calls a tool with args and decodes its structured result into out.
func callToolWith(t *testing.T, session *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()

	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}

	if out != nil && !res.IsError {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: decode %s: %v", name, raw, err)
		}
	}

	return res
}

func toolText(res *mcp.CallToolResult) string {
	var b strings.Builder

	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}

	return b.String()
}

// mcpPost sends one raw MCP request with an Authorization header (empty for none).
func (h *harness) mcpPost(authorization string) result {
	h.t.Helper()

	header := http.Header{"Accept": {"application/json, text/event-stream"}}
	if authorization != "" {
		header.Set("Authorization", authorization)
	}

	return h.request(http.MethodPost, mcpPath, "application/json",
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, header)
}

func TestMCPDoesNotExistWithoutATokenAndNeedsOne(t *testing.T) {
	h := newHarness(t)

	if res := h.mcpPost("Bearer " + TokenPrefix + "anything"); res.status != http.StatusNotFound {
		t.Errorf("/mcp with no token created: status %d, want 404", res.status)
	}

	tok, secret := h.mcpToken()

	for _, authz := range []string{"", "Bearer", "Basic " + secret, "Bearer " + secret + "x"} {
		if res := h.mcpPost(authz); res.status != http.StatusUnauthorized {
			t.Errorf("/mcp with Authorization %q: status %d, want 401", authz, res.status)
		}
	}

	h.mcpClient(secret) // the right token connects

	if err := h.tokens.Revoke(tok.ID); err != nil {
		t.Fatal(err)
	}

	if res := h.mcpPost("Bearer " + secret); res.status != http.StatusNotFound {
		t.Errorf("/mcp after the only token was revoked: status %d, want 404", res.status)
	}
}

func TestMCPRevokedTokenIsRefused(t *testing.T) {
	h := newHarness(t)
	h.mcpToken() // keeps the endpoint on
	drop, secret := h.mcpToken()

	if err := h.tokens.Revoke(drop.ID); err != nil {
		t.Fatal(err)
	}

	if res := h.mcpPost("Bearer " + secret); res.status != http.StatusUnauthorized {
		t.Errorf("/mcp with a revoked token: status %d, want 401", res.status)
	}
}

func TestMCPThrottlesWrongTokens(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()

	for range loginMaxFailures {
		h.mcpPost("Bearer " + TokenPrefix + "wrong")
	}

	res := h.mcpPost("Bearer " + secret)
	if res.status != http.StatusTooManyRequests || res.header.Get("Retry-After") == "" {
		t.Errorf("/mcp after %d wrong tokens: status %d, Retry-After %q; want 429 with Retry-After",
			loginMaxFailures, res.status, res.header.Get("Retry-After"))
	}

	// the panel's password login keeps its own count
	if res, _ := h.do(http.MethodPost, "/api/login", `{"password":"anything at all"}`); res.status == http.StatusTooManyRequests {
		t.Error("wrong tokens locked the password login too")
	}
}

func TestMCPListsItsTools(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()

	res, err := h.mcpClient(secret).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]*mcp.ToolAnnotations{}
	for _, tool := range res.Tools {
		got[tool.Name] = tool.Annotations
	}

	for _, name := range []string{
		"get_status", "get_overview", "search_queries", "explain_domain", "list_devices", "list_rules",
		"list_blocklists", "get_settings", "run_check", "get_system",
	} {
		if a, ok := got[name]; !ok || a == nil || !a.ReadOnlyHint {
			t.Errorf("read tool %s: listed %v, annotations %+v", name, ok, a)
		}
	}

	// clients ask the user before a tool that is not read-only
	for _, name := range []string{
		"pause_protection", "resume_protection", "allow_domain", "block_domain", "remove_rule", "update_device",
		"refresh_blocklists", "change_settings",
	} {
		if a, ok := got[name]; !ok || a == nil || a.ReadOnlyHint || a.DestructiveHint == nil {
			t.Errorf("manage tool %s: listed %v, annotations %+v", name, ok, a)
		}
	}

	if len(got) != 18 {
		t.Errorf("%d tools, want 18", len(got))
	}
}

func TestMCPGetStatus(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	var st protectionStatus
	if res := callTool(t, session, "get_status", &st); res.IsError || !st.Enabled {
		t.Errorf("get_status = %+v (%s), want blocking on", st, toolText(res))
	}

	if _, err := h.ops.Pause(t.Context(), 5, "test"); err != nil {
		t.Fatal(err)
	}

	if res := callTool(t, session, "get_status", &st); res.IsError || st.Enabled || st.ResumesInSec == 0 {
		t.Errorf("get_status while paused = %+v (%s), want paused with a resume time", st, toolText(res))
	}
}

func TestMCPGetOverview(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	var ov overview
	if res := callTool(t, session, "get_overview", &ov); res.IsError || !ov.Protection.Enabled || ov.Last24h != nil {
		t.Errorf("get_overview with statistics off = %+v (%s), want protection and no last 24 hours", ov, toolText(res))
	}

	h.blocky.mu.Lock()
	h.blocky.stats = true
	h.blocky.mu.Unlock()

	if res := callTool(t, session, "get_overview", &ov); res.IsError || ov.Last24h == nil || ov.Last24h.Queries != 42 {
		t.Errorf("get_overview with statistics on = %+v (%s), want Blocky's 42 queries", ov, toolText(res))
	}
}

func TestMCPToolErrorsHideInternals(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	h.blocky.mu.Lock()
	h.blocky.restarting = true
	h.blocky.mu.Unlock()

	res := callTool(t, session, "get_status", nil)
	if !res.IsError || toolText(res) != "the DNS service is not responding" {
		t.Errorf("get_status with Blocky down: error %v, text %q; want the plain reason only", res.IsError, toolText(res))
	}
}
