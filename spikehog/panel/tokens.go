package panel

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// TokenScope says what an access token may do.
type TokenScope string

const (
	// ScopeRead reads status, the journal, devices, rules, lists and settings.
	ScopeRead TokenScope = "read"
	// ScopeManage also changes them: pause, rules, devices, lists, settings.
	ScopeManage TokenScope = "manage"
	// ScopeSync reads the backup document a standby spikehog copies (POST /api/sync), and nothing else.
	ScopeSync TokenScope = "sync"
)

func (s TokenScope) valid() bool { return s == ScopeRead || s == ScopeManage || s == ScopeSync }

const (
	tokensFileName = "tokens.json"
	tokensFileVer  = 1
	// TokenPrefix starts every token, so secret scanners and people can tell one apart.
	TokenPrefix      = "spikehog_"
	tokenSecretBytes = 32
	tokenIDBytes     = 6
	maxTokens        = 10
	maxTokenNameLen  = 40 // runes
	// lastUsedPersistAt: last use is saved only when it moved this much, to spare SD cards.
	lastUsedPersistAt = 5 * time.Minute
)

var (
	ErrBadTokenName  = fmt.Errorf("a token name is 1 to %d characters, without control characters", maxTokenNameLen)
	ErrBadTokenScope = errors.New("scope must be read, manage or sync")
	ErrTooManyTokens = fmt.Errorf("at most %d tokens", maxTokens)
	ErrTokenNotFound = errors.New("no such token")
)

// Token is an access token as the panel shows it; the secret itself is shown once, when it is created.
type Token struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      TokenScope `json:"scope"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt time.Time  `json:"lastUsedAt,omitzero"`
}

type storedToken struct {
	Token

	// Hash is the hex SHA-256 of the secret. The secret has 256 random bits, so a fast hash is enough.
	Hash string `json:"hash"`
}

type tokensFile struct {
	Version int           `json:"version"`
	Tokens  []storedToken `json:"tokens"`
}

// Tokens stores the access tokens for AI assistants in <panel dir>/tokens.json, as hashes. The file is the
// source of truth: `spikehog-panel reset-password` deletes it from another process, so every call re-checks
// it.
type Tokens struct {
	path string
	log  *slog.Logger

	mu      sync.Mutex
	tokens  []storedToken
	modTime time.Time
}

// LoadTokens reads the tokens from dir, if there are any.
func LoadTokens(dir string, log *slog.Logger) (*Tokens, error) {
	t := &Tokens{path: filepath.Join(dir, tokensFileName), log: log}

	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.sync(); err != nil {
		return nil, err
	}

	return t, nil
}

// List is every token, oldest first.
func (t *Tokens) List() []Token {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.syncLogged()

	out := make([]Token, 0, len(t.tokens))
	for _, st := range t.tokens {
		out = append(out, st.Token)
	}

	return out
}

// Any reports whether at least one token exists.
func (t *Tokens) Any() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.syncLogged()

	return len(t.tokens) > 0
}

// Create makes a token and returns it with its secret, which is not kept.
func (t *Tokens) Create(name string, scope TokenScope, now time.Time) (Token, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxTokenNameLen || strings.ContainsFunc(name, unicode.IsControl) {
		return Token{}, "", ErrBadTokenName
	}

	if !scope.valid() {
		return Token{}, "", ErrBadTokenScope
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.sync(); err != nil {
		return Token{}, "", err
	}

	if len(t.tokens) >= maxTokens {
		return Token{}, "", ErrTooManyTokens
	}

	secret, err := randomString(tokenSecretBytes)
	if err != nil {
		return Token{}, "", err
	}

	id, err := randomHex(tokenIDBytes)
	if err != nil {
		return Token{}, "", err
	}

	secret = TokenPrefix + secret
	tok := Token{ID: id, Name: name, Scope: scope, CreatedAt: now.UTC()}

	next := append(slices.Clone(t.tokens), storedToken{Token: tok, Hash: key(secret)})
	if err := t.save(next); err != nil {
		return Token{}, "", err
	}

	return tok, secret, nil
}

// Revoke deletes a token; requests with it fail from now on.
func (t *Tokens) Revoke(id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.sync(); err != nil {
		return err
	}

	i := slices.IndexFunc(t.tokens, func(st storedToken) bool { return st.ID == id })
	if i < 0 {
		return ErrTokenNotFound
	}

	return t.save(slices.Delete(slices.Clone(t.tokens), i, i+1))
}

// Verify finds the token a secret belongs to and records its use. When tokens.json cannot be read, every
// secret fails: a token revoked on disk must not keep working.
func (t *Tokens) Verify(secret string, now time.Time) (Token, bool) {
	if !strings.HasPrefix(secret, TokenPrefix) {
		return Token{}, false
	}

	hash := []byte(key(secret))

	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.sync(); err != nil {
		t.log.Error("Tokens.Verify: tokens cannot be read; refusing every token", "error", err)

		return Token{}, false
	}

	i := -1
	for j, st := range t.tokens {
		// every token is compared, so the time taken does not tell which one is closest
		if subtle.ConstantTimeCompare(hash, []byte(st.Hash)) == 1 {
			i = j
		}
	}

	if i < 0 {
		return Token{}, false
	}

	if now.Sub(t.tokens[i].LastUsedAt) >= lastUsedPersistAt {
		next := slices.Clone(t.tokens)
		next[i].LastUsedAt = now.UTC()

		if err := t.save(next); err != nil {
			t.log.Warn("Tokens.Verify: cannot record the token's use", "token", t.tokens[i].ID, "error", err)
		}
	}

	return t.tokens[i].Token, true
}

// sync reloads the tokens when tokens.json appeared, disappeared or changed on disk. Callers hold t.mu.
func (t *Tokens) sync() error {
	info, err := os.Stat(t.path)
	if errors.Is(err, os.ErrNotExist) {
		t.tokens, t.modTime = nil, time.Time{}

		return nil
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", t.path, err)
	}
	if info.ModTime().Equal(t.modTime) {
		return nil
	}

	raw, err := os.ReadFile(t.path)
	if err != nil {
		return fmt.Errorf("read %s: %w", t.path, err)
	}

	var f tokensFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("parse %s: %w", t.path, err)
	}

	t.tokens, t.modTime = f.Tokens, info.ModTime()

	return nil
}

func (t *Tokens) syncLogged() {
	if err := t.sync(); err != nil {
		t.log.Error("Tokens.sync: showing the last known tokens", "error", err)
	}
}

// save writes tokens and makes them current. Callers hold t.mu.
func (t *Tokens) save(tokens []storedToken) error {
	raw, err := json.Marshal(tokensFile{Version: tokensFileVer, Tokens: tokens})
	if err != nil {
		return fmt.Errorf("encode tokens: %w", err)
	}

	if err := writeFileAtomic(t.path, raw, secretFileMode); err != nil {
		return err
	}

	t.tokens = tokens
	if info, err := os.Stat(t.path); err == nil {
		t.modTime = info.ModTime()
	}

	return nil
}

// revokeAllTokens deletes tokens.json; used by ResetPassword.
func revokeAllTokens(dir string) error {
	err := os.Remove(filepath.Join(dir, tokensFileName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove tokens: %w", err)
	}

	return nil
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}

	return hex.EncodeToString(b), nil
}
