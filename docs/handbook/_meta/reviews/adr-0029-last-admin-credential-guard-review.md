---
title: "Review: adr-0029-last-admin-credential-guard"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0029-last-admin-credential-guard

Accuracy review of [[adr-0029-last-admin-credential-guard]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security). Every numbered rule was checked. No database-backed test was run; test bodies were read.

## Verdict

**PASS WITH FIXES.** 30 claims checked: 0 wrong, 3 imprecise, 0 unverifiable. The decision, the three statements, the refusal mapping, the date and the "no ruling recorded" claim are correct. Three sentences contradict other sentences of the same note or the code, and each has a one-line fix. The decision status is Proposed, as required.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Date 2026-09-26, bullet first appears in commit 2da52897 (header) | TRUE | `git log -S'password is always a way in' -- .claude/CLAUDE.md` gives one commit, 2da52897, 2026-09-26, "docs(auth): specify passkeys, and anchor the promise the guard depends on" | none |
| 2 | "the guard itself is older" (header) | TRUE | `DisableUserUnlessLastAdmin` first appears in `backend/queries/users.sql` in e37d62b9, 2026-09-24 | none |
| 3 | No ruling is written in DESIGN.md or CLAUDE.md; the commit message records none (header) | TRUE | `.claude/CLAUDE.md` lines 93 to 113 and DESIGN "User Management (Admin)" and "Passkeys (WebAuthn)" state the rule and the reason, with no decider and no date | none |
| 4 | Setup gate counts every row (Context) | TRUE | `users.sql:536` `CountAllUsers`; `Service.HasUsers` returns `n > 0` of `CountAll` | none |
| 5 | Three statements, each counts and writes in one statement (Context) | TRUE | `users.sql:287`, `:391`, `:428`; each has the `admins` CTE and the count in the `UPDATE ... WHERE` | none |
| 6 | The store runs each in a transaction, with a second key sweep, and an audit entry when keys were deleted (Context) | TRUE | `userstore.go#Store.lifecycleWrite`: `database.InTx`, `sweepKeys`, `api_keys_revoked` when `keys > 0`. It also sweeps connections and writes a connection entry; the note leaves that out | none |
| 7 | CLAUDE.md quotation (Context) | TRUE | `.claude/CLAUDE.md` lines 93 to 94, word for word | none |
| 8 | "Promotion to `admin` is never refused by the statement" (What the guard covers) | IMPRECISE | `users.sql` `SetUserRoleUnlessLastAdmin`: `t.deleted_at IS NULL` applies to a promotion too, and Rule 3 of this note says "A deleted target is refused, including a promotion to `admin`". The count is what a promotion skips (`sqlc.arg(role) = 'admin' OR count > 0`). A service account's promotion fails on the CHECK `users_service_account_inert` | see Required fixes 1 |
| 9 | Admin MFA and passkey removal do not call a guarded statement (not covered) | TRUE | `Service.ResetMFA` calls `store.ClearFactors`; `handleAdminDeletePasskey` calls `users.AdminRemovePasskey` | none |
| 10 | SSO settings change is refused by a separate check (not covered) | TRUE | `sso_guard.go#StrandedAdmins`, `ErrWouldOrphanInstance`; `refuseIfOrphaning` refuses only when every active administrator is stranded | none |
| 11 | `unlock` sets a generated password and prints it; `reset-factors` does not set one; neither calls a guarded statement (not covered) | TRUE | `cmd/server/unlock.go`: `generatePassword`, `users.ClearFactors`, `users.Unlock(ctx, id, hash)`, `fmt.Fprintf(out, ...)`. `resetfactors.go` calls `ClearFactors` only. The `Unlock` statement also sets `disabled = false` and `must_change_password = true`; the note does not say so | none |
| 12 | No production path clears a password hash (not covered) | TRUE | Every `SET password_hash` in `backend/queries/` takes a parameter that the callers fill from `bcrypt.GenerateFromPassword`. `UpdateUser` (`users.sql:64`) writes the whole row; `Service.Update` is marked Deprecated with "No production caller remains" | none |
| 13 | The count is over `role = 'admin'`, `deleted_at IS NULL`, `disabled = FALSE` and checks no credential (Rule 1) | TRUE | The `admins` CTE in all three statements | none |
| 14 | "Three paths make an administrator who has no password" (The count is administrators) | IMPRECISE | Paths 1 and 2 are real (`handleCreateUser` passes `Password` through; `newUser` hashes only when it is not empty; `upsertSAMLOnce` creates `RoleUser` with no password and `SetRole` checks none). Item 3 is not a path: it describes what an empty hash does. A third real path is not listed: `UpsertOIDCUser` also creates an account with no password | see Required fixes 2 |
| 15 | `Service.compare` is `bcrypt.CompareHashAndPassword` (item 3) | TRUE | `NewService` sets `compare: bcrypt.CompareHashAndPassword` | none |
| 16 | The SSO guard test demotes the password administrator with `SetRole` and the guard allows it | TRUE | `TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance`: `require.NoError(SetRole(oh.adminID, RoleStaff, nil))` | none |
| 17 | Another administrator's password reset recovers a password-less administrator | TRUE | `handleAdminResetPassword` and `Service.AdminResetPassword` do not check for an existing hash. The `409 no_password` in DESIGN is the re-authentication route (`handler_reauth.go:107`), not this one | none |
| 18 | Rule 2: disable and delete refused when no other active administrator; demotion only when the new role is not `admin`; the count excludes the target by id | TRUE | `admins.admin_id <> sqlc.arg(id)` in all three; `sqlc.arg(role) = 'admin' OR ...` in the role statement | none |
| 19 | Rule 3: target must be live in all three | TRUE | `t.deleted_at IS NULL` in each `upd`; `TestGuardedWrites_RefuseADeletedTarget` has the four subtests. Its promotion fixture is already an administrator, as the test itself notes | none |
| 20 | Rule 4: `FOR UPDATE` over every active administrator, `ORDER BY id` | TRUE | The `admins` CTE; `TestLastAdminGuard_SerialisesTwoRemovals` runs the three statements through the real store | none |
| 21 | Rule 5: sessions, connections and pending approvals end in the statement; disable and delete remove all keys; a role change removes keys outside `keep_scopes` | TRUE | CTEs `ended`, `connections`, `pending`, `revoked` | none |
| 22 | Rule 6: `ErrNotFound`, `ErrServiceAccount`, `ErrLastAdmin` | TRUE | `Service.refusalFor`. The cited test asserts `ErrNotFound` and `ErrLastAdmin`; it does not assert `ErrServiceAccount` | Say that the test does not cover the service-account answer |
| 23 | Rule 7: `400 bad_request`, message "invalid input: this is the only administrator, ..." | TRUE | `ErrLastAdmin` wraps `user.ErrValidation` ("invalid input"); `respond.go` line 411 maps it to `400 bad_request` with `err.Error()`. The cited test asserts the status only | none |
| 24 | Rule 8: the PATCH pre-check | TRUE | `handleUpdateUser`: `target.Role == RoleAdmin && !target.Disabled && (disabling or demoting)`, then `len(admins) <= 1` | none |
| 25 | Rule 9: a refused removal changes nothing; `held` makes a no-op delete keys | TRUE | The CTEs join `upd` (or `target` = `upd` UNION `held`); `TestSetRole_LastAdminRefusalRevokesNothing` uses `newFakeUserStore` | none |
| 26 | Rule 10: "The statement writes nothing, and the service returns nil" | IMPRECISE | `Service.SetRole` returns nil for the same role: true. "Writes nothing" is false when the account holds a key outside the role's ceiling: `revoked` deletes it through `held`, which Rule 9 of this note and the SQL comment both say. When `held` matches, the statement also returns a row (`role_changed` false), so `applied` is true | see Required fixes 3 |
| 27 | Rule 11: CHECK `users_service_account_inert` refuses `admin` for a service account | TRUE | `000041_oauth_client_service_users.up.sql:10`: `role <> 'admin'` among the conditions | none |
| 28 | Question: with no active administrator the SQL refuses a removal of any live target; the fake refuses only an administrator | TRUE | The count is 0 for any id; `fakeUserStore.DisableUnlessLastAdmin` tests `f.byID[id].Role == user.RoleAdmin` first | none |
| 29 | `handlePasskeyLoginStart` refuses a request with no password-authenticated session | TRUE | `401 unauthorized`, "sign in with your password first" | none |
| 30 | The store interface comment warns against `Update`, `SoftDelete`, `Disable` | TRUE | `backend/internal/domain/user/store.go` lines 143 to 148 | none |

## Alternatives, reversal, date and decider

- Date and commit: correct (claims 1 and 2).
- "Decided by: not recorded": correct. Nothing in DESIGN.md or CLAUDE.md names a decider.
- The note has no "Alternatives rejected" heading; the three options are in the first question callout. Acceptable for a Proposed ADR.

## Gaps a rebuilder would have to guess

- `Store.lifecycleWrite` also sweeps connections (`DeleteUserConnections`) and writes a `connections_revoked` entry. The note names only the key sweep.
- `handleDeleteUser` refuses a service account with `409 service_account` before `SoftDelete`. The figure caption says DELETE calls `SoftDelete` without the list check; it does not mention this earlier refusal.
- The `Unlock` statement also re-enables the account and sets `must_change_password`.
- `UpsertOIDCUser` as a source of password-less accounts (claim 14).

## Diagram check

The sequence diagram matches `handleUpdateUser`, `Service.Disable`, `Service.SetRole` and `refusalFor`. It leaves out the fresh-proof check and the `own_account` refusal that sit between the list check and the writes. Not wrong.

## DESIGN.md disagreement

Confirmed, and already written as the note's first question callout: DESIGN "Passkeys (WebAuthn)" and CLAUDE.md say the guard is correct "only while a password is always a way in", and the code lets an active administrator exist with no password (`POST /admin/users` with no password, a promoted SAML or OIDC account). The guard counts that administrator.

## Required fixes

1. What the guard covers. Old: `- Nothing else. Promotion to `admin` is never refused by the statement.` New: `- Nothing else. The count is skipped for a promotion to `admin`. A promotion is still refused for a deleted target (Rule 3), and the database refuses it for a service account (Rule 11).`
2. The count is administrators. Old: `Three paths make an administrator who has no password:` with item 3 `An account whose password was never set. An empty hash cannot match ...`. New: `Two kinds of account make an administrator who has no password:` keep items 1 and 2, add OIDC to item 2 (`Service.UpsertOIDCUser`), and move the text of item 3 to a sentence after the list: `Such an account cannot sign in with a password: an empty hash cannot match ...`. Change "in three ways" in the first question callout to match.
3. Rule 10. Old: `The statement writes nothing, and the service returns nil.` New: `The statement changes no role and ends no session or connection. It still deletes a key outside the role's ceiling (Rule 9). The service returns nil.`
4. Rule 6: add `The test does not cover the service-account answer.`

## Open questions in the note

All four are real. The second, third and fourth were checked against the test files: no test asserts a password-less administrator's creation, the zero-administrator case, or a promotion's passage through the guard.

## What could not be checked

- `TestLastAdminGuard_SerialisesTwoRemovals` and the other database tests were read, not run (another agent holds the shared database).
- The "twenty-eight rounds in thirty" measurement is a code comment; it was not repeated.
