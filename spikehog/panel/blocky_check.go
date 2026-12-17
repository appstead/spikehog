package panel

import (
	"fmt"
	"io"
	"os"

	"github.com/sirupsen/logrus"

	"github.com/0xERR0R/blocky/config"
	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

// loadBlockyConfig parses config.yml with the panel's settings on top exactly as Blocky will, in a scratch
// directory under tmpRoot (the image has no /tmp). It keeps settings Blocky would reject away from it.
func loadBlockyConfig(userConfig, settings []byte, tmpRoot string) (*config.Config, error) {
	if err := os.MkdirAll(tmpRoot, secretDirMode); err != nil {
		return nil, fmt.Errorf("create %s: %w", tmpRoot, err)
	}

	dir, err := os.MkdirTemp(tmpRoot, ".check-")
	if err != nil {
		return nil, fmt.Errorf("create a check directory: %w", err)
	}
	defer os.RemoveAll(dir)

	if err := blockyconf.WriteConfigDir(dir, userConfig, settings); err != nil {
		return nil, err
	}

	quiet := logrus.New()
	quiet.SetOutput(io.Discard)

	cfg, err := config.LoadConfigWithLogger(logrus.NewEntry(quiet), dir, true)
	if err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return cfg, nil
}
