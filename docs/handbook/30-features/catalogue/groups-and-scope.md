---
title: "Groups, members and staff scope"
type: chapter
area: features
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/group/**
  - backend/internal/database/groupstore/**
  - backend/internal/domain/viewer/**
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/scope.go
  - backend/internal/domain/ticket/filter.go
  - backend/internal/server/viewer.go
  - backend/internal/server/ticket_scope.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/handler_admin_groups.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/domain/admin/service.go
  - backend/queries/groups.sql
  - backend/queries/tickets.sql
  - frontend/src/pages/admin/GroupsPage.tsx
  - frontend/src/pages/admin/settings/sections/TicketVisibilitySection.tsx
  - frontend/src/components/admin/AvailableQueueSection.tsx
design_sections:
  - Groups & Scope
  - Ticket list views
  - Admin-Wide Audit View
migrations: ["000001", "000021"]
openapi_tags: ["Admin: Groups", "Tickets"]
aliases: [groups, group membership, staff scope, ticket scope enforcement, ticket visibility, queues, available queue]
---
# Groups, members and staff scope

A group is a named pool of staff. A staff member can belong to many groups. What a group covers, its scope, decides which tickets its members may see once an instance turns on ticket scope enforcement. This chapter covers the groups, their members and scope rows as data and as admin routes, the rule that decides which tickets a caller may see, the queues a staff member lists, and the delete of a group. Attaching a group to a classification node, and routing a new ticket to it, are in [[cti-linked-groups]]. The classification tree itself is in [[cti-classification]].

**Spec:** `DESIGN.md`, sections "Groups & Scope" (with "Visibility: ticket_scope_enforced, off by default", "Routing: auto-assignment" and the delete paragraph), "Ticket list views" and "Admin-Wide Audit View". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: groups and their names; membership; group scope rows; the staff scope a request loads; `ticket_scope_enforced` and the visibility rule it switches on; the group filter; queues and the Available queue; deleting a group.
Out: attaching a group to a category or type, and routing ([[cti-linked-groups]]); the tree ([[cti-classification]]); how a single ticket's status moves ([[ticket-lifecycle]]); the list filters and search as a whole ([[ticket-list-views-and-filters]], [[ticket-search]]); the viewer as a type and its capability cells ([[viewer-layer]], [[capability-table]]).

## Concepts

- [[glossary#Group scope]]: one row of `group_scopes`.
- [[glossary#Scope]]: what a staff member may see and be routed, derived only from their group membership. Administrators are not scoped.
- [[glossary#Ticket scope enforcement]]: the instance switch `ticket_scope_enforced` that makes the scope apply.
- [[glossary#Queue]]: a named view of tickets on the ticket list: mine, assigned to me, my groups, unassigned, all, visible.
- **Viewer scope**: the scope a request carries, loaded once by the server: the groups the staff member belongs to, and the category and type pairs those groups cover. (src: backend/internal/domain/viewer/viewer.go#Scope)

## Data

| Table | Role here | Data note |
|---|---|---|
| `groups` | the group, with a unique name | [[data-catalogue-and-groups#groups]] |
| `group_members` | which user is in which group; read by the scope load and by queues | [[data-catalogue-and-groups#group_members]] |
| `group_scopes` | which category, or which type, a group covers | [[data-catalogue-and-groups#group_scopes]] |
| `tickets` | `assignee_group_id` (ON DELETE SET NULL) and the classification columns that scope matches | [[data-tickets]] |
| `settings` | `ticket_scope_enforced` and `available_queue_roles` as rows | [[settings-keys]] |

Facts a rebuilder needs from the migrations:

- `groups.name` is `TEXT NOT NULL UNIQUE`, compared exactly as written. (src: backend/internal/database/migrations/000001_init.up.sql:60)
- `group_members` has the composite primary key `(group_id, user_id)`, both columns cascade on delete. Migration 000021 adds an index on `user_id`, because the scope lookup for each page otherwise took 105 ms in the migration's own measurement. (src: backend/internal/database/migrations/000001_init.up.sql:67) (src: backend/internal/database/migrations/000021_search_indexes.up.sql:36)
- `tickets.assignee_group_id` is `ON DELETE SET NULL`. (src: backend/internal/database/migrations/000001_init.up.sql:120)

## Rules

1. A group needs a name. The name is trimmed, and a blank name is a validation error (400 `bad_request`). A new group has no members and no scope rows. (src: backend/internal/domain/group/service.go#Service.Create) (src: backend/internal/domain/group/service.go#Service.Update) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors)
2. A group name is unique and compared exactly as written. A create or a rename to a name another group holds answers 409 `group_name_taken`. The uniqueness is the database's, on `groups_name_key`. (src: backend/internal/database/groupstore/groupstore.go#Store.Create) (src: backend/internal/database/groupstore/groupstore.go#Store.Update) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors)
3. Adding a member is an insert with `ON CONFLICT DO NOTHING`. A user is in a group at most once. (src: backend/queries/groups.sql:16) (src: backend/internal/database/groupstore/groupstore.go#Store.AddMember)
4. The membership write checks the group and the user by id only. It does not check the user's role, whether the account is deleted or disabled, or whether it is a service account. A requester in a group has no effect on staff scope, because only a staff kind loads one (Rule 8). (src: backend/internal/server/handler_admin_groups.go#Server.handleAddGroupMember) (src: backend/internal/database/groupstore/groupstore.go#Store.AddMember)
5. Adding a member to a missing group is 404 `not_found`. An unknown user is 400 `invalid_reference`. (src: backend/internal/database/groupstore/groupstore.go#Store.AddMember) (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations)
6. Removing a member who is not in the group is 404 `not_found`. (src: backend/internal/database/groupstore/groupstore.go#Store.RemoveMember) No test pins this.
7. The staff scope of a user is every group the user belongs to, and every category and type pair those groups cover, read in one statement. A group with no scope row still counts as a group. (src: backend/internal/database/groupstore/groupstore.go#Store.StaffScopeForUser) (src: backend/queries/groups.sql:74) (test: backend/internal/database/groupstore_staff_scope_test.go#TestGroupStore_StaffScopeForUser_OneStatement)
8. The scope is loaded for a request only when the caller is staff and the instance enforces scope. For administrators, requesters and every request under enforcement-off, the viewer build reads no group rows. The ticket list is separate: for the queues `mine` and `my_groups` the store reads the caller's groups whoever the caller is, administrators included, and a staff member under enforcement has the groups and the scope rows read for any queue. The REST list defaults to `mine`, so an administrator's default list reads the groups. (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/server/viewer.go#Server.loadScope) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/internal/server/handler_tickets.go#Server.handleListTickets) No test pins the list's group reads.
9. `ticket_scope_enforced` is off when no row exists. A stored value that is not a boolean reads as on, so a damaged row fails closed. (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom) (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced) (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_OffByDefault)
10. A failed read of the setting, or of the staff member's groups, on a request that builds a viewer answers 500, and the handler does not run. (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/server/viewer.go#Server.finish) (spec: DESIGN.md, section "Groups & Scope")
11. With enforcement off, every staff member sees every ticket. This is the behaviour of every release before enforcement. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/domain/ticket/visibility.go#TicketVisibility) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_EnforcementOffStaffSeesAll) (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_OffByDefault)
12. With enforcement on, a staff member sees a ticket when any one of these holds: they reported it; it is assigned to them; it is assigned to one of their groups; or its category, or its category and type, is covered by one of their group scope rows. Items never count. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/domain/ticket/visibility.go#covers) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_CategoryLevelScope)
13. An unassigned ticket in a category the staff member covers is visible to them. That is the pickup case. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff) (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_ListIncludesUnassignedInScope)
14. With enforcement on, a staff member in no group sees only the tickets they reported or are assigned. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_StaffWithNoScope)
15. An administrator sees every ticket whatever the setting. A requester sees only the tickets they reported. A role nobody recognises is a requester. (src: backend/internal/domain/ticket/visibility.go#TicketVisibility) (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Admin) (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_ReportingUser) (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_UnknownRoleIsReporter)
16. One rule decides a single ticket and a list. A ticket that the caller may not see answers 404 with the same body as a ticket that does not exist. The list and search run the same rule in SQL. (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/server/ticket_access.go#ticketNotFound) (src: backend/queries/tickets.sql:262) (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_HidesOutOfScopeTicket) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility)
17. A list or search with a group named as a filter (`assignee_group_id`) is refused 403 `forbidden` for a staff member under enforcement who is not in that group, whatever the queue or the search term. An administrator is never refused. (src: backend/internal/domain/ticket/scope.go#ResolveQueue) (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_GroupFilterRespectsScope) (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue_GroupNotMemberRefused)
18. The queues are named by the `scope` parameter: `mine`, `assigned_to_me`, `my_groups`, `unassigned`, `all` and `visible`. The REST list defaults to `mine`; MCP `list_tickets` defaults to `visible`. The predicates are in the queue arm of the list query (`queue` in `ListTicketsFiltered`). (src: backend/internal/domain/ticket/scope.go#ParseScope) (src: backend/internal/domain/ticket/scope.go#queueFor) (src: backend/internal/domain/ticket/scope.go#ResolveQueue) (src: backend/queries/tickets.sql:262) (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue_Pinned)

    - `mine`: the assignee user is the caller, or the assignee group is one of the caller's groups.
    - `assigned_to_me`: the assignee user is the caller.
    - `my_groups`: the assignee group is one of the caller's groups.
    - `unassigned`: no assignee user and no assignee group.
    - `all` and `visible`: no queue predicate. They list whatever the visibility rule admits.

    Under scoped visibility `mine` is widened to everything the scope admits, because an unassigned ticket in a covered category must not be missed. A requester's queues are everything they may see. `all` is for administrators only, and `unassigned` needs the Available queue to be open to the caller; either refusal is 403 `forbidden` "only admins can use this scope" (the same words answer a closed Available queue).

    A request that names `reporter_id`, `requester` or `assignee_group_id` is not on a queue for `mine`, `unassigned`, `all` and `visible`. For those four the scope is then neither applied nor refused: `all` and `visible` list what the visibility rule admits, and the group filter's own check (Rule 17) still applies to a named group. `assigned_to_me` and `my_groups` still apply their predicate when a named set is present. So with a named set, `all` and `unassigned` are not refused to a non-administrator, because their scope is not applied.19. The Available queue is open to an administrator always, and to a staff member only when `available_queue_roles` lists `staff`. A missing row lists no role. (src: backend/internal/domain/admin/service.go#Service.AvailableQueueAllowed) (src: backend/internal/domain/admin/service.go#Service.AvailableQueueRoles) (test: backend/internal/domain/admin/available_queue_test.go#TestAvailableQueueAllowed)
20. The `unassigned` queue is a ticket with no assignee user and no assignee group. The `my_groups` queue is a ticket whose assignee group is one of the caller's groups. (src: backend/queries/tickets.sql:262)
21. Under enforcement, a staff member's `visible` search returns what their scope admits, and nothing more. The search term never widens it. (src: backend/queries/tickets.sql:262) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility)
22. A group is deleted in one transaction. The group row is locked first, so no ticket can be assigned to it during the delete. Every ticket that names the group is unassigned, open or closed. Each one gets an `unassigned` audit entry naming the actor. The group row is then deleted, and its memberships and scope rows go with it by cascade. If any step fails, nothing is applied. (src: backend/internal/domain/ticket/service.go#Service.DeleteGroup) (src: backend/internal/database/ticketstore/ticketstore.go#Store.UnassignForGroup) (src: backend/queries/tickets.sql:158) (src: backend/queries/tickets.sql:166) (test: backend/internal/database/group_delete_test.go#TestDeleteGroup_CommitsTheUnassignmentTheAuditAndTheDelete) (test: backend/internal/database/group_delete_test.go#TestDeleteGroup_AFailedDeleteRollsBackTheUnassignmentAndItsAudit) (test: backend/internal/database/group_delete_test.go#TestDeleteGroup_AnAssignmentDuringTheDeleteWaitsThenFails)
23. Deleting an unknown group is 404 `not_found`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.UnassignForGroup) (test: backend/internal/database/ticketstore/unassign_group_test.go#TestGroupDelete_UnknownGroupIsNotFound)
24. A staff member may add another staff member as a follower only when that person can see the ticket under this rule. (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) (test: backend/internal/server/handler_followers_add_test.go#TestAddFollower_TheTargetMustBeAbleToSeeTheTicketUnderScope)
25. Every staff member and administrator reads the group list at `GET /api/v1/groups`, which returns each group's id, name and description. Membership and scope are not in that list. (src: backend/internal/server/routes.go#Server.groupsRouter) (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroups)
26. Turning enforcement on warns when a machine client's service user is in no group, and the client then sees no tickets. The settings save returns the warning with its answer. (src: backend/internal/server/handler_admin_settings.go#Server.scopeEnforcementWarning) (test: backend/internal/server/service_account_actor_test.go#TestOAuthClient_ScopeEnforcementFollowsItsServiceUser)

## Edge cases

1. A staff member in no group, under enforcement, sees their own reports and assignments only. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_StaffWithNoScope)
2. A ticket assigned to a group the staff member is not in, in a category they cover, is visible through the category row. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff)
3. A ticket assigned to another group, in a category the staff member does not cover, is not visible. (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff)
4. Naming a group that the staff member belongs to, as a filter, is allowed. (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_GroupFilterStillWorksForMembers)
5. A requester who names an `assignee_group_id` is refused. (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer)
   > [!question] No test pins this. The capability row (`ListGroupNotMember`) and the filter rule say it; a test should pin it.
6. A requester's own ticket is visible to them whatever the scope. (test: backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_ReportingUserUnaffected)
7. A group with a name that differs only in letter case is a different group. (src: backend/internal/database/migrations/000001_init.up.sql:60)
   > [!question] No test pins this. The schema compares exactly as written, so `Ops` and `ops` can both exist. Is that intended?
8. A soft-deleted user keeps every membership, because the application never removes a user row. A group's member list skips a user it cannot read. (src: backend/queries/users.sql:72) (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroupMembers)
   > [!question] No test pins this. Is it intended that a deleted user's memberships stay in the table? (Same question as [[data-catalogue-and-groups]], edge case 9.)
9. The security-warnings page reads `ticket_scope_enforced` through the service, which reads a failed read as off. The OAuth-client warning is then not shown. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings) (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced)
   > [!question] [[adr-0013-viewer-layer]] says a failed read of the scope setting answers 500 on every route that builds a viewer. This page builds no viewer, so it fails open. Is the difference intended? See also [[adr-0014-fail-closed-defaults]].

## Flows

How a request decides what a staff member may see of one ticket. The viewer is built once per request, and the same rule answers the single ticket, the list and the search. (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/domain/ticket/visibility.go#CanView)

```mermaid
flowchart TD
    A[Request with a signed-in caller] --> B[buildViewer: kind from role]
    B --> C{Admin?}
    C -- yes --> Z1[sees every ticket]
    C -- no --> D{Staff?}
    D -- no --> E[requester: reported tickets only]
    D -- yes --> F{Enforcement on?}
    F -- no --> Z1
    F -- yes --> G[load groups and covered pairs]
    G --> H{reporter, assignee,<br/>or assignee group in my groups?}
    H -- yes --> Z2[visible]
    H -- no --> I{category or type<br/>covered by my scope?}
    I -- yes --> Z2
    I -- no --> Z3[404, as for a ticket that does not exist]
```

Caption: the visibility rule as the code applies it, in its order: the role first, then the switch, then the four ways a scoped staff member can see a ticket. (src: backend/internal/domain/ticket/visibility.go#CanView) (src: backend/internal/server/viewer.go#Server.finish)

The list does not reuse the viewer's loaded scope. Just before its query runs, the store reads the caller's groups (`ListGroupsForUser`) and, under scoped visibility, the caller's scope rows (`ListStaffScopeRows`), in two more statements. It passes five arrays: `mine_group_ids` (the groups, for `mine` and `my_groups`), `scope_group_ids` (the same groups, for the scoped arms), `scope_category_ids` (the whole-category rows), and `scope_type_category_ids` and `scope_type_ids` (the type rows). A type row puts its category in the same position of `scope_type_category_ids` as its type in `scope_type_ids`, and the query pairs the two by ordinality (`WITH ORDINALITY`). A type row is therefore matched by position, and the two arrays must be built in step. The visibility block is repeated in `ListTicketsFiltered` (in its `reply_hits` CTE and in its main condition) and in `CountTicketsFiltered` and `TicketVolumeByDay`; the copies must stay in step. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/queries/groups.sql:41) (src: backend/queries/tickets.sql:254) (src: backend/queries/tickets.sql:262) (src: backend/queries/tickets.sql:554) (src: backend/queries/tickets.sql:789)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row) |
|---|---|---|---|
| GET | `/api/v1/groups` | listGroupsForAssignment | Staff and administrators with MFA. A key needs `groups:read` (GroupsList). |
| GET | `/api/v1/admin/groups` | listGroups | Administrators (AdminOther). A key needs `groups:read`. |
| POST | `/api/v1/admin/groups` | createGroup | Administrators (AdminOther). A key needs `groups:write`. |
| GET | `/api/v1/admin/groups/{id}` | getGroup | Administrators (AdminOther). A key needs `groups:read`. |
| PATCH | `/api/v1/admin/groups/{id}` | updateGroup | Administrators (AdminOther). A key needs `groups:write`. |
| DELETE | `/api/v1/admin/groups/{id}` | deleteGroup | Administrators (AdminOther). A key needs `groups:write`; it unassigns the group's tickets. |
| GET | `/api/v1/admin/groups/{id}/members` | listGroupMembers | Administrators. A key needs `groups:read`. |
| POST | `/api/v1/admin/groups/{id}/members` | addGroupMember | An administrator's session only (AdminOtherSession). |
| DELETE | `/api/v1/admin/groups/{id}/members/{userId}` | removeGroupMember | An administrator's session only (AdminOtherSession). |
| GET | `/api/v1/admin/groups/{id}/scopes` | listGroupScopes | Administrators. A key needs `groups:read`. |
| POST, DELETE | `/api/v1/admin/groups/{id}/scopes` | addGroupScope, removeGroupScope | An administrator's session only (AdminOtherSession). |
| GET | `/api/v1/tickets` | listTickets | Staff and administrators, and a requester for their own tickets (`scope`, `assignee_group_id`). A key needs `tickets:read`. |
| GET | `/api/v1/tickets/{id}` | getTicket | Whoever the visibility rule admits; a ticket out of reach is 404. |

Every admin route in this table sits under `adminRouter`, which requires the administrator role and MFA. (src: backend/internal/server/routes.go#Server.adminRouter) The membership and scope writes deny machine credentials by route, which is why a key cannot change them even with `groups:write`. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

### MCP tools

`list_tickets` takes the same `scope` and `assignee_group_id` as the REST list, and `get_ticket` follows the same visibility rule. No MCP tool reads or changes a group. (src: backend/internal/domain/capability/table.go#buildTable)

### UI

- `/admin/groups`: the Groups page, `frontend/src/pages/admin/GroupsPage.tsx#GroupsPage`. Create, rename, delete and members. The page does not show or change scope rows; those are managed in the classification editor ([[cti-linked-groups]]). (src: frontend/src/router.tsx#adminGroupsRoute)
- `/admin/settings/privacy`: **Ticket visibility** (`frontend/src/pages/admin/settings/sections/TicketVisibilitySection.tsx`) and the **Available queue** control (`frontend/src/components/admin/AvailableQueueSection.tsx#AvailableQueueSection`). The visibility label is "Limit staff to their group scope".
- `/tickets`: the ticket list, `frontend/src/pages/TicketListPage.tsx`, with the queue views. (src: frontend/src/router.tsx#ticketsRoute)

![Privacy settings: limit staff to their group scope, the Available queue, audit log visibility and the requester name mask](../../assets/screenshots/19-admin-settings-privacy.png)

*Screen: system settings, privacy, signed in as Alex Rivera (admin), main seed. Shot 19-admin-settings-privacy.png, captured at 886631b18f9b.*

![My Group's Tickets list with its view tabs above a table of group tickets with status, priority and SLA columns](../../assets/screenshots/49-ticket-views-groups.png)

*Screen: my group's tickets, signed in as Jordan Blake (staff), extras seed. Shot 49-ticket-views-groups.png, captured at 886631b18f9b.*

## Configuration

Settings keys (see [[settings-keys]]). Both are session-only: an API key or an OAuth client that sends one is refused with `403 session_required`. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/handler_visibility_settings_test.go#TestVisibilitySettings_AreSessionOnly)

- `ticket_scope_enforced`: boolean. Off by default. Turning it on is the switch for Rules 8 to 17. (src: backend/internal/domain/admin/settings.go#KeyTicketScopeEnforced)
- `available_queue_roles`: a list of roles, read for the Available queue. Absent means no staff. (src: backend/internal/domain/admin/settings.go#KeyAvailableQueueRoles) (test: backend/internal/domain/admin/available_queue_test.go#TestAvailableQueueRoles_IsKnownAndSessionOnly)

Environment variables: none.

## Events and audit

- Deleting a group raises the `ticket.assigned` event kind for each ticket it unassigns. (src: backend/internal/domain/ticket/service.go#raiseUnassigned) (see [[events-and-outbox]])
- Deleting a group writes one `unassigned` audit entry on entity `ticket` for each ticket it returns to the queue, naming the administrator. (src: backend/internal/domain/ticket/service.go#Service.DeleteGroup) (see [[audit]])
- Archiving and restoring a group write one audit entry each, on entity `group` (`group_archived` and `group_restored`), with `group_name` and `active` before and after, in the same transaction as the change. A refused archive (the catch-all group, 409) writes nothing. Creating or renaming a group, and adding or removing a member or a scope row, write no audit entry. (src: backend/internal/server/handler_admin_groups.go#Server.handleCreateGroup) No test pins the absence.
- Turning `ticket_scope_enforced` on or off writes no audit entry, like the other plain settings. The save is `handleUpdateSettings`, which writes the body's keys through `SetRaw` and writes no audit entry itself. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) No test pins the absence.

## Security notes

- **Scope is an authorisation decision.** A staff member's reach is their memberships. Adding someone to a group, or attaching a group to a node, widens what they may open. Both are session-only writes by an administrator. (src: backend/internal/server/routes.go#Server.adminRouter) See [[adr-0013-viewer-layer]].
- **Enforcement fails closed on a damaged value and on a failed read of the viewer.** The one exception is the security-warnings page (Edge case 9), which fails open. (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom) (src: backend/internal/server/viewer.go#Server.finish)
- **A key can delete a group.** `groups:write` covers group creation, rename and delete. A delete unassigns the group's tickets and writes an audit entry for each, so the effect is visible but not refused. (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/server/routes.go#Server.adminRouter)
- **The membership list is not in the staff list.** `GET /api/v1/groups` answers ids and names only, to any staff member. (src: backend/internal/server/handler_admin_groups.go#Server.handleListGroups)

## Tests that pin it

- `backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff`: the four ways a scoped staff member sees a ticket, and the cases they do not.
- `backend/internal/domain/ticket/visibility_test.go#TestCanView_EnforcementOffStaffSeesAll`: enforcement off leaves every ticket visible to staff.
- `backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_AgreesWithCanView`: the list mode agrees with the single-ticket rule.
- `backend/internal/domain/ticket/scope_test.go#TestResolveQueue_GroupNotMemberRefused`: the group-filter refusal, for every scope value, and the administrator and requester cases.
- `backend/internal/domain/ticket/scope_test.go#TestResolveQueue_Pinned`: the queue each scope value names.
- `backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_HidesOutOfScopeTicket`: a ticket out of scope is 404 over HTTP.
- `backend/internal/server/handler_ticket_scope_test.go#TestTicketScope_GroupFilterRespectsScope`: a group filter the staff member is not in is 403, with and without a search term.
- `backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility`: the list query applies the rule.
- `backend/internal/database/groupstore_staff_scope_test.go#TestGroupStore_StaffScopeForUser_OneStatement`: the scope loads in one statement.
- `backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced`: a non-boolean value reads as on.
- `backend/internal/database/group_delete_test.go#TestDeleteGroup_CommitsTheUnassignmentTheAuditAndTheDelete`: the delete unassigns, audits and removes the row.
- `backend/internal/database/group_delete_test.go#TestDeleteGroup_AFailedDeleteRollsBackTheUnassignmentAndItsAudit`: a failed delete undoes the unassignment and its audit.
- `backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors`: the group name rules and the 404 answers.
- `backend/internal/domain/admin/available_queue_test.go#TestAvailableQueueAllowed`: the Available queue's role rule.

## Rebuild checklist

- [x] C1 Tables listed and linked: `groups`, `group_members`, `group_scopes`, `tickets` (the assignee and classification columns), `settings`.
- [x] C2 Routes listed with operationId and capability cell.
- [x] C3 MCP twins listed; none for groups.
- [x] C4 Settings keys linked: `ticket_scope_enforced`, `available_queue_roles`. No environment variables.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit actions listed; the absent audit is stated.
- [x] C7 UI pages and components named by path.
- [x] C8 Pinning tests named; untested rules are marked.
- [x] C9 Related ADRs linked: [[adr-0013-viewer-layer]], [[adr-0014-fail-closed-defaults]].
- [x] C10 Open questions flagged.
- [x] C11 Every rule a rebuilder needs is stated here.
- [x] Feature-specific: the visibility rule and its order (Rules 11 to 15); the group-filter refusal (Rule 17); the queues and the Available queue (Rules 18 to 20); the group delete's transaction and audit (Rule 22); the admin and staff split (the table above).

## Open questions

> [!question] Membership is not checked for role or account state. A requester, a disabled user or a service account can be added to a group, and the list of members does not say so. Should the add refuse them? (Rule 4)

> [!question] The security-warnings page reads the scope setting in a way that fails open, against ADR-0013's rule for routes that build a viewer. (Edge case 9)

> [!question] A group can be deleted by a key that holds `groups:write`, with no session and no second step. The delete is audited, but it is destructive. Should the delete be session-only, as membership and scope writes are? (Rule 22)

> [!question] Group names are unique but case-sensitive, and deleted users keep their memberships. Both are as the schema allows. Are they intended? (Edge cases 7 and 8)
