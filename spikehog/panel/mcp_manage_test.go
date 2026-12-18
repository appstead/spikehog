package panel

import (
	"strings"
	"testing"
	"time"
)

// mcpManageToken creates an access token named laptop that may change spikehog.
func (h *harness) mcpManageToken() string {
	h.t.Helper()

	_, secret, err := h.tokens.Create("laptop", ScopeManage, time.Now())
	if err != nil {
		h.t.Fatal(err)
	}

	return secret
}

func TestMCPReadTokenCannotChangeAnything(t *testing.T) {
	h := newHarness(t)
	_, secret := h.mcpToken()
	session := h.mcpClient(secret)

	res := callToolWith(t, session, "pause_protection", map[string]any{"minutes": 15}, nil)

	if !res.IsError || !strings.Contains(toolText(res), "may only read") {
		t.Fatalf("a read token paused protection: %v %q", res.IsError, toolText(res))
	}
	if h.blocky.paused() != "" {
		t.Fatalf("Blocky was paused for %q", h.blocky.paused())
	}
	if strings.Contains(h.logs.String(), "mcp write") {
		t.Fatalf("a refused write was logged as done:\n%s", h.logs.String())
	}
}

func TestMCPPauseAndResume(t *testing.T) {
	h := newHarness(t)
	session := h.mcpClient(h.mcpManageToken())

	var st protectionStatus
	if res := callToolWith(t, session, "pause_protection", map[string]any{"minutes": 15}, &st); res.IsError {
		t.Fatalf("pause_protection: %s", toolText(res))
	}

	if st.Enabled || h.blocky.paused() != "15m0s" {
		t.Fatalf("after pause: %+v, Blocky paused for %q", st, h.blocky.paused())
	}

	if res := callTool(t, session, "resume_protection", &st); res.IsError || !st.Enabled {
		t.Fatalf("resume_protection: %+v %s", st, toolText(res))
	}
}

func TestMCPWritesAreLoggedWithTheTokenName(t *testing.T) {
	h := newHarness(t)
	session := h.mcpClient(h.mcpManageToken())

	if res := callToolWith(t, session, "block_domain", map[string]any{"domain": "ads.example"}, nil); res.IsError {
		t.Fatalf("block_domain: %s", toolText(res))
	}

	logs := h.logs.String()
	if !strings.Contains(logs, `msg="mcp write" tool=block_domain token=laptop`) {
		t.Fatalf("no audit line:\n%s", logs)
	}
	// Ops' own line names the assistant's token as the actor
	if !strings.Contains(logs, "client=mcp:laptop") {
		t.Fatalf("the rule change does not name the token:\n%s", logs)
	}
}

func TestMCPAllowingAThreatNeedsConfirmation(t *testing.T) {
	h := newHarness(t)
	h.blocky.mu.Lock()
	h.blocky.blockedNames = map[string]string{"evil.example": "BLOCKED (threats: evil.example)"}
	h.blocky.mu.Unlock()

	session := h.mcpClient(h.mcpManageToken())

	res := callToolWith(t, session, "allow_domain", map[string]any{"domain": "evil.example"}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "confirm_threat") {
		t.Fatalf("a threat was allowed without confirmation: %v %q", res.IsError, toolText(res))
	}
	if rules := h.rulesNow(); len(rules) != 0 {
		t.Fatalf("a refused allow left rules: %+v", rules)
	}

	var rc ruleChange

	args := map[string]any{"domain": "evil.example", "confirm_threat": true}
	if res := callToolWith(t, session, "allow_domain", args, &rc); res.IsError {
		t.Fatalf("confirmed allow: %s", toolText(res))
	}

	if rc.Rule == nil || rc.Rule.Domain != "evil.example" || rc.Rule.Action != ActionAllow {
		t.Fatalf("confirmed allow: %+v", rc)
	}
}

func TestMCPAllowAnOrdinaryDomain(t *testing.T) {
	h := newHarness(t)
	session := h.mcpClient(h.mcpManageToken())

	var rc ruleChange
	if res := callToolWith(t, session, "allow_domain", map[string]any{"domain": "shop.example"}, &rc); res.IsError {
		t.Fatalf("allow_domain: %s", toolText(res))
	}

	if rc.Rule == nil || rc.Rule.Action != ActionAllow {
		t.Fatalf("allow_domain: %+v", rc)
	}
}

func TestMCPBlockAndRemoveRule(t *testing.T) {
	h := newHarness(t)
	session := h.mcpClient(h.mcpManageToken())

	if res := callToolWith(t, session, "block_domain", map[string]any{"domain": "ads.example"}, nil); res.IsError {
		t.Fatalf("block_domain: %s", toolText(res))
	}
	if rules := h.rulesNow(); len(rules) != 1 || rules[0].Action != ActionBlock {
		t.Fatalf("after block: %+v", rules)
	}

	args := map[string]any{"domain": "ads.example", "action": "block"}
	if res := callToolWith(t, session, "remove_rule", args, nil); res.IsError {
		t.Fatalf("remove_rule: %s", toolText(res))
	}
	if rules := h.rulesNow(); len(rules) != 0 {
		t.Fatalf("after remove: %+v", rules)
	}
}

func TestMCPUpdateDeviceKeepsWhatIsNotGiven(t *testing.T) {
	h := newHarness(t)
	now := time.Now()
	observe(t, h.ops.devices, Sighting{IP: phoneIP, First: now, Last: now})

	devs, _ := h.ops.devices.Snapshot()
	id := devs[0].ID

	if _, err := h.ops.devices.Update(id, changeTo(DeviceSettings{Name: "Phone", Kind: KindPhone})); err != nil {
		t.Fatal(err)
	}

	session := h.mcpClient(h.mcpManageToken())

	var up deviceUpdate
	if res := callToolWith(t, session, "update_device", map[string]any{"id": id, "profile": "kids"}, &up); res.IsError {
		t.Fatalf("update_device: %s", toolText(res))
	}

	if up.Name != "Phone" || up.Kind != KindPhone || up.Profile != ProfileKids {
		t.Fatalf("update_device: %+v", up)
	}
}

func TestMCPRefreshBlocklists(t *testing.T) {
	h := newHarness(t)
	session := h.mcpClient(h.mcpManageToken())

	if res := callTool(t, session, "refresh_blocklists", nil); res.IsError {
		t.Fatalf("refresh_blocklists: %s", toolText(res))
	}

	waitFor(t, func() bool {
		h.blocky.mu.Lock()
		defer h.blocky.mu.Unlock()

		return h.blocky.refreshes == 1
	})
}

func TestMCPChangeSettings(t *testing.T) {
	h := newHarness(t)
	h.withShippedConfig()
	session := h.mcpClient(h.mcpManageToken())

	var view settingsView
	if res := callToolWith(t, session, "change_settings", map[string]any{"blockType": "nxDomain"}, &view); res.IsError {
		t.Fatalf("change_settings: %s", toolText(res))
	}

	if view.BlockType != blockTypeNXDomain {
		t.Fatalf("change_settings: %+v", view)
	}
}

func TestMCPManageToolsExplainBadArguments(t *testing.T) {
	h := newHarness(t)
	h.withShippedConfig()
	session := h.mcpClient(h.mcpManageToken())

	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"pause_protection", map[string]any{"minutes": 0}, ErrBadDuration.Error()},
		{"block_domain", map[string]any{"domain": "co.uk"}, ErrTooBroad.Error()},
		{"remove_rule", map[string]any{"domain": "ads.example", "action": "nope"}, "action must be allow or block"},
		{"remove_rule", map[string]any{"domain": "ads.example", "action": "block"}, ErrRuleNotFound.Error()},
		{"update_device", map[string]any{"id": "nope"}, ErrDeviceNotFound.Error()},
		{"change_settings", map[string]any{"blockType": "nope"}, "blockType must be zeroIp or nxDomain"},
	}

	for _, c := range cases {
		res := callToolWith(t, session, c.tool, c.args, nil)
		if !res.IsError || !strings.Contains(toolText(res), c.want) {
			t.Errorf("%s %v: %v %q, want %q", c.tool, c.args, res.IsError, toolText(res), c.want)
		}
	}
}

// waitFor waits up to 5 seconds for done.
func waitFor(t *testing.T, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// rulesNow is the panel's rules as the API lists them.
func (h *harness) rulesNow() []Rule {
	h.t.Helper()

	list, err := h.ops.ListRules()
	if err != nil {
		h.t.Fatal(err)
	}

	return list.Rules
}
