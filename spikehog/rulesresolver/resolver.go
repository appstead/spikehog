// Package rulesresolver applies the web panel's allow and block rules inside Blocky's resolver chain,
// right above the blocking resolver. It reloads the rule files by itself when they change, so a rule
// works within a second without reloading Blocky's lists (which re-checks every remote list).
package rulesresolver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/sirupsen/logrus"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/log"
	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/resolver"
	"github.com/0xERR0R/blocky/spikehog/neigh"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/0xERR0R/blocky/util"
)

const (
	resolverType = "spikehog_rules"
	pollInterval = time.Second
)

type ruleSets struct {
	allow, deny rulefile.Set
	profiles    rulefile.Profiles
}

// fileStamp tells file versions apart. The panel replaces a file by renaming a new one over it, so the
// inode changes even when two same-size writes land within one mtime tick.
type fileStamp struct {
	modTime time.Time
	size    int64
	inode   uint64
}

// Resolver answers queries for the user's blocked names itself and sends queries for allowed names past
// Blocky's lists. Queries from a kids device get the kids client groups and safe search, and none but its
// schedule's allow list inside a blocked window of its schedule (schedule.go). Everything else
// goes on unchanged. While blocking is paused it answers only the canary domains (bypass.go).
type Resolver struct {
	resolver.NextResolver

	enabled func() bool
	bypass  func() resolver.Resolver
	block   func(dns.Question, *dns.Msg)
	mac     func(net.IP) string
	// now reads the host's clock; schedules are on its wall time
	now func() time.Time
	dir string
	log *logrus.Entry

	rules atomic.Pointer[ruleSets]
	// owned by reload: the files' state when last loaded (allow, deny, profiles), and the read error
	// already reported, so a file that stays unreadable is reported once and not on every poll
	loaded  bool
	stamps  [3]fileStamp
	readErr string
}

// New creates the resolver for the rule files in rulefile.Dir and starts watching them until ctx ends.
// blocking must be the next resolver in the chain: allowed names skip it, and its pause applies here too.
func New(ctx context.Context, cfg config.Blocking, blocking *resolver.BlockingResolver) *Resolver {
	logger := log.PrefixedLog(resolverType)

	macs := neigh.NewCache()
	macs.Failed = func(err error) {
		logger.WithError(err).Warn("cannot read the neighbour table; device profiles follow IP addresses only")
	}

	return newResolver(ctx, options{
		dir:     rulefile.Dir(),
		poll:    pollInterval,
		block:   blockAnswer(cfg),
		enabled: func() bool { return blocking.BlockingStatus().Enabled },
		bypass:  blocking.GetNext,
		mac:     macs.MAC,
		log:     logger,
	})
}

type options struct {
	now     func() time.Time
	dir     string
	poll    time.Duration
	block   func(dns.Question, *dns.Msg)
	enabled func() bool
	bypass  func() resolver.Resolver
	mac     func(net.IP) string
	log     *logrus.Entry
}

func newResolver(ctx context.Context, o options) *Resolver {
	if o.log == nil {
		o.log = log.PrefixedLog(resolverType)
	}

	if o.now == nil {
		o.now = time.Now
	}

	r := &Resolver{
		enabled: o.enabled, bypass: o.bypass, block: o.block, mac: o.mac, now: o.now, dir: o.dir, log: o.log,
	}
	r.rules.Store(&ruleSets{})
	r.reload()

	go r.watch(ctx, o.poll)

	return r
}

// Type implements resolver.Resolver.
func (r *Resolver) Type() string { return resolverType }

// String implements fmt.Stringer.
func (r *Resolver) String() string { return resolverType }

// IsEnabled implements config.Configurable.
func (r *Resolver) IsEnabled() bool { return true }

// LogConfig implements config.Configurable.
func (r *Resolver) LogConfig(logger *logrus.Entry) {
	rules := r.rules.Load()
	logger.Infof("dir = %s, allow = %d, block = %d, profiles = %d", r.dir, rules.allow.Len(), rules.deny.Len(),
		rules.profiles.Len())
}

// Resolve implements resolver.Resolver.
func (r *Resolver) Resolve(ctx context.Context, request *model.Request) (*model.Response, error) {
	if resp := answerLocal(request); resp != nil {
		return resp, nil
	}

	if !r.enabled() {
		return r.GetNext().Resolve(ctx, request)
	}

	rules := r.rules.Load()

	var client rulefile.Client
	if rules.profiles.Active() {
		client = rules.profiles.Client(r.mac(request.ClientIP), neigh.Key(request.ClientIP))
	}

	verdict, blocked := decide(request, client, r.now())
	if blocked != nil {
		return deviceBlock(request, *blocked, verdict.Block), nil
	}

	resp, err := r.resolve(ctx, request, rules, verdict)
	if verdict.ShortTTL {
		return withShortTTL(resp), err
	}

	return resp, err
}

// decide is the client's verdict on the request (rulefile.Client.Decide): on the first question its
// settings block, else on the last one asked; blocked is that question, or nil.
func decide(request *model.Request, client rulefile.Client, now time.Time) (rulefile.Verdict, *dns.Question) {
	var v rulefile.Verdict

	for i, q := range request.Req.Question {
		v = client.Decide(util.ExtractDomain(q), now)
		if v.Block != "" {
			return v, &request.Req.Question[i]
		}
	}

	return v, nil
}

// resolve applies the user's rules, the client names of the verdict, and safe search when it says so.
func (r *Resolver) resolve(ctx context.Context, request *model.Request, rules *ruleSets,
	verdict rulefile.Verdict,
) (*model.Response, error) {
	if len(verdict.ClientNames) > 0 {
		request = withClientNames(request, verdict.ClientNames...)
	}

	allowed := false

	for _, q := range request.Req.Question {
		domain := util.ExtractDomain(q)

		if _, ok := rules.allow.Match(domain); ok {
			allowed = true

			continue
		}

		if rule, ok := rules.deny.Match(domain); ok {
			return r.blocked(request, q, "", rule), nil
		}
	}

	// safe search comes before the allow rules: allowing google.com must not switch it off for children
	if verdict.SafeSearch && len(request.Req.Question) == 1 {
		q := request.Req.Question[0]
		if target, ok := safeSearchTarget(util.ExtractDomain(q)); ok {
			return r.safeSearch(ctx, request, q, target)
		}
	}

	if allowed {
		return r.bypass().Resolve(ctx, request)
	}

	resp, err := r.GetNext().Resolve(ctx, request)
	if err != nil || resp == nil || resp.Res == nil {
		return resp, err
	}

	if resp.RType == model.ResponseTypeBLOCKED && strings.HasPrefix(resp.Reason, blockedCNAME) &&
		rules.allow.Len() > 0 {
		if plain := r.allowedThroughCNAME(ctx, request, rules.allow); plain != nil {
			resp = plain
		}
	}

	return r.checkCNAMEs(request, resp, rules), nil
}

// blockedCNAME starts the reason of Blocky's blocking resolver for a list hit on a CNAME target.
const blockedCNAME = "BLOCKED CNAME"

// checkCNAMEs blocks an answer whose CNAME chain leads to a name the user blocked (CNAME cloaking). It
// follows Blocky's own check: a target the user allowed is skipped, a blocked one blocks the query.
func (r *Resolver) checkCNAMEs(request *model.Request, resp *model.Response, rules *ruleSets) *model.Response {
	if rules.deny.Len() == 0 || resp.RType == model.ResponseTypeBLOCKED {
		return resp
	}

	for _, target := range cnameTargets(resp.Res) {
		if _, ok := rules.allow.Match(target); ok {
			continue
		}

		if rule, ok := rules.deny.Match(target); ok {
			return r.blocked(request, request.Req.Question[0], "CNAME", rule)
		}
	}

	return resp
}

// allowedThroughCNAME answers a query Blocky's lists blocked for a CNAME target when the user allowed a
// target in the chain and Blocky's lists block none of the other targets by name. Otherwise it gives nil
// and Blocky's answer stands.
func (r *Resolver) allowedThroughCNAME(ctx context.Context, request *model.Request,
	allow rulefile.Set,
) *model.Response {
	plain, err := r.bypass().Resolve(ctx, request)
	if err != nil || plain == nil || plain.Res == nil {
		return nil
	}

	allowedAny := false

	var others []string

	for _, target := range cnameTargets(plain.Res) {
		if _, ok := allow.Match(target); ok {
			allowedAny = true
		} else {
			others = append(others, target)
		}
	}

	if !allowedAny {
		return nil
	}

	for _, target := range others {
		if r.listsBlockName(ctx, request, target) {
			return nil
		}
	}

	return plain
}

// listsBlockName asks Blocky's blocking resolver whether its lists block name itself for this client.
// An error counts as blocked, so a failure keeps Blocky's block.
func (r *Resolver) listsBlockName(ctx context.Context, request *model.Request, name string) bool {
	resp, err := r.GetNext().Resolve(ctx, withQuestion(request, name, dns.TypeA))
	if err != nil || resp == nil {
		return true
	}

	return resp.RType == model.ResponseTypeBLOCKED && !strings.HasPrefix(resp.Reason, blockedCNAME) &&
		!strings.HasPrefix(resp.Reason, "BLOCKED IP")
}

func cnameTargets(msg *dns.Msg) []string {
	var out []string

	for _, rr := range msg.Answer {
		if cname, ok := rr.(*dns.CNAME); ok {
			out = append(out, util.ExtractDomainOnly(cname.Target))
		}
	}

	return out
}

// withClientNames returns a copy of request with more client names. The query log above this
// resolver keeps the original, so the journal shows the device's real name.
func withClientNames(request *model.Request, names ...string) *model.Request {
	c := *request
	c.ClientNames = append(slices.Clone(request.ClientNames), names...)

	return &c
}

// withQuestion returns a copy of request for another name, from the same client.
func withQuestion(request *model.Request, name string, qtype uint16) *model.Request {
	c := *request
	c.Req = new(dns.Msg)
	c.Req.SetQuestion(dns.Fqdn(name), qtype)

	return &c
}

// blocked answers like Blocky's blocking resolver: reason "BLOCKED[ kind] (mine: rule)".
func (r *Resolver) blocked(request *model.Request, q dns.Question, kind, rule string) *model.Response {
	prefix := "BLOCKED"
	if kind != "" {
		prefix += " " + kind
	}

	resp := model.NewResponseWithReason(request, model.ResponseTypeBLOCKED,
		fmt.Sprintf("%s (%s: %s)", prefix, rulefile.Group, rule))
	resp.ReasonLabel = fmt.Sprintf("%s (%s)", prefix, rulefile.Group)
	r.block(q, resp.Res)

	return resp
}

func (r *Resolver) watch(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reload()
		}
	}
}

// reload reads the rule files when any changed on disk, then records the version it uses.
func (r *Resolver) reload() {
	paths := [3]string{
		filepath.Join(r.dir, rulefile.AllowFile),
		filepath.Join(r.dir, rulefile.DenyFile),
		filepath.Join(r.dir, rulefile.ProfilesFile),
	}

	stamps := [3]fileStamp{stamp(paths[0]), stamp(paths[1]), stamp(paths[2])}
	if r.loaded && stamps == r.stamps {
		return
	}

	allow, errA := readOptional(paths[0])
	deny, errD := readOptional(paths[1])
	profiles, errP := readOptional(paths[2])
	if err := errors.Join(errA, errD, errP); err != nil {
		if msg := err.Error(); msg != r.readErr {
			r.log.WithError(err).Warn("cannot read the rule files, keeping the current rules")
			r.readErr = msg
		}

		return
	}

	if r.readErr != "" {
		r.log.Info("the rule files can be read again")
		r.readErr = ""
	}

	r.rules.Store(&ruleSets{
		allow: rulefile.Parse(allow), deny: rulefile.Parse(deny), profiles: rulefile.ParseProfiles(profiles),
	})
	r.loaded, r.stamps = true, stamps

	if _, err := os.Stat(r.dir); err != nil {
		return // no rules directory (Blocky outside spikehog's image): nothing to report to
	}

	if err := rulefile.WriteApplied(r.dir, rulefile.Version(allow, deny, profiles)); err != nil {
		r.log.WithError(err).Warn("cannot record the applied rules version")
	}
}

func stamp(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}

	return fileStamp{modTime: info.ModTime(), size: info.Size(), inode: inode(info)}
}

func readOptional(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return raw, err
}

// blockAnswer mirrors the answers of Blocky's block handlers (resolver/blocking_resolver.go) for
// blocking.blockType, so a name the user blocked looks the same as one from a blocklist.
func blockAnswer(cfg config.Blocking) func(dns.Question, *dns.Msg) {
	ttl := cfg.BlockTTL.SecondsU32()

	zeroIP := func(q dns.Question, resp *dns.Msg) {
		var ip net.IP

		switch q.Qtype {
		case dns.TypeA:
			ip = net.IPv4zero
		case dns.TypeAAAA:
			ip = net.IPv6zero
		default:
			resp.Rcode = dns.RcodeNameError

			return
		}

		rr, _ := util.CreateAnswerFromQuestion(q, ip, ttl)
		resp.Answer = append(resp.Answer, rr)
	}

	switch strings.ToLower(cfg.BlockType) {
	case "nxdomain":
		return func(q dns.Question, resp *dns.Msg) {
			resp.Rcode = dns.RcodeNameError
			resp.Ns = []dns.RR{util.CreateSOAForNegativeResponse(q, ttl)}
		}
	case "refused":
		return func(_ dns.Question, resp *dns.Msg) { resp.Rcode = dns.RcodeRefused }
	case "zeroip":
		return zeroIP
	}

	var ips []net.IP

	for part := range strings.SplitSeq(cfg.BlockType, ",") {
		if ip := net.ParseIP(strings.TrimSpace(part)); ip != nil {
			ips = append(ips, ip)
		}
	}

	// Blocky refuses to start with any other blockType, so only an IP list reaches this point
	return func(q dns.Question, resp *dns.Msg) {
		for _, ip := range ips {
			if (q.Qtype == dns.TypeAAAA && ip.To4() == nil) || (q.Qtype == dns.TypeA && ip.To4() != nil) {
				rr, _ := util.CreateAnswerFromQuestion(q, ip, ttl)
				resp.Answer = append(resp.Answer, rr)
			}
		}

		if len(resp.Answer) == 0 {
			zeroIP(q, resp)
		}
	}
}
