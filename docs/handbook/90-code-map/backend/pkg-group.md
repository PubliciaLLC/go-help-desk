---
title: Package group
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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

`backend/internal/domain/group`

## Responsibility

The package owns staff groups: a named set of members, and the category and type scopes a group covers. It answers which groups cover a ticket's category and type, which scopes a staff member's groups grant, and which members staff email may reach. It does not assign a ticket to a group, and it does not decide what a staff member may see; the ticket and viewer packages use its answers.

## Imports

- Allowed: the standard library and `github.com/google/uuid`. It imports no other module package.
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Persistence is the `Store` interface and the optional `ScopeLoader` interface here, implemented by `backend/internal/database/groupstore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Group` | type | ID, Name, Description (src: backend/internal/domain/group/group.go#Group) |
| `GroupScope` | type | GroupID, CategoryID, and an optional TypeID. Items are not part of a scope (src: backend/internal/domain/group/group.go#GroupScope) |
| `GroupScope.IsInScope` | method | Whether a ticket's category and type fall in the scope (src: backend/internal/domain/group/group.go#GroupScope.IsInScope) |
| `ErrNotFound`, `ErrValidation`, `ErrNameTaken`, `ErrInvalidReference` | var | Sentinels for a missing group, membership or scope; a blank name; a duplicate name; a reference to a missing user, category or type (src: backend/internal/domain/group/group.go#ErrNameTaken) |
| `Store` | interface | Group, member, scope and lookup methods (src: backend/internal/domain/group/store.go#Store) |
| `ScopeLoader` | interface | Optional. Answers a user's groups and scope pairs in one call (src: backend/internal/domain/group/store.go#ScopeLoader) |
| `Service.Create`, `Service.Update` | method | Trim the name and refuse a blank one (src: backend/internal/domain/group/service.go#Service.Create) |
| `Service.AddMember`, `Service.RemoveMember`, `Service.ListMembers` | method | Pass through to the store (src: backend/internal/domain/group/service.go#Service.AddMember) |
| `Service.ListMailableMembers` | method | The members staff email can reach (src: backend/internal/domain/group/service.go#Service.ListMailableMembers) |
| `Service.StaffScope` | method | The groups a user belongs to and the scope pairs they cover (src: backend/internal/domain/group/service.go#Service.StaffScope) |
| `Service.AddScope`, `Service.RemoveScope`, `Service.ListScopes` | method | Scope maintenance (src: backend/internal/domain/group/service.go#Service.AddScope) |
| `Service.GetGroupsForTicket` | method | Groups whose scope covers a category and type, through `ListGroupsInScope` (src: backend/internal/domain/group/service.go#Service.GetGroupsForTicket) |
| `Service.ListGroupsForExactScope` | method | Groups whose scope is exactly one node: the category, or one type (src: backend/internal/domain/group/service.go#Service.ListGroupsForExactScope) |

## Rules

1. A group name is trimmed, and a blank name is refused with `ErrValidation`. Create and Update both apply it. (src: backend/internal/domain/group/service.go#Service.Create) (src: backend/internal/domain/group/service.go#Service.Update) (test: backend/internal/domain/group/validation_test.go#TestGroupService_BlankNameIsErrValidation) (test: backend/internal/domain/group/service_test.go#TestGroupService_Create_EmptyName)
2. A group name must be unique. The store reports a duplicate name as `ErrNameTaken`, on create and on update. The service does not check it. (src: backend/internal/database/groupstore/groupstore.go#Store.Create) (src: backend/internal/database/groupstore/groupstore.go#isGroupNameTaken) (No test pins `ErrNameTaken`.)
3. A scope with no TypeID covers every type under its category, and also a ticket with no type. A scope with a TypeID covers only a ticket of that type, and a ticket with no type is never covered by it. (src: backend/internal/domain/group/group.go#GroupScope.IsInScope) (test: backend/internal/domain/group/group_test.go#TestGroupScope_IsInScope)
4. `ListGroupsInScope` matches a group when its scope has the ticket's category and either no type or the ticket's type. (src: backend/queries/groups.sql:63) (src: backend/internal/database/groupstore/groupstore.go#Store.ListGroupsInScope)
5. `ListGroupsForExactScope` matches only a scope with the same type. A null type matches only a category-level scope. (src: backend/queries/groups.sql:71) (src: backend/internal/database/groupstore/groupstore.go#Store.ListGroupsForExactScope)
6. `StaffScope` reads the user's groups and scopes in one call when the store implements `ScopeLoader`. Otherwise it reads the groups, then each group's scopes. Both paths return the same answer. (src: backend/internal/domain/group/service.go#Service.StaffScope) (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_FallsBackToPerGroupReads) (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_UsesTheStoreWhenItCanAnswerInOneStatement)
7. A group with no scope still counts as a group the user belongs to. The per-group path keeps it; the single statement keeps it as a row with a null category. (test: backend/internal/domain/group/staff_scope_test.go#TestService_StaffScope_FallsBackToPerGroupReads) (src: backend/queries/groups.sql:74)
8. `ListMailableMembers` returns only active members whose role is staff or admin, and leaves out service accounts, disabled and deleted accounts, and requesters. The plain `ListMembers` returns everyone. (src: backend/queries/groups.sql:25) (src: backend/internal/database/groupstore/groupstore.go#Store.ListMailableMembers) (test: backend/internal/database/groupstore/mailable_members_test.go#TestListMailableMembers_LeavesOutWhoCannotBeMailed) (DB test, Postgres needed)
9. Adding a member for a missing user returns `ErrInvalidReference`. Adding a member to a missing group returns `ErrNotFound`. A scope that names a missing category or type returns `ErrInvalidReference`. (src: backend/internal/database/groupstore/groupstore.go#Store.AddMember) (src: backend/internal/database/groupstore/groupstore.go#Store.AddScope) (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations) (DB test)

## Edge cases

1. A group name with only whitespace is refused before any store call. (test: backend/internal/domain/group/validation_test.go#TestGroupService_BlankNameIsErrValidation)
2. A duplicate group name is refused with `ErrNameTaken`. (src: backend/internal/database/groupstore/groupstore.go#isGroupNameTaken)

> [!question] No test pins this. A rebuild should add a store test for the duplicate-name refusal before relying on it.

## Who calls it

- `backend/internal/database/groupstore/groupstore.go` implements `Store` and `ScopeLoader`.
- `backend/internal/database/ticketstore/ticketstore.go` imports the package. The note does not trace which call it makes.
- `backend/internal/server/handler_admin_groups.go` and `backend/internal/server/handler_admin_users.go` import the package.
- `backend/internal/server/handler_admin_settings.go` imports the package. The note does not trace which call it makes.
- `backend/internal/server/respond.go#handleError` maps the sentinels to HTTP status. `backend/internal/server/server.go` holds the service.
- `backend/cmd/server/main.go` builds the service.

## Tests

- `backend/internal/domain/group/group_test.go`: `TestGroupScope_IsInScope`.
- `backend/internal/domain/group/service_test.go`: `TestGroupService_Create_Valid`, `TestGroupService_Create_EmptyName`, `TestGroupService_AddScope_ListScopes_RemoveScope`.
- `backend/internal/domain/group/validation_test.go`: `TestGroupService_BlankNameIsErrValidation`.
- `backend/internal/domain/group/staff_scope_test.go`: `TestService_StaffScope_FallsBackToPerGroupReads`, `TestService_StaffScope_UsesTheStoreWhenItCanAnswerInOneStatement`, `TestService_StaffScope_AFaultIsAnError`.
- `backend/internal/database/groupstore/mailable_members_test.go`: `TestListMailableMembers_LeavesOutWhoCannotBeMailed` (Postgres).
- `backend/internal/database/fkmapping_test.go`: `TestGroupStore_ForeignKeyViolations` (Postgres).

## Chapters it serves

- [[groups-and-scope]]: the group model and the scope rule.
- [[cti-linked-groups]]: how groups attach to categories and types.
- [[notifications-and-email]]: staff email uses `ListMailableMembers`.
- [[ticket-lifecycle]] for ticket assignment that reads the groups.
- [[data-catalogue-and-groups]] for `groups`, `group_members` and `group_scopes`.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] The group service never checks that a scope's category exists, and never checks that the user it adds is a staff member. The store refuses a missing reference, and nothing in this package refuses a requester. Confirm that a requester in a group is allowed, and where that is enforced.
