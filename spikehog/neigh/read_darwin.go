package neigh

import (
	"fmt"
	"net/netip"
	"syscall"

	"golang.org/x/net/route"
)

// Read dumps the ARP and NDP caches: the routing table's entries flagged RTF_LLINFO carry the MAC address.
func Read() (Table, error) {
	raw, err := route.FetchRIB(syscall.AF_UNSPEC, syscall.NET_RT_FLAGS, syscall.RTF_LLINFO)
	if err != nil {
		return nil, fmt.Errorf("neighbour table: fetch the routing table: %w", err)
	}

	msgs, err := route.ParseRIB(syscall.NET_RT_FLAGS, raw)
	if err != nil {
		return nil, fmt.Errorf("neighbour table: parse the routing table: %w", err)
	}

	return parseRIB(msgs), nil
}

// skipFlags marks entries that are not one device: subnet broadcast and multicast groups.
const skipFlags = syscall.RTF_BROADCAST | syscall.RTF_MULTICAST

func parseRIB(msgs []route.Message) Table {
	out := Table{}

	for _, m := range msgs {
		rm, ok := m.(*route.RouteMessage)
		if !ok || rm.Flags&syscall.RTF_LLINFO == 0 || rm.Flags&skipFlags != 0 ||
			len(rm.Addrs) <= syscall.RTAX_GATEWAY {
			continue
		}

		ll, ok := rm.Addrs[syscall.RTAX_GATEWAY].(*route.LinkAddr)
		if !ok || len(ll.Addr) != 6 || ll.Addr[0]&1 != 0 { // the group bit: a multicast MAC
			continue
		}

		var addr netip.Addr

		switch dst := rm.Addrs[syscall.RTAX_DST].(type) {
		case *route.Inet4Addr:
			addr = netip.AddrFrom4(dst.IP)
		case *route.Inet6Addr:
			addr = netip.AddrFrom16(dst.IP) // a link-local zone is dropped, as Key drops it
		default:
			continue
		}

		addRaw(out, addr.AsSlice(), ll.Addr)
	}

	return out
}

// ReadLive is Read here: only spikehog-dhcp tells live entries apart, and it runs on Linux.
func ReadLive() (all, live Table, err error) {
	all, err = Read()

	return all, Table{}, err
}
