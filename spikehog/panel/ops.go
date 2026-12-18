package panel

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"
)

// Ops is what the panel does for a user, apart from HTTP: the web API calls it, and so can other front
// ends. It never reaches Blocky except through Blocky, so Blocky's API stays local.
type Ops struct {
	cfg       Config
	blocky    *Blocky
	queries   *QueryLog
	rules     *Rules
	devices   *Devices
	activity  *activityCache
	refresher *listRefresher
	settings  *settingsStore
	// neighbours maps IP addresses to MAC addresses (the host's neighbour table)
	neighbours func() (map[string]string, error)
	// applyWait is how long a rule change waits for Blocky to use it.
	applyWait time.Duration
	log       *slog.Logger
}

// ErrBadDuration: a pause must last 1 minute to maxPause.
var ErrBadDuration = errors.New("minutes must be between 1 and 1440")

// BlockyError is a failed call to Blocky's API; Op names the call.
type BlockyError struct {
	Op  string
	Err error
}

func (e *BlockyError) Error() string { return "blocky " + e.Op + ": " + e.Err.Error() }

func (e *BlockyError) Unwrap() error { return e.Err }

type protectionStatus struct {
	// Enabled is false while blocking is paused or switched off.
	Enabled bool `json:"enabled"`
	// ResumesInSec is set during a timed pause.
	ResumesInSec int `json:"resumesInSec,omitempty"`
}

// Status says whether blocking is on, and for how long it stays paused.
func (o *Ops) Status(ctx context.Context) (protectionStatus, error) {
	st, err := o.blocky.Status(ctx)
	if err != nil {
		return protectionStatus{}, &BlockyError{Op: "status", Err: err}
	}

	return protectionStatus{Enabled: st.Enabled, ResumesInSec: st.AutoEnableInSec}, nil
}

// Pause stops blocking for minutes; actor names who asked, for the log.
func (o *Ops) Pause(ctx context.Context, minutes int, actor string) (protectionStatus, error) {
	d := time.Duration(minutes) * time.Minute
	if d <= 0 || d > maxPause {
		return protectionStatus{}, ErrBadDuration
	}

	if err := o.blocky.Pause(ctx, d); err != nil {
		return protectionStatus{}, &BlockyError{Op: "pause", Err: err}
	}

	o.log.Info("protection paused", "minutes", minutes, "client", actor)

	return o.Status(ctx)
}

// Resume turns blocking back on.
func (o *Ops) Resume(ctx context.Context, actor string) (protectionStatus, error) {
	if err := o.blocky.Resume(ctx); err != nil {
		return protectionStatus{}, &BlockyError{Op: "resume", Err: err}
	}

	o.log.Info("protection resumed", "client", actor)

	return o.Status(ctx)
}

// Stats is Blocky's statistics as Blocky sends them; ErrStatsDisabled when config.yml turns them off.
func (o *Ops) Stats(ctx context.Context) (json.RawMessage, error) {
	raw, err := o.blocky.Stats(ctx)
	if errors.Is(err, ErrStatsDisabled) {
		return nil, err
	}
	if err != nil {
		return nil, &BlockyError{Op: "stats", Err: err}
	}

	return raw, nil
}
