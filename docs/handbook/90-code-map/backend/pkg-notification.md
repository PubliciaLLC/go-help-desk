---
title: Package notification
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/notification/**
design_sections:
  - Notifications (v1)
migrations: []
openapi_tags: ["Admin: Webhooks"]
aliases: [notification package, events package]
---
# Package notification

`backend/internal/domain/notification`

## Responsibility

The package owns the event: the value a change produces and that the outbox stores. It holds the catalogue of event types, the rule that merges everything one transaction did to one ticket into one event, the rule for which channel can carry an event, the staff recipient rule, the webhook filter, the per-event message layout (the field picker a Slack, Teams or Discord hook uses to choose what its messages carry), and the codec that writes an event to the outbox. It defines the `Outbox` and `Dispatcher` interfaces. It does not deliver anything: the `notify` package sends mail and webhooks, and the `database/outboxstore` package holds the rows.

## Imports

- Allowed: the standard library, `github.com/google/uuid`. It imports no other module package. `slog` is not imported here.
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Delivery is in `internal/server/notify`, and storage is behind the `Outbox` interface, implemented by `backend/internal/database/outboxstore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `EventType` | type | A string kind. 27 constants of this type are declared in `notification.go`, covering tickets, guests, registration, password reset, staff mail, SLA and, since 1.3.0, `ticket.cc_added` and `ticket.requester_changed` (#1124). `ticket.cc_added` is internal: the "you were copied" mail and the requester's notice are rows made from it, no hook is told of it, and it is in neither `KindOrder` nor `WebhookEvents`. `EventType.IsSLA` is true for the two SLA events (src: backend/internal/domain/notification/notification.go#EventType) (src: backend/internal/domain/notification/notification.go#EventTicketCCAdded) |
| `Event` | type | One announcement. Its five untagged fields (`Type`, `TicketID`, `ActorID`, `Payload`, `OccurredAt`) are the webhook body. Every other field is `json:"-"`: typed routing data such as `Recipient`, `TrackingNumber`, `GuestToken` and `StaffUserID`, which never reach a webhook (src: backend/internal/domain/notification/notification.go#Event) |
| `Event` copy fields | field | Ids only, because an address is read when the mail is sent: `CCMail` (the copies mailed about this change), `CCAdded` (the copies this change added), `CCNotifyRequester` (tell the requester a copy was added on their behalf), `CCRequesterGuest` (that requester is a guest, so the notice names `/track`), `CCWriter` (the copy who wrote the change, or nil), `CCFromCopy` (a copy, acting as itself, made the change, which charges the copy budget), `CCStaff` (the staff the change mails, set by the splitter so a copy who is also staff is not mailed twice), and two never stored, set at send time: `CCReadOnly` and `CCAddedByRequester` (src: backend/internal/domain/notification/notification.go#Event) |
| `TicketState`, `Placement`, `SLAAlert`, `SLATarget` | type | The ticket as committed (status, assignee, group, priority, category, type, item, reopen count), the names behind those ids for a Slack or Teams line (never queued), and the SLA event's breached and at-risk targets (src: backend/internal/domain/notification/notification.go#TicketState) (src: backend/internal/domain/notification/notification.go#SLAAlert) |
| `WebhookEvents`, `OptInWebhookEvents` | var | The 17 event names a hook may subscribe to, and the two (`ticket.followed`, `ticket.unfollowed`) a hook only gets when it names them explicitly (src: backend/internal/domain/notification/channels.go#WebhookEvents) |
| `StaffSwitch`, `OverrideMode`, `StaffPrefs`, `StaffOverrides`, `StaffCandidate`, `StaffRecipient`, `ValidOverrideMode` | type, func | The five staff mail switches (`assigned`, `activity`, `group`, `follow`, `sla`), the administrator's three modes (`user`, `on`, `off`), and the inputs and outputs of `StaffRecipients`. `StaffOverrides.Forced` says whether a switch is forced (src: backend/internal/domain/notification/staff.go#StaffSwitch) (src: backend/internal/domain/notification/staff.go#StaffOverrides.Forced) |
| `OutboxRow`, `NewRow`, `ErrRawGuestToken` | type, var | A claimed outbox row (id, channel, serialised event, attempt count including this claim), a child row for the splitter, and the encoder's refusal (src: backend/internal/domain/notification/outbox.go#OutboxRow) (src: backend/internal/domain/notification/codec.go#ErrRawGuestToken) |
| `Event.AllKinds` | method | The kinds of an event, with the Type first when Kinds is empty (src: backend/internal/domain/notification/notification.go#Event.AllKinds) |
| `Change` | type | One field moving from one value to another, as ids or enums only (src: backend/internal/domain/notification/changes.go#Change) |
| `IDChange`, `ValueChange` | func | Constructors for a nullable id change and an always-set value change (src: backend/internal/domain/notification/changes.go#IDChange) |
| `KindOrder` | var | The fixed order of kinds, from the most important. The two SLA kinds are last (src: backend/internal/domain/notification/changes.go#KindOrder) |
| `Changes` | type | The per-transaction collector. It merges raises for one ticket into one event (src: backend/internal/domain/notification/changes.go#Changes) |
| `Changes.Raise` | method | Adds a raise; an event with no kinds and no type is ignored. A type with no kinds becomes a one-kind event. Copy recipient ids merge as a set in the order raised, and the copy writer is the last one named (src: backend/internal/domain/notification/changes.go#Changes.Raise) |
| `Changes.Events` | method | The merged events, in the order tickets were first raised (src: backend/internal/domain/notification/changes.go#Changes.Events) |
| `Carries` | func | Whether a channel (`email`, `webhook`, `verification`, `welcome`, `sla`) can deliver an event at all. An event with copy rows (`CCMail`, `CCAdded` or `CCNotifyRequester`) is carried by `email` (src: backend/internal/domain/notification/channels.go#Carries) |
| `Event.MailsStaff` | method | Whether the event can mean staff mail. An event with `SuppressStaffMail` never does. The kinds that can mean staff mail are `ticket.assigned`, `ticket.reopened`, either SLA kind, and `ticket.replied` when `FromRequester` is set (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) |
| `IsWebhookEvent`, `IsOptInWebhookEvent` | func | Whether a name is a webhook event (or `*`), and whether an event is opt-in (src: backend/internal/domain/notification/channels.go#IsWebhookEvent) |
| `StaffOverrides.Allows` | method | An administrator's on or off for a switch, or else the person's own preference (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) |
| `StaffRecipients` | func | One entry per person who qualifies, after the switch check and the rule that nobody is told about their own action (src: backend/internal/domain/notification/staff.go#StaffRecipients) |
| `WebhookFilter` | type | Category, priority, group, type and item lists, and an Invert flag (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter) |
| `WebhookFilter.Admits` | method | Whether a ticket passes the filter. An empty filter answers `(true, true)` whatever the ticket is; a nil ticket under a filter with a condition is admitted with `known` false (rule 11) (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) |
| `MessageField` | type, const | One line a chat message may carry besides its fixed header and link: `classification`, `holder`, `priority`, `status`, `changes`, `reply`. `CatalogueFields` returns them in the order they are offered (a fresh slice). The set is the ceiling: no address, note text, description, attachment, custom field value, guest link or person's name other than the assignee has a field (src: backend/internal/domain/notification/message_layout.go#MessageField) (src: backend/internal/domain/notification/message_layout.go#CatalogueFields) |
| `MessageLayout`, `MessageLayouts` | type | One event's layout (`Subject` switch and ordered `Lines`) and the map of event name to layout kept on a hook. An event with no entry is sent as its format's default: absent is default, so there is no "default" flag. Both marshal to JSON without nulls (nil lines as `[]`, a nil map as `{}`) (src: backend/internal/domain/notification/message_layout.go#MessageLayout) (src: backend/internal/domain/notification/message_layout.go#MessageLayouts) |
| `MessageLayouts.Validate`, `OfferedFields` | method, func | `Validate` returns the first thing that cannot be saved: a key that is not a webhook event, a line the event does not offer, or a line named twice; it checks events in `WebhookEvents` order so the answer does not depend on map order. `OfferedFields(e)` is the lines an event may carry, in catalogue order, and nothing for an event that is not a webhook event (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (src: backend/internal/domain/notification/message_layout.go#OfferedFields) |
| `EncodeEvent`, `DecodeEvent` | func | The outbox codec. Encoding refuses an event that carries a raw guest token (src: backend/internal/domain/notification/codec.go#EncodeEvent) |
| `Outbox` | interface | Enqueue, Claim with a lease, Delete, Retry, Fail and DeleteFailedBefore (src: backend/internal/domain/notification/outbox.go#Outbox) |
| `Splitter` | interface | Queues child rows and settles the parent row in one transaction (src: backend/internal/domain/notification/outbox.go#Splitter) |
| `HealthReader`, `EmailHealth` | interface, type | The admin's email-failure warning, and counting and requeueing the email that was given up on (src: backend/internal/domain/notification/outbox.go#HealthReader) |
| `Dispatcher` | interface | `Dispatch(ctx, Event) error`. The caller fires and forgets (src: backend/internal/domain/notification/notification.go#Dispatcher) |
| `Noop` | type | A `Dispatcher` that does nothing (src: backend/internal/domain/notification/notification.go#Noop) |
| `RetryAfterError` | type | An error that carries a time for the next try (src: backend/internal/domain/notification/notification.go#RetryAfterError) |

## Rules

1. `Changes` merges every raise for one ticket into one event. Kinds are a set in `KindOrder`. A change is keyed by its field: the first "from" is kept and the last "to" is taken. A payload key from a later raise replaces an earlier one. The strings (tracking number, recipient, subject, status name) are the last non-empty one, the flags are true if any piece said so, and the actor is the first non-nil one. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_MergesRaisesForOneTicketIntoOneEvent) (test: backend/internal/domain/notification/changes_test.go#TestChanges_KindsAreInTheFixedOrder)
2. The collector keeps one event per ticket, and the events stay in the order their tickets were first raised. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_OneEventPerTicket)
3. The event's `Type` is the first kind in `KindOrder`. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_KindsAreInTheFixedOrder)
4. A raise with no kinds and no type is ignored: it is not merged and not written. A raise with a type and no kinds is taken as a one-kind event. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_AnEventWithNoKindsIsIgnored)
5. `Carries("email", ev)` is false for `password.reset_requested`, which has its own channel. It is true for an event with a recipient, a guest link, a staff user, a copy row or, when `Kinds` is set, a kind that may mean staff mail (`len(ev.Kinds) > 0 && ev.MailsStaff()`). (src: backend/internal/domain/notification/channels.go#Carries)
6. `Carries("verification", ev)` is true only for `registration.verify` and `password.reset_requested`. (src: backend/internal/domain/notification/channels.go#Carries)
7. `Carries("webhook", ev)` is true when any kind is a webhook event. `sla` is true only for a change that creates a ticket. Any channel name other than `email`, `webhook`, `verification`, `welcome` and `sla` is passed through: `Carries` returns true for it. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/domain/notification/sla_alert_test.go#TestCarries_SLAEvents)
8. The SLA kinds are webhook events, they are not opt-in, and they are last in `KindOrder`. (test: backend/internal/domain/notification/sla_alert_test.go#TestSLAEvents_AreOrdinaryWebhookEventsAndLast)
9. `StaffOverrides.Allows` gives the administrator's on or off precedence. Any other value defers to the person's own preference. The follow switch reads the activity override. (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) (test: backend/internal/domain/notification/staff_test.go#TestStaffOverrides_Allows) (test: backend/internal/domain/notification/staff_test.go#TestStaffOverrides_FollowUsesTheActivitySwitch)
10. `StaffRecipients` mails each person once. It skips the actor before it reads any switch, so a forced switch cannot mail someone about their own action. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (test: backend/internal/domain/notification/staff_switch_test.go#TestStaffRecipients_TheSwitchDecidesAndTheReasonIsReported)
11. A webhook filter with no conditions admits every ticket. A condition on a missing ticket admits the event with `known` false, and the caller delivers and logs. (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) (test: backend/internal/domain/notification/webhook_filter_test.go#TestWebhookFilter_Admits)
12. `Invert` flips the match of a non-empty filter. (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) (test: backend/internal/domain/notification/webhook_filter_test.go#TestWebhookFilter_Admits)
13. Encoding refuses an event with a raw guest token. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken)
14. Recipient, tracking number, guest token and attributes never reach a webhook body. The copy fields are excluded from the JSON too, so a webhook body is the same with copies on as with them off. (test: backend/internal/domain/notification/notification_test.go#TestEvent_RecipientAndTrackingNumberStayOutOfTheWebhookPayload) (test: backend/internal/domain/notification/notification_test.go#TestEvent_GuestTokenStaysOutOfTheWebhookPayload) (test: backend/internal/domain/notification/cc_event_test.go#TestEvent_CCFieldsAreNotJSON)
15. `ticket.cc_added` is internal: it is not a webhook event and is in neither `WebhookEvents` nor `KindOrder`. (src: backend/internal/domain/notification/notification.go#EventTicketCCAdded) (test: backend/internal/domain/notification/cc_event_test.go#TestEventTicketCCAdded_IsInternal)
16. An event that carries copy rows (`CCMail`, `CCAdded`, or `CCNotifyRequester`) is carried by the `email` channel even with no recipient, link or staff user, because a copy's address is read when the copy is sent. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/domain/notification/cc_event_test.go#TestCarries_CCRowsReachTheEmailChannel)
17. A merge keeps copy ids as a set in the order raised, ORs the requester-notice flags and the copy-origin flag, and takes the last non-nil copy writer. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/cc_event_test.go#TestChanges_MergesCCFields)
18. The outbox codec writes the copy ids, the requester-notice flags, the writer, the staff ids and the copy-origin flag, and a row queued before copies existed reads as having none. `CCReadOnly` and `CCAddedByRequester` are never stored. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/cc_event_test.go#TestEventCodec_RoundTripsCCFields) (test: backend/internal/domain/notification/cc_event_test.go#TestEvent_CCRequesterGuestSurvivesTheOutbox) (test: backend/internal/domain/notification/codec_test.go#TestOutboxRecord_CoversEveryEventField)
19. The webhook events a hook may subscribe to are the 17 names in `WebhookEvents`, and `*` stands for all of them. The two follow events are opt-in. (src: backend/internal/domain/notification/channels.go#IsWebhookEvent) (test: backend/internal/domain/notification/g4_events_test.go#TestOptInWebhookEvents)
20. A message layout is valid only when every key is one of the 17 `WebhookEvents` and every line is offered for that event and listed once. The error names the event, and the line when a line is at fault. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.Validate) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_Validate) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_ValidateNamesTheEvent) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_ValidateRefusesTheForbidden)
21. `OfferedFields` offers `classification`, `holder`, `priority` and `changes` for every webhook event. It adds `status` for the four events about a status (`ticket.status_changed`, `ticket.resolved`, `ticket.closed`, `ticket.reopened`), and `reply` for every event that sorts at or before `ticket.replied` in `KindOrder` except `ticket.created` (those are `ticket.reopened`, `ticket.resolved`, `ticket.closed`, `ticket.status_changed`, `ticket.assigned`, `ticket.priority_changed`, `ticket.classified` and `ticket.replied`), because a change is announced under the hook's first subscribed kind in `KindOrder`, so a reply that also reassigned reaches a hook subscribed to both under `ticket.assigned`. The lines come out in catalogue order. An event that is not a webhook event, such as `ticket.cc_added`, offers nothing. (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (src: backend/internal/domain/notification/message_layout.go#canCarryReply) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_Matrix) (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_OnlyTheCatalogueAndOnlyWebhookEvents)
22. No field name in the catalogue names a forbidden thing (email, address, recipient, note, description, attachment, custom field, requester, actor, follower, guest, link, url, token, body), and the catalogue is exactly the six fields. (test: backend/internal/domain/notification/message_layout_test.go#TestOfferedFields_NeverOffersForbidden)
23. Marshalling a nil `MessageLayouts` writes `{}`, and a layout with nil lines writes `"lines": []`, so the API never sends null for them; a layout round-trips through JSON. (src: backend/internal/domain/notification/message_layout.go#MessageLayouts.MarshalJSON) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_MarshalNilAsEmptyObject) (test: backend/internal/domain/notification/message_layouts_test.go#TestMessageLayouts_JSONRoundTrip)

## Edge cases

1. A raise of a ticket's second and later kinds merges into the first event for that ticket. (test: backend/internal/domain/notification/changes_test.go#TestChanges_MergesRaisesForOneTicketIntoOneEvent)
2. An event with no kinds does not panic. (test: backend/internal/domain/notification/changes_test.go#TestChanges_AnEventWithNoKindsIsIgnored)
3. The outbox codec round-trips the kinds, changes and ticket. (test: backend/internal/domain/notification/codec_test.go#TestEventCodec_RoundTripsKindsChangesAndTicket)
4. The codec reads a row written in the older shape. (test: backend/internal/domain/notification/codec_test.go#TestDecodeEvent_RowsInTheOldShape)

## Who calls it

- Domain packages that import it: `admin`, `passwordreset`, `plugin`, `registration`, `sla` and `ticket` (`go list` at the pinned commit; see [[layering-and-dependencies]]).
- `backend/internal/database/outboxstore/outboxstore.go` implements `Outbox`, `HealthReader` and `Splitter`.
- `backend/internal/database/txrunner/txrunner.go` writes the merged event before a transaction commits (src: backend/internal/database/txrunner/txrunner.go#Runner).
- `backend/internal/database/authstore/authstore.go` and `backend/internal/database/ticketstore/ticketstore.go` import the package.
- Ten `backend/internal/server` files import the package: `cc_mail.go`, `credentials_audit.go`, `handler_admin_credentials.go`, `handler_admin_settings.go`, `handler_guest.go`, `handler_me.go`, `handler_password_reset.go`, `server.go`, `ticket_scope.go` and `webhook_source.go`. `backend/internal/testutil/txrunner.go` imports it too.
- `backend/internal/server/notify/` (`cc_mail.go`, `email.go`, `format.go`, `format_discord.go`, `format_jira.go`, `format_slack.go`, `format_teams.go`, `layout.go`, `outbox.go`, `split.go`, `staff.go`, `webhook.go`, `webhook_body.go`) imports the package for the event, the webhook filter, the message layouts, the staff recipients and the splitter. The notify files are described in [[pkg-notify]].
- `backend/cmd/server/outbox_wiring.go` lists the channels (`email`, `webhook`, `verification`, `welcome`, `sla`) and wires the senders.

## Tests

- `backend/internal/domain/notification/changes_test.go`: merging, ordering, one event per ticket and empty raises (`TestChanges_*`).
- `backend/internal/domain/notification/channels.go` has no test file of its own. `sla_alert_test.go#TestCarries_SLAEvents` covers the SLA rows of `Carries`. No test pins the `email` rule for a password-reset event.
- `backend/internal/domain/notification/staff_test.go` and `staff_switch_test.go`: the switches, the overrides and the recipient reasons.
- `backend/internal/domain/notification/webhook_filter_test.go`: the admit rule, the encoding and the type and item conditions.
- `backend/internal/domain/notification/codec_test.go`: the round trip, the old shape, the raw guest token refusal and a test that the outbox record covers every event field.
- `backend/internal/domain/notification/notification_test.go`: the fields that stay out of the webhook payload.
- `backend/internal/domain/notification/message_layout_test.go` and `message_layouts_test.go`: the offered fields per event, the forbidden-field guard, validation and the JSON shape (Rules 20 to 23).
- `backend/internal/domain/notification/cc_event_test.go`: the internal copy event, copy rows on the email channel, the merge, the codec round trip and the copy fields staying out of the JSON.
- `backend/internal/domain/notification/g4_events_test.go`: the event names (`TestNewEventNames_AreWebhookEventsAndOrdered`), the opt-in webhook events (`TestOptInWebhookEvents`) and the staff-mail suppression flag (`TestEvent_SuppressStaffMail`, `TestEvent_SuppressStaffMail_RoundTripsAndMerges`).

## Chapters it serves

- [[notifications-and-email]]: the staff and requester mail rules.
- [[webhooks]]: the webhook event catalogue and the filter.
- [[events-and-outbox]] (architecture): the transactional outbox and the one-event rule.
- [[data-notifications]] for `notification_outbox`, `webhook_configs` and `webhook_deliveries`.
- [[sla-tracking]] for the SLA alert events.
- [[email-templates]] for the templates that read the staff event.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

`Carries` passes through any channel name it does not know (rule 7). The code comment and the switch do not say whether that is intended.

> [!question] The comment on `StaffRecipients` says the actor check runs "after the switches". The code skips the actor first, and a person is marked as seen only once a switch lets them through. The outcome is the same: the actor is never mailed. Which order is meant? (src: backend/internal/domain/notification/staff.go#StaffRecipients)

No test pins the `email` rule for a `password.reset_requested` event (rule 5). The comment cites the signup mail (#451).
