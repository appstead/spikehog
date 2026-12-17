package blockyconf

import (
	"context"
	"errors"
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

func supervise(t *testing.T) *supervised {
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
