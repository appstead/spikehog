package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/spikehog/neigh"
	"github.com/0xERR0R/blocky/spikehog/oui"
)

// activityTTL is how long the 24-hour activity is reused: summing a busy day takes ~0.3 s on a laptop
// and a few times that on a Raspberry Pi, while "online" is only exact to 10 minutes anyway.
const activityTTL = 30 * time.Second

// activityCache keeps the last 24-hour activity per address.
type activityCache struct {
	ttl time.Duration

	mu   sync.Mutex
	at   time.Time
	data []DeviceActivity
}

func (c *activityCache) get(ctx context.Context, q *QueryLog, now time.Time) ([]DeviceActivity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.at.IsZero() && now.Sub(c.at) < c.ttl {
		return c.data, nil
	}

	data, err := q.Activity(ctx, now.Add(-day))
	if err != nil {
		return nil, err
	}

	c.at, c.data = now, data

	return data, nil
}

// reset drops the cached activity, so the next get reads the log again.
func (c *activityCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.at, c.data = time.Time{}, nil
}

// Device is one device on the network as the panel shows it. Counts cover the last 24 hours, summed over
// every address the device used.
type Device struct {
	ID string `json:"id"`
	// IP is the address to show (IPv4 when the device has one); Addresses are all it used lately.
	IP        string   `json:"ip"`
	Addresses []string `json:"addresses"`
	MAC       string   `json:"mac,omitempty"`
	// Name, Kind and Profile are what the user set; Hostname is what the router told Blocky.
	Name     string     `json:"name,omitempty"`
	Kind     DeviceKind `json:"kind,omitempty"`
	Profile  Profile    `json:"profile"`
	Hostname string     `json:"hostname,omitempty"`
	// Vendor is the brand its MAC address belongs to; PrivateMAC, an address the device made up, which names
	// no brand (spikehog/oui).
	Vendor     string    `json:"vendor,omitempty"`
	PrivateMAC bool      `json:"privateMac,omitempty"`
	QueriesDay int       `json:"queriesDay"`
	BlockedDay int       `json:"blockedDay"`
	FirstSeen  time.Time `json:"firstSeen"`
	LastSeen   time.Time `json:"lastSeen"`
	// Online means a query in the last 10 minutes.
	Online bool `json:"online"`
	// New means first seen in the last 24 hours and not named yet.
	New bool `json:"new"`
	// Schedule and Override are a kids device's timetable; Override only while it lasts.
	Schedule *DeviceSchedule `json:"schedule,omitempty"`
	Override *DeviceOverride `json:"override,omitempty"`
	// Mode is what a kids device gets now (kids or blocked), until ModeUntil when its timetable says when.
	Mode      string     `json:"mode,omitempty"`
	ModeUntil *time.Time `json:"modeUntil,omitempty"`
	// Categories are a kids device's extra list groups (categories.go).
	Categories []string `json:"categories,omitempty"`
	// Quarantined: the device waits for the user's approval (quarantine.go).
	Quarantined bool `json:"quarantined"`
	// IoTAllow is an iot device's list; LearnSince, while the list is learned (iot.go).
	IoTAllow   []string   `json:"iotAllow,omitempty"`
	LearnSince *time.Time `json:"learnSince,omitempty"`
}

// DeviceCounts feed the UI's filter tabs.
type DeviceCounts struct {
	All    int `json:"all"`
	Online int `json:"online"`
	New    int `json:"new"`
}

type deviceList struct {
	Devices []Device     `json:"devices"`
	Counts  DeviceCounts `json:"counts"`
	// KidsGroups are the list groups the kids profile adds; empty means it gives safe search only.
	KidsGroups []string `json:"kidsGroups"`
	// Clock is the host's: the one schedules run on.
	Clock HostClock `json:"clock"`
	// Quarantine is what new devices get: "" (the network's defaults), filter or block.
	Quarantine QuarantineMode `json:"quarantine"`
}

// deviceUpdate answers a change: what the user set, and whether Blocky uses a profile change yet.
type deviceUpdate struct {
	ID      string     `json:"id"`
	Name    string     `json:"name,omitempty"`
	Kind    DeviceKind `json:"kind,omitempty"`
	Profile Profile    `json:"profile"`
	Applied bool       `json:"applied"`
	// Restarting: the change gave Blocky another list group, so the DNS server restarts with it.
	Restarting bool `json:"restarting"`
}

// deviceBody is a PUT /api/devices body; a missing field keeps its value.
type deviceBody struct {
	ID         string          `json:"id"`
	Name       *string         `json:"name"`
	Kind       *DeviceKind     `json:"kind"`
	Profile    *Profile        `json:"profile"`
	Schedule   *DeviceSchedule `json:"schedule"`
	Override   *OverrideChange `json:"override"`
	Categories *[]string       `json:"categories"`
	Approve    bool            `json:"approve"`
	IoTAllow   *[]string       `json:"iotAllow"`
	Learn      *bool           `json:"learn"`
}

// handleDevices serves GET /api/devices: every device seen in the last 30 days, named or with a profile,
// busiest first.
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.Devices(r.Context())
	if err != nil {
		s.log.Error("Server.handleDevices: reading the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be read")

		return
	}

	writeJSON(w, http.StatusOK, list)
}

// Devices lists the devices with their last 24 hours. It only reads: RunBackground records the devices.
// The only error is an unreadable query log.
func (o *Ops) Devices(ctx context.Context) (deviceList, error) {
	now := time.Now()

	activity, err := o.activity.get(ctx, o.queries, now)
	if err != nil {
		return deviceList{}, err
	}

	kidsGroups, err := KidsGroups(o.rules.paths.BlockyConfig)
	if err != nil {
		o.log.Warn("Ops.Devices: cannot read Blocky's client groups", "error", err)
	}

	stored, owners := o.devices.Snapshot()
	list := buildDeviceList(stored, owners, activity, now)

	for i := range list.Devices {
		d := &list.Devices[i]
		d.Vendor, d.PrivateMAC = o.vendors.Vendor(d.MAC), oui.Private(d.MAC)
	}

	list.KidsGroups = append([]string{}, kidsGroups...)
	list.Clock = hostClock(now)
	list.Quarantine = o.devices.Quarantine()

	return list, nil
}

// deviceSums are a device's 24-hour counts over all its addresses.
type deviceSums struct {
	queries, blocked int
	hostname         string
	hostAt           time.Time
}

// sumActivity adds up each device's activity; an address counts for the device that owns it.
func sumActivity(owners map[string]string, activity []DeviceActivity) map[string]*deviceSums {
	byID := map[string]*deviceSums{}

	for _, a := range activity {
		id := owners[a.IP]
		if id == "" {
			continue
		}

		sum := byID[id]
		if sum == nil {
			sum = &deviceSums{}
			byID[id] = sum
		}

		sum.queries += a.Queries
		sum.blocked += a.Blocked

		if a.Hostname != "" && a.LastSeen.After(sum.hostAt) {
			sum.hostname, sum.hostAt = a.Hostname, a.LastSeen
		}
	}

	return byID
}

func buildDeviceList(stored []storedDevice, owners map[string]string, activity []DeviceActivity,
	now time.Time,
) deviceList {
	byID := sumActivity(owners, activity)
	list := deviceList{Devices: make([]Device, 0, len(stored))}

	for _, d := range stored {
		dev := Device{
			ID: d.ID, IP: d.IP(), MAC: d.MAC, Name: d.Name, Kind: d.Kind, Profile: d.profile(),
			FirstSeen: d.FirstSeen, LastSeen: d.LastSeen,
			Online:      now.Sub(d.LastSeen) <= onlineWindow,
			New:         d.Name == "" && (d.Quarantined || now.Sub(d.FirstSeen) <= newDeviceWindow),
			Quarantined: d.Quarantined,
		}

		for addr := range d.Addresses {
			if owners[addr] == d.ID {
				dev.Addresses = append(dev.Addresses, addr)
			}
		}

		slices.Sort(dev.Addresses)
		dev.Schedule, dev.Override, dev.Categories = d.Schedule, d.activeOverride(now), d.Categories
		dev.IoTAllow, dev.LearnSince = d.IoTAllow, d.LearnSince

		if s, ok := d.timetable(now); ok {
			dev.Mode = s.ModeAt(now)
			if until, ok := s.NextChange(now); ok {
				dev.ModeUntil = &until
			}
		}

		if sum := byID[d.ID]; sum != nil {
			dev.QueriesDay, dev.BlockedDay, dev.Hostname = sum.queries, sum.blocked, sum.hostname
		}

		list.Devices = append(list.Devices, dev)
		list.Counts.All++

		if dev.Online {
			list.Counts.Online++
		}
		if dev.New {
			list.Counts.New++
		}
	}

	slices.SortFunc(list.Devices, func(a, b Device) int {
		if a.QueriesDay != b.QueriesDay {
			return b.QueriesDay - a.QueriesDay
		}

		return b.LastSeen.Compare(a.LastSeen)
	})

	return list
}

// handleUpdateDevice serves PUT /api/devices {id, name?, kind?, profile?, schedule?, override?}: what the
// user sets for a device.
// Only the fields sent change, so a stale screen cannot undo a change made elsewhere.
func (s *Server) handleUpdateDevice(w http.ResponseWriter, r *http.Request) {
	var body deviceBody
	if !readJSON(w, r, &body) {
		return
	}

	update, err := s.UpdateDevice(r.Context(), body.ID,
		DeviceChange{
			Name: body.Name, Kind: body.Kind, Profile: body.Profile, Schedule: body.Schedule, Override: body.Override,
			Categories: body.Categories, Approve: body.Approve, IoTAllow: body.IoTAllow, Learn: body.Learn,
		}, clientAddr(r))

	switch {
	case errors.Is(err, ErrBadDeviceName):
		writeError(w, http.StatusUnprocessableEntity, "bad_name", err.Error())
	case errors.Is(err, ErrBadDeviceKind):
		writeError(w, http.StatusUnprocessableEntity, "bad_kind", err.Error())
	case errors.Is(err, ErrBadDeviceProfile):
		writeError(w, http.StatusUnprocessableEntity, "bad_profile", err.Error())
	case errors.Is(err, ErrBadSchedule):
		writeError(w, http.StatusUnprocessableEntity, "bad_schedule", err.Error())
	case errors.Is(err, ErrBadOverride):
		writeError(w, http.StatusUnprocessableEntity, "bad_override", err.Error())
	case errors.Is(err, ErrBadCategories):
		writeError(w, http.StatusUnprocessableEntity, "bad_categories", err.Error())
	case errors.Is(err, ErrBadIoTAllow):
		writeError(w, http.StatusUnprocessableEntity, "bad_iot_allow", err.Error())
	case errors.Is(err, ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
	case errors.Is(err, errProfilesNotSaved):
		s.log.Error("Server.handleUpdateDevice: writing profiles failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "profiles cannot be saved")
	case err != nil:
		s.log.Error("Server.handleUpdateDevice: saving devices failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "devices cannot be saved")
	default:
		writeJSON(w, http.StatusOK, update)
	}
}

// errProfilesNotSaved: the device was saved, but Blocky's profile file was not written.
var errProfilesNotSaved = errors.New("profiles cannot be saved")

// UpdateDevice changes a device's name, kind or profile, and waits a moment for Blocky to use a new profile.
func (o *Ops) UpdateDevice(ctx context.Context, id string, change DeviceChange, actor string) (deviceUpdate, error) {
	dev, err := o.devices.Update(id, change)
	if err != nil {
		return deviceUpdate{}, err
	}

	changed, err := o.syncProfiles()
	if err != nil {
		return deviceUpdate{}, fmt.Errorf("%w: %w", errProfilesNotSaved, err)
	}

	applied := true
	if changed {
		applied = o.waitApplied(ctx)
	}

	// after the profiles apply: the restart would otherwise hold them up
	restarting, err := o.syncCategories()
	if err != nil {
		return deviceUpdate{}, fmt.Errorf("%w: %w", errProfilesNotSaved, err)
	}

	o.log.Info("device updated", "device", dev.ID, "profile", dev.profile(), "client", actor)

	return deviceUpdate{
		ID: dev.ID, Name: dev.Name, Kind: dev.Kind, Profile: dev.profile(), Applied: applied, Restarting: restarting,
	}, nil
}

// systemNeighbours reads the host's neighbour table (host networking): MAC addresses by IP address.
func systemNeighbours() (map[string]string, error) {
	return neigh.Read()
}
