package main

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed brands.txt
var brandsFile string

// brand is the name people know and the starts of the IEEE organization names it covers (lower case).
type brand struct {
	name     string
	prefixes []string
}

// parseBrands reads brands.txt: Brand<TAB>prefix; prefix…, with # comments and blank lines.
func parseBrands(text string) ([]brand, error) {
	var (
		brands []brand
		n      int // line number, for errors
	)

	for line := range strings.Lines(text) {
		n++

		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		name, list, ok := strings.Cut(line, "\t")
		if !ok || name == "" {
			return nil, fmt.Errorf("brands line %d: want Brand<TAB>prefixes", n)
		}

		b := brand{name: strings.TrimSpace(name)}
		for p := range strings.SplitSeq(list, ";") {
			if p = strings.TrimSpace(p); p != "" {
				b.prefixes = append(b.prefixes, strings.ToLower(p))
			}
		}
		if len(b.prefixes) == 0 {
			return nil, fmt.Errorf("brands line %d: %s has no prefix", n, b.name)
		}

		brands = append(brands, b)
	}

	return brands, nil
}
