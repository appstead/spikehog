package dhcpd

import (
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/iana"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

const (
	serverPort = 67
	clientPort = 68
	maxHostLen = 63
	ipv4Bits   = 32
	// renewing at half the lease and rebinding at 7/8 of it are RFC 2131 4.4.5's defaults
	renewDiv, rebindMul, rebindDiv = 2, 7, 8
)

// Handler answers DHCP requests from the pool. It is not safe for concurrent use.
type Handler struct {
	cfg  dhcpconf.Config
	pool *Pool
	log  *slog.Logger
}

// NewHandler serves cfg from pool.
func NewHandler(cfg dhcpconf.Config, pool *Pool, log *slog.Logger) *Handler {
	return &Handler{cfg: cfg, pool: pool, log: log}
}

// Reconfigure applies new settings to the handler and its pool.
func (h *Handler) Reconfigure(cfg dhcpconf.Config) {
	h.cfg = cfg
	h.pool.Reconfigure(cfg)
}

// Outcome is what a request leads to: a reply and where to send it (none when Reply is nil), and whether
// the leases changed and must be saved.
type Outcome struct {
	Reply         *dhcpv4.DHCPv4
	To            netip.AddrPort
	LeasesChanged bool
}

// Handle answers req, received at now. inUse may be nil.
func (h *Handler) Handle(req *dhcpv4.DHCPv4, now time.Time, inUse InUse) Outcome {
	mac, ok := h.client(req)
	if !ok {
		return Outcome{}
	}

	switch req.MessageType() { //nolint:exhaustive // the server-to-client types and BOOTP need no answer
	case dhcpv4.MessageTypeDiscover:
		return h.discover(req, mac, now, inUse)
	case dhcpv4.MessageTypeRequest:
		return h.request(req, mac, now, inUse)
	case dhcpv4.MessageTypeDecline:
		if h.ours(req) {
			return h.decline(mac, addr(req.RequestedIPAddress()), now)
		}
	case dhcpv4.MessageTypeRelease:
		if h.ours(req) {
			return Outcome{LeasesChanged: h.pool.Release(mac, addr(req.ClientIPAddr), now)}
		}
	case dhcpv4.MessageTypeInform:
		return h.inform(req)
	default:
	}

	return Outcome{}
}

// client returns the MAC address of an Ethernet client asking directly; relayed requests are left alone,
// since a home network has no relay and spikehog serves only its own subnet.
func (h *Handler) client(req *dhcpv4.DHCPv4) (string, bool) {
	if req.OpCode != dhcpv4.OpcodeBootRequest || req.HWType != iana.HWTypeEthernet {
		return "", false
	}
	if gw := addr(req.GatewayIPAddr); gw.IsValid() && !gw.IsUnspecified() {
		return "", false
	}

	mac := dhcpconf.NormalMAC(req.ClientHWAddr.String())

	return mac, mac != ""
}

// ours reports whether req names this server, or no server at all.
func (h *Handler) ours(req *dhcpv4.DHCPv4) bool {
	sid := addr(req.ServerIdentifier())

	return !sid.IsValid() || sid == h.cfg.ServerIP
}

func (h *Handler) discover(req *dhcpv4.DHCPv4, mac string, now time.Time, inUse InUse) Outcome {
	ip, ok := h.pool.Offer(mac, addr(req.RequestedIPAddress()), now, inUse)
	if !ok {
		h.log.Warn("dhcpd.discover: no free address in the range", "mac", mac)

		return Outcome{}
	}

	return h.answer(req, grant{kind: dhcpv4.MessageTypeOffer, ip: ip, lease: h.pool.LeaseTime(mac, now)})
}

func (h *Handler) decline(mac string, ip netip.Addr, now time.Time) Outcome {
	accepted, dropped := h.pool.Decline(mac, ip, now)

	switch reserved, _ := h.cfg.Reserved(mac); {
	case !accepted:
		h.log.Warn("dhcpd.decline: ignored: the address was not given to this device", "mac", mac, "ip", ip)
	case reserved == ip:
		h.log.Warn("dhcpd.decline: another device uses this device's reserved address; giving it one of the range "+
			"until it is free", "mac", mac, "ip", ip)
	default:
		h.log.Info("dhcpd.decline: another device uses the address; keeping it out of the range for a while",
			"mac", mac, "ip", ip)
	}

	return Outcome{LeasesChanged: dropped}
}

func (h *Handler) request(req *dhcpv4.DHCPv4, mac string, now time.Time, inUse InUse) Outcome {
	sid := addr(req.ServerIdentifier())
	want := addr(req.RequestedIPAddress())

	switch {
	case sid.IsValid() && sid != h.cfg.ServerIP:
		// the device took another server's offer
		h.pool.Forget(mac)

		return Outcome{}
	case !want.IsValid():
		want = addr(req.ClientIPAddr) // renewing or rebinding
	}

	if !want.IsValid() || want.IsUnspecified() {
		return Outcome{}
	}

	claim := Claim{MAC: mac, IP: want, Hostname: hostname(req.HostName())}
	if lease, ok := h.pool.Ack(claim, now, inUse); ok {
		h.log.Debug("dhcpd.request: acked", "mac", mac, "ip", lease.IP)

		out := h.answer(req, grant{kind: dhcpv4.MessageTypeAck, ip: want, lease: lease.Expires.Sub(now)})
		out.LeasesChanged = true

		return out
	}

	h.log.Info("dhcpd.request: refused an address", "mac", mac, "ip", want)

	return h.nak(req)
}

func (h *Handler) inform(req *dhcpv4.DHCPv4) Outcome {
	ci := addr(req.ClientIPAddr)
	if !h.cfg.Subnet.Contains(ci) {
		return Outcome{}
	}

	reply, err := dhcpv4.NewReplyFromRequest(req, dhcpv4.WithMessageType(dhcpv4.MessageTypeAck),
		h.withNetwork(), dhcpv4.WithOption(dhcpv4.OptServerIdentifier(ip4(h.cfg.ServerIP))))
	if err != nil {
		h.log.Error("dhcpd.inform: cannot build the reply", "error", err)

		return Outcome{}
	}

	return Outcome{Reply: reply, To: netip.AddrPortFrom(ci, clientPort)}
}

// grant is what an OFFER or an ACK gives a device.
type grant struct {
	kind  dhcpv4.MessageType
	ip    netip.Addr
	lease time.Duration
}

// answer builds the OFFER or ACK for g.
func (h *Handler) answer(req *dhcpv4.DHCPv4, g grant) Outcome {
	reply, err := dhcpv4.NewReplyFromRequest(req,
		dhcpv4.WithMessageType(g.kind),
		dhcpv4.WithYourIP(ip4(g.ip)),
		dhcpv4.WithServerIP(ip4(h.cfg.ServerIP)),
		h.withNetwork(),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(ip4(h.cfg.ServerIP))),
		dhcpv4.WithOption(dhcpv4.OptIPAddressLeaseTime(g.lease)),
		dhcpv4.WithOption(dhcpv4.OptRenewTimeValue(g.lease/renewDiv)),
		dhcpv4.WithOption(dhcpv4.OptRebindingTimeValue(g.lease*rebindMul/rebindDiv)),
	)
	if err != nil {
		h.log.Error("dhcpd.answer: cannot build the reply", "error", err)

		return Outcome{}
	}

	return Outcome{Reply: reply, To: destination(req)}
}

// withNetwork adds the subnet, the router and spikehog as the DNS server.
func (h *Handler) withNetwork() dhcpv4.Modifier {
	return func(d *dhcpv4.DHCPv4) {
		d.UpdateOption(dhcpv4.OptSubnetMask(net.CIDRMask(h.cfg.Subnet.Bits(), ipv4Bits)))
		d.UpdateOption(dhcpv4.OptRouter(ip4(h.cfg.Router)))
		d.UpdateOption(dhcpv4.OptDNS(ip4(h.cfg.ServerIP)))
		d.UpdateOption(dhcpv4.OptBroadcastAddress(ip4(dhcpconf.Broadcast(h.cfg.Subnet))))
	}
}

// nak refuses a request; a NAK is always broadcast (RFC 2131 4.3.2), the device may have no address.
func (h *Handler) nak(req *dhcpv4.DHCPv4) Outcome {
	reply, err := dhcpv4.NewReplyFromRequest(req, dhcpv4.WithMessageType(dhcpv4.MessageTypeNak),
		dhcpv4.WithOption(dhcpv4.OptServerIdentifier(ip4(h.cfg.ServerIP))))
	if err != nil {
		h.log.Error("dhcpd.nak: cannot build the reply", "error", err)

		return Outcome{}
	}

	return Outcome{Reply: reply, To: netip.AddrPortFrom(netip.AddrFrom4([4]byte{255, 255, 255, 255}), clientPort)}
}

// destination is where a reply goes: to a device that has an address, its address; otherwise broadcast,
// which RFC 2131 4.1 allows where unicasting to a device without an address is not possible.
func destination(req *dhcpv4.DHCPv4) netip.AddrPort {
	if ci := addr(req.ClientIPAddr); ci.IsValid() && !ci.IsUnspecified() {
		return netip.AddrPortFrom(ci, clientPort)
	}

	return netip.AddrPortFrom(netip.AddrFrom4([4]byte{255, 255, 255, 255}), clientPort)
}

// hostname keeps what a device calls itself fit to show: letters, digits, '-', '_' and '.', at most 63.
func hostname(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return -1
		}
	}, s)

	if len(s) > maxHostLen {
		s = s[:maxHostLen]
	}

	return s
}

func addr(ip net.IP) netip.Addr {
	a, ok := netip.AddrFromSlice(ip.To4())
	if !ok {
		return netip.Addr{}
	}

	return a
}

func ip4(a netip.Addr) net.IP {
	b := a.As4()

	return net.IP(b[:])
}
