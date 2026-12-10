---
title: "Review: data-custom-fields"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-custom-fields

Accuracy review of [[data-custom-fields]] at the pinned commit. Zero-tolerance area (data model).

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two imprecise statements, both cross-references or wording,
neither of which would mislead a rebuild of the schema. All three column tables, the index, the
foreign keys and the CHECKs match the database.

Counts: 22 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: scratch database built from all 75 up files; catalogue read for the three tables. Code
read in `backend/internal/domain/customfield/customfield.go`, `service.go`, `audit.go`,
`backend/internal/database/customfieldstore/customfieldstore.go`, `backend/queries/custom_fields.sql`,
`backend/queries/categories.sql` and migrations `000009`, `000039`, `000040`, `000059`, `000065`
(up and down).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | "a database built from all 75 up files" | intro | TRUE | 75 `*.up.sql` files; numbers run to `000076` | none |
| 2 | `custom_field_defs` column table (9 columns) | custom_field_defs | TRUE | catalogue matches type, null and default for every row | none |
| 3 | Only CHECK on the table is `custom_field_defs_field_type_check` with the four types | custom_field_defs | TRUE | `pg_constraint` | none |
| 4 | `custom_field_assignments` column table (8 columns); `visible_on_new` default is `false` since `000040` | assignments | TRUE | catalogue default is `false`; `000009` created it `TRUE`, `000040` sets `FALSE` | none |
| 5 | The unique constraint "creates the only unique index on the table" | assignments | IMPRECISE | the primary key index is unique too | "the only unique index besides the primary key" |
| 6 | "the domain also refuses a second attachment on the same path of the tree (Rules 5 and 6)" | assignments intro | IMPRECISE (cross-reference) | Rules 5 and 6 are about cascades and one value per field. The two rules meant are Rules 4 (once per node) and 10 (one level per path) | "(Rules 4 and 10)" |
| 7 | `scope_id` has no foreign key | assignments | TRUE | `pg_constraint` shows one `f` row, on `field_def_id` | none |
| 8 | `ticket_custom_field_values` column table; composite primary key | values | TRUE | catalogue | none |
| 9 | `idx_cfv_field_def` is on `(field_def_id, left(value, 255))` | values | TRUE | `indexdef`: `btree (field_def_id, "left"(value, 255))` | none |
| 10 | Index row limit about 2,704 bytes; 255 characters are at most 1,020 bytes | values | TRUE | stated in `000065` up; 255 x 4 = 1,020 | none |
| 11 | `000065` down cuts values over 2,600 bytes to 650 characters, then rebuilds the old index and drops both new columns | values, Edge cases 7 | TRUE | down file: `left(value, 650) WHERE octet_length(value) > 2600` | none |
| 12 | `000039` deletes assignments whose node is gone | assignments | TRUE | three `NOT EXISTS` arms | none |
| 13 | `000059` adds `retired_options` nullable with no default | defs | TRUE | up file | none |
| 14 | Rule 9: node deletes remove the assignments in the same statement | Rules 9 | TRUE | `queries/categories.sql` `DeleteCategory` comment and CTE | none |
| 15 | Rule 11: no query deletes a definition | Rules 11 | TRUE | `custom_fields.sql` has no delete of `custom_field_defs` | none |
| 16 | Rule 13: 255 characters for text, number, select; 10,000 for textarea; counted in characters | Rules 13 | TRUE | `MaxTextChars = 255`, `MaxLongTextChars = 10_000`; `tooLong` uses `utf8.RuneCountInString` | none |
| 17 | Rule 14: the store checks the type cap again | Rules 14 | TRUE | `customfieldstore.go#checkTypeCap` | none |
| 18 | Rule 15: `max_length` at least 1, less than the type's limit, only on text or textarea | Rules 15 | TRUE | `service.go#checkMaxLength`: `*own < 1 or *own >= cap` is refused | none |
| 19 | Rule 16: number trimmed and must parse; select must be in `options` | Rules 16 | TRUE | `checkValue` trims a number; `checkRest` checks `IsNumber` and the option lists | none |
| 20 | `ReorderCustomFieldDefs` writes only rows whose number changes | defs, Lifecycle | TRUE | `WHERE d.sort_order <> o.ord::int` | none |
| 21 | Twelve definition audit actions, three attachment actions, `custom_field_changed` on entity `ticket` with `value_set` and no value text | Events and audit | TRUE | all fifteen strings are in `audit.go`; `entriesForValueChange` builds `field_def_id`, `field_name`, `value_set` | none |
| 22 | Upsert sets `updated_at = NOW()`; an empty value deletes the row | values, Rules 17 | TRUE | `UpsertCustomFieldValue`; `customfieldstore.go` deletes when `write[id] == ""` | none |

## Diagram check

The erDiagram matches the catalogue: CASCADE from definitions to assignments, RESTRICT from
definitions to values, CASCADE from tickets to values, and three dotted references with no foreign
key. Pass.

## Gaps a rebuilder would have to guess

1. `LockTicketForValueEdit` is in `backend/queries/custom_fields.sql` and is not listed under any
   table. It locks a `tickets` row for a value edit; say so under `ticket_custom_field_values`.
2. Create validation: the note says a `select` needs at least one option. It does not say that a
   blank option and a repeated option are refused (`checkOptionLists`). The feature chapter may
   hold this; a link would do.

## Open questions in the note

Both are real: the name is unique case-sensitively (`custom_field_defs_name_key` is a plain btree
on `text`), and `scope_id` has no foreign key.

## Required fixes

1. `custom_field_assignments` intro: "(Rules 5 and 6)" becomes "(Rules 4 and 10)".
2. `custom_field_assignments`, Unique constraint: "the only unique index on the table" becomes "the
   only unique index besides the primary key".

## What I could not check

- I did not run the named tests. I confirmed that each named test function exists.
- The claim that a value write "holds the row FOR SHARE in id order" was read from the query
  comments, not exercised.
