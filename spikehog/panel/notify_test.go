package panel

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/miekg/dns"
)

const (
	testBotToken = "123456789:AAH-secretsecretsecretsecretsecret_xyz"
	testNtfyURL  = "https://ntfy.example/kids-alerts-7f3a"
)

// channelServer stands in for Telegram and ntfy: every request, to any host, reaches it.
type channelServer struct {
	srv    *httptest.Server
	status atomic.Int32
	// failPath, a string: only requests to this path fail; onMessage, a func(), runs at each message.
	failPath, onMessage atomic.Value

	mu   sync.Mutex
	msgs []sentMessage
}

type sentMessage struct {
	path, title, body string
}

func newChannelServer(t *testing.T) *channelServer {
	t.Helper()

	c := &channelServer{}
	c.status.Store(http.StatusOK)
	c.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		c.mu.Lock()
		c.msgs = append(c.msgs, sentMessage{path: r.URL.Path, title: r.Header.Get("Title"), body: string(body)})
		c.mu.Unlock()

		if f, ok := c.onMessage.Load().(func()); ok {
			f()
		}

		if r.URL.Path == c.failPath.Load() {
			w.WriteHeader(http.StatusBadGateway)

			return
		}

		w.WriteHeader(int(c.status.Load()))
	}))
	t.Cleanup(c.srv.Close)

	return c
}

// client dials the server whatever the host, and checks its certificate as example.com's (httptest's).
func (c *channelServer) client() *http.Client {
	tr := c.srv.Client().Transport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, c.srv.Listener.Addr().String())
	}
	tr.TLSClientConfig.ServerName = "example.com"

	return &http.Client{Transport: tr, Timeout: 5 * time.Second}
}

func (c *channelServer) messages() []sentMessage {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]sentMessage(nil), c.msgs...)
}

// withChannels sends h's notifications to a channelServer and sets up both channels.
func (h *harness) withChannels() *channelServer {
	h.t.Helper()

	c := newChannelServer(h.t)
	h.ops.notify.sender.client = c.client()

	res, _ := h.do(http.MethodPut, "/api/notifications",
		`{"telegram":{"botToken":"`+testBotToken+`","chatId":"-1001234"},"ntfy":{"url":"`+testNtfyURL+`"}}`)
	expectStatus(h.t, res, http.StatusOK)

	return c
}

func TestNotificationSecretsAreNeverReturnedNorLogged(t *testing.T) {
	h := loggedIn(t)
	c := h.withChannels()

	res, body := h.do(http.MethodGet, "/api/notifications", "")
	expectStatus(t, res, http.StatusOK)

	if strings.Contains(string(res.raw), "secret") || strings.Contains(string(res.raw), "kids-alerts") {
		t.Fatalf("an answer holds a secret: %s", res.raw)
	}
	if body["telegram"].(map[string]any)["chatId"] != "-1001234" || body["ntfy"].(map[string]any)["server"] != "ntfy.example" {
		t.Fatalf("view = %v", body)
	}

	if fi, err := os.Stat(h.ops.notify.store.path); err != nil || fi.Mode().Perm() != secretFileMode {
		t.Fatalf("notify.json mode: %v %v", fi, err)
	}

	c.status.Store(http.StatusUnauthorized)
	res, body = h.do(http.MethodPost, "/api/notifications/test", `{"channel":"telegram"}`)
	expectStatus(t, res, http.StatusBadGateway)
	if body["error"] != "notify_failed" || strings.Contains(string(res.raw), "secret") {
		t.Fatalf("a failed test says what failed, not the token: %s", res.raw)
	}

	if logs := h.logs.String(); strings.Contains(logs, "secret") || strings.Contains(logs, "kids-alerts") {
		t.Fatalf("the log holds a secret:\n%s", logs)
	}
}

func TestATestNotificationGoesThroughThatChannelOnly(t *testing.T) {
	h := loggedIn(t)
	c := h.withChannels()

	res, _ := h.do(http.MethodPost, "/api/notifications/test", `{"channel":"telegram"}`)
	expectStatus(t, res, http.StatusOK)
	res, _ = h.do(http.MethodPost, "/api/notifications/test", `{"channel":"ntfy"}`)
	expectStatus(t, res, http.StatusOK)

	msgs := c.messages()
	if len(msgs) != 2 {
		t.Fatalf("got %d messages", len(msgs))
	}

	var tg struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal([]byte(msgs[0].body), &tg); err != nil || msgs[0].path != "/bot"+testBotToken+"/sendMessage" ||
		tg.ChatID != "-1001234" || !strings.Contains(tg.Text, "тестове") {
		t.Errorf("telegram: %+v %v", msgs[0], err)
	}
	if msgs[1].path != "/kids-alerts-7f3a" || msgs[1].title != "spikehog" || !strings.Contains(msgs[1].body, "тестове") {
		t.Errorf("ntfy: %+v", msgs[1])
	}

	res, _ = h.do(http.MethodDelete, "/api/notifications", `{"channel":"ntfy"}`)
	expectStatus(t, res, http.StatusOK)
	res, body := h.do(http.MethodPost, "/api/notifications/test", `{"channel":"ntfy"}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "not_configured" {
		t.Errorf("error = %v", body["error"])
	}
}

func TestNotificationChannelsAreValidated(t *testing.T) {
	h := loggedIn(t)

	for body, code := range map[string]string{
		`{"telegram":{"botToken":"nope","chatId":"1"}}`:                   "bad_telegram",
		`{"telegram":{"botToken":"` + testBotToken + `","chatId":"x y"}}`: "bad_telegram",
		`{"ntfy":{"url":"http://ntfy.sh/topic"}}`:                         "bad_ntfy",
		`{"ntfy":{"url":"https://192.168.0.5/topic"}}`:                    "bad_ntfy",
		`{"ntfy":{"url":"https://localhost/topic"}}`:                      "bad_ntfy",
		`{"ntfy":{"url":"https://nas.local/topic"}}`:                      "bad_ntfy",
		`{"ntfy":{"url":"https://ntfy.sh/a/b"}}`:                          "bad_ntfy",
		`{"ntfy":{"url":"https://ntfy.sh/topic?x=1"}}`:                    "bad_ntfy",
		`{"ntfy":{"url":"https://user:pw@ntfy.sh/topic"}}`:                "bad_ntfy",
	} {
		res, got := h.do(http.MethodPut, "/api/notifications", body)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if got["error"] != code {
			t.Errorf("%s: error = %v, want %s", body, got["error"], code)
		}
	}

	res, _ := h.do(http.MethodGet, "/api/notifications", "")
	if strings.Contains(string(res.raw), `"server"`) || !strings.Contains(string(res.raw), `"telegram":null`) {
		t.Errorf("a refused change saves nothing: %s", res.raw)
	}
}

func TestNotificationsNeedASession(t *testing.T) {
	h := newHarness(t)

	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/notifications"}, {http.MethodPut, "/api/notifications"},
		{http.MethodDelete, "/api/notifications"}, {http.MethodPost, "/api/notifications/test"},
	} {
		res, _ := h.do(r.method, r.path, "{}")
		expectStatus(t, res, http.StatusUnauthorized)
	}
}

func TestNotificationsGoToPublicAddressesOnly(t *testing.T) {
	for addr, public := range map[string]bool{
		"1.1.1.1": true, "2a00:1450:4001::64": true, "10.0.0.1": false, "192.168.0.42": false, "127.0.0.1": false,
		"100.64.1.1": false, "169.254.1.1": false, "::1": false, "fe80::1": false, "fd00::1": false, "0.0.0.0": false,
		"::ffff:192.168.0.1": false,
	} {
		if got := publicAddr(netip.MustParseAddr(addr)); got != public {
			t.Errorf("publicAddr(%s) = %v", addr, got)
		}
	}

	// the real client, pointed at a LAN service, does not connect
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the request reached a local address")
	}))
	defer srv.Close()

	s := &sender{client: newNotifyClient(notifyTimeout)}
	err := s.post(t.Context(), ChannelNtfy, srv.URL+"/topic", "text/plain", []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "not public") {
		t.Fatalf("err = %v", err)
	}
}

func TestEachKindOfMessageIsCappedPerHour(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	n := &notifier{now: func() time.Time { return now }, sent: map[notifyEvent][]time.Time{}, log: slog.New(slog.DiscardHandler)}
	allowed := func(e notifyEvent) bool {
		_, ok := n.allow(e)

		return ok
	}

	for i := range eventsPerHour {
		if !allowed(eventThreat) {
			t.Fatalf("message %d refused", i+1)
		}
	}
	if allowed(eventThreat) {
		t.Fatal("one too many")
	}
	if !allowed(eventNewDevice) {
		t.Fatal("another kind has its own cap")
	}

	now = now.Add(time.Hour)
	if !allowed(eventThreat) {
		t.Fatal("an hour later it is allowed again")
	}
}

func TestANewDeviceSendsOneMessage(t *testing.T) {
	h := loggedIn(t)
	c := h.withChannels()

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.77", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()
	h.syncDevices()

	msgs := c.messages()
	if len(msgs) != 2 { // one each on telegram and ntfy
		t.Fatalf("got %d messages: %+v", len(msgs), msgs)
	}
	if !strings.Contains(msgs[1].body, "новий пристрій") || !strings.Contains(msgs[1].body, "192.168.0.77") {
		t.Errorf("message: %q", msgs[1].body)
	}

	res, _ := h.do(http.MethodPut, "/api/notifications", `{"events":{"newDevice":false,"threat":true,"dnsDown":true}}`)
	expectStatus(t, res, http.StatusOK)
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.78", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	if len(c.messages()) != 2 {
		t.Fatal("an event switched off sends nothing")
	}
}

func TestAThreatIsToldOncePerDeviceAndDomainADay(t *testing.T) {
	h := loggedIn(t)
	res, _ := h.do(http.MethodPut, "/api/notifications", `{"ntfy":{"url":"`+testNtfyURL+`"}}`)
	expectStatus(t, res, http.StatusOK)
	c := newChannelServer(t)
	h.ops.notify.sender.client = c.client()
	h.ops.notify.threatsFrom = time.Now().Add(-time.Hour)

	threat := func(client, domain string) logRow {
		return logRow{time.Minute, time.UTC, client, domain, "BLOCKED", "BLOCKED (threats: " + domain + ")"}
	}
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		threat("192.168.0.10", "evil.example"), threat("192.168.0.10", "evil.example"),
		threat("192.168.0.10", "worse.example"),
		{time.Minute, time.UTC, "192.168.0.10", "ads.example", "BLOCKED", "BLOCKED (ads: ads.example)"},
	})

	h.ops.notifyThreats(t.Context())
	h.ops.notifyThreats(t.Context())

	var threats []string
	for _, m := range c.messages() {
		if strings.Contains(m.body, "загрозу") {
			threats = append(threats, m.body)
		}
	}
	if len(threats) != 2 || !strings.Contains(threats[0], "evil.example") || !strings.Contains(threats[1], "worse.example") {
		t.Fatalf("threat messages: %q", threats)
	}
}

// switchableDNS answers every query while up, and nothing while down.
type switchableDNS struct {
	down atomic.Bool
}

func (s *switchableDNS) ServeDNS(w dns.ResponseWriter, r *dns.Msg) {
	if s.down.Load() {
		return
	}

	m := new(dns.Msg)
	m.SetRcode(r, dns.RcodeNameError)
	_ = w.WriteMsg(m)
}

func TestTheDNSServerStoppingIsToldOnceAndItsReturnToo(t *testing.T) {
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	fake := &switchableDNS{}
	server := &dns.Server{PacketConn: pc, Handler: fake}

	go func() { _ = server.ActivateAndServe() }()
	t.Cleanup(func() { _ = server.Shutdown() })

	h := newHarnessWith(t, func(cfg *Config) { cfg.DNSAddr = pc.LocalAddr().String() })
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)
	res, _ = h.do(http.MethodPut, "/api/notifications", `{"ntfy":{"url":"`+testNtfyURL+`"}}`)
	expectStatus(t, res, http.StatusOK)
	c := newChannelServer(t)
	h.ops.notify.sender.client = c.client()

	bodies := func() []string {
		msgs := c.messages()
		out := make([]string, 0, len(msgs))

		for _, m := range msgs {
			out = append(out, m.body)
		}

		return out
	}

	h.ops.dnsRound(t.Context())
	fake.down.Store(true)
	h.ops.dnsRound(t.Context())
	if len(bodies()) != 0 {
		t.Fatal("one missed check is not enough: a restart takes a few seconds")
	}

	h.ops.dnsRound(t.Context())
	h.ops.dnsRound(t.Context())
	if got := bodies(); len(got) != 1 || !strings.Contains(got[0], "не відповідає") {
		t.Fatalf("after two missed checks, one message: %q", got)
	}

	fake.down.Store(false)
	h.ops.dnsRound(t.Context())
	h.ops.dnsRound(t.Context())
	if got := bodies(); len(got) != 2 || !strings.Contains(got[1], "знову відповідає") {
		t.Fatalf("one message when it is back: %q", got)
	}
}

func TestAChannelIsFoundWhenTheMachinesOwnDNSIsDown(t *testing.T) {
	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	public := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Qtype == dns.TypeA {
			rr, _ := dns.NewRR(r.Question[0].Name + " 60 IN A 203.0.113.7")
			m.Answer = append(m.Answer, rr)
		}
		_ = w.WriteMsg(m)
	})
	server := &dns.Server{PacketConn: pc, Handler: public}

	go func() { _ = server.ActivateAndServe() }()
	t.Cleanup(func() { _ = server.Shutdown() })

	via := func(addr string) *net.Resolver {
		return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}}
	}

	var dialled atomic.Value

	d := newNotifyDialer()
	d.system = via("127.0.0.1:1") // spikehog itself, stopped
	d.fallback = via(pc.LocalAddr().String())
	d.dialer.Control = func(_, address string, _ syscall.RawConn) error {
		dialled.Store(address)

		return errPrivateAddress
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	if _, err := d.DialContext(ctx, "tcp", "api.telegram.org:443"); err == nil {
		t.Fatal("the test dialer connects nowhere")
	}
	if got := dialled.Load(); got != "203.0.113.7:443" {
		t.Fatalf("dialled %v, want the address the fallback DNS gave", got)
	}
}

func TestANewDeviceWithoutANameIsToldByItsBrand(t *testing.T) {
	h := loggedIn(t)
	c := h.withChannels()
	h.macs.set(map[string]string{"192.168.0.77": "b8:27:eb:00:00:01", "192.168.0.78": "da:a1:19:00:00:01"})
	unnamed := logOptions{unnamed: map[string]bool{"192.168.0.77": true, "192.168.0.78": true}}

	writeBlockyLogWith(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.77", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	}, unnamed)
	h.syncDevices()
	writeBlockyLogWith(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.78", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	}, unnamed)
	h.syncDevices()

	msgs := c.messages()
	bodies := make([]string, 0, len(msgs))
	for _, m := range msgs {
		bodies = append(bodies, m.body)
	}
	if len(bodies) != 4 || !strings.Contains(bodies[0], "пристрій Raspberry Pi (192.168.0.77)") ||
		!strings.Contains(bodies[2], "новий пристрій — 192.168.0.78.") {
		t.Fatalf("a known brand names the device, a private address does not: %q", bodies)
	}
}

// ntfyOnly sets up ntfy on a channelServer and returns it.
func (h *harness) ntfyOnly() *channelServer {
	h.t.Helper()

	res, _ := h.do(http.MethodPut, "/api/notifications", `{"ntfy":{"url":"`+testNtfyURL+`"}}`)
	expectStatus(h.t, res, http.StatusOK)

	c := newChannelServer(h.t)
	h.ops.notify.sender.client = c.client()
	h.ops.notify.threatsFrom = time.Now().Add(-time.Hour)

	return c
}

func (c *channelServer) holding(part string) int {
	n := 0
	for _, m := range c.messages() {
		if strings.Contains(m.body, part) {
			n++
		}
	}

	return n
}

func threatFrom(domain string) logRow {
	return logRow{time.Minute, time.UTC, "192.168.0.10", domain, "BLOCKED", "BLOCKED (threats: " + domain + ")"}
}

func TestThreatsAreToldAfterTheJournalIsCleared(t *testing.T) {
	h := loggedIn(t)
	c := h.ntfyOnly()

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{threatFrom("one.example"), threatFrom("two.example")})
	h.ops.notifyThreats(t.Context())

	res, _ := h.do(http.MethodDelete, "/api/queries", "{}")
	expectStatus(t, res, http.StatusOK)

	// its row id starts from 1 again
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{threatFrom("three.example")})
	h.ops.notifyThreats(t.Context())

	if c.holding("one.example") != 1 || c.holding("three.example") != 1 {
		t.Fatalf("messages: %+v", c.messages())
	}
}

func TestAThreatNoChannelTookIsToldInTheNextRound(t *testing.T) {
	h := loggedIn(t)
	c := h.ntfyOnly()
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{threatFrom("evil.example")})

	c.status.Store(http.StatusBadGateway)
	h.ops.notifyThreats(t.Context())
	failed := c.holding("evil.example")

	c.status.Store(http.StatusOK)
	h.ops.notifyThreats(t.Context())
	h.ops.notifyThreats(t.Context())

	if got := c.holding("evil.example"); failed != 1 || got != 2 {
		t.Fatalf("%d tries while it failed, %d in all; want 1 and one more", failed, got)
	}
}

func TestThreatsBeyondTheHourlyCapGetOneSummary(t *testing.T) {
	h := loggedIn(t)
	c := h.ntfyOnly()

	rows := make([]logRow, 0, eventsPerHour+5)
	for i := range eventsPerHour + 5 {
		rows = append(rows, threatFrom("evil"+strconv.Itoa(i)+".example"))
	}

	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), rows)
	h.ops.notifyThreats(t.Context())
	h.ops.notifyThreats(t.Context())

	if named, more := c.holding("заблоковано загрозу"), c.holding("ще загрози"); named != eventsPerHour || more != 1 {
		t.Fatalf("%d threats named, %d summaries", named, more)
	}
}

func TestTheDNSMessageIsTriedAgainUntilAChannelTakesIt(t *testing.T) {
	h := newHarnessWith(t, func(cfg *Config) { cfg.DNSAddr = "127.0.0.1:1" })
	res, _ := h.do(http.MethodPost, "/api/setup", `{"password":"correct horse battery"}`)
	expectStatus(t, res, http.StatusCreated)

	c := h.ntfyOnly()
	now := time.Now()
	h.ops.notify.now = func() time.Time { return now }

	c.status.Store(http.StatusBadGateway)
	for range dnsDownAfter + 1 {
		h.ops.dnsRound(t.Context())
	}
	if got := c.holding("не відповідає"); got != 1 {
		t.Fatalf("%d tries at once; the next one waits", got)
	}

	c.status.Store(http.StatusOK)
	now = now.Add(dnsRetryFirst)
	h.ops.dnsRound(t.Context())
	h.ops.dnsRound(t.Context())

	if got := c.holding("не відповідає"); got != 2 {
		t.Fatalf("%d messages, want the failed one and one that arrived", got)
	}
}

func TestOneBrokenChannelDoesNotHideWhatTheOtherTook(t *testing.T) {
	h := loggedIn(t)
	c := h.withChannels()
	c.failPath.Store("/bot" + testBotToken + "/sendMessage")

	if got := h.ops.notify.notify(t.Context(), eventDNS, "x"); got != deliverySent {
		t.Fatalf("delivery %d, want sent: ntfy took it", got)
	}
}

func TestAChannelIsFoundWhenTheMachinesOwnDNSHangs(t *testing.T) {
	silent, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()

	asked := make(chan struct{}, 1)
	d := newNotifyDialer()
	d.system = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, silent.LocalAddr().String())
	}}
	d.fallback = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		select {
		case asked <- struct{}{}:
		default:
		}

		return nil, errPrivateAddress
	}}

	ctx, cancel := context.WithTimeout(t.Context(), notifyTimeout)
	defer cancel()

	_, _ = d.DialContext(ctx, "tcp", "api.telegram.org:443")

	select {
	case <-asked:
	default:
		t.Fatal("the fallback DNS was never asked")
	}
}

func TestProfilesAreWrittenBeforeNotificationsGoOut(t *testing.T) {
	h := loggedIn(t)
	c := h.ntfyOnly()
	kids := ProfileKids

	observe(t, h.ops.devices, seen("192.168.0.10", macA, 0))
	if _, err := h.ops.devices.Update(idAt(t, h.ops.devices, "192.168.0.10"), DeviceChange{Profile: &kids}); err != nil {
		t.Fatal(err)
	}

	// the kids device at a new address, and a new device to tell about
	h.macs.set(map[string]string{"192.168.0.11": macA})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.11", "a.example", "RESOLVED", "RESOLVED (upstream)"},
		{time.Minute, time.UTC, "192.168.0.77", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})

	var kidsWhenSent atomic.Bool

	c.onMessage.Store(func() { kidsWhenSent.Store(h.profilesFile().Client("", "192.168.0.11").Profile == "kids") })
	h.syncDevices()

	if len(c.messages()) != 1 || !kidsWhenSent.Load() {
		t.Fatalf("messages %d; the new address was filtered when the message went out: %v", len(c.messages()), kidsWhenSent.Load())
	}
}
