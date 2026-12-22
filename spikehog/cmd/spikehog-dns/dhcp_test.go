package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// testDHCP supervises the test binary playing spikehog-dhcp in mode; starts counts its starts.
func testDHCP(t *testing.T, mode string) (*dhcpSupervisor, *atomic.Int32, string) {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "dhcp")
	ready := filepath.Join(t.TempDir(), "ready")
	starts := &atomic.Int32{}

	d := &dhcpSupervisor{
		dir: dir,
		command: func(ctx context.Context) *exec.Cmd {
			starts.Add(1)

			cmd := exec.CommandContext(ctx, os.Args[0])
			cmd.Env = append(os.Environ(), fakeModeEnv+"="+mode, fakeReadyEnv+"="+ready)

			return cmd
		},
		log:       slog.New(slog.DiscardHandler),
		lookEvery: 10 * time.Millisecond, restartMin: 10 * time.Millisecond, restartMax: 40 * time.Millisecond,
		healthy: time.Minute,
	}

	return d, starts, ready
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); !cond(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting: " + what)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func TestDHCPStartsOnlyOnceThePanelCreatedItsDirectory(t *testing.T) {
	d, starts, ready := testDHCP(t, "dhcp-graceful")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		d.run(ctx)
	}()

	time.Sleep(50 * time.Millisecond)
	if starts.Load() != 0 {
		t.Fatal("started without the DHCP directory")
	}

	if err := os.Mkdir(d.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "spikehog-dhcp to start", func() bool {
		_, err := os.Stat(ready)

		return err == nil
	})

	cancel()
	<-done

	if _, err := os.Stat(ready + ".stopped"); err != nil {
		t.Fatal("spikehog-dhcp was not given SIGTERM to save its state")
	}
}

func TestAFailingDHCPServerIsRestartedWithoutTouchingDNS(t *testing.T) {
	d, starts, _ := testDHCP(t, "fail")
	if err := os.Mkdir(d.dir, 0o700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		d.run(ctx)
	}()

	waitFor(t, "three starts", func() bool { return starts.Load() >= 3 })
	cancel()
	<-done
}

func TestWithoutItsOwnProgramTheDHCPServerIsSpikehogDNSItself(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "spikehog-dhcp")
	command := dhcpCommand(bin, "/opt/spikehog/bin/spikehog-dns")

	if got := command(t.Context()).Args; !slices.Equal(got, []string{"/opt/spikehog/bin/spikehog-dns", "dhcp"}) {
		t.Fatalf("without spikehog-dhcp: %v", got)
	}

	if err := os.WriteFile(bin, nil, 0o700); err != nil {
		t.Fatal(err)
	}

	if got := command(t.Context()).Args; !slices.Equal(got, []string{bin}) {
		t.Fatalf("once an update brought it: %v", got)
	}
}
