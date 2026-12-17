package panel

import (
	"embed"
	"io/fs"
)

// ui/dist is the web UI built by `npm run build` in spikehog/panel/web (the image always builds it);
// a build without it serves ui/fallback, a page that says so.
//
//go:embed all:ui
var uiFiles embed.FS

// UI returns the built web UI, or the fallback page when the binary was built without it.
func UI() fs.FS {
	if dist, err := fs.Sub(uiFiles, "ui/dist"); err == nil {
		if _, err := fs.Stat(dist, "index.html"); err == nil {
			return dist
		}
	}

	fallback, err := fs.Sub(uiFiles, "ui/fallback")
	if err != nil {
		panic(err) // embedded at compile time
	}

	return fallback
}
