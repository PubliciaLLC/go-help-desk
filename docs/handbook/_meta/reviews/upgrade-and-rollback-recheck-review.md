---
title: "Review: upgrade-and-rollback (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: upgrade-and-rollback (recheck)

Second-pass accuracy review of the note `upgrade-and-rollback` (folder `70-operations`) at the
pinned commit, after the fixes for the first review (`upgrade-and-rollback-review`). Read against
`docs/upgrade-notes-1.3.0.md` (sections "Upgrade steps", "Migrations", "What you lose",
"Procedure"), every `*.down.sql` file, `backend/cmd/server/main.go`,
`backend/internal/database/migrate.go`, `service_account_migration_down_test.go` and the
golang-migrate source. The note was not edited.

## Summary verdict

**PASS.** 22 claims checked: 0 wrong, 1 imprecise (minor), 0 unverifiable.

All four required fixes of the first review are in, and each is true. The fixer added a good deal
of text to the Procedure section (items 11, 13, 15 and 16); all of it was checked against the
rollback script in the upgrade notes and against the down files.

## First-round findings

| First-round finding | State now | Is the fix true? |
|---|---|---|
| "The rollback procedure itself is not tested" (WRONG) | rewritten: the down chain is tested, the shell steps are not | yes. `TestMigrationDownChain_CompletesWithOAuthCreatedTickets` globs `migrations/*.down.sql`, sorts in reverse, skips below `000022`, requires more than 30 to run |
| 000075 "dropped" (IMPRECISE) | now: the 000075 down file drops `via`, `credential_kind`, `credential_id` | yes. `000075_audit_provenance.down.sql` lines 6 to 8; the cited line 8 is `DROP COLUMN IF EXISTS via` |
| Spec line (IMPRECISE) | now says DESIGN.md has no section on the procedure | yes. The heading exists once, at DESIGN.md line 7335, as a sub-section |
| C11, rollback steps (IMPRECISE) | Procedure 11, 15, 16 added | yes, see the sample |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | Down files run newest first, one transaction each | Procedure 11 | TRUE | script: `sort -r`, `--single-transaction` |
| 2 | Version set to 21, dirty false | Procedure 11 | TRUE | last line of the script |
| 3 | Files numbered 21 or lower are not run | Procedure 11 | TRUE | `if [ "$v" -le 21 ]; then break; fi` |
| 4 | "The procedure has two guards": version above the checkout's newest file, and dirty | Procedure 11 | IMPRECISE (A) | both exist. A third check comes first: the script stops when the recorded version is empty or not a number |
| 5 | Step 3 checks `127.0.0.1` only and warns off an override file | Procedure 11 | TRUE | `bind.sh`; "Do not use a `docker-compose.override.yml`" |
| 6 | Five down files do nothing; 39, 52, 53, 72 are `SELECT 1;`, 28 has no statement | Procedure 11 | TRUE | all 75 down files scanned with comments stripped: exactly these five are empty or `SELECT 1;` |
| 7 | Cited lines 2, 7, 6, 5 | Procedure 11 | TRUE | each is the `SELECT 1;` line |
| 8 | 1.2.0 is started with `docker compose up -d --build` | Procedure 15 | TRUE | step 4 |
| 9 | `JWT_SECRET` of at least 32 bytes in `docker/.env` | Procedure 15 | TRUE | "What you lose": "set a random secret of at least 32 bytes" |
| 10 | The generated key is in `instance_secrets`, created by 000036, dropped by the rollback | Procedure 15 | TRUE | up file line 4; down file is `DROP TABLE instance_secrets;` |
| 11 | Pre-upgrade: stop every 1.2 replica, SSO-only administrators add a factor, run the key query | Procedure 16 | TRUE | "Upgrade steps" item 1 |
| 12 | 000055 and 000056 need every old instance stopped | Procedure 16 | TRUE | notes lines 691 and 573 |
| 13 | 000073 needs the same | Procedure 16 | TRUE | notes lines 297 and 1530 |
| 14 | The rollback does not restore the keys 000072 deleted | Procedure 13 | TRUE | down file comment and `SELECT 1;` |
| 15 | Going forward again runs every migration from 22 | Procedure 14 | TRUE | last paragraph of "Procedure" |
| 16 | One log line with `from` and `to` | Rule 2 | TRUE | `main.go` line 223 |
| 17 | Six replicas | Rule 4 | TRUE | `const replicas = 6` |
| 18 | The runner does not reapply lower numbers | Edge case 4 | TRUE | golang-migrate `readUp` uses `Next(from)` only |
| 19 | The 000076 down file changed after the pin, commit `bb366a97` | Open questions | TRUE | `git log e732b69b..origin/v1.3.0-beta` for the file |
| 20 | The chain runs "from the newest back to 000022 on a database with 1.3.0-only data" | Tests | TRUE | test body |
| 21 | The shell steps are not tested | Tests, Open questions | TRUE | no script or test runs `rollback.sh` or `bind.sh` |
| 22 | Edge case 1: 22 to 76, `from 21 to 76` | Edge case 1 | TRUE | newest file is 000076 |

## Gap list

1. The Procedure items are numbered 8, 9, 10, 11, 15, 16, 12, 13, 14. The order reads oddly; no
   fact is affected.
2. The Scope "Out" line links the note to itself.
3. The callout under edge case 4 says the library rule "was not read". It is `readUp` in
   golang-migrate v4.19.1.
4. For the owner, unchanged from the first review: the upgrade notes' last paragraph of
   "Procedure" says `from 21 to 74`; the newest migration is 000076.

## Required fixes (optional)

1. Procedure 11. Old: `The procedure has two guards: it refuses when the database version is above the checkout's newest file, and when schema_migrations.dirty is true.`
   New: `The procedure has three guards: it stops when the recorded version is not a number, when it is above the checkout's newest file, and when schema_migrations.dirty is true.`

## What I could not check

- The rollback was not run. Database-backed tests were read, not run.
