---
title: "Review: schema-changes (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: schema-changes (recheck)

Second-pass accuracy review of the note `schema-changes` (folder `70-operations`) at the pinned
commit, after the fixes for the first review (`schema-changes-review`). Read against
`backend/internal/database/migrate.go`, `backend/internal/testutil/migrationcheck.go` and its test,
`backend/sqlc.yaml`, `backend/cmd/server/main.go`, `CONTRIBUTING.md`, `docs/upgrade-notes-1.3.0.md`
and, this time, the golang-migrate source at the version in `backend/go.mod` (v4.19.1, module
cache). The note was not edited.

## Summary verdict

**PASS.** 20 claims checked: 0 wrong, 1 imprecise (minor), 0 unverifiable.

The wrong claim of the first review (edge case 6) is fixed, and the fix is true in the library
source, which the first reviewer had not read: `Migrate.Up` reads the database's one version and
calls `readUp(curVersion, -1, ...)`, which asks the source for `Next(from)` only. A file numbered
below the recorded version is never returned, and no error is raised for it.

Recount: 75 `*.up.sql`, 75 `*.down.sql`, 75 distinct numbers, newest `000076`, no `000048`.

## First-round findings

| First-round finding | State now | Is the fix true in code? |
|---|---|---|
| Edge case 6: "applies the files it has not yet recorded" (WRONG) | now: applies only versions above the recorded one; the new file is skipped with no error | yes, golang-migrate `migrate.go`, `Up` and `readUp` |
| Edge case 1 cited the wrong test (IMPRECISE) | now cites `TestMigrateAndVerify` | yes: table row "a recorded version this tree lacks is not a mismatch" |
| Gap 5: the numbering rule | added as Rule 11 | yes; upgrade notes, "Migrations": "Land them in that order: the migration runner never applies a version below the one a database is already at" |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | The runner applies only versions above the one a database records | Rule 11, edge case 6 | TRUE | `readUp`: `m.sourceDrv.Next(suint(from))` |
| 2 | The lower-numbered file is skipped with no error | Edge case 6 | TRUE | `Next` never returns it; `Up` ends with `ErrNoChange` or applies later versions |
| 3 | The upgrade notes say so and say a beta database must be rebuilt | Edge case 6 | TRUE | notes lines 1526 and 1530 |
| 4 | A recorded version the tree lacks is not a mismatch; a second run passes | Edge case 1 | TRUE | the helper compares only versions it has a file for; the checksum table, not `schema_migrations`, holds version 999 in the test, because `migrateAndVerify` always migrates with the embedded files |
| 5 | Two branches adding migration 29 are named | Edge case 2 | TRUE | wants `version 29`, both file names |
| 6 | 75 numbers, 000001 to 000076, 000048 absent | Rule 2 | TRUE | recount |
| 7 | sqlc lines 4, 5, 9, 10, 14, 25 | Rules 3, 4 | TRUE | `sqlc.yaml` read |
| 8 | Migrations run before the pool; `running migrations:` | Rule 5 | TRUE | `main.go` lines 219 to 225 |
| 9 | Up only | Rule 6 | TRUE | `m.Up()` is the only call |
| 10 | The lock is taken inside golang-migrate | Rule 7 | TRUE | `Up` calls `m.lock()` first |
| 11 | The error names the version and the file | Rule 8 | TRUE | `version %d: the database has %s ... this tree has %s` |
| 12 | "The test helper runs the migrations under the advisory lock" | Rule 9 | IMPRECISE (A) | it is the helper's own lock, `pg_advisory_lock(hashtext('ghd testutil migrations'))`, not the one Rule 7 speaks of |
| 13 | `ReplySearchSchemaSQL` reads `000062_reply_search.up.sql` | Rule 10 | TRUE | `migrate.go` |
| 14 | A dirty database is refused | Edge case 4 | TRUE | `Up` returns `ErrDirty` before reading any file |
| 15 | Five procedure steps | Procedure | TRUE | `CONTRIBUTING.md` lines 230 to 234 |
| 16 | `TestMigrateAndVerify`: four cases | Tests | TRUE | four rows |
| 17 | `TestMigrateAndVerify_AddingAMigrationPasses`: a file added after recording is accepted | Tests | TRUE | body read |
| 18 | The embedded files are what runs | Security notes | TRUE | `iofs.New(migrationsFS, "migrations")` |
| 19 | No test checks pairing | Tests | TRUE | none found |
| 20 | Open question 2: the helper computes its own checksums | Open questions | TRUE | `sha256.Sum256(body)` per file |

## Gap list

1. The callout under edge case 6 still says the library "was not read for this note". It can now
   cite the behaviour: `Up` reads one version and asks the source for the next one above it.
2. A database whose recorded version has no file in the tree fails in the library with "no
   migration found" (`versionExists`). The note does not say so; the test's comment does.
3. First-review gaps 2 (checksum table shape), 3, 4 and 6 are unchanged. Minor.

## Required fixes (optional)

1. Rule 9. Old: `runs the migrations under the advisory lock` New:
   `runs the migrations under an advisory lock of its own (hashtext('ghd testutil migrations'))`

## What I could not check

- The checksum and migrate-report tests need a database and were read, not run.
