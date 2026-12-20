package panel

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/net/publicsuffix"
)

const (
	// maxIoTAllow bounds an iot device's list; a TV needs a few dozen names.
	maxIoTAllow = 300
	// learnFor is how long learning should run to see a device's weekly routines (updates, reports).
	learnFor = 7 * day
	// learnedLimit bounds the names one learning reads from the query log.
	learnedLimit = 1000
	// wildcardAfter: a site with more names than this is proposed as "*.site", since CDNs make up new ones.
	wildcardAfter = 3
)

var ErrBadIoTAllow = fmt.Errorf("an iot list is up to %d domains, for a device with the iot profile", maxIoTAllow)

// normalizeIoTAllow checks and sorts an iot list; duplicates go.
func normalizeIoTAllow(in []string) ([]string, error) {
	if len(in) > maxIoTAllow {
		return nil, ErrBadIoTAllow
	}

	out := make([]string, 0, len(in))

	for _, s := range in {
		d, err := NormalizeDomain(s)
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrBadIoTAllow, s, err)
		}

		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}

	slices.Sort(out)

	return out, nil
}

// iotChange is a device's iot list and learning start after change, for a device with profile. Choosing
// the iot profile without a list starts learning; leaving the profile keeps the list for a return.
func iotChange(dev *storedDevice, profile Profile, change DeviceChange, now time.Time) ([]string, *time.Time, error) {
	allow, learn := dev.IoTAllow, dev.LearnSince

	if profile != ProfileIoT {
		if change.IoTAllow != nil || change.Learn != nil {
			return nil, nil, ErrBadIoTAllow
		}

		return allow, nil, nil
	}

	if change.IoTAllow != nil {
		var err error
		if allow, err = normalizeIoTAllow(*change.IoTAllow); err != nil {
			return nil, nil, err
		}

		learn = nil
	}

	switch {
	case change.Learn != nil && *change.Learn:
		learn = &now
	case change.Learn != nil:
		learn = nil
	case dev.profile() != ProfileIoT && change.IoTAllow == nil && len(allow) == 0:
		learn = &now
	}

	return allow, learn, nil
}

// learning: the device has the iot profile and resolves like a standard one while its list is learned.
func (d *storedDevice) learning() bool {
	return d.profile() == ProfileIoT && d.LearnSince != nil
}

// proposeIoTAllow turns the names a device asked for into a list: a site's names one by one, or "*.site"
// when it has more than wildcardAfter of them. Names that are no rule domain (local names, PTR lookups)
// are left out; the list keeps what keep holds.
func proposeIoTAllow(asked []DomainCount, keep []string) []string {
	bySite := map[string][]string{}

	for _, a := range asked {
		name, err := NormalizeDomain(a.Domain)
		if err != nil || strings.HasSuffix(name, ".arpa") || strings.HasSuffix(name, ".local") {
			continue
		}

		site, err := publicsuffix.EffectiveTLDPlusOne(name)
		if err != nil {
			continue
		}

		bySite[site] = append(bySite[site], name)
	}

	out := append([]string{}, keep...)

	add := func(d string) {
		if !slices.Contains(out, d) && len(out) < maxIoTAllow {
			out = append(out, d)
		}
	}

	for _, site := range slices.Sorted(maps.Keys(bySite)) {
		names := bySite[site]
		if len(names) > wildcardAfter {
			add(wildcardPrefix + site)

			continue
		}

		for _, n := range names {
			add(n)
		}
	}

	slices.Sort(out)

	return out
}

// learned is GET /api/iot/learned: what an iot device asked for while learning, and the list it suggests.
type learned struct {
	Since    time.Time     `json:"since"`
	Until    time.Time     `json:"until"`
	Domains  []DomainCount `json:"domains"`
	Proposal []string      `json:"proposal"`
}

// iotRoutes are /api/iot, inside the session group.
func (s *Server) iotRoutes(r chi.Router) {
	r.Get("/learned", s.handleLearned)
	r.Post("/allow", s.handleIoTAllow)
}

// handleLearned serves GET /api/iot/learned?id=: an iot device's names since learning started (the last
// learnFor when it is not learning), and the list they suggest on top of its current one.
func (s *Server) handleLearned(w http.ResponseWriter, r *http.Request) {
	out, err := s.Learned(r.Context(), r.URL.Query().Get("id"))

	switch {
	case errors.Is(err, ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
	case errors.Is(err, ErrBadDeviceProfile):
		writeError(w, http.StatusUnprocessableEntity, "bad_profile", "the device has no iot profile")
	case err != nil:
		s.log.Error("Server.handleLearned: reading the query log failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "querylog_unavailable", "the query log cannot be read")
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// Learned reads what an iot device asked for while learning.
func (o *Ops) Learned(ctx context.Context, id string) (learned, error) {
	dev, ok := o.devices.Get(id)
	if !ok {
		return learned{}, ErrDeviceNotFound
	}

	if dev.profile() != ProfileIoT {
		return learned{}, ErrBadDeviceProfile
	}

	since := time.Now().Add(-learnFor)
	if dev.LearnSince != nil {
		since = *dev.LearnSince
	}

	asked, err := o.queries.Domains(ctx, slices.Sorted(maps.Keys(dev.Addresses)), since, learnedLimit)
	if err != nil {
		return learned{}, err
	}

	return learned{
		Since: since, Until: since.Add(learnFor), Domains: append([]DomainCount{}, asked...),
		Proposal: proposeIoTAllow(asked, dev.IoTAllow),
	}, nil
}

type iotAllowBody struct {
	Client string `json:"client"`
	Domain string `json:"domain"`
}

// iotAllowed answers POST /api/iot/allow.
type iotAllowed struct {
	ID      string `json:"id"`
	Domain  string `json:"domain"`
	Applied bool   `json:"applied"`
}

// handleIoTAllow serves POST /api/iot/allow {client, domain}: adds a domain to the list of the iot device
// seen at that address, as the journal offers for a name the list blocked.
func (s *Server) handleIoTAllow(w http.ResponseWriter, r *http.Request) {
	var body iotAllowBody
	if !readJSON(w, r, &body) {
		return
	}

	out, err := s.AllowForIoT(r.Context(), body.Client, body.Domain, clientAddr(r))

	switch {
	case errors.Is(err, ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
	case errors.Is(err, ErrBadDeviceProfile):
		writeError(w, http.StatusUnprocessableEntity, "bad_profile", "the device has no iot profile")
	case errors.Is(err, ErrTooBroad):
		writeError(w, http.StatusUnprocessableEntity, "too_broad", err.Error())
	case errors.Is(err, ErrBadDomain):
		writeError(w, http.StatusUnprocessableEntity, "bad_domain", err.Error())
	case errors.Is(err, ErrBadIoTAllow):
		writeError(w, http.StatusUnprocessableEntity, "bad_iot_allow", err.Error())
	case err != nil:
		s.log.Error("Server.handleIoTAllow: saving failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "devices cannot be saved")
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// AllowForIoT adds domain to the list of the iot device seen at client, and waits a moment for Blocky.
func (o *Ops) AllowForIoT(ctx context.Context, client, domain, actor string) (iotAllowed, error) {
	dev, d, err := o.devices.AllowIoT(client, domain)
	if err != nil {
		return iotAllowed{}, err
	}

	changed, err := o.syncProfiles()
	if err != nil {
		return iotAllowed{}, fmt.Errorf("%w: %w", errProfilesNotSaved, err)
	}

	applied := true
	if changed {
		applied = o.waitApplied(ctx)
	}

	o.log.Info("iot domain allowed", "device", dev.ID, "domain", d, "client", actor)

	return iotAllowed{ID: dev.ID, Domain: d, Applied: applied}, nil
}

// AllowIoT adds domain to the list of the iot device seen at addr last, and returns the device and the
// domain as stored.
func (d *Devices) AllowIoT(addr, domain string) (storedDevice, string, error) {
	norm, err := NormalizeDomain(domain)
	if err != nil {
		return storedDevice{}, "", err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	dev := d.owners()[addr]
	if dev == nil {
		return storedDevice{}, "", ErrDeviceNotFound
	}

	if dev.profile() != ProfileIoT {
		return storedDevice{}, "", ErrBadDeviceProfile
	}

	if slices.Contains(dev.IoTAllow, norm) {
		return dev.clone(), norm, nil
	}

	if len(dev.IoTAllow) >= maxIoTAllow {
		return storedDevice{}, "", ErrBadIoTAllow
	}

	old := dev.IoTAllow
	dev.IoTAllow = append(slices.Clone(old), norm)
	slices.Sort(dev.IoTAllow)

	if err := d.save(); err != nil {
		dev.IoTAllow = old

		return storedDevice{}, "", err
	}

	return dev.clone(), norm, nil
}
