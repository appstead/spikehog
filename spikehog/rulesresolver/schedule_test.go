package rulesresolver

import (
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
)

// clock is a settable host clock, in UTC: the windows below are on UTC wall time.
type clock struct{ t atomic.Pointer[time.Time] }

func (c *clock) set(t time.Time) { c.t.Store(&t) }
func (c *clock) now() time.Time  { return *c.t.Load() }
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC)
}

// 21 December 2026 is a Monday.
const bedtimeProfiles = "kids " + kidMAC + " d1\n" +
	"schedule d1 sun,mon,tue,wed,thu 22:00-07:00\n" +
	"allow d1 *.school.example\n"

func scheduledFixture(t *testing.T, profiles string, c *clock) *chainFixture {
	t.Helper()

	return newChainFixture(t, chainSetup{profiles: profiles, lists: []string{"adult.example"}, now: c.now})
}

func TestAKidsDeviceResolvesNothingInsideItsBlockedWindow(t *testing.T) {
	c := &clock{}
	c.set(at(21, 23, 0))
	f := scheduledFixture(t, bedtimeProfiles, c)

	resp := f.query(t, kidIP, "video.example")

	if resp.RType != model.ResponseTypeBLOCKED || resp.Res.Rcode != dns.RcodeNameError ||
		resp.ReasonLabel != "BLOCKED (schedule)" {
		t.Fatalf("got %v %v %q", resp.RType, dns.RcodeToString[resp.Res.Rcode], resp.ReasonLabel)
	}
	if len(f.blocking.clientsFor("video.example")) != 0 {
		t.Fatal("a blocked window answers without asking further down the chain")
	}

	if resp := f.query(t, adultIP, "video.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("another device is not affected")
	}
}

func TestTheAllowListStaysReachableAsKidsInsideABlockedWindow(t *testing.T) {
	c := &clock{}
	c.set(at(22, 6, 30))
	f := scheduledFixture(t, bedtimeProfiles, c)

	resp := f.query(t, kidIP, "www.school.example")

	if resp.RType == model.ResponseTypeBLOCKED {
		t.Fatalf("an allowed name resolves: %q", resp.Reason)
	}
	if got := f.blocking.clientsFor("www.school.example"); len(got) != 1 || got[0][len(got[0])-1] != "spikehog-kids" {
		t.Fatalf("it is still filtered as kids: %v", got)
	}
}

func TestOutsideItsWindowsAKidsDeviceGetsTheKidsProfile(t *testing.T) {
	c := &clock{}
	c.set(at(22, 7, 0))
	f := scheduledFixture(t, bedtimeProfiles, c)

	if resp := f.query(t, kidIP, "video.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatalf("07:00 is outside 22:00-07:00: %q", resp.Reason)
	}
	if resp := f.query(t, kidIP, "adult.example"); resp.RType != model.ResponseTypeBLOCKED {
		t.Fatal("the kids lists still apply")
	}

	c.set(at(26, 23, 0)) // Saturday night is not in the days
	if resp := f.query(t, kidIP, "video.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("no window on Saturday")
	}
}

func TestAnOverrideEndsByItself(t *testing.T) {
	c := &clock{}
	c.set(at(21, 22, 10))
	until := at(21, 22, 40)
	f := scheduledFixture(t, bedtimeProfiles+"override d1 kids "+itoa(until.Unix())+"\n", c)

	if resp := f.query(t, kidIP, "video.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("30 more minutes: no block yet")
	}

	c.set(until)
	if resp := f.query(t, kidIP, "video.example"); resp.Res.Rcode != dns.RcodeNameError {
		t.Fatal("the override is over, the window blocks again")
	}
}

func TestAScheduledDeviceGetsShortLivedAnswers(t *testing.T) {
	c := &clock{}
	c.set(at(21, 12, 0))
	f := scheduledFixture(t, bedtimeProfiles, c)

	resp := f.query(t, kidIP, "video.example")
	if ttl := resp.Res.Answer[0].Header().Ttl; ttl != scheduledTTL {
		t.Fatalf("TTL = %d, want %d so the next window starts on time", ttl, scheduledTTL)
	}

	if resp := f.query(t, adultIP, "video.example"); resp.Res.Answer[0].Header().Ttl != 300 {
		t.Fatal("other devices keep their TTLs")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
