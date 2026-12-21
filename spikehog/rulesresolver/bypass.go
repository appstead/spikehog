package rulesresolver

import (
	"strings"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/0xERR0R/blocky/util"
)

// BypassGroup is the list name the journal shows for an answered canary domain.
const BypassGroup = "bypass"

// canaryTTL keeps a canary answer short-lived, like a blocked one.
const canaryTTL = 60

// isCanary reports the names whose negative answer tells a browser or an OS that this network filters
// DNS, so it must not go around it: Firefox turns its default DNS-over-HTTPS off
// (support.mozilla.org/kb/canary-domain-use-application-dnsnet), Apple devices turn iCloud Private Relay
// off for this network (developer.apple.com/support/prepare-your-network-for-icloud-private-relay).
func isCanary(name string) bool {
	switch name {
	case "use-application-dns.net", "mask.icloud.com", "mask-h2.icloud.com":
		return true
	}

	return false
}

// isBrowserCheck reports a name under rulefile.BrowserCheckDomain: the setup check's probe, answered here
// so that it never leaves the network.
func isBrowserCheck(name string) bool {
	return strings.HasSuffix(name, "."+rulefile.BrowserCheckDomain) || name == rulefile.BrowserCheckDomain
}

// answerLocal answers the canary domains and the setup check's probe with NXDOMAIN, for every client and
// whether blocking is paused or not; nil means the query is for another name.
func answerLocal(request *model.Request) *model.Response {
	if len(request.Req.Question) != 1 {
		return nil
	}

	q := request.Req.Question[0]
	name := util.ExtractDomain(q)

	var resp *model.Response

	switch {
	case isCanary(name):
		resp = model.NewResponseWithReason(request, model.ResponseTypeBLOCKED,
			"BLOCKED ("+BypassGroup+": "+name+")")
		resp.ReasonLabel = "BLOCKED (" + BypassGroup + ")"
	case isBrowserCheck(name):
		resp = model.NewResponseWithReason(request, model.ResponseTypeSPECIAL, "SPIKEHOG CHECK")
	default:
		return nil
	}

	resp.Res.Rcode = dns.RcodeNameError
	resp.Res.Ns = []dns.RR{util.CreateSOAForNegativeResponse(q, canaryTTL)}

	return resp
}
