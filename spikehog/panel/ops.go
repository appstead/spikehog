package panel

import (
	"log/slog"
	"time"
)

// Ops is what the panel does for a user, apart from HTTP: the web API calls it, and so can other front
// ends. It never reaches Blocky except through Blocky, so Blocky's API stays local.
type Ops struct {
	cfg       Config
	blocky    *Blocky
	queries   *QueryLog
	rules     *Rules
	devices   *Devices
	activity  *activityCache
	refresher *listRefresher
	settings  *settingsStore
	// neighbours maps IP addresses to MAC addresses (the host's neighbour table)
	neighbours func() (map[string]string, error)
	// applyWait is how long a rule change waits for Blocky to use it.
	applyWait time.Duration
	log       *slog.Logger
}
