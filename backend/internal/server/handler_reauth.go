package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The ways a signed-in person can prove who they are again (C-02), as GET /me
// lists them.
const (
	reauthPassword = "password"
	reauthTOTP     = "totp"
	reauthPasskey  = "passkey"
	reauthSSO      = "sso"
)

// Which provider "sso" means, as GET /me's reauth_sso says it.
const (
	reauthSSOOIDC = "oidc"
	reauthSSOSAML = "saml"
)

// reauthMethods is what this account can use to prove itself right now, in the
// order the dialog offers them, never nil. sso names the provider the dialog
// sends the person to ("oidc" or "saml"), empty when "sso" is not in the list.
// holdsNoFactor says the account holds no authenticator and no passkey at all,
// which GET /me turns into the administrator's "add a backup" notice; it is
// true of a passkey that cannot be used on this server too, because the
// question is what the person holds. It is false when the passkeys could not be
// counted: a notice is not worth showing on a guess.
//
// "sso" is listed only where an SSO sign-in would be accepted for the account,
// the test the callbacks apply: the provider the account is linked at is up, and with "Require SAML for
// staff and users" on, a role other than administrator may use SAML and not
// OIDC. With both usable SAML is the one named: it is the provider an
// administrator can require.
func (s *Server) reauthMethods(ctx context.Context, u user.User) (methods []string, sso string, holdsNoFactor bool) {
	methods = []string{}
	samlOn := s.adminSvc.SAMLEnabled(ctx)
	if u.PasswordHash != "" && user.IsLocalAuthAllowed(u, samlOn) {
		methods = append(methods, reauthPassword)
	}
	if u.MFAEnabled {
		methods = append(methods, reauthTOTP)
	}
	var passkeys int64
	counted := true
	if s.passkeyStore != nil {
		n, err := s.passkeyStore.CountForUser(ctx, u.ID)
		if err != nil {
			// Reported at the boundary of a read-only view: the list is then
			// one method short, which is the safe direction, and the backup
			// notice is withheld rather than guessed.
			slog.WarnContext(ctx, "counting passkeys for /me failed", "error", err)
			counted = false
		}
		passkeys = n
	}
	if passkeys > 0 && s.passkeysAvailable() {
		methods = append(methods, reauthPasskey)
	}
	switch {
	// Confirming through SAML rests on the sign-in request reaching the provider
	// as it was sent (samlMayProve).
	case u.SAMLSubject != "" && u.SAMLProvider == s.samlProviderNow() && s.samlMayProve(ctx):
		sso = reauthSSOSAML
	case u.OIDCSubject != "" && s.oidcReachableNow() && u.OIDCProvider == s.oidcProviderNow() && user.MaySignInWithoutSAML(u.Role, samlOn):
		sso = reauthSSOOIDC
	}
	if sso != "" {
		methods = append(methods, reauthSSO)
	}
	return methods, sso, counted && !u.MFAEnabled && passkeys == 0
}

// POST /api/v1/me/reauth
//
// {"password"}: prove who you are again with the password, so the routes that
// make or replace a credential stop asking for a while (C-02). 204, and the
// session is rewritten with ProvedAt now and everything else as it was.
//
// Session only and behind RequireMFA, so a key is refused and a half-signed-in
// session is told to finish signing in first. A wrong password is 400
// invalid_current_password, never 401 (#555), and spends the budget the change
// form spends (verifyOwnPassword): guessing the password from a held session
// is no faster here than there. A password is accepted only where sign-in
// would accept it, and an account with none is told so.
func (s *Server) handleReauth(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	u, err := s.users.GetByID(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	if u.PasswordHash == "" {
		Error(w, http.StatusConflict, "no_password", "this account has no password; confirm it another way")
		return
	}
	samlOn, err := s.adminSvc.ReadSAMLEnabled(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	if !user.IsLocalAuthAllowed(u, samlOn) {
		Error(w, http.StatusForbidden, "password_not_allowed", "a password cannot be used here; confirm with your identity provider")
		return
	}
	if _, ok := s.verifyOwnPassword(w, r, a.UserID, u.Email, body.Password); !ok {
		return
	}

	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, ok := session.Values[auth.SessionDataKey].(auth.SessionData)
	if !ok {
		// An actor exists, so the payload decoded a moment ago; if it does not
		// now, rewriting an empty one would sign the person out.
		Error(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	sd.ProvedAt, sd.ProvedBySSO = time.Now(), false
	if err := s.writeSession(w, r, sd); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
