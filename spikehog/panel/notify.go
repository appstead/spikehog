package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	telegramAPI = "https://api.telegram.org"

	notifyTimeout = 10 * time.Second
	// notifyBodyLimit bounds how much of a channel's answer is read: only its status matters.
	notifyBodyLimit = 4 << 10
	maxNtfyURL      = 256
	// maxTelegramUsers bounds the list of people who may press a message's buttons.
	maxTelegramUsers = 20
	// defaultReportHour: the weekly report goes out on Monday morning unless the user picks another time.
	defaultReportHour = 9
)

// Notification channels, as the API names them.
const (
	ChannelTelegram = "telegram"
	ChannelNtfy     = "ntfy"
)

var (
	// a bot token as BotFather gives it: "<bot id>:<secret>"
	telegramTokenPattern = regexp.MustCompile(`^[0-9]{5,16}:[A-Za-z0-9_-]{30,64}$`)
	// a numeric chat id (negative for groups), or a public channel's @name
	telegramChatPattern = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32})$`)
	ntfyTopicPattern    = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,64}$`)

	// ErrBadTelegram is a bot token or chat id that cannot be Telegram's.
	ErrBadTelegram = errors.New("a bot token is <digits>:<secret> and a chat id is a number or @name")
	// ErrBadTelegramUsers is a list of Telegram user ids that is too long or holds one that is not a user's.
	ErrBadTelegramUsers = fmt.Errorf("telegram users are up to %d positive numeric ids", maxTelegramUsers)
	// ErrBadNtfy is an ntfy address that is not https://<public host>/<topic>.
	ErrBadNtfy = errors.New("an ntfy address is https://<public host>/<topic>")
	// ErrNotConfigured is a test of a channel that has no settings.
	ErrNotConfigured = errors.New("the channel is not set up")
	// errPrivateAddress: notifications go to public addresses only, so the panel cannot be made to call
	// into the LAN.
	errPrivateAddress = errors.New("not a public address")
)

// TelegramChannel sends through a Telegram bot. BotToken is a secret: never logged nor returned.
type TelegramChannel struct {
	BotToken string `json:"botToken"`
	ChatID   string `json:"chatId"`
	// Users may press a message's buttons; empty lets anyone in the chat.
	Users []int64 `json:"users,omitempty"`
}

// NtfyChannel posts to an ntfy topic. Its URL is a secret: anyone who knows the topic can read it.
type NtfyChannel struct {
	URL string `json:"url"`
}

// NotifyEvents are the events the user wants to hear about.
type NotifyEvents struct {
	NewDevice bool `json:"newDevice"`
	Threat    bool `json:"threat"`
	DNSDown   bool `json:"dnsDown"`
	Anomaly   bool `json:"anomaly"`
	// Report is the weekly report, sent at NotifyConfig.Report.
	Report bool `json:"report"`
	// KidsTime: a kids device's schedule starts a time without internet.
	KidsTime bool `json:"kidsTime"`
	// SlowDNS: an upstream DNS server answered slowly for two rounds in a row (slow_dns.go).
	SlowDNS bool `json:"slowDns"`
}

// NotifyConfig is panel/notify.json.
type NotifyConfig struct {
	Telegram *TelegramChannel `json:"telegram,omitempty"`
	Ntfy     *NtfyChannel     `json:"ntfy,omitempty"`
	Events   NotifyEvents     `json:"events"`
	Report   ReportSchedule   `json:"report"`
}

func (c NotifyConfig) configured() bool { return c.Telegram != nil || c.Ntfy != nil }

func (c NotifyConfig) wants(e notifyEvent) bool {
	switch e {
	case eventNewDevice:
		return c.Events.NewDevice
	case eventThreat, eventMoreThreats:
		return c.Events.Threat
	case eventDNS:
		return c.Events.DNSDown
	case eventAnomaly:
		return c.Events.Anomaly
	case eventReport:
		return c.Events.Report
	case eventKidsTime:
		return c.Events.KidsTime
	case eventSlowDNS:
		return c.Events.SlowDNS
	case eventTest, eventDHCP:
		return true
	}

	return false
}

// normalized checks a Telegram channel and trims it.
func (t TelegramChannel) normalized() (TelegramChannel, error) {
	t.BotToken, t.ChatID = strings.TrimSpace(t.BotToken), strings.TrimSpace(t.ChatID)
	if !telegramTokenPattern.MatchString(t.BotToken) || !telegramChatPattern.MatchString(t.ChatID) {
		return TelegramChannel{}, ErrBadTelegram
	}

	if !validTelegramUsers(t.Users) {
		return TelegramChannel{}, ErrBadTelegramUsers
	}

	return t, nil
}

func validTelegramUsers(users []int64) bool {
	return len(users) <= maxTelegramUsers && !slices.ContainsFunc(users, func(id int64) bool { return id <= 0 })
}

// botID is the bot's public number, the part of its token before the secret.
func (t TelegramChannel) botID() string {
	id, _, _ := strings.Cut(t.BotToken, ":")

	return id
}

// mayPress: the button was pressed in the channel's chat, by someone the channel lets press.
func (t TelegramChannel) mayPress(chat botChat, user int64) bool {
	if name, ok := strings.CutPrefix(t.ChatID, "@"); ok {
		if !strings.EqualFold(chat.Username, name) {
			return false
		}
	} else if strconv.FormatInt(chat.ID, 10) != t.ChatID {
		return false
	}

	return len(t.Users) == 0 || slices.Contains(t.Users, user)
}

// normalized checks an ntfy address: HTTPS, a host name or public address, one topic, nothing else. The
// address a host name resolves to is checked when the panel connects (publicOnly).
func (n NtfyChannel) normalized() (NtfyChannel, error) {
	raw := strings.TrimSpace(n.URL)
	if len(raw) > maxNtfyURL {
		return NtfyChannel{}, ErrBadNtfy
	}

	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!ntfyTopicPattern.MatchString(u.Path) {
		return NtfyChannel{}, ErrBadNtfy
	}

	host := u.Hostname()
	if host == "" || strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return NtfyChannel{}, ErrBadNtfy
	}

	if addr, err := netip.ParseAddr(host); err == nil && !publicAddr(addr) {
		return NtfyChannel{}, ErrBadNtfy
	}

	return NtfyChannel{URL: u.String()}, nil
}

// server is the ntfy host the API may show: the topic stays secret.
func (n NtfyChannel) server() string {
	u, err := url.Parse(n.URL)
	if err != nil {
		return ""
	}

	return u.Host
}

func publicAddr(a netip.Addr) bool {
	a = a.Unmap()
	cgnat := netip.MustParsePrefix("100.64.0.0/10")

	return a.IsValid() && a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a)
}

// publicOnly refuses a connection to any address that is not public, whatever a name resolved to.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}

	addr, err := netip.ParseAddr(host)
	if err != nil || !publicAddr(addr) {
		return errPrivateAddress
	}

	return nil
}

// fallbackDNS answers the channel's host name when the machine's own DNS does not: that is often spikehog
// itself, and the message that it stopped must still go out.
func fallbackDNS() []string { return []string{"9.9.9.9:53", "1.1.1.1:53"} }

const fallbackDNSTimeout = 3 * time.Second

// systemDNSTimeout leaves most of notifyTimeout to fallbackDNS when the system's DNS server, often spikehog
// itself, hangs instead of refusing.
const systemDNSTimeout = 2 * time.Second

// notifyDialer resolves with the system first and fallbackDNS second, then connects (public addresses only).
type notifyDialer struct {
	dialer   *net.Dialer
	system   *net.Resolver
	fallback *net.Resolver
}

func newNotifyDialer() *notifyDialer {
	plain := &net.Dialer{Timeout: fallbackDNSTimeout}

	return &notifyDialer{
		dialer: &net.Dialer{Timeout: notifyTimeout, Control: publicOnly},
		system: net.DefaultResolver,
		fallback: &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var err error

			for _, server := range fallbackDNS() {
				var conn net.Conn
				if conn, err = plain.DialContext(ctx, network, server); err == nil {
					return conn, nil
				}
			}

			return nil, err
		}},
	}
}

func (d *notifyDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	if _, err := netip.ParseAddr(host); err == nil {
		return d.dialer.DialContext(ctx, network, address)
	}

	systemCtx, cancel := context.WithTimeout(ctx, systemDNSTimeout)
	addrs, err := d.system.LookupNetIP(systemCtx, "ip", host)

	cancel()

	if err != nil {
		addrs, err = d.fallback.LookupNetIP(ctx, "ip", host)
	}

	if err != nil {
		return nil, err
	}

	var errs []error

	for _, a := range addrs {
		conn, err := d.dialer.DialContext(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}

		errs = append(errs, err)
	}

	return nil, errors.Join(errs...)
}

// newNotifyClient is the HTTP client for notifications: public addresses only, no redirects, no proxy, and
// timeout for a whole request.
func newNotifyClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:         newNotifyDialer().DialContext,
			TLSHandshakeTimeout: notifyTimeout,
			MaxIdleConns:        2,
			IdleConnTimeout:     time.Minute,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// notifyStore keeps NotifyConfig in panel/notify.json, mode 0600.
type notifyStore struct {
	mu   sync.Mutex
	path string
}

func newNotifyStore(panelDir string) *notifyStore {
	return &notifyStore{path: filepath.Join(panelDir, "notify.json")}
}

// Get returns the saved config; without a file, no channel and every event on.
func (s *notifyStore) Get() (NotifyConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.read()
}

func (s *notifyStore) read() (NotifyConfig, error) {
	// a file from before an event existed keeps its default: json leaves fields it does not name alone
	cfg := NotifyConfig{
		Events: NotifyEvents{
			NewDevice: true, Threat: true, DNSDown: true, Anomaly: true, Report: true, KidsTime: true, SlowDNS: true,
		},
		Report: ReportSchedule{Weekday: int(time.Monday), Hour: defaultReportHour},
	}

	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return cfg, nil
	case err != nil:
		return cfg, fmt.Errorf("read notification settings: %w", err)
	}

	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse notification settings: %w", err)
	}

	return cfg, nil
}

// Update changes the saved config with change, under one lock.
func (s *notifyStore) Update(change func(*NotifyConfig) error) (NotifyConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.read()
	if err != nil {
		return cfg, err
	}

	if err := change(&cfg); err != nil {
		return cfg, err
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return cfg, fmt.Errorf("encode notification settings: %w", err)
	}

	return cfg, writeFileAtomic(s.path, raw, secretFileMode)
}

// SendError is a channel that did not take a message. Its text names the channel and what went wrong,
// never the token or topic.
type SendError struct {
	Channel string
	Reason  string
}

func (e *SendError) Error() string { return e.Channel + ": " + e.Reason }

// message is a notification: its text, and the buttons Telegram shows under it (ntfy shows none).
type message struct {
	text    string
	buttons []botButton
}

// botButton is a Telegram inline keyboard button; Data comes back when it is pressed.
type botButton struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// sender posts messages to the channels.
type sender struct {
	client *http.Client
	// poll is the client for getUpdates: its requests wait for Telegram's long poll.
	poll        *http.Client
	telegramAPI string
}

// send posts m to every configured channel; it reports whether one took it, and their errors joined.
func (s *sender) send(ctx context.Context, cfg NotifyConfig, m message) (bool, error) {
	var errs []error

	if cfg.Telegram != nil {
		errs = append(errs, s.telegram(ctx, *cfg.Telegram, m))
	}

	if cfg.Ntfy != nil {
		errs = append(errs, s.ntfy(ctx, *cfg.Ntfy, m.text))
	}

	return slices.Contains(errs, nil), errors.Join(errs...)
}

func (s *sender) telegram(ctx context.Context, t TelegramChannel, m message) error {
	params := botSend{ChatID: t.ChatID, Text: m.text, NoPreview: true}
	if len(m.buttons) > 0 {
		params.Keyboard = &botKeyboard{Rows: [][]botButton{m.buttons}}
	}

	body, err := json.Marshal(params)
	if err != nil {
		return &SendError{Channel: ChannelTelegram, Reason: "encode the message"}
	}

	return s.post(ctx, ChannelTelegram, s.telegramAPI+"/bot"+t.BotToken+"/sendMessage", "application/json", body)
}

func (s *sender) ntfy(ctx context.Context, n NtfyChannel, text string) error {
	return s.post(ctx, ChannelNtfy, n.URL, "text/plain; charset=utf-8", []byte(text))
}

// post sends one message. Errors carry no URL: a Telegram URL holds the bot token, an ntfy URL the topic.
func (s *sender) post(ctx context.Context, channel, target, contentType string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return &SendError{Channel: channel, Reason: "bad address"}
	}

	req.Header.Set("Content-Type", contentType)

	if channel == ChannelNtfy {
		req.Header.Set("Title", "spikehog")
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return &SendError{Channel: channel, Reason: failureReason(err)}
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, notifyBodyLimit))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &SendError{Channel: channel, Reason: fmt.Sprintf("answered HTTP %d", resp.StatusCode)}
	}

	return nil
}

// failureReason says why a request got no answer, without its URL.
func failureReason(err error) string {
	var ue *url.Error

	switch {
	case errors.As(err, &ue) && ue.Timeout():
		return "timed out"
	case errors.Is(err, errPrivateAddress):
		return "the address is not public"
	default:
		return "no connection"
	}
}

// logSendError logs a failed send without anything secret: SendError holds none.
func logSendError(log *slog.Logger, op string, err error) {
	log.Warn(op+": a notification was not sent", "error", err)
}
