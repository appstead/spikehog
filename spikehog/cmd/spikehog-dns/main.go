// Command spikehog-dns starts Blocky (the spikehog binary next to it) with config.yml and the panel's
// settings on top, and restarts it when the panel changes them. Blocky reads its config once, and the
// image has no shell.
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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
	"github.com/0xERR0R/blocky/spikehog/dhcpd"
	"github.com/0xERR0R/blocky/spikehog/layout"
)

const (
	// Blocky picks its config from this variable (cmd/root.go).
	envBlockyConfig = "BLOCKY_CONFIG_FILE"

	pollEvery = 2 * time.Second
	quickExit = 30 * time.Second
	// long enough for a port held by a previous container to be released
	retryAfter = 5 * time.Second
	// Blocky's own graceful shutdown is shorter; past this it is killed.
	stopTimeout = 30 * time.Second
	// loading a config reads only local files; past this Blocky starts without the check's verdict
	validateTimeout = 15 * time.Second
	// bytes of `spikehog validate` output kept in the error: its last lines say why the config failed
	validateOutputTail = 512

	platformMacOS = "macos"
)

func main() {
	os.Exit(run())
}

func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Blocky's binary: /app/spikehog in the image, the one next to spikehog-dns in a native install
	blockyBin := besideSelf(os.Executable, "spikehog")

	if len(os.Args) == 2 && os.Args[1] == dhcpArg && layout.Platform != platformMacOS {
		return dhcpd.Process(log)
	}

	if len(os.Args) > 1 {
		log.Error("spikehog-dns takes no arguments; run other commands with " + blockyBin)

		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	blocky := &blockyRunner{command: blockyCommand(blockyBin), killAfter: stopTimeout, log: log}

	// uncaught, SIGUSR1 would never reach Blocky and SIGHUP would end spikehog-dns, and with it DNS
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGUSR1, syscall.SIGHUP)
	defer signal.Stop(sigs)

	go blocky.relay(ctx, sigs, log)

	sup := &blockyconf.Supervisor{
		Paths:      blockyconf.PathsFromEnv(),
		Start:      blocky.start,
		Poll:       pollEvery,
		QuickExit:  quickExit,
		Validate:   validateWith(validateCommand(blockyBin), validateTimeout),
		RetryAfter: retryAfter,
		Log:        log,
		Now:        time.Now,
	}

	stopDHCP := startDHCP(ctx, sup.Paths.DataDir, log)
	defer stopDHCP()

	if err := sup.Run(ctx); err != nil {
		log.Error("spikehog-dns: the DNS server stopped", "error", err)

		return 1
	}

	return 0
}

// startDHCP supervises spikehog-dhcp on Linux and in the image; macOS has no DHCP server of spikehog's. The
// returned func stops it and waits.
func startDHCP(ctx context.Context, dataDir string, log *slog.Logger) func() {
	if layout.Platform == platformMacOS {
		return func() {}
	}

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	command := dhcpCommand(besideSelf(os.Executable, "spikehog-dhcp"), besideSelf(os.Executable, "spikehog-dns"))
	d := &dhcpSupervisor{
		dir: dhcpconf.Dir(dataDir), command: command, log: log,
		lookEvery: dhcpLookEvery, restartMin: dhcpRestartMin, restartMax: dhcpRestartMax, healthy: dhcpHealthy,
	}

	go func() {
		defer close(done)
		d.run(ctx)
	}()

	return func() {
		cancel()
		<-done
	}
}

// validateCommand runs Blocky's own config check in a separate process, so spikehog-dns does not carry
// Blocky's config loader in memory for as long as it runs.
func validateCommand(blockyBin string) func(ctx context.Context, configPath string) *exec.Cmd {
	return func(ctx context.Context, configPath string) *exec.Cmd {
		return exec.CommandContext(ctx, blockyBin, "validate", "--config", configPath)
	}
}

// validateWith returns a check that passes when the command exits 0 for a config path (a file or a
// directory); a failure carries the end of the command's output. A command that never got to a verdict (cut
// off after timeout, killed, not started) gives blockyconf.ErrNotChecked.
func validateWith(
	command func(ctx context.Context, configPath string) *exec.Cmd, timeout time.Duration,
) func(string) error {
	return func(configPath string) error {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		out, err := command(ctx, configPath).CombinedOutput()
		if err == nil {
			return nil
		}

		tail := strings.TrimSpace(string(out))
		if len(tail) > validateOutputTail {
			tail = "…" + strings.ToValidUTF8(tail[len(tail)-validateOutputTail:], "")
		}

		if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || !exitErr.Exited() {
			err = fmt.Errorf("%w: %w", blockyconf.ErrNotChecked, err)
		}

		return fmt.Errorf("validate %s: %w: %s", configPath, err, tail)
	}
}

// besideSelf names a file in this program's directory, symlinks resolved; /app when that is unknown.
func besideSelf(executable func() (string, error), name string) string {
	exe, err := executable()
	if err != nil {
		return filepath.Join("/app", name)
	}

	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	return filepath.Join(filepath.Dir(exe), name)
}

func blockyCommand(blockyBin string) func(ctx context.Context) *exec.Cmd {
	return func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, blockyBin, "serve")
	}
}

// blockyRunner starts Blocky and remembers the running one, for the signals spikehog-dns passes on.
type blockyRunner struct {
	command func(context.Context) *exec.Cmd
	// killAfter is how long a Blocky asked to stop may take: DNS is down meanwhile.
	killAfter time.Duration
	log       *slog.Logger

	mu      sync.Mutex
	current *os.Process
}

var errNotRunning = errors.New("the DNS server is not running")

func (b *blockyRunner) start(ctx context.Context, configPath string) (blockyconf.Process, error) {
	cmd := b.command(ctx)
	p := &blockyProcess{cmd: cmd, killAfter: b.killAfter, log: b.log}
	cmd.Cancel = p.Stop
	cmd.WaitDelay = b.killAfter
	cmd.Env = append(os.Environ(), envBlockyConfig+"="+configPath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("run %s: %w", cmd.Path, err)
	}

	b.mu.Lock()
	b.current = cmd.Process
	b.mu.Unlock()

	return p, nil
}

func (b *blockyRunner) signal(sig os.Signal) error {
	b.mu.Lock()
	proc := b.current
	b.mu.Unlock()

	if proc == nil {
		return errNotRunning
	}

	return proc.Signal(sig)
}

// relay passes SIGUSR1 (print the configuration) on to Blocky. SIGHUP is ignored: Blocky has no handler
// for it, so passing it on would end Blocky, and the Go default would end spikehog-dns.
func (b *blockyRunner) relay(ctx context.Context, sigs <-chan os.Signal, log *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case sig := <-sigs:
			if sig == syscall.SIGHUP {
				log.Info("spikehog-dns: ignoring SIGHUP")

				continue
			}

			if err := b.signal(sig); err != nil {
				log.Warn("spikehog-dns: cannot pass a signal on to the DNS server", "signal", sig, "error", err)
			}
		}
	}
}

type blockyProcess struct {
	cmd       *exec.Cmd
	killAfter time.Duration
	log       *slog.Logger
	stopping  atomic.Bool
}

// Stop sends SIGTERM, and SIGKILL after killAfter: exec's own WaitDelay counts only once the context has
// ended, and a restart for new settings does not end it.
func (p *blockyProcess) Stop() error {
	if !p.stopping.Swap(true) {
		time.AfterFunc(p.killAfter, p.kill)
	}

	return p.cmd.Process.Signal(syscall.SIGTERM)
}

func (p *blockyProcess) kill() {
	switch err := p.cmd.Process.Kill(); {
	case err == nil:
		p.log.Error("spikehog-dns: the DNS server did not stop when asked; killed it", "after", p.killAfter)
	case !errors.Is(err, os.ErrProcessDone):
		p.log.Error("spikehog-dns: cannot kill the DNS server, which did not stop when asked", "error", err)
	}
}

// Wait reports a Blocky that ended because it was asked to as a clean exit: exec reports the context's
// error for exit 0 after a cancel, and a Blocky killed by the SIGTERM it was sent has not failed either.
func (p *blockyProcess) Wait() error {
	err := p.cmd.Wait()
	if err == nil || !p.stopping.Load() {
		return err
	}

	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGTERM {
			return nil
		}
	}

	return err
}
