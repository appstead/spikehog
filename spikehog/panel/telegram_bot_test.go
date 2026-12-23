package panel

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const testChat = -1001234

// botServer stands in for the Bot API: getUpdates hands out the queued updates, every call is recorded.
type botServer struct {
	srv        *httptest.Server
	pollStatus atomic.Int32

	mu      sync.Mutex
	updates []botUpdate
	calls   []botCall
}

type botCall struct {
	method string
	params map[string]any
}

func newBotServer(t *testing.T) *botServer {
	t.Helper()

	b := &botServer{}
	b.pollStatus.Store(http.StatusOK)
	b.srv = httptest.NewTLSServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.srv.Close)

	return b
}

func (b *botServer) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)

	var params map[string]any
	_ = json.Unmarshal(raw, &params)

	method := path.Base(r.URL.Path)

	b.mu.Lock()
	defer b.mu.Unlock()

	b.calls = append(b.calls, botCall{method: method, params: params})

	var result any = true

	switch method {
	case "getUpdates":
		if status := int(b.pollStatus.Load()); status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":` + http.StatusText(status) + `}`))

			return
		}

		offset, _ := params["offset"].(float64)
		var due []botUpdate
		for _, u := range b.updates {
			if u.UpdateID >= int64(offset) {
				due = append(due, u)
			}
		}
		result = due
	case "sendMessage":
		result = map[string]any{"message_id": len(b.calls)}
	}

	if err := json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (b *botServer) client() *http.Client { return (&channelServer{srv: b.srv}).client() }

func (b *botServer) called(method string) []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()

	var out []map[string]any
	for _, c := range b.calls {
		if c.method == method {
			out = append(out, c.params)
		}
	}

	return out
}

// press queues a press of the button data in chat, by user.
func (b *botServer) press(data string, chat, user int64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	id := int64(len(b.updates) + 1)
	b.updates = append(b.updates, botUpdate{UpdateID: id, Callback: &botCallback{
		ID: "q" + string(rune('0'+id)), From: botUser{ID: user}, Data: data,
		Message: &botMessage{MessageID: 99, Chat: botChat{ID: chat}, Text: "spikehog: у мережі новий пристрій"},
	}})
}

// lastAnswer is the text of the last answerCallbackQuery.
func (b *botServer) lastAnswer(t *testing.T) string {
	t.Helper()

	answers := b.called("answerCallbackQuery")
	if len(answers) == 0 {
		t.Fatal("no press was answered")
	}

	return answers[len(answers)-1]["text"].(string)
}

// withBot sends h's Telegram messages and polls to a botServer, without long polls.
func (h *harness) withBot() *botServer {
	h.t.Helper()

	b := newBotServer(h.t)
	h.ops.notify.sender.client = b.client()
	h.ops.notify.sender.poll = b.client()
	h.ops.notify.bot.wait = 0

	res, _ := h.do(http.MethodPut, "/api/notifications", `{"telegram":{"botToken":"`+testBotToken+`","chatId":"-1001234"}}`)
	expectStatus(h.t, res, http.StatusOK)

	return b
}

// buttonsOf returns the label → callback data of the buttons under the last message sent.
func (b *botServer) buttonsOf(t *testing.T) map[string]string {
	t.Helper()

	sent := b.called("sendMessage")
	if len(sent) == 0 {
		t.Fatal("no message was sent")
	}

	out := map[string]string{}
	markup, _ := sent[len(sent)-1]["reply_markup"].(map[string]any)
	rows, _ := markup["inline_keyboard"].([]any)
	for _, row := range rows {
		for _, button := range row.([]any) {
			bt := button.(map[string]any)
			out[bt["text"].(string)] = bt["callback_data"].(string)
		}
	}

	return out
}

// quarantinedDevice is a device seen while quarantine is on; its message has gone out.
func quarantinedDevice(t *testing.T, h *harness) string {
	t.Helper()

	fakeResolver(t, RulesPathsFor(h.cfg).Dir)
	res, _ := h.do(http.MethodPut, "/api/devices/quarantine", `{"mode":"block"}`)
	expectStatus(t, res, http.StatusOK)

	id := newDeviceSeen(t, h)
	if !quarantined(h, id) {
		t.Fatal("the device is not quarantined")
	}

	return id
}

// newDeviceSeen is a device the next round of background work finds; quarantined, as quarantine is on.
func newDeviceSeen(t *testing.T, h *harness) string {
	t.Helper()

	h.macs.set(map[string]string{"192.168.0.30": macB})
	writeBlockyLog(t, h.cfg.QueryLogPath(), time.Now(), []logRow{
		{time.Minute, time.UTC, "192.168.0.30", "a.example", "RESOLVED", "RESOLVED (upstream)"},
	})
	h.syncDevices()

	return idAt(t, h.ops.devices, "192.168.0.30")
}

func quarantined(h *harness, id string) bool {
	dev, _ := h.ops.devices.Get(id)

	return dev.Quarantined
}

func TestAllowingANewDeviceFromTelegramWorksOnce(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	id := quarantinedDevice(t, h)

	buttons := b.buttonsOf(t)
	if len(buttons) != 2 || buttons["Дозволити"] == "" || buttons["Лишити в карантині"] == "" {
		t.Fatalf("buttons: %v", buttons)
	}
	for _, data := range buttons {
		if len(data) > 64 || strings.Contains(data, id) {
			t.Fatalf("callback data %q: at most 64 bytes, no device id", data)
		}
	}

	b.press(buttons["Дозволити"], testChat, 42)
	if wait := h.ops.telegramRound(t.Context()); wait != 0 {
		t.Fatalf("after a poll that worked the next one is at once, not in %s", wait)
	}

	if quarantined(h, id) {
		t.Fatal("the device is still in quarantine")
	}
	if a := b.lastAnswer(t); !strings.HasPrefix(a, "Дозволено о ") {
		t.Fatalf("answer: %q", a)
	}
	edits := b.called("editMessageText")
	if len(edits) != 1 || !strings.Contains(edits[0]["text"].(string), "\n\nДозволено о ") ||
		edits[0]["message_id"] != float64(99) || edits[0]["chat_id"] != float64(testChat) {
		t.Fatalf("edits: %v", edits)
	}
	if markup := edits[0]["reply_markup"].(map[string]any); len(markup["inline_keyboard"].([]any)) != 0 {
		t.Fatalf("the buttons stay: %v", markup)
	}
	if got := h.ops.notify.bot.offset("123456789"); got != 2 {
		t.Fatalf("offset %d, want the update after the one read", got)
	}

	// the other button of the same message, and the same one again: the message is answered
	b.press(buttons["Лишити в карантині"], testChat, 42)
	b.press(buttons["Дозволити"], testChat, 42)
	h.ops.telegramRound(t.Context())

	answers := b.called("answerCallbackQuery")
	if len(answers) != 3 || !strings.HasPrefix(answers[1]["text"].(string), "Уже зроблено: Дозволено") ||
		answers[1]["text"] != answers[2]["text"] {
		t.Fatalf("answers: %v", answers)
	}
	if len(b.called("editMessageText")) != 1 {
		t.Fatal("a second press edits the message again")
	}
	if logs := h.logs.String(); strings.Contains(logs, "secret") {
		t.Fatalf("the log holds the bot token:\n%s", logs)
	}
}

func TestPressesFromElsewhereOrTooLateChangeNothing(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	id := quarantinedDevice(t, h)
	allow := b.buttonsOf(t)["Дозволити"]

	b.press(allow, -999, 42)
	h.ops.telegramRound(t.Context())
	if quarantined(h, id) == false || b.lastAnswer(t) != "Ця кнопка тут не діє." {
		t.Fatalf("a press from another chat: quarantined %v, answer %q", quarantined(h, id), b.lastAnswer(t))
	}

	res, body := h.do(http.MethodPut, "/api/notifications", `{"telegramUsers":[7,5,7]}`)
	expectStatus(t, res, http.StatusOK)
	if users := body["telegram"].(map[string]any)["users"].([]any); len(users) != 2 || users[0] != float64(5) {
		t.Fatalf("users: %v", users)
	}
	b.press(allow, testChat, 42)
	h.ops.telegramRound(t.Context())
	if !quarantined(h, id) || b.lastAnswer(t) != "Ця кнопка тут не діє." {
		t.Fatal("a person not on the list pressed a button")
	}

	b.press("AAAAAAAAAAAAAAAAAAAAAAAAAA:0", testChat, 5)
	b.press(strings.Split(allow, ":")[0]+":9", testChat, 5)
	h.ops.telegramRound(t.Context())
	for _, a := range b.called("answerCallbackQuery")[2:] {
		if a["text"] != "Кнопка вже не діє. Відкрийте панель spikehog." {
			t.Fatalf("an unknown button: %v", a)
		}
	}

	h.ops.notify.bot.buttons.now = func() time.Time { return time.Now().Add(buttonLife) }
	b.press(allow, testChat, 5)
	h.ops.telegramRound(t.Context())
	if !quarantined(h, id) || !strings.HasPrefix(b.lastAnswer(t), "Кнопка вже не діє") {
		t.Fatal("a button works after its hour")
	}
	if len(b.called("editMessageText")) != 0 {
		t.Fatal("a refused press edited the message")
	}
}

func TestTelegramUsersAreValidated(t *testing.T) {
	h := loggedIn(t)

	res, body := h.do(http.MethodPut, "/api/notifications", `{"telegramUsers":[5]}`)
	expectStatus(t, res, http.StatusUnprocessableEntity)
	if body["error"] != "not_configured" {
		t.Fatalf("%v", body)
	}

	h.withBot()
	for _, users := range []string{`[0]`, `[-5]`, `[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]`} {
		res, body = h.do(http.MethodPut, "/api/notifications", `{"telegramUsers":`+users+`}`)
		expectStatus(t, res, http.StatusUnprocessableEntity)
		if body["error"] != "bad_telegram_users" {
			t.Fatalf("%s: %v", users, body)
		}
	}
}

func TestAPollTelegramRefusesIsShownInTheSettings(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()

	for status, want := range map[int]string{
		http.StatusConflict:     pollConflict,
		http.StatusUnauthorized: pollUnauthorized,
		http.StatusBadGateway:   pollUnreachable,
	} {
		b.pollStatus.Store(int32(status))
		wait := h.ops.telegramRound(t.Context())
		if (status == http.StatusConflict) != (wait == botConflictWait) || wait == 0 {
			t.Fatalf("HTTP %d: waits %s", status, wait)
		}

		_, body := h.do(http.MethodGet, "/api/notifications", "")
		if got := body["telegram"].(map[string]any)["problem"]; got != want {
			t.Fatalf("HTTP %d: problem %v, want %s", status, got, want)
		}
	}

	b.pollStatus.Store(http.StatusOK)
	h.ops.telegramRound(t.Context())
	_, body := h.do(http.MethodGet, "/api/notifications", "")
	if got := body["telegram"].(map[string]any)["problem"]; got != "" {
		t.Fatalf("problem after a poll that worked: %v", got)
	}
	if logs := h.logs.String(); strings.Contains(logs, "secret") {
		t.Fatalf("the log holds the bot token:\n%s", logs)
	}
}

func TestAStandbyNeitherPollsNorSendsButtons(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	fakeResolver(t, RulesPathsFor(h.cfg).Dir)
	res, _ := h.do(http.MethodPut, "/api/devices/quarantine", `{"mode":"block"}`)
	expectStatus(t, res, http.StatusOK)
	h.ops.standby.cfg = &standbyConfig{Primary: "192.168.0.2:8443"}

	if wait := h.ops.telegramRound(t.Context()); wait != botIdleWait || len(b.called("getUpdates")) != 0 {
		t.Fatalf("a standby polls: wait %s", wait)
	}

	newDeviceSeen(t, h)
	if buttons := b.buttonsOf(t); len(buttons) != 0 {
		t.Fatalf("a standby's message has buttons: %v", buttons)
	}
}

func TestButtonMessagesAreBounded(t *testing.T) {
	now := time.Now()
	b := &buttonStore{now: func() time.Time { return now }, msgs: map[string]*buttonMessage{}}

	first := b.add([]choice{{label: "a"}})
	for range maxButtonMessages {
		now = now.Add(time.Millisecond)
		b.add([]choice{{label: "a"}})
	}

	if len(b.msgs) != maxButtonMessages {
		t.Fatalf("%d messages kept", len(b.msgs))
	}
	if p := b.take(first[0].Data); p.state != pressGone {
		t.Fatal("the oldest message is the one forgotten")
	}
}

func TestAPressIsAnsweredOnceWhenTheOffsetCannotBeSaved(t *testing.T) {
	h := loggedIn(t)
	b := h.withBot()
	id := quarantinedDevice(t, h)

	// a directory in the file's place: neither read nor replaced
	if err := os.Mkdir(h.ops.notify.bot.offsetPath, 0o700); err != nil {
		t.Fatal(err)
	}

	b.press(b.buttonsOf(t)["Дозволити"], testChat, 42)

	if wait := h.ops.telegramRound(t.Context()); wait != botRetryWait {
		t.Errorf("next round in %s, want a pause of %s", wait, botRetryWait)
	}
	if quarantined(h, id) {
		t.Error("the press did nothing")
	}
	if got := h.ops.notify.bot.offset("123456789"); got != 2 {
		t.Errorf("offset %d: the same press would come again", got)
	}
}

func TestMoreTimeAddsToWhatTheDeviceHasAndRespectsAPause(t *testing.T) {
	h := loggedIn(t)
	id := kidsAtBedtime(t, h)
	now := time.Date(2026, 12, 21, 22, 4, 0, 0, time.Local)
	h.ops.devices.now = func() time.Time { return now }

	press := func() (string, error) {
		return h.ops.runButton(t.Context(), buttonAction{kind: buttonMoreTime, device: id}, now, "en")
	}
	set := func(mode string) {
		t.Helper()

		if _, err := h.ops.devices.Update(id, DeviceChange{Override: &OverrideChange{Mode: mode, Minutes: 120}}); err != nil {
			t.Fatal(err)
		}
	}

	set(rulefile.ProfileKids)

	if done, err := press(); err != nil || !strings.Contains(done, "until 00:34") {
		t.Errorf("on top of two hours: %q, %v", done, err)
	}
	if dev, _ := h.ops.devices.Get(id); !dev.Override.Until.Equal(now.Add(150 * time.Minute)) {
		t.Errorf("until %v", dev.Override.Until)
	}

	set(rulefile.ModeBlocked)

	if _, err := press(); !errors.Is(err, errDevicePaused) {
		t.Errorf("a paused device: %v", err)
	}
	if dev, _ := h.ops.devices.Get(id); dev.Override.Mode != rulefile.ModeBlocked {
		t.Error("the pause ended")
	}
}
