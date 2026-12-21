package panel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

const (
	backupFormat  = "spikehog-backup"
	backupVersion = 1
	// maxBackupBytes fits maxRules rules and maxDevices devices with room to spare.
	maxBackupBytes = 4 << 20

	codeBadBackup = "bad_backup"
)

// backupFile is what the panel keeps that a new install cannot find again by itself. The password is
// not in it. On restore a missing field keeps what is there; an empty one empties it.
type backupFile struct {
	Format    string    `json:"format"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt,omitzero"`
	// Rules are the panel's own rules; config/'s stay where they are.
	Rules []backupRule `json:"rules"`
	// Devices are those the user named, typed or gave a profile; a restore adds or updates them.
	Devices []BackupDevice `json:"devices"`
	// Settings are the panel's settings for the DNS server, as PUT /api/settings takes them; {} is
	// config.yml's.
	Settings    *settingsChange `json:"settings"`
	Preferences *Preferences    `json:"preferences"`
}

type backupRule struct {
	Domain  string     `json:"domain"`
	Action  RuleAction `json:"action"`
	AddedAt time.Time  `json:"addedAt,omitzero"`
}

type restoreResult struct {
	Rules    int  `json:"rules"`
	Devices  int  `json:"devices"`
	Settings bool `json:"settings"`
}

// handleBackup serves GET /api/backup as a file to download.
func (s *Server) handleBackup(w http.ResponseWriter, _ *http.Request) {
	now := time.Now().UTC()
	b := backupFile{
		Format: backupFormat, Version: backupVersion, CreatedAt: now,
		Rules: []backupRule{}, Devices: s.devices.Customized(), Settings: &settingsChange{},
	}

	for _, r := range s.rules.Stored() {
		b.Rules = append(b.Rules, backupRule{Domain: r.Domain, Action: r.Action, AddedAt: r.AddedAt})
	}

	if b.Devices == nil {
		b.Devices = []BackupDevice{}
	}

	raw, err := blockyconf.ReadSettings(s.settings.paths)
	if err != nil {
		s.serverError(w, "read settings", err)

		return
	}

	if st, err := blockyconf.ParseSettings(raw); err != nil {
		s.log.Warn("Server.handleBackup: the saved settings are invalid and are left out", "error", err)
	} else {
		b.Settings = changeFromSettings(st)
	}

	prefs, err := s.prefs.Get()
	if err != nil {
		s.serverError(w, "read preferences", err)

		return
	}

	b.Preferences = &prefs

	body, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		s.serverError(w, "encode the backup", err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="spikehog-backup-`+now.Format(time.DateOnly)+`.json"`)
	_, _ = w.Write(body)
}

// changeFromSettings spells settings the way PUT /api/settings takes them.
func changeFromSettings(st blockyconf.Settings) *settingsChange {
	c := &settingsChange{
		Rebinding: st.Rebinding, Prefetching: st.Prefetching, LogRetentionDays: st.LogRetentionDays,
	}

	if len(st.Upstreams) > 0 {
		parsed := make([]string, 0, len(st.Upstreams))
		for _, u := range st.Upstreams {
			if p, err := config.ParseUpstream(u); err == nil {
				parsed = append(parsed, p.String())
			}
		}

		provider := providerOf(parsed)
		c.Provider = &provider

		if provider == ProviderCustom {
			c.Servers = st.Upstreams
		}
	}

	if st.BlockType != "" {
		c.BlockType = &st.BlockType
	}

	if st.RefreshPeriod != nil {
		sec := int(*st.RefreshPeriod / time.Second)
		c.RefreshPeriodSec = &sec
	}

	if st.DefaultGroups != nil {
		c.BlockBypass = new(slices.Contains(st.DefaultGroups, dohGroup))
	}

	if level := nrdOfSettings(st); level != "" {
		c.NRD = &level
	}

	if len(st.LocalNames) > 0 {
		suffix, names := localNamesOf(st)
		c.LocalSuffix, c.LocalNames = &suffix, &names
	}

	return c
}

// handleRestore serves POST /api/backup: puts a backup in place. Everything is checked before anything
// is written, so only a disk failure can leave it half done.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	b, ok := readBackup(w, r)
	if !ok {
		return
	}

	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()

	settings, settingsChanged, ok := s.restoredSettings(w, b.Settings)
	if !ok {
		return
	}

	if !s.restoreRules(w, b.Rules) {
		return
	}

	if _, err := s.devices.Import(b.Devices); err != nil {
		s.serverError(w, "restore devices", err)

		return
	}

	if settingsChanged {
		if err := writeFileAtomic(s.settings.paths.Settings(), settings, secretFileMode); err != nil {
			s.serverError(w, "restore settings", err)

			return
		}

		s.settingsSaved()
	}

	if b.Preferences != nil {
		// HTTPS depends on this machine's CA being trusted, not the one the backup was made with
		restored := *b.Preferences
		cur, err := s.prefs.Get()
		if err != nil { // HTTPS only stays off: the side that cannot lock anyone out
			s.log.Warn("Server.handleRestore: current preferences unreadable; HTTPS only is off", "error", err)
		}
		restored.HTTPSOnly, restored.HSTS = cur.HTTPSOnly, cur.HSTS

		if err := s.prefs.Set(restored); err != nil {
			s.serverError(w, "restore preferences", err)

			return
		}
	}

	if _, err := s.syncProfiles(); err != nil {
		s.serverError(w, "write profiles", err)

		return
	}

	// the background sync tries again within a minute; the devices are restored either way
	if _, err := s.syncCategoriesLocked(); err != nil {
		s.log.Error("Server.handleRestore: giving the DNS server the categories failed", "error", err)
	}

	s.log.Info("backup restored", "rules", len(b.Rules), "devices", len(b.Devices),
		"settingsChanged", settingsChanged, "client", clientAddr(r))
	writeJSON(w, http.StatusOK, restoreResult{Rules: len(b.Rules), Devices: len(b.Devices), Settings: settingsChanged})
}

// readBackup decodes a backup and checks what can be checked without the stores.
func readBackup(w http.ResponseWriter, r *http.Request) (backupFile, bool) {
	var b backupFile

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBackupBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&b); err != nil {
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the backup is too large")

			return b, false
		}

		writeError(w, http.StatusUnprocessableEntity, codeBadBackup, "not a spikehog backup")

		return b, false
	}

	if b.Format != backupFormat || b.Version != backupVersion {
		writeError(w, http.StatusUnprocessableEntity, codeBadBackup, "not a spikehog backup of a known version")

		return b, false
	}

	if err := checkBackupDevices(b.Devices); err != nil {
		writeError(w, http.StatusUnprocessableEntity, codeBadBackup, err.Error())

		return b, false
	}

	return b, true
}

// checkBackupDevices says what is wrong with devices from a file, before anything is written.
func checkBackupDevices(devs []BackupDevice) error {
	if len(devs) > maxDevices {
		return errors.New("too many devices")
	}

	for _, d := range devs {
		if _, err := d.stored(); err != nil {
			return fmt.Errorf("device: %w", err)
		}
	}

	return nil
}

// restoredSettings checks the backup's settings with Blocky's loader. changed is false when there are
// none, or they are what is saved: then the DNS server need not restart. Callers hold s.settings.mu.
func (s *Server) restoredSettings(w http.ResponseWriter, change *settingsChange) ([]byte, bool, bool) {
	if change == nil {
		return nil, false, true
	}

	// a restore replaces the saved settings, so its change applies to config.yml alone
	base, _ := s.loadWith(nil)

	next, code, err := applyChange(baseOf(nil, base), *change)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, code, "settings: "+err.Error())

		return nil, false, false
	}

	if _, err := s.loadWith(next); err != nil {
		s.log.Warn("Server.handleRestore: Blocky would reject the backup's settings", "error", err)
		writeError(w, http.StatusUnprocessableEntity, codeBadSettings, "the DNS server cannot run with these settings")

		return nil, false, false
	}

	current, err := blockyconf.ReadSettings(s.settings.paths)
	if err != nil {
		s.serverError(w, "read settings", err)

		return nil, false, false
	}

	return next, !bytes.Equal(current, next), true
}

// restoreRules replaces the panel's rules unless the backup has none listed.
func (s *Server) restoreRules(w http.ResponseWriter, in []backupRule) bool {
	if in == nil {
		return true
	}

	rules := make([]Rule, 0, len(in))
	for _, r := range in {
		rules = append(rules, Rule{Domain: r.Domain, Action: r.Action, AddedAt: r.AddedAt})
	}

	err := s.rules.Replace(rules)

	switch {
	case errors.Is(err, ErrBadDomain), errors.Is(err, ErrTooBroad), errors.Is(err, ErrTooManyRules),
		errors.Is(err, errUnknownAction):
		writeError(w, http.StatusUnprocessableEntity, codeBadBackup, "rule: "+err.Error())

		return false
	case err != nil:
		s.serverError(w, "restore rules", err)

		return false
	}

	return true
}
