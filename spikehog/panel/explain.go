package panel

import (
	"context"
	"slices"
	"strings"
	"time"
)

// explainRecent is how many of a domain's queries an explanation lists.
const explainRecent = 20

// domainExplanation says why a domain is blocked or not, and who asks for it.
type domainExplanation struct {
	Domain     string           `json:"domain"`
	Protection protectionStatus `json:"protection"`
	// Now is how spikehog answers the domain right now, for a device without a profile.
	Now domainAnswer `json:"now"`
	// Rules are the allow and block rules that cover the domain.
	Rules []Rule `json:"rules"`
	// Threat: a threats list blocks the domain now, or blocked it in the last 7 days.
	Threat bool `json:"threat"`
	// Recent are the latest queries for the domain and its subdomains in the last 7 days, newest first.
	Recent []QueryEntry `json:"recent"`
	// Devices are the devices behind those queries (the last MaxQueryLimit of them), busiest first.
	Devices []domainDevice `json:"devices"`
}

type domainAnswer struct {
	Blocked   bool         `json:"blocked"`
	BlockedBy []BlockMatch `json:"blockedBy,omitempty"`
	// ResponseType is Blocky's: RESOLVED, CACHED, BLOCKED, CONDITIONAL, …
	ResponseType string `json:"responseType"`
	Reason       string `json:"reason"`
	Answer       string `json:"answer,omitempty"`
}

type domainDevice struct {
	IP      string `json:"ip"`
	Name    string `json:"name,omitempty"`
	Queries int    `json:"queries"`
	Blocked int    `json:"blocked"`
}

// ExplainDomain resolves domain through Blocky once (Blocky logs that lookup as a query from the panel's
// machine), and adds the rules that cover it and its last 7 days in the journal.
func (o *Ops) ExplainDomain(ctx context.Context, input string) (domainExplanation, error) {
	domain, err := NormalizeDomain(input)
	if err != nil {
		return domainExplanation{}, err
	}

	domain = strings.TrimPrefix(domain, wildcardPrefix)

	st, err := o.Status(ctx)
	if err != nil {
		return domainExplanation{}, err
	}

	res, err := o.blocky.Query(ctx, domain, "")
	if err != nil {
		return domainExplanation{}, &BlockyError{Op: "query", Err: err}
	}

	rules, err := o.ListRules()
	if err != nil {
		return domainExplanation{}, err
	}

	page, err := o.Queries(ctx, QueryFilter{Search: domain, Since: time.Now().Add(-week), Limit: MaxQueryLimit})
	if err != nil {
		return domainExplanation{}, err
	}

	ex := domainExplanation{
		Domain:     domain,
		Protection: st,
		Now: domainAnswer{
			Blocked:      res.ResponseType == blockyBlocked,
			BlockedBy:    parseBlockReason(res.Reason),
			ResponseType: res.ResponseType,
			Reason:       res.Reason,
			Answer:       res.Response,
		},
		Rules: coveringRules(rules.Rules, domain),
	}

	var threatSeen bool

	ex.Recent, ex.Devices, threatSeen = domainJournal(page.Items, domain)
	ex.Threat = byThreats(ex.Now.BlockedBy) || threatSeen

	return ex, nil
}

// domainJournal keeps the entries for domain and its subdomains (the search matches any name containing
// it): the newest explainRecent of them, the devices behind them all, and whether a threats list blocked one.
func domainJournal(entries []QueryEntry, domain string) ([]QueryEntry, []domainDevice, bool) {
	recent := []QueryEntry{}
	threat := false
	byIP := map[string]*domainDevice{}

	for _, e := range entries {
		if !coveredBy(strings.TrimSuffix(e.Domain, "."), domain) {
			continue
		}

		if len(recent) < explainRecent {
			recent = append(recent, e)
		}

		threat = threat || byThreats(e.BlockedBy)

		d := byIP[e.ClientIP]
		if d == nil {
			d = &domainDevice{IP: e.ClientIP, Name: e.DeviceName}
			byIP[e.ClientIP] = d
		}

		d.Queries++
		if e.Status == StatusBlocked {
			d.Blocked++
		}
	}

	devices := make([]domainDevice, 0, len(byIP))
	for _, d := range byIP {
		devices = append(devices, *d)
	}

	slices.SortFunc(devices, func(a, b domainDevice) int {
		if a.Queries != b.Queries {
			return b.Queries - a.Queries
		}

		return strings.Compare(a.IP, b.IP)
	})

	return recent, devices, threat
}

// coveringRules keeps the rules that apply to domain: the same name, or "*.parent" for it or a parent.
func coveringRules(rules []Rule, domain string) []Rule {
	out := []Rule{}

	for _, r := range rules {
		base, wildcard := strings.CutPrefix(r.Domain, wildcardPrefix)
		if r.Domain == domain || wildcard && coveredBy(domain, base) {
			out = append(out, r)
		}
	}

	return out
}

// coveredBy: name is domain or one of its subdomains.
func coveredBy(name, domain string) bool {
	return name == domain || strings.HasSuffix(name, "."+domain)
}

func byThreats(matches []BlockMatch) bool {
	return slices.ContainsFunc(matches, func(m BlockMatch) bool { return m.List == ThreatsGroup })
}
