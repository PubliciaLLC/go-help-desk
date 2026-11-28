package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// POST /api/v1/me/sessions/revoke: sign out everywhere.
//
// Ends every session the caller's account holds, this one included (R-15), and
// expires the caller's cookie as handleLogout does. API keys and OAuth clients
// are credentials of their own and are not touched: a person who signs out of
// every browser has not asked for their scripts to stop.
//
// It takes no body, so it does not read one: the SPA sends none and the HTTP
// client drops the Content-Type with it. It asks for no fresh proof either: a
// session that cannot prove itself any more must still be able to leave, and
// the worst this does is sign its own owner out.
//
// The routes put it behind DenyMachineCredentials and RequireMFA, so the actor
// is a fully signed-in session.
func (s *Server) handleRevokeMySessions(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	// Detached: a client that hangs up after sending this has still asked for
	// the sessions to end, and leaving some alive is the failure that matters.
	ctx := context.WithoutCancel(r.Context())
	if err := s.sessions.DeleteForUser(ctx, a.UserID); err != nil {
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
