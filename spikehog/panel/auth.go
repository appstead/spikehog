package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	authFileName      = "auth.json"
	bcryptCost        = 12
	MinPasswordLength = 10
	maxPasswordLength = 72 // bcrypt only uses the first 72 bytes

	secretFileMode = 0o600
	secretDirMode  = 0o700
)

var (
	// ErrAlreadySetUp is returned when a password is set a second time through setup.
	ErrAlreadySetUp = errors.New("password is already set")
	// ErrNotSetUp is returned when a login is attempted before setup.
	ErrNotSetUp = errors.New("password is not set yet")
	// ErrWeakPassword is returned for passwords that are too short or too long.
	ErrWeakPassword = fmt.Errorf("password must be %d to %d characters", MinPasswordLength, maxPasswordLength)
)

type authFile struct {
	PasswordHash string    `json:"passwordHash"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// Auth stores the single panel password as a bcrypt hash in <panel dir>/auth.json. The file is the source
// of truth: `spikehog-panel reset-password` deletes it from another process, so every call re-checks it.
type Auth struct {
	path string

	mu      sync.Mutex
	hash    []byte
	modTime time.Time
	// version changes whenever the stored password changes; sessions from an older version are invalid.
	version uint64
}

// LoadAuth reads the password hash from dir, if there is one.
func LoadAuth(dir string) (*Auth, error) {
	a := &Auth{path: filepath.Join(dir, authFileName)}

	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.sync(); err != nil {
		return nil, err
	}

	return a, nil
}

// IsSetUp reports whether a password has been set.
func (a *Auth) IsSetUp() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.syncLogged()

	return len(a.hash) > 0
}

// Version identifies the current password; it changes on setup, change and reset.
func (a *Auth) Version() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.syncLogged()

	return a.version
}

// Setup sets the first password. It fails once a password exists.
func (a *Auth) Setup(password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.syncLogged()

	if len(a.hash) > 0 {
		return ErrAlreadySetUp
	}

	return a.store(password)
}

// Change replaces the password after checking the current one.
func (a *Auth) Change(current, next string) error {
	if !a.Verify(current) {
		return errWrongPassword
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	return a.store(next)
}

// Verify checks a password against the stored hash.
func (a *Auth) Verify(password string) bool {
	a.mu.Lock()
	a.syncLogged()
	hash := a.hash
	a.mu.Unlock()

	if len(hash) == 0 {
		return false
	}

	return bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
}

// sync reloads the hash when auth.json appeared, disappeared or changed on disk. Callers hold a.mu.
func (a *Auth) sync() error {
	info, err := os.Stat(a.path)
	if errors.Is(err, os.ErrNotExist) {
		if len(a.hash) > 0 {
			a.hash, a.modTime = nil, time.Time{}
			a.version++
		}

		return nil
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", a.path, err)
	}
	if info.ModTime().Equal(a.modTime) && len(a.hash) > 0 {
		return nil
	}

	raw, err := os.ReadFile(a.path)
	if err != nil {
		return fmt.Errorf("read %s: %w", a.path, err)
	}

	var f authFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("parse %s: %w", a.path, err)
	}

	if f.PasswordHash != string(a.hash) {
		a.version++
	}
	a.hash, a.modTime = []byte(f.PasswordHash), info.ModTime()

	return nil
}

// syncLogged keeps the last known password when the file cannot be read (a transient I/O error must not
// open the panel to a new setup).
func (a *Auth) syncLogged() {
	if err := a.sync(); err != nil {
		slog.Error("Auth.sync: keeping the last known password", "error", err)
	}
}

var errWrongPassword = errors.New("wrong password")

// store hashes the password and writes it atomically. Callers hold a.mu.
func (a *Auth) store(password string) error {
	if n := utf8.RuneCountInString(password); n < MinPasswordLength || len(password) > maxPasswordLength {
		return ErrWeakPassword
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	raw, err := json.Marshal(authFile{PasswordHash: string(hash), UpdatedAt: time.Now().UTC()})
	if err != nil {
		return fmt.Errorf("encode auth file: %w", err)
	}

	if err := writeFileAtomic(a.path, raw, secretFileMode); err != nil {
		return err
	}

	a.hash = hash
	a.version++
	if info, err := os.Stat(a.path); err == nil {
		a.modTime = info.ModTime()
	}

	return nil
}

// ResetPassword deletes the stored password so the panel asks for a new one, and revokes every access
// token: whoever lost the password may have lost a token with it. It is used by the `reset-password`
// command, run on the server itself.
func ResetPassword(dir string) error {
	err := os.Remove(filepath.Join(dir, authFileName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove password: %w", err)
	}

	return revokeAllTokens(dir)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), secretDirMode); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()

		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()

		return fmt.Errorf("chmod %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}

	return nil
}
