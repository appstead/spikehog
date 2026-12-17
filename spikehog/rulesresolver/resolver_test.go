package rulesresolver

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/sirupsen/logrus"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/resolver"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
	"github.com/0xERR0R/blocky/util"
)

// stub is a resolver that answers RESOLVED and counts its queries. With cname set it answers like
// an upstream that follows a CNAME: "<query> CNAME <cname>" plus an address for the target.
type stub struct {
	name  string
	cname string
	calls atomic.Int32
}

func (s *stub) Type() string              { return s.name }
func (s *stub) String() string            { return s.name }
func (s *stub) IsEnabled() bool           { return true }
func (s *stub) LogConfig(_ *logrus.Entry) {}
func (s *stub) Resolve(_ context.Context, req *model.Request) (*model.Response, error) {
	s.calls.Add(1)

	resp := model.NewResponseWithReason(req, model.ResponseTypeRESOLVED, s.name)
	if s.cname != "" {
		q := req.Req.Question[0]
		resp.Res.Answer = []dns.RR{
			&dns.CNAME{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 300},
				Target: dns.Fqdn(s.cname)},
			&dns.A{Hdr: dns.RR_Header{Name: dns.Fqdn(s.cname), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
				A: net.ParseIP("203.0.113.7")},
		}
	}

	return resp, nil
}

type fixture struct {
	r              *Resolver
	dir            string
	blocking, next *stub
	enabled        atomic.Bool
}

func newFixture(t *testing.T, allow, deny string) *fixture {
	t.Helper()

	f := &fixture{dir: t.TempDir(), blocking: &stub{name: "blocking"}, next: &stub{name: "after-blocking"}}
	f.enabled.Store(true)
	f.write(t, allow, deny)

	f.r = newResolver(t.Context(), options{
		dir:     f.dir,
		poll:    5 * time.Millisecond,
		block:   blockAnswer(config.Blocking{BlockType: "zeroIp", BlockTTL: config.Duration(time.Minute)}),
		enabled: f.enabled.Load,
		bypass:  func() resolver.Resolver { return f.next },
	})
	f.r.Next(f.blocking)

	return f
}

func (f *fixture) write(t *testing.T, allow, deny string) {
	t.Helper()

	for name, content := range map[string]string{rulefile.AllowFile: allow, rulefile.DenyFile: deny} {
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *fixture) query(t *testing.T, name string) *model.Response {
	t.Helper()

	req := &model.Request{Req: util.NewMsgWithQuestion(name, dns.Type(dns.TypeA)), ClientIP: net.ParseIP("192.168.0.10")}

	resp, err := f.r.Resolve(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}

	return resp
}

func TestBlockedNameIsAnsweredLikeABlocklistHit(t *testing.T) {
	f := newFixture(t, "", "*.tracker.example\n")

	resp := f.query(t, "a.tracker.example")

	if resp.RType != model.ResponseTypeBLOCKED || resp.Reason != "BLOCKED (mine: *.tracker.example)" ||
		resp.ReasonLabel != "BLOCKED (mine)" {
		t.Fatalf("got %v %q %q", resp.RType, resp.Reason, resp.ReasonLabel)
	}

	a, ok := resp.Res.Answer[0].(*dns.A)
	if !ok || !a.A.Equal(net.IPv4zero) || a.Hdr.Ttl != 60 {
		t.Fatalf("answer %v", resp.Res.Answer)
	}
	if f.blocking.calls.Load() != 0 || f.next.calls.Load() != 0 {
		t.Fatal("a blocked name must not go further down the chain")
	}
}

func TestAllowedNameSkipsBlockysLists(t *testing.T) {
	f := newFixture(t, "ads.example.com\n", "ads.example.com\n")

	if resp := f.query(t, "ads.example.com"); resp.Reason != "after-blocking" {
		t.Fatalf("an allowed name goes past the blocking resolver, got %q", resp.Reason)
	}
	if f.blocking.calls.Load() != 0 {
		t.Fatal("the blocking resolver must not see an allowed name")
	}
}

func TestOtherNamesAndPausedBlockingPassThrough(t *testing.T) {
	f := newFixture(t, "ok.example\n", "ads.example.com\n")

	if resp := f.query(t, "other.example"); resp.Reason != "blocking" {
		t.Fatalf("got %q", resp.Reason)
	}

	f.enabled.Store(false)

	for _, name := range []string{"ads.example.com", "ok.example"} {
		if resp := f.query(t, name); resp.Reason != "blocking" {
			t.Fatalf("%s while paused: got %q", name, resp.Reason)
		}
	}
}

func TestRuleChangesApplyWithoutAReloadAndAreReported(t *testing.T) {
	f := newFixture(t, "", "")

	if resp := f.query(t, "new.example"); resp.RType == model.ResponseTypeBLOCKED {
		t.Fatal("not blocked yet")
	}

	deny := rulefile.Render([]string{"new.example"})
	allow := rulefile.Render(nil)
	f.write(t, string(allow), string(deny))
	want := rulefile.Version(allow, deny, nil)

	deadline := time.Now().Add(5 * time.Second)
	for {
		if v, _ := rulefile.ReadApplied(f.dir); v == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the resolver did not report the new version")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if resp := f.query(t, "new.example"); resp.RType != model.ResponseTypeBLOCKED {
		t.Fatal("the reported version must already be in use")
	}
}

func TestWithoutARulesDirectoryNothingIsWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	next := &stub{name: "blocking"}

	r := newResolver(t.Context(), options{
		dir: dir, poll: time.Hour, block: blockAnswer(config.Blocking{BlockType: "zeroIp"}),
		enabled: func() bool { return true }, bypass: func() resolver.Resolver { return next },
	})
	r.Next(next)

	req := &model.Request{Req: util.NewMsgWithQuestion("a.example", dns.Type(dns.TypeA))}
	if resp, err := r.Resolve(t.Context(), req); err != nil || resp.Reason != "blocking" {
		t.Fatalf("got %v %v", resp, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("Blocky outside spikehog's image must not get a rules directory")
	}
}

func TestBlockAnswerFollowsBlockType(t *testing.T) {
	q := func(qtype uint16) dns.Question {
		return dns.Question{Name: "a.example.", Qtype: qtype, Qclass: dns.ClassINET}
	}
	answer := func(blockType string, qtype uint16) *dns.Msg {
		msg := new(dns.Msg)
		blockAnswer(config.Blocking{BlockType: blockType, BlockTTL: config.Duration(time.Minute)})(q(qtype), msg)

		return msg
	}

	if m := answer("zeroIp", dns.TypeAAAA); m.Answer[0].(*dns.AAAA).AAAA.String() != "::" {
		t.Errorf("zeroIp AAAA: %v", m)
	}
	if m := answer("ZEROIP", dns.TypeMX); m.Rcode != dns.RcodeNameError {
		t.Errorf("zeroIp MX: %v", m)
	}
	if m := answer("nxDomain", dns.TypeA); m.Rcode != dns.RcodeNameError || len(m.Ns) != 1 {
		t.Errorf("nxDomain: %v", m)
	}
	if m := answer("refused", dns.TypeA); m.Rcode != dns.RcodeRefused {
		t.Errorf("refused: %v", m)
	}
	if m := answer("10.0.0.9, fd00::9", dns.TypeA); m.Answer[0].(*dns.A).A.String() != "10.0.0.9" || len(m.Answer) != 1 {
		t.Errorf("custom IPs A: %v", m)
	}
	if m := answer("10.0.0.9", dns.TypeAAAA); m.Answer[0].(*dns.AAAA).AAAA.String() != "::" {
		t.Errorf("custom IPs without IPv6 fall back to zero IP: %v", m)
	}
}

func TestBlockedNameBehindACNAMEIsBlocked(t *testing.T) {
	f := newFixture(t, "", "*.tracker.example\n")
	f.blocking.cname = "metrics.tracker.example"

	resp := f.query(t, "stats.shop.example")
	if resp.RType != model.ResponseTypeBLOCKED || resp.Reason != "BLOCKED CNAME (mine: *.tracker.example)" ||
		resp.ReasonLabel != "BLOCKED CNAME (mine)" {
		t.Fatalf("got %v %q %q", resp.RType, resp.Reason, resp.ReasonLabel)
	}

	a, ok := resp.Res.Answer[0].(*dns.A)
	if !ok || len(resp.Res.Answer) != 1 || a.Hdr.Name != "stats.shop.example." || !a.A.Equal(net.IPv4zero) {
		t.Fatalf("the blocked answer is for the question, not the alias: %v", resp.Res.Answer)
	}
}

func TestCNAMEToAnAllowedTargetIsNotBlocked(t *testing.T) {
	f := newFixture(t, "cdn.tracker.example\n", "*.tracker.example\n")
	f.blocking.cname = "cdn.tracker.example"

	if resp := f.query(t, "img.shop.example"); resp.RType != model.ResponseTypeRESOLVED {
		t.Fatalf("an allowed CNAME target must not block: %v %q", resp.RType, resp.Reason)
	}
}

func TestCNAMEToAnUnlistedTargetPassesThrough(t *testing.T) {
	f := newFixture(t, "", "*.tracker.example\n")
	f.blocking.cname = "edge.cdn.example"

	if resp := f.query(t, "www.shop.example"); resp.RType != model.ResponseTypeRESOLVED || len(resp.Res.Answer) != 2 {
		t.Fatalf("got %v %v", resp.RType, resp.Res.Answer)
	}
}
