// Command spikehog-dns starts Blocky (/app/spikehog) with config.yml and the panel's settings on top, and
// restarts it when the panel changes them. Blocky reads its config once, and the image has no shell.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

const (
	blockyBin = "/app/spikehog"
	// Blocky picks its config from this variable (cmd/root.go).
	envBlockyConfig = "BLOCKY_CONFIG_FILE"

	pollEvery = 2 * time.Second
	quickExit = 30 * time.Second
	// Blocky's own graceful shutdown is shorter; past this it is killed.
	stopTimeout = 30 * time.Second
)

func main() {
	os.Exit(run())
}

func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if len(os.Args) > 1 {
		log.Error("spikehog-dns takes no arguments; run other commands with " + blockyBin)

		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sup := &blockyconf.Supervisor{
		Paths:     blockyconf.PathsFromEnv(),
		Start:     startBlocky,
		Poll:      pollEvery,
		QuickExit: quickExit,
		Log:       log,
		Now:       time.Now,
	}

	if err := sup.Run(ctx); err != nil {
		log.Error("spikehog-dns: the DNS server stopped", "error", err)

		return 1
	}

	return 0
}

type blockyProcess struct{ cmd *exec.Cmd }

func (p blockyProcess) Stop() error { return p.cmd.Process.Signal(syscall.SIGTERM) }

func (p blockyProcess) Wait() error { return p.cmd.Wait() }

func startBlocky(ctx context.Context, configPath string) (blockyconf.Process, error) {
	cmd := exec.CommandContext(ctx, blockyBin, "serve")
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopTimeout
	cmd.Env = append(os.Environ(), envBlockyConfig+"="+configPath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("run %s: %w", blockyBin, err)
	}

	return blockyProcess{cmd: cmd}, nil
}
