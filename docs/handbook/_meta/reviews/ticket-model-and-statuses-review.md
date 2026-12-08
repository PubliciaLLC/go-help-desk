---
title: "Review: ticket-model-and-statuses"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ticket-model-and-statuses

Accuracy review of [[ticket-model-and-statuses]] at the pinned commit. Treated as zero
tolerance (business logic).

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Five IMPRECISE claims, one of which (rule 10) leaves out
an exception that an existing test pins, so a rebuild from the note alone would fail that test.
Five of 45 is just over one in ten; all five are one-sentence fixes.

Counts: 45 claims checked (39 rules, 2 diagrams, 4 interface rows and codes), 0 wrong,
5 imprecise, 1 unverifiable.

Method: read `create`, `ValidateCreate`, `validateClassification`, `CheckFreeText`,
`checkPhoneHasFiler`, `GenerateTrackingNumber`, `ValidateTrackingPrefix`,
`admin.Service.TicketPrefix`, `ChannelFor`, `ShapeCreate` (the priority part), `ShapeReply`,
`addReply`, `assignInTx`, `checkAssignable`, `changePriorityLocked`, `ValidatePatch`,
`LoadSystemStatuses`, `AddStatus`, `SaveStatus`, `RemoveStatus`, `StatusesWithCounts`, the
three status handlers, the status routes, `queries/statuses.sql`, `queries/tickets.sql` at
the cited lines, the 000001 seed and the 000062 trigger.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Subject trimmed before the test and before storing | TRUE | `create`: `strings.TrimSpace(in.Subject) == ""`, stored `strings.TrimSpace(in.Subject)` | none |
| 2 | 500 bytes by `len()`, message says "characters" | TRUE | `MaxSubjectLength = 500`; "subject must be %d characters or fewer" | none |
| 3 | 50,000 bytes, message says "bytes" | TRUE | `MaxDescriptionLength = 50_000` | none |
| 4 | Description stored as sent, not required | TRUE | `create` | none |
| 5 | UTF-8 and no NUL on four fields | TRUE | `checkCreateText` | none |
| 7 | Reporter user or non-empty guest email | TRUE | `create` | none |
| 9 | Empty priority becomes `medium`; anything else invalid is refused | TRUE | `create` | none |
| 10 | "A priority sent by a requester is dropped and reported as a warning" | **IMPRECISE** | `ShapeCreate` drops it always, but warns only when the trimmed value is not empty and not `medium` in any letter case. `TestShapeCreate` has the case "requester priority medium is what is applied: no warning" | Add: "A requester who sends `medium` (any letter case) gets no warning." |
| 11 | Priority change refused on Resolved or Closed, 409 `ticket_closed` | TRUE | `changePriorityLocked` (`CanChangePriority`, then `isFinished`) | none |
| 12 | Year "at the moment the number is drawn" | **IMPRECISE** | `now := time.Now()` is taken before the transaction, and `now.Year()` is used when the number is drawn; a retried transaction reuses it. Six-digit padding and local time are right | "the year of the server's local clock when the create began (read once, before the transaction)" |
| 13 | Prefix `^[A-Z0-9]{1,8}$`, 400 `invalid_ticket_prefix`, fallback `GHD` | TRUE | `trackingPrefixPattern`, `TicketPrefix`, `GenerateTrackingNumber` | none |
| 15 | Number drawn in the transaction after the refusing checks | TRUE | `st.NextSeq` inside `InTx`, after the locked follow-up check | none |
| 16, 17 | Five channels; entry point decides | TRUE | `ChannelFor` switch (MCP, guest, machine, web) | none |
| 18 | Only `phone`, only from a browser session on behalf; all else 400 | TRUE | `ChannelFor`: MCP refused, machine refused, guest or any other value refused, `!onBehalf` refused | none |
| 19 | `phone` with no filer is a validation error | TRUE | `checkPhoneHasFiler` | none |
| 20 | Follow-up records its own channel | TRUE | `CreateFollowUp` passes `channel` | none |
| 22 | Assign gate is `ticket.assign`, by `ValidatePatch` and the MCP tool map | TRUE | `ValidatePatch`; `ToolCaps["assign_ticket"] = TicketAssign` | none |
| 24 | Assignee must exist, not deleted, not disabled, staff or admin, not a service account; share lock; in the assignment transaction | TRUE for the rule; **IMPRECISE** for the test citation | queries/tickets.sql:106 `IsAssignableUser ... FOR SHARE`; `assignInTx` calls `checkAssignable`. The cited `TestValidatePatch_AuthBeforeValidation` pins the order of authorisation and validation, not who is assignable | Cite a test that pins the assignee rule, or say none is cited |
| 25 | Any existing group qualifies | TRUE | queries/tickets.sql:133 `IsAssignableGroup` | none |
| 26 | Both fields set from the request; a user with no group clears the group | TRUE | `assignInTx` assigns both pointers | none |
| 27 | Audit `assigned` or `unassigned` | TRUE | `assignInTx` | none |
| 29 | System statuses found by name; start-up fails when one is missing; kind not checked | TRUE | `LoadSystemStatuses`; queries/statuses.sql:7 | none |
| 30 | Five seeded rows, sort orders and colours | TRUE | 000001:96 to 101 | none |
| 31 | Pending found by name | TRUE | `applyStatusTimestamps`: `newStatus.Name == StatusNamePending` | none |
| 32 | Custom status created active, kind custom, name trimmed, unique | TRUE for the behaviour; **IMPRECISE** for the citation | `AddStatus` trims and sets `Active`; it does not set the kind. `handleCreateStatus` sets `Kind: ticket.StatusKindCustom`. A caller of `AddStatus` that leaves the kind empty would hit the CHECK | Cite `Server.handleCreateStatus` for the kind, and say the service does not set it |
| 33 | Colour stored as sent; empty stored as `''` | TRUE | `handleCreateStatus`, `CreateStatus` insert names the column | none |
| 35 | Deactivating a system status is refused in the handler before the save, so the combined request gets the deactivation message | TRUE | `handleUpdateStatus` | none |
| 36 | Colour and sort order of a system status can change | TRUE | `SaveStatus` refuses only a changed name | none |
| 37 | Retired status takes no new ticket, 409 `status_inactive`; holders may stay and leave | TRUE | `updateStatusInTx` | none |
| 38 | Delete only with no ticket and no history row; 409 `status_in_use` | TRUE | `RemoveStatus`; `handleError` | none |
| 40 | System status cannot be deleted | TRUE | `RemoveStatus` | none |
| 41 | "the status routes refuse machine credentials" | **IMPRECISE** | Only POST, PATCH and DELETE carry `DenyMachineCredentials`; `GET /admin/statuses` is open to a key with `settings:read` | "the status write routes refuse machine credentials; the list needs `settings:read`" |
| 43 | Counts per caller: admin all, staff assigned, requester reported, others refused | TRUE | `StatusesWithCounts` | none |
| 44 | No query updates or deletes a reply; the trigger touches `body_tsv` only | TRUE | queries/tickets.sql:187 and 194; 000062:44; no `UPDATE ticket_replies` or `DELETE FROM ticket_replies` in `queries/` | none |
| 45 | Reply body rules and `body_too_long` | TRUE | `addReply`; `handleError` | none |
| 47, 48 | Internal note never mailed; `notify_customer` warning | TRUE | `ShapeReply`; `addReply` clears `reporterEmail` | none |
| 50 | Guest reply has no author | TRUE | `AddGuestReply` actor has a nil user id | none |
| Flow 1 | Order of checks in a create | TRUE from `create` onward | matches `create` line by line | The `ShapeCreate` box was not checked: UNVERIFIABLE |
| Flow 2 | Status row state diagram | TRUE | `AddStatus`, `SaveStatus`, `RemoveStatus` | none |
| REST | Status writes are session only; error codes list | TRUE | routes; `handleError` | none |

Rules 6, 8, 14, 21, 23, 28, 34, 39, 42, 46, 49, 51 and 52 were not sampled.

## Citation check

Two citations do not support their sentence: rule 24 (test) and rule 32 (the kind). Both are
in the table.

## Gaps

1. Rule 10's exception for `medium`.
2. `ValidateCreate` exists as the early, non-writing form of the same checks (without the
   reporter and phone checks); the note's flow shows only `create`. A rebuilder of the create
   door needs it; if [[ticket-submission-by-role]] covers it, link there.
3. The create also ends with `AttachPolicy` after the commit (non-fatal). Not stated here; it
   may belong to [[sla-tracking]], but the flow diagram stops at the insert.
4. A follow-up is exempt from the archived-pick check in `validateClassification`; rule 8 says
   "each must be active when it is filed" without the exception.

## Diagram check

Both diagrams match the code as far as checked (see Flow 1 and Flow 2 above).

## Required fixes

1. Rule 10: add the `medium` exception.
2. Rule 12: say when the year is read.
3. Rule 24: fix the test citation.
4. Rule 32: cite the handler for the kind.
5. Rule 41: "write routes".
6. Rule 8: add "a follow-up copies its classification and is not held to the active rule
   (staff), see [[follow-ups-and-linked-tickets]]".

## Could not check

- The field table's wire names and `json:"-"` tags against the `Ticket` struct (not opened).
- `ShapeCreate`'s own order of checks.
- The tests named under "Tests that pin it" were not run.
