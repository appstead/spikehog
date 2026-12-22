package rulesresolver

import (
	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/0xERR0R/blocky/util"
)

// QuarantineGroup is the list name the journal shows for a query a quarantined device made without internet.
const QuarantineGroup = rulefile.BlockQuarantine

// deviceBlock answers NXDOMAIN to a query the client's own settings block (rulefile.Verdict.Block), for q.
// The reason names the name for an iot device, whose list the user grows from the journal.
func deviceBlock(request *model.Request, q dns.Question, kind string) *model.Response {
	detail := rulefile.ModeBlocked
	if kind == IoTGroup {
		detail = util.ExtractDomain(q)
	}

	resp := model.NewResponseWithReason(request, model.ResponseTypeBLOCKED, "BLOCKED ("+kind+": "+detail+")")
	resp.ReasonLabel = "BLOCKED (" + kind + ")"
	resp.Res.Rcode = dns.RcodeNameError
	resp.Res.Ns = []dns.RR{util.CreateSOAForNegativeResponse(q, scheduledTTL)}

	return resp
}
