package panel

import (
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Anomaly kinds.
const (
	// AnomalyDGA: many sites that do not exist, as malware looking for its server asks for.
	AnomalyDGA = "dga"
	// AnomalyTunnel: many long random names under one site, as data sent out through DNS looks.
	AnomalyTunnel = "tunnel"
	// AnomalyFlood: far more queries than the device usually makes.
	AnomalyFlood = "flood"
)

// The thresholds are conservative: a finding is information, and a false one costs the user's trust.
const (
	anomalyWindow = 10 * time.Minute

	// dgaSites distinct registrable domains with NXDOMAIN in a window, and dgaShare of the device's queries.
	dgaSites = 50
	dgaShare = 0.25

	// tunnelNames distinct names under one site, each with a subdomain of tunnelLength characters or more
	// and tunnelEntropy bits per character or more (hex runs about 3.7-4, base32 4.3-4.6, words 3-3.5).
	tunnelNames   = 50
	tunnelLength  = 30
	tunnelEntropy = 3.5

	// floodQueries in a window and floodTimes the device's usual window, learnt over at least floodLearn.
	floodQueries = 1500
	floodTimes   = 10
	floodLearn   = 6 * time.Hour

	maxAnomalyExamples = 5
)

// finding is what one pass found for one client address.
type finding struct {
	Kind     string
	IP       string
	Domain   string
	Count    int
	Baseline int
	Examples []string
}

// detectAnomalies looks for anomalies in one window; usual is each client's usual queries per window,
// for the clients with enough history.
func detectAnomalies(w QueryWindow, usual map[string]float64) []finding {
	byClient := map[string][]WindowName{}
	for _, n := range w.Names {
		byClient[n.Client] = append(byClient[n.Client], n)
	}

	var out []finding

	clients := slices.Collect(maps.Keys(w.Queries))
	for c := range byClient {
		if _, ok := w.Queries[c]; !ok {
			clients = append(clients, c)
		}
	}

	slices.Sort(clients)

	for _, client := range clients {
		names := byClient[client]

		if f, ok := detectDGA(client, names, w.Queries[client]); ok {
			out = append(out, f)
		}

		out = append(out, detectTunnels(client, names)...)

		if u, ok := usual[client]; ok {
			if f, ok := detectFlood(client, w.Queries[client], u); ok {
				out = append(out, f)
			}
		}
	}

	return out
}

// siteOf splits a name into its registrable domain and the labels below it; ok is false for local names
// (.lan, .local, a single label) and reverse lookups, which no public suffix covers.
func siteOf(name string) (site, sub string, ok bool) {
	if strings.HasSuffix(name, ".arpa") {
		return "", "", false
	}

	if _, icann := publicsuffix.PublicSuffix(name); !icann {
		return "", "", false
	}

	site, err := publicsuffix.EffectiveTLDPlusOne(name)
	if err != nil {
		return "", "", false
	}

	return site, strings.TrimSuffix(strings.TrimSuffix(name, site), "."), true
}

func detectDGA(client string, names []WindowName, queries int) (finding, bool) {
	sites := map[string]bool{}

	var examples []string

	for _, n := range names {
		if !n.NX {
			continue
		}

		site, _, ok := siteOf(n.Name)
		if !ok || sites[site] {
			continue
		}

		sites[site] = true
		if len(examples) < maxAnomalyExamples {
			examples = append(examples, n.Name)
		}
	}

	if len(sites) < dgaSites || float64(len(sites)) < dgaShare*float64(queries) {
		return finding{}, false
	}

	return finding{Kind: AnomalyDGA, IP: client, Count: len(sites), Examples: examples}, true
}

func detectTunnels(client string, names []WindowName) []finding {
	bySite := map[string][]string{}

	for _, n := range names {
		site, sub, ok := siteOf(n.Name)
		if !ok {
			continue
		}

		label := strings.ReplaceAll(sub, ".", "")
		if len(label) >= tunnelLength && entropy(label) >= tunnelEntropy {
			bySite[site] = append(bySite[site], n.Name)
		}
	}

	var out []finding

	for _, site := range slices.Sorted(maps.Keys(bySite)) {
		found := bySite[site]
		if len(found) < tunnelNames {
			continue
		}

		out = append(out, finding{
			Kind: AnomalyTunnel, IP: client, Domain: site, Count: len(found),
			Examples: found[:min(len(found), maxAnomalyExamples)],
		})
	}

	return out
}

func detectFlood(client string, queries int, usual float64) (finding, bool) {
	if queries < floodQueries || float64(queries) < floodTimes*usual {
		return finding{}, false
	}

	return finding{Kind: AnomalyFlood, IP: client, Count: queries, Baseline: int(math.Round(usual))}, true
}

// entropy is the Shannon entropy of s, in bits per character.
func entropy(s string) float64 {
	counts := map[rune]int{}
	for _, r := range s {
		counts[r]++
	}

	n := float64(len(s))

	var h float64

	for _, c := range counts {
		p := float64(c) / n
		h -= p * math.Log2(p)
	}

	return h
}

// usualQueries is each client's usual queries per window over the last day, before the window; a client
// seen for less than floodLearn has none yet.
func usualQueries(activity []DeviceActivity, w QueryWindow, now time.Time) map[string]float64 {
	out := map[string]float64{}

	for _, a := range activity {
		from := a.First
		if dayAgo := now.Add(-day); from.Before(dayAgo) {
			from = dayAgo
		}

		learnt := now.Sub(from) - anomalyWindow
		if learnt < floodLearn {
			continue
		}

		before := max(a.Queries-w.Queries[a.IP], 0)
		out[a.IP] = float64(before) / float64(learnt) * float64(anomalyWindow)
	}

	return out
}
