package panel

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
)

const testMessage = "spikehog: тестове сповіщення. Якщо ви його бачите, усе працює."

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
	ChatID string `json:"chatId"`
}

type ntfyView struct {
	// Server is the ntfy host; the topic is a secret.
	Server string `json:"server"`
}

func viewOfNotify(cfg NotifyConfig) notifyView {
	v := notifyView{Events: cfg.Events, Report: cfg.Report}

	if cfg.Telegram != nil {
		v.Telegram = &telegramView{ChatID: cfg.Telegram.ChatID}
	}

	if cfg.Ntfy != nil {
		v.Ntfy = &ntfyView{Server: cfg.Ntfy.server()}
	}

	return v
}

// notifyChange is a PUT /api/notifications body: a missing field keeps its value.
type notifyChange struct {
	Telegram *TelegramChannel `json:"telegram"`
	Ntfy     *NtfyChannel     `json:"ntfy"`
	Events   *NotifyEvents    `json:"events"`
	Report   *ReportSchedule  `json:"report"`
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

	writeJSON(w, http.StatusOK, viewOfNotify(cfg))
}

// handleChangeNotifications serves PUT /api/notifications: sets a channel or the events.
func (s *Server) handleChangeNotifications(w http.ResponseWriter, r *http.Request) {
	var body notifyChange
	if !readJSON(w, r, &body) {
		return
	}

	cfg, err := s.notify.store.Update(func(cfg *NotifyConfig) error {
		if body.Telegram != nil {
			t, err := body.Telegram.normalized()
			if err != nil {
				return err
			}

			cfg.Telegram = &t
		}

		if body.Ntfy != nil {
			n, err := body.Ntfy.normalized()
			if err != nil {
				return err
			}

			cfg.Ntfy = &n
		}

		if body.Events != nil {
			cfg.Events = *body.Events
		}

		if body.Report != nil {
			if err := body.Report.valid(); err != nil {
				return err
			}

			cfg.Report = *body.Report
		}

		return nil
	})

	switch {
	case errors.Is(err, ErrBadTelegram):
		writeError(w, http.StatusUnprocessableEntity, "bad_telegram", err.Error())
	case errors.Is(err, ErrBadNtfy):
		writeError(w, http.StatusUnprocessableEntity, "bad_ntfy", err.Error())
	case errors.Is(err, ErrBadReportTime):
		writeError(w, http.StatusUnprocessableEntity, "bad_report_time", err.Error())
	case err != nil:
		s.serverError(w, "save notification settings", err)
	default:
		s.log.Info("notification settings changed", "telegram", cfg.Telegram != nil, "ntfy", cfg.Ntfy != nil,
			"client", clientAddr(r))
		writeJSON(w, http.StatusOK, viewOfNotify(cfg))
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
	writeJSON(w, http.StatusOK, viewOfNotify(cfg))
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

	if err := s.notify.sender.send(r.Context(), one, testMessage); err != nil {
		logSendError(s.log, "Server.handleTestNotification", err)
		writeError(w, http.StatusBadGateway, "notify_failed", err.Error())

		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}
