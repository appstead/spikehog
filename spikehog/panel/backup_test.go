package panel

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// backupSource is an install with one of everything a backup keeps.
func backupSource(t *testing.T) *harness {
	t.Helper()

	h := loggedIn(t)
	h.withShippedConfig()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	h.macs.set(map[string]string{"192.168.0.10": macA})
	writeBlockyLog(t, filepath.Join(h.dataDir, "querylog.db"), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.11", "b.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	res, body := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)

	for _, d := range body["devices"].([]any) {
		dev := d.(map[string]any)
		if dev["mac"] == macA {
			res, _ = h.do(http.MethodPut, "/api/devices",
				`{"id":"`+dev["id"].(string)+`","name":"Планшет Марти","kind":"tablet","profile":"kids"}`)
			expectStatus(t, res, http.StatusOK)
		}
	}

	for _, step := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, "/api/rules", `{"domain":"ads.example","action":"block"}`, http.StatusCreated},
		{http.MethodPost, "/api/rules", `{"domain":"bank.example","action":"allow"}`, http.StatusCreated},
		{http.MethodPut, "/api/settings", `{"provider":"cloudflare","logRetentionDays":30}`, http.StatusOK},
		{http.MethodPut, "/api/preferences", `{"hideAddresses":true}`, http.StatusOK},
	} {
		res, _ := h.do(step.method, step.path, step.body)
		expectStatus(t, res, step.status)
	}

	return h
}

func TestBackupRestoresOnANewInstall(t *testing.T) {
	src := backupSource(t)

	res, _ := src.do(http.MethodGet, "/api/backup", "")
	expectStatus(t, res, http.StatusOK)
	if cd := res.header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="spikehog-backup-`) {
		t.Fatalf("Content-Disposition %q", cd)
	}
	if strings.Contains(string(res.raw), "$2a$") || strings.Contains(string(res.raw), "192.168.0.11") {
		t.Fatalf("a backup holds neither the password hash nor devices the user left alone: %s", res.raw)
	}

	dst := loggedIn(t)
	dst.withShippedConfig()

	res, body := dst.do(http.MethodPost, "/api/backup", string(res.raw))
	expectStatus(t, res, http.StatusOK)
	if body["rules"] != 2.0 || body["devices"] != 1.0 || body["settings"] != true {
		t.Fatalf("restore result: %v", body)
	}

	res, body = dst.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusOK)
	if got := ruleDomains(body); !strings.Contains(got, "ads.example:block") || !strings.Contains(got, "bank.example:allow") {
		t.Fatalf("rules after restore: %s", got)
	}

	// the device was never seen here, yet it is listed and its profile applies
	res, body = dst.do(http.MethodGet, "/api/devices", "")
	expectStatus(t, res, http.StatusOK)
	devs := body["devices"].([]any)
	if len(devs) != 1 || devs[0].(map[string]any)["name"] != "Планшет Марти" || devs[0].(map[string]any)["profile"] != "kids" {
		t.Fatalf("devices after restore: %v", devs)
	}
	profiles, err := os.ReadFile(filepath.Join(RulesPathsFor(dst.cfg).Dir, "profiles.txt"))
	if err != nil || !strings.Contains(string(profiles), macA) {
		t.Fatalf("profiles after restore: %s, %v", profiles, err)
	}

	res, body = dst.do(http.MethodGet, "/api/settings", "")
	expectStatus(t, res, http.StatusOK)
	if body["provider"] != "cloudflare" || body["logRetentionDays"] != 30.0 {
		t.Fatalf("settings after restore: %v", body)
	}

	if prefs, err := dst.srvPrefs().Get(); err != nil || !prefs.HideAddresses {
		t.Fatalf("preferences after restore: %+v, %v", prefs, err)
	}

	// restoring the same backup again changes nothing, so the DNS server does not restart
	res, _ = src.do(http.MethodGet, "/api/backup", "")
	res, body = dst.do(http.MethodPost, "/api/backup", string(res.raw))
	expectStatus(t, res, http.StatusOK)
	if body["settings"] != false {
		t.Fatalf("the same settings again: %v", body)
	}
}

func (h *harness) srvPrefs() *preferencesStore {
	return newPreferencesStore(h.cfg.PanelDir())
}

func ruleDomains(body map[string]any) string {
	var out []string
	for _, r := range body["rules"].([]any) {
		rule := r.(map[string]any)
		if rule["source"] == "panel" {
			out = append(out, rule["domain"].(string)+":"+rule["action"].(string))
		}
	}

	return strings.Join(out, ",")
}

func TestRestoreRefusesABadBackupAndChangesNothing(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	res, _ := h.do(http.MethodPost, "/api/rules", `{"domain":"keep.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)

	valid := func(edit func(b map[string]any)) string {
		b := map[string]any{
			"format": "spikehog-backup", "version": 1,
			"rules":    []any{map[string]any{"domain": "new.example", "action": "block"}},
			"devices":  []any{map[string]any{"mac": macB, "name": "TV"}},
			"settings": map[string]any{"provider": "google"},
		}
		edit(b)

		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}

		return string(raw)
	}

	for name, tc := range map[string]struct {
		body, code string
		status     int
	}{
		"not json":      {`{"format":`, codeBadBackup, http.StatusUnprocessableEntity},
		"unknown field": {valid(func(b map[string]any) { b["password"] = "x" }), codeBadBackup, http.StatusUnprocessableEntity},
		"other format":  {valid(func(b map[string]any) { b["format"] = "pihole" }), codeBadBackup, http.StatusUnprocessableEntity},
		"newer version": {valid(func(b map[string]any) { b["version"] = backupVersion + 1 }), codeBadBackup, http.StatusUnprocessableEntity},
		"bad domain":    {valid(func(b map[string]any) { b["rules"] = []any{map[string]any{"domain": "com", "action": "block"}} }), codeBadBackup, http.StatusUnprocessableEntity},
		"twice": {valid(func(b map[string]any) {
			b["rules"] = []any{map[string]any{"domain": "a.example", "action": "block"}, map[string]any{"domain": "A.example", "action": "allow"}}
		}), codeBadBackup, http.StatusUnprocessableEntity},
		"bad mac":      {valid(func(b map[string]any) { b["devices"] = []any{map[string]any{"mac": "zz", "name": "TV"}} }), codeBadBackup, http.StatusUnprocessableEntity},
		"no address":   {valid(func(b map[string]any) { b["devices"] = []any{map[string]any{"name": "TV"}} }), codeBadBackup, http.StatusUnprocessableEntity},
		"bad profile":  {valid(func(b map[string]any) { b["devices"] = []any{map[string]any{"mac": macB, "profile": "admin"}} }), codeBadBackup, http.StatusUnprocessableEntity},
		"bad provider": {valid(func(b map[string]any) { b["settings"] = map[string]any{"provider": "nope"} }), codeBadSettings, http.StatusUnprocessableEntity},
		"bad upstream": {valid(func(b map[string]any) {
			b["settings"] = map[string]any{"provider": "custom", "servers": []string{"ftp://x"}}
		}), codeBadUpstream, http.StatusUnprocessableEntity},
		"too large": {`{"format":"` + strings.Repeat("x", maxBackupBytes) + `"}`, "too_large", http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			res, body := h.do(http.MethodPost, "/api/backup", tc.body)
			expectStatus(t, res, tc.status)
			if body["error"] != tc.code {
				t.Fatalf("error %v, want %s", body, tc.code)
			}

			res, body = h.do(http.MethodGet, "/api/rules", "")
			expectStatus(t, res, http.StatusOK)
			if got := ruleDomains(body); got != "keep.example:block" {
				t.Fatalf("rules changed: %s", got)
			}

			res, body = h.do(http.MethodGet, "/api/devices", "")
			expectStatus(t, res, http.StatusOK)
			if len(body["devices"].([]any)) != 0 {
				t.Fatalf("devices changed: %v", body["devices"])
			}

			if _, err := os.Stat(h.settingsPaths().Settings()); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("settings written")
			}
		})
	}
}

func TestRulesReplace(t *testing.T) {
	r, err := LoadRules(RulesPaths{Dir: t.TempDir(), State: filepath.Join(t.TempDir(), "rules.json")}, rulefile.ProfilesDoc{})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := r.Set("old.example", ActionBlock); err != nil {
		t.Fatal(err)
	}

	err = r.Replace([]Rule{{Domain: "a.example", Action: ActionBlock}, {Domain: "A.example.", Action: ActionAllow}})
	if !errors.Is(err, ErrBadDomain) {
		t.Fatalf("a domain twice: %v", err)
	}
	if got := r.Stored(); len(got) != 1 || got[0].Domain != "old.example" {
		t.Fatalf("a refused replace changes nothing: %v", got)
	}

	added := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := r.Replace([]Rule{{Domain: "New.Example", Action: ActionAllow, AddedAt: added}}); err != nil {
		t.Fatal(err)
	}
	if got := r.Stored(); len(got) != 1 || got[0].Domain != "new.example" || !got[0].AddedAt.Equal(added) {
		t.Fatalf("replaced: %v", got)
	}
}

func TestDevicesImport(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d,
		Sighting{IP: "192.168.0.10", MAC: macA, First: t0, Last: t0},
		Sighting{IP: "192.168.0.20", First: t0, Last: t0},
	)

	added, err := d.Import([]BackupDevice{
		{MAC: strings.ToUpper(macA), Name: "Ноутбук", Kind: KindLaptop},
		{Addresses: map[string]time.Time{"192.168.0.20": t0}, Profile: ProfileKids},
		{MAC: macB, Addresses: map[string]time.Time{"::ffff:192.168.0.30": t0}, Name: "TV", LastSeen: t0},
	}, importOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if added != 1 {
		t.Fatalf("added: got %d, want the TV alone", added)
	}

	devs, _ := d.Snapshot()
	if len(devs) != 3 {
		t.Fatalf("two matched, one added: %+v", devs)
	}

	for _, dev := range devs {
		switch {
		case dev.MAC == macA && dev.Name == "Ноутбук" && dev.Kind == KindLaptop:
		case dev.MAC == "" && dev.profile() == ProfileKids:
		case dev.MAC == macB && dev.Name == "TV" && dev.IP() == "192.168.0.30" && dev.LastSeen.Equal(t0):
		default:
			t.Fatalf("unexpected device %+v", dev)
		}
	}

	if _, err := d.Import([]BackupDevice{{MAC: macB, Name: "x"}, {Name: "no address"}}, importOptions{}); !errors.Is(err, ErrBadDeviceAddress) {
		t.Fatalf("invalid device: %v", err)
	}
	if got := d.Customized(); len(got) != 3 || got[1].Name != "TV" || got[1].FirstSeen != t0 {
		t.Fatalf("a refused import changes nothing: %+v", got)
	}
}

func TestARestoredLanguageMustBeOneThePanelSpeaks(t *testing.T) {
	h := loggedIn(t)
	if err := h.ops.prefs.Set(Preferences{Language: LangEN}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ restored, want string }{{"xx", LangEN}, {LangUK, LangUK}} {
		if err := h.ops.restorePreferences(&Preferences{Language: c.restored}); err != nil {
			t.Fatal(err)
		}

		if prefs, _ := h.ops.prefs.Get(); prefs.Language != c.want {
			t.Fatalf("restored %q: language %q, want %q", c.restored, prefs.Language, c.want)
		}
	}
}
