package main

import (
	"strings"
	"testing"
)

func TestBrandsMatchWholeWords(t *testing.T) {
	brands, err := parseBrands(brandsFile)
	if err != nil {
		t.Fatal(err)
	}

	for org, want := range map[string]string{
		"Apple, Inc.":                       "Apple",
		"SONOS Co., Ltd.":                   "Sonos",
		"SonoSite, Inc.":                    "",
		"Dell Inc.":                         "Dell",
		"DELLKING INDUSTRIAL CO., LTD":      "",
		"Raspberry Pi (Trading) Ltd":        "Raspberry Pi",
		"Beijing Xiaomi Mobile Software":    "Xiaomi",
		"Murata Manufacturing Co., Ltd.":    "",
		"Intel Corporate":                   "",
		"  TP-LINK   TECHNOLOGIES CO.,LTD.": "TP-Link",
	} {
		got, ok := brandOf(brands, org)
		if got != want || ok != (want != "") {
			t.Errorf("brandOf(%q) = %q, %v; want %q", org, got, ok, want)
		}
	}
}

func TestWriteKeepsOnlyKnownBrandsMALBlocks(t *testing.T) {
	registry := `Registry,Assignment,Organization Name,Organization Address
MA-L,B827EB,Raspberry Pi Foundation,"Mitchell Wood House Caldecote Cambridgeshire  US CB23 7NU "
MA-L,000393,"Apple, Inc.",1 Infinite Loop Cupertino CA US 95014
MA-L,DCA632,Raspberry Pi Trading Ltd,"Maurice Wilkes Building, Cowley Road Cambridge  GB CB4 0DS "
MA-L,0C9D92,"Murata Manufacturing Co., Ltd.",somewhere
MA-M,70B3D5,"Apple, Inc.",not an MA-L block
MA-L,XYZ123,"Apple, Inc.",a malformed one
`

	var out strings.Builder
	if err := write(&out, strings.NewReader(registry)); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := []string{"Apple\t000393", "Raspberry Pi\tb827eb dca632"}
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "# ") || lines[1] != want[0] || lines[2] != want[1] {
		t.Fatalf("got\n%s\nwant a header, then %q", out.String(), want)
	}
}

func TestWriteRefusesAnotherFile(t *testing.T) {
	if err := write(&strings.Builder{}, strings.NewReader("a,b,c\n1,2,3\n")); err == nil {
		t.Fatal("a file without the registry's header was accepted")
	}
}

func TestBrandsFileMistakesAreRefused(t *testing.T) {
	for _, text := range []string{"Apple apple\n", "\tapple\n", "Apple\t ; \n"} {
		if _, err := parseBrands(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}
