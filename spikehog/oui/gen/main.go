// Command gen writes spikehog/oui/oui.txt from the IEEE MA-L registry. It reads a downloaded copy, so a build
// never needs the network:
//
//	curl -fsSL -o oui.csv https://standards-oui.ieee.org/oui/oui.csv
//	go run ./spikehog/oui/gen < oui.csv > spikehog/oui/oui.txt
package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

const header = "# spikehog/oui/gen from the IEEE MA-L registry; do not edit. Brand<TAB>prefixes"

func main() {
	if err := write(os.Stdout, os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

var assignment = regexp.MustCompile(`^[0-9A-F]{6}$`)

// write turns the registry's CSV into one line per brand of brands.txt: the name, a tab and its prefixes, sorted.
func write(w io.Writer, registry io.Reader) error {
	r := csv.NewReader(registry)
	r.FieldsPerRecord = -1

	head, err := r.Read()
	if err != nil {
		return fmt.Errorf("read header: %w", err)
	}
	if len(head) < 3 || head[0] != "Registry" || head[1] != "Assignment" {
		return errors.New("not the IEEE OUI registry: unexpected header")
	}

	brands, err := parseBrands(brandsFile)
	if err != nil {
		return err
	}

	byBrand := map[string][]string{}

	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read registry: %w", err)
		}
		if len(rec) < 3 || rec[0] != "MA-L" || !assignment.MatchString(rec[1]) {
			continue
		}
		if name, ok := brandOf(brands, rec[2]); ok {
			byBrand[name] = append(byBrand[name], strings.ToLower(rec[1]))
		}
	}

	if len(byBrand) == 0 {
		return errors.New("no known brand in the registry")
	}

	if _, err := fmt.Fprintln(w, header); err != nil {
		return err
	}

	names := make([]string, 0, len(byBrand))
	for name := range byBrand {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		prefixes := byBrand[name]
		slices.Sort(prefixes)
		if _, err := fmt.Fprintf(w, "%s\t%s\n", name, strings.Join(slices.Compact(prefixes), " ")); err != nil {
			return err
		}
	}

	return nil
}

// brandOf names the brand of an IEEE organization, if it is one of brands.
func brandOf(brands []brand, org string) (string, bool) {
	norm := strings.Join(strings.Fields(strings.ToLower(org)), " ")

	for _, b := range brands {
		for _, prefix := range b.prefixes {
			rest, ok := strings.CutPrefix(norm, prefix)
			if ok && (rest == "" || !isWordRune(rune(rest[0]))) {
				return b.name, true
			}
		}
	}

	return "", false
}

func isWordRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
}
