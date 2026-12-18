package panel

import (
	"github.com/0xERR0R/blocky/spikehog/blockyconf"

	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xERR0R/blocky/spikehog/rulefile"
)

// defaultClient is the clientGroupsBlock entry for every device without a group of its own.
const defaultClient = "default"

// ListGroup is one denylist group of config.yml as the panel shows it.
type ListGroup struct {
	Name    string   `json:"name"`
	Sources []string `json:"sources"`
	// Entries is how many domains Blocky holds for the group; absent when Blocky cannot tell.
	Entries *int `json:"entries,omitempty"`
	// Everyone and Kids say which devices the group blocks for.
	Everyone bool `json:"everyone"`
	Kids     bool `json:"kids"`
}

type listsView struct {
	Groups []ListGroup `json:"groups"`
	// RefreshPeriodSec is how often Blocky downloads the lists again; 0 means never.
	RefreshPeriodSec int          `json:"refreshPeriodSec"`
	Refresh          RefreshState `json:"refresh"`
}

// RefreshState is the last list refresh started from the panel.
type RefreshState struct {
	Running    bool      `json:"running"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
	Failed     bool      `json:"failed"`
}

// listRefresher runs one list refresh at a time in the background: it can outlast the HTTP request.
type listRefresher struct {
	mu    sync.Mutex
	state RefreshState
}

func (l *listRefresher) State() RefreshState {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.state
}

// start runs refresh unless one is running; it returns the state right after. The refresh gets a context
// that outlives ctx (the request) but not listRefreshTimeout.
func (l *listRefresher) start(
	ctx context.Context, refresh func(context.Context) error, now func() time.Time,
) RefreshState {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.state.Running {
		return l.state
	}

	l.state.Running = true

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), listRefreshTimeout)

	go func() {
		defer cancel()

		err := refresh(ctx)

		l.mu.Lock()
		defer l.mu.Unlock()

		l.state = RefreshState{FinishedAt: now().UTC(), Failed: err != nil}
	}()

	return l.state
}

// handleLists serves GET /api/lists: config.yml's denylist groups, their sizes and the refresh state.
func (s *Server) handleLists(w http.ResponseWriter, r *http.Request) {
	view, err := s.Lists(r.Context())
	if err != nil {
		s.log.Error("Server.handleLists: reading config.yml failed", "error", err)
		writeError(w, http.StatusInternalServerError, "config_unreadable", "config.yml cannot be read")

		return
	}

	writeJSON(w, http.StatusOK, view)
}

// handleRefreshLists serves POST /api/lists/refresh: Blocky downloads every list again, in the background.
func (s *Server) handleRefreshLists(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusAccepted, s.RefreshLists(r.Context(), clientAddr(r)))
}

// Lists is config.yml's denylist groups, their sizes and the last refresh. The only error is an unreadable
// config.yml; sizes are left out while Blocky cannot tell them.
func (o *Ops) Lists(ctx context.Context) (listsView, error) {
	lc, err := ReadListConfig(o.rules.paths.BlockyConfig)
	if err != nil {
		return listsView{}, err
	}

	if p := o.panelRefreshPeriod(); p != nil {
		lc.RefreshPeriod = *p
	}

	counts, err := o.blocky.ListCounts(ctx)
	if err != nil && !errors.Is(err, ErrStatsDisabled) {
		o.log.Warn("Ops.Lists: list sizes unavailable", "error", err)
	}

	return listsView{
		Groups:           listGroups(lc, counts),
		RefreshPeriodSec: int(max(lc.RefreshPeriod, 0) / time.Second),
		Refresh:          o.refresher.State(),
	}, nil
}

// RefreshLists starts downloading every list again, unless a refresh is running, and returns at once.
func (o *Ops) RefreshLists(ctx context.Context, actor string) RefreshState {
	state := o.refresher.start(ctx, func(ctx context.Context) error {
		err := o.blocky.RefreshLists(ctx)
		if err != nil {
			o.log.Error("Ops.RefreshLists: list refresh failed", "error", err)
		}

		return err
	}, time.Now)

	o.log.Info("lists refresh requested", "client", actor)

	return state
}

func listGroups(lc ListConfig, counts ListCounts) []ListGroup {
	groups := make([]ListGroup, 0, len(lc.Denylists))

	for name, sources := range lc.Denylists {
		g := ListGroup{
			Name:     name,
			Sources:  sources,
			Everyone: slices.Contains(lc.ClientGroups[defaultClient], name),
			Kids:     slices.Contains(lc.ClientGroups[rulefile.KidsClient], name),
		}
		// without clientGroupsBlock Blocky blocks every group for everyone
		if lc.ClientGroups == nil {
			g.Everyone = true
		}

		if n, ok := counts.Denylist[name]; ok {
			g.Entries = &n
		}

		groups = append(groups, g)
	}

	slices.SortFunc(groups, func(a, b ListGroup) int {
		if a.Everyone != b.Everyone {
			if a.Everyone {
				return -1
			}

			return 1
		}

		return strings.Compare(a.Name, b.Name)
	})

	return groups
}

// panelRefreshPeriod is the refresh period set in the panel's settings, which wins over config.yml's.
func (o *Ops) panelRefreshPeriod() *time.Duration {
	raw, err := blockyconf.ReadSettings(o.settings.paths)
	if err != nil {
		o.log.Warn("Ops.panelRefreshPeriod: settings unreadable", "error", err)

		return nil
	}

	st, err := blockyconf.ParseSettings(raw)
	if err != nil {
		return nil
	}

	return st.RefreshPeriod
}
