package panel

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

const listsConfig = `
blocking:
  denylists:
    adult: [https://example.com/nsfw.txt]
    threats: [https://example.com/tif.txt]
    ads:
      - https://example.com/pro.txt
      - /app/config/denylist.txt
  clientGroupsBlock:
    default: [ads, threats]
    spikehog-kids: [ads, threats, adult]
  loading:
    refreshPeriod: 6h
`

func TestReadListConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")

	lc, err := ReadListConfig(path, nil)
	if err != nil || lc.Denylists != nil || lc.RefreshPeriod != defaultRefreshPeriod {
		t.Fatalf("missing file: got %+v, %v", lc, err)
	}

	if err := os.WriteFile(path, []byte("blocking:\n  loading:\n    refreshPeriod: 90\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if lc, err = ReadListConfig(path, nil); err != nil || lc.RefreshPeriod != 90*time.Minute {
		t.Fatalf("a bare number is minutes: got %+v, %v", lc, err)
	}
}

func TestListGroups(t *testing.T) {
	entries := 236632
	lc := ListConfig{
		Denylists: map[string][]string{
			"adult": {"a"}, "threats": {"t"}, "ads": {"p", "f"},
		},
		ClientGroups: map[string][]string{"default": {"ads", "threats"}, "spikehog-kids": {"ads", "adult"}},
	}

	got := listGroups(lc, ListCounts{Denylist: map[string]int{"ads": entries}})
	want := []ListGroup{
		{Name: "ads", Sources: []string{"p", "f"}, Entries: &entries, Everyone: true, Kids: true},
		{Name: "threats", Sources: []string{"t"}, Everyone: true},
		{Name: "adult", Sources: []string{"a"}, Kids: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// without clientGroupsBlock Blocky blocks every group for everyone
	lc.ClientGroups = nil
	for _, g := range listGroups(lc, ListCounts{}) {
		if !g.Everyone || g.Kids || g.Entries != nil {
			t.Fatalf("got %+v", g)
		}
	}
}

func TestListsEndpoint(t *testing.T) {
	h := newHarness(t)

	res, _ := h.do(http.MethodGet, "/api/lists", "")
	expectStatus(t, res, http.StatusUnauthorized)

	res, _ = h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	if err := os.WriteFile(filepath.Join(h.cfg.ConfigDir, "config.yml"), []byte(listsConfig), 0o600); err != nil {
		t.Fatal(err)
	}

	// statistics off: the groups without sizes
	res, body := h.do(http.MethodGet, "/api/lists", "")
	expectStatus(t, res, http.StatusOK)

	groups, _ := body["groups"].([]any)
	if len(groups) != 3 || body["refreshPeriodSec"] != float64(6*3600) {
		t.Fatalf("got %v", body)
	}
	if first, _ := groups[0].(map[string]any); first["name"] != "ads" || first["entries"] != nil {
		t.Fatalf("got %v", first)
	}

	h.blocky.mu.Lock()
	h.blocky.stats = true
	h.blocky.mu.Unlock()

	_, body = h.do(http.MethodGet, "/api/lists", "")
	groups, _ = body["groups"].([]any)
	if first, _ := groups[0].(map[string]any); first["entries"] != float64(236632) {
		t.Fatalf("got %v", first)
	}
	if threats, _ := groups[1].(map[string]any); threats["name"] != "threats" || threats["entries"] != 0.0 {
		t.Fatalf("an empty group has 0 entries, got %v", threats)
	}
}

func TestListsRefreshRunsInTheBackground(t *testing.T) {
	h := newHarness(t)

	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	res, body := h.do(http.MethodPost, "/api/lists/refresh", "{}")
	expectStatus(t, res, http.StatusAccepted)
	if body["running"] != true {
		t.Fatalf("got %v", body)
	}

	refresh := waitRefreshed(t, h)
	if refresh["failed"] != false || refresh["finishedAt"] == nil {
		t.Fatalf("got %v", refresh)
	}

	h.blocky.mu.Lock()
	h.blocky.refreshFails = true
	h.blocky.mu.Unlock()

	res, _ = h.do(http.MethodPost, "/api/lists/refresh", "{}")
	expectStatus(t, res, http.StatusAccepted)

	if refresh := waitRefreshed(t, h); refresh["failed"] != true {
		t.Fatalf("got %v", refresh)
	}

	h.blocky.mu.Lock()
	defer h.blocky.mu.Unlock()

	if h.blocky.refreshes != 2 {
		t.Fatalf("Blocky got %d refreshes, want 2", h.blocky.refreshes)
	}
}

func waitRefreshed(t *testing.T, h *harness) map[string]any {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, body := h.do(http.MethodGet, "/api/lists", "")
		if refresh, _ := body["refresh"].(map[string]any); refresh["running"] == false {
			return refresh
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatal("the refresh did not finish")

	return nil
}

func TestListsRefreshRunsOneAtATime(t *testing.T) {
	h := loggedIn(t)

	gate := make(chan struct{})
	h.blocky.mu.Lock()
	h.blocky.refreshGate = gate
	h.blocky.mu.Unlock()

	for range 2 {
		res, body := h.do(http.MethodPost, "/api/lists/refresh", "{}")
		expectStatus(t, res, http.StatusAccepted)
		if body["running"] != true {
			t.Fatalf("a refresh asked for while one runs: %v", body)
		}
	}

	waitFor(t, func() bool {
		h.blocky.mu.Lock()
		defer h.blocky.mu.Unlock()

		return h.blocky.refreshes == 1
	})

	if _, body := h.do(http.MethodGet, "/api/lists", ""); body["refresh"].(map[string]any)["finishedAt"] != nil {
		t.Fatalf("finishedAt before the refresh ends: %v", body["refresh"])
	}

	close(gate)

	if refresh := waitRefreshed(t, h); refresh["failed"] != false || refresh["finishedAt"] == nil {
		t.Fatalf("after the refresh: %v", refresh)
	}

	h.blocky.mu.Lock()
	defer h.blocky.mu.Unlock()

	if h.blocky.refreshes != 1 {
		t.Fatalf("Blocky got %d refreshes, want 1", h.blocky.refreshes)
	}
}

func TestTheListsScreenShowsWhatThePanelsSettingsAdd(t *testing.T) {
	h := loggedIn(t)
	h.withShippedConfig()

	res, _ := h.do(http.MethodPut, "/api/settings", `{"blockBypass":true,"nrd":"generated","refreshPeriodSec":43200}`)
	expectStatus(t, res, http.StatusOK)

	group := func(name string) *ListGroup {
		t.Helper()

		view, err := h.ops.Lists(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if view.RefreshPeriodSec != 43200 {
			t.Errorf("refresh period %d", view.RefreshPeriodSec)
		}

		for i, g := range view.Groups {
			if g.Name == name {
				return &view.Groups[i]
			}
		}

		return nil
	}

	if g := group("doh"); g == nil || !g.Everyone {
		t.Errorf("doh: %+v, want it for everyone", g)
	}
	if g := group(blockyconf.NRDGroup); g == nil || !g.Everyone || len(g.Sources) != 1 {
		t.Errorf("newly registered domains: %+v", g)
	}
	if g := group("ads"); g == nil || !g.Everyone || !g.Kids {
		t.Errorf("ads: %+v", g)
	}
}
