---
title: "Code map: backend/internal/server"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/server/*.go
  - backend/internal/server/**/*.go
design_sections:
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - "Rate limits and client addresses (C-05)"
  - "The capability table and the parity matrix (1.3.0)"
  - "One rule per question: the viewer layer (1.3.0)"
migrations: []
openapi_tags: []
aliases: [server package, HTTP layer code map, handlers]
---
# Code map: backend/internal/server

`backend/internal/server` (and its subpackage `server/notify`, which has its own note: [[pkg-notify]])

## Responsibility

This package is the HTTP layer. It owns the router and its root middleware, the per-route guards, the request and response envelope, the handlers for every REST route, the doors that the MCP layer calls, the OAuth and MCP-connection endpoints, the SPA shell, and the wiring of the limiters, the reputation services, the antivirus scanner and the SAML and OIDC providers. Where a rule exists, the handler calls a domain service and maps the service's error to a code (src: backend/internal/server/respond.go#handleError).

It is the largest package in the backend. At HEAD it has 74 non-test Go files at the top level, 41 of them `handler_*.go`, and 486 test files at the top level that contain 2,531 `Test` functions (counted with `grep -h '^func Test' server/*_test.go | wc -l`). The subpackage `server/notify` is separate and is not counted here.

This note does not restate each handler. The feature chapters own the routes ([[ticket-lifecycle]], [[users-and-user-management]] and so on), and the REST contract is in [[error-codes]] and the OpenAPI file.

## Imports

- Used, per `go list` at the pinned sha: `internal/antivirus`, `internal/apierr`, `internal/config`, `internal/database/atreststore`, `internal/database/authstore`, `internal/database/setupstore`, `internal/database/ticketstore`, `internal/database/userstore`, every `internal/domain/*` package the server wires, `internal/middleware`, `internal/mcp`-free (the package does not import `internal/mcp`), `internal/ratelimit`, `internal/reputation`, `internal/safehttp`, `internal/server/notify`, `internal/updatecheck`, `internal/version`, and the third-party routers and SAML library (`chi`, `gorilla/sessions`, `crewjam/saml`).
- Allowed by [[layering-and-dependencies]]: the transport layer may import domain packages and adapters. The import of `internal/database/*` packages is the one place the layering rule is bent: the server imports five database packages directly (`atreststore`, `authstore`, `setupstore`, `ticketstore`, `userstore`). [[layering-and-dependencies]] lists the departures.
- Not imported: `internal/mcp`. `cmd/server` builds the MCP handler and passes it in as a value to `server.ProtectMCP` and `server.NewRootMux`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Server` | type | The HTTP layer's state: concrete service pointers (see [[adr-0001-concrete-service-pointers]]), the limiters, the origin guard, the router, and the SAML and OIDC providers (src: backend/internal/server/server.go#Server). It also holds `secretsAtRest`, what the start check found about stored secrets, and `bg`, a `sync.WaitGroup` that counts background writes the handlers start (src: backend/internal/server/server.go#Server.secretsAtRest) (src: backend/internal/server/server.go#Server.bg). The passkey sign-in's last-use write is one of them. Nothing reads `bg` in production; `Server.WaitBackgroundForTest` waits on it in tests (src: backend/internal/server/export_test.go#Server.WaitBackgroundForTest). |
| `Server.SetSecretsAtRest` | method | Called once by `cmd/server` after the start check and before the listener; the security warnings report what it stored, per process (src: backend/internal/server/handler_admin_settings.go#Server.SetSecretsAtRest) (src: backend/internal/server/handler_admin_settings.go#Server.secretsAtRestStatus). |
| `Server.handleLocalLogin` | method | For an account that may not use a password (SAML enabled and not an administrator), a right password gets the same answer as a wrong one: 401 `invalid_credentials`, counted and tarpitted as a failure. The old 403 `saml_required` answer is gone; the server logs the refusal at INFO (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin). Pinned by (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordAnswersLikeAWrongOne). |
| `Server.handleMFAVerify` | method | A right code whose time step was already accepted is refused with 401 `invalid_mfa_code` and a message that says it was used, and the attempt counts (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify). Pinned by (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce). |
| `Server.handleGetSettings` | method | A machine credential is not shown the session-only settings rows (the SSO configuration), nor their `_set` flags (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings). No test read for this note pins the machine view of the dump. |
| `Server.handleUpdateWebhook`, `webhookPatch.applyTo` | method | An edit that does not send a `secret` to a hook whose stored secret cannot be read is refused with 409 `webhook_secret_unreadable`, and nothing is written; sending a secret, or an empty one, clears the unreadable flag (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook). Pinned by (test: backend/internal/server/handler_webhook_secret_unreadable_http_test.go#TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409). |
| `Option` | type | Functional options, eleven in all: `WithReputationLookup`, `WithPasskeysUnavailable`, `WithAuditStore`, `WithPasswordReset`, `WithSetupStore`, `WithRateLimitStore`, `WithEmailHealth` (`server.go`), `WithConnections` (`connections.go`), `WithEmailTemplates` (`handler_admin_email_templates.go`), `WithWebhookRedeliverer` (`handler_admin_webhook_history.go`) and `WithSiteIcons` (`handler_site_icon.go`) (src: backend/internal/server/server.go#Option) (src: backend/internal/server/connections.go#WithConnections). |
| `New` | func | Builds the `Server`. The options are applied first; then the limiters are created on the store; then the origin guard and the router (src: backend/internal/server/server.go#New). |
| `Server.buildRouter` | method | Builds the root chain, the unknown-path and wrong-method handlers, `GET /health` and the `/api/v1` routes (src: backend/internal/server/server.go#Server.buildRouter). Order below. |
| `Server.ProtectMCP` | method | Builds the MCP chain and its order (src: backend/internal/server/server.go#Server.ProtectMCP). Order below. |
| `Server.mcpEnabled` | method | Answers 404 `not_found` for every MCP request while `mcp_enabled` is off, and 500 when the setting cannot be read (src: backend/internal/server/server.go#Server.mcpEnabled). |
| `NewRootMux` | func | The mux the process serves: `/mcp` and `/mcp/` to the MCP handler, `/api/` and `/health` to the server, `/.well-known/` and `/oauth/` to the OAuth handler, and everything else to the SPA (src: backend/internal/server/rootmux.go#NewRootMux). |
| `securityHeaders` | func | Sets the Content-Security-Policy (unless a handler chose one), `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, HSTS when the cookies are secure, and `Cache-Control: no-store` for the API, OAuth and MCP paths (src: backend/internal/server/security_headers.go#securityHeaders). |
| `originGuard` | type | Refuses a request that carries an `Origin` header other than the origin of `BASE_URL`, whatever its method (the SAML assertion-consumer POST is exempt). Without an `Origin` header, it refuses an unsafe method whose `Sec-Fetch-Site` is anything other than `same-origin` or `none`. The refusal is 403 `origin_not_allowed` and says the same thing whatever credential came with it (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/origin_guard.go#originGuard.refuses). |
| `jsonRecoverer` | func | Recovers a panic, logs it with the stack, and answers 500 `internal_error` when the status line has not gone (src: backend/internal/server/recover.go#jsonRecoverer). |
| `requestLogger` | func | Logs each request at INFO after it completes, with the method, path, status, duration, and whether a session cookie came in and went out. It logs whether a `Set-Cookie` was written, not its value (src: backend/internal/server/server.go#requestLogger). |
| `statusRecorder` | type | Captures the status. It forwards `Flush` and `Unwrap`, because the MCP SSE transport needs the flusher (src: backend/internal/server/server.go#statusRecorder.Flush). |
| `Error`, `JSON` | func | The envelope writers. `Error` calls `apierr.Write` (src: backend/internal/server/respond.go#Error) (src: backend/internal/server/respond.go#JSON). |
| `decodeJSON` | func | Decodes a request body with the rules listed in its comment: 1 MiB cap (`maxJSONBody`), 415 unless `application/json`, 400 `unknown_field` for an undeclared field, and 400 for trailing data (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/respond.go#maxJSONBody). |
| `handleError` | func | Maps a domain error to an HTTP status and a code. The codes it maps are those written in the function, not all codes in the API (src: backend/internal/server/respond.go#handleError). |
| `allowOrRefuse`, `allowQuietly`, `Server.tarpitIfExceeded` | func | The limiter helpers: refuse with 429, count without refusing, or slow down an over-budget login (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded). |
| `Server.buildViewer` | method | Builds the viewer for a signed-in actor, with its scope (src: backend/internal/server/viewer.go#Server.buildViewer). |
| `Server.buildCatalogueViewer` | method | The viewer for the catalogue routes, which may have no actor (the guest form) (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer). |
| `Server.CreateTicket`, `Server.AddReply`, `Server.CreateFollowUp`, `Server.TicketView`, `Server.ListTickets` | method | The doors. REST and MCP both call them (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#Server.TicketView) (src: backend/internal/server/doors.go#Server.ListTickets). |
| `Server.Reputation` services | method | `Server.reputationServices` builds one service per enabled provider, cached per request (src: backend/internal/server/reputation.go#Server.reputationServices). The deadline is `reputationRequestBudget` (5 s) from the start of the request (src: backend/internal/server/reputation.go#reputationDeadline) (src: backend/internal/server/reputation.go#reputationRequestBudget). |
| `Server.scanner` | method | Builds the antivirus client on each call: the scanner address from the admin setting when one is set, else `CLAMAV_ADDR`. It returns the read error of a saved address that cannot be read; `scannerAt` builds the client from an address (src: backend/internal/server/server.go#Server.scanner). |
| `Server.InitOIDC`, `Server.InitSAML`, `Server.RefreshSAML` | method | Start the identity providers at boot, and refresh SAML metadata later (src: backend/internal/server/server.go#Server.InitOIDC) (src: backend/internal/server/server.go#Server.InitSAML) (src: backend/internal/server/server.go#Server.RefreshSAML). |
| `Server.OAuthHandler` | method | The OAuth authorization server's handler, for discovery, registration, consent, the token endpoint and revocation (src: backend/internal/server/oauth_server.go#Server.OAuthHandler). |
| `SPAHandler` | type | Serves the embedded single-page app and injects the shell head (src: backend/internal/server/spa.go#SPAHandler) (src: backend/internal/server/spa.go#NewSPAHandler). |
| `cleanupOnlyAllow` | func | The routes a restricted session may still reach: the cleanup screen's end, `GET /health`, the anonymous site, logo, branding and setup-status reads, `GET /api/v1/me`, the logout and three verify routes, and the ten guest routes (the seven of the guest router and the three copy routes). The connected-apps routes are left out on purpose (a restricted session neither reads nor disconnects apps). It returns a fresh slice on each call (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow). |

### The REST router, in the order the code applies it

`Server.buildRouter` (src: backend/internal/server/server.go#Server.buildRouter) installs these root middlewares in this order. Each one runs before the next:

1. `authmw.ClientAddress(TRUSTED_PROXIES)`. Chi's `RealIP` is deliberately not installed.
2. `chimw.RequestID`.
3. `jsonRecoverer`.
4. `requestLogger`.
5. `securityHeaders(BASE_URL)`.
6. `s.origin.wrap` (the origin guard), before any credential is read.
7. `reputationDeadline`.
8. `authmw.SessionAuth`.
9. `authmw.APIKeyAuth`.
10. `authmw.BearerAuth`.
11. `authmw.CleanupOnlyGate(cleanupOnlyAllow())`.
12. `authmw.ActorLimit`.
13. `authmw.Provenance`.

Then `NotFound` and `MethodNotAllowed` are set on the root, before any `Route` or `Mount`, so that an unknown path answers in the envelope. The per-route guards (`RequireRole`, `RequireScope`, `RequireResource`, `RequireMFA`, `DenyMachineCredentials`, `BuildViewer`) are attached to each group or route, and the unknown-path answer is given before any of them runs. Steps 8-10 only identify the caller; they do not refuse. Step 11 is the first root step after the authenticators, and it refuses: it answers 403 `mfa_cleanup_required` to a restricted session (`Actor.CleanupOnly`) on any route that `cleanupOnlyAllow` does not name. chi runs the root middlewares before it routes, and the unknown-path handler is reached through the same chain, so step 11 also answers an unknown path to a restricted session with 403, not 404. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (The test walks the registered routes; no test pins the unknown-path case.)

The public routes under `/api/v1` are `GET /site`, `GET /logo`, `GET /branding/icons/{file}`, `GET /branding/manifest.webmanifest`, `GET /setup/status` and `POST /setup`. The mounted sub-routers are `/auth`, `/tickets`, `/guest`, `/connect`, `/groups`, `/admin` and `/me`. Nine routes sit directly under `/api/v1` with their own guards. Six need a signed-in account: `GET /tags`, `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, `GET /staff` and `GET /users/lookup`. Three are the public catalogue reads, in one group behind `s.requireSignedInOrGuestsEnabled`, `s.catalogueScope` and `BuildViewer(s.buildCatalogueViewer)`: `GET /categories`, `GET /categories/{id}/types` and `GET /categories/{id}/types/{typeId}/items`. Their guards are on the route lines in (src: backend/internal/server/server.go#Server.buildRouter). The OpenAPI operation for each is in [[capability-table]] and the OpenAPI file. The admin SAML and OIDC configuration reads (`GET /api/v1/admin/saml`, `GET /api/v1/admin/oidc`) carry `authmw.DenyMachineCredentials` as well as their settings guard, so a machine credential cannot read them; the writes already had it (src: backend/internal/server/routes.go#Server.adminRouter).

### The MCP chain, outside the router

`Server.ProtectMCP` (src: backend/internal/server/server.go#Server.ProtectMCP) wraps the MCP handler. Outermost first, the code applies:

1. `authmw.ClientAddress`, `securityHeaders`, `chimw.RequestID`, `jsonRecoverer`, `requestLogger` and `s.origin.wrap`. The origin guard runs before the MCP enabled check.
2. `s.mcpEnabled`, which answers 404 while the setting is off, before any credential is read.
3. `authmw.SessionAuth`, `authmw.APIKeyAuth`, `authmw.BearerAuth`, `authmw.ConnectionAuth` (the connection token is the last authenticator), then `s.mcpChallenge`, then `authmw.CleanupOnlyGate(cleanupOnlyAllow())`, which sits inside the authenticators and outside the role and MFA checks (src: backend/internal/server/server.go#Server.ProtectMCP).
4. `authmw.RequireRole(admin, staff, user)`, `authmw.RequireMFA`, `authmw.ActorLimit`, `authmw.Provenance`, `authmw.BuildViewer(s.buildViewer)`, and then the MCP handler.

The MCP handler is the one `internal/mcp` builds (`cmd/server/main.go`, `mcpSrv.Handler()` is passed to `ProtectMCP`). `cmd/server/main.go` then passes the result to `NewRootMux`.

## Limiters and budgets this package creates

The constructor and the handlers create these limiters over one store (src: backend/internal/server/server.go#New) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters). The windows and limits are the code's; the feature chapter [[rate-limits]] states what each protects.

The key each limiter counts against is set where the limiter is called, in the handler, and is not repeated in this table; the feature chapter [[rate-limits]] lists the keys.

| Limiter (name in the store) | Limit and window | Where it is built |
|---|---|---|
| `loginLimiter` (`auth`) | `AUTH_RATE_LIMIT_PER_MINUTE` (default 10) per 1 minute | (src: backend/internal/server/server.go#New) |
| `guestResendLimiter` (`guest-resend`) | 1 per 5 minutes | (src: backend/internal/server/server.go#New) |
| `guestUploadLimiter` (`guest-upload`) | 1 per hour; the figure is read on each use through `TakeWithLimit` | (src: backend/internal/server/server.go#New) |
| `guestRefusalLimiter` (`guest-refusal`) | `guestRefusalsPerHour` (20) per hour | (src: backend/internal/server/server.go#New), constant in (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) |
| `onBehalfMailLimiter` (`on-behalf`) | `onBehalfMailPerHour` (40) per hour | (src: backend/internal/server/server.go#New), constant in (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) |
| `passwordResetLimiter` (`password-reset`) | 1 per 5 minutes | (src: backend/internal/server/server.go#New) |
| `templateTestLimiter` (`template-test`) | `templateTestsPerWindow` (5) per `templateTestWindow` (10 minutes) | (src: backend/internal/server/server.go#New), constants in (src: backend/internal/server/handler_admin_email_templates.go#templateTestWindow) |
| `actorLimiter` (`actor`) | `ACTOR_RATE_LIMIT_PER_MINUTE` (default 300) per 1 minute | (src: backend/internal/server/server.go#New) |
| `oauthRegisterLimiter`, `oauthRegisterAddrLimiter` | `oauthRegisterPerHour` (20) per hour per address and client name; `oauthRegisterAddrPerHour` (200) per hour per address whatever the name (constants in `server/connections.go`) | (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) |
| `oauthAuthorizeLimiter` | `oauthAuthorizePerMinute` (60) per 1 minute | (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) |
| `oauthTokenLimiter` | `OAUTH_RATE_LIMIT_PER_MINUTE` (default 600) per 1 minute | (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) |
| `oauthRevokeLimiter` | `oauthRevokePerMinute` (600) per 1 minute | (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) |
| `connectPageLimiter` | `connectPagePerMinute` (60) per 1 minute | (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) |

(src: backend/internal/server/server.go#New) builds the limiters after the options have run, so an option such as `WithRateLimitStore` can supply the store first. When no store is supplied, the code uses `unconfiguredRateStore`, which returns an error for every call (src: backend/internal/server/server.go#unconfiguredRateStore).

## Who calls it

- `cmd/server/main.go` calls `server.New` (line 518), `SetSecretsAtRest` (line 557), `ProtectMCP` (line 575), `NewRootMux` (line 578), `updatecheck.New` (line 609) and `replyindex.New` (line 615) in goroutines. It also runs the SLA, connection-cleanup and audit-retention sweeps, which are wired in `cmd/server`, not here.
- `server/notify` is imported by `cmd/server` and by `server` (both are importers in the measured graph). See [[pkg-notify]].
- `internal/mcp` is not imported by this package.

## Tests

The cleanup gate (S1) is pinned by `backend/internal/server/cleanup_gate_routes_test.go`: `TestCleanupOnlyAllow_IsPinned` (the allow-list, exactly) and `TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused` (every registered route outside the list is refused, and the walk has more than 100 routes). `backend/internal/server/cleanup_gate_test.go` covers what a restricted session may reach and how it is lifted, for example `TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot` and `TestCleanupGate_MCPChainRefusesARestrictedSession`.

The package's tests are HTTP tests and integration tests. Many of them need Postgres through `testutil`; this note did not run any of them. Names read for this note:

- (test: backend/internal/server/requester_fields_enforced_test.go#TestRequesterResponses_MCP): the requester path through the MCP tools. Its body was not read; the name is cited as a pointer only.
- (test: backend/internal/server/handler_admin_settings_null_test.go#TestSettings_NullIsRefusedForToggleAddressAndTypes) (test: backend/internal/server/handler_admin_settings_damaged_test.go#TestSettings_ReputationRefusalsAreUnchanged): cited through [[settings-keys]], which read them.
- (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_UnreadableSecretRefusesEditsWithoutSecret): the edit refusal at the patch level. (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_NewSecretUnpauses): a new secret, or an empty one, clears the unreadable flag.
- (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce): a TOTP code is accepted once for a sign-in half session and for an S1 restricted session. (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_TheEnrolmentCodeCannotBeReused): the enrolment code cannot be reused.
- (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordIsCounted): a right password for a SAML-only account is counted as a failure. (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_AdministratorStillSignsIn): an administrator still signs in with a password.
- (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured): an unreadable OIDC client secret means OIDC is not configured.
- No test read for this note pins the order of the root middlewares or the MCP chain. The order is cited to the code and to [[request-lifecycle]]. The middleware-level tests are in [[pkg-middleware]].

## Chapters it serves

Every feature chapter has its handler in this package. The cross-cutting ones are [[request-lifecycle]], [[errors-and-envelope]], [[authn-overview]], [[viewer-layer]], [[capability-table]], [[parity-matrix]], [[mcp-server]], [[mcp-connections]], [[rate-limits]], [[attachment-reputation]], [[settings]] and [[setup-and-first-run]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The router order above matches [[request-lifecycle]] (C11, and the architecture rule about the middleware order)
- [ ] Every REST route is listed in its feature chapter with its operationId (C2); this note does not list them all

## Open questions

> [!question] (src: backend/internal/server/server.go#Server.buildRouter) comments that `chimw.RealIP` is not installed because it would take a forged address from `X-Forwarded-For`. The code uses `ClientAddress`, which reads that header only from a proxy listed in `TRUSTED_PROXIES`. This note states the code; no disagreement with DESIGN.md was found in the sections read.

> [!question] `server` imports `internal/database/atreststore`, `authstore`, `setupstore`, `ticketstore` and `userstore` directly. [[layering-and-dependencies]] records these as departures from the rule that the transport does not import the database. That note decides the question; this note does not.
