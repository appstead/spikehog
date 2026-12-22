package panel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
	"github.com/0xERR0R/blocky/spikehog/layout"
)

const (
	// dhcpProbeWait covers spikehog-dns noticing the DHCP directory (5 s), spikehog-dhcp's poll (2 s) and the
	// probe itself (3 s).
	dhcpProbeWait = 30 * time.Second
	dhcpProbePoll = 250 * time.Millisecond
	// dhcpProbeFresh is how old a probe may be when DHCP is turned on.
	dhcpProbeFresh = 10 * time.Minute
	// dhcpStatusFresh: spikehog-dhcp rewrites its status every 5 minutes; older means it is not running.
	dhcpStatusFresh = 11 * time.Minute
	dhcpWatchEvery  = time.Minute
	// dhcpConflictNews: a conflict found longer ago than this is not news when the panel starts.
	dhcpConflictNews = 2 * time.Hour
	// dhcpConflictAgain: a conflict that goes on is told again this often; spikehog-dhcp finds it every hour.
	dhcpConflictAgain = 24 * time.Hour

	procNetRoute = "/proc/net/route"
	probeIDBytes = 8
)

var (
	// ErrDHCPUnsupported: this platform has no DHCP server of spikehog's (macOS).
	ErrDHCPUnsupported = errors.New("the DHCP server is not available on this platform")
	// ErrDHCPNotRunning: spikehog-dhcp did not answer a probe in time.
	ErrDHCPNotRunning = errors.New("the DHCP service did not answer")
	// ErrDHCPProbeNeeded: turning DHCP on needs a recent check of the network for other DHCP servers.
	ErrDHCPProbeNeeded = errors.New("check the network for other DHCP servers first")
	// ErrDHCPProbeFailed: the check could not run; turning DHCP on then needs the user's override.
	ErrDHCPProbeFailed = errors.New("the network check failed")
	// ErrDHCPNotSetUp: a fixed address needs the DHCP settings to check it against.
	ErrDHCPNotSetUp = errors.New("the DHCP server is not set up")
	// ErrBadFixedIP: not a free host address of the DHCP network.
	ErrBadFixedIP = errors.New("the address is not free in the DHCP network")
)

// OtherDHCPServerError: another DHCP server answers, so turning spikehog's on would break the network.
type OtherDHCPServerError struct{ Server netip.Addr }

func (e *OtherDHCPServerError) Error() string {
	return "another DHCP server answers on the network: " + e.Server.String()
}

// dhcpNetwork is what the machine's default route says about the network.
type dhcpNetwork struct {
	Interface string
	Self      netip.Prefix // this machine's address and the network's size
	Router    netip.Addr
}

// dhcpService is the panel's side of spikehog-dhcp: it writes the settings and probe requests, and reads
// the leases and the status.
type dhcpService struct {
	paths     dhcpconf.Paths
	supported bool
	network   func() (dhcpNetwork, error)
	now       func() time.Time
	probeWait time.Duration

	// mu keeps config.json writes in order: the settings and the devices' fixed addresses both rewrite it.
	mu sync.Mutex
	// conflictTold is the other server the user was told about, and when; zero when there is no conflict.
	conflictTold dhcpconf.Conflict
}

func newDHCPService(dataDir string) *dhcpService {
	return &dhcpService{
		paths:     dhcpconf.PathsIn(dataDir),
		supported: layout.Platform != "macos",
		network:   hostDHCPNetwork,
		now:       time.Now,
		probeWait: dhcpProbeWait,
	}
}

// dhcpView is GET /api/dhcp.
type dhcpView struct {
	Supported bool `json:"supported"`
	// Config is nil until the DHCP server was set up; Proposal, values read from the current network.
	Config   *dhcpconf.Config `json:"config"`
	Proposal *dhcpconf.Config `json:"proposal"`
	// Running: spikehog-dhcp reported lately; Status is its last report.
	Running bool                  `json:"running"`
	Status  *dhcpconf.Status      `json:"status"`
	Probe   *dhcpconf.ProbeResult `json:"probe"`
	// Leases counts the devices holding an address now.
	Leases int `json:"leases"`
}

// DHCP is the DHCP server's settings and state.
func (o *Ops) DHCP() (dhcpView, error) {
	d := o.dhcp
	view := dhcpView{Supported: d.supported}

	if !d.supported {
		return view, nil
	}

	cfg, ok, err := d.config()
	if err != nil {
		return view, err
	}

	if ok {
		view.Config = &cfg
	}

	if n, err := d.network(); err == nil {
		p := dhcpconf.Propose(n.Interface, n.Self, n.Router)
		view.Proposal = &p
	} else {
		o.log.Debug("Ops.DHCP: no proposal from the default route", "error", err)
	}

	var st dhcpconf.Status
	if err := readOptional(d.paths.Status(), &st); err != nil {
		return view, err
	} else if !st.At.IsZero() {
		view.Status = &st
		view.Running = d.now().Sub(st.At) <= dhcpStatusFresh
	}

	var probe dhcpconf.ProbeResult
	if err := readOptional(d.paths.ProbeResult(), &probe); err != nil {
		return view, err
	} else if probe.ID != "" {
		view.Probe = &probe
	}

	leases, err := dhcpconf.ReadLeases(d.paths.Leases())
	if err != nil {
		return view, err
	}

	for _, l := range leases {
		if l.Active(d.now()) {
			view.Leases++
		}
	}

	return view, nil
}

// readOptional reads a file that may not exist yet; v keeps its zero value then.
func readOptional(path string, v any) error {
	if err := dhcpconf.Read(path, v); err != nil && !errors.Is(err, dhcpconf.ErrNotFound) {
		return err
	}

	return nil
}

// config reads the settings; ok is false until DHCP was set up.
func (d *dhcpService) config() (cfg dhcpconf.Config, ok bool, err error) {
	err = dhcpconf.Read(d.paths.Config(), &cfg)
	if errors.Is(err, dhcpconf.ErrNotFound) {
		return cfg, false, nil
	}

	return cfg, err == nil, err
}

// ProbeDHCP asks spikehog-dhcp to look for DHCP servers on iface and waits for the answer. The first probe
// creates the DHCP directory, which is what makes spikehog-dns start spikehog-dhcp.
func (o *Ops) ProbeDHCP(ctx context.Context, iface string) (dhcpconf.ProbeResult, error) {
	d := o.dhcp
	if !d.supported {
		return dhcpconf.ProbeResult{}, ErrDHCPUnsupported
	}

	if err := dhcpconf.ValidInterface(iface); err != nil {
		return dhcpconf.ProbeResult{}, err
	}

	id := make([]byte, probeIDBytes)
	_, _ = rand.Read(id) // crypto/rand.Read never fails
	req := dhcpconf.ProbeRequest{ID: hex.EncodeToString(id), Interface: iface}

	if err := dhcpconf.Write(d.paths.ProbeRequest(), req); err != nil {
		return dhcpconf.ProbeResult{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, d.probeWait)
	defer cancel()

	tick := time.NewTicker(dhcpProbePoll)
	defer tick.Stop()

	for {
		var res dhcpconf.ProbeResult
		if err := readOptional(d.paths.ProbeResult(), &res); err != nil {
			return res, err
		}

		if res.ID == req.ID {
			return res, nil
		}

		select {
		case <-ctx.Done():
			return dhcpconf.ProbeResult{}, ErrDHCPNotRunning
		case <-tick.C:
		}
	}
}

// DHCPSettings are what the user sets: the config without the reservations, which come from the devices'
// fixed addresses. Override turns DHCP on although the network check failed to run.
type DHCPSettings struct {
	Enabled      bool
	Interface    string
	ServerIP     netip.Addr
	Subnet       netip.Prefix
	Router       netip.Addr
	RangeStart   netip.Addr
	RangeEnd     netip.Addr
	LeaseSeconds int
	Override     bool
}

// SetDHCP saves the DHCP settings. Turning DHCP on needs a recent probe of that interface that found no
// other server; a probe that could not run needs set.Override.
func (o *Ops) SetDHCP(set DHCPSettings) (dhcpView, error) {
	d := o.dhcp
	if !d.supported {
		return dhcpView{}, ErrDHCPUnsupported
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	old, wasSetUp, err := d.config()
	if err != nil {
		return dhcpView{}, err
	}

	cfg := dhcpconf.Config{
		Enabled: set.Enabled, Interface: set.Interface, ServerIP: set.ServerIP, Subnet: set.Subnet,
		Router: set.Router, RangeStart: set.RangeStart, RangeEnd: set.RangeEnd, LeaseSeconds: set.LeaseSeconds,
		Reservations: o.devices.Reservations(),
	}

	if err := cfg.Validate(); err != nil {
		return dhcpView{}, err
	}

	if cfg.Enabled && (!wasSetUp || !old.Enabled || old.Interface != cfg.Interface) {
		if err := d.cleared(cfg.Interface, set.Override); err != nil {
			return dhcpView{}, err
		}
	}

	if err := dhcpconf.Write(d.paths.Config(), cfg); err != nil {
		return dhcpView{}, err
	}

	o.log.Info("Ops.SetDHCP: saved", "enabled", cfg.Enabled, "interface", cfg.Interface)

	return o.DHCP()
}

// cleared says whether the last probe lets DHCP be turned on at iface.
func (d *dhcpService) cleared(iface string, override bool) error {
	var probe dhcpconf.ProbeResult
	if err := readOptional(d.paths.ProbeResult(), &probe); err != nil {
		return err
	}

	switch {
	case probe.ID == "" || probe.Interface != iface || d.now().Sub(probe.At) > dhcpProbeFresh:
		return ErrDHCPProbeNeeded
	case len(probe.Servers) > 0:
		return &OtherDHCPServerError{Server: probe.Servers[0]}
	case probe.Error != "" && !override:
		return fmt.Errorf("%w: %s", ErrDHCPProbeFailed, probe.Error)
	}

	return nil
}

// reservedBusy are the fixed addresses another device uses now, as spikehog-dhcp last reported.
func (d *dhcpService) reservedBusy() []string {
	var st dhcpconf.Status
	if !d.supported || readOptional(d.paths.Status(), &st) != nil || !st.Serving ||
		d.now().Sub(st.At) > dhcpStatusFresh {
		return nil
	}

	out := make([]string, len(st.ReservedBusy))
	for i, ip := range st.ReservedBusy {
		out[i] = ip.String()
	}

	return out
}

// configured: DHCP is available here and was set up, on or off.
func (d *dhcpService) configured() bool {
	if !d.supported {
		return false
	}

	_, err := os.Stat(d.paths.Config())

	return err == nil
}

// checkFixedIP says whether ip can be a device's fixed address.
func (d *dhcpService) checkFixedIP(ip netip.Addr) error {
	cfg, ok, err := d.config()
	if err != nil {
		return err
	}

	if !ok {
		return ErrDHCPNotSetUp
	}

	if !dhcpconf.Usable(cfg.Subnet, ip) || ip == cfg.ServerIP || ip == cfg.Router {
		return ErrBadFixedIP
	}

	return nil
}

// syncReservations writes the devices' fixed addresses into the DHCP settings, when there are settings.
func (o *Ops) syncReservations() error {
	d := o.dhcp
	if !d.supported {
		return nil
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	cfg, ok, err := d.config()
	if err != nil || !ok {
		return err
	}

	res := o.devices.Reservations()
	if slices.Equal(res, cfg.Reservations) {
		return nil
	}

	cfg.Reservations = res
	if err := cfg.Validate(); err != nil {
		return err
	}

	return dhcpconf.Write(d.paths.Config(), cfg)
}

// leaseHostnames maps a MAC address to the host name its device gave when it took its lease.
func (d *dhcpService) leaseHostnames() map[string]string {
	if !d.supported {
		return nil
	}

	leases, err := dhcpconf.ReadLeases(d.paths.Leases())
	if err != nil || len(leases) == 0 {
		return nil
	}

	names := make(map[string]string, len(leases))
	for _, l := range leases {
		if l.Hostname != "" {
			names[l.MAC] = l.Hostname
		}
	}

	return names
}

// watchDHCP tells the user when spikehog-dhcp finds another DHCP server on the network. There is no switch
// for it: two DHCP servers hand out clashing addresses, so it is always worth a message.
func (o *Ops) watchDHCP(ctx context.Context) {
	if !o.dhcp.supported {
		return
	}

	ticker := time.NewTicker(dhcpWatchEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			o.dhcpRound(ctx)
		}
	}
}

func (o *Ops) dhcpRound(ctx context.Context) {
	d := o.dhcp

	var st dhcpconf.Status
	if err := readOptional(d.paths.Status(), &st); err != nil {
		o.log.Warn("Ops.dhcpRound: the DHCP status cannot be read", "error", err)

		return
	}

	c := st.Conflict
	if c == nil || !st.Serving || d.now().Sub(c.At) > dhcpConflictNews {
		d.conflictTold = dhcpconf.Conflict{}

		return
	}

	if d.conflictTold.Server == c.Server && d.now().Sub(d.conflictTold.At) < dhcpConflictAgain {
		return
	}

	got := o.notify.notify(ctx, eventDHCP, fmt.Sprintf(tr(o.lang(),
		"spikehog: у мережі відповідає ще один DHCP-сервер (%s). Два сервери роздають адреси, що конфліктують: "+
			"вимкніть DHCP на роутері.",
		"spikehog: another DHCP server answers in the network (%s). Two servers hand out conflicting addresses: "+
			"turn DHCP off on the router."), c.Server))
	if got != deliveryFailed {
		d.conflictTold = dhcpconf.Conflict{Server: c.Server, At: d.now()}
	}
}

// hostDHCPNetwork reads the default route and this machine's address on its interface.
func hostDHCPNetwork() (dhcpNetwork, error) {
	f, err := os.Open(procNetRoute)
	if err != nil {
		return dhcpNetwork{}, err
	}
	defer f.Close()

	iface, gw, err := dhcpconf.ParseDefaultRoute(f)
	if err != nil {
		return dhcpNetwork{}, err
	}

	ifi, err := net.InterfaceByName(iface)
	if err != nil {
		return dhcpNetwork{}, err
	}

	addrs, err := ifi.Addrs()
	if err != nil {
		return dhcpNetwork{}, err
	}

	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}

		ip, ok := netip.AddrFromSlice(n.IP)
		ones, _ := n.Mask.Size()

		if ok && ip.Unmap().Is4() {
			self := netip.PrefixFrom(ip.Unmap(), ones)
			if self.Contains(gw) {
				return dhcpNetwork{Interface: iface, Self: self, Router: gw}, nil
			}
		}
	}

	return dhcpNetwork{}, fmt.Errorf("no IPv4 address of %s holds the router %v", iface, gw)
}
