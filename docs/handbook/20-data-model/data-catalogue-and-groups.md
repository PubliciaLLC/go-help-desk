---
title: "Data: catalogue and groups"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000013_type_category_consistency.up.sql
  - backend/internal/database/migrations/000021_search_indexes.up.sql
  - backend/internal/database/migrations/000069_cti_description.up.sql
  - backend/internal/database/migrations/000081_group_archive.up.sql
  - backend/queries/categories.sql
  - backend/queries/groups.sql
  - backend/internal/database/categorystore/**
  - backend/internal/database/groupstore/**
  - backend/internal/domain/group/audit.go
  - backend/internal/domain/group/service.go
  - backend/internal/domain/category/audit.go
  - backend/internal/domain/category/service.go
design_sections:
  - Data Model
  - Ticket Classification (Remedy-style Cascading)
  - Groups & Scope
  - CTI-Linked Group Management
migrations: ["000001", "000013", "000021", "000069", "000081"]
openapi_tags: ["Admin: Catalogue", "Admin: Groups", "Catalogue"]
aliases: [catalogue tables, CTI tables, group tables]
---
# Data: catalogue and groups

These six tables hold the classification tree and the staff groups that own parts of it. The tree has three levels: a `categories` row holds `types` rows, and a `types` row holds `items` rows. A ticket points into the tree with `category_id`, `type_id` and `item_id`. The groups hold two kinds of rows. `group_members` says which user belongs to which group. `group_scopes` says which category, or which type inside a category, a group covers. Staff scope and ticket routing read these rows. The admin CTI editor and the admin group pages write them. The features that use them are [[cti-classification]], [[cti-linked-groups]] and [[groups-and-scope]].

**Spec:** `DESIGN.md`, sections "Ticket Classification (Remedy-style Cascading)", "Groups & Scope" and "CTI-Linked Group Management". The schema facts here come from the migrations in order (88 up files, 000001 to 000090, with 000048 and 000086 absent), and from the queries and stores at the pinned commit. Where the schema and the application disagree, the notes below say which one enforces what.

## Scope

In: the six tables, their columns, keys, foreign keys, CHECK constraints, indexes, the writes and reads of their stores and query files, and the invariants that the database enforces.
Out: the classification rules a requester sees ([[requester-view-and-visibility]]), the staff visibility rule ([[viewer-layer]]), the column `tickets.category_id` and the other ticket columns ([[data-tickets]]), custom field assignments on a node ([[data-custom-fields]]), and the order of the migrations ([[migration-history]]).

## Concepts

- [[glossary#CTI]]: the category, type and item tree.
- [[glossary#Group scope]]: one row of `group_scopes`.
- [[glossary#Scope]]: what a staff member may see and be routed, derived from group membership.
- **Archive**: `active = false` on a category, type or item. The row stays and stays referenced. See [[schema-conventions]], rule 15.

## Data

```mermaid
erDiagram
    categories ||--o{ types : "category_id CASCADE"
    types ||--o{ items : "type_id CASCADE"
    groups ||--o{ group_members : "group_id CASCADE"
    users ||--o{ group_members : "user_id CASCADE"
    groups ||--o{ group_scopes : "group_id CASCADE"
    categories ||--o{ group_scopes : "category_id CASCADE"
    types |o--o{ group_scopes : "type_id CASCADE, and (category_id, type_id) NO ACTION"
    categories ||--o{ tickets : "category_id RESTRICT"
    types |o--o{ tickets : "type_id RESTRICT, and (category_id, type_id) NO ACTION"
    items |o--o{ tickets : "item_id RESTRICT"
    groups |o--o{ tickets : "assignee_group_id RESTRICT"
```

Caption: the six tables of this group, their foreign keys to each other, and the ticket columns that point into the tree and at a group. Drawn from the foreign keys in the migrations: (src: backend/internal/database/migrations/000001_init.up.sql:40) (src: backend/internal/database/migrations/000001_init.up.sql:73) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:19)

## categories

One row is one top-level node of the classification tree, such as "Hardware". A category is the one level that a ticket must have.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Key of the node. |
| `name` | `text` | no | none | none in the schema; the service requires a non-empty name | 000001 | Shown in the chooser and in the admin editor. Not unique. |
| `sort_order` | `integer` | no | `0` | none | 000001 | Position in lists; lists order by `sort_order, name`. |
| `active` | `boolean` | no | `true` | none | 000001 | `false` archives the node. Nothing in the schema reads it; the application does. |
| `description` | `text` | no | `''` | CHECK `categories_description_len`: `char_length(description) <= 500` | 000069 | Guidance text beneath the chooser. Empty means none. |

- **Indexes**: `categories_pkey`, unique btree on `id`. There is no index on `name` and none is unique. (src: backend/internal/database/migrations/000001_init.up.sql:31)
- **Foreign keys**: none of its own. Referenced by `types.category_id` (CASCADE), `group_scopes.category_id` (CASCADE), `canned_responses.category_id` (CASCADE), `sla_policies.category_id` (CASCADE) and `tickets.category_id` (RESTRICT). (src: backend/internal/database/migrations/000001_init.up.sql:40) (src: backend/internal/database/migrations/000001_init.up.sql:75) (src: backend/internal/database/migrations/000001_init.up.sql:114) (src: backend/internal/database/migrations/000001_init.up.sql:197) (src: backend/internal/database/migrations/000012_canned_responses.up.sql:9)
- **CHECK constraints**: `categories_description_len`, see the table. (src: backend/internal/database/migrations/000069_cti_description.up.sql:19)
- **Triggers**: None.
- **Data-repair migrations**: None. Migration 000069 adds the column with a constant default and rewrites no row.
- **Queries**: `backend/queries/categories.sql` (`CreateCategory`, `GetCategory`, `GetCategoryForUpdate`, `UpdateCategory`, `DeleteCategory`, `ListCategories`, `GetCategoryNamesByIDs`, and `CountTicketsByCategory` for the refusal count). `backend/queries/setup.sql` (`AnyCategoryExists`). Store: `categorystore.Store` (`backend/internal/database/categorystore/categorystore.go`). Setup also writes the first category through `setupstore.Store.Run`.
- **Who writes it**: the admin CTI handlers through `category.Service` (`CreateCategoryWithDescription`, `UpdateCategory`, `DeleteCategory`), and setup when no category exists. (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateCategory) (src: backend/internal/database/setupstore/setupstore.go#Store.Run)
- **Lifecycle**: created active. Archived by `active = false`; restored by `active = true`. An update locks the row (`GetCategoryForUpdate`) and, only when `active` changes, writes the `category_archived` or `category_restored` entry in the same transaction; a rename alone writes none. (src: backend/internal/database/categorystore/categorystore.go#Store.UpdateCategory) (src: backend/internal/database/categorystore/audit.go#activeChange) An archive does not cascade to the children. Deleted only when no ticket and no SLA record names it. The delete also removes every child node (see the Rules). Descriptions were added by migration 000069; before it there was no description.
- **Used by**: [[cti-classification]], [[cti-linked-groups]], [[requester-view-and-visibility]], [[canned-responses]], [[sla-tracking]], [[ticket-lifecycle]], [[pkg-category]], [[pkg-catalogue]].

## types

One row is one second-level node, under one category, such as "Laptop" under "Hardware". A type is optional under a category.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Key of the node. |
| `category_id` | `uuid` | no | none | FK to `categories(id)` ON DELETE CASCADE; part of `types_category_id_id_key` | 000001 (FK), 000013 (unique key) | The category that owns the type. Cannot be null. |
| `name` | `text` | no | none | none in the schema | 000001 | Not unique, even within one category. |
| `sort_order` | `integer` | no | `0` | none | 000001 | Position in lists. |
| `active` | `boolean` | no | `true` | none | 000001 | `false` archives the node. |
| `description` | `text` | no | `''` | CHECK `types_description_len`: `char_length(description) <= 500` | 000069 | Guidance text beneath the chooser. |

- **Indexes**: `types_pkey` (unique, `id`); `types_category_id_id_key` (unique, `(category_id, id)`), added by 000013 so that composite foreign keys can name it. Because the leading column is `category_id`, it also serves lookups by category. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14)
- **Foreign keys**: `category_id` -> `categories.id`, ON DELETE CASCADE. (src: backend/internal/database/migrations/000001_init.up.sql:40)
- **Referenced by**: `items.type_id` (CASCADE); `group_scopes.type_id` (CASCADE, and the composite key below); `canned_responses.type_id` (CASCADE, and a composite key); `tickets.type_id` (RESTRICT, and the composite `tickets_type_category_fk`). The three composite keys `(category_id, type_id) -> types (category_id, id)` have no ON DELETE or ON UPDATE clause, so they are NO ACTION. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:16)
- **CHECK constraints**: `types_description_len`, see the table. (src: backend/internal/database/migrations/000069_cti_description.up.sql:21)
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/categories.sql` (`CreateType`, `GetType`, `GetTypeForUpdate`, `UpdateType`, `DeleteType`, `ListTypes`, `GetTypeNamesByIDs`, and `CountTicketsByType`). `backend/queries/tickets.sql` reads it in `CTIIsCoherent` and `ArchivedCTINode`. Store: `categorystore.Store`.
- **Who writes it**: `category.Service.CreateTypeWithDescription` and the admin type handlers. The admin update handler does not move a type to another category: it ignores `category_id` in the body and writes the category the row already holds. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateType)
- **Lifecycle**: created active under an existing category; the service checks the category exists first. Archived by `active = false`. Deleted only when no ticket names it (the store counts tickets first). Deleting it cascades to its items, its group scopes and its canned responses.
- **Used by**: [[cti-classification]], [[cti-linked-groups]], [[groups-and-scope]], [[canned-responses]], [[requester-view-and-visibility]], [[pkg-category]].

## items

One row is one third-level node, under one type, such as "Docking station" under "Laptop". An item is optional under a type. An item has no category column: its category is the category of its type.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Key of the node. |
| `type_id` | `uuid` | no | none | FK to `types(id)` ON DELETE CASCADE | 000001 | The type that owns the item. Cannot be null. |
| `name` | `text` | no | none | none in the schema | 000001 | Not unique. |
| `sort_order` | `integer` | no | `0` | none | 000001 | Position in lists. |
| `active` | `boolean` | no | `true` | none | 000001 | `false` archives the node. |
| `description` | `text` | no | `''` | CHECK `items_description_len`: `char_length(description) <= 500` | 000069 | Guidance text beneath the chooser. |

- **Indexes**: `items_pkey` only. There is no index on `type_id`, so a list of the items of one type, and the cascade from a type, read the table without an index. (src: backend/internal/database/migrations/000001_init.up.sql:46)
- **Foreign keys**: `type_id` -> `types.id`, ON DELETE CASCADE. (src: backend/internal/database/migrations/000001_init.up.sql:48)
- **Referenced by**: `tickets.item_id` (RESTRICT). The schema has no composite key that ties `tickets.item_id` to the item's own `type_id`; the item-to-type check is in the application. `custom_field_assignments.scope_id` names an item when `scope_type = 'item'`, with no foreign key. (src: backend/internal/database/migrations/000001_init.up.sql:116)
- **CHECK constraints**: `items_description_len`, see the table. (src: backend/internal/database/migrations/000069_cti_description.up.sql:23)
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/categories.sql` (`CreateItem`, `GetItem`, `GetItemForUpdate`, `UpdateItem`, `DeleteItem`, `ListItems`, `GetItemNamesByIDs`, `CountTicketsByItem`). `backend/queries/tickets.sql:57` checks an item belongs to its type and category at ticket creation and on reclassification. Store: `categorystore.Store`.
- **Who writes it**: `category.Service.CreateItemWithDescription` and the admin item handlers. The admin update handler ignores `type_id` in the body, so an item does not move between types. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateItem)
- **Lifecycle**: created active under an existing type. Archived by `active = false`. Deleted only when no ticket names it; the delete also removes its custom field assignments and audits each one. (src: backend/queries/categories.sql:123)
- **Used by**: [[cti-classification]], [[custom-fields]], [[requester-view-and-visibility]], [[pkg-category]].

## groups

One row is one staff group, a named pool of people who can be assigned tickets and who cover categories and types through their scopes.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Key of the group. |
| `name` | `text` | no | none | UNIQUE (`groups_name_key`) | 000001 | The group's name. Unique, compared exactly as written (no `lower()`). |
| `description` | `text` | no | `''` | none; no length limit | 000001 | Free text. |
| `active` | `boolean` | no | `true` | none | 000081 | `false` archives the group: it keeps its tickets, members and scopes and cannot be newly picked. |

- **Indexes**: `groups_pkey` (unique, `id`); `groups_name_key` (unique, `name`). (src: backend/internal/database/migrations/000001_init.up.sql:58)
- **Foreign keys**: none of its own. Referenced by `group_members.group_id` (CASCADE), `group_scopes.group_id` (CASCADE) and `tickets.assignee_group_id` (RESTRICT from 000081; SET NULL before). (src: backend/internal/database/migrations/000001_init.up.sql:120) (src: backend/internal/database/migrations/000081_group_archive.up.sql:9)
- **CHECK constraints**: none.
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/groups.sql` (`CreateGroup`, `GetGroup`, `GetGroupForUpdate`, `UpdateGroup`, `DeleteGroup`, `ListGroups`, `GetGroupNamesByIDs`, `CountTicketsByGroup`). The delete counts with `CountTicketsByGroup` after locking the row with `GetGroupForUpdate`. `GetGroupNamesByIDs` names every group id of one audit page in one statement, archived groups included, and leaves out an id with no row. Stores: `groupstore.Store` (`Create`, `GetByID`, `Update`, `List`, `Delete`, `GroupNames`). (src: backend/internal/database/groupstore/groupstore.go#Store.GroupNames) (test: backend/internal/database/groupstore/groupstore_names_test.go#TestGroupStore_GroupNames)
- **Who writes it**: `group.Service.Create`, `Update` (rename, archive and restore) and `Delete` through the admin group handlers. Delete goes through the group store, which counts the tickets that hold the group and refuses when there are any, in the same transaction as its audit entry. (src: backend/internal/server/handler_admin_groups.go#Server.handleDeleteGroup)
- **Lifecycle**: created with no members and no scopes, and active (`groups.active`, migration 000081). Archiving sets `active` false: the group keeps its tickets, members and scopes and is not newly picked. Three reads leave an archived group out of a pick: `ListGroupsInScope` (the routing read, `AND g.active`), `IsAssignableGroup` (`SELECT EXISTS (... AND active)`, which the assignment check asks, so an assignment to an archived group is refused with a validation error unless it is the group the ticket already holds) and the auto-assign fallback setting, which refuses an archived group. `ListGroupsForExactScope` does not filter on `active`. A rename that collides with another group's name is refused with `group_name_taken`. Delete: the row is locked, then the tickets that hold the group are counted. Any ticket of any status means `group_in_use` (409) and nothing changes; otherwise the `group_deleted` entry is written and the row is deleted, and the memberships and scopes go with it by cascade. (src: backend/internal/database/groupstore/groupstore.go#Store.Delete) (src: backend/queries/groups.sql:69) (src: backend/queries/tickets.sql:133) (src: backend/internal/domain/ticket/service.go#checkAssignable) (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (test: backend/internal/database/group_archived_pick_test.go#TestListGroupsInScope_LeavesOutArchivedGroups) (test: backend/internal/database/group_archived_pick_test.go#TestIsAssignableGroup_FalseForArchived) (test: backend/internal/database/group_delete_test.go#TestGroupDelete_RefusesAGroupAnyTicketHolds)
- **Used by**: [[groups-and-scope]], [[cti-linked-groups]], [[data-tickets]], [[viewer-layer]], [[pkg-group]].

## group_members

One row says that one user belongs to one group. A user can belong to many groups.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `group_id` | `uuid` | no | none | part of primary key; FK to `groups(id)` ON DELETE CASCADE | 000001 | The group. |
| `user_id` | `uuid` | no | none | part of primary key; FK to `users(id)` ON DELETE CASCADE | 000001 | The member. |

- **Primary key**: `(group_id, user_id)`, named `group_members_pkey`. One membership per pair. (src: backend/internal/database/migrations/000001_init.up.sql:67)
- **Indexes**: `group_members_user_id_idx`, btree on `user_id`, added by 000021. The migration comment says the primary key cannot serve a lookup by user, and that the lookup, without this index, took 105 ms per page for every scoped staff member. (src: backend/internal/database/migrations/000021_search_indexes.up.sql:36)
- **Foreign keys**: `group_id` -> `groups.id` and `user_id` -> `users.id`, both ON DELETE CASCADE. (src: backend/internal/database/migrations/000001_init.up.sql:65)
- **CHECK constraints**: none. The schema does not check the user's role, deleted or disabled state, or whether the account is a service account.
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/groups.sql` (`AddGroupMember`, `RemoveGroupMember`, `ListGroupMembers`, `ListMailableGroupMembers`, `ListGroupsForUser`, `StaffScopeForUser`). `backend/queries/tickets.sql` (`ListStaffScopeRows`, `ListTicketsFiltered`). `backend/queries/auth.sql` (`ListOAuthClientGroups`, `ListOAuthClientsWithoutGroups`). `backend/queries/statuses.sql` reads it to count. Store: `groupstore.Store`.
- **Who writes it**: `groupstore.Store.AddMember` and `RemoveMember`, called by the admin group member handlers. (src: backend/internal/database/groupstore/groupstore.go#Store.AddMember) (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupMember) (src: backend/internal/server/handler_admin_groups.go#Server.handleRemoveGroupMember)
- **Lifecycle**: added by an administrator. Adding a member twice writes nothing and succeeds (`ON CONFLICT DO NOTHING`). Removing a pair that does not exist returns not found. Rows go away when the group is deleted, or when a user row is hard-deleted. The application never hard-deletes a user, so a soft-deleted user keeps its memberships: no query removes them. (src: backend/queries/groups.sql:26) (src: backend/queries/users.sql:407)
- **Used by**: [[groups-and-scope]], [[cti-linked-groups]], [[viewer-layer]], [[data-credentials]] (an OAuth client acts with its service user's groups), [[data-identity-and-sessions]].

## group_scopes

One row says that one group covers one category, or one type inside a category. Items are never in scope: the table has no item column. A group can have one row for a whole category and further rows for single types of the same category.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `group_id` | `uuid` | no | none | FK to `groups(id)` ON DELETE CASCADE | 000001 | The group that covers the node. |
| `category_id` | `uuid` | no | none | FK to `categories(id)` ON DELETE CASCADE; composite key with `type_id` | 000001 (FK), 000013 (composite) | The category covered. |
| `type_id` | `uuid` | yes | none | FK to `types(id)` ON DELETE CASCADE; composite key with `category_id` | 000001 (FK), 000013 (composite) | The type covered, or NULL for every type of the category. |

- **Primary key**: none. The table has no primary key. The unique index below stands in for one. (src: backend/internal/database/migrations/000001_init.up.sql:73)
- **Indexes**: `group_scopes_unique`, a unique index on `(group_id, category_id, COALESCE(type_id, '00000000-0000-0000-0000-000000000000'))`. The COALESCE makes a NULL `type_id` one value, so a second whole-category row for the same group and category is refused. No index has `category_id` or `type_id` as its leading column, so a delete of a category or type, and the scope lookups by category, read this table without an index. (src: backend/internal/database/migrations/000001_init.up.sql:79)
- **Foreign keys**: `group_id` -> `groups.id` CASCADE; `category_id` -> `categories.id` CASCADE; `type_id` -> `types.id` CASCADE; and the composite `group_scopes_type_category_fk`, `(category_id, type_id)` -> `types (category_id, id)`, which has no ON DELETE clause and so is NO ACTION. The composite key uses MATCH SIMPLE: it is skipped when `type_id` is NULL. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:19)
- **CHECK constraints**: none.
- **Triggers**: None.
- **Data-repair migrations**: None.
- **Queries**: `backend/queries/groups.sql` (`AddGroupScope`, `RemoveGroupScope`, `ListGroupScopes`, `ListGroupsInScope`, `ListGroupsForExactScope`, `StaffScopeForUser`). `backend/queries/tickets.sql#ListStaffScopeRows`. Store: `groupstore.Store` (`AddScope`, `RemoveScope`, `ListScopes`, `ListGroupsInScope`, `ListGroupsForExactScope`).
- **Who writes it**: `groupstore.Store.AddScope` and `RemoveScope`, called by the admin group scope handlers and by the CTI editor's group list. (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope) (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupScope)
- **Lifecycle**: added by an administrator with a category and an optional type. Adding a row that already exists writes nothing and succeeds (`ON CONFLICT DO NOTHING`). Removing a row matches a NULL type only when the request sends no type. Rows go away when the group, the category or the type is deleted. (src: backend/queries/groups.sql:57) (src: backend/queries/groups.sql:61)
- **Used by**: [[groups-and-scope]], [[cti-linked-groups]], [[viewer-layer]], [[ticket-lifecycle]] (routing a new ticket to a group).

## Rules

Rules the schema enforces. Each one holds whatever the application does.

1. Each category, type and item carries a description of at most 500 characters, counted in characters. The CHECK is the backstop; the service refuses a longer value first. (src: backend/internal/database/migrations/000069_cti_description.up.sql:19) (test: backend/internal/database/migration_000069_cti_description_test.go#TestMigration069_CTIDescription) (test: backend/internal/database/cti_description_test.go#TestCategoryStore_DescriptionCheckRefusesTooLong)
2. A type always names exactly one category, and an item always names exactly one type. Both foreign keys are NOT NULL. (src: backend/internal/database/migrations/000001_init.up.sql:40) (src: backend/internal/database/migrations/000001_init.up.sql:48)
3. Deleting a category deletes its types, which deletes their items. It also deletes its group scopes, its canned responses and its SLA policies, in the same statement, unless an SLA record names one of those policies: then the whole delete is refused (see C). (src: backend/internal/database/migrations/000001_init.up.sql:40) (src: backend/internal/database/migrations/000001_init.up.sql:75) (src: backend/internal/database/migrations/000001_init.up.sql:197) (src: backend/internal/database/migrations/000012_canned_responses.up.sql:9)
4. A category, a type or an item that a ticket names cannot be deleted. The three ticket foreign keys are RESTRICT. (src: backend/internal/database/migrations/000001_init.up.sql:114)
5. A type named by a ticket, a group scope or a canned response must belong to the category that the same row names. The composite keys refuse any other pair, but only when the type is set. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:19) (test: backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch) (test: backend/internal/database/database_test.go#TestGroupStore_ScopeTypeCategoryMismatch)
6. A type cannot move to another category while a ticket, a group scope or a canned response names it under the old category. The composite keys are NO ACTION, so an update of `types.category_id` is refused at statement end. No Go test pins it. The application never sends such an update (see the application rules below). (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:16)
7. A group name is unique, compared exactly as written. (src: backend/internal/database/migrations/000001_init.up.sql:60) (src: backend/internal/domain/group/service.go#Service.Update)
8. A user holds at most one membership in each group. (src: backend/internal/database/migrations/000001_init.up.sql:67)
9. A group holds at most one scope row for each (category, type) pair. The unique index also covers the whole-category row: the NULL type counts as one value, so the database refuses a second row with no type for the same group and category. The application's add turns that refusal into a silent no-op: `AddScope` inserts with `ON CONFLICT DO NOTHING`, and a repeat writes nothing and reports no error. That no-op is application behaviour, not schema. (src: backend/internal/database/migrations/000001_init.up.sql:79) (src: backend/internal/database/migrations/000001_init.up.sql:80) (src: backend/queries/groups.sql:57) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope)
10. A group scope names a category and optionally a type. It cannot name an item, because the table has no item column. (src: backend/internal/database/migrations/000001_init.up.sql:73)
11. Deleting a group deletes its memberships and its scopes, and only a group no ticket holds can be deleted: `tickets.assignee_group_id` is `ON DELETE RESTRICT` from migration 000081 (it was `SET NULL` in 000001, which is why a delete used to unassign every ticket). (src: backend/internal/database/migrations/000001_init.up.sql:120) (src: backend/internal/database/migrations/000081_group_archive.up.sql:9)
12. Archiving a node does not change any child row. `active` is a plain boolean with no constraint that ties a child to an active parent. (src: backend/internal/database/migrations/000001_init.up.sql:35) (src: backend/internal/database/migrations/000001_init.up.sql:43) (src: backend/internal/database/migrations/000001_init.up.sql:51)

### Enforced only by the application

These are not in the schema. A rebuilder must keep them in the code.

A. A category, type, item or group name is non-empty after trimming, and none of the names or descriptions holds a NUL character. The schema accepts an empty string, and Postgres cannot store a NUL. Each refusal is a validation error, answered 400 `bad_request`. (src: backend/internal/domain/category/service.go#checkName) (src: backend/internal/domain/group/service.go#checkText) (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (src: backend/internal/domain/category/service.go#Service.UpdateType) (src: backend/internal/domain/group/service.go#Service.Create) (src: backend/internal/server/respond.go#handleError)

A2. A category, type or item `sort_order` outside the range of a 32-bit integer (below -2,147,483,648 or above 2,147,483,647) is refused on create and on update with a validation error, answered 400 `bad_request`, rather than wrapped by the `int32` cast. The value at either bound is accepted. (src: backend/internal/domain/category/service.go#checkSortOrder) (test: backend/internal/domain/category/validation_test.go#TestService_SortOrderOutOfRangeIsErrValidation) (test: backend/internal/domain/category/validation_test.go#TestService_SortOrderAtTheInt32BoundsIsAccepted) (test: backend/internal/server/handler_admin_sortorder_test.go#TestAdminSortOrder_OutOfRangeIs400)

B. An archived node hides its children from a requester, and from anyone who is not staff. The walk for the catalogue lists only active nodes at every level, so nothing is offered under a retired parent. Lookups of one type or one item check the parent too. A requester's new ticket is refused when its category, type or item is archived. The database does not do any of this. (src: backend/internal/domain/catalogue/tree.go#TreeFor) (src: backend/internal/domain/catalogue/tree.go#TypesOf) (src: backend/internal/domain/catalogue/tree.go#ItemsOf) (src: backend/internal/server/handler_tickets.go#Server.requesterClassificationOpen) (src: backend/queries/tickets.sql:80) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor_DoesNotReadWhatItWillNotShow) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_NobodyCanFileIntoAnArchivedNode)

C. A delete of a node that tickets use is refused before the statement runs, and the answer says how many tickets. The HTTP answer is 409 with the code `category_in_use`, `type_in_use` or `item_in_use` (set in `handleError`, src: backend/internal/server/respond.go#handleError). A category delete is also refused while an SLA record names one of its policies, with the same 409 `category_in_use` code. The foreign key is the last line: a ticket filed in the gap between the count and the delete is mapped to the same refusal. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (src: backend/internal/database/categorystore/categorystore.go#blocker) (src: backend/internal/server/respond.go#handleError)

D. A ticket's item belongs to the ticket's type, and the type belongs to the ticket's category. The schema has no key for the item-to-type pair. The check runs at ticket creation and again on every reclassification, so a PATCH cannot store a pairing that creation refuses. The reclassification path is `ticket.Service.ValidateCTI`, which `ValidatePatch`, `Update` and `UpdateCTI` call. (src: backend/queries/tickets.sql:57) (src: backend/internal/domain/ticket/service.go#Service.ValidateCTI)

E. The admin update handlers never move a type or an item. They ignore `category_id` and `type_id` in the body and keep the row's own parent. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateType) (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateItem)

F. Membership does not check the role of the user, or whether the account is deleted, disabled or a service account. Mail excludes those people at read time (`ListMailableGroupMembers`). A service account may be a member: an OAuth client's groups are its service user's. (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupMember) (src: backend/queries/groups.sql:35) (src: backend/queries/auth.sql:154)

G. Creating or renaming a category, type, item or group, adding or removing a member, and adding or removing a scope write no audit entry. Deleting a category, type or item writes `custom_field_detached` entries for the custom field assignments it takes with it. Archiving, restoring and deleting a category, type, item or group writes `<entity>_archived`, `<entity>_restored` and `<entity>_deleted` entries in the same transaction as the change (1.3.0). A group delete writes no `unassigned` entry, since it unassigns nothing. (src: backend/internal/server/handler_admin_groups.go#Server.handleDeleteGroup) (src: backend/internal/domain/group/audit.go#ActiveChangeEntry) (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_WritesOneEntryOnATransition) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")

## Edge cases

1. Adding a member who is already a member succeeds and writes nothing. (src: backend/queries/groups.sql:26)

> [!question] No test pins edge case 1.

2. Adding a scope that already exists succeeds and writes nothing, because the insert uses `ON CONFLICT DO NOTHING`, which swallows the unique violation. (src: backend/queries/groups.sql:57)

> [!question] No test pins this. Is a silent no-op the intended answer for a repeated scope?

3. A scope that names a type of another category is refused with `group.ErrInvalidReference`. Its subtest "type of another category" asserts that error. (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope)
4. Deleting a group that a ticket holds is refused (`group_in_use`, 409) and changes nothing, open, resolved or closed. (test: backend/internal/database/group_delete_test.go#TestGroupDelete_RefusesAGroupAnyTicketHolds) (test: backend/internal/server/handler_admin_groups_delete_test.go#TestDeleteGroup_HeldAnswers409AndChangesNothing) (src: backend/internal/server/respond.go#handleError) (spec: DESIGN.md, section "Groups & Scope")
5. A ticket that is assigned to a group while the group is being deleted is counted after the lock is taken, so the delete is refused as in use. The database's RESTRICT is the second guard. (test: backend/internal/database/group_delete_test.go#TestGroupDelete_AnAssignmentDuringTheDeleteMakesItInUse) (spec: DESIGN.md, section "Groups & Scope")
6. Creating a type under a missing category answers not found, not a foreign key error. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound)
7. A category that has an SLA record under one of its policies is refused, and the answer counts the SLA records. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord)

8. Archiving a type leaves its items active in the table, and a requester gets none of them. (test: backend/internal/domain/catalogue/tree_test.go#TestItemsOf)
9. A soft-deleted user keeps every group membership. Mail lists exclude the user, and the member list leaves out a soft-deleted member; a failed read is a 500. (src: backend/queries/users.sql:407) (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupMembers)

> [!question] No test pins edge case 9. Is it intended that a deleted user's memberships stay in the table?

10. Two categories, two types under one category, or two items under one type may share a name. Two groups may not share a name. (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (src: backend/internal/database/migrations/000001_init.up.sql:60)

> [!question] The schema and the service allow duplicate names for categories, types and items. Is that intended?

## Rebuild checklist

- [x] Every table in the group is an H2
- [x] Every column: type, null, default, constraints, introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained (none touch these tables)
- [x] Query file and store package named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys

## Open questions

> [!question] `group_scopes` has no primary key, and no index leads with `category_id` or `type_id`. Deleting a category or a type, and the scope lookups by category, read this table without an index. Is that acceptable at the expected size?

> [!question] Group creation, rename, membership and scope changes write no audit entry, and the DESIGN.md audit text covers only the CTI nodes. Is that a gap or a decision?

> [!question] Whether a group membership gives a requester or a service account staff scope depends on the viewer layer, which this note does not read. See [[viewer-layer]].
