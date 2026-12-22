// Package dhcpconf is the format of the files in <data>/dhcp shared by the panel, which writes the settings
// and asks for network checks, and spikehog-dhcp, which serves addresses and writes the leases and its state.
package dhcpconf

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0xERR0R/blocky/spikehog/atomicfile"
)

const (
	// FileMode is for every file here: the leases name the network's devices.
	FileMode = 0o600
	// DirMode lets spikehog-dhcp and the panel, the same account, share the directory.
	DirMode = 0o700

	DefaultLease = 12 * time.Hour // a short crash of spikehog-dhcp then drops nobody
	MinLease     = 5 * time.Minute
	MaxLease     = 7 * 24 * time.Hour

	MaxReservations = 1000
	maxRangeSize    = 1 << 16
	minPrefixBits   = 16
	maxPrefixBits   = 30
	maxIfaceName    = 15 // IFNAMSIZ - 1
	ipv4Bits        = 32
)

// Dir is where the files live; spikehog-dns starts spikehog-dhcp once it exists.
func Dir(dataDir string) string { return filepath.Join(dataDir, "dhcp") }

// Paths of the files in Dir.
type Paths struct{ dir string }

func PathsIn(dataDir string) Paths { return Paths{dir: Dir(dataDir)} }

func (p Paths) Dir() string { return p.dir }

// Config is written by the panel.
func (p Paths) Config() string { return filepath.Join(p.dir, "config.json") }

// Leases and Status are written by spikehog-dhcp.
func (p Paths) Leases() string { return filepath.Join(p.dir, "leases.json") }
func (p Paths) Status() string { return filepath.Join(p.dir, "status.json") }

// ProbeRequest is written by the panel to ask for a network check; spikehog-dhcp answers in ProbeResult.
func (p Paths) ProbeRequest() string { return filepath.Join(p.dir, "probe-request.json") }
func (p Paths) ProbeResult() string  { return filepath.Join(p.dir, "probe.json") }

// Config is what spikehog-dhcp serves. Addresses are IPv4.
type Config struct {
	Enabled bool `json:"enabled"`
	// Interface is the host's network interface to serve on; ServerIP, this machine's address on it, is the
	// DNS server devices get and the DHCP server identifier.
	Interface string       `json:"interface"`
	ServerIP  netip.Addr   `json:"serverIp"`
	Subnet    netip.Prefix `json:"subnet"`
	Router    netip.Addr   `json:"router"`
	// RangeStart and RangeEnd, both inclusive, bound the addresses given out to devices without a reservation.
	RangeStart   netip.Addr    `json:"rangeStart"`
	RangeEnd     netip.Addr    `json:"rangeEnd"`
	LeaseSeconds int           `json:"leaseSeconds"`
	Reservations []Reservation `json:"reservations"`
}

// Reservation is a fixed address for a device, by its MAC address (lower case, colons).
type Reservation struct {
	MAC string     `json:"mac"`
	IP  netip.Addr `json:"ip"`
}

// Lease returns the lease time.
func (c Config) Lease() time.Duration { return time.Duration(c.LeaseSeconds) * time.Second }

// FieldError names the setting that is wrong; the panel maps Field to its own text.
type FieldError struct {
	Field  string
	Reason string
}

func (e *FieldError) Error() string { return "dhcp " + e.Field + ": " + e.Reason }

func bad(field, reason string) error { return &FieldError{Field: field, Reason: reason} }

// Validate checks a config whether or not it is enabled, so a saved config can always be enabled later.
func (c Config) Validate() error {
	if err := ValidInterface(c.Interface); err != nil {
		return err
	}

	sub := c.Subnet
	if !sub.IsValid() || !sub.Addr().Is4() || sub.Bits() < minPrefixBits || sub.Bits() > maxPrefixBits ||
		sub.Masked() != sub {
		return bad("subnet", fmt.Sprintf("an IPv4 network from /%d to /%d", minPrefixBits, maxPrefixBits))
	}

	for field, ip := range map[string]netip.Addr{"serverIp": c.ServerIP, "router": c.Router,
		"rangeStart": c.RangeStart, "rangeEnd": c.RangeEnd} {
		if !Usable(sub, ip) {
			return bad(field, "not a host address in "+sub.String())
		}
	}

	if c.Router == c.ServerIP {
		return bad("router", "the same address as this machine")
	}

	if err := c.validRange(); err != nil {
		return err
	}

	if d := c.Lease(); d < MinLease || d > MaxLease {
		return bad("leaseSeconds", fmt.Sprintf("from %v to %v", MinLease, MaxLease))
	}

	return c.validReservations()
}

// ValidInterface checks an interface name before it reaches a file or a socket.
func ValidInterface(name string) error {
	if name == "" || len(name) > maxIfaceName || strings.ContainsAny(name, "/ \t\n\x00") {
		return bad("interface", "not an interface name")
	}

	return nil
}

func (c Config) validRange() error {
	if c.RangeEnd.Less(c.RangeStart) {
		return bad("rangeEnd", "before the start")
	}

	if size := rangeSize(c.RangeStart, c.RangeEnd); size > maxRangeSize {
		return bad("rangeEnd", fmt.Sprintf("more than %d addresses", maxRangeSize))
	}

	for field, ip := range map[string]netip.Addr{"serverIp": c.ServerIP, "router": c.Router} {
		if c.InRange(ip) {
			return bad(field, "inside the range given out")
		}
	}

	return nil
}

func (c Config) validReservations() error {
	if len(c.Reservations) > MaxReservations {
		return bad("reservations", fmt.Sprintf("more than %d", MaxReservations))
	}

	macs := make(map[string]bool, len(c.Reservations))
	ips := make(map[netip.Addr]bool, len(c.Reservations))

	for _, r := range c.Reservations {
		if NormalMAC(r.MAC) != r.MAC || r.MAC == "" {
			return bad("reservations", "a MAC address is not lower-case EUI-48 with colons")
		}
		if !Usable(c.Subnet, r.IP) || r.IP == c.ServerIP || r.IP == c.Router {
			return bad("reservations", r.IP.String()+" is not free in "+c.Subnet.String())
		}
		if macs[r.MAC] || ips[r.IP] {
			return bad("reservations", "a MAC address or an address is reserved twice")
		}

		macs[r.MAC], ips[r.IP] = true, true
	}

	return nil
}

// InRange reports whether ip is in the range given out, ends included.
func (c Config) InRange(ip netip.Addr) bool {
	return ip.Is4() && !ip.Less(c.RangeStart) && !c.RangeEnd.Less(ip)
}

// Reserved returns the address reserved for mac.
func (c Config) Reserved(mac string) (netip.Addr, bool) {
	for _, r := range c.Reservations {
		if r.MAC == mac {
			return r.IP, true
		}
	}

	return netip.Addr{}, false
}

// ReservedFor returns the MAC address ip is reserved for.
func (c Config) ReservedFor(ip netip.Addr) (string, bool) {
	for _, r := range c.Reservations {
		if r.IP == ip {
			return r.MAC, true
		}
	}

	return "", false
}

// Usable reports whether ip is an IPv4 host address of sub: inside it, and neither its network nor its
// broadcast address.
func Usable(sub netip.Prefix, ip netip.Addr) bool {
	if !ip.Is4() || !sub.Contains(ip) {
		return false
	}

	return ip != sub.Masked().Addr() && ip != Broadcast(sub)
}

// Broadcast is the last address of sub.
func Broadcast(sub netip.Prefix) netip.Addr {
	host := uint32(1)<<(ipv4Bits-sub.Bits()) - 1

	return fromU32(u32(sub.Masked().Addr()) | host)
}

func rangeSize(start, end netip.Addr) int { return int(u32(end)) - int(u32(start)) + 1 }

// u32 and fromU32 turn an IPv4 address into a number and back, for range arithmetic.
func u32(a netip.Addr) uint32 {
	b := a.As4()

	return binary.BigEndian.Uint32(b[:])
}

func fromU32(v uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)

	return netip.AddrFrom4(b)
}

// NormalMAC returns an EUI-48 address as lower case with colons, or "" when it is not one.
func NormalMAC(s string) string {
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 || hw[0]&1 != 0 { // multicast addresses name no device
		return ""
	}

	return hw.String()
}

// Lease is an address given to a device. Expired leases are kept for a while, so a device that returns gets
// its old address back.
type Lease struct {
	MAC      string     `json:"mac"`
	IP       netip.Addr `json:"ip"`
	Hostname string     `json:"hostname,omitempty"`
	Expires  time.Time  `json:"expires"`
}

// Active reports whether the lease still holds at now.
func (l Lease) Active(now time.Time) bool { return now.Before(l.Expires) }

type leasesFile struct {
	Version int     `json:"version"`
	Leases  []Lease `json:"leases"`
}

const leasesVersion = 1

// Status is spikehog-dhcp's state.
type Status struct {
	// At is when it was written; spikehog-dhcp rewrites it every few minutes while it runs.
	At      time.Time `json:"at"`
	Serving bool      `json:"serving"`
	// Error is why it does not serve although enabled: one of the Err* codes.
	Error string `json:"error,omitempty"`
	// Conflict is the last time another DHCP server answered on the network while this one served.
	Conflict *Conflict `json:"conflict,omitempty"`
	// ReservedBusy are the reserved addresses their devices cannot have now: another device uses them.
	ReservedBusy []netip.Addr `json:"reservedBusy,omitempty"`
}

// Status error codes.
const (
	ErrInterface  = "interface_missing" // no such interface, or ServerIP is not on it
	ErrPort       = "port_busy"         // another program has port 67
	ErrPermission = "permission"        // no right to bind port 67
	ErrConfig     = "bad_config"
	ErrSocket     = "socket"
)

// Conflict is another DHCP server seen on the network.
type Conflict struct {
	Server netip.Addr `json:"server"`
	At     time.Time  `json:"at"`
}

// ProbeRequest asks spikehog-dhcp to look for DHCP servers on an interface. ID ties the answer to it.
type ProbeRequest struct {
	ID        string `json:"id"`
	Interface string `json:"interface"`
}

// ProbeResult lists the DHCP servers that answered, this one left out. Error is set when the check could
// not run (one of the Err* codes): then Servers says nothing.
type ProbeResult struct {
	ID        string       `json:"id"`
	Interface string       `json:"interface"`
	At        time.Time    `json:"at"`
	Servers   []netip.Addr `json:"servers"`
	Error     string       `json:"error,omitempty"`
}

// ErrNotFound is a file that does not exist yet.
var ErrNotFound = errors.New("not found")

// Read decodes the JSON file at path into v.
func Read(path string, v any) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}

	return nil
}

// Write encodes v and replaces the file at path, creating Dir when needed.
func Write(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}

	if err := os.MkdirAll(filepath.Dir(path), DirMode); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}

	return atomicfile.Write(path, raw, FileMode)
}

// ReadLeases returns the leases at path, none when the file does not exist yet.
func ReadLeases(path string) ([]Lease, error) {
	var f leasesFile
	if err := Read(path, &f); errors.Is(err, ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	if f.Version != leasesVersion {
		return nil, fmt.Errorf("leases version %d, want %d", f.Version, leasesVersion)
	}

	return f.Leases, nil
}

// WriteLeases replaces the leases at path, sorted by address.
func WriteLeases(path string, leases []Lease) error {
	sorted := slices.Clone(leases)
	slices.SortFunc(sorted, func(a, b Lease) int { return a.IP.Compare(b.IP) })

	return Write(path, leasesFile{Version: leasesVersion, Leases: sorted})
}
