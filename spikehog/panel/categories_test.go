package panel

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

func setCategories(t *testing.T, d *Devices, id string, cats ...string) error {
	t.Helper()

	_, err := d.Update(id, DeviceChange{Categories: &cats})

	return err
}

func TestAKidsDeviceGivesItsCategoriesToTheDNSServer(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.10", macA, 0), seen("192.168.0.11", macB, 0))
	kids := ProfileKids
	id := idAt(t, d, "192.168.0.10")

	if _, err := d.Update(id, DeviceChange{Profile: &kids, Categories: &[]string{"video", "social", "video"}}); err != nil {
		t.Fatal(err)
	}

	if got := d.devices[id].Categories; !slices.Equal(got, []string{"social", "video"}) {
		t.Fatalf("stored %v: sorted, once each", got)
	}

	file := rulefile.ParseProfiles(rulefile.RenderProfiles(d.Profiles()))
	if got := file.Client(macA, "").Categories; !slices.Equal(got, []string{"social", "video"}) {
		t.Fatalf("the DNS server reads %v", got)
	}
	if !slices.Equal(d.UsedCategories(), []string{"social", "video"}) {
		t.Fatalf("used = %v", d.UsedCategories())
	}

	standard := ProfileStandard
	if _, err := d.Update(id, DeviceChange{Profile: &standard}); err != nil {
		t.Fatal(err)
	}
	if len(d.UsedCategories()) != 0 {
		t.Fatal("a standard device's categories are not used")
	}
}

func TestCategoriesAreValidated(t *testing.T) {
	d, _ := testDevices(t)
	observe(t, d, seen("192.168.0.10", macA, 0))
	id := idAt(t, d, "192.168.0.10")

	if err := setCategories(t, d, id, "social"); !errors.Is(err, ErrBadCategories) {
		t.Errorf("a standard device: %v", err)
	}

	update(t, d, id, DeviceSettings{Profile: ProfileKids})

	if err := setCategories(t, d, id, "chess"); !errors.Is(err, ErrBadCategories) {
		t.Errorf("an unknown category: %v", err)
	}
	if err := setCategories(t, d, id); err != nil || only(t, d).Categories != nil {
		t.Errorf("none: %v, %v", err, only(t, d).Categories)
	}
}

// settingsFile is the panel's settings.yml, parsed.
func (h *harness) settingsFile() blockyconf.Settings {
	h.t.Helper()

	raw, err := blockyconf.ReadSettings(h.settingsPaths())
	if err != nil {
		h.t.Fatal(err)
	}

	st, err := blockyconf.ParseSettings(raw)
	if err != nil {
		h.t.Fatal(err)
	}

	return st
}

func TestCategoriesLoadOnlyTheListsDevicesUse(t *testing.T) {
	h := deviceTarget(t)
	id := h.devicesByMAC()[macA]["id"].(string)

	res, body := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","categories":["gaming","social"]}`)
	expectStatus(t, res, http.StatusOK)
	if body["restarting"] != true {
		t.Fatalf("a new list group restarts the DNS server: %v", body)
	}

	st := h.settingsFile()
	if got := categoryNames(st.Categories); !slices.Equal(got, []string{"gaming", "social"}) {
		t.Fatalf("settings.yml categories = %v", got)
	}

	gaming := categoryListPath(RulesPathsFor(h.cfg).Dir, "gaming")
	if !slices.Equal(st.Categories[0].Sources, []string{gaming}) || !strings.HasPrefix(st.Categories[1].Sources[0], "https://") {
		t.Fatalf("sources = %+v", st.Categories)
	}
	if list, err := os.ReadFile(gaming); err != nil || !strings.Contains(string(list), "*.roblox.com") {
		t.Fatalf("spikehog's own list is written where Blocky reads it: %v", err)
	}
	if got := h.profilesFile().Client(macA, "").Categories; len(got) != 2 {
		t.Fatal("the device gets the category client names at once")
	}

	res, body = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","name":"Планшет"}`)
	expectStatus(t, res, http.StatusOK)
	if body["restarting"] != false {
		t.Fatal("a rename restarts nothing")
	}

	if dev := h.devicesByMAC()[macA]; len(dev["categories"].([]any)) != 2 {
		t.Fatalf("the device shows its categories: %v", dev)
	}

	res, _ = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","categories":["social"]}`)
	expectStatus(t, res, http.StatusOK)
	if got := categoryNames(h.settingsFile().Categories); !slices.Equal(got, []string{"social"}) {
		t.Fatalf("a list no device uses is unloaded: %v", got)
	}

	res, body = h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","categories":["chess"]}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "bad_categories" {
		t.Errorf("error = %v", body["error"])
	}
}

func TestACategoryConfigYMLDefinesKeepsItsLists(t *testing.T) {
	h := deviceTarget(t)
	cfg := strings.Replace(string(shippedConfig(t)), "  denylists:\n",
		"  denylists:\n    social:\n      - /app/config/denylist.txt\n", 1)
	if err := os.WriteFile(filepath.Join(h.cfg.ConfigDir, "config.yml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	id := h.devicesByMAC()[macA]["id"].(string)

	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","categories":["social"]}`)
	expectStatus(t, res, http.StatusOK)

	if st := h.settingsFile(); len(st.Categories) != 1 || st.Categories[0].Sources != nil {
		t.Fatalf("the user's own social group: %+v", st.Categories)
	}
}

func TestSettingsChangesKeepTheCategories(t *testing.T) {
	h := deviceTarget(t)
	id := h.devicesByMAC()[macA]["id"].(string)

	res, _ := h.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","categories":["video"]}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = h.do(http.MethodPut, "/api/settings", `{"blockType":"nxDomain"}`)
	expectStatus(t, res, http.StatusOK)

	if got := categoryNames(h.settingsFile().Categories); !slices.Equal(got, []string{"video"}) {
		t.Fatalf("categories after a settings change: %v", got)
	}
}

func TestADevicesFileCarriesTheCategories(t *testing.T) {
	src := deviceTarget(t)
	id := src.devicesByMAC()[macA]["id"].(string)

	res, _ := src.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","categories":["gambling"]}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = src.do(http.MethodGet, "/api/devices/export", "")
	expectStatus(t, res, http.StatusOK)

	dst := deviceTarget(t)
	res, _ = dst.do(http.MethodPost, "/api/devices/import", string(res.raw))
	expectStatus(t, res, http.StatusOK)

	if got := categoryNames(dst.settingsFile().Categories); !slices.Equal(got, []string{"gambling"}) {
		t.Fatalf("the imported categories load at once: %v", got)
	}
}

func TestARestoredBackupLoadsTheCategoriesOfItsDevices(t *testing.T) {
	src := deviceTarget(t)
	id := src.devicesByMAC()[macA]["id"].(string)

	res, _ := src.do(http.MethodPut, "/api/devices", `{"id":"`+id+`","profile":"kids","categories":["social"]}`)
	expectStatus(t, res, http.StatusOK)

	res, _ = src.do(http.MethodGet, "/api/backup", "")
	expectStatus(t, res, http.StatusOK)

	dst := loggedIn(t)
	dst.withShippedConfig()

	res, _ = dst.do(http.MethodPost, "/api/backup", string(res.raw))
	expectStatus(t, res, http.StatusOK)

	if got := categoryNames(dst.settingsFile().Categories); !slices.Equal(got, []string{"social"}) {
		t.Fatalf("categories after restore: %v", got)
	}
}
