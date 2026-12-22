// Package dhcpd is spikehog's DHCPv4 server: it gives devices an address, the router and spikehog as their
// DNS server. spikehog-dhcp runs it; the panel configures it through spikehog/dhcpconf.
package dhcpd

import (
	"net/netip"
	"slices"
	"time"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

const (
	// offerHold keeps an offered address for its device while the device decides.
	offerHold = time.Minute
	// declineHold keeps an address a device found in use (DHCPDECLINE) or another device answers on out of
	// the pool.
	declineHold = time.Hour
	// stopgapLease is for a device whose reserved address is taken: it soon asks again and moves there.
	stopgapLease = dhcpconf.MinLease
	// keepExpired is how long an expired lease is remembered, so a device that returns gets its address back.
	keepExpired = 30 * 24 * time.Hour
)

// Presence is what the host's neighbour table says about an address and other devices than the asking one.
type Presence int

const (
	Absent Presence = iota // no other device
	Stale                  // another device had it once; it may have left long ago
	Live                   // another device answers on it now
)

// InUse looks for another device than mac on ip; nil finds none.
type InUse func(ip netip.Addr, mac string) Presence

func (f InUse) look(ip netip.Addr, mac string) Presence {
	if f == nil {
		return Absent
	}

	return f(ip, mac)
}

// Pool decides which device gets which address. It is not safe for concurrent use.
type Pool struct {
	cfg      dhcpconf.Config
	leases   map[string]dhcpconf.Lease // by MAC, expired ones too
	offers   map[string]offer          // by MAC
	declined map[netip.Addr]time.Time  // until when
}

type offer struct {
	ip    netip.Addr
	until time.Time
}

// NewPool starts a pool from the saved leases.
func NewPool(cfg dhcpconf.Config, leases []dhcpconf.Lease) *Pool {
	p := &Pool{
		cfg:      cfg,
		leases:   make(map[string]dhcpconf.Lease, len(leases)),
		offers:   map[string]offer{},
		declined: map[netip.Addr]time.Time{},
	}

	for _, l := range leases {
		if dhcpconf.NormalMAC(l.MAC) == l.MAC && l.IP.Is4() {
			p.leases[l.MAC] = l
		}
	}

	return p
}

// Reconfigure applies new settings. Leases stay; one that no longer fits is refused at its next renewal.
func (p *Pool) Reconfigure(cfg dhcpconf.Config) {
	p.cfg = cfg
	clear(p.offers)
}

// Leases returns every remembered lease.
func (p *Pool) Leases() []dhcpconf.Lease {
	out := make([]dhcpconf.Lease, 0, len(p.leases))
	for _, l := range p.leases {
		out = append(out, l)
	}

	return out
}

// Offer picks an address for mac: its reservation, else the address it had, else the one it asks for, else
// a free one. False when the range is full.
func (p *Pool) Offer(mac string, requested netip.Addr, now time.Time, inUse InUse) (netip.Addr, bool) {
	p.expire(now)

	ip, ok := p.pick(mac, requested, now, inUse)
	if ok {
		p.offers[mac] = offer{ip: ip, until: now.Add(offerHold)}
	}

	return ip, ok
}

func (p *Pool) pick(mac string, requested netip.Addr, now time.Time, inUse InUse) (netip.Addr, bool) {
	if ip, ok := p.reservation(mac, now); ok {
		return ip, true
	}

	if l, ok := p.leases[mac]; ok && p.dynamicFree(l.IP, mac, now, inUse) {
		return l.IP, true
	}

	if requested.IsValid() && p.dynamicFree(requested, mac, now, inUse) {
		return requested, true
	}

	return p.free(mac, now, inUse)
}

// reservation returns mac's reserved address, unless another device uses it now: Offer, Ack and the lease
// time all treat mac as a device without a reservation until it is free.
func (p *Pool) reservation(mac string, now time.Time) (netip.Addr, bool) {
	ip, ok := p.cfg.Reserved(mac)

	return ip, ok && !p.busy(ip, mac, now)
}

// busy reports whether mac cannot have its reserved address ip: another device holds it, or mac declined it.
func (p *Pool) busy(ip netip.Addr, mac string, now time.Time) bool {
	return p.heldByOther(ip, mac, now) || now.Before(p.declined[ip])
}

// ReservedBusy are the reserved addresses their devices cannot have now, in order.
func (p *Pool) ReservedBusy(now time.Time) []netip.Addr {
	var out []netip.Addr

	for _, r := range p.cfg.Reservations {
		if p.busy(r.IP, r.MAC, now) {
			out = append(out, r.IP)
		}
	}

	slices.SortFunc(out, netip.Addr.Compare)

	return out
}

// LeaseTime is how long mac may keep the address it is given now.
func (p *Pool) LeaseTime(mac string, now time.Time) time.Duration {
	if ip, ok := p.cfg.Reserved(mac); ok && p.busy(ip, mac, now) {
		return min(stopgapLease, p.cfg.Lease())
	}

	return p.cfg.Lease()
}

// free returns the first address of the range nobody ever had, else the one whose lease ended longest ago,
// else one that a device which may be gone was seen on.
func (p *Pool) free(mac string, now time.Time, inUse InUse) (netip.Addr, bool) {
	taken := p.taken(mac, now)
	lastHeld := make(map[netip.Addr]time.Time, len(p.leases))

	for _, l := range p.leases {
		lastHeld[l.IP] = l.Expires
	}

	var (
		oldest, stale netip.Addr
		oldestAt      time.Time
	)

	for ip := p.cfg.RangeStart; ip.IsValid() && p.cfg.InRange(ip); ip = ip.Next() {
		expired, had := lastHeld[ip]
		if taken[ip] || had && oldest.IsValid() && !expired.Before(oldestAt) {
			continue
		}

		switch seen := inUse.look(ip, mac); {
		case seen == Live:
			if !had { // a leased address stays free for the device that had it
				p.declined[ip] = now.Add(declineHold)
			}
		case had:
			oldest, oldestAt = ip, expired
		case seen == Absent:
			return ip, true
		case !stale.IsValid():
			stale = ip
		}
	}

	if !oldest.IsValid() {
		oldest = stale
	}

	return oldest, oldest.IsValid()
}

// taken are the addresses mac may not take now: other devices' leases, offers and reservations, and the
// addresses found in use lately.
func (p *Pool) taken(mac string, now time.Time) map[netip.Addr]bool {
	t := make(map[netip.Addr]bool, len(p.leases)+len(p.offers)+len(p.cfg.Reservations)+len(p.declined))

	for m, l := range p.leases {
		if m != mac && l.Active(now) {
			t[l.IP] = true
		}
	}

	for m, o := range p.offers {
		if m != mac && now.Before(o.until) {
			t[o.ip] = true
		}
	}

	for _, r := range p.cfg.Reservations {
		if r.MAC != mac {
			t[r.IP] = true
		}
	}

	for ip, until := range p.declined {
		if now.Before(until) {
			t[ip] = true
		}
	}

	return t
}

// dynamicFree reports whether mac may take ip from the range: inside it, and not taken. Another device
// there does not count when ip was mac's already: a repeater answers for its devices with its own MAC, and
// a device that finds its address taken declines it.
func (p *Pool) dynamicFree(ip netip.Addr, mac string, now time.Time, inUse InUse) bool {
	return p.cfg.InRange(ip) && !p.taken(mac, now)[ip] && (p.had(ip, mac, now) || inUse.look(ip, mac) != Live)
}

// had reports whether ip is mac's own: its last lease, or its open offer.
func (p *Pool) had(ip netip.Addr, mac string, now time.Time) bool {
	if l, ok := p.leases[mac]; ok && l.IP == ip {
		return true
	}

	o, ok := p.offers[mac]

	return ok && o.ip == ip && now.Before(o.until)
}

// heldByOther reports whether a device other than mac has ip: an active lease or an open offer.
func (p *Pool) heldByOther(ip netip.Addr, mac string, now time.Time) bool {
	for m, l := range p.leases {
		if m != mac && l.IP == ip && l.Active(now) {
			return true
		}
	}

	for m, o := range p.offers {
		if m != mac && o.ip == ip && now.Before(o.until) {
			return true
		}
	}

	return false
}

// Allowed reports whether mac may use ip: its reservation, or, without one it can have now, a free address
// of the range.
func (p *Pool) Allowed(mac string, ip netip.Addr, now time.Time, inUse InUse) bool {
	if r, ok := p.reservation(mac, now); ok {
		return ip == r
	}

	return p.dynamicFree(ip, mac, now, inUse)
}

// Claim is a device's request to use an address.
type Claim struct {
	MAC, Hostname string
	IP            netip.Addr
}

// Ack gives the claimed address to its device for LeaseTime, if Allowed.
func (p *Pool) Ack(c Claim, now time.Time, inUse InUse) (dhcpconf.Lease, bool) {
	mac, ip, hostname := c.MAC, c.IP, c.Hostname
	if !p.Allowed(mac, ip, now, inUse) {
		return dhcpconf.Lease{}, false
	}

	l := dhcpconf.Lease{MAC: mac, IP: ip, Hostname: hostname, Expires: now.Add(p.LeaseTime(mac, now))}
	if hostname == "" {
		l.Hostname = p.leases[mac].Hostname
	}

	p.leases[mac] = l
	delete(p.offers, mac)

	return l, true
}

// Forget drops mac's open offer: it took another server's.
func (p *Pool) Forget(mac string) { delete(p.offers, mac) }

// Release ends mac's lease of ip now; the address stays remembered for it.
func (p *Pool) Release(mac string, ip netip.Addr, now time.Time) bool {
	l, ok := p.leases[mac]
	if !ok || l.IP != ip || !l.Active(now) {
		return false
	}

	l.Expires = now
	p.leases[mac] = l

	return true
}

// Decline takes ip out of the pool for a while: mac found another device on it. Only an address mac was
// given counts, or any device could empty the range. dropped: mac's lease ended with it.
func (p *Pool) Decline(mac string, ip netip.Addr, now time.Time) (accepted, dropped bool) {
	l, leased := p.leases[mac]
	leased = leased && l.IP == ip && l.Active(now)

	o, offered := p.offers[mac]
	offered = offered && o.ip == ip && now.Before(o.until)

	if reserved, ok := p.cfg.Reserved(mac); !leased && !offered && (!ok || reserved != ip) {
		return false, false
	}

	p.declined[ip] = now.Add(declineHold)
	delete(p.offers, mac)

	if leased {
		delete(p.leases, mac)
	}

	return true, leased
}

// expire forgets offers that lapsed, declines that ended and leases that expired long ago.
func (p *Pool) expire(now time.Time) {
	for m, o := range p.offers {
		if !now.Before(o.until) {
			delete(p.offers, m)
		}
	}

	for ip, until := range p.declined {
		if !now.Before(until) {
			delete(p.declined, ip)
		}
	}

	for m, l := range p.leases {
		if now.Sub(l.Expires) > keepExpired {
			delete(p.leases, m)
		}
	}
}

// ActiveCount is how many leases hold now.
func (p *Pool) ActiveCount(now time.Time) int {
	return len(slices.DeleteFunc(p.Leases(), func(l dhcpconf.Lease) bool { return !l.Active(now) }))
}
