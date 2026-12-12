---
title: Review of transactions-and-atomic
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Review of transactions-and-atomic

Accuracy review of the note `transactions-and-atomic` (folder `10-architecture`), read against
the code at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL: back to the writer.** 28 claims checked: 1 wrong, 5 imprecise, 0 unverifiable
(6 of 28 is 21%, over the 10% limit for a note outside the zero-tolerance areas).

The core of the note is right and well cited: the `Atomic` signature, the runner's order
(begin, callback, outbox rows, commit, wake), the retry numbers, the isolation levels and every
lock order were all confirmed in code. The failures are all of one kind: a sentence that says
"every", "three" or "four steps" where the code has exceptions. A rebuilder following those
sentences would wrap transactions the code does not wrap and move audit writes into
transactions the code keeps them out of.

The checker reports 0 errors for this note, so every cited symbol and test exists.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `Atomic` has one method `InTx(ctx, fn func(Store, audit.Store, *notification.Changes) error) error` (rule 1) | TRUE | `backend/internal/domain/ticket/store.go` `Atomic` | none |
| 2 | Runner: `BeginTx` with nil options, stores on the transaction, callback, outbox rows, commit; an error returns before commit (rule 2) | TRUE | `txrunner.go` `Runner.runOnce` | none; the note cites `Runner.InTx`, the body is in `runOnce` |
| 3 | Deferred rollback on every path including a panic; a no-op after commit, error discarded (rule 3) | TRUE | `runOnce`: `defer func() { _ = tx.Rollback() }()` | The cited test `TestInTx_RollsBackWhenTheCallerFails` shows the error path only; no test shows the panic path. Say so. |
| 4 | Outbox rows are written in the same transaction; a failed outbox write rolls back (rule 5) | TRUE | `Runner.enqueue` uses the transaction's `Queries`; its error returns before `Commit` | none |
| 5 | `wake` is called after a commit that wrote at least one row (rule 6) | TRUE | `runOnce`: `if queued && r.wake != nil` | none |
| 6 | Retry only on `40P01` or `40001`, matched by code, unwrapping (rule 7) | TRUE | `dbretry.IsRetryable` uses `errors.As` on `*pgconn.PgError` | none |
| 7 | At most 3 attempts; pause 10 ms plus random 0 to 40 ms; third failure returned; a context ending in the pause returns the context's error (rule 8) | TRUE | `dbretry.Attempts = 3`; `Pause`: `10*time.Millisecond + rand.N(40*time.Millisecond)`; `Do` | none |
| 8 | A new collector per attempt (rule 9) | TRUE | `runOnce`: `changes := &notification.Changes{}` | none |
| 9 | "The same retry rule wraps **every** runner that opens its own transaction" (rule 10) | IMPRECISE | The ten listed users of `dbretry.Do` are right (txrunner, connectionstore, userstore `lifecycleWrite`, passwordresetstore, outboxstore `Split`, customfieldstore, emailtemplatestore, siteiconstore, adminstore, authstore). But these open a transaction with no retry: `setupstore.Store.Run`, `webauthnstore.Store.CreateFromSession`, `userstore.Store.SetSessionMFA`, `userstore.Store.CreateReleasingDeleted` (all through `database.InTx` alone), `replyindex` (`p.DB.BeginTx`), and `cmd/server/unlock.go`. | See fix 2 |
| 10 | Account lifecycle write is "one transaction of four steps" (rule 11) | IMPRECISE | `lifecycleWrite`: step 2 runs only when `sweepKeys` is not nil. It is nil for `ClearMFA`, `ClearFactors`, `RemovePasskey`, `Unlock`, and for `AdminSetPassword` unless `revokeKeys` is true. Step 3 is replaced by a no-op for `SetPasswordHash` unless `disconnectApps` is true and for `SetRoleUnlessLastAdmin` when the role did not change. The owner's own passkey removal (`endConnections` false) is one plain statement, not a lifecycle write. | See fix 3 |
| 11 | Reset-link redemption "follows the same pattern without the key sweep" (rule 11) | IMPRECISE | `passwordresetstore.Store.Redeem`: same shape, but a link the account could not take returns nil from the callback, so the transaction **commits** the spend and `Redeem` answers `ErrTokenInvalid`. In `lifecycleWrite` a refusal writes nothing. | See fix 3 |
| 12 | "**Three** audit writes are deliberately not in their change's transaction" (rule 12) | WRONG | `user.Service.writeAuditEntry` has six detached callers, not three: `releaseAudit` (account create that releases a deleted address), `upsertSAMLOnce`, `ResetMFA`, `AdminRemovePasskey`, `RemoveOwnPasskey`, `AdminResetPassword` (plus `RecordPasskeyCloneSuspected`, which records a signal, not a change). `Server.writeAudit` has four callers, not only the API-key paths: `auditAPIKey`, `auditMaskChange` (`handler_admin_audit.go`), `handleTestEmailTemplate`, `handleRevokeMySessions`. | See fix 1 |
| 13 | Detached write uses `context.WithoutCancel`; failure logged and swallowed (rule 12) | TRUE | `writeAuditEntry` logs at ERROR and returns; `Server.writeAudit` the same | none |
| 14 | `unlock` clears factors, sets the password and writes the audit entry in one transaction, not retried (rule 13) | TRUE | `cmd/server/unlock.go`: one `sqlDB.BeginTx`, stores built on the transaction's `Queries` | The reason given ("a person runs it by hand and reads the error") is in DESIGN.md section "How it works", not in "Passkeys (WebAuthn)". Cite "How it works" as well. |
| 15 | Default isolation everywhere; only `InSnapshot` differs: read-only `REPEATABLE READ`, never commits, used by the KPI reports (rule 14) | TRUE | Only `sql.TxOptions` in non-test code is in `database.InSnapshot`; only caller is `ticketstore/kpi.go` | none |
| 16 | `GetByIDForUpdate` inside the transaction because `Update` rewrites every column (rule 15) | TRUE | Doc comment on `Store.GetByIDForUpdate` | none |
| 17 | Two tickets locked smaller id first by `ResolveAsDuplicate`, `AddLink`, `RemoveLink` (rule 16) | TRUE | `lockLinkPair`: `bytes.Compare(second[:], first[:]) < 0` swaps; called by `AddLink` and `RemoveLink`; `ResolveAsDuplicate` uses the same order inline | The order is by the 16 raw bytes of the UUID, which is what "lexicographically" must mean here. Say "by the id's bytes". |
| 18 | `users` row before credential rows; `LockUserForFactorWrite` reports whether the epoch is current (rule 17) | TRUE | `database.LockForFactorWrite`; `backend/queries/users.sql:638` | none |
| 19 | Last-administrator statements lock every active administrator row first, count and write in one statement (rule 18) | TRUE | `DisableUserUnlessLastAdmin`: CTE `admins ... ORDER BY u.id FOR UPDATE` | Gap: the note omits `ORDER BY id`, which is what stops two of these deadlocking each other. |
| 20 | Token or code spend locks the `oauth_grants` row first (rule 19) | TRUE | `oauth_connections.sql:124` `LockGrantOfCode`, `:158` `LockGrantOfRefreshToken`, both `FOR NO KEY UPDATE OF g` | Gap: the lock strength is `FOR NO KEY UPDATE`, not `FOR UPDATE`; the query comment says why. State it. |
| 21 | Template save locks the fixed name `*all saves*` then the template row (rule 20) | TRUE | `emailtemplatestore.Store.update`: `LockEmailTemplateName(ctx, "*all saves*")` | none |
| 22 | A store with no database handle runs on the given `Queries` (rule 21) | TRUE | `database.InTx`: `if db == nil { return fn(q) }`; `JoiningTxRunner.InTx` | none |
| 23 | Third deadlock in a row is returned (edge case 2) | TRUE | `dbretry.Do`: `attempt == Attempts` returns | none |
| 24 | "A `PATCH` whose **third** step is refused" (edge case 6) | IMPRECISE | The cited test patches two things (status, then assignment) and the **second** step, the assignment, is refused. | "whose later step is refused (the test refuses the assignment after the status change)" |
| 25 | Guarded account write survives two deadlocks (edge case 8) | TRUE | Test comment: retries "required to be exactly two" | none |
| 26 | `api_keys_revoked` carries `keys_revoked` and `key_revocation_reason` (Events and audit) | TRUE | `lifecycleWrite`: `After: map[string]any{"keys_revoked": keys, "key_revocation_reason": reason}` | none |
| 27 | "ticket, **credential**, custom-field, email-template, settings and connection changes write their entries in the same transaction" (Security notes) | IMPRECISE | True for OAuth clients (`authstore.Store.inTx` with `writeEntry`). False for API keys: `Server.auditAPIKey` writes after the change, detached and best effort. The note's own rule 12 says so. | See fix 4 |
| 28 | Open question 1: the code retries more than DESIGN.md "How it works" says | TRUE | DESIGN.md "How it works" step 2 names only the three guarded statements as the exception; the code retries every `lifecycleWrite` caller and five more stores | Real question; keep. |

## Gaps a rebuilder would have to guess

1. Which transactions are **not** retried (claim 9). The factor writes matter most: they take the
   `users` row lock and are not wrapped.
2. Which lifecycle callers run the key sweep and which run the connection sweep (claim 10).
3. The full list of detached audit writes (claim 12). Without it a rebuilder cannot tell which
   audit failures must fail the request.
4. `lifecycleWrite` reports a refusal as `sql.ErrNoRows` from the first statement, and maps it to
   "did not apply" with no error. The note says "a refusal by the statement ends the transaction
   having written nothing" but not how the refusal is signalled.
5. `lifecycleWrite` takes its pause from `Store.retryPause` (nil in production, replaced in
   tests); the other runners pass nil. Minor.
6. In the `unlock` command the stores are built without a database handle, so `ClearFactors` and
   `Unlock` still pass through `dbretry.Do`. A second attempt would run inside the already
   aborted transaction and fail with "current transaction is aborted". The result matches the
   note (no effective retry), but the error the operator reads is not the deadlock. Worth one
   sentence.

## Diagram check

The sequence diagram matches `Runner.InTx`, `runOnce` and `dbretry.Do`: at most 3 attempts,
`BEGIN`, callback with a new collector, outbox insert, `COMMIT`, pause of 10 to 50 ms on
`40P01` or `40001`, any other error returned. One small point: the wake is drawn after the
loop, on the runner; in code it is inside the committing attempt, straight after `Commit`.
The effect is the same. No change needed.

## Required fixes

1. Rule 12, old: "Three audit writes are deliberately not in their change's transaction:
   `user.Service.ResetMFA`, `AdminResetPassword` and `AdminRemovePasskey` commit the change first
   ... the administrator's API-key paths in the server write theirs the same way."
   New: "Every audit entry `user.Service` writes is deliberately not in its change's
   transaction. `writeAuditEntry` is called, on a context detached with
   `context.WithoutCancel`, by `ResetMFA`, `AdminResetPassword`, `AdminRemovePasskey`,
   `RemoveOwnPasskey`, the account create that releases a deleted address (`releaseAudit`) and
   the SAML upsert (`upsertSAMLOnce`); a failed write is logged and swallowed. The server writes
   four entries the same way through `Server.writeAudit`: API-key issue and revoke
   (`auditAPIKey`), the audit mask change (`auditMaskChange`), the test email send, and
   "revoke my sessions"."
2. Rule 10, old: "The same retry rule wraps every runner that opens its own transaction: ..."
   New: "The same retry rule wraps these ten: ... (list unchanged). It does not wrap first-run
   setup (`setupstore.Store.Run`), the factor writes (`webauthnstore.Store.CreateFromSession`,
   `userstore.Store.SetSessionMFA`), `userstore.Store.CreateReleasingDeleted`, the reply-search
   preparer, or the `unlock` command; a deadlock there is returned."
   Add a question callout asking whether the factor writes are meant to be unretried.
3. Rule 11: replace "runs as one transaction of four steps: ..." with a statement that steps 2
   and 3 are per caller, and add a small table (caller, key sweep, connection sweep) from
   claim 10. Add: "A reset link the account could not take is still spent: that transaction
   commits and the caller gets `ErrTokenInvalid`."
4. Security notes, old: "so ticket, credential, custom-field, email-template, settings and
   connection changes write their entries in the same transaction."
   New: "so ticket, OAuth-client, custom-field, email-template, settings and connection changes
   write their entries in the same transaction. API-key issue and revoke do not (rule 12)."
5. Edge case 6: "third step" becomes "a later step" (claim 24).
6. Rule 13: add the citation to DESIGN.md section "How it works".
7. Rules 18 and 19: add `ORDER BY id` and `FOR NO KEY UPDATE` (claims 19 and 20).

## What I could not check

- I did not run the cited tests; I read three of them (`TestInTx_RollsBackWhenTheCallerFails`,
  `TestUpdate_AFailingStepRollsBackTheWholePatchAndAnnouncesNothing`,
  `TestGuardedWrite_SurvivesTwoDeadlocks`).
- Whether the detached audit writes are all covered by ADR-0005 as "recorded exceptions"; that is
  for the ADR's reviewer.
- The DESIGN.md section "Passkeys (WebAuthn)" was not read end to end.
