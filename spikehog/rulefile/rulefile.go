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
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/0xERR0R/blocky/spikehog/layout"
)

const (
	// DefaultDataDir is the data volume the panel and Blocky share; EnvDataDir overrides it.
	DefaultDataDir = layout.DataDir
	EnvDataDir     = "SPIKEHOG_DATA_DIR"

	AllowFile = "allowlist.txt"
	DenyFile  = "denylist.txt"
	// ProfilesFile maps devices (MAC or IP address) to a profile: "kids 3c:28:6d:11:22:b0", and kids devices
	// to their schedules (RenderProfiles).
	ProfilesFile = "profiles.txt"
	// AppliedFile holds the Version of the rules the resolver uses right now.
	AppliedFile = ".applied"

	// ProfileKids is the profile of children's devices: the KidsClient groups and safe search.
	ProfileKids = "kids"
	// KidsClient is the client name the resolver adds to a kids device's queries; config.yml's
	// clientGroupsBlock gives this name its groups.
	KidsClient = "spikehog-kids"

	// ProfileQuarantine is the profile of a device the user has not approved yet, while quarantine is on: it
	// gets the KidsClient groups without safe search (QuarantineFilter), or no answers (QuarantineBlock).
	ProfileQuarantine = "quarantine"
	QuarantineFilter  = "filter"
	QuarantineBlock   = "block"

	// ProfileIoT is the profile of a device that may reach the domains on its own list and nothing else.
	ProfileIoT = "iot"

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

// ProfileEntry assigns a profile to a client, given as a MAC address or an IP address. ID names the
// device: its schedule and categories in ProfilesDoc are under it.
type ProfileEntry struct {
	Profile, Client string
	ID              string
}

// ProfilesDoc is the content of the profiles file. Ids are short tokens without spaces (the panel's
// device ids).
type ProfilesDoc struct {
	Entries   []ProfileEntry
	Schedules map[string]Schedule
	// Categories are the extra list groups of a kids device, as names CategoryClient takes.
	Categories map[string][]string
	// Quarantine is QuarantineFilter or QuarantineBlock while quarantine is on, else "". Every client
	// but those in Known is then quarantined, from its first query on.
	Quarantine string
	Known      []KnownClient
	// IoT are the domains an iot device may reach, by device id ("example.com" or "*.example.com").
	IoT map[string][]string
	// Paused are the clients that get no answers until a time, whatever their profile: a device's MAC
	// address and its addresses.
	Paused map[string]time.Time
}

// KnownClient is a client quarantine leaves alone: a MAC address, or an IP address with the MAC address of
// the device seen at it ("" when it has none).
type KnownClient struct {
	Client, MAC string
}

// CategoryClient is the client name the resolver adds to the queries of a kids device with category: the
// panel's settings give it the category's list group in clientGroupsBlock.
func CategoryClient(category string) string {
	return KidsClient + "-" + category
}

// RenderProfiles writes the profiles file under a header:
//
//	kids <client> [<id>]
//	schedule <id> <days> <HH:MM>-<HH:MM>      one line per blocked window
//	allow <id> <domain>                        reachable inside a blocked window
//	override <id> <mode> <Unix seconds>        the mode until then
//	categories <id> <name>,<name>              extra list groups
//	quarantine <filter|block>                  quarantine is on
//	known <client> [<MAC address>]             a client quarantine leaves alone
//	iot <client> <id>                          a device that reaches its own list only
//	iotallow <id> <domain>                     on that list
//	pause <client> <Unix seconds>              no answers until then
func RenderProfiles(doc ProfilesDoc) []byte {
	var b bytes.Buffer

	b.WriteString(header)

	for _, e := range doc.Entries {
		fields := []string{e.Profile, e.Client}
		if e.ID != "" {
			fields = append(fields, e.ID)
		}

		writeLine(&b, fields...)
	}

	for _, id := range slices.Sorted(maps.Keys(doc.Categories)) {
		if cats := doc.Categories[id]; len(cats) > 0 {
			writeLine(&b, lineCategories, id, strings.Join(cats, ","))
		}
	}

	for _, id := range slices.Sorted(maps.Keys(doc.Schedules)) {
		s := doc.Schedules[id]

		for _, w := range s.Blocked {
			writeLine(&b, lineSchedule, id, w.String())
		}

		for _, d := range s.Allow {
			writeLine(&b, lineAllow, id, d)
		}

		if o := s.Override; o != nil {
			writeLine(&b, lineOverride, id, o.Mode, strconv.FormatInt(o.Until.Unix(), 10))
		}
	}

	for _, id := range slices.Sorted(maps.Keys(doc.IoT)) {
		for _, d := range doc.IoT[id] {
			writeLine(&b, lineIoTAllow, id, d)
		}
	}

	for _, client := range slices.Sorted(maps.Keys(doc.Paused)) {
		writeLine(&b, linePause, client, strconv.FormatInt(doc.Paused[client].Unix(), 10))
	}

	if doc.Quarantine != "" {
		writeLine(&b, lineQuarantine, doc.Quarantine)

		for _, k := range doc.Known {
			if k.MAC == "" {
				writeLine(&b, lineKnown, k.Client)
			} else {
				writeLine(&b, lineKnown, k.Client, k.MAC)
			}
		}
	}

	return b.Bytes()
}

const (
	lineSchedule   = "schedule"
	lineAllow      = "allow"
	lineOverride   = "override"
	lineCategories = "categories"
	lineQuarantine = "quarantine"
	lineKnown      = "known"
	lineIoTAllow   = "iotallow"
	linePause      = "pause"
)

func writeLine(b *bytes.Buffer, fields ...string) {
	b.WriteString(strings.Join(fields, " "))
	b.WriteByte('\n')
}

// Profiles is a parsed profiles file.
type Profiles struct {
	byClient   map[string]clientLine
	schedules  map[string]*compiled
	categories map[string][]string
	quarantine string
	known      map[string]string // client → the MAC address of the device at an IP address
	iot        map[string]*Set   // iot device id → its list
	iotLines   map[string][]string
	paused     map[string]time.Time // client → the end of its pause
}

type clientLine struct {
	profile, id string
}

// ParseProfiles reads the lines RenderProfiles writes; clients are normalized like neigh.Table keys. A
// line it cannot read is skipped, so one bad line costs one rule, not the file.
func ParseProfiles(data []byte) Profiles {
	p := Profiles{
		byClient: map[string]clientLine{}, schedules: map[string]*compiled{}, categories: map[string][]string{},
		known: map[string]string{}, iot: map[string]*Set{}, iotLines: map[string][]string{},
		paused: map[string]time.Time{},
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		p.parseLine(strings.Fields(line))
	}

	for _, s := range p.schedules {
		s.allow = Parse([]byte(strings.Join(s.Allow, "\n")))
	}

	for id, lines := range p.iotLines {
		set := Parse([]byte(strings.Join(lines, "\n")))
		p.iot[id] = &set
	}

	p.iotLines = nil

	return p
}

func (p *Profiles) parseLine(fields []string) {
	const clientFields, withSchedule, scheduleFields, overrideFields = 2, 3, 4, 4

	if len(fields) < clientFields {
		return
	}

	kind := strings.ToLower(fields[0])

	switch {
	case kind == lineQuarantine:
		if mode := strings.ToLower(fields[1]); mode == QuarantineFilter || mode == QuarantineBlock {
			p.quarantine = mode
		}
	case kind == linePause && len(fields) == withSchedule:
		p.parsePause(fields[1], fields[2])
	case kind == lineIoTAllow && len(fields) == withSchedule:
		p.iotLines[fields[1]] = append(p.iotLines[fields[1]], fields[2])
	case kind == lineKnown && len(fields) <= withSchedule:
		p.parseKnown(fields[1], fields[2:])
	case kind == lineSchedule && len(fields) == scheduleFields:
		if w, err := ParseWindow(fields[2], fields[3]); err == nil {
			p.schedule(fields[1]).Blocked = append(p.schedule(fields[1]).Blocked, w)
		}
	case kind == lineCategories && len(fields) == withSchedule:
		p.categories[fields[1]] = slices.DeleteFunc(strings.Split(fields[2], ","), func(c string) bool {
			return !validCategory(c)
		})
	case kind == lineAllow && len(fields) == withSchedule:
		p.schedule(fields[1]).Allow = append(p.schedule(fields[1]).Allow, fields[2])
	case kind == lineOverride && len(fields) == overrideFields:
		until, err := strconv.ParseInt(fields[3], 10, 64)
		if mode := strings.ToLower(fields[2]); err == nil && (mode == ModeBlocked || mode == ProfileKids) {
			p.schedule(fields[1]).Override = &Override{Mode: mode, Until: time.Unix(until, 0)}
		}
	case len(fields) == clientFields || len(fields) == withSchedule:
		if client := normalizeClient(fields[1]); client != "" {
			cl := clientLine{profile: kind}
			if len(fields) == withSchedule {
				cl.id = fields[2]
			}

			p.byClient[client] = cl
		}
	}
}

// parsePause reads "pause <client> <Unix seconds>".
func (p *Profiles) parsePause(client, until string) {
	end, err := strconv.ParseInt(until, 10, 64)
	if client = normalizeClient(client); client != "" && err == nil {
		p.paused[client] = time.Unix(end, 0)
	}
}

// parseKnown reads "known <client> [<MAC address>]"; rest is what follows the client.
func (p *Profiles) parseKnown(client string, rest []string) {
	if client = normalizeClient(client); client == "" {
		return
	}

	mac := ""
	if len(rest) == 1 {
		mac = normalizeClient(rest[0])
	}

	p.known[client] = mac
}

func (p *Profiles) schedule(id string) *compiled {
	s, ok := p.schedules[id]
	if !ok {
		s = &compiled{}
		p.schedules[id] = s
	}

	return s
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

// Active reports whether any client can get a profile or a pause: one has it, or quarantine is on.
func (p Profiles) Active() bool {
	return len(p.byClient) > 0 || p.quarantine != "" || len(p.paused) > 0
}

// isKnown reports whether quarantine leaves a client alone. With its MAC address, that address decides, or
// an address of a device seen without one; a reused IP address does not let a new device through.
func (p Profiles) isKnown(mac, ip string) bool {
	if addr, err := netip.ParseAddr(ip); err == nil && addr.IsLoopback() {
		return true
	}

	if _, ok := p.known[mac]; ok && mac != "" {
		return true
	}

	owner, ok := p.known[ip]

	return ok && (mac == "" || owner == "" || owner == mac)
}

// For returns the profile of a client by its MAC address, else its IP address; "" means the default.
func (p Profiles) For(mac, ip string) string {
	return p.Client(mac, ip).Profile
}

// Client returns what the file says about a client by its MAC address, else its IP address. A kids client
// whose id has no schedule line is a kids client without a schedule.
func (p Profiles) Client(mac, ip string) Client {
	cl, ok := p.byClient[mac]
	if !ok || mac == "" {
		cl, ok = p.byClient[ip]
	}

	paused := p.pausedUntil(mac, ip)

	if !ok && p.quarantine != "" && !p.isKnown(mac, ip) {
		return Client{Profile: ProfileQuarantine, NoInternet: p.quarantine == QuarantineBlock, PausedUntil: paused}
	}

	c := Client{Profile: cl.profile, PausedUntil: paused}
	if cl.profile == ProfileIoT {
		c.iot = p.iot[cl.id]
		if c.iot == nil {
			c.iot = &Set{}
		}
	}

	if cl.profile == ProfileKids && cl.id != "" {
		c.schedule = p.schedules[cl.id]
		c.Categories = p.categories[cl.id]
	}

	return c
}

// pausedUntil is the later end of the pauses of the client's MAC address and IP address.
func (p Profiles) pausedUntil(mac, ip string) time.Time {
	var end time.Time

	for _, client := range []string{mac, ip} {
		if until, ok := p.paused[client]; ok && client != "" && until.After(end) {
			end = until
		}
	}

	return end
}

// validCategory: a category name is lower-case ASCII letters, so its client name stays a plain token.
func validCategory(s string) bool {
	return s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz") == ""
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
