package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	reportPeriod = 7 * day
	// reportTop bounds each list of the report; maxReportNewDevices, the new devices it names.
	reportTop           = 5
	maxReportNewDevices = 10
	// reportPartialSlack: a log that starts this little after the period does still cover it.
	reportPartialSlack = time.Hour
	// reportCacheFor: the overview asks often, and 7 days of the log are a lot of rows for a Raspberry Pi.
	reportCacheFor = 10 * time.Minute
	reportEvery    = time.Minute
	// reportSendWithin: a report not sent within its hour (the panel was down) waits for the next week.
	reportSendWithin = time.Hour

	maxWeekday     = 6
	maxHour        = 23
	daysInWeek     = 7
	percent        = 100
	digitsPerGroup = 3
)

// ErrBadReportTime: the report goes out on a weekday 0 (Sunday) to 6, at an hour 0 to 23.
var ErrBadReportTime = errors.New("weekday is 0 (Sunday) to 6 and hour is 0 to 23")

// ReportSchedule is when the weekly report goes out, in the machine's time zone (TZ).
type ReportSchedule struct {
	Weekday int `json:"weekday"` // 0 is Sunday, as time.Weekday
	Hour    int `json:"hour"`
}

func (s ReportSchedule) valid() error {
	if s.Weekday < 0 || s.Weekday > maxWeekday || s.Hour < 0 || s.Hour > maxHour {
		return ErrBadReportTime
	}

	return nil
}

// last is the latest moment the schedule names at or before now, in now's location.
func (s ReportSchedule) last(now time.Time) time.Time {
	back := (int(now.Weekday()) - s.Weekday + daysInWeek) % daysInWeek
	slot := time.Date(now.Year(), now.Month(), now.Day()-back, s.Hour, 0, 0, 0, now.Location())

	if slot.After(now) {
		slot = time.Date(now.Year(), now.Month(), now.Day()-back-daysInWeek, s.Hour, 0, 0, 0, now.Location())
	}

	return slot
}

// WeeklyReport is the last 7 days of the network. From is where the data starts: later than 7 days ago
// when the log keeps less (Partial).
type WeeklyReport struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Partial bool      `json:"partial"`
	// Queries, Blocked and Threats are the journal's counts for the same window.
	Queries    int           `json:"queries"`
	Blocked    int           `json:"blocked"`
	Threats    int           `json:"threats"`
	TopBlocked []DomainCount `json:"topBlocked"`
	// ThreatDevices are the devices with the most threats blocked; Count is theirs.
	ThreatDevices []ReportDevice `json:"threatDevices"`
	// NewDevices are the latest of NewDeviceCount devices first seen in the 7 days.
	NewDevices     []ReportDevice `json:"newDevices"`
	NewDeviceCount int            `json:"newDeviceCount"`
	// Anomalies are the findings of the anomaly passes in the 7 days.
	Anomalies int `json:"anomalies"`
}

// ReportDevice is a device as the report names it: ID is empty for an address no device is known at.
type ReportDevice struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	IP    string `json:"ip"`
	Count int    `json:"count,omitempty"`
}

func (d ReportDevice) label() string {
	if d.Name != "" {
		return d.Name
	}

	return d.IP
}

// reportCache keeps the last report the overview asked for.
type reportCache struct {
	mu     sync.Mutex
	at     time.Time
	report WeeklyReport
}

// Report is the weekly report as of now, at most reportCacheFor old.
func (o *Ops) Report(ctx context.Context) (WeeklyReport, error) {
	o.reportCache.mu.Lock()
	defer o.reportCache.mu.Unlock()

	now := time.Now()
	if !o.reportCache.at.IsZero() && now.Sub(o.reportCache.at) < reportCacheFor {
		return o.reportCache.report, nil
	}

	r, err := o.weeklyReport(ctx, now)
	if err != nil {
		return WeeklyReport{}, err
	}

	o.reportCache.at, o.reportCache.report = now, r

	return r, nil
}

// weeklyReport builds the report for the 7 days before now.
func (o *Ops) weeklyReport(ctx context.Context, now time.Time) (WeeklyReport, error) {
	start := now.Add(-reportPeriod)
	r := WeeklyReport{From: start, To: now, TopBlocked: []DomainCount{}, ThreatDevices: []ReportDevice{}}

	oldest, ok, err := o.queries.Oldest(ctx)
	if err != nil {
		return WeeklyReport{}, err
	}

	switch {
	case !ok:
		r.From, r.Partial = now, true
	case oldest.After(start.Add(reportPartialSlack)):
		r.From, r.Partial = oldest.Truncate(time.Second), true
	}

	counts, err := o.queries.Counts(ctx, QueryFilter{Since: start})
	if err != nil {
		return WeeklyReport{}, err
	}

	r.Queries, r.Blocked, r.Threats = counts.All, counts.Blocked, counts.Threats

	if top, err := o.queries.TopBlocked(ctx, start, reportTop); err != nil {
		return WeeklyReport{}, err
	} else if top != nil {
		r.TopBlocked = top
	}

	threats, err := o.queries.ThreatsByClient(ctx, start, reportTop)
	if err != nil {
		return WeeklyReport{}, err
	}

	ids, names := o.devices.IDsByIP(), o.devices.NamesByIP()
	for _, c := range threats {
		r.ThreatDevices = append(r.ThreatDevices, ReportDevice{ID: ids[c.IP], Name: names[c.IP], IP: c.IP, Count: c.Count})
	}

	r.NewDevices, r.NewDeviceCount = o.newDevicesSince(start)

	found, _, err := o.anomalies.List(now)
	if err != nil {
		return WeeklyReport{}, err
	}

	for _, a := range found {
		if !a.Last.Before(start) {
			r.Anomalies++
		}
	}

	return r, nil
}

// newDevicesSince are the devices first seen at or after start, latest first, and how many there are.
func (o *Ops) newDevicesSince(start time.Time) ([]ReportDevice, int) {
	devices, _ := o.devices.Snapshot()
	devices = slices.DeleteFunc(devices, func(d storedDevice) bool { return d.FirstSeen.Before(start) })
	slices.SortFunc(devices, func(a, b storedDevice) int { return b.FirstSeen.Compare(a.FirstSeen) })

	out := make([]ReportDevice, 0, min(len(devices), maxReportNewDevices))
	for _, d := range devices[:min(len(devices), maxReportNewDevices)] {
		out = append(out, ReportDevice{ID: d.ID, Name: d.Name, IP: d.IP()})
	}

	return out, len(devices)
}

// handleReport serves GET /api/report: the last 7 days, for the overview.
func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	report, err := s.Report(r.Context())
	if err != nil {
		s.serverError(w, "build the weekly report", err)

		return
	}

	writeJSON(w, http.StatusOK, report)
}

// reportState is panel/report.json: when the last weekly report went out, so a restart sends it once.
type reportState struct {
	mu   sync.Mutex
	path string
}

type reportStateFile struct {
	LastSent time.Time `json:"lastSent"`
}

func newReportState(panelDir string) *reportState {
	return &reportState{path: filepath.Join(panelDir, "report.json")}
}

func (s *reportState) lastSent() (time.Time, error) {
	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return time.Time{}, nil
	case err != nil:
		return time.Time{}, fmt.Errorf("read report state: %w", err)
	}

	var f reportStateFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return time.Time{}, fmt.Errorf("parse report state: %w", err)
	}

	return f.LastSent, nil
}

// claim records now as the last send when the slot has not been sent yet; it reports whether it did.
func (s *reportState) claim(slot, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	last, err := s.lastSent()
	if err != nil {
		return false, err
	}

	if !last.Before(slot) {
		return false, nil
	}

	raw, err := json.Marshal(reportStateFile{LastSent: now.UTC()})
	if err != nil {
		return false, fmt.Errorf("encode report state: %w", err)
	}

	return true, writeFileAtomic(s.path, raw, secretFileMode)
}

// watchReport sends the weekly report at its hour until ctx ends.
func (o *Ops) watchReport(ctx context.Context) {
	ticker := time.NewTicker(reportEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			o.reportRound(ctx, now)
		}
	}
}

// reportRound sends the report when its hour has come and it has not gone out for it yet.
func (o *Ops) reportRound(ctx context.Context, now time.Time) {
	cfg, err := o.notify.store.Get()
	if err != nil {
		o.log.Error("Ops.reportRound: the notification settings cannot be read", "error", err)

		return
	}

	slot := cfg.Report.last(now)
	if !cfg.configured() || !cfg.Events.Report || now.Sub(slot) >= reportSendWithin {
		return
	}

	if last, err := o.reportState.lastSent(); err == nil && !last.Before(slot) {
		return
	}

	began := time.Now()

	r, err := o.weeklyReport(ctx, now)
	if err != nil {
		o.log.Error("Ops.reportRound: the report cannot be built", "error", err)

		return
	}

	// claimed before it is sent: a channel that fails is not tried again every minute of the hour
	claimed, err := o.reportState.claim(slot, now)
	if err != nil {
		o.log.Error("Ops.reportRound: cannot record the report", "error", err)

		return
	}
	if !claimed {
		return
	}

	sent := o.notify.notify(ctx, eventReport, reportText(r, now.Location(), o.lang()))
	o.log.Info("Ops.reportRound: weekly report", "sent", sent == deliverySent, "queries", r.Queries, "partial", r.Partial,
		"took", time.Since(began).Round(time.Millisecond))
}

// reportText is the weekly report as a message in lang; dates are in loc.
func reportText(r WeeklyReport, loc *time.Location, lang string) string {
	var b strings.Builder

	num := func(n int) string { return groupDigits(n, tr(lang, " ", ",")) }
	date := tr(lang, "02.01", "2 Jan")

	// the week it covers, even when the log reaches back less far (the last line says so)
	fmt.Fprintf(&b, tr(lang, "spikehog · тиждень %s–%s\n", "spikehog · week %s–%s\n"),
		r.To.Add(-reportPeriod).In(loc).Format(date), r.To.In(loc).Format(date))

	if r.Queries == 0 {
		b.WriteString(tr(lang, "Запитів не було.\n", "No queries.\n"))
	} else {
		fmt.Fprintf(&b, tr(lang, "Запитів: %s, заблоковано %s (%d%%).\n", "Queries: %s, blocked %s (%d%%).\n"),
			num(r.Queries), num(r.Blocked), int(math.Round(float64(r.Blocked)*percent/float64(r.Queries))))
	}

	if r.Threats == 0 {
		b.WriteString(tr(lang, "Загроз не було.\n", "No threats.\n"))
	} else {
		fmt.Fprintf(&b, tr(lang, "Зупинено загроз: %s — %s.\n", "Threats stopped: %s, on %s.\n"),
			num(r.Threats), joinDevices(r.ThreatDevices, num))
	}

	if len(r.TopBlocked) > 0 {
		top := make([]string, 0, len(r.TopBlocked))
		for _, d := range r.TopBlocked {
			top = append(top, d.Domain+" ("+num(d.Queries)+")")
		}

		b.WriteString(tr(lang, "Найчастіше блокувалися: ", "Blocked most: ") + strings.Join(top, ", ") + ".\n")
	}

	if r.NewDeviceCount > 0 {
		fmt.Fprintf(&b, tr(lang, "Нових пристроїв: %d — %s", "New devices (%d): %s"), r.NewDeviceCount,
			joinDevices(r.NewDevices, nil))
		if more := r.NewDeviceCount - len(r.NewDevices); more > 0 {
			fmt.Fprintf(&b, tr(lang, " і ще %d", " and %d more"), more)
		}

		b.WriteString(".\n")
	}

	if r.Anomalies > 0 {
		fmt.Fprintf(&b, tr(lang, "Незвична поведінка пристроїв: %d — подробиці на огляді в панелі.\n",
			"Unusual device behaviour: %d; the details are on the panel's overview.\n"), r.Anomalies)
	}

	switch days := int(math.Ceil(float64(r.To.Sub(r.From)) / float64(day))); {
	case !r.Partial:
	case days == 0:
		b.WriteString(tr(lang, "Журнал поки порожній.\n", "The journal is empty so far.\n"))
	default:
		fmt.Fprintf(&b, tr(lang, "Звіт лише за %d дн.: журнал зберігає менше ніж тиждень.\n",
			"Only %d of 7 days in the report: the journal keeps less than a week.\n"), days)
	}

	return strings.TrimSuffix(b.String(), "\n")
}

// joinDevices lists the devices by label, each with its count written by num when num is not nil.
func joinDevices(devices []ReportDevice, num func(int) string) string {
	out := make([]string, 0, len(devices))
	for _, d := range devices {
		if num != nil {
			out = append(out, d.label()+" ("+num(d.Count)+")")
		} else {
			out = append(out, d.label())
		}
	}

	return strings.Join(out, ", ")
}

// groupDigits writes n with its thousands apart by sep: 123 456 in Ukrainian, 123,456 in English.
func groupDigits(n int, sep string) string {
	s := strconv.Itoa(n)
	if len(s) <= digitsPerGroup || n < 0 {
		return s
	}

	var b strings.Builder

	lead := len(s) % digitsPerGroup
	if lead > 0 {
		b.WriteString(s[:lead])
	}

	for i := lead; i < len(s); i += digitsPerGroup {
		if b.Len() > 0 {
			b.WriteString(sep)
		}

		b.WriteString(s[i : i+digitsPerGroup])
	}

	return b.String()
}
