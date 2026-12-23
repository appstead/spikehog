package blockyconf

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

const (
	// maxCrashes within crashWindow on the same settings: a list too large for the board's memory brings
	// Blocky down minutes after its start, again after every restart.
	maxCrashes  = 3
	crashWindow = 15 * time.Minute
)

// crashRecord counts Blocky's crashes on the settings with Hash. It is a file because a late crash ends
// spikehog-dns too, for the container or systemd to start it again.
type crashRecord struct {
	Hash string      `json:"hash"`
	At   []time.Time `json:"at"`
}

// countCrash records a crash now and returns how many the settings with hash had within crashWindow. A
// record that cannot be kept is only logged: the count then starts over.
func (s *Supervisor) countCrash(hash string) int {
	rec, err := readCrashes(s.Paths)
	if err != nil {
		s.Log.Warn("blockyconf.Supervisor: the record of crashes is unreadable; starting a new one", "error", err)
	}

	if rec.Hash != hash {
		rec = crashRecord{Hash: hash}
	}

	now := s.Now().UTC()
	// a board without a battery clock can write times from the future
	rec.At = slices.DeleteFunc(rec.At, func(t time.Time) bool { return t.After(now) || now.Sub(t) >= crashWindow })
	rec.At = append(rec.At, now)

	b, err := json.Marshal(rec)
	if err == nil {
		err = writeFile(s.Paths.crashes(), b)
	}
	if err != nil {
		s.Log.Warn("blockyconf.Supervisor: cannot record a crash of the DNS server", "error", err)
	}

	return len(rec.At)
}

func readCrashes(p Paths) (crashRecord, error) {
	b, err := os.ReadFile(p.crashes())
	if errors.Is(err, os.ErrNotExist) {
		return crashRecord{}, nil
	}
	if err != nil {
		return crashRecord{}, fmt.Errorf("read %s: %w", p.crashes(), err)
	}

	var rec crashRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return crashRecord{}, fmt.Errorf("parse %s: %w", p.crashes(), err)
	}

	return rec, nil
}
