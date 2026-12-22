package panel

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/spikehog/blockyconf"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

func (h *harness) settingsPaths() blockyconf.Paths {
	return blockyconf.Paths{ConfigDir: h.cfg.ConfigDir, DataDir: h.cfg.DataDir}
}

// withShippedConfig puts spikehog's own config.yml where the panel reads it.
func (h *harness) withShippedConfig() {
	h.t.Helper()

	if err := os.WriteFile(filepath.Join(h.cfg.ConfigDir, "config.yml"), shippedConfig(h.t), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// blockyRestarts does what spikehog-dns does when it starts Blocky.
func (h *harness) blockyRestarts() {
	blockyconf.Prepare(h.settingsPaths(), slog.New(slog.DiscardHandler))
}

func loggedIn(t *testing.T) *harness {
	t.Helper()

	h := newHarness(t)

	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	return h
}

func TestSettingsNeedSession(t *testing.T) {
	h := newHarness(t)

	for _, req := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/settings", ""},
		{http.MethodPut, "/api/settings", `{"blockType":"nxDomain"}`},
		{http.MethodGet, "/api/system", ""},
		{http.MethodGet, "/api/check", ""},
		{http.MethodGet, "/api/check/browser?token=0123456789abcdef", ""},
		{http.MethodGet, "/api/check/site?domain=example.org", ""},
	} {
		res, _ := h.do(req.method, req.path, req.body)
		expectStatus(t, res, http.StatusUnauthorized)
	}
}

func TestSettingsShowConfigYML(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	res, body := h.do(http.MethodGet, "/api/settings", "")
	expectStatus(t, res, http.StatusOK)

	want := map[string]any{
		"provider": ProviderSecure, "blockType": "zeroIp", "refreshPeriodSec": float64(6 * 3600),
		"rebinding": true, "prefetching": true, "logRetentionDays": float64(7), "apply": ApplyUnsupported,
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("%s = %v, want %v", k, body[k], v)
		}
	}

	h.blockyRestarts()

	if _, body = h.do(http.MethodGet, "/api/settings", ""); body["apply"] != ApplyApplied {
		t.Errorf("apply after Blocky started = %v, want applied", body["apply"])
	}
}

func TestSettingsChangeIsSavedAndApplied(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	h.blockyRestarts()

	res, body := h.do(http.MethodPut, "/api/settings",
		`{"provider":"google","blockType":"nxDomain","refreshPeriodSec":86400,"rebinding":false,"logRetentionDays":30}`)
	expectStatus(t, res, http.StatusOK)

	servers, _ := body["servers"].([]any)
	if body["provider"] != ProviderGoogle || len(servers) != 1 || servers[0] != "https://dns.google/dns-query" ||
		body["blockType"] != "nxDomain" || body["refreshPeriodSec"] != float64(86400) ||
		body["rebinding"] != false || body["prefetching"] != true || body["logRetentionDays"] != float64(30) {
		t.Errorf("after the change: %v", body)
	}
	if body["apply"] != ApplyPending {
		t.Errorf("apply = %v, want pending until Blocky restarts", body["apply"])
	}

	// Blocky started with the settings but does not answer yet
	h.blockyRestarts()
	h.blocky.mu.Lock()
	h.blocky.restarting = true
	h.blocky.mu.Unlock()

	if _, body = h.do(http.MethodGet, "/api/settings", ""); body["apply"] != ApplyPending {
		t.Errorf("apply while Blocky starts = %v, want pending", body["apply"])
	}

	h.blocky.mu.Lock()
	h.blocky.restarting = false
	h.blocky.mu.Unlock()

	if _, body = h.do(http.MethodGet, "/api/settings", ""); body["apply"] != ApplyApplied {
		t.Errorf("apply = %v, want applied", body["apply"])
	}

	// a later change keeps the earlier ones
	res, body = h.do(http.MethodPut, "/api/settings", `{"prefetching":false}`)
	expectStatus(t, res, http.StatusOK)
	if body["provider"] != ProviderGoogle || body["blockType"] != "nxDomain" || body["prefetching"] != false {
		t.Errorf("after a second change: %v", body)
	}

	// the lists screen follows the panel's refresh period
	if _, lists := h.do(http.MethodGet, "/api/lists", ""); lists["refreshPeriodSec"] != float64(86400) {
		t.Errorf("lists refreshPeriodSec = %v, want 86400", lists["refreshPeriodSec"])
	}
}

func TestSettingsCustomServers(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	h.ops.settings.probe = func(context.Context, *config.Config) error { return nil } // tests have no internet

	res, body := h.do(http.MethodPut, "/api/settings",
		`{"provider":"custom","servers":[" 1.1.1.1 ","tcp-tls:dns.example.org:853"]}`)
	expectStatus(t, res, http.StatusOK)

	servers, _ := body["servers"].([]any)
	if body["provider"] != ProviderCustom || len(servers) != 2 || servers[0] != "tcp+udp:1.1.1.1" ||
		servers[1] != "tcp-tls:dns.example.org" {
		t.Errorf("custom servers: %v", body)
	}

	// a preset's servers typed by hand are that preset
	res, body = h.do(http.MethodPut, "/api/settings", `{"provider":"custom","servers":["https://dns.google/dns-query"]}`)
	expectStatus(t, res, http.StatusOK)
	if body["provider"] != ProviderGoogle {
		t.Errorf("provider = %v, want google", body["provider"])
	}
}

func TestSettingsRejectBadChanges(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	for _, c := range []struct{ body, code string }{
		{`{"provider":"opendns"}`, "bad_settings"},
		{`{"provider":"google","servers":["1.1.1.1"]}`, "bad_settings"},
		{`{"servers":["1.1.1.1"]}`, "bad_settings"},
		{`{"provider":"custom"}`, "bad_upstream"},
		{`{"provider":"custom","servers":["1.1.1.1","1.0.0.1","8.8.8.8","8.8.4.4","9.9.9.9"]}`, "bad_upstream"},
		{`{"provider":"custom","servers":["https://"]}`, "bad_upstream"},
		{`{"provider":"custom","servers":[""]}`, "bad_upstream"},
		{`{"blockType":"1.2.3.4"}`, "bad_settings"},
		{`{"refreshPeriodSec":60}`, "bad_settings"},
		{`{"refreshPeriodSec":2592000}`, "bad_settings"},
		{`{"logRetentionDays":0}`, "bad_settings"},
		{`{"logRetentionDays":366}`, "bad_settings"},
	} {
		res, body := h.do(http.MethodPut, "/api/settings", c.body)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != c.code {
			t.Errorf("%s: error %v, want %s", c.body, body["error"], c.code)
		}
	}

	res, _ := h.do(http.MethodPut, "/api/settings", `{"upstreams":["1.1.1.1"]}`)
	expectStatus(t, res, http.StatusBadRequest)

	if _, err := os.Stat(h.settingsPaths().Settings()); !os.IsNotExist(err) {
		t.Errorf("a rejected change wrote settings.yml: %v", err)
	}
}

func TestSettingsRejectedByBlocky(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	res, _ := h.do(http.MethodPut, "/api/settings", `{"blockType":"nxDomain"}`)
	expectStatus(t, res, http.StatusOK)

	settings, err := blockyconf.ReadSettings(h.settingsPaths())
	if err != nil {
		t.Fatal(err)
	}
	if err := blockyconf.Reject(h.settingsPaths(), blockyconf.Hash(settings), "exit status 1"); err != nil {
		t.Fatal(err)
	}

	if _, body := h.do(http.MethodGet, "/api/settings", ""); body["apply"] != ApplyRejected {
		t.Errorf("apply = %v, want rejected", body["apply"])
	}
}

func TestSettingsEditedIntoSomethingInvalid(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	p := h.settingsPaths()
	if err := os.MkdirAll(filepath.Dir(p.Settings()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Settings(), []byte("blocking:\n  blockType: nxDomain\nqueryLog:\n  type: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.blockyRestarts()
	settings, _ := blockyconf.ReadSettings(p)
	if err := blockyconf.Reject(p, blockyconf.Hash(settings), "exit status 1"); err != nil {
		t.Fatal(err)
	}

	// the screen still opens, with what Blocky runs on: config.yml
	res, body := h.do(http.MethodGet, "/api/settings", "")
	expectStatus(t, res, http.StatusOK)
	if body["blockType"] != "zeroIp" || body["apply"] != ApplyRejected {
		t.Errorf("view of invalid settings: %v", body)
	}

	// and a change replaces the broken file instead of keeping its keys
	res, body = h.do(http.MethodPut, "/api/settings", `{"prefetching":false}`)
	expectStatus(t, res, http.StatusOK)
	if body["blockType"] != "zeroIp" || body["prefetching"] != false || body["apply"] != ApplyPending {
		t.Errorf("after a change: %v", body)
	}
}

func TestSettingsWithoutConfigYML(t *testing.T) {
	h := loggedIn(t)

	res, body := h.do(http.MethodGet, "/api/settings", "")
	expectStatus(t, res, http.StatusInternalServerError)
	if body["error"] != "config_unreadable" {
		t.Errorf("error = %v", body["error"])
	}
}

func TestDNSAddress(t *testing.T) {
	outbound := func(_ context.Context) (netip.Addr, bool) { return netip.MustParseAddr("192.168.0.42"), true }

	for _, c := range []struct {
		name  string
		local net.Addr
		want  string
	}{
		{"reached over the LAN", &net.TCPAddr{IP: net.ParseIP("192.168.1.5"), Port: 8080}, "192.168.1.5"},
		{"IPv4 in IPv6", &net.TCPAddr{IP: net.ParseIP("::ffff:10.0.0.2"), Port: 8080}, "10.0.0.2"},
		{"opened on the machine", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080}, "192.168.0.42"},
		{"reached over IPv6", &net.TCPAddr{IP: net.ParseIP("fe80::1"), Port: 8080}, "192.168.0.42"},
		{"unknown", nil, "192.168.0.42"},
	} {
		got, ok := dnsAddress(t.Context(), c.local, outbound)
		if !ok || got.String() != c.want {
			t.Errorf("%s: got %v (%v), want %s", c.name, got, ok, c.want)
		}
	}
}

func TestSystemEndpoint(t *testing.T) {
	h := loggedIn(t)

	res, body := h.do(http.MethodGet, "/api/system", "")
	expectStatus(t, res, http.StatusOK)
	if body["version"] != "dev" {
		t.Errorf("version = %v", body["version"])
	}
}

// answeringDNS is a DNS server that answers every question with NXDOMAIN.
func answeringDNS(t *testing.T) string {
	t.Helper()

	var lc net.ListenConfig

	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		m := new(dns.Msg)
		m.SetRcode(q, dns.RcodeNameError)
		_ = w.WriteMsg(m)
	})}

	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })

	return pc.LocalAddr().String()
}

func TestCheckEndpoint(t *testing.T) {
	addr := answeringDNS(t)
	h := newHarnessWith(t, func(c *Config) { c.DNSAddr = addr })

	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodGet, "/api/check", "")
	expectStatus(t, res, http.StatusOK)

	dnsPart, _ := body["dns"].(map[string]any)
	lists, _ := body["lists"].(map[string]any)
	device, _ := body["thisDevice"].(map[string]any)

	if dnsPart["ok"] != true || dnsPart["ms"].(float64) < 1 {
		t.Errorf("dns = %v, want answered", dnsPart)
	}
	if lists["ok"] != false || device["ip"] != "127.0.0.1" || device["seen"] != false {
		t.Errorf("before lists and queries: lists %v, device %v", lists, device)
	}

	h.blocky.mu.Lock()
	h.blocky.stats = true
	h.blocky.mu.Unlock()

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{ago: time.Minute, zone: time.UTC, client: "127.0.0.1", domain: "example.com", respType: "RESOLVED"},
	})

	_, body = h.do(http.MethodGet, "/api/check", "")
	lists, _ = body["lists"].(map[string]any)
	device, _ = body["thisDevice"].(map[string]any)

	if lists["ok"] != true || lists["entries"] != float64(236632) {
		t.Errorf("lists = %v", lists)
	}
	if device["seen"] != true {
		t.Errorf("device = %v, want seen", device)
	}
}

func TestCheckWithoutDNS(t *testing.T) {
	h := loggedIn(t)

	_, body := h.do(http.MethodGet, "/api/check", "")
	if d, _ := body["dns"].(map[string]any); d["ok"] != false {
		t.Errorf("dns = %v, want not answering", d)
	}
}

// silentDNS is a UDP socket that takes queries and never answers, like a mistyped server address.
func silentDNS(t *testing.T) string {
	t.Helper()

	var lc net.ListenConfig

	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })

	return pc.LocalAddr().String()
}

func TestSettingsRefuseCustomServersThatNeverAnswer(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	h.ops.settings.probe = probeUpstreams(100 * time.Millisecond)

	silent := silentDNS(t)

	res, body := h.do(http.MethodPut, "/api/settings", `{"provider":"custom","servers":["`+silent+`"]}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != codeBadUpstream {
		t.Fatalf("error = %v, want bad_upstream", body["error"])
	}

	if _, err := os.Stat(h.settingsPaths().Settings()); !os.IsNotExist(err) {
		t.Fatalf("servers that never answer were saved: %v", err)
	}

	// one server that answers is enough
	res, body = h.do(http.MethodPut, "/api/settings",
		`{"provider":"custom","servers":["`+silent+`","`+answeringDNS(t)+`"]}`)
	expectStatus(t, res, http.StatusOK)
	if servers, _ := body["servers"].([]any); len(servers) != 2 {
		t.Fatalf("servers = %v", body["servers"])
	}
}

func TestMCPChangeSettingsRefusesServersThatNeverAnswer(t *testing.T) {
	h := newHarness(t)
	h.withShippedConfig()
	h.ops.settings.probe = probeUpstreams(100 * time.Millisecond)
	session := h.mcpClient(h.mcpManageToken())

	res := callToolWith(t, session, "change_settings",
		map[string]any{"provider": "custom", "servers": []string{silentDNS(t)}}, nil)
	if !res.IsError || !strings.Contains(toolText(res), "none of the DNS servers answers") {
		t.Fatalf("change_settings: %v %q", res.IsError, toolText(res))
	}
}

func TestSettingsPresetsAreNotProbed(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	h.ops.settings.probe = func(context.Context, *config.Config) error { return errNoUpstreamAnswers }

	res, _ := h.do(http.MethodPut, "/api/settings", `{"provider":"google"}`)
	expectStatus(t, res, http.StatusOK)
}

func TestSettingsReadsDoNotWriteToDisk(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	check := h.settingsPaths().CheckDir()

	res, _ := h.do(http.MethodGet, "/api/settings", "")
	expectStatus(t, res, http.StatusOK)

	if err := os.RemoveAll(check); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		res, body := h.do(http.MethodGet, "/api/settings", "")
		expectStatus(t, res, http.StatusOK)
		if body["blockType"] != blockTypeZeroIP {
			t.Fatalf("blockType = %v", body["blockType"])
		}
	}

	if _, err := os.Stat(check); !os.IsNotExist(err) {
		t.Fatalf("a read with unchanged files ran Blocky's loader in a scratch directory: %v", err)
	}

	// a file edited by hand is seen at once
	p := h.settingsPaths()
	if err := os.MkdirAll(filepath.Dir(p.Settings()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Settings(), []byte("blocking:\n  blockType: nxDomain\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, body := h.do(http.MethodGet, "/api/settings", ""); body["blockType"] != blockTypeNXDomain {
		t.Fatalf("after settings.yml changed: blockType = %v", body["blockType"])
	}
}

func TestBlockBypassAddsTheDoHGroupForEveryoneAndTakesItOut(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	_, body := h.do(http.MethodGet, "/api/settings", "")
	if body["bypassAvailable"] != true || body["blockBypass"] != false {
		t.Fatalf("shipped config: available %v, on %v; want available and off", body["bypassAvailable"], body["blockBypass"])
	}

	res, body := h.do(http.MethodPut, "/api/settings", `{"blockBypass":true}`)
	expectStatus(t, res, http.StatusOK)
	if body["blockBypass"] != true {
		t.Fatalf("after switching on: %v", body["blockBypass"])
	}

	saved, _ := blockyconf.ReadSettings(h.settingsPaths())
	st, err := blockyconf.ParseSettings(saved)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.DefaultGroups, []string{"ads", "threats", "mine", "doh"}) {
		t.Errorf("default groups = %v, want config.yml's plus doh", st.DefaultGroups)
	}

	res, body = h.do(http.MethodPut, "/api/settings", `{"blockBypass":false}`)
	expectStatus(t, res, http.StatusOK)
	if body["blockBypass"] != false {
		t.Errorf("after switching off: %v", body["blockBypass"])
	}
}

func TestBlockBypassIsRefusedWithAConfigWithoutTheDoHGroup(t *testing.T) {
	h := loggedIn(t)

	old := strings.ReplaceAll(string(shippedConfig(t)), "\n      - doh\n", "\n")
	old = strings.Replace(old, "    doh:\n", "    unused:\n", 1)
	if err := os.WriteFile(filepath.Join(h.cfg.ConfigDir, "config.yml"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, body := h.do(http.MethodGet, "/api/settings", ""); body["bypassAvailable"] != false {
		t.Fatalf("bypassAvailable = %v, want false", body["bypassAvailable"])
	}

	res, body := h.do(http.MethodPut, "/api/settings", `{"blockBypass":true}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != codeBadSettings {
		t.Errorf("error = %v", body["error"])
	}
}

func TestBrowserCheckFindsTheProbeOfThisToken(t *testing.T) {
	h := loggedIn(t)

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{ago: time.Second, zone: time.UTC, client: "127.0.0.1", domain: "0123456789abcdef." + rulefile.BrowserCheckDomain,
			respType: "SPECIAL"},
		// the helper waits for rows the journal shows, and the probe is not one
		{ago: time.Second, zone: time.UTC, client: "127.0.0.1", domain: "example.com", respType: "RESOLVED"},
	})

	for token, want := range map[string]bool{"0123456789abcdef": true, "fedcba9876543210": false} {
		res, body := h.do(http.MethodGet, "/api/check/browser?token="+token, "")
		expectStatus(t, res, http.StatusOK)
		if body["seen"] != want {
			t.Errorf("token %s: seen = %v, want %v", token, body["seen"], want)
		}
	}
}

func TestBrowserCheckTakesOnlyAHexToken(t *testing.T) {
	h := loggedIn(t)

	for _, token := range []string{"", "short", "0123456789ABCDEF", "0123456789abcdef%25", "0123456789abcdef.evil"} {
		res, body := h.do(http.MethodGet, "/api/check/browser?token="+token, "")
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != "bad_token" {
			t.Errorf("token %q: error = %v", token, body["error"])
		}
	}
}
