---
title: "Review: moc-data-model"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-data-model

Accuracy review of [[moc-data-model]] at the pinned commit. Zero-tolerance area (data model).

## Summary verdict

**PASS.** Every row of the table-to-group assignment was checked against the catalogue and
against the H2 headings of the eleven group notes. Nothing is wrong. One minor gap.

Counts: 56 claims checked (46 assignment rows counted one each, plus 10 others), 0 wrong,
0 imprecise, 1 unverifiable.

Method: scratch database `hb_rev_dm1` built from all 75 up files (`000001` to `000076`, no
`000048`) on PostgreSQL 16.16, then dropped. `pg_tables` listed; `CREATE TABLE` grepped in every
up file for the "Created by" column; H2 headings read from every `data-*` note.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The schema at `000076` has 46 tables | intro | TRUE | `pg_tables` in `public`, less `schema_migrations`: 46 | none |
| 2 | Each of the 46 tables is an H2 in exactly one group note, in the note the table names | assignment table (46 rows) | TRUE | H2 lists of the 11 `data-*` notes: every table appears once, in the note the row names | none |
| 3 | Counts: identity 6, credentials 2, MCP 4, catalogue 6, tickets 8, custom fields 3, attachments 2, SLA 2, notifications 4, audit 1, instance and misc 8 | assignment intro | TRUE | counted from the table and from the H2 lists; the sum is 46 | none |
| 4 | "Created by" migration of each table (46 rows) | assignment table | TRUE | `CREATE TABLE <name>` occurs in exactly the migration named, for all 46 | none |
| 5 | `erd-overview` has six diagrams and all 55 foreign keys | Notes | TRUE | six mermaid blocks; `pg_constraint` has 55 rows of type `f` | none |
| 6 | Migrations run `000001` to `000076` with a gap at `000048` | Notes | TRUE | 75 up files; no `000048` | none |
| 7 | `schema_migrations` and `testutil_migration_checksums` are not application tables | after the table | TRUE | golang-migrate's table; `backend/internal/testutil/migrationcheck.go#migrateAndVerify` creates the second | none |
| 8 | `instance_secrets` holds only `jwt_signing` | assignment table | TRUE | `instance_secrets_name_check`: `name = 'jwt_signing'` | none |
| 9 | `site_icon` has at most one row | assignment table | TRUE | boolean primary key with `CHECK (id)` | none |
| 10 | `password_reset_tokens` is the one live token of a user | assignment table | TRUE | primary key is `user_id` | none |
| 11 | `tags` are soft-deleted, never removed | assignment table | TRUE | no `DELETE FROM tags` in `backend/queries` | none |
| 12 | `plugins` is a v2 stub and nothing runs in 1.x | assignment table | UNVERIFIABLE | the table, `plugins.sql` and `handler_admin_plugins.go` exist; I did not trace whether any hook runs | none |
| 13 | The three DESIGN.md sections named exist | Related DESIGN.md sections | TRUE | the three headings are in `docs/DESIGN.md` | none |

## Gaps

- `data-tickets` carries one extra H2, `ticket_seq`, which is a sequence and not a table. The MOC
  says "The H2 in the group note is the table name exactly as written here" and says the sequence
  is "owned by" data-tickets, so the two agree, but a reader counting H2s gets 47. One sentence
  saying that `ticket_seq` is also an H2 there would remove the doubt.

## Diagram check

No diagram.

## Required fixes

None.

## What I could not check

- Claim 12 (whether any plugin code runs).
- The wikilinks and the inventory status of each note (the checker does that).
