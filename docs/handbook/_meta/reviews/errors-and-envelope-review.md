---
title: Review of errors-and-envelope
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Review of errors-and-envelope

Accuracy review of the note `errors-and-envelope` (folder `10-architecture`), read against the
code at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL: back to the writer.** 27 claims checked: 1 wrong, 3 imprecise, 0 unverifiable
(4 of 27 is 15%, over the 10% limit).

The envelope shape, its exact bytes, the decoder's refusals, the panic answer, the rate-limit
answer and every status code I traced are right. The four findings are small to fix:

- The flow diagram puts the `401` and `403` gates before the route lookup. In code the route
  lookup comes first, and a test pins it: an unauthenticated request for an unknown path
  answers `404 no_such_route`, not `401`.
- Rule 5 says a recognised 4xx carries the error's own text. Eight branches of `handleError`
  write fixed text instead.
- Rule 12's list of `409` codes leaves out `conflict`.
- Rule 13 cites `handleError` for two codes that `handleError` does not write.

The checker reports 0 errors for this note.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Envelope is `{"error":{"code":"...","message":"..."}}`, `Content-Type: application/json`, status, body plus newline (rule 1) | TRUE | `apierr.Write`: header, `WriteHeader`, `json.NewEncoder(w).Encode` (which appends a newline) | none |
| 2 | `apierr` imports nothing from the application; `server.Error` is the same function (rule 2) | TRUE | `apierr.go` imports `encoding/json` and `net/http` only; `server.Error` calls `apierr.Write` | none |
| 3 | Allow-list of plain-text writers: logo 1, site icon 2, SPA 2 (rule 3) | TRUE | `no_plain_text_errors_test.go`: `handler_logo.go` 1, `handler_site_icon.go` 2, `spa.go` 2 | none |
| 4 | Unrecognised error is `500 internal_error` "an internal error occurred"; only that branch logs, at ERROR (rule 4) | TRUE | Last two lines of `handleError` | none |
| 5 | "For a recognised 4xx sentinel the message is the error's own text (`err.Error()`)" (rule 5) | IMPRECISE | Fixed text, not `err.Error()`, is written for: `session_ended` ("Your session has ended. Sign in again."), `ticket_not_closed` ("this applies only to a closed ticket"), `follow_up_exists`, `reporter_deleted`, `ticket_closed` for `ErrClosed` ("this ticket is closed"), `link_already_exists`, `forbidden` for `ticket.ErrForbidden` and for a capability cell without words ("you do not have permission to perform this action"), and `session_required`. `reopen_window_closed` and `cannot_link_self` write the bare sentinel's text, not the wrapped error's. | See fix 2 |
| 6 | `401 unauthorized` "authentication required"; `401 session_ended` for a session ended in flight (rule 6) | TRUE | `middleware/auth.go` `RequireRole`, `RequireScope`, `DenyMachineCredentials`; `handleError` second branch | none |
| 7 | `403 forbidden`; capability refusal uses the cell's words when it has some (rule 7) | TRUE | `RequireRole` writes `forbidden` "insufficient permissions"; `handleError` reads `capability.Refusal.Msg` | none |
| 8 | Other `403` codes: `insufficient_scope`, `session_required`, `mfa_required`, `password_change_required`, `reauth_required`, `origin_not_allowed` (rule 8) | TRUE | `RequireScope`, `writeSessionRequired`, `RequireMFA`, `RequireMFAOrPasswordChange`, `writePasswordChangeRequired`, `RecentAuthOrRefuse`, `origin_guard.go` | `RecentAuthOrRefuse` message is "Confirm it's you to continue."; none of the four citations covers `mfa_required` or `password_change_required`. Add `RequireMFA` and `writePasswordChangeRequired`. |
| 9 | A machine credential addressing an API key that is not its own gets `404` (rule 10) | TRUE | `handleDeleteAPIKey`: `if a.Machine && id != a.APIKeyID` then `auth.ErrNotFound` | none |
| 10 | Unknown path `404 no_such_route`; wrong method `405 method_not_allowed` with one `Allow` line per method (rule 11) | TRUE | `apiNotFound`; `methodNotAllowed` uses `w.Header().Add("Allow", m)` | none |
| 11 | The `409` codes in `handleError` (rule 12, and open question 2 which says "Rule 12 lists the `409` codes found in `handleError`") | IMPRECISE | The listed codes are all there. Missing: `conflict` (`customfield.ErrConflict`). The handlers also write `409 conflict` and `409 too_many_keys` themselves (`handler_admin_credentials.go`). | See fix 3 |
| 12 | `400` codes `bad_request`, `invalid_format`, `body_too_long`, `invalid_reference`, `cannot_link_self`, `invalid_limit`, `invalid_offset`, cited to `handleError` (rule 13) | IMPRECISE | `invalid_limit` and `invalid_offset` are written by `refusePaging` in `handler_tickets.go`, not by `handleError`. The other five are in `handleError`. | See fix 4 |
| 13 | `422 follower_not_eligible` (rule 13) | TRUE | `handleError`, `ticket.ErrFollowerNotEligible` | none |
| 14 | Decoder refusals and their order (rule 14) | TRUE | `readJSON`: empty check first, then media type (`415 unsupported_media_type`), then decode; `refuseJSON`: `413 request_too_large`, `400 unknown_field` cut at 100 characters, type error naming the field, else "invalid JSON"; trailing data "unexpected data after the JSON body" | Gap: a body of white space alone is "empty" whatever its `Content-Type`; the media type is checked only once a non-space byte is seen. |
| 15 | Exactly four routes treat no body as `{}` (rule 14) | TRUE | Doc comment on `decodeOptionalJSON` names the four | The note does not name them: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`, `POST /guest/resend`, `POST /me/sessions/revoke`. Add them. |
| 16 | `429 rate_limited`, one message, `Retry-After` whole seconds rounded up, never 0 (rule 15) | TRUE | `tooManyAttempts`: `max(1, int(math.Ceil(retryAfter.Seconds())))`; message "too many attempts; please wait and try again" | none |
| 17 | A counter fault refuses with `500`; the tarpit only skips its delay (rule 16) | TRUE | `allowOrRefuse` passes the error to `handleError`; `tarpitIfExceeded` logs and returns | none |
| 18 | Panic: `500 internal_error` if nothing written; logged with value, stack, request id; `http.ErrAbortHandler` re-panicked (rule 17) | TRUE | `jsonRecoverer`, `startedWriter` | none |
| 19 | Root OAuth endpoints use `{"error": "...", "error_description": "..."}` (rule 18) | TRUE | `oauthError`, `oauthNotFound` | Gap: `error_description` is omitted when empty, and the answer carries `Cache-Control: no-store` and `Pragma: no-cache`. |
| 20 | SAML assertion consumer's `403` is the one `403:?` answer (rule 19) | TRUE | DESIGN.md: "`403:?` is the one answer that is not the error envelope"; `parity_rest_test.go` row for `POST /api/v1/auth/saml/acs` | none |
| 21 | MCP transport refusals: `400` unreadable body, `413 request_too_large`, `403 forbidden`, `429 too_many_streams` (rule 21) | TRUE | `mcp/server.go`: `limitBody` (`bad_request`), `writeTooLarge` (also sets `Connection: close`), `writeSessionRefused`, `serveStream` | State the `400` code: `bad_request`. |
| 22 | Domain code does not log, with two exceptions through an injected logger (rule 22) | TRUE | Doc comment on `user.Service.writeAuditEntry` | none |
| 23 | Scope refusal message "this credential does not carry the tickets:write scope" (edge case 5) | TRUE | `RequireScope` writes `insufficient_scope` naming the scope | Exact words not compared with the test. |
| 24 | OpenAPI `Error` component and its two descriptions (REST) | TRUE | `docs/api/openapi.yaml:14260`; the `code` description continues ", e.g. bad_request, not_found, forbidden." | none |
| 25 | 1 MiB limit is the constant `maxJSONBody` (Configuration) | TRUE | `const maxJSONBody = 1 << 20` | none |
| 26 | Flow diagram: origin guard, then credential and gate refusals (`401`, `403`), then "Route exists?" (`404`, `405`), then decode, handler | WRONG | `buildRouter`: the root middlewares (`SessionAuth`, `APIKeyAuth`, `BearerAuth`) only identify the caller; they write no refusal. The gates that write `401` and `403` (`RequireRole`, `RequireScope`, `RequireMFA`) are attached per route, so they run only after a route matched. `TestErrorShape_UnknownPathIs404JSON` has the case "unauthenticated /api/nope" answering `no_such_route`. | See fix 1 |
| 27 | Open question 2: handlers write codes of their own (`already_configured`, `signup_disabled`, `saml_not_configured` as `503`) | TRUE | `handler_setup.go` (`409`), `handler_signup.go` (`403`), `handler_auth.go` (`503`) | Real question; keep. |

## Gaps a rebuilder would have to guess

1. The order of the branches in `handleError`. Rule 4 says "in a fixed order" and does not give
   it. Order matters in at least three places the code comments call out: `user.ErrEmailTaken`
   is tested before the general validation branch that it is a kind of; `ReopenRefusedError` is
   tested before `ErrClosed`; `capability.ErrSessionRequired` before `capability.ErrForbidden`.
2. Which sentinels map to `404 not_found`: twelve, from `userstore`, `user`, `ticketstore`,
   `cannedresponse`, `tag`, `ticket.ErrStatusNotFound`, `group`, `auth`, `plugin`, `category`,
   `customfield`, `sla`. The note names none.
3. Which sentinels map to `400 bad_request`: `ticket.ErrValidation`, `tag.ErrValidation`,
   `customfield.ErrValidation`, `user.ErrValidation`, `registration.ErrInvalidEmail`,
   `ticket.ErrInvalidLinkType`, `ticket.ErrInvalidStatusName`, `sla.ErrValidation`,
   `sla.ErrUnknownCategory`, `group.ErrValidation`, `category.ErrValidation`.
4. `ticket.ErrSystemStatusImmutable` is `403 forbidden`, though it is a state and not a
   permission. Rule 12's principle ("a state ... is `409`") has this exception; say so.
5. The `415` message ("send the body as application/json") and the `413` message.

The note defers the full code list to the planned note `error-codes`. Gaps 2 and 3 can live
there, but gap 1 (the order) belongs here.

## Diagram check

Wrong in one respect; see claim 26. The rest of the diagram is right: the origin guard is a root
middleware and runs first; `decodeJSON` refusals are `400`, `413`, `415`; a sentinel goes to
`handleError`; a panic goes to `jsonRecoverer`.

## Required fixes

1. Diagram: move the node "Route exists?" (with its `404 no_such_route` and `405
   method_not_allowed` edges) to directly after the origin guard, before "Credential
   middleware". Add one sentence under the diagram: "The root middlewares only identify the
   caller. `401` and `403` are written by gates attached to a route, so an unknown path
   answers `404 no_such_route` even with no credential."
2. Rule 5, old: "For a recognised 4xx sentinel the message is the error's own text
   (`err.Error()`), which domain and store code write for the caller; a 500 never echoes the
   error."
   New: "For most recognised sentinels the message is the error's own text (`err.Error()`),
   which domain and store code write for the caller. Fixed text is written instead for
   `session_ended`, `ticket_not_closed`, `follow_up_exists`, `reporter_deleted`,
   `ticket_closed` (when the error is `ErrClosed`), `link_already_exists`, `session_required`
   and `forbidden` (unless a capability cell has its own words). A 500 never echoes the error."
3. Rule 12: add `conflict` to the list, and change open question 2 to say that handlers also
   write `409 conflict` and `409 too_many_keys`.
4. Rule 13: move `invalid_limit` and `invalid_offset` out of the `handleError` list and cite
   them to `backend/internal/server/handler_tickets.go`, symbol `refusePaging`.
5. Rule 8: add citations for `mfa_required` and `password_change_required`.
6. Rule 14: name the four optional-body routes.

## What I could not check

- I did not run the cited tests.
- Rule 9 (invisible ticket answers as a missing one) was checked only as far as
  `requireTicketAccess` calling `ticketNotFound`; I did not compare the two bodies byte for
  byte. The cited test does that.
- Rule 20 (logo and site icon plain-text 404) was checked through the allow-list test only.
- The SAML library's other plain-text answers (hand-over session, login request) in rule 19.
