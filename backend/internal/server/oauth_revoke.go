package server

import (
	"log/slog"
	"net/http"
)

// handleConnectionRevoke is POST /oauth/revoke (RFC 7009), public clients.
//
// A token of either kind, presented by its own app, deletes the whole
// connection. The answer is 200 with an empty body for every token: an unknown
// one, another app's, a malformed app. Only a request that is not a form, or
// names no token, is refused (400 invalid_request). It works while connections
// are off: removing access is always allowed, so it does not ask
// connectionsEffective, only that a connection service exists at all.
func (s *Server) handleConnectionRevoke(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.connections == nil {
		oauthNotFound(w, r)
		return
	}
	if !oauthAllow(ctx, w, s.oauthRevokeLimiter, s.oauthLimitKey(r)) {
		return
	}
	f, ok := readOAuthForm(w, r)
	if !ok {
		return
	}
	token := f.Get("token")
	if token == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	clientID, _, _ := oauthClientID(r, f)
	if err := s.connections.Revoke(ctx, clientID, token); err != nil {
		slog.ErrorContext(ctx, "revoking an OAuth token failed", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	w.WriteHeader(http.StatusOK)
}
