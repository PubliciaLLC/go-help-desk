---
title: "Review: auth-methods-and-scopes (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: auth-methods-and-scopes (recheck)

Second-pass accuracy review of [[auth-methods-and-scopes]] at the pinned commit, after the note
failed its first review ([[auth-methods-and-scopes-review]]) and a fixer applied the findings.
Reviewer: Fable. Zero-tolerance area (authorization). Each first-round finding was checked against
the code, not against the first review; every number was recounted; and a new sample was drawn,
weighted to the text the fixer added.

## Summary verdict

**PASS WITH FIXES.** The note does not fail a second time. All five first-round fixes are applied.
Four are true as written. The fifth, rule 6, is true only while connections are on: the fixer
used the first review's sentence word for word, and that sentence left out the condition. It is
counted IMPRECISE, not WRONG, because what it says about a refused token is what the code does
whenever a challenge is sent at all. No claim is WRONG, and every count is right.

Counts: 38 claims checked (5 first-round fixes, 12 recounted numbers, the routes-per-scope table among them, recounted
by script; 21 newly sampled claims), 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD. The routes-per-scope table and the class totals were
recounted from a walk of the real router (a test file added to package `server` through
`go test -overlay`, nothing written to the worktree, no database, `TEST_DATABASE_URL` unset),
which ran `probeRoute` and `measuredRule` on each of the 210 routes. No database-backed test was
run. This note says nothing about the unmerged MFA work, and nothing in it describes that work as
existing.

## First-round fixes, checked in the code

| # | First-round finding | Applied | True in the code |
|---|---|---|---|
| 1 | Edge case 5: a test does pin the requester-owned key refusal | yes; the callout is gone and the test is cited | TRUE. `middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody`: admin and staff owners get an actor, a requester owner and an owner with no role get none |
| 2 | Rule 6: the refused token's `401` differs in its challenge | yes | IMPRECISE, see N1 |
| 3 | Rule 2: "None of them refuses a bad credential" | yes | TRUE. Each authenticator calls `next` on every failure; the only answers they write are the `500`s of `ConnectionAuth` on a fault |
| 4 | Rule 16: over MCP the refusal is a tool error, not a `403` | yes | TRUE. `AllowedForViewer` returns `FilterMissingScope`; REST maps it to `403 insufficient_scope` in `writeFilterError`; `mcp_list_filters_test.go` asserts the same words as a tool refusal |
| 5 | Pointer for HTTP Basic at the token endpoint | yes, in rule 1 | TRUE. `readTokenRequest` calls `readBasic` only for a form request; `readBasic` takes the client id and secret from `Authorization: Basic`. [[error-codes]] rule 4 holds the challenge |

## Recount

| Quantity | Note | Code | Verdict |
|---|---|---|---|
| Scope resources | 13 | `resources`: 13, in the note's order | TRUE |
| Offered scopes | 22 | `All()`: 13 read, 9 write | TRUE |
| Admin, staff, requester ceilings | 22, 4, 0 | `ScopesForRole` | TRUE |
| Read tools, write tools | 6, 5 | `ToolScopes`: 6 and 5 of 11 | TRUE |
| Scopes a connection may hold | 2 | `connection.Grantable` | TRUE |
| Guest-token routes | 4 | 4 routes measured `guest` | TRUE |
| Machine routes | 107 (sum of the table) | 107 of 210 measured `machine` | TRUE |
| Routes per scope | 21 scopes and `none` | recounted from the measured key scopes of the 107 machine routes; every row equal, redelivery the one route with two scopes, `GET /api/v1/me` the one with none | TRUE |
| Scopes needed by no route | `requester_search:read`, `users:write`, `settings:write` | the same three | TRUE |
| Token lifetime | one hour | `expires_in: 3600` | TRUE |
| `users:read` routes | 2 | `GET /api/v1/admin/users`, `GET /api/v1/admin/users/{id}` | TRUE |
| Ways to carry a credential | 5, and Basic as a sixth place | cookie, `ApiKey `, `Bearer ` JWT, `Bearer ghd_at_`, `Guest `; Basic on the token form | TRUE |

## New claims sampled

| # | Claim (short) | Where | Verdict | Evidence |
|---|---|---|---|---|
| N1 | A refused connection token's `WWW-Authenticate` challenge "also says `error=\"invalid_token\"`" | Rule 6 | IMPRECISE | `mcpChallenge` sets the header only when connections are effective and `BASE_URL` can be an issuer (`if issuer, ok := Issuer(...); on && ok`). `ConnectionAuth` refuses every token while connections are off (`!on`), and then the `401` carries no `WWW-Authenticate` header at all. The sentence has no condition |
| N2 | Same body as no credential | Rule 6 | TRUE | the refusal passes on to `RequireRole`, which writes the one `401 unauthorized` |
| N3 | A fault reading the store or the switch is `500 internal_error` | Rule 6 | TRUE | two `apierr.Write(..., 500, "internal_error", ...)` in `ConnectionAuth` |
| N4 | `ghd_at_` or `ghd_rt_` after `Bearer ` is read by `ConnectionAuth` only | Rule 6 | TRUE | `connection.AccessPrefix`, `connection.RefreshPrefix`; `ConnectionAuth` is built in `ProtectMCP` only |
| N5 | Basic "carries the client id and secret ... and authenticates no API request" | Rule 1 | TRUE | `readBasic`; `hasExplicitCredential` does not know `Basic`, and no authenticator reads it |
| N6 | A key is looked up by the SHA-256 of the text after `ApiKey `; the four no-actor cases | Rule 4 | TRUE | `APIKeyAuth`: lookup error, `key.Expired`, `!u.IsActive()`, empty `ScopesForRole` |
| N7 | The actor of a key: owner, owner's role, `MFAPassed`, `Machine`, the key's scopes and id | Rule 4 | TRUE | the `Actor` literal in `APIKeyAuth` |
| N8 | A token with no secret version is accepted until it expires | Rule 5 | TRUE | `claims.SecretVersion != "" && ...` |
| N9 | The client's user must be active and a service account | Rule 5 | TRUE | `!u.IsActive() || !u.ServiceAccount` |
| N10 | Every guest failure is one `404 not_found`; the five causes listed | Rule 7 | TRUE | `GuestAuth` calls `guestNotFound` on each; unknown, expired and rotated tokens are the resolver's one error |
| N11 | `RequireResource`: `GET` and `HEAD` need `read`, every other method `write` | Rule 13 | TRUE | `RequireResource` |
| N12 | A session passes without a scope check | Rule 13 | TRUE | `if !a.Machine { next... }` in `RequireScope` |
| N13 | `403 session_required` and its words; `401` with no actor | Rule 14 | TRUE | `DenyMachineCredentials`, `SessionRequiredMessage` |
| N14 | An empty list is `400 scopes_required`; a scope outside is `400 invalid_scope` | Rule 15 | TRUE | `checkKeyScopes` |
| N15 | An OAuth client is held to the staff ceiling | Rule 15 | TRUE | `checkKeyScopes(w, body.Scopes, user.RoleStaff)` in `handleCreateOAuthClient` |
| N16 | Only a machine credential needs `requester_search:read`; no other scope implies it | Rule 16 | TRUE | `canSearchRequesters`: `!v.Machine || auth.Allows(...)`; `Allows` matches on the resource |
| N17 | The token request's `scope` is space-separated; a scope the client does not hold is `400 invalid_scope` | Rule 19 | TRUE | `strings.Fields(req.Scope)`; `slices.Contains(client.Scopes, sc)` |
| N18 | `ParseScope` accepts `users:write` and `settings:write`, refuses `audit:write` and `requester_search:write` | Rule 11 | TRUE | `writable` against `offeredWritable` |
| N19 | Joining `ConnectionAuth` to another chain "would let it act at an administrator's role with no scope ceiling" | Security notes | TRUE | the comment on `ConnectionAuth` says it in these words |
| N20 | A generated JWT key is stored when `JWT_SECRET` is unset or short | Configuration | TRUE | `config.Config.JWTSecret` comment (under 32 bytes); `resolveJWTSecret` |
| N21 | `auth.Subset` has no caller outside its package | Open question 1 | TRUE | no non-test caller anywhere in `backend` |

## Gaps

- Rule 5: the actor of an OAuth client token also carries `ClientID` and `OAuthClientRowID`
  (noted in the first review, unchanged). A rebuilder needs them for audit and for revocation.
- Rule 2 still says "Each one does nothing when an earlier one has set an actor". `SessionAuth`
  is first and steps aside on the header, not on an actor (rule 3 says so). Minor.
- The diagram still leaves out `RequireMFA` and `ActorLimit`; its caption does not say so. Minor.

## Diagram check

Unchanged since the first review and still right for what it shows: `SessionAuth`, `APIKeyAuth`,
`BearerAuth`, then `ConnectionAuth` on the MCP chain only (the order of `ProtectMCP`, read again);
`RequireRole` answers `401` and `403`; a machine credential then meets the scope gate or the
session-only gate.

## Required fixes

1. Rule 6, old: "its `WWW-Authenticate` challenge also says `error=\"invalid_token\"`, which tells
   a client to refresh." -> new: "while connections are on, its `WWW-Authenticate` challenge also
   says `error=\"invalid_token\"`, which tells a client to refresh; while connections are off
   every connection token is refused and the `401` carries no challenge at all."
2. Rule 5: add "and the client's id (`ClientID`) and row id (`OAuthClientRowID`)" to the actor.

## What could not be checked

- No database-backed Go test was run. Test bodies were read.
- The data notes the Data table links to were not opened in this pass.
