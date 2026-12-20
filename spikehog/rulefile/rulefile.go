// Package rulefile is the contract between the panel, which writes the user's allow and block rules, and
// rulesresolver, which applies them inside Blocky: the files, their format, and the "applied" marker.
package rulefile

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xERR0R/blocky/spikehog/layout"
)

const (
	// DefaultDataDir is the data volume the panel and Blocky share; EnvDataDir overrides it.
	DefaultDataDir = layout.DataDir
	EnvDataDir     = "SPIKEHOG_DATA_DIR"

	AllowFile = "allowlist.txt"
	DenyFile  = "denylist.txt"
	// ProfilesFile maps devices (MAC or IP address) to a profile: "kids 3c:28:6d:11:22:b0".
	ProfilesFile = "profiles.txt"
	// AppliedFile holds the Version of the rules the resolver uses right now.
	AppliedFile = ".applied"

	// ProfileKids is the profile of children's devices: the KidsClient groups and safe search.
	ProfileKids = "kids"
	// KidsClient is the client name the resolver adds to a kids device's queries; config.yml's
	// clientGroupsBlock gives this name its groups.
	KidsClient = "spikehog-kids"

	// BrowserCheckDomain: rulesresolver answers every name under it with NXDOMAIN, so a query for one in the
	// query log proves that the device which made it uses spikehog; the panel's setup check relies on it.
	BrowserCheckDomain = "spikehog-check.internal"

	// Group is the list name block reasons carry ("BLOCKED (mine: rule)"), shared with config/denylist.txt.
	Group = "mine"

	wildcardPrefix = "*."
	versionBytes   = 8
	appliedMode    = 0o644
)

const header = "# Written by the spikehog panel; changes made here are overwritten.\n" +
	"# Add your own rules in the panel, or in config/allowlist.txt and config/denylist.txt.\n"

// Dir returns the rules directory in $SPIKEHOG_DATA_DIR, or in DefaultDataDir.
func Dir() string {
	dataDir := os.Getenv(EnvDataDir)
	if dataDir == "" {
		dataDir = DefaultDataDir
	}

	return DirIn(dataDir)
}

// DirIn returns the rules directory in a data directory; the panel and the resolver both find it here.
func DirIn(dataDir string) string {
	return filepath.Join(dataDir, "rules")
}

// Render writes domains ("example.com" or "*.example.com"), one per line, under a header.
func Render(domains []string) []byte {
	var b bytes.Buffer

	b.WriteString(header)

	for _, d := range domains {
		b.WriteString(d)
		b.WriteByte('\n')
	}

	return b.Bytes()
}

// Version identifies the content of the allow, deny and profiles files, in that order; a missing file
// counts as empty.
func Version(allow, deny, profiles []byte) string {
	h := sha256.New()
	h.Write(allow)
	h.Write([]byte{0})
	h.Write(deny)
	h.Write([]byte{0})
	h.Write(profiles)

	return hex.EncodeToString(h.Sum(nil)[:versionBytes])
}

// ProfileEntry assigns a profile to a client, given as a MAC address or an IP address.
type ProfileEntry struct {
	Profile, Client string
}

// RenderProfiles writes one "profile client" line per entry, under a header.
func RenderProfiles(entries []ProfileEntry) []byte {
	var b bytes.Buffer

	b.WriteString(header)

	for _, e := range entries {
		b.WriteString(e.Profile)
		b.WriteByte(' ')
		b.WriteString(e.Client)
		b.WriteByte('\n')
	}

	return b.Bytes()
}

// Profiles is a parsed profiles file.
type Profiles struct {
	byClient map[string]string
}

// ParseProfiles reads "profile client" lines; clients are normalized like neigh.Table keys.
func ParseProfiles(data []byte) Profiles {
	p := Profiles{byClient: map[string]string{}}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")

		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}

		if client := normalizeClient(fields[1]); client != "" {
			p.byClient[client] = strings.ToLower(fields[0])
		}
	}

	return p
}

func normalizeClient(s string) string {
	if mac, err := net.ParseMAC(s); err == nil {
		return mac.String()
	}

	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap().String()
	}

	return ""
}

// Len is the number of clients with a profile.
func (p Profiles) Len() int {
	return len(p.byClient)
}

// For returns the profile of a client by its MAC address, else its IP address; "" means the default.
func (p Profiles) For(mac, ip string) string {
	if prof, ok := p.byClient[mac]; ok && mac != "" {
		return prof
	}

	return p.byClient[ip]
}

// ReadApplied returns the version the resolver last loaded, or "" if it has not written one.
func ReadApplied(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, AppliedFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read applied rules version: %w", err)
	}

	return strings.TrimSpace(string(raw)), nil
}

// WriteApplied records the version the resolver loaded, atomically.
func WriteApplied(dir, version string) error {
	tmp, err := os.CreateTemp(dir, "."+AppliedFile+".*")
	if err != nil {
		return fmt.Errorf("write applied rules version: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after the rename

	if _, err := tmp.WriteString(version + "\n"); err != nil {
		tmp.Close()

		return fmt.Errorf("write applied rules version: %w", err)
	}
	if err := tmp.Chmod(appliedMode); err != nil {
		tmp.Close()

		return fmt.Errorf("write applied rules version: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write applied rules version: %w", err)
	}

	if err := os.Rename(tmp.Name(), filepath.Join(dir, AppliedFile)); err != nil {
		return fmt.Errorf("write applied rules version: %w", err)
	}

	return nil
}

// Set is a parsed rule file.
type Set struct {
	exact map[string]struct{}
	// wild holds "*.example.com" as "example.com": it matches the domain and every subdomain.
	wild map[string]struct{}
}

// Parse reads a rule file: one domain per line, "#" starts a comment, case does not matter.
func Parse(data []byte) Set {
	s := Set{exact: map[string]struct{}{}, wild: map[string]struct{}{}}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		line = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(line)), ".")

		switch {
		case line == "":
		case strings.HasPrefix(line, wildcardPrefix):
			s.wild[line[len(wildcardPrefix):]] = struct{}{}
		default:
			s.exact[line] = struct{}{}
		}
	}

	return s
}

// Len is the number of rules.
func (s Set) Len() int {
	return len(s.exact) + len(s.wild)
}

// Match returns the rule that covers name (lower case, no trailing dot), as written in the file.
func (s Set) Match(name string) (string, bool) {
	if _, ok := s.exact[name]; ok {
		return name, true
	}

	for d := name; d != ""; {
		if _, ok := s.wild[d]; ok {
			return wildcardPrefix + d, true
		}

		_, parent, found := strings.Cut(d, ".")
		if !found {
			break
		}

		d = parent
	}

	return "", false
}
