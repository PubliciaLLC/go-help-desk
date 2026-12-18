---
title: Webhook message layouts
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/notification/message_layout.go
  - backend/internal/server/notify/layout.go
  - backend/internal/server/notify/format.go
  - backend/internal/server/notify/format_slack.go
  - backend/internal/server/notify/format_teams.go
  - backend/internal/server/notify/format_discord.go
  - backend/internal/server/notify/format_jira.go
  - backend/internal/server/notify/testdata/chat_golden/**
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/credentials_audit.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/database/migrations/000088_webhook_message_layouts.up.sql
  - frontend/src/pages/admin/WebhookLayoutFields.tsx
  - frontend/src/pages/admin/WebhooksPage.tsx
design_sections:
  - "Notifications (v1)"
  - "Other protections"
migrations: ["000088"]
openapi_tags: ["Admin: Webhooks"]
aliases: [message layouts, webhook layout, field picker, message-fields]
---
# Webhook message layouts

A Slack, Teams or Discord webhook can choose, for each event it receives, which lines its message carries and in what order. The choice is a field picker over a fixed list of six lines, not a template: an administrator writes no text, so the only untrusted input is the values the lines show. An event with no layout is sent as that format's default, which is byte for byte the message the format sent before layouts existed (#697). This note is the rebuild unit for the feature: the data, the catalogue, the renderers, the API, the editor screen and the golden files that pin the bytes. The hook itself (delivery, retry, signing, history, who may edit it) is [[webhooks]].

**Spec:** `DESIGN.md`, section "Notifications (v1)" (the bullet "Message layout per event") and section "Other protections" (the line on chat payload formats). This note maps the spec to the code. DESIGN.md wins on conflict.

## Scope

In: the six layout fields and which event offers which; the stored shape (`webhook_configs.message_layouts`) and its validation; the default layout of each chat format; how each of Slack, Teams, Discord, JIRA and raw treats a layout; when names are read; the catalogue route; the admin editor; the audit text; the golden files.

Out: the signing, retry, pause and history of a hook ([[webhooks]]); the raw JSON body ([[webhook-payloads]]); the escaping and length rules of chat text in general ([[text-formatting]], rule 34); how an event is raised and queued ([[events-and-outbox]]).

## Concepts

- **Layout**: `{subject, lines}` for one event. `subject` is a switch (the subject sits on the first line in Slack and Discord, in its own block in Teams). `lines` are field names in display order. (src: backend/internal/domain/notification/message_layout.go#MessageLayout)
- **Field**: one of `classification`, `holder`, `priority`, `status`, `changes`, `reply`. The set is the ceiling of what a chat message can ever carry. (src: backend/internal/domain/notification/message_layout.go#MessageField)
- **Catalogue**: the six fields in the order they are offered. (src: backend/internal/domain/notification/message_layout.go#CatalogueFields)
- **Offered fields**: the fields one event may use. (src: backend/internal/domain/notification/message_layout.go#OfferedFields)
- **Default layout**: the layout a format sends for an event when the hook stores none, written as data. (src: backend/internal/server/notify/layout.go#DefaultLayout)
- **Header and link**: every chat message starts with `[tracking number] headline` and ends with a link to the ticket. No layout can remove either. (src: backend/internal/server/notify/format_slack.go#renderSlack)
- **Chat format**: Slack, Teams or Discord. Raw and JIRA are not chat formats here. (src: backend/internal/server/notify/layout.go#hasChatLayout)
- See [[glossary#Webhook]] for the hook itself.

### The six fields

| Field | Label on the admin page | Text it produces | Source of the text |
|---|---|---|---|
| `classification` | Category, type and item | `Hardware > Printer > Toner`: only the levels that have a name, joined by ` > ` | Names read from the database when the message is sent (`placementLines`) |
| `holder` | Group and assignee | `Group: IT Support · Assignee: Jordan Blake`, or only the part that has a name, or `Unassigned` when the ticket holds neither a group nor a person | Same read, and the ids on the row |
| `priority` | Priority | `Priority: High` (the stored enum word with a capital) | The ticket state the row holds |
| `status` | Status | `Status: In Progress` | The status name on the event, and only for a hook that subscribes to a status kind |
| `changes` | Other changes | `Also: assigned, priority changed`: the change's other kinds, as words, never values | The kinds of the change that this hook subscribes to |
| `reply` | Reply text | The public reply text, cut at 1,000 characters | The reply body on the event, only for a public reply to a hook that subscribes to replies |

(src: backend/internal/server/handler_admin_credentials.go#messageFieldLabels) (src: backend/internal/server/notify/format.go#summary.lines) (src: backend/internal/server/notify/format.go#placementLines) (src: backend/internal/server/notify/format.go#priorityLine) (src: backend/internal/server/notify/format.go#statusLine) (src: backend/internal/server/notify/format.go#alsoLine) (src: backend/internal/server/notify/format.go#summarize)

The words used on the `Also:` line, by kind, are `created`, `reopened`, `resolved`, `closed`, `status changed`, `assigned`, `priority changed`, `reclassified`, `replied`, `note added`, `linked`, `unlinked`, `attachment added`, `followed` and `unfollowed`. The two SLA kinds have no phrase and add nothing to the line. (src: backend/internal/server/notify/format.go#kindPhrases)

### Which event offers which field

`classification`, `holder`, `priority` and `changes` are offered on every webhook event. `status` is offered on four events and `reply` on eight. The seventeen webhook events are those of `WebhookEvents`. (src: backend/internal/domain/notification/channels.go#WebhookEvents) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_Matrix)

| Event | `status` offered | `reply` offered |
|---|---|---|
| `ticket.created` | no | no (never on a creation) |
| `ticket.reopened`, `ticket.resolved`, `ticket.closed`, `ticket.status_changed` | yes | yes |
| `ticket.assigned`, `ticket.priority_changed`, `ticket.classified`, `ticket.replied` | no | yes |
| `ticket.note_added`, `ticket.linked`, `ticket.unlinked`, `ticket.attachment_added`, `ticket.followed`, `ticket.unfollowed`, `sla.breached`, `sla.at_risk` | no | no |

The reason for the reply column: a change that has several kinds is announced under the hook's first subscribed kind in `KindOrder`. A reply that also reassigned reaches a hook subscribed to both under `ticket.assigned`, so every kind that sorts before `ticket.replied` can carry the text of a reply. (src: backend/internal/domain/notification/message_layout.go#canCarryReply) (src: backend/internal/domain/notification/changes.go#KindOrder)

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `webhook_configs` | `message_layouts jsonb NOT NULL DEFAULT '{}'` with `CHECK (jsonb_typeof(message_layouts) = 'object')`. Written only through `authstore`. The keys are webhook event names; each value is `{"subject": bool, "lines": [field, ...]}`. | [[data-notifications#webhook_configs]] |
| `audit_log` | `webhook_updated` entries carry the layouts as one flat text (see Events and audit). | [[data-audit]] |

Migration 000088 adds the column with the default `{}` and no data step, so every hook that existed before it keeps sending today's messages. The down migration drops the column. There is no migration 000086 (a number left unused on purpose, DESIGN.md says). (src: backend/internal/database/migrations/000088_webhook_message_layouts.up.sql:6) (src: backend/internal/database/migrations/000088_webhook_message_layouts.down.sql:1) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_DefaultEmptyObject) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_CheckRefusesNonObject)

An example of a stored value (shown as code, so it is an example and not a citation):

```json
{"ticket.created": {"subject": true, "lines": ["priority", "classification"]},
 "ticket.replied": {"subject": false, "lines": ["reply"]}}
```

In Go the value is `notification.MessageLayouts`, a map from event type to `MessageLayout`. A nil map marshals as `{}` and a nil `lines` as `[]`, so the API never sends `null` for either. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts) (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.MarshalJSON) (src: backend/internal/domain/notification/message_layout.go#MessageLayout.MarshalJSON) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_MarshalNilAsEmptyObject)

## Rules

### Storage and meaning

1. Absent means default. An event with no entry in `message_layouts` is sent as the format's default layout. There is no "default" flag and no stored copy of a default, so a default cannot drift from the code. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts) (src: backend/internal/server/notify/layout.go#layoutFor) (spec: DESIGN.md, section "Notifications (v1)")
2. A stored layout that equals the default produces exactly the bytes of no layout, for every event and every golden case. (test: backend/internal/server/notify/layout_custom_test.go#TestRender_StoredDefaultEqualsAbsent)
3. A layout belongs to one event. A layout for `ticket.created` changes no other event's message. (test: backend/internal/server/notify/layout_custom_test.go#TestRender_ALayoutOnlyChangesItsOwnEvent)
4. A layout applies only to Slack, Teams and Discord. A layout stored on a raw or JIRA hook is kept, read by nothing, and is there if the format is changed back. The hook's response always carries it. (src: backend/internal/server/notify/layout.go#hasChatLayout) (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_CreateKeepsLayoutsOnARawHook) (test: backend/internal/server/notify/layout_custom_test.go#TestWebhook_RawAndJiraIgnoreLayouts)
5. The layout is read from the hook at every delivery attempt, like the format, the events and the filter. An edit while a delivery is retrying changes the next attempt's body under the same `X-GHD-Delivery`, and the attempt is signed over the bytes it sends. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_LayoutReadAtEachAttempt) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhookSignatureV2_SignsRenderedLayoutBody)
6. A layout adds nothing to the queued outbox row. The row is the same bytes whatever the hook's layout, and no name is ever stored in it. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (test: backend/internal/server/notify/layout_custom_test.go#TestWebhookRow_LayoutAddsNothingToRow)
7. A redelivery rebuilds the message from the ticket as it is now and lays it out with the layout in force when the replay is sent. (test: backend/internal/server/notify/webhook_layout_test.go#TestRedeliver_AppliesLayoutAtReplaySend)
8. A stored value that does not decode as layouts (written outside the application) reads as no layouts. The hook sends its default messages, the read is not an error, and each attempt logs a warning ("webhook layouts could not be read: sending the default messages"). Any later save of the hook writes `{}` over it, because the store always writes the layouts it holds, which is none. (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/database/authstore/authstore.go#Store.UpdateWebhook) (test: backend/internal/database/database_test.go#TestAuthstore_UndecodableLayoutsReadAsDefault)

### The catalogue and the ceiling

9. A layout may name only the six fields of the catalogue, in the order the administrator chose. The catalogue holds no address, note text, ticket description, attachment, custom field value, guest link or person's name other than the assignee, so none can be chosen. (src: backend/internal/domain/notification/message_layout.go#MessageField) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_NeverOffersForbidden) (spec: DESIGN.md, section "Notifications (v1)")
10. `OfferedFields(e)` is the ceiling for event `e`: `classification`, `holder`, `priority`, then `status` for the four status events, then `changes`, then `reply` where a public reply can ride. It returns nothing for a name that is not a webhook event, including mail-only events such as `guest.link_resent`. The result is always in catalogue order. (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_OnlyTheCatalogueAndOnlyWebhookEvents)
11. `MessageLayouts.Validate` refuses a key that is not a webhook event, a line the event does not offer, and a line named twice. The per-event checks run in the order of `WebhookEvents`; with more than one unknown key, which is named first is not fixed. The message names the event and the field. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_ValidateNamesTheEvent) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_ValidateRefusesTheForbidden)
12. Validation checks that an entry's key is a webhook event, not that the hook subscribes to it, so a layout for an event the hook does not list is accepted and kept. The editor sends such an entry back unchanged. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"sends the whole map, including a layout for an event the hook does not list")
13. A default layout names only lines its event offers, so an editor that starts from a default and the validator that checks what it saves never disagree. (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_StaysWithinOfferedFields)

### Defaults

14. `DefaultLayout(format, event)` is the message as it was before layouts existed, as data. `Subject` is true. For `ticket.created` on Slack and Teams the lines are `classification`, `holder`, `changes`; on Discord a created ticket has `changes` only, because Discord never named where a new ticket landed. Every other event has `changes`, then `reply` when the event offers it. Raw and JIRA have the zero layout. (src: backend/internal/server/notify/layout.go#DefaultLayout) (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_ReproducesToday)
15. `DefaultLayout` returns a fresh slice, so a caller that edits what it is handed (the editor does) cannot change the next default. (test: backend/internal/server/notify/layout_test.go#TestDefaultLayout_ReturnsACopy)
16. The renderers read a default and a stored layout through one path: a summary carries a layout when the hook stores one for the event, and `summary.layout` falls back to `DefaultLayout`. (src: backend/internal/server/notify/format.go#bodyFor) (src: backend/internal/server/notify/format.go#summary.layout)

### Rendering

17. Every chat message is built as header, then the subject if the layout has it, then one block per line of the layout in order, then the ticket link. An empty layout is a header and a link. (src: backend/internal/server/notify/format_slack.go#renderSlack) (test: backend/internal/server/notify/layout_test.go#TestRender_LayoutDrivesLinesAndOrder) (test: backend/internal/server/notify/layout_test.go#TestRender_EmptyLayoutIsHeaderAndLink)
18. A field with no text is no line, never a blank one. A line has no text when its names were not read, the ticket state is missing, no status kind is subscribed, or there is no public reply. (src: backend/internal/server/notify/format.go#summary.lines) (spec: DESIGN.md, section "Notifications (v1)")
19. A row queued before the ticket's state was kept has no ticket state. Its `priority`, `classification` and `holder` lines are left out, and a missing state is never shown as `Unassigned`. (src: backend/internal/server/notify/format.go#holderLine) (src: backend/internal/server/notify/format.go#priorityLine) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_NoTicketStateOmitsTheLines)
20. `Unassigned` is decided from the ids on the row (no assignee user and no assignee group), never from a missing name. A ticket whose assignee has an id and no readable name (a deleted account) adds nothing to the line. (src: backend/internal/server/notify/format.go#holderLine) (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent)
21. `priority` and `holder` are shown to every hook whose layout asks for them, on any event, whatever kinds it subscribes to: they are facts about the ticket, not a change the hook did not ask about. (src: backend/internal/server/notify/format.go#placementLines) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_PriorityAndHolderOnAnyEvent)
22. The `status` line keeps the rule of #506: the status is told only to a hook whose subscribed kinds include a status kind, whatever the layout says. A layout naming `status` on `ticket.assigned` cannot be saved, and the renderer would still not show it. (src: backend/internal/server/notify/format.go#statusFor) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_StatusLineKeepsTheStatusKindRule)
23. The `reply` line carries a public reply and nothing else. The reply body is read only when the event is not internal and the hook's subscribed kinds include `ticket.replied`; it is cut at 1,000 characters. A note's text, or an internal reply's, is not in the summary, so no layout can ask for it. (src: backend/internal/server/notify/format.go#summarize) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_ReplyFieldNeverCarriesNote)
24. Each name in a line (category, type, item, group, assignee, status, priority) is one line of at most 101 characters (100 and the ellipsis): any run of whitespace, line breaks and Unicode line separators included, becomes one space, and a longer name is cut at 100 characters and ends in `…`. The classification and holder lines join several such names, so a line can be longer than 100 characters. (src: backend/internal/server/notify/format.go#placementName) (src: backend/internal/server/notify/format.go#placementNameLimit) (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent)
25. The subject is not shortened. Only a carriage return or line feed in it becomes a space (`sanitizeSubject`), exactly as before layouts existed, so another Unicode line separator in a subject is kept. (src: backend/internal/server/notify/format.go#sanitizeSubject) (spec: DESIGN.md, section "Notifications (v1)")
26. No value can add a line, a block, a mention or a link, in any layout: the values are escaped by each renderer, and every body is JSON built by the server. (src: backend/internal/server/notify/format.go#escapeChatMarkdown) (src: backend/internal/server/notify/format_slack.go#slackEscape) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_HostileValuesStayInert)

### Per format

27. Slack: the text is `*[ref]* headline`, then ` — subject` when the layout has the subject, then each line on its own line, then `<url|Open ticket>`. The reply is quoted with `> ` on every line. `&`, `<` and `>` are escaped as entities in every value. The body also sets `unfurl_links` and `unfurl_media` to false. (src: backend/internal/server/notify/format_slack.go#renderSlack) (test: backend/internal/server/notify/layout_test.go#TestRender_LayoutDrivesLinesAndOrder)
28. Teams: one Adaptive Card (version 1.4) whose body is a bold header block, then a subject block when the layout has it, then one text block per line. The `classification` and `holder` blocks are subtle with small spacing. The reply is its own block and is not quoted. The only action is one `Action.OpenUrl` titled "Open ticket". Values pass through `escapeChatMarkdown`. (src: backend/internal/server/notify/format_teams.go#renderTeams) (src: backend/internal/server/notify/format_teams.go#teamsTextBlock)
29. Discord: the content is `**[ref]** headline`, then ` — subject`, then the lines, then the URL on its own line. The reply is quoted with `> `. The text is cut so that the whole content, URL included, is at most 1,900 UTF-16 units (`discordContentLimit` less one for the newline), and the URL is kept even if the text is cut short. Every body sets `allowed_mentions` to an empty `parse` list and `flags` to 4 (suppress embeds). (src: backend/internal/server/notify/format_discord.go#renderDiscord) (src: backend/internal/server/notify/format_discord.go#discordContentLimit) (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent)
30. JIRA keeps its fixed keys (`event`, `ticket_id`, `tracking_number`, `subject`, `url`, `occurred_at`, then `internal`, `body`, `status`, `priority`, `linked_ticket_id`, `link_type`, `also` where they apply) and reads no layout. A hook with layouts set sends the JIRA bytes the goldens pin for one without. (src: backend/internal/server/notify/format_jira.go#renderJIRA) (test: backend/internal/server/notify/layout_custom_test.go#TestWebhook_RawAndJiraIgnoreLayouts)
31. Raw is returned untouched: `bodyFor` returns the pre-marshalled event for `raw` and for an empty format (a row written before the column existed) before any layout code runs. An unknown format is refused, never sent as raw. (src: backend/internal/server/notify/format.go#bodyFor) (test: backend/internal/server/notify/format_test.go#TestBodyFor_RawIsByteIdenticalRegression)

### When names are read

32. The category path and the holder are the only lines made of names read from the database. They are read at send time, from the ids on the row, in one query, and only when the layout in force for that event has `classification` or `holder`. A layout without either costs no query. (src: backend/internal/server/notify/layout.go#needsNames) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadOnlyWhenLayoutNeedsThem)
33. A name read that fails (or no source wired) sends the message without those lines and logs a warning. It does not fail the attempt, and it never says `Unassigned`. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.withPlacement) (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadFailureSendsWithoutLines)
34. A raw or JIRA hook with layouts is neither asked for names nor changed. (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_RawAndJiraHooksAreNeitherAskedNorChanged)

### API

35. `POST /api/v1/admin/webhooks` and `PATCH /api/v1/admin/webhooks/{id}` accept `message_layouts`. It is checked only when sent. A malformed or refused value is `400 invalid_message_layout`, and a refused create stores nothing. (src: backend/internal/server/handler_admin_credentials.go#checkMessageLayouts) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_InvalidMessageLayout400)
36. On create, absent, `null` and `{}` all mean no layouts. On PATCH, absent keeps the stored layouts, `null` or `{}` clears them, and an object replaces the whole map, so an event the object leaves out returns to its default. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_PatchMessageLayouts_AbsentKeepsNullClearsObjectReplaces)
37. The check is strict. The value must be an object that maps an event name to an object. Each entry may hold only `subject` (a boolean) and `lines` (an array of strings); an unknown key, a `null` entry, a non-boolean subject or a non-array `lines` is refused. A key the server does not know would otherwise be ignored while the administrator thought it worked. (src: backend/internal/server/handler_admin_credentials.go#checkMessageLayouts) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_InvalidMessageLayout400)
38. The refusal message names the event and the field, for example the event `ticket.created` and the field `"reply"`. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_InvalidMessageLayoutNamesTheEventAndField)
39. Every webhook response carries `message_layouts`, `{}` when there are none. (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_ResponseAlwaysCarriesMessageLayouts)
40. Changing a layout asks for no fresh proof of identity, because a layout opens no new destination. Like every edit of a hook it is a signed-in person's: an administrator's API key that holds `webhooks:write` gets `403 session_required` on create and on PATCH (an administrator's key without it gets `403 insufficient_scope`, and a staff member's key or an OAuth client `403 forbidden`). (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_MessageLayoutChangeNeedsNoProof) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_MachineCannotSetMessageLayouts)
41. `GET /api/v1/admin/webhooks/message-fields` answers the catalogue: `fields` (key and label, in catalogue order) and `events` (for each webhook event, `offered` and `defaults` for `slack`, `teams` and `discord`). It is static, reads nothing from the database, and is the same for every caller, so the editor keeps no second copy of the catalogue or of the defaults. (src: backend/internal/server/handler_admin_credentials.go#Server.handleListMessageFields) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestMessageFieldsCatalogue_ShapeAndCapability)
42. The catalogue route is open to an administrator session and to an API key owned by an administrator that holds `webhooks:read`. A key without that scope, and staff who are not administrators, are refused. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestMessageFieldsCatalogue_ShapeAndCapability)

## Edge cases

1. A create with `message_layouts` of `"priority"` (not an object), an array, an unknown event (`ticket.exploded`), a mail-only event (`guest.link_resent`), a `null` entry, an array entry, an unknown key (`color`), a non-boolean subject, a non-array `lines`, a non-string line, an unknown field (`requester_email`), `reply` on `ticket.created`, `status` on `ticket.assigned` or the same line twice is `400 invalid_message_layout`. (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_InvalidMessageLayout400)
2. A PATCH with the same bad values is the same `400`, and the stored layouts are unchanged. (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_InvalidMessageLayout400)
3. A PATCH with `{"enabled": true}` and no `message_layouts` keeps the stored layouts. (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_PatchMessageLayouts_AbsentKeepsNullClearsObjectReplaces)
4. A layout that sets `subject` false and lists no lines is a message of header and link only. (test: backend/internal/server/notify/layout_test.go#TestRender_EmptyLayoutIsHeaderAndLink)
5. A layout asking for `reply` on a note (`ticket.note_added`) or an internal reply never shows the note text. (test: backend/internal/server/notify/layout_custom_test.go#TestRender_ReplyFieldNeverCarriesNote)
6. A hook subscribed to `ticket.reopened` alone, on a change that was also a reply, gets its message without the reply text, as in 1.2.x. (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent)
7. A hostile subject, status, category, group, assignee, priority or reply (a channel mention, a masked link, a line break) stays inert in every layout and format. (test: backend/internal/server/notify/layout_custom_test.go#TestRender_HostileValuesStayInert)
8. The slack default for a creation reads names (one query); the discord default for a creation reads none; a creation whose custom layout drops both lines reads none. (test: backend/internal/server/notify/webhook_layout_test.go#TestWebhook_NamesReadOnlyWhenLayoutNeedsThem)
9. A reply that arrives with a long text on a Discord hook with a 300-character subject is cut so the link survives. (test: backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent)
10. A catalogue request from a key that holds `tickets:read` but not `webhooks:read` is refused. (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestMessageFieldsCatalogue_ShapeAndCapability)

## Flows

### Choosing a layout and sending a message

```mermaid
sequenceDiagram
    participant A as Administrator (session)
    participant P as Webhooks page
    participant S as Server
    participant D as Webhook dispatcher
    A->>P: edit hook, Customise an event
    P->>S: GET /admin/webhooks/message-fields (once, cached)
    S-->>P: fields, offered per event, defaults per format
    A->>P: tick, untick, move lines, Save
    P->>S: PATCH /admin/webhooks/{id} {message_layouts: whole map}
    S->>S: checkMessageLayouts (strict decode, Validate)
    S-->>P: 200 hook with message_layouts
    Note over D: later, per delivery attempt
    D->>D: layoutFor(hook, event) or DefaultLayout
    D->>S: read names only if the layout has classification or holder
    D->>D: renderer builds the body, signs it, POSTs it
```

Caption: the editor reads the catalogue once, saves the whole map, and the dispatcher lays each attempt out from the hook as it is then. (src: backend/internal/server/handler_admin_credentials.go#Server.handleListMessageFields) (src: backend/internal/server/handler_admin_credentials.go#checkMessageLayouts) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/layout.go#layoutFor)

### Lines of a message

```mermaid
flowchart TD
    A[event and hook] --> B{format is slack, teams or discord?}
    B -- no --> R[raw bytes or JIRA fixed keys: layout ignored]
    B -- yes --> C{hook stores a layout for this event?}
    C -- yes --> L[that layout]
    C -- no --> DL[DefaultLayout format event]
    L --> M[summary.lines: keep each field that has text, in order]
    DL --> M
    M --> H[header, optional subject, lines, link]
```

Caption: how a body is chosen. Raw never reaches the layout code; JIRA and raw ignore a stored layout. (src: backend/internal/server/notify/format.go#bodyFor) (src: backend/internal/server/notify/layout.go#layoutFor)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/webhooks/message-fields` | listWebhookMessageFields | Administrator session, or an API key owned by an administrator with `webhooks:read`. (src: docs/api/openapi.yaml#listWebhookMessageFields) |
| POST | `/api/v1/admin/webhooks` | createWebhook | A signed-in administrator session with a fresh proof; never a key (`message_layouts` is an optional body field). (src: docs/api/openapi.yaml#createWebhook) |
| PATCH | `/api/v1/admin/webhooks/{id}` | updateWebhook | A signed-in administrator session; never a key. A layout alone needs no fresh proof. (src: docs/api/openapi.yaml#updateWebhook) |

Every webhook response (`listWebhooks`, `createWebhook`, `updateWebhook`) carries `message_layouts`. The error code `invalid_message_layout` is in [[error-codes]]. The rest of the webhook routes are in [[webhooks]].

### MCP tools

Not applicable: no MCP tool reads or writes a webhook.

### UI

The Webhooks admin page (`frontend/src/pages/admin/WebhooksPage.tsx`, a page under the Integrations hub, see [[admin-hubs]]) shows a "Message layout" fieldset in the hook form for a Slack, Teams or Discord hook. The fieldset is the component `WebhookLayoutFields` (`frontend/src/pages/admin/WebhookLayoutFields.tsx`). The behaviour, each pinned by a test in `frontend/src/pages/admin/WebhooksPage.layout.test.tsx`:

- For raw and JIRA the fieldset is hidden and a line says "Message layout applies to Slack, Teams and Discord." (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"hides the layout for raw and jira and says what it applies to")
- One row for each event the hook is subscribed to; "All events" expands to the ordinary events, and the two opt-in events (`ticket.followed`, `ticket.unfollowed`) appear only when named. (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"lists only the subscribed events") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"expands All events to the ordinary events, and the opt-in events only when named")
- A row says "Default" until customised, then "Custom". The button "Customise" copies the format's default, taken from the catalogue response, into the hook's map; "Reset to default" removes the event's key. (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"prefills the format default when an event is customised") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"prefills the default of the hook\'s format: Discord has no classification or holder")
- A custom row shows an editor: a checkbox "Subject on the first line", then one row per line the event offers. Ticked lines come first in saved order, then the unticked offered lines. Each row has a checkbox and "Move up" and "Move down" buttons; a new tick goes last; the first line cannot move up, the last cannot move down, and an unticked line cannot move. Only ticked lines are saved. (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"moves a ticked line up and down, and a new tick goes last") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"cannot move the first line up, the last down, or an unticked line")
- Unticking the subject and every line saves a subject-less empty layout (header and link only), not a reset. (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"unticking Subject on the first line and every line is saved as a subject-less empty layout")
- The form sends the whole map as `message_layouts`, including an entry for an event the hook does not list. It sends nothing for a hook that has none and was not touched. An edit that resets the last custom event still sends `{}`, or the stored layouts would stay. On create it sends the map. (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"reset removes the event\'s key, and clearing the last custom layout still sends the empty map") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"sends no message_layouts for a hook that has none and was not touched") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"sends the layouts on create")
- Switching the format away from a chat format and back keeps the layouts (the form holds them whatever the format). (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"keeps the layouts when the format is switched away and back")
- The hooks table shows "N custom layout(s)" under the format of a chat hook that has any. (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"shows the custom layout count in the list")
- The editor is keyboard operable and has no accessibility violations with an editor open. If the catalogue cannot be loaded the fieldset says "The message fields could not be loaded." (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"is keyboard operable and has no axe violations with an editor open")

The query key is `['admin', 'webhook-message-fields']` with infinite stale time: the catalogue is static. (src: frontend/src/pages/admin/WebhookLayoutFields.tsx#WebhookLayoutFields) (src: frontend/src/api/admin.ts#getWebhookMessageFields)

The page and its types are in [[fe-pages-admin]] and [[fe-api]].

![Message layout section of a webhook form: ticket.created marked Custom with a Reset to default button, an editor with Subject on the first line, Category type and item, Group and assignee and Other changes ticked and Priority unticked, with Move up and Move down buttons, and ticket.status_changed marked Default with a Customise button](../../assets/screenshots/62-admin-webhook-message-layout.png)

*Screen: the Message layout editor of a new webhook, opened and not saved, signed in as Alex Rivera (admin), extras seed. Shot 62-admin-webhook-message-layout.png, captured at 7ca7e671078d.*

## Configuration

None. No settings key and no environment variable changes a layout, the catalogue or a default. The hook's own fields (URL, secret, format, events, filter) are in [[webhooks]].

## Events and audit

- Events raised: none. The layout changes how an existing webhook event is rendered.
- Audit action: `webhook_updated`, written in the same transaction as the change, only when something an entry can say changed. The entry's state holds `message_layouts` as one string, `event=subject|field,field` for each event, events sorted, joined by `;`, with the word `subject` where the subject is on and nothing where it is off (for example `ticket.created=subject|priority,holder;ticket.replied=|reply`). The key is present only while the hook has layouts; the side with none says `""` when the other has some, so adding the first or removing the last layout shows as a change. A hook with none writes no such key, so every entry an ordinary hook wrote before layouts existed reads as it did. The text holds event and field names only. (src: backend/internal/server/credentials_audit.go#layoutText) (src: backend/internal/server/credentials_audit.go#webhookUpdatedEntry) (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_MessageLayoutChangeAudited)

## Security notes

- The catalogue is the ceiling, and a test fails if a field name contains a word naming something personal or free-form (email, address, recipient, note, description, attachment, custom field, requester, actor, follower, guest, link, url, token, body). (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_NeverOffersForbidden)
- The only person's name a layout can show is the assignee's, and only in the `holder` line. Category, type, item and group names are written by administrators but end up in another service's message, so they are cut to one line of 100 characters, plus the ellipsis when cut. (src: backend/internal/server/notify/format.go#placementName)
- No layout can add text of its own. A Slack message escapes `&`, `<` and `>`; Teams and Discord backslash-escape Markdown; Discord sends no mentions; every body is JSON. (src: backend/internal/server/notify/format_slack.go#slackEscape) (src: backend/internal/server/notify/format.go#escapeChatMarkdown) (test: backend/internal/server/notify/layout_custom_test.go#TestRender_HostileValuesStayInert)
- An internal note's text never reaches any layout (rule 23). (test: backend/internal/server/notify/layout_custom_test.go#TestRender_ReplyFieldNeverCarriesNote)
- Only a person edits a hook, and a layout edit asks for no fresh proof (rule 40). See [[webhooks]] for why a hook's destination needs one.

## Tests that pin it

- `backend/internal/server/notify/chat_golden_test.go#TestChatGolden_EveryFormatEveryEvent`: the golden files. For each of Slack, Teams, Discord and JIRA, each of the 17 webhook events and each applicable case, `bodyFor` is compared byte for byte with a file under `backend/internal/server/notify/testdata/chat_golden/<format>/<event>[_<case>].json` (140 files per format at the pinned commit). The files were written by the code as it stood before the layout renderer existed, so a hook with no layout sends today's message byte for byte. A file nobody reads fails the test ("stale golden file"). To change a message on purpose, run the test with `GHD_UPDATE_GOLDEN=1` and review the diff.
- `backend/internal/server/notify/chat_golden_test.go#TestChatGolden_CoversEveryWebhookEvent`: each event has at least six golden cases, and the number of webhook events is pinned at 17 so a new event must be given cases and a decision about the catalogue.
- `backend/internal/server/notify/format_test.go#TestBodyFor_RawIsByteIdenticalRegression`: the raw body is untouched.
- `backend/internal/server/notify/layout_test.go`: `TestDefaultLayout_ReproducesToday`, `TestDefaultLayout_StaysWithinOfferedFields`, `TestDefaultLayout_ReturnsACopy`, `TestRender_LayoutDrivesLinesAndOrder`, `TestRender_EmptyLayoutIsHeaderAndLink`.
- `backend/internal/server/notify/layout_custom_test.go`: `TestRender_CustomLayoutOrderAndOmission`, `TestRender_ALayoutOnlyChangesItsOwnEvent`, `TestRender_StoredDefaultEqualsAbsent`, `TestRender_PriorityAndHolderOnAnyEvent`, `TestRender_NoTicketStateOmitsTheLines`, `TestRender_StatusLineKeepsTheStatusKindRule`, `TestRender_ReplyFieldNeverCarriesNote`, `TestRender_HostileValuesStayInert`, `TestWebhook_RawAndJiraIgnoreLayouts`, `TestWebhookRow_LayoutAddsNothingToRow`.
- `backend/internal/server/notify/webhook_layout_test.go`: layout read at each attempt, signature over the laid-out body, names read only when needed, a failed read, raw and JIRA untouched, redelivery.
- `backend/internal/domain/notification/message_layout_test.go` and `message_layouts_test.go`: the offered-field matrix, the validator, the JSON shapes.
- `backend/internal/server/handler_admin_webhook_layout_test.go`: create, PATCH semantics, the 400s, the response shape, no proof, no key, the audit text, the catalogue route and its capability.
- `backend/internal/database/database_test.go`: `TestMigration_MessageLayouts_DefaultEmptyObject`, `TestMigration_MessageLayouts_CheckRefusesNonObject`, `TestAuthstore_UndecodableLayoutsReadAsDefault` (need Postgres).
- `frontend/src/pages/admin/WebhooksPage.layout.test.tsx`: the editor.

## Rebuild checklist

- [ ] C1 `webhook_configs.message_layouts` added by migration 000088, default `{}`, CHECK object ([[data-notifications#webhook_configs]])
- [ ] C2 routes listed with operationId and who may call (REST table)
- [ ] C3 MCP twins: n/a, no MCP tool touches a webhook
- [ ] C4 settings keys and environment variables: n/a, none are read
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit action `webhook_updated` with the `message_layouts` text; no new event
- [ ] C7 UI pages and components named (`WebhooksPage.tsx`, `WebhookLayoutFields.tsx`)
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0027-outbound-address-checks]] (the destination rules for a hook); none for layouts
- [ ] C10 open questions flagged
- [ ] C11 facts stated here: the six fields, the offered matrix, the defaults, the per-format shape, validation and codes
- [ ] Feature-specific: the golden files exist for every format and event and pass without `GHD_UPDATE_GOLDEN`; a stored default renders the same bytes as no layout; raw and JIRA ignore layouts; the catalogue route is static

## Open questions

> [!question] DESIGN.md states the Teams reply block, the 1,000-character reply cut and the 100-character name cut, and the code agrees with each. It does not state the Discord content limit; this note states what the code does (1,900 UTF-16 units, link kept). (src: backend/internal/server/notify/format_discord.go#discordContentLimit)

> [!question] The existing [[webhooks]] note carries a stale warning that says migration 000088 "is left unused" and that rule 68 needs the wording "the next save of the hook". The code agrees with the second: any later save of the hook writes `{}` over unreadable layouts (rule 8 here), because `UpdateWebhook` marshals the layouts it holds. No test pins that second half; `TestAuthstore_UndecodableLayoutsReadAsDefault` pins only the read.
