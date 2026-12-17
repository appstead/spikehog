package panel

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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

func TestLoginLimiter(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := NewLoginLimiter()
	l.now = func() time.Time { return now }

	for want := loginMaxFailures - 1; want > 0; want-- {
		if got := l.Fail("10.0.0.5"); got != want {
			t.Fatalf("attempts left %d, want %d", got, want)
		}
	}
	if l.Locked("10.0.0.5") != 0 {
		t.Fatal("must not be locked before the last failure")
	}
	if got := l.Fail("10.0.0.5"); got != 0 {
		t.Fatalf("last failure must lock, got %d left", got)
	}
	if l.Locked("10.0.0.5") != loginLockout || l.Locked("10.0.0.6") != 0 {
		t.Fatal("lockout must apply to that address only")
	}

	now = now.Add(loginLockout)
	if l.Locked("10.0.0.5") != 0 {
		t.Fatal("lockout must end")
	}
	if got := l.Fail("10.0.0.5"); got != loginMaxFailures-1 {
		t.Fatalf("counter must restart after a lockout, got %d", got)
	}
	l.Succeed("10.0.0.5")
	if got := l.Fail("10.0.0.5"); got != loginMaxFailures-1 {
		t.Fatalf("success must reset the counter, got %d", got)
	}
}
