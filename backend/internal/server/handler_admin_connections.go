package server

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The administrator's view of every connection: Admin -> System ->
// Authentication -> AI assistants (MCP), and a person's page under Users.
//
// Session only (adminRouter says so, route by route): a key that could list
// them would map who has connected what, and one that could end them could end
// connections its own operator relies on. No delete asks for a fresh proof:
// it only takes access away. Each is audited, with the administrator as the actor, in the transaction that
// deletes (connection.Service).

// adminConnectionView is a connection as an administrator reads it: the person's
// list plus the app (its id for the org-wide delete, and what it called itself)
// and, on the org-wide list, who holds it.
type adminConnectionView struct {
	connectionView
	AppID           uuid.UUID        `json:"app_id"`
	SoftwareID      *string          `json:"software_id"`
	SoftwareVersion *string          `json:"software_version"`
	Owner           *connectionOwner `json:"owner,omitempty"`
}

type connectionOwner struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	Role        string    `json:"role"`
}

func adminViewOf(g connection.Grant) adminConnectionView {
	return adminConnectionView{
		connectionView: viewOfGrant(g), AppID: g.Client.ID,
		SoftwareID: g.Client.SoftwareID, SoftwareVersion: g.Client.SoftwareVersion,
	}
}

// clientQuery reads ?client=, the row id of an app. Absent is nil. Present, it
// must be exactly one value that is an id: an empty one, a repeated one or one
// that is not an id is a 400, never a delete of everything. Any parameter but
// client and the others the route takes is a 400 naming it, so a misspelt
// client (?Client=, ?client_id=) cannot read as "no client".
func clientQuery(w http.ResponseWriter, r *http.Request, others ...string) (*uuid.UUID, bool) {
	q := r.URL.Query()
	for name := range q {
		if name != "client" && !slices.Contains(others, name) {
			Error(w, http.StatusBadRequest, "bad_request", "unknown query parameter: "+name)
			return nil, false
		}
	}
	vals, present := q["client"]
	if !present {
		return nil, true
	}
	var id uuid.UUID
	err := errors.New("client must be given once")
	if len(vals) == 1 {
		id, err = uuid.Parse(vals[0])
	}
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "client must be the id of an app")
		return nil, false
	}
	return &id, true
}

// GET /api/v1/admin/connections?client=<app id>&limit=&offset=
func (s *Server) handleListAllConnections(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	client, ok := clientQuery(w, r, "limit", "offset")
	if !ok {
		return
	}
	limit, offset, err := pageParams(r)
	if err != nil {
		if !refusePaging(w, err) {
			handleError(w, err)
		}
		return
	}
	rows, total, err := s.connections.ListAll(r.Context(), client, limit, offset)
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]adminConnectionView, len(rows))
	for i, g := range rows {
		out[i] = adminViewOf(g.Grant)
		out[i].Owner = &connectionOwner{ID: g.Owner.ID, DisplayName: g.Owner.DisplayName, Email: g.Owner.Email, Role: string(g.Owner.Role)}
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	JSON(w, http.StatusOK, out)
}

// DELETE /api/v1/admin/connections[?client=<app id>]
//
// With an app, everyone's connections to it (one audit entry each, reason
// admin_app); without, every connection there is (one entry for the lot).
func (s *Server) handleDeleteAllConnections(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	client, ok := clientQuery(w, r)
	if !ok {
		return
	}
	actor := authmw.GetActor(r).UserID
	var n int64
	var err error
	if client != nil {
		n, err = s.connections.RevokeAllForClient(r.Context(), actor, *client)
	} else {
		n, err = s.connections.RevokeAll(r.Context(), actor)
	}
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, revokedCount{Revoked: n})
}

// ownerParam reads {id}, a person, and proves they exist: an administrator
// asking after a person who is not there is told so, not given an empty list.
func (s *Server) ownerParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return uuid.Nil, false
	}
	if _, err := s.users.GetByIDAdmin(r.Context(), id); err != nil {
		handleError(w, err)
		return uuid.Nil, false
	}
	return id, true
}

// GET /api/v1/admin/users/{id}/connections
func (s *Server) handleListUserConnections(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	id, ok := s.ownerParam(w, r)
	if !ok {
		return
	}
	grants, err := s.connections.ListForUser(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	out := make([]adminConnectionView, len(grants))
	for i, g := range grants {
		out[i] = adminViewOf(g)
	}
	JSON(w, http.StatusOK, out)
}

// DELETE /api/v1/admin/users/{id}/connections
func (s *Server) handleDeleteUserConnections(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	id, ok := s.ownerParam(w, r)
	if !ok {
		return
	}
	n, err := s.connections.RevokeAllForUser(r.Context(), authmw.GetActor(r).UserID, id, connection.ReasonAdmin)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, revokedCount{Revoked: n})
}

// DELETE /api/v1/admin/users/{id}/connections/{grantId}
//
// The person is part of the delete, so a connection that is somebody else's is
// not found, exactly as one that is not there.
func (s *Server) handleDeleteUserConnection(w http.ResponseWriter, r *http.Request) {
	if !s.connectionsWired(w) {
		return
	}
	id, ok := s.ownerParam(w, r)
	if !ok {
		return
	}
	grant, err := uuid.Parse(chi.URLParam(r, "grantId"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid ID")
		return
	}
	if err := s.connections.RevokeOne(r.Context(), authmw.GetActor(r).UserID, id, grant, connection.ReasonAdmin); err != nil {
		connectionNotFoundOr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
