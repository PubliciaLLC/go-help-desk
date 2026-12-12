---
title: Package catalogue
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/catalogue/**
design_sections:
  - CTI-Linked Group Management
migrations: []
openapi_tags:
  - Catalogue
aliases: [catalogue package, visibility levels package]
---
# Package catalogue

`backend/internal/domain/catalogue`

## Responsibility

The package holds one rule: which levels below the category a caller may see in the Category > Type > Item tree. Every surface that serves, accepts or returns a type or an item asks `VisibleLevels` and does not restate the rule. The package also builds the tree a caller may see (`TreeFor`), and answers the types of one category and the items of one type for that caller (`TypesOf`, `ItemsOf`). It does not write the tree, and it does not read the settings itself: the caller passes a reader.

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and two domain packages: `category` (the category, type and item types, and their errors) and `user` (the role type, for `WhoOfRole`). The allowed domain-to-domain edges are in [[layering-and-dependencies]].
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. The package does not import `viewer`: `TreeFor` takes the levels and a staff flag, not a viewer.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Who` | type | `Unknown` (the zero value), `Guest`, `Requester` and `Staff`. Staff includes administrators (src: backend/internal/domain/catalogue/catalogue.go#Who) |
| `WhoOfRole` | func | Maps an account role to `Staff` (administrator or staff) or `Requester` (any other role) (src: backend/internal/domain/catalogue/catalogue.go#WhoOfRole) |
| `Levels` | type | Two flags: `Types` and `Items`. The category is always visible (src: backend/internal/domain/catalogue/catalogue.go#Levels) |
| `Settings` | interface | The four reads `VisibleLevels` needs (src: backend/internal/domain/catalogue/catalogue.go#Settings) |
| `VisibleLevels` | func | The rule (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) |
| `Lister`, `Resolver` | interface | The lists the tree reads, and one parent lookup (src: backend/internal/domain/catalogue/tree.go#Lister) (src: backend/internal/domain/catalogue/tree.go#Resolver) |
| `CategoryNode`, `TypeNode` | type | A category with its visible types, and a type with its visible items. They marshal as the node with a `types` or `items` list added (src: backend/internal/domain/catalogue/tree.go#CategoryNode) |
| `Depth`, `DepthAll`, `DepthCategories`, `DepthTypes` | type, const | How many levels `TreeFor` returns (src: backend/internal/domain/catalogue/tree.go#Depth) |
| `TreeOpts` | type | `IncludeInactive` (honoured for staff only) and `Depth` (src: backend/internal/domain/catalogue/tree.go#TreeOpts) |
| `TreeFor` | func | The tree one caller may see (src: backend/internal/domain/catalogue/tree.go#TreeFor) |
| `TypesOf` | func | The types of one category for one caller (src: backend/internal/domain/catalogue/tree.go#TypesOf) |
| `ItemsOf` | func | The items of one type for one caller (src: backend/internal/domain/catalogue/tree.go#ItemsOf) |
| `categoryIsActive` | func | Whether a category is active. A category that does not exist counts as active, so the caller's list decides (src: backend/internal/domain/catalogue/tree.go#categoryIsActive) |

## Rules

1. Staff see every level. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/domain/catalogue/catalogue_test.go#TestVisibleLevels)
2. A requester sees types always, and items only while the users-show-items setting is on. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/domain/catalogue/catalogue_test.go#TestVisibleLevels)
3. A guest sees types only while guest submission is on and the guests-show-types setting is on. A guest sees items only when the guests-show-items setting is also on, and only while types are visible. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/domain/catalogue/catalogue_test.go#TestVisibleLevels)
4. An unknown caller, and any value that is not a caller kind, sees nothing below the category. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/domain/catalogue/catalogue_test.go#TestVisibleLevels_FailsClosed)
5. `WhoOfRole` maps an administrator and staff to `Staff`, and any other role, including an empty or unrecognised one, to `Requester`. (src: backend/internal/domain/catalogue/catalogue.go#WhoOfRole) (test: backend/internal/domain/catalogue/catalogue_test.go#TestWhoOfRole)
6. `TreeFor` lists retired nodes only for staff who ask for them. For anyone else it lists only active categories, types and items. (src: backend/internal/domain/catalogue/tree.go#TreeFor) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor)
7. `TreeFor` does not read a level the caller may not see. (src: backend/internal/domain/catalogue/tree.go#TreeFor) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor_DoesNotReadWhatItWillNotShow)
8. An empty list is an empty list, never null, at every level. (src: backend/internal/domain/catalogue/tree.go#TreeFor) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor_JSONShape)
9. `TypesOf` returns no types when the caller may not see types. For a non-staff caller it returns nothing under a retired category. (src: backend/internal/domain/catalogue/tree.go#TypesOf) (test: backend/internal/domain/catalogue/tree_test.go#TestTypesOf)
10. `ItemsOf` needs both the types and the items level, because an item hangs under a type. (src: backend/internal/domain/catalogue/tree.go#ItemsOf) (test: backend/internal/domain/catalogue/tree_test.go#TestItemsOf)
11. A store failure in `TreeFor`, `TypesOf` or `ItemsOf` is returned to the caller, so the caller answers 500 and does not serve children of a parent it could not check. (src: backend/internal/domain/catalogue/tree.go#TypesOf) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor_ReturnsAStoreFault) (test: backend/internal/domain/catalogue/tree_test.go#TestTypesOf_ParentLookupFaultIsReturned)

## Edge cases

1. A category that does not exist reads as one with no types, so an unknown ID is not told apart from an empty category. (src: backend/internal/domain/catalogue/tree.go#TypesOf) (src: backend/internal/domain/catalogue/tree.go#categoryIsActive) (test: backend/internal/domain/catalogue/tree_test.go#TestTypesOf)
2. A retired category is not walked for a non-staff caller, so nothing under it is offered. (src: backend/internal/domain/catalogue/tree.go#TypesOf) (test: backend/internal/domain/catalogue/tree_test.go#TestTypesOf)
3. `IncludeInactive` from a non-staff caller is ignored, not refused, and the caller is given active nodes only. The test case is named "a caller who may not ask for retired nodes is not given them". (src: backend/internal/domain/catalogue/tree.go#TreeFor) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor)

## Who calls it

- `backend/internal/server/server.go` calls `TreeFor`, `TypesOf`, `ItemsOf` and `VisibleLevels` for the catalogue routes, and `backend/internal/server/viewer.go` and `handler_tickets.go` read the levels.
- `backend/internal/server/handler_me.go` calls `WhoOfRole`. `backend/internal/server/handler_guest.go` uses the `Guest` kind.
- `backend/internal/mcp/server.go` calls `TreeFor` for the `list_categories` tool.
- `backend/internal/middleware/guestauth.go` carries the levels on a guest's request.
- `backend/internal/domain/viewer/viewer.go` holds the levels on a viewer. `backend/internal/domain/ticket/service.go` imports `Levels`.
- `backend/internal/domain/admin/service.go` and `settings.go` satisfy `Settings` by shape; they only mention `VisibleLevels` in comments.

## Tests

- `backend/internal/domain/catalogue/catalogue_test.go`: `TestVisibleLevels` (every combination of the four flags for each caller kind), `TestVisibleLevels_FailsClosed`, `TestWhoOfRole`.
- `backend/internal/domain/catalogue/tree_test.go`: `TestTreeFor`, `TestTreeFor_DoesNotReadWhatItWillNotShow`, `TestTreeFor_JSONShape`, `TestTreeFor_ReturnsAStoreFault`, `TestTypesOf`, `TestItemsOf`, `TestTypesOf_ParentLookupFaultIsReturned`.

## Chapters it serves

- [[cti-classification]]: the category, type and item model the tree shows.
- [[guest-access]]: the guest levels and the guest form.
- [[requester-view-and-visibility]]: the requester levels.
- [[viewer-layer]] and [[adr-0013-viewer-layer]]: the viewer that carries the levels.
- [[mcp-server]]: the `list_categories` tool.
- [[data-catalogue-and-groups]] for the tables the tree reads.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] The package is described in its own comment as the one rule every surface asks. The `Settings` interface is satisfied by `admin.Service` by shape, not by an import. A rebuild must keep the two in step by hand; no compile-time check links them.
