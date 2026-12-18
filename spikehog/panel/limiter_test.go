package panel

import (
	"fmt"
	"testing"
	"time"
)

// newTestLimiter returns a limiter on a clock the test moves with the returned function.
func newTestLimiter() (*LoginLimiter, func(time.Duration)) {
	now := time.Unix(1_000_000, 0).UTC()
	l := NewLoginLimiter()
	l.now = func() time.Time { return now }

	return l, func(d time.Duration) { now = now.Add(d) }
}

// failUntilLocked records failures until the client is locked out and returns the lockout.
func failUntilLocked(t *testing.T, l *LoginLimiter, addr string) time.Duration {
	t.Helper()

	for range loginMaxFailures - 1 {
		if left, _ := l.Fail(addr); left == 0 {
			t.Fatalf("%s locked before %d failures", addr, loginMaxFailures)
		}
	}

	left, lockedFor := l.Fail(addr)
	if left != 0 || lockedFor == 0 {
		t.Fatalf("%s: failure %d must lock, got %d left", addr, loginMaxFailures, left)
	}

	return lockedFor
}

func TestLoginLimiterLocksOneClientAfterTooManyFailures(t *testing.T) {
	l, advance := newTestLimiter()

	for want := loginMaxFailures - 1; want > 0; want-- {
		if got, _ := l.Fail("10.0.0.5"); got != want {
			t.Fatalf("attempts left %d, want %d", got, want)
		}
	}
	if l.Locked("10.0.0.5") != 0 {
		t.Fatal("must not be locked before the last failure")
	}
	if left, lockedFor := l.Fail("10.0.0.5"); left != 0 || lockedFor != loginLockout {
		t.Fatalf("last failure: %d left, locked for %v; want 0, %v", left, lockedFor, loginLockout)
	}
	if l.Locked("10.0.0.5") != loginLockout || l.Locked("10.0.0.6") != 0 {
		t.Fatal("lockout must apply to that address only")
	}
	if l.Attempt("10.0.0.5") != loginLockout {
		t.Fatal("a locked client must not get a password check")
	}

	advance(loginLockout)
	if l.Locked("10.0.0.5") != 0 {
		t.Fatal("lockout must end")
	}
	if got, _ := l.Fail("10.0.0.5"); got != loginMaxFailures-1 {
		t.Fatalf("counter must restart after a lockout, got %d", got)
	}
	l.Succeed("10.0.0.5")
	if got, _ := l.Fail("10.0.0.5"); got != loginMaxFailures-1 {
		t.Fatalf("success must reset the counter, got %d", got)
	}
}

func TestLoginLimiterLockoutGrowsForARepeatOffender(t *testing.T) {
	l, advance := newTestLimiter()

	for i, want := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, time.Hour} {
		if got := failUntilLocked(t, l, "10.0.0.5"); got != want {
			t.Fatalf("lockout %d: %v, want %v", i+1, got, want)
		}
		advance(want)
	}
}

func TestLoginLimiterTreatsAnIPv6Slash64AsOneClient(t *testing.T) {
	l, _ := newTestLimiter()

	// privacy addresses rotate inside the /64
	for i := range loginMaxFailures - 1 {
		l.Fail(fmt.Sprintf("2001:db8:1:2::%x", i+1))
	}
	if left, _ := l.Fail("2001:db8:1:2:aaaa:bbbb:cccc:dddd"); left != 0 {
		t.Fatalf("addresses in one /64 must share one budget, %d attempts left", left)
	}

	if l.Locked("2001:db8:1:2::ffff") == 0 {
		t.Fatal("the whole /64 must be locked")
	}
	if l.Locked("2001:db8:1:3::1") != 0 || l.Locked("10.0.0.5") != 0 {
		t.Fatal("other clients must not be locked")
	}
}

func TestLoginLimiterCapsPasswordChecksAcrossClients(t *testing.T) {
	l, advance := newTestLimiter()

	for i := range loginGlobalMax {
		if wait := l.Attempt(fmt.Sprintf("10.0.%d.%d", i/250, i%250+1)); wait != 0 {
			t.Fatalf("check %d refused (wait %v) below the cap", i+1, wait)
		}
	}

	if wait := l.Attempt("10.9.9.9"); wait != loginGlobalWindow {
		t.Fatalf("check %d from a new address: wait %v, want %v", loginGlobalMax+1, wait, loginGlobalWindow)
	}

	advance(loginGlobalWindow)
	if wait := l.Attempt("10.9.9.9"); wait != 0 {
		t.Fatalf("checks must be allowed again once the window passed, wait %v", wait)
	}
}

func TestLoginLimiterPrunesExpiredClients(t *testing.T) {
	l, advance := newTestLimiter()

	failUntilLocked(t, l, "10.0.0.5")
	l.Fail("10.0.0.6")

	advance(loginForget)
	l.Fail("10.0.0.7") // any failure prunes

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.clients) != 1 || l.clients["10.0.0.7"] == nil {
		t.Fatalf("clients after pruning: %v, want only 10.0.0.7", l.clients)
	}
}

func TestLoginLimiterCapsTheNumberOfClients(t *testing.T) {
	l, _ := newTestLimiter()

	for i := range loginMaxClients + 10 {
		l.Fail(fmt.Sprintf("10.%d.%d.%d", i/65536, i/256%256, i%256))
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.clients) != loginMaxClients {
		t.Fatalf("%d clients kept, want at most %d", len(l.clients), loginMaxClients)
	}
}

func TestLimiterKey(t *testing.T) {
	for addr, want := range map[string]string{
		"10.0.0.5":               "10.0.0.5",
		"::ffff:10.0.0.5":        "10.0.0.5",
		"2001:db8:1:2:3:4:5:6":   "2001:db8:1:2::/64",
		"fe80::1%eth0":           "fe80::/64",
		"not an address":         "not an address",
		"2001:db8:1:2::1:ffff:1": "2001:db8:1:2::/64",
	} {
		if got := limiterKey(addr); got != want {
			t.Errorf("limiterKey(%q) = %q, want %q", addr, got, want)
		}
	}
}
