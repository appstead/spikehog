//go:build !darwin && !(linux && native)

package layout

const (
	// ConfigDir holds config.yml and the user's lists; the image mounts it read-only.
	ConfigDir = "/app/config"
	// DataDir is the data volume Blocky and the panel share.
	DataDir = "/app/data"
	// Platform tells the web UI which commands run spikehog's maintenance here.
	Platform = "docker"
	// InstallDir is empty: an image is updated by pulling another, which the panel cannot do.
	InstallDir = ""
)
