package dhcpd

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

type sent struct {
	msg *dhcpv4.DHCPv4
	to  netip.AddrPort
}

// fakeConn serves one port of fakeNet: the test pushes requests in, replies come out.
type fakeConn struct {
	port   int
	in     chan []byte
	out    chan sent
	closed chan struct{}
	once   sync.Once
	net    *fakeNet
	queue  [][]byte // offers a probe reads before its deadline
}

func (c *fakeConn) ReadFrom(b []byte) (int, int, netip.AddrPort, error) {
	if c.port == clientPort { // a probe: answer from the queue, then time out
		if len(c.queue) == 0 {
			return 0, 0, netip.AddrPort{}, os.ErrDeadlineExceeded
		}

		n := copy(b, c.queue[0])
		c.queue = c.queue[1:]

		return n, 2, netip.AddrPortFrom(ip("192.168.0.1"), serverPort), nil
	}

	select {
	case p := <-c.in:
		return copy(b, p), 2, netip.AddrPortFrom(ip("0.0.0.0"), clientPort), nil
	case <-c.closed:
		return 0, 0, netip.AddrPort{}, net.ErrClosed
	}
}

func (c *fakeConn) WriteTo(b []byte, to netip.AddrPort) error {
	msg, err := dhcpv4.FromBytes(b)
	if err != nil {
		return err
	}

	if c.port == clientPort { // a probe's discover: the router answers when the test says so
		for _, server := range c.net.otherServers {
			offer, _ := dhcpv4.NewReplyFromRequest(msg, dhcpv4.WithMessageType(dhcpv4.MessageTypeOffer),
				dhcpv4.WithOption(dhcpv4.OptServerIdentifier(ip4(server))))
			c.queue = append(c.queue, offer.ToBytes())
		}

		return nil
	}

	c.out <- sent{msg: msg, to: to}

	return nil
}

func (c *fakeConn) SetReadDeadline(time.Time) error { return nil }

func (c *fakeConn) Close() error {
	c.once.Do(func() { close(c.closed) })

	return nil
}

type fakeNet struct {
	mu           sync.Mutex
	missing      bool
	otherServers []netip.Addr
	server       *fakeConn
	listens      int
}

func (n *fakeNet) Interface(name string) (*net.Interface, []netip.Addr, error) {
	if n.missing || name != "eth0" {
		return nil, nil, errors.New("no such interface")
	}

	return &net.Interface{Index: 2, Name: name}, []netip.Addr{ip("192.168.0.5")}, nil
}

func (n *fakeNet) Listen(_ context.Context, _ *net.Interface, _ netip.Addr, port int) (packetConn, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	c := &fakeConn{port: port, in: make(chan []byte), out: make(chan sent, 4), closed: make(chan struct{}), net: n}
	if port == serverPort {
		n.server = c
		n.listens++
	}

	return c, nil
}

func (n *fakeNet) Own() map[netip.Addr]bool { return map[netip.Addr]bool{ip("192.168.0.5"): true} }

func testServer(t *testing.T) (*server, *fakeNet) {
	t.Helper()

	fn := &fakeNet{}
	s := newServer(Options{
		Paths: dhcpconf.PathsIn(t.TempDir()),
		Log:   slog.New(slog.DiscardHandler),
		now:   func() time.Time { return t0 },
		net:   fn,
	})
	s.pool = NewPool(dhcpconf.Config{}, nil)
	s.handler = NewHandler(dhcpconf.Config{}, s.pool, s.log)
	t.Cleanup(s.stop)

	return s, fn
}

func saveConfig(t *testing.T, s *server, cfg dhcpconf.Config) {
	t.Helper()

	if err := dhcpconf.Write(s.Paths.Config(), cfg); err != nil {
		t.Fatal(err)
	}
}

func readStatus(t *testing.T, s *server) dhcpconf.Status {
	t.Helper()

	var st dhcpconf.Status
	if err := dhcpconf.Read(s.Paths.Status(), &st); err != nil {
		t.Fatal(err)
	}

	return st
}

func exchange(t *testing.T, fn *fakeNet, req *dhcpv4.DHCPv4) sent {
	t.Helper()

	fn.server.in <- req.ToBytes()

	select {
	case r := <-fn.server.out:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no reply")
	}

	return sent{}
}

func TestNothingIsServedUntilTheSettingsSaySo(t *testing.T) {
	s, fn := testServer(t)

	s.tick(t.Context())
	if st := readStatus(t, s); st.Serving || st.Error != "" || fn.listens != 0 {
		t.Fatalf("no settings: %+v, %d listens", st, fn.listens)
	}

	cfg := small()
	cfg.Enabled = false
	saveConfig(t, s, cfg)
	s.tick(t.Context())

	if fn.listens != 0 {
		t.Fatal("served while turned off")
	}
}

func TestEnabledSettingsServeAndTheLeasesAreSaved(t *testing.T) {
	s, fn := testServer(t)
	saveConfig(t, s, small())
	s.tick(t.Context())

	if st := readStatus(t, s); !st.Serving {
		t.Fatalf("status %+v", st)
	}

	offer := exchange(t, fn, discover(t, tv))
	if offer.msg.MessageType() != dhcpv4.MessageTypeOffer || offer.to != broadcast {
		t.Fatalf("offer %+v", offer)
	}

	req, _ := dhcpv4.NewRequestFromOffer(offer.msg)
	if ack := exchange(t, fn, req); ack.msg.MessageType() != dhcpv4.MessageTypeAck {
		t.Fatalf("ack %v", ack.msg)
	}

	leases, err := dhcpconf.ReadLeases(s.Paths.Leases())
	if err != nil || len(leases) != 1 || leases[0].MAC != tv || leases[0].IP != ip("192.168.0.100") {
		t.Fatalf("saved leases %+v, %v", leases, err)
	}
}

func TestTurningItOffStopsServing(t *testing.T) {
	s, fn := testServer(t)
	saveConfig(t, s, small())
	s.tick(t.Context())

	cfg := small()
	cfg.Enabled = false
	saveConfig(t, s, cfg)
	s.tick(t.Context())

	select {
	case <-fn.server.closed:
	default:
		t.Fatal("the socket is still open")
	}
	if st := readStatus(t, s); st.Serving {
		t.Fatalf("status %+v", st)
	}
}

func TestANewRangeAppliesWithoutReopeningTheSocket(t *testing.T) {
	s, fn := testServer(t)
	saveConfig(t, s, small())
	s.tick(t.Context())

	cfg := small()
	cfg.RangeStart, cfg.RangeEnd = ip("192.168.0.150"), ip("192.168.0.160")
	saveConfig(t, s, cfg)
	s.tick(t.Context())

	if fn.listens != 1 {
		t.Fatalf("opened the port %d times", fn.listens)
	}
	if offer := exchange(t, fn, discover(t, tv)); addr(offer.msg.YourIPAddr) != ip("192.168.0.150") {
		t.Fatalf("offered %v", offer.msg.YourIPAddr)
	}
}

func TestAMissingInterfaceOrBadSettingsAreReported(t *testing.T) {
	s, fn := testServer(t)
	fn.missing = true
	saveConfig(t, s, small())
	s.tick(t.Context())

	if st := readStatus(t, s); st.Serving || st.Error != dhcpconf.ErrInterface {
		t.Fatalf("missing interface: %+v", st)
	}

	if err := os.WriteFile(s.Paths.Config(), []byte(`{"enabled":true,"interface":"eth0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.tick(t.Context())

	if st := readStatus(t, s); st.Error != dhcpconf.ErrConfig {
		t.Fatalf("invalid settings: %+v", st)
	}
}

func TestAProbeNamesTheOtherServersOnly(t *testing.T) {
	s, fn := testServer(t)
	fn.otherServers = []netip.Addr{ip("192.168.0.1"), ip("192.168.0.5")} // the router, and this machine

	if err := dhcpconf.Write(s.Paths.ProbeRequest(), dhcpconf.ProbeRequest{ID: "p1", Interface: "eth0"}); err != nil {
		t.Fatal(err)
	}
	s.tick(t.Context())

	var res dhcpconf.ProbeResult
	if err := dhcpconf.Read(s.Paths.ProbeResult(), &res); err != nil {
		t.Fatal(err)
	}
	if res.ID != "p1" || res.Interface != "eth0" || res.Error != "" || len(res.Servers) != 1 || res.Servers[0] != ip("192.168.0.1") {
		t.Fatalf("probe %+v", res)
	}

	fn.otherServers = nil
	s.tick(t.Context())
	if err := dhcpconf.Read(s.Paths.ProbeResult(), &res); err != nil || len(res.Servers) != 1 {
		t.Fatalf("an answered request was run again: %+v %v", res, err)
	}
}

func TestAnotherServerWhileServingIsAConflict(t *testing.T) {
	s, fn := testServer(t)
	fn.otherServers = []netip.Addr{ip("192.168.0.1")}
	saveConfig(t, s, small())

	s.tick(t.Context())

	st := readStatus(t, s)
	if !st.Serving || st.Conflict == nil || st.Conflict.Server != ip("192.168.0.1") {
		t.Fatalf("status %+v", st)
	}
}
