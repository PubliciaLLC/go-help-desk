---
title: Upgrade and rollback
type: note
area: operations
owner_area: ops
status: draft
verified_at: 8d561888dc32bf10a1a280f5a60c26cc151889e2
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/secrets.go
  - backend/cmd/server/secrets_key_test.go
  - backend/internal/atrest/atrest.go
  - backend/internal/config/config.go
  - backend/internal/database/migrate.go
  - backend/internal/database/migrations/**
  - backend/internal/database/migrate_report_test.go
  - backend/internal/database/migrate_older_source_test.go
  - backend/internal/database/service_account_migration_down_test.go
  - backend/internal/database/atreststore/ops.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/atreststore/unseal.go
  - backend/internal/database/atreststore/unseal_test.go
  - backend/internal/testutil/dbenv/dbenv.go
  - docker/docker-compose.yml
  - docs/upgrade-notes-1.3.0.md
design_sections:
  - What an existing install or script sees
  - Secrets at rest (1.3.0)
migrations: ["000028", "000036", "000039", "000052", "000053", "000072", "000073", "000075", "000076", "000077", "000078", "000079", "000080", "000081", "000082", "000083", "000084", "000085", "000087", "000088", "000089", "000090"]
openapi_tags: []
aliases: [upgrade, rollback, upgrading, rolling back]
---
# Upgrade and rollback

How an existing install moves from one version to the next and, if it must, back again. The server
does the forward work itself: it applies every pending migration at start and says what it did. A
rollback is manual, is done with the `down` files of the newer release, and discards the data that
only the newer release has. The step-by-step text for the 1.2 to 1.3 move is in
`docs/upgrade-notes-1.3.0.md`, which is the authority for that release. This note states the general
procedure and what the code does, so that a team can rebuild both the start behaviour and the
rollback; it does not repeat the notes' release text.

**Spec:** `DESIGN.md` has no section on the upgrade or the rollback procedure. Its section "What an
existing install or script sees" lists what the API hardening changes for an existing install, and its
section "Secrets at rest (1.3.0)" describes the three secrets commands, `server unseal-secrets` among
them as "the rollback path". The procedure is in `docs/upgrade-notes-1.3.0.md`. DESIGN.md wins on
conflict.

## Scope

In: what the server does at start for an existing database; the migration log line; the order of the
steps an operator follows; the manual rollback, what each newest `down` file does, and what the
rollback discards.

Out: the content of each release's changes (the upgrade notes themselves); the migrations' SQL and
the tables they make ([[migration-history]], [[erd-overview]]); the procedure for adding a migration,
and the mechanics of how golang-migrate runs a file ([[schema-changes]]); the Compose file
([[docker-and-compose]]); the command line of the secrets commands ([[cli-subcommands]]); what the
sealing does to each secret ([[secrets-and-crypto]], [[pkg-atrest]]); the copy recipient feature whose
tables migration 000079 makes ([[copy-recipients]]); the screen an upgraded administrator meets first
([[post-upgrade-wizard]]); the steps that cut a release ([[release-process]]).

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[email-case]] for how email addresses are stored and compared ignoring case.

## Concepts

- **Upgrade**: start a newer image against an existing database. The server migrates on start.
- **Rollback**: run the `down` files of the newer release, newest first, and start an older release. The server never does this itself.
- **Schema version**: the number in `schema_migrations`. A 1.2.x database is at 21 (the upgrade notes say 1.2.x ends at migration 000021). The newest migration of 1.3.0 is 000095.
- **Breaking change**: a change to the API or to what a script sees, listed in the upgrade notes before the procedure. The notes say to check scripts against them before the upgrade.
- **Sealed secret**: a stored secret in the form `enc:v1:<key id>:<ciphertext>`, made under a key derived from `SESSION_SECRET`. Migration 000078 added the check table; the first start seals the values already stored. A rollback past 000078 needs them back in plaintext.
- **Fence**: the check that the three secrets commands make before they change anything. They refuse while another connection named `go-help-desk` is open to the database. The server names its connections that, and the commands name theirs `go-help-desk-cli`. (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/ops.go#serverAppName) (src: backend/cmd/server/secrets.go#secretsCommand)

## Data

| Table | Role here | Data note |
|---|---|---|
| `schema_migrations` | version and dirty flag, read by the runner and by the rollback steps | [[migration-history]] |
| `secret_key_check` | single row, made by 000078; its presence and key id decide whether a start may carry on; `unseal-secrets` deletes the row and the 000078 down drops the table | [[data-instance-and-misc]] |
| every table | changed by the migrations between the two versions | [[erd-overview]] |

## Rules

### What the server does at start

1. The start order that matters to an upgrade is: load the configuration, install the logger, derive the at-rest key from `SESSION_SECRET`, apply the pending migrations, open the database pool, then run the secrets check (`atreststore.Open`). The key is derived first because it touches no database. A `SESSION_SECRET` shorter than 32 stops the start with the schema as it was, and the error reads `deriving secrets key: SESSION_SECRET must be at least 32 characters`. The length is measured with Go `len`, which counts bytes. The configuration loader requires only that the variable be set. (src: backend/internal/config/config.go#Config.SessionSecret) (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/atrest/atrest.go#DeriveKey) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
2. The server applies every pending up migration before it opens the database pool and before it listens. A failure stops the start with `running migrations:` followed by the error. (src: backend/cmd/server/main.go#run)
3. After a successful run the server logs one line through `Migration.String`, with `from` and `to` attributes. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#Migration.String)
4. The log line reads `database migrated from F to T` when the call applied migrations, and `database schema at V, no migrations needed` when it did not. (src: backend/internal/database/migrate.go#Migration.String) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
5. When six replicas start at once on a database at version 21, exactly one reports `from` 21, and the others report `from` equal to `to`. (src: backend/internal/database/migrate.go#migrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo)
6. A database that was never migrated reports `from 0` and the newest version as `to`. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero)
7. A dirty database is refused with `database is dirty at schema N: migration <file> was interrupted or failed`, which points to "If an upgrade was interrupted" in the upgrade notes, and `run` puts `running migrations:` in front. The test requires the word `dirty`, the file name and that pointer, and no `running migrations` in the report's own text. A stop signal during an upgrade lets the running file finish, starts no other and leaves the database clean; the error is `stopped at schema N; start the server again to continue`. (src: backend/internal/database/migrate.go#migrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
8. The server runs only the up direction. Migrations are forward-only as far as the server is concerned, and no command runs a down file. (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/cmd/server/main.go#main)
9. A build refuses a database whose recorded version is above the newest up file it embeds. The check runs before any migration is applied, and the start stops with the error `database is at schema N, newer than the M this build knows: refusing to start on a schema from a newer release`. So an older image cannot start on a schema it does not know. The test builds the older source from every embedded file but the newest version's, against a database at the newest version, and requires both numbers in the error. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#latestVersion) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
10. The first 1.3.0 start, after the migrations and with the pool open, runs `atreststore.Open` in one transaction under an advisory lock. With no `secret_key_check` row it writes the row (the canary) and seals every secret still stored in plaintext: the five write-only settings (`saml_key_pem`, `oidc_client_secret` and the three reputation keys), each webhook's signing secret, and each account's TOTP secret. It logs `secrets at rest: key check written` with `key_id`, and `secrets at rest: stored secrets sealed` with `count` when it sealed anything, and writes a `secrets_sealed` audit entry through the system door. When the check row names another key and no stored value is sealed under it, the start re-keys the row and logs the warning `stored secrets key changed; no stored secrets were affected`. When a value is sealed under another key, or the canary does not open, the start stops and writes nothing. A start that finds sealed values it cannot read logs the warning `secrets at rest: stored secrets cannot be read and read as unset`. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#allLocations) (src: backend/internal/domain/admin/settings.go#SecretKeys) (test: backend/internal/database/atreststore/open_test.go#TestOpen_FirstStartWritesCanaryAndSealsEveryLocation) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_SealingWritesAnAuditEntry) (method: `grep -n "secret(" backend/internal/domain/admin/settings.go` finds five write-only settings: `saml_key_pem`, `oidc_client_secret` and three reputation keys.)

### The numbers at `verified_at`

11. The migrations directory holds 96 up files and 96 down files, with the same 96 numbers, from 000001 to 000098 and with no file numbered 000048 or 000086. A 1.2.x database at 21 therefore has 75 up files to apply, the numbers 000022 to 000098 without 000048 and 000086, and a rollback has 74 down files to run. The log line for that upgrade reads `database migrated from 21 to 98`. (src: backend/internal/database/migrate.go#MigrationFiles) (method: `ls backend/internal/database/migrations/*.up.sql | wc -l` gives 96, the same for `*.down.sql`; the number prefixes above 21 counted by a script give 75; `ls | grep -c 000048` and `ls | grep -c 000086` give 0.)
12. Seven down files do nothing to the schema: 000039, 000052, 000053, 000072, 000080 and 000082 each run `SELECT 1;`, and 000028 holds only a comment. So a rollback does not restore what those seven up files changed or deleted. (src: backend/internal/database/migrations/000039_drop_orphaned_field_assignments.down.sql:2) (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.down.sql:7) (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.down.sql:6) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.down.sql:5) (src: backend/internal/database/migrations/000080_retired_beta_keys.down.sql:5) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.down.sql:5) (method: for each `*.down.sql`, strip `--` comment lines and blanks; seven files leave nothing or `SELECT 1;`: 000028, 000039, 000052, 000053, 000072, 000080, 000082.)

## Edge cases

1. A database at version 21 with no 1.3.0 activity, started on 1.3.0: applies the 75 up files and logs `from 21 to 98`. The test checks the newest embedded version, not the number 90. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
2. A restart on a current database: logs `no migrations needed`. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
3. A failed migration: `run` returns `running migrations:` and the server does not start. The upgrade notes say a failed migration can leave the database marked dirty, and tell the operator to restore the backup rather than continue. (src: backend/cmd/server/main.go#run) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
4. A 1.3.0 beta database that saw different numbers for the same features: the runner reads only the files above the recorded version (the source's `Next` of that version, in golang-migrate v4.19.1, which was read for this note), so a file with a lower number than the recorded version is never applied and the database is not told. The upgrade notes say such a database must be rebuilt or restored. No test starts the runner on a database recorded above a file that was never applied. (src: backend/internal/database/migrate.go#migrateReport) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")

> [!question] No test pins this.

5. The beta renumbering of the TOTP step migration is the case in point. The git history of the beta branch shows `000078_totp_last_step` committed on 2026-12-06 (`1ef44a1a`), renumbered to `000077_totp_last_step` the same day (`3547b513`), and `000078_secrets_at_rest` added on 2026-12-07 (`f214aec8`). A beta database that ran the file under 000078 records 78. On it the runner reads from 79 and never applies `000078_secrets_at_rest`, so `secret_key_check` is never made; the secrets check then reads that table, `open` returns the read error as `reading secret key check: ...` (it treats only `sql.ErrNoRows` as an absent row), and the start stops with `checking secrets at rest: ...`. A database that was built from the files as they now stand is not affected. The consequence for a database recorded at 78 under the old file is read from the runner and from `open`; no test builds such a database. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/atreststore/open.go#open) (method: `git log --format='%h %ad %s' --name-status` over `backend/internal/database/migrations/*totp_last_step*` and `000078*` on the beta branch.)

> [!question] No test pins this.

6. A start with a `SESSION_SECRET` that opens none of the stored secrets, after the migrations ran: the server does not exit. It starts in maintenance mode: it answers only the maintenance answer and writes nothing. Its ERROR log line names the two key ids (`stored_key_id`, `key_id`) and the commands `server rotate-secrets --confirm` and `server adopt-secrets-key`. Change it outside working hours and ask people to save their work first, because an open tab shows the maintenance screen at once. The waiting server starts normally, with no restart, once `rotate-secrets` or `adopt-secrets-key` has made the stored secrets open under this value. The migrations are already applied by then, because the check runs after them. (src: backend/internal/database/atreststore/open.go#mismatchError) (test: backend/internal/database/atreststore/open_test.go#TestOpen_RefusalMessageNamesTheCommandsAndNoSecret)
7. An older image started on a newer schema: refused by rule 9, before it changes anything. (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
8. The same older build starts on its own schema, and a second start succeeds. (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema)

## Procedure (from the upgrade notes)

The upgrade notes are the authority for each release's steps. The checker does not read these as citations; each step names its source.

### Upgrade

13. The upgrade notes give the order of an upgrade: check `BASE_URL`, take a backup while keeping `SESSION_SECRET` safe apart from it, check scripts against the breaking changes, set staff email and SLA alerts, restart on the new version (`docker compose up -d` from `docker/`), then follow the after-start steps. (doc: docs/upgrade-notes-1.3.0.md, section "Upgrade steps") (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)")
14. The pre-upgrade steps go beyond `BASE_URL` and the backup. Stop every 1.2 replica before the first 1.3.0 one starts. Administrators who sign in only through single sign-on add an authenticator app or a passkey first. Run the pre-upgrade key query that lists the owners whose API keys migration 000072 deletes. A SAML metadata URL must not redirect to `http`. Run `docker compose run --rm --no-deps app email-twins` with the new image against the current database: the listing writes nothing and exits 1 while two live accounts hold one address in different capitals, which stops the upgrade (migration 000090, rule 42 of [[schema-changes]]; the command is rules 37 to 51 of [[cli-subcommands]]). Under each blocking account it prints the two commands that resolve the pair, `email-twins rename <user-id> <new-address>` and `email-twins retire <user-id>`: each acts on the one account named, is a dry run until `--confirm` is added, refuses any account that is not one of a live pair (also on a database at 000090), and writes audit entries that hold no address or display name (ids, counts and flags; all but the two revocation entries also carry the console's fixed fields, and the revocation entries carry only their count and the fixed reason `deleted`). The migrations that need every old instance stopped first are 000055 and 000056, and 000073 needs the same care. (doc: docs/upgrade-notes-1.3.0.md, section "Before you upgrade (From 1.2 unless marked)") (doc: docs/upgrade-notes-1.3.0.md, section "Migrations") (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/emailtwins_fix.go#emailTwinsCommand) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwins_ResolveBeforeUpgrade) (src: backend/internal/database/migrate.go#refuseLiveEmailTwins)
15. The upgrade notes say 1.2.x ends at migration 000021, that there is no migration 000048, and that 000086 is intentionally unused. (doc: docs/upgrade-notes-1.3.0.md, section "Migrations") (doc: docs/upgrade-notes-1.3.0.md, section "Migrations in this release (000072 to 000090)") The numbering check is in [[schema-changes]].
16. Keep the old replicas stopped during the upgrade: the notes say an old binary that reads a sealed value would use the envelope text as the secret. Replicas that start together write one canary, because the secrets check runs under an advisory lock (rule 10). (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)") (test: backend/internal/database/atreststore/open_test.go#TestOpen_ConcurrentFirstStartsWriteOneCanary)
17. Back up `SESSION_SECRET` apart from the database. A backup holds the sealed secrets as ciphertext, and a restore needs the same value. Changing `SESSION_SECRET` later, once any secret is stored, is a command, `server rotate-secrets --confirm`, and the upgrade notes give the steps. The old value is given at its hidden prompt, from a file (`--previous-secret-file`) or from `SESSION_SECRET_PREVIOUS` set for that one command, never from `.env`; save it from the running process before the change. A replica started with the new value waits in maintenance mode and does not block the command; a replica still running under the old value does, so stop it or restart it with the new value first. The lost-key recovery is `server adopt-secrets-key`. (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)") See [[cli-subcommands]] and [[env-vars]].

### Rollback

18. The rollback is a manual procedure. It needs a checkout of the newer release, because the `down` files live in `backend/internal/database/migrations`, and the upgrade notes say the release is deployed from an image, so a checkout may not exist. The notes tell the operator to `git checkout v1.3.0` first. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
19. The procedure has seven steps, numbered 0 to 6, and the order matters. Step 0 clears **Who sees it** on every staff-only custom field (the 000083 down refuses while one exists; deleting the values alone does not lift it). It comes first because it is done in the running app, and any start of the app after the unseal seals the secrets again (rule 20); it also has to precede the chain, because by the time 000083 refuses, 000085 and 000084 have already been rolled back. Step 1 stops the app and writes a `pg_dump` backup. Step 2 unseals the stored secrets, in a one-off container, with the app still stopped. Step 3 runs the down files newest first, each in its own transaction (`psql --single-transaction`), from the database's version down to 000022, then sets `schema_migrations` to version 21 with `dirty` false. Step 4 checks out `v1.2.0` and edits its Compose file to bind Postgres to `127.0.0.1`. Step 5 starts 1.2.0 with `docker compose up -d --build`. Step 6 checks the result. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
20. Step 2 is `server unseal-secrets --confirm`, run with the 1.3.0 image and the `SESSION_SECRET` in use, as `docker compose run --rm --no-deps app unseal-secrets --confirm` (the image's entrypoint is already the server binary, so `/app/server` is left out) because the app is stopped (a `docker compose exec` needs a running app, which the fence in rule 21 forbids). It is needed only when any secret is sealed. It writes every sealed value back as plaintext in the three places the start seals (the five write-only settings, `webhook_configs.secret`, `users.mfa_secret`), deletes the `secret_key_check` row (so any start of the app after it finds no check row, writes the canary and seals every plaintext secret again, which makes the 000078 down refuse after the chain has already reached 000079), and writes a `secrets_unsealed` audit entry through the command-line door, all in one transaction. It refuses, and changes nothing, when any value does not open under the key, and the error says that each listed value must first be fixed through the admin API (set again, or for a TOTP secret reset that account's factors), then names the locations. Without `--confirm` it only reports `Would unseal <n> stored secrets. Nothing was changed. Run again with --confirm to unseal.` (src: backend/cmd/server/secrets.go#unsealSecrets) (src: backend/internal/database/atreststore/unseal.go#Unseal) (src: backend/internal/database/atreststore/open.go#allLocations) (src: backend/internal/database/atreststore/ops.go#ErrUnreadableSecrets) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_LeavesPlaintextAndNoCanary) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_WithoutConfirmChangesNothing)
21. The unseal is fenced, dry run included. While a running server (a connection named `go-help-desk`) is connected it refuses with `ErrServerConnected` (`a server is connected to this database, and it would write under the old key: stop it, or restart it with the new SESSION_SECRET so it waits in maintenance mode ...; nothing was changed`), and while a waiting server (`go-help-desk-maintenance`) is connected it refuses with `ErrWaitingServerConnected`, with the number of connections. The fence is one query, `fenceSQL`, shared by `begin` and `CheckFence`. The upgrade notes put the stop (step 1) before the unseal (step 2), as the fence needs, and give the command line for running the image while the `app` service is stopped. (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/ops.go#ErrServerConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
22. The 000078 down file refuses to run while any stored secret is sealed. It raises `stored secrets are sealed: run \`server unseal-secrets --confirm\` with this release first` when any `settings.value` (as text), any `webhook_configs.secret` or any `users.mfa_secret` starts with `enc:v1:`. So a rollback past 000078 needs step 2 first. `TestMigration078_DownRefusesWhileSealed` seals one `settings` row only; no test seals a `webhook_configs.secret` or a `users.mfa_secret` value before running the down file. (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:7) (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:10) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownAfterUnsealSucceeds)
23. The down chain runs newest first, so with a database at 98 and a sealed secret still present, every down file from 000098 to 000079 (000086 and 000048 are not files) has already run, each committed in its own transaction, when 000078 refuses. The script writes `schema_migrations` once, at the end, so the table still says 97 while the schema is partly rolled back. The notes' own instruction for a stop is to restore the backup rather than continue. This is why step 2 comes before the chain, and why the script refuses up front (rule 24) while any value is sealed. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
24. The step-3 script has four guards before it runs a file: it refuses when the database version is above the newest `down` file of the checkout (so a checkout of the wrong release stops), when the database is at 78 or above and any stored secret is still sealed (the same three places the 000078 down reads; nothing has been changed yet; step 2), when the database is at 83 or above and any custom field is still staff only (nothing has been changed yet; step 0), and when `schema_migrations.dirty` is not false. There is no 000048 down file, so the loop skips that number. Files above the database's version are skipped, and the loop stops at 21. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
25. The step-4 script checks that the edited Compose file publishes the database on `127.0.0.1` only, and refuses to continue otherwise. It warns not to use a Compose override file for this, because Compose before 2.24.4 ignores the `!override` tag without a warning. 1.3.0's own `docker/docker-compose.yml` publishes `127.0.0.1:5432:5432`; 1.2.0's published `5432:5432` on every interface. (src: docker/docker-compose.yml:22) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure") (doc: docs/upgrade-notes-1.3.0.md, section "Security: what you give up")
26. Version 1.2.0 is started with `docker compose up -d --build`, which builds it from source. It needs a `JWT_SECRET` of at least 32 bytes in `docker/.env`, because the generated JWT key is stored in `instance_secrets` (created by migration 000036), which the rollback drops. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:4) (src: backend/internal/database/migrations/000036_instance_secrets.down.sql:1) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
27. Going forward again after a rollback, the server runs every migration from 22 onwards (75 files), and the log line says `database migrated from 21 to 98`. The `secret_key_check` table is made again by 000078, and the first start seals again. The notes tell the operator to drop the Compose edit with `git checkout -- docker-compose.yml` and then `git checkout v1.3.0`. (doc: docs/upgrade-notes-1.3.0.md, section "Procedure") (doc: docs/upgrade-notes-1.3.0.md, section "The Server Logs Which Migrations Ran (#525)")
28. Rolling back to an older 1.3 build instead of 1.2: that build has no file above its own newest migration, so by rule 9 it refuses a database at a higher version, and the down files of the migrations it lacks must be run first. The notes' example is a build without SLA alerts, which needs the 000067 down file, and they list what happens to the SLA rows already queued. (doc: docs/upgrade-notes-1.3.0.md, section "What you lose") (src: backend/internal/database/migrate.go#migrateReport)
29. The rollback discards data that only 1.3.0 keeps, listed release by release in the upgrade notes. Each item says what is lost and whether re-upgrading restores it. (doc: docs/upgrade-notes-1.3.0.md, section "What you lose") The shell steps (the unseal, the backup, the version update, the loopback edit) are not tested: nothing under `scripts/`, `.github` or the Go sources holds them. The upgrade notes say the procedure was run end to end, which this note did not verify.

> [!question] No test pins this.

### What the newest down files do

30. The newest twenty-six migrations of 1.3.0 are 000072 to 000098 (there is no file numbered 000086). Their down files do this, read from the files. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.down.sql:5)

| Migration | Down file does | Restored by a second up |
|---|---|---|
| 000072 `api_keys_owner_cleanup` | `SELECT 1;` only. The keys the up deleted are not restored: a key is stored only as its hash. The `api_keys_revoked` audit entries stay. | No. Issue new keys. |
| 000073 `pending_registration_token_hash` | deletes every `pending_registrations` row whose `token` is NULL (every signup made since the upgrade), makes `token` NOT NULL with default `gen_random_uuid()` again, drops `pending_registrations_token_hash_idx` and `token_hash`. A row with an old-style `token` stays. | No. Those people sign up again, and links mailed under 1.3.0 stop working. |
| 000074 `oauth_clients_last_used` | drops `oauth_clients.last_used_at` | No. The Last used column starts at Never used. |
| 000075 `audit_provenance` | drops `audit_log_credential_idx`, three constraints and the columns `via`, `credential_kind`, `credential_id` | No. Every entry's door and credential is lost, those written under 1.3.0 included. |
| 000076 `mcp_connections` | when both `sessions.account_epoch` and `users.session_epoch` exist, deletes every session whose `account_epoch` differs from its user's `session_epoch`; then drops the two epoch columns and `oauth_tokens`, `oauth_authorization_requests`, `oauth_grants`, `oauth_public_clients`. The two settings rows stay. | No. Every connection ends and every registered app is forgotten. |
| 000077 `totp_last_step` | drops `users.totp_last_step`. A code accepted just before the rollback can be used once more inside its window. | Starts empty: no code is remembered. |
| 000078 `secrets_at_rest` | refuses while anything is sealed (rule 22); then drops `users.mfa_fp` and `secret_key_check`. | The first start seals again. |
| 000079 `ticket_ccs` | deletes every `guest_access_tokens` row with a `cc_id`, then drops the constraints, indexes and columns it added to `guest_access_tokens`, `ticket_replies`, `attachments` and `password_reset_tokens`, and drops `ticket_cc_optouts` and `ticket_ccs`. Replies and attachments a copy recipient wrote keep their text and lose only the link. | No. Every copy recipient and opt-out is lost, and the up starts with none. |
| 000080 `retired_beta_keys` | `SELECT 1;` only | Nothing to restore: the four settings rows it deleted were retired inside the beta. |
| 000081 `group_archive` | puts `ON DELETE SET NULL` back on `tickets_assignee_group_id_fkey` and drops `groups.active`. Group audit entries stay. | Every group is active again, so every archived group can be routed to. |
| 000082 `cti_levels_on_upgrade` | `SELECT 1;` only. The three `true` values it stored stay in `settings`. | Nothing to restore: a second up stores them again when a person exists, and a value already there is kept. |
| 000083 `custom_field_staff_only` | refuses while any custom field is staff only, naming where to clear it; otherwise drops `custom_field_defs.staff_only`. | Every field starts again as not staff only. |
| 000084 `custom_field_locked` | drops `custom_field_defs.locked_once_resolved`; never refuses. | Every lock is lost; staff may change those values on a resolved ticket again. |
| 000085 `custom_field_required_to_resolve` | drops `custom_field_assignments.required_to_resolve`; never refuses. | Every gate is lost; tickets can be resolved without those fields again. |
| 000087 `idempotency_keys` | drops the table `idempotency_keys`. | No. Every key is forgotten, and a retry of an earlier request makes a second ticket or reply. |
| 000088 `webhook_message_layouts` | drops `webhook_configs.message_layouts`. | No. Every hook sends its default messages again. |
| 000089 `admin_domain_exemption` | drops the CHECK `users_domain_exempt_admin_only` and `users.domain_exempt`. | No. The allowed-domain list applies to every administrator again, and one who signs in only through single sign-on with an address off the list is refused. |
| 000090 `email_lower_case` | drops the CHECK `users_email_lower` and nothing else. | The rule returns, but the original spellings are lost and the deleted twins the up retired stay retired. |
| 000091 `password_reset_epoch` | drops `password_reset_tokens.account_epoch`. | No. A link mailed before a recovery works again for the rest of its 30 minutes. |
| 000092 `ticket_links_target_index` | drops the index `ticket_links_target_idx`. | Yes. Index only; no data is involved. |
| 000093 `saml_subject_unique` | restores the plain index on `users.saml_subject`. | No. A NameID the upgrade cleared stays cleared. |
| 000094 `mfa_lock_count` | drops `users.mfa_lock_count`. | Nothing but the count of locks. |
| 000095 `sso_link_provider` | drops `users.saml_provider` and `users.oidc_provider` and restores the two indexes on the subject alone. | A subject shared by two providers stays with the account changed last; the others lose it. |
| 000096 `smtp_stale_rows` | `SELECT 1;` only | Nothing to restore: the rows it deleted were stale. |
| 000098 `audit_actor_role` | drops the two insert triggers, the four CHECKs, the five stamp columns, the function `audit_role_read` and the table `audit_role_snapshot`; four functions stay. | Yes, in the sense that the role stamps and the snapshot are lost: a later up takes a new snapshot, and an older entry then reads the roles of that later upgrade. |
| 000097 `sso_link_needs_provider` | drops the two CHECKs. | Yes. A link named `unrecorded` keeps the name. |

(src: backend/internal/database/migrations/000073_pending_registration_token_hash.down.sql:4) (src: backend/internal/database/migrations/000074_oauth_clients_last_used.down.sql:2) (src: backend/internal/database/migrations/000075_audit_provenance.down.sql:8) (src: backend/internal/database/migrations/000076_mcp_connections.down.sql:15) (src: backend/internal/database/migrations/000077_totp_last_step.down.sql:4) (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:13) (src: backend/internal/database/migrations/000079_ticket_ccs.down.sql:4) (src: backend/internal/database/migrations/000080_retired_beta_keys.down.sql:5) (src: backend/internal/database/migrations/000081_group_archive.down.sql:4) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.down.sql:5) (src: backend/internal/database/migrations/000083_custom_field_staff_only.down.sql:10) (src: backend/internal/database/migrations/000084_custom_field_locked.down.sql:4) (src: backend/internal/database/migrations/000085_custom_field_required_to_resolve.down.sql:4) (src: backend/internal/database/migrations/000087_idempotency_keys.down.sql:1) (src: backend/internal/database/migrations/000088_webhook_message_layouts.down.sql:1) (src: backend/internal/database/migrations/000089_admin_domain_exemption.down.sql:5) (src: backend/internal/database/migrations/000090_email_lower_case.down.sql:6) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_ShowLevelsOnUpgrade) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DownRefusesWithStaffOnly) (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DownDropsItAndUpRestoresIt) (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DownDropsItAndUpRestoresIt) (test: backend/internal/database/migration_000087_idempotency_keys_test.go#TestMigration087_IdempotencyKeys) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestMigration000089_ExemptsExistingAdministrators) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_DownDropsOnlyTheRule) (test: backend/internal/database/migration_000072_api_keys_owner_cleanup_test.go#TestMigration072_RunnerUpDownUp) (test: backend/internal/database/migration_000073_pending_registration_token_hash_test.go#TestMigration073_TokenHash) (test: backend/internal/database/migration_000074_oauth_clients_last_used_test.go#TestMigration074_OAuthClientsLastUsed) (test: backend/internal/database/migration_000075_audit_provenance_test.go#TestMigration075_AuditProvenance) (test: backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_MCPConnections) (test: backend/internal/database/migration_000077_totp_last_step_test.go#TestMigration077_TOTPLastStep) (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp) (test: backend/internal/database/migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly) (test: backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict)

31. The 000075 down file drops the three provenance columns and discards the audit provenance for good: upgrading again does not bring the values back, because the entries carry nothing to rebuild them from. The 000072 down does not restore the API keys. (src: backend/internal/database/migrations/000075_audit_provenance.down.sql:8) (doc: docs/upgrade-notes-1.3.0.md, section "What you lose")
32. The 000076 down file first deletes every session whose account epoch differs from its account's session epoch, then drops the two epoch columns and the four OAuth tables. The delete runs only when both epoch columns exist, and the check finds the two tables through the whole search path, so a schema named after the role cannot hide them and skip the delete. (src: backend/internal/database/migrations/000076_mcp_connections.down.sql:9) (test: backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_DownFindsSessionsThroughSearchPath)
33. The 000079 down file removes the copy recipients. The upgrade notes' section "Copy Recipients (CC): new in 1.3.0 (#696)" says the copies, their links and their opt-outs are lost and the conversation keeps its text; the section "What you lose" has no entry for 000079. The guest link tokens of copy recipients are deleted rather than kept, because with `cc_id` gone a kept token would be a working guest link to the ticket. See [[copy-recipients]]. (src: backend/internal/database/migrations/000079_ticket_ccs.down.sql:1) (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp) (doc: docs/upgrade-notes-1.3.0.md, section "Copy Recipients (CC): new in 1.3.0 (#696)")
34. The chain of down files is run by one test, from the highest number on disk down to 000022, in one transaction, on a database that holds data only 1.3.0 can create: a ticket an OAuth client filed naming no reporter, so that its service user is the reporter (with and without a guest name), a webhook with a dropped delivery, and a pending registration. It requires that the chain completes (more than 30 files). It does not seal a secret and it makes no copy recipient, so neither the 000078 refusal nor the 000079 token delete runs on data there. (src: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets) (test: backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets)

## Flows

```mermaid
sequenceDiagram
    participant Op as Operator
    participant App as server start (run)
    participant Mig as MigrateReport
    participant DB as Postgres
    Op->>App: docker compose up -d (the 1.3.0 image, tag 1.3.0-beta until GA)
    App->>App: derive at-rest key from SESSION_SECRET
    alt SESSION_SECRET under 32 bytes
        App-->>Op: refuse, database untouched
    end
    App->>Mig: MigrateReport(DATABASE_URL)
    Mig->>DB: read schema_migrations version
    alt recorded version is above the newest embedded up file
        Mig-->>App: refuse, nothing applied
    else below 90 with live address twins
        Mig-->>App: refuse, nothing applied, not dirty
    else
        Mig->>DB: apply each pending up file
    end
    Mig-->>App: From, To
    App->>App: log "database migrated from F to T"
    App->>DB: open pool
    App->>DB: atreststore.Open: check row, seal plaintext
    App->>DB: listen after the stores and services are built
```

A 1.3.0 start against an existing database. The key is derived and the migration runs and is logged before the pool opens, and the secrets check runs after the migration. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/internal/database/migrate.go#refuseLiveEmailTwins)

```mermaid
flowchart TD
    F["step 0: clear Who sees it on staff-only fields (app running)"] --> S["step 1: stop the app, pg_dump backup"]
    S --> U["step 2: server unseal-secrets --confirm (app stopped)"]
    U --> D["step 3: down files newest first, one transaction each"]
    D --> V["set schema_migrations to 21, dirty false"]
    V --> C["step 4: checkout v1.2.0, bind Postgres to 127.0.0.1, check"]
    C --> R["step 5: docker compose up -d --build"]
    R --> K["step 6: sign in, open tickets, check version 21"]
    D -- "a file fails" --> X["restore the backup"]
```

The rollback in the order the code needs: the settings change needs the running app, the unseal needs it stopped (rule 21), and nothing may start it between the unseal and the end of the chain (rule 20). (doc: docs/upgrade-notes-1.3.0.md, section "Procedure") (src: backend/internal/database/atreststore/ops.go#begin)

## Interfaces

### REST

Not applicable: upgrade and rollback are operator actions. The API changes between versions are in the upgrade notes.

### MCP tools

Not applicable.

### UI

The after-upgrade wizard is described in [[post-upgrade-wizard]].

### Command line

The unseal and the two other secrets commands are listed in [[cli-subcommands]]. No command applies or reverts a migration. (src: backend/cmd/server/main.go#main)

## Configuration

- `DATABASE_URL` is the database that is migrated. `SESSION_SECRET` is the key the secrets check and `unseal-secrets` work under, and its length is checked before the migration. `SESSION_SECRET_PREVIOUS` is read only by `rotate-secrets`, never by the server or by `unseal-secrets`. See [[env-vars]].
- `TEST_DATABASE_URL`, `CI` and `TEST_DATABASE_OPTIONAL` decide what the tests in "Tests that pin it" do: a non-empty URL runs them, and with no URL they skip, except that `CI=true` without `TEST_DATABASE_OPTIONAL=1` fails them. (src: backend/internal/testutil/dbenv/dbenv.go#decide) (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide)
- No setting controls the migration.

## Events and audit

The migration log line is written to standard output at INFO. Migrations that write audit entries do so inside their SQL. The upgrade notes list them, for example the API key cleanup in 000072. The secrets check writes `secrets_sealed`, and `unseal-secrets` writes `secrets_unsealed`, each with counts and never a value. (src: backend/internal/database/atreststore/ops.go#recordSealed) (src: backend/internal/database/atreststore/ops.go#record) (test: backend/internal/database/atreststore/open_test.go#TestOpen_SealingWritesAnAuditEntry)

## Security notes

- A rollback reopens the security gaps that 1.3.0 closed. The upgrade notes list them in "Security: what you give up" and tell the operator to put the instance behind network controls until the upgrade is redone.
- The backup taken before a rollback contains the JWT signing key if the server generated it, so it needs the same protection as the live database. The upgrade notes say so in the upgrade steps.
- A backup of a 1.3.0 database holds the sealed secrets as ciphertext. A restore, and the unseal step of a rollback, need the same `SESSION_SECRET` the values were sealed under. (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)") (src: backend/cmd/server/secrets.go#unsealSecrets)
- In the order the notes give, the backup (step 1) comes before the unseal (step 2), so the rollback backup holds the secrets as they were, sealed, and a restore needs the `SESSION_SECRET` in use. After step 2 the live database holds the webhook signing secrets, the SAML key, the OIDC client secret, the reputation keys and the TOTP secrets in plaintext (rule 20) until the rollback ends, and needs the protection of the live database. (src: backend/internal/database/atreststore/unseal.go#unseal) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure")
- The 000077 down file lets a TOTP code accepted just before the rollback be used once more inside its window, because 1.2.0 does not remember used codes. (src: backend/internal/database/migrations/000077_totp_last_step.down.sql:1)

## Tests that pin it

- `backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan`: the 21-to-latest run and the second run's text.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero`: a new database starts at zero.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo`: six concurrent runs, one of which reports the migration.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase`: the dirty refusal.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`: a build without the newest version's files refuses a database at that version.
- `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceAcceptsItsOwnSchema`: the same older build starts on its own schema.
- `backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength` and `#TestRun_ShortSessionSecretRefusesBeforeMigrating`: 31 characters are refused and 32 accepted, and a short secret stops `run` before the migrator creates its table.
- `backend/internal/database/atreststore/unseal_test.go`: `TestUnseal_LeavesPlaintextAndNoCanary`, `TestUnseal_RefusesIfAnythingUnreadable`, `TestUnseal_WithoutConfirmChangesNothing` and `TestUnseal_RefusesWhileAServerIsConnected` (the dry run is fenced too).
- `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed` and `#TestMigration078_DownAfterUnsealSucceeds`: the refusal and the run once nothing is sealed.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_UpDownUp`, `migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly` and `migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict`: the up and the down of each of three of the newer migrations; the tests of 000082 to 000090 are listed in rule 30.

The chain of down files is tested: `backend/internal/database/service_account_migration_down_test.go#TestMigrationDownChain_CompletesWithOAuthCreatedTickets` runs every down file from the newest back to 000022 (rule 34). The shell steps around it (the unseal, the backup, the version update, the loopback edit) are not tested. These tests need a database: they skip without `TEST_DATABASE_URL` and fail under `CI=true` (see Configuration).

## Rebuild checklist

- [x] C1 `schema_migrations` linked to [[migration-history]]; `secret_key_check` to [[data-instance-and-misc]].
- [x] C2 Not applicable: no routes.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 `DATABASE_URL`, `SESSION_SECRET` and `SESSION_SECRET_PREVIOUS` linked to [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Audit entries `secrets_sealed` and `secrets_unsealed` named under Events and audit.
- [x] C7 Not applicable.
- [x] C8 Pinning tests named.
- [x] C9 Related: [[schema-changes]], [[migration-history]], [[cli-subcommands]], [[copy-recipients]], [[docker-and-compose]].
- [x] C10 Open questions listed.
- [x] C11 The start behaviour, the rollback steps and what each newest `down` file does are stated here, with the upgrade notes as the release text.

To rebuild this behaviour a team produces:

1. A start that derives the at-rest key from `SESSION_SECRET` before it touches the database and refuses a secret under 32 bytes (rule 1). Proof: `TestSecretsKey_MinimumLength` and `TestRun_ShortSessionSecretRefusesBeforeMigrating`.
2. A migrator that applies only up files, takes the lock, reports `From` and `To`, refuses a dirty database and a database above its newest file (rules 2 to 9), and refuses an upgrade across 000090 while two live accounts share an address in other capitals. Proof: the six tests of `migrate_report_test.go` and `migrate_older_source_test.go`, and `TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything`.
3. A secrets check after the migration that writes the check row and seals plaintext (rule 10). Proof: the `TestOpen_*` tests.
4. A pair of migrations for every number from 000001 to 000098 except 000048 and 000086, whose down files do what rules 12 and 22 to 34 say. Proof: the migration tests in rule 30 and the down-chain test.
5. An `unseal-secrets` command that is fenced, dry-run by default, all-or-nothing and audited (rules 20 and 21). Proof: the `TestUnseal_*` tests.
6. The rollback procedure of the upgrade notes, in the order the fence needs (rules 18 to 29), kept in the release's upgrade notes. No test proves the shell steps.

## Open questions

- The shell steps of the rollback procedure are not tested, although the chain of down files is (rule 34). No script in the repository holds them.
- The upgrade notes' section "What you lose" has no entry for migration 000079; the loss is described in the notes' copy recipients section instead (rule 33).
- Nothing detects, at start, a beta database that saw other migration numbers (edge cases 4 and 5); the rule is that such a database is rebuilt.
