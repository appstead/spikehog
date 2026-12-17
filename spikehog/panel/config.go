// Package panel is the spikehog web panel: a small HTTP server that sits next to
// Blocky, guards it with a password and exposes what the web UI needs. Blocky's own
// API is bound to localhost and is reached only through this server.
package panel

import (
	"os"
	"path/filepath"
	"time"
)

const (
	defaultListen     = ":8080"
	defaultBlockyURL  = "http://127.0.0.1:4000"
	defaultDataDir    = "/app/data"
	defaultConfigDir  = "/app/config"
	defaultDNSAddr    = "127.0.0.1:53"
	defaultSessionTTL = 30 * 24 * time.Hour
)

// Config holds the panel settings. All of them come from the environment so the
// same image works in docker compose without a second config file.
type Config struct {
	// Listen is the address the panel listens on (SPIKEHOG_PANEL_LISTEN).
	Listen string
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
}

// ConfigFromEnv reads the configuration from environment variables, falling back
// to the defaults used by the docker image.
func ConfigFromEnv() Config {
	return Config{
		Listen:     envOr("SPIKEHOG_PANEL_LISTEN", defaultListen),
		BlockyURL:  envOr("SPIKEHOG_BLOCKY_URL", defaultBlockyURL),
		DataDir:    envOr("SPIKEHOG_DATA_DIR", defaultDataDir),
		ConfigDir:  envOr("SPIKEHOG_CONFIG_DIR", defaultConfigDir),
		DNSAddr:    envOr("SPIKEHOG_DNS_ADDR", defaultDNSAddr),
		SessionTTL: defaultSessionTTL,
	}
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
