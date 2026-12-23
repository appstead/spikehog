package panel

import (
	"context"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

// testDHCPSettings is the network the fake default route describes, with DHCP on.
const testDHCPSettings = `{"enabled":true,"interface":"eth0","serverIp":"192.168.1.5","subnet":"192.168.1.0/24",
	"router":"192.168.1.1","rangeStart":"192.168.1.100","rangeEnd":"192.168.1.199","leaseSeconds":43200}`

// dhcpHarness is a logged-in panel on a platform with DHCP, on 192.168.1.0/24 behind 192.168.1.1.
func dhcpHarness(t *testing.T) *harness {
	t.Helper()

	h := loggedIn(t)
	d := h.ops.dhcp
	d.supported = true
	d.probeWait = 5 * time.Second
	d.network = func() (dhcpNetwork, error) {
		return dhcpNetwork{Interface: "eth0", Self: netip.MustParsePrefix("192.168.1.5/24"),
			Router: netip.MustParseAddr("192.168.1.1")}, nil
	}

	return h
}

// answerProbes plays spikehog-dhcp: it answers each probe request with servers, or with failure.
func (h *harness) answerProbes(servers []string, failure string) {
	h.t.Helper()

	ctx, cancel := context.WithCancel(h.t.Context())
	done := make(chan struct{})
	h.t.Cleanup(func() {
		cancel()
		<-done
	})

	paths := h.ops.dhcp.paths

	go func() {
		defer close(done)

		for ctx.Err() == nil {
			var req dhcpconf.ProbeRequest

			if err := dhcpconf.Read(paths.ProbeRequest(), &req); err == nil {
				res := dhcpconf.ProbeResult{ID: req.ID, Interface: req.Interface, At: time.Now(), Error: failure,
					Servers: []netip.Addr{}}
				for _, s := range servers {
					res.Servers = append(res.Servers, netip.MustParseAddr(s))
				}

				var old dhcpconf.ProbeResult
				if dhcpconf.Read(paths.ProbeResult(), &old) != nil || old.ID != req.ID {
					_ = dhcpconf.Write(paths.ProbeResult(), res)
				}
			}

			time.Sleep(20 * time.Millisecond)
		}
	}()
}

func (h *harness) probe() result {
	h.t.Helper()

	res, _ := h.do(http.MethodPost, "/api/dhcp/probe", `{"interface":"eth0"}`)

	return res
}

func (h *harness) savedDHCP() dhcpconf.Config {
	h.t.Helper()

	var cfg dhcpconf.Config
	if err := dhcpconf.Read(h.ops.dhcp.paths.Config(), &cfg); err != nil {
		h.t.Fatal(err)
	}

	return cfg
}

func TestDHCPIsNotOfferedOnMacOS(t *testing.T) {
	h := loggedIn(t)
	h.ops.dhcp.supported = false

	res, body := h.do(http.MethodGet, "/api/dhcp", "")
	expectStatus(t, res, http.StatusOK)
	if body["supported"] != false || body["config"] != nil {
		t.Fatalf("view %v", body)
	}

	res, body = h.do(http.MethodPut, "/api/dhcp", testDHCPSettings)
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_unsupported" {
		t.Fatalf("PUT: %v", body)
	}

	expectStatus(t, h.probe(), http.StatusConflict)
	if _, err := os.Stat(h.ops.dhcp.paths.Dir()); err == nil {
		t.Fatal("the DHCP directory, which starts spikehog-dhcp, was created")
	}
}

func TestTheWizardProposesSettingsFromTheCurrentNetwork(t *testing.T) {
	h := dhcpHarness(t)

	res, body := h.do(http.MethodGet, "/api/dhcp", "")
	expectStatus(t, res, http.StatusOK)

	p, _ := body["proposal"].(map[string]any)
	if body["supported"] != true || body["config"] != nil || body["running"] != false || p == nil {
		t.Fatalf("view %v", body)
	}
	if p["interface"] != "eth0" || p["serverIp"] != "192.168.1.5" || p["router"] != "192.168.1.1" ||
		p["subnet"] != "192.168.1.0/24" || p["rangeStart"] != "192.168.1.100" || p["rangeEnd"] != "192.168.1.199" ||
		p["enabled"] != false {
		t.Fatalf("proposal %v", p)
	}
}

func TestDHCPIsNotTurnedOnWhileTheRouterStillServes(t *testing.T) {
	h := dhcpHarness(t)

	res, body := h.do(http.MethodPut, "/api/dhcp", testDHCPSettings)
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_probe_needed" {
		t.Fatalf("without a probe: %v", body)
	}

	h.answerProbes([]string{"192.168.1.1"}, "")

	res = h.probe()
	expectStatus(t, res, http.StatusOK)
	if servers := res.body["servers"].([]any); len(servers) != 1 || servers[0] != "192.168.1.1" {
		t.Fatalf("probe %v", res.body)
	}

	res, body = h.do(http.MethodPut, "/api/dhcp", strings.Replace(testDHCPSettings, "{", `{"override":true,`, 1))
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_other_server" {
		t.Fatalf("with the router serving, even overridden: %v", body)
	}
	if _, err := os.Stat(h.ops.dhcp.paths.Config()); err == nil {
		t.Fatal("the settings were saved")
	}
}

func TestDHCPTurnsOnAfterACleanProbe(t *testing.T) {
	h := dhcpHarness(t)
	h.answerProbes(nil, "")
	expectStatus(t, h.probe(), http.StatusOK)

	res, body := h.do(http.MethodPut, "/api/dhcp", testDHCPSettings)
	expectStatus(t, res, http.StatusOK)
	if body["config"].(map[string]any)["enabled"] != true {
		t.Fatalf("view %v", body)
	}

	cfg := h.savedDHCP()
	if !cfg.Enabled || cfg.Interface != "eth0" || cfg.Lease() != 12*time.Hour || cfg.Reservations == nil {
		t.Fatalf("saved %+v", cfg)
	}

	for path, want := range map[string]os.FileMode{
		h.ops.dhcp.paths.Dir(): dhcpconf.DirMode, h.ops.dhcp.paths.Config(): dhcpconf.FileMode,
	} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v %v", path, fi, err)
		}
	}
}

func TestAProbeThatCouldNotRunNeedsTheUsersOverride(t *testing.T) {
	h := dhcpHarness(t)
	h.answerProbes(nil, dhcpconf.ErrPort)

	res := h.probe()
	expectStatus(t, res, http.StatusOK)
	if res.body["error"] != dhcpconf.ErrPort {
		t.Fatalf("probe %v", res.body)
	}

	res, body := h.do(http.MethodPut, "/api/dhcp", testDHCPSettings)
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_probe_failed" {
		t.Fatalf("without override: %v", body)
	}

	res, _ = h.do(http.MethodPut, "/api/dhcp", strings.Replace(testDHCPSettings, "{", `{"override":true,`, 1))
	expectStatus(t, res, http.StatusOK)
}

func TestAnOldProbeOrOneOfAnotherInterfaceDoesNotCount(t *testing.T) {
	h := dhcpHarness(t)
	h.answerProbes(nil, "")
	expectStatus(t, h.probe(), http.StatusOK)

	other := strings.Replace(testDHCPSettings, `"eth0"`, `"wlan0"`, 1)
	res, body := h.do(http.MethodPut, "/api/dhcp", other)
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_probe_needed" {
		t.Fatalf("another interface: %v", body)
	}

	h.ops.dhcp.now = func() time.Time { return time.Now().Add(dhcpProbeFresh + time.Minute) }

	res, body = h.do(http.MethodPut, "/api/dhcp", testDHCPSettings)
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_probe_needed" {
		t.Fatalf("an old probe: %v", body)
	}
}

func TestChangingOrTurningOffARunningDHCPServerNeedsNoProbe(t *testing.T) {
	h := dhcpHarness(t)
	h.answerProbes(nil, "")
	expectStatus(t, h.probe(), http.StatusOK)

	res, _ := h.do(http.MethodPut, "/api/dhcp", testDHCPSettings)
	expectStatus(t, res, http.StatusOK)

	h.ops.dhcp.now = func() time.Time { return time.Now().Add(24 * time.Hour) }

	hourly := strings.Replace(testDHCPSettings, "43200", "3600", 1)
	res, _ = h.do(http.MethodPut, "/api/dhcp", hourly)
	expectStatus(t, res, http.StatusOK)

	res, _ = h.do(http.MethodPut, "/api/dhcp", strings.Replace(hourly, `"enabled":true`, `"enabled":false`, 1))
	expectStatus(t, res, http.StatusOK)

	if cfg := h.savedDHCP(); cfg.Enabled || cfg.Lease() != time.Hour {
		t.Fatalf("saved %+v", cfg)
	}
}

func TestWrongDHCPSettingsNameTheField(t *testing.T) {
	h := dhcpHarness(t)

	for field, body := range map[string]string{
		"rangeEnd":     strings.Replace(testDHCPSettings, "192.168.1.199", "192.168.2.10", 1),
		"router":       strings.Replace(testDHCPSettings, `"router":"192.168.1.1"`, `"router":"192.168.1.5"`, 1),
		"leaseSeconds": strings.Replace(testDHCPSettings, "43200", "60", 1),
		"interface":    strings.Replace(testDHCPSettings, `"eth0"`, `"../x"`, 1),
		// not addresses at all
		"serverIp":   strings.Replace(testDHCPSettings, `"serverIp":"192.168.1.5"`, `"serverIp":"192.168.1"`, 1),
		"rangeStart": strings.Replace(testDHCPSettings, "192.168.1.100", "192.168.1.1o0", 1),
		"subnet":     strings.Replace(testDHCPSettings, "192.168.1.0/24", "192.168.1.0", 1),
	} {
		res, got := h.do(http.MethodPut, "/api/dhcp", body)
		expectStatus(t, res, http.StatusUnprocessableEntity)

		if got["error"] != "bad_dhcp" || got["field"] != field {
			t.Errorf("%s: %v", field, got)
		}
	}
}

func TestAProbeNobodyAnswersSaysTheDHCPServiceIsNotRunning(t *testing.T) {
	h := dhcpHarness(t)
	h.ops.dhcp.probeWait = 300 * time.Millisecond

	res := h.probe()
	expectStatus(t, res, http.StatusServiceUnavailable)
	if res.body["error"] != "dhcp_not_running" {
		t.Fatalf("probe %v", res.body)
	}

	if _, err := os.Stat(h.ops.dhcp.paths.ProbeRequest()); err != nil {
		t.Fatal("no request left for spikehog-dhcp to answer when it starts")
	}
}

func TestTheDHCPServerCountsAsRunningWhileItReports(t *testing.T) {
	h := dhcpHarness(t)
	d := h.ops.dhcp

	write := func(at time.Time) {
		if err := dhcpconf.Write(d.paths.Status(), dhcpconf.Status{At: at, Serving: true}); err != nil {
			t.Fatal(err)
		}
	}

	write(time.Now())
	if _, body := h.do(http.MethodGet, "/api/dhcp", ""); body["running"] != true {
		t.Fatalf("a fresh report: %v", body)
	}

	write(time.Now().Add(-dhcpStatusFresh - time.Minute))
	if _, body := h.do(http.MethodGet, "/api/dhcp", ""); body["running"] != false {
		t.Fatalf("an old report: %v", body)
	}
}

// devicesAt records a device with a MAC address at .10, one without at .12; Blocky knows neither by name.
func (h *harness) devicesAt() (withMAC, withoutMAC string) {
	h.t.Helper()

	h.macs.set(map[string]string{"192.168.1.10": macA})
	writeBlockyLogWith(h.t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.1.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.1.12", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	}, logOptions{unnamed: map[string]bool{"192.168.1.10": true, "192.168.1.12": true}})
	h.syncDevices()

	ids := h.ops.devices.IDsByIP()

	return ids["192.168.1.10"], ids["192.168.1.12"]
}

func (h *harness) setFixedIP(id, ip string) (result, map[string]any) {
	h.t.Helper()

	return h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","fixedIp":"`+ip+`"}`)
}

func TestAFixedAddressBecomesAReservation(t *testing.T) {
	h := dhcpHarness(t)
	withMAC, _ := h.devicesAt()

	if _, list := h.do(http.MethodGet, "/api/devices", ""); list["dhcp"] != false {
		t.Fatalf("DHCP is not set up yet: %v", list["dhcp"])
	}

	res, body := h.setFixedIP(withMAC, "192.168.1.50")
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "dhcp_not_set_up" {
		t.Fatalf("before DHCP is set up: %v", body)
	}

	res, _ = h.do(http.MethodPut, "/api/dhcp", strings.Replace(testDHCPSettings, `"enabled":true`, `"enabled":false`, 1))
	expectStatus(t, res, http.StatusOK)

	res, body = h.setFixedIP(withMAC, "192.168.1.50")
	expectStatus(t, res, http.StatusOK)
	if body["fixedIp"] != "192.168.1.50" {
		t.Fatalf("update %v", body)
	}

	want := []dhcpconf.Reservation{{MAC: macA, IP: netip.MustParseAddr("192.168.1.50")}}
	if got := h.savedDHCP().Reservations; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("reservations %v", got)
	}

	_, list := h.do(http.MethodGet, "/api/devices", "")
	if list["dhcp"] != true {
		t.Fatalf("the device list does not say DHCP is set up: %v", list["dhcp"])
	}
	for _, d := range list["devices"].([]any) {
		if dev := d.(map[string]any); dev["id"] == withMAC && dev["fixedIp"] != "192.168.1.50" {
			t.Fatalf("device %v", dev)
		}
	}

	res, _ = h.setFixedIP(withMAC, "")
	expectStatus(t, res, http.StatusOK)
	if got := h.savedDHCP().Reservations; len(got) != 0 {
		t.Fatalf("removed, still %v", got)
	}
}

func TestAFixedAddressMustBeFreeInTheDHCPNetwork(t *testing.T) {
	h := dhcpHarness(t)
	withMAC, withoutMAC := h.devicesAt()

	res, _ := h.do(http.MethodPut, "/api/dhcp", strings.Replace(testDHCPSettings, `"enabled":true`, `"enabled":false`, 1))
	expectStatus(t, res, http.StatusOK)

	for ip, code := range map[string]string{
		"192.168.2.50": "bad_fixed_ip", "192.168.1.5": "bad_fixed_ip", "192.168.1.1": "bad_fixed_ip",
		"192.168.1.255": "bad_fixed_ip", "fe80::1": "bad_fixed_ip", "nonsense": "bad_fixed_ip",
	} {
		if _, body := h.setFixedIP(withMAC, ip); body["error"] != code {
			t.Errorf("%s: %v", ip, body)
		}
	}

	res, body := h.setFixedIP(withoutMAC, "192.168.1.60")
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "no_mac" {
		t.Fatalf("a device without a MAC address: %v", body)
	}

	h.macs.set(map[string]string{"192.168.1.10": macA, "192.168.1.11": macB})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.1.11", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()
	second := h.ops.devices.IDsByIP()["192.168.1.11"]

	res, _ = h.setFixedIP(withMAC, "192.168.1.60")
	expectStatus(t, res, http.StatusOK)

	res, body = h.setFixedIP(second, "192.168.1.60")
	expectStatus(t, res, http.StatusConflict)
	if body["error"] != "fixed_ip_taken" {
		t.Fatalf("a second device on one address: %v", body)
	}
}

func TestADeviceIsNamedByTheHostNameOfItsLease(t *testing.T) {
	h := dhcpHarness(t)
	withMAC, _ := h.devicesAt()

	err := dhcpconf.WriteLeases(h.ops.dhcp.paths.Leases(), []dhcpconf.Lease{{
		MAC: macA, IP: netip.MustParseAddr("192.168.1.10"), Hostname: "kitchen-tablet",
		Expires: time.Now().Add(time.Hour),
	}})
	if err != nil {
		t.Fatal(err)
	}

	_, list := h.do(http.MethodGet, "/api/devices", "")
	for _, d := range list["devices"].([]any) {
		if dev := d.(map[string]any); dev["id"] == withMAC && dev["hostname"] != "kitchen-tablet" {
			t.Fatalf("device %v", dev)
		}
	}

	if _, body := h.do(http.MethodGet, "/api/dhcp", ""); body["leases"] != float64(1) {
		t.Fatalf("lease count: %v", body)
	}
}

func TestAnotherDHCPServerIsReportedOnce(t *testing.T) {
	h := dhcpHarness(t)
	c := h.withChannels()

	at := time.Now()
	st := dhcpconf.Status{At: at, Serving: true,
		Conflict: &dhcpconf.Conflict{Server: netip.MustParseAddr("192.168.1.1"), At: at}}
	if err := dhcpconf.Write(h.ops.dhcp.paths.Status(), st); err != nil {
		t.Fatal(err)
	}

	h.ops.dhcpRound(t.Context())
	h.ops.dhcpRound(t.Context())

	msgs := c.messages()
	if len(msgs) != 2 { // one message, on each of the two channels
		t.Fatalf("messages %v", msgs)
	}
	if !strings.Contains(msgs[0].body, "192.168.1.1") {
		t.Fatalf("the message does not name the server: %v", msgs[0])
	}
}

func TestAConflictThatGoesOnIsToldOnceADay(t *testing.T) {
	h := dhcpHarness(t)
	c := h.withChannels()
	now := time.Now()
	h.ops.dhcp.now = func() time.Time { return now }

	found := func(server string) {
		t.Helper()

		st := dhcpconf.Status{At: now, Serving: true,
			Conflict: &dhcpconf.Conflict{Server: netip.MustParseAddr(server), At: now}}
		if err := dhcpconf.Write(h.ops.dhcp.paths.Status(), st); err != nil {
			t.Fatal(err)
		}

		h.ops.dhcpRound(t.Context())
	}

	const channels = 2

	for range 5 { // the hourly check of spikehog-dhcp
		found("192.168.1.1")
		now = now.Add(time.Hour)
	}
	if n := len(c.messages()); n != channels {
		t.Fatalf("%d messages in five hours, want one a channel", n)
	}

	found("192.168.1.2")
	if n := len(c.messages()); n != 2*channels {
		t.Fatalf("%d messages after another server answered", n)
	}

	now = now.Add(dhcpConflictAgain)
	found("192.168.1.2")
	if n := len(c.messages()); n != 3*channels {
		t.Fatalf("%d messages a day later", n)
	}
}

func TestADeviceSaysItsFixedAddressIsBusy(t *testing.T) {
	h := dhcpHarness(t)
	withMAC, _ := h.devicesAt()

	res, _ := h.do(http.MethodPut, "/api/dhcp", strings.Replace(testDHCPSettings, `"enabled":true`, `"enabled":false`, 1))
	expectStatus(t, res, http.StatusOK)
	res, _ = h.setFixedIP(withMAC, "192.168.1.60")
	expectStatus(t, res, http.StatusOK)

	for _, busy := range []bool{true, false} {
		st := dhcpconf.Status{At: time.Now(), Serving: true}
		if busy {
			st.ReservedBusy = []netip.Addr{netip.MustParseAddr("192.168.1.60")}
		}
		if err := dhcpconf.Write(h.ops.dhcp.paths.Status(), st); err != nil {
			t.Fatal(err)
		}

		_, list := h.do(http.MethodGet, "/api/devices", "")
		for _, d := range list["devices"].([]any) {
			dev := d.(map[string]any)
			if want := busy && dev["id"] == withMAC; (dev["fixedIpBusy"] == true) != want {
				t.Errorf("busy %v: device %v", busy, dev)
			}
		}
	}
}
