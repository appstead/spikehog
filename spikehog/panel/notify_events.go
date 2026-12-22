package panel

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"
)

type notifyEvent int

const (
	eventNewDevice notifyEvent = iota
	eventThreat
	eventDNS
	eventAnomaly
	eventReport
	eventTest
	// eventDHCP: another DHCP server answers while spikehog's serves (dhcp.go); it has no switch.
	eventDHCP
	// eventKidsTime: a kids device's schedule starts a time without internet (kids_time.go).
	eventKidsTime
	// eventSlowDNS: an upstream answers slowly (slow_dns.go).
	eventSlowDNS
)

const (
	// dnsWatchEvery and dnsDownAfter: a DNS server that stops answers no check for twice in a row, so the
	// message goes out within about 40 seconds, and a restart of a few seconds stays quiet.
	dnsWatchEvery = 20 * time.Second
	dnsDownAfter  = 2

	// eventsPerHour caps each kind of message, so a burst of new devices or threats is not a flood.
	eventsPerHour = 10
	// maxNewDeviceMessages per round; more new devices are counted in one message.
	maxNewDeviceMessages = 5

	threatScanLimit  = 100
	threatScanWindow = 5 * time.Minute
)

// notifier decides what to tell the user, and when.
type notifier struct {
	store  *notifyStore
	sender *sender
	bot    *telegramBot
	log    *slog.Logger
	now    func() time.Time

	mu   sync.Mutex
	sent map[notifyEvent][]time.Time
	// threatsFrom and threatLastID: the threats already looked at; threatSeen: device and domain → the day
	// a message went out, so one device asking for one domain all day is one message.
	threatsFrom  time.Time
	threatLastID int64
	threatSeen   map[string]string
	dnsFails     int
	dnsDownSent  bool
	// kidsBlocked: whether each kids device's schedule kept it off the internet at the last round.
	kidsBlocked map[string]bool
}

func newNotifier(panelDir string, log *slog.Logger) *notifier {
	return &notifier{
		store: newNotifyStore(panelDir),
		sender: &sender{
			client:      newNotifyClient(notifyTimeout),
			poll:        newNotifyClient(botPollWait + notifyTimeout),
			telegramAPI: telegramAPI,
		},
		bot:         newTelegramBot(panelDir),
		log:         log,
		now:         time.Now,
		sent:        map[notifyEvent][]time.Time{},
		threatsFrom: time.Now(),
		threatSeen:  map[string]string{},
		kidsBlocked: map[string]bool{},
	}
}

// notify sends text when a channel is set up and the user wants e, within the hourly cap; it reports
// whether a channel took it.
func (n *notifier) notify(ctx context.Context, e notifyEvent, text string) bool {
	return n.notifyButtons(ctx, e, text, nil)
}

// notifyButtons is notify with choices: Telegram shows them as buttons under the message.
func (n *notifier) notifyButtons(ctx context.Context, e notifyEvent, text string, choices []choice) bool {
	cfg, err := n.store.Get()
	if err != nil {
		n.log.Error("notifier.notify: the notification settings cannot be read", "error", err)

		return false
	}

	if !cfg.configured() || !cfg.wants(e) || !n.allow(e) {
		return false
	}

	m := message{text: text}
	if cfg.Telegram != nil && len(choices) > 0 {
		m.buttons = n.bot.buttons.add(choices)
	}

	if err := n.sender.send(ctx, cfg, m); err != nil {
		logSendError(n.log, "notifier.notify", err)

		return false
	}

	return true
}

// allow counts a message of kind e against the last hour's.
func (n *notifier) allow(e notifyEvent) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	now := n.now()
	recent := slices.DeleteFunc(n.sent[e], func(t time.Time) bool { return now.Sub(t) >= time.Hour })

	if len(recent) >= eventsPerHour {
		n.sent[e] = recent
		n.log.Info("notifier.allow: hourly cap reached; a message is dropped", "event", int(e))

		return false
	}

	n.sent[e] = append(recent, now)

	return true
}

// deviceIDs are the ids of the devices known now.
func (o *Ops) deviceIDs() map[string]bool {
	devs, _ := o.devices.Snapshot()

	ids := make(map[string]bool, len(devs))
	for _, d := range devs {
		ids[d.ID] = true
	}

	return ids
}

// notifyNewDevices tells about the devices that are not in before, by name, else by the host name Blocky
// found, else by the brand of their MAC address, and their address.
func (o *Ops) notifyNewDevices(ctx context.Context, before map[string]bool, hostnames map[string]string) {
	devs, _ := o.devices.Snapshot()

	var fresh []storedDevice

	for _, d := range devs {
		if !before[d.ID] {
			fresh = append(fresh, d)
		}
	}

	slices.SortFunc(fresh, func(a, b storedDevice) int { return a.FirstSeen.Compare(b.FirstSeen) })

	lang := o.lang()

	for i, d := range fresh {
		if i == maxNewDeviceMessages {
			o.notify.notify(ctx, eventNewDevice, fmt.Sprintf(tr(lang,
				"spikehog: у мережі ще %d нових пристроїв. Подивіться в панелі.",
				"spikehog: %d more new devices in the network. Look in the panel."), len(fresh)-i))

			return
		}

		name := d.Name
		if name == "" {
			name = hostnames[d.IP()]
		}
		if name == "" {
			if vendor := o.vendors.Vendor(d.MAC); vendor != "" {
				name = tr(lang, "пристрій "+vendor, vendor+" device")
			}
		}

		who := d.IP()
		if name != "" {
			who = name + " (" + d.IP() + ")"
		}

		text := tr(lang, "spikehog: у мережі новий пристрій — ", "spikehog: a new device in the network: ") + who + "."

		var choices []choice

		if d.Quarantined {
			text += tr(lang, " Він у карантині, поки ви не дозволите його в панелі.",
				" It is in quarantine until you allow it in the panel.")
			choices = o.offer(
				choice{label: tr(lang, "Дозволити", "Allow"), action: buttonAction{kind: buttonApprove, device: d.ID}},
				choice{
					label:  tr(lang, "Лишити в карантині", "Keep in quarantine"),
					action: buttonAction{kind: buttonKeep, device: d.ID},
				},
			)
		}

		o.notify.notifyButtons(ctx, eventNewDevice, text, choices)
	}
}

// notifyThreats tells about queries the threats lists blocked since the last round: once per device and
// domain a day.
func (o *Ops) notifyThreats(ctx context.Context) {
	n := o.notify

	cfg, err := n.store.Get()
	if err != nil || !cfg.configured() || !cfg.Events.Threat {
		n.mu.Lock()
		n.threatsFrom = n.now()
		n.mu.Unlock()

		return
	}

	n.mu.Lock()
	since := n.threatsFrom
	if window := n.now().Add(-threatScanWindow); window.After(since) {
		since = window
	}
	n.mu.Unlock()

	page, err := o.queries.List(ctx, QueryFilter{Status: StatusThreats, Since: since, Limit: threatScanLimit})
	if err != nil {
		o.log.Warn("Ops.notifyThreats: the query log cannot be read", "error", err)

		return
	}

	names := o.devices.NamesByIP()
	lang := o.lang()

	for _, e := range slices.Backward(page.Items) {
		if !n.firstThreat(e) {
			continue
		}

		device := names[e.ClientIP]
		if device == "" {
			device = e.ClientIP
		}

		o.notify.notify(ctx, eventThreat, fmt.Sprintf(tr(lang,
			"spikehog: заблоковано загрозу. %s звертався до %s — це адреса зі списку фішингу або шкідливого ПЗ.",
			"spikehog: a threat was blocked. %s asked for %s, an address on the phishing or malware list."),
			device, e.Domain))
	}
}

// firstThreat records a threat entry and reports whether it is new: not looked at before, and the first
// of its device and domain today.
func (n *notifier) firstThreat(e QueryEntry) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	if e.ID <= n.threatLastID {
		return false
	}

	n.threatLastID = e.ID

	day := e.Time.Local().Format(time.DateOnly)
	for k, d := range n.threatSeen {
		if d != day {
			delete(n.threatSeen, k)
		}
	}

	key := e.ClientIP + " " + e.Domain
	if n.threatSeen[key] == day {
		return false
	}

	n.threatSeen[key] = day

	return true
}

// watchDNS checks the DNS server every dnsWatchEvery until ctx ends.
func (o *Ops) watchDNS(ctx context.Context) {
	ticker := time.NewTicker(dnsWatchEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			o.dnsRound(ctx)
		}
	}
}

// dnsRound checks the DNS server once: it says when the server stopped answering, and when it is back
// after that message.
func (o *Ops) dnsRound(ctx context.Context) {
	_, err := o.probeDNS(ctx)
	if ctx.Err() != nil {
		return
	}

	n := o.notify

	n.mu.Lock()
	var down, up bool

	if err != nil {
		n.dnsFails++
		down = n.dnsFails == dnsDownAfter
	} else {
		up = n.dnsDownSent
		n.dnsFails, n.dnsDownSent = 0, false
	}
	n.mu.Unlock()

	switch {
	case down:
		o.log.Warn("Ops.dnsRound: the DNS server does not answer", "addr", o.cfg.DNSAddr, "error", err)

		if n.notify(ctx, eventDNS, tr(o.lang(), "spikehog: DNS-сервер не відповідає. Пристрої в мережі зараз без інтернету.",
			"spikehog: the DNS server does not answer. Devices in the network have no internet now.")) {
			n.mu.Lock()
			n.dnsDownSent = true
			n.mu.Unlock()
		}
	case up:
		o.log.Info("Ops.dnsRound: the DNS server answers again")
		n.notify(ctx, eventDNS,
			tr(o.lang(), "spikehog: DNS-сервер знову відповідає.", "spikehog: the DNS server answers again."))
	}
}
