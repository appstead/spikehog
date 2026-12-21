package panel

import (
	"net/http"
	"slices"
	"testing"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

func savedSettings(t *testing.T, h *harness) blockyconf.Settings {
	t.Helper()

	saved, err := blockyconf.ReadSettings(h.settingsPaths())
	if err != nil {
		t.Fatal(err)
	}

	st, err := blockyconf.ParseSettings(saved)
	if err != nil {
		t.Fatal(err)
	}

	return st
}

func TestNRDAddsItsGroupForEveryoneAndTakesItOut(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	if _, body := h.do(http.MethodGet, "/api/settings", ""); body["nrd"] != NRDOff {
		t.Fatalf("shipped config: nrd = %v, want off", body["nrd"])
	}

	for _, level := range []string{NRDGenerated, NRDAll} {
		res, body := h.do(http.MethodPut, "/api/settings", `{"nrd":"`+level+`"}`)
		expectStatus(t, res, http.StatusOK)
		if body["nrd"] != level {
			t.Fatalf("after %s: nrd = %v", level, body["nrd"])
		}

		st := savedSettings(t, h)
		if !slices.Equal(st.DefaultGroups, []string{"ads", "threats", "mine", "nrd"}) {
			t.Errorf("%s: default groups = %v, want config.yml's plus nrd once", level, st.DefaultGroups)
		}
		if !slices.Equal(st.NRD, []string{nrdSources()[level]}) {
			t.Errorf("%s: lists = %v", level, st.NRD)
		}
	}

	res, body := h.do(http.MethodPut, "/api/settings", `{"nrd":"off"}`)
	expectStatus(t, res, http.StatusOK)
	if body["nrd"] != NRDOff {
		t.Errorf("after off: nrd = %v", body["nrd"])
	}

	if st := savedSettings(t, h); st.NRD != nil || slices.Contains(st.DefaultGroups, "nrd") {
		t.Errorf("after off: lists %v, default groups %v", st.NRD, st.DefaultGroups)
	}
}

func TestNRDAndBypassChangeTogether(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	res, body := h.do(http.MethodPut, "/api/settings", `{"blockBypass":true,"nrd":"generated"}`)
	expectStatus(t, res, http.StatusOK)
	if body["blockBypass"] != true || body["nrd"] != NRDGenerated {
		t.Fatalf("bypass %v, nrd %v", body["blockBypass"], body["nrd"])
	}

	if st := savedSettings(t, h); !slices.Equal(st.DefaultGroups, []string{"ads", "threats", "mine", "doh", "nrd"}) {
		t.Errorf("default groups = %v", st.DefaultGroups)
	}

	// switching bypass off keeps nrd
	res, body = h.do(http.MethodPut, "/api/settings", `{"blockBypass":false}`)
	expectStatus(t, res, http.StatusOK)
	if body["nrd"] != NRDGenerated {
		t.Errorf("after bypass off: nrd = %v", body["nrd"])
	}
}

func TestAnUnknownNRDLevelIsRefused(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	for _, level := range []string{NRDCustom, "nrd30", ""} {
		res, body := h.do(http.MethodPut, "/api/settings", `{"nrd":"`+level+`"}`)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != codeBadSettings {
			t.Errorf("%q: error = %v", level, body["error"])
		}
	}
}

func TestABackupKeepsTheNRDLevel(t *testing.T) {
	for _, tc := range []struct {
		name string
		st   blockyconf.Settings
		want string
	}{
		{"all", blockyconf.Settings{DefaultGroups: []string{"ads", "nrd"}, NRD: []string{nrdSources()[NRDAll]}}, NRDAll},
		{"off", blockyconf.Settings{DefaultGroups: []string{"ads"}}, NRDOff},
		{"config.yml decides", blockyconf.Settings{}, ""},
	} {
		c := changeFromSettings(tc.st)
		got := ""
		if c.NRD != nil {
			got = *c.NRD
		}

		if got != tc.want {
			t.Errorf("%s: nrd = %q, want %q", tc.name, got, tc.want)
		}
	}
}
