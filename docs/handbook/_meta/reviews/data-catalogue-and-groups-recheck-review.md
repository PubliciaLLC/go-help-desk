---
title: "Review: data-catalogue-and-groups (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-catalogue-and-groups (recheck)

Second-pass accuracy review of [[data-catalogue-and-groups]] at the pinned commit, after the fixes
for the first review ([[data-catalogue-and-groups-review]]). Zero-tolerance area (data model).

## Summary verdict

**FAIL**, on one WRONG claim, in application rule D: "The check runs at ticket creation only."
The same check (`CTIIsCoherent`) also runs on every reclassification of an existing ticket. The
first review marked this sentence as not traced; traced now, it is false, and a rebuilder who
follows it would let a PATCH store an item under the wrong type.

Everything else holds. Both WRONG statements of the first review are fixed and true. Every schema
fact was checked again: the six column tables, all nine indexes, the foreign keys, the three
CHECKs and the twelve schema rules. The fix is one sentence; the verdict is FAIL only because the
area is zero tolerance.

Counts: 78 claims checked (25 column rows, 12 rules, 7 application rules, 10 edge cases,
24 others), 1 wrong, 0 imprecise, 1 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files, dropped at the end of the
run. Column tables compared by script with the catalogue (25 rows, no difference). 33 cited lines
opened. All 46 query names in the note looked up in `backend/queries`. Four behaviours probed in a
rolled-back transaction. `categorystore.Store.DeleteCategory`, `respond.go#handleError`,
`ticket.Service.ValidateCTI` and its callers read.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 27: "No test pins edge case 7 for categories" (WRONG) | cite the test | edge case 7 cites `TestAdminCTI_DeleteCategory_BlockedBySLARecord`; the callout is gone | yes: the function is at `handler_admin_clienterrors_cti_test.go:145` |
| 23: callout under edge case 2 quotes an old [[schema-conventions]] (WRONG) | replace | "No test pins this. Is a silent no-op the intended answer for a repeated scope?" | yes: it now agrees with [[schema-conventions]] edge case 2 |
| Gap: rule 3 does not say the cascade can be refused | add | "unless an SLA record names one of those policies: then the whole delete is refused (see C)" | yes: probe, the delete fails on `sla_records_policy_id_fkey` |
| 33: `categories` "Referenced by" citations | add lines 40, 75, 114 | added | yes: those are `types.category_id`, `group_scopes.category_id`, `tickets.category_id` |
| Gap: refusal codes | give them | rule C: 409 `category_in_use`, `type_in_use`, `item_in_use` | yes: `respond.go` lines 384, 388, 392 |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | "The check runs at ticket creation only." | Application rule D | **WRONG** | `ticket.Service.ValidateCTI` (`service.go:3088`) calls `s.store.CTIIsCoherent` at line 3103. Its comment: "The same checks Create makes, because reclassifying is creating a classification. They were on the create path only, so the pairing that path refuses was one PATCH away". `ValidateCTI` is called from `ValidatePatch` (line 1384), `Update` (line 1424) and `UpdateCTI` (line 2988). `CTIIsCoherent` is also called at creation (`validateClassification`, line 704) and in `doorPick` (line 759) | see Required fixes |
| 2 | "`backend/queries/tickets.sql:57` checks an item belongs to its type and category at ticket creation" | items, Queries | TRUE as far as it goes | it is also the reclassification check; fix with claim 1 | add "and on reclassification" |
| 3 | 25 column rows: type, null, default, migration | six tables | TRUE (25 of 25) | script diff | none |
| 4 | Index lists of the six tables | each table | TRUE | `pg_indexes`: nine indexes, as listed; no index on `items.type_id`, none leading with `category_id` or `type_id` on `group_scopes` | none |
| 5 | Rule 6: a type cannot move category while a scope names it | Rules | TRUE | probe: `UPDATE types SET category_id` fails on `group_scopes_type_category_fk` | none |
| 6 | Rule 9: one whole-category scope per group and category | Rules | TRUE | probe: the second insert fails on `group_scopes_unique` | none |
| 7 | Rule 11: a group delete sets `assignee_group_id` to NULL | Rules | TRUE | probe | none |
| 8 | Rule C: the store counts tickets and SLA records first; the foreign key is the last line | Application rules | TRUE | `DeleteCategory` lines 107 to 123: `CountTicketsByCategory`, `CountSLARecordsByCategory`, then `blocker(err)` | none |
| 9 | Rule D, first half: the schema has no key for the item-to-type pair | Application rules | TRUE | probe: a ticket took an item of another type | none |
| 10 | Rule E: the update handler ignores `category_id` | Application rules | TRUE | `handleUpdateType`: "category_id here is ignored (a type does not move between ...)" | none |
| 11 | Rule F and `groups.sql` lines 16, 25; `auth.sql:143` | Application rules | TRUE | `AddGroupMember ... ON CONFLICT DO NOTHING`; `ListMailableGroupMembers`; `ListOAuthClientGroups` | none |
| 12 | Rule G: member and scope changes write no audit entry; deletes write `custom_field_detached` | Application rules | TRUE in part, UNVERIFIABLE in part | `custom_field_detached` is in the three delete statements. `handler_admin_groups.go` and `handler_admin_cti.go` contain no audit call other than the group delete; not every service method under them was traced | none |
| 13 | `RemoveGroupMember` on a missing pair returns not found | group_members lifecycle | TRUE | `groupstore.RemoveMember`: `n == 0` wraps `group.ErrNotFound` | none |
| 14 | `RemoveGroupScope` matches a NULL type only when the request sends no type | group_scopes lifecycle | TRUE | `groups.sql` lines 51 to 54 | none |
| 15 | A rename that collides is refused with `group_name_taken` | groups lifecycle | TRUE | `respond.go:379` | none |
| 16 | All 46 query names and their files | Queries lines | TRUE | each name found in the file the note gives | none |
| 17 | The cited tests | Rules, Edge cases | TRUE by name | all exist, including the three `TestDeleteGroup_*` and `TestItemsOf` | none |

## Gaps

- What `DeleteType` does to the custom field assignments of the type and of its items is still
  stated for items only. Minor; [[data-custom-fields]] owns it.

## Diagram check

One `erDiagram`, eleven edges. All match `pg_constraint` and nullability.

## Required fixes

1. Application rule D. Old: "The check runs at ticket creation only."
   New: "The check runs at ticket creation and again on every reclassification
   (`ticket.Service.ValidateCTI`, called by `ValidatePatch`, `Update` and `UpdateCTI`), so a PATCH
   cannot store a pairing that creation refuses." Cite
   `backend/internal/domain/ticket/service.go#Service.ValidateCTI`.
2. `items`, Queries. Old: "checks an item belongs to its type and category at ticket creation".
   New: "... at ticket creation and on reclassification".

## What I could not check

- Rule G for every service method (claim 12).
- The body of `ticket.Service.DeleteGroup` was not read; the three database tests named for it exist.
- No Go test was run.
