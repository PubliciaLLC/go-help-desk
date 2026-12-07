---
title: "Review: api-keys"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: api-keys

Accuracy review of [[api-keys]] at the pinned commit. Zero-tolerance area (machine credentials):
every numbered rule and edge case was traced, plus every Security note, the Interfaces section,
the three diagrams, Configuration and the audit table.

## Summary verdict

**FAIL.** Two WRONG claims in a zero-tolerance note. Neither is in a numbered rule: one is the
ordered error list under Interfaces, the other is a Security note that misreports DESIGN.md. All 42
rules and 16 edge cases are true as written, three of them imprecisely. The note goes back to its
writer for the fixes below; the fixes are small.

Counts: 87 claims checked (42 rules, 16 edge cases, 6 security notes, 23 others), 2 wrong,
3 imprecise, 0 unverifiable.

The writer's riskiest claims all hold: the owner-change deletion (data-modifying CTE in
`SetUserRoleUnlessLastAdmin`, then `RevokeAPIKeysOutsideScopes` as `lifecycleWrite`'s sweep in the
same transaction; a promotion deletes a key holding a string the ceiling does not list); key
creation as one statement (owner `FOR SHARE`, creator epoch `FOR SHARE` when given, count below 25);
the `APIKeyAuth` order (lookup, expiry, owner active, empty ceiling, then the inline last-used write
at five minutes); and the webhook pause (computed at read time by `pausedSet`, the queued retry
dropped with `paused` in `deliverQueued`). Recount: `auth.All` is 22 (13 read, 9 write: 11 writable
resources less `users` and `settings`), staff ceiling 4, requester ceiling 0, `MaxKeysPerAccount` 25.

Method: code read at the worktree HEAD. No Go test was run this round (the shared Postgres was in
use by another agent); every cited test was opened and its body read instead. No schema probe was
needed: the claims here are about statements and handlers, not column definitions.

## Claims table

Rules. "TRUE" means the cited source says it and the sentence is accurate.

| # | Claim (short) | Verdict | Evidence |
|---|---|---|---|
| R1 | `GHD_` + 32 random bytes as 64 hex | TRUE | `apikey.go#GenerateToken`; `issueAPIKey` prepends `GHD_` |
| R2 | SHA-256 hex of the whole string stored, never the raw key | TRUE | `issueAPIKey` hashes after the prefix is added; `HashToken` |
| R3 | 201 carries `token`; `hashed_token` never serialised | TRUE | `issueAPIKey` map; `APIKey.HashedToken` tagged `json:"-"` |
| R4 | `Authorization: ApiKey <key>`, hashed before lookup | TRUE | `APIKeyAuth` |
| R5 | `ApiKey ` or `Bearer ` header never uses the cookie | TRUE | `hasExplicitCredential`, `SessionAuth`; test body confirms, including `apikey` (lower case) and bare `ApiKey` still using the session |
| R6 | Actor: owner id, stored role, `MFAPassed`, scopes, `Machine` | TRUE (gap) | `APIKeyAuth`. It also sets `APIKeyID`; see gaps |
| R7 | No actor on failed lookup, expiry, inactive owner, empty ceiling | TRUE | `APIKeyAuth`, in that order |
| R8 | Create needs session, second factor, fresh proof; a key gets `session_required` | IMPRECISE | True on `/me`. On the admin route `RequireResource(credentials)` is group middleware and runs before `DenyMachineCredentials`, so an administrator's key without `credentials:write` gets `403 insufficient_scope`, and a staff key gets `403 forbidden` from `RequireRole(admin)` |
| R9 | Admin create: owner rules and their codes; owner judged before scopes | TRUE | `handleCreateAPIKey`. Order in code: deleted, service account, requester, administrator, disabled |
| R10 | Staff need the setting; admin does not; requester `403 forbidden` | TRUE | `mayCreateAPIKeys`; `RequireRole(admin, staff)` on the POST |
| R11 | `/me` refuses `user_id` with `400 bad_request` | TRUE | `handleCreateMyAPIKey` |
| R12 | Name checked first on both routes; 1 to 100 runes; Cc, Cf, Zl, Zp refused | IMPRECISE | Rule is right. "First" is right for the admin route; on `/me` the setting check (`api_keys_not_allowed`) and the JSON decode come before it, as the note's own error list says |
| R13 | Scopes required, de-duplicated, `scopes_required` / `invalid_scope` | TRUE | `checkKeyScopes` |
| R14 | Ceilings 22, 4, 0; table written out and tested against the router | TRUE | `ScopesForRole`, `All`; recounted |
| R15 | `users:write`, `settings:write` parse but are not offered; `audit:write`, `requester_search:write` do not parse | TRUE | `offeredWritable`, `writable`, `ParseScope`, `WithinRole` |
| R16 | Scope narrows; read for GET and HEAD, write otherwise; after the role check | TRUE | `RequireResource`, `RequireScope`, `Allows` |
| R17 | `requester_search:read` implied by nothing; handler checks it | TRUE | `ResourceRequesterSearch` comment; the cited test is a guard that such a handler test exists |
| R18 | Lifetime 1 to 5 or -1, default 2; 0 and 6 refused | TRUE | `ValidAPIKeyMaxLifetime`, `APIKeyMaxLifetimeDefault`; test body |
| R19 | `expires_at` required under a limit; three codes; -1 allows none | TRUE (gap) | `checkKeyExpiry`. An empty or blank `expires_at` string is treated as absent |
| R20 | Lifetime checked at creation only; `beyond_limit` marks | TRUE | `checkKeyExpiry`, `beyondLimit` |
| R21 | Cap 25, expired included, in the SQL, `409 too_many_keys`, racy | TRUE | `auth.sql:44`, `keyCreateError`, `MaxKeysPerAccount` |
| R22 | Owner read `FOR SHARE`; five owner conditions; one statement | TRUE | `auth.sql:31-44` |
| R23 | Creator epoch `FOR SHARE` for a session-made key | TRUE | `creator` CTE; `CreateAPIKeyFromSession`; `issueAPIKey` passes `asking.Epoch` |
| R24 | A key cannot make a key | TRUE | routes; test covers POST, GET, scopes and DELETE under `/me/api-keys` for a staff key, an admin key and an OAuth client |
| R25 | What a key cannot change | TRUE | Each listed route carries `DenyMachineCredentials` in `adminRouter` / `meRouter`. The cited test covers the password and MFA routes only |
| R26 | `GET /me` whatever the scopes | TRUE | `meRouter` last group: `RequireMFA` only |
| R27 | Admin list: session sees all with owner; a key sees itself | TRUE | `handleListAPIKeys` |
| R28 | Admin revoke: session any; key only itself, `404` otherwise; needs `credentials:write` | TRUE | `handleDeleteAPIKey`; no `DenyMachineCredentials` on the DELETE |
| R29 | `/me` revoke includes the owner in the `WHERE` | TRUE | `auth.sql:63` |
| R30 | List and revoke not behind the setting | TRUE | `meRouter`; `mayCreateAPIKeys` is called by the create handler only |
| R31 | Disable and soft delete delete every key in the transaction | TRUE | `users.sql:372`, `:409`; sweep `DeleteAllAPIKeysForUser` |
| R32 | Role change deletes keys outside the new ceiling; second DELETE; promotion and unlisted strings | TRUE (gaps) | `users.sql:478-484`, `:503-511`; `SetRoleUnlessLastAdmin`. See gaps for three cases the rule leaves out |
| R33 | Admin password reset with `revoke_api_keys` | TRUE | `handleAdminResetPassword`; `AdminSetPassword` passes the sweep only when asked |
| R34 | `api_keys_revoked` in the transaction; failure undoes the change | TRUE | `lifecycleWrite` (written only when the count is above zero) |
| R35 | Enabling restores no key | TRUE | keys are deleted, not flagged; test exists |
| R36 | Expired at the instant; no job deletes | TRUE | `Expired`; the only `DELETE FROM api_keys` statements are the five in `auth.sql` and `users.sql` and migration 000072 |
| R37 | `last_used_at` inline, five minutes, cancellation removed | TRUE | `APIKeyAuth`, `apiKeyUsedGranularity` |
| R38 | Machine and session budgets, 300, reads not counted | TRUE (gap) | `ActorLimit`, `actorBucket`, `config.go:79`. The machine budget is also shared with the account's MCP connection tokens |
| R39 | Pause rule, judged at read | TRUE | `auth.sql:199-208`; `pausedSet` runs in `GetWebhook`, `ListEnabledWebhooks`, `ListWebhooks` |
| R40 | Paused hook sends nothing; queued retry dropped `paused` | TRUE | `WebhookDispatcher.paused`, `deliverQueued` |
| R41 | Reapprove needs a session and a fresh proof, nulls `api_key_id` | TRUE | route; `auth.sql:185` |
| R42 | Restates R27 and R28 | TRUE | as above |

Edge cases.

| # | Verdict | Evidence |
|---|---|---|
| E1 | TRUE | `TestCreateAPIKey_CapAt25` body: 25 succeed, the 26th is `ErrTooManyKeys`, a revoke makes room |
| E2 | TRUE | SQL only; `newKey` in the test sets no `ExpiresAt`, so the callout is correct |
| E3 | TRUE | test runs every lifecycle (role change included), not only disable and delete |
| E4 | TRUE | test exists; `APIKeyAuth` |
| E5 | TRUE | test body: `401` on `GET /api/v1/tickets` |
| E6 | TRUE | test exists; `len(ScopesForRole) == 0` branch |
| E7 | TRUE | test body |
| E8 | TRUE | test body: six attempts all `403`, the owner still signs in |
| E9 | TRUE | test exists; handler |
| E10 | TRUE | test body has all five cases named |
| E11 | TRUE | test body has `users:write` and `settings:read` |
| E12 | TRUE | test body: `-1`, ` -1 ` and `0`, under a limit and under no limit |
| E13 | TRUE | test body: 3 years refused, 1.9 years accepted |
| E14 | TRUE | test body for the 204; the 403 is from `RequireScope`; the callout is correct |
| E15 | TRUE | code; the callout sits on the item's own line, see fixes |
| E16 | TRUE | `RequireScope`. The item carries no `No test pins this` callout although it cites no test |

Security notes.

| # | Verdict | Evidence |
|---|---|---|
| S1 | TRUE | `GenerateToken`: 32 bytes |
| S2 | TRUE | routes and middleware above |
| S3 | TRUE | `DenyMachineCredentials`; test |
| S4 | TRUE | `APIKeyAuth` |
| S5 | **WRONG** | The code comment on `ResourceCredentials` does say a key with `credentials:write` "can mint another credential". DESIGN.md does not: section "Credential Scopes" says "Keys can't make keys: only a signed-in person creates one. (It used to be allowed within the key's own scopes, which still let `credentials:write` mint a successor...)". DESIGN.md agrees with the routes; only the code comment is stale |
| S6 | TRUE | `apiKeyUsedGranularity` |

Others.

| Claim | Verdict | Evidence |
|---|---|---|
| Interfaces: "Errors on create, in the order the code tests them" | **WRONG** | The list puts `requester_cannot_own_key`, `cannot_issue_for_administrator`, `service_account_cannot_own_key`, `user_disabled`, `404 not_found`. `handleCreateAPIKey` tests: unknown or deleted owner (`404 not_found`), service account, requester, administrator, disabled. The list also gives the insert's answers as `too_many_keys`, `conflict`, `user_disabled`, `requester_cannot_own_key`; `authstore.refusal` tests deleted (`404`), disabled, service account (`409 service_account`), requester, role changed, cap, and before all of them `createAPIKey` answers a stale creator epoch `401 session_ended`. `401 session_ended`, the insert's `404` and `409 service_account` are missing |
| Interfaces table, `GET /api/v1/admin/scopes`: "A session" | IMPRECISE | An administrator's session: the route is in `adminRouter` behind `RequireRole(admin)`. Any `role` value other than `admin` or `staff` is `400 bad_request` |
| Interfaces table, other seven rows | TRUE | routes; operation ids `listAPIKeys`, `createAPIKey`, `deleteAPIKey`, `listScopes`, `listMyAPIKeys`, `createMyAPIKey`, `listMyAPIKeyScopes`, `deleteMyAPIKey` all exist in `docs/api/openapi.yaml` |
| Request and 201 fields | TRUE | `issueAPIKey` |
| Configuration (3 items) | TRUE | `settings.go` (`stepUp` writer for both keys), `config.go` |
| Audit table (3 rows) | TRUE | `auditAPIKey`, `lifecycleWrite`, migration `000072` line 27 |
| Concepts: 22, 4, 0, 25 | TRUE | recounted |

## Gap list (what a rebuilder would have to guess)

1. Rule 32 leaves out three behaviours the SQL and the test pin: (a) setting the role the account
   already holds changes nothing else but still deletes the keys outside that role's ceiling (the
   `held` CTE; fourth subtest of `TestSetRole_DemotionRevokesKeysOutsideTheRole`); (b) a key with no
   scopes survives every role change except one to requester (`k.scopes <@ keep` holds for an empty
   array); (c) the "unlisted strings" include `users:write` and `settings:write`, which still parse
   but are in no ceiling, so an administrator's key holding either is deleted on any role change.
2. The store's refusals and their HTTP answers (see the WRONG item): a rebuilder needs the order in
   `authstore.refusal` and the creator check before it. The first flow diagram lists four of the
   seven outcomes.
3. Rule 6 does not say the actor carries the key's id (`APIKeyID`). Rules 27 and 28, the SSE owner
   in [[mcp-server]] and the audit provenance all depend on it.
4. Rule 19: a blank `expires_at` string counts as absent.
5. Rule 38: the machine budget is one per account across keys and MCP connection tokens.
6. Rule 8: the order on the admin route is role, second factor, scope (`RequireResource`), machine
   refusal, fresh proof.

## Diagram check

- Create sequence: order matches `handleCreateMyAPIKey`. The route chain line omits the router's
  outer `RequireRole(admin, staff, user)`, which is harmless. The store outcomes are incomplete
  (gap 2).
- Key judged per request: matches `APIKeyAuth` step for step.
- Lifecycle state diagram: matches; expiry changes no row.

## Required fixes

1. Interfaces, errors paragraph. Old: "`400 invalid_name`, `400 requester_cannot_own_key`, `400
   cannot_issue_for_administrator`, `400 service_account_cannot_own_key`, `400 user_disabled`, `404
   not_found` (a deleted owner), ..., `409 too_many_keys`, `409 conflict` (the owner's role changed
   during the request), `400 user_disabled` and `400 requester_cannot_own_key` (both also from the
   insert)". New: "`400 invalid_name`, `404 not_found` (an unknown or deleted owner), `400
   service_account_cannot_own_key`, `400 requester_cannot_own_key`, `400
   cannot_issue_for_administrator`, `400 user_disabled`, `400 scopes_required`, `400 invalid_scope`,
   `400 expires_at_required`, `400 invalid_expires_at`, `400 expires_at_too_far`, then from the
   insert, in this order: `401 session_ended` (the creator's security epoch moved), `404 not_found`
   (owner deleted), `400 user_disabled`, `409 service_account`, `400 requester_cannot_own_key`, `409
   conflict` (the role changed), `409 too_many_keys`". Cite `authstore.go#refusal` and
   `authstore.go#Store.createAPIKey` as well as `keyCreateError`.
2. Security note 5. Old: "The comment in the code and the scope text in DESIGN.md disagree with the
   routes, and the routes are followed here." New: "The comment in the code is stale. DESIGN.md,
   section "Credential Scopes", says keys cannot make keys, as the routes do." Keep both citations.
3. Rule 8: add "On the administrator route the scope check runs first: a key without
   `credentials:write` gets `403 insufficient_scope`."
4. Rule 12: "The name is the first body check on both create routes."
5. Rule 32: add the three cases of gap 1.
6. Interfaces table, scopes row: "An administrator's session, or an administrator's key with
   `credentials:read`."
7. Flow 1: add `ErrSessionStale`, `ErrNotFound` and `ErrServiceAccount` to the store's outcomes.
8. Edge case 15: move the callout to its own line below the item. Edge case 16: add
   `> [!question] No test pins this.`

## What I could not check

- No Go test was run. Test bodies were read; that shows what a test asserts, not that it passes at
  the pin.
- The frontend files named under UI exist, and both admin routes carry `requireAdmin` in
  `frontend/src/router.tsx`; what the pages render was not read.
- Open question 2 (no index on `api_keys.user_id`) was checked against the migration files by
  search only, not against a built catalogue.
