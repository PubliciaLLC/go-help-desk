---
title: Transactions and ticket.Atomic
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/tx.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/dbretry/dbretry.go
  - backend/internal/database/connectionstore/runner.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/database/userstore/factor_change.go
  - backend/internal/database/passwordresetstore/passwordresetstore.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/database/webauthnstore/webauthnstore.go
  - backend/internal/database/setupstore/setupstore.go
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/database/customfieldstore/customfieldstore.go
  - backend/internal/database/emailtemplatestore/emailtemplatestore.go
  - backend/internal/database/siteiconstore/siteiconstore.go
  - backend/internal/database/adminstore/adminstore.go
  - backend/internal/database/categorystore/audit.go
  - backend/internal/database/groupstore/txn.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/atreststore/ops.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/domain/ticket/store.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/domain/ticket/links.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/testutil/txrunner.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/passwordreset/service.go
  - backend/internal/server/respond.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_audit.go
  - backend/internal/server/handler_me_sessions.go
  - backend/internal/server/handler_admin_email_templates.go
  - backend/internal/mcp/server.go
  - backend/cmd/server/main.go
  - backend/cmd/server/outbox_wiring.go
  - backend/cmd/server/unlock.go
  - backend/cmd/server/resetfactors.go
  - backend/queries/users.sql
  - backend/queries/oauth_connections.sql
  - backend/queries/email_templates.sql
  - backend/queries/setup.sql
design_sections:
  - "Ticket Events: One Change, One Event"
  - 2. One transaction
  - 3. The outbox write is inside the change's transaction
  - Passkeys (WebAuthn)
  - Credential Scopes
  - Ticket Classification (Remedy-style Cascading)
  - Groups & Scope
migrations: []
openapi_tags: []
aliases: [transactions, ticket.Atomic, deadlock retry, dbretry, lifecycleWrite, outcome_unknown, ErrCommitUnknown]
---
# Transactions and ticket.Atomic

This note says how the server groups database writes into transactions, what is committed
together with what, how a transaction that Postgres aborts for a deadlock is run again, what a
caller is told when the COMMIT itself fails, and which writes are deliberately not in the
transaction of the change they describe. Backend engineers read it before they add a composite
write, an audit entry or an event.

**Spec:** `DESIGN.md`, sections "Ticket Events: One Change, One Event", "2. One transaction"
and "3. The outbox write is inside the change's transaction". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the transaction helpers (`database.InTx`, `database.InSnapshot`), the ticket runner
(`txrunner.Runner`, which implements `ticket.Atomic`), the answer to a COMMIT whose outcome is
unknown (`ticket.ErrCommitUnknown`), the connection runner, the shared retry rule (`dbretry`),
the user store's guarded writes (`lifecycleWrite`), the other stores that open their own
transaction, isolation levels, lock orders, and the audit writes that are kept out of the
transaction on purpose.

Out: what an event is and how the outbox is delivered ([[events-and-outbox]]); the audit
entry format and its actions ([[audit]]); the per-table schema ([[data-audit]],
[[data-notifications]]); how a request reaches a service ([[request-lifecycle]]); how a
handler words an error ([[errors-and-envelope]]); the copy-recipient rules themselves
([[copy-recipients]]).

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Composite write**: one service operation that writes several rows (ticket, status
  history, audit entry, outbox rows). It is one transaction.
- **Atomic runner**: an object with one method, `InTx`, that opens a transaction, hands the
  callback stores bound to it, and commits only when the callback returns nil.
- **Retryable abort**: Postgres error `40P01` (deadlock detected) or `40001` (serialization
  failure). Nothing else is retried.
- **Unknown outcome**: the ticket runner's COMMIT failed after the callback succeeded. The
  database may have kept the change; the caller cannot tell. The error carries
  `ticket.ErrCommitUnknown`.
- **Detached best-effort audit**: an audit entry written after its change has committed, on a
  context that a client hang-up cannot cancel, whose failure is logged and does not fail the
  request. See [[glossary#Audit entry]].
- **Security epoch**: the counter on the account row that a recovery moves; see
  [[glossary#Security epoch]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | locked `FOR UPDATE` inside lifecycle writes before it is read and rewritten | [[data-tickets]] |
| `secret_key_check` | locked `FOR UPDATE` by the start, rotation, adoption and unseal before any stored value is read; `FOR SHARE` by every sealed write, in the transaction that writes the value | [[data-instance-and-misc#secret_key_check]] |
| `audit_log` | written inside the change's transaction (except the writes in rule 14) | [[data-audit]] |
| `notification_outbox` | written by the ticket runner just before commit | [[data-notifications]] |
| `users` | locked first by every account lifecycle write and every factor write | [[data-identity-and-sessions]] |
| `api_keys`, `oauth_grants` | deleted inside the account lifecycle write | [[data-credentials]], [[data-mcp-connections]] |

## Rules

1. `ticket.Atomic` is an interface with one method, `InTx(ctx, fn func(ticket.Store, audit.Store, *notification.Changes) error) error`; the callback receives a ticket store, an audit store and an event collector, all bound to one transaction. (src: backend/internal/domain/ticket/store.go#Atomic) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
2. One attempt of the production runner, in this order: begin a transaction with the driver's defaults (`BeginTx` with nil options); build the ticket store and the audit store on it; run the callback with a new, empty event collector; write the outbox rows for the events the callback raised (rule 8); commit; then, if at least one row was written and a wake function was given, call it. An error from the callback or the outbox write returns before the commit, and the deferred rollback undoes every write. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_RollsBackEveryWrite)
3. The deferred `tx.Rollback()` runs on every exit path, including a panic; after a successful commit it is a no-op whose error is discarded. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_RollsBackWhenTheCallerFails) That test pins the error path only; no test pins the panic path.
4. A COMMIT that fails is returned as `fmt.Errorf("committing transaction: %w: %w", ticket.ErrCommitUnknown, err)`: both errors are kept, so a caller tests `errors.Is(err, ticket.ErrCommitUnknown)` and the cause stays in the chain for the log. The sentinel's text is "the commit outcome is unknown". Cancelling the context between the callback and the COMMIT is one way to cause it. Only the ticket runner makes this error: the connection runner and the stores that open their own transaction wrap a failed commit as `committing ...` without it. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown)
5. Each door words an unknown outcome so that nobody repeats the change blindly. REST: `handleError` logs it and answers `500` with code `outcome_unknown` and the message "the change may have been saved; check before trying again", never the cause; every handler that sends a ticket-service error through `handleError` (and `writeDoorError`, whose default branch calls it) answers so, and the attachment upload does the same after keeping the stored file, because the row may point at it. MCP: `storeErr` logs it, marks the call a fault, and answers `"<operation>: the change may have been saved; check before trying again"`. The two wordings change together (each comment says so). What makes the retry safe is the Idempotency-Key (ticket create and reply, REST and MCP): `Service.create` and `Service.addReply` write the claim (`Store.ClaimIdempotencyKey`, an `INSERT ... ON CONFLICT DO NOTHING` into `idempotency_keys`) as the first statement of their `InTx` callback, before the copy plans, the tracking number and the closed re-check, so the key row commits or rolls back with the ticket or reply, a taken key writes nothing, and a duplicate whose first claim is still in flight waits on Postgres's unique-index wait and then replays. The table has no foreign keys, deliberately: a key-share lock on the account row would join the lock cycle the last-administrator guards close (rule 9). (src: backend/internal/server/respond.go#handleError) (src: backend/internal/mcp/server.go#storeErr) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (test: backend/internal/server/handler_attachments_outcome_test.go#TestUpload_AnUnknownCommitKeepsTheFileAndSaysSo) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal)
6. The ticket service gives back a rate-limit reservation it took for an attempt only when the attempt did not commit, so an unknown outcome keeps it. `Service.create` and `Service.AddCCs` take the day unit of each new requester-side copy address inside the callback, refund the units an earlier attempt took at the top of the callback, and, after a failed `InTx`, refund them unless the error carries `ticket.ErrCommitUnknown`; `copyDays.refund` runs on a context detached from the request. The rules of the copy budgets are in [[copy-recipients]]. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs) (src: backend/internal/domain/ticket/cc_service.go#copyDays.refund) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnknownCommitKeepsTheDaySpent) (test: backend/internal/domain/ticket/cc_create_test.go#TestCreate_UnknownCommitKeepsTheDaySpent) (test: backend/internal/domain/ticket/cc_create_test.go#TestCreate_RetriedAttemptChargesTheDayOnce)
7. The audit entry of a ticket change is written through the callback's `audit.Store`, so it commits or rolls back with the change; a failed audit write fails the whole operation. (src: backend/internal/domain/ticket/store.go#Atomic) (test: backend/internal/domain/ticket/service_atomic_test.go#TestCreate_AuditFailureRollsBackTheTicket) (test: backend/internal/domain/ticket/service_atomic_test.go#TestResolve_AuditFailureLeavesTheTicketOpen)
8. A change's events are written to `notification_outbox` inside the same transaction. For each event the callback raised, `enqueue` encodes it once (`notification.EncodeEvent`, which refuses an event that carries a raw guest token with `ErrRawGuestToken`) and inserts one row, with a new id, for each channel in the runner's channel list that `notification.Carries` says can deliver it. A rolled-back change leaves no row; an encoding or insert failure fails the callback's transaction and rolls the change back. Production wires the list `email`, `webhook`, `verification` and a wake function that calls the outbox worker's `Wake` once the worker exists; the SLA sweep uses the same runner. (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/domain/notification/channels.go#Carries) (src: backend/internal/domain/notification/codec.go#EncodeEvent) (src: backend/cmd/server/outbox_wiring.go#outboxChannels) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange)
9. A transaction is run again only when Postgres aborted it with `40P01` or `40001`; the error is matched by SQLSTATE code, never by message, and wrapped errors are unwrapped to find it (`errors.As`). The ticket runner's commit error of rule 4 is wrapped, so a COMMIT that Postgres itself refuses with one of those codes is run again too; no test pins that last sentence. (src: backend/internal/database/dbretry/dbretry.go#IsRetryable) (test: backend/internal/database/dbretry/dbretry_test.go#TestIsRetryable) (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesOnlyDeadlockAndSerializationFailure)
10. A retried write runs at most 3 times in all (`dbretry.Attempts`), with a pause of 10 ms plus a random 0 to 40 ms between attempts (`dbretry.Pause`); the third retryable failure in a row is returned to the caller, and a context that ends during the pause stops the retries and returns the context's error, not the deadlock. A `nil` pause argument means `Pause`; only `userstore.Store.lifecycleWrite` ever passes another (rule 12). (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/database/dbretry/dbretry.go#Pause) (src: backend/internal/database/dbretry/dbretry.go#Attempts) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_Attempts) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_ACancelledContextStopsTheRetries)
11. Each attempt gets a new event collector, so a retry announces only what the committing attempt raised; a callback must reset any state it captured from outside at its top, because it can run more than once. The ticket service does so for the routing choice of a create, the link a duplicate-resolve found, the already-closed flag, a reply's locked row, a guest token, and the copy day units of rule 6. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ADeadlockRetryAnnouncesOnlyTheAttemptThatCommitted) (test: backend/internal/domain/ticket/closure_rerun_test.go#TestCreate_RetryDoesNotKeepTheRoutingOfTheRolledBackAttempt) (test: backend/internal/domain/ticket/closure_rerun_test.go#TestAddReply_RetryDoesNotKeepTheLockedRowOfTheRolledBackAttempt) (spec: DESIGN.md, section "How it works")
12. The retry rule wraps exactly fourteen call sites. `dbretry.Do` has four callers in non-test code (counted by grep): the ticket runner, the user store's guarded writes, the API-key insert and `database.InTxRetry`, which is `database.InTx` run under `dbretry.Do` and carries the other eleven. The fourteen are the CSV import (`userstore.Store.ImportUsers`), the ticket runner (`txrunner.Runner.InTx`), the connection runner (`connectionstore.Runner.InTx`), the user store's guarded writes (`userstore.Store.lifecycleWrite`), password-reset redemption (`passwordresetstore.Store.Redeem`), the outbox split (`outboxstore.Store.Split`), and the custom-field (`customfieldstore.Store.inTx`), email-template (`emailtemplatestore.Store.Save`), site-icon (`siteiconstore.Store.inTx`), category/type/item (`categorystore.Store.inTx`), group (`groupstore.Store.inTx`) and admin-settings (`adminstore.Store.inTx`, used by the SAML service-provider pair write `SetSAMLSPPair`) stores, the auth store's audited OAuth-client and webhook writes (`authstore.Store.inTx`), and the API-key insert (`authstore.Store.createAPIKey`), one statement that is run again when Postgres kills it. `lifecycleWrite` passes `Store.retryPause`, which is nil in production and is a test hook; every other caller passes nil. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/connectionstore/runner.go#Runner.InTx) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.inTx) (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.Save) (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.inTx) (src: backend/internal/database/categorystore/audit.go#Store.inTx) (src: backend/internal/database/groupstore/txn.go#Store.inTx) (src: backend/internal/database/adminstore/adminstore.go#Store.inTx) (src: backend/internal/database/authstore/authstore.go#Store.inTx) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)
13. Thirteen transactions are not retried (counted by grep over `BeginTx` and `database.InTx` in non-test code, leaving out the retried ones of rule 12), so a deadlock in them is returned at once. Nine open on `database.InTx`: first-run setup (`setupstore.Store.Run`), a passkey created from a signed-in session (`webauthnstore.Store.CreateFromSession`), the session MFA write (`userstore.Store.SetSessionMFA`), account creation that releases a deleted address (`userstore.Store.CreateReleasingDeleted`), the administrator's domain exemption with its audit entry (`userstore.Store.SetDomainExemption`), the binding of an OIDC subject to an existing account, which first retires a deleted account that holds the subject in the same transaction (`userstore.Store.AdoptOIDCSubject`), the owner's own passkey removal (`userstore.Store.RemoveOwnPasskey`), the ending of restricted sessions (`userstore.Store.EndRestrictedSessions`) and the session-id rotation (`sessionstore.Store.Rotate`). Four open `BeginTx` themselves (counted separately from the nine): the reply-search DDL (`replyindex.Preparer.applyDDL`), the console `unlock` command (`cmd/server/unlock.go#unlock`), and the secrets-at-rest start check (`atreststore.open`) and secrets commands (`atreststore.begin`, used by adopt, unseal and rotate), which each take the transaction-scoped advisory lock `lockKey` first (the commands also refuse while another server connection is open). The reply-search DDL has a loop of its own: `EnsureSchema` runs `applyDDL` with a short `lock_timeout` and tries again only on `55P03` (lock not available), up to its configured attempts, with a pause between. First-run setup writes, after taking the advisory lock `LockFirstRunSetup` and finding no user: the first category when none exists, the three settings the setup screen writes (`KeyUpdateCheckEnabled`, `KeyPostUpgrade130Seen`, `KeyMCPConnectionsEnabled`), `KeyTicketCCEnabled` and `KeyGuestCCEnabled` when `CCSwitches` is set, and the administrator; a failure writes nothing. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption) (src: backend/internal/database/userstore/userstore.go#Store.AdoptOIDCSubject) (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (src: backend/internal/database/replyindex/replyindex.go#Preparer.applyDDL) (src: backend/internal/database/replyindex/replyindex.go#Preparer.EnsureSchema) (src: backend/internal/database/atreststore/open.go#open) (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/queries/setup.sql:1) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_AdoptingRetiresADeletedHoldersSubject) (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin) (test: backend/internal/database/atreststore/open_test.go#TestOpen_ConcurrentFirstStartsWriteOneCanary) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected)
14. Fourteen audit writes of the web and service layers are deliberately not in their change's transaction. Each commits the change first, then writes its entry on a context detached with `context.WithoutCancel` (`Server.writeAudit` and the password-reset writer detach inside the helper, or in the caller), and a failed write is logged and swallowed, so the caller does not see the change as failed. Verified by grep of non-test code, the writers and their callers are (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit):
    - `user.Service.writeAuditEntry` (this helper does not detach; each caller does), nine callers: `releaseAudit` (`email_released` and `replaced_deleted_user`, called by `CreateByAdmin`, twice by `upsertOIDCOnce` and once by `upsertSAMLOnce`), `writeLinkAudit` (`saml_linked`, `saml_relinked`, `oidc_linked` or `oidc_relinked`, the first single sign-on link or relink of an account), `ConfirmSAMLRelink` (`saml_relinked`, after an administrator proved the password), `writeRelinkPromptAudit` (`saml_relink_prompted`), `ClearSSOBinding` (`sso_binding_cleared`, written only when a subject was cleared), `ResetMFA`, `AdminRemovePasskey`, `RecordPasskeyCloneSuspected` (a signal from a passkey sign-in, not a change) and `AdminResetPassword`. Every audit entry the user service writes goes through this helper, and `SetDomainExemption`'s entry is written by the store in the change's transaction (rule 15).
    - `Server.writeAudit`, four callers: `auditAPIKey` (an API key issued by an administrator, and a key revoked by an administrator or by its own owner), `auditMaskChange`, `handleTestEmailTemplate` and `handleRevokeMySessions`.
    - `passwordreset.Service.writeAudit`, one caller: `Service.Reset`, after `Redeem` has committed (`password_reset_by_email`).

    Two more writes are best-effort and outside any transaction, and differ from the fourteen. The `reset-factors` console command writes its `mfa_reset` entry after `ClearFactors` has committed, logs a failure with `slog.Error` and swallows it, and does not detach its context (a command has no client to hang up). `Server.writeAuditInBackground` writes the `login_throttled` entry of `countFailedSignIn` in a goroutine, on a context detached with `context.WithoutCancel` and bounded by `backgroundWriteTimeout` (10 seconds), when the failed password is the one that spends the sign-in window and the address belongs to an account; a failure is logged and swallowed. The other audited writes differ: a ticket change writes its entry through the callback's audit store (rule 7), and the writes listed in rule 15 write theirs in their own transaction. (src: backend/internal/domain/user/service.go#Service.releaseAudit) (src: backend/internal/domain/user/federation.go#Service.writeLinkAudit) (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (src: backend/internal/domain/user/federation.go#Service.writeRelinkPromptAudit) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/internal/domain/user/service.go#Service.ResetMFA) (src: backend/internal/domain/user/service.go#Service.AdminRemovePasskey) (src: backend/internal/domain/user/service.go#Service.RecordPasskeyCloneSuspected) (src: backend/internal/domain/user/service.go#Service.AdminResetPassword) (src: backend/internal/server/handler_admin_credentials.go#Server.auditAPIKey) (src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange) (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/server/handler_auth.go#Server.writeAuditInBackground) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (spec: DESIGN.md, section "Credential Scopes") (spec: DESIGN.md, section "Passkeys (WebAuthn)") (test: backend/internal/domain/user/audit_test.go#TestResetMFA_AuditWriteFailureDoesNotFailTheReset) (test: backend/internal/server/handler_apikey_audit_detached_test.go#TestAPIKeyAudit_IsWrittenEvenIfTheRequestWasCancelled) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ALostAuditEntryDoesNotUndoTheReset) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_TheAuditEntryIsWrittenEvenIfTheCallerHungUp) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent)
15. These writes put their audit entry in the same transaction as the change, so an entry that cannot be written undoes the change: the OAuth-client and webhook writes of `authstore` (`writeEntry`, on the `inTx` transaction; the client create and the secret rotation first take the asking account's row, rule 21), custom-field definitions, email-template saves, the site icon (`Replace`, `Update`, `Delete`), the SAML service-provider pair (`SetSAMLSPPair`), the connection runner's token and connection writes, the secrets-at-rest commands (`atreststore.record`), and the archive, restore and delete of a category, type, item or group, and the administrator's allowed-domain exemption (`user.domain_exemption_changed`, written by `userstore.Store.SetDomainExemption` on the same transaction as the flag, so an entry the database refuses undoes it; a value the account already holds writes nothing). For the CTI nodes and groups the row is locked `FOR UPDATE` first, the entry (`<entity>_archived`, `<entity>_restored`, `<entity>_deleted`) is written only when `active` changed or the row is deleted, a delete that is refused writes nothing, and the lock makes two concurrent archives write one entry; a group delete counts the tickets after taking the lock. (src: backend/internal/database/authstore/authstore.go#writeEntry) (src: backend/internal/database/categorystore/audit.go#activeChange) (src: backend/internal/database/categorystore/audit.go#deletedEntry) (src: backend/internal/database/groupstore/groupstore.go#Store.Update) (src: backend/internal/database/groupstore/groupstore.go#Store.Delete) (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair) (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Replace) (src: backend/internal/database/atreststore/ops.go#record) (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)") (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetDomainExemption_RolledBackWithItsEntry) (test: backend/internal/database/authstore_audit_tx_test.go#TestOAuthClientAudit_RolledBackWithTheChange) (test: backend/internal/database/cti_audit_test.go#TestCTIAudit_RolledBackWithTheChange) (test: backend/internal/database/cti_audit_test.go#TestCTIArchive_ARaceWritesOneEntry) (test: backend/internal/database/group_archive_test.go#TestGroupAudit_RolledBackWithTheChange) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_ARaceWritesOneEntry)
16. An account change that ends what the account holds runs as `userstore.Store.lifecycleWrite`: one transaction, retried as rule 12 says, of up to four steps (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite). (1) The guarded statement. For an owner's password change, the statement is preceded under the same account lock by `passwordChangeMayWrite`: the hash and security epoch the caller proved must still be current, and the caller's session must still be a live, unrestricted row of the account whose proof the account still holds (`CallerMayAddPasskey`) (src: backend/internal/database/userstore/userstore.go#passwordChangeMayWrite). These refusals are errors (`user.ErrCurrentPasswordChanged`, `user.ErrSessionStale`), not "not applied". For a role change that applied, the statement is followed in the same transaction by the `user.role_changed` entry (`Store.writeRoleChanged`): before and after role, and `cc_grants_widened` or `cc_grants_narrowed`, the count of the account's copy rows with a staff grant when the role crosses the staff line (staff and administrator are on it, requester is not), and `domain_exempt` true before and false after when the account held the administrator's domain exemption (the statement always sets the flag false, because only an administrator can hold it, so the demotion needs no second entry); counts and flags only, no address. A returned row means it applied. No row (database/sql's `ErrNoRows`) is a refusal: the transaction ends having written nothing, and the caller gets "not applied" with no error. (2) The key sweep, when the caller passes one. (3) The connection sweep, `DeleteUserConnections`, which the caller may replace with a no-op. (4) The `api_keys_revoked` entry when steps 1 and 2 deleted keys, and the `connections_revoked` entry when steps 1 and 3 deleted connections. Both entries are written inside the transaction, so an entry that cannot be written undoes the change. The production callers are:

| Caller | Step 2: key sweep | Step 3: connection sweep |
|---|---|---|
| account disable (`DisableUnlessLastAdmin`) | every API key | always |
| account soft delete (`SoftDeleteUnlessLastAdmin`) | every API key | always |
| role change (`SetRoleUnlessLastAdmin`) | keys whose scopes the new role does not keep (`RevokeAPIKeysOutsideScopes`) | only when the role changed |
| administrator password reset (`AdminSetPassword`) | every API key, only when "also revoke API keys" is set | always |
| owner's password change (`SetPasswordHash`) | none | only when "also disconnect connected apps" is set |
| factor clearing (`ClearFactors`: the MFA reset, the `reset-factors` command and the `unlock` command) | none | always; the same statement also clears the TOTP failure count and lock (S-34) |
| console unlock (`Unlock`) | none | always |
| administrator removes a passkey (`RemovePasskey`, end connections) | none | always |

    The owner's own passkey removal is `userstore.Store.RemoveOwnPasskey`: one transaction (`database.InTx`, not retried) that takes the account row under the factor-write lock, deletes the credential, decides which sessions go by what each one proved, writes `passkey_removed` (and `sessions_revoked_by_owner` when the sign-out-others box is set) and disconnects the apps only when the apps box is set. It is not a lifecycle write, so it writes no `api_keys_revoked` entry. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) Redeeming an emailed reset link (`passwordresetstore.Store.Redeem`) is a separate retried transaction with a similar shape: it sweeps the account's connections and no API keys, writes `connections_revoked` with no actor, and when the statement returns no row (the link is spent or otherwise refused) the transaction still commits, so the spend stands, and `Redeem` returns `passwordreset.ErrTokenInvalid`. (src: backend/internal/database/userstore/userstore.go#Store.SetPasswordHash) (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (src: backend/internal/database/userstore/factor_change.go#Store.RemovePasskey) (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_AuditFailureUndoesTheChange) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestKeyRevocation_AuditIsInTheSameTransaction) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_WritesOneEntryWithBeforeAndAfter) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_CountsWidenedAndNarrowed) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetUserRoleUnlessLastAdmin_DemotionClearsExemption) (test: backend/internal/database/userstore/factors_test.go#TestClearFactors)
17. The console `unlock` command is the one console exception. It begins its own transaction (`sqlDB.BeginTx`), builds its stores on that transaction's Queries with `userstore.New`, which sets no database handle, and writes its `account_unlock` entry in the same transaction, so an unlock with no record is refused (DESIGN says so; the test below injects an audit failure and asserts that the account, the sessions and the printed output are as they were). The command itself is not retried. Its `ClearFactors` and `Unlock` calls still pass through `lifecycleWrite`'s `dbretry.Do`, but with no database handle `database.InTx` runs each attempt directly on the command's transaction. After a deadlock the second attempt therefore runs in a transaction Postgres has already aborted: Postgres refuses every further statement of an aborted transaction, so the operator reads that error, not the deadlock (`authstore.Store.createAPIKey` records the same consequence for a `Queries` bound to a caller's transaction); no test pins that consequence. The sibling `reset-factors` command builds its store with `userstore.NewWithDB`, so its factor clearing is retried like the web path. (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/database/userstore/userstore.go#New) (spec: DESIGN.md, section "How it works") (spec: DESIGN.md, section "Passkeys (WebAuthn)") (test: backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing)
18. Every transaction runs at the server's default isolation (`BeginTx` with nil options, which is Postgres's `READ COMMITTED` unless the database is configured otherwise); the only other level in use is `database.InSnapshot`, a read-only `REPEATABLE READ` transaction that the KPI report read goes through (`ticketstore` `kpi.go`) and that never commits. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/tx.go#InSnapshot) (test: backend/internal/database/tx_snapshot_test.go#TestInSnapshot)
19. A lifecycle write reads the row it changes inside its transaction with `GetByIDForUpdate`, because `Update` rewrites every column and a copy read before the transaction would lose a concurrent update. `AddCCs` and a requester's follow-up create lock their ticket the same way. (src: backend/internal/domain/ticket/store.go#Store.GetByIDForUpdate) (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs)
20. Two tickets are locked in one fixed order, the id whose 16 bytes compare smaller first (`bytes.Compare` on the UUID bytes), so opposite-direction calls on one pair queue instead of deadlocking. `AddLink`, `RemoveLink` and `ResolveAsDuplicate` all do it through `lockLinkPair`. (src: backend/internal/domain/ticket/service.go#lockLinkPair) (src: backend/internal/domain/ticket/service.go#Service.ResolveAsDuplicate) (test: backend/internal/database/resolve_as_duplicate_deadlock_test.go#TestResolveAsDuplicate_OppositeDirectionsDoNotDeadlock) (test: backend/internal/database/add_link_deadlock_test.go#TestAddLink_RacesResolveAsDuplicateWithoutDeadlocking)
21. Account writes take the `users` row before any credential row: every factor write takes the account row with `LockUserForFactorWrite` (and reports whether the session's security epoch is still current) before it touches TOTP or passkey rows, the same order `ClearFactors` uses. A write that adds a way to act as the account, an OAuth client create or a client secret rotation, takes the same row `FOR SHARE` first (`database.LockForCredentialWrite`, query `LockUserForCredentialWrite`) and refuses when the acting session's security epoch has moved on. (src: backend/internal/database/tx.go#LockForFactorWrite) (src: backend/internal/database/tx.go#LockForCredentialWrite) (src: backend/queries/users.sql:691) (src: backend/queries/users.sql:718) (test: backend/internal/database/userstore/factor_epoch_race_test.go#TestFactorWrite_QueuedBehindAnMFAResetWritesNothing)
22. The three guarded last-administrator statements (`DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`) lock every active administrator row (role `admin`, not deleted, not disabled), `FOR UPDATE` over the whole set, before they write the target row. The lock is taken in `ORDER BY id` order, so two of these statements cannot deadlock each other. Each counts and writes in one statement, so two removals cannot both pass the "is there another administrator" check. (src: backend/internal/database/userstore/userstore.go#Store.DisableUnlessLastAdmin) (src: backend/queries/users.sql:312) (src: backend/queries/users.sql:416) (src: backend/queries/users.sql:453) (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
23. An MCP token or code spend locks the connection (`oauth_grants`) row first, with `FOR NO KEY UPDATE` (not `FOR UPDATE`), then the code or token row. That is the order in which a connection delete cascades. `NO KEY UPDATE` excludes a delete and another spend but not the key-share lock a token insert takes on the connection; the query comment says why. The connection runner retries a spend that still loses a lock cycle. (src: backend/queries/oauth_connections.sql:123) (src: backend/queries/oauth_connections.sql:157) (src: backend/internal/database/connectionstore/runner.go#Runner.InTx)
24. Every email-template save takes two transaction-scoped advisory locks, `pg_advisory_xact_lock` on a hash of the fixed name `*all saves*` and then on the template's own name (`LockEmailTemplateName`), and only then reads the template's row `FOR UPDATE` and every stored row, so template saves are serialised (the joined size of a body depends on the shared header and footer) and cannot deadlock; the name is locked because a row lock holds nothing when no row exists yet. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.Save) (src: backend/queries/email_templates.sql:11) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestSave_SavesOfDifferentNamesAreSerialisedAndSeeEachOthersRows) (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestUpdate_TwoFirstSavesOfOneNameAreSerialisedToo)
25. A store built without a database handle (the integration harness) runs its "transaction" on the Queries it was given, inside the test's own transaction; it does not exercise commit, rollback or locks between two connections. The harness's ticket runner (`testutil.JoiningTxRunner`) neither begins nor commits and writes no outbox rows: it hands each raised event to a sink dispatcher after the callback succeeds, and an error from the sink fails the change. `outboxstore.Store.Split` is the exception that refuses a store with no handle. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitWithoutADatabaseHandleRefuses)
26. Nothing called inside a transaction may ask for a connection of the pool the transaction came from. Each such call holds one connection while it waits for another, so as many of them at once as the pool has connections wait for each other for ever, and every other request with them. A callback reads through the stores it is given. What the ticket service must read or spend outside its transaction while that is open (the SLA switch, the closed-reopen policy, the copy limits and budgets, the accounts, the guest switches, a copied staff member's scope and the allowed email domains) runs on a second pool of 2 connections, which `run` opens for it (`openTicketLookups` in `cmd/server/ticket_lookups.go`, `server.WithTicketLookups`). Nothing that holds one of those 2 waits for the first pool or for a ticket's row. They are still read after the row lock, and a budget spent there still outlives a rollback. `TestTicketTransactions_NeverWaitForTheirOwnPool` runs each of these operations on a pool of one connection. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/handler_ccs.go#Server.ccDeps) (src: backend/internal/domain/ticket/store.go#Atomic)
27. The secrets writes lock the `secret_key_check` row before any stored secret. A sealed write (`database.SealSecret`) takes it `FOR SHARE` in the transaction that writes the value, before it locks that secret's own row; `FOR SHARE`, not `FOR KEY SHARE`, because a key change updates `key_id`. The start's open, rotation, adoption and unseal take it `FOR UPDATE` (`GetSecretKeyCheckForUpdate`, `lockCheck`) before they list or read any stored value. So a save in flight finishes before a rotation lists the values, and a save that starts during a rotation waits for it. The order is the check row, then the secret's row. (src: backend/queries/secret_key_check.sql:14) (new in this change, in `backend/internal/database/seal.go`, symbol `SealSecret`) (src: backend/internal/database/atreststore/rotate.go#rotate) (src: backend/internal/database/atreststore/unseal.go#unseal) (new in this change, in `backend/internal/database/sealed_write_test.go`, symbol `TestSealedWrite_RotateWaitsForASaveInFlight`)

## Edge cases

1. A deadlock on the first attempt and success on the second: the caller sees success and one set of writes. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_SucceedsOnTheSecondOrThirdAttempt)
2. Three deadlocks in a row: the third `40P01` is returned; REST's `handleError` has no branch for it and answers `500 internal_error` ("an internal error occurred"), and MCP answers "<operation> failed". (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesADeadlockUpToThreeAttemptsThenReturnsIt) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal)
3. A unique violation (`23505`) or an error that is not a database error: not retried; returned after one attempt. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesOnlyDeadlockAndSerializationFailure)
4. The request's context is cancelled after a deadlock: no further attempt is made and the context's error is returned. (test: backend/internal/database/txrunner/retry_test.go#TestInTx_ACancelledContextStopsTheRetries)
5. A callback raises nothing: no outbox row is written and the worker is not woken. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_NothingRaisedWritesNothing)
6. A `PATCH /tickets/{id}` whose later step is refused (the test changes the status, then refuses the assignment): the earlier steps roll back and nothing is announced. (test: backend/internal/domain/ticket/one_event_test.go#TestUpdate_AFailingStepRollsBackTheWholePatchAndAnnouncesNothing)
7. The audit insert of an account disable fails: the account, its keys and its connections are left as they were and the caller is told it failed. (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_AuditFailureUndoesTheChange)
8. A guarded account write meets two deadlocks in a row with an assignment: it succeeds on the third attempt. (test: backend/internal/database/userstore/deadlock_retry_test.go#TestGuardedWrite_SurvivesTwoDeadlocks)
9. The administrator who reset a factor disconnects before the audit write: the reset stands and the entry is still written. (test: backend/internal/server/handler_admin_users_audit_test.go#TestResetMFA_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected)
10. Each ticket operation opens exactly one transaction (the positive control for the rollback tests). (test: backend/internal/domain/ticket/service_atomic_test.go#TestOperations_CommitOnce)
11. The COMMIT fails after the callback succeeded (the test cancels the context to cause it): the error carries `ticket.ErrCommitUnknown`, and the change, its audit entry and its outbox rows may or may not be saved. (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown)
12. A create or an add of copies whose COMMIT outcome is unknown: the error is returned as it is and the address's day unit stays spent; a create that fails before the commit gives it back. (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnknownCommitKeepsTheDaySpent) (test: backend/internal/domain/ticket/cc_create_test.go#TestCreate_UnknownCommitKeepsTheDaySpent) (test: backend/internal/domain/ticket/cc_create_test.go#TestCreate_UncommittedCreateGivesBackTheDay)
13. A role change that sets the role the account already holds writes no `user.role_changed` entry; the connection sweep is skipped as well, because `changed` is false. (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_SameRoleWritesNoEntry)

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
        else COMMIT refused for another reason
            PG-->>D: return ErrCommitUnknown wrapping the error
        else other error
            PG-->>D: return the error
        end
    end
    R-->>R: wake the outbox worker if rows were written
    R-->>S: nil or error
```

One composite ticket write through the production runner, with the deadlock retry and the
unknown-outcome error.
(src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)
(src: backend/internal/database/dbretry/dbretry.go#Do)

## Interfaces

### REST

Not applicable as a route: this note describes a mechanism under every write route. The one
answer it adds is `500` with code `outcome_unknown` (rule 5); the envelope is in
[[errors-and-envelope]].

### MCP tools

Not applicable as a tool: MCP tools call the same services and so the same runners. A tool
whose change ended with an unknown outcome answers the sentence of rule 5.

### UI

Not applicable: no page shows transactions.

## Configuration

None. The attempt count (3) and the pause (10 to 50 ms) are constants, not settings.
(src: backend/internal/database/dbretry/dbretry.go#Attempts)

## Events and audit

- Events: the runner writes the change's events to the outbox; see [[events-and-outbox]].
- Audit: the lifecycle write adds `api_keys_revoked` (with `keys_revoked` and
  `key_revocation_reason`), `connections_revoked` and, for a role change, `user.role_changed`
  entries in its transaction. A CTI node or group change adds `<entity>_archived`,
  `<entity>_restored` or `<entity>_deleted`. Setting the allowed-domain exemption adds
  `user.domain_exemption_changed` in its transaction (rule 15). The account entries of rule 14,
  among them the single sign-on link, relink and binding entries, are written after the change.
  The full catalogue of audit actions is in [[audit]].

## Security notes

- An audit entry committed apart from its change is not an audit trail, so ticket, OAuth-client,
  webhook, custom-field, email-template, SAML-pair, site-icon, CTI, group and connection changes
  write their entries in the same transaction. API-key issue and revoke do not (rule 14). See
  [[adr-0003-atomic-takes-audit-store]].
- The detached best-effort writes in rule 14 are the recorded exception; a caller who hangs
  up cannot suppress the entry, because the write uses a context that is not cancelled with
  the request. See [[adr-0005-account-audit-best-effort]].
- A COMMIT whose outcome is unknown is never answered as a plain failure that invites a repeat:
  the answer says the change may have been saved, and the budgets taken for the attempt are kept
  (rule 6). The cause is logged, not shown.
- Lock orders exist to stop deadlocks that would answer an ordinary action with
  `500 internal_error`; a third deadlock in a row is treated as a lock-order bug and is
  returned, not hidden. The last-administrator guard's locks are in
  [[adr-0029-last-admin-credential-guard]].

## Tests that pin it

- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_PassesBothStores`: both stores share the transaction.
- `backend/internal/database/txrunner/retry_test.go#TestInTx_SerializationFailureThenSuccess`: `40001` is retried like `40P01`.
- `backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange`: the outbox rows commit with the change, and the worker is woken.
- `backend/internal/database/userstore/guarded_write_attempts_test.go#TestLifecycleWrite_Attempts`: the user store follows the same attempt count.
- `backend/internal/database/reopen_test.go#TestReopen_EachFailingStepRollsEverythingBack`: rollback on real rows.
- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown`: a failed COMMIT carries `ErrCommitUnknown`.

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
- [x] Architecture: one transaction per composite write, retry rule, unknown-outcome answer, lock orders, exceptions

## Open questions

> [!question] DESIGN.md, "Ticket Events: One Change, One Event", "How it works", step 2, says in full: "**Not covered, on purpose:** the `unlock` command, which is run by
> hand and shows its error to the person running it, and a single
> autocommit statement, which is not wrapped and returns the error if it is
> aborted (the three guarded last-administrator statements are the one
> exception, because the deadlock was measured there)." The code retries more than those three statements and the unlock command's
> calls run under the retry too. `authstore.Store.createAPIKey` wraps one statement in `dbretry.Do` under this comment, quoted in full: "One statement, run again when Postgres kills it to break a lock cycle (dbretry has the rules). The lock order is at CreateAPIKey in queries/auth.sql: no route is known to close a cycle with it, so this is insurance, and TestCreateAPIKeyFromSession_SurvivesADeadlock stages the cycle it insures against. A killed statement wrote nothing, so the next attempt starts clean. On a q bound to the caller's transaction, a kill has aborted that transaction and the next attempt fails with it, as it would have without the retry." Rule 12 lists every call site; rule 17 describes the unlock command.
