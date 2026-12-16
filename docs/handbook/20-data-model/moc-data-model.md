---
title: Data model
type: moc
area: data-model
status: draft
verified_at: 7a18811f2aaa8bf45d89f06aa33a0b9e4108cc9f
reviewed_by: ""
aliases: []
---
# Data model

Every table, column, index and constraint of the Go Help Desk schema, grouped by the feature
that owns them, with the migration history and the settings key catalogue. The schema at
migration `000090` has **50 tables**. Every table appears as an H2 in exactly one `data-*`
note; the assignment below is binding for the authors of those notes.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

Start with the three spine notes, then the group notes in any order.

- [[schema-conventions]]: Naming, uuid keys, timestamps, enumerations as CHECKs, archive and soft delete, JSONB and arrays, hashes, sqlc and how stores map to tables.
- [[erd-overview]]: Six relation diagrams by area, all 62 foreign keys with ON DELETE, and the references the schema does not enforce.
- [[migration-history]]: Migrations 000001-000090 in order (88 files) with their effect and down behaviour, the gaps at 000048 and 000086, the destructive ones, the runner and the test checksum guard.
- [[data-identity-and-sessions]]: People and how they sign in: `users`, `sessions`, `webauthn_credentials`, `pending_registrations`, `password_reset_tokens`, `spent_saml_handovers`.
- [[data-credentials]]: Machine credentials an administrator or user issues: `api_keys`, `oauth_clients`.
- [[data-mcp-connections]]: MCP connections (OAuth authorization code with PKCE): `oauth_public_clients`, `oauth_authorization_requests`, `oauth_grants`, `oauth_tokens`.
- [[data-catalogue-and-groups]]: The category/type/item tree and the groups that own parts of it: `categories`, `types`, `items`, `groups`, `group_members`, `group_scopes`.
- [[data-tickets]]: Tickets and everything kept per ticket: `tickets`, `ticket_replies`, `ticket_status_history`, `statuses`, `ticket_links`, `ticket_followers`, `tags`, `ticket_tags`, `ticket_ccs`, `ticket_cc_optouts`, `idempotency_keys`.
- [[data-custom-fields]]: Custom field definitions, where they apply, and their values: `custom_field_defs`, `custom_field_assignments`, `ticket_custom_field_values`.
- [[data-attachments]]: Uploaded files and the reputation cache: `attachments`, `attachment_reputation`.
- [[data-sla]]: SLA policies and per-ticket timers: `sla_policies`, `sla_records`.
- [[data-notifications]]: Outbound mail and webhooks: `notification_outbox`, `webhook_configs`, `webhook_deliveries`, `email_template_overrides`.
- [[data-audit]]: The audit trail: `audit_log`.
- [[data-instance-and-misc]]: Instance-wide tables and small per-feature tables: `settings`, `instance_secrets`, `site_icon`, `site_icon_files`, `rate_limit_counters`, `plugins`, `canned_responses`, `guest_access_tokens`, `secret_key_check`.
- [[settings-keys]]: Every key in the `settings` table: type, default, who may set it, which page, which chapter.
- [[search-and-indexes]]: Full-text search columns, the reply search index, filter indexes, and the map from sqlc query file to tables.
- [[email-case]]: Every address is stored lower case and unique ignoring case over every account; migration 000090, the live-twin refusal before the migrator, `server email-twins`, and every door that takes an address.

## Table-to-group assignment

50 tables, each in exactly one group note. Counts: identity and sessions 6, credentials 2,
MCP connections 4, catalogue and groups 6, tickets 11, custom fields 3, attachments 2, SLA 2,
notifications 4, audit 1, instance and misc 9. The H2 in the group note is the table name
exactly as written here.

| Table | Group note | What one row is | Created by |
|---|---|---|---|
| `api_keys` | data-credentials | A personal or issued API key, stored as a hash, with scopes and expiry | 000001 |
| `attachment_reputation` | data-attachments | One reputation provider's verdict for one file hash (cache) | 000024 |
| `attachments` | data-attachments | One uploaded file on a ticket, with scan results | 000001 |
| `audit_log` | data-audit | One audit entry: actor, entity, action, before/after, provenance | 000001 |
| `canned_responses` | data-instance-and-misc | A reusable reply text, global or scoped to a category or type | 000012 |
| `categories` | data-catalogue-and-groups | Top level of the CTI tree | 000001 |
| `custom_field_assignments` | data-custom-fields | A field attached at a category, type or item, with visibility flags | 000009 |
| `custom_field_defs` | data-custom-fields | A custom field's definition: name, type, options | 000009 |
| `email_template_overrides` | data-notifications | An administrator's edited wording for one email template | 000057 |
| `group_members` | data-catalogue-and-groups | A user's membership of a group | 000001 |
| `group_scopes` | data-catalogue-and-groups | A group's ownership of a category or one type in it | 000001 |
| `groups` | data-catalogue-and-groups | A staff group | 000001 |
| `guest_access_tokens` | data-instance-and-misc | A hashed link token giving a guest access to one ticket | 000022 |
| `idempotency_keys` | data-tickets | One remembered Idempotency-Key of one account for one route or tool, with the request hash and the ticket or reply it made | 000087 |
| `instance_secrets` | data-instance-and-misc | A generated per-instance secret (only `jwt_signing`) | 000036 |
| `items` | data-catalogue-and-groups | Third level of the CTI tree, under a type | 000001 |
| `notification_outbox` | data-notifications | One event waiting for, or failed at, one delivery channel | 000031 |
| `oauth_authorization_requests` | data-mcp-connections | A pending or error authorization request, its approval and code | 000076 |
| `oauth_clients` | data-credentials | A client-credentials OAuth client and its service user | 000001 |
| `oauth_grants` | data-mcp-connections | One MCP connection: a person's approval of one app | 000076 |
| `oauth_public_clients` | data-mcp-connections | An app that registered itself (RFC 7591), no secret | 000076 |
| `oauth_tokens` | data-mcp-connections | An access or refresh token of a connection, stored as a hash | 000076 |
| `password_reset_tokens` | data-identity-and-sessions | The one live password reset token of a user, hashed | 000049 |
| `pending_registrations` | data-identity-and-sessions | A self-service signup awaiting email verification | 000011 |
| `plugins` | data-instance-and-misc | A registered plugin (v2 stub; nothing runs in 1.x) | 000001 |
| `rate_limit_counters` | data-instance-and-misc | One rate-limit key's count in its current window | 000063 |
| `secret_key_check` | data-instance-and-misc | The one row that names the key the stored secrets are sealed under, with its canary | 000078 |
| `sessions` | data-identity-and-sessions | A server-side browser session | 000020 |
| `settings` | data-instance-and-misc | One setting: key and JSON value | 000001 |
| `site_icon` | data-instance-and-misc | The uploaded site icon's metadata (at most one row) | 000070 |
| `site_icon_files` | data-instance-and-misc | One generated icon file (PNG or ICO bytes) | 000070 |
| `sla_policies` | data-sla | Response and resolution targets for a priority and/or category | 000001 |
| `sla_records` | data-sla | A ticket's SLA timer under one policy, current or superseded | 000001 |
| `spent_saml_handovers` | data-identity-and-sessions | The hash of a SAML hand-over cookie already used (replay guard) | 000035 |
| `statuses` | data-tickets | A ticket status, system or custom | 000001 |
| `tags` | data-tickets | A tag name (soft-deleted, never removed) | 000004 |
| `ticket_cc_optouts` | data-tickets | An address that removed its own copy from a ticket | 000079 |
| `ticket_ccs` | data-tickets | An address copied on a ticket | 000079 |
| `ticket_custom_field_values` | data-custom-fields | One ticket's value for one custom field | 000009 |
| `ticket_followers` | data-tickets | A user following a ticket | 000046 |
| `ticket_links` | data-tickets | A typed link between two tickets, flagged when it is a follow-up | 000001 |
| `ticket_replies` | data-tickets | A reply or internal note on a ticket (append-only) | 000001 |
| `ticket_status_history` | data-tickets | One status change of a ticket | 000008 |
| `ticket_tags` | data-tickets | A tag on a ticket | 000004 |
| `tickets` | data-tickets | A ticket | 000001 |
| `types` | data-catalogue-and-groups | Second level of the CTI tree, under a category | 000001 |
| `users` | data-identity-and-sessions | A person or service user, any role | 000001 |
| `webauthn_credentials` | data-identity-and-sessions | A passkey registered to a user | 000029 |
| `webhook_configs` | data-notifications | A webhook target, its filters and last delivery | 000001 |
| `webhook_deliveries` | data-notifications | One delivery attempt record of one event to one webhook | 000037 |

Not tables of the application: `schema_migrations` (golang-migrate's version row) and, in test
databases only, `testutil_migration_checksums`. The sequence `ticket_seq` is described in
[[schema-conventions]] and owned by [[data-tickets]], which also has an H2 named `ticket_seq`. That H2 is a
sequence, not a table, and is not one of the 50.

Where a column of another group's table matters to a group, the group note links to the
owning note rather than repeating the H2; for example `data-mcp-connections` links
`users.session_epoch` and `sessions.account_epoch` to `data-identity-and-sessions`.
`search-and-indexes` describes search columns and indexes across groups but holds no table H2.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "Data Model"
- DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)"
- DESIGN.md, section "Ticket Search"
- Upgrade notes: `docs/upgrade-notes-1.3.0.md`, sections "Migrations" and "Rolling Back to 1.2.0"
