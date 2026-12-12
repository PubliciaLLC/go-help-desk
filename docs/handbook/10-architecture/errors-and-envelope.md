---
title: Errors and the error envelope
type: note
area: architecture
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/apierr/apierr.go
  - backend/internal/server/respond.go
  - backend/internal/server/recover.go
  - backend/internal/server/ticket_access.go
design_sections:
  - One request policy
  - REST API
  - MCP Interface
  - OAuth token endpoint (C-09)
  - The capability table and the parity matrix (1.3.0)
migrations: []
openapi_tags: []
aliases: [error envelope, apierr, handleError, error shape]
---
# Errors and the error envelope

This note says how the server refuses a request: the one JSON shape every refusal uses, how
domain errors become HTTP status codes, the rules for `401`, `403` and `404`, which answers
are deliberately not the envelope, and where errors are logged. It is for backend
engineers adding a handler or a domain error, and for client authors.

**Spec:** `DESIGN.md`, section "One request policy" (part 3, "One error shape"), and the
error paragraphs of "REST API", "MCP Interface" and "OAuth token endpoint (C-09)". This note
maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the envelope writer, the request-body decoder's refusals, the domain-error-to-HTTP map,
the router's own 404 and 405, the panic answer, the status-code conventions, the exceptions,
logging at the boundary.

Out: the complete list of codes with each route that raises them ([[error-codes]]); request
policy (origin guard, body rules) as a security control ([[request-policy]]); who may call
what ([[capability-table]], [[parity-matrix]]); rate-limit budgets ([[rate-limits]]).

## Concepts

- **Envelope**: `{"error":{"code":"...","message":"..."}}` served as `application/json`.
- **Code**: a stable, machine-readable string such as `not_found`. Clients may branch on it.
- **Message**: human-readable text. Not stable; clients must not branch on it.
- **Sentinel error**: an exported `Err...` value in a domain package that a handler maps to a
  status with `errors.Is`.
- **Invisible ticket**: a ticket that exists but the caller may not see; it answers exactly
  as a missing one. See [[glossary#Viewer]].

## Data

Not applicable: errors read and write no table.

## Rules

1. Every HTTP-level refusal under `/api/`, `/mcp` and the authentication middleware is written by `apierr.Write`, which sets `Content-Type: application/json`, writes the status, then the JSON envelope followed by a newline; the exact bytes for a 404 are `{"error":{"code":"not_found","message":"not found"}}` plus `\n`. (src: backend/internal/apierr/apierr.go#Write) (test: backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes) (spec: DESIGN.md, section "One request policy")
2. `apierr` imports nothing from the application, so middleware, handlers and the MCP layer all use it; `server.Error` is the same function under the name handlers use. (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/respond.go#Error)
3. A source-scan test fails on any `http.Error` or `http.NotFound` call in `internal/server` or `internal/middleware` other than the allow-listed ones (logo: 1, site icon: 2, SPA: 3, the API, MCP and OAuth refusal, the dotfile and restricted-name refusal, and the missing `theme-init.js`). (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters)
4. `handleError` maps domain sentinels to HTTP with `errors.Is` or `errors.As`, testing them in a fixed order, and anything it does not recognise becomes `500 internal_error` with the fixed message "an internal error occurred"; the fall-through logs, at ERROR, with the error, and so does the `outcome_unknown` branch. The first branch maps twelve not-found sentinels to `404 not_found`: `userstore.ErrNotFound`, `user.ErrNotFound`, `ticketstore.ErrNotFound`, `cannedresponse.ErrNotFound`, `tag.ErrNotFound`, `ticket.ErrStatusNotFound`, `group.ErrNotFound`, `auth.ErrNotFound`, `plugin.ErrNotFound`, `category.ErrNotFound`, `customfield.ErrNotFound` and `sla.ErrNotFound`. The order matters where one sentinel is a kind of another or where an error can match two: the not-found group comes first; `user.ErrEmailTaken` is tested before the validation group, of which it is a kind; a `*ticket.ReopenRefusedError` is tested before `ticket.ErrClosed`; and `capability.ErrSessionRequired` is tested before `capability.ErrForbidden`. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
5. For most recognised sentinels the message is the error's own text (`err.Error()`), which domain and store code write for the caller. Fixed text is written instead for: `session_ended`; `ticket_not_closed`; `follow_up_exists`; `reporter_deleted`; `ticket_closed` when the error is `ticket.ErrClosed` ("this ticket is closed"); `link_already_exists`; `forbidden` for `ticket.ErrForbidden` ("you do not have permission to perform this action"); and `forbidden` or `session_required` for a capability refusal whose table cell has no words of its own (the cell's words are used when it has some). `outcome_unknown` (`ticket.ErrCommitUnknown`) writes its fixed "the change may have been saved; check before trying again". Two codes write the bare sentinel's text, not the wrapped error's: `cannot_link_self` (`ticket.ErrSelfLink`) and `reopen_window_closed` (`ticket.ErrReopenWindowClosed`). A 500 never echoes the error. (src: backend/internal/server/respond.go#handleError)
6. No credential, or one that does not authenticate, is `401 unauthorized` "authentication required"; a session ended by an account recovery while the request was in flight is `401 session_ended`. (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
7. An authenticated caller refused by role, capability or a domain permission check is `403 forbidden`; a capability refusal uses the cell's own words when it has some. (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/server/respond.go#handleError) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
8. The other `403` codes say which gate refused: `insufficient_scope` (a machine credential lacks the route's scope; the message names the scope), `session_required` (a machine credential on a route that needs a person's session), `mfa_required` (message "MFA verification required"; written by `RequireMFA` and `RequireMFAOrPasswordChange`, and also by some handlers), `password_change_required` (the account must change its password first), `reauth_required` (step-up needed; message "Confirm it's you to continue.") and `origin_not_allowed` (the origin guard). (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#SessionRequiredMessage) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) (src: backend/internal/middleware/auth.go#writePasswordChangeRequired) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/server/origin_guard.go#originGuard.wrap)
9. A ticket that exists but the caller may not see answers exactly as a missing ticket: `404 not_found` with the same message `GET /tickets/{id}` gives for an unknown identifier, so the sequential tracking numbers cannot be probed. (src: backend/internal/server/ticket_access.go#ticketNotFound) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket) (spec: DESIGN.md, section "MCP Interface")
10. An API key that is not the caller's own, addressed by a machine credential, answers `404` and not `403`, so the answer does not say which ids exist. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey)
11. An unknown path under the API router is `404 no_such_route` (not `not_found`, which a client may read as "already gone" on a `DELETE`), and a known path with the wrong method is `405 method_not_allowed` with one `Allow` header line per method the path answers. The exception is a path under the ticket, admin, groups or me sub-router, which runs that router's gates first: a caller with no credential gets `401` there (rule 6), for an unknown path or a wrong method alike. (src: backend/internal/server/server.go#apiNotFound) (src: backend/internal/server/server.go#Server.methodNotAllowed) (test: backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON) (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow)
12. A state the ticket or resource is in, not the caller's permission, is `409` with a specific code. The `409` codes `handleError` writes are: `service_account`, `ticket_not_closed`, `follow_up_exists`, `reporter_deleted`, `ticket_closed` (for `ticket.ErrClosed` and for a `ReopenRefusedError`), `reopen_window_closed`, `conflict` (`customfield.ErrConflict`), `link_already_exists`, `policy_in_use`, `status_in_use`, `status_inactive`, `status_name_taken`, `group_name_taken`, `category_in_use`, `type_in_use`, `item_in_use` and `email_taken`. The exception is refusing to rename or delete a system status (`ticket.ErrSystemStatusImmutable`): it is a state, but it is `403 forbidden`. (src: backend/internal/server/respond.go#handleError)
13. Bad input is `400`. `bad_request` answers the validation sentinels: `ticket.ErrValidation`, `tag.ErrValidation`, `customfield.ErrValidation`, `user.ErrValidation`, `registration.ErrInvalidEmail`, `ticket.ErrInvalidLinkType`, `ticket.ErrInvalidStatusName`, `sla.ErrValidation`, `sla.ErrUnknownCategory`, `group.ErrValidation` and `category.ErrValidation`. Specific codes: `invalid_format` (`ticket.ErrInvalidTextFormat`), `body_too_long` (`ticket.ErrReplyTooLong`), `invalid_reference` (`customfield.ErrInvalidReference`, `group.ErrInvalidReference`) and `cannot_link_self` (`ticket.ErrSelfLink`). `invalid_limit` and `invalid_offset` are not in `handleError`: `refusePaging` writes them. A follower who cannot follow is `422 follower_not_eligible`. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_tickets.go#refusePaging) (spec: DESIGN.md, section "One request policy")
14. The JSON decoder answers: no body, or white space only, `400 bad_request` "a JSON body is required", except on the four routes where no body means `{}` (`PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`, `POST /guest/resend` and `POST /me/sessions/revoke`). A white-space-only body counts as empty whatever its `Content-Type`; the media type is checked only once a byte that is not white space has been read. A body that is not `application/json` answers `415 unsupported_media_type` "send the body as application/json"; over 1 MiB, `413 request_too_large` "the request body is larger than 1 MiB"; an undeclared field, `400 unknown_field` naming it (the field name cut to 100 characters); a wrong type, `400 bad_request` naming the field and the type wanted; data after the value, `400 bad_request` "unexpected data after the JSON body"; otherwise `400 bad_request` "invalid JSON". (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/respond.go#refuseJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
15. A spent rate-limit budget is `429 rate_limited` with a `Retry-After` of the whole seconds left in the refused key's window, rounded up and never 0. Every answer that goes through `tooManyAttempts`, and the per-account write limit, carries one message, "too many attempts; please wait and try again", so the answer does not say which budget was spent. Three budgets have their own words: the two guest upload budgets (`Server.handleGuestUploadAttachment`: "Too many of this ticket's uploads were refused. Please try again later." and "You can attach at most N files an hour to this ticket. Please try again later.") and the reporter_email budget on ticket creation (`Server.ResolveOnBehalf`: "too many tickets filed with reporter_email; please wait and try again"). Other `429` answers carry other codes: `checked_recently` (an attachment checked less than seven days ago), `temporarily_unavailable` (the OAuth routes, rule 18) and `too_many_streams` (MCP, rule 21). (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (spec: DESIGN.md, section "REST API")
16. A rate-limit counter that cannot be read or written refuses the request (the limiter error falls through `handleError` to `500 internal_error`); the sign-in tarpit is the one exception and only skips its delay. (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
17. A handler panic answers `500 internal_error` in the envelope if no byte of the response has been written, and logs the panic value and stack with the request id; `http.ErrAbortHandler` is re-panicked, not swallowed. (src: backend/internal/server/recover.go#jsonRecoverer) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_PanicAnswersTheErrorEnvelope) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_WritesNothingAfterTheResponseStarted)
18. The root OAuth endpoints for MCP connections (`/oauth/register`, `/oauth/token`, `/oauth/revoke`, and their 404 and 405) answer in the RFC 6749 shape `{"error": "...", "error_description": "..."}` and not the envelope. `error_description` is left out when it is empty, and every such answer carries `Cache-Control: no-store` and `Pragma: no-cache`. A 404 there is `error` "not_found". The 405 is given only while MCP connections are effective; while they are off, every method on those paths answers 404. The client-credentials token endpoint under `/api/v1/auth/oauth/token` keeps the envelope. (src: backend/internal/server/connections.go#oauthError) (src: backend/internal/server/oauth_server.go#oauthNotFound) (src: backend/internal/server/oauth_server.go#Server.oauthMethodNotAllowed) (spec: DESIGN.md, section "Endpoints") (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
19. The SAML library's own refusals are plain text and not the envelope: the assertion consumer's `403` "Forbidden", the hand-over session and a login request that could not be built; the parity matrix lists `POST /auth/saml/acs` as the one `403:?` answer. (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
20. The logo and site-icon file routes answer a missing file with plain-text `http.NotFound`, by design. (src: backend/internal/server/handler_logo.go#Server.handleServeLogo) (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters)
21. MCP's HTTP-level refusals (unreadable body `400 bad_request`, body over 1 MiB `413 request_too_large`, `403 forbidden`, `429 too_many_streams`) use the envelope; a tool error inside a `200` is JSON-RPC's own shape. (src: backend/internal/mcp/server.go#limitBody) (src: backend/internal/mcp/server.go#writeTooLarge) (src: backend/internal/mcp/server.go#writeSessionRefused) (src: backend/internal/mcp/server.go#sseSessionIDs.serveStream) (spec: DESIGN.md, section "One request policy")
22. Domain code returns wrapped errors and does not log; logging is at the boundary (the 500 branch of `handleError`, middleware, `main`), with two recorded exceptions in the domain: the detached audit write of `user.Service` and the anomaly signal of `webauthn.Service`, both through an injected logger. (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/server/respond.go#handleError)

## Edge cases

1. A handler panics after it has started the response: nothing more is written, so the body is not corrupted with a second document. (test: backend/internal/server/recover_test.go#TestJSONRecoverer_WritesNothingAfterTheResponseStarted)
2. A body over 1 MiB on a JSON route: `413 request_too_large`, not "invalid JSON". (test: backend/internal/server/error_shape_test.go#TestDecodeJSON_OversizeIs413)
3. A route with its own words for a type error (`PATCH /me/email-preferences`): those words, every other refusal is the decoder's. (test: backend/internal/server/respond_decode_test.go#TestDecodeJSONOr_KeepsARoutesWordsForATypeError)
4. A map target (the settings `PATCH`): any key is accepted by the decoder and validated by the handler. (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_AMapTargetTakesAnyKey)
5. A machine credential with `tickets:read` creating a ticket: `403 insufficient_scope` "this credential does not carry the tickets:write scope". (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
6. The `Allow` header for every route agrees with the router. (test: backend/internal/server/error_shape_test.go#TestErrorShape_AllowAgreesWithEveryRoute)
7. A reporting user asks for another person's ticket by tracking number: `404 not_found`, the same as an unknown number. (test: backend/internal/server/handler_ticket_access_test.go#TestTicketSubtree_TrackingNumberIsAlsoGated)

## Flows

```mermaid
flowchart TD
    Q["Request"] --> G{"Origin guard"}
    G -->|refused| E403o["403 origin_not_allowed"]
    G --> A["Identify the caller: session, API key, bearer token (writes no refusal)"]
    A --> L{"Per-account rate limit (ActorLimit)"}
    L -->|refused| E429["429 rate_limited, or 500 internal_error if the counter fails"]
    L --> R{"Route exists?"}
    R -->|no path| E404r["404 no_such_route"]
    R -->|wrong method| E405["405 method_not_allowed + Allow"]
    R --> S{"Per-route gates: role, scope, session, MFA, password change, reauth"}
    S -->|no actor| E401["401 unauthorized"]
    S -->|refused| E403["403 insufficient_scope, session_required, mfa_required, password_change_required, forbidden"]
    S --> D{"decodeJSON"}
    D -->|refused| E4xx["400, 413, 415"]
    D --> H["Handler and domain"]
    H -->|sentinel| M["handleError: 400, 403, 404, 409, 422"]
    H -->|unknown error| E500["500 internal_error, logged"]
    H -->|panic| P["jsonRecoverer: 500 internal_error"]
```

The root middlewares of the API router only identify the caller, with one refusal of their
own: the per-account rate limit. The gates that write `401` and `403` (`RequireRole`,
`RequireScope`, `RequireMFA` and the others) are attached to each route, so they run only after
the route lookup has matched. That holds for a path no gated sub-router owns: an unknown path
outside those routers is therefore answered before any credential check, and an
unauthenticated request for `/api/nope` answers `404 no_such_route`, not `401`
(test: backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON). The
ticket, admin, groups and me sub-routers install their role and MFA gates on the whole
sub-router with `r.Use`. chi runs a mounted router's middleware before that router looks the
route up, so an unknown path or a wrong method under them answers `401` to a caller with no
credential (for example `GET /api/v1/tickets/x/nope`, `GET /api/v1/admin/nope` and
`DELETE /api/v1/tickets`). The exact order of the middleware is in [[request-lifecycle]]. (src: backend/internal/server/server.go#Server.buildRouter)
(src: backend/internal/server/respond.go#handleError)

## Interfaces

### REST

Every route can answer the envelope. The OpenAPI component `Error` describes it: `code` is
"Stable machine-readable code" and `message` is "Human-readable; not stable, do not branch
on it". `ConnectError` and `OAuthError` are the two other error shapes, used by the consent
page and the root OAuth endpoints. (src: docs/api/openapi.yaml:14260)

### MCP tools

A tool refusal is a JSON-RPC error or tool result inside `200`; see [[mcp-server]]. Only the
transport's own refusals use the envelope (rule 21).

### UI

The SPA's API client reads `error.code` and `error.message`; see [[api-client-and-data]].

## Configuration

None. The 1 MiB body limit is the constant `maxJSONBody`.
(src: backend/internal/server/respond.go#maxJSONBody)

## Events and audit

Not applicable: a refusal raises no event and writes no audit entry. (Refused origins are
remembered in memory for the admin warning; see [[request-policy]].)

## Security notes

- `404` for an invisible ticket closes an existence oracle on tracking numbers (#174).
  This was a deliberate breaking change to the REST contract in a beta.
- A `500` never repeats the error or a panic value, which may hold data the handler had.
- The `429` message is the same for every credential budget so it does not say which budget
  was spent or how close an attacker is. The three budgets with their own words are listed
  in rule 15.
- An unknown field is an error, so a misspelt field is never a silent no-op.

## Tests that pin it

- `backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON`: shape and content type.
- `backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus`: the sentinel map.
- `backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters`: no new plain-text writers.
- `backend/internal/server/recover_test.go#TestJSONRecoverer_DoesNotSwallowErrAbortHandler`: aborts propagate.

## Rebuild checklist

- [ ] C1 n/a: no table
- [x] C2 routes: every route; the router's own 404 and 405 are listed
- [x] C3 MCP transport refusals listed
- [x] C4 no settings or environment variables
- [x] C5 rules and edge cases numbered and cited
- [x] C6 no events or audit
- [x] C7 UI reader linked
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0018-one-request-policy]], [[adr-0014-fail-closed-defaults]]
- [x] C10 open questions flagged
- [x] C11 every fact a rebuilder needs is stated here
- [x] API: every error code in use is to be listed in [[error-codes]]; this note gives the conventions

## Open questions

> [!question] DESIGN.md "MCP Interface" records the `404`-instead-of-`403` change for an
> invisible ticket as a deliberate breaking change (#174). `.claude/CLAUDE.md` "No breaking
> changes" states no exception (triage finding F7). This note records the code; the rule
> text is for the owner.

> [!question] Rule 12 lists the `409` codes that `handleError` writes. Handlers also write codes
> of their own with `Error(...)`: for example `already_configured` (`409`, `handler_setup.go`),
> `signup_disabled` (`403`, `handler_signup.go`), `saml_not_configured` (`503`,
> `handler_auth.go`), and `conflict` and `too_many_keys` (both `409`, in
> `handler_admin_credentials.go`). The complete list is the job of [[error-codes]]; it was
> not built here.
