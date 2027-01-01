package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// samlRelinkKey is where a parked SAML relink (user.PendingSAMLRelink, as JSON)
// lives: its own key in the browser's session, not a field of
// auth.SessionData. Every sign-in writer builds SessionData afresh, so a field
// would have to be carried by hand through each of them, while a separate Values
// key survives every re-mint untouched (the session store round-trips the whole
// map). A string, so gob needs nothing registered for it.
const samlRelinkKey = "saml_relink"

// parkSAMLRelink holds p in a new pre-login session for this browser: nobody is
// signed in, and the session the browser held (any account's) is replaced, as a
// successful SAML sign-in replaces it. That reset is what guarantees the only
// way from here to a signed-in session is a new sign-in, which is the point.
func (s *Server) parkSAMLRelink(w http.ResponseWriter, r *http.Request, p user.PendingSAMLRelink) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	session, _ := s.sessions.Get(r, auth.SessionName)
	session.Values[samlRelinkKey] = string(raw)
	return s.mintSession(w, r, session, auth.SessionData{})
}

// POST /api/v1/auth/saml/relink
//
// The last step of a SAML relink an administrator with a password confirms with
// it (DESIGN: SAML, step 2): the browser has signed in locally, by the ordinary
// form, as the account the parked NameID belongs to. The password and the second
// step were checked by that sign-in, with its budgets; there is no password
// field here, so there is no second place to guess one.
//
// Takes no body. 204; 409 saml_relink_not_pending (nothing parked, expired, or
// the account changed since); 403 saml_relink_wrong_account; 403
// saml_relink_needs_password (the session did not prove itself locally);
// 403 domain_not_allowed; 403 mfa_required while the sign-in still owes a step
// (the parked value is not spent then; RequireMFA answers before this runs).
func (s *Server) handleSAMLRelink(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	raw, _ := session.Values[samlRelinkKey].(string)
	if raw == "" {
		Error(w, http.StatusConflict, "saml_relink_not_pending", "there is no single sign-on identity waiting to be linked")
		return
	}

	// Single use, whatever the outcome: spent before anything is decided.
	delete(session.Values, samlRelinkKey)
	if err := s.writeSession(w, r, sd); err != nil {
		handleError(w, err)
		return
	}

	var p user.PendingSAMLRelink
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		Error(w, http.StatusConflict, "saml_relink_not_pending", "there is no single sign-on identity waiting to be linked")
		return
	}
	// Stated where the write happens: only a sign-in made with this help desk's
	// own credentials confirms a new identity, so a later change to the session
	// lifecycle cannot quietly turn a single sign-on session into a proof.
	if a == nil || !auth.ProvedLocally(sd) {
		Error(w, http.StatusForbidden, "saml_relink_needs_password", "confirm with your help desk password to link a single sign-on identity")
		return
	}

	allowedDomains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	_, err = s.users.ConfirmSAMLRelink(r.Context(), p, sd.UserID, time.Now(), allowedDomains)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, user.ErrSAMLRelinkWrongAccount):
		Error(w, http.StatusForbidden, "saml_relink_wrong_account", "you signed in as a different account from the one your identity provider named")
	case errors.Is(err, user.ErrSAMLRelinkStale):
		Error(w, http.StatusConflict, "saml_relink_not_pending", "the single sign-on identity to link has expired or changed")
	case errors.Is(err, user.ErrDomainNotAllowed):
		Error(w, http.StatusForbidden, "domain_not_allowed", "this email domain is not allowed to sign in")
	default:
		handleError(w, err)
	}
}

// promptSAMLRelink answers a SAML sign-in that stopped at
// user.ErrSAMLRelinkNeedsProof: u is the account the address matched. Nothing
// was written to it and nobody is signed in; the new NameID is parked and the
// browser is sent to the sign-in page to confirm it.
func (s *Server) promptSAMLRelink(w http.ResponseWriter, r *http.Request, u user.User, provider, nameID, displayName string) {
	p := user.PendingSAMLRelink{
		UserID: u.ID, Provider: provider, OldSubject: u.SAMLSubject, NewSubject: nameID, DisplayName: displayName,
		Until: time.Now().Add(auth.SAMLRelinkWindow),
	}
	if err := s.parkSAMLRelink(w, r, p); err != nil {
		ssoFault(w, r, "SAML", err)
		return
	}
	slog.InfoContext(r.Context(), "SAML relink waits for the administrator's password", "user_id", u.ID)
	http.Redirect(w, r, "/login?sso_step=saml_relink", http.StatusSeeOther)
}
