package rulesresolver

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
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

const (
	kidMAC  = "3c:28:6d:11:22:b0"
	kidIP   = "192.168.0.10"
	adultIP = "192.168.0.11"
)

// fakeChain acts like Blocky's blocking resolver over a small upstream: lists block names (deny), the
// upstream follows CNAMEs (cname), and every query's client names are recorded. With noLists it is the
// part of the chain below blocking.
type fakeChain struct {
	noLists bool
	deny    map[string]bool
	cname   map[string]string

	mu      sync.Mutex
	clients [][]string
	names   []string
}

func (c *fakeChain) Type() string              { return "fake" }
func (c *fakeChain) String() string            { return "fake" }
func (c *fakeChain) IsEnabled() bool           { return true }
func (c *fakeChain) LogConfig(_ *logrus.Entry) {}

func (c *fakeChain) Resolve(_ context.Context, req *model.Request) (*model.Response, error) {
	q := req.Req.Question[0]
	name := util.ExtractDomain(q)

	c.mu.Lock()
	c.clients = append(c.clients, slices.Clone(req.ClientNames))
	c.names = append(c.names, name)
	c.mu.Unlock()

	if !c.noLists && c.deny[name] {
		return model.NewResponseWithReason(req, model.ResponseTypeBLOCKED, "BLOCKED (ads: "+name+")"), nil
	}

	resp := model.NewResponseWithReason(req, model.ResponseTypeRESOLVED, "upstream")
	owner := q.Name

	for target, ok := c.cname[name]; ok; target, ok = c.cname[name] {
		if !c.noLists && c.deny[target] {
			return model.NewResponseWithReason(req, model.ResponseTypeBLOCKED, "BLOCKED CNAME (ads: "+target+")"), nil
		}

		resp.Res.Answer = append(resp.Res.Answer, &dns.CNAME{
			Hdr: dns.RR_Header{Name: owner, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 300}, Target: target + ".",
		})
		owner, name = target+".", target
	}

	resp.Res.Answer = append(resp.Res.Answer, &dns.A{
		Hdr: dns.RR_Header{Name: owner, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300}, A: net.ParseIP("203.0.113.7"),
	})

	return resp, nil
}

func (c *fakeChain) clientsFor(name string) [][]string {
	c.mu.Lock()
	defer c.mu.Unlock()

	var out [][]string

	for i, n := range c.names {
		if n == name {
			out = append(out, c.clients[i])
		}
	}

	return out
}

type chainFixture struct {
	r               *Resolver
	blocking, below *fakeChain
}

type chainSetup struct {
	allow, deny, profiles string
	lists                 []string
	cname                 map[string]string
	// now is the host's clock; nil is time.Now
	now func() time.Time
}

func newChainFixture(t *testing.T, s chainSetup) *chainFixture {
	t.Helper()

	dir := t.TempDir()
	files := map[string]string{rulefile.AllowFile: s.allow, rulefile.DenyFile: s.deny, rulefile.ProfilesFile: s.profiles}

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	deny := map[string]bool{}
	for _, n := range s.lists {
		deny[n] = true
	}

	f := &chainFixture{
		blocking: &fakeChain{deny: deny, cname: s.cname},
		below:    &fakeChain{noLists: true, cname: s.cname},
	}

	macs := map[string]string{kidIP: kidMAC}

	f.r = newResolver(t.Context(), options{
		dir:     dir,
		poll:    time.Hour,
		block:   blockAnswer(config.Blocking{BlockType: "zeroIp", BlockTTL: config.Duration(time.Minute)}),
		enabled: func() bool { return true },
		bypass:  func() resolver.Resolver { return f.below },
		mac:     func(ip net.IP) string { return macs[ip.String()] },
		now:     s.now,
	})
	f.r.Next(f.blocking)

	return f
}

func (f *chainFixture) query(t *testing.T, client, name string) *model.Response {
	t.Helper()

	req := &model.Request{
		Req: util.NewMsgWithQuestion(name, dns.Type(dns.TypeA)), ClientIP: net.ParseIP(client),
		ClientNames: []string{"phone"},
	}

	resp, err := f.r.Resolve(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(req.ClientNames, []string{"phone"}) {
		t.Fatalf("the caller's request must not change (the query log reads it): %v", req.ClientNames)
	}

	return resp
}

func TestKidsDeviceQueriesCarryTheKidsClientName(t *testing.T) {
	f := newChainFixture(t, chainSetup{profiles: "kids " + kidMAC + "\nkids 192.168.0.30\n"})

	f.query(t, kidIP, "a.example")          // by MAC
	f.query(t, "192.168.0.30", "b.example") // by address: no MAC known
	f.query(t, adultIP, "c.example")

	for name, want := range map[string][]string{
		"a.example": {"phone", rulefile.KidsClient},
		"b.example": {"phone", rulefile.KidsClient},
		"c.example": {"phone"},
	} {
		if got := f.blocking.clientsFor(name); len(got) != 1 || !slices.Equal(got[0], want) {
			t.Errorf("%s: client names %v, want %v", name, got, want)
		}
	}
}

func TestAKidsDeviceCarriesTheClientNamesOfItsCategories(t *testing.T) {
	f := newChainFixture(t, chainSetup{profiles: "kids " + kidMAC + " d1\ncategories d1 gaming,social\nkids 192.168.0.30 d2\n"})

	f.query(t, kidIP, "a.example")
	f.query(t, "192.168.0.30", "b.example")

	for name, want := range map[string][]string{
		"a.example": {"phone", rulefile.KidsClient, "spikehog-kids-gaming", "spikehog-kids-social"},
		"b.example": {"phone", rulefile.KidsClient},
	} {
		if got := f.blocking.clientsFor(name); len(got) != 1 || !slices.Equal(got[0], want) {
			t.Errorf("%s: client names %v, want %v", name, got, want)
		}
	}
}

func TestKidsDeviceGetsSafeSearch(t *testing.T) {
	f := newChainFixture(t, chainSetup{
		profiles: "kids " + kidMAC + "\n",
		allow:    "www.google.com.ua\n", // an allow rule does not switch safe search off
		deny:     "www.bing.com\n",      // a block rule still blocks
	})

	for name, target := range map[string]string{
		"www.google.com": "forcesafesearch.google.com", "www.google.com.ua": "forcesafesearch.google.com",
		"www.youtube.com": "restrict.youtube.com", "duckduckgo.com": "safe.duckduckgo.com",
	} {
		resp := f.query(t, kidIP, name)

		cname, ok := resp.Res.Answer[0].(*dns.CNAME)
		if !ok || cname.Hdr.Name != name+"." || cname.Target != target+"." || len(resp.Res.Answer) != 2 ||
			resp.Reason != "SAFESEARCH ("+target+")" {
			t.Errorf("%s: got %v %q", name, resp.Res.Answer, resp.Reason)
		}
		if got := f.blocking.clientsFor(target); len(got) == 0 || !slices.Contains(got[0], rulefile.KidsClient) {
			t.Errorf("%s: the safe-search name is resolved for the kids client too: %v", name, got)
		}
	}

	if resp := f.query(t, kidIP, "www.bing.com"); resp.RType != model.ResponseTypeBLOCKED {
		t.Errorf("a blocked name stays blocked for kids: %v", resp.Reason)
	}

	for _, c := range []struct{ client, name string }{{adultIP, "www.google.com"}, {kidIP, "mail.google.com"}} {
		if resp := f.query(t, c.client, c.name); resp.Reason != "upstream" {
			t.Errorf("%s from %s: got %q", c.name, c.client, resp.Reason)
		}
	}
}

func TestIsGoogleSearch(t *testing.T) {
	for name, want := range map[string]bool{
		"google.com": true, "www.google.com": true, "google.com.ua": true, "www.google.co.uk": true,
		"google.de": true, "mail.google.com": false, "google": false, "google.example.com.ua": false,
		"notgoogle.com": false, "www.google.something": false,
	} {
		if got := isGoogleSearch(name); got != want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestAllowedCNAMETargetOverridesBlockysCNAMEBlock(t *testing.T) {
	chain := map[string]string{
		"shop.example": "metrics.cdn.example",
		"news.example": "pixel.cdn.example", "pixel.cdn.example": "ads.tracker.example",
	}
	lists := []string{"metrics.cdn.example", "pixel.cdn.example", "ads.tracker.example"}
	allow := "metrics.cdn.example\npixel.cdn.example\n"

	f := newChainFixture(t, chainSetup{allow: allow, lists: lists, cname: chain})

	resp := f.query(t, adultIP, "shop.example")
	if resp.RType != model.ResponseTypeRESOLVED || len(resp.Res.Answer) != 2 {
		t.Fatalf("the user allowed the CNAME target Blocky's lists block: %v %q", resp.RType, resp.Reason)
	}

	// the chain goes on to a target the lists block by name, which the user did not allow
	if resp := f.query(t, adultIP, "news.example"); resp.RType != model.ResponseTypeBLOCKED {
		t.Fatalf("another blocked target keeps the block: %v %q", resp.RType, resp.Reason)
	}

	without := newChainFixture(t, chainSetup{allow: "other.example\n", lists: lists, cname: chain})
	if resp := without.query(t, adultIP, "shop.example"); resp.RType != model.ResponseTypeBLOCKED {
		t.Fatalf("without an allow rule for the target Blocky's block stands: %v", resp.RType)
	}
}
