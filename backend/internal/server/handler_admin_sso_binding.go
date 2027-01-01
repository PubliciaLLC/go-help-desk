package server

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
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
// changes how someone signs in. A link at a provider that is not in use asks
// more: the local proof that clearing all of that provider's links asks
// (authmw.LocalProofOrRefuse). Audited by the service as sso_binding_cleared.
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
	target, err := s.users.GetByIDAdmin(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	elsewhere, err := s.linkedElsewhere(r.Context(), target)
	if err != nil {
		handleError(w, err)
		return
	}
	if elsewhere && !authmw.LocalProofOrRefuse(w, r, time.Now) {
		return
	}
	if _, err := s.users.ClearSSOBinding(r.Context(), id, &actor.UserID); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// linkedElsewhere reports whether u holds a link at a provider that is not in
// use. "In use" is what clearSSOLinks refuses to clear: the loaded SAML
// provider, and OIDC's saved issuer or loaded one. With SAML not loaded no SAML
// link counts as in use.
func (s *Server) linkedElsewhere(ctx context.Context, u user.User) (bool, error) {
	if u.SAMLSubject != "" && u.SAMLProvider != s.samlProviderNow() {
		return true, nil
	}
	if u.OIDCSubject == "" {
		return false, nil
	}
	cfg, err := s.adminSvc.OIDCSettings(ctx)
	if err != nil {
		return false, err
	}
	return u.OIDCProvider != cfg.IssuerURL && u.OIDCProvider != s.oidcProviderNow(), nil
}

// DELETE /api/v1/admin/saml/links?provider=<entity ID>
//
// Unlinks every account linked at a SAML provider that is no longer the one
// configured, so that each next sign-in is a first one. Session only, and it asks
// for a password, passkey or authenticator code every time.
//
// 200 {"cleared", "kept"}: kept names the administrators left linked because they
// have no password (user.Service.ClearSSOLinks). 409 provider_in_use for the
// provider that signs people in now, and provider_unknown while SAML is set up but
// not running, when nobody can say which one that is.
func (s *Server) handleClearSAMLLinks(w http.ResponseWriter, r *http.Request) {
	if !linksProviderNamed(w, r) {
		return
	}
	// Held to the end: no save may bring the provider back meanwhile.
	s.samlReloadMu.Lock()
	defer s.samlReloadMu.Unlock()
	c, err := s.readSAMLSettings(r.Context()) // not "no SAML saved" on a failed read
	if err != nil {
		handleError(w, err)
		return
	}
	s.samlMu.RLock()
	from := s.samlBuiltFrom
	s.samlMu.RUnlock()
	now := s.samlProviderNow()
	saved := c.MetadataURL != "" || c.MetadataXML != ""
	if saved && (now == "" || from.MetadataURL != c.MetadataURL || from.MetadataXML != c.MetadataXML) {
		Error(w, http.StatusConflict, "provider_unknown", "The saved SAML configuration is not running, so the provider in use is not known. Get it running first.")
		return
	}
	s.clearSSOLinks(w, r, "saml", now)
}

// DELETE /api/v1/admin/oidc/links?provider=<issuer>, as for SAML. The provider in
// use is the saved issuer, whether or not OIDC is on or the provider answers.
func (s *Server) handleClearOIDCLinks(w http.ResponseWriter, r *http.Request) {
	if !linksProviderNamed(w, r) {
		return
	}
	s.oidcReloadMu.Lock()
	defer s.oidcReloadMu.Unlock()
	cfg, err := s.adminSvc.OIDCSettings(r.Context())
	if err != nil {
		handleError(w, err) // not "no provider": its links would look unused
		return
	}
	s.clearSSOLinks(w, r, "oidc", cfg.IssuerURL, s.oidcProviderNow())
}

func linksProviderNamed(w http.ResponseWriter, r *http.Request) bool {
	provider := r.URL.Query().Get("provider")
	if !database.StorableText(provider) {
		Error(w, http.StatusBadRequest, "bad_request", "provider must be valid UTF-8 with no NUL character")
		return false
	}
	if provider == "" {
		Error(w, http.StatusBadRequest, "bad_request", "provider is required: the identity provider whose links to clear")
		return false
	}
	return true
}

func (s *Server) clearSSOLinks(w http.ResponseWriter, r *http.Request, protocol string, inUse ...string) {
	provider := r.URL.Query().Get("provider")
	if slices.Contains(inUse, provider) {
		Error(w, http.StatusConflict, "provider_in_use", "This is the identity provider in use. Only links to an earlier one can be cleared together.")
		return
	}
	done, err := s.users.ClearSSOLinks(r.Context(), protocol, provider, actorIDOf(r))
	if err != nil {
		handleError(w, err)
		return
	}
	kept := make([]string, len(done.Kept)) // never null
	for i, u := range done.Kept {
		kept[i] = u.Email
	}
	JSON(w, http.StatusOK, map[string]any{"cleared": done.Cleared, "kept": kept})
}
