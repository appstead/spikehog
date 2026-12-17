package panel

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// applyWait is how long a rule change waits for Blocky to use it; Blocky checks the rule files every
// second. On a timeout the change still goes live, and GET /api/rules reports it as applying.
const applyWait = 5 * time.Second

type rulesList struct {
	Rules []Rule `json:"rules"`
	// Applying is true until Blocky uses the latest change (or while Blocky is down).
	Applying bool `json:"applying"`
}

type ruleBody struct {
	Domain string     `json:"domain"`
	Action RuleAction `json:"action"`
}

type ruleChange struct {
	Rule *Rule `json:"rule,omitempty"`
	// Replaced is the action the domain had before, for undo.
	Replaced RuleAction `json:"replaced,omitempty"`
	// Applied is true once Blocky uses the change.
	Applied bool `json:"applied"`
	// DevicesMayCacheSec is how long a device may still use the answer it got before the change, until it
	// asks again; absent when Blocky does not cap it (caching.maxTime unset).
	DevicesMayCacheSec int `json:"devicesMayCacheSec,omitempty"`
}

func (s *Server) handleListRules(w http.ResponseWriter, _ *http.Request) {
	rules, err := s.rules.List()
	if err != nil {
		s.log.Error("Server.handleListRules: reading rules failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "rules cannot be read")

		return
	}

	applied, err := s.rules.Applied()
	if err != nil {
		s.log.Warn("Server.handleListRules: cannot read the applied rules version", "error", err)
	}

	writeJSON(w, http.StatusOK, rulesList{Rules: rules, Applying: !applied})
}

// handleSetRule serves POST /api/rules {domain, action}: allow or block a domain.
func (s *Server) handleSetRule(w http.ResponseWriter, r *http.Request) {
	var body ruleBody
	if !readJSON(w, r, &body) {
		return
	}

	rule, replaced, created, err := s.rules.Set(body.Domain, body.Action)
	if err != nil {
		s.ruleError(w, "Server.handleSetRule", err)

		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
		s.log.Info("rule set", "action", rule.Action, "replaced", replaced, "client", clientAddr(r))
	}

	writeJSON(w, status, ruleChange{
		Rule:               &rule,
		Replaced:           replaced,
		Applied:            s.waitApplied(r.Context()),
		DevicesMayCacheSec: s.devicesMayCacheSec(rule.Action),
	})
}

// handleRemoveRule serves DELETE /api/rules {domain, action}.
func (s *Server) handleRemoveRule(w http.ResponseWriter, r *http.Request) {
	var body ruleBody
	if !readJSON(w, r, &body) {
		return
	}

	if err := s.rules.Remove(body.Domain, body.Action); err != nil {
		s.ruleError(w, "Server.handleRemoveRule", err)

		return
	}

	s.log.Info("rule removed", "action", body.Action, "client", clientAddr(r))

	// removing a block unblocks the domain, removing an allow lets the lists block it again
	effect := ActionBlock
	if body.Action == ActionBlock {
		effect = ActionAllow
	}

	writeJSON(w, http.StatusOK, ruleChange{
		Applied:            s.waitApplied(r.Context()),
		DevicesMayCacheSec: s.devicesMayCacheSec(effect),
	})
}

func (s *Server) waitApplied(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, s.applyWait)
	defer cancel()

	return s.rules.WaitApplied(ctx)
}

// devicesMayCacheSec is how long devices may keep the answer from before a change whose effect is
// effect: after an unblock they hold the blocked answer (blockTTL), after a block the real one
// (capped by caching.maxTime).
func (s *Server) devicesMayCacheSec(effect RuleAction) int {
	times, err := ReadCacheTimes(s.rules.paths.BlockyConfig)
	if err != nil {
		s.log.Warn("Server.devicesMayCacheSec: cannot read Blocky's TTLs", "error", err)

		return 0
	}

	if effect == ActionAllow {
		return int(times.Blocked / time.Second)
	}

	return int(times.Resolved / time.Second)
}

func (s *Server) ruleError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, ErrBadDomain):
		writeError(w, http.StatusUnprocessableEntity, "bad_domain", err.Error())
	case errors.Is(err, ErrTooBroad):
		writeError(w, http.StatusUnprocessableEntity, "too_broad", err.Error())
	case errors.Is(err, errUnknownAction):
		writeError(w, http.StatusUnprocessableEntity, "bad_action", "action must be allow or block")
	case errors.Is(err, ErrTooManyRules):
		writeError(w, http.StatusUnprocessableEntity, "too_many_rules", err.Error())
	case errors.Is(err, ErrRuleNotFound):
		writeError(w, http.StatusNotFound, "rule_not_found", err.Error())
	case errors.Is(err, ErrReadOnlyRule):
		writeError(w, http.StatusConflict, "read_only_rule", err.Error())
	default:
		s.log.Error(op+": saving rules failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "rules cannot be saved")
	}
}
