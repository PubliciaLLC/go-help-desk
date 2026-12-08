---
title: Transactions and atomic recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Transactions and atomic recheck review

Second-pass accuracy review of [[transactions-and-atomic]] at the pinned commit, after the note failed the first review ([[transactions-and-atomic-review]]). Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS.** 31 claims checked: 31 true, 0 wrong, 0 imprecise, 0 unverifiable. The six first-round findings are fixed, and the long new text that replaced them (the ten retried call sites, the six unretried transactions, the lifecycle table, the twelve detached audit writes, the console `unlock` analysis) was counted and traced line by line. It is all true.

## First-round findings, re-verified

Paths are under `backend/` .

| First-round # | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| 12 | WRONG: "Three audit writes are deliberately not in their change's transaction" | Rule 12: twelve, by writer and caller | FIXED, TRUE | Counted by grep of non-test code. `user.Service.writeAuditEntry`: seven calling functions (`releaseAudit`, `upsertSAMLOnce`, `ResetMFA`, `AdminRemovePasskey`, `RemoveOwnPasskey`, `RecordPasskeyCloneSuspected`, `AdminResetPassword`). `Server.writeAudit`: four (`auditAPIKey`, `auditMaskChange`, `handleTestEmailTemplate`, `handleRevokeMySessions`). `passwordreset.Service.writeAudit`: one (`Reset`). 7 + 4 + 1 = 12 |
| 9 | IMPRECISE: "every runner that opens its own transaction" is retried | Rule 10: exactly ten call sites of `dbretry.Do`, and six transactions that are not retried | FIXED, TRUE | See new claims 1 and 2 |
| 10 | IMPRECISE: "one transaction of four steps" | Rule 11: up to four steps, with a table of which caller runs which sweep | FIXED, TRUE | See new claims 4 to 12 |
| 11 | IMPRECISE: reset-link redemption "follows the same pattern" | Rule 11, last paragraph: a refused link still commits the spend and answers `ErrTokenInvalid`; connections are swept, API keys are not | FIXED, TRUE | `internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem`: `ErrNoRows` returns nil from the callback ("commit the spend"); `DeleteUserConnections` only |
| 24 | IMPRECISE: "third step is refused" | Edge case 6: "a later step ... (the test changes the status, then refuses the assignment)" | FIXED, TRUE | As the first review read the test |
| 27 | IMPRECISE: "credential ... changes write their entries in the same transaction" | Security notes: OAuth-client and webhook writes do; API-key issue and revoke do not | FIXED, TRUE | `authstore.Store.inTx` wraps the audited client and webhook writes; `Server.auditAPIKey` calls `writeAudit` after the change |

First-round fixes 6 and 7 (the DESIGN citation on rule 13; `ORDER BY id` and `FOR NO KEY UPDATE` in rules 18 and 19) are also in the note and true: `queries/users.sql` comment and three `FOR UPDATE` clauses; `queries/oauth_connections.sql` lines 133 and 165 are both `FOR NO KEY UPDATE OF g;`.

## New claims sampled (text that changed or was not checked before)

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Exactly ten non-test callers of `dbretry.Do` (Rule 10) | TRUE | grep: `txrunner`, `connectionstore/runner.go`, `userstore.go` (`lifecycleWrite`), `passwordresetstore`, `outboxstore`, `customfieldstore`, `emailtemplatestore`, `siteiconstore`, `adminstore`, `authstore`. Ten |
| 2 | Six transactions are not retried (Rule 10) | TRUE | Every `BeginTx` and `database.InTx` call outside `dbretry.Do`: `setupstore.Store.Run`, `webauthnstore.Store.CreateFromSession`, `userstore.Store.SetSessionMFA`, `userstore.Store.CreateReleasingDeleted`, `replyindex` (`p.DB.BeginTx`), `cmd/server/unlock.go`. Six. (The read-only snapshot of rule 14 is a seventh transaction with no retry; rule 14 covers it) |
| 3 | `lifecycleWrite` passes `Store.retryPause`; every other caller passes nil (Rule 10) | TRUE | `userstore.go` line 605; the other nine pass `nil` |
| 4 | Step 1: no row is `ErrNoRows`, the transaction writes nothing, the caller gets "not applied" with no error (Rule 11) | TRUE | `lifecycleWrite`: `errors.Is(err, sql.ErrNoRows)` returns `false, 0, nil` |
| 5 | Step 4: `api_keys_revoked` when keys were deleted, `connections_revoked` when connections were; both inside the transaction (Rule 11) | TRUE | `lifecycleWrite`: `if keys > 0` and `if conns > 0`, each `auditstore.New(q).Create` on the transaction's Queries |
| 6 | Disable and soft delete: every API key swept; connections always (table) | TRUE | `DisableUnlessLastAdmin`, `SoftDeleteUnlessLastAdmin`: `DeleteAllAPIKeysForUser` and `s.sweepConnections` |
| 7 | Role change: `RevokeAPIKeysOutsideScopes`; connection sweep only when the role changed (table) | TRUE | `SetRoleUnlessLastAdmin`: the third function returns early on `!changed` |
| 8 | Administrator password reset: key sweep only when asked; connections always (table) | TRUE | `AdminSetPassword`: `sweepKeys` set only `if revokeKeys` |
| 9 | Owner's password change: no key sweep; connection sweep only when asked (table) | TRUE | `SetPasswordHash`: no-op sweep unless `disconnectApps` |
| 10 | `ClearFactors` (MFA reset, `reset-factors`, `unlock`) and `Unlock`: no key sweep; connections always (table) | TRUE | `ClearFactors` callers: `user.Service.ResetMFA`, `resetfactors.go`, `unlock.go`; `Unlock` passes `nil, s.sweepConnections` |
| 11 | Administrator's passkey removal is a lifecycle write; the owner's own (end connections false) is one plain statement (Rule 11) | TRUE | `userstore.Store.RemovePasskey`: the `!endConnections` branch runs `RemoveUserPasskey` alone |
| 12 | "The production callers are" the eight rows | TRUE | `lifecycleWrite` has nine callers; the ninth, `Store.ClearMFA`, has no non-test caller |
| 13 | `writeAuditEntry` does not detach; each caller does (Rule 12) | TRUE | `context.WithoutCancel` is in `releaseAudit`, `upsertSAMLOnce` (at the call), `ResetMFA`, `AdminRemovePasskey`, `RemoveOwnPasskey`, `RecordPasskeyCloneSuspected` (at the call), `AdminResetPassword` |
| 14 | `releaseAudit` is called by `CreateByAdmin` and by `upsertSAMLOnce` (Rule 12) | TRUE | `user/service.go` lines 245 and 1317 |
| 15 | Every audit entry the user service writes goes through this helper (Rule 12) | TRUE | `s.audit.Create` appears once in the package, inside `writeAuditEntry` |
| 16 | `Server.writeAudit` and the password-reset writer detach inside the helper, or in the caller (Rule 12) | TRUE | `handler_admin_credentials.go#Server.writeAudit` detaches itself; `passwordreset.Service.Reset` detaches before it calls `writeAudit` |
| 17 | `unlock` begins its own transaction, builds stores with `userstore.New` (no database handle) and writes `account_unlock` in the same transaction (Rule 13) | TRUE | `cmd/server/unlock.go`: `sqlDB.BeginTx`, `dbgen.New(sqlDB).WithTx(tx)`, `userstore.New(q)`, `auditstore.New(q).Create` with action `account_unlock` |
| 18 | In `unlock`, a retry after a deadlock runs inside the aborted transaction (Rule 13) | TRUE | `database.InTx` with a nil handle calls `fn(q)` directly; `dbretry.Do` would call it again on the same `q` |
| 19 | `reset-factors` builds its store with `NewWithDB` (Rule 13) | TRUE | `cmd/server/resetfactors.go` line 72 |
| 20 | `InSnapshot` is read-only `REPEATABLE READ`, never commits; the KPI reports use it (Rule 14) | TRUE | `internal/database/tx.go#InSnapshot`; the one caller is `ticketstore/kpi.go` |
| 21 | Two tickets are locked smaller id first with `bytes.Compare`, by `ResolveAsDuplicate`, `AddLink` and `RemoveLink` (Rule 16) | TRUE | `domain/ticket/service.go#lockLinkPair` (called by `AddLink` and `RemoveLink`); `ResolveAsDuplicate` has the same compare inline |
| 22 | `LockForFactorWrite` and the query at `users.sql:638` (Rule 17) | TRUE | `tx.go#LockForFactorWrite`; line 638 is `-- name: LockUserForFactorWrite :one` |
| 23 | Lines 287, 391, 428 of `users.sql` are the three guarded statements (Rule 18) | TRUE | They are the three `-- name:` lines |
| 24 | Email-template saves lock the fixed name `*all saves*` first (Rule 20) | TRUE | `emailtemplatestore.go`: `LockEmailTemplateName(ctx, "*all saves*")` |
| 25 | The lifecycle entry carries `keys_revoked` and `key_revocation_reason` (Events and audit) | TRUE | `lifecycleWrite`, the `After` map |

## Gaps a rebuilder would have to guess

None material.

## Diagram check

The sequence diagram matches `Runner.InTx`, `runOnce` and `dbretry.Do`. The label "one row per carrying channel" agrees with `Runner.enqueue`. As the first review said, the wake is drawn after the loop and in code it follows the commit inside the attempt; the effect is the same.

## Required fixes

None.

## Open questions in the note

All three are real. The new second question (two factor writes go unretried) is supported by claim 2.

## What I could not check

- I ran no test; I did not re-read the cited tests that the first review read.
- Whether the same-transaction audit claim holds for every custom-field, settings and site-icon write: I confirmed that those stores wrap their writes in one retried transaction, not each audit call inside it.
