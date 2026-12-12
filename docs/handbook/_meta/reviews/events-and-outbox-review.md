---
title: Review of events-and-outbox
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Review of events-and-outbox

Accuracy review of the note `events-and-outbox` (folder `10-architecture`), read against the
code at the pinned commit and against a scratch database built from every migration.
Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 35 claims checked: 0 wrong, 3 imprecise, 0 unverifiable (9%).

Every number in the note is right: poll 5 seconds, batch 4, lease 10 minutes, send timeout
1 minute, overrun 40 seconds, 8 attempts, backoff 30 seconds doubling to 1 hour, failed rows
kept 30 days, cleanup hourly. The table matches the catalog column for column. The three
imprecise claims each drop a condition the code has; two of them change behaviour for a
rebuilder (which raises are dropped, and how a staff child row's id is derived).

The checker reports 0 errors for this note.

## Schema check against the catalog

Scratch database `hb_rev_arch5`, all `*.up.sql` applied in order, then dropped. 46 tables.
`\d notification_outbox` gave:

- `id uuid not null` (primary key), `channel text not null`, `event jsonb not null`,
  `created_at timestamptz not null default now()`, `available_at timestamptz not null default now()`,
  `claimed_until timestamptz` null, `attempts integer not null default 0`, `last_error text` null,
  `failed_at timestamptz` null.
- Indexes: `notification_outbox_pkey`, `notification_outbox_due_idx (available_at) WHERE failed_at IS NULL`,
  `notification_outbox_failed_idx (failed_at) WHERE failed_at IS NOT NULL`.
- No CHECK constraint, no foreign key.

The note's column table and index list match exactly. Only migration `000031` touches the table.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Nine columns with the stated types, nullability and defaults (Data) | TRUE | Catalog, above | Add one line: "no CHECK on `channel`, no foreign keys". |
| 2 | Two partial indexes as stated (Data) | TRUE | Catalog, above | none |
| 3 | Merge rules: kinds a set in `KindOrder`; first "from", last "to"; last `Ticket`; later payload keys win; last non-empty strings; flags OR; first non-nil actor; first raise's time (rule 2) | TRUE | `Changes.Raise` | Gap: `SLA` is the last non-nil one; the strings are exactly `TrackingNumber`, `Recipient`, `Subject`, `StatusName`; the flags are `GuestLink`, `FollowUp`, `FromRequester`, `SuppressStaffMail`, `RoutedAssignment`. Name them. |
| 4 | `KindOrder` has the 17 names in the stated order; `Type` is the first kind; unknown sorts last (rule 3) | TRUE | `KindOrder` and the `EventType` constants in `notification.go`; `sortKinds` | none |
| 5 | "A raise with no kinds is dropped" (rule 4) | IMPRECISE | `Raise` first does `if len(ev.Kinds) == 0 && ev.Type != "" { ev.Kinds = []EventType{ev.Type} }`. Only a raise with no kinds **and** no type is dropped. | See fix 1 |
| 6 | Change fields are `status_id`, `assignee_user_id`, `assignee_group_id`, `priority`, `category_id`, `type_id`, `item_id`; `TicketState` holds those plus `reopen_count` (rule 5) | TRUE | Every `IDChange` and `ValueChange` call in non-test code; `TicketState` struct | none |
| 7 | One row per event per carrying channel, on the transaction's connection, fresh UUID (rule 6) | TRUE | `Runner.enqueue`: `uuid.New()`, `notification.Carries` | none |
| 8 | Channels are exactly `email`, `webhook`, `verification`; one list feeds runner and dispatcher (rule 7) | TRUE | `outboxChannels`; `main.go` passes it to both `txrunner.New` and `NewOutboxDispatcher` | none |
| 9 | Which channel carries which event (rule 8) | IMPRECISE | `Carries`: the staff-mail arm is `len(ev.Kinds) > 0 && ev.MailsStaff()`, so an event without `Kinds` never gets an `email` row for that reason alone. Also a channel name `Carries` does not know returns true. | See fix 2 |
| 10 | Staff mail kinds and `SuppressStaffMail` (rule 9) | TRUE | `Event.MailsStaff`; `SuppressStaffMail` is set only in `raiseUnassigned` | none |
| 11 | Dedicated JSON record; `EncodeEvent` refuses a raw guest token (rule 10) | TRUE | `outboxRecord`, `EncodeEvent` returns `ErrRawGuestToken` | none |
| 12 | `OutboxDispatcher` detaches the context, logs event, ticket id and channel on failure, returns the first error (rule 11) | TRUE | `OutboxDispatcher.Dispatch` | none |
| 13 | Claim: `FOR UPDATE SKIP LOCKED` in a materialised CTE ordered by `available_at`; sets `claimed_until = now() + lease`, `attempts + 1` (rule 12) | TRUE | `backend/queries/outbox.sql:21` to `:35` | none |
| 14 | Due means `failed_at IS NULL`, `available_at <= now()`, lease absent or past (rule 13) | TRUE | `outbox.sql:23` to `:25` (`claimed_until < now()`) | none |
| 15 | Defaults: poll 5 s, batch 4, lease 10 min, send timeout 1 min, overrun 40 s, 8 attempts, keep failed 30 days (rule 14) | TRUE | `NewWorker` | none |
| 16 | Batch cut to `lease / (send timeout + overrun) - 1`, at least 1 (rule 14) | TRUE | `Worker.safeBatch`: `max(1, min(w.Batch, int(w.Lease/perSend)-1))`. With the defaults that is 5, so 4 stands. | none |
| 17 | Drain loop, then wake, poll tick or hourly cleanup tick; four wakers (rule 15) | TRUE | `Worker.Run`; wakes in `runOnce` (txrunner), `OutboxDispatcher.Dispatch`, `ChangeSplitter.queue`, `WebhookDispatcher.fanOut` | none |
| 18 | Delivered row deleted; unknown channel, undecodable body or panic fail at once (rule 16) | TRUE | `Worker.deliver` | none |
| 19 | Retry after 30 s doubling to a 1 hour cap: 30 s, 1, 2, 4, 8, 16, 32 min; eighth failure or `ErrPermanent` fails the row (rule 17) | TRUE | `defaultBackoff`; `if errors.Is(err, ErrPermanent) or row.Attempts >= w.MaxAttempts` | Note that "eighth failure" means the eighth **claim**: a lease that ran out without a send also counts, as the Data table says. |
| 20 | `Retry-After` honoured when longer than the schedule, capped at 1 hour (rule 18) | TRUE | `deliver`: `ra.After > delay` then `min(ra.After, maxRetryAfter)` | none |
| 21 | Addresses replaced by `[address]`, once (rule 19) | TRUE | `redactAddresses`; `fail` redacts, `Retry` path redacts once | none |
| 22 | Settling on a detached context (rule 20) | TRUE | `settle := context.WithoutCancel(ctx)` | Gap: the send context is derived from `settle` too, so a shutdown does not cancel a send in flight; only the 1 minute timeout ends it. |
| 23 | Hourly delete of failed rows older than 30 days (rule 21) | TRUE | `cleanup := time.NewTicker(time.Hour)`; `outbox.sql:62` `failed_at < $1` | none |
| 24 | Sender chain per channel; start refuses a list without `verification` or a channel without a sender (rule 22) | TRUE | `main.go` `outboxSenders`; `checkOutboxWiring` | none |
| 25 | Child ids `uuid.NewSHA1(parent id, "requester")` and `uuid.NewSHA1(parent id, "staff:" + user id)` (rule 23) | IMPRECISE | `childKey`: `append([]byte("staff:"), ev.StaffUserID[:]...)`. The user id is its 16 raw bytes, not its text form. | See fix 3 |
| 26 | A row without `Kinds` is sent as it is (rule 23) | TRUE | `ChangeSplitter.Dispatch` | none |
| 27 | Split deletes the parent first and queues children only if the delete removed a row (rule 24) | TRUE | `Store.splitOnce`: `TakeNotification`, `if took == 0 { return nil }` | none |
| 28 | Fan-out: one row per enabled, unpaused, subscribed hook whose filter admits the ticket; id `uuid.NewSHA1(parent id, hook id)`; repeat id ignored (rule 25) | TRUE | `WebhookDispatcher.fanOut` (`hook.ID[:]`, raw bytes); `outbox.sql:5` `ON CONFLICT (id) DO NOTHING` | Say "the hook id's 16 bytes". |
| 29 | Per-hook row re-judged at each attempt (rule 26) | TRUE | `deliverQueued` re-reads the hook and checks enabled, paused, subscription and `TargetURLHash` | The note lists subscription, URL fingerprint and filter; enabled and paused are checked first. |
| 30 | Email-health query (rule 29) | TRUE | `outbox.sql:65` to `:75` | "Newest" is by `COALESCE(failed_at, created_at)`. |
| 31 | Seventeen kinds plus three non-ticket events plus five `staff.*` (Events and audit) | TRUE | `notification.go` constants | none |
| 32 | `scrubFailedRow` is the only caller of `RewriteEvent` (Security notes) | TRUE | One call site, `webhook.go` | none |
| 33 | A per-hook row stores a URL fingerprint, not the URL (Security notes) | TRUE | `perHook.TargetURLHash = urlHash(hook.URL)`; record field `webhook_url_sha256` | This bullet has no citation. Add `fanOut`. |
| 34 | No environment variable or setting tunes the worker (Configuration) | TRUE | `main.go` calls `NewWorker` and sets no field | none |
| 35 | Open question: a third producer uses `OutboxDispatcher` | TRUE | `main.go` passes `dispatcher` to `passwordreset.NewService`; the doc comment on `OutboxDispatcher` still says "the two events" | Real question; keep. |

## Gaps a rebuilder would have to guess

1. The JSON field names of the stored record. The note says the body is "a dedicated JSON
   record" but lists no keys. A rebuilder needs them to read rows written by the present
   version: `type`, `ticket_id`, `actor_id`, `payload`, `occurred_at`, `tracking_number`,
   `recipient`, `subject`, `status_name`, `guest_link`, `follow_up`, `sla`, `kinds`, `changes`,
   `ticket`, `webhook_id`, `webhook_url_sha256`, `staff_user_id`, `from_requester`,
   `suppress_staff_mail`, `routed_assignment`, `staff_reason`, and the read-only legacy keys
   `attrs`, `assignee_user_id`, `assignee_group_id`. This is the largest gap.
2. The webhook fan-out does not delete its parent row in a transaction as the split does. The
   parent is settled by the worker when `fanOut` returns nil; if any enqueue fails, the parent
   is retried and the repeated ids are ignored. The note describes the split's guard and is
   silent on why fan-out needs none.
3. `fanOut` and `ChangeSplitter.queue` fall back to `uuid.New()` when there is no row id in the
   context (outside the worker).
4. The first hourly cleanup is one hour after start, not at start.
5. The claim's lease is passed in whole seconds (`lease_seconds` as an integer).

## Diagram check

- Flowchart: producers, collector, runner, `OutboxDispatcher`, table, worker, three senders,
  split and fan-out writing back, SMTP and hook POST. Matches `main.go` and `Worker.RunOnce`.
  The node "StaffMail, GuestLink, EmailDispatcher" is in the wrapping order of the code.
- Sequence: claim, attempts already incremented, dispatch with a 1 minute timeout, then delete,
  fail or reschedule. Matches `Worker.deliver`. The fail branch also clears `claimed_until`;
  the diagram leaves that out, which is harmless.

## Required fixes

1. Rule 4, old: "A raise with no kinds is dropped, so a change that turned out to change
   nothing ... writes no row."
   New: "A raise with no `Kinds` takes its `Type` as its one kind; a raise with neither is
   dropped, so a change that turned out to change nothing ... writes no row."
2. Rule 8, old: "`email` when the event has a recipient, a guest-link flag, a staff user, or a
   kind that may mean staff mail".
   New: "`email` when the event has a recipient, a guest-link flag or a staff user, or when it
   carries `Kinds` and one of them may mean staff mail". Add: "A channel name `Carries` does
   not know carries every event."
3. Rule 23, old: "`uuid.NewSHA1(parent id, "staff:" + user id)`".
   New: "`uuid.NewSHA1(parent id, "staff:" followed by the 16 bytes of the user id)`".
4. Add the stored record's field list (gap 1), as a table.
5. Add a citation to the URL-fingerprint bullet in Security notes.

## What I could not check

- I did not run the cited tests; the checker confirms they exist.
- `StaffMailDispatcher`, `StaffFanout` and the filter logic (`admits`, `subscribedKind`) were
  not read; who is mailed is out of this note's scope.
- Edge cases 3 to 10 were checked only by test name and by the code path they exercise.
