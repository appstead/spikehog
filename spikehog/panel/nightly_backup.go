package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

const (
	// nightlyBackupHour is the local hour from which a day's backup is written; a machine that was off then
	// writes it at the first round after.
	nightlyBackupHour = 3
	// nightlyBackupKeep is how many days of backups stay; a backup is a few KB, at most maxBackupBytes.
	nightlyBackupKeep = 7
	// nightlyBackupEvery is how often the round looks whether today's backup is due.
	nightlyBackupEvery = 10 * time.Minute
)

// nightlyBackupName is the only name the panel writes, reads or deletes in the backups directory.
var nightlyBackupName = regexp.MustCompile(`^spikehog-backup-\d{4}-\d{2}-\d{2}\.json$`)

// nightlyBackups are the backups the panel writes by itself, in <panel>/backups.
type nightlyBackups struct {
	dir string

	mu sync.Mutex
	// failedDay: the day a write failed; it is not tried again that day, so a full disk is logged once.
	failedDay string
}

func newNightlyBackups(panelDir string) *nightlyBackups {
	return &nightlyBackups{dir: filepath.Join(panelDir, "backups")}
}

// NightlyBackup is one backup file, as GET /api/backup/nightly lists it.
type NightlyBackup struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Size    int64     `json:"size"`
}

// watchBackups writes a backup a day, until ctx ends.
func (o *Ops) watchBackups(ctx context.Context) {
	ticker := time.NewTicker(nightlyBackupEvery)
	defer ticker.Stop()

	for {
		o.backupRound(time.Now())

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// backupRound writes today's backup once its hour has come, and keeps the last nightlyBackupKeep.
func (o *Ops) backupRound(now time.Time) {
	if now.Hour() < nightlyBackupHour {
		return
	}

	nb := o.nightly
	day := now.Format(time.DateOnly)
	path := filepath.Join(nb.dir, "spikehog-backup-"+day+".json")

	nb.mu.Lock()
	defer nb.mu.Unlock()

	if nb.failedDay == day {
		return
	}

	if _, err := os.Stat(path); err == nil {
		return
	}

	size, err := o.writeNightlyBackup(path, now)
	if err != nil {
		nb.failedDay = day
		o.log.Error("Ops.backupRound: the nightly backup is not written", "day", day, "error", err)

		return
	}

	o.log.Info("Ops.backupRound: nightly backup written", "day", day, "bytes", size)

	if err := nb.prune(); err != nil {
		o.log.Error("Ops.backupRound: old backups are not removed", "error", err)
	}
}

func (o *Ops) writeNightlyBackup(path string, now time.Time) (int, error) {
	b, err := o.Backup(now)
	if err != nil {
		return 0, err
	}

	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return 0, fmt.Errorf("encode the backup: %w", err)
	}

	if err := writeFileAtomic(path, raw, secretFileMode); err != nil {
		return 0, err
	}

	return len(raw), nil
}

// prune removes all but the newest nightlyBackupKeep backups; names sort by their date.
func (nb *nightlyBackups) prune() error {
	names, err := nb.names()
	if err != nil {
		return err
	}

	var errs []error

	for _, name := range names[min(len(names), nightlyBackupKeep):] {
		if err := os.Remove(filepath.Join(nb.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// names are the backup files, newest first.
func (nb *nightlyBackups) names() ([]string, error) {
	entries, err := os.ReadDir(nb.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read %s: %w", nb.dir, err)
	}

	var names []string

	for _, e := range entries {
		if e.Type().IsRegular() && nightlyBackupName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}

	slices.Sort(names)
	slices.Reverse(names)

	return names, nil
}

// List returns the backups, newest first; at most nightlyBackupKeep, as prune leaves.
func (nb *nightlyBackups) List() ([]NightlyBackup, error) {
	names, err := nb.names()
	if err != nil {
		return nil, err
	}

	out := make([]NightlyBackup, 0, min(len(names), nightlyBackupKeep))

	for _, name := range names[:min(len(names), nightlyBackupKeep)] {
		info, err := os.Stat(filepath.Join(nb.dir, name))
		if err != nil {
			continue // removed meanwhile
		}

		out = append(out, NightlyBackup{Name: name, Created: info.ModTime().UTC(), Size: info.Size()})
	}

	return out, nil
}

// errNoBackup: no backup file of that name.
var errNoBackup = errors.New("no such backup")

// Read returns one backup file; name must be one List gives. The path is built from the directory's own
// entry, never from name.
func (nb *nightlyBackups) Read(name string) ([]byte, error) {
	names, err := nb.names()
	if err != nil {
		return nil, err
	}

	i := slices.Index(names, name)
	if i < 0 {
		return nil, errNoBackup
	}

	path := filepath.Join(nb.dir, names[i])

	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoBackup
	}

	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", name, err)
	}

	if !info.Mode().IsRegular() || info.Size() > maxBackupBytes {
		return nil, errNoBackup
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}

	return raw, nil
}

// nightlyBackupRoutes are /api/backup/nightly, inside the session group; restoring one is POST /api/backup.
func (s *Server) nightlyBackupRoutes(r chi.Router) {
	r.Get("/", s.handleNightlyBackups)
	r.Get("/file", s.handleNightlyBackup)
}

// handleNightlyBackups serves GET /api/backup/nightly.
func (s *Server) handleNightlyBackups(w http.ResponseWriter, _ *http.Request) {
	list, err := s.nightly.List()
	if err != nil {
		s.serverError(w, "list the nightly backups", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"backups": list})
}

// handleNightlyBackup serves GET /api/backup/nightly/file?name=…: one backup, as a file to download or to
// restore through POST /api/backup.
func (s *Server) handleNightlyBackup(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")

	raw, err := s.nightly.Read(name)
	if errors.Is(err, errNoBackup) {
		writeError(w, http.StatusNotFound, "no_backup", errNoBackup.Error())

		return
	}

	if err != nil {
		s.serverError(w, "read a nightly backup", err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(raw)
}
