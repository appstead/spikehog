package panel

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/spikehog/neigh"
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
	Name       string     `json:"name,omitempty"`
	Kind       DeviceKind `json:"kind,omitempty"`
	Profile    Profile    `json:"profile"`
	Hostname   string     `json:"hostname,omitempty"`
	QueriesDay int        `json:"queriesDay"`
	BlockedDay int        `json:"blockedDay"`
	FirstSeen  time.Time  `json:"firstSeen"`
	LastSeen   time.Time  `json:"lastSeen"`
	// Online means a query in the last 10 minutes.
	Online bool `json:"online"`
	// New means first seen in the last 24 hours and not named yet.
	New bool `json:"new"`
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
}

// deviceUpdate answers a change: what the user set, and whether Blocky uses a profile change yet.
type deviceUpdate struct {
	ID      string     `json:"id"`
	Name    string     `json:"name,omitempty"`
	Kind    DeviceKind `json:"kind,omitempty"`
	Profile Profile    `json:"profile"`
	Applied bool       `json:"applied"`
}

type deviceBody struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Kind    DeviceKind `json:"kind"`
	Profile Profile    `json:"profile"`
}

// handleDevices serves GET /api/devices: every device seen in the last 30 days, named or with a profile,
// busiest first.
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	now := time.Now()

	activity, err := s.activity.get(r.Context(), s.queries, now)
	if err != nil {
		s.log.Error("Server.handleDevices: reading the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be read")

		return
	}

	macs, err := s.neighbours()
	if err != nil {
		s.log.Warn("Server.handleDevices: no MAC addresses", "error", err)
	}

	sightings := make([]Sighting, 0, len(activity))
	for _, a := range activity {
		sightings = append(sightings, Sighting{IP: a.IP, MAC: macs[a.IP], First: a.First, Last: a.LastSeen})
	}

	if err := s.devices.Observe(sightings); err != nil {
		s.log.Error("Server.handleDevices: saving devices failed", "error", err)
	}

	// a device without a MAC address keeps its profile by address, so new addresses must reach Blocky
	if _, err := s.rules.SetProfiles(s.devices.ProfileEntries()); err != nil {
		s.log.Error("Server.handleDevices: writing profiles failed", "error", err)
	}

	kidsGroups, err := KidsGroups(s.rules.paths.BlockyConfig)
	if err != nil {
		s.log.Warn("Server.handleDevices: cannot read Blocky's client groups", "error", err)
	}

	stored, owners := s.devices.Snapshot()
	list := buildDeviceList(stored, owners, activity, now)
	list.KidsGroups = append([]string{}, kidsGroups...)

	writeJSON(w, http.StatusOK, list)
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
			Online: now.Sub(d.LastSeen) <= onlineWindow,
			New:    d.Name == "" && now.Sub(d.FirstSeen) <= newDeviceWindow,
		}

		for addr := range d.Addresses {
			if owners[addr] == d.ID {
				dev.Addresses = append(dev.Addresses, addr)
			}
		}

		slices.Sort(dev.Addresses)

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

// handleUpdateDevice serves PUT /api/devices {id, name, kind, profile}: what the user sets for a device.
func (s *Server) handleUpdateDevice(w http.ResponseWriter, r *http.Request) {
	var body deviceBody
	if !readJSON(w, r, &body) {
		return
	}

	dev, err := s.devices.Update(body.ID, DeviceSettings{Name: body.Name, Kind: body.Kind, Profile: body.Profile})

	switch {
	case errors.Is(err, ErrBadDeviceName):
		writeError(w, http.StatusUnprocessableEntity, "bad_name", err.Error())
	case errors.Is(err, ErrBadDeviceKind):
		writeError(w, http.StatusUnprocessableEntity, "bad_kind", err.Error())
	case errors.Is(err, ErrBadDeviceProfile):
		writeError(w, http.StatusUnprocessableEntity, "bad_profile", err.Error())
	case errors.Is(err, ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
	case err != nil:
		s.log.Error("Server.handleUpdateDevice: saving devices failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "devices cannot be saved")
	default:
		s.respondDeviceUpdate(w, r, dev)
	}
}

func (s *Server) respondDeviceUpdate(w http.ResponseWriter, r *http.Request, dev storedDevice) {
	changed, err := s.rules.SetProfiles(s.devices.ProfileEntries())
	if err != nil {
		s.log.Error("Server.handleUpdateDevice: writing profiles failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "profiles cannot be saved")

		return
	}

	applied := true
	if changed {
		applied = s.waitApplied(r.Context())
	}

	s.log.Info("device updated", "device", dev.ID, "profile", dev.profile(), "client", clientAddr(r))
	writeJSON(w, http.StatusOK, deviceUpdate{
		ID: dev.ID, Name: dev.Name, Kind: dev.Kind, Profile: dev.profile(), Applied: applied,
	})
}

// systemNeighbours reads the host's neighbour table (host networking): MAC addresses by IP address.
func systemNeighbours() (map[string]string, error) {
	return neigh.Read()
}
