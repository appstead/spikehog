package panel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// releasesServer stands in for GitHub's release list; status 0 answers 200 with body.
type releasesServer struct {
	body   string
	status atomic.Int32
	calls  atomic.Int32
}

func newReleasesServer(t *testing.T, body string) (*releasesServer, string) {
	t.Helper()

	rs := &releasesServer{body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		rs.calls.Add(1)
		if code := rs.status.Load(); code != 0 {
			w.WriteHeader(int(code))

			return
		}
		_, _ = w.Write([]byte(rs.body))
	}))
	t.Cleanup(srv.Close)

	return rs, srv.URL
}

const testReleases = `[
	{"tag_name": "spikehog-v1.0.0", "draft": true},
	{"tag_name": "spikehog-v0.10.0", "prerelease": true},
	{"tag_name": "v0.38", "draft": false},
	{"tag_name": "spikehog-v0.9.0"},
	{"tag_name": "spikehog-v0.10.0-rc1"},
	{"tag_name": "spikehog-v0.4.0"}
]`

// releasesFor points the harness's release check at a fake GitHub with testReleases and sets the running release.
func (h *harness) releasesFor(running string) *releasesServer {
	h.t.Helper()

	rs, url := newReleasesServer(h.t, testReleases)
	h.ops.updates = newUpdateChecker(url)
	h.ops.release = running

	return rs
}

// withUpdater makes the harness a native install with spikehog-update in its bin/.
func withUpdater(t *testing.T) *harness {
	t.Helper()

	install := t.TempDir()
	h := newHarnessWith(t, func(c *Config) { c.InstallDir = install })

	if err := os.MkdirAll(filepath.Join(install, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(install, "bin", updaterName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	return h
}

func (h *harness) writeUpdateStatus(body string) {
	h.t.Helper()

	dir := filepath.Join(h.cfg.InstallDir, "update")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(body), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func TestUpdateInfoNeedsSession(t *testing.T) {
	h := newHarness(t)

	res, _ := h.do(http.MethodGet, "/api/update", "")
	expectStatus(t, res, http.StatusUnauthorized)
	res, _ = h.do(http.MethodPost, "/api/update", `{"version":"9.9.9"}`)
	expectStatus(t, res, http.StatusUnauthorized)
}

// Only the project's published releases count: no drafts, prereleases, Blocky's tags or odd names.
func TestTheNewestPublishedReleaseShowsAsAnUpdate(t *testing.T) {
	h := loggedIn(t)
	h.releasesFor("0.3.0")

	h.ops.updateRound(t.Context(), time.Now())

	res, body := h.do(http.MethodGet, "/api/update", "")
	expectStatus(t, res, http.StatusOK)

	if body["current"] != "0.3.0" || body["latest"] != "0.9.0" || body["available"] != true {
		t.Errorf("update info: %v", body)
	}
	if body["updater"] != false || body["pending"] != false || body["checkedAt"] == nil {
		t.Errorf("a Docker panel without an updater: %v", body)
	}
}

func TestTheRunningReleaseIsNoUpdate(t *testing.T) {
	for _, running := range []string{"0.9.0", "0.10.0", "dev"} {
		h := loggedIn(t)
		h.releasesFor(running)

		h.ops.updateRound(t.Context(), time.Now())

		_, body := h.do(http.MethodGet, "/api/update", "")
		if body["available"] != false {
			t.Errorf("running %s: an update shows: %v", running, body)
		}
	}
}

// One request a day: the check is a courtesy to GitHub's limits and says little about the install.
func TestTheReleaseCheckRunsOnceADay(t *testing.T) {
	h := loggedIn(t)
	rs := h.releasesFor("0.3.0")
	start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	for _, at := range []time.Duration{0, time.Hour, 23 * time.Hour, 24 * time.Hour, 25 * time.Hour} {
		h.ops.updateRound(t.Context(), start.Add(at))
	}

	if n := rs.calls.Load(); n != 2 {
		t.Errorf("%d checks in 25 hours, want 2", n)
	}
}

func TestAFailedReleaseCheckIsRetriedAnHourLater(t *testing.T) {
	h := loggedIn(t)
	rs := h.releasesFor("0.3.0")
	rs.status.Store(http.StatusForbidden) // GitHub's rate limit
	start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	h.ops.updateRound(t.Context(), start)
	h.ops.updateRound(t.Context(), start.Add(30*time.Minute))
	rs.status.Store(0)
	h.ops.updateRound(t.Context(), start.Add(61*time.Minute))

	if n := rs.calls.Load(); n != 2 {
		t.Errorf("%d checks, want the failed one and one an hour later", n)
	}
	if _, body := h.do(http.MethodGet, "/api/update", ""); body["latest"] != "0.9.0" {
		t.Errorf("after the retry: %v", body)
	}
}

func TestTheReleaseCheckCanBeTurnedOff(t *testing.T) {
	h := loggedIn(t)
	rs := h.releasesFor("0.3.0")

	res, _ := h.do(http.MethodPut, "/api/preferences",
		`{"hideAddresses":false,"httpsOnly":false,"hsts":false,"updateCheckOff":true}`)
	expectStatus(t, res, http.StatusOK)

	h.ops.updateRound(t.Context(), time.Now())

	if n := rs.calls.Load(); n != 0 {
		t.Errorf("%d checks with checks off", n)
	}
	if _, body := h.do(http.MethodGet, "/api/update", ""); body["checkOff"] != true || body["latest"] != "" {
		t.Errorf("update info: %v", body)
	}
}

// The panel cannot update the image (no Docker socket) nor a release older than the updater.
func TestAnInstallWithoutTheUpdaterCannotUpdateFromThePanel(t *testing.T) {
	h := loggedIn(t)
	h.releasesFor("0.3.0")

	res, body := h.do(http.MethodPost, "/api/update", `{"version":"0.9.0"}`)
	expectStatus(t, res, http.StatusConflict)

	if body["error"] != "no_updater" {
		t.Errorf("error: %v", body)
	}
	if _, err := os.Stat(filepath.Join(h.cfg.PanelDir(), updateRequestName)); err == nil {
		t.Error("a request was written")
	}
}

// The request is the one thing the panel hands to root, so it carries only a version newer than this one.
func TestTheUpdaterIsAskedOnlyForANewerVersion(t *testing.T) {
	h := withUpdater(t)
	h.releasesFor("0.3.0")

	for _, v := range []string{"0.2.9", "0.3.0", "1.2", "1.2.3.4", "v0.4.0", "0.4.0\n", "../../etc/passwd", "01.2.3", ""} {
		res, body := h.do(http.MethodPost, "/api/update", `{"version":`+strconv.Quote(v)+`}`)
		expectStatus(t, res, http.StatusUnprocessableEntity)

		if body["error"] != "bad_version" {
			t.Errorf("%q: %v", v, body)
		}
	}

	res, body := h.do(http.MethodPost, "/api/update", `{"version":"0.4.0"}`)
	expectStatus(t, res, http.StatusAccepted)

	if body["pending"] != true {
		t.Errorf("after asking: %v", body)
	}

	path := filepath.Join(h.cfg.PanelDir(), updateRequestName)
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "0.4.0\n" {
		t.Fatalf("request: %q, %v", raw, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != secretFileMode {
		t.Errorf("request mode %v", fi.Mode().Perm())
	}

	res, body = h.do(http.MethodPost, "/api/update", `{"version":"0.9.0"}`)
	expectStatus(t, res, http.StatusConflict)

	if body["error"] != "update_pending" {
		t.Errorf("a second request: %v", body)
	}
}

func TestTheLastUpdateShowsHowItWent(t *testing.T) {
	h := withUpdater(t)
	h.releasesFor("0.4.0")
	h.writeUpdateStatus(`{"state":"rolled_back","version":"0.9.0","from":"0.4.0","reason":"unhealthy","at":"2026-12-21T09:00:00Z"}`)

	_, body := h.do(http.MethodGet, "/api/update", "")

	last, _ := body["last"].(map[string]any)
	if last["state"] != "rolled_back" || last["version"] != "0.9.0" || last["reason"] != "unhealthy" {
		t.Errorf("last: %v", body["last"])
	}
	if body["updater"] != true || body["pending"] != false {
		t.Errorf("update info: %v", body)
	}

	h.writeUpdateStatus(`{"state":"<script>","version":"0.9.0","from":"0.4.0","reason":"","at":""}`)

	if _, body = h.do(http.MethodGet, "/api/update", ""); body["last"] != nil {
		t.Errorf("an unknown state is shown: %v", body["last"])
	}
}

// An update under way blocks a second one; one that says so for half an hour died with its machine.
func TestAnUpdateUnderWayBlocksAnother(t *testing.T) {
	h := withUpdater(t)
	h.releasesFor("0.3.0")
	now := time.Now().UTC()

	h.writeUpdateStatus(`{"state":"installing","version":"0.4.0","from":"0.3.0","at":"` +
		now.Add(-time.Minute).Format(time.RFC3339) + `"}`)

	res, body := h.do(http.MethodPost, "/api/update", `{"version":"0.9.0"}`)
	expectStatus(t, res, http.StatusConflict)

	if body["error"] != "update_pending" {
		t.Errorf("error: %v", body)
	}

	h.writeUpdateStatus(`{"state":"installing","version":"0.4.0","from":"0.3.0","at":"` +
		now.Add(-updateStale-time.Minute).Format(time.RFC3339) + `"}`)

	res, _ = h.do(http.MethodPost, "/api/update", `{"version":"0.9.0"}`)
	expectStatus(t, res, http.StatusAccepted)
}

func TestARequestTheUpdaterNeverTookIsWithdrawn(t *testing.T) {
	h := withUpdater(t)
	h.releasesFor("0.3.0")

	res, _ := h.do(http.MethodPost, "/api/update", `{"version":"0.4.0"}`)
	expectStatus(t, res, http.StatusAccepted)

	path := h.ops.updateRequestPath()
	old := time.Now().Add(-updateAnswerWithin - time.Minute)

	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	_, body := h.do(http.MethodGet, "/api/update", "")

	last, _ := body["last"].(map[string]any)
	if body["pending"] != false || last["state"] != "failed" || last["reason"] != "no_answer" || last["version"] != "0.4.0" {
		t.Errorf("update info: %v", body)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old request is still there: %v", err)
	}

	res, body = h.do(http.MethodPost, "/api/update", `{"version":"0.4.0"}`)
	expectStatus(t, res, http.StatusAccepted)

	if body["pending"] != true || body["last"] != nil {
		t.Errorf("after asking again: %v", body)
	}
}
