---
title: "Review: auth-methods-and-scopes"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: auth-methods-and-scopes

Accuracy review of [[auth-methods-and-scopes]] at the pinned commit. Zero-tolerance area
(authorisation) and zero tolerance on counts: all 20 rules and 5 edge cases were traced and every
number was recounted.

## Summary verdict

**FAIL**, narrowly. One WRONG statement: the callout under edge case 5 says no test pins the
requester-owned key refusal in `APIKeyAuth`. One does. Every count is right (13 resources, 22
scopes, 9 write scopes, ceilings 22, 4 and 0, 6 read and 5 write tools, 4 guest routes, the whole
routes-per-scope table), and all 20 rules are true, two of them imprecisely. The fixes are small.

Counts: 52 claims checked (20 rules, 5 edge cases and 1 callout, 4 security notes, 15 table rows,
3 open questions, 4 others), 1 wrong, 3 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD. The routes-per-scope table was recounted by a script over
the `routePolicy` literal. No Go test was run (the shared database was in use); cited test bodies
were read.

## Recount

| Quantity | Note | Code | Verdict |
|---|---|---|---|
| Scope resources | 13 | `resources` has 13 entries, in the order the note lists | TRUE |
| Offered scopes | 22 | `All()`: 13 read and 9 write | TRUE |
| Write scopes offered | 9 | 13 less `audit`, `requester_search` (`writable`) less `users`, `settings` (`offeredWritable`) | TRUE |
| Admin ceiling | 22 | `ScopesForRole("admin")` is `All()` | TRUE |
| Staff ceiling | 4 | `tickets:read`, `tickets:write`, `groups:read`, `requester_search:read` | TRUE |
| Requester ceiling | 0 | `nil` | TRUE |
| Read tools, write tools | 6, 5 | `ToolScopes`: 6 and 5 of 11 | TRUE |
| Scopes a connection may hold | 2 | `connection.Grantable` | TRUE |
| Guest-token routes | 4 | four `classGuest` rows | TRUE |
| Ways to carry a credential | 5 | cookie; `ApiKey `; `Bearer ` JWT; `Bearer ghd_at_`; `Guest ` | TRUE |
| Authorization scheme prefixes | `ApiKey `, `Bearer `, `Guest `, case-sensitive, one space | `apiKeyScheme`, `bearerScheme`, `GuestAuth` `prefix`, all `strings.HasPrefix` | TRUE |
| Machine routes | (sum of the table) 107 | 107 `classMachine` rows of 210 | TRUE |

Routes per scope, from `routePolicy`:

| Scope | Note | Recount |
|---|---|---|
| `tickets:read` | 21, plus redelivery | 21, plus redelivery |
| `categories:write` | 20 | 20 |
| `tickets:write` | 13 | 13 |
| `categories:read` | 10 | 10 |
| `settings:read` | 8 | 8 |
| `groups:read` | 5 | 5 |
| `tags:write`, `sla:write`, `groups:write`, `credentials:read`, `canned_responses:write` | 3 each | 3 each |
| `webhooks:read`, `users:read`, `plugins:write` | 2 each | 2 each |
| `webhooks:write` | 1, plus redelivery | 1, plus redelivery |
| `tags:read`, `sla:read`, `plugins:read`, `credentials:write`, `canned_responses:read`, `audit:read` | 1 each | 1 each |
| none | 1 (`GET /api/v1/me`) | 1 |
| needed by no route | `requester_search:read`, `users:write`, `settings:write` | the same three |

## Claims table

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| R1 | Five ways; prefixes compared case-sensitively with one space | TRUE | `auth.go` constants; `ConnectionAuth`; `GuestAuth` |
| R2 | Order `SessionAuth`, `APIKeyAuth`, `BearerAuth`; `ConnectionAuth` after them on MCP; each skips when an actor is set; none refuses | IMPRECISE (minor) | Order is right (`buildRouter`, `ProtectMCP`). "None of them refuses" is true of a bad credential; `ConnectionAuth` answers `500` on a fault, which rule 6 says. `SessionAuth` skips on the header, not on an actor |
| R3 | `ApiKey ` or `Bearer ` header: the cookie is never read; other schemes leave the session | TRUE | `hasExplicitCredential`; `TestSessionAuth_KeyHeaderWins` table (`Basic`, `Guest`, `Negotiate`, `apikey`, bare `ApiKey` keep the session) |
| R4 | Key looked up by SHA-256 of the text after `ApiKey `; four no-actor cases; the actor | TRUE | `APIKeyAuth`, `HashToken`. The cited test pins expiry only |
| R5 | HS256 JWT; four no-actor cases; version rule; the actor | TRUE (gap) | `BearerAuth`, `IssueAccessToken` (`SigningMethodHS256`). The actor also carries `ClientID` and `OAuthClientRowID` |
| R6 | Connection token read by `ConnectionAuth` on the MCP chain only; "the answer is the same `401` as no credential"; fault is `500` | IMPRECISE | Status and body are the same. The `WWW-Authenticate` header is not: `mcpChallenge` adds `error="invalid_token"` when `TokenRejected` is set, which is how an app knows to refresh. While connections are off there is no challenge at all |
| R7 | Guest link: every failure one identical `404 not_found` | TRUE | `GuestAuth`, `guestNotFound`. A fault reading the catalogue levels is `500` (not a token failure) |
| R8 | Every machine credential has `MFAPassed` true | TRUE | three authenticators |
| R9 | 13 resources | TRUE | recount |
| R10 | 22 scopes; which write scopes are missing and why | TRUE | recount |
| R11 | `ParseScope` accepts and refuses | TRUE | `ParseScope`: `*` has no colon; `tickets:*` fails the action check |
| R12 | `Allows`: same resource and same action or `write`; unparsable granted scope ignored; empty grants nothing | TRUE | `Allows` |
| R13 | `RequireScope` and `RequireResource`; `GET` and `HEAD` read; `401`; session passes; `403 insufficient_scope` and its words | TRUE | middleware; test asserts the exact message |
| R14 | `DenyMachineCredentials`: `403 session_required` and its words; `401` with no actor | TRUE | `SessionRequiredMessage` |
| R15 | Ceilings; client held to the staff ceiling; `scopes_required`, `invalid_scope` | TRUE | `ScopesForRole`, `checkKeyScopes(w, body.Scopes, user.RoleStaff)` |
| R16 | `requester_search:read` gates a parameter; `403 insufficient_scope`; implied by nothing | TRUE (gap) | `filter.go` `FilterMissingScope`, `writeFilterError`. Over MCP the refusal is a sentence in a `200`, not a `403` |
| R17 | Tool scopes: six read, five write | TRUE | `ToolScopes` |
| R18 | A connection may hold only the two ticket scopes | TRUE | `Grantable`; migration `000076` CHECK |
| R19 | Client token carries the client's scopes or the named subset; `400 invalid_scope`; one hour | TRUE | `grantClientCredentials`, `expires_in` 3600 |
| R20 | Only `GET /api/v1/me` admits a scopeless machine credential | TRUE | `routePolicy`; test body refuses any other |
| E1 | `tickets:read` key creates a ticket: `403` and the message | TRUE | test body |
| E2 | Valid cookie and an unknown `ApiKey`: anonymous | TRUE | `SessionAuth`; the cited test pins that the session is not read; the `401` follows from the gate |
| E3 | Connection token on a REST route: as no credential | TRUE | test walks every `/api/v1` route |
| E4 | Wildcard or malformed scope lists no tool | TRUE | test rows `*`, `tickets:*`, malformed |
| E5 | Requester-owned key authenticates nobody | TRUE | `APIKeyAuth` |
| E5 callout | "No test pins the requester-owned key refusal in `APIKeyAuth` directly" | **WRONG** | `backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody` does exactly that: admin and staff owners get an actor, a requester owner and an owner with no role get none |
| S1 | A scope narrows; scope gate after role gate | TRUE | `RequireScope` comment and router order |
| S2 | No wildcard; deny on empty | TRUE | `Allows` |
| S3 | Machine credentials never pass session-only routes | TRUE | `DenyMachineCredentials` |
| S4 | Connection token confined to the MCP chain | TRUE | `ConnectionAuth` is used in `ProtectMCP` only |
| Q1 | `auth.Subset` has no caller outside its package | TRUE | no non-test caller anywhere |
| Q2 | DESIGN.md gives `GET /users/lookup` to `users`; the code serves it to sessions only; `users:read` opens two routes | TRUE | `routePolicy`: lookup is `classSession`; two `users:read` rows |
| Q3 | DESIGN.md says "the two reference tools" after listing three | TRUE | DESIGN.md text; `ToolScopes` comment names three |

## Gaps

- The MCP `401` challenge (`WWW-Authenticate: Bearer ... resource_metadata, scope`, and
  `error="invalid_token"` for a refused token) is not in this note. It is part of how a client
  authenticates. A link to [[oauth-and-well-known]] or [[mcp-connections]] at rule 6 would do.
- `Authorization: Basic` is a sixth place a credential travels: the client id and secret on a form
  request to `POST /api/v1/auth/oauth/token`. It authenticates no API request, so "five ways" is
  right, but a client author needs it here or a pointer to it.
- Rule 5: the actor's `ClientID` and `OAuthClientRowID`.
- The role gate order with `RequireMFA` and `ActorLimit` is not in the diagram (see below).

## Diagram check

The flowchart matches the code for what it shows: `SessionAuth` first and only without an `ApiKey`
or `Bearer` header, then `APIKeyAuth`, `BearerAuth`, and `ConnectionAuth` on the MCP chain only;
`RequireRole` answers `401` and `403`; a machine credential then meets the scope gate or the
session-only gate. It leaves out `RequireMFA` (`403 mfa_required`, `403 password_change_required`)
and `ActorLimit`, which sit between the role gate and the handler on most routes. Acceptable for a
diagram about credentials; say so in the caption.

## Disagreements between DESIGN.md and the code

Confirmed, both already flagged by the note:

- DESIGN.md, section "Credential Scopes", `users` row: covers "the requester lookup
  (`GET /users/lookup`, #444)". The code serves that route to sessions only. DESIGN.md contradicts
  itself here: its `requester_search` row says the lookup "stays session-only".
- DESIGN.md, section "Credential Scopes": "The two reference tools" after a list of three.

## Required fixes

1. Edge case 5 callout, old: "> [!question] No test pins the requester-owned key refusal in
   `APIKeyAuth` directly; the tests found pin the lifecycle deletes. Not verified further." ->
   delete the callout, and change the item's citation to
   `(test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody)`.
2. Rule 6, old: "a refused token sets no actor, so the answer is the same `401` as no credential;"
   -> new: "a refused token sets no actor, so the answer is the `401` of the role gate, with the
   same body as no credential; its `WWW-Authenticate` challenge also says
   `error="invalid_token"`;". Add `(src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge)`.
3. Rule 2, old: "None of them refuses:" -> new: "None of them refuses a bad credential:".
4. Rule 16: add that over MCP the refusal is a tool error, not a `403`.
5. Add the pointer for HTTP Basic at the token endpoint.

## What could not be checked

- No Go test was run. Test bodies were read.
- The data notes the Data table links to were not opened; column names were checked against the
  migrations (`hashed_token`, `hashed_secret`, `scopes`).
