// Package oui names the maker of a device from its MAC address, for the brands a household is likely to own.
// The table, oui.txt, is generated from the IEEE MA-L registry by spikehog/oui/gen.
package oui

import (
	"cmp"
	_ "embed"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed oui.txt
var table string

// Table looks brands up in the embedded table. The zero value is ready; it parses the table on first use, so
// a panel that never lists devices does not pay for it (about 60 KB).
type Table struct {
	once     sync.Once
	prefixes []uint32 // sorted
	brand    []uint16 // brand[i] names prefixes[i]
	names    []string
}

func (t *Table) load() {
	type entry struct {
		prefix uint32
		brand  uint16
	}

	var (
		entries []entry
		b       uint16 // the index the next brand gets in t.names
	)

	for line := range strings.Lines(table) {
		name, prefixes, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || strings.HasPrefix(name, "#") || b == math.MaxUint16 {
			continue
		}

		t.names = append(t.names, name)

		for p := range strings.FieldsSeq(prefixes) {
			if v, err := strconv.ParseUint(p, 16, 32); err == nil && v < 1<<24 {
				entries = append(entries, entry{uint32(v), b})
			}
		}

		b++
	}

	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.prefix, b.prefix) })
	t.prefixes = make([]uint32, len(entries))
	t.brand = make([]uint16, len(entries))

	for i, e := range entries {
		t.prefixes[i], t.brand[i] = e.prefix, e.brand
	}
}

// Vendor names the brand of the device with this MAC address, or "" when the address is private, malformed
// or not one of the brands the table knows.
func (t *Table) Vendor(mac string) string {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 || hw[0]&0x02 != 0 {
		return ""
	}

	t.once.Do(t.load)
	prefix := uint32(hw[0])<<16 | uint32(hw[1])<<8 | uint32(hw[2])

	if i, ok := slices.BinarySearch(t.prefixes, prefix); ok {
		return t.names[t.brand[i]]
	}

	return ""
}

// Private reports a locally administered address: one the device made up, as phones and laptops do for
// each Wi-Fi network. It names no maker.
func Private(mac string) bool {
	hw, err := net.ParseMAC(mac)

	return err == nil && len(hw) > 0 && hw[0]&0x02 != 0
}
