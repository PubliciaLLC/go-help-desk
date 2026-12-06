---
title: "ADR-0003: ticket.Atomic hands its transaction both a Store and an audit.Store"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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

## Decision

The ticket domain runs each composite change in one transaction through `ticket.Atomic`. Its `InTx` callback receives a ticket `Store`, an `audit.Store` bound to the same transaction, and the change's notification collector. Atomicity has to span the ticket store and the audit store, because an audit entry committed apart from the change it describes is not an audit trail. (src: backend/internal/domain/ticket/store.go#Atomic)

The CLAUDE.md wording is "takes both a Store and an audit.Store". Precisely, `Atomic` has one method, `InTx`, and its callback takes the two stores. The notification collector is a third argument, which the CLAUDE.md wording leaves out. This ADR records the callback shape as it is.

## Consequences

- The composite ticket operations are written through `InTx`, and a failure at any step rolls back all of them. `TestOperations_CommitOnce` runs seven of them and asserts one transaction each. Tests fail one write at a time and assert the rollback. The note does not claim that every ticket write is covered; no test enumerates them all.
- Three comments inside the ticket `Store` interface (on the follower methods, the SLA re-match methods and `StampSLACrossings`) say that `InTx` or `ticket.Atomic` "hands out only" a `Store` and an `audit.Store`, or only a `Store` (the follower comment). The `Atomic` doc comment itself does not say it. It follows that an audit write outside the change's transaction has to be made deliberately. That inference is this note's reading, not the comments' words.
- The notification collector travels with the same transaction, so events are written to the outbox in the change's commit, or not at all. A separate "announcing" `InTx` was considered and rejected: "a producer would have had two ways in, and one of them would not announce". (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
- Lock-cycle and serialisation retries happen inside the runner, so a callback can run more than once. A callback must not have side effects outside the transaction.
- `testutil.JoiningTxRunner` does not commit or roll back, so the HTTP tests that use it do not exercise rollback. The rollback tests use the database-level tests listed below.

## Code that enforces it

- The interface: `ticket.Atomic` with `InTx(ctx, fn func(Store, audit.Store, *notification.Changes) error) error`. (src: backend/internal/domain/ticket/store.go#Atomic)
- The production implementation: `txrunner.Runner.InTx` binds both stores to one `sql.Tx`, writes the outbox rows before commit, and retries on Postgres lock conflicts. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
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
