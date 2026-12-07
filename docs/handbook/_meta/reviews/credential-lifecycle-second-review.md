---
title: "Review: credential-lifecycle (second reviewer)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: credential-lifecycle (second reviewer)

Accuracy review of [[credential-lifecycle]] at the pinned commit. Reviewer: Fable. Zero-tolerance
note (security, data model): every numbered rule and every edge case was traced to the SQL and the
Go code. The note was not edited.

This record was written at the same time as [[credential-lifecycle-review]] by a second reviewer
given the same note. That record replaced this one on disk under the same name, so this one is kept
under its own name. **The two disagree on the verdict.** That record says PASS WITH FIXES and
accepts "the ceiling" as matching the code. This record read `auth.All()` and the test that pins
it, and counts the Concepts definition of the administrator ceiling as wrong (X1 below). That
record's two imprecise items (rule 1's wording of the administrator guard, and rule 7's "a
connection sweep" when the role does not change) are sound and are repeated under gaps G7 and G8.

## Summary verdict

**FAIL.** 34 claims checked: 30 true, 1 wrong, 3 imprecise, 0 unverifiable. A zero-tolerance note
passes with 0 wrong.

All 19 rules and all 6 edge cases hold as statements of what the statements do. The two the writer
marked as riskiest are right. Rule 3: a role change to the role already held ends no session and no
connection and still deletes the keys outside the ceiling (the `held` CTE, the second sweep, and
the subtest "the same role again deletes only what the role never allowed"). Rule 14: the seven
answers of a refused key insert match `keyCreateError`, `refusal` and `handleError`.

The wrong claim is the definition the rules depend on. Concepts says the key ceiling for
administrators is "every scope". It is every scope the catalogue offers (`auth.All()`), which
leaves out `users:write` and `settings:write`. Both are still accepted by `ParseScope`, a stored
key may hold either, and such a key is outside every ceiling, so it is deleted on any role change,
a promotion to administrator included. A rebuilder who gave administrators every valid scope would
keep keys this code deletes. Rule 4 inherits the problem ("a promotion deletes no key whose scopes
are all known"). This is the stricter of two readings of "every scope"; I count it WRONG because
the ceiling decides which rows a `DELETE` takes, and a test pins the difference. Exact replacement
text is below.

Method: code and SQL read at the worktree HEAD. DB-free test run, passing:
`TestSettingsWrite_IsAcceptedButNotOffered`. No database-backed test was run and no scratch database
was built (the shared Postgres is in use by another agent); test bodies were read. The note makes
no claim about CI and none about MFA work that is not merged.

Paths below are under `backend/internal/` unless shown in full.

## Rules (19)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `backend/queries/users.sql:287` is `-- name: DisableUserUnlessLastAdmin`. CTEs: `admins` (`FOR UPDATE`), `upd` (`disabled = TRUE, session_epoch = t.session_epoch + 1`, needs another active administrator), `revoked` (api_keys), `ended` (sessions), `connections` (oauth_grants), `pending` (oauth_authorization_requests) | See G7 |
| 2 | TRUE | line 391; `SET deleted_at = now()`, `AND NOT t.service_account` | none |
| 3 | TRUE | line 428. `upd` carries `t.role IS DISTINCT FROM sqlc.arg(role)`; `held` selects the account when it already has the role; `target` is their union; `revoked` deletes `USING target` where `cardinality(keep_scopes) = 0 OR NOT (k.scopes <@ keep_scopes)`; `ended`, `connections` and `pending` delete `USING upd` only. `database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin` runs `RevokeAPIKeysOutsideScopes` in every case and skips the connection sweep when `role_changed` is false. Test subtest read | none |
| 4 | IMPRECISE | The first two clauses are right (test subtests "admin to staff" and "staff to requester", which deletes a key with no scopes). "a promotion deletes no key whose scopes are all known" is true only if "known" means "in `auth.All()`". `users:write` and `settings:write` pass `ParseScope` and are in no ceiling, so a key holding either goes on a promotion to administrator too. A promotion from requester to staff also deletes a key holding a valid scope outside the staff list | "... a promotion to administrator deletes no key whose scopes are all in `auth.All()`; a key holding a scope outside every ceiling goes on any change, a promotion included: a string that is not a scope at all (a legacy `*`), or `users:write` or `settings:write`, which are still accepted on a stored key but are offered to no role." |
| 5 | TRUE | `domain/user/service.go#NewService` panics "user.NewService: a key ceiling is required"; `#Service.SetRole` builds `keep := append([]string{}, s.ceiling(role)...)`; the store turns a nil list into `[]string{}` with the NULL-array reason in its comment | none |
| 6 | TRUE | `admins` CTE: `ORDER BY u.id FOR UPDATE`, in all three statements; a refusal returns no row from `upd`, and every delete hangs off `upd` (or `target`, which is empty when the last-administrator guard refuses a real change). Both tests read | none |
| 7 | TRUE | `userstore.go#Store.lifecycleWrite`: `first`, `sweepKeys`, `sweepConnections`, in one `database.InTx`. `backend/queries/auth.sql:65` is `DeleteAllAPIKeysForUser`; `users.sql:503` is `RevokeAPIKeysOutsideScopes` | See G8 |
| 8 | TRUE | `lifecycleWrite`: `if keys > 0` writes `EntityType: "user"`, `Action: "api_keys_revoked"`, `After: {"keys_revoked", "key_revocation_reason"}`, `ActorID: actorID`; `if conns > 0` writes `connection.UserRevokedEntry`; either error returns from the transaction function | Gap G1: name the connection entry |
| 9 | TRUE | `dbretry.Do` around the transaction; `errors.Is(err, sql.ErrNoRows)` returns `false, 0, nil` | none |
| 10 | TRUE | `service.go#Service.Enable` calls `store.Enable`, which is `q.EnableUser`; both tests read | none |
| 11 | TRUE | `#Store.AdminSetPassword` (`ConnReasonPasswordReset`, `sweepKeys` only when `revokeKeys`), `#Store.ClearFactors` (reason passed in: `mfa_reset` or `unlocked`), `#Store.Unlock` (`ConnReasonUnlocked`), `#Store.SetPasswordHash` (`ConnReasonOwnerPassword`, sweep replaced by a no-op when the box is not ticked), `#Store.RemovePasskey` (`ConnReasonPasskeyRemoved`, only when `endConnections`). The constants' values are as the note gives them | Small gap: the owner's own password change runs in `lifecycleWrite` whether or not the box is ticked; only the connection sweep depends on it |
| 12 | TRUE | `server/handler_me_sessions.go#Server.handleRevokeMySessions`: `decodeOptionalJSON`; `endSessionsAndConnections` or `sessions.EndForUser`; `500 apps_not_disconnected`; audit action `sessions_revoked_by_owner`; the comment "It asks for no fresh proof" | The audit write is best effort (`s.writeAudit`), unlike the entries of rule 8; worth a clause. No test is cited; `handler_me_sessions_test.go` exists |
| 13 | TRUE | `auth.sql:1`, `CreateAPIKey`: `owner` CTE `NOT u.disabled AND u.deleted_at IS NULL AND NOT u.service_account AND u.role <> 'user' AND u.role = sqlc.arg(role) FOR SHARE`; `creator` CTE on `session_epoch`, `FOR SHARE`; `count(*) ... < 25`. `CountAPIKeysByUser` comment: "expired ones included" | none |
| 14 | TRUE | `server/handler_admin_credentials.go#keyCreateError`: `409 too_many_keys` with the sentence as quoted (25 from `auth.MaxKeysPerAccount`); `400 requester_cannot_own_key`; `400 user_disabled`; `409 conflict`. `handleError`: `user.ErrNotFound` is 404, `user.ErrServiceAccount` is `409 service_account`, `user.ErrSessionStale` is `401 session_ended`. `authstore.go#refusal` maps the re-read owner to those errors | Gap G2 |
| 15 | TRUE | the SQL comments on `CreateAPIKey` and `DisableUserUnlessLastAdmin` describe both orders; both tests exist | none |
| 16 | TRUE | `middleware/auth.go#APIKeyAuth`: `key.Expired(time.Now())`, `!u.IsActive()`, `len(auth.ScopesForRole(string(u.Role))) == 0`, each followed by `next.ServeHTTP` with no actor | none |
| 17 | TRUE | `#BearerAuth`: lookup error; `claims.SecretVersion != "" && claims.SecretVersion != auth.SecretVersion(c)`; `!u.IsActive() || !u.ServiceAccount`; the actor's role is `u.Role` | none |
| 18 | TRUE | `database/authstore/webhook_owner_disabled_test.go#TestWebhook_PausedWhenOwnerDisabled`: paused after `Disable`, still paused after `Enable` (body read) | none |
| 19 | TRUE | `000072_api_keys_owner_cleanup.up.sql`: line 19 opens the one statement; `u.deleted_at IS NOT NULL OR u.disabled OR u.role = 'user'`; one `api_keys_revoked` row per `user_id` with `keys_revoked` and `key_revocation_reason` `upgrade`, no actor column set; the header says staff keys with a retired scope are not touched | none |

## Edge cases (6)

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | subtest "admin to staff": the four keys as listed, two survive, one entry `keys_revoked: 2`, `role_change` |
| 2 | TRUE | subtest "the same role again ...": the `users:read` key goes. That no session or connection ends follows from the SQL (`USING upd`); the subtest does not assert it |
| 3 | TRUE | subtest "staff to administrator: nothing goes, nothing is recorded" |
| 4 | TRUE | `TestLifecycle_LastAdminRefusalDeletesNothing` and `TestSetRole_LastAdminRefusalRevokesNothing` |
| 5 | TRUE | test exists; rule 16's third condition |
| 6 | TRUE | test exists; rule 8 |

## Other claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| X1 | Concepts: "Administrators: every scope." | **WRONG** | `domain/auth/scope.go#ScopesForRole` returns `All()` for `admin`. `All()` adds a write scope only when `offeredWritable(r)`, which excludes `users` and `settings` (and `audit` and `requester_search` have no write scope at all). So the ceiling is 13 read scopes and 9 write scopes. `ParseScope` still accepts `users:write` and `settings:write`. `domain/auth/keyceiling_test.go#TestSettingsWrite_IsAcceptedButNotOffered` requires `NotContains(auth.KeyCeiling(user.RoleAdmin), "settings:write")` (ran, passes); `scope_test.go` requires the same of `users:write` for every role | Old: "Administrators: every scope." New: "Administrators: every scope the catalogue offers (`auth.All()`): `:read` for each of the 13 resources and `:write` for 9 of them. `users:write` and `settings:write` are still accepted on a stored key but are in no role's ceiling, so a key holding either is deleted by any role change, as a retired scope is." |
| X2 | Concepts: staff ceiling is `tickets:read`, `tickets:write`, `groups:read`, `requester_search:read`; requesters and other roles none | TRUE | `ScopesForRole`, the `staff` case and the fall-through `nil` | none |
| X3 | Introduction: sessions, connections and unspent approvals go in the same statement; an audit entry in that transaction | TRUE | rules 1 to 3, 8 | For a role change this holds only when the role really changes; the introduction could say so |
| X4 | Flow diagram | TRUE | matches `#Store.DisableUnlessLastAdmin` and `lifecycleWrite`; the three refusals are `#Service.refusalFor`'s | none |
| X5 | Events and audit: `key_revocation_reason` may be `role_change`, `disabled`, `deleted`, `password_reset` or `upgrade` | IMPRECISE | The list is what the code writes. But DESIGN.md's section for this note ("A credential's life follows its owner's") gives four values and omits `password_reset`, which DESIGN.md's "Credential Scopes" section records. The note states the code and does not flag the difference, which the conventions ask for | Add a question callout: the C-03 section of DESIGN.md lists four reasons; the code and the "Credential Scopes" section have a fifth, `password_reset` |
| X6 | Interfaces, MCP tools: "no MCP tool changes an account's role or state" | TRUE | the eleven tools in `domain/capability/tools.go` are ticket and catalogue tools | none |
| X7 | Callout under Security notes: [[adr-0009-credentials-follow-owner]] says "a key with no scopes stays" on a change to the requester role | TRUE | the ADR's first bullet says so; its later bullet and the SQL say every key goes | The same ADR bullet also says keys go "only when the role really changes", which rule 3 of this note contradicts. Worth adding to the callout |
| X8 | Callout under rule 15: two creates at once can pass 25; DESIGN.md accepts it | TRUE | SQL comment and DESIGN.md | none |
| X9 | Security notes: "a re-enabled account cannot revive a key a compromised account made" | IMPRECISE | True of keys the lifecycle statements deleted. As a general sentence it overreaches: a key made after the account is enabled again is unaffected, and the sentence has no citation | "... a re-enabled account does not get back a key it held when it was disabled." with the spec citation |

## Gap list (what a rebuilder would have to guess)

- **G1.** The connection entry is never named. It is action `connections_revoked` on entity type
  `user`, with `connections_revoked` (the count) and `connection_reason` in `after`
  (`domain/connection/entries.go#UserRevokedEntry`). C6 asks for audit actions to be listed.
- **G2.** Rule 14: `409 conflict` is also the answer when the re-read finds no reason left (the
  account changed and changed back; `refusal`'s last line). `404` is also the answer when the owner
  row is absent, and `401 session_ended` when the creator row is absent. The messages for
  `requester_cannot_own_key`, `user_disabled` and `conflict` are not given.
- **G3.** Rule 14 does not say the order in which `refusal` judges: creator's session first, then
  deleted, disabled, service account, requester, changed role, then the count.
- **G4.** The tokens of a deleted `oauth_grants` row are not mentioned (they go by the foreign key;
  the tests count `tokens`). A pointer to the data note would do.
- **G5.** The second key sweep is skipped (`nil`) for the recovery statements of rule 11 except an
  administrator's password set with "also revoke API keys". Rule 7 reads as if every caller sweeps keys.
- **G6.** `ClearMFA` also runs in `lifecycleWrite` (`mfa_reset`); it is deprecated and has no caller.
- **G7.** Rule 1 says "unless the account is the last active administrator". The statement needs at
  least one active administrator other than the target, whatever the target's role; the two differ
  only on an instance with no active administrator. (From the other record; confirmed in the SQL.)
- **G8.** Rule 7's "and a connection sweep": the sweep is skipped when the role statement reports
  `role_changed` false. Rule 3 says so; rule 7 should too. (From the other record; confirmed.)

## Diagram check

Matches the code. Nothing to fix.

## Disagreements between DESIGN.md and the code, confirmed

1. DESIGN.md "A credential's life follows its owner's" lists `key_revocation_reason` as one of
   `role_change`, `disabled`, `deleted`, `upgrade`. The code also writes `password_reset`
   (`#Store.AdminSetPassword`), as DESIGN.md's "Credential Scopes" section says.
2. Not a disagreement, an ambiguity: DESIGN.md says a promotion "deletes nothing of a key whose
   scopes are all in the vocabulary". In the code the vocabulary that counts is `auth.All()`, not
   what `ParseScope` accepts; `users:write` and `settings:write` fall between the two.

## Required fixes

1. X1 (WRONG): replace the Concepts sentence with the text in the table.
2. Rule 4: reword the promotion clause as in the table.
3. X5: add the question callout.
4. X9: narrow the sentence and cite it.

Recommended: gaps G1, G2, G7 and G8.

## What I could not check

- Database-backed tests were read, not run, and no scratch database was built. The SQL was read
  from `backend/queries/` and the migration file, not probed.
- The concurrency claims (rules 6, 7 and 15) rest on the SQL comments and the named tests' bodies.
