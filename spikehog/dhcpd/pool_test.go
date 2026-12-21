package dhcpd

import (
	"net/netip"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
)

var (
	ip  = netip.MustParseAddr
	t0  = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tv  = "aa:00:00:00:00:01"
	pc  = "aa:00:00:00:00:02"
	nas = "aa:00:00:00:00:03"
)

// small has five addresses to give out: .100 to .104.
func small() dhcpconf.Config {
	return dhcpconf.Config{
		Enabled: true, Interface: "eth0", ServerIP: ip("192.168.0.5"), Router: ip("192.168.0.1"),
		Subnet:     netip.MustParsePrefix("192.168.0.0/24"),
		RangeStart: ip("192.168.0.100"), RangeEnd: ip("192.168.0.104"), LeaseSeconds: 3600,
	}
}

func offerAck(t *testing.T, p *Pool, mac string, now time.Time) netip.Addr {
	t.Helper()

	got, ok := p.Offer(mac, netip.Addr{}, now, nil)
	if !ok {
		t.Fatalf("%s got no offer", mac)
	}
	if _, ok := p.Ack(mac, got, "", now); !ok {
		t.Fatalf("%s: offered %v was not acked", mac, got)
	}

	return got
}

func TestDevicesGetTheRangeInOrderAndAnOfferIsHeldForItsDevice(t *testing.T) {
	p := NewPool(small(), nil)

	first, _ := p.Offer(tv, netip.Addr{}, t0, nil)
	second, _ := p.Offer(pc, netip.Addr{}, t0, nil)
	if first != ip("192.168.0.100") || second != ip("192.168.0.101") {
		t.Fatalf("offers %v %v", first, second)
	}
	if p.Allowed(pc, first, t0) {
		t.Fatal("an address offered to the TV was given to the PC too")
	}
	if !p.Allowed(pc, first, t0.Add(offerHold)) {
		t.Fatal("an offer nobody took is free again after it lapses")
	}
}

func TestADeviceGetsItsOldAddressBack(t *testing.T) {
	p := NewPool(small(), nil)
	had := offerAck(t, p, tv, t0)
	offerAck(t, p, pc, t0)

	later := t0.Add(48 * time.Hour) // both leases expired
	offerAck(t, p, nas, later)

	if got, _ := p.Offer(tv, netip.Addr{}, later, nil); got != had {
		t.Fatalf("the TV came back to %v, had %v", got, had)
	}
	if got, _ := p.Offer(nas, netip.Addr{}, later, nil); got == had {
		t.Fatal("a new device took the TV's old address while free ones were left")
	}
}

func TestAReservedAddressGoesToItsDeviceOnly(t *testing.T) {
	cfg := small()
	cfg.Reservations = []dhcpconf.Reservation{
		{MAC: nas, IP: ip("192.168.0.100")}, // inside the range
		{MAC: tv, IP: ip("192.168.0.20")},   // outside it
	}
	p := NewPool(cfg, nil)

	if got := offerAck(t, p, pc, t0); got != ip("192.168.0.101") {
		t.Fatalf("the PC got %v, the NAS's reserved address is skipped", got)
	}
	if got := offerAck(t, p, tv, t0); got != ip("192.168.0.20") {
		t.Fatalf("the TV got %v", got)
	}
	if p.Allowed(tv, ip("192.168.0.102"), t0) {
		t.Fatal("a device with a reservation may only have it")
	}
}

func TestAReservationOverAnotherDevicesLeaseWaitsForIt(t *testing.T) {
	p := NewPool(small(), nil)
	pcIP := offerAck(t, p, pc, t0)

	cfg := small()
	cfg.Reservations = []dhcpconf.Reservation{{MAC: nas, IP: pcIP}}
	p.Reconfigure(cfg)

	if got, _ := p.Offer(nas, netip.Addr{}, t0, nil); got == pcIP {
		t.Fatal("the NAS was given an address the PC still holds")
	}
	if p.Allowed(pc, pcIP, t0) {
		t.Fatal("the PC renews an address reserved for another device")
	}
}

func TestTheAddressADeviceAsksForIsGivenWhenFree(t *testing.T) {
	p := NewPool(small(), nil)

	if got, _ := p.Offer(tv, ip("192.168.0.103"), t0, nil); got != ip("192.168.0.103") {
		t.Fatalf("got %v", got)
	}
	if got, _ := p.Offer(pc, ip("192.168.0.103"), t0, nil); got == ip("192.168.0.103") {
		t.Fatal("two devices were offered one address")
	}
	if got, _ := p.Offer(nas, ip("10.0.0.7"), t0, nil); !small().InRange(got) {
		t.Fatalf("an address outside the range was asked for: got %v", got)
	}
}

func TestAnAddressInUseIsSkippedForAnHour(t *testing.T) {
	p := NewPool(small(), nil)
	squatter := func(a netip.Addr, _ string) bool { return a == ip("192.168.0.100") }

	if got, _ := p.Offer(tv, netip.Addr{}, t0, squatter); got != ip("192.168.0.101") {
		t.Fatalf("got %v, .100 answers for another device", got)
	}
	if got, _ := p.Offer(pc, netip.Addr{}, t0.Add(time.Minute), nil); got == ip("192.168.0.100") {
		t.Fatal("an address found in use came back within the hour")
	}

	p.Decline(tv, ip("192.168.0.101"), t0)
	if p.Allowed(nas, ip("192.168.0.101"), t0.Add(30*time.Minute)) {
		t.Fatal("a declined address came back within the hour")
	}
	if !p.Allowed(nas, ip("192.168.0.101"), t0.Add(declineHold)) {
		t.Fatal("a declined address stays out for an hour only")
	}
}

func TestAFullRangeReusesTheLeaseThatEndedFirst(t *testing.T) {
	p := NewPool(small(), nil)
	for i := range 5 {
		offerAck(t, p, "aa:00:00:00:01:0"+string(rune('0'+i)), t0.Add(time.Duration(i)*time.Minute))
	}

	if _, ok := p.Offer(tv, netip.Addr{}, t0.Add(10*time.Minute), nil); ok {
		t.Fatal("a full range offered an address")
	}

	got, ok := p.Offer(tv, netip.Addr{}, t0.Add(2*time.Hour), nil)
	if !ok || got != ip("192.168.0.100") {
		t.Fatalf("got %v %v, want the address whose lease ended first", got, ok)
	}
}

func TestAReleasedAddressStaysWithItsDevice(t *testing.T) {
	p := NewPool(small(), nil)
	had := offerAck(t, p, tv, t0)

	if !p.Release(tv, had, t0.Add(time.Minute)) || p.ActiveCount(t0.Add(time.Minute)) != 0 {
		t.Fatal("the release did not end the lease")
	}
	if got := offerAck(t, p, pc, t0.Add(2*time.Minute)); got == had {
		t.Fatal("another device took a just-released address while fresh ones were left")
	}
	if got, _ := p.Offer(tv, netip.Addr{}, t0.Add(3*time.Minute), nil); got != had {
		t.Fatalf("the TV came back to %v", got)
	}
}

func TestALeaseOutsideANewRangeIsNotRenewed(t *testing.T) {
	p := NewPool(small(), nil)
	had := offerAck(t, p, tv, t0)

	cfg := small()
	cfg.RangeStart, cfg.RangeEnd = ip("192.168.0.150"), ip("192.168.0.160")
	p.Reconfigure(cfg)

	if p.Allowed(tv, had, t0) {
		t.Fatal("an address outside the new range was renewed")
	}
}

func TestLeasesLongExpiredAreForgotten(t *testing.T) {
	p := NewPool(small(), []dhcpconf.Lease{{MAC: tv, IP: ip("192.168.0.104"), Expires: t0}})

	p.Offer(pc, netip.Addr{}, t0.Add(keepExpired+time.Hour), nil)

	if len(p.Leases()) != 0 {
		t.Fatalf("leases %+v", p.Leases())
	}
}

func TestAHostnameIsKeptWhenARenewalNamesNone(t *testing.T) {
	p := NewPool(small(), nil)
	got, _ := p.Offer(tv, netip.Addr{}, t0, nil)
	p.Ack(tv, got, "lgwebostv", t0)

	l, _ := p.Ack(tv, got, "", t0.Add(30*time.Minute))
	if l.Hostname != "lgwebostv" || !l.Expires.Equal(t0.Add(90*time.Minute)) {
		t.Fatalf("lease %+v", l)
	}
}
