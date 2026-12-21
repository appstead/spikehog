package panel

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// The password file may leak with a backup of the disk: only a slow hash keeps it from being guessed.
func TestTheStoredPasswordIsHashedAtFullCost(t *testing.T) {
	a, err := LoadAuth(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Setup("correct horse battery"); err != nil {
		t.Fatal(err)
	}

	if cost, err := bcrypt.Cost(a.hash); err != nil || cost < 12 {
		t.Fatalf("bcrypt cost %d (%v), want at least 12", cost, err)
	}
}

func TestAuthSetupVerifyPersist(t *testing.T) {
	dir := t.TempDir()

	a, err := LoadAuth(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.IsSetUp() {
		t.Fatal("fresh store must not be set up")
	}
	if a.Verify("") {
		t.Fatal("empty store must reject every password")
	}

	if err := a.Setup("short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("short password: got %v", err)
	}
	if err := a.Setup("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := a.Setup("another password!"); !errors.Is(err, ErrAlreadySetUp) {
		t.Fatalf("second setup: got %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, authFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("auth file mode %v, want 0600", info.Mode().Perm())
	}

	b, err := LoadAuth(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !b.Verify("correct horse battery") || b.Verify("wrong password!!") {
		t.Fatal("reloaded store does not verify correctly")
	}

	if err := b.Change("wrong password!!", "new password 123"); !errors.Is(err, errWrongPassword) {
		t.Fatalf("change with wrong current: got %v", err)
	}
	if err := b.Change("correct horse battery", "new password 123"); err != nil {
		t.Fatal(err)
	}
	if !b.Verify("new password 123") || b.Verify("correct horse battery") {
		t.Fatal("password was not changed")
	}

	if err := ResetPassword(dir); err != nil {
		t.Fatal(err)
	}
	c, _ := LoadAuth(dir)
	if c.IsSetUp() {
		t.Fatal("reset must remove the password")
	}
	if err := ResetPassword(dir); err != nil {
		t.Fatalf("second reset must be a no-op: %v", err)
	}
}

func TestSessions(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	s := NewSessions(time.Hour)
	s.now = func() time.Time { return now }

	tok, err := s.Create(1)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Valid(tok, 1) || s.Valid("", 1) || s.Valid(tok+"x", 1) {
		t.Fatal("token validation is wrong")
	}
	if s.Valid(tok, 2) {
		t.Fatal("a session must end when the password changes")
	}

	now = now.Add(time.Hour)
	if s.Valid(tok, 1) {
		t.Fatal("token must expire")
	}

	tok2, _ := s.Create(1)
	s.DeleteAll()
	if s.Valid(tok2, 1) {
		t.Fatal("DeleteAll must end every session")
	}
}

func TestAtMostTwoBcryptChecksRunAtOnce(t *testing.T) {
	a, err := LoadAuth(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Setup("correct horse battery"); err != nil {
		t.Fatal(err)
	}

	var (
		mu            sync.Mutex
		running, peak int
		entered       = make(chan struct{}, 16)
		release       = make(chan struct{})
		callers       = 6
		wg            sync.WaitGroup
	)
	a.compare = func(_, _ []byte) error {
		mu.Lock()
		running++
		peak = max(peak, running)
		mu.Unlock()

		entered <- struct{}{}
		<-release

		mu.Lock()
		running--
		mu.Unlock()

		return nil
	}

	for range callers {
		wg.Go(func() { a.Verify("correct horse battery") })
	}

	for range maxConcurrentBcrypt {
		<-entered
	}
	// a third check would enter now if nothing held it back; the wait only bounds how long we look
	select {
	case <-entered:
		t.Fatal("a third bcrypt check started while two were running")
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	wg.Wait()

	if peak != maxConcurrentBcrypt {
		t.Fatalf("peak concurrent bcrypt checks %d, want %d", peak, maxConcurrentBcrypt)
	}
	if len(entered) != callers-maxConcurrentBcrypt {
		t.Fatalf("%d queued checks ran, want %d", len(entered), callers-maxConcurrentBcrypt)
	}
}

func TestWriteFileAtomicReplacesTheFileWhole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "rules.json")

	if err := writeFileAtomic(path, []byte(`{"v":1}`), secretFileMode); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte(`{"v":2}`), secretFileMode); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != `{"v":2}` {
		t.Fatalf("content %q, %v; want the second write", raw, err)
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != secretFileMode {
		t.Fatalf("mode %v, %v; want %v", info.Mode().Perm(), err, os.FileMode(secretFileMode))
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory holds %v, %v; want only the file, no temp files", entries, err)
	}
}
