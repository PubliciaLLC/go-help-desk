---
title: "CTI-linked groups and routing"
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/group/**
  - backend/internal/database/groupstore/**
  - backend/internal/server/handler_admin_groups.go
  - backend/internal/server/handler_admin_groups_catchall.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/doors.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/domain/ticket/service.go
  - backend/queries/groups.sql
  - frontend/src/pages/admin/CategoriesPage.tsx
  - frontend/src/pages/admin/RoutingPage.tsx
design_sections:
  - CTI-Linked Group Management
  - Groups & Scope
migrations: ["000001", "000013", "000081"]
openapi_tags: ["Admin: Groups", "Admin: Settings"]
aliases: [CTI group management, auto-assignment, routing by category, catch-all group, round robin]
---
# CTI-linked groups and routing

A staff group can be attached to a category, or to one type under a category. Two things then follow from the attachment. An administrator can manage the attachment from the classification editor, without opening the Groups page. And a ticket filed under that node is routed to the group when it is created. This chapter covers both. The groups themselves, their members, the archive and the delete, and the staff visibility that scope gives are in [[groups-and-scope]]. The tree the attachment hangs off is in [[cti-classification]].

**Spec:** `DESIGN.md`, sections "CTI-Linked Group Management" and "Groups & Scope" (its "Routing: auto-assignment" paragraph). This note states what the code does for both. DESIGN.md wins on conflict.

## Scope

In: the scope rows a group holds on a category or a type, how the classification editor reads and writes them, who may do so, the routing rule that a create runs, the two auto-assignment settings and how they are validated, and the doors that route.
Out: group membership, the staff visibility rule, the archive and the delete of a group ([[groups-and-scope]]); the tree itself and its archive rules ([[cti-classification]]); the status and assignment of a ticket after it is created ([[ticket-lifecycle]]); the copy recipients a create may carry ([[copy-recipients]]).

## Concepts

- [[glossary#Group scope]]: one row of `group_scopes`. It names a group, a category, and a type or no type. An item is never named.
- **Attachment**: a scope row seen from the node it is on. A category attachment has no type. A type attachment names the type.
- **Routing**: choosing the group or the user a new ticket is assigned to, once, at creation. It is the `Routing` function, and every door that creates a ticket calls it.
- **Archived group**: a group whose `active` column is false (migration 000081). It keeps its tickets, members and scope rows, and is never newly picked: routing leaves it out and the assignment check refuses it. How a group is archived is in [[groups-and-scope]].
- **Catch-all group**: the group in the `auto_assign_group_id` setting. It takes any ticket that no scope matched.
- **Round robin**: the users in `auto_assign_user_ids`, offered in turn for tickets that no group took.

## Data

| Table | Role here | Data note |
|---|---|---|
| `group_scopes` | one row per attachment: `group_id`, `category_id`, `type_id` (NULL for the whole category) | [[data-catalogue-and-groups#group_scopes]] |
| `groups` | the group the attachment names; a unique `name`; `active` (000081), false for an archived group | [[data-catalogue-and-groups#groups]] |
| `group_members` | read by the group's member list and by the staff scope; routing does not read it | [[data-catalogue-and-groups#group_members]] |
| `tickets` | `assignee_group_id` is set by routing; its foreign key to `groups` is ON DELETE RESTRICT since 000081 (it was SET NULL) | [[data-tickets]] |

Facts a rebuilder needs about `group_scopes`:

- It has no primary key. A unique index `group_scopes_unique` on `(group_id, category_id, COALESCE(type_id, the nil UUID))` makes a second row for the same group, category and type impossible, and treats a missing type as one value. (src: backend/internal/database/migrations/000001_init.up.sql:73) (src: backend/internal/database/migrations/000001_init.up.sql:79)
- `group_id` and `category_id` are foreign keys with ON DELETE CASCADE, and so is `type_id` to `types`. A composite foreign key `group_scopes_type_category_fk` on `(category_id, type_id)` to `types (category_id, id)` refuses a type that belongs to another category. It is skipped when `type_id` is NULL. (src: backend/internal/database/migrations/000001_init.up.sql:73) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:19)
- No column names an item, so an item can never be attached to a group. (src: backend/internal/database/migrations/000001_init.up.sql:73)
- The scope rows of an archived group stay in the table and stay in the staff scope read, because that query does not look at `active`. (src: backend/queries/groups.sql:85)

## Rules

1. The classification editor manages attachments. A category row and a type row each show the groups attached to that node, and an administrator adds or removes one there. Items have no group section. The editor calls the group-scope routes `POST` and `DELETE /api/v1/admin/groups/{id}/scopes`. It is the only screen that does: the Groups page manages a group's name, members, archive and delete and has no scope section, and no page calls `listGroupScopes`. The editor's "Add group" list offers active groups only; a group already attached stays listed, labelled "(archived)" when it is archived. The Routing page's first rule line reads "A group whose scope covers the ticket's category (set on the Categories page)." (spec: DESIGN.md, section "CTI-Linked Group Management") (src: frontend/src/pages/admin/CategoriesPage.tsx#GroupsSubsection) (src: frontend/src/api/admin.ts#addGroupScope) (src: frontend/src/api/admin.ts#removeGroupScope) (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage) (src: frontend/src/pages/admin/RoutingPage.tsx#RoutingPage)
    > [!question] DESIGN.md, section "CTI-Linked Group Management", says: "Adding or removing a group here is equivalent to using the Groups page; both update the same `group_scopes` table. Archiving and restoring a group, and deleting one no ticket holds, are on the Groups page only (S-4)." The Groups page (`GroupsPage`) has no control that adds or removes a scope row, and only the classification editor calls the scope routes.
2. The editor lists, for a category, the groups whose scope names that category with no type, and for a type, the groups whose scope names that category and that type. Both are exact matches, ordered by name, and they include archived groups, each carrying its `active` flag. An unknown category or type id answers `200` with an empty array, not a 404. (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupsForCategory) (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupsForType) (src: backend/internal/domain/group/service.go#Service.ListGroupsForExactScope) (src: backend/queries/groups.sql:77) (src: docs/api/openapi.yaml#listGroupsForCategory) (test: backend/internal/database/groupstore/groupstore_active_test.go#TestGroupStore_EveryReadCarriesActive) No test pins an unknown category or type answering an empty array.
3. Only an administrator in a signed-in session may add or remove a scope row, and no fresh proof (step-up) is asked. The routes sit behind the administrator role gate, the second-factor gate and `DenyMachineCredentials`. An API key is refused: `403 session_required` for an administrator's key that holds `groups:write`, `403 insufficient_scope` for an administrator's key without it, and `403 forbidden` for a staff member's key, because a key acts at its owner's role and the role gate runs first. An OAuth client acts at its service user's role. That user is made staff when the client is created and cannot be an administrator (`ErrServiceAccount`: "a service account cannot sign in, hold a password or second factor, or be an administrator"), so the client is refused `403 forbidden` by the role gate. So no machine credential can change which group covers a node. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/domain/user/user.go#ErrServiceAccount) (src: docs/api/openapi.yaml#addGroupScope) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
4. Reading the scope rows of a group is open to an administrator and to an administrator's API key with `groups:read`. A staff member's key and an OAuth client are refused `403 forbidden`. The read of an unknown group is `404 not_found`; a group with no scope rows answers `[]`. (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupScopes) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors) (test: backend/internal/server/listshape_test.go#TestListEndpointsReturnEmptyArrayNotNull)
5. Adding a scope writes the row with `ON CONFLICT DO NOTHING` and answers `204`. A row that already exists is a silent success. The write does not look at whether the group is archived. (src: backend/queries/groups.sql:57) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope) (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupScope)
6. The add takes `{ category_id, type_id }`, with `type_id` optional. A missing or zero `category_id` is `400 bad_request` ("category_id is required"). A path id that is not a UUID is `400 bad_request` ("invalid group ID"). A scope that names an unknown category, an unknown type, or a type of another category is `400 invalid_reference`. A scope on an unknown group is `404 not_found`. (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupScope) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors) (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations)
7. Removing a scope takes the same body and answers `204`. Removing one that is not there, or on an unknown group, is `404 not_found`. A type-level removal matches only the type row; a category removal (no `type_id`) matches only the row with no type. (src: backend/internal/database/groupstore/groupstore.go#Store.RemoveScope) (src: backend/queries/groups.sql:61) (test: backend/internal/server/handler_admin_delete404_test.go#TestAdminDelete_UnknownIDIs404) (test: backend/internal/server/handler_admin_delete404_test.go#TestAdminDelete_ExistingIs204ThenSecondDeleteIs404)
8. A group is routed a ticket when it is active and one of its scope rows covers the ticket. A row with no type covers every type under its category, and a ticket with no type. A row with a type covers only that type: a ticket with no type, or with another type, is not covered. Items never count. (src: backend/queries/groups.sql:69) (src: backend/internal/domain/group/service.go#Service.GetGroupsForTicket) (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting) (test: backend/internal/server/handler_archived_group_pick_test.go#TestRouting_ScopeMatchSkipsAnArchivedGroup) (test: backend/internal/database/group_archived_pick_test.go#TestListGroupsInScope_LeavesOutArchivedGroups)
9. Routing is decided once, at creation, by the first rule that yields a candidate, in this order: (1) the first active group whose scope covers the ticket, by name; (2) the catch-all group; (3) the round-robin users; (4) nobody, and the ticket stays unassigned. (src: backend/internal/server/handler_tickets.go#Server.Routing) (spec: DESIGN.md, section "Groups & Scope")
10. Among several active groups that cover a ticket, the one that sorts first by name wins (`ORDER BY g.name`, and a group name is unique). DESIGN.md says the same ("if several match, the first by name"). Specificity plays no part: a type-level attachment does not beat a category-level one. "By name" is the database's collation: no migration sets one, so the order is that of the database the server runs against, and two instances with different collations can route the same ticket to different groups. (src: backend/queries/groups.sql:69) (src: backend/internal/domain/group/service.go#Service.GetGroupsForTicket) (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting) No test pins name order against specificity. The cited test passes with the type group named first, and the comment on its `routedTree` type says: "Routing is by category and type (items do not factor into scope). Two groups: one scoped to the category and the Laptop type, one to the category alone. Groups are tried in name order and a category-wide scope matches every type, so the type group is named to sort first: a ticket that carries the type goes to it, and one without goes to the category group because the type group does not cover a ticket with no type." So it cannot tell name order from specificity.
11. Routing offers the create one candidate from rule (1) and none from the lower rules. If the create's transaction refuses that group, the ticket is left unassigned. The catch-all and round-robin candidates are not tried. (src: backend/internal/server/handler_tickets.go#Server.Routing) (src: backend/internal/domain/ticket/service.go#Service.create)
    > [!question] DESIGN.md, section "Groups & Scope", says: "Routing is best-effort in one respect: a candidate that cannot be given a ticket (a departed colleague still on the round-robin list, a group that no longer exists) is skipped for the next, and if none is acceptable the ticket is left unassigned and the creation succeeds." The code builds a list only for the round-robin rule; for a group it returns a list of one, so a group the transaction refuses is not followed by the catch-all or the round-robin users. This note records what the code does and decides nothing.

    > [!question] No test pins this.
12. The group-scope lookup runs before the ticket is created. A lookup that fails makes `Routing` return its error, and the door returns it without creating: REST create, guest create and a staff follow-up answer `500 internal_error` (logged), and no ticket and no tracking number is taken. In the create door this step comes after the on-behalf step, so a filing with `reporter_email` that a routing fault then refuses has already taken its on-behalf unit, and such a unit is never given back whatever fails later. The catch-all and the round-robin reads are different: `AutoAssignGroupID` and `AutoAssignUserIDs` answer nil when the stored value fails to read, so the ticket is then routed by a lower rule or left unassigned, and the create succeeds. (src: backend/internal/server/handler_tickets.go#Server.Routing) (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/domain/admin/service.go#Service.AutoAssignGroupID) (src: backend/internal/domain/admin/service.go#Service.AutoAssignUserIDs) (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/server/routing_faults_test.go#TestRouting_AGroupLookupFaultFailsTheCreate) (test: backend/internal/server/routing_faults_test.go#TestRouting_AGuestCreateWithAGroupFaultIs500) (test: backend/internal/server/follow_up_fault_test.go#TestStaffFollowUp_ARoutingFaultIs500AndFilesNothing) No test pins the requester follow-up, the guest follow-up or the MCP tools answering a routing fault, nor a fault in the reads of the catch-all and round-robin settings.
13. The create transaction takes the first candidate that passes `checkAssignable`. A user candidate must be an account that is not deleted, not disabled, has the role staff or admin, and is not a service account. A group candidate must exist and not be archived. A refused candidate is skipped and the next is tried; if none is accepted the ticket is created unassigned. Any other error aborts the create. (src: backend/internal/domain/ticket/service.go#checkAssignable) (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/queries/tickets.sql:125) (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_RoutingIsInsideTheCreateTransaction) (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_NoAcceptableCandidateLeavesItUnassigned) (test: backend/internal/domain/ticket/archived_group_test.go#TestCreate_RoutingSkipsAnArchivedCandidate)
14. A routed assignment is written as an `assigned` audit entry with no actor, in the same transaction as the create. A retried create attempt starts again from no assignee, so it does not keep the routing of an attempt that rolled back. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_RoutingIsInsideTheCreateTransaction) (test: backend/internal/domain/ticket/closure_rerun_test.go#TestCreate_RetryDoesNotKeepTheRoutingOfTheRolledBackAttempt)
15. The round-robin list is offered in turn. Each routed create that reaches rule (3) takes one turn from an in-memory counter, shared by every door, and the whole list is offered rotated to start at that turn. The counter is incremented before it is used, so, with more than one listed user, the first turn after a start begins at the second listed user. The counter lives in one server process, so a restart begins the rotation again. The list is in the order it was saved. (src: backend/internal/server/handler_tickets.go#Server.roundRobin) (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/server/routing_roundrobin_test.go#TestRoundRobin_OverlappingCreatesTakeDifferentTurns) (test: backend/internal/server/service_account_listing_test.go#TestServiceAccount_SkippedByRoundRobin)
16. Every door that creates a ticket calls the same routing rule: the REST create (`POST /api/v1/tickets`), the guest create, the follow-up door (REST `POST /api/v1/tickets/{id}/follow-up` and MCP `create_follow_up`), the guest follow-up, and MCP `create_ticket`. A create that carries copy recipients routes the same way; the copies are written in the same transaction ([[copy-recipients]]). The follow-up door has two branches: a requester's follow-up is routed on its original's category, and on the original's type only when the follow-up keeps the type; a staff or administrator follow-up is always routed on the original's category and type. A guest's follow-up is routed as a requester's. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted) (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateTicketIsRouted) (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateFollowUpIsRouted) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType)
17. A guest's ticket is routed on the type the guest chose only while the type level is shown to guests (guest submission on and `guests_show_types` on). Otherwise the type sent is ignored and the ticket is routed on the category alone. (src: backend/internal/server/handler_guest.go#guestPick) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting)
18. `auto_assign_group_id` is saved only when it names an existing group that is not archived; an archived one is refused with the same `400 invalid_auto_assign`, "is archived". An empty string or null turns the catch-all off. Any other value (not a UUID, a UUID that names no group including the zero UUID, a number, a list) is refused with `400 invalid_auto_assign`, and nothing in that request is written. A lookup fault is a 500, not a 400. (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssignGroup_SaveIsChecked) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_RefusalWritesNothing) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_ALookupFaultIsA500NotA400) (test: backend/internal/server/handler_archived_group_pick_test.go#TestAutoAssignGroup_SavingAnArchivedGroupIsRefused)
19. `auto_assign_user_ids` is saved only when every id names an existing account that is staff or administrator and is not a service account. A service account is refused, because assignment would skip it forever. A deleted account is refused as no user. A non-list value, an id that is not a UUID and a reporting user are refused. A disabled account is accepted on purpose: it is skipped at routing time while disabled and takes its turn again when re-enabled. The routing candidate check (`checkAssignable`) refuses a disabled account; the save does not (Security note 4). An empty list or null clears the setting. A lookup fault is a 500. (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssignUsers_SaveIsChecked) (test: backend/internal/server/service_account_guards_test.go#TestServiceAccount_RefusedInAutoAssignUserIDs) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_AUserLookupFaultIsA500NotA400) No test pins the save of a disabled account.
20. The catch-all group cannot be archived or deleted: the group routes answer `409 group_is_auto_assign` while `auto_assign_group_id` names it, and a failed read of the setting is a 500, not an answer that the group is ordinary. Deleting a group removes its scope rows, and only a group that no ticket holds can be deleted. Those behaviours are in [[groups-and-scope]]. (src: backend/internal/server/handler_admin_groups_catchall.go#Server.refuseCatchAllGroup) (src: backend/internal/server/handler_admin_groups_catchall.go#catchAllOf) (src: backend/queries/groups.sql:14) (test: backend/internal/server/handler_admin_groups_archive_test.go#TestArchiveGroup_CatchAllAnswers409) (test: backend/internal/server/handler_admin_groups_delete_test.go#TestDeleteGroup_CatchAllAnswers409) (test: backend/internal/server/handler_admin_groups_catchall_test.go#TestCatchAllOf)
21. A create that carries an `Idempotency-Key` already used for the same request is answered with the ticket it made, read as it is now, before the classification check, the on-behalf step and `Routing` run. A replay therefore routes nothing, takes no turn of the round-robin counter and spends no on-behalf unit. A new key is claimed in the create's own transaction, as the first write. The routes that read the key are `POST /api/v1/tickets` and MCP `create_ticket`; the follow-up door and the guest create read none, so they always route. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.replayCreate) (src: backend/internal/domain/ticket/service.go#Service.create) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)") (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplaySpendsNoOnBehalfUnit) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt)

## Edge cases

1. A ticket that matches no scope goes to the catch-all group, when the setting names one. (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted)
2. A ticket that matches no scope and has no catch-all goes to the round-robin users in turn, and a departed user is skipped, as is a service account. (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_RoutingIsInsideTheCreateTransaction) (test: backend/internal/server/service_account_listing_test.go#TestServiceAccount_SkippedByRoundRobin)
3. Nobody on the round-robin list can take the ticket: it is created unassigned and the create succeeds. (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_NoAcceptableCandidateLeavesItUnassigned)
4. Adding the same scope twice succeeds and writes nothing. (src: backend/queries/groups.sql:57)
   > [!question] No test pins this.
5. A scope row for a type under another category is refused with `400 invalid_reference`. (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors) The older test `TestGroupStore_ScopeTypeCategoryMismatch` asserts only that an error occurs.
6. A group with no members is still routed tickets, because routing does not read membership. Under scope enforcement no member sees the ticket through it, because there is none. Staff see it only through their own scope rows, the reporter, a direct assignment, or the administrators' unrestricted view. (src: backend/internal/server/handler_tickets.go#Server.Routing) (src: backend/internal/domain/ticket/visibility.go#CanView) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting) The two groups that test routes to have no members and are assigned the tickets. No test pins what such a ticket's visibility is under scope enforcement.
7. A type-level attachment and a category-level attachment both cover a ticket under that type. The one whose group sorts first by name is chosen. (src: backend/queries/groups.sql:69) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting)
8. The only group that covers a ticket is archived: the scope lookup leaves it out, so the ticket goes to the catch-all or the round-robin users. When another active group also covers it, that group is routed to. (src: backend/queries/groups.sql:69) (test: backend/internal/server/handler_archived_group_pick_test.go#TestRouting_ScopeMatchSkipsAnArchivedGroup) No test pins the fall-through to the catch-all when the archived group is the only match.
9. A group scoped to one type, and a ticket under the same category with another type: the group does not cover it. (src: backend/queries/groups.sql:69) Routing reads the SQL. The Go twin `GroupScope.IsInScope`, which nothing outside tests calls, is pinned for this case by `TestGroupScope_IsInScope`. No routing test files a ticket of another type under a type-scoped group.
10. A requester's or a guest's follow-up of a ticket whose type has been archived since is routed on the category alone. A staff or administrator follow-up copies the archived type and is routed on it. (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType) No test pins the routing of the requester or the staff half of this edge case. The cited test covers the guest's follow-up, and `TestArchivedRule_AFollowUpCopiesTheArchivedClassification` pins the copy of the classification, not the group.

## Flows

How a new ticket's group is chosen. The scope lookup and the two settings are read before the transaction. The candidates are then tried inside it. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/domain/ticket/service.go#Service.create)

```mermaid
sequenceDiagram
    participant D as Door (create or follow-up)
    participant R as Server.Routing
    participant G as groups store
    participant S as admin settings
    participant T as ticket.Service.create
    D->>R: category, type
    R->>G: active groups whose scope covers the ticket
    alt lookup fails
        G-->>R: error
        R-->>D: error, nothing is created
    else one or more match
        G-->>R: first by name
        R-->>D: one candidate, the group
    else none match
        R->>S: auto_assign_group_id
        alt set
            R-->>D: one candidate, the catch-all group
        else not set
            R->>S: auto_assign_user_ids
            R-->>D: every user, rotated one turn
        end
    end
    D->>T: create with candidates
    T->>T: first candidate that checkAssignable accepts
    T-->>D: assigned, or unassigned when none is accepted
```

Caption: the routing order and where its candidates are tried. A scope lookup error aborts the create with a 500 (Rule 12). A settings read error leaves the branch as if nothing were set (Rule 12). (src: backend/internal/server/handler_tickets.go#Server.Routing) (src: backend/internal/domain/ticket/service.go#Service.create)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row) |
|---|---|---|---|
| GET | `/api/v1/admin/categories/{id}/groups` | listGroupsForCategory | Administrators (AdminOther). A key needs `categories:read`. |
| GET | `/api/v1/admin/categories/{id}/types/{typeId}/groups` | listGroupsForType | Administrators (AdminOther). A key needs `categories:read`. |
| GET | `/api/v1/admin/groups/{id}/scopes` | listGroupScopes | Administrators (AdminOther). A key needs `groups:read`. |
| POST | `/api/v1/admin/groups/{id}/scopes` | addGroupScope | An administrator's session only (AdminOtherSession). A key is refused: `403 session_required` for an administrator's key that holds `groups:write`, `403 insufficient_scope` for an administrator's key without it, `403 forbidden` for a staff member's key. An OAuth client gets `403 forbidden`. |
| DELETE | `/api/v1/admin/groups/{id}/scopes` | removeGroupScope | An administrator's session only (AdminOtherSession). |
| PATCH | `/api/v1/admin/settings` | updateSettings | A signed-in administrator's session (AdminSettingsWrite). No machine credential writes any setting; an administrator's API key gets `403 insufficient_scope` (or `403 session_required` if it is stored with the legacy `settings:write` scope), and a staff member's key or an OAuth client gets `403 forbidden`. Carries `auto_assign_group_id` and `auto_assign_user_ids`. |

The scope writes take their group from the path and their category and type from the body. The body is `{ category_id, type_id }`, and `type_id` is optional. (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupScope) (src: backend/internal/server/handler_admin_groups.go#Server.handleRemoveGroupScope) (src: docs/api/openapi.yaml#addGroupScope) (src: backend/internal/domain/capability/routes.go#RouteCaps)

### MCP tools

None manages groups. No MCP tool lists a group, a member or a scope row, or changes one. Two tools create tickets and so run routing: `create_ticket` and `create_follow_up` (Rule 16). `assign_ticket` can name an existing group, and an archived group is refused there; that is a ticket assignment, not a scope change. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/mcp/server.go#Server.handleCreateTicket) (test: backend/internal/server/handler_archived_group_pick_test.go#TestAssignTicket_ArchivedGroupIsRefusedOverMCP)

### UI

- `/admin/categories`: the classification editor. Each expanded row has a **Groups** subsection and an **Add group** dropdown. The dropdown lists every active group not yet attached to that node. (src: frontend/src/pages/admin/CategoriesPage.tsx#GroupsSubsection) (spec: DESIGN.md, section "CTI-Linked Group Management")
- `/admin/groups`: the Groups page. It manages a group's name, members, archive, restore and delete. It does not show or change scope rows (see [[groups-and-scope]]). (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage)
- `/admin/routing`: the Routing page. It sets the catch-all group (an archived group is shown only while it is the saved value, labelled "(archived)") and the round-robin list, in the order the boxes were ticked, with the four rules listed in order. It sends both settings in one save. (src: frontend/src/pages/admin/RoutingPage.tsx#RoutingPage)

## Configuration

Settings keys (see [[settings-keys]]). Both are session-written: the settings policy gives each the plain session writer (no step-up), and no machine credential writes any setting. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

- `auto_assign_group_id`: a group UUID string, the catch-all group. Empty means no catch-all. Read by `admin.Service.AutoAssignGroupID`, which answers nil for an unset, empty or unparseable value, and for a read that fails.
- `auto_assign_user_ids`: an array of user UUID strings, the round-robin list. Read by `admin.Service.AutoAssignUserIDs`, which answers nil when the value is absent or does not decode, and leaves out an entry that is not a UUID. An absent value means no round-robin.

Environment variables: none.

## Events and audit

- A routed create raises one event carrying both kinds, created and assigned, with the assignment marked as routing's, so staff mail does not treat it as the creator's own act. (src: backend/internal/domain/ticket/service.go#Service.create) (see [[events-and-outbox]]) (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_RoutingIsInsideTheCreateTransaction) (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_TheRoutedAssignmentIsMarkedAsRouting)
- A routed assignment writes an `assigned` audit entry on entity `ticket` with no actor. (src: backend/internal/domain/ticket/service.go#Service.create) (see [[audit]]) (test: backend/internal/domain/ticket/one_event_test.go#TestCreate_RoutingIsInsideTheCreateTransaction)
- Adding or removing a scope row writes no audit entry: the group audit entries are `group_archived`, `group_restored` and `group_deleted` only. Changing either routing setting writes none either: the settings save audits only step-up settings and the audit-mask key. (src: backend/internal/domain/group/audit.go#AuditEntity) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "CTI-Linked Group Management")
  > [!question] No test pins this.

## Security notes

1. **The scope rows decide who sees tickets.** A scope row that names a category adds every ticket under it to the visibility of every member of the attached group, when enforcement is on. Attaching a group is therefore a permission change, and it is limited to a signed-in session of an administrator. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/ticket/visibility.go#CanView)
2. **The scope routes are closed to a restricted session.** A restricted session (see [[mfa-totp]]) is refused `403 mfa_cleanup_required` by the root cleanup gate before the handler runs; the gate's allow-list (`cleanupOnlyAllow`) names no group or scope route. (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyAllow_IsPinned)
3. **Routing grants visibility.** Under scope enforcement, the members of the group a ticket is routed to can see it, because the visibility rule admits a ticket assigned to one of the caller's groups. Routing therefore changes who may open a ticket, not only who is notified. Archiving a group changes nothing here: the scope rows and the membership stay, so the members keep their view. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/queries/groups.sql:85)
4. **An automatic assignee must still be staff.** The create refuses a deleted, disabled, non-staff or service account. The save of the round-robin list refuses a deleted, non-staff or service account; it accepts a disabled account, which is skipped at routing time until it is enabled again. (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (src: backend/internal/domain/ticket/service.go#checkAssignable)
5. **A fault is not a rule that matched nothing.** A failed read of the group rule refuses the create instead of filing the ticket on the fallback, so a fault cannot send tickets to whoever the fallback names. (src: backend/internal/server/handler_tickets.go#Server.Routing) (test: backend/internal/server/routing_faults_test.go#TestRouting_AGroupLookupFaultFailsTheCreate)

## Tests that pin it

- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssignGroup_SaveIsChecked`: an existing group is saved; empty or null clears it; an unknown, malformed, wrongly typed or zero id is a 400 and writes nothing.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssignUsers_SaveIsChecked`: the round-robin list saves only eligible users, in order.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_RefusalWritesNothing`: a refused save leaves the catch-all unchanged.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_ALookupFaultIsA500NotA400`: a failed group lookup on save is a 500, not a 400.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_AUserLookupFaultIsA500NotA400`: a failed user lookup on save is a 500.
- `backend/internal/server/service_account_guards_test.go#TestServiceAccount_RefusedInAutoAssignUserIDs`: a service account in the round-robin list is refused `invalid_auto_assign`.
- `backend/internal/server/handler_archived_group_pick_test.go#TestAutoAssignGroup_SavingAnArchivedGroupIsRefused`: an archived group is refused as the catch-all.
- `backend/internal/server/handler_archived_group_pick_test.go#TestRouting_ScopeMatchSkipsAnArchivedGroup`: the scope rule skips an archived group that sorts first.
- `backend/internal/database/group_archived_pick_test.go#TestListGroupsInScope_LeavesOutArchivedGroups`: the scope query leaves an archived group out.
- `backend/internal/server/routing_faults_test.go#TestRouting_AGroupLookupFaultFailsTheCreate`: a failed scope lookup answers 500 and files nothing, on the REST create.
- `backend/internal/server/routing_faults_test.go#TestRouting_AGuestCreateWithAGroupFaultIs500`: the same on the guest create.
- `backend/internal/server/follow_up_fault_test.go#TestStaffFollowUp_ARoutingFaultIs500AndFilesNothing`: the same on a staff follow-up.
- `backend/internal/domain/ticket/one_event_test.go#TestCreate_RoutingIsInsideTheCreateTransaction`: the first accepted candidate is assigned, a departed one is skipped, one transaction, one event, one audit entry with no actor.
- `backend/internal/domain/ticket/one_event_test.go#TestCreate_NoAcceptableCandidateLeavesItUnassigned`: no accepted candidate leaves the ticket unassigned.
- `backend/internal/domain/ticket/archived_group_test.go#TestCreate_RoutingSkipsAnArchivedCandidate`: an archived group candidate is skipped for the next.
- `backend/internal/domain/ticket/closure_rerun_test.go#TestCreate_RetryDoesNotKeepTheRoutingOfTheRolledBackAttempt`: a retried create does not keep the earlier attempt's routing.
- `backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted`: the guest form asks the routing rule.
- `backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateTicketIsRouted`: MCP `create_ticket` is routed.
- `backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateFollowUpIsRouted`: MCP `create_follow_up` is routed.
- `backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting`: a guest's ticket is routed on the type when the type is shown, and on the category otherwise. Rule 10 explains what this does not pin.
- `backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType`: a guest follow-up keeps what is shown and routes on it.
- `backend/internal/server/routing_roundrobin_test.go#TestRoundRobin_OverlappingCreatesTakeDifferentTurns`: overlapping creates take different turns.
- `backend/internal/server/service_account_listing_test.go#TestServiceAccount_SkippedByRoundRobin`: round robin skips a service account and keeps going.
- `backend/internal/server/handler_admin_groups_archive_test.go#TestArchiveGroup_CatchAllAnswers409`: the catch-all group cannot be archived.
- `backend/internal/server/handler_admin_groups_delete_test.go#TestDeleteGroup_CatchAllAnswers409`: the catch-all group cannot be deleted.
- `backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations`: the scope and member refusals map to `invalid_reference` and `not_found`.
- `backend/internal/database/database_test.go#TestGroupStore_ScopeTypeCategoryMismatch`: a scope naming a type of another category is refused.
- `backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors`: the client errors of the group routes, scope add and list included.
- `backend/internal/server/handler_admin_delete404_test.go#TestAdminDelete_UnknownIDIs404`: removing a scope that is not there is 404 `not_found`.

## Rebuild checklist

- [x] C1 Tables listed and linked: `group_scopes`, `groups`, `group_members`, and the routing column of `tickets`.
- [x] C2 Routes listed with operationId and capability cell.
- [x] C3 MCP twins: none for the scope routes; the two creating tools run routing, stated.
- [x] C4 Settings keys linked: `auto_assign_group_id`, `auto_assign_user_ids`. No environment variables.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit actions listed; the absent audit is stated.
- [x] C7 UI pages named by path.
- [x] C8 Pinning tests named; untested rules are marked.
- [x] C9 Related ADRs linked: [[adr-0013-viewer-layer]].
- [x] C10 Open questions flagged.
- [x] C11 Every rule a rebuilder needs is stated here.
- [x] Feature-specific: the resolution order (Rules 9 to 11); the scope lookup's ordering by name and its active filter; the silent no-op on a repeated scope; the two routing settings and their validation; the set of doors that route; the fault rule (Rule 12); the round-robin counter (Rule 15).

## Open questions

- The classification editor and the Groups page: DESIGN.md says a scope is managed on the Groups page, and the Groups page has no scope control. The Routing page's first rule line now names the Categories page, where the control is. The callout under Rule 1 quotes DESIGN.md; nothing is decided here.
- Candidates that cannot take a ticket: DESIGN.md says a candidate that cannot be given a ticket "is skipped for the next", and the code offers one group candidate with no fall-through to the lower rules. The callout under Rule 11 quotes both sides; nothing is decided here.
