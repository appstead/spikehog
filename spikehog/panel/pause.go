package panel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// DeviceRole marks a device a pause would cut more than itself off: the UI asks twice before pausing it, and
// a pause by kind leaves it out.
type DeviceRole string

const (
	// RoleRouter is at the default route's gateway (Linux only): it may ask for the whole network.
	RoleRouter DeviceRole = "router"
	// RoleSpikehog is the machine spikehog runs on.
	RoleSpikehog DeviceRole = "spikehog"
)

// ErrBadPause is a pause by kind without a device kind, or with a length out of range.
var ErrBadPause = fmt.Errorf("a pause by kind needs a device kind and 0 (resume) to %d minutes",
	int(maxOverride/time.Minute))

// roles maps the addresses of the machine spikehog runs on and of the router to their role.
func (o *Ops) roles() map[string]DeviceRole {
	out := map[string]DeviceRole{}

	for _, ip := range o.hostAddrs() {
		out[ip.Unmap().String()] = RoleSpikehog
	}

	if n, err := o.dhcp.network(); err == nil && n.Router.IsValid() {
		out[n.Router.Unmap().String()] = RoleRouter
	}

	return out
}

// systemHostAddrs are this machine's addresses, loopback included: the panel and Blocky share its network.
func systemHostAddrs() []netip.Addr {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}

	out := make([]netip.Addr, 0, len(addrs))

	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}

	return out
}

// roleOf is the role of a device with addrs, or "".
func roleOf(addrs []string, roles map[string]DeviceRole) DeviceRole {
	var role DeviceRole

	for _, a := range addrs {
		switch roles[a] {
		case RoleRouter:
			return RoleRouter
		case RoleSpikehog:
			role = RoleSpikehog
		}
	}

	return role
}

// PauseKind pauses every device of kind for minutes but those skip names, or with 0 ends the pauses of every
// device of kind. It returns how many devices changed.
func (d *Devices) PauseKind(kind DeviceKind, minutes int, skip map[string]bool) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := d.now()
	pause := &DeviceOverride{Mode: rulefile.ModeBlocked, Until: now.Add(time.Duration(minutes) * time.Minute).UTC()}
	pause.Until = pause.Until.Truncate(time.Second)

	changed := map[*storedDevice]*DeviceOverride{}

	for _, dev := range d.devices {
		_, paused := dev.pausedUntil(now)

		switch {
		case dev.Kind != kind:
		case minutes == 0 && paused:
			changed[dev] = nil
		case minutes > 0 && !skip[dev.ID]:
			changed[dev] = pause
		}
	}

	if len(changed) == 0 {
		return 0, nil
	}

	old := make(map[*storedDevice]*DeviceOverride, len(changed))
	for dev, o := range changed {
		old[dev], dev.Override = dev.Override, o
	}

	if err := d.save(); err != nil {
		for dev, o := range old {
			dev.Override = o
		}

		return 0, err
	}

	return len(changed), nil
}

// pauseKindBody is a POST /api/devices/pause body.
type pauseKindBody struct {
	Kind DeviceKind `json:"kind"`
	// Minutes is the pause's length; 0 ends the pauses of the kind's devices.
	Minutes int `json:"minutes"`
}

// pauseKindAnswer says how many devices changed, and whether Blocky uses the change yet.
type pauseKindAnswer struct {
	Devices int  `json:"devices"`
	Applied bool `json:"applied"`
}

// PauseKind pauses (or with 0 minutes resumes) the devices of kind; the router and spikehog's own machine
// are left out of a pause, so it cannot cut the network off.
func (o *Ops) PauseKind(ctx context.Context, kind DeviceKind, minutes int, actor string) (pauseKindAnswer, error) {
	if kind == "" || !kind.valid() || minutes < 0 || time.Duration(minutes)*time.Minute > maxOverride {
		return pauseKindAnswer{}, ErrBadPause
	}

	roles := o.roles()
	_, owners := o.devices.Snapshot()
	skip := map[string]bool{}

	for addr, id := range owners {
		if roles[addr] != "" {
			skip[id] = true
		}
	}

	n, err := o.devices.PauseKind(kind, minutes, skip)
	if err != nil {
		return pauseKindAnswer{}, err
	}

	changed, err := o.syncProfiles()
	if err != nil {
		return pauseKindAnswer{}, fmt.Errorf("%w: %w", errProfilesNotSaved, err)
	}

	applied := true
	if changed {
		applied = o.waitApplied(ctx)
	}

	o.log.Info("devices paused by kind", "kind", kind, "minutes", minutes, "devices", n, "client", actor)

	return pauseKindAnswer{Devices: n, Applied: applied}, nil
}

// handlePauseKind serves POST /api/devices/pause {kind, minutes}.
func (s *Server) handlePauseKind(w http.ResponseWriter, r *http.Request) {
	var body pauseKindBody
	if !readJSON(w, r, &body) {
		return
	}

	answer, err := s.PauseKind(r.Context(), body.Kind, body.Minutes, clientAddr(r))

	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, answer)
	case errors.Is(err, ErrBadPause):
		writeError(w, http.StatusUnprocessableEntity, "bad_pause", err.Error())
	case errors.Is(err, errProfilesNotSaved):
		s.log.Error("Server.handlePauseKind: writing profiles failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "profiles cannot be saved")
	default:
		s.log.Error("Server.handlePauseKind: saving devices failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "devices cannot be saved")
	}
}
