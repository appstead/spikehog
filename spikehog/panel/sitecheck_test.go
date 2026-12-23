package panel

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// siteChecker is a harness whose fake Blocky applies the panel's rule files, as rulesresolver does.
func siteChecker(t *testing.T) *harness {
	t.Helper()

	h := loggedIn(t)
	h.withShippedConfig()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)
	h.blocky.rulesDir = RulesPathsFor(h.cfg).Dir

	return h
}

func checkSite(t *testing.T, h *harness, domain, device string, now time.Time) SiteCheck {
	t.Helper()

	c, err := h.ops.CheckSite(t.Context(), domain, device, now)
	if err != nil {
		t.Fatal(err)
	}

	return c
}

func TestASiteAListBlocksIsAllowedByARuleOnTheNextCheck(t *testing.T) {
	h := siteChecker(t)
	h.blocky.blockedNames = map[string]string{"ads.example": "BLOCKED (ads: ads.example)"}

	res, body := h.do(http.MethodGet, "/api/check/site?domain=https://Ads.Example/banner", "")
	expectStatus(t, res, http.StatusOK)
	if body["blocked"] != true || body["cause"] != string(CauseList) || body["device"] != nil {
		t.Fatalf("check: %s", res.raw)
	}

	res, _ = h.do(http.MethodPost, "/api/rules", `{"domain":"ads.example","action":"allow"}`)
	expectStatus(t, res, http.StatusCreated)

	c := checkSite(t, h, "ads.example", "", time.Now())
	if c.Blocked || c.Cause != CauseAllowRule || len(c.Rules) != 1 {
		t.Fatalf("after the allow rule: %+v", c)
	}
}

func TestASiteTheUserBlockedNamesTheRule(t *testing.T) {
	h := siteChecker(t)

	res, _ := h.do(http.MethodPost, "/api/rules", `{"domain":"*.games.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)

	c := checkSite(t, h, "play.games.example", "", time.Now())
	if !c.Blocked || c.Cause != CauseRule || !slices.Equal(c.BlockedBy, []BlockMatch{{List: rulefile.Group, Rule: "*.games.example"}}) {
		t.Fatalf("check: %+v", c)
	}
}

func TestAKidsDeviceIsCheckedWithItsOwnListGroups(t *testing.T) {
	h := siteChecker(t)
	id := newDeviceSeen(t, h)
	kids := ProfileKids
	if _, err := h.ops.devices.Update(id, DeviceChange{Profile: &kids, Categories: &[]string{"social"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ops.syncProfiles(); err != nil {
		t.Fatal(err)
	}
	social := rulefile.CategoryClient("social")
	h.blocky.blockedFor = map[string]map[string]string{social: {"tiktok.com": "BLOCKED (social: tiktok.com)"}}

	c := checkSite(t, h, "tiktok.com", id, time.Now())
	if !c.Blocked || c.Cause != CauseList || c.Device == nil || c.Device.ID != id ||
		!slices.Equal(c.BlockedBy, []BlockMatch{{List: "social", Rule: "tiktok.com"}}) {
		t.Fatalf("for the kids device: %+v", c)
	}
	if !slices.Equal(h.blocky.askedAs, []string{rulefile.KidsClient, social}) {
		t.Fatalf("asked Blocky as %q", h.blocky.askedAs)
	}

	if c := checkSite(t, h, "tiktok.com", "", time.Now()); c.Blocked || c.Cause != CauseNone {
		t.Fatalf("for a device without a profile: %+v", c)
	}
}

func TestBedtimeBlocksAKidsDeviceUntilItEnds(t *testing.T) {
	h := siteChecker(t)
	id := kidsAtBedtime(t, h)
	if _, err := h.ops.syncProfiles(); err != nil {
		t.Fatal(err)
	}
	night := time.Date(2026, 12, 21, 23, 0, 0, 0, time.Local)

	c := checkSite(t, h, "video.example", id, night)
	want := time.Date(2026, 12, 22, 7, 0, 0, 0, time.Local)
	if !c.Blocked || c.Cause != CauseSchedule || c.Until == nil || !c.Until.Equal(want) {
		t.Fatalf("at bedtime: %+v", c)
	}
	if len(h.blocky.askedAs) != 0 {
		t.Fatalf("the schedule decides alone, Blocky was asked as %q", h.blocky.askedAs)
	}

	if c := checkSite(t, h, "www.school.example", id, night); c.Blocked {
		t.Fatalf("the schedule's allow list: %+v", c)
	}
}

func TestAnIoTDeviceIsBlockedOffItsList(t *testing.T) {
	h := siteChecker(t)
	id := newDeviceSeen(t, h)
	list := []string{"*.tv.example"}
	if _, err := h.ops.devices.Update(id, DeviceChange{Profile: iotProfile(), IoTAllow: &list}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ops.syncProfiles(); err != nil {
		t.Fatal(err)
	}

	if c := checkSite(t, h, "tracker.example", id, time.Now()); !c.Blocked || c.Cause != CauseIoT {
		t.Fatalf("off the list: %+v", c)
	}
	if c := checkSite(t, h, "api.tv.example", id, time.Now()); c.Blocked {
		t.Fatalf("on the list: %+v", c)
	}
}

func TestAQuarantinedDeviceWithoutInternetIsToldSo(t *testing.T) {
	h := siteChecker(t)
	id := quarantinedDevice(t, h)

	if c := checkSite(t, h, "example.org", id, time.Now()); !c.Blocked || c.Cause != CauseQuarantine {
		t.Fatalf("check: %+v", c)
	}
}

func TestNothingIsBlockedWhileProtectionIsPaused(t *testing.T) {
	h := siteChecker(t)
	h.blocky.blockedNames = map[string]string{"ads.example": "BLOCKED (ads: ads.example)"}
	h.blocky.enabled = false

	if c := checkSite(t, h, "ads.example", "", time.Now()); c.Blocked || c.Cause != CausePaused {
		t.Fatalf("check: %+v", c)
	}
}

func TestASiteCheckRefusesBadInput(t *testing.T) {
	h := siteChecker(t)

	for _, tc := range []struct{ query, code string }{
		{"domain=not%20a%20domain", "bad_domain"},
		{"domain=com", "too_broad"},
		{"domain=example.org&device=nope", "device_not_found"},
	} {
		res, body := h.do(http.MethodGet, "/api/check/site?"+tc.query, "")
		if body["error"] != tc.code {
			t.Errorf("%s: %d %s", tc.query, res.status, res.raw)
		}
	}
}
