package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// POST /api/v1/me/sessions/revoke: sign out everywhere.
//
// Ends every session the caller's account holds, this one included, by the
// account's security epoch as well as by delete (with or without the box), and
// expires the caller's cookie as handleLogout does. API keys and OAuth clients
// are credentials of their own and are not touched: a person who signs out of
// every browser has not asked for their scripts to stop.
//
// MCP connections are the box on the page, "Also disconnect connected apps":
// {"disconnect_apps": true}. An empty body, or false, leaves them. With it the
// connections, their unspent approvals and the sessions end in ONE transaction
// under the account's row (connection.Service.EndSessionsAndConnections), so an
// approval in flight is either waited for and deleted or finds its session
// gone: nothing can be connected from a session this ends. If that transaction
// fails nothing ends, sessions included, and the answer is
// 500 apps_not_disconnected: a person is never told "signed out everywhere"
// while an assistant still works as them.
//
// It asks for no fresh proof: a session that cannot prove itself any more
// must still be able to leave, and the worst this does is sign its own owner
// out.
//
// The routes put it behind DenyMachineCredentials and RequireMFA, so the actor
// is a fully signed-in session.
func (s *Server) handleRevokeMySessions(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	var body struct {
		DisconnectApps bool `json:"disconnect_apps"`
	}
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	// Detached: a client that hangs up after sending this has still asked for
	// the sessions to end, and leaving some alive is the failure that matters.
	ctx := context.WithoutCancel(r.Context())
	if body.DisconnectApps {
		// Whether or not connections are switched on: switching them off keeps
		// the ones that exist, and this is how a person ends them.
		if _, err := s.endSessionsAndConnections(ctx, &a.UserID, a.UserID, connection.ReasonOwnerSignOut, nil); err != nil {
			slog.ErrorContext(r.Context(), "disconnecting apps and signing out everywhere failed", "error", err)
			Error(w, http.StatusInternalServerError, "apps_not_disconnected",
				"Your connected apps could not be disconnected, so nothing was signed out. Try again.")
			return
		}
	} else if err := s.sessions.EndForUser(ctx, a.UserID); err != nil {
		// By the epoch as well as by delete, like the box: a session a request
		// in flight re-mints afterwards (a passkey sign-in step needs no fresh
		// proof) would otherwise survive the sign-out.
		handleError(w, err)
		return
	}
	if s.auditStore != nil {
		s.writeAudit(r.Context(), audit.Entry{
			ID: uuid.New(), ActorID: &a.UserID, EntityType: "user", EntityID: a.UserID,
			Action: "sessions_revoked_by_owner", CreatedAt: time.Now(),
		})
	}
	// The row is already gone, so the cookie names nothing; expiring it spares
	// the browser a pointless 401 on its next request.
	//
	// A failure here is logged, not answered: the server rows are gone and the
	// 204 is true, so the worst a failed expiry leaves is a dead cookie.
	session, err := s.sessions.Get(r, auth.SessionName)
	if err != nil {
		slog.WarnContext(r.Context(), "reading the session cookie to expire it after sign-out everywhere failed", "error", err)
	}
	if session != nil {
		session.Options = &sessions.Options{MaxAge: -1}
		if err := session.Save(r, w); err != nil {
			slog.WarnContext(r.Context(), "expiring the session cookie after sign-out everywhere failed", "error", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// endSessionsAndConnections ends every session and every MCP connection of the
// account in one transaction (connection.Service.EndSessionsAndConnections),
// and returns the account's new security epoch. A Server built without the
// connection service (production always wires it) cannot, and says so: the
// caller answers as for a failed transaction rather than over an unknown.
func (s *Server) endSessionsAndConnections(ctx context.Context, actorID *uuid.UUID, userID uuid.UUID, reason string, from *int64) (int64, error) {
	if s.connections == nil {
		return 0, errors.New("the server has no connection service")
	}
	ended, err := s.connections.EndSessionsAndConnections(ctx, actorID, userID, reason, from)
	return ended.Epoch, err
}
