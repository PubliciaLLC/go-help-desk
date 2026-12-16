---
title: Custom field tables
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000009_custom_fields.up.sql
  - backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql
  - backend/internal/database/migrations/000040_assignment_visible_on_new_default.up.sql
  - backend/internal/database/migrations/000059_custom_field_retired_options.up.sql
  - backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql
  - backend/internal/database/migrations/000065_custom_field_guest_visible.down.sql
  - backend/internal/database/migrations/000083_custom_field_staff_only.up.sql
  - backend/internal/database/migrations/000083_custom_field_staff_only.down.sql
  - backend/internal/database/migrations/000084_custom_field_locked.up.sql
  - backend/internal/database/migrations/000085_custom_field_required_to_resolve.up.sql
  - backend/queries/custom_fields.sql
  - backend/queries/categories.sql
  - backend/internal/database/customfieldstore/**
  - backend/internal/domain/customfield/customfield.go
  - backend/internal/domain/customfield/number.go
  - backend/internal/domain/customfield/service.go
  - backend/internal/domain/customfield/store.go
  - backend/internal/domain/customfield/audit.go
  - backend/internal/domain/customfield/viewer_rules.go
design_sections:
  - Custom Fields
  - Field Definitions
  - "Options: retiring and deleting"
  - Where a field appears
migrations: ["000009", "000039", "000040", "000059", "000065", "000083", "000084", "000085"]
openapi_tags: ["Admin: Catalogue", "Tickets", "Guest"]
aliases: [custom field tables, custom_field tables]
---
# Custom field tables

These three tables hold the custom fields an administrator defines, where each field is
attached in the category, type and item tree (the CTI tree), and the value a person entered
for a field on one ticket. They are owned by the [[custom-fields]] feature. The definition
table is global: one row per field, used everywhere it is attached. The assignment table
places a field at one node of the tree. The value table holds text for one (ticket, field)
pair. Every column was read from the migrations in order, and a database built from all 88
up files (000001 to 000090, with 000048 and 000086 absent) at the pinned sha has these tables exactly as described here.

```mermaid
erDiagram
    custom_field_defs ||--o{ custom_field_assignments : "field_def_id CASCADE"
    custom_field_defs ||--o{ ticket_custom_field_values : "field_def_id RESTRICT"
    tickets ||--o{ ticket_custom_field_values : "ticket_id CASCADE"
    categories |o..o{ custom_field_assignments : "scope_id when scope_type=category, no FK"
    types |o..o{ custom_field_assignments : "scope_id when scope_type=type, no FK"
    items |o..o{ custom_field_assignments : "scope_id when scope_type=item, no FK"
```

Caption: the foreign keys of the three custom field tables, and the three dotted references
from an assignment to a tree node, which the schema does not enforce. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:15) (src: backend/internal/database/migrations/000009_custom_fields.up.sql:17)

## custom_field_defs

One row is one custom field: its name, its type, its options, whether it is active, and its
place in the field order. A row is never deleted by the application (see Rules 11).

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000009 | Identifier of the field. |
| `name` | `text` | no | none | unique (`custom_field_defs_name_key`) | 000009 | Display name. Unique as an exact string, case-sensitively. |
| `field_type` | `text` | no | none | CHECK in `text`, `textarea`, `number`, `select` | 000009 | Input type. Changing it is refused once a ticket holds a value (application). |
| `options` | `jsonb` | yes | none | none | 000009 | JSON array of the option strings a `select` field offers. NULL when the list is empty (the store writes NULL). On any other type the list is stored as sent and nothing reads it. |
| `sort_order` | `integer` | no | `0` | none | 000009 | The field's number: its position in every list. |
| `active` | `boolean` | no | `true` | none | 000009 | Archive flag. A deactivated field refuses every value write, a clear included (application). |
| `created_at` | `timestamptz` | no | `now()` | none | 000009 | Creation time. |
| `retired_options` | `jsonb` | yes | none | none | 000059 | JSON array of retired select options: no longer offered, still shown on tickets that hold them. For a `select` field the domain refuses a change that lists one value in both `options` and here, and a retired value that was in neither list before (application). |
| `max_length` | `integer` | yes | none | none | 000065 | The administrator's own limit on a value, lower than the type's limit. NULL means the type's limit applies. The range is enforced by the application only. |
| `staff_only` | `boolean` | no | `false` | none | 000083 | The field and every value it holds are kept from a requester, a CC and a guest (#603). Staff and administrators are not affected. The down migration refuses while any row is true, because the older release has no such rule (src: backend/internal/database/migrations/000083_custom_field_staff_only.down.sql:10) (test: backend/internal/database/migration_000083_custom_field_staff_only_test.go#TestMigration083_DownRefusesWithStaffOnly). |
| `locked_once_resolved` | `boolean` | no | `false` | none | 000084 | Staff change a value of the field until its ticket is first resolved, administrators only from then on (#603). It hides nothing from anyone. The down migration drops the column and does not refuse (test: backend/internal/database/migration_000084_custom_field_locked_test.go#TestMigration084_DownDropsItAndUpRestoresIt). |

- **Primary key**: `custom_field_defs_pkey` on `id`.
- **Indexes**: `custom_field_defs_name_key`, unique on `name` (from the column constraint in 000009). No other index.
- **Foreign keys**: none on this table. It is the parent of two foreign keys: `custom_field_assignments.field_def_id` (ON DELETE CASCADE) and `ticket_custom_field_values.field_def_id` (ON DELETE RESTRICT). (src: backend/internal/database/migrations/000009_custom_fields.up.sql:15) (src: backend/internal/database/migrations/000009_custom_fields.up.sql:27)
- **CHECK constraints**: `custom_field_defs_field_type_check`, `field_type` must be one of the four type names. It is the only CHECK on the table. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:5)
- **Triggers**: None.
- **Data-repair migrations**: None touch this table's rows. `000059` adds `retired_options` as a nullable column with no default, so no row is rewritten. Its down file drops the column, which loses every retired option. `000065` adds `max_length` the same way; its down file drops it, which loses every administrator limit, and each field keeps its type's limit. (src: backend/internal/database/migrations/000059_custom_field_retired_options.up.sql:11) (src: backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql:38)
- **Migrations that created or changed it**: `000009` creates it. `000059` adds `retired_options`. `000065` adds `max_length`. `000083` adds `staff_only`. `000084` adds `locked_once_resolved`.
- **Queries**: `backend/queries/custom_fields.sql`: `CreateCustomFieldDef`, `ListCustomFieldDefs` (with the placement count), `GetCustomFieldDef`, `LockCustomFieldDefsForShare`, `LockCustomFieldDefForUpdate`, `LockAllCustomFieldDefsForUpdate`, `UpdateCustomFieldDef`, `ReorderCustomFieldDefs`. Store: `customfieldstore.Store` in `backend/internal/database/customfieldstore/customfieldstore.go`, with `Store.CreateFieldDef`, `Store.UpdateFieldDef` and `Store.ReorderFieldDefs`.
- **Used by**: [[custom-fields]], [[data-custom-fields]] (this note), [[guest-access]] (the guest form reads the fields a guest is offered), [[pkg-customfield]].
- **Lifecycle**: An administrator creates a definition with a name that is non-empty after trimming and holds no NUL, a valid type and, for `select`, at least one option. No option, live or retired, may hold a NUL, on any type. For a `select` field, `checkOptionLists` refuses a blank option (after trimming) and one listed twice across both lists (compared exactly), on create and on any change that touches either list or makes the field a select; a change that leaves both lists alone is not checked, so a field saved with a bad option before can still be renamed or reordered. Changes take the row `FOR UPDATE` in the store, so a value write that holds the row `FOR SHARE` finishes first. Deactivation sets `active = false`. Reordering takes every row `FOR UPDATE` in id order and rewrites `sort_order` for every definition whose number changed. No query and no store method deletes a row, which agrees with DESIGN.md ("field defs are never hard-deleted — only deactivated."). (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDefLimited) (src: backend/internal/domain/customfield/service.go#checkChange) (src: backend/internal/domain/customfield/service.go#checkOptionLists) (src: backend/queries/custom_fields.sql:53) (src: backend/queries/custom_fields.sql:66) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.UpdateFieldDef) (test: backend/internal/domain/customfield/nul_text_test.go#TestFieldDef_NULInNameOrOptionIsErrValidation) (spec: DESIGN.md, section "Field Definitions")

See also [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## custom_field_assignments

One row attaches one field to one node of the tree: a category, a type or an item. The same
field can be attached at most once to one node, and the domain also refuses a second
attachment on the same path of the tree (Rules 4 and 10).

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000009 | Identifier of the attachment. |
| `field_def_id` | `uuid` | no | none | foreign key to `custom_field_defs(id)`, ON DELETE CASCADE | 000009 | The field attached. |
| `scope_type` | `text` | no | none | CHECK in `category`, `type`, `item` | 000009 | Which level of the tree the node is at. |
| `scope_id` | `uuid` | no | none | none (no foreign key) | 000009 | The id of the category, type or item, whichever `scope_type` names. |
| `sort_order` | `integer` | no | `0` | none | 000009 | Position of the field among the fields at the node. |
| `visible_on_new` | `boolean` | no | `false` | none | 000009 (default changed to `false` by 000040) | Whether the field is shown on the new-ticket form. The API has always treated an omitted value as false. |
| `required_on_new` | `boolean` | no | `false` | none | 000009 | Whether the new-ticket form requires a value. |
| `visible_to_guests` | `boolean` | no | `false` | none | 000065 | Whether an anonymous guest is offered the field. Only a category's attachment can carry it: the domain refuses it elsewhere, on attach and on change, with "only a field attached to a category can be offered to guests" (application). |
| `required_to_resolve` | `boolean` | no | `false` | none | 000085 | Whether a ticket filed under this place can be moved by a person into Resolved or Closed only once the field holds a value (#603). The place's own setting, independent of the form. The down migration drops the column and does not refuse (test: backend/internal/database/migration_000085_custom_field_required_to_resolve_test.go#TestMigration085_DownDropsItAndUpRestoresIt). |

- **Primary key**: `custom_field_assignments_pkey` on `id`.
- **Unique constraint**: `custom_field_assignments_field_def_id_scope_type_scope_id_key` on `(field_def_id, scope_type, scope_id)`. Apart from the primary key, it is the only index on the table. Its leading column is `field_def_id`; no index leads with `scope_type` or `scope_id`. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:21)
- **Foreign keys**: `field_def_id` to `custom_field_defs(id)`, ON DELETE CASCADE (`custom_field_assignments_field_def_id_fkey`). `scope_id` has no foreign key, so the database cannot remove an assignment when its node is deleted. The application does that in the same statement (Rules 9). (src: backend/internal/database/migrations/000009_custom_fields.up.sql:15)
- **CHECK constraints**: `custom_field_assignments_scope_type_check`, `scope_type` must be `category`, `type` or `item`. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:16)
- **Triggers**: None.
- **Data-repair migrations**: `000039` deletes every assignment whose `scope_id` names a category, type or item that no longer exists. Its down file is `SELECT 1`, so the deleted rows cannot come back. `000040` changes the default of `visible_on_new` from `true` to `false` and leaves existing rows as they are. The `000065` down file drops `visible_to_guests`, which loses every guest opt-in. (src: backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql:4) (src: backend/internal/database/migrations/000040_assignment_visible_on_new_default.up.sql:6) (src: backend/internal/database/migrations/000065_custom_field_guest_visible.down.sql:11)
- **Migrations that created or changed it**: `000009` creates it. `000039` deletes orphans. `000040` changes the `visible_on_new` default. `000065` adds `visible_to_guests`. `000085` adds `required_to_resolve`.
- **Queries**: `backend/queries/custom_fields.sql`: `CreateCustomFieldAssignment`, `ListAssignmentsForScope`, `ListAssignmentsForFieldDef`, `GetScopeChain`, `GetAssignmentScopePath`, `GetCustomFieldAssignment`, `GetCustomFieldAssignmentForUpdate`, `UpdateCustomFieldAssignment`, `DeleteCustomFieldAssignment`. The category, type and item delete statements in `backend/queries/categories.sql` (`DeleteCategory`, `DeleteType`, `DeleteItem`) delete the assignments of the node in the same statement. Store: `customfieldstore.Store.CreateAssignment`, which also runs the overlap check.
- **Used by**: [[custom-fields]], [[data-catalogue-and-groups]] (the tree that `scope_id` names), [[guest-access]], [[pkg-customfield]].
- **Lifecycle**: An administrator attaches a field to a node. The store locks the definition `FOR UPDATE` (a missing definition is an invalid reference, "field_def_id does not name a field"), checks the path, then inserts. A second attachment at the same node is refused by the path check with the conflict "this field is already assigned here"; the unique constraint is the backstop, and the store maps its violation (SQLSTATE `23505`) to the same words. A change or a removal locks the assignment row `FOR UPDATE` (`GetCustomFieldAssignmentForUpdate`) so the audit entry's "before" is the row it changes. Deleting a node in the category tree deletes its assignments and those of the nodes below it (Rules 9). An assignment is also deleted on its own through `DeleteCustomFieldAssignment`. (src: backend/internal/database/customfieldstore/customfieldstore.go#refuseOverlap) (src: backend/internal/database/customfieldstore/customfieldstore.go#mapWriteError) (src: backend/internal/database/customfieldstore/customfieldstore.go#lockAssignment) (test: backend/internal/database/custom_field_overlap_test.go#TestCreateAssignment_RefusesAFieldAlreadyAboveOrBelow)

## ticket_custom_field_values

One row is the value of one field on one ticket. The value is `text` for every field type.
On the write path every door uses, a value that is empty is not stored: the write deletes
the row (Rules 17).

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `ticket_id` | `uuid` | no | none | primary key part; foreign key to `tickets(id)`, ON DELETE CASCADE | 000009 | The ticket. |
| `field_def_id` | `uuid` | no | none | primary key part; foreign key to `custom_field_defs(id)`, ON DELETE RESTRICT | 000009 | The field. |
| `value` | `text` | no | `''` | none | 000009 | The value as entered, after the application's trim of a `number`. No length limit in the database (Rules 13). |
| `updated_at` | `timestamptz` | no | `now()` | none | 000009 | Set to `NOW()` by the upsert. |

- **Primary key**: `ticket_custom_field_values_pkey` on `(ticket_id, field_def_id)`. One value per field per ticket.
- **Indexes**: `idx_cfv_field_def` on `(field_def_id, left(value, 255))`. Migration `000009` built it on `(field_def_id, value)`. Migration `000065` replaced it, because a btree index row cannot exceed about 2,704 bytes and a value of 10,000 characters can be larger than that. The first 255 characters are at most 1,020 bytes in UTF-8, so the new key always fits. The query `FirstHeldCustomFieldValue` states the same `left(value, 255)` prefix so the index can answer it. (src: backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql:29) (src: backend/queries/custom_fields.sql:78)
- **Foreign keys**: `ticket_id` to `tickets(id)`, ON DELETE CASCADE (`ticket_custom_field_values_ticket_id_fkey`). `field_def_id` to `custom_field_defs(id)`, ON DELETE RESTRICT (`ticket_custom_field_values_field_def_id_fkey`). A definition that any ticket holds cannot be deleted. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:27)
- **CHECK constraints**: None. The database does not limit the length of `value`. The limits are the domain's (Rules 13) and the store's (Rules 14).
- **Triggers**: None.
- **Data-repair migrations**: `000065` cuts existing values longer than 2,600 bytes to their first 650 characters in its down file, which is what the old index can hold. The cut text is lost. (src: backend/internal/database/migrations/000065_custom_field_guest_visible.down.sql:6)
- **Migrations that created or changed it**: `000009` creates it. `000065` replaces the index; its down file cuts long values, drops the prefix index and builds the `(field_def_id, value)` index again.
- **Queries**: `backend/queries/custom_fields.sql`: `UpsertCustomFieldValue` (an `INSERT ... ON CONFLICT` that sets `updated_at = NOW()`), `DeleteCustomFieldValue`, `ListCustomFieldValuesForTicket`, `AnyCustomFieldValue`, `FirstHeldCustomFieldValue`, `CountCustomFieldValues`, `CountCustomFieldValuesByValue`. `LockTicketForValueEdit` is not a value query: it locks the ticket row `FOR NO KEY UPDATE` (the ticket is not a table of this note) so that two editors who read the values for the audit "before" are serialised. `Store.setValues` calls it before it reads the held values, when the write is an audited edit (`SetValuesAudited`). (src: backend/queries/custom_fields.sql:29) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.setValues) Store: `customfieldstore.Store.SetValues` and `Store.SetValuesAudited`, the write path; `Store.UpsertValue` and `Store.DeleteValue` write one value without locking its definition, are marked `Deprecated` in the `customfield.Store` interface, and nothing in production calls them. (src: backend/internal/domain/customfield/store.go#Store)
- **Used by**: [[custom-fields]], [[data-tickets]] (the ticket it points at), [[data-audit]] (value changes are audited on the ticket).
- **Lifecycle**: A person creates a ticket, files a follow-up that carries values over, or edits a ticket's values. Every one of these writes goes through `Store.SetValues` or `Store.SetValuesAudited`, which lock the named field definitions `FOR SHARE` in id order, so a concurrent change to a definition waits. Each non-empty value the domain lets through is upserted in field-id order, and each empty one deletes its row. On create and on a copy, empty entries are dropped before the write, so they delete nothing. An option cannot be deleted while a row holds it: `FirstHeldCustomFieldValue` finds it, and the domain refuses the change with the conflict `option "<value>" is in use; retire it instead`. The row goes when its ticket is deleted, which no query does, or when the store deletes it. (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.setValues) (src: backend/internal/domain/customfield/service.go#checkChange) (test: backend/internal/database/custom_field_locks_test.go#TestDeleteOption_ConcurrentValueWriteIsSerialised)

## Rules

Rules 1 to 8 are enforced by the database. Rules 9 to 24 are enforced by the application or the store only, and the database would accept a row that breaks them.

1. A field name is unique across `custom_field_defs`, compared as an exact string: `Asset` and `asset` are two names. The domain trims the name first. The store maps the unique violation (SQLSTATE `23505`) to the conflict "a custom field with this name already exists". (src: backend/internal/database/migrations/000009_custom_fields.up.sql:4) (src: backend/internal/database/customfieldstore/customfieldstore.go#mapWriteError) (src: backend/internal/domain/customfield/service.go#Service.CreateFieldDefLimited)
2. A field type is one of `text`, `textarea`, `number` or `select`. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:5) (src: backend/internal/domain/customfield/customfield.go#FieldType)
3. An assignment's `scope_type` is `category`, `type` or `item`. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:16)
4. A field is attached to a node at most once. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:21)
5. If a definition row is deleted, its assignments are deleted with it (CASCADE), and the delete is refused while any ticket holds a value for it (RESTRICT). (src: backend/internal/database/migrations/000009_custom_fields.up.sql:15) (src: backend/internal/database/migrations/000009_custom_fields.up.sql:27)
6. A ticket holds at most one value per field, and deleting the ticket deletes its values. (src: backend/internal/database/migrations/000009_custom_fields.up.sql:30) (src: backend/internal/database/migrations/000009_custom_fields.up.sql:26)
7. A new assignment's `visible_on_new` is false unless the caller sets it, since 000040. (src: backend/internal/database/migrations/000040_assignment_visible_on_new_default.up.sql:6)
8. `visible_to_guests` is false on every row that existed before 000065, and on every new row the caller does not set. (src: backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql:13)
9. Deleting a category, type or item deletes, in the same statement, every assignment whose `scope_id` names it or a node below it: a category takes its own, its types' and their items' assignments; a type takes its own and its items'; an item takes its own. The same statement writes one `custom_field_detached` audit entry per assignment taken, with `node_deleted: true`. If the node delete is refused, the assignments stay. The database does not do this, because `scope_id` has no foreign key. (src: backend/queries/categories.sql:31) (src: backend/queries/categories.sql:80) (src: backend/queries/categories.sql:126) (src: backend/internal/database/migrations/000009_custom_fields.up.sql:17)
10. A new attachment is refused (conflict) when the field is already attached at another level on the same path of the tree: its category, one of that category's types, or one of that type's items. The refusal reads "this field is already attached at <path>; a field is attached at one level of a category, its types and their items". The store checks this under the definition's `FOR UPDATE` lock; the database does not. Overlapping attachments that already exist (a 1.3.0-beta database can hold them) are left as they are. (src: backend/internal/database/customfieldstore/customfieldstore.go#refuseOverlap) (test: backend/internal/database/custom_field_overlap_test.go#TestCreateAssignment_RefusesAFieldAlreadyAboveOrBelow) (test: backend/internal/database/custom_field_overlap_race_test.go#TestCreateAssignment_ConcurrentAttachesAtTwoLevelsCannotBothLand)
11. No query or store method deletes a `custom_field_defs` row. (src: backend/queries/custom_fields.sql:61) (spec: DESIGN.md, section "Field Definitions")
12. `custom_field_defs.field_type` cannot change while any `ticket_custom_field_values` row holds a value for the field: the domain refuses the change with the conflict "the type can't change once a ticket has a value for this field". The database has no constraint for this. (src: backend/internal/domain/customfield/service.go#checkChange) (test: backend/internal/database/custom_field_locks_test.go#TestTypeLock_ConcurrentValueWriteIsSerialised)
13. A value's length is limited by the domain to 255 characters for `text`, `number` and `select`, and to 10,000 characters for `textarea`, counted in characters, not bytes. The database does not check the length. (src: backend/internal/domain/customfield/customfield.go#MaxChars) (src: backend/internal/domain/customfield/customfield.go#MaxTextChars) (src: backend/internal/domain/customfield/customfield.go#MaxLongTextChars)
14. The store refuses a value over the type's limit whatever calls it, because it checks again before the upsert. (src: backend/internal/database/customfieldstore/customfieldstore.go#checkTypeCap) (test: backend/internal/database/custom_field_maxlength_test.go#TestStore_RefusesAValueAboveTheTypeCap)
15. An administrator's own limit (`max_length`) must be at least 1 and less than the type's limit, and is set only on `text` or `textarea`. The domain checks this on create and on every change, and nothing below the domain checks it. (src: backend/internal/domain/customfield/service.go#checkMaxLength) (test: backend/internal/domain/customfield/service_maxlength_test.go#TestCreateFieldDefLimited_Validation)
16. A value is stored as trimmed text when the type is `number`, and it must parse as a number; a `number` value of only spaces is a clear. A `select` value must be in `options`: a value in `retired_options` is refused too. A field that is not active refuses every write, a clear included. The domain checks all of these in `checkValue`, and the database does not. (src: backend/internal/domain/customfield/service.go#checkValue) (src: backend/internal/domain/customfield/service.go#checkRest) (src: backend/internal/domain/customfield/number.go#IsNumber)
17. On the write path every door uses (`Store.SetValues` and `Store.SetValuesAudited`), an empty value is not stored: writing `''` deletes the row. The deprecated `Store.UpsertValue`, which nothing in production calls, would store `''` as a row. (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.setValues) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.UpsertValue) (test: backend/internal/server/handler_custom_fields_atomic_test.go#TestPutCustomFields_AllEntriesWrittenTogether)
18. A value must be text a `text` column holds: valid UTF-8 with no NUL. `checkValue` refuses anything else as `not_saved` before any door writes it, because Postgres faults on it (SQLSTATE `22021`). A field name or an option with a NUL is refused with "field name must not contain a NUL character" or "an option must not contain a NUL character". (src: backend/internal/domain/customfield/service.go#storableText) (src: backend/internal/domain/customfield/service.go#checkOptionText) (test: backend/internal/domain/customfield/checkvalue_text_test.go#TestCheckValue_NotStorableTextIsNotSaved) (test: backend/internal/domain/customfield/nul_text_test.go#TestFieldDef_NULInNameOrOptionIsErrValidation)
19. `staff_only` keeps a field from everyone but staff and administrators. `Readable(viewer, staffOnly)` is true for staff and administrators and, for a staff-only field, false for anyone else, a copy recipient included (a copy's viewer is a requester whatever their account's role). It is asked before every other rule, so a requester, a copy recipient or a guest is sent no staff-only field definition, name, id or value: not on the form, not among a ticket's values, whether the field is attached to the ticket's classification, detached from it or deactivated. A value a requester sends for such a field at creation is not written and is answered as for an id that names no field on the ticket. (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (src: backend/internal/domain/customfield/viewer_rules.go#shownOnForm) (src: backend/internal/domain/customfield/viewer_rules.go#Service.ValuesFor) (src: backend/internal/domain/customfield/viewer_rules.go#Service.creationFields) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestReadable) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyHiddenFromRequesterAndCC) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestSetCreationValues_RequesterStaffOnlyIsNotWrittenAndDoesNotAnnounceItself)
20. A staff-only field is never offered to guests. The domain refuses to make a field staff only while any of its places is offered to guests (a validation error, 400 `bad_request`, naming the place: "turn off Offer to guests there before making it staff only"); refuses to attach or change an attachment of a staff-only field with `visible_to_guests` on (400, "is staff only and is never offered to guests"); and `GuestFields` leaves a staff-only field out whatever its attachments say, so one that was offered first stays out. A follow-up filed by staff carries a staff-only value over, and a requester's follow-up does not. (src: backend/internal/domain/customfield/service.go#Service.checkNotOfferedToGuests) (src: backend/internal/domain/customfield/service.go#Service.checkGuestOffer) (src: backend/internal/domain/customfield/service.go#Service.GuestFields) (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestStaffOnly_RefusedWhileOfferedToGuests) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestGuestOffer_RefusedOnStaffOnlyField) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestCopyValues_StaffOnly)
21. `locked_once_resolved` narrows who may change a value and hides nothing. `CanEditValue` answers in this order: a viewer who is not staff is refused with `ErrForbidden` ("only staff can edit custom fields", 403 `forbidden`), whatever the lock says; a field that is not active is a validation error (400); a locked field on a ticket that has been resolved at least once is refused to staff with `ErrForbidden`, naming the field and saying only an administrator can change it now; an administrator is never refused by the lock. A ticket "has been resolved" when `Ticket.EverResolved` is true: `resolved_at` or `closed_at` is set, or `reopen_count` is above 0. Creation and a follow-up write a locked field as any other field. The flag is sent to staff and administrators only, and only when true; a requester's form copy of the definition has it stripped. (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (src: backend/internal/domain/ticket/ticket.go#Ticket.EverResolved) (src: backend/internal/domain/customfield/viewer_rules.go#formFieldOf) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/domain/customfield/service_locked_test.go#TestCanEditValue_LockedOnceResolved) (test: backend/internal/domain/customfield/service_locked_test.go#TestSetValues_LockedOnceResolved) (test: backend/internal/domain/customfield/service_locked_test.go#TestLocked_CreationAndFollowUpWriteItAsAnyOtherField) (test: backend/internal/domain/customfield/service_locked_test.go#TestFormFieldsFor_LockedFlagIsStaffs)
22. `required_to_resolve` holds a person's resolve back until the fields have values. `MissingToResolve` lists, in the order the form lists fields (category, type, item), every active field whose most specific place on the ticket's classification says `required_to_resolve` and which holds no value (empty or only spaces); a staff-only or locked field counts, and a field the classification does not attach does not. `CheckToResolve` refuses with a validation error (400 `bad_request`): `custom field "X" is required to resolve this ticket` for one, `custom fields are required to resolve this ticket: "A", "B"` for several. (src: backend/internal/domain/customfield/service.go#Service.MissingToResolve) (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) (test: backend/internal/domain/customfield/service_resolve_test.go#TestMissingToResolve) (test: backend/internal/domain/customfield/service_resolve_test.go#TestCheckToResolve_Words)
23. The ticket service asks that rule (the resolve gate, wired once at start-up) before the status changes, for a person's move out of an open status into Resolved or Closed through `UpdateStatus`, `Update` with a status, `Resolve` and `CloseAs`. It does not ask for a move between open statuses, from Resolved to Closed, a reopen, a ticket sent the status it holds, `Close` and the auto-close sweep (no actor), or `ResolveAsDuplicate`. A requester is refused by the role rule first and is never told which field. A value cleared between the check and the move lets one ticket through. (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (src: backend/internal/domain/ticket/service.go#Service.SetResolveGate) (src: backend/internal/server/server.go#New) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_UpdateStatusIntoResolvedAndClosedFromOpen) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_MovesThatAreNotGated) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_ARequesterIsRefusedBeforeItIsAsked) (test: backend/internal/domain/ticket/resolve_gate_test.go#TestResolveGate_CloseAs) (test: backend/internal/server/handler_custom_fields_required_to_resolve_test.go#TestRequiredToResolve_REST)
24. A definition's `sort_order` and an attachment's `sort_order` must fit a 32-bit integer (-2,147,483,648 to 2,147,483,647). The domain refuses any other value on create and on every change with a validation error (400 `bad_request`) instead of letting the `int32` cast wrap. The value at either bound is accepted. (src: backend/internal/domain/customfield/service.go#checkSortOrder) (test: backend/internal/domain/customfield/sort_order_test.go#TestService_SortOrderOutOfRangeIsErrValidation) (test: backend/internal/domain/customfield/sort_order_test.go#TestService_SortOrderAtTheInt32BoundsIsAccepted)

## Edge cases

1. A value of 10,000 multi-byte characters in a `textarea` field is accepted and read back unchanged. (test: backend/internal/database/custom_field_long_values_test.go#TestLongValues_TenThousandMultiByteCharactersStoreAndReadBack)
2. Counting values and looking up a held option still work for long values, with the prefix index in place. (test: backend/internal/database/custom_field_long_values_test.go#TestLongValues_ValueQueriesStillWork)
3. A value over the field's limit is refused by the domain before the store is reached. (test: backend/internal/domain/customfield/service_limits_test.go#TestSetValues_RefusesAValueOverTheLimit)
4. A new `select` option over 255 characters is refused ("an option is at most 255 characters"). An option the select field already had is left at any length, so a list edit on an older database can still be saved. (src: backend/internal/domain/customfield/service.go#checkOptionLength) (test: backend/internal/domain/customfield/service_limits_test.go#TestFieldDef_RefusesAnOptionOver255Characters) (test: backend/internal/domain/customfield/service_legacy_options_test.go#TestLegacyLongOption_CanBeShortenedAndDoesNotBlockOtherEdits)
5. An administrator lowers a field's `max_length` below the length of values that exist. The stored values stay. A save that sends an unchanged value back is not refused. A changed value is refused. (test: backend/internal/domain/customfield/service_maxlength_test.go#TestLoweredLimit_LeavesStoredValuesAndDoesNotRecheckAnUnchangedOne)
6. A field attached at a category cannot also be attached at one of its types, and the refusal names where the field already is. (test: backend/internal/database/custom_field_overlap_test.go#TestCreateAssignment_RefusesAFieldAlreadyAboveOrBelow)
7. The migration `000065` down file cuts a value over 2,600 bytes to its first 650 characters (the test asserts the cut value is at most 2,600 bytes and a short value is untouched), and its up file restores the prefix index. (src: backend/internal/database/migrations/000065_custom_field_guest_visible.down.sql:6) (test: backend/internal/database/custom_field_long_values_test.go#TestMigration065_DownCutsWhatTheOldIndexCannotHoldAndUpRestoresTheIndex)
8. Migration `000039` deletes only the assignments whose node is missing, and no other assignment. (test: backend/internal/database/migration_000039_orphaned_assignments_test.go#TestMigration039_DeletesOnlyOrphanedFieldAssignments)
9. A value written as empty is not stored, and the row for that field is removed if it existed. (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.setValues) (test: backend/internal/server/handler_custom_fields_atomic_test.go#TestPutCustomFields_AllEntriesWrittenTogether)

## Events and audit

- Changes to a definition write `custom_field_*` audit entries in the same transaction as the change: `custom_field_created`, `custom_field_option_added`, `custom_field_renamed`, `custom_field_type_changed`, `custom_field_deactivated`, `custom_field_reactivated`, `custom_field_reordered`, `custom_field_max_length_changed`, `custom_field_visibility_changed` (before and after hold `field_name` and `staff_only`), `custom_field_lock_changed` (before and after hold `field_name` and `locked_once_resolved`), `custom_field_option_moved`, `custom_field_option_retired`, `custom_field_option_restored` and `custom_field_option_deleted`. They are on entity type `custom_field`. (src: backend/internal/domain/customfield/audit.go#entriesForChange) (src: backend/internal/domain/customfield/audit.go#newEntry)
- `custom_field_created` also holds `staff_only` and `locked_once_resolved`, each only when true. The `custom_field_attached` and `custom_field_attachment_changed` entries hold `required_to_resolve` only where it is true (and on both sides when the change flips it), so an entry for a place that gates nothing reads as it did before the setting existed. (src: backend/internal/domain/customfield/audit.go#entriesForCreated) (src: backend/internal/domain/customfield/audit.go#withGuests) (src: backend/internal/domain/customfield/audit.go#entriesForAttachmentChange) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestAudit_StaffOnlyBothSides) (test: backend/internal/domain/customfield/service_locked_test.go#TestAudit_LockedBothSides) (test: backend/internal/domain/customfield/service_resolve_test.go#TestAudit_RequiredToResolveBothSides)
- Attaching a field writes `custom_field_attached`; changing an attachment writes `custom_field_attachment_changed`; removing one writes `custom_field_detached`, in the store's transaction. Deleting a category, type or item writes `custom_field_detached` for each assignment it takes, from the SQL delete statement itself, with `node_deleted: true` in `before` (Rules 9). (src: backend/internal/domain/customfield/audit.go#entryAttached) (src: backend/internal/domain/customfield/audit.go#entriesForAttachmentChange) (src: backend/internal/domain/customfield/audit.go#entryDetached) (src: backend/queries/categories.sql:40)
- A value change by a person editing a ticket (`Store.SetValuesAudited`) writes one entry per field whose stored value differs, on entity type `ticket`, action `custom_field_changed`, in the same transaction as the values. Each side records `field_def_id`, `field_name` and whether a value is set (`value_set`). It does not record the value text. A field sent back unchanged writes no entry. The values written when a ticket is created, by a guest's ticket, or carried to a follow-up write no entry of their own. (src: backend/internal/domain/customfield/audit.go#entriesForValueChange) (src: backend/internal/domain/customfield/audit.go#ActionValueChanged)

## Tests that pin it

- `backend/internal/database/custom_field_maxlength_test.go#TestStore_RefusesAValueAboveTheTypeCap`: the store's own cap.
- `backend/internal/database/custom_field_long_values_test.go#TestLongValues_TenThousandMultiByteCharactersStoreAndReadBack`: the 10,000-character limit with the new index.
- `backend/internal/database/custom_field_locks_test.go#TestDeleteOption_ConcurrentValueWriteIsSerialised`: an option delete and a value write cannot interleave.
- `backend/internal/database/custom_field_overlap_race_test.go#TestCreateAssignment_ConcurrentAttachesAtTwoLevelsCannotBothLand`: the one-level-per-path rule under concurrency.
- `backend/internal/database/migration_000039_orphaned_assignments_test.go#TestMigration039_DeletesOnlyOrphanedFieldAssignments`: the orphan repair.
- `backend/internal/database/migration_000059_retired_options_test.go#TestMigration059_AddsRetiredOptionsWithoutTouchingRows`: the 000059 column add.
- `backend/internal/server/handler_custom_fields_atomic_test.go#TestPutCustomFields_AllEntriesWrittenTogether`: a set, a change and a clear in one save; the cleared field's row is gone.
- `backend/internal/database/custom_field_value_audit_test.go#TestSetValues_AuditRolledBackWithTheChange`: value entries commit with the values or not at all, one entry per changed field, none for an unchanged one, no value text.
- `backend/internal/database/custom_field_value_audit_test.go#TestSetValuesAudited_SecondWriterReadsWhatTheFirstCommitted`: the ticket lock serialises two editors' "before".
- `backend/internal/domain/customfield/checkvalue_text_test.go#TestCheckValue_NotStorableTextIsNotSaved`: a NUL or invalid UTF-8 value is `not_saved`.

## Rebuild checklist

- [x] Every table in the group is an H2 (`custom_field_defs`, `custom_field_assignments`, `ticket_custom_field_values`)
- [x] Every column: type, null, default, constraints, introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained (000039, 000065 down)
- [x] Query file and store package named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [x] C5 rules and edge cases numbered and cited
- [x] C8 tests named; C9 related ADRs: none apply
- [x] C10 open questions: none is a DESIGN-versus-code disagreement or an unpinned item, so the note has no callout

## Open questions

Two points are open for the owner. Neither is a DESIGN-versus-code disagreement (DESIGN says `Name (unique)` and does not mention case), so neither is a callout here. The facts:

- Field names are unique case-sensitively in the database (Rule 1), and the domain trims them. `Asset` and `asset` can be two fields.
- `scope_id` has no foreign key (Rule 9). A hand-run `DELETE` that bypasses the query files leaves an assignment whose node is gone. Migration `000039` removed such rows once. No trigger enforces the rule.
