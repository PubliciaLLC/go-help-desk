---
title: Package notification
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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

The package owns the event: the value a change produces and that the outbox stores. It holds the catalogue of event types, the rule that merges everything one transaction did to one ticket into one event, the rule for which channel can carry an event, the staff recipient rule, the webhook filter, and the codec that writes an event to the outbox. It defines the `Outbox` and `Dispatcher` interfaces. It does not deliver anything: the `notify` package sends mail and webhooks, and the `database/outboxstore` package holds the rows.

## Imports

- Allowed: the standard library, `github.com/google/uuid`. It imports no other module package. `slog` is not imported here.
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Delivery is in `internal/server/notify`, and storage is behind the `Outbox` interface, implemented by `backend/internal/database/outboxstore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `EventType` | type | A string kind. 26 constants of this type are declared in `notification.go`, covering tickets, guests, registration, password reset, staff mail and SLA (src: backend/internal/domain/notification/notification.go#EventType) |
| `Event` | type | One announcement. Its JSON-tagged fields are the webhook body. Its `json:"-"` fields are typed routing data, such as Recipient, TrackingNumber, GuestToken and StaffUserID, which never reach a webhook (src: backend/internal/domain/notification/notification.go#Event) |
| `Event.AllKinds` | method | The kinds of an event, with the Type first when Kinds is empty (src: backend/internal/domain/notification/notification.go#Event.AllKinds) |
| `Change` | type | One field moving from one value to another, as ids or enums only (src: backend/internal/domain/notification/changes.go#Change) |
| `IDChange`, `ValueChange` | func | Constructors for a nullable id change and an always-set value change (src: backend/internal/domain/notification/changes.go#IDChange) |
| `KindOrder` | var | The fixed order of kinds, from the most important. The two SLA kinds are last (src: backend/internal/domain/notification/changes.go#KindOrder) |
| `Changes` | type | The per-transaction collector. It merges raises for one ticket into one event (src: backend/internal/domain/notification/changes.go#Changes) |
| `Changes.Raise` | method | Adds a raise; an event with no kinds is ignored (src: backend/internal/domain/notification/changes.go#Changes.Raise) |
| `Changes.Events` | method | The merged events, in the order tickets were first raised (src: backend/internal/domain/notification/changes.go#Changes.Events) |
| `Carries` | func | Whether a channel (`email`, `webhook`, `verification`) can deliver an event at all (src: backend/internal/domain/notification/channels.go#Carries) |
| `Event.MailsStaff` | method | Whether the event can mean staff mail. An event with `SuppressStaffMail` never does (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) |
| `IsWebhookEvent`, `IsOptInWebhookEvent` | func | Whether a name is a webhook event (or `*`), and whether an event is opt-in (src: backend/internal/domain/notification/channels.go#IsWebhookEvent) |
| `StaffOverrides.Allows` | method | An administrator's on or off for a switch, or else the person's own preference (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) |
| `StaffRecipients` | func | One entry per person who qualifies, after the switch check and the rule that nobody is told about their own action (src: backend/internal/domain/notification/staff.go#StaffRecipients) |
| `WebhookFilter` | type | Category, priority, group, type and item lists, and an Invert flag (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter) |
| `WebhookFilter.Admits` | method | Whether a ticket passes the filter; a nil ticket is admitted with `known` false (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) |
| `EncodeEvent`, `DecodeEvent` | func | The outbox codec. Encoding refuses an event that carries a raw guest token (src: backend/internal/domain/notification/codec.go#EncodeEvent) |
| `Outbox` | interface | Enqueue, Claim with a lease, Delete, Retry, Fail and DeleteFailedBefore (src: backend/internal/domain/notification/outbox.go#Outbox) |
| `Splitter` | interface | Queues child rows and settles the parent row in one transaction (src: backend/internal/domain/notification/outbox.go#Splitter) |
| `HealthReader`, `EmailHealth` | interface, type | The admin's email-failure warning (src: backend/internal/domain/notification/outbox.go#HealthReader) |
| `Dispatcher` | interface | `Dispatch(ctx, Event) error`. The caller fires and forgets (src: backend/internal/domain/notification/notification.go#Dispatcher) |
| `Noop` | type | A `Dispatcher` that does nothing (src: backend/internal/domain/notification/notification.go#Noop) |
| `RetryAfterError` | type | An error that carries a time for the next try (src: backend/internal/domain/notification/notification.go#RetryAfterError) |

## Rules

1. `Changes` merges every raise for one ticket into one event. Kinds are a set in `KindOrder`. A change is keyed by its field: the first "from" is kept and the last "to" is taken. A payload key from a later raise replaces an earlier one. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_MergesRaisesForOneTicketIntoOneEvent) (test: backend/internal/domain/notification/changes_test.go#TestChanges_KindsAreInTheFixedOrder)
2. The collector keeps one event per ticket, and the events stay in the order their tickets were first raised. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_OneEventPerTicket)
3. The event's `Type` is the first kind in `KindOrder`. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_KindsAreInTheFixedOrder)
4. A raise with no kinds is ignored. It is not merged, and it is not written. (src: backend/internal/domain/notification/changes.go#Changes.Raise) (test: backend/internal/domain/notification/changes_test.go#TestChanges_AnEventWithNoKindsIsIgnored)
5. `Carries("email", ev)` is false for `password.reset_requested`, which has its own channel. It is true for an event with a recipient, a guest link, a staff user, or a kind that may mean staff mail. (src: backend/internal/domain/notification/channels.go#Carries)
6. `Carries("verification", ev)` is true only for `registration.verify` and `password.reset_requested`. (src: backend/internal/domain/notification/channels.go#Carries)
7. `Carries("webhook", ev)` is true when any kind is a webhook event. Any channel name other than `email`, `webhook` and `verification` is passed through: `Carries` returns true for it. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/domain/notification/sla_alert_test.go#TestCarries_SLAEvents)
8. The SLA kinds are webhook events, they are not opt-in, and they are last in `KindOrder`. (test: backend/internal/domain/notification/sla_alert_test.go#TestSLAEvents_AreOrdinaryWebhookEventsAndLast)
9. `StaffOverrides.Allows` gives the administrator's on or off precedence. Any other value defers to the person's own preference. The follow switch reads the activity override. (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) (test: backend/internal/domain/notification/staff_test.go#TestStaffOverrides_Allows) (test: backend/internal/domain/notification/staff_test.go#TestStaffOverrides_FollowUsesTheActivitySwitch)
10. `StaffRecipients` mails each person once. It skips the actor before it reads any switch, so a forced switch cannot mail someone about their own action. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (test: backend/internal/domain/notification/staff_switch_test.go#TestStaffRecipients_TheSwitchDecidesAndTheReasonIsReported)
11. A webhook filter with no conditions admits every ticket. A condition on a missing ticket admits the event with `known` false, and the caller delivers and logs. (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) (test: backend/internal/domain/notification/webhook_filter_test.go#TestWebhookFilter_Admits)
12. `Invert` flips the match of a non-empty filter. (src: backend/internal/domain/notification/webhook_filter.go#WebhookFilter.Admits) (test: backend/internal/domain/notification/webhook_filter_test.go#TestWebhookFilter_Admits)
13. Encoding refuses an event with a raw guest token. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (test: backend/internal/domain/notification/codec_test.go#TestEncodeEvent_RefusesARawGuestToken)
14. Recipient, tracking number, guest token and attributes never reach a webhook body. (test: backend/internal/domain/notification/notification_test.go#TestEvent_RecipientAndTrackingNumberStayOutOfTheWebhookPayload) (test: backend/internal/domain/notification/notification_test.go#TestEvent_GuestTokenStaysOutOfTheWebhookPayload)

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
- Nine `backend/internal/server` files import the package: `credentials_audit.go`, `handler_admin_credentials.go`, `handler_admin_settings.go`, `handler_guest.go`, `handler_me.go`, `handler_password_reset.go`, `server.go`, `ticket_scope.go` and `webhook_source.go`.
- `backend/internal/server/notify/*.go` imports the package for the event, the webhook filter and the staff recipients. The notify files are not traced here.
- `backend/cmd/server/outbox_wiring.go` lists the channels (`email`, `webhook`, `verification`) and wires the senders.

## Tests

- `backend/internal/domain/notification/changes_test.go`: merging, ordering, one event per ticket and empty raises (`TestChanges_*`).
- `backend/internal/domain/notification/channels.go` has no test file of its own. `sla_alert_test.go#TestCarries_SLAEvents` covers the SLA rows of `Carries`. No test pins the `email` rule for a password-reset event.
- `backend/internal/domain/notification/staff_test.go` and `staff_switch_test.go`: the switches, the overrides and the recipient reasons.
- `backend/internal/domain/notification/webhook_filter_test.go`: the admit rule, the encoding and the type and item conditions.
- `backend/internal/domain/notification/codec_test.go`: the round trip, the old shape, the raw guest token refusal and a test that the outbox record covers every event field.
- `backend/internal/domain/notification/notification_test.go`: the fields that stay out of the webhook payload.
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

> [!question] `Carries` passes through any channel name it does not know (rule 7). The code comment and the switch do not say whether that is intended. Confirm, or make an unknown channel an error.

> [!question] The comment on `StaffRecipients` says the actor check runs "after the switches". The code skips the actor first. The outcome is the same: the actor is never mailed. Correct the comment, or say which order is meant.

> [!question] No test pins the `email` rule for a `password.reset_requested` event (rule 5). The comment cites the signup mail (#451). A rebuild should add the test.
