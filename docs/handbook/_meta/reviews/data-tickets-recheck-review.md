---
title: "Review: data-tickets (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-tickets (recheck)

Second-pass accuracy review of [[data-tickets]] at the pinned commit, after the fixes for the first
review ([[data-tickets-review]]). Zero-tolerance area (data model).

## Summary verdict

**FAIL**, on one WRONG sentence, in the second Open question: "The `erd-overview` note says the
reference is cleared; that statement is wrong for these rows." [[erd-overview]] says the opposite,
and says what this note says: the hard delete of such a reporter fails on the CHECK. The sentence
is about the handbook, not about the system, and deleting it fixes the note. The first review
graded a stale statement about a sibling note as WRONG in [[data-catalogue-and-groups]]; this one
is graded the same way.

No claim about the schema or the code is wrong. All seven required fixes of the first review are in
place and true, including the completed status diagram, which was re-checked edge by edge. The 62
column rows, the 26 indexes, the constraints, the trigger and the sequence match the catalogue.

Counts: 118 claims checked (62 column rows, 14 rules, 6 edge cases, 14 diagram edges,
22 others), 1 wrong, 0 imprecise, 0 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. The eight column tables were compared by script with the catalogue (62 rows; the only
difference reported was the generated column, whose expression the note gives correctly).
Indexes, CHECKs and the sequence read from the catalogue. 30 cited lines opened. Probes run in a
rolled-back transaction. `applyStatusTimestamps`, `CanTransitionStatus`, the reopen gate callers,
`dropAssigneeFollow`, `CanFollow`, `SaveStatus`, `handleUpdateStatus` and the caps read.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 3: "16 besides the key" (WRONG) | 15 | "15 besides the key", 15 names listed | yes: `pg_indexes` has 16 on `tickets` with `tickets_pkey`; the 15 names and definitions match |
| 21: status diagram captioned as complete and was not | add the edges or change the caption | 13 edges plus the creation edge; the caption states the rules | yes, see Diagram check |
| 16: rule 9 labelled Database | Application | relabelled | yes |
| 17: rule 12 "through the service" | split service and handler | done, cites `Server.handleUpdateStatus` | yes: `SaveStatus` refuses the rename (`service.go:3222`); the handler answers 403 "system statuses cannot be deactivated" (`handler_admin_statuses.go:141`) |
| 18: rule 3 citation | line 111 | cites `000001:111` | yes: `tracking_number TEXT NOT NULL UNIQUE` |
| 19: caps in characters | bytes | "500-byte", "50,000-byte", "counted with `len()`" | yes: `MaxSubjectLength = 500`, `MaxDescriptionLength = 50_000`, `MaxReplyLength = MaxDescriptionLength`; `len(in.Subject)`, `len(in.Description)`, `len(body)` |
| 20: edge case 5 wording | a delete | reworded | yes: probe, `DELETE FROM statuses` fails on `tickets_status_id_fkey` |
| 22: timestamp rule incomplete | add both arms | added | yes: `applyStatusTimestamps` lines 1079 to 1102 |
| 14: `000064` guest comparison | "without regard to case" | added | yes: `lower(parent.guest_email) = lower(child.guest_email)` |
| Gaps: seed colours, `search_vector` expression, delete handler, checklist | add | all added | yes: the five colours match `000001` lines 97 to 101; the expression matches `pg_get_expr` |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | "The `erd-overview` note says the reference is cleared; that statement is wrong for these rows." | Open questions, 2 | **WRONG** (stale) | [[erd-overview]], under "A ticket and what it points at": "A user cannot be hard-deleted while they are the reporter of a ticket with no guest email ... the reporter-or-guest CHECK refuses the cleared value, so the delete fails". Its Security notes repeat it. The first review of that note recorded the same text as TRUE | delete the sentence |
| 2 | 62 column rows: type, null, default, migration | eight tables | TRUE (62 of 62) | script diff; column counts 28, 9, 6, 6, 4, 3, 4, 2 |
| 3 | Index lists of the eight tables | each table | TRUE | `pg_indexes`: 16, 2, 2, 2, 1, 2, 3, 1 |
| 4 | `ticket_seq`: bigint, increment 1, no cycle, cache 1, start 1 | ticket_seq | TRUE | `pg_sequences` |
| 5 | `ticket_links` CHECKs and no primary key | ticket_links | TRUE | `ticket_links_link_type_check`, `ticket_links_no_self_link` |
| 6 | `UpdateTicket` columns; it does not touch `category_id` | tickets, Writers | TRUE | `tickets.sql` lines 35 to 41; `UpdateTicketCTI` sets the category |
| 7 | `DeleteStatus` filters on `kind = 'custom'` | Rule 13 | TRUE | `statuses.sql:14` |
| 8 | `LoadSystemStatuses` reads by name and does not check the kind | statuses | TRUE | function read |
| 9 | A new status gets kind `custom` in the handler | statuses | TRUE | `handleCreateStatus`: `Kind: ticket.StatusKindCustom` |
| 10 | A move into an inactive status is refused unless the ticket already holds it | Flows caption | TRUE | `updateStatusInTx`: `!newStatus.Active && t.StatusID != newStatusID` returns `ErrStatusInactive` |
| 11 | `dropAssigneeFollow` removes the follow of the person a ticket was taken from | ticket_followers | TRUE | `followers.go` lines 194 to 216 |
| 12 | A follower must be an assignable user | ticket_followers | TRUE | `CanFollow` returns `IsAssignableUser` |
| 13 | A second soft delete of a tag keeps the first `deleted_at` | tags | TRUE | `SoftDeleteTag`: `COALESCE(deleted_at, now())` |
| 14 | The reply trigger and the fill that does not fire it | ticket_replies | TRUE | `000062` lines 36 to 46; the fill updates `body_tsv` only |
| 15 | Probes stated in the note: an item of another type is accepted; a reverse link is consistent with a directional key | Edge cases 2 and 4 | TRUE | probe: the ticket insert with an item of another type succeeded; `ticket_links_unique` is `(source, target, link_type)` |
| 16 | The query names in the eight "Queries" lines | Queries lines | TRUE | each name looked up by script and found in the file named |
| 17 | The cited tests | Rules, Tests | TRUE by name | every `(test: ...)` citation exists |

## Gaps

- Rule 10 and the `tickets` "Enforced only by the application" line name `CTIIsCoherent` "before
  the insert". The same check also runs on reclassification (`ticket.Service.ValidateCTI`). The
  sentence is not wrong, because it does not say "only", but a rebuilder should be told. (The
  sibling note [[data-catalogue-and-groups]] does say "only", and fails for it.)

## Diagram check

- **erDiagram**: 17 lines, every edge and action matches `pg_constraint`; `users` to `tickets`
  folds the two columns into one line and says so.
- **stateDiagram (Flows)**: now complete for the four groups it draws. Checked against the code:
  `CanTransitionStatus` refuses role `user` and lets only an administrator set Closed;
  `updateStatusInTx` has no rule on the status a ticket comes from except the gate on leaving
  Closed (`forceReopenGate` at `service.go:1241`) and the inactive-target refusal; `resolveInTx`
  (line 2300) and `Reopen` (line 2748) ask the same gate; `handleCloseTicket` requires the
  `TicketClose` capability. Every edge drawn is a real move and no allowed move between the four
  groups is missing. "Closed is terminal" in "Tests that pin it" is the default
  (`closed_reopen_policy` off), which the test file's own comment says.

## Required fixes

1. Open questions, second question. Delete: "The `erd-overview` note says the reference is cleared;
   that statement is wrong for these rows." The question that remains ("Which is intended?") is
   real and matches the open question in [[erd-overview]].
2. Optional: rule 10, add "and again on a reclassification (`Service.ValidateCTI`)".

## What I could not check

- The summary of `000028` was read against its header and the cited line, not executed against
  seeded data.
- The author's `MixedCase` tag probe and reply `UPDATE` probe were not re-run; both follow from the
  absence of a CHECK and of a trigger on those statements, which the catalogue shows.
- No Go test was run.
