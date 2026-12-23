package releasekey

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"testing"
)

func TestOnlyTheProjectsSignatureOverTheseSumsIsAccepted(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	_, other, _ := ed25519.GenerateKey(rand.Reader)

	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	sums := []byte("0123  spikehog-0.5.0-linux-arm64.tar.gz\n")
	sign := func(k ed25519.PrivateKey, msg []byte) []byte {
		return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(k, msg)) + "\n")
	}

	if err := verify(key, sums, sign(priv, sums)); err != nil {
		t.Errorf("the project's signature: %v", err)
	}

	for name, sig := range map[string][]byte{
		"another key": sign(other, sums), "other sums": sign(priv, []byte("changed")), "none": nil, "not base64": []byte("%"),
	} {
		if err := verify(key, sums, sig); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if err := verify([]byte("\n"), sums, nil); !errors.Is(err, ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	if err := verify([]byte("garbage"), sums, sign(priv, sums)); err == nil {
		t.Error("a damaged key accepts a release")
	}
}

// An empty or damaged key file would build all the same, and installs would stop checking who made a release.
func TestTheBuiltInKeyRefusesAnUnsignedRelease(t *testing.T) {
	if err := Verify([]byte("sums"), nil); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("got %v, want %v", err, ErrBadSignature)
	}
}
