---
title: Schema conventions
type: note
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000004_tags.up.sql
  - backend/internal/database/migrations/000007_status_active.up.sql
  - backend/internal/database/migrations/000008_ticket_status_history.up.sql
  - backend/internal/database/migrations/000013_type_category_consistency.up.sql
  - backend/internal/database/migrations/000014_ticket_search.up.sql
  - backend/internal/database/migrations/000020_sessions.up.sql
  - backend/internal/database/migrations/000021_search_indexes.up.sql
  - backend/internal/database/migrations/000025_sla_pause.up.sql
  - backend/internal/database/migrations/000035_spent_saml_handovers.up.sql
  - backend/internal/database/migrations/000036_instance_secrets.up.sql
  - backend/internal/database/migrations/000037_webhook_deliveries.up.sql
  - backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql
  - backend/internal/database/migrations/000041_oauth_client_service_users.up.sql
  - backend/internal/database/migrations/000049_password_reset_tokens.up.sql
  - backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql
  - backend/internal/database/migrations/000055_text_format.up.sql
  - backend/internal/database/migrations/000056_ticket_source_channel.up.sql
  - backend/internal/database/migrations/000062_reply_search.up.sql
  - backend/internal/database/migrations/000069_cti_description.up.sql
  - backend/internal/database/migrations/000070_site_icon.up.sql
  - backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql
  - backend/internal/database/migrations/000076_mcp_connections.up.sql
  - backend/internal/database/migrations/000078_secrets_at_rest.up.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/internal/database/migrations/000081_group_archive.up.sql
  - backend/internal/database/migrations/000087_idempotency_keys.up.sql
  - backend/internal/database/migrations/000088_webhook_message_layouts.up.sql
  - backend/internal/database/migrations/000089_admin_domain_exemption.up.sql
  - backend/internal/database/migrations/000090_email_lower_case.up.sql
  - backend/queries/**
  - backend/sqlc.yaml
  - backend/internal/dbgen/db.go
  - backend/internal/database/convert.go
  - backend/internal/database/tx.go
  - backend/internal/database/db.go
design_sections:
  - Data Model
  - "Settings: one table (C-04, DE-9, C-20)"
migrations: ["000001", "000004", "000007", "000008", "000013", "000014", "000020", "000021", "000025", "000035", "000036", "000037", "000038", "000041", "000049", "000051", "000055", "000056", "000062", "000069", "000070", "000073", "000076", "000078", "000079", "000081", "000087", "000088", "000089", "000090"]
openapi_tags: []
aliases: [naming conventions, sqlc conventions]
---
# Schema conventions

The patterns every table in the Go Help Desk schema follows, and the exceptions. A rebuilder
who follows this note and the per-table `data-*` notes gets a schema that the existing
queries and tests accept. It also says how the Go code reaches the tables: sqlc-generated
queries wrapped by one store package per feature.

**Spec:** `DESIGN.md`, sections "Data Model" (ticket prose, not a schema) and "Settings: one
table (C-04, DE-9, C-20)". The schema facts here come from the migrations and from the
catalogue of a database built from them at the pinned commit. DESIGN.md wins on conflict.

## Scope

In: naming, keys, types, timestamps, soft delete and archive, enumerations, JSONB and arrays,
hashes and secrets, generated columns and triggers, referential actions in general, the sqlc
pipeline, how stores map to tables, transactions.
Out: each table's columns ([[moc-data-model]] names the group note), the relations
([[erd-overview]]), the order of changes ([[migration-history]]), search columns and
indexes in detail ([[search-and-indexes]]), the settings keys ([[settings-keys]]).

See also [[email-case]] for how email addresses are stored and compared ignoring case.

## Concepts

- [[glossary#sqlc]]: the generator that turns `backend/queries/*.sql` into typed Go in
  `backend/internal/dbgen`.
- **Store**: a package `backend/internal/database/<feature>store` that implements a domain
  package's store interface by calling `dbgen`.
- **Archive**: `active = false` on a row that stays referenced. **Soft delete**:
  `deleted_at` set on a row that stays referenced.
- [[glossary#Setting]]: one row of the `settings` key/value table.

## Data

The schema after `000090` has 50 tables, 396 columns, 1 sequence (`ticket_seq`), 1 extension
besides `plpgsql` (`pg_trgm`, created by `000021`), 1 trigger function of the schema's own
(`ticket_replies_body_tsv`; the functions `pg_trgm` installs are not counted), 1 trigger
(`ticket_replies_body_tsv_trg`), 0 views, 0 enum or domain types, 48 primary keys, 62 foreign
keys, 84 CHECK constraints, 21 unique constraints and 134 indexes (these include the 48
primary-key indexes and the 21 unique-constraint indexes). Column types: `text` 124, `uuid` 95,
`timestamptz` 80, `boolean` 38, `integer` 20, `text[]` 10, `bigint` 10, `jsonb` 9, `bytea` 8,
`tsvector` 2. The counts leave out `schema_migrations`, the one table golang-migrate keeps for itself in `public` (2 columns, 1 primary key; see [[migration-history]]). Counted in `pg_catalog` of a database built from the 88 up files (000001 to 000090, with 000048 and 000086 absent) in order at the
pinned sha, on PostgreSQL 17. PostgreSQL 17 does not store NOT NULL as a constraint, so none is counted.

| Table | Role here | Data note |
|---|---|---|
| all 50 | follow these conventions | see [[moc-data-model]] |

## Rules

### Names and types

1. Table and column names are lower-case `snake_case`. Table names are plural nouns (`tickets`, `ticket_replies`), and join tables are named after both sides (`group_members`, `ticket_tags`). Six of the 50 tables have a singular or mass-noun name: `attachment_reputation`, `audit_log`, `notification_outbox`, `secret_key_check`, `site_icon` and `ticket_status_history`. (src: backend/internal/database/migrations/000001_init.up.sql:10) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:6)
2. The schema uses only the `public` schema and the extension `pg_trgm` (created by `000021`); `gen_random_uuid()` needs no extension on Postgres 13 or later, and the project runs Postgres 17. (src: backend/internal/database/migrations/000021_search_indexes.up.sql:17) (src: docker/docker-compose.yml:9)
3. Free text is `text`; the schema has no `varchar(n)` or `char(n)` column. Six character limits are stated by a CHECK: `char_length(description) <= 500` on `categories`, `types` and `items`, `client_name` of 1 to 100 characters (or NULL) on `oauth_public_clients`, `char_length(origin_key) <= 100` on `oauth_authorization_requests`, and `key` of 1 to 128 characters on `idempotency_keys`. Five more limits are stated in bytes (`octet_length`): `software_id` and `software_version` at most 200 on `oauth_public_clients`, `state` at most 1024 on `oauth_authorization_requests`, `redirect_uri` at most 2000 on `oauth_grants`, and `email` at most 254 on `ticket_ccs`. Three `bytea` columns have a byte CHECK: `instance_secrets.value` is at least 32 bytes, and `spent_saml_handovers.token_hash` and `idempotency_keys.request_hash` are exactly 32. Some format CHECKs also fix a length through a regular expression, for example `metadata_hash ~ '^[0-9a-f]{64}$'` and `code_challenge ~ '^[A-Za-z0-9_-]{43}$'`. Every other length limit is enforced by the application only. (src: backend/internal/database/migrations/000069_cti_description.up.sql:19) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:11) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:55) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:13) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:14) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:36) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:58) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:8) (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:6) (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:15) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:10) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:62) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:22) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:23)
4. Every timestamp is `timestamptz`. A creation time defaults to `now()`, which is the start time of the transaction. Two kinds of exception exist: (src: backend/internal/database/migrations/000001_init.up.sql:19)
    - `instance_secrets.created_at`, `spent_saml_handovers.spent_at` and `secret_key_check.created_at` default to `clock_timestamp()`, the wall-clock time of the statement. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:7) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:10)
    - `webhook_deliveries.created_at` has no default. `UpsertWebhookDelivery` writes the attempt time the Go code passes into both `created_at` and `last_attempt_at`. (src: backend/internal/database/migrations/000037_webhook_deliveries.up.sql:26) (src: backend/queries/webhook_deliveries.sql:4)
5. `updated_at` has a default of `now()` on insert only; no trigger maintains it, so a query that wants it current sets `updated_at = now()` itself, and not every update does (the soft delete `UPDATE users SET deleted_at = now()` leaves it). (src: backend/queries/users.sql:79) (src: backend/queries/users.sql:82)
6. Durations are whole seconds in `bigint` columns named with `_seconds` (for example `tickets.sla_paused_seconds`; `tickets.paused_seconds_at_last_reopen` and `sla_records.paused_seconds_at_start` have the suffix in the middle), or minutes in `integer` columns named `*_min` (`sla_policies.response_target_min`). (src: backend/internal/database/migrations/000025_sla_pause.up.sql:13)

### Keys

7. A table that holds entities has `id uuid PRIMARY KEY DEFAULT gen_random_uuid()`; 25 of the 48 primary keys have this form. The other 23 are the keys of rules 8 to 12. (src: backend/internal/database/migrations/000001_init.up.sql:11)
8. Four uuid `id` keys have no default, and the Go code supplies the value: `notification_outbox.id`, `webhook_deliveries.id`, `guest_access_tokens.id` and `ticket_ccs.id` (000079). The value is `uuid.New()`, with two exceptions. A per-hook webhook row and a per-recipient mail row that a worker splits from a queued row get `uuid.NewSHA1(<parent row id>, ...)`, so a repeat of the split after a crash makes the same ids. A webhook delivery's id is the id of the outbox row that carries it, and it stays the same across retries. `password_reset_tokens` is keyed by `user_id` (a fifth uuid key with no default), so a user has at most one live reset token. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.fanOut) (src: backend/internal/server/notify/split.go#ChangeSplitter.queue) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RetryKeepsOneDeliveryIDAndSendsTheHeaders) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:6) (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:18)
9. A table keyed by a natural value uses it as the primary key: `settings.key`, `instance_secrets.name` (a CHECK allows only `'jwt_signing'`), `email_template_overrides.name`, `rate_limit_counters.key`, `plugins.id` (reverse-DNS text), `sessions.id` (text), `site_icon_files.name`, and the hash itself for `oauth_tokens.token_hash` and `spent_saml_handovers.token_hash`. (src: backend/internal/database/migrations/000001_init.up.sql:292) (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:5)
10. Join tables use a composite primary key of both foreign keys (`group_members`, `ticket_tags`, `ticket_followers`, `ticket_custom_field_values`). Three more tables have a composite key that is not two foreign keys: `attachment_reputation` is keyed by `(sha256, provider)`, `ticket_cc_optouts` by `(ticket_id, email)` (000079) and `idempotency_keys` by `(user_id, scope, key)` (000087), where `user_id` is not a foreign key on purpose. (src: backend/internal/database/migrations/000001_init.up.sql:64) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:33) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:27)
11. Two tables have no primary key: `ticket_links` (unique `(source_ticket_id, target_ticket_id, link_type)`) and `group_scopes` (unique index on `(group_id, category_id, COALESCE(type_id, '00000000-0000-0000-0000-000000000000'))`, so a NULL `type_id` counts as one value). (src: backend/internal/database/migrations/000001_init.up.sql:150) (src: backend/internal/database/migrations/000001_init.up.sql:79)
12. Two tables hold at most one row: `site_icon` and `secret_key_check`. The key of each is `id boolean PRIMARY KEY DEFAULT true CHECK (id)`, so only the row `true` can exist. (src: backend/internal/database/migrations/000070_site_icon.up.sql:4) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:7)
13. Ticket tracking numbers come from `nextval('ticket_seq')`. Go formats them as `<prefix>-<year>-<seq>`, with the sequence zero-padded to at least 6 digits (`%06d`) and the default prefix `GHD` used when the prefix fails validation. `tickets.tracking_number` is unique. A failed insert still consumes a sequence value, so gaps are normal. (src: backend/queries/tickets.sql:2) (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber) (src: backend/internal/domain/ticket/ticket.go#DefaultTrackingPrefix)

### Enumerations, archive and soft delete

14. Enumerations are `text` columns with a CHECK listing the allowed values (`users.role IN ('admin','staff','user')`); the schema has no Postgres `ENUM` type. Adding a value means dropping and re-adding the CHECK in a migration, as `000051` did. (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:9)
15. Archive is `active boolean NOT NULL DEFAULT true` on `categories`, `types`, `items`, `statuses`, `custom_field_defs` and `groups`; an archived row stays referenced by existing tickets; what the application refuses for an inactive row is stated in each owning chapter. (src: backend/internal/database/migrations/000007_status_active.up.sql:1) (src: backend/internal/database/migrations/000081_group_archive.up.sql:3)
16. Soft delete is `deleted_at timestamptz` (NULL = live) on exactly two tables, `users` and `tags`; no query deletes a `users` or `tags` row, and `tags_active_idx` is partial on `deleted_at IS NULL`. (src: backend/queries/users.sql:79) (src: backend/internal/database/migrations/000004_tags.up.sql:11)
17. No query deletes rows from `tickets`, `ticket_replies`, `ticket_status_history`, `custom_field_defs` or `sla_records`; `audit_log` rows are deleted only by the retention sweep (`DeleteAuditLogBatch`), which is opt-in: with `audit_retention_days` unset, zero, negative or unreadable, nothing is deleted. `ticket_replies`, `ticket_status_history` and `sla_records` rows have one more way out, `ON DELETE CASCADE` from `tickets`, and no query deletes a ticket. (src: backend/queries/audit.sql:194) (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays)
18. A foreign key with no `ON DELETE` clause is `NO ACTION`, not `RESTRICT`. The comment at the top of `000001` reads in full: "Go Help Desk — initial schema / All PKs are UUIDs generated by gen_random_uuid() (no uuid-ossp needed in PG 13+). / All timestamps are TIMESTAMPTZ. / FKs use RESTRICT unless stated otherwise." The catalogue records six foreign keys as `NO ACTION`: the three of `ticket_status_history` (`from_status_id`, `to_status_id`, `changed_by_user_id`) and the three composite type-to-category keys of rule 25. Eight keys say `ON DELETE RESTRICT` explicitly. The difference between the two is only when the check runs, and no foreign key is deferrable. The comment's line on primary keys no longer holds for every table (rules 8 to 12). The full list of keys is in [[erd-overview]]. (src: backend/internal/database/migrations/000001_init.up.sql:4) (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:4) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:16)

### Text that identifies people, and secrets

19. Email addresses are plain `text`, not `citext`, and every stored address is lower case. `ValidateEmail` returns the address lower-cased (`strings.ToLower`), every statement that looks a `users` address up lowers its parameter, and since `000090` the table refuses any other spelling: `users.email` has `CHECK (email = lower(email))` (`users_email_lower`) and a `UNIQUE` over every row, deleted ones included, so an address is unique ignoring case. The migration stops, changing nothing, when two live accounts hold one address in other capitals (the operator runs `server email-twins`), retires a deleted row that shares an address with another row (its address becomes `deleted-<id>@invalid`) and lower-cases the rest. `pending_registrations` has a unique index on `lower(email)`, which its upsert names as the conflict target. The copy tables of 000079 enforce the lower case in the schema too: `ticket_ccs.email` has `CHECK (email = lower(email) AND octet_length(email) <= 254)` and `ticket_cc_optouts.email` has `CHECK (email = lower(email))`. (src: backend/internal/domain/user/user.go#ValidateEmail) (src: backend/queries/users.sql:30) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (src: backend/queries/pending_registrations.sql:11) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:8) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:31) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_SchemaRefusesAMixedCaseAddress)
20. A token that the server looks up by its value is stored as a hash, and its hash column is unique. The hash columns are `api_keys.hashed_token`, `guest_access_tokens.token_hash`, `password_reset_tokens.token_hash`, `pending_registrations.token_hash` (a partial unique index, `WHERE token_hash IS NOT NULL`), `oauth_tokens.token_hash` (the primary key), `oauth_authorization_requests.handle_hash` and `code_hash`, and `spent_saml_handovers.token_hash` (the primary key, 32 bytes of `bytea`, the SHA-256 of the hand-over token). `idempotency_keys.request_hash` is a SHA-256 of a request (32 bytes of `bytea`, CHECKed), not a token: it is compared with the request that arrives, and the key itself is stored as sent (a client's opaque string, 1 to 128 visible ASCII characters). `oauth_clients.hashed_secret` is also a hash (hex SHA-256, from `auth.GenerateToken`) but is not unique: the token endpoint finds the client by `client_id` and compares the presented secret's hash with it in constant time. Three exceptions hold a value that is not hashed: (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials)
    - `sessions.id` is the session identifier itself, opaque random text, and the cookie carries it. It is not hashed. (src: backend/internal/database/migrations/000020_sessions.up.sql:15)
    - `pending_registrations.token` still holds the raw UUID of a link mailed before 1.3.0. `GetPendingRegistrationByToken` reads it only for a row with no `token_hash`, and the query comment says to delete that lookup after 2027-01-31. (src: backend/queries/pending_registrations.sql:28) (src: backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql:1)
    - `webhook_configs.secret`, `users.mfa_secret` (the TOTP secret) and `instance_secrets.value` hold values the server must read back to sign, to check a code or to derive keys, so none can be a hash. The start-up at-rest seal covers `webhook_configs.secret`, the five write-only secret rows of `settings` and `users.mfa_secret`; `instance_secrets.value` is not one of its locations (see [[secrets-and-crypto]]). (src: backend/internal/database/atreststore/open.go#allLocations) (src: backend/queries/auth.sql:265) (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:6)

    Hex SHA-256 columns do not all carry a CHECK. A column has `CHECK (col ~ '^[0-9a-f]{64}$')` on these only: `site_icon.source_sha256` (`000070`, line 9), `oauth_public_clients.metadata_hash` (`000076`, line 10), `oauth_authorization_requests.handle_hash` (line 49), `binding_hash` (line 50) and `code_hash` (line 69, which allows NULL), and `oauth_tokens.token_hash` (line 89). The CHECK is absent from `api_keys.hashed_token` and `oauth_clients.hashed_secret` (`000001`), `guest_access_tokens.token_hash` (`000022`), `attachments.sha256` (`000023`), `attachment_reputation.sha256` (`000024`), `password_reset_tokens.token_hash` (`000049`) and `pending_registrations.token_hash` (`000073`). `spent_saml_handovers.token_hash` has `CHECK (octet_length(token_hash) = 32)` instead. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:89)
21. Binary data is `bytea`: `sessions.data`, `instance_secrets.value` (at least 32 bytes), `site_icon_files.data`, `spent_saml_handovers.token_hash` (exactly 32 bytes), `idempotency_keys.request_hash` (exactly 32 bytes), and the WebAuthn `credential_id`, `public_key` and `aaguid`. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:14)

### JSONB, arrays and derived columns

22. JSONB holds documents whose shape the Go code owns: `settings.value`, `audit_log.before`/`after`, `custom_field_defs.options`/`retired_options`, `notification_outbox.event`, `webhook_deliveries.event`, `webhook_configs.ticket_filter` and `webhook_configs.message_layouts` (each with CHECK `jsonb_typeof = 'object'`). Only those last two are constrained by the schema. (src: backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql:6) (src: backend/internal/database/migrations/000088_webhook_message_layouts.up.sql:7)
23. Small sets are `text[]` columns with `NOT NULL DEFAULT '{}'`: `api_keys.scopes`, `oauth_clients.scopes`, `webhook_configs.events`, `plugins.hooks`, `attachment_reputation.known_feeds` and `webauthn_credentials.transports`; sqlc maps `text[]` to `[]string`. `oauth_grants.scopes` and `oauth_tokens.scopes` (`000076`) are `NOT NULL`, have no default, and carry a CHECK that they are non-empty and contained in `{'tickets:read','tickets:write'}`. `oauth_authorization_requests.scopes` (`000076`) is nullable. Its CHECK `oauth_requests_pending_or_error` requires it to be non-NULL while the request is pending (no `error_code`); the CHECK does not look at the values, and the application keeps only `tickets:read` and `tickets:write` (`connection.Scopes`). `oauth_public_clients.redirect_uris` (`000076`) is a `text[]` with a CHECK of 1 to 10 entries. (src: backend/sqlc.yaml:1) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:29) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:63) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:92) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:12) (src: backend/internal/domain/connection/rules.go#Scopes)
24. `tickets.search_vector` is a `GENERATED ALWAYS ... STORED` tsvector (subject weight A, description weight B, config `english`). `ticket_replies.body_tsv` is filled by the only trigger in the schema, `ticket_replies_body_tsv_trg` (`BEFORE INSERT OR UPDATE OF body`), from the first 50,000 characters of `body`. (src: backend/internal/database/migrations/000014_ticket_search.up.sql:7) (src: backend/internal/database/migrations/000062_reply_search.up.sql:44)
25. Cross-table rules that a single-column FK cannot state use a composite FK. There are four, all `MATCH SIMPLE`, so each is skipped when one of its referencing columns is NULL: (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:10)
    - `(category_id, type_id) REFERENCES types (category_id, id)` on `tickets`, `group_scopes` and `canned_responses` (`NO ACTION` on delete), against the unique `(category_id, id)` that `000013` adds to `types`; a row with no type is not checked. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14) (test: backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch)
    - `(cc_id, ticket_id) REFERENCES ticket_ccs (id, ticket_id) ON DELETE CASCADE` on `guest_access_tokens`, so a copy recipient's link (a guest token with `cc_id` set; see [[copy-recipients]]) belongs to a copy row of the same ticket and goes when that row goes. A guest's own token has `cc_id` NULL and is not checked. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:42)
26. Where the database is the last line behind the application, a CHECK states the invariant: `users_service_account_inert` (a service user is never admin and holds no password, MFA, SAML or OIDC binding), `users_domain_exempt_admin_only` (only an administrator holds the domain exemption), `users_email_lower` (rule 19) and `ticket_reporter_or_guest` (`reporter_user_id IS NOT NULL OR guest_email IS NOT NULL`). Because `tickets.reporter_user_id` is `ON DELETE SET NULL`, a hard delete of a user who reported a ticket with no `guest_email` would fail on that CHECK; no query hard-deletes a user (rule 16). (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:19) (src: backend/internal/database/migrations/000001_init.up.sql:129) (src: backend/internal/database/migrations/000001_init.up.sql:121) (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin)
27. A new NOT NULL column whose value callers must always choose is added with a constant default for the backfill and the default is then dropped, so an insert that forgets it fails (`tickets.description_format`, `ticket_replies.body_format`, `tickets.source_channel`). (src: backend/internal/database/migrations/000055_text_format.up.sql:16) (src: backend/internal/database/migrations/000055_text_format.up.sql:20) (src: backend/internal/database/migrations/000056_ticket_source_channel.up.sql:21)

### sqlc, stores and transactions

28. sqlc v1.31.1 reads the schema from the migration files and the queries from `backend/queries/` (34 files holding 419 queries: 162 `:one`, 95 `:many`, 97 `:exec`, 65 `:execrows`) and writes package `dbgen` to `backend/internal/dbgen` with `emit_interface`, `emit_json_tags`, `emit_pointers_for_null_types`, `uuid` mapped to `github.com/google/uuid` (`UUID`, nullable `NullUUID`) and `text[]` to `[]string`. (src: backend/sqlc.yaml:1)
29. `backend/internal/dbgen` is generated: never edit it by hand; change a query or a migration and run `sqlc generate` from `backend/`. (src: backend/internal/dbgen/db.go#New) (doc: CONTRIBUTING.md, section "Schema changes")
30. Every query has a `-- name: <Method> :one|:many|:exec|:execrows` header; the method name becomes a method on `dbgen.Queries`. (src: backend/queries/tickets.sql:1)
31. A store holds a `*dbgen.Queries` (built by `New(q)`) and, when it opens transactions itself, a `*sql.DB` (built by `NewWithDB(q, db)`); it converts `dbgen` rows to domain types, so no non-test file under `internal/domain` imports `dbgen`. (src: backend/internal/database/ticketstore/ticketstore.go#NewWithDB) (src: backend/internal/database/convert.go#NullUUID)
32. The server first runs the migrations (golang-migrate, on its own connection), then opens its main `pgxpool` with `application_name` `go-help-desk` (and later a second one of 2 connections, see [[transactions-and-atomic]], rule 26), and wraps each as a `database/sql` DB with `stdlib.OpenDBFromPool`; `dbgen` runs on such a `*sql.DB` or on a `*sql.Tx` through `Queries.WithTx`. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/db.go#New) (src: backend/internal/database/migrate.go#MigrateReport) (src: backend/internal/dbgen/db.go#Queries.WithTx)
33. `InTx` runs a function in one transaction and commits only if it returns nil; `InSnapshot` runs read-only `REPEATABLE READ` for reports. With a nil DB both run on the given `Queries` as is, which is how the integration harness keeps each test inside its own rolled-back transaction. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/tx.go#InSnapshot)

## Edge cases

1. A ticket whose `type_id` names a type of another category: the insert fails on `tickets_type_category_fk`. (test: backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch)
2. A group scope with the same group, category and no type twice: the second insert writes nothing and reports no error. `AddGroupScope` is `INSERT ... ON CONFLICT DO NOTHING` with no conflict target, which swallows the `group_scopes_unique` violation, and neither `groupstore.Store.AddScope` nor `group.Service.AddScope` checks for the row first. (src: backend/queries/groups.sql:58) (src: backend/queries/groups.sql:59) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope)

> [!question] No test pins this.
3. A webhook `ticket_filter` that is a JSON array or string: refused by its CHECK. (test: backend/internal/database/database_test.go#TestMigration_WebhookTicketFilterDefaultsToEmptyAndMustBeAnObject)
4. A category store create that violates a foreign key (a type under a missing category, an item under a missing type): the store maps the Postgres error to `category.ErrNotFound`. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound)
5. A group store write that violates a foreign key: a member or a scope of a group that does not exist is `group.ErrNotFound`; an unknown user, an unknown category, an unknown type, or a type of another category is `group.ErrInvalidReference`. (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations)

## How the stores map to the tables

The store that owns the writes of each table, from the query files each store calls. A store
may read other tables through joins. (Derived from the `dbgen` methods that the non-test files of
each store package call.) Twelve store packages also build an `auditstore.New` over their own
queries to write audit entries, so `audit.sql` is not repeated in their row:
`adminstore`, `atreststore`, `authstore`, `categorystore`, `connectionstore`,
`customfieldstore`, `emailtemplatestore`, `groupstore`, `passwordresetstore`,
`siteiconstore`, `txrunner` and `userstore`.

| Store package | Query files | Main tables |
|---|---|---|
| `userstore` | `users.sql`, `webauthn.sql`, `auth.sql`, `sessions.sql` | `users` |
| `sessionstore` | `sessions.sql`, `oauth_connections.sql` | `sessions`, `spent_saml_handovers` |
| `webauthnstore` | `webauthn.sql`, `users.sql` | `webauthn_credentials` |
| `passwordresetstore` | `password_reset.sql`, `users.sql` | `password_reset_tokens` |
| `registrationstore` | `pending_registrations.sql` | `pending_registrations` |
| `authstore` | `auth.sql`, `webhook_deliveries.sql`, `users.sql` | `api_keys`, `oauth_clients`, `webhook_configs`, `webhook_deliveries` |
| `connectionstore` | `oauth_connections.sql`, `users.sql` | `oauth_public_clients`, `oauth_grants`, `oauth_authorization_requests`, `oauth_tokens` |
| `categorystore` | `categories.sql`, `custom_fields.sql`, `sla.sql` | `categories`, `types`, `items` |
| `groupstore` | `groups.sql` | `groups`, `group_members`, `group_scopes` |
| `ticketstore` | `tickets.sql`, `statuses.sql`, `status_history.sql`, `guest_tokens.sql`, `ticket_followers.sql`, `ticket_ccs.sql`, `idempotency_keys.sql`, `ticket_reply_search.sql`, `groups.sql`, `users.sql` (one read, `GetUserByIDAdmin`), part of `sla.sql` | `tickets`, `ticket_replies`, `ticket_links`, `attachments`, `statuses`, `ticket_status_history`, `guest_access_tokens`, `ticket_followers`, `ticket_ccs`, `ticket_cc_optouts`, `idempotency_keys` |
| `tagstore` | `tags.sql` | `tags`, `ticket_tags` |
| `customfieldstore` | `custom_fields.sql` | `custom_field_defs`, `custom_field_assignments`, `ticket_custom_field_values` |
| `slastore` | `sla.sql` | `sla_policies`, `sla_records` |
| `reputationstore` | `attachment_reputation.sql` | `attachment_reputation` |
| `outboxstore` | `outbox.sql` | `notification_outbox` |
| `txrunner` | `outbox.sql` (`EnqueueNotification`), plus `ticketstore` and `auditstore` bound to the same transaction | `notification_outbox` rows queued with a ticket change |
| `emailtemplatestore` | `email_templates.sql` | `email_template_overrides` |
| `auditstore` | `audit.sql`, `audit_feed.sql` | `audit_log` |
| `adminstore` | `settings.sql` | `settings` |
| `siteiconstore` | `site_icon.sql` | `site_icon`, `site_icon_files` |
| `ratelimitstore` | `rate_limit.sql` | `rate_limit_counters` |
| `cannedresponsestore` | `canned_responses.sql` | `canned_responses` |
| `setupstore` | `setup.sql`, `users.sql`, `settings.sql`, `categories.sql` | first admin `users` row and seed rows |
| `database` (`secretstore.go`, `tx.go`) | `instance_secrets.sql`; `users.sql` for the two account locks in `tx.go` (`LockUserForFactorWrite`, `LockUserForCredentialWrite`) | `instance_secrets` |
| `atreststore` | `secret_key_check.sql`, `settings.sql`, `auth.sql`, `users.sql` | `secret_key_check` (and the sealed values in `settings`, `webhook_configs` and `users`) |
| `replyindex` | `ticket_reply_search.sql` | fills `ticket_replies.body_tsv` |

`plugins.sql` holds five queries on the `plugins` table (see [[data-instance-and-misc]]), and no
non-generated Go file calls any of them: the plugin routes read an in-memory `plugin.Registry`.
The package-level
detail is in [[pkg-database]] and [[pkg-database-stores]].

## Flows

Not applicable: this note states conventions; flows live in the feature chapters.

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

`DATABASE_URL` ([[env-vars]]) names the database. No setting changes the schema.

## Events and audit

Not applicable: conventions only. Audit storage is in [[data-audit]].

## Security notes

A token the server looks up by its value is stored as a hash (rule 20), with two exceptions: the session identifier, which is stored as it is, and the raw `pending_registrations.token` of a sign-up link mailed before 1.3.0, read until the lookup is removed after 2027-01-31 (rule 20). Values the server must read back (webhook secrets, TOTP secrets, the five secret settings) are sealed at rest, not hashed; the JWT signing key in `instance_secrets` is neither sealed nor kept in `settings`. See [[secrets-and-crypto]].

## Tests that pin it

- `backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch`: composite FK.
- `backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin`: the backstop CHECK.
- `backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations`: FK errors become domain errors.
- `backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound`: a create under a missing parent answers not-found.
- `backend/internal/database/database_test.go#TestMigration_WebhookTicketFilterDefaultsToEmptyAndMustBeAnObject`: the `ticket_filter` CHECK.

## Rebuild checklist

- [x] Key, type, timestamp and naming conventions stated with their exceptions
- [x] Enumerations, archive and soft delete stated, with the tables that use each
- [x] JSONB, arrays, bytea, generated column and trigger listed
- [x] sqlc configuration and the never-hand-edit rule stated
- [x] Store-to-table map
- C1-C11: n/a for C2, C3, C6, C7 (no routes, tools, events or UI); the rest are met above.

## Open questions

Two points are open for the owner. Neither is a DESIGN-versus-code disagreement, so neither is a callout here. The facts:

- `users.email` is held in lower case by a CHECK and is unique over every row (rule 19), so two accounts cannot share an address in other capitals. The only way back to the old spellings is the pre-upgrade backup: the down file of `000090` drops the rule and keeps the lower-case addresses.
- `tickets.item_id` has no composite foreign key tying the item to `type_id`, unlike the type-to-category pair (rule 25). The schema does not state the item-to-type relation.
