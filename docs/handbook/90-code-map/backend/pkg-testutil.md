---
title: "Code map: backend/internal/testutil"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/testutil/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [testutil package, test helpers code map]
---
# Code map: backend/internal/testutil

`backend/internal/testutil`

## Responsibility

This package holds the helpers that integration tests use to reach a real Postgres database: a shared test database with migrations applied, a per-test transaction that rolls back, a database of a test's own that is dropped afterwards, a check that refuses to run tests against a database whose migrations differ from this tree, a joining transaction runner for tests that need a change and its events in one transaction, a software WebAuthn key, and two test seams (a forced query plan and a wait for reply search). The URL is read through the sub-package `testutil/dbenv`, which also holds the CI rule. `NewDB` and `NewIsolatedDB` skip the test when `TEST_DATABASE_URL` is unset (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB).

It is test support only. Nothing in non-test code imports it; the measured import graph at the pinned sha lists no importer among the non-test packages (`go list -f '{{.Imports}}'` over `./...`). Its own imports, per `go list`, are `internal/database`, `internal/database/auditstore`, `internal/database/replyindex`, `internal/database/ticketstore`, `internal/dbgen`, `internal/domain/audit`, `internal/domain/notification` and `internal/domain/ticket`.

## Imports

- Allowed by [[layering-and-dependencies]]: the package sits at the edge, and only test code imports it. It is the one place where a test helper may reach the database packages.
- Forbidden for production code: any non-test package importing `testutil`. The measured graph has none.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `DB` | type | A pool, a `*sql.DB` and generated queries over the shared test database (src: backend/internal/testutil/testdb.go#DB). |
| `NewDB` | func | Opens `TEST_DATABASE_URL` with `database.New(ctx, dsn, "go-help-desk-test")`, so the pool's `application_name` is `go-help-desk-test` (src: backend/internal/database/db.go#New). It runs `migrateAndVerify` with `database.MigrationFiles()`, and returns the `DB` and a closer. It skips the test when the variable is unset (src: backend/internal/testutil/testdb.go#NewDB). |
| `TxQueries`, `TxQueriesTx` | func | Begins a transaction on the shared database and returns queries over it, and a rollback. A test that writes uses these so that its writes disappear (src: backend/internal/testutil/testdb.go#TxQueries) (src: backend/internal/testutil/testdb.go#TxQueriesTx). |
| `NewIsolatedDB` | func | Creates a database named `ghd_iso_` plus 11 hex characters (the first 12 characters of a UUID with its one hyphen removed), migrates it, and drops it at cleanup with `WITH (FORCE)` (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB). Its pool is opened with the same application name as `NewDB`, `go-help-desk-test` (src: backend/internal/database/db.go#New). Used when a test must commit into a table other tests share. |
| `migrateAndVerify` | func | Stores a checksum per migration version in the test database and refuses to migrate when a recorded checksum differs from this tree's file. It holds an advisory lock for the whole sequence (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify). |
| `JoiningTxRunner`, `NewJoiningTxRunner`, `JoiningTxRunner.InTx` | type, func, method | Implements `ticket.Atomic` without beginning or committing a transaction: it runs one function with a ticket store, an audit store and the notification changes over the queries of the test's own rolled-back transaction, and hands the events to a sink. A sink error fails the change. A test that uses it does not exercise commit or rollback (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx). |
| `SoftKey`, `NewSoftKey`, `SoftKey.Register`, `SoftKey.Assert`, `SoftKey.PublicKey` | type, func, method | A software WebAuthn authenticator for passkey tests: it registers a key for a relying-party id and origin, and signs assertions; `PublicKey` gives the COSE key a registration would have stored (src: backend/internal/testutil/softkey.go#SoftKey) (src: backend/internal/testutil/softkey.go#SoftKey.Register) (src: backend/internal/testutil/softkey.go#SoftKey.Assert). |
| `ForceRescannedBatchPlan` | func | Sets six planner switches off with `SET LOCAL` so that a query takes a rescanned batch plan. A seam for a test of a query's behaviour under that plan (src: backend/internal/testutil/badplan.go#ForceRescannedBatchPlan). |
| `EnsureReplySearchReady` | func | Runs the reply-search backfill until `replyindex.Ready` reports true, for at most two minutes, and fails the test otherwise (src: backend/internal/testutil/replysearch.go#EnsureReplySearchReady). It uses `NewDB`, so it needs the database. |

## The shared database and its check

`migrateAndVerify` is the part a rebuilder most needs to reproduce. Its comment gives the reason: `golang-migrate` records only a version number, so two branches that each add migration 29 see "version 29, nothing to do" on a database the other branch migrated. The check stores a checksum per version and refuses a mismatch before it migrates. The advisory lock serialises the whole sequence across the packages that `go test ./...` runs in parallel (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify). The error text names the usual cause, another branch or worktree running against the same database (src: backend/internal/testutil/migrationcheck.go#hint).

Migration history and the conventions are in [[migration-history]] and [[schema-conventions]].

## Who calls it

- Test files in `internal/*` and `internal/server` and its subpackages call `NewDB`, `TxQueries`, `NewIsolatedDB` and `NewJoiningTxRunner`. The count of such files is not measured here; `grep -l testutil` over the tests is the method.
- No non-test file calls it.

## Tests

Names only; the bodies of these tests were not read for this note, and none was run.

- (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_WaitsForTheLock): the check, the refusal and the lock. These need `TEST_DATABASE_URL`.
- (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange) (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_NoSinkAndNoEventsAreNotErrors): the joining runner. Both tests build `NewJoiningTxRunner(nil, ...)` with fakes and open no database (`txrunner_test.go`).

## Chapters it serves

- [[backend-integration-tests]]: how the suites are run and what each helper does.
- [[testing-strategy]]: the rules for database tests in this repository.
- [[schema-conventions]] and [[migration-history]]: what the migration check protects.
- [[passkeys]]: the software key.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed (the count is not measured here)
- [ ] Tests named
- [ ] Chapters linked
- [ ] Environment: `TEST_DATABASE_URL` in [[env-vars]] (C4)

## Open questions

> [!question] `EnsureReplySearchReady` uses `NewDB` and runs the reply-search backfill (`replyindex`) to completion inside a test. The package comment says the helpers are for tests that "require a real PostgreSQL database"; this one also runs the server's background fill, in the foreground, and waits for it. Recorded so a rebuilder knows the helper blocks for as long as the backfill takes, up to two minutes.

`ForceRescannedBatchPlan` has four callers, all test files: `database/guest_token_batch_test.go`, `database/auditstore/purge_test.go`, `database/outboxstore/outboxstore_test.go` and `database/ratelimitstore/store_test.go`.
