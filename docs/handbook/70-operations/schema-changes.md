---
title: Schema changes
type: note
area: operations
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/database/migrate.go
  - backend/internal/database/migrations/**
  - backend/internal/testutil/migrationcheck.go
  - backend/internal/testutil/migrationcheck_test.go
  - backend/internal/database/migrate_report_test.go
  - backend/internal/database/migrate_older_source_test.go
  - backend/sqlc.yaml
  - backend/queries/**
  - backend/internal/dbgen/**
design_sections: []
migrations: ["000001", "000078"]
openapi_tags: []
aliases: [migrations, sqlc, schema change, adding a migration]
---
# Schema changes

How a developer changes the database schema: writing a numbered migration pair, regenerating the
typed query layer with sqlc, adding store methods, and the checks that catch a migration applied
from a different file. The data model itself is in [[erd-overview]] and [[migration-history]]; the
upgrade a person runs on a live install is in [[upgrade-and-rollback]].

**Spec:** `DESIGN.md` does not describe the migration process. The process is in `CONTRIBUTING.md`,
section "Schema changes", and is read from there. DESIGN.md wins on conflict where it speaks to a
schema rule.

## Scope

In: the migration file layout and numbering; the sqlc configuration; the embedded migration runner;
the check that a shared test database was migrated by these files.

Out: what each migration does ([[migration-history]] and the `data-*` notes); the store layer that
calls the generated code ([[layering-and-dependencies]]); the upgrade and rollback of a live install
([[upgrade-and-rollback]]).

## Concepts

- **Migration pair**: an `NNNNNN_name.up.sql` file and an `NNNNNN_name.down.sql` file, both with the same number. golang-migrate applies the up file and runs the down file when a rollback is done by hand.
- **Migration number**: a six-digit number. The number is recorded in the `schema_migrations` table. A number is never reused.
- **Dirty**: a `schema_migrations` row marked dirty after a failed migration. The server refuses to start on a dirty database. See [[glossary#Migration]].
- **sqlc**: the tool that turns `backend/queries/*.sql` into typed Go in `backend/internal/dbgen`. The output is generated and never edited by hand.

## Data

Not applicable: this note describes the process. Tables are in [[erd-overview]] and the `data-*` notes.

## Rules

1. Migrations are SQL files in `backend/internal/database/migrations/`, embedded into the binary with `//go:embed`. (src: backend/internal/database/migrate.go#migrationsFS) (src: backend/internal/database/migrate.go#MigrationFiles)
2. A migration is a pair: an up file and a down file with the same six-digit number. Each of the 77 numbers that exists has both files, and the embedded set is read through `MigrationFiles`. (src: backend/internal/database/migrate.go#MigrationFiles) (method: `ls` of the migrations directory, counting `*.up.sql` and `*.down.sql` by number; both lists are the same 77 numbers, from 000001 to 000078 with 000048 absent.)
3. The sqlc configuration reads queries from `backend/queries/`, reads the schema from the migrations directory, and writes Go to `internal/dbgen` in package `dbgen`. (src: backend/sqlc.yaml:4) (src: backend/sqlc.yaml:5) (src: backend/sqlc.yaml:9)
4. sqlc emits an interface, JSON tags, and pointer types for nullable columns, and maps `uuid` to `github.com/google/uuid` `UUID` (and `NullUUID` when nullable), and `text[]` to `[]string`. (src: backend/sqlc.yaml:10) (src: backend/sqlc.yaml:14) (src: backend/sqlc.yaml:25)
5. The server applies every pending up migration at start, before it opens the database pool. A failure stops the start with `running migrations:`. (src: backend/cmd/server/main.go#run)
6. `MigrateReport` runs only the up direction. It never runs a down file. (src: backend/internal/database/migrate.go#MigrateReport)
7. `Migrate` says in its comment that it uses an advisory lock, so replicas that start together migrate once. The lock itself is taken inside golang-migrate, which this note did not read. (src: backend/internal/database/migrate.go#Migrate)
8. A migration that was recorded and later edited, or a different migration under the same number, is caught in tests by a checksum table in the test database. A test database that another tree migrated is refused, and the error names the version and the file. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
9. The test helper runs the migrations under the advisory lock, so two test packages never migrate one database at the same time. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify)
10. A migration whose SQL is needed before the server runs can be applied by hand. `ReplySearchSchemaSQL` reads migration 000062 from the embedded files for `prepare-reply-search`, which applies it without recording it. (src: backend/internal/database/migrate.go#ReplySearchSchemaSQL)
11. A new migration takes a number above every number already on the target branch. The runner applies only versions above the one a database records, so a migration numbered lower than one a database has already applied is never applied to that database. (src: backend/internal/database/migrate.go#MigrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")
12. `MigrateReport` refuses a database whose recorded version is above the newest up file the build embeds. It refuses before it applies anything, and the error names both versions: `database is at schema N, newer than the M this build knows: refusing to start on a schema from a newer release`. The newest version is the highest `*.up.sql` number in `MigrationFiles`. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#latestVersion) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
13. A down file can refuse to run. The 000078 down file raises an exception while any `settings`, `webhook_configs` or `users.mfa_secret` value starts with `enc:v1:`, the sealed form. Otherwise it drops `users.mfa_fp` and the `secret_key_check` table. (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:10) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownAfterUnsealSucceeds)
14. Migration 000077 adds `users.totp_last_step` as a nullable `BIGINT` with no default, so no row is rewritten. Migration 000078 creates `secret_key_check`, adds `users.mfa_fp`, backfills it over the plaintext TOTP secrets with a SHA-256 expression, and adds the check `users_mfa_fp_matches_secret`, which requires `mfa_fp` to be empty exactly when `mfa_secret` is empty. The up file seals nothing: the first start does that. (src: backend/internal/database/migrations/000077_totp_last_step.up.sql:7) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:6) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:18) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:19) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:23) (test: backend/internal/database/migration_000077_totp_last_step_test.go#TestMigration077_TOTPLastStep) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_BackfillsFingerprintOverPlaintext)

## Edge cases

1. A database that has a recorded version this tree does not have a file for: the checksum helper does not call it a mismatch, and a second run with the tree's own files passes. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
2. Two branches that both add migration 29: the second tree's tests fail with the number and the file name. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
3. A migration file edited after it was applied: the test helper names it. (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify)
4. A dirty database: `MigrateReport` refuses it, and the error text contains `dirty`. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
5. Migration number 000048 does not exist. No file has that number, and the embedded set has no such file. (src: backend/internal/database/migrate.go#MigrationFiles) The upgrade notes explain why. (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")

> [!question] No test pins edge case 5 directly. The gap is visible only in the file list.

6. A new migration added with a number lower than one already applied on a database: `MigrateReport` calls golang-migrate's `Up`, which applies only versions above the one the database records. The new file is skipped on that database, with no error. The upgrade notes say so, and say a beta database that saw other numbers must be rebuilt. (src: backend/internal/database/migrate.go#MigrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")

> [!question] No test pins edge case 6. The behaviour comes from golang-migrate, whose version was not read for this note.

7. A database at version 78 started by a build whose newest embedded up file is 77: `MigrateReport` refuses it before it applies anything, and the error names 78 and 77. golang-migrate would refuse too, because it has no file for the recorded version. (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)

## Procedure (from CONTRIBUTING.md)

The steps a contributor follows, in order. The checker does not read these as citations; the source of each step is named.

1. Add a numbered migration pair to `backend/internal/database/migrations/`, and always write both directions. (doc: CONTRIBUTING.md, section "Schema changes")
2. Add queries to `backend/queries/`. (doc: CONTRIBUTING.md, section "Schema changes")
3. Run `sqlc generate` from `backend/`, review the diff in `backend/internal/dbgen/`, and never hand-edit that directory. (doc: CONTRIBUTING.md, section "Schema changes")
4. Add store methods in `backend/internal/database/<feature>store/` that call the generated functions. (doc: CONTRIBUTING.md, section "Schema changes")
5. Add integration tests before using the new code in domain services or HTTP handlers. (doc: CONTRIBUTING.md, section "Schema changes")

## Flows

```mermaid
flowchart LR
    M["write NNNNNN up and down SQL"] --> Q["write queries in backend/queries"]
    Q --> G["sqlc generate in backend/"]
    G --> D["review diff in backend/internal/dbgen"]
    D --> S["store method in internal/database/<feature>store"]
    S --> T["integration test before domain or handler use"]
    T --> RUN["server start: MigrateReport applies up files"]
```

The order a contributor follows, from CONTRIBUTING.md, and the point at which the server applies the file at start. (doc: CONTRIBUTING.md, section "Schema changes") (src: backend/cmd/server/main.go#run)

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

- `DATABASE_URL` is the database the server migrates at start. See [[env-vars]].
- The sqlc configuration is in `backend/sqlc.yaml`. There is no environment variable.

## Events and audit

Not applicable: a migration writes no audit entry by itself. A migration may write audit entries as part of its SQL; the upgrade notes list which ones.

## Security notes

- A migration runs with the role named in `DATABASE_URL`, and is applied before the server opens its pool. (src: backend/cmd/server/main.go#run)
- The embedded migrations are compiled into the binary, so the file that runs is the file in the image. (src: backend/internal/database/migrate.go#migrationsFS)

## Tests that pin it

- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify`: the four cases of the checksum helper.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan`: a database at version 21 is migrated to the newest version, and the text is `database migrated from 21 to N`; a second run says `no migrations needed`.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses`: a file added after recording is accepted.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase`: a dirty version is refused, and the error contains `dirty`.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`: an older source refuses a database at a newer version, and the build's own check names both versions.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema`: the same older build starts on its own schema.
- `backend/internal/database/migration_000077_totp_last_step_test.go#TestMigration077_TOTPLastStep`: the 000077 column.
- `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed`: the 000078 down refuses while a value is sealed. `#TestMigration078_DownAfterUnsealSucceeds` runs it after an unseal.

No test checks that every number has both an up and a down file. The pairing was checked by the listing in Rules rule 2.

## Rebuild checklist

- [x] C1 Not applicable: no tables here.
- [x] C2 Not applicable: no routes.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 `DATABASE_URL` linked to [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable: no events.
- [x] C7 Not applicable: no UI.
- [x] C8 Pinning tests named.
- [x] C9 Related: [[migration-history]], [[schema-conventions]].
- [x] C10 Open questions flagged.
- [x] C11 The steps and the runner's behaviour are stated here.

## Open questions

> [!question] No test checks that every migration number has an up and a down file, or that the numbers have no unexplained gap. Should one exist?

> [!question] The `CONTRIBUTING.md` steps do not say the migration must be added to the test helper's checksum table. The helper computes its own checksums, so no step is needed. Is that the intent?
