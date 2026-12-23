package rulesresolver

import (
	"testing"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
)

func TestAPausedDeviceGetsNoAnswersUntilThePauseEnds(t *testing.T) {
	c := &clock{}
	c.set(at(21, 19, 0))
	until := at(21, 19, 30)
	f := newChainFixture(t, chainSetup{
		profiles: "pause " + strangerIP + " " + itoa(until.Unix()) + "\n", allow: "allowed.example\n", now: c.now,
	})

	resp := f.query(t, strangerIP, "allowed.example")
	if resp.RType != model.ResponseTypeBLOCKED || resp.Res.Rcode != dns.RcodeNameError ||
		resp.ReasonLabel != "BLOCKED (pause)" || resp.Res.Ns[0].Header().Ttl != scheduledTTL {
		t.Fatalf("got %v %s %q", resp.RType, dns.RcodeToString[resp.Res.Rcode], resp.ReasonLabel)
	}

	if len(f.blocking.clientsFor("allowed.example")) != 0 || len(f.below.clientsFor("allowed.example")) != 0 {
		t.Fatal("the query must not leave spikehog")
	}

	if resp := f.query(t, adultIP, "allowed.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("another device is not paused")
	}

	c.set(until)
	if resp := f.query(t, strangerIP, "allowed.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("the pause is over")
	}
}
