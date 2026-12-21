// Package panel is the spikehog web panel: a small HTTP server that sits next to
// Blocky, guards it with a password and exposes what the web UI needs. Blocky's own
// API is bound to localhost and is reached only through this server.
package panel

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xERR0R/blocky/spikehog/layout"
)

const (
	defaultListen    = ":8080"
	defaultTLSListen = ":8443"
	// TLSOff in SPIKEHOG_PANEL_TLS_LISTEN turns HTTPS off.
	TLSOff            = "off"
	defaultBlockyURL  = "http://127.0.0.1:4000"
	defaultDNSAddr    = "127.0.0.1:53"
	defaultSessionTTL = 30 * 24 * time.Hour
)

// Config holds the panel settings. All of them come from the environment so the
// same image works in docker compose without a second config file.
type Config struct {
	// Listen is the address the panel listens on (SPIKEHOG_PANEL_LISTEN).
	Listen string
	// TLSListen is the address of the panel's HTTPS (SPIKEHOG_PANEL_TLS_LISTEN); TLSOff turns it off.
	TLSListen string
	// BlockyURL is the base URL of Blocky's HTTP API (SPIKEHOG_BLOCKY_URL).
	BlockyURL string
	// DataDir is the writable data directory shared with Blocky (SPIKEHOG_DATA_DIR).
	DataDir string
	// ConfigDir is Blocky's config directory, read-only for the panel (SPIKEHOG_CONFIG_DIR).
	ConfigDir string
	// DNSAddr is where Blocky answers DNS on this host (SPIKEHOG_DNS_ADDR), for the setup check.
	DNSAddr string
	// SessionTTL is how long a login stays valid.
	SessionTTL time.Duration
	// AllowedHosts are host names the panel answers to besides IP addresses and local names
	// (SPIKEHOG_PANEL_HOSTS, comma-separated, lower case); "*.example.com" allows its subdomains.
	AllowedHosts []string
	// InstallDir is a native install's directory (layout.InstallDir); empty in the image.
	InstallDir string
}

// ConfigFromEnv reads the configuration from environment variables, falling back
// to the defaults used by the docker image.
func ConfigFromEnv() Config {
	return Config{
		Listen:       envOr("SPIKEHOG_PANEL_LISTEN", defaultListen),
		TLSListen:    envOr("SPIKEHOG_PANEL_TLS_LISTEN", defaultTLSListen),
		BlockyURL:    envOr("SPIKEHOG_BLOCKY_URL", defaultBlockyURL),
		DataDir:      envOr("SPIKEHOG_DATA_DIR", layout.DataDir),
		ConfigDir:    envOr("SPIKEHOG_CONFIG_DIR", layout.ConfigDir),
		DNSAddr:      envOr("SPIKEHOG_DNS_ADDR", defaultDNSAddr),
		SessionTTL:   defaultSessionTTL,
		AllowedHosts: parseHostList(os.Getenv("SPIKEHOG_PANEL_HOSTS")),
		InstallDir:   layout.InstallDir,
	}
}

// parseHostList splits a comma-separated list of host names into lower-case names without a final dot.
func parseHostList(raw string) []string {
	var hosts []string

	for entry := range strings.SplitSeq(raw, ",") {
		if h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(entry)), "."); h != "" {
			hosts = append(hosts, h)
		}
	}

	return hosts
}

// QueryLogPath is Blocky's SQLite query log (queryLog.target in config.yml).
func (c Config) QueryLogPath() string {
	return filepath.Join(c.DataDir, "querylog.db")
}

// PanelDir is where the panel keeps its own state (password hash, settings).
func (c Config) PanelDir() string {
	return filepath.Join(c.DataDir, "panel")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return fallback
}
