---
title: "ADR-0025: A consumer is a channel row, with no shared event log, no ordering and no broker"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/domain/notification/channels.go
  - backend/cmd/server/outbox_wiring.go
design_sections:
  - "4. A consumer is still a channel row (no shared log with positions)"
  - "8. Out of scope (not built)"
migrations:
  - "000031"
openapi_tags: []
aliases: [ADR-0025, channel row, no shared log]
---
# ADR-0025: A consumer is a channel row, with no shared event log, no ordering and no broker

- **Decision status:** Proposed
- **Date:** not recorded (built in #506, merged as #510 in release 1.3.0, per DESIGN; no decision day is given)
- **Decided by:** not recorded

## Context

After ADR-0024, one change raises one event, and the event has several consumers: webhooks, requester email and staff email. Each consumer has its own retry state and its own "done" marker. A shared log that every consumer reads from its own position is a common alternative. DESIGN considered it and did not build it. (spec: DESIGN.md, section "4. A consumer is still a channel row (no shared log with positions)")

## Decision

The change writes one outbox row for each channel that carries the event. Each row has its own attempts, its own next try and its own deletion. There is no shared log that consumers read from a position, no ordering guarantee between events, no plugin API and no message broker. (spec: DESIGN.md, section "8. Out of scope (not built)")

The writer is the transaction runner's `enqueue`, which loops over the events and the configured channels and writes a row when `notification.Carries` says the channel takes the event. (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/domain/notification/channels.go#Carries)

## Alternatives rejected

- A shared log with consumer positions. A shared log still needs per-consumer, per-event retry state, which is the outbox again plus a position. A position is also unsafe in Postgres: a sequence number is given out at insert, not at commit, so a reader that has read up to 105 can miss 104 if 104 commits later. (spec: DESIGN.md, section "4. A consumer is still a channel row (no shared log with positions)")
- Ordering between events. Not built. (spec: DESIGN.md, section "8. Out of scope (not built)")
- A message broker. Not built. (spec: DESIGN.md, section "8. Out of scope (not built)")
- A plugin API for consumers. Not built, and the plugin system is a v2 feature. (spec: DESIGN.md, section "8. Out of scope (not built)")

## Consequences

- A retry or a failed delivery on one channel does not hold back another. Each row is tried, and removed, on its own.
- Webhooks get their own per-hook state, as DESIGN describes for #448: the worker splits a change's `webhook` row into one row per subscribing hook, in one transaction with the removal of the parent. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (spec: DESIGN.md, section "4. A consumer is still a channel row (no shared log with positions)")
- Consumers see events in no guaranteed order. Two changes to one ticket can reach a consumer out of order when one row is retried and the other is not, because each row is tried on its own. The sources read for this note do not promise an order. (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue)
- The outbox table, `notification_outbox` (migration 000031), grows with the number of channels, because each change writes one row per carrying channel. The row is written at the change; a staff mail is one parent row that the worker splits into one row per recipient later, so "one row per carrying channel" is true at write time only. The outbox is described in [[adr-0024-one-event-transactional-outbox]]. (src: backend/internal/server/notify/split.go#ChangeSplitter.queue)
- There are five channels, `email`, `webhook`, `verification`, `welcome` and `sla`, in that order in the list the server configures. `sla` messages nobody: it retries a new ticket's SLA record. `verification` carries the account mail that holds a link to follow (signup verification and password reset), and `Carries` takes only those two events for it, so a ticket change never writes a `verification` row. Any other channel name `Carries` is asked about answers true. The change's own rows are therefore `email` and `webhook`. (src: backend/cmd/server/outbox_wiring.go#outboxChannels) (src: backend/internal/domain/notification/channels.go#Carries)
- A copy recipient (#737) is not a channel. A copy's mail is an `email` row built by the splitter from the change's row, with the same retry and delete as any other child. (src: backend/internal/server/notify/split.go#copyMails)

## Tests that pin it

- (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange): one change writes one row per channel that carries it, and no row for a channel that does not.

## Do not "fix"

- Do not add a shared log with consumer positions to remove the per-channel rows. It would still need the same per-consumer retry state.
- Do not add ordering between events, a broker, or a consumer plugin API as a quick fix for a receiver that needs order. Each is a new decision.

## What would reverse it

A new ADR that supersedes this one. DESIGN's reasons for rejecting a shared log are the position problem and the per-consumer retry state. A proposal that answers both needs its own ADR before any consumer uses it.

## Sources

- (spec: DESIGN.md, section "4. A consumer is still a channel row (no shared log with positions)")
- (spec: DESIGN.md, section "8. Out of scope (not built)")
- (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue)
- (src: backend/internal/domain/notification/channels.go#Carries)
