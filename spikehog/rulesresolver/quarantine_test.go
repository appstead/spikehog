package rulesresolver

import (
	"slices"
	"testing"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const strangerIP = "192.168.0.99"

func TestANewDeviceIsFilteredFromItsFirstQuery(t *testing.T) {
	f := newChainFixture(t, chainSetup{profiles: "quarantine filter\nknown " + kidMAC + "\nknown " + adultIP + "\n"})

	f.query(t, kidIP, "a.example")
	f.query(t, adultIP, "b.example")
	resp := f.query(t, strangerIP, "c.example")

	for name, want := range map[string][]string{
		"a.example": {"phone"},
		"b.example": {"phone"},
		"c.example": {"phone", rulefile.KidsClient},
	} {
		if got := f.blocking.clientsFor(name); len(got) != 1 || !slices.Equal(got[0], want) {
			t.Errorf("%s: client names %v, want %v", name, got, want)
		}
	}

	if ttl := resp.Res.Answer[0].Header().Ttl; ttl > scheduledTTL {
		t.Errorf("a quarantined device's answer lives %ds; approving it must take effect within a minute", ttl)
	}
}

func TestAQuarantinedDeviceWithoutInternetGetsNoAnswers(t *testing.T) {
	f := newChainFixture(t, chainSetup{profiles: "quarantine block\nknown " + adultIP + "\n", allow: "allowed.example\n"})

	resp := f.query(t, strangerIP, "allowed.example")

	if resp.RType != model.ResponseTypeBLOCKED || resp.Res.Rcode != dns.RcodeNameError ||
		resp.ReasonLabel != "BLOCKED (quarantine)" {
		t.Fatalf("got %v %s %q", resp.RType, dns.RcodeToString[resp.Res.Rcode], resp.ReasonLabel)
	}

	if len(f.blocking.clientsFor("allowed.example")) != 0 || len(f.below.clientsFor("allowed.example")) != 0 {
		t.Fatal("the query must not leave spikehog")
	}

	if resp := f.query(t, adultIP, "allowed.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("a known device is not quarantined")
	}
}
