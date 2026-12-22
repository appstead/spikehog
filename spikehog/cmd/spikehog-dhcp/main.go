// Command spikehog-dhcp is spikehog's DHCP server. spikehog-dns starts it once the panel has created the DHCP
// directory; it serves only while the panel's settings turn it on (spikehog/dhcpd).
package main

import (
	"log/slog"
	"os"

	"github.com/0xERR0R/blocky/spikehog/dhcpd"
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

	return dhcpd.Process(log)
}
