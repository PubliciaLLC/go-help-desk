---
title: Events and the notification outbox
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/notification/**
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/dbretry/dbretry.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/split.go
  - backend/internal/server/notify/cc_mail.go
  - backend/internal/server/notify/webhook.go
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
that delivers it, and the five channels that consume it. It is for backend engineers who
add a producer, a kind of change or a consumer.

**Spec:** `DESIGN.md`, sections "Ticket Events: One Change, One Event" (all subsections) and
"Notifications (v1)". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the event value and how it is merged, the outbox row and its codec, which channel gets a
row, the worker's claim, retry, failure and cleanup, the email split (including the rows it
makes for copy recipients) and the webhook fan-out as mechanisms, the order of the email
channel's send steps, the delivery guarantee, and what a failed commit means for the
announcement.

Out: who is mailed and with which template ([[notifications-and-email]],
[[email-templates]]); who may be a copy recipient, the copy budgets and the copy send step's
decisions ([[copy-recipients]]); webhook formats, filters, signatures and history
([[webhooks]], [[webhook-payloads]]); SLA crossings ([[sla-tracking]]); the transaction
itself ([[transactions-and-atomic]]); how the REST and MCP doors word the answer to a failed
commit ([[errors-and-envelope]]); what each ticket door raises ([[ticket-lifecycle]]).

## Concepts

- **Event** (`notification.Event`): what one transaction did to one ticket. See
  [[glossary#Event]].
- **Kind**: one event name in the event's `Kinds` list, such as `ticket.assigned`.
- **Collector** (`notification.Changes`): the per-transaction object producers raise into; it
  merges everything for one ticket into one event.
- **Channel**: a named consumer of outbox rows: `email`, `webhook`, `verification`, `welcome` or `sla`. One
  row serves one channel. See [[glossary#Outbox]].
- **Split**: the worker turning a change's one `email` row into one row per person mailed:
  the requester, each staff member, and each copy recipient (see [[copy-recipients]]).
- **Fan-out**: the worker turning a change's one `webhook` row into one row per subscribed
  hook.
- **Settle**: delete a delivered row, reschedule a failed one, or mark it failed.
- **Copy row**: an `email` row the split makes for one copy recipient, or for the requester's
  notice that a copy was added. It holds ids only; the address is read when it is sent.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `notification_outbox` | written in the change's transaction; claimed, deleted, retried and failed by the worker | [[data-notifications#notification_outbox]] |
| `webhook_configs`, `webhook_deliveries` | read by the webhook fan-out; delivery history written per attempt | [[data-notifications]] |

`notification_outbox` (migration `000031`, the only migration that touches it):

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | uuid | no | none (primary key) | row id; also the webhook delivery id |
| `channel` | text | no | none | `email`, `webhook`, `verification`, `welcome` or `sla` |
| `event` | jsonb | no | none | the encoded event (never a raw guest token) |
| `created_at` | timestamptz | no | `now()` | |
| `available_at` | timestamptz | no | `now()` | not claimed before this |
| `claimed_until` | timestamptz | yes | none | lease end; NULL when not claimed |
| `attempts` | integer | no | `0` | counts claims, so a row that crashes its worker still runs out |
| `last_error` | text | yes | none | address-redacted error of the last failure |
| `failed_at` | timestamptz | yes | none | set when the worker gives up |

There is no foreign key and no check constraint on the table. Indexes:
`notification_outbox_due_idx` on `(available_at) WHERE failed_at IS NULL`, and
`notification_outbox_failed_idx` on `(failed_at) WHERE failed_at IS NOT NULL`.
(src: backend/internal/database/migrations/000031_notification_outbox.up.sql:14)

The `event` column holds a JSON object, the outbox record (`codec.go#outboxRecord`), encoded
by `EncodeEvent`. It has 32 keys: 29 that are written and 3 that are read only. A key marked
"when set" is left out when its value is empty (Go's `omitempty`; `webhook_id` and
`cc_writer` are `omitzero`). A reader must accept every key, including the three read-only
legacy keys, because rows queued before the change to one event per ticket still carry them.
A row queued before copy recipients existed has none of the seven `cc_` keys. Four `Event`
fields are deliberately not stored: `GuestToken` (a raw credential), `Placement` (names, read
when a chat message is built, and only when the hook's layout for the event has a classification or holder line: rule 38), and `CCReadOnly` and `CCAddedByRequester` (decided at send
time by the copy step). (test: backend/internal/domain/notification/codec_test.go#TestOutboxRecord_CoversEveryEventField)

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
| `cc_mail` | `CCMail` | when set (ids of the copies mailed about the change) |
| `cc_added` | `CCAdded` | when set (ids of the copies the change added) |
| `cc_notify_requester` | `CCNotifyRequester` | when true |
| `cc_requester_guest` | `CCRequesterGuest` | when true |
| `cc_writer` | `CCWriter` | when not the nil UUID (the copy who wrote the change) |
| `cc_staff` | `CCStaff` | when set (staff the change mails, on a copy row) |
| `cc_from_copy` | `CCFromCopy` | when true |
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

When a row has no `ticket` key but has any of the three legacy keys, `DecodeEvent` builds
`Ticket` from them: `attrs` first, then the two assignee keys laid over it. (src: backend/internal/domain/notification/codec.go#DecodeEvent)

## Rules

1. A transaction that changes a ticket raises one event for that ticket; a transaction that changes two tickets (a follow-up and its original) raises one event for each. A transaction that raises nothing for a ticket writes nothing for it (rule 4). (src: backend/internal/domain/notification/changes.go#Changes.Raise) (spec: DESIGN.md, section "1. One event per ticket per committed transaction") (test: backend/internal/domain/ticket/one_event_test.go#TestOneChange_AFollowUpIsOneEventPerTicket)
2. The collector merges raises for one ticket: kinds are a set sorted by `KindOrder`; field changes are keyed by field with the first "from" and the last "to"; `Ticket` is the last non-nil one raised; payload keys merge with later keys winning; the strings `TrackingNumber`, `Recipient`, `Subject` and `StatusName` are the last non-empty ones; the flags `GuestLink`, `FollowUp`, `FromRequester`, `SuppressStaffMail`, `RoutedAssignment`, `CCNotifyRequester`, `CCRequesterGuest` and `CCFromCopy` are true if any raise set them; `SLA` is the last non-nil one; `ActorID` is the first non-nil one; the event's time is the first raise's; the copy id lists `CCMail` and `CCAdded` are sets kept in the order raised; and `CCWriter` is the last one that is not the nil UUID. The first raise's own copy fields are cleared before it is merged, so they go through the same merge as every later raise. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_MergesRaisesForOneTicketIntoOneEvent) (test: backend/internal/domain/notification/cc_event_test.go#TestChanges_MergesCCFields)
3. `KindOrder` is `ticket.created`, `ticket.reopened`, `ticket.resolved`, `ticket.closed`, `ticket.status_changed`, `ticket.assigned`, `ticket.priority_changed`, `ticket.classified`, `ticket.replied`, `ticket.note_added`, `ticket.linked`, `ticket.unlinked`, `ticket.attachment_added`, `ticket.followed`, `ticket.unfollowed`, `sla.breached`, `sla.at_risk` (17 names); the event's `Type` is the first of its kinds, and a kind `KindOrder` does not list sorts last. `ticket.cc_added` is such a kind: it is internal, in neither `KindOrder` nor `WebhookEvents`, so a change that adds a copy lists it after every ordinary kind, and a change whose only kind it is has it as `Type`. (src: backend/internal/domain/notification/changes.go#KindOrder) (src: backend/internal/domain/notification/notification.go#EventTicketCCAdded) (test: backend/internal/domain/notification/changes_test.go#TestChanges_KindsAreInTheFixedOrder) (test: backend/internal/domain/notification/cc_event_test.go#TestEventTicketCCAdded_IsInternal)
4. A raise with no `Kinds` takes its `Type` as its one kind. A raise with neither is dropped, so a change that turned out to change nothing (a move to the current status) writes no row. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_AnEventWithNoKindsIsIgnored)
5. `Changes` records only ids and enums, never text, for the fields `status_id`, `assignee_user_id`, `assignee_group_id`, `priority`, `category_id`, `type_id` and `item_id`; `Ticket` holds those seven plus `reopen_count` as committed. (src: backend/internal/domain/notification/changes.go#Change) (src: backend/internal/domain/notification/notification.go#TicketState) (spec: DESIGN.md, section "1. One event per ticket per committed transaction")
6. The ticket runner `InTx` opens a transaction, hands the callback stores bound to it and a fresh collector, and, if the callback returns nil, encodes each raised event once and writes, just before commit, one outbox row per channel that can carry it, on the transaction's own connection, with a fresh random UUID per row. A callback error, an event that cannot be encoded and a failed row insert each roll the whole transaction back, so a change cannot commit without its announcement. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange)
7. The whole of `InTx` is run again, up to three attempts in all with a 10 to 50 ms pause, when Postgres aborts the transaction with `40P01` (deadlock) or `40001` (serialization failure); every attempt gets a new collector, so only the attempt that commits announces anything. (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ADeadlockRetryAnnouncesOnlyTheAttemptThatCommitted)
8. When `COMMIT` itself returns an error, the runner returns `fmt.Errorf("committing transaction: %w: %w", ticket.ErrCommitUnknown, err)`: the change and its outbox rows went in together or not at all, but the caller cannot tell which. `ticket.ErrCommitUnknown` is "the commit outcome is unknown". The worker is not woken after such a commit. The REST door answers it 500 with the code `outcome_unknown` and the message "the change may have been saved; check before trying again", and the MCP door says "<op>: the change may have been saved; check before trying again" and counts the call as a fault; a caller must look before repeating. A ticket create and an add of copies keep the copy days they spent instead of refunding them, and an attachment upload keeps its stored file, because the change may be there.  (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/mcp/server.go#storeErr) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved)
9. The channels are exactly `email`, `webhook`, `verification`, `welcome` and `sla`; the same list feeds the ticket runner, the request-side dispatcher and, as the keys of the sender map, the worker. (src: backend/cmd/server/outbox_wiring.go#outboxChannels) (test: backend/cmd/server/outbox_wiring_test.go#TestOutboxSenderMap)
10. A channel gets a row only when it can deliver the event: `webhook` when any kind is a webhook event name (so a change whose only kind is `ticket.cc_added` gets none); `email` when the event has a recipient, a guest-link flag, a staff user or a copy (`CCMail`, `CCAdded` or `CCNotifyRequester`), or when it carries `Kinds` and one of them may mean staff mail (and never for `password.reset_requested`); `verification` only for `registration.verify` and `password.reset_requested`; `sla` only for a change that creates a ticket, due one minute after it is queued (`QueueDelay`, not yet at verified_at): it retries the ticket's SLA record ([[sla-tracking]]). A channel name that `Carries` does not know carries every event. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_QueuesOnlyForChannelsThatCarryTheEvent) (test: backend/internal/domain/notification/cc_event_test.go#TestCarries_CCRowsReachTheEmailChannel)
11. Staff mail may be meant when a kind is `ticket.assigned`, `ticket.reopened`, an SLA kind, or a `ticket.replied` written by the requester (`FromRequester`), unless the event carries `SuppressStaffMail` (set by the bulk unassignments after a user delete). (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (spec: DESIGN.md, section "Consumers") (test: backend/internal/domain/notification/g4_events_test.go#TestEvent_SuppressStaffMail)
12. The row body is a dedicated JSON record, not the webhook JSON of the event, and `EncodeEvent` refuses an event that carries a raw guest token (`ErrRawGuestToken`, "refusing to queue a raw guest token"), so the outbox never holds one. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken) (test: backend/internal/domain/notification/codec_test.go#TestOutboxRecord_CoversEveryEventField)
13. Three events are not ticket changes and are queued after their own write by `OutboxDispatcher`: `guest.link_resent` (the ticket service's guest-link resend), `registration.verify` and `password.reset_requested`; `OutboxDispatcher` encodes the event first (an encoding error is returned before anything is queued), then queues one row per channel that carries it, with a random id, wakes the worker whether or not a row was queued, and returns the first enqueue error after logging each with the event type, ticket id and channel. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/domain/passwordreset/service.go#Service) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_VerificationEventsGoOnlyToTheirChannel)
14. `OutboxDispatcher.Dispatch` queues on a context detached from the request (`context.WithoutCancel`), because the write it announces has already committed, so a client that hangs up does not lose the notification. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch)
    > [!question] No test pins this.
15. A worker runs in every server process, started by `run` on the scheduler context once the server is built and the wiring check has passed; it runs one loop per channel, so a channel whose sends are slow does not delay another, and each loop claims up to `Batch` due rows of its channel at a time with `FOR UPDATE SKIP LOCKED` in a materialised CTE ordered by `available_at`; the claim sets `claimed_until = now() + lease` and adds one to `attempts`. The lease is passed to SQL as whole seconds (`lease_seconds`, the lease divided by one second, rounded down). (src: backend/queries/outbox.sql:21) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Claim) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_ConcurrentWorkersNeverShareARow) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaimNotifications_NeverTakesMoreThanItsLimit)
16. A row is claimed only by the loop for its channel, and is due when `failed_at IS NULL`, `available_at <= now()` and its lease is absent or past; a lease that runs out returns the row to the pool. (src: backend/queries/outbox.sql:21) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires)
17. The worker's defaults are: poll every 5 seconds, batch 4, lease 10 minutes, send timeout 1 minute, channel overrun 40 seconds, 31 attempts for `email` and `welcome`, 10 for `sla` and 8 for the other channels, failed rows kept 30 days; at start the batch is cut to `lease / (send timeout + overrun) - 1` (at least 1) if it would not fit inside the lease, with a WARN line "notification outbox: batch reduced to fit the lease". (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease)
18. Each channel loop drains: it claims again at once while a claim returns a full batch (and stops draining on a claim error), then waits for a wake (a channel of one for each loop, which never blocks the waker; a wake reaches every loop) or the poll tick. The hourly cleanup is a separate loop, and `Run` returns only when the sends in progress are settled; the ticket runner (only after a commit that wrote a row), the dispatcher, the split and the webhook fan-out each wake it after writing rows. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/server/notify/outbox.go#Worker.Wake) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops)
19. A delivered row is deleted; a row whose body cannot be decoded, or whose send panicked, is marked failed at once with no retry (the reasons are `undecodable event: ...` and `panic: ...`). A row for a channel this process has no loop for is not claimed, so it waits. A delete that fails after a send is logged ("notification outbox: delivered but not settled; it may be sent again") and the row is sent again after its lease. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_APanickingSendFailsItsRow)
20. A failed send is retried after 30 seconds, doubling per attempt and capped at 1 hour (30 s, 1 min, 2 min, 4 min, 8 min, 16 min, 32 min, then hourly); a failed send marks the row failed when the row's `attempts` (its claims, including a claim whose lease ran out without a send) has reached the channel's limit (31 for `email`, about 24 hours in all; 10 for `sla`, 8 for `webhook` and `verification`), or when the error wraps `notify.ErrPermanent` (a template that will not render, or a relay that answers `RCPT` with a 5xx whose text starts `5.1.1`, which includes 5.1.10: the mailbox does not exist). `email_headers_test.go` pins the mailbox case. The worker tells the send whether it is the last attempt (`notify.LastAttempt`) and which row it is (`notify.RowID`). (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff)
21. A receiver's `Retry-After` (as `notification.RetryAfterError`) postpones the retry when it is longer than the schedule, but never past 1 hour. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/webhook_queue_test.go#TestWorker_HonoursRetryAfterWithinTheCap)
22. Every error the worker stores in `last_error`, and the reason it logs when it gives up on a row, has anything shaped like an email address replaced by `[address]`, exactly once. (Errors a sender logs itself are outside this rule.) (src: backend/internal/server/notify/outbox.go#redactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsTheRawErrorExactlyOnce)
23. Settling uses a context detached from the worker's, so a shutdown mid-batch still deletes or reschedules a row that was sent. The send context is derived from that same detached context, so a shutdown does not cancel a send in flight; only the 1 minute send timeout ends it. Rows still queued at shutdown stay queued and are sent after the next start. (src: backend/internal/server/notify/outbox.go#Worker.deliver)
    > [!question] No test pins this.
24. Once an hour the worker deletes failed rows whose `failed_at` is older than 30 days. The first run is one hour after the worker starts, not at start. `TestRetryFailDelete` pins the store call: a failed row older than the cutoff is deleted and a newer one kept, and `TestNewWorker_KeepsFailedRowsThirtyDays` pins the 30-day default (`Worker.KeepFailed`). No test pins the hourly tick or the first run one hour after start. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/queries/outbox.sql:63) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete) (test: backend/internal/server/notify/outbox_test.go#TestNewWorker_KeepsFailedRowsThirtyDays) Until then an administrator can send failed `email` rows again (`POST /admin/email/resend-failed`): `failed_at`, `last_error` and `claimed_until` are cleared, `attempts` is 0 and `available_at` is now; `webhook` and `verification` rows are left. `created_at` is kept, so the send removes only guest links older than the mail (rule 26) and a newer mail's link keeps working. The send steps of rule 26 run again. With email off the request is refused `503 email_not_configured`, because rule 27 would delete the rows as sent. Newer than `verified_at`, so named here and not cited: `handleResendFailedEmail`, the `RequeueFailedEmail` query, `TestRequeueFailedEmail` and `handler_admin_resend_email_test.go`. (spec: DESIGN.md, section "Notifications (v1)")
25. The `email` channel's sender is `ChangeSplitter`, wrapping `StaffMailDispatcher`, wrapping `GuestLinkDispatcher`, wrapping `CCMailDispatcher`, wrapping `EmailDispatcher`. `NewEmailChannel` wraps the `EmailDispatcher` it is given in the inner three (`StaffMailDispatcher`, `GuestLinkDispatcher`, `CCMailDispatcher`), and `run` wraps that chain in the `ChangeSplitter` (`notify.NewChangeSplitter`); `webhook` is `WebhookDispatcher`; `verification` is `VerificationDispatcher`. Startup refuses a channel list without `verification` or a channel without a sender (`run` returns "wiring the notification outbox: ..."). (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel) (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
26. At send time the email channel runs in this order: a row with `StaffUserID` is given the account's current address, and is dropped (settled unsent) when the account is gone or cannot receive staff mail or no longer holds or can see the ticket (`StaffMailDispatcher`); a row with `GuestLink` that is not a copy's gets its guest link minted, or is settled unsent when nobody is left to send it to (`GuestLinkDispatcher`); a copy's row is prepared by the copy step, which settles it unsent when the copy's hourly mail budget is spent or when nobody is to be mailed, and retries it on an error (`CCMailDispatcher`); what is left is sent (`EmailDispatcher`). The decisions the copy step makes are in [[copy-recipients]]. (src: backend/internal/server/notify/staff.go#StaffMailDispatcher.Dispatch) (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#CCMailDispatcher.Dispatch) (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_ReadsTheAddressAtSendTime) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_SkipsAnAccountThatCannotReceiveItAnymore) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_SkipsAPersonWhoIsNoLongerEntitled) (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_PrepSendsOnlyWhatItDecides) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_ABudgetSpentIsLoggedAsSpent) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_CopyRowNeverGetsAGuestLink)
27. With email off (no complete mail server in force, or the Send email switch off) `EmailDispatcher.Dispatch` returns nil without sending, so the worker settles the row as delivered and deletes it. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/config/config.go#Config.EmailEnabled) (test: backend/internal/server/notify/permanent_test.go#TestDispatch_EmailOffSendsNothing) (test: backend/internal/server/notify/permanent_test.go#TestWorker_EmailOffSettlesTheRow)
28. A change's `email` row (one that carries `Kinds`) is split when the worker first takes it: the requester's mail and one mail per staff member become rows of their own, and the copy rows (rule 30) are added to them; a row without `Kinds` is sent as it is. The requester's mail is the change with `Type` set to the first of its kinds in the order created, reopened, resolved, replied, status_changed that is present (there is none for a change with no such kind or no recipient and no guest link) and with the copy fields removed. Child ids are `uuid.NewSHA1(parent id, key)` (rule 29), so a second split of the same row makes the same ids; outside the worker, where the context carries no row id, the child ids are random (`uuid.New()`). (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/internal/server/notify/staff.go#requesterMail) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_OneRowBecomesTheRequestersMailAndOnePerStaffMember) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ARowWithoutKindsIsSentAsItIs) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ASecondSplitOfTheSameRowQueuesNothingNew)
29. The key in a child id is `"staff:"` followed by the 16 bytes of the staff user id for a staff row, `"cc-notice"` for the requester's notice, `"cc-added:"` followed by the 16 bytes of the first copy id in `CCAdded` for an added-copy row, `"cc:"` followed by the 16 bytes of the first copy id in `CCMail` for a copy's mail, and `"requester"` otherwise, tested in that order. (src: backend/internal/server/notify/split.go#childKey)
    > [!question] No test pins this.
30. The copy rows of a change are built fresh from the change's ids, its tracking number, time and `CCFromCopy`, and nothing else of it (no payload, no guest link, no kinds, and no recipient except on the requester's notice): one row per copy in `CCMail`, except the copy who wrote the change, with `Type` the requester's template kind and `CCStaff` naming the staff the change mails; one `ticket.cc_added` row per copy in `CCAdded`; and one `ticket.cc_added` notice row to the requester, with `Recipient`, `CCAdded` and `CCRequesterGuest`, when `CCNotifyRequester` is set. A copy hears about a change only when the requester does: the copy rows for `CCMail` are made only when the change has a requester template kind and a `Recipient` or `GuestLink`, and the notice only when it has a `Recipient` or `GuestLink`; the added-copy rows are made whenever `CCAdded` is set. (src: backend/internal/server/notify/split.go#copyMails) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsNeverCarryAGuestLink) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsNameTheStaffMailed) (test: backend/internal/server/notify/split_test.go#TestSplit_TheNoticeCarriesTheGuestFlag)
31. The split is one transaction that first deletes the parent row and queues the children only if that delete removed a row; a failed lookup or insert leaves no child and the parent to be tried again; a change with nobody to mail still takes its parent. On an outbox that cannot split (any but the real one, or a call with no row id) the children are queued one at a time and the parent is left for the caller to settle. `Store.Split` is run again under the shared retry (rule 7) when Postgres aborts it for a deadlock. (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (src: backend/internal/server/notify/split.go#queueChildren) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitIsAllOrNothing) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_ConcurrentSplitsOfOneParentQueueOnce) (test: backend/internal/database/outboxstore/split_retry_test.go#TestStore_SplitRunsAgainAfterADeadlock) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ANotableChangeWithNobodyToMailIsSettled) (spec: DESIGN.md, section "3. The outbox write is inside the change's transaction")
32. A change's `webhook` row is fanned out into one row per enabled, unpaused hook that subscribes to one of its kinds and whose filter admits the ticket, with id `uuid.NewSHA1(parent id, hook id)` (the parent's id with the hook id's 16 bytes); outside the worker the ids are random. The fan-out is one transaction through the same `queueChildren` as the email split: `Store.Split` queues every hook's row and takes the parent, so a fan-out that fails queues nothing and the worker tries the whole again, and a parent already taken by an earlier run queues nothing.  (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/internal/server/notify/split.go#queueChildren) (src: backend/queries/outbox.sql:5) (test: backend/internal/server/notify/webhook_queue_test.go#TestFanOut_IsRepeatable) (test: backend/internal/server/notify/webhook_queue_test.go#TestFanOut_AFailedInsertLeavesNoChildAndEachHookIsSentOnce) (test: backend/internal/server/notify/webhook_fanout_pg_test.go#TestFanOut_ARerunOfATakenParentQueuesNothing) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEnqueue_ARepeatedIDIsIgnored)
33. A failure to list the enabled hooks, or to encode a hook's row, fails the whole fan-out, so the worker retries the change's `webhook` row. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut)
    > [!question] No test pins this.
34. A per-hook row is one delivery: its row id is the `X-GHD-Delivery` header on every attempt, and at each attempt the hook is read again and judged: a hook that is gone settles the row; then a disabled hook, a paused hook, a hook that no longer subscribes to any kind of the change, a URL whose SHA-256 differs from the row's, and a filter that no longer admits the ticket each settle the row without a send and mark a retrying history entry dropped. `ticket.cc_added` is never sent to a hook. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryKeepsOneDeliveryIDAndSendsTheHeaders) (test: backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestWebhook_NeverCarriesCCAdded)
35. Delivery is at least once: a worker that dies after sending and before settling sends the row again after its lease; a webhook receiver can drop the repeat by `X-GHD-Delivery`, and a repeated email is accepted. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (spec: DESIGN.md, section "How it works")
36. There is no ordering between events: rows are claimed by `available_at`, and two changes to one ticket can arrive out of order after a retry. (src: backend/queries/outbox.sql:21) (spec: DESIGN.md, section "8. Out of scope (not built)")
37. The admin email-health warning counts `email`, `welcome` and `verification` rows that carry a `last_error` and are either still retrying or failed in the last 24 hours, and shows the newest error; "newest" is by `COALESCE(failed_at, created_at)`. (src: backend/queries/outbox.sql:65) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEmailHealth) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEmailHealth_CountsFailedVerificationRows)
38. A chat hook's message for one event is built at each attempt from that hook's layout for the event's `Type`: the hook's own `MessageLayouts[Type]`, or `DefaultLayout(format, Type)` when it has none (absent is default; no default is stored). Only Slack, Teams and Discord have a layout; raw and JIRA hooks ignore a stored one. A layout is `Subject` (a switch: the subject on the header line) and an ordered list of lines from six fields (`classification`, `holder`, `priority`, `status`, `changes`, `reply`); `OfferedFields` is the ceiling per event (`status` only on `ticket.status_changed`, `ticket.resolved`, `ticket.closed` and `ticket.reopened`; `reply` only on events no later in `KindOrder` than `ticket.replied` and never on `ticket.created`) and `Validate` refuses a key that is not a webhook event, a line not offered for it, and a line listed twice. The default is `Subject` on, `classification` and `holder` on `ticket.created` for Slack and Teams (not Discord), then `changes`, then `reply` where offered. The names a `classification` or `holder` line shows are read from the database at the attempt by `withPlacement` from the ids the row holds, and only when the layout has such a line, so a layout without one costs no query; nothing read there is stored. When the hook's stored layouts do not decode, the default messages are sent and one WARN line "webhook layouts could not be read: sending the default messages" names the hook. The layout is read from the hook at the attempt and never from the row, so changing a layout changes rows already queued. (src: backend/internal/server/notify/layout.go#layoutFor) (src: backend/internal/server/notify/layout.go#DefaultLayout) (src: backend/internal/server/notify/layout.go#needsNames) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_Validate) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_Matrix) (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_ReproducesToday)
39. A request that carries an Idempotency-Key writes its claim (`idempotency_keys`) as the first statement of the create's or the reply's own transaction (`ticket.claim`, `Store.ClaimIdempotencyKey`), so the key and the change commit or roll back together; a key already taken refuses the change before anything else is written, so that attempt raises no event and queues no row. A replay (the door found the key, with the same request hash) answers with what the first request made and writes, audits, announces and mails nothing. (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/server/doors.go#Server.replayReply) (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_TheClaimCommitsWithTheTicket) (test: backend/internal/domain/ticket/idempotency_test.go#TestAddReplyClaimed_ATakenKeyWritesNoReplyAndNoReopen) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody)

## Edge cases

1. The change rolls back: no outbox row exists. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow)
2. A deadlock retry: only the committing attempt's events are queued. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ADeadlockRetryAnnouncesOnlyTheAttemptThatCommitted)
3. A collector that raised nothing writes no row. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_NothingRaisedWritesNothing)
4. A split outlasts the lease and a second worker splits the same parent: the second deletes nothing and queues nothing. (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitOfASettledParentQueuesNothing)
5. `Split` on a store built without a database handle: refused with an error ("splitting a notification needs a store built with NewWithDB"). (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitWithoutADatabaseHandleRefuses)
6. A staff lookup fails once during the split: the row is retried and the guest is mailed exactly once. A failed read of the followers or a group's members does the same, with nothing queued from a partial answer. The cost is that a lookup that keeps failing holds back every mail of the change, the requester's included, until the last attempt marks the row failed. (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AStaffLookupFailingOnceMailsTheGuestOnce) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AFailedFollowerOrGroupLookupRetriesTheRowAndMailsEveryoneOnce)
7. One channel fails and another succeeds for the same event: only the failing channel's row is retried. (test: backend/internal/server/notify/outbox_test.go#TestWorker_AFailingChannelDoesNotResendTheOther)
8. A guest-link event whose recipient is gone by send time: settled without mail. (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher) The log line carries the event and the ticket id, never the address. (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch)
9. An old-shape row queued before #506 (no `kinds`): decoded as a one-kind change and delivered as before. (test: backend/internal/domain/notification/codec_test.go#TestDecodeEvent_RowsInTheOldShape)
10. A hook disabled, deleted, unsubscribed, paused, re-pointed or re-filtered after its row was queued: the row is settled without sending. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_DisabledOrDeletedHookGetsNothing) (test: backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry)
11. One change seen end to end from the service through the runner and the worker: announced once and mailed once per person. (test: backend/internal/database/outboxstore/e2e_test.go#TestEndToEnd_AChangeIsAnnouncedOnceAndMailedOncePerPerson)
12. A change that adds a copy and also changes the ticket reaches a `*` hook under its ordinary kind and never names `ticket.cc_added`; a change whose only kind is `ticket.cc_added` is not delivered to a hook at all. (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestWebhook_NeverCarriesCCAdded)
13. The same change row split twice (a lease expiry after the split) queues nothing new the second time, copy rows included. (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh)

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
    E -->|"Split: requester, staff and copy rows"| T
    H -->|"fan-out: one row per hook"| T
    E --> M["StaffMail, GuestLink, CCMail, EmailDispatcher: SMTP"]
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
    W->>DB: ClaimNotifications(channel, limit, lease)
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

One turn of a channel loop. (src: backend/internal/server/notify/outbox.go#Worker.deliver)

```mermaid
sequenceDiagram
    participant S as Service
    participant R as txrunner
    participant DB as Postgres
    S->>R: InTx(fn)
    R->>DB: BEGIN
    R->>S: fn(stores, collector)
    S-->>R: nil, events raised
    R->>DB: INSERT outbox rows, one per carrying channel
    R->>DB: COMMIT
    alt COMMIT fails
        R-->>S: ErrCommitUnknown wrapping the cause
    else COMMIT succeeds
        R->>R: wake the worker if a row was written
    end
```

One ticket change: the rows and the change commit together, and a failed commit is reported
as an unknown outcome. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)

**A change of requester raises an event only when it asks to mail the new requester (#857, #1124).** Without that it writes no webhook delivery, no outbox row and no mail; its record is the `requester_changed` audit entry, written in the same transaction. With it, one internal `ticket.requester_changed` event is queued in the same transaction, and the worker makes one mail of it, for the new requester. No webhook row is written.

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
`NewWorker`. Email is only sent when a complete mail server is in force and the Send email switch is on
([[env-vars#SMTP_HOST]], [[env-vars#SMTP_FROM]], [[settings-keys#smtp_enabled]]); the outbox still queues `email` rows when
email is off, and the worker settles them as delivered (rule 27). `sla_alerts_enabled`
decides whether the SLA sweep raises events ([[settings-keys]]). Settings read at send time
by the senders (the staff email overrides, and the copy switch `ticket_cc_enabled`) are
described in [[notifications-and-email]] and [[copy-recipients]].

## Events and audit

- Event names (27, the `EventType` constants): the seventeen kinds in rule 3, plus `ticket.cc_added`, `ticket.requester_changed` (#1124, internal), `guest.link_resent`,
  `registration.verify`, `password.reset_requested` and the worker-made
  `staff.assigned`, `staff.requester_replied`, `staff.reopened`, `staff.sla_breached` and
  `staff.sla_at_risk`. (src: backend/internal/domain/notification/notification.go#EventType)
- The webhook event list is `notification.WebhookEvents` (the same seventeen names as
  `KindOrder`); `ticket.followed` and `ticket.unfollowed` reach only a hook that names them.
  (src: backend/internal/domain/notification/channels.go#OptInWebhookEvents)
- The outbox code writes no audit entries; the change's own audit entry is written by its
  service in the same transaction.

## Security notes

- The outbox row never holds a guest's raw token: the guest link is created by the email
  channel at send time. (src: backend/internal/domain/notification/codec.go#ErrRawGuestToken)
- A staff member's address is never stored in a row; it is read at send time, so a disabled
  or deleted account is skipped. A copy recipient's address is not stored either: a copy row
  holds the copy's id and the address is read when the copy is mailed. These are the only
  addresses the rule covers. An email row holds the recipient address (`Recipient`: a
  requester's or guest's address) and the ticket subject (`Subject`), and a `verification`
  row for a password-reset request holds the address typed on the request. A row that sends is
  deleted at once. A failed email or verification row keeps its address and subject until the
  30-day cleanup in rule 24 deletes it. Only a per-hook webhook row is rewritten to drop its
  content when its last attempt fails (`WebhookDispatcher.scrubFailedRow`, which is the only
  caller of `RewriteEvent`). (src: backend/internal/domain/notification/codec.go#outboxRecord) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.scrubFailedRow)
- A change's own `webhook` row, before the fan-out takes it, has the same body as the change's
  `email` row, because the runner encodes the event once and writes that body for every
  channel that carries it; it can therefore hold `Recipient` and `Subject`. The fan-out
  deletes it in the same transaction that queues the per-hook rows. Nothing rewrites it if the
  fan-out itself fails on all eight attempts: the failed row then keeps its body for 30 days.
  (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue)
  > [!question] No test pins this.
- The per-hook webhook rows hold no address: `rowFor` clears `Recipient` and the guest-link flag, and removes the payload keys `guest_email` and `reporter_email`; a raw hook's row keeps only the ids its kinds need. (src: backend/internal/server/notify/webhook_body.go#rowFor) (test: backend/internal/server/notify/webhook_queue_test.go#TestFanOut_StoredEventHoldsNoAddressOrContent)
- A per-hook row stores a SHA-256 fingerprint of the hook URL, never the URL, because a URL
  can carry a token. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL)
- Delivery errors are stored and logged with addresses redacted (rule 22).
- Moving delivery off the request removed a timing signal on guest resend (a match used to
  dial SMTP, a miss did not).

## Tests that pin it

- `backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent`: one event per change and per ticket.
- `backend/internal/domain/notification/changes_test.go#TestChanges_OneEventPerTicket`: the collector keeps tickets apart.
- `backend/internal/database/outboxstore/split_retry_test.go#TestStore_SplitRunsAgainAfterADeadlock`: the split uses the shared retry.
- `backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AWildcardHookGetsOneDeliveryPerChange`: one delivery per change per hook.
- `backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete`: the three settle statements.
- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown`: a failed commit is an unknown outcome.
- `backend/internal/domain/notification/cc_event_test.go#TestEventCodec_RoundTripsCCFields`: the copy fields survive the outbox.
- `backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh`: the copy rows a change is split into.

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
- [x] Architecture: the outbox write is in the change's transaction; a failed commit is `ErrCommitUnknown`; the worker's claim, lease, retry schedule and cleanup are stated; the email channel's send steps are in order

## Open questions

> [!question] DESIGN.md "Ticket Events: One Change, One Event", "How it works", says: "Two
> events are not changes to a ticket and have no transaction to join: `guest.link_resent` (a
> guest asking for a new link) and `registration.verify` (signup mail). They are still
> dispatched after their own write through `notify.OutboxDispatcher`, on a context that cannot
> be cancelled. Neither is a webhook event." DESIGN.md "7. Events that are not ticket changes"
> opens: "`guest.link_resent` and `registration.verify` are not changes to a ticket." The
> comment on `OutboxDispatcher` says: "It remains for the two events that are not changes to a
> ticket, the guest link resend and the signup verification, which have no transaction to
> join." In code a third producer uses it: `passwordreset.Service` queues
> `password.reset_requested` on the `verification` channel the same way, and DESIGN's
> "Consumers" table does describe that event.

> [!question] DESIGN.md "How it works", step 4, says: "The `email` channel is `ChangeSplitter`,
> wrapped around `StaffMailDispatcher`, wrapped around `GuestLinkDispatcher`, wrapped around
> `EmailDispatcher` (`cmd/server/main.go`)." Step 2 says `email` is written "when there is a
> requester recipient, a guest link, a staff user, or the change may mean staff mail". The
> comment on `NewEmailChannel` says: "NewEmailChannel is the send side of the email channel, in the order the
> worker runs it: a staff row gets its address at send (#441), a guest's link is minted
> (#164), a copy's mail is prepared (#696), and what is left is sent. The server wires the channel through here, so a test can drive
> the same chain." The comment in `Carries` says: "A copy recipient has no address here either: it is read when the copy is
> sent (#696)." In code the chain has a fifth step, `CCMailDispatcher`, and a copy is a fifth
> reason for an `email` row.
