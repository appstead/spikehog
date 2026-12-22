package neigh

import (
	"fmt"
	"os"
	"syscall"
)

// Read dumps the neighbour table over netlink (IPv4 and IPv6); where netlink is refused it falls back to
// /proc/net/arp, which has IPv4 only.
func Read() (Table, error) {
	all, _, err := ReadLive()

	return all, err
}

// ReadLive is Read that also returns the entries the kernel has confirmed lately. /proc/net/arp does not
// tell them apart: live is empty then.
func ReadLive() (all, live Table, err error) {
	raw, err := syscall.NetlinkRIB(syscall.RTM_GETNEIGH, syscall.AF_UNSPEC)
	if err == nil {
		return ParseNetlink(raw)
	}

	f, ferr := os.Open("/proc/net/arp")
	if ferr != nil {
		return nil, nil, fmt.Errorf("neighbour table: netlink: %w; /proc/net/arp: %w", err, ferr)
	}
	defer f.Close()

	all, err = ParseARP(f)

	return all, Table{}, err
}
