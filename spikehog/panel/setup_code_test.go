package panel

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var setupCodeFormat = regexp.MustCompile(`^[` + setupCodeAlphabet + `]{5}-[` + setupCodeAlphabet + `]{5}$`)

func TestSetupCodeIsStoredPrivatelyAndKeptUntilReplaced(t *testing.T) {
	dir := t.TempDir()

	code, created, err := EnsureSetupCode(dir)
	if err != nil || !created {
		t.Fatalf("first EnsureSetupCode: created %v, %v", created, err)
	}
	if !setupCodeFormat.MatchString(code) {
		t.Fatalf("code %q is not XXXXX-XXXXX from the unambiguous alphabet", code)
	}

	info, err := os.Stat(filepath.Join(dir, setupCodeFileName))
	if err != nil || info.Mode().Perm() != secretFileMode {
		t.Fatalf("setup code file: %v, %v; want mode 0600", info, err)
	}

	again, created, err := EnsureSetupCode(dir)
	if err != nil || created || again != code {
		t.Fatalf("second EnsureSetupCode: %q created %v, %v; want the same code kept", again, created, err)
	}

	fresh, err := NewSetupCode(dir)
	if err != nil || fresh == code {
		t.Fatalf("NewSetupCode: %q, %v; want a new code", fresh, err)
	}
	if stored, _ := readSetupCode(dir); stored != fresh {
		t.Fatalf("stored %q, want the new code %q", stored, fresh)
	}
}

func TestSetupCodesDiffer(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		code, err := randomSetupCode()
		if err != nil {
			t.Fatal(err)
		}
		if !setupCodeFormat.MatchString(code) || seen[code] {
			t.Fatalf("code %q is malformed or repeated", code)
		}
		seen[code] = true
	}
}

func TestSetupCodeMatchIgnoresCaseSpacesAndDashes(t *testing.T) {
	const stored = "ABCDE-FGH23"

	for given, want := range map[string]bool{
		"ABCDE-FGH23":   true,
		"abcdefgh23":    true,
		"abcde fgh23":   true,
		"AB-CDE-FGH-23": true,
		"ABCDE-FGH24":   false,
		"ABCDE-FGH2":    false,
		"":              false,
	} {
		if got := setupCodeMatches(stored, given); got != want {
			t.Errorf("setupCodeMatches(%q, %q) = %v, want %v", stored, given, got, want)
		}
	}

	if setupCodeMatches("", "") || setupCodeMatches(" - ", "") {
		t.Error("with no stored code nothing may match")
	}
}
