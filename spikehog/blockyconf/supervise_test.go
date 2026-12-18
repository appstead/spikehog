package blockyconf

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"
)

type fakeProcess struct {
	path string
	done chan error
	once sync.Once
}

func (p *fakeProcess) Stop() error {
	p.exit(nil)

	return nil
}

func (p *fakeProcess) Wait() error { return <-p.done }

func (p *fakeProcess) exit(err error) { p.once.Do(func() { p.done <- err }) }

// fakeBlocky records every start and hands the processes to the test.
type fakeBlocky struct {
	started chan *fakeProcess
}

func (f *fakeBlocky) start(_ context.Context, path string) (Process, error) {
	p := &fakeProcess{path: path, done: make(chan error, 1)}
	f.started <- p

	return p, nil
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

type supervised struct {
	paths  Paths
	blocky *fakeBlocky
	clock  *clock
	cancel context.CancelFunc
	result chan error
}

// supervise runs a Supervisor over fake Blockys; with adjusts it before Run starts.
func supervise(t *testing.T, with ...func(*Supervisor)) *supervised {
	t.Helper()

	s := &supervised{
		paths:  testPaths(t),
		blocky: &fakeBlocky{started: make(chan *fakeProcess, 4)},
		clock:  &clock{now: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)},
		result: make(chan error, 1),
	}

	sup := &Supervisor{
		Paths:     s.paths,
		Start:     s.blocky.start,
		Poll:      5 * time.Millisecond,
		QuickExit: 30 * time.Second,
		Log:       quietLog(),
		Now:       s.clock.Now,
	}
	for _, f := range with {
		f(sup)
	}

	ctx, cancel := context.WithCancel(t.Context())
	s.cancel = cancel

	go func() { s.result <- sup.Run(ctx) }()

	t.Cleanup(func() {
		cancel()
		// Run ends with nil once cancelled, or with ErrExited in the tests where Blocky exits by itself
		if err := <-s.result; err != nil && !errors.Is(err, ErrExited) {
			t.Errorf("Run: %v", err)
		}
	})

	return s
}

func (s *supervised) next(t *testing.T) *fakeProcess {
	t.Helper()

	select {
	case p := <-s.blocky.started:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("Blocky was not started")

		return nil
	}
}

func (s *supervised) finished(t *testing.T) error {
	t.Helper()

	select {
	case err := <-s.result:
		s.result <- err // for the cleanup

		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")

		return nil
	}
}

func TestSupervisorRestartsWhenSettingsChange(t *testing.T) {
	s := supervise(t)

	first := s.next(t)
	if first.path != s.paths.UserConfig() {
		t.Fatalf("first start with %s, want config.yml", first.path)
	}

	writeSettings(t, s.paths, Settings{BlockType: "nxDomain"})

	second := s.next(t)
	if second.path != s.paths.Merged() {
		t.Fatalf("restart with %s, want the merged directory", second.path)
	}

	select {
	case err := <-first.done:
		t.Fatalf("the first Blocky was not stopped and waited for (left %v)", err)
	default:
	}
}

func TestSupervisorStopsBlockyWhenDone(t *testing.T) {
	s := supervise(t)
	s.next(t)

	s.cancel()

	if err := s.finished(t); err != nil {
		t.Errorf("Run = %v, want nil after a clean stop", err)
	}
}

func TestSupervisorFallsBackWhenBlockyFailsWithSettings(t *testing.T) {
	s := supervise(t)
	s.next(t)

	settings := writeSettings(t, s.paths, Settings{BlockType: "nxDomain"})

	withSettings := s.next(t)
	withSettings.exit(errors.New("exit status 1"))

	alone := s.next(t)
	if alone.path != s.paths.UserConfig() {
		t.Fatalf("after the failure Blocky started with %s, want config.yml alone", alone.path)
	}

	m, _, err := ReadMarker(s.paths)
	if err != nil || !m.Rejected || m.Hash != Hash(settings) {
		t.Errorf("marker = %+v (%v), want these settings rejected", m, err)
	}

	// the same settings do not restart it again; new ones do
	select {
	case p := <-s.blocky.started:
		t.Fatalf("restarted again with %s", p.path)
	case <-time.After(50 * time.Millisecond):
	}

	writeSettings(t, s.paths, Settings{BlockType: "zeroIp"})

	if p := s.next(t); p.path != s.paths.Merged() {
		t.Errorf("new settings started with %s, want the merged directory", p.path)
	}
}

func TestSupervisorReturnsWhenBlockyExitsByItself(t *testing.T) {
	s := supervise(t)
	p := s.next(t)

	s.clock.add(time.Minute)
	p.exit(errors.New("exit status 2"))

	if err := s.finished(t); !errors.Is(err, ErrExited) {
		t.Errorf("Run = %v, want ErrExited", err)
	}
}

func TestSupervisorLateFailureWithSettingsIsNotAFallback(t *testing.T) {
	s := supervise(t)
	s.next(t)
	writeSettings(t, s.paths, Settings{BlockType: "nxDomain"})

	p := s.next(t)
	if p.path != s.paths.Merged() {
		t.Fatalf("restart with %s, want the merged directory", p.path)
	}

	s.clock.add(time.Hour)
	p.exit(errors.New("exit status 1"))

	if err := s.finished(t); !errors.Is(err, ErrExited) {
		t.Errorf("Run = %v, want ErrExited", err)
	}
}

func (s *supervised) noMoreStarts(t *testing.T) {
	t.Helper()

	select {
	case p := <-s.blocky.started:
		t.Fatalf("started again with %s", p.path)
	case <-time.After(50 * time.Millisecond):
	}
}

func validating(validate func(string) error) func(*Supervisor) {
	return func(sup *Supervisor) {
		sup.Validate = validate
		sup.RetryAfter = time.Millisecond
	}
}

func TestSupervisorRetriesValidSettingsOnceAfterAQuickExit(t *testing.T) {
	s := supervise(t, validating(func(string) error { return nil }))
	s.next(t)
	settings := writeSettings(t, s.paths, Settings{BlockType: "nxDomain"})

	first := s.next(t)
	first.exit(errors.New("listen udp :53: address already in use"))

	again := s.next(t)
	if again.path != s.paths.Merged() {
		t.Fatalf("after a quick exit with valid settings Blocky started with %s, want them again", again.path)
	}
	if m, _, err := ReadMarker(s.paths); err != nil || m.Rejected {
		t.Fatalf("marker = %+v (%v), want valid settings not rejected after one quick exit", m, err)
	}

	again.exit(errors.New("listen udp :53: address already in use"))

	alone := s.next(t)
	if alone.path != s.paths.UserConfig() {
		t.Fatalf("after the second quick exit Blocky started with %s, want config.yml alone", alone.path)
	}
	if m, _, err := ReadMarker(s.paths); err != nil || !m.Rejected || m.Hash != Hash(settings) {
		t.Errorf("marker = %+v (%v), want the settings rejected after the retry failed too", m, err)
	}
}

func TestSupervisorNeverStartsBlockyWithSettingsItsLoaderRejects(t *testing.T) {
	s := supervise(t, validating(func(string) error { return errors.New("unknown blockType") }))
	s.next(t)
	settings := writeSettings(t, s.paths, Settings{BlockType: "nxDomain"})

	if p := s.next(t); p.path != s.paths.UserConfig() {
		t.Fatalf("Blocky started with %s, want config.yml alone", p.path)
	}

	m, _, err := ReadMarker(s.paths)
	if err != nil || !m.Rejected || m.Hash != Hash(settings) || m.Error == "" {
		t.Errorf("marker = %+v (%v), want these settings rejected with a reason", m, err)
	}

	s.noMoreStarts(t)
}

// goneProcess is a Blocky that exited before it was asked to stop.
type goneProcess struct{ exitErr error }

func (p goneProcess) Stop() error { return os.ErrProcessDone }
func (p goneProcess) Wait() error { return p.exitErr }

func TestStopReportsTheExitOfABlockyThatHadAlreadyExited(t *testing.T) {
	exitErr := errors.New("exit status 1")
	p := goneProcess{exitErr: exitErr}

	exited := make(chan error, 1)
	exited <- p.Wait()

	if err := (&Supervisor{}).stop(p, exited); !errors.Is(err, exitErr) {
		t.Errorf("stop = %v, want Blocky's exit error", err)
	}
}

// warnings is a log handler that passes on each warning, so a test can wait for one.
type warnings chan string

func (w warnings) Enabled(context.Context, slog.Level) bool { return true }
func (w warnings) WithAttrs([]slog.Attr) slog.Handler       { return w }
func (w warnings) WithGroup(string) slog.Handler            { return w }
func (w warnings) Handle(_ context.Context, r slog.Record) error {
	if r.Level == slog.LevelWarn {
		w <- r.Message
	}

	return nil
}

func TestSupervisorStoppedDuringTheRetryWaitDoesNotStartBlockyAgain(t *testing.T) {
	warned := make(warnings, 1)
	s := supervise(t, func(sup *Supervisor) {
		sup.Validate = func(string) error { return nil }
		sup.RetryAfter = time.Hour
		sup.Log = slog.New(warned)
	})
	s.next(t)
	writeSettings(t, s.paths, Settings{BlockType: "nxDomain"})
	s.next(t).exit(errors.New("signal: killed"))

	select {
	case <-warned: // the supervisor is waiting to retry
	case <-time.After(5 * time.Second):
		t.Fatal("no retry after a quick exit with valid settings")
	}

	s.cancel()

	if err := s.finished(t); err != nil {
		t.Errorf("Run = %v, want nil for a stop during the wait", err)
	}
	s.noMoreStarts(t)
}
