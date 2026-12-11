package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {

	s.oidcMu.RLock()
	provider := s.oidcProvider
	s.oidcMu.RUnlock()

	if provider == nil {
		Error(w,
			http.StatusServiceUnavailable,
			"oidc_not_configured",
			"OIDC is not configured")
		return
	}

	state := uuid.New().String()

	// Add the state to whatever session the visitor already has. This endpoint
	// is an unauthenticated GET with no CSRF protection, so replacing the whole
	// session here would let any page log a visitor out with an <img> tag.
	// The decode error is ignored deliberately: CookieStore.Get always returns
	// a usable session, and an undecodable cookie simply carries no data.
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	// ?reauth=1 makes this a re-authentication (C-02): the provider is asked to
	// prompt, and the callback holds it to a fresh auth_time. The flag is set
	// either way, so an ordinary login never inherits an earlier request's.
	reauth := r.URL.Query().Get("reauth") == "1"
	req := provider.AuthorizationURL(state)
	if reauth {
		req = provider.AuthorizationURLForReauth(state)
	}

	sd.ReauthRequested = reauth
	sd.OIDCState = state
	sd.OIDCNonce = req.Nonce
	sd.OIDCCodeVerifier = req.Verifier

	if err := s.writeSession(w, r, sd); err != nil {
		handleError(w, err)
		return
	}

	http.Redirect(w, r, req.URL, http.StatusFound)
}

// storableClaims reports whether every claim the callback may look up or write can
// be held by Postgres: the subject, and the four the display name is chosen from.
// The address is not one of them: it has its own refusal (invalid_email), and an
// account that already exists keeps its stored address when the claim is unusable
// (#389).
func storableClaims(c auth.OIDCClaims) bool {
	for _, v := range []string{c.Subject, c.Name, c.PreferredUsername, c.GivenName, c.FamilyName} {
		if !database.StorableText(v) {
			return false
		}
	}
	return true
}

// loginRefused sends a browser that came back from the identity provider to
// the login page with one of our own fixed codes, never anything from the
// request. The page turns the code into text; JSON here was shown raw (#401).
func loginRefused(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, "/login?error="+url.QueryEscape(code), http.StatusSeeOther)
}

func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {

	s.oidcMu.RLock()
	provider := s.oidcProvider
	s.oidcMu.RUnlock()

	if provider == nil {
		Error(w,
			http.StatusServiceUnavailable,
			"oidc_not_configured",
			"OIDC is not configured")
		return
	}

	session, err := s.sessions.Get(r, auth.SessionName)
	if err != nil {
		handleError(w, err)
		return
	}

	sd, ok := session.Values[auth.SessionDataKey].(auth.SessionData)

	if !ok {
		loginRefused(w, r, "invalid_session")
		return
	}

	// An absent state parameter can never equal the non-empty session state, so
	// this one check covers a missing, stale and mismatched state alike.
	if sd.OIDCState == "" || r.URL.Query().Get("state") != sd.OIDCState {
		loginRefused(w, r, "invalid_state")
		return
	}

	// The state is now spent: one authorization request, one callback. fail
	// drops it from the session before reporting the failure, so a state left
	// behind by a failed callback cannot be completed later with another code.
	fail := func(code string) {
		sd.ReauthRequested = false
		sd.OIDCState = ""
		sd.OIDCNonce = ""
		sd.OIDCCodeVerifier = ""
		if err := s.writeSession(w, r, sd); err != nil {
			slog.Error("clearing spent OIDC state", "error", err)
		}
		loginRefused(w, r, code)
	}

	failInternal := func(err error) {
		slog.Error("OIDC callback failed", "error", err)
		fail("internal_error")
	}

	// The IdP reports a refusal (access_denied, consent_required, …) by
	// redirecting back with an error instead of a code.
	if idpErr := r.URL.Query().Get("error"); idpErr != "" {
		// The IdP's text is logged, not echoed: everything in the query string
		// is attacker-controlled.
		slog.Warn("OIDC provider returned an error",
			"error", idpErr,
			"description", r.URL.Query().Get("error_description"))
		fail("idp_error")
		return
	}

	code := r.URL.Query().Get("code")

	if code == "" {
		fail("missing_code")
		return
	}

	token, err := provider.Exchange(
		r.Context(),
		code,
		sd.OIDCCodeVerifier,
	)

	if err != nil {
		failInternal(err)
		return
	}

	rawIDToken, ok := token.Extra("id_token").(string)

	if !ok {
		fail("missing_id_token")
		return
	}

	idToken, err := provider.VerifyIDToken(
		r.Context(),
		rawIDToken,
		sd.OIDCNonce,
	)

	if err != nil {
		// A nonce mismatch is logged distinctly: unlike a malformed or expired
		// token it means a token valid for something else was presented here.
		if errors.Is(err, auth.ErrNonceMismatch) {
			slog.Warn("OIDC id token nonce mismatch")
		}
		fail("invalid_id_token")
		return
	}

	var claims auth.OIDCClaims

	if err := idToken.Claims(&claims); err != nil {
		failInternal(err)
		return
	}

	// A token holding a claim the help desk cannot store is a token it cannot
	// use. Decided here, with the signature and nonce checks above, so nothing
	// is looked up or written for it on any path below (J1).
	if !storableClaims(claims) {
		fail("invalid_id_token")
		return
	}

	// A sign-in that was started as a re-authentication is only worth anything
	// if the provider says it asked the person just now (C-02). Decided before
	// anything is provisioned or replaced: a refusal leaves the session the
	// person already holds as it was.
	if sd.ReauthRequested && !auth.SSOFresh(claims.AuthenticatedAt(), time.Now()) {
		fail("reauth_not_proved")
		return
	}
	// ...and it has to be the same person. "Confirm it's you" answered by a
	// different provider account must not swap this tab's identity: it is
	// refused, with the session kept, before UpsertOIDCUser could provision or
	// adopt anything for the other account. An account is known by its bound
	// subject; a subject nobody holds would be provisioned, so it is another
	// account too.
	if sd.ReauthRequested && sd.UserID != uuid.Nil {
		known, err := s.users.GetByOIDCSubject(r.Context(), claims.Subject)
		switch {
		case errors.Is(err, user.ErrNotFound):
			fail("reauth_wrong_account")
			return
		case err != nil:
			failInternal(err)
			return
		case known.ID != sd.UserID:
			fail("reauth_wrong_account")
			return
		}
	}

	// Not normalised here: ValidateEmail does that.
	email := strings.TrimSpace(claims.Email)

	// An unverified address proves nothing about who owns it, so it must not be
	// used to adopt an existing account or to provision a new one. Dropping it
	// here keeps an already-federated identity (matched on the "sub" claim)
	// logging in with its stored address untouched; a first-time login with an
	// unverified address has nothing left to go on and is refused below.
	if !claims.EmailVerified {
		email = ""
	}

	// The allowed-domain list applies to every federated login, as it does for
	// SAML JIT provisioning.
	if email != "" {
		domains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
		if err != nil {
			failInternal(err)
			return
		}
		if !user.IsEmailDomainAllowed(email, domains) {
			fail("domain_not_allowed")
			return
		}
	}

	// Same fallback chain as the SAML ACS handler, ending at the email address.
	// An IdP that releases no name claim at all is a configuration mistake, but
	// it is the operator's mistake to discover — before this chain existed the
	// login died in provisioning as "display name is required" and surfaced as
	// a 500, which reads like a server fault rather than a missing profile scope.
	name := firstNonEmpty(
		claims.Name,
		claims.PreferredUsername,
		strings.Join([]string{claims.GivenName, claims.FamilyName}, " "),
		email,
	)

	// A blank subject binds to nothing. It is reported as the malformed token
	// it is, before the Require SAML check below can mislabel it.
	if strings.TrimSpace(claims.Subject) == "" {
		fail("invalid_id_token")
		return
	}

	// "Require SAML for staff and users" covers OIDC as it covers passwords.
	// Decided before UpsertOIDCUser, which would provision a new account or
	// bind this subject to an existing local one, for a sign-in that is then
	// refused. Only a subject already bound to an administrator passes: a new
	// account is a plain user, and an unknown subject is never adopted onto an
	// administrator (canAdoptByEmail), so anything else could not get through.
	// A disabled administrator passes this and is refused by the upsert.
	samlOn, err := s.adminSvc.ReadSAMLEnabled(r.Context())
	if err != nil {
		failInternal(err)
		return
	}
	if samlOn {
		role := user.RoleUser
		if known, err := s.users.GetByOIDCSubject(r.Context(), claims.Subject); err == nil {
			role = known.Role
		} else if !errors.Is(err, user.ErrNotFound) {
			failInternal(err)
			return
		}
		if !user.MaySignInWithoutSAML(role, samlOn) {
			samlRequiredRefused(fail, claims.Subject, role)
			return
		}
	}

	u, err := s.users.UpsertOIDCUser(
		r.Context(),
		claims.Subject,
		email,
		name,
	)

	if err != nil {
		switch {
		case errors.Is(err, user.ErrUserDisabled):
			fail("account_disabled")
		case errors.Is(err, user.ErrAccountLinkRefused):
			fail("account_link_refused")
		case errors.Is(err, user.ErrSubjectRequired):
			fail("invalid_id_token")
		case errors.Is(err, user.ErrEmailRequired):
			fail("email_not_verified")
		case errors.Is(err, user.ErrValidation):
			// The name claims are refused when the token is read (storableClaims),
			// so a validation refusal here is the address.
			fail("invalid_email")
		case errors.Is(err, user.ErrDomainNotAllowed):
			fail("domain_not_allowed")
		case errors.Is(err, user.ErrEmailTaken):
			// Somebody else here already holds the address the identity
			// provider sends. That is an administrator's problem to resolve,
			// not a fault, and it used to be reported as an internal error on
			// every sign-in attempt.
			fail("email_taken")
		default:
			failInternal(err)
		}
		return
	}

	// The row that is about to be signed in, asked again. The check above read
	// the role some statements ago; an administrator demoted in between would
	// otherwise sign in once more as the staff account they now are. Cheap, and
	// it makes the decision about the account that actually gets the session.
	// (Not reachable by a test without a hook between the two statements; the
	// demotion test covers the pre-check on the next sign-in.)
	if !user.MaySignInWithoutSAML(u.Role, samlOn) {
		samlRequiredRefused(fail, claims.Subject, u.Role)
		return
	}
	// email is empty unless the provider verified it and the domain list
	// admits it (the checks above), so only a verified address converts.
	s.convertCopies(r.Context(), u.ID, email, ticket.ConvertedByOIDC)

	// Built fresh, as the SAML handler does. The session loaded above belongs
	// to whatever this browser did before the redirect, and the login start
	// keeps it on purpose; copying it forward would carry that sign-in's
	// MustChangePassword, staged factor and pending-MFA deadline onto the
	// identity the provider vouched for.
	// Counts as MFA, except for a role that must use a passkey and was not
	// given a passkey-grade assertion (#616c): see signInSSO.
	to, err := s.signInSSO(w, r, u, claims.AssertedMFA(), claims.AssertedPasskey(), claims.AuthenticatedAt())
	if err != nil {
		failInternal(err)
		return
	}

	http.Redirect(w, r, to, http.StatusSeeOther)
}

// samlRequiredRefused turns away an OIDC sign-in that Require SAML does not
// allow. It logs why, so an operator asked "why was I bounced?" can find the
// line: the role and a short hash of the subject, never the email address. The
// hash is enough to match against the identity provider's own sign-in log.
func samlRequiredRefused(fail func(string), subject string, role user.Role) {
	sum := sha256.Sum256([]byte(strings.TrimSpace(subject)))
	slog.Info("OIDC sign-in refused: SAML is required for this role",
		"role", string(role),
		"subject_sha256", hex.EncodeToString(sum[:6]))
	fail("saml_required")
}
