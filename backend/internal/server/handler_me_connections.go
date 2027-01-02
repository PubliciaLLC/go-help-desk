package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Account -> Connected apps: a person's own MCP connections.
//
// All three routes are session-only (meRouter): a connection is the person's to
// end, and a key that could list or end them could end the connection it is
// itself running as. None asks for a fresh proof (ending access is what a
// stolen session would be stopped with), and none is gated on the switch: a
// person disconnects while connections are off, which is when it matters most.

// connectionRedirect is where an app returns, as the lists show it: "claude.ai",
// or "an app on this computer".
type connectionRedirect struct {
	Kind string `json:"kind"`
	Host string `json:"host"`
}

// connectionView is one connection as a person reads it. It carries nothing a
// token is made from.
type connectionView struct {
	ID         uuid.UUID          `json:"id"`
	ClientName string             `json:"client_name"`
	Redirect   connectionRedirect `json:"redirect"`
	Scopes     []string           `json:"scopes"`
	CreatedAt  time.Time          `json:"created_at"`
	ExpiresAt  time.Time          `json:"expires_at"`
	LastUsedAt *time.Time         `json:"last_used_at"`
}

func viewOfGrant(g connection.Grant) connectionView {
	red := g.Redirect() // where this connection returns, not the app's first address
	return connectionView{
		ID: g.ID, ClientName: clientName(g.Client),
		Redirect:  connectionRedirect{Kind: string(red.Kind), Host: red.Host},
		Scopes:    g.Scopes,
		CreatedAt: g.CreatedAt, ExpiresAt: g.ExpiresAt, LastUsedAt: g.LastUsedAt,
	}
}

// revokedCount is the answer of a delete of many: how many went.
type revokedCount struct {
	Revoked int64 `json:"revoked"`
}

// GET /api/v1/me/connections
func (s *Server) handleListMyConnections(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	a := authmw.GetActor(r)
	grants, err := s.connections.ListForUser(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]connectionView, len(grants)) // [] and not null: "no connections" is an answer
	for i, g := range grants {
		out[i] = viewOfGrant(g)
	}
	JSON(w, http.StatusOK, out)
}

// DELETE /api/v1/me/connections/{id}
//
// Somebody else's connection is not found, the answer for one that was never
// there, so an id tells nobody anything.
func (s *Server) handleDeleteMyConnection(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	a := authmw.GetActor(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	if err := s.connections.RevokeOne(r.Context(), a.UserID, a.UserID, id, connection.ReasonOwner); err != nil {
		connectionNotFoundOr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/me/connections
func (s *Server) handleDeleteMyConnections(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	a := authmw.GetActor(r)
	n, err := s.connections.RevokeAllForUser(r.Context(), a.UserID, a.UserID, connection.ReasonOwner)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, revokedCount{Revoked: n})
}

// connectionsWired reports whether the Server has the connection service, and
// answers a plain 500 when it has not. Production always wires it; a Server
// built without it answers the connection routes rather than panicking.
func (s *Server) connectionsWired(w http.ResponseWriter) bool {
	if s.connections == nil {
		handleError(w, errors.New("the server has no connection service"))
		return false
	}
	return true
}

// connectionNotFoundOr answers connection.ErrNotFound with 404 and anything else
// as a fault.
func connectionNotFoundOr(w http.ResponseWriter, err error) {
	if errors.Is(err, connection.ErrNotFound) {
		Error(w, http.StatusNotFound, "not_found", "connection not found")
		return
	}
	handleError(w, err)
}
