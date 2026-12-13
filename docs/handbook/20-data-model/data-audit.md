---
title: "Data model: audit log"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql
  - backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql
  - backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql
  - backend/internal/database/migrations/000075_audit_provenance.up.sql
  - backend/queries/audit.sql
  - backend/queries/audit_feed.sql
  - backend/internal/database/auditstore/**
  - backend/internal/domain/audit/**
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/domain/ticket/cc_convert.go
  - backend/internal/domain/group/audit.go
  - backend/internal/domain/category/audit.go
  - backend/cmd/server/auditretention.go
design_sections:
  - "Admin-Wide Audit View"
  - "Ticket Classification (Remedy-style Cascading)"
migrations: ["000001", "000030", "000053", "000072", "000075"]
openapi_tags: []
aliases: [audit table, audit_log]
---
# Data model: audit log

This group holds one table, `audit_log`: the append-only record of who changed what, when, and
through which door and credential. Every feature that changes state writes its entries here,
usually in the same transaction as the change. The feature that reads the trail is the
[[audit]] chapter; the retention sweep that deletes old rows is described in that chapter and
in the Rules below. The table was created by `000001` and gained its provenance columns in
`000075`. The schema is described in [[erd-overview]] and [[schema-conventions]].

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
| `id` | `uuid` | no | `gen_random_uuid()` | primary key. The Go writers set it themselves with `uuid.New()`. | 000001 |
| `actor_id` | `uuid` | yes | none | foreign key to `users(id)`, `ON DELETE SET NULL` | 000001 |
| `entity_type` | `text` | no | none | no CHECK. Values are whatever the writer passes: for example `setting`, `oauth_grant`, `ticket`, `user`. | 000001 |
| `entity_id` | `uuid` | no | none | no foreign key (it names a row of whatever `entity_type` says). A setting has no row id: its entries use a UUID derived from the key, `uuid.NewSHA1(uuid.NameSpaceOID, "setting:"+key)`. | 000001 |
| `action` | `text` | no | none | no CHECK. Action names are chosen by each writer. | 000001 |
| `before` | `jsonb` | yes | none | the state before the change, a JSON object. Written as NULL when the writer gives no map. | 000001 |
| `after` | `jsonb` | yes | none | the state after the change, a JSON object. Written as NULL when the writer gives no map. | 000001 |
| `created_at` | `timestamptz` | no | `now()` | The Go store always passes its own time (`time.Now()`), so the default applies only to raw SQL inserts. | 000001 |
| `via` | `text` | yes | none | CHECK `audit_log_via_check` (six doors, or NULL) | 000075 |
| `credential_kind` | `text` | yes | none | CHECK `audit_log_credential_kind_check` (three kinds, or NULL) | 000075 |
| `credential_id` | `uuid` | yes | none | no foreign key. For kind `api_key` it is `api_keys.id`; for `oauth_client` it is `oauth_clients.id`; for `oauth_token` it is `oauth_grants.id` (the MCP connection). See Open questions. | 000075 |

- **Primary key**: `audit_log_pkey` on `id`. (src: backend/internal/database/migrations/000001_init.up.sql:215)
- **Indexes**:
  - `audit_log_entity_idx` on `(entity_type, entity_id)`, not unique, from 000001. It serves the per-entity feed. (src: backend/internal/database/migrations/000001_init.up.sql:226)
  - `audit_log_created_at_idx` on `(created_at)`, not unique, from 000030. It serves the date range of the admin view and the retention sweep. (src: backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql:10)
  - `audit_log_actor_id_idx` on `(actor_id)`, partial `WHERE actor_id IS NOT NULL`, from 000030. (src: backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql:11)
  - `audit_log_action_idx` on `(action)`, from 000030. (src: backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql:12)
  - `audit_log_credential_idx` on `(credential_id, created_at DESC)`, partial `WHERE credential_id IS NOT NULL`, from 000075. The migration builds it inside the same file, not concurrently. Every `credential_id` is NULL when it is built, so the index starts empty. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:30)
  - No index on `via`. The DESIGN text records that a rare door scans to the count cap. (spec: DESIGN.md, section "Admin-Wide Audit View")
- **Foreign keys**: `actor_id` references `users(id)`, `ON DELETE SET NULL` (constraint `audit_log_actor_id_fkey`). Deleting a user clears `actor_id` and keeps the entry. (src: backend/internal/database/migrations/000001_init.up.sql:217)
- **CHECK constraints**:
  - `audit_log_via_check`: `via IS NULL OR via IN ('web', 'api', 'mcp', 'guest', 'system', 'cli')`. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:14)
  - `audit_log_credential_kind_check`: `credential_kind IS NULL OR credential_kind IN ('api_key', 'oauth_client', 'oauth_token')`. A session is not a credential kind, so a session's entries leave both columns NULL. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:19)
  - `audit_log_credential_pair_check`: `(credential_kind IS NULL) = (credential_id IS NULL)`. The kind and the id are set together or not at all. (src: backend/internal/database/migrations/000075_audit_provenance.up.sql:21)
  - The schema has no CHECK on `entity_type`, `action`, or the shape of `before` and `after`.
- **Triggers**: None.
- **Data-repair migrations that wrote to this table**:
  - `000053` inserts one `unassigned` entry for each open ticket whose assignee it cleared. The entry has no actor and the entity type `ticket`. Its `before` holds the old `assignee_user_id`, and its `after` holds `assignee_user_id` set to null. (src: backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql:35)
  - `000072` inserts one `api_keys_revoked` entry for each account whose keys it deleted. The entry has entity type `user`, no actor, and `after` holding `keys_revoked` (the number of keys deleted) and `key_revocation_reason` (the value `upgrade`). Its `before` is NULL. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:26)
  - Neither migration sets `via` or `credential_kind`, so both entries carry NULL provenance.
- **Queries**: `backend/queries/audit.sql` (`CreateAuditEntry`, `ListAuditByEntity`, `SearchAuditLog`, `SearchAuditLogText`, `CountAuditLog`, `DeleteAuditLogBatch`) and `backend/queries/audit_feed.sql` (`ListAuditByEntityActions`). Three more statements insert into `audit_log` directly, outside the audit store: the `INSERT ... SELECT` inside `DeleteCategory`, `DeleteType` and `DeleteItem` in `backend/queries/categories.sql` (lines 39, 86 and 131). Each writes one `custom_field_detached` entry per custom-field assignment it removes, with entity type `custom_field`. Its provenance (`via`, `credential_kind`, `credential_id`) is statement arguments that `categorystore` fills from the request context. The store is `backend/internal/database/auditstore` (`Store.Create`, `Store.Search`, `Store.ListByEntity`, `Store.DeleteOlderThan`). The domain interface is `backend/internal/domain/audit/audit.go#Store`.
- **Written by other stores in the same transaction**: the stores that take an audit store and write their entries through `auditstore.New(q).Create` (or the `audit.Store` they are handed) inside the change's own transaction. They are `ticket.Atomic` (the ticket runner, see [[adr-0003-atomic-takes-audit-store]]); `adminstore.Store.SetSAMLSPPair` (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair); `siteiconstore.Store.Replace`, `Store.Update` and `Store.Delete` (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Replace); `customfieldstore`'s `writeEntries` (src: backend/internal/database/customfieldstore/customfieldstore.go#writeEntries); `emailtemplatestore`'s `Store.update` (src: backend/internal/database/emailtemplatestore/emailtemplatestore.go#Store.update); `authstore`'s `writeEntry` and the OAuth client methods (src: backend/internal/database/authstore/authstore.go#writeEntry); `userstore`, which writes in `userstore.go` (`Store.SetPasswordHash` writes the connection revoke entry when the owner ticks the apps box) and in `factor_change.go` (`writeAudit` writes `sessions_revoked_by_owner`, `passkey_removed` and `mfa_replaced`; `disconnectApps` writes `connections_revoked` with reason `owner_factor_change` when at least one connection ends) (src: backend/internal/database/userstore/factor_change.go#disconnectApps); `passwordresetstore`'s `Store.Redeem`, which writes `connections_revoked` (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem); the connection runner's `Runner.InTx` (src: backend/internal/database/connectionstore/runner.go#Runner.InTx); the group store's `writeAudit` (src: backend/internal/database/groupstore/txn.go#writeAudit); the category store's `activeChange` (src: backend/internal/database/categorystore/audit.go#activeChange); and the at-rest store's `recordVia` (src: backend/internal/database/atreststore/ops.go#recordVia). The inline inserts in `categories.sql` and the `CreateAuditEntry` query listed above also write in the change's transaction. A failed audit write rolls back the change it describes.
- **Used by**: [[audit]] (the admin view and the ticket feed), [[data-tickets]], [[data-credentials]], [[data-mcp-connections]], [[data-identity-and-sessions]], [[data-instance-and-misc]] (the settings and site-icon writes), [[branding-and-site-icon]], [[settings]].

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
7. A write with an empty `Via` takes the provenance carried by the request context. A write with no context provenance stores NULL for all three provenance columns. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/domain/audit/provenance.go#ProvenanceFrom)
8. A door outside the six, or a credential kind outside the three, is stored as NULL rather than refused. The entry is kept, so the change it describes is not rolled back by a CHECK failure. (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns)
9. A credential kind with a zero credential id is stored with no credential at all, and the door is kept. (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns)
10. No query updates an `audit_log` row. The database does not stop an UPDATE or a DELETE from a role that has the privilege; append-only is a rule of the code. (src: backend/queries/audit.sql:1)
11. The only code path that deletes rows is the retention sweep, which deletes entries created before `now() - audit_retention_days`. (src: backend/queries/audit.sql:174) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan)
12. Retention is off by default. An unset, zero, negative or unreadable `audit_retention_days` keeps every entry. A value above 36,525 days is read as 36,525. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (src: backend/internal/domain/admin/settings.go#AuditRetentionMaxDays)
13. The sweep runs its first pass two minutes after start and then every 24 hours. Each pass reads the current setting. (src: backend/cmd/server/auditretention.go#runAuditRetention)
14. The sweep deletes in batches of 5,000 rows, oldest first, skipping rows another transaction has locked. It stops at the first short batch and between batches when its context is cancelled. (src: backend/queries/audit.sql:174) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan)
15. A setting's entries use `entity_type` `setting` and an `entity_id` derived from the key, so every setting has a stable id without a row. (src: backend/internal/server/handler_admin_audit.go#settingEntityID)
16. The store ignores the error from encoding `before` and `after`: a map that cannot be encoded is stored as NULL, and the entry is still written. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/database/auditstore/auditstore.go#marshalMap)
17. Every scheduled job runs on a context stamped with the door `system`, so the entries a job writes carry `via` `system` and no credential. The jobs are the outbox worker, the update check, the reply index, the expired-session and guest-token sweeps, the SLA sweep, the auto-close sweep, the SAML metadata refresh, the rate-limit counter sweep, the connection cleanup and the audit retention sweep. (src: backend/cmd/server/main.go#schedulerContext) (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot)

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
9. With retention off, the sweep never calls the purge. (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever)
10. A purge of a large backlog runs in batches and reports the total. (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_DeletesInBatchesAndReportsTheTotal)
11. A cancelled purge stops between batches; the batches already committed stay deleted. (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_StopsBetweenBatchesWhenCancelled)
12. A user's hard delete clears `actor_id` and keeps the row. (src: backend/internal/database/migrations/000001_init.up.sql:217) (test: backend/internal/database/service_account_migration_down_test.go#TestMigration000041_DownOnRealTables_CascadesMembershipsAndKeepsHistory)


## Flows

The retention sweep, from start-up to the batch loop.

```mermaid
sequenceDiagram
    participant Run as run (cmd/server/main.go)
    participant Sweep as runAuditRetention
    participant Admin as admin.Service
    participant Store as auditstore.Store
    participant DB as audit_log
    Run->>Sweep: start goroutine (first pass after 2 minutes, then every 24 hours)
    Sweep->>Admin: AuditRetentionDays
    alt 0 or less, or unreadable
        Admin-->>Sweep: 0 (forever)
        Sweep-->>Sweep: return, nothing deleted
    else N days
        Admin-->>Sweep: N (capped at 36525)
        Sweep->>Store: DeleteOlderThan(now minus N days)
        loop until a batch is short
            Store->>DB: DELETE up to 5000 oldest rows older than cutoff (SKIP LOCKED)
            DB-->>Store: rows removed
        end
        Store-->>Sweep: total removed
        Sweep-->>Run: log "purged expired audit entries" when the total is above 0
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

Not applicable.

## Configuration

- `audit_retention_days` (setting, integer, default unset meaning forever). Zero or less keeps every entry; the upper bound is 36,525 days. The sweep reads it on every pass, so a change takes effect without a restart. It is a step-up setting: a session must have proved itself in the last 15 minutes (`auth.RecentAuthWindow`), and a machine credential is refused: `403 insufficient_scope` without `settings:write`, otherwise `403 session_required` from `DenyMachineCredentials` and the handler, before the step-up check. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (spec: DESIGN.md, section "Admin-Wide Audit View")
- The sweep's timing is fixed in code: first pass after two minutes, then every 24 hours, and 5,000 rows per statement. (src: backend/cmd/server/auditretention.go#auditRetentionEvery) (src: backend/internal/database/auditstore/auditstore.go#purgeBatchSize)

See [[settings-keys]] for the key's catalogue entry.

## Events and audit

This table is the audit trail, so it does not audit itself. The sweep writes one log line when it deletes rows: `purged expired audit entries`, with the count and the retention days. A failed purge logs a warning with the count so far. (src: backend/cmd/server/auditretention.go#runAuditRetention)

Entries written by migrations (`unassigned` by `000053`, `api_keys_revoked` by `000072`) are described under the table above.

Entries the 1.3.0 copy, group and category work writes. Each is written in the same transaction as its change, through the audit store the change was handed. Their `entity_id` and `after` hold ids and fixed values, never a copy recipient's address (spec: DESIGN.md, section "Ticket CC recipients").

- **Copy recipients**, on entity type `ticket`, with the actor as the actor. The copy entries are written by `Service.auditCC`, except `cc_linked`, which the conversion writes directly. Their `entity_id` is the ticket. None of them holds a copy recipient's address (src: backend/internal/domain/ticket/cc_service.go#Service.auditCC) (test: backend/internal/domain/ticket/cc_service_test.go#TestAudit_CCFieldsHoldNoAddress):
  - `cc_added` when a copy row is added (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCAdded).
  - `cc_removed` when a copy row is removed (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCRemoved). Its `after` carries `cc_removed_by`.
  - `cc_access_changed` when a copy's access changes (src: backend/internal/domain/ticket/cc_service.go#AuditActionCCAccessChanged). A no-op re-add writes none.
  - `cc_linked`, once for each email-only copy row that matches the account's address when a conversion runs (src: backend/internal/domain/ticket/cc_convert.go#AuditActionCCLinked). Its `after` holds `cc_id`, `cc_user_id`, `merged` (true when the row was deleted or merged into another copy row) and `cc_linked_via`. A conversion that the address and domain rules refuse writes none (src: backend/internal/domain/ticket/cc_convert.go#Service.ConvertEmailOnlyCCs).
- **Groups**, on entity type `group` (`group_archived` and `group_restored` on an archive change, `group_deleted` on a delete). An archive change writes one entry with the group's name in `after` (`group_name`). (src: backend/internal/domain/group/audit.go#ActiveChangeEntry) (src: backend/internal/domain/group/audit.go#DeletedEntry) (src: backend/internal/database/groupstore/groupstore.go#Store.Update) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_WritesOneEntryOnATransition) (test: backend/internal/domain/group/audit_test.go#TestGroupActiveChangeEntry)
- **Categories, types and items**, on the entity type of the node (`category`, `type` or `item`): `<entity>_archived` and `<entity>_restored` on an archive change, such as `category_archived`. An entry is written only when the active flag changes, so a rename of a node writes no active-change entry, and archiving a node that is already archived writes none. (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) (src: backend/internal/database/categorystore/audit.go#activeChange) (test: backend/internal/domain/category/audit_test.go#TestActiveChangeEntry)

## Security notes

- The table has no row-level protection. A database role with UPDATE or DELETE can change or remove entries, and nothing in the schema would show it. The append-only property is the application's rule (Rule 10).
- Shortening `audit_retention_days` destroys evidence. It is therefore step-up, not session-only. (src: backend/internal/domain/admin/settings.go#settingPolicy) (spec: DESIGN.md, section "Admin-Wide Audit View")
- `via` and `credential_kind` say how a write arrived. They do not say that it was authorised. A change by an API key shows the key's id and nothing else about the key. (src: backend/internal/database/auditstore/auditstore.go#Store.Create)
- The `before` and `after` JSON can contain values that the admin view hides from some readers. The redaction happens when the entry is read, not when it is stored: the admin audit handler and the ticket audit handler both pass each entry through `audit.Redact` before they send it (src: backend/internal/domain/audit/audit.go#Redact) (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (test: backend/internal/domain/audit/audit_factor_change_test.go#TestRedact_FactorChangeKeysAreShown) (spec: DESIGN.md, section "Admin-Wide Audit View")

## Tests that pin it

- `backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_ConstantsMatchTheMigration`: the Go door and kind lists equal the CHECK lists in `000075`.
- `backend/internal/database/migration_000075_audit_provenance_test.go#TestMigration075_AuditProvenance`: the migration's columns, CHECKs and index.
- `backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext`: the store takes provenance from the context.
- `backend/internal/database/auditstore/purge_test.go#TestDeleteAuditLogBatch_NeverDeletesMoreThanItsLimit`: one batch never exceeds its limit.
- `backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays`: the retention reader.
- `backend/internal/domain/audit/audit_factor_change_test.go#TestRedact_FactorChangeKeysAreShown`: the factor-change keys (counts, scope and flags) are shown by `Redact`.
- `backend/internal/domain/audit/audit_factor_change_test.go#TestSearchableKeys_FactorChangeKeys`: the same keys are in the searchable spellings.

## Rebuild checklist

- [x] `audit_log` is an H2 in this note
- [x] Every column: type, null, default, constraint, introducing migration
- [x] Every index, the foreign key with ON DELETE, and all three CHECKs listed
- [x] Data-repair writes (`000053`, `000072`) explained
- [x] Query file and store package named
- [x] Feature chapters that use the table linked
- [x] Diagram matches the foreign keys
- [x] The append-only rule and the one deletion path are stated as application rules
- [x] The retention defaults (forever, cap 36,525, first pass after two minutes, 24-hour interval, batches of 5,000) are stated

## Open questions

For an OAuth connection, `credential_id` names the connection, as DESIGN says: the code writes `oauth_grants.id` for kind `oauth_token`, and `oauth_tokens` is never written as a credential id. The migration comment (`000075`) says "the id of an MCP connection", which matches. (src: backend/internal/domain/connection/entries.go#clientRevokedEntry)

None open.
