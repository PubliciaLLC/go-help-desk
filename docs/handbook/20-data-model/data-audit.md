---
title: "Data model: audit log"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: e9ac1582208350309efc3f4e4e926283bb2b7b6c
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql
  - backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql
  - backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql
  - backend/internal/database/migrations/000075_audit_provenance.up.sql
  - backend/internal/database/migrations/000090_email_lower_case.up.sql
  - backend/queries/audit.sql
  - backend/queries/audit_feed.sql
  - backend/internal/database/auditstore/**
  - backend/internal/domain/audit/audit.go
  - backend/internal/domain/audit/provenance.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/domain/ticket/cc_convert.go
  - backend/internal/domain/group/audit.go
  - backend/internal/domain/category/audit.go
  - backend/internal/domain/user/federation.go
  - backend/cmd/server/auditretention.go
design_sections:
  - "Admin-Wide Audit View"
  - "Ticket Classification (Remedy-style Cascading)"
migrations: ["000001", "000030", "000053", "000072", "000075", "000090"]
openapi_tags: []
aliases: [audit table, audit_log]
---
# Data model: audit log

This group holds one table, `audit_log`: the append-only record of who changed what, when, and
through which door and credential. The features that change state write their entries here, most
of them in the same transaction as the change; the writers that do not are named below. The
feature that reads the trail is the [[audit]] chapter; the retention sweep that deletes old rows
is described in that chapter and in the Rules below. The table was created by `000001` and gained
its provenance columns in `000075`. The schema is described in [[erd-overview]] and
[[schema-conventions]].

```mermaid
erDiagram
    users |o--o{ audit_log : "actor_id SET NULL"
    oauth_grants |o..o{ audit_log : "credential_id when kind oauth_token, no FK"
    api_keys |o..o{ audit_log : "credential_id when kind api_key, no FK"
    oauth_clients |o..o{ audit_log : "credential_id when kind oauth_client, no FK"
    audit_log {
        uuid id PK
        uuid actor_id
        text entity_type
        uuid entity_id
        text action
        jsonb before
        jsonb after
        timestamptz created_at
        text via
        text credential_kind
        uuid credential_id
    }
```

Caption: the one table in this group and the references it holds. Solid lines are foreign keys;
dotted lines are ids the schema does not enforce. The credential tables are in [[data-credentials]]
and [[data-mcp-connections]]. (src: backend/internal/database/migrations/000001_init.up.sql:215) (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:8)

## audit_log

One row is one audit entry: one change, or one attempt that the code chose to record, made by one
actor on one entity. Rows are never updated by the application, and they are deleted only by the
opt-in retention sweep (see Rules). (src: backend/queries/audit.sql:1)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key. The Go writers set it themselves with `uuid.New()`, and the store passes it as given. The three inline inserts in `categories.sql` call `gen_random_uuid()`; the three data-repair migrations (`000053`, `000072`, `000090`) take the default. | 000001 |
| `actor_id` | `uuid` | yes | none | foreign key to `users(id)`, `ON DELETE SET NULL` | 000001 |
| `entity_type` | `text` | no | none | no CHECK. Values are whatever the writer passes: for example `setting`, `oauth_grant`, `oauth_connections`, `secrets`, `ticket`, `user`. | 000001 |
| `entity_id` | `uuid` | no | none | no foreign key (it names a row of whatever `entity_type` says). An entity with no row gets a stand-in: a setting's entries use a UUID derived from the key, `uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:"+key))`; the at-rest `secrets` entries and the "every connection of every person" entry (`oauth_connections`) use the zero UUID. | 000001 |
| `action` | `text` | no | none | no CHECK. Action names are chosen by each writer. | 000001 |
| `before` | `jsonb` | yes | none | the state before the change, a JSON object. Written as NULL when the writer gives no map. | 000001 |
| `after` | `jsonb` | yes | none | the state after the change, a JSON object. Written as NULL when the writer gives no map. | 000001 |
| `created_at` | `timestamptz` | no | `now()` | The Go store always passes its own `time.Now()` and ignores the entry's `CreatedAt`. The inline inserts in `categories.sql` pass `clock_timestamp()`. Only the three data-repair migrations (`000053`, `000072`, `000090`) take the default. | 000001 |
| `via` | `text` | yes | none | CHECK `audit_log_via_check` (six doors, or NULL) | 000075 |
| `credential_kind` | `text` | yes | none | CHECK `audit_log_credential_kind_check` (three kinds, or NULL) | 000075 |
| `actor_role` | `text` | yes | none | CHECK `audit_log_actor_role_check` (admin, staff or user, or NULL). NULL when there is no actor, or the row was written before 000098; such a row is read from the snapshot (see *Role stamps*) | 000098 |
| `named_roles` | `jsonb` | yes | none | `{ "<user id>": "<role>" }` for each person the diff names under `assignee_user_id`, `follower_user_id` or `reporter_user_id`, with the role that person held when the entry was written. NULL when there are none, or the row was written before 000098 (then each person is read from the snapshot) | 000098 |
| `role_stamped` | `boolean` | no | `true` for a new row; `false` for a row that existed before 000098 | `true` for a row written after 000098, set by the insert trigger. `false` marks a row that has no stamp by design, and it is the only thing that tells such a row from a new one: the presence CHECK needs it. Readers do not use it; they call `audit_role_read` (see *Role stamps*). A writer may not set it to false | 000098 |
| `credential_id` | `uuid` | yes | none | no foreign key. For kind `api_key` it is `api_keys.id`; for `oauth_client` it is `oauth_clients.id`; for `oauth_token` it is `oauth_grants.id`, the MCP connection, never an `oauth_tokens` row. The migration comment says the same: "api_keys.id, oauth_clients.id, or the id of an MCP connection". | 000075 |

(src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/server/handler_admin_audit.go#settingEntityID) (src: backend/internal/database/atreststore/ops.go#recordVia) (src: backend/internal/middleware/credential.go#CredentialOf) (src: backend/internal/domain/connection/entries.go#clientRevokedEntry)

- **Primary key**: `audit_log_pkey` on `id`. (src: backend/internal/database/migrations/000001_init.up.sql:215)
- **Indexes** (five, besides the primary key):
  - `audit_log_entity_idx` on `(entity_type, entity_id)`, not unique, from 000001. It serves the per-entity feed. (src: backend/internal/database/migrations/000001_init.up.sql:226)
  - `audit_log_created_at_idx` on `(created_at)`, not unique, from 000030. It serves the date range of the admin view and the retention sweep. (src: backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql:10)
  - `audit_log_actor_id_idx` on `(actor_id)`, partial `WHERE actor_id IS NOT NULL`, from 000030. (src: backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql:11)
  - `audit_log_action_idx` on `(action)`, from 000030. (src: backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql:12)
  - `audit_log_credential_idx` on `(credential_id, created_at DESC)`, partial `WHERE credential_id IS NOT NULL`, from 000075. The migration builds it inside the same file, not concurrently. Every `credential_id` is NULL when it is built, so the index starts empty. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:30)
  - No index on `via`. The DESIGN text records that a rare door scans to the count cap. (spec: DESIGN.md, section "Admin-Wide Audit View")
- **Foreign keys**: `actor_id` references `users(id)`, `ON DELETE SET NULL` (constraint `audit_log_actor_id_fkey`). Deleting a user clears `actor_id` and keeps the entry. (src: backend/internal/database/migrations/000001_init.up.sql:217)
- **CHECK constraints**:
  - `audit_log_via_check`: `via IS NULL OR via IN ('web', 'api', 'mcp', 'guest', 'system', 'cli')`. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:14)
  - `audit_log_credential_kind_check`: `credential_kind IS NULL OR credential_kind IN ('api_key', 'oauth_client', 'oauth_token')`. A session is not a credential kind, so a session's entries leave both credential columns NULL. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:19)
  - `audit_log_credential_pair_check`: `(credential_kind IS NULL) = (credential_id IS NULL)`. The kind and the id are set together or not at all. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:21)
  - `audit_log_actor_role_check`: `actor_role IS NULL OR actor_role IN ('admin', 'staff', 'user')`.
  - `audit_log_actor_role_present`: `actor_id IS NULL OR actor_role IS NOT NULL OR NOT role_stamped`. An entry with an actor has its role stamp, unless it was written before 000098. These two are added NOT VALID, so they apply to every row written or changed and are not scanned against the older rows. An older row passes both anyway: its `actor_role` is NULL and its `role_stamped` is false.
  - The schema has no CHECK on `entity_type`, `action`, or the shape of `before` and `after`.
- **Triggers**: `audit_log_stamp_roles_trg`, `BEFORE INSERT`, which stamps `actor_role`, `named_roles` and `role_stamped` on each new row (see *Role stamps*). No other trigger.
- **Data-repair migrations that wrote to this table** (four):
  - `000053` inserts one `unassigned` entry for each open ticket (no `resolved_at`, no `closed_at`) whose assignee it cleared because the assignee's account was deleted. The entry has no actor and the entity type `ticket`. Its `before` holds the old `assignee_user_id`, and its `after` holds `assignee_user_id` set to null. (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql:35)
  - `000072` inserts one `api_keys_revoked` entry for each account whose keys it deleted (an account that is deleted, disabled or has the role `user`). The entry has entity type `user`, no actor, and `after` holding `keys_revoked` (the number of keys deleted) and `key_revocation_reason` (the value `upgrade`). Its `before` is NULL. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:26)
  - `000090` (addresses ignore case) inserts one `email_released` entry for each deleted account that shared an address with another row and so gave the address up. The entry has entity type `user`, no actor, a NULL `before`, and `after` holding `replaced_by_user_id` (the id of the row that kept the address, as text) and `email_release_reason` (the value `upgrade_case_twin`). It writes no entry for a row it only lower-cases. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:49)
  - `000093` (one SAML NameID per live account) inserts one `saml_subject_cleared` entry for each account whose NameID it cleared. The entry has entity type `user`, no actor, a NULL `before`, and `after` holding `replaced_by_user_id` (the account that kept the NameID) and `saml_subject_changed: true`.
  - None of the four migrations sets `via` or `credential_kind`, so their entries carry NULL provenance.
- **Queries**: `backend/queries/audit.sql` (`CreateAuditEntry`, `ListAuditByEntity`, `SearchAuditLog`, `SearchAuditLogText`, `CountAuditLog`, `DeleteAuditLogBatch`) and `backend/queries/audit_feed.sql` (`ListAuditByEntityActions`). Three more statements insert into `audit_log` directly, outside the audit store: the `INSERT ... SELECT` inside `DeleteCategory`, `DeleteType` and `DeleteItem` in `backend/queries/categories.sql` (lines 39, 86 and 131). Each writes one `custom_field_detached` entry per custom-field assignment it removes, with entity type `custom_field`, the assignment in `before` (with `node_deleted` true) and a NULL `after`. Its provenance (`via`, `credential_kind`, `credential_id`) is statement arguments that `categorystore` fills from the request context through `auditstore.ProvenanceFromContext`. The store is `backend/internal/database/auditstore` (`Store.Create`, `Store.Search`, `Store.ListByEntity`, `Store.ListByEntityActions`, `Store.DeleteOlderThan`). The domain interface is `backend/internal/domain/audit/audit.go#Store`. (src: backend/internal/database/auditstore/auditstore.go#ProvenanceFromContext)
- **Written in the change's own transaction**: these writers create the entry with `auditstore.New(q).Create` (or the `audit.Store` they are handed) on the transaction that makes the change. A failed audit write rolls the change back.
  - `ticket.Atomic`, the ticket runner (see [[adr-0003-atomic-takes-audit-store]]). (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)
  - `adminstore.Store.SetSAMLSPPair`. (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair)
  - `siteiconstore.Store.Replace`, `Store.Update` and `Store.Delete`, through `record`. (src: backend/internal/database/siteiconstore/siteiconstore.go#record)
  - `customfieldstore`'s `writeEntries`. (src: backend/internal/database/customfieldstore/customfieldstore.go#writeEntries)
  - `emailtemplatestore`'s `Store.update`. (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update)
  - `authstore`'s `writeEntry`, called by the OAuth client create, delete and secret rotation, and by the webhook create, update, delete and re-approval. (src: backend/internal/database/authstore/authstore.go#writeEntry)
  - `userstore`:
    - `lifecycleWrite` writes `api_keys_revoked` and `connections_revoked` when its steps deleted keys or connections. It serves the disable, soft delete, role change, factor clear, admin password set, owner password change, unlock and passkey removal paths. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)
    - `Store.SetDomainExemption` writes `user.domain_exemption_changed`. (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption)
    - `writeRoleChanged` writes `user.role_changed`. (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged)
    - In `factor_change.go`, `writeAudit` writes `sessions_revoked_by_owner`, `passkey_removed` and `mfa_replaced`. `disconnectApps` writes `connections_revoked` with reason `owner_factor_change` when at least one connection ends. (src: backend/internal/database/userstore/factor_change.go#writeAudit) (src: backend/internal/database/userstore/factor_change.go#disconnectApps)
  - `passwordresetstore`'s `Store.Redeem`, which writes `connections_revoked`. (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem)
  - The connection runner's `Runner.InTx`. (src: backend/internal/database/connectionstore/runner.go#Runner.InTx)
  - The group store's `writeAudit`. (src: backend/internal/database/groupstore/txn.go#writeAudit)
  - The category store's `activeChange` and `deletedEntry`. (src: backend/internal/database/categorystore/audit.go#activeChange) (src: backend/internal/database/categorystore/audit.go#deletedEntry)
  - The at-rest store's `recordVia`. (src: backend/internal/database/atreststore/ops.go#recordVia)
  - The `unlock` command, which writes `account_unlock` on the same transaction as the unlock. (src: backend/cmd/server/unlock.go#unlock)
  - The inline inserts in `categories.sql`, which are part of the delete statement itself.
- **Written apart from the change, best effort**: some writers record the entry after the change has committed. They log a failed write and keep the change. Examples, not a complete list:
  - `user.Service.writeAuditEntry` (see [[adr-0005-account-audit-best-effort]]). (src: backend/internal/domain/user/service.go#Service.writeAuditEntry)
  - `passwordreset.Service.writeAudit`. (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit)
  - The handlers' `Server.writeAudit`, used by the API key entries and the requester-mask change. (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit)
  - The `reset-factors` command's `mfa_reset` entry. (src: backend/cmd/server/resetfactors.go#resetFactors)
- **Used by**: [[audit]] (the admin view and the ticket feed), [[data-tickets]], [[data-credentials]], [[data-mcp-connections]], [[data-identity-and-sessions]], [[data-instance-and-misc]] (the settings and site-icon writes), [[branding-and-site-icon]], [[settings]], [[copy-recipients]].

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[email-case]] for how email addresses are stored and compared ignoring case.

## Role stamps (#888)

Each entry says which role its actor held when it was written, and which role each person its diff names held then. The masked views will read these through one rule, `audit_role_read(stamp, user_id)` (no caller reads them yet): the stamp when the row has one, else the role in `audit_role_snapshot` for that user, else NULL. A reader treats NULL as requester. For a WHERE over many rows, the same rule is a `LEFT JOIN audit_role_snapshot` with `coalesce(stamp, role)`, which measured 0.9 s against 4.7 s for the function on 2,000,000 rows; the function is for page output. The function is `PARALLEL SAFE`.

- **New rows** get their stamp from two `BEFORE INSERT` triggers, `audit_log_stamp_roles_trg` and `ticket_status_history_stamp_role_trg`, inside the writer's transaction. A new row has `role_stamped` true. The callers pass no role, with one exception: an administrator changing their own role acted as the role they held before the change, and `userstore.SetRoleUnlessLastAdmin` passes that value (owner decision Q3). That is the only role a Go caller sends. (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin)
- **Rows written before the upgrade are not backfilled.** Migration 000098 changes no row, and no background job stamps them. Their stamp stays NULL and `role_stamped` stays false.
- **The snapshot.** Migration 000098 creates `audit_role_snapshot`, a table of every account's role as the migration ran. It is kept permanently and never changed. A reader of an older row takes the actor's role, and the role of each person the row names, from it. So a role change made after the upgrade does not reach an older row: a requester made staff later still reads as `user` on what they did as a requester. A soft-deleted account keeps its snapshot row. An account that did not exist at the upgrade has no row, so an older entry that names it reads NULL.
- **The reading rule** is `audit_role_read(stamp TEXT, user_id UUID)`, a SQL function in migration 000098: `coalesce(stamp, (SELECT role FROM audit_role_snapshot WHERE id = user_id))`. An actor reads `audit_role_read(actor_role, actor_id)`. A named person reads `audit_role_read(named_roles ->> '<id>', '<id>')`, so a stamped entry uses its own stamp and an older one the snapshot. The function is the only reading rule; the views must call it, not read the columns.
- **A role change writes no audit row.** There is no trigger on `users`. The one thing a role change does to the trail is the `user.role_changed` entry it always wrote.
- **The CHECKs** `audit_log_actor_role_check` and `audit_log_actor_role_present` are NOT VALID, so the migration does not scan the table. The presence CHECK is `actor_id IS NULL OR actor_role IS NOT NULL OR NOT role_stamped`: a row written before 000098 has `role_stamped` false and passes, and a new row is filled from the start, so a writer that skips the trigger is still refused. `ticket_status_history` has the same pair of CHECKs on `changed_by_role` and its own `role_stamped`.
- **Down.** Drops the triggers, the four CHECKs, the three `audit_log` columns, `changed_by_role`, the `role_stamped` column of `ticket_status_history`, the function `audit_role_read` and the table `audit_role_snapshot`. It keeps four functions: `audit_named_user_ids`, `audit_named_roles`, `audit_log_stamp_roles` and `ticket_status_history_stamp_role`. Up replaces them.

Every UPDATE of `audit_log` is the foreign key's `SET NULL` when a user is hard-deleted (which clears `actor_id` and passes the CHECKs). No other query updates an entry (rule 10).

## audit_role_snapshot

Created by migration 000098. One row for each account, as the migration ran: the account's role then. It is never updated and never deleted, so a reader of an entry written before the upgrade can still name the role held at that time, including for a soft-deleted account. It has no foreign key to `users`.

| Column | Type | Null | Default | Notes | Added in |
|---|---|---|---|---|---|
| `id` | `uuid` | no | none | primary key; the account's id | 000098 |
| `role` | `text` | no | none | the role the account held when the migration ran | 000098 |

Nothing writes it after the migration. It is read only by `audit_role_read` (see *Role stamps*). Defined in `backend/internal/database/migrations/000098_audit_actor_role.up.sql`.

## Rules

Numbered so other notes can cite them. The first group is enforced by the database. The second is
enforced only by the application; the database accepts any row that satisfies its CHECKs.

### Enforced by the database

1. Every entry has an id, an entity type, an entity id, an action and a creation time. (src: backend/internal/database/migrations/000001_init.up.sql:215)
2. `via` is one of six doors or NULL, and `credential_kind` is one of three kinds or NULL. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:14) (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:19)
3. A credential kind and a credential id are both present or both absent. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:21)
4. Deleting a user keeps the user's entries and clears `actor_id`. (src: backend/internal/database/migrations/000001_init.up.sql:217)
5. No foreign key ties `entity_id` or `credential_id` to a table, so an entry outlives the row it names. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:11)

### Enforced only by the application

6. The store sets `created_at` from the Go clock when it writes an entry. (src: backend/internal/database/auditstore/auditstore.go#Store.Create)
7. A write with an empty `Via` takes the whole provenance carried by the request context, and the entry's own credential fields are not used. A write with no context provenance stores NULL for all three provenance columns. A write whose `Via` is set keeps its own door and credential, and the context is not read. Two kinds of writer set their own: the connection entries that the token and revoke endpoints write (`api`, kind `oauth_token`, the connection's id) and the at-rest entries (`cli`, or `system` for `secrets_sealed` at start). (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/domain/audit/provenance.go#ProvenanceFrom) (src: backend/internal/domain/connection/entries.go#codeReplayedEntry) (src: backend/internal/database/atreststore/ops.go#recordSealed) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext)
8. A door outside the six, or a credential kind outside the three, is stored as NULL rather than refused. The entry is kept, so the change it describes is not rolled back by a CHECK failure. An unknown kind takes its id with it. (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull)
9. A credential kind with a zero credential id is stored with no credential at all, and the door is kept. An id with no kind is also stored with no credential. (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext)
10. No query updates an `audit_log` row, apart from the foreign key's `SET NULL` on a hard delete of a user (*Role stamps*). The database does not stop an UPDATE or a DELETE from a role that has the privilege; append-only is a rule of the code. (src: backend/queries/audit.sql:1)
11. The only statement that deletes rows is `DeleteAuditLogBatch`. Its only caller is `Store.DeleteOlderThan`, and the only caller of that is the retention sweep. The sweep deletes entries created before a cutoff that it computes on the Go clock as `time.Now().AddDate(0, 0, -days)`. Apart from the sweep, only the down migration of `000001` removes rows, by dropping the table. (src: backend/queries/audit.sql:174) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (src: backend/cmd/server/auditretention.go#runAuditRetention)
12. Retention is off by default. An unset, zero, negative or unreadable `audit_retention_days` keeps every entry. "Unreadable" covers a read error and a value that is not a JSON integer. A value above 36,525 days is read as 36,525. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (src: backend/internal/domain/admin/settings.go#AuditRetentionMaxDays)
13. The sweep runs its first pass two minutes after start. After that it runs on a 24-hour ticker that starts with the server, so the later passes come 24 hours, 48 hours and so on after start. Each pass reads the current setting. A setting of zero or less is checked again in the sweep itself, so the sweep never deletes on such a value. (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/cmd/server/auditretention.go#auditRetentionFirstRun)
14. The sweep deletes in batches of 5,000 rows, oldest first, skipping rows another transaction has locked (`FOR UPDATE SKIP LOCKED` in a `MATERIALIZED` CTE). It stops at the first short batch. It also checks its context before each batch and stops when the context is cancelled. Each batch is its own statement, so the batches already done stay deleted. (src: backend/queries/audit.sql:174) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan)
15. The settings-type entries use `entity_type` `setting` and an `entity_id` derived from a key, so each such setting has a stable id without a row. The writers that do this are the requester-mask change (`audit_mask_requester_names`), security-setting changes (one id for all, `security_settings_changed`), the SAML service-provider pair (`saml_cert_pem`) and the site icon (`site_icon`). (src: backend/internal/server/handler_admin_audit.go#settingEntityID) (src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange)
16. The store ignores the error from encoding `before` and `after`: a map that cannot be encoded is stored as NULL, and the entry is still written. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/database/auditstore/auditstore.go#marshalMap)
17. Every scheduled job runs on a context stamped with the door `system`. So the entries a job writes through the context carry `via` `system` and no credential. The twelve jobs are the outbox worker, the update check, the reply index, the expired-session sweep, the guest-token sweep, the idempotency-key sweep, the SLA sweep, the auto-close sweep, the single sign-on metadata refresh (`RefreshSSO`: the SAML metadata refresh, and the OIDC provider retry while its provider is not loaded), the rate-limit counter sweep, the connection cleanup and the audit retention sweep. The guest-token sweep, the idempotency-key sweep and the metadata refresh are steps of one hourly goroutine; the expired-session sweep has its own, every 5 minutes. (src: backend/cmd/server/main.go#schedulerContext) (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot)

## Edge cases

1. A write with no provenance anywhere: `via`, `credential_kind` and `credential_id` are all NULL. (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_NoneIsNull)
2. A write whose context names an unknown door and a known credential: the door is NULL and the credential is kept. (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull)
3. A write whose credential kind is unknown: the kind and the id are both NULL, and the door is kept. (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull)
4. A write made from a detached context (cancelled or timed out) keeps its provenance. (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_DetachedWriteKeepsIt)
5. The retention setting is unset, zero or negative: every entry is kept. (test: backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays)
6. The retention setting is stored above 36,525: it is read as 36,525, so the cutoff cannot wrap into the future. (test: backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays)
7. A retention value stored as a JSON string fails to parse and reads as forever, so every entry is kept. A JSON null parses as 0 and also reads as forever. (src: backend/internal/domain/admin/service.go#Service.GetInt) (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays)

> [!question] No test pins this.

8. The first sweep runs after the first-run delay, not only on the daily tick. The delay is two minutes, a constant that the test does not read. (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker)
9. After the first pass the sweep keeps running on the ticker. (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_ThenKeepsSweepingOnTheTicker)
10. With retention off, the sweep never calls the purge. (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever)
11. A purge of a large backlog runs in batches and reports the total. (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_DeletesInBatchesAndReportsTheTotal)
12. A backlog that is a whole number of batches ends on an empty batch. (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_AWholeNumberOfBatches)
13. A cancelled purge stops between batches and reports the rows already deleted with the error. (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_StopsBetweenBatchesWhenCancelled)
14. A user's hard delete clears `actor_id` and keeps the row. (src: backend/internal/database/migrations/000001_init.up.sql:217) (test: backend/internal/database/service_account_migration_down_test.go#TestMigration000041_DownOnRealTables_CascadesMembershipsAndKeepsHistory)
15. A purge that fails after some batches logs a warning with the count so far, and also logs the success line when that count is above 0. (src: backend/cmd/server/auditretention.go#runAuditRetention)

> [!question] No test pins this.

## Flows

The retention sweep, from start-up to the batch loop.

```mermaid
sequenceDiagram
    participant Run as run (cmd/server/main.go)
    participant Sweep as runAuditRetention
    participant Admin as admin.Service
    participant Store as auditstore.Store
    participant DB as audit_log
    Run->>Sweep: start goroutine on the scheduler context (first pass after 2 minutes, then on a 24-hour ticker from start)
    Sweep->>Admin: AuditRetentionDays
    alt 0 or less, or unreadable
        Admin-->>Sweep: 0 (forever)
        Sweep-->>Sweep: return, nothing deleted
    else N days
        Admin-->>Sweep: N (capped at 36525)
        Sweep->>Store: DeleteOlderThan(now minus N days)
        loop until a batch is short or the context is cancelled
            Store->>DB: DELETE up to 5000 oldest rows older than cutoff (SKIP LOCKED)
            DB-->>Store: rows removed
        end
        Store-->>Sweep: total removed (and the error, if any)
        Sweep-->>Run: log a warning on an error; log "purged expired audit entries" when the total is above 0
    end
```

Caption: the retention sweep. Each batch is its own statement, so a long purge commits as it goes.
(src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (src: backend/queries/audit.sql:174)

## Interfaces

### REST

Not applicable to this group. The admin view (`listAdminAudit`) and the ticket feed (`listTicketAudit`) are in the [[audit]] chapter. (src: docs/api/openapi.yaml#listAdminAudit)

### MCP tools

Not applicable.

### UI

Not applicable. The retention field is on the admin settings page; see [[settings]].

## Configuration

- `audit_retention_days` (setting, integer, default unset meaning forever; no migration seeds it). Zero or less keeps every entry; the upper bound is 36,525 days. The sweep reads it on every pass, so a change takes effect without a restart. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays)
  - **Who may write it.** It is written only by `PATCH /api/v1/admin/settings`. No MCP tool and no command writes it. A machine credential is refused before the step-up check, and the answer depends on the credential:
    - an OAuth client gets `403 forbidden` from the administrator role check of the admin router, because a service account is never an administrator;
    - a staff member's API key, whatever its scopes, gets `403 forbidden` from the same administrator role check, and so does an administrator's key that survived its owner's demotion to staff. A demotion deletes every key that holds a scope outside the new role's ceiling (`settings:write` is in no ceiling), and every key on a demotion to `user`; a deleted key gets `401 unauthorized`;
    - an administrator's API key without `settings:write` gets `403 insufficient_scope`;
    - an administrator's API key with `settings:write` gets `403 session_required`, from `DenyMachineCredentials` on the route and again from the handler;
    - an MCP connection token gets `401 unauthorized`, as on every REST route.

    (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/queries/users.sql:507) (src: backend/internal/domain/auth/scope.go#KeyCeiling) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAuditSettings_RefusedToAMachineCredential) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey)
  - **Step-up.** It is a step-up setting: a session must have proved itself in the last 15 minutes (`auth.RecentAuthWindow`), or the whole body is refused with `403 reauth_required`. Unknown and read-only keys are answered first. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)
  - **Values refused.** A null value is `400 bad_request` ("invalid input: audit_retention_days must not be null"). A value that is not an integer, such as a string or `90.5`, is `400 bad_request` ("invalid input: audit_retention_days has the wrong type"). A value above 36,525 is `400 bad_request` ("audit retention must be at most 36525 days (about a century); 0 or less keeps entries forever"). Zero, negative values and 36,525 itself are accepted. (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting) (src: backend/internal/server/handler_admin_settings.go#refuseNullSetting) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAuditSettings_Validation)

  (spec: DESIGN.md, section "Admin-Wide Audit View")
- The sweep's timing is fixed in code: first pass after two minutes, then every 24 hours, and 5,000 rows per statement. (src: backend/cmd/server/auditretention.go#auditRetentionEvery) (src: backend/internal/database/auditstore/auditstore.go#purgeBatchSize)

See [[settings-keys]] for the key's catalogue entry.

## Events and audit

This table is the audit trail, so it does not audit itself. The sweep writes these log lines:

- When retention is on at boot, one info line at start: `audit log retention is on: entries older than the window are deleted daily`, with `retention_days` and `first_sweep_after`. Nothing is logged when retention is off. (src: backend/cmd/server/auditretention.go#emitAuditRetentionLog) (test: backend/cmd/server/auditretention_test.go#TestAuditRetentionStartupLog)
- When a pass deletes rows: `purged expired audit entries`, with the count and the retention days.
- When a purge fails: the warning `purging expired audit entries failed`, with the count so far. (src: backend/cmd/server/auditretention.go#runAuditRetention)

Entries written by migrations (`unassigned` by `000053`, `api_keys_revoked` by `000072`, `email_released` by `000090`, `saml_subject_cleared` by `000093`) are described under the table above.

The 1.3.0 copy, account, group and category work writes the entries below. Except the link, relink, prompt and binding-clear entries (best effort, as the bullet says), each is written in the same transaction as its change, through the audit store the change was handed.

- **Copy recipients** ([[copy-recipients]]), on entity type `ticket`, with the ticket as `entity_id`. `Service.auditCC` writes the copy entries, except `cc_linked`, which the conversion writes directly. None of them holds a copy recipient's address: the values are ids and fixed values. (src: backend/internal/domain/ticket/cc_service.go#Service.auditCC) (src: backend/internal/domain/ticket/cc_service.go#ccAuditFields) (test: backend/internal/domain/ticket/cc_service_test.go#TestAudit_CCFieldsHoldNoAddress) (spec: DESIGN.md, section "Ticket CC recipients")
  - The actor is the acting account. It is NULL when the actor has no account, such as a copy acting through its own link.
  - `cc_added` when a copy row is added (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCAdded). Its `before` is NULL. Its `after` holds the row's fields: `cc_id`, `cc_added_by`, `cc_can_reply` and `cc_staff_grant`; also `cc_access` when the tier can be named, `cc_user_id` for a linked row, and `cc_user_role` and `cc_outside_scope` when the row's own account is known.
  - `cc_removed` when a copy row is removed (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCRemoved). Its `before` holds the same fields. Its `after` carries `cc_removed_by`, one of `staff`, `requester` or `copy`.
  - `cc_access_changed` when a staff write changes an existing copy's tier or can-reply (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCAccessChanged). Its `before` and `after` hold `cc_id`, `cc_can_reply`, `cc_staff_grant` and `cc_access`. A re-add that changes nothing writes none.
  - `cc_linked` is written once for each email-only copy row that converts when an account proves the address (src: backend/internal/domain/ticket/cc_convert.go#AuditActionCCLinked).
    - Its actor is the account that proved the address, and its `entity_id` is that row's ticket.
    - Its `after` holds `cc_id`, `cc_user_id`, `merged` and `cc_linked_via` (`signup`, `password_reset`, `oidc` or `saml`). `merged` is true when the row was deleted: it was the requester's own row, or the account already had a copy row on the ticket.
    - When the account may not convert, no row converts and no entry is written. The account must be live, not a service account, have the role `user`, hold the address now, and have an address on the allowed domains when those are set. (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs) (src: backend/internal/domain/ticket/cc_convert.go#convertCC)
- **Role change**, on entity type `user`: `user.role_changed`, written only when the role really changes. `before` holds `role`. `after` holds `role`, `cc_grants_widened` and `cc_grants_narrowed`: the number of the account's copy rows with a staff grant that changed tier with it. A move across the staff line counts them; a move between staff and administrator counts none. (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_CountsWidenedAndNarrowed) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_SameRoleWritesNoEntry)
- **Accounts, single sign-on and the domain exemption**, on entity type `user`. Each entry holds flags and ids only: neither the subject nor the address is written.
  - `user.domain_exemption_changed` when an administrator sets or ends another administrator's exemption from the allowed-domain list. The actor is the administrator who asked. `before` holds `domain_exempt` as it was and `after` holds the new value. The store writes it in the same transaction as the flag. A request for the value the account already holds writes nothing. (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption)
  - `user.role_changed` carries `domain_exempt` as well when the change dropped an exemption (a demotion clears it): `before.domain_exempt` is true and `after.domain_exempt` is false, so a demotion needs no second entry. (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged)
  - `saml_linked` or `oidc_linked`, and `saml_relinked` or `oidc_relinked` when the account's subject was replaced: the actor is the account that signed in, and `after` holds `saml_subject_changed` or `oidc_subject_changed` as true. (src: backend/internal/domain/user/federation.go#Service.writeLinkAudit)
  - `saml_relinked` with `after` holding `saml_subject_changed` and `local_proof` (both true) when a SAML-bound administrator who has a password confirmed a new NameID with that password. (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink)
  - `saml_relink_prompted` when such an administrator was asked to confirm: no actor, and an empty `after`. (src: backend/internal/domain/user/federation.go#Service.writeRelinkPromptAudit)
  - `sso_binding_cleared` when an administrator clears an account's SAML and OIDC subjects: the actor is that administrator, and `after` holds `saml_subject_changed` and `oidc_subject_changed` only for the providers that were bound. Nothing is written when neither was bound. (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding)
  - `sso_links_kept` and `sso_links_cleared` (entity type `setting`, `after` `auth` and `count`) when an administrator moves a renamed provider's links or clears an earlier provider's; clearing also writes `sso_binding_cleared` on each account, all in the transaction of the change. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
  - The link, relink, prompt and binding-clear entries are written apart from the change, best effort ([[adr-0005-account-audit-best-effort]]), through `user.Service.writeAuditEntry`. `audit.Redact` shows the keys `domain_exempt`, `oidc_subject_changed`, `local_proof` and `email_release_reason` (the allow-list is spelled without separators and matched ignoring case and separators), and they are in the searchable spellings. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/audit/search.go#searchSpellings) (test: backend/internal/domain/audit/audit_role_changed_test.go#TestDomainExemption_KeyIsShown) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_LocalProofIsShown)
- **Groups**, on entity type `group`:
  - `group_archived` or `group_restored` when the active flag changes, with `group_name` and `active` in both `before` and `after`;
  - `group_deleted` on a delete, with `group_name` and `active` in `before` and a NULL `after`.

  An update that does not change the active flag writes no entry. (src: backend/internal/domain/group/audit.go#ActiveChangeEntry) (src: backend/internal/domain/group/audit.go#DeletedEntry) (src: backend/internal/database/groupstore/groupstore.go#Store.Update) (src: backend/internal/database/groupstore/groupstore.go#Store.Delete) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_WritesOneEntryOnATransition) (test: backend/internal/domain/group/audit_test.go#TestGroupActiveChangeEntry) (test: backend/internal/domain/group/audit_test.go#TestGroupDeletedEntry)
- **Categories, types and items**, on the entity type of the node (`category`, `type` or `item`):
  - `<entity>_archived` or `<entity>_restored` when the active flag changes, such as `category_archived`, with `cti_path` and `active` in both `before` and `after`;
  - `<entity>_deleted` on a delete, with `cti_path` and `active` in `before`.

  A rename alone writes no entry, and neither does archiving a node that is already archived. (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) (src: backend/internal/domain/category/audit.go#DeletedEntry) (src: backend/internal/database/categorystore/audit.go#activeChange) (test: backend/internal/domain/category/audit_test.go#TestActiveChangeEntry) (test: backend/internal/domain/category/audit_test.go#TestDeletedEntry)

## Security notes

- The table has no row-level protection. A database role with UPDATE or DELETE can change or remove entries, and nothing in the schema would show it. The append-only property is the application's rule (Rule 10).
- Shortening `audit_retention_days` destroys evidence. It is therefore step-up, not session-only. (src: backend/internal/domain/admin/settings.go#settingPolicy) (spec: DESIGN.md, section "Admin-Wide Audit View")
- `via` and `credential_kind` say how a write arrived. They do not say that it was authorised. A change by an API key shows the key's id and nothing else about the key. (src: backend/internal/database/auditstore/auditstore.go#Store.Create)
- The `before` and `after` JSON can contain values that the views hide. The redaction happens when the entry is read, not when it is stored: the admin audit handler and the ticket audit handler both pass each diff they send through `audit.Redact` (src: backend/internal/domain/audit/audit.go#Redact) (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (test: backend/internal/domain/audit/audit_factor_change_test.go#TestRedact_FactorChangeKeysAreShown) (spec: DESIGN.md, section "Admin-Wide Audit View")
- The `account_unlock` and `mfa_reset` entries from the commands store the operating-system user and host name in `after`. (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/resetfactors.go#resetFactors)

## Tests that pin it

- `backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_ConstantsMatchTheMigration`: the Go door and kind lists equal the CHECK lists in `000075`.
- `backend/internal/database/migration_000098_audit_actor_role_test.go#TestMigration098_AddsOnlyAndStampsNothing`, `#TestMigration098_PresenceCheckCatchesAMissingStamp`: what 000098 adds, that it stamps no existing row, and that the CHECKs refuse a new row with no stamp on both tables.
- `backend/internal/database/migration_000098_read_test.go#TestReadRule_OldRowsReadTheSnapshot`, `#TestReadRule_PromotedRequesterStaysUser`, `#TestReadRule_SoftDeletedAccountKeepsItsRole`, `#TestReadRule_NamedPeople`: the reading rule `audit_role_read` on a database upgraded from 97 (stamp first, then snapshot; promoted requester stays `user`; soft-deleted account; named people).
- `backend/internal/database/migration_000075_audit_provenance_test.go#TestMigration075_AuditProvenance`: the migration's columns, CHECKs and index.
- `backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext`: the store takes provenance from the context, drops a kind with no id, and keeps an entry's own door.
- `backend/internal/database/auditstore/purge_test.go#TestDeleteAuditLogBatch_NeverDeletesMoreThanItsLimit`: one batch never exceeds its limit.
- `backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays`: the retention reader.
- `backend/internal/server/handler_admin_audit_hardening_test.go#TestAuditSettings_Validation`: the values the settings endpoint refuses and accepts.
- `backend/internal/domain/audit/audit_factor_change_test.go#TestRedact_FactorChangeKeysAreShown`: the factor-change keys (counts, scope and flags) are shown by `Redact`.
- `backend/internal/domain/audit/audit_factor_change_test.go#TestSearchableKeys_FactorChangeKeys`: the same keys are in the searchable spellings.

## Rebuild checklist

- [x] `audit_log` is an H2 in this note
- [x] Every column: type, null, default, constraint, introducing migration
- [x] Every index, the foreign key with ON DELETE, and all three CHECKs listed
- [x] Data-repair writes (`000053`, `000072`, `000090`) explained
- [x] Query file and store package named
- [x] The in-transaction writers and the best-effort writers told apart
- [x] Feature chapters that use the table linked
- [x] Diagram matches the foreign keys
- [x] The append-only rule and the one deletion path are stated as application rules
- [x] The retention defaults (forever, cap 36,525, first pass after two minutes, 24-hour ticker, batches of 5,000) and the write-side refusals are stated

## Open questions

None open. The meaning of `credential_id` for kind `oauth_token` (the connection, `oauth_grants.id`) is settled in the code and the migration comment, and is stated in the column table.
