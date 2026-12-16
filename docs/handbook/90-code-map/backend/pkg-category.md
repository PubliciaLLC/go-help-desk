---
title: Package category
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/category/**
  - backend/internal/database/categorystore/**
design_sections:
  - CTI-Linked Group Management
migrations: []
openapi_tags: []
aliases: [category package, CTI package]
---
# Package category

`backend/internal/domain/category`

## Responsibility

The package owns the three levels of the classification tree (CTI): categories, the types under them, and the items under the types. It creates, renames, describes, retires and deletes those nodes, and resolves ids to names. Since 1.3.0 it also names the audit entries for archiving, restoring and deleting a node (`audit.go`); the store writes them in the same transaction as the change. It does not decide which levels a caller may see (that is [[pkg-catalogue]]), and it does not enforce the "in use" refusal itself: the store does, inside the delete.

## Imports

- Allowed: the standard library, `github.com/google/uuid` and `internal/domain/audit` (for `audit.Entry`, used by the entry builders in `audit.go`). It imports no other module package. (src: backend/internal/domain/category/audit.go#ActiveChangeEntry)
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Persistence is the `Store` interface here, implemented by `backend/internal/database/categorystore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Category` | type | ID, Name, Description, SortOrder, Active (src: backend/internal/domain/category/category.go#Category) |
| `Type` | type | ID, CategoryID, Name, Description, SortOrder, Active (src: backend/internal/domain/category/category.go#Type) |
| `Item` | type | ID, TypeID, Name, Description, SortOrder, Active (src: backend/internal/domain/category/category.go#Item) |
| `CTI` | type | A resolved triple: a Category, an optional *Type and an optional *Item (src: backend/internal/domain/category/category.go#CTI) |
| `ErrNotFound`, `ErrValidation`, `ErrCategoryInUse`, `ErrTypeInUse`, `ErrItemInUse` | var | Sentinels the store and the service return (src: backend/internal/domain/category/category.go#ErrNotFound) (src: backend/internal/domain/category/category.go#ErrCategoryInUse) |
| `MaxDescription` | const | 500, the longest description in characters (src: backend/internal/domain/category/service.go#MaxDescription) |
| `Store` | interface | Create, get, update, delete and list for each level, plus the three name lookups. The three updates and three deletes take the acting administrator (`actor *uuid.UUID`, `actorID *uuid.UUID`) so the store can write the audit entry (src: backend/internal/domain/category/store.go#Store) |
| `AuditCategory`, `AuditType`, `AuditItem` | const | The entity types `category`, `type` and `item` in the audit log (src: backend/internal/domain/category/audit.go#AuditCategory) |
| `ActiveChangeEntry` | func | The `<entity>_archived` or `<entity>_restored` audit entry for a node, or nil when `active` did not change. Before and after both hold `cti_path` and `active` (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) |
| `DeletedEntry` | func | The `<entity>_deleted` entry: `cti_path` and `active` before, nothing after (src: backend/internal/domain/category/audit.go#DeletedEntry) |
| `checkName` | func | Refuses an empty name and a NUL character in a name, with `ErrValidation` (src: backend/internal/domain/category/service.go#checkName) |
| `checkSortOrder` | func | Refuses a sort order outside the int32 range, with `ErrValidation` (src: backend/internal/domain/category/service.go#checkSortOrder) |
| `NewService` | func | Returns a `Service` over a `Store` (src: backend/internal/domain/category/service.go#NewService) |
| `Service.CreateCategory`, `Service.CreateCategoryWithDescription` | method | Create a category with no or a given description (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) |
| `Service.CreateType`, `Service.CreateTypeWithDescription` | method | Check the parent category exists, then create the type (src: backend/internal/domain/category/service.go#Service.CreateTypeWithDescription) |
| `Service.CreateItem`, `Service.CreateItemWithDescription` | method | Check the parent type exists, then create the item (src: backend/internal/domain/category/service.go#Service.CreateItemWithDescription) |
| `Service.UpdateCategory`, `Service.UpdateType`, `Service.UpdateItem` | method | Trim and check the name and the sort order, clean the description, then write the node through the store with the actor (src: backend/internal/domain/category/service.go#Service.UpdateCategory) |
| `Service.DeleteCategory`, `Service.DeleteType`, `Service.DeleteItem` | method | Pass the delete, with the actor, to the store, which applies the in-use check (src: backend/internal/domain/category/service.go#Service.DeleteCategory) |
| `Service.CategoryNames`, `Service.TypeNames`, `Service.ItemNames` | method | Resolve many ids to names. An id that no longer exists is absent from the map (src: backend/internal/domain/category/service.go#Service.CategoryNames) |
| `cleanDescription` | func | Trims the description with the trimmable set, refuses more than 500 characters or a NUL byte (src: backend/internal/domain/category/service.go#cleanDescription) |

## Rules

1. A category, type or item name is trimmed, and a blank name or a name that holds a NUL character is refused with `ErrValidation`; Postgres cannot store the NUL (SQLSTATE 22021). Create and update both apply it. (src: backend/internal/domain/category/service.go#checkName) (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (src: backend/internal/domain/category/service.go#Service.UpdateCategory) (test: backend/internal/domain/category/validation_test.go#TestService_BlankNameIsErrValidation) (test: backend/internal/domain/category/validation_test.go#TestService_NULInANameIsErrValidation) (test: backend/internal/domain/category/trim_test.go#TestService_UpdateTrimsTheName)
2. Creating a type checks that its category exists, and creating an item checks that its type exists. A missing parent is refused before the row is written. (src: backend/internal/domain/category/service.go#Service.CreateTypeWithDescription) (src: backend/internal/domain/category/service.go#Service.CreateItemWithDescription) (test: backend/internal/domain/category/service_test.go#TestCategoryService_CreateType_CategoryNotFound) (test: backend/internal/domain/category/service_test.go#TestCategoryService_CreateItem_TypeNotFound)
3. A description is plain text: it is trimmed, and it may hold at most 500 characters, counted as characters and not bytes. A NUL byte is refused. Empty means no description. (src: backend/internal/domain/category/service.go#cleanDescription) (test: backend/internal/domain/category/description_test.go#TestService_Description)
4. A new category, type or item is created with `Active` set to true. (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (test: backend/internal/domain/category/service_test.go#TestCategoryService_CreateCategory_Valid) (the test pins the category only)
5. Update writes the `Active` value it is given. The service does not change `Active` itself. (src: backend/internal/database/categorystore/categorystore.go#Store.UpdateCategory) (No test pins this.)
6. Deleting a category is refused with `ErrCategoryInUse` when tickets or SLA records use it. The store counts both first, and then a foreign-key violation on the delete is also refused with `ErrCategoryInUse`. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (test: backend/internal/server/handler_admin_data_integrity_test.go#TestDeleteCategory_RefusedKeepsItsFieldAssignments) (the endpoint test uses a category with a ticket and expects 409; it does not cover an SLA record alone.) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus) (the sentinel-to-409 mapping)
7. Deleting a type or an item is refused with `ErrTypeInUse` or `ErrItemInUse` when tickets use it. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteType) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteItem) (No test pins this.)
8. A delete that matches no row returns `ErrNotFound`. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory)
9. The store maps a missing parent to `ErrNotFound`, and the HTTP layer answers 404 for it. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound) (the test needs Postgres and is not run by this note's author)
10. A sort order outside the 32-bit signed range (-2147483648 to 2147483647) is refused with `ErrValidation` on create and update at all three levels, instead of wrapping around in the int32 column; the bounds themselves are accepted. (src: backend/internal/domain/category/service.go#checkSortOrder) (test: backend/internal/domain/category/validation_test.go#TestService_SortOrderOutOfRangeIsErrValidation) (test: backend/internal/domain/category/validation_test.go#TestService_SortOrderAtTheInt32BoundsIsAccepted)
11. Each update runs in one transaction: the store locks the node row (`FOR UPDATE`), reads its current `Active`, and writes an `<entity>_archived` entry when `Active` goes true to false and an `<entity>_restored` entry when it goes false to true, in the same transaction as the change. Nothing is written when `Active` did not change, so a rename alone and archiving an archived node write no entry. The entry carries the node's path ("Hardware › Laptop") read before and after the change, so a PATCH that renames and archives at once shows both. A failed entry fails the change. The lock makes two concurrent archives write one entry. (src: backend/internal/database/categorystore/audit.go#activeChange) (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) (test: backend/internal/domain/category/audit_test.go#TestActiveChangeEntry) (test: backend/internal/database/cti_audit_test.go#TestCTIArchive_WritesOneEntryOnATransition) (test: backend/internal/database/cti_audit_test.go#TestCTIArchive_ARaceWritesOneEntry)
12. A delete runs in one transaction: it counts the users of the node, refuses with the in-use sentinel (writing no entry), locks the row, writes the `<entity>_deleted` entry (path and `active` before, nothing after) and then deletes. A refused delete writes no entry, and an entry rolls back with a failed change. Creating, renaming and other edits are not audited. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (src: backend/internal/database/categorystore/audit.go#deletedEntry) (test: backend/internal/domain/category/audit_test.go#TestDeletedEntry) (test: backend/internal/database/cti_audit_test.go#TestCTIDelete_WritesADeletedEntryAndARefusalWritesNone) (test: backend/internal/database/cti_audit_test.go#TestCTIAudit_RolledBackWithTheChange)
13. Deleting a category, type or item also removes the custom field assignments that point at it, at its descendants, in the same SQL statement, and writes one `custom_field_detached` audit entry for each, with the actor and the write's provenance (`via`, credential kind and id) taken from the context. This is the one audit insert that does not go through the audit store. (src: backend/queries/categories.sql#DeleteCategory) (test: backend/internal/database/categorystore/provenance_test.go#TestAuditProvenance_CategoryNodeDeleteRecordsIt)

## Edge cases

1. A description of 501 characters is refused. A description of 500 two-byte characters is accepted, because the count is in characters. (test: backend/internal/domain/category/description_test.go#TestService_Description)
2. A byte order mark or a next-line character at either end of a description is trimmed. (test: backend/internal/domain/category/description_test.go#TestService_Description)
3. Creating a type under a category that does not exist returns an error that wraps `ErrNotFound`. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound)
4. A sort order of 2147483648 or -2147483649 on any create or update is `ErrValidation`. (test: backend/internal/domain/category/validation_test.go#TestService_SortOrderOutOfRangeIsErrValidation)
5. Updating or deleting a node that does not exist: the locked read finds no row and the error wraps `ErrNotFound`. No test pins the update case. (src: backend/internal/database/categorystore/audit.go#lockedErr)

## Who calls it

- `backend/internal/server/handler_admin_cti.go`: the admin category, type and item handlers (for example `Server.handleDeleteCategory`).
- `backend/internal/server/handler_tickets.go`, `backend/internal/server/handler_admin_credentials.go` and `backend/internal/server/respond.go` import the package. `respond.go#handleError` maps the sentinels to HTTP status.
- `backend/internal/server/server.go` holds the service, and `backend/cmd/server/main.go` builds it from `categorystore`.
- `backend/internal/mcp/server.go` lists categories through `catalogue.TreeFor`.
- `backend/internal/domain/catalogue/tree.go` reads the three lists through the `Lister` and `Resolver` interfaces, which `category.Service` satisfies.
- `backend/internal/database/categorystore/categorystore.go` implements `Store`; `categorystore.NewWithDB(q, sqlDB)` is what `main` builds, so audited changes run in their own transaction (`New(q)` joins the caller's, which the integration harness uses). (src: backend/internal/database/categorystore/categorystore.go#NewWithDB) (src: backend/cmd/server/main.go#run)

## Tests

- `backend/internal/domain/category/service_test.go`: create and parent checks (`TestCategoryService_CreateType_CategoryNotFound`, `TestCategoryService_CreateItem_TypeNotFound`, and others).
- `backend/internal/domain/category/validation_test.go`: `TestService_BlankNameIsErrValidation` (six calls, create and update), `TestService_NULInANameIsErrValidation`, `TestService_SortOrderOutOfRangeIsErrValidation`, `TestService_SortOrderAtTheInt32BoundsIsAccepted`.
- `backend/internal/domain/category/trim_test.go`: `TestService_UpdateTrimsTheName`.
- `backend/internal/domain/category/description_test.go`: `TestService_Description` (a table over create and update at all three levels) and `TestService_CreateWithoutDescriptionIsNone`.
- `backend/internal/domain/category/audit_test.go`: `TestActiveChangeEntry`, `TestDeletedEntry` (DB-free).
- `backend/internal/database/cti_audit_test.go`: `TestCTIArchive_WritesOneEntryOnATransition`, `TestCTIDelete_WritesADeletedEntryAndARefusalWritesNone`, `TestCTIAudit_RolledBackWithTheChange`, `TestCTIArchive_ARaceWritesOneEntry` (need Postgres).
- `backend/internal/server/handler_admin_cti_audit_test.go`: `TestAdminCTI_ArchiveRestoreDeleteAreAudited`, `TestAdminCTI_KeyArchiveNamesTheKeyAndItsOwner` (need Postgres).
- `backend/internal/database/categorystore/provenance_test.go`: `TestAuditProvenance_CategoryNodeDeleteRecordsIt` (needs Postgres).
- `backend/internal/database/categorystore/blocker_test.go`: `TestBlocker_NamesTheConstraint`, which pins how the race fallback names the blocking constraint.
- `backend/internal/database/fkmapping_test.go`: `TestCategoryStore_CreateUnderMissingParent_IsErrNotFound` (needs Postgres).
- `backend/internal/server/respond_test.go`: `TestHandleError_MapsSentinelsToStatus` maps the three in-use sentinels to 409.

## Chapters it serves

- [[cti-classification]]: the category, type and item model on tickets.
- [[cti-linked-groups]]: the CTI-to-group links that the group scopes use.
- [[groups-and-scope]]: group scopes name categories and types.
- [[data-catalogue-and-groups]]: the `categories`, `types` and `items` tables.
- [[ticket-model-and-statuses]] for the tickets that reference the tree.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] The `Category` delete comment in the domain says a category is refused when it has "tickets or SLA policies". The store counts SLA records (`CountSLARecordsByCategory`), not policies. Which is meant? (src: backend/internal/domain/category/category.go#ErrCategoryInUse) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory)

> [!question] No test pins the SLA-record branch of the in-use refusal. The endpoint test covers a category with a ticket. A rebuild needs a test for a category that holds one SLA record and no tickets.
