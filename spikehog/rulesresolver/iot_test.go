package rulesresolver

import (
	"testing"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
)

func TestAnIoTDeviceResolvesItsListAndNothingElse(t *testing.T) {
	f := newChainFixture(t, chainSetup{
		profiles: "iot " + kidMAC + " tv\niotallow tv *.netflix.com\n",
		allow:    "shop.example\n",
		lists:    []string{"ads.netflix.com"},
	})

	if resp := f.query(t, kidIP, "www.netflix.com"); resp.RType != model.ResponseTypeRESOLVED {
		t.Fatalf("on its list: %v %s", resp.RType, resp.Reason)
	}

	for _, name := range []string{"samsungads.com", "shop.example"} {
		resp := f.query(t, kidIP, name)
		if resp.Res.Rcode != dns.RcodeNameError || resp.Reason != "BLOCKED (iot: "+name+")" ||
			resp.ReasonLabel != "BLOCKED (iot)" {
			t.Errorf("%s: %s %q; the network's allow rules do not widen an iot list", name,
				dns.RcodeToString[resp.Res.Rcode], resp.Reason)
		}

		if len(f.blocking.clientsFor(name)) != 0 {
			t.Errorf("%s left spikehog", name)
		}
	}

	if resp := f.query(t, kidIP, "ads.netflix.com"); resp.RType != model.ResponseTypeBLOCKED ||
		resp.Reason != "BLOCKED (ads: ads.netflix.com)" {
		t.Fatalf("the network's lists still apply inside the iot list: %s", resp.Reason)
	}

	if resp := f.query(t, adultIP, "samsungads.com"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("other devices are not affected")
	}
}
