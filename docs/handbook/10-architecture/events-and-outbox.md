---
title: Events and the notification outbox
type: note
area: architecture
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/notification/**
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/split.go
  - backend/cmd/server/outbox_wiring.go
  - backend/queries/outbox.sql
design_sections:
  - "Ticket Events: One Change, One Event"
  - How it works
  - Consumers
  - The event
  - 1. One event per ticket per committed transaction
  - 2. One transaction
  - 3. The outbox write is inside the change's transaction
  - 4. A consumer is still a channel row (no shared log with positions)
  - 7. Events that are not ticket changes
  - 8. Out of scope (not built)
  - 10. Rulings
  - Notifications (v1)
migrations: ["000031"]
openapi_tags: []
aliases: [outbox, notification outbox, one change one event, event bus]
---
# Events and the notification outbox

This note says how a change becomes an announcement: the one event each committed
transaction raises per ticket, the `notification_outbox` table it is written to, the worker
that delivers it, and the three channels that consume it. It is for backend engineers who
add a producer, a kind of change or a consumer.

**Spec:** `DESIGN.md`, sections "Ticket Events: One Change, One Event" (all subsections) and
"Notifications (v1)". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the event value and how it is merged, the outbox row and its codec, which channel gets a
row, the worker's claim, retry, failure and cleanup, the email split and the webhook
fan-out as mechanisms, the delivery guarantee.

Out: who is mailed and with which template ([[notifications-and-email]],
[[email-templates]]); webhook formats, filters, signatures and history ([[webhooks]],
[[webhook-payloads]]); SLA crossings ([[sla-tracking]]); the transaction itself
([[transactions-and-atomic]]).

## Concepts

- **Event** (`notification.Event`): what one transaction did to one ticket. See
  [[glossary#Event]].
- **Kind**: one event name in the event's `Kinds` list, such as `ticket.assigned`.
- **Collector** (`notification.Changes`): the per-transaction object producers raise into; it
  merges everything for one ticket into one event.
- **Channel**: a named consumer of outbox rows: `email`, `webhook` or `verification`. One
  row serves one channel. See [[glossary#Outbox]].
- **Split**: the worker turning a change's one `email` row into one row per person mailed.
- **Fan-out**: the worker turning a change's one `webhook` row into one row per subscribed
  hook.
- **Settle**: delete a delivered row, reschedule a failed one, or mark it failed.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `notification_outbox` | written in the change's transaction; claimed, deleted, retried and failed by the worker | [[data-notifications#notification_outbox]] |
| `webhook_configs`, `webhook_deliveries` | read by the webhook fan-out; delivery history written per attempt | [[data-notifications]] |

`notification_outbox` (migration `000031`, unchanged since):

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | uuid | no | none (primary key) | row id; also the webhook delivery id |
| `channel` | text | no | none | `email`, `webhook` or `verification` |
| `event` | jsonb | no | none | the encoded event (never a raw guest token) |
| `created_at` | timestamptz | no | `now()` | |
| `available_at` | timestamptz | no | `now()` | not claimed before this |
| `claimed_until` | timestamptz | yes | none | lease end; NULL when not claimed |
| `attempts` | integer | no | `0` | counts claims, so a row that crashes its worker still runs out |
| `last_error` | text | yes | none | address-redacted error of the last failure |
| `failed_at` | timestamptz | yes | none | set when the worker gives up |

Indexes: `notification_outbox_due_idx` on `(available_at) WHERE failed_at IS NULL`, and
`notification_outbox_failed_idx` on `(failed_at) WHERE failed_at IS NOT NULL`.
(src: backend/internal/database/migrations/000031_notification_outbox.up.sql:14)

The `event` column holds a JSON object, the outbox record (`codec.go#outboxRecord`), encoded by `EncodeEvent`. A key marked "when set" is left out when its value is empty (Go's `omitempty`; `webhook_id` is `omitzero`). A reader must accept every key, including the three read-only legacy keys, because rows queued before the change to one event per ticket still carry them.

| JSON key | Go field | Written |
|---|---|---|
| `type` | `Type` | always |
| `ticket_id` | `TicketID` | always |
| `occurred_at` | `OccurredAt` | always |
| `actor_id` | `ActorID` | when set |
| `payload` | `Payload` | when set |
| `tracking_number` | `TrackingNumber` | when set |
| `recipient` | `Recipient` | when set |
| `subject` | `Subject` | when set |
| `status_name` | `StatusName` | when set |
| `guest_link` | `GuestLink` | when true |
| `follow_up` | `FollowUp` | when true |
| `sla` | `SLA` | when set |
| `kinds` | `Kinds` | when set |
| `changes` | `Changes` | when set |
| `ticket` | `Ticket` | when set |
| `webhook_id` | `TargetWebhook` | when set (per-hook rows) |
| `webhook_url_sha256` | `TargetURLHash` | when set (per-hook rows) |
| `staff_user_id` | `StaffUserID` | when set (staff rows) |
| `from_requester` | `FromRequester` | when true |
| `suppress_staff_mail` | `SuppressStaffMail` | when true |
| `routed_assignment` | `RoutedAssignment` | when true |
| `staff_reason` | `StaffReason` | when set |
| `attrs` | `LegacyAttrs` | read only; legacy rows |
| `assignee_user_id` | `LegacyAssigneeUserID` | read only; legacy rows |
| `assignee_group_id` | `LegacyAssigneeGroupID` | read only; legacy rows |

(src: backend/internal/domain/notification/codec.go#outboxRecord)

## Rules

1. A transaction that changes a ticket raises exactly one event for that ticket; a transaction that changes two tickets (a follow-up and its original) raises one event for each. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (spec: DESIGN.md, section "1. One event per ticket per committed transaction") (test: backend/internal/domain/ticket/one_event_test.go#TestOneChange_AFollowUpIsOneEventPerTicket)
2. The collector merges raises for one ticket: kinds are a set sorted by `KindOrder`; field changes are keyed by field with the first "from" and the last "to"; `Ticket` is the last one raised; payload keys merge with later keys winning; the strings `TrackingNumber`, `Recipient`, `Subject` and `StatusName` are the last non-empty ones; the flags `GuestLink`, `FollowUp`, `FromRequester`, `SuppressStaffMail` and `RoutedAssignment` are true if any raise set them; `SLA` is the last non-nil one; `ActorID` is the first non-nil one; and the event's time is the first raise's. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_MergesRaisesForOneTicketIntoOneEvent)
3. `KindOrder` is `ticket.created`, `ticket.reopened`, `ticket.resolved`, `ticket.closed`, `ticket.status_changed`, `ticket.assigned`, `ticket.priority_changed`, `ticket.classified`, `ticket.replied`, `ticket.note_added`, `ticket.linked`, `ticket.unlinked`, `ticket.attachment_added`, `ticket.followed`, `ticket.unfollowed`, `sla.breached`, `sla.at_risk`; the event's `Type` is the first of its kinds, and an unknown kind sorts last. (src: backend/internal/domain/notification/changes.go#KindOrder) (test: backend/internal/domain/notification/changes_test.go#TestChanges_KindsAreInTheFixedOrder)
4. A raise with no `Kinds` takes its `Type` as its one kind. A raise with neither is dropped, so a change that turned out to change nothing (a move to the current status) writes no row. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_AnEventWithNoKindsIsIgnored)
5. `Changes` records only ids and enums, never text, for the fields `status_id`, `assignee_user_id`, `assignee_group_id`, `priority`, `category_id`, `type_id` and `item_id`; `Ticket` holds those seven plus `reopen_count` as committed. (src: backend/internal/domain/notification/changes.go#Change) (src: backend/internal/domain/notification/notification.go#TicketState) (spec: DESIGN.md, section "1. One event per ticket per committed transaction")
6. The ticket runner writes, just before commit, one outbox row per event per channel that can carry it, on the transaction's own connection, with a fresh random UUID per row. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange)
7. The channels are exactly `email`, `webhook` and `verification`, and the same list feeds both the runner and the request-side dispatcher. (src: backend/cmd/server/outbox_wiring.go#outboxChannels) (test: backend/cmd/server/outbox_wiring_test.go#TestOutboxSenderMap)
8. A channel gets a row only when it can deliver the event: `webhook` when any kind is a webhook event name; `email` when the event has a recipient, a guest-link flag or a staff user, or when it carries `Kinds` and one of them may mean staff mail (and never for `password.reset_requested`); `verification` only for `registration.verify` and `password.reset_requested`. A channel name that `Carries` does not know carries every event. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_QueuesOnlyForChannelsThatCarryTheEvent)
9. Staff mail may be meant when a kind is `ticket.assigned`, `ticket.reopened`, an SLA kind, or a `ticket.replied` written by the requester, unless the event carries `SuppressStaffMail` (set by the bulk unassignments after a user or group delete). (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (spec: DESIGN.md, section "Consumers")
10. The row body is a dedicated JSON record, not the webhook JSON of the event, and `EncodeEvent` refuses an event that carries a raw guest token, so the outbox never holds one. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken) (test: backend/internal/domain/notification/codec_test.go#TestOutboxRecord_CoversEveryEventField)
11. Three events are not ticket changes and are queued after their own write by `OutboxDispatcher`, on a context detached from the request: `guest.link_resent`, `registration.verify` and `password.reset_requested`; an enqueue failure is logged with the event type, ticket id and channel, and the first error is returned. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/domain/passwordreset/service.go#Service) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_VerificationEventsGoOnlyToTheirChannel)
12. A worker runs in every server process and claims up to `Batch` due rows at a time with `FOR UPDATE SKIP LOCKED` in a materialised CTE ordered by `available_at`; the claim sets `claimed_until = now() + lease` and adds one to `attempts`. The lease is passed to SQL as whole seconds (`lease_seconds`, the lease divided by one second, rounded down). (src: backend/queries/outbox.sql:21) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Claim) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_ConcurrentWorkersNeverShareARow) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaimNotifications_NeverTakesMoreThanItsLimit)
13. A row is due when `failed_at IS NULL`, `available_at <= now()` and its lease is absent or past; a lease that runs out returns the row to the pool. (src: backend/queries/outbox.sql:21) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires)
14. The worker's defaults are: poll every 5 seconds, batch 4, lease 10 minutes, send timeout 1 minute, channel overrun 40 seconds, 8 attempts, failed rows kept 30 days; at start the batch is cut to `lease / (send timeout + overrun) - 1` (at least 1) if it would not fit inside the lease. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease)
15. The worker drains: it claims again at once while a claim returns a full batch, then waits for a wake, the poll tick or the hourly cleanup tick; the ticket runner, the dispatcher, the split and the webhook fan-out each wake it after writing rows. (src: backend/internal/server/notify/outbox.go#Worker.Run) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops)
16. A delivered row is deleted; a row whose channel is unknown, whose body cannot be decoded, or whose send panicked is marked failed at once with no retry. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_UnknownChannelIsFailedNotRetried) (test: backend/internal/server/notify/outbox_test.go#TestWorker_APanickingSendFailsItsRow)
17. A failed send is retried after 30 seconds, doubling per attempt and capped at 1 hour (30 s, 1 min, 2 min, 4 min, 8 min, 16 min, 32 min); a failed send marks the row failed when the row's `attempts` (its claims, including a claim whose lease ran out without a send) has reached 8, or when the error wraps `notify.ErrPermanent`. (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff)
18. A receiver's `Retry-After` (as `notification.RetryAfterError`) postpones the retry when it is longer than the schedule, but never past 1 hour. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/webhook_queue_test.go#TestWorker_HonoursRetryAfterWithinTheCap)
19. Every stored or logged delivery error has anything shaped like an email address replaced by `[address]`, exactly once. (src: backend/internal/server/notify/outbox.go#redactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsTheRawErrorExactlyOnce)
20. Settling uses a context detached from the worker's, so a shutdown mid-batch still deletes or reschedules a row that was sent. The send context is derived from that same detached context, so a shutdown does not cancel a send in flight; only the 1 minute send timeout ends it. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ShutdownMidDrainLogsNoClaimError)
21. Once an hour the worker deletes failed rows whose `failed_at` is older than 30 days. The first run is one hour after the worker starts, not at start. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/queries/outbox.sql:63)
22. The `email` channel's sender is `ChangeSplitter`, wrapping `StaffMailDispatcher`, wrapping `GuestLinkDispatcher`, wrapping `EmailDispatcher`; `webhook` is `WebhookDispatcher`; `verification` is `VerificationDispatcher`; startup refuses a channel list without `verification` or a channel without a sender. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
23. A change's `email` row (one that carries `Kinds`) is split when the worker first takes it: the requester's mail and one mail per staff member become rows of their own, with ids `uuid.NewSHA1(parent id, "requester")` and `uuid.NewSHA1(parent id, "staff:" followed by the 16 bytes of the user id)`; a row without `Kinds` is sent as it is. Outside the worker, where the context carries no row id, the child ids are random (`uuid.New()`). (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/internal/server/notify/split.go#childKey) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_OneRowBecomesTheRequestersMailAndOnePerStaffMember) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ARowWithoutKindsIsSentAsItIs)
24. The split is one transaction that first deletes the parent row and queues the children only if that delete removed a row; a failed lookup or insert leaves no child and the parent to be tried again. (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitIsAllOrNothing) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_ConcurrentSplitsOfOneParentQueueOnce) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
25. A change's `webhook` row is fanned out into one row per enabled, unpaused hook that subscribes to one of its kinds and whose filter admits the ticket, with id `uuid.NewSHA1(parent id, hook id)`; a repeated id is ignored by the insert. The id is the parent's id with the hook id's 16 bytes. The fan-out is one transaction: `Store.Split` queues every hook's row and takes the parent (as the email split does, #513), and a fan-out that fails queues nothing, so the worker tries the whole again. A parent already taken by an earlier run queues nothing. (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) Outside the worker the ids are random. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/queries/outbox.sql:5) (test: backend/internal/server/notify/webhook_queue_test.go#TestFanOut_IsRepeatable) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEnqueue_ARepeatedIDIsIgnored)
26. A per-hook row is one delivery: its row id is the `X-GHD-Delivery` header on every attempt, and at each attempt the hook is read again and judged: enabled and unpaused first, then its subscription, URL fingerprint and filter. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryKeepsOneDeliveryIDAndSendsTheHeaders)
27. Delivery is at least once: a worker that dies after sending and before settling sends the row again after its lease; a webhook receiver can drop the repeat by `X-GHD-Delivery`, and a repeated email is accepted. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (spec: DESIGN.md, section "How it works")
28. There is no ordering between events: rows are claimed by `available_at`, and two changes to one ticket can arrive out of order after a retry. (src: backend/queries/outbox.sql:21) (spec: DESIGN.md, section "8. Out of scope (not built)")
29. The admin email-health warning counts `email` and `verification` rows that carry a `last_error` and are either still retrying or failed in the last 24 hours, and shows the newest error; "newest" is by `COALESCE(failed_at, created_at)`. (src: backend/queries/outbox.sql:65) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEmailHealth)

## Edge cases

1. The change rolls back: no outbox row exists. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow)
2. A deadlock retry: only the committing attempt's events are queued. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ADeadlockRetryAnnouncesOnlyTheAttemptThatCommitted)
3. A split outlasts the lease and a second worker splits the same parent: the second deletes nothing and queues nothing. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitOfASettledParentQueuesNothing)
4. `Split` on a store built without a database handle: refused with an error. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitWithoutADatabaseHandleRefuses)
5. A staff lookup fails once during the split: the row is retried and the guest is mailed exactly once. (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AStaffLookupFailingOnceMailsTheGuestOnce)
6. One channel fails and another succeeds for the same event: only the failing channel's row is retried. (test: backend/internal/server/notify/outbox_test.go#TestWorker_AFailingChannelDoesNotResendTheOther)
7. A guest-link event whose recipient is gone by send time: settled without mail and logged without the address. (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher)
8. An old-shape row queued before #506 (no `kinds`): decoded as a one-kind change and delivered as before. (test: backend/internal/domain/notification/codec_test.go#TestDecodeEvent_RowsInTheOldShape)
9. A hook disabled, deleted, unsubscribed or re-pointed after its row was queued: the row is settled without sending. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_DisabledOrDeletedHookGetsNothing)
10. One change seen end to end from the service through the runner and the worker: announced once and mailed once per person. (test: backend/internal/database/outboxstore/e2e_test.go#TestEndToEnd_AChangeIsAnnouncedOnceAndMailedOncePerPerson)

## Flows

```mermaid
flowchart LR
    P["Producer in ticket.Atomic.InTx"] --> C["Changes collector"]
    C --> R["txrunner: one row per carrying channel, before COMMIT"]
    D["OutboxDispatcher: guest resend, signup, password reset"] --> T
    R --> T[("notification_outbox")]
    T --> W["Worker: claim SKIP LOCKED, lease 10 min"]
    W --> E["email: ChangeSplitter"]
    W --> H["webhook: WebhookDispatcher"]
    W --> V["verification: VerificationDispatcher"]
    E -->|"Split: requester and staff rows"| T
    H -->|"fan-out: one row per hook"| T
    E --> M["StaffMail, GuestLink, EmailDispatcher: SMTP"]
    H --> X["POST to hook URL"]
```

Where events come from, where they are stored and which sender reads each row. Split and
fan-out write new rows back into the same table. (src: backend/cmd/server/main.go#run)
(src: backend/internal/server/notify/outbox.go#Worker.RunOnce)

```mermaid
sequenceDiagram
    participant W as Worker
    participant DB as notification_outbox
    participant S as Channel sender
    W->>DB: ClaimNotifications(limit, lease)
    DB-->>W: rows, attempts already incremented
    loop each row
        W->>S: Dispatch(row event), 1 minute timeout
        alt success
            W->>DB: DELETE row
        else permanent error or attempt 8
            W->>DB: SET failed_at, last_error
        else other error
            W->>DB: SET available_at = now + backoff, last_error, claimed_until NULL
        end
    end
```

One worker turn. (src: backend/internal/server/notify/outbox.go#Worker.deliver)

## Interfaces

### REST

Not applicable: no route reads or writes the outbox directly. The admin email-health warning
reads it through `GET /api/v1/admin/security-warnings`; see [[notifications-and-email]].

### MCP tools

Not applicable: MCP tools change tickets through the same services, so they raise the same
events.

### UI

Not applicable: the outbox has no page. Webhook delivery history is in [[webhooks]].

## Configuration

No environment variable or setting tunes the outbox; the worker's numbers are constants in
`NewWorker`. Email is only sent when `SMTP_HOST` and `SMTP_FROM` are set
([[env-vars#SMTP_HOST]], [[env-vars#SMTP_FROM]]); the outbox still queues `email` rows when
email is off. `sla_alerts_enabled` decides whether the SLA sweep raises events
([[settings-keys]]).

## Events and audit

- Event names (26, the `EventType` constants): the seventeen kinds in rule 3, plus `ticket.cc_added`, `guest.link_resent`,
  `registration.verify`, `password.reset_requested` and the worker-made
  `staff.assigned`, `staff.requester_replied`, `staff.reopened`, `staff.sla_breached` and
  `staff.sla_at_risk`. (src: backend/internal/domain/notification/notification.go#EventType)
- The webhook event list is `notification.WebhookEvents`; `ticket.followed` and
  `ticket.unfollowed` reach only a hook that names them.
  (src: backend/internal/domain/notification/channels.go#OptInWebhookEvents)
- The outbox writes no audit entries.

## Security notes

- The outbox row never holds a guest's raw token: the guest link is created by the email
  channel at send time. (src: backend/internal/domain/notification/codec.go#ErrRawGuestToken)
- A staff member's address is never stored in a row; it is read at send time, so a disabled
  or deleted account is skipped. This is the only address the rule covers. An email row holds
  the recipient address (`Recipient`: a requester's or guest's address, or the address typed on a
  password-reset request) and the ticket subject (`Subject`). A row that sends is deleted at once.
  A failed email row keeps both until the 30-day cleanup in rule 21 deletes it. Only a webhook row is rewritten to drop its content when its last attempt fails
  (`WebhookDispatcher.scrubFailedRow`, which is the only caller of `RewriteEvent`). (src: backend/internal/domain/notification/codec.go#outboxRecord) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.scrubFailedRow)
- A per-hook row stores a SHA-256 fingerprint of the hook URL, never the URL, because a URL
  can carry a token. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut)
- Delivery errors are stored and logged with addresses redacted.
- Moving delivery off the request removed a timing signal on guest resend (a match used to
  dial SMTP, a miss did not).

## Tests that pin it

- `backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent`: one event per change and per ticket.
- `backend/internal/domain/notification/changes_test.go#TestChanges_OneEventPerTicket`: the collector keeps tickets apart.
- `backend/internal/database/outboxstore/split_retry_test.go#TestStore_SplitRunsAgainAfterADeadlock`: the split uses the shared retry.
- `backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AWildcardHookGetsOneDeliveryPerChange`: one delivery per change per hook.
- `backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete`: the three settle statements.

## Rebuild checklist

- [x] C1 tables listed and linked; outbox columns and indexes stated
- [ ] C2 n/a: no route of its own
- [ ] C3 n/a: no MCP tool of its own
- [x] C4 settings and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 event names listed
- [ ] C7 n/a: no UI
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]], [[adr-0003-atomic-takes-audit-store]]
- [x] C10 open questions flagged
- [x] C11 every fact a rebuilder needs is stated here
- [x] Architecture: the outbox write is in the change's transaction; the worker's claim, lease, retry schedule and cleanup are stated

## Open questions

> [!question] DESIGN.md "7. Events that are not ticket changes" and "How it works" name two
> events that go through `OutboxDispatcher` (`guest.link_resent` and `registration.verify`),
> and the comment on `OutboxDispatcher` says the same. In code a third producer uses it:
> `passwordreset.Service` queues `password.reset_requested` on the `verification` channel the
> same way. DESIGN's "Consumers" table does describe that event, so the two-event sentences
> look out of date.
