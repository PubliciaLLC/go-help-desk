---
title: "Code map: backend/internal/testutil"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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

This package holds the helpers that integration tests use to reach a real Postgres database: a shared test database with migrations applied, a per-test transaction that rolls back, a database of a test's own that is dropped afterwards, a check that refuses to run tests against a database whose migrations differ from this tree or that golang-migrate skipped, a joining transaction runner for tests that need a change and its events in one transaction, a software WebAuthn key, and two test seams (a forced query plan and a wait for reply search). The URL is read through the sub-package `testutil/dbenv`, which also holds the CI rule. `NewDB` and `NewIsolatedDB` ask `dbenv.URL` for the URL, so they skip the test when `TEST_DATABASE_URL` is unset on a developer machine, and fail it when it is unset under `CI=true` unless the job set `TEST_DATABASE_OPTIONAL=1` (#739) (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB) (src: backend/internal/testutil/dbenv/dbenv.go#URL). The package comment in `testdb.go` still says "Tests are skipped when TEST_DATABASE_URL is not set", which is the developer-machine half of the rule.

It is test support only. Nothing in non-test code imports it; the import graph at the pinned sha lists no importer among the non-test files (every file that imports it is a `_test.go` file) (`go list -f '{{.Imports}}'` over `./...`). Its own imports of this module, per `go list`, are `internal/database`, `internal/database/auditstore`, `internal/database/replyindex`, `internal/database/ticketstore`, `internal/dbgen`, `internal/domain/audit`, `internal/domain/notification`, `internal/domain/ticket` and `internal/testutil/dbenv`. Outside the module it uses `pgx`, `google/uuid` and `go-webauthn`. The sub-package `testutil/dbenv` imports only the standard library (`os`, `testing`), on purpose: `testutil` imports `internal/database`, so an internal test in package `database` cannot import `testutil` without a cycle, and it imports `dbenv` instead (src: backend/internal/testutil/dbenv/dbenv.go#URL).

## Imports

- Allowed by [[layering-and-dependencies]]: the package sits at the edge, and only test code imports it. It is the one place where a test helper may reach the database packages.
- Forbidden for production code: any non-test package importing `testutil`. The measured graph has none.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `DB` | type | A pool, a `*sql.DB` and generated queries over the shared test database (src: backend/internal/testutil/testdb.go#DB). |
| `NewDB` | func | Gets the URL from `dbenv.URL(t)` (so the test skips or fails as the next section says), opens it with `database.New(ctx, dsn, "go-help-desk-test")`, so the pool's `application_name` is `go-help-desk-test` (src: backend/internal/database/db.go#New). It runs `migrateAndVerify` with `database.MigrationFiles()`, and returns the `DB` and a closer that closes the `*sql.DB` and the pool (src: backend/internal/testutil/testdb.go#NewDB). |
| `TxQueries`, `TxQueriesTx` | func | Begins a transaction on the shared database and returns queries over it, and a rollback. A test that writes uses these so that its writes disappear (src: backend/internal/testutil/testdb.go#TxQueries) (src: backend/internal/testutil/testdb.go#TxQueriesTx). |
| `NewIsolatedDB` | func | Gets the URL from `dbenv.URL(t)`, connects with `sql.Open("pgx", ...)`, creates a database named `ghd_iso_` plus 11 hex characters (the first 12 characters of a UUID with its one hyphen removed), replaces the path of the URL with the new name, migrates it through `migrateAndVerify`, and drops it at cleanup with `DROP DATABASE IF EXISTS ... WITH (FORCE)`, after closing its own pool (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB). Its pool is opened with the same application name as `NewDB`, `go-help-desk-test` (src: backend/internal/database/db.go#New). Used when a test must commit into a table other tests share. |
| `dbenv.URL` | func | Returns `TEST_DATABASE_URL` for a test that needs a database. With no URL it skips the test, or fails it under `CI=true` unless `TEST_DATABASE_OPTIONAL=1` (src: backend/internal/testutil/dbenv/dbenv.go#URL). |
| `dbenv.decide` | func | The pure rule behind `URL`: given the URL, `CI` and `TEST_DATABASE_OPTIONAL`, return run, skip or fail (src: backend/internal/testutil/dbenv/dbenv.go#decide). |
| `migrateAndVerify` | func | Stores a checksum per migration version in the test database and refuses to migrate when a recorded checksum differs from this tree's file, or when this tree has a version the table never saw that sits below a recorded version in a database already at or past it (a skipped migration, #545). It holds an advisory lock for the whole sequence (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify). |
| `schemaAt` | func | The version golang-migrate has the database at: `max(version)` of `schema_migrations`, or 0 when that table does not exist (src: backend/internal/testutil/migrationcheck.go#schemaAt). |
| `JoiningTxRunner`, `NewJoiningTxRunner`, `JoiningTxRunner.InTx` | type, func, method | Implements `ticket.Atomic` without beginning or committing a transaction: it runs one function with a ticket store, an audit store and the notification changes over the queries of the test's own rolled-back transaction, and hands the events to a sink. A sink error fails the change. A test that uses it does not exercise commit or rollback (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx). |
| `SoftKey`, `NewSoftKey`, `SoftKey.Register`, `SoftKey.Assert`, `SoftKey.PublicKey` | type, func, method | A software WebAuthn authenticator for passkey tests: it registers a key for a relying-party id and origin, and signs assertions; `PublicKey` gives the COSE key a registration would have stored (src: backend/internal/testutil/softkey.go#SoftKey) (src: backend/internal/testutil/softkey.go#SoftKey.Register) (src: backend/internal/testutil/softkey.go#SoftKey.Assert). |
| `ForceRescannedBatchPlan` | func | Sets six planner switches off with `SET LOCAL` so that a query takes a rescanned batch plan. A seam for a test of a query's behaviour under that plan (src: backend/internal/testutil/badplan.go#ForceRescannedBatchPlan). |
| `EnsureReplySearchReady` | func | Runs the reply-search backfill until `replyindex.Ready` reports true, for at most two minutes, and fails the test otherwise (src: backend/internal/testutil/replysearch.go#EnsureReplySearchReady). It uses `NewDB`, so it needs the database. A test database has the reply-search column and trigger but not the indexes, and reply search is skipped until they exist; on a real instance the server builds them after the migration. Call it before the test opens its transaction, because the index build waits for every open transaction. Several packages may call it at once; the runner takes an advisory lock, so one builds and the others wait. |

## When there is no database (#739)

`dbenv.URL` is the only place that reads `TEST_DATABASE_URL`. `decide(url, ci, optional)` returns:

1. run, when the URL is not empty (whatever `CI` says);
2. fail, when the URL is empty, `CI` is exactly `true` and `TEST_DATABASE_OPTIONAL` is not exactly `1`;
3. skip, in every other case (no `CI`, `CI=false`, or `CI=true` with `TEST_DATABASE_OPTIONAL=1`) (src: backend/internal/testutil/dbenv/dbenv.go#decide).

The failure says the job was meant to have a database and names both remedies: set the URL, or set `TEST_DATABASE_OPTIONAL=1` for a job that runs without one on purpose. A value of `TEST_DATABASE_OPTIONAL` other than `1` (for example `0`) does not count (src: backend/internal/testutil/dbenv/dbenv.go#URL). The reason is that a database test that skips itself on a missing URL let a CI job pass with the whole integration suite silently skipped. Two CI steps set `TEST_DATABASE_OPTIONAL: "1"`, because they run without a database on purpose: the "Unit tests" step of the `backend` job in `.github/workflows/ci.yml` and the "Spec tests" step of `.github/workflows/site-openapi.yml` (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145). CONTRIBUTING.md states the rule in the same words (doc: CONTRIBUTING.md, section "Full check").

Eleven test files outside `testutil` call `dbenv.URL` directly, because they need the URL itself and not an opened database (three tests of the `database` package itself: `db_test.go`, `migrate_report_test.go` and `migrate_older_source_test.go`; `database/outboxstore/split_retry_test.go`; two `database/userstore` tests, `narrow_writes_test.go` and `last_admin_race_test.go`; `cmd/server/secrets_key_test.go`, `cmd/server/resetfactors_test.go` and `cmd/server/emailtwins_test.go`; and `server/handler_ccs_refusals_test.go` and `server/reporter_limits_test.go`) (src: backend/internal/testutil/dbenv/dbenv.go#URL). A test pins that no other file reads the variable: (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL) walks every `.go` file under `backend/` (skipping the `dbenv` directory) and fails on any line that matches `os.Getenv("TEST_DATABASE_URL")` or `os.LookupEnv("TEST_DATABASE_URL")`.

## The shared database and its check

`migrateAndVerify` is the part a rebuilder most needs to reproduce. Its comment gives the reason: `golang-migrate` records only a version number, so two branches that each add migration 29 see "version 29, nothing to do" on a database the other branch migrated. The check stores a checksum per version and refuses a mismatch before it migrates. The advisory lock serialises the whole sequence across the packages that `go test ./...` runs in parallel (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify). The sequence, under the lock `pg_advisory_lock(hashtext('ghd testutil migrations'))` taken on one pooled connection and released at the end on a context that survives cancellation:

1. Create `testutil_migration_checksums` (`version BIGINT PRIMARY KEY`, `file TEXT NOT NULL`, `sha256 TEXT NOT NULL`) if it does not exist, and read every row.
2. For each `*.up.sql` file in the tree's file system, sorted by name, hash the body with SHA-256. A version with no recorded row is new and is held for later. A version whose recorded hash differs is a mismatch, listed with both file names and the first 12 hex characters of both hashes. A recorded version that this tree lacks is not a mismatch.
3. If there is any mismatch, return the error and migrate nothing. The message says golang-migrate records only the version number and names the usual cause (src: backend/internal/testutil/migrationcheck.go#hint): another branch or worktree ran the suite against the same database, or a migration was edited after it was applied, and the remedy is `./scripts/test-db.sh down` with the same `GHD_TEST_INSTANCE`.
4. Otherwise (no mismatch and no skipped version) run `database.Migrate(ctx, database.MigrateURL(dsn))`, then insert the rows for the new versions in one statement (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify). The check hashes the file system passed in; `database.Migrate` always applies the embedded migrations, so the check and the migration can see different sets if a caller passes another file system.

While it reads the files, step 2 also notes the highest recorded version (`top`) and, for each new version below `top`, remembers that it was "passed". After the mismatch check (step 3) and before it migrates, the function refuses any passed version at or below the schema version `schemaAt` reads from `schema_migrations`. The reason is that golang-migrate applies only versions above the one a database is at, so a migration number that another tree's database has already moved past would be skipped for good and the tests would fail on a missing column. The error names the schema version, the skipped files, `top` and the file it was recorded from, then the same `hint`. A refused version is not recorded, so every later run refuses it again (#545) (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded).

The first tree to see a version records it, so adding a migration on top of a recorded database (a version above every recorded one) passes, and the same tree again passes. A database the server migrated, with no checksum rows at all, passes and is recorded on that run. A version above `top` that the server applied before the suite ran is recorded on the next run, and the count of rows afterwards equals the count before the rows were deleted (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MigratedOutsideTheSuitePasses) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_UnrecordedTopVersionsPass). The migration tree has gaps (000048 and 000086 are absent), and a recorded version the tree lacks, such as `000048_api_keys_created_by.up.sql`, is not a mismatch (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify).

Migration history and the conventions are in [[migration-history]] and [[schema-conventions]].

## Who calls it

Measured at the pinned sha with `grep -rl` over `backend/`; the counts are of files and are a measurement, not a rule.

- 190 test files import `internal/testutil`. By helper: `NewDB` 105 files, `NewIsolatedDB` 91, `TxQueries` 39, `TxQueriesTx` 48, `NewSoftKey` 9, `EnsureReplySearchReady` 7, `ForceRescannedBatchPlan` 4 (`database/guest_token_batch_test.go`, `database/auditstore/purge_test.go`, `database/outboxstore/outboxstore_test.go`, `database/ratelimitstore/store_test.go`) and `NewJoiningTxRunner` 3 (`server/server_test.go`, `server/notify/webhook_placement_pg_test.go`, `database/database_test.go`).
- 11 test files outside `testutil` call `dbenv.URL` directly (see the previous section).
- No non-test file calls it.

## Tests

The tests of this package are listed by name. They were read at the pinned sha, and none was run for this note.

- (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide): seven cases of the rule: URL set with or without `CI=true` runs; no URL with no `CI` or `CI=false` skips; no URL with `CI=true` fails; `TEST_DATABASE_OPTIONAL=1` turns that failure into a skip; `TEST_DATABASE_OPTIONAL=0` does not. Needs no database.
- (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL): the walk described above. Needs no database.
- (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify): a table of six: the same tree twice passes; a recorded version the tree lacks is not a mismatch; another branch's migration under the same number is named (with "another branch or worktree"); a migration edited after it was applied is named (with "edited after it was applied"); a lower version another tree migrated past (a version 77 the other tree lacked) is named with "never applies a version below"; and a recorded `000048` file this tree lacks is not a mismatch.
- (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ConcurrentFirstUse) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_WaitsForTheLock) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ReleasesTheLock): a new migration on a recorded database passes, concurrent first use is serialised by the lock, a second caller waits for the lock, a mismatch migrates nothing, and the lock is released. Three more tests (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MigratedOutsideTheSuitePasses) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_UnrecordedTopVersionsPass) pin that a refused skipped version is not recorded (the second call refuses it again and no row for version 77 exists), that a database migrated outside the suite passes, and that unrecorded versions above every recorded one are recorded on the next run. These get a database of their own through `freshDSN`, which reads the URL with `dbenv.URL` (so they fail under `CI=true` with no URL) and creates a `ghd_migcheck_` database.
- (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange) (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_NoSinkAndNoEventsAreNotErrors): the joining runner. Both tests build `NewJoiningTxRunner(nil, ...)` with fakes and open no database.

## Chapters it serves

- [[backend-integration-tests]]: how the suites are run and what each helper does.
- [[testing-strategy]]: the rules for database tests in this repository.
- [[schema-conventions]] and [[migration-history]]: what the migration check protects.
- [[passkeys]]: the software key.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Environment: `TEST_DATABASE_URL` in [[env-vars]] (C4); `CI` and `TEST_DATABASE_OPTIONAL` are read by the test helper only, never by the server

## Open questions

> [!question] `EnsureReplySearchReady` uses `NewDB` and runs the reply-search backfill (`replyindex`) to completion inside a test. The package comment says the helpers are for tests that "require a real PostgreSQL database"; this one also runs the server's background fill, in the foreground, and waits for it. Recorded so a rebuilder knows the helper blocks for as long as the backfill takes, up to two minutes.

