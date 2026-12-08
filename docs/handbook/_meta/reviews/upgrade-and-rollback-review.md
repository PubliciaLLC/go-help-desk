---
title: Review of upgrade-and-rollback
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of upgrade-and-rollback

Accuracy review of the note `upgrade-and-rollback` (folder `70-operations`), read against
`backend/cmd/server/main.go`, `backend/internal/database/migrate.go`, `migrate_report_test.go`,
`docs/upgrade-notes-1.3.0.md` (sections "Upgrade steps", "Migrations", "Rolling Back to 1.2.0" and
its three sub-sections) and `docs/DESIGN.md` at the pinned commit. Reviewer: Fable. The note was
not edited.

## Summary verdict

**FAIL**, narrowly and on the percentage rule. 31 claims checked: 1 wrong, 3 imprecise, 0 unverifiable (13%, and the line is 10%).

Every rule about what the server does at start is true and its test says what the note says. The
note's edge case 4 states the migration-order rule correctly (the runner does not apply a version
below the recorded one), which `schema-changes` edge case 6 gets wrong. The three imprecise claims
are a loose sentence about migration 000075, the DESIGN.md section named as the spec, and the
checklist's claim that the rollback steps are stated here. The wrong claim is that nothing in the
repository tests the rollback: a test runs the whole chain of down files. It is not a security,
data-model or authorisation claim, and the note's seven rules and four edge cases have no error.
At 4 of 31 the note is above the 10% line, so it goes back to its writer. Fixes 1 to 4 clear it.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Migrations before the pool and before listening; failure is `running migrations:` | Rule 1 | TRUE | `run` | none |
| 2 | One log line through `Migration.String`, with `from` and `to` | Rule 2 | TRUE | `slog.Info(migrated.String(), "from", ..., "to", ...)` | none |
| 3 | The two texts of the line | Rule 3 | TRUE | `Migration.String` | none |
| 4 | Six replicas at version 21: exactly one reports `from` 21 | Rule 4 | TRUE | `const replicas = 6`; `require.Equal(t, 1, migrated)` | none |
| 5 | A new database reports `from 0` | Rule 5 | TRUE | `TestMigrateReport_NewDatabaseStartsFromZero` | none |
| 6 | A dirty database is refused | Rule 6 | TRUE | `TestMigrateReport_RefusesADirtyDatabase` | none |
| 7 | Up only; no command runs a down file | Rule 7 | TRUE | `MigrateReport`; `main` has three subcommands, none for migrations | none |
| 8 | Version 21 to 76 logs `from 21 to 76` | Edge case 1 | TRUE | the test asserts 21 to latest; latest file is 000076. "22 to 76" skips 48, which does not exist | none |
| 9 | Restart logs `no migrations needed` | Edge case 2 | TRUE | same test | none |
| 10 | A failed migration stops the start; the notes say restore the backup | Edge case 3 | TRUE | `run`; rollback script's dirty check | none |
| 11 | A beta database with other numbers: lower numbers are not reapplied | Edge case 4 | TRUE | upgrade notes, "Migrations" | none |
| 12 | Order of an upgrade | Procedure 8 | TRUE | "Upgrade steps", items 1 to 5 | none |
| 13 | 1.2.x ends at 000021; no 000048 | Procedure 9 | TRUE | "Migrations" | none |
| 14 | Rollback is manual and needs a checkout of the newer release | Procedure 10 | TRUE | "Procedure" | none |
| 15 | Stop the app, `pg_dump`, down files newest first in a transaction each, set version 21, check out 1.2.0 bound to loopback | Procedure 11 | TRUE | "Procedure", steps 1 to 3 | none |
| 16 | What is lost is listed item by item | Procedure 12 | TRUE | "What you lose" | none |
| 17 | The rollback "does not restore the audit provenance that migration 000075 dropped" | Procedure 13 | IMPRECISE (A) | migration 000075 **adds** the provenance columns; its `down` file drops them | see A |
| 18 | Going forward again runs every migration from 22 | Procedure 14 | TRUE | last paragraph of "Procedure" | none |
| 19 | Sequence diagram | Flows | TRUE | `run`, `MigrateReport` | none |
| 20 | The log line is INFO on standard output | Events and audit | TRUE | written after `slog.SetDefault` with the JSON handler on `os.Stdout` | none |
| 21-22 | Security notes | Security notes | TRUE | "Security: what you give up"; "Upgrade steps" item 1 on the JWT key in backups | none |
| 23-26 | Four tests | Tests that pin it | TRUE | all four exist and say what the note says | none |
| 27 | A 1.2.x database is at 21 | Concepts | TRUE | upgrade notes; the tests migrate to 21 "as 1.2.0 shipped" | none |
| 28 | Spec: DESIGN.md section "What an existing install or script sees" is "the install-facing changes of 1.3.0" | Spec line | IMPRECISE (B) | that heading is a sub-section of "API hardening (1.3.0)": 28 lines of API-facing changes. It says nothing about migrations at start or a rollback | see B |
| 29 | C11: "the rollback steps are stated here" | Rebuild checklist | IMPRECISE (C) | Procedure 11 is one sentence; see the gap list | see C |
| 30 | The 000076 down file changed after the pin (commit `bb366a97`) | Open questions | TRUE | `git log origin/v1.3.0-beta` for that file: `bb366a97`, 12 lines added | none |
| 31 | "The rollback procedure itself is not tested"; "Nothing in the repository tests it" | Tests that pin it; Open questions | WRONG | `backend/internal/database/service_account_migration_down_test.go`, `TestMigrationDownChain_CompletesWithOAuthCreatedTickets`: globs `migrations/*.down.sql`, runs every down file from the newest back to 000022 on a database holding 1.3.0-only data, and requires more than 30 to have run. Its comment names the upgrade notes' rollback. About 20 `migration_0000NN_*_test.go` files also run single down files | see fixes |

## Gap list

An operator could not run the rollback from this note. The note says the upgrade notes are the
authority, which is honest, but the handbook must stand alone. Missing:

1. The down files stop at 21: files numbered 21 or lower are not run.
2. The two guards in the script: it refuses when the database version is above the checkout's
   newest file, and when `schema_migrations.dirty` is true.
3. Step 3's check that Postgres is bound to `127.0.0.1` only, and the warning not to use a
   Compose override file for it.
4. 1.2.0 is started with `docker compose up -d --build` (built from source), and needs a
   `JWT_SECRET` of at least 32 bytes in `docker/.env`, because the generated key is in a table the
   rollback drops (`instance_secrets`, migration 000036).
5. The five migrations whose `down` does nothing: 000028, 000039, 000052, 000053, 000072.
6. The pre-upgrade steps of "Upgrade steps" item 1 beyond `BASE_URL` and the backup: stop every
   1.2 replica before the first 1.3.0 one starts; administrators who sign in only through single
   sign-on add a factor first; run the pre-upgrade key query.
7. The two migrations that need every old instance stopped first (000055 and 000056), and 000073.

One discrepancy inside the upgrade notes, for the owner: the last paragraph of "Procedure" says
the log reads `database migrated from 21 to 74`. The newest migration is 000076, and the section
"Migrations in this release (000072 to 000076)" says `from 21 to 76`.

## Diagram check

One sequence diagram, four participants. The order (read version, apply, report, log, open pool,
listen) matches `run` and `MigrateReport`. Correct.

## Open questions check

The first is wrong as written (claim 31). The other two are real. The second was checked against git: the `000076` down file did change on
`origin/v1.3.0-beta` after the pin.

## Required fixes

1. Procedure 13. Old: `does not restore the audit provenance that migration 000075 dropped` New:
   `discards the audit provenance: the 000075 down file drops the three columns, and upgrading again does not bring the values back`
2. Spec line. Old: `section "What an existing install or script sees" (the install-facing changes of 1.3.0) and the upgrade notes it refers to`
   New: `DESIGN.md has no section on the upgrade or the rollback procedure. Section "What an existing install or script sees" lists what the API hardening changes for an existing install. The procedure is in docs/upgrade-notes-1.3.0.md.`
3. Add gaps 1 to 5 to Procedure 11, then C11 is true.
4. Tests that pin it. Old: `The rollback procedure itself is not tested. The upgrade notes say it was run end to end, which this note did not verify.`
   New: `The chain of down files is tested: TestMigrationDownChain_CompletesWithOAuthCreatedTickets (backend/internal/database/service_account_migration_down_test.go) runs every down file from the newest back to 000022 on a database with 1.3.0-only data. The shell steps around it (the backup, the version update, the loopback edit) are not tested.`
   Change the first open question to match: ask only whether the shell steps should be held by a script.

## What I could not check

- The rollback procedure was not run. The upgrade notes say it was run end to end.
- The four migration-report tests need a database and were read, not run.
