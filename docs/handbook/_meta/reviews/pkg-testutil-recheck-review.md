---
title: "Review: pkg-testutil (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-testutil (recheck)

Second-pass accuracy review of [[pkg-testutil]] at the pinned commit, after the fixes for the first review ([[pkg-testutil-review]]). Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS.** No WRONG and no IMPRECISE claim. The three first-round fixes are applied and each is true in the code. The fixer also closed the three first-round gaps (`SoftKey.PublicKey`, the four callers of `ForceRescannedBatchPlan`, the statement that the two runner tests open no database), and all three additions are true. Two small additions are suggested below; neither is required.

Counts: 20 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: every non-test file of the package read whole at the worktree HEAD (the pinned commit): `testdb.go`, `isolateddb.go`, `migrationcheck.go`, `txrunner.go`, `badplan.go`, `replysearch.go`; `softkey.go` and the two test files at declaration level. Imports with `go list`; callers of `ForceRescannedBatchPlan` with grep. No Go test was run.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | `NewIsolatedDB`: 11 hex characters, not 12 | yes | `"ghd_iso_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")`: 8 hex, a hyphen, 3 hex |
| 2 | `JoiningTxRunner` begins and commits nothing | yes | `InTx` calls `fn(ticketstore.New(r.q), auditstore.New(r.q), changes)` on the queries it was given; type comment: "without beginning or committing one of its own" |
| 3 | `EnsureReplySearchReady` runs the fill in the foreground | yes | `p.Run(runCtx)` in the calling goroutine, then `replyindex.Ready` |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `DB`: a pool, a `*sql.DB` and generated queries | TRUE | three fields | none |
| 2 | `NewDB` opens `TEST_DATABASE_URL`, runs `migrateAndVerify` with `database.MigrationFiles()`, returns the `DB` and a closer, skips when unset | TRUE | body | none |
| 3 | `TxQueries` and `TxQueriesTx` begin a transaction and return a rollback | TRUE | `db.SQL.BeginTx`; `tx.Rollback` | none |
| 4 | `NewIsolatedDB` migrates its database and drops it with `WITH (FORCE)` | TRUE | `DROP DATABASE IF EXISTS ... WITH (FORCE)` | none |
| 5 | It is for a test that must commit into a table other tests share | TRUE | function comment (the outbox above all) | none |
| 6 | `migrateAndVerify` stores a checksum per version and refuses a mismatch before it migrates | TRUE | the mismatch error is returned before `database.Migrate` | none |
| 7 | It holds an advisory lock for the whole sequence | TRUE | `pg_advisory_lock(hashtext('ghd testutil migrations'))`, released by a deferred unlock | none |
| 8 | The reason: `golang-migrate` records only a version number | TRUE | function comment | none |
| 9 | The lock serialises across the packages `go test ./...` runs in parallel | TRUE | function comment | none |
| 10 | The error names another branch or worktree as the usual cause | TRUE | `hint` | none |
| 11 | `JoiningTxRunner` implements `ticket.Atomic` (added text) | TRUE | type comment; `InTx` signature | none |
| 12 | A sink error fails the change (added text) | TRUE | `return fmt.Errorf("announcing %s: %w", ...)`; `TestJoiningTxRunner_ASinkErrorFailsTheChange` | none |
| 13 | A test that uses it does not exercise commit or rollback (added text) | TRUE | type comment | none |
| 14 | `SoftKey.PublicKey` gives the COSE key (added text) | TRUE | `softkey.go` line 43; the package imports `webauthncose` | none |
| 15 | `ForceRescannedBatchPlan` sets six planner switches off with `SET LOCAL` | TRUE | six names in the loop | none |
| 16 | `EnsureReplySearchReady`: at most two minutes, fails the test otherwise, uses `NewDB` | TRUE | `context.WithTimeout(ctx, 2*time.Minute)`; `t.Fatalf` | none |
| 17 | The eight internal imports listed (Responsibility) | TRUE | `go list` | none |
| 18 | Both runner tests build `NewJoiningTxRunner(nil, ...)` and open no database (Tests, added text) | TRUE | `txrunner_test.go` has no `NewDB`, no `TEST_DATABASE_URL` | none |
| 19 | The three `TestMigrateAndVerify...` tests need `TEST_DATABASE_URL` (Tests) | TRUE | `freshDSN` skips when it is unset | none |
| 20 | Four callers of `ForceRescannedBatchPlan`, all test files (added text) | TRUE | grep: `database/guest_token_batch_test.go`, `auditstore/purge_test.go`, `outboxstore/outboxstore_test.go`, `ratelimitstore/store_test.go` | none |

## Gaps

- The checksum detail a rebuilder needs is still not stated: SHA-256 of each `*.up.sql` file, keyed by the number before the first underscore, kept in a table named `testutil_migration_checksums`; versions not yet recorded are inserted after the migration runs.
- The import list is of internal packages. The package also imports `pgxpool` and `stdlib` from `pgx/v5`, `uuid`, and two `go-webauthn` protocol packages.
- `migrationcheck_test.go` has six tests; the note names three. The others are `TestMigrateAndVerify_AddingAMigrationPasses`, `TestMigrateAndVerify_ConcurrentFirstUse` and `TestMigrateAndVerify_ReleasesTheLock`.
- `EnsureReplySearchReady` must be called before the test opens its transaction (function comment). Not stated.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- No test was run. The bodies of `softkey.go` and of the `migrationcheck_test.go` tests were not read.
