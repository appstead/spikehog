package panel

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func backupNames(t *testing.T, nb *nightlyBackups) []string {
	t.Helper()

	names, err := nb.names()
	if err != nil {
		t.Fatal(err)
	}

	return names
}

func TestTheNightlyBackupIsWrittenOnceADayFromThreeOClock(t *testing.T) {
	h := loggedIn(t)
	night := time.Date(2026, 12, 21, 2, 59, 0, 0, time.Local)

	h.ops.backupRound(night)
	if names := backupNames(t, h.ops.nightly); len(names) != 0 {
		t.Fatalf("before 03:00: %v", names)
	}

	h.ops.backupRound(night.Add(time.Minute))
	h.ops.backupRound(night.Add(5 * time.Hour))

	names := backupNames(t, h.ops.nightly)
	if !slices.Equal(names, []string{"spikehog-backup-2026-12-21.json"}) {
		t.Fatalf("names: %v", names)
	}

	path := filepath.Join(h.cfg.PanelDir(), "backups", names[0])
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != secretFileMode {
		t.Fatalf("mode %v", info.Mode().Perm())
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var b backupFile
	if err := json.Unmarshal(raw, &b); err != nil || checkBackup(b) != nil {
		t.Fatalf("not a backup the panel restores: %v\n%s", err, raw)
	}
}

func TestTheEighthNightlyBackupRemovesTheOldest(t *testing.T) {
	h := loggedIn(t)
	day := time.Date(2026, 12, 14, 3, 0, 0, 0, time.Local)

	for i := range nightlyBackupKeep + 1 {
		h.ops.backupRound(day.AddDate(0, 0, i))
	}

	names := backupNames(t, h.ops.nightly)
	if len(names) != nightlyBackupKeep || names[0] != "spikehog-backup-2026-12-21.json" ||
		names[len(names)-1] != "spikehog-backup-2026-12-15.json" {
		t.Fatalf("names: %v", names)
	}

	// a file the panel did not write stays
	other := filepath.Join(h.cfg.PanelDir(), "backups", "notes.txt")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.ops.backupRound(day.AddDate(0, 0, nightlyBackupKeep+1))
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("another file was removed: %v", err)
	}
}

func TestANightlyBackupIsListedAndRestores(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	res, _ := h.do(http.MethodPost, "/api/rules", `{"domain":"keep.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)
	h.ops.backupRound(time.Date(2026, 12, 21, 3, 0, 0, 0, time.Local))

	res, body := h.do(http.MethodGet, "/api/backup/nightly", "")
	expectStatus(t, res, http.StatusOK)
	list, _ := body["backups"].([]any)
	if len(list) != 1 {
		t.Fatalf("backups: %s", res.raw)
	}
	item, _ := list[0].(map[string]any)
	if item["name"] != "spikehog-backup-2026-12-21.json" || item["size"].(float64) <= 0 || item["created"] == "" {
		t.Fatalf("backup: %v", item)
	}

	res, _ = h.do(http.MethodDelete, "/api/rules", `{"domain":"keep.example","action":"block"}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = h.do(http.MethodGet, "/api/backup/nightly/file?name=spikehog-backup-2026-12-21.json", "")
	expectStatus(t, res, http.StatusOK)
	if cd := res.header.Get("Content-Disposition"); cd != `attachment; filename="spikehog-backup-2026-12-21.json"` {
		t.Fatalf("Content-Disposition: %q", cd)
	}

	res, _ = h.do(http.MethodPost, "/api/backup", string(res.raw))
	expectStatus(t, res, http.StatusOK)

	if rules := h.ops.rules.Stored(); len(rules) != 1 || rules[0].Domain != "keep.example" {
		t.Fatalf("rules after the restore: %v", rules)
	}
}

func TestOnlyNightlyBackupsCanBeRead(t *testing.T) {
	h := loggedIn(t)
	h.ops.backupRound(time.Date(2026, 12, 21, 3, 0, 0, 0, time.Local))

	for _, name := range []string{
		"", "../auth.json", "spikehog-backup-2026-12-21.json/..", "..%2Fauth.json",
		"spikehog-backup-2026-12-20.json", "spikehog-backup-latest.json",
	} {
		res, body := h.do(http.MethodGet, "/api/backup/nightly/file?name="+name, "")
		expectStatus(t, res, http.StatusNotFound)
		if body["error"] != "no_backup" {
			t.Fatalf("%q: %s", name, res.raw)
		}
	}
}

func TestANightlyBackupThatFailsIsTriedAgainTheNextDay(t *testing.T) {
	h := loggedIn(t)
	dir := filepath.Join(h.cfg.PanelDir(), "backups")
	// a file where the directory goes: every write fails
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	day := time.Date(2026, 12, 21, 3, 0, 0, 0, time.Local)
	h.ops.backupRound(day)
	h.ops.backupRound(day.Add(time.Hour))

	if got := strings.Count(h.logs.String(), "the nightly backup is not written"); got != 1 {
		t.Fatalf("logged %d times, want once a day", got)
	}

	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	h.ops.backupRound(day.Add(2 * time.Hour))
	if names := backupNames(t, h.ops.nightly); len(names) != 0 {
		t.Fatalf("tried again the same day: %v", names)
	}

	h.ops.backupRound(day.AddDate(0, 0, 1))
	if names := backupNames(t, h.ops.nightly); len(names) != 1 {
		t.Fatalf("not tried the next day: %v", names)
	}
}
