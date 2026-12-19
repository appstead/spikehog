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
)

// deviceTarget is an install with one rule and the device at 192.168.0.10 (macA) seen but not named.
func deviceTarget(t *testing.T) *harness {
	t.Helper()

	h := loggedIn(t)
	h.withShippedConfig()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)

	res, _ := h.do(http.MethodPost, "/api/rules", `{"domain":"keep.example","action":"block"}`)
	expectStatus(t, res, http.StatusCreated)

	h.macs.set(map[string]string{"192.168.0.10": macA})
	writeBlockyLog(t, filepath.Join(h.dataDir, "querylog.db"), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.10", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	return h
}

func (h *harness) devicesByMAC() map[string]map[string]any {
	h.t.Helper()

	res, body := h.do(http.MethodGet, "/api/devices", "")
	expectStatus(h.t, res, http.StatusOK)

	out := map[string]map[string]any{}
	for _, d := range body["devices"].([]any) {
		dev := d.(map[string]any)
		key, _ := dev["mac"].(string)
		if key == "" {
			key = dev["ip"].(string)
		}
		out[key] = dev
	}

	return out
}

func TestDevicesFileNamesTheSameDevicesOnAnotherInstall(t *testing.T) {
	src := backupSource(t)

	res, _ := src.do(http.MethodGet, "/api/devices/export", "")
	expectStatus(t, res, http.StatusOK)
	if cd := res.header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="spikehog-devices-`) {
		t.Fatalf("Content-Disposition %q", cd)
	}

	var file map[string]any
	if err := json.Unmarshal(res.raw, &file); err != nil {
		t.Fatal(err)
	}
	if file["format"] != devicesFormat || file["rules"] != nil || file["settings"] != nil {
		t.Fatalf("a devices file holds devices alone: %s", res.raw)
	}
	if devs := file["devices"].([]any); len(devs) != 1 || devs[0].(map[string]any)["mac"] != macA {
		t.Fatalf("the device the user named, not the one left alone (192.168.0.11): %s", res.raw)
	}

	dst := deviceTarget(t)

	res, body := dst.do(http.MethodPost, "/api/devices/import", string(res.raw))
	expectStatus(t, res, http.StatusOK)
	if body["updated"] != 1.0 || body["added"] != 0.0 {
		t.Fatalf("the device seen here is found by its MAC address: %v", body)
	}

	dev := dst.devicesByMAC()[macA]
	if dev["name"] != "Планшет Марти" || dev["kind"] != "tablet" || dev["profile"] != "kids" {
		t.Fatalf("device after import: %v", dev)
	}

	profiles, err := os.ReadFile(filepath.Join(RulesPathsFor(dst.cfg).Dir, "profiles.txt"))
	if err != nil || !strings.Contains(string(profiles), macA) {
		t.Fatalf("the kids profile applies at once: %s, %v", profiles, err)
	}

	res, body = dst.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusOK)
	if got := ruleDomains(body); got != "keep.example:block" {
		t.Fatalf("rules are not part of a devices import: %s", got)
	}
}

func TestDevicesImportTakesOnlyTheDevicesOfAFullBackup(t *testing.T) {
	src := backupSource(t)

	res, _ := src.do(http.MethodGet, "/api/backup", "")
	expectStatus(t, res, http.StatusOK)

	dst := loggedIn(t)
	dst.withShippedConfig()
	fakeResolver(t, RulesPathsFor(dst.cfg).Dir)

	res, body := dst.do(http.MethodPost, "/api/devices/import", string(res.raw))
	expectStatus(t, res, http.StatusOK)
	if body["added"] != 1.0 || body["updated"] != 0.0 {
		t.Fatalf("a device not seen here yet is added: %v", body)
	}
	if dev := dst.devicesByMAC()[macA]; dev["name"] != "Планшет Марти" {
		t.Fatalf("device after import: %v", dev)
	}

	res, body = dst.do(http.MethodGet, "/api/rules", "")
	expectStatus(t, res, http.StatusOK)
	if got := ruleDomains(body); got != "" {
		t.Fatalf("the backup's rules stay out: %s", got)
	}
	if _, err := os.Stat(dst.settingsPaths().Settings()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the backup's settings stay out")
	}
}

func TestDevicesImportRefusesABadFileAndChangesNothing(t *testing.T) {
	h := deviceTarget(t)

	valid := func(edit func(f map[string]any)) string {
		f := map[string]any{
			"format": devicesFormat, "version": 1,
			"devices": []any{map[string]any{"mac": macA, "name": "TV"}},
		}
		edit(f)

		raw, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}

		return string(raw)
	}

	for name, tc := range map[string]struct {
		body, code string
		status     int
	}{
		"not json":      {`{"format":`, codeBadDevices, http.StatusUnprocessableEntity},
		"unknown field": {valid(func(f map[string]any) { f["password"] = "x" }), codeBadDevices, http.StatusUnprocessableEntity},
		"other format":  {valid(func(f map[string]any) { f["format"] = "pihole" }), codeBadDevices, http.StatusUnprocessableEntity},
		"newer version": {valid(func(f map[string]any) { f["version"] = 2 }), codeBadDevices, http.StatusUnprocessableEntity},
		"bad mac": {
			valid(func(f map[string]any) { f["devices"] = []any{map[string]any{"mac": "zz", "name": "TV"}} }),
			codeBadDevices, http.StatusUnprocessableEntity,
		},
		"no address": {
			valid(func(f map[string]any) {
				f["devices"] = []any{map[string]any{"mac": macA, "name": "TV"}, map[string]any{"name": "Radio"}}
			}),
			codeBadDevices, http.StatusUnprocessableEntity,
		},
		"too large": {`{"format":"` + strings.Repeat("x", maxBackupBytes) + `"}`, "too_large", http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			res, body := h.do(http.MethodPost, "/api/devices/import", tc.body)
			expectStatus(t, res, tc.status)
			if body["error"] != tc.code {
				t.Fatalf("error %v, want %s", body, tc.code)
			}

			if dev := h.devicesByMAC()[macA]; dev["name"] != nil && dev["name"] != "" {
				t.Fatalf("a refused file names nothing: %v", dev)
			}
		})
	}
}

func TestDevicesExportAndImportNeedASession(t *testing.T) {
	h := newHarness(t)

	for _, req := range []struct{ method, path string }{
		{http.MethodGet, "/api/devices/export"},
		{http.MethodPost, "/api/devices/import"},
	} {
		res, _ := h.do(req.method, req.path, `{}`)
		expectStatus(t, res, http.StatusUnauthorized)
	}
}
