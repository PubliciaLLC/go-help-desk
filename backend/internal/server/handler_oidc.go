package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"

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

	// Every refusal below is one WARN line with its code and, when there is
	// something to say, a short reason: the first place an operator looks when
	// someone could not sign in. Nothing about the person is in it, and nothing
	// the other side chose is in it uncapped (capLogText). A fault of our own is
	// one ERROR line instead (failInternal), never both.
	refused := func(code string, attrs ...any) {
		slog.Warn("OIDC sign-in refused", append([]any{"code", code}, attrs...)...)
	}

	sd, ok := session.Values[auth.SessionDataKey].(auth.SessionData)

	if !ok {
		refused("invalid_session")
		loginRefused(w, r, "invalid_session")
		return
	}

	// An absent state parameter can never equal the non-empty session state, so
	// this one check covers a missing, stale and mismatched state alike.
	if sd.OIDCState == "" || r.URL.Query().Get("state") != sd.OIDCState {
		refused("invalid_state")
		loginRefused(w, r, "invalid_state")
		return
	}

	// The state is now spent: one authorization request, one callback. end drops
	// it from the session before reporting the failure, so a state left behind by
	// a failed callback cannot be completed later with another code.
	end := func(code string) {
		sd.ReauthRequested = false
		sd.OIDCState = ""
		sd.OIDCNonce = ""
		sd.OIDCCodeVerifier = ""
		if err := s.writeSession(w, r, sd); err != nil {
			slog.Error("clearing spent OIDC state", "error", err)
		}
		loginRefused(w, r, code)
	}

	// fail refuses the sign-in: logs it once and ends it. attrs are the line's
	// other attributes, usually a "reason".
	fail := func(code string, attrs ...any) {
		refused(code, attrs...)
		end(code)
	}

	// failInternal ends a sign-in on a fault of ours: one ERROR line, no WARN.
	failInternal := func(err error) {
		slog.Error("OIDC sign-in failed", "error", capLogText(err.Error()))
		end("internal_error")
	}

	// The authorization response names the issuer that sent it (RFC 9207) when
	// the provider supports that; it has to be the one this login was started
	// with, or the code in it is another provider's.
	if iss := r.URL.Query().Get("iss"); iss != "" && iss != provider.Issuer {
		fail("invalid_id_token", "reason", "the authorization response names another issuer")
		return
	}

	// The IdP reports a refusal (access_denied, consent_required, …) by
	// redirecting back with an error instead of a code.
	if idpErr := r.URL.Query().Get("error"); idpErr != "" {
		// The IdP's text is logged, not echoed, and cut: everything in the query
		// string is attacker-controlled, and anyone can start a sign-in to get a
		// state that gets this far.
		reason := capLogText(idpErr)
		if desc := r.URL.Query().Get("error_description"); desc != "" {
			reason += ": " + capLogText(desc)
		}
		fail("idp_error", "reason", reason)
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
		// The token endpoint answered with an error status. A code it will not
		// exchange (tampered, used, or another client's) is the provider
		// refusing, and anyone can cause it: a refusal, at WARN, and the person
		// is told so. Anything else (a wrong or expired client secret, a token
		// endpoint that is down) stops every sign-in and nobody outside can
		// cause it: one ERROR line for an operator. Only the provider's error
		// code (cut) and the HTTP status are logged: the error's text holds the
		// whole response body.
		var refusal *oauth2.RetrieveError
		if errors.As(err, &refusal) {
			if refusal.ErrorCode == "invalid_grant" {
				fail("code_rejected", "reason", "the token endpoint refused the code: invalid_grant")
				return
			}
			slog.Error("OIDC sign-in failed",
				"error", "the token endpoint refused the code: "+capLogText(refusal.ErrorCode),
				"status", refusal.Response.StatusCode)
			end("internal_error")
			return
		}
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
		// The reason is go-oidc's or ours: it names an issuer, an audience or an
		// expiry, never a claim about the person. A nonce mismatch reads as its
		// own reason: unlike a malformed or expired token it means a token valid
		// for something else was presented here.
		fail("invalid_id_token", "reason", capLogText(err.Error()))
		return
	}

	var claims auth.OIDCClaims

	if err := idToken.Claims(&claims); err != nil {
		failInternal(err)
		return
	}

	// A token holding a claim the help desk cannot store is a token it cannot
	// use. Decided here, with the signature and nonce checks above, so nothing
	// is looked up or written for it on any path below.
	if !storableClaims(claims) {
		fail("invalid_id_token", "reason", "a claim cannot be stored")
		return
	}

	// A sign-in that was started as a re-authentication is only worth anything
	// if the provider says it asked the person just now (C-02). Decided before
	// anything is provisioned or replaced: a refusal leaves the session the
	// person already holds as it was.
	if sd.ReauthRequested {
		code, err := reauthRefusal(r.Context(), sd.UserID, claims.AuthenticatedAt(), time.Now(), func(ctx context.Context) (user.User, error) {
			return s.users.GetByOIDCSubject(ctx, claims.Subject)
		})
		if err != nil {
			failInternal(err)
			return
		}
		if code != "" {
			fail(code)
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

	// The allowed-domain list applies to every federated login, and SAML asks it
	// of every one too (UpsertSAMLUser). The address the token carried is judged
	// here, which is what covers a subject that is new; the list goes to the
	// upsert as well, which judges a known subject by the address it will hold
	// (the stored one, when the token vouches for none).
	domains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		failInternal(err)
		return
	}
	// The account the subject is bound to, if any: an administrator exempted from
	// the list passes it (user.AdmitsDomain), and the Require SAML check below
	// reuses the same read. No account is the zero User, and is judged like a
	// new person. A blank subject finds nothing and is reported below.
	known, err := s.users.GetByOIDCSubject(r.Context(), claims.Subject)
	switch {
	case err == nil:
	case errors.Is(err, user.ErrNotFound):
		known = user.User{}
	default:
		failInternal(err)
		return
	}
	if email != "" && !user.AdmitsDomain(known, email, domains) {
		fail("domain_not_allowed")
		return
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
		fail("invalid_id_token", "reason", "the token has no subject")
		return
	}

	// "Require SAML for staff and users" covers OIDC as it covers passwords.
	// Decided before UpsertOIDCUser, which would provision a new account or
	// bind this subject to an existing local one, for a sign-in that is then
	// refused. Only a subject already bound to an administrator passes: a new
	// account is a plain user, and an unknown subject is never adopted onto an
	// administrator (linkRefusal), so anything else could not get through.
	// A disabled administrator passes this and is refused by the upsert.
	samlOn, err := s.adminSvc.ReadSAMLEnabled(r.Context())
	if err != nil {
		failInternal(err)
		return
	}
	if samlOn {
		role := user.RoleUser
		if known.ID != uuid.Nil {
			role = known.Role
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
		domains,
	)

	if err != nil {
		// The table is shared with the SAML ACS (ssoRefusalCode). No reason is
		// logged: the code says which, and the error's text can carry the address.
		if code, ok := ssoRefusalCode(err, "invalid_id_token"); ok {
			fail(code)
		} else {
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
	// Two things say a factor was proved: amr's literal mfa, and what the
	// profile the administrator chose adds (the REFEDS acr, two kinds of method
	// in amr). Neither makes the sign-in passkey-grade but fido or hwk.
	factorProved := claims.AssertedMFAUnder(s.adminSvc.OIDCMFAProfile(r.Context()))
	// What an administrator setting this up needs to see: which values the
	// provider sent and whether they counted. Method names, not a person, so no
	// email and no subject; DEBUG because it runs on every sign-in.
	acr, amr := claims.MFAValuesForLog()
	slog.DebugContext(r.Context(), "OIDC sign-in authentication context",
		"acr", acr, "amr", amr, "factor_proved", factorProved)
	to, err := s.signInSSO(w, r, u, factorProved, claims.AssertedPasskey(), claims.AuthenticatedAt())
	if err != nil {
		failInternal(err)
		return
	}

	http.Redirect(w, r, to, http.StatusSeeOther)
}

// samlRequiredRefused turns away an OIDC sign-in that Require SAML does not
// allow. It is the one refusal line, with the role and a short hash of the
// subject (never the email address) beside the code: enough for an operator
// asked "why was I bounced?" to find it, and to match it against the identity
// provider's own sign-in log.
func samlRequiredRefused(fail func(string, ...any), subject string, role user.Role) {
	sum := sha256.Sum256([]byte(strings.TrimSpace(subject)))
	fail("saml_required", "role", string(role), "subject_sha256", hex.EncodeToString(sum[:6]))
}
