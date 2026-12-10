---
title: "Review: requester-view-and-visibility"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: requester-view-and-visibility

First accuracy review of [[requester-view-and-visibility]] at the pinned commit. Zero-tolerance
area (visibility and information disclosure): every numbered rule and edge case was checked.

## Summary verdict

**FAIL**, on two WRONG statements, both about what staff are shown of the audit views:

1. Rule 32 says before and after values reach staff **only** when
   `staff_can_view_ticket_change_history` is on. A staff member who may see follow entries
   (`staff_can_view_follow_audit`) gets the before and after of those entries with the
   change-history setting off.
2. The Security notes say "An instance that turns it off shows requester names in the audit views
   to every staff member". The mask has no off value.

The riskiest claims the writer named all hold: the allowed list is 13 keys and the never list is
12 (recounted from `requester_view.go` and from the test's two literal sets); Rule 12, Rule 16 and
Rule 30 are true; and Rule 23 was run on the routes (see Method), with no difference found.

Counts: 60 claims checked (32 rules, 12 edge cases, 16 others), 2 wrong, 4 imprecise,
0 unverifiable.

## Method

- Read `requester_view.go`, `visibility.go`, `scope.go`, `filter.go` (`requesterRules`,
  `AllowedForViewer`), `ticket_access.go`, `ticket_view.go`, `ticket_scope.go`, `doors.go`,
  `routes.go` (`ticketRouter`), `handler_tickets.go` (get, replies, links, history, audit),
  `handler_guest.go` (guest read), `handler_admin_audit.go`, `admin/service.go`,
  `customfield/viewer_rules.go`, `capability/caps.go` and `capability/routes.go`.
- Rule 23 was tested on the routes with a probe test in a private copy of `backend/` (outside the
  worktree, deleted afterwards; nothing in the worktree was changed). One run. For each of the 28
  routes under `/api/v1/tickets/{id}` (every route `ticketRouter` registers there, the followers
  and reputation routes included), as the seeded requester (session) and as a staff member under
  scope enforcement (API key), with the identifier written four ways (UUID, UUID in capitals,
  tracking number, tracking number in lower case), the hidden ticket's status, body and content
  type were compared with a missing ticket's after putting the hidden identifier where the
  missing one is named: 224 pairs, 0 differences, every answer
  `404 {"error":{"code":"not_found","message":"not found: ticket <identifier>"}}`. The link
  target was compared the same way as the scoped staff member (POST with `related_to` and
  `duplicate_of`, and DELETE): equal.
- The same run read a requester's own ticket, the four staff-only GET routes on it, and eleven
  list queries.
- The checker was run: 0 errors, so every citation resolves. Each citation below was also read
  for whether it supports its sentence.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Staff and administrators unchanged; "for anyone else" the allowed and wrapper keys | Rule 1 | IMPRECISE (minor) | `FilterForViewer`: a viewer of kind Guest goes to `FilterForGuest`, a different list. Rule 27 gives that list | "For a guest, see Rule 27. For anyone else ..." |
| 2 | Allowed list has 13 keys, named | Rule 2 | TRUE | `requesterTicketKeys`: 5 + 2 + 3 + 2 + 1 = 13, the same names; the test's first literal set has the same 13 | |
| 3 | Never list has 12 keys, named; the test pins both as exact sets | Rule 3 | TRUE | `requesterNeverTicketKeys`: 3 + 3 + 2 + 2 + 1 + 1 = 12, the same names; `TestRequesterKeys_EveryTicketKeyIsClassified` ends with two `require.Equal` on sorted literal lists | |
| 4 | A key on neither list fails the test | Rule 4 | TRUE | same test, the loop over `jsonKeysOfType(Ticket)` | |
| 5 | `type_id` withheld without Types; `item_id` without Types or Items | Rule 5 | TRUE | `FilterForViewer`, the `hidden` map | |
| 6 | Seven wrapper keys; `links` is not one | Rule 6 | TRUE | `requesterWrapperKeys` | |
| 7 | Values not rewritten; `UseNumber` | Rule 7 | TRUE | `keepKeys` | |
| 8 | SLA, `can_reopen`, quarantine marker for staff and administrators only; others `"sla": null` | Rule 8 | TRUE | `ticketViews` returns before the lookups; probe: a requester's own ticket carries `"sla":null,"can_reopen":false` | |
| 9 | `requester` line built for staff and administrators only | Rule 9 | TRUE | `requesterFor` | |
| 10 | Reporter's name and email or the guest's; deleted account still named; unreadable is left out and logged | Rule 10 | TRUE | `requesterOf` uses `GetByIDAdmin`, warns and returns nil | |
| 11 | A requester sees only public replies | Rule 11 | TRUE | `VisibleReplies`, `RepliesFor`. The clause "the guest shape is used for the rest" names a shape the note never gives: see Gaps | |
| 12 | Requester reply keys `id`, `body`, `body_format`, `created_at`, `author_name`; never the id; "Unknown user" | Rule 12 | TRUE | `requesterReply`, `replyView`, `unknownAuthor` | |
| 13 | Eleven attachment keys; no `ticket_id`, no `reputation` | Rule 13 | TRUE | `requesterAttachmentKeys` has the 11; `Attachment` also has `storage_path` and `uploaded_by_guest` tagged `json:"-"` | |
| 14 | Four custom field keys; only held values; hidden-level values left out; no writes after creation | Rule 14 | TRUE | `valueViewOf`, `ValuesFor`, `RequireWrite` | |
| 15 | `LinksFor` gives none to non-staff; scoped staff need both ends | Rule 15 | TRUE | `LinksFor` | |
| 16 | `GET /tickets/{id}` has no replies; only MCP `get_ticket` adds the thread | Rule 16 | TRUE | REST `handleGetTicket` calls `TicketView(..., false)`; MCP calls it with `true` | |
| 17 | History and audit: "a requester gets 403 from the route, before the handler runs" | Rule 17 | IMPRECISE (minor) | True on a ticket the requester may open (probe: 403 `forbidden` "insufficient permissions"). The access gate is registered before the role group, so on any other ticket the answer is the 404 first | add "on a ticket they may open; any other ticket is the 404 of Rule 23 first" |
| 18 | Requester filter refusals are a 403 naming the parameter | Rule 18 | TRUE | `AllowedForViewer`; probe: "updated_after is not available to requesters" | |
| 19 | `unassigned` and `all` are 403 "only admins can use this scope"; other scopes give own tickets | Rule 19 | TRUE | `queueFor`, `availableQueueOpen`; probe: both 403 with those words, `my_groups`, `assigned_to_me` and `visible` answer 200 with the requester's own ticket | |
| 20 | Requester opens only a ticket they reported | Rule 20 | TRUE | `CanView`, Requester arm | |
| 21 | Scoped staff: reported, assigned, group, covered category or type; all when enforcement is off | Rule 21 | TRUE | `CanView`, Staff arm; `covers` | |
| 22 | No kind, unknown kind, anonymous and guest open nothing | Rule 22 | TRUE | `CanView` default arm | |
| 23 | A hidden ticket answers as a missing one, for the same identifier, on the whole subtree | Rule 23 | TRUE | probe: 224 pairs, 0 differences; `requireTicketAccess` is the first middleware of the `/{id}` route | |
| 24 | A link's target is checked too | Rule 24 | TRUE | `handleAddLink`, `handleRemoveLink`; probe as scoped staff: hidden and missing targets answer the same 404 | |
| 25 | The tracking-number form goes through the same gate | Rule 25 | TRUE | `ByIdentifier`; probe in both letter cases | |
| 26 | The list door sets the visibility mode from the viewer | Rule 26 | TRUE | `TicketVisibility`, `ListTickets` | |
| 27 | Guest keys and guest wrapper keys; 404 when guest submission is off | Rule 27 | TRUE | `guestTicketKeys`, `guestWrapperKeys`, `handleGuestGetTicket` | |
| 28 | `follow_up` for a requester, `has_follow_up` for a guest | Rule 28 | TRUE | `FollowUpRef` is `id` and `tracking_number`; the guest handler sends the boolean | |
| 29 | `reply_match` only from the public conversation | Rule 29 | TRUE | `ListTickets` sets `IncludeInternal = v.IsStaff()` | |
| 30 | "Requester" where the mask applies; unset or unrecognised reads as `everywhere` | Rule 30 | TRUE | `AuditMaskRequesterNames` (an unreadable row also reads as `everywhere`), `masksRequestersIn`, `auditActorName`. No migration seeds the key | |
| 31 | The timeline uses the ticket-log view; a deleted account is withheld in both | Rule 31 | TRUE | `maskStatusHistory`: "Deleted account" whatever the setting; a failed lookup masks every name | |
| 32 | "The audit feed's before and after values are shown to staff **only when** `staff_can_view_ticket_change_history` is on" | Rule 32 | **WRONG** | `handleListTicketAudit`: `if showDiff \|\| (showFollow && ticket.IsFollowAuditAction(e.Action))`. With `staff_can_view_follow_audit` on and change history off, a staff member receives `before` and `after` on every `followed` and `unfollowed` entry. DESIGN.md says the same: "A viewer who may see follow entries always gets their before and after (redacted like any diff), even without the change-history setting" | see Required fixes 1 |
| 33 | Another person's ticket is the missing-ticket 404 | Edge case 1 | TRUE | probe | |
| 34 | Covered category does not help a requester | Edge case 2 | TRUE | `CanView` Requester arm reads no scope. The item has no test and says so in prose; the conventions ask for a question callout under it | add the callout |
| 35 | Group membership does not widen the reporter rule | Edge case 3 | TRUE | same arm | |
| 36 | Own thread, public replies only | Edge case 4 | TRUE | `RepliesFor` | |
| 37 | `scope=unassigned` or `scope=all` is the 403 | Edge case 5 | TRUE | probe | |
| 38 | Six parameters refused with their names | Edge case 6 | TRUE, incomplete | probe confirmed `held_by` and `awaiting_reply`; the table refuses ten: see Gaps | |
| 39 | No Types level removes `type_id` and `item_id` | Edge case 7 | TRUE | `FilterForViewer` | |
| 40 | A ticket filed for a requester shows no requester line | Edge case 8 | TRUE | `requesterFor`, and the key is off the list | |
| 41 | "Unknown user" for an empty name; staff rows keep it | Edge case 9 | TRUE | `replyView`; staff get `VisibleReplies` as built | |
| 42 | A zero-value viewer loses three keys; the test checks only those | Edge case 10 | TRUE | `TestFilterForViewer_AnonymousFailsClosed` has exactly three `NotContains` | |
| 43 | `sla` is `null`, not absent | Edge case 11 | TRUE | probe | |
| 44 | `links` absent "even though the links query ran" | Edge case 12 | IMPRECISE (minor) | True for MCP `get_ticket` only, which is what the cited test covers. REST `GET /tickets/{id}` builds no thread and runs no links query; REST `GET /tickets/{id}/links` is 403 for a requester | say "over MCP `get_ticket`" |
| 45 | "An instance that turns it off shows requester names in the audit views to every staff member" | Security notes | **WRONG** | `ValidMaskRequesterNames` accepts `admin_log`, `ticket_log`, `everywhere` and nothing else; the settings handler refuses any other value (`invalid_audit_mask_requester_names`), and a stored value that is not one of the three reads as `everywhere`. No value unmasks both views. `admin_log` unmasks the ticket views; `ticket_log` unmasks the admin log, which is administrators only. "Every staff member" is also too wide: a ticket's feed is read only by staff who may open that ticket | see Required fixes 2 |
| 46 | `TestTicketNotFound_BodyMatchesAGenuinelyMissingTicket` pins the byte-identical answer "as a link target" | Tests that pin it | IMPRECISE | The third subtest posts to `/links` with `doAsUser`. Links are staff-only since 1.3.0, so both requests are refused by the role group with 403 `forbidden` (probe), and the two bodies are equal for that reason. The property is true for staff (probe) but this subtest does not pin it. `TestAddLink_ChecksTheTargetTicketToo` pins the status only | say what the subtest compares; report the weak subtest to the owner (code, not handbook) |
| 47 | Tracking number or UUID "in either letter case" | Concepts | TRUE | `CanonicalIdentifier`; probe | |
| 48 | Five viewer kinds; unknown role is a Requester | Concepts | TRUE | `KindOfRole`, `repliesRole` | |
| 49 | Nine operationIds and paths | REST table | TRUE | all nine found in `docs/api/openapi.yaml` on the stated path and method | |
| 50 | Capability names per route | REST table | TRUE | `capability/routes.go` rows; `caps.go` constants | |
| 51 | `get_ticket` adds replies, links and custom fields | MCP table | TRUE | `ticketThread`, `addThread` | |
| 52 | "Requester (name hidden)" on the history row | UI | TRUE | `TicketDetailPage.tsx`, `AuditFeed.tsx` | |
| 53 | `staff_can_view_follow_audit`: staff see follow entries when on | Configuration | TRUE | `showFollow` | |
| 54 | `guest_submission_enabled` off: guest read is 404 | Configuration | TRUE | `handleGuestGetTicket` | |
| 55 | Scope enforcement off: staff see every ticket | Configuration | TRUE | `TicketVisibility`. The key name is missing: see Gaps | |
| 56 | Never-list members named in the Security notes | Security notes | TRUE | Rule 3 | |
| 57 | Reputation verdict never sent; the free link is | Security notes | TRUE | `requesterNeverAttachmentKeys` | |
| 58 | A route added under `/tickets/{id}` cannot skip the gate | Security notes | TRUE | `r.Use(s.requireTicketAccess)` on the subtree | |
| 59 | Tracking numbers are sequential | Security notes | TRUE | `NextSeq` in `Service.create` | |
| 60 | The comment on `requesterRules` says `assignee_user_id` "is sent to requesters" | Open question | TRUE | the comment says so; the never list holds the key | |

## Gaps (what a rebuilder would have to guess)

1. **The guest reply shape.** A guest, and any viewer that is not staff and not a Requester,
   receives each reply as `id`, `body`, `body_format`, `created_at`, `from_you`, where `from_you`
   is true when the reply has no author. The note never states it (`guestReply`, `replyView`).
2. **The requester's reply never list**: `author_id`, `ticket_id`, `internal`, `notify_customer`
   (`requesterNeverReplyKeys`), held to the reply struct by a test, like the ticket lists.
3. **The full list of refused list parameters.** Ten: `reporter_id`, `requester`, `updated_after`,
   `updated_before`, `assignee_user_id`, `assignee_group_id`, `source_channel`, `sla`, `held_by`,
   `awaiting_reply`. The words are "<param> is not available to requesters". Also refused: a sort
   not marked for requesters ("sort by <key> is not available to requesters"), and `type_id` or
   `item_id` at a level the viewer does not see ("... is not available to this account").
4. **What each mask value means.** `everywhere` masks both views, `admin_log` masks the admin log
   only, `ticket_log` masks the ticket feed and the status timeline only. The masked entry keeps
   `actor_id` and carries `actor_masked` (feed) or `changed_by_masked` (timeline).
5. **The 404 body.** Status 404, code `not_found`, message "not found: ticket <identifier>", where
   the identifier is the UUID in lower case or the tracking number trimmed and in capitals. An
   identifier that is neither gets the same answer.
6. **Empty optional keys are absent.** A requester's ticket with no type, item, resolution or
   notes carries no `type_id`, `item_id`, `resolved_at` or `resolution_notes` key (probe).
7. **Staff see redacted diffs.** The before and after values of Rule 32 pass through
   `audit.Redact`.
8. **C1 and C4.** "custom field values" and "audit entries" are not table names. The scope
   enforcement key is `ticket_scope_enforced`; the Configuration section does not name it.
9. `AttachmentFor` and `ReplyFor` (the answers to an upload and to a reply) use the same lists and
   fail closed to an empty object or nil. Not stated.

## Diagram check

The sequence diagram matches the code: `RequireRole`, `RequireMFA`, `RequireResource`,
`BuildViewer` in that order on the router; `requireTicketAccess` first in the `/{id}` subtree;
`ByIdentifier` then `CanView`; `ticketViews`, `requesterFor`, the follow-up reference for a Closed
ticket; `FilterForViewer` last. No finding.

## Required fixes

1. Rule 32, old: "The audit feed's before and after values are shown to staff only when
   `staff_can_view_ticket_change_history` is on. Administrators always see them, and requesters
   never reach the feed."
   New: "The audit feed's before and after values are shown to staff when
   `staff_can_view_ticket_change_history` is on. A staff member who may see follow entries
   (`staff_can_view_follow_audit`) always gets the before and after of `followed` and
   `unfollowed` entries, whatever the change-history setting. Every value shown is redacted
   (`audit.Redact`). Administrators always see them, and requesters never reach the feed."
2. Security notes, old: "The requester-name mask defaults to on. An instance that turns it off
   shows requester names in the audit views to every staff member."
   New: "The requester-name mask defaults to `everywhere`. It cannot be switched off: the only
   other values are `admin_log` (mask the admin log only) and `ticket_log` (mask the ticket feed
   and status timeline only). Under `admin_log`, staff who may open a ticket read requester names
   in its feed and timeline."
3. Rule 1: except the guest (claim 1). Rule 17: add the own-ticket condition (claim 17).
   Edge case 12: say MCP (claim 44).
4. Tests that pin it: reword the `TestTicketNotFound_...` line (claim 46).
5. Add Gaps 1 to 5 to the note. Add the question callout under Edge case 2.

## What I could not check

- Rule 30's mask was read in the code and not exercised over HTTP.
- The MCP surface was read, not run: the probe covered REST only.
- The frontend test cited in the UI section was located by title and not run.
