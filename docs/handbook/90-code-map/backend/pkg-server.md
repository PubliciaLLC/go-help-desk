---
title: "Code map: backend/internal/server"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/*.go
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

It is the largest package in the backend. At the pinned sha it has 81 non-test Go files at the top level, 46 of them `handler_*.go`, and 548 test files at the top level that contain 2,755 `Test` functions (counted with `ls` and `grep -h '^func Test' server/*_test.go | wc -l`). The router it builds holds 218 routes (method and path pairs) served by 208 distinct handler functions, counted by walking the chi router with the same helper the OpenAPI test uses (`walkRouter` over `routeOnlyServer`). The OpenAPI file documents 226 operations: those 218 plus 8 root OAuth operations that `OAuthHandler` serves (see [[route-map]]) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute). The subpackage `server/notify` is separate and is not counted here.

This note does not restate each handler. The feature chapters own the routes ([[ticket-lifecycle]], [[users-and-user-management]] and so on), and the REST contract is in [[error-codes]] and the OpenAPI file.

## Imports

- Used, per `go list` at the pinned sha: `internal/antivirus`, `internal/apierr`, `internal/config`, `internal/database` (for `StorableText`), `internal/database/atreststore`, `authstore`, `setupstore`, `ticketstore` and `userstore`, 24 `internal/domain/*` packages (`admin`, `attachment`, `audit`, `auth`, `cannedresponse`, `capability`, `catalogue`, `category`, `connection`, `customfield`, `dashboard`, `emailtemplate`, `group`, `notification`, `passwordreset`, `plugin`, `registration`, `report`, `siteicon`, `sla`, `tag`, `ticket`, `user`, `viewer` and `webauthn`), `internal/middleware`, `internal/ratelimit`, `internal/reputation`, `internal/safehttp`, `internal/server/notify`, `internal/ui`, `internal/updatecheck`, `internal/version`, and outside the module `chi`, `gorilla/sessions`, `crewjam/saml`, `go-qrcode`, `golang.org/x/image/bmp`, `golang.org/x/net/publicsuffix` and `golang.org/x/sync/singleflight`. The package does not import `internal/mcp`.
- Allowed by [[layering-and-dependencies]]: the transport layer may import domain packages and adapters. The import of `internal/database/*` packages is the one place the layering rule is bent: the server imports six database packages directly (the core `database`, `atreststore`, `authstore`, `setupstore`, `ticketstore`, `userstore`). [[layering-and-dependencies]] lists the departures.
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
| `Server.handleLocalLogin`, `Server.countFailedSignIn` | method | Sign-in fails closed on a fault (#741, #742). The SAML-enabled switch is read before the password is checked, and a failed read is a 500 that counts no failure. A failure of `VerifyPasswordForSignIn` that is not one of the four known outcomes (no such address, a wrong password, a disabled account, a local sign-in not allowed) is a logged 500 `internal_error` (the SQLSTATE only, never the address), is not counted, and is not a wrong password, so the answer does not depend on whether the address has an account. A wrong password counts one failure against the typed address's budget through `countFailedSignIn`: over budget is 429 with `Retry-After`; the attempt that takes the count to the limit, for an address with an account, writes a `login_throttled` audit entry in the background (`count` and `window_seconds`), off the response path so the answer is as fast as for an address with no account. The MFA-required and passkey-required policy reads in the same handler are 500s on a fault (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/handler_auth.go#signInFailureIsFault) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordIsCounted). |
| `Server.handleSaveOIDCConfig`, `metadataURLRefusal`, `storableClaims` | method, func | Three input guards on the single sign-on routes. A `PUT /admin/oidc` that holds a NUL byte or invalid UTF-8 in the issuer URL, client id or client secret is refused as a validation error before the lock or any write (the column is `jsonb`, which cannot hold a NUL) (#747). The reload warning no longer echoes what the issuer URL answered, so the reply holds no text from a remote server (#744): it says only that the identity provider could not be reached. A SAML metadata URL set in a request must be `https` (400 `invalid_url`), before the lock, the merge and any fetch, because the metadata decides whose signature signs anyone in (#746); a URL already stored is not judged again at a save. The OIDC callback refuses a token whose subject or name claims Postgres cannot store with `invalid_id_token`, before anything is looked up or written. The allowed-domain list and the SAML switch are read with a fault-aware reader, and a fault is an internal failure of the sign-in, not a refusal of the person (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (src: backend/internal/server/handler_oidc.go#storableClaims). |
| `Server.writeAuditInBackground`, `backgroundWriteTimeout` | method, const | Writes an audit entry (or a passkey's last use) off the response path on a context detached from the request and bounded by 10 seconds, counted in `Server.bg` (src: backend/internal/server/handler_auth.go#Server.writeAuditInBackground) (src: backend/internal/server/handler_passkeys.go#backgroundWriteTimeout). |
| `Server.handleLogout` | method | Always expires the cookie (`MaxAge` -1), whatever happened to the row: a session that cannot be read or deleted is a logged 500 `internal_error`, never a 204, and it reaches the handler through `SessionAuth`'s one exception, `POST` on `middleware.LogoutPath` (src: backend/internal/server/handler_auth.go#Server.handleLogout) (src: backend/internal/middleware/auth.go#LogoutPath). |
| `APIKeyLookup`, `Server.oauthClientLookup` | func, method | The lookups handed to the API-key and bearer middleware. They return `found` and a fault separately: a key or client that is absent or whose owner is gone is not found (the request passes on unauthenticated); any other error is a fault, which the middleware answers 500 (#742). `cmd/server` calls `APIKeyLookup` (src: backend/internal/server/credential_lookup.go#APIKeyLookup) (src: backend/internal/server/credential_lookup.go#Server.oauthClientLookup). |
| `Server.PrepareCCMail`, `Server.PrepareGuestLink` | method | The two send-time steps the email channel runs before it sends (see [[pkg-notify]]). `PrepareCCMail` re-reads the switches, the copy row and the account, charges the copy row's mail budget (`ccMailPerHour` and `ccStaffMailPerHour`, 10 each an hour, per copy row), makes the copy's own link, and returns `notify.ErrCCBudgetSpent` when the budget is spent (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail). |
| `Server.ccDeps` and the copy handlers | method | Builds the `ticket.CCDeps` the ticket service reads and spends (the copy limits in the settings, the four budgets `ccAddLimiter`, `ccStaffLimiter`, `ccTargetLimiter` and `ccGuestLimiter`, the account behind an address, and the guest position's rule). The copy routes are in `handler_ccs.go` (the shape of an answer is the caller's persona: staff see the tier, flags and account; a requester sees addresses and what it may remove; a copy sees its own row only), `handler_me_cc_link.go` (`POST /api/v1/me/cc-link`, trading a copy link for the ticket it opened, session only, with one generic 404 for every miss), and `handler_proof_convert.go` (`convertCopies`, which links email-only copy rows to an account after it proves the address by signup, password reset, OIDC or SAML) (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (src: backend/internal/server/handler_me_cc_link.go#Server.handleMeCCLink) (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies). |
| `ccLinkMayReach` | func | The position rule for a copy's own link, read by the guest-route gates in `handler_guest_position.go`: the switch that turns copy recipients off ends every copy link; a guest's ticket needs guest submission; an account's ticket needs copy recipients only or guest submission (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach). |
| `refuseCatchAllGroup`, `catchAllOf` | func | The group set as the routing catch-all cannot be archived or deleted: 409 `group_is_auto_assign`; a setting that cannot be read is a 500. A group a ticket holds is not deleted: `handleError` maps `group.ErrInUse` to 409 `group_in_use` ("archive it instead") (src: backend/internal/server/handler_admin_groups_catchall.go#Server.refuseCatchAllGroup) (src: backend/internal/server/respond.go#handleError). |
| `Option` | type | Functional options, eleven in all: `WithReputationLookup`, `WithPasskeysUnavailable`, `WithAuditStore`, `WithPasswordReset`, `WithSetupStore`, `WithRateLimitStore`, `WithEmailHealth` (`server.go`), `WithConnections` (`connections.go`), `WithEmailTemplates` (`handler_admin_email_templates.go`), `WithWebhookRedeliverer` (`handler_admin_webhook_history.go`) and `WithSiteIcons` (`handler_site_icon.go`) (src: backend/internal/server/server.go#Option) (src: backend/internal/server/connections.go#WithConnections). |
| `New` | func | Builds the `Server`. The options are applied first; then the limiters are created on the store; then the origin guard and the router (src: backend/internal/server/server.go#New). |
| `Server.buildRouter` | method | Builds the root chain, the unknown-path and wrong-method handlers, `GET /health` and the `/api/v1` routes (src: backend/internal/server/server.go#Server.buildRouter). Order below. |
| `Server.ProtectMCP` | method | Builds the MCP chain and its order (src: backend/internal/server/server.go#Server.ProtectMCP). Order below. |
| `Server.mcpEnabled` | method | Answers 404 `not_found` for every MCP request while `mcp_enabled` is off, and 500 when the setting cannot be read (src: backend/internal/server/server.go#Server.mcpEnabled). |
| `NewRootMux` | func | The mux the process serves: `/mcp` and `/mcp/` to the MCP handler, `/api/` and `/health` to the server, `/.well-known/` and `/oauth/` to the OAuth handler, and everything else to the SPA (src: backend/internal/server/rootmux.go#NewRootMux). |
| `securityHeaders` | func | Sets the Content-Security-Policy (`defaultCSP`, unless a handler chose one; the logo response chooses `logoCSP`, a sandbox), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, HSTS (`max-age=31536000`) when the cookies are secure, and `Cache-Control: no-store` for `/api/`, `/oauth/` and `/mcp` paths. It wraps the SPA handler too, because that handler is mounted outside the chi chain (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/security_headers.go#defaultCSP) (src: backend/internal/server/security_headers.go#logoCSP). |
| `originGuard` | type | Refuses a request that carries an `Origin` header other than the origin of `BASE_URL`, whatever its method (the SAML assertion-consumer POST is exempt). Without an `Origin` header, it refuses an unsafe method whose `Sec-Fetch-Site` is anything other than `same-origin` or `none`. The refusal is 403 `origin_not_allowed` and says the same thing whatever credential came with it (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/origin_guard.go#originGuard.refuses). |
| `jsonRecoverer` | func | Recovers a panic, logs it with the stack, and answers 500 `internal_error` when the status line has not gone (src: backend/internal/server/recover.go#jsonRecoverer). |
| `requestLogger` | func | Logs each request at INFO after it completes, with the method, path, status, duration, and whether a session cookie came in and went out. It logs whether a `Set-Cookie` was written, not its value (src: backend/internal/server/server.go#requestLogger). |
| `statusRecorder` | type | Captures the status. It forwards `Flush` and `Unwrap`, because the MCP SSE transport needs the flusher (src: backend/internal/server/server.go#statusRecorder.Flush). |
| `Error`, `JSON` | func | The envelope writers. `Error` calls `apierr.Write` (src: backend/internal/server/respond.go#Error) (src: backend/internal/server/respond.go#JSON). |
| `decodeJSON` | func | Decodes a request body with the rules listed in its comment: 1 MiB cap (`maxJSONBody`), 415 unless `application/json`, 400 `unknown_field` for an undeclared field, and 400 for trailing data (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/respond.go#maxJSONBody). |
| `handleError` | func | Maps a domain error to an HTTP status and a code. The codes it maps are those written in the function, not all codes in the API. Since #740 a commit whose outcome is unknown (`ticket.ErrCommitUnknown`) is 500 `outcome_unknown` ("the change may have been saved; check before trying again"), not `internal_error`, because a client that retries blindly would file the ticket, reply or copy twice; the MCP answer carries the same words and the two change together. A refused copy (`ccAnswerErr`) is the neutral 422, the 409s and the 429 of a budget (src: backend/internal/server/respond.go#handleError). |
| `allowOrRefuse`, `allowQuietly`, `Server.tarpitIfExceeded` | func | The limiter helpers: refuse with 429, count without refusing, or slow down an over-budget login (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded). |
| `Server.buildViewer` | method | Builds the viewer for a signed-in actor, with its scope (src: backend/internal/server/viewer.go#Server.buildViewer). |
| `Server.buildCatalogueViewer` | method | The viewer for the catalogue routes, which may have no actor (the guest form) (src: backend/internal/server/viewer.go#Server.buildCatalogueViewer). |
| `Server.CreateTicket`, `Server.AddReply`, `Server.CreateFollowUp`, `Server.TicketView`, `Server.ListTickets` | method | The doors. REST and MCP both call them (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#Server.TicketView) (src: backend/internal/server/doors.go#Server.ListTickets). |
| `Server.Reputation` services | method | `Server.reputationServices` builds one service per enabled provider, cached per request (src: backend/internal/server/reputation.go#Server.reputationServices). The deadline is `reputationRequestBudget` (5 s) from the start of the request (src: backend/internal/server/reputation.go#reputationDeadline) (src: backend/internal/server/reputation.go#reputationRequestBudget). |
| `Server.scanner` | method | Builds the antivirus client on each call: the scanner address from the admin setting when one is set, else `CLAMAV_ADDR` (src: backend/internal/server/server.go#Server.scanner). |
| `Server.InitOIDC`, `Server.InitSAML`, `Server.RefreshSAML` | method | Start the identity providers at boot, and refresh SAML metadata later (src: backend/internal/server/server.go#Server.InitOIDC) (src: backend/internal/server/server.go#Server.InitSAML) (src: backend/internal/server/server.go#Server.RefreshSAML). |
| `Server.OAuthHandler` | method | The OAuth authorization server's handler, for discovery, registration, consent, the token endpoint and revocation (src: backend/internal/server/oauth_server.go#Server.OAuthHandler). |
| `SPAHandler` | type | Serves the embedded single-page app and injects the shell head. Its order of answers is in [[pkg-ui]]: `/api/`, `/mcp/`, `/oauth/` and `/.well-known/` are a plain 404; a path with a dot element (`..`, `/.env`, `/a/.git/config`, percent-encoded forms) or a restricted file kind (`ui.RestrictedFile`) is a 404 before the fallback and never the app shell (#735); then `theme-init.js`, then the shell or the file (src: backend/internal/server/spa.go#SPAHandler) (src: backend/internal/server/spa.go#NewSPAHandler) (src: backend/internal/server/spa.go#restrictedRequest). |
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

The key each limiter counts against is set where the limiter is called, in the handler, and is not repeated in this table; the feature chapter [[rate-limits]] lists the keys. The OAuth limiters key on `oauthLimitKey`: the address `ClientAddress` decided, with an IPv6 address reduced to its /64 (one subscriber owns a whole /64) and an IPv4-mapped address counted as the IPv4 one; an address that is not an IP is one shared bucket (src: backend/internal/server/connections.go#Server.oauthLimitKey).

| Limiter (name in the store) | Limit and window | Where it is built |
|---|---|---|
| `loginLimiter` (`auth`) | `AUTH_RATE_LIMIT_PER_MINUTE` (default 10) per 1 minute; negative refused at start (#741) | (src: backend/internal/server/server.go#New) |
| `guestResendLimiter` (`guest-resend`) | 1 per 5 minutes | (src: backend/internal/server/server.go#New) |
| `guestUploadLimiter` (`guest-upload`) | 1 per hour; the figure is read on each use through `TakeWithLimit` | (src: backend/internal/server/server.go#New) |
| `guestReplyLimiter` (`guest-reply`) | `guestReplyPerHour` (20) per hour, per ticket (#741: a guest's own link has no account to key on); a refused reply is not stored | (src: backend/internal/server/server.go#New), constant in (src: backend/internal/server/cc_mail.go#guestReplyPerHour) |
| `ccMailLimiter` (`cc-mail`), `ccStaffMailLimiter` (`cc-mail-staff`) | `ccMailPerHour` and `ccStaffMailPerHour` (10 each) per hour, per copy row: the first for a change a copy made, the second for every other change; a mail over budget is settled unsent | (src: backend/internal/server/server.go#New), constants in (src: backend/internal/server/cc_mail.go#ccMailPerHour) |
| `ccReplyLimiter` (`cc-reply`) | `ccReplyPerHour` (20) per hour, per copy row's link; charged at the guest reply door by `chargeCopyReply` | (src: backend/internal/server/server.go#New), constant in (src: backend/internal/server/cc_mail.go#ccReplyPerHour) |
| `ccAddLimiter` (`cc-add`), `ccStaffLimiter` (`cc-add-staff`), `ccTargetLimiter` (`cc-target`), `ccGuestLimiter` (`cc-add-guest`) | nominal limit 1 each; the figures are read from the settings on each use through `TakeWithLimit`: a requester's adds an hour, a staff member's adds an hour, each address's new requester-side copies a day (24 hours) and the guest side's adds a day (24 hours) | (src: backend/internal/server/server.go#New) |
| `guestRefusalLimiter` (`guest-refusal`) | `guestRefusalsPerHour` (20) per hour | (src: backend/internal/server/server.go#New), constant in (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) |
| `onBehalfMailLimiter` (`on-behalf`) | `onBehalfMailPerHour` (40) per hour, per staff member (never per address). Spent by a ticket filed with `reporter_email`, and since #741 by a staff follow-up that mails a guest address (`chargeGuestFollowUp` in `doors.go`) | (src: backend/internal/server/server.go#New), constant in (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) |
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

- `cmd/server/main.go` (`run`) calls `server.New`, `SetSecretsAtRest`, `InitSAML`, `InitOIDC`, `ProtectMCP`, `NewRootMux`, `NewSPAHandler` and `APIKeyLookup`, and builds the outbox senders from `PrepareGuestLink`, `PrepareCCMail` and `SendPasswordReset`. It also runs the SLA, connection-cleanup and audit-retention sweeps and starts the goroutines, which are wired in `cmd/server`, not here (src: backend/cmd/server/main.go#run).
- `server/notify` is imported by `cmd/server` and by `server` (both are importers in the measured graph). See [[pkg-notify]].
- `internal/mcp` is not imported by this package; `cmd/server` passes the MCP handler to `ProtectMCP` as a value. The doors (`CreateTicket`, `AddReply`, `CreateFollowUp`, `TicketView`, `ListTickets`) are this package's methods, passed to `mcp.New` as its `Doors`.

## Tests

The cleanup gate (S1) is pinned by `backend/internal/server/cleanup_gate_routes_test.go`: `TestCleanupOnlyAllow_IsPinned` (the allow-list, exactly) and `TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused` (every registered route outside the list is refused, and the walk has more than 100 routes). `backend/internal/server/cleanup_gate_test.go` covers what a restricted session may reach and how it is lifted, for example `TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot` and `TestCleanupGate_MCPChainRefusesARestrictedSession`.

The package's tests are HTTP tests and integration tests. Many of them need Postgres through `testutil`; this note did not run any of them. Names read for this note:

- (test: backend/internal/server/requester_fields_enforced_test.go#TestRequesterResponses_MCP): the requester path through the MCP tools. Its body was not read; the name is cited as a pointer only.
- (test: backend/internal/server/handler_admin_settings_null_test.go#TestSettings_NullIsRefusedForToggleAddressAndTypes) (test: backend/internal/server/handler_admin_settings_damaged_test.go#TestSettings_ReputationRefusalsAreUnchanged): cited through [[settings-keys]], which read them.
- (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_UnreadableSecretRefusesEditsWithoutSecret): the edit refusal at the patch level. (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_NewSecretUnpauses): a new secret, or an empty one, clears the unreadable flag.
- (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce): a TOTP code is accepted once for a sign-in half session and for an S1 restricted session. (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_TheEnrolmentCodeCannotBeReused): the enrolment code cannot be reused.
- (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordIsCounted): a right password for a SAML-only account is counted as a failure. (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_AdministratorStillSignsIn): an administrator still signs in with a password.
- (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured): an unreadable OIDC client secret means OIDC is not configured.
- (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved): an unknown commit is 500 `outcome_unknown` (#740).
- (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnAPIKeyLookupFaultIs500) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnUnknownKeyIsStill401) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_ADeleteFaultIs500AndClearsTheCookie): a credential or session fault is a 500, an unknown key is still a 401, and logout always expires the cookie (#742).
- (test: backend/internal/server/login_tarpit_test.go#TestLoginTarpit_SlowsAnOverBudgetAccount) (test: backend/internal/server/login_tarpit_test.go#TestLoginTarpit_TheRightPasswordStillGetsIn): the tarpit slows an over-budget account and a right password still signs in.
- (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64): an IPv6 client is counted by its /64 (#741).
- (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_StaffFollowUpOfAGuestTicketSpendsTheOnBehalfBudget) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_StaffFollowUpOfAnAccountTicketIsNotCharged): the on-behalf unit is spent for a guest ticket only (#741).
- (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_ServesOrdinaryPaths): the SPA dot guard and restricted files (#735); the cases are in [[pkg-ui]].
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
