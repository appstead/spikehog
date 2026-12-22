package panel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// RuleAction says what a rule does with a domain.
type RuleAction string

const (
	ActionAllow RuleAction = "allow"
	ActionBlock RuleAction = "block"
)

// RuleSource says where a rule comes from: the panel (editable) or a hand-edited file in config/.
type RuleSource string

const (
	SourcePanel RuleSource = "panel"
	SourceFile  RuleSource = "file"
)

// Rule is one allow or block entry. Domain is "example.com" or "*.example.com" (the domain and its
// subdomains), lower-case ASCII.
type Rule struct {
	Domain  string     `json:"domain"`
	Action  RuleAction `json:"action"`
	Source  RuleSource `json:"source"`
	AddedAt time.Time  `json:"addedAt,omitzero"`
}

const (
	maxRules         = 10_000
	maxDomainLen     = 253
	maxLabelLen      = 63
	wildcardPrefix   = "*."
	rulesFileVersion = 1
	// Blocky's container reads the rule files; they hold no secrets.
	ruleFileMode = 0o644
)

var (
	ErrBadDomain     = errors.New("not a valid domain name")
	ErrTooBroad      = errors.New("a public suffix such as com or co.uk would match far too much")
	ErrTooManyRules  = fmt.Errorf("at most %d rules", maxRules)
	ErrRuleNotFound  = errors.New("no such rule")
	ErrReadOnlyRule  = errors.New("the rule comes from a file in config/; edit the file instead")
	errUnknownAction = errors.New("unknown action")
)

// RulesPaths locates the files rules live in.
type RulesPaths struct {
	// State is the panel's own record of its rules, with metadata (rules.json).
	State string
	// Dir holds the rule files rendered from State, which Blocky's rulesresolver applies
	// (spikehog/rulefile describes them).
	Dir string
	// ConfigAllow and ConfigDeny are the hand-edited files; the panel only reads them.
	ConfigAllow, ConfigDeny string
	// BlockyConfig is Blocky's config.yml, read for the TTLs devices cache answers with.
	BlockyConfig string
}

type rulesFile struct {
	Version int          `json:"version"`
	Rules   []storedRule `json:"rules"`
}

type storedRule struct {
	Domain  string     `json:"domain"`
	Action  RuleAction `json:"action"`
	AddedAt time.Time  `json:"addedAt"`
}

// Rules keeps the panel's allow and block rules. A domain is in at most one of the two lists.
type Rules struct {
	paths RulesPaths
	now   func() time.Time
	max   int

	mu    sync.Mutex
	rules map[string]storedRule // by domain
	// profiles is the profiles file's content; Devices owns the profiles and sets it with SetProfiles
	profiles []byte
	// version of the rule files on disk (rulefile.Version); the resolver reports the one it uses
	version string
}

// LoadRules reads the panel's rules and renders the rule files from them.
func LoadRules(paths RulesPaths, profiles rulefile.ProfilesDoc) (*Rules, error) {
	r := &Rules{
		paths: paths, now: time.Now, max: maxRules, rules: map[string]storedRule{},
		profiles: rulefile.RenderProfiles(profiles),
	}

	raw, err := os.ReadFile(paths.State)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", paths.State, err)
	default:
		var f rulesFile
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, fmt.Errorf("parse %s: %w", paths.State, err)
		}

		for _, sr := range f.Rules {
			r.rules[sr.Domain] = sr
		}
	}

	if err := r.render(); err != nil {
		return nil, err
	}

	return r, nil
}

// List returns the panel's rules, newest first, then the read-only rules from config/.
func (r *Rules) List() ([]Rule, error) {
	r.mu.Lock()
	out := make([]Rule, 0, len(r.rules))
	for _, sr := range r.rules {
		out = append(out, Rule{Domain: sr.Domain, Action: sr.Action, Source: SourcePanel, AddedAt: sr.AddedAt})
	}
	r.mu.Unlock()

	slices.SortFunc(out, func(a, b Rule) int {
		if c := b.AddedAt.Compare(a.AddedAt); c != 0 {
			return c
		}

		return strings.Compare(a.Domain, b.Domain)
	})

	for _, f := range []struct {
		path   string
		action RuleAction
	}{{r.paths.ConfigAllow, ActionAllow}, {r.paths.ConfigDeny, ActionBlock}} {
		domains, err := readRuleFile(f.path, r.max)
		if err != nil {
			return nil, err
		}

		for _, d := range domains {
			out = append(out, Rule{Domain: d, Action: f.action, Source: SourceFile})
		}
	}

	return out, nil
}

// Set puts domain on the action's list, taking it off the other list. replaced is the action the
// domain had before ("" if none); created is false when the rule was already there.
func (r *Rules) Set(domain string, action RuleAction) (rule Rule, replaced RuleAction, created bool, err error) {
	if action != ActionAllow && action != ActionBlock {
		return Rule{}, "", false, errUnknownAction
	}

	domain, err = NormalizeDomain(domain)
	if err != nil {
		return Rule{}, "", false, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	old, exists := r.rules[domain]
	if exists && old.Action == action {
		return Rule{Domain: domain, Action: action, Source: SourcePanel, AddedAt: old.AddedAt}, "", false, nil
	}
	if !exists && len(r.rules) >= r.max {
		return Rule{}, "", false, ErrTooManyRules
	}

	sr := storedRule{Domain: domain, Action: action, AddedAt: r.now().UTC()}
	before := maps.Clone(r.rules)
	r.rules[domain] = sr

	if err := r.saveOrRestore(before); err != nil {
		return Rule{}, "", false, err
	}

	if exists {
		replaced = old.Action
	}

	return Rule{Domain: domain, Action: action, Source: SourcePanel, AddedAt: sr.AddedAt}, replaced, true, nil
}

// Remove deletes the panel's rule for domain on the action's list.
func (r *Rules) Remove(domain string, action RuleAction) error {
	if action != ActionAllow && action != ActionBlock {
		return errUnknownAction
	}

	domain, err := NormalizeDomain(domain)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	old, ok := r.rules[domain]
	if !ok || old.Action != action {
		if r.inConfigFile(domain, action) {
			return ErrReadOnlyRule
		}

		return ErrRuleNotFound
	}

	before := maps.Clone(r.rules)
	delete(r.rules, domain)

	return r.saveOrRestore(before)
}

// Stored returns the panel's own rules (not config/'s), by domain.
func (r *Rules) Stored() []Rule {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]Rule, 0, len(r.rules))
	for _, sr := range r.rules {
		out = append(out, Rule{Domain: sr.Domain, Action: sr.Action, Source: SourcePanel, AddedAt: sr.AddedAt})
	}

	slices.SortFunc(out, func(a, b Rule) int { return strings.Compare(a.Domain, b.Domain) })

	return out
}

// Replace puts rules in place of every panel rule. Each domain is normalized and may appear once; a zero
// AddedAt becomes now. Nothing changes when a rule is invalid or the files cannot be written.
func (r *Rules) Replace(rules []Rule) error {
	if len(rules) > r.max {
		return ErrTooManyRules
	}

	next := make(map[string]storedRule, len(rules))

	for _, rule := range rules {
		if rule.Action != ActionAllow && rule.Action != ActionBlock {
			return errUnknownAction
		}

		domain, err := NormalizeDomain(rule.Domain)
		if err != nil {
			return fmt.Errorf("%q: %w", rule.Domain, err)
		}

		if _, dup := next[domain]; dup {
			return fmt.Errorf("%w: %s appears twice", ErrBadDomain, domain)
		}

		added := rule.AddedAt.UTC()
		if added.IsZero() {
			added = r.now().UTC()
		}

		next[domain] = storedRule{Domain: domain, Action: rule.Action, AddedAt: added}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	before := r.rules
	r.rules = next

	return r.saveOrRestore(before)
}

func (r *Rules) inConfigFile(domain string, action RuleAction) bool {
	path := r.paths.ConfigDeny
	if action == ActionAllow {
		path = r.paths.ConfigAllow
	}

	domains, err := readRuleFile(path, r.max)

	return err == nil && slices.Contains(domains, domain)
}

// saveOrRestore saves r.rules. When that fails it puts before back and saves that again, so that neither
// rules.json nor the rule files keep a change the caller reports as failed. Callers hold r.mu.
func (r *Rules) saveOrRestore(before map[string]storedRule) error {
	err := r.save()
	if err == nil {
		return nil
	}

	r.rules = before

	if restoreErr := r.save(); restoreErr != nil {
		return errors.Join(err, fmt.Errorf("restore the previous rules: %w", restoreErr))
	}

	return err
}

// save writes rules.json, the source of truth, then Blocky's files. Callers hold r.mu.
func (r *Rules) save() error {
	f := rulesFile{Version: rulesFileVersion, Rules: make([]storedRule, 0, len(r.rules))}
	for _, sr := range r.rules {
		f.Rules = append(f.Rules, sr)
	}

	slices.SortFunc(f.Rules, func(a, b storedRule) int { return strings.Compare(a.Domain, b.Domain) })

	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode rules: %w", err)
	}

	if err := writeFileAtomic(r.paths.State, raw, secretFileMode); err != nil {
		return err
	}

	return r.render()
}

// render writes the rule files from r.rules when their content changed, and records their version. It
// writes every file it can even when one fails, so a restore after a failure leaves none half moved.
// Callers hold r.mu (or own r, while loading).
func (r *Rules) render() error {
	content := map[RuleAction][]byte{}

	for _, action := range []RuleAction{ActionAllow, ActionBlock} {
		var domains []string
		for _, sr := range r.rules {
			if sr.Action == action {
				domains = append(domains, sr.Domain)
			}
		}

		slices.Sort(domains)
		content[action] = rulefile.Render(domains)
	}

	files := map[string][]byte{
		rulefile.AllowFile: content[ActionAllow], rulefile.DenyFile: content[ActionBlock],
		rulefile.ProfilesFile: r.profiles,
	}

	var errs []error

	for name, data := range files {
		path := filepath.Join(r.paths.Dir, name)

		if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
			continue
		}

		if err := writeFileAtomic(path, data, ruleFileMode); err != nil {
			errs = append(errs, err)
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	r.version = rulefile.Version(content[ActionAllow], content[ActionBlock], r.profiles)

	return nil
}

// SetProfiles writes the profiles file when its content changes, and reports whether it changed.
func (r *Rules) SetProfiles(doc rulefile.ProfilesDoc) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	data := rulefile.RenderProfiles(doc)
	if bytes.Equal(data, r.profiles) {
		return false, nil
	}

	old := r.profiles
	r.profiles = data

	if err := r.render(); err != nil {
		r.profiles = old

		return false, err
	}

	return true, nil
}

// ProfileClient is what the profiles file says about a client, read as rulesresolver reads it: a file
// without profiles gives every client the defaults.
func (r *Rules) ProfileClient(mac, ip string) rulefile.Client {
	r.mu.Lock()
	p := rulefile.ParseProfiles(r.profiles)
	r.mu.Unlock()

	if !p.Active() {
		return rulefile.Client{}
	}

	return p.Client(mac, ip)
}

// Applied reports whether Blocky's rulesresolver uses the current rule files.
func (r *Rules) Applied() (bool, error) {
	r.mu.Lock()
	want := r.version
	r.mu.Unlock()

	got, err := rulefile.ReadApplied(r.paths.Dir)

	return got == want, err
}

// appliedPoll is how often WaitApplied checks; the resolver itself looks for changes every second.
const appliedPoll = 50 * time.Millisecond

// WaitApplied waits until Blocky uses the current rule files, or ctx ends.
func (r *Rules) WaitApplied(ctx context.Context) bool {
	ticker := time.NewTicker(appliedPoll)
	defer ticker.Stop()

	for {
		if ok, _ := r.Applied(); ok {
			return true
		}

		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

// readRuleFile reads the domains of a hand-edited list file: one per line, # starts a comment.
// A missing file has no rules. Lines that are not plain domains (regexes, hosts-file lines) are skipped.
func readRuleFile(path string, limit int) ([]string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()

	var out []string

	sc := bufio.NewScanner(f)
	for sc.Scan() && len(out) < limit {
		line, _, _ := strings.Cut(sc.Text(), "#")

		d, err := NormalizeDomain(line)
		if err == nil {
			out = append(out, d)
		}
	}

	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return out, nil
}

// NormalizeDomain turns user input into a rule domain: lower-case ASCII (IDN as punycode), no trailing
// dot, an optional "*." prefix kept. A pasted URL is reduced to its host. IP addresses and public
// suffixes are refused.
func NormalizeDomain(input string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(input))

	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", ErrBadDomain
		}

		s = u.Hostname()
	}

	s = strings.TrimSuffix(s, ".")

	prefix := ""
	if strings.HasPrefix(s, wildcardPrefix) {
		prefix, s = wildcardPrefix, s[len(wildcardPrefix):]
	}

	if _, err := netip.ParseAddr(s); err == nil {
		return "", ErrBadDomain
	}

	ascii, err := domainProfile().ToASCII(s)
	if err != nil || !validHostname(ascii) {
		return "", ErrBadDomain
	}

	// also refuses single labels (localhost): any unknown top-level label counts as a public suffix
	if suffix, _ := publicsuffix.PublicSuffix(ascii); suffix == ascii {
		return "", ErrTooBroad
	}

	return prefix + ascii, nil
}

// domainProfile is IDNA lookup processing without STD3's letters-digits-hyphen limit, so that
// underscores pass; validHostname checks the ASCII result.
func domainProfile() *idna.Profile {
	return idna.New(idna.MapForLookup(), idna.BidiRule(), idna.StrictDomainName(false))
}

// validHostname checks DNS name syntax; underscores are allowed, as in real names like _dmarc.example.com.
func validHostname(s string) bool {
	if len(s) == 0 || len(s) > maxDomainLen {
		return false
	}

	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > maxLabelLen || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
				return false
			}
		}
	}

	return true
}

// RulesPathsFor locates the rule files for cfg.
func RulesPathsFor(cfg Config) RulesPaths {
	return RulesPaths{
		State:        filepath.Join(cfg.PanelDir(), "rules.json"),
		Dir:          rulefile.DirIn(cfg.DataDir),
		ConfigAllow:  filepath.Join(cfg.ConfigDir, "allowlist.txt"),
		ConfigDeny:   filepath.Join(cfg.ConfigDir, "denylist.txt"),
		BlockyConfig: filepath.Join(cfg.ConfigDir, "config.yml"),
	}
}
