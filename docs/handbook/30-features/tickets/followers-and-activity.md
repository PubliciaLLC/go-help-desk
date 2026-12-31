---
title: Followers and activity
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/followers.go
  - backend/internal/domain/ticket/followers_test.go
  - backend/internal/database/ticketstore/followers.go
  - backend/internal/server/handler_followers.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/ticket_scope.go
  - backend/internal/server/audit_names.go
  - backend/internal/server/notify/staff.go
  - backend/internal/domain/notification/staff.go
  - backend/queries/ticket_followers.sql
  - backend/queries/audit_feed.sql
  - frontend/src/components/ticket/FollowersPanel.tsx
  - frontend/src/components/ticket/AuditFeed.tsx
design_sections:
  - "Ticket Followers"
  - "Ticket Activity Feed"
  - "Admin-Wide Audit View"
  - "Notifications (v1)"
migrations: ["000046"]
openapi_tags: [Tickets]
aliases: [followers, follow, activity feed, ticket history]
---
# Followers and activity

A follower is a staff member or an administrator who asks to hear about a ticket without holding it. The ticket's activity feed shows, to staff and administrators, who changed the ticket and when. This chapter covers who may follow, who may add or remove a follower, which mail a follower gets, what the feed shows to whom, and the follow entries the feed is built from. Requesters see neither the followers nor the feed.

**Spec:** `DESIGN.md`, sections "Ticket Followers", "Ticket Activity Feed", "Admin-Wide Audit View" and "Notifications (v1)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the follower rows and their rules; the four follower routes; the follow and unfollow audit entries; the activity feed route and its visibility rules; the follower part of staff email; the reassignment rule that drops the old assignee's follow.
Out: the audit log's own schema, retention and admin-wide view, which are in [[audit]]. The staff email switches and their overrides, which are in [[notifications-and-email]]. Ticket access and scope, which are in [[requester-view-and-visibility]] and [[groups-and-scope]]. The assignment rules themselves, which are in [[ticket-lifecycle]].

## Concepts

- **Follower**: a row in `ticket_followers` for a staff member or administrator who follows a ticket. See [[glossary#Follower]].
- **Actor**: whoever makes the call. For a follow or unfollow of your own, the actor is the subject. For adding or removing somebody else, the actor is the person who did it.
- **Follow entry**: an audit entry with action `followed` or `unfollowed`. See [[glossary#Audit entry]].
- **Activity feed**: the list returned by `GET /api/v1/tickets/{id}/audit`. It is built from the audit log for one ticket.
- **Mailable follower**: a follower whose row is live for an active staff or admin account that is not a service account. See [[glossary#Follower]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `ticket_followers` | one row per (ticket, person); written by follow, add and remove; read by the list, the mail fan-out and the send-time check | [[data-tickets#ticket_followers]] |
| `audit_log` | the follow entries and every other ticket entry the feed reads; `follower_user_id` lives in `after` on a `followed` entry and in `before` on an `unfollowed` entry | [[data-audit#audit_log]] |
| `users` | the display name shown in the list; the role, disabled and service flags read when a follower is checked | [[data-identity-and-sessions#users]] |
| `ticket_replies` | not written here; the feed reads reply and note entries from `audit_log`, not from this table | [[data-tickets#ticket_replies]] |

## Rules

1. Only a person may follow, unfollow, add a follower or remove one: the four write routes sit behind `DenyMachineCredentials`, so an API key that holds `tickets:write` and an OAuth client whose service user is staff and which holds `tickets:write` get `403 session_required`; a key or a client without `tickets:write` gets `403 insufficient_scope` from the group's scope check first. The role check `RequireRole(admin, staff)` runs before `DenyMachineCredentials`, so an OAuth client whose service user is a `user` and which holds `tickets:write` gets `403 forbidden`. The test pins `session_required` for the key and a bare `403` for the administrator's key and the client. (src: backend/internal/server/routes.go#Server.ticketRouter) (spec: DESIGN.md, section "Ticket Followers") (test: backend/internal/server/handler_followers_test.go#TestFollow_PeopleOnly)
2. The domain refuses a non-person too. `Service.setFollowing` returns `ErrForbidden` for a nil actor, and for a follow (or a change of someone else's follow) whose actor is not an active, non-service staff or admin account. (src: backend/internal/domain/ticket/followers.go#Service.setFollowing) (src: backend/internal/database/ticketstore/ticketstore.go#Store.IsAssignableUser) (test: backend/internal/domain/ticket/followers_test.go#TestFollow_PeopleOnly) (test: backend/internal/server/handler_followers_test.go#TestFollow_PeopleOnly)
3. A requester has no follower routes. The follower routes sit in a group that requires the role admin or staff, so a requester gets `403 forbidden` on follow, unfollow and the list. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_followers_test.go#TestFollow_ARequesterCannotFollowOrSeeTheFollowers)
4. A follow of the caller's own ticket is `PUT /follow`, and an unfollow is `DELETE /follow`. Both answer `204`, and both are idempotent. (src: backend/internal/server/handler_followers.go#Server.handleFollowTicket) (src: backend/internal/server/handler_followers.go#Server.handleUnfollowTicket) (test: backend/internal/server/handler_followers_test.go#TestFollow_StaffAndAdminCanFollowAndUnfollow)
5. A follow or unfollow writes an audit entry only when the row changed. The row write and the entry commit in one transaction (`Atomic.InTx`). (src: backend/internal/domain/ticket/followers.go#Service.setFollowing) (test: backend/internal/domain/ticket/followers_test.go#TestFollow_IsIdempotentAndAuditsOnlyTheChange)
6. To add somebody else, the handler first checks that the target is an eligible follower (an active, non-service staff or admin account). Otherwise it answers `422 follower_not_eligible`. The same answer covers an unknown id, a requester, a disabled or deleted account and a service account, so the answer does not say which. (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) (src: backend/internal/database/ticketstore/ticketstore.go#Store.IsAssignableUser) (test: backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAnActiveStaffOrAdmin)
7. To add somebody else, the handler then checks that the target can see the ticket, using the target's own viewer. Otherwise it answers `422 follower_cannot_view_ticket`. Scope is checked here, because the domain cannot know scope. (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) (test: backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAbleToSeeTheTicketUnderScope)
8. Adding a follower who already follows is `204`, writes nothing, and mails nobody. Removing a person who does not follow is `204` too. (src: backend/internal/domain/ticket/followers.go#Service.setFollowing) (test: backend/internal/domain/ticket/followers_other_test.go#TestAddFollower_IsIdempotent) (test: backend/internal/server/handler_followers_add_test.go#TestRemoveFollower_AnyFollowerByAnyStaffAndIdempotent)
9. Any staff member or administrator may remove any follower, whoever added them. (src: backend/internal/domain/ticket/followers.go#Service.RemoveFollower) (test: backend/internal/server/handler_followers_add_test.go#TestRemoveFollower_AnyFollowerByAnyStaffAndIdempotent)
10. The follow entry names the actor, and when the subject is somebody else it also carries `follower_user_id`: in `after` on a follow, and in `before` on an unfollow. A self follow carries no `follower_user_id`, so it keeps its original shape. (src: backend/internal/domain/ticket/followers.go#Service.setFollowing) (test: backend/internal/domain/ticket/followers_other_test.go#TestAddFollower_AuditsTheAdderAndNamesWhoWasAdded) (test: backend/internal/domain/ticket/followers_other_test.go#TestAddFollower_SelfIsTheSameEntryAsFollow)
11. Following takes the ticket's own access check first. `requireTicketAccess` answers `404` for a ticket the caller cannot see, and a tracking number works as well as an id. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_followers_test.go#TestFollow_ATicketOutOfScopeIsNotFound)
12. `GET /followers` lists the followers oldest first, with `user_id`, `display_name` and `created_at`. It leaves out soft-deleted accounts and keeps disabled ones. (src: backend/queries/ticket_followers.sql:14) (src: backend/internal/server/handler_followers.go#Server.handleListFollowers) (test: backend/internal/server/handler_followers_test.go#TestFollowers_StaffSeeTheCurrentList)
    > [!question] No test pins this. The test shows that an administrator's follow appears in the list. It does not check the order, the `created_at` values, or the soft-deleted filter.
13. A machine credential with `tickets:read` may read the list, because the ticket subtree's read scope check passes it and the staff-or-admin role gate applies to its owner. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/middleware/auth.go#RequireResource)
14. The activity feed is for staff and administrators. A requester gets `403 forbidden` on `GET /tickets/{id}/audit`, and a ticket out of reach is `404` first. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_followers_test.go#TestFollowAudit_IsWrittenAndVisibleByRole)
15. An administrator sees the follow entries in the feed. Staff see them only while `staff_can_view_follow_audit` is on, and the setting is off by default. (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (src: backend/internal/domain/admin/service.go#Service.StaffCanViewFollowAudit) (test: backend/internal/server/handler_followers_test.go#TestFollowAudit_IsWrittenAndVisibleByRole) (test: backend/internal/server/handler_followers_test.go#TestFollowAuditSetting_OffByDefaultKnownAndGuarded)
16. The before and after of a field-level diff are shown to an administrator always, and to staff only while `staff_can_view_ticket_change_history` is on. A follow entry's diff is also shown to a staff member who may see follow entries, even with the change-history setting off. (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (test: backend/internal/server/handler_followers_nodiff_test.go#TestFollowAudit_AReassignmentEntryNamesWhoseFollowItWas_StaffWithoutHistory)
17. The diff is passed through `audit.Redact` before it is returned, so only the allow-listed keys leave the server. (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (spec: DESIGN.md, section "Admin-Wide Audit View") (test: backend/internal/server/handler_followers_nodiff_test.go#TestFollowAudit_AReassignmentEntryNamesWhoseFollowItWas_StaffWithoutHistory)
18. The feed reads three classes of entry, and each class is capped at the newest 500 (`ticketAuditCap`): ordinary entries, reply and note entries, and follow entries. A follow toggle therefore cannot push real history off the feed. The feed returns up to 1,500 entries for a viewer who may see follow entries, and at most 1,000 otherwise, because the follow class is not read for the others. (src: backend/internal/domain/ticket/followers.go#Service.ListAuditFeed) (src: backend/internal/domain/ticket/service.go#ticketAuditCap) (test: backend/internal/domain/ticket/followers_test.go#TestListAuditFeed_FollowEntriesNeverCountTowardTheCap) (test: backend/internal/server/handler_followers_flood_test.go#TestTicketFeed_FollowTogglesNeverCrowdOutRealHistory)
19. Reassigning a ticket away from a person, or unassigning it, removes that person's follow, in the same transaction as the assignment. The unfollow entry's actor is the person who reassigned. Its before and after carry `assignee_user_id`. Without a follow row there is no entry. (src: backend/internal/domain/ticket/followers.go#dropAssigneeFollow) (src: backend/internal/domain/ticket/service.go#Service.assignInTx) (test: backend/internal/domain/ticket/followers_reassign_test.go#TestReassign_RemovesTheOldAssigneesFollowAndAuditsIt) (test: backend/internal/domain/ticket/followers_reassign_test.go#TestReassign_NoFollowRowMeansNoEntry)
20. Unassigning a user's tickets, which happens when the account is deleted, removes that user's follow the same way. (src: backend/internal/domain/ticket/service.go#Service.UnassignForUser) (test: backend/internal/domain/ticket/followers_reassign_test.go#TestReassign_DeletingTheAssigneeRemovesTheirFollow)
21. A move between groups leaves follows alone. (src: backend/internal/domain/ticket/followers.go#dropAssigneeFollow) (test: backend/internal/domain/ticket/followers_reassign_test.go#TestReassign_AGroupMoveLeavesFollowsAlone)
22. An assignment does not create a follow row for the new assignee. The assignee is left out of follower mail for the same event, because they are mailed through their own switch. (src: backend/internal/server/notify/staff.go#StaffFanout.followerCandidates) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail)
23. Followers are candidates for staff mail on four kinds of change: an assignment, a reopen, a requester's reply, and an SLA breach or at-risk event. A reopen is a status move out of Resolved or Closed into any other status, whichever door makes it. The candidate builder has no branch for any other status change, a resolution, a new ticket or an internal note on its own, so those do not mail followers. An assignment is any `ticket.assigned` event other than the bulk unassignment on account deletion, which sets `SuppressStaffMail` and mails nobody. A requester's reply is a public reply by whoever filed the ticket, a guest included. (src: backend/internal/server/notify/staff.go#StaffFanout.candidates) (src: backend/internal/server/notify/staff.go#StaffFanout.replyRule) (src: backend/internal/domain/ticket/events.go#Service.statusKinds) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_FollowersAreMailedForAssignmentAndRequesterReplies) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_FollowersAreMailedOnATicketNobodyHolds)
    > [!question] No test pins this for a status change alone, a resolution, a new ticket or an internal note. The nearest tests pair a status change with an assignment or a requester's mail (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_HandsOnTheRequestersMailFirstWhenThereIsOne), so they do not isolate the case.
24. A follower's mail for an assignment, a reopen or a requester's reply answers to the activity switch and the administrator's activity override. A follower's mail for an SLA breach or at-risk event answers to the SLA switch and its override alone; the activity switch is not read for it. (src: backend/internal/server/notify/staff.go#StaffFanout.candidates) (src: backend/internal/domain/notification/staff.go#StaffOverrides.Allows) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_FollowersAnswerToTheActivitySwitchAndItsOverride)
25. Before a follower's mail is sent, the send-time check asks whether the row still exists and whether the person can still see the ticket. If either fails, the mail is skipped and the row is kept. (src: backend/internal/server/ticket_scope.go#Server.StillEntitled) (test: backend/internal/server/handler_followers_test.go#TestFollowers_ASendTimeScopeChangeSkipsTheMailAndKeepsTheRow) (test: backend/internal/server/handler_followers_review_test.go#TestFollowers_UnfollowingBeforeTheSendStopsTheMail)
26. A deleted account, a disabled account, a service account and a requester are never mailed as followers. (src: backend/queries/ticket_followers.sql:25) (test: backend/internal/server/handler_followers_test.go#TestFollowers_ServiceUsersAndDisabledAccountsAreNeverMailed)
27. The person who makes a change is not mailed about it, even when they follow the ticket. The actor is removed when the recipients are chosen. The exception is an assignment that routing makes inside a ticket create (`RoutedAssignment`): the creator did not choose it, so the creator is not skipped. The SLA sweep has no actor, so nobody is skipped for an SLA event. (src: backend/internal/domain/notification/staff.go#StaffRecipients) (src: backend/internal/server/notify/staff.go#StaffFanout.recipients) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_ASelfFollowingActorIsNotMailed) (test: backend/internal/server/handler_followers_test.go#TestFollowers_TheActorIsNotMailedAboutTheirOwnChange)
28. Follow and unfollow raise `ticket.followed` and `ticket.unfollowed` events, which reach only the webhooks that name them, and carry the person's `user_id` and nothing else. (src: backend/internal/domain/ticket/followers.go#raiseFollow) (test: backend/internal/server/notify/g4_events_test.go#TestOneDelivery_AFollowReachesOnlyTheHookThatNamesIt)
29. When the assigned group is itself mailed for the event, its mailable members are left out of follower mail, so each member is mailed once, as a group member. The group is mailed for an assignment always. It is mailed for a reopen, a requester's reply or an SLA event only while nobody personally holds the ticket. While the group is not mailed, a member who follows is mailed as a follower. The assignee is always left out of follower mail. (src: backend/internal/server/notify/staff.go#StaffFanout.followerCandidates) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail) (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AGroupMemberWhoFollowsAHeldTicketIsMailedOnAReply)
30. A change sends at most one staff mail per normalised address. When two staff accounts share an address, the first in candidate order is kept, and candidate order is strongest reason first: holding the ticket, then its group, then following it. So a follower who shares an address with the assignee or a group member gets nothing. A requester's mail to the same address is not sent when a staff mail already went there. (src: backend/internal/server/notify/staff.go#StaffFanout.Dispatch) (src: backend/internal/server/notify/staff.go#normalAddress)

## Edge cases

1. A person follows a ticket twice: the second call answers `204` and writes no entry. (test: backend/internal/domain/ticket/followers_test.go#TestFollow_IsIdempotentAndAuditsOnlyTheChange)
2. An administrator adds a staff member who is in no group, under scope enforcement: the add is refused with `422 follower_cannot_view_ticket`, and it is accepted once a group covering the category holds the person. (test: backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAbleToSeeTheTicketUnderScope)
3. A follower loses sight of a ticket because scope changes before the mail is sent: the mail is skipped, and the follow row stays, so mail resumes when the sight returns. (test: backend/internal/server/handler_followers_test.go#TestFollowers_ASendTimeScopeChangeSkipsTheMailAndKeepsTheRow)
4. A disabled account is not mailed. (test: backend/internal/server/handler_followers_test.go#TestFollowers_ServiceUsersAndDisabledAccountsAreNeverMailed)
    > [!question] No test pins this for the list. The list query keeps disabled accounts (src: backend/queries/ticket_followers.sql:14), so the staff list shows them. Whether that is wanted is not stated in DESIGN.md.
5. An account that is deleted disappears from the list and is not mailed. No test pins the list behaviour for a deleted account. > [!question] No test pins this. The list query filters `u.deleted_at IS NULL` (src: backend/queries/ticket_followers.sql:14); the mail query does the same (src: backend/queries/ticket_followers.sql:25).
6. A follower who is also the assignee gets the assignment mail once, through the assignee switch, and no follower mail. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_TheAssigneeAndAMailedGroupNeverGetFollowerMail)
7. A group member who follows a ticket that a colleague holds is mailed on a requester's reply. (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_AGroupMemberWhoFollowsAHeldTicketIsMailedOnAReply)
8. A person who unfollows before the queued mail is sent does not receive it. (test: backend/internal/server/handler_followers_review_test.go#TestFollowers_UnfollowingBeforeTheSendStopsTheMail)
9. An unfollow by a person who is not staff or an administrator is not refused by the domain when it is their own row. The domain refuses only a non-person actor who acts on somebody else's row. No test pins this. > [!question] No test pins this. `setFollowing` checks `IsAssignableUser` only when `follow` or `other` is true (src: backend/internal/domain/ticket/followers.go#Service.setFollowing). The routes refuse every requester before the domain is reached, so the gap is reachable only by a caller that skips the routes.

## Flows

```mermaid
sequenceDiagram
    actor S as Staff member
    participant H as PUT followers/userId
    participant T as ticket.Service
    participant DB as Postgres
    S->>H: PUT /tickets/{id}/followers/{userId}
    H->>T: CanFollow(target)
    alt target is not an active staff or admin account
        H-->>S: 422 follower_not_eligible
    end
    H->>H: load target user and ticket; CanView(ticket, target viewer)
    alt target cannot see the ticket
        H-->>S: 422 follower_cannot_view_ticket
    end
    H->>T: AddFollower(ticket, target, actor)
    T->>DB: BEGIN; read the ticket; IsAssignableUser(actor); IsAssignableUser(target)
    T->>DB: INSERT ticket_followers ON CONFLICT DO NOTHING
    alt row was new
        T->>DB: INSERT audit_log followed (follower_user_id set)
    end
    T->>DB: COMMIT
    H-->>S: 204
```

Caption: an add of another person's follow, in the order the handler and the domain run it. The eligibility and visibility checks run before the transaction, so a change in between can leave somebody out of scope on the list; a follow row grants no access, and the send-time check runs again. (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) (src: backend/internal/domain/ticket/followers.go#Service.setFollowing)

**Changing the requester in the feed (#857).** A change of requester writes one `requester_changed` entry, with the actor and the time. The feed labels it "Requester changed" and says who made it. Under the label it shows the diff: the old and the new account id under `reporter_user_id`, and the kind (`account` or `guest`) under `requester_kind`, each shown as a name through the requester mask when a name is sent, so a requester's name is hidden by default. The `requester_kind` line appears only when the kind changes, for example from account to guest. A change from one account to another has the same kind on both sides, so it shows only the id line. A change from one guest to another has no account id on either side and the same kind, so no key changes and the entry shows only its label. Staff without the change-history setting see the label and the actor, but no diff. Followers are not changed by it.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| PUT | `/api/v1/tickets/{id}/follow` | `followTicket` | Staff and administrator, in a session. A machine credential that passes the scope check gets `403 session_required`; one that lacks `tickets:write` gets `403 insufficient_scope`; an OAuth client whose service user is a `user` and which holds `tickets:write` gets `403 forbidden`. |
| DELETE | `/api/v1/tickets/{id}/follow` | `unfollowTicket` | Same as PUT. |
| GET | `/api/v1/tickets/{id}/followers` | `listTicketFollowers` | Staff and administrator. A machine credential with `tickets:read` may call it. A requester gets `403`. |
| PUT | `/api/v1/tickets/{id}/followers/{userId}` | `addTicketFollower` | Staff and administrator, in a session. |
| DELETE | `/api/v1/tickets/{id}/followers/{userId}` | `removeTicketFollower` | Staff and administrator, in a session. |
| GET | `/api/v1/tickets/{id}/audit` | `listTicketAudit` | Staff and administrator. A machine credential with `tickets:read` may call it. |

Answers and codes, from the handlers and the OpenAPI operations:

- `204` on every write that succeeds, including a repeat.
- `200` with a JSON array on the list and the feed.
- `400 bad_request` when `userId` is not a UUID (`followerUserID`).
- `403 forbidden` for a requester, and for a domain refusal (`ticket.ErrForbidden`).
- `403 session_required` for a machine credential on a write that holds `tickets:write` (`403 insufficient_scope` for a key or a client without `tickets:write`, `403 forbidden` for an OAuth client whose service user is a `user` and which holds it).
- `404 not_found` for a ticket the caller cannot see, from `requireTicketAccess`.
- `422 follower_not_eligible` (`ticket.ErrFollowerNotEligible`, mapped in `handleError`).
- `422 follower_cannot_view_ticket` (written by the handler).

(src: docs/api/openapi.yaml#followTicket) (src: docs/api/openapi.yaml#addTicketFollower) (src: docs/api/openapi.yaml#listTicketAudit) (src: backend/internal/server/respond.go#handleError)

Response fields of one feed entry (`ticketAuditEntryView`). The feed is a bare array, oldest first:

- `id`, `action`, `actor_id` (`null` when there is no actor), `created_at`.
- `actor_name`, omitted when empty. A deleted account reads "Deleted account". A requester's name reads "Requester" where `audit_mask_requester_names` masks it for the ticket log (`ticket_log` or `everywhere`), and `actor_masked` is then `true`. Staff and administrators are always named.
- `before` and `after`, omitted when empty. They are present only where the viewer may see the diff (rule 16), and always pass through `audit.Redact` (rule 17).
- `names`, omitted when empty: for each id that appears in `before` or `after`, its current name and whether that name is a mask. The ids that resolve are the status, assignee user, follower user, category, type, item and, since #598, assignee group (`assignee_group_id`, by the group's current name, archived or not). A group id is named only for a viewer who may read groups (`mayReadGroups`: a person in a session, or a machine credential holding `groups:read`); for any other viewer, and for a group deleted since, the id has no entry and shows bare. An id that no longer resolves has no entry. (test: backend/internal/server/handler_audit_names_group_test.go#TestAuditNames_GroupAssigneeResolves) (test: backend/internal/server/handler_audit_names_group_test.go#TestAuditNames_GroupNamesFollowGroupsRead)
- `via` and `credential_kind`, omitted when empty: the door the change came through and the kind of credential, never which credential.

(src: backend/internal/server/handler_tickets.go#ticketAuditEntryView) (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (src: backend/internal/server/audit_names.go#auditName) (src: backend/internal/server/audit_names.go#mayReadGroups)

The capability table and the parity matrix record these routes in [[capability-table]] and [[parity-matrix]].

### MCP tools

No MCP tool follows, lists or changes followers. The feed is not an MCP tool either (`no MCP tool is declared for it`, the capability table). (src: backend/internal/domain/capability/caps.go#TicketAuditFollow) (src: backend/internal/domain/capability/table.go#buildTable)

### UI

- `frontend/src/components/ticket/FollowersPanel.tsx` renders the followers panel. `frontend/src/pages/TicketDetailPage.tsx` shows it only to staff and administrators. A requester never sees it.
- `frontend/src/components/ticket/AuditFeed.tsx` renders the feed. `frontend/src/pages/TicketDetailPage.tsx` shows it only to staff and administrators. A field-level diff is drawn by `frontend/src/components/AuditDiff.tsx` from the entry's `names`: an id with an entry shows its current name (title: the id), so an assignee group reads as the group's name for a viewer who may read groups, and any id without an entry (a deleted group, a viewer who may not read groups) shows as the bare id. (src: frontend/src/components/AuditDiff.tsx#AuditDiff)
- For another person's follower entry, the panel changes the list only after the server answers, because the server can refuse on scope. The panel's own Follow toggle is applied at once and rolled back if the request fails. (src: frontend/src/components/ticket/FollowersPanel.tsx#FollowersPanel)

![Activity card on a ticket listing the filed, assigned, status changed, reply and internal note events](../../assets/screenshots/17-ticket-activity-feed.png)

*Screen: ticket activity feed, signed in as Jordan Blake (staff), main seed. Shot 17-ticket-activity-feed.png, captured at 7ca7e671078d.*

![Followers box on a ticket listing Jordan Blake and Alex Rivera, with an Unfollow button and a picker for adding a follower](../../assets/screenshots/53-ticket-followers.png)

*Screen: ticket followers, signed in as Jordan Blake (staff), extras seed. Shot 53-ticket-followers.png, captured at 7ca7e671078d.*

## Configuration

- [[settings-keys#staff_can_view_follow_audit]]: boolean, default `false`, session-only. Lets staff see follow entries in a ticket's feed.
- [[settings-keys#staff_can_view_ticket_change_history]]: boolean, default `false`, session-only. Lets staff see the before and after diff of a feed entry.
- Staff email switches, the activity switch and its administrator override, are read on each send. They are in [[notifications-and-email]].

No environment variable applies to this feature.

## Events and audit

Audit actions written, each by its exact name:

- `cc_added`, `cc_removed` and `cc_access_changed`: written when a copy recipient is added, removed or has its access tier changed. The activity feed shows them as "Copy added", "Copy removed" and "Copy access changed". A `cc_added` entry (in `after`) and a `cc_removed` entry (in `before`, with `cc_removed_by` in `after`) hold the copy's ids, which side added it (`requester` or `staff`), its tier, its flags and, for a linked copy, the account's role and whether it is outside scope. A `cc_access_changed` entry holds only the row id, the two flags and the tier, before and after. `cc_linked` is a fourth action, written when an email-only copy is converted to an account; the feed has no label for it. None carries an address. The exact keys, and who may copy and at which tiers, are in [[copy-recipients]]. (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCAdded) (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCAccessChanged) (src: backend/internal/domain/ticket/cc_convert.go#AuditActionCCLinked) (src: frontend/src/components/ticket/AuditFeed.tsx#ACTION_LABELS)
- `followed`: written when a follower row is added. Before `{"following": false}`, after `{"following": true}`. When somebody else is added, `follower_user_id` is in `after`.
- `unfollowed`: written when a follower row is removed. Before `{"following": true}`, after `{"following": false}`. When somebody else is removed, `follower_user_id` is in `before`. A reassignment writes it with `assignee_user_id` in before and after, and the actor is the person who reassigned.
- `linked` and `unlinked`: written on the source ticket when a link is made or removed, with `target_ticket_id` and `link_type`. The feed shows "Ticket linked" and "Link removed", and leaves out an entry whose other ticket the viewer may not open. It also leaves `follow_up_of` out of a follow-up's `created` entry for a viewer who may not open the original. (src: backend/internal/domain/ticket/service.go#Service.AddLink)
- `assigned` and `unassigned`: written when a ticket's assignment changes. Both carry `assignee_user_id` and `assignee_group_id`, before and after. (src: backend/internal/domain/ticket/service.go#Service.assignInTx)

Events raised (see [[events-and-outbox]]): `ticket.followed` and `ticket.unfollowed`. Both are opt-in for webhooks, and their payload is `user_id` only. (src: backend/internal/domain/notification/notification.go#EventTicketFollowed) (test: backend/internal/server/notify/g4_events_test.go#TestSubscribedKinds_FollowEventsAreOptInByName)

The audit actions are listed for the admin-wide view in [[audit]].

## Security notes

- A script acting for a person is not the person. Machine credentials can read the list, and they cannot change who follows, so a leaked key cannot put somebody on a ticket. (test: backend/internal/server/handler_followers_test.go#TestFollow_PeopleOnly)
- Adding a follower is checked for eligibility and for sight of the ticket, so a staff member cannot place somebody on a ticket they could not open. (test: backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAbleToSeeTheTicketUnderScope)
- Requesters never see who follows a ticket, and never see its activity. (test: backend/internal/server/handler_followers_test.go#TestFollow_ARequesterCannotFollowOrSeeTheFollowers)
- The follow entries widen what staff see, so they are hidden from staff until an administrator turns them on. The setting is session-only, so an API key cannot change it. (test: backend/internal/server/handler_followers_test.go#TestFollowAuditSetting_OffByDefaultKnownAndGuarded)
- The feed's diff passes through the allow-list in `audit.Redact`. (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit)
- A failed read of the admin settings reads as off. `StaffCanViewFollowAudit` ignores the error and returns `false`. (src: backend/internal/domain/admin/service.go#Service.StaffCanViewFollowAudit)
- A follow row grants no access. Every ticket route checks the viewer again on each request, so a follower without sight of a ticket gets `404` on it. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_followers_test.go#TestFollow_ATicketOutOfScopeIsNotFound)

## Tests that pin it

- `backend/internal/domain/ticket/followers_test.go#TestFollow_RecordsTheFollowerAndAuditsItWithTheActor`: a follow writes the row and an entry with the actor.
- `backend/internal/domain/ticket/followers_test.go#TestFollow_IsIdempotentAndAuditsOnlyTheChange`: a repeat writes nothing.
- `backend/internal/domain/ticket/followers_test.go#TestFollow_PeopleOnly`: the domain refuses a non-person.
- `backend/internal/domain/ticket/followers_other_test.go#TestAddFollower_RefusesWhoCannotFollowOrCannotChoose`: the domain refuses an ineligible target or chooser.
- `backend/internal/domain/ticket/followers_other_test.go#TestAddFollower_AuditsTheAdderAndNamesWhoWasAdded`: the entry names the adder and the person added.
- `backend/internal/domain/ticket/followers_reassign_test.go#TestReassign_RemovesTheOldAssigneesFollowAndAuditsIt`: reassignment drops the old follow.
- `backend/internal/server/handler_followers_test.go#TestFollow_StaffAndAdminCanFollowAndUnfollow`: the routes answer 204.
- `backend/internal/server/handler_followers_test.go#TestFollowers_StaffSeeTheCurrentList`: staff and a read-only key see the list.
- `backend/internal/server/handler_followers_test.go#TestFollowAudit_IsWrittenAndVisibleByRole`: the feed visibility by role and the setting.
- `backend/internal/server/handler_followers_test.go#TestFollowers_TheActorIsNotMailedAboutTheirOwnChange`: the actor is not mailed.
- `backend/internal/server/handler_followers_add_test.go#TestAddFollower_WhoMayAddWhom`: staff and admins may add staff and admins.
- `backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAnActiveStaffOrAdmin`: the 422 for each ineligible account kind.
- `backend/internal/server/handler_followers_review_test.go#TestFollowers_ReassigningDropsTheOldAssigneesFollow`: reassignment through the route.
- `backend/internal/server/notify/staff_test.go#TestStaffFanout_FollowersAreMailedForAssignmentAndRequesterReplies`: which events mail followers.

## Rebuild checklist

- [ ] C1 tables listed and linked: `ticket_followers`, `audit_log` ([[data-tickets#ticket_followers]], [[data-audit#audit_log]]).
- [ ] C2 routes listed with operationId and who may call: see the REST table.
- [ ] C3 MCP twins: none, stated above.
- [ ] C4 settings keys linked: [[settings-keys#staff_can_view_follow_audit]], [[settings-keys#staff_can_view_ticket_change_history]].
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit actions listed.
- [ ] C7 UI pages and components named.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: none apply here; see [[adr-0013-viewer-layer]] for the visibility rule the send-time check uses.
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: follow eligibility is the same predicate as assignment eligibility (`IsAssignableUser`); a self follow keeps its original audit shape; the feed cap is per class (500 each).

## Open questions

> [!question] The domain's unfollow of your own row does not check the actor's role (see edge case 9). The routes refuse requesters first, so this is harmless today. Should the domain check it anyway, as it does for everything else in this feature?

> [!question] The design text says the assignee "follows the ticket by being assigned". The code writes no follow row on assignment; it leaves the assignee out of follower mail instead, and drops a follow row when the assignee loses the ticket. The two readings give the same mail, but the feed differs: no entry is written on assignment. Which is meant?
