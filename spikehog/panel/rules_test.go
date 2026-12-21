package panel

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

func TestNormalizeDomain(t *testing.T) {
	ok := map[string]string{
		"Example.COM":                       "example.com",
		"  ads.example.com.  ":              "ads.example.com",
		"*.Tracker.example":                 "*.tracker.example",
		"https://Shop.example.com/cart?x=1": "shop.example.com",
		"приклад.укр":                       "xn--80aikifvh.xn--j1amh",
		"_dmarc.example.com":                "_dmarc.example.com",
		"example.co.uk":                     "example.co.uk",
	}
	for in, want := range ok {
		if got, err := NormalizeDomain(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}

	bad := map[string]error{
		"":                                       ErrBadDomain,
		"localhost":                              ErrTooBroad,
		"192.168.0.1":                            ErrBadDomain,
		"*.10.0.0.1":                             ErrBadDomain,
		"ex ample.com":                           ErrBadDomain,
		"-bad.example.com":                       ErrBadDomain,
		"a..example.com":                         ErrBadDomain,
		"/^ads?\\./":                             ErrBadDomain,
		strings.Repeat("a", 64) + ".example.com": ErrBadDomain,
		"com":                                    ErrTooBroad,
		"*.com":                                  ErrTooBroad,
		"co.uk":                                  ErrTooBroad,
		"*.github.io":                            ErrTooBroad,
	}
	for in, want := range bad {
		if got, err := NormalizeDomain(in); !errors.Is(err, want) {
			t.Errorf("%q: got %q, %v; want %v", in, got, err, want)
		}
	}
}

func testRules(t *testing.T) (*Rules, RulesPaths) {
	t.Helper()

	dir := t.TempDir()
	paths := RulesPathsFor(Config{DataDir: filepath.Join(dir, "data"), ConfigDir: filepath.Join(dir, "config")})

	r, err := LoadRules(paths, rulefile.ProfilesDoc{})
	if err != nil {
		t.Fatal(err)
	}

	return r, paths
}

func ruleLines(t *testing.T, path string) []string {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var out []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}

	return out
}

func allowFile(p RulesPaths) string { return filepath.Join(p.Dir, rulefile.AllowFile) }
func denyFile(p RulesPaths) string  { return filepath.Join(p.Dir, rulefile.DenyFile) }

func TestRulesDomainIsOnOneListOnly(t *testing.T) {
	r, paths := testRules(t)

	_, replaced, created, err := r.Set("ads.example.com", ActionBlock)
	if err != nil || replaced != "" || !created {
		t.Fatalf("block: %q %v %v", replaced, created, err)
	}

	_, _, created, err = r.Set("ADS.example.com.", ActionBlock)
	if err != nil || created {
		t.Fatalf("the same rule again must be a no-op: %v %v", created, err)
	}

	_, replaced, created, err = r.Set("ads.example.com", ActionAllow)
	if err != nil || replaced != ActionBlock || !created {
		t.Fatalf("allow: %q %v %v", replaced, created, err)
	}

	if got := ruleLines(t, denyFile(paths)); len(got) != 0 {
		t.Fatalf("deny file: %v", got)
	}
	if got := ruleLines(t, allowFile(paths)); !slices.Equal(got, []string{"ads.example.com"}) {
		t.Fatalf("allow file: %v", got)
	}
}

func TestRulesSurviveARestart(t *testing.T) {
	r, paths := testRules(t)
	r.now = func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) }

	for _, d := range []string{"b.example", "*.a.example"} {
		if _, _, _, err := r.Set(d, ActionBlock); err != nil {
			t.Fatal(err)
		}
	}

	again, err := LoadRules(paths, rulefile.ProfilesDoc{})
	if err != nil {
		t.Fatal(err)
	}

	list, err := again.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Domain != "*.a.example" || !list[0].AddedAt.Equal(r.now()) {
		t.Fatalf("got %+v", list)
	}
	if got := ruleLines(t, denyFile(paths)); !slices.Equal(got, []string{"*.a.example", "b.example"}) {
		t.Fatalf("deny file: %v", got)
	}
}

func TestLoadRulesRewritesMissingOrEditedFiles(t *testing.T) {
	r, paths := testRules(t)
	if _, _, _, err := r.Set("kept.example", ActionBlock); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(denyFile(paths), []byte("hand.example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(allowFile(paths)); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadRules(paths, rulefile.ProfilesDoc{}); err != nil {
		t.Fatal(err)
	}

	if got := ruleLines(t, denyFile(paths)); !slices.Equal(got, []string{"kept.example"}) {
		t.Fatalf("an edited rule file must be rewritten from rules.json: %v", got)
	}
	if _, err := os.Stat(allowFile(paths)); err != nil {
		t.Fatalf("a missing rule file must be written: %v", err)
	}
}

func TestRulesAppliedFollowsTheResolversMarker(t *testing.T) {
	r, paths := testRules(t)

	if ok, _ := r.Applied(); ok {
		t.Fatal("nothing has reported the rules as applied yet")
	}

	markApplied(t, paths.Dir)
	if ok, err := r.Applied(); !ok || err != nil {
		t.Fatalf("got %v %v", ok, err)
	}

	if _, _, _, err := r.Set("new.example", ActionBlock); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.Applied(); ok {
		t.Fatal("a change is not applied until the resolver reports its version")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if r.WaitApplied(ctx) {
		t.Fatal("WaitApplied must give up with its context")
	}
}

func TestRulesFromConfigFilesAreListedButReadOnly(t *testing.T) {
	r, paths := testRules(t)

	if err := os.MkdirAll(filepath.Dir(paths.ConfigAllow), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "# comment\nKeep.example # inline comment\n\n/regex/\n*.cdn.example\n"
	if err := os.WriteFile(paths.ConfigAllow, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	list, err := r.List()
	if err != nil {
		t.Fatal(err)
	}

	want := []Rule{
		{Domain: "keep.example", Action: ActionAllow, Source: SourceFile},
		{Domain: "*.cdn.example", Action: ActionAllow, Source: SourceFile},
	}
	if !slices.Equal(list, want) {
		t.Fatalf("got %+v", list)
	}

	if err := r.Remove("keep.example", ActionAllow); !errors.Is(err, ErrReadOnlyRule) {
		t.Fatalf("got %v", err)
	}
	if err := r.Remove("other.example", ActionAllow); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestRulesAreBounded(t *testing.T) {
	r, _ := testRules(t)
	r.max = 2

	for _, d := range []string{"a.example", "b.example"} {
		if _, _, _, err := r.Set(d, ActionBlock); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, _, err := r.Set("c.example", ActionBlock); !errors.Is(err, ErrTooManyRules) {
		t.Fatalf("got %v", err)
	}

	// moving an existing domain to the other list adds nothing
	if _, _, _, err := r.Set("a.example", ActionAllow); err != nil {
		t.Fatal(err)
	}
}

// markApplied does what rulesresolver does after loading the rule files: record their version.
func markApplied(t *testing.T, dir string) {
	t.Helper()

	read := func(name string) []byte {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}

		return raw
	}

	if err := rulefile.WriteApplied(dir, rulefile.Version(read(rulefile.AllowFile), read(rulefile.DenyFile),
		read(rulefile.ProfilesFile))); err != nil {
		t.Fatal(err)
	}
}

// fakeResolver applies rule changes the way Blocky does, until the test ends.
func fakeResolver(t *testing.T, dir string) {
	t.Helper()

	stop := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)

		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				markApplied(t, dir)
			}
		}
	}()

	t.Cleanup(func() { close(stop); <-done })
}

func TestRulesEndpoints(t *testing.T) {
	h := newHarness(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	res, _ := h.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusUnauthorized)

	res, _ = h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodPost, "/api/rules", `{"domain":"https://Ads.Example.com/x","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)
	if body["applied"] != true || body["rule"].(map[string]any)["domain"] != "ads.example.com" {
		t.Fatalf("got %v", body)
	}

	res, _ = h.do(http.MethodPost, "/api/rules", `{"domain":"ads.example.com","action":"block"}`)
	expectStatus(t, res, http.StatusOK)

	res, body = h.do(http.MethodPost, "/api/rules", `{"domain":"ads.example.com","action":"allow"}`)
	expectStatus(t, res, http.StatusCreated)
	if body["replaced"] != "block" {
		t.Fatalf("the UI needs the old action to undo: %v", body)
	}

	res, body = h.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusOK)
	if rules := body["rules"].([]any); len(rules) != 1 || body["applying"] != false {
		t.Fatalf("got %v", body)
	}

	res, _ = h.do(http.MethodDelete, "/api/rules", `{"domain":"ads.example.com","action":"allow"}`)
	expectStatus(t, res, http.StatusOK)

	res, body = h.do(http.MethodDelete, "/api/rules", `{"domain":"ads.example.com","action":"allow"}`)
	expectStatus(t, res, http.StatusNotFound)
	if body["error"] != "rule_not_found" {
		t.Fatalf("got %v", body)
	}

	for in, code := range map[string]string{
		`{"domain":"com","action":"block"}`:       "too_broad",
		`{"domain":"10.0.0.1","action":"block"}`:  "bad_domain",
		`{"domain":"a.example","action":"maybe"}`: "bad_action",
	} {
		res, body := h.do(http.MethodPost, "/api/rules", in)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != code {
			t.Fatalf("%s: got %v", in, body)
		}
	}
}

func TestRuleSavedWhileBlockyIsDown(t *testing.T) {
	h := newHarness(t) // no resolver reports anything

	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodPost, "/api/rules", `{"domain":"ads.example.com","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)
	if body["applied"] != false {
		t.Fatalf("got %v", body)
	}

	res, body = h.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusOK)
	if body["applying"] != true || len(body["rules"].([]any)) != 1 {
		t.Fatalf("got %v", body)
	}
	if got := ruleLines(t, denyFile(RulesPathsFor(h.cfg))); !slices.Equal(got, []string{"ads.example.com"}) {
		t.Fatalf("deny file: %v", got)
	}
}

func TestRuleChangesSayHowLongDevicesMayCache(t *testing.T) {
	h := newHarness(t)
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	config := "blocking:\n  blockTTL: 1m\ncaching:\n  minTime: 5m\n  maxTime: 15m\n"
	if err := os.WriteFile(filepath.Join(h.cfg.ConfigDir, "config.yml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	cases := []struct {
		method, body string
		want         float64
	}{
		// blocking: devices may keep the real answer, at most caching.maxTime
		{http.MethodPost, `{"domain":"a.example","action":"block"}`, 15 * 60},
		// unblocking (removing the block): devices may keep the blocked answer for blockTTL
		{http.MethodDelete, `{"domain":"a.example","action":"block"}`, 60},
		{http.MethodPost, `{"domain":"b.example","action":"allow"}`, 60},
		// removing an allow lets the lists block the domain again
		{http.MethodDelete, `{"domain":"b.example","action":"allow"}`, 15 * 60},
	}
	for _, c := range cases {
		_, body := h.do(c.method, "/api/rules", c.body)
		if body["devicesMayCacheSec"] != c.want {
			t.Fatalf("%s %s: got %v, want %v", c.method, c.body, body["devicesMayCacheSec"], c.want)
		}
	}
}

func TestReadCacheTimes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	if got, err := ReadCacheTimes(path); err != nil || got != (CacheTimes{Blocked: defaultBlockTTL}) {
		t.Fatalf("missing config means Blocky's defaults: %+v %v", got, err)
	}

	cases := map[string]CacheTimes{
		"blocking: {blockTTL: 30s}\ncaching: {maxTime: 2h}\n": {Blocked: 30 * time.Second, Resolved: 2 * time.Hour},
		"blocking: {blockTTL: 5}\n":                           {Blocked: 5 * time.Minute}, // bare number: minutes
		"caching: {maxTime: -1}\n":                            {Blocked: defaultBlockTTL},
	}
	for content, want := range cases {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadCacheTimes(path); err != nil || got != want {
			t.Errorf("%q: got %+v %v, want %+v", content, got, err, want)
		}
	}

	if err := os.WriteFile(path, []byte("blocking: {blockTTL: soon}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCacheTimes(path); err == nil {
		t.Fatal("an invalid duration is an error")
	}
}

func TestAFailedRuleChangeLeavesNoTrace(t *testing.T) {
	r, paths := testRules(t)
	if _, _, _, err := r.Set("moved.example", ActionBlock); err != nil {
		t.Fatal(err)
	}

	// the deny file cannot be replaced: a directory stands where it should be
	if err := os.Remove(denyFile(paths)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(denyFile(paths), 0o700); err != nil {
		t.Fatal(err)
	}

	// a move writes both files, so the allow file may be written before the deny file fails
	if _, _, _, err := r.Set("moved.example", ActionAllow); err == nil {
		t.Fatal("Set must fail when a rule file cannot be written")
	}

	wantOld := func(where string, rules []Rule) {
		t.Helper()

		if len(rules) != 1 || rules[0].Domain != "moved.example" || rules[0].Action != ActionBlock {
			t.Fatalf("%s: got %+v, want moved.example still blocked", where, rules)
		}
	}

	list, err := r.List()
	if err != nil {
		t.Fatal(err)
	}
	wantOld("List", list)

	if got := ruleLines(t, allowFile(paths)); len(got) != 0 {
		t.Fatalf("the allow file keeps a change that failed: %v", got)
	}

	if err := os.Remove(denyFile(paths)); err != nil {
		t.Fatal(err)
	}

	again, err := LoadRules(paths, rulefile.ProfilesDoc{})
	if err != nil {
		t.Fatal(err)
	}
	wantOld("rules.json after a restart", again.Stored())

	if got := ruleLines(t, denyFile(paths)); !slices.Equal(got, []string{"moved.example"}) {
		t.Fatalf("deny file after a restart: %v", got)
	}
}
