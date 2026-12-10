---
title: "Review: api-conventions"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-conventions

Accuracy review of [[api-conventions]] at the pinned commit. Zero tolerance on counts: every
numbered rule and edge case was traced, and every number was read from the constant that holds it.

## Summary verdict

**FAIL.** One WRONG claim: edge case 3 gives a result (200 rows) that the request as written does
not get (it gets 50). The cause is a fact rule 13 leaves out: without `page`, the admin user list
ignores every other query parameter. All 18 rules are otherwise true, three of them imprecisely.
The fix is two sentences.

Counts: 34 claims checked (18 rules, 5 edge cases, 4 security notes, 3 open questions, 4 others),
1 wrong, 4 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD. No Go test was run (the shared database was in use);
cited test bodies were read.

## Recount of every number

| Number | Note | Code | Verdict |
|---|---|---|---|
| JSON body cap | 1 MiB | `maxJSONBody = 1 << 20` | TRUE |
| Routes where an empty body means `{}` | 4 | four callers of `decodeOptionalJSON` (`handler_tickets.go` twice, `handler_guest.go`, `handler_me_sessions.go`) | TRUE |
| Passkey finish body cap | 64 KiB, `413 too_large` | `maxPasskeyBody = 64 << 10`, `capPasskeyBody` | TRUE |
| REST `limit` default and maximum | 100, 200 | `restPageDefault, restPageMax = 100, 200` | TRUE |
| MCP `limit` default and maximum | 20, 100 | `mcpPageDefault, mcpPageMax = 20, 100` | TRUE |
| `offset` clamp | 2,147,483,647 | `math.MaxInt32` | TRUE |
| Lists paged by `limit` and `offset` | 3 | `pageParams` in `handleListAllConnections` and the audit handler; `pageValues` in the list door | TRUE |
| User list `per_page` default and maximum | 50, 200 | `usersDefaultPerPage = 50`, `usersMaxPerPage = 200` | TRUE |
| Lists with `X-Total-Count` | 2 | `handler_admin_users.go`, `handler_admin_connections.go` | TRUE |
| Mounts that apply `securityHeaders` | 4 | `server.go` twice (`buildRouter`, `ProtectMCP`), `oauth_server.go`, `spa.go` | TRUE |
| HSTS `max-age` | 31536000 | `securityHeaders` | TRUE |
| `Allow` lines for `DELETE /api/v1/tickets` | 2 (`GET`, `POST`) | test table row "collection" | TRUE |

## Claims table

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| R1 | REST under `/api/v1`; `GET /health` the one REST route outside | IMPRECISE | `NewRootMux`: `/api/` and `/health` go to the server. True for the JSON API. The root also serves `/oauth/*` and `/.well-known/*` as HTTP APIs in another shape; say so, or a reader takes "the one route outside" literally |
| R2 | Sub-router roots answer with and without a trailing slash | TRUE | `openapi_spec_test.go#canonicalPath`; `openapi.yaml` info frame |
| R3 | `405 method_not_allowed`, one `Allow` line per method | TRUE | `Server.methodNotAllowed` uses `Header().Add`; test body |
| R4 | One decoder: media type, 1 MiB, `unknown_field` at any depth, nothing after the value | TRUE | `readJSON`, `refuseJSON`; [[errors-and-envelope]] rule 14 is the list it names |
| R5 | Empty body `400 bad_request` "a JSON body is required", except four routes | TRUE | `emptyJSON`; the four callers |
| R6 | Case-insensitive keys, last duplicate wins | TRUE | `encoding/json` behaviour; `openapi.yaml` frame says it |
| R7 | An accepted-and-ignored field is declared on the request type | TRUE | `decodeJSON` comment |
| R8 | Uploads are multipart, not the JSON decoder; passkey finish reads up to 64 KiB, `413 too_large` | IMPRECISE (citation) | Fact is true (`capPasskeyBody`). The citations are `maxJSONBody` and an OpenAPI line; neither is the code that does it. Cite `backend/internal/server/handler_passkeys.go#capPasskeyBody` |
| R9 | Success is JSON; refusal is the envelope | TRUE | `JSON`, `apierr.Write`. One refusal (`invalid_template`) carries extra members; see [[error-codes-review]] |
| R10 | `no-store` under `/api/`, `/oauth/`, `/mcp`; four header mounts; HSTS when `BASE_URL` is `https` | TRUE | `securityHeaders`, `noStorePath`, `auth.SecureCookies` |
| R11 | `limit`/`offset` on three lists; 100 and 200; clamp; `invalid_limit` and `invalid_offset`; empty is absent | TRUE | `pageValues`, `refusePaging`, `errInvalidLimit` text |
| R12 | MCP `list_tickets`: same parser, 20 and 100 | TRUE | `pageLimitsFor`; `doors.go` calls `pageValues` |
| R13 | User list: `page` from 1, `per_page` 50 and 200 clamped; no `page` is page 1; bad values `400 bad_request`; past the end is empty | IMPRECISE (material) | All true when `page` is sent. When `page` is absent, `handleListUsers` replaces the whole query with `page=1`, so `per_page`, `q`, `role` and `service_account` are ignored: the answer is the first 50 and a bad `per_page` is not refused. The handler comment says so ("reads nothing else from the query") |
| R14 | Bare arrays; `X-Total-Count` on two; audit answers `entries`, `total`, `total_capped` | TRUE | handlers; `adminAuditListResponse` |
| R15 | `X-Replies-Searched` and `X-Reply-Index: building`, only for a reply search | TRUE | `writeReplySearchHeaders` |
| R16 | Ticket by UUID or tracking number, any case, spaces trimmed; invisible answers as missing | TRUE | `CanonicalIdentifier`, `ByIdentifier`, `requireTicketAccess` |
| R17 | Other ids are UUIDs; `400 invalid_id` or `400 bad_request` | IMPRECISE (citation) | Fact is true (`invalid_id` is written by 9 functions in 4 files). The citation, `handleError`, writes neither refusal for an id that does not parse. Cite a handler that does, for example `Server.handleRecheckAttachmentReputation` |
| R18 | Query times are RFC 3339, a bad one is a `400`; answers are `time.Time` JSON | TRUE | `parseInstant` (`bad_request` through `FilterError`); audit `errBadFrom`, `errBadTo` |
| E1 | `?limit=100000`: 200 rows, no error | TRUE | test row "limit is capped" |
| E2 | `?limit=0`, `?offset=-1`: `400` on REST and MCP | TRUE | `pageValues`; tests exist |
| E3 | "`?per_page=1000` on the user list: clamped to 200" | **WRONG** | `GET /api/v1/admin/users?per_page=1000` has no `page`, so `handleListUsers` rewrites the query to `page=1` and the answer is 50 rows. The cited test sends `?page=1&per_page=9999`. The clamp to 200 holds only with `page` |
| E4 | `DELETE /api/v1/tickets`: two `Allow` lines; `POST /health`: one | TRUE | test table |
| E5 | Lower-case tracking number with a trailing space: same ticket | TRUE | `CanonicalIdentifier` |
| S1 to S4 | Security notes | TRUE | each restates a rule above |
| Q1 | OpenAPI frame says "exactly three" empty-body operations; code has four | TRUE | `openapi.yaml` info text; `decodeOptionalJSON` comment and callers |
| Q2 | Paging differs by route | TRUE | as R11, R13, R14 |
| Q3 | No test pins rule 6 | TRUE | none found |

## Gaps

- Rule 13, as above: what the user list does without `page`.
- The exact refusal text for a bad `offset` ("offset must be a whole number from 0") is not given;
  the one for `limit` is.
- `HEAD` is not mentioned (chi does not route it to `GET` handlers here); minor.
- The caps on other bodies are not here: the client-credentials form (64 KiB,
  `413 request_too_large`) and the registration body. They are in [[error-codes]] and
  [[oauth-and-well-known]]; a pointer would do.

## Diagram check

The note has no diagram.

## Disagreements between DESIGN.md and the code

- None between DESIGN.md and the code in this note's scope. The OpenAPI file and the code
  disagree (open question 1: three against four); confirmed.

## Required fixes

1. Edge case 3, old: "`?per_page=1000` on the user list: clamped to 200." -> new:
   "`?page=1&per_page=1000` on the user list: clamped to 200. `?per_page=1000` with no `page`:
   the first 50, because the query is ignored without `page`."
2. Rule 13, old: "a request with no `page` is page 1." -> new: "a request with no `page` is
   page 1 at 50 per page, and every other query parameter (`per_page`, `q`, `role`,
   `service_account`) is ignored, bad values included." Keep the rest.
3. Rule 8: cite `backend/internal/server/handler_passkeys.go#capPasskeyBody`.
4. Rule 17: cite a handler that writes `invalid_id`.
5. Rule 1: add "(the OAuth endpoints at `/oauth/` and `/.well-known/` are not REST and are in
   [[oauth-and-well-known]])".

## What could not be checked

- No Go test was run. Test bodies were read.
- That every OpenAPI operation follows these rules (Interfaces) was not checked operation by
  operation.
