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
	// eventMoreThreats: threats blocked beyond the hourly cap, told once an hour without naming them.
	eventMoreThreats
)

// perHour caps each kind of message, so a burst of new devices or threats is not a flood.
func (e notifyEvent) perHour() int {
	if e == eventMoreThreats {
		return 1
	}

	return eventsPerHour
}

// delivery is what became of a message.
type delivery int

const (
	// deliveryOff: no channel is set up, or the user does not want this event.
	deliveryOff delivery = iota
	deliveryCapped
	deliveryFailed
	// deliverySent: at least one channel took it.
	deliverySent
)

const (
	// dnsWatchEvery and dnsDownAfter: a DNS server that stops answers no check for twice in a row, so the
	// message goes out within about 40 seconds, and a restart of a few seconds stays quiet.
	dnsWatchEvery = 20 * time.Second
	dnsDownAfter  = 2

	// dnsRetryFirst and dnsRetryMax: a message about the DNS server that no channel took is sent again after
	// a pause that doubles.
	dnsRetryFirst = dnsWatchEvery
	dnsRetryMax   = 10 * time.Minute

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
	// dnsDownSent: the user was told that DNS stopped, and not yet that it is back. dnsNextTry is when to
	// send the message no channel took again, dnsRetry the pause before it.
	dnsDownSent bool
	dnsNextTry  time.Time
	dnsRetry    time.Duration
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

// notify sends text when a channel is set up and the user wants e, within the hourly cap.
func (n *notifier) notify(ctx context.Context, e notifyEvent, text string) delivery {
	return n.notifyButtons(ctx, e, text, nil)
}

// notifyButtons is notify with choices: Telegram shows them as buttons under the message.
func (n *notifier) notifyButtons(ctx context.Context, e notifyEvent, text string, choices []choice) delivery {
	cfg, err := n.store.Get()
	if err != nil {
		n.log.Error("notifier.notify: the notification settings cannot be read", "error", err)

		return deliveryOff
	}

	if !cfg.configured() || !cfg.wants(e) {
		return deliveryOff
	}

	at, ok := n.allow(e)
	if !ok {
		return deliveryCapped
	}

	m := message{text: text}
	if cfg.Telegram != nil && len(choices) > 0 {
		m.buttons = n.bot.buttons.add(choices)
	}

	sent, err := n.sender.send(ctx, cfg, m)
	if err != nil {
		logSendError(n.log, "notifier.notify", err)
	}

	if !sent {
		n.release(e, at)

		return deliveryFailed
	}

	return deliverySent
}

// allow counts a message of kind e, sent at the time it returns, against the last hour's.
func (n *notifier) allow(e notifyEvent) (time.Time, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()

	now := n.now()
	recent := slices.DeleteFunc(n.sent[e], func(t time.Time) bool { return now.Sub(t) >= time.Hour })

	if len(recent) >= e.perHour() {
		n.sent[e] = recent
		n.log.Info("notifier.allow: hourly cap reached; a message is dropped", "event", int(e))

		return now, false
	}

	n.sent[e] = append(recent, now)

	return now, true
}

// release takes back what allow counted at at: nobody got that message, so it must not use up the cap.
func (n *notifier) release(e notifyEvent, at time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if i := slices.Index(n.sent[e], at); i >= 0 {
		n.sent[e] = slices.Delete(n.sent[e], i, i+1)
	}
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
// domain a day. One that no channel took is told in a later round, within threatScanWindow.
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

	if len(page.Items) > 0 {
		n.logRestarted(page.Items[0].ID)
	}

	names := o.devices.NamesByIP()
	lang := o.lang()

	for _, e := range slices.Backward(page.Items) {
		if !n.newThreat(e) {
			continue
		}

		device := names[e.ClientIP]
		if device == "" {
			device = e.ClientIP
		}

		got := n.notify(ctx, eventThreat, fmt.Sprintf(tr(lang,
			"spikehog: заблоковано загрозу. %s звертався до %s — це адреса зі списку фішингу або шкідливого ПЗ.",
			"spikehog: a threat was blocked. %s asked for %s, an address on the phishing or malware list."),
			device, e.Domain))
		if got == deliveryCapped {
			got = n.notify(ctx, eventMoreThreats, tr(lang,
				"spikehog: заблоковано ще загрози, більше ніж вміщує година повідомлень. Подивіться в панелі.",
				"spikehog: more threats were blocked than an hour of messages holds. Look in the panel."))
		}

		if got == deliveryFailed {
			return
		}

		n.toldThreat(e)
	}
}

// newThreat reports whether a threat entry is still to be told: not looked at before, and the first of its
// device and domain today.
func (n *notifier) newThreat(e QueryEntry) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	if e.ID <= n.threatLastID {
		return false
	}

	if n.threatSeen[threatKey(e)] == threatDay(e) {
		n.threatLastID = e.ID

		return false
	}

	return true
}

// toldThreat records that the user knows about e, or need not.
func (n *notifier) toldThreat(e QueryEntry) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.threatLastID = e.ID

	today := threatDay(e)
	for k, d := range n.threatSeen {
		if d != today {
			delete(n.threatSeen, k)
		}
	}

	n.threatSeen[threatKey(e)] = today
}

func threatKey(e QueryEntry) string { return e.ClientIP + " " + e.Domain }

func threatDay(e QueryEntry) string { return e.Time.Local().Format(time.DateOnly) }

// logCleared: the query log was emptied, so its row ids start from 1 again.
func (n *notifier) logCleared() {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.threatLastID = 0
}

// logRestarted notices a log emptied while a round was running: ids grow with time, so the newest entry
// cannot be older than one already looked at.
func (n *notifier) logRestarted(newest int64) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if newest < n.threatLastID {
		n.threatLastID = 0
	}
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
// after that message. A message no channel took is sent again (dnsMessageDue).
func (o *Ops) dnsRound(ctx context.Context) {
	_, err := o.probeDNS(ctx)
	if ctx.Err() != nil {
		return
	}

	switch fails := o.notify.countDNS(err == nil); {
	case fails == dnsDownAfter:
		o.log.Warn("Ops.dnsRound: the DNS server does not answer", "addr", o.cfg.DNSAddr, "error", err)
	case fails > 0 && fails < dnsDownAfter:
		return
	}

	down := err != nil
	if !o.notify.dnsMessageDue(down) {
		return
	}

	text := tr(o.lang(), "spikehog: DNS-сервер знову відповідає.", "spikehog: the DNS server answers again.")
	if down {
		text = tr(o.lang(), "spikehog: DNS-сервер не відповідає. Пристрої в мережі зараз без інтернету.",
			"spikehog: the DNS server does not answer. Devices in the network have no internet now.")
	}

	o.notify.dnsMessageSent(down, o.notify.notify(ctx, eventDNS, text))
}

// countDNS counts the checks the DNS server failed in a row.
func (n *notifier) countDNS(answered bool) int {
	n.mu.Lock()
	defer n.mu.Unlock()

	if answered {
		n.dnsFails = 0
	} else {
		n.dnsFails++
	}

	return n.dnsFails
}

// dnsMessageDue: the user does not know the server's state yet, and the pause after a failed send is over.
func (n *notifier) dnsMessageDue(down bool) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	if down == n.dnsDownSent {
		n.dnsNextTry, n.dnsRetry = time.Time{}, 0

		return false
	}

	return !n.now().Before(n.dnsNextTry)
}

// dnsMessageSent records what the user knows after a message, or when to try it again.
func (n *notifier) dnsMessageSent(down bool, got delivery) {
	n.mu.Lock()
	defer n.mu.Unlock()

	switch got {
	case deliverySent:
		n.dnsDownSent = down
	case deliveryOff:
		// nobody was told, so there is nothing to take back later
		n.dnsDownSent = false
	case deliveryFailed, deliveryCapped:
		n.dnsRetry = min(max(2*n.dnsRetry, dnsRetryFirst), dnsRetryMax)
		n.dnsNextTry = n.now().Add(n.dnsRetry)

		return
	}

	n.dnsNextTry, n.dnsRetry = time.Time{}, 0
}
