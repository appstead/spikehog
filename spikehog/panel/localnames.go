package panel

import (
	"fmt"
	"maps"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

const (
	// maxLocalNames bounds the mapping: a home network names its devices, not a zone.
	maxLocalNames = 100
	// defaultLocalSuffix is the suffix before the user picks one.
	defaultLocalSuffix = "lan"
)

// localSuffixes are the suffixes a local name may end in: none is ever delegated in public DNS (home.arpa,
// RFC 8375; internal, ICANN 2024; lan by long use), and checkHost and the panel's CA trust all three. .local
// is left out: it belongs to mDNS, which devices ask before DNS.
func localSuffixes() []string { return []string{"lan", "home.arpa", "internal"} }

// localLabel is one DNS label (RFC 1123): letters, digits and inner hyphens, at most 63 characters.
var localLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// LocalName is a name on the home network: Name is the label before the suffix (nas for nas.lan).
type LocalName struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// localNamesOf are the names the panel saved, and the suffix they share; defaultLocalSuffix without any.
func localNamesOf(st blockyconf.Settings) (string, []LocalName) {
	suffix := ""
	names := make([]LocalName, 0, len(st.LocalNames))

	// in name order: a hand-edited file mixing suffixes shows the same one on every read
	for _, full := range slices.Sorted(maps.Keys(st.LocalNames)) {
		for _, sfx := range localSuffixes() {
			if label, ok := strings.CutSuffix(full, "."+sfx); ok && !strings.Contains(label, ".") {
				if suffix == "" {
					suffix = sfx
				}

				names = append(names, LocalName{Name: label, Address: st.LocalNames[full]})
			}
		}
	}

	if suffix == "" {
		suffix = defaultLocalSuffix
	}

	return suffix, names
}

// localNamesChange applies a change of names, of the suffix, or of both to st. A suffix alone renames every
// saved name.
func localNamesChange(st *blockyconf.Settings, names *[]LocalName, suffix *string) error {
	if names == nil && suffix == nil {
		return nil
	}

	curSuffix, cur := localNamesOf(*st)
	if suffix != nil {
		if !slices.Contains(localSuffixes(), *suffix) {
			return fmt.Errorf("localSuffix must be one of %s", strings.Join(localSuffixes(), ", "))
		}

		curSuffix = *suffix
	}
	if names != nil {
		cur = *names
	}

	mapping, err := localMapping(cur, curSuffix)
	if err != nil {
		return err
	}

	st.LocalNames = mapping

	return nil
}

// localMapping validates names and spells them as customDNS.mapping.
func localMapping(names []LocalName, suffix string) (map[string]string, error) {
	if len(names) > maxLocalNames {
		return nil, fmt.Errorf("at most %d local names", maxLocalNames)
	}

	mapping := make(map[string]string, len(names))
	for _, n := range names {
		label := strings.ToLower(strings.TrimSpace(n.Name))
		if !localLabel.MatchString(label) {
			return nil, fmt.Errorf("local name %q: letters, digits and hyphens, up to 63", n.Name)
		}

		addr, err := netip.ParseAddr(strings.TrimSpace(n.Address))
		if err != nil || addr.Zone() != "" || !addr.IsPrivate() {
			return nil, fmt.Errorf("local name %q: %q is not a private address on the home network", label,
				n.Address)
		}

		full := label + "." + suffix
		if _, dup := mapping[full]; dup {
			return nil, fmt.Errorf("local name %q is there twice", label)
		}

		mapping[full] = addr.Unmap().String()
	}

	return mapping, nil
}

// WithOwnLocalNames adds to names the local names the panel saved that point at one of the machine's own
// addresses (names.IPs): its HTTPS certificate covers them, so https://spikehog.lan:8443 needs no warning.
func WithOwnLocalNames(cfg Config, names HostNames) HostNames {
	names.DNS = append(slices.Clone(names.DNS), ownLocalNames(cfg, names.IPs)...)

	return names
}

func ownLocalNames(cfg Config, ips []net.IP) []string {
	raw, err := blockyconf.ReadSettings(blockyconf.Paths{ConfigDir: cfg.ConfigDir, DataDir: cfg.DataDir})
	if err != nil || len(raw) == 0 {
		return nil
	}

	st, err := blockyconf.ParseSettings(raw)
	if err != nil {
		return nil
	}

	var out []string
	for full, addr := range st.LocalNames {
		ip := net.ParseIP(addr)
		if ip != nil && slices.ContainsFunc(ips, ip.Equal) {
			out = append(out, full)
		}
	}

	slices.Sort(out)

	return out
}
