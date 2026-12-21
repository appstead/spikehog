package panel

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	// ceremonyTTL is how long a browser has between a challenge and its answer.
	ceremonyTTL = 5 * time.Minute
	// maxCeremonies bounds the challenges kept for clients that never answer.
	maxCeremonies   = 32
	ceremonyIDBytes = 16
)

var (
	// errPasskeyAddress: WebAuthn ties a passkey to a domain name; an IP address cannot be one.
	errPasskeyAddress = errors.New("passkeys need the panel opened by a name, not an IP address")
	// errPasskeyInsecure: browsers offer WebAuthn only to HTTPS pages, and to http://localhost.
	errPasskeyInsecure = errors.New("passkeys need the panel opened over HTTPS")
)

// passkeyParty is the WebAuthn relying party for the name r was sent to (checkHost allowed it), with r's own
// origin, which the browser signs; the error says why passkeys cannot work there.
func passkeyParty(r *http.Request) (*webauthn.WebAuthn, string, error) {
	host, _ := splitHost(r.Host)
	host = strings.ToLower(strings.TrimSuffix(host, "."))

	if net.ParseIP(host) != nil {
		return nil, host, errPasskeyAddress
	}

	origin := "https://" + r.Host
	if r.TLS == nil {
		if host != localhost {
			return nil, host, errPasskeyInsecure
		}

		origin = "http://" + r.Host
	}

	wa, err := webauthn.New(&webauthn.Config{
		RPID:                  host,
		RPDisplayName:         passkeyUser,
		RPOrigins:             []string{origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementPreferred,
			UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, host, fmt.Errorf("relying party %q: %w", host, err)
	}

	return wa, host, nil
}

// passkeyUnavailable answers when passkeyParty refused r; reason tells the UI what to suggest.
func (s *Server) passkeyUnavailable(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errPasskeyAddress):
		writeJSON(w, http.StatusUnprocessableEntity, passkeyError{
			Error: "passkey_unavailable", Message: err.Error(), Reason: "ip_address",
		})
	case errors.Is(err, errPasskeyInsecure):
		writeJSON(w, http.StatusUnprocessableEntity, passkeyError{
			Error: "passkey_unavailable", Message: err.Error(), Reason: "insecure",
		})
	default:
		s.serverError(w, "passkey relying party", err)
	}
}

type passkeyError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Reason  string `json:"reason"`
}

// ceremony is a challenge sent to a browser, waiting for its answer.
type ceremony struct {
	host    string
	session webauthn.SessionData
	expires time.Time
}

// ceremonies keeps the open challenges of one kind (logins, registrations); each answers once.
type ceremonies struct {
	now func() time.Time

	mu sync.Mutex
	m  map[string]ceremony
}

func newCeremonies() *ceremonies {
	return &ceremonies{now: time.Now, m: map[string]ceremony{}}
}

// start keeps session for host and returns the id the browser sends back with its answer.
func (c *ceremonies) start(host string, session *webauthn.SessionData) (string, error) {
	raw := make([]byte, ceremonyIDBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}

	id := hex.EncodeToString(raw)

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	oldest := ""
	for k, v := range c.m {
		if !now.Before(v.expires) {
			delete(c.m, k)

			continue
		}
		if oldest == "" || v.expires.Before(c.m[oldest].expires) {
			oldest = k
		}
	}
	if len(c.m) >= maxCeremonies {
		delete(c.m, oldest)
	}

	c.m[id] = ceremony{host: host, session: *session, expires: now.Add(ceremonyTTL)}

	return id, nil
}

// take ends the ceremony id; false when it does not exist, expired or began on another host.
func (c *ceremonies) take(id, host string) (webauthn.SessionData, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cer, ok := c.m[id]
	delete(c.m, id)

	if !ok || cer.host != host || !c.now().Before(cer.expires) {
		return webauthn.SessionData{}, false
	}

	return cer.session, true
}

// passkeyChallenge is what navigator.credentials.create or .get needs, with the id to send back.
type passkeyChallenge struct {
	Ceremony  string `json:"ceremony"`
	PublicKey any    `json:"publicKey"`
}

type passkeyAnswer struct {
	Ceremony string `json:"ceremony"`
	// Credential is the browser's PublicKeyCredential, its binary fields base64url.
	Credential json.RawMessage `json:"credential"`
}

func writeCeremonyExpired(w http.ResponseWriter) {
	writeError(w, http.StatusUnprocessableEntity, "passkey_expired", "the challenge expired; start again")
}

// ---- login

// handlePasskeyLoginBegin serves POST /api/login/passkey/begin: a challenge for the passkeys made on this host.
func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	if !readJSON(w, r, &body) {
		return
	}

	if !s.auth.IsSetUp() {
		writeError(w, http.StatusConflict, "setup_required", ErrNotSetUp.Error())

		return
	}

	if wait := s.limiter.Locked(clientAddr(r)); wait > 0 {
		writeLocked(w, wait)

		return
	}

	wa, host, err := passkeyParty(r)
	if err != nil {
		s.passkeyUnavailable(w, err)

		return
	}

	acc := s.passkeys.account(host)
	if len(acc.credentials) == 0 {
		writeError(w, http.StatusNotFound, "no_passkey", "no passkey was made for this address")

		return
	}

	assertion, session, err := wa.BeginLogin(acc, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		s.serverError(w, "begin passkey login", err)

		return
	}

	s.writeChallenge(w, s.passkeyLogins, host, session, assertion.Response)
}

func (s *Server) writeChallenge(w http.ResponseWriter, c *ceremonies, host string, session *webauthn.SessionData,
	options any,
) {
	id, err := c.start(host, session)
	if err != nil {
		s.serverError(w, "start passkey ceremony", err)

		return
	}

	writeJSON(w, http.StatusOK, passkeyChallenge{Ceremony: id, PublicKey: options})
}

// handlePasskeyLogin serves POST /api/login/passkey: the browser's signed answer starts a session. A
// rejected answer counts against the client's limit like a wrong password. It takes no slot of the global
// cap, which guards bcrypt's CPU: a signature check is cheap, and answers to no challenge must not use it up.
func (s *Server) handlePasskeyLogin(w http.ResponseWriter, r *http.Request) {
	addr := clientAddr(r)

	var body passkeyAnswer
	if !readJSON(w, r, &body) {
		return
	}

	if !s.auth.IsSetUp() {
		writeError(w, http.StatusConflict, "setup_required", ErrNotSetUp.Error())

		return
	}

	if wait := s.limiter.Locked(addr); wait > 0 {
		writeLocked(w, wait)

		return
	}

	wa, host, err := passkeyParty(r)
	if err != nil {
		s.passkeyUnavailable(w, err)

		return
	}

	session, ok := s.passkeyLogins.take(body.Ceremony, host)
	if !ok {
		writeCeremonyExpired(w)

		return
	}

	cred, err := s.validatePasskeyLogin(wa, host, session, body.Credential)
	if err != nil {
		s.log.Warn("Server.handlePasskeyLogin: rejected", "client", addr, "host", host, "error", err)
		s.refuse(w, addr, refusal{
			status: http.StatusUnauthorized, code: "passkey_rejected", message: "the passkey was not accepted",
			log: "panel passkey login failed",
		})

		return
	}

	s.limiter.Succeed(addr)
	if err := s.passkeys.Used(cred, time.Now()); err != nil {
		// the login itself is valid; only its counter and time are not kept
		s.log.Error("Server.handlePasskeyLogin: recording the use", "error", err)
	}

	s.startSession(w, r, http.StatusOK)
}

func (s *Server) validatePasskeyLogin(wa *webauthn.WebAuthn, host string, session webauthn.SessionData,
	raw json.RawMessage,
) (*webauthn.Credential, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(raw)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	cred, err := wa.ValidateLogin(s.passkeys.account(host), session, parsed)
	if err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}

	// a signature counter that went back means two copies of the key exist
	if cred.Authenticator.CloneWarning {
		return nil, errors.New("signature counter went back: the key may be cloned")
	}

	return cred, nil
}

// ---- managing passkeys (with a session)

func (s *Server) passkeyRoutes(r chi.Router) {
	r.Get("/", s.handlePasskeys)
	r.Post("/begin", s.handlePasskeyBegin)
	r.Post("/", s.handleAddPasskey)
	r.Delete("/", s.handleRemovePasskey)
}

type passkeyHere struct {
	Host      string `json:"host"`
	Available bool   `json:"available"`
	// Reason is why a passkey cannot be made or used here: "ip_address" or "insecure"; empty when available.
	Reason string `json:"reason,omitempty"`
}

type passkeysView struct {
	Items []Passkey   `json:"items"`
	Here  passkeyHere `json:"here"`
}

// handlePasskeys serves GET /api/passkeys: every passkey, and whether this address can have one.
func (s *Server) handlePasskeys(w http.ResponseWriter, r *http.Request) {
	_, host, err := passkeyParty(r)

	here := passkeyHere{Host: host, Available: err == nil}
	switch {
	case errors.Is(err, errPasskeyAddress):
		here.Reason = "ip_address"
	case errors.Is(err, errPasskeyInsecure):
		here.Reason = "insecure"
	case err != nil:
		s.serverError(w, "passkey relying party", err)

		return
	}

	writeJSON(w, http.StatusOK, passkeysView{Items: s.passkeys.List(), Here: here})
}

// handlePasskeyBegin serves POST /api/passkeys/begin. The password is asked again, so a stolen session cannot
// add a passkey of its own and keep the way in after the user logs out.
func (s *Server) handlePasskeyBegin(w http.ResponseWriter, r *http.Request) {
	addr := clientAddr(r)

	var body passwordBody
	if !readJSON(w, r, &body) {
		return
	}

	wa, host, err := passkeyParty(r)
	if err != nil {
		s.passkeyUnavailable(w, err)

		return
	}

	if len(s.passkeys.List()) >= maxPasskeys {
		writeError(w, http.StatusUnprocessableEntity, "too_many_passkeys", ErrTooManyPasskeys.Error())

		return
	}

	if wait := s.limiter.Attempt(addr); wait > 0 {
		writeLocked(w, wait)

		return
	}

	if !s.auth.Verify(body.Password) {
		s.refuse(w, addr, wrongPassword("wrong password", "panel passkey: wrong password"))

		return
	}

	s.limiter.Succeed(addr)

	acc, err := s.passkeys.accountToRegister(host)
	if err != nil {
		s.serverError(w, "passkey account", err)

		return
	}

	creation, session, err := wa.BeginRegistration(acc, webauthn.WithExclusions(acc.descriptors()))
	if err != nil {
		s.serverError(w, "begin passkey registration", err)

		return
	}

	s.writeChallenge(w, s.passkeyRegs, host, session, creation.Response)
}

type addPasskeyBody struct {
	passkeyAnswer

	Name string `json:"name"`
}

// handleAddPasskey serves POST /api/passkeys: the authenticator's answer to the challenge becomes a passkey.
func (s *Server) handleAddPasskey(w http.ResponseWriter, r *http.Request) {
	var body addPasskeyBody
	if !readJSON(w, r, &body) {
		return
	}

	name, err := passkeyName(body.Name)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_passkey_name", err.Error())

		return
	}

	wa, host, err := passkeyParty(r)
	if err != nil {
		s.passkeyUnavailable(w, err)

		return
	}

	session, ok := s.passkeyRegs.take(body.Ceremony, host)
	if !ok {
		writeCeremonyExpired(w)

		return
	}

	parsed, err := protocol.ParseCredentialCreationResponseBytes(body.Credential)
	var cred *webauthn.Credential
	if err == nil {
		cred, err = wa.CreateCredential(s.passkeys.account(host), session, parsed)
	}
	if err != nil {
		s.log.Warn("Server.handleAddPasskey: the authenticator's answer was refused", "host", host, "error", err)
		writeError(w, http.StatusUnprocessableEntity, "bad_passkey", "the authenticator's answer was not accepted")

		return
	}

	s.addPasskey(w, host, name, cred)
}

func (s *Server) addPasskey(w http.ResponseWriter, host, name string, cred *webauthn.Credential) {
	pk, err := s.passkeys.Add(host, name, cred, time.Now())
	switch {
	case errors.Is(err, ErrTooManyPasskeys):
		writeError(w, http.StatusUnprocessableEntity, "too_many_passkeys", err.Error())
	case err != nil:
		s.serverError(w, "add passkey", err)
	default:
		s.log.Info("panel passkey added", "host", host)
		writeJSON(w, http.StatusCreated, pk)
	}
}

type removePasskeyBody struct {
	ID string `json:"id"`
}

// handleRemovePasskey serves DELETE /api/passkeys.
func (s *Server) handleRemovePasskey(w http.ResponseWriter, r *http.Request) {
	var body removePasskeyBody
	if !readJSON(w, r, &body) {
		return
	}

	switch err := s.passkeys.Remove(body.ID); {
	case errors.Is(err, ErrPasskeyNotFound):
		writeError(w, http.StatusNotFound, "passkey_not_found", err.Error())
	case err != nil:
		s.serverError(w, "remove passkey", err)
	default:
		s.log.Info("panel passkey removed")
		w.WriteHeader(http.StatusNoContent)
	}
}
