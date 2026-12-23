package panel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

const (
	// botPollWait is how long Telegram holds a getUpdates request open while nobody presses anything.
	botPollWait = 25 * time.Second
	// botIdleWait is how often the poller looks for a Telegram channel while there is none.
	botIdleWait = 30 * time.Second
	// botRetryWait follows a failed poll; botConflictWait one Telegram refused because a webhook or another
	// program reads the bot's updates.
	botRetryWait    = 15 * time.Second
	botConflictWait = time.Minute
	// botAnswerLimit bounds a Bot API answer: a batch of updates is a few kilobytes.
	botAnswerLimit = 1 << 20

	// buttonLife is how long a message's buttons work.
	buttonLife = time.Hour
	// maxButtonMessages bounds the messages whose buttons the panel remembers.
	maxButtonMessages = 256
	// moreTimeMinutes is what "+30 min" gives a kids device.
	moreTimeMinutes = 30
	// telegramActor names a button press in the log, next to people's IP addresses and assistants' tokens.
	telegramActor = "telegram"
	clockFormat   = "15:04"
)

// Poll problems, as GET /api/notifications names them.
const (
	pollConflict     = "conflict"
	pollUnauthorized = "unauthorized"
	pollUnreachable  = "unreachable"
)

var (
	errUnknownButton = errors.New("unknown button")
	// errDevicePaused: more time would end a pause that somebody set on purpose.
	errDevicePaused = errors.New("the device is paused")
)

type buttonKind int

const (
	buttonApprove buttonKind = iota
	buttonKeep
	buttonMoreTime
)

func (k buttonKind) name() string {
	switch k {
	case buttonApprove:
		return "approve"
	case buttonKeep:
		return "keep in quarantine"
	case buttonMoreTime:
		return "more time"
	}

	return "unknown"
}

// buttonAction is what a button does, to which device.
type buttonAction struct {
	kind   buttonKind
	device string
}

// choice is a button under a message: its label and its action.
type choice struct {
	label  string
	action buttonAction
}

// buttonMessage is one message's buttons: the first press answers the message, and later ones say so.
type buttonMessage struct {
	actions []buttonAction
	expires time.Time
	done    string
}

// buttonStore remembers the buttons of the messages sent in the last buttonLife. A button's callback data
// is its message's random id and its own index; nothing in it is a device id or a setting.
type buttonStore struct {
	mu   sync.Mutex
	now  func() time.Time
	msgs map[string]*buttonMessage
}

func (b *buttonStore) add(choices []choice) []botButton {
	id := rand.Text()

	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.now()
	b.prune(now)

	msg := &buttonMessage{actions: make([]buttonAction, 0, len(choices)), expires: now.Add(buttonLife)}
	buttons := make([]botButton, 0, len(choices))

	for i, c := range choices {
		msg.actions = append(msg.actions, c.action)
		buttons = append(buttons, botButton{Text: c.label, Data: id + ":" + strconv.Itoa(i)})
	}

	b.msgs[id] = msg

	return buttons
}

// prune forgets expired messages, and the one expiring first while there are too many. Callers hold b.mu.
func (b *buttonStore) prune(now time.Time) {
	maps.DeleteFunc(b.msgs, func(_ string, m *buttonMessage) bool { return !now.Before(m.expires) })

	for len(b.msgs) >= maxButtonMessages {
		first := ""
		for id, m := range b.msgs {
			if first == "" || m.expires.Before(b.msgs[first].expires) {
				first = id
			}
		}

		delete(b.msgs, first)
	}
}

type pressState int

const (
	pressNew pressState = iota
	pressDone
	pressGone
)

// press is what a button's callback data names.
type press struct {
	id     string
	action buttonAction
	state  pressState
	// done is how the message was answered, when state is pressDone.
	done string
}

func (b *buttonStore) take(data string) press {
	id, index, _ := strings.Cut(data, ":")

	b.mu.Lock()
	defer b.mu.Unlock()

	msg := b.msgs[id]
	if msg == nil || !b.now().Before(msg.expires) {
		return press{state: pressGone}
	}

	if msg.done != "" {
		return press{id: id, state: pressDone, done: msg.done}
	}

	i, err := strconv.Atoi(index)
	if err != nil || i < 0 || i >= len(msg.actions) {
		return press{state: pressGone}
	}

	return press{id: id, action: msg.actions[i], state: pressNew}
}

// finish records how a message was answered: its buttons do nothing more.
func (b *buttonStore) finish(id, done string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if msg := b.msgs[id]; msg != nil {
		msg.done = done
	}
}

// telegramBot reads the presses of the buttons: the update offset in panel/telegram.json, and the last
// poll's problem for the settings.
type telegramBot struct {
	offsetPath string
	buttons    *buttonStore
	wait       time.Duration

	mu      sync.Mutex
	problem string
	// handled is the offset as last saved, or as it should have been; empty until the first save.
	handled botOffset
}

func newTelegramBot(panelDir string) *telegramBot {
	return &telegramBot{
		offsetPath: filepath.Join(panelDir, "telegram.json"),
		buttons:    &buttonStore{now: time.Now, msgs: map[string]*buttonMessage{}},
		wait:       botPollWait,
	}
}

// botOffset is panel/telegram.json: the next update to read, for the bot it belongs to.
type botOffset struct {
	Bot    string `json:"bot"`
	Offset int64  `json:"offset"`
}

// offset is the next update of bot to read; 0, Telegram's oldest, for another bot or without a file.
func (b *telegramBot) offset(bot string) int64 {
	b.mu.Lock()
	kept := b.handled
	b.mu.Unlock()

	if kept.Bot == bot {
		return kept.Offset
	}

	raw, err := os.ReadFile(b.offsetPath)
	if err != nil {
		return 0
	}

	var o botOffset
	if json.Unmarshal(raw, &o) != nil || o.Bot != bot {
		return 0
	}

	return o.Offset
}

// saveOffset keeps the offset in memory too, so a press is answered once even when the disk takes nothing.
func (b *telegramBot) saveOffset(bot string, offset int64) error {
	b.mu.Lock()
	b.handled = botOffset{Bot: bot, Offset: offset}
	b.mu.Unlock()

	raw, err := json.Marshal(botOffset{Bot: bot, Offset: offset})
	if err != nil {
		return fmt.Errorf("encode the update offset: %w", err)
	}

	return writeFileAtomic(b.offsetPath, raw, secretFileMode)
}

// setProblem records the last poll's problem and reports whether it is another one than before.
func (b *telegramBot) setProblem(problem string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	changed := b.problem != problem
	b.problem = problem

	return changed
}

func (b *telegramBot) lastProblem() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.problem
}

// The Bot API as the panel reads it.
type (
	botAnswer struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	botUpdate struct {
		UpdateID int64        `json:"update_id"`
		Callback *botCallback `json:"callback_query"`
	}
	botCallback struct {
		ID      string      `json:"id"`
		From    botUser     `json:"from"`
		Message *botMessage `json:"message"`
		Data    string      `json:"data"`
	}
	botUser struct {
		ID int64 `json:"id"`
	}
	botMessage struct {
		MessageID int64   `json:"message_id"`
		Chat      botChat `json:"chat"`
		Text      string  `json:"text"`
	}
	botChat struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
)

// The Bot API methods' parameters.
type (
	botSend struct {
		ChatID    string       `json:"chat_id"`
		Text      string       `json:"text"`
		NoPreview bool         `json:"disable_web_page_preview"`
		Keyboard  *botKeyboard `json:"reply_markup,omitempty"`
	}
	botEdit struct {
		ChatID    int64       `json:"chat_id"`
		MessageID int64       `json:"message_id"`
		Text      string      `json:"text"`
		Keyboard  botKeyboard `json:"reply_markup"`
	}
	botPressAnswer struct {
		ID   string `json:"callback_query_id"`
		Text string `json:"text"`
	}
	botPoll struct {
		Offset  int64    `json:"offset"`
		Timeout int      `json:"timeout"`
		Allowed []string `json:"allowed_updates"`
	}
	botKeyboard struct {
		Rows [][]botButton `json:"inline_keyboard"`
	}
)

// BotError is a Bot API request Telegram refused.
type BotError struct {
	Status int
}

func (e *BotError) Error() string { return "telegram answered HTTP " + strconv.Itoa(e.Status) }

// call runs a Bot API method and decodes its result into result, when that is not nil. Errors carry no URL:
// it holds the bot token.
func (s *sender) call(ctx context.Context, client *http.Client, token, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode %s: %w", method, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.telegramAPI+"/bot"+token+"/"+method,
		bytes.NewReader(body))
	if err != nil {
		return &SendError{Channel: ChannelTelegram, Reason: "bad address"}
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return &SendError{Channel: ChannelTelegram, Reason: failureReason(err)}
	}
	defer resp.Body.Close()

	var a botAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, botAnswerLimit)).Decode(&a); err != nil ||
		resp.StatusCode != http.StatusOK || !a.OK {
		return &BotError{Status: resp.StatusCode}
	}

	if result == nil {
		return nil
	}

	if err := json.Unmarshal(a.Result, result); err != nil {
		return fmt.Errorf("parse %s: %w", method, err)
	}

	return nil
}

func pollProblem(err error) string {
	var be *BotError

	switch {
	case errors.As(err, &be) && be.Status == http.StatusConflict:
		return pollConflict
	case errors.As(err, &be) && (be.Status == http.StatusUnauthorized || be.Status == http.StatusNotFound):
		return pollUnauthorized
	default:
		return pollUnreachable
	}
}

// offer is the choices for a message's buttons; none on a standby, whose devices are its primary's to change.
func (o *Ops) offer(choices ...choice) []choice {
	if o.standby.paired() != "" {
		return nil
	}

	return choices
}

// watchTelegram answers the presses of Telegram buttons until ctx ends. It only asks Telegram (getUpdates,
// a long poll): nothing reaches the panel from outside.
func (o *Ops) watchTelegram(ctx context.Context) {
	for {
		wait := o.telegramRound(ctx)
		if ctx.Err() != nil {
			return
		}

		if wait == 0 {
			continue
		}

		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()

			return
		case <-t.C:
		}
	}
}

// telegramRound reads the presses once and answers them; it says how long to wait before the next round.
func (o *Ops) telegramRound(ctx context.Context) time.Duration {
	n := o.notify

	cfg, err := n.store.Get()
	if err != nil || cfg.Telegram == nil || o.standby.paired() != "" {
		n.bot.setProblem("")

		return botIdleWait
	}

	tg := *cfg.Telegram
	offset := n.bot.offset(tg.botID())

	var updates []botUpdate

	err = n.sender.call(ctx, n.sender.poll, tg.BotToken, "getUpdates", botPoll{
		Offset: offset, Timeout: int(n.bot.wait / time.Second), Allowed: []string{"callback_query"},
	}, &updates)
	if ctx.Err() != nil {
		return 0
	}

	if err != nil {
		problem := pollProblem(err)
		if n.bot.setProblem(problem) {
			o.log.Warn("Ops.telegramRound: Telegram does not give the button presses", "problem", problem,
				"error", err)
		}

		if problem == pollConflict {
			return botConflictWait
		}

		return botRetryWait
	}

	n.bot.setProblem("")

	for _, u := range updates {
		if u.Callback != nil {
			o.pressed(ctx, tg, *u.Callback)
		}

		offset = max(offset, u.UpdateID+1)
	}

	if len(updates) > 0 {
		if err := n.bot.saveOffset(tg.botID(), offset); err != nil {
			o.log.Error("Ops.telegramRound: the update offset is not saved", "error", err)

			return botRetryWait
		}
	}

	return 0
}

// pressed answers one button press: from the channel's chat and a person it lets press, once, within
// buttonLife. The action runs through Ops, as the HTTP API's and MCP's do.
func (o *Ops) pressed(ctx context.Context, tg TelegramChannel, q botCallback) {
	lang := o.lang()

	if q.Message == nil || !tg.mayPress(q.Message.Chat, q.From.ID) {
		o.log.Warn("Ops.pressed: a press from outside the channel's chat or people is ignored")
		o.answerPress(ctx, tg, q.ID, tr(lang, "Ця кнопка тут не діє.", "This button does nothing here."))

		return
	}

	p := o.notify.bot.buttons.take(q.Data)

	switch p.state {
	case pressGone:
		o.answerPress(ctx, tg, q.ID, tr(lang, "Кнопка вже не діє. Відкрийте панель spikehog.",
			"The button no longer works. Open the spikehog panel."))

		return
	case pressDone:
		o.answerPress(ctx, tg, q.ID, tr(lang, "Уже зроблено: ", "Done already: ")+p.done)

		return
	case pressNew:
	}

	done, err := o.runButton(ctx, p.action, o.notify.now(), lang)
	if err != nil {
		o.log.Warn("Ops.pressed: the button's action failed", "action", p.action.kind.name(),
			"device", p.action.device, "error", err)
		o.answerPress(ctx, tg, q.ID, buttonFailure(err, lang))

		return
	}

	o.notify.bot.buttons.finish(p.id, done)
	o.log.Info("Ops.pressed: a Telegram button was pressed", "action", p.action.kind.name(),
		"device", p.action.device)

	// an empty keyboard takes the buttons away
	err = o.notify.sender.call(ctx, o.notify.sender.client, tg.BotToken, "editMessageText", botEdit{
		ChatID: q.Message.Chat.ID, MessageID: q.Message.MessageID, Text: q.Message.Text + "\n\n" + done,
		Keyboard: botKeyboard{Rows: [][]botButton{}},
	}, nil)
	if err != nil {
		o.log.Warn("Ops.pressed: the message is not marked done", "error", err)
	}

	o.answerPress(ctx, tg, q.ID, done)
}

// answerPress shows text over the chat, and stops the button's spinner.
func (o *Ops) answerPress(ctx context.Context, tg TelegramChannel, id, text string) {
	err := o.notify.sender.call(ctx, o.notify.sender.client, tg.BotToken, "answerCallbackQuery",
		botPressAnswer{ID: id, Text: text}, nil)
	if err != nil {
		o.log.Warn("Ops.answerPress: Telegram did not take the answer", "error", err)
	}
}

// runButton does what a button says and returns the line the message gets, in lang.
func (o *Ops) runButton(ctx context.Context, a buttonAction, now time.Time, lang string) (string, error) {
	at := now.Format(clockFormat)

	switch a.kind {
	case buttonApprove:
		_, err := o.UpdateDevice(ctx, a.device, DeviceChange{Approve: true}, telegramActor)

		return tr(lang, "Дозволено о ", "Allowed at ") + at + ".", err
	case buttonKeep:
		if _, ok := o.devices.Get(a.device); !ok {
			return "", ErrDeviceNotFound
		}

		return tr(lang, "Лишено в карантині о ", "Kept in quarantine at ") + at + ".", nil
	case buttonMoreTime:
		minutes, err := o.moreTime(a.device, now)
		if err != nil {
			return "", err
		}

		more := &OverrideChange{Mode: rulefile.ProfileKids, Minutes: minutes}
		_, err = o.UpdateDevice(ctx, a.device, DeviceChange{Override: more}, telegramActor)
		until := now.Add(time.Duration(minutes) * time.Minute).Format(clockFormat)

		return fmt.Sprintf(tr(lang, "Додано 30 хв о %s, до %s.", "30 min added at %s, until %s."), at, until), err
	}

	return "", errUnknownButton
}

// moreTime is how many minutes from now the device's time without its schedule lasts with moreTimeMinutes on
// top of what it has already.
func (o *Ops) moreTime(id string, now time.Time) (int, error) {
	dev, ok := o.devices.Get(id)
	if !ok {
		return 0, ErrDeviceNotFound
	}

	cur := dev.activeOverride(now)

	switch {
	case cur == nil:
		return moreTimeMinutes, nil
	case cur.Mode != rulefile.ProfileKids:
		return 0, errDevicePaused
	}

	left := int((cur.Until.Sub(now) + time.Minute - 1) / time.Minute)

	return min(left+moreTimeMinutes, int(maxOverride/time.Minute)), nil
}

func buttonFailure(err error, lang string) string {
	switch {
	case errors.Is(err, errDevicePaused):
		return tr(lang, "Пристрій на паузі. Зніміть її в панелі.", "The device is paused. End the pause in the panel.")
	case errors.Is(err, ErrDeviceNotFound):
		return tr(lang, "Цього пристрою вже немає в панелі.", "This device is no longer in the panel.")
	case errors.Is(err, ErrBadOverride):
		return tr(lang, "Пристрій уже не дитячий.", "The device is no longer a kids device.")
	default:
		return tr(lang, "Не вдалося. Відкрийте панель spikehog.", "That failed. Open the spikehog panel.")
	}
}
