package rulesresolver

import (
	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/0xERR0R/blocky/util"
)

// QuarantineGroup is the list name the journal shows for a query a quarantined device made without internet.
const QuarantineGroup = "quarantine"

// quarantineBlock answers NXDOMAIN to a quarantined device without internet.
func quarantineBlock(request *model.Request) *model.Response {
	resp := model.NewResponseWithReason(request, model.ResponseTypeBLOCKED,
		"BLOCKED ("+QuarantineGroup+": "+rulefile.ModeBlocked+")")
	resp.ReasonLabel = "BLOCKED (" + QuarantineGroup + ")"
	resp.Res.Rcode = dns.RcodeNameError

	if len(request.Req.Question) > 0 {
		resp.Res.Ns = []dns.RR{util.CreateSOAForNegativeResponse(request.Req.Question[0], scheduledTTL)}
	}

	return resp
}

// clientNames are the client names that give a client its list groups: a kids device's and its
// categories', or the kids ones for a quarantined device.
func clientNames(client rulefile.Client) []string {
	switch client.Profile {
	case rulefile.ProfileKids:
		names := make([]string, 0, 1+len(client.Categories))
		names = append(names, rulefile.KidsClient)

		for _, c := range client.Categories {
			names = append(names, rulefile.CategoryClient(c))
		}

		return names
	case rulefile.ProfileQuarantine:
		return []string{rulefile.KidsClient}
	default:
		return nil
	}
}
