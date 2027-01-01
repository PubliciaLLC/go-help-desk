// Package middleware provides HTTP middleware for authentication and
// authorization.
package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The two Authorization schemes this server authenticates. APIKeyAuth and
// BearerAuth read them and SessionAuth steps aside for them, so the three
// agree by sharing the constants. Any further middleware that reads an
// Authorization scheme (ConnectionAuth reads Bearer) uses these too.
const (
	apiKeyScheme = "ApiKey "
	bearerScheme = "Bearer "
)

// hasExplicitCredential reports whether the request names a machine credential
// in its Authorization header.
func hasExplicitCredential(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	return strings.HasPrefix(h, apiKeyScheme) || strings.HasPrefix(h, bearerScheme)
}

type contextKey string

const actorKey contextKey = "actor"

// Actor is attached to request context by the auth middleware.
type Actor struct {
	UserID uuid.UUID
	// SessionID is the session row that authenticated this request. Set by
	// SessionAuth only; empty for a machine credential.
	SessionID string
	Role      user.Role
	MFAPassed bool
	// FactorVerified: see auth.SessionData. Never set for machine
	// credentials, which are refused on the factor routes regardless.
	FactorVerified bool
	// PasskeyOwed and PasskeyHeld: see auth.SessionData.
	PasskeyOwed, PasskeyHeld bool
	// MustChangePassword: the account still holds a password someone else
	// chose, handed out by the server console's unlock or set by an
	// administrator's reset (#497). Set only from a
	// session; a machine credential is not signed in with a password.
	MustChangePassword bool
	// PasswordChangeNeedsNoFactor: see auth.SessionData.
	PasswordChangeNeedsNoFactor bool
	// CleanupOnly: see auth.SessionData. Set by SessionAuth and nothing else;
	// a machine credential is never a restricted session.
	CleanupOnly bool
	// ProvedAt: see auth.SessionData. Copied by SessionAuth and nothing else; a
	// machine credential has none, and RequireRecentAuth refuses it by Machine.
	ProvedAt time.Time
	// ProvedBySSO: see auth.SessionData.
	ProvedBySSO bool
	ClientID    string // non-empty for OAuth2 bearer token requests
	Scopes      []string
	// Machine marks an API key or OAuth client — a credential acting on a
	// person's behalf rather than the person themselves.
	//
	// It decides two things. Scopes are enforced only on machine credentials:
	// an empty Scopes slice is otherwise ambiguous, since a session has none
	// because it is unscoped and a credential has none because it was granted
	// none, and those must resolve opposite ways. And the endpoints that change
	// how an account authenticates are refused to machine credentials outright.
	Machine bool

	// APIKeyID is the key that authenticated this request. Zero for sessions
	// and OAuth clients.
	APIKeyID uuid.UUID

	// OAuthClientRowID is the oauth_clients row of the client that authenticated
	// this request: the id the audit trail names a client by. Zero for sessions
	// and API keys. ClientID above stays the client's public id.
	OAuthClientRowID uuid.UUID

	// ConnectionGrantID is the MCP connection (oauth_grants row) whose access
	// token authenticated this request: non-zero for a connection token and for
	// nothing else. It is the connection, not the token, because tokens rotate
	// and the connection is what the person approved and can revoke; the audit
	// trail and the stream cap name the connection. Only ConnectionAuth sets it.
	ConnectionGrantID uuid.UUID
}

// GetActor retrieves the Actor from the request context. Returns nil if not set.
func GetActor(r *http.Request) *Actor {
	v, _ := r.Context().Value(actorKey).(*Actor)
	return v
}

// WithActor returns ctx carrying a as the request's actor. It is for a layer that
// acts for the caller in a narrower role: a copy recipient's request is a user
// role on the ticket, whatever the account's role (P1).
func WithActor(ctx context.Context, a *Actor) context.Context {
	return context.WithValue(ctx, actorKey, a)
}

func setActor(r *http.Request, a *Actor) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), actorKey, a))
}

// LogoutPath is the one route that may reach its handler when the session cannot
// be read (see SessionAuth), so that the handler can expire the cookie.
const LogoutPath = "/api/v1/auth/local/logout"

// SessionAuth reads the session cookie and attaches an Actor to the context.
// Requests without a valid session are passed through unchanged — use
// RequireRole downstream to gate specific endpoints.
//
// A request whose Authorization header names an API key or a bearer token
// never reads the cookie: the credential the caller chose wins, and a
// bad one authenticates nobody rather than falling back to the session. A
// browser tool that adds a key on a page where its user happens to be signed
// in then acts with the key's reach, not the person's whole one. Any other
// scheme is not ours and changes nothing: a reverse proxy doing HTTP Basic
// makes the browser send "Authorization: Basic" on every request, and the
// session must still count.
func SessionAuth(store sessions.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hasExplicitCredential(r) {
				next.ServeHTTP(w, r)
				return
			}
			_, cookieErr := r.Cookie(auth.SessionName)
			session, err := store.Get(r, auth.SessionName)
			slog.Debug("session auth",
				"path", r.URL.Path,
				"cookie_present", cookieErr == nil,
				"store_err", err,
				"is_new", session.IsNew,
			)
			if err != nil {
				// Logout answers this fault itself, so it can still expire the cookie:
				// the person asked to sign out. Nothing else is let through.
				if r.Method == http.MethodPost && r.URL.EscapedPath() == LogoutPath {
					next.ServeHTTP(w, r)
					return
				}
				// A session that cannot be read is a fault, not a signed-out browser:
				// answering it as "no session" would send the person to sign in.
				slog.ErrorContext(r.Context(), "reading the session failed; refusing", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			if session.IsNew {
				next.ServeHTTP(w, r)
				return
			}
			raw, ok := session.Values[auth.SessionDataKey]
			if !ok {
				slog.Debug("session auth: key not found in values")
				next.ServeHTTP(w, r)
				return
			}
			sd, ok := raw.(auth.SessionData)
			if !ok {
				slog.Debug("session auth: type assertion failed", "raw_type", fmt.Sprintf("%T", raw))
				next.ServeHTTP(w, r)
				return
			}

			// A session that holds no user is not a sign-in: it is what GET
			// /oidc/login leaves (the state, nonce and PKCE verifier), and what a
			// passkey sign-in's challenge is kept in. For the ten minutes it
			// lives it answers as no session at all, so the route's own 401 does,
			// and not as an actor with no role, which would be a 403 "insufficient
			// permissions".
			if sd.UserID == uuid.Nil {
				next.ServeHTTP(w, r)
				return
			}

			// A half-signed-in session past its deadline is a session that does
			// not exist: delete the row so the cookie is dead for good, and carry
			// on without an actor so the route's own 401 answers. Every handler
			// that serves a pending session starts from the actor, so none of
			// them sees an expired one.
			if sd.PendingExpired(time.Now()) {
				session.Options = &sessions.Options{MaxAge: -1}
				if err := store.Save(r, w, session); err != nil {
					slog.Warn("session auth: deleting expired pending session", "error", err)
				}
				next.ServeHTTP(w, r)
				return
			}

			next.ServeHTTP(w, setActor(r, &Actor{
				UserID:         sd.UserID,
				SessionID:      session.ID,
				Role:           sd.Role,
				MFAPassed:      sd.MFAPassed,
				FactorVerified: sd.FactorVerified,
				PasskeyOwed:    sd.PasskeyOwed,
				PasskeyHeld:    sd.PasskeyHeld,
				ProvedAt:       sd.ProvedAt,
				ProvedBySSO:    sd.ProvedBySSO,
				CleanupOnly:    sd.CleanupOnly,

				MustChangePassword:          sd.MustChangePassword,
				PasswordChangeNeedsNoFactor: sd.PasswordChangeNeedsNoFactor,
			}))
		})
	}
}

// APIKeyAuthFunc is the callback used to look up an API key by its hashed token.
// It returns the key and the owning user. found is false for a key that does not
// exist or whose owner is gone; err is a fault and nothing else. A fault is a
// 500, never "no such key": an outage must not look like a revoked credential.
type APIKeyAuthFunc func(ctx context.Context, hashed string) (key auth.APIKey, owner user.User, found bool, err error)

// OAuthClientLookupFunc resolves an OAuth client by its client ID, together
// with the service user it acts as, in one round trip. BearerAuth calls it on
// every request so that deleting a client revokes its outstanding tokens;
// without it a token stays valid for its full hour no matter what the
// administrator does, which is not a revocation mechanism at all. found is false
// for a client that does not exist or whose service user is gone; err is a fault
// and nothing else, answered 500.
type OAuthClientLookupFunc func(ctx context.Context, clientID string) (client auth.OAuthClient, owner user.User, found bool, err error)

// APIKeyMarkUsedFunc is called inline, once the request is authenticated, to
// update last_used_at; see APIKeyAuth.
type APIKeyMarkUsedFunc func(ctx context.Context, id uuid.UUID, at time.Time) error

// apiKeyUsedGranularity is how stale last_used_at may get before a request
// writes it again. The column answers "is this key still in use", not "when
// exactly"; writing it per request would turn every API call into an UPDATE on
// a hot row. Judged from the value the lookup already returned, so it needs no
// state here and holds across replicas.
const apiKeyUsedGranularity = 5 * time.Minute

// APIKeyAuth reads "Authorization: ApiKey <token>" and attaches the owning
// user as the actor. A nil lookup function means API key auth is disabled.
//
// A key whose owner's role may hold no scope at all (a requester) authenticates
// nobody (C-03). Requesters never own keys: the lifecycle statements and
// migration 000072 delete them, and this refuses any that gets past both. The
// check is deliberately NOT in BearerAuth: a service user set to the user role
// is a requester's integration by design, and the user-consented connection tokens act at
// their owner's current role. A key is the person's own credential and follows
// what the person's role may hold; a client is its own principal.
//
// markUsed, when set, records the use in last_used_at. It runs detached from the
// request's cancellation (a client that hangs up must not drop it, as with the
// passkey Touch) and a failure is logged without touching the request.
//
// It runs inline, at most once per apiKeyUsedGranularity per key, not in a
// goroutine: the extra statement is rare enough not to matter, and a goroutine
// shares the request's connection in the test harness's single transaction,
// where a concurrent statement breaks the handler's own.
func APIKeyAuth(lookup APIKeyAuthFunc, markUsed APIKeyMarkUsedFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip if an actor is already set (session auth took precedence).
			if GetActor(r) != nil || lookup == nil {
				next.ServeHTTP(w, r)
				return
			}
			raw := r.Header.Get("Authorization")
			if !strings.HasPrefix(raw, apiKeyScheme) {
				next.ServeHTTP(w, r)
				return
			}
			hashed := auth.HashToken(raw[len(apiKeyScheme):])
			key, u, found, err := lookup(r.Context(), hashed)
			if err != nil {
				slog.ErrorContext(r.Context(), "looking up an API key failed; refusing", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			if !found {
				next.ServeHTTP(w, r)
				return
			}
			if key.Expired(time.Now()) {
				next.ServeHTTP(w, r)
				return
			}
			// Disabling a user is the first thing an operator does when an
			// account is believed compromised, and it revokes their sessions.
			// An API key is a separate credential that no revocation path
			// touched, so without this the disable cut the browser off and
			// left the scriptable, longer-lived credential working.
			if !u.IsActive() {
				next.ServeHTTP(w, r)
				return
			}
			if len(auth.ScopesForRole(string(u.Role))) == 0 {
				next.ServeHTTP(w, r)
				return
			}
			if now := time.Now(); markUsed != nil &&
				(key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= apiKeyUsedGranularity) {
				if err := markUsed(context.WithoutCancel(r.Context()), key.ID, now); err != nil {
					slog.Warn("recording API key use failed", "key", key.ID, "error", err)
				}
			}
			next.ServeHTTP(w, setActor(r, &Actor{
				UserID:    u.ID,
				Role:      u.Role,
				MFAPassed: true,
				Scopes:    key.Scopes,
				Machine:   true,
				APIKeyID:  key.ID,
			}))
		})
	}
}

// RequireScope refuses a request whose credential does not carry the scope the
// route needs.
//
// It runs AFTER RequireRole, and that order is the whole design: a scope
// narrows, it never grants. An API key acts at its owner's role and an OAuth
// client acts at its service user's role, so `users:write` on a key owned by a reporting user
// still reaches nothing — RequireRole has already refused.
//
// Session-authenticated requests carry no scopes and are not scoped. A browser
// session IS the user, with whatever their role allows; scopes exist to give a
// machine credential less than its owner, and there is nothing to narrow when
// the human is driving.
func RequireScope(required auth.Scope) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := GetActor(r)
			if a == nil {
				// No actor at all is RequireRole's to answer, not ours; saying
				// "insufficient scope" to an anonymous caller would tell them
				// the route exists and misname why they were refused.
				apierr.Write(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			if !a.Machine {
				next.ServeHTTP(w, r)
				return
			}
			if !auth.Allows(a.Scopes, required) {
				apierr.Write(w, http.StatusForbidden, "insufficient_scope",
					fmt.Sprintf("this credential does not carry the %s scope", required))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// DenyMachineCredentials refuses a request made by an API key or OAuth client.
//
// For the endpoints that change how the account itself authenticates: the
// password, and MFA enrollment. A credential is issued so a script can do a
// job; it is not the person, and it should not be able to become them.
//
// Without this, an API key acts at its owner's identity, so a leaked key was
// full account takeover rather than the access it was issued for — change the
// password, re-enroll MFA against an attacker's authenticator, and the human is
// locked out of their own account by a credential they created for a cron job.
// Revoking the key afterwards does not undo either.
//
// Scopes do not solve this. The narrowest possible key still belongs to its
// owner, so any scope that reached these routes would reach account takeover.
func DenyMachineCredentials(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := GetActor(r)
		if a == nil {
			apierr.Write(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if a.Machine {
			writeSessionRequired(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireResource is RequireScope with the action taken from the HTTP method:
// GET and HEAD need read, everything else needs write.
//
// Applied with r.Use on a route group rather than per handler, for the reason
// requireTicketAccess exists: per-handler guards get forgotten. The ticket
// subtree shipped with the check on two routes and missing from the fifteen
// beneath them. A group-level middleware cannot be forgotten by a route added
// later.
//
// A POST that only reads is therefore over-restricted rather than under-. That
// is the correct direction for the mistake to fall.
func RequireResource(resource string) func(http.Handler) http.Handler {
	read := RequireScope(auth.Scope{Resource: resource, Action: auth.ActionRead})
	write := RequireScope(auth.Scope{Resource: resource, Action: auth.ActionWrite})
	return func(next http.Handler) http.Handler {
		readH, writeH := read(next), write(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				readH.ServeHTTP(w, r)
				return
			}
			writeH.ServeHTTP(w, r)
		})
	}
}

// RequireResourceUnlessOwnKey is RequireResource, except that an API key whose
// own id is the URL parameter param needs no scope, so a leaked key can be
// switched off with nothing but the key (S-14). It does not decide who may
// reach the route: the role check in front of it has already refused a staff
// member's key, so in practice this exempts an administrator's key only. Any
// other id, and every OAuth client (which has no key id), is asked for the
// scope as RequireResource asks it.
func RequireResourceUnlessOwnKey(resource, param string) func(http.Handler) http.Handler {
	scoped := RequireResource(resource)
	return func(next http.Handler) http.Handler {
		checked := scoped(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := GetActor(r)
			// Parsed, not compared as text, so the id is read as the handler
			// reads it: a key's own id in upper case is still its own.
			if a != nil && a.Machine && a.APIKeyID != uuid.Nil {
				if id, err := uuid.Parse(chi.URLParam(r, param)); err == nil && id == a.APIKeyID {
					next.ServeHTTP(w, r)
					return
				}
			}
			checked.ServeHTTP(w, r)
		})
	}
}

// BearerAuth reads "Authorization: Bearer <jwt>", verifies it as an OAuth2
// client credentials token, and attaches an actor for the client's service
// user. Machine stays true, so scopes are enforced and the routes that change
// how an account authenticates stay closed to it even though it now has a
// user id.
//
// Unlike APIKeyAuth it serves a service user whose role holds no scopes: that
// is a requester's integration, acting at the requester's reach. See the note
// on APIKeyAuth (C-03).
func BearerAuth(jwtSecret string, lookup OAuthClientLookupFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if GetActor(r) != nil {
				next.ServeHTTP(w, r)
				return
			}
			raw := r.Header.Get("Authorization")
			if !strings.HasPrefix(raw, bearerScheme) {
				next.ServeHTTP(w, r)
				return
			}
			claims, err := auth.VerifyAccessToken(raw[len(bearerScheme):], jwtSecret)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			// A valid signature only proves this token was issued, not that the
			// client it names still exists. Deleting a client is the only
			// revocation this system offers, and until this lookup it revoked
			// nothing: the token kept working until it expired on its own.
			if lookup == nil {
				next.ServeHTTP(w, r)
				return
			}
			c, u, found, err := lookup(r.Context(), claims.ClientID)
			if err != nil {
				slog.ErrorContext(r.Context(), "looking up an OAuth client failed; refusing", "error", err)
				apierr.Write(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
				return
			}
			if !found {
				next.ServeHTTP(w, r)
				return
			}
			// Rotating the secret (#622) revokes what it issued: a token naming
			// a different secret version than the client has now is refused.
			// One that names none predates the claim and is accepted until it
			// expires (owner decision D16).
			if claims.SecretVersion != "" && claims.SecretVersion != auth.SecretVersion(c) {
				next.ServeHTTP(w, r)
				return
			}
			// The client acts as its service user (#420): the actor carries that
			// user's id and its stored role, so ticket visibility, authorship
			// and the audit trail work exactly as they do for a person.
			//
			// Disabled or deleted means the client is switched off, the same as
			// a disabled API key owner — which is how an administrator stops a
			// client from the Users page.
			//
			// And it must BE a service user. Nothing in the schema stops an
			// oauth_clients row pointing at a person, and that would hand the
			// client a person's identity and role.
			if !u.IsActive() || !u.ServiceAccount {
				next.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, setActor(r, &Actor{
				UserID:    u.ID,
				Role:      u.Role,
				MFAPassed: true,
				ClientID:  claims.ClientID,
				// The row's own id, which is what a credential is named by
				// (ClientID is the public one).
				OAuthClientRowID: c.ID,
				Scopes:           claims.Scopes,
				Machine:          true,
			}))
		})
	}
}

// RequireRole rejects requests where the actor's role is not in the allowed set.
// Returns 401 when no actor is present, 403 when the role is insufficient.
func RequireRole(roles ...user.Role) func(http.Handler) http.Handler {
	allowed := make(map[user.Role]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := GetActor(r)
			if a == nil {
				apierr.Write(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			if _, ok := allowed[a.Role]; !ok {
				apierr.Write(w, http.StatusForbidden, "forbidden", "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// writeSessionRequired is the refusal for a machine credential on a route that
// needs a person's session. One text, so the router's and the step-up rule's
// answers cannot drift apart.
func writeSessionRequired(w http.ResponseWriter) {
	apierr.Write(w, http.StatusForbidden, "session_required", SessionRequiredMessage)
}

// SessionRequiredMessage is the words of a session_required refusal. The server
// writes them too, for a capability refusal (capability.ErrSessionRequired), so
// the two cannot drift apart.
const SessionRequiredMessage = "this action requires a signed-in session, not an API key or OAuth client"

// writePasswordChangeRequired is the refusal for a session that still owes the
// password change.
func writePasswordChangeRequired(w http.ResponseWriter) {
	apierr.Write(w, http.StatusForbidden, "password_change_required", "the password must be changed before anything else")
}

// RequirePasswordCurrent refuses a session that still owes the password change
// the server console's unlock command imposed (#497). It is for the routes
// that sit OUTSIDE RequireMFA (enrolment), which would otherwise stay open to
// such a session; RequireMFA applies the same refusal to everything else.
func RequirePasswordCurrent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := GetActor(r); a != nil && a.MustChangePassword {
			writePasswordChangeRequired(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// owesFirstKeyWithFactor: a passkey-required session that proved a factor and
// is owed a first key (not one the account already holds), and that must
// change its password first. Without MustChangePassword there is no change to
// admit it for.
func (a *Actor) owesFirstKeyWithFactor() bool {
	return a.PasskeyOwed && !a.PasskeyHeld && a.FactorVerified && a.MustChangePassword
}

// RequireMFAOrPasswordChange is RequireMFA for the password-change route
// alone: it also admits a session that owes that change, whether or not it has
// passed MFA.
//
// Without that, an administrator whose role must enrol MFA is deadlocked:
// RequireMFA holds them at "enrol first" while the flag holds them at "change
// the password first", and the account cannot sign in.
//
// It reads PasswordChangeNeedsNoFactor, never the raw flag. The flag is set by
// the console command, which clears every factor, but it stays set until the
// password is changed and an SSO sign-in can enrol a factor in the meantime.
// Login decides, with the factors in front of it, whether this session owes
// none; a session that owes one verifies it first and then changes the
// password with MFAPassed. The handler still demands the current password.
//
// A passkey-required sign-in (#616c) that has proved a factor but is owed a
// key it does not yet have is admitted too, for the same reason: the key
// registration waits behind the password change (RequirePasswordCurrent), and
// MFAPassed will not come until the key is registered. The proved factor is
// what MFAPassed would have recorded had the policy not applied. Not when the
// account already holds the key: that session is owed the key itself, and
// signs in with it first.
func RequireMFAOrPasswordChange(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := GetActor(r)
		if a == nil || !(a.MFAPassed || a.PasswordChangeNeedsNoFactor || a.owesFirstKeyWithFactor()) {
			apierr.Write(w, http.StatusForbidden, "mfa_required", "MFA verification required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireMFA rejects requests where the actor has not yet passed a TOTP
// challenge, or still owes a password change (#497).
func RequireMFA(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := GetActor(r)
		if a != nil && a.MustChangePassword {
			writePasswordChangeRequired(w)
			return
		}
		if a == nil || !a.MFAPassed {
			apierr.Write(w, http.StatusForbidden, "mfa_required", "MFA verification required")
			return
		}
		next.ServeHTTP(w, r)
	})
}
