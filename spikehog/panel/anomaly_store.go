package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	// anomalyKeep and maxAnomalies bound panel/anomalies.json.
	anomalyKeep  = 7 * day
	maxAnomalies = 100
	// anomalyMergeWithin: a finding again within this of the last one is the same finding, grown.
	anomalyMergeWithin = time.Hour
	maxAnomalyMutes    = 200
	anomalyIDBytes     = 8
)

// Anomaly is a finding as the panel keeps it.
type Anomaly struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Device is the id of the device at IP, empty when none is known.
	Device string `json:"device,omitempty"`
	IP     string `json:"ip"`
	// Domain is the site of a tunnel.
	Domain string `json:"domain,omitempty"`
	// Count: dga — sites that do not exist; tunnel — long random names; flood — queries in 10 minutes.
	Count int `json:"count"`
	// Baseline is a flood's usual queries in 10 minutes.
	Baseline int       `json:"baseline,omitempty"`
	Examples []string  `json:"examples,omitempty"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
}

// muteKey is what a mute silences: one kind on one device (and one site, for a tunnel).
func (a Anomaly) muteKey() string {
	who := a.Device
	if who == "" {
		who = a.IP
	}

	return a.Kind + " " + who + " " + a.Domain
}

type anomaliesFile struct {
	Findings []Anomaly `json:"findings"`
	Muted    []string  `json:"muted,omitempty"`
}

// ErrAnomalyNotFound: no finding has the id.
var ErrAnomalyNotFound = errors.New("anomaly not found")

// anomalyStore is panel/anomalies.json.
type anomalyStore struct {
	mu   sync.Mutex
	path string
}

func newAnomalyStore(panelDir string) *anomalyStore {
	return &anomalyStore{path: filepath.Join(panelDir, "anomalies.json")}
}

func (s *anomalyStore) read() (anomaliesFile, error) {
	var f anomaliesFile

	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return f, nil
	case err != nil:
		return f, fmt.Errorf("read anomalies: %w", err)
	}

	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("parse anomalies: %w", err)
	}

	return f, nil
}

func (s *anomalyStore) write(f anomaliesFile) error {
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode anomalies: %w", err)
	}

	return writeFileAtomic(s.path, raw, secretFileMode)
}

// List returns the findings of the last anomalyKeep, newest first, and how many mutes there are.
func (s *anomalyStore) List(now time.Time) ([]Anomaly, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := s.read()
	if err != nil {
		return nil, 0, err
	}

	return fresh(f.Findings, now), len(f.Muted), nil
}

func fresh(findings []Anomaly, now time.Time) []Anomaly {
	out := slices.DeleteFunc(slices.Clone(findings), func(a Anomaly) bool { return now.Sub(a.Last) > anomalyKeep })
	slices.SortFunc(out, func(a, b Anomaly) int { return b.Last.Compare(a.Last) })

	return out[:min(len(out), maxAnomalies)]
}

// Record adds a pass's findings; one that repeats a finding of the last hour grows it instead. It returns
// the findings that are new and not muted.
func (s *anomalyStore) Record(found []Anomaly, now time.Time) ([]Anomaly, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := s.read()
	if err != nil {
		return nil, err
	}

	var added []Anomaly

	for _, a := range found {
		if slices.Contains(f.Muted, a.muteKey()) {
			continue
		}

		i := slices.IndexFunc(f.Findings, func(old Anomaly) bool {
			return old.muteKey() == a.muteKey() && a.First.Sub(old.Last) <= anomalyMergeWithin
		})
		if i >= 0 {
			old := &f.Findings[i]
			old.Last, old.Count, old.Baseline = a.Last, max(old.Count, a.Count), a.Baseline

			continue
		}

		if a.ID, err = randomHex(anomalyIDBytes); err != nil {
			return nil, err
		}

		f.Findings = append(f.Findings, a)
		added = append(added, a)
	}

	f.Findings = fresh(f.Findings, now)

	return added, s.write(f)
}

// Dismiss removes a finding; mute also silences its kind on its device (and its site) from now on.
func (s *anomalyStore) Dismiss(id string, mute bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := s.read()
	if err != nil {
		return err
	}

	i := slices.IndexFunc(f.Findings, func(a Anomaly) bool { return a.ID == id })
	if i < 0 {
		return ErrAnomalyNotFound
	}

	if key := f.Findings[i].muteKey(); mute && !slices.Contains(f.Muted, key) {
		f.Muted = append(f.Muted, key)
		f.Muted = f.Muted[max(0, len(f.Muted)-maxAnomalyMutes):]
	}

	f.Findings = slices.Delete(f.Findings, i, i+1)

	return s.write(f)
}

// Unmute forgets every mute.
func (s *anomalyStore) Unmute() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := s.read()
	if err != nil {
		return err
	}

	f.Muted = nil

	return s.write(f)
}

// findAnomalies runs one pass over the last anomalyWindow of the query log, records what it finds and
// tells the user about the new findings.
func (o *Ops) findAnomalies(ctx context.Context, now time.Time) error {
	window, err := o.queries.Window(ctx, now.Add(-anomalyWindow))
	if err != nil {
		return err
	}

	activity, err := o.activity.get(ctx, o.queries, now)
	if err != nil {
		return err
	}

	found := detectAnomalies(window, usualQueries(activity, window, now))
	if len(found) == 0 {
		return nil
	}

	ids := o.devices.IDsByIP()
	anomalies := make([]Anomaly, 0, len(found))

	for _, f := range found {
		anomalies = append(anomalies, Anomaly{
			Kind: f.Kind, Device: ids[f.IP], IP: f.IP, Domain: f.Domain, Count: f.Count, Baseline: f.Baseline,
			Examples: f.Examples, First: now.Add(-anomalyWindow), Last: now,
		})
	}

	added, err := o.anomalies.Record(anomalies, now)
	if err != nil {
		return err
	}

	names := o.devices.NamesByIP()
	lang := o.lang()
	for _, a := range added {
		o.log.Info("Ops.findAnomalies: a device behaves unusually", "kind", a.Kind, "ip", a.IP, "count", a.Count)
		o.notify.notify(ctx, eventAnomaly, anomalyText(a, names[a.IP], lang))
	}

	return nil
}

// watchAnomalies runs a pass every anomalyWindow until ctx ends.
func (o *Ops) watchAnomalies(ctx context.Context) {
	ticker := time.NewTicker(anomalyWindow)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := o.findAnomalies(ctx, now); err != nil && ctx.Err() == nil {
				o.log.Error("Ops.watchAnomalies: the pass failed", "error", err)
			}
		}
	}
}

// anomalyText is the notification for a new finding, in lang.
func anomalyText(a Anomaly, name, lang string) string {
	device := a.IP
	if name != "" {
		device = name + " (" + a.IP + ")"
	}

	switch a.Kind {
	case AnomalyDGA:
		return fmt.Sprintf(tr(lang,
			"spikehog: %s за 10 хвилин звертався до %d сайтів, яких не існує. Так поводиться "+
				"шкідлива програма, що шукає свій сервер. Перегляньте журнал пристрою в панелі.",
			"spikehog: %s asked for %d sites that do not exist in 10 minutes. Malware looking for its server "+
				"behaves like this. Look at the device's journal in the panel."), device, a.Count)
	case AnomalyTunnel:
		return fmt.Sprintf(tr(lang,
			"spikehog: %s за 10 хвилин надіслав %d довгих випадкових імен до %s. Так через DNS "+
				"можуть виносити дані; так само працюють деякі антивіруси й VPN. Перегляньте журнал пристрою в панелі.",
			"spikehog: %s sent %d long random names under %s in 10 minutes. Data can be carried out through DNS "+
				"like this; some antivirus programs and VPNs work the same way. Look at the device's journal in the panel."),
			device, a.Count, a.Domain)
	default:
		return fmt.Sprintf(tr(lang,
			"spikehog: %s за 10 хвилин зробив %d запитів, а зазвичай близько %d. Перегляньте журнал пристрою в панелі.",
			"spikehog: %s made %d queries in 10 minutes, where about %d is usual. Look at the device's journal in the panel."),
			device, a.Count, a.Baseline)
	}
}
