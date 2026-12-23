package panel

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// version is the spikehog release, set at build time (-ldflags -X …/spikehog/panel.version=X.Y.Z).
var version = "dev"

const (
	// deviceModelFile names the board on ARM machines (Raspberry Pi and the like).
	deviceModelFile = "/proc/device-tree/model"
	// checkDomain is answered by Blocky itself (RFC 6761 special-use domain), never by an upstream. The
	// query log reads leave it out: it is the panel's own probe, no device's query. Blocky logs it lower case.
	checkDomain  = "spikehog-check.invalid"
	checkTimeout = 2 * time.Second
	// seenWithin: a device that queried this recently uses spikehog.
	seenWithin = 10 * time.Minute
	// probeWithin bounds the query log read for a browser probe; the UI asks within seconds of making it.
	probeWithin = 5 * time.Minute
)

// probeTokenRE is a browser probe's token: the UI's random label under rulefile.BrowserCheckDomain.
var probeTokenRE = regexp.MustCompile(`^[0-9a-f]{16,32}$`)

type browserCheck struct {
	// Seen: the browser's lookup of the probe name reached spikehog, so it does not use DNS of its own.
	Seen bool `json:"seen"`
}

// handleBrowserCheck serves GET /api/check/browser?token= : whether the probe name with this token
// reached spikehog. A miss while the query log still waits to be flushed is no answer yet: the UI asks again.
func (s *Server) handleBrowserCheck(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if !probeTokenRE.MatchString(token) {
		writeError(w, http.StatusUnprocessableEntity, "bad_token", "token must be 16 to 32 lower-case hex digits")

		return
	}

	seen, err := s.BrowserSeen(r.Context(), token)
	if err != nil {
		s.log.Error("Server.handleBrowserCheck: reading the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be read")

		return
	}

	writeJSON(w, http.StatusOK, browserCheck{Seen: seen})
}

// BrowserSeen reports whether the probe name with token (checked by the caller) was asked lately.
func (o *Ops) BrowserSeen(ctx context.Context, token string) (bool, error) {
	return o.queries.Asked(ctx, token+"."+rulefile.BrowserCheckDomain, time.Now().Add(-probeWithin))
}

type systemView struct {
	Version string `json:"version"`
	// DNSAddress is the address devices use as their DNS server.
	DNSAddress string `json:"dnsAddress,omitempty"`
	// Device is the board's model, when the machine names it.
	Device string `json:"device,omitempty"`
}

// handleSystem serves GET /api/system.
func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	writeJSON(w, http.StatusOK, s.System(r.Context(), local))
}

// System is the release, the board and the DNS address; local is the address the caller reached the
// panel on, nil when unknown.
func (o *Ops) System(ctx context.Context, local net.Addr) systemView {
	view := systemView{Version: version, Device: deviceModel()}

	if addr, ok := dnsAddress(ctx, local, outboundAddress); ok {
		view.DNSAddress = addr.String()
	}

	return view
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

// checkRoutes are /api/check, inside the session group: the setup wizard's checks and the site check.
func (s *Server) checkRoutes(r chi.Router) {
	r.Get("/", s.handleCheck)
	r.Get("/browser", s.handleBrowserCheck)
	r.Get("/site", s.handleSiteCheck)
}

// handleCheck serves GET /api/check: the setup wizard's last step.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = ""
	}

	writeJSON(w, http.StatusOK, s.Check(r.Context(), host))
}

// Check says whether DNS answers and the lists are loaded, and whether device (an IP address; empty to
// skip) sent queries to spikehog lately.
func (o *Ops) Check(ctx context.Context, device string) checkView {
	view := checkView{DNS: o.checkDNS(ctx)}

	if counts, err := o.blocky.ListCounts(ctx); err == nil {
		for _, n := range counts.Denylist {
			view.Lists.Entries += n
		}

		view.Lists.OK = view.Lists.Entries > 0
	}

	if device != "" {
		view.ThisDevice.IP = device

		counts, err := o.queries.Counts(ctx, QueryFilter{Clients: []string{device}, Since: time.Now().Add(-seenWithin)})
		if err != nil {
			o.log.Warn("Ops.Check: query log unavailable", "error", err)
		}

		view.ThisDevice.Seen = counts.All > 0
	}

	return view
}

func (o *Ops) checkDNS(ctx context.Context) dnsCheck {
	rtt, err := o.probeDNS(ctx)
	if err != nil {
		o.log.Warn("Ops.checkDNS: the DNS server does not answer", "addr", o.cfg.DNSAddr, "error", err)

		return dnsCheck{}
	}

	return dnsCheck{OK: true, Ms: max(rtt.Milliseconds(), 1)}
}

// errNoAnswer: the DNS server sent nothing back.
var errNoAnswer = errors.New("no answer")

// probeDNS asks the DNS server for checkDomain, which it answers itself, and returns how long it took.
func (o *Ops) probeDNS(ctx context.Context) (time.Duration, error) {
	return o.probeDNSAt(ctx, o.cfg.DNSAddr)
}

// probeDNSAt asks the spikehog at addr (host:port) for checkDomain.
func (o *Ops) probeDNSAt(ctx context.Context, addr string) (time.Duration, error) {
	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(checkDomain), dns.TypeA)

	client := &dns.Client{Timeout: checkTimeout}

	answer, rtt, err := client.ExchangeContext(ctx, msg, addr)
	if err != nil {
		return 0, err
	}

	if answer == nil {
		return 0, errNoAnswer
	}

	return rtt, nil
}
