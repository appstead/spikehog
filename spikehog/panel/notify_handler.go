package panel

import (
	"errors"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
)

// notifyRoutes are /api/notifications, inside the session group.
func (s *Server) notifyRoutes(r chi.Router) {
	r.Get("/", s.handleNotifications)
	r.Put("/", s.handleChangeNotifications)
	r.Delete("/", s.handleRemoveNotifyChannel)
	r.Post("/test", s.handleTestNotification)
}

// notifyView is GET /api/notifications: which channels are set up, without their secrets.
type notifyView struct {
	Telegram *telegramView  `json:"telegram"`
	Ntfy     *ntfyView      `json:"ntfy"`
	Events   NotifyEvents   `json:"events"`
	Report   ReportSchedule `json:"report"`
}

type telegramView struct {
	ChatID string  `json:"chatId"`
	Users  []int64 `json:"users"`
	// Problem is why the button presses do not arrive (pollConflict, …); empty while they do.
	Problem string `json:"problem"`
}

type ntfyView struct {
	// Server is the ntfy host; the topic is a secret.
	Server string `json:"server"`
}

func (s *Server) viewOfNotify(cfg NotifyConfig) notifyView {
	v := notifyView{Events: cfg.Events, Report: cfg.Report}

	if cfg.Telegram != nil {
		users := cfg.Telegram.Users
		if users == nil {
			users = []int64{}
		}

		v.Telegram = &telegramView{ChatID: cfg.Telegram.ChatID, Users: users, Problem: s.notify.bot.lastProblem()}
	}

	if cfg.Ntfy != nil {
		v.Ntfy = &ntfyView{Server: cfg.Ntfy.server()}
	}

	return v
}

// notifyChange is a PUT /api/notifications body: a missing field keeps its value.
type notifyChange struct {
	Telegram *TelegramChannel `json:"telegram"`
	// TelegramUsers replaces the list of people who may press buttons, keeping the channel.
	TelegramUsers *[]int64        `json:"telegramUsers"`
	Ntfy          *NtfyChannel    `json:"ntfy"`
	Events        *NotifyEvents   `json:"events"`
	Report        *ReportSchedule `json:"report"`
}

// apply makes the change to cfg, or says which part is invalid.
func (c notifyChange) apply(cfg *NotifyConfig) error {
	if c.Telegram != nil {
		t, err := c.Telegram.normalized()
		if err != nil {
			return err
		}

		cfg.Telegram = &t
	}

	if c.TelegramUsers != nil {
		if err := setTelegramUsers(cfg, *c.TelegramUsers); err != nil {
			return err
		}
	}

	if c.Ntfy != nil {
		n, err := c.Ntfy.normalized()
		if err != nil {
			return err
		}

		cfg.Ntfy = &n
	}

	if c.Events != nil {
		cfg.Events = *c.Events
	}

	if c.Report != nil {
		if err := c.Report.valid(); err != nil {
			return err
		}

		cfg.Report = *c.Report
	}

	return nil
}

func setTelegramUsers(cfg *NotifyConfig, users []int64) error {
	if cfg.Telegram == nil {
		return ErrNotConfigured
	}

	if !validTelegramUsers(users) {
		return ErrBadTelegramUsers
	}

	t := *cfg.Telegram
	t.Users = slices.Compact(slices.Sorted(slices.Values(users)))
	cfg.Telegram = &t

	return nil
}

type channelBody struct {
	Channel string `json:"channel"`
}

func (s *Server) handleNotifications(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.notify.store.Get()
	if err != nil {
		s.serverError(w, "read notification settings", err)

		return
	}

	writeJSON(w, http.StatusOK, s.viewOfNotify(cfg))
}

// handleChangeNotifications serves PUT /api/notifications: sets a channel or the events.
func (s *Server) handleChangeNotifications(w http.ResponseWriter, r *http.Request) {
	var body notifyChange
	if !readJSON(w, r, &body) {
		return
	}

	cfg, err := s.notify.store.Update(body.apply)

	switch {
	case errors.Is(err, ErrBadTelegram):
		writeError(w, http.StatusUnprocessableEntity, "bad_telegram", err.Error())
	case errors.Is(err, ErrBadTelegramUsers):
		writeError(w, http.StatusUnprocessableEntity, "bad_telegram_users", err.Error())
	case errors.Is(err, ErrNotConfigured):
		writeError(w, http.StatusUnprocessableEntity, "not_configured", err.Error())
	case errors.Is(err, ErrBadNtfy):
		writeError(w, http.StatusUnprocessableEntity, "bad_ntfy", err.Error())
	case errors.Is(err, ErrBadReportTime):
		writeError(w, http.StatusUnprocessableEntity, "bad_report_time", err.Error())
	case err != nil:
		s.serverError(w, "save notification settings", err)
	default:
		if body.Telegram != nil { // a new bot or chat: the old one's poll problem says nothing about it
			s.notify.bot.setProblem("")
		}

		s.log.Info("notification settings changed", "telegram", cfg.Telegram != nil, "ntfy", cfg.Ntfy != nil,
			"client", clientAddr(r))
		writeJSON(w, http.StatusOK, s.viewOfNotify(cfg))
	}
}

// handleRemoveNotifyChannel serves DELETE /api/notifications {channel: telegram|ntfy}.
func (s *Server) handleRemoveNotifyChannel(w http.ResponseWriter, r *http.Request) {
	var body channelBody
	if !readJSON(w, r, &body) {
		return
	}

	channel := body.Channel
	if channel != ChannelTelegram && channel != ChannelNtfy {
		writeError(w, http.StatusUnprocessableEntity, "bad_channel", "channel is telegram or ntfy")

		return
	}

	cfg, err := s.notify.store.Update(func(cfg *NotifyConfig) error {
		if channel == ChannelTelegram {
			cfg.Telegram = nil
		} else {
			cfg.Ntfy = nil
		}

		return nil
	})
	if err != nil {
		s.serverError(w, "save notification settings", err)

		return
	}

	s.log.Info("notification channel removed", "channel", channel, "client", clientAddr(r))
	writeJSON(w, http.StatusOK, s.viewOfNotify(cfg))
}

// handleTestNotification serves POST /api/notifications/test {channel}: sends a test message through
// that channel alone and says whether it went out.
func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	var body channelBody
	if !readJSON(w, r, &body) {
		return
	}

	cfg, err := s.notify.store.Get()
	if err != nil {
		s.serverError(w, "read notification settings", err)

		return
	}

	one := NotifyConfig{Events: cfg.Events}

	switch body.Channel {
	case ChannelTelegram:
		one.Telegram = cfg.Telegram
	case ChannelNtfy:
		one.Ntfy = cfg.Ntfy
	default:
		writeError(w, http.StatusUnprocessableEntity, "bad_channel", "channel is telegram or ntfy")

		return
	}

	if !one.configured() {
		writeError(w, http.StatusUnprocessableEntity, "not_configured", ErrNotConfigured.Error())

		return
	}

	test := message{text: tr(s.lang(), "spikehog: тестове сповіщення. Якщо ви його бачите, усе працює.",
		"spikehog: a test notification. If you see it, everything works.")}
	if _, err := s.notify.sender.send(r.Context(), one, test); err != nil {
		logSendError(s.log, "Server.handleTestNotification", err)
		writeError(w, http.StatusBadGateway, "notify_failed", err.Error())

		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}
