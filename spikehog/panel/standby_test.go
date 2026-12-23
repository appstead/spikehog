package panel

import (
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/miekg/dns"
)

// pair is a primary on HTTPS and a standby, both logged in, with a sync token made on the primary.
type pair struct {
	primary, standby *harness
	certs            *PanelTLS
	address, token   string
}

func newPair(t *testing.T) *pair {
	t.Helper()

	primary, _, certs := withHTTPS(t, loggedIn(t))

	_, token, err := primary.tokens.Create("standby", ScopeSync, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	standby := loggedIn(t)
	standby.withShippedConfig()

	return &pair{primary: primary, standby: standby, certs: certs, address: primary.srv.Listener.Addr().String(), token: token}
}

func (p *pair) connect() (result, map[string]any) {
	p.standby.t.Helper()

	return p.standby.do(http.MethodPost, "/api/standby",
		`{"address":"`+p.address+`","token":"`+p.token+`","fingerprint":"`+p.certs.Fingerprint()+`"}`)
}

func (p *pair) syncNow() (result, map[string]any) {
	p.standby.t.Helper()

	return p.standby.do(http.MethodPost, "/api/standby/sync", `{}`)
}

func storedRules(h *harness) []string {
	stored := h.ops.rules.Stored()
	out := make([]string, 0, len(stored))

	for _, r := range stored {
		out = append(out, string(r.Action)+" "+r.Domain)
	}

	slices.Sort(out)

	return out
}

// answerDNS stands in for a standby's DNS server and returns the port it answers on.
func answerDNS(t *testing.T) string {
	t.Helper()

	conn, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	srv := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(q)
		_ = w.WriteMsg(m)
	})}

	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })

	_, port, _ := net.SplitHostPort(conn.LocalAddr().String())

	return port
}

func TestAStandbyCopiesTheRulesDevicesAndSettingsOfItsPrimary(t *testing.T) {
	p := newPair(t)

	res, _ := p.primary.do(http.MethodPost, "/api/rules", `{"domain":"ads.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)

	kids := ProfileKids
	observe(t, p.primary.ops.devices, seen("192.168.0.10", macA, 0))
	id := idAt(t, p.primary.ops.devices, "192.168.0.10")

	_, err := p.primary.ops.devices.Update(id, DeviceChange{
		Profile: &kids, Schedule: bedtimeSchedule(), Override: &OverrideChange{Mode: "blocked", Minutes: 30},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := p.primary.ops.devices.SetQuarantine(QuarantineFilter); err != nil {
		t.Fatal(err)
	}

	res, body := p.connect()
	expectStatus(t, res, http.StatusOK)

	if body["fingerprint"] != p.certs.Fingerprint() {
		t.Errorf("pinned %v, want the primary's CA %s", body["fingerprint"], p.certs.Fingerprint())
	}

	if got := storedRules(p.standby); !slices.Equal(got, []string{"block ads.example"}) {
		t.Errorf("standby rules: %v", got)
	}

	dev := only(t, p.standby.ops.devices)
	if dev.Profile != ProfileKids || dev.Schedule == nil || dev.Override == nil || dev.Override.Mode != "blocked" {
		t.Errorf("standby device: %+v", dev)
	}

	if q := p.standby.ops.devices.Quarantine(); q != QuarantineFilter {
		t.Errorf("standby quarantine: %q", q)
	}
}

func TestARuleAddedOnThePrimaryReachesTheStandbyAtTheNextSync(t *testing.T) {
	p := newPair(t)

	res, _ := p.connect()
	expectStatus(t, res, http.StatusOK)

	res, _ = p.primary.do(http.MethodPost, "/api/rules", `{"domain":"tracker.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)

	res, _ = p.syncNow()
	expectStatus(t, res, http.StatusNoContent)

	if got := storedRules(p.standby); !slices.Equal(got, []string{"block tracker.example"}) {
		t.Errorf("standby rules: %v", got)
	}

	_, body := p.standby.do(http.MethodGet, "/api/standby", "")
	primary, _ := body["primary"].(map[string]any)
	if primary["address"] != p.address || primary["lastSync"] == nil || primary["error"] != nil {
		t.Errorf("standby view: %v", body)
	}
}

func TestAStandbyLosesWhatItsPrimaryDoesNotHave(t *testing.T) {
	p := newPair(t)

	res, _ := p.standby.do(http.MethodPost, "/api/rules", `{"domain":"only-here.example","action":"allow"}`)
	expectStatus(t, res, http.StatusCreated)

	observe(t, p.standby.ops.devices, seen("192.168.0.20", macB, 0))
	name := "Телевізор"
	if _, err := p.standby.ops.devices.Update(idAt(t, p.standby.ops.devices, "192.168.0.20"), DeviceChange{Name: &name}); err != nil {
		t.Fatal(err)
	}

	res, _ = p.connect()
	expectStatus(t, res, http.StatusOK)

	if got := storedRules(p.standby); len(got) != 0 {
		t.Errorf("a rule the primary does not have stayed: %v", got)
	}

	if dev := only(t, p.standby.ops.devices); dev.Name != "" {
		t.Errorf("a name the primary does not have stayed: %+v", dev)
	}
}

func TestAStandbyRefusesChangesItsPrimaryMakes(t *testing.T) {
	p := newPair(t)

	res, _ := p.connect()
	expectStatus(t, res, http.StatusOK)

	for _, write := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/rules", `{"domain":"x.example","action":"block"}`},
		{http.MethodPut, "/api/settings", `{"rebinding":true}`},
		{http.MethodPut, "/api/devices/quarantine", `{"mode":"block"}`},
		{http.MethodPost, "/api/backup", `{}`},
	} {
		res, body := p.standby.do(write.method, write.path, write.body)
		if res.status != http.StatusConflict || body["error"] != codeStandbyManaged {
			t.Errorf("%s %s: %d %v", write.method, write.path, res.status, body)
		}
	}

	res, _ = p.standby.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusOK)

	res, _ = p.standby.do(http.MethodDelete, "/api/standby", `{}`)
	expectStatus(t, res, http.StatusNoContent)

	res, _ = p.standby.do(http.MethodPost, "/api/rules", `{"domain":"x.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := p.standby.do(http.MethodDelete, "/api/standby", `{}`)
	if res.status != http.StatusConflict || body["error"] != "not_standby" {
		t.Errorf("unpairing twice: %d %v", res.status, body)
	}
}

func TestAStandbysAssistantCannotChangeWhatItCopies(t *testing.T) {
	p := newPair(t)

	res, _ := p.connect()
	expectStatus(t, res, http.StatusOK)

	_, secret, err := p.standby.tokens.Create("assistant", ScopeManage, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	got := callToolWith(t, p.standby.mcpClient(secret), "block_domain", map[string]any{"domain": "x.example"}, nil)
	if !got.IsError || len(p.standby.ops.rules.Stored()) != 0 {
		t.Errorf("block_domain on a standby: %+v", got)
	}
}

func TestPairingNeedsASyncTokenTheyKnow(t *testing.T) {
	p := newPair(t)

	_, readToken, err := p.primary.tokens.Create("reader", ScopeRead, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	for token, code := range map[string]string{
		TokenPrefix + "wrong": codePrimaryBadToken,
		readToken:             codePrimaryWrongScope,
	} {
		wrong := *p
		wrong.token = token

		res, body := wrong.connect()
		if res.status != http.StatusBadGateway || body["error"] != code {
			t.Errorf("%s: %d %v", code, res.status, body)
		}
	}

	if p.standby.ops.standby.paired() != "" {
		t.Error("a failed pairing was saved")
	}

	res, body := p.standby.do(http.MethodPost, "/api/standby", `{"address":"`+p.address+`","token":"not-a-token"}`)
	if res.status != http.StatusUnprocessableEntity || body["error"] != "bad_token" {
		t.Errorf("not a token: %d %v", res.status, body)
	}
}

func TestASyncTokenOpensNothingButTheSyncDocument(t *testing.T) {
	p := newPair(t)

	bearer := http.Header{"Authorization": {"Bearer " + p.token}}
	anonymous := *p.primary
	anonymous.client = &http.Client{Transport: p.primary.client.Transport} // no session cookie

	res := anonymous.request(http.MethodGet, "/api/rules", "", "", bearer)
	expectStatus(t, res, http.StatusUnauthorized)

	res = anonymous.request(http.MethodPost, mcpPath, "application/json", `{}`, bearer)
	expectStatus(t, res, http.StatusUnauthorized)
}

func TestNodesOfDifferentBackupVersionsDoNotSync(t *testing.T) {
	p := newPair(t)

	res := p.primary.request(http.MethodGet, "/api/sync?format=1", "", "", http.Header{
		"Authorization": {"Bearer " + p.token}, syncNameHeader: {"old-box"},
	})
	if res.status != http.StatusConflict || !strings.Contains(string(res.raw), codeSyncVersion) {
		t.Fatalf("an older standby: %d %s", res.status, res.raw)
	}

	_, body := p.primary.do(http.MethodGet, "/api/standby", "")
	standbys, _ := body["standbys"].([]any)
	if len(standbys) != 1 || standbys[0].(map[string]any)["versionMismatch"] != true {
		t.Errorf("the primary does not say it: %v", body)
	}
}

func TestThePrimaryShowsItsStandbyAndWhetherItAnswersDNS(t *testing.T) {
	p := newPair(t)
	p.primary.ops.standbys.dnsPort = answerDNS(t)

	res, _ := p.connect()
	expectStatus(t, res, http.StatusOK)

	_, body := p.primary.do(http.MethodGet, "/api/standby", "")
	standbys, _ := body["standbys"].([]any)
	if len(standbys) != 1 {
		t.Fatalf("standbys: %v", body)
	}

	st, _ := standbys[0].(map[string]any)
	if st["address"] != "127.0.0.1" || st["dns"] != true || st["lastSync"] == nil || st["release"] != version {
		t.Errorf("standby: %v", st)
	}

	if body["primary"] != nil {
		t.Errorf("the primary calls itself a standby: %v", body)
	}
}

func TestAStandbyRefusesAPrimaryWhoseCertificateAuthorityChanged(t *testing.T) {
	p := newPair(t)

	res, _ := p.connect()
	expectStatus(t, res, http.StatusOK)

	l := p.standby.ops.standby
	cfg, _ := l.snapshot()
	cfg.Fingerprint = strings.Repeat("AB:", 31) + "AB"
	if err := l.save(cfg); err != nil {
		t.Fatal(err)
	}

	res, body := p.syncNow()
	if res.status != http.StatusBadGateway || body["error"] != codePrimaryChanged {
		t.Errorf("sync with another CA: %d %v", res.status, body)
	}
}

func TestASpikehogCannotBeItsOwnStandby(t *testing.T) {
	p := newPair(t)

	res, body := p.primary.do(http.MethodPost, "/api/standby/fingerprint", `{"address":"`+p.address+`"}`)
	if res.status != http.StatusBadGateway || body["error"] != codeStandbySelf {
		t.Errorf("its own fingerprint: %d %v", res.status, body)
	}

	self := *p
	self.standby = p.primary

	res, body = self.connect()
	if res.status != http.StatusBadGateway || body["error"] != codeStandbySelf {
		t.Errorf("pairing with itself: %d %v", res.status, body)
	}
}

func TestThePrimaryAddressIsInThisNetwork(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.5":               "192.168.1.5:8443",
		"https://192.168.1.5:9443/": "192.168.1.5:9443",
		"spikehog.lan":              "spikehog.lan:8443",
		"Spikehog:8443":             "spikehog:8443",
		"[fd00::1]:8443":            "[fd00::1]:8443",
		"8.8.8.8":                   "",
		"example.com":               "",
		"192.168.1.5/api":           "",
		"user@192.168.1.5":          "",
		"192.168.1.5:0":             "",
	} {
		got, err := primaryAddress(in, nil)
		if want == "" && err == nil {
			t.Errorf("%q: accepted as %q", in, got)
		}

		if want != "" && got != want {
			t.Errorf("%q: got %q (%v), want %q", in, got, err, want)
		}
	}
}

func TestTheSyncHashIgnoresWhenDevicesWereSeen(t *testing.T) {
	b := backupFile{Format: backupFormat, Version: backupVersion, Devices: []BackupDevice{
		{MAC: macA, Name: "a", Addresses: map[string]time.Time{"192.168.0.10": t0}, LastSeen: t0},
	}}

	later := b
	later.CreatedAt = t0.Add(time.Hour)
	later.Devices = []BackupDevice{
		{MAC: macA, Name: "a", Addresses: map[string]time.Time{"192.168.0.10": t0.Add(time.Hour)}, LastSeen: t0.Add(time.Hour)},
	}

	renamed := b
	renamed.Devices = []BackupDevice{{MAC: macA, Name: "b", Addresses: b.Devices[0].Addresses}}

	h1, _ := b.hash()
	h2, _ := later.hash()
	h3, _ := renamed.hash()

	if h1 != h2 || h1 == h3 {
		t.Errorf("hashes: %s %s %s", h1, h2, h3)
	}

	if !b.Devices[0].LastSeen.Equal(t0) {
		t.Error("hashing changed the backup")
	}
}

func TestAPrimaryOfAnOlderReleaseAsksToUpdateBoth(t *testing.T) {
	// a release before standbys has no /api/sync and answers 404
	err := syncStatusError(http.StatusNotFound)
	if se, ok := errors.AsType[*SyncError](err); !ok || se.Code != codeSyncVersion {
		t.Errorf("404: %v", err)
	}
}

func TestThePrimarysFingerprintIsReadWithoutSendingTheToken(t *testing.T) {
	p := newPair(t)

	var authorized atomic.Bool

	next := p.primary.srv.Config.Handler
	p.primary.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authorized.Store(true)
		}

		next.ServeHTTP(w, r)
	})

	res, body := p.standby.do(http.MethodPost, "/api/standby/fingerprint", `{"address":"`+p.address+`"}`)
	expectStatus(t, res, http.StatusOK)

	if body["fingerprint"] != p.certs.Fingerprint() {
		t.Errorf("fingerprint %v, want %s", body["fingerprint"], p.certs.Fingerprint())
	}

	// another machine's fingerprint, or none: no token goes out, nothing is restored
	for fp, code := range map[string]string{strings.Repeat("AB:", 31) + "AB": codePrimaryChanged, "": "bad_fingerprint"} {
		_, body := p.standby.do(http.MethodPost, "/api/standby",
			`{"address":"`+p.address+`","token":"`+p.token+`","fingerprint":"`+fp+`"}`)
		if body["error"] != code {
			t.Errorf("fingerprint %q: %v, want %s", fp, body, code)
		}
	}

	if authorized.Load() || p.standby.ops.standby.paired() != "" {
		t.Errorf("the token was sent: %v; paired: %q", authorized.Load(), p.standby.ops.standby.paired())
	}
}

func TestAStandbyKnowsTheDevicesThePrimaryLetIn(t *testing.T) {
	p := newPair(t)
	primary, standby := p.primary.ops.devices, p.standby.ops.devices

	// a device known before quarantine, one approved in it, one still waiting, and one paused; none has a name
	observe(t, primary, seen("192.168.0.10", macA, 0), seen("192.168.0.20", "", 0))
	if err := primary.SetQuarantine(QuarantineBlock); err != nil {
		t.Fatal(err)
	}

	const macC, macD = "aa:bb:cc:dd:ee:0c", "aa:bb:cc:dd:ee:0d"

	observe(t, primary, seen("192.168.0.30", macB, 0), seen("192.168.0.40", macC, 0), seen("192.168.0.50", macD, 0))
	if _, err := primary.Update(idAt(t, primary, "192.168.0.30"), DeviceChange{Approve: true}); err != nil {
		t.Fatal(err)
	}

	pause := DeviceChange{Approve: true, Override: &OverrideChange{Mode: rulefile.ModeBlocked, Minutes: 60}}
	if _, err := primary.Update(idAt(t, primary, "192.168.0.50"), pause); err != nil {
		t.Fatal(err)
	}

	// the standby has seen some of them itself, one without its MAC address
	observe(t, standby, seen("192.168.0.10", "", time.Minute), seen("192.168.0.40", macC, time.Minute))

	res, _ := p.connect()
	expectStatus(t, res, http.StatusOK)

	want, got := resolverView(primary), resolverView(standby)
	for _, c := range []struct{ mac, ip, profile string }{
		{macA, "192.168.0.10", ""}, {"", "192.168.0.10", ""}, {"", "192.168.0.20", ""}, {macB, "192.168.0.30", ""},
		{macC, "192.168.0.40", rulefile.ProfileQuarantine},
	} {
		if w, g := want.Client(c.mac, c.ip).Profile, got.Client(c.mac, c.ip).Profile; w != c.profile || g != c.profile {
			t.Errorf("%s %s: primary %q, standby %q, want %q", c.mac, c.ip, w, g, c.profile)
		}
	}

	if !got.Client(macD, "192.168.0.50").Paused(time.Now()) {
		t.Error("the paused device has internet through the standby")
	}

	// nothing changed: the document must not either, or the standby would restore it every minute
	first, err := p.primary.ops.syncDocument(time.Now())
	if err != nil {
		t.Fatal(err)
	}

	for range 10 {
		if again, _ := p.primary.ops.syncDocument(time.Now()); again.Hash != first.Hash {
			t.Fatal("the same devices give another hash")
		}
	}
}

func TestARestoreOnANewInstallKeepsTheApprovals(t *testing.T) {
	from, _ := testDevices(t)
	observe(t, from, seen("192.168.0.10", macA, 0))
	if err := from.SetQuarantine(QuarantineBlock); err != nil {
		t.Fatal(err)
	}

	to, _ := testDevices(t)
	mode := from.Quarantine()

	if _, err := to.Import(from.ForBackup(), importOptions{quarantine: &mode}); err != nil {
		t.Fatal(err)
	}

	observe(t, to, seen("192.168.0.11", macA, time.Minute), seen("192.168.0.30", macB, time.Minute))

	p := resolverView(to)
	if a, b := p.Client(macA, "").Profile, p.Client(macB, "").Profile; a != "" || b != rulefile.ProfileQuarantine {
		t.Fatalf("approved device %q, unknown device %q", a, b)
	}
}
