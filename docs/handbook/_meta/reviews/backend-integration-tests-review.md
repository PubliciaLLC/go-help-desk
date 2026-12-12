---
title: Review of backend-integration-tests
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of backend-integration-tests

Accuracy review of the note `backend-integration-tests` (folder `80-testing`), read against
`backend/internal/testutil/` (every file), `backend/internal/server/server_test.go`,
`setup_isolated_test.go`, `docker/docker-compose.test.yml`, `scripts/test-db.sh`,
`.github/workflows/ci.yml` and `.claude/CLAUDE.md` as tracked at the pin. Reviewer: Fable. The
note was not edited. Database-backed tests were read, not run.

## Summary verdict

**PASS WITH FIXES.** 42 claims checked: 1 wrong, 3 imprecise, 0 unverifiable (10%).

All 21 rules were traced to the helper they describe and 19 are exact. The security notes are
true. The wrong claim is in the open questions and is shared with `testing-strategy`: the note
says `CLAUDE.md` gives a `--profile test` command, and the file tracked at the pin gives
`./scripts/test-db.sh test`.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `NewDB` skips when the variable is empty | Rule 1 | TRUE | `t.Skip` | none |
| 2 | Pool, checksum check, migrations; returns pool, `database/sql` handle, queries | Rule 2 | TRUE | `NewDB`, `DB` | none |
| 3 | Session-level advisory lock on `hashtext('ghd testutil migrations')`, released on return | Rule 3 | TRUE | `pg_advisory_lock`, deferred `pg_advisory_unlock` | none |
| 4 | Creates the checksum table, reads every row, compares each `*.up.sql` | Rule 4 | TRUE | `migrateAndVerify` | none |
| 5 | A mismatch returns before migrating; names version, both files, 12 hex characters of each hash | Rule 5 | TRUE | `%.12s`; "Return mismatch error before running migrations" | none |
| 6 | A recorded version absent from the tree is not an error | Rule 6 | TRUE | the loop walks the tree's files only; table case 2 | none |
| 7 | New versions are recorded after the migrations | Rule 7 | TRUE | the `INSERT ... unnest` after `database.Migrate` | none |
| 8 | `TxQueriesTx` begins a transaction; "Its cleanup calls `Rollback`" | Rule 8 | IMPRECISE (A) | it **returns** a function that rolls back; it registers nothing with `t.Cleanup`, so the caller must call or defer it | see A |
| 9 | `TxQueries` is `TxQueriesTx` without the handle | Rule 9 | TRUE | three lines | none |
| 10 | `NewIsolatedDB`: `ghd_iso_` plus a random part, migrated, dropped `WITH (FORCE)` | Rule 10 | TRUE | `isolateddb.go` | none |
| 11 | The HTTP harness: `NewDB`, rolled-back transaction, a recorder that counts statements | Rule 11 | TRUE | `newHarnessMode`, `recorder{DBTX: tx}` | none |
| 12 | `newCommittedHarness`: isolated database, no transaction | Rule 12 | TRUE | `newHarnessMode(t, testutil.NewIsolatedDB, 0, "", nil, true, true)` | none |
| 13 | `JoiningTxRunner`: caller's transaction, no commit, events to a sink, a sink error fails the change | Rule 13 | TRUE | `InTx` | none |
| 14 | `ForceRescannedBatchPlan`: `SET LOCAL` on six switches, off | Rule 14 | TRUE | the six names match, in order | none |
| 15 | `EnsureReplySearchReady`: own `NewDB`, build, fail unless `Ready` | Rule 15 | TRUE | `replysearch.go` | none |
| 16 | `NewSoftKey` | Rule 16 | TRUE | symbol exists (checker); body not traced further | none |
| 17 | `test-db.sh` starts the compose file: `postgres:17-alpine`, `helpdesk_test`, `helpdesk`, tmpfs | Rule 17 | TRUE | compose test lines 25 to 44 | none |
| 18 | Port `GHD_TEST_PORT`, default 5433; the script refuses 5432 | Rule 18 | IMPRECISE (B) | true; the quoted substring cited ("must be a port number") is a different check from the 5432 refusal | see B |
| 19 | A named instance gets its own project and a port picked at start; a pinned port needs an instance | Rule 19 | TRUE | script lines 55 to 86 | none |
| 20 | `fsync=off`, `synchronous_commit=off`; kept because the database is thrown away | Rule 20 | TRUE | lines 46 to 56 (about 2% measured) | none |
| 21 | CI uses the same file and the fixed URL | Rule 21 | TRUE | `ci.yml` lines 176, 181, 185 | none |
| 22-28 | Edge cases 1 to 7 | Edge cases | TRUE | 32 goroutines in `ConcurrentFirstUse`; `TestSetup_IgnoresUsersCommittedToTheSharedDatabase` uses `testutil.NewDB` and a deferred `DELETE` | none |
| 29 | Sequence diagram | Flows | TRUE | `NewDB`, `TxQueriesTx` | none |
| 30 | `TEST_DATABASE_URL` is read by "`testutil.NewDB`, `testutil.NewIsolatedDB`, the checksum tests" | Configuration | IMPRECISE (C) | six more test files read it directly with `os.Getenv` | see C |
| 31-32 | `GHD_TEST_INSTANCE`, `GHD_TEST_PORT` rows | Configuration | TRUE | script | none |
| 33-35 | Security notes | Security notes | TRUE | line 39; `export TEST_DATABASE_URL=` at script line 94; `WITH (FORCE)` | none |
| 36-40 | Five tests | Tests that pin it | TRUE | all exist; `MismatchLeavesDatabaseUntouched` checks `schema_migrations` and `users` are absent | none |
| 41 | "CLAUDE.md gives `docker-compose -f docker/docker-compose.yml --profile test run --rm test` as the way to run the suite" | Open question 2 | WRONG | `git show e732b69b:.claude/CLAUDE.md`: the section gives `./scripts/test-db.sh test`; the string `profile test` is not in the file | see fixes |
| 42 | The shared-database commit contradicts the rolled-back rule in CLAUDE.md | Open question 1 | TRUE | `.claude/CLAUDE.md`, "Database tests": "Each test that writes data runs in a transaction that is rolled back at the end" | none |

- **C.** Besides the checksum tests (`internal/testutil/migrationcheck_test.go`), it is read directly by
  `internal/database/migrate_report_test.go`, `internal/database/userstore/narrow_writes_test.go`,
  `internal/database/userstore/last_admin_race_test.go`,
  `internal/database/outboxstore/split_retry_test.go`, `internal/server/reporter_limits_test.go`
  and `cmd/server/resetfactors_test.go`. Those tests build their own scratch database or
  connection and do not go through the two helpers.

## Gap list

1. The six commands of `scripts/test-db.sh`: `up`, `test [args]`, `once [args]`, `down`, `url`,
   `psql`. The checklist names `test` only. A new engineer needs `once` (tears down after) and the
   fact that extra arguments go to `go test`.
2. The port file: an instance's port is remembered in `${TMPDIR:-/tmp}/ghd-test-db-<instance>.port`,
   so `url`, `test` and `down` run separately find it.
3. The script starts and stops colima when it started it. Not stated; a macOS engineer needs it.
4. Three test-only environment variables are missing from the Configuration table:
   `GHD_UPDATE_GOLDEN` (rewrites the notification golden files, `internal/server/notify/golden_test.go`),
   `BENCH_LIST` (enables `internal/database/ticketlist_scale_test.go`) and `GHD_TEST_MAIN_ARGS`
   (`cmd/server/args_test.go`).
5. The checksum table's column types and the `hint` text the error ends with. The note's third
   open question touches the hint.
6. The harness: what `newHarnessMode` wires (stores, services, the `authRateLimit` and
   `clamAVAddr` arguments, the delete of the `staff_email_%_override` settings rows at the start
   of every rolled-back harness). The note names the constructor and stops.
7. `max_connections=200` on the test database. The note gives two of the four server flags.

## Diagram check

One sequence diagram, three participants. The order (skip or pool, lock, checksum table, compare,
migrate, record, begin, statements, rollback) matches `NewDB`, `migrateAndVerify` and
`TxQueriesTx`. The compare step that can stop before `migrate` is not drawn; the prose has it.

## Open questions check

Question 1 is real. Question 2 is false (claim 41). Question 3 is real: the `hint` constant is
appended to both the mismatch error and a migrate error, and it names both causes.

## Required fixes

1. Open question 2: delete it. At the pin `.claude/CLAUDE.md` gives `./scripts/test-db.sh test`
   as the recommended command, which is the working one.
2. Rule 8. Old: `Its cleanup calls Rollback, so nothing the test wrote survives.` New:
   `It returns a function that calls Rollback; the caller defers it, so nothing the test wrote survives. The helper registers nothing with t.Cleanup.`
3. Rule 18: cite the substring `GHD_TEST_PORT=5432 is the dev stack's port` for the refusal.
4. Configuration, `TEST_DATABASE_URL`: add `and six other test files that open their own connection`.
5. Add gaps 1 and 4.

## What I could not check

- No database-backed test was run (another agent uses the shared database). Bodies were read.
- `NewSoftKey` was checked for existence only.
