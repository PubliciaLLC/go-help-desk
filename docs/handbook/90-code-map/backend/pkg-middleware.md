---
title: "Code map: backend/internal/middleware"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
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

This package holds the HTTP layers that identify the caller and gate routes on what the caller is: the credential readers (session cookie, API key, bearer token, connection token), the role, scope, MFA and recent-proof guards, the per-account write budget, the client address decision, the guest-token reader and the viewer and provenance stamps. Each layer puts an `Actor` (or a viewer, a guest ticket id, or a provenance record) on the request context, or refuses the request with the API envelope. It does not look up a user's data beyond what its injected lookup functions return, and it does not decide what a role may do; the routes and the capability table do that.

The layers are composed in `server`, and the order is the router's, not this package's: see (src: backend/internal/server/server.go#Server.buildRouter) and (src: backend/internal/server/server.go#Server.ProtectMCP).

## Imports

- Used, per `go list` at the pinned sha: `internal/apierr`, `internal/domain/audit`, `internal/domain/auth`, `internal/domain/catalogue`, `internal/domain/connection`, `internal/domain/user`, `internal/domain/viewer`, `internal/ratelimit`.
- Allowed by [[layering-and-dependencies]]: domain packages and the infrastructure packages `apierr` and `ratelimit`, because a middleware is a transport adapter.
- Forbidden: `internal/database`, `internal/dbgen` and `internal/server`. The lookups that touch the database are passed in as function types (src: backend/internal/middleware/auth.go#APIKeyAuthFunc) (src: backend/internal/middleware/auth.go#OAuthClientLookupFunc) (src: backend/internal/middleware/connection.go#ConnectionLookupFunc) (src: backend/internal/middleware/guestauth.go#GuestTokenResolver), and `server` supplies them.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Actor` | type | The authenticated caller: user id, role, MFA and passkey flags, `CleanupOnly` (set from the session by `SessionAuth` and by nothing else; a machine credential is never restricted), `Machine`, scopes, and the ids of the key, client or connection that authenticated it (src: backend/internal/middleware/auth.go#Actor) (src: backend/internal/middleware/auth.go#SessionAuth). |
| `GetActor` | func | Reads the actor from the request context, or nil (src: backend/internal/middleware/auth.go#GetActor). |
| `SessionAuth` | func | Reads the session cookie, and steps aside when the request names an API key or bearer token (src: backend/internal/middleware/auth.go#SessionAuth). |
| `APIKeyAuth` | func | Authenticates an `ApiKey` header and records last use at most every 5 minutes. The lookup answers found and err: a key that is not there passes through, a fault is a logged 500 (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#apiKeyUsedGranularity). |
| `BearerAuth` | func | Verifies a `Bearer` JWT as an OAuth client credential and attaches the client's service user (src: backend/internal/middleware/auth.go#BearerAuth). |
| `RequireRole` | func | 401 with no actor; 403 `forbidden` for a role outside the list (src: backend/internal/middleware/auth.go#RequireRole). |
| `RequireScope`, `RequireResource` | func | For a machine credential only: 403 `insufficient_scope` unless the scope is held. `RequireResource` maps GET and HEAD to read and every other method to write (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#RequireResource). |
| `DenyMachineCredentials` | func | 403 `session_required` for an API key or OAuth client (src: backend/internal/middleware/auth.go#DenyMachineCredentials). |
| `RequireMFA` | func | 403 `password_change_required` when the session owes a password change, else 403 `mfa_required` unless the second factor passed (src: backend/internal/middleware/auth.go#RequireMFA). |
| `RequireMFAOrPasswordChange` | func | `RequireMFA` for the password-change route only; it also admits a session that owes that change (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange). |
| `RequirePasswordCurrent` | func | 403 `password_change_required` for a session that owes the change (src: backend/internal/middleware/auth.go#RequirePasswordCurrent). |
| `RecentAuth`, `RequireRecentAuth`, `RecentAuthOrRefuse` | func | Step-up: the proof must be no older than `auth.RecentAuthWindow` (15 minutes) and no more than `auth.ProofClockSkew` in the future. A machine credential gets 403 `session_required`; a stale proof gets 403 `reauth_required` (src: backend/internal/middleware/reauth.go#RecentAuth) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse). |
| `ActorLimit` | func | Counts each write by a fully signed-in caller against one of two budgets per account (session, or machine); a refusal is 429 `rate_limited` with `Retry-After`; a store failure is 500 `internal_error` (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket). |
| `ClientAddress` | func | Decides once per request which address `ClientAddr` reports. It reads `X-Forwarded-For` only when the connecting address is in `TRUSTED_PROXIES` (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#clientFor). |
| `ClientAddr` | func | The decided client address, with the port stripped (src: backend/internal/middleware/ratelimit.go#ClientAddr). |
| `ConnectionAuth` | func | The last authenticator on the MCP chain: a connection token (an MCP-only credential). It marks use at most every 5 minutes (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/connection.go#connectionUsedGranularity). |
| `GuestAuth` | func | Reads a guest token and puts the guest ticket id on the context. Every refusal is the same answer; a fault looking the token up is a logged 500 (src: backend/internal/middleware/guestauth.go#GuestAuth). |
| `BuildViewer` | func | Builds the viewer with a caller-supplied builder and stores it on the context (src: backend/internal/middleware/viewer.go#BuildViewer). |
| `Provenance`, `WithProvenanceVia` | func | Stamps the audit door and the credential onto the context for the audit trail (src: backend/internal/middleware/provenance.go#Provenance) (src: backend/internal/middleware/provenance.go#WithProvenanceVia). |
| `CredentialOf` | func | The credential kind and id of an actor, for the viewer and the audit trail (src: backend/internal/middleware/credential.go#CredentialOf). |
| `CleanupOnlyGate`, `CleanupRequiredMessage` | func, const | Refuses a restricted session (`Actor.CleanupOnly`) every route that its allow-list does not name, with 403 `mfa_cleanup_required` and the fixed message. An entry is `METHOD path`, or `METHOD prefix/*` for a prefix. Any other request passes, including one with no actor. The gate matches the path chi routes on (`RawPath` when the request has one), so an encoded character cannot make the gate see one route while the router serves another (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/middleware/cleanup_gate.go#CleanupRequiredMessage) |

## Who calls it

- `internal/server` builds the REST chain (src: backend/internal/server/server.go#Server.buildRouter) and the MCP chain (src: backend/internal/server/server.go#Server.ProtectMCP) from these functions, and calls the guards per route group.
- `internal/mcp` imports `middleware` for `authmw.Actor` (src: backend/internal/mcp/server.go#actorFrom).
- `cmd/server` imports the package (it is one of the three importers measured at the pinned sha).

## Tests

Tests live next to each file. The tests named below are the ones read for this note; the actor-limit tests use an in-memory store (`newMemStore`) and do not need a database. Security headers and the request logger are not in this package; they are in [[pkg-server]].

- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute): 300 writes pass and the 301st is refused with 429 `rate_limited`, a `Retry-After` of whole seconds, and another account keeps its own budget.
- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_ReadsAreNeverCounted) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_ZeroIsOff) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_StoreFailureIs500): the not-counted cases and the store fault.
- (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress_OnlyXForwardedFor): the address decision.
- (test: backend/internal/middleware/auth_test.go#TestRequireRole_WrongRole_403) (test: backend/internal/middleware/auth_test.go#TestRequireMFA_NotPassed_403) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderDoesNotReadTheSession): role, MFA and the rule that a key header stops the cookie from being read.
- (test: backend/internal/middleware/scope_test.go#TestRequireScope) (test: backend/internal/middleware/scope_test.go#TestRequireScope_CannotGrantBeyondTheRole)
- (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window) (test: backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals)
- (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_MarksUseAtMostEveryFiveMinutes) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_Refusals)
- (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical)
- (test: backend/internal/middleware/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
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
- [ ] The order in which the layers run is in [[request-lifecycle]]; the order is the router's, not this package's

## Open questions

> [!question] `RequireRole` answers 401 for no actor, and `RequireMFA` answers 403. The router's comment says RequireRole must come before RequireMFA "Reversed, a caller with no credentials at all is told 'MFA verification required'". The order is kept at each call site (src: backend/internal/server/server.go#Server.ProtectMCP), not enforced by the type.

> [!question] `ActorLimit` counts a request only when `a.MFAPassed` and `a.MustChangePassword` is false. The doc comment on `ActorLimit` says a pending session "never spends the account's budget". Whether a machine credential can ever be pending was not traced; the code skips only on the two flags.
