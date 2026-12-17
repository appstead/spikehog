package panel

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func loadTokens(t *testing.T, dir string) *Tokens {
	t.Helper()

	tokens, err := LoadTokens(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	return tokens
}

func createToken(t *testing.T, tokens *Tokens, name string, scope TokenScope) (Token, string) {
	t.Helper()

	tok, secret, err := tokens.Create(name, scope, time.Now())
	if err != nil {
		t.Fatalf("Create(%q, %q): %v", name, scope, err)
	}

	return tok, secret
}

func TestTokenVerifiesAndKeepsOnlyItsHash(t *testing.T) {
	dir := t.TempDir()
	tokens := loadTokens(t, dir)

	tok, secret := createToken(t, tokens, "Claude Code", ScopeRead)

	if !strings.HasPrefix(secret, TokenPrefix) || len(secret) < len(TokenPrefix)+40 {
		t.Errorf("secret %q: want the prefix and 256 random bits", secret)
	}

	got, ok := tokens.Verify(secret, time.Now())
	if !ok || got.ID != tok.ID || got.Scope != ScopeRead || got.Name != "Claude Code" {
		t.Errorf("Verify = %+v, %v; want the created token", got, ok)
	}

	raw, err := os.ReadFile(filepath.Join(dir, tokensFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), strings.TrimPrefix(secret, TokenPrefix)) {
		t.Error("tokens.json holds the secret; want only its hash")
	}

	info, err := os.Stat(filepath.Join(dir, tokensFileName))
	if err != nil || info.Mode().Perm() != secretFileMode {
		t.Errorf("tokens.json mode = %v (%v), want %v", info.Mode().Perm(), err, os.FileMode(secretFileMode))
	}
}

func TestTokenVerifyRefusesWrongSecrets(t *testing.T) {
	tokens := loadTokens(t, t.TempDir())
	_, secret := createToken(t, tokens, "a", ScopeManage)

	for _, wrong := range []string{"", TokenPrefix, secret + "x", strings.TrimPrefix(secret, TokenPrefix), key(secret)} {
		if _, ok := tokens.Verify(wrong, time.Now()); ok {
			t.Errorf("Verify(%q) passed", wrong)
		}
	}
}

func TestRevokedTokenStopsWorking(t *testing.T) {
	tokens := loadTokens(t, t.TempDir())
	keep, keepSecret := createToken(t, tokens, "keep", ScopeRead)
	drop, dropSecret := createToken(t, tokens, "drop", ScopeRead)

	if err := tokens.Revoke(drop.ID); err != nil {
		t.Fatal(err)
	}

	if _, ok := tokens.Verify(dropSecret, time.Now()); ok {
		t.Error("a revoked token still verifies")
	}
	if got, ok := tokens.Verify(keepSecret, time.Now()); !ok || got.ID != keep.ID {
		t.Error("revoking one token broke another")
	}

	if err := tokens.Revoke(drop.ID); !errors.Is(err, ErrTokenNotFound) {
		t.Errorf("revoking twice = %v, want ErrTokenNotFound", err)
	}
}

func TestResetPasswordRevokesEveryToken(t *testing.T) {
	dir := t.TempDir()
	tokens := loadTokens(t, dir)
	_, secret := createToken(t, tokens, "a", ScopeManage)

	// reset-password runs in another process; this store learns it from the disk
	if err := ResetPassword(dir); err != nil {
		t.Fatal(err)
	}

	if _, ok := tokens.Verify(secret, time.Now()); ok {
		t.Error("a token verifies after reset-password")
	}
	if tokens.Any() || len(tokens.List()) != 0 {
		t.Error("tokens are listed after reset-password")
	}
}

func TestTokensSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	tok, secret := createToken(t, loadTokens(t, dir), "a", ScopeRead)

	got, ok := loadTokens(t, dir).Verify(secret, time.Now())
	if !ok || got.ID != tok.ID {
		t.Error("a token does not verify after the panel restarts")
	}
}

func TestTokenCreateValidates(t *testing.T) {
	tokens := loadTokens(t, t.TempDir())

	cases := []struct {
		name  string
		scope TokenScope
		want  error
	}{
		{"", ScopeRead, ErrBadTokenName},
		{"   ", ScopeRead, ErrBadTokenName},
		{strings.Repeat("я", maxTokenNameLen+1), ScopeRead, ErrBadTokenName},
		{"tab\there", ScopeRead, ErrBadTokenName},
		{"ok", "admin", ErrBadTokenScope},
		{"ok", "", ErrBadTokenScope},
	}
	for _, c := range cases {
		if _, _, err := tokens.Create(c.name, c.scope, time.Now()); !errors.Is(err, c.want) {
			t.Errorf("Create(%q, %q) = %v, want %v", c.name, c.scope, err, c.want)
		}
	}

	if tokens.Any() {
		t.Error("an invalid token was stored")
	}

	if tok, _ := createToken(t, tokens, "  Laptop  ", ScopeRead); tok.Name != "Laptop" {
		t.Errorf("name = %q, want it trimmed", tok.Name)
	}
}

func TestTokensAreLimited(t *testing.T) {
	tokens := loadTokens(t, t.TempDir())
	for range maxTokens {
		createToken(t, tokens, "t", ScopeRead)
	}

	if _, _, err := tokens.Create("one more", ScopeRead, time.Now()); !errors.Is(err, ErrTooManyTokens) {
		t.Errorf("token %d = %v, want ErrTooManyTokens", maxTokens+1, err)
	}
}

func TestTokenLastUseIsSavedSparingly(t *testing.T) {
	dir := t.TempDir()
	tokens := loadTokens(t, dir)
	_, secret := createToken(t, tokens, "a", ScopeRead)

	first := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tokens.Verify(secret, first)
	tokens.Verify(secret, first.Add(time.Minute))

	if got := loadTokens(t, dir).List()[0].LastUsedAt; !got.Equal(first) {
		t.Errorf("last use after two uses a minute apart = %v, want %v", got, first)
	}

	later := first.Add(lastUsedPersistAt)
	tokens.Verify(secret, later)

	if got := loadTokens(t, dir).List()[0].LastUsedAt; !got.Equal(later) {
		t.Errorf("last use = %v, want %v", got, later)
	}
}

func TestUnreadableTokensRefuseEverySecret(t *testing.T) {
	dir := t.TempDir()
	tokens := loadTokens(t, dir)
	_, secret := createToken(t, tokens, "a", ScopeRead)

	time.Sleep(10 * time.Millisecond) // a new modification time, so the store reads the file again
	if err := os.WriteFile(filepath.Join(dir, tokensFileName), []byte("{broken"), secretFileMode); err != nil {
		t.Fatal(err)
	}

	if _, ok := tokens.Verify(secret, time.Now()); ok {
		t.Error("a token verifies while tokens.json cannot be read")
	}
}

func TestTokenEndpointsNeedSession(t *testing.T) {
	h := newHarness(t)

	for _, req := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/tokens", ""},
		{http.MethodPost, "/api/tokens", `{"name":"a","scope":"read"}`},
		{http.MethodDelete, "/api/tokens", `{"id":"x"}`},
	} {
		res, _ := h.do(req.method, req.path, req.body)
		expectStatus(t, res, http.StatusUnauthorized)
	}
}

func TestTokenEndpoints(t *testing.T) {
	h := loggedIn(t)

	res, body := h.do(http.MethodPost, "/api/tokens", `{"name":"Claude Code","scope":"manage"}`)
	expectStatus(t, res, http.StatusCreated)

	secret, _ := body["secret"].(string)
	tok, _ := body["token"].(map[string]any)
	if !strings.HasPrefix(secret, TokenPrefix) || tok["name"] != "Claude Code" || tok["scope"] != "manage" {
		t.Fatalf("POST /api/tokens = %s", res.raw)
	}

	res, _ = h.do(http.MethodGet, "/api/tokens", "")
	expectStatus(t, res, http.StatusOK)
	if strings.Contains(string(res.raw), strings.TrimPrefix(secret, TokenPrefix)) || strings.Contains(string(res.raw), "hash") {
		t.Errorf("GET /api/tokens shows the secret or its hash: %s", res.raw)
	}
	if !strings.Contains(string(res.raw), `"name":"Claude Code"`) {
		t.Errorf("GET /api/tokens = %s, want the token", res.raw)
	}

	res, _ = h.do(http.MethodDelete, "/api/tokens", `{"id":"`+tok["id"].(string)+`"}`)
	expectStatus(t, res, http.StatusOK)
	if !strings.Contains(string(res.raw), `"tokens":[]`) {
		t.Errorf("DELETE /api/tokens = %s, want no tokens left", res.raw)
	}

	res, body = h.do(http.MethodDelete, "/api/tokens", `{"id":"`+tok["id"].(string)+`"}`)
	expectStatus(t, res, http.StatusNotFound)
	if body["error"] != "token_not_found" {
		t.Errorf("revoking twice: error = %v", body["error"])
	}
}

func TestTokenEndpointRejectsBadTokens(t *testing.T) {
	h := loggedIn(t)

	for _, c := range []struct{ body, code string }{
		{`{"name":"","scope":"read"}`, "bad_name"},
		{`{"name":"a","scope":"root"}`, "bad_scope"},
	} {
		res, body := h.do(http.MethodPost, "/api/tokens", c.body)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != c.code {
			t.Errorf("POST %s: error = %v, want %s", c.body, body["error"], c.code)
		}
	}
}
