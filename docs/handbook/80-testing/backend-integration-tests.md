---
title: Backend integration tests
type: note
area: testing
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/testutil/**
  - backend/internal/server/server_test.go
  - backend/internal/server/setup_isolated_test.go
  - backend/internal/server/settings_atrest_test.go
  - backend/internal/server/viewer_test.go
  - backend/internal/database/migrate.go
  - backend/internal/database/replyindex/replyindex.go
  - docker/docker-compose.test.yml
  - scripts/test-db.sh
  - .github/workflows/ci.yml
  - .github/workflows/site-openapi.yml
design_sections:
  - Tests that define done
  - "9. Tests"
migrations: []
openapi_tags: []
aliases: [TEST_DATABASE_URL, TEST_DATABASE_OPTIONAL, test database, testutil, dbenv]
---
# Backend integration tests

Go tests that touch the database run against a real PostgreSQL server, never a mock. The helpers in
`backend/internal/testutil` find the server's address, open a pool to it, apply every migration, and give each test
either a transaction that is rolled back at the end or a database of its own that is dropped at the end. A test that
runs the whole HTTP stack uses the same helpers. This note covers how a test finds its database and what it does when
there is none, the harness helpers, the checksum check that stops two branches from sharing a database by mistake,
the throwaway database and its script, and how CI wires them together. The parity matrix uses the same harness and is
described in [[parity-harness]].

**Spec:** `DESIGN.md`, sections "Tests that define done" and "9. Tests". The first lists the OAuth and MCP tests that
define done for that feature; the second states that the outbox tests that commit "run on a database of their own
(`testutil.NewIsolatedDB`)". Neither describes the harness, so this note maps the code and states what a rebuilder
needs. DESIGN.md wins on conflict.

## Scope

In: how a database test finds its database (`testutil/dbenv`); the `testutil` helpers; the checksum check on the test
database; the HTTP harness in `internal/server` as far as it is built on the helpers; the test database, its Compose
file and its script; the CI steps that start it.
Out: the parity matrix ([[parity-harness]]); the test layers and the rule that tests come first ([[testing-strategy]]);
the guard scripts and the gofmt job ([[test-guards]]); the whole CI job list ([[ci-pipelines]]); the Compose files in
general ([[docker-and-compose]]); the package map of the helper package ([[pkg-testutil]]).

## Concepts

- Test database: a PostgreSQL server whose address is in `TEST_DATABASE_URL`. The repository's own is a throwaway
  `postgres:17-alpine` container that Docker Compose starts. See the Configuration section.
- Rolled-back transaction: the per-test transaction a write in a test runs in, unless the test uses an isolated database.
- Committed write: a write that must be visible to other sessions, such as an outbox row that another connection reads.
  Such a test uses an isolated database. See [[glossary#Outbox]].
- Isolated database: a database created for one test and dropped at its end, for a test that must commit.
- Migration checksum: a SHA-256 of each `*.up.sql` migration file, recorded in the test database the first time a tree
  applies it.
- Optional database: a CI step that runs database tests with no database on purpose and says so with
  `TEST_DATABASE_OPTIONAL=1`.

## Data

| Table | Role here | Data note |
|---|---|---|
| `testutil_migration_checksums` | Created by the suite (`CREATE TABLE IF NOT EXISTS`, not by a migration) in the test database. Columns: `version BIGINT PRIMARY KEY`, `file TEXT NOT NULL`, `sha256 TEXT NOT NULL`. Only the `testutil` package refers to it. | none |

The application tables are created by the migration files in `backend/internal/database/migrations`, which
[[migration-history]] describes. `schema_migrations` is golang-migrate's own bookkeeping table.

## Rules

How a test finds its database:

1. `dbenv.URL(t)` returns `TEST_DATABASE_URL` when it is non-empty and the test goes on. When it is empty, the test
   fails with `t.Fatal` if the variable `CI` is exactly `true` and `TEST_DATABASE_OPTIONAL` is not exactly `1`; in every
   other case it is skipped with `t.Skip`. The pure rule is `decide(url, ci, optional)`, which returns run, skip or fail.
   (src: backend/internal/testutil/dbenv/dbenv.go#URL) (src: backend/internal/testutil/dbenv/dbenv.go#decide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
2. The skip message is `TEST_DATABASE_URL not set — skipping integration test`. The failure message is
   `TEST_DATABASE_URL is not set and CI=true: this job was meant to have a database.` followed on the next line by
   `Set TEST_DATABASE_URL, or TEST_DATABASE_OPTIONAL=1 for a job that runs without one on purpose.` (the second line is
   the remedy).
   (src: backend/internal/testutil/dbenv/dbenv.go#URL)
3. `dbenv` imports only the standard library. The package comment gives the reason: "It is stdlib only so that internal
   tests in package database can import it (testutil imports database)."
   (src: backend/internal/testutil/dbenv/dbenv.go#URL)
4. Every Go file under `backend/` outside `testutil/dbenv` reads the URL through `dbenv.URL`. A test walks the tree and
   fails, naming `path:line`, on any line that matches `os.Getenv("TEST_DATABASE_URL")` or
   `os.LookupEnv("TEST_DATABASE_URL")`; it reads Go files only, so the script and the workflows are not covered by it.
   (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL) (src: backend/internal/testutil/dbenv/dbenv.go#URL)
5. A test that needs the URL itself, not a pool, calls `dbenv.URL(t)` directly. Twelve test files do: the three
   `internal/database` files `db_test.go`, `migrate_older_source_test.go` and `migrate_report_test.go`; the two
   `internal/database/userstore` files `narrow_writes_test.go` and `last_admin_race_test.go`;
   `internal/database/outboxstore/split_retry_test.go`; `internal/server/reporter_limits_test.go` and
   `internal/server/handler_ccs_refusals_test.go` (the copy-recipient refusal table, see [[copy-recipients]]);
   `cmd/server/resetfactors_test.go`, `cmd/server/secrets_key_test.go` and `cmd/server/emailtwins_test.go` (the `email-twins` command, see [[pkg-cmd-server]]); and `internal/testutil/migrationcheck_test.go`.
   `cmd/server/emailtwins_fix_test.go` (the `rename` and `retire` subcommands) does not call `dbenv.URL(t)` itself: it builds its database with `emailTwinsFixture`, defined in `emailtwins_test.go`, at schema 21 and at schema 89 (and `TestEmailTwinsFix_RefuseEverythingAt90` at schema 90).
   `TestCCAdd_RefusalsOverHTTP` calls `dbenv.URL(t)` and discards the value before it builds its table of rows.
   (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/server/handler_ccs_refusals_test.go#TestCCAdd_RefusalsOverHTTP)

The shared database and the checksum check:

6. `testutil.NewDB` gets its address from `dbenv.URL`, opens a pool with `database.New`, passing the application name
   `go-help-desk-test`, and runs `migrateAndVerify` with `database.MigrationFiles()`. It returns a `DB` holding the
   `pgxpool.Pool`, a `database/sql` handle over that pool (`stdlib.OpenDBFromPool`) and a `dbgen.Queries` bound to the
   handle, and a closer that closes the handle and the pool. A failed pool or migration is `t.Fatalf`, and a failed
   migration closes the pool first. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/testdb.go#DB)
7. `database.New` sends the name as `application_name`, so the connection shows under it in `pg_stat_activity`, and it
   pings the server before it returns the pool. The test pins this with the name `go-help-desk-appname-test`; no test
   asserts the name `go-help-desk-test` that `NewDB` passes.
   (src: backend/internal/database/db.go#New) (test: backend/internal/database/db_test.go#TestNew_SetsApplicationName)
8. `migrateAndVerify` takes a session-level advisory lock keyed by `hashtext('ghd testutil migrations')` on one pooled
   connection before it touches the database, and releases it when it returns. The lock serialises whole
   migrate-and-record sequences across the packages `go test ./...` runs in parallel.
   (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ReleasesTheLock)
9. Under the lock, `migrateAndVerify` creates `testutil_migration_checksums` if it does not exist, reads every row in
   one query, then compares each `*.up.sql` file of the tree (sorted by name; the version is the digits before the
   first underscore) with the recorded SHA-256 of that version. A version with no row is queued for recording, except that a new version below the highest recorded one is also checked against the database's schema version (Rule 35). A version whose recorded hash differs is a mismatch.
   (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
10. When there is any mismatch, `migrateAndVerify` returns an error before it runs any migration. The error starts
    `the test database was migrated by different migration files than this tree's:`, lists one line per mismatch
    (`version N: the database has <file> (sha256 <12 hex>), this tree has <file> (sha256 <12 hex>)`), says that
    golang-migrate records only the version number so the schema the tests expect is not there, and ends with a hint.
    The hint names the usual cause ("another branch or worktree ran the suite against the same database, or a migration
    was edited after it was applied"), says to recreate the database with `./scripts/test-db.sh down` (with the same
    `GHD_TEST_INSTANCE`, if one is set), and says `test-db.sh down` does not touch a database the developer pointed
    `TEST_DATABASE_URL` at, and tells the developer to recreate that database or point at a throwaway one.
    (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (src: backend/internal/testutil/migrationcheck.go#hint) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched)
11. With no mismatch, `migrateAndVerify` runs `database.Migrate`, then inserts every queued version in one statement.
    A migrate error comes back as `migrate: <error>` plus the same hint. The checksums are recorded only after the
    migrations ran.
    (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
12. A version that is recorded but absent from the tree is not an error: the check compares only versions both sides
    have. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
13. `testutil.TxQueriesTx` begins a transaction on the `database/sql` handle with default options and returns the
    queries bound to it, the transaction and a function that calls `Rollback`. It registers nothing with `t.Cleanup`: the
    caller defers the function, so nothing the test wrote survives. `TxQueries` is `TxQueriesTx` without the transaction
    handle. One transaction is one connection. (src: backend/internal/testutil/testdb.go#TxQueriesTx) (src: backend/internal/testutil/testdb.go#TxQueries)
14. `testutil.NewIsolatedDB` gets its address from `dbenv.URL`, connects to that address, and creates a database named
    `ghd_iso_` plus 11 hex characters (the first 12 characters of a UUID with its one hyphen removed). It replaces the
    path of the address with the new name, opens a pool with `database.New` (same application name), runs
    `migrateAndVerify` on it, and returns a `DB`. Its closer closes the handle and the pool, then runs
    `DROP DATABASE IF EXISTS <name> WITH (FORCE)` and ignores a drop error. A failure after the create drops the
    database before `t.Fatalf`. `WITH (FORCE)` is PostgreSQL 13 syntax, so the server must be 13 or newer.
    (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB) (spec: DESIGN.md, section "9. Tests")
15. `testutil.NewJoiningTxRunner` is a test-only `ticket.Atomic`. `InTx` runs the change against stores built on the
    caller's `Queries` (the harness transaction), neither commits nor rolls back, and, only when the change function
    returned nil, passes each event the change raised to its sink (a `notification.Dispatcher`); a nil sink announces
    nowhere. If the sink returns an error, `InTx` returns `announcing <type>: <error>`, as a failed outbox write fails
    the production change. A test using it does not exercise commit or rollback. Production wiring uses
    `database/txrunner`.
    (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx) (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange) (test: backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_NoSinkAndNoEventsAreNotErrors)
16. `testutil.ForceRescannedBatchPlan(t, tx)` runs `SET LOCAL <name> = off` for six planner switches: `enable_hashjoin`,
    `enable_mergejoin`, `enable_material`, `enable_memoize`, `enable_hashagg` and `enable_sort`. That leaves the
    nested-loop semi join that re-runs the `LIMIT` subquery of a batch statement such as
    `DELETE FROM t WHERE id IN (SELECT id ... LIMIT n FOR UPDATE SKIP LOCKED)` once per outer row, which is the plan on
    which such a statement removes more than n rows. The settings end with the transaction. `enable_memoize` needs
    PostgreSQL 14 or newer. Tests of the audit purge, the guest-token batch, the outbox and the rate-limit counters
    call it. (src: backend/internal/testutil/badplan.go#ForceRescannedBatchPlan)
17. `testutil.EnsureReplySearchReady` opens its own `NewDB` connection and runs `replyindex.Preparer.Run` with `Pause`
    0, `Retry` 200 ms and a 2-minute timeout, then calls `replyindex.Ready` and fails the test if reply search is not
    ready. A test database has the column and trigger from the migrations but not the two indexes the search needs, and
    reply search stays off until both exist. The call must come before the test opens its transaction, because the index
    build waits for every open transaction. Several packages may call it at once: the runner holds the advisory lock
    `replyindex.LockKey` for its whole pass, so one builds and the others wait.
    (src: backend/internal/testutil/replysearch.go#EnsureReplySearchReady) (src: backend/internal/database/replyindex/replyindex.go#Ready) (src: backend/internal/database/replyindex/replyindex.go#LockKey) (src: backend/internal/database/replyindex/replyindex.go#Preparer.Run)
18. `testutil.NewSoftKey(t, rpID, origin)` makes a software WebAuthn authenticator (a P-256 key and a random 16-byte
    credential id) bound to one relying party. `Register` answers a registration challenge with a `none` attestation;
    `Assert` answers a sign-in challenge and signs with a signature counter the test chooses, which no browser will
    produce on request. (src: backend/internal/testutil/softkey.go#NewSoftKey) (src: backend/internal/testutil/softkey.go#SoftKey.Register) (src: backend/internal/testutil/softkey.go#SoftKey.Assert)

The HTTP harness in `internal/server`:

19. The harness lives in package `server_test` (`server_test.go`) and builds a real `*server.Server`. Four kinds of builder
    differ in where the database comes from and whether a transaction wraps the test (table below).
    (src: backend/internal/server/server_test.go#newHarnessMode) (src: backend/internal/server/server_test.go#newIsolatedHarness) (src: backend/internal/server/server_test.go#newSoleAdminHarness) (src: backend/internal/server/server_test.go#newCommittedHarness) (src: backend/internal/server/server_test.go#newHarnessWrapped)

    | Builder | Database | Transaction | Used for |
    |---|---|---|---|
    | `newHarness` and the `newHarnessWith...` family | `testutil.NewDB` (shared) | one, rolled back | nearly every test |
    | `newIsolatedHarness`, `newSoleAdminHarness` | `testutil.NewIsolatedDB` | one, rolled back | a test that counts something a rollback does not give back (tracking numbers come from a sequence), or that needs the seeded administrator to be the only one |
    | `newCommittedHarness` | `testutil.NewIsolatedDB` | none: every write commits | requests that overlap, which fail on one transaction's one connection |
    | `newHarnessWrapped` | `testutil.NewDB` | one, rolled back | passes the ticket service's transaction runner through a function, so a test can make a commit report an unknown outcome |

20. `newBareHarness` builds a server with no seeded users, for first-run setup. It always opens `testutil.NewIsolatedDB`,
    in a rolled-back transaction, because `/setup` counts every row in `users` and a shared database may hold users
    another package committed. `newCommittedBareHarness` is the same without the transaction and also returns the
    `*sql.DB`, for a test that counts what was committed. `newBareHarnessMode` gives the bare server a `Config` with
    only `SessionSecret` and `JWTSecret`, a nil registration service, and no seeded data.
    (src: backend/internal/server/server_test.go#newBareHarnessMode) (src: backend/internal/server/server_test.go#newCommittedBareHarness)
21. `newHarnessMode` seeds, inside the harness transaction: users `admin@test.local` (role admin), `staff@test.local`
    (staff) and `user@test.local` (role user), each with the password `password`, hashed at `bcrypt.MinCost`; an API key
    for each, holding every scope `auth.All()` lists plus `users:write` and `settings:write`; and one category named
    `General`. The requester's key is written with raw SQL because the key store refuses a requester as an owner; one test
    sends it. A test that wants "the requester" names `h.asRequester`, which signs the request in by session.
    (src: backend/internal/server/server_test.go#newHarnessMode) (src: backend/internal/server/server_test.go#allScopes)
22. The harness `Config` is built directly, not through `config.Load`: `SessionSecret` `test-session-secret-32-bytes-long!`,
    `JWTSecret` `test-jwt-secret`, `BaseURL` `http://localhost:8080` (http on purpose: an https base URL would set `Secure` on
    the session cookie and httptest's plaintext requests would drop it), `AttachmentDir` a `t.TempDir()`,
    `AuthRateLimitPerMinute` the builder's argument (0 switches the credential throttle off, which almost every test wants),
    `OAuthRateLimitPerMinute` 600 and `AuthThrottleDelay` 1 ms. A builder's `mutate` hook adjusts the `Config` before the
    server is built. (src: backend/internal/server/server_test.go#newHarnessMode)
23. The user, admin and auth stores are opened with `WithKey(harnessAtRestKey(t))`, in `newHarnessMode` and in
    `newBareHarnessMode`. The key is derived, as `main` derives it, from the one fixed test secret
    `test-session-secret-32-bytes-long!`, so secrets a test writes through those stores are sealed at rest as the server
    seals them. (src: backend/internal/server/server_test.go#newHarnessMode) (src: backend/internal/server/server_test.go#newBareHarnessMode) (src: backend/internal/server/settings_atrest_test.go#harnessAtRestKey)
24. In a rolled-back harness every store sits on a `recorder` that forwards each statement unchanged and keeps its text
    (`h.rec`), so a test can count what one request costs across all stores. A committed harness has no recorder
    (`h.rec` and `h.tx` are nil). Before it seeds anything, a rolled-back harness deletes the `staff_email_%_override`
    settings rows inside its transaction, because migration 000052 stores those overrides as off on a database that
    already has users, and the suite can be pointed at one.
    (src: backend/internal/server/viewer_test.go#recorder) (src: backend/internal/server/server_test.go#newHarnessMode)
25. The server runs on the real session store over the harness transaction, with keys from `auth.DeriveSessionKeys` as
    `main` derives them, and the harness calls `gob.Register(auth.SessionData{})` itself. The API-key lookup is
    `server.APIKeyLookup(authSt, userSvc)`, the one the server uses. Ticket events go to a `sendTimeDispatcher` over
    `notification.Noop{}`: no channel sends, but the send-time guest-link step (`srv.PrepareGuestLink`) runs when the
    event is dispatched, as the outbox worker would run it. The MCP connection service runs its changes in a SAVEPOINT of
    the harness transaction (`joiningConnectionTx`) so that one refused change does not poison the rest of the
    transaction; the committed harness uses the production `connectionstore.NewRunner` on the pool.
    (src: backend/internal/server/server_test.go#newHarnessMode) (src: backend/internal/server/server_test.go#sendTimeDispatcher) (src: backend/internal/server/server_test.go#joiningConnectionTx) (src: backend/internal/server/credential_lookup.go#APIKeyLookup)
26. The passkey service is `webauthn.NewService("https://help.test.local", "Go Help Desk")`; a harness built with
    passkeys off passes no passkey service and `server.WithPasskeysUnavailable`. The SAML metadata fetch gets a client
    that trusts the certificate of an `httptest` TLS server (`SetSAMLMetadataClientForTest(testTLSClient())`), and the OIDC provider fetches (discovery, key set, token exchange) get the same client (`SetOIDCHTTPClientForTest(testTLSClient())`), so a test can serve metadata or a fake provider over https. (src: backend/internal/server/server_test.go#testPasskeys) (src: backend/internal/server/server_test.go#newHarnessMode) (src: backend/internal/server/export_test.go#Server.SetSAMLMetadataClientForTest)
27. Test hooks on `*server.Server` live in five files. Four are test files of package `server`, compiled only into
    tests, and hold 42 methods whose names end in `ForTest` (counted from their declarations): `export_test.go` 30, `export_connections_test.go` 6,
    `viewer_export_test.go` 5 and `export_audit_names_test.go` 1. `server.go` holds four more,
    `SetLoginThrottleDelayForTest` and the three `SetGuest...ClockForTest` methods, which are part of the production build.
    (src: backend/internal/server/export_test.go#Server.SetSAMLMetadataClientForTest) (src: backend/internal/server/export_connections_test.go#Server.SetConnectionsForTest) (src: backend/internal/server/server.go#Server.SetLoginThrottleDelayForTest)
28. `freshTOTPCode` returns a code for the current 30-second step, or for the next step when the account's
    `users.totp_last_step` already holds the current step or a later one (the replay protection of TOTP codes). It fails the
    test when the step it would return is more than one step ahead of the clock, which happens when the account has
    already used the next step; a test that needs a third code in one window must be restructured. It reads the row by
    `mfa_fp` (where `deleted_at IS NULL`) through the harness transaction, or through the pool in a committed harness. No
    test asserts the helper itself; seven test files for MFA, passkey and step-up behaviour call it.
    (src: backend/internal/server/server_test.go#freshTOTPCode)

The test database and CI:

29. `scripts/test-db.sh` starts `docker/docker-compose.test.yml`: project `ghd-test`, one service `testdb` running
    `postgres:17-alpine` with database `helpdesk_test`, user and password `helpdesk`, `POSTGRES_INITDB_ARGS=--no-sync`, the
    data directory on `tmpfs`, and the server started with `-c fsync=off -c synchronous_commit=off -c full_page_writes=off
    -c max_connections=200`. A health check runs `pg_isready` every second. There is no restart policy.
    (src: docker/docker-compose.test.yml:21) (src: docker/docker-compose.test.yml:25) (src: docker/docker-compose.test.yml:28) (src: docker/docker-compose.test.yml:33) (src: docker/docker-compose.test.yml:43) (src: docker/docker-compose.test.yml:51)
30. The database is published on `127.0.0.1` at `GHD_TEST_PORT`, default 5433. The script refuses port 5432, the
    development port, and a value that is not a port number. The script always exports `TEST_DATABASE_URL` as
    `postgres://helpdesk:helpdesk@127.0.0.1:<port>/helpdesk_test?sslmode=disable`, replacing any value in the shell.
    (src: docker/docker-compose.test.yml:39) (src: scripts/test-db.sh#"GHD_TEST_PORT must be a port number") (src: scripts/test-db.sh#"GHD_TEST_PORT=5432 is the dev stack's port") (src: scripts/test-db.sh#"export TEST_DATABASE_URL")
31. A named instance (`GHD_TEST_INSTANCE`, lowercase letters, digits and dashes, up to 41 characters, starting with a
    letter or digit) gets its own Compose project `ghd-test-<instance>` and a port that is recorded in
    `${TMPDIR:-/tmp}/ghd-test-db-<instance>.port` once `up` succeeds. Without a recorded or pinned port, `up`, `test` and
    `once` ask `python3` for a free port. A pinned `GHD_TEST_PORT` is refused without an instance name, because a
    different port would recreate the shared `ghd-test` container under whoever is using it. Full port rules are in
    [[docker-and-compose]]. (src: scripts/test-db.sh#"GHD_TEST_INSTANCE must be lowercase") (src: scripts/test-db.sh#"GHD_TEST_PORT needs GHD_TEST_INSTANCE")
32. The compose file's own comment says the durability settings buy about 2 per cent ("17.3s untuned vs 16.9s tuned") and
    are kept "because it is free and correct for a throwaway database, NOT because it is a speed-up"; the suite's real
    cost is `-race`, about eight times. (src: docker/docker-compose.test.yml:46)
33. CI starts the same compose file with `docker compose -f docker/docker-compose.test.yml up -d --wait` and sets
    `TEST_DATABASE_URL` to `postgres://helpdesk:helpdesk@127.0.0.1:5433/helpdesk_test?sslmode=disable` in three jobs. In
    the `backend` job the integration step runs `go test -race -timeout 20m -json` over every package except
    `internal/server` (it starts the database at line 205, sets the variable at line 210 and runs the tests at line 217).
    In the `server` job each of three legs (`parity`, `a`, `b`, from `scripts/ci/server-shards.sh`) is its own runner with
    its own database and runs `go test -race -timeout 20m -json -run "$run_re" ./internal/server/` (lines 285, 290, 296);
    the job comment says shards that share one database deadlock on the seed inserts (SQLSTATE 40P01). The advisory
    `coverage` job starts the database (line 359), sets the variable (line 366) and runs every package without `-race`
    (line 368). (src: .github/workflows/ci.yml:205) (src: .github/workflows/ci.yml:210) (src: .github/workflows/ci.yml:217) (src: .github/workflows/ci.yml:285) (src: .github/workflows/ci.yml:290) (src: .github/workflows/ci.yml:296) (src: .github/workflows/ci.yml:359) (src: .github/workflows/ci.yml:366) (src: .github/workflows/ci.yml:368)
34. The `backend` job's "Unit tests" step runs `go test ./...` with no database and sets `TEST_DATABASE_OPTIONAL: "1"`;
    the `Spec tests` step of `site-openapi.yml` (a `go test -count=1 -run` over three test names in `./internal/server`)
    sets it too. No other workflow sets it. A CI integration step that loses its `env:` block therefore fails instead of
    skipping. The workflow files do not set `CI`; the step comment says "Under CI=true", which relies on the runner.
    (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
35. The checksum check also refuses a migration that golang-migrate would skip for good (#545). While reading the recorded rows, `migrateAndVerify` keeps the highest recorded version. A version this tree has that the table has never seen, and that is below that highest version, is "passed": if the database's schema version (`schema_migrations`, 0 when it has none) is already at or past it, golang-migrate, which applies only versions above the one a database is at, will never apply it, and the schema the tests expect is not there. The check returns an error that names each version and file, says they are below the highest recorded version and from which file it was recorded, and ends with the same hint. A passed version is not recorded, so the next run refuses it again. A version above every recorded one is never passed: it is recorded on the next run. A database that the server migrated outside the suite, with no checksum rows, passes. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (src: backend/internal/testutil/migrationcheck.go#schemaAt) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MigratedOutsideTheSuitePasses) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_UnrecordedTopVersionsPass)
36. Migrations are numbered 000001 to 000090 with 000048 and 000086 absent (88 `.up.sql` files, counted from the directory), and the tree's own `database.Migrate` refuses an upgrade across 000090 while two live accounts (disabled counts as live) hold one address that differs only in capitals: `refuseLiveEmailTwins` asks the database before golang-migrate marks anything, so a refusal leaves the schema at its old version and not dirty, and names the `email-twins` command. It runs only when the database is below 90 and the build is at 90 or above, and a database with no `users` table is empty and passes. A deleted twin does not block. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (src: backend/internal/database/migrate.go#liveEmailTwinGroups) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_DeletedTwinsDoNotBlock) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_TwinCheckOnlyWhen090IsPending)

## Edge cases

1. Two branches number a migration the same and share a database. The second tree to run fails with the version, both
   file names and "another branch or worktree", and migrates nothing.
   (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
2. A migration is edited after it was applied. The check names the version and both file names, and the hint says "edited
   after it was applied". The message is the same text as in edge case 1. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
3. A new migration is added on top of a recorded database. The check passes.
   (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses)
4. Thirty-two callers run the check at once on a fresh database. None fails.
   (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ConcurrentFirstUse)
5. A second session holds the migration lock. The check waits for it and does not return before it is released.
   (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_WaitsForTheLock)
6. A checkout older than the database's schema runs the suite. The checksum pass finds no mismatch (it compares only the versions both trees have), and
   `database.Migrate` refuses with `database is at schema N, newer than the M this build knows: refusing to start on a
   schema from a newer release`; `migrateAndVerify` returns that as `migrate: ...` plus the hint.
   (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema) (src: backend/internal/database/migrate.go#migrateReport)
7. The suite runs with no `TEST_DATABASE_URL` and `CI=true`. A database test fails; with `TEST_DATABASE_OPTIONAL=1` it is
   skipped; with `TEST_DATABASE_OPTIONAL=0` it still fails, because only `1` counts.
   (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
8. A test commits a user to the shared database and deletes it in a deferred statement, to do what another package's
   test does. `TestSetup_IgnoresUsersCommittedToTheSharedDatabase` does this on purpose (its comment says so) with
   `NewDB`, then builds the bare harness, which sits on its own database, and shows `/setup` still answers 201.
   (test: backend/internal/server/setup_isolated_test.go#TestSetup_IgnoresUsersCommittedToTheSharedDatabase)
9. A tree that lacks a migration another tree already migrated past: the test database is at schema 78 or higher, a row for 000078 and above exists, and this tree has a 000077 nobody recorded. The check refuses it, naming `version 77` and its file, and the refusal repeats on every run because the version is never recorded. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded)
10. A recorded 000048 that this tree lacks (000048 and 000086 are absent from the tree) is not a mismatch. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
11. `GHD_TEST_PORT` is set without `GHD_TEST_INSTANCE`. The script exits with an error and starts nothing.
   (src: scripts/test-db.sh#"GHD_TEST_PORT needs GHD_TEST_INSTANCE")
   > [!question] No test pins this.

## Flows

```mermaid
sequenceDiagram
    participant T as Go test
    participant E as dbenv
    participant U as testutil
    participant P as PostgreSQL
    T->>U: NewDB(t)
    U->>E: URL(t)
    alt URL empty, CI=true, optional not 1
        E-->>T: t.Fatal
    else URL empty
        E-->>T: t.Skip
    else URL set
        U->>P: pool (application_name go-help-desk-test), ping
        U->>P: advisory lock
        U->>P: create checksum table, read checksums
        alt a recorded hash differs
            U-->>T: t.Fatalf, nothing migrated
        else none differs
            U->>P: migrate, record new versions
            U-->>T: DB
            T->>U: TxQueriesTx(t, db)
            U->>P: BEGIN
            T->>P: statements of the test
            T->>U: deferred rollback
            U->>P: ROLLBACK
        end
    end
```

Caption: one Go test against the shared database, from the helpers. The advisory lock is released when the check returns,
before the test's transaction begins. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/dbenv/dbenv.go#URL) (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (src: backend/internal/testutil/testdb.go#TxQueriesTx)

## Interfaces

### REST

Not applicable: the harness calls the routes through `httptest`, and defines none.

### MCP tools

Not applicable: no tool is defined here.

### UI

Not applicable: no page is defined here.

## Configuration

The variables below belong to the test tooling. None of them is read by `backend/internal/config`, so the server never
sees them; [[env-vars]] lists them in its test section.

| Name | Read by | Default | Effect |
|---|---|---|---|
| `TEST_DATABASE_URL` | `dbenv.URL`, and through it `testutil.NewDB`, `testutil.NewIsolatedDB` and the twelve test files in Rule 5; `scripts/test-db.sh` writes it | unset: integration tests skip; under `CI=true` they fail unless `TEST_DATABASE_OPTIONAL=1` | The server the suite migrates. Pointing it at the development database migrates that database. (src: backend/internal/testutil/dbenv/dbenv.go#URL) |
| `CI` | `dbenv.URL` | unset | Exactly `true` makes a database test with no URL fail instead of skip. (src: backend/internal/testutil/dbenv/dbenv.go#decide) |
| `TEST_DATABASE_OPTIONAL` | `dbenv.URL` | unset | Exactly `1` lets a database test skip under `CI=true`. Set only by the two workflow steps in Rule 34. (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145) |
| `GHD_UPDATE_GOLDEN` | `internal/server/notify/golden_test.go` | unset | Any non-empty value makes the golden test rewrite the `.eml` files instead of comparing. (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride) |
| `BENCH_LIST` | `internal/database/ticketlist_scale_test.go` | unset: the test skips | Any non-empty value enables the ticket-list scale test, which then needs a database. (test: backend/internal/database/ticketlist_scale_test.go#TestListScale) |
| `GHD_TEST_MAIN_ARGS` | `cmd/server/args_test.go` | unset | When set, the test process runs `main` with these space-separated arguments; the stray-argument test starts a child process with it set. (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument) |
| `GHD_TEST_INSTANCE` | `scripts/test-db.sh` | unset: the shared `ghd-test` project | Names a separate Compose project and port, so two runs do not share a database. (src: scripts/test-db.sh#"GHD_TEST_INSTANCE must be lowercase") |
| `GHD_TEST_PORT` | `scripts/test-db.sh`, the compose file | 5433 | The host port of the test database. Refused without an instance name, and refused at 5432. (src: docker/docker-compose.test.yml:39) |

## Events and audit

Not applicable: the harness writes no event. Writes a test makes are rolled back, or land in a database that is dropped.

## Security notes

- The test database role and password are the fixed values `helpdesk`, and the same URL is written in `ci.yml`. The port
  is bound to `127.0.0.1`. (src: docker/docker-compose.test.yml:39)
- `scripts/test-db.sh` overwrites `TEST_DATABASE_URL` with the URL of the test database, so a value exported in the shell
  does not reach the suite through the script. (src: scripts/test-db.sh#"export TEST_DATABASE_URL")
- The `NewIsolatedDB` drop uses `WITH (FORCE)`, which ends any connection still open to the database.
  (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)
- The compose file keeps the test database apart from the development one on purpose: port 5433 not 5432, a different
  database name, and no data directory on disk. (src: docker/docker-compose.test.yml:35)

## Tests that pin it

- `backend/internal/testutil/dbenv/dbenv_test.go#TestDecide`: seven combinations of URL, `CI` and `TEST_DATABASE_OPTIONAL`.
- `backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL`: no Go file under `backend/` outside
  `dbenv` reads `TEST_DATABASE_URL` directly. It needs no database.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify`: the table of cases for the checksum check
  (the same tree again, a recorded version the tree lacks, a second branch's migration under the same number, a migration
  edited after it was applied).
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched`: a mismatch
  returns an error that names the version, and `schema_migrations` and `users` do not exist afterwards.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ReleasesTheLock`: the advisory lock is free
  after the check returns, probed from a second pool.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses`,
  `#TestMigrateAndVerify_ConcurrentFirstUse` and `#TestMigrateAndVerify_WaitsForTheLock`: edge cases 3 to 5.
- `backend/internal/testutil/txrunner_test.go#TestJoiningTxRunner_ASinkErrorFailsTheChange` and
  `#TestJoiningTxRunner_NoSinkAndNoEventsAreNotErrors`: a sink error fails the change; no sink and no events are not errors.
  Neither uses a database.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded`, `#TestMigrateAndVerify_MigratedOutsideTheSuitePasses` and `#TestMigrateAndVerify_UnrecordedTopVersionsPass`: the #545 guard of Rule 35 refuses a skipped version without recording it, and passes a database the server migrated and versions above every recorded one.
- `backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything`, `#TestMigrate_DeletedTwinsDoNotBlock` and `#TestMigrate_TwinCheckOnlyWhen090IsPending`: Rule 36.
- `backend/internal/server/setup_isolated_test.go#TestSetup_IgnoresUsersCommittedToTheSharedDatabase`: edge case 8.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`: edge case 6.

No test pins the rollback in `TxQueriesTx` directly: rollback is the premise of every database test, not an assertion of
any one of them. No test pins `NewIsolatedDB`'s name prefix or its drop, `ForceRescannedBatchPlan`,
`EnsureReplySearchReady`, `NewSoftKey`, the harness builders, or `scripts/test-db.sh`.

### Running the suite with `scripts/test-db.sh`

The script takes one command: `up` (start the test database, wait until `pg_isready` answers inside the container, then
probe the host port up to ten times to be sure it reaches this database), `test [args]` (start it if needed and run
`go test` in `backend/` with the arguments, or `./...` with none; the database stays up), `once [args]` (as `test`, then
tear the database down with `down -v --remove-orphans`, even when the suite fails or the run is interrupted), `down`,
`url` (print the test database URL) and `psql`. Each instance records its port in
`${TMPDIR:-/tmp}/ghd-test-db-<instance>.port`, so `url`, `test` and `down` run separately find the same port. On macOS
the script starts colima when no Docker daemon answers, and stops it at the end only when it was the one that started
it and no other `ghd-test` container is running; a marker file in `${TMPDIR:-/tmp}` records that. There is no seed step:
the first test connection migrates the database. (src: scripts/test-db.sh#"ghd-test-db-$instance") (src: scripts/test-db.sh#"stopping colima")

The full check CONTRIBUTING.md gives is `go build ./...`, `go vet ./...`, the unit tests, and
`TEST_DATABASE_URL="..." go test ./... -race -count=1 -timeout 20m`. CI runs the last as `-race -timeout 20m -json` split
as in Rule 33, without `-count=1`. (doc: CONTRIBUTING.md, section "Full check")

## Rebuild checklist

- [ ] C1 The checksum table is described under Data. No application table is read by the helpers.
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
- [ ] A package that reads `TEST_DATABASE_URL` only through `dbenv.URL`, with the run, skip and fail rule of Rule 1, and a test that proves no other file reads it (Rule 4).
- [ ] `NewDB`, `NewIsolatedDB`, `TxQueriesTx` and `migrateAndVerify` as in Rules 6 to 14, with the six cases of edge cases 1 to 6 passing against a scratch database.
- [ ] A harness that builds a real server on a rolled-back transaction, seeds the three users and the category of Rule 21, and offers an isolated and a committed variant (Rules 19 to 25).
- [ ] `docker/docker-compose.test.yml` and `scripts/test-db.sh` as in Rules 29 to 31, and the three CI jobs of Rule 33 with `TEST_DATABASE_OPTIONAL` set only where Rule 34 says.

## Open questions

- `CLAUDE.md` says: "Integration tests are skipped automatically when `TEST_DATABASE_URL` is unset." The code in `dbenv.go` says: "decide returns what a test that needs a database does. A non-empty URL runs it. With no URL, CI=true means the job was meant to have a database and the test fails, unless the job says it runs without one on purpose (TEST_DATABASE_OPTIONAL=1). Anywhere else the test is skipped." Both are quoted; this note decides nothing.
- `CLAUDE.md` gives, under "Integration tests (require Postgres)": "# Via Docker Compose (recommended)" and `docker-compose -f docker/docker-compose.yml --profile test run --rm test`. The first paragraph of the three-paragraph comment at the top of `docker/docker-compose.test.yml` says: "Deliberately separate from docker-compose.yml, which runs the dev stack. That one keeps its database on `restart: unless-stopped` with a bind-mounted data directory. It used to carry a `test` profile pointed at the same `helpdesk` database dev uses — so the documented way to run the suite migrated the database you were developing against. That profile is gone; this file is what the docs point at now." Both are quoted; this note decides nothing.
