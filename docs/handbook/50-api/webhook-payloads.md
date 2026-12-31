---
title: Webhook payloads
type: note
area: api
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/notify/webhook.go
  - backend/internal/server/notify/webhook_body.go
  - backend/internal/server/notify/format.go
  - backend/internal/server/notify/format_slack.go
  - backend/internal/server/notify/format_teams.go
  - backend/internal/server/notify/format_discord.go
  - backend/internal/server/notify/format_jira.go
  - backend/internal/server/notify/layout.go
  - backend/internal/domain/notification/notification.go
  - backend/internal/domain/notification/channels.go
  - backend/internal/domain/notification/changes.go
  - backend/internal/domain/notification/message_layout.go
design_sections:
  - What subscribers are promised
  - "One action, what a `*` hook receives"
  - 5. How each consumer matches
  - Notifications (v1)
migrations: ["000088"]
openapi_tags: []
aliases: [webhook body, webhook signature, payload formats]
---
# Webhook payloads

What a webhook receiver gets on the wire: the HTTP request, the headers and how to verify the
signature, the event names and which one a hook is told, the exact JSON of the `raw` format,
and the message each chat or ITSM format (`slack`, `teams`, `discord`, `jira`) is built from.
It is for whoever writes a receiver. How hooks are configured, filtered, queued, retried and
recorded is in [[webhooks]]; how a change becomes one event is in [[events-and-outbox]].

**Spec:** `DESIGN.md`, sections "What subscribers are promised", "One action, what a `*` hook
receives" and "5. How each consumer matches". This note maps the spec to the code and states
what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: request method, headers, signatures; event names, opt-in names, the name a hook is told;
the raw body and its per-name payload keys; the four rendered formats and the message layouts
that arrange the three chat ones; what text may appear.

Out: hook configuration, the `message_layouts` field's validation and admin routes, filters,
retries, history and redelivery ([[webhooks]], rules 64 to 68); the outbox
and the event model ([[events-and-outbox]]); outbound address checks ([[ssrf-and-outbound]]).

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks.

## Concepts

- **Kind**: one thing a change did (`ticket.assigned`, `ticket.reopened`). One change can carry several. (src: backend/internal/domain/notification/notification.go#EventType)
- **Name told**: the one kind a hook's delivery is labelled with. (src: backend/internal/server/notify/webhook.go#subscribedKind)
- **Opt-in kind**: a kind sent only to a hook that names it. (src: backend/internal/domain/notification/channels.go#OptInWebhookEvents)
- **Summary**: the one intermediate form every chat or ITSM renderer reads. (src: backend/internal/server/notify/format.go#summary)
- **Layout**: for one hook and one event, whether a chat message carries the subject and which of six optional lines it has, in what order. Absent means the format's default. (src: backend/internal/domain/notification/message_layout.go#MessageLayout) (src: backend/internal/server/notify/layout.go#DefaultLayout)
- Also: [[glossary#Webhook]], [[glossary#Outbox]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `webhook_configs` | `payload_format`, `events`, `secret` read per attempt | [[data-notifications#webhook_configs]] |
| `notification_outbox` | the row a delivery is built from | [[data-notifications#notification_outbox]] |

## Rules

### The request

1. Each attempt is a `POST` to the hook's URL with `Content-Type: application/json`, `X-GHD-Delivery` (the delivery id, the same on every retry of one delivery) and `X-GHD-Event` (the name told). (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (src: backend/internal/server/notify/webhook.go#DeliveryHeader) (spec: DESIGN.md, section "What subscribers are promised")
2. A hook with a non-empty secret also gets `X-GHD-Timestamp` (the attempt's time in Unix seconds) and `X-GHD-Signature-V2`, whose value is `sha256=` and the lower-case hex HMAC-SHA256, keyed with the secret's bytes, of the timestamp, a `.`, the delivery id, a `.` and the body. Each retry signs again with a new timestamp and the hook's current secret. (src: backend/internal/server/notify/webhook.go#SignatureV2Header) (src: backend/internal/server/notify/webhook.go#hmacSHA256) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_EachRetrySignsAnew)
3. A hook with a non-empty secret also gets `X-GHD-Signature` and `X-OHD-Signature`, both `sha256=` and the hex HMAC-SHA256 of the body alone. Both are deprecated because they can be replayed; a receiver should verify `X-GHD-Signature-V2`. (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/notify/webhook.go#LegacySignatureHeader) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_BodyOnlyHeadersAreUnchanged)
4. A hook with no secret gets none of the four signature headers. (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_UnsignedHookCarriesNoSignatureHeaders)

### Event names

5. A hook may subscribe to 17 names: `ticket.created`, `ticket.assigned`, `ticket.status_changed`, `ticket.replied`, `ticket.note_added`, `ticket.resolved`, `ticket.closed`, `ticket.reopened`, `ticket.linked`, `ticket.priority_changed`, `ticket.classified`, `ticket.unlinked`, `ticket.attachment_added`, `ticket.followed`, `ticket.unfollowed`, `sla.breached` and `sla.at_risk`, or to `*`. Names are compared exactly and case-sensitively. The admin API refuses an empty list with 400 `missing_events` and any other name with 400 `invalid_event_name`. (src: backend/internal/domain/notification/channels.go#WebhookEvents) (src: backend/internal/domain/notification/channels.go#IsWebhookEvent) (src: backend/internal/server/handler_admin_credentials.go#checkEvents) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_WebhookEventEnumMatchesCode)
6. `*` and an empty stored list (a legacy value: rule 5 refuses one) mean every name except the opt-in ones, `ticket.followed` and `ticket.unfollowed`, which a hook gets only by naming them. `guest.link_resent`, `ticket.cc_added` and the other non-webhook event types are never sent, whatever the list says. (src: backend/internal/server/notify/webhook.go#subscribedKinds) (test: backend/internal/server/notify/g4_events_test.go#TestSubscribedKinds_FollowEventsAreOptInByName) (test: backend/internal/server/notify/webhook_test.go#TestDispatch_WildcardExcludesGuestLinkResent)
7. A change is delivered once per hook, under the first of its kinds, in a fixed order, that the hook subscribes to. The order is `ticket.created`, `ticket.reopened`, `ticket.resolved`, `ticket.closed`, `ticket.status_changed`, `ticket.assigned`, `ticket.priority_changed`, `ticket.classified`, `ticket.replied`, `ticket.note_added`, `ticket.linked`, `ticket.unlinked`, `ticket.attachment_added`, `ticket.followed`, `ticket.unfollowed`, `sla.breached`, `sla.at_risk`. A change with no kind the hook subscribes to is not delivered to it. (src: backend/internal/domain/notification/changes.go#KindOrder) (src: backend/internal/server/notify/webhook.go#forHook) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AHookOnSeveralNamesGetsOneDelivery) (spec: DESIGN.md, section "One action, what a `*` hook receives")
8. The name told is worked out again at every attempt from the hook's subscription as it is then. (src: backend/internal/server/notify/webhook.go#forHook) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ARetryRecomputesTheNameFromTheSubscriptionNow)

### The raw format

9. A hook whose `payload_format` is `raw` or empty receives a JSON object with exactly five keys, in this order: `Type` (the name told), `TicketID` (UUID), `ActorID` (UUID, or `null` for a change the system made), `Payload` (an object, or `null`), `OccurredAt` (RFC 3339 time). The keys are Go field names, capitalised, because these five fields of the event type have no JSON tag; every other field of the type is tagged `json:"-"` and is never sent. The payload keys inside `Payload` are snake case. A rebuilder reproduces the capitalised names exactly: the raw bytes are pinned by a golden test. (src: backend/internal/server/notify/webhook_body.go#rawBody) (src: backend/internal/domain/notification/notification.go#Event) (test: backend/internal/server/notify/format_test.go#TestBodyFor_RawIsByteIdenticalRegression) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ASingleNameHookGetsExactlyTodaysBody) (test: backend/internal/server/notify/g4_events_test.go#TestRawBody_G4Names)
10. `Payload` carries only the ids that belong to the name told (an allow-list): `new_status_id` for `ticket.status_changed`; `target_id` for `ticket.linked`; `target_id` and `link_type` for `ticket.unlinked`; `reply_id` for `ticket.replied` and `ticket.note_added`; `attachment_id` for `ticket.attachment_added`; `user_id` for `ticket.followed` and `ticket.unfollowed`; `targets`, `policy_id` and `record_id` for `sla.at_risk`, and the same plus `at_risk_targets` for `sla.breached` when the sweep named one (absent, never an empty list, otherwise). Every other name sends `"Payload": null`. (src: backend/internal/server/notify/webhook_body.go#rawKeysFor) (test: backend/internal/server/notify/g4_events_test.go#TestRawBody_G4Names) (test: backend/internal/server/notify/sla_events_test.go#TestRawBody_SLAShapes) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_TheNewNamesAreSubscribableAndCarryNoPayload)
11. When the change also carries an opt-in kind that the hook named, the raw body adds that kind's keys (so a hook told `ticket.assigned` that named `ticket.unfollowed` still learns `user_id`). (src: backend/internal/server/notify/webhook_body.go#rawBody) (test: backend/internal/server/notify/g4_events_test.go#TestOneDelivery_AnUnfollowRidingAReassignmentStaysOptIn)
12. A raw body never holds an address, a subject, a tracking number, a status name or any text; a receiver reads the ticket through the API by `TicketID`. (src: backend/internal/server/notify/webhook_body.go#keepOnly) (test: backend/internal/server/notify/g4_events_test.go#TestRawBody_G4Names) (spec: DESIGN.md, section "What subscribers are promised")
13. A routed assignment made while a ticket is created names no actor under `ticket.assigned`; the same change told as `ticket.created` names the creator. (src: backend/internal/server/notify/webhook.go#forHook) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ARoutedCreateNamesNoActorUnderAssignedAndTheCreatorUnderCreated)

### Chat and ITSM formats

14. `slack`, `teams`, `discord` and `jira` bodies are rendered from a summary; an unknown format is not sent raw: the delivery is skipped and logged (on a queued delivery, marked dropped). (src: backend/internal/server/notify/format.go#bodyFor) (src: backend/internal/server/notify/format.go#renderers) (test: backend/internal/server/notify/format_test.go#TestBodyFor_UnknownFormatIsRefusedNotSentRaw)
15. The summary's reference is the tracking number, else the ticket id; its link is `BASE_URL` + `/tickets/` + ticket id (the staff page, never a guest link); the subject has CR and LF replaced by spaces. (src: backend/internal/server/notify/format.go#summarize) (src: backend/internal/server/notify/format.go#sanitizeSubject) (src: backend/internal/server/notify/format.go#ref)
16. Reply text appears only for a hook whose subscribed kinds include `ticket.replied`, only for a public reply, only in a layout that has the `reply` line (the defaults do, on the events that can announce one) and cut to 1,000 runes; an internal note never carries text. (src: backend/internal/server/notify/format.go#summarize) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestReplyText_OnlyForHooksThatSubscribeToReplies) (test: backend/internal/server/notify/format_test.go#TestRender_InternalNoteBodyNeverLeavesTheServer)
17. The status name appears (in the headline "Status changed to <name>" and in the `status` line of a layout) only for a hook subscribed to `ticket.status_changed`, `ticket.resolved`, `ticket.closed` or `ticket.reopened`. (src: backend/internal/server/notify/format.go#statusFor) (src: backend/internal/server/notify/format.go#statusLine) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestStatusName_OnlyForHooksThatSubscribeToAStatusKind)
18. The headline is fixed text per name: "New ticket", "Assigned", "Status changed to <name>" (or "Status changed"), "New reply" (or "Internal note added" when a `ticket.replied` event is marked internal), "Internal note added", "Priority changed", "Reclassified", "Resolved", "Closed", "Reopened", "Linked to <id> (<type>)", "Unlinked from <id> (<type>)", "Attachment added", "Ticket followed", "Ticket unfollowed", "SLA breached" (or "SLA breached; another target at risk"), "SLA at risk". (src: backend/internal/server/notify/format.go#headline) (src: backend/internal/server/notify/format.go#headlineFor) (test: backend/internal/server/notify/sla_events_test.go#TestHeadline_SLA)
19. When the change has other kinds the hook subscribes to, a line "Also: " lists them in words ("assigned, priority changed"), never their values. The words are the fifteen in `kindPhrases`: created, reopened, resolved, closed, status changed, assigned, priority changed, reclassified, replied, note added, linked, unlinked, attachment added, followed, unfollowed. The kinds `sla.breached` and `sla.at_risk` have no word and never appear in the line. (src: backend/internal/server/notify/format.go#alsoLine) (src: backend/internal/server/notify/format.go#kindPhrases) (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestAlsoLine)
20. A chat message is its fixed first line, the subject when the layout asks for it, the layout's lines and the link. The layout in force for the event is the hook's own for that event or `DefaultLayout`: Slack and Teams default to `classification`, `holder` and `changes` on `ticket.created` and to `changes` on every other event; Discord defaults to `changes`; every default also has `reply` where a public reply can be announced (every kind up to and including `ticket.replied` in the kind order, never `ticket.created`) and `subject` true. A line whose text is empty (a field with nothing to say) is left out, not blank. (src: backend/internal/server/notify/layout.go#DefaultLayout) (src: backend/internal/server/notify/layout.go#layoutFor) (src: backend/internal/server/notify/format.go#summary.lines) (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_ReproducesToday) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_StoredDefaultEqualsAbsent) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_CustomLayoutOrderAndOmission) (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent) (spec: DESIGN.md, section "Notifications (v1)")
21. The six layout lines are `classification` ("Category > Type > Item", only the levels that have a name), `holder` ("Group: G · Assignee: A", the parts that exist, or "Unassigned" when the ticket's ids name neither a group nor a person; a deleted assignee adds nothing and is never "Unassigned"), `priority` ("Priority: High", the stored priority with a capital), `status` ("Status: In Progress", under rule 17), `changes` (the Also line, rule 19) and `reply` (the public reply text, rule 16). `status` is offered only for `ticket.status_changed`, `ticket.resolved`, `ticket.closed` and `ticket.reopened`; `reply` is offered for the events up to `ticket.replied` in the kind order except `ticket.created`; the other four are offered on every webhook event. A layout stored on a `raw` or `jira` hook is kept and does nothing. (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (src: backend/internal/domain/notification/message_layout.go#CatalogueFields) (src: backend/internal/server/notify/format.go#placementLines) (src: backend/internal/server/notify/format.go#holderLine) (src: backend/internal/server/notify/format.go#priorityLine) (src: backend/internal/server/notify/layout.go#hasChatLayout) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_Matrix) (test: backend/internal/server/notify/layout_custom_test.go#TestWebhook_RawAndJiraIgnoreLayouts) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_StatusLineKeepsTheStatusKindRule)
22. The names in `classification` and `holder` are read from the database when the message is sent (`withPlacement`), from the ids the outbox row holds, and only when the layout in force for that event has one of the two lines. A name is one line (runs of white space, line breaks included, become one space) and at most 100 characters, longer ones keeping their first 100 and gaining `…`. A read that fails is logged and the message goes without those two lines; with no source wired the two lines are left out silently. Nothing read is stored in the row. A row queued before the ticket's state was kept holds no ids, so its classification, holder and priority lines are left out. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (src: backend/internal/server/notify/layout.go#needsNames) (src: backend/internal/server/notify/format.go#placementName) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadOnlyWhenLayoutNeedsThem) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadFailureSendsWithoutLines) (test: backend/internal/server/notify/webhook_placement_test.go#TestPlacement_NamesAreNeverStoredInTheOutboxRow)
23. Slack: `{"text", "unfurl_links": false, "unfurl_media": false}`; the text is `*[<ref>]* <headline>`, then ` — <subject>` when the layout has the subject, then each line on its own line (the reply quoted with `> `, every line of it), then `<url|Open ticket>`; `&`, `<` and `>` are escaped. (src: backend/internal/server/notify/format_slack.go#renderSlack) (src: backend/internal/server/notify/format_slack.go#slackEscape) (test: backend/internal/server/notify/format_test.go#TestRenderSlack) (test: backend/internal/server/notify/layout_test.go#TestRender_LayoutDrivesLinesAndOrder)
24. Teams: a `message` with one Adaptive Card (`application/vnd.microsoft.card.adaptive`, version 1.4) whose body is a `type` `AdaptiveCard`, `$schema` `http://adaptivecards.io/schemas/adaptive-card.json`, with `content.msteams` `{"width":"Full"}`; the outer `contentUrl` is `null`. The first text block is `[<ref>] <headline>`, size `Medium` and weight `Bolder`; then a block for the subject when the layout has it, then one block per line (the `classification` and `holder` blocks are `isSubtle` with spacing `Small`, on any event that shows them); every text block sets `wrap`; one `Action.OpenUrl` "Open ticket". (src: backend/internal/server/notify/format_teams.go#renderTeams) (test: backend/internal/server/notify/format_test.go#TestRenderTeams)
25. Discord: `{"content", "allowed_mentions": {"parse": []}, "flags": 4}` (no mentions, embeds suppressed); the content is `**[<ref>]** <headline>`, ` — <subject>` when the layout has it and then the lines (the reply quoted), cut so that it and a newline and the link fit in 1,900 UTF-16 code units. (src: backend/internal/server/notify/format_discord.go#renderDiscord) (src: backend/internal/server/notify/format_discord.go#discordContentLimit) (test: backend/internal/server/notify/format_test.go#TestRenderDiscord_StaysUnderContentLimit) (test: backend/internal/server/notify/format_test.go#TestRenderDiscord_AlwaysDisablesMentionParsing)
26. Teams and Discord put a backslash before each of `[`, `]`, `(`, `)`, `*`, `_`, `~`, `|`, `#`, the backtick and the backslash itself, and before `>` at the start of a line, in the headline, the subject and every line, the reply included. Slack does not use this escaping: it escapes only `&`, `<` and `>`, with `slackEscape`. The reference and the link are written by the server and are not escaped. (src: backend/internal/server/notify/format.go#escapeChatMarkdown) (src: backend/internal/server/notify/format_teams.go#renderTeams) (src: backend/internal/server/notify/format_slack.go#slackEscape) (test: backend/internal/server/notify/format_test.go#TestRenderTeams_EscapesMaskedLinkSyntax) (test: backend/internal/server/notify/format_test.go#TestRenderDiscord_EscapesMaskedLinkSyntax)
27. JIRA: a JSON object with `event`, `ticket_id`, `tracking_number` (empty when unknown, never the id), `subject`, `url`, `occurred_at` (RFC 3339, UTC, whole seconds), and when they apply `internal` (on `ticket.replied` and `ticket.note_added` only), `body`, `status`, `priority` (on `ticket.created`), `linked_ticket_id` and `link_type` (on link changes) and `also`. (src: backend/internal/server/notify/format_jira.go#jiraBody) (src: backend/internal/server/notify/format_jira.go#renderJIRA) (test: backend/internal/server/notify/format_test.go#TestRenderJIRA)

## Edge cases

1. A hook on `ticket.status_changed` alone, for a change that also reopened the ticket: told `ticket.status_changed`, with only `new_status_id`. (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_ASingleNameHookGetsExactlyTodaysBody)
2. A `*` hook and a `ticket.followed` change: nothing sent. (test: backend/internal/server/notify/g4_events_test.go#TestSubscribedKinds_FollowEventsAreOptInByName)
3. A reply that also reopened, to a hook on `ticket.reopened` alone: no `reply_id` and no reply text. (test: backend/internal/server/notify/g4_events_test.go#TestRawBody_ReplyIDOnlyUnderTheReplyNames)
4. A subject with a newline, on Discord: one line, the newline replaced. (test: backend/internal/server/notify/format_test.go#TestRenderDiscord_SubjectNewlineDoesNotForgeLines)
5. Changing the delivery id breaks the V2 signature. (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ChangingTheDeliveryIDBreaksVerification)
6. A ticket filter on the hook does not change the raw body. (test: backend/internal/server/notify/webhook_test.go#TestDispatch_FilterDoesNotChangeTheRawBody)

## Flows

```mermaid
sequenceDiagram
    participant W as Outbox worker
    participant D as Webhook dispatcher
    participant R as Receiver
    W->>D: one row for one hook
    D->>D: forHook: name told and kinds, from the subscription now
    D->>D: filter admits the ticket, placement names read
    D->>D: rawBody (ids only), then bodyFor (raw bytes or a rendered format)
    D->>R: POST body, X-GHD-Delivery, X-GHD-Event, signatures
    R-->>D: status
```

Caption: how one queued delivery's body and headers are built, in code order; retries and
history are in [[webhooks]]. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post)

## Interfaces

### REST

The receiver's side is not a route of this server. `GET /api/v1/admin/webhooks/message-fields` (`listWebhookMessageFields`, an administrator, `webhooks:read` for a key) answers what a layout may hold, all static, as `{"fields": [{"key", "label"}], "events": {<event>: {"offered": [<key>], "defaults": {"slack": <layout>, "teams": <layout>, "discord": <layout>}}}}`. `fields` lists every line key with its label in the order they are offered: `classification` is "Category, type and item", `holder` "Group and assignee", `priority` "Priority", `status` "Status", `changes` "Other changes" and `reply` "Reply text" (`messageFieldLabels`). `events` has one member per webhook event; `offered` is the lines that event may carry and `defaults` is each chat format's `DefaultLayout`, a `{"subject": bool, "lines": [<key>]}` object whose `lines` is `[]` when empty. How a stored layout that cannot be decoded is read, and which layout a redelivery applies, are in [[webhooks]] (rules 67 and 68). (src: backend/internal/server/handler_admin_credentials.go#Server.handleListMessageFields) (src: docs/api/openapi.yaml#listWebhookMessageFields) The event-name enum in
`docs/api/openapi.yaml` is held to the code by a test (rule 5). The hook administration routes
are in [[webhooks]].

### MCP tools

Not applicable.

### UI

The format and event pickers are on the webhook admin page; see [[webhooks]].

## Configuration

- [[env-vars#BASE_URL]]: the base of the link in every rendered message.
- The hook's own `payload_format`, `events`, `secret` and `message_layouts` (see [[webhooks]]); the layouts column is `webhook_configs.message_layouts`, migration 000088 ([[data-notifications#webhook_configs]]).

## Events and audit

The events delivered are the ones ticket changes and the SLA sweep raise; see
[[events-and-outbox]] and [[sla-tracking]]. Building a body writes no audit entry.

## Security notes

- Verify `X-GHD-Signature-V2` and refuse a stale `X-GHD-Timestamp`: the body-only signatures
  can be replayed (rules 2 and 3).
- The raw format is an allow-list of ids, so a key added to an event later stays off the wire
  until someone decides it should go (rule 10).
- Chat text is escaped per format and the subject is kept to one line, so reporter text cannot
  forge a line, a link or a mention (rules 15, 23, 25, 26).
- An internal note's text never leaves the server (rule 16).
- A layout is a field picker: the administrator writes no text, and no address, note text, description, attachment, custom field value, guest link or person's name other than the assignee has a field (rules 20 and 21).

## Tests that pin it

- `backend/internal/server/notify/format_test.go#TestBodyFor_RawIsByteIdenticalRegression`: the raw bytes.
- `backend/internal/server/notify/g4_events_test.go#TestRawBody_G4Names`: payload keys per name.
- `backend/internal/server/notify/sla_events_test.go#TestRawBody_SLAShapes`: SLA bodies.
- `backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody`: the signature.
- `backend/internal/server/notify/format_test.go#TestRenderSlack`, `#TestRenderTeams`, `#TestRenderDiscord`, `#TestRenderJIRA`: the four formats.
- `backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent`: every chat format for every event, byte for byte.
- `backend/internal/server/notify/layout_custom_test.go#TestRender_StoredDefaultEqualsAbsent`: a stored default layout renders as no layout.
- `backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AHookOnSeveralNamesGetsOneDelivery`: one delivery per change.

## Rebuild checklist

- [x] C1 tables linked
- [x] C2 n/a: no route; hook routes in [[webhooks]]
- [x] C3 n/a
- [x] C4 `BASE_URL` linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events linked
- [x] C7 UI linked
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0024-one-event-transactional-outbox]], [[adr-0027-outbound-address-checks]]
- [x] C10 open questions flagged
- [x] C11 headers, signature, names, raw body and formats are stated here
- [x] Feature-specific: signature algorithm exactly (rule 2)

## Open questions

> [!question] DESIGN.md says: "The words are: created, reopened, resolved, closed, status changed, assigned, priority changed, reclassified, replied, note added, linked." The code's `kindPhrases` has fifteen: the same eleven plus unlinked, attachment added, followed and unfollowed. Which list is meant? (spec: DESIGN.md, section "5. How each consumer matches") (src: backend/internal/server/notify/format.go#kindPhrases)
