package panel

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
	"github.com/go-chi/chi/v5"
)

// dhcpFieldError is a 422 that names the setting at fault, so the form can mark it.
type dhcpFieldError struct {
	apiError

	Field string `json:"field"`
}

func (s *Server) dhcpRoutes(r chi.Router) {
	r.Get("/dhcp", s.handleDHCP)
	r.Put("/dhcp", s.handleSetDHCP)
	r.Post("/dhcp/probe", s.handleProbeDHCP)
}

// handleDHCP serves GET /api/dhcp: the settings, a proposal from the current network and the server's state.
func (s *Server) handleDHCP(w http.ResponseWriter, _ *http.Request) {
	view, err := s.DHCP()
	if err != nil {
		s.serverError(w, "read the DHCP state", err)

		return
	}

	writeJSON(w, http.StatusOK, view)
}

// handleProbeDHCP serves POST /api/dhcp/probe {"interface"}: looks for DHCP servers on the network.
func (s *Server) handleProbeDHCP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Interface string `json:"interface"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	res, err := s.ProbeDHCP(r.Context(), body.Interface)

	var field *dhcpconf.FieldError

	switch {
	case errors.As(err, &field):
		writeError(w, http.StatusUnprocessableEntity, "bad_interface", err.Error())
	case errors.Is(err, ErrDHCPUnsupported):
		writeError(w, http.StatusConflict, "dhcp_unsupported", err.Error())
	case errors.Is(err, ErrDHCPNotRunning):
		writeError(w, http.StatusServiceUnavailable, "dhcp_not_running", err.Error())
	case err != nil:
		s.serverError(w, "probe for DHCP servers", err)
	default:
		writeJSON(w, http.StatusOK, res)
	}
}

// dhcpBody is DHCPSettings as the form sends them: addresses are text, so a typo is that field's error.
type dhcpBody struct {
	Enabled      bool   `json:"enabled"`
	Interface    string `json:"interface"`
	ServerIP     string `json:"serverIp"`
	Subnet       string `json:"subnet"`
	Router       string `json:"router"`
	RangeStart   string `json:"rangeStart"`
	RangeEnd     string `json:"rangeEnd"`
	LeaseSeconds int    `json:"leaseSeconds"`
	Override     bool   `json:"override"`
}

func (b dhcpBody) settings() (DHCPSettings, error) {
	set := DHCPSettings{
		Enabled: b.Enabled, Interface: b.Interface, LeaseSeconds: b.LeaseSeconds, Override: b.Override,
	}

	for _, f := range []struct {
		name, text string
		out        *netip.Addr
	}{
		{"serverIp", b.ServerIP, &set.ServerIP},
		{"router", b.Router, &set.Router},
		{"rangeStart", b.RangeStart, &set.RangeStart},
		{"rangeEnd", b.RangeEnd, &set.RangeEnd},
	} {
		addr, err := netip.ParseAddr(strings.TrimSpace(f.text))
		if err != nil {
			return set, &dhcpconf.FieldError{Field: f.name, Reason: "not an IP address"}
		}

		*f.out = addr
	}

	subnet, err := netip.ParsePrefix(strings.TrimSpace(b.Subnet))
	if err != nil {
		return set, &dhcpconf.FieldError{Field: "subnet", Reason: "not a network such as 192.168.0.0/24"}
	}

	set.Subnet = subnet

	return set, nil
}

// handleSetDHCP serves PUT /api/dhcp with dhcpBody.
func (s *Server) handleSetDHCP(w http.ResponseWriter, r *http.Request) {
	var body dhcpBody
	if !readJSON(w, r, &body) {
		return
	}

	var view dhcpView

	set, err := body.settings()
	if err == nil {
		view, err = s.SetDHCP(set)
	}

	var (
		field *dhcpconf.FieldError
		other *OtherDHCPServerError
	)

	switch {
	case errors.As(err, &field):
		writeJSON(w, http.StatusUnprocessableEntity,
			dhcpFieldError{Error: "bad_dhcp", Message: err.Error(), Field: field.Field})
	case errors.As(err, &other):
		writeError(w, http.StatusConflict, "dhcp_other_server", err.Error())
	case errors.Is(err, ErrDHCPProbeNeeded):
		writeError(w, http.StatusConflict, "dhcp_probe_needed", err.Error())
	case errors.Is(err, ErrDHCPProbeFailed):
		writeError(w, http.StatusConflict, "dhcp_probe_failed", err.Error())
	case errors.Is(err, ErrDHCPUnsupported):
		writeError(w, http.StatusConflict, "dhcp_unsupported", err.Error())
	case err != nil:
		s.serverError(w, "save the DHCP settings", err)
	default:
		writeJSON(w, http.StatusOK, view)
	}
}

// writeFixedIPError answers a device change that failed on its fixed address; it reports whether it did.
func (s *Server) writeFixedIPError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrBadFixedIP):
		writeError(w, http.StatusUnprocessableEntity, "bad_fixed_ip", err.Error())
	case errors.Is(err, ErrFixedIPTaken):
		writeError(w, http.StatusConflict, "fixed_ip_taken", err.Error())
	case errors.Is(err, ErrFixedIPNoMAC):
		writeError(w, http.StatusConflict, "no_mac", err.Error())
	case errors.Is(err, ErrDHCPNotSetUp):
		writeError(w, http.StatusConflict, "dhcp_not_set_up", err.Error())
	case errors.Is(err, ErrDHCPUnsupported):
		writeError(w, http.StatusConflict, "dhcp_unsupported", err.Error())
	case errors.Is(err, errReservationsNotSaved):
		s.log.Error("Server.handleUpdateDevice: writing the DHCP settings failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "the DHCP settings cannot be saved")
	default:
		return false
	}

	return true
}
