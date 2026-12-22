package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

// The test binary plays Blocky when started with these variables: fakeModeEnv says how it behaves,
// fakeReadyEnv names the file it creates once its signal handlers are in place.
const (
	fakeModeEnv  = "SPIKEHOG_DNS_TEST_FAKE_BLOCKY"
	fakeReadyEnv = "SPIKEHOG_DNS_TEST_READY"

	// exit codes of the "graceful" fake, one per signal it got
	exitOnUSR1 = 10
	exitOnHUP  = 11

	// the last line the "validate-fail" fake prints, as Blocky's validate command does on a bad config
	fakeValidateReason = "Error: unable to load configuration file"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeModeEnv); mode != "" {
		os.Exit(fakeBlocky(mode))
	}

	os.Exit(m.Run())
}

func fakeBlocky(mode string) int {
	sigs := make(chan os.Signal, 1)

	switch mode {
	case "graceful", "failing-stop":
		signal.Notify(sigs, syscall.SIGTERM, syscall.SIGUSR1, syscall.SIGHUP)
	case "hangs": // on its way down for ever
		signal.Ignore(syscall.SIGTERM)
	case "fail":
		return 3
	case "validate-hangs":
		time.Sleep(time.Minute)

		return 0
	case "dhcp-graceful": // spikehog-dhcp: saves its state on SIGTERM, then ends cleanly
		signal.Notify(sigs, syscall.SIGTERM)
	case "validate-ok":
		return 0
	case "validate-fail":
		fmt.Fprintln(os.Stderr, strings.Repeat("noise ", 200))
		fmt.Fprintln(os.Stderr, fakeValidateReason)

		return 1
	}

	if err := os.WriteFile(os.Getenv(fakeReadyEnv), nil, 0o600); err != nil {
		return 1
	}

	select {
	case sig := <-sigs:
		switch {
		case sig == syscall.SIGUSR1:
			return exitOnUSR1
		case sig == syscall.SIGHUP:
			return exitOnHUP
		case mode == "failing-stop":
			return 1
		case mode == "dhcp-graceful":
			if err := os.WriteFile(os.Getenv(fakeReadyEnv)+".stopped", nil, 0o600); err != nil {
				return 1
			}

			return 0
		default:
			return 0
		}
	case <-time.After(time.Minute):
		return 2
	}
}

// startFake starts the test binary as Blocky and waits until it handles signals.
func startFake(ctx context.Context, t *testing.T, mode string) (*blockyRunner, blockyconf.Process) {
	t.Helper()

	ready := filepath.Join(t.TempDir(), "ready")
	t.Setenv(fakeModeEnv, mode)
	t.Setenv(fakeReadyEnv, ready)

	b := &blockyRunner{
		command:   func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, os.Args[0]) },
		killAfter: stopTimeout,
		log:       slog.New(slog.DiscardHandler),
	}
	if mode == "hangs" {
		b.killAfter = 50 * time.Millisecond
	}

	p, err := b.start(ctx, "config.yml")
	if err != nil {
		t.Fatal(err)
	}

	if mode == "fail" {
		return b, p
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			return b, p
		}
		if time.Now().After(deadline) {
			t.Fatal("the fake Blocky did not start")
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func exitCode(err error) int {
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}

	return -1
}

func TestDockerStopEndsBlockyCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	_, p := startFake(ctx, t, "graceful")

	cancel() // what SIGTERM to spikehog-dns does

	if err := p.Wait(); err != nil {
		t.Errorf("Wait = %v, want nil for a Blocky that shut down when asked", err)
	}
}

func TestBlockyEndedByTheSIGTERMItWasSentHasNotFailed(t *testing.T) {
	_, p := startFake(t.Context(), t, "plain")

	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}

	if err := p.Wait(); err != nil {
		t.Errorf("Wait = %v, want nil", err)
	}
}

func TestBlockyFailingWhileStoppingIsAnError(t *testing.T) {
	_, p := startFake(t.Context(), t, "failing-stop")

	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}

	if err := p.Wait(); exitCode(err) != 1 {
		t.Errorf("Wait = %v, want exit status 1", err)
	}
}

func TestABlockyThatDoesNotStopIsKilled(t *testing.T) {
	_, p := startFake(t.Context(), t, "hangs") // the context stays, as on a settings change

	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}

	waited := make(chan error, 1)
	go func() { waited <- p.Wait() }()

	select {
	case err := <-waited:
		if err == nil {
			t.Error("a killed Blocky did not stop cleanly")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("DNS waits for ever for a Blocky that ignores SIGTERM")
	}
}

func TestBlockyExitingByItselfIsAnError(t *testing.T) {
	_, p := startFake(t.Context(), t, "fail")

	if err := p.Wait(); exitCode(err) != 3 {
		t.Errorf("Wait = %v, want exit status 3", err)
	}
}

func TestSIGUSR1IsPassedOnToBlockyAndSIGHUPIsNot(t *testing.T) {
	b, p := startFake(t.Context(), t, "graceful")

	// unbuffered: each send returns only once relay has taken the signal, so SIGHUP is handled first
	sigs := make(chan os.Signal)
	go b.relay(t.Context(), sigs, slog.New(slog.DiscardHandler))

	sigs <- syscall.SIGHUP
	sigs <- syscall.SIGUSR1

	if err := p.Wait(); exitCode(err) != exitOnUSR1 {
		t.Errorf("Wait = %v, want the exit code the fake uses for SIGUSR1 (%d)", err, exitOnUSR1)
	}
}

func fakeValidate(mode string) func(context.Context, string) *exec.Cmd {
	return func(ctx context.Context, configPath string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "validate", "--config", configPath)
		cmd.Env = append(os.Environ(), fakeModeEnv+"="+mode)

		return cmd
	}
}

func TestValidationPassesWhenBlockyAcceptsTheConfig(t *testing.T) {
	if err := validateWith(fakeValidate("validate-ok"), time.Minute)("/app/data/blocky"); err != nil {
		t.Errorf("validate = %v, want nil", err)
	}
}

func TestValidationFailureCarriesBlockysReason(t *testing.T) {
	err := validateWith(fakeValidate("validate-fail"), time.Minute)("/app/data/blocky")

	if exitCode(err) != 1 {
		t.Fatalf("validate = %v, want Blocky's exit status 1", err)
	}
	if !strings.Contains(err.Error(), fakeValidateReason) {
		t.Errorf("validate = %v, want the end of Blocky's output in it", err)
	}
	if errors.Is(err, blockyconf.ErrNotChecked) {
		t.Error("Blocky said no; that is a verdict")
	}
}

func TestACheckThatWasCutOffIsNoVerdict(t *testing.T) {
	check := validateWith(fakeValidate("validate-hangs"), 50*time.Millisecond)
	if err := check("/app/data/blocky"); !errors.Is(err, blockyconf.ErrNotChecked) {
		t.Errorf("validate past its timeout = %v, want ErrNotChecked", err)
	}

	missing := func(ctx context.Context, _ string) *exec.Cmd {
		return exec.CommandContext(ctx, filepath.Join(t.TempDir(), "spikehog"))
	}
	if err := validateWith(missing, time.Minute)("/app/data/blocky"); !errors.Is(err, blockyconf.ErrNotChecked) {
		t.Errorf("validate that cannot start = %v, want ErrNotChecked", err)
	}
}

func TestBlockyIsFoundNextToSpikehogDNSThroughASymlink(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(dir, "spikehog-dns")
	if err := os.Symlink(filepath.Join(bin, "spikehog-dns"), link); err != nil {
		t.Fatal(err)
	}

	// the link's target must exist for EvalSymlinks to follow it
	if err := os.WriteFile(filepath.Join(bin, "spikehog-dns"), nil, 0o755); err != nil {
		t.Fatal(err)
	}

	got := besideSelf(func() (string, error) { return link, nil }, "spikehog")
	if want := filepath.Join(bin, "spikehog"); evalOrSelf(got) != evalOrSelf(want) {
		t.Fatalf("besideSelf = %q, want %q", got, want)
	}
}

func TestBlockyDefaultsToTheImagePathWhenTheExecutableIsUnknown(t *testing.T) {
	got := besideSelf(func() (string, error) { return "", errors.New("no /proc") }, "spikehog")
	if got != "/app/spikehog" {
		t.Fatalf("besideSelf = %q, want /app/spikehog", got)
	}
}

// evalOrSelf resolves macOS's /var → /private/var, so temp paths compare equal.
func evalOrSelf(p string) string {
	if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(r, filepath.Base(p))
	}

	return p
}
