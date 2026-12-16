---
title: Entity-relationship overview
type: note
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000004_tags.up.sql
  - backend/internal/database/migrations/000008_ticket_status_history.up.sql
  - backend/internal/database/migrations/000009_custom_fields.up.sql
  - backend/internal/database/migrations/000011_pending_registrations.up.sql
  - backend/internal/database/migrations/000012_canned_responses.up.sql
  - backend/internal/database/migrations/000013_type_category_consistency.up.sql
  - backend/internal/database/migrations/000020_sessions.up.sql
  - backend/internal/database/migrations/000022_guest_access_tokens.up.sql
  - backend/internal/database/migrations/000029_webauthn_credentials.up.sql
  - backend/internal/database/migrations/000035_spent_saml_handovers.up.sql
  - backend/internal/database/migrations/000037_webhook_deliveries.up.sql
  - backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql
  - backend/internal/database/migrations/000041_oauth_client_service_users.up.sql
  - backend/internal/database/migrations/000043_sla_record_rematch.up.sql
  - backend/internal/database/migrations/000046_ticket_followers.up.sql
  - backend/internal/database/migrations/000049_password_reset_tokens.up.sql
  - backend/internal/database/migrations/000050_api_keys_created_by.up.sql
  - backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql
  - backend/internal/database/migrations/000057_email_template_overrides.up.sql
  - backend/internal/database/migrations/000070_site_icon.up.sql
  - backend/internal/database/migrations/000075_audit_provenance.up.sql
  - backend/internal/database/migrations/000076_mcp_connections.up.sql
  - backend/internal/database/migrations/000078_secrets_at_rest.up.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/internal/database/migrations/000081_group_archive.up.sql
  - backend/internal/database/migrations/000087_idempotency_keys.up.sql
  - backend/internal/database/migrations/000041_oauth_client_service_users.down.sql
  - backend/queries/auth.sql
design_sections:
  - Data Model
migrations: ["000001", "000004", "000008", "000009", "000012", "000013", "000020", "000022", "000029", "000037", "000041", "000046", "000049", "000050", "000057", "000070", "000076", "000078", "000079", "000081", "000087"]
openapi_tags: []
aliases: [ERD, entity relationship diagram]
---
# Entity-relationship overview

How the 50 tables refer to each other: six diagrams, one per area, then every foreign key
with its `ON DELETE` action, then the references the schema does **not** enforce. Columns are
not shown here; each table's columns are in its group note (see [[moc-data-model]]).

**Spec:** `DESIGN.md`, section "Data Model" describes tickets in prose; it has no diagram.
The 62 foreign keys were read from the catalogue (`pg_constraint`) of a database built from all 88
up migrations at the pinned sha (000001 to 000090, with 000048 and 000086 absent) and cross-checked
against the migration that adds each one. Of the seven keys that `000079` adds, six carry the
name PostgreSQL gives an unnamed inline `REFERENCES`, and `guest_access_tokens_cc_fk` is named in
the migration. `000082` to `000090` add no foreign key: the one table they create,
`idempotency_keys` (`000087`), has none on purpose. (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:8)

## Scope

In: every foreign key (62), its columns, target, `ON DELETE` action and introducing
migration; tables that have no foreign key; logical references without a foreign key.
Out: columns, CHECKs and indexes ([[schema-conventions]] and the `data-*` notes); the order
of changes ([[migration-history]]).

## Concepts

- Solid line: a foreign key. Dotted line: a reference the application keeps but the schema
  does not enforce.
- `||` exactly one, `|o` zero or one, `o{` zero or more (Mermaid crow's foot notation). The
  parent is on the left.
- `CASCADE` deletes the child rows; `SET NULL` clears the column; `RESTRICT` and
  `NO ACTION` refuse the parent's delete while children exist.

## Data

| Table | Role here | Data note |
|---|---|---|
| all 50 | nodes of the diagrams | the group note named in [[moc-data-model]] |

## Diagrams

### Identity, sessions and credentials

```mermaid
erDiagram
    users |o--o{ sessions : "user_id CASCADE"
    users ||--o{ webauthn_credentials : "user_id CASCADE"
    users ||--o| password_reset_tokens : "user_id is PK, CASCADE"
    users ||--o{ api_keys : "user_id CASCADE"
    users |o--o{ api_keys : "created_by SET NULL"
    users ||--o| oauth_clients : "user_id unique, RESTRICT"
    pending_registrations {
        uuid id PK
    }
    spent_saml_handovers {
        bytea token_hash PK
    }
```

Groups [[data-identity-and-sessions]] and [[data-credentials]]. `pending_registrations` and
`spent_saml_handovers` have no foreign key. (src: backend/internal/database/migrations/000011_pending_registrations.up.sql:1) (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:14)

### MCP connections

```mermaid
erDiagram
    users ||--o{ oauth_grants : "user_id CASCADE"
    oauth_public_clients ||--o{ oauth_grants : "client_id CASCADE"
    oauth_public_clients ||--o{ oauth_authorization_requests : "client_id CASCADE"
    users |o--o{ oauth_authorization_requests : "user_id CASCADE"
    oauth_grants |o--o{ oauth_authorization_requests : "grant_id SET NULL"
    oauth_grants ||--o{ oauth_tokens : "grant_id CASCADE"
```

Group [[data-mcp-connections]]. Deleting a user or a registered client removes its
connections, pending requests and tokens in one statement. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:25)

### Catalogue, groups and what hangs off the catalogue

```mermaid
erDiagram
    categories ||--o{ types : "category_id CASCADE"
    types ||--o{ items : "type_id CASCADE"
    groups ||--o{ group_members : "group_id CASCADE"
    users ||--o{ group_members : "user_id CASCADE"
    groups ||--o{ group_scopes : "group_id CASCADE"
    categories ||--o{ group_scopes : "category_id CASCADE"
    types |o--o{ group_scopes : "type_id CASCADE + composite"
    categories |o--o{ canned_responses : "category_id CASCADE"
    types |o--o{ canned_responses : "type_id CASCADE + composite"
    categories |o--o{ sla_policies : "category_id CASCADE"
    categories |o..o{ custom_field_assignments : "scope_id when scope_type=category"
    types |o..o{ custom_field_assignments : "scope_id when scope_type=type"
    items |o..o{ custom_field_assignments : "scope_id when scope_type=item"
```

Group [[data-catalogue-and-groups]]; `canned_responses` is in [[data-instance-and-misc]],
`sla_policies` in [[data-sla]], `custom_field_assignments` in [[data-custom-fields]].
"Composite" is the `(category_id, type_id) -> types (category_id, id)` key of `000013`.
(src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14)

### A ticket and what it points at

```mermaid
erDiagram
    categories ||--o{ tickets : "category_id RESTRICT"
    types |o--o{ tickets : "type_id RESTRICT + composite"
    items |o--o{ tickets : "item_id RESTRICT"
    statuses ||--o{ tickets : "status_id RESTRICT"
    users |o--o{ tickets : "reporter_user_id SET NULL"
    users |o--o{ tickets : "assignee_user_id SET NULL"
    groups |o--o{ tickets : "assignee_group_id RESTRICT"
    tickets ||--o{ ticket_status_history : "ticket_id CASCADE"
    statuses |o--o{ ticket_status_history : "from_status_id NO ACTION"
    statuses ||--o{ ticket_status_history : "to_status_id NO ACTION"
    users |o--o{ ticket_status_history : "changed_by_user_id NO ACTION"
```

Group [[data-tickets]]. A ticket's classification and status can never be deleted from under
it. A group cannot be deleted while a ticket holds it: since `000081` `assignee_group_id` is
`RESTRICT`. Before `000081` the delete cleared the reference (`SET NULL`). A user cannot be
hard-deleted while they are the reporter of a ticket with no guest email: `reporter_user_id` is
`ON DELETE SET NULL`, but the reporter-or-guest CHECK refuses the cleared value, so the delete fails
(probed on a scratch database). The application soft-deletes users, so it never meets this.
Assignee user references clear normally.
(src: backend/internal/database/migrations/000001_init.up.sql:109) (src: backend/internal/database/migrations/000001_init.up.sql:121) (src: backend/internal/database/migrations/000001_init.up.sql:129) (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:1)

### What belongs to a ticket

```mermaid
erDiagram
    tickets ||--o{ ticket_replies : "ticket_id CASCADE"
    users |o--o{ ticket_replies : "author_id SET NULL"
    tickets ||--o{ ticket_links : "source_ticket_id CASCADE"
    tickets ||--o{ ticket_links : "target_ticket_id CASCADE"
    tickets ||--o{ ticket_followers : "ticket_id CASCADE"
    users ||--o{ ticket_followers : "user_id CASCADE"
    tickets ||--o{ ticket_tags : "ticket_id CASCADE"
    tags ||--o{ ticket_tags : "tag_id CASCADE"
    tickets ||--o{ attachments : "ticket_id CASCADE"
    tickets ||--o{ guest_access_tokens : "ticket_id CASCADE"
    tickets ||--o{ ticket_ccs : "ticket_id CASCADE"
    users |o--o{ ticket_ccs : "user_id CASCADE"
    users |o--o{ ticket_ccs : "added_by_user_id SET NULL"
    tickets ||--o{ ticket_cc_optouts : "ticket_id CASCADE"
    ticket_ccs |o--o{ ticket_replies : "cc_id SET NULL"
    ticket_ccs |o--o{ attachments : "cc_id SET NULL"
    ticket_ccs |o--o{ guest_access_tokens : "cc_id and ticket_id CASCADE"
    tickets ||--o{ ticket_custom_field_values : "ticket_id CASCADE"
    custom_field_defs ||--o{ ticket_custom_field_values : "field_def_id RESTRICT"
    custom_field_defs ||--o{ custom_field_assignments : "field_def_id CASCADE"
    tickets ||--o{ sla_records : "ticket_id CASCADE"
    sla_policies ||--o{ sla_records : "policy_id RESTRICT"
    attachments }o..o{ attachment_reputation : "sha256, no FK"
    idempotency_keys {
        uuid user_id PK
        text scope PK
        text key PK
    }
```

Groups [[data-tickets]], [[data-attachments]], [[data-custom-fields]], [[data-sla]];
`ticket_ccs`, `ticket_cc_optouts` and `idempotency_keys` (no foreign key) are in [[data-tickets]], and `guest_access_tokens` is in
[[data-instance-and-misc]]. The copy columns and keys are from `000079`. No query deletes a ticket, so the
`CASCADE` lines matter only for a hand-run delete. (src: backend/internal/database/migrations/000046_ticket_followers.up.sql:9)

### Notifications, audit and instance tables

```mermaid
erDiagram
    webhook_configs ||--o{ webhook_deliveries : "webhook_id CASCADE"
    api_keys |o..o{ webhook_configs : "api_key_id, deliberately no FK"
    users |o--o{ email_template_overrides : "updated_by SET NULL"
    users |o--o{ audit_log : "actor_id SET NULL"
    site_icon ||--o{ site_icon_files : "icon_id CASCADE"
    notification_outbox {
        uuid id PK
    }
    settings {
        text key PK
    }
    instance_secrets {
        text name PK
    }
    secret_key_check {
        boolean id PK
        text key_id
    }
    rate_limit_counters {
        text key PK
    }
    plugins {
        text id PK
    }
```

Groups [[data-notifications]], [[data-audit]], [[data-instance-and-misc]].
(src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:24) (src: backend/internal/database/migrations/000070_site_icon.up.sql:13)

## Every foreign key

62 foreign keys. "Since" is the migration that added the constraint.

| Child table | Columns | References | ON DELETE | Constraint | Since |
|---|---|---|---|---|---|
| `api_keys` | `created_by` | `users(id)` | SET NULL | `api_keys_created_by_fkey` | 000050 |
| `api_keys` | `user_id` | `users(id)` | CASCADE | `api_keys_user_id_fkey` | 000001 |
| `attachments` | `ticket_id` | `tickets(id)` | CASCADE | `attachments_ticket_id_fkey` | 000001 |
| `attachments` | `cc_id` | `ticket_ccs(id)` | SET NULL | `attachments_cc_id_fkey` | 000079 |
| `audit_log` | `actor_id` | `users(id)` | SET NULL | `audit_log_actor_id_fkey` | 000001 |
| `canned_responses` | `category_id, type_id` | `types(category_id, id)` | NO ACTION | `canned_responses_type_category_fk` | 000013 |
| `canned_responses` | `category_id` | `categories(id)` | CASCADE | `canned_responses_category_id_fkey` | 000012 |
| `canned_responses` | `type_id` | `types(id)` | CASCADE | `canned_responses_type_id_fkey` | 000012 |
| `custom_field_assignments` | `field_def_id` | `custom_field_defs(id)` | CASCADE | `custom_field_assignments_field_def_id_fkey` | 000009 |
| `email_template_overrides` | `updated_by` | `users(id)` | SET NULL | `email_template_overrides_updated_by_fkey` | 000057 |
| `group_members` | `group_id` | `groups(id)` | CASCADE | `group_members_group_id_fkey` | 000001 |
| `group_members` | `user_id` | `users(id)` | CASCADE | `group_members_user_id_fkey` | 000001 |
| `group_scopes` | `category_id, type_id` | `types(category_id, id)` | NO ACTION | `group_scopes_type_category_fk` | 000013 |
| `group_scopes` | `category_id` | `categories(id)` | CASCADE | `group_scopes_category_id_fkey` | 000001 |
| `group_scopes` | `group_id` | `groups(id)` | CASCADE | `group_scopes_group_id_fkey` | 000001 |
| `group_scopes` | `type_id` | `types(id)` | CASCADE | `group_scopes_type_id_fkey` | 000001 |
| `guest_access_tokens` | `ticket_id` | `tickets(id)` | CASCADE | `guest_access_tokens_ticket_id_fkey` | 000022 |
| `guest_access_tokens` | `cc_id, ticket_id` | `ticket_ccs(id, ticket_id)` | CASCADE | `guest_access_tokens_cc_fk` | 000079 |
| `items` | `type_id` | `types(id)` | CASCADE | `items_type_id_fkey` | 000001 |
| `oauth_authorization_requests` | `client_id` | `oauth_public_clients(id)` | CASCADE | `oauth_authorization_requests_client_id_fkey` | 000076 |
| `oauth_authorization_requests` | `grant_id` | `oauth_grants(id)` | SET NULL | `oauth_authorization_requests_grant_id_fkey` | 000076 |
| `oauth_authorization_requests` | `user_id` | `users(id)` | CASCADE | `oauth_authorization_requests_user_id_fkey` | 000076 |
| `oauth_clients` | `user_id` | `users(id)` | RESTRICT | `oauth_clients_user_id_fkey` | 000041 |
| `oauth_grants` | `client_id` | `oauth_public_clients(id)` | CASCADE | `oauth_grants_client_id_fkey` | 000076 |
| `oauth_grants` | `user_id` | `users(id)` | CASCADE | `oauth_grants_user_id_fkey` | 000076 |
| `oauth_tokens` | `grant_id` | `oauth_grants(id)` | CASCADE | `oauth_tokens_grant_id_fkey` | 000076 |
| `password_reset_tokens` | `user_id` | `users(id)` | CASCADE | `password_reset_tokens_user_id_fkey` | 000049 |
| `sessions` | `user_id` | `users(id)` | CASCADE | `sessions_user_id_fkey` | 000020 |
| `site_icon_files` | `icon_id` | `site_icon(id)` | CASCADE | `site_icon_files_icon_id_fkey` | 000070 |
| `sla_policies` | `category_id` | `categories(id)` | CASCADE | `sla_policies_category_id_fkey` | 000001 |
| `sla_records` | `policy_id` | `sla_policies(id)` | RESTRICT | `sla_records_policy_id_fkey` | 000001 |
| `sla_records` | `ticket_id` | `tickets(id)` | CASCADE | `sla_records_ticket_id_fkey` | 000001 |
| `ticket_cc_optouts` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_cc_optouts_ticket_id_fkey` | 000079 |
| `ticket_ccs` | `added_by_user_id` | `users(id)` | SET NULL | `ticket_ccs_added_by_user_id_fkey` | 000079 |
| `ticket_ccs` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_ccs_ticket_id_fkey` | 000079 |
| `ticket_ccs` | `user_id` | `users(id)` | CASCADE | `ticket_ccs_user_id_fkey` | 000079 |
| `ticket_custom_field_values` | `field_def_id` | `custom_field_defs(id)` | RESTRICT | `ticket_custom_field_values_field_def_id_fkey` | 000009 |
| `ticket_custom_field_values` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_custom_field_values_ticket_id_fkey` | 000009 |
| `ticket_followers` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_followers_ticket_id_fkey` | 000046 |
| `ticket_followers` | `user_id` | `users(id)` | CASCADE | `ticket_followers_user_id_fkey` | 000046 |
| `ticket_links` | `source_ticket_id` | `tickets(id)` | CASCADE | `ticket_links_source_ticket_id_fkey` | 000001 |
| `ticket_links` | `target_ticket_id` | `tickets(id)` | CASCADE | `ticket_links_target_ticket_id_fkey` | 000001 |
| `ticket_replies` | `author_id` | `users(id)` | SET NULL | `ticket_replies_author_id_fkey` | 000001 |
| `ticket_replies` | `cc_id` | `ticket_ccs(id)` | SET NULL | `ticket_replies_cc_id_fkey` | 000079 |
| `ticket_replies` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_replies_ticket_id_fkey` | 000001 |
| `ticket_status_history` | `changed_by_user_id` | `users(id)` | NO ACTION | `ticket_status_history_changed_by_user_id_fkey` | 000008 |
| `ticket_status_history` | `from_status_id` | `statuses(id)` | NO ACTION | `ticket_status_history_from_status_id_fkey` | 000008 |
| `ticket_status_history` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_status_history_ticket_id_fkey` | 000008 |
| `ticket_status_history` | `to_status_id` | `statuses(id)` | NO ACTION | `ticket_status_history_to_status_id_fkey` | 000008 |
| `ticket_tags` | `tag_id` | `tags(id)` | CASCADE | `ticket_tags_tag_id_fkey` | 000004 |
| `ticket_tags` | `ticket_id` | `tickets(id)` | CASCADE | `ticket_tags_ticket_id_fkey` | 000004 |
| `tickets` | `assignee_group_id` | `groups(id)` | RESTRICT (SET NULL before 000081) | `tickets_assignee_group_id_fkey` | 000001, 000081 |
| `tickets` | `assignee_user_id` | `users(id)` | SET NULL | `tickets_assignee_user_id_fkey` | 000001 |
| `tickets` | `category_id, type_id` | `types(category_id, id)` | NO ACTION | `tickets_type_category_fk` | 000013 |
| `tickets` | `category_id` | `categories(id)` | RESTRICT | `tickets_category_id_fkey` | 000001 |
| `tickets` | `item_id` | `items(id)` | RESTRICT | `tickets_item_id_fkey` | 000001 |
| `tickets` | `reporter_user_id` | `users(id)` | SET NULL | `tickets_reporter_user_id_fkey` | 000001 |
| `tickets` | `status_id` | `statuses(id)` | RESTRICT | `tickets_status_id_fkey` | 000001 |
| `tickets` | `type_id` | `types(id)` | RESTRICT | `tickets_type_id_fkey` | 000001 |
| `types` | `category_id` | `categories(id)` | CASCADE | `types_category_id_fkey` | 000001 |
| `webauthn_credentials` | `user_id` | `users(id)` | CASCADE | `webauthn_credentials_user_id_fkey` | 000029 |
| `webhook_deliveries` | `webhook_id` | `webhook_configs(id)` | CASCADE | `webhook_deliveries_webhook_id_fkey` | 000037 |

Tables with no foreign key of their own (some are referenced): `attachment_reputation`,
`categories`, `custom_field_defs`, `groups`, `instance_secrets`, `notification_outbox`,
`oauth_public_clients`, `pending_registrations`, `plugins`, `rate_limit_counters`,
`secret_key_check`, `settings`, `site_icon`, `spent_saml_handovers`, `statuses`, `tags`, `users`,
`webhook_configs`, and `idempotency_keys` (`000087`).

## Rules

1. `sla_records.ticket_id` was the primary key until `000043`; it is now a plain FK with a partial unique index so a ticket has at most one current record (`superseded_at IS NULL`) and any number of superseded ones. (src: backend/internal/database/migrations/000043_sla_record_rematch.up.sql:30)
2. `oauth_clients.user_id` is unique and `RESTRICT`: each OAuth client has its own service user, and the client row is deleted and its user soft-deleted in one statement (`DeleteOAuthClient`). (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:42) (src: backend/queries/auth.sql:135)
3. A category, type or item cannot be hard-deleted while a ticket references it (`RESTRICT`). Deleting a category cascades to its types, items, group scopes, canned responses and SLA policies, but the category delete is refused while an SLA record names one of its policies (rule 5), as `sla_records_policy_id_fkey` is `RESTRICT`. (src: backend/internal/database/migrations/000001_init.up.sql:38) (test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord)
4. A custom field definition cannot be deleted while any ticket holds a value for it (`RESTRICT`); its assignments cascade. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:25)
5. An SLA policy cannot be deleted while any record references it. (test: backend/internal/database/database_test.go#TestSLAStore_DeletePolicy_RefusesPolicyWithRecords)

## Edge cases

1. A user who changed a ticket's status cannot be hard-deleted (`ticket_status_history.changed_by_user_id` is `NO ACTION`); users are only soft-deleted, so the application never meets this, but the `down` of `000041` clears that column for service users before deleting them. (src: backend/internal/database/migrations/000041_oauth_client_service_users.down.sql:6)
2. Before 000081, deleting a group left its tickets unassigned from the group (`SET NULL`), which is why `000053` needed no group repair; from 000081 a group a ticket holds cannot be deleted (`RESTRICT`). (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql:25) (src: backend/internal/database/migrations/000081_group_archive.up.sql:9) (test: backend/internal/database/migration_000081_group_archive_test.go#TestMigration081_GroupsActiveAndRestrict)

## References the schema does not enforce

A rebuilder must keep these in the application (Go or SQL); the database accepts any value.

| Column | Points at | Why no FK |
|---|---|---|
| `audit_log.entity_id` | the row named by `entity_type` (ticket, user, setting...) | Polymorphic, and an entry must outlive what it describes |
| `audit_log.credential_id` | `api_keys.id`, `oauth_clients.id` or `oauth_grants.id` (the MCP connection), by `credential_kind` | Polymorphic; the credential may be gone |
| `custom_field_assignments.scope_id` | `categories`, `types` or `items`, by `scope_type` | Polymorphic; the delete statements in `categories.sql` (`DeleteCategory`, `DeleteType`, `DeleteItem`) remove the assignments in the same SQL statement as the node, and `000039` cleared old orphans |
| `webhook_configs.api_key_id` | `api_keys.id` | Deliberate: a deleted key must leave the id so the hook stays paused |
| `attachment_reputation.sha256` | `attachments.sha256` | A cache keyed by content hash, shared by every copy of a file |
| `tickets.item_id` vs `type_id` | the item's own `type_id` | Only the type-to-category pair has a composite FK |
| `pending_registrations.email` | a future `users.email` | No user exists until verification |
| `ticket_replies.cc_email`, `attachments.cc_email` | the address of the copy row named by `cc_id` | Kept when the copy row is removed, so the reply still shows who sent it; only the `cc_id` link is cleared (`000079`) |
| `ticket_cc_optouts.email` | a copy's address | Keyed by address, not account, so the opt-out survives the account's deletion (`000079`) |
| `notification_outbox.event`, `webhook_deliveries.event` | ids inside JSON | Event payloads, not relations |
| `sessions.account_epoch` | `users.session_epoch` | Compared by value: a session acts only while they match |
| `idempotency_keys.user_id`, `ticket_id`, `reply_id` | `users.id`, `tickets.id`, `ticket_replies.id` | Deliberate (`000087`): a key to `users` would take a share lock on the account row at insert, and with the last-administrator guards' `FOR UPDATE` on every administrator row that forms the lock cycle the transaction runner retries on, and a key to `tickets` could not be satisfied because the key is written before the ticket row. The rows live a day and the hourly sweep removes them, so nothing needs cascading |
| `settings.value` of some keys | status names, role names | Settings are key/value JSON |

(src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:24) (src: backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql:4) (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:8) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:27) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:49) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:8)

## Flows

Not applicable: this note describes structure.

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Not applicable.

## Events and audit

Not applicable.

## Security notes

`CASCADE` from `users` removes a person's sessions, passkeys, reset tokens, API keys,
connections, group memberships, ticket follower rows, copy rows (`ticket_ccs.user_id`) and pending authorization requests if a
row is ever hard-deleted; the application soft-deletes and ends those credentials explicitly
instead. A hard delete of a user is refused (by a CHECK, a `NO ACTION` key or a `RESTRICT` key, and no cascade) while the
user is the reporter of a ticket with no guest email (`ticket_reporter_or_guest`), has changed
a ticket's status (`ticket_status_history.changed_by_user_id` is `NO ACTION`), or is a service
user that still owns an OAuth client (`oauth_clients.user_id` is `RESTRICT`). See [[credential-lifecycle]].

## Tests that pin it

- `backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations`: FK violations surface as domain errors.
- `backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch`: the composite key.

## Rebuild checklist

- [x] Every foreign key with columns, target, ON DELETE and introducing migration
- [x] Diagrams match the foreign keys (generated from `pg_constraint`)
- [x] Unenforced references listed
- C1-C11: n/a for C2-C4, C6-C7 (structure only); the rest are met above.

## Open questions

> [!question] `ticket_status_history` FKs are `NO ACTION` while every other user reference on ticket data is `SET NULL`. Harmless while users are only soft-deleted; was it a deliberate choice?
