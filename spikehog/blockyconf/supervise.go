package blockyconf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"time"
)

// Process is a running Blocky.
type Process interface {
	// Stop asks Blocky to shut down (SIGTERM); Wait then returns.
	Stop() error
	// Wait blocks until Blocky exits.
	Wait() error
}

// Supervisor runs Blocky and restarts it with the panel's settings whenever they change.
type Supervisor struct {
	Paths Paths
	// Start starts Blocky with the given config path (a file or a directory); ctx ends when Run does.
	Start func(ctx context.Context, configPath string) (Process, error)
	// Poll is how often the settings file is checked.
	Poll time.Duration
	// QuickExit: a Blocky that exits this soon after starting with the panel's settings is started again
	// with config.yml alone, so a setting Blocky cannot run with never takes DNS down.
	QuickExit time.Duration
	// Validate loads a config path the way Blocky does. Settings it fails start Blocky on config.yml
	// alone; settings it passes are tried once more, after RetryAfter, when Blocky exits quickly, since
	// then the cause is likely elsewhere (port 53 still busy at boot, an OOM kill). Nil skips both.
	Validate   func(configPath string) error
	RetryAfter time.Duration
	Log        *slog.Logger
	Now        func() time.Time
}

// ErrExited is returned when Blocky exits by itself; the container's restart policy takes over.
var ErrExited = errors.New("blocky exited")

// Run supervises Blocky until ctx ends (then stops it) or Blocky exits by itself.
func (s *Supervisor) Run(ctx context.Context) error {
	next := &restart{}

	for {
		select {
		case <-ctx.Done():
			return nil // ended while waiting to retry: Blocky is not running
		default:
		}

		a := attempt{path: s.Paths.UserConfig(), hash: next.userOnly}
		if next.userOnly == "" {
			a.path, a.hash = prepare(s.Paths, s.Log, s.Validate)
			a.retried = next.retried != "" && next.retried == a.hash
		}

		var err error
		if next, err = s.runOnce(ctx, a); next == nil {
			return err
		}
	}
}

// restart says how to start Blocky again.
type restart struct {
	// userOnly is the hash of settings Blocky just failed with: the next start uses config.yml alone.
	userOnly string
	// retried is the hash of valid settings Blocky exited quickly with once: a second quick exit rejects them.
	retried string
}

// attempt is one start of Blocky: the config path, the hash of the settings in it, and whether these
// settings already got their second chance.
type attempt struct {
	path, hash string
	retried    bool
}

// runOnce runs Blocky once; a nil restart means Run is over, with the error it returns.
func (s *Supervisor) runOnce(ctx context.Context, a attempt) (*restart, error) {
	path, hash := a.path, a.hash
	started := s.Now()

	proc, err := s.Start(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("start blocky: %w", err)
	}

	exited := make(chan error, 1)
	go func() { exited <- proc.Wait() }()

	changed := make(chan struct{})
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()

	go s.watch(watchCtx, hash, changed)

	select {
	case <-ctx.Done():
		return nil, s.stop(proc, exited)

	case <-changed:
		s.Log.Info("blockyconf.Supervisor: the panel's settings changed; restarting the DNS server")

		if err := s.stop(proc, exited); err != nil {
			s.Log.Warn("blockyconf.Supervisor: the DNS server stopped with an error", "error", err)
		}

		return &restart{}, nil

	case err := <-exited:
		if ctx.Err() != nil {
			return nil, err // systemd stops Blocky together with spikehog-dns
		}

		if path != s.Paths.UserConfig() {
			if next := s.afterCrash(ctx, a, s.Now().Sub(started), err); next != nil {
				return next, nil
			}
		}

		return nil, fmt.Errorf("%w: %w", ErrExited, err)
	}
}

// afterCrash decides what follows when Blocky, running with the panel's settings, ended by itself after
// ran: the settings again, config.yml alone, or nil to end Run and leave the restart to the system.
func (s *Supervisor) afterCrash(ctx context.Context, a attempt, ran time.Duration, exitErr error) *restart {
	quick := ran < s.QuickExit
	if quick && s.Validate != nil && !a.retried {
		return s.retryLater(ctx, a.hash, exitErr)
	}

	when := "right after starting"

	if !quick {
		// an exit with 0 is a stop from outside, not a crash
		if exitErr == nil || s.countCrash(a.hash) < maxCrashes {
			return nil
		}

		when = fmt.Sprintf("%d times within %v of running", maxCrashes, crashWindow)
	}

	s.Log.Error("blockyconf.Supervisor: the DNS server stopped "+when+" with the panel's settings; starting it "+
		"with config.yml alone", "error", exitErr)

	reason := fmt.Sprintf("the DNS server stopped %s with these settings: %v", when, exitErr)
	if err := Reject(s.Paths, a.hash, reason); err != nil {
		s.Log.Error("blockyconf.Supervisor: cannot record the rejected settings", "error", err)
	}

	return &restart{userOnly: a.hash}
}

// retryLater waits RetryAfter, or until ctx ends, then has Run start Blocky with the same settings once more.
func (s *Supervisor) retryLater(ctx context.Context, hash string, exitErr error) *restart {
	s.Log.Warn("blockyconf.Supervisor: the DNS server stopped right after starting with the panel's settings, "+
		"which Blocky's loader accepts; trying them once more", "after", s.RetryAfter, "error", exitErr)

	timer := time.NewTimer(s.RetryAfter)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}

	return &restart{retried: hash}
}

// stop asks Blocky to shut down and returns how it exited. A Blocky that has already exited cannot be
// signalled; its exit error is still the one to report.
func (s *Supervisor) stop(proc Process, exited <-chan error) error {
	err := proc.Stop()
	if err != nil && !errors.Is(err, syscall.ESRCH) && !errors.Is(err, os.ErrProcessDone) {
		return errors.Join(fmt.Errorf("stop blocky: %w", err), <-exited)
	}

	return <-exited
}

// watch closes changed once the settings file no longer has the given hash.
func (s *Supervisor) watch(ctx context.Context, hash string, changed chan<- struct{}) {
	ticker := time.NewTicker(s.Poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			settings, err := ReadSettings(s.Paths)
			if err != nil {
				continue
			}

			if Hash(settings) != hash {
				close(changed)

				return
			}
		}
	}
}
