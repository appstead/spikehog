package dhcpconf

import (
	"bufio"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"strconv"
	"strings"
)

// ErrNoDefaultRoute is a host without an IPv4 default route: there is no network to propose settings for.
var ErrNoDefaultRoute = errors.New("no IPv4 default route")

// ParseDefaultRoute reads Linux's /proc/net/route and returns the interface and gateway of the IPv4 default
// route with the lowest metric.
func ParseDefaultRoute(r io.Reader) (string, netip.Addr, error) {
	const (
		rtfUp      = 0x1
		rtfGateway = 0x2
	)

	var (
		iface  string
		gw     netip.Addr
		metric = -1
	)

	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue // the header, or not a default route
		}

		flags, err1 := strconv.ParseUint(f[3], 16, 16)
		m, err2 := strconv.Atoi(f[6])
		addr, ok := littleEndianIPv4(f[2])

		if err1 != nil || err2 != nil || !ok || flags&(rtfUp|rtfGateway) != rtfUp|rtfGateway {
			continue
		}
		if metric == -1 || m < metric {
			iface, gw, metric = f[0], addr, m
		}
	}

	if err := sc.Err(); err != nil {
		return "", netip.Addr{}, err
	}
	if metric == -1 {
		return "", netip.Addr{}, ErrNoDefaultRoute
	}

	return iface, gw, nil
}

func littleEndianIPv4(s string) (netip.Addr, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 4 {
		return netip.Addr{}, false
	}

	return netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]}), true
}

// Propose returns settings for the network this machine is on: its address on iface (with the prefix
// length), the router, and a range of 100 addresses from .100 (fewer on small networks) that holds neither.
func Propose(iface string, self netip.Prefix, router netip.Addr) Config {
	const (
		proposedFrom = 100 // .100 of a /24
		proposedSize = 100
	)

	sub := self.Masked()
	first := u32(sub.Addr()) + 1
	last := u32(Broadcast(sub)) - 1

	start := first + proposedFrom - 1
	end := start + proposedSize - 1
	if end > last {
		start, end = first+(last-first+1)/2, last
	}

	// keep this machine and the router out: start the range after them, or end it before them
	for _, ip := range []uint32{u32(self.Addr()), u32(router)} {
		if ip >= start && ip <= end {
			if ip < end {
				start = ip + 1
			} else {
				end = ip - 1
			}
		}
	}

	return Config{
		Interface:    iface,
		ServerIP:     self.Addr(),
		Subnet:       sub,
		Router:       router,
		RangeStart:   fromU32(start),
		RangeEnd:     fromU32(end),
		LeaseSeconds: int(DefaultLease.Seconds()),
		Reservations: []Reservation{},
	}
}
