package panel

import (
	"io/fs"
	"testing"
)

func TestUIAlwaysHasAnIndexPage(t *testing.T) {
	// the built UI when spikehog/panel/web was built, the fallback page otherwise
	if _, err := fs.Stat(UI(), "index.html"); err != nil {
		t.Fatal(err)
	}
}
