package panel

import (
	"context"
	"sync"
	"time"
)

// deviceSyncEvery is how often RunBackground reads the query log for devices. A device without a MAC
// address keeps its profile by address, so a new address of a kids device is unfiltered for up to this long.
const deviceSyncEvery = time.Minute

// RunBackground keeps the devices and Blocky's profile file in step with the query log: once at the start,
// then every deviceSyncEvery, until ctx ends; and it watches the DNS server (watchDNS). Errors are logged;
// the next round tries again.
func (o *Ops) RunBackground(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()

	wg.Go(func() { o.watchDNS(ctx) })
	wg.Go(func() { o.watchDHCP(ctx) })
	wg.Go(func() { o.watchAnomalies(ctx) })
	wg.Go(func() { o.watchReport(ctx) })
	wg.Go(func() { o.watchUpdates(ctx) })
	wg.Go(func() { o.watchStandby(ctx) })
	wg.Go(func() { o.watchTelegram(ctx) })
	wg.Go(func() { o.watchKidsTime(ctx) })
	wg.Go(func() { o.watchBackups(ctx) })
	wg.Go(func() { o.watchSlowDNS(ctx) })

	ticker := time.NewTicker(deviceSyncEvery)
	defer ticker.Stop()

	for {
		o.syncDevices(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// syncDevices records the devices of the last 24 hours with their MAC addresses, then writes the profiles
// and tells the user what is new.
func (o *Ops) syncDevices(ctx context.Context) {
	activity, err := o.activity.get(ctx, o.queries, time.Now())
	if err != nil {
		if ctx.Err() == nil { // not the panel shutting down
			o.log.Error("Ops.syncDevices: reading the query log failed", "error", err)
		}

		return
	}

	macs, err := o.neighbours()
	if err != nil {
		o.log.Warn("Ops.syncDevices: no MAC addresses", "error", err)
	}

	sightings := make([]Sighting, 0, len(activity))
	hostnames := make(map[string]string, len(activity))

	for _, a := range activity {
		sightings = append(sightings, Sighting{IP: a.IP, MAC: macs[a.IP], First: a.First, Last: a.LastSeen})
		hostnames[a.IP] = a.Hostname
	}

	before := o.deviceIDs()

	if err := o.devices.Observe(sightings); err != nil {
		o.log.Error("Ops.syncDevices: saving devices failed", "error", err)
	}

	if _, err := o.syncProfiles(); err != nil {
		o.log.Error("Ops.syncDevices: writing profiles failed", "error", err)
	}

	if _, err := o.syncCategories(); err != nil {
		o.log.Error("Ops.syncDevices: giving the DNS server the categories failed", "error", err)
	}

	// last: a channel that hangs must not hold back the profile of a device at a new address
	o.notifyNewDevices(ctx, before, hostnames)
	o.notifyThreats(ctx)
}

// syncProfiles writes Blocky's profile file from the devices and reports whether it changed. The snapshot
// and the write happen under one lock, so a snapshot taken before another caller's change is never
// written after that caller's.
func (o *Ops) syncProfiles() (bool, error) {
	o.profilesMu.Lock()
	defer o.profilesMu.Unlock()

	return o.rules.SetProfiles(o.devices.Profiles())
}
