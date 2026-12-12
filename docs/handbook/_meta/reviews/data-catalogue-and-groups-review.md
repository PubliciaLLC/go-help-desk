---
title: "Review: data-catalogue-and-groups"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-catalogue-and-groups

Accuracy review of [[data-catalogue-and-groups]] at the pinned commit. Zero-tolerance area (data
model).

## Summary verdict

**FAIL**, on two WRONG statements. Both are about the handbook and the tests, not about the
schema, and both are one-line fixes.

1. Under edge case 7: "No test pins edge case 7 for categories." A test pins it:
   `TestAdminCTI_DeleteCategory_BlockedBySLARecord`.
2. Under edge case 2: "Schema-conventions edge case 2 says this case is refused by
   `group_scopes_unique`." It no longer does. [[schema-conventions]] was corrected and now says
   the second insert writes nothing and reports no error.

Every schema fact is right: the six column tables (25 columns), all indexes, all foreign keys with
their actions, the three CHECKs, the twelve schema rules. Rule 6 (a type cannot move category
while referenced) was re-probed and holds.

Counts: 71 claims checked (25 column rows, 12 rules, 7 application rules, 10 edge cases,
17 others), 2 wrong, 1 imprecise, 2 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files on PostgreSQL 16.16, then
dropped. Column tables compared by script with the catalogue. Deletes and the type move were
probed in rolled-back transactions. Every cited migration and query line opened.
`categorystore.Store.DeleteCategory`, `groups.sql`, `categories.sql` read.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Column tables: `categories` 5, `types` 6, `items` 6, `groups` 3, `group_members` 2, `group_scopes` 3 | six H2s | TRUE | script: no difference in type, null, default; `description` since `000069` | none |
| 2 | Diagram: eleven edges with actions and cardinality | Data | TRUE | `pg_constraint`; `tickets.type_id`, `item_id`, `assignee_group_id` and `group_scopes.type_id` are nullable, the others NOT NULL | none |
| 3 | `categories` has only its primary key; names are not unique | categories | TRUE | `pg_indexes`; probe: two categories with the same name inserted | none |
| 4 | `types_category_id_id_key` unique on `(category_id, id)`, added by `000013` | types | TRUE | `000013` line 14 | none |
| 5 | The three composite keys have no ON DELETE clause and are NO ACTION | types | TRUE | `confdeltype = 'a'` on all three | none |
| 6 | `items` has no index on `type_id` | items | TRUE | `items_pkey` only | none |
| 7 | `groups_name_key` unique on `name`; compared exactly as written | groups, rule 7 | TRUE | probe: `G` and `g` both inserted | none |
| 8 | `group_members` primary key `(group_id, user_id)`; `group_members_user_id_idx` from `000021`; the comment says 105 ms per page | group_members | TRUE | `000021` lines 35 and 36 | none |
| 9 | `group_scopes` has no primary key; `group_scopes_unique` with the COALESCE; no index leads with `category_id` or `type_id` | group_scopes | TRUE | catalogue | none |
| 10 | The query lists of the six tables | each H2 | TRUE | every name is a `-- name:` header in `categories.sql`, `groups.sql`, `tickets.sql` (`CTIIsCoherent` 57, `ArchivedCTINode` 80, `LockGroup` 158, `UnassignTicketsForGroup` 166, `ListStaffScopeRows` 254) or `setup.sql` | none |
| 11 | Rule 1: 500-character CHECK on the three descriptions | Rules | TRUE | `000069` lines 19 to 24; both tests exist | none |
| 12 | Rule 2: both parent keys are NOT NULL | Rules | TRUE | catalogue | none |
| 13 | Rule 3: a category delete removes types, items, group scopes, canned responses and SLA policies in the same statement | Rules | TRUE | probe: all five counts go to zero in one `DELETE FROM categories` | none |
| 14 | Rule 4: a node a ticket names cannot be deleted | Rules | TRUE | three RESTRICT keys | none |
| 15 | Rule 5: the composite keys refuse a type of another category, only when the type is set | Rules | TRUE | probe: `tickets_type_category_fk` refused the pair; both tests exist | none |
| 16 | Rule 6: a type cannot move category while a ticket, scope or canned response names it | Rules | TRUE | probe: `UPDATE types SET category_id` fails on `group_scopes_type_category_fk` | none |
| 17 | Rules 8 to 10 | Rules | TRUE | primary key; unique index (probe: second whole-category row refused); no item column | none |
| 18 | Rule 11: deleting a group cascades memberships and scopes and clears `assignee_group_id` | Rules | TRUE | probe | none |
| 19 | Rule 12: no constraint ties a child to an active parent | Rules | TRUE | no CHECK or trigger on `active` | none |
| 20 | Rule C: a category delete is refused while tickets or SLA records exist; the store counts both first; a foreign key violation in the gap maps to the same refusal | Application rules | TRUE | `categorystore.go` lines 107 to 131: `CountTicketsByCategory`, `CountSLARecordsByCategory`, `isForeignKeyViolation` then `blocker(err)` | none |
| 21 | Rule D: item-to-type is checked at ticket creation only | Application rules | TRUE for the schema half | probe: a ticket took an item of another type; `CTIIsCoherent` is at `tickets.sql:57`. "Only at creation" was not traced through every update path | none |
| 22 | Edge cases 1 and 2: a repeated member and a repeated scope succeed and write nothing | Edge cases | TRUE | `groups.sql` lines 17 and 48 to 49: `ON CONFLICT DO NOTHING` | none |
| 23 | Question under edge case 2: "Schema-conventions edge case 2 says this case is refused by `group_scopes_unique`. ... the test that note cites (`TestGroupStore_ScopeTypeCategoryMismatch`) covers a type under the wrong category." | Edge cases | **WRONG** (stale) | [[schema-conventions]] edge case 2 now reads "the second insert writes nothing and reports no error ... No test pins this" and cites `groups.sql:47`, not that test | see Required fixes |
| 24 | `RemoveGroupScope` matches a NULL type only when the request sends no type | group_scopes | TRUE | `type_id = $3 OR (type_id IS NULL AND $3::uuid IS NULL)` | none |
| 25 | Edge cases 3 to 6 and 8: the tests named exist | Edge cases | TRUE | each name found in the file cited | none |
| 26 | Edge case 7: a category with an SLA record under one of its policies is refused and the answer counts the records | Edge cases | TRUE | `DeleteCategory`: "it is used by %d ticket(s) and %d SLA record(s)" | none |
| 27 | "No test pins edge case 7 for categories." | Edge cases | **WRONG** | `backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord` creates a per-category policy and a ticket, moves the ticket out so only the SLA record is left, deletes the category and requires 409 `category_in_use`. `#TestAdminCTI_InUseMessageCarriesTheCount` is next to it | see Required fixes |
| 28 | A rename that collides answers `group_name_taken` | groups | TRUE | `respond.go` line 379, 409 | none |
| 29 | Group delete goes through `ticket.Service.DeleteGroup`, locks the row, unassigns and audits every ticket, open and closed | groups, edge case 4 | TRUE by the cited tests and query names | `LockGroup`, `UnassignTicketsForGroup` exist; the service body was not read | none |
| 30 | The admin update handlers ignore `category_id` and `type_id` in the body | types, items, rule E | UNVERIFIABLE here | handlers not read | none |
| 31 | Rule G: creating or renaming nodes and groups, and member and scope changes, write no audit entry | Application rules | UNVERIFIABLE here | not traced through every handler | none |
| 32 | `types` lifecycle: "Deleting it cascades to its items, its group scopes and its canned responses" | types | TRUE | probe: `DELETE FROM types` removed the item, the type-level scope and the canned response; the whole-category scope stayed | none |
| 33 | `categories` "Referenced by" cites `000001:197` and `000012:9` | categories | IMPRECISE (minor) | those lines are `sla_policies.category_id` and `canned_responses.category_id`; the three other references in the sentence (`types`, `group_scopes`, `tickets`) carry no citation there | add `000001` lines 40, 75, 114 |

## Gaps

- Rule 3 says the cascade reaches SLA policies but only rule C says that this cascade can be
  refused by `sla_records_policy_id_fkey`. Put one clause in rule 3 pointing at C; a reader of the
  schema rules alone gets it wrong (the same gap is in [[erd-overview]] rule 3).
- What `DeleteType` does when one of the type's items has custom field assignments is stated for
  items but not for types (`DeleteType` removes the type's own and its items' assignments in the
  same statement, `categories.sql:68`).
- The answer codes for the refusals (`category_in_use`, and the type and item equivalents) are
  not given; a rebuilder needs them or a link to [[error-codes]].

## Diagram check

One `erDiagram`, eleven edges. All match `pg_constraint` and nullability. The labels fold the
composite keys into the `type_id` edges, and say so.

## Required fixes

1. Under edge case 7, replace the callout "No test pins edge case 7 for categories." with a test
   citation on the item:
   `(test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord)`.
2. Under edge case 2, replace the callout. Old: "Schema-conventions edge case 2 says this case is
   refused by `group_scopes_unique`. The store does not refuse it: ... Is a silent no-op the
   intended answer for a repeated scope?"
   New: "No test pins this. Is a silent no-op the intended answer for a repeated scope?"
3. Rule 3: add "unless an SLA record names one of those policies (see C)".

## What I could not check

- Claims 30 and 31.
- The body of `ticket.Service.DeleteGroup` (claim 29) and of the catalogue tree functions (rule B).
- No Go test was run.
