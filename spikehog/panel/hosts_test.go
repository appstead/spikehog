package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHostAllowed(t *testing.T) {
	extra := []string{"dns.example.com", "*.home.example.net"}

	for host, want := range map[string]bool{
		"192.168.1.10:8080":        true,
		"192.168.1.10":             true,
		"[fd00::1]:8080":           true,
		"[::1]":                    true,
		"localhost:8080":           true,
		"LOCALHOST":                true,
		"spikehog:8080":            true,
		"spikehog.local":           true,
		"pi.lan:8080":              true,
		"nas.home.arpa":            true,
		"box.internal":             true,
		"spikehog.lan.":            true,
		"dns.example.com:8080":     true,
		"DNS.Example.com":          true,
		"pi.home.example.net":      true,
		"a.b.home.example.net":     true,
		"":                         false,
		"evil.example":             false,
		"evil.example:8080":        false,
		"home.example.net":         false,
		"evil.dns.example.com":     false,
		"dns.example.com.evil.net": false,
		"lan.evil.com":             false,
		"evilhome.example.net":     false,
		"fd00::1":                  false,
		"::1:8080":                 false,
		"spikehog.local.evil.com":  false,
		"192.168.1.10.nip.io:8080": false,
	} {
		if got := hostAllowed(host, extra); got != want {
			t.Errorf("hostAllowed(%q) = %v, want %v", host, got, want)
		}
	}
}

// requestForHost sends a GET with the given Host header to the harness's server.
func (h *harness) requestForHost(path, host string) result {
	h.t.Helper()

	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodGet, h.srv.URL+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Host = host

	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatal(err)
	}

	res := result{method: http.MethodGet, path: path, status: resp.StatusCode, header: resp.Header, raw: raw}
	_ = json.Unmarshal(raw, &res.body)

	return res
}

func TestRequestsForAnUnknownHostAreRefused(t *testing.T) {
	h := newHarness(t)

	for _, p := range []string{"/api/session", mcpPath} {
		res := h.requestForHost(p, "evil.example:8080")
		expectStatus(t, res, http.StatusForbidden)
		if res.body["error"] != "bad_host" {
			t.Fatalf("%s for evil.example: %s", p, res.raw)
		}
	}

	res := h.requestForHost("/", "evil.example")
	expectStatus(t, res, http.StatusForbidden)
	if strings.Contains(string(res.raw), "<html>") {
		t.Fatal("the UI must not be served to an unknown host")
	}

	// docker's healthcheck must work whatever the Host
	res = h.requestForHost("/healthz", "evil.example")
	expectStatus(t, res, http.StatusOK)
}

func TestRequestsForLocalHostsAreServed(t *testing.T) {
	h := newHarness(t)

	for _, host := range []string{"192.168.1.10:8080", "[fd00::53]:8080", "localhost", "spikehog", "pi.lan:8080"} {
		res := h.requestForHost("/api/session", host)
		expectStatus(t, res, http.StatusOK)
	}
}

func TestPanelHostsFromConfigAreServed(t *testing.T) {
	h := newHarnessWith(t, func(c *Config) { c.AllowedHosts = []string{"dns.example.com", "*.home.example.net"} })

	for _, host := range []string{"dns.example.com:8080", "pi.home.example.net"} {
		res := h.requestForHost("/api/session", host)
		expectStatus(t, res, http.StatusOK)
	}

	res := h.requestForHost("/api/session", "other.example.com")
	expectStatus(t, res, http.StatusForbidden)
}
