---
title: "ADR-0024: One event per ticket per committed transaction, written to the outbox inside that transaction"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/domain/notification/notification.go
  - backend/internal/domain/notification/changes.go
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/server/notify/outbox.go
design_sections:
  - "Ticket Events: One Change, One Event"
  - "1. One event per ticket per committed transaction"
  - "3. The outbox write is inside the change's transaction"
  - "10. Rulings"
migrations:
  - "000031"
openapi_tags:
  - "Tickets"
aliases: [ADR-0024, one event per change, transactional outbox]
---
# ADR-0024: One event per ticket per committed transaction, written to the outbox inside that transaction

- **Decision status:** Proposed
- **Date:** 2026-10-14 for the owner's goal (DESIGN: "The goal, in Erik's words (2026-10-14)"); ruled 2026-10-15 for the in-transaction write (DESIGN, section "10. Rulings", item 1)
- **Decided by:** Erik, the owner (the DESIGN rulings)

## Context

A ticket change used to reach its listeners in pieces. Webhooks, requester email and staff email each decided from their own view of the change, and the outbox rows were written after the commit, on a context that could not be cancelled. A crash between the commit and the write lost the notification. The owner's goal was one event per change, carrying the whole change, delivered to every listener that matches it. (spec: DESIGN.md, section "Ticket Events: One Change, One Event"); the crash case is recorded in the transaction runner's comment (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)

## Decision

A transaction that changes a ticket raises one `notification.Event` for that ticket. The event lists every kind of change that happened in it, the field-level changes (each with its from and to), and the ticket as the transaction leaves it. A change that touches two tickets produces two events. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (src: backend/internal/domain/notification/notification.go#Event) (spec: DESIGN.md, section "1. One event per ticket per committed transaction")

The callback that `ticket.Atomic.InTx` passes to a change receives a collector as its third argument. The change raises its event into that collector. The transaction runner writes the event's outbox rows inside the same transaction, just before the commit. A rollback leaves no row, and a commit cannot leave a change unannounced. The collector is created again for each attempt, so a retried transaction announces only the attempt that committed. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)

Staff fan-out happens later, in the worker. The split of the parent row into one row per recipient is one transaction, and it deletes the parent first, so only the call that deletes it queues anything. (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")

## Alternatives rejected

- A second way into the transaction that does not announce. Producers would have two paths, and one of them would not announce. The `Atomic` interface comment records it as rejected. (src: backend/internal/domain/ticket/store.go#Atomic)
- Dispatching after the commit on a detached context. That path is kept for two events that are not ticket changes, the guest link resend and the signup verification, because they have no transaction to join. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch)
- Mailing the staff found so far when a staff lookup fails. A retry after a partial send would mail people twice, and mailing the found ones would lose the rest. The row is retried with nothing queued.

## Consequences

- A rollback announces nothing, so a failed change never produces a webhook or an email.
- An event may be large, because it carries the whole change. Each reader decides from it what it is told.
- A failed lookup holds back every mail of the change, the requester's included. DESIGN accepts this. The row is tried eight times over about an hour and then marked failed, and the log says "staff email: could not work out who to notify". (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
- A change to two tickets is two events. (spec: DESIGN.md, section "10. Rulings") (ruling 8)
- A change that has no event kind is not announced. `Changes.Raise` returns without writing a row, so no consumer gets an empty row. (src: backend/internal/domain/notification/changes.go#Changes.Raise)
- The event's guest token is refused at encoding. `EncodeEvent` returns `ErrRawGuestToken` for an event that carries a raw guest token, so the token is never written to the outbox. (src: backend/internal/domain/notification/codec.go#EncodeEvent)
- Child rows get ids derived from the parent id and a key for the child, so a repeat after a crash does not queue a row twice. (src: backend/internal/server/notify/split.go#ChangeSplitter.queue)
- The worker is also woken after a commit that wrote rows. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- The channel list is decided by `notification.Carries`: one row per configured channel that carries the event. [[adr-0025-consumer-is-a-channel-row]] records that rule. (src: backend/internal/domain/notification/channels.go#Carries)
- `Split` on a store built without a database handle returns an error. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitWithoutADatabaseHandleRefuses)

## Tests that pin it

- (test: backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent): one change to one ticket raises one event.
- (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow): a rolled-back change leaves no outbox row.
- (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange): a failed outbox write rolls back the change, so the two cannot diverge.
- (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitIsAllOrNothing): the split queues all rows or none.

## Do not "fix"

- Do not add a second, non-announcing `InTx`, and do not let a producer write to the outbox outside the change's transaction.
- Do not move the outbox write back after the commit. That is the crash that lost notifications.
- Do not reorder the split so it queues before it deletes the parent. A split that outlasts its claim lease lets a second worker queue the same children again, and the first split's children may already be sent and deleted by then.
- Do not make a failed staff lookup mail the people found so far.

## What would reverse it

A new ADR that supersedes this one. The shape it chose is one event per ticket, written with the change. Moving to a different delivery model, such as a shared log, changes the consumer side too, and is recorded in [[adr-0025-consumer-is-a-channel-row]].

## Sources

- (spec: DESIGN.md, section "Ticket Events: One Change, One Event")
- (spec: DESIGN.md, section "1. One event per ticket per committed transaction")
- (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
- (spec: DESIGN.md, section "10. Rulings")
- (src: backend/internal/domain/ticket/store.go#Atomic)
- (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- (src: backend/internal/domain/notification/notification.go#Event)
- (src: backend/internal/domain/notification/changes.go#Changes)
- (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split)
- (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch)
