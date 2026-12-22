package rulesresolver

import (
	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const (
	// ScheduleGroup is the list name the journal shows for a query blocked by a kids device's schedule.
	ScheduleGroup = rulefile.BlockSchedule

	// scheduledTTL caps every answer a scheduled device gets, so a blocked window starts on it within a
	// minute: an answer it cached before would otherwise keep working until it expires.
	scheduledTTL = 60
)

// withShortTTL caps the TTLs of an answer at scheduledTTL, on a copy: the cache may share the message.
func withShortTTL(resp *model.Response) *model.Response {
	if resp == nil || resp.Res == nil {
		return resp
	}

	c := *resp
	c.Res = resp.Res.Copy()

	for _, section := range [][]dns.RR{c.Res.Answer, c.Res.Ns, c.Res.Extra} {
		for _, rr := range section {
			if h := rr.Header(); h.Rrtype != dns.TypeOPT && h.Ttl > scheduledTTL {
				h.Ttl = scheduledTTL
			}
		}
	}

	return &c
}
