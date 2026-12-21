package oui

import (
	"strings"
	"testing"
)

func TestVendorNamesKnownBrands(t *testing.T) {
	var tbl Table
	for mac, want := range map[string]string{
		"00:03:93:12:34:56": "Apple",        // Apple's first block
		"b8:27:eb:00:00:01": "Raspberry Pi", // Raspberry Pi Foundation
		"B8-27-EB-00-00-01": "Raspberry Pi", // the form Windows prints
		"dc:a6:32:aa:bb:cc": "Raspberry Pi", // Raspberry Pi Trading
		"24:0a:c4:01:02:03": "Espressif",
	} {
		if got := tbl.Vendor(mac); got != want {
			t.Errorf("Vendor(%s) = %q, want %q", mac, got, want)
		}
	}
}

func TestVendorIsEmptyWhenTheTableCannotTell(t *testing.T) {
	var tbl Table
	for _, mac := range []string{
		"",
		"not a mac",
		"00:00:5e:00:01:01",       // IANA (VRRP), not a brand in the table
		"00:1b:21:00:00:01",       // Intel: a Wi-Fi module inside any laptop
		"02:03:93:12:34:56",       // Apple's prefix with the local bit: an address the device made up
		"00:03:93:12:34:56:78:9a", // EUI-64
	} {
		if got := tbl.Vendor(mac); got != "" {
			t.Errorf("Vendor(%q) = %q, want none", mac, got)
		}
	}
}

func TestPrivateAddressesAreTheLocallyAdministeredOnes(t *testing.T) {
	for mac, want := range map[string]bool{
		"da:a1:19:00:00:01": true, // an iPhone's private Wi-Fi address
		"02:00:00:00:00:00": true,
		"ae:12:34:56:78:9a": true,
		"00:03:93:12:34:56": false,
		"b8:27:eb:00:00:01": false,
		"01:00:5e:00:00:01": false, // multicast, not local
		"garbage":           false,
	} {
		if got := Private(mac); got != want {
			t.Errorf("Private(%s) = %v, want %v", mac, got, want)
		}
	}
}

func TestTheTableIsWellFormed(t *testing.T) {
	var tbl Table
	tbl.once.Do(tbl.load)
	if len(tbl.names) < 50 || len(tbl.prefixes) < 5000 {
		t.Fatalf("table has %d brands and %d prefixes: was it generated from the whole registry?",
			len(tbl.names), len(tbl.prefixes))
	}

	for i := 1; i < len(tbl.prefixes); i++ {
		if tbl.prefixes[i] <= tbl.prefixes[i-1] {
			t.Fatalf("prefix %06x is listed twice or out of order", tbl.prefixes[i])
		}
	}

	for line := range strings.Lines(table) {
		name, prefixes, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		if strings.HasPrefix(line, "#") {
			continue
		}
		if !ok || name == "" || prefixes == "" {
			t.Fatalf("bad line %q", line)
		}
		for p := range strings.FieldsSeq(prefixes) {
			if len(p) != 6 || strings.Trim(p, "0123456789abcdef") != "" {
				t.Fatalf("%s: bad prefix %q", name, p)
			}
		}
	}
}
