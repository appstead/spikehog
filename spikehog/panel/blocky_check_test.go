package panel

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

func shippedConfig(t *testing.T) []byte {
	t.Helper()

	b, err := os.ReadFile("../config/config.yml")
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func TestLoadBlockyConfigAppliesSettingsOverConfig(t *testing.T) {
	settings, err := blockyconf.Settings{
		Upstreams:        []string{"https://dns.google/dns-query"},
		BlockType:        "nxDomain",
		RefreshPeriod:    new(168 * time.Hour),
		Rebinding:        new(false),
		Prefetching:      new(false),
		LogRetentionDays: new(1),
	}.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := loadBlockyConfig(shippedConfig(t), settings, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if ups := cfg.Upstreams.Groups["default"]; len(ups) != 1 || ups[0].Host != "dns.google" {
		t.Errorf("upstreams = %v, want dns.google only", ups)
	}
	if !strings.EqualFold(cfg.Blocking.BlockType, "nxDomain") {
		t.Errorf("blockType = %q", cfg.Blocking.BlockType)
	}
	if time.Duration(cfg.Blocking.Loading.RefreshPeriod) != 168*time.Hour {
		t.Errorf("refreshPeriod = %v", cfg.Blocking.Loading.RefreshPeriod)
	}
	if cfg.RebindingProtection.Enable || cfg.Caching.Prefetching || cfg.QueryLog.LogRetentionDays != 1 {
		t.Errorf("rebinding %v, prefetching %v, retention %d", cfg.RebindingProtection.Enable,
			cfg.Caching.Prefetching, cfg.QueryLog.LogRetentionDays)
	}
	// keys the panel does not manage keep config.yml's values
	if len(cfg.Blocking.Denylists["ads"]) != 1 || cfg.Blocking.BlockTTL.String() != "1 minute" {
		t.Errorf("config.yml keys lost: denylists %v, blockTTL %v", cfg.Blocking.Denylists, cfg.Blocking.BlockTTL)
	}
}

func TestLoadBlockyConfigRejectsInvalidSettings(t *testing.T) {
	for name, settings := range map[string]string{
		"bad upstream": "upstreams:\n  groups:\n    default: ['https://']\n",
		"bad enum":     "queryLog:\n  type: nope\n",
		"not yaml":     "upstreams: [",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadBlockyConfig(shippedConfig(t), []byte(settings), t.TempDir()); err == nil {
				t.Error("Load accepted invalid settings")
			}
		})
	}
}
