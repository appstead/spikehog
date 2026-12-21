package panel

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
)

// hstsHeader: a year; set only once the user turned it on from a page served over HTTPS.
const hstsHeader = "max-age=31536000"

// httpsInfo is what the setup screen and Settings show of the panel's HTTPS.
type httpsInfo struct {
	Port int `json:"port"`
	// Fingerprint is the SHA-256 fingerprint of the CA to trust.
	Fingerprint string `json:"fingerprint"`
}

// httpsPort is the port of the panel's HTTPS; 0 when it is off.
func (s *Server) httpsPort() int {
	if s.tls == nil {
		return 0
	}

	_, port, err := net.SplitHostPort(s.cfg.TLSListen)
	if err != nil {
		return 0
	}

	n, err := strconv.Atoi(port)
	if err != nil {
		return 0
	}

	return n
}

func (s *Server) httpsInfo() *httpsInfo {
	port := s.httpsPort()
	if port == 0 {
		return nil
	}

	return &httpsInfo{Port: port, Fingerprint: s.tls.Fingerprint()}
}

// httpsOnly redirects plain HTTP to HTTPS once the user chose it, and only while the HTTPS server is up, so
// a certificate or port problem never locks them out; /healthz stays on HTTP for the healthcheck.
func (s *Server) httpsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefs, err := s.prefs.Get()
		if err != nil {
			s.log.Warn("Server.httpsOnly: the preferences cannot be read; serving plain HTTP", "error", err)
			next.ServeHTTP(w, r)

			return
		}

		if r.TLS != nil {
			if prefs.HSTS {
				w.Header().Set("Strict-Transport-Security", hstsHeader)
			}

			next.ServeHTTP(w, r)

			return
		}

		port := s.httpsPort()
		if !prefs.HTTPSOnly || port == 0 || !s.tls.Serving() || r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)

			return
		}

		target, ok := httpsTarget(r, port, s.cfg.AllowedHosts)
		if !ok {
			next.ServeHTTP(w, r)

			return
		}

		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusPermanentRedirect)
	})
}

// httpsTarget is r's URL on the panel's HTTPS: the same host, which must be one the panel answers to (checkHost
// already refused others), so the redirect never leads off the panel.
func httpsTarget(r *http.Request, port int, allowed []string) (string, bool) {
	if !hostAllowed(r.Host, allowed) {
		return "", false
	}

	host, _ := splitHost(r.Host)
	u := url.URL{Scheme: "https", Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: r.URL.Path,
		RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}

	return u.String(), true
}

// handleCACert serves GET /api/tls/ca.crt: the CA in DER, the form phones install from a download.
func (s *Server) handleCACert(w http.ResponseWriter, _ *http.Request) {
	if s.tls == nil {
		writeError(w, http.StatusNotFound, "https_off", "HTTPS is off (SPIKEHOG_PANEL_TLS_LISTEN=off)")

		return
	}

	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="spikehog-ca.crt"`)
	_, _ = w.Write(s.tls.CADER())
}
