package panel

import (
	"errors"
	"testing"
)

func TestPauseAcceptsOneMinuteToOneDay(t *testing.T) {
	for _, minutes := range []int{1, 1440} {
		h := newHarness(t)

		st, err := h.ops.Pause(t.Context(), minutes, "test")
		if err != nil {
			t.Fatalf("Pause(%d): %v", minutes, err)
		}

		if st.Enabled || h.blocky.paused() == "" {
			t.Errorf("Pause(%d): status %+v, Blocky paused for %q; want blocking off", minutes, st, h.blocky.paused())
		}
	}
}

func TestPauseRefusesDurationsOutsideOneMinuteToOneDay(t *testing.T) {
	for _, minutes := range []int{-5, 0, 1441} {
		h := newHarness(t)

		_, err := h.ops.Pause(t.Context(), minutes, "test")
		if !errors.Is(err, ErrBadDuration) {
			t.Errorf("Pause(%d) = %v, want ErrBadDuration", minutes, err)
		}

		if h.blocky.paused() != "" {
			t.Errorf("Pause(%d) reached Blocky", minutes)
		}
	}
}

func TestStatusReportsBlockyDownAsBlockyError(t *testing.T) {
	h := newHarness(t)
	h.blocky.mu.Lock()
	h.blocky.restarting = true
	h.blocky.mu.Unlock()

	_, err := h.ops.Status(t.Context())

	if be, ok := errors.AsType[*BlockyError](err); !ok || be.Op != "status" {
		t.Errorf("Status with Blocky down = %v, want a BlockyError for status", err)
	}
}

func TestSetRuleReportsWhetherTheRuleIsNew(t *testing.T) {
	h := newHarness(t)

	change, created, err := h.ops.SetRule(t.Context(), "ads.example.com", ActionBlock, "test")
	if err != nil || !created || change.Rule == nil || change.Rule.Domain != "ads.example.com" {
		t.Fatalf("first SetRule = %+v, created %v, %v; want a new block rule", change, created, err)
	}

	_, created, err = h.ops.SetRule(t.Context(), "ads.example.com", ActionBlock, "test")
	if err != nil || created {
		t.Errorf("repeated SetRule: created %v, %v; want the existing rule", created, err)
	}

	change, _, err = h.ops.SetRule(t.Context(), "ads.example.com", ActionAllow, "test")
	if err != nil || change.Replaced != ActionBlock {
		t.Errorf("allowing a blocked domain: replaced %q, %v; want block, for undo", change.Replaced, err)
	}
}

func TestRemoveRuleOfAnUnknownDomainIsNotFound(t *testing.T) {
	h := newHarness(t)

	_, err := h.ops.RemoveRule(t.Context(), "never-set.example.com", ActionAllow, "test")
	if !errors.Is(err, ErrRuleNotFound) {
		t.Errorf("RemoveRule of an unknown domain = %v, want ErrRuleNotFound", err)
	}
}

func TestUpdateDeviceOfAnUnknownDeviceIsNotFound(t *testing.T) {
	h := newHarness(t)

	_, err := h.ops.UpdateDevice(t.Context(), "no-such-device",
		changeTo(DeviceSettings{Name: "TV", Profile: ProfileStandard}), "test")
	if !errors.Is(err, ErrDeviceNotFound) {
		t.Errorf("UpdateDevice of an unknown device = %v, want ErrDeviceNotFound", err)
	}
}

func TestDevicesOnAnEmptyNetworkIsAnEmptyList(t *testing.T) {
	h := newHarness(t)

	list, err := h.ops.Devices(t.Context())
	if err != nil || len(list.Devices) != 0 || list.Counts.All != 0 {
		t.Errorf("Devices with an empty query log = %+v, %v; want no devices", list, err)
	}
}

func TestChangeSettingsRefusesAnInvalidChangeAndSavesNothing(t *testing.T) {
	h := newHarness(t)
	h.withShippedConfig()

	before, err := h.ops.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	bad := "sometimes"
	_, err = h.ops.ChangeSettings(t.Context(), settingsChange{BlockType: &bad})

	se, ok := errors.AsType[*SettingsError](err)
	if !ok || se.Code != codeBadSettings {
		t.Fatalf("ChangeSettings with an unknown block type = %v, want a SettingsError %s", err, codeBadSettings)
	}

	after, err := h.ops.Settings(t.Context())
	if err != nil || after.BlockType != before.BlockType {
		t.Errorf("block type after a refused change = %q (%v), want %q unchanged", after.BlockType, err, before.BlockType)
	}
}

func TestCheckWithoutADeviceSkipsTheDeviceCheck(t *testing.T) {
	h := newHarness(t)

	view := h.ops.Check(t.Context(), "")
	if view.ThisDevice != (deviceCheck{}) {
		t.Errorf("Check without a device: this device = %+v, want it skipped", view.ThisDevice)
	}

	if view.DNS.OK {
		t.Error("Check reports DNS answering, but nothing listens on the harness's DNS address")
	}
}

func TestStatsTellsDisabledStatisticsApart(t *testing.T) {
	h := newHarness(t)

	if _, err := h.ops.Stats(t.Context()); !errors.Is(err, ErrStatsDisabled) {
		t.Errorf("Stats with statistics off = %v, want ErrStatsDisabled", err)
	}

	h.blocky.mu.Lock()
	h.blocky.stats = true
	h.blocky.mu.Unlock()

	raw, err := h.ops.Stats(t.Context())
	if err != nil || len(raw) == 0 {
		t.Errorf("Stats with statistics on = %q, %v; want Blocky's JSON", raw, err)
	}
}
