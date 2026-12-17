package panel

import (
	"sync"
	"time"
)

const (
	loginMaxFailures = 5
	loginLockout     = time.Minute
)

// LoginLimiter slows down password guessing: after loginMaxFailures wrong
// passwords from one address, logins from it are refused for loginLockout.
type LoginLimiter struct {
	now func() time.Time

	mu      sync.Mutex
	clients map[string]*loginState
}

type loginState struct {
	failures    int
	lockedUntil time.Time
}

// NewLoginLimiter creates a limiter with no recorded failures.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{now: time.Now, clients: map[string]*loginState{}}
}

// Locked returns how long the address must still wait, or 0.
func (l *LoginLimiter) Locked(addr string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.clients[addr]
	if !ok {
		return 0
	}

	if wait := st.lockedUntil.Sub(l.now()); wait > 0 {
		return wait
	}

	return 0
}

// Fail records a wrong password and returns how many attempts are left before
// the lockout (0 means the address is now locked).
func (l *LoginLimiter) Fail(addr string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	st, ok := l.clients[addr]
	if !ok {
		st = &loginState{}
		l.clients[addr] = st
	}

	if !st.lockedUntil.IsZero() && !l.now().Before(st.lockedUntil) {
		*st = loginState{} // the previous lockout is over: start counting again
	}

	st.failures++
	if st.failures >= loginMaxFailures {
		st.lockedUntil = l.now().Add(loginLockout)

		return 0
	}

	return loginMaxFailures - st.failures
}

// Succeed forgets the failures of an address.
func (l *LoginLimiter) Succeed(addr string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	delete(l.clients, addr)
}
