package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/panel"
)

func testConfig(t *testing.T) panel.Config {
	t.Helper()

	return panel.Config{
		DataDir: t.TempDir(), ConfigDir: t.TempDir(), BlockyURL: "http://127.0.0.1:1", SessionTTL: time.Hour,
	}
}

func storedSetupCode(t *testing.T, cfg panel.Config) string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join(cfg.PanelDir(), "setup-code"))
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(string(raw))
}

func TestSetupCodeCommandPrintsTheSameCodeUntilSetup(t *testing.T) {
	cfg := testConfig(t)

	var first, second bytes.Buffer
	if err := printSetupCode(cfg, &first); err != nil {
		t.Fatal(err)
	}
	if err := printSetupCode(cfg, &second); err != nil {
		t.Fatal(err)
	}

	code := storedSetupCode(t, cfg)
	if first.String() != code+"\n" || second.String() != first.String() {
		t.Fatalf("printed %q then %q, want the stored code %q both times", first.String(), second.String(), code)
	}
}

func TestSetupCodeCommandFailsOnceAPasswordIsSet(t *testing.T) {
	cfg := testConfig(t)
	auth, err := panel.LoadAuth(cfg.PanelDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Setup("correct horse battery"); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := printSetupCode(cfg, &out); !errors.Is(err, errAlreadySetUp) || out.Len() != 0 {
		t.Fatalf("setup-code after setup: %v, printed %q; want errAlreadySetUp and nothing printed", err, out.String())
	}
}

func TestResetPasswordPrintsAFreshSetupCode(t *testing.T) {
	cfg := testConfig(t)
	var before bytes.Buffer
	if err := printSetupCode(cfg, &before); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := resetPassword(cfg, &out); err != nil {
		t.Fatal(err)
	}

	code := storedSetupCode(t, cfg)
	if code+"\n" == before.String() || !strings.Contains(out.String(), code) {
		t.Fatalf("reset printed %q with code %q (old %q); want a new code in the message", out.String(), code, before.String())
	}
}

func TestServeLogsTheSetupCodeWhileNoPasswordIsSet(t *testing.T) {
	cfg := testConfig(t)
	var logs bytes.Buffer

	_, closeDeps, err := newServer(cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	closeDeps()

	if code := storedSetupCode(t, cfg); !strings.Contains(logs.String(), "setupCode="+code) {
		t.Fatalf("log %q does not show the setup code %q", logs.String(), code)
	}
}

func TestServeCreatesNoSetupCodeOnceAPasswordIsSet(t *testing.T) {
	cfg := testConfig(t)
	auth, err := panel.LoadAuth(cfg.PanelDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Setup("correct horse battery"); err != nil {
		t.Fatal(err)
	}

	_, closeDeps, err := newServer(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	closeDeps()

	if _, err := os.Stat(filepath.Join(cfg.PanelDir(), "setup-code")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup code file after start with a password: %v", err)
	}
}
