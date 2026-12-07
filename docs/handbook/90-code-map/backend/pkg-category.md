---
title: Package category
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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

The package owns the three levels of the classification tree (CTI): categories, the types under them, and the items under the types. It creates, renames, describes, retires and deletes those nodes, and resolves ids to names. It does not decide which levels a caller may see (that is [[pkg-catalogue]]), and it does not enforce the "in use" refusal itself: the store does, inside the delete.

## Imports

- Allowed: the standard library and `github.com/google/uuid`. It imports no other module package.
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
| `Store` | interface | Create, get, update, delete and list for each level, plus the three name lookups (src: backend/internal/domain/category/store.go#Store) |
| `NewService` | func | Returns a `Service` over a `Store` (src: backend/internal/domain/category/service.go#NewService) |
| `Service.CreateCategory`, `Service.CreateCategoryWithDescription` | method | Create a category with no or a given description (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) |
| `Service.CreateType`, `Service.CreateTypeWithDescription` | method | Check the parent category exists, then create the type (src: backend/internal/domain/category/service.go#Service.CreateTypeWithDescription) |
| `Service.CreateItem`, `Service.CreateItemWithDescription` | method | Check the parent type exists, then create the item (src: backend/internal/domain/category/service.go#Service.CreateItemWithDescription) |
| `Service.UpdateCategory`, `Service.UpdateType`, `Service.UpdateItem` | method | Trim and check the name, clean the description, then write the node through the store (src: backend/internal/domain/category/service.go#Service.UpdateCategory) |
| `Service.DeleteCategory`, `Service.DeleteType`, `Service.DeleteItem` | method | Pass the delete, with the actor, to the store, which applies the in-use check (src: backend/internal/domain/category/service.go#Service.DeleteCategory) |
| `Service.CategoryNames`, `Service.TypeNames`, `Service.ItemNames` | method | Resolve many ids to names. An id that no longer exists is absent from the map (src: backend/internal/domain/category/service.go#Service.CategoryNames) |
| `cleanDescription` | func | Trims the description with the trimmable set, refuses more than 500 characters or a NUL byte (src: backend/internal/domain/category/service.go#cleanDescription) |

## Rules

1. A category, type or item name is trimmed, and a blank name is refused with `ErrValidation`. Create and update both apply it. (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (src: backend/internal/domain/category/service.go#Service.UpdateCategory) (test: backend/internal/domain/category/validation_test.go#TestService_BlankNameIsErrValidation) (test: backend/internal/domain/category/trim_test.go#TestService_UpdateTrimsTheName)
2. Creating a type checks that its category exists, and creating an item checks that its type exists. A missing parent is refused before the row is written. (src: backend/internal/domain/category/service.go#Service.CreateTypeWithDescription) (src: backend/internal/domain/category/service.go#Service.CreateItemWithDescription) (test: backend/internal/domain/category/service_test.go#TestCategoryService_CreateType_CategoryNotFound) (test: backend/internal/domain/category/service_test.go#TestCategoryService_CreateItem_TypeNotFound)
3. A description is plain text: it is trimmed, and it may hold at most 500 characters, counted as characters and not bytes. A NUL byte is refused. Empty means no description. (src: backend/internal/domain/category/service.go#cleanDescription) (test: backend/internal/domain/category/description_test.go#TestService_Description)
4. A new category, type or item is created with `Active` set to true. (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (test: backend/internal/domain/category/service_test.go#TestCategoryService_CreateCategory_Valid) (the test pins the category only)
5. Update writes the `Active` value it is given. The service does not change `Active` itself. (src: backend/internal/database/categorystore/categorystore.go#Store.UpdateCategory) (No test pins this.)
6. Deleting a category is refused with `ErrCategoryInUse` when tickets or SLA records use it. The store counts both first, and then a foreign-key violation on the delete is also refused with `ErrCategoryInUse`. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (test: backend/internal/server/handler_admin_data_integrity_test.go#TestDeleteCategory_RefusedKeepsItsFieldAssignments) (the endpoint test uses a category with a ticket and expects 409; it does not cover an SLA record alone.) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus) (the sentinel-to-409 mapping)
7. Deleting a type or an item is refused with `ErrTypeInUse` or `ErrItemInUse` when tickets use it. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteType) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteItem) (No test pins this.)
8. A delete that matches no row returns `ErrNotFound`. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory)
9. The store maps a missing parent to `ErrNotFound`, and the HTTP layer answers 404 for it. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound) (the test needs Postgres and is not run by this note's author)

## Edge cases

1. A description of 501 characters is refused. A description of 500 two-byte characters is accepted, because the count is in characters. (test: backend/internal/domain/category/description_test.go#TestService_Description)
2. A byte order mark or a next-line character at either end of a description is trimmed. (test: backend/internal/domain/category/description_test.go#TestService_Description)
3. Creating a type under a category that does not exist returns an error that wraps `ErrNotFound`. (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound)

## Who calls it

- `backend/internal/server/handler_admin_cti.go`: the admin category, type and item handlers (for example `Server.handleDeleteCategory`).
- `backend/internal/server/handler_tickets.go`, `backend/internal/server/handler_admin_credentials.go` and `backend/internal/server/respond.go` import the package. `respond.go#handleError` maps the sentinels to HTTP status.
- `backend/internal/server/server.go` holds the service, and `backend/cmd/server/main.go` builds it from `categorystore`.
- `backend/internal/mcp/server.go` lists categories through `catalogue.TreeFor`.
- `backend/internal/domain/catalogue/tree.go` reads the three lists through the `Lister` and `Resolver` interfaces, which `category.Service` satisfies.
- `backend/internal/database/categorystore/categorystore.go` implements `Store`.

## Tests

- `backend/internal/domain/category/service_test.go`: create and parent checks (`TestCategoryService_CreateType_CategoryNotFound`, `TestCategoryService_CreateItem_TypeNotFound`, and others).
- `backend/internal/domain/category/validation_test.go`: `TestService_BlankNameIsErrValidation` (six calls, create and update).
- `backend/internal/domain/category/trim_test.go`: `TestService_UpdateTrimsTheName`.
- `backend/internal/domain/category/description_test.go`: `TestService_Description` (a table over create and update at all three levels) and `TestService_CreateWithoutDescriptionIsNone`.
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
