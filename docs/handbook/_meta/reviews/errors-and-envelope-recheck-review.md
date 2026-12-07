---
title: Errors and envelope recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Errors and envelope recheck review

Second-pass accuracy review of [[errors-and-envelope]] at the pinned commit, after the note failed the first review ([[errors-and-envelope-review]]). Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 30 claims checked: 28 true, 1 wrong, 1 imprecise, 0 unverifiable (2 of 30 is 7%; this note is not in a zero-tolerance area, so one wrong claim that gets fixed does not fail it).

The four first-round findings are fixed. Two problems remain:

- Rule 15 and the third security note say the `429` message is the same on every throttled route. It is not. The first review marked this true; that was a miss, and the text is unchanged.
- The paragraph added under the flow diagram says the `401` and `403` gates run only after a route has matched. That is true for an unknown path at the top of the API, and false for a path under `/tickets`, `/admin`, `/groups` or `/me`.

## First-round findings, re-verified

Paths are under `backend/internal/` .

| First-round # | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| 26 | WRONG: diagram put the 401 and 403 gates before the route lookup | Diagram: origin guard, identify, `ActorLimit`, "Route exists?", per-route gates, decode, handler | FIXED for the case the first review named; see new claim 14 for the paragraph beside it | `server/server.go#Server.buildRouter`: the root middlewares write no 401 or 403; `TestErrorShape_UnknownPathIs404JSON` case "unauthenticated /api/nope" |
| 5 | IMPRECISE: message is always the error's own text | Rule 5 lists the fixed texts and the two bare-sentinel texts | FIXED, TRUE | `server/respond.go#handleError`, branch by branch: fixed text for `session_ended`, `ticket_not_closed`, `follow_up_exists`, `reporter_deleted`, `ticket_closed` (for `ErrClosed`), `link_already_exists`, `forbidden` (`ticket.ErrForbidden` and a capability refusal without words) and `session_required`; `ticket.ErrSelfLink.Error()` and `ticket.ErrReopenWindowClosed.Error()` for the two bare texts |
| 11 | IMPRECISE: `conflict` missing from the 409 list | Rule 12 lists 17 codes including `conflict` | FIXED, TRUE | All 17 found in `handleError`, each with `http.StatusConflict` |
| 12 | IMPRECISE: `invalid_limit`, `invalid_offset` cited to `handleError` | Rule 13 gives them to `refusePaging` | FIXED, TRUE | `server/handler_tickets.go#refusePaging` |

## New claims sampled (text that changed or was not checked before)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Twelve not-found sentinels, named (Rule 4) | TRUE | First `if` of `handleError`: the same twelve, in the same order | none |
| 2 | `user.ErrEmailTaken` is tested before the validation group (Rule 4) | TRUE | `email_taken` branch precedes the `user.ErrValidation` branch | none |
| 3 | `ReopenRefusedError` before `ErrClosed`; `ErrSessionRequired` before `capability.ErrForbidden` (Rule 4) | TRUE | Order in `handleError` | none |
| 4 | Only the 500 branch logs, at ERROR (Rule 4) | TRUE | One `slog.Error("internal error", ...)` at the end | none |
| 5 | `ticket.ErrSystemStatusImmutable` is `403 forbidden` (Rule 12) | TRUE | `handleError` | none |
| 6 | The eleven `bad_request` sentinels (Rule 13) | TRUE | Three branches: `ticket.ErrValidation`, `tag.ErrValidation`; `customfield.ErrValidation`; the eight-sentinel group. Eleven | none |
| 7 | `invalid_format`, `body_too_long`, `invalid_reference` (two sentinels), `cannot_link_self`; `422 follower_not_eligible` (Rule 13) | TRUE | `handleError` | none |
| 8 | Empty or white-space-only body: `400 bad_request` "a JSON body is required", whatever the `Content-Type`; the media type is checked after the first non-space byte (Rule 14) | TRUE | `server/respond.go#readJSON`: the skip loop precedes `mime.ParseMediaType`; `#emptyJSON` | none |
| 9 | Messages for 415 and 413; field name cut to 100 characters; type error names field and wanted type; "unexpected data after the JSON body"; "invalid JSON" (Rule 14) | TRUE | `readJSON`, `#refuseJSON` | none |
| 10 | `mfa_required` is written by `RequireMFA`, `RequireMFAOrPasswordChange` and some handlers (Rule 8) | TRUE | `middleware/auth.go` two sites; `handler_passkeys.go` two; `handler_me.go` one | none |
| 11 | `reauth_required` message "Confirm it's you to continue." (Rule 8) | TRUE | `middleware/reauth.go#RecentAuthOrRefuse` | none |
| 12 | Plain-text allow-list: logo 1, site icon 2, SPA 2 (Rule 3) | TRUE | `server/no_plain_text_errors_test.go` allow-list map | none |
| 13 | "A spent rate-limit budget is `429 rate_limited` with the same message on every throttled route" (Rule 15); "The `429` message is the same for every budget so it does not say which budget was spent" (Security notes) | **WRONG** | `tooManyAttempts` and `middleware/actorlimit.go` write "too many attempts; please wait and try again". Three other `429 rate_limited` answers have their own words: `server/handler_guest.go` "Too many of this ticket's uploads were refused. Please try again later." and "You can attach at most %d files an hour to this ticket. Please try again later."; `server/handler_tickets.go` (`ResolveOnBehalf`) "too many tickets filed with reporter_email; please wait and try again". The second guest message names the budget and its size. The `tooManyAttempts` comment speaks of "a spent credential budget", not every budget | See required fix 1 |
| 14 | "The gates that write `401` and `403` ... are attached to each route, so they run only after the route lookup has matched. The unknown-path `404` is therefore given before any credential check" (Flows, paragraph under the diagram) | IMPRECISE | True for a path that no sub-router owns (`/api/nope`, `/api/v1/nope`): the cited test pins it. Not true under a sub-router that installs its gates with `r.Use`: `ticketRouter`, `adminRouter`, `groupsRouter` and `meRouter` do (`routes.go`), and chi runs a mounted router's middleware before that router looks the route up (`Mux.updateRouteHandler` chains the middlewares in front of `routeHTTP`). So an unauthenticated `GET /api/v1/tickets/x/nope` or `/api/v1/admin/nope` meets `RequireRole` first and is `401`. The cited test agrees: its cases under `/tickets` and `/admin` all use a signed-in caller. Confirmed with a scratch program outside the worktree, built against this module's chi: a router with a `Use` gate mounted under `/api/v1` answers the gate's 401 for an unknown path and for a wrong method under the mount, and the parent's 404 and 405 outside it | See required fix 2 |
| 15 | `Retry-After`: whole seconds, rounded up, never 0 (Rule 15) | TRUE | `tooManyAttempts`: `max(1, int(math.Ceil(...)))`; the guest routes' `retryAfterSeconds` does the same | none |
| 16 | A limiter fault falls through `handleError` to 500; the tarpit only skips its delay (Rule 16) | TRUE | `respond.go#allowOrRefuse`, `#Server.tarpitIfExceeded` | none |
| 17 | OAuth shape: `error_description` left out when empty; `Cache-Control: no-store` and `Pragma: no-cache`; 404 is `not_found`; 405 only while connections are effective (Rule 18) | TRUE | `server/connections.go#oauthError`; `server/oauth_server.go#oauthNotFound`, `#Server.oauthMethodNotAllowed` | none |
| 18 | MCP transport refusals: `400 bad_request`, `413 request_too_large`, `403 forbidden`, `429 too_many_streams` (Rule 21) | TRUE | `mcp/server.go` lines 636, 651, 658, 752, each through `apierr.Write` | none |
| 19 | A key that is not the caller's own, addressed by a machine credential, is 404 (Rule 10) | TRUE | `handler_admin_credentials.go#Server.handleDeleteAPIKey` wraps `auth.ErrNotFound` | none |
| 20 | OpenAPI `Error` component at line 14260 with the two quoted descriptions; `ConnectError` and `OAuthError` exist (Interfaces) | TRUE | `docs/api/openapi.yaml` lines 14260, 14284, 16185. The `code` description continues ", e.g. bad_request, not_found, forbidden." | none |
| 21 | Handlers write `already_configured` 409, `signup_disabled` 403, `saml_not_configured` 503, `conflict` and `too_many_keys` 409 (Open questions) | TRUE | `handler_setup.go`, `handler_signup.go`, `handler_auth.go`, `handler_admin_credentials.go` | none |
| 22 | Diagram: `ActorLimit` can refuse before the route lookup, with 429, or 500 if the counter fails | TRUE | `buildRouter`: `ActorLimit` is a root middleware, so it runs before chi's route match and its not-found handler | none |

Rules 1, 2, 6, 7, 9, 11, 17, 19, 20 and 22 were true in the first review and their text did not change; they were not re-traced.

## Gaps a rebuilder would have to guess

1. Which `429` answers carry their own message (claim 13). The complete list can live in the planned `error-codes` note, but this note must not say there is one message.
2. What an unknown path or a wrong method answers under a gated sub-router (claim 14).

## Diagram check

The order drawn (origin guard, identify the caller, `ActorLimit`, route lookup, per-route gates, decode, handler) is right for a request to a route that no gated sub-router owns, and for every request once a route has matched. For a path under `/tickets`, `/admin`, `/groups` or `/me` the sub-router's `RequireRole` and `RequireMFA` run before that sub-router's route lookup. One sentence under the diagram covers it (fix 2); the diagram itself can stay.

## Required fixes

1. Rule 15. Old: `A spent rate-limit budget is 429 rate_limited with the same message on every throttled route and a Retry-After of ...` New: `A spent rate-limit budget is 429 rate_limited with a Retry-After of ... . Every route that answers through `tooManyAttempts`, and the per-account write limit, share one message, "too many attempts; please wait and try again", so the answer does not say which budget was spent. Three budgets have their own words: the two guest upload budgets and the reporter_email budget on ticket creation.` Cite `backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment` beside `tooManyAttempts`. Security notes, third bullet, old: `The 429 message is the same for every budget so ...` New: `The 429 message is the same for every credential budget so ...`.
2. Flows, paragraph under the diagram. After "so they run only after the route lookup has matched" add: `That holds for a path no sub-router owns. The ticket, admin, groups and me sub-routers install their role and MFA gates on the whole sub-router, and chi runs those before the sub-router looks the route up, so an unknown path or a wrong method under them answers 401 to a caller with no credential.` Change "The unknown-path `404` is therefore given before any credential check" to "An unknown path outside those sub-routers is therefore answered before any credential check".

## Open questions in the note

Both are real.

## What I could not check

- I ran no test of the server package. Claim 14 was confirmed on chi alone (a scratch router), not on the real router; a one-line test (unauthenticated `GET /api/v1/tickets/x/nope` answers 401) would pin it.
- Which of the nineteen `tooManyAttempts` and `allowOrRefuse` call sites guard which route was not listed one by one.
