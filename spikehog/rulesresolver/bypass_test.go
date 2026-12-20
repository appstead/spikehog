package rulesresolver

import (
	"testing"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
)

func TestCanaryDomainsAnswerNXDOMAINForEveryClient(t *testing.T) {
	for _, name := range []string{"use-application-dns.net", "mask.icloud.com", "mask-h2.icloud.com", "MASK.icloud.com"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "use-application-dns.net\n", "")

			resp := f.query(t, name)

			if resp.Res.Rcode != dns.RcodeNameError || len(resp.Res.Answer) != 0 {
				t.Fatalf("a canary must be NXDOMAIN whatever blockType says, got %v", resp.Res)
			}
			if resp.RType != model.ResponseTypeBLOCKED || resp.ReasonLabel != "BLOCKED (bypass)" {
				t.Fatalf("the journal must name the bypass group: %v %q", resp.RType, resp.ReasonLabel)
			}
			if f.blocking.calls.Load() != 0 || f.next.calls.Load() != 0 {
				t.Fatal("a canary must not go further down the chain, even when allowed")
			}
		})
	}
}

func TestCanaryIsAnsweredWhileBlockingIsPaused(t *testing.T) {
	f := newFixture(t, "", "")
	f.enabled.Store(false)

	if resp := f.query(t, "use-application-dns.net"); resp.Res.Rcode != dns.RcodeNameError {
		t.Fatalf("a pause must not switch Firefox's DNS-over-HTTPS back on, got %v", resp.Res)
	}
}

func TestOnlyTheCanaryNamesThemselvesAreAnswered(t *testing.T) {
	f := newFixture(t, "", "")

	for _, name := range []string{"www.use-application-dns.net", "icloud.com", "p1.mask.icloud.com.example"} {
		if resp := f.query(t, name); resp.Reason != "blocking" {
			t.Errorf("%s: got %q, want it passed on", name, resp.Reason)
		}
	}
}

func TestBrowserCheckNamesStayLocal(t *testing.T) {
	f := newFixture(t, "", "")

	resp := f.query(t, "0123456789abcdef.spikehog-check.internal")

	if resp.Res.Rcode != dns.RcodeNameError || resp.RType != model.ResponseTypeSPECIAL {
		t.Fatalf("got %v %v", resp.RType, resp.Res)
	}
	if f.blocking.calls.Load() != 0 {
		t.Fatal("the probe must never reach an upstream")
	}
	if resp := f.query(t, "spikehog-check.internal.example"); resp.Reason != "blocking" {
		t.Fatalf("a look-alike name is passed on, got %q", resp.Reason)
	}
}
