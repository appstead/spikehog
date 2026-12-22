package main

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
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

	_, closeDeps, err := newServer(cfg, nil, slog.New(slog.NewTextHandler(&logs, nil)))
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

	_, closeDeps, err := newServer(cfg, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	closeDeps()

	if _, err := os.Stat(filepath.Join(cfg.PanelDir(), "setup-code")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup code file after start with a password: %v", err)
	}
}

func TestCAFingerprintCommandPrintsWhatThePanelServes(t *testing.T) {
	cfg := testConfig(t)
	cfg.TLSListen = "127.0.0.1:0"

	var out bytes.Buffer
	if err := printCAFingerprint(cfg, &out); err == nil {
		t.Fatal("a fingerprint before the panel made its CA")
	}

	certs := loadTLS(cfg, slog.New(slog.DiscardHandler))
	if certs == nil {
		t.Fatal("no certificate")
	}

	if err := printCAFingerprint(cfg, &out); err != nil || out.String() != certs.Fingerprint()+"\n" {
		t.Fatalf("printed %q (%v), want %q", out.String(), err, certs.Fingerprint())
	}
}

func TestHTTPSOffMakesNoCertificate(t *testing.T) {
	cfg := testConfig(t)
	cfg.TLSListen = panel.TLSOff

	if certs := loadTLS(cfg, slog.New(slog.DiscardHandler)); certs != nil {
		t.Fatal("HTTPS is off, yet a certificate was made")
	}
	if _, err := os.Stat(filepath.Join(cfg.PanelDir(), "tls")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("tls directory: %v", err)
	}
}

func TestAnHTTPSPortInUseLeavesPlainHTTPAlone(t *testing.T) {
	cfg := testConfig(t)
	cfg.TLSListen = "127.0.0.1:0"
	certs := loadTLS(cfg, slog.New(slog.DiscardHandler))

	busy, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()

	cfg.TLSListen = busy.Addr().String()
	if srv := serveTLS(t.Context(), cfg, certs, http.NotFoundHandler(), slog.New(slog.DiscardHandler)); srv != nil {
		t.Fatal("HTTPS started on a port in use")
	}
	if certs.Serving() {
		t.Fatal("plain HTTP would redirect to a port that is not the panel's")
	}

	cfg.TLSListen = "127.0.0.1:0"
	srv := serveTLS(t.Context(), cfg, certs, http.NotFoundHandler(), slog.New(slog.DiscardHandler))
	if srv == nil || !certs.Serving() {
		t.Fatal("HTTPS did not start on a free port")
	}

	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAllowHTTPCommandSaysHowToGetBackIn(t *testing.T) {
	cfg := testConfig(t)

	var out bytes.Buffer
	if err := allowHTTP(cfg, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "HTTPS only is off") {
		t.Errorf("printed %q", out.String())
	}
}

func TestVerifyReleaseNeedsBothNamesAndTheSums(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "SHA256SUMS")

	for _, args := range [][]string{nil, {missing}, {missing, missing + ".sig"}} {
		if err := verifyRelease(args, io.Discard); err == nil {
			t.Errorf("verify-release %v succeeded", args)
		}
	}
}
