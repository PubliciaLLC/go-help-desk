---
title: Request lifecycle
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/server/rootmux.go
  - backend/internal/server/server.go
  - backend/internal/server/routes.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/server/oauth_server.go
  - backend/internal/server/origin_guard.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/recover.go
  - backend/internal/server/respond.go
  - backend/internal/server/spa.go
  - backend/internal/server/ticket_access.go
  - backend/internal/middleware/**
  - backend/internal/apierr/**
  - backend/internal/database/txrunner/**
design_sections:
  - One request policy
  - Rate limits and client addresses (C-05)
  - MCP hardening (1.3.0)
  - 3. The outbox write is inside the change's transaction
migrations: []
openapi_tags: []
aliases: [middleware order, request path]
---
# Request lifecycle

Every HTTP request the process accepts enters one root `ServeMux` and is handed to one of four handler stacks: the API router, the MCP chain, the OAuth router or the SPA handler. Each stack is a fixed, ordered chain of middleware; the order is part of the design, because it decides who is told what when a request is refused. This note lists each chain in order, names what each layer adds to the request or refuses, and then follows one authenticated write (`PATCH /api/v1/tickets/{id}`) from the socket to the database commit and the outbox row. A rebuilder who reproduces these orders reproduces the API's observable refusals.

**Spec:** `DESIGN.md`, sections "One request policy", "Rate limits and client addresses (C-05)", "MCP hardening (1.3.0)" and "3. The outbox write is inside the change's transaction". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the root mux; the exact middleware order of the `/api/` chain, the `/mcp` chain, the OAuth router and the SPA handler; what each authenticator and gate does and answers; how a handler reaches a service, a transaction and the outbox; the error envelope as the client sees it.
Out: TLS (the process has none; see [[system-context]]); each route and its capability cell ([[route-map]], [[capability-table]]); the viewer's rules ([[viewer-layer]]); transactions in depth ([[transactions-and-atomic]]); events and the outbox worker ([[events-and-outbox]]); every error code ([[error-codes]], [[errors-and-envelope]]); the request policy as a security control ([[request-policy]]); the headers and CSP ([[headers-and-csp]]); rate limits ([[rate-limits]]).

## Concepts

- [[glossary#Trusted proxies]]: whose `X-Forwarded-For` decides the client address.
- [[glossary#Machine credential]]: API key or OAuth client; scopes apply only to these.
- [[glossary#MCP connection]]: a connection token is the fourth credential, accepted only on `/mcp`.
- [[glossary#DenyMachineCredentials]]: the gate that admits a person's session only.
- [[glossary#Fresh proof]]: the step-up gate on routes that make or end credentials.
- [[glossary#Viewer]]: who is asking, built once per request after the gates.
- [[glossary#Provenance]]: the door and credential stamped on the request for the audit trail.
- [[glossary#Outbox]]: where a change's event is written, inside its transaction.

## Data

| Table | Role here | Data note |
|---|---|---|
| `sessions` | read by SessionAuth on every cookie request | [[data-identity-and-sessions]] |
| `api_keys`, `oauth_clients`, `users` | read by APIKeyAuth and BearerAuth | [[data-credentials]] |
| `oauth_tokens`, `oauth_grants` | read by ConnectionAuth on `/mcp` | [[data-mcp-connections]] |
| `rate_limit_counters` | written by ActorLimit on every counted write | [[data-instance-and-misc]] |
| `settings` | `mcp_enabled` read on every `/mcp` request | [[data-instance-and-misc]] |
| `tickets`, `ticket_status_history`, `audit_log`, `notification_outbox` | written in one transaction by the PATCH example | [[data-tickets]], [[data-audit]], [[data-notifications]] |

## Rules

### Root dispatch

1. The root mux sends `/mcp` and `/mcp/` (and everything under it) to the MCP chain, `/api/` and `/health` to the API router, `/.well-known/` and `/oauth/` to the OAuth router, and every other path to the SPA handler. (src: backend/internal/server/rootmux.go#NewRootMux) (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths)

### The `/api/` chain

2. The API router installs, outermost first: (A1) `ClientAddress`, (A2) chi `RequestID`, (A3) `jsonRecoverer`, (A4) `requestLogger`, (A5) `securityHeaders`, (A6) the origin guard, (A7) `reputationDeadline`, (A8) `SessionAuth`, (A9) `APIKeyAuth`, (A10) `BearerAuth`, (A10a) `CleanupOnlyGate`, (A11) `ActorLimit`, (A12) `Provenance`; then the JSON 404 and 405 handlers; then `GET /health` and the `/api/v1` routes. `GET /health` passes A1 to A12, A10a included, too, so a credential sent with it is looked up before the handler answers. The `http.Server` timeouts (read 15 s, write 30 s, idle 120 s) apply to every chain; see [[runtime-and-processes]]. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/cmd/server/main.go#run)
3. A1 `ClientAddress` decides the client address once: the connecting address, unless that address is in `TRUSTED_PROXIES`, in which case it reads every `X-Forwarded-For` line from the right, skips trusted entries and takes the first one that is not; an entry that is not an address stops the walk and the connecting address is used. Entries may carry a port or brackets; addresses are unmapped (`::ffff:1.2.3.4` is `1.2.3.4`); only `X-Forwarded-For` is read. It never rewrites `RemoteAddr`. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)") (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress)
4. A3 `jsonRecoverer` turns a handler panic into `500 internal_error` in the JSON envelope, logs the panic and stack with the request id, writes nothing if the response had already started, and re-panics `http.ErrAbortHandler`. (src: backend/internal/server/recover.go#jsonRecoverer) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_PanicAnswersTheErrorEnvelope)
5. A4 `requestLogger` writes one INFO line per request after it completes, with method, path, status, milliseconds, and whether a session cookie came in and whether a `Set-Cookie` went out (never their values). (src: backend/internal/server/server.go#requestLogger)
6. A5 `securityHeaders` sets, before the handler runs: a default `Content-Security-Policy` (unless the handler sets its own), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, `Strict-Transport-Security: max-age=31536000` when `BASE_URL` is https, and `Cache-Control: no-store` on `/api/`, `/oauth/` and `/mcp` paths. (src: backend/internal/server/security_headers.go#securityHeaders) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_NoStoreOnAPI)
7. A6, the origin guard, runs before any authenticator and answers `403 origin_not_allowed` when an `Origin` header is present and is not `BASE_URL`'s origin, or when a method other than GET, HEAD and OPTIONS has no `Origin` and a `Sec-Fetch-Site` other than `same-origin` or `none`; a request with neither header passes; `POST /api/v1/auth/saml/acs` is the one exemption. A repeated `Origin` header, or one that is not a single origin, is refused the same way; when `BASE_URL` has no usable origin, every request that carries `Origin` is refused. (src: backend/internal/server/origin_guard.go#originGuard.refuses) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows)
8. A7 `reputationDeadline` stamps the request with the instant after which no attachment reputation lookup may start, measured from the start of the request. (src: backend/internal/server/reputation.go#reputationDeadline)
9. The authenticators A8 to A10 run in order and each one acts only if no earlier one attached an actor; a credential that fails attaches nothing and the request continues without an actor, so the route's own gate answers 401. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_SkipsWhenActorAlreadySet)
10. `SessionAuth` reads the session cookie and its server-side row, but steps aside entirely when the `Authorization` header starts with `ApiKey ` or `Bearer `, so a chosen machine credential never falls back to the session; any other scheme (for example `Basic` from a proxy) does not stop it. A pending session past its deadline is deleted and treated as absent. (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins)
11. `APIKeyAuth` reads `Authorization: ApiKey <token>`, hashes the token, looks it up with its owner, and refuses (attaches nothing) for an expired key, an inactive owner, or an owner whose role may hold no scope; on success the actor is the owner's id and role, `MFAPassed` true, `Machine` true, the key's scopes; `last_used_at` is written at most once per 5 minutes per key. (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor)
12. `BearerAuth` verifies `Authorization: Bearer <jwt>` as an OAuth client-credentials token signed with the JWT key, then looks the client up on every request (deleting the client revokes its tokens), refuses a token that names a secret version other than the client's current one (a token that names none predates the claim and is accepted until it expires), and requires the client's user to be an active service account; the actor is that service user, `Machine` true, the token's scopes. (src: backend/internal/middleware/auth.go#BearerAuth)
13. A11 `ActorLimit` counts every request with a method other than GET, HEAD and OPTIONS from a fully signed-in actor against `actor:user:<id>:session` or `actor:user:<id>:machine`, `ACTOR_RATE_LIMIT_PER_MINUTE` per minute (default 300; 0 is off), and answers `429 rate_limited` with `Retry-After`; a request with no actor, or a session that owes a second factor or a password change, is not counted; a counter that cannot be read answers 500. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted)
14. A12 `Provenance` stamps the context with the door (`web` for a session or nobody, `api` for a machine credential, with the key or client id); the guest router re-stamps `guest`, the MCP handler re-stamps `mcp` in its context function (not in `ProtectMCP`), the scheduler `system`; the innermost stamp wins. (src: backend/internal/middleware/provenance.go#Provenance) (src: backend/internal/middleware/provenance.go#WithProvenanceVia) (src: backend/internal/mcp/server.go#requestActor)
15. An unknown path under the router answers `404 no_such_route` and a known path with a wrong method `405 method_not_allowed` with one `Allow` header per accepted method, both in the JSON envelope. The exception is a path under the ticket, admin, groups or me sub-router. Each of those installs its gates with `r.Use`, and chi runs a mounted router's middleware before that router looks the route up, so a caller with no credential gets `401 unauthorized` there, for an unknown path or a wrong method (for example `GET /api/v1/tickets/x/nope`, `GET /api/v1/admin/nope` and `DELETE /api/v1/tickets`). The auth and guest sub-routers install no such gate, so an unknown path under them is `404`. No test in the repo pins the unauthenticated case; `TestErrorShape_UnknownPathIs404JSON` uses a signed-in caller under `/tickets` and `/admin`. (src: backend/internal/server/server.go#apiNotFound) (src: backend/internal/server/server.go#Server.methodNotAllowed) (test: backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON) (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow)

### Gates inside the API router

16. Each mounted sub-router adds its own gates after the shared chain: `/auth` none at router level (per route); `/tickets` RequireRole(admin, staff, user), RequireMFA, RequireResource(tickets), BuildViewer, and on `/{id}` requireTicketAccess; `/guest` WithProvenanceVia(guest) then GuestAuth on its token routes; `/connect` per route; `/groups` RequireRole(admin, staff), RequireMFA, RequireResource(groups); `/admin` RequireRole(admin), RequireMFA, then RequireResource per subtree; `/me` RequireRole(admin, staff, user) then per group. This list is not complete: the router also uses `requireSignedInOrGuestsEnabled`, `catalogueScope`, `requirePasskeys`, `RequireMFAOrPasswordChange` and `GuestAuth`, and `RequireScope(tickets:read)` directly on webhook redelivery. Six routes of the `/api/v1` group have no gate at all: `GET /site`, `GET /logo`, the two `GET /branding/...` routes, `GET /setup/status` and `POST /setup`. The group also registers nine gated routes outside the sub-routers, each with its own chain: `GET /tags`, the three `GET /categories...` routes, `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, `GET /staff` and `GET /users/lookup`. Their chains are in `buildRouter`; see [[route-map]]. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/server/routes.go#Server.groupsRouter) (src: backend/internal/server/server.go#Server.buildRouter)
17. `RequireRole` answers `401 unauthorized` with no actor and `403 forbidden` for a role not listed; every `RequireMFA` in the router has a `RequireRole` before it, so a caller with no credential is told 401, not "MFA required". Narrower `RequireRole(admin, staff)` gates also run after `RequireMFA` inside some sub-routers. (src: backend/internal/middleware/auth.go#RequireRole) (test: backend/internal/middleware/auth_test.go#TestRequireRole_NoActor_401)
18. `RequireMFA` answers `403 password_change_required` to a session that owes a password change and `403 mfa_required` to one that has not passed its second factor; machine credentials always pass (their actor has `MFAPassed`). With no actor it answers `403 mfa_required`, which is why `RequireRole` must come first; a session that owes a password change gets `password_change_required` before the MFA check. (src: backend/internal/middleware/auth.go#RequireMFA)
19. `RequireResource(r)` checks scope `r:read` for GET and HEAD and `r:write` for every other method, only for machine credentials, after `RequireRole`: a scope narrows a credential and never grants; a missing scope is `403 insufficient_scope`. (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/middleware/auth.go#RequireScope)
20. `DenyMachineCredentials` answers `401 unauthorized` with no actor and `403 session_required` to an API key or OAuth client. `RequireRecentAuth` answers `401 unauthorized` with no actor, `403 session_required` to a machine credential, and `403 reauth_required` to a session whose last proof is too old. `RequirePasswordCurrent` answers `403 password_change_required` to a session that owes a password change, and passes a request with no actor through. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (src: backend/internal/middleware/auth.go#RequirePasswordCurrent)
21. `BuildViewer` runs after the role, MFA and scope gates of the sub-router, so a request those gates refuse pays nothing for it; a viewer that cannot be built answers 500. Narrower role gates inside a sub-router, and `requireTicketAccess`, run after it. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/routes.go#Server.ticketRouter)
22. `requireTicketAccess` resolves `{id}` (UUID or tracking number) once for the whole `/tickets/{id}` subtree and answers 404, the same body as a missing ticket, when the caller may not view it; handlers read the resolved ticket from the context. (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess)

22a. `CleanupOnlyGate` sits after the three credentials and before ActorLimit and the role and MFA gates, on both the `/api/` chain (A10a) and the `/mcp` chain (M12a). A request whose actor carries the restricted flag (`Actor.CleanupOnly`, copied by `SessionAuth` from the session, where the session store computes it from the account's factors at each load) is refused `403 mfa_cleanup_required` unless its "METHOD path" is in `cleanupOnlyAllow`. A request with no actor, or with a machine credential, passes it unchanged. The allow-list holds `GET /api/v1/me`, `POST /api/v1/auth/local/logout`, `POST /api/v1/me/sessions/end-unverified`, the three verify routes (`POST /api/v1/auth/local/mfa/verify`, `POST /api/v1/auth/local/passkey/start`, `POST /api/v1/auth/local/passkey/finish`), the public reads (`GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/*`, `GET /api/v1/setup/status`), the ten guest routes (the seven of the guest router, and the three copy routes `GET` and `POST /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/*`) and `GET /health`. No sign-in route is on it. It does not hold the owner's connected apps. A test pins the list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter)

### The `/mcp` chain

23. `ProtectMCP` wraps the MCP handler, outermost first: (M1) `ClientAddress`, (M2) `securityHeaders`, (M3) chi `RequestID`, (M4) `jsonRecoverer`, (M5) `requestLogger`, (M6) the origin guard, (M7) `mcpEnabled`, (M8) `SessionAuth`, (M9) `APIKeyAuth`, (M10) `BearerAuth`, (M11) `ConnectionAuth`, (M12) `mcpChallenge`, (M12a) `CleanupOnlyGate`, (M13) RequireRole(admin, staff, user), (M14) `RequireMFA`, (M15) `ActorLimit`, (M16) `Provenance`, (M17) `BuildViewer`. (src: backend/internal/server/server.go#Server.ProtectMCP)
24. M7 `mcpEnabled` answers `404 not_found` to every MCP request while the `mcp_enabled` setting is off, before any credential is read, and 500 when the setting cannot be read. (src: backend/internal/server/server.go#Server.mcpEnabled) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPOffIsNotFoundForEveryCaller)
25. M11 `ConnectionAuth` accepts an MCP connection access token and is installed only on the MCP chain, never on `/api/`; M12 adds the `WWW-Authenticate` challenge to a 401 only while MCP connections are on and `BASE_URL` yields an issuer. (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge)
26. The MCP handler caps each request body at 1 MiB (`/mcp`, `/mcp/` and POST `/mcp/message`), serves Streamable HTTP with no server session at `/mcp` and `/mcp/`, and SSE at `/mcp/sse` and `/mcp/message`, where a message must come from the caller that opened the stream. (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/mcp/server.go#MaxRequestBody) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPBodyLimit)

### The OAuth router and the SPA

27. The OAuth router installs `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `oauthRequestLogger` (no cookie fields, no query string) and `oauthCORS`, has no origin guard and no authenticator, and answers in the OAuth error shape. (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (test: backend/internal/server/oauth_review_test.go#TestOAuthCORS_NotOnTheRealMCPChain) That test pins only that CORS is not on `/mcp`; this note cites no test for the order of this chain.
28. The SPA handler has only `securityHeaders` in front of it; it serves an embedded file when one matches, otherwise `index.html` with the head block rewritten per request and `Cache-Control: no-cache`, and refuses API, MCP and OAuth paths with 404, and any dotfile, dot directory or restricted file name (`.env`, `.pem`, source maps and the like) with a plain 404 before the fallback, so only embedded files are ever served. (src: backend/internal/server/spa.go#NewSPAHandler) (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths) The restricted-path refusal is pinned by `TestSPAHandler_RefusesRestrictedPaths` and the ordinary-path fallback by `TestSPAHandler_ServesOrdinaryPaths`, both in `backend/internal/server/spa_restricted_test.go`, which this branch adds.

### Handler to database

29. A handler decodes a JSON body with `decodeJSON`: a body over 1 MiB is `413 request_too_large`, a non-JSON `Content-Type` `415 unsupported_media_type`, an unknown field `400 unknown_field`, an empty body `400 bad_request`. Four routes decode with `decodeOptionalJSON` and read an empty body as `{}`: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`, `POST /guest/resend` and `POST /me/sessions/revoke`. (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/respond.go#decodeOptionalJSON) (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (spec: DESIGN.md, section "One request policy")

> [!question] DESIGN.md says "exactly three" routes read an empty body as `{}` (the first three above). The code has a fourth, `POST /me/sessions/revoke`. Either DESIGN.md is missing it or the route should use `decodeJSON`. (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (spec: DESIGN.md, section "One request policy")
30. A handler calls a concrete domain service method; the service runs a composite write through `ticket.Atomic.InTx`, which begins one transaction, hands the callback a ticket store and an audit store bound to it plus an event collector, writes, for each collected event, one outbox row for each configured channel that carries that event, just before the commit, commits, and then wakes the outbox worker if it queued anything. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/domain/notification/channels.go#Carries) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction") (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow)
31. `InTx` re-runs the whole callback when Postgres aborts the transaction for a deadlock or a serialization failure, with a fresh event collector each attempt. It makes three attempts in all, pausing 10 to 50 ms between them. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/database/dbretry/dbretry.go#Attempts)
32. A handler answers success with `JSON` and failure with `handleError`, which maps domain error values to a status and code and answers anything it does not know with `500 internal_error`, logged at ERROR; every HTTP-level refusal on the `/api/` and `/mcp` chains uses the same envelope `{"error":{"code":"...","message":"..."}}` as `application/json`. The OAuth router answers in the OAuth error shape, and the SPA handler's 404 is plain text (rules 27 and 28). (src: backend/internal/server/respond.go#handleError) (src: backend/internal/apierr/apierr.go#Write) (spec: DESIGN.md, section "One request policy")

## Edge cases

1. A request carries both a valid session cookie and `Authorization: ApiKey <bad key>`: no actor; the key's failure is not rescued by the cookie. (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins)
2. A foreign `Origin` with a valid credential on `/mcp`: refused 403 before authentication, so the answer does not reveal whether the credential was good. (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
3. An MCP connection token with a foreign `Origin`: the origin guard answers first. (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_OriginGuardComesFirst)
4. A connection token while `mcp_enabled` is off: the same plain 404 as every other caller. (test: backend/internal/server/mcp_connection_test.go#TestProtectMCP_OffIsPlain404ForConnectionTokens)
5. No credential at all on `/mcp`: 401 "authentication required", not 403 "MFA required". (test: backend/internal/server/handler_mcp_test.go#TestProtectMCP_UnauthenticatedSaysUnauthorized)
6. A session that has passed the password but not the second factor sends writes: not counted against the account's write budget. (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted)
7. `PATCH /api/v1/tickets/{id}` with no body: read as `{}`, nothing changes, 200. (test: backend/internal/server/handler_update_ticket_emptybody_test.go#TestUpdateTicket_EmptyBodyIsNoChange)
8. The outbox insert fails inside the transaction: the ticket change rolls back too. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange)
9. HSTS is sent only when `BASE_URL` is https. (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS)
10. A restricted session asks for a route outside the cleanup allow-list, such as a ticket list: `403 mfa_cleanup_required`, whatever its role. (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Flows

```mermaid
flowchart LR
    req["Request"] --> mux{"Root mux"}
    mux -->|"/api/, /health"| a1["A1 ClientAddress"] --> a2["A2 RequestID"] --> a3["A3 jsonRecoverer"] --> a4["A4 requestLogger"] --> a5["A5 securityHeaders"] --> a6["A6 origin guard"] --> a7["A7 reputationDeadline"] --> a8["A8-A10 Session, ApiKey, Bearer"] --> a10a["A10a CleanupOnlyGate"] --> a11["A11 ActorLimit"] --> a12["A12 Provenance"] --> sub["Sub-router gates"] --> h["Handler"]
    mux -->|"/mcp, /mcp/"| m1["M1-M6 address, headers, id, recover, log, origin"] --> m7["M7 mcp_enabled"] --> m8["M8-M11 Session, ApiKey, Bearer, Connection"] --> m12["M12-M17 challenge, cleanup gate, role, MFA, ActorLimit, Provenance, Viewer"] --> mh["MCP handler"]
    mux -->|"/.well-known/, /oauth/"| o["address, headers, id, recover, log, CORS"] --> oh["OAuth handlers"]
    mux -->|"other"| s["securityHeaders"] --> sh["SPA handler"]
```

The four chains in order, outermost on the left. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler)

```mermaid
sequenceDiagram
    participant C as Client
    participant CH as /api chain A1-A12
    participant TR as ticketRouter gates
    participant H as handleUpdateTicket
    participant TS as ticket.Service
    participant TX as txrunner.Runner
    participant DB as PostgreSQL
    participant W as outbox worker
    C->>CH: PATCH /api/v1/tickets/{id} + cookie or key
    CH->>CH: address, id, log, headers, origin check
    CH->>DB: SessionAuth / APIKeyAuth / BearerAuth lookup
    CH->>DB: ActorLimit take (write)
    CH->>TR: actor, provenance on context
    TR->>TR: RequireRole, RequireMFA, RequireResource(tickets:write), BuildViewer
    TR->>DB: requireTicketAccess: load ticket, can view?
    TR->>H: ticket on context
    H->>H: decodeOptionalJSON, requireUserIdentity, build Patch
    H->>TS: ValidatePatch(viewer, id, patch)
    H->>TS: Update(id, patch, actor)
    TS->>TS: validate status and classification (before the transaction)
    TS->>TX: InTx(fn)
    TX->>DB: BEGIN
    TX->>DB: fn: lock row, write ticket, history, audit
    TX->>DB: INSERT outbox rows for each channel that carries the event
    TX->>DB: COMMIT
    TX-->>W: Wake()
    TS->>DB: after commit: SLA record, re-read ticket
    TS-->>H: ticket
    H-->>C: 200 JSON (viewer's view) or error envelope
    W->>DB: claim rows, send mail and webhooks
```

One authenticated write end to end: the change, its history, its audit entry and its outbox rows commit together or not at all. (src: backend/internal/server/handler_tickets.go#Server.handleUpdateTicket) (src: backend/internal/domain/ticket/service.go#Service.Update) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)

## Interfaces

### REST

Every `/api/v1` route passes the `/api/` chain; the routes are in [[route-map]]. The example route: `PATCH /api/v1/tickets/{id}`, see [[ticket-lifecycle]].

### MCP tools

Every tool call passes the `/mcp` chain; the tools call the same `Server` doors as the REST handlers. See [[mcp-server]] and [[mcp-tools]].

### UI

Not applicable: the SPA calls these routes through its API client; see [[api-client-and-data]].

## Configuration

- `TRUSTED_PROXIES` (A1, M1, OAuth router): which connecting addresses are proxies. See [[env-vars]].
- `BASE_URL` (A5, A6, M2, M6): the accepted origin and HSTS.
- `ACTOR_RATE_LIMIT_PER_MINUTE` (A11, M15): the per-account write budget.
- `JWT_SECRET` or the generated key (A10, M10): verifies OAuth client tokens.
- Setting `mcp_enabled` (M7). See [[settings-keys]].

## Events and audit

Every write's audit entry carries the provenance stamped by A12 or M16, as re-stamped by the guest router or the MCP handler (rule 14). A change's events go to the outbox inside its transaction (rule 30); see [[events-and-outbox]].

## Security notes

- The origin guard is before authentication so that a refusal says nothing about the credential. (src: backend/internal/server/server.go#Server.buildRouter)
- chi's `RealIP` is deliberately not installed: it would trust an attacker-controlled header for the address every address-keyed limit uses. (src: backend/internal/server/server.go#Server.buildRouter)
- `ProtectMCP` exists because the MCP handler sits on the root mux, outside the API router; mounted bare it was reachable with no credential and no log line. (src: backend/internal/server/server.go#Server.ProtectMCP)
- Details and threats: [[request-policy]], [[headers-and-csp]], [[authn-overview]].

## Tests that pin it

- `backend/internal/server/oauth_server_test.go#TestRootMux_Paths`: root dispatch.
- `backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows`: the origin rule.
- `backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication`: origin before authentication on MCP.
- `backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins`: explicit credential beats the cookie.
- `backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount`: the two budgets.
- `backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON`: the router's 404.
- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_RollsBackWhenTheCallerFails`: the transaction boundary.

## Rebuild checklist

- [ ] C1 tables read or written on the path listed
- [ ] C2 n/a: routes are [[route-map]]; the example route is named
- [ ] C3 the MCP chain is listed; tools are [[mcp-tools]]
- [ ] C4 environment variables and the setting listed
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 provenance and the outbox write listed
- [ ] C7 n/a: no UI here
- [ ] C8 pinning tests named
- [ ] C9 n/a: [[adr-0001-concrete-service-pointers]] explains why handlers call concrete services; [[adr-0003-atomic-takes-audit-store]] why InTx carries the audit store
- [ ] C10 open questions flagged
- [ ] C11 every chain's order and every gate's answer stated here
- [ ] Architecture: the middleware order is a numbered list matching the code (rules 2 and 23); one sequence diagram follows PATCH ticket end to end, including the transaction and the outbox
- [ ] A rebuild answers: no credential on a ticket route 401; foreign Origin 403 `origin_not_allowed` before any credential check; `mcp_enabled` off 404 on `/mcp` for everyone; unknown `/api/` path 404 `no_such_route`; a panic 500 in the envelope.

## Open questions

> [!question] The two chains order the same outer layers differently: `/api/` runs RequestID, recover and logger before `securityHeaders`, while `/mcp` runs `securityHeaders` second, and `/mcp` has no `reputationDeadline`. No test or comment says the difference matters; a rebuilder could unify them. Is the `/api/` order or the `/mcp` order the intended one? (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP)
