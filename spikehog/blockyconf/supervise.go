package blockyconf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	Log       *slog.Logger
	Now       func() time.Time
}

// ErrExited is returned when Blocky exits by itself; the container's restart policy takes over.
var ErrExited = errors.New("blocky exited")

// Run supervises Blocky until ctx ends (then stops it) or Blocky exits by itself.
func (s *Supervisor) Run(ctx context.Context) error {
	next := &restart{}

	for {
		path, hash := s.Paths.UserConfig(), next.userOnly
		if next.userOnly == "" {
			path, hash = Prepare(s.Paths, s.Log)
		}

		var err error
		if next, err = s.runOnce(ctx, path, hash); next == nil {
			return err
		}
	}
}

// restart says how to start Blocky again.
type restart struct {
	// userOnly is the hash of settings Blocky just failed with: the next start uses config.yml alone.
	userOnly string
}

// runOnce runs Blocky once; a nil restart means Run is over, with the error it returns.
func (s *Supervisor) runOnce(ctx context.Context, path, hash string) (*restart, error) {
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
		if path != s.Paths.UserConfig() && s.Now().Sub(started) < s.QuickExit {
			s.Log.Error("blockyconf.Supervisor: the DNS server stopped right after starting with the panel's "+
				"settings; starting it with config.yml alone", "error", err)

			reason := fmt.Sprintf("the DNS server stopped right after starting with these settings: %v", err)
			if err := Reject(s.Paths, hash, reason); err != nil {
				s.Log.Error("blockyconf.Supervisor: cannot record the rejected settings", "error", err)
			}

			return &restart{userOnly: hash}, nil
		}

		return nil, fmt.Errorf("%w: %w", ErrExited, err)
	}
}

func (s *Supervisor) stop(proc Process, exited <-chan error) error {
	if err := proc.Stop(); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("stop blocky: %w", err)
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
