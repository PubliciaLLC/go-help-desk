---
title: Package group
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/group/**
  - backend/internal/database/groupstore/**
design_sections:
  - Groups & Scope
migrations: []
openapi_tags: []
aliases: [group package]
---
# Package group

`backend/internal/domain/group`, with its adapter `backend/internal/database/groupstore`

## Responsibility

The package owns staff groups: a named set of members, the category and type scopes a group covers, and whether a group is active or archived. It answers which active groups cover a ticket's category and type, which scopes a staff member's groups grant, which members staff email may reach, and what a set of group ids is called. It deletes a group no ticket holds and archives or restores one, and it describes the audit entries those two changes write. It does not assign a ticket to a group, and it does not decide what a staff member may see; the ticket and viewer packages use its answers. The chapter that states the product rules is [[groups-and-scope]].

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and `internal/domain/audit` (only `audit.go`, to build the archive, restore and delete entries). It imports no other module package. (src: backend/internal/domain/group/audit.go#ActiveChangeEntry)
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Persistence is the `Store` interface and the optional `ScopeLoader` interface here, implemented by `backend/internal/database/groupstore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Group` | type | ID, Name, Description and `Active`. `Active` is false for an archived group: kept for the tickets that hold it, never offered for a new assignment (migration 000081) (src: backend/internal/domain/group/group.go#Group) |
| `GroupScope` | type | GroupID, CategoryID, and an optional TypeID. Items are not part of a scope (src: backend/internal/domain/group/group.go#GroupScope) |
| `GroupScope.IsInScope` | method | Whether a ticket's category and type fall in the scope (src: backend/internal/domain/group/group.go#GroupScope.IsInScope) |
| `ErrNotFound`, `ErrValidation`, `ErrNameTaken`, `ErrInvalidReference`, `ErrInUse` | var | Sentinels for a missing group, membership or scope; a blank name or a NUL character; a duplicate name; a reference to a missing user, category or type; and a delete of a group a ticket holds (src: backend/internal/domain/group/group.go#ErrInUse) |
| `Store` | interface | Group, member, scope, name-lookup and delete methods; `Update` and `Delete` take the acting person so the store can write the audit entry (src: backend/internal/domain/group/store.go#Store) |
| `ScopeLoader` | interface | Optional. Answers a user's groups and scope pairs in one call (src: backend/internal/domain/group/store.go#ScopeLoader) |
| `Service.Create`, `Service.Update` | method | Trim the name and refuse a blank one or a NUL character; `Create` makes the group active (src: backend/internal/domain/group/service.go#Service.Create) |
| `Service.Delete` | method | Passes to `Store.Delete` with the actor; a group a ticket holds answers `ErrInUse` (src: backend/internal/domain/group/service.go#Service.Delete) |
| `Service.GroupNames` | method | Names many group ids in one statement, archived groups included (src: backend/internal/domain/group/service.go#Service.GroupNames) |
| `Service.AddMember`, `Service.RemoveMember`, `Service.ListMembers`, `Service.ListGroupsForUser` | method | Pass through to the store (src: backend/internal/domain/group/service.go#Service.AddMember) |
| `Service.ListMailableMembers` | method | The members staff email can reach (src: backend/internal/domain/group/service.go#Service.ListMailableMembers) |
| `Service.StaffScope` | method | The groups a user belongs to and the scope pairs they cover (src: backend/internal/domain/group/service.go#Service.StaffScope) |
| `Service.AddScope`, `Service.RemoveScope`, `Service.ListScopes` | method | Scope maintenance (src: backend/internal/domain/group/service.go#Service.AddScope) |
| `Service.GetGroupsForTicket` | method | Active groups whose scope covers a category and type, through `ListGroupsInScope` (src: backend/internal/domain/group/service.go#Service.GetGroupsForTicket) |
| `Service.ListGroupsForExactScope` | method | Groups whose scope is exactly one node: the category, or one type (src: backend/internal/domain/group/service.go#Service.ListGroupsForExactScope) |
| `AuditEntity` | const | `"group"`, the entity type of a group's audit entries (src: backend/internal/domain/group/audit.go#AuditEntity) |
| `ActiveChangeEntry` | func | The `group_archived` or `group_restored` entry, or nil when `active` did not change; both sides carry `group_name` and `active` (src: backend/internal/domain/group/audit.go#ActiveChangeEntry) |
| `DeletedEntry` | func | The `group_deleted` entry: `group_name` and `active` before, nothing after (src: backend/internal/domain/group/audit.go#DeletedEntry) |

## Rules

1. A group name is trimmed, and a blank name is refused with `ErrValidation`. A NUL character in the name or the description is refused the same way, because Postgres cannot store it. `Create` and `Update` both apply it, and no other check (no length limit). A new group is active. (src: backend/internal/domain/group/service.go#Service.Create) (src: backend/internal/domain/group/service.go#Service.Update) (src: backend/internal/domain/group/service.go#checkText) (test: backend/internal/domain/group/validation_test.go#TestGroupService_BlankNameIsErrValidation) (test: backend/internal/domain/group/validation_test.go#TestGroupService_NULInNameOrDescriptionIsErrValidation) (test: backend/internal/domain/group/service_test.go#TestCreate_IsActive)
2. A group name must be unique. The store reports a duplicate name (unique violation on `groups_name_key`) as `ErrNameTaken`, on create and on update. The service does not check it. (src: backend/internal/database/groupstore/groupstore.go#Store.Create) (src: backend/internal/database/groupstore/groupstore.go#isGroupNameTaken) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors) (no store-level test pins it; the test above reaches it end to end through the HTTP handler)
3. A scope with no TypeID covers every type under its category, and also a ticket with no type. A scope with a TypeID covers only a ticket of that type, and a ticket with no type is never covered by it. (src: backend/internal/domain/group/group.go#GroupScope.IsInScope) (test: backend/internal/domain/group/group_test.go#TestGroupScope_IsInScope)
4. `ListGroupsInScope` returns each active group once, ordered by name, whose scope has the ticket's category and either no type or the ticket's type. An archived group is left out, so routing never offers it. (src: backend/queries/groups.sql:69) (src: backend/internal/database/groupstore/groupstore.go#Store.ListGroupsInScope) (test: backend/internal/database/group_archived_pick_test.go#TestListGroupsInScope_LeavesOutArchivedGroups)
5. `ListGroupsForExactScope` matches only a scope with the same type; a null type matches only a category-level scope. It has no filter on `active`, so an archived group is listed. (src: backend/queries/groups.sql:77) (src: backend/internal/database/groupstore/groupstore.go#Store.ListGroupsForExactScope) (test: backend/internal/database/groupstore/groupstore_active_test.go#TestGroupStore_EveryReadCarriesActive)
6. `StaffScope` reads the user's groups and scopes in one call when the store implements `ScopeLoader`. Otherwise it reads the groups, then each group's scopes. Both paths return the same answer, and a failed read is an error, not an empty scope. (src: backend/internal/domain/group/service.go#Service.StaffScope) (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_FallsBackToPerGroupReads) (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_UsesTheStoreWhenItCanAnswerInOneStatement) (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_AFaultIsAnError)
7. A group with no scope still counts as a group the user belongs to. The per-group path keeps it; the single statement keeps it as a row with a null category, which the store turns into a group id and no scope pair. The one statement does not filter on `active`: an archived group's members keep its scope. (src: backend/queries/groups.sql:85) (src: backend/internal/database/groupstore/groupstore.go#Store.StaffScopeForUser) (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_FallsBackToPerGroupReads) (test: backend/internal/database/groupstore_staff_scope_test.go#TestGroupStore_StaffScopeForUser_OneStatement)
8. `ListMailableMembers` returns only members that are not deleted, not disabled, not service accounts, and whose role is staff or admin, ordered by id. The plain `ListMembers` returns everyone. (src: backend/queries/groups.sql:35) (src: backend/internal/database/groupstore/groupstore.go#Store.ListMailableMembers) (test: backend/internal/database/groupstore/mailable_members_test.go#TestListMailableMembers_LeavesOutWhoCannotBeMailed) (DB test, Postgres needed)
9. Adding a member for a missing user returns `ErrInvalidReference`. Adding a member to a missing group returns `ErrNotFound`. A scope that names a missing category or type, or a type that belongs to another category (`group_scopes_type_category_fk`), returns `ErrInvalidReference`; a scope for a missing group returns `ErrNotFound`. Removing a member or a scope that does not exist returns `ErrNotFound`. Adding a member or a scope that already exists is a silent no-op (`ON CONFLICT DO NOTHING`). (src: backend/internal/database/groupstore/groupstore.go#Store.AddMember) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope) (src: backend/internal/database/groupstore/groupstore.go#Store.RemoveMember) (src: backend/internal/database/groupstore/groupstore.go#Store.RemoveScope) (src: backend/queries/groups.sql:26) (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations) (DB test)

> [!question] No test pins the silent duplicate member or scope.
10. `Store.Update` runs in one transaction. It locks the group row (`GetGroupForUpdate`), changes the row, and writes an archive or restore entry only when `active` changed (`ActiveChangeEntry` compares the locked row with the new one), so archiving an archived group writes nothing, a rename alone writes nothing, and two concurrent archives write one entry. An entry the database refuses fails the change. `Create`, renames, membership edits and scope edits are not audited. (src: backend/internal/database/groupstore/groupstore.go#Store.Update) (src: backend/internal/database/groupstore/txn.go#lockGroup) (src: backend/internal/database/groupstore/txn.go#writeAudit) (src: backend/internal/domain/group/audit.go#ActiveChangeEntry) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_WritesOneEntryOnATransition) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_ARaceWritesOneEntry) (test: backend/internal/database/group_archive_test.go#TestGroupAudit_RolledBackWithTheChange) (test: backend/internal/domain/group/audit_test.go#TestGroupActiveChangeEntry)
11. `Store.Delete` runs in one transaction. It locks the group row, counts the tickets that hold it as assignee group (of any status, after the lock), and refuses with `ErrInUse` ("archive it instead") when there is one. Otherwise it writes the `group_deleted` entry, then deletes the group, and its members and scope rows go with it. A ticket assigned to the group between the count and the delete meets the database's `ON DELETE RESTRICT` on `tickets.assignee_group_id` (migration 000081), which is mapped to the same `ErrInUse`. A group that does not exist is `ErrNotFound`. (src: backend/internal/database/groupstore/groupstore.go#Store.Delete) (src: backend/queries/groups.sql:94) (src: backend/internal/domain/group/audit.go#DeletedEntry) (test: backend/internal/database/group_delete_test.go#TestGroupDelete_RefusesAGroupAnyTicketHolds) (test: backend/internal/database/group_delete_test.go#TestGroupDelete_UnusedGroupGoesWithItsMembersAndScopesAndIsAudited) (test: backend/internal/database/group_delete_test.go#TestGroupDelete_AnAssignmentDuringTheDeleteMakesItInUse) (test: backend/internal/database/group_delete_test.go#TestGroupDelete_UnknownGroupIsNotFound) (test: backend/internal/database/group_delete_test.go#TestGroupDelete_RolledBackWithTheChange)
12. `Store.GroupNames` maps each given id to its name in one statement (`GetGroupNamesByIDs`), archived groups included; an id with no row (a group deleted while no ticket held it) is left out of the map and is not an error. The audit log and the ticket activity feed use it to show a group's name beside its id (#598), but only to a viewer who may read groups (`mayReadGroups`: a session, or a credential holding `groups:read`). (src: backend/internal/database/groupstore/groupstore.go#Store.GroupNames) (src: backend/queries/groups.sql:20) (test: backend/internal/database/groupstore/groupstore_names_test.go#TestGroupStore_GroupNames)
13. Every read of a group carries `Active`. (src: backend/internal/database/groupstore/groupstore.go#Store.GetByID) (test: backend/internal/database/groupstore/groupstore_active_test.go#TestGroupStore_EveryReadCarriesActive)
14. A store built with `New` joins the transaction its queries are already bound to; one built with `NewWithDB` opens its own transaction for `Update` and `Delete`, retried through `dbretry.Do` on a deadlock or serialization failure. (src: backend/internal/database/groupstore/txn.go#Store.inTx) (src: backend/internal/database/groupstore/groupstore.go#NewWithDB)

## Edge cases

1. A group name with only whitespace is refused before any store call. (test: backend/internal/domain/group/validation_test.go#TestGroupService_BlankNameIsErrValidation)
2. A NUL character in the name or the description is refused before any store call. (test: backend/internal/domain/group/validation_test.go#TestGroupService_NULInNameOrDescriptionIsErrValidation)
3. A duplicate group name is refused with `ErrNameTaken`. (src: backend/internal/database/groupstore/groupstore.go#isGroupNameTaken) (test: backend/internal/server/handler_admin_clienterrors_groups_test.go#TestAdminGroups_ClientErrors) (cases "create duplicate name" and "patch name of another group", both `409 group_name_taken`)

4. Deleting a group a ticket holds, whatever the ticket's status, answers `ErrInUse` and changes nothing. (test: backend/internal/database/group_delete_test.go#TestGroupDelete_RefusesAGroupAnyTicketHolds) (test: backend/internal/domain/group/service_test.go#TestDelete_InUseIsErrInUse)
5. A ticket assigned to the group while its delete is running makes the delete answer `ErrInUse`. (test: backend/internal/database/group_delete_test.go#TestGroupDelete_AnAssignmentDuringTheDeleteMakesItInUse)
6. Two archives of one group at once write one `group_archived` entry. (test: backend/internal/database/group_archive_test.go#TestGroupArchive_ARaceWritesOneEntry)

## Who calls it

- `backend/internal/database/groupstore/groupstore.go` implements `Store` and `ScopeLoader`; `groupstore/txn.go` holds the transaction and audit helpers.
- `backend/internal/server/handler_admin_groups.go` calls it for the admin routes: create, read, update (`name`, `description`, `active`), delete (`204`), members and scopes, and the two category and type reads. Before an archive or a delete it asks `refuseCatchAllGroup`, which answers `409 group_is_auto_assign` for the group named by the `auto_assign_group_id` setting. (src: backend/internal/server/handler_admin_groups.go#Server.handleUpdateGroup) (src: backend/internal/server/handler_admin_groups_catchall.go#Server.refuseCatchAllGroup)
- `backend/internal/server/respond.go#handleError` maps the sentinels to HTTP status: `ErrNameTaken` to `409 group_name_taken`, `ErrInUse` to `409 group_in_use`, `ErrInvalidReference` to `400 invalid_reference`. `backend/internal/server/server.go` holds the service. (src: backend/internal/server/respond.go#handleError)
- `backend/internal/server/handler_tickets.go#Server.Routing` asks `GetGroupsForTicket` for the routing of a new ticket; the first group by name wins. (src: backend/internal/server/handler_tickets.go#Server.Routing)
- `backend/internal/server/viewer.go` asks `StaffScope` for the request viewer's scope. (src: backend/internal/server/viewer.go#Server.loadScope)
- `backend/internal/server/audit_names.go` asks `GroupNames` for the audit log (`handler_admin_audit.go`) and the ticket activity feed (`handler_tickets.go`), and only when the viewer passes `mayReadGroups`. (src: backend/internal/server/audit_names.go#mayReadGroups)
- `backend/internal/server/handler_admin_users.go` asks `ListGroupsForUser`; `handler_admin_settings.go` asks `GetByID` to refuse an `auto_assign_group_id` that names no group or an archived group; `ticket_scope.go` asks `ListMembers`.
- `backend/internal/server/notify/staff.go` asks `ListMailableMembers` through its own narrow interface.
- `backend/cmd/server/main.go` builds the service.

## Tests

- `backend/internal/domain/group/group_test.go`: `TestGroupScope_IsInScope`.
- `backend/internal/domain/group/service_test.go`: `TestGroupService_Create_Valid`, `TestGroupService_Create_EmptyName`, `TestGroupService_AddScope_ListScopes_RemoveScope`, `TestCreate_IsActive`, `TestDelete_InUseIsErrInUse`, `TestDelete_PassesTheActor`.
- `backend/internal/domain/group/validation_test.go`: `TestGroupService_BlankNameIsErrValidation`, `TestGroupService_NULInNameOrDescriptionIsErrValidation`.
- `backend/internal/domain/group/audit_test.go`: `TestGroupActiveChangeEntry`, `TestGroupDeletedEntry`.
- `backend/internal/domain/group/staff_scope_test.go`: `TestService_StaffScope_FallsBackToPerGroupReads`, `TestService_StaffScope_UsesTheStoreWhenItCanAnswerInOneStatement`, `TestService_StaffScope_AFaultIsAnError`.
- `backend/internal/database/groupstore/mailable_members_test.go`: `TestListMailableMembers_LeavesOutWhoCannotBeMailed` (Postgres). `groupstore_names_test.go`: `TestGroupStore_GroupNames`. `groupstore_active_test.go`: `TestGroupStore_EveryReadCarriesActive`.
- `backend/internal/server/handler_admin_clienterrors_groups_test.go`: `TestAdminGroups_ClientErrors` (duplicate name, through the handler).
- `backend/internal/database/group_archive_test.go`, `group_delete_test.go` and `group_archived_pick_test.go` (Postgres): the archive, delete and routing rules (Rules 4, 10 and 11).
- `backend/internal/database/fkmapping_test.go`: `TestGroupStore_ForeignKeyViolations` (Postgres).

## Chapters it serves

- [[groups-and-scope]]: the group model, the scope rule, archive and delete.
- [[cti-linked-groups]]: how groups attach to categories and types.
- [[notifications-and-email]]: staff email uses `ListMailableMembers`.
- [[ticket-lifecycle]] for ticket assignment that reads the groups.
- [[data-catalogue-and-groups]] for `groups`, `group_members` and `group_scopes`.
- [[audit]] for the `group_archived`, `group_restored` and `group_deleted` entries.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] A rebuild archives, restores and deletes a group in one transaction with its audit entry, and refuses to delete a group a ticket holds.

## Open questions

> [!question] The group service never checks that a scope's category exists, and never checks that the user it adds is a staff member. The store refuses a missing reference, and nothing in this package refuses a requester. Confirm that a requester in a group is allowed, and where that is enforced.
