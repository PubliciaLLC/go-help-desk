---
title: "Package database"
type: package
area: code-map
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/database/db.go
  - backend/internal/database/migrate.go
  - backend/internal/database/tx.go
  - backend/internal/database/secretstore.go
  - backend/internal/database/convert.go
  - backend/internal/database/dbretry/**
  - backend/internal/database/migrations/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [database core, migrate, tx helpers, dbretry]
---
# Package database

`backend/internal/database` (the core files), with its sub-package `backend/internal/database/dbretry`

## Responsibility

The core package opens the Postgres pool, runs the embedded migrations, and provides the transaction helpers, the instance-secret store and the nullable-column converters that every store package uses. It owns no business rule. Its sub-package `dbretry` owns one rule: when an aborted database write is run again. The stores themselves are in [[pkg-database-stores]]; the generated query code they call is in [[pkg-dbgen]]; the transaction runner that drives several stores is `backend/internal/database/txrunner`, listed in [[pkg-database-stores]].

**Spec:** no DESIGN.md heading names this package. Schema and migration rules are in [[schema-conventions]] and [[migration-history]]. DESIGN.md wins on conflict.

## Imports

- Allowed: `github.com/jackc/pgx/v5/pgxpool` (the pool), `github.com/golang-migrate/migrate/v4` and its `iofs` and pgx5 drivers (through `migrate.go`), `github.com/jackc/pgx/v5` and its `pgconn` (one direct connection for the pre-migration address check, Rule 4b), `github.com/google/uuid`, `database/sql`, `embed`, `io/fs`, and the module's `internal/dbgen` (for `Queries`) and `internal/database/dbretry` (for `InTxRetry`). This is the L2 layer: it may import these two and nothing from the domain.
- Forbidden: `internal/domain/...`, `internal/server`, `internal/config`. The package takes the URL and the queries as arguments and never reads the environment. (src: backend/internal/database/db.go#New)
- `dbretry` imports only `github.com/jackc/pgx/v5/pgconn` and the standard library. It imports no module package.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `New` | func | Opens a `pgxpool.Pool` on a URL with `application_name` set to its `appName` argument, pings it, and returns it. It closes the pool if the ping fails. (src: backend/internal/database/db.go#New) |
| `migrateReport` | func | `MigrateReport` on a given migration file system, so a test can run an older set of files. It also stops between files when the context is done. It refuses a database newer than the highest file. (src: backend/internal/database/migrate.go#migrateReport) |
| `latestVersion` | func | The highest version number among the `*.up.sql` files of a file system. (src: backend/internal/database/migrate.go#latestVersion) |
| `MigrateURL` | func | Rewrites a `postgres://` or `postgresql://` URL to the `pgx5://` scheme the migrate driver needs, and removes its `pool_*` query parameters. Strings without one of these schemes or `pgx5://` are returned unchanged. (src: backend/internal/database/migrate.go#MigrateURL) |
| `Migration` | type | `From` and `To`, the schema versions a migrate call started and ended on. (src: backend/internal/database/migrate.go#Migration) |
| `Migration.String` | method | "database schema at N, no migrations needed" when `From` equals `To`, otherwise "database migrated from F to T". `cmd/server` logs this text (src: backend/internal/database/migrate.go#Migration.String) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan). |
| `emailLowerCaseVersion` | const | 90: the migration that makes addresses lower case and unique ignoring case. (src: backend/internal/database/migrate.go#emailLowerCaseVersion) |
| `liveEmailTwinGroups` | const | The SQL that counts the addresses held by more than one live account (disabled counts as live) that differ only in capitals; it reads only `users.email` and `users.deleted_at`, which exist at every schema version. (src: backend/internal/database/migrate.go#liveEmailTwinGroups) |
| `refuseLiveEmailTwins` | func | Opens one `pgx` connection (the `pgx5://` scheme turned back to `postgres://`), runs `liveEmailTwinGroups`, and returns an error naming the count, `server email-twins` and the 1.3.0 upgrade notes when it is above 0. A database with no `users` table (SQLSTATE `42P01`) passes. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) |
| `Migrate` | func | Runs `MigrateReport` and discards the report. (src: backend/internal/database/migrate.go#Migrate) |
| `MigrateReport` | func | Runs every pending up migration and returns the versions before and after. It passes the embedded `MigrationFiles` to `migrateReport`. (src: backend/internal/database/migrate.go#MigrateReport) |
| `MigrateNotify` | func | `MigrateReport`, and calls its `starting` argument just before running pending migrations, so `cmd/server` can log that an upgrade has begun. With several replicas, one that waits on the lock may announce work another does. (src: backend/internal/database/migrate.go#MigrateReport) |
| `schemaVersion` | func | Reads the current version, and 0 when none is recorded. (src: backend/internal/database/migrate.go#schemaVersion) |
| `MigrationFiles` | func | Returns the embedded migration files, rooted at `migrations`, for the test harness. (src: backend/internal/database/migrate.go#MigrationFiles) |
| `ReplySearchSchemaSQL` | func | Returns the SQL of migration 000062, read from the embedded files, for the pre-build command. (src: backend/internal/database/migrate.go#ReplySearchSchemaSQL) |
| `migrationsFS` | var | The embedded `migrations/*.sql` files. (src: backend/internal/database/migrate.go#migrationsFS) |
| `InTx` | func | Runs a function in one read-write transaction, committing on success and rolling back on any error. With a nil `*sql.DB` it runs the function on the queries as they are. (src: backend/internal/database/tx.go#InTx) |
| `InTxRetry` | func | `InTx`, run again under `dbretry.Do` when Postgres aborts the transaction to break a lock cycle; the function it runs must keep no state between attempts. (src: backend/internal/database/tx.go#InTx) |
| `InSnapshot` | func | Runs a function in one read-only REPEATABLE READ transaction that is always rolled back. (src: backend/internal/database/tx.go#InSnapshot) |
| `LockForFactorWrite` | func | Locks the account row and reports whether the session's security epoch still matches. (src: backend/internal/database/tx.go#LockForFactorWrite) |
| `LockForCredentialWrite` | func | Reads the account row FOR SHARE and reports whether the session's security epoch still matches, for a credential that is not a factor (src: backend/internal/database/tx.go#LockForCredentialWrite) |
| `SecretStore` | type | A wrapper over the instance-secret queries. (src: backend/internal/database/secretstore.go#SecretStore) |
| `NewSecretStore` | func | Builds a `SecretStore` on the queries. (src: backend/internal/database/secretstore.go#NewSecretStore) |
| `SecretStore.InsertIfAbsent` | method | Inserts a named secret, doing nothing when the name exists. (src: backend/internal/database/secretstore.go#SecretStore.InsertIfAbsent) |
| `SecretStore.Get` | method | Reads a named secret. (src: backend/internal/database/secretstore.go#SecretStore.Get) |
| `StorableText` | func | Reports whether a string can be compared with a Postgres text column: valid UTF-8 and no NUL byte (Postgres refuses it with SQLSTATE 22021). A lookup by a key that fails it matches no row, so a caller answers its ordinary miss and does not send it to the database. Used by the OIDC, passkey-name, settings and SSO handlers, `ticketstore` and `authstore` (#747, #749) (src: backend/internal/database/convert.go#StorableText) (test: backend/internal/database/convert_text_test.go#TestStorableText). |
| `NullUUID`, `NullString`, `NullBool`, `NullTime`, `NullInt64` | funcs | Convert a pointer to the `sql.Null*` type; a nil pointer becomes an invalid value. (src: backend/internal/database/convert.go#NullUUID) (src: backend/internal/database/convert.go#NullString) (src: backend/internal/database/convert.go#NullBool) (src: backend/internal/database/convert.go#NullTime) (src: backend/internal/database/convert.go#NullInt64) |
| `UUIDPtr`, `StringPtr`, `BoolPtr`, `TimePtr`, `Int64Ptr` | funcs | The reverse: an invalid `sql.Null*` becomes nil. (src: backend/internal/database/convert.go#UUIDPtr) (src: backend/internal/database/convert.go#StringPtr) (src: backend/internal/database/convert.go#BoolPtr) (src: backend/internal/database/convert.go#TimePtr) (src: backend/internal/database/convert.go#Int64Ptr) |
| `dbretry.Attempts` | const | How many times a retryable write is tried: 3. (src: backend/internal/database/dbretry/dbretry.go#Attempts) |
| `dbretry.IsRetryable` | func | True when the error wraps a `pgconn.PgError` with SQLSTATE `40P01` (deadlock) or `40001` (serialization failure). (src: backend/internal/database/dbretry/dbretry.go#IsRetryable) |
| `dbretry.Pause` | func | Waits 10 ms plus a random 0 to 40 ms, or returns the context error. (src: backend/internal/database/dbretry/dbretry.go#Pause) |
| `dbretry.Do` | func | Runs a function up to `Attempts` times, pausing between tries, and returns the last error. (src: backend/internal/database/dbretry/dbretry.go#Do) |

## Who calls it

- `cmd/server/main.go` calls `MigrateNotify` (with `MigrateURL`), `New`, and `NewSecretStore`. The resolution of the JWT key reads the secret store. (src: backend/cmd/server/main.go#run)
- `cmd/server/unlock.go`, `resetfactors.go`, `secrets.go`, `emailtwins.go` and `prepare_reply_search.go` call `New` (as `go-help-desk-cli`); the last also calls `ReplySearchSchemaSQL`.
- `internal/testutil` calls `New`, `Migrate` and `MigrationFiles` to build the test databases. Its `migrateAndVerify` checks each recorded version against a checksum of the file this tree carries (#307) and, since #545, refuses a version that this tree has, that the test database has never seen, while a higher version is recorded and the database is at or past it: golang-migrate applies only versions above the one a database is at, so such a migration was skipped and the tests would fail later on a missing table with nothing pointing at the cause. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded)
- The store packages call `InTx`, `InSnapshot`, `LockForFactorWrite`, `LockForCredentialWrite` and the converters. Stores that retry a whole transaction call `InTxRetry`. `authstore`, `userstore`, `txrunner` and this package import `dbretry` (non-test files); see [[pkg-database-stores]].
- `internal/server` handlers call `StorableText` to refuse a NUL byte or invalid UTF-8 in a caller's text as a real client error before it reaches a query (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish).
- `cmd/server/emailtwins.go` (the `email-twins` command) lists the rows that share an address ignoring case, in the order migration 000090 ranks them, against a database that is not migrated yet. (src: backend/cmd/server/emailtwins.go#twinRows)

## Migrations

The embedded directory `backend/internal/database/migrations/` holds 190 files: 95 migrations, each as `NNNNNN_name.up.sql` and `NNNNNN_name.down.sql`. The numbers run from `000001` to `000097` with `000048` and `000086` absent, so 97 numbers minus two gaps is 95 (counted with `ls`; every up file has a down file). `golang-migrate` records only the version number, so a gap is harmless but a number is never reused. The highest version is what `latestVersion` returns, and a database above it is refused (Rule 4a). The history and conventions are in [[migration-history]] and [[schema-conventions]]. The migrations added since the 1.3.0 beta began to take shape, 000079 to 000092, are:

- `000079_ticket_ccs`: the copy recipients. Tables `ticket_ccs` and `ticket_cc_optouts`; `guest_access_tokens` gains `cc_id` and `revoked_at` (a composite foreign key to `ticket_ccs(id, ticket_id)`, so a copy's link cannot name another ticket's copy row); `ticket_replies` and `attachments` gain `cc_id` and `cc_email` (and replies `by_cc`), and `password_reset_tokens` gains `sent_to` (#737). The down file reverses it (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp).
- `000080_retired_beta_keys`: deletes four settings keys that were added and retired inside the 1.3.0 beta (`attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider`, `attachment_reputation_api_key`). Its down file restores nothing, because a deleted (possibly sealed) value cannot be restored; running it up again deletes nothing (#738) (test: backend/internal/database/migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly).
- `000081_group_archive`: adds `groups.active BOOLEAN NOT NULL DEFAULT TRUE` and replaces the foreign key `tickets.assignee_group_id` to `groups(id)` (was `ON DELETE SET NULL`) with `ON DELETE RESTRICT`, so a group a ticket points at cannot be deleted, only archived (#748). The up file scans `tickets` once under lock at start-up. The down file puts `SET NULL` back and drops the column (test: backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict).
- `000082_cti_levels_on_upgrade`: inserts the settings `users_show_items`, `guests_show_types` and `guests_show_items` as `true` when a person (a user that is not a service account) already exists, so an upgraded install keeps the levels 1.2 served; a fresh install gets nothing and the three read off. `ON CONFLICT DO NOTHING`, so an administrator's stored choice wins (#711). The down file is deliberately a no-op, because the up step cannot be told apart afterwards from a chosen "on" (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_ShowLevelsOnUpgrade).
- `000083_custom_field_staff_only`: adds `custom_field_defs.staff_only BOOLEAN NOT NULL DEFAULT FALSE` (#603). The down file refuses while any field is staff only, because dropping the column would show those values to requesters of the older release (src: backend/internal/database/migrations/000083_custom_field_staff_only.up.sql:11) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DownRefusesWithStaffOnly).
- `000084_custom_field_locked`: adds `custom_field_defs.locked_once_resolved BOOLEAN NOT NULL DEFAULT FALSE` (#603). The down file drops it without refusing (src: backend/internal/database/migrations/000084_custom_field_locked.up.sql:12) (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DownDropsItAndUpRestoresIt).
- `000085_custom_field_required_to_resolve`: adds `custom_field_assignments.required_to_resolve BOOLEAN NOT NULL DEFAULT FALSE`, the place's setting that holds back a resolve until the field has a value (#603). The down file drops it without refusing (src: backend/internal/database/migrations/000085_custom_field_required_to_resolve.up.sql:14) (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DownDropsItAndUpRestoresIt).
- `000087_idempotency_keys`: creates `idempotency_keys` (primary key `user_id, scope, key`; `key` 1 to 128 characters; `request_hash` a 32-byte `bytea`; `ticket_id`, nullable `reply_id`, `created_at`) with an index on `created_at` for the hourly sweep. It has no foreign keys on purpose: a key-share lock on the account row would join the lock cycle the last-administrator guards close, and the key is written before the ticket row exists. The down file drops the table (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:19) (test: backend/internal/database/migration_000087_idempotency_keys_test.go#TestMigration087_IdempotencyKeys).
- `000088_webhook_message_layouts`: adds `webhook_configs.message_layouts jsonb NOT NULL DEFAULT '{}'` with a CHECK that the value is a JSON object, so every existing hook keeps sending its format's default messages (#697). The down file drops the column (src: backend/internal/database/migrations/000088_webhook_message_layouts.up.sql:7) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_DefaultEmptyObject) (test: backend/internal/database/database_test.go#TestMigration_MessageLayouts_CheckRefusesNonObject).
- `000089_admin_domain_exemption`: adds `users.domain_exempt BOOLEAN NOT NULL DEFAULT FALSE`, sets it true for every existing administrator row (disabled and deleted ones included) so the upgrade does not lock out an administrator who signs in only through single sign-on with an address off the allowed-domain list, and adds the CHECK `users_domain_exempt_admin_only` (`NOT domain_exempt OR role = 'admin'`). A fresh install exempts nobody. The down file drops the constraint and the column; the choices are lost (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:18) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestMigration000089_ExemptsExistingAdministrators) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestDomainExemptCheck).
- `000090_email_lower_case`: an address has one spelling, lower case. It stops with an error when two live accounts (disabled counts as live) hold one address in different capitals, changing nothing (`server email-twins` lists them); retires a deleted row that shares an address with a kept row (its address becomes `deleted-<id>@invalid`, both SSO subjects clear, and one `email_released` audit entry per row carries `replaced_by_user_id` and the reason `upgrade_case_twin`); lower-cases every other address without touching `updated_at`; and adds the CHECK `users_email_lower`. The row that keeps the address is chosen live first, then the exact lower-case spelling, then a row SAML did not create, then the oldest, then the lower id. The down file drops only the CHECK: addresses stay lower case (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:29) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RetiresDeletedTwinsAndAuditsEach) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_DownDropsOnlyTheRule).
- `000091_password_reset_epoch`: adds `password_reset_tokens.account_epoch`, filled from `users.session_epoch` for links already mailed, so a later recovery ends a link.
- `000092_ticket_links_target_index`: the index `ticket_links_target_idx` on `ticket_links (target_ticket_id)`; no data step.
- `000093_saml_subject_unique`: clears duplicate SAML NameIDs among live accounts, keeping an enabled one before a disabled one, then an administrator, then the oldest (one `saml_subject_cleared` audit entry each) and makes `users_saml_subject_idx` unique over live accounts.
- `000094_mfa_lock_count`: adds `users.mfa_lock_count`, the count of second-factor locks in a row, which sets the length of the next one.
- `000095_sso_link_provider`: `users.saml_provider` and `users.oidc_provider`; both subject indexes become unique per provider.
- `000096_smtp_stale_rows`: deletes the `smtp_*` settings rows 1.2.0 could have stored.
- `000097_sso_link_needs_provider`: two CHECKs, a SAML or OIDC subject has a provider.

`ReplySearchSchemaSQL` reads `000062_reply_search.up.sql` and `000104_reply_search_document.up.sql` from the embedded files for the `prepare-reply-search` command. 34 test files named `migration_0000NN_*_test.go` pin individual migrations; they need Postgres. `migration_isolation_guard_test.go` reads the test files and refuses a migration test that runs a down step against a table of the shared test database without its own database or temporary tables (#682), because the table lock it takes waits on every other package's tests.

## Rules

1. `New` parses the URL with `pgxpool.ParseConfig`, sets the `application_name` runtime parameter to `appName`, opens the pool with `pgxpool.NewWithConfig`, pings it, and closes the pool before returning an error if the ping fails. A URL that does not parse is an error before any pool is opened. The `appName` values in use are `go-help-desk` (the server), `go-help-desk-cli` (the operator commands) and `go-help-desk-test` (tests). The secrets commands refuse to run while a connection named `go-help-desk` is open (`serverAppName` in `atreststore/ops.go`), so the server's name is part of that fence. (src: backend/internal/database/db.go#New) (test: backend/internal/database/db_test.go#TestNew_SetsApplicationName)
2. `MigrateURL` changes the scheme of a `postgres://` or `postgresql://` URL to `pgx5://`, and removes the query parameters whose name starts with `pool_` (from a `pgx5://` URL too). Those are pgxpool settings; the migrator's plain connection would send them to Postgres. The rest of the URL is not re-encoded. Any other string is returned as it is. (src: backend/internal/database/migrate.go#MigrateURL)
3. The migrations are compiled in with `embed` from `migrations/*.sql`. `MigrationFiles` returns that directory as a file system rooted at `migrations`, and the migrate source reads from its root. (src: backend/internal/database/migrate.go#migrationsFS) (src: backend/internal/database/migrate.go#MigrationFiles)
4. `MigrateReport` runs `Up` once. `ErrNoChange` is not an error. Once the context is done no further file is started (the driver is wrapped so that marking one dirty is refused), the running file finishes, and the error wraps the context's: `stopped at schema N; start the server again to continue`. (src: backend/internal/database/migrate.go#MigrateReport)
4a. Before `Up`, `migrateReport` reads the highest version in the build's files (`latestVersion`). When the database's schema version is greater, it refuses with an error that names both versions, and it changes nothing. golang-migrate also refuses such a database by itself, because no file has the database's version. This check runs first so that the refusal names both versions and nothing is touched. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#latestVersion) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema)
4b. Before `Up`, `migrateReport` also refuses an upgrade across migration 000090 when two live accounts hold one address in different capitals: when the database's version is below 90 and the build's newest migration is 90 or more, it runs `refuseLiveEmailTwins`. The refusal comes before golang-migrate marks anything, so the schema stays at its old version and is not dirty; the SQL refusal inside the migration would leave the database dirty and the operator would have to edit `schema_migrations` by hand. Deleted twins do not block. A build whose newest migration is below 90 does not look. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_DeletedTwinsDoNotBlock) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_TwinCheckOnlyWhen090IsPending)
5. When `Up` makes no change, `From` is set to `To`, so a replica that waited on the lock reports nothing applied. (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo)
6. A database that has never been migrated reports version 0 as `From`. (src: backend/internal/database/migrate.go#schemaVersion) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero)
7. The doc comment of `Migrate` says it uses an advisory lock, so several replicas can start at once. This file takes no lock itself; the lock comes from the migrate driver that `migrate.go` imports (`github.com/golang-migrate/migrate/v4/database/pgx/v5`). (src: backend/internal/database/migrate.go#Migrate)
8. `InTx` commits when the function returns nil and rolls back otherwise, and a rollback after a commit is a no-op. A commit error is wrapped as `committing`. (src: backend/internal/database/tx.go#InTx)
9. A nil `*sql.DB` makes `InTx` and `InSnapshot` run the function on the queries directly, with no transaction. The comment says this is the test harness mode. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/tx.go#InSnapshot)
10. `InSnapshot` opens a transaction at REPEATABLE READ and read-only, and always rolls back. (src: backend/internal/database/tx.go#InSnapshot) (test: backend/internal/database/tx_snapshot_test.go#TestInSnapshot)
11. `LockForFactorWrite` treats `sql.ErrNoRows` from the lock query as "session ended" and returns false with no error. Any other error is wrapped as `locking account`. (src: backend/internal/database/tx.go#LockForFactorWrite)
12. `SecretStore.InsertIfAbsent` is a no-op on an existing name (the query uses `ON CONFLICT (name) DO NOTHING`). (src: backend/internal/database/secretstore.go#SecretStore.InsertIfAbsent) (src: backend/queries/instance_secrets.sql:2) (test: backend/internal/database/secretstore_test.go#TestSecretStore_InsertIfAbsentAndGet)
13. The converters map a nil pointer to an invalid `sql.Null*` and back. (src: backend/internal/database/convert.go#NullString) (src: backend/internal/database/convert.go#StringPtr)
13a. `StorableText` is true for the empty string, ASCII and multi-byte UTF-8, and false for a string that holds a NUL byte (at the start, the end or the middle) or is not valid UTF-8. (src: backend/internal/database/convert.go#StorableText) (test: backend/internal/database/convert_text_test.go#TestStorableText)
14. `dbretry.IsRetryable` matches only SQLSTATE `40P01` and `40001`. Any other error, including a wrapped one that is not a `PgError`, is not retryable. (src: backend/internal/database/dbretry/dbretry.go#IsRetryable) (test: backend/internal/database/dbretry/dbretry_test.go#TestIsRetryable)
15. `dbretry.Do` runs the function at most `Attempts` (3) times. It returns the first error that is not retryable, the error of the last attempt, or the context error if the pause is cancelled. (src: backend/internal/database/dbretry/dbretry.go#Do) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_Attempts) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_ACancelledContextStopsTheRetries)
16. `dbretry.Do` uses `Pause` between attempts when the caller passes a nil pause. The pause is random between 10 and 50 ms. (src: backend/internal/database/dbretry/dbretry.go#Pause)
17. `LockForCredentialWrite` reads the account row FOR SHARE in the transaction it runs in, and reports whether the account still has the session's security epoch. `sql.ErrNoRows` (the account is missing or soft-deleted) gives false with no error; a moved epoch returns a row whose `current` is false, which is also returned as false. Any other error is wrapped as `locking account`. (src: backend/internal/database/tx.go#LockForCredentialWrite) (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor) (DB test)

## Edge cases

1. A `pgx5://` URL passed to `MigrateURL`: only its `pool_*` parameters are removed; the table test `TestMigrateURL` covers it. (src: backend/internal/database/migrate.go#MigrateURL)

2. A database that is already at the latest version: `From` and `To` are equal, and the result says no migrations were needed. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
2a. A database whose schema is newer than the build's highest migration (for example a build whose newest migration is 89, on a database at 90): refused before anything runs (Rule 4a). (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
3. A dirty database: `MigrateReport` refuses to run, and names the version and file. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
4. A deadlock (`40P01`) on the first attempt and success on the second: `Do` returns nil. (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_Attempts)
5. A context cancelled during the pause: `Do` returns the context error, not the last database error. (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_ACancelledContextStopsTheRetries)
6. A third consecutive `40P01` abort: returned, not retried again. (src: backend/internal/database/dbretry/dbretry.go#Do) (test: backend/internal/database/dbretry/dbretry_test.go#TestDo_Attempts)
7. A name outside the database's allowed list is refused on insert by a CHECK constraint, not by this package. (test: backend/internal/database/secretstore_test.go#TestSecretStore_UnknownName)
8. `SecretStore.Get` on a name with no row: returns an error wrapping the query's error. No test pins this. (src: backend/internal/database/secretstore.go#SecretStore.Get)

> [!question] No test pins this. `TestSecretStore_UnknownName` pins the CHECK refusal on insert, not the read. (src: backend/internal/database/secretstore.go#SecretStore.Get)
9. `InSnapshot` with a nil database runs without a transaction. (src: backend/internal/database/tx.go#InSnapshot) (test: backend/internal/database/tx_snapshot_test.go#TestInSnapshot)

## Flows

```mermaid
sequenceDiagram
    participant M as cmd/server main
    participant D as database.MigrateReport
    participant G as golang-migrate
    participant P as pgxpool
    M->>D: MigrateURL(DATABASE_URL)
    D->>G: NewWithSourceInstance (embedded migrations)
    D->>G: schemaVersion
    D->>D: refuse if the database is newer than the build's files
    D->>D: refuseLiveEmailTwins (when 000090 is pending)
    D->>G: Up (advisory lock in driver)
    D->>G: schemaVersion
    alt ErrNoChange
        D-->>M: From = To
    else applied
        D-->>M: From, To
    end
    M->>P: New(DATABASE_URL, appName) pings the pool
```

Startup order for the schema and the pool: migrations run first, then the pool is opened (`cmd/server/main.go`, function `run`). The pool is opened separately from the migrate connection. Drawn from `MigrateReport` and `New`. (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/internal/database/db.go#New)

## Interfaces

### REST

Not applicable: no routes.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

- `DATABASE_URL` (required, no default): read by `cmd/server` and passed to `New` and `MigrateURL`. See [[env-vars]] and [[pkg-config]].
- Pool sizing: `New` sets `application_name` and nothing else on the pool config, so pgxpool's defaults apply unless the URL carries `pool_*` parameters. `NewLimited` also caps the connections and sets the pool's minimums to zero: 1 for the start that waits for its secrets, 2 for the ticket lookups. (src: backend/internal/database/db.go#New)

## Events and audit

Not applicable: the package writes no events and no audit entries.

## Security notes

- The migrate and pool calls take the URL as given. This package has no log call in its non-test files, so it does not log the URL.
- `SecretStore` holds the JWT key and other instance secrets as bytes in `instance_secrets`. The stored key is unencrypted, as [[adr-0012-jwt-key-stored-unencrypted]] records. The secrets-at-rest work (migration 000078, `atreststore`) seals the secret settings, the webhook signing secrets and the TOTP secrets, and does not cover `instance_secrets`. (src: backend/internal/database/atreststore/open.go#allLocations)
- `InSnapshot` and `InTx` run the function as one database transaction, so a partial write inside the function does not persist. Each store chooses whether to use them.

## Tests that pin it

- `backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan`: from 21 to the latest version, and the message text.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero`: a new database reports 0.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo`: concurrent replicas; only the one that applied the migrations reports a change.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase`: a dirty database is refused and the error says dirty, without the caller's prefix.
- `backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything`: two live accounts on one address in other capitals stop an upgrade from 89 and leave the schema at 89, not dirty, and no row touched.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`: a set of files without the newest version refuses a database at that version, and the message names both versions.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema`: the embedded files start and re-run on their own schema.
- `backend/internal/database/db_test.go#TestNew_SetsApplicationName`: `application_name` is the `appName` argument (needs Postgres).
- `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed`: the down migration refuses while a secret is sealed (needs Postgres; the body is cited, not run here).
- `backend/internal/database/tx_test.go#TestInTx`: the transaction helper (name only; body not read for this note).
- `backend/internal/database/tx_snapshot_test.go#TestInSnapshot`: a second read in the snapshot does not see a row committed between the two reads.
- `backend/internal/database/secretstore_test.go#TestSecretStore_InsertIfAbsentAndGet`: insert, then read back the same bytes.
- `backend/internal/database/secretstore_test.go#TestSecretStore_InsertIfAbsentRaceCondition`: concurrent inserts (name only; body not read for this note).
- `backend/internal/database/secretstore_test.go#TestResolveJWTSecret_AgainstRealStore_SurvivesRestart`: the JWT key survives a restart (name only; body not read for this note).
- `backend/internal/database/dbretry/dbretry_test.go#TestIsRetryable`, `#TestDo_Attempts`, `#TestDo_ACancelledContextStopsTheRetries`: the retry rule.
- `backend/internal/database/convert_text_test.go#TestStorableText`: six cases (empty, ASCII, multi-byte UTF-8, a trailing NUL, a NUL in the middle, a byte that is not UTF-8).
- `backend/internal/database/secretstore_test.go#TestSecretStore_CheckConstraint`: a value shorter than 32 bytes is refused by the table's CHECK.
- `backend/internal/database/secretstore_test.go#TestSecretStore_UnknownName`: a name outside the allowed list is refused by the table's CHECK.
- The top `database` directory holds 124 `_test.go` files (234 with the store sub-packages; counted at the pinned sha), most of them store and migration tests that need Postgres; the ones cited here are the ones that pin the core package.

Only the `dbretry` tests and `TestStorableText` are DB-free; the others need Postgres (they use `testutil.NewDB` or `dbenv.URL`, so they skip without a database, or fail under `CI=true` unless the job sets `TEST_DATABASE_OPTIONAL=1`; see [[pkg-testutil]]). The nullable converters have no test (Rule 13).

## Rebuild checklist

- [ ] C1 n/a: the package touches `instance_secrets` only through `SecretStore`; the table is listed in [[data-instance-and-misc]]
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 `DATABASE_URL` linked to [[env-vars]]
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0012-jwt-key-stored-unencrypted]]
- [ ] C10 open questions flagged
- [ ] C11 the retry rule (three attempts, two SQLSTATEs), the migration report, and the transaction modes are stated here
- [ ] A rebuild embeds the migration files, runs them once at start with a report of the versions, and retries only `40P01` and `40001`, three times.

## Open questions

> [!question] The nullable converters in `convert.go` (`Null*` and `*Ptr`) have no test. Their behaviour (nil to invalid, and back) is read from the code only. (src: backend/internal/database/convert.go#NullString)

> [!question] `dbretry.Attempts` is documented as three because a third abort in a row is "a lock-order bug, and it is returned". Whether any caller should treat a third abort differently is not stated. (src: backend/internal/database/dbretry/dbretry.go#Attempts)
