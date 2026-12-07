---
title: "Review: api-conventions (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-conventions (recheck)

Second-pass accuracy review of [[api-conventions]] at the pinned commit, after the note failed its
first review ([[api-conventions-review]]) and a fixer applied the findings. Reviewer: Fable. Zero
tolerance on counts. Each first-round finding was checked against the code, not against the first
review, and a new sample was drawn.

## Summary verdict

**PASS WITH FIXES.** The note does not fail a second time. All five first-round fixes are applied
and all five are true in the code, including the one that failed the note: edge case 3 now gives
the right answer for both requests. Every number is right. No claim is WRONG. One edge case that
the first review passed is IMPRECISE: it gives an HTTP status and code for a refusal that MCP
answers as a tool error.

Counts: 31 claims checked (5 first-round fixes, 12 recounted numbers, 14 newly sampled claims),
0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD. No Go test was run (another agent holds the shared
database); test bodies were read.

## First-round fixes, checked in the code

| # | First-round finding | Applied | True in the code |
|---|---|---|---|
| 1 | Edge case 3: `?per_page=1000` alone is not clamped to 200 | yes | TRUE. `handleListUsers` replaces the query with `page=1` when `page` is absent (`r.URL.RawQuery = "page=1"`), so the answer is `usersDefaultPerPage`, 50. With `page`, `handleListUsersPaged` takes `min(perPage, usersMaxPerPage)`, 200 |
| 2 | Rule 13: without `page` every other parameter is ignored, bad values included | yes | TRUE. The same line drops `per_page`, `q`, `role` and `service_account` before anything parses them. `TestAdminUsers_ServiceAccountFilterIsIgnoredUnpaged` exists and pins one of them |
| 3 | Rule 8: cite `capPasskeyBody` | yes | TRUE. `maxPasskeyBody = 64 << 10`; over it is `413 too_large` |
| 4 | Rule 17: cite a handler that writes `invalid_id` | yes | TRUE. `handleRecheckAttachmentReputation` answers `400 invalid_id` "invalid attachment id" when the id does not parse |
| 5 | Rule 1: the OAuth endpoints are not REST | yes | TRUE. `NewRootMux` sends `/oauth/` and `/.well-known/` to the OAuth router |

## Recount of every number

| Number | Note | Code | Verdict |
|---|---|---|---|
| JSON body cap | 1 MiB | `maxJSONBody`, used by `readJSON` | TRUE |
| Routes where an empty body means `{}` | 4 | four callers of `decodeOptionalJSON`: `handler_tickets.go` twice, `handler_guest.go`, `handler_me_sessions.go` | TRUE |
| Passkey finish cap | 64 KiB | `maxPasskeyBody = 64 << 10` | TRUE |
| REST `limit` default, maximum | 100, 200 | `restPageDefault, restPageMax = 100, 200` | TRUE |
| MCP `limit` default, maximum | 20, 100 | `mcpPageDefault, mcpPageMax = 20, 100` | TRUE |
| `offset` clamp | 2,147,483,647 | `math.MaxInt32` in `pageValues` | TRUE |
| Lists paged by `limit` and `offset` | 3 | ticket list, admin audit, admin connections (`pageParams` in `handleListAllConnections`) | TRUE |
| User list `per_page` default, maximum | 50, 200 | `usersDefaultPerPage`, `usersMaxPerPage = 200` | TRUE |
| Lists with `X-Total-Count` | 2 | `handler_admin_users.go`, `handler_admin_connections.go` | TRUE |
| Mounts that apply `securityHeaders` | 4 | `buildRouter`, `ProtectMCP`, the OAuth router, the app | TRUE |
| HSTS `max-age` | 31536000 | `securityHeaders` | TRUE |
| `Allow` lines for `DELETE /api/v1/tickets` | 2 | the OpenAPI frame and the test say `GET` and `POST` | TRUE |

## New claims sampled

| # | Claim (short) | Where | Verdict | Evidence |
|---|---|---|---|---|
| N1 | With a `page`, a bad `page`, `per_page`, `role` or `service_account` is `400 bad_request` | Rule 13 | TRUE | four `Error(w, http.StatusBadRequest, "bad_request", ...)` in `handleListUsersPaged` |
| N2 | A page past the end is an empty array | Rule 13 | TRUE | the offset is capped at `math.MaxInt32`; the handler comment |
| N3 | `no-store` under `/api/`, `/oauth/` and `/mcp` | Rule 10 | TRUE | `noStorePath`: `/api/`, `/oauth/`, `/mcp`, `/mcp/` |
| N4 | The logo, the site icon files and attachment downloads set another `Cache-Control` | Rule 10 | TRUE | `handler_logo.go` (`public, max-age=300`), `handler_site_icon.go`, `handler_attachments.go` (`private, no-cache`) |
| N5 | The four fixed headers and their values | Rule 10 | TRUE | `securityHeaders` |
| N6 | HSTS only when `BASE_URL` is `https` | Rule 10 | TRUE | `auth.SecureCookies(baseURL)` decides |
| N7 | `Content-Type` must be `application/json`, parameters allowed | Rule 4 | TRUE | `mime.ParseMediaType` in `readJSON`; else `415 unsupported_media_type` |
| N8 | A body of white space only is empty | Rule 5 | TRUE | the byte loop in `readJSON`; `emptyJSON` writes "a JSON body is required" |
| N9 | An empty `limit` or `offset` counts as absent | Rule 11 | TRUE | `if v := q.Get("limit"); v != ""` |
| N10 | `X-Replies-Searched` and `X-Reply-Index: building`, only for a reply search | Rule 15 | TRUE | `writeReplySearchHeaders` returns at once when `!f.SearchReplies` |
| N11 | Query times are RFC 3339; a bad one is a `400` | Rule 18 | TRUE | `parseInstant` (`time.RFC3339`); `errBadFrom`, `errBadTo` |
| N12 | The audit list answers `entries`, `total`, `total_capped` | Rule 14 | TRUE | `adminAuditListResponse` |
| N13 | "`?limit=0` or `?offset=-1`: `400 invalid_limit` or `400 invalid_offset`, on REST and MCP alike" | Edge case 2 | IMPRECISE | REST: true. MCP: the cited test (`TestListPaging_SameRefusalsOnBothSurfaces`) asserts the tool call is refused with the same words (`mcpRefused`, a tool error inside a `200`). There is no `400` and no code over MCP; [[error-codes]] says a tool refusal carries no code |
| N14 | Lines 29, 33 and 61 of `docs/api/openapi.yaml` say what they are cited for | Rules 2, 6, 8 | TRUE (line 33 is loose) | line 29 is the duplicate-key sentence, line 61 the trailing-slash sentence. Line 33 is the "except exactly three" sentence; the passkey and multipart sentence it is cited for is on lines 35 to 38 |

## Gaps

- The refusal text for a bad `offset` ("offset must be a whole number from 0") is still not
  given; the one for `limit` is. Minor.
- `HEAD` is still not mentioned. Minor.

## Diagram check

The note has no diagram.

## Required fixes

1. Edge case 2, old: "`?limit=0` or `?offset=-1`: `400 invalid_limit` or `400 invalid_offset`, on
   REST and MCP alike." -> new: "`?limit=0` or `?offset=-1`: `400 invalid_limit` or
   `400 invalid_offset` on REST; over MCP the `list_tickets` call is refused with the same words,
   as a tool error with no status or code."
2. Rule 8: change the citation `docs/api/openapi.yaml:33` to `docs/api/openapi.yaml:35`.

## What could not be checked

- No Go test was run. Test bodies were read.
- That every OpenAPI operation follows these rules was not checked operation by operation.
