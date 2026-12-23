package panel

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// withHTTPS gives h's server the panel's certificate and serves the same handler over HTTPS, as
// spikehog-panel does next to plain HTTP. It returns a harness on HTTPS, logged in there too (a client that
// trusts the CA), and a plain HTTP one that does not follow redirects.
func withHTTPS(t *testing.T, h *harness) (secure, plain *harness, certs *PanelTLS) {
	t.Helper()

	names, now := HostNames{DNS: []string{"localhost"}, IPs: []net.IP{net.ParseIP("127.0.0.1")}}, time.Now()
	certs = loadTestTLS(t, h.dataDir, &names, &now)

	served, err := certs.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}

	// httptest puts its own certificate in Certificates when there is none, and a client without SNI (an IP
	// address) gets that one rather than GetCertificate's
	tlsSrv := httptest.NewUnstartedServer(h.srv.Config.Handler)
	tlsSrv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*served}}
	tlsSrv.StartTLS()
	t.Cleanup(tlsSrv.Close)

	_, port, _ := net.SplitHostPort(tlsSrv.Listener.Addr().String())
	h.server.cfg.TLSListen = ":" + port
	h.server.tls = certs
	certs.SetServing(true)

	roots := x509.NewCertPool()
	roots.AddCert(certs.ca)

	s := *h
	s.srv = tlsSrv
	s.client = &http.Client{Jar: h.client.Jar, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
	}}

	p := *h
	p.client = &http.Client{Jar: h.client.Jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	if h.server.auth.IsSetUp() {
		res, _ := s.do(http.MethodPost, "/api/login", `{"password":"correct horse battery"}`)
		expectStatus(t, res, http.StatusOK)
	}

	return &s, &p, certs
}

func TestHTTPSOnlyIsTurnedOnFromHTTPSAndThenPlainHTTPRedirects(t *testing.T) {
	h := loggedIn(t)
	secure, plain, certs := withHTTPS(t, h)

	res, body := plain.do(http.MethodPut, "/api/preferences", `{"httpsOnly":true}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "https_required" {
		t.Fatalf("from plain HTTP: error = %v", body["error"])
	}

	res, _ = secure.do(http.MethodPut, "/api/preferences", `{"httpsOnly":true}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = plain.do(http.MethodGet, "/api/status?x=1", "")
	expectStatus(t, res, http.StatusPermanentRedirect)
	if want := secure.srv.URL + "/api/status?x=1"; res.header.Get("Location") != want {
		t.Errorf("Location = %q, want %q", res.header.Get("Location"), want)
	}

	// the container's healthcheck stays on plain HTTP
	res, _ = plain.do(http.MethodGet, "/healthz", "")
	expectStatus(t, res, http.StatusOK)

	// HTTPS went down: plain HTTP serves again rather than sending everyone to a dead port
	certs.SetServing(false)
	res, _ = plain.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusOK)
}

func TestHSTSNeedsHTTPSOnlyAndIsSentOverHTTPSAlone(t *testing.T) {
	h := loggedIn(t)
	secure, plain, _ := withHTTPS(t, h)

	res, body := secure.do(http.MethodPut, "/api/preferences", `{"hsts":true}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "https_required" {
		t.Fatalf("hsts without httpsOnly: error = %v", body["error"])
	}

	res, _ = secure.do(http.MethodPut, "/api/preferences", `{"httpsOnly":true,"hsts":true}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = secure.do(http.MethodGet, "/api/status", "")
	if res.header.Get("Strict-Transport-Security") != hstsHeader {
		t.Errorf("over HTTPS: HSTS = %q", res.header.Get("Strict-Transport-Security"))
	}

	res, _ = plain.do(http.MethodGet, "/healthz", "")
	if res.header.Get("Strict-Transport-Security") != "" {
		t.Error("HSTS over plain HTTP")
	}

	// turning both off works from anywhere
	res, _ = secure.do(http.MethodPut, "/api/preferences", `{}`)
	expectStatus(t, res, http.StatusOK)
	res, _ = plain.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusOK)
}

func TestASessionStartedOverHTTPSHasASecureCookie(t *testing.T) {
	h := newHarness(t)
	secure, _, _ := withHTTPS(t, h)

	res, _ := secure.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	cookie := res.header.Get("Set-Cookie")
	if !strings.Contains(cookie, "Secure") || !strings.Contains(cookie, "HttpOnly") {
		t.Errorf("Set-Cookie = %q", cookie)
	}
}

func TestTheSetupScreenShowsTheCAFingerprintAndTheCACanBeDownloaded(t *testing.T) {
	h := newHarness(t)

	if _, body := h.do(http.MethodGet, "/api/session", ""); body["https"] != nil {
		t.Fatalf("HTTPS off: https = %v", body["https"])
	}

	_, plain, certs := withHTTPS(t, h)

	_, body := plain.do(http.MethodGet, "/api/session", "")
	info, _ := body["https"].(map[string]any)
	if info["fingerprint"] != certs.Fingerprint() || info["port"] != float64(plain.server.httpsPort()) {
		t.Fatalf("https = %v", body["https"])
	}

	res, _ := plain.do(http.MethodGet, "/api/tls/ca.crt", "")
	expectStatus(t, res, http.StatusUnauthorized)

	res, _ = plain.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, _ = plain.do(http.MethodGet, "/api/tls/ca.crt", "")
	expectStatus(t, res, http.StatusOK)
	if !bytes.Equal(res.raw, certs.CADER()) || res.header.Get("Content-Type") != "application/x-x509-ca-cert" {
		t.Errorf("CA download: %d bytes, %q", len(res.raw), res.header.Get("Content-Type"))
	}
}

func TestARestoreKeepsThisMachinesHTTPSChoice(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	secure, _, _ := withHTTPS(t, h)

	res, _ := secure.do(http.MethodPut, "/api/preferences", `{"httpsOnly":true,"hideAddresses":true}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = secure.do(http.MethodGet, "/api/backup", "")
	expectStatus(t, res, http.StatusOK)
	backup := string(res.raw)

	res, _ = secure.do(http.MethodPut, "/api/preferences", `{"hideAddresses":false}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = secure.do(http.MethodPost, "/api/backup", backup)
	expectStatus(t, res, http.StatusOK)

	_, body := secure.do(http.MethodGet, "/api/preferences", "")
	if body["httpsOnly"] != false || body["hideAddresses"] != true {
		t.Errorf("after restore: %v, want the backup's choices but this machine's httpsOnly", body)
	}
}

func TestAllowHTTPTurnsHTTPSOnlyAndHSTSOff(t *testing.T) {
	dir := t.TempDir()
	store := newPreferencesStore(dir)
	if err := store.Set(Preferences{HideAddresses: true, HTTPSOnly: true, HSTS: true}); err != nil {
		t.Fatal(err)
	}

	if err := AllowHTTP(dir); err != nil {
		t.Fatal(err)
	}

	got, err := newPreferencesStore(dir).Get()
	if err != nil || got != (Preferences{HideAddresses: true}) {
		t.Errorf("after allow-http: %+v, %v", got, err)
	}
}

func TestHTTPAndHTTPSLoginsKeepTheirOwnCookies(t *testing.T) {
	h := loggedIn(t)
	secure, plain, _ := withHTTPS(t, h)

	login := `{"password":"correct horse battery"}`

	res, _ := secure.do(http.MethodPost, "/api/login", login)
	expectStatus(t, res, http.StatusOK)

	overTLS := res.header.Get("Set-Cookie")
	if !strings.HasPrefix(overTLS, secureCookieName+"=") || !strings.Contains(overTLS, "Secure") ||
		!strings.Contains(overTLS, "Path=/") {
		t.Errorf("HTTPS cookie: %q", overTLS)
	}

	res, _ = plain.do(http.MethodPost, "/api/login", login)
	expectStatus(t, res, http.StatusOK)

	if got := res.header.Get("Set-Cookie"); !strings.HasPrefix(got, cookieName+"=") || strings.Contains(got, "Secure") {
		t.Errorf("HTTP cookie: %q", got)
	}

	// logging out over HTTP ends that session only
	res, _ = plain.do(http.MethodPost, "/api/logout", "{}")
	expectStatus(t, res, http.StatusNoContent)

	res, _ = plain.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusUnauthorized)

	if _, body := secure.do(http.MethodGet, "/api/session", ""); body["authenticated"] != true {
		t.Error("the HTTPS session ended too")
	}
}
