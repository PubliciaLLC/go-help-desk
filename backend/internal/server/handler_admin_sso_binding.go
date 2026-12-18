package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// DELETE /api/v1/admin/users/{id}/sso-binding
//
// Clears the account's SAML and OIDC subjects, so that its next sign-in through
// either provider links it by address again (DESIGN: SSO, who may be linked).
// This is the one way out for an account bound to the wrong identity or to the
// provider the organisation has left: a sign-in never takes a bound account from
// one provider to the other (owner decision 7), and an identity provider is not
// who decides that.
//
// Session only (a key that could clear a binding could hand an account to
// whoever signs in next) and it asks for a fresh proof, like every route that
// changes how someone signs in. Audited by the service as sso_binding_cleared.
// 204 whether or not a subject was there; 404 for an account that does not exist
// or is deleted; 400 for an administrator whose only way in is the binding.
func (s *Server) handleAdminClearSSOBinding(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid user ID")
		return
	}
	actor := authmw.GetActor(r)
	if actor == nil || actor.UserID == uuid.Nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "sign in first")
		return
	}
	if _, err := s.users.ClearSSOBinding(r.Context(), id, &actor.UserID); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
