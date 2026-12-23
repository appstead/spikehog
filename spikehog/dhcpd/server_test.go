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
	queue  [][]byte      // offers a probe reads before its deadline
	waited time.Duration // of a probe's time so far
}

func (c *fakeConn) ReadFrom(b []byte) (int, int, netip.AddrPort, error) {
	if c.port == clientPort { // a probe: answer from the queue, then time out
		if len(c.queue) == 0 || c.waited <= c.net.offerDelay {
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
		c.net.discovers++
		c.queue = nil // a repeated discover gets the same offers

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

func (c *fakeConn) SetReadDeadline(at time.Time) error {
	c.waited += time.Until(at).Round(time.Second)

	return nil
}

func (c *fakeConn) Close() error {
	c.once.Do(func() { close(c.closed) })

	return nil
}

type fakeNet struct {
	mu           sync.Mutex
	missing      bool
	otherServers []netip.Addr
	offerDelay   time.Duration // the other servers' answer to the first discover
	discovers    int
	server       *fakeConn
	listens      int
	index        int        // the interface's; 0 means 2
	self         netip.Addr // its address; unset means 192.168.0.5
}

func (n *fakeNet) Interface(name string) (*net.Interface, []netip.Addr, error) {
	if n.missing || name != "eth0" {
		return nil, nil, errors.New("no such interface")
	}

	index, self := n.index, n.self
	if index == 0 {
		index = 2
	}
	if !self.IsValid() {
		self = ip("192.168.0.5")
	}

	return &net.Interface{Index: index, Name: name}, []netip.Addr{self}, nil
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

func TestAProbeHearsARouterThatPingsBeforeItOffers(t *testing.T) {
	s, fn := testServer(t)
	fn.otherServers = []netip.Addr{ip("192.168.0.1")}

	for _, delay := range []time.Duration{0, 3500 * time.Millisecond, 9 * time.Second} {
		fn.offerDelay = delay

		if servers, code := s.probe(t.Context(), "eth0"); code != "" || len(servers) != 1 {
			t.Errorf("an offer after %v: %v %q", delay, servers, code)
		}
	}

	fn.otherServers, fn.discovers = nil, 0
	if servers, code := s.probe(t.Context(), "eth0"); code != "" || len(servers) != 0 || fn.discovers != 3 {
		t.Errorf("a quiet network: %v %q after %d discovers", servers, code, fn.discovers)
	}
}

func TestAShutdownCutsAProbeShortAndLeavesItUnanswered(t *testing.T) {
	s, _ := testServer(t)
	if err := dhcpconf.Write(s.Paths.ProbeRequest(), dhcpconf.ProbeRequest{ID: "p1", Interface: "eth0"}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.answerProbe(ctx)

	var res dhcpconf.ProbeResult
	if err := dhcpconf.Read(s.Paths.ProbeResult(), &res); !errors.Is(err, dhcpconf.ErrNotFound) {
		t.Fatalf("a probe the shutdown ended was answered: %+v %v", res, err)
	}
}

func TestAnInterfaceThatComesBackWithAnotherIndexIsServedAgain(t *testing.T) {
	s, fn := testServer(t)
	now := t0
	s.now = func() time.Time { return now }
	saveConfig(t, s, small())
	s.tick(t.Context())

	fn.index = 7 // the USB adapter was plugged in again
	now = now.Add(s.retry)
	s.tick(t.Context())

	if st := readStatus(t, s); fn.listens != 2 || s.ifIndex != 7 || !st.Serving {
		t.Fatalf("%d listens, on interface %d, status %+v", fn.listens, s.ifIndex, st)
	}

	now = now.Add(s.retry)
	s.tick(t.Context())
	if fn.listens != 2 {
		t.Fatal("an unchanged interface was opened again")
	}

	fn.self = ip("192.168.0.77")
	now = now.Add(s.retry)
	s.tick(t.Context())

	if st := readStatus(t, s); st.Serving || st.Error != dhcpconf.ErrInterface {
		t.Fatalf("the machine's address changed: %+v", st)
	}
}

func TestTheStatusNamesReservedAddressesInUse(t *testing.T) {
	s, fn := testServer(t)
	cfg := small()
	saveConfig(t, s, cfg)
	s.tick(t.Context())

	offer := exchange(t, fn, discover(t, pc))
	req, _ := dhcpv4.NewRequestFromOffer(offer.msg)
	exchange(t, fn, req)

	held := addr(offer.msg.YourIPAddr)
	cfg.Reservations = []dhcpconf.Reservation{{MAC: nas, IP: held}}
	saveConfig(t, s, cfg)
	s.tick(t.Context())

	if st := readStatus(t, s); len(st.ReservedBusy) != 1 || st.ReservedBusy[0] != held {
		t.Fatalf("status %+v, want %v busy: the PC has it", st, held)
	}
}

func TestTheNeighbourTableTellsLiveFromStale(t *testing.T) {
	s, _ := testServer(t)
	s.Neighbours = func() (all, live map[string]string, err error) {
		return map[string]string{"192.168.0.100": pc, "192.168.0.101": pc}, map[string]string{"192.168.0.100": pc}, nil
	}

	inUse := s.inUse()
	for _, c := range []struct {
		ip, mac string
		want    Presence
	}{
		{"192.168.0.100", tv, Live}, {"192.168.0.101", tv, Stale}, {"192.168.0.102", tv, Absent}, {"192.168.0.100", pc, Absent},
	} {
		if got := inUse(ip(c.ip), c.mac); got != c.want {
			t.Errorf("%s for %s: %d, want %d", c.ip, c.mac, got, c.want)
		}
	}
}
