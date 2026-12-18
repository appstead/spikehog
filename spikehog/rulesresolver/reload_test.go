package rulesresolver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/model"
	"github.com/0xERR0R/blocky/resolver"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// manualFixture never polls by itself: the test calls reload, so each poll happens exactly when it says.
func manualFixture(t *testing.T, deny string) (*fixture, *logtest.Hook) {
	t.Helper()

	logger, hook := logtest.NewNullLogger()

	f := &fixture{dir: t.TempDir(), blocking: &stub{name: "blocking"}, next: &stub{name: "after-blocking"}}
	f.enabled.Store(true)
	f.write(t, "", deny)

	f.r = newResolver(t.Context(), options{
		dir:     f.dir,
		poll:    time.Hour,
		block:   blockAnswer(config.Blocking{BlockType: "zeroIp"}),
		enabled: f.enabled.Load,
		bypass:  func() resolver.Resolver { return f.next },
		log:     logrus.NewEntry(logger),
	})
	f.r.Next(f.blocking)

	return f, hook
}

// replace swaps path for a new file the way the panel writes one: a temporary file renamed over it.
func replace(t *testing.T, path, content string) {
	t.Helper()

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) blocks(t *testing.T, name string) bool {
	t.Helper()

	return f.query(t, name).RType == model.ResponseTypeBLOCKED
}

func countLevel(hook *logtest.Hook, level logrus.Level) int {
	n := 0

	for _, e := range hook.AllEntries() {
		if e.Level == level {
			n++
		}
	}

	return n
}

func TestSameSizeRewriteWithinOneMtimeTickIsLoaded(t *testing.T) {
	f, _ := manualFixture(t, "abc.example\n")
	path := filepath.Join(f.dir, rulefile.DenyFile)

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	replace(t, path, "abd.example\n")
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}

	f.r.reload()

	if !f.blocks(t, "abd.example") || f.blocks(t, "abc.example") {
		t.Fatal("the rewritten rules must be in use after one poll")
	}
}

func TestUnreadableRuleFileIsReportedOnceAndKeepsTheRules(t *testing.T) {
	f, hook := manualFixture(t, "old.example\n")
	path := filepath.Join(f.dir, rulefile.DenyFile)

	// a directory in the file's place cannot be read, even by root
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		f.r.reload()
	}

	if n := countLevel(hook, logrus.WarnLevel); n != 1 {
		t.Errorf("%d warnings over three polls, want 1", n)
	}
	if !f.blocks(t, "old.example") {
		t.Error("the current rules must stay while the file cannot be read")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	replace(t, path, "new.example\n")
	f.r.reload()

	if !f.blocks(t, "new.example") || f.blocks(t, "old.example") {
		t.Error("the new rules must be loaded once the file can be read")
	}
	if n := countLevel(hook, logrus.InfoLevel); n != 1 {
		t.Errorf("%d info lines after the recovery, want 1", n)
	}
	if n := countLevel(hook, logrus.WarnLevel); n != 1 {
		t.Errorf("%d warnings in total, want still 1", n)
	}
}
