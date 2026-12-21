package panel

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

func (s *Server) anomalyRoutes(r chi.Router) {
	r.Get("/", s.handleAnomalies)
	r.Delete("/", s.handleDismissAnomaly)
	r.Delete("/mutes", s.handleUnmuteAnomalies)
}

// anomalyView is a finding with the name of its device.
type anomalyView struct {
	Anomaly

	Name string `json:"name,omitempty"`
}

type anomalyList struct {
	Items []anomalyView `json:"items"`
	// Muted counts the kinds silenced on a device (Dismiss with mute).
	Muted int `json:"muted"`
}

// handleAnomalies serves GET /api/anomalies: the findings of the last week, newest first (at most
// maxAnomalies).
func (s *Server) handleAnomalies(w http.ResponseWriter, _ *http.Request) {
	items, muted, err := s.anomalies.List(time.Now())
	if err != nil {
		s.serverError(w, "read anomalies", err)

		return
	}

	names := s.devices.NamesByIP()
	out := anomalyList{Items: make([]anomalyView, 0, len(items)), Muted: muted}

	for _, a := range items {
		out.Items = append(out.Items, anomalyView{Anomaly: a, Name: names[a.IP]})
	}

	writeJSON(w, http.StatusOK, out)
}

type dismissBody struct {
	ID   string `json:"id"`
	Mute bool   `json:"mute"`
}

// handleDismissAnomaly serves DELETE /api/anomalies: hides a finding, and with mute its kind on its device.
func (s *Server) handleDismissAnomaly(w http.ResponseWriter, r *http.Request) {
	var body dismissBody
	if !readJSON(w, r, &body) {
		return
	}

	err := s.anomalies.Dismiss(body.ID, body.Mute)
	switch {
	case errors.Is(err, ErrAnomalyNotFound):
		writeError(w, http.StatusNotFound, "anomaly_not_found", "no finding has this id")
	case err != nil:
		s.serverError(w, "dismiss an anomaly", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleUnmuteAnomalies serves DELETE /api/anomalies/mutes: every kind of finding shows again.
func (s *Server) handleUnmuteAnomalies(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	if !readJSON(w, r, &body) {
		return
	}

	if err := s.anomalies.Unmute(); err != nil {
		s.serverError(w, "unmute anomalies", err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
