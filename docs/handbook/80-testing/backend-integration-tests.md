---
title: Backend integration tests
type: note
area: testing
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/testutil/**
  - backend/internal/server/server_test.go
  - backend/internal/server/setup_isolated_test.go
  - backend/internal/database/database_test.go
  - backend/internal/database/migrate.go
  - backend/internal/database/replyindex/replyindex.go
  - docker/docker-compose.test.yml
  - scripts/test-db.sh
design_sections:
  - Tests that define done
  - "9. Tests"
migrations: []
openapi_tags: []
aliases: [TEST_DATABASE_URL, test database, testutil]
---
# Backend integration tests

Go tests that touch the database run against a real PostgreSQL 17 instance. The helpers in
`backend/internal/testutil` open a pool to it, apply every migration, and give each test either
a transaction that is rolled back at the end or a database of its own that is dropped at the
end. A test that runs the whole HTTP stack uses the same helpers. This note covers the harness,
the database that backs it, and the checksum check that stops two branches from sharing a
database by mistake. The parity matrix uses the same harness and is described in
[[parity-harness]].

**Spec:** `DESIGN.md`, sections "Tests that define done" and "9. Tests". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `testutil` helpers; the test database and its script; the migration checksum; how the HTTP harness in `internal/server` is built on the helpers; the CI step.
Out: the parity matrix ([[parity-harness]]); the test layers and the rule that tests come first ([[testing-strategy]]); guard scripts ([[test-guards]]).

## Concepts

- Test database: a throwaway PostgreSQL 17 instance started by Docker Compose. See the Configuration section.
- Rolled-back transaction: the per-test transaction that a write in a test runs in, unless the test uses an isolated database.
- Committed write: a write that must be visible to other sessions, such as an outbox row that another package's test would read. Such a test uses an isolated database. See [[glossary#Outbox]].
- Isolated database: a database created for one test and dropped at its end, for a test that must commit.
- Migration checksum: a SHA-256 of each migration file, recorded in the test database the first time a tree applies it.

## Data

| Table | Role here | Data note |
|---|---|---|
| `testutil_migration_checksums` | Created by the suite in the test database. Holds `version`, `file` and `sha256` for each migration applied. Only the `testutil` package refers to it. | none |

The application tables are created by the migration files in `backend/internal/database/migrations`, which [[migration-history]] describes.

## Rules

1. `testutil.NewDB` skips the test when `TEST_DATABASE_URL` is empty. (src: backend/internal/testutil/testdb.go#NewDB)
2. `testutil.NewDB` opens a pool with `database.New`, passing the application name `go-help-desk-test` (sent as `application_name`, so the test connections show under that name in `pg_stat_activity`), runs the checksum check and the migrations, and returns the pool, a `database/sql` handle and a `dbgen.Queries` bound to that handle. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/testdb.go#DB) (src: backend/internal/database/db.go#New)
3. `migrateAndVerify` takes a session-level advisory lock keyed by `hashtext('ghd testutil migrations')` before it touches the database. It releases the lock when it returns. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ReleasesTheLock)
4. `migrateAndVerify` creates `testutil_migration_checksums` if it does not exist, then reads every row. It compares each `*.up.sql` file of the tree with the recorded SHA-256 for that version. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
5. When a recorded version has a different hash from the tree's file, `migrateAndVerify` returns an error before it runs any migration. The error names the version, both file names and the first 12 hex characters of each hash. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched)
6. A version that is recorded but absent from the tree is not an error. The check only compares versions that both sides have. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
7. A version the tree has and the database does not is recorded after the migrations run. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
8. `testutil.TxQueriesTx` begins a transaction on the shared pool and returns the queries, the `database/sql` transaction and a function that calls `Rollback`. The helper registers nothing with `t.Cleanup`; the caller defers the function, so nothing the test wrote survives. (src: backend/internal/testutil/testdb.go#TxQueriesTx)
9. `testutil.TxQueries` is `TxQueriesTx` without the transaction handle. (src: backend/internal/testutil/testdb.go#TxQueries)
10. `testutil.NewIsolatedDB` creates a database named with the prefix `ghd_iso_` and a random part, on the server in `TEST_DATABASE_URL`. It migrates it with the same checksum check and returns a handle to it. Its cleanup drops it with `WITH (FORCE)`. (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)
11. `server_test.go` builds the HTTP harness on `testutil.NewDB` and a rolled-back transaction, and wraps the transaction in a recorder that counts statements. (src: backend/internal/server/server_test.go#newHarnessMode)
12. `newCommittedHarness` builds the HTTP harness on an isolated database with no transaction, so every write commits and requests can run at the same time. (src: backend/internal/server/server_test.go#newCommittedHarness)
13. `testutil.NewJoiningTxRunner` is a test-only `ticket.Atomic`. It runs the change in the caller's transaction, neither commits nor rolls back, and passes each event to a sink. If the sink returns an error, the change returns that error. (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx) (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange)
14. `testutil.ForceRescannedBatchPlan` runs `SET LOCAL` on six planner switches (`enable_hashjoin`, `enable_mergejoin`, `enable_material`, `enable_memoize`, `enable_hashagg`, `enable_sort`) set to `off`. The helper's comment says this steers the planner away from every plan that would run a batch statement's `LIMIT` subquery once, so the plan that re-runs it is the one left. The settings end with the transaction. (src: backend/internal/testutil/badplan.go#ForceRescannedBatchPlan)
15. `testutil.EnsureReplySearchReady` builds the reply-search indexes on its own `NewDB` connection, then fails the test if `replyindex.Ready` says they are not ready. It must run before the test opens its transaction, because the index build waits for every open transaction. (src: backend/internal/testutil/replysearch.go#EnsureReplySearchReady) (src: backend/internal/database/replyindex/replyindex.go#Ready)
16. `testutil.NewSoftKey` makes a software WebAuthn authenticator bound to one relying party. A test chooses the signature counter. (src: backend/internal/testutil/softkey.go#NewSoftKey)
17. `scripts/test-db.sh` starts `docker/docker-compose.test.yml`, which runs `postgres:17-alpine` with database `helpdesk_test`, user and password `helpdesk`, and a tmpfs data directory. (src: docker/docker-compose.test.yml:28) (src: docker/docker-compose.test.yml:43)
18. The test database listens on `127.0.0.1` at `GHD_TEST_PORT`, which defaults to 5433. The script refuses port 5432, the development port. (src: docker/docker-compose.test.yml:39) (src: scripts/test-db.sh#"GHD_TEST_PORT must be a port number") (src: scripts/test-db.sh#"GHD_TEST_PORT=5432 is the dev stack's port")
19. A named instance (`GHD_TEST_INSTANCE`) gets its own Compose project and a port that is picked at start. A pinned port is refused without an instance name, because the shared database would be recreated. (src: scripts/test-db.sh#"GHD_TEST_PORT needs GHD_TEST_INSTANCE")
20. The test database runs with `fsync=off` and `synchronous_commit=off`. The compose file says these settings buy almost no time and are kept only because the database is thrown away. (src: docker/docker-compose.test.yml:53)
21. CI starts the same compose file and sets `TEST_DATABASE_URL` to `postgres://helpdesk:helpdesk@127.0.0.1:5433/helpdesk_test?sslmode=disable` for the race-enabled runs: the `backend` job for every package except `./internal/server` (line 200 sets the variable, line 207 runs the race-enabled `go test`), and each `server` leg for its shard (line 280 sets it, line 286 runs it). (src: .github/workflows/ci.yml:195) (src: .github/workflows/ci.yml:200) (src: .github/workflows/ci.yml:207) (src: .github/workflows/ci.yml:280) (src: .github/workflows/ci.yml:286) The `coverage` job (advisory, ci.yml:352) also starts the database and runs every package without `-race`.
22. Both HTTP harness builders, `newHarnessMode` (called by `newCommittedHarness` on an isolated database, and by `newHarnessOn`, which takes the database opener as an argument) and `newBareHarnessMode`, open the user, admin and auth stores with `WithKey(harnessAtRestKey(t))`. That key is derived from one fixed test secret, so the secrets a test writes through those stores are sealed at rest the way the server seals them. (src: backend/internal/server/server_test.go#newHarnessMode) (src: backend/internal/server/server_test.go#newBareHarnessMode) (src: backend/internal/server/settings_atrest_test.go#harnessAtRestKey)
23. `freshTOTPCode` in `server_test.go` returns a code for the current 30-second step, or for the next step when the account's `users.totp_last_step` already holds the current one (the replay protection of TOTP codes). It fails the test when the step it would return is more than one step ahead of the clock, which happens when the account has already used the next step; a test that needs a third code in one window must be restructured. It reads the row by `mfa_fp` through the test's transaction or its database handle. No test pins this helper; it is used by the MFA tests. (src: backend/internal/server/server_test.go#freshTOTPCode)

## Edge cases

1. Two branches number a migration the same and share a database. The second tree to run fails with the version, both file names and "another branch or worktree", and migrates nothing. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched)
2. A migration is edited after it was applied. The check names the version and says the file was "edited after it was applied". (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
3. A new migration is added on top of a recorded database. The check passes. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses)
4. Thirty-two callers run the check at once on a fresh database. None fails. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ConcurrentFirstUse)
5. A second session holds the migration lock. The check waits for it and does not return early. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_WaitsForTheLock)
6. A test commits a user to the shared database and deletes it in a deferred statement. While the test runs, other packages' tests that share the database can see the row. `TestSetup_IgnoresUsersCommittedToTheSharedDatabase` does this on purpose. It uses `NewDB`, not `NewIsolatedDB`, despite its file name. (test: backend/internal/server/setup_isolated_test.go#TestSetup_IgnoresUsersCommittedToTheSharedDatabase) > [!question] This test commits to the shared database, which contradicts the rolled-back rule in CLAUDE.md. The file name says "isolated". Which is the intent?
7. `GHD_TEST_PORT` is set without `GHD_TEST_INSTANCE`. The script exits with an error and starts nothing. (src: scripts/test-db.sh#"GHD_TEST_PORT needs GHD_TEST_INSTANCE") > [!question] No test pins this. The script is shell and has no test.

## Flows

```mermaid
sequenceDiagram
    participant T as Go test
    participant U as testutil
    participant P as PostgreSQL
    T->>U: NewDB(t)
    alt TEST_DATABASE_URL empty
        U-->>T: t.Skip
    else set
        U->>P: pool, advisory lock
        U->>P: create checksum table, read checksums
        U->>P: migrate, record new versions
        U-->>T: DB
        T->>U: TxQueriesTx(t, db)
        U->>P: BEGIN
        T->>P: statements of the test
        T->>U: cleanup
        U->>P: ROLLBACK
    end
```

Caption: one Go test against the shared database, from the helpers. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/testdb.go#TxQueriesTx)

## Interfaces

### REST

Not applicable: the harness calls the routes through `httptest`, and defines none.

### MCP tools

Not applicable: no tool is defined here.

### UI

Not applicable: no page is defined here.

## Configuration

The variables below belong to the test tooling. None of them is read by `backend/internal/config`, so none is in [[env-vars]].

| Name | Read by | Default | Effect |
|---|---|---|---|
| `TEST_DATABASE_URL` | `testutil.NewDB`, `testutil.NewIsolatedDB`, the checksum tests, and eleven other test files that read it through `internal/testutil/dbenv` (`internal/database/db_test.go`, `internal/database/migrate_older_source_test.go`, `internal/database/migrate_report_test.go`, `internal/database/userstore/narrow_writes_test.go`, `internal/database/userstore/last_admin_race_test.go`, `internal/database/outboxstore/split_retry_test.go`, `internal/server/reporter_limits_test.go`, `internal/server/handler_ccs_refusals_test.go`, `cmd/server/resetfactors_test.go`, `cmd/server/secrets_key_test.go`, `internal/testutil/migrationcheck_test.go`) | unset: integration tests skip; under `CI=true` they fail unless `TEST_DATABASE_OPTIONAL=1` is set | The database the suite migrates. Pointing it at the development database migrates that database. (src: backend/internal/testutil/testdb.go#NewDB) |
| `TEST_DATABASE_OPTIONAL` | `internal/testutil/dbenv` (the skip-or-fail decision) | unset: under `CI=true` a database test with no URL fails | `1` lets such a test skip. Set only in the two workflow steps that run without a database on purpose: the CI unit-test step and the site OpenAPI spec tests. A dropped `env:` block in an integration step is what it exists to catch. (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145) |
| `GHD_UPDATE_GOLDEN` | `internal/server/notify/golden_test.go` | unset | Rewrites the notification golden files. (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride) |
| `BENCH_LIST` | `internal/database/ticketlist_scale_test.go` | unset | Enables the ticket-list scale test. (test: backend/internal/database/ticketlist_scale_test.go#TestListScale) |
| `GHD_TEST_MAIN_ARGS` | `cmd/server/args_test.go` | unset | When set, the test process runs `main` with these arguments; the stray-argument test starts a child process with it set. (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument) |
| `GHD_TEST_INSTANCE` | `scripts/test-db.sh` | unset: the shared `ghd-test` project | Names a separate Compose project and port, so two runs do not share a database. (src: scripts/test-db.sh#"GHD_TEST_INSTANCE must be lowercase") |
| `GHD_TEST_PORT` | `scripts/test-db.sh`, compose file | 5433 | The host port of the test database. Refused without an instance name, and refused at 5432. (src: docker/docker-compose.test.yml:39) |

## Events and audit

Not applicable: the harness writes no event. Writes a test makes are rolled back, or land in a database that is dropped.

## Security notes

- The test database role and password are the fixed values `helpdesk`. The port is bound to `127.0.0.1`. (src: docker/docker-compose.test.yml:39)
- `scripts/test-db.sh` overwrites `TEST_DATABASE_URL` with the URL of the test database, so a value exported in the shell does not reach the suite through the script. (src: scripts/test-db.sh#"export TEST_DATABASE_URL")
- The `NewIsolatedDB` drop uses `WITH (FORCE)`, which ends any connection still open to the database. (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)

## Tests that pin it

- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify`: the table of cases for the checksum check, including a recorded version the tree lacks, a changed migration and a second branch's migration under the same number.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched`: a mismatch returns an error that names the version, and `schema_migrations` and `users` do not exist afterwards.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ReleasesTheLock`: the advisory lock is free after the check returns.
- `backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange`: a sink error fails the change. This test uses no database.
- `backend/internal/server/setup_isolated_test.go#TestSetup_IgnoresUsersCommittedToTheSharedDatabase`: setup ignores a user committed by another test (see Edge cases 6).

### Running the suite with `scripts/test-db.sh`

The script takes one command: `up` (start the test database), `test [args]` (start it if needed and run `go test` with the arguments; the database stays up), `once [args]` (as `test`, then tear the database down, even when the suite fails or the run is interrupted), `down`, `url` (print the test database URL) and `psql`. Each instance (`GHD_TEST_INSTANCE`) records its port in `${TMPDIR:-/tmp}/ghd-test-db-<instance>.port`, so `url`, `test` and `down` run separately find the same port. On macOS the script starts colima when no Docker daemon answers, and stops it at the end only when it was the one that started it; a marker file in `${TMPDIR:-/tmp}` records that. (src: scripts/test-db.sh#"ghd-test-db-$instance")

No test pins the rollback in `TxQueriesTx` directly. Rollback is the premise of every database test, not an assertion of any one of them.

## Rebuild checklist

- [ ] C1 The checksum table is listed above. No application table is read by the harness.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no tool.
- [ ] C4 Test variables are listed in Configuration.
- [ ] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no events.
- [ ] C7 Not applicable: no UI.
- [ ] C8 Pinning tests are named above.
- [ ] C9 Related ADR: none.
- [ ] C10 Open questions below.
- [ ] C11 Facts stated above.
- [ ] Feature-specific: to run the suite, a rebuilder needs Docker or colima, `scripts/test-db.sh test`, and the `go test` arguments.

## Open questions

> [!question] Edge case 6: the shared-database commit in `setup_isolated_test.go` is not rolled back. Is there an agreed exception to the rule in CLAUDE.md?

> [!question] The migration-check error message says the usual cause is "another branch or worktree ran the suite against the same database". Edge case 2 shows the same message for an edited file. Neither message is pinned beyond the substrings the tests check.
