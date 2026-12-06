---
title: "Review: data-tickets"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-tickets

Accuracy review of [[data-tickets]] at the pinned commit. Zero-tolerance area (data model).

## Summary verdict

**FAIL.** One WRONG claim (the index count on `tickets`) and one material IMPRECISE claim (the
status diagram is captioned as the full set of moves and is not). Every column table, every
constraint, every foreign key, the trigger and the sequence match the database. The two failures
are small to fix; the note is otherwise sound.

Counts: 30 claims checked, 1 wrong, 6 imprecise, 0 unverifiable.

Method: scratch database built from all 75 up files with `psql -1 -v ON_ERROR_STOP=1`; columns
read from `pg_attribute` and `pg_attrdef`, constraints from `pg_constraint`, indexes from
`pg_indexes`, triggers from `pg_trigger`, the sequence from `pg_sequences`, the seed from
`statuses`. Code read in `backend/internal/domain/ticket/service.go`, `ticket.go`, `followers.go`,
`backend/internal/domain/tag/service.go`, `backend/internal/database/ticketstore/ticketstore.go`,
`backend/internal/database/replyindex/replyindex.go`, the query files and the cited migrations.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `tickets` has 28 columns, `ticket_replies` 9 with a gap at position 4, history 6, statuses 6, links 4, followers 3, tags 4, ticket_tags 2 | Data | TRUE | `pg_attribute`: counts match; `ticket_replies` attnum 4 is dropped | none |
| 2 | Every row of the `tickets` column table (type, null, default, since) | tickets | TRUE | catalogue matches all 28 rows; `search_vector` is generated stored, weights A and B, `english` | none |
| 3 | "Indexes (16 besides the key)" on `tickets` | tickets, Indexes | **WRONG** | `pg_indexes` has 16 indexes including `tickets_pkey`, so 15 besides the key. The note itself lists 15 names | "16 besides the key" becomes "15 besides the key" |
| 4 | The 15 index names, their columns and their partial predicates | tickets, Indexes | TRUE | every `indexdef` matches, including `tickets_done_at_idx` on `COALESCE(resolved_at, closed_at)` and the three trigram GIN indexes | none |
| 5 | Seven CHECK constraints on `tickets`, by name | tickets, CHECK | TRUE | `pg_constraint` lists exactly those seven | none |
| 6 | Foreign keys of `tickets`, with RESTRICT, SET NULL, and the composite with NO ACTION | tickets, Foreign keys | TRUE | `tickets_type_category_fk` has no ON DELETE clause; the others as stated | none |
| 7 | The trigger: `BEFORE INSERT OR UPDATE OF body`, `left(NEW.body, 50000)`, `english`; it is the only trigger in the schema | ticket_replies, Rules 7 | TRUE | `pg_trigger` has one non-internal trigger; `prosrc` matches | none |
| 8 | The fill does not fire the trigger because its UPDATE does not name `body` | ticket_replies, Trigger | TRUE | `replyindex.go` updates `SET body_tsv = ...` only | none |
| 9 | `ticket_seq`: bigint, start 1, increment 1, no cycle, cache 1 | ticket_seq | TRUE | `pg_sequences` | none |
| 10 | The number is taken inside the create transaction, after the classification checks | ticket_seq | TRUE | `service.go#Service.create`: `st.NextSeq` is called inside `s.atomic.InTx` | none |
| 11 | Five seeded statuses with kind and sort order; ids not fixed | statuses | TRUE | `select name, kind, sort_order from statuses` gives New 1, In Progress 2, Pending 3, Resolved 98, Closed 99 | none (see gap 1) |
| 12 | `ticket_status_history`: three foreign keys with NO ACTION, one with CASCADE | history | TRUE | `pg_constraint` | none |
| 13 | `ticket_links`: no primary key; unique key on (source, target, type); no self link; reverse pair accepted | ticket_links, Edge cases 3 to 4 | TRUE | `pg_constraint` shows `u` and two `c` rows and no `p` row; the unique key is directional | none |
| 14 | `000064` backfills `follow_up` where both tickets have the same reporter or the same guest email | ticket_links | TRUE, slightly loose | the guest comparison is `lower(parent.guest_email) = lower(child.guest_email)` | add "compared without regard to case" |
| 15 | `tags_name_idx` from `000004` is dropped by `000021`; `tags_active_idx` is partial | tags | TRUE | `pg_indexes` has `tags_pkey`, `tags_name_key`, `tags_active_idx` only | none |
| 16 | Rule 9 is labelled *Database* and says the status timestamps "are kept consistent by the application only" | Rules 9 | IMPRECISE | the sentence is true, the label contradicts it | relabel rule 9 *Application* |
| 17 | Rule 12: a system status "cannot be renamed, deactivated or deleted through the service" | Rules 12 | IMPRECISE | `Service.SaveStatus` refuses only the rename. The deactivation refusal is in `handler_admin_statuses.go#Server.handleUpdateStatus` (403 "system statuses cannot be deactivated"). The note says so itself under `statuses` | "through the service" becomes "by the application: rename and delete in the service, deactivation in the HTTP handler"; cite `Server.handleUpdateStatus` |
| 18 | Rule 3 (unique tracking number) cites `000001_init.up.sql:110` | Rules 3 | IMPRECISE (citation) | line 110 is `id UUID PRIMARY KEY`; the tracking number is line 111 | cite line 111 |
| 19 | "500-character cap" on the subject, "50,000-character cap" on the description and on a reply body | tickets and ticket_replies tables, "Enforced only by the application" | IMPRECISE | the caps are `len(...)`, bytes: `len(in.Subject) > MaxSubjectLength`, `len(in.Description) > MaxDescriptionLength`, `len(body) > MaxReplyLength`; the constant's comment says "in bytes of the stored text". The trigger's `left(..., 50000)` is in characters. The two units differ | say 500 bytes and 50,000 bytes for the application caps, and keep "characters" for the trigger |
| 20 | Edge case 5: "A status change that empties a status still held by a ticket is refused by the foreign key" | Edge cases 5 | IMPRECISE (wording) | what the cited line refuses is a DELETE of a status that a ticket still holds | "Deleting a status that a ticket still holds is refused by `tickets_status_id_fkey` (RESTRICT)" |
| 21 | Status diagram and its caption "the status moves the code allows" | Flows | IMPRECISE, material | see Diagram check | see Required fixes |
| 22 | `applyStatusTimestamps`: `resolved_at` stamped on entry to Resolved, kept on a re-resolve from Resolved, cleared on an open status; `closed_at` stamped on Closed, cleared on open | tickets, Lifecycle | TRUE, incomplete | the Resolved arm also sets `ClosedAt = nil`, and the Closed arm leaves `ResolvedAt` alone | add both |
| 23 | Closed is terminal unless `closed_reopen_policy` lets the role | Flows caption | TRUE | `updateStatusInTx`, `resolveInTx` and `Reopen` all call `forceReopenGate` on a Closed row; `CanForceReopen` is false for anything but `admin` and `staff_admin` | none |
| 24 | Every status door writes a history row and an audit entry in one transaction | Events and audit, history Writers | TRUE | create, `updateStatusInTx`, `resolveInTx`, `close`, `Reopen` and the reply reopen each call `CreateStatusHistoryEntry` and `au.Create` inside `InTx` | none |
| 25 | `close` skips a ticket already Closed, so no duplicate row | history | TRUE | `alreadyClosed` branch in `Service.close` | none |
| 26 | Reply append-only: no query or store method updates or deletes a reply body | Rules 11 | TRUE | `queries/tickets.sql` has `CreateReply` and `ListReplies` only; the only UPDATE of `ticket_replies` in the tree is the `body_tsv` fill | none |
| 27 | `UpdateTicket` writes the listed columns and not `category_id`, reporter, guest fields, format or channel | tickets, Writers | TRUE | `queries/tickets.sql:35` SET list | none |
| 28 | `DeleteStatus` filters on `kind = 'custom'`; the foreign keys are the backstop | Rules 13 | TRUE | `queries/statuses.sql:13`; `RemoveStatus` counts tickets and history first | none |
| 29 | `tag.Service.Resolve` lower-cases and trims; a deleted tag is `ErrDeleted`; `SoftDeleteTag` keeps the first `deleted_at` | tags | TRUE | `tag/service.go#Service.Resolve`; `queries/tags.sql:16` uses `COALESCE(deleted_at, now())` | none |
| 30 | Followers: own row for Follow and Unfollow; staff or admin for another person's; follower must be assignable; removed on reassignment and on user deletion | ticket_followers | TRUE | `followers.go#Service.setFollowing`, `dropAssigneeFollow` called from `assignInTx` and `UnassignForUser` | none |

## Diagram check

- **erDiagram**: matches `pg_constraint` for every edge and every ON DELETE action. Pass.
- **stateDiagram (Flows)**: every edge drawn is a real move. The set is not complete, and the
  caption says it is ("the status moves the code allows"). `updateStatusInTx` has no rule on the
  status a ticket comes from, except the gate on leaving Closed and the refusal of an inactive
  target; `CanTransitionStatus` looks only at the target and the role. Moves the code allows and the
  diagram does not show:
  - New to Resolved (`Service.Resolve`, or a status change) and New to Closed (admin).
  - Resolved to Open by a staff or admin status change. The diagram labels this edge "requester
    reply inside the reopen window" only. `isReopen` treats both doors as a reopen.
  - Closed to Resolved, when the policy allows it (`resolveInTx` asks `forceReopenGate`). The
    diagram shows only Closed to Open.
  - Open or Resolved back to New (New is an ordinary target for staff).
  A rebuilder who builds the diagram as a transition table would refuse moves the tests expect.

## Gaps a rebuilder would have to guess

1. The seeded status colours. The seed sets them: New `#6366f1`, In Progress `#f59e0b`, Pending
   `#8b5cf6`, Resolved `#10b981`, Closed `#6b7280`. The note gives only the column default.
2. The exact generated expression of `search_vector`: both inputs are wrapped in `COALESCE(x, '')`.
3. The `Writers and queries` line for `statuses` names the create and update handlers and not the
   delete handler.
4. The rebuild checklist has six of seven boxes unticked although the note holds the content. The
   author should tick them or say what is missing.

## Open questions in the note

All three are real. The reverse-direction link (probe-consistent with the directional unique key),
the SET NULL on `reporter_user_id` against `ticket_reporter_or_guest`, and NO ACTION on the history
foreign keys are all as the catalogue shows.

## Required fixes

1. `tickets`, Indexes: "(16 besides the key)" becomes "(15 besides the key)".
2. Flows: either add the missing edges, or change the caption from "the status moves the code
   allows" to say that staff and admin may move a ticket from any status to any active status, that
   only an admin may set Closed, that leaving Closed needs `closed_reopen_policy`, and that the
   diagram shows the usual path only.
3. Rule 9: relabel *Application*.
4. Rule 12: move the deactivation refusal to the handler and cite it.
5. Rule 3: cite line 111.
6. Subject, description and reply caps: bytes, not characters.
7. Edge case 5: reword as a delete.

## What I could not check

- I did not re-run the author's probes that are stated as done (the `MixedCase` tag insert, the
  reply `UPDATE`, the reverse link insert). Each follows from the catalogue, which I did read.
- The summary of `000028` (resolution timestamp repair) was read against the file's comments and
  the cited lines only, not executed against seeded data.
- No Go test was run for this note.
