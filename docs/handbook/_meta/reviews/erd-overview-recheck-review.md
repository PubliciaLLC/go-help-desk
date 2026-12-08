---
title: "Review: erd-overview (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: erd-overview (recheck)

Second-pass accuracy review of [[erd-overview]] at the pinned commit, after the fixes for the
first review ([[erd-overview-review]]). Zero-tolerance area (data model).

## Summary verdict

**PASS.** No WRONG claim. Every first-round finding is fixed and each fix is true. All 55 foreign
key rows were compared again by script with `pg_constraint` (zero differences), and all 52 solid
diagram edges were compared with the nullability of the child column. One sentence in the Security
notes is loosely worded (claim 14); it is optional to fix.

Counts: 80 claims checked (55 foreign key rows, 25 others), 0 wrong, 1 imprecise, 0 unverifiable.

Method: scratch database `hb_rev2_scratch` built from all 75 up files with
`psql -1 -v ON_ERROR_STOP=1` on PostgreSQL 16, dropped at the end of the run. The foreign key table
was parsed from the note and diffed against `pg_constraint` (child, columns, target, ON DELETE,
constraint name). Each "Since" was checked against the text of the migration it names. Every cited
line was opened. Deletes and one update were probed in a rolled-back transaction.

## First-round findings

| First-round claim | Fix asked | State now | Is the fix true? |
|---|---|---|---|
| 4: `users \|\|--o{ sessions` | `users \|o--o{ sessions` | fixed in Diagram 1 | yes: `sessions.user_id` is nullable |
| 10: rule 2 "deleted before" | one statement | "deleted and its user soft-deleted in one statement (`DeleteOAuthClient`)" | yes: `backend/queries/auth.sql` lines 124 to 133, a CTE soft-deletes the user and the main statement deletes the client |
| 11: rule 3 lacks the SLA-record refusal | add it | added, with the constraint name | yes: probe, the category delete fails on `sla_records_policy_id_fkey` after the ticket moved away |
| 12: rule 3 test citation | cite the category test | `TestAdminCTI_DeleteCategory_BlockedBySLARecord` | yes: the function exists at `handler_admin_clienterrors_cti_test.go:145` |
| 22: cascade list incomplete | add followers and pending requests | both added | yes: both foreign keys are CASCADE |
| 23: caption citation | cite `000011:1` and `000035:14` | done | yes: both lines are the `CREATE TABLE` |
| Gap: "keep these in Go" | "Go or SQL" | "in the application (Go or SQL)" | yes |
| Gap: the three blockers of a hard delete | one sentence | added to Security notes | yes in substance; see claim 14 |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 55 foreign keys: child, columns, target, ON DELETE, constraint name | Every foreign key | TRUE (55 of 55) | script diff against `pg_constraint`: identical |
| 2 | "Since" of each of the 55 | Every foreign key | TRUE | the constraint name or the column is in the migration named, for every row; `oauth_clients_user_id_fkey` at `000041:43`, `api_keys.created_by` at `000050:15`, composite keys in `000013` |
| 3 | The 17 tables with no foreign key of their own | after the table | TRUE | catalogue query returns the same 17 names |
| 4 | 52 solid edges in six diagrams, plus three composite keys folded into labels | Diagrams | TRUE | 6 + 6 + 10 + 11 + 15 + 4 = 52 |
| 5 | Every `\|o` is on a nullable column, every `\|\|` on a NOT NULL one | Diagrams | TRUE | `attnotnull` of all 52 child columns |
| 6 | `o\|` only for `password_reset_tokens` (PK) and `oauth_clients` (unique) | Diagram 1 | TRUE | `password_reset_tokens_pkey (user_id)`, `oauth_clients_user_id_key` |
| 7 | Deleting a user or a registered client removes connections, pending requests and tokens | MCP diagram text | TRUE | `000076` lines 27, 28, 51, 90; all CASCADE |
| 8 | A group delete leaves the ticket with the group cleared | Diagram 4 text | TRUE | probe: `assignee_group_id` is NULL after `DELETE FROM groups` |
| 9 | Rule 1: `sla_records` has a partial unique index for the current record | Rules | TRUE | `000043:30`; probe: a second current record fails on `sla_records_current_idx` |
| 10 | Rule 4: field definition with values cannot be deleted; assignments cascade | Rules | TRUE | RESTRICT and CASCADE in the catalogue |
| 11 | Edge case 1: `000041` down clears `changed_by_user_id` for service users | Edge cases | TRUE | `000041` down line 6 |
| 12 | Edge case 2: `000053` needed no group repair | Edge cases | TRUE | `000053` lines 23 and 24 say so; the cited line 25 is the next statement |
| 13 | `audit_log.credential_id` points at an API key, an OAuth client or a connection, by `credential_kind` | Unenforced references | TRUE | `audit_log_credential_kind_check`: `api_key`, `oauth_client`, `oauth_token`; `000075:8` |
| 14 | "A hard delete of a user is refused (`RESTRICT` or `NO ACTION`, no cascade) while the user is the reporter of a ticket with no guest email (`ticket_reporter_or_guest`), ..." | Security notes | IMPRECISE (minor) | the first of the three blockers is not a RESTRICT or NO ACTION foreign key. The foreign key is SET NULL; the CHECK `ticket_reporter_or_guest` refuses the cleared row. Diagram 4's text says it correctly |
| 15 | `tickets.item_id` is not tied to `type_id` by the schema | Unenforced references | TRUE | probe: a ticket took an item of another type |
| 16 | `webhook_configs.api_key_id` deliberately has no foreign key | Unenforced references | TRUE | `000050:24` and the comment above it |
| 17 | Test names in "Tests that pin it" | Tests | TRUE | both functions exist |

## Gaps

None that a rebuilder would have to guess.

## Diagram check

Six `erDiagram` blocks. 52 solid edges; with the three composite keys they equal the 55 foreign
keys. Dotted edges match the "not enforced" table. No cardinality error.

## Required fixes

None required. Optional: in Security notes, replace "(`RESTRICT` or `NO ACTION`, no cascade)" with
"(by a CHECK, a `NO ACTION` key or a `RESTRICT` key)".

## What I could not check

- PostgreSQL 17 behaviour: the scratch server is 16. No claim depends on a 17 feature.
- No Go test was run for this note.
