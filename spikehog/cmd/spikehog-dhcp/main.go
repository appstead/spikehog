// Command spikehog-dhcp is spikehog's DHCP server. spikehog-dns starts it once the panel has created the DHCP
// directory; it serves only while the panel's settings turn it on (spikehog/dhcpd).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
	"github.com/0xERR0R/blocky/spikehog/dhcpd"
	"github.com/0xERR0R/blocky/spikehog/neigh"
)

func main() {
	os.Exit(run())
}

func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if len(os.Args) > 1 {
		log.Error("spikehog-dhcp takes no arguments")

		return 2
	}

	// ports 67 and 68 are below 1024: without the capability they open only where the system lets anyone bind
	// them (Docker does); otherwise the status and probes report the refusal
	if ok, err := dhcpd.RaiseNetBindService(); err != nil || !ok {
		log.Info("spikehog-dhcp: no CAP_NET_BIND_SERVICE; ports 67 and 68 open only if the system allows it",
			"error", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	err := dhcpd.Run(ctx, dhcpd.Options{
		Paths:      dhcpconf.PathsIn(blockyconf.PathsFromEnv().DataDir),
		Log:        log,
		Neighbours: func() (map[string]string, error) { return neigh.Read() },
	})
	if err != nil {
		log.Error("spikehog-dhcp: stopped", "error", err)

		return 1
	}

	return 0
}
