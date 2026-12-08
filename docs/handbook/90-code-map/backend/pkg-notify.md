---
title: "Code map: backend/internal/server/notify"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/server/notify/**
design_sections:
  - "Notifications (v1)"
  - "Ticket Events: One Change, One Event"
migrations: ["000006", "000031", "000042", "000052"]
openapi_tags: []
aliases: [notify package, notification senders code map, outbox worker code map]
---
# Code map: backend/internal/server/notify

`backend/internal/server/notify` (a subpackage of `server`, but a separate Go package with its own files)

## Responsibility

This package turns a domain notification event into a message on a channel. It has four channels: email (SMTP), outgoing webhooks (with their own signed POST), a payload formatter per chat or ticket system, and the outbox worker that delivers queued rows. It also has the fan-out that decides who receives a staff mail, the splitter that turns one change into one mail per recipient, the guest-link step that rotates a token at send time, and the template and HTML validators that refuse an operator's template before it is saved.

It does not decide that an event happened. The domain packages raise events (`domain/notification`), and `cmd/server` wires the dispatchers into a chain. It does not store the outbox; `domain/notification.Outbox` is the interface and `database/outboxstore` implements it.

## Imports

- Used, per `go list` at the pinned sha: `internal/config`, `internal/database/authstore`, `internal/domain/auth`, `internal/domain/emailtemplate`, `internal/domain/notification`, `internal/domain/ticket`, `internal/domain/user`, `internal/safehttp`. The `go list` output lists these eight.
- Allowed by [[layering-and-dependencies]]: the notify package is a transport adapter. It reaches the domain packages it formats and the `authstore` read model for webhook rows. The import of `database/authstore` is a departure that [[layering-and-dependencies]] is the place to read about.
- Forbidden: `internal/server` itself (notify is imported by `server`, not the reverse).

## Key types and functions

### The dispatcher chain

| Symbol | Kind | What it does |
|---|---|---|
| `Multi`, `NewMulti`, `Multi.Dispatch` | type, func, method | Calls every dispatcher even when one fails, and returns the first error (src: backend/internal/server/notify/multi.go#Multi.Dispatch). |
| `OutboxDispatcher`, `NewOutboxDispatcher`, `OutboxDispatcher.Dispatch` | type, func, method | Queues one outbox row per channel that carries the event, and sends nothing itself (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch). |
| `ChangeSplitter`, `ChangeSplitter.Dispatch` | type, method | Splits one change into one queued mail per recipient, by a child key (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/internal/server/notify/split.go#childKey). |
| `StaffFanout`, `StaffFanout.Dispatch` | type, method | Decides which staff members a change is mailed to, from assignee, group and followers, and the reply rule (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (src: backend/internal/server/notify/staff.go#StaffFanout.candidates). |
| `StaffMailDispatcher`, `StaffMailDispatcher.Dispatch` | type, method | Fills a staff mail's recipient from the account as it is at send time. It drops the mail when the account can no longer receive staff mail, or when `StaffAccess.StillEntitled` says the person no longer holds or can see the ticket. A failed read is returned, so the worker retries it (src: backend/internal/server/notify/staff.go#StaffMailDispatcher.Dispatch) (src: backend/internal/server/notify/staff.go#StaffAccess). |
| `GuestLinkDispatcher` | type | Runs the send-time half of a guest link (it rotates the token and returns the event with the new token), then the channel it wraps (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch). |
| `VerificationDispatcher` | type | Sends account verification and password-reset mail through their own send functions (src: backend/internal/server/notify/outbox.go#VerificationDispatcher.Dispatch). |

### The outbox worker

| Symbol | Kind | What it does |
|---|---|---|
| `Worker`, `NewWorker` | type, func | The worker and its defaults: poll every 5 seconds, claim batches of 4, lease 10 minutes, send timeout 1 minute, channel overrun 40 seconds, 8 attempts, failed rows kept 30 days (src: backend/internal/server/notify/outbox.go#NewWorker). |
| `Worker.Run` | method | Drains the queue, then waits for a wake, the poll tick or the hourly cleanup. It reduces the batch so that every row fits inside the lease (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch). |
| `Worker.RunOnce` | method | Claims one batch and settles each row (src: backend/internal/server/notify/outbox.go#Worker.RunOnce). |
| `Worker.deliver` | method | Sends one row under the send timeout. Success deletes the row. A permanent error, or the last attempt, fails the row. Otherwise it reschedules with the backoff, or with the receiver's `Retry-After` when that is longer, capped at one hour (src: backend/internal/server/notify/outbox.go#Worker.deliver). |
| `defaultBackoff` | func | 30 seconds, doubling, capped at one hour (src: backend/internal/server/notify/outbox.go#defaultBackoff). |
| `Worker.fail` | method | Redacts email addresses from the reason and marks the row failed (src: backend/internal/server/notify/outbox.go#Worker.fail). |
| `redactAddresses` | func | Hides anything shaped like an email address in a stored or logged error (src: backend/internal/server/notify/outbox.go#redactAddresses). |
| `ErrPermanent` | var | Marks an error that a retry cannot fix, such as a template that will not render (src: backend/internal/server/notify/email.go#ErrPermanent). |

### Email

| Symbol | Kind | What it does |
|---|---|---|
| `EmailDispatcher` | type | Renders and sends mail (src: backend/internal/server/notify/email.go#EmailDispatcher). |
| `NewEmailDispatcher` | func | Builds it from the config (src: backend/internal/server/notify/email.go#NewEmailDispatcher). |
| `EmailDispatcher.Dispatch` | method | Does nothing when email is not enabled, and nothing when the event has no recipient (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch). |
| `EmailDispatcher.sendMessage` | method | Builds the multipart message and sends it (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessage). |
| `sendMail` | func | `net/smtp` with the TLS rules in its comment: implicit TLS on port 465, STARTTLS elsewhere, and plain SMTP only to a private address when there is no password (src: backend/internal/server/notify/email.go#sendMail). |
| `smtpOptionsFor`, `usesImplicitTLS` | func | Reads the SMTP host, port, user and password from the config, and chooses implicit TLS for 465 (src: backend/internal/server/notify/email.go#smtpOptionsFor) (src: backend/internal/server/notify/email.go#usesImplicitTLS). |
| `isPrivateIP` | func | Loopback and RFC 1918 or `fc00::/7` only. Link-local and carrier-grade NAT are not private here (src: backend/internal/server/notify/email.go#isPrivateIP). |
| `smtpTimeout` | const | 20 seconds, for the dial and for the whole conversation (src: backend/internal/server/notify/email.go#smtpTimeout). |
| `sanitizeHeader`, `validateSendAddresses` | func | Refuse header injection in the subject and the addresses (src: backend/internal/server/notify/email.go#sanitizeHeader) (src: backend/internal/server/notify/email.go#validateSendAddresses). |

### Webhooks

| Symbol | Kind | What it does |
|---|---|---|
| `WebhookDispatcher` | type | Fans an event out to the enabled webhooks that subscribe to it, and records each result (src: backend/internal/server/notify/webhook.go#WebhookDispatcher). |
| `WebhookDispatcher.Dispatch` | method | Pauses, filters and fans out (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch). A hook with `Paused` set is not sent and its queued copy is dropped with `DropPaused` (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.paused). The store sets `Paused` for two causes: an API key that is no longer active, and a stored signing secret that cannot be opened, which also clears the secret and sets `SecretUnreadable` (src: backend/internal/database/authstore/authstore.go#SecretUnreadableReason) (src: backend/internal/database/authstore/authstore.go#WebhookConfig). |
| `WebhookDispatcher.post` | method | One attempt: a POST with the delivery and event headers, and the signature headers when the hook has a secret. A non-2xx status returns the `Retry-After` the receiver asked for (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post). |
| `WebhookDispatcher.Redeliver` | method | Sends a recorded delivery again (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver). |
| `SignatureV2Header` | const | `X-GHD-Signature-V2`: HMAC-SHA256 over the timestamp, the delivery id and the body (src: backend/internal/server/notify/webhook.go#SignatureV2Header). |
| `SignatureHeader`, `LegacySignatureHeader` | const | Body-only signatures, `X-GHD-Signature` and `X-OHD-Signature`, both marked deprecated in the code (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/notify/webhook.go#LegacySignatureHeader). |
| `DeliveryHeader`, `EventHeader`, `TimestampHeader` | const | `X-GHD-Delivery`, `X-GHD-Event`, `X-GHD-Timestamp` (src: backend/internal/server/notify/webhook.go#DeliveryHeader). |
| `classifyDeliveryError` | func | Maps a transport error to a stored error code, including `blocked_address` (src: backend/internal/server/notify/webhook.go#classifyDeliveryError). |
| `Format`, `Formats` | type, var | Five payload formats: `raw`, `slack`, `teams`, `discord`, `jira` (src: backend/internal/server/notify/format.go#Format) (src: backend/internal/server/notify/format.go#Formats). |
| `summarize`, `renderers` | func, var | One summary of an event, rendered by the format's renderer (src: backend/internal/server/notify/format.go#summarize) (src: backend/internal/server/notify/format.go#renderers). The renderers are `renderSlack`, `renderTeams`, `renderDiscord` and `renderJIRA`. |

### Templates

| Symbol | Kind | What it does |
|---|---|---|
| `Templates` | func | The registry: one entry per content template in `contentDefs`, plus the header and footer shells (src: backend/internal/server/notify/templates.go#Templates). |
| `contentDefs` | var | The content templates by name. Its length is 24 (counted with `awk` on the block, see the method below). |
| `ValidateTemplate` | func | Checks a subject and body before they are saved. It walks the parsed template, and each field is checked against the variables the template declares and its size (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/templates.go#checkText). |
| `ValidateHTML`, `RenderHTML` | func | Checks an operator's HTML against an element and attribute allow list and refuses a template call outside text or a link href (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (src: backend/internal/server/notify/html_validate.go#RenderHTML). |
| `OverCapHTML`, `CheckJoinedHTML` | func | The joined size of a mail's HTML against the cap (src: backend/internal/server/notify/html_joined.go#OverCapHTML). |

## Flows

The channel wiring is set in `cmd/server/main.go` (the `outboxSenders` map, built by (src: backend/cmd/server/outbox_wiring.go#outboxSenderMap)). It has three channels: `email`, `webhook` and `verification`. The `email` channel is a chain: `ChangeSplitter`, then `StaffMailDispatcher`, then `GuestLinkDispatcher`, then `EmailDispatcher`. `Multi` is defined in this package, but no non-test code in `cmd` or `internal` calls `NewMulti` (grep at the pinned sha), so it is not in the production path.

```mermaid
flowchart LR
    E[domain event] --> OD[OutboxDispatcher writes one row per channel]
    OD --> RE[(row: email)]
    OD --> RW[(row: webhook)]
    OD --> RV[(row: verification)]
    RE --> W[Worker.RunOnce]
    W --> CS[ChangeSplitter]
    CS --> SM[StaffMailDispatcher]
    SM --> GL[GuestLinkDispatcher]
    GL --> EM[EmailDispatcher]
    RW --> WH[WebhookDispatcher.Dispatch]
    RV --> VD[VerificationDispatcher]
```

Caption: how a domain event reaches a sender. `OutboxDispatcher` queues rows and sends nothing; the worker hands each row to the dispatcher for its channel. A change with `Kinds` is split by `ChangeSplitter` into one email row per recipient, and the change's own row is settled. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/server/notify/outbox.go#Worker.RunOnce) (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/cmd/server/outbox_wiring.go#outboxSenderMap)

The outbox row lifecycle, as the worker sees it:

```mermaid
stateDiagram-v2
    [*] --> Queued
    Queued --> Claimed: Claim (lease 10 minutes)
    Claimed --> [*]: send succeeds (row deleted)
    Claimed --> Queued: send fails, attempts left (Retry at backoff)
    Claimed --> Failed: permanent error, or attempts at MaxAttempts (8)
    Failed --> [*]: deleted after 30 days
```

Caption: the states the worker moves a row through (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/server/notify/outbox.go#NewWorker). The `Claim`, `Retry`, `Fail` and `DeleteFailedBefore` store calls are in `database/outboxstore`.

## Who calls it

- `cmd/server/main.go` builds the dispatchers, the webhook dispatcher and the worker (about lines 375-606), and starts `outboxWorker.Run` in a goroutine.
- `internal/server/handler_admin_email_templates.go` calls `notify.Templates`, `notify.BrokenTemplatesFor`, `notify.ValidateTemplate` and `notify.ValidateHTML` (lines 173, 188, 301, 513). Its preview and test-send paths use the `EmailDispatcher` methods through an interface.
- `internal/server/handler_admin_credentials.go` calls `notify.IsWebhookEvent` and reads `notify.WebhookEvents` when a webhook's event list is saved (lines 730-732).
- Three more `internal/server` files import the package: `handler_admin_webhook_history.go`, `handler_password_reset.go` and `webhook_source.go`.
- `internal/server` builds `notify.WebhookDispatcher` through `cmd/server`; the server's own `reputation` and `safehttp` use are not in this package.

## Tests

The package has 40 test files and 456 `Test` functions (counted with `grep -h '^func Test' server/notify/*_test.go | wc -l`). Files with `_pg` in the name, for example `webhook_placement_pg_test.go`, are database tests; this note did not check their skip guard. Names read for this note:

- (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails): a failing channel is retried, then fails.
- (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff): the schedule is 30 seconds at attempt 1, one minute at 2, four minutes at 4, and one hour at 20.
- (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsTheRawErrorExactlyOnce): the stored and logged error is redacted once.
- (test: backend/internal/server/notify/outbox_test.go#TestRedactAddresses_IsLinear): the redaction does not take quadratic time on a hostile input. The test name is cited; its body was not read.
- (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease): a batch fits inside the lease. Body not read.
- (test: backend/internal/server/notify/permanent_test.go#TestWorker_PermanentErrorFailsAtOnce) (test: backend/internal/server/notify/permanent_test.go#TestWorker_OrdinaryErrorStillRetries): a permanent error is not retried, and an ordinary one is.
- (test: backend/internal/server/notify/email_injection_test.go#TestEmail_SubjectCannotInjectAHeader) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_RecipientCannotInjectAHeader): header injection is refused. Bodies not read.
- (test: backend/internal/server/notify/multi_test.go#TestMulti_AllDispatchersCalled) (test: backend/internal/server/notify/multi_test.go#TestMulti_FirstErrorReturned): every dispatcher is called and the first error is returned.
- (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_EachRetrySignsAnew) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ChangingTheDeliveryIDBreaksVerification): the v2 signature. Bodies not read.
- (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookSignatureV2_SealedSecretSignsWithPlaintext): a sealed signing secret is read back as plaintext by `authstore` and the v2 signature verifies with it.
- (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends): a hook with `SecretUnreadable` and `Paused` set receives no request, so it is never sent signed with a wrong key or unsigned.
- (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_OneRowBecomesTheRequestersMailAndOnePerStaffMember)

## Chapters it serves

- [[notifications-and-email]]: who is mailed when, SMTP, and the outbox channels.
- [[webhooks]]: the webhook delivery, the signatures and the payload formats.
- [[email-templates]]: template validation and the HTML allow list.
- [[events-and-outbox]] and [[background-jobs]]: the outbox and the worker.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Tables: `notification_outbox`, `webhook_configs`, `webhook_deliveries` in [[data-notifications]] (C1)
- [ ] Settings and env vars: `SMTP_*` in [[env-vars]] (C4)

## Open questions

> [!question] The `outbox.go` comment on `defaultBackoff` says eight attempts "span a little over an hour". The code retries after failed attempts one to seven, with waits of `defaultBackoff(1)` to `defaultBackoff(7)`: 30 s, 1 min, 2 min, 4 min, 8 min, 16 min and 32 min. Those add to 63 minutes 30 seconds. The one-hour cap in `defaultBackoff` is not reached with the eight-attempt limit; it applies only to a `Retry-After` longer than the schedule (capped by `maxRetryAfter`).

> [!question] `Worker.deliver` says a panic fails the row and is "not retried even when the panic came after a guest link was rotated". The code path is `Worker.deliver`'s deferred recover. [[guest-access]] is the chapter that should state what the guest does next; this note does not.

> [!question] `WebhookDispatcher.paused` logs "its API key, or that key's owner, is no longer active" for every paused hook. A hook paused because its secret cannot be read gets the same log line, which names the wrong cause. The admin page carries the right reason (`authstore.SecretUnreadableReason`).

> [!question] `redactAddresses` is documented as linear, and the test `TestRedactAddresses_IsLinear` is cited for it. The body was not read, so whether the bound is enforced by a test is unverified here.
