package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	// dhcpLookEvery is how often spikehog-dns looks for the DHCP directory the panel creates.
	dhcpLookEvery = 5 * time.Second
	// dhcpRestart grows from dhcpRestartMin to dhcpRestartMax while spikehog-dhcp keeps failing; leases
	// last hours, so a minute between attempts drops nobody.
	dhcpRestartMin = time.Second
	dhcpRestartMax = time.Minute
	// dhcpHealthy is how long spikehog-dhcp runs before a failure counts as new.
	dhcpHealthy = time.Minute
)

// dhcpSupervisor runs spikehog-dhcp once the panel has created dir, and restarts it when it ends. It runs
// apart from Blocky: a failing DHCP server must not touch DNS.
type dhcpSupervisor struct {
	dir     string
	command func(context.Context) *exec.Cmd
	log     *slog.Logger

	lookEvery, restartMin, restartMax, healthy time.Duration
}

func (d *dhcpSupervisor) run(ctx context.Context) {
	delay := d.restartMin

	for {
		if _, err := os.Stat(d.dir); err != nil {
			if !sleep(ctx, d.lookEvery) {
				return
			}

			continue
		}

		started := time.Now()
		err := d.runOnce(ctx)

		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			d.log.Warn("spikehog-dns: no spikehog-dhcp next to it; DHCP is off", "error", err)

			return
		}
		if time.Since(started) >= d.healthy {
			delay = d.restartMin
		}

		d.log.Error("spikehog-dns: spikehog-dhcp ended; starting it again", "error", err, "in", delay)

		if !sleep(ctx, delay) {
			return
		}

		delay = min(delay*2, d.restartMax)
	}
}

// runOnce runs spikehog-dhcp until it ends, or until ctx ends: then it gets SIGTERM, to save its state.
func (d *dhcpSupervisor) runOnce(ctx context.Context) error {
	cmd := d.command(ctx)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopTimeout
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	return cmd.Wait()
}

func dhcpCommand(bin string) func(context.Context) *exec.Cmd {
	return func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, bin) }
}

// sleep waits d, and reports false when ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
