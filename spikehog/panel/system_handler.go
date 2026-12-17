package panel

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/miekg/dns"
)

// version is the spikehog release, set at build time (-ldflags -X …/spikehog/panel.version=X.Y.Z).
var version = "dev"

const (
	// deviceModelFile names the board on ARM machines (Raspberry Pi and the like).
	deviceModelFile = "/proc/device-tree/model"
	// checkName is answered by Blocky itself (RFC 6761 special-use domain), never by an upstream.
	checkName    = "spikehog-check.invalid."
	checkTimeout = 2 * time.Second
	// seenWithin: a device that queried this recently uses spikehog.
	seenWithin = 10 * time.Minute
)

type systemView struct {
	Version string `json:"version"`
	// DNSAddress is the address devices use as their DNS server.
	DNSAddress string `json:"dnsAddress,omitempty"`
	// Device is the board's model, when the machine names it.
	Device string `json:"device,omitempty"`
}

// handleSystem serves GET /api/system.
func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	view := systemView{Version: version, Device: deviceModel()}

	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if addr, ok := dnsAddress(r.Context(), local, outboundAddress); ok {
		view.DNSAddress = addr.String()
	}

	writeJSON(w, http.StatusOK, view)
}

// dnsAddress is the IPv4 address the panel was reached on: the one devices in that network reach spikehog
// on. Opened on the machine itself, it is the machine's outbound address instead.
func dnsAddress(
	ctx context.Context, local net.Addr, outbound func(context.Context) (netip.Addr, bool),
) (netip.Addr, bool) {
	if tcp, ok := local.(*net.TCPAddr); ok {
		if ip, ok := netip.AddrFromSlice(tcp.IP); ok {
			ip = ip.Unmap()
			if ip.Is4() && !ip.IsLoopback() && !ip.IsUnspecified() {
				return ip, true
			}
		}
	}

	return outbound(ctx)
}

// outboundAddress is the source address of the default route; dialling UDP sends nothing.
func outboundAddress(ctx context.Context) (netip.Addr, bool) {
	var dialer net.Dialer

	conn, err := dialer.DialContext(ctx, "udp4", "192.0.2.1:53")
	if err != nil {
		return netip.Addr{}, false
	}
	defer conn.Close()

	udp, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return netip.Addr{}, false
	}

	ip, ok := netip.AddrFromSlice(udp.IP)

	return ip.Unmap(), ok && !ip.Unmap().IsLoopback()
}

func deviceModel() string {
	b, err := os.ReadFile(deviceModelFile)
	if err != nil {
		return ""
	}

	return string(bytes.TrimSpace(bytes.TrimRight(b, "\x00")))
}

type checkView struct {
	DNS        dnsCheck    `json:"dns"`
	Lists      listsCheck  `json:"lists"`
	ThisDevice deviceCheck `json:"thisDevice"`
}

type dnsCheck struct {
	OK bool `json:"ok"`
	// Ms is how long the answer took.
	Ms int64 `json:"ms"`
}

type listsCheck struct {
	OK bool `json:"ok"`
	// Entries is the number of blocked domains over all lists.
	Entries int `json:"entries"`
}

type deviceCheck struct {
	IP string `json:"ip"`
	// Seen: this device's queries reached spikehog in the last seenWithin.
	Seen bool `json:"seen"`
}

// handleCheck serves GET /api/check: the setup wizard's last step.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	view := checkView{DNS: s.checkDNS(ctx)}

	if counts, err := s.blocky.ListCounts(ctx); err == nil {
		for _, n := range counts.Denylist {
			view.Lists.Entries += n
		}

		view.Lists.OK = view.Lists.Entries > 0
	}

	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		view.ThisDevice.IP = host

		counts, err := s.queries.Counts(ctx, QueryFilter{Client: host, Since: time.Now().Add(-seenWithin)})
		if err != nil {
			s.log.Warn("Server.handleCheck: query log unavailable", "error", err)
		}

		view.ThisDevice.Seen = counts.All > 0
	}

	writeJSON(w, http.StatusOK, view)
}

func (s *Server) checkDNS(ctx context.Context) dnsCheck {
	msg := new(dns.Msg)
	msg.SetQuestion(checkName, dns.TypeA)

	client := &dns.Client{Timeout: checkTimeout}

	answer, rtt, err := client.ExchangeContext(ctx, msg, s.cfg.DNSAddr)
	if err != nil || answer == nil {
		s.log.Warn("Server.checkDNS: the DNS server does not answer", "addr", s.cfg.DNSAddr, "error", err)

		return dnsCheck{}
	}

	return dnsCheck{OK: true, Ms: max(rtt.Milliseconds(), 1)}
}
