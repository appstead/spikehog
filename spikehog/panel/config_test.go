package panel

import (
	"slices"
	"testing"
)

func TestConfigFromEnvReadsExtraPanelHosts(t *testing.T) {
	t.Setenv("SPIKEHOG_PANEL_HOSTS", " DNS.example.com, *.Home.example.net. ,,")

	got := ConfigFromEnv().AllowedHosts

	if want := []string{"dns.example.com", "*.home.example.net"}; !slices.Equal(got, want) {
		t.Fatalf("AllowedHosts %q, want %q", got, want)
	}
}

func TestConfigFromEnvAllowsNoExtraHostsByDefault(t *testing.T) {
	t.Setenv("SPIKEHOG_PANEL_HOSTS", "")

	if got := ConfigFromEnv().AllowedHosts; len(got) != 0 {
		t.Fatalf("AllowedHosts %q, want none", got)
	}
}
