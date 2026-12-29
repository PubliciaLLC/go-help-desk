---
title: "Ticket classification (category, type and item)"
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/category/**
  - backend/internal/domain/catalogue/**
  - backend/internal/database/categorystore/**
  - backend/internal/server/handler_admin_cti.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/doors.go
  - backend/internal/domain/ticket/create_rules.go
  - backend/internal/domain/ticket/service.go
  - backend/queries/categories.sql
  - backend/queries/tickets.sql
  - frontend/src/pages/admin/CategoriesPage.tsx
  - frontend/src/components/ticket/ClassificationPanel.tsx
  - frontend/src/lib/ctiDescription.ts
design_sections:
  - Ticket Classification (Remedy-style Cascading)
migrations: ["000001", "000013", "000021", "000061", "000069", "000082"]
openapi_tags: ["Admin: Catalogue", "Catalogue", "Tickets"]
aliases: [CTI, cascading classification, categories types items, archive category]
---
# Ticket classification (category, type and item)

Every ticket is filed under a three-level tree: a category, optionally a type inside it, and optionally an item inside the type. Administrators keep the tree in **Admin → Tickets → Categories**. The Tickets hub holds Categories, Statuses, Tags, Custom Fields, Canned Responses and Routing as tabs. (src: frontend/src/lib/adminNav.tsx#ADMIN_HUBS) Requesters, guests and staff choose a path through it on the ticket forms. This chapter states the rules for the tree, for the choice a person makes, for reclassifying a ticket, and for deleting and archiving a node. Who may manage which groups under a node is in [[cti-linked-groups]]. Who may see which tickets is in [[groups-and-scope]].

**Spec:** `DESIGN.md`, section "Ticket Classification (Remedy-style Cascading)", with its "Descriptions (1.3.0)", "Which levels of the tree a caller sees (1.3.0, #711)" and "Audit" paragraphs. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the three-level tree and its tables, the catalogue reads, the admin create, edit, archive and delete of nodes, the descriptions, the check a new or changed classification must pass, the requester, guest and staff rules for which levels may be chosen, and reclassifying an open ticket.
Out: the group a classification routes to ([[cti-linked-groups]]); the scope a staff member may see ([[groups-and-scope]]); custom field placement on a node ([[custom-fields]]); the ticket columns ([[data-tickets]]); the status and lifecycle of a ticket ([[ticket-lifecycle]]); the settings that switch levels on for requesters and guests ([[settings-keys]]).

## Concepts

- [[glossary#CTI]]: the category, type and item tree, and the three ids a ticket carries.
- **Category**: the top level. Required on every ticket. Table `categories`.
- **Type**: the second level, under one category. Optional. Table `types`.
- **Item**: the third level, under one type. Optional. Table `items`. An item has no category column; its category is its type's.
- **Archived** (`active = false`): a node that nobody may newly file under or move a ticket into. It stays in the tree and keeps the tickets already in it. Archive and restore are the same `active` flag. See [[data-catalogue-and-groups]].
- **Description**: optional plain text, at most 500 characters, shown under the chooser. Migration 000069 added it.
- **Level visible to a caller**: which of the type and item levels a caller may read and choose. Computed once per request by `catalogue.VisibleLevels` (see Rules).
- **not_offered**: the warning a requester gets when a level they may not choose was sent and dropped.

## Data

| Table | Role here | Data note |
|---|---|---|
| `categories` | the top node; `active`, `sort_order`, `description` | [[data-catalogue-and-groups#categories]] |
| `types` | the second node; `category_id` is its parent | [[data-catalogue-and-groups#types]] |
| `items` | the third node; `type_id` is its parent | [[data-catalogue-and-groups#items]] |
| `tickets` | `category_id`, `type_id`, `item_id`: the classification of a ticket, with RESTRICT foreign keys and a composite key `tickets_type_category_fk` | [[data-tickets]] |
| `custom_field_assignments` | rows on a node are removed with it, in the same statement | [[data-custom-fields]] |
| `canned_responses`, `group_scopes`, `sla_policies` | rows that name a category or type; removed with a deleted category or type (see Rules) | [[data-catalogue-and-groups]], [[data-sla]] |

Column facts from the migrations, which a rebuilder needs:

- `categories`, `types` and `items` each have `id uuid` (default `gen_random_uuid()`), `name text NOT NULL`, `sort_order integer NOT NULL DEFAULT 0` and `active boolean NOT NULL DEFAULT TRUE`. The `types` and `items` rows also carry their parent id, `NOT NULL`, with `ON DELETE CASCADE`. (src: backend/internal/database/migrations/000001_init.up.sql:31) (src: backend/internal/database/migrations/000001_init.up.sql:40) (src: backend/internal/database/migrations/000001_init.up.sql:48)
- `name` has no uniqueness constraint on any of the three tables. (src: backend/internal/database/migrations/000001_init.up.sql:33)
- Migration 000069 adds `description text NOT NULL DEFAULT ''` to all three tables, each with a CHECK `char_length(description) <= 500`. It rewrites no row. (src: backend/internal/database/migrations/000069_cti_description.up.sql:19) (src: backend/internal/database/migrations/000069_cti_description.up.sql:21) (src: backend/internal/database/migrations/000069_cti_description.up.sql:23)
- Migration 000013 adds the unique key `types_category_id_id_key (category_id, id)` and the composite foreign key `tickets_type_category_fk (category_id, type_id) -> types (category_id, id)`. The composite key has no ON DELETE clause, so it is NO ACTION. An item has no such key: nothing in the schema ties `tickets.item_id` to the item's own type. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:14) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:22)
- A ticket's `category_id` is RESTRICT, `type_id` and `item_id` are RESTRICT. A node a ticket names cannot be deleted by SQL. (src: backend/internal/database/migrations/000001_init.up.sql:114) (src: backend/internal/database/migrations/000001_init.up.sql:115) (src: backend/internal/database/migrations/000001_init.up.sql:116)
- Indexes: the three tables have only their primary keys (plus `types_category_id_id_key`). `tickets` has indexes on `category_id` (migration 000021) and a partial index on `type_id` with `WHERE type_id IS NOT NULL` (migration 000061). `items` has no index on `type_id`. (src: backend/internal/database/migrations/000061_ticket_type_index.up.sql:11)

## Rules

Each rule names what the code does. Where the spec states the same rule, it is cited as well.

1. The tree has three levels. A type belongs to one category and an item belongs to one type. A ticket carries a category, and a type and an item only when chosen. The category is required. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")
2. A category is required on every new ticket. A request without `category_id` is refused with "category_id is required". (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate)
3. Setup creates the first category when none exists, and never a second one on a retry. (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (test: backend/internal/server/setup_first_category_test.go#TestSetup_DoesNotAddASecondCategoryOnRetry)
4. A category, type or item name is trimmed, and a blank name, or one containing a NUL character, is refused as a validation error (400 `bad_request`). (src: backend/internal/domain/category/service.go#Service.CreateCategoryWithDescription) (src: backend/internal/domain/category/service.go#Service.UpdateType) (test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_ClientErrors)
5. Creating a type or an item checks that its parent exists first. A missing parent is `404 not_found`, not a foreign-key error. (src: backend/internal/domain/category/service.go#Service.CreateTypeWithDescription) (src: backend/internal/database/categorystore/categorystore.go#Store.CreateType) (test: backend/internal/database/fkmapping_test.go#TestCategoryStore_CreateUnderMissingParent_IsErrNotFound)
6. The admin routes check the whole path. `/categories/{id}/types/{typeId}/items/{itemId}` answers 404 unless each id exists and belongs to the one before it. (src: backend/internal/server/handler_admin_cti.go#Server.resolveCTIPath) (src: backend/internal/server/handler_admin_cti.go#Server.verifyCTIPath)
7. The admin update of a type ignores a `category_id` in its body, and the update of an item ignores a `type_id`. A node never moves to another parent through these routes. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateType) (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateItem)
8. Archive and restore are a `PATCH` with `active` set to false or true, on a category, a type or an item. Archiving a node does not change its children: their `active` flags are left alone. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateCategory) (src: backend/internal/database/categorystore/categorystore.go#Store.UpdateCategory) (test: backend/internal/domain/catalogue/tree_test.go#TestItemsOf)
9. Nobody may newly file a ticket under an archived category, type or item. That covers staff and administrators, and the REST, MCP and guest doors. The check names the archived level in its 400 answer ("type_id is not an active type", for example). (src: backend/internal/domain/ticket/service.go#Service.refuseArchivedPick) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_NobodyCanFileIntoAnArchivedNode) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_MCPAndGuestAreRefusedToo)
10. Nobody may newly reclassify a ticket into an archived node. (src: backend/internal/domain/ticket/service.go#Service.ValidateCTI) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_NobodyCanReclassifyIntoAnArchivedNode)
11. Only the level being picked is checked. A ticket that already sits in an archived node keeps it through an edit that leaves that level alone, and the check reads the level that changed. (src: backend/internal/domain/ticket/service.go#Service.refuseArchivedPick) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_ATicketAlreadyThereKeepsIt) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_OnlyTheLevelThatChangedIsChecked)
12. A classification must hang together. The category must exist, the type must belong to the category, and the item must belong to the type. An item with no type is refused. The answer is 400 `bad_request`. A reclassification, and any item that does not fit, answers "type_id and item_id must belong to the category and to each other". A create through the door answers "type_id does not belong to category_id" for a type of another category, because the door's own check runs first. An unknown category answers "category_id is not a category on this help desk", or for a requester "category_id is not an active category". (src: backend/internal/domain/ticket/service.go#Service.validateClassification) (src: backend/internal/domain/ticket/service.go#Service.doorPick) (src: backend/queries/tickets.sql:57) (test: backend/internal/server/admin_edit_isolation_test.go#TestUpdateTicket_ReclassificationIsCheckedToo) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOn_HostileIdsAreRefusedBeforeANumberIsSpent)
13. A classification is checked before a tracking number is taken, so a refused ticket spends no number. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOn_HostileIdsAreRefusedBeforeANumberIsSpent)
14. A requester's new ticket must name an active category, and an active type when it names one. An item the requester names must be active too. This is checked by `doorPick` and by the archive check, before the create. (src: backend/internal/domain/ticket/service.go#Service.doorPick) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOn_StillHeldToAnActiveCategory)
15. Which levels a requester may choose depends on the Items switch. The type level is always open to a registered requester. The item level is open only while `users_show_items` is on. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/domain/catalogue/catalogue_test.go#TestVisibleLevels)
16. For a requester, an item that is not open to them is dropped from the ticket, and the answer carries the warning `not_offered` for `item_id`. The ticket is still created. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/create_rules.go#ReasonNotOffered) (test: backend/internal/server/handler_create_door_test.go#TestCreate_RequesterItemWarningWhileItemsOff)
17. Staff and administrators choose any level, and are never warned about a level they sent. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (test: backend/internal/server/handler_create_door_test.go#TestCreate_StaffItemIsNeverWarned)
18. A guest's type and item are read only for the levels the guest may see. A level not shown is not read at all, so an id sent for it is ignored, a malformed one included. A malformed id for a shown level is a 400. (src: backend/internal/server/handler_guest.go#guestPick) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestOff_TypeAndItemAreIgnored)
19. The guest's levels are the same policy as everyone's, read through `VisibleLevels`: a guest sees types only while guest submission and `guests_show_types` are on, and items only while `guests_show_items` is on as well. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestLevelsAreDependent)
20. The catalogue lists return only the active nodes to anyone who is not staff. A list under a retired parent is empty for a non-staff caller. The walk never reads the children of a node it will not show. (src: backend/internal/domain/catalogue/tree.go#TreeFor) (src: backend/internal/domain/catalogue/tree.go#TypesOf) (src: backend/internal/domain/catalogue/tree.go#ItemsOf) (test: backend/internal/domain/catalogue/tree_test.go#TestTreeFor_DoesNotReadWhatItWillNotShow) (test: backend/internal/server/catalogue_archived_parent_test.go#TestCatalogue_ArchivedParentServesNoChildrenToNonStaff)
21. Staff and administrators see archived nodes in the catalogue lists, so they can classify old tickets. Archived nodes are never offered for a new pick. (src: backend/internal/server/server.go#Server.handleListPublicCategories) (src: backend/internal/domain/catalogue/tree.go#TreeOpts) (test: backend/internal/server/catalogue_visibility_test.go#TestCatalogue_ArchivedRowsAreStaffOnly) (test: backend/internal/server/mcp_categories_inactive_test.go#TestMCP_ListCategoriesIncludeInactiveIsForStaff)
22. A reclassification is a `PATCH /api/v1/tickets/{id}` with `category_id`. It replaces the whole classification: an absent `type_id` or `item_id` clears that level. A `type_id` or `item_id` sent without `category_id` has no effect. (src: backend/internal/server/handler_tickets.go#Server.handleUpdateTicket) (src: docs/api/openapi.yaml#updateTicket)
23. Only staff and administrators may reclassify. A requester or a guest is refused. The capability cell for a staff member is "in scope", which means the ticket must also be visible to them. (src: backend/internal/domain/ticket/service.go#Service.ValidatePatch) (src: backend/internal/domain/capability/table.go#buildTable)
24. A reclassification is refused, for every role, when the ticket is Resolved or Closed. A request that also moves the ticket to an open status passes, because the status step runs first; a request that moves it to a finished status is refused. The answer is 409 `ticket_closed`. (src: backend/internal/domain/ticket/service.go#Service.ValidateReclassify) (src: backend/internal/domain/ticket/service.go#Service.classifyInTx) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_tickets_reclassify_audit_test.go#TestUpdateTicket_Reclassify_RefusedOnResolvedAndClosedHTTP)
    > [!question] No test pins the reopen case. The cited test pins the refusal for staff and administrators, and the refusal when the request leaves the ticket finished; its reopen case is a comment, not an assertion. Whether a Closed ticket may be moved to an open status at all is decided by the status rule ([[ticket-lifecycle]]), not by this check.
25. A reclassification that changes something writes one `classified` audit entry and raises `ticket.classified`, in the same transaction. A reclassification that changes nothing writes nothing. (src: backend/internal/domain/ticket/service.go#Service.classifyInTx) (test: backend/internal/server/handler_tickets_reclassify_audit_test.go#TestUpdateTicket_Reclassify_IsAuditedHTTP) (test: backend/internal/server/handler_audit_names_classified_test.go#TestAuditNames_ClassifiedEntryNamesCategoryTypeAndItem)
26. A reclassification that changes the category re-matches the ticket's SLA policy in the same transaction. A change of type or item alone does not. (src: backend/internal/domain/ticket/service.go#Service.classifyInTx) (test: backend/internal/database/reclassify_sla_test.go#TestReclassify_RematchesAndAuditsAgainstRealRows)
27. Deleting a category, type or item is refused with `409` and the code `category_in_use`, `type_in_use` or `item_in_use` when tickets name it. The message says how many tickets. A category is also refused while an SLA record names one of its policies. The store counts first, and a foreign-key violation from a ticket filed in the gap maps to the same answer. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteType) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteItem) (test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_ClientErrors) (test: backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord)
28. Deleting a category removes its types, their items, its group scopes, its canned responses and its SLA policies, and the custom field assignments on all of them, in one statement. Deleting a type removes its items and their assignments the same way. The assignments are removed and audited in SQL, one `custom_field_detached` entry each. (src: backend/queries/categories.sql:15) (src: backend/queries/categories.sql:76) (src: backend/queries/categories.sql:123) (test: backend/internal/server/handler_custom_field_audit_test.go#TestDeleteCTINode_AuditsEachRemovedAttachment) (test: backend/internal/database/categorystore/provenance_test.go#TestAuditProvenance_CategoryNodeDeleteRecordsIt)
29. A description is optional. It is trimmed of white space and of the byte order mark, counted in characters (not bytes), and refused above 500 characters with a validation error. A NUL character is refused. The database CHECK is the backstop. (src: backend/internal/domain/category/service.go#cleanDescription) (src: backend/internal/domain/category/service.go#MaxDescription) (test: backend/internal/domain/category/description_test.go#TestService_Description) (test: backend/internal/database/cti_description_test.go#TestCategoryStore_DescriptionCheckRefusesTooLong) (test: backend/internal/database/migration_000069_cti_description_test.go#TestMigration069_CTIDescription)
30. A description is plain text. It is never parsed as HTML or Markdown; the chooser shows it as a text node beneath the selector. (src: frontend/src/components/ticket/CtiDescription.tsx#CtiDescription) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")
31. The chooser shows one description: the most specific chosen level that has one (item, then type, then category). The rule is one pure function. (src: frontend/src/lib/ctiDescription.ts#mostSpecificDescription) (test: frontend/src/lib/ctiDescription.test.ts#"shows nothing before a category is chosen")
32. A description is served with its row to any caller who may list the row's level. The catalogue, the admin routes and MCP `list_categories` all carry the `description` field. (src: backend/internal/domain/catalogue/tree.go#TreeFor) (test: backend/internal/server/handler_cti_description_test.go#TestCatalogue_ListsCarryDescription) (test: backend/internal/server/handler_cti_description_test.go#TestMCP_ListCategoriesCarriesDescription)
33. Archiving, restoring and deleting a category, type or item writes one entry each (`<entity>_archived`, `<entity>_restored`, `<entity>_deleted`, with `cti_path` and `active`), in the same transaction as the change and under the row lock. An archive or restore writes only on a change of `active`; a refused delete writes nothing. Creating, renaming, and editing a description or sort order write no audit entry. (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) (src: backend/internal/domain/category/audit.go#DeletedEntry) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)") (test: backend/internal/domain/category/audit_test.go#TestActiveChangeEntry) (test: backend/internal/domain/category/audit_test.go#TestDeletedEntry)
34. A restricted session (a sign-in that finished its first step, on an account that holds a second factor, where the session did not prove the factor the account holds now: it verified none, or the TOTP or passkey it used has since been replaced or removed; an SSO sign-in and a sign-in still owing its second step are never restricted, `auth.Restricted`) is refused every signed-in route in the REST table below, and every MCP tool, with `403 mfa_cleanup_required` before the checks in rules 1 to 33 run. The cleanup gate sits ahead of routing in `Server.buildRouter`, and ahead of the MCP tools in `Server.ProtectMCP`. The guest route `POST /api/v1/guest/tickets` is on the cleanup allow list: the gate admits it, and the handler answers it as the anonymous guest form (only while guest submission is on) without acting on the session. No other route in the table is on the list. `GET /api/v1/categories` and its children are listed in the table as open to a guest, but they are not on the list, so a restricted session is refused them while its guest create is admitted. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession)
35. A category, type or item `sort_order` must fit a signed 32-bit integer (-2147483648 to 2147483647), because the column is `integer`. A value outside it is refused with a validation error (400 `bad_request`) on create and on update of each level, where it would otherwise wrap round silently (#581). (src: backend/internal/domain/category/service.go#checkSortOrder) (test: backend/internal/domain/category/validation_test.go#TestService_SortOrderOutOfRangeIsErrValidation)

## Edge cases

1. A requester sends an `item_id` while Items is off. The item is dropped, the ticket is created, and the answer warns `not_offered` for `item_id`. (test: backend/internal/server/handler_create_door_test.go#TestCreate_RequesterItemWarningWhileItemsOff)
2. A requester sends a made-up `item_id` while Items is off. It is dropped without being checked, and the ticket is created. (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOff_ItemIsIgnoredTypeIsKept)
3. A requester names a type of another category, or an archived type. The answer is 400. (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOff_ItemIsIgnoredTypeIsKept)
4. A requester files under a category that has been archived. The answer is 400. (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOn_StillHeldToAnActiveCategory)
5. A staff member files under a retired type. The answer is 400: nobody newly files under an archived node. (test: backend/internal/server/reporter_limits_test.go#TestCreateTicket_AReporterIsHeldToTheRoleTable)
6. A ticket filed while its type was active stays in that type after the type is archived. An edit that leaves the type alone is not refused. (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_ATicketAlreadyThereKeepsIt)
7. A staff or administrator follow-up of a closed ticket copies a classification that has been archived since, and is not refused for the archived level, because only a new pick is checked. A requester's or a guest's follow-up drops an archived type or item silently, keeping the levels that remain, and is refused when the category is archived. (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (src: backend/internal/server/handler_tickets.go#Server.requesterClassificationOpen) (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_AFollowUpCopiesTheArchivedClassification)
8. A reclassification sends an `item_id` from another type, or an item with no type. The answer is 400 and nothing changes. (test: backend/internal/server/admin_edit_isolation_test.go#TestUpdateTicket_ReclassificationIsCheckedToo)
9. A reclassification of a Resolved or Closed ticket is refused with 409 `ticket_closed`, unless the same request reopens it to an open status (Rule 24). (test: backend/internal/server/handler_tickets_reclassify_audit_test.go#TestUpdateTicket_Reclassify_RefusedOnResolvedAndClosedHTTP) No test pins the reopen case.
10. A reclassification sends `category_id` alone. The type and the item are cleared, because an absent level is written as absent. (src: backend/internal/server/handler_tickets.go#Server.handleUpdateTicket) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")
    > [!question] No test pins this. The clearing is documented in docs/api/openapi.yaml#updateTicket; a test would make it a rule.
11. A reclassification sends `type_id` without `category_id`. The type is ignored and nothing changes. (src: docs/api/openapi.yaml#updateTicket)
    > [!question] No test pins this. Is a silent no-op the intended answer, or should the request be refused?
12. An administrator's update of a type sends a different `category_id`. The field is ignored and the type stays under its category. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateType)
    > [!question] No test pins this.
13. An administrator creates a type or an item under an archived parent. The create is not refused. The new node is hidden from non-staff, because the parent check hides its children. (src: backend/internal/domain/category/service.go#Service.CreateTypeWithDescription)
    > [!question] No test pins this. Should the create be refused, as a new pick under an archived node is?
14. Two categories, two types under one category, or two items under one type may share a name. (src: backend/internal/database/migrations/000001_init.up.sql:33)
    > [!question] No test pins this, and the schema and the service both allow it. Is it intended?
15. A description of exactly 500 characters is stored, and 501 is refused with 400. A padded value counts its trimmed length. (test: backend/internal/domain/category/description_test.go#TestService_Description)

## Flows

A node's lifecycle. Create, archive, restore and delete are the only writes the admin routes make to a node. (src: backend/internal/server/handler_admin_cti.go#Server.handleUpdateCategory) (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteCategory)

```mermaid
stateDiagram-v2
    [*] --> Active: create (active true)
    Active --> Archived: PATCH active false
    Archived --> Active: PATCH active true
    Active --> [*]: DELETE, no ticket names it
    Archived --> [*]: DELETE, no ticket names it
```

Caption: the states of a category, type or item, and the edges the admin routes make. A delete is refused while a ticket names the node, whatever its state. (src: backend/internal/database/categorystore/categorystore.go#Store.DeleteType)

How a new ticket's classification is checked, in the order the door runs it. The classification is judged before the custom fields, so a retired node does not reveal which fields it holds. (src: backend/internal/server/doors.go#Server.CreateTicket)

```mermaid
sequenceDiagram
    participant C as Caller (requester, staff or guest)
    participant D as Server.CreateTicket
    participant V as ShapeCreate
    participant T as ticket.Service
    participant DB as ticketstore
    C->>D: create (category, type, item)
    D->>V: shape by viewer levels
    V-->>D: item dropped and warned for a requester whose Items is off
    D->>D: Idempotency-Key lookup (a replay answers here)
    D->>T: ValidateClassification
    T->>T: doorPick (requester: active category and type)
    T->>DB: CategoryExists, CTIIsCoherent
    T->>DB: ArchivedCTINode (highest level first)
    T-->>D: ok, or 400 bad_request
    D->>D: CheckCreation (custom fields)
    D->>D: Routing (group for the category and type)
    D->>T: Create (validates again, then takes the number)
```

Caption: the create door's order for a classification. The Idempotency-Key lookup sits after the shape and before the classification, so a replay writes and spends nothing (see [[ticket-lifecycle]]). (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/domain/ticket/service.go#Service.validateClassification)

## Interfaces

### REST

Catalogue reads (the public tree). A level the caller may not see answers `200 []`, the same as an empty list. (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")

| Method | Path | OpenAPI operationId | Who may call (capability row) |
|---|---|---|---|
| GET | `/api/v1/categories` | listPublicCategories | A session, any role, or a guest while guest submission is on. A key needs `tickets:read`. Archived rows for staff only (CatalogueCategories, CatalogueArchived). |
| GET | `/api/v1/categories/{id}/types` | listPublicTypes | As above; a guest needs `guests_show_types`, a requester always (CatalogueTypes). |
| GET | `/api/v1/categories/{id}/types/{typeId}/items` | listPublicItems | As above; a guest needs `guests_show_items` on top of types, a requester needs `users_show_items` (CatalogueItems). |
| GET | `/api/v1/tickets/fields` | resolveFieldsForCTI | Any caller of the form (FieldsForm). Resolved for the levels the caller may see. |
| POST | `/api/v1/tickets` | createTicket | A requester, staff or administrator with a session, or a key with `tickets:write` (TicketCreate, TicketCreateType, TicketCreateItem). |
| POST | `/api/v1/guest/tickets` | guestCreateTicket | A guest, only while guest submission is on (TicketCreate, TicketCreateType, TicketCreateItem). |
| PATCH | `/api/v1/tickets/{id}` | updateTicket | Staff and administrators, for `category_id` (`#cti`, TicketReclassify). Requesters are refused. |
| GET | `/api/v1/admin/categories` | listCategories | Administrators (AdminOther). A key needs `categories:read`. Includes archived rows. |
| POST | `/api/v1/admin/categories` | createCategory | Administrators, session or a key with `categories:write` (AdminOther). |
| GET, PATCH, DELETE | `/api/v1/admin/categories/{id}` | getCategory, updateCategory, deleteCategory | Administrators (AdminOther). |
| GET, POST | `/api/v1/admin/categories/{id}/types` | listTypes, createType | Administrators (AdminOther). |
| PATCH, DELETE | `/api/v1/admin/categories/{id}/types/{typeId}` | updateType, deleteType | Administrators (AdminOther). |
| GET, POST | `/api/v1/admin/categories/{id}/types/{typeId}/items` | listItems, createItem | Administrators (AdminOther). |
| PATCH, DELETE | `/api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}` | updateItem, deleteItem | Administrators (AdminOther). |

The admin routes sit under `adminRouter`, which requires the administrator role and MFA for every route in it. (src: backend/internal/server/routes.go#Server.adminRouter) The category routes take the `categories` credential resource, and so a key with `categories:write` may create, edit and delete nodes. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/auth/scope.go#ResourceCategories) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) The policy table in that test records `categories:write` for these routes.

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|
| `list_categories` | GET `/api/v1/categories` and its children | Any signed-in user. Requesters get the types and items their levels allow; `include_inactive` is honoured for staff only. (src: backend/internal/mcp/server.go#Server.handleListCategories) |
| `create_ticket` (`category_id`, `type_id`, `item_id`) | POST `/api/v1/tickets` | The same rules as the REST create; a requester's unavailable level is reported as not_offered. (src: backend/internal/mcp/server.go#Server.handleCreateTicket) |
| `list_ticket_fields` | GET `/api/v1/tickets/fields` | Any signed-in user. |

No MCP tool reclassifies a ticket. The capability table says so. (src: backend/internal/domain/capability/table.go#buildTable)

### UI

- `/admin/categories`: the Admin → Tickets → Categories editor, `frontend/src/pages/admin/CategoriesPage.tsx#CategoriesPage`. Create, edit, archive and restore, delete, the description field, the group subsections (see [[cti-linked-groups]]) and the custom field subsections, where each assignment has four boxes: "Show on new-ticket form", "Required" (disabled while the field is not shown on the new-ticket form), "Required to resolve" and, on a category only, "Offer to guests" (disabled until the field is shown on the new-ticket form, and for a staff-only field; a box already on can still be turned off) (see [[custom-fields]]). The rows are reordered by dragging or from the keyboard (`SortableList`): each row's new position is written, the list is read again when every write has answered, and a refused write is said above the list. The reorder handles and the remove-group and remove-assignment buttons take their size from `frontend/src/components/admin/touchTargets.ts` (`TOUCH_SIZE`, `ROW_BTN`). The route requires an administrator. (src: frontend/src/router.tsx#adminCategoriesRoute)
- `/tickets/new`: the Category, Type and Item selectors and the description text, `frontend/src/pages/NewTicketPage.tsx`. The Item selector shows only when the server says the caller may choose one.
- The reclassify card on a ticket: `frontend/src/components/ticket/ClassificationPanel.tsx#ClassificationPanel`. Shown in edit mode to staff and administrators only. A change of category clears the type and item.
- The description under a selector: `frontend/src/components/ticket/CtiDescription.tsx#CtiDescription`, using `frontend/src/lib/ctiDescription.ts#mostSpecificDescription`.

![Categories page with Hardware expanded, showing its description, its IT Support group, its custom field slot and the Laptop, Printer and Monitor types](../../assets/screenshots/06-admin-categories.png)

*Screen: categories, signed in as Alex Rivera (admin), main seed. Shot 06-admin-categories.png, captured at 7ca7e671078d.*

![Categories list with Desk phones marked Archived and the other top-level categories active](../../assets/screenshots/33-admin-categories-archive.png)

*Screen: categories with an archived category, signed in as Alex Rivera (admin), extras seed. Shot 33-admin-categories-archive.png, captured at 7ca7e671078d.*

![Category, type and item selectors on the new ticket form, with the Laptop type description shown beneath them](../../assets/screenshots/54-new-ticket-cti-description.png)

*Screen: new ticket with a category description, signed in as Jordan Blake (staff), extras seed. Shot 54-new-ticket-cti-description.png, captured at 7ca7e671078d.*

![Category description editor for Laptop, with its text and a count of 108 of 500 characters](../../assets/screenshots/55-admin-category-description.png)

*Screen: category description editor, signed in as Alex Rivera (admin), extras seed. Shot 55-admin-category-description.png, captured at 7ca7e671078d.*

## Configuration

Settings keys this part reads (see [[settings-keys]]). All three are booleans. An absent row is `false`, except on an upgraded install: migration `000082_cti_levels_on_upgrade` stores `true` for all three when a person (a non-service account) already exists, so an install upgraded from 1.2 keeps the levels 1.2 served, and a fresh install, which migrates with no users, starts with all three off. A value already stored wins (`ON CONFLICT DO NOTHING`), and the down step is a no-op. A request that builds a viewer, a guest's included (`guestLevels`), reads them in one `admin.Snapshot`, where a failed read answers 500. Only `GET /site` and the signed-in profile (`meView`) call `levelsOf`, which reads them with `admin.Service.GetBool`, where a failed read is `false`. (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_ShowLevelsOnUpgrade) (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/server/server.go#Server.levelsOf) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")

- `users_show_items`: a registered requester may see and choose the item level. Off by default. (src: backend/internal/domain/admin/settings.go#KeyUsersShowItems)
- `guests_show_types`: a guest sees and chooses the type level, while guest submission is on. Off by default. (src: backend/internal/domain/admin/settings.go#KeyGuestsShowTypes)
- `guests_show_items`: a guest sees and chooses the item level. It needs `guests_show_types` and guest submission on. The effective value is computed by `VisibleLevels`, so a stored `true` with types off reads as off. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestLevelsAreDependent)

The three are session-only: an administrator's API key that holds `settings:write` (a scope no key minted today holds) and sends one is refused with `403 session_required`, any other administrator's key with `403 insufficient_scope`, and a staff member's key or an OAuth client with `403 forbidden`, because `PATCH /admin/settings` checks the administrator role first and its service user is never an administrator. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/handler_visibility_settings_test.go#TestVisibilitySettings_AreSessionOnly)

Environment variables: none. This part reads no `GHD_` setting.

## Events and audit

- Event `ticket.classified` is raised by a reclassification that changes something. (src: backend/internal/domain/notification/notification.go#EventTicketClassified) (see [[events-and-outbox]])
- Audit action `classified` on entity `ticket`, written by a reclassification, with the ids before and after. (src: backend/internal/domain/ticket/service.go#Service.classifyInTx) (see [[audit]])
- Audit action `custom_field_detached` on entity `custom_field`, one per custom field assignment removed when a category, type or item is deleted. (src: backend/queries/categories.sql:123) (test: backend/internal/server/handler_custom_field_audit_test.go#TestDeleteCTINode_AuditsEachRemovedAttachment)
- Audit actions `category_archived`, `category_restored`, `category_deleted` (and the `type_` and `item_` forms), on entity `category`, `type` or `item`, with `cti_path` and `active`, written by the store in the change's transaction (rule 33). A failed audit write fails the change with 500. Creating, renaming and editing a description or sort order write none. (src: backend/internal/domain/category/audit.go#ActiveChangeEntry) (src: backend/internal/domain/category/audit.go#DeletedEntry) (src: backend/internal/database/categorystore/audit.go#Store.inTx) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)") (test: backend/internal/domain/category/audit_test.go#TestActiveChangeEntry)
- Settings writes for the three level switches are not audited, like the other plain settings. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")

## Security notes

- **Descriptions are public text.** While guest submission is on, anyone can read the description of every active category, and of every active type and item the guest form shows. The admin form says so. (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)") A description is a plain text node, never HTML (Rule 30).
- **Levels are decided in one place.** `catalogue.VisibleLevels` is the only rule. Every surface calls it, so a surface cannot show a level the policy hides. (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels)
- **A requester's ticket does not carry an item the requester may not see.** The item id is removed from the ticket object for a requester whose Items level is off. (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (test: backend/internal/domain/ticket/requester_levels_test.go#TestFilterForViewer_WithoutItemsTheRequesterGetsNoItem)
- **Archive is not a deletion.** An archived node keeps its tickets, and staff can still classify old work under it. Requesters and guests see no archived row. (src: backend/internal/server/server.go#Server.handleListPublicCategories)
- **A machine credential with `categories:write` can change the tree.** The tree is instance configuration, and a key that owned it could rename or delete a node that tickets use (the delete is refused while tickets name it). The key acts with its owner's role. (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Credential Scopes")

## Tests that pin it

- `backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_NobodyCanFileIntoAnArchivedNode`: a staff or administrator credential is refused a new ticket under each archived level, and an active tree is still accepted.
- `backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_OnlyTheLevelThatChangedIsChecked`: a reclassification that keeps an archived type and adds an active item passes.
- `backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_MCPAndGuestAreRefusedToo`: the archive rule holds on MCP and on the guest form.
- `backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOff_ItemIsIgnoredTypeIsKept`: a requester's item is not kept while Items is off, a made-up item is ignored, and an archived type is a 400.
- `backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOn_HostileIdsAreRefusedBeforeANumberIsSpent`: a refused classification writes no ticket and spends no tracking number.
- `backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_GuestLevelsAreDependent`: items on with types off is items off, and the stored value is kept.
- `backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_ClientErrors`: the 400, 404 and 409 answers of the admin CTI routes.
- `backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_DeleteCategory_BlockedBySLARecord`: a category with an SLA record is refused with 409 `category_in_use`.
- `backend/internal/server/handler_admin_clienterrors_cti_test.go#TestAdminCTI_InUseMessageCarriesTheCount`: the 409 message names the count.
- `backend/internal/domain/catalogue/catalogue_test.go#TestVisibleLevels`: the levels for staff, a requester and a guest.
- `backend/internal/domain/catalogue/tree_test.go#TestItemsOf`: items under a retired type or category are not listed for a non-staff caller.
- `backend/internal/domain/catalogue/tree_test.go#TestTreeFor_DoesNotReadWhatItWillNotShow`: the tree does not read the level the caller may not see.
- `backend/internal/server/handler_tickets_reclassify_audit_test.go#TestUpdateTicket_Reclassify_IsAuditedHTTP`: a reclassification writes the audit entry.
- `backend/internal/database/reclassify_sla_test.go#TestReclassify_RematchesAndAuditsAgainstRealRows`: a reclassification re-matches the SLA and audits it in the same transaction.
- `backend/internal/database/cti_description_test.go#TestCategoryStore_DescriptionCheckRefusesTooLong`: the 500-character CHECK refuses a longer value.
- `backend/internal/database/migration_000069_cti_description_test.go#TestMigration069_CTIDescription`: the migration adds the three columns with the CHECK.
- `backend/internal/domain/category/description_test.go#TestService_Description`: trimming, the character count and the NUL refusal.
- `backend/internal/server/handler_cti_description_test.go#TestAdminCTI_DescriptionRoundTrip`: a description survives the admin round trip.
- `backend/internal/server/handler_custom_field_audit_test.go#TestDeleteCTINode_AuditsEachRemovedAttachment`: each assignment removed by a node delete is audited.

## Rebuild checklist

- [x] C1 Tables listed and linked: `categories`, `types`, `items`, the classification columns of `tickets`.
- [x] C2 Routes listed with operationId and the capability row.
- [x] C3 MCP twins listed: `list_categories`, `create_ticket`, `list_ticket_fields`. No reclassify tool.
- [x] C4 Settings keys linked: `users_show_items`, `guests_show_types`, `guests_show_items`. No environment variables.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit actions listed; the absent audit is stated.
- [x] C7 UI pages and components named by path.
- [x] C8 Pinning tests named; untested rules are marked.
- [x] C9 Related ADRs linked: [[adr-0013-viewer-layer]], [[adr-0023-closed-is-terminal]].
- [x] C10 Open questions flagged, not guessed.
- [x] C11 Every rule a rebuilder needs is stated in this note.
- [x] Feature-specific: the category, type and item tree and its parent checks; archive, which is an `active` flag with no cascade; the three-level description rule; the requester and guest level policy; the archived-pick rule; the composite key on the type; the reclassify rules, including the SLA re-match and the closed-ticket refusal; the delete refusals and cascades with their audit entries.

## Open questions

> [!question] Items have no index on `type_id`, and the cascade from a type reads `items` without one. Is that acceptable at the expected size? (src: backend/internal/database/migrations/000001_init.up.sql:48)

> [!question] CTI node creates and edits are not audited (archives, restores and deletes are, rule 33), although the tree decides what every ticket may be filed under. The spec says so on purpose: creating, renaming and editing a description or sort order are not audited. Is the gap accepted for 1.3.0? (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)")

> [!question] An administrator-owned API key with `categories:write` can rename, archive and delete nodes, and it is not refused the way membership and scope writes are. The spec's scope table says `categories` covers types, items and field assignments. Is a machine write to the tree intended? (spec: DESIGN.md, section "Credential Scopes")

> [!question] Edge case 13: a retired parent does not refuse a new child. Should creating a type or item under an archived parent be refused?
