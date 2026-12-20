package rulesresolver

import (
	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/0xERR0R/blocky/util"
)

// IoTGroup is the list name the journal shows for a query an iot device made for a name off its list.
const IoTGroup = "iot"

// iotBlock answers NXDOMAIN to an iot device asking for a name off its list, or returns nil when its list
// covers every name asked.
func iotBlock(request *model.Request, client rulefile.Client) *model.Response {
	for _, q := range request.Req.Question {
		name := util.ExtractDomain(q)
		if _, ok := client.IoTAllows(name); ok {
			continue
		}

		resp := model.NewResponseWithReason(request, model.ResponseTypeBLOCKED, "BLOCKED ("+IoTGroup+": "+name+")")
		resp.ReasonLabel = "BLOCKED (" + IoTGroup + ")"
		resp.Res.Rcode = dns.RcodeNameError
		resp.Res.Ns = []dns.RR{util.CreateSOAForNegativeResponse(q, scheduledTTL)}

		return resp
	}

	return nil
}
