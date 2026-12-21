package panel

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// tokenRoutes are /api/tokens: list, create and revoke the access tokens.
func (s *Server) tokenRoutes(r chi.Router) {
	r.Get("/", s.handleTokens)
	r.Post("/", s.handleCreateToken)
	r.Delete("/", s.handleRevokeToken)
}

type tokenList struct {
	Tokens []Token `json:"tokens"`
}

type tokenBody struct {
	Name  string     `json:"name"`
	Scope TokenScope `json:"scope"`
}

// createdToken is the only answer that carries the secret.
type createdToken struct {
	Token  Token  `json:"token"`
	Secret string `json:"secret"`
}

type revokeBody struct {
	ID string `json:"id"`
}

// handleTokens serves GET /api/tokens: the access tokens for AI assistants, without their secrets.
func (s *Server) handleTokens(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, tokenList{Tokens: s.tokens.List()})
}

// handleCreateToken serves POST /api/tokens {name, scope}.
func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var body tokenBody
	if !readJSON(w, r, &body) {
		return
	}

	tok, secret, err := s.tokens.Create(body.Name, body.Scope, time.Now())

	switch {
	case errors.Is(err, ErrBadTokenName):
		writeError(w, http.StatusUnprocessableEntity, "bad_name", err.Error())
	case errors.Is(err, ErrBadTokenScope):
		writeError(w, http.StatusUnprocessableEntity, "bad_scope", err.Error())
	case errors.Is(err, ErrTooManyTokens):
		writeError(w, http.StatusUnprocessableEntity, "too_many_tokens", err.Error())
	case err != nil:
		s.serverError(w, "create token", err)
	default:
		s.log.Info("access token created", "token", tok.ID, "scope", tok.Scope, "client", clientAddr(r))
		writeJSON(w, http.StatusCreated, createdToken{Token: tok, Secret: secret})
	}
}

// handleRevokeToken serves DELETE /api/tokens {id}.
func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	var body revokeBody
	if !readJSON(w, r, &body) {
		return
	}

	err := s.tokens.Revoke(body.ID)

	switch {
	case errors.Is(err, ErrTokenNotFound):
		writeError(w, http.StatusNotFound, "token_not_found", err.Error())
	case err != nil:
		s.serverError(w, "revoke token", err)
	default:
		s.log.Info("access token revoked", "token", body.ID, "client", clientAddr(r))
		writeJSON(w, http.StatusOK, tokenList{Tokens: s.tokens.List()})
	}
}
