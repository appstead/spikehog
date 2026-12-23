package dhcpd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

const (
	defaultPoll          = 2 * time.Second // how soon a saved setting or a probe request is seen
	defaultHeartbeat     = 5 * time.Minute // how often the status is rewritten while nothing changes
	defaultConflictEvery = time.Hour
	// after the interface was missing or the port busy; also how often a served interface is looked at again
	defaultRetry = 30 * time.Second
)

// Options configure Run.
type Options struct {
	Paths dhcpconf.Paths
	Log   *slog.Logger
	// Neighbours reads the host's neighbour table (IP → MAC) and its entries confirmed lately
	// (neigh.ReadLive); nil checks nothing.
	Neighbours func() (all, live map[string]string, err error)

	// for tests; zero values take the defaults
	now           func() time.Time
	poll          time.Duration
	heartbeat     time.Duration
	conflictEvery time.Duration
	retry         time.Duration
	net           network
}

// network is the host's: its interfaces and sockets. Tests replace it.
type network interface {
	// Interface returns the interface and its IPv4 addresses.
	Interface(name string) (*net.Interface, []netip.Addr, error)
	Listen(ctx context.Context, iface *net.Interface, src netip.Addr, port int) (packetConn, error)
	// Own are every address of this machine, to tell its own offers from other servers'.
	Own() map[netip.Addr]bool
}

// Run serves DHCP while the settings say so, answers probe requests and keeps the status, until ctx ends.
func Run(ctx context.Context, opts Options) error {
	s := newServer(opts)

	leases, err := dhcpconf.ReadLeases(opts.Paths.Leases())
	if err != nil {
		s.log.Error("dhcpd.Run: the saved leases are unreadable; starting without them", "error", err)
	}

	s.pool = NewPool(dhcpconf.Config{}, leases)
	s.handler = NewHandler(dhcpconf.Config{}, s.pool, s.log)

	tick := time.NewTicker(s.poll)
	defer tick.Stop()

	for {
		s.tick(ctx)

		select {
		case <-ctx.Done():
			s.stop()
			s.status.Serving = false
			s.writeStatus()

			return nil
		case <-tick.C:
		}
	}
}

type server struct {
	Options

	log *slog.Logger

	// mu guards what the serving goroutine shares with the loop: the handler and its pool.
	mu      sync.Mutex
	handler *Handler
	pool    *Pool

	cfg       dhcpconf.Config
	cfgRaw    []byte
	cfgOK     bool
	conn      packetConn
	ifIndex   int        // of the interface conn was opened on
	served    chan error // the serving goroutine's end
	nextOpen  time.Time
	nextLook  time.Time
	nextCheck time.Time
	status    dhcpconf.Status
	written   dhcpconf.Status
}

func newServer(opts Options) *server {
	s := &server{Options: opts, log: opts.Log}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.poll == 0 {
		s.poll = defaultPoll
	}
	if s.heartbeat == 0 {
		s.heartbeat = defaultHeartbeat
	}
	if s.conflictEvery == 0 {
		s.conflictEvery = defaultConflictEvery
	}
	if s.retry == 0 {
		s.retry = defaultRetry
	}
	if s.net == nil {
		s.net = hostNetwork{}
	}

	return s
}

// tick does one round: settings, serving, a probe request, the conflict check and the status.
func (s *server) tick(ctx context.Context) {
	s.loadConfig()

	if s.served != nil {
		select {
		case err := <-s.served:
			s.log.Error("dhcpd.serve: the socket failed; opening it again", "error", err)
			s.closeConn()
			s.status.Error = dhcpconf.ErrSocket
			s.nextOpen = s.now().Add(s.retry)
		default:
		}
	}

	s.checkInterface()

	if s.cfgOK && s.cfg.Enabled && s.conn == nil && !s.now().Before(s.nextOpen) {
		s.open(ctx)
	}

	s.report() // before the probes: each takes up to 10 s, and the user has just turned DHCP on

	s.answerProbe(ctx)
	s.checkConflict(ctx)
	s.report()
}

// report writes the status when it changed, or every heartbeat.
func (s *server) report() {
	s.status.Serving = s.conn != nil
	s.status.ReservedBusy = nil

	if s.conn != nil {
		s.mu.Lock()
		s.status.ReservedBusy = s.pool.ReservedBusy(s.now())
		s.mu.Unlock()
	}

	if !reflect.DeepEqual(s.status, s.written) || s.now().Sub(s.written.At) >= s.heartbeat {
		s.writeStatus()
	}
}

// checkInterface closes the socket when its interface is gone, came back with another index (a USB adapter
// plugged in again) or lost ServerIP: the socket would hear nothing, or hand out a dead DNS server.
func (s *server) checkInterface() {
	if s.conn == nil || s.now().Before(s.nextLook) {
		return
	}

	s.nextLook = s.now().Add(s.retry)

	iface, err := s.servedInterface()
	if err == nil && iface.Index == s.ifIndex {
		return
	}

	s.log.Warn("dhcpd: the network interface changed; opening the socket again", "interface", s.cfg.Interface,
		"error", err)
	s.stop()
	s.nextOpen = time.Time{}
}

// loadConfig applies the settings file when it changed.
func (s *server) loadConfig() {
	raw, err := os.ReadFile(s.Paths.Config())
	if errors.Is(err, os.ErrNotExist) {
		raw = nil
	} else if err != nil {
		s.log.Error("dhcpd: cannot read the settings", "error", err)

		return
	}

	if s.cfgRaw != nil && bytes.Equal(raw, s.cfgRaw) {
		return
	}

	s.cfgRaw = raw
	if raw == nil {
		s.cfgRaw = []byte{}
	}

	var cfg dhcpconf.Config
	if raw == nil {
		s.apply(dhcpconf.Config{})

		return
	}

	if err := json.Unmarshal(raw, &cfg); err != nil {
		s.reject(err)

		return
	}
	if err := cfg.Validate(); err != nil {
		s.reject(err)

		return
	}

	s.apply(cfg)
}

func (s *server) reject(err error) {
	s.log.Error("dhcpd: the settings are invalid; not serving", "error", err)
	s.stop()
	s.cfgOK = false
	s.status.Error = dhcpconf.ErrConfig
}

func (s *server) apply(cfg dhcpconf.Config) {
	moved := cfg.Interface != s.cfg.Interface || cfg.ServerIP != s.cfg.ServerIP
	if !cfg.Enabled || moved {
		s.stop()
	}

	s.cfg, s.cfgOK = cfg, true
	s.status.Error = ""
	s.nextOpen = time.Time{}

	s.mu.Lock()
	s.handler.Reconfigure(cfg)
	s.mu.Unlock()

	if cfg.Enabled {
		s.log.Info("dhcpd: settings applied", "interface", cfg.Interface, "range",
			cfg.RangeStart.String()+"-"+cfg.RangeEnd.String())
	}
}

// open starts serving on the configured interface.
func (s *server) open(ctx context.Context) {
	iface, err := s.servedInterface()
	if err != nil {
		s.fail(dhcpconf.ErrInterface, err)

		return
	}

	conn, err := s.net.Listen(ctx, iface, s.cfg.ServerIP, serverPort)
	if err != nil {
		s.fail(bindError(err), err)

		return
	}

	s.conn, s.ifIndex, s.status.Error = conn, iface.Index, ""
	s.nextLook = s.now().Add(s.retry)
	s.served = make(chan error, 1)
	s.nextCheck = s.now() // look for another server right away

	go func() { s.served <- s.serve(conn, iface.Index) }()

	s.log.Info("dhcpd: serving", "interface", iface.Name, "address", s.cfg.ServerIP)
}

// servedInterface is the configured interface, when it is there and has ServerIP.
func (s *server) servedInterface() (*net.Interface, error) {
	iface, addrs, err := s.net.Interface(s.cfg.Interface)
	if err != nil {
		return nil, fmt.Errorf("interface %s: %w", s.cfg.Interface, err)
	}

	if !slices.Contains(addrs, s.cfg.ServerIP) {
		return nil, fmt.Errorf("interface %s: %v is not an address of it", s.cfg.Interface, s.cfg.ServerIP)
	}

	return iface, nil
}

func (s *server) fail(code string, err error) {
	if s.status.Error != code {
		s.log.Error("dhcpd: cannot serve; trying again later", "reason", code, "error", err)
	}

	s.status.Error = code
	s.nextOpen = s.now().Add(s.retry)
}

// serve answers requests on conn until it is closed.
func (s *server) serve(conn packetConn, ifIndex int) error {
	buf := make([]byte, maxPacket)

	for {
		n, in, _, err := conn.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		if in != ifIndex {
			continue
		}

		req, err := dhcpv4.FromBytes(buf[:n])
		if err != nil {
			continue
		}

		s.mu.Lock()
		out := s.handler.Handle(req, s.now(), s.inUse())

		var leases []dhcpconf.Lease
		if out.LeasesChanged {
			leases = s.pool.Leases()
		}
		s.mu.Unlock()

		// a lease is saved before it is acked, so a power cut cannot leave a device on an address spikehog
		// has forgotten (RFC 2131 4.3.1)
		if leases != nil {
			if err := dhcpconf.WriteLeases(s.Paths.Leases(), leases); err != nil {
				s.log.Error("dhcpd.serve: cannot save the leases", "error", err)
			}
		}

		if out.Reply != nil {
			if err := conn.WriteTo(out.Reply.ToBytes(), out.To); err != nil {
				s.log.Warn("dhcpd.serve: cannot send a reply", "to", out.To, "error", err)
			}
		}
	}
}

// inUse reads the neighbour table once, the first time an address is checked.
func (s *server) inUse() InUse {
	if s.Neighbours == nil {
		return nil
	}

	var (
		all, live map[string]string
		read      bool
	)

	return func(ip netip.Addr, mac string) Presence {
		if !read {
			read = true

			var err error
			if all, live, err = s.Neighbours(); err != nil {
				s.log.Debug("dhcpd: no neighbour table", "error", err)
			}
		}

		key := ip.String()
		if other, ok := live[key]; ok && other != mac {
			return Live
		}
		if other, ok := all[key]; ok && other != mac {
			return Stale
		}

		return Absent
	}
}

func (s *server) stop() {
	if s.conn == nil {
		return
	}

	s.closeConn()

	if err := <-s.served; err != nil {
		s.log.Warn("dhcpd: the socket failed while it was being closed", "error", err)
	}

	s.served = nil
	s.log.Info("dhcpd: stopped serving")
}

func (s *server) closeConn() {
	if err := s.conn.Close(); err != nil {
		s.log.Debug("dhcpd: closing the socket", "error", err)
	}

	s.conn = nil
}

// answerProbe runs a probe the panel asked for and was not answered yet.
func (s *server) answerProbe(ctx context.Context) {
	var req dhcpconf.ProbeRequest
	if err := dhcpconf.Read(s.Paths.ProbeRequest(), &req); err != nil {
		if !errors.Is(err, dhcpconf.ErrNotFound) {
			s.log.Warn("dhcpd: unreadable probe request", "error", err)
		}

		return
	}

	var done dhcpconf.ProbeResult
	if err := dhcpconf.Read(s.Paths.ProbeResult(), &done); err == nil && done.ID == req.ID {
		return
	}

	res := dhcpconf.ProbeResult{ID: req.ID, Interface: req.Interface, Servers: []netip.Addr{}}
	res.Servers, res.Error = s.probe(ctx, req.Interface)
	res.At = s.now()

	if ctx.Err() != nil {
		return // cut short by the shutdown; the next start runs it again
	}

	if err := dhcpconf.Write(s.Paths.ProbeResult(), res); err != nil {
		s.log.Error("dhcpd: cannot save the probe result", "error", err)
	}
}

// probe looks for DHCP servers on iface and returns them, or why it could not.
func (s *server) probe(ctx context.Context, name string) ([]netip.Addr, string) {
	iface, _, err := s.net.Interface(name)
	if err != nil {
		return []netip.Addr{}, dhcpconf.ErrInterface
	}

	conn, err := s.net.Listen(ctx, iface, netip.Addr{}, clientPort)
	if err != nil {
		s.log.Warn("dhcpd.probe: cannot listen for offers", "error", err)

		return []netip.Addr{}, bindError(err)
	}
	defer conn.Close()

	// a shutdown does not wait for the probe: Docker kills the container, DNS included, after 10 s
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	servers, err := probe(conn, s.net.Own(), probeRounds())
	if ctx.Err() != nil {
		return []netip.Addr{}, dhcpconf.ErrSocket
	}
	if err != nil {
		s.log.Warn("dhcpd.probe: failed", "error", err)

		return []netip.Addr{}, dhcpconf.ErrSocket
	}

	if servers == nil {
		servers = []netip.Addr{}
	}

	return servers, ""
}

// checkConflict looks for another DHCP server while this one serves.
func (s *server) checkConflict(ctx context.Context) {
	if s.conn == nil || s.now().Before(s.nextCheck) {
		return
	}

	s.nextCheck = s.now().Add(s.conflictEvery)

	servers, code := s.probe(ctx, s.cfg.Interface)
	if code != "" || len(servers) == 0 {
		return
	}

	s.log.Warn("dhcpd: another DHCP server answers on the network", "server", servers[0])
	s.status.Conflict = &dhcpconf.Conflict{Server: servers[0], At: s.now()}
}

func (s *server) writeStatus() {
	s.status.At = s.now()
	if err := dhcpconf.Write(s.Paths.Status(), s.status); err != nil {
		s.log.Error("dhcpd: cannot save the status", "error", err)

		return
	}

	s.written = s.status
}

// hostNetwork is the machine's own.
type hostNetwork struct{}

func (hostNetwork) Interface(name string) (*net.Interface, []netip.Addr, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, nil, err
	}

	addrs, err := iface.Addrs()
	if err != nil {
		return nil, nil, err
	}

	return iface, ipv4Of(addrs), nil
}

func (hostNetwork) Listen(ctx context.Context, iface *net.Interface, src netip.Addr, port int) (packetConn, error) {
	return listenUDP(ctx, iface, src, port)
}

func (hostNetwork) Own() map[netip.Addr]bool {
	own := map[netip.Addr]bool{}

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return own
	}

	for _, a := range ipv4Of(addrs) {
		own[a] = true
	}

	return own
}

func ipv4Of(addrs []net.Addr) []netip.Addr {
	var out []netip.Addr

	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip := addr(n.IP); ip.IsValid() {
				out = append(out, ip)
			}
		}
	}

	return out
}
