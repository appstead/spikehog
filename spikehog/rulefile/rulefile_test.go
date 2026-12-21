package rulefile

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestDirFollowsTheDataDirectoryThePanelWritesTo(t *testing.T) {
	dataDir := filepath.FromSlash("/x")
	t.Setenv(EnvDataDir, dataDir)

	want := filepath.Join(dataDir, "rules")
	if got := Dir(); got != want {
		t.Errorf("Dir() = %s, want %s", got, want)
	}
	if got := DirIn(dataDir); got != want {
		t.Errorf("DirIn(%s) = %s, want %s", dataDir, got, want)
	}
}

func TestDirDefaultsToTheImagesDataVolume(t *testing.T) {
	t.Setenv(EnvDataDir, "")

	if got, want := Dir(), filepath.Join(DefaultDataDir, "rules"); got != want {
		t.Errorf("Dir() = %s, want %s", got, want)
	}
}

func TestMatch(t *testing.T) {
	s := Parse(Render([]string{"ads.example.com", "*.tracker.example"}))

	cases := map[string]string{
		"ads.example.com":      "ads.example.com",
		"tracker.example":      "*.tracker.example", // a wildcard covers the domain itself
		"a.b.tracker.example":  "*.tracker.example",
		"x.ads.example.com":    "", // an exact rule does not cover subdomains
		"example.com":          "",
		"nottracker.example":   "", // labels match whole, not as text suffixes
		"tracker.example.evil": "",
	}
	for name, want := range cases {
		got, ok := s.Match(name)
		if got != want || ok != (want != "") {
			t.Errorf("%s: got %q %v, want %q", name, got, ok, want)
		}
	}
}

func TestParseToleratesHandEdits(t *testing.T) {
	s := Parse([]byte("# comment\n  Ads.Example.COM.  # trailing comment\n\n*.CDN.example\n"))

	if s.Len() != 2 {
		t.Fatalf("got %d rules", s.Len())
	}
	if _, ok := s.Match("ads.example.com"); !ok {
		t.Fatal("case and trailing dot must not matter")
	}
	if _, ok := s.Match("x.cdn.example"); !ok {
		t.Fatal("wildcard lost")
	}
}

func TestVersionTracksEveryFile(t *testing.T) {
	a, d, p := []byte("a.example\n"), []byte("b.example\n"), []byte("kids 10.0.0.1\n")

	if Version(a, d, nil) == Version(d, a, nil) {
		t.Fatal("moving a rule between the lists must change the version")
	}
	if Version(a, d, nil) == Version(a, d, p) {
		t.Fatal("a profile change must change the version")
	}
	if Version(a, d, p) != Version([]byte("a.example\n"), []byte("b.example\n"), []byte("kids 10.0.0.1\n")) {
		t.Fatal("the version depends on content only")
	}
}

func TestProfilesRoundTrip(t *testing.T) {
	raw := RenderProfiles(ProfilesDoc{Entries: []ProfileEntry{
		{Profile: ProfileKids, Client: "3C:28:6D:11:22:B0"},
		{Profile: ProfileKids, Client: "::ffff:192.168.0.20"},
	}})
	raw = append(raw, []byte("kids not-a-client\nbroken line here\n")...)

	p := ParseProfiles(raw)
	if p.Len() != 2 {
		t.Fatalf("got %d clients", p.Len())
	}

	cases := []struct{ mac, ip, want string }{
		{"3c:28:6d:11:22:b0", "192.168.0.99", ProfileKids}, // by MAC, whatever the address
		{"", "192.168.0.20", ProfileKids},                  // a device without a known MAC, by address
		{"aa:aa:aa:aa:aa:aa", "192.168.0.21", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := p.For(c.mac, c.ip); got != c.want {
			t.Errorf("For(%q, %q) = %q, want %q", c.mac, c.ip, got, c.want)
		}
	}
}

func TestCategoriesRoundTripThroughTheProfilesFile(t *testing.T) {
	raw := RenderProfiles(ProfilesDoc{
		Entries: []ProfileEntry{
			{Profile: ProfileKids, Client: "3c:28:6d:11:22:b0", ID: "d1"},
			{Profile: ProfileKids, Client: "192.168.0.20", ID: "d2"},
		},
		Categories: map[string][]string{"d1": {"gaming", "social"}, "d2": nil},
	})
	raw = append(raw, []byte("categories d2 video,Bad-Name,\n")...)

	p := ParseProfiles(raw)

	if got := p.Client("3c:28:6d:11:22:b0", "").Categories; !slices.Equal(got, []string{"gaming", "social"}) {
		t.Errorf("d1: %v", got)
	}
	if got := p.Client("", "192.168.0.20").Categories; !slices.Equal(got, []string{"video"}) {
		t.Errorf("d2: %v; a name that is not a plain token is dropped", got)
	}
	if got := p.Client("", "192.168.0.21").Categories; got != nil {
		t.Errorf("an unknown client: %v", got)
	}
}

func TestAppliedRoundTrip(t *testing.T) {
	dir := t.TempDir()

	if v, err := ReadApplied(dir); v != "" || err != nil {
		t.Fatalf("nothing applied yet: %q %v", v, err)
	}
	if err := WriteApplied(dir, "abc123"); err != nil {
		t.Fatal(err)
	}
	if v, err := ReadApplied(dir); v != "abc123" || err != nil {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestQuarantineCoversEveryClientButTheKnownOnes(t *testing.T) {
	const laptop, phone, stranger = "3c:28:6d:11:22:b0", "aa:bb:cc:dd:ee:01", "de:ad:be:ef:00:01"

	p := ParseProfiles(RenderProfiles(ProfilesDoc{
		Entries:    []ProfileEntry{{Profile: ProfileKids, Client: phone, ID: "p1"}},
		Quarantine: QuarantineFilter,
		Known: []KnownClient{
			{Client: laptop}, {Client: "192.168.0.10", MAC: laptop}, {Client: "192.168.0.20"},
		},
	}))

	for _, c := range []struct {
		name, mac, ip, want string
	}{
		{"a known device", laptop, "192.168.0.99", ""},
		{"a known device whose MAC address the DNS server lacks", "", "192.168.0.10", ""},
		{"a device known by its address only, now with a MAC address", stranger, "192.168.0.20", ""},
		{"a kids device keeps its profile", phone, "192.168.0.30", ProfileKids},
		{"a new device", stranger, "192.168.0.99", ProfileQuarantine},
		{"a new device at an address a known device used", stranger, "192.168.0.10", ProfileQuarantine},
		{"a new device without a MAC address", "", "192.168.0.99", ProfileQuarantine},
		{"the machine itself", "", "127.0.0.1", ""},
	} {
		if got := p.Client(c.mac, c.ip); got.Profile != c.want || got.NoInternet {
			t.Errorf("%s: %+v, want profile %q", c.name, got, c.want)
		}
	}
}

func TestQuarantineCanCutTheInternet(t *testing.T) {
	p := ParseProfiles(RenderProfiles(ProfilesDoc{Quarantine: QuarantineBlock}))

	if c := p.Client("", "192.168.0.99"); c.Profile != ProfileQuarantine || !c.NoInternet || !p.Active() {
		t.Fatalf("client = %+v, active = %v", c, p.Active())
	}

	if off := ParseProfiles(RenderProfiles(ProfilesDoc{Known: []KnownClient{{Client: "192.168.0.1"}}})); off.Active() ||
		off.Client("", "192.168.0.99").Profile != "" {
		t.Fatal("without the quarantine line nobody is quarantined")
	}
}

func TestAnIoTDeviceReachesItsOwnListOnly(t *testing.T) {
	p := ParseProfiles(RenderProfiles(ProfilesDoc{
		Entries: []ProfileEntry{
			{Profile: ProfileIoT, Client: "3c:28:6d:11:22:b0", ID: "tv"},
			{Profile: ProfileIoT, Client: "192.168.0.40", ID: "plug"},
		},
		IoT: map[string][]string{"tv": {"*.netflix.com", "api.samsung.com"}},
	}))

	tv := p.Client("3c:28:6d:11:22:b0", "")
	for name, want := range map[string]bool{
		"netflix.com": true, "www.netflix.com": true, "api.samsung.com": true,
		"samsung.com": false, "log.samsung.com": false, "doubleclick.net": false,
	} {
		if _, got := tv.IoTAllows(name); tv.Profile != ProfileIoT || got != want {
			t.Errorf("tv %s: %v", name, got)
		}
	}

	if plug := p.Client("", "192.168.0.40"); plug.Profile != ProfileIoT {
		t.Fatalf("plug: %+v", plug)
	} else if _, ok := plug.IoTAllows("example.com"); ok {
		t.Fatal("an iot device with an empty list reaches nothing")
	}

	if _, ok := p.Client("", "192.168.0.41").IoTAllows("netflix.com"); ok {
		t.Fatal("another client has no iot list")
	}
}
