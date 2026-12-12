---
title: "Review: followers-and-activity"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: followers-and-activity

First accuracy review of [[followers-and-activity]] at the pinned commit. Every numbered rule and
edge case was checked against the code, because the chapter decides who may put a person on a
ticket and who sees the follow entries.

## Summary verdict

**PASS WITH FIXES.** No claim is wrong. Two claims are imprecise in a way that would make a
rebuilder mail the wrong people, and one rule a rebuilder needs is missing.

1. Rule 24 says a follower's mail answers to the activity switch. That holds for an assignment, a
   reopen and a requester's reply. For an SLA breach or at-risk mail the follower answers to the
   SLA switch and the SLA override, and the activity switch is not read.
2. Rule 23 says a status change does not mail followers. A status change out of Resolved or Closed
   into an open status carries `ticket.reopened` through every door, so it does.
3. The chapter never states that a follower who is a member of the assigned group is left out of
   follower mail when the group itself is mailed. Rule 22 names the assignee only.

The writer's riskiest claims hold. Follower mail has four triggers and no other (Rule 23, traced
through `StaffFanout.candidates`, `Event.MailsStaff` and every raise site). The feed returns up to
1,500 entries for a viewer who may see follow entries (Rule 18). The follow row and its audit entry
commit in one transaction (Rules 5 and 10).

Counts: 46 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: read `followers.go` whole, `handler_followers.go` whole, `Server.ticketRouter`,
`Server.handleListTicketAudit`, `notify/staff.go` whole, `notification/staff.go` whole,
`Server.StillEntitled`, `Service.assignInTx`, `Service.UnassignForUser`, `Service.statusKinds`, the
reply raise site, `Event.MailsStaff`, `rawKeysFor`, `DenyMachineCredentials`, `RequireResource`,
`Store.IsAssignableUser`, `backend/queries/ticket_followers.sql` and
`backend/queries/audit_feed.sql`. Built a scratch database from every up file, read
`ticket_followers`, and dropped it. No Go test was run this round (the shared database was in use);
test bodies were read where a citation was in doubt.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The four write routes sit behind `DenyMachineCredentials`; a machine credential gets `403 session_required` | Rule 1 | TRUE | `routes.go#Server.ticketRouter`: all four use `r.With(authmw.DenyMachineCredentials)`; `writeSessionRequired` writes 403 `session_required` | none |
| 2 | `setFollowing` returns `ErrForbidden` for a nil actor, and for a follow or a change of another's follow by an actor who is not assignable | Rule 2 | TRUE | `setFollowing`: nil `actor.UserID`; `other` with a role that is not staff or admin (before the transaction); `IsAssignableUser(actor)` when `follow || other` | none |
| 3 | A requester gets `403 forbidden` on follow, unfollow and the list | Rule 3 | TRUE | The followers group uses `RequireRole(admin, staff)` | none |
| 4 | `PUT` and `DELETE /follow` answer 204 and are idempotent | Rule 4 | TRUE | `handleFollowTicket`, `handleUnfollowTicket`; `ON CONFLICT DO NOTHING`; a delete of no row is not an error | none |
| 5 | An entry is written only when the row changed; the row and the entry commit together | Rules 5, 10 | TRUE | `setFollowing` runs inside `s.atomic.InTx`; `if !changed { return nil }` precedes `au.Create`; `AddTicketFollower` is `:execrows` | none |
| 6 | The handler checks eligibility first; `422 follower_not_eligible` covers every ineligible kind | Rule 6 | TRUE | `handleAddFollower` calls `CanFollow` first; `respond.go` maps `ErrFollowerNotEligible` to 422; `IsAssignableUser` returns false for no row | none |
| 7 | Then the target's own viewer must see the ticket, else `422 follower_cannot_view_ticket` | Rule 7 | TRUE | `viewerForUser(u)` then `ticket.CanView(t, tv)` | none |
| 8 | A repeat add is 204, writes nothing, mails nobody; a remove of a non-follower is 204 | Rule 8 | TRUE | `changed` false returns before the audit entry and before `raiseFollow` | none |
| 9 | Any staff member or administrator may remove any follower | Rule 9 | TRUE | `RemoveFollower` has no ownership test; the actor must pass `IsAssignableUser` when it is another's row | none |
| 10 | The entry carries `follower_user_id` only when the subject is somebody else | Rule 10 | TRUE | `if other { after[...] }` on a follow, `before[...]` on an unfollow | See fix 4: say which side |
| 11 | `requireTicketAccess` answers 404 first; a tracking number works | Rule 11 | TRUE | `r.Use(s.requireTicketAccess)` on the `/{id}` subtree | none |
| 12 | The list is oldest first, with three fields; soft-deleted left out, disabled kept | Rule 12 | TRUE | `ticket_followers.sql` line 14 to 18: `u.deleted_at IS NULL`, `ORDER BY f.created_at, f.user_id`; `Follower` JSON tags | none |
| 13 | A machine credential with `tickets:read` may read the list | Rule 13 | TRUE | `RequireResource(tickets)` asks read for GET; the list route has no `DenyMachineCredentials` | none |
| 14 | The feed is staff and administrator only; a requester gets 403, and 404 first for a ticket out of reach | Rule 14 | TRUE | The `/history` and `/audit` group uses `RequireRole(admin, staff)` inside the `requireTicketAccess` subtree | none |
| 15 | Administrators always see follow entries; staff only while `staff_can_view_follow_audit` is on; default off | Rule 15 | TRUE | `showFollow` in `handleListTicketAudit`; `gates.go` default `"false"` | none |
| 16 | The diff: administrator always, staff with the change-history setting; a follow entry's diff also for staff who may see follow entries | Rule 16 | TRUE | `if showDiff || (showFollow && ticket.IsFollowAuditAction(e.Action))` | none |
| 17 | The diff passes through `audit.Redact` | Rule 17 | TRUE | `v.Before, v.After = audit.Redact(e.Before, e.After)` | none |
| 18 | Three classes, each capped at the newest 500; up to 1,500 entries | Rule 18 | TRUE | `ListAuditFeed`: three `ListByEntityActions` calls with `ticketAuditCap` (500). The third runs only when `includeFollow` is true, so a staff member without the setting gets at most 1,000 | Add "for a viewer who may see follow entries; 1,000 otherwise" |
| 19 | Reassignment removes the old assignee's follow in the same transaction; actor is the reassigner; `assignee_user_id` in before and after; no row, no entry | Rule 19 | TRUE | `assignInTx` calls `dropAssigneeFollow` when `previous != nil && (assigneeUserID == nil || differs)`; so an unassignment drops it too | Say "reassigned away or unassigned" |
| 20 | Account deletion unassigns and removes the follow the same way | Rule 20 | TRUE | `UnassignForUser` calls `dropAssigneeFollow`; its one caller is `handler_admin_users.go` (delete user) | none |
| 21 | A group move leaves follows alone | Rule 21 | TRUE | `dropAssigneeFollow` is reached only on a change of the assignee user | none |
| 22 | An assignment creates no follow row; the assignee is left out of follower mail | Rule 22 | TRUE, incomplete | `followerCandidates` puts the assignee in `left` always, and every mailable member of the assigned group when `groupMailed` is true | See gap 1 |
| 23 | Followers are candidates on an assignment, a reopen, a requester's reply, and an SLA breach or at-risk event, and on nothing else | Rule 23, first sentence | TRUE | `candidates` has four branches; `Event.MailsStaff` queues the email row for the same four; `raiseFollow` sets one opt-in kind that neither function reads | none |
| 24 | "The candidate builder has no branch for a status change ... so those do not mail followers." | Rule 23, second sentence | **IMPRECISE** | `Service.statusKinds` adds `ticket.reopened` to every status move out of Resolved or Closed into an open status, "the same for every door". A PATCH that moves Resolved to In Progress therefore mails followers. Only a status change that is not a reopen mails nobody | See fix 2 |
| 25 | "A follower's mail answers to the activity switch, and the administrator's activity override applies to it too." | Rule 24 | **IMPRECISE** | True for three of the four triggers (`StaffOverrides.Allows`: `case SwitchActivity, SwitchFollow`). For SLA mail `candidates` sets `rr[i].sw = notification.SwitchSLA` on every candidate, followers included, and `StaffRecipients` uses `c.Switch` when it is set. The activity switch is not read | See fix 1 |
| 26 | The send-time check asks whether the row still exists and whether the person still sees the ticket; a failure skips the mail and keeps the row | Rule 25 | TRUE | `StillEntitled`, `case SwitchFollow`: `ListMailableFollowerIDs` then `CanView`; nothing is deleted | none |
| 27 | A deleted, disabled, service or requester account is never mailed as a follower | Rule 26 | TRUE | `ListMailableTicketFollowers` (line 25 to 33); `CanReceiveStaffMail` again at fan-out and at send | none |
| 28 | The actor is not mailed about their own change | Rule 27 | TRUE | `StaffRecipients` skips `c.UserID == *actor` after the switch test | See gap 3 |
| 29 | Follow and unfollow raise opt-in events whose payload is `user_id` only | Rule 28 | TRUE | `raiseFollow`; `rawKeysFor` returns `["user_id"]`; both kinds are in `OptInWebhookEvents` | none |
| 30 | Edge cases 1 to 8 | Edge cases | TRUE | Each follows from the code read for rules 5, 7, 22, 25 and 26; the cited tests exist | none |
| 31 | The domain does not refuse an unfollow of your own row by a non-staff actor | Edge case 9 | TRUE | `if follow || other` guards the only `IsAssignableUser(actor)` call | none |
| 32 | The sequence diagram | Flows | TRUE, incomplete | The order matches. The transaction also reads the ticket first (`st.GetByID`), and the role test for `other` runs before `BEGIN` | Add the ticket read |
| 33 | REST table and the answers list | Interfaces | TRUE | Routes and codes match `routes.go`, `handler_followers.go`, `respond.go` | none |
| 34 | No MCP tool for followers or the feed | Interfaces | TRUE | `capability/table.go`: the `TicketAudit*` rows say "no MCP tool is declared for it" | none |
| 35 | The panel changes another person's entry only after the server answers; its own toggle is optimistic | UI | TRUE | `FollowersPanel.tsx`: `onMutate` with rollback in `onError` for the toggle; `onSuccess` for add and remove | none |
| 36 | Both settings are boolean, default `false`, session-only | Configuration | TRUE | `settings.go` line 627 maps both keys to `session` | none |
| 37 | `StaffCanViewFollowAudit` ignores a read error and returns `false` | Security notes | TRUE | `v, _ := s.GetBool(...)` | none |
| 38 | Security notes 1 to 5 and 7 | Security notes | TRUE | As rules 1, 6, 7, 3, 15, 17, 11 | none |
| 39 | `ticket_followers`: primary key `(ticket_id, user_id)`, written by follow, add, remove | Data | TRUE | Scratch database: `ticket_followers_pkey`, both foreign keys `ON DELETE CASCADE` | none |
| 40 to 46 | Citations sampled for support: Rules 2, 12, 18, 19, 23, 26 and the Events paragraph | Citations | TRUE | Each cited symbol does what the sentence says | none |

## Gaps a rebuilder would have to guess

1. **The mailed group is left out of follower mail.** When the group is mailed for the event (an
   assignment always; a reopen, a requester's reply or an SLA event only while nobody personally
   holds the ticket), every mailable member of the assigned group is removed from the follower
   candidates. When the group is not mailed, a member's follow counts (edge case 7 says this half).
   `StaffFanout.followerCandidates`; the test named in Rule 22 pins it. State it as a rule.
2. **What counts as each trigger.** "An assignment" is any `ticket.assigned` event that is not the
   bulk unassignment: an assignee change, a group change, and a clear through PATCH. The bulk
   unassignment on account deletion sets `SuppressStaffMail` and mails nobody. "A requester's
   reply" means a public reply by whoever filed the ticket, a staff member replying on a ticket
   they filed and a guest included (`ev.FromRequester = !internal && isRequester(t, actor)`).
3. **The actor exception.** An assignment made by routing inside a create (`RoutedAssignment`)
   does not skip the creator. The SLA sweep has no actor, so nobody is skipped.
4. **One mail per address.** `StaffFanout.Dispatch` sends one mail per normalised address per
   change, in candidate order: assignee, group, follower. A follower who shares an address with a
   stronger candidate gets nothing. Not stated.
5. **The feed's response shape.** The fields of one feed entry are not listed: `id`, `action`,
   `actor_id`, `actor_name`, `actor_masked`, `created_at`, `before`, `after`, `names`, `via`,
   `credential_kind` (`ticketAuditEntryView`). Nor is the order (oldest first), nor that a deleted
   actor's name reads "Deleted account", nor that requester names are masked by
   `audit_mask_requester_names`. If [[audit]] holds these, link the exact heading.
6. **Which side holds `follower_user_id`.** `after` on `followed`, `before` on `unfollowed`. The
   Data table says "before or after" and the Events section does not say.

## Diagram check

The sequence diagram matches `handleAddFollower` and `setFollowing` in order. It omits the read of
the ticket at the start of the transaction, and shows `IsAssignableUser(actor)` after `BEGIN`
without the role test that runs before it. Neither changes an answer.

## Required fixes

1. Rule 24, old: "A follower's mail answers to the activity switch, and the administrator's
   activity override applies to it too."
   New: "A follower's mail for an assignment, a reopen or a requester's reply answers to the
   activity switch and the administrator's activity override. A follower's mail for an SLA breach
   or at-risk event answers to the SLA switch and its override alone." Add
   `(src: backend/internal/server/notify/staff.go#StaffFanout.candidates)`.
2. Rule 23, old: "The candidate builder has no branch for a status change, a resolution, a new
   ticket or an internal note on its own, so those do not mail followers."
   New: "A reopen is any status move out of Resolved or Closed into an open status, through any
   door. The candidate builder has no branch for any other status change, a resolution, a new
   ticket or an internal note, so those do not mail followers." Add
   `(src: backend/internal/domain/ticket/events.go#Service.statusKinds)`.
3. Add a rule for gap 1.
4. Events and audit: say `follower_user_id` is in `after` for `followed` and in `before` for
   `unfollowed`.
5. Rule 18: add "for a viewer who may see follow entries; at most 1,000 otherwise".

## Open questions check

Both open questions are real. The second (no follow row on assignment) matches the code and the
DESIGN text quoted.

## Not checked

- No Go test was run. Test names were checked to exist and, for Rules 22 and 23, read.
- The touch-target and focus behaviour of the panel that DESIGN.md describes.
- The wording of the feed labels in `AuditFeed.tsx`.
