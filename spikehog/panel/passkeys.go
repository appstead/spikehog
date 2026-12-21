package panel

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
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

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	passkeysFileName = "passkeys.json"
	// maxPasskeys bounds the file and the allow list sent to a browser.
	maxPasskeys       = 20
	maxPasskeyNameLen = 60
	// userHandleBytes: WebAuthn's maximum, as the library recommends for a random handle.
	userHandleBytes = 64
	// passkeyUser is the account name a passkey manager shows; the panel has a single account.
	passkeyUser = "spikehog"
)

var (
	// ErrBadPasskeyName is returned for an empty, too long or control-character name.
	ErrBadPasskeyName = errors.New("passkey name must be 1 to 60 characters")
	// ErrTooManyPasskeys is returned when maxPasskeys exist already.
	ErrTooManyPasskeys = fmt.Errorf("at most %d passkeys", maxPasskeys)
	// ErrPasskeyNotFound is returned for an id no passkey has.
	ErrPasskeyNotFound = errors.New("no such passkey")
)

// Passkey is what the panel shows of a passkey; the key itself stays in the file.
type Passkey struct {
	// ID is the credential id, base64url.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host is the name the panel was opened by when the passkey was made: a passkey works only there.
	Host       string     `json:"host"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

type storedPasskey struct {
	Passkey

	Credential webauthn.Credential `json:"credential"`
}

type passkeysFile struct {
	// UserHandle is the panel account's WebAuthn id: random, so it says nothing about the machine.
	UserHandle []byte          `json:"userHandle"`
	Passkeys   []storedPasskey `json:"passkeys"`
}

// Passkeys stores the panel's passkeys in <panel dir>/passkeys.json. The file is the source of truth:
// `spikehog-panel reset-password` deletes it from another process, so every call re-checks it.
type Passkeys struct {
	path string
	log  *slog.Logger

	mu      sync.Mutex
	file    passkeysFile
	modTime time.Time
}

// LoadPasskeys reads the passkeys from dir, if there are any.
func LoadPasskeys(dir string, log *slog.Logger) (*Passkeys, error) {
	p := &Passkeys{path: filepath.Join(dir, passkeysFileName), log: log}

	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.sync(); err != nil {
		return nil, err
	}

	return p, nil
}

// List is every passkey, oldest first.
func (p *Passkeys) List() []Passkey {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.syncLogged()

	out := make([]Passkey, 0, len(p.file.Passkeys))
	for _, sp := range p.file.Passkeys {
		out = append(out, sp.Passkey)
	}

	return out
}

// user is the panel account as WebAuthn sees it on host: only the passkeys made there, since a browser
// offers a passkey only to the name it was made for. Callers hold p.mu.
func (p *Passkeys) user(host string) passkeyAccount {
	acc := passkeyAccount{handle: p.file.UserHandle}
	for _, sp := range p.file.Passkeys {
		if sp.Host == host {
			acc.credentials = append(acc.credentials, sp.Credential)
		}
	}

	return acc
}

// account is the panel account on host.
func (p *Passkeys) account(host string) passkeyAccount {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.syncLogged()

	return p.user(host)
}

// accountToRegister is the panel account on host, with the user handle made on the first registration.
func (p *Passkeys) accountToRegister(host string) (passkeyAccount, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.sync(); err != nil {
		return passkeyAccount{}, err
	}

	if len(p.file.UserHandle) == 0 {
		handle := make([]byte, userHandleBytes)
		if _, err := rand.Read(handle); err != nil {
			return passkeyAccount{}, fmt.Errorf("random: %w", err)
		}

		if err := p.save(passkeysFile{UserHandle: handle, Passkeys: p.file.Passkeys}); err != nil {
			return passkeyAccount{}, err
		}
	}

	return p.user(host), nil
}

// passkeyName is name trimmed, or ErrBadPasskeyName.
func passkeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyNameLen || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrBadPasskeyName
	}

	return name, nil
}

// Add keeps a passkey made on host.
func (p *Passkeys) Add(host, name string, cred *webauthn.Credential, now time.Time) (Passkey, error) {
	name, err := passkeyName(name)
	if err != nil {
		return Passkey{}, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.sync(); err != nil {
		return Passkey{}, err
	}
	if len(p.file.Passkeys) >= maxPasskeys {
		return Passkey{}, ErrTooManyPasskeys
	}

	pk := Passkey{
		ID: base64.RawURLEncoding.EncodeToString(cred.ID), Name: name, Host: host, CreatedAt: now.UTC(),
	}
	next := append(slices.Clone(p.file.Passkeys), storedPasskey{Passkey: pk, Credential: *cred})

	return pk, p.save(passkeysFile{UserHandle: p.file.UserHandle, Passkeys: next})
}

// Used records a login with cred: its signature counter, so a cloned key shows up, and the time.
func (p *Passkeys) Used(cred *webauthn.Credential, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.sync(); err != nil {
		return err
	}

	next := slices.Clone(p.file.Passkeys)
	i := slices.IndexFunc(next, func(sp storedPasskey) bool { return bytes.Equal(sp.Credential.ID, cred.ID) })
	if i < 0 {
		return ErrPasskeyNotFound
	}

	used := now.UTC()
	next[i].Credential.Authenticator = cred.Authenticator
	next[i].LastUsedAt = &used

	return p.save(passkeysFile{UserHandle: p.file.UserHandle, Passkeys: next})
}

// Remove deletes the passkey with id.
func (p *Passkeys) Remove(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.sync(); err != nil {
		return err
	}

	i := slices.IndexFunc(p.file.Passkeys, func(sp storedPasskey) bool { return sp.ID == id })
	if i < 0 {
		return ErrPasskeyNotFound
	}

	next := slices.Delete(slices.Clone(p.file.Passkeys), i, i+1)

	return p.save(passkeysFile{UserHandle: p.file.UserHandle, Passkeys: next})
}

// sync reloads the file when it appeared, disappeared or changed on disk. Callers hold p.mu.
func (p *Passkeys) sync() error {
	info, err := os.Stat(p.path)
	if errors.Is(err, os.ErrNotExist) {
		p.file, p.modTime = passkeysFile{}, time.Time{}

		return nil
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", p.path, err)
	}
	if info.ModTime().Equal(p.modTime) {
		return nil
	}

	raw, err := os.ReadFile(p.path)
	if err != nil {
		return fmt.Errorf("read %s: %w", p.path, err)
	}

	var f passkeysFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("parse %s: %w", p.path, err)
	}

	p.file, p.modTime = f, info.ModTime()

	return nil
}

func (p *Passkeys) syncLogged() {
	if err := p.sync(); err != nil {
		p.log.Error("Passkeys.sync: showing the last known passkeys", "error", err)
	}
}

// save writes f and makes it current. Callers hold p.mu.
func (p *Passkeys) save(f passkeysFile) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("encode passkeys: %w", err)
	}

	if err := writeFileAtomic(p.path, raw, secretFileMode); err != nil {
		return err
	}

	p.file = f
	if info, err := os.Stat(p.path); err == nil {
		p.modTime = info.ModTime()
	}

	return nil
}

// revokeAllPasskeys deletes passkeys.json; used by ResetPassword.
func revokeAllPasskeys(dir string) error {
	err := os.Remove(filepath.Join(dir, passkeysFileName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove passkeys: %w", err)
	}

	return nil
}

// passkeyAccount is the panel's single account as the WebAuthn library sees it.
type passkeyAccount struct {
	handle      []byte
	credentials []webauthn.Credential
}

func (a passkeyAccount) WebAuthnID() []byte                         { return a.handle }
func (a passkeyAccount) WebAuthnName() string                       { return passkeyUser }
func (a passkeyAccount) WebAuthnDisplayName() string                { return passkeyUser }
func (a passkeyAccount) WebAuthnCredentials() []webauthn.Credential { return a.credentials }

// descriptors are the account's passkeys as a browser's allow or exclude list.
func (a passkeyAccount) descriptors() []protocol.CredentialDescriptor {
	out := make([]protocol.CredentialDescriptor, 0, len(a.credentials))
	for _, c := range a.credentials {
		out = append(out, c.Descriptor())
	}

	return out
}
