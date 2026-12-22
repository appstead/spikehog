// Package releasekey checks that a release was signed by the project, not only that its files are whole.
package releasekey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
)

// publicPEM is the project's public key (openssl pkey -pubout); an empty file is a build without one.
//
//go:embed release-key.pem
var publicPEM []byte

var (
	// ErrNoKey: this build carries no release key, so it cannot tell who made a release.
	ErrNoKey = errors.New("this build carries no release key")
	// ErrBadSignature: the signature is missing, damaged, or not the project's.
	ErrBadSignature = errors.New("the release is not signed with spikehog's key")
)

// Verify checks signature, the base64 of an ed25519 signature, over sums, a release's SHA256SUMS.
func Verify(sums, signature []byte) error { return verify(publicPEM, sums, signature) }

func verify(keyPEM, sums, signature []byte) error {
	if len(bytes.TrimSpace(keyPEM)) == 0 {
		return ErrNoKey
	}

	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return errors.New("the built-in release key is not PEM")
	}

	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse the built-in release key: %w", err)
	}

	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return errors.New("the built-in release key is not ed25519")
	}

	sig, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(signature)))
	if err != nil || !ed25519.Verify(key, sums, sig) {
		return ErrBadSignature
	}

	return nil
}
