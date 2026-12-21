package layout

const (
	// ConfigDir holds config.yml and the user's lists; the service user can read it, not write it.
	ConfigDir = "/opt/spikehog/config"
	// DataDir is the directory Blocky and the panel share.
	DataDir = "/opt/spikehog/data"
	// Platform tells the web UI which commands run spikehog's maintenance here.
	Platform = "macos"
	// InstallDir holds bin/ and the updater's state (update/): what spikehog-update replaces, as root.
	InstallDir = "/opt/spikehog"
)
