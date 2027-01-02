---
title: Notification tables
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000031_notification_outbox.up.sql
  - backend/internal/database/migrations/000026_webhook_payload_format.up.sql
  - backend/internal/database/migrations/000034_webhook_last_delivery.up.sql
  - backend/internal/database/migrations/000037_webhook_deliveries.up.sql
  - backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql
  - backend/internal/database/migrations/000088_webhook_message_layouts.up.sql
  - backend/internal/database/migrations/000050_api_keys_created_by.up.sql
  - backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql
  - backend/internal/database/migrations/000057_email_template_overrides.up.sql
  - backend/internal/database/migrations/000058_email_template_html.up.sql
  - backend/internal/database/migrations/000078_secrets_at_rest.down.sql
  - backend/queries/outbox.sql
  - backend/queries/webhook_deliveries.sql
  - backend/queries/auth.sql
  - backend/queries/email_templates.sql
  - backend/internal/database/outboxstore/outboxstore.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/database/emailtemplatestore/emailtemplatestore.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/domain/notification/codec.go
  - backend/internal/domain/notification/channels.go
  - backend/internal/domain/notification/message_layout.go
  - backend/internal/server/notify/layout.go
  - backend/internal/domain/emailtemplate/emailtemplate.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/split.go
  - backend/internal/server/notify/email.go
  - backend/internal/server/notify/webhook.go
  - backend/internal/server/notify/webhook_body.go
  - backend/internal/server/notify/templates.go
  - backend/internal/server/notify/html_validate.go
  - backend/internal/server/notify/html_joined.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_webhooks.go
  - backend/internal/server/credentials_audit.go
design_sections:
  - Notifications (v1)
  - Webhooks (C-08, DE-7, C-15)
  - "Ticket Events: One Change, One Event"
migrations: ["000001", "000026", "000031", "000034", "000037", "000038", "000050", "000051", "000057", "000058", "000078", "000088"]
openapi_tags: ["Admin: Webhooks", "Admin: Email templates"]
aliases: [notification tables, outbox tables, webhook tables]
---
# Notification tables

These four tables carry messages out of the help desk. `notification_outbox` holds one event waiting for,
or failed at, one delivery channel. `webhook_configs` holds one webhook target and its filters.
`webhook_deliveries` holds the history of each webhook delivery. `email_template_overrides` holds an
administrator's edited wording for an email template. The outbox is written in the same transaction as
the change that raised the event, and a worker sends from it afterwards. The design is in
[[events-and-outbox]]. The features that use the tables are [[notifications-and-email]],
[[email-templates]] and [[webhooks]].

```mermaid
erDiagram
    webhook_configs ||--o{ webhook_deliveries : "webhook_id CASCADE"
    api_keys |o..o{ webhook_configs : "api_key_id, no foreign key"
    users |o--o{ email_template_overrides : "updated_by SET NULL"
    notification_outbox {
        uuid id PK
    }
```

Caption: the four tables and their relations. `notification_outbox` has no foreign key, and `webhook_configs.api_key_id` deliberately has none. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:23) (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:25) (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:20)

## Scope

In: the four tables, their columns, keys, constraints, indexes and migrations; the stores and query files
that write them; the rules the database enforces and the rules only the application enforces; what the
rows hold, and how long they live.
Out: which event a change raises and how the worker splits or fans out rows ([[events-and-outbox]]); the
webhook body formats ([[webhook-payloads]]); the mail wording ([[email-templates]]); the settings that
turn mail on ([[settings-keys]]).

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks.

## Concepts

- **Channel**: a named consumer of outbox rows. The channels are `email`, `webhook`, `verification`, `welcome` (the account-created mail of a CSV import) and `sla` (a new ticket's SLA record retry, which messages nobody).
  The list is built in one place. (src: backend/cmd/server/outbox_wiring.go#outboxChannels)
- **Row**: one `notification_outbox` row. It is one event for one channel.
- **Per-hook row**: a `webhook` row that the fan-out made for one enabled hook. Its id is derived from the
  parent row and the hook id. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut)
- **Split**: the worker turns one `email` row for a change into one row for the requester, one row for
  each staff member mailed, and the copy rows: one per copy recipient mailed about the change, one per copy
  added, and one notice to the requester when a copy was added on their behalf ([[copy-recipients]]). The
  new rows are queued and the change's row is deleted in one transaction. (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/internal/server/notify/split.go#copyMails) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split)
- **Delivery**: one webhook event to one hook. Its id is the `X-GHD-Delivery` header, and it is also the id
  of the per-hook row. Retries reuse the id. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued)
- **Paused hook**: a hook whose API key is gone, expired, or owned by a disabled or deleted user, or whose
  stored signing secret is sealed and does not open under the server's key. The state is computed when the
  hook is read. It is not stored. The reasons the API gives are "Its API key, or that key's owner, is no
  longer active" and "Its signing secret cannot be read; set a new one"; a hook paused for both shows the
  second. (src: backend/queries/auth.sql:198) (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/authstore/authstore.go#markPaused)
- **Dropped delivery**: a queued retry that the worker no longer sends, because the hook was switched off,
  unsubscribed, re-pointed, filtered out, paused, or cannot be built. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued)
- **Override**: one stored edit of a template. No row means the template as shipped. (src: backend/internal/domain/emailtemplate/emailtemplate.go#Override)

## notification_outbox

One row is one event waiting for, or failed at, one delivery channel. A delivered row is deleted. A row
that is given up on stays for 30 days, then the worker deletes it.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | none | primary key; the application supplies it | 000031 |
| `channel` | `text` | no | none | none in the database; the application uses `email`, `webhook`, `verification`, `welcome` or `sla` | 000031 |
| `event` | `jsonb` | no | none | none in the database; the encoded event, see below | 000031 |
| `created_at` | `timestamptz` | no | `now()` | none | 000031 |
| `available_at` | `timestamptz` | no | `now()` | none; the row is not claimed before this instant | 000031 |
| `claimed_until` | `timestamptz` | yes | none | lease end; NULL when no worker holds the row | 000031 |
| `attempts` | `integer` | no | `0` | none; counts claims | 000031 |
| `last_error` | `text` | yes | none | none; the error text with addresses redacted | 000031 |
| `failed_at` | `timestamptz` | yes | none | set when the worker gives up on the row | 000031 |

The `event` JSON carries the copy fields of a ticket change that mails copy recipients: `cc_mail` and `cc_added` (the copies mailed about the change, and the copies the change added), and `cc_notify_requester`, `cc_requester_guest`, `cc_writer`, `cc_staff` and `cc_from_copy` (each left out of the JSON when empty, so a change without copies carries none of them). A row for the email channel is carried when the event has `cc_mail`, `cc_added` or `cc_notify_requester`, even when no other recipient is set. (src: backend/internal/domain/notification/codec.go#outboxRecord) (src: backend/internal/domain/notification/channels.go#Carries)

- **Primary key**: `notification_outbox_pkey` on `id`. A repeated id is refused by the key. The enqueue
  statement turns the repeat into a no-op. (src: backend/queries/outbox.sql:1)
- **Indexes**: `notification_outbox_due_idx` on `(available_at)` WHERE `failed_at IS NULL`, the worker's claim.
  `notification_outbox_failed_idx` on `(failed_at)` WHERE `failed_at IS NOT NULL`, the cleanup. (src: backend/internal/database/migrations/000031_notification_outbox.up.sql:27) (src: backend/internal/database/migrations/000031_notification_outbox.up.sql:30)
- **Foreign keys**: None.
- **CHECK constraints**: None.
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Migrations**: only `000031` touches the table. It creates the table and both indexes, and the table is unchanged since. (src: backend/internal/database/migrations/000031_notification_outbox.up.sql:14)
- **Writers**: the ticket runner, which runs `EnqueueNotification` itself on the change's own transaction (`Runner.enqueue`, one row for each channel that carries the event); `outboxstore.Store.Enqueue` (`EnqueueNotification`), which the outbox dispatcher (events raised outside a ticket change, such as a password reset or a signup) and a webhook redelivery call; `Store.Split` (`TakeNotification`, then `EnqueueNotification`) in one transaction, called by the email split and the webhook fan-out; `Store.Claim` (`ClaimNotifications`); `Store.Delete` (`DeleteNotification`); `Store.Retry` (`RetryNotification`); `Store.Fail` (`FailNotification`); `Store.RewriteEvent` (`RewriteNotificationEvent`); `Store.DeleteFailedBefore` (`DeleteFailedNotificationsBefore`). (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Claim) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Retry) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Fail)
- **Readers**: `Store.EmailHealth` (`EmailOutboxHealth`), which the admin security warnings read. It counts `email`, `welcome` and `verification` rows that carry a `last_error` and are still retrying or failed in the last 24 hours. (src: backend/queries/outbox.sql:65)
- **Transactional write**: the ticket runner writes the rows just before commit, in the change's own transaction. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
- **Used by**: [[events-and-outbox]], [[notifications-and-email]], [[webhooks]], [[sla-tracking]] (the breach events).

The `event` column holds the encoded event. The encoding is a separate record, not the webhook JSON.
(src: backend/internal/domain/notification/codec.go#EncodeEvent) It holds these values:

- the event type, ticket id, actor id, occurred-at time, payload, changes and ticket state (ids and enums);
- `recipient`: the address to mail. For mail to the requester it is the requester's address, read when
  the event is raised: the ticket's guest address, or the requester account's address. For a password
  reset it is the address the person typed. (src: backend/internal/domain/ticket/guesttoken.go#guestRecipient) (src: backend/internal/domain/ticket/service.go#Service.ReplyRecipient) (src: backend/internal/domain/passwordreset/service.go#Service)
- `subject`: the ticket subject, copied at raise time. (src: backend/internal/domain/ticket/events.go#raiseOn)
- for a `webhook` row: the target hook id and the SHA-256 fingerprint of its URL. (src: backend/internal/server/notify/webhook_body.go#urlHash)
- for a staff mail: the staff user id only. The address is read when the mail is sent. (src: backend/internal/domain/notification/codec.go#outboxRecord)

The encoded record is JSON with these keys (`codec.go#outboxRecord`): `type`, `ticket_id`, `actor_id`, `payload`,
`occurred_at`, `tracking_number`, `recipient`, `subject`, `status_name`, `guest_link`, `follow_up`, `sla`, `kinds`,
`changes`, `ticket`, `webhook_id`, `webhook_url_sha256`, `staff_user_id`, `from_requester`, `suppress_staff_mail`,
`routed_assignment`, `staff_reason`, and the copy keys `cc_mail`, `cc_added`, `cc_notify_requester`, `cc_requester_guest`,
`cc_writer`, `cc_staff` and `cc_from_copy`. Three legacy keys are read but never written: `attrs`, `assignee_user_id`
and `assignee_group_id`, which rows queued before the one-change-one-event change (#506) may hold. Each key is omitted when it is empty
(`omitempty`, or `omitzero` for `cc_writer` and `webhook_id`), except `type`, `ticket_id` and `occurred_at`. (src: backend/internal/domain/notification/codec.go#outboxRecord)

It never holds a raw guest token. `EncodeEvent` refuses such an event. (src: backend/internal/domain/notification/codec.go#EncodeEvent)

Lifecycle:

```mermaid
stateDiagram-v2
    [*] --> Queued: change commits, or fan-out or split writes the row
    Queued --> Claimed: claim sets claimed_until, adds one to attempts
    Claimed --> [*]: delivered, row deleted
    Claimed --> Queued: send fails, available_at moves later by the backoff
    Claimed --> Queued: lease runs out, row is claimable again
    Claimed --> Failed: permanent error, or the last attempt fails
    Claimed --> Failed: undecodable event, or a panic in the send
    Failed --> Queued: an administrator sends failed email again
    Failed --> [*]: cleanup deletes it after 30 days
```

Row states and the moves between them. A failed email row keeps its `event`, so the recipient address and
the subject stay in the table for up to 30 days. A webhook row's `event` is cut down to ids on its last
failed attempt (Edge case 12). (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/server/notify/outbox.go#Worker.Run)

- A claim takes up to the batch size of due rows of one channel. It uses `FOR UPDATE SKIP LOCKED`, sets `claimed_until` to
  now plus the lease, and adds one to `attempts`. (src: backend/queries/outbox.sql:8)
- A delivered row is deleted. A failed send is retried after 30 seconds, doubling each time and capped at one
  hour. A receiver's `Retry-After` can lengthen the wait, up to one hour. (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#Worker.deliver)
- The worker gives up on a row after 31 attempts for `email` and `welcome` (about 24 hours), ten for `sla` and eight for the other channels, or at once on a permanent error. A failed row gets
  `failed_at` and `last_error`. (src: backend/internal/server/notify/outbox.go#NewWorker)
- The cleanup runs once an hour and deletes failed rows older than 30 days. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/queries/outbox.sql:62)

Invariants enforced only by the application:

- `channel` is one of the five channels. A claim names its channel, so a row for any other is never claimed and waits. (src: backend/queries/outbox.sql:8)
- The event never holds a raw guest token. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken)
- A staff mail row stores the staff member's id (`staff_user_id`), never their address; the address is read when the mail is sent. A copy row stores the copy's id, and its address is read at send time too. (src: backend/internal/domain/notification/codec.go#outboxRecord) (src: backend/internal/server/notify/staff.go#StaffMailDispatcher.Dispatch) (src: backend/internal/server/notify/split.go#copyMails)
- `last_error` has every address-shaped string replaced. It is redacted once. (src: backend/internal/server/notify/outbox.go#redactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsTheRawErrorExactlyOnce)
- `attempts` is counted at each claim. The worker compares it with the channel's limit (`EmailAttempts`, 31, for `email` and `welcome`; `SLAAttempts`, 10, for `sla`; `MaxAttempts`, 8, for the others) only after a failed send, and fails the row then. The claim statement has no `attempts` condition, and the worker never refuses to send because of `attempts`: before the send it reads `attempts` only to tell the sender whether this is the last attempt (`lastAttemptKey`, `row.Attempts >= w.maxAttempts(row.Channel)`). A send that panics is recovered and the row is failed at once, with no retry. (src: backend/queries/outbox.sql:8) (src: backend/internal/server/notify/outbox.go#Worker.deliver)
  > [!question] The comment on the claim query reads: "Takes up to page_limit due rows of one channel for this worker. SKIP LOCKED lets several replicas claim at once without two taking the same row; the lease (claimed_until) returns a row to the pool if its worker dies mid-send. attempts counts the claim, so a row that crashes its worker every time still runs out of attempts. The page is a MATERIALIZED CTE, not `id IN (SELECT ... LIMIT n)`: with the subquery inline a nested-loop semi join re-runs it per row of the table, and each re-run skips the rows already updated and takes the next n, so one claim can lease every due row and count an attempt against each. The bad plan is chosen when the table is estimated at about one row, which is the outbox's usual state (measured at default planner settings)." The claim query selects on the channel, `failed_at IS NULL`, `available_at <= now()` and `(claimed_until IS NULL OR claimed_until < now())`, and sets `attempts = notification_outbox.attempts + 1`; it has no `attempts` condition. Before the send, `Worker.deliver` reads `attempts` in `rowCtx = context.WithValue(rowCtx, lastAttemptKey{}, row.Attempts >= w.MaxAttempts)`. After the channel's `Dispatch` returns an error, `Worker.deliver` fails a row in `if errors.Is(err, ErrPermanent) || row.Attempts >= w.maxAttempts(row.Channel) {`. (src: backend/queries/outbox.sql:8) (src: backend/internal/server/notify/outbox.go#Worker.deliver)

## webhook_configs

One row is one webhook target: a URL, the events it subscribes to, its signing secret, and its filters.
`api_key_id` names the API key that made the hook or last re-pointed its URL under an earlier build, and has no foreign key.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 |
| `url` | `text` | no | none | none in the database; the handler checks it with the safe-address validator | 000001 |
| `events` | `text[]` | no | `'{}'` | none in the database; each entry is `*` or a listed event name, and the list is not empty, both checked by the handler | 000001 |
| `secret` | `text` | no | `''` | none in the database; the HMAC signing key. `''` means unsigned. A non-empty secret is stored sealed (an `enc:v1:` envelope bound to the hook's id); see Security notes. Never serialised to JSON | 000001 |
| `enabled` | `boolean` | no | `true` | none | 000001 |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 |
| `payload_format` | `text` | no | `'raw'` | CHECK one of `raw`, `slack`, `teams`, `discord`, `jira` | 000026 |
| `last_delivery_at` | `timestamptz` | yes | none | NULL means no attempt was recorded since the hook was made or its URL last changed. Every attempt, failed or not, writes it (a write that fails is logged and dropped), and the attempt that started latest wins | 000034 |
| `last_delivery_status` | `integer` | no | `0` | CHECK `0`, or `100` to `999` | 000034 |
| `last_delivery_error` | `text` | no | `''` | CHECK one of `''`, `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other` | 000034 |
| `ticket_filter` | `jsonb` | no | `'{}'` | CHECK `jsonb_typeof(...) = 'object'`; `{}` means no filter. Its keys and ids are checked by the handler ([[webhooks]]) | 000038 |
| `api_key_id` | `uuid` | yes | none | no foreign key, on purpose | 000050 |
| `message_layouts` | `jsonb` | no | `'{}'` | CHECK `jsonb_typeof(...) = 'object'`; `{}` means every event is sent as its format's default. The keys are event names and the values are `{subject, lines}`, checked by the handler ([[webhooks]]). Read only by the Slack, Teams and Discord renderers (`hasChatLayout`); a layout on a raw or JIRA hook is kept and does nothing. Written only through `authstore`, which marshals `nil` as `{}`. Layouts that do not decode (written outside the application) leave the hook sending its default messages, and the dispatcher logs a warning (`LayoutsUnreadable`). (src: backend/internal/database/migrations/000088_webhook_message_layouts.up.sql:7) (src: backend/internal/server/notify/layout.go#hasChatLayout) (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) | 000088 |

- **Primary key**: `webhook_configs_pkey` on `id`. (src: backend/internal/database/migrations/000001_init.up.sql:250)
- **Indexes**: the primary key only.
- **Foreign keys**: None on this table. `webhook_deliveries.webhook_id` refers to it, ON DELETE CASCADE.
- **CHECK constraints**: `webhook_configs_payload_format_check` (000026), `webhook_configs_last_delivery_status_check` and `webhook_configs_last_delivery_error_check` (000034), `webhook_configs_ticket_filter_check` (000038), `webhook_configs_message_layouts_check` (000088). (src: backend/internal/database/migrations/000026_webhook_payload_format.up.sql:11) (src: backend/internal/database/migrations/000034_webhook_last_delivery.up.sql:13) (src: backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql:7)
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Migrations**: `000001` creates the table. `000026` adds the payload format. `000034` adds the last-delivery columns. `000038` adds the ticket filter. `000050` adds `api_key_id` with no foreign key, and its comment says deleting the key must not clear the link. `000088` adds `message_layouts` with the default `'{}'`, so no data migration is needed and every existing hook keeps sending today's messages byte for byte. Its down file drops the column and loses every layout. `000078` changes no column of this table, but its `down` refuses to run while any `secret` is stored sealed (a value starting `enc:v1:`), with the message "stored secrets are sealed: run `server unseal-secrets --confirm` with this release first". (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:25) (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:8)
- **Writers**: `authstore.Store.CreateWebhookAudited` (`CreateWebhookConfig`), `UpdateWebhookAudited` (`UpdateWebhookConfig`), `DeleteWebhookAudited` (`DeleteWebhookConfig`) and `ReapproveWebhookAudited` (`ReapproveWebhookConfig`, which sets `api_key_id` to NULL). Each runs, in one transaction, the plain method of the same name (`CreateWebhook`, `UpdateWebhook`, `DeleteWebhook`, `ReapproveWebhook`) and writes the audit entry; the update, delete and re-approve first lock the row (`GetWebhookConfigForUpdate`). The handlers call only the audited methods. `CreateWebhook` and `UpdateWebhook` seal a non-empty secret before they write it, with a fresh nonce on every write, and refuse it when the store has no key. `RecordWebhookDelivery` (`RecordWebhookDelivery`) sets the last-delivery columns. The at-rest store writes `secret` through `SetWebhookSecret` (seal at start-up, re-seal under a new key, unseal) and, when an adoption discards a secret it cannot open, `DisableUnreadableWebhook`, which sets `secret` to `''` and `enabled` to false. (src: backend/internal/database/authstore/authstore.go#Store.CreateWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (src: backend/internal/database/atreststore/open.go#webhookLocations) (src: backend/queries/auth.sql:267) (src: backend/queries/auth.sql:272) (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.DeleteWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.ReapproveWebhookAudited) (src: backend/internal/database/authstore/authstore.go#Store.RecordWebhookDelivery)
- **Readers**: `GetWebhook`, `ListWebhooks` (the admin list, every hook), `ListEnabledWebhooks` (the dispatcher, enabled hooks only), the paused-set lookup (`ListPausedWebhookIDs`), and the at-rest store's `GetWebhookSecretsForUpdate` (every hook with a non-empty secret, under a row lock). (src: backend/queries/auth.sql:224) (src: backend/internal/database/authstore/authstore.go#Store.pausedSet) (src: backend/queries/auth.sql:261)
- **Used by**: [[webhooks]], [[webhook-payloads]], [[data-credentials]] (the key `api_key_id` refers to).

Lifecycle:

- Create: a person makes the hook in a session with a recent sign-in proof. The route refuses a machine
  credential (`DenyMachineCredentials`), and the handler refuses one again with `403 session_required`
  (`RecentAuthOrRefuse`); an OAuth client never gets that far, because the administrator role check refuses it `403 forbidden` first. The handler sets no `api_key_id`, so the row is written with NULL. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/routes.go#Server.adminRouter)
- Update: the handler lays a patch on the locked row. A new URL clears `api_key_id`; an edit that keeps
  the URL writes back the stored value. The query clears the last-delivery result when the URL changes,
  and the store deletes the delivery history when it changes. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/queries/auth.sql:183) (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhook)
- Re-approve: a signed-in administrator with a recent sign-in proof clears `api_key_id`. (src: backend/queries/auth.sql:194) (src: backend/internal/server/routes.go#Server.adminRouter)
- Delete: the row goes, and its delivery history goes with it through the cascade.
- Paused: a hook whose `api_key_id` is set and has no live key is paused. The key is live when its row
  exists, has not expired by the application's clock, and its owner is neither deleted nor disabled. A
  hook whose stored secret does not open is paused too. A paused hook gets no new rows, and a queued
  delivery to it is dropped. (src: backend/queries/auth.sql:198) (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.paused)

Invariants enforced only by the application:

- `url` passes the safe-address validator at create and on a URL change; a refusal is `400 invalid_url`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (test: backend/internal/server/handler_webhook_url_test.go#TestWebhookUpdate_ChecksTheTargetAddressAsCreateDoes)
- `events` is not empty (`400 missing_events`), and every entry is `*` or a listed event name, compared exactly (`400 invalid_event_name`). (src: backend/internal/server/handler_admin_credentials.go#checkEvents) (src: backend/internal/domain/notification/channels.go#IsWebhookEvent)
- A non-blank `secret` is at least 16 characters, counted in characters (runes), not bytes (`400 secret_too_short`). A blank secret is not checked: it clears the secret on update or means unsigned on create. (src: backend/internal/server/handler_admin_credentials.go#checkWebhookSecret)
- An edit of a hook whose stored secret does not open must send a `secret` (a new one, or `''` to send unsigned); without one it is refused `409 webhook_secret_unreadable` and nothing is written. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook)
- A hook made in a session has no `api_key_id`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook)
- At this commit no code path sets a new non-NULL `api_key_id`: create writes NULL, an edit that keeps the URL writes back the stored value, and an edit that changes the URL or a re-approval writes NULL. A non-NULL value is therefore one an earlier build wrote, when an API key could make a hook or re-point its URL; it stays, and pauses the hook when the key dies, until a person re-points or re-approves the hook. DESIGN.md says: "Hooks a key made before 1.3.0 keep their link to it and the pause rule." (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/queries/auth.sql:183) (src: backend/queries/auth.sql:194) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
  > [!question] The comment on the column in migration `000050` reads: "The API key that created a webhook or last re-pointed its URL (#450); NULL for one made or last re-pointed in a signed-in session, and for every hook that exists today. A hook tied to a key stops firing when that key is deleted or has expired, judged from the key's own row at delivery time. So this is deliberately NOT a foreign key: deleting the key must not null the column, because "the key is gone" is exactly what pauses the hook. Only a signed-in administrator re-approving the hook clears it." The code also clears it when an edit changes the URL: in `webhookPatch.applyTo`, `if p.url != nil && *p.url != before.URL` leads to `after.APIKeyID = nil`. (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:17) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo)
- The signing secret is never returned by the API, and the URL is masked unless the caller may read it. (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (src: backend/internal/server/handler_admin_credentials.go#newWebhookView)
- `message_layouts` (#697) is validated by the handler before it is stored, on create when the field is sent and on update only when it is sent. The body is an object that maps an event name to `{"subject": true or false, "lines": [...]}`; an unknown key inside a layout, a layout that is not an object or a value that is not an object is refused `400 invalid_message_layout`. `MessageLayouts.Validate` then refuses an event that is not a webhook event, a line the event does not offer, and a line listed twice, and the message names the event and the field. A body of `null` or `{}` is no layouts and clears them on update; an object replaces the whole map on update, so an event it leaves out returns to its default; an absent field keeps what is stored. (src: backend/internal/server/handler_admin_credentials.go#checkMessageLayouts) (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook)
- The six lines a layout may hold are `classification`, `holder`, `priority`, `status`, `changes` and `reply`, offered in that order. Every webhook event offers the first three and `changes`; `status` is offered only for `ticket.status_changed`, `ticket.resolved`, `ticket.closed` and `ticket.reopened`; `reply` is offered for a webhook event that sorts at or before `ticket.replied` in `KindOrder`, except `ticket.created`. There is no field for an address, a note, the description, an attachment, a custom field value, a guest link or any person's name but the assignee's. `GET /api/v1/admin/webhooks/message-fields` returns the catalogue, each event's offered lines and each chat format's default layout, so a page keeps no second copy; it is readable by whoever may list webhooks. (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (src: backend/internal/server/handler_admin_credentials.go#Server.handleListMessageFields) (src: docs/api/openapi.yaml#listWebhookMessageFields) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_Matrix)
- A change to a layout needs no fresh sign-in proof, because it opens no destination (the URL and the secret still do). An event with no entry is sent as `DefaultLayout`: Slack and Teams name where a new ticket landed (classification and holder) on `ticket.created`, Discord does not, every default then names the change's other kinds, and a reply's text is on the events that can announce one. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/server/notify/layout.go#DefaultLayout)

## webhook_deliveries

One row is one delivery: one event to one hook. Every attempt updates the same row. The row id is the
`X-GHD-Delivery` header a receiver sees.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | none | primary key; the delivery id, supplied by the application | 000037 |
| `webhook_id` | `uuid` | no | none | foreign key to `webhook_configs(id)`, ON DELETE CASCADE | 000037 |
| `event_type` | `text` | no | none | none; the event name as the receiver sees it | 000037 |
| `event` | `jsonb` | no | none | none; the queued event reduced to ids, kept so a redelivery can send it again. Never returned by the API | 000037 |
| `created_at` | `timestamptz` | no | none | the first attempt | 000037 |
| `last_attempt_at` | `timestamptz` | no | none | the latest attempt | 000037 |
| `status` | `integer` | no | `0` | CHECK `0`, or `100` to `999`; `0` means no response came back | 000037 |
| `result` | `text` | no | none | CHECK one of `ok`, `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection`, `other`, `dropped` | 000037, widened in 000051 |
| `attempts` | `integer` | no | `1` | none; each attempt adds one, a drop does not | 000037 |
| `retrying` | `boolean` | no | `false` | none; true while the worker will try again | 000037 |
| `drop_reason` | `text` | no | `''` | CHECK one of `''`, `disabled`, `unsubscribed`, `url_changed`, `filter`, `paused`, `unbuildable` | 000051 |

- **Primary key**: `webhook_deliveries_pkey` on `id`. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:22)
- **Indexes**: `webhook_deliveries_hook_idx` on `(webhook_id, created_at DESC, id DESC)`, for the history list and the cap. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:38)
- **Foreign keys**: `webhook_id` -> `webhook_configs(id)`, ON DELETE CASCADE (`webhook_deliveries_webhook_id_fkey`). (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:23)
- **CHECK constraints**: `webhook_deliveries_status_check`; `webhook_deliveries_result_check` (replaced in 000051 to add `dropped`); `webhook_deliveries_drop_reason_check`; and `webhook_deliveries_drop_reason_matches_result`, which requires that `result = 'dropped'` and `drop_reason <> ''` are both true or both false. (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:9) (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:17)
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Migrations**: `000037` creates the table. `000051` adds `dropped` and `drop_reason`. Its `down` turns every `dropped` row into `other`, so the change is lossy. (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.down.sql:2)
- **Writers**: `authstore.Store.RecordWebhookAttempt` (`UpsertWebhookDelivery`, then `PruneWebhookDeliveries` to keep the newest 25 for the hook); `MarkWebhookDeliveryDropped` (`MarkWebhookDeliveryDropped`), which changes only a row that is still retrying; `UpdateWebhook` (`DeleteWebhookDeliveries`) when the URL changes. (src: backend/internal/database/authstore/authstore.go#Store.RecordWebhookAttempt) (src: backend/queries/webhook_deliveries.sql:1) (src: backend/queries/webhook_deliveries.sql:16)
- **Readers**: `ListWebhookDeliveries` (no event column), and `GetWebhookDeliveryEvent`, which a redelivery reads. (src: backend/queries/webhook_deliveries.sql:35) (src: backend/queries/webhook_deliveries.sql:42)
- **Used by**: [[webhooks]].

Lifecycle:

- The first attempt inserts the row with `attempts` 1. Each later attempt updates it, adds one to `attempts`, and clears `drop_reason`. (src: backend/queries/webhook_deliveries.sql:1)
- A failed attempt the worker will retry leaves `retrying` true. The result is set by the class of the failure. A timeout, a DNS, TLS or connection failure, a 5xx status and a 429 are retried; any other class or status is not, and leaves `retrying` false. The outbox row's last attempt (the eighth) also leaves `retrying` false. (src: backend/internal/server/notify/webhook.go#shouldRetry) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued)
- A queued retry that is dropped turns into `result` `dropped` with a `drop_reason`. A row that is not retrying is not changed. (src: backend/queries/webhook_deliveries.sql:16)
- The history keeps the newest 25 rows for each hook. The cap is set in the application, not by the table. (src: backend/internal/database/authstore/authstore.go#WebhookHistoryLimit)

Invariants enforced only by the application:

- `event` holds ids only, and no address, subject, tracking number or text. The worker reduces the event to ids before it writes the row. The `jsonb` column has no CHECK that enforces this, so the writer is the only guard. (src: backend/internal/server/notify/webhook_body.go#historyEvent) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_RefusesFreeText)
- The history is at most 25 rows per hook. (src: backend/internal/database/authstore/authstore.go#WebhookHistoryLimit) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_KeepsTheNewest25PerHook)
- A repeated attempt for the same delivery id updates one row, and an attempt for another hook's row changes nothing. (src: backend/queries/webhook_deliveries.sql:1) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_RetriesUpdateOneRow)

## email_template_overrides

One row is an administrator's edited wording of one email template. No row means the template as shipped.
Reverting deletes the row. There is no version table; the audit log is the history.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `name` | `text` | no | none | primary key; CHECK `name <> ''`. The name must be a registered template, checked in Go | 000057 |
| `subject` | `text` | no | none | none in the database; at most 200 bytes, checked in Go. Empty for `_header` and `_footer` | 000057 |
| `body` | `text` | no | none | none in the database; the plain-text part, at most 8 KiB, checked in Go | 000057 |
| `updated_at` | `timestamptz` | no | `now()` | none | 000057 |
| `updated_by` | `uuid` | yes | none | foreign key to `users(id)`, ON DELETE SET NULL | 000057 |
| `html` | `text` | yes | none | NULL means no HTML part; the store writes NULL for an empty HTML part. At most 64 KiB, checked in Go | 000058 |

- **Primary key**: `email_template_overrides_pkey` on `name`. (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:16)
- **Indexes**: the primary key only.
- **Foreign keys**: `updated_by` -> `users(id)`, ON DELETE SET NULL (`email_template_overrides_updated_by_fkey`). The text outlives the account that wrote it. (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:20)
- **CHECK constraints**: `email_template_overrides_name_check`, `name <> ''`. (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:16)
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Migrations**: `000057` creates the table. `000058` adds `html`, a nullable column with no default, so no rows are rewritten. A row saved under `000057` reads NULL, so upgrading changes no mail. (src: backend/internal/database/migrations/000058_email_template_html.up.sql:12)
- **Writers**: `emailtemplatestore.Store.Save` and `Store.Update` and `Store.Apply` all go through `update`. That takes two advisory locks, in this order: first on the fixed name `*all saves*` (every template save is serialised), then on the template's own name. It then reads the row under `FOR UPDATE`, decides, upserts or deletes, and writes the audit entry in the same transaction. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update) (src: backend/queries/email_templates.sql:20) (src: backend/queries/email_templates.sql:26)
- **Readers**: `Store.Overrides` (`GetEmailTemplateOverrides`), which the email dispatcher calls through `EmailDispatcher.storedOverrides` when it sends a mail (src: backend/internal/server/notify/email.go#EmailDispatcher.storedOverrides), and `Store.List` (`ListEmailTemplateOverrides`). (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.Overrides)
- **Handlers**: the save and revert routes `saveEmailTemplate` and `revertEmailTemplate`. (src: backend/internal/server/handler_admin_email_templates.go#Server.handlePutEmailTemplate) (src: docs/api/openapi.yaml#saveEmailTemplate)
- **Used by**: [[email-templates]], [[notifications-and-email]].

Invariants enforced only by the application:

- `name` is a registered template when it is saved; the registry includes the two reserved names `_header` and `_footer`. Rows whose name is no longer registered are kept. The broken-template check skips them. (src: backend/internal/server/notify/templates.go#LookupTemplate) (src: backend/internal/server/notify/templates.go#BrokenTemplatesFor) (test: backend/internal/server/notify/email_override_test.go#TestBrokenTemplates_ListsOnlyTheRowsThatFailValidation)
- `subject` is at most 200 bytes, `body` at most 8 KiB and `html` at most 64 KiB, all counted in bytes. Each is valid UTF-8 with no NUL byte. A content template's subject is one line and not blank; `_header` and `_footer` have no subject. (src: backend/internal/server/notify/templates.go#MaxSubjectBytes) (src: backend/internal/server/notify/templates.go#MaxBodyBytes) (src: backend/internal/server/notify/html_validate.go#MaxHTMLBytes) (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/html_validate.go#ValidateHTML)
- The template language is restricted. A variable the template does not have is refused. (src: backend/internal/server/notify/templates.go#ValidateTemplate)
- The joined HTML of a template, with the shared header and footer, stays within the send limit. The check reads every stored row inside the save transaction. Before it executes a stored HTML source to measure it, `htmlSize` runs the source through the same parse-and-walk a save applies (only fields and `{{if}}`, each run once), so a row written straight to the database that fails the walk is not executed and the check returns the walk's error (#584). (src: backend/internal/server/notify/html_joined.go#CheckJoinedHTML) (src: backend/internal/server/notify/html_joined.go#htmlSize)
- Every save takes one lock first, so saves do not interleave. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update)

## Rules

Invariants the database enforces, numbered and cited.

1. Every `notification_outbox` column except `claimed_until`, `last_error` and `failed_at` is NOT NULL. (src: backend/internal/database/migrations/000031_notification_outbox.up.sql:14)
2. A `webhook_deliveries` row belongs to one existing hook, and deleting the hook deletes its history. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:23) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_DeletedWithTheHook)
3. A delivery's `result` and `status` take values from fixed lists, and `status` is 0 or 100 to 999. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:28) (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:9)
4. A delivery has a `drop_reason` if and only if its result is `dropped`. (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:17) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_MarkDroppedOnlyChangesARetryingEntry)
5. A hook's `payload_format` is one of `raw`, `slack`, `teams`, `discord`, `jira`. (src: backend/internal/database/migrations/000026_webhook_payload_format.up.sql:11)
6. A hook's `ticket_filter` is a JSON object. (src: backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql:7) (test: backend/internal/database/database_test.go#TestMigration_WebhookTicketFilterDefaultsToEmptyAndMustBeAnObject)
7. A hook's last-delivery result is one of the listed classes, never free text. (src: backend/internal/database/migrations/000034_webhook_last_delivery.up.sql:13) (test: backend/internal/database/database_test.go#TestMigration_WebhookLastDeliveryRefusesFreeText)
8. A hook's `api_key_id` has no foreign key, so deleting the key does not clear the link and the hook pauses. (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:25) (src: backend/queries/auth.sql:198)
9. A template override has a non-empty name, and one row per name. (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:16)
10. Deleting a user sets `email_template_overrides.updated_by` to NULL and keeps the override. (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:20)
11. A hook's `message_layouts` is a JSON object (`webhook_configs_message_layouts_check`), `{}` by default. A scalar, array or null is refused by the database. (src: backend/internal/database/migrations/000088_webhook_message_layouts.up.sql:7) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_CheckRefusesNonObject) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_DefaultEmptyObject)
12. The database does not enforce the outbox channel list, the event shape, the attempt cap, the hook URL, the event list, the secret length, the history cap or the template size. The application enforces them; see the application-only lists. (src: backend/internal/server/handler_admin_credentials.go#checkEvents) (src: backend/internal/server/notify/templates.go#MaxBodyBytes)

## Edge cases

1. An outbox enqueue with an id that already exists is ignored. (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEnqueue_ARepeatedIDIsIgnored)
2. A claim takes no more rows than its limit, and a claimed row's lease holds until it runs out. (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaimNotifications_NeverTakesMoreThanItsLimit) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires)
3. Two workers claim one row at most once. (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_ConcurrentWorkersNeverShareARow)
4. Changing only the event of a row leaves its other columns alone. (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRewriteEvent_ReplacesOnlyTheEvent)
5. Failed rows are deleted by age, and the settle statements delete, retry or fail one row. (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete)
6. The email health count includes failed signup and password-reset rows, not only mail. (test: backend/internal/database/outboxstore/outboxstore_test.go#TestEmailHealth_CountsFailedVerificationRows)
7. A hook that is disabled, deleted, or unsubscribed after its row was queued gets nothing, and its retry is dropped. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_DisabledOrDeletedHookGetsNothing) (test: backend/internal/server/notify/webhook_dropped_test.go#TestQueue_DroppedRetryMarksItsHistoryEntry)
8. A paused hook gets no delivery row. (test: backend/internal/server/notify/webhook_paused_test.go#TestQueue_PausedHookGetsNothing)
9. A deleted hook's history is deleted with it, and an edit of the URL clears the history. (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_DeletedWithTheHook) (test: backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_ClearedWhenTheURLChanges)
10. An older attempt does not overwrite a newer result for the same hook. (test: backend/internal/database/database_test.go#TestAuthStore_WebhookDelivery_OlderAttemptDoesNotOverwriteNewer)
11. A template with no override is sent as shipped, and an override is used at send time. (test: backend/internal/server/notify/email_override_test.go#TestOverride_IsUsedAtSend) (test: backend/internal/server/notify/email_override_test.go#TestOverride_LeavesOtherTemplatesAlone)
12. Only a webhook row is scrubbed on its last failed attempt. (test: backend/internal/server/notify/webhook_rebuild_test.go#TestQueue_FinalFailureScrubsTheStoredRow) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.scrubFailedRow)
13. A failed email row keeps its event, with the recipient and the subject, until the 30-day cleanup (`KeepFailed`). (src: backend/internal/server/notify/outbox.go#NewWorker)
  > [!question] No test pins this.
14. A webhook secret sealed for one hook and moved into another hook's row does not open; both hooks read as paused with the unreadable-secret reason, and neither is sent unsigned. (test: backend/internal/database/webhook_atrest_test.go#TestWebhookSecret_SwappedBetweenHooksPausesBoth) (test: backend/internal/database/webhook_atrest_test.go#TestWebhookSecret_UnreadableIsPausedInTheDispatchListing)
15. A store with no key refuses to write a non-empty webhook secret rather than store it in clear; an empty secret is stored as `''` and needs no key. (test: backend/internal/database/webhook_atrest_test.go#TestWebhookSecret_NoKeyRefusesSecretWrite) (test: backend/internal/database/webhook_atrest_test.go#TestWebhookSecret_EmptyStaysEmpty)

## Flows

Outbox row states and the worker's moves. The diagram is under [[data-notifications#notification_outbox]].
The sequence of one worker turn and the fan-out are in [[events-and-outbox]].

## Interfaces

### REST

- Webhooks: `listWebhooks`, `createWebhook`, `updateWebhook`, `deleteWebhook`, `reapproveWebhook`, `listWebhookDeliveries`, `redeliverWebhook`, tag `Admin: Webhooks`. (src: docs/api/openapi.yaml#listWebhooks) (src: docs/api/openapi.yaml#createWebhook) (src: docs/api/openapi.yaml#redeliverWebhook)
- Email templates: `listEmailTemplates`, `getEmailTemplate`, `saveEmailTemplate`, `revertEmailTemplate`, `previewEmailTemplate`, `testEmailTemplate`, tag `Admin: Email templates`. (src: docs/api/openapi.yaml#listEmailTemplates) (src: docs/api/openapi.yaml#testEmailTemplate)
- The admin security warnings read the outbox health: `getSecurityWarnings`. (src: docs/api/openapi.yaml#getSecurityWarnings)

### MCP tools

No MCP tool reads or edits these tables directly. A ticket change made through an MCP tool queues its
outbox rows through the same ticket runner as one made through REST. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)

### UI

Not applicable: the pages are in [[webhooks]] and [[email-templates]].

## Configuration

No setting changes the outbox. The worker's numbers are constants in `NewWorker`: a 5-second poll, a batch
of 4, a 10-minute lease, a 1-minute send timeout, a 40-second channel overrun, 31 attempts (the `email` and `welcome` channels), and failed rows
kept 30 days. (src: backend/internal/server/notify/outbox.go#NewWorker) Email is sent only when a complete mail server is in force and the Send email switch is on
([[env-vars]], [[settings-keys#smtp_enabled]]). The outbox still queues `email` rows when mail is off; the email
dispatcher then returns without sending, so the worker deletes each row as delivered. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch)

## Events and audit

- The outbox writes no audit entry. (src: backend/internal/database/outboxstore/outboxstore.go#Store.Enqueue)
- Webhook create, update, delete and re-approve each write one audit entry in the same transaction, through the `...Audited` store methods. The entries are `webhook_created`, `webhook_updated`, `webhook_deleted` and `webhook_reapproved`. An update that changes nothing the entry can show (the state below, the URL, or the secret) writes no entry. The state they hold is `url_host` (the URL's host, with no port, path, query or userinfo), `events`, `enabled`, `payload_format`, `filter` and a `signed` flag, never the URL or the secret. It also holds `message_layouts`, one flat text of event and field names (`event=subject|field,field` joined by `;`, `subject` empty when the subject is off), only while the hook has layouts; an update that adds the first layout or removes the last shows the side that has none as `""`. The text is enum words an administrator picked from a fixed list, never ticket content. (src: backend/internal/server/credentials_audit.go#layoutText) An update adds `url_changed` and `signature_changed` when those changed; a re-approval adds `key_linked` (whether a key was tied to the hook before, false after). (src: backend/internal/server/credentials_audit.go#webhookState) (src: backend/internal/server/credentials_audit.go#webhookUpdatedEntry) (src: backend/internal/server/credentials_audit.go#webhookReapprovedEntry) (src: backend/internal/database/authstore/authstore.go#Store.CreateWebhookAudited)
- An email template save or revert writes its audit entry in the same transaction as the row. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update)
- Copy recipients are mailed from rows made out of the internal event `ticket.cc_added`: the "you were copied" mail and the requester's notice. The event is in neither `KindOrder` nor `WebhookEvents`, so no webhook hears of it. (src: backend/internal/domain/notification/notification.go#EventTicketCCAdded) (src: backend/internal/domain/notification/channels.go#Carries)
- The event names are in [[events-and-outbox]], and copy recipients are described in [[copy-recipients]].

## Security notes

- A webhook's URL can carry a token. The API masks it unless the caller may read the address. The worker
  stores only a SHA-256 fingerprint of the URL on a queued row. (src: backend/internal/server/handler_admin_credentials.go#maskWebhookURL) (src: backend/internal/server/notify/webhook_body.go#urlHash)
- The signing secret is stored sealed in `webhook_configs.secret`, bound to the hook's id, so a value copied to another hook does not open. The store seals it on every write and refuses it when the server has no key; the start-up seal seals a plain value written before sealing existed (see [[secrets-and-crypto]]). A secret that does not open reads as `''` and pauses the hook, so the hook is never sent unsigned. The API never returns the secret. (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/atreststore/open.go#webhookLocations) (src: backend/internal/database/authstore/authstore.go#WebhookConfig)
- Delivery history stores a class of error, never a message, so a response body cannot be stored. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:9)
- An outbox row holds a requester's or guest's address and the ticket subject, for email rows. A row that
  delivers is deleted at once. A failed email row keeps both for up to 30 days. (src: backend/internal/domain/ticket/events.go#raiseOn)
- A raw guest token is never stored in an outbox row. (src: backend/internal/domain/notification/codec.go#EncodeEvent)

## Tests that pin it

- `backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_DropReasonsMatchTheCheck`: the Go list and the CHECK agree.
- `backend/internal/database/webhook_deliveries_test.go#TestWebhookHistory_AcceptsEveryDeliveryClass`: every class is accepted.
- `backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AWildcardHookGetsOneDeliveryPerChange`: one delivery per change per hook.
- `backend/internal/server/notify/webhook_queue_test.go#TestFanOut_IsRepeatable`: a repeated fan-out queues nothing twice.
- `backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow`: the outbox row and the change commit together.

## Rebuild checklist

- [x] Every table in the group is an H2
- [x] Every column: type, null, default, constraint and introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations: none in this group
- [x] Query files and store packages named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [ ] C2 and C3: routes and MCP twins are in [[webhooks]] and [[email-templates]]
- [x] C11: every rule and check is stated in this note

## Open questions

Two code-versus-comment disagreements are recorded as callouts in the sections above: the attempt cap of a row that crashes its worker (`notification_outbox`, Invariants enforced only by the application, against the comment on `ClaimNotifications`), and what clears a hook's `api_key_id` (`webhook_configs`, Invariants enforced only by the application, against the comment in migration `000050`). Each quotes the comment in full and the code. Edge case 13 has no test.
