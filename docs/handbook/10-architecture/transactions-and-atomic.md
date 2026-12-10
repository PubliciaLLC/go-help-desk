---
title: Transactions and ticket.Atomic
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/database/tx.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/dbretry/dbretry.go
  - backend/internal/database/connectionstore/runner.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/domain/ticket/store.go
  - backend/internal/testutil/txrunner.go
  - backend/internal/database/passwordresetstore/passwordresetstore.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/database/webauthnstore/webauthnstore.go
  - backend/internal/database/setupstore/setupstore.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/passwordreset/service.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_audit.go
  - backend/internal/server/handler_me_sessions.go
  - backend/internal/server/handler_admin_email_templates.go
  - backend/cmd/server/unlock.go
  - backend/cmd/server/resetfactors.go
  - backend/queries/users.sql
  - backend/queries/oauth_connections.sql
design_sections:
  - "Ticket Events: One Change, One Event"
  - 2. One transaction
  - 3. The outbox write is inside the change's transaction
  - Passkeys (WebAuthn)
  - Credential Scopes
migrations: []
openapi_tags: []
aliases: [transactions, ticket.Atomic, deadlock retry, dbretry, lifecycleWrite]
---
# Transactions and ticket.Atomic

This note says how the server groups database writes into transactions, what is committed
together with what, how a transaction that Postgres aborts for a deadlock is run again, and
which writes are deliberately not in the transaction of the change they describe. Backend
engineers read it before they add a composite write, an audit entry or an event.

**Spec:** `DESIGN.md`, sections "Ticket Events: One Change, One Event", "2. One transaction"
and "3. The outbox write is inside the change's transaction". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the transaction helpers (`database.InTx`, `database.InSnapshot`), the ticket runner
(`txrunner.Runner`, which implements `ticket.Atomic`), the connection runner, the shared
retry rule (`dbretry`), the user store's guarded writes (`lifecycleWrite`), isolation levels,
lock orders, and the audit writes that are kept out of the transaction on purpose.

Out: what an event is and how the outbox is delivered ([[events-and-outbox]]); the audit
entry format and its actions ([[audit]]); the per-table schema ([[data-audit]],
[[data-notifications]]); how a request reaches a service ([[request-lifecycle]]).

## Concepts

- **Composite write**: one service operation that writes several rows (ticket, status
  history, audit entry, outbox rows). It is one transaction.
- **Atomic runner**: an object with one method, `InTx`, that opens a transaction, hands the
  callback stores bound to it, and commits only when the callback returns nil.
- **Retryable abort**: Postgres error `40P01` (deadlock detected) or `40001` (serialization
  failure). Nothing else is retried.
- **Detached best-effort audit**: an audit entry written after its change has committed, on a
  context that a client hang-up cannot cancel, whose failure is logged and does not fail the
  request. See [[glossary#Audit entry]].
- **Security epoch**: the counter on the account row that a recovery moves; see
  [[glossary#Security epoch]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | locked `FOR UPDATE` inside lifecycle writes before it is read and rewritten | [[data-tickets]] |
| `audit_log` | written inside the change's transaction (except the detached writes in rule 12) | [[data-audit]] |
| `notification_outbox` | written by the ticket runner just before commit | [[data-notifications]] |
| `users` | locked first by every account lifecycle write and every factor write | [[data-identity-and-sessions]] |
| `api_keys`, `oauth_grants` | deleted inside the account lifecycle write | [[data-credentials]], [[data-mcp-connections]] |

## Rules

1. `ticket.Atomic` is an interface with one method, `InTx(ctx, fn func(ticket.Store, audit.Store, *notification.Changes) error) error`; the callback receives a ticket store, an audit store and an event collector, all bound to one transaction. (src: backend/internal/domain/ticket/store.go#Atomic) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
2. The production runner begins a transaction with the driver's defaults, builds the stores on that transaction, runs the callback, writes the outbox rows for the events the callback raised, then commits; any error from the callback or the outbox write returns before the commit, and the deferred rollback undoes every write. A COMMIT that fails is reported as an outcome that is not known (the change may have been saved), and REST answers it `500 outcome_unknown` while MCP says so in its tool answer. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_RollsBackEveryWrite)
3. The deferred `tx.Rollback()` runs on every exit path, including a panic; after a successful commit it is a no-op whose error is discarded. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_RollsBackWhenTheCallerFails) That test pins the error path only; no test pins the panic path.
4. The audit entry of a ticket change is written through the callback's `audit.Store`, so it commits or rolls back with the change; a failed audit write fails the whole operation. (src: backend/internal/domain/ticket/store.go#Atomic) (test: backend/internal/domain/ticket/service_atomic_test.go#TestCreate_AuditFailureRollsBackTheTicket) (test: backend/internal/domain/ticket/service_atomic_test.go#TestResolve_AuditFailureLeavesTheTicketOpen)
5. A change's events are written to `notification_outbox` inside the same transaction; a rolled-back change leaves no row, and an outbox write that fails rolls the change back. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange)
6. After a commit that wrote at least one outbox row, the runner calls its `wake` function so the worker in the same process looks at once instead of at its next poll. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
7. A transaction is run again only when Postgres aborted it with `40P01` or `40001`; the error is matched by SQLSTATE code, never by message, and wrapped errors are unwrapped to find it. (src: backend/internal/database/dbretry/dbretry.go#IsRetryable) (test: backend/internal/database/dbretry/dbretry_test.go#TestIsRetryable)
8. A retried write runs at most 3 times in all, with a pause of 10 ms plus a random 0 to 40 ms between attempts; the third retryable failure in a row is returned to the caller, and a context that ends during the pause stops the retries with the context's error. (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/database/dbretry/dbretry.go#Pause) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_Attempts) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_ACancelledContextStopsTheRetries)
9. Each attempt gets a new event collector, so a retry announces only what the committing attempt raised; a callback must reset any state it captured from outside at its top, because it can run more than once. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ADeadlockRetryAnnouncesOnlyTheAttemptThatCommitted) (spec: DESIGN.md, section "How it works")
10. The retry rule wraps exactly eleven call sites, which are the only callers of `dbretry.Do` in non-test code: the ticket runner (`txrunner.Runner.InTx`), the connection runner (`connectionstore.Runner.InTx`), the user store's guarded writes (`userstore.Store.lifecycleWrite`), password-reset redemption (`passwordresetstore.Store.Redeem`), the outbox split (`outboxstore.Store.Split`), and the custom-field (`customfieldstore.Store.inTx`), email-template (`emailtemplatestore.Store.Save`), site-icon (`siteiconstore.Store.inTx`) and admin-settings (`adminstore.Store.inTx`) stores, the auth store's audited OAuth-client and webhook writes (`authstore.Store.inTx`), and the API-key insert (`authstore.Store.createAPIKey`), one statement that is run again when Postgres kills it. `lifecycleWrite` passes `Store.retryPause`, which is nil in production and is a test hook; every other caller passes nil. Nine transactions are not retried, so a deadlock in them is returned at once: first-run setup (`setupstore.Store.Run`), a passkey created from a signed-in session (`webauthnstore.Store.CreateFromSession`), the session MFA write (`userstore.Store.SetSessionMFA`), account creation that releases a deleted address (`userstore.Store.CreateReleasingDeleted`), the owner's own passkey removal (`userstore.Store.RemoveOwnPasskey`), the ending of restricted sessions (`userstore.Store.EndRestrictedSessions`), the session-id rotation (`sessionstore.Store.Rotate`), the reply-search DDL (`replyindex.Preparer.applyDDL`), and the console `unlock` command (`cmd/server/unlock.go#unlock`). (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (src: backend/internal/database/connectionstore/runner.go#Runner.InTx) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (src: backend/internal/database/authstore/authstore.go#Store.inTx) (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (src: backend/internal/database/replyindex/replyindex.go#Preparer.applyDDL)
11. An account change that ends what the account holds runs as `userstore.Store.lifecycleWrite`: one transaction, retried as rule 10 says, of up to four steps (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite). (1) The guarded statement. For an owner's password change, the statement is preceded under the same account lock by `passwordChangeMayWrite`: the hash and security epoch the caller proved must still be current, and the caller's session must still be a live, unrestricted row of the account whose proof the account still holds (`CallerMayAddPasskey`) (src: backend/internal/database/userstore/userstore.go#passwordChangeMayWrite). These refusals are errors (`user.ErrCurrentPasswordChanged`, `user.ErrSessionStale`), not "not applied". A returned row means it applied. No row (database/sql's `ErrNoRows`) is a refusal: the transaction ends having written nothing, and the caller gets "not applied" with no error. (2) The key sweep, when the caller passes one. (3) The connection sweep, `DeleteUserConnections`, which the caller may replace with a no-op. (4) The `api_keys_revoked` entry when steps 1 and 2 deleted keys, and the `connections_revoked` entry when steps 1 and 3 deleted connections. Both entries are written inside the transaction, so an entry that cannot be written undoes the change. The production callers are:

| Caller | Step 2: key sweep | Step 3: connection sweep |
|---|---|---|
| account disable (`DisableUnlessLastAdmin`) | every API key | always |
| account soft delete (`SoftDeleteUnlessLastAdmin`) | every API key | always |
| role change (`SetRoleUnlessLastAdmin`) | keys whose scopes the new role does not keep (`RevokeAPIKeysOutsideScopes`) | only when the role changed |
| administrator password reset (`AdminSetPassword`) | every API key, only when "also revoke API keys" is set | always |
| owner's password change (`SetPasswordHash`) | none | only when "also disconnect connected apps" is set |
| factor clearing (`ClearFactors`: the MFA reset, the `reset-factors` command and the `unlock` command) | none | always |
| console unlock (`Unlock`) | none | always |
| administrator removes a passkey (`RemovePasskey`, end connections) | none | always |

The owner's own passkey removal is `userstore.Store.RemoveOwnPasskey`: one transaction (`database.InTx`, not retried) that takes the account row under the factor-write lock, deletes the credential, decides which sessions go by what each one proved, writes `passkey_removed` (and `sessions_revoked_by_owner` when the sign-out-others box is set) and disconnects the apps only when the apps box is set. It is not a lifecycle write, so it writes no `api_keys_revoked` entry. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) Redeeming an emailed reset link (`passwordresetstore.Store.Redeem`) is a separate transaction with a similar shape: it sweeps the account's connections and no API keys, and when the statement returns no row (the link is spent or otherwise refused) the transaction still commits, so the spend stands, and `Redeem` returns `passwordreset.ErrTokenInvalid`. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/userstore/userstore.go#Store.SetPasswordHash) (src: backend/internal/database/userstore/factor_change.go#Store.RemovePasskey) (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_AuditFailureUndoesTheChange) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestKeyRevocation_AuditIsInTheSameTransaction)
12. Eleven audit writes are deliberately not in their change's transaction. Each commits the change first, then writes its entry on a context detached with `context.WithoutCancel` (`Server.writeAudit` and the password-reset writer detach inside the helper, or in the caller), and a failed write is logged and swallowed, so the caller does not see the change as failed. Verified by grep of non-test code, the writers and their callers are (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit):
    - `user.Service.writeAuditEntry` (this helper does not detach; each caller does), six callers: `releaseAudit` (`email_released` and `replaced_deleted_user`, called by `CreateByAdmin` and by `upsertSAMLOnce`), `upsertSAMLOnce` (the SAML subject write), `ResetMFA`, `AdminRemovePasskey`, `RecordPasskeyCloneSuspected` (a signal from a passkey sign-in, not a change) and `AdminResetPassword`. Every audit entry the user service writes goes through this helper.
    - `Server.writeAudit`, four callers: `auditAPIKey` (an API key issued by an administrator, and a key revoked by an administrator or by its own owner), `auditMaskChange`, `handleTestEmailTemplate` and `handleRevokeMySessions`.
    - `passwordreset.Service.writeAudit`, one caller: `Service.Reset`, after `Redeem` has committed (`password_reset_by_email`).

    The other audited writes differ: a ticket change writes its entry through the callback's audit store (rule 4), and the OAuth-client and webhook writes of `authstore` write theirs with `writeEntry` in their own transaction. (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/domain/user/service.go#Service.releaseAudit) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/internal/domain/user/service.go#Service.ResetMFA) (src: backend/internal/domain/user/service.go#Service.AdminRemovePasskey) (src: backend/internal/domain/user/service.go#Service.RecordPasskeyCloneSuspected) (src: backend/internal/domain/user/service.go#Service.AdminResetPassword) (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit) (src: backend/internal/server/handler_admin_credentials.go#Server.auditAPIKey) (src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange) (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (spec: DESIGN.md, section "Credential Scopes") (test: backend/internal/domain/user/audit_test.go#TestResetMFA_AuditWriteFailureDoesNotFailTheReset)
13. The console `unlock` command is the one console exception. It begins its own transaction (`sqlDB.BeginTx`), builds its stores on that transaction's Queries with `userstore.New`, which sets no database handle, and writes its `account_unlock` entry in the same transaction. The command itself is not retried. Its `ClearFactors` and `Unlock` calls still pass through `lifecycleWrite`'s `dbretry.Do`, but with no database handle `database.InTx` runs each attempt directly on the command's transaction. After a deadlock the second attempt therefore runs in a transaction Postgres has already aborted, every statement in it fails with Postgres's "current transaction is aborted" error, and the operator reads that error, not the deadlock. The reason for not retrying the command is that a person runs it by hand and reads the error (spec: DESIGN.md, section "How it works"). The sibling `reset-factors` command builds its store with `userstore.NewWithDB`, so its factor clearing is retried like the web path. (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/database/userstore/userstore.go#New) (spec: DESIGN.md, section "How it works")
14. Every transaction runs at the server's default isolation (`BeginTx` with nil options, which is Postgres's `READ COMMITTED` unless the database is configured otherwise); the only other level in use is `database.InSnapshot`, a read-only `REPEATABLE READ` transaction that the KPI reports read through and that never commits. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/tx.go#InSnapshot) (test: backend/internal/database/tx_snapshot_test.go#TestInSnapshot)
15. A lifecycle write reads the row it changes inside its transaction with `GetByIDForUpdate`, because `Update` rewrites every column and a copy read before the transaction would lose a concurrent update. (src: backend/internal/domain/ticket/store.go#Store.GetByIDForUpdate)
16. Two tickets are locked in one fixed order, the id whose 16 bytes compare smaller first (`bytes.Compare` on the UUID bytes), by `ResolveAsDuplicate`, `AddLink` and `RemoveLink`, so opposite-direction calls on one pair queue instead of deadlocking. (src: backend/internal/domain/ticket/service.go#lockLinkPair) (test: backend/internal/database/resolve_as_duplicate_deadlock_test.go#TestResolveAsDuplicate_OppositeDirectionsDoNotDeadlock) (test: backend/internal/database/add_link_deadlock_test.go#TestAddLink_RacesResolveAsDuplicateWithoutDeadlocking)
17. Account writes take the `users` row before any credential row: every factor write takes the account row with `LockUserForFactorWrite` (and reports whether the session's security epoch is still current) before it touches TOTP or passkey rows, the same order `ClearFactors` uses. A write that adds a way to act as the account, an OAuth client create or a client secret rotation, takes the same row `FOR SHARE` first (`database.LockForCredentialWrite`, query `LockUserForCredentialWrite`) and refuses when the acting session's security epoch has moved on. (src: backend/internal/database/tx.go#LockForFactorWrite) (src: backend/internal/database/tx.go#LockForCredentialWrite) (src: backend/queries/users.sql:638) (test: backend/internal/database/userstore/factor_epoch_race_test.go#TestFactorWrite_QueuedBehindAnMFAResetWritesNothing)
18. The three guarded last-administrator statements (`DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`) lock every active administrator row, `FOR UPDATE` over the whole set, before they write the target row. The lock is taken in `ORDER BY id` order, so two of these statements cannot deadlock each other. Each counts and writes in one statement, so two removals cannot both pass the "is there another administrator" check. (src: backend/internal/database/userstore/userstore.go#Store.DisableUnlessLastAdmin) (src: backend/queries/users.sql:287) (src: backend/queries/users.sql:391) (src: backend/queries/users.sql:428) (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
19. An MCP token or code spend locks the connection (`oauth_grants`) row first, with `FOR NO KEY UPDATE` (not `FOR UPDATE`), then the code or token row. That is the order in which a connection delete cascades. `NO KEY UPDATE` excludes a delete and another spend but not the key-share lock a token insert takes on the connection; the query comment says why. (src: backend/queries/oauth_connections.sql:133) (src: backend/queries/oauth_connections.sql:165)
20. Every email-template save first locks a fixed name (`*all saves*`) and then the template's own row, so template saves are serialised and cannot deadlock. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.Save)
21. A store built without a database handle (the integration harness) runs its "transaction" on the Queries it was given, inside the test's own transaction; it does not exercise commit, rollback or locks between two connections. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx)

## Edge cases

1. A deadlock on the first attempt and success on the second: the caller sees success and one set of writes. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_SucceedsOnTheSecondOrThirdAttempt)
2. Three deadlocks in a row: the third `40P01` is returned and the handler answers `500 internal_error`. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesADeadlockUpToThreeAttemptsThenReturnsIt)
3. A unique violation (`23505`) or a lost connection: not retried; returned after one attempt. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesOnlyDeadlockAndSerializationFailure)
4. The request's context is cancelled after a deadlock: no further attempt is made. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_ACancelledContextStopsTheRetries)
5. A callback raises nothing: no outbox row is written and the worker is not woken. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_NothingRaisedWritesNothing)
6. A `PATCH /tickets/{id}` whose later step is refused (the test changes the status, then refuses the assignment): the earlier steps roll back and nothing is announced. (test: backend/internal/domain/ticket/one_event_test.go#TestUpdate_AFailingStepRollsBackTheWholePatchAndAnnouncesNothing)
7. The audit insert of an account disable fails: the account, its keys and its connections are left as they were and the caller is told it failed. (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_AuditFailureUndoesTheChange)
8. A guarded account write meets two deadlocks in a row with an assignment: it succeeds on the third attempt. (test: backend/internal/database/userstore/deadlock_retry_test.go#TestGuardedWrite_SurvivesTwoDeadlocks)
9. The administrator who reset a factor disconnects before the audit write: the reset stands and the entry is still written. (test: backend/internal/server/handler_admin_users_audit_test.go#TestResetMFA_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected)
10. Each ticket operation opens exactly one transaction (the positive control for the rollback tests). (test: backend/internal/domain/ticket/service_atomic_test.go#TestOperations_CommitOnce)

## Flows

```mermaid
sequenceDiagram
    participant S as ticket.Service
    participant R as txrunner.Runner
    participant D as dbretry.Do
    participant PG as Postgres
    S->>R: InTx(ctx, fn)
    R->>D: Do(ctx, nil, runOnce)
    loop at most 3 attempts
        D->>PG: BEGIN
        D->>S: fn(ticketStore, auditStore, new Changes)
        S->>PG: writes and audit entry
        D->>PG: INSERT notification_outbox, one row per carrying channel
        D->>PG: COMMIT
        alt 40P01 or 40001
            PG-->>D: abort, pause 10 to 50 ms, run again
        else other error
            PG-->>D: return the error
        end
    end
    R-->>R: wake the outbox worker if rows were written
    R-->>S: nil or error
```

One composite ticket write through the production runner, with the deadlock retry.
(src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
(src: backend/internal/database/dbretry/dbretry.go#Do)

## Interfaces

### REST

Not applicable: this note describes a mechanism under every write route, not a route.

### MCP tools

Not applicable: MCP tools call the same services and so the same runners.

### UI

Not applicable: no page shows transactions.

## Configuration

None. The attempt count (3) and the pause (10 to 50 ms) are constants, not settings.
(src: backend/internal/database/dbretry/dbretry.go#Attempts)

## Events and audit

- Events: the runner writes the change's events to the outbox; see [[events-and-outbox]].
- Audit: the lifecycle write adds `api_keys_revoked` (with `keys_revoked` and
  `key_revocation_reason`) and `connections_revoked` entries in its transaction. The full
  catalogue of audit actions is in [[audit]].

## Security notes

- An audit entry committed apart from its change is not an audit trail, so ticket, OAuth-client,
  webhook, custom-field, email-template, settings and connection changes write their entries in
  the same transaction. API-key issue and revoke do not (rule 12). See
  [[adr-0003-atomic-takes-audit-store]].
- The detached best-effort writes in rule 12 are the recorded exception; a caller who hangs
  up cannot suppress the entry, because the write uses a context that is not cancelled with
  the request. See [[adr-0005-account-audit-best-effort]].
- Lock orders exist to stop deadlocks that would answer an ordinary action with
  `500 internal_error`; a third deadlock in a row is treated as a lock-order bug and is
  returned, not hidden.

## Tests that pin it

- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_PassesBothStores`: both stores share the transaction.
- `backend/internal/database/txrunner/retry_test.go#TestInTx_SerializationFailureThenSuccess`: `40001` is retried like `40P01`.
- `backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange`: the outbox rows commit with the change.
- `backend/internal/database/userstore/guarded_write_attempts_test.go#TestLifecycleWrite_Attempts`: the user store follows the same attempt count.
- `backend/internal/database/reopen_test.go#TestReopen_EachFailingStepRollsEverythingBack`: rollback on real rows.

## Rebuild checklist

- [x] C1 tables listed and linked
- [ ] C2 n/a: no route of its own
- [ ] C3 n/a: no MCP tool of its own
- [x] C4 no settings or environment variables (constants only)
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed
- [ ] C7 n/a: no UI
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0003-atomic-takes-audit-store]], [[adr-0005-account-audit-best-effort]], [[adr-0024-one-event-transactional-outbox]]
- [x] C10 open questions flagged
- [x] C11 every fact a rebuilder needs is stated here
- [x] Architecture: one transaction per composite write, retry rule, lock orders, exceptions

## Open questions

> [!question] DESIGN.md "How it works" says a single autocommit statement is not retried,
> "the three guarded last-administrator statements are the one exception". In code the
> exception is wider: every `lifecycleWrite` caller (MFA reset, reset-factors, password
> changes, passkey removal) is retried, and so are the custom-field, email-template,
> site-icon, admin-settings and auth-store (OAuth-client, webhook and API-key) transactions. The
> console `unlock` command's retry runs inside an aborted transaction (rule 13). The code is
> described here; the spec sentence may be out of date.

> [!question] Five of the nine unretried transactions are factor or session writes: a passkey
> created from a signed-in session (`webauthnstore.Store.CreateFromSession`), the session MFA
> write (`userstore.Store.SetSessionMFA`), the owner's passkey removal (`RemoveOwnPasskey`), the
> ending of restricted sessions (`EndRestrictedSessions`) and the session-id rotation
> (`sessionstore.Store.Rotate`). Neither DESIGN.md nor the code says whether they are meant to go
> unretried. A deadlock in any of them is returned to the caller.

> [!question] `.claude/CLAUDE.md` describes `ticket.Atomic` as taking "a `Store` and an
> `audit.Store`"; the callback also takes `*notification.Changes` (finding F3 in the ADR
> triage). The code shape is the one described here.
