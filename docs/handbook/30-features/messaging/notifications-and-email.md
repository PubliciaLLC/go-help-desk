---
title: Notifications and email
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/notification/**
  - backend/internal/server/notify/email.go
  - backend/internal/server/notify/staff.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/split.go
  - backend/internal/server/notify/multi.go
  - backend/internal/server/notify/templates.go
  - backend/internal/database/outboxstore/**
  - backend/internal/domain/user/user.go
  - backend/internal/config/config.go
  - backend/cmd/server/outbox_wiring.go
design_sections:
  - Notifications (v1)
  - "Ticket Events: One Change, One Event"
migrations: ["000006", "000031", "000042", "000052", "000058", "000067"]
openapi_tags: ["Account", "Admin: Settings"]
aliases: [email, notifications, SMTP]
---
# Notifications and email

The help desk sends mail to three groups: guests and requesters about their own ticket, staff about tickets they hold or follow, and people who must act on a link (signup verification and password reset). A change to a ticket writes its notification into the outbox in the same transaction as the change. A worker in every server process sends the rows and retries failures. Email is off unless the operator sets both `SMTP_HOST` and `SMTP_FROM`.

**Spec:** `DESIGN.md`, section "Notifications (v1)", and the section "Ticket Events: One Change, One Event". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The event and outbox design is in [[events-and-outbox]] and [[adr-0024-one-event-transactional-outbox]]; the table layout is in [[data-notifications]]. The template wording and its editor are in [[email-templates]]. The SLA alerts are in [[sla-tracking]].

## Scope

In: which events send mail and to whom; the requester and guest mail; staff mail and its four per-person switches and four administrator overrides; the outbox channels for email, verification and webhook; the retry policy; the SMTP connection rules; the mail content rules (no ticket content); guest links in mail; the email status shown to administrators.

Out: webhooks and chat payloads ([[webhooks]], [[webhook-payloads]]); the template text and editor ([[email-templates]]); the SLA alert decision ([[sla-tracking]]); the signup and password-reset flows ([[self-service-signup]], [[local-auth-and-passwords]]); the guest link lifecycle ([[guest-access]]).

## Concepts

- **Outbox row**: one row in `notification_outbox` per channel that can carry an event (Rule 4). It holds the encoded event, not the mail.
- **Channel**: `email`, `webhook` or `verification`. Requests queue for these three and nothing else (src: backend/cmd/server/outbox_wiring.go#outboxChannels).
- **Requester mail**: mail to the person who filed the ticket (a guest, or an account holder for replies).
- **Staff mail**: mail to a staff member or administrator about a ticket. The reason is assignee, group, or follower. The reason picks the template variant.
- **Switch**: a per-person preference, one of four. Its override is set by the administrator.
- **Guest link**: a per-ticket link with a token in the URL fragment (`/g#token`). A token is issued at send time.

## Data

| Table or column | Role here | Data note |
|---|---|---|
| `notification_outbox` | Queued events, one row per channel. Columns: `channel`, `event` (JSON), `available_at`, `claimed_until`, `attempts`, `last_error`, `failed_at` | [[data-notifications]] |
| `users.email_notify_assigned`, `email_notify_activity`, `email_notify_group`, `email_notify_sla` | The four per-person switches, each `NOT NULL DEFAULT TRUE` | [[data-identity-and-sessions]] |
| `settings` | The four `staff_email_*_override` keys and `sla_alerts_enabled` | [[settings-keys]] |
| `email_template_overrides` | Edited template text (see [[email-templates]]) | [[data-notifications]] |

## Rules

Which events queue for which channel

1. A request that changes a ticket writes its notification in the change's own transaction. A request that only asks for a link writes its row without touching a ticket. (src: backend/internal/domain/notification/changes.go#Changes) (spec: DESIGN.md, section "Ticket Events: One Change, One Event")
2. The email channel takes an event when it has a recipient, a guest link, a staff user, or a kind that may mean staff mail. A password-reset request is never queued for email. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_QueuesOnlyForChannelsThatCarryTheEvent)
3. The email row for a change that may mean staff mail is queued whole. The worker decides who gets mail when it picks the row up. (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_NoEmailRowWithNobodyToMail)
4. A change's kinds decide which channels queue: `ticket.assigned`, `ticket.reopened`, an SLA alert, and a requester's reply can mean staff mail. The webhook channel takes any kind in its list. (src: backend/internal/domain/notification/channels.go#Carries) (src: backend/internal/domain/notification/channels.go#WebhookEvents)
5. A staff-only note never queues mail. On the queue side, `addReply` clears the customer notification and the reporter address for an internal note, so no requester row is written. The staff fan-out test pins the staff side: a staff reply or internal note mails nobody. (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_StaffRepliesAndOtherEventsMailNobody)

Which people are mailed

6. A status change, resolution or reopen is mailed to a guest only. An account holder is not mailed for them. The exception is a move into Closed: it mails nobody, requester or staff (`guestNotifyTarget` gives no recipient when closing, and no guest link is issued). (src: backend/internal/domain/ticket/guesttoken.go#guestRecipient) (src: backend/internal/domain/ticket/guesttoken.go#guestNotifyTarget) (spec: DESIGN.md, section "Notifications (v1)")
7. A public reply is mailed to the reporter: the guest's address, or the reporting account's address. The author is not mailed a copy of their own reply when the author is a staff member or an administrator. An internal note is never mailed. (src: backend/internal/domain/ticket/service.go#Service.ReplyRecipient) (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_HandsOnTheRequestersMailFirstWhenThereIsOne)
   > [!question] The reply rule is verified in code. The spec's statement that a reply is mailed to "the reporter" is consistent with it, but no test pins the copy-to-author exception for a requester who is staff.
8. The mail for a ticket filed for someone else (by a staff member) goes to the person it is filed for. An account holder who files their own ticket gets no creation mail; a guest who files a ticket is mailed `ticket_created`. (src: backend/internal/domain/ticket/service.go#Service.filedForAddress)
9. A staff member is mailed about a ticket by one of the three reasons: assignee, group, or follower. (src: backend/internal/server/notify/staff.go#StaffFanout.candidates) (spec: DESIGN.md, section "Notifications (v1)")
10. The assignee is mailed when a ticket is assigned, and the assigned group's members are mailed too. (src: backend/internal/server/notify/staff.go#StaffFanout.candidates) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AssignmentMailsTheAssigneeAndTheGroup)
11. On a requester's reply, a reopen, or an SLA alert, the assignee is mailed when there is one. Otherwise the group's members are mailed. Followers are mailed in either case, except the assignee, and every member of the assigned group when the group is mailed for the event, whether or not that member's Group switch let a mail through. A member whose Group switch is off therefore gets nothing from either route: following does not bring back mail they turned off. A follower who is a member of a group that is not mailed (a reply while somebody holds the ticket) is mailed as a follower. (src: backend/internal/server/notify/staff.go#StaffFanout.replyRule) (src: backend/internal/server/notify/staff.go#StaffFanout.followerCandidates) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_RequesterReplyOnAGroupTicketMailsTheGroup) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail)
12. A requester's reply on a ticket nobody holds and that has no group mails no group member. Its followers are still mailed, so the reply mails nobody only when the ticket also has no followers. The test cited has no followers. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_RequesterReplyOnAnUnassignedTicketMailsNobody)
13. Nobody is mailed about their own action. The actor is removed from the recipients. The exception is an assignment that routing made inside a create: `StaffFanout.recipients` clears the actor for it, so the creator is mailed if routing picked them. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/server/notify/staff.go#StaffFanout.recipients) (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_NobodyIsMailedAboutTheirOwnAction)
14. A person gets one mail per event. Two roles for one person give one mail, and so do two staff accounts with one address. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_OneEmailPerPersonAcrossAssigneeGroupAndFollower)
15. A requester's mail and a staff member's mail to one address are merged: the staff mail is kept. (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch)
    > [!question] No test pins this merge.
16. Only an active staff member or administrator with an address can receive staff mail. A service account never does, and a requester account never does. (src: backend/internal/domain/user/user.go#User.CanReceiveStaffMail) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_ServiceAccountsAreNeverMailed) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_OnlyPeopleWhoCanReceiveStaffMail)

The four switches and the overrides

17. Each switch is on by default. Its value is the person's own choice, unless the administrator's override for that switch is `on` or `off`. An unrecognised override value reads as `user`. (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) (src: backend/internal/domain/admin/service.go#Service.overrideMode) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AdminOverrideForcesASwitchForEveryone) (test: backend/internal/server/handler_me_email_prefs_test.go#TestMe_AnOverrideOfUserIsNotForced)
18. The four switches are: assigned (a ticket assigned to me), activity (a requester's reply, a reopen, or a followed ticket's event, on a ticket assigned to me or that I follow), group (a ticket assigned to my group, or a reply or reopen on an unheld group ticket), and SLA alerts. The SLA switch alone decides the two SLA events. (src: backend/internal/domain/notification/staff.go#StaffSwitch) (spec: DESIGN.md, section "Notifications (v1)")
19. The override keys are `staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override` and `staff_email_sla_override`. (src: backend/internal/domain/admin/settings.go#KeyStaffEmailAssignedOverride) (src: backend/internal/domain/admin/service.go#Service.StaffEmailOverrides) (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_AdminOverride)
20. Upgrading to a version with staff email stores the three original overrides as `off` when a person already exists. A service account does not count. A fresh install stores none. (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql:20) (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_MigrationSwitchesAnUpgradedInstallOff)
21. Migration `000067` stores the SLA override as `off` on the same condition, and stores `sla_alerts_enabled` as off on an upgrade. An existing value is kept. (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:42) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff)
22. The switch values are changed by `PATCH /me/email-preferences`, for staff and administrators only. Each switch that is set is changed and the others are left alone. (src: backend/internal/server/handler_me.go#Server.handleUpdateEmailPreferences) (test: backend/internal/server/handler_me_email_prefs_test.go#TestMe_PatchChangesOnlyTheSwitchesGiven) (test: backend/internal/server/handler_me_email_prefs_test.go#TestMe_PatchIsForSignedInStaff)

Staff mail at send time

23. The worker splits a staff event into one outbox row per recipient. Each row names the person, not an address. A failed lookup of the followers, the group's members or the accounts fails the whole split: nothing is queued for the change, and it is retried. (src: backend/internal/server/notify/split.go#ChangeSplitter) (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch)
24. At send time, a staff mail is dropped unless the person can still receive it, still holds the ticket or is still in the group, or still follows it and can see it. The address is read when the mail is sent. (src: backend/internal/server/notify/staff.go#StaffMailDispatcher.Dispatch) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_SkipsAPersonWhoIsNoLongerEntitled) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_ReadsTheAddressAtSendTime)
25. Staff mail uses the same no-content templates as requester mail. The variables are the tracking number and a link. SLA alert mail also carries `SLAStatus`, a fixed phrase naming which targets are breached or at risk (see [[email-templates]]). (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (test: backend/internal/server/notify/staff_test.go#TestEventToEmail_StaffMailCarriesOnlyTheTrackingNumberAndALink)

Requester mail content and links

26. A requester mail carries the tracking number and a link, and never the ticket's subject or any reply text. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (spec: DESIGN.md, section "Notifications (v1)")
27. A guest's link is `/g#token`, with the token in the fragment, so no server or proxy receives it. A staff mail links to `/tickets/{id}` behind sign-in and never carries a guest token. An account holder's mail also links to `/tickets/{id}`, because it carries no guest token. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail)
    > [!question] No test pins the fragment form of the guest link.
28. A guest status, resolve or reopen mail carries a freshly rotated link, so the guest's previous link stops working. The token is issued at send time, not when the change is made. A ticket that closed after the event still gets its mail: it carries a link added beside the existing ones, not a rotation, so the guest's earlier links keep working. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (spec: DESIGN.md, section "Notifications (v1)")
29. A guest may request a new link by e-mail. Every request queues one identical event, whether or not an account matches; a request whose tracking number or address holds a NUL or is not valid UTF-8 queues none. The lookup and the rotation happen at send time. (src: backend/internal/domain/ticket/guesttoken.go#Service.RequestGuestLink) (src: backend/internal/server/notify/outbox.go#NewGuestLinkDispatcher) (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher)
30. Mail that carries a link to a ticket for a guest is sent to the guest's address as stored at send time. (src: backend/internal/domain/ticket/guesttoken.go#hasGuestRecipient)

Outbox worker and retries

31. The worker claims up to four rows at a time, holds each for a ten-minute lease, and deletes a row after its send succeeds. It polls every five seconds when nobody wakes it. A send gets one minute (`SendTimeout`), and a channel may run 40 seconds past that (`ChannelOverrun`). `safeBatch` shrinks the batch when the lease could not hold every row running to its timeout. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease) (test: backend/internal/server/notify/outbox_test.go#TestWorker_DeliversAndSettles)
32. A failed send is retried after 30 seconds, doubling each attempt, capped at one hour. A `Retry-After` from the receiver extends the wait when it is longer, up to one hour. (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails)
33. A row is marked failed after eight attempts, or at once on a permanent error such as a template that no longer renders. A failed row is kept for thirty days, then deleted by the hourly cleanup. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/server/notify/outbox.go#Worker.fail) (test: backend/internal/server/notify/permanent_test.go#TestWorker_PermanentErrorFailsAtOnce) (test: backend/internal/server/notify/outbox_test.go#TestWorker_AFailingChannelDoesNotResendTheOther)
   > [!question] No test pins the thirty-day keep: `KeepFailed` is referenced only in `outbox.go`.
34. A send that panics fails its row. It is not retried. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_APanickingSendFailsItsRow)
35. Each channel's row is retried alone. A failing email does not resend the webhook, and the reverse. (test: backend/internal/server/notify/outbox_test.go#TestWorker_AFailingChannelDoesNotResendTheOther)
36. Delivery is at least once. A worker that dies after sending and before deleting sends again after the lease ends. (spec: DESIGN.md, section "Notifications (v1)")
37. An address in a stored or logged send error is replaced by `[address]`. The SMTP status code stays. (src: backend/internal/server/notify/outbox.go#redactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestRedactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsAddressesFromStoredAndLoggedErrors)

Recipient privacy in the outbox

38. A row's event holds the recipient address and the subject, because the mail must be sent from it. The table is therefore sensitive. Staff rows hold the person's id, not the address. (src: backend/internal/domain/notification/notification.go#Event) (spec: DESIGN.md, section "Notifications (v1)")
    > [!question] The spec says a row holds no address for a staff mail, and the codec's `Recipient` field exists for requester mail. The codec was read, not every queued path. No test pins which rows hold an address.

Signup and password reset

39. Signup verification and password reset are queued on the `verification` channel only. Signup answers the same way for a taken address and a new one. (src: backend/internal/server/notify/outbox.go#VerificationDispatcher.Dispatch) (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (test: backend/internal/server/notify/outbox_test.go#TestVerificationDispatcher) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_VerificationEventsGoOnlyToTheirChannel)
40. The server refuses to start when the outbox does not queue `verification`, or when a queued channel has no sender. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring)

SMTP

41. Email is on only when both `SMTP_HOST` and `SMTP_FROM` are set. The server logs one line at start: enabled, disabled with both missing, or disabled with one missing. (src: backend/internal/config/config.go#Config.EmailEnabled) (src: backend/internal/config/config.go#Config.EmailStatus)
42. With email off, the email dispatcher sends nothing and returns success, so the worker deletes the row as delivered. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/outbox.go#Worker.deliver)
    > [!question] A queued email row is therefore deleted without a send when email is off. The spec's "email that cannot be sent is not silent" rule covers failures, not this path. No test pins the off path: none in `server/notify` names email being off or reads `EmailEnabled`.
43. The port chooses the TLS mode. Port 465 is TLS from the first byte. Any other port connects in the clear and upgrades with STARTTLS when the server offers it. (src: backend/internal/server/notify/email.go#usesImplicitTLS) (src: backend/internal/config/config.go#Config.SMTPPort) (test: backend/internal/server/notify/smtp_tls_test.go#TestUsesImplicitTLS) (test: backend/internal/server/notify/smtp_tls_test.go#TestSMTPOptionsFor_PortDecidesImplicitTLS)
44. A password is sent only over TLS, to any address. If the server does not offer STARTTLS, the send fails. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PasswordWithoutSTARTTLSSaysWhy)
45. A user name with no password is treated the same way: without STARTTLS the send fails, because AUTH PLAIN would send the name unencrypted. (src: backend/internal/server/notify/email.go#sendMail)
    > [!question] No test pins this refusal. The error text is in email.go only.
46. With no password and no user name, plain SMTP is allowed only to a private address: loopback, RFC 1918, or IPv6 unique local. The check uses the address the connection reached. Link-local and carrier-grade NAT addresses are not private here. (src: backend/internal/server/notify/email.go#isPrivateIP) (src: backend/internal/server/notify/email.go#peerIP) (test: backend/internal/server/notify/smtp_tls_test.go#TestIsPrivateIP) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PublicServerWithoutSTARTTLSSaysWhy)
47. When `SMTP_USER` is set and the server offers no AUTH, the send fails rather than sending anonymously. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UserSetButNoAUTHFails)
48. The server certificate is verified for the host name against the options' `RootCAs` (the system pool when that is nil), with TLS 1.2 as the minimum version and no option to skip verification. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UntrustedCertificateIsRefused)
49. The whole SMTP exchange has one deadline. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_timeout_test.go#TestSendMailWithTimeout_GivesUpOnASilentServer)
50. The only SMTP test is a send of a template to the signed-in administrator, with `[Test]` in front of the subject. It is described in [[email-templates]]. No separate connection-test endpoint exists in the routes read. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendWithEmailOffIs503)
51. Mail is never sent to a recipient with a display name. The To header is written with the bare address. (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessage) (spec: DESIGN.md, section "Notifications (v1)")

Attachments and inbound mail

52. No mail carries an attachment, and no attachment event queues mail. (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (spec: DESIGN.md, section "Notifications (v1)")
    > [!question] No test pins the absence of an attachment in mail. The argument is the absence of any attachment field in the mail data and in `MailsStaff`.
53. The server reads no mail. No IMAP or POP code was found, and `email` is a reserved value of the ticket source channel. (spec: DESIGN.md, section "Tickets (v1)")
    > [!question] The search for inbound-mail code covered the backend only; the source-channel file was not read in full.

Administrator view

54. `GET /admin/security-warnings` carries an `email` object: whether email is enabled, which variables are missing, whether signup or guest submission is on with email off, whether email rows are failing, and the newest address-redacted error. (src: backend/internal/server/handler_admin_settings.go#Server.emailStatus) (spec: DESIGN.md, section "Notifications (v1)")
55. Turning on signup or guest submission while email is off is refused with `400 email_required`. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "Notifications (v1)")
    > [!question] Confirmed that the check sits in `handleUpdateSettings`; the 400 is set there at the point the switch changes from off to on. No test was read for it.

## Edge cases

1. A staff event whose recipient's account was disabled between queueing and sending is dropped, not sent. (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_ADisabledAccountIsNotMailed)
2. A requester's reply on a ticket with an assignee and a group mails the assignee only. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_RequesterReplyMailsTheAssignee)
3. A follower who is also the assignee gets the assignee's mail only. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail)
4. A group member who follows a held ticket is mailed as a follower on a reply. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AGroupMemberWhoFollowsAHeldTicketIsMailedOnAReply)
5. A group member whose group switch is off gets nothing on an assignment. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AGroupMemberWithTheSwitchOffGetsNothingOnAnAssignment)
6. A reopen of a held ticket mails the assignee and followers, and not the group. (test: backend/internal/server/notify/staff_reopen_test.go#TestStaffFanout_ReopenOfAHeldTicketMailsTheAssigneeAndFollowersNotTheGroup)
7. A stale template (one whose stored text no longer validates) fails its mail permanently. (test: backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate)
8. A permanent error gets no retry. (test: backend/internal/server/notify/permanent_test.go#TestWorker_PermanentErrorFailsAtOnce)

## Flows

How one change reaches an inbox:

```mermaid
flowchart LR
    C[Ticket change in its transaction] --> O[(notification_outbox)]
    O --> W[Outbox worker]
    W --> E{channel}
    E -- email, staff event --> SP[ChangeSplitter and StaffFanout: one row per person]
    SP --> O
    E -- email, requester --> G[Guest link issued at send time]
    G --> M[EmailDispatcher: template, MIME, SMTP]
    E -- verification --> V[Signup or reset mail]
    E -- webhook --> WH[Webhook delivery, see webhooks]
    M --> X[(row deleted, or retry or failed)]
```

Caption: the path of a queued change. Staff events are split into one row per person before they are sent. (src: backend/internal/server/notify/split.go#ChangeSplitter) (src: backend/internal/server/notify/outbox.go#Worker.deliver)

The staff decision for one person and one event:

```mermaid
sequenceDiagram
    participant F as StaffFanout
    participant R as Recipient rule
    participant O as Override (admin)
    participant P as Person's switch
    F->>R: candidate (assignee, group member or follower) and its switch
    R->>R: actor? skip
    R->>O: override for the switch
    alt forced on or off
        O-->>R: that value
    else user
        O->>P: own preference
        P-->>R: on or off
    end
    alt on, and one mail for this person so far
        R-->>F: send a row for this person
    else off or already mailed
        R-->>F: nothing
    end
```

Caption: how a candidate becomes a recipient. The override is checked before the person's own preference. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| PATCH | `/api/v1/me/email-preferences` | updateEmailPreferences | Staff and administrators, signed in with MFA; not a machine credential |
| GET | `/api/v1/admin/security-warnings` | getSecurityWarnings | Administrator |
| GET | `/api/v1/admin/settings` | getSettings | Administrator |

The email templates, their preview and their test send are in [[email-templates]].

### MCP tools

None. Mail is not an MCP surface.

### UI

- `frontend/src/components/EmailNotificationsSection.tsx`: the four switches on the account page.
- `frontend/src/pages/admin/settings/EmailSettingsPage.tsx` and `frontend/src/pages/admin/settings/sections/StaffEmailSection.tsx`: the four overrides and the staff-email settings.
- `frontend/src/pages/admin/settings/sections/SLAAlertsSection.tsx`: the SLA alerts switch.

![Email notifications settings: four staff email switches set to each person's choice and the SLA alerts switch off](../../assets/screenshots/52-system-email-notifications.png)

*Screen: system settings, email notifications, signed in as Alex Rivera (admin), extras seed. Shot 52-system-email-notifications.png, captured at 886631b18f9b.*

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `SMTP_HOST` | empty | Email is on only when this and `SMTP_FROM` are set. ([[env-vars]]) |
| `SMTP_FROM` | empty | The sender address. |
| `SMTP_PORT` | `587` | Port 465 means implicit TLS; any other port means STARTTLS when offered. (src: backend/internal/config/config.go#Config.SMTPPort) |
| `SMTP_USER` | empty | When set, AUTH is required and TLS must be in use. |
| `SMTP_PASSWORD` | empty | When set, TLS is required and the send fails without STARTTLS. |
| `BASE_URL` | required | The base of every link in mail. (src: backend/internal/config/config.go#Config.BaseURL) |
| `staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override`, `staff_email_sla_override` | `user` | Force a switch on or off for every staff member. ([[settings-keys]]) |
| `sla_alerts_enabled` | off after an upgrade with people | Gates SLA alerts for mail and webhooks. ([[sla-tracking]]) |

## Events and audit

Events that queue mail: `ticket.created`, `ticket.replied`, `ticket.status_changed`, `ticket.resolved`, `ticket.reopened`, `ticket.assigned`, `sla.breached` and `sla.at_risk`, and the guest-link event. The table below is the rule for who is mailed. The event names are in [[events-and-outbox]].

| Event | Requester or guest mail | Staff mail |
|---|---|---|
| Ticket created | Guest: `ticket_created`; a follow-up uses `ticket_follow_up_created`. An account holder is mailed only when staff filed for them. | None, unless routing assigns the ticket inside the create: then as Assigned, and the creator is not skipped (Rule 13) |
| Public reply | The reporter: `ticket_replied` (guest or account holder). A requester who replies on their own ticket by signing in gets the copy too. Not mailed: a staff or admin author who is the reporter, and a guest replying by link. | Requester's reply: assignee, or group, plus followers (Rule 11) |
| Internal note | None | None |
| Status changed | Guest only: `ticket_status_changed` | None |
| Resolved | Guest only: `ticket_resolved` | None |
| Closed | None: no guest mail and no guest link | None |
| Reopened | Guest only: `ticket_reopened` | Assignee, or group when nobody holds it, plus followers |
| Assigned | None | Assignee, group, followers (Rules 9-10) |
| SLA breached or at risk | None | Assignee, or group when nobody holds it, plus followers, under the SLA switch ([[sla-tracking]]) |
| Guest link requested | The typed address, once matched at send time: `guest_link` | None |
| Signup verification, password reset | The account address: `email_verification`, `password_reset` | None |

Audit: mail sends are not audited. Template edits are (see [[email-templates]]). The override changes are settings changes and are audited by the settings routes ([[audit]]).

## Security notes

- Mail leaves from the operator's domain, so no ticket subject, reply text or note is put in it. A requester never writes content that a mail carries (Rule 26). The compiled template and the editable template share this rule ([[email-templates]]).
- A guest link travels in the URL fragment, so no server or proxy log records the token (Rule 27).
- A password is never sent unencrypted (Rule 44). Someone who strips STARTTLS from the greeting causes a failed send, not a leaked password.
- Addresses in relay errors are redacted before storage and logging (Rule 37).
- A service account is never mailed (Rule 16).

## Tests that pin it

- `backend/internal/server/notify/staff_test.go#TestStaffFanout_EachSwitchIsHonoured`: each switch decides its own events.
- `backend/internal/server/notify/staff_sla_test.go#TestStaffFanout_SLAAnswersOnlyToTheSLASwitch`: the SLA switch alone decides SLA mail.
- `backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails`: retries and the failed state.
- `backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule`: the TLS rules.
- `backend/internal/server/notify/golden_test.go`: the MIME message of every template is byte-identical when nothing is edited.
- `backend/internal/server/handler_me_email_prefs_test.go#TestMe_PatchChangesOnlyTheSwitchesGiven`: the switch PATCH.

## Rebuild checklist

- [ ] C1 tables listed and linked: `notification_outbox`, `users` switch columns, `settings` keys, `email_template_overrides` ([[data-notifications]], [[data-identity-and-sessions]]).
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins: none.
- [ ] C4 settings and environment variables linked ([[settings-keys]], [[env-vars]]).
- [ ] C5 rules and edge cases numbered and cited (Rules 1-55, Edge cases 1-8).
- [ ] C6 events and audit actions listed (Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]].
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated above.
- [ ] Feature-specific: recipient matrix per event (Events and audit table); outbox retry schedule (Rules 31-33); SMTP connection rules (Rules 41-49).

## Open questions

> [!question] Rules 7, 15, 27, 33, 38, 42, 45, 52, 53 and 55 are flagged in place: the copy-to-author exception, a merge rule without a test, the guest link fragment, the thirty-day keep, the content of the outbox rows, the success path when email is off, the TLS refusal of a user name, the absence of attachment mail, and the inbound-mail search.

> [!question] Rule 7 and the reply row of the matrix: the spec says a reply goes "to the reporter". The code also covers the copy-to-author exception for staff. No test pins the exception.

> [!question] The spec says a staff member's own reply is not copied to them. The code skips the author only when the author is the reporter and not a plain user (`ReplyRecipient`). An administrator who filed a ticket for someone else is not the reporter, so the reporter is mailed and the administrator is not. Whether the spec means that is not settled here.
