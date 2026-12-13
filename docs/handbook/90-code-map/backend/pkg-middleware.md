---
title: "Code map: backend/internal/middleware"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/middleware/**
design_sections:
  - "Authentication"
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - "Rate limits and client addresses (C-05)"
migrations: []
openapi_tags: []
aliases: [middleware package, auth middleware code map]
---
# Code map: backend/internal/middleware

`backend/internal/middleware`

## Responsibility

This package holds the HTTP layers that identify the caller and gate routes on what the caller is: the credential readers (session cookie, API key, bearer token, connection token), the role, scope, MFA and recent-proof guards, the restricted-session gate, the per-account write budget, the client address decision, the guest-token reader and the viewer and provenance stamps. Each layer puts an `Actor` (or a viewer, a guest ticket id, or a provenance record) on the request context, or refuses the request with the API envelope. It does not look up a user's data beyond what its injected lookup functions return, and it does not decide what a role may do; the routes and the capability table do that.

The layers are composed in `server`, and the order is the router's, not this package's: see (src: backend/internal/server/server.go#Server.buildRouter) and (src: backend/internal/server/server.go#Server.ProtectMCP). Both orders are in [[#The order the layers run in]] below.

A fault is never a refusal that looks like a missing credential (#742). Every layer that looks something up separates "not found" from "could not look": the lookup functions return `found` and `err` apart, a not-found passes the request on with no actor (so the route's own 401 answers), and an error is a logged `500 internal_error` and the handler does not run. An outage must not look like a revoked credential or a signed-out browser.

## Imports

- Used, per `go list` at the pinned sha: `internal/apierr`, `internal/domain/audit`, `internal/domain/auth`, `internal/domain/catalogue`, `internal/domain/connection`, `internal/domain/user`, `internal/domain/viewer`, `internal/ratelimit`. Outside the module: `gorilla/sessions`, `google/uuid`, and the standard library (`net/netip` for the address work).
- Allowed by [[layering-and-dependencies]]: domain packages and the infrastructure packages `apierr` and `ratelimit`, because a middleware is a transport adapter.
- Forbidden: `internal/database`, `internal/dbgen` and `internal/server`. The lookups that touch the database are passed in as function types (src: backend/internal/middleware/auth.go#APIKeyAuthFunc) (src: backend/internal/middleware/auth.go#OAuthClientLookupFunc) (src: backend/internal/middleware/connection.go#ConnectionLookupFunc) (src: backend/internal/middleware/guestauth.go#GuestTokenResolver), and `server` supplies them.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Actor` | type | The authenticated caller. Fields: `UserID`; `SessionID` (set by `SessionAuth` only); `Role`; `MFAPassed`; `FactorVerified`, `PasskeyOwed`, `PasskeyHeld`, `MustChangePassword`, `PasswordChangeNeedsNoFactor`, `CleanupOnly` and `ProvedAt`, all copied from the session and by nothing else (a machine credential never carries them); `ClientID` (the OAuth client's public id) and `OAuthClientRowID` (the row id the audit trail names it by); `Scopes`; `Machine` (an API key, OAuth client or connection token: scopes are enforced and the account-changing routes refused only when it is true); `APIKeyID`; `ConnectionGrantID` (the MCP connection, set only by `ConnectionAuth`) (src: backend/internal/middleware/auth.go#Actor). |
| `GetActor`, `WithActor` | func | `GetActor` reads the actor from the request context, or nil. `WithActor` returns a context carrying a given actor, for a layer that acts for the caller in a narrower role: a copy recipient's request is a user role on the ticket whatever the account's role (src: backend/internal/middleware/auth.go#GetActor) (src: backend/internal/middleware/auth.go#WithActor). |
| `LogoutPath` | const | `/api/v1/auth/local/logout`, the one route `SessionAuth` lets through when the session cannot be read (src: backend/internal/middleware/auth.go#LogoutPath). |
| `SessionAuth` | func | Steps aside when `Authorization` names `ApiKey ` or `Bearer ` (the credential the caller chose wins, a bad one authenticates nobody, and any other scheme such as `Basic` changes nothing). Otherwise reads the session through the store. A read error is a logged 500 `internal_error`, except `POST` on the exact escaped path `LogoutPath`, which passes so the handler can still expire the cookie. A new session, a session with no `SessionData`, or one of the wrong type passes with no actor. A half-signed-in session past its deadline (`SessionData.PendingExpired`) is deleted (`MaxAge` -1) and passes with no actor. Otherwise it sets an `Actor` from the session data (src: backend/internal/middleware/auth.go#SessionAuth). |
| `APIKeyAuth` | func | Authenticates an `ApiKey ` header, only when no actor is set and the lookup is not nil. The lookup answers `(key, owner, found, err)`: an error is a logged 500; not found, an expired key, an owner who is not active, or an owner whose role may hold no scope at all (a requester, C-03) passes with no actor. A key's last use is written inline at most every 5 minutes (`apiKeyUsedGranularity`), judged from the value the lookup returned, on a context detached from the request's cancellation; a failure is logged and the request goes on. The actor is `Machine`, `MFAPassed` and carries the key's scopes and id (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#apiKeyUsedGranularity). |
| `BearerAuth` | func | Verifies a `Bearer ` JWT with `auth.VerifyAccessToken`. An invalid token, a nil lookup, a client that is not found, a token naming a secret version that is not the client's current one (a token with no version predates the claim and is accepted), or a service user who is not active or not a service account passes with no actor. A lookup error is a logged 500. Unlike `APIKeyAuth` it serves a service user whose role holds no scopes (a requester's integration). The actor is `Machine`, carries the token's scopes, the client id and the client row id (src: backend/internal/middleware/auth.go#BearerAuth). |
| `ConnectionAuth` | func | The last authenticator, on the MCP chain only: an MCP connection token (`ghd_at_` or `ghd_rt_` prefix; anything else is left for the other authenticators). It asks `effective` (are connections on) once and puts the answer on the request. When connections are off, the lookup or audience is missing, the token is not found, its stored audience is not exactly the MCP audience, the owner's role is not valid, or an id is the nil uuid, it sets no actor, marks the request (`TokenRejected`) and passes on, so the answer is the 401 of `RequireRole` whatever the cause. A fault in `effective` or in the lookup is a logged 500. Use is recorded at most every 5 minutes (`connectionUsedGranularity`) on a detached context. The actor carries the owner's role now, the token's scopes and `ConnectionGrantID` (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/connection.go#connectionUsedGranularity). |
| `ConnectionToken`, `ConnectionLookupFunc`, `ConnectionMarkUsedFunc` | type | What a token resolves to (grant id, user id, the owner's role now, scopes, audience, last use), the lookup, and the use writer (src: backend/internal/middleware/connection.go#ConnectionToken). |
| `ConnectionsEffectiveFrom`, `TokenRejected` | func | Read back what `ConnectionAuth` put on the request: whether connections were effective (and whether it read the answer at all), and whether it refused a token, so the 401 that follows can say `invalid_token` (src: backend/internal/middleware/connection.go#ConnectionsEffectiveFrom) (src: backend/internal/middleware/connection.go#TokenRejected). |
| `RequireRole` | func | 401 `unauthorized` with no actor; 403 `forbidden` for a role outside the list (src: backend/internal/middleware/auth.go#RequireRole). |
| `RequireScope`, `RequireResource` | func | `RequireScope`: 401 with no actor; a session actor (`Machine` false) passes unscoped; a machine credential gets 403 `insufficient_scope` unless `auth.Allows` its scopes. `RequireResource` maps GET and HEAD to read and every other method to write, so a POST that only reads is over-restricted, not under (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#RequireResource). |
| `DenyMachineCredentials` | func | 401 with no actor; 403 `session_required` for an API key, OAuth client or connection token (src: backend/internal/middleware/auth.go#DenyMachineCredentials). |
| `RequireMFA` | func | 403 `password_change_required` when the session owes a password change (checked first), else 403 `mfa_required` unless `MFAPassed`. With no actor it answers 403 `mfa_required`, not 401 (src: backend/internal/middleware/auth.go#RequireMFA). |
| `APIKeyMarkUsedFunc` | type | `(ctx, keyID, at) error`: writes the key's last-use time. `APIKeyAuth` calls it inline, once the request is authenticated (src: backend/internal/middleware/auth.go#APIKeyMarkUsedFunc). |
| `ConnectionAuth` signature | func | Takes four parameters: the connection lookup, `effective` (asked once per request), the audience, and the use writer `ConnectionMarkUsedFunc` (src: backend/internal/middleware/connection.go#ConnectionAuth). |
| `RequireMFAOrPasswordChange` | func | `RequireMFA` for the password-change route only. It admits a session that has `MFAPassed`, or `PasswordChangeNeedsNoFactor`, or a passkey-required session that proved a factor, is owed a first key it does not hold and owes the password change (`owesFirstKeyWithFactor`). Otherwise 403 `mfa_required` (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange). |
| `RequirePasswordCurrent` | func | 403 `password_change_required` for a session that owes the change; for the enrolment routes that sit outside `RequireMFA` (src: backend/internal/middleware/auth.go#RequirePasswordCurrent). |
| `SessionRequiredMessage` | const | The words of every `session_required` refusal, shared with the server's capability refusal so they cannot drift apart (src: backend/internal/middleware/auth.go#SessionRequiredMessage). |
| `RecentAuth`, `RequireRecentAuth`, `RecentAuthOrRefuse` | func | Step-up: the proof must be no older than `auth.RecentAuthWindow` (15 minutes) and no more than `auth.ProofClockSkew` (1 minute) in the future; a proof ahead of now but within the skew counts as now. No actor is 401 `unauthorized`; a machine credential gets 403 `session_required`; a stale or never-proved session gets 403 `reauth_required`. `RequireRecentAuth` wraps `RecentAuthOrRefuse` and takes a clock so tests control time (src: backend/internal/middleware/reauth.go#RecentAuth) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/middleware/reauth.go#RequireRecentAuth). |
| `CleanupOnlyGate`, `CleanupRequiredMessage` | func, const | Refuses a restricted session (`Actor.CleanupOnly`) every route that its allow-list does not name, with 403 `mfa_cleanup_required` and the fixed message. An entry is `METHOD path`, or `METHOD prefix/*` for a prefix (which admits `prefix/` and every path below it, but not the bare `prefix`); an entry with no space is ignored. Any other request passes, including one with no actor and a machine credential. The gate matches the path chi routes on (`RawPath` when the request has one), so an encoded character cannot make the gate see one route while the router serves another (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/middleware/cleanup_gate.go#CleanupRequiredMessage) (src: backend/internal/middleware/cleanup_gate.go#routingPath). |
| `ActorLimit` | func | Counts each write by a fully signed-in caller against one of two budgets per account: key `user:<id>:session` for a browser session and `user:<id>:machine` for every machine credential together. A request with no actor, a read (GET, HEAD, OPTIONS), an actor with `MFAPassed` false, or one with `MustChangePassword` is not counted. A refusal is 429 `rate_limited` with `Retry-After` in whole seconds rounded up and never below 1; a store failure is a logged 500 `internal_error`. A limiter built with a limit of 0 touches no store, which is how `ACTOR_RATE_LIMIT_PER_MINUTE=0` turns it off (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket). |
| `ClientAddress` | func | Decides once per request which address `ClientAddr` reports, and stores it on the context. With no trusted proxies, or a connecting address not in `TRUSTED_PROXIES`, it is the connecting address and `X-Forwarded-For` is never read. From a trusted proxy it joins every `X-Forwarded-For` line, splits on commas and walks from the right: a trusted entry is skipped, the first untrusted one is the client, and an entry that is not an address (after removing a port or brackets) stops the walk with the connecting address as the client. If every entry is trusted the connecting address is the client. Addresses are unmapped (`::ffff:1.2.3.4` is `1.2.3.4`) and zone-free; only `X-Forwarded-For` is read (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#clientFor) (src: backend/internal/middleware/ratelimit.go#parseEntry). |
| `ClientAddr` | func | The decided client address with the port stripped; without `ClientAddress` in front it is the transport address, never a header (src: backend/internal/middleware/ratelimit.go#ClientAddr). |
| `GuestAuth`, `GuestTicketID` | func | Reads `Authorization: Guest <token>`; only the `Guest ` scheme is read, and any other `Authorization` value, `Bearer` included, gets the same 404 as a missing token. It resolves the token to a ticket id and, for a copy recipient's own link, the copy row id. A missing or blank token, a token that is not found (unknown, rotated away, revoked, expired, a closed ticket on a write) or a ticket id that is not a non-nil UUID is the same 404 `not_found` with an identical body. A fault looking the token up is a logged 500 and the handler does not run, because answering it 404 would tell the guest to ask for a new link, which rotates the one they hold. A passing request gets a `viewer.Guest` viewer bound to the ticket with `GuestCCID`, `Via: viewer.ViaGuest` and, when a levels reader is given, the catalogue levels read now (a fault there is a 500). It sets no actor, and `GuestTicketID` reads the ticket id from its own context key (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/guestauth.go#GuestTicketID). |
| `GuestTokenResolver`, `GuestLevels` | type | The resolver `(ticketID, ccID, found, err)` and the levels reader the server supplies (src: backend/internal/middleware/guestauth.go#GuestTokenResolver) (src: backend/internal/middleware/guestauth.go#GuestLevels). |
| `BuildViewer`, `WithViewer`, `ViewerFrom`, `GetViewer` | func | `WithViewer` and `ViewerFrom` put a viewer on a context and read it back; the MCP transport uses them to copy the viewer onto its tool context (src: backend/internal/middleware/viewer.go#WithViewer) (src: backend/internal/middleware/viewer.go#ViewerFrom). `BuildViewer` calls a caller-supplied builder with the actor (nil when none) and stores the viewer on the context; a builder error is a logged 500 and the handler does not run, rather than running with a zero viewer. `GetViewer` returns the zero value, Anonymous, when nobody built one, so a route that forgot `BuildViewer` fails closed (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/middleware/viewer.go#GetViewer). |
| `Provenance`, `WithProvenanceVia` | func | `Provenance` stamps the context with the audit door and credential: a machine is `api` and names the key, client or connection; a session or a request with no actor is `web` and names none. `WithProvenanceVia` fixes the door for a group of routes with no credential (the guest router) (src: backend/internal/middleware/provenance.go#Provenance) (src: backend/internal/middleware/provenance.go#WithProvenanceVia). |
| `CredentialOf` | func | The credential kind and id of an actor, checked in this order: nil is none; a connection grant is an OAuth token; an API key id is an API key; an OAuth client row id is an OAuth client; a non-machine is a session; any other machine is none. The viewer builder and the audit provenance both read it (src: backend/internal/middleware/credential.go#CredentialOf). |

## The order the layers run in

The package does not fix the order; `server` does, and the order is part of the behaviour.

REST chain, outermost first, as `buildRouter` installs them with `r.Use` (src: backend/internal/server/server.go#Server.buildRouter):

1. `ClientAddress` with `TRUSTED_PROXIES` (chi's `RealIP` is deliberately not installed: it rewrites `RemoteAddr` from `X-Forwarded-For`).
2. chi `RequestID`.
3. `jsonRecoverer`.
4. `requestLogger`.
5. `securityHeaders`.
6. The origin guard (`s.origin.wrap`), before authentication so the answer does not reveal whether the credential was good.
7. `reputationDeadline`.
8. `SessionAuth`.
9. `APIKeyAuth`.
10. `BearerAuth`.
11. `CleanupOnlyGate`, after the credentials and before routing and `RequireMFA`.
12. `ActorLimit`.
13. `Provenance`.

Each route group then chooses its own `RequireRole`, `RequireMFA`, `RequireResource` and `BuildViewer`.

MCP chain (`ProtectMCP`), outermost first (src: backend/internal/server/server.go#Server.ProtectMCP): `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `requestLogger`, the origin guard, the `mcp_enabled` switch (404 `not_found` in the API envelope while off, 500 when the setting cannot be read, before any credential is tried), `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ConnectionAuth`, `mcpChallenge`, `CleanupOnlyGate`, `RequireRole` (admin, staff, user), `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer`, then the MCP handler. `ConnectionAuth` is on this chain and on no other: a connection token is an MCP-only credential, and no other authenticator can accept it (`SessionAuth` steps aside for a Bearer header, `APIKeyAuth` wants `ApiKey `, and `BearerAuth` verifies a JWT, which an opaque `ghd_at_` string is not).

## Who calls it

- `internal/server` builds the REST chain (src: backend/internal/server/server.go#Server.buildRouter) and the MCP chain (src: backend/internal/server/server.go#Server.ProtectMCP) from these functions, supplies the lookups (`apiKeyLookup`, `oauthClientLookup`, `connectionLookup`, the guest resolver) and calls the guards per route group.
- `internal/mcp` imports `middleware` for `authmw.Actor`, the viewer and the actor reader (src: backend/internal/mcp/server.go#actorFrom).
- `internal/server` and `internal/mcp` are the only importers in non-test code at the pinned sha; `cmd/server` does not import the package (`grep` over `backend/` at 8e0829e9).

## Tests

Tests live next to each file. The actor-limit tests use an in-memory store (`newMemStore`) and do not need a database; the credential tests use fake lookups and stores. Security headers and the request logger are not in this package; they are in [[pkg-server]]. The tests were read at the pinned sha and were not run for this note.

- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute): 300 writes pass and the 301st is refused with 429 `rate_limited`, a `Retry-After` of whole seconds, and another account keeps its own budget.
- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_ReadsAreNeverCounted) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_NoActorIsNotCounted) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_ZeroIsOff) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_StoreFailureIs500): the two buckets, the not-counted cases, the off switch and the store fault.
- (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout): on a session read fault only `POST` on `LogoutPath` reaches its handler; `GET`, `HEAD`, `PUT`, `DELETE` and `OPTIONS` on it, a suffix, a trailing slash, other routes, and an encoded letter or slash in the logout path are all answered 500 `internal_error`.
- (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_NotFoundPassesThrough) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500): a fault is 500 and never a missing credential; not found passes through.
- (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress_OnlyXForwardedFor) (test: backend/internal/middleware/ratelimit_test.go#TestClientAddr_IgnoresForwardingHeaders) (test: backend/internal/middleware/ratelimit_test.go#TestClientAddr_StripsThePort): the address decision.
- (test: backend/internal/middleware/auth_test.go#TestRequireRole_WrongRole_403) (test: backend/internal/middleware/auth_test.go#TestRequireMFA_NotPassed_403) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderDoesNotReadTheSession) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins): role, MFA and the rule that a key header stops the cookie from being read.
- (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ClientPointingAtAPerson_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_UserRoleServiceUserIsServed): the owner-state and secret-version rules of the two machine authenticators.
- (test: backend/internal/middleware/apikey_last_used_test.go#TestAPIKeyAuth_RecordsLastUsed): the 5-minute last-use write.
- (test: backend/internal/middleware/pending_expiry_test.go#TestSessionAuth_PendingSession): an expired half-signed-in session is deleted and carries no actor.
- (test: backend/internal/middleware/scope_test.go#TestRequireScope) (test: backend/internal/middleware/scope_test.go#TestRequireScope_CannotGrantBeyondTheRole) (test: backend/internal/middleware/scope_test.go#TestRequireScope_NamesTheMissingScope)
- (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window) (test: backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals) (test: backend/internal/middleware/reauth_test.go#TestSessionAuth_CopiesProvedAt) (test: backend/internal/middleware/reauth_test.go#TestAuthMiddleware_SharesItsSchemeConstantsAndRefusalText)
- (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_MarksUseAtMostEveryFiveMinutes) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_Refusals) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AStoreFaultIs500) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AFaultReadingTheSwitchIs500) (test: backend/internal/middleware/connection_test.go#TestConnectionToken_NoRESTAuthenticatorAcceptsIt)
- (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_AResolverFaultIs500) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_CCLinkNamesItsCopyRow) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500)
- (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError) (test: backend/internal/middleware/viewer_test.go#TestGetViewer_AbsentIsAnonymous)
- (test: backend/internal/middleware/credential_test.go#TestCredentialOf) (test: backend/internal/middleware/provenance_test.go#TestProvenance_ByCredential) (test: backend/internal/middleware/provenance_test.go#TestWithProvenanceVia_FixesTheDoor)
- (test: backend/internal/middleware/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON) (test: backend/internal/middleware/error_shape_test.go#TestErrorShape_ActorLimitRefusalsAreJSON)
- (test: backend/internal/middleware/cleanup_gate_test.go#TestCleanupOnlyGate_PassesEverythingWhenNotRestricted) (test: backend/internal/middleware/cleanup_gate_test.go#TestCleanupOnlyGate_RestrictedSessionReachesOnlyTheAllowList) (test: backend/internal/middleware/cleanup_gate_test.go#TestCleanupOnlyGate_EmptyAllowListRefusesEverything): the cleanup gate. (test: backend/internal/middleware/auth_test.go#TestSessionAuth_CarriesCleanupOnlyToTheActor): the flag is copied from the session.

## Chapters it serves

- [[authn-overview]], [[sessions-and-jwt]], [[api-keys]], [[oauth-clients-and-service-users]], [[mfa-totp]], [[passkey-required-roles]].
- [[mcp-connections]] (the connection token reader).
- [[guest-access]] (the guest token reader).
- [[rate-limits]] (the actor budget and the client address).
- [[viewer-layer]] (the viewer builder hook).

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The order in which the layers run is in [[request-lifecycle]] and in the section above; the order is the router's, not this package's
- [ ] A fault in any lookup is a 500, never a pass-through that reads as "no credential" (#742)

## Open questions

> [!question] `RequireRole` answers 401 for no actor, and `RequireMFA` answers 403 `mfa_required`. The router's comment says RequireRole must come before RequireMFA, because the reverse order would tell a caller with no credentials at all that MFA verification is required. The order is kept at each call site (src: backend/internal/server/server.go#Server.ProtectMCP), not enforced by the type. Should the RequireRole-before-RequireMFA order be enforced by a combined guard instead of by convention at each call site?

`ActorLimit` skips an actor whose `MFAPassed` is false or whose `MustChangePassword` is true, which is the doc comment's "pending session". A machine credential is never pending: `APIKeyAuth`, `BearerAuth` and `ConnectionAuth` each set `MFAPassed` to true and none sets `MustChangePassword` (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth). This is a statement of the code, not an open question; it is kept here with the rule it supports.
