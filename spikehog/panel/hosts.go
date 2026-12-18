package panel

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// checkHost refuses requests addressed to a host name the panel does not know. A rebound attacker name
// passes the same-origin checks, since the browser thinks it talks to that name; only Host gives it away.
func (s *Server) checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || hostAllowed(r.Host, s.cfg.AllowedHosts) {
			next.ServeHTTP(w, r)

			return
		}

		if isAPIPath(r.URL.Path) {
			writeError(w, http.StatusForbidden, "bad_host",
				"open the panel by its IP address or local name, or add this name to SPIKEHOG_PANEL_HOSTS")

			return
		}

		http.Error(w, "spikehog: this host name is not allowed; add it to SPIKEHOG_PANEL_HOSTS", http.StatusForbidden)
	})
}

func isAPIPath(p string) bool {
	for _, prefix := range []string{"/api", mcpPath} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}

	return false
}

// hostAllowed reports whether a Host header names this panel: an IP address, localhost, a single-label or
// local name, or one of extra (lower case; "*.example.com" matches its subdomains).
func hostAllowed(hostport string, extra []string) bool {
	host, bracketed := splitHost(hostport)
	if host == "" {
		return false
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Is4() || bracketed
	}
	if strings.Contains(host, ":") {
		return false // an IPv6 address must be in brackets
	}

	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return false
	}
	if host == "localhost" || !strings.Contains(host, ".") {
		return true
	}

	// public DNS does not serve these, so a web page cannot point one at the panel the way it can a name it owns
	for _, suffix := range []string{".local", ".lan", ".home.arpa", ".internal"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}

	for _, allowed := range extra {
		if domain, ok := strings.CutPrefix(allowed, "*."); ok {
			if strings.HasSuffix(host, "."+domain) {
				return true
			}

			continue
		}

		if host == allowed {
			return true
		}
	}

	return false
}

// splitHost drops the port from a Host header and the brackets around an IPv6 address.
func splitHost(hostport string) (host string, bracketed bool) {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h, strings.HasPrefix(hostport, "[")
	}

	if inner, ok := strings.CutPrefix(hostport, "["); ok {
		if inner, ok = strings.CutSuffix(inner, "]"); ok {
			return inner, true
		}
	}

	return hostport, false
}
