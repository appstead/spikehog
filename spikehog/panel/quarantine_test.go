package panel

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// resolverView is what the DNS server makes of the profiles d writes.
func resolverView(d *Devices) rulefile.Profiles {
	return rulefile.ParseProfiles(rulefile.RenderProfiles(d.Profiles()))
}

func TestTheDevicesKnownWhenQuarantineGoesOnStayFree(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.10", macA, 0), seen("192.168.0.20", "", 0))

	if err := d.SetQuarantine(QuarantineFilter); err != nil {
		t.Fatal(err)
	}
	observe(t, d, seen("192.168.0.30", macB, time.Minute))

	p := resolverView(d)
	for _, c := range []struct{ mac, ip, want string }{
		{macA, "192.168.0.10", ""},
		{"", "192.168.0.10", ""}, // its MAC address unknown to the DNS server for a moment
		{"", "192.168.0.20", ""},
		{macB, "192.168.0.30", rulefile.ProfileQuarantine},
		{"", "192.168.0.77", rulefile.ProfileQuarantine}, // not even seen by the panel yet
	} {
		if got := p.Client(c.mac, c.ip).Profile; got != c.want {
			t.Errorf("%s %s: %q, want %q", c.mac, c.ip, got, c.want)
		}
	}

	if dev := d.devices[idAt(t, d, "192.168.0.30")]; !dev.Quarantined {
		t.Fatal("the new device is recorded as quarantined")
	}
}

func TestApprovingOrNamingADeviceLetsItOut(t *testing.T) {
	for name, change := range map[string]DeviceChange{
		"approved":       {Approve: true},
		"named":          changeTo(DeviceSettings{Name: "Guest laptop"}),
		"a kids profile": changeTo(DeviceSettings{Profile: ProfileKids}),
	} {
		t.Run(name, func(t *testing.T) {
			d, _ := testDevices(t)
			if err := d.SetQuarantine(QuarantineBlock); err != nil {
				t.Fatal(err)
			}
			observe(t, d, seen("192.168.0.30", macB, 0))

			if _, err := d.Update(idAt(t, d, "192.168.0.30"), change); err != nil {
				t.Fatal(err)
			}

			if c := resolverView(d).Client(macB, "192.168.0.30"); c.Profile == rulefile.ProfileQuarantine {
				t.Fatalf("still quarantined: %+v", c)
			}
		})
	}

	d, _ := testDevices(t)
	_ = d.SetQuarantine(QuarantineBlock)
	observe(t, d, seen("192.168.0.30", macB, 0))
	kind := KindTV
	if _, err := d.Update(idAt(t, d, "192.168.0.30"), DeviceChange{Kind: &kind}); err != nil {
		t.Fatal(err)
	}
	if !only(t, d).Quarantined {
		t.Fatal("choosing a kind alone does not approve a device")
	}
}

func TestSwitchingQuarantineOffLetsEveryDeviceOut(t *testing.T) {
	d, dir := testDevices(t)
	_ = d.SetQuarantine(QuarantineFilter)
	observe(t, d, seen("192.168.0.30", macB, 0))

	if err := d.SetQuarantine(QuarantineOff); err != nil {
		t.Fatal(err)
	}
	if p := resolverView(d); p.Active() || only(t, d).Quarantined {
		t.Fatal("quarantine off: nobody is quarantined")
	}

	// on again: the device is known now
	_ = d.SetQuarantine(QuarantineFilter)
	if got := resolverView(d).Client(macB, "192.168.0.30").Profile; got != "" {
		t.Fatalf("profile %q", got)
	}

	again, err := LoadDevices(dir)
	if err != nil || again.Quarantine() != QuarantineFilter {
		t.Fatalf("the mode is saved: %v %v", again.Quarantine(), err)
	}
	if err := d.SetQuarantine("sometimes"); err == nil {
		t.Fatal("an unknown mode is refused")
	}
}

func TestAMACAddressFoundLaterKeepsTheApproval(t *testing.T) {
	d, _ := testDevices(t)
	_ = d.SetQuarantine(QuarantineFilter)

	// seen first by its address only, approved, then the MAC address shows up as a separate record
	observe(t, d, seen("192.168.0.30", "", 0))
	if _, err := d.Update(idAt(t, d, "192.168.0.30"), DeviceChange{Approve: true}); err != nil {
		t.Fatal(err)
	}
	observe(t, d, seen("192.168.0.30", macB, time.Minute))

	if dev := only(t, d); dev.Quarantined || dev.MAC != macB {
		t.Fatalf("one approved device: %+v", dev)
	}
}

func TestQuarantineThroughTheAPI(t *testing.T) {
	h := loggedIn(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	res, body := h.do(http.MethodPut, "/api/devices/quarantine", `{"mode":"filter"}`)
	expectStatus(t, res, http.StatusOK)
	if body["mode"] != "filter" || body["applied"] != true {
		t.Fatalf("%v", body)
	}

	h.macs.set(map[string]string{"192.168.0.30": macB})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.30", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	_, body = h.do(http.MethodGet, "/api/devices", "")
	dev := body["devices"].([]any)[0].(map[string]any)
	if body["quarantine"] != "filter" || dev["quarantined"] != true || dev["new"] != true {
		t.Fatalf("%v", body)
	}

	res, body = h.do(http.MethodPut, "/api/devices", `{"id":"`+dev["id"].(string)+`","approve":true}`)
	expectStatus(t, res, http.StatusOK)
	if body["applied"] != true {
		t.Fatalf("%v", body)
	}

	raw, err := os.ReadFile(filepath.Join(RulesPathsFor(h.cfg).Dir, rulefile.ProfilesFile))
	if err != nil || rulefile.ParseProfiles(raw).Client(macB, "192.168.0.30").Profile != "" {
		t.Fatalf("approved, the device is known to the DNS server: %q %v", raw, err)
	}

	res, body = h.do(http.MethodPut, "/api/devices/quarantine", `{"mode":"always"}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_quarantine" {
		t.Fatalf("%v", body)
	}
}
