package blockyconf

import (
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

func shippedConfig(t *testing.T) []byte {
	t.Helper()

	b, err := os.ReadFile("../config/config.yml")
	if err != nil {
		t.Fatal(err)
	}

	return b
}

// testPaths is a config dir holding the shipped config.yml and an empty data dir.
func testPaths(t *testing.T) Paths {
	t.Helper()

	p := Paths{ConfigDir: t.TempDir(), DataDir: t.TempDir()}
	if err := os.WriteFile(p.UserConfig(), shippedConfig(t), 0o600); err != nil {
		t.Fatal(err)
	}

	return p
}

func writeSettings(t *testing.T, p Paths, s Settings) []byte {
	t.Helper()

	b, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.Settings()), 0o700); err != nil {
		t.Fatal(err)
	}
	// written whole, as the panel does: the supervisor polls the file and must never see it half-written
	tmp := p.Settings() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p.Settings()); err != nil {
		t.Fatal(err)
	}

	return b
}

func quietLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestSettingsRoundTrip(t *testing.T) {
	want := Settings{
		Upstreams:        []string{"https://dns.google/dns-query"},
		BlockType:        "nxDomain",
		RefreshPeriod:    new(24 * time.Hour),
		Rebinding:        new(false),
		Prefetching:      new(true),
		LogRetentionDays: new(30),
		DefaultGroups:    []string{"ads", "doh"},
	}

	b, err := want.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "refreshPeriod: 24h") {
		t.Errorf("refresh period not written as hours:\n%s", b)
	}

	got, err := ParseSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.BlockType != want.BlockType || *got.RefreshPeriod != *want.RefreshPeriod ||
		*got.Rebinding != *want.Rebinding || *got.Prefetching != *want.Prefetching ||
		*got.LogRetentionDays != *want.LogRetentionDays || len(got.Upstreams) != 1 ||
		got.Upstreams[0] != want.Upstreams[0] || !slices.Equal(got.DefaultGroups, want.DefaultGroups) {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
}

func TestSettingsEmptyIsNoKeys(t *testing.T) {
	b, err := Settings{}.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != header {
		t.Errorf("empty settings = %q, want the header alone", b)
	}

	got, err := ParseSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Upstreams != nil || got.BlockType != "" || got.RefreshPeriod != nil || got.Rebinding != nil {
		t.Errorf("parsed empty settings = %+v", got)
	}
}

func TestOnlyTheDefaultClientGroupIsManaged(t *testing.T) {
	got, err := ParseSettings([]byte("blocking:\n  clientGroupsBlock:\n    default: [ads]\n    spikehog-kids: []\n"))
	if err != nil {
		t.Fatal(err)
	}

	b, err := got.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.DefaultGroups, []string{"ads"}) || strings.Contains(string(b), "spikehog-kids") {
		t.Errorf("a hand-edited kids entry must not reach Blocky:\n%s", b)
	}
}

func TestCategoriesAreListGroupsWithAClientEach(t *testing.T) {
	in := Settings{
		DefaultGroups: []string{"ads"},
		Categories: []CategoryGroup{
			{Name: "gaming", Sources: []string{"/app/data/rules/category-gaming.txt"}},
			{Name: "social"}, // config.yml defines it
		},
	}

	b, err := in.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Blocking struct {
			Denylists         map[string][]string `yaml:"denylists"`
			ClientGroupsBlock map[string][]string `yaml:"clientGroupsBlock"`
		} `yaml:"blocking"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}

	groups := doc.Blocking.ClientGroupsBlock
	if !slices.Equal(groups["default"], []string{"ads"}) || !slices.Equal(groups["spikehog-kids-gaming"], []string{"gaming"}) ||
		!slices.Equal(groups["spikehog-kids-social"], []string{"social"}) || len(groups) != 3 {
		t.Errorf("clientGroupsBlock = %v", groups)
	}
	if len(doc.Blocking.Denylists) != 1 || doc.Blocking.Denylists["gaming"] == nil {
		t.Errorf("denylists = %v: only the groups config.yml lacks", doc.Blocking.Denylists)
	}

	out, err := ParseSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Categories, in.Categories) {
		t.Errorf("round trip: %+v, want %+v", out.Categories, in.Categories)
	}
}

func TestParseSettingsReadsMinutes(t *testing.T) {
	got, err := ParseSettings([]byte("blocking:\n  loading:\n    refreshPeriod: 90\n"))
	if err != nil {
		t.Fatal(err)
	}
	if *got.RefreshPeriod != 90*time.Minute {
		t.Errorf("refreshPeriod 90 = %v, want 90m", *got.RefreshPeriod)
	}
}

func TestPrepareWithoutSettingsUsesConfigYML(t *testing.T) {
	p := testPaths(t)

	path, hash := Prepare(p, quietLog())
	if path != p.UserConfig() {
		t.Errorf("path = %s, want %s", path, p.UserConfig())
	}

	m, ok, err := ReadMarker(p)
	if err != nil || !ok {
		t.Fatalf("marker: ok %v, err %v", ok, err)
	}
	if m.Hash != hash || m.Hash != Hash(nil) || m.Rejected {
		t.Errorf("marker = %+v, want the empty settings' hash, not rejected", m)
	}
}

func TestPrepareMergesValidSettings(t *testing.T) {
	p := testPaths(t)
	settings := writeSettings(t, p, Settings{BlockType: "nxDomain"})

	path, hash := Prepare(p, quietLog())
	if path != p.Merged() {
		t.Fatalf("path = %s, want the merged directory", path)
	}
	if hash != Hash(settings) {
		t.Errorf("hash = %s, want the settings' hash", hash)
	}

	for _, f := range []string{configFile, panelFile} {
		if _, err := os.Stat(filepath.Join(path, f)); err != nil {
			t.Errorf("merged directory: %v", err)
		}
	}

	m, _, _ := ReadMarker(p)
	if m.Rejected || m.Hash != hash {
		t.Errorf("marker = %+v", m)
	}
}

func TestPreparePassesOnlyTheManagedKeysToBlocky(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(filepath.Dir(p.Settings()), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := []byte("blocking:\n  blockType: nxDomain\nports:\n  http: 0.0.0.0:4000\n")
	if err := os.WriteFile(p.Settings(), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	path, hash := Prepare(p, quietLog())
	if path != p.Merged() {
		t.Fatalf("path = %s, want the merged directory", path)
	}
	if hash != Hash(raw) {
		t.Error("the hash must be the raw file's, so the supervisor's watch still matches it")
	}

	got, err := os.ReadFile(filepath.Join(path, panelFile))
	if err != nil {
		t.Fatal(err)
	}

	st, err := ParseSettings(got)
	if err != nil || st.BlockType != "nxDomain" {
		t.Errorf("merged settings = %+v (%v), want blockType kept", st, err)
	}
	if strings.Contains(string(got), "ports") || strings.Contains(string(got), "4000") {
		t.Errorf("an unmanaged key reached Blocky:\n%s", got)
	}
}

func TestPrepareRejectsInvalidSettings(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(filepath.Dir(p.Settings()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Settings(), []byte("upstreams: ["), 0o600); err != nil {
		t.Fatal(err)
	}

	path, _ := Prepare(p, quietLog())
	if path != p.UserConfig() {
		t.Errorf("path = %s, want config.yml alone", path)
	}

	m, _, _ := ReadMarker(p)
	if !m.Rejected || m.Error == "" {
		t.Errorf("marker = %+v, want rejected with a reason", m)
	}
}

func TestReadMarkerMissing(t *testing.T) {
	_, ok, err := ReadMarker(Paths{DataDir: t.TempDir()})
	if ok || err != nil {
		t.Errorf("missing marker: ok %v, err %v", ok, err)
	}
}

func TestNRDIsAListGroupForEveryKidsClientName(t *testing.T) {
	in := Settings{DefaultGroups: []string{"ads", NRDGroup}, NRD: []string{"https://example.org/nrd7.txt"}}

	b, err := in.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		Blocking struct {
			Denylists         map[string][]string `yaml:"denylists"`
			ClientGroupsBlock map[string][]string `yaml:"clientGroupsBlock"`
		} `yaml:"blocking"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(doc.Blocking.Denylists[NRDGroup], in.NRD) {
		t.Errorf("denylists = %v", doc.Blocking.Denylists)
	}

	var pattern string
	for client, groups := range doc.Blocking.ClientGroupsBlock {
		if slices.Equal(groups, []string{NRDGroup}) {
			pattern = client
		}
	}

	// Blocky matches client names with filepath.Match (resolver/client_index.go)
	for _, name := range []string{rulefile.KidsClient, rulefile.CategoryClient("gaming")} {
		if ok, _ := filepath.Match(pattern, name); !ok {
			t.Errorf("pattern %q does not match %q", pattern, name)
		}
	}
	if ok, _ := filepath.Match(pattern, "laptop.lan"); ok {
		t.Errorf("pattern %q matches an ordinary device", pattern)
	}

	out, err := ParseSettings(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, in) {
		t.Errorf("round trip: %+v, want %+v", out, in)
	}

	if out, _ := ParseSettings([]byte(header)); out.NRD != nil {
		t.Errorf("no settings: NRD = %v", out.NRD)
	}
}

func TestLocalNamesAreCustomDNSMappingsWithAShortTTL(t *testing.T) {
	in := Settings{LocalNames: map[string]string{"nas.lan": "192.168.0.10", "printer.lan": "fd00::20"}}

	b, err := in.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		CustomDNS struct {
			CustomTTL string            `yaml:"customTTL"`
			Mapping   map[string]string `yaml:"mapping"`
		} `yaml:"customDNS"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.CustomDNS.CustomTTL != "5m" || !reflect.DeepEqual(doc.CustomDNS.Mapping, in.LocalNames) {
		t.Errorf("customDNS = %+v", doc.CustomDNS)
	}

	out, err := ParseSettings(b)
	if err != nil || !reflect.DeepEqual(out.LocalNames, in.LocalNames) {
		t.Errorf("parsed back = %v (%v)", out.LocalNames, err)
	}

	none, err := Settings{LocalNames: map[string]string{}}.Marshal()
	if err != nil || strings.Contains(string(none), "customDNS") {
		t.Errorf("no names still write customDNS, which would override config.yml's TTL:\n%s", none)
	}
}
