---
title: "Review: follow-ups-and-linked-tickets"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: follow-ups-and-linked-tickets

Accuracy review of [[follow-ups-and-linked-tickets]] at the pinned commit. Treated as zero
tolerance (business logic).

## Summary verdict

**FAIL**, on one WRONG claim: rule 5 says a requester's follow-up has no assignee. Both
requester doors pass routing candidates, so the follow-up is routed and assigned exactly as a
new ticket is. The note never mentions routing of a follow-up, for staff either, so a rebuild
from it would leave every follow-up unassigned. The writer's flagged rules 14, 15, 16 and 45
(the one-follow-up cap and the 000064 backfill) are all TRUE.

Counts: 42 claims checked (37 rules, 1 diagram, 4 interface and security statements), 1 wrong,
2 imprecise, 0 unverifiable.

Method: read `CreateFollowUp`, `CreateRequesterFollowUp`, `CreateRequesterFollowUpKeeping`,
`refuseSecondFollowUp`, `FollowUpOf`, `carryValues`, `create` (the follow-up branches),
`validateClassification`, `AddLink`, `RemoveLink`, `lockLinkPair`, `ResolveAsDuplicate`,
`LinksFor`, `Server.CreateFollowUp`, `handleGuestFollowUp`, `followUpKeep`,
`requesterClassificationOpen`, `handleAddLink`, `handleRemoveLink`, the link routes,
`handleError`, queries/tickets.sql at 240 and 246, 000001 at 150 and migration 000064 in full.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | "the same validation" as any ticket | **IMPRECISE** | `create` is the same path, but with `followUpOf` set it skips two checks: `validateClassification` does not call `refuseArchivedPick` (a staff follow-up may carry an archived category, type or item), and a guest address copied unchanged from the closed ticket is not validated again | Add both exemptions |
| 2 | Not Closed is `ErrNotClosed`, 409 `ticket_not_closed`, before any write | TRUE | `CreateFollowUp`, `handleError` | none |
| 3 | Staff follow-ups are not limited and count toward the requester's one | TRUE | `CreateFollowUp` never calls `refuseSecondFollowUp`; `create` writes the link with `FollowUp: true` | none |
| 4 | What a staff follow-up copies | TRUE | `CreateFollowUp` input | See rule 5: add routing |
| 5 | "There is no assignee, no tags and no SLA state" | **WRONG** | `Server.CreateFollowUp` passes `s.Routing(ctx, orig.CategoryID, routed)...` to `CreateRequesterFollowUpKeeping`, and `handleGuestFollowUp` does the same; `create` assigns the first assignable candidate inside the transaction and raises `ticket.assigned`. The staff branch passes `s.Routing(ctx, orig.CategoryID, orig.TypeID)...`. The cited domain test passes no route, which is why it sees no assignee. After the commit `create` also calls `AttachPolicy`, so the new ticket gets its own SLA record | "The original's assignee, tags and SLA state are not copied. The follow-up is routed as a new ticket is: the door passes the routing candidates for the category and the kept type, and the first assignable one is assigned in the create transaction. It then gets its own SLA record." Say the same for the staff follow-up in rule 4 (routed on the original's category and type) |
| 6 | `keep` levels from the caller | TRUE | door: `followUpKeep(ctx, orig, v.Levels)`; guest: `levelsOf(ctx, catalogue.Guest)` | none |
| 7 | Archived type drops type and item; archived item drops the item | TRUE | `followUpKeep` (a failed lookup drops the level too) | none |
| 8 | Requester classification must be active; 400 with the reason | TRUE | `requesterClassificationOpen`; wrapped in `ErrValidation` | none |
| 9 | Own ticket only; unseen ticket is 404 first | TRUE | `CreateRequesterFollowUpKeeping`; `CanView` in the door | none |
| 10 | Guest: read lookup, then Closed required | TRUE | `handleGuestFollowUp` first lines | none |
| 11 | Order: Closed, guest submission, budget; 404 before the budget | TRUE | `handleGuestFollowUp` | none |
| 12 | Shared bucket `guest-submit:` + client address | TRUE | `allowOrRefuse(..., "guest-submit:"+ClientAddr)` | none |
| 14 | One per closed ticket; 409 `follow_up_exists`, guest 404; counted by flagged `parent_child` links out of the closed ticket; staff ones count | TRUE | `refuseSecondFollowUp`; `handleError`; guest switch maps `ErrFollowUpExists` to 404 | none |
| 15 | Checked twice; the refused second takes no number | TRUE | before `create`, and in `create` after `GetByIDForUpdate` and before `NextSeq` | none |
| 16 | A hand-made link is not flagged | TRUE | `AddLink` builds the link without `FollowUp` | none |
| 17 | Own channel | TRUE | `ChannelFor(false, v.Machine, v.Via, nil, false)`; guest route `ChannelGuest` | none |
| 19, 20 | Original not written; link in the same transaction | TRUE | `create` | none |
| 21 | Values copied after commit on a detached context | TRUE | `carryValues`: `context.WithoutCancel` | none |
| 24 | `FollowUp` flag on the created event | TRUE | `created.FollowUp = followUpOf != nil` | none |
| 26 | Deleted reporter: 409 `reporter_deleted` | TRUE | `create`: `ErrReporterDeleted` when `followUpOf != nil` | none |
| 27 | `follow_up` names the newest follow-up the viewer may open | TRUE | `FollowUpOf` | none |
| 30, 31 | Links are staff only, by route and by the service | TRUE | `RequireRole(admin, staff)` group; `capability.Require(v, TicketLinksWrite)` first in both methods | none |
| 33 | Four types; other values 400 | TRUE | CHECK at 000001:146; `ErrInvalidLinkType` in the 400 arm | none |
| 34 | Self link 400 `cannot_link_self` | TRUE | `AddLink`, `handleError` | none |
| 35 | Directional key; reverse pair accepted | TRUE | 000001:150 unique on (source, target, type); queries/tickets.sql:240 | none |
| 36 | Identical link 409 `link_already_exists` | TRUE | `handleError` | none |
| 37 | Remove deletes one row; a miss succeeds silently | TRUE | queries/tickets.sql:246; `RemoveLink` | none |
| 38 | No status check on either end | TRUE | `AddLink` | none |
| 39 | Links shaped by viewer | TRUE | `LinksFor` keeps a link only when both ends are visible | none |
| 41 | Both rows locked in id order, same order as resolve as duplicate | TRUE | `lockLinkPair`; the same citation is given twice | Drop the duplicate citation |
| 42 | `ticket.linked`, `ticket.unlinked`, no audit entry | TRUE | `AddLink`, `RemoveLink` take `_ audit.Store` | none |
| 43 | Resolve as duplicate in one transaction; blank notes defaulted; existing link satisfied | TRUE | `ResolveAsDuplicate` | none |
| 44 | Other link type with the flag is 400 `bad_request` | TRUE | `handleAddLink` | none |
| 45 | 000064 adds `follow_up` default false and backfills `parent_child` links whose two tickets share a reporting account or a guest address compared without case | TRUE | the migration: `parent.reporter_user_id IS NOT NULL AND parent.reporter_user_id = child.reporter_user_id` OR `parent.guest_email IS NOT NULL AND lower(parent.guest_email) = lower(child.guest_email)`, restricted to `link_type = 'parent_child'` | none |
| 46 | Later links are false unless the action writes them | TRUE | column default; `CreateTicketLink` passes the flag | none |
| Flow | Requester follow-up sequence | TRUE | door and service in the order drawn | none |
| Flow intro | "The staff path is the same except that it skips the owner check and the second-follow-up check" | **IMPRECISE** | It also has no `open` hook, no lock or re-check of the original inside the transaction (that branch runs only for the user role), copies the priority, type and item unconditionally, and refuses the user role instead | List all the differences |
| REST | `addLink` 204, or 200 with the ticket | TRUE | `handleAddLink` | none |
| Security | 429 seen only by a holder of a good link to a Closed ticket | TRUE | order in `handleGuestFollowUp` | none |
| Open question 1 | 000064 marks hand-made pre-1.3.0 links between one requester's tickets | TRUE and a real question | the UPDATE has no way to tell them apart, and does not look at the parent's status | none |

Rules 13, 18, 22, 23, 25, 28, 29, 32 and 40 were not sampled.

## Citation check

Rule 5's test citation is the reason for the error: it is a domain test with no routing
candidates. Rule 41 cites `lockLinkPair` twice. The rest support their sentences.

## Gaps

1. Routing of a follow-up (see rule 5), and the `ticket.assigned` kind the created event then
   carries. "Events and audit" lists `ticket.created` and `ticket.linked` only, and omits the
   `assigned` audit entry routing writes.
2. The two validation exemptions of a follow-up (see rule 1).
3. On the guest route, refusals after the budget: `ErrNotClosed`, `ErrFollowUpExists` and
   `ErrForbidden` are 404, `ErrValidation` is 400. Rule 11 covers only those before it; rules
   13 and 14 cover two of the four.
4. `followUpKeep` also drops a level when the lookup of the type or item fails.
5. The deprecated `CreateRequesterFollowUp` still exists and keeps the type for an account
   holder and never the item; a rebuilder who meets it should know it is the old shape.

## Diagram check

The sequence diagram matches `Server.CreateFollowUp`, `CreateRequesterFollowUpKeeping` and
`create`. It omits `ActorOf` (403 with no user identity) between `CanView` and the service
call, and routing. Add both.

## Required fixes

1. Rule 5: replace the last sentence as in the table. Rule 4: add the routing sentence.
2. Rule 1: add the two exemptions.
3. Flow intro: list the staff differences.
4. Events and audit: add `ticket.assigned` and the routing `assigned` audit entry.
5. Diagram: add `ActorOf` and routing.

## Could not check

- The custom field copy rules (rule 22) and the tests named for them.
- The UI statements, which the note itself says were not read.
- A scratch database was not built: the 000064 claim was checked against the migration text,
  which is a single ALTER and a single UPDATE.
