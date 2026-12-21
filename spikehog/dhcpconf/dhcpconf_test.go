package dhcpconf

import (
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var a = netip.MustParseAddr

func home() Config {
	return Config{
		Enabled:      true,
		Interface:    "eth0",
		ServerIP:     a("192.168.0.5"),
		Subnet:       netip.MustParsePrefix("192.168.0.0/24"),
		Router:       a("192.168.0.1"),
		RangeStart:   a("192.168.0.100"),
		RangeEnd:     a("192.168.0.199"),
		LeaseSeconds: 43200,
		Reservations: []Reservation{{MAC: "b8:27:eb:00:00:01", IP: a("192.168.0.20")}},
	}
}

func TestAHomeNetworkConfigIsValid(t *testing.T) {
	if err := home().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestConfigMistakesNameTheirField(t *testing.T) {
	cases := map[string]func(*Config){
		"interface":    func(c *Config) { c.Interface = "../eth0" },
		"subnet":       func(c *Config) { c.Subnet = netip.MustParsePrefix("192.168.0.5/24") },
		"router":       func(c *Config) { c.Router = c.ServerIP },
		"rangeStart":   func(c *Config) { c.RangeStart = a("10.0.0.1") },
		"rangeEnd":     func(c *Config) { c.RangeEnd = a("192.168.0.99") },
		"serverIp":     func(c *Config) { c.ServerIP = a("192.168.0.150") },
		"leaseSeconds": func(c *Config) { c.LeaseSeconds = 60 },
		"reservations": func(c *Config) {
			c.Reservations = append(c.Reservations, Reservation{MAC: "aa:bb:cc:dd:ee:02", IP: a("192.168.0.20")})
		},
	}

	for field, spoil := range cases {
		c := home()
		spoil(&c)

		var fe *FieldError
		if err := c.Validate(); !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("%s: got %v", field, err)
		}
	}
}

func TestTheNetworkAndBroadcastAddressesAreNotHosts(t *testing.T) {
	sub := netip.MustParsePrefix("192.168.0.0/24")
	for ip, want := range map[string]bool{
		"192.168.0.0": false, "192.168.0.255": false, "192.168.0.1": true, "192.168.0.254": true,
		"192.168.1.1": false, "::1": false,
	} {
		if got := Usable(sub, a(ip)); got != want {
			t.Errorf("Usable(%s) = %v", ip, got)
		}
	}

	if b := Broadcast(netip.MustParsePrefix("10.1.2.3/22")); b != a("10.1.3.255") {
		t.Errorf("broadcast of 10.1.0.0/22: %v", b)
	}
}

func TestReservationsNeedANormalMACAndAFreeAddress(t *testing.T) {
	for _, r := range []Reservation{
		{MAC: "B8:27:EB:00:00:01", IP: a("192.168.0.21")}, // not normalized
		{MAC: "01:00:5e:00:00:01", IP: a("192.168.0.21")}, // multicast
		{MAC: "aa:bb:cc:dd:ee:02", IP: a("192.168.0.1")},  // the router
		{MAC: "aa:bb:cc:dd:ee:02", IP: a("192.168.0.5")},  // this machine
		{MAC: "aa:bb:cc:dd:ee:02", IP: a("192.168.0.255")},
		{MAC: "b8:27:eb:00:00:01", IP: a("192.168.0.21")}, // the same MAC twice
	} {
		c := home()
		c.Reservations = append(c.Reservations, r)
		if c.Validate() == nil {
			t.Errorf("%+v was accepted", r)
		}
	}

	c := home()
	c.Reservations = append(c.Reservations, Reservation{MAC: "aa:bb:cc:dd:ee:02", IP: a("192.168.0.150")})
	if err := c.Validate(); err != nil {
		t.Errorf("a reservation inside the range: %v", err)
	}
}

func TestDefaultRouteIsTheLowestMetric(t *testing.T) {
	route := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
wlan0	00000000	FE00A8C0	0003	0	0	600	00000000	0	0	0
eth0	00000000	0100A8C0	0003	0	0	100	00000000	0	0	0
eth0	0000A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
docker0	00000000	010011AC	0001	0	0	0	00000000	0	0	0
`
	iface, gw, err := ParseDefaultRoute(strings.NewReader(route))
	if err != nil || iface != "eth0" || gw != a("192.168.0.1") {
		t.Fatalf("got %s %v %v", iface, gw, err)
	}

	if _, _, err := ParseDefaultRoute(strings.NewReader("Iface\tDestination\n")); !errors.Is(err, ErrNoDefaultRoute) {
		t.Fatalf("no default route: %v", err)
	}
}

func TestProposeFitsTheNetworkAndKeepsTheRouterAndThisMachineOut(t *testing.T) {
	cases := []struct {
		self, router, start, end string
	}{
		{"192.168.0.5/24", "192.168.0.1", "192.168.0.100", "192.168.0.199"},
		{"192.168.0.150/24", "192.168.0.1", "192.168.0.151", "192.168.0.199"},
		{"192.168.0.199/24", "192.168.0.1", "192.168.0.100", "192.168.0.198"},
		{"10.0.0.2/28", "10.0.0.1", "10.0.0.8", "10.0.0.14"},
		{"172.16.5.10/16", "172.16.0.1", "172.16.0.100", "172.16.0.199"},
	}

	for _, c := range cases {
		got := Propose("eth0", netip.MustParsePrefix(c.self), a(c.router))
		if got.RangeStart != a(c.start) || got.RangeEnd != a(c.end) {
			t.Errorf("%s: range %v-%v, want %s-%s", c.self, got.RangeStart, got.RangeEnd, c.start, c.end)
		}
		if err := got.Validate(); err != nil {
			t.Errorf("%s: the proposal does not validate: %v", c.self, err)
		}
	}
}

func TestLeasesRoundTripSortedByAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dhcp", "leases.json")
	if got, err := ReadLeases(path); err != nil || got != nil {
		t.Fatalf("no file yet: %v %v", got, err)
	}

	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	in := []Lease{
		{MAC: "aa:bb:cc:dd:ee:02", IP: a("192.168.0.120"), Expires: at},
		{MAC: "aa:bb:cc:dd:ee:01", IP: a("192.168.0.101"), Hostname: "tv", Expires: at},
	}
	if err := WriteLeases(path, in); err != nil {
		t.Fatal(err)
	}

	got, err := ReadLeases(path)
	if err != nil || len(got) != 2 || got[0].IP != a("192.168.0.101") || got[0].Hostname != "tv" || !got[1].Expires.Equal(at) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestNormalMAC(t *testing.T) {
	for in, want := range map[string]string{
		"B8-27-EB-00-00-01": "b8:27:eb:00:00:01", "b8:27:eb:00:00:01": "b8:27:eb:00:00:01",
		"01:00:5e:00:00:01": "", "nonsense": "", "00:03:93:12:34:56:78:9a": "",
	} {
		if got := NormalMAC(in); got != want {
			t.Errorf("NormalMAC(%s) = %q, want %q", in, got, want)
		}
	}
}
