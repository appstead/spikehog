package panel

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const (
	pausePhoneIP = "192.168.0.30"
	tabletIP     = "192.168.0.31"
	routerIP     = "192.168.0.1"
	spikehogIP   = "192.168.0.2"
	phoneMAC     = "aa:aa:aa:aa:aa:30"
)

// pauseNetwork is a harness with a phone, a tablet, the router and spikehog's own machine (both typed as
// phones, as a user might). It returns the devices' ids by address.
func pauseNetwork(t *testing.T) (*harness, map[string]string) {
	t.Helper()

	h := loggedIn(t)
	h.withShippedConfig()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)
	h.macs.set(map[string]string{
		pausePhoneIP: phoneMAC, tabletIP: "aa:aa:aa:aa:aa:31", routerIP: "aa:aa:aa:aa:aa:01", spikehogIP: "aa:aa:aa:aa:aa:02",
	})

	addrs := []string{pausePhoneIP, tabletIP, routerIP, spikehogIP}
	rows := make([]logRow, 0, len(addrs))
	for _, ip := range addrs {
		rows = append(rows, logRow{time.Minute, time.UTC, ip, "a.example", "RESOLVED", "RESOLVED (upstream)"})
	}

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), rows)
	h.syncDevices()

	h.ops.hostAddrs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr(spikehogIP)} }
	h.ops.dhcp.network = func() (dhcpNetwork, error) {
		return dhcpNetwork{Router: netip.MustParseAddr(routerIP)}, nil
	}

	ids := map[string]string{}
	for _, ip := range addrs {
		ids[ip] = idAt(t, h.ops.devices, ip)
	}

	for ip, kind := range map[string]DeviceKind{
		pausePhoneIP: KindPhone, tabletIP: KindTablet, routerIP: KindPhone, spikehogIP: KindPhone,
	} {
		if _, err := h.ops.devices.Update(ids[ip], DeviceChange{Kind: &kind}); err != nil {
			t.Fatal(err)
		}
	}

	return h, ids
}

// deviceIn is the device with id in a GET /api/devices body.
func deviceIn(t *testing.T, body map[string]any, id string) map[string]any {
	t.Helper()

	for _, d := range body["devices"].([]any) {
		if dev := d.(map[string]any); dev["id"] == id {
			return dev
		}
	}

	t.Fatalf("no device %s", id)

	return nil
}

func expectCode(t *testing.T, res result, code string) {
	t.Helper()

	if res.body["error"] != code {
		t.Fatalf("%s %s: error %v, want %s", res.method, res.path, res.body["error"], code)
	}
}

// getFrom sends a GET with the session as if from addr, which a real connection to the test server cannot be.
func (h *harness) getFrom(addr, path string) map[string]any {
	h.t.Helper()

	u, err := url.Parse(h.srv.URL + path)
	if err != nil {
		h.t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(h.t.Context(), http.MethodGet, u.String(), nil)
	req.RemoteAddr = net.JoinHostPort(addr, "40000")
	for _, c := range h.client.Jar.Cookies(u) {
		req.AddCookie(c)
	}

	rec := httptest.NewRecorder()
	h.server.Handler().ServeHTTP(rec, req)

	var body map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		h.t.Fatalf("GET %s from %s: %d %s", path, addr, rec.Code, rec.Body)
	}

	return body
}

func pausedNow(h *harness, ip, mac string) bool {
	return h.profilesFile().Client(mac, ip).Paused(time.Now())
}

func TestAStandardDeviceCanBePausedAndResumedButGetsNoExtraTime(t *testing.T) {
	h, ids := pauseNetwork(t)
	phone := ids[pausePhoneIP]

	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+phone+`","override":{"mode":"blocked","minutes":30}}`)
	expectStatus(t, res, http.StatusOK)

	if !pausedNow(h, pausePhoneIP, "") || !pausedNow(h, "", phoneMAC) || pausedNow(h, tabletIP, "") {
		t.Fatal("the phone must be paused by its address and its MAC address, and only the phone")
	}

	_, body := h.do(http.MethodGet, "/api/devices", "")
	if o := deviceIn(t, body, phone)["override"].(map[string]any); o["mode"] != rulefile.ModeBlocked {
		t.Fatalf("override: %v", o)
	}

	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+phone+`","override":{"mode":"kids","minutes":30}}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	expectCode(t, res, "bad_override")

	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+phone+`","override":{"mode":null}}`)
	expectStatus(t, res, http.StatusOK)

	if pausedNow(h, pausePhoneIP, phoneMAC) {
		t.Fatal("resumed, the phone must not be paused")
	}
}

func TestAPauseByKindLeavesTheRouterAndSpikehogOut(t *testing.T) {
	h, ids := pauseNetwork(t)

	res, body := h.do(http.MethodPost, "/api/devices/pause", `{"kind":"phone","minutes":60}`)
	expectStatus(t, res, http.StatusOK)
	if body["devices"] != float64(1) || body["applied"] != true {
		t.Fatalf("pause: %s", res.raw)
	}

	for ip, want := range map[string]bool{pausePhoneIP: true, tabletIP: false, routerIP: false, spikehogIP: false} {
		if pausedNow(h, ip, "") != want {
			t.Errorf("%s: paused %v, want %v", ip, !want, want)
		}
	}

	// the router itself may still be paused on its own, after the UI asked twice
	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+ids[routerIP]+`","override":{"mode":"blocked","minutes":15}}`)
	expectStatus(t, res, http.StatusOK)

	res, body = h.do(http.MethodPost, "/api/devices/pause", `{"kind":"phone","minutes":0}`)
	expectStatus(t, res, http.StatusOK)
	if body["devices"] != float64(2) || pausedNow(h, pausePhoneIP, "") || pausedNow(h, routerIP, "") {
		t.Fatalf("resume: %s", res.raw)
	}
}

func TestAPauseByKindKeepsAKidsDevicesExtraTimeOnResume(t *testing.T) {
	h, ids := pauseNetwork(t)
	kids := ProfileKids
	more := &OverrideChange{Mode: rulefile.ProfileKids, Minutes: 30}
	if _, err := h.ops.devices.Update(ids[tabletIP], DeviceChange{Profile: &kids, Override: more}); err != nil {
		t.Fatal(err)
	}

	res, body := h.do(http.MethodPost, "/api/devices/pause", `{"kind":"tablet","minutes":0}`)
	expectStatus(t, res, http.StatusOK)

	if dev, _ := h.ops.devices.Get(ids[tabletIP]); body["devices"] != float64(0) || dev.Override == nil {
		t.Fatalf("resume ended extra time: %s", res.raw)
	}
}

func TestAPauseByKindNeedsAKindAndALengthInRange(t *testing.T) {
	h, _ := pauseNetwork(t)

	for _, b := range []string{
		`{"kind":"","minutes":30}`, `{"kind":"toaster","minutes":30}`,
		`{"kind":"phone","minutes":-1}`, `{"kind":"phone","minutes":721}`,
	} {
		res, _ := h.do(http.MethodPost, "/api/devices/pause", b)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		expectCode(t, res, "bad_pause")
	}

	if pausedNow(h, pausePhoneIP, "") {
		t.Fatal("a refused pause paused the phone")
	}
}

func TestTheDeviceListMarksTheRouterSpikehogAndTheBrowsersDevice(t *testing.T) {
	h, ids := pauseNetwork(t)

	res, body := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)

	for ip, want := range map[string]any{routerIP: "router", spikehogIP: "spikehog", pausePhoneIP: nil} {
		if got := deviceIn(t, body, ids[ip])["role"]; got != want {
			t.Errorf("%s: role %v, want %v", ip, got, want)
		}
	}

	if _, ok := body["you"]; ok {
		t.Fatalf("the browser's machine (127.0.0.1) is no device here: you %v", body["you"])
	}

	if you := h.getFrom(pausePhoneIP, "/api/devices")["you"]; you != ids[pausePhoneIP] {
		t.Fatalf("you: %v, want the phone %s", you, ids[pausePhoneIP])
	}
}

func TestASiteCheckNamesThePauseAndItsEnd(t *testing.T) {
	h, ids := pauseNetwork(t)

	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+ids[pausePhoneIP]+`","override":{"mode":"blocked","minutes":45}}`)
	expectStatus(t, res, http.StatusOK)

	now := time.Now()
	c := checkSite(t, h, "school.example", ids[pausePhoneIP], now)
	if !c.Blocked || c.Cause != CausePause || c.Until == nil || c.Until.Sub(now) < 44*time.Minute {
		t.Fatalf("check: %+v", c)
	}

	if len(h.blocky.askedAs) != 0 {
		t.Fatalf("Blocky was asked for a paused device: %v", h.blocky.askedAs)
	}
}

func TestABackupKeepsAStandardDevicesPause(t *testing.T) {
	h, ids := pauseNetwork(t)

	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+ids[pausePhoneIP]+`","override":{"mode":"blocked","minutes":30}}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = h.do(http.MethodGet, "/api/backup", "")
	expectStatus(t, res, http.StatusOK)

	dst := loggedIn(t)
	dst.withShippedConfig()
	fakeResolver(t, RulesPathsFor(dst.cfg).Dir)
	res, _ = dst.do(http.MethodPost, "/api/backup", string(res.raw))
	expectStatus(t, res, http.StatusOK)

	if !pausedNow(dst, pausePhoneIP, phoneMAC) {
		t.Fatal("the restored phone must stay paused")
	}
}
