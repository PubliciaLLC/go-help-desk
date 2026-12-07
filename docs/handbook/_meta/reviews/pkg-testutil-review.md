---
title: "Review: pkg-testutil"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-testutil

Accuracy review of [[pkg-testutil]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**FAIL.**

The helpers are listed and the migration check is described correctly. One number is wrong: an isolated database name has 11 hexadecimal characters after the prefix, not 12. Two descriptions are imprecise. Three defects in 14 sampled claims is over the 10% line. Each fix is one sentence.

Counts: 14 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: every non-test file in `backend/internal/testutil`, `txrunner_test.go`, `migrationcheck_test.go` (names). `go list -f '{{.Imports}}'` was run for the package and for every package in the module.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `NewDB` and `NewIsolatedDB` skip when `TEST_DATABASE_URL` is unset | Responsibility | TRUE | both call `t.Skip` on an empty variable | none |
| 2 | The package's internal imports are the eight listed | Responsibility | TRUE | `go list`: `database`, `database/auditstore`, `database/replyindex`, `database/ticketstore`, `dbgen`, `domain/audit`, `domain/notification`, `domain/ticket` | none |
| 3 | No non-test package imports `testutil` | Responsibility, Imports | TRUE | `go list -f '{{.ImportPath}} {{.Imports}}' ./...` shows no importer | none |
| 4 | `NewDB` runs `migrateAndVerify` with `database.MigrationFiles()` | key table | TRUE | `testdb.go`, `NewDB` | none |
| 5 | `NewIsolatedDB` creates a database named `ghd_iso_` plus 12 hex characters | key table | WRONG | `"ghd_iso_" + strings.ReplaceAll(uuid.NewString()[:12], "-", "")`. The first 12 characters of a UUID string are 8 hex digits, a hyphen and 3 hex digits. With the hyphen removed that is 11 hex characters | see fix 1 |
| 6 | It drops the database at cleanup with `WITH (FORCE)` | key table | TRUE | `DROP DATABASE IF EXISTS ... WITH (FORCE)` | none |
| 7 | `migrateAndVerify` stores a checksum per version, refuses a mismatch before migrating, and holds an advisory lock for the whole sequence | key table, shared database section | TRUE | `pg_advisory_lock(hashtext('ghd testutil migrations'))`, table `testutil_migration_checksums`, mismatch returned before `database.Migrate` | none |
| 8 | The error text names another branch or worktree as the usual cause | shared database section | TRUE | `hint` constant | none |
| 9 | `JoiningTxRunner.InTx` runs one function with the stores and the changes "in one transaction" | key table | IMPRECISE | it begins and commits nothing. Its comment: it runs `fn` "against the caller's existing transaction, without beginning or committing one of its own", so a test that uses it does not exercise commit or rollback. It implements `ticket.Atomic`. The row reads as if the runner opened the transaction | see fix 2 |
| 10 | `ForceRescannedBatchPlan` sets six planner switches off with `SET LOCAL` | key table | TRUE | six names: `enable_hashjoin`, `enable_mergejoin`, `enable_material`, `enable_memoize`, `enable_hashagg`, `enable_sort` | none |
| 11 | `EnsureReplySearchReady` waits at most two minutes and fails the test otherwise | key table | TRUE | `context.WithTimeout(ctx, 2*time.Minute)`, then `t.Fatalf` unless `replyindex.Ready` | none |
| 12 | `EnsureReplySearchReady` "also starts a background worker" | Open questions | IMPRECISE | it calls `p.Run(runCtx)` in the test's own goroutine and waits for it to return. No goroutine is started. The fill is the server's background job, run here in the foreground | see fix 3 |
| 13 | The `txrunner_test.go` tests "may not need a database; that was not checked further" | Tests | TRUE | checked now: both tests build `NewJoiningTxRunner(nil, ...)` with fakes and never open a database. The hedge can become a statement | none |
| 14 | The three `TestMigrateAndVerify...` tests named exist | Tests | TRUE | `migrationcheck_test.go` has six test functions, including the three named | none |

## Gaps a rebuilder would have to guess

- `SoftKey.PublicKey` is exported and not listed.
- The callers of `ForceRescannedBatchPlan` are four test files: `database/guest_token_batch_test.go`, `auditstore/purge_test.go`, `outboxstore/outboxstore_test.go`, `ratelimitstore/store_test.go`. The second open question can be closed with that list.
- `migrateAndVerify` detail a rebuilder needs: the checksum is SHA-256 of each `*.up.sql` file, keyed by the number before the first underscore, and versions not yet recorded are inserted after the migration runs.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

Sampled citations support their sentences. The statement about `go list` is evidence in prose, which the conventions allow.

## Open questions in the note

The first is misdescribed (claim 12). The second is real and is answered in the gap list.

## Required fixes

1. Key table, `NewIsolatedDB` (claim 5).

Old:

````text
Creates a database named `ghd_iso_` plus 12 hex characters, migrates it, and drops it at cleanup with `WITH (FORCE)`
````

New:

````text
Creates a database named `ghd_iso_` plus 11 hex characters (the first 12 characters of a UUID with its one hyphen removed), migrates it, and drops it at cleanup with `WITH (FORCE)`
````

2. Key table, `JoiningTxRunner` (claim 9).

Old:

````text
Runs one function with a ticket store, an audit store and the notification changes in one transaction, and hands the events to a sink
````

New:

````text
Implements `ticket.Atomic` without beginning or committing a transaction: it runs one function with a ticket store, an audit store and the notification changes over the queries of the test's own rolled-back transaction, and hands the events to a sink. A sink error fails the change. A test that uses it does not exercise commit or rollback
````

3. Open questions, first callout (claim 12).

Old:

````text
this one also starts a background worker. Recorded so a rebuilder knows the helper blocks for as long as the backfill takes, up to two minutes.
````

New:

````text
this one also runs the server's background fill, in the foreground, and waits for it. Recorded so a rebuilder knows the helper blocks for as long as the backfill takes, up to two minutes.
````

## What could not be checked

No test was run. The bodies of the `migrationcheck_test.go` tests were not read.
