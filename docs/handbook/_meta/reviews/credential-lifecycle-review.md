---
title: Credential lifecycle review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Credential lifecycle review

Accuracy review of [[credential-lifecycle]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authorization and data model): all 19 rules, the six edge cases and the diagram were traced to the SQL and the Go. No scratch database was built: every claim here is about statements and code, which were read; no test that needs the database was run. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 28 claims checked: 26 true, 0 wrong, 2 imprecise, 0 unverifiable. The three lifecycle statements, the ceiling, the insert's conditions, the refusal codes and the request-time checks match the code. The two imprecise items are small: rule 7 says the connection sweep always runs, and rule 1 words the administrator guard more narrowly than the statement does.

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 1: one statement sets `disabled`, adds one to `session_epoch`, deletes keys, sessions, grants and pending requests | TRUE | `backend/queries/users.sql`, `DisableUserUnlessLastAdmin` (line 287): CTEs `upd`, `revoked`, `ended`, `connections`, `pending` |
| 2 | Rule 1: "unless the account is the last active administrator" | IMPRECISE (minor) | The condition is `(SELECT count(*) FROM admins WHERE admins.admin_id <> id) > 0`: at least one other active administrator must exist, whatever the target's role. The two readings differ only on an instance with no active administrator |
| 3 | Rule 2: soft delete is the same and never applies to a service account | TRUE | `SoftDeleteUserUnlessLastAdmin` (line 391): `AND NOT t.service_account`. Disable has no such condition |
| 4 | Rule 3: a real change sets the role, bumps the epoch, ends sessions, connections and approvals | TRUE | `SetUserRoleUnlessLastAdmin` (line 428): those three CTEs use `upd`, which requires `role IS DISTINCT FROM` the new role |
| 5 | Rule 3: keys outside the ceiling go whether or not the role changed; every key when the ceiling is empty | TRUE | `target` is `upd UNION ALL held`; `revoked` deletes where `cardinality(keep_scopes) = 0 OR NOT (k.scopes <@ keep_scopes)` |
| 6 | Rule 3: the guard lets a promotion to administrator through | TRUE (the note does not state it) | `sqlc.arg(role) = 'admin' OR (other administrators) > 0` |
| 7 | Rule 4: the four consequences | TRUE | the same condition; the "staff to requester" subtest deletes a key with no scopes (`keys_revoked: 3`) |
| 8 | Concepts: staff ceiling is `tickets:read`, `tickets:write`, `groups:read`, `requester_search:read`; requesters none | TRUE | `domain/auth/scope.go#ScopesForRole` |
| 9 | Rule 5: nil ceiling panics; the store turns a nil list into an empty one | TRUE | `user/service.go#NewService` (`panic("user.NewService: a key ceiling is required")`); `userstore.go#Store.SetRoleUnlessLastAdmin` |
| 10 | Rule 6: every active administrator row locked `FOR UPDATE`, ordered by id | TRUE | the `admins` CTE in all three statements |
| 11 | Rule 7: one transaction; a second key delete | TRUE | `userstore.go#Store.lifecycleWrite`; `DeleteAllAPIKeysForUser` (`auth.sql` line 65); `RevokeAPIKeysOutsideScopes` (`users.sql` line 503) |
| 12 | Rule 7: "and a connection sweep" after each statement | IMPRECISE | For a role "change" to the role the account already holds, the store skips the connection sweep: `SetRoleUnlessLastAdmin` reads `row.RoleChanged` and its comment says "then nothing of the connections is swept either". The statement's own comment says the same |
| 13 | Rule 8: the `api_keys_revoked` entry and its fields; the connection entry; a failed write rolls back | TRUE | `lifecycleWrite`: `EntityType: "user"`, `After: {"keys_revoked", "key_revocation_reason"}`, `connection.UserRevokedEntry`; both inside `database.InTx` |
| 14 | Rule 8: reasons `role_change`, `disabled`, `deleted` | TRUE | `user/connection_reasons.go` |
| 15 | Rule 9: retried on deadlock or serialization failure; no row is "not applied" | TRUE | `dbretry.go` (`40P01`, `40001`); `errors.Is(err, sql.ErrNoRows)` returns `false, 0, nil` |
| 16 | Rule 10: enable is a plain update | TRUE | `Service.Enable` calls `store.Enable` only |
| 17 | Rule 11: the five other callers and their reasons | TRUE | `lifecycleWrite` callers: `AdminSetPassword` (`password_reset`), `ClearFactors` (reason passed in: `mfa_reset` or `unlocked`), `Unlock` (`unlocked`), `SetPasswordHash` (`owner_password`), `RemovePasskey` (`passkey_removed_by_admin`) |
| 18 | Rule 12: `POST /me/sessions/revoke` | TRUE | `handler_me_sessions.go#Server.handleRevokeMySessions`: `500 apps_not_disconnected`, `sessions_revoked_by_owner`; the route has no `RequireRecentAuth` |
| 19 | Rule 13: the insert's conditions and the 25-key cap | TRUE | `backend/queries/auth.sql`, `CreateAPIKey` (line 1): `NOT disabled`, `deleted_at IS NULL`, `NOT service_account`, `role <> 'user'`, `role = $role`, `FOR SHARE`; the `creator` CTE; `count(*) < 25` |
| 20 | Rule 14: the seven answers | TRUE | `handler_admin_credentials.go#keyCreateError`; `authstore.go#refusal`; `respond.go#handleError` for `not_found`, `service_account`, `session_ended` |
| 21 | Rule 16: `APIKeyAuth` attaches no actor for an expired key, an inactive owner or an empty ceiling | TRUE | `middleware/auth.go#APIKeyAuth` |
| 22 | Rule 17: `BearerAuth` checks | TRUE | `#BearerAuth`: lookup error; `claims.SecretVersion != "" && != auth.SecretVersion(c)`; `!u.IsActive() || !u.ServiceAccount`; `Role: u.Role` |
| 23 | Rule 19: migration 000072 | TRUE | the file: one statement, `u.deleted_at IS NOT NULL OR u.disabled OR u.role = 'user'`, one `api_keys_revoked` row per account with reason `upgrade`, no `actor_id` |
| 24 | Edge case 1: the four keys, two stay, `keys_revoked: 2` | TRUE | the "admin to staff" subtest |
| 25 | Edge case 2: staff to staff removes the `users:read` key | TRUE | the "same role again" subtest |
| 26 | Callout: ADR-0009's first bullet says a key with no scopes stays on a change to requester | TRUE | the statement deletes every key when the ceiling is empty; the SQL comment's "stays" is about a non-empty ceiling |
| 27 | Events: the reason list includes `password_reset` and `upgrade` | TRUE | `AdminSetPassword` passes `ConnReasonPasswordReset` to `lifecycleWrite`; the migration |
| 28 | Diagram | TRUE | the order in `lifecycleWrite`: first statement, key sweep, connection sweep, audit entries, commit, with `dbretry.Do` around the transaction |

## Gaps a rebuilder would have to guess

1. A promotion to administrator is never refused by the guard (claim 6).
2. Disable applies to a service account; soft delete does not (claim 3). The note states the second and not the first.
3. `APIKeyAuth` records `last_used_at` only when the stored value is older than a granularity constant (`apiKeyUsedGranularity`); not this note's subject, but rule 16 is where a reader would look.

## Disagreement between DESIGN.md and the code

None found in the cited section. The one disagreement the note flags is between ADR-0009 and the code, and it is real.

## Required fixes

- **F1 (rule 7).** Old: "and after it a second `DELETE` of the same keys (...) and a connection sweep." New: "and after it a second `DELETE` of the same keys (...) and a connection sweep; the connection sweep is skipped when the role statement reports no change (`role_changed` false), because then no connection was meant to end."
- **F2 (rule 1).** Old: "unless the account is the last active administrator." New: "unless no other active administrator exists (the statement counts active administrators other than this account and needs at least one, whatever this account's role)."

## What I could not check

No database-backed test was run (another agent holds the shared database). `TestWebhook_PausedWhenOwnerDisabled` (rule 18) and the concurrency tests for rule 15 were not opened; the checker confirms they exist.
