---
title: API conventions
type: note
area: api
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/respond.go
  - backend/internal/server/recover.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/handler_admin_connections.go
  - backend/internal/server/handler_admin_audit.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/doors.go
  - backend/internal/domain/ticket/idempotency.go
design_sections:
  - REST API
  - One request policy
  - Idempotency-Key (1.3.0)
migrations: []
openapi_tags: []
aliases: [REST conventions, paging, pagination]
---
# API conventions

The rules every REST operation shares, so a client author can learn them once: where the API
lives, how request bodies are read, how lists are paged and counted, how tickets and other
things are named in a path, how times are written, and which headers every answer carries. The
OpenAPI file `docs/api/openapi.yaml` states the same frame in its `info` block and describes
each operation; this note says what the code does.

**Spec:** `DESIGN.md`, sections "REST API" and "One request policy". This note maps the spec to
the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: base path, request bodies, response bodies, paging and totals, identifiers, time values,
shared response headers, trailing slashes, method refusals, and the two refusals that many
operations share (a spent budget and a fault).

Out: the error envelope and the decoder's refusals in detail ([[errors-and-envelope]]); every
error code ([[error-codes]]); who may call what ([[auth-methods-and-scopes]], [[route-map]]);
the origin guard and other request policy ([[request-policy]]); rate limits ([[rate-limits]]);
ticket list filters and sorting ([[ticket-list-views-and-filters]]); the security headers and
CSP as controls ([[headers-and-csp]]); the copy fields `cc` and `cc_can_reply` on a create and
the copy routes ([[copy-recipients]]); the OAuth endpoints ([[oauth-and-well-known]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Bare array**: a list answer that is a JSON array with no wrapper object.
- **Total header**: `X-Total-Count`, the number of matches when a list answer is a bare array that is paged.
- **Tracking number**: a ticket's human name such as `GHD-2026-000001`. See [[ticket-model-and-statuses]].
- **Optional body**: a route where an empty body means `{}` (rule 5).

## Data

Not applicable: conventions read and write no table of their own.

## Rules

### Paths and methods

1. The REST API is served under `/api/v1`; the one REST route outside it is `GET /health`. The OAuth endpoints at `/oauth/` and `/.well-known/` are HTTP APIs in another shape and are not REST; they are in [[oauth-and-well-known]]. The root mux sends `/api/` and `/health` to the API router, `/mcp` and `/mcp/` to the MCP chain, `/oauth/` and `/.well-known/` to the OAuth router, and everything else to the app. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.buildRouter) (spec: DESIGN.md, section "REST API")
2. A route that is the root of a mounted sub-router (for example `GET /api/v1/tickets`) answers with and without a trailing slash: chi's mount takes both, and the `405` method probe lays both spellings down (`buildAllowProbe`). (src: backend/internal/server/server.go#buildAllowProbe) (test: backend/internal/server/handler_tickets_allow_test.go#TestTicketsCollection_AllowHeaderListsEveryMethod)
3. A known path with the wrong method answers `405 method_not_allowed` "method not allowed", with one `Allow` header line per method the path serves, so a client must read every `Allow` line. The methods are found by trying each of `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE` and `OPTIONS`, in that order, against a flat copy of the route table (`allowProbe`). The `405` is written only after the root chain has run (the origin guard and the per-account write budget apply to it), and under a sub-router that runs checks of its own before routing (`/api/v1/tickets`, `/api/v1/admin`, `/api/v1/me`, `/api/v1/groups`) only for a caller those checks admit: anyone else gets that check's refusal, a `401` or `403`, or under `/api/v1/tickets/{id}` the `404` of a ticket the caller may not see (edge case 6). (src: backend/internal/server/server.go#Server.methodNotAllowed) (src: backend/internal/server/server.go#Server.allowedFor) (src: backend/internal/server/server.go#allowedMethods) (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow) (test: backend/internal/server/error_shape_test.go#TestErrorShape_AllowAgreesWithEveryRoute) (test: backend/internal/server/request_policy_test.go#TestRequestPolicy_AppliesToUnroutedRequests) (spec: DESIGN.md, section "REST API")

### Request bodies

4. Every JSON request body on the REST API is read by one decoder, `readJSON`, except on the two passkey finish routes (rule 8). A test parses every non-test file of the server package and fails on any other read of a request body that is not on its list (the multipart uploads, the passkey finish routes, and the OAuth readers, whose form and RFC 7591 bodies are in [[oauth-and-well-known]]). In order, the decoder treats: a body that is only white space (space, tab, line feed, carriage return) or empty as the empty case (rule 5); a body with any other byte must declare `Content-Type: application/json` (parameters such as `charset` allowed, the type matched in any case), or it is `415 unsupported_media_type` "send the body as application/json"; the body is read through a cap of 1 MiB (`maxJSONBody`), and a body over the cap, the part after the value included, is `413 request_too_large` "the request body is larger than 1 MiB"; a field the target struct does not declare, at any depth, is `400 unknown_field` `unknown field "<name>"` (a name longer than 100 bytes is cut to 100 and `...`), but a target that is a map takes any key; a value of the wrong type for a named field is `400 bad_request` `"<field>" must be <type>` (nested fields named by their dotted path, for example `"inner.n" must be a number`), except on `PATCH /api/v1/me/email-preferences`, which keeps its own words ("the email switches must be true or false"); any other unreadable JSON, a top-level value of the wrong kind included (an array where an object goes), is `400 bad_request` "invalid JSON"; and nothing but white space may follow the first JSON value, or it is `400 bad_request` "unexpected data after the JSON body". The full list of refusals is in [[errors-and-envelope]]. (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/respond.go#refuseJSON) (src: backend/internal/server/respond.go#maxJSONBody) (src: backend/internal/server/respond.go#decodeJSONOr) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Accepts) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_AMapTargetTakesAnyKey) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSONOr_KeepsARoutesWordsForATypeError) (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_NoHandlerDecodesABodyItself)
5. An empty body (or white space only, whatever its `Content-Type`) is `400 bad_request` "a JSON body is required", except on five routes where it means `{}`: `PATCH /api/v1/tickets/{id}`, `POST /api/v1/tickets/{id}/resolve`, `POST /api/v1/guest/resend`, `POST /api/v1/me/sessions/revoke` and `POST /api/v1/me/sessions/end-unverified`. Those five read through `decodeOptionalJSON`, and a body sent to them is held to every rule in rule 4. In the OpenAPI file these five, and only these, mark their JSON request body `required: false`. (src: backend/internal/server/respond.go#decodeOptionalJSON) (src: backend/internal/server/respond.go#emptyJSON) (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) (test: backend/internal/server/respond_decode_test.go#TestDecodeOptionalJSON) (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_EmptyBodyRoutes) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_TakesAnOptionalBody) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_BodyIsValidatedAndRefusalsEndNothing) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes)
6. JSON keys are matched to declared struct fields without regard to case, with Unicode case folding (`"SCOPES"`, and `"ſcopes"` with U+017F, reach a field named `scopes`), and a key sent twice is not refused: the last value wins. Both are the behaviour of Go's `encoding/json`, which the decoder uses. A map target keeps its keys exact. (src: backend/internal/server/respond.go#readJSON) (src: docs/api/openapi.yaml:29) (spec: DESIGN.md, section "One request policy")

> [!question] No test pins this.

7. A field a client may send that the server ignores is declared on the request struct, typed `json.RawMessage` and commented "accepted and ignored since <release>", so sending it is not an `unknown_field` error. (src: backend/internal/server/respond.go#decodeJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Accepts) (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_DeclaredFieldsAreAcceptedAndIgnored)
8. Uploads (attachments, the logo, the site icon) are `multipart/form-data` read by their own handlers under their own size caps, not by the JSON decoder. The two passkey finish routes (`POST /api/v1/auth/local/passkey/finish` and `POST /api/v1/me/passkeys/register/finish`) read their own body (`capPasskeyBody`): at most 64 KiB (`maxPasskeyBody`), `413 too_large` "request body is too large" above it, and no media type is checked; the WebAuthn library parses the body. (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) (src: backend/internal/server/handler_passkeys.go#maxPasskeyBody) (src: docs/api/openapi.yaml:37) (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_NoHandlerDecodesABodyItself)

### Responses

9. A JSON success body is written by `JSON` with `Content-Type: application/json`. A `201` that replays an `Idempotency-Key` (`POST /tickets`, `POST /tickets/{id}/replies`) adds the header `Idempotent-Replayed: true`, and the first answer never carries it. Some successes are not JSON: a `204` has no body, and files (the logo, site icons, attachment downloads, SAML metadata) carry their own type. A refusal is the envelope `{"error":{"code","message"}}` served as `application/json`; the few plain-text answers are listed in [[errors-and-envelope]]. (src: backend/internal/server/respond.go#JSON) (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/doors.go#idempotentReplayedHeader)
10. Every answer under `/api/`, `/oauth/`, `/mcp` and `/mcp/` gets `Cache-Control: no-store` before the handler runs (`noStorePath`); a handler may set another value (the logo `public, max-age=300`, the site icon files, and attachment downloads `private, no-cache`). Every answer from the four mounts that apply `securityHeaders` (the `/api` router, the MCP chain, the OAuth router and the app) gets `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, a default `Content-Security-Policy` (set only when the handler has not set one), and `Strict-Transport-Security: max-age=31536000` (no `includeSubDomains`, no `preload`) when `BASE_URL` starts with `https://` (case and surrounding spaces ignored). (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/security_headers.go#noStorePath) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/internal/server/spa.go#NewSPAHandler) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_NoStoreOnAPI) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_LogoKeepsItsCache) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_AttachmentIsPrivateNoCache) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS)

### Lists and paging

11. `GET /api/v1/tickets`, `GET /api/v1/admin/audit` and `GET /api/v1/admin/connections` page with `limit` and `offset`. Over REST the default `limit` is 100 and the most is 200; a larger `limit` is clamped, not refused, and so is one too large for a 64-bit integer. An `offset` of 2,147,483,647 or more is clamped to 2,147,483,647 (the store takes an `int32`). A `limit` that is not a whole decimal number or is below 1 is `400 invalid_limit` "limit must be a whole number from 1"; an `offset` that is not a whole decimal number or is below 0 is `400 invalid_offset` "offset must be a whole number from 0"; when both are bad, the `limit` is the one named. An empty value counts as absent. (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#wholeNumber) (src: backend/internal/server/handler_tickets.go#refusePaging) (src: backend/internal/server/handler_tickets.go#pageParams) (test: backend/internal/server/page_params_test.go#TestPageParams) (test: backend/internal/server/page_params_test.go#TestPageParams_RefusesABadLimitOrOffset) (test: backend/internal/server/handler_json_hygiene_test.go#TestPaging_RefusedThroughTheRouter) (test: backend/internal/server/handler_admin_connections_test.go#TestAdminConnections_ListPages)
12. The MCP `list_tickets` tool uses the same parser with a default of 20 and a maximum of 100 (`pageLimitsFor` chooses by the viewer's door). (src: backend/internal/server/handler_tickets.go#pageLimitsFor) (test: backend/internal/server/mcp_envelope_test.go#TestListPaging_SurfaceMaxima)
13. `GET /api/v1/admin/users` pages with `page` (from 1) and `per_page` (default 50, at most 200, clamped). A request with no `page` parameter is page 1 at 50 per page, and every other query parameter (`per_page`, `q`, `role`, `service_account`, `disabled`) is ignored, bad values included, because the handler replaces the query with `page=1`. Once `page` is present (even empty), each of these is `400 bad_request`: a `page` that is not a whole number or is below 1 ("page must be a whole number, 1 or more"), a `per_page` that is not a whole number or is below 1 ("per_page must be a whole number, 1 or more"), a `role` that is not empty, `admin`, `staff` or `user` ("role must be one of: admin, staff, user"), a `service_account` that is not empty, `true` or `false` ("service_account must be true or false"), and a `disabled` that is not empty, `true` or `false` ("disabled must be true or false"). An empty `role`, `service_account` or `disabled` is absent. A page past the end is an empty array. (src: backend/internal/server/handler_admin_users.go#Server.handleListUsers) (src: backend/internal/server/handler_admin_users.go#Server.handleListUsersPaged) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PagedModeServesFifty) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PerPageIsClamped) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PagedModeRefusesBadParameters) (test: backend/internal/server/handler_json_hygiene_test.go#TestListUsers_UnpagedIsFirstPageOf50)
14. The ticket list, the admin user list and the admin connection list answer a bare array; the user and connection lists put the number of matches (of the whole list, not the page) in `X-Total-Count`, and the ticket list sends no such header. The admin audit list answers an object: `entries`; `total`, the number of matches up to 10,000 (`audit.TotalCap`); `total_capped`, true when more match; `details_searched`; `details_skipped_reason` (left out when empty); and `has_more`, whether another page exists. (src: backend/internal/server/handler_tickets.go#Server.handleListTickets) (src: backend/internal/server/handler_admin_users.go#Server.handleListUsersPaged) (src: backend/internal/server/handler_admin_connections.go#Server.handleListAllConnections) (src: backend/internal/server/handler_admin_audit.go#adminAuditListResponse) (src: backend/internal/domain/audit/audit.go#TotalCap) (test: backend/internal/server/handler_admin_connections_test.go#TestAdminConnections_ListPages) (test: backend/internal/server/handler_admin_audit_total_cap_test.go#TestAdminAudit_TotalCapBoundary)
15. A ticket list that searched replies says so in headers, because the body stays a bare array: `X-Replies-Searched` when the store has a verdict (`true` when the reply search ran to the end; `false` when replies were not fully searched, which is the time cap or an index that is not ready, so the result is ticket text only), and `X-Reply-Index: building` while the reply index is not ready. Neither is sent when the request did not ask for a reply search (`search_replies=true`). The app is same-origin, so a browser reads them with no CORS header. (src: backend/internal/server/handler_tickets.go#writeReplySearchHeaders) (test: backend/internal/server/handler_tickets_reply_signals_http_test.go#TestListTickets_ReplySearchHeadersAreAbsentUnlessAskedFor) (test: backend/internal/server/handler_tickets_reply_signals_http_test.go#TestListTickets_ReplySearchHeaders) (spec: DESIGN.md, section "Ticket Search")

### Identifiers and times

16. A ticket in a path (`/api/v1/tickets/{id}/...`) may be named by its UUID or its tracking number, in any case and with surrounding spaces trimmed. `CanonicalIdentifier` turns a UUID into its canonical lower-case form and anything else into its trimmed upper-case form, and `Service.ByIdentifier` looks the ticket up by UUID or by tracking number. Both forms pass the same access check (`requireTicketAccess`), and a ticket the caller may not see answers as a missing one, byte for byte the same body apart from the identifier the caller sent. (src: backend/internal/domain/ticket/service.go#CanonicalIdentifier) (src: backend/internal/domain/ticket/service.go#Service.ByIdentifier) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/server/ticket_access.go#ticketNotFound) (test: backend/internal/domain/ticket/service_views_test.go#TestByIdentifier_CaseAndSpaces) (test: backend/internal/server/handler_ticket_access_test.go#TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket)
17. Other identifiers in paths and bodies are UUIDs. Most handlers refuse one that does not parse with `400`, as `invalid_id` (for example "invalid attachment id") or `bad_request` (for example "invalid ID"), depending on the route (see [[error-codes]]). The two copy-removal routes (`DELETE /api/v1/tickets/{id}/ccs/{ccId}` and `DELETE /api/v1/guest/ccs/{ccId}`) answer a `ccId` that does not parse as `404 not_found` instead ([[copy-recipients]]). (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (src: backend/internal/server/handler_ccs.go#Server.handleRemoveCC) (src: backend/internal/server/handler_guest.go#Server.handleGuestRemoveCC) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_BadIDsAre400)
18. The instants a query takes are parsed as RFC 3339 (`time.RFC3339`). On the ticket list (`created_after`, `created_before`, `updated_after`, `updated_before`) one that does not parse is `400 bad_request` "invalid <name>" (for example "invalid created_after"); on the audit list (`from`, `to`, trimmed first) it is `400 bad_request` "from must be an RFC3339 timestamp" or "to must be an RFC3339 timestamp". The KPI report (`GET /api/v1/reports/kpi`) takes calendar days instead, `YYYY-MM-DD` ([[kpi-reports]]). Instants in answers are Go's `time.Time` JSON form: RFC 3339 with fractional seconds when there are any. (src: backend/internal/domain/ticket/filter.go#parseInstant) (src: backend/internal/server/handler_tickets.go#writeFilterError) (src: backend/internal/server/handler_admin_audit.go#parseAdminAuditQuery) (src: backend/internal/domain/report/day.go#ParseDay)

### Refusals many operations share

19. The shared budget refusal is `429 rate_limited` "too many attempts; please wait and try again" with a `Retry-After` header in whole seconds, rounded up and never below 1. `tooManyAttempts` writes it (for `allowOrRefuse` and `writeDoorError`), and the per-account write budget (`ActorLimit`, on every write by a fully signed-in caller) writes the same words and header. A door's own budget reaches REST through `writeDoorError`, which answers it with these words whatever message the door carried: the `reporter_email` on-behalf budget, a signed-in copy's reply budget, a signed-in requester's reply budget on their own ticket (20 an hour per ticket, `requester-reply`; staff and copies are not charged it) and a staff follow-up of a guest's ticket. MCP reads the door's own message instead: "too many tickets filed with reporter_email; please wait and try again", "too many attempts; please wait and try again" and "too many tickets filed for a guest address; please wait and try again". Some budgets keep words of their own on REST too: adding copies (`429 rate_limited` "copies are being added too fast; try again later"), a guest link's uploads (`429 rate_limited`, "Too many of this ticket's uploads were refused. Please try again later." or "You can attach at most <n> files an hour to this ticket. Please try again later."), an attachment reputation re-check (`429 checked_recently`), MCP streams (`429 too_many_streams`) and the OAuth endpoints ([[oauth-and-well-known]]). (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/handler_tickets.go#OnBehalfError) (src: backend/internal/server/doors.go#Server.chargeCopyReply) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/doors.go#Server.chargeGuestFollowUp) (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (test: backend/internal/server/respond_retryafter_test.go#TestTooManyAttempts_RetryAfterRoundsUpAndIsAtLeastOne) (test: backend/internal/middleware/error_shape_test.go#TestErrorShape_ActorLimitRefusalsAreJSON) (test: backend/internal/server/password_change_throttle_test.go#TestChangePasswordThrottle_RefusesAfterTheBudgetIsSpent) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_StaffFollowUpOfAGuestTicketSpendsTheOnBehalfBudget) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestMCPFollowUp_SharesTheOnBehalfBudget)
20. A fault a handler does not classify is `500 internal_error` "an internal error occurred", and the cause is logged, not sent (`handleError`'s last case). A handler that panics is answered the same way, unless the response had already begun (`jsonRecoverer`). A write whose commit may have gone through is `500 outcome_unknown` "the change may have been saved; check before trying again" instead, so a client does not repeat a change that may already be stored (`ticket.ErrCommitUnknown`). (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/recover.go#jsonRecoverer) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (test: backend/internal/server/handler_attachments_outcome_test.go#TestUpload_AnUnknownCommitKeepsTheFileAndSaysSo) (test: backend/internal/server/routing_faults_test.go#TestRouting_AGuestCreateWithAGroupFaultIs500) (test: backend/internal/server/recover_test.go#TestJSONRecoverer_PanicAnswersTheErrorEnvelope)

### Retrying a create or a reply: the Idempotency-Key

21. `POST /api/v1/tickets` and `POST /api/v1/tickets/{id}/replies` read an optional `Idempotency-Key` header; no other route reads it (the guest form and the guest link take none), and a request without one behaves as before. The value is 1 to 128 visible ASCII characters (0x21 to 0x7E), chosen by the client, and opaque to the server. An empty value, a longer one, any other character, or the header sent twice is `400 invalid_idempotency_key` "Idempotency-Key must be 1 to 128 visible ASCII characters", answered before the body is read. (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#ValidIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#MaxIdempotencyKeyLength) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_MalformedIs400BeforeTheBody) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_IgnoredOnOtherRoutes) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_WithoutTheHeaderNothingChanges) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
22. A key belongs to the account the request acts as and to the door (`tickets.create`, `tickets.reply`; MCP has its own, `mcp.create_ticket` and `mcp.add_reply`, because the two surfaces hash different shapes of one request). A browser session, an API key and an OAuth client of one account share it; another account never sees it. The request hash is SHA-256 over the door, the ticket in the path (nil for a create) and the decoded body re-encoded as JSON, so key order and spacing do not count, and not over the key. (src: backend/internal/domain/ticket/idempotency.go#NewRequestKey) (src: backend/internal/server/doors.go#idempotencyRequestKey) (test: backend/internal/domain/ticket/idempotency_test.go#TestNewRequestKey_HashCoversDoorTicketAndRequest) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_KeyOrderAndSpacingAreTheSameRequest) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_OtherAccountSameKeyMakesItsOwn) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_SessionAndAPIKeyOfOneAccountShareTheKey)
23. The same key with the same request answers `201` with the ticket or reply the first request made, read now and shaped for the caller, with `Idempotent-Replayed: true` and without `warnings`; nothing is written, audited, announced or mailed, and no on-behalf, copy-reply or copy-add unit is spent. The same key with a different body, or for another ticket, is `422 idempotency_key_reused` "this Idempotency-Key was already used for a different request" and writes nothing. A replay of a create answers only while the caller may still open the ticket, and a replay of a reply only while the caller may still read the reply; otherwise, or when the ticket or reply is gone, it is a `404` as a GET would answer. A replay still counts against the per-account write budget. (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/server/doors.go#Server.replayReply) (src: backend/internal/server/doors.go#Server.lookupKey) (src: backend/internal/server/doors.go#idempotentReplayedHeader) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyTwiceMakesOneReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_DifferentBodyIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyKeyOnAnotherTicketIs422) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketThatIsGoneIs404)
24. The key is written as the first statement of the transaction that makes the ticket or reply (`INSERT ... ON CONFLICT DO NOTHING`), so the key exists exactly when the ticket or reply does: a refused or failed request leaves no key and the corrected request may reuse it, and after `500 outcome_unknown` the same request with the same key either returns what was saved or saves it once. Two requests with one key at once do not give a `409`: the second waits on the database's unique index until the first commits or rolls back; after a commit its own claim is refused (`ErrIdempotencyKeyTaken`), it rolls back, reads the claim and replays what the first made, and after a rollback its claim succeeds and it proceeds as a new request. Only the ticket or reply is remembered: the custom field values and the SLA clock of a ticket are written after the commit, so a replayed ticket can lack them. A key is kept at least 24 hours (`IdempotencyKeyTTL`, a constant); the hourly housekeeping deletes older keys, after which the same key makes a new ticket or reply. (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/domain/ticket/idempotency.go#Service.SweepExpiredIdempotencyKeys) (src: backend/internal/server/doors.go#Server.CreateTicket) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ARefusedRequestStoresNothing) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_AfterOutcomeUnknownTheRetryIsSafe) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicatesMakeOneTicket) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicateRepliesMakeOneReply) (test: backend/internal/domain/ticket/idempotency_test.go#TestSweepExpiredIdempotencyKeys_TheCutoffIsTheTTLAgo) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")
25. On REST, a create that carries copy recipients (`cc`) while copy recipients are off is refused before the key is looked up, so a retry after the switch was turned off is that refusal and not a replay. MCP reads no such switch ahead of the door and replays. The web app sends a random UUID key on the new-ticket form and the reply box, keeps it while the content is unchanged, renews it after a success, and sends none from the guest form or the guest link page ([[api-client-and-data]]). (src: frontend/src/lib/idempotencyKey.ts#useIdempotencyKey) (src: frontend/src/api/tickets.ts#createTicket) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateReplayWithCopiesIsRefusedWhileCopiesAreOff) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")

## Edge cases

1. `?limit=100000` on the ticket list: 200 rows at most, no error. (test: backend/internal/server/page_params_test.go#TestPageParams) (test: backend/internal/server/handler_json_hygiene_test.go#TestPaging_RefusedThroughTheRouter)
2. `?limit=0` or `?offset=-1`: `400 invalid_limit` or `400 invalid_offset` on REST; over MCP the `list_tickets` call is refused with the same words ("limit must be a whole number from 1"), as a tool error with no status or code. (test: backend/internal/server/page_params_test.go#TestPageParams_RefusesABadLimitOrOffset) (test: backend/internal/server/mcp_envelope_test.go#TestListPaging_SameRefusalsOnBothSurfaces)
3. `?page=1&per_page=9999` on the user list: clamped to 200. `?per_page=200` with no `page` gives the first 50, because the query is ignored without `page`. (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PerPageIsClamped) (test: backend/internal/server/handler_json_hygiene_test.go#TestListUsers_UnpagedIsFirstPageOf50)
4. `DELETE /api/v1/tickets`, with or without the trailing slash: `405` with two `Allow` lines, `GET` and `POST`; `POST /health`: one line, `GET`. (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow) (test: backend/internal/server/handler_tickets_allow_test.go#TestTicketsCollection_AllowHeaderListsEveryMethod)
5. A tracking number in lower case with a trailing space: the same ticket. (test: backend/internal/domain/ticket/service_views_test.go#TestByIdentifier_CaseAndSpaces)
6. `DELETE /api/v1/tickets` with no credential: `401 unauthorized` "authentication required", not `405`, because the ticket router's `RequireRole` runs before it routes. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/middleware/auth.go#RequireRole)

> [!question] No test pins this.

7. `GET /api/v1/admin/users?page=` (an empty `page`): `400 bad_request` "page must be a whole number, 1 or more", because the parameter is present. (src: backend/internal/server/handler_admin_users.go#Server.handleListUsers)

> [!question] No test pins this.

## Flows

Not applicable: these are conventions. The path of one request through the server is in
[[request-lifecycle]].

## Interfaces

### REST

Every operation in `docs/api/openapi.yaml` follows these rules unless its own description says
otherwise. The file writes paths without a trailing slash (rule 2), and is checked against the
router by tests ([[route-map]] rule 10). (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IsWellFormed)

### MCP tools

Not applicable, except the page size of `list_tickets` (rule 12), the words of a door's
budget refusal (rule 19) and the optional `idempotency_key` argument of `create_ticket` and
`add_reply`, which is rules 21 to 24 in the tool's own words (a replay answers with `"replayed": true`); see [[mcp-tools]]. (src: backend/internal/mcp/server.go#idempotencyKeyArg)

### UI

The app's API client is in [[api-client-and-data]].

## Configuration

- [[env-vars#BASE_URL]]: decides whether `Strict-Transport-Security` is sent (rule 10).

## Events and audit

Not applicable.

## Security notes

- An unknown field is an error, so a misspelt field never silently does nothing (rule 4).
- Keys match fields without regard to case and the last of a repeated key wins (rule 6), so a proxy or WAF that matches keys exactly can disagree with the server about what a body says; only declared fields can match.
- The 1 MiB body cap bounds what an unauthenticated route reads into memory (rule 4).
- The list maxima keep one request from asking for a whole table (rules 11 and 13).
- `no-store` keeps responses that carry a person's data out of shared caches (rule 10).
- A ticket the caller may not see answers exactly as a missing one, so tracking numbers cannot be walked to learn which exist (rule 16).
- The shared budget refusal names no budget and no remaining count, so it does not tell a caller whether an account exists (rule 19).

## Tests that pin it

- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: the decoder's refusals.
- `backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_NoHandlerDecodesABodyItself`: no other body reader.
- `backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_EmptyBodyRoutes`: optional bodies through the router.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes`: the five optional bodies in the OpenAPI file.
- `backend/internal/server/error_shape_test.go#TestErrorShape_AllowAgreesWithEveryRoute`: the `Allow` lines for every route.
- `backend/internal/server/page_params_test.go#TestPageParams`: defaults, clamps.
- `backend/internal/server/mcp_envelope_test.go#TestListPaging_SurfaceMaxima`: the REST and MCP maxima.
- `backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PagedModeRefusesBadParameters`: the user list's refusals.
- `backend/internal/server/request_policy_test.go#TestSecurityHeaders_NoStoreOnAPI`: `no-store`.
- `backend/internal/domain/ticket/service_views_test.go#TestByIdentifier_CaseAndSpaces`: ticket identifiers.
- `backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved`: `outcome_unknown`.
- `backend/internal/server/routing_faults_test.go#TestRouting_AGuestCreateWithAGroupFaultIs500`: a fault answered `500 internal_error`.
- `backend/internal/server/respond_retryafter_test.go#TestTooManyAttempts_RetryAfterRoundsUpAndIsAtLeastOne`: `Retry-After`.
- `backend/internal/middleware/error_shape_test.go#TestErrorShape_ActorLimitRefusalsAreJSON`: the `429` words and envelope.

## Rebuild checklist

- [x] C1 n/a: no table
- [x] C2 routes: the paged routes and the optional-body routes are named; every route is in [[route-map]]
- [x] C3 MCP paging and budget words stated
- [x] C4 `BASE_URL` linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 n/a
- [x] C7 UI linked
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0018-one-request-policy]]
- [x] C10 open questions flagged
- [x] C11 the conventions are stated here

## Open questions

> [!question] The doc comment on `decodeOptionalJSON` (`backend/internal/server/respond.go`) reads:
> "decodeOptionalJSON is decodeJSON for the routes where no body means {}: PATCH /tickets/{id},
> POST /tickets/{id}/resolve, POST /guest/resend and POST /me/sessions/revoke (its "Also
> disconnect connected apps" box), and only those four. An empty body (or white space alone,
> whatever its Content-Type) returns true and leaves dst untouched; a body is held to every rule
> above." The code has a fifth caller, `POST /api/v1/me/sessions/end-unverified`
> (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions), and
> rule 5 names all five.

> [!question] DESIGN.md, section "One request policy", reads: "`Content-Type` must be
> `application/json` (parameters such as `charset` allowed) when the body is not empty, or
> `415 unsupported_media_type`. An empty body, or white space alone, is an empty body whatever
> its `Content-Type` (nothing is read, so no type is named), and an empty body is
> `400 bad_request` "a JSON body is required" except on exactly three routes, which read it as
> `{}`: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve` and `POST /guest/resend`
> (`PATCH /me/appearance` is not one of them). The SPA always sends `application/json`;
> multipart uploads never come here; `POST /auth/oauth/token` has its own reader (below), which
> takes RFC 6749's form body and JSON."
> The code reads an empty body as `{}` on five routes (rule 5): those three,
> `POST /api/v1/me/sessions/revoke` and `POST /api/v1/me/sessions/end-unverified`.

> [!question] The `info` description of `docs/api/openapi.yaml` (src: docs/api/openapi.yaml:31)
> reads: "An empty body, or one of white space alone (whatever its Content-Type), answers 400
> bad_request ("a JSON body is required") on every operation that takes a body, except exactly
> three, which read it as {}: PATCH /tickets/{id}, POST /tickets/{id}/resolve and POST
> /guest/resend. Those three mark their request body required: false. Two further routes read a
> body themselves and keep their own rules, said on the operations: the passkey finish routes (64
> KiB, 413 too_large, no media type checked) and the multipart uploads." The code reads an empty
> body as `{}` on five routes (rule 5), and the same file marks five request bodies
> `required: false`
> (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes).
