package dhcpd

import (
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

var broadcast = netip.AddrPortFrom(ip("255.255.255.255"), clientPort)

func newHandler() *Handler {
	return NewHandler(small(), NewPool(small(), nil), slog.New(slog.DiscardHandler))
}

func hw(mac string) net.HardwareAddr {
	h, err := net.ParseMAC(mac)
	if err != nil {
		panic(err)
	}

	return h
}

func discover(t *testing.T, mac string, mods ...dhcpv4.Modifier) *dhcpv4.DHCPv4 {
	t.Helper()

	d, err := dhcpv4.NewDiscovery(hw(mac), mods...)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

// lease runs DISCOVER, OFFER, REQUEST, ACK for mac and returns the ACK.
func lease(t *testing.T, h *Handler, mac string, now time.Time, mods ...dhcpv4.Modifier) *dhcpv4.DHCPv4 {
	t.Helper()

	offer := h.Handle(discover(t, mac), now, nil).Reply
	if offer == nil {
		t.Fatalf("%s got no offer", mac)
	}

	req, err := dhcpv4.NewRequestFromOffer(offer, mods...)
	if err != nil {
		t.Fatal(err)
	}

	out := h.Handle(req, now, nil)
	if out.Reply == nil || out.Reply.MessageType() != dhcpv4.MessageTypeAck || !out.LeasesChanged {
		t.Fatalf("%s: request answered %v", mac, out.Reply)
	}

	return out.Reply
}

func TestAnOfferCarriesTheNetworkAndSpikehogAsDNS(t *testing.T) {
	out := newHandler().Handle(discover(t, tv), t0, nil)

	o := out.Reply
	if o == nil || o.MessageType() != dhcpv4.MessageTypeOffer || out.To != broadcast || out.LeasesChanged {
		t.Fatalf("outcome %+v", out)
	}
	if addr(o.YourIPAddr) != ip("192.168.0.100") || addr(o.ServerIdentifier()) != ip("192.168.0.5") {
		t.Errorf("offered %v from %v", o.YourIPAddr, o.ServerIdentifier())
	}
	if dns := o.DNS(); len(dns) != 1 || addr(dns[0]) != ip("192.168.0.5") {
		t.Errorf("DNS %v, want spikehog", dns)
	}
	if r := o.Router(); len(r) != 1 || addr(r[0]) != ip("192.168.0.1") {
		t.Errorf("router %v", r)
	}
	if ones, _ := o.SubnetMask().Size(); ones != 24 || o.IPAddressLeaseTime(0) != time.Hour {
		t.Errorf("mask /%d, lease %v", ones, o.IPAddressLeaseTime(0))
	}
	if o.IPAddressRenewalTime(0) != 30*time.Minute || o.IPAddressRebindingTime(0) != 52*time.Minute+30*time.Second {
		t.Errorf("T1 %v, T2 %v", o.IPAddressRenewalTime(0), o.IPAddressRebindingTime(0))
	}
}

func TestARequestForTheOfferIsAckedAndARenewalUnicast(t *testing.T) {
	h := newHandler()
	ack := lease(t, h, tv, t0, dhcpv4.WithOption(dhcpv4.OptHostName("Living room TV!")))

	if addr(ack.YourIPAddr) != ip("192.168.0.100") {
		t.Fatalf("acked %v", ack.YourIPAddr)
	}
	if l := h.pool.Leases(); len(l) != 1 || l[0].Hostname != "LivingroomTV" {
		t.Fatalf("leases %+v", l)
	}

	renew := discover(t, tv, dhcpv4.WithMessageType(dhcpv4.MessageTypeRequest),
		dhcpv4.WithClientIP(net.IPv4(192, 168, 0, 100)))
	out := h.Handle(renew, t0.Add(30*time.Minute), nil)

	if out.Reply == nil || out.Reply.MessageType() != dhcpv4.MessageTypeAck ||
		out.To != netip.AddrPortFrom(ip("192.168.0.100"), clientPort) {
		t.Fatalf("renewal %+v", out)
	}
}

func TestTakingAnotherServersOfferFreesOurs(t *testing.T) {
	h := newHandler()
	offer := h.Handle(discover(t, tv), t0, nil).Reply

	req, _ := dhcpv4.NewRequestFromOffer(offer)
	req.UpdateOption(dhcpv4.OptServerIdentifier(net.IPv4(192, 168, 0, 1)))

	if out := h.Handle(req, t0, nil); out.Reply != nil || out.LeasesChanged {
		t.Fatalf("answered a request to another server: %+v", out)
	}
	if !h.pool.Allowed(pc, ip("192.168.0.100"), t0, nil) {
		t.Fatal("the offer was kept for a device that went elsewhere")
	}
}

func TestARebootingDeviceWithAnotherNetworksAddressIsRefused(t *testing.T) {
	h := newHandler()
	lease(t, h, pc, t0)

	for _, want := range []string{"10.0.0.7", "192.168.0.100", "192.168.0.50"} {
		req := discover(t, tv, dhcpv4.WithMessageType(dhcpv4.MessageTypeRequest),
			dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(net.ParseIP(want))))

		out := h.Handle(req, t0, nil)
		if out.Reply == nil || out.Reply.MessageType() != dhcpv4.MessageTypeNak || out.To != broadcast {
			t.Errorf("%s: %+v", want, out)
		}
	}
}

func TestRelayedAndNonEthernetRequestsAreIgnored(t *testing.T) {
	h := newHandler()

	relayed := discover(t, tv, dhcpv4.WithGatewayIP(net.IPv4(10, 0, 0, 1)))
	if out := h.Handle(relayed, t0, nil); out.Reply != nil {
		t.Fatal("answered a relayed request")
	}

	reply := discover(t, tv)
	reply.OpCode = dhcpv4.OpcodeBootReply
	if out := h.Handle(reply, t0, nil); out.Reply != nil {
		t.Fatal("answered a reply")
	}
}

func TestReleaseAndDeclineChangeTheLeases(t *testing.T) {
	h := newHandler()
	ack := lease(t, h, tv, t0)

	release, _ := dhcpv4.NewReleaseFromACK(ack)
	if out := h.Handle(release, t0.Add(time.Minute), nil); !out.LeasesChanged || out.Reply != nil {
		t.Fatalf("release %+v", out)
	}

	ack = lease(t, h, pc, t0.Add(2*time.Minute))
	decline := discover(t, pc, dhcpv4.WithMessageType(dhcpv4.MessageTypeDecline),
		dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(ack.YourIPAddr)),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(net.IPv4(192, 168, 0, 5))))
	if out := h.Handle(decline, t0.Add(3*time.Minute), nil); !out.LeasesChanged {
		t.Fatal("a decline did not drop the lease")
	}
	if h.pool.Allowed(nas, addr(ack.YourIPAddr), t0.Add(4*time.Minute), nil) {
		t.Fatal("a declined address was given out again at once")
	}
}

func TestAStopgapLeaseSaysHowShortItIs(t *testing.T) {
	cfg := small()
	cfg.Reservations = []dhcpconf.Reservation{{MAC: nas, IP: ip("192.168.0.20")}}
	h := NewHandler(cfg, NewPool(cfg, nil), slog.New(slog.DiscardHandler))

	ack := lease(t, h, nas, t0)
	if addr(ack.YourIPAddr) != ip("192.168.0.20") || ack.IPAddressLeaseTime(0) != time.Hour {
		t.Fatalf("%v for %v", ack.YourIPAddr, ack.IPAddressLeaseTime(0))
	}

	decline := discover(t, nas, dhcpv4.WithMessageType(dhcpv4.MessageTypeDecline),
		dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(ack.YourIPAddr)))
	h.Handle(decline, t0, nil)

	ack = lease(t, h, nas, t0)
	if !cfg.InRange(addr(ack.YourIPAddr)) || ack.IPAddressLeaseTime(0) != stopgapLease {
		t.Fatalf("after the decline: %v for %v", ack.YourIPAddr, ack.IPAddressLeaseTime(0))
	}
}

func TestAnInformIsAnsweredWithoutALease(t *testing.T) {
	inform := discover(t, tv, dhcpv4.WithMessageType(dhcpv4.MessageTypeInform),
		dhcpv4.WithClientIP(net.IPv4(192, 168, 0, 20)))

	out := newHandler().Handle(inform, t0, nil)
	if out.Reply == nil || out.Reply.MessageType() != dhcpv4.MessageTypeAck ||
		out.To != netip.AddrPortFrom(ip("192.168.0.20"), clientPort) || out.LeasesChanged {
		t.Fatalf("inform %+v", out)
	}
	if !addr(out.Reply.YourIPAddr).IsUnspecified() || out.Reply.IPAddressLeaseTime(0) != 0 {
		t.Errorf("an INFORM answer gives no address and no lease: %v", out.Reply)
	}
}
