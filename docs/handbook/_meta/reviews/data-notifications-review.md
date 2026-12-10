---
title: "Review: data-notifications"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-notifications

Accuracy review of [[data-notifications]] at the pinned commit. Zero-tolerance area (data model).

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two minor imprecise items (a frontmatter omission and one
diagram label). All four column tables, every CHECK, every index and every foreign key match the
database. The webhook secret and paused rules and the email template override rules match the code.

Counts: 29 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: scratch database built from all 75 up files; catalogue read for the four tables. Code read
in `backend/queries/outbox.sql`, `auth.sql` (webhook statements), `webhook_deliveries.sql`,
`backend/internal/server/notify/outbox.go`, `backend/cmd/server/outbox_wiring.go`,
`backend/internal/server/handler_admin_credentials.go`, `backend/internal/database/authstore/authstore.go`,
`backend/internal/database/emailtemplatestore/emailtemplatestore.go`,
`backend/internal/server/notify/templates.go`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `notification_outbox` column table (9 columns); `id` has no default | outbox | TRUE | catalogue | none |
| 2 | Rule 1: every outbox column except `claimed_until`, `last_error`, `failed_at` is NOT NULL | Rules 1 | TRUE | `attnotnull` | none |
| 3 | Two partial indexes: due on `(available_at) WHERE failed_at IS NULL`, failed on `(failed_at) WHERE failed_at IS NOT NULL` | outbox | TRUE | `pg_indexes` | none |
| 4 | No foreign key, CHECK or trigger on the outbox | outbox | TRUE | `pg_constraint` has only the primary key | none |
| 5 | Enqueue with a repeated id is a no-op | outbox | TRUE | `ON CONFLICT (id) DO NOTHING` | none |
| 6 | Claim: `FOR UPDATE SKIP LOCKED`, sets `claimed_until` to now plus the lease, adds one to `attempts`; no `attempts` condition | outbox | TRUE | `ClaimNotifications` | none |
| 7 | Channels are `email`, `webhook`, `verification` | Concepts | TRUE | `outbox_wiring.go#outboxChannels` | none |
| 8 | Worker constants: 5-second poll, batch 4, 10-minute lease, 1-minute send timeout, 40-second overrun, 8 attempts, failed rows kept 30 days | Configuration | TRUE | `outbox.go#NewWorker` | none |
| 9 | Backoff 30 seconds, doubling, capped at one hour; `Retry-After` capped at one hour | outbox | TRUE | `defaultBackoff`, `maxRetryAfter = time.Hour` | none |
| 10 | Give up after eight attempts or at once on a permanent error | outbox | TRUE | `errors.Is(err, ErrPermanent) or row.Attempts >= w.MaxAttempts` | none |
| 11 | Cleanup runs once an hour | outbox | TRUE | `time.NewTicker(time.Hour)` in `Worker.Run` | none |
| 12 | `EmailOutboxHealth` counts `email` and `verification` rows with a `last_error`, still retrying or failed in the last 24 hours | Readers | TRUE | query text | none |
| 13 | Diagram label "send fails, available_at moves back by the backoff" | outbox diagram | IMPRECISE (wording) | `RetryNotification` sets `available_at` to a later instant | "available_at moves later by the backoff" |
| 14 | `webhook_configs` column table (12 columns) | webhook_configs | TRUE | catalogue | none |
| 15 | Four CHECKs on `webhook_configs`: payload format (5 values), last-delivery status (0 or 100 to 999), last-delivery error (8 values with `''`), ticket filter is an object | webhook_configs | TRUE | `pg_get_constraintdef` | none |
| 16 | `api_key_id` has no foreign key | webhook_configs, Rules 8 | TRUE | no `f` row on `webhook_configs` | none |
| 17 | A non-blank secret is at least 16 characters; blank is allowed | webhook_configs | TRUE | `minWebhookSecretRunes = 16`, counted with `utf8.RuneCountInString`; answer is 400 `secret_too_short` | none |
| 18 | The secret is never serialised to JSON | webhook_configs | TRUE | `WebhookConfig.Secret` is tagged `json:"-"` | none |
| 19 | Paused: `api_key_id` set and no live key; live means the row exists, has not expired by the application's clock, and the owner is neither deleted nor disabled; computed on read | Concepts, Lifecycle | TRUE | `ListPausedWebhookIDs` takes `now` as an argument and joins `api_keys` to `users` | none |
| 20 | A new URL clears `api_key_id`; the query clears the last-delivery result; the store deletes the history | Lifecycle | TRUE | `webhookPatch.applyTo` sets `after.APIKeyID = nil`; `UpdateWebhookConfig` CASE on `url = $2`; `Store.UpdateWebhook` calls `DeleteWebhookDeliveries` when the URL differs | none |
| 21 | `ReapproveWebhookConfig` sets `api_key_id` to NULL | Lifecycle | TRUE | `auth.sql:183` | none |
| 22 | `webhook_deliveries` column table (11 columns); `attempts` default 1; `status` default 0 | deliveries | TRUE | catalogue | none |
| 23 | Four CHECKs on deliveries, including `(result = 'dropped') = (drop_reason <> '')` | deliveries, Rules 4 | TRUE | `pg_get_constraintdef` | none |
| 24 | `result` has nine values with `dropped`; `drop_reason` has six reasons plus `''` | deliveries | TRUE | `pg_get_constraintdef` | none |
| 25 | Upsert adds one to `attempts` and clears `drop_reason`; a drop changes only a row that is still retrying and does not add an attempt | deliveries | TRUE | `UpsertWebhookDelivery`, `MarkWebhookDeliveryDropped ... AND retrying` | none |
| 26 | History keeps the newest 25 per hook, set in the application | deliveries | TRUE | `WebhookHistoryLimit = 25`; `PruneWebhookDeliveries` takes `keep_n` | none |
| 27 | `email_template_overrides` column table; `name <> ''` CHECK; `updated_by` SET NULL; `html` nullable from `000058` | overrides | TRUE | catalogue | none |
| 28 | Subject at most 200 bytes, body at most 8 KiB; an empty HTML part is stored as NULL; the save takes two advisory locks, locks the row, then upserts or deletes and audits in one transaction | overrides | TRUE | `MaxSubjectBytes = 200`, `MaxBodyBytes = 8 * 1024`; `sql.NullString{Valid: next.HTML != ""}`; `Store.update` calls `LockEmailTemplateName` twice, then `LockEmailTemplateOverride` | none |
| 29 | Frontmatter `migrations` list | frontmatter | IMPRECISE | the list omits `"000001"`, which creates `webhook_configs` (the note says so in its body) | add `"000001"` and put the list in order |

## Diagram check

- **erDiagram**: `webhook_deliveries` to `webhook_configs` CASCADE, `email_template_overrides` to
  `users` SET NULL, a dotted `api_key_id`, and the outbox alone. Matches `pg_constraint`. Pass.
- **stateDiagram** (outbox row): Queued, Claimed, Failed and the deletes match `ClaimNotifications`,
  `RetryNotification`, `FailNotification`, `DeleteNotification` and the hourly cleanup. One label to
  reword (claim 13). Pass.

## Gaps a rebuilder would have to guess

1. The JSON field names of the encoded outbox event. The note lists what the record holds in words;
   the key names are in `codec.go#outboxRecord` and are not given. If [[events-and-outbox]] holds
   them, link the heading.
2. The lock keys of the email template save: the first advisory lock is taken on the fixed string
   `*all saves*`, the second on the template name. The note says "two advisory locks" only.
3. The secret length is counted in characters (runes), not bytes. The note says "characters",
   which is right; say "counted in characters, not bytes" so nobody uses a byte length.

## Open questions in the note

All are real. I confirmed that no non-test writer passes a non-NULL `api_key_id` on the create
path that I read (`handleCreateWebhook`), that the claim statement has no `attempts` condition,
and that `webhookPatch.applyTo` clears `api_key_id` on a URL change, which the `000050` comment
does not mention.

## Required fixes

1. Frontmatter: add `"000001"` to `migrations`.
2. Outbox diagram: "moves back" becomes "moves later".

## What I could not check

- The fan-out, the split and `scrubFailedRow` were not traced line by line.
- `RecordWebhookDelivery` (the last-delivery columns, and "an older attempt does not overwrite a
  newer") was not read beyond its first lines.
- I did not run the named tests. Each named test function exists.
