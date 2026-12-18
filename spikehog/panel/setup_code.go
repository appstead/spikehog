package panel

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The first password needs a one-time code from the server's own console (the container log, the
// `setup-code` command), so a guest on the network cannot claim a fresh panel before its owner.
const (
	setupCodeFileName = "setup-code"
	// setupCodeAlphabet leaves out 0/O and 1/I/L, which are easy to misread from a terminal.
	setupCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	setupCodeLength   = 10
	setupCodeGroup    = 5
)

// EnsureSetupCode returns the setup code kept in dir, creating one when there is none.
func EnsureSetupCode(dir string) (code string, created bool, err error) {
	code, err = readSetupCode(dir)
	if err != nil || code != "" {
		return code, false, err
	}

	code, err = NewSetupCode(dir)

	return code, err == nil, err
}

// NewSetupCode replaces the setup code kept in dir with a fresh one and returns it as XXXXX-XXXXX.
func NewSetupCode(dir string) (string, error) {
	code, err := randomSetupCode()
	if err != nil {
		return "", err
	}

	if err := writeFileAtomic(setupCodePath(dir), []byte(code+"\n"), secretFileMode); err != nil {
		return "", fmt.Errorf("store setup code: %w", err)
	}

	return code, nil
}

// readSetupCode returns the stored code, or "" when there is none.
func readSetupCode(dir string) (string, error) {
	raw, err := os.ReadFile(setupCodePath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read setup code: %w", err)
	}

	return strings.TrimSpace(string(raw)), nil
}

func removeSetupCode(dir string) error {
	if err := os.Remove(setupCodePath(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove setup code: %w", err)
	}

	return nil
}

// setupCodeMatches compares what the user typed with the stored code, ignoring case, spaces and dashes,
// in constant time.
func setupCodeMatches(stored, given string) bool {
	want := normalizeSetupCode(stored)
	if want == "" {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(want), []byte(normalizeSetupCode(given))) == 1
}

func normalizeSetupCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\t' {
			return -1
		}

		return r
	}, strings.ToUpper(code))
}

func randomSetupCode() (string, error) {
	const (
		n = len(setupCodeAlphabet)
		// limit is the largest multiple of n that fits a byte; bytes from it up are dropped so every
		// character is equally likely.
		limit = 256 / n * n
	)

	code := make([]byte, 0, setupCodeLength)
	buf := make([]byte, 1)

	for len(code) < setupCodeLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate setup code: %w", err)
		}
		if int(buf[0]) < limit {
			code = append(code, setupCodeAlphabet[int(buf[0])%n])
		}
	}

	return string(code[:setupCodeGroup]) + "-" + string(code[setupCodeGroup:]), nil
}

func setupCodePath(dir string) string {
	return filepath.Join(dir, setupCodeFileName)
}
