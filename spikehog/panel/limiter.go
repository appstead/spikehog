package panel

import (
	"net/netip"
	"sync"
	"time"
)

const (
	loginMaxFailures = 5
	// a client's lockouts grow: loginLockout, then the second and third, then loginMaxLockout each time
	loginLockout       = time.Minute
	loginSecondLockout = 5 * time.Minute
	loginThirdLockout  = 15 * time.Minute
	loginMaxLockout    = time.Hour
	// loginForget is how long a client's lockout history is kept after its last failure.
	loginForget = 24 * time.Hour
	// loginMaxClients caps the map; the global cap, not this one, is what bounds guessing.
	loginMaxClients = 4096
	// loginGlobalMax password checks per loginGlobalWindow across every client: each one is a bcrypt run
	// that competes with Blocky for the CPU of a small board.
	loginGlobalMax    = 30
	loginGlobalWindow = time.Minute
	// loginPruneEvery bounds how often Fail walks the map for expired entries.
	loginPruneEvery = time.Minute
	// ipv6PrefixBits: a home client rotates privacy addresses inside its /64, so the /64 is the client.
	ipv6PrefixBits = 64
)

// LoginLimiter slows down guessing of passwords, setup codes and access tokens. After loginMaxFailures
// failures from one client (an IPv4 address or an IPv6 /64) the client is locked out, longer each time.
// Attempt also caps password checks across all clients, which rotating addresses cannot get around.
type LoginLimiter struct {
	now func() time.Time

	mu        sync.Mutex
	clients   map[string]*loginState
	lastPrune time.Time
	// checks holds the start times of recent Attempt calls, oldest first; at most loginGlobalMax.
	checks []time.Time
}

type loginState struct {
	failures int
	// lockouts counts this client's lockouts; it picks the next lockout's length.
	lockouts    int
	lockedUntil time.Time
	lastFailure time.Time
}

// NewLoginLimiter creates a limiter with no recorded failures.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{now: time.Now, clients: map[string]*loginState{}}
}

// Locked returns how long the client must still wait, or 0. It does not count as a check.
func (l *LoginLimiter) Locked(addr string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.lockedFor(limiterKey(addr), l.now())
}

// Attempt is called before a password check. It returns how long to wait when the client is locked out
// or the global cap is reached, or 0 and counts the check against the global cap.
func (l *LoginLimiter) Attempt(addr string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if wait := l.lockedFor(limiterKey(addr), now); wait > 0 {
		return wait
	}

	for len(l.checks) > 0 && !now.Before(l.checks[0].Add(loginGlobalWindow)) {
		l.checks = l.checks[1:]
	}
	if len(l.checks) >= loginGlobalMax {
		return l.checks[0].Add(loginGlobalWindow).Sub(now)
	}

	l.checks = append(l.checks, now)

	return 0
}

// Fail records a failure and returns how many attempts are left before the lockout; 0 means the client
// is now locked out, for lockedFor.
func (l *LoginLimiter) Fail(addr string) (left int, lockedFor time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.prune(now)

	key := limiterKey(addr)
	st, ok := l.clients[key]
	if !ok {
		if len(l.clients) >= loginMaxClients {
			l.evictOldest()
		}
		st = &loginState{}
		l.clients[key] = st
	}

	st.lastFailure = now
	st.failures++
	if st.failures < loginMaxFailures {
		return loginMaxFailures - st.failures, 0
	}

	lockout := lockoutAfter(st.lockouts)
	st.failures = 0
	st.lockouts++
	st.lockedUntil = now.Add(lockout)

	return 0, lockout
}

// Succeed forgets the failures of a client.
func (l *LoginLimiter) Succeed(addr string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	delete(l.clients, limiterKey(addr))
}

// lockedFor returns the client's remaining lockout. Callers hold l.mu.
func (l *LoginLimiter) lockedFor(key string, now time.Time) time.Duration {
	st, ok := l.clients[key]
	if !ok {
		return 0
	}

	return max(st.lockedUntil.Sub(now), 0)
}

// prune drops clients whose lockout is over and whose last failure is older than loginForget, at most
// once per loginPruneEvery. Callers hold l.mu.
func (l *LoginLimiter) prune(now time.Time) {
	if now.Sub(l.lastPrune) < loginPruneEvery {
		return
	}
	l.lastPrune = now

	for key, st := range l.clients {
		if !now.Before(st.lockedUntil) && now.Sub(st.lastFailure) >= loginForget {
			delete(l.clients, key)
		}
	}
}

// evictOldest makes room for a new client by forgetting the one that failed longest ago. Callers hold l.mu.
func (l *LoginLimiter) evictOldest() {
	var (
		oldestKey string
		oldest    time.Time
	)

	for key, st := range l.clients {
		if oldestKey == "" || st.lastFailure.Before(oldest) {
			oldestKey, oldest = key, st.lastFailure
		}
	}

	delete(l.clients, oldestKey)
}

// lockoutAfter is the length of a client's next lockout, given how many it already had.
func lockoutAfter(lockouts int) time.Duration {
	switch lockouts {
	case 0:
		return loginLockout
	case 1:
		return loginSecondLockout
	case 2:
		return loginThirdLockout
	default:
		return loginMaxLockout
	}
}

// limiterKey is the client an address belongs to: the address itself, or the /64 of an IPv6 address.
func limiterKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}

	ip = ip.Unmap().WithZone("")
	if ip.Is4() {
		return ip.String()
	}

	return netip.PrefixFrom(ip, ipv6PrefixBits).Masked().String()
}
