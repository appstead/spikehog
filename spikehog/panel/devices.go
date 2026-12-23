package panel

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/0xERR0R/blocky/spikehog/dhcpconf"
	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// DeviceKind is the kind of device the user picked; the UI shows an icon for it.
type DeviceKind string

const (
	KindPhone   DeviceKind = "phone"
	KindTablet  DeviceKind = "tablet"
	KindLaptop  DeviceKind = "laptop"
	KindDesktop DeviceKind = "desktop"
	KindTV      DeviceKind = "tv"
	KindConsole DeviceKind = "console"
	KindSpeaker DeviceKind = "speaker"
	KindCamera  DeviceKind = "camera"
	KindIoT     DeviceKind = "iot"
	KindOther   DeviceKind = "other"
)

func (k DeviceKind) valid() bool {
	switch k {
	case "", KindPhone, KindTablet, KindLaptop, KindDesktop, KindTV, KindConsole, KindSpeaker, KindCamera,
		KindIoT, KindOther:
		return true
	default:
		return false
	}
}

// Profile decides what a device gets beyond the network's defaults.
type Profile string

const (
	ProfileStandard Profile = "standard"
	// ProfileKids adds the kids client groups (18+ list) and safe search; see rulefile.ProfileKids.
	ProfileKids Profile = "kids"
	// ProfileIoT lets a device reach the domains on its own list and nothing else (iot.go).
	ProfileIoT Profile = "iot"
)

func (p Profile) valid() bool {
	return p == ProfileStandard || p == ProfileKids || p == ProfileIoT
}

const (
	maxDevices        = 1000
	macLen            = 6  // bytes; neigh keeps only 6-byte (EUI-48) addresses
	maxDeviceNameLen  = 40 // runes
	maxDeviceAddrs    = 16 // IPv6 privacy addresses rotate daily
	devicesFileVer    = 1
	deviceIDBytes     = 6
	onlineWindow      = 10 * time.Minute
	newDeviceWindow   = 24 * time.Hour
	listedDeviceAge   = 30 * 24 * time.Hour
	deviceAddrAge     = 7 * 24 * time.Hour
	lastSeenPersistAt = 5 * time.Minute // lastSeen is saved only when it moved this much, to spare SD cards
)

var (
	ErrDeviceNotFound   = errors.New("no such device")
	ErrBadDeviceName    = fmt.Errorf("a name is up to %d characters, without control characters", maxDeviceNameLen)
	ErrBadDeviceKind    = errors.New("unknown device kind")
	ErrBadDeviceProfile = errors.New("unknown profile")
	// ErrFixedIPNoMAC: a fixed address is given by MAC address, and the device's is unknown.
	ErrFixedIPNoMAC = errors.New("the device has no known MAC address")
	// ErrFixedIPTaken: another device has this fixed address.
	ErrFixedIPTaken = errors.New("another device has this address")
)

// storedDevice is one device the panel has seen: one MAC address when the neighbour table knew it, with
// every address it used lately (IPv4 and IPv6). Without a MAC address it is one IP address.
type storedDevice struct {
	ID        string               `json:"id"`
	MAC       string               `json:"mac,omitempty"`
	Addresses map[string]time.Time `json:"addresses"` // address → last seen there
	Name      string               `json:"name,omitempty"`
	Kind      DeviceKind           `json:"kind,omitempty"`
	Profile   Profile              `json:"profile,omitempty"`
	Schedule  *DeviceSchedule      `json:"schedule,omitempty"`
	Override  *DeviceOverride      `json:"override,omitempty"`
	// Categories are list groups a kids device gets besides its profile's (categories.go).
	Categories []string `json:"categories,omitempty"`
	// IoTAllow is an iot device's list; LearnSince, while its list is learned (iot.go).
	IoTAllow   []string   `json:"iotAllow,omitempty"`
	LearnSince *time.Time `json:"learnSince,omitempty"`
	// Quarantined: first seen while quarantine was on, and not approved yet (quarantine.go).
	Quarantined bool `json:"quarantined,omitempty"`
	// FixedIP is the address spikehog's DHCP server always gives the device (by its MAC address).
	FixedIP   netip.Addr `json:"fixedIp,omitzero"`
	FirstSeen time.Time  `json:"firstSeen"`
	LastSeen  time.Time  `json:"lastSeen"`
}

// IP is the address to show: the IPv4 address seen last, else the address seen last.
func (d *storedDevice) IP() string {
	var best, best4 string

	var at, at4 time.Time

	for addr, seen := range d.Addresses {
		if seen.After(at) || best == "" {
			best, at = addr, seen
		}

		if a, err := netip.ParseAddr(addr); err == nil && a.Is4() && (seen.After(at4) || best4 == "") {
			best4, at4 = addr, seen
		}
	}

	if best4 != "" {
		return best4
	}

	return best
}

func (d *storedDevice) profile() Profile {
	if d.Profile == "" {
		return ProfileStandard
	}

	return d.Profile
}

// customized: the user named the device, typed it, or gave it a profile, a schedule, a pause or more time.
func (d *storedDevice) customized(now time.Time) bool {
	return d.Name != "" || d.Kind != "" || d.profile() != ProfileStandard || d.Schedule != nil ||
		len(d.Categories) > 0 || d.activeOverride(now) != nil
}

// onlyLoopback: the device is the machine spikehog runs on, asking itself (the panel's own check, say).
func (d *storedDevice) onlyLoopback() bool {
	if d.MAC != "" || len(d.Addresses) == 0 {
		return false
	}

	for addr := range d.Addresses {
		if !isLoopback(addr) {
			return false
		}
	}

	return true
}

// isLoopback: an address of the machine spikehog runs on, not of a device in the network.
func isLoopback(addr string) bool {
	ip, err := netip.ParseAddr(addr)

	return err == nil && ip.Unmap().IsLoopback()
}

func (d *storedDevice) clone() storedDevice {
	c := *d
	c.Addresses = maps.Clone(d.Addresses)
	c.Categories = slices.Clone(d.Categories)
	c.IoTAllow = slices.Clone(d.IoTAllow)

	if d.LearnSince != nil {
		t := *d.LearnSince
		c.LearnSince = &t
	}

	if d.Schedule != nil {
		s := DeviceSchedule{Blocked: slices.Clone(d.Schedule.Blocked), Allow: slices.Clone(d.Schedule.Allow)}
		c.Schedule = &s
	}

	if d.Override != nil {
		o := *d.Override
		c.Override = &o
	}

	return c
}

type devicesFile struct {
	Version int                      `json:"version"`
	Devices map[string]*storedDevice `json:"devices"`
	// Quarantine is the mode for new devices: QuarantineOff, QuarantineFilter or QuarantineBlock.
	Quarantine QuarantineMode `json:"quarantine,omitempty"`
}

// Sighting is an address's activity in the query log, with its MAC address when the neighbour table has it.
type Sighting struct {
	IP, MAC     string
	First, Last time.Time
}

// Devices remembers the devices seen on the network and what the user set for them.
type Devices struct {
	path string
	now  func() time.Time
	max  int

	mu         sync.Mutex
	devices    map[string]*storedDevice // by ID
	saved      map[string]time.Time     // LastSeen as last written, by ID
	quarantine QuarantineMode
}

// LoadDevices reads devices.json from dir; a missing file means no devices yet.
func LoadDevices(dir string) (*Devices, error) {
	d := &Devices{
		path: filepath.Join(dir, "devices.json"), now: time.Now, max: maxDevices,
		devices: map[string]*storedDevice{}, saved: map[string]time.Time{},
	}

	raw, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.path, err)
	}

	var f devicesFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", d.path, err)
	}

	for id, dev := range f.Devices {
		dev.ID = id
		if dev.Addresses == nil {
			dev.Addresses = map[string]time.Time{}
		}

		d.devices[id] = dev
		d.saved[id] = dev.LastSeen
	}

	if f.Quarantine.valid() {
		d.quarantine = f.Quarantine
	}

	return d, nil
}

// Observe records sightings and saves the file when something worth keeping changed.
func (d *Devices) Observe(sightings []Sighting) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	dirty := false

	for _, s := range sightings {
		if isLoopback(s.IP) {
			continue
		}

		changed, err := d.observe(s)
		if err != nil {
			return err
		}

		dirty = dirty || changed
	}

	if d.prune() {
		dirty = true
	}

	if !dirty {
		return nil
	}

	return d.save()
}

// observe updates or creates the device for s and reports whether the file must be written.
func (d *Devices) observe(s Sighting) (bool, error) {
	dirty := false
	dev := d.byMAC(s.MAC)
	owner := d.owner(s.IP)

	switch {
	case s.MAC == "":
		dev = owner
	case !wasThereThen(owner, s):
		// no device known only by this address was there lately: a new MAC address here is a new device
	case dev == nil:
		// the MAC address became known for a device so far known by its address
		owner.MAC, dev, dirty = s.MAC, owner, true
	case dev != owner:
		d.merge(dev, owner)

		dirty = true
	}

	if dev == nil {
		id, err := newDeviceID()
		if err != nil {
			return false, err
		}

		dev = &storedDevice{
			ID: id, MAC: s.MAC, Addresses: map[string]time.Time{}, FirstSeen: s.First,
			Quarantined: d.quarantine != QuarantineOff,
		}
		d.devices[id] = dev
		dirty = true
	}

	if seen, ok := dev.Addresses[s.IP]; !ok {
		dev.Addresses[s.IP] = s.Last
		dirty = true
	} else if s.Last.After(seen) {
		dev.Addresses[s.IP] = s.Last
	}

	if s.First.Before(dev.FirstSeen) {
		dev.FirstSeen = s.First
		dirty = true
	}

	if s.Last.After(dev.LastSeen) {
		dev.LastSeen = s.Last
		dirty = dirty || s.Last.Sub(d.saved[dev.ID]) >= lastSeenPersistAt
	}

	return d.trimAddresses(dev) || dirty, nil
}

// wasThereThen reports whether owner is a device known only by s.IP that used it within onlineWindow of
// s.First. One last seen there long ago is another device: DHCP gives its address to whoever comes next.
func wasThereThen(owner *storedDevice, s Sighting) bool {
	return owner != nil && owner.MAC == "" && !owner.Addresses[s.IP].Before(s.First.Add(-onlineWindow))
}

// merge folds a device known by its address only into the same device known by its MAC address.
func (d *Devices) merge(into, from *storedDevice) {
	if into.Name == "" {
		into.Name, into.Kind = from.Name, from.Kind
	}
	if into.Profile == "" {
		into.Profile = from.Profile
	}
	if into.Schedule == nil {
		into.Schedule, into.Override = from.Schedule, from.Override
	}
	if into.Categories == nil {
		into.Categories = from.Categories
	}
	if into.IoTAllow == nil && into.LearnSince == nil {
		into.IoTAllow, into.LearnSince = from.IoTAllow, from.LearnSince
	}
	// one device, approved under either identity
	into.Quarantined = into.Quarantined && from.Quarantined
	if from.FirstSeen.Before(into.FirstSeen) {
		into.FirstSeen = from.FirstSeen
	}
	if from.LastSeen.After(into.LastSeen) {
		into.LastSeen = from.LastSeen
	}

	for addr, seen := range from.Addresses {
		if seen.After(into.Addresses[addr]) {
			into.Addresses[addr] = seen
		}
	}

	delete(d.devices, from.ID)
	delete(d.saved, from.ID)
}

// trimAddresses drops addresses unused for deviceAddrAge and keeps the maxDeviceAddrs seen last.
func (d *Devices) trimAddresses(dev *storedDevice) bool {
	cutoff := dev.LastSeen.Add(-deviceAddrAge)
	changed := false

	for addr, seen := range dev.Addresses {
		if seen.Before(cutoff) && len(dev.Addresses) > 1 {
			delete(dev.Addresses, addr)
			changed = true
		}
	}

	if len(dev.Addresses) <= maxDeviceAddrs {
		return changed
	}

	addrs := slices.SortedFunc(maps.Keys(dev.Addresses), func(a, b string) int {
		return dev.Addresses[b].Compare(dev.Addresses[a])
	})
	for _, addr := range addrs[maxDeviceAddrs:] {
		delete(dev.Addresses, addr)
	}

	return true
}

func (d *Devices) byMAC(mac string) *storedDevice {
	if mac == "" {
		return nil
	}

	for _, dev := range d.devices {
		if dev.MAC == mac {
			return dev
		}
	}

	return nil
}

// owner returns the device seen at addr most recently: a reused address belongs to its newest device.
func (d *Devices) owner(addr string) *storedDevice {
	var (
		best *storedDevice
		at   time.Time
	)

	for _, dev := range d.devices {
		if seen, ok := dev.Addresses[addr]; ok && (best == nil || seen.After(at)) {
			best, at = dev, seen
		}
	}

	return best
}

// prune drops the loopback devices the user left as they were (older versions recorded them), then the
// unnamed standard devices seen longest ago while there are more than d.max.
func (d *Devices) prune() bool {
	pruned := false

	for id, dev := range d.devices {
		if dev.onlyLoopback() && !dev.customized(d.now()) {
			delete(d.devices, id)
			delete(d.saved, id)

			pruned = true
		}
	}

	if len(d.devices) <= d.max {
		return pruned
	}

	var ids []string

	for id, dev := range d.devices {
		if dev.Name == "" && dev.profile() == ProfileStandard && !dev.FixedIP.IsValid() {
			ids = append(ids, id)
		}
	}

	slices.SortFunc(ids, func(a, b string) int { return d.devices[a].LastSeen.Compare(d.devices[b].LastSeen) })

	for _, id := range ids {
		if len(d.devices) <= d.max {
			break
		}

		delete(d.devices, id)
		delete(d.saved, id)
	}

	return true
}

// DeviceSettings are what the user sets for a device.
type DeviceSettings struct {
	Name    string
	Kind    DeviceKind
	Profile Profile
}

// DeviceChange is a change to a device's settings; a nil field keeps what the device has. An empty
// Schedule removes the schedule.
type DeviceChange struct {
	Name       *string
	Kind       *DeviceKind
	Profile    *Profile
	Schedule   *DeviceSchedule
	Override   *OverrideChange
	Categories *[]string
	// IoTAllow replaces an iot device's list and ends its learning; Learn starts (true) or ends it.
	IoTAllow *[]string
	Learn    *bool
	// Approve lets a quarantined device out of quarantine; naming it or giving it a profile does too.
	Approve bool
	// FixedIP sets the device's fixed DHCP address; the zero address removes it.
	FixedIP *netip.Addr
}

// normalized trims the name and fills in the standard profile, or says which setting is invalid.
func (set DeviceSettings) normalized() (DeviceSettings, error) {
	set.Name = strings.TrimSpace(set.Name)
	if set.Profile == "" {
		set.Profile = ProfileStandard
	}

	switch {
	case utf8.RuneCountInString(set.Name) > maxDeviceNameLen || strings.ContainsFunc(set.Name, unicode.IsControl):
		return set, ErrBadDeviceName
	case !set.Kind.valid():
		return set, ErrBadDeviceKind
	case !set.Profile.valid():
		return set, ErrBadDeviceProfile
	}

	return set, nil
}

// Update changes the settings of a device; what change leaves out stays as it is, even if it changed since
// the caller last looked. An empty name removes the name; an empty profile is standard.
func (d *Devices) Update(id string, change DeviceChange) (storedDevice, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	dev, ok := d.devices[id]
	if !ok {
		return storedDevice{}, ErrDeviceNotFound
	}

	set := DeviceSettings{Name: dev.Name, Kind: dev.Kind, Profile: dev.Profile}
	if change.Name != nil {
		set.Name = *change.Name
	}
	if change.Kind != nil {
		set.Kind = *change.Kind
	}
	if change.Profile != nil {
		set.Profile = *change.Profile
	}

	set, err := set.normalized()
	if err != nil {
		return storedDevice{}, err
	}

	schedule, override, err := d.timetableChange(dev, set.Profile, change)
	if err != nil {
		return storedDevice{}, err
	}

	cats, err := categoriesChange(dev, set.Profile, change)
	if err != nil {
		return storedDevice{}, err
	}

	iotAllow, learn, err := iotChange(dev, set.Profile, change, d.now())
	if err != nil {
		return storedDevice{}, err
	}

	fixedIP, err := d.fixedIPChange(dev, change)
	if err != nil {
		return storedDevice{}, err
	}

	old := dev.clone()
	dev.Name, dev.Kind, dev.Profile = set.Name, set.Kind, set.Profile
	dev.Schedule, dev.Override, dev.Categories = schedule, override, cats
	dev.IoTAllow, dev.LearnSince, dev.FixedIP = iotAllow, learn, fixedIP

	if change.approves(set) {
		dev.Quarantined = false
	}

	if err := d.save(); err != nil {
		*dev = old

		return storedDevice{}, err
	}

	return dev.clone(), nil
}

// approves: the change lets a quarantined device out, by approving, naming it or giving it a profile.
func (change DeviceChange) approves(set DeviceSettings) bool {
	return change.Approve || (change.Name != nil && set.Name != "") ||
		(change.Profile != nil && set.Profile != ProfileStandard)
}

// fixedIPChange is the device's fixed address after change: only a device known by its MAC address gets one,
// and no two devices share one. Callers hold d.mu.
func (d *Devices) fixedIPChange(dev *storedDevice, change DeviceChange) (netip.Addr, error) {
	if change.FixedIP == nil {
		return dev.FixedIP, nil
	}

	ip := *change.FixedIP
	if !ip.IsValid() {
		return netip.Addr{}, nil
	}

	if dev.MAC == "" {
		return netip.Addr{}, ErrFixedIPNoMAC
	}

	for _, other := range d.devices {
		if other != dev && other.FixedIP == ip {
			return netip.Addr{}, ErrFixedIPTaken
		}
	}

	return ip, nil
}

// Reservations are the devices' fixed addresses, for the DHCP server, by address.
func (d *Devices) Reservations() []dhcpconf.Reservation {
	d.mu.Lock()
	defer d.mu.Unlock()

	out := []dhcpconf.Reservation{}

	for _, dev := range d.devices {
		if dev.FixedIP.IsValid() && dev.MAC != "" {
			out = append(out, dhcpconf.Reservation{MAC: dhcpconf.NormalMAC(dev.MAC), IP: dev.FixedIP})
		}
	}

	slices.SortFunc(out, func(a, b dhcpconf.Reservation) int { return a.IP.Compare(b.IP) })

	return out
}

// categoriesChange is the device's categories after change; only a kids device gets new ones.
func categoriesChange(dev *storedDevice, profile Profile, change DeviceChange) ([]string, error) {
	if change.Categories == nil {
		return dev.Categories, nil
	}

	cats, err := normalizeCategories(*change.Categories)
	if err != nil {
		return nil, err
	}

	if len(cats) > 0 && profile != ProfileKids {
		return nil, ErrBadCategories
	}

	return cats, nil
}

// timetableChange is the device's schedule and override after change, for a device with profile. An
// override that ended is dropped, and so is more time on a device that is no longer a kids device; any
// device may be paused. Callers hold d.mu.
func (d *Devices) timetableChange(dev *storedDevice, profile Profile, change DeviceChange) (
	*DeviceSchedule, *DeviceOverride, error,
) {
	now := d.now()
	schedule, override := dev.Schedule, dev.activeOverride(now)

	if change.Schedule != nil {
		var err error
		if schedule, err = change.Schedule.normalized(); err != nil {
			return nil, nil, err
		}
	}

	if change.Override != nil {
		var err error
		if override, err = change.Override.override(now); err != nil {
			return nil, nil, err
		}

		if override != nil && override.Mode == rulefile.ProfileKids && profile != ProfileKids {
			return nil, nil, ErrBadOverride
		}
	}

	if override != nil && override.Mode == rulefile.ProfileKids && profile != ProfileKids {
		override = nil
	}

	return schedule, override, nil
}

// BackupDevice is a device in a backup: what the user set for it, and where it was seen.
type BackupDevice struct {
	MAC        string               `json:"mac,omitempty"`
	Addresses  map[string]time.Time `json:"addresses,omitempty"`
	Name       string               `json:"name,omitempty"`
	Kind       DeviceKind           `json:"kind,omitempty"`
	Profile    Profile              `json:"profile,omitempty"`
	Schedule   *DeviceSchedule      `json:"schedule,omitempty"`
	Categories []string             `json:"categories,omitempty"`
	// IoTAllow is an iot device's list; Learning, while it is learned.
	IoTAllow []string `json:"iotAllow,omitempty"`
	Learning bool     `json:"learning,omitempty"`
	// Override is the device's pause or extra time while it lasts, so a standby gives the same.
	Override *DeviceOverride `json:"override,omitempty"`
	// Quarantined: the user has not approved the device yet; a device listed without it is approved.
	Quarantined bool      `json:"quarantined,omitempty"`
	FirstSeen   time.Time `json:"firstSeen,omitzero"`
	LastSeen    time.Time `json:"lastSeen,omitzero"`
}

// ErrBadDeviceAddress is a backup device without a valid MAC address or IP address.
var ErrBadDeviceAddress = fmt.Errorf("a device needs a valid MAC address or 1..%d IP addresses", maxDeviceAddrs)

// Customized returns the devices the user set something for; the rest find themselves again.
func (d *Devices) Customized() []BackupDevice {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.backupDevices(func(dev *storedDevice) bool { return dev.customized(d.now()) })
}

// ForBackup returns the customized devices and, while quarantine is on, every approved one: a standby or a
// new install would quarantine a device it is not told about.
func (d *Devices) ForBackup() []BackupDevice {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.backupDevices(func(dev *storedDevice) bool {
		return dev.customized(d.now()) || (d.quarantine != QuarantineOff && !dev.Quarantined)
	})
}

// backupDevices are the devices pick chooses, in an order that depends on nothing but them. Callers hold d.mu.
func (d *Devices) backupDevices(pick func(*storedDevice) bool) []BackupDevice {
	var out []BackupDevice

	for _, dev := range d.devices {
		if !pick(dev) {
			continue
		}

		out = append(out, BackupDevice{
			MAC: dev.MAC, Addresses: maps.Clone(dev.Addresses), Name: dev.Name, Kind: dev.Kind,
			Profile: dev.profile(), Schedule: dev.Schedule, Categories: dev.Categories,
			IoTAllow: dev.IoTAllow, Learning: dev.learning(), Override: dev.activeOverride(d.now()),
			Quarantined: dev.Quarantined, FirstSeen: dev.FirstSeen, LastSeen: dev.LastSeen,
		})
	}

	slices.SortFunc(out, func(a, b BackupDevice) int { return strings.Compare(a.sortKey(), b.sortKey()) })

	return out
}

func (b BackupDevice) sortKey() string {
	return b.Name + "\x00" + b.MAC + "\x00" + strings.Join(slices.Sorted(maps.Keys(b.Addresses)), " ")
}

type importOptions struct {
	// mirror: devices the import leaves out lose what the user set, as a standby copying its primary must.
	mirror bool
	// quarantine is the mode to set along with the devices; nil keeps the current one.
	quarantine *QuarantineMode
}

// Import applies the settings of backup devices: to the device with the same MAC address (a device known
// by its address only: the same address), else to a new device. Other devices keep theirs, unless
// opts.mirror. Nothing changes when a device is invalid or the file cannot be written. It returns how many
// devices were new.
func (d *Devices) Import(in []BackupDevice, opts importOptions) (int, error) {
	if len(in) > d.max {
		return 0, fmt.Errorf("at most %d devices", d.max)
	}

	devs := make([]storedDevice, 0, len(in))

	for _, b := range in {
		dev, err := b.stored()
		if err != nil {
			return 0, err
		}

		devs = append(devs, dev)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	old, oldSaved, oldMode := d.cloneAll(), maps.Clone(d.saved), d.quarantine

	added := 0
	kept := map[*storedDevice]bool{}

	for i := range devs {
		dev, isNew, err := d.importOne(&devs[i])
		if err != nil {
			d.devices, d.saved = old, oldSaved

			return 0, err
		}

		kept[dev] = true

		if isNew {
			added++
		}
	}

	if opts.quarantine != nil {
		d.setQuarantine(*opts.quarantine)
	}

	if opts.mirror {
		d.resetOthers(kept)
	}

	d.prune()

	if err := d.save(); err != nil {
		d.devices, d.saved, d.quarantine = old, oldSaved, oldMode

		return 0, err
	}

	return added, nil
}

// resetOthers makes the devices not in kept what they are to the primary: without settings and, while
// quarantine is on, not approved. Callers hold d.mu.
func (d *Devices) resetOthers(kept map[*storedDevice]bool) {
	approvedAt := map[string]bool{}

	for dev := range kept {
		for addr := range dev.Addresses {
			approvedAt[addr] = approvedAt[addr] || !dev.Quarantined
		}
	}

	for _, dev := range d.devices {
		if kept[dev] {
			continue
		}

		dev.Name, dev.Kind, dev.Profile, dev.Schedule, dev.Override = "", "", "", nil, nil
		dev.Categories, dev.IoTAllow, dev.LearnSince = nil, nil, nil

		// a device known here by its address only can be one the primary knows by its MAC address
		sameAddress := func(addr string) bool { return approvedAt[addr] }
		dev.Quarantined = d.quarantine != QuarantineOff &&
			(dev.MAC != "" || !slices.ContainsFunc(slices.Collect(maps.Keys(dev.Addresses)), sameAddress))
	}
}

// stored validates b and returns it as a device without an ID.
func (b BackupDevice) stored() (storedDevice, error) {
	set, err := DeviceSettings{Name: b.Name, Kind: b.Kind, Profile: b.Profile}.normalized()
	if err != nil {
		return storedDevice{}, err
	}

	dev := storedDevice{
		Addresses: map[string]time.Time{}, Name: set.Name, Kind: set.Kind, Profile: set.Profile,
		Quarantined: b.Quarantined, FirstSeen: b.FirstSeen.UTC(), LastSeen: b.LastSeen.UTC(),
	}

	if b.Schedule != nil {
		if dev.Schedule, err = b.Schedule.normalized(); err != nil {
			return storedDevice{}, err
		}
	}

	if dev.Categories, err = normalizeCategories(b.Categories); err != nil {
		return storedDevice{}, err
	}

	if err := b.storeProfileParts(&dev); err != nil {
		return storedDevice{}, err
	}

	if dev.FirstSeen.IsZero() {
		dev.FirstSeen = dev.LastSeen
	}

	if b.MAC != "" {
		hw, err := net.ParseMAC(b.MAC)
		if err != nil || len(hw) != macLen {
			return storedDevice{}, ErrBadDeviceAddress
		}

		dev.MAC = hw.String()
	}

	if len(b.Addresses) > maxDeviceAddrs || (dev.MAC == "" && len(b.Addresses) == 0) {
		return storedDevice{}, ErrBadDeviceAddress
	}

	for addr, seen := range b.Addresses {
		a, err := netip.ParseAddr(addr)
		if err != nil {
			return storedDevice{}, ErrBadDeviceAddress
		}

		dev.Addresses[a.Unmap().String()] = seen.UTC()
	}

	return dev, nil
}

// storeProfileParts gives dev what only its profile has (an iot device's list), and its override.
func (b BackupDevice) storeProfileParts(dev *storedDevice) error {
	var err error

	if dev.Override, err = b.storedOverride(dev.Profile); err != nil {
		return err
	}

	switch dev.Profile {
	case ProfileIoT:
		if dev.IoTAllow, err = normalizeIoTAllow(b.IoTAllow); err != nil {
			return err
		}

		// learning starts again here: an iot device without a list would reach nothing
		if b.Learning || len(dev.IoTAllow) == 0 {
			now := time.Now().UTC()
			dev.LearnSince = &now
		}
	case ProfileKids, ProfileStandard: // nothing beyond what every device has
	}

	return err
}

// storedOverride is the backup's override while it lasts; more time only for a kids device.
func (b BackupDevice) storedOverride(profile Profile) (*DeviceOverride, error) {
	if b.Override == nil || (b.Override.Mode == rulefile.ProfileKids && profile != ProfileKids) {
		return nil, nil //nolint:nilnil // no override is a valid device
	}

	lasts, err := b.Override.lasts(time.Now())
	if err != nil || !lasts {
		return nil, err
	}

	return &DeviceOverride{Mode: b.Override.Mode, Until: b.Override.Until.UTC()}, nil
}

// importOne gives dev's settings to the device it is, or adds it and reports so; it returns the device
// that has them. Callers hold d.mu.
func (d *Devices) importOne(dev *storedDevice) (*storedDevice, bool, error) {
	same := d.byMAC(dev.MAC)

	if dev.MAC == "" {
		for _, addr := range slices.Sorted(maps.Keys(dev.Addresses)) {
			if o := d.owner(addr); o != nil && o.MAC == "" {
				same = o

				break
			}
		}
	}

	if same != nil {
		same.Name, same.Kind, same.Profile, same.Schedule = dev.Name, dev.Kind, dev.Profile, dev.Schedule
		same.Categories, same.Quarantined = dev.Categories, dev.Quarantined
		same.IoTAllow, same.LearnSince, same.Override = dev.IoTAllow, dev.LearnSince, dev.Override

		return same, false, nil
	}

	id, err := newDeviceID()
	if err != nil {
		return nil, false, err
	}

	dev.ID = id
	d.devices[id] = dev
	d.saved[id] = dev.LastSeen

	return dev, true, nil
}

// cloneAll copies every device, for a rollback. Callers hold d.mu.
func (d *Devices) cloneAll() map[string]*storedDevice {
	out := make(map[string]*storedDevice, len(d.devices))
	for id, dev := range d.devices {
		c := dev.clone()
		out[id] = &c
	}

	return out
}

// Get returns a copy of the device with id.
func (d *Devices) Get(id string) (storedDevice, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	dev, ok := d.devices[id]
	if !ok {
		return storedDevice{}, false
	}

	return dev.clone(), true
}

// NamesByIP maps IP addresses to device names, for the journal. An address belongs to the device seen
// at it most recently, so a reused address does not carry the old device's name.
func (d *Devices) NamesByIP() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()

	out := map[string]string{}

	for addr, dev := range d.owners() {
		if dev.Name != "" {
			out[addr] = dev.Name
		}
	}

	return out
}

// IDsByIP maps IP addresses to the ids of the devices seen at them most recently.
func (d *Devices) IDsByIP() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()

	out := map[string]string{}
	for addr, dev := range d.owners() {
		out[addr] = dev.ID
	}

	return out
}

// AddressesOf are the addresses IDsByIP gives the device with id; none for an unknown one.
func (d *Devices) AddressesOf(id string) []string {
	out := []string{}

	for addr, owner := range d.IDsByIP() {
		if owner == id {
			out = append(out, addr)
		}
	}

	slices.Sort(out)

	return out
}

// owners maps every known address to the device seen at it most recently. Callers hold d.mu.
func (d *Devices) owners() map[string]*storedDevice {
	out := map[string]*storedDevice{}

	for _, dev := range d.devices {
		for addr, seen := range dev.Addresses {
			if cur, ok := out[addr]; !ok || seen.After(cur.Addresses[addr]) {
				out[addr] = dev
			}
		}
	}

	return out
}

// Profiles lists the clients rulesresolver gives a non-standard profile (kids, iot once learned): a device
// by its MAC address and by the addresses it owns. The DNS server often lacks a client's MAC address (its
// own host, or a neighbour entry that expired), and a kids device must not go unfiltered then. A kids
// device's schedule, override and categories are under its id, as an iot device's list is; a paused device
// of any profile is paused by its MAC address and addresses.
func (d *Devices) Profiles() rulefile.ProfilesDoc {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := d.now()
	doc := rulefile.ProfilesDoc{Schedules: map[string]rulefile.Schedule{}, Categories: map[string][]string{}}

	doc.IoT = map[string][]string{}

	// entry is dev's line for client, and the lines under its id; ok is false for a device without one
	entry := func(dev *storedDevice, client string) (rulefile.ProfileEntry, bool) {
		switch {
		case dev.profile() == ProfileKids:
			if s, ok := dev.timetable(now); ok {
				doc.Schedules[dev.ID] = s
			}

			if len(dev.Categories) > 0 {
				doc.Categories[dev.ID] = dev.Categories
			}

			return rulefile.ProfileEntry{Profile: rulefile.ProfileKids, Client: client, ID: dev.ID}, true
		case dev.profile() == ProfileIoT && !dev.learning():
			doc.IoT[dev.ID] = dev.IoTAllow

			return rulefile.ProfileEntry{Profile: rulefile.ProfileIoT, Client: client, ID: dev.ID}, true
		default:
			return rulefile.ProfileEntry{}, false
		}
	}

	doc.Paused = map[string]time.Time{}

	for addr, dev := range d.owners() {
		if e, ok := entry(dev, addr); ok {
			doc.Entries = append(doc.Entries, e)
		}

		if until, ok := dev.pausedUntil(now); ok {
			doc.Paused[addr] = until
		}
	}

	for _, dev := range d.devices {
		if e, ok := entry(dev, dev.MAC); ok && dev.MAC != "" {
			doc.Entries = append(doc.Entries, e)
		}

		if until, ok := dev.pausedUntil(now); ok && dev.MAC != "" {
			doc.Paused[dev.MAC] = until
		}
	}

	slices.SortFunc(doc.Entries, func(a, b rulefile.ProfileEntry) int { return strings.Compare(a.Client, b.Client) })

	if d.quarantine != QuarantineOff {
		doc.Quarantine, doc.Known = string(d.quarantine), d.known()
	}

	return doc
}

// UsedCategories are the categories of the kids devices, sorted.
func (d *Devices) UsedCategories() []string {
	d.mu.Lock()
	defer d.mu.Unlock()

	used := []string{}

	for _, dev := range d.devices {
		if dev.profile() != ProfileKids {
			continue
		}

		for _, c := range dev.Categories {
			if !slices.Contains(used, c) {
				used = append(used, c)
			}
		}
	}

	slices.Sort(used)

	return used
}

// Snapshot returns the devices seen within listedDeviceAge, named, or with a profile, and which device
// owns each address.
func (d *Devices) Snapshot() ([]storedDevice, map[string]string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	cutoff := d.now().Add(-listedDeviceAge)
	out := make([]storedDevice, 0, len(d.devices))

	for _, dev := range d.devices {
		if dev.Name != "" || dev.profile() != ProfileStandard || dev.Quarantined || dev.FixedIP.IsValid() ||
			dev.LastSeen.After(cutoff) {
			out = append(out, dev.clone())
		}
	}

	owners := map[string]string{}
	for addr, dev := range d.owners() {
		owners[addr] = dev.ID
	}

	return out, owners
}

// save writes devices.json. Callers hold d.mu.
func (d *Devices) save() error {
	raw, err := json.MarshalIndent(
		devicesFile{Version: devicesFileVer, Devices: d.devices, Quarantine: d.quarantine}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode devices: %w", err)
	}

	if err := writeFileAtomic(d.path, raw, secretFileMode); err != nil {
		return err
	}

	for id, dev := range d.devices {
		d.saved[id] = dev.LastSeen
	}

	return nil
}

func newDeviceID() (string, error) {
	buf := make([]byte, deviceIDBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("device id: %w", err)
	}

	return hex.EncodeToString(buf), nil
}
