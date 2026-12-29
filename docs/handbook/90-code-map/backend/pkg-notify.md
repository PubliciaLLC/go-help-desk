---
title: "Code map: backend/internal/server/notify"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/notify/**
design_sections:
  - "Notifications (v1)"
  - "Ticket Events: One Change, One Event"
migrations: ["000001", "000006", "000026", "000031", "000034", "000037", "000038", "000042", "000050", "000051", "000052", "000088"]
openapi_tags: []
aliases: [notify package, notification senders code map, outbox worker code map]
---
# Code map: backend/internal/server/notify

`backend/internal/server/notify` (a subpackage of `server`, but a separate Go package with its own files)

## Responsibility

This package turns a domain notification event into a message on a channel. It has four parts: email (SMTP), outgoing webhooks (with their own signed POST), a payload formatter per chat or ticket system (with, for Slack, Teams and Discord, the per-event message layout a hook chooses), and the outbox worker that delivers queued rows. It also has the fan-out that decides who receives a staff mail, the splitter that turns one change into one mail per recipient (the requester, each staff member and, since #696, each copy recipient), the two send-time steps that run just before the email is sent (the guest-link step that rotates a token, and the copy-recipient step that re-reads the copy row), and the template and HTML validators that refuse an operator's template before it is saved.

It does not decide that an event happened. The domain packages raise events (`domain/notification`), and `cmd/server` wires the dispatchers into a chain. It does not store the outbox; `domain/notification.Outbox` is the interface and `database/outboxstore` implements it. A ticket change is not queued by anything in this package: the transaction runner writes the change's outbox rows inside the change's own transaction (#506), and this package reads them back when the worker claims them (src: backend/internal/server/notify/outbox.go#OutboxDispatcher).

## Imports

- Used, per `go list` at the pinned sha: `internal/config`, `internal/database/authstore`, `internal/domain/auth`, `internal/domain/emailtemplate`, `internal/domain/notification`, `internal/domain/ticket`, `internal/domain/user`, `internal/safehttp`. The `go list` output lists these eight. Outside the module it uses the standard library (`net/smtp`, `crypto/tls`, `html/template`, `text/template`), `google/uuid` and `golang.org/x/net/html` (the HTML allow-list parser).
- Allowed by [[layering-and-dependencies]]: the notify package is a transport adapter. It reaches the domain packages it formats and the `authstore` read model for webhook rows. The import of `database/authstore` is a departure that [[layering-and-dependencies]] is the place to read about.
- Forbidden: `internal/server` itself (notify is imported by `server`, not the reverse).

## Key types and functions

### The dispatcher chain

| Symbol | Kind | What it does |
|---|---|---|
| `OutboxDispatcher`, `NewOutboxDispatcher`, `OutboxDispatcher.Dispatch` | type, func, method | Queues one outbox row per channel that carries the event (`notification.Carries`), on a context detached from the request, and sends nothing itself. Ticket changes no longer come through it. It remains for the events that are not changes to a ticket: the guest link resend, signup verification and password reset (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch). `OutboxDispatcher.Channels` returns a copy of the channel list so startup can check the wiring (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Channels). |
| `ChangeSplitter`, `NewChangeSplitter`, `ChangeSplitter.Dispatch` | type, func, method | The first stop of the email channel. A row with no `Kinds` is not a change and goes straight to the rest of the channel. A change is split by `StaffFanout` into the requester's mail and one mail per staff member, plus the copy rows from `copyMails`, all queued together and the change's own row taken in one `Split` when the outbox implements `notification.Splitter` and the row id is known (the production outbox does); otherwise each child is enqueued on its own (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/internal/server/notify/split.go#queueChildren). Each child's id is derived from the parent's id and `childKey`: `staff:<id>`, `cc-notice`, `cc-added:<id>`, `cc:<id>` or `requester` (src: backend/internal/server/notify/split.go#childKey). |
| `copyMails` | func | Builds the copy rows of a change from the change's ids and typed ticket fields and nothing else: one copy mail per copy to be mailed (the copy who wrote the change excluded, and only when the requester is mailed about the change, S17), one "you were copied" mail per copy added, and one notice to the requester when a copy was added on their behalf. Each copy row names the staff the change mails (`CCStaff`) so a copy who is staff is not mailed twice. A copy's address is read at send time (src: backend/internal/server/notify/split.go#copyMails). |
| `StaffFanout`, `StaffFanout.Dispatch` | type, method | Decides which staff members a change is mailed to, from assignee, group and followers, the reply rule and the SLA switch, and sends one mail per address (compared without case or surrounding space): between two staff mails to one address the first in candidate order is kept (holder, then group, then follower), and when the requester's address matches a staff mail's, the requester's mail is dropped and the staff mail is sent (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (src: backend/internal/server/notify/staff.go#StaffFanout.candidates). |
| `StaffMailDispatcher`, `StaffMailDispatcher.Dispatch` | type, method | Fills a staff mail's recipient from the account as it is at send time. It drops the mail when the account can no longer receive staff mail, or when `StaffAccess.StillEntitled` says the person no longer holds or can see the ticket. A failed read is returned, so the worker retries it (src: backend/internal/server/notify/staff.go#StaffMailDispatcher.Dispatch) (src: backend/internal/server/notify/staff.go#StaffAccess). |
| `GuestLinkDispatcher` | type | Runs the send-time half of a guest link (it rotates the token and returns the event with the new token), then the channel it wraps. A copy's mail is passed on untouched, so the requester's link is never minted for it (S2) (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch). |
| `CCMailDispatcher`, `CCMailPrep`, `NewCCMailDispatcher` | type, func | The copy step. A copy's mail (`isCopyMail`: a copy row of a change, or "you were copied") has its guest-link fields cleared and goes through `CCMailPrep`, which re-reads the copy row, the switches and the account and returns the event with the copy's address, its own link and the read-only flag. `ok` false is settled and logged as "nobody to send it to"; `ErrCCBudgetSpent` is settled and logged as spent; any other error is retried. Every other event goes straight on (src: backend/internal/server/notify/cc_mail.go#CCMailDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#ErrCCBudgetSpent). |
| `NewEmailChannel` | func | The send side of the email channel in the order the worker runs it: the staff step, then the guest-link step, then the copy step, then the send. The server and the tests both build the channel through it (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel). |
| `VerificationDispatcher` | type | Sends account verification and password-reset mail through their own send functions; a password-reset event with no reset step fails rather than being settled as sent (src: backend/internal/server/notify/outbox.go#VerificationDispatcher.Dispatch). |

`Multi` and `NewMulti` no longer exist (removed by #738 as unused).


### The outbox worker

| Symbol | Kind | What it does |
|---|---|---|
| `Worker`, `NewWorker` | type, func | The worker and its defaults: poll every 5 seconds, claim batches of 4, lease 10 minutes, send timeout 1 minute, channel overrun 40 seconds, 8 attempts, failed rows kept 30 days (src: backend/internal/server/notify/outbox.go#NewWorker). |
| `RowID`, `LastAttempt`, `WithDeliveryForTest` | func | Context readers for a send-time step: the id of the queued row being delivered (stable across a row's retries, so it is the webhook delivery id), and whether the worker will give up on the row if this attempt fails. `WithDeliveryForTest` plants a row id (#738 removed `Attempt`) (src: backend/internal/server/notify/outbox.go#RowID) (src: backend/internal/server/notify/outbox.go#LastAttempt) (src: backend/internal/server/notify/outbox.go#WithDeliveryForTest). |
| `Worker.Wake` | method | Asks the worker to look now; it never blocks (src: backend/internal/server/notify/outbox.go#Worker.Wake). |
| `Worker.Run` | method | Runs one loop per channel, each draining its channel then waiting for a wake or the poll tick, and an hourly cleanup (`DeleteFailedBefore` on rows older than `KeepFailed`). Returns when the sends in progress are settled. It reduces the batch so that every row fits inside the lease (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch). |
| `Worker.RunOnce` | method | Claims one batch of every channel and settles each row; only tests use it (src: backend/internal/server/notify/outbox.go#Worker.RunOnce). |
| `Worker.deliver` | method | Sends one row under the send timeout. Success deletes the row. A permanent error, or the last attempt, fails the row. Otherwise it reschedules with the backoff, or with the receiver's `Retry-After` when that is longer, capped at one hour (`maxRetryAfter`). A row with an undecodable event, or a panic in the send is failed at once, not retried. Settling runs on a context detached from the worker's shutdown (src: backend/internal/server/notify/outbox.go#Worker.deliver). |
| `defaultBackoff` | func | 30 seconds, doubling, capped at one hour: waits of 30 s, 1, 2, 4, 8, 16 and 32 minutes after attempts 1 to 7, 63 minutes 30 seconds in all, which the code comment calls "a little over an hour" (src: backend/internal/server/notify/outbox.go#defaultBackoff). |
| `Worker.fail` | method | Redacts email addresses from the reason and marks the row failed (src: backend/internal/server/notify/outbox.go#Worker.fail). |
| `redactAddresses` | func | Hides anything shaped like an email address in a stored or logged error (src: backend/internal/server/notify/outbox.go#redactAddresses). |
| `ErrPermanent` | var | Marks an error that a retry cannot fix, such as a template that will not render or a mailbox that does not exist (src: backend/internal/server/notify/email.go#ErrPermanent). |

### Email

| Symbol | Kind | What it does |
|---|---|---|
| `EmailDispatcher` | type | Renders and sends mail (src: backend/internal/server/notify/email.go#EmailDispatcher). |
| `NewEmailDispatcher` | func | Builds it from the config (src: backend/internal/server/notify/email.go#NewEmailDispatcher). |
| `EmailDispatcher.Dispatch` | method | Does nothing when email is not enabled, and nothing when the event has no recipient. A copy's mail (`isCopyMail`) is sent with an `Auto-Submitted: auto-generated` header and ends with the copy notice (`ccNotice`: why they got it, who added them by role and never by name, how to stop, and how to contact the site); a read-only copy's mail carries the fixed read-only sentence just before the notice. The requester's mail has neither (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#ccNotice). |
| `emailTemplateFor` | func | Maps an event type to a template file; a `ticket.cc_added` event picks `ticket_cc_added_notice_guest.tmpl` for a guest requester's notice, `ticket_cc_added_notice.tmpl` for another requester's, and `ticket_cc_added.tmpl` for the copy itself. For a guest requester's notice the link is the `/track` page, not a minted link, because minting one would rotate the link they hold (src: backend/internal/server/notify/email.go#emailTemplateFor) (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail). |
| `EmailDispatcher.sendMessage`, `EmailDispatcher.sendMessageWith` | method | Builds the message (text only, or multipart/alternative with the HTML last) and sends it. `sendMessageWith` writes extra header lines after `Subject`, each passed through `sanitizeHeader`; the lines are the server's own, never request text (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessage) (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessageWith). |
| `sendMail` | func | `net/smtp` with the TLS rules in its comment: implicit TLS on port 465, STARTTLS elsewhere. A password is never sent unencrypted, and neither is a user name: with no STARTTLS offered the send fails when `SMTP_PASSWORD` or `SMTP_USER` is set. With neither set, plain SMTP is allowed only to a private address (loopback, RFC 1918, `fc00::/7`, judged on the address the connection reached); a public address still needs TLS. TLS 1.2 minimum. Authentication (`AUTH PLAIN`) runs after STARTTLS, and a configured user with no `AUTH` offered fails (src: backend/internal/server/notify/email.go#sendMail). |
| `smtpOptionsFor`, `usesImplicitTLS` | func | Reads the SMTP host, port, user and password from the config, and chooses implicit TLS for 465 (src: backend/internal/server/notify/email.go#smtpOptionsFor) (src: backend/internal/server/notify/email.go#usesImplicitTLS). |
| `isPrivateIP` | func | Loopback and RFC 1918 or `fc00::/7` only. Link-local and carrier-grade NAT are not private here (src: backend/internal/server/notify/email.go#isPrivateIP). |
| `smtpTimeout` | const | 20 seconds, for the dial and for the whole conversation (src: backend/internal/server/notify/email.go#smtpTimeout). |
| `sanitizeHeader`, `validateSendAddresses` | func | `sanitizeHeader` replaces each CR and LF in a header value with a space, then trims the ends; it does not refuse. `validateSendAddresses` refuses a recipient or sender that `mail.ParseAddress` does not accept as one address. Together they stop header injection through the subject and the addresses (src: backend/internal/server/notify/email.go#sanitizeHeader) (src: backend/internal/server/notify/email.go#validateSendAddresses). |

### Webhooks

| Symbol | Kind | What it does |
|---|---|---|
| `WebhookDispatcher` | type | Fans an event out to the enabled webhooks that subscribe to it, and records each result (src: backend/internal/server/notify/webhook.go#WebhookDispatcher). |
| `WebhookDispatcher.Dispatch` | method | Ignores an event none of whose kinds is a webhook event (so `guest.link_resent` is never sent). With a queue, an event with no `TargetWebhook` is fanned out and one with a target is delivered; without a queue it posts to every enabled, unpaused, subscribed hook whose filter admits the ticket, in a goroutine each, and failures are recorded and not returned (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch). When the hook's stored layouts could not be decoded (`LayoutsUnreadable`), the attempt sends the default messages and logs a warning with the hook id (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued). A hook with `Paused` set is not sent and its queued copy is dropped with `DropPaused` (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.paused). The store sets `Paused` for two causes: an API key that is no longer active, and a stored signing secret that cannot be opened, which also clears the secret and sets `SecretUnreadable` (src: backend/internal/database/authstore/authstore.go#SecretUnreadableReason) (src: backend/internal/database/authstore/authstore.go#WebhookConfig). |
| `WebhookDispatcher.fanOut` | method | Turns the webhook channel's one row for a change into one row per subscribed, unpaused hook, each holding the event as that hook needs it (`rowFor`: never an address, and for a raw hook ids only). Since #740 all the rows are queued and the fan-out row is taken in one transaction (`queueChildren`, the same `Split` the email split uses): a fan-out that fails part way queues nothing and is tried again whole, and one that committed is never run again. Each per-hook row id is `uuid.NewSHA1(parent, hook id)` (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/internal/server/notify/webhook_body.go#rowFor) (test: backend/internal/server/notify/webhook_fanout_pg_test.go#TestFanOut_ARerunOfATakenParentQueuesNothing). |
| `WebhookDispatcher.deliverQueued` | method | One attempt at one hook's row. It settles, without failing, a row whose hook is deleted, disabled, paused, no longer subscribed, pointed at another URL (`urlHash` differs), or whose filter no longer admits the ticket, marking the history entry dropped with the matching reason (`DropDisabled`, `DropPaused`, `DropUnsubscribed`, `DropURLChanged`, `DropFilter`, `DropUnbuildable`). It posts with the row id as the delivery id. Retry applies to timeouts, DNS, TLS and connection errors, to a 5xx and to a 429; a refused address, any other status or an unbuildable request is not retried. A receiver's `Retry-After` is returned to the worker. On the last attempt the row's content is scrubbed (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/webhook.go#shouldRetry) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.scrubFailedRow). |
| `WebhookDispatcher.withPlacement` | method | Fills in the names the hook's layout for this event shows (the category path and who holds the ticket), from the ids the row holds, as they are at this attempt: nothing read is stored. It reads only when `needsNames(layoutFor(hook, event))`, the row has ticket state and an event source is wired, so a layout with neither line costs no query. A read that fails sends the message without those lines and logs it, because the lines are an addition to a message that is complete without them and must not hold a notification back. A row queued before the ticket's state was kept has no ids, so its classification, holder and priority lines are left out (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadOnlyWhenLayoutNeedsThem) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadFailureSendsWithoutLines). |
| `WebhookDispatcher.post` | method | One attempt: a POST with the delivery and event headers, and the signature headers when the hook has a secret. A non-2xx status returns the `Retry-After` the receiver asked for. `parseRetryAfter` accepts delta-seconds or an HTTP date and clamps the result to between 0 and one hour (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (src: backend/internal/server/notify/webhook.go#parseRetryAfter). |
| `WebhookDispatcher.Redeliver` | method | Queues a recorded delivery again as a new delivery with a new id. It refuses with `ErrWebhookNotFound`, `ErrWebhookDisabled`, `ErrWebhookPaused`, `ErrWebhookSecretUnreadable` (a paused hook whose signing secret cannot be read; it also matches `ErrWebhookPaused`), `ErrDeliveryNotFound`, `ErrWebhookNotSubscribed`, `ErrWebhookFilterExcludes` or `ErrWebhookFilterUnverifiable`, and for a chat or ticket-system hook rebuilds the message from the ticket as it is now, because the kept copy has no content (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Redeliver). |
| `SignatureV2Header` | const | `X-GHD-Signature-V2`: the value is `sha256=` followed by the hex HMAC-SHA256, keyed with the hook's secret, of `<timestamp>.<delivery id>.<body>`, where the timestamp is the Unix time in seconds sent in `X-GHD-Timestamp` and the delivery id is sent in `X-GHD-Delivery`. Each retry signs anew with a new timestamp (src: backend/internal/server/notify/webhook.go#SignatureV2Header) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post). |
| `SignatureHeader`, `LegacySignatureHeader` | const | Body-only signatures, `X-GHD-Signature` and `X-OHD-Signature`, both marked deprecated in the code. Each value is `sha256=` followed by the hex HMAC-SHA256 of the body alone (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/notify/webhook.go#LegacySignatureHeader). |
| `DeliveryHeader`, `EventHeader`, `TimestampHeader` | const | `X-GHD-Delivery`, `X-GHD-Event`, `X-GHD-Timestamp` (src: backend/internal/server/notify/webhook.go#DeliveryHeader). |
| `classifyDeliveryError`, `DeliveryErrors` | func, var | `DeliveryErrors` lists the seven stored classes: `http_status` (set by `post` for a non-2xx answer), and the six that `classifyDeliveryError` maps a transport error to: `timeout`, `dns`, `tls`, `blocked_address` (safehttp refused an internal address), `connection` and `other`. A class, never a message (src: backend/internal/server/notify/webhook.go#classifyDeliveryError) (src: backend/internal/server/notify/webhook.go#DeliveryErrors). |
| `Format`, `Formats` | type, var | Five payload formats: `raw`, `slack`, `teams`, `discord`, `jira` (src: backend/internal/server/notify/format.go#Format) (src: backend/internal/server/notify/format.go#Formats). |
| `summarize`, `renderers` | func, var | One summary of an event, rendered by the format's renderer (src: backend/internal/server/notify/format.go#summarize) (src: backend/internal/server/notify/format.go#renderers). The renderers are `renderSlack`, `renderTeams`, `renderDiscord` and `renderJIRA`. The summary holds the text of every line a layout may ask for (`Classification`, `Holder`, `PriorityText`, `StatusText`, `Also`, `Body`) and a `Layout` pointer; a renderer asks `summary.layout(format)` for the layout and `summary.lines(layout)` for the lines that have something to say (src: backend/internal/server/notify/format.go#summary) (src: backend/internal/server/notify/format.go#summary.layout) (src: backend/internal/server/notify/format.go#summary.lines). |
| `bodyFor` | func | Builds the body of one attempt for a hook: for the raw format the event's JSON, otherwise the format's renderer on `summarize(ev, baseURL)`. When the hook has a stored layout for the event's type it is put on the summary; otherwise the summary carries none and the renderer uses the default (src: backend/internal/server/notify/format.go#bodyFor). |
| `DefaultLayout`, `layoutFor`, `hasChatLayout`, `needsNames` | func | The chat message layout (#697). `hasChatLayout` is true for Slack, Teams and Discord only: a layout stored on a raw or JIRA hook is kept and does nothing. `DefaultLayout(format, event)` is the message as it was before layouts existed, written as data: the subject on, then (on `ticket.created`, for Slack and Teams only, never Discord) the classification and holder lines, then the changes line, then the reply line on every event that `notification.OfferedFields` offers a reply for; the lines are a fresh slice. `layoutFor(hook, event)` is the hook's own layout for the event or the default, and the zero layout for a format with none. `needsNames` is true when a layout has a classification or holder line, the only two that need names read from the database, so a layout without them costs no query (src: backend/internal/server/notify/layout.go#DefaultLayout) (src: backend/internal/server/notify/layout.go#layoutFor) (src: backend/internal/server/notify/layout.go#hasChatLayout) (src: backend/internal/server/notify/layout.go#needsNames) (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_ReproducesToday) (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_StaysWithinOfferedFields). |
| `placementLines`, `priorityLine`, `statusLine`, `placementName` | func | The text of the layout lines. `placementLines` gives the classification as `Category > Type > Item` (only the levels with a name) and the holder as `Group: G · Assignee: A` (only the parts that have one), or `Unassigned` when the ticket holds nothing (decided from the ids, never from a missing name: a deleted assignee adds nothing and is not "Unassigned"), both empty when the names were not read. It builds them for any event now, not only `ticket.created`. `priorityLine` is `Priority: ` plus the stored enum word with a capital, empty for a row with no ticket state. `statusLine` is `Status: ` plus the status name that `statusFor` allows (only when one of the hook's kinds is a status kind). `placementName` makes a name one line (every run of whitespace, line breaks and Unicode line separators becomes one space) and cuts it at 100 characters, ending in `…` (src: backend/internal/server/notify/format.go#placementLines) (src: backend/internal/server/notify/format.go#priorityLine) (src: backend/internal/server/notify/format.go#statusLine) (src: backend/internal/server/notify/format.go#placementName). |
| the chat renderers' layout handling | func | Each renderer writes the header `[tracking number] headline`, then the subject (after " — " in Slack and Discord, a block in Teams) only when the layout's `Subject` is on and the subject is not empty, then one line per layout line that has text, in the layout's order, then the ticket link. The reply line is quoted (`> `) in Slack and Discord and is its own plain block in Teams; Teams sets the classification and holder blocks quietly (`IsSubtle`). Every value is escaped for the format (Slack `&`, `<`, `>`; Teams and Discord Markdown), a reply is cut at 1000 characters, and no mention entity is emitted (src: backend/internal/server/notify/format_slack.go#renderSlack) (src: backend/internal/server/notify/format_teams.go#renderTeams) (src: backend/internal/server/notify/format_discord.go#renderDiscord) (test: backend/internal/server/notify/layout_test.go#TestRender_LayoutDrivesLinesAndOrder) (test: backend/internal/server/notify/layout_test.go#TestRender_EmptyLayoutIsHeaderAndLink). |

### Templates

| Symbol | Kind | What it does |
|---|---|---|
| `Templates` | func | The registry: one entry per content template in `contentDefs`, plus the header and footer shells (src: backend/internal/server/notify/templates.go#Templates). |
| `contentDefs` | var | The content templates by name. Its length is 27 at the pinned sha (the entries of the block, counted with `awk`), and `templates/` holds 27 `.tmpl` files. The three added by #696 are `ticket_cc_added`, `ticket_cc_added_notice` and `ticket_cc_added_notice_guest` (src: backend/internal/server/notify/templates.go#contentDefs). |
| `ValidateTemplate` | func | Checks a subject and body before they are saved. It walks the parsed template, and each field is checked against the variables the template declares and its size (src: backend/internal/server/notify/templates.go#ValidateTemplate) (src: backend/internal/server/notify/templates.go#checkText). |
| `ValidateHTML`, `RenderHTML` | func | Checks an operator's HTML against an element and attribute allow list and refuses a template call outside text or a link href (src: backend/internal/server/notify/html_validate.go#ValidateHTML) (src: backend/internal/server/notify/html_validate.go#RenderHTML). |
| `OverCapHTML`, `CheckJoinedHTML` | func | The joined size of a mail's HTML (header, body, footer) against the cap, measured with worst-case values so what passes a save cannot fail a send. A stored row can be written straight to the database, past the save's checks, so the size measure first walks the source and refuses what the walk does not accept (only fields and `{{if}}`, each run once) before it executes anything (#584). The copy notice is joined to every content template's HTML part, so its worst-case size (`ccNoticeWorstBytes`) is added to each total (src: backend/internal/server/notify/html_joined.go#OverCapHTML) (src: backend/internal/server/notify/html_joined.go#CheckJoinedHTML). |

### Constructors, sources and the template API

The exported names that callers in `cmd/server` and `internal/server` use and that the tables above do not give. Each is one line; the signature is in the cited file.

| Symbol | Kind | What it is |
|---|---|---|
| `NewCCMailDispatcher` | func | Builds the copy step around the next dispatcher and a `CCMailPrep` (src: backend/internal/server/notify/cc_mail.go#NewCCMailDispatcher). |
| `NewGuestLinkDispatcher` | func | Builds the send-time guest-link step around the next dispatcher (src: backend/internal/server/notify/outbox.go#NewGuestLinkDispatcher). |
| `NewVerificationDispatcher` | func | Builds the `verification` channel around a send function (src: backend/internal/server/notify/outbox.go#NewVerificationDispatcher). |
| `VerificationDispatcher.WithPasswordReset` | method | Adds the password-reset send step that a password-reset event needs (src: backend/internal/server/notify/outbox.go#VerificationDispatcher.WithPasswordReset). |
| `NewStaffFanout`, `NewStaffMailDispatcher` | func | Build the staff fan-out and the staff send-time step from the staff sources (src: backend/internal/server/notify/staff.go#NewStaffFanout) (src: backend/internal/server/notify/staff.go#NewStaffMailDispatcher). |
| `StaffUsers`, `StaffGroups`, `StaffFollowers` | type | The parts of the user, group and follower services that the staff fan-out and the staff mail read; `StaffUsers` is "the part of the user service staff mail reads" (src: backend/internal/server/notify/staff.go#StaffUsers) (src: backend/internal/server/notify/staff.go#StaffGroups) (src: backend/internal/server/notify/staff.go#StaffFollowers). |
| `CCMailPrep` | type | The send-time step that returns a copy's event with the copy's address, link and read-only flag (src: backend/internal/server/notify/cc_mail.go#CCMailPrep). |
| `NewWebhookDispatcher` | func | Builds the webhook dispatcher on a `WebhookStore`, the base URL and a logger. Its HTTP client is `safehttp.Client(10 * time.Second)`: the address guard, and 10 seconds for one request. Every POST is sent as `Content-Type: application/json` (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher). |
| `WebhookDispatcher.WithQueue` | method | Attaches the outbox queue, which turns the dispatcher's sends into queued rows (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.WithQueue). |
| `WebhookDispatcher.SetSource` | method | Attaches the `EventSource` that supplies ticket facts to a webhook payload (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.SetSource). |
| `WebhookStore`, `WebhookLookup`, `WebhookHistory`, `EventSource`, `EventRewriter`, `WebhookQueue`, `TicketFacts` | type | The collaborators of the webhook dispatcher. `WebhookHistory` keeps each delivery's attempts and the event `Redeliver` sends again. `EventSource` reads the ticket fresh, so `Redeliver` can rebuild a chat message. `EventRewriter` is implemented by an outbox that can replace a queued row's event, which the dispatcher uses to clear a failed row's content. `WebhookQueue` turns a send into per-hook retried deliveries; without one a send happens at once and is never retried. `TicketFacts` holds the values a chat or ITSM message names, read from the ticket as it is now (src: backend/internal/server/notify/webhook.go#WebhookStore) (src: backend/internal/server/notify/webhook.go#WebhookLookup) (src: backend/internal/server/notify/webhook.go#WebhookHistory) (src: backend/internal/server/notify/webhook.go#EventSource) (src: backend/internal/server/notify/webhook.go#EventRewriter) (src: backend/internal/server/notify/webhook.go#WebhookQueue) (src: backend/internal/server/notify/webhook.go#TicketFacts). |
| `WebhookEvents`, `IsWebhookEvent` | var, func | The webhook event names, and whether a name is one (src: backend/internal/server/notify/webhook.go#WebhookEvents) (src: backend/internal/server/notify/webhook.go#IsWebhookEvent). |
| `DropReasons` | var | Every drop reason of a webhook history entry, for the test that pins them to the database CHECK (src: backend/internal/server/notify/webhook.go#DropReasons). |
| `EmailDispatcher.WithTemplates` | method | Attaches the stored template overrides (a `emailtemplate.Reader`) and the site namer (src: backend/internal/server/notify/email.go#EmailDispatcher.WithTemplates). |
| `SiteNamer` | type | Gives the site name for the templates (src: backend/internal/server/notify/email.go#SiteNamer). |
| `EmailDispatcher.PreviewDraft`, `EmailDispatcher.PreviewDraftHTML` | method | Render an unsaved text or HTML draft for the admin preview, returning a `Preview` (src: backend/internal/server/notify/email.go#EmailDispatcher.PreviewDraft) (src: backend/internal/server/notify/email.go#EmailDispatcher.PreviewDraftHTML). |
| `EmailDispatcher.SendTest` | method | Sends a `Preview` to one address; `ErrEmailNotConfigured` when SMTP is not set up (src: backend/internal/server/notify/email.go#EmailDispatcher.SendTest) (src: backend/internal/server/notify/email.go#ErrEmailNotConfigured). |
| `EmailDispatcher.SendVerificationEmail`, `EmailDispatcher.SendPasswordResetEmail` | method | Send the signup verification and the password-reset mail to an address, with the token and base URL (src: backend/internal/server/notify/email.go#EmailDispatcher.SendVerificationEmail) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendPasswordResetEmail). |
| `Preview` | type | A draft rendered with sample data, as it would be mailed: `Subject`, `Body` and `HTML` (empty when the draft has no HTML part) (src: backend/internal/server/notify/email.go#Preview). |
| `ErrRawGuestToken` | var | The error for a raw guest token in a queued row; the row encoding lives in the notification package (src: backend/internal/server/notify/outbox.go#ErrRawGuestToken). |
| `Variable`, `TemplateDef`, `TemplateError`, `InvalidTemplateError`, `BrokenTemplate`, `OverCap` | type | The template variable, the template definition (with `VarNames`), the template error, the invalid-template error, a stored override that no longer validates, and an HTML part that is over the size limit (src: backend/internal/server/notify/templates.go#TemplateDef) (src: backend/internal/server/notify/templates.go#Variable) (src: backend/internal/server/notify/templates.go#TemplateError) (src: backend/internal/server/notify/templates.go#InvalidTemplateError) (src: backend/internal/server/notify/templates.go#BrokenTemplate) (src: backend/internal/server/notify/html_joined.go#OverCap). |
| `LookupTemplate`, `SampleVars`, `RenderTemplate`, `RenderHTML`, `RenderHTMLUnchecked` | func | Find a template by name, make sample variables for a preview, render a subject and body, and render HTML. `RenderHTMLUnchecked` renders without validating, and is for source this package generated itself (src: backend/internal/server/notify/templates.go#LookupTemplate) (src: backend/internal/server/notify/templates.go#SampleVars) (src: backend/internal/server/notify/templates.go#RenderTemplate) (src: backend/internal/server/notify/html_validate.go#RenderHTML) (src: backend/internal/server/notify/html_joined.go#RenderHTMLUnchecked). |
| `BrokenTemplates`, `BrokenTemplatesFor` | func | List the stored overrides that no longer validate, the second with the site name (src: backend/internal/server/notify/templates.go#BrokenTemplates) (src: backend/internal/server/notify/templates.go#BrokenTemplatesFor). |
| `WarnBrokenTemplates` | func | Logs each stored override that no longer validates and returns how many; `cmd/server` calls it at start (src: backend/internal/server/notify/templates.go#WarnBrokenTemplates). |
| `TemplateLister` | type | The source `WarnBrokenTemplates` reads the stored overrides from (src: backend/internal/server/notify/templates.go#TemplateLister). |
| `CheckJoinedHTML` | func | Checks one candidate override against the joined size limit (src: backend/internal/server/notify/html_joined.go#CheckJoinedHTML). |
| `MaxSubjectBytes`, `MaxBodyBytes`, `MaxRenderedBytes` | const | The caps on a subject (200 bytes), a body (8 KiB) and a rendered text mail (64 KiB) (src: backend/internal/server/notify/templates.go#MaxSubjectBytes) (src: backend/internal/server/notify/templates.go#MaxBodyBytes) (src: backend/internal/server/notify/templates.go#MaxRenderedBytes). |
| `MaxHTMLBytes`, `MaxRenderedHTMLBytes` | const | The caps on an HTML source (64 KiB) and on the HTML that is sent (100 KiB), because a mail client clips a message near 102 KB (src: backend/internal/server/notify/html_validate.go#MaxHTMLBytes) (src: backend/internal/server/notify/html_validate.go#MaxRenderedHTMLBytes). |
| `NameHeader`, `NameFooter` | const | The template names of the header and footer shells, `_header` and `_footer` (src: backend/internal/server/notify/templates.go#NameHeader) (src: backend/internal/server/notify/templates.go#NameFooter). |
| `GroupRequester`, `GroupStaff`, `GroupAccount`, `GroupShared` | const | The groups a content template is listed under (src: backend/internal/server/notify/templates.go#GroupRequester) (src: backend/internal/server/notify/templates.go#GroupStaff) (src: backend/internal/server/notify/templates.go#GroupAccount) (src: backend/internal/server/notify/templates.go#GroupShared). |
| `Format.IsValid` | method | Reports whether a format name is one of `Formats` (src: backend/internal/server/notify/format.go#Format.IsValid). |

## Flows

The channel wiring is set in `cmd/server/main.go` (the `outboxSenders` map, built by (src: backend/cmd/server/outbox_wiring.go#outboxSenderMap)). It has three channels, `email`, `webhook` and `verification` (`outboxChannels`), and `checkOutboxWiring` refuses to start when a queued channel has no sender or `verification` is not queued. The `email` channel is a chain built by `NewChangeSplitter(NewEmailChannel(emailDisp, userSvc, srv, srv.PrepareGuestLink, srv.PrepareCCMail), ...)`: a row meets `ChangeSplitter` first; what the splitter passes on or queues then meets `StaffMailDispatcher`, then `GuestLinkDispatcher`, then `CCMailDispatcher`, then `EmailDispatcher` (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel). The `webhook` channel is `WebhookDispatcher` with a queue, and `verification` is `VerificationDispatcher`. No `Multi` dispatcher exists any more.

```mermaid
flowchart LR
    TX[ticket change, written in its own transaction by txrunner] --> RE[(row: email, with Kinds)]
    TX --> RW[(row: webhook)]
    OD[OutboxDispatcher: guest link resend, signup, password reset] --> RE2[(row: email, no Kinds)]
    OD --> RV[(row: verification)]
    RE --> W[Worker.RunOnce]
    RE2 --> W
    RW --> W
    RV --> W
    W --> CS[ChangeSplitter]
    CS -->|children: requester, staff, copies| RC[(child rows: email)]
    RC --> SM[StaffMailDispatcher]
    CS -->|no Kinds| SM
    SM --> GL[GuestLinkDispatcher]
    GL --> CC[CCMailDispatcher]
    CC --> EM[EmailDispatcher]
    W --> WH[WebhookDispatcher]
    W --> VD[VerificationDispatcher]
```

Caption: how a domain event reaches a sender. A ticket change's rows are written in the change's own transaction; `OutboxDispatcher` queues only the events that are not changes to a ticket. The worker hands each row to the dispatcher for its channel. `ChangeSplitter` settles a change's email row and queues one child row per recipient in one transaction. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/server/notify/outbox.go#Worker.RunOnce) (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/cmd/server/outbox_wiring.go#outboxSenderMap)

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

- `cmd/server/main.go` builds the dispatchers, the webhook dispatcher and the worker, and starts `outboxWorker.Run` in a goroutine on the scheduler context; the worker stops when that context ends, and rows still queued stay queued (src: backend/cmd/server/main.go#run).
- `internal/server/cc_mail.go` implements `PrepareCCMail`, the `CCMailPrep` the email channel runs, and holds the per-copy mail budgets (10 mails an hour for a change a copy made, 10 for every other change) (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail).
- `internal/server/handler_admin_email_templates.go` calls `notify.Templates`, `notify.BrokenTemplatesFor`, `notify.ValidateTemplate` and `notify.ValidateHTML`. Its preview and test-send paths use the `EmailDispatcher` methods through an interface.
- `internal/server/handler_admin_credentials.go` calls `notify.IsWebhookEvent` and reads `notify.WebhookEvents` when a webhook's event list is saved, and `notify.DefaultLayout` (with `notification.OfferedFields`) to answer `GET /admin/webhooks/message-fields`, the fields each event offers and each chat format's defaults (src: backend/internal/server/handler_admin_credentials.go#Server.handleListMessageFields). Validation of a saved layout (`400 invalid_message_layout`) is described in [[pkg-server]] and [[webhooks]].
- Three more `internal/server` files import the package: `handler_admin_webhook_history.go`, `handler_password_reset.go` and `webhook_source.go` (the `EventSource` implementation).

## Tests

The package has 46 test files and 506 `Test` functions (counted with `grep -h '^func Test' server/notify/*_test.go | wc -l`). Files with `_pg` in the name, for example `webhook_placement_pg_test.go` and `webhook_fanout_pg_test.go`, open the test database through `testutil.NewDB` (which skips when no database is configured, and fails under `CI=true` unless the job says otherwise; see [[pkg-testutil]]). The tests were read at the pinned sha; none was run for this note. Names read for this note:

- (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent) (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_CoversEveryWebhookEvent): every Slack, Teams, Discord and JIRA body for every webhook event, in many shapes (hostile subject, no subject, no ticket state, multi-kind, replies), is a file under `testdata/chat_golden` (560 files) written by the code as it stood before layouts existed; one changed character or key order fails, so a hook with no layout sends the message it sent before, byte for byte. `GHD_UPDATE_GOLDEN=1` rewrites them, and only when a message is meant to change.
- (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_LayoutReadAtEachAttempt) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_RawAndJiraHooksAreNeitherAskedNorChanged) (test: backend/internal/server/notify/webhook_layout_test.go#TestRedeliver_AppliesLayoutAtReplaySend): the layout is read from the hook at every attempt, a raw or JIRA hook is not asked for names and not changed, and a redelivery applies the layout in force when it is sent.
- (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails): a failing channel is retried, then fails.
- (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff): the schedule is 30 seconds at attempt 1, one minute at 2, four minutes at 4, and one hour at 20.
- (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsTheRawErrorExactlyOnce): the stored and logged error is redacted once.
- (test: backend/internal/server/notify/outbox_test.go#TestRedactAddresses_IsLinear): redaction of three hostile shapes (an unclosed quoted local part of 128 KB, and two unclosed IP literals) finishes within 5 seconds, or 60 seconds under `-race`; the unbounded pattern took about 31 seconds.
- (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease): the default batch of 4 fits in the 10-minute lease at 1 minute 40 seconds a send, `safeBatch` never goes below one row, and a lease with room for fewer rows reduces the batch.
- (test: backend/internal/server/notify/permanent_test.go#TestWorker_PermanentErrorFailsAtOnce) (test: backend/internal/server/notify/permanent_test.go#TestWorker_OrdinaryErrorStillRetries): a permanent error is not retried, and an ordinary one is.
- (test: backend/internal/server/notify/email_injection_test.go#TestEmail_SubjectCannotInjectAHeader) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_RecipientCannotInjectAHeader): header injection is refused.
- (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_EachRetrySignsAnew) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ChangingTheDeliveryIDBreaksVerification): the v2 signature.
- (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookSignatureV2_SealedSecretSignsWithPlaintext): a sealed signing secret is read back as plaintext by `authstore` and the v2 signature verifies with it.
- (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends): a hook with `SecretUnreadable` and `Paused` set receives no request, so it is never sent signed with a wrong key or unsigned.
- (test: backend/internal/server/notify/webhook_fanout_pg_test.go#TestFanOut_ARerunOfATakenParentQueuesNothing): a fan-out that committed is not run again after a lease expiry (#740).
- (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_OneRowBecomesTheRequestersMailAndOnePerStaffMember) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ASecondSplitOfTheSameRowQueuesNothingNew) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AFailedInsertLeavesNoChildAndEachMailIsSentOnce): the split, its idempotence and its all-or-nothing queueing.
- (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsNeverCarryAGuestLink) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsNameTheStaffMailed): the copy rows are built fresh from ids, carry no guest link, and name the staff mailed.
- (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_AutoSubmittedOnCCOnly) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_RequesterMailHasNoNotice) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_CopyRowNeverGetsAGuestLink) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_ABudgetSpentIsLoggedAsSpent): the `Auto-Submitted` header and the notice are on a copy's mail and not the requester's, a copy's mail never gets the requester's link, and a spent budget is settled and logged.
- (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NoticeCountsAgainstTheSizeLimit) (test: backend/internal/server/notify/cc_mail_test.go#TestCCNotice_GuestRequesterIsSentTheRequestPage): the notice counts against the HTML size cap, and a guest requester's notice links the `/track` page.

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

> [!question] `Worker.deliver` says a panic fails the row and is "not retried even when the panic came after a guest link was rotated". The code path is `Worker.deliver`'s deferred recover. [[guest-access]] is the chapter that should state what the guest does next (the comment says the guest asks for a new link through `/resend`); this note does not.

> [!question] `WebhookDispatcher.paused` logs "its API key, or that key's owner, is no longer active" for every paused hook. A hook paused because its secret cannot be read gets the same log line, which names the wrong cause. The admin page carries the right reason (`authstore.SecretUnreadableReason`).
