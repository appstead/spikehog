package panel

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"
)

// softKey is a passkey in memory: it answers the panel's challenges as a phone or a security key would.
type softKey struct {
	t       *testing.T
	key     *ecdsa.PrivateKey
	id      []byte
	counter uint32
	// userHandle is what the authenticator keeps from registration and returns with every login.
	userHandle []byte
}

func newSoftKey(t *testing.T) *softKey {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	id := make([]byte, 16)
	_, _ = rand.Read(id)

	return &softKey{t: t, key: key, id: id}
}

var b64 = base64.RawURLEncoding

const (
	flagUserPresent  = 0x01
	flagUserVerified = 0x04
	flagAttested     = 0x40
)

type challengeOptions struct {
	Ceremony  string `json:"ceremony"`
	PublicKey struct {
		Challenge string `json:"challenge"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
		RPID string `json:"rpId"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	} `json:"publicKey"`
}

func (k *softKey) clientData(kind, challenge, origin string) []byte {
	raw, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin, "crossOrigin": false})
	if err != nil {
		k.t.Fatal(err)
	}

	return raw
}

func (k *softKey) authData(rpID string, flags byte) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	out := append(rpHash[:], flags)

	return binary.BigEndian.AppendUint32(out, k.counter)
}

// create answers navigator.credentials.create for the options the panel sent, at origin.
func (k *softKey) create(raw map[string]any, origin string) json.RawMessage {
	k.t.Helper()

	opts := parseChallenge(k.t, raw)
	handle, err := b64.DecodeString(opts.PublicKey.User.ID)
	if err != nil {
		k.t.Fatal(err)
	}
	k.userHandle = handle

	cose, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		KeyType:   int64(webauthncose.EllipticKey),
		Algorithm: int64(webauthncose.AlgES256),
		Curve:     int64(webauthncose.P256),
		XCoord:    k.key.X.FillBytes(make([]byte, 32)),
		YCoord:    k.key.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		k.t.Fatal(err)
	}

	auth := k.authData(opts.PublicKey.RP.ID, flagUserPresent|flagUserVerified|flagAttested)
	auth = append(auth, make([]byte, 16)...) // AAGUID: none
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(k.id)))
	auth = append(append(auth, k.id...), cose...)

	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	if err != nil {
		k.t.Fatal(err)
	}

	return k.credential(map[string]any{
		"clientDataJSON":    b64.EncodeToString(k.clientData("webauthn.create", opts.PublicKey.Challenge, origin)),
		"attestationObject": b64.EncodeToString(attestation),
	})
}

// get answers navigator.credentials.get, signing with this key.
func (k *softKey) get(raw map[string]any, origin string) json.RawMessage {
	k.t.Helper()

	opts := parseChallenge(k.t, raw)
	k.counter++

	auth := k.authData(opts.PublicKey.RPID, flagUserPresent|flagUserVerified)
	client := k.clientData("webauthn.get", opts.PublicKey.Challenge, origin)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(append(auth, clientHash[:]...))

	sig, err := ecdsa.SignASN1(rand.Reader, k.key, digest[:])
	if err != nil {
		k.t.Fatal(err)
	}

	return k.credential(map[string]any{
		"clientDataJSON":    b64.EncodeToString(client),
		"authenticatorData": b64.EncodeToString(auth),
		"signature":         b64.EncodeToString(sig),
		"userHandle":        b64.EncodeToString(k.userHandle),
	})
}

func (k *softKey) credential(response map[string]any) json.RawMessage {
	raw, err := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key", "response": response,
	})
	if err != nil {
		k.t.Fatal(err)
	}

	return raw
}

func parseChallenge(t *testing.T, raw map[string]any) challengeOptions {
	t.Helper()

	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}

	var opts challengeOptions
	if err := json.Unmarshal(data, &opts); err != nil || opts.Ceremony == "" || opts.PublicKey.Challenge == "" {
		t.Fatalf("not a challenge: %s (%v)", data, err)
	}

	return opts
}

func answer(t *testing.T, ceremony string, extra map[string]any, credential json.RawMessage) string {
	t.Helper()

	body := map[string]any{"ceremony": ceremony, "credential": credential}
	maps.Copy(body, extra)

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

// atLocalhost is h opened as http://localhost, a secure context without HTTPS: requests go to the same server,
// with localhost in the URL and the Host header. It returns the origin a browser would sign.
func atLocalhost(h *harness) (*harness, string) {
	h.t.Helper()

	_, port, _ := net.SplitHostPort(h.srv.Listener.Addr().String())
	addr := h.srv.Listener.Addr().String()

	on := *h
	on.base = "http://" + net.JoinHostPort(localhost, port)
	on.client = &http.Client{Jar: h.client.Jar, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}}

	return &on, on.base
}

// addPasskey makes key a passkey through Settings on h, opened as origin.
func addPasskey(t *testing.T, h *harness, origin string, key *softKey) map[string]any {
	t.Helper()

	res, opts := h.do(http.MethodPost, "/api/passkeys/begin", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusOK)

	res, body := h.do(http.MethodPost, "/api/passkeys",
		answer(t, opts["ceremony"].(string), map[string]any{"name": "Телефон"}, key.create(opts, origin)))
	expectStatus(t, res, http.StatusCreated)

	return body
}

// passkeyLogin logs in on h with key and returns the answer.
func passkeyLogin(t *testing.T, h *harness, origin string, key *softKey) (result, map[string]any) {
	t.Helper()

	res, opts := h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusOK)

	return h.do(http.MethodPost, "/api/login/passkey", answer(t, opts["ceremony"].(string), nil, key.get(opts, origin)))
}

func TestAPasskeyAddedInSettingsLogsIn(t *testing.T) {
	h, origin := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	key := newSoftKey(t)

	added := addPasskey(t, h, origin, key)
	if added["name"] != "Телефон" || added["host"] != "localhost" || added["id"] != b64.EncodeToString(key.id) {
		t.Fatalf("added %v", added)
	}

	res, _ = h.do(http.MethodPost, "/api/logout", `{}`)
	expectStatus(t, res, http.StatusNoContent)
	res, _ = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusUnauthorized)

	res, _ = passkeyLogin(t, h, origin, key)
	expectStatus(t, res, http.StatusOK)

	res, _ = h.do(http.MethodGet, "/api/status", "")
	expectStatus(t, res, http.StatusOK)

	_, list := h.do(http.MethodGet, "/api/passkeys", "")
	items, _ := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["lastUsedAt"] == nil {
		t.Errorf("after a login: %v", list)
	}
	if here, _ := list["here"].(map[string]any); here["available"] != true || here["host"] != "localhost" {
		t.Errorf("here = %v", list["here"])
	}
}

func TestAddingAPasskeyAsksForThePassword(t *testing.T) {
	h, _ := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodPost, "/api/passkeys/begin", `{"password":"a stolen session"}`)
	expectStatus(t, res, http.StatusUnauthorized)
	if body["error"] != "wrong_password" || body["attemptsLeft"] != float64(loginMaxFailures-1) {
		t.Errorf("wrong password: %v", body)
	}

	anon, _ := atLocalhost(newHarness(t))
	res, _ = anon.do(http.MethodGet, "/api/passkeys", "")
	expectStatus(t, res, http.StatusUnauthorized)
	res, _ = anon.do(http.MethodPost, "/api/passkeys/begin", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusUnauthorized)
}

func TestAnAnswerFromAnotherKeyCountsLikeAWrongPassword(t *testing.T) {
	h, origin := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	key := newSoftKey(t)
	addPasskey(t, h, origin, key)
	res, _ = h.do(http.MethodPost, "/api/logout", `{}`)
	expectStatus(t, res, http.StatusNoContent)

	// the same credential id, signed by a key the panel never saw
	forged := newSoftKey(t)
	forged.id, forged.userHandle = key.id, key.userHandle

	for left := loginMaxFailures - 1; left > 0; left-- {
		res, body := passkeyLogin(t, h, origin, forged)
		expectStatus(t, res, http.StatusUnauthorized)
		if body["error"] != "passkey_rejected" || body["attemptsLeft"] != float64(left) {
			t.Fatalf("forged answer: %v", body)
		}
	}

	res, _ = passkeyLogin(t, h, origin, forged)
	expectStatus(t, res, http.StatusTooManyRequests)

	// locked out: even the real key waits, and no challenge is handed out meanwhile
	res, body := h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusTooManyRequests)
	if body["error"] != "locked" {
		t.Errorf("begin while locked: %v", body)
	}
}

func TestAnswersToNoChallengeDoNotLockOthersOut(t *testing.T) {
	h, _ := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	res, _ = h.do(http.MethodPost, "/api/logout", `{}`)
	expectStatus(t, res, http.StatusNoContent)

	for range loginGlobalMax + 1 {
		res, _ := h.do(http.MethodPost, "/api/login/passkey", `{"ceremony":"made-up","credential":{}}`)
		expectStatus(t, res, http.StatusUnprocessableEntity)
	}

	res, _ = h.do(http.MethodPost, "/api/login", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusOK)
}

func TestAChallengeAnswersOnce(t *testing.T) {
	h, origin := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	key := newSoftKey(t)
	addPasskey(t, h, origin, key)

	res, opts := h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusOK)
	signed := answer(t, opts["ceremony"].(string), nil, key.get(opts, origin))

	res, _ = h.do(http.MethodPost, "/api/login/passkey", signed)
	expectStatus(t, res, http.StatusOK)

	res, body := h.do(http.MethodPost, "/api/login/passkey", signed)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "passkey_expired" {
		t.Errorf("replayed answer: %v", body)
	}
}

func TestPasskeysNeedANameAndASecurePage(t *testing.T) {
	h := loggedIn(t)

	_, list := h.do(http.MethodGet, "/api/passkeys", "")
	if here, _ := list["here"].(map[string]any); here["available"] != false || here["reason"] != "ip_address" {
		t.Errorf("by IP address: here = %v", list["here"])
	}

	res, body := h.do(http.MethodPost, "/api/passkeys/begin", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "passkey_unavailable" || body["reason"] != "ip_address" {
		t.Errorf("begin by IP address: %v", body)
	}

	res, body = h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["reason"] != "ip_address" {
		t.Errorf("login by IP address: %v", body)
	}
}

func TestTheRelyingPartyIsTheNameThePanelWasOpenedBy(t *testing.T) {
	tests := []struct {
		host     string
		tls      bool
		wantRPID string
		wantErr  error
	}{
		{host: "nas.local:8443", tls: true, wantRPID: "nas.local"},
		{host: "NAS.Local.:8443", tls: true, wantRPID: "nas.local"},
		{host: "localhost:8080", wantRPID: "localhost"},
		{host: "nas.local:8080", wantErr: errPasskeyInsecure},
		{host: "192.168.1.2:8443", tls: true, wantErr: errPasskeyAddress},
		{host: "[fd00::2]:8443", tls: true, wantErr: errPasskeyAddress},
	}

	for _, tt := range tests {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/passkeys", nil)
		r.Host = tt.host
		if tt.tls {
			r.TLS = &tls.ConnectionState{}
		}

		wa, host, err := passkeyParty(r)
		if err != tt.wantErr { //nolint:errorlint // the sentinel itself, never wrapped
			t.Errorf("%s: error %v, want %v", tt.host, err, tt.wantErr)

			continue
		}
		if err == nil && (host != tt.wantRPID || wa.Config.RPID != tt.wantRPID) {
			t.Errorf("%s: relying party %q / %q, want %q", tt.host, host, wa.Config.RPID, tt.wantRPID)
		}
	}
}

func TestAPasskeyIsOfferedOnlyOnTheNameItWasMadeFor(t *testing.T) {
	store, err := LoadPasskeys(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.accountToRegister("nas.local"); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	if _, err := store.Add("nas.local", "Телефон", &webauthn.Credential{ID: []byte{1}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add("localhost", "Ноутбук", &webauthn.Credential{ID: []byte{2}}, now); err != nil {
		t.Fatal(err)
	}

	got := store.account("nas.local")
	if len(got.credentials) != 1 || got.credentials[0].ID[0] != 1 || len(got.handle) != userHandleBytes {
		t.Errorf("nas.local: %+v", got)
	}
	if len(store.account("nas.lan").credentials) != 0 {
		t.Error("a passkey offered on a name it was not made for")
	}
}

func TestResetPasswordRevokesThePasskeys(t *testing.T) {
	h, origin := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	key := newSoftKey(t)
	addPasskey(t, h, origin, key)

	if err := ResetPassword(h.cfg.PanelDir()); err != nil {
		t.Fatal(err)
	}

	res, _ = h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusConflict)

	res, _ = h.do(http.MethodPost, "/api/setup", `{"password":"another horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusNotFound)
	if body["error"] != "no_passkey" {
		t.Errorf("after a reset: %v", body)
	}
}

func TestARemovedPasskeyNoLongerLogsIn(t *testing.T) {
	h, origin := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	key := newSoftKey(t)
	added := addPasskey(t, h, origin, key)

	del := `{"id":"` + added["id"].(string) + `"}`
	res, _ = h.do(http.MethodDelete, "/api/passkeys", del)
	expectStatus(t, res, http.StatusNoContent)

	res, body := h.do(http.MethodDelete, "/api/passkeys", del)
	expectStatus(t, res, http.StatusNotFound)
	if body["error"] != "passkey_not_found" {
		t.Errorf("second delete: %v", body)
	}

	res, _ = h.do(http.MethodPost, "/api/login/passkey/begin", `{}`)
	expectStatus(t, res, http.StatusNotFound)
}

func TestAPasskeyNeedsAName(t *testing.T) {
	h, origin := atLocalhost(newHarness(t))
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, opts := h.do(http.MethodPost, "/api/passkeys/begin", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusOK)

	res, body := h.do(http.MethodPost, "/api/passkeys",
		answer(t, opts["ceremony"].(string), map[string]any{"name": "  "}, newSoftKey(t).create(opts, origin)))
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_passkey_name" {
		t.Errorf("blank name: %v", body)
	}
}

func TestChallengesExpireAndStayBounded(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	c := newCeremonies()
	c.now = func() time.Time { return now }

	first, err := c.start("localhost", &webauthn.SessionData{Challenge: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.take(first, "nas.local"); ok {
		t.Error("a challenge answered from another name")
	}

	stale, _ := c.start("localhost", &webauthn.SessionData{Challenge: "stale"})
	now = now.Add(ceremonyTTL)
	if _, ok := c.take(stale, "localhost"); ok {
		t.Error("an expired challenge answered")
	}

	ids := make([]string, 0, maxCeremonies+1)
	for range maxCeremonies + 1 {
		now = now.Add(time.Second)
		id, _ := c.start("localhost", &webauthn.SessionData{})
		ids = append(ids, id)
	}
	if len(c.m) != maxCeremonies {
		t.Errorf("%d challenges kept, want at most %d", len(c.m), maxCeremonies)
	}
	if _, ok := c.take(ids[0], "localhost"); ok {
		t.Error("the oldest challenge was kept past the cap")
	}
	if s, ok := c.take(ids[maxCeremonies], "localhost"); !ok || s.Challenge != "" {
		t.Error("the newest challenge was dropped")
	}
}
