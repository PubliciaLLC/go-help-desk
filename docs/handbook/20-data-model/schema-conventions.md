---
title: Schema conventions
type: note
area: data-model
owner_area: data
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/**
  - backend/queries/**
  - backend/sqlc.yaml
  - backend/internal/dbgen/**
  - backend/internal/database/convert.go
  - backend/internal/database/tx.go
  - backend/internal/database/db.go
design_sections:
  - Data Model
  - "Settings: one table (C-04, DE-9, C-20)"
migrations: ["000001", "000004", "000013", "000041", "000055", "000056", "000062", "000070"]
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

## Concepts

- [[glossary#sqlc]]: the generator that turns `backend/queries/*.sql` into typed Go in
  `backend/internal/dbgen`.
- **Store**: a package `backend/internal/database/<feature>store` that implements a domain
  package's store interface by calling `dbgen`.
- **Archive**: `active = false` on a row that stays referenced. **Soft delete**:
  `deleted_at` set on a row that stays referenced.
- [[glossary#Setting]]: one row of the `settings` key/value table.

## Data

The schema at `000076` has 46 tables, 356 columns, 1 sequence (`ticket_seq`), 1 extension
(`pg_trgm`), 1 trigger function, 1 trigger, 0 views, 0 enum or domain types, 44 primary keys,
55 foreign keys, 69 CHECK constraints and 121 indexes. Column types: `text` 113, `uuid` 84,
`timestamptz` 74, `boolean` 29, `integer` 20, `text[]` 10, `bigint` 9, `jsonb` 8, `bytea` 7,
`tsvector` 2. (Read from `pg_catalog` of a database built from every up file.)

| Table | Role here | Data note |
|---|---|---|
| all 46 | follow these conventions | see [[moc-data-model]] |

## Rules

### Names and types

1. Table names are plural `snake_case` nouns (`tickets`, `ticket_replies`); join tables are named after both sides (`group_members`, `ticket_tags`); columns are `snake_case`. (src: backend/internal/database/migrations/000001_init.up.sql:10)
2. The schema uses only the `public` schema and the extension `pg_trgm` (created by `000021`); `gen_random_uuid()` needs no extension on Postgres 13 or later, and the project runs Postgres 17. (src: backend/internal/database/migrations/000021_search_indexes.up.sql:17) (src: docker/docker-compose.yml:9)
3. Free text is `text`, never `varchar(n)`; where a length matters, a CHECK states it (`char_length(description) <= 500` on categories, types and items). (src: backend/internal/database/migrations/000069_cti_description.up.sql:19)
4. Every timestamp is `timestamptz`; creation time defaults to `now()`, which is the transaction's start time. `instance_secrets.created_at` and `spent_saml_handovers.spent_at` use `clock_timestamp()` instead, the wall-clock time of the statement. (src: backend/internal/database/migrations/000001_init.up.sql:19) (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:4)
5. `updated_at` has a default of `now()` on insert only; no trigger maintains it, so a query that wants it current sets `updated_at = now()` itself, and not every update does (the soft delete `UPDATE users SET deleted_at = now()` leaves it). (src: backend/queries/users.sql:623) (src: backend/queries/users.sql:73)
6. Durations are whole seconds in `bigint` columns named with `_seconds` (for example `tickets.sla_paused_seconds`; `tickets.paused_seconds_at_last_reopen` and `sla_records.paused_seconds_at_start` have the suffix in the middle), or minutes in `integer` columns named `*_min` (`sla_policies.response_target_min`). (src: backend/internal/database/migrations/000025_sla_pause.up.sql:13)

### Keys

7. A table that holds entities has `id uuid PRIMARY KEY DEFAULT gen_random_uuid()`. (src: backend/internal/database/migrations/000001_init.up.sql:11)
8. Three uuid keys have no default and the Go code supplies `uuid.New()`: `notification_outbox.id`, `webhook_deliveries.id` and `guest_access_tokens.id`. `password_reset_tokens` is keyed by `user_id`, so a user has at most one live reset token. (src: backend/internal/server/notify/outbox.go#OutboxDispatcher.Dispatch) (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:18)
9. A table keyed by a natural value uses it as the primary key: `settings.key`, `instance_secrets.name`, `email_template_overrides.name`, `rate_limit_counters.key`, `plugins.id` (reverse-DNS text), `sessions.id` (text), `site_icon_files.name`, and the hash itself for `oauth_tokens.token_hash` and `spent_saml_handovers.token_hash`. (src: backend/internal/database/migrations/000001_init.up.sql:292)
10. Join tables use a composite primary key of both foreign keys (`group_members`, `ticket_tags`, `ticket_followers`, `ticket_custom_field_values`); `attachment_reputation` is keyed by `(sha256, provider)`. (src: backend/internal/database/migrations/000001_init.up.sql:64)
11. Two tables have no primary key: `ticket_links` (unique `(source_ticket_id, target_ticket_id, link_type)`) and `group_scopes` (unique index on `(group_id, category_id, COALESCE(type_id, '00000000-0000-0000-0000-000000000000'))`, so a NULL `type_id` counts as one value). (src: backend/internal/database/migrations/000001_init.up.sql:79)
12. `site_icon` is a single-row table: its key is `id boolean DEFAULT true CHECK (id)`, so only the row `true` can exist. (src: backend/internal/database/migrations/000070_site_icon.up.sql:4)
13. Ticket tracking numbers come from `nextval('ticket_seq')`, formatted in Go as `<prefix>-<year>-<seq zero-padded to 6>` with default prefix `GHD`; `tickets.tracking_number` is unique. A failed insert still consumes a sequence value, so gaps are normal. (src: backend/queries/tickets.sql:2) (src: backend/internal/domain/ticket/ticket.go#GenerateTrackingNumber)

### Enumerations, archive and soft delete

14. Enumerations are `text` columns with a CHECK listing the allowed values (`users.role IN ('admin','staff','user')`); the schema has no Postgres `ENUM` type. Adding a value means dropping and re-adding the CHECK in a migration, as `000051` did. (src: backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql:9)
15. Archive is `active boolean NOT NULL DEFAULT true` on `categories`, `types`, `items`, `statuses` and `custom_field_defs`; an archived row stays referenced by existing tickets; what the application refuses for an inactive row is stated in each owning chapter. (src: backend/internal/database/migrations/000007_status_active.up.sql:1)
16. Soft delete is `deleted_at timestamptz` (NULL = live) on exactly two tables, `users` and `tags`; no query deletes a `users` or `tags` row, and `tags_active_idx` is partial on `deleted_at IS NULL`. (src: backend/queries/users.sql:73) (src: backend/internal/database/migrations/000004_tags.up.sql:11)
17. No query deletes rows from `tickets`, `ticket_replies`, `ticket_status_history`, `custom_field_defs` or `sla_records`; `audit_log` rows are deleted only by the opt-in retention sweep. (src: backend/queries/audit.sql:194)
18. A foreign key with no `ON DELETE` clause is `NO ACTION`, not `RESTRICT` (the comment in `000001` says RESTRICT); the difference is only when the check runs, and no constraint is deferrable. The full list is in [[erd-overview]]. (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:1)

### Text that identifies people, and secrets

19. Email addresses are plain `text`, not `citext`. The application stores them lower-cased (`ValidateEmail` returns `strings.ToLower`), `users.email` is a case-sensitive `UNIQUE`, and lookups compare `lower(email)` to also find mixed-case rows from before validation; `pending_registrations` has a unique index on `lower(email)`. (src: backend/internal/domain/user/user.go#ValidateEmail) (src: backend/queries/users.sql:917)
20. A secret token is never stored raw, with one exception: tables keep a hash (`api_keys.hashed_token`, `guest_access_tokens.token_hash`, `password_reset_tokens.token_hash`, `pending_registrations.token_hash`, `oauth_tokens.token_hash`, `oauth_authorization_requests.handle_hash`/`code_hash`), and the hash column is unique. The exception: `pending_registrations.token` still holds the raw UUID of a link mailed before 1.3.0; `GetPendingRegistrationByToken` reads it only for a row with no `token_hash`, and the query comment says to delete that lookup after 2027-01-31. (src: backend/queries/pending_registrations.sql:28) (src: backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql:1)
    Hex SHA-256 columns do not all carry a CHECK. `~ '^[0-9a-f]{64}$'` is on `site_icon.source_sha256` (`000070`) and on the `oauth_*` hash columns (`000076`, the `metadata_hash`, `binding_hash`, `handle_hash`, `code_hash` and `token_hash` columns). It is absent from `guest_access_tokens.token_hash` (`000022`), `attachments.sha256` (`000023`), `attachment_reputation.sha256` (`000024`), `password_reset_tokens.token_hash` (`000049`), `api_keys.hashed_token` and `pending_registrations.token_hash` (`000073`). (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:88)
21. Binary data is `bytea`: `sessions.data`, `instance_secrets.value` (at least 32 bytes), `site_icon_files.data`, `spent_saml_handovers.token_hash` (exactly 32 bytes), and the WebAuthn `credential_id`, `public_key` and `aaguid`. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:14)

### JSONB, arrays and derived columns

22. JSONB holds documents whose shape the Go code owns: `settings.value`, `audit_log.before`/`after`, `custom_field_defs.options`/`retired_options`, `notification_outbox.event`, `webhook_deliveries.event`, `webhook_configs.ticket_filter` (CHECK `jsonb_typeof = 'object'`). Only that last one is constrained by the schema. (src: backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql:6)
23. Small sets are `text[] NOT NULL DEFAULT '{}'` (`api_keys.scopes`, `webhook_configs.events`, `plugins.hooks`); sqlc maps `text[]` to `[]string`. `oauth_grants.scopes` and `oauth_tokens.scopes` (`000076`) are `NOT NULL`, have no default, and carry a CHECK that they are non-empty and contained in `{'tickets:read','tickets:write'}`. `oauth_authorization_requests.scopes` (`000076`) is nullable and has no CHECK: the application validates it, and the database does not. `oauth_public_clients.redirect_uris` (`000076`) is a `text[]` with a CHECK of 1 to 10 entries. (src: backend/sqlc.yaml:1) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:29) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:63) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:92) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:12)
24. `tickets.search_vector` is a `GENERATED ALWAYS ... STORED` tsvector (subject weight A, description weight B, config `english`). `ticket_replies.body_tsv` is filled by the only trigger in the schema, `ticket_replies_body_tsv_trg` (`BEFORE INSERT OR UPDATE OF body`), from the first 50,000 characters of `body`. (src: backend/internal/database/migrations/000014_ticket_search.up.sql:7) (src: backend/internal/database/migrations/000062_reply_search.up.sql:44)
25. Cross-table rules that a single-column FK cannot state use a composite FK: `(category_id, type_id) REFERENCES types (category_id, id)` on `tickets`, `group_scopes` and `canned_responses`, which `MATCH SIMPLE` skips when `type_id` is NULL. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14)
26. Where the database is the last line behind the application, a CHECK states the invariant: `users_service_account_inert` (a service user is never admin and holds no password, MFA, SAML or OIDC binding) and `ticket_reporter_or_guest`. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin)
27. A new NOT NULL column whose value callers must always choose is added with a constant default for the backfill and the default is then dropped, so an insert that forgets it fails (`tickets.description_format`, `ticket_replies.body_format`, `tickets.source_channel`). (src: backend/internal/database/migrations/000055_text_format.up.sql:16)

### sqlc, stores and transactions

28. sqlc v1.31.1 reads the schema from the migration files and the queries from `backend/queries/` (31 files) and writes package `dbgen` to `backend/internal/dbgen` with `emit_interface`, `emit_json_tags`, `emit_pointers_for_null_types`, `uuid` mapped to `github.com/google/uuid` (`UUID`, nullable `NullUUID`) and `text[]` to `[]string`. (src: backend/sqlc.yaml:1)
29. `backend/internal/dbgen` is generated: never edit it by hand; change a query or a migration and run `sqlc generate` from `backend/`. (src: backend/internal/dbgen/db.go#New) (doc: CONTRIBUTING.md, section "Schema changes")
30. Every query has a `-- name: <Method> :one|:many|:exec|:execrows` header; the method name becomes a method on `dbgen.Queries`. (src: backend/queries/tickets.sql:1)
31. A store holds a `*dbgen.Queries` (built by `New(q)`) and, when it opens transactions itself, a `*sql.DB` (built by `NewWithDB(q, db)`); it converts `dbgen` rows to domain types, so `internal/domain` never imports `dbgen`. (src: backend/internal/database/ticketstore/ticketstore.go#NewWithDB) (src: backend/internal/database/convert.go#NullUUID)
32. The server opens one `pgxpool` and wraps it as a `database/sql` DB with `stdlib.OpenDBFromPool`; `dbgen` runs on that `*sql.DB` or on a `*sql.Tx` through `Queries.WithTx`. (src: backend/cmd/server/main.go#run) (src: backend/internal/dbgen/db.go#Queries.WithTx)
33. `InTx` runs a function in one transaction and commits only if it returns nil; `InSnapshot` runs read-only `REPEATABLE READ` for reports. With a nil DB both run on the given `Queries` as is, which is how the integration harness keeps each test inside its own rolled-back transaction. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/tx.go#InSnapshot)

## Edge cases

1. A ticket whose `type_id` names a type of another category: the insert fails on `tickets_type_category_fk`. (test: backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch)
2. A group scope with the same group, category and no type twice: the second insert writes nothing and reports no error. `AddGroupScope` is `ON CONFLICT DO NOTHING`, which swallows the `group_scopes_unique` violation. No test pins this. (src: backend/queries/groups.sql:47)
3. A webhook `ticket_filter` that is a JSON array or string: refused by its CHECK. (test: backend/internal/database/database_test.go#TestMigration_WebhookTicketFilterDefaultsToEmptyAndMustBeAnObject)
4. A store call that violates a foreign key (a type under a missing category): the store maps the Postgres error to the domain's not-found error. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound)

## How the stores map to the tables

The store that owns the writes of each table, from the query files each store calls. A store
may read other tables through joins. (Derived from the `dbgen` methods each store package calls.)

| Store package | Query files | Main tables |
|---|---|---|
| `userstore` | `users.sql`, `webauthn.sql`, `auth.sql`, `sessions.sql` | `users` |
| `sessionstore` | `sessions.sql`, `oauth_connections.sql` | `sessions`, `spent_saml_handovers` |
| `webauthnstore` | `webauthn.sql`, `users.sql` | `webauthn_credentials` |
| `passwordresetstore` | `password_reset.sql`, `users.sql` | `password_reset_tokens` |
| `registrationstore` | `pending_registrations.sql` | `pending_registrations` |
| `authstore` | `auth.sql`, `webhook_deliveries.sql`, `users.sql` | `api_keys`, `oauth_clients`, `webhook_configs`, `webhook_deliveries` |
| `connectionstore` | `oauth_connections.sql`, `users.sql` | `oauth_public_clients`, `oauth_grants`, `oauth_authorization_requests`, `oauth_tokens` |
| `categorystore` | `categories.sql`, `sla.sql` | `categories`, `types`, `items` |
| `groupstore` | `groups.sql` | `groups`, `group_members`, `group_scopes` |
| `ticketstore` | `tickets.sql`, `statuses.sql`, `status_history.sql`, `guest_tokens.sql`, `ticket_followers.sql`, `ticket_reply_search.sql`, `groups.sql`, part of `sla.sql` | `tickets`, `ticket_replies`, `ticket_links`, `attachments`, `statuses`, `ticket_status_history`, `guest_access_tokens`, `ticket_followers` |
| `tagstore` | `tags.sql` | `tags`, `ticket_tags` |
| `customfieldstore` | `custom_fields.sql` | `custom_field_defs`, `custom_field_assignments`, `ticket_custom_field_values` |
| `slastore` | `sla.sql` | `sla_policies`, `sla_records` |
| `reputationstore` | `attachment_reputation.sql` | `attachment_reputation` |
| `outboxstore` | `outbox.sql` | `notification_outbox` |
| `emailtemplatestore` | `email_templates.sql` | `email_template_overrides` |
| `auditstore` | `audit.sql`, `audit_feed.sql` | `audit_log` |
| `adminstore` | `settings.sql` | `settings` |
| `siteiconstore` | `site_icon.sql` (its audit entries are written through `auditstore`, which calls `audit.sql`) | `site_icon`, `site_icon_files` |
| `ratelimitstore` | `rate_limit.sql` | `rate_limit_counters` |
| `cannedresponsestore` | `canned_responses.sql` | `canned_responses` |
| `setupstore` | `setup.sql`, `users.sql`, `settings.sql`, `categories.sql` | first admin `users` row and seed rows |
| `database` (`secretstore.go`) | `instance_secrets.sql` | `instance_secrets` |
| `replyindex` | `ticket_reply_search.sql` | fills `ticket_replies.body_tsv` |

`plugins.sql` serves the `plugins` table (see [[data-instance-and-misc]]). The package-level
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

Tokens are stored as hashes (rule 20) and the signing key lives in `instance_secrets`, never
in `settings`. See [[secrets-and-crypto]].

## Tests that pin it

- `backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch`: composite FK.
- `backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin`: the backstop CHECK.
- `backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations`: FK errors become domain errors.

## Rebuild checklist

- [x] Key, type, timestamp and naming conventions stated with their exceptions
- [x] Enumerations, archive and soft delete stated, with the tables that use each
- [x] JSONB, arrays, bytea, generated column and trigger listed
- [x] sqlc configuration and the never-hand-edit rule stated
- [x] Store-to-table map
- C1-C11: n/a for C2, C3, C6, C7 (no routes, tools, events or UI); the rest are met above.

## Open questions

> [!question] Emails are lower-cased by the application, but `users.email` is unique case-sensitively, so a row written before `ValidateEmail` existed could coexist with a lower-case twin. The queries order such matches deterministically; is a data-repair migration intended?

> [!question] `tickets.item_id` has no composite FK tying the item to `type_id`, unlike the type-to-category pair (`000013`). Is the item-to-type consistency enforced only in Go, by design?
