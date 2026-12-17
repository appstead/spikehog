package panel

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"time"
)

// tokenBytes is the session token length: 256 bits from crypto/rand.
const tokenBytes = 32

// Sessions keeps logins in memory, keyed by the SHA-256 of the cookie value, so a
// memory dump does not reveal usable tokens. A panel restart logs everyone out.
// Each session remembers the password version it was opened with (Auth.Version).
type Sessions struct {
	ttl time.Duration
	now func() time.Time

	mu       sync.Mutex
	sessions map[string]session
}

type session struct {
	expires         time.Time
	passwordVersion uint64
}

// NewSessions creates an empty session store.
func NewSessions(ttl time.Duration) *Sessions {
	return &Sessions{ttl: ttl, now: time.Now, sessions: map[string]session{}}
}

// Create starts a session for the given password version and returns the token for the cookie.
func (s *Sessions) Create(passwordVersion uint64) (string, error) {
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	token := base64.RawURLEncoding.EncodeToString(buf)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.gc()
	s.sessions[key(token)] = session{expires: s.now().Add(s.ttl), passwordVersion: passwordVersion}

	return token, nil
}

// Valid reports whether the token belongs to a live session opened with the current password.
func (s *Sessions) Valid(token string, passwordVersion uint64) bool {
	if token == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[key(token)]

	return ok && sess.passwordVersion == passwordVersion && s.now().Before(sess.expires)
}

// Delete ends one session.
func (s *Sessions) Delete(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.sessions, key(token))
}

// DeleteAll ends every session (after a password change).
func (s *Sessions) DeleteAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sessions = map[string]session{}
}

func (s *Sessions) gc() {
	now := s.now()
	for k, sess := range s.sessions {
		if !now.Before(sess.expires) {
			delete(s.sessions, k)
		}
	}
}

func key(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}
