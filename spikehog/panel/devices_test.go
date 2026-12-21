package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

const (
	macA = "3c:28:6d:11:22:b0"
	macB = "bb:bb:bb:bb:bb:bb"
	v6A  = "2a02:2378::1234"
)

func testDevices(t *testing.T) (*Devices, string) {
	t.Helper()

	dir := t.TempDir()

	d, err := LoadDevices(dir)
	if err != nil {
		t.Fatal(err)
	}

	d.now = func() time.Time { return t0.Add(time.Hour) }

	return d, dir
}

func observe(t *testing.T, d *Devices, s ...Sighting) {
	t.Helper()

	if err := d.Observe(s); err != nil {
		t.Fatal(err)
	}
}

func seen(ip, mac string, at time.Duration) Sighting {
	return Sighting{IP: ip, MAC: mac, First: t0.Add(at), Last: t0.Add(at)}
}

// only returns the single device d knows, failing otherwise.
func only(t *testing.T, d *Devices) storedDevice {
	t.Helper()

	devs, _ := d.Snapshot()
	if len(devs) != 1 {
		t.Fatalf("want one device, got %+v", devs)
	}

	return devs[0]
}

// idAt returns the id of the device that owns addr.
func idAt(t *testing.T, d *Devices, addr string) string {
	t.Helper()

	_, owners := d.Snapshot()
	if owners[addr] == "" {
		t.Fatalf("no device at %s", addr)
	}

	return owners[addr]
}

func update(t *testing.T, d *Devices, id string, set DeviceSettings) {
	t.Helper()

	if _, err := d.Update(id, changeTo(set)); err != nil {
		t.Fatal(err)
	}
}

// changeTo is a change that sets every field to set's.
func changeTo(set DeviceSettings) DeviceChange {
	return DeviceChange{Name: &set.Name, Kind: &set.Kind, Profile: &set.Profile}
}

// syncDevices runs one round of the panel's background work, as RunBackground does every minute.
func (h *harness) syncDevices() {
	h.t.Helper()

	h.ops.syncDevices(h.t.Context())
}

func TestDeviceNameFollowsItsMACToANewAddress(t *testing.T) {
	d, _ := testDevices(t)

	// first seen before its MAC address was known
	observe(t, d, seen("192.168.0.10", "", 0))
	update(t, d, idAt(t, d, "192.168.0.10"), DeviceSettings{Name: "Pixel 8", Kind: KindPhone})

	observe(t, d, seen("192.168.0.10", macA, time.Minute))
	// DHCP hands the phone another address
	observe(t, d, seen("192.168.0.44", macA, 2*time.Minute))

	dev := only(t, d)
	if dev.IP() != "192.168.0.44" || dev.MAC != macA || dev.Name != "Pixel 8" || dev.Kind != KindPhone {
		t.Fatalf("got %+v", dev)
	}
	if names := d.NamesByIP(); names["192.168.0.44"] != "Pixel 8" {
		t.Fatalf("names: %v", names)
	}
}

func TestIPv4AndIPv6OfOneMACAreOneDevice(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("192.168.0.10", macA, 0), seen(v6A, macA, time.Minute), seen("fe80::1", macA, 2*time.Minute))

	dev := only(t, d)
	if dev.IP() != "192.168.0.10" || len(dev.Addresses) != 3 {
		t.Fatalf("one device, shown by its IPv4 address: %+v", dev)
	}

	update(t, d, dev.ID, DeviceSettings{Name: "Laptop"})
	if names := d.NamesByIP(); names[v6A] != "Laptop" || names["192.168.0.10"] != "Laptop" {
		t.Fatalf("every address carries the name: %v", names)
	}
}

func TestADeviceKnownByAddressJoinsItsMACDevice(t *testing.T) {
	d, _ := testDevices(t)

	// IPv6 seen before its neighbour entry, and named; IPv4 seen with the MAC address
	observe(t, d, seen(v6A, "", 0), seen("192.168.0.10", macA, time.Minute))
	update(t, d, idAt(t, d, v6A), DeviceSettings{Name: "Tablet", Profile: ProfileKids})

	if devs, _ := d.Snapshot(); len(devs) != 2 {
		t.Fatalf("two devices until the MAC address links them: %+v", devs)
	}

	observe(t, d, seen(v6A, macA, 2*time.Minute))

	dev := only(t, d)
	if dev.Name != "Tablet" || dev.profile() != ProfileKids || len(dev.Addresses) != 2 || !dev.FirstSeen.Equal(t0) {
		t.Fatalf("the device keeps what the user set: %+v", dev)
	}
}

func TestAReusedAddressDoesNotInheritAName(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("192.168.0.10", macA, 0))
	update(t, d, idAt(t, d, "192.168.0.10"), DeviceSettings{Name: "Old laptop", Profile: ProfileKids})

	observe(t, d, seen("192.168.0.10", macB, time.Hour))

	if devs, _ := d.Snapshot(); len(devs) != 2 {
		t.Fatal("another MAC at the same address is another device")
	}
	if name := d.NamesByIP()["192.168.0.10"]; name != "" {
		t.Fatalf("the journal must not show the old device's name: %q", name)
	}
	if got := d.Profiles().Entries; len(got) != 1 || got[0].Client != macA {
		t.Fatalf("the profile stays with the MAC address: %v", got)
	}
}

func TestProfileEntries(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("192.168.0.10", macA, 0), seen(v6A, macA, 0), seen("192.168.0.20", "", 0),
		seen("192.168.0.30", "", 0))
	tablet, laptop := idAt(t, d, "192.168.0.10"), idAt(t, d, "192.168.0.20")
	update(t, d, tablet, DeviceSettings{Profile: ProfileKids})
	update(t, d, laptop, DeviceSettings{Profile: ProfileKids})

	// each line names its device: its schedule and categories are under that id
	kids := func(client, id string) rulefile.ProfileEntry {
		return rulefile.ProfileEntry{Profile: rulefile.ProfileKids, Client: client, ID: id}
	}
	// by address too: the DNS server does not always know the client's MAC address
	want := []rulefile.ProfileEntry{
		kids("192.168.0.10", tablet), kids("192.168.0.20", laptop), kids(v6A, tablet), kids(macA, tablet),
	}
	if got := d.Profiles().Entries; !slices.Equal(got, want) {
		t.Fatalf("by MAC and by the addresses the device owns: got %v, want %v", got, want)
	}
}

func TestAKidsDeviceIsFilteredWhenTheDNSServerCannotSeeItsMAC(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("192.168.0.10", macA, 0))
	update(t, d, idAt(t, d, "192.168.0.10"), DeviceSettings{Profile: ProfileKids})

	// what the DNS server reads; its neighbour table has no entry for the client's next query
	profiles := rulefile.ParseProfiles(rulefile.RenderProfiles(d.Profiles()))
	if got := profiles.For("", "192.168.0.10"); got != rulefile.ProfileKids {
		t.Fatalf("a query without a known MAC address got profile %q, want kids", got)
	}
	if got := profiles.For(macA, "192.168.0.99"); got != rulefile.ProfileKids {
		t.Fatalf("by MAC on a new address: got %q, want kids", got)
	}
}

func TestDeviceAddressesAreBounded(t *testing.T) {
	d, _ := testDevices(t)

	// an IPv6 privacy address a day for 3 weeks, plus more than the cap within the last week
	s := make([]Sighting, 0, 21+maxDeviceAddrs+4)
	for day := range 21 {
		s = append(s, seen(fmt.Sprintf("2a02:2378::%x", day), macA, time.Duration(day)*24*time.Hour))
	}
	for i := range maxDeviceAddrs + 4 {
		s = append(s, seen(fmt.Sprintf("192.168.1.%d", i), macA, 20*24*time.Hour))
	}
	observe(t, d, s...)

	dev := only(t, d)
	if len(dev.Addresses) != maxDeviceAddrs {
		t.Fatalf("got %d addresses", len(dev.Addresses))
	}
	for addr, at := range dev.Addresses {
		if dev.LastSeen.Sub(at) > deviceAddrAge {
			t.Fatalf("%s unused for over a week is kept", addr)
		}
	}
}

func TestDevicesSurviveARestart(t *testing.T) {
	d, dir := testDevices(t)

	observe(t, d, seen("192.168.0.10", macA, 0))
	update(t, d, idAt(t, d, "192.168.0.10"),
		DeviceSettings{Name: "  Телевізор у вітальні ", Kind: KindTV, Profile: ProfileKids})

	again, err := LoadDevices(dir)
	if err != nil {
		t.Fatal(err)
	}

	dev := only(t, again)
	if dev.Name != "Телевізор у вітальні" || dev.profile() != ProfileKids || !dev.FirstSeen.Equal(t0) ||
		dev.IP() != "192.168.0.10" {
		t.Fatalf("got %+v", dev)
	}
}

func TestDeviceSettingsAreValidated(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.10", "", 0))
	id := idAt(t, d, "192.168.0.10")

	cases := []struct {
		id   string
		set  DeviceSettings
		want error
	}{
		{id, DeviceSettings{Name: strings.Repeat("я", maxDeviceNameLen+1)}, ErrBadDeviceName},
		{id, DeviceSettings{Name: "bad\nname"}, ErrBadDeviceName},
		{id, DeviceSettings{Kind: "toaster"}, ErrBadDeviceKind},
		{id, DeviceSettings{Profile: "teen"}, ErrBadDeviceProfile},
		{"nope", DeviceSettings{}, ErrDeviceNotFound},
		{id, DeviceSettings{Name: strings.Repeat("я", maxDeviceNameLen)}, nil},
	}
	for _, c := range cases {
		if _, err := d.Update(c.id, changeTo(c.set)); !errors.Is(err, c.want) {
			t.Errorf("%+v: got %v, want %v", c.set, err, c.want)
		}
	}

	if dev := only(t, d); dev.profile() != ProfileStandard {
		t.Fatalf("no profile means standard: %q", dev.Profile)
	}
}

func TestDevicesLeaveOutTheMachineSpikehogRunsOn(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("127.0.0.1", "", 0), seen("::1", "", 0), seen("::ffff:127.0.0.1", "", 0),
		seen("192.168.0.10", macA, 0))

	if dev := only(t, d); dev.MAC != macA {
		t.Fatalf("want the network's device alone, got %+v", dev)
	}
}

func TestDevicesForgetALoopbackDeviceAnOlderVersionRecorded(t *testing.T) {
	dir := t.TempDir()
	at := t0.Format(time.RFC3339)
	file := `{"version":1,"devices":{
		"untouched":{"id":"untouched","addresses":{"127.0.0.1":"` + at + `"},"firstSeen":"` + at + `","lastSeen":"` + at + `"},
		"named":{"id":"named","addresses":{"::1":"` + at + `"},"name":"server","firstSeen":"` + at + `","lastSeen":"` + at + `"}}}`
	if err := os.WriteFile(filepath.Join(dir, "devices.json"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}

	d, err := LoadDevices(dir)
	if err != nil {
		t.Fatal(err)
	}

	observe(t, d, seen("192.168.0.10", "", time.Minute))

	devs, _ := d.Snapshot()
	names := make([]string, 0, len(devs))
	for _, dev := range devs {
		names = append(names, dev.ID)
	}
	slices.Sort(names)
	if len(names) != 2 || !slices.Contains(names, "named") || slices.Contains(names, "untouched") {
		t.Fatalf("got %v: the one the user named stays, the untouched loopback device goes", names)
	}

	reloaded, err := LoadDevices(dir)
	if err != nil {
		t.Fatal(err)
	}
	if devs, _ := reloaded.Snapshot(); len(devs) != 2 {
		t.Fatalf("the cleanup is saved: got %d devices after a reload", len(devs))
	}
}

func TestDevicesAreBoundedKeepingWhatTheUserSet(t *testing.T) {
	d, _ := testDevices(t)
	d.max = 2

	observe(t, d, seen("10.0.0.1", "", 0), seen("10.0.0.2", "", time.Minute))
	update(t, d, idAt(t, d, "10.0.0.1"), DeviceSettings{Profile: ProfileKids})

	observe(t, d, seen("10.0.0.3", "", 2*time.Minute))

	_, owners := d.Snapshot()
	ips := slices.Sorted(func(yield func(string) bool) {
		for ip := range owners {
			if !yield(ip) {
				return
			}
		}
	})
	if !slices.Equal(ips, []string{"10.0.0.1", "10.0.0.3"}) {
		t.Fatalf("the oldest unnamed standard device goes first: %v", ips)
	}
}

func TestQueryLogActivityPerDevice(t *testing.T) {
	now, q := kyivQueryLog(t)

	list, err := q.Activity(t.Context(), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	act := map[string]DeviceActivity{}
	for _, a := range list {
		act[a.IP] = a
	}

	// the 1-hour window starts with window-start.example (192.168.0.12); older rows stay out
	if len(act) != 3 || act["192.168.0.12"].Queries != 1 {
		t.Fatalf("got %+v", list)
	}

	a := act["192.168.0.10"]
	if a.Queries != 2 || a.Blocked != 1 || a.Hostname != "dev-192.168.0.10" ||
		!a.First.Equal(now.Add(-50*time.Minute)) || !a.LastSeen.Equal(now.Add(-20*time.Minute)) {
		t.Fatalf("192.168.0.10: %+v", a)
	}
	if b := act["192.168.0.11"]; b.Queries != 2 || b.Blocked != 1 {
		t.Fatalf("192.168.0.11: %+v", b)
	}
}

func TestDevicesEndpoint(t *testing.T) {
	h := newHarness(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	res, _ := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusUnauthorized)

	res, _ = h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)
	if devs := body["devices"].([]any); len(devs) != 0 || len(body["kidsGroups"].([]any)) != 0 {
		t.Fatalf("no query log and no kids groups yet: %v", body)
	}

	cfg := "blocking:\n  clientGroupsBlock:\n    default: [ads]\n    spikehog-kids: [ads, adult]\n"
	if err := os.WriteFile(RulesPathsFor(h.cfg).BlockyConfig, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	h.macs.set(map[string]string{"192.168.0.10": macA, v6A: macA})

	now := time.Now()
	writeBlockyLog(t, filepath.Join(h.dataDir, "querylog.db"), now, []logRow{
		{3 * time.Hour, time.UTC, "192.168.0.11", "tv.example", "RESOLVED", "RESOLVED (upstream)"},
		{2 * time.Minute, time.UTC, "192.168.0.10", "ad.doubleclick.net", "BLOCKED", "BLOCKED (ads: doubleclick.net)"},
		{time.Minute, time.UTC, v6A, "github.com", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	res, body = h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)

	devs := body["devices"].([]any)
	first := devs[0].(map[string]any)
	if len(devs) != 2 || first["ip"] != "192.168.0.10" || first["mac"] != macA ||
		len(first["addresses"].([]any)) != 2 || first["profile"] != "standard" ||
		first["queriesDay"] != float64(2) || first["blockedDay"] != float64(1) ||
		first["online"] != true || first["new"] != true {
		t.Fatalf("IPv4 and IPv6 of one MAC are one device: %v", devs)
	}
	if second := devs[1].(map[string]any); second["online"] != false {
		t.Fatalf("seen 3 hours ago is not online: %v", second)
	}
	if c := body["counts"].(map[string]any); c["all"] != float64(2) || c["online"] != float64(1) || c["new"] != float64(2) {
		t.Fatalf("counts %v", c)
	}
	if g := body["kidsGroups"].([]any); len(g) != 2 || g[1] != "adult" {
		t.Fatalf("kidsGroups %v", g)
	}

	id := first["id"].(string)
	res, body = h.do(http.MethodPut, "/api/devices",
		`{"id":"`+id+`","name":"Pixel 8","kind":"phone","profile":"kids"}`)
	expectStatus(t, res, http.StatusOK)
	if body["name"] != "Pixel 8" || body["profile"] != "kids" || body["applied"] != true || body["online"] != nil {
		t.Fatalf("an update answers with what was set and whether Blocky uses it: %v", body)
	}

	profiles, err := os.ReadFile(filepath.Join(RulesPathsFor(h.cfg).Dir, rulefile.ProfilesFile))
	if err != nil || rulefile.ParseProfiles(profiles).For(macA, "") != rulefile.ProfileKids {
		t.Fatalf("profiles.txt: %q %v", profiles, err)
	}

	_, body = h.do(http.MethodGet, "/api/devices", "")
	if c := body["counts"].(map[string]any); c["new"] != float64(1) {
		t.Fatalf("a named device is no longer new: %v", c)
	}

	_, body = h.do(http.MethodGet, "/api/queries?client="+v6A+"&limit=1", "")
	if e := body["items"].([]any)[0].(map[string]any); e["deviceName"] != "Pixel 8" {
		t.Fatalf("the journal shows the device's name for its IPv6 address too: %v", e)
	}

	for in, want := range map[string]struct {
		status int
		code   string
	}{
		`{"id":"nope","name":"x"}`:              {http.StatusNotFound, "device_not_found"},
		`{"id":"` + id + `","kind":"fridge"}`:   {http.StatusUnprocessableEntity, "bad_kind"},
		`{"id":"` + id + `","profile":"teen"}`:  {http.StatusUnprocessableEntity, "bad_profile"},
		`{"id":"` + id + `","name":"a\u0007b"}`: {http.StatusUnprocessableEntity, "bad_name"},
	} {
		res, body := h.do(http.MethodPut, "/api/devices", in)
		expectStatus(t, res, want.status)
		if body["error"] != want.code {
			t.Fatalf("%s: got %v", in, body)
		}
	}
}

func TestDeviceActivityIsReusedForItsTTL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "querylog.db")
	now := time.Now()

	writeBlockyLog(t, path, now, []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	q, err := NewQueryLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	c := &activityCache{ttl: activityTTL}
	if got, err := c.get(t.Context(), q, now); err != nil || len(got) != 1 {
		t.Fatalf("got %v %v", got, err)
	}

	writeBlockyLog(t, path, now, []logRow{
		{time.Minute, time.UTC, "192.168.0.11", "b.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	if got, _ := c.get(t.Context(), q, now.Add(activityTTL-time.Second)); len(got) != 1 {
		t.Fatalf("within the TTL the cached activity is reused: %v", got)
	}
	if got, _ := c.get(t.Context(), q, now.Add(activityTTL)); len(got) != 2 {
		t.Fatalf("after the TTL the log is read again: %v", got)
	}

	if _, err := q.Clear(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.reset()
	if got, _ := c.get(t.Context(), q, now.Add(activityTTL+time.Second)); len(got) != 0 {
		t.Fatalf("after a reset the log is read again at once: %v", got)
	}
}

func TestANewMACAtAnAddressLongLeftIsANewDevice(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("192.168.0.20", "", 0))
	update(t, d, idAt(t, d, "192.168.0.20"), DeviceSettings{Name: "Kid tablet", Profile: ProfileKids})

	// weeks later DHCP gives the address to a laptop
	observe(t, d, seen("192.168.0.20", macB, 21*24*time.Hour))

	devs, _ := d.Snapshot()
	if len(devs) != 2 {
		t.Fatalf("want the tablet and a new device, got %+v", devs)
	}

	laptop := devs[slices.IndexFunc(devs, func(dev storedDevice) bool { return dev.MAC == macB })]
	if laptop.Name != "" || laptop.profile() != ProfileStandard {
		t.Fatalf("the laptop must not inherit the tablet's settings: %+v", laptop)
	}
	if got := d.Profiles().Entries; len(got) != 0 {
		t.Fatalf("the kids profile must not follow the address to the laptop: %v", got)
	}
}

func TestANewMACJoinsAnAddressDeviceSeenThereWithinTheOnlineWindow(t *testing.T) {
	d, _ := testDevices(t)

	observe(t, d, seen("192.168.0.20", "", 0))
	update(t, d, idAt(t, d, "192.168.0.20"), DeviceSettings{Name: "Kid tablet", Profile: ProfileKids})

	observe(t, d, seen("192.168.0.20", macB, onlineWindow))

	if dev := only(t, d); dev.MAC != macB || dev.Name != "Kid tablet" {
		t.Fatalf("at the window's end the MAC address is still the tablet's: %+v", dev)
	}
}

func TestDeviceUpdateKeepsWhatItLeavesOut(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.10", macA, 0))
	id := idAt(t, d, "192.168.0.10")
	update(t, d, id, DeviceSettings{Name: "Tablet", Kind: KindTablet, Profile: ProfileKids})

	name := "Kid's tablet"
	dev, err := d.Update(id, DeviceChange{Name: &name})
	if err != nil {
		t.Fatal(err)
	}

	if dev.Name != name || dev.Kind != KindTablet || dev.profile() != ProfileKids {
		t.Fatalf("a rename changes the name only: %+v", dev)
	}
}

func TestDeviceRenameWithoutProfileKeepsKids(t *testing.T) {
	h := loggedIn(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	h.macs.set(map[string]string{"192.168.0.10": macA})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	id := idAt(t, h.ops.devices, "192.168.0.10")

	// another tab, or an assistant, gives the device the kids profile
	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids"}`)
	expectStatus(t, res, http.StatusOK)

	// a screen that still shows "standard" renames it
	res, body := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","name":"Планшет"}`)
	expectStatus(t, res, http.StatusOK)
	if body["name"] != "Планшет" || body["profile"] != "kids" {
		t.Fatalf("a rename must keep the profile: %v", body)
	}

	if got := h.ops.devices.Profiles().Entries; !slices.ContainsFunc(got, func(e rulefile.ProfileEntry) bool {
		return e.Client == macA && e.Profile == rulefile.ProfileKids
	}) {
		t.Fatalf("profiles after the rename: %v", got)
	}
}

func TestDevicesReadChangesNothing(t *testing.T) {
	h := loggedIn(t)
	devicesFile := filepath.Join(h.cfg.PanelDir(), "devices.json")

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	before, err := os.Stat(devicesFile)
	if err != nil {
		t.Fatal(err)
	}

	// a device the panel has not recorded yet
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{0, time.UTC, "192.168.0.11", "b.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	res, _ := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)

	after, err := os.Stat(devicesFile)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatalf("GET /api/devices wrote devices.json: %v → %v", before.ModTime(), after.ModTime())
	}
}

// profilesFile is Blocky's profile file as the panel last wrote it.
func (h *harness) profilesFile() rulefile.Profiles {
	h.t.Helper()

	raw, err := os.ReadFile(filepath.Join(RulesPathsFor(h.cfg).Dir, rulefile.ProfilesFile))
	if err != nil {
		h.t.Fatal(err)
	}

	return rulefile.ParseProfiles(raw)
}

func TestASyncGivesBlockyTheMACOfAKidsDeviceKnownByAddress(t *testing.T) {
	h := newHarness(t)

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{2 * time.Minute, time.UTC, "192.168.0.20", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()
	update(t, h.ops.devices, idAt(t, h.ops.devices, "192.168.0.20"), DeviceSettings{Profile: ProfileKids})
	h.syncDevices()

	if h.profilesFile().For(macA, "192.168.0.20") != rulefile.ProfileKids {
		t.Fatal("a kids device without a MAC address is filtered by its address")
	}

	// the neighbour table learns its MAC address; then DHCP moves it, with no request to the panel
	h.macs.set(map[string]string{"192.168.0.20": macA})
	h.syncDevices()

	if got := h.profilesFile().For(macA, "192.168.0.44"); got != rulefile.ProfileKids {
		t.Fatalf("after one round the device is filtered by its MAC address, at any address: %q", got)
	}
}

func TestASyncTakesTheKidsProfileOffAnAddressGivenToAnotherDevice(t *testing.T) {
	h := newHarness(t)
	now := time.Now()

	// a tablet known by its address two days ago, with the kids profile
	observe(t, h.ops.devices, Sighting{IP: "192.168.0.20", First: now.Add(-48 * time.Hour), Last: now.Add(-48 * time.Hour)})
	update(t, h.ops.devices, idAt(t, h.ops.devices, "192.168.0.20"), DeviceSettings{Profile: ProfileKids})
	if _, err := h.ops.syncProfiles(); err != nil {
		t.Fatal(err)
	}

	// now a laptop has the address
	h.macs.set(map[string]string{"192.168.0.20": macB})
	writeBlockyLog(t, h.cfg.QueryLogPath(), now, []logRow{
		{time.Minute, time.UTC, "192.168.0.20", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	if got := h.profilesFile().For(macB, "192.168.0.20"); got != "" {
		t.Fatalf("the laptop at the tablet's old address must not be filtered: %q", got)
	}
}

func TestRunBackgroundStopsWithItsContext(t *testing.T) {
	h := newHarness(t)
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	goroutines := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		h.ops.RunBackground(ctx)
	}()

	// the first round runs at once
	waitFor(t, func() bool {
		devs, _ := h.ops.devices.Snapshot()

		return len(devs) == 1
	})

	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunBackground did not return after its context ended")
	}

	waitFor(t, func() bool { return runtime.NumGoroutine() <= goroutines })
}

func TestProfileSyncKeepsAConcurrentChange(t *testing.T) {
	h := newHarness(t)
	observe(t, h.ops.devices, seen("192.168.0.10", macA, 0))
	id := idAt(t, h.ops.devices, "192.168.0.10")

	// hold the profile file, so a background round stops between its snapshot and its write
	h.ops.rules.mu.Lock()

	var wg sync.WaitGroup

	wg.Go(func() {
		if _, err := h.ops.syncProfiles(); err != nil {
			t.Error(err)
		}
	})

	waitFor(t, func() bool {
		if h.ops.profilesMu.TryLock() {
			h.ops.profilesMu.Unlock()

			return false
		}

		return true
	})

	// meanwhile the user sets "kids"; its write must come after the stale one, not before
	kids := ProfileKids
	if _, err := h.ops.devices.Update(id, DeviceChange{Profile: &kids}); err != nil {
		t.Fatal(err)
	}

	wg.Go(func() {
		if _, err := h.ops.syncProfiles(); err != nil {
			t.Error(err)
		}
	})

	h.ops.rules.mu.Unlock()
	wg.Wait()

	if got := h.profilesFile().For(macA, ""); got != rulefile.ProfileKids {
		t.Fatalf("the kids profile was lost to a stale snapshot: %q", got)
	}
}

func TestADeviceIsNamedByTheBrandOfItsMACAddress(t *testing.T) {
	h := loggedIn(t)
	h.macs.set(map[string]string{"192.168.0.10": macA, "192.168.0.11": "da:a1:19:00:00:01"})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.11", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.12", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	res, body := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)

	byIP := map[string]map[string]any{}
	for _, d := range body["devices"].([]any) {
		byIP[d.(map[string]any)["ip"].(string)] = d.(map[string]any)
	}
	if d := byIP["192.168.0.10"]; d["vendor"] != "Google" || d["privateMac"] != nil {
		t.Errorf("a Google device: %v", d)
	}
	if d := byIP["192.168.0.11"]; d["vendor"] != nil || d["privateMac"] != true {
		t.Errorf("a phone's private Wi-Fi address names no brand: %v", d)
	}
	if d := byIP["192.168.0.12"]; d["vendor"] != nil || d["privateMac"] != nil {
		t.Errorf("a device without a MAC address: %v", d)
	}
}
