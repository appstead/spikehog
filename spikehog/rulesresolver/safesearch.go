package rulesresolver

import (
	"context"
	"strings"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/util"
)

// safeSearchTTL is the TTL of the CNAME a kids device gets; short, so leaving the profile works soon.
const safeSearchTTL = 300

// safeSearchHost maps a search engine's name to the name its owner provides for forcing safe search
// over DNS (Google: "Lock SafeSearch"; YouTube: Restricted Mode network settings; Bing; DuckDuckGo).
func safeSearchHost(name string) (string, bool) {
	switch name {
	case "www.youtube.com", "m.youtube.com", "youtubei.googleapis.com", "youtube.googleapis.com",
		"www.youtube-nocookie.com":
		return "restrict.youtube.com", true
	case "www.bing.com", "bing.com":
		return "strict.bing.com", true
	case "duckduckgo.com", "www.duckduckgo.com", "start.duckduckgo.com":
		return "safe.duckduckgo.com", true
	}

	return "", false
}

const googleSafe = "forcesafesearch.google.com"

// safeSearchTarget returns the safe-search name for a search engine's name (lower case, no trailing dot).
func safeSearchTarget(name string) (string, bool) {
	if target, ok := safeSearchHost(name); ok {
		return target, true
	}

	if isGoogleSearch(name) {
		return googleSafe, true
	}

	return "", false
}

// isGoogleSearch matches Google's search domains: google.<tld> and www.google.<tld>, where the tld is
// one or two short labels (google.com, google.com.ua, google.co.uk), but not mail.google.com.
func isGoogleSearch(name string) bool {
	labels := strings.Split(strings.TrimPrefix(name, "www."), ".")

	const minLabels, maxLabels, maxTLDLabel = 2, 3, 3

	if len(labels) < minLabels || len(labels) > maxLabels || labels[0] != "google" {
		return false
	}

	for _, l := range labels[1:] {
		if len(l) < 2 || len(l) > maxTLDLabel {
			return false
		}
	}

	return true
}

// safeSearch answers q with a CNAME to target and target's own answer, resolved for the same client.
func (r *Resolver) safeSearch(ctx context.Context, request *model.Request, q dns.Question,
	target string,
) (*model.Response, error) {
	resp, err := r.GetNext().Resolve(ctx, withQuestion(request, target, q.Qtype))
	if err != nil {
		return nil, err
	}

	msg := new(dns.Msg)
	msg.SetReply(request.Req)
	msg.Rcode = resp.Res.Rcode
	msg.Answer = append([]dns.RR{&dns.CNAME{
		Hdr:    dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: safeSearchTTL},
		Target: dns.Fqdn(target),
	}}, resp.Res.Answer...)

	reason := "SAFESEARCH (" + util.ExtractDomainOnly(target) + ")"
	if resp.RType == model.ResponseTypeBLOCKED {
		reason = resp.Reason
	}

	return &model.Response{Res: msg, RType: resp.RType, Reason: reason}, nil
}
