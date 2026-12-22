package panel

import (
	"context"
	"maps"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// kidsTimeEvery is how often the kids devices' schedules are read: a window start is told within it.
const kidsTimeEvery = 30 * time.Second

// watchKidsTime tells when a kids device's schedule starts a time without internet, until ctx ends.
func (o *Ops) watchKidsTime(ctx context.Context) {
	ticker := time.NewTicker(kidsTimeEvery)
	defer ticker.Stop()

	for {
		o.kidsTimeRound(ctx, time.Now())

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// kidsTimeRound tells about the kids devices whose schedule started a time without internet since the last
// round, with a "+30 min" button.
func (o *Ops) kidsTimeRound(ctx context.Context, now time.Time) {
	devs, _ := o.devices.Snapshot()
	lang := o.lang()

	for _, d := range o.notify.kidsStarted(devs, now) {
		more := choice{label: tr(lang, "+30 хв", "+30 min"), action: buttonAction{kind: buttonMoreTime, device: d.ID}}
		o.notify.notifyButtons(ctx, eventKidsTime, kidsTimeText(&d, now, lang), o.offer(more))
	}
}

// kidsStarted records whether each kids device's schedule blocks it at now and returns those it newly
// blocks. The first round only records, and an override the user set is their decision already.
func (n *notifier) kidsStarted(devs []storedDevice, now time.Time) []storedDevice {
	n.mu.Lock()
	defer n.mu.Unlock()

	seen := make(map[string]bool, len(devs))

	var started []storedDevice

	for _, d := range devs {
		if d.profile() != ProfileKids || d.Schedule == nil {
			continue
		}

		seen[d.ID] = true
		blocked := d.Schedule.rule().ModeAt(now) == rulefile.ModeBlocked
		was, known := n.kidsBlocked[d.ID]
		n.kidsBlocked[d.ID] = blocked

		if known && !was && blocked && d.activeOverride(now) == nil {
			started = append(started, d)
		}
	}

	maps.DeleteFunc(n.kidsBlocked, func(id string, _ bool) bool { return !seen[id] })

	return started
}

func kidsTimeText(d *storedDevice, now time.Time, lang string) string {
	name := d.Name
	if name == "" {
		name = d.IP()
	}

	text := tr(lang, "spikehog: на пристрої «"+name+"» за розкладом почався час без інтернету",
		"spikehog: the schedule started a time without internet on “"+name+"”")

	if s, ok := d.timetable(now); ok {
		if end, ok := s.NextChange(now); ok {
			layout := clockFormat
			if end.Sub(now) >= 24*time.Hour {
				layout = tr(lang, "02.01 ", "2 Jan ") + clockFormat
			}

			text += tr(lang, ", до ", ", until ") + end.Format(layout)
		}
	}

	return text + "."
}
