package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// QuarantineMode is what a device the user has not approved gets while quarantine is on.
type QuarantineMode string

const (
	QuarantineOff QuarantineMode = ""
	// QuarantineFilter: the kids lists, without safe search.
	QuarantineFilter QuarantineMode = rulefile.QuarantineFilter
	// QuarantineBlock: no answers at all.
	QuarantineBlock QuarantineMode = rulefile.QuarantineBlock
)

var ErrBadQuarantine = errors.New("quarantine is off, filter or block")

func (m QuarantineMode) valid() bool {
	return m == QuarantineOff || m == QuarantineFilter || m == QuarantineBlock
}

// Quarantine is the mode for new devices.
func (d *Devices) Quarantine() QuarantineMode {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.quarantine
}

// SetQuarantine sets the mode for new devices. The devices known when it goes on stay as they are;
// switching it off lets every device out, so switching it on again starts from the devices known then.
func (d *Devices) SetQuarantine(mode QuarantineMode) error {
	if !mode.valid() {
		return ErrBadQuarantine
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	old, before := d.quarantine, d.cloneAll()
	d.setQuarantine(mode)

	if err := d.save(); err != nil {
		d.quarantine, d.devices = old, before

		return err
	}

	return nil
}

// setQuarantine changes the mode in memory. Callers hold d.mu.
func (d *Devices) setQuarantine(mode QuarantineMode) {
	d.quarantine = mode

	if mode == QuarantineOff {
		for _, dev := range d.devices {
			dev.Quarantined = false
		}
	}
}

// known lists the clients quarantine leaves alone: every approved device by its MAC address, and the
// addresses it was seen at last, with that MAC address. Sorted, so an unchanged list rewrites nothing.
// Callers hold d.mu.
func (d *Devices) known() []rulefile.KnownClient {
	var out []rulefile.KnownClient

	for _, dev := range d.devices {
		if !dev.Quarantined && dev.MAC != "" {
			out = append(out, rulefile.KnownClient{Client: dev.MAC})
		}
	}

	for addr, dev := range d.owners() {
		if !dev.Quarantined {
			out = append(out, rulefile.KnownClient{Client: addr, MAC: dev.MAC})
		}
	}

	slices.SortFunc(out, func(a, b rulefile.KnownClient) int { return strings.Compare(a.Client, b.Client) })

	return out
}

type quarantineBody struct {
	Mode QuarantineMode `json:"mode"`
}

// quarantineUpdate answers a change: the mode, and whether Blocky uses it yet.
type quarantineUpdate struct {
	Mode    QuarantineMode `json:"mode"`
	Applied bool           `json:"applied"`
}

// handleSetQuarantine serves PUT /api/devices/quarantine {mode: "" | filter | block}.
func (s *Server) handleSetQuarantine(w http.ResponseWriter, r *http.Request) {
	var body quarantineBody
	if !readJSON(w, r, &body) {
		return
	}

	update, err := s.SetQuarantine(r.Context(), body.Mode, clientAddr(r))

	switch {
	case errors.Is(err, ErrBadQuarantine):
		writeError(w, http.StatusUnprocessableEntity, "bad_quarantine", err.Error())
	case err != nil:
		s.log.Error("Server.handleSetQuarantine: saving failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "quarantine cannot be saved")
	default:
		writeJSON(w, http.StatusOK, update)
	}
}

// SetQuarantine sets the mode for new devices and waits a moment for Blocky to use it.
func (o *Ops) SetQuarantine(ctx context.Context, mode QuarantineMode, actor string) (quarantineUpdate, error) {
	if err := o.devices.SetQuarantine(mode); err != nil {
		return quarantineUpdate{}, err
	}

	changed, err := o.syncProfiles()
	if err != nil {
		return quarantineUpdate{}, fmt.Errorf("%w: %w", errProfilesNotSaved, err)
	}

	applied := true
	if changed {
		applied = o.waitApplied(ctx)
	}

	o.log.Info("quarantine changed", "mode", string(mode), "client", actor)

	return quarantineUpdate{Mode: mode, Applied: applied}, nil
}
