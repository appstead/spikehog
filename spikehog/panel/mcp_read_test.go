package panel

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const (
	phoneIP = "192.168.0.24"
	tvIP    = "192.168.0.31"
)

// withJournal writes a small journal: a phone and a TV, a phishing domain, an ad and ordinary traffic.
func (h *harness) withJournal() {
	h.t.Helper()

	threat := "BLOCKED (threats: evil.example)"
	writeBlockyLog(h.t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{ago: 3 * day, zone: time.UTC, client: phoneIP, domain: "evil.example", respType: "BLOCKED", reason: threat},
		{ago: 2 * time.Hour, zone: time.UTC, client: tvIP, domain: "ads.tv.example", respType: "BLOCKED", reason: "BLOCKED (ads: tv.example)"},
		{ago: time.Hour - time.Minute, zone: time.UTC, client: tvIP, domain: "cdn.evil.example", respType: "BLOCKED", reason: threat},
		{ago: 30 * time.Minute, zone: time.UTC, client: phoneIP, domain: "notevil.example", respType: "RESOLVED", reason: "RESOLVED"},
		{ago: 5 * time.Minute, zone: time.UTC, client: phoneIP, domain: "evil.example", respType: "BLOCKED", reason: threat},
	})
	h.syncDevices()
}

func TestMCPSearchQueries(t *testing.T) {
	h := newHarness(t)
	h.withJournal()
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	var page QueryPage
	if res := callToolWith(t, session, "search_queries", nil, &page); res.IsError {
		t.Fatalf("search_queries: %s", toolText(res))
	}

	if got := domains(page); !slices.Equal(got, []string{"evil.example", "notevil.example", "cdn.evil.example", "ads.tv.example"}) {
		t.Errorf("last 24 hours = %v, want the 4 newest, newest first", got)
	}

	args := map[string]any{"status": "threats", "period": "7d", "device": phoneIP, "domain": "EVIL"}
	if res := callToolWith(t, session, "search_queries", args, &page); res.IsError {
		t.Fatalf("search_queries %v: %s", args, toolText(res))
	}

	if got := domains(page); !slices.Equal(got, []string{"evil.example", "evil.example"}) {
		t.Errorf("the phone's threats in 7 days = %v, want evil.example twice", got)
	}

	args = map[string]any{"limit": 1}
	if res := callToolWith(t, session, "search_queries", args, &page); res.IsError || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("one entry per page = %+v (%s), want one entry and a cursor", page, toolText(res))
	}

	args = map[string]any{"limit": 1, "cursor": page.NextCursor}
	if res := callToolWith(t, session, "search_queries", args, &page); res.IsError || domains(page)[0] != "notevil.example" {
		t.Errorf("the next page = %v (%s), want notevil.example", domains(page), toolText(res))
	}
}

func TestMCPSearchQueriesRefusesBadArguments(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"status": "unknown"}, "status must be all, blocked, threats or allowed"},
		{map[string]any{"period": "30d"}, "period must be 1h, 24h or 7d"},
		{map[string]any{"device": "the phone"}, "device must be an IP address"},
		{map[string]any{"limit": MaxQueryLimit + 1}, "limit must be between 1 and 200"},
		{map[string]any{"cursor": "-1"}, "cursor is invalid"},
	} {
		res := callToolWith(t, session, "search_queries", tc.args, nil)
		if !res.IsError || toolText(res) != tc.want {
			t.Errorf("search_queries %v: error %v, text %q; want %q", tc.args, res.IsError, toolText(res), tc.want)
		}
	}
}

func TestMCPExplainDomain(t *testing.T) {
	h := newHarness(t)
	h.withJournal()

	h.blocky.mu.Lock()
	h.blocky.blockedNames = map[string]string{"evil.example": "BLOCKED (threats: evil.example)"}
	h.blocky.mu.Unlock()

	if _, _, err := h.ops.SetRule(t.Context(), "*.evil.example", ActionBlock, "test"); err != nil {
		t.Fatal(err)
	}

	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	var ex domainExplanation
	if res := callToolWith(t, session, "explain_domain", map[string]any{"domain": "https://Evil.Example/login"}, &ex); res.IsError {
		t.Fatalf("explain_domain: %s", toolText(res))
	}

	if ex.Domain != "evil.example" || !ex.Now.Blocked || !ex.Threat || !ex.Protection.Enabled {
		t.Errorf("explanation = %+v, want evil.example blocked now as a threat", ex)
	}

	if want := []BlockMatch{{List: ThreatsGroup, Rule: "evil.example"}}; !slices.Equal(ex.Now.BlockedBy, want) {
		t.Errorf("blocked by %v, want %v", ex.Now.BlockedBy, want)
	}

	if len(ex.Rules) != 1 || ex.Rules[0].Domain != "*.evil.example" || ex.Rules[0].Action != ActionBlock {
		t.Errorf("rules = %+v, want the *.evil.example block", ex.Rules)
	}

	// notevil.example contains the text but is another domain
	if got := domains(QueryPage{Items: ex.Recent}); !slices.Equal(got, []string{"evil.example", "cdn.evil.example", "evil.example"}) {
		t.Errorf("recent = %v, want the domain and its subdomain, newest first", got)
	}

	want := []domainDevice{{IP: phoneIP, Queries: 2, Blocked: 2}, {IP: tvIP, Queries: 1, Blocked: 1}}
	if !slices.Equal(ex.Devices, want) {
		t.Errorf("devices = %+v, want %+v", ex.Devices, want)
	}
}

func TestMCPExplainDomainOfAnOrdinaryName(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	var ex domainExplanation
	if res := callToolWith(t, session, "explain_domain", map[string]any{"domain": "example.org"}, &ex); res.IsError {
		t.Fatalf("explain_domain: %s", toolText(res))
	}

	if ex.Now.Blocked || ex.Threat || ex.Now.ResponseType != "RESOLVED" || len(ex.Rules) != 0 || len(ex.Recent) != 0 {
		t.Errorf("explanation = %+v, want resolved, no rules, no journal", ex)
	}

	for domain, want := range map[string]string{"co.uk": ErrTooBroad.Error(), "not a domain": ErrBadDomain.Error()} {
		res := callToolWith(t, session, "explain_domain", map[string]any{"domain": domain}, nil)
		if !res.IsError || toolText(res) != want {
			t.Errorf("explain_domain %q: error %v, text %q; want %q", domain, res.IsError, toolText(res), want)
		}
	}
}

func TestMCPReadToolsAnswer(t *testing.T) {
	h := newHarness(t)
	h.withShippedConfig()
	h.withJournal()
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	var devices deviceList
	if res := callTool(t, session, "list_devices", &devices); res.IsError || devices.Counts.All != 2 {
		t.Errorf("list_devices = %+v (%s), want the phone and the TV", devices.Counts, toolText(res))
	}

	if _, _, err := h.ops.SetRule(t.Context(), "example.org", ActionAllow, "test"); err != nil {
		t.Fatal(err)
	}

	var rules rulesList
	if res := callTool(t, session, "list_rules", &rules); res.IsError || len(rules.Rules) != 1 || rules.Rules[0].Domain != "example.org" {
		t.Errorf("list_rules = %+v (%s), want example.org", rules, toolText(res))
	}

	var lists listsView
	if res := callTool(t, session, "list_blocklists", &lists); res.IsError || len(lists.Groups) == 0 {
		t.Errorf("list_blocklists = %+v (%s), want the shipped groups", lists, toolText(res))
	}

	var settings settingsView
	if res := callTool(t, session, "get_settings", &settings); res.IsError || settings.Provider == "" {
		t.Errorf("get_settings = %+v (%s), want the shipped provider", settings, toolText(res))
	}

	var system systemView
	if res := callTool(t, session, "get_system", &system); res.IsError || system.Version != version {
		t.Errorf("get_system = %+v (%s), want version %s", system, toolText(res), version)
	}

	var check checkView
	if res := callToolWith(t, session, "run_check", map[string]any{"device": phoneIP}, &check); res.IsError ||
		check.DNS.OK || !check.ThisDevice.Seen {
		t.Errorf("run_check = %+v (%s), want no DNS answer here and the phone seen", check, toolText(res))
	}

	if res := callToolWith(t, session, "run_check", map[string]any{"device": "phone"}, nil); !res.IsError {
		t.Error("run_check accepted a device that is not an IP address")
	}
}

func TestMCPReadToolErrorsHideInternals(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	// a broken config.yml: the panel's log says why, the assistant only learns that it failed
	if err := os.WriteFile(filepath.Join(h.cfg.ConfigDir, "config.yml"), []byte("blocking: [unclosed"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := callTool(t, session, "list_blocklists", nil)
	if !res.IsError || toolText(res) != errToolFailed.Error() {
		t.Errorf("list_blocklists with a broken config.yml: error %v, text %q; want %q", res.IsError, toolText(res), errToolFailed)
	}
}
