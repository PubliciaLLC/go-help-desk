---
title: Upgrade and rollback
type: note
area: operations
owner_area: ops
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/internal/database/migrate.go
  - backend/internal/database/migrations/**
  - backend/internal/database/migrate_older_source_test.go
  - backend/cmd/server/secrets.go
  - docs/upgrade-notes-1.3.0.md
design_sections:
  - What an existing install or script sees
migrations: ["000072", "000075", "000076", "000077", "000078"]
openapi_tags: []
aliases: [upgrade, rollback, upgrading, rolling back]
---
# Upgrade and rollback

How an existing install moves from one version to the next and, if it must, back again. The server
does the forward work itself: it applies every pending migration at start and says what it did. A
rollback is manual, is done with the `down` files of the newer release, and discards the data that
only the newer release has. The step-by-step text for the 1.2 to 1.3 move is in
`docs/upgrade-notes-1.3.0.md`, which is the authority for that release. This note states the general
procedure and what the code does; it does not repeat the notes.

**Spec:** `DESIGN.md` has no section on the upgrade or the rollback procedure. Its section "What an
existing install or script sees" lists what the API hardening changes for an existing install. The
procedure is in `docs/upgrade-notes-1.3.0.md`. DESIGN.md wins on conflict.

## Scope

In: what the server does at start for an existing database; the migration log line; the order of
the steps an operator follows; the manual rollback and what it discards.

Out: the content of each release's changes ([[upgrade-and-rollback]] points to the upgrade notes; the
changes are in the notes themselves); the migrations' SQL ([[migration-history]]); the procedure for
adding a migration ([[schema-changes]]); the Compose file ([[docker-and-compose]]).

## Concepts

- **Upgrade**: start a newer image against an existing database. The server migrates on start.
- **Rollback**: run the `down` files of the newer release, newest first, and start an older image. The server never does this itself.
- **Schema version**: the number in `schema_migrations`. A 1.2.x database is at 21 (the upgrade notes say 1.2.x ends at migration 000021).
- **Breaking change**: a change to the API or to what a script sees, listed in the upgrade notes before the procedure. The notes say to check scripts against them before the upgrade.

## Data

| Table | Role here | Data note |
|---|---|---|
| `schema_migrations` | version and dirty flag, read by the runner and by the rollback steps | [[migration-history]] |
| every table | changed by the migrations between the two versions | [[erd-overview]] |

## Rules

1. The server applies every pending up migration before it opens the database pool and before it listens. A failure stops the start with `running migrations:` followed by the error. (src: backend/cmd/server/main.go#run)
2. After a successful run the server logs one line through `Migration.String`, with `from` and `to` fields. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#Migration.String)
3. The log line reads `database migrated from F to T` when the call applied migrations, and `database schema at V, no migrations needed` when it did not. (src: backend/internal/database/migrate.go#Migration.String) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
4. When six replicas start at once on a database at version 21, exactly one reports `from` 21, and the others report `from` equal to `to`. (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo)
5. A database that was never migrated reports `from 0` and the newest version as `to`. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero)
6. A dirty database is refused. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
7. The server runs only the up direction. Migrations are forward-only as far as the server is concerned, and no command runs a down file. (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/cmd/server/main.go#main)
8. A build refuses a database whose recorded version is above the newest up file it embeds. The check runs before any migration is applied, and the start stops with the error `database is at schema N, newer than the M this build knows: refusing to start on a schema from a newer release`. So an older image cannot start on a schema it does not know. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#latestVersion) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
9. The 000078 down file refuses to run while any stored secret is sealed, so a rollback past 000078 must first run `unseal-secrets --confirm` with the 1.3.0 image and the `SESSION_SECRET` in use. The upgrade notes give this as step 0 of the rollback procedure. (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:10) (src: backend/cmd/server/secrets.go#unsealSecrets) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")

## Edge cases

1. A database at version 21 with no 1.3.0 activity, started on 1.3.0: applies migrations 22 to 81 and logs `from 21 to 81`. The test checks the newest embedded version, not the number 81. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
2. A restart on a current database: logs `no migrations needed`. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
3. A failed migration: `run` returns `running migrations:` and the server does not start. The upgrade notes say a failed migration can leave the database marked dirty, and tell the operator to restore the backup rather than continue. (src: backend/cmd/server/main.go#run) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
4. A 1.3.0 beta database that saw different numbers for the same features: the runner does not reapply lower numbers, and the upgrade notes say such a database must be rebuilt. (src: backend/internal/database/migrate.go#MigrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")

> [!question] No test pins edge case 4. It depends on golang-migrate's rule for versions below the recorded one, which this note did not read.

## Procedure (from the upgrade notes)

The upgrade notes are the authority for each release's steps. The checker does not read these as citations; each step names its source.

10. The upgrade notes give the order of an upgrade: check `BASE_URL`, take a backup while keeping `SESSION_SECRET` safe apart from it, check scripts against the breaking changes, set staff email and SLA alerts, start the new version, then follow the after-start steps. (doc: docs/upgrade-notes-1.3.0.md, section "Upgrade steps") (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)")
11. The upgrade notes say 1.2.x ends at migration 000021, and that there is no migration 000048. (doc: docs/upgrade-notes-1.3.0.md, section "Migrations") The numbering check is in [[schema-changes]].
12. The rollback is a manual procedure. It needs a checkout of the newer release, because the `down` files live in `backend/internal/database/migrations`, and the upgrade notes say the release is deployed from an image, so a checkout may not exist. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
13. The rollback procedure stops the app, writes a `pg_dump` backup, runs the down files newest first in one transaction each, sets `schema_migrations` to version 21 with `dirty` false, and then checks out 1.2.0 with Postgres bound to loopback. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure") The down files run from the newest down to 000022; files numbered 21 or lower are not run. The procedure has two guards: it refuses when the database version is above the checkout's newest file, and when `schema_migrations.dirty` is true. Its step 3 checks that Postgres is bound to `127.0.0.1` only, and warns not to use a Compose override file for it. Five migrations have a down file that does nothing: 000039, 000052, 000053 and 000072 run `SELECT 1;`, and 000028 has no statement at all. (src: backend/internal/database/migrations/000039_drop_orphaned_field_assignments.down.sql:2) (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.down.sql:7) (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.down.sql:6) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.down.sql:5) (test: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets)
14. Version 1.2.0 is started with `docker compose up -d --build`, which builds it from source. It needs a `JWT_SECRET` of at least 32 bytes in `docker/.env`, because the generated JWT key is stored in `instance_secrets` (created by migration 000036), which the rollback drops. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:4) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
15. The pre-upgrade steps of the upgrade notes go beyond `BASE_URL` and the backup: stop every 1.2 replica before the first 1.3.0 one starts, administrators who sign in only through single sign-on add a factor first, and the pre-upgrade key query is run. The two migrations that need every old instance stopped first are 000055 and 000056, and 000073 needs the same care (stop every 1.2 replica before migrating). (doc: docs/upgrade-notes-1.3.0.md, section "Upgrade steps") (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")
16. The rollback discards data that only 1.3.0 keeps, listed release by release in the upgrade notes. Each item says what is lost and whether re-upgrading restores it. (doc: docs/upgrade-notes-1.3.0.md, section "What you lose")
17. The rollback does not restore the API keys that migration 000072 deleted, and it discards the audit provenance: the 000075 down file drops the three provenance columns (`via`, `credential_kind`, `credential_id`), and upgrading again does not bring the values back. (src: backend/internal/database/migrations/000075_audit_provenance.down.sql:8) (doc: docs/upgrade-notes-1.3.0.md, section "What you lose")
18. Going forward again after a rollback, the server runs every migration from 22 onwards. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
19. The 000076 down file first deletes every session whose account epoch differs from its account's session epoch, then drops the two epoch columns and the four OAuth tables. The delete runs only when both epoch columns exist, and the check finds the two tables through the whole search path, so a schema named after the role cannot hide them and skip the delete. (src: backend/internal/database/migrations/000076_mcp_connections.down.sql:9) (test: backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_DownFindsSessionsThroughSearchPath)

## Flows

```mermaid
sequenceDiagram
    participant Op as Operator
    participant App as server start (run)
    participant Mig as MigrateReport
    participant DB as Postgres
    Op->>App: docker compose up -d (1.3.0 image)
    App->>Mig: MigrateReport(DATABASE_URL)
    Mig->>DB: read schema_migrations version
    alt recorded version is above the newest embedded up file
        Mig-->>App: refuse, nothing applied
    else
        Mig->>DB: apply each pending up file
    end
    Mig-->>App: From, To
    App->>App: log "database migrated from F to T"
    App->>DB: open pool, then listen
```

A 1.3.0 start against an existing database. The migration runs and is logged before the pool opens. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#MigrateReport)

## Interfaces

### REST

Not applicable: upgrade and rollback are operator actions. The API changes between versions are in the upgrade notes.

### MCP tools

Not applicable.

### UI

The after-upgrade wizard is described in [[post-upgrade-wizard]].

## Configuration

- `DATABASE_URL` is the database that is migrated. See [[env-vars]].
- No setting controls the migration.

## Events and audit

The migration log line is written to standard output at INFO. Migrations that write audit entries do so inside their SQL. The upgrade notes list them, for example the API key cleanup in 000072.

## Security notes

- A rollback reopens the security gaps that 1.3.0 closed. The upgrade notes list them in "Security: what you give up" and tell the operator to put the instance behind network controls until the upgrade is redone.
- The backup taken before a rollback contains the JWT signing key if the server generated it, so it needs the same protection as the live database. The upgrade notes say so in the upgrade steps.
- A backup holds the sealed secrets as ciphertext. A restore, and the unseal step of a rollback, need the same `SESSION_SECRET` the values were sealed under. (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)") (src: backend/cmd/server/secrets.go#unsealSecrets)

## Tests that pin it

- `backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan`: the 21-to-latest run and the second run's text.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero`: a new database starts at zero.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo`: six concurrent runs, one of which reports the migration.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase`: the dirty refusal.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`: an older build refuses a database at a newer schema.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema`: the same older build starts on its own schema.

The chain of down files is tested: `backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets` runs every down file from the newest back to 000022 on a database with 1.3.0-only data. The shell steps around it (the backup, the version update, the loopback edit) are not tested. The upgrade notes say the rollback was run end to end, which this note did not verify.

## Rebuild checklist

- [x] C1 `schema_migrations` linked to [[migration-history]].
- [x] C2 Not applicable: no routes.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 `DATABASE_URL` linked to [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Not applicable: no events of its own.
- [x] C7 Not applicable.
- [x] C8 Pinning tests named.
- [x] C9 Related: [[schema-changes]], [[migration-history]].
- [x] C10 Open questions flagged.
- [x] C11 The start behaviour and the rollback steps are stated here, with the upgrade notes as the release text.

## Open questions

> [!question] The shell steps of the rollback procedure are not tested, although the chain of down files is. Should a script hold them?


> [!question] The upgrade notes say a beta database that saw other migration numbers must be rebuilt. Is there a check that detects such a database?
