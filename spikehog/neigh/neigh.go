// Package neigh reads the kernel's neighbour table (IP address → MAC address) for the panel and for
// rulesresolver. With host networking the containers see the host's table, so it covers the LAN.
package neigh

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
)

// Table maps an address (netip.Addr.String, IPv4 unmapped) to a MAC address in lower case.
type Table map[string]string

// Key normalizes ip the way Table keys are written; invalid addresses give "".
func Key(ip net.IP) string {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return ""
	}

	return addr.Unmap().String()
}

// arpFlagComplete marks an entry whose hardware address is known (ATF_COM).
const arpFlagComplete = 0x2

// arpFields is the column count of a /proc/net/arp line: IP, HW type, flags, HW address, mask, device.
const arpFields = 6

// ParseARP reads the /proc/net/arp format (IPv4 only).
func ParseARP(r io.Reader) (Table, error) {
	out := Table{}

	sc := bufio.NewScanner(r)
	sc.Scan() // header line

	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < arpFields {
			continue
		}

		var flags int
		if _, err := fmt.Sscanf(fields[2], "0x%x", &flags); err != nil || flags&arpFlagComplete == 0 {
			continue
		}

		addr, err := netip.ParseAddr(fields[0])
		if err != nil {
			continue
		}

		add(out, addr, fields[3])
	}

	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read the ARP table: %w", err)
	}

	return out, nil
}

func add(t Table, addr netip.Addr, mac string) {
	hw, err := net.ParseMAC(mac)
	if err != nil || isZero(hw) {
		return
	}

	t[addr.Unmap().String()] = hw.String()
}

func addRaw(t Table, dst, lladdr []byte) {
	addr, ok := netip.AddrFromSlice(dst)
	if !ok || len(lladdr) != 6 || isZero(lladdr) {
		return
	}

	t[addr.Unmap().String()] = net.HardwareAddr(lladdr).String()
}

func isZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}

	return true
}

// Netlink wire constants (linux/rtnetlink.h, linux/neighbour.h); fixed by the kernel ABI.
const (
	nlmsgHdrLen   = 16
	nlmsgDone     = 3
	nlmsgError    = 2
	rtmNewNeigh   = 28
	ndMsgLen      = 12
	ndMsgState    = 8 // offset of ndm_state (u16)
	rtaHdrLen     = 4
	ndaDst        = 1
	ndaLLAddr     = 2
	nudIncomplete = 0x01
	nudFailed     = 0x20
	nudNoARP      = 0x40
	// nudLive: the kernel heard from the device within the last seconds, is asking it now, or was told the
	// entry by hand. A stale entry (0x04) may name a device that left long ago.
	nudLive = 0x02 | 0x08 | 0x10 | 0x80 // reachable, delay, probe, permanent
)

var errShort = errors.New("netlink message truncated")

// ParseNetlink reads an RTM_GETNEIGH dump: IPv4 and IPv6 neighbours whose MAC address is known. live are
// the ones the kernel has confirmed lately.
func ParseNetlink(b []byte) (all, live Table, err error) {
	all, live = Table{}, Table{}

	for len(b) >= nlmsgHdrLen {
		n := int(binary.NativeEndian.Uint32(b[0:4]))
		typ := binary.NativeEndian.Uint16(b[4:6])

		if n < nlmsgHdrLen || n > len(b) {
			return nil, nil, errShort
		}

		switch typ {
		case nlmsgDone:
			return all, live, nil
		case nlmsgError:
			return nil, nil, errors.New("netlink: the neighbour dump failed")
		case rtmNewNeigh:
			parseNeigh(all, live, b[nlmsgHdrLen:n])
		}

		b = b[min(align(n), len(b)):]
	}

	return all, live, nil
}

func parseNeigh(all, live Table, m []byte) {
	if len(m) < ndMsgLen {
		return
	}

	state := binary.NativeEndian.Uint16(m[ndMsgState:])
	if state&(nudIncomplete|nudFailed|nudNoARP) != 0 {
		return
	}

	var dst, lladdr []byte

	for a := m[ndMsgLen:]; len(a) >= rtaHdrLen; {
		n := int(binary.NativeEndian.Uint16(a[0:2]))
		if n < rtaHdrLen || n > len(a) {
			return
		}

		switch binary.NativeEndian.Uint16(a[2:4]) {
		case ndaDst:
			dst = a[rtaHdrLen:n]
		case ndaLLAddr:
			lladdr = a[rtaHdrLen:n]
		}

		a = a[min(align(n), len(a)):]
	}

	addRaw(all, dst, lladdr)

	if state&nudLive != 0 {
		addRaw(live, dst, lladdr)
	}
}

// nlAlign is NLMSG_ALIGNTO and RTA_ALIGNTO: messages and attributes start on 4-byte boundaries.
const nlAlign = 4

func align(n int) int { return (n + nlAlign - 1) &^ (nlAlign - 1) }
