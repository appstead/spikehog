package panel

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// standbyRoutes are the endpoints, behind a session, for being a standby and seeing the standbys.
func (s *Server) standbyRoutes(r chi.Router) {
	r.Get("/", s.handleStandby)
	r.Post("/", s.handlePairStandby)
	r.Post("/fingerprint", s.handlePrimaryFingerprint)
	r.Delete("/", s.handleUnpairStandby)
	r.Post("/sync", s.handleSyncStandby)
}

// primaryView is this spikehog's primary, when it is a standby.
type primaryView struct {
	Address     string    `json:"address"`
	Fingerprint string    `json:"fingerprint"`
	PairedAt    time.Time `json:"pairedAt"`
	LastSync    time.Time `json:"lastSync,omitzero"`
	LastTry     time.Time `json:"lastTry,omitzero"`
	// Error is the last sync's error code, empty when it worked.
	Error string `json:"error,omitempty"`
	// ClockSkewSec is the primary's clock minus this one's, when it is off by more than clockSkewShown.
	ClockSkewSec int64  `json:"clockSkewSec,omitempty"`
	Release      string `json:"release,omitempty"`
}

type standbyView struct {
	// Node is this machine's name: each node's journal is its own.
	Node     string          `json:"node"`
	Primary  *primaryView    `json:"primary"`
	Standbys []standbyStatus `json:"standbys"`
}

// handleStandby serves GET /api/standby.
func (s *Server) handleStandby(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	view := standbyView{Node: cleanLabel(host, maxNodeName), Standbys: s.Standbys(r.Context())}

	if cfg, st := s.standby.snapshot(); cfg != nil {
		view.Primary = &primaryView{
			Address: cfg.Primary, Fingerprint: cfg.Fingerprint, PairedAt: cfg.PairedAt,
			LastSync: st.LastSync, LastTry: st.LastTry, Error: st.Error, Release: st.Release,
		}

		if st.Skew > clockSkewShown || st.Skew < -clockSkewShown {
			view.Primary.ClockSkewSec = int64(st.Skew / time.Second)
		}
	}

	writeJSON(w, http.StatusOK, view)
}

// handlePrimaryFingerprint serves POST /api/standby/fingerprint {address}: the CA of the spikehog there, for
// the user to compare before pairing.
func (s *Server) handlePrimaryFingerprint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string `json:"address"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	fp, err := s.PrimaryFingerprint(r.Context(), body.Address, s.ownFingerprint())
	if err != nil {
		s.writeStandbyError(w, "read the primary's fingerprint for", err)

		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"fingerprint": fp})
}

// ownFingerprint is this panel's CA fingerprint; "" when HTTPS is off.
func (s *Server) ownFingerprint() string {
	if s.tls == nil {
		return ""
	}

	return s.tls.Fingerprint()
}

type pairBody struct {
	Address string `json:"address"`
	Token   string `json:"token"`
	// Fingerprint is the primary's CA as POST /api/standby/fingerprint gave it and the user confirmed.
	Fingerprint string `json:"fingerprint"`
}

// handlePairStandby serves POST /api/standby: this spikehog becomes a standby of the primary named.
func (s *Server) handlePairStandby(w http.ResponseWriter, r *http.Request) {
	var body pairBody
	if !readJSON(w, r, &body) {
		return
	}

	err := s.PairStandby(r.Context(), Pairing{
		Address: body.Address, Token: strings.TrimSpace(body.Token), Fingerprint: body.Fingerprint, Own: s.ownFingerprint(),
	})
	if err != nil {
		s.writeStandbyError(w, "pair", err)

		return
	}

	s.log.Info("standby paired", "primary", s.standby.paired(), "client", clientAddr(r))
	writeJSON(w, http.StatusOK, map[string]string{"fingerprint": body.Fingerprint})
}

// handleUnpairStandby serves DELETE /api/standby.
func (s *Server) handleUnpairStandby(w http.ResponseWriter, r *http.Request) {
	if err := s.UnpairStandby(); err != nil {
		s.writeStandbyError(w, "unpair", err)

		return
	}

	s.log.Info("standby unpaired", "client", clientAddr(r))
	w.WriteHeader(http.StatusNoContent)
}

// handleSyncStandby serves POST /api/standby/sync: copy the primary now.
func (s *Server) handleSyncStandby(w http.ResponseWriter, r *http.Request) {
	if err := s.SyncStandby(r.Context()); err != nil {
		s.writeStandbyError(w, "sync", err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeStandbyError(w http.ResponseWriter, what string, err error) {
	if se, ok := errors.AsType[*SyncError](err); ok {
		// the cause stays in the log: it can name addresses and certificates
		writeError(w, http.StatusBadGateway, se.Code, "the primary: "+se.Code)

		return
	}

	switch {
	case errors.Is(err, ErrBadPrimaryAddress):
		writeError(w, http.StatusUnprocessableEntity, "bad_address", err.Error())
	case errors.Is(err, ErrBadSyncToken):
		writeError(w, http.StatusUnprocessableEntity, "bad_token", err.Error())
	case errors.Is(err, ErrBadFingerprint):
		writeError(w, http.StatusUnprocessableEntity, "bad_fingerprint", err.Error())
	case errors.Is(err, ErrNotStandby):
		writeError(w, http.StatusConflict, "not_standby", err.Error())
	default:
		s.serverError(w, what+" the standby", err)
	}
}

// standbyReadOnly refuses changes to what a standby copies: the next sync would undo them.
func (s *Server) standbyReadOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || s.standby.paired() == "" ||
			!syncedPath(r.URL.Path) {
			next.ServeHTTP(w, r)

			return
		}

		writeError(w, http.StatusConflict, codeStandbyManaged, ErrStandbyManaged.Error())
	})
}

// syncedPath: the endpoints that change what a standby copies from its primary.
func syncedPath(p string) bool {
	for _, prefix := range []string{"/api/rules", "/api/devices", "/api/settings", "/api/backup", "/api/iot/allow"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}

	return false
}
