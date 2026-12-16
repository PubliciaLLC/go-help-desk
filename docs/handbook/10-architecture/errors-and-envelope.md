---
title: Errors and the error envelope
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/apierr/apierr.go
  - backend/internal/server/respond.go
  - backend/internal/server/recover.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/doors.go
  - backend/internal/server/handler_ccs.go
  - backend/internal/server/oauth_server.go
  - backend/internal/server/connections.go
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/actorlimit.go
  - backend/internal/middleware/cleanup_gate.go
  - backend/internal/middleware/connection.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/middleware/reauth.go
  - backend/internal/middleware/viewer.go
  - backend/internal/mcp/server.go
design_sections:
  - One request policy
  - REST API
  - MCP Interface
  - OAuth token endpoint (C-09)
  - Endpoints
  - The capability table and the parity matrix (1.3.0)
migrations: []
openapi_tags: []
aliases: [error envelope, apierr, handleError, error shape]
---
# Errors and the error envelope

This note says how the server refuses a request: the one JSON shape the API's refusals use, how
domain errors become HTTP status codes, the rules for `401`, `403` and `404`, how a fault
(something broken on the server, not something the caller did) is told apart from a refusal,
which answers are deliberately not the envelope, and where errors are logged. It is for
backend engineers adding a handler or a domain error, and for client authors.

**Spec:** `DESIGN.md`, section "One request policy" (part 3, "One error shape"), and the
error paragraphs of "REST API", "MCP Interface" and "OAuth token endpoint (C-09)". This note
maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the envelope writer, the request-body decoder's refusals, the domain-error-to-HTTP map,
the words the authentication middleware writes, the router's own 404 and 405, the panic
answer, faults answered `500`, the unknown-commit answer, the status-code conventions, the
exceptions, logging at the boundary.

Out: the complete list of codes with each route that raises them ([[error-codes]]); request
policy (origin guard, body rules) as a security control ([[request-policy]]); who may call
what ([[capability-table]], [[parity-matrix]]); rate-limit budgets ([[rate-limits]]); how a
transaction reports its commit ([[transactions-and-atomic]]); the copy-recipient rules behind
the copy refusals ([[copy-recipients]]); the order of the middleware ([[request-lifecycle]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[copy-reach]] for what a copy recipient sees at each copy reach; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Envelope**: `{"error":{"code":"...","message":"..."}}` served as `application/json`.
- **Code**: a stable, machine-readable string such as `not_found`. Clients may branch on it.
- **Message**: human-readable text. Not stable; clients must not branch on it.
- **Sentinel error**: an exported `Err...` value in a domain package that a handler maps to a
  status with `errors.Is`.
- **Refusal and fault**: a refusal is the system working as designed (the caller may not, the
  input is wrong, the state does not allow it) and is a `4xx` with a specific code. A fault is
  a read or write that failed on a healthy request and is `500`; the cause goes to the log and
  never to the caller. The two are kept apart so that an outage does not read as a revoked key, a
  missing ticket or a switch that is off.
- **Invisible ticket**: a ticket that exists but the caller may not see; it answers exactly
  as a missing one. See [[glossary#Viewer]].

The words the authentication middleware writes (the layers that run before a handler):

| Status | Code | Message | Written by |
|---|---|---|---|
| 401 | `unauthorized` | "authentication required" | `RequireRole`, `RequireScope`, `DenyMachineCredentials`, `RecentAuthOrRefuse` |
| 403 | `forbidden` | "insufficient permissions" | `RequireRole` (a role not in the route's set) |
| 403 | `insufficient_scope` | "this credential does not carry the `<scope>` scope" | `RequireScope` |
| 403 | `session_required` | "this action requires a signed-in session, not an API key or OAuth client" | `DenyMachineCredentials`, `RecentAuthOrRefuse` |
| 403 | `mfa_required` | "MFA verification required" | `RequireMFA`, `RequireMFAOrPasswordChange` |
| 403 | `password_change_required` | "the password must be changed before anything else" | `RequireMFA`, `RequirePasswordCurrent` |
| 403 | `reauth_required` | "Confirm it's you to continue." | `RecentAuthOrRefuse` |
| 403 | `mfa_cleanup_required` | "This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it." | `CleanupOnlyGate` |
| 403 | `origin_not_allowed` | names the received origin and the configured one | the origin guard |
| 429 | `rate_limited` | "too many attempts; please wait and try again" | `ActorLimit` |
| 500 | `internal_error` | "an internal error occurred" | the authentication layers on a fault (rule 23) |

## Data

Not applicable: errors read and write no table.

## Rules

1. Every HTTP-level refusal that this server's own code writes under `/api/` and `/mcp` is written by `apierr.Write`, which sets `Content-Type: application/json`, writes the status, then the JSON envelope followed by a newline; the exact bytes for a 404 are `{"error":{"code":"not_found","message":"not found"}}` plus `\n`. The exceptions are the OAuth root endpoints (rule 18), the SAML library's own answers (rule 19), the plain-text file routes (rule 20), the MCP library's own transport answers (rule 21), the attachment download's `http.ServeContent` answers (an unsatisfiable `Range` is `416` plain text "invalid range: failed to overlap"; a failed `If-Match` or `If-Unmodified-Since` precondition is a `412` with no body) and the two answers that add members to the envelope (rule 25). (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes) (spec: DESIGN.md, section "One request policy")
2. `apierr` imports nothing from the application, so middleware, handlers and the MCP layer all use it; `server.Error` is the same function under the name handlers use. (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/respond.go#Error)
3. A source-scan test fails on any `http.Error` or `http.NotFound` call in the non-test files of `internal/server` and `internal/middleware` other than three allow-listed files: `handler_logo.go` (1 call), `handler_site_icon.go` (2) and `spa.go` (3: a path under `/api/`, `/mcp/`, `/oauth/` or `/.well-known/` reaching the SPA handler, a dotfile or restricted file name, and a missing `theme-init.js`). The test also fails when a listed file holds fewer calls than its entry, so the list cannot go stale. It reads only the top level of those two directories, not a subdirectory such as `internal/server/notify`, and it cannot see the plain-text answers of a library (rules 19 and 21) or of `http.ServeContent` (rule 1). (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters) (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP)
4. `handleError` maps domain sentinels to HTTP with `errors.Is` or `errors.As`, testing them in a fixed order, and anything it does not recognise becomes `500 internal_error` with the fixed message "an internal error occurred"; the fall-through logs "internal error" at ERROR with the error, and so does the `outcome_unknown` branch (rule 27). The first branch maps twelve not-found sentinels to `404 not_found`: `userstore.ErrNotFound`, `user.ErrNotFound`, `ticketstore.ErrNotFound` (the same value as `ticket.ErrNotFound`), `cannedresponse.ErrNotFound`, `tag.ErrNotFound`, `ticket.ErrStatusNotFound`, `group.ErrNotFound`, `auth.ErrNotFound`, `plugin.ErrNotFound`, `category.ErrNotFound`, `customfield.ErrNotFound` and `sla.ErrNotFound`. The order matters where one sentinel is a kind of another or where an error can match two: the not-found group comes first; `user.ErrEmailTaken` is tested before the validation group, of which it is a kind; a `*ticket.ReopenRefusedError` is tested before `ticket.ErrClosed`; and `capability.ErrSessionRequired` is tested before `capability.ErrForbidden`. The copy refusals (rule 26) come after `ticket.ErrForbidden` and before `ticket.ErrCommitUnknown`. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
5. For most recognised sentinels the message is the error's own text (`err.Error()`), which domain and store code write for the caller. Fixed text is written instead for: `session_ended` ("Your session has ended. Sign in again.", for `errSessionEnded`, `user.ErrSessionStale` and `webauthn.ErrSessionStale`); `ticket_not_closed` ("this applies only to a closed ticket"); `follow_up_exists` ("this ticket already has a follow-up"); `reporter_deleted` ("the account that reported this ticket has been deleted: restore the account, or open a new ticket"); `ticket_closed` when the error is `ticket.ErrClosed` ("this ticket is closed"); `link_already_exists` ("this link already exists"); `group_in_use` ("This group is used by tickets, so it cannot be deleted. Archive it instead."); `forbidden` for `ticket.ErrForbidden` ("you do not have permission to perform this action"); and `forbidden` or `session_required` for a capability refusal whose table cell has no words of its own (the cell's words are used when it has some). `outcome_unknown` (`ticket.ErrCommitUnknown`) writes its fixed "the change may have been saved; check before trying again". Two codes write the bare sentinel's text, not the wrapped error's: `cannot_link_self` (`ticket.ErrSelfLink`) and `reopen_window_closed` (`ticket.ErrReopenWindowClosed`). A `500` from `handleError` never echoes the error (rule 29 lists the handlers that write their own `500`). (src: backend/internal/server/respond.go#handleError)
6. No credential, or one that does not authenticate, is `401 unauthorized` "authentication required", written by the first gate a route installs (`RequireRole`, then `RequireScope` and the others). A credential that cannot be looked up because the store failed is not this: it is a fault (rule 23). A session ended by an account recovery while the request was in flight is `401 session_ended`. `RequireMFA` and `RequireMFAOrPasswordChange` also answer a request with no actor `403 mfa_required`; in `routes.go` and `server.go` `RequireRole` is installed before them on every route that carries them (the catalogue group checks for an actor first), so a caller with no credential meets the `401` first. (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnUnknownKeyIsStill401)
7. An authenticated caller refused by role, capability or a domain permission check is `403 forbidden`: "insufficient permissions" from `RequireRole`; a capability refusal uses the cell's own words when it has some; `ticket.ErrSystemStatusImmutable` and `customfield.ErrForbidden` use their own error text. (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/server/respond.go#handleError) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
8. The other `403` codes say which gate refused: `insufficient_scope` (a machine credential lacks the route's scope; the message names the scope), `session_required` (a machine credential on a route that needs a person's session), `mfa_required` (written by `RequireMFA` and `RequireMFAOrPasswordChange`, and also by some handlers), `password_change_required` (the account must change its password first), `reauth_required` (step-up needed), `mfa_cleanup_required` (a restricted session, one that has not used the account's second step, asked for a route off the cleanup allow-list; written by `CleanupOnlyGate`, on the REST chain and on the MCP chain), `origin_not_allowed` (the origin guard, before any credential is read) and `user_identity_required` (a credential with no account behind it creating a ticket, replying or filing a follow-up; the message is "this credential has no user identity, so it cannot be recorded as having acted on a ticket"). The words are in the table under Concepts. (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#SessionRequiredMessage) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) (src: backend/internal/middleware/auth.go#writePasswordChangeRequired) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/origin_guard.go#originGuard.wrap)
9. A ticket that exists but the caller may not see answers exactly as a missing ticket: `404 not_found` with the same message `GET /tickets/{id}` gives for an unknown identifier, so the sequential tracking numbers cannot be probed. "May not see" is `Service.Access` saying the ticket is not open to the viewer: not in the viewer's reach and no live copy row on it while the copy switch is on. A fault reading the copy row is not a `404`: it goes to `handleError` and is `500`. (src: backend/internal/server/ticket_access.go#ticketNotFound) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket) (spec: DESIGN.md, section "MCP Interface")
10. An API key that is not the caller's own, addressed by a machine credential, answers `404` and not `403`, so the answer does not say which ids exist. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey) (test: backend/internal/server/handler_admin_responses_test.go#TestAPIKeys_AKeyRevokesOnlyItself)
11. An unknown path under the API router is `404 no_such_route` "no such route" (not `not_found`, which a client may read as "already gone" on a `DELETE`), and a known path with the wrong method is `405 method_not_allowed` "method not allowed" with one `Allow` header line per method the path answers, found by looking the path up once per method in a flat copy of the route table taken when the router is built. Two answers come before the router's own: a restricted session gets `403 mfa_cleanup_required` for an unknown path, because `CleanupOnlyGate` runs before routing and an unknown path is not on its allow-list; and a path under the ticket, admin, groups or me sub-router runs that router's gates first (chi runs a mounted router's middleware before it looks the route up), so a caller with no credential gets `401` there, for an unknown path or a wrong method alike. (src: backend/internal/server/server.go#apiNotFound) (src: backend/internal/server/server.go#Server.methodNotAllowed) (src: backend/internal/server/server.go#buildAllowProbe) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (test: backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON) (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow)
12. A state the ticket or resource is in, not the caller's permission, is `409` with a specific code. The eighteen `409` codes `handleError` writes are: `service_account`, `ticket_not_closed`, `follow_up_exists`, `reporter_deleted`, `ticket_closed` (for `ticket.ErrClosed` and for a `ReopenRefusedError`), `reopen_window_closed`, `conflict` (`customfield.ErrConflict`), `link_already_exists`, `policy_in_use`, `status_in_use`, `status_inactive`, `status_name_taken`, `group_name_taken`, `group_in_use` (a group that tickets hold is archived, not deleted), `category_in_use`, `type_in_use`, `item_in_use` and `email_taken`. The copy refusals add `cc_is_requester` and `cc_limit` (rule 26). The exception is refusing to rename or delete a system status (`ticket.ErrSystemStatusImmutable`): it is a state, but it is `403 forbidden`. (src: backend/internal/server/respond.go#handleError)
13. Bad input is `400`. `bad_request` answers the validation sentinels: `ticket.ErrValidation`, `tag.ErrValidation`, `customfield.ErrValidation`, `user.ErrValidation`, `registration.ErrInvalidEmail`, `ticket.ErrInvalidLinkType`, `ticket.ErrInvalidStatusName`, `sla.ErrValidation`, `sla.ErrUnknownCategory`, `group.ErrValidation` and `category.ErrValidation`. Specific codes: `invalid_format` (`ticket.ErrInvalidTextFormat`), `body_too_long` (`ticket.ErrReplyTooLong`), `invalid_reference` (`customfield.ErrInvalidReference`, `group.ErrInvalidReference`) and `cannot_link_self` (`ticket.ErrSelfLink`). `invalid_limit` and `invalid_offset` are not in `handleError`: `refusePaging` writes them, for `GET /tickets`, `GET /admin/audit` and the admin connections list. A follower who cannot follow is `422 follower_not_eligible`. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_tickets.go#refusePaging) (spec: DESIGN.md, section "One request policy")
14. The JSON decoder answers: no body, or white space only, `400 bad_request` "a JSON body is required", except on the five routes where no body means `{}` (`PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`, `POST /guest/resend`, `POST /me/sessions/revoke` and `POST /me/sessions/end-unverified`). A white-space-only body counts as empty whatever its `Content-Type`; the media type is checked only once a byte that is not white space has been read. A body that is not `application/json` answers `415 unsupported_media_type` "send the body as application/json"; over 1 MiB, `413 request_too_large` "the request body is larger than 1 MiB" (the part after the first value counts); an undeclared field, `400 unknown_field` naming it (a name longer than 100 bytes is cut to 100 bytes and `...`); a wrong type with a named field, `400 bad_request` naming the field and the type wanted ("a string", "a number", "true or false", "an array", "an object", else "a different kind of value"); data after the value, `400 bad_request` "unexpected data after the JSON body"; otherwise `400 bad_request` "invalid JSON". (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/respond.go#refuseJSON) (src: backend/internal/server/respond.go#wantedType) (src: backend/internal/server/respond.go#decodeOptionalJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) (test: backend/internal/server/respond_decode_test.go#TestDecodeOptionalJSON) (spec: DESIGN.md, section "One request policy")
15. A spent rate-limit budget is `429 rate_limited` with a `Retry-After` of the whole seconds left in the refused key's window, rounded up and never 0 (the MFA lock sends the lock's own length). Every answer that goes through `tooManyAttempts`, and the per-account write limit (`ActorLimit`), carries one message, "too many attempts; please wait and try again", so the answer does not say which budget was spent; on REST this includes the reporter_email budget on ticket creation and the staff guest follow-up budget (`writeDoorError` turns a `429` `OnBehalfError` into `tooManyAttempts`), while MCP reads the budget's own words ("too many tickets filed with reporter_email; please wait and try again", "too many tickets filed for a guest address; please wait and try again") through `Refusal`. Three answers have their own words on REST: the two guest upload budgets (`Server.handleGuestUploadAttachment`: "Too many of this ticket's uploads were refused. Please try again later." and "You can attach at most N files an hour to this ticket. Please try again later.") and the copy budget (rule 26, "copies are being added too fast; try again later"). Other `429` answers carry other codes: `checked_recently` (an attachment checked less than seven days ago), `temporarily_unavailable` (the OAuth routes, rule 18) and `too_many_streams` (MCP, rule 21). (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestMCPFollowUp_SharesTheOnBehalfBudget) (spec: DESIGN.md, section "REST API")
16. A rate-limit counter that cannot be read or written refuses the request and is a fault: the limiter error falls through `handleError` to `500 internal_error` with no `Retry-After`, and `ActorLimit` writes the same `500` itself; the sign-in tarpit is the one exception and only skips its delay (the wrong guess that follows is still counted, and refuses). (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
17. A handler panic answers `500 internal_error` in the envelope if no byte of the response has been written, and logs the panic value and stack with the request id; `http.ErrAbortHandler` is re-panicked, not swallowed. `jsonRecoverer` is installed on the API router, on the MCP route and on the OAuth root router (so a panic there answers the envelope, not the RFC 6749 shape). (src: backend/internal/server/recover.go#jsonRecoverer) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_PanicAnswersTheErrorEnvelope) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_WritesNothingAfterTheResponseStarted)
18. The root OAuth endpoints for MCP connections (`/oauth/register`, `/oauth/token`, `/oauth/revoke`, and their 404 and 405) answer in the RFC 6749 shape `{"error": "...", "error_description": "..."}` and not the envelope. `error_description` is left out when it is empty, and every such answer carries `Cache-Control: no-store` and `Pragma: no-cache`. A 404 there is `error` "not_found". The 405 is `invalid_request` "method not allowed", with `Allow: POST` for the three POST paths and `Allow: GET` for the others, and is given only while MCP connections are effective; while they are off, every method on those paths answers 404. A fault reading whether connections are on, or a store fault in the flow, is `500` `server_error` with no description. `/oauth/authorize` answers by redirecting to the consent page with a page code, and only its faults use `oauthError`. The client-credentials token endpoint under `/api/v1/auth/oauth/token` keeps the envelope. (src: backend/internal/server/connections.go#oauthError) (src: backend/internal/server/connections.go#oauthConnectionsFault) (src: backend/internal/server/oauth_server.go#oauthNotFound) (src: backend/internal/server/oauth_server.go#Server.oauthMethodNotAllowed) (spec: DESIGN.md, section "Endpoints") (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
19. The SAML library's own refusals are plain text and not the envelope: every assertion-consumer failure goes to the server's `onACSError`, which sends one case, an identity provider that answered with the `InvalidNameIDPolicy` status, to `303 /login?error=saml_nameid_format` and hands every other failure to the library's `DefaultOnError`, which logs it and writes `403` "Forbidden" as plain text; and a login request the library could not build or track is `500` with the library's error text, also plain text. `onACSError` is installed as the library's `OnError` for the whole middleware, so the errors that `RequireAccount` meets on `GET /api/v1/auth/saml/complete` reach it too. The parity matrix lists `POST /auth/saml/acs` as the one `403:?` answer. The server's own answers on the SAML routes, `503 saml_not_configured`, are the envelope. (src: backend/internal/domain/auth/saml.go#onACSError) (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS) (test: backend/internal/domain/auth/saml_nameid_test.go#TestACSError_NameIDPolicyRefusalRedirectsToTheLoginPage) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
20. The logo route answers with plain-text `http.NotFound` when no logo file can be read. The site-icon route does the same for a file name that is not one of the generated files, when no icon store is wired, and when the store has no such file; a store error there is the envelope (`500 storage_error` "reading the icon"). The SPA handler answers a dotfile, a dot directory or a file of a restricted kind with a plain 404 before its app-shell fallback. (src: backend/internal/server/handler_logo.go#Server.handleServeLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon) (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters)
21. The MCP refusals the server writes itself use the envelope: an unreadable body `400 bad_request` "the request body could not be read", a body over 1 MiB `413 request_too_large` "MCP request body exceeds the 1 MiB limit" (with `Connection: close`), an unknown, closed or someone else's SSE session `403 forbidden` "session not available to this caller", and a sixth open stream for one credential `429 too_many_streams`. Before the credential chain, `mcpEnabled` answers `404 not_found` "MCP is turned off on this help desk" while the setting is off, and `500 internal_error` when the setting cannot be read; an unauthenticated request is `RequireRole`'s `401`, with a `WWW-Authenticate` challenge while connections are effective. A tool error inside a `200` is JSON-RPC's own shape (rule 31). The MCP library (mcp-go) writes its own transport answers, which are not the envelope, to any caller who got past the credential chain: `GET /mcp` is `405` plain text "Streaming is disabled on this server"; `DELETE /mcp` is `405` plain text "Session termination not allowed"; a `POST /mcp` whose `Content-Type` is not `application/json` is `400` plain text "Invalid content type: must be 'application/json'"; a body that is not JSON is `400` in JSON-RPC shape (`application/json`, code `-32700`, "request body is not valid json"); an unknown path under `/mcp/` is `404` plain text "404 page not found"; any method other than `POST`, `GET` and `DELETE` on `/mcp` or `/mcp/` (for example `OPTIONS` or `PUT`) is the same plain-text `404`; a method other than `GET` on `/mcp/sse` is `405` plain text "Method not allowed"; and a method other than `POST` on `/mcp/message` is `400` in JSON-RPC shape (code `-32600`, "Method not allowed"). `TestHandler_RoutesBothTransports` and `TestHandler_DeleteMCPEndsNoSession` pin the `405` for `GET` and `DELETE /mcp` and the `404` for an unknown path, and `TestMCPStreamable_NoCrossSiteSurface` pins the `400` for a `text/plain` POST to `/mcp` and the `404` for `OPTIONS /mcp`, all by status only; no test pins the answer to a body that is not JSON or to a wrong method on `/mcp/sse` or `/mcp/message`. (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports) (test: backend/internal/mcp/transport_test.go#TestHandler_DeleteMCPEndsNoSession) (test: backend/internal/server/protect_mcp_streamable_test.go#TestMCPStreamable_NoCrossSiteSurface) (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/mcp/server.go#limitBody) (src: backend/internal/mcp/server.go#writeTooLarge) (src: backend/internal/mcp/server.go#writeSessionRefused) (src: backend/internal/mcp/server.go#sseSessionIDs.serveStream) (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (spec: DESIGN.md, section "One request policy")
22. Domain code returns wrapped errors; logging is at the boundary (the 500 branch of `handleError`, middleware, `main`). Three domain packages are given an injected `*slog.Logger` and log: `user.Service` (a failed audit write, a failed password rehash), `passwordreset.Service` (a failed audit write) and `webauthn.Service` (the signature-counter anomaly). (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/domain/user/service.go#Service.rehashIfBelowTarget) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit) (src: backend/internal/domain/webauthn/service.go#Service) (src: backend/internal/server/respond.go#handleError)
23. A fault in an authentication layer is `500 internal_error` "an internal error occurred", the handler does not run, and the cause goes to the log and not the body; it is never answered as the refusal it could be mistaken for. `SessionAuth` answers a session store that cannot be read; `APIKeyAuth` and `BearerAuth` a credential lookup that errored (a key or client that is not found is not a fault and passes through to the route's `401`); `ConnectionAuth` a failed read of whether connections are on or a failed token lookup; `GuestAuth` a failed token lookup or a failed read of the catalogue levels (every refusal there is the one byte-identical `404 not_found` "not found", and a fault is not one); `BuildViewer` a viewer that cannot be built; `mcpEnabled` and `mcpChallenge` a setting that cannot be read. The settings read for a sign-in, a signup, a guest or a copy decision are read the same way in the paths the tests below pin: an unreadable value is `500` through `handleError`, not "off". (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/viewer.go#BuildViewer) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_AResolverFaultIs500) (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnOAuthClientLookupFaultIs500) (test: backend/internal/server/signin_policy_fault_test.go#TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn)
24. When the session cannot be read, only `POST /api/v1/auth/local/logout` (matched on the exact escaped path) reaches its handler; every other request that reads the session cookie, near misses included, is the `500` of rule 23. The logout handler always expires the cookie, and answers `500 internal_error` (logged) when the session row cannot be read or deleted, not a `204` that says the session ended while the server may still hold it. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#LogoutPath) (src: backend/internal/server/handler_auth.go#Server.handleLogout) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_ADeleteFaultIs500AndClearsTheCookie)
25. Two answers extend the envelope with members besides `code` and `message`: a copy refusal that names an address adds `field` (`emails[n]` on an add, `cc[n]` on a create), written by `ccFieldAnswer`; and `400 invalid_template` adds `field`, `line`, `col` and `errors` (every problem, one per field, each with `field`, `line`, `col` and `message`), written by `invalidTemplate`. A client that reads only `code` and `message` is unaffected. (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_RefusalsOverHTTP) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_SaveRefusesWhatTheValidatorRefuses)
26. `handleError` hands the copy refusals to `ccAnswerErr`, which answers: `*ticket.CCRateLimited` `429 rate_limited` "copies are being added too fast; try again later" with a `Retry-After`; `ticket.ErrCCInvalidAddress` `400 bad_request`; `ticket.ErrCCIsRequester` `409 cc_is_requester`; `ticket.ErrCCAddressUnavailable` `422 cc_address_unavailable` (the neutral answer: the same status, code and body whatever the reason, so a requester cannot learn who else is copied); `ticket.ErrCCNeedsAccount` `422 cc_needs_account`; `ticket.ErrCCLimit` `409 cc_limit`. The message is the error's own text, and `field` is added when the refusal names an address (rule 25). The copy rules are in [[copy-recipients]]. (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/domain/ticket/cc_service.go#CCFieldError) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_RefusalsOverHTTP) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_StaffNoAccountIsCCNeedsAccount)
27. A ticket change whose `COMMIT` failed may have been saved, so it is not `internal_error`: `handleError` answers `500 outcome_unknown` "the change may have been saved; check before trying again" for `ticket.ErrCommitUnknown`, which the transaction runner wraps into the error when the commit itself fails after the work succeeded. It logs "commit outcome unknown" at ERROR with the cause, and the cause is not in the body. The ticket service keeps what it reserved for the attempt (the copy-address days) instead of giving it back, and the upload handler keeps the stored file because the row may point at it. MCP answers the same words through `storeErr`, prefixed with the tool's operation ("create ticket: the change may have been saved; check before trying again") and counts the call as a fault; the two answers change together. A client that sent an `Idempotency-Key` (ticket create and reply, REST and MCP) repeats the same request with the same key: the key row commits with the change, so the retry replays what was saved or makes it once; a client that sent none, or on any other route, reads the ticket before repeating. A ticket's custom field values and SLA clock are written after its commit, so a ticket replayed after an unknown outcome (or after the connection was lost in between) can lack them, a required value included, and the `201` does not say so: the person checks the ticket. The key's two refusals are `400 invalid_idempotency_key` (before the body is read) and `422 idempotency_key_reused`, written by `readIdempotencyKey` and `writeDoorError`. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/mcp/server.go#storeErr) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal) (spec: DESIGN.md, section "REST API")
28. Caller text that Postgres cannot store (a NUL character, or bytes that are not valid UTF-8; SQLSTATE 22021) is refused before anything is written, as the caller's mistake and not a fault: free text on a ticket, reply or staff write is `400 bad_request` through `ticket.ErrValidation` (`ticket.CheckFreeText`: "<field>: is not valid UTF-8" or "<field>: must not contain a NUL character"); a lookup key that cannot match a row (a ticket identifier, a client id) is the route's ordinary miss (`404 not_found`, `401 invalid_client`) because `database.StorableText` says it cannot be stored. Other characters (tabs, newlines, ESC) are stored as given. (src: backend/internal/domain/ticket/service.go#CheckFreeText) (src: backend/internal/database/convert.go#StorableText) (src: backend/internal/database/ticketstore/ticketstore.go#Store.GetByTrackingNumber) (src: backend/internal/database/authstore/authstore.go#Store.GetWithUser) (test: backend/internal/domain/ticket/freetext_test.go#TestCheckFreeText) (test: backend/internal/server/control_chars_test.go#TestNUL_IsRefusedAs400OnCreate) (test: backend/internal/server/handler_nul_text_test.go#TestStaffWrites_ANULIsRefusedNotFaulted) (test: backend/internal/server/handler_ticket_nul_identifier_test.go#TestTicketByIdentifier_ANULIsNotFound)
29. A `500` from `handleError` or the panic recoverer never repeats the error or the panic value. Handlers that write their own `500` code give fixed words for the file and settings paths (`storage_error`, `read_error`, `db_error`, `settings_error`, `sessions_not_ended`, `apps_not_disconnected`), with two exceptions that do carry text: the tag and canned-response handlers put the error's own text in the message of `list_failed`, `delete_failed`, `restore_failed` and `remove_failed` (a store error can name the database), and the create door's `internal_error` for a ticket filed without its custom field values says "the ticket <tracking number> was filed but its custom field values could not be saved; check it before filing again", so nobody files it twice. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_tags.go#Server.handleAdminListTags) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses) (src: backend/internal/server/doors.go#FiledIncompleteError) (src: backend/internal/server/doors.go#writeDoorError)
30. Bodies the JSON decoder does not read have their own caps and words: the two passkey finish routes read at most 64 KiB (`413 too_large` "request body is too large"); the client-credentials token endpoint's form branch reads at most 64 KiB (`413 request_too_large` "the request body is larger than 64 KiB"); file uploads answer `413 too_large` "file exceeds N MB limit". (src: backend/internal/server/handler_passkeys.go#maxPasskeyBody) (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_attachments.go#tooLargeMessage)
31. A tool refusal or fault in MCP is a tool result with the error flag inside a `200`, never an HTTP status: validation, capability, field and closed-ticket refusals pass their own words; an error that carries `Refusal()` words (an `OnBehalfError`, `ErrNoUserIdentity`, `FiledIncompleteError`) passes them; `ticket.ErrForbidden` is REST's "you do not have permission to perform this action"; anything else is "<op> failed", logged at ERROR and counted as a fault, so the database's own words never reach a tool caller. A panicking tool is answered "internal error" and nothing of the panic. (src: backend/internal/mcp/server.go#storeErr) (src: backend/internal/mcp/server.go#scoped) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_APanickingToolLeavesALineAndAnswersInternalError) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal)

## Edge cases

1. A handler panics after it has started the response: nothing more is written, so the body is not corrupted with a second document. (test: backend/internal/server/recover_test.go#TestJSONRecoverer_WritesNothingAfterTheResponseStarted)
2. A body over 1 MiB on a JSON route: `413 request_too_large`, not "invalid JSON". (test: backend/internal/server/error_shape_test.go#TestDecodeJSON_OversizeIs413)
3. A route with its own words for a type error (`PATCH /me/email-preferences`): those words, every other refusal is the decoder's. (test: backend/internal/server/respond_decode_test.go#TestDecodeJSONOr_KeepsARoutesWordsForATypeError)
4. A map target (the settings `PATCH`): any key is accepted by the decoder and validated by the handler. (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_AMapTargetTakesAnyKey)
5. A machine credential with `tickets:read` creating a ticket: `403 insufficient_scope` "this credential does not carry the tickets:write scope". (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
6. The `Allow` header for every route agrees with the router. (test: backend/internal/server/error_shape_test.go#TestErrorShape_AllowAgreesWithEveryRoute)
7. A reporting user asks for another person's ticket by tracking number: `404 not_found`, the same as an unknown number. (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_TrackingNumberIsAlsoGated)
8. An empty or white-space-only body on one of the five optional-body routes is read as `{}`; on any other route it is `400 "a JSON body is required"`; the OpenAPI file marks exactly those five bodies optional. (test: backend/internal/server/respond_decode_test.go#TestDecodeOptionalJSON) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes)
9. An API key that does not exist is still `401`; a key lookup that fails is `500`. (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnUnknownKeyIsStill401) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnAPIKeyLookupFaultIs500)
10. Sign-out when the session row cannot be read: `500` and the cookie is expired all the same. (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie)
11. An upload whose commit outcome is unknown: `500 outcome_unknown`, the cause not echoed, and the stored file kept. (test: backend/internal/server/handler_attachments_outcome_test.go#TestUpload_AnUnknownCommitKeepsTheFileAndSaysSo)
12. A NUL in a ticket's resolve notes, a tag name or a link's resolution notes: `400 bad_request`, no ERROR line in the log. (test: backend/internal/server/handler_nul_text_test.go#TestStaffWrites_ANULIsRefusedNotFaulted)
13. A key asked to revoke another user's key, or its owner's other key: `404`, and that key survives; a key revoking itself is `204`. (test: backend/internal/server/handler_admin_responses_test.go#TestAPIKeys_AKeyRevokesOnlyItself)
14. A caller with no credential asks for an unknown path under the ticket, admin, groups or me sub-router (for example `GET /api/v1/tickets/x/nope`, `GET /api/v1/admin/nope`, `DELETE /api/v1/tickets`): `401 unauthorized`, from that router's gate, not the router's `404` or `405`. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.adminRouter)
> [!question] No test pins this.
15. A restricted session asks for an unknown path: `403 mfa_cleanup_required`, because the gate runs before routing. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate)
> [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    Q["Request on /api/"] --> G{"Origin guard"}
    G -->|refused| E403o["403 origin_not_allowed"]
    G --> A["Identify the caller: session, then API key, then bearer token"]
    A -->|store fault| E500a["500 internal_error"]
    A --> C{"Cleanup gate: restricted session off the allow-list?"}
    C -->|yes| E403c["403 mfa_cleanup_required"]
    C --> L{"Per-account rate limit (ActorLimit), writes only"}
    L -->|spent| E429["429 rate_limited"]
    L -->|counter fault| E500l["500 internal_error"]
    L --> R{"Route exists?"}
    R -->|no path| E404r["404 no_such_route"]
    R -->|wrong method| E405["405 method_not_allowed + Allow"]
    R --> S{"Per-route gates: role, scope, session, MFA, password change, reauth"}
    S -->|no actor| E401["401 unauthorized"]
    S -->|refused| E403["403 insufficient_scope, session_required, mfa_required, password_change_required, reauth_required, forbidden"]
    S --> D{"decodeJSON"}
    D -->|refused| E4xx["400, 413, 415"]
    D --> H["Handler and domain"]
    H -->|sentinel| M["handleError: 400, 403, 404, 409, 422, 429"]
    H -->|commit failed| U["500 outcome_unknown"]
    H -->|unknown error| E500["500 internal_error, logged"]
    H -->|panic| P["jsonRecoverer: 500 internal_error"]
```

The flow is the REST API router. The root middlewares only identify the caller; they write a
refusal of their own in four cases: the origin guard's `403`, a store fault while identifying
(`500`), the cleanup gate's `403` for a restricted session, and the per-account rate limit
(`429`, or `500` when the counter fails). The gates that write `401` and `403` (`RequireRole`,
`RequireScope`, `RequireMFA` and the others) are attached to each route, so they run only after
the route lookup has matched. That holds for a path no gated sub-router owns: an unknown path
outside those routers is therefore answered before any credential check, and an
unauthenticated request for `/api/nope` answers `404 no_such_route`, not `401`
(test: backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON). The
ticket, admin, groups and me sub-routers install their role and MFA gates on the whole
sub-router with `r.Use`. chi runs a mounted router's middleware before that router looks the
route up, so an unknown path or a wrong method under them answers `401` to a caller with no
credential (edge case 14). The MCP route has its own chain: the origin guard, `mcpEnabled`,
the four authenticators, the challenge, the cleanup gate, then `RequireRole`, `RequireMFA`,
`ActorLimit`, provenance and the viewer, innermost last; the guest router has no gates and
`GuestAuth` on its token routes; the OAuth root router has no origin guard and no session. The
exact order of the middleware is in [[request-lifecycle]]. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/respond.go#handleError)

## Interfaces

### REST

Routes answer a refusal in the envelope, except as rules 18 to 20 list. The OpenAPI component `Error` describes it: `code` is
"Stable machine-readable code, e.g. bad_request, not_found, forbidden." and `message` is
"Human-readable; not stable, do not branch on it." `ConnectError` is an app's own error kept
for the person to carry back from the consent page, and `OAuthError` is the shape of the root
OAuth endpoints (rule 18). (src: docs/api/openapi.yaml:15110)

### MCP tools

A tool refusal is a tool result with the error flag inside `200`; see [[mcp-server]]. The
transport refusals the server writes itself use the envelope; the MCP library's own do not (rule 21).

### UI

The SPA's API client reads `error.code` and `error.message`; see [[api-client-and-data]].

## Configuration

None of its own. The 1 MiB body limit is the constant `maxJSONBody`, and the MCP body limit
and open-stream cap are `MaxRequestBody` (1 MiB) and `MaxSSEStreamsPerActor` (5). The
rate-limit budgets that produce a `429` are configured as [[rate-limits]] describes.
(src: backend/internal/server/respond.go#maxJSONBody) (src: backend/internal/mcp/server.go#MaxRequestBody) (src: backend/internal/mcp/server.go#MaxSSEStreamsPerActor)

## Events and audit

Writing the envelope raises no event and writes no audit entry. (Refused origins are
remembered in memory for the admin warning; see [[request-policy]].) A failed commit is
logged, not announced: see [[transactions-and-atomic]] and [[events-and-outbox]].
(src: backend/internal/apierr/apierr.go#Write)

## Security notes

- `404` for an invisible ticket closes an existence oracle on tracking numbers (#174).
  This was a deliberate breaking change to the REST contract in a beta; the code comment on
  `ticketNotFound` says so. (src: backend/internal/server/ticket_access.go#ticketNotFound)
- A `500` from `handleError` never repeats the error or a panic value, which may hold data
  the handler had (rule 29 lists the handlers that do carry text).
- A fault is answered `500`, not as a refusal, in the authentication layers and the paths of
  rule 23: an outage must not read as a revoked credential, a turned-off switch or an unknown
  link, because the client would act on the wrong thing (re-authorise, sign in, ask for a new
  link that rotates the one held). The logo route is a known exception: any error reading the
  logo file is its plain `404` (rule 20).
- The `429` message is the same for every credential budget on REST so it does not say which
  budget was spent or how close an attacker is. The answers with their own words are listed
  in rule 15.
- The neutral copy refusal is one status, code and body for every reason a requester cannot
  copy an address, so it does not reveal who else is copied (rule 26).
- An unknown field is an error, so a misspelt field is never a silent no-op.

## Tests that pin it

- `backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes` and `TestWrite_IsTheEnvelopeAsJSON`: shape, bytes and content type.
- `backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus`: the status of sixteen sentinel cases and the `500` fall-through (the other sentinels are pinned through their handlers).
- `backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved`: `outcome_unknown`, from `handleError` and from `writeDoorError`.
- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: every decoder refusal, status, code and words.
- `backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters`: no new plain-text writers.
- `backend/internal/server/recover_test.go#TestJSONRecoverer_DoesNotSwallowErrAbortHandler`: aborts propagate.
- `backend/internal/server/error_shape_test.go`: the middleware's refusals, the router's 404 and 405, `Allow` for every route.
- `backend/internal/middleware/credential_fault_test.go` and `backend/internal/server/credential_faults_test.go`: a credential fault is `500`.
- `backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_RefusalsOverHTTP`: the copy refusals over HTTP.

## Rebuild checklist

- [ ] One writer, `apierr.Write`, that sets `Content-Type: application/json`, writes the status and then the envelope with a trailing newline; `Error` is the same function. Proof: `TestWrite_ExactBytes`.
- [ ] `handleError` with the twelve not-found sentinels first, the 409 and 400 groups, the capability and permission `403`s, the copy refusals, `outcome_unknown`, and the logged `500` fall-through; messages as in rules 4 and 5. Proof: `TestHandleError_MapsSentinelsToStatus`.
- [ ] A fault is `500 internal_error` in the authentication layers of rule 23, the handler does not run, and `POST /auth/local/logout` is the one request that passes a session read fault. Proof: the tests of rules 23 and 24.
- [ ] The words of the table under Concepts, byte for byte, for the middleware refusals.
- [ ] The JSON decoder of rule 14, with the five optional-body routes, the 1 MiB cap and the unknown-field refusal. Proof: `TestDecodeJSON_Refusals`, `TestDecodeOptionalJSON`.
- [ ] The router's `404 no_such_route` and `405 method_not_allowed` with one `Allow` line per method, built from a flat copy of the route table. Proof: `TestErrorShape_AllowAgreesWithEveryRoute`.
- [ ] The panic recoverer that writes nothing after the response has started and re-panics `http.ErrAbortHandler`. Proof: `recover_test.go`.
- [ ] The invisible ticket answers the missing ticket's bytes. Proof: `TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket`.
- [ ] The RFC 6749 shape on the root OAuth endpoints, with `no-store`, and the plain-text exceptions of rules 19 and 20; a source scan that allow-lists them.
- [ ] `outcome_unknown` for a failed commit on REST and MCP, with the reservation and the stored file kept. Proof: the tests of rule 27.
- [ ] Every budget `429` carries a `Retry-After` of at least one second (the MCP stream cap, `too_many_streams`, carries none); a counter fault is `500`, not `429`.
- [ ] The conventions for [[error-codes]] hold: every code in use is listed there; this note gives the conventions.
- [ ] Related decisions: [[adr-0018-one-request-policy]], [[adr-0014-fail-closed-defaults]], [[adr-0028-no-breaking-changes]].

## Open questions

> [!question] DESIGN.md "One request policy", part 2, says: "An empty body, or white space alone, is an empty body whatever its `Content-Type` (nothing is read, so no type is named), and an empty body is `400 bad_request` "a JSON body is required" except on exactly three routes, which read it as `{}`: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve` and `POST /guest/resend` (`PATCH /me/appearance` is not one of them)." The code comment on `decodeOptionalJSON` says: "decodeOptionalJSON is decodeJSON for the routes where no body means {}: PATCH /tickets/{id}, POST /tickets/{id}/resolve, POST /guest/resend and POST /me/sessions/revoke (its "Also disconnect connected apps" box), and only those four. An empty body (or white space alone, whatever its Content-Type) returns true and leaves dst untouched; a body is held to every rule above." The code calls `decodeOptionalJSON` from five handlers (the four named and `POST /me/sessions/end-unverified`), and `TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes` lists the same five. This note states the five (rule 14); DESIGN says three and the comment says four.

> [!question] DESIGN.md "One request policy", part 3, says: "An unknown path under `/api/` (`/api/nope` as well as `/api/v1/nope`) is `404 no_such_route` and a wrong method `405 method_not_allowed`; before, chi answered "404 page not found" in plain text and 405 with no body." The code installs `r.Use(authmw.RequireRole(user.RoleAdmin, user.RoleStaff, user.RoleUser))` as the first middleware of the ticket router (and a role gate first on the admin, groups and me routers), and chi runs it before the route lookup, so a caller with no credential asking for an unknown path or a wrong method under those four routers gets `401 unauthorized` (rule 11, edge case 14). This note states what the code does.

> [!question] The comment on `user.Service.writeAuditEntry` says: "writeAuditEntry records e if an audit store was configured. A write failure here is logged and swallowed rather than returned: an audit entry does not gate anything the caller is doing (see audit.Store's own doc comment), and a factor reset or password reset that already applied must not be reported as failed, or retried, because a separate logging table had a bad moment. Domain code otherwise never logs — this is the one exception, matching the same trade-off webauthn.Service makes for its own non-fatal anomaly signal, through the same shape: an injected *slog.Logger rather than the global log/slog functions." The code has `user.Service.rehashIfBelowTarget` logging two failures ("rehashing password failed", "storing rehashed password failed") and `passwordreset.Service.writeAudit` logging a failed audit write, so `writeAuditEntry` is not the one exception (rule 22).

The project instructions in `.claude/CLAUDE.md` say "Only log at the boundary (handler or main). Domain code returns errors; it does not log them." Domain code logs in these places anyway; this note states what the code does.

The complete list of codes, and each route that raises them, is the job of [[error-codes]]; this note lists the codes `handleError`, the middleware and the decoder write, and a handler can write more with `Error(...)` (for example `already_configured`, `signup_disabled`, `saml_not_configured`, `too_many_keys`). The `404` for an invisible ticket is recorded in DESIGN.md "MCP Interface" as a deliberate breaking change (#174); `.claude/CLAUDE.md` "No breaking changes" states no exception, and the rule text for that is the owner's.
