package neigh

import (
	"encoding/binary"
	"errors"
	"maps"
	"net"
	"strings"
	"testing"
	"time"
)

const arpTable = `IP address       HW type     Flags       HW address            Mask     Device
192.168.0.10     0x1         0x2         3C:28:6D:11:22:B0     *        eth0
192.168.0.11     0x1         0x0         00:00:00:00:00:00     *        eth0
192.168.0.12     0x1         0x2         00:00:00:00:00:00     *        eth0
`

func TestParseARPKeepsOnlyKnownMACs(t *testing.T) {
	got, err := ParseARP(strings.NewReader(arpTable))
	if err != nil {
		t.Fatal(err)
	}

	if want := (Table{"192.168.0.10": "3c:28:6d:11:22:b0"}); !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// neighMsg builds one RTM_NEWNEIGH message the way the kernel sends it.
func neighMsg(state uint16, dst net.IP, mac string) []byte {
	var attrs []byte

	attr := func(typ uint16, v []byte) {
		a := make([]byte, align(rtaHdrLen+len(v)))
		binary.NativeEndian.PutUint16(a[0:2], uint16(rtaHdrLen+len(v)))
		binary.NativeEndian.PutUint16(a[2:4], typ)
		copy(a[rtaHdrLen:], v)
		attrs = append(attrs, a...)
	}

	attr(ndaDst, dst)
	if mac != "" {
		hw, _ := net.ParseMAC(mac)
		attr(ndaLLAddr, hw)
	}

	body := make([]byte, ndMsgLen, ndMsgLen+len(attrs))
	binary.NativeEndian.PutUint16(body[ndMsgState:], state)
	body = append(body, attrs...)
	msg := make([]byte, nlmsgHdrLen, nlmsgHdrLen+len(body))
	binary.NativeEndian.PutUint32(msg[0:4], uint32(nlmsgHdrLen+len(body)))
	binary.NativeEndian.PutUint16(msg[4:6], rtmNewNeigh)

	return append(msg, body...)
}

func done() []byte {
	msg := make([]byte, nlmsgHdrLen+4)
	binary.NativeEndian.PutUint32(msg[0:4], uint32(len(msg)))
	binary.NativeEndian.PutUint16(msg[4:6], nlmsgDone)

	return msg
}

func TestParseNetlinkReadsIPv4AndIPv6(t *testing.T) {
	const (
		reachable = 0x02
		stale     = 0x04
	)

	dump := make([]byte, 0, 512)
	dump = append(dump, neighMsg(reachable, net.ParseIP("192.168.0.10").To4(), "3c:28:6d:11:22:b0")...)
	dump = append(dump, neighMsg(stale, net.ParseIP("fe80::3e28:6dff:fe11:22b0"), "3c:28:6d:11:22:b0")...)
	dump = append(dump, neighMsg(stale, net.ParseIP("2a02:2378::1234"), "3c:28:6d:11:22:b0")...)
	dump = append(dump, neighMsg(nudFailed, net.ParseIP("192.168.0.20").To4(), "aa:aa:aa:aa:aa:aa")...)
	dump = append(dump, neighMsg(nudIncomplete, net.ParseIP("192.168.0.21").To4(), "")...)
	dump = append(dump, neighMsg(reachable, net.ParseIP("192.168.0.22").To4(), "00:00:00:00:00:00")...)
	dump = append(dump, done()...)

	got, live, err := ParseNetlink(dump)
	if err != nil {
		t.Fatal(err)
	}

	want := Table{
		"192.168.0.10":              "3c:28:6d:11:22:b0",
		"fe80::3e28:6dff:fe11:22b0": "3c:28:6d:11:22:b0",
		"2a02:2378::1234":           "3c:28:6d:11:22:b0",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if len(live) != 1 || live["192.168.0.10"] == "" {
		t.Fatalf("live %v, want the reachable one only", live)
	}

	if _, _, err := ParseNetlink(dump[:len(dump)-30]); err == nil {
		t.Fatal("a truncated dump is an error")
	}
}

func TestKeyUnmapsIPv4(t *testing.T) {
	if k := Key(net.ParseIP("192.168.0.10")); k != "192.168.0.10" {
		t.Fatalf("got %q", k)
	}
	if k := Key(nil); k != "" {
		t.Fatalf("got %q", k)
	}
}

func TestCacheRereadsAfterRefreshOrAMiss(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	reads := 0
	table := Table{"192.168.0.10": "aa:aa:aa:aa:aa:aa"}
	fail := false

	c := &Cache{
		Read: func() (Table, error) {
			reads++
			if fail {
				return nil, errors.New("netlink down")
			}

			return maps.Clone(table), nil
		},
		Refresh: 30 * time.Second, MissRefresh: 5 * time.Second, Wait: time.Minute,
		Now: func() time.Time { return now },
	}

	ip10, ip11 := net.ParseIP("192.168.0.10"), net.ParseIP("192.168.0.11")

	if c.MAC(ip10) != "aa:aa:aa:aa:aa:aa" || reads != 1 {
		t.Fatalf("first lookup reads the table (reads %d)", reads)
	}

	table["192.168.0.11"] = "bb:bb:bb:bb:bb:bb"

	if c.MAC(ip11) != "" || reads != 1 {
		t.Fatal("a miss right after a read does not read again")
	}

	now = now.Add(5 * time.Second)
	if c.MAC(ip11) != "bb:bb:bb:bb:bb:bb" || reads != 2 {
		t.Fatalf("a miss after MissRefresh reads again (reads %d)", reads)
	}

	now = now.Add(29 * time.Second)
	if c.MAC(ip10); reads != 2 {
		t.Fatal("a hit within Refresh does not read")
	}

	fail = true
	now = now.Add(time.Second)
	if c.MAC(ip10) != "aa:aa:aa:aa:aa:aa" || reads != 3 {
		t.Fatalf("a failed read keeps the old table (reads %d)", reads)
	}
}

func TestCacheFindsANewDeviceWithinAFractionOfASecond(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	table := Table{}
	reads := 0

	c := NewCache()
	c.Read = func() (Table, error) {
		reads++

		return maps.Clone(table), nil
	}
	c.Now = func() time.Time { return now }

	phone := net.ParseIP("2a02:2378::abcd")

	if c.MAC(phone) != "" || reads != 1 {
		t.Fatalf("the first query comes before the neighbour entry (reads %d)", reads)
	}

	now = now.Add(100 * time.Millisecond)
	if c.MAC(phone); reads != 1 {
		t.Fatal("misses right after a read must not dump the table again")
	}

	now = now.Add(200 * time.Millisecond)
	table["2a02:2378::abcd"] = "3c:28:6d:11:22:b0"

	now = now.Add(300 * time.Millisecond)
	if got := c.MAC(phone); got != "3c:28:6d:11:22:b0" {
		t.Fatalf("got %q, want the MAC that appeared 300 ms earlier", got)
	}
}

func TestParallelFirstLookupsAllGetTheMAC(t *testing.T) {
	phone := net.ParseIP("2a02:2378::abcd")

	c := NewCache()
	c.Wait = time.Minute
	c.Read = func() (Table, error) {
		time.Sleep(20 * time.Millisecond) // long enough for the other lookups to arrive

		return Table{"2a02:2378::abcd": "3c:28:6d:11:22:b0"}, nil
	}

	got := make(chan string, 8)
	for range cap(got) {
		go func() { got <- c.MAC(phone) }()
	}

	for range cap(got) {
		if mac := <-got; mac != "3c:28:6d:11:22:b0" {
			t.Fatalf("a parallel lookup got %q: that query would skip the device's filter", mac)
		}
	}
}

func TestAReadThatHangsHoldsALookupUpForWaitOnly(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	c := NewCache()
	c.Read = func() (Table, error) {
		<-release

		return nil, errors.New("gave up")
	}

	start := time.Now()
	if mac := c.MAC(net.ParseIP("192.168.0.10")); mac != "" {
		t.Fatalf("got %q", mac)
	}
	if took := time.Since(start); took < defaultWait || took > 20*defaultWait {
		t.Fatalf("the lookup took %v, want about %v", took, defaultWait)
	}

	start = time.Now()
	for range 100 { // the same read still hangs: these do not wait for it again
		c.MAC(net.ParseIP("192.168.0.10"))
	}
	if took := time.Since(start); took > 20*defaultWait {
		t.Fatalf("100 lookups during a hanging read took %v", took)
	}
}

func TestAFailingTableIsReportedOncePerRow(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	fail, reported := true, 0

	c := NewCache()
	c.Wait = time.Minute
	c.Now = func() time.Time { return now }
	c.Failed = func(error) { reported++ }
	c.Read = func() (Table, error) {
		if fail {
			return nil, errors.New("netlink down")
		}

		return Table{}, nil
	}

	look := func() {
		c.MAC(net.ParseIP("192.168.0.10"))
		now = now.Add(time.Second)
	}

	look()
	look()
	if reported != 1 {
		t.Fatalf("two failed reads reported %d times", reported)
	}

	fail = false
	look()
	fail = true
	look()
	if reported != 2 {
		t.Fatalf("a new failure after a good read: reported %d times", reported)
	}
}
