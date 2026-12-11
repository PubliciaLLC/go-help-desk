---
title: "CTI-linked groups and routing"
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/domain/group/**
  - backend/internal/database/groupstore/**
  - backend/internal/server/handler_admin_groups.go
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
migrations: ["000001", "000013", "000021"]
openapi_tags: ["Admin: Catalogue", "Admin: Groups", "Admin: Settings"]
aliases: [CTI group management, auto-assignment, routing by category, catch-all group, round robin]
---
# CTI-linked groups and routing

A staff group can be attached to a category, or to one type under a category. Two things then follow from the attachment. An administrator can manage the attachment from the classification editor, without opening the Groups page. And a ticket filed under that node is routed to the group when it is created. This chapter covers both. The groups themselves, their members and the staff visibility that scope gives are in [[groups-and-scope]]. The tree the attachment hangs off is in [[cti-classification]].

**Spec:** `DESIGN.md`, sections "CTI-Linked Group Management" and "Groups & Scope" (its "Routing: auto-assignment" paragraph). This note states what the code does for both. DESIGN.md wins on conflict.

## Scope

In: the scope rows a group holds on a category or a type, how the classification editor reads and writes them, who may do so, the routing rule that a create runs, the two auto-assignment settings and how they are validated, and the doors that route.
Out: group membership, the staff visibility rule and the group delete ([[groups-and-scope]]); the tree itself and its archive rules ([[cti-classification]]); the status and assignment of a ticket after it is created ([[ticket-lifecycle]]).

## Concepts

- [[glossary#Group scope]]: one row of `group_scopes`. It names a group, a category, and a type or no type. An item is never named.
- **Attachment**: a scope row seen from the node it is on. A category attachment has no type. A type attachment names the type.
- **Routing**: choosing the group or the user a new ticket is assigned to, once, at creation. It is the `Routing` function, and every door that creates a ticket calls it.
- **Catch-all group**: the group in the `auto_assign_group_id` setting. It takes any ticket that no scope matched.
- **Round robin**: the users in `auto_assign_user_ids`, offered in turn for tickets that no group took.

## Data

| Table | Role here | Data note |
|---|---|---|
| `group_scopes` | one row per attachment: `group_id`, `category_id`, `type_id` (NULL for the whole category) | [[data-catalogue-and-groups#group_scopes]] |
| `groups` | the group the attachment names; a unique `name` | [[data-catalogue-and-groups#groups]] |
| `group_members` | read by the membership check on an assignee, and by the group's member list | [[data-catalogue-and-groups#group_members]] |
| `tickets` | `assignee_group_id` is set by routing | [[data-tickets]] |

Facts a rebuilder needs about `group_scopes`:

- It has no primary key. A unique index on `(group_id, category_id, COALESCE(type_id, the nil UUID))` makes a second row for the same group, category and type impossible, and treats a missing type as one value. (src: backend/internal/database/migrations/000001_init.up.sql:73) (src: backend/internal/database/migrations/000001_init.up.sql:79)
- `type_id` is a foreign key to `types` with ON DELETE CASCADE. A composite foreign key `(category_id, type_id) -> types (category_id, id)` refuses a type that belongs to another category. It is skipped when `type_id` is NULL. (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:19) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:20)
- No column names an item, so an item can never be attached to a group. (src: backend/internal/database/migrations/000001_init.up.sql:73)

## Rules

1. The classification editor manages attachments. A category row and a type row each show the groups attached to that node, and an administrator adds or removes one there. Items have no group section. The editor calls the group-scope routes `POST` and `DELETE /api/v1/admin/groups/{id}/scopes`. It is the only screen that does: the Groups page manages a group's name and members and has no scope section. (spec: DESIGN.md, section "CTI-Linked Group Management") (src: frontend/src/pages/admin/CategoriesPage.tsx#CategoriesPage) (src: frontend/src/api/admin.ts#addGroupScope) (src: frontend/src/api/admin.ts#removeGroupScope) (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage)
    > [!question] DESIGN.md says that adding a group here "is equivalent to using the Groups page; both update the same `group_scopes` table". The Groups page has no scope control, and no page calls `listGroupScopes`. Which is meant: a scope control on the Groups page, or this sentence removed?
2. The editor lists, for a category, the groups whose scope names that category with no type, and for a type, the groups whose scope names that category and that type. Both are exact matches. (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupsForCategory) (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupsForType) (src: backend/internal/domain/group/service.go#Service.ListGroupsForExactScope) (src: backend/queries/groups.sql:66)
3. Only an administrator in a browser session may add or remove a scope row. The routes refuse a machine credential, so an API key or an OAuth client cannot change which group covers a node, even one that holds `groups:write`. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
4. Reading the scope rows of a group is open to an administrator and to a key with `groups:read`. (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupScopes) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
5. Adding a scope writes the row with `ON CONFLICT DO NOTHING`. A row that already exists is a silent success. (src: backend/queries/groups.sql:47) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope)
6. A scope that names an unknown category, or a type of another category, is refused as `400 invalid_reference`. A scope on an unknown group is `404 not_found`. (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations)
7. Removing a scope that is not there is `404 not_found`. A type-level removal matches only the type row; a category removal matches only the row with no type. (src: backend/internal/database/groupstore/groupstore.go#Store.RemoveScope) (src: backend/queries/groups.sql:51)
8. A group is routed a ticket when one of its scope rows covers the ticket. A row with no type covers every type under its category. A row with a type covers only that type. Items never count. (src: backend/queries/groups.sql:59) (src: backend/internal/domain/group/service.go#Service.GetGroupsForTicket) (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting)
9. Routing is decided once, at creation, by the first rule that yields a candidate, in this order: (1) the first group whose scope covers the ticket, by name; (2) the catch-all group; (3) the round-robin users; (4) nobody, and the ticket stays unassigned. (src: backend/internal/server/handler_tickets.go#Server.Routing) (spec: DESIGN.md, section "Groups & Scope")
10. Among several groups that cover a ticket, the one that sorts first by name wins. Specificity plays no part: a type-level attachment does not beat a category-level one. "By name" is the database's collation: no migration sets one, so the order is that of the database the server runs against. Two instances with different collations can route the same ticket to different groups. (src: backend/queries/groups.sql:59) (src: backend/internal/domain/group/service.go#Service.GetGroupsForTicket) (spec: DESIGN.md, section "Groups & Scope")
    > [!question] The guest routing test passes only because the type group's name ("A Hardware Laptop") sorts before the category group's ("B Hardware"). It does not pin specificity. Should the type-level group win on purpose, and if so the order must change.
11. Routing offers the create one candidate from rule (1) and none from the lower rules. If the transaction refuses that group, the ticket is left unassigned. The catch-all and round-robin candidates are not tried. (src: backend/internal/server/handler_tickets.go#Server.Routing) (src: backend/internal/domain/ticket/service.go#Service.create)
    > [!question] DESIGN.md says a candidate that cannot take a ticket is skipped for the next one. The code does not fall through from rule (1) to rule (2). No test pins this. A scope row cannot name a missing group (an unused group's scope rows go with it, and a group a ticket holds cannot be deleted), so the refusal is rare, but the difference is real. An archived group is left out of routing, not skipped by fall-through; the fall-through gap itself is S-5's.
12. A scope lookup that fails aborts the create: the answer is a logged 500, and no tracking number is taken. The catch-all and the round-robin lists are different. They are read as unset when their stored value fails to read, so the ticket is then routed by a lower rule or left unassigned, and the create succeeds. (src: backend/internal/server/handler_tickets.go#Server.Routing) (src: backend/internal/domain/admin/service.go#Service.AutoAssignGroupID) (src: backend/internal/domain/admin/service.go#Service.AutoAssignUserIDs)
    > [!question] DESIGN.md says "a database error while checking a candidate is not skipped: it aborts the create". The check of a candidate (`checkAssignable`) does return its error, and the scope lookup now returns its error too (Rule 12, pinned by `TestRouting_AGroupLookupFaultFailsTheCreate`). The reads that build the catch-all and round-robin candidates still discard theirs, and no test pins those faults. Should these reads return their errors and abort the create, as CLAUDE.md's error rule asks?
13. The create transaction takes the first candidate that passes `checkAssignable`. A user candidate must be an active staff or administrator account that is not a service account. A group candidate must exist and not be archived. A refused candidate is skipped, and the next is tried. (src: backend/internal/domain/ticket/service.go#checkAssignable) (src: backend/internal/domain/ticket/service.go#Service.create) No test pins the skip of a refused candidate.
14. A routed assignment is written as an `assigned` audit entry with no actor, in the same transaction as the create. (src: backend/internal/domain/ticket/service.go#Service.create)
15. The round-robin list is offered in turn. Each create takes one turn from an in-memory counter, and the list is rotated to start at that turn. The counter lives in one server process, so a restart begins the rotation again. (src: backend/internal/server/handler_tickets.go#Server.roundRobin) (spec: DESIGN.md, section "Groups & Scope") (test: backend/internal/server/routing_roundrobin_test.go#TestRoundRobin_OverlappingCreatesTakeDifferentTurns)
16. Every door that creates a ticket calls the same routing rule: the REST create, the guest create, the two REST follow-ups, the guest follow-up, and the MCP create tools. A requester's or a guest's follow-up is routed on its original's category, and on the original's type only when the follow-up keeps the type. A staff or administrator follow-up is always routed on the original's category and type. (src: backend/internal/server/doors.go#Server.CreateTicket) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted) (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateFollowUpIsRouted)
17. A guest's ticket is routed on the type the guest chose only while the type level is shown to guests. Otherwise it is routed on the category alone. (src: backend/internal/server/handler_guest.go#guestPick) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting)
18. `auto_assign_group_id` is saved only when it names an existing group that is not archived (an archived one is refused with the same 400, "is archived"). An empty or null value turns the catch-all off. Any other value is refused with `400 invalid_auto_assign`, and nothing in that request is written. A lookup fault is a 500. (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssignGroup_SaveIsChecked) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_RefusalWritesNothing) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_ALookupFaultIsA500NotA400)
19. `auto_assign_user_ids` is saved only when every id names an existing staff or administrator account that is not a service account. A service account is refused, because assignment would skip it forever. A deleted account is refused as no user. A disabled account is accepted on purpose: it is skipped at routing time while disabled and takes its turn again when re-enabled. The routing candidate check (`checkAssignable`) refuses a disabled account; the save does not (Security note 3). A lookup fault is a 500. (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssignUsers_SaveIsChecked) No test pins the save of a disabled account.
20. Deleting a group removes its scope rows, and only a group that no ticket holds can be deleted; an archived group is not routed to. That behaviour is in [[groups-and-scope]]. (src: backend/queries/groups.sql:10)

## Edge cases

1. A ticket that matches no scope goes to the catch-all group, when the setting names one. (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted)
2. A ticket that matches no scope and has no catch-all goes to the round-robin users in turn, and a departed user is skipped. (src: backend/internal/server/handler_tickets.go#Server.roundRobin) (src: backend/internal/domain/ticket/service.go#checkAssignable)
   > [!question] No test pins the skip of a departed user. The DESIGN text names it as the reason for the skip.
3. Adding the same scope twice succeeds and writes nothing. (src: backend/queries/groups.sql:47)
   > [!question] No test pins this. Is a silent no-op the intended answer?
4. A scope row for a type under another category is refused with `400 invalid_reference`. (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations) The older test `TestGroupStore_ScopeTypeCategoryMismatch` asserts only that an error occurs.
5. A group with no members is still routed tickets, because routing does not look at membership. Under scope enforcement, no member of that group can see the ticket through it. Staff see it only through their own scope rows, the reporter, a direct assignment, or the administrators' unrestricted view. (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/internal/domain/ticket/visibility.go#CanView)
   > [!question] No test pins this. Should routing skip a group that has no staff member?
6. A type-level attachment and a category-level attachment both cover a ticket under that type. The one whose group sorts first by name is chosen. (src: backend/queries/groups.sql:59) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting)
7. A requester's or a guest's follow-up of a ticket whose type has been archived since is routed on the category alone. A staff or administrator follow-up copies the archived type and is routed on it. (src: backend/internal/server/handler_tickets.go#Server.followUpKeep) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (test: backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType)
   > [!question] No test pins the routing of the staff or administrator half of this edge case. The cited test covers the guest's follow-up, and `TestArchivedRule_AFollowUpCopiesTheArchivedClassification` pins the copy, not the group. Should a staff follow-up of an archived type be routed on that type, as the code does?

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
    R->>G: groups whose scope covers the ticket
    alt one or more match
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
| POST | `/api/v1/admin/groups/{id}/scopes` | addGroupScope | An administrator's session only (AdminOtherSession). A key is refused `403 session_required`. |
| DELETE | `/api/v1/admin/groups/{id}/scopes` | removeGroupScope | An administrator's session only (AdminOtherSession). |
| PATCH | `/api/v1/admin/settings` | updateSettings | An administrator's session. Carries `auto_assign_group_id` and `auto_assign_user_ids`, which are session-only keys. |

The scope writes take their group from the path and their category and type from the body. The body is `{ category_id, type_id }`, and `type_id` is optional. (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupScope) (src: backend/internal/server/handler_admin_groups.go#Server.handleRemoveGroupScope) (src: docs/api/openapi.yaml#addGroupScope)

### MCP tools

None. No MCP tool reads or changes a group or its attachments. (src: backend/internal/domain/capability/table.go#buildTable)

### UI

- `/admin/categories`: the classification editor. Each expanded row has a **Groups** subsection and an **Add group** dropdown. The dropdown lists every group not yet attached to that node. (src: frontend/src/pages/admin/CategoriesPage.tsx#CategoriesPage) (spec: DESIGN.md, section "CTI-Linked Group Management")
- `/admin/groups`: the Groups page. It manages a group's name and members. It does not show or change scope rows (see [[groups-and-scope]]). (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage)
- `/admin/routing`: the Routing page. It sets the catch-all group and the round-robin list, with the rules listed in order. (src: frontend/src/pages/admin/RoutingPage.tsx#RoutingPage)

## Configuration

Settings keys (see [[settings-keys]]). Both are session-only: an API key or an OAuth client that sends one is refused with `403 session_required`. (src: backend/internal/domain/admin/settings.go#settingPolicy)

- `auto_assign_group_id`: a group UUID string, the catch-all group. Empty means no catch-all. Read by `admin.Service.AutoAssignGroupID`, which answers nil for an unset, empty or unparseable value.
- `auto_assign_user_ids`: an array of user UUID strings, the round-robin list. Read by `admin.Service.AutoAssignUserIDs`. An absent value means no round-robin.

Environment variables: none.

## Events and audit

- A routed create raises the create's event, carrying the assignment. The create is announced once, as created and assigned. (src: backend/internal/domain/ticket/service.go#CreateInput) (see [[events-and-outbox]])
- A routed assignment writes an `assigned` audit entry on entity `ticket` with no actor. (src: backend/internal/domain/ticket/service.go#Service.create) (see [[audit]])
- Adding or removing a scope row writes no audit entry. Changing either routing setting writes none either. (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupScope) (spec: DESIGN.md, section "CTI-Linked Group Management") No test pins the absence.

## Security notes

- **The scope rows decide who sees tickets.** A scope row that names a category adds every ticket under it to the visibility of every member of the attached group, when enforcement is on. Attaching a group is therefore a permission change, and it is limited to a browser session of an administrator. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/ticket/visibility.go#CanView)
- **The scope routes are closed to a restricted session.** A restricted session (see [[mfa-totp]]) is refused `403 mfa_cleanup_required` by the root cleanup gate before the handler runs; the gate's allow-list (`cleanupOnlyAllow`) names no group or scope route. (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow)
- **Routing grants visibility.** Under scope enforcement, the members of the group a ticket is routed to can see it, because the visibility rule admits a ticket assigned to one of the caller's groups. Routing therefore changes who may open a ticket, not only who is notified. (src: backend/internal/domain/ticket/visibility.go#CanView)
- **An automatic assignee must still be staff.** The create refuses a deleted, disabled, non-staff or service account. The save of the round-robin list refuses a deleted, non-staff or service account; it accepts a disabled account, which is skipped at routing time until it is enabled again. (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (src: backend/internal/domain/ticket/service.go#checkAssignable)

## Tests that pin it

- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssignGroup_SaveIsChecked`: an existing group is saved; empty or null clears it; an unknown, malformed or zero id is a 400 and writes nothing.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssignUsers_SaveIsChecked`: the round-robin list saves only eligible users.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_RefusalWritesNothing`: a refused save leaves the catch-all unchanged.
- `backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_ALookupFaultIsA500NotA400`: a failed group lookup on save is a 500, not a 400.
- `backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted`: the guest form asks the routing rule.
- `backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateTicketIsRouted`: MCP `create_ticket` is routed.
- `backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_MCPCreateFollowUpIsRouted`: MCP `create_follow_up` is routed.
- `backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestTypeChangesRouting`: a guest's ticket is routed on the type when the type is shown, and on the category otherwise. Rule 10 explains what this does not pin.
- `backend/internal/server/handler_cti_choice_followup_test.go#TestCTIChoice_GuestFollowUpKeepsWhatIsShownAndRoutesOnTheType`: a guest follow-up keeps what is shown and routes on it.
- `backend/internal/server/routing_roundrobin_test.go#TestRoundRobin_OverlappingCreatesTakeDifferentTurns`: overlapping creates take different turns.
- `backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations`: the scope and member refusals map to `invalid_reference` and `not_found`.
- `backend/internal/database/database_test.go#TestGroupStore_ScopeTypeCategoryMismatch`: a scope naming a type of another category is refused.
- `backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors`: the client errors of the group routes.

## Rebuild checklist

- [x] C1 Tables listed and linked: `group_scopes`, `groups`, `group_members`, and the routing column of `tickets`.
- [x] C2 Routes listed with operationId and capability cell.
- [x] C3 MCP twins: none, stated.
- [x] C4 Settings keys linked: `auto_assign_group_id`, `auto_assign_user_ids`. No environment variables.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit actions listed; the absent audit is stated.
- [x] C7 UI pages named by path.
- [x] C8 Pinning tests named; untested rules are marked.
- [x] C9 Related ADRs linked: [[adr-0013-viewer-layer]].
- [x] C10 Open questions flagged.
- [x] C11 Every rule a rebuilder needs is stated here.
- [x] Feature-specific: the resolution order (Rules 9 to 11); the scope lookup's ordering by name; the silent no-op on a repeated scope; the two routing settings and their validation; the set of doors that route.

## Open questions

> [!question] Specificity. The routing order picks the first group by name, not the most specific scope. Is "by name" the intended rule, and the test's group names an accident? (Rule 10)

> [!question] Fall-through. A refused first candidate leaves the ticket unassigned, where DESIGN.md says the next candidate is tried. Which is intended? (Rule 11)

> [!question] Swallowed errors. The routing reads discard their errors, so a database fault routes a ticket to a lower rule or to nobody, with no log at the boundary. CLAUDE.md says domain code must not swallow errors. Should the reads return and abort the create? (Rule 12)

> [!question] Empty groups. A group with no members can be routed tickets. Under scope enforcement those tickets are seen only through staff's own scope rows, the reporter, a direct assignment, or the administrators' unrestricted view. Should routing or the attachment refuse a group with no members? (Edge case 5)

> [!question] Groups page. The Groups page has no scope control, and DESIGN.md says adding a group in the classification editor "is equivalent to using the Groups page". Which is meant? (Rule 1)
