package neigh

import (
	"maps"
	"syscall"
	"testing"

	"golang.org/x/net/route"
)

func entry(flags int, dst route.Addr, mac []byte) *route.RouteMessage {
	addrs := make([]route.Addr, syscall.RTAX_MAX)
	addrs[syscall.RTAX_DST] = dst
	addrs[syscall.RTAX_GATEWAY] = &route.LinkAddr{Index: 4, Name: "en0", Addr: mac}

	return &route.RouteMessage{Type: syscall.RTM_GET, Flags: flags, Addrs: addrs}
}

func TestParseRIB(t *testing.T) {
	phone := []byte{0xaa, 0xbb, 0xcc, 0x00, 0x11, 0x22}
	laptop := []byte{0x3c, 0x22, 0xfb, 0x01, 0x02, 0x03}
	llinfo := syscall.RTF_UP | syscall.RTF_HOST | syscall.RTF_LLINFO

	msgs := []route.Message{
		entry(llinfo, &route.Inet4Addr{IP: [4]byte{192, 168, 1, 21}}, phone),
		entry(llinfo, &route.Inet6Addr{IP: [16]byte{0xfe, 0x80, 15: 0x21}, ZoneID: 4}, phone),
		entry(llinfo, &route.Inet6Addr{IP: [16]byte{0x20, 0x01, 0x0d, 0xb8, 15: 0x34}}, laptop),
		// incomplete: the MAC is not known yet
		entry(llinfo, &route.Inet4Addr{IP: [4]byte{192, 168, 1, 50}}, nil),
		// the subnet broadcast and a multicast group are not devices
		entry(llinfo|syscall.RTF_BROADCAST, &route.Inet4Addr{IP: [4]byte{192, 168, 1, 255}},
			[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}),
		entry(llinfo, &route.Inet4Addr{IP: [4]byte{224, 0, 0, 251}}, []byte{0x01, 0x00, 0x5e, 0x00, 0x00, 0xfb}),
		// a route without link-layer information
		entry(syscall.RTF_UP|syscall.RTF_GATEWAY, &route.Inet4Addr{IP: [4]byte{10, 0, 0, 0}}, laptop),
		&route.InterfaceMessage{Index: 4, Name: "en0"},
	}

	want := Table{
		"192.168.1.21": "aa:bb:cc:00:11:22",
		"fe80::21":     "aa:bb:cc:00:11:22",
		"2001:db8::34": "3c:22:fb:01:02:03",
	}

	if got := parseRIB(msgs); !maps.Equal(got, want) {
		t.Fatalf("parseRIB = %v, want %v", got, want)
	}
}

// TestReadLive reads this machine's table: the call must succeed, and every entry must have a valid key.
func TestReadLive(t *testing.T) {
	table, err := Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	for ip, mac := range table {
		if ip == "" || len(mac) != len("aa:bb:cc:dd:ee:ff") {
			t.Errorf("bad entry %q → %q", ip, mac)
		}
	}
}
