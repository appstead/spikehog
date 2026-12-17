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
