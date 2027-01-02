---
title: Migration history
type: note
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/**
  - backend/internal/database/migrate.go
  - backend/cmd/server/emailtwins.go
  - backend/internal/testutil/migrationcheck.go
  - backend/internal/database/replyindex/replyindex.go
design_sections: []
migrations: ["000001", "000021", "000022", "000028", "000039", "000041", "000043", "000050", "000052", "000053", "000062", "000065", "000072", "000073", "000076", "000077", "000078", "000079", "000080", "000081", "000082", "000083", "000084", "000085", "000087", "000088", "000089", "000090", "000091", "000093", "000094", "000095", "000096", "000097"]
openapi_tags: []
aliases: [migrations, schema history]
---
# Migration history

Every schema migration from `000001` to `000097` (95 files; `000048` and `000086` do not exist), in the order the server applies them, with
what each one does, whether it can be undone, and how the runner and the test guard treat
the files. Read this before adding a migration or before upgrading or rolling back a
database. The final schema these migrations produce is described table by table in the
`data-*` notes listed in [[moc-data-model]].

**Spec:** DESIGN.md has no migration chapter. The operator-facing story for 1.3.0 is in
`docs/upgrade-notes-1.3.0.md`, sections "Migrations" and "Rolling Back to 1.2.0". This note
states what a rebuilder needs from both and from the SQL itself.

## Scope

In: the migration files, their order and numbering, their effect, their `down` files, the
runner (golang-migrate) and the test-suite checksum guard.
Out: the column-level schema of each table (the `data-*` notes), how to write a new migration
step by step ([[schema-changes]]), the upgrade procedure ([[upgrade-and-rollback]]).

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[email-case]] for how email addresses are stored and compared ignoring case; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- [[glossary#Migration]]: a numbered pair of SQL files, `NNNNNN_name.up.sql` and
  `NNNNNN_name.down.sql`, in `backend/internal/database/migrations/`.
- **Version**: the six-digit number. golang-migrate records only the highest version applied
  (table `schema_migrations`, columns `version` and `dirty`), never a checksum or a list.
- **Data-repair migration**: a migration that changes rows, not schema, to restore an
  invariant the code relies on. Its `down` does nothing.
- **Forward-only**: the server never runs a `down` file. A `down` file exists for the manual
  rollback procedure only.

## Data

Every one of the 50 tables is created by a migration listed below; no migration drops a
table except a `down` file. `schema_migrations` belongs to golang-migrate and
`testutil_migration_checksums` exists only in test databases; neither is part of the 50.

| Table | Role here | Data note |
|---|---|---|
| all 50 | created and altered by these migrations | the group note named in [[moc-data-model]] |

## Rules

1. The server applies every pending `up` migration at start-up, before it serves a request; a failure stops start-up with the error prefixed `running migrations:`. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#MigrateReport)
2. The migration files are embedded in the binary with `//go:embed migrations/*.sql`; the server needs no files on disk. `MigrationFiles` returns them rooted at the `migrations` folder, and the runner reads that root. (src: backend/internal/database/migrate.go#migrationsFS) (src: backend/internal/database/migrate.go#MigrationFiles)
3. The runner is golang-migrate v4 with its `pgx/v5` driver; `MigrateURL` turns a `postgres://` or `postgresql://` URL into the `pgx5://` scheme that driver expects. (src: backend/internal/database/migrate.go#MigrateURL)
4. golang-migrate sends each file as one execution, which Postgres runs as one implicit transaction: a file applies completely or not at all, and `CREATE INDEX CONCURRENTLY` cannot appear in a migration. (test: backend/internal/database/migration_000062_reply_search_test.go#TestMigrate_ConcurrentIndexCannotRunInAMultiStatementFile)
5. golang-migrate takes a Postgres advisory lock while it migrates, so several replicas starting at once apply each migration once; the replica that waited reports "no migrations needed". (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo)
6. A migration that failed or was interrupted leaves `schema_migrations.dirty = true`, and the server then refuses to start until an operator repairs the database. The mark does not say which: the file may have applied completely (see "If an upgrade was interrupted" in the upgrade notes). A stop signal between files leaves no mark: the running file finishes and no other starts. (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
7. The server logs one line saying where the schema started and ended, `database migrated from N to M` or `database schema at N, no migrations needed`. (src: backend/internal/database/migrate.go#Migration.String) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan)
8. The runner never applies a version lower than the one a database is already at; a migration merged later under a lower number than one already applied is skipped for good. (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:4) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")
9. The test suite records a SHA-256 of every `up` file it applies in `testutil_migration_checksums (version BIGINT PRIMARY KEY, file TEXT NOT NULL, sha256 TEXT NOT NULL)` and stops, before migrating, when a recorded version has a different checksum from this tree's file. It also stops (#545) when this tree has a version the table has never seen that sits below the highest recorded version while the database is already at or past it: a tree that lacked that file recorded the higher version, golang-migrate applies only versions above the one a database is at, so the file would be skipped for good. Such a file is refused and not recorded, and a version above the database's schema version still passes. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_MismatchLeavesDatabaseUntouched) (src: backend/internal/testutil/migrationcheck.go#schemaAt) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_AddingAMigrationPasses)
10. The guard holds the advisory lock `hashtext('ghd testutil migrations')` across check, migrate and record, so parallel test packages never verify a half-recorded database. (src: backend/internal/testutil/migrationcheck.go#migrateAndVerify) (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_ConcurrentFirstUse)
11. Migration `000062` is also exposed as SQL (`ReplySearchSchemaSQL`) so the `prepare-reply-search` command can apply it to a 1.2 database ahead of the upgrade; every statement in it is idempotent. (src: backend/internal/database/migrate.go#ReplySearchSchemaSQL) (src: backend/internal/database/migrations/000062_reply_search.up.sql:34)
12. Two reply-search indexes are not created by any migration: the server builds `ticket_replies_created_at_idx` (btree on `created_at DESC`) and `ticket_replies_body_tsv_idx` (GIN on `body_tsv`) with `CREATE INDEX CONCURRENTLY` after it has filled `body_tsv`, under advisory lock `0x47484452504C59`. (src: backend/internal/database/replyindex/replyindex.go#ContentIndex) (src: backend/internal/database/replyindex/replyindex.go#LockKey)
13. A server whose newest migration is older than the database's schema version refuses to start, naming both versions and changing nothing ("refusing to start on a schema from a newer release"). (src: backend/internal/database/migrate.go#migrateReport)
14. Before it runs `Up`, the runner checks an upgrade that crosses `000090` (the database is below 90 and this build has 90): when two live accounts (disabled ones count as live) hold one address in other capitals, it refuses with the migration's message, "Run \"server email-twins\" to list them", and changes nothing. The check runs before golang-migrate marks anything, so the refusal leaves the schema at its version and not dirty; the same test inside `000090` is the belt for a runner that skips it. A database with no `users` table passes. `server email-twins` lists the groups and says what the migration does with each row, writes nothing, and exits 1 while a group has more than one live account. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:29) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_DeletedTwinsDoNotBlock) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_TwinCheckOnlyWhen090IsPending)

## Edge cases

1. A database from 1.2.x stands at version 21 and goes straight from `000047` to `000049`: there is no `000048` file. (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:12) (doc: docs/upgrade-notes-1.3.0.md, section "Migrations")
2. A development database that ran the API-key issuer migration under its first number `000048` already has `api_keys.created_by`; `000050` therefore uses `ADD COLUMN IF NOT EXISTS`. (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:14)
3. An administrator renamed a system status before `000028` ran: the migration aborts with `RAISE EXCEPTION` naming the missing status instead of repairing the wrong rows. (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:86)
4. `000028` runs a second time over its own result: it changes nothing. (test: backend/internal/database/migration_000028_reopened_test.go#TestMigration_028SecondRunChangesNothing)
5. A fresh install migrates with no users: `000052` stores nothing and `000067` stores `sla_alerts_enabled = true`; an upgraded install (any non-service user exists) gets the three staff-email overrides and `staff_email_sla_override` as `"off"` and `sla_alerts_enabled = false`. (test: backend/internal/database/migration_000052_staff_email_off_test.go#TestMigration052_FreshInstallSetsNothing) (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:33)
6. `000072` run up, down and up again deletes nothing the second time and writes no second audit entry. (test: backend/internal/database/migration_000072_api_keys_owner_cleanup_test.go#TestMigration072_RunnerUpDownUp)
7. Rolling back `000076` deletes every session whose `account_epoch` differs from its user's `session_epoch` before dropping the columns, so a session a recovery ended cannot come back. The delete runs only when both columns are found through the whole `search_path` (`to_regclass`), not `current_schema()`, so a role's schema ahead of `public` does not make the rollback skip it. (src: backend/internal/database/migrations/000076_mcp_connections.down.sql:15) (test: backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_DownFindsSessionsThroughSearchPath)
8. Applying `000081` re-creates the `tickets.assignee_group_id` foreign key, which scans `tickets` once under a lock at start-up. Afterwards a group that a ticket holds cannot be deleted (`RESTRICT`). (src: backend/internal/database/migrations/000081_group_archive.up.sql:8) (test: backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict)

## The migrations in order

Columns: the migration, its one-line effect, and its `down` file. "Reverses" means the
`down` file drops what `up` added and loses only that data. Release: 1.0.0 shipped
`000001`-`000010`, 1.1.0 up to `000011`, 1.1.1 up to `000017`, 1.2.0 up to `000021`;
everything from `000022` is 1.3.0 (`git ls-tree` of the release tags).

| # | Effect | Down |
|---|---|---|
| 000001 | Initial schema: `users`, `categories`, `types`, `items`, `groups`, `group_members`, `group_scopes` (+ `group_scopes_unique`), `statuses` (seeds New, In Progress, Pending, Resolved, Closed), sequence `ticket_seq`, `tickets`, `ticket_links`, `ticket_replies` (with an unused `guest_token`), `attachments`, `sla_policies`, `sla_records`, `audit_log`, `plugins`, `webhook_configs`, `api_keys`, `oauth_clients`, `settings` (seeds 7 keys) | Drops all |
| 000002 | Seeds settings `saml_metadata_url`, `saml_cert_pem`, `saml_key_pem` | Deletes the keys |
| 000003 | Seeds `site_name` (`"Go Help Desk"`) and `site_logo_url` | Deletes the keys |
| 000004 | Creates `tags` (soft delete) and `ticket_tags` | Reverses |
| 000005 | `tickets.guest_name`, `guest_phone` | Reverses |
| 000006 | `ticket_replies.notify_customer` | Reverses |
| 000007 | `statuses.active` | Reverses |
| 000008 | Creates `ticket_status_history` | Reverses |
| 000009 | Creates `custom_field_defs`, `custom_field_assignments`, `ticket_custom_field_values` | Reverses |
| 000010 | `users.disabled` | Reverses |
| 000011 | Creates `pending_registrations` | Reverses |
| 000012 | Creates `canned_responses` | Reverses |
| 000013 | `types (category_id, id)` unique key and three composite FKs so a `type_id` always belongs to the row's `category_id` | Reverses |
| 000014 | `tickets.search_vector` (generated) and its GIN index | Reverses |
| 000015 | `users.oidc_subject` | Reverses |
| 000016 | Seeds five `oidc_*` settings | Deletes the keys |
| 000017 | Partial unique index on `users.oidc_subject` | Reverses |
| 000018 | `users.mfa_failed_attempts`, `mfa_locked_until` | Reverses |
| 000019 | `sla_policies.priority` becomes nullable (category-only and catch-all tiers) | Lossy: deletes policies with NULL priority |
| 000020 | Creates `sessions` | Reverses |
| 000021 | `CREATE EXTENSION pg_trgm`; trigram and list indexes on `tickets`, `group_members_user_id_idx`; drops three indexes that duplicated unique constraints | Reverses the indexes; the `pg_trgm` extension stays |
| 000022 | Creates `guest_access_tokens`; drops the never-written `ticket_replies.guest_token` | Reverses (re-adds the column at the end of the table) |
| 000023 | `attachments.detected_mime`, `sha256`, `virus_name`, `content_mismatch` | Reverses |
| 000024 | Creates `attachment_reputation` | Reverses |
| 000025 | `tickets.pending_since`, `sla_paused_seconds`; backfills `pending_since` for tickets now Pending | Reverses |
| 000026 | `webhook_configs.payload_format` | Reverses |
| 000027 | `sla_records.*_elapsed_at_met_seconds`; best-effort backfill | Reverses |
| 000028 | Data repair: status timestamp invariant on `tickets` and SLA facts on `sla_records`; locks `statuses`; aborts on a renamed system status | Empty: no inverse |
| 000029 | Creates `webauthn_credentials` | Reverses |
| 000030 | Three `audit_log` search indexes | Reverses |
| 000031 | Creates `notification_outbox` | Reverses (queued deliveries lost) |
| 000032 | `pending_registrations.password_hash` nullable; clears every stored hash | Lossy: deletes rows with NULL hash |
| 000033 | `pending_registrations.display_name` nullable; clears every name | Lossy: deletes rows with NULL name |
| 000034 | `webhook_configs.last_delivery_*` | Reverses |
| 000035 | Creates `spent_saml_handovers` | Reverses |
| 000036 | Creates `instance_secrets` | Reverses |
| 000037 | Creates `webhook_deliveries` | Reverses |
| 000038 | `webhook_configs.ticket_filter` | Reverses |
| 000039 | Data repair: deletes `custom_field_assignments` whose node no longer exists | `SELECT 1` |
| 000040 | `custom_field_assignments.visible_on_new` default becomes false | Restores default true |
| 000041 | `users.service_account` + CHECK `users_service_account_inert`; `oauth_clients.user_id` (NOT NULL, unique, RESTRICT); inserts one service user per existing client | Lossy: deletes service users and what cascades from them, after clearing their status-history rows and turning the tickets they reported into guest tickets |
| 000042 | `users.email_notify_assigned`, `_activity`, `_group` | Reverses |
| 000043 | `sla_records` gets its own `id` key, `started_at`, `paused_seconds_at_start`, `superseded_at`; one current record per ticket | Lossy: deletes superseded records |
| 000044 | Seeds `password_rehash_started_at` with the migration's own time (UTC) | Deletes the key |
| 000045 | `users.must_change_password` | Reverses |
| 000046 | Creates `ticket_followers` | Reverses |
| 000047 | `tickets.reopen_count`, `last_reopened_at`, `paused_seconds_at_last_reopen` | Reverses |
| 000049 | Creates `password_reset_tokens` | Reverses |
| 000050 | `api_keys.created_by` (FK, SET NULL); `webhook_configs.api_key_id` (deliberately no FK) | Reverses |
| 000051 | `webhook_deliveries` result `dropped` and `drop_reason` | Lossy: `dropped` becomes `other` |
| 000052 | Seeds the three `staff_email_*_override` keys as `"off"` when people exist | `SELECT 1` |
| 000053 | Data repair: unassigns open tickets held by soft-deleted users, one `unassigned` audit entry each | `SELECT 1` |
| 000054 | `attachments.uploaded_by_guest` | Reverses |
| 000055 | `tickets.description_format`, `ticket_replies.body_format`; existing rows `plain`, then the default is dropped | Reverses |
| 000056 | `tickets.source_channel`; existing rows `web`, then the default is dropped | Reverses |
| 000057 | Creates `email_template_overrides` | Reverses |
| 000058 | `email_template_overrides.html` | Reverses |
| 000059 | `custom_field_defs.retired_options` | Reverses |
| 000060 | `tickets_updated_at_idx` and two trigram indexes on guest name and email | Reverses |
| 000061 | `tickets_type_id_idx` | Reverses |
| 000062 | `ticket_replies.body_tsv`, function and trigger `ticket_replies_body_tsv`; no fill, no index (see rule 12) | Reverses, also drops the two server-built indexes |
| 000063 | Creates `rate_limit_counters` | Reverses |
| 000064 | `ticket_links.follow_up`; backfills true for same-requester `parent_child` links | Reverses |
| 000065 | `custom_field_assignments.visible_to_guests`; `idx_cfv_field_def` rebuilt on `left(value, 255)`; `custom_field_defs.max_length` | Lossy: values over 2,600 bytes cut to 650 characters |
| 000066 | Seeds `passkey_required_roles` = `[]` | Deletes the key |
| 000067 | `sla_records.response_at_risk_at`, `resolution_at_risk_at`; `users.email_notify_sla`; seeds `sla_alerts_enabled` and `staff_email_sla_override` | Reverses columns; settings rows stay |
| 000068 | `tickets_done_at_idx` on `COALESCE(resolved_at, closed_at)` | Reverses |
| 000069 | `description` (max 500 characters) on `categories`, `types`, `items` | Reverses |
| 000070 | Creates `site_icon` (one row at most) and `site_icon_files` | Reverses |
| 000071 | `users.theme` | Reverses |
| 000072 | Data repair: deletes API keys of deleted, disabled and requester-role owners, one `api_keys_revoked` audit entry per account | `SELECT 1` |
| 000073 | `pending_registrations.token_hash` (partial unique); `token` loses NOT NULL and its default | Lossy: deletes rows with NULL `token` |
| 000074 | `oauth_clients.last_used_at` | Reverses |
| 000075 | `audit_log.via`, `credential_kind`, `credential_id`, three CHECKs, `audit_log_credential_idx` | Reverses (provenance lost) |
| 000076 | Creates `oauth_public_clients`, `oauth_grants`, `oauth_authorization_requests`, `oauth_tokens`; `users.session_epoch`, `sessions.account_epoch` | Deletes epoch-ended sessions, then reverses |
| 000077 | `users.totp_last_step` (`bigint`, nullable, no default): the time step of the last TOTP code the account accepted; nothing is back-filled | Reverses (the recorded steps are lost) |
| 000078 | Creates `secret_key_check` (one row: `key_id` and `canary`); adds `users.mfa_fp` (the TOTP fingerprint), back-filled over the plaintext TOTP secrets, with CHECK `users_mfa_fp_matches_secret`. Seals nothing: the first start does | Refuses while any stored secret is sealed, then drops `mfa_fp` and `secret_key_check` |
| 000079 | Creates `ticket_ccs` and `ticket_cc_optouts`; adds `cc_id` and `revoked_at` to `guest_access_tokens` (with the composite FK and CHECK `guest_access_tokens_revoked_is_cc`), `cc_id`, `cc_email` and `by_cc` to `ticket_replies`, `cc_id` and `cc_email` to `attachments`, and `sent_to` to `password_reset_tokens`. No data step | Lossy: deletes copy links, then drops the copy tables and columns |
| 000080 | Data repair: deletes the settings rows for `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`, sealed or plaintext | `SELECT 1`: no inverse |
| 000081 | `groups.active` (`boolean`, default `true`); `tickets.assignee_group_id` foreign key changed from `ON DELETE SET NULL` to `ON DELETE RESTRICT` | Puts `SET NULL` back and drops `active`: every archived group is active again |
| 000082 | Data repair: on an upgraded install (a person exists) stores `users_show_items`, `guests_show_types` and `guests_show_items` as on, so requesters and guests keep the levels of the tree that 1.2 served; a fresh install stores nothing | `SELECT 1`: no inverse (the three settings stay) |
| 000083 | `custom_field_defs.staff_only` (`boolean`, NOT NULL, default `false`; #603): a staff-only field and its values are kept from requesters, copies and guests | Refuses (`RAISE EXCEPTION`) while any field is staff only, because the older release would show those values to requesters; otherwise drops the column |
| 000084 | `custom_field_defs.locked_once_resolved` (`boolean`, NOT NULL, default `false`; #603): staff change a value until its ticket is first resolved, administrators only from then on | Drops the column and does not refuse: losing a lock exposes nothing; every field is unlocked again |
| 000085 | `custom_field_assignments.required_to_resolve` (`boolean`, NOT NULL, default `false`; #603): a ticket filed under the place cannot be moved by a person into Resolved or Closed while the field holds no value | Drops the column and does not refuse: losing a gate exposes nothing; every place gates nothing again |
| 000087 | Creates `idempotency_keys` (primary key `(user_id, scope, key)`, `request_hash` of 32 bytes, `ticket_id`, nullable `reply_id`, `created_at`, an index on `created_at` for the sweep); no foreign keys, so a key insert takes no lock on a user row | Drops the table: every key is forgotten |
| 000088 | `webhook_configs.message_layouts` (`jsonb`, NOT NULL, default `'{}'`, CHECK object; #697): each chat hook's per-event message layouts. No data step | Drops the column: every hook sends its default messages |
| 000089 | `users.domain_exempt` (`boolean`, NOT NULL, default `false`) and CHECK `users_domain_exempt_admin_only`; sets it true on every administrator row that exists at upgrade (deleted and disabled ones included), so a single-sign-on-only administrator whose address is off the allowed-domain list is not locked out | Drops the constraint and the column: the choices are lost and the list applies to every administrator again |
| 000090 | Addresses ignore case: stops when two live accounts share an address in other capitals; retires deleted twins (address `deleted-<id>@invalid`, subjects cleared, one `email_released` audit entry each); lower-cases every other address; adds CHECK `users_email_lower` | Drops the CHECK only: addresses stay lower case, retired rows stay retired, and the old spellings return only from a backup |
| 000091 | `password_reset_tokens.account_epoch` (`bigint`, NOT NULL, default 0): the security epoch a reset link was mailed under. Links already mailed are given the account's current epoch | Drops the column: a link mailed before a recovery works again for the rest of its 30 minutes |
| 000092 | `ticket_links_target_idx` on `ticket_links (target_ticket_id)`; no data step | Drops the index |
| 000093 | `users_saml_subject_idx` becomes unique over live accounts. First, among live accounts sharing a NameID, one keeps it (enabled before disabled, then an administrator, then the oldest) and the others are cleared, one `saml_subject_cleared` audit entry each | Restores the plain index; cleared subjects do not come back |
| 000094 | `users.mfa_lock_count` (`int`, NOT NULL, default 0): how many times in a row the second factor has been locked | Drops the column |
| 000095 | `users.saml_provider` and `users.oidc_provider` (`text`, NOT NULL, default empty); existing links get the provider configured then (a SAML one the name of its metadata source); both subject indexes become unique per provider | Drops the columns and restores the indexes on the subject alone; where two rows then share one, the row changed last keeps it |
| 000096 | Data repair: deletes the seven `smtp_*` settings rows 1.2.0 could have stored (#872) | `SELECT 1;` only |
| 000097 | Two CHECKs: a SAML or OIDC subject has a provider. A link found without one is named `unrecorded` | Drops the CHECKs |
| 000099 | `users.first_password_allowed` (`boolean`, NOT NULL, default `false`) and CHECK `users_first_password_allowed_check` (#876). No data step | Drops the CHECK and the column |
| 000100 | Unseal marker (#secrets fence): the two column CHECKs of `secret_key_check` (`secret_key_check_key_id_check`, `secret_key_check_canary_check`) become one row CHECK, `secret_key_check_key_or_unsealed`, that admits a named key or the marker (key id and canary both empty). No data step | Deletes the marker row (`key_id = ''`) and restores the two CHECKs |
| 000101 | Deletes the `sla` rows of `notification_outbox`: the channel is gone, the SLA record being written in the ticket's transaction (#1163). Beta installs only have any | `SELECT 1;` only |
| 000102 | `users.temporary_password_expires_at` (`timestamptz`, NULL) and CHECK `users_temporary_password_check` (#876). No data step | Drops the CHECK and the column |

Sources: each row is the corresponding file in `backend/internal/database/migrations/`; the
`down` column is the `.down.sql` file. (src: backend/internal/database/migrations/000001_init.up.sql:10)

## Destructive and forward-only migrations

These change or delete rows and cannot be undone by their `down` file. Take a backup first.

| Migration | What it destroys or rewrites | Why there is no inverse |
|---|---|---|
| 000022 | Drops `ticket_replies.guest_token` (always NULL in practice) | Nothing to restore |
| 000028 | Rewrites `tickets.resolved_at`/`closed_at` and `sla_records` facts to match each ticket's status | The old values were bugs (`down` is comments only) |
| 000032, 000033 | Sets every `pending_registrations.password_hash` and `display_name` to NULL | Nothing reads them any more |
| 000039 | Deletes orphaned `custom_field_assignments` | They pointed at nothing |
| 000053 | Sets `assignee_user_id = NULL` on open tickets held by soft-deleted users | The audit entry records the old assignee |
| 000072 | Deletes `api_keys` rows of deleted, disabled or `role = 'user'` owners | A key is stored only as its hash |
| 000080 | Deletes the rows of the four retired `attachment_*` settings keys, sealed or plaintext | No inverse: a deleted value is not restored |
| 000090 | Rewrites `users.email` to lower case on every row that held capitals, and gives up the address of each deleted row that shared one (`deleted-<id>@invalid`, subjects cleared) | The original spellings are kept nowhere; the down file drops only the CHECK. Restore the pre-upgrade backup to get them back |
| 000096 | Deletes the `smtp_*` settings rows 1.2.0 could have stored | They were never read, and a stale one would change what is sent |
| 000101 | Deletes the queued `sla` outbox rows (beta installs only) | The channel is gone; nothing would claim them |

`000028` also holds `LOCK TABLE statuses IN SHARE MODE` for its whole transaction, so it
waits for, and then blocks, any concurrent status rename.
(src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:78)
`000055` and `000056` drop a column default after the backfill, so an older server still
running cannot insert tickets or replies once they have run: stop every old instance first.
(src: backend/internal/database/migrations/000056_ticket_source_channel.up.sql:21)

## Numbering gotchas

- **No `000086`.** The webhook message layouts migration (#697) was first written as `000082`, then renumbered `000086`, and renamed to `000088` when the idempotency keys migration took `000087` first, so the order guard would not see a lower number landing after a higher one. The number is left unused, as `000048` is.
- **No `000048`.** It was planned for the API-key issuer change (#450), but `000049` merged
  first; the number was retired so no pre-release database could skip a migration. The
  issuer change landed as `000050`.
- **Renumbered on merge.** Four files were renamed when merged: `000068` (dashboard index,
  written as `000066`), `000070` (site icon, written as `000071`), `000071` (user theme,
  written as `000072`) and `000077` (TOTP last step, first committed as `000078` in `1ef44a1a`
  and renamed to `000077` in `3547b513`; `d3b0b652`, between them on the beta line, also
  carries `000078`). The headers of `000068` and `000071` say so; the headers of `000070` and
  `000077` do not. `000067` (SLA alerts) and `000069` (category, type and item descriptions) were
  written under their final numbers; their headers explain the order (`000067` must land
  between `000066` and `000068`) and the rule (`000069`). A beta database that applied a renamed
  file under its old number is not repaired by the runner, which never applies a version below
  the one a database is at: the upgrade notes say to rebuild or restore that database
  (doc: docs/upgrade-notes-1.3.0.md, section "Migrations"). The rule (CONTRIBUTING, "Schema changes" and the integration-test section): when two open
  branches add the same number, the second one to merge renumbers.
- **A beta database that ran the TOTP file as 78 skips the real `000078` for good.** The runner
  reads version 78 and next applies 79 to 90, so `000078_secrets_at_rest` never runs: no
  `secret_key_check` table, no `users.mfa_fp` column and no `users_mfa_fp_matches_secret`
  check. The code at the frozen commit reads both (`atreststore/open.go`,
  `dbgen/secret_key_check.sql.go`, `dbgen/users.sql.go`). The repair the upgrade notes give is
  to rebuild or restore that database. Applying the `000078_secrets_at_rest` up file by hand in
  one transaction would give the same schema, but no document or test in the repo describes or
  covers that route, so this handbook does not offer it as a repair.
  (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:1)
- **Edited in place.** A migration that has never shipped may be edited; one that has
  shipped must not be. At the pinned commit these up files were edited after first commit:
  `000001` and `000003` (product rename, before 1.0.0), `000024`, `000027`, `000028`,
  `000067`, `000075` and `000076` (all after 1.2.0, before 1.3.0 shipped; `000076` had ten
  commits), and `000068` and `000071`, whose text changed in the commits that renamed them. A database that applied an earlier text keeps it: golang-migrate cannot tell. The
  test guard (rule 9) catches this in test databases only. (`git log` of each file.)
- **Status seed comment is wrong.** `000001` says the seeded status ids are fixed; they are
  random (`gen_random_uuid()`). Code finds system statuses by `name` and `kind`.
  (src: backend/internal/database/migrations/000001_init.up.sql:96)

## Settings rows the migrations seed

`000001`: `saml_enabled` false, `guest_submission_enabled` false, `sla_enabled` false,
`mfa_enabled` false, `mfa_enforced_roles` `[]`, `reopen_window_days` 7,
`reopen_target_status_name` `"New"`. `000002`: three `saml_*` strings `""`. `000003`:
`site_name` `"Go Help Desk"`, `site_logo_url` `""`. `000016`: `oidc_enabled` false and four
`oidc_*` strings `""`. `000044`: `password_rehash_started_at`. `000052`, `000066`, `000067`, `000082`:
see the table above (`000082` stores the three level switches as on only when a person exists). `000080` deletes four retired keys (see the table). Every seed after `000001` uses `ON CONFLICT DO NOTHING` (`000002`, `000003`, `000044`, `000052`, `000066`, `000067`, `000082`) except `000016`, whose plain `INSERT` has no conflict clause; `000001` is a plain `INSERT` into the tables it has just created (`000080` deletes rows and seeds none). Meaning of each key:
[[settings-keys]]. (src: backend/internal/database/migrations/000001_init.up.sql:297)

## Flows

Not applicable: the migration order is the table above.

## Interfaces

### REST

Not applicable: no route runs migrations.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

`DATABASE_URL` is the database the server migrates ([[env-vars]]); `TEST_DATABASE_URL`
is the one the test guard checks ([[backend-integration-tests]]).

## Events and audit

`000053` writes `unassigned` audit entries on tickets, `000072` writes `api_keys_revoked`
entries on users, `000090` writes `email_released` entries and `000093` `saml_subject_cleared` entries on users, all with no actor. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:26) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:49)

## Security notes

`000072` and `000073` are 1.3.0 hardening: credentials die with their owner's authority, and
signup tokens are stored only as SHA-256 hashes. Rolling them back restores neither the deleted
keys nor the old token scheme's safety. See [[credential-lifecycle]].

## Tests that pin it

- `backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan`: the start-up log line.
- `backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify`: the checksum guard.
- `backend/internal/database/migration_000062_reply_search_test.go#TestMigrate_ConcurrentIndexCannotRunInAMultiStatementFile`: one transaction per file.
- `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_SecretKeyCheckRow`: the check row's shape and its single-row rule.
- `backend/internal/database/migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly`: the four retired keys go and a live key stays.
- `backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict`: a group that a ticket holds cannot be deleted.
- One `migration_0000NN_*_test.go` per data-changing migration in `backend/internal/database/`.

## Rebuild checklist

- [x] Every migration listed with its effect and its `down` behaviour
- [x] Destructive and forward-only migrations named
- [x] Numbering gaps and renumbering explained
- [x] Runner behaviour (embed, one transaction per file, advisory lock, dirty state) stated
- [x] Test checksum guard stated
- [x] Indexes built outside migrations named
- C1-C11: n/a for C2, C3, C7 (no routes, tools or UI); the rest are met above.

## Open questions

> [!question] `000019`'s `down` deletes policies with a NULL priority, but `sla_records.policy_id` is `ON DELETE RESTRICT`, so the rollback fails if any record references such a policy. Not tested; is that intended?

> [!question] Several migrations shipped in no release were edited after first commit (`000024`, `000027`, `000028`, `000067`, `000068`, `000071`, `000075`, `000076`). A 1.3.0 beta database that applied an earlier text is not detected outside tests. The upgrade notes say such a database must be rebuilt; confirm that is the whole policy.
