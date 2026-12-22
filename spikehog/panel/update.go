package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// releasesURL lists the project's releases; the tags are spikehog-vX.Y.Z (spikehog-image.yml).
	releasesURL      = "https://api.github.com/repos/appstead/spikehog/releases?per_page=30"
	releaseTagPrefix = "spikehog-v"
	updateCheckEvery = 24 * time.Hour
	// updateCheckRetry: after a failed check (offline, rate limited) the next one is an hour later, not a day.
	updateCheckRetry   = time.Hour
	updateTick         = 10 * time.Minute
	updateCheckTimeout = 20 * time.Second
	maxReleasesBody    = 2 << 20
	maxUpdateStatus    = 4 << 10
	// updateStale: an update that says it is still running after this has died with its machine.
	updateStale = 30 * time.Minute

	// updateAnswerWithin: spikehog-update takes a request within seconds; one older than this was missed.
	updateAnswerWithin = 3 * time.Minute

	// updateRequestName is the file spikehog-update (update.sh) waits for in PanelDir: one version, X.Y.Z.
	updateRequestName = "update-request"
	updaterName       = "spikehog-update"
)

var (
	// ErrNoUpdater: this install cannot update from the panel (the image, or a release without spikehog-update).
	ErrNoUpdater = errors.New("this install has no updater; run the installer instead")
	// ErrBadUpdateVersion: not X.Y.Z, or not newer than the running release.
	ErrBadUpdateVersion = errors.New("version must be X.Y.Z and newer than the installed one")
	// ErrUpdatePending: an update was asked for and has not finished.
	ErrUpdatePending = errors.New("an update is already under way")
)

var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

type semver [3]int

func parseSemver(s string) (semver, bool) {
	m := releaseVersion.FindStringSubmatch(s)
	if m == nil {
		return semver{}, false
	}

	var v semver
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1]) // the pattern admits only short digit runs
	}

	return v, true
}

func (v semver) newerThan(o semver) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] > o[i]
		}
	}

	return false
}

// updateChecker remembers the newest release the project published, as of its last look.
type updateChecker struct {
	url    string
	client *http.Client

	mu        sync.Mutex
	latest    string
	checkedAt time.Time
	failedAt  time.Time
	// missed is the last request, once spikehog-update did not take it in time.
	missed *UpdateResult
}

func (c *updateChecker) setMissed(r *UpdateResult) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.missed = r
}

func (c *updateChecker) missedRequest() *UpdateResult {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.missed
}

func newUpdateChecker(url string) *updateChecker {
	return &updateChecker{url: url, client: &http.Client{Timeout: updateCheckTimeout}}
}

func (c *updateChecker) snapshot() (string, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.latest, c.checkedAt
}

// due: a day after the last check, an hour after the last failure.
func (c *updateChecker) due(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.failedAt.IsZero() && now.Sub(c.failedAt) < updateCheckRetry {
		return false
	}

	return c.checkedAt.IsZero() || now.Sub(c.checkedAt) >= updateCheckEvery
}

// check asks for the release list once: one request, no credentials, nothing about this install.
func (c *updateChecker) check(ctx context.Context, now time.Time) error {
	latest, err := c.fetch(ctx)

	c.mu.Lock()
	defer c.mu.Unlock()

	if err != nil {
		c.failedAt = now

		return err
	}

	c.latest, c.checkedAt, c.failedAt = latest, now, time.Time{}

	return nil
}

func (c *updateChecker) fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "spikehog-panel")

	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("releases: HTTP %d", resp.StatusCode)
	}

	var releases []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleasesBody)).Decode(&releases); err != nil {
		return "", fmt.Errorf("releases: %w", err)
	}

	var (
		latest string
		best   semver
	)

	for _, r := range releases {
		name, ours := strings.CutPrefix(r.Tag, releaseTagPrefix)
		if r.Draft || r.Prerelease || !ours {
			continue
		}

		if v, ok := parseSemver(name); ok && (latest == "" || v.newerThan(best)) {
			latest, best = name, v
		}
	}

	return latest, nil
}

// UpdateResult is the last outcome spikehog-update wrote (update/status.json, root's): state is one of
// updateStates, reason a word of update.sh's own.
type UpdateResult struct {
	State   string `json:"state"`
	Version string `json:"version"`
	From    string `json:"from"`
	Reason  string `json:"reason,omitempty"`
	At      string `json:"at"`
}

var updateWord = regexp.MustCompile(`^[a-z_]{0,32}$`)

// knownUpdateState: the states update.sh writes.
func knownUpdateState(s string) bool {
	switch s {
	case "downloading", "installing", "done", "rolled_back", "refused", "failed":
		return true
	}

	return false
}

func (r UpdateResult) running(now time.Time) bool {
	if r.State != "downloading" && r.State != "installing" {
		return false
	}

	at, err := time.Parse(time.RFC3339, r.At)

	return err == nil && now.Sub(at) < updateStale
}

// UpdateInfo is what the panel knows about updates.
type UpdateInfo struct {
	// Current is the running release; "dev" for a build without one.
	Current string `json:"current"`
	// Latest is the newest release published, empty before the first check or with checks off.
	Latest    string     `json:"latest"`
	Available bool       `json:"available"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	CheckOff  bool       `json:"checkOff"`
	// Updater: this install updates itself when asked (a native install with spikehog-update).
	Updater bool `json:"updater"`
	// Pending: an update was asked for and spikehog-update has not finished it.
	Pending bool          `json:"pending"`
	Last    *UpdateResult `json:"last,omitempty"`
}

func (o *Ops) updaterPath() string {
	if o.cfg.InstallDir == "" {
		return ""
	}

	return filepath.Join(o.cfg.InstallDir, "bin", updaterName)
}

func (o *Ops) hasUpdater() bool {
	p := o.updaterPath()
	if p == "" {
		return false
	}

	fi, err := os.Stat(p)

	return err == nil && fi.Mode().IsRegular()
}

// lastUpdate reads update/status.json; a missing, oversized or unexpected file is no outcome at all.
func (o *Ops) lastUpdate() *UpdateResult {
	if o.cfg.InstallDir == "" {
		return nil
	}

	f, err := os.Open(filepath.Join(o.cfg.InstallDir, "update", "status.json"))
	if err != nil {
		return nil
	}
	defer f.Close()

	var r UpdateResult
	if err := json.NewDecoder(io.LimitReader(f, maxUpdateStatus)).Decode(&r); err != nil {
		return nil
	}

	_, versionOK := parseSemver(r.Version)
	if !knownUpdateState(r.State) || !updateWord.MatchString(r.Reason) || (!versionOK && r.Version != "") {
		return nil
	}

	if _, ok := parseSemver(r.From); !ok {
		r.From = ""
	}

	return &r
}

func (o *Ops) updateRequested() bool {
	_, err := os.Lstat(o.updateRequestPath())

	return err == nil
}

func (o *Ops) updateRequestPath() string { return filepath.Join(o.cfg.PanelDir(), updateRequestName) }

// withdrawUpdate takes back a request spikehog-update did not take in time, so it neither blocks the next one
// nor installs something long after the user asked; it stays as a failed outcome until the next request.
func (o *Ops) withdrawUpdate(now time.Time) {
	fi, err := os.Lstat(o.updateRequestPath())
	if err != nil || now.Sub(fi.ModTime()) < updateAnswerWithin {
		return
	}

	// an updater at work on an earlier request comes to this one afterwards
	if last := o.lastUpdate(); last != nil && last.running(now) {
		return
	}

	version := ""
	if raw, err := os.ReadFile(o.updateRequestPath()); err == nil {
		if v := strings.TrimSpace(string(raw)); releaseVersion.MatchString(v) {
			version = v
		}
	}

	if err := os.Remove(o.updateRequestPath()); err != nil {
		o.log.Error("Ops.withdrawUpdate: the unanswered request cannot be removed", "error", err)

		return
	}

	o.log.Warn("Ops.withdrawUpdate: spikehog-update did not take the request; run the installer again")
	o.updates.setMissed(&UpdateResult{
		State: "failed", Version: version, From: o.release, Reason: "no_answer",
		At: fi.ModTime().UTC().Format(time.RFC3339),
	})
}

// updateOutcome is how the last update went: what spikehog-update wrote, unless it missed a later request.
func (o *Ops) updateOutcome() *UpdateResult {
	if missed := o.updates.missedRequest(); missed != nil {
		return missed
	}

	return o.lastUpdate()
}

// UpdateInfo says which release runs, which is out, and how the last update went.
func (o *Ops) UpdateInfo(now time.Time) (UpdateInfo, error) {
	prefs, err := o.prefs.Get()
	if err != nil {
		return UpdateInfo{}, err
	}

	o.withdrawUpdate(now)

	info := UpdateInfo{
		Current: o.release, CheckOff: prefs.UpdateCheckOff, Updater: o.hasUpdater(), Last: o.updateOutcome(),
	}

	latest, at := o.updates.snapshot()
	if !at.IsZero() {
		info.Latest, info.CheckedAt = latest, &at
	}

	cur, curOK := parseSemver(o.release)
	if l, ok := parseSemver(info.Latest); ok && curOK && l.newerThan(cur) {
		info.Available = true
	}

	info.Pending = o.updateRequested() || (info.Last != nil && info.Last.running(now))

	return info, nil
}

// StartUpdate asks spikehog-update, which runs as root, for release v. The panel writes one line and
// gains no privilege: the updater checks the version again and installs only a checksummed release.
func (o *Ops) StartUpdate(v string, now time.Time) error {
	if !o.hasUpdater() {
		return ErrNoUpdater
	}

	want, ok := parseSemver(v)
	cur, curOK := parseSemver(o.release)

	if !ok || !curOK || !want.newerThan(cur) {
		return ErrBadUpdateVersion
	}

	o.withdrawUpdate(now)

	if o.updateRequested() {
		return ErrUpdatePending
	}

	if last := o.lastUpdate(); last != nil && last.running(now) {
		return ErrUpdatePending
	}

	if err := writeFileAtomic(o.updateRequestPath(), []byte(v+"\n"), secretFileMode); err != nil {
		return err
	}

	o.updates.setMissed(nil)

	o.log.Info("Ops.StartUpdate: update asked for", "from", o.release, "to", v)

	return nil
}

// watchUpdates looks for a new release once a day, unless the user turned that off.
func (o *Ops) watchUpdates(ctx context.Context) {
	ticker := time.NewTicker(updateTick)
	defer ticker.Stop()

	for {
		o.updateRound(ctx, time.Now())

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (o *Ops) updateRound(ctx context.Context, now time.Time) {
	prefs, err := o.prefs.Get()
	if err != nil {
		o.log.Error("Ops.updateRound: reading preferences failed", "error", err)

		return
	}

	if prefs.UpdateCheckOff || !o.updates.due(now) {
		return
	}

	if err := o.updates.check(ctx, now); err != nil && ctx.Err() == nil {
		o.log.Warn("Ops.updateRound: the release check failed; next try in an hour", "error", err)
	}
}

func (s *Server) handleUpdate(w http.ResponseWriter, _ *http.Request) {
	info, err := s.UpdateInfo(time.Now())
	if err != nil {
		s.serverError(w, "read update info", err)

		return
	}

	writeJSON(w, http.StatusOK, info)
}

// handleStartUpdate serves POST /api/update {"version": "X.Y.Z"}.
func (s *Server) handleStartUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	err := s.StartUpdate(body.Version, time.Now())
	switch {
	case errors.Is(err, ErrNoUpdater):
		writeError(w, http.StatusConflict, "no_updater", err.Error())

		return
	case errors.Is(err, ErrBadUpdateVersion):
		writeError(w, http.StatusUnprocessableEntity, "bad_version", err.Error())

		return
	case errors.Is(err, ErrUpdatePending):
		writeError(w, http.StatusConflict, "update_pending", err.Error())

		return
	case err != nil:
		s.serverError(w, "ask for an update", err)

		return
	}

	info, err := s.UpdateInfo(time.Now())
	if err != nil {
		s.serverError(w, "read update info", err)

		return
	}

	writeJSON(w, http.StatusAccepted, info)
}
