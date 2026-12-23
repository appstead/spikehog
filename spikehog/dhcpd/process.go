package dhcpd

import (
	"context"
	"log/slog"
	"os/signal"
	"syscall"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
	"github.com/0xERR0R/blocky/spikehog/neigh"
)

// Process is the whole DHCP server program: it runs until SIGINT or SIGTERM and returns the exit code.
// spikehog-dhcp is it; spikehog-dns runs itself as it where that program is missing.
func Process(log *slog.Logger) int {
	// ports 67 and 68 are below 1024: without the capability they open only where the system lets anyone bind
	// them (Docker does); otherwise the status and probes report the refusal
	if ok, err := RaiseNetBindService(); err != nil || !ok {
		log.Info("spikehog-dhcp: no CAP_NET_BIND_SERVICE; ports 67 and 68 open only if the system allows it",
			"error", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	err := Run(ctx, Options{
		Paths: dhcpconf.PathsIn(blockyconf.PathsFromEnv().DataDir),
		Log:   log,
		Neighbours: func() (all, live map[string]string, err error) {
			return neigh.ReadLive()
		},
	})
	if err != nil {
		log.Error("spikehog-dhcp: stopped", "error", err)

		return 1
	}

	return 0
}
