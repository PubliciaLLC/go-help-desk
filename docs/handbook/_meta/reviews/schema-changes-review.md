---
title: Review of schema-changes
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of schema-changes

Accuracy review of the note `schema-changes` (folder `70-operations`), read against
`backend/internal/database/migrate.go`, the migrations directory, `backend/sqlc.yaml`,
`backend/internal/testutil/migrationcheck.go`, its test, `migrate_report_test.go`,
`CONTRIBUTING.md` and `docs/upgrade-notes-1.3.0.md` at the pinned commit. Reviewer: Fable. The note
was not edited.

## Summary verdict

**FAIL.** 32 claims checked: 1 wrong, 1 imprecise, 0 unverifiable (6%).

The percentage alone would be a pass with fixes. The wrong claim is about what the migration
runner does to the schema, which the review rules hold to zero tolerance: edge case 6 says a
migration added under a lower number than the database's version is applied. It is skipped. The
note cites the upgrade notes for the sentence, and the upgrade notes say the opposite. The sibling
note `upgrade-and-rollback` (edge case 4) states it correctly, so the vault contradicts itself.

The recount holds: 75 `*.up.sql` files, 75 `*.down.sql` files, 75 distinct numbers, every number
with both files, from `000001` to `000076`, and no file numbered `000048`.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Migrations are embedded with `go:embed` | Rule 1 | TRUE | `migrate.go`: `//go:embed migrations/*.sql` | none |
| 2 | 75 numbers, each with both files, 000001 to 000076, 000048 absent | Rule 2 | TRUE | recount by `ls` | none |
| 3 | sqlc reads `queries/`, the migrations directory, writes `internal/dbgen`, package `dbgen` | Rule 3 | TRUE | `sqlc.yaml` lines 4, 5, 8, 9 | none |
| 4 | Interface, JSON tags, pointers for nullables, `uuid` and `text[]` overrides | Rule 4 | TRUE | lines 10 to 27 | none |
| 5 | Migrations run before the pool opens; failure is `running migrations:` | Rule 5 | TRUE | `main.go`, `run` | none |
| 6 | Only the up direction | Rule 6 | TRUE | `MigrateReport` calls `m.Up()` only | none |
| 7 | The comment says an advisory lock is used | Rule 7 | TRUE | comment on `Migrate` | none |
| 8 | An edited or renumbered migration is caught by a checksum table; the error names version and file | Rule 8 | TRUE | `migrateAndVerify`; four table cases | none |
| 9 | The test helper migrates under an advisory lock | Rule 9 | TRUE | `pg_advisory_lock(hashtext('ghd testutil migrations'))` | none |
| 10 | `ReplySearchSchemaSQL` reads migration 000062 | Rule 10 | TRUE | `migrate.go` | none |
| 11 | A recorded version the tree lacks is not a mismatch | Edge case 1 | IMPRECISE (A) | true, but the cited test is the other case | see A |
| 12 | Two branches adding migration 29 | Edge case 2 | TRUE | case "another branch's migration under the same number is named" | none |
| 13 | An edited file is named | Edge case 3 | TRUE | case "a migration edited after it was applied is named" | none |
| 14 | A dirty database is refused, the text contains `dirty` | Edge case 4 | TRUE | `TestMigrateReport_RefusesADirtyDatabase` | none |
| 15 | No 000048; the upgrade notes explain | Edge case 5 | TRUE | upgrade notes, "Migrations" | none |
| 16 | "A new migration added with a number lower than one already applied on a database: `MigrateReport` calls golang-migrate's `Up`, which applies the files it has not yet recorded." | Edge case 6 | WRONG | golang-migrate records one version, not a list of files. Upgrade notes, "Migrations": "the migration runner never applies a version below the one a database is already at, so a migration that lands later under a lower number than one already applied is skipped" | see fixes |
| 17-20 | Concepts: pair, number, dirty, sqlc | Concepts | TRUE | files and `main.go` | none |
| 21-25 | Procedure steps 1 to 5 | Procedure | TRUE | `CONTRIBUTING.md`, "Schema changes", five numbered steps | none |
| 26 | Flow diagram | Flows | TRUE | same five steps, then the start | none |
| 27-28 | Security notes | Security notes | TRUE | `run`; `migrationsFS` | none |
| 29 | `TestMigrateAndVerify`: "the four cases" | Tests | TRUE | four rows in the table | none |
| 30 | `TestMigrateReport_SaysWhatRan`: 21 to newest, then `no migrations needed` | Tests | TRUE | test body | none |
| 31 | `TestMigrateAndVerify_AddingAMigrationPasses` | Tests | TRUE | test body | none |
| 32 | No test checks the pairing | Tests | TRUE | no general pairing check exists; `TestMigrationDownChain_CompletesWithOAuthCreatedTickets` runs the down files that exist and would not notice a missing one | none |

- **A.** Edge case 1 cites `TestMigrateAndVerify_AddingAMigrationPasses`. That test adds a file to
  an already recorded database (a version the database has **not** recorded). The case the sentence
  describes is the table row "a recorded version this tree lacks is not a mismatch" of
  `TestMigrateAndVerify`.

## Gap list

1. The file-name form: `NNNNNN_snake_case_name.up.sql` and `.down.sql`. The note gives the pattern
   in Concepts but no example and no rule for the name part.
2. The checksum table: its name (`testutil_migration_checksums`), its three columns (`version`
   BIGINT primary key, `file`, `sha256`), and the order of the helper (lock, create table, compare,
   stop on mismatch **before** migrating, migrate, record new versions). `backend-integration-tests`
   has it; a link from Rule 8 would do.
3. `MigrateURL` rewrites `postgres://` and `postgresql://` to `pgx5://`. Stated in `env-vars`, not here.
4. `Migration.String` and the two log lines. Stated in `upgrade-and-rollback`, not here.
5. The rule a contributor most needs, and the one edge case 6 gets wrong: a new migration must
   take a number above every number already on the target branch, because a lower one is never
   applied to a database that is past it.
6. Whether `sqlc generate` is checked in CI. It is not: no workflow runs it. The note is silent.

## Diagram check

One flowchart, seven nodes, matching the five `CONTRIBUTING.md` steps and the server start. Correct.

## Open questions check

Both are real. No test checks pairing or gaps. The helper computes its own checksums, so no manual
step exists.

## Required fixes

1. Edge case 6. Old: `MigrateReport calls golang-migrate's Up, which applies the files it has not yet recorded. The upgrade notes say a beta database that saw other numbers must be rebuilt.`
   New: `MigrateReport calls golang-migrate's Up, which applies only versions above the one the database records. The new file is skipped on that database, with no error. The upgrade notes say so, and say a beta database that saw other numbers must be rebuilt.`
   Keep the callout that no test pins it.
2. Edge case 1: cite `TestMigrateAndVerify` in place of `TestMigrateAndVerify_AddingAMigrationPasses`.
3. Add gap 5 as a rule, citing the upgrade notes section "Migrations".

## What I could not check

- golang-migrate's own source was not read. The skip is taken from the upgrade notes, which state
  it four times, and from `TestMigrateReport_*`, which only cover forward runs.
- The checksum tests need a database and were read, not run.
