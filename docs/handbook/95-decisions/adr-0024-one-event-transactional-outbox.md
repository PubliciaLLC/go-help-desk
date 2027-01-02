---
title: "ADR-0024: One event per ticket per committed transaction, written to the outbox inside that transaction"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/domain/notification/notification.go
  - backend/internal/domain/notification/changes.go
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/split.go
  - backend/internal/server/notify/webhook.go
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

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Decision

A transaction that changes a ticket raises one `notification.Event` for that ticket. The event lists every kind of change that happened in it, the field-level changes (each with its from and to), and the ticket as the transaction leaves it. A change that touches two tickets produces two events. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (src: backend/internal/domain/notification/notification.go#Event) (spec: DESIGN.md, section "1. One event per ticket per committed transaction")

The callback that `ticket.Atomic.InTx` passes to a change receives a collector as its third argument. The change raises its event into that collector. The transaction runner writes the event's outbox rows inside the same transaction, just before the commit. A rollback leaves no row, and a commit cannot leave a change unannounced. The collector is created again for each attempt, so a retried transaction announces only the attempt that committed. (src: backend/internal/domain/ticket/store.go#Atomic) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)

Fan-out happens later, in the worker, and it takes two forms. The email splitter turns the change's row into the requester's mail, one mail per staff member and one per copy recipient. The webhook dispatcher turns it into one row per enabled hook that subscribes to a kind of the change. Either way the split of the parent row into its children is one transaction, and it deletes the parent first, so only the call that deletes it queues anything. A fan-out that fails part way queues nothing and is tried again whole; one that committed is never run again, because a repeat finds the parent gone (the webhook half joined the email half in #740). (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (src: backend/internal/server/notify/split.go#queueChildren) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")

A copy recipient (#737) does not add an event or a channel. The event carries the copy rows' ids (`cc_mail`, `cc_added`), the staff account ids the change mails (`cc_staff`), the id of the copy who wrote the change (`cc_writer`) and three flags (`cc_notify_requester`, `cc_requester_guest` and `cc_from_copy`), never an address; the splitter builds one copy mail per copy row from them, and the address is read when the mail is sent. `Changes.Raise` merges those ids as a set when a change raises more than once for a ticket, and the copy who wrote the change is left out of its own mail. (src: backend/internal/domain/notification/notification.go#Event) (src: backend/internal/domain/notification/codec.go#EncodeEvent) (src: backend/internal/domain/notification/changes.go#Changes.Raise) (src: backend/internal/server/notify/split.go#copyMails)

## Alternatives rejected

- A second way into the transaction that does not announce. Producers would have two paths, and one of them would not announce. The `Atomic` interface comment records it as rejected. (src: backend/internal/domain/ticket/store.go#Atomic)
- Dispatching after the commit on a detached context. That path is kept for two events that are not ticket changes, the guest link resend and the signup verification, because they have no transaction to join. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch)
- Mailing the staff found so far when a staff lookup fails. A retry after a partial send would mail people twice, and mailing the found ones would lose the rest. The row is retried with nothing queued.

## Consequences

- A rollback announces nothing, so a failed change never produces a webhook or an email.
- A commit that fails after the change succeeded comes back wrapped in `ticket.ErrCommitUnknown`: the commit may have gone through, so the change and its outbox rows may both exist. A caller must not give back anything it reserved for the attempt, and REST answers `500 outcome_unknown` so the client looks before repeating (#740). (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown)
- A deadlock or serialization abort of the transaction is retried from the start, with a fresh collector. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- An event may be large, because it carries the whole change. Each reader decides from it what it is told.
- A failed lookup holds back every mail of the change, the requester's included. DESIGN accepts this. The row is tried eight times over about an hour and then marked failed, and the log says "staff email: could not work out who to notify". (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
- A change to two tickets is two events. (spec: DESIGN.md, section "10. Rulings") (ruling 8)
- A change that has no event kind is not announced. `Changes.Raise` returns without writing a row, so no consumer gets an empty row. (src: backend/internal/domain/notification/changes.go#Changes.Raise)
- The event's guest token is refused at encoding. `EncodeEvent` returns `ErrRawGuestToken` for an event that carries a raw guest token, so the token is never written to the outbox. (src: backend/internal/domain/notification/codec.go#EncodeEvent)
- Child rows get ids derived from the parent id and a key for the child, so a repeat after a crash does not queue a row twice. (src: backend/internal/server/notify/split.go#ChangeSplitter.queue)
- The worker is also woken after a commit that wrote rows. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- The channel list is decided by `notification.Carries`: one row per configured channel that carries the event. [[adr-0025-consumer-is-a-channel-row]] records that rule. (src: backend/internal/domain/notification/channels.go#Carries)
- `Split` on a store built without a database handle returns an error. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitWithoutADatabaseHandleRefuses)

## Since then

- **An idempotency claim is the first write of the change's transaction.** A ticket create or a reply that carries an `Idempotency-Key` writes the claim row (`idempotency_keys`, migration 000087) as the first write of its own `Atomic.InTx` callback, through the `Store` methods `ClaimIdempotencyKey`, `GetIdempotencyKey` and `DeleteExpiredIdempotencyKeys`. A key already taken makes the callback return `ErrIdempotencyKeyTaken`: the transaction rolls back before the tracking number is drawn, the copy plan made or the event raised, so a replay announces nothing and a commit of unknown outcome leaves the change, its event and the key all committed, or none of them. (src: backend/internal/domain/ticket/store.go#Store) (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/internal/domain/ticket/idempotency.go#ErrIdempotencyKeyTaken) (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_ATakenKeyRollsBackAndSpendsNoTrackingNumber) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody)
- **A webhook message is laid out at delivery, not in the outbox.** Per-event message layouts (#697) change what a Slack, Teams or Discord message shows, and nothing about the row: the row still holds the event and ids only, and the dispatcher chooses the hook's layout for the event's type at each attempt (`layoutFor`: the hook's own, or the format's default). Names a layout asks for (the category path, who holds the ticket) are read at that attempt and never stored; a read that fails sends the message without those lines. A stored layout that does not decode sends the default messages and logs a warning. Raw and JIRA hooks ignore layouts. (src: backend/internal/server/notify/layout.go#layoutFor) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (test: backend/internal/server/notify/layout_custom_test.go#TestWebhookRow_LayoutAddsNothingToRow) (test: backend/internal/server/notify/layout_custom_test.go#TestWebhook_RawAndJiraIgnoreLayouts)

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
