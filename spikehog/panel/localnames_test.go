package panel

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

// savedSettings is the settings file the panel wrote, as Blocky will load it.
func (h *harness) savedSettings() blockyconf.Settings {
	h.t.Helper()

	raw, err := blockyconf.ReadSettings(h.settingsPaths())
	if err != nil {
		h.t.Fatal(err)
	}

	st, err := blockyconf.ParseSettings(raw)
	if err != nil {
		h.t.Fatal(err)
	}

	return st
}

func TestALocalNameIsWhatTheDNSServerAnswers(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	res, body := h.do(http.MethodPut, "/api/settings",
		`{"localNames":[{"name":"NAS","address":"192.168.0.10"},{"name":"printer","address":"fd00::20"}]}`)
	expectStatus(t, res, http.StatusOK)

	if body["localSuffix"] != "lan" || fmt.Sprint(body["localNames"]) !=
		"[map[address:192.168.0.10 name:nas] map[address:fd00::20 name:printer]]" {
		t.Errorf("view: suffix %v, names %v", body["localSuffix"], body["localNames"])
	}

	// Blocky's own loader, on config.yml with the saved settings: what the DNS server will answer
	raw, err := blockyconf.ReadSettings(h.settingsPaths())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := h.ops.loadWith(raw)
	if err != nil {
		t.Fatal(err)
	}

	nas := cfg.CustomDNS.Mapping["nas.lan"]
	if len(nas) != 1 || nas[0].(*dns.A).A.String() != "192.168.0.10" {
		t.Errorf("nas.lan = %v", nas)
	}
	if printer := cfg.CustomDNS.Mapping["printer.lan"]; len(printer) != 1 || !isAAAA(printer[0]) {
		t.Errorf("printer.lan = %v", printer)
	}
	if ttl := time.Duration(cfg.CustomDNS.CustomTTL); ttl != 5*time.Minute {
		t.Errorf("customTTL = %v", ttl)
	}
}

func TestAnotherSuffixRenamesEveryLocalName(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	res, _ := h.do(http.MethodPut, "/api/settings", `{"localNames":[{"name":"nas","address":"192.168.0.10"}]}`)
	expectStatus(t, res, http.StatusOK)

	res, body := h.do(http.MethodPut, "/api/settings", `{"localSuffix":"home.arpa"}`)
	expectStatus(t, res, http.StatusOK)
	if body["localSuffix"] != "home.arpa" {
		t.Errorf("suffix = %v", body["localSuffix"])
	}
	if got := h.savedSettings().LocalNames; len(got) != 1 || got["nas.home.arpa"] != "192.168.0.10" {
		t.Errorf("saved = %v", got)
	}

	// none left: customDNS goes, and config.yml's own TTL with it
	res, body = h.do(http.MethodPut, "/api/settings", `{"localNames":[]}`)
	expectStatus(t, res, http.StatusOK)
	if names, _ := body["localNames"].([]any); names == nil || len(names) != 0 {
		t.Errorf("names after clearing = %v", body["localNames"])
	}
	if got := h.savedSettings().LocalNames; got != nil {
		t.Errorf("saved after clearing = %v", got)
	}
}

func TestALocalNameMustBeALabelForAPrivateAddress(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	many := make([]string, 0, maxLocalNames+1)
	for i := range maxLocalNames + 1 {
		many = append(many, fmt.Sprintf(`{"name":"d%d","address":"192.168.1.%d"}`, i, i%250+1))
	}

	for name, change := range map[string]string{
		"public address":      `{"localNames":[{"name":"nas","address":"8.8.8.8"}]}`,
		"loopback":            `{"localNames":[{"name":"nas","address":"127.0.0.1"}]}`,
		"not an address":      `{"localNames":[{"name":"nas","address":"nas.example"}]}`,
		"underscore":          `{"localNames":[{"name":"my_nas","address":"192.168.0.10"}]}`,
		"two labels":          `{"localNames":[{"name":"media.nas","address":"192.168.0.10"}]}`,
		"leading hyphen":      `{"localNames":[{"name":"-nas","address":"192.168.0.10"}]}`,
		"twice":               `{"localNames":[{"name":"nas","address":"192.168.0.10"},{"name":"NAS","address":"192.168.0.11"}]}`,
		"a public TLD suffix": `{"localSuffix":"home"}`,
		"mDNS suffix":         `{"localSuffix":"local"}`,
		"too many":            `{"localNames":[` + strings.Join(many, ",") + `]}`,
	} {
		res, body := h.do(http.MethodPut, "/api/settings", change)
		if res.status != http.StatusUnprocessableEntity || body["error"] != codeBadLocalName {
			t.Errorf("%s: %d %v", name, res.status, body)
		}
	}

	if _, err := os.Stat(h.settingsPaths().Settings()); err == nil && h.savedSettings().LocalNames != nil {
		t.Error("a refused change was saved")
	}
}

func TestABackupCarriesTheLocalNames(t *testing.T) {
	src := loggedIn(t)
	src.withShippedConfig()
	res, _ := src.do(http.MethodPut, "/api/settings",
		`{"localSuffix":"internal","localNames":[{"name":"nas","address":"10.0.0.5"}]}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = src.do(http.MethodGet, "/api/backup", "")
	expectStatus(t, res, http.StatusOK)

	dst := loggedIn(t)
	dst.withShippedConfig()
	res, _ = dst.do(http.MethodPost, "/api/backup", string(res.raw))
	expectStatus(t, res, http.StatusOK)

	if got := dst.savedSettings().LocalNames; len(got) != 1 || got["nas.internal"] != "10.0.0.5" {
		t.Errorf("restored = %v", got)
	}
}

func TestTheCertificateFollowsALocalNameForThisMachine(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	own := HostNames{DNS: []string{localhost}, IPs: []net.IP{net.ParseIP("192.168.77.7")}}
	certs := &PanelTLS{
		dir: filepath.Join(h.dataDir, tlsDirName), names: func() HostNames { return WithOwnLocalNames(h.cfg, own) },
		now: time.Now, log: slog.New(slog.DiscardHandler),
	}
	if err := certs.Refresh(); err != nil {
		t.Fatal(err)
	}
	h.server.tls = certs

	if err := verify(certs, "spikehog.lan", time.Now()); err == nil {
		t.Fatal("trusted before the name exists")
	}

	res, _ := h.do(http.MethodPut, "/api/settings",
		`{"localNames":[{"name":"spikehog","address":"192.168.77.7"},{"name":"tv","address":"192.168.77.8"}]}`)
	expectStatus(t, res, http.StatusOK)

	if err := verify(certs, "spikehog.lan", time.Now()); err != nil {
		t.Errorf("spikehog.lan right after the change: %v", err)
	}
	c, _ := certs.GetCertificate(nil)
	if slices.Contains(c.Leaf.DNSNames, "tv.lan") {
		t.Error("the certificate names another device")
	}
}

func isAAAA(rr dns.RR) bool {
	_, ok := rr.(*dns.AAAA)

	return ok
}
