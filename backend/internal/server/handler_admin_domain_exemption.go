package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// PUT /api/v1/admin/users/{id}/domain-exemption {"exempt": bool}
//
// Exempts an administrator from the allowed-domain list, or ends the exemption.
// The list applies to every SAML and OIDC sign-in; an exempt administrator signs
// in off it (a break-glass account whose address is outside the organisation's
// domains), and nothing else about their sign-in changes (DESIGN: SSO, Domain
// exemption).
//
// Session only (a key that could set it could let an address off the list in)
// and a fresh proof every time: setting widens who can sign in, and clearing can
// strand someone. Never on your own account (409 own_account). 400 for an account
// that is not an administrator, 404 for one that does not exist or is deleted, 204
// for the value it already holds (nothing written, nothing audited).
//
// Setting needs no guard. Clearing runs #300's stranding guard with the list: 400
// when no active administrator would be left able to sign in, 200 {"warning"}
// when this administrator would lose single sign-on, 204 otherwise. The flag and
// its user.domain_exemption_changed entry are one transaction (the store's).
func (s *Server) handleAdminSetDomainExemption(w http.ResponseWriter, r *http.Request) {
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
	var body struct {
		Exempt *bool `json:"exempt"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Exempt == nil {
		Error(w, http.StatusBadRequest, "bad_request", "exempt is required, true or false")
		return
	}
	// Before the guard: it is the account's own to be refused, whatever the list says.
	if id == actor.UserID {
		handleError(w, user.ErrOwnAccount)
		return
	}

	var warning string
	if !*body.Exempt {
		if warning, err = s.clearingExemptionWarning(r, id); err != nil {
			handleError(w, err)
			return
		}
	}
	if err := s.users.SetDomainExemption(r.Context(), id, *body.Exempt, actor.UserID); err != nil {
		handleError(w, err)
		return
	}
	if warning != "" {
		JSON(w, http.StatusOK, map[string]any{"warning": warning})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clearingExemptionWarning is the guard for ending id's exemption: the active
// administrators as they will be afterwards, judged with the stored list and
// what is reachable now. An account that is not a live exempt administrator has
// nothing to guard (the service answers 404, 400 or the no-op). A refusal is
// user.ErrWouldOrphanInstance; the warning names the account when it would lose
// single sign-on.
func (s *Server) clearingExemptionWarning(r *http.Request, id uuid.UUID) (string, error) {
	ctx := r.Context()
	target, err := s.users.GetByIDAdmin(ctx, id)
	if err != nil {
		return "", err
	}
	if target.DeletedAt != nil || target.Role != user.RoleAdmin || !target.DomainExempt {
		return "", nil
	}
	domains, err := s.adminSvc.ReadAllowedEmailDomains(ctx)
	if err != nil {
		return "", err
	}
	if len(domains) == 0 {
		return "", nil
	}
	admins, err := s.users.ListActiveAdmins(ctx)
	if err != nil {
		return "", err
	}
	var after []user.User
	var self *user.User
	for _, u := range admins {
		if u.ID == id {
			u.DomainExempt = false
			c := u
			self = &c
		}
		after = append(after, u)
	}
	if self == nil {
		return "", nil // disabled: not one of the active administrators, so not a way in either
	}
	warning, err := domainListGuard(after, s.samlReachableNow(), s.oidcReachableNow(), domains)
	if err != nil {
		return "", err
	}
	if warning == "" {
		return "", nil
	}
	// Only this account is the subject of the answer: the others the list already
	// excludes are not news of this change.
	return domainExclusionWarning(user.DomainExcludedAdmins([]user.User{*self}, domains)), nil
}
