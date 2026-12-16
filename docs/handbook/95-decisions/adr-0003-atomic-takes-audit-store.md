---
title: "ADR-0003: ticket.Atomic hands its transaction both a Store and an audit.Store"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/domain/audit/audit.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [ADR-0003, Atomic takes audit store]
---
# ADR-0003: ticket.Atomic hands its transaction both a Store and an audit.Store

- **Decision status:** Proposed
- **Date:** 2026-09-12 (the decision first appears in source in commit a00efa84, "fix: make the composite ticket writes atomic (#86)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded (the code comment gives the reason; no owner ruling is cited)

## Context

A composite ticket operation writes several tables: the ticket row, its status history and its audit entry. Before #86 those were independent statements. The history and audit writes discarded their errors, so a failure part way through left the database half-applied, and the audit trail could lose entries with no trace. (src: backend/internal/domain/ticket/store.go#Atomic)

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Decision

The ticket domain runs each composite change in one transaction through `ticket.Atomic`. Its `InTx` callback receives a ticket `Store`, an `audit.Store` bound to the same transaction, and the change's notification collector. Atomicity has to span the ticket store and the audit store, because an audit entry committed apart from the change it describes is not an audit trail. (src: backend/internal/domain/ticket/store.go#Atomic)

The CLAUDE.md wording is "takes both a Store and an audit.Store". Precisely, `Atomic` has one method, `InTx`, and its callback takes the two stores. The notification collector is a third argument, which the CLAUDE.md wording leaves out. This ADR records the callback shape as it is.

## Consequences

- The composite ticket operations are written through `InTx`, and a failure at any step rolls back all of them. `TestOperations_CommitOnce` runs seven of them and asserts one transaction each. Tests fail one write at a time and assert the rollback. The note does not claim that every ticket write is covered; no test enumerates them all.
- Three comments inside the ticket `Store` interface (on the follower methods, the SLA re-match methods and `StampSLACrossings`) say that `InTx` or `ticket.Atomic` "hands out only" a `Store` and an `audit.Store`, or only a `Store` (the follower comment). The `Atomic` doc comment itself does not say it. It follows that an audit write outside the change's transaction has to be made deliberately. That inference is this note's reading, not the comments' words.
- The notification collector travels with the same transaction, so events are written to the outbox in the change's commit, or not at all. A separate "announcing" `InTx` was considered and rejected: "a producer would have had two ways in, and one of them would not announce". (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
- The copy-recipient writes added in 1.3.0 (#737) follow the same shape: `InsertCC`, `UpsertCC`, `DeleteCC`, the opt-out writes, `LinkCC` and the copy link token writes are methods of the ticket `Store`, so a copy add commits in one transaction with its audit entries and its event. The `Store` comment gives the reason: an add is one transaction with its audit entries. (src: backend/internal/domain/ticket/store.go#Store.InsertCC) (src: backend/internal/domain/ticket/store.go#Store.UpsertCC)
- The Idempotency-Key claim of a ticket create or a reply (1.3.0) follows the same shape. `Store.ClaimIdempotencyKey` is a method of the ticket `Store`, and `Service.create` and `Service.addReply` call it as the first write inside `InTx`, so the claim commits with the ticket or the reply, or not at all. A key that is already taken answers `ErrIdempotencyKeyTaken` before a tracking number is drawn, a copy is planned or a lock is taken, and a change that fails after the claim takes the claim with it. The key is remembered at least `IdempotencyKeyTTL`, 24 hours. (src: backend/internal/domain/ticket/store.go#Store.ClaimIdempotencyKey) (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (test: backend/internal/database/idempotency_atomic_test.go#TestCreate_AFailureAfterTheClaimTakesTheClaimWithIt) (test: backend/internal/database/idempotency_atomic_test.go#TestAddReplyClaimed_AFailureAfterTheClaimTakesTheClaimWithIt)
- Lock-cycle and serialisation retries happen inside the runner, so a callback can run more than once. The runner retries only when Postgres reports deadlock (40P01) or a serialisation failure (40001), up to 3 attempts in all, pausing 10 to 50 ms between them, and it builds a fresh notification collector for every attempt. A callback must not have side effects outside the transaction and must reset any per-attempt state it captures. (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/database/dbretry/dbretry.go#IsRetryable) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)
- A failed COMMIT is reported as "outcome unknown". The runner wraps `ticket.ErrCommitUnknown` into the error because the commit may have reached the server although the client saw an error, and the retry loop retries it only if the wrapped database error is itself 40P01 or 40001, which means the transaction was aborted. The HTTP layer answers it as a 500 with the code `outcome_unknown` and the words "the change may have been saved; check before trying again", not as `internal_error`, so a client does not repeat the change blindly. A caller that took a rate-limit reservation for the attempt must not give it back on this error. (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown)
- The outbox rows are written by `Runner.enqueue` on the transaction's own connection, one row per channel that carries each event the change raised, just before the commit. After a commit that wrote rows the runner calls the wake function, so an in-process worker need not wait for its next poll. (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue)
- `testutil.JoiningTxRunner` does not commit or roll back, so the HTTP tests that use it do not exercise rollback. The rollback tests use the database-level tests listed below.

## Code that enforces it

- The interface: `ticket.Atomic` with `InTx(ctx, fn func(Store, audit.Store, *notification.Changes) error) error`. (src: backend/internal/domain/ticket/store.go#Atomic)
- The production implementation: `txrunner.Runner.InTx` binds both stores to one `sql.Tx`, writes the outbox rows before commit, retries on Postgres lock conflicts and wraps `ErrCommitUnknown` into a failed commit. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- The test implementation: `testutil.JoiningTxRunner` runs the callback against the caller's transaction. (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx)
- The audit store interface: `audit.Store`. (src: backend/internal/domain/audit/audit.go#Store)

## Tests that pin it

- `backend/internal/domain/ticket/service_atomic_test.go#TestCreate_AuditFailureRollsBackTheTicket`: a failed audit write rolls back the ticket row.
- `backend/internal/domain/ticket/service_atomic_test.go#TestUpdateStatus_AuditFailureLeavesTheStatusAlone`: a failed audit write leaves the status unchanged.
- `backend/internal/domain/ticket/service_atomic_test.go#TestResolve_AuditFailureLeavesTheTicketOpen`: a failed audit write leaves the ticket open.
- `backend/internal/domain/ticket/service_atomic_test.go#TestOperations_CommitOnce`: each operation runs exactly one transaction, the positive control for the rollback tests.
- `backend/internal/database/change_priority_atomic_test.go#TestChangePriority_EachFailingStepRollsEverythingBack`: against real Postgres rows.
- `backend/internal/database/reply_audit_atomic_test.go#TestAddReply_AuditFailureRollsTheReplyBackOnRealRows`: against real Postgres rows.
- `backend/internal/database/reopen_test.go#TestReopen_EachFailingStepRollsEverythingBack`: against real Postgres rows.
- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown`: a failed COMMIT comes back wrapping `ticket.ErrCommitUnknown`.
- `backend/internal/database/idempotency_atomic_test.go#TestCreate_AFailureAfterTheClaimTakesTheClaimWithIt`: against real Postgres rows, a create that fails after the claim leaves no claim behind.

## Do not "fix"

Do not write the audit entry with a store that is not the callback's `audit.Store`, and do not give a producer a second way to write outside `InTx`. Do not drop the `audit.Store` argument from the callback to make a signature shorter. An entry committed apart from its change is the thing this decision exists to prevent.

## What would reverse it

A decision that audit writes may be committed on their own, with a reconciliation job, would reverse it. That is a new ADR, and it would have to say how the trail is kept whole when the change rolls back and the audit entry does not.

## Sources

- (src: backend/internal/domain/ticket/store.go#Atomic)
- (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx)
- (src: backend/internal/domain/audit/audit.go#Store)
- (test: backend/internal/domain/ticket/service_atomic_test.go#TestCreate_AuditFailureRollsBackTheTicket)
- (test: backend/internal/database/change_priority_atomic_test.go#TestChangePriority_EachFailingStepRollsEverythingBack)
- (test: backend/internal/database/reopen_test.go#TestReopen_EachFailingStepRollsEverythingBack)
- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
