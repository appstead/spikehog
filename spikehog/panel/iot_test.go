package panel

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

func iotProfile() *Profile {
	p := ProfileIoT

	return &p
}

func TestAnIoTDeviceLearnsFirstThenReachesItsListOnly(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.40", macA, 0))
	tv := idAt(t, d, "192.168.0.40")

	dev, err := d.Update(tv, DeviceChange{Profile: iotProfile()})
	if err != nil || dev.LearnSince == nil {
		t.Fatalf("choosing iot without a list starts learning: %+v %v", dev, err)
	}
	if got := resolverView(d).Client(macA, "192.168.0.40").Profile; got != "" {
		t.Fatalf("while learning the device resolves like any other: %q", got)
	}

	list := []string{"*.Netflix.com", "api.samsung.com", "api.samsung.com"}
	if dev, err = d.Update(tv, DeviceChange{IoTAllow: &list}); err != nil || dev.LearnSince != nil ||
		!slices.Equal(dev.IoTAllow, []string{"*.netflix.com", "api.samsung.com"}) {
		t.Fatalf("saving a list ends learning: %+v %v", dev, err)
	}

	c := resolverView(d).Client("", "192.168.0.40") // by its address too
	if _, ok := c.IoTAllows("www.netflix.com"); c.Profile != rulefile.ProfileIoT || !ok {
		t.Fatalf("%+v", c)
	}
	if _, ok := c.IoTAllows("ads.samsung.com"); ok {
		t.Fatal("off the list")
	}

	learn := true
	if dev, _ = d.Update(tv, DeviceChange{Learn: &learn}); dev.LearnSince == nil || len(dev.IoTAllow) != 2 {
		t.Fatalf("learning again keeps the list: %+v", dev)
	}
}

func TestAnIoTListIsCheckedAndBelongsToIoTDevices(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.40", macA, 0))
	tv := idAt(t, d, "192.168.0.40")

	list := []string{"netflix.com"}
	if _, err := d.Update(tv, DeviceChange{IoTAllow: &list}); err == nil {
		t.Fatal("a standard device has no iot list")
	}

	for _, bad := range [][]string{{"com"}, {"not a domain"}, make([]string, maxIoTAllow+1)} {
		if _, err := d.Update(tv, DeviceChange{Profile: iotProfile(), IoTAllow: &bad}); err == nil {
			t.Errorf("%v accepted", bad[:1])
		}
	}

	_, _ = d.Update(tv, DeviceChange{Profile: iotProfile(), IoTAllow: &list})
	standard := ProfileStandard
	dev, _ := d.Update(tv, DeviceChange{Profile: &standard})
	if !slices.Equal(dev.IoTAllow, list) || resolverView(d).Client(macA, "").Profile != "" {
		t.Fatalf("a standard device again keeps its list for a return: %+v", dev)
	}
}

func TestLearningProposesSitesAndKeepsTheList(t *testing.T) {
	asked := []DomainCount{
		{"api.samsung.com", 90}, {"a1.nflxso.net", 50}, {"a2.nflxso.net", 40}, {"a3.nflxso.net", 9},
		{"a4.nflxso.net", 3}, {"time.example.org", 2}, {"10.0.168.192.in-addr.arpa", 5}, {"tv.local", 4},
		{"router", 4},
	}

	got := proposeIoTAllow(asked, []string{"ok.example"})
	want := []string{"*.nflxso.net", "api.samsung.com", "ok.example", "time.example.org"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestLearningReadsTheDevicesAnsweredQueries(t *testing.T) {
	h := loggedIn(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)
	h.macs.set(map[string]string{"192.168.0.40": macA})

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{2 * time.Minute, time.UTC, "192.168.0.40", "api.samsung.com", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	_, body := h.do(http.MethodGet, "/api/devices", "")
	id := body["devices"].([]any)[0].(map[string]any)["id"].(string)

	res, body := h.do(http.MethodGet, "/api/iot/learned?id="+id, "")
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_profile" {
		t.Fatalf("only an iot device learns: %v", body)
	}

	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"iot"}`)
	expectStatus(t, res, http.StatusOK)

	res, body = h.do(http.MethodGet, "/api/iot/learned?id="+id, "")
	if p, ok := body["proposal"].([]any); res.status != http.StatusOK || !ok || len(p) != 0 {
		t.Fatalf("nothing asked since learning began: %v", body)
	}

	// a minute after learning began
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now().Add(2*time.Minute), []logRow{
		{time.Minute, time.UTC, "192.168.0.40", "api.samsung.com", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.40", "ads.samsung.com", "BLOCKED", "BLOCKED (ads: ads.samsung.com)"},
		{time.Minute, time.UTC, "192.168.0.41", "other.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	res, body = h.do(http.MethodGet, "/api/iot/learned?id="+id, "")
	expectStatus(t, res, http.StatusOK)
	if p := body["proposal"].([]any); len(p) != 1 || p[0] != "api.samsung.com" {
		t.Fatalf("answered names of this device since learning began: %v", body)
	}

	res, body = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","iotAllow":["api.samsung.com"]}`)
	expectStatus(t, res, http.StatusOK)
	if body["applied"] != true {
		t.Fatalf("%v", body)
	}

	res, body = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","iotAllow":["com"]}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_iot_allow" {
		t.Fatalf("%v", body)
	}
}

func TestTheJournalAddsABlockedNameToTheIoTList(t *testing.T) {
	h := loggedIn(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.40", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.41", "b.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	tv := h.ops.devices.owners()["192.168.0.40"].ID
	list := []string{"a.example"}
	if _, err := h.ops.devices.Update(tv, DeviceChange{Profile: iotProfile(), IoTAllow: &list}); err != nil {
		t.Fatal(err)
	}

	res, body := h.do(http.MethodPost, "/api/iot/allow", `{"client":"192.168.0.40","domain":"Update.Example."}`)
	expectStatus(t, res, http.StatusOK)
	if body["domain"] != "update.example" || body["applied"] != true {
		t.Fatalf("%v", body)
	}

	raw, err := os.ReadFile(filepath.Join(RulesPathsFor(h.cfg).Dir, rulefile.ProfilesFile))
	if _, ok := rulefile.ParseProfiles(raw).Client("", "192.168.0.40").IoTAllows("update.example"); err != nil || !ok {
		t.Fatalf("the DNS server has the name: %q %v", raw, err)
	}

	for body, code := range map[string]string{
		`{"client":"192.168.0.41","domain":"x.example"}`: "bad_profile",
		`{"client":"192.168.0.99","domain":"x.example"}`: "device_not_found",
		`{"client":"192.168.0.40","domain":"com"}`:       "too_broad",
	} {
		res, got := h.do(http.MethodPost, "/api/iot/allow", body)
		if got["error"] != code {
			t.Errorf("%s: %d %v, want %s", body, res.status, got["error"], code)
		}
	}
}

func TestABackupKeepsAnIoTListAndRestartsAnUnfinishedLearning(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.40", macA, 0), seen("192.168.0.41", macB, 0))

	list := []string{"api.samsung.com"}
	_, _ = d.Update(idAt(t, d, "192.168.0.40"), DeviceChange{Profile: iotProfile(), IoTAllow: &list})
	_, _ = d.Update(idAt(t, d, "192.168.0.41"), DeviceChange{Profile: iotProfile()})

	fresh, _ := testDevices(t)
	if _, err := fresh.Import(d.Customized(), importOptions{}); err != nil {
		t.Fatal(err)
	}

	p := resolverView(fresh)
	if c := p.Client(macA, ""); c.Profile != rulefile.ProfileIoT {
		t.Fatalf("the TV keeps its list: %+v", c)
	}
	if c := p.Client(macB, ""); c.Profile != "" {
		t.Fatalf("a device still learning learns again, not cut off: %+v", c)
	}
}
