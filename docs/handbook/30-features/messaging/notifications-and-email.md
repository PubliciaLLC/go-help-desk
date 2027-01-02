---
title: Notifications and email
type: chapter
area: features
owner_area: backend
status: draft
verified_at: c43e71efb1700cbf600935d12177da5c78c9ba94
reviewed_by: ""
code_sources:
  - backend/internal/domain/notification/**
  - backend/internal/server/notify/email.go
  - backend/internal/server/notify/staff.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/notify/split.go
  - backend/internal/server/notify/cc_mail.go
  - backend/internal/server/notify/templates.go
  - backend/internal/database/outboxstore/**
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/domain/user/user.go
  - backend/internal/domain/ticket/guesttoken.go
  - backend/internal/server/cc_mail.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/domain/passwordreset/service.go
  - backend/internal/config/config.go
  - backend/cmd/server/outbox_wiring.go
  - backend/queries/outbox.sql
design_sections:
  - Notifications (v1)
  - "Ticket Events: One Change, One Event"
  - Ticket CC recipients
migrations: ["000006", "000031", "000042", "000052", "000067", "000079"]
openapi_tags: ["Account", "Admin: Settings"]
aliases: [email, notifications, SMTP]
---
# Notifications and email

The help desk sends mail to four groups: guests and requesters about their own ticket, copy recipients about the same changes, staff about tickets they hold or follow, and people who must act on a link (signup verification and password reset). A change to a ticket writes its notification into the outbox in the same transaction as the change. A worker in every server process splits that row into one row per mail, sends the rows and retries failures. Email is off unless the operator sets both `SMTP_HOST` and `SMTP_FROM`.

**Spec:** `DESIGN.md`, section "Notifications (v1)", the section "Ticket Events: One Change, One Event" and, for copies, the section "Ticket CC recipients". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The event and outbox design is in [[events-and-outbox]] and [[adr-0024-one-event-transactional-outbox]]; the table layout is in [[data-notifications]]. The template wording and its editor are in [[email-templates]]. The SLA alerts are in [[sla-tracking]]. Everything about copy recipients themselves (who may be added, tiers, budgets of an add, conversion) is in [[copy-recipients]]; this note states only how a copy is mailed.

## Scope

In: which events send mail and to whom; the requester and guest mail; the mail a copy recipient receives and where it is decided; staff mail and its four per-person switches and four administrator overrides; the outbox channels for email, verification and webhook; the split of one change row into one row per mail; the retry policy; the SMTP connection rules; the mail content rules (no ticket content); guest links in mail; the email status shown to administrators.

Out: webhooks and chat payloads ([[webhooks]], [[webhook-payloads]]); the template text and editor ([[email-templates]]); the SLA alert decision ([[sla-tracking]]); the signup and password-reset flows ([[self-service-signup]], [[local-auth-and-passwords]]); the guest link lifecycle and the guest budgets ([[guest-access]], [[rate-limits]]); the rules for adding and removing copies ([[copy-recipients]]).

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks; [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Outbox row**: one row in `notification_outbox` per channel that can carry an event (Rule 2). It holds the encoded event, not the mail.
- **Change row**: the `email` row a ticket change writes. It carries `Kinds`, the list of everything the change did. The worker never sends it. It splits it into child rows and settles it (Rules 26 to 29).
- **Child row**: a row made by the split, one mail each: the requester's mail, one mail per staff member, one mail per copy recipient, and the notice to the requester about a copy. A child row carries no `Kinds`, so it is sent as it is (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch).
- **Channel**: `email`, `webhook`, `verification`, `welcome` or `sla` (which sends nothing: it retries a new ticket's SLA record, [[sla-tracking]]). Requests queue for these five and nothing else (src: backend/cmd/server/outbox_wiring.go#outboxChannels).
- **Requester mail**: mail to the person who filed the ticket (a guest, or an account holder for replies).
- **Copy mail**: mail to a copy recipient about a change the requester is mailed about, or the "you were copied" mail. See [[copy-recipients]].
- **Staff mail**: mail to a staff member or administrator about a ticket. The reason is assignee, group, or follower. The reason picks the template variant.
- **Switch**: a per-person preference, one of four. Its override is set by the administrator.
- **Guest link**: a per-ticket link with a token in the URL fragment (`/g#token`). A token is issued at send time, never when the change is made.

## Data

| Table or column | Role here | Data note |
|---|---|---|
| `notification_outbox` | Queued events, one row per channel. Columns: `id`, `channel`, `event` (JSON), `created_at`, `available_at`, `claimed_until`, `attempts`, `last_error`, `failed_at` | [[data-notifications]] |
| `users.email_notify_assigned`, `email_notify_activity`, `email_notify_group`, `email_notify_sla` | The four per-person switches, each `NOT NULL DEFAULT TRUE` | [[data-identity-and-sessions]] |
| `ticket_replies.notify_customer` | Whether a reply asked to mail the requester (migration `000006`). A silent reply is staff's (Rule 7) | [[data-tickets]] |
| `ticket_ccs` | The copy rows a copy mail is read from at send time (migration `000079`) | [[data-tickets]] |
| `settings` | The four `staff_email_*_override` keys and `sla_alerts_enabled` | [[settings-keys]] |
| `email_template_overrides` | Edited template text (see [[email-templates]]) | [[data-notifications]] |

## Rules

Which events queue for which channel

1. A request that changes a ticket writes its notification in the change's own transaction, just before the commit, one row per channel that carries it. A request that only asks for a link (a guest resend, a signup) writes its row after its own write through `OutboxDispatcher`, without touching a ticket. (src: backend/internal/domain/notification/changes.go#Changes) (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (spec: DESIGN.md, section "Ticket Events: One Change, One Event") (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow)
2. The email channel takes an event when it has a recipient, a guest link, a staff user, a copy recipient (`CCMail`, `CCAdded` or `CCNotifyRequester`), or a kind that may mean staff mail. A password-reset request is never queued for email. (src: backend/internal/domain/notification/channels.go#Carries) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_QueuesOnlyForChannelsThatCarryTheEvent) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_NoEmailRowWithNobodyToMail)
3. The email row for a change that may mean staff mail is queued whole. The worker decides who gets mail when it picks the row up. A bulk unassignment (`SuppressStaffMail`) is announced to webhooks and queues no email row. (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (test: backend/internal/database/outboxstore/txrunner_g4_test.go#TestInTx_G4EventsQueueTheRowsTheirChannelsCarry)
4. A change's kinds decide which channels queue: `ticket.assigned`, `ticket.reopened`, an SLA alert, and a requester's reply can mean staff mail. The webhook channel takes any kind in its list, and `ticket.cc_added` is in neither that list nor `KindOrder`, so no hook is told of it. (src: backend/internal/domain/notification/channels.go#Carries) (src: backend/internal/domain/notification/channels.go#WebhookEvents) (src: backend/internal/domain/notification/notification.go#EventTicketCCAdded)
5. A staff-only note never queues mail. On the queue side, `addReply` clears the customer notification and the reporter address for an internal note, and names no copy, so no requester row and no copy row is written. The staff fan-out test pins the staff side: a staff reply or internal note mails nobody. (src: backend/internal/domain/ticket/service.go#Service.addReply) (test: backend/internal/server/handler_reply_recipient_test.go#TestReplyRecipient_AnMCPInternalNoteMailsNobody) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_StaffRepliesAndOtherEventsMailNobody)

Which people are mailed: the requester

6. A status change, resolution or reopen is mailed to a guest only. An account holder is not mailed for them, and nor is any copy on that ticket, because a copy is mailed only when the requester is. The exception is a move into Closed: it mails nobody, requester, copy or staff (`guestNotifyTarget` gives no recipient when closing, and no guest link is issued). (src: backend/internal/domain/ticket/guesttoken.go#guestRecipient) (src: backend/internal/domain/ticket/guesttoken.go#guestNotifyTarget) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/email_injection_test.go#TestEmail_LifecycleNotificationsAreGuestOnly) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosingByStatusTellsNobody) (test: backend/internal/domain/ticket/cc_reply_mail_test.go#TestCopyMail_ExactMailedSet)
7. A public reply is mailed to the reporter: the guest's address, or the reporting account's address. The reply door asks `ReplyRecipient` only when the reply notifies the customer, and a silent reply (`notify_customer` false) is staff's: anybody else's is sent with it true. A staff member or administrator who wrote the reply is not mailed a copy of it when they are the reporter; an ordinary requester who replies on their own ticket is. A guest's own reply on their link names no recipient. An internal note is never mailed. (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/domain/ticket/service.go#Service.ReplyRecipient) (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/domain/ticket/service.go#Service.AddGuestReply) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/handler_reply_recipient_test.go#TestReplyRecipient_AnAdminReplyingOnTheirOwnTicketIsNotMailed) (test: backend/internal/server/handler_reply_recipient_test.go#TestReplyRecipient_ARequesterRepliesOnTheirOwnTicketAndIsStillMailed) (test: backend/internal/domain/ticket/cc_reply_mail_test.go#TestCopyMail_ExactMailedSet)
8. The mail for a ticket filed for someone else (a staff member filing on a requester's behalf) goes to the person it is filed for. An account holder who files their own ticket gets no creation mail; a guest who files a ticket is mailed `ticket_created`. (src: backend/internal/domain/ticket/service.go#Service.filedForAddress) (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/create_notify_requester_test.go#TestCreate_NotifiesAnAccountFiledFor) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AnAccountFiledForIsMailedOnce)

Which people are mailed: staff

9. A staff member is mailed about a ticket by one of the three reasons: assignee, group, or follower. (src: backend/internal/server/notify/staff.go#StaffFanout.candidates) (spec: DESIGN.md, section "Notifications (v1)")
10. The assignee is mailed when a ticket is assigned, and the assigned group's members are mailed too. (src: backend/internal/server/notify/staff.go#StaffFanout.candidates) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AssignmentMailsTheAssigneeAndTheGroup)
11. On a requester's reply, a reopen, or an SLA alert, the assignee is mailed when there is one. Otherwise the group's members are mailed. Followers are mailed in either case, except the assignee, and every member of the assigned group when the group is mailed for the event, whether or not that member's Group switch let a mail through. A member whose Group switch is off therefore gets nothing from either route: following does not bring back mail they turned off. A follower who is a member of a group that is not mailed (a reply while somebody holds the ticket) is mailed as a follower. (src: backend/internal/server/notify/staff.go#StaffFanout.replyRule) (src: backend/internal/server/notify/staff.go#StaffFanout.followerCandidates) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_RequesterReplyOnAGroupTicketMailsTheGroup) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail)
12. A requester's reply on a ticket nobody holds and that has no group mails no group member. Its followers are still mailed, so the reply mails nobody only when the ticket also has no followers. The test cited has no followers. (src: backend/internal/server/notify/staff.go#StaffFanout.replyRule) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_RequesterReplyOnAnUnassignedTicketMailsNobody)
13. Nobody is mailed about their own action. The actor is removed from the recipients, after the switches. The exception is an assignment that routing made inside a create: `StaffFanout.recipients` clears the actor for it, so the creator is mailed if routing picked them. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/server/notify/staff.go#StaffFanout.recipients) (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_NobodyIsMailedAboutTheirOwnAction) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ACreatorRoutedToThemselvesIsMailedOnce) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AnAssignmentTheActorMadeStillMailsNobody)
14. A person gets one mail per event. Two roles for one person give one mail, and so do two staff accounts with one address (the first in candidate order is kept: assignee, then group, then follower). (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_OneEmailPerPersonAcrossAssigneeGroupAndFollower) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_TwoStaffSharingAnAddressGetOneMail_TheStrongerReason)
15. One mail goes to each address per change, compared without case or surrounding space. When the requester's address and a staff member's are the same, the staff mail is kept and the requester's is dropped. A copy whose address is the requester's or a mailed staff member's is not mailed either: staff wins over the requester, and the requester over a copy. (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ASharedAddressGetsTheStaffMailOnly) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ADifferentAddressKeepsBothMails)
16. Only an active staff member or administrator with an address can receive staff mail. A service account never does, and a requester account never does. (src: backend/internal/domain/user/user.go#User.CanReceiveStaffMail) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_ServiceAccountsAreNeverMailed) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_OnlyPeopleWhoCanReceiveStaffMail)

Which people are mailed: copy recipients

17. A change that mails the requester also mails every copy on the ticket except the copy that wrote the change, using the requester's template for the change. A change with no requester mail (a reply sent with notify off, an internal note, a status change on an account holder's ticket) mails no copy. The domain names the copies on the change when it raises it, and the splitter builds one copy row per copy from ids alone. (src: backend/internal/server/notify/split.go#copyMails) (src: backend/internal/domain/ticket/service.go#copiesOf) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_NotifyCustomerOffMailsNoCC) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_InternalNoteMailsNoCC) (test: backend/internal/domain/ticket/cc_reply_mail_test.go#TestCopyMail_ExactMailedSet)
18. A copy added by a change gets its own "you were copied" mail (`ticket.cc_added`, template `ticket_cc_added`). The requester is also sent one notice that a copy was added for them, unless they added the copy from their own signed-in session: `ticket_cc_added_notice` for an account holder, `ticket_cc_added_notice_guest` for a guest. The notice row carries no guest link, so it does not rotate the guest's live link, and the guest's notice points at `/track`. The same decision (`requesterCopyNotice`) sets both flags, the notice and its guest wording, for copies named at creation and for copies added later, so a guest requester is named a guest in either. (src: backend/internal/server/notify/split.go#copyMails) (src: backend/internal/domain/ticket/cc_service.go#requesterCopyNotice) (test: backend/internal/domain/ticket/cc_events_test.go#TestCreate_CopyNoticeNamesAGuestRequesterAsAGuest) (test: backend/internal/server/notify/split_test.go#TestSplit_GuestCreateWithCopiesSendsTheGuestNotice) (src: backend/internal/server/notify/email.go#emailTemplateFor) (src: backend/internal/domain/ticket/cc_service.go#copyAddNotifiesRequester) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh) (test: backend/internal/server/notify/cc_mail_test.go#TestCCNotice_GuestRequesterIsSentTheRequestPage)
19. A copy row holds ids only: no address, no payload and no guest token. Its address is read when it is sent. It names the staff the change mails (`CCStaff`) so the send step can drop a copy that is one of them. (src: backend/internal/domain/notification/notification.go#Event.CCStaff) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsNameTheStaffMailed) (test: backend/internal/server/notify/split_test.go#TestEncodeEvent_CCRowsHoldNoToken)
20. At send time the copy step re-reads the switch, the guest position, the ticket's kind, the copy row and the account, and decides again: a copy removed meanwhile, an inert row, a switch that is off, or a copy that no longer reaches the ticket is settled without mail and not retried, and a read that fails is retried. Reach follows the guest position for every copy, linked or email-only: position Off reaches no ticket, Copy recipients only reaches an account's ticket and not a guest's, and Guest submission reaches both, so in Off no copy mail is sent and mail already queued is dropped at send. It then charges one unit of a budget of 10 mails an hour per copy row, once per queued row: the copy's own budget when a copy made the change, the staff budget otherwise. A mail over its budget is settled unsent and logged as spent. (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (src: backend/internal/server/notify/cc_mail.go#CCMailDispatcher.Dispatch) (src: backend/internal/server/cc_mail.go#ccMailPerHour) (src: backend/internal/domain/ticket/cc_mail.go#DecideCopyMail) (src: backend/internal/domain/admin/service.go#CopyReachOf) (test: backend/internal/server/cc_mail_prep_test.go#TestPrepareCCMail_DecidesWhoIsMailedAndHow) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_PrepSendsOnlyWhatItDecides) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_ABudgetSpentIsLoggedAsSpent)
21. Every copy mail carries the header `Auto-Submitted: auto-generated` and ends with a notice built in code from the site name, the tracking number and `BASE_URL`; a read-only copy's mail also ends with a fixed read-only sentence. No other mail carries the header. The full wording and the link rules are in [[copy-recipients]]. (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#ccNotice) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_AutoSubmittedOnCCOnly) (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_EveryCopyMailEndsWithTheNotice)

The four switches and the overrides

22. Each switch is on by default. Its value is the person's own choice, unless the administrator's override for that switch is `on` or `off`. An unrecognised override value reads as `user`, and so does an absent row. A PATCH of an override outside `user`, `on` and `off` is refused with `400 invalid_staff_email_override`: the message is "a staff email override must be one of: user, on, off" for a string outside the three, an empty string or a null, and "a staff email override must be a string" for a boolean or a number. (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) (src: backend/internal/domain/admin/service.go#Service.overrideMode) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AdminOverrideForcesASwitchForEveryone) (test: backend/internal/server/handler_staff_email_settings_test.go#TestStaffEmailOverride_ADamagedValueDefersToTheUser) (test: backend/internal/server/handler_staff_email_settings_test.go#TestStaffEmailOverride_RefusesAnythingElse) (test: backend/internal/server/handler_sla_settings_test.go#TestStaffEmailSLAOverride_RefusesAnythingElse) (test: backend/internal/server/handler_me_email_prefs_test.go#TestMe_AnOverrideOfUserIsNotForced)
23. The four switches are: assigned (a ticket assigned to me), activity (a requester's reply, a reopen, or a followed ticket's event, on a ticket assigned to me or that I follow), group (a ticket assigned to my group, or a reply or reopen on an unheld group ticket), and SLA alerts. A follower's event answers to the activity switch and its override. The SLA switch alone decides the two SLA events. The override keys are `staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override` and `staff_email_sla_override`. (src: backend/internal/domain/notification/staff.go#StaffSwitch) (src: backend/internal/domain/admin/settings.go#KeyStaffEmailAssignedOverride) (src: backend/internal/domain/admin/service.go#Service.StaffEmailOverrides) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/staff_sla_test.go#TestStaffFanout_SLAAnswersOnlyToTheSLASwitch) (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_AdminOverride)
24. Upgrading to a version with staff email stores the three original overrides as `off` when a person already exists. A service account does not count. A fresh install stores none. Migration `000067` stores the SLA override as `off` on the same condition, and stores `sla_alerts_enabled` as `false` on an upgrade and `true` on a fresh install. An existing value is kept. (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql:20) (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:42) (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_MigrationSwitchesAnUpgradedInstallOff) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff)
25. The switch values are changed by `PATCH /me/email-preferences`, for staff and administrators only, in a session with the second factor. Each switch that is set is changed and the others are left alone. The answer is the account as saved, which carries `email_notifications`: for each switch, `enabled` (after the override) and `forced`. A requester account has no such object. (src: backend/internal/server/handler_me.go#Server.handleUpdateEmailPreferences) (src: backend/internal/server/handler_me.go#Server.meView) (test: backend/internal/server/handler_me_email_prefs_test.go#TestMe_PatchChangesOnlyTheSwitchesGiven) (test: backend/internal/server/handler_me_email_prefs_test.go#TestMe_PatchIsForSignedInStaff)

Splitting one change into mails

26. The email channel runs, in this order: the change splitter, then the staff step (it fills in a staff row's address), then the guest link step, then the copy step, then the sender. A change row (one with `Kinds`) is split when the worker first takes it. A row without `Kinds` is sent as it is. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel) (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ARowWithoutKindsIsSentAsItIs)
27. The split makes the requester's mail (when the change has a recipient or a guest link and a kind with a template), one row per staff recipient, and the copy rows (Rules 17 to 19). A failed lookup of the followers, the group's members or the accounts fails the whole split: nothing is queued for the change, and it is retried. A change with nobody to mail is settled. (src: backend/internal/server/notify/split.go#ChangeSplitter.Dispatch) (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AFailedFollowerOrGroupLookupRetriesTheRowAndMailsEveryoneOnce) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ANotableChangeWithNobodyToMailIsSettled)
28. The requester's template is the first kind of the change in the order created, reopened, resolved, replied, status changed. A requester's row has the copy fields cleared, so it is the mail it was before copies existed. (src: backend/internal/server/notify/staff.go#requesterTemplates) (src: backend/internal/server/notify/staff.go#templateKind) (src: backend/internal/server/notify/staff.go#requesterMail) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh)
29. The children are queued and the change's row is deleted in one transaction, and only if this call is the one that deleted it. A failure part way leaves no child and the change row to be tried again. A child's id is derived from the change row's id and a key (`staff:` and the user id, `cc:`, `cc-added:` and the copy id, `cc-notice`, or `requester`), so a repeat after a crash while the children still wait queues nobody twice. A split that hits a database deadlock runs again. (src: backend/internal/server/notify/split.go#ChangeSplitter.queue) (src: backend/internal/server/notify/split.go#childKey) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Split) (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_ASecondSplitOfTheSameRowQueuesNothingNew) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_SplitIsAllOrNothing) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestStore_ConcurrentSplitsOfOneParentQueueOnce) (test: backend/internal/database/outboxstore/split_retry_test.go#TestStore_SplitRunsAgainAfterADeadlock)

Staff mail at send time

30. At send time, a staff mail is dropped unless the person can still receive it, still holds the ticket or is still in the group, or still follows it and can see it. The address is read when the mail is sent, and a failed read of the account or of the ticket is retried. (src: backend/internal/server/notify/staff.go#StaffMailDispatcher.Dispatch) (src: backend/internal/server/ticket_scope.go#Server.StillEntitled) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_SkipsAPersonWhoIsNoLongerEntitled) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_ReadsTheAddressAtSendTime) (test: backend/internal/server/notify/staff_test.go#TestStaffMailDispatcher_AFailedEntitlementCheckIsRetried)
31. Staff mail uses the same no-content templates as requester mail. The variables are the tracking number and a link. SLA alert mail also carries `SLAStatus`, a fixed phrase naming which targets are breached or at risk (one of eight, and an alert that names no valid target sends nothing; see [[email-templates]]). (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (src: backend/internal/server/notify/email.go#slaStatus) (test: backend/internal/server/notify/staff_test.go#TestEventToEmail_StaffMailCarriesOnlyTheTrackingNumberAndALink) (test: backend/internal/server/notify/staff_sla_test.go#TestSLAStatus_EightStrings)

Requester mail content and links

32. A requester mail carries the tracking number and a link, and never the ticket's subject or any reply text. The address and the tracking number come off the persisted ticket through typed event fields, never out of `Payload`. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/email_injection_test.go#TestEmail_CarriesNothingFromThePayload) (test: backend/internal/server/notify/email_test.go#TestEventToEmail_UsesTheEventFieldsNotThePayload)
33. A guest's link is `/g#token`, with the token in the fragment, so no server or proxy receives it. A staff mail links to `/tickets/{id}` behind sign-in and never carries a guest token. An account holder's mail also links to `/tickets/{id}`, because it carries no guest token. A guest requester's copy-added notice links to `/track`. (src: backend/internal/server/notify/email.go#EmailDispatcher.eventToEmail) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_GuestLinkCarriesTheTokenAndNothingElse) (test: backend/internal/server/notify/email_injection_test.go#TestEmail_WithoutATokenTheLinkIsTheTicketID) (test: backend/internal/server/notify/staff_test.go#TestEventToEmail_StaffMailCarriesOnlyTheTrackingNumberAndALink)
34. A guest status, resolve or reopen mail carries a freshly rotated link, so the guest's previous link stops working. The token is issued at send time, under the ticket's row lock, not when the change is made, and the rotation commits before the mail is attempted, so a failed send leaves the old link dead until a retry succeeds. A send removes only links that existed when its mail was queued, so an older mail's retry does not end a newer one's link. A ticket that closed after the event still gets its mail: it carries a link added beside the existing ones, not a rotation, so the guest's earlier links keep working, and the new one only reads. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAnOpenTicketStillRotates) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestLink_IssueOnAClosedTicketAddsAReadLinkAndKeepsTheOthers) (test: backend/internal/server/notify/outbox_test.go#TestGuestLinkDispatcher)
35. A guest may request a new link by e-mail. The handler queues one identical event when both the tracking number and the address are non-empty, whether or not an account matches, and answers `202` either way. A request whose tracking number or address holds a NUL or is not valid UTF-8 queues none. The lookup, the budget of one mail per ticket in five minutes (charged once per queued row) and the rotation happen at send time. Nothing is sent when nothing matches, and that is settled and logged without the address. (src: backend/internal/domain/ticket/guesttoken.go#Service.RequestGuestLink) (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/server/notify/outbox.go#GuestLinkDispatcher.Dispatch) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendIsNotAnExistenceOracle) (test: backend/internal/server/handler_guest_test.go#TestGuest_ResendBudgetIsActuallyConsulted) (test: backend/internal/domain/ticket/guesttoken_test.go#TestRequestGuestLink_ANULInEitherHalfQueuesNothing) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ReRequestNeedsBothHalvesAndStillFindsAClosedTicket)
36. Mail that carries a link to a ticket for a guest is sent to the guest's address as stored at send time, and nothing is sent for a ticket with no guest address. (src: backend/internal/domain/ticket/guesttoken.go#hasGuestRecipient) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsNeverMintedWithoutARecipient) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_NotMintedForAnAccountHoldersTicket)

Outbox worker and retries

37. The worker claims rows with `FOR UPDATE SKIP LOCKED`, so replicas never share a row, counts the claim as an attempt, and deletes a row after its send succeeds. A row whose lease runs out is due again. (src: backend/queries/outbox.sql:8) (src: backend/internal/server/notify/outbox.go#Worker.RunOnce) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_ConcurrentWorkersNeverShareARow) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires) (test: backend/internal/server/notify/outbox_test.go#TestWorker_DeliversAndSettles)
38. A batch must fit its lease: `safeBatch` shrinks the batch to `lease / send timeout - 1`, at least one, when it would not, and the worker logs the reduction. Every channel runs under the send timeout, the email channel's 20-second SMTP budget included, so the defaults (four rows, a minute each, a ten-minute lease) fit with room; `safeBatch` and `TestWorker_ABatchFitsInsideItsLease` in `outbox_test.go` hold it. (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease)
39. The defaults are: poll every five seconds when nobody wakes the worker, a batch of four rows, a ten-minute lease, a send timeout of one minute, 31 attempts for `email` and `welcome` (about 24 hours), ten for `sla` and eight for the other channels, failed rows kept 30 days. The worker keeps claiming while a claim returns a full batch. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.Run) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease) (test: backend/internal/server/notify/outbox_test.go#TestNewWorker_KeepsFailedRowsThirtyDays) The first test pins the eight webhook attempts. The second pins that the default channel overrun is at least 40 seconds and that the default batch fits inside the default lease. The 30-day keep is pinned by `backend/internal/server/notify/outbox_test.go#TestNewWorker_KeepsFailedRowsThirtyDays`. No test pins the poll, the lease, the send timeout or the batch size themselves.
40. A failed send is retried after 30 seconds, doubling each attempt, capped at one hour (30 s, 1 min, 2 min, 4 min, 8 min, 16 min, 32 min, then hourly; 30 retries for `email` and `welcome`, nine for `sla`, seven for `webhook` and `verification`). A `Retry-After` from the receiver extends the wait when it is longer, up to one hour. (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails) (test: backend/internal/server/notify/webhook_queue_test.go#TestWorker_HonoursRetryAfterWithinTheCap)
41. A row is marked failed when its attempts reach its channel's limit (rule 39), or at once on a permanent error such as a template that no longer renders, a mailbox the relay says does not exist (5.1.1 or 5.1.10 at `RCPT`; other 5xx answers are retried), or a body that cannot be decoded. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/server/notify/outbox.go#Worker.fail) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_GivesUpAfterEightAndKeepsNoURL) (test: backend/internal/server/notify/permanent_test.go#TestWorker_PermanentErrorFailsAtOnce)
42. Once an hour the worker deletes the failed rows whose `failed_at` is older than the keep time, 30 days. The first sweep runs an hour after the worker starts. The store's delete-before query keeps a row that failed after the cutoff. (src: backend/internal/server/notify/outbox.go#Worker.Run) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete) The 30 days are pinned by (test: backend/internal/server/notify/outbox_test.go#TestNewWorker_KeepsFailedRowsThirtyDays); no test pins the hourly sweep.
43. A send that panics fails its row. It is not retried. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/outbox_test.go#TestWorker_APanickingSendFailsItsRow)
44. Each channel's row is retried alone. A failing email does not resend the webhook, and the reverse. (test: backend/internal/server/notify/outbox_test.go#TestWorker_AFailingChannelDoesNotResendTheOther)
45. Delivery is at least once. A worker that dies after sending and before deleting sends again after the lease ends. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires)
46. Every address in a stored or logged send error is replaced by `[address]`. The SMTP status code stays. (src: backend/internal/server/notify/outbox.go#redactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestRedactAddresses) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RedactsAddressesFromStoredAndLoggedErrors)

Recipient privacy in the outbox

47. The table is sensitive. A change row holds what the change raised: the requester's address (`Recipient`), the ticket state, and a `Payload` that for a creation holds the subject and a guest's address, and for a public reply holds the reply text, the subject and the reporter's address. The requester's child row keeps that payload until it is sent, and a failed row keeps it for 30 days. A staff row holds the person's id and the tracking number, a copy row holds ids only, and the notice row holds the requester's address and no payload. The raw guest token is never stored: `EncodeEvent` refuses an event that carries one. (src: backend/internal/domain/notification/codec.go#EncodeEvent) (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/server/notify/split.go#copyMails) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/outbox_test.go#TestOutboxRecord_RoundTripsWhatChannelsRead) (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_RefusesARawGuestToken) No test pins that a public reply's text is held in the row's payload until it is sent.

Signup and password reset

48. Signup verification and password reset are queued on the `verification` channel only, and the account-created mail of a CSV import on the `welcome` channel only. (src: backend/internal/server/notify/outbox.go#VerificationDispatcher.Dispatch) (src: backend/cmd/server/outbox_wiring.go#outboxChannels) (test: backend/internal/server/notify/outbox_test.go#TestVerificationDispatcher) (test: backend/internal/server/notify/outbox_test.go#TestOutboxDispatcher_VerificationEventsGoOnlyToTheirChannel)
49. The server refuses to start when the outbox does not queue `verification`, or when a queued channel has no sender. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)

SMTP

50. Email is on when a complete mail server is in force and the Send email switch is on. The environment's server is in force when `SMTP_HOST` or `SMTP_FROM` is set, and then a saved server is not used. Otherwise the server saved on System → Email → Sending is in force, if it is complete. The server logs one line at start: `email enabled`, `email enabled (saved settings)`, `email switched off: nothing is sent`, `email disabled: SMTP_HOST and SMTP_FROM are not set`, or, when exactly one of the two is set, a warning: `email disabled: SMTP_HOST is set but SMTP_FROM is not` or `email disabled: SMTP_FROM is set but SMTP_HOST is not`. Startup logs a misconfigured result with `slog.Warn` and the other two lines with `slog.Info`. (src: backend/internal/config/config.go#Config.EmailEnabled) (src: backend/internal/config/config.go#Config.EmailStatus) (src: backend/cmd/server/main.go#run) (test: backend/internal/config/email_status_test.go#TestEmailStatus)
51. With email off, the email channel returns success before any of its steps run, so the worker deletes the row as delivered and no guest or copy link is made or replaced. The email sender also sends nothing when email is off. (Added after verified_at: `TestEmailChannel_PreparesOnlyWhatCanBeSent`.) (src: backend/internal/server/notify/email.go#EmailDispatcher.Dispatch) (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (test: backend/internal/server/notify/permanent_test.go#TestDispatch_EmailOffSendsNothing) (test: backend/internal/server/notify/permanent_test.go#TestWorker_EmailOffSettlesTheRow) (Added after verified_at: `TestEmailChannel_PreparesOnlyWhatCanBeSent` (`backend/internal/server/notify/cc_mail_test.go`).)
52. The port chooses the TLS mode. Port 465 is TLS from the first byte. Any other port connects in the clear and upgrades with STARTTLS when the server offers it. (src: backend/internal/server/notify/email.go#usesImplicitTLS) (src: backend/internal/config/config.go#Config.SMTPPort) (test: backend/internal/server/notify/smtp_tls_test.go#TestUsesImplicitTLS) (test: backend/internal/server/notify/smtp_tls_test.go#TestSMTPOptionsFor_PortDecidesImplicitTLS)
53. A password is sent only over TLS, to any address. If the server does not offer STARTTLS, the send fails with `SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send`. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PasswordWithoutSTARTTLSSaysWhy)
54. A user name with no password is treated the same way: without STARTTLS the send fails with `SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send`, because AUTH PLAIN would send the name unencrypted. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule)
55. With no password and no user name, plain SMTP is allowed only to a private address: loopback, RFC 1918, or IPv6 unique local. The check uses the address the connection reached. Link-local and carrier-grade NAT addresses are not private here. A public address without STARTTLS fails with `SMTP server does not offer STARTTLS, and the connection is not encrypted, to an address that is not private: refusing to send`. (src: backend/internal/server/notify/email.go#isPrivateIP) (src: backend/internal/server/notify/email.go#peerIP) (test: backend/internal/server/notify/smtp_tls_test.go#TestIsPrivateIP) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PublicServerWithoutSTARTTLSSaysWhy)
56. When `SMTP_USER` is set and the server offers no AUTH (checked after STARTTLS), the send fails with `SMTP server does not offer AUTH but a user name is set` rather than sending anonymously. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UserSetButNoAUTHFails)
57. The server certificate is verified for the host name against the options' `RootCAs` (the system pool when that is nil), with TLS 1.2 as the minimum version and no option to skip verification. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UntrustedCertificateIsRefused)
58. One delivery gets 20 seconds (`smtpTimeout`) for the dial and the whole SMTP exchange together: one context carries that budget, and the connection is closed when the context ends. Cancellation comes only from the context the caller passes. The outbox worker's sends are detached (`context.WithoutCancel`), so a shutdown does not stop a queued send; the mail sent from a request is the two admin test sends, and only those stop when the request goes away. A send that runs out of budget or is cancelled during the exchange fails with "the SMTP delivery did not finish: it timed out or was stopped". (src: backend/internal/server/notify/email.go#smtpTimeout) (src: backend/internal/server/notify/email.go#sendMail) The tests that pin it are `TestSendMail_StalledRelayIsBoundedByOneBudget`, `TestSendMail_CancelStopsAStalledSend` and `TestSMTPTestSend_StalledRelayAnswersWithinItsBudget` in `backend/internal/server/notify/smtp_budget_test.go`, which is new on this branch and cannot be cited until it is on the base branch.
59. The only SMTP test is a send of a template to the signed-in administrator, with `[Test]` in front of the subject. It is described in [[email-templates]]. No separate connection-test endpoint exists in the routes read. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendWithEmailOffIs503)
60. Mail is never sent to a recipient with a display name. The To header is written with the bare address, and a CR or LF in a header value is replaced by a space. (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessageWith) (src: backend/internal/server/notify/email.go#sanitizeHeader) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/notify/email_injection_test.go#TestEmail_RecipientDisplayNameDoesNotReachTheWire)

Attachments and inbound mail

61. No mail carries an attachment, and no attachment event queues mail. A message is one `text/plain` part, or `multipart/alternative` with a text part and an HTML part, and nothing else. (src: backend/internal/domain/notification/channels.go#Event.MailsStaff) (src: backend/internal/server/notify/email.go#EmailDispatcher.sendMessageWith) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/database/outboxstore/txrunner_g4_test.go#TestInTx_G4EventsQueueTheRowsTheirChannelsCarry)
62. The server reads no mail. No IMAP or POP code exists in the backend, and `email` is a reserved value of the ticket source channel that is not valid. (src: backend/internal/domain/ticket/ticket.go#SourceChannel) (spec: DESIGN.md, section "Tickets (v1)") (test: backend/internal/domain/ticket/source_channel_test.go#TestSourceChannel_Valid)

Administrator view

63. `GET /admin/security-warnings` carries an `email` object: `enabled`, `source` (`environment`, `settings` or `none`), `switched_off`, `stored_overridden`, `missing` (the unset variables among `SMTP_HOST` and `SMTP_FROM`; both when the source is `none`), `signup_without_email` and `guest_submission_without_email` (the feature is on while email is off), `failing`, `failing_count` and `last_error` (email and verification rows that are retrying after an error or failed in the last day, and the newest address-redacted error), `failed_count` (email rows that were given up on and can be sent again, however long ago; 0 when the read fails), and `broken_templates`. It does not report the copy switches. (src: backend/internal/server/handler_admin_settings.go#Server.emailStatus) (src: backend/queries/outbox.sql:65) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/handler_email_honesty_test.go#TestSecurityWarnings_EmailUnconfigured) (test: backend/internal/server/handler_email_honesty_test.go#TestSecurityWarnings_EmailFailingShowsTheLastError) (test: backend/internal/server/handler_email_honesty_test.go#TestSecurityWarnings_EmailIgnoresOtherChannels)
64. Turning on self sign-up, guest submission, `guest_cc_enabled`, `ticket_cc_enabled` or `ticket_cc_attachments_enabled` while email is off is refused with `400 email_required`. Filing on someone's behalf does not depend on guest submission while email is off (#858; see the ticket submission note, rule 24). Only a change from off to on, judged against the stored value, is refused, and a refused request writes nothing. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "Notifications (v1)") (test: backend/internal/server/handler_email_honesty_test.go#TestUpdateSettings_EmailOff_RefusesTurningSignupOrGuestOn) (test: backend/internal/server/handler_email_honesty_test.go#TestUpdateSettings_EmailOff_AlreadyOnIsNotRefused) (test: backend/internal/server/handler_cc_settings_test.go#TestTicketCCEnabled_RefusedWithoutEmail) (test: backend/internal/server/handler_cc_settings_test.go#TestGuestCCEnabled_RefusedWithoutEmail)

Retries that must not mail twice

65. A request that carries an `Idempotency-Key` for a ticket create or a reply and finds the key already used queues no notification a second time. The service writes the key as the first statement of the change's own transaction, a taken key refuses the change before anything is raised, and the door then replays the earlier answer, so a retry mails nobody again and writes no second audit entry. Keys are kept 24 hours. The key's own rules (scope, hash, replay answers) are not part of this chapter. (src: backend/internal/domain/ticket/idempotency.go#ErrIdempotencyKeyTaken) (src: backend/internal/domain/ticket/idempotency.go#IdempotencyKeyTTL) (src: backend/internal/domain/ticket/service.go#Service.AddReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayMailsNobody)
66. A password-reset mail whose SAML switch cannot be read at send time is retried, not sent: the reset service reads the switch with a reader that reports a failure, before it charges a budget or stores a token. A failed read never counts as "off". (src: backend/internal/domain/passwordreset/service.go#Service.Send) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_AnUnreadableSAMLSwitchIsRetriedNotSent)
67. A webhook hook's chat message layout (which of six optional lines each event adds to a Slack, Teams or Discord message) is defined in this package (`MessageLayout`, kept on the webhook row) and is read by the chat formatters of the webhook channel; the email channel does not read it. The fields and the per-event ceiling are in [[webhooks]]. (src: backend/internal/domain/notification/message_layout.go#MessageLayout) (src: backend/internal/domain/notification/message_layout.go#OfferedFields) (src: backend/internal/server/notify/format.go#summary.Layout)

## Edge cases

1. A staff event whose recipient's account was disabled between queueing and sending is dropped, not sent. (test: backend/internal/server/handler_staff_email_test.go#TestStaffEmail_ADisabledAccountIsNotMailed)
2. A requester's reply on a ticket with an assignee and a group mails the assignee only. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_RequesterReplyMailsTheAssignee)
3. A follower who is also the assignee gets the assignee's mail only. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail)
4. A group member who follows a held ticket is mailed as a follower on a reply. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AGroupMemberWhoFollowsAHeldTicketIsMailedOnAReply)
5. A group member whose group switch is off gets nothing on an assignment. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AGroupMemberWithTheSwitchOffGetsNothingOnAnAssignment)
6. A reopen of a held ticket mails the assignee and followers, and not the group. (test: backend/internal/server/notify/staff_reopen_test.go#TestStaffFanout_ReopenOfAHeldTicketMailsTheAssigneeAndFollowersNotTheGroup)
7. A stale template (one whose stored text no longer validates) fails its mail permanently. (test: backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate)
8. A permanent error gets no retry. (test: backend/internal/server/notify/permanent_test.go#TestWorker_PermanentErrorFailsAtOnce)
9. A staff lookup that fails once during a split costs the guest nothing: the change row is retried and the guest is mailed once. (test: backend/internal/server/notify/split_test.go#TestChangeSplitter_AStaffLookupFailingOnceMailsTheGuestOnce)
10. A copy removed while its mail waits in the queue is not mailed. (test: backend/internal/server/notify/cc_mail_test.go#TestCCMail_PrepSendsOnlyWhatItDecides)
11. A reply that a copy wrote mails the requester and every other copy, never the writer. (test: backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh)
12. A settings read that fails while the worker reads the four overrides reads each as `user`, so the person's own switch decides. (src: backend/internal/domain/admin/service.go#Service.overrideMode)
    > [!question] No test pins this.

## Flows

How one change reaches an inbox:

```mermaid
flowchart LR
    C[Ticket change in its transaction] --> O[(notification_outbox)]
    O --> W[Outbox worker]
    W --> E{channel}
    E -- email, change row --> SP[ChangeSplitter: requester, staff and copy rows, change row deleted]
    SP --> O
    E -- email, child row --> ST[Staff step: address read]
    ST --> G[Guest link step: link issued at send time]
    G --> CC[Copy step: row re-read, budget charged]
    CC --> M[EmailDispatcher: template, MIME, SMTP]
    E -- verification --> V[Signup or reset mail]
    E -- webhook --> WH[Webhook delivery, see webhooks]
    M --> X[(row deleted, or retry or failed)]
```

Caption: the path of a queued change. A change row is split into one row per mail before anything is sent; each child row then passes the staff, guest link and copy steps in order. (src: backend/internal/server/notify/split.go#ChangeSplitter) (src: backend/internal/server/notify/cc_mail.go#NewEmailChannel) (src: backend/internal/server/notify/outbox.go#Worker.deliver)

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

Caption: how a candidate becomes a recipient. The actor is skipped before the switch is read, and the override is checked before the person's own preference. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| PATCH | `/api/v1/me/email-preferences` | updateEmailPreferences | Staff and administrators, signed in with MFA; not a machine credential |
| GET | `/api/v1/me` | getMe | Any signed-in caller; staff and administrators get `email_notifications` |
| GET | `/api/v1/admin/security-warnings` | getSecurityWarnings | Administrator; also an API key holding `settings:read` (src: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) |
| GET | `/api/v1/admin/settings` | getSettings | Administrator; also an API key holding `settings:read` |
| PATCH | `/api/v1/admin/settings` | updateSettings | Administrator in a session; changes the overrides, `sla_alerts_enabled` and the switches of Rule 64 |

The email templates, their preview and their test send are in [[email-templates]].

### MCP tools

None. Mail is not an MCP surface.

### UI

- `frontend/src/components/EmailNotificationsSection.tsx`: the four switches on the account page.
- `frontend/src/pages/admin/settings/EmailSettingsPage.tsx` and `frontend/src/pages/admin/settings/sections/StaffEmailSection.tsx`: the four overrides and the staff-email settings.
- `frontend/src/pages/admin/settings/sections/SLAAlertsSection.tsx`: the SLA alerts switch.

![Email notifications settings with the Notifications, Templates and Sending tabs: four staff email switches set to each person's choice and the SLA alerts switch off](../../assets/screenshots/52-system-email-notifications.png)

*Screen: system settings, email notifications, signed in as Alex Rivera (admin), extras seed. Shot 52-system-email-notifications.png, captured at 7ca7e671078d.*

![Email sending settings with the server set in the environment: the Send email switch on with the line Email is sent through 127.0.0.1, the read-only Mail server details, and a test message the server accepted](../../assets/screenshots/68-system-email-sending-environment.png)

*Screen: system settings, email, Sending, with the mail server set in the environment and a test sent, signed in as Alex Rivera (admin), extras seed. Shot 68-system-email-sending-environment.png, captured at 7ca7e671078d.*

![The Send email switch off, with a line saying that sign-up, guest links, password reset and copy recipients do not work until it is on again](../../assets/screenshots/69-system-email-sending-off.png)

*Screen: system settings, email, Sending, with the Send email switch off, signed in as Alex Rivera (admin), extras seed. Shot 69-system-email-sending-off.png, captured at 7ca7e671078d.*

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `SMTP_HOST` | empty | The environment's server. Email is on only when this and `SMTP_FROM` are set. ([[env-vars]]) |
| `SMTP_FROM` | empty | The sender address. |
| `SMTP_PORT` | `587` | Port 465 means implicit TLS; any other port means STARTTLS when offered. (src: backend/internal/config/config.go#Config.SMTPPort) |
| `SMTP_USER` | empty | When set, AUTH is required and TLS must be in use. |
| `SMTP_PASSWORD` | empty | The environment's password. When set, TLS is required and the send fails without STARTTLS. A password saved on the screen is used only when the environment sets no server. |
| `BASE_URL` | required | The base of every link in mail. (src: backend/internal/config/config.go#Config.BaseURL) |
| `staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override`, `staff_email_sla_override` | `user`; `off` after an upgrade with people | Force a switch on or off for every staff member. ([[settings-keys]]) |
| `sla_alerts_enabled` | `true` on a fresh install, `false` after an upgrade with people | Gates the SLA events for mail and webhooks. ([[sla-tracking]]) |
| `guest_cc_enabled`, `ticket_cc_enabled` | see [[settings-keys]] | Copy mail is dropped at send while `ticket_cc_enabled` is off (Rule 20); turning either on needs email (Rule 64). |

## Events and audit

Events that queue mail: `ticket.created`, `ticket.replied`, `ticket.status_changed`, `ticket.resolved`, `ticket.reopened`, `ticket.assigned`, `sla.breached` and `sla.at_risk`, the internal `ticket.cc_added`, and the guest-link event. The table below is the rule for who is mailed. The event names are in [[events-and-outbox]].

| Event | Requester or guest mail | Copy mail | Staff mail |
|---|---|---|---|
| Ticket created | Guest: `ticket_created`; a follow-up uses `ticket_follow_up_created`. An account holder is mailed only when staff filed for them. | A copy named at creation gets `ticket_cc_added` and the requester a notice unless the requester filed it (Rule 18). | None, unless routing assigns the ticket inside the create: then as Assigned, and the creator is not skipped (Rule 13) |
| Public reply | The reporter: `ticket_replied` (guest or account holder). A requester who replies on their own ticket by signing in gets the copy too. Not mailed: a staff or admin author who is the reporter, and a guest replying by link. | Every copy but the writer, with `ticket_replied`, when the requester is mailed. A requester's own reply mails no copy. | Requester's reply: assignee, or group, plus followers (Rule 11) |
| Internal note | None | None | None |
| Status changed | Guest only: `ticket_status_changed` | Copies of a guest's ticket | None |
| Resolved | Guest only: `ticket_resolved` | Copies of a guest's ticket | None |
| Closed | None: no guest mail and no guest link | None | None |
| Reopened | Guest only: `ticket_reopened` | Copies of a guest's ticket | Assignee, or group when nobody holds it, plus followers |
| Assigned | None | None | Assignee, group, followers (Rules 9-10) |
| SLA breached or at risk | None | None | Assignee, or group when nobody holds it, plus followers, under the SLA switch ([[sla-tracking]]) |
| Copy added | The requester's notice, unless they added it (Rule 18) | `ticket_cc_added` to the added copy | None |
| Guest link requested | The typed address, once matched at send time: `guest_link` | A copy's own link, when the address is an email-only copy's | None |
| Signup verification, password reset | The account address: `email_verification`, `password_reset` | None | None |

The mail registry holds 30 content templates: eleven for requesters and copies, nine for staff, six for SLA alerts and four for accounts, besides the shared header and footer (src: backend/internal/server/notify/templates.go#contentDefs). A copy's mail about a change reuses the change's own template (Rule 17).

Audit:

- Mail sends are not audited. Template edits are (see [[email-templates]]). The audit entries of copies are in [[copy-recipients]].
- The override changes are settings changes and write no audit entry: the settings save audits only step-up settings and the audit-mask key ([[audit]]). (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
  > [!question] No test pins this.

## Security notes

- Mail leaves from the operator's domain, so no ticket subject, reply text or note is put in it. A requester never writes content that a mail carries (Rule 32). The compiled template and the editable template share this rule ([[email-templates]]). A copy's notice names the requester by role and never by display name, because a display name is text somebody chose.
- A guest link travels in the URL fragment, so no server or proxy log records the token (Rule 33).
- A password is never sent unencrypted (Rule 53). Someone who strips STARTTLS from the greeting causes a failed send, not a leaked password.
- Addresses in relay errors are redacted before storage and logging (Rule 46). The outbox itself is sensitive: it holds addresses and, until sent, the text of a public reply (Rule 47).
- A service account is never mailed (Rule 16).
- A copy's mail is automated and says so, and each copy row has an hourly mail budget, so a looped copy link cannot make the help desk mail a copy without bound (Rules 20 and 21).

## Tests that pin it

- `backend/internal/server/notify/staff_test.go#TestStaffFanout_EachSwitchIsHonoured`: each switch decides its own events.
- `backend/internal/server/notify/staff_sla_test.go#TestStaffFanout_SLAAnswersOnlyToTheSLASwitch`: the SLA switch alone decides SLA mail.
- `backend/internal/server/notify/split_test.go#TestSplit_CCRowsFresh`: a change splits into the requester's row and the copy rows, built from ids.
- `backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails`: retries and the failed state.
- `backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule`: the TLS rules.
- `backend/internal/server/notify/golden_test.go`: the MIME message of every template is byte-identical when nothing is edited.
- `backend/internal/server/handler_me_email_prefs_test.go#TestMe_PatchChangesOnlyTheSwitchesGiven`: the switch PATCH.
- `backend/internal/server/handler_email_honesty_test.go#TestUpdateSettings_EmailOff_RefusesTurningSignupOrGuestOn`: the `email_required` refusal.

## Rebuild checklist

- [ ] C1 tables listed and linked: `notification_outbox`, `users` switch columns, `settings` keys, `email_template_overrides`, `ticket_ccs` ([[data-notifications]], [[data-identity-and-sessions]], [[data-tickets]]).
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins: none.
- [ ] C4 settings and environment variables linked ([[settings-keys]], [[env-vars]]).
- [ ] C5 rules and edge cases numbered and cited (Rules 1-67, Edge cases 1-12).
- [ ] C6 events and audit actions listed (Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]].
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated above.
- [ ] Feature-specific: recipient matrix per event (Events and audit table); the split of a change into requester, staff and copy rows with derived ids (Rules 26-29); outbox retry schedule (Rules 37-46); SMTP connection rules (Rules 50-58).

## Open questions

No DESIGN-versus-code disagreement was found in the rules of this note. The disagreements about copy mail (which template a copy gets for a reply that reopens a ticket) are recorded as callouts in [[copy-recipients]], and the guest link disagreements (a failed reopen mail, the resend budget of a row never charged) in [[guest-access]]. This note records the code in Rules 18, 34 and 35 and decides nothing.
