---
title: Schema changes
type: note
area: operations
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/internal/database/migrate.go
  - backend/internal/database/migrations/**
  - backend/internal/testutil/migrationcheck.go
  - backend/internal/testutil/migrationcheck_test.go
  - backend/internal/testutil/dbenv/dbenv.go
  - backend/internal/testutil/testdb.go
  - backend/internal/testutil/isolateddb.go
  - backend/internal/database/migrate_report_test.go
  - backend/internal/database/migrate_older_source_test.go
  - backend/internal/database/service_account_migration_down_test.go
  - backend/sqlc.yaml
  - backend/queries/**
  - backend/internal/dbgen/**
  - tools/handbookcheck/coverage.go
design_sections: []
migrations: ["000028", "000062", "000068", "000072", "000076", "000077", "000078", "000079", "000080", "000081", "000082", "000083", "000084", "000085", "000087", "000088", "000089", "000090"]
openapi_tags: []
aliases: [migrations, sqlc, schema change, adding a migration]
---
# Schema changes

How a developer changes the database schema: writing a numbered migration pair, regenerating the
typed query layer with sqlc, adding store methods, how the server applies the files at start, and the
checks that catch a migration applied from a different file. The data model itself is in
[[erd-overview]] and [[migration-history]]; the upgrade and rollback a person runs on a live install
is in [[upgrade-and-rollback]].

**Spec:** `DESIGN.md` has no heading about migrations or the schema; it names migration numbers only
in passing, inside feature sections. The process is in `CONTRIBUTING.md`, section "Schema changes",
and is read from there. DESIGN.md wins on conflict where it speaks to a schema rule.

## Scope

In: the migration file layout and numbering; how golang-migrate runs a file; the embedded runner and
the server's start sequence around it; the sqlc configuration and the generated layer; the check that
a shared test database was migrated by these files; the database-URL rule the database tests follow;
what the newest migrations (000077 to 000090) do to a developer or an operator.

Out: what each migration does to the data model ([[migration-history]] and the `data-*` notes); the
store layer that calls the generated code ([[layering-and-dependencies]], [[pkg-dbgen]],
[[pkg-database]]); the upgrade and rollback of a live install ([[upgrade-and-rollback]]); the test
suite as a whole ([[backend-integration-tests]]); the CI jobs that run it ([[ci-pipelines]]).

## Concepts

- **Migration pair**: an `NNNNNN_name.up.sql` file and an `NNNNNN_name.down.sql` file with the same six-digit number.
- **Migration number**: the six-digit prefix. golang-migrate records one number, the version, in the `schema_migrations` table. It runs the files above that version in ascending order.
- **Dirty**: the `dirty` flag in `schema_migrations`. golang-migrate sets it before it runs a file and clears it after, so a file that fails leaves it set. The server refuses to start on a dirty database. See [[glossary#Migration]].
- **sqlc**: the tool that turns `backend/queries/*.sql` into typed Go in `backend/internal/dbgen`. The output is generated and never edited by hand.
- **Checksum table**: `testutil_migration_checksums`, which only the test helper creates, in a test database.

## Data

Two tables matter to this process. Neither is created by a migration file.

| Table | Created by | Columns | Used for |
|---|---|---|---|
| `schema_migrations` | golang-migrate, in the database it migrates | `version`, `dirty` | the recorded schema version (read by the runner, the tests and the rollback steps in the upgrade notes) |
| `testutil_migration_checksums` | `migrateAndVerify`, in a test database only (`CREATE TABLE IF NOT EXISTS`) | `version BIGINT PRIMARY KEY`, `file TEXT NOT NULL`, `sha256 TEXT NOT NULL` | one row per up file the test helper has seen: its name and the SHA-256 of its bytes |

(src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)

The tables of the application are in [[erd-overview]] and the `data-*` notes.

## Rules

### Files and numbers

1. Migrations are SQL files in `backend/internal/database/migrations/`, embedded into the binary by `//go:embed migrations/*.sql`, so both directions of every pair are in the binary. `MigrationFiles` returns the embedded tree rooted at that directory. (src: backend/internal/database/migrate.go#migrationsFS) (src: backend/internal/database/migrate.go#MigrationFiles)
2. A migration is a pair: an up file and a down file with the same six-digit number. At `verified_at` the directory holds 176 files, all `.sql`: 88 up and 88 down. The two lists are the same 88 numbers, from 000001 to 000090, with no duplicate and two gaps, 000048 and 000086. (src: backend/internal/database/migrate.go#MigrationFiles) (method: `ls` of the directory, counting `*.up.sql` and `*.down.sql` and diffing the two lists of numbers.)
3. The number is the text before the first `_` of the file name, read as an unsigned integer. `latestVersion`, the highest `*.up.sql` number, returns `migration <file>: <parse error>` for a file whose prefix is not a number, and the test helper does the same. (src: backend/internal/database/migrate.go#latestVersion) (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
4. A new migration takes a number above every number already on the target branch. The runner applies only versions above the one a database records, so a file numbered below one a database has already applied is never applied to that database (edge case 6). (src: backend/internal/database/migrate.go#migrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")

### How a file runs

5. `MigrateURL` rewrites a `postgresql://` or `postgres://` URL to the `pgx5://` scheme the golang-migrate pgx v5 driver expects, and returns any other string unchanged. It adds no query parameter, so the driver's multi-statement mode is off. (src: backend/internal/database/migrate.go#MigrateURL)
6. The driver sends the whole file to Postgres as one string with no arguments, which Postgres runs as one implicit transaction: a file that fails part-way changes nothing of its own. Three consequences. A file cannot contain `CREATE INDEX CONCURRENTLY`, which Postgres refuses inside a transaction; the reply-search indexes are built by the running server for that reason (the 000062 comment says so), and 000068 and 000075 build their indexes inside the migration instead. A statement that needs a transaction, such as `LOCK TABLE` in 000028, works. The test helpers that run a file statement by statement in a test transaction do not reproduce this, and their comments say so. (src: backend/internal/database/migrations/000062_reply_search.up.sql:14) (src: backend/internal/database/migrations/000068_tickets_done_at_index.up.sql:10) (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:26) (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:78) (src: backend/internal/database/migrate.go#MigrateURL) (src: backend/internal/database/migration_sql_test.go#splitSQLStatements)
7. For each file above the recorded version, golang-migrate writes `schema_migrations` as the file's version with `dirty = true`, runs the file, then writes it again with `dirty = false`. A file that fails leaves the row dirty at that file's number. `Up` then refuses the database, and `MigrateReport` answers with its own message naming the version and the file. No Go code outside the tests clears the flag; the upgrade notes ("If an upgrade was interrupted") say how to check whether the file applied, and to restore the backup when in doubt. Once the server has been told to stop, no further file is marked or run. `TestMigrateReport_RefusesADirtyDatabase` pins the refusal: it sets the flag by hand with `UPDATE schema_migrations`; no test makes a file fail and reads the flag it leaves. (src: backend/internal/database/migrate.go#migrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
8. `Up` takes `pg_advisory_lock`, keyed from the database name, the migrations schema and the table name, and waits for it with no timeout. A replica that waited reads its starting version before the work, finds nothing to do, and reports `From = To`, so exactly one of several replicas starting together says it migrated. (src: backend/internal/database/migrate.go#migrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo)
9. `MigrateReport` runs only the up direction: the only golang-migrate call that applies files is `Up`. No non-test Go code under `backend/` runs a down file, calls `Down`, `Steps`, `Force` or `Migrate(n)`, or imports golang-migrate outside `migrate.go`. Down files run by hand in the rollback procedure of the upgrade notes, and in tests. (src: backend/internal/database/migrate.go#MigrateReport) (method: `grep` of the non-test Go files under `backend/` for `golang-migrate`, `.Down()`, `.Steps(`, `.Force(`, `.Migrate(` and `.down.sql`.)
10. `MigrateReport` refuses a database whose recorded version is above the newest up file the build embeds. It refuses before it applies anything, and the error names both versions: `database is at schema N, newer than the M this build knows: refusing to start on a schema from a newer release`. The newest version is the highest `*.up.sql` number in `MigrationFiles`. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#latestVersion) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
11. golang-migrate also checks that the recorded version has a file, an up file or a down file, and otherwise stops with `no migration found for version N`. A database recorded at a number this tree has no file for, such as 000048 or 000086, is therefore refused too. The behaviour comes from the golang-migrate v4.19.1 source (`backend/go.mod`), which was read for this note; `TestMigrate_OlderSourceRefusesNewerSchema` pins the case of a recorded version above the newest file (the error contains `90`, not the text above); no test starts the runner on a database recorded at a number with no file below the newest. (src: backend/internal/database/migrate.go#migrateReport) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)

### The server's start

12a. Before it applies anything, `migrateReport` runs one more check when the database is below version 90 and the build carries 90 or more (`emailLowerCaseVersion`): two live accounts that hold one address in different capitals stop the upgrade with `migration 000090: <n> email address(es) are held by more than one live account, differing only in capitals. Run "server email-twins" to list them ... Nothing was changed.` The check runs in Go on its own connection before golang-migrate marks any version, so the refusal leaves the schema at the version it was at and not dirty; migration 000090's own SQL asks the same question as a second guard. A database with no `users` table passes. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (src: backend/internal/database/migrate.go#liveEmailTwinGroups) (src: backend/internal/database/migrate.go#emailLowerCaseVersion) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything)
12. At start, `run` derives the at-rest key from `SESSION_SECRET` first, then calls `MigrateReport(ctx, MigrateURL(cfg.DatabaseURL))`, then opens the pool. A `SESSION_SECRET` too short for the key stops the start before the schema is touched, with `deriving secrets key:`. A migration failure stops the start with `running migrations:` and golang-migrate's own text after it. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey)
13. After a successful run the server logs, at info level with attributes `from` and `to`, the line `database migrated from F to T`, or `database schema at N, no migrations needed` when `From` equals `To`. `From` is 0 for a database never migrated. (src: backend/internal/database/migrate.go#Migration.String) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero)
14. The only non-test caller of `MigrateReport` is `run`. `Migrate`, the version of it that discards the report, is called only from tests: the test helper (`migrateAndVerify`), its own test file `migrationcheck_test.go`, and `resetfactors_test.go`. No subcommand migrates a database. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#Migrate)
15. A migration whose SQL is needed before the server runs can be applied by hand. `ReplySearchSchemaSQL` reads migration 000062 from the embedded files for `prepare-reply-search`, which applies it without recording it; the migration then runs over it harmlessly at the next start, because every statement is idempotent. (src: backend/internal/database/migrate.go#ReplySearchSchemaSQL) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch)

### The query layer

16. The sqlc configuration reads queries from `backend/queries/`, reads the schema from the migrations directory, and writes Go to `internal/dbgen` in package `dbgen`. Both directions of every pair sit in the schema directory, and the generated models follow the up files only: `models.go` still declares `TicketCc`, the table that 000079's down file drops. (src: backend/sqlc.yaml:4) (src: backend/sqlc.yaml:5) (src: backend/sqlc.yaml:8) (src: backend/sqlc.yaml:9) (src: backend/internal/dbgen/models.go#TicketCc)
17. sqlc emits an interface (`Querier`), JSON tags and pointer types for nullable columns, maps `uuid` to `github.com/google/uuid` `UUID` (`NullUUID` when nullable), and `text[]` to `[]string`. (src: backend/sqlc.yaml:10) (src: backend/sqlc.yaml:11) (src: backend/sqlc.yaml:12) (src: backend/sqlc.yaml:14) (src: backend/sqlc.yaml:19) (src: backend/sqlc.yaml:25)
18. At `verified_at` there are 34 query files with 419 named queries (162 `:one`, 95 `:many`, 97 `:exec`, 65 `:execrows`). Each has a generated `<name>.sql.go`, and three files are shared: `db.go`, `models.go` and `querier.go`, 37 in all. The `Querier` interface has 419 methods. Every generated file's header names `sqlc v1.31.1`. (src: backend/internal/dbgen/querier.go#Querier) (method: `grep '^-- name:'` over `backend/queries`, grouped by the last word; `ls` of `backend/internal/dbgen`; `sqlc version` v1.31.1.)
19. A query that reads `SELECT *` follows the table. `GetGroup` is `SELECT * FROM groups`, and after 000081 the generated `Group` has the field `Active`. A new column therefore changes the generated struct and the scan of every `SELECT *` over that table: the generated `GetGroup` scans `&i.Active`. (src: backend/queries/groups.sql:5) (src: backend/internal/dbgen/models.go#Group)
20. Nothing regenerates or checks `dbgen`: there is no `go:generate` line under `backend/`, no Makefile, and no workflow file under `.github` mentions sqlc. The generated code is committed. At `verified_at`, running `sqlc diff` from `backend/` with sqlc v1.31.1 reports no difference and exits 0. No test and no CI step fails when the committed `dbgen` differs from what `sqlc generate` writes. (src: backend/sqlc.yaml:9) (method: `sqlc diff` in `backend/` at `verified_at`; `grep` of `.github`, `docker`, `scripts` and the Go sources for `sqlc` and `go:generate`.)

> [!question] No test pins this.

### The test helper

21. A database test gets its URL from `dbenv.URL`. A non-empty `TEST_DATABASE_URL` runs the test. With no URL, `CI=true` and `TEST_DATABASE_OPTIONAL` not equal to `1` fail the test; anything else skips it. A test that fails this way says the job was meant to have a database. Only the `dbenv` package reads `TEST_DATABASE_URL` from the environment. (src: backend/internal/testutil/dbenv/dbenv.go#decide) (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL)
22. `NewDB` opens the database at `TEST_DATABASE_URL` and runs `migrateAndVerify` with the embedded files on every call. `NewIsolatedDB` creates a database named `ghd_iso_` plus 11 hex characters (the first 12 characters of a UUID string, which include one hyphen, with the hyphen removed) from the same URL, migrates it the same way, and drops it with `WITH (FORCE)` at cleanup. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)
23. `migrateAndVerify` takes `pg_advisory_lock(hashtext('ghd testutil migrations'))` on a pooled connection, which is not golang-migrate's lock, and releases it on return. Under the lock it creates the checksum table if missing, reads every recorded `(version, file, sha256)`, and hashes each `*.up.sql` of the tree it was given. A version not yet recorded is remembered; a version recorded with a different hash is a mismatch. With any mismatch it returns an error before it migrates, so the database is untouched except for the checksum table. Otherwise it runs `database.Migrate` and then records the versions it had not seen in one `INSERT`. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ReleasesTheLock)
24. The mismatch error begins `the test database was migrated by different migration files than this tree's:`, then one line per version, `version N: the database has <file> (sha256 <12 hex>), this tree has <file> (sha256 <12 hex>)`, then an explanation and a hint. The hint names two usual causes, another branch or worktree that ran the suite against the same database and a migration edited after it was applied, and the fix, `./scripts/test-db.sh down` (with the same `GHD_TEST_INSTANCE` if one was set). (src: backend/internal/testutil/migrationcheck.go#hint) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
25. The helper hashes up files only. The first tree to see a version records it, so an edit made before that first recording is not detected. A recorded version the tree lacks is not a mismatch. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
25a. A second refusal guards the order of numbers (#545). A version this tree has that the checksum table has never seen, while a higher version is recorded and the database is already at or past it, was skipped by golang-migrate, which applies only versions above the one a database is at. `migrateAndVerify` refuses it before it migrates, with `the test database is at schema N, past migrations this tree has that it never recorded:` and one line per skipped version, naming the version it is below and the file it was recorded from; a skipped version is not recorded. The schema version is read from `schema_migrations` (0 when the table does not exist). A new version that is only above the database's version, a database migrated outside the suite, and unrecorded top versions all pass. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (src: backend/internal/testutil/migrationcheck.go#schemaAt) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MigratedOutsideTheSuitePasses) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_UnrecordedTopVersionsPass)
26. Many test packages call `NewDB` at once on a fresh database. The lock makes the whole check-migrate-record sequence one step, so a package never verifies against a database another is half-way through recording, and the first use by 32 goroutines at once passes. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ConcurrentFirstUse) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_WaitsForTheLock)
27. One test runs every down file on a database that holds data only 1.3.0 can create, from the highest number on disk down to 000022, in one transaction, and requires that the chain completes (more than 30 files). A new down file that cannot run on such data fails there, not on an operator's rollback. (src: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets) (test: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets)

### Down files

28. Seven down files do nothing to the schema: 000039, 000052, 000053, 000072, 000080 and 000082 each run `SELECT 1;`, and 000028 holds only a comment (its own text says it has no inverse because it repairs data). The rest undo the up file. (src: backend/internal/database/migrations/000039_drop_orphaned_field_assignments.down.sql:2) (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.down.sql:7) (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.down.sql:6) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.down.sql:5) (src: backend/internal/database/migrations/000080_retired_beta_keys.down.sql:5) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.down.sql:5) (method: for each `*.down.sql`, count the lines that are neither blank nor a `--` comment.)
29. A down file can refuse to run. The 000078 down file raises `stored secrets are sealed: run \`server unseal-secrets --confirm\` with this release first` while any `settings.value` (as text), `webhook_configs.secret` or `users.mfa_secret` starts with `enc:v1:`, the sealed form. Otherwise it drops `users.mfa_fp` and the `secret_key_check` table. The 000083 down file refuses while any custom field is staff only (rule 36). `TestMigration078_DownRefusesWhileSealed` seals one `settings` row only; no test seals a `webhook_configs.secret` or a `users.mfa_secret` value before running the down file. (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:7) (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:10) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownAfterUnsealSucceeds)

### The newest migrations

30. Migration 000077 adds `users.totp_last_step` as a nullable `BIGINT` with no default, so no row is rewritten; its down drops the column with `IF EXISTS`. (src: backend/internal/database/migrations/000077_totp_last_step.up.sql:7) (src: backend/internal/database/migrations/000077_totp_last_step.down.sql:4) (test: backend/internal/database/migration_000077_totp_last_step_test.go#TestMigration077_TOTPLastStep)
31. Migration 000078 creates `secret_key_check`, adds `users.mfa_fp`, backfills it over the plaintext TOTP secrets with the first 16 hex characters of the SHA-256 of the secret, and adds the check `users_mfa_fp_matches_secret`, which requires `mfa_fp` to be empty exactly when `mfa_secret` is empty. The up file seals nothing, because a migration has no key: the first start seals, in `atreststore.Open`, after the migration and after the pool opens. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:6) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:18) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:19) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:23) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_BackfillsFingerprintOverPlaintext) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_SecretKeyCheckRow)
32. Migration 000079 creates the copied-recipient tables `ticket_ccs` and `ticket_cc_optouts` and adds columns to four existing tables: `guest_access_tokens` (`cc_id`, `revoked_at`), `ticket_replies` (`cc_id`, `cc_email`, `by_cc`), `attachments` (`cc_id`, `cc_email`) and `password_reset_tokens` (`sent_to`). It has no data step: no copy exists until someone adds one. Its down deletes every `guest_access_tokens` row with a `cc_id` first, because a CC's link token would otherwise become a working guest link once `cc_id` goes, then drops the constraints, indexes, columns and tables; replies and attachments that a CC wrote keep their text and lose only the link. The feature is in [[copy-recipients]]. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:5) (src: backend/internal/database/migrations/000079_ticket_ccs.down.sql:4) (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp)
33. Migration 000080 deletes the `settings` rows for `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`, sealed or plaintext. Those four keys were added and retired inside the 1.3.0 beta and never shipped; a beta database may still hold one. A live key such as `attachment_reputation_polyswarm_key` is untouched. The down is `SELECT 1;`: a deleted value is not restored, and a second up finds nothing to delete. (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:6) (test: backend/internal/database/migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly)
34. Migration 000081 adds `groups.active BOOLEAN NOT NULL DEFAULT TRUE`, so every existing group is active, and re-creates the constraint `tickets_assignee_group_id_fkey` as `ON DELETE RESTRICT` where 000001 had `ON DELETE SET NULL`. Adding the constraint checks every ticket once, under lock, at start-up, and the database then refuses to delete a group a ticket holds (SQLSTATE `23503`). Its down puts `SET NULL` back and drops `groups.active`, so every archived group is active again and can be routed to; group audit entries already written stay in `audit_log`. (src: backend/internal/database/migrations/000081_group_archive.up.sql:3) (src: backend/internal/database/migrations/000081_group_archive.up.sql:6) (src: backend/internal/database/migrations/000081_group_archive.up.sql:8) (src: backend/internal/database/migrations/000081_group_archive.down.sql:4) (test: backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict)
35. Migration 000082 stores `users_show_items`, `guests_show_types` and `guests_show_items` as `true` when a person exists (a user that is not a service account), so an upgraded install keeps serving the Items and Types 1.2 served; a fresh install, which migrates with an empty `users` table, stores nothing and the three read off. A value already stored is kept (`ON CONFLICT (key) DO NOTHING`). The down is `SELECT 1;`, because a stored `true` cannot be told afterwards from an administrator's own choice. (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.down.sql:5) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_ShowLevelsOnUpgrade) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_UpgradedInstallSeesThe12Levels)
36. Migration 000083 adds `custom_field_defs.staff_only BOOLEAN NOT NULL DEFAULT FALSE` (a constant default, so no rewrite; every field stays as it was). Its down refuses while any field is staff only, with `custom fields are marked staff only; rolling back would show their values to requesters. Clear Who sees it on each of them (Admin > Custom Fields) and run this again; ...`, because dropping the column would show every value such a field holds to the requester of the older release. Deleting the values does not lift the refusal: the check is on the flag alone. (src: backend/internal/database/migrations/000083_custom_field_staff_only.up.sql:11) (src: backend/internal/database/migrations/000083_custom_field_staff_only.down.sql:10) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DefaultKeepsBehaviour) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DownRefusesWithStaffOnly)
37. Migration 000084 adds `custom_field_defs.locked_once_resolved BOOLEAN NOT NULL DEFAULT FALSE`; its down drops the column and does not refuse, because a lock only narrows who may change a value. (src: backend/internal/database/migrations/000084_custom_field_locked.up.sql:12) (src: backend/internal/database/migrations/000084_custom_field_locked.down.sql:4) (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DefaultKeepsBehaviour) (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DownDropsItAndUpRestoresIt)
38. Migration 000085 adds `custom_field_assignments.required_to_resolve BOOLEAN NOT NULL DEFAULT FALSE`; its down drops the column and does not refuse. (src: backend/internal/database/migrations/000085_custom_field_required_to_resolve.up.sql:14) (src: backend/internal/database/migrations/000085_custom_field_required_to_resolve.down.sql:4) (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DefaultKeepsBehaviour) (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DownDropsItAndUpRestoresIt)
39. Migration 000087 creates `idempotency_keys` (`user_id uuid`, `scope text`, `key text` of 1 to 128 characters, `request_hash bytea` of 32 bytes, `ticket_id uuid`, `reply_id uuid` nullable, `created_at timestamptz` default now, primary key `(user_id, scope, key)`) and the index `idempotency_keys_created_at`. It has no foreign keys on purpose: one to `users` would take a share lock on the account row that the last-administrator guards' `FOR UPDATE` locks collide with, and one to `tickets` could not be satisfied because the key is written before the ticket row. The down drops the table, which forgets every key. Migration number 000086 is not used (the webhook layouts migration was renumbered from 000086 to 000088 when this one took 000087 first), as 000048 is not. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:19) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:31) (src: backend/internal/database/migrations/000087_idempotency_keys.down.sql:1) (test: backend/internal/database/migration_000087_idempotency_keys_test.go#TestMigration087_IdempotencyKeys) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations in this release (000072 to 000090)")
40. Migration 000088 adds `webhook_configs.message_layouts jsonb NOT NULL DEFAULT '{}'` with a CHECK that the value is a JSON object, so every existing hook keeps sending its default messages and no row is rewritten. Its down drops the column, and the layouts are lost. (src: backend/internal/database/migrations/000088_webhook_message_layouts.up.sql:6) (src: backend/internal/database/migrations/000088_webhook_message_layouts.down.sql:1) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_DefaultEmptyObject) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_CheckRefusesNonObject) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations in this release (000072 to 000090)")
41. Migration 000089 adds `users.domain_exempt BOOLEAN NOT NULL DEFAULT FALSE`, sets it true for every administrator row that exists when it runs (disabled and deleted rows included), then adds the CHECK `users_domain_exempt_admin_only` (`NOT domain_exempt OR role = 'admin'`). A fresh install migrates with no people, so nothing is exempted there. The down drops the constraint and the column, so the allowed-domain list applies to every administrator again. (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:17) (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:18) (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:19) (src: backend/internal/database/migrations/000089_admin_domain_exemption.down.sql:5) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestMigration000089_ExemptsExistingAdministrators) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestDomainExemptCheck)
42. Migration 000090, in order: raises an exception (`migration 000090: <n> email address(es) are held by more than one live account, differing only in capitals ...`, nothing changed) while any group of live accounts, a disabled one counting as live, shares a lower-cased address; retires each deleted row that shares an address with a row ranked above it (address `deleted-<id>@invalid`, SAML and OIDC subjects cleared) and writes one `email_released` audit entry per retired row (no actor, `replaced_by_user_id` and `email_release_reason` `upgrade_case_twin`); lower-cases every other address without touching `updated_at` or auditing; and adds the CHECK `users_email_lower` (`email = lower(email)`), so the existing unique index makes an address unique ignoring case. The rows rank live first, then the exactly lower-case spelling, then a row SAML did not create, then the oldest, then the lower id. The down drops the CHECK and nothing else: the addresses stay lower case. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:22) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:33) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (src: backend/internal/database/migrations/000090_email_lower_case.down.sql:6) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RetiresDeletedTwinsAndAuditsEach) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_LowerCasesLegacyAddresses) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_DownDropsOnlyTheRule)
43. Migration 000100 (`secret_key_unsealed`) replaces the two column CHECKs on `secret_key_check` with one row CHECK, `secret_key_check_key_or_unsealed`, which admits the unseal marker (key id and canary both empty) as well as a named key. It changes no row. The down deletes the marker row first and then restores the two CHECKs, so a rollback past 000100 removes the marker before the 000078 down drops the table. (new in this change, in `backend/internal/database/migrations/000100_secret_key_unsealed.up.sql:1`) (new in this change, in `backend/internal/database/migrations/000100_secret_key_unsealed.down.sql:3`) (new in this change, in `backend/internal/database/migration_000100_secret_key_unsealed_test.go`, symbol `TestMigration000100_UnsealMarker`) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownAfterUnsealSucceeds)

## Edge cases

1. A database that has a recorded version this tree has no file for, as seen by the checksum helper: not a mismatch, and a second run with the tree's own files passes. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
2. Two branches that both add migration 29: the second tree's tests fail with the number and the file names, and the hint. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
3. A migration file edited after it was applied: the test helper names the version and the file. The upgrade notes say 000076 was edited in place while it was unreleased and that a database that ran an earlier build's 000076 must be recreated or restored, and that the test suite refuses one. The same holds for 000098, also edited in place while unreleased, including a `:edge` image built before the edit (the upgrade notes say so under 000098). (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations in this release (000072 to 000090)")
4. A dirty database: `MigrateReport` refuses it, and the error text contains `dirty` once, with no `running migrations` prefix: the caller adds that. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
5. Migration numbers 000048 and 000086 do not exist: no file has either number. The upgrade notes say 000048 was retired while 1.3.0 was being built so that no pre-release database could skip a migration (a database goes from 000047 straight to 000049), and that 000086 is intentionally unused because the webhook message layouts migration was first numbered 000086 and renumbered to 000088 when the idempotency keys migration took 000087 first. Nothing checks that they stay absent; the gaps are visible only in the file list. (src: backend/internal/database/migrate.go#MigrationFiles) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations in this release (000072 to 000090)")

> [!question] No test pins this.

6. A new migration added with a number lower than one already applied on a database: `Up` reads the file after the recorded version (`Next` of the source) and nothing below it, so the new file is skipped on that database, with no error. The upgrade notes say so, and say a beta database that saw other numbers must be rebuilt. The behaviour comes from golang-migrate v4.19.1, whose source was read for this note. (src: backend/internal/database/migrate.go#migrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")

> [!question] No test pins this.

7. A database at version 90 started by a build whose newest embedded up file is 89: `MigrateReport` refuses it before it applies anything, and the error names 90 and 89. golang-migrate refuses too, with an error that names 90, and it is not `ErrNoChange`. (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
8. The same older build starts on its own schema, and a second start succeeds. (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema)
9. A migration renumbered after it was first written. The git history shows the TOTP step migration committed as `000078_totp_last_step` and renumbered to `000077_totp_last_step` in a later commit, and `000078_secrets_at_rest` added after that; three earlier migrations (now 000068, 000070 and 000071) were renumbered the same way. A database that had applied a file under its earlier number would record that number, and by rule 4 would skip the file that now holds it, or fail the rule 11 check if no file holds it. Such a database must be rebuilt, which the upgrade notes say of a beta database that saw other numbers. (src: backend/internal/database/migrate.go#migrateReport) (method: `git log --follow --name-status` of `000077_totp_last_step.up.sql`, and `git log --diff-filter=R` over the migrations directory.)
10. A down file that the chain test cannot complete on data only 1.3.0 can create, such as a ticket whose reporter is an OAuth client's service user, fails there before it fails on a rollback. (test: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets)

## Procedure (from CONTRIBUTING.md)

The steps a contributor follows, in order. The checker does not read these as citations; the source of each step is named. Steps 6 to 8 are not in CONTRIBUTING.md; each says where it comes from.

1. Add a numbered migration pair to `backend/internal/database/migrations/`, and always write both directions. Take the next number above every number on the target branch (rule 4). A down file that undoes nothing says why in a comment and runs `SELECT 1;` (rule 28). (doc: CONTRIBUTING.md, section "Schema changes")
2. Add queries to `backend/queries/`. (doc: CONTRIBUTING.md, section "Schema changes")
3. Run `sqlc generate` from `backend/` with sqlc v1.31.1, review the diff in `backend/internal/dbgen/`, and never hand-edit that directory. (doc: CONTRIBUTING.md, section "Schema changes") (src: backend/internal/dbgen/db.go#New)
4. Add store methods in `backend/internal/database/<feature>store/` that call the generated functions. (doc: CONTRIBUTING.md, section "Schema changes")
5. Add integration tests before using the new code in domain services or HTTP handlers. (doc: CONTRIBUTING.md, section "Schema changes")
6. Test the migration itself on data. The pattern of the 000078 backfill test, the 000080 test and the 000081 test: build a scratch database, bring it to the number below with golang-migrate, insert the rows the migration must handle, then migrate up and assert; the 000080 and 000081 tests then migrate back down and assert again. The 000077, 000078 and 000079 tests instead run the up and down files in a test transaction on `NewIsolatedDB`. (test: backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict) (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp)
7. Make sure the down file completes in the chain test (rule 27), and that the up file has no `CONCURRENTLY` (rule 6). (src: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets)
8. A migration that creates a table needs one `## <table>` heading in exactly one `data-*` note of the handbook, or the handbook checker reports `table <name> is an H2 in 0 data-* notes, want exactly 1`. The checker reads the `CREATE TABLE` and `DROP TABLE` statements of every up file in number order. (src: tools/handbookcheck/coverage.go#checker.checkTableCoverage) (src: tools/handbookcheck/citations.go#tablesFromMigrations)
11. A stamp a row written before the migration cannot have (000098, the role of the actor at the write): the migration does not backfill it, and no job does. The old rows keep it NULL and a marker column (`role_stamped`, false on those rows only) lets the presence CHECK pass them. Every reader takes the stamp when there is one and otherwise the snapshot the migration kept, through the one function `audit_role_read`. Pinned by `backend/internal/database/migration_000098_read_test.go#TestReadRule_OldRowsReadTheSnapshot`.


## Flows

```mermaid
flowchart LR
    M["write NNNNNN up and down SQL"] --> Q["write queries in backend/queries"]
    Q --> G["sqlc generate in backend/"]
    G --> D["review diff in backend/internal/dbgen"]
    D --> S["store method in internal/database/feature store"]
    S --> T["integration test before domain or handler use"]
    T --> RUN["server start: MigrateReport applies up files"]
```

The order a contributor follows, from CONTRIBUTING.md, and the point at which the server applies the file at start. (doc: CONTRIBUTING.md, section "Schema changes") (src: backend/cmd/server/main.go#run)

```mermaid
sequenceDiagram
    participant R as run
    participant M as MigrateReport
    participant G as golang-migrate
    participant P as Postgres
    R->>R: secretsKey from SESSION_SECRET
    R->>M: MigrateReport(MigrateURL(DATABASE_URL))
    M->>G: open source (embedded files) and database
    M->>G: read recorded version
    M->>M: refuse if recorded version is above latestVersion
    M->>G: Up
    G->>P: pg_advisory_lock (waits)
    G->>P: refuse if dirty, or if the version has no file
    loop each file above the recorded version
        G->>P: set version, dirty true
        G->>P: run the file as one string
        G->>P: set version, dirty false
    end
    G->>P: pg_advisory_unlock
    M-->>R: Migration From, To
    R->>R: log database migrated from F to T
    R->>P: open the pool, then atreststore.Open seals
```

What `run` does around the migration, in order, and what golang-migrate does inside `Up`. A failed file stops the loop with the row dirty; `run` then returns `running migrations:`. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#migrateReport)

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

- `DATABASE_URL` is the database the server migrates at start; it is required. See [[env-vars]]. (src: backend/internal/config/config.go#Config.DatabaseURL)
- `SESSION_SECRET` must be long enough for the at-rest key, and is checked before the migration (rule 12). See [[env-vars]].
- `TEST_DATABASE_URL`, `CI` and `TEST_DATABASE_OPTIONAL` decide whether a database test runs, skips or fails (rule 21). See [[env-vars]], [[backend-integration-tests]] and [[ci-pipelines]].
- `GHD_TEST_INSTANCE` names a separate test database to the script `scripts/test-db.sh`, which the mismatch hint tells a developer to run with `down`. (src: backend/internal/testutil/migrationcheck.go#hint)
- The sqlc configuration is in `backend/sqlc.yaml`. There is no environment variable.

## Events and audit

Not applicable: the runner writes no audit entry by itself. A migration may write audit entries as part of its SQL: 000072 writes one per account whose keys it deletes. The upgrade notes list which ones. (doc: docs/upgrade-notes-1.3.0.md, section "Migrations in this release (000072 to 000090)")

## Security notes

- A migration runs with the role named in `DATABASE_URL`, and is applied before the server opens its pool. (src: backend/cmd/server/main.go#run)
- The embedded migrations are compiled into the binary, so the file that runs is the file in the image. (src: backend/internal/database/migrate.go#migrationsFS)
- A migration holds no key. Stored secrets are sealed by the first start after 000078, not by the file, and the 000078 down refuses while any is sealed (rules 29 and 31). (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:10)
- A down file can destroy data. 000079's down deletes CC link tokens, 000081's down turns every archived group active, and 000089's down forgets every administrator's domain exemption; run one only from the rollback procedure of the upgrade notes, after a backup. (src: backend/internal/database/migrations/000079_ticket_ccs.down.sql:4) (src: backend/internal/database/migrations/000081_group_archive.down.sql:7)

## Tests that pin it

- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify`: the four cases of the checksum helper (the same tree again, a recorded version the tree lacks, another branch's file under the same number, a file edited after it was applied).
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses`: a file added after recording is accepted.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded`: a new version below the recorded top, which golang-migrate skipped, is refused (rule 25a).
- `backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything`: the Go refusal of rule 12a leaves the schema at its old version and not dirty.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ConcurrentFirstUse`, `#TestMigrateAndVerify_WaitsForTheLock` and `#TestMigrateAndVerify_ReleasesTheLock`: the helper's lock.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched`: a mismatch leaves no `schema_migrations` and no `users` table.
- `backend/internal/testutil/dbenv/dbenv_test.go#TestDecide`: run, skip or fail by URL, `CI` and `TEST_DATABASE_OPTIONAL`. `#TestOnlyDbenvReadsTheDatabaseURL`: no other Go file reads `TEST_DATABASE_URL`.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan`: a database at version 21 is migrated to the newest version, and the text is `database migrated from 21 to N`; a second run says `database schema at N, no migrations needed`.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero`: a new database reports `From` 0.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo`: six concurrent callers, exactly one reports the work.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase`: a dirty version is refused, and the error contains `dirty`.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`: an older source refuses a database at a newer version, and the build's own check names both versions.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema`: the same older build starts on its own schema.
- `backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets`: the whole down chain runs on 1.3.0-only data.
- `backend/internal/database/migration_000077_totp_last_step_test.go#TestMigration077_TOTPLastStep`: the 000077 column, its down and a repeated down.
- `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_BackfillsFingerprintOverPlaintext`, `#TestMigration078_SecretKeyCheckRow`: the backfill and the one-row check table. `#TestMigration078_DownRefusesWhileSealed` and `#TestMigration078_DownAfterUnsealSucceeds`: the down refuses while a `settings` value is sealed, and runs after an unseal.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp`: the 000079 round trip; the CC token is deleted by the down and a guest's survives.
- `backend/internal/database/migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly`: the four keys go and a live key stays.
- `backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict`: `groups.active`, the `RESTRICT` and its reversal.

No test checks that every number has both an up and a down file, or that the numbers have no unexplained gap. The pairing was checked by the listing in Rules rule 2.

## Rebuild checklist

What to produce, and the behaviour that proves it.

- Embed `migrations/*.sql` in the binary and expose it as an `fs.FS` rooted at the directory. Proof: the embedded set holds 96 pairs from 000001 to 000098 with no 000048 and no 000086 (rules 1 and 2).
- `MigrateURL`, `Migration` with `String`, `Migrate` and `MigrateReport` over golang-migrate v4 with the pgx v5 driver and the `iofs` source. Proof: the migrate-report tests (rules 5, 8, 13).
- The refusal of a database newer than the build before anything is applied, with the exact message of rule 10. Proof: `TestMigrate_OlderSourceRefusesNewerSchema`.
- The start order of rule 12: key first, migrations, pool, sealing. Proof: a short `SESSION_SECRET` leaves the schema unchanged.
- `ReplySearchSchemaSQL` for the `prepare-reply-search` subcommand (rule 15).
- `backend/sqlc.yaml` as in rules 16 and 17, sqlc v1.31.1, with `dbgen` committed. Proof: `sqlc diff` is empty (rule 20).
- `dbenv` and the test helpers `NewDB`, `NewIsolatedDB` and `migrateAndVerify` (rules 21 to 26). Proof: the helper tests above.
- The five-step procedure and the three added steps, and a migration test per migration in the style of rule 6 of the procedure.
- Related notes: [[migration-history]], [[schema-conventions]], [[copy-recipients]], [[pkg-atrest]].

## Open questions

No DESIGN-versus-code or code-versus-comment disagreement was found for this note. The items that no test pins carry the conventional callout where they appear: rule 20 and edge cases 5 and 6.
