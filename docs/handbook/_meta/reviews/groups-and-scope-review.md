---
title: "Review: groups-and-scope"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: groups-and-scope

First accuracy review of [[groups-and-scope]] at the pinned commit. Zero-tolerance area
(authorisation: the viewer layer and staff scope). Every numbered rule and edge case was checked.

## Summary verdict

**FAIL**, on two WRONG claims.

1. Rule 8: "Administrators, requesters and every request under enforcement-off read no group
   rows." The viewer build reads none for them. The ticket list does: for the queues `mine` and
   `my_groups` the store reads the caller's groups for every caller, an administrator included,
   whatever the setting. `mine` is the REST default.
2. UI: the Groups page is said to hold "the scope list". It does not. `GroupsPage.tsx` manages
   members only; no page lists a group's scope rows.

The verdict is FAIL only because the area is zero tolerance; each fix is one sentence. Five more
claims are imprecise, two of them on who may open which queue (Rule 18) and so worth care.

The writer's riskiest claims hold:

- `CanView` and the SQL list arm are the same rule (Rules 12, 16, 21). The SQL pairs the category
  array and the type array by position (`WITH ORDINALITY ... ON ty.n = c.n`). The note does not
  say so: see gap 1.
- `ticket_scope_enforced` fails closed on a damaged value (Rule 9), and the security-warnings page
  fails open on a failed read (Edge case 9). That page builds no viewer: confirmed in `routes.go`.
- The group delete locks the row, unassigns open and closed tickets, writes one audit entry each,
  in one transaction (Rule 22).
- Membership and scope writes are session-only; a key with `groups:write` can create, rename and
  delete a group.

Counts: 59 claims checked, 2 wrong, 5 imprecise, 2 unverifiable.

Method: read `visibility.go`, `scope.go`, `filter.go#AllowedForViewer`, `viewer.go` (server and
domain), `middleware/viewer.go`, `admin/service.go` (`Snapshot`, `scopeEnforcedFrom`,
`TicketScopeEnforced`, `AvailableQueue*`), `handler_admin_groups.go`, `groupstore.go`,
`group/service.go`, `ticket.Service.DeleteGroup`, `ticketstore` (`UnassignForGroup`, the list
parameters), `queries/groups.sql`, the list query in `queries/tickets.sql`, `routes.go`,
`handler_admin_settings.go`. Scratch database for the schema facts, dropped after. Tests run, all
pass: `TestCanView*`, `TestTicketVisibility*`, `TestResolveQueue*` (domain/ticket);
`TestTicketScopeEnforced*`, `TestAvailableQueue*` (domain/admin); `TestDeleteGroup*` (three),
`TestGroupStore_ForeignKeyViolations`, `TestGroupStore_StaffScopeForUser_OneStatement`,
`TestListFiltered_ScopedVisibility` (database).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `groups.name` is `TEXT NOT NULL UNIQUE`, cited to line 89 of `000001_init.up.sql` | Data, Edge case 7 | **IMPRECISE** (fact true, citation wrong) | Line 89 is `statuses.name`. `groups.name` is line 60. [[data-catalogue-and-groups]] cites line 60 | change `:89` to `:60` in both places |
| 2 | `group_members` primary key `(group_id, user_id)`, both cascade; index on `user_id` from 000021, "105 ms" | Data | TRUE | lines 64 to 68; `000021` line 36 and its comment | none |
| 3 | `tickets.assignee_group_id` is `ON DELETE SET NULL` | Data | TRUE | line 120; `pg_constraint` | none |
| 4 | Name trimmed; blank is 400 `bad_request`; new group has no members or scopes | Rule 1 | TRUE | `group.Service.Create` and `Update`; `respond.go` maps `group.ErrValidation` to 400 `bad_request` | none |
| 5 | Duplicate name is 409 `group_name_taken`, from `groups_name_key` | Rule 2 | TRUE | `isGroupNameTaken`; `respond.go` | none |
| 6 | Add member is `ON CONFLICT DO NOTHING` | Rule 3 | TRUE | `groups.sql` line 17 | none |
| 7 | The membership write checks group and user by id only | Rule 4 | TRUE | `handleAddGroupMember` tests only `user_id != Nil`; the store maps the two foreign keys | none |
| 8 | Missing group 404; unknown user 400 `invalid_reference` | Rule 5 | TRUE | `Store.AddMember`; test run passes | none |
| 9 | Removing a non-member is 404 | Rule 6 | TRUE | `Store.RemoveMember`, `n == 0` | none |
| 10 | Staff scope: every group and every covered pair, one statement; a group with no scope still counts | Rule 7 | TRUE | `StaffScopeForUser` (LEFT JOIN); test run passes | none |
| 11 | The scope is loaded only when the caller is staff and enforcement is on | Rule 8, first sentence | TRUE | `Server.finish` returns before `loadScope` for a non-staff kind; `loadScope` returns empty when not enforced | none |
| 12 | "Administrators, requesters and every request under enforcement-off read no group rows." | Rule 8, second sentence | **WRONG** | True of the viewer build only. `ticketstore` list parameters: `mineGroups := f.Queue == QueueMine \|\| f.Queue == QueueMyGroups`, then `s.q.ListGroupsForUser(ctx, f.ActorID)` when `mineGroups \|\| scoped`. An administrator's default `GET /api/v1/tickets` (scope `mine`) reads `group_members`. The cited test (`TestResolveQueue_GroupNotMemberRefused`) does not pin the sentence either | see Required fixes 1 |
| 13 | Off when no row; a non-boolean reads as on | Rule 9 | TRUE | `Snapshot.TicketScopeEnforced` (`raw == nil` is off) and `scopeEnforcedFrom` (unmarshal failure or JSON `null` is on); test run passes | none |
| 14 | A failed read of the setting or of the groups answers 500 and the handler does not run | Rule 10 | TRUE | `Snapshot` returns the error; `finish` wraps it; `middleware.BuildViewer` writes 500 `internal_error` and returns | none |
| 15 | Enforcement off: every staff member sees every ticket | Rule 11 | TRUE | `CanView`: `if !v.Scope.Enforced { return true }` | none |
| 16 | Enforcement on: reporter, assignee, assignee group in my groups, or category or category-and-type covered; items never count | Rule 12 | TRUE | `CanView` and `covers`; tests pass | none |
| 17 | Unassigned ticket in a covered category is visible | Rule 13 | TRUE | the scope arm does not read the assignee | none |
| 18 | A staff member in no group sees only reports and assignments | Rule 14, Edge case 1 | TRUE | empty `GroupIDs` and `Scopes` | none |
| 19 | Administrator sees all; requester sees own; unknown role is a requester | Rule 15 | TRUE, incomplete | `KindOfRole`. Also: a session that still owes MFA or a password change is a requester whatever its role | see gap 4 |
| 20 | Out-of-reach ticket is 404 with the same body as a missing one | Rule 16 | TRUE | `requireTicketAccess` calls `ticketNotFound` with the canonical identifier, the same error the store gives | none |
| 21 | The list and search run the same rule in SQL | Rule 16, Rule 21 | TRUE | `ListTicketsFiltered` visibility block: reporter, assignee, `assignee_group_id = ANY(scope_group_ids)`, `category_id = ANY(scope_category_ids)`, and the pair test over two arrays joined by ordinality. The same block is repeated in `reply_hits`. Test run passes | see gap 1 |
| 22 | A named group the staff member is not in is 403 `forbidden`, any queue, any term; administrators never | Rule 17 | TRUE | `ResolveQueue`, after `queueFor`; tests pass | none |
| 23 | Six scope values | Rule 18 | TRUE | `scopeRules`; `ParseScope` refuses an unknown value with 400 | none |
| 24 | "`all` is for administrators only. `unassigned` needs the Available queue to be open to the caller." | Rule 18 | **IMPRECISE** (material) | `queueFor` tests `yieldsToNamedSet && namesWho` first and returns `QueueAny` before the admin and Available checks. So `scope=all` or `scope=unassigned` with `reporter_id`, `requester` or `assignee_group_id` is not refused for staff: the scope is simply not applied. The MCP tool text says the same | see Required fixes 2 |
| 25 | "Each names a queue predicate." | Rule 18 | **IMPRECISE** | `mine` under scoped visibility is `QueueAny` (`anyWhenScoped`): everything the scope admits. For a requester every scope is `QueueAny`. The note never states the `mine` and `assigned_to_me` predicates | see Required fixes 2 and gap 2 |
| 26 | Available queue: administrator always; staff only when the setting lists `staff`; missing row lists none | Rule 19 | TRUE | `AvailableQueueAllowed`, `AvailableQueueRoles`; tests pass | none |
| 27 | `unassigned`: no assignee user and no group. `my_groups`: assignee group in the caller's groups | Rule 20 | TRUE | the queue block of `ListTicketsFiltered` | none |
| 28 | A `visible` search returns what scope admits; the term never widens it | Rule 21 | TRUE | every criterion after the visibility block is a further AND | none |
| 29 | Group delete: one transaction; row locked first; every ticket unassigned, open or closed; one `unassigned` audit entry each naming the actor; row deleted; cascade; all or nothing | Rule 22 | TRUE | `Service.DeleteGroup` inside `atomic.InTx`; `Store.UnassignForGroup` runs `LockGroup` (`FOR UPDATE`) then `UnassignTicketsForGroup` (no status test; comment "resolved and closed too"); three tests run and pass | none |
| 30 | Unknown group is 404 | Rule 23 | TRUE | `LockGroup` with no row is `group.ErrNotFound` | none |
| 31 | A follower target must be able to see the ticket | Rule 24 | TRUE | `handleAddFollower` builds `viewerForUser` and asks `CanView` | none |
| 32 | `GET /api/v1/groups` is open to staff and administrators; id, name, description only | Rule 25 | TRUE | `groupsRouter`; `handleListGroups` returns `group.Group` | none |
| 33 | Turning enforcement on warns about clients whose service user is in no group | Rule 26 | TRUE | `scopeEnforcementWarning`; only on an off-to-on change; the save answers 200 with `warning` | none |
| 34 | Covered through a category row although assigned to another group | Edge case 2 | TRUE | `CanView` scope arm | none |
| 35 | Another group, uncovered category: not visible | Edge case 3 | TRUE | falls through to `false` | none |
| 36 | A member may name their own group | Edge case 4 | TRUE | `ResolveQueue` | none |
| 37 | A requester who names `assignee_group_id` is refused | Edge case 5 | TRUE | `AllowedForViewer`: a non-staff viewer is refused any parameter not marked `requesterOK` (403 `forbidden`); capability row `ListGroupNotMember` says the same. No test, as the callout says | none |
| 38 | A requester's own ticket is visible whatever the scope | Edge case 6 | TRUE | `CanView` requester arm | none |
| 39 | Names differing in case are different groups | Edge case 7 | TRUE | plain `UNIQUE (name)`; probe: `ops` and `Ops` both insert | fix the citation (claim 1) |
| 40 | A soft-deleted user keeps memberships; the member list skips a user it cannot read | Edge case 8 | TRUE | `SoftDeleteUser` only sets `deleted_at`; `handleListGroupMembers` continues on a `GetByID` error, and `GetUserByID` filters deleted rows | none |
| 41 | The security-warnings page reads a failed read as off | Edge case 9 | TRUE | `handleGetSecurityWarnings` calls `adminSvc.TicketScopeEnforced`, which returns false on any error. The route is under `RequireResource(ResourceSettings)` with no `BuildViewer` | none |
| 42 | Flow chart | Flows | TRUE | see Diagram check | none |
| 43 | "The viewer is built once per request, and the same rule answers the single ticket, the list and the search." | Flows | **IMPRECISE** | The rule is the same. The data is not read once: the list reads the caller's groups (`ListGroupsForUser`) and scope rows (`ListStaffScopeRows`) again in the store, in two more statements, and does not use the viewer's loaded scope | say so; see gap 1 |
| 44 | REST table: 14 rows, operationIds, cells | Interfaces | TRUE | all operationIds present in `docs/api/openapi.yaml`; `route_policy_test.go` rows: members and scopes writes `classSession`, the rest `classMachine` with `groups:read` or `groups:write` | none |
| 45 | Every admin route is under `adminRouter`: administrator role and MFA | Interfaces | TRUE | `RequireRole(RoleAdmin)`, `RequireMFA` | none |
| 46 | `list_tickets` takes `scope` and `assignee_group_id`; no MCP tool reads or changes a group | MCP tools | TRUE | `mcp/server.go` tool definition; capability table | none |
| 47 | UI paths and the label "Limit staff to their group scope" | UI | TRUE (label and routes), rest UNVERIFIABLE | `router.tsx` has `/admin/settings/privacy`, `adminGroupsRoute`, `ticketsRoute`; the label text is in `AvailableQueueSection.tsx`. The settings and ticket list pages were not read | none |
| 47a | "`/admin/groups`: ... Create, rename, delete, members, and the scope list." | UI | **WRONG** | `GroupsPage.tsx` imports the group and member calls only. It has a `MembersPanel` and no scope section. `listGroupScopes` (`frontend/src/api/admin.ts`) is called by no page; scope rows are shown and changed only in `CategoriesPage.tsx` | see Required fixes 6 |
| 48 | Both settings are session-only | Configuration | TRUE | `settingPolicy` | none |
| 49 | Group delete raises `ticket.assigned` for each ticket | Events | TRUE, incomplete | `raiseUnassigned`: also `SuppressStaffMail = true` (webhooks only) | see gap 5 |
| 50 | One `unassigned` audit entry per ticket, naming the administrator | Events | TRUE | `auditEntry(actorID, "ticket", id, "unassigned", ...)`; `actorID` is the caller, which can be a key's owner | none |
| 51 | Group and membership writes write no audit entry | Events | TRUE | the handlers call the service and return | none |
| 52 | Turning the setting on or off writes no audit entry, cited to `handleGetSecurityWarnings` | Events | **IMPRECISE** (fact true, citation wrong) | The save is `handleUpdateSettings`, which calls `SetRaw` for every key but `audit_mask_requester_names`. The cited handler is the warnings read and says nothing about the save | cite `handler_admin_settings.go#Server.handleUpdateSettings` |
| 53 | Scope is an authorisation decision; both writes are session-only | Security note 1 | TRUE | as claim 44 | none |
| 54 | "The one exception is the security-warnings page" | Security note 2 | TRUE in effect | `scopeEnforcementWarning` uses the same fail-open read, but a false "off" there only adds a warning. No other caller of `Service.TicketScopeEnforced` exists | optional: mention it |
| 55 | A key with `groups:write` can delete a group | Security note 3 | TRUE | `DELETE /api/v1/admin/groups/{id}` has no `DenyMachineCredentials`; policy row `groups:write` | none |
| 56 | The membership list is not in the staff list | Security note 4 | TRUE | as claim 32 | none |
| 57 | Open questions 1 to 4 | Open questions | TRUE | each restates a verified rule or edge case | none |
| 58 | `TestTicketScope_*` server tests pin the HTTP side | Tests | UNVERIFIABLE (not run) | read by name only; the rules forbid the whole server package and the behaviour was traced in code | none |

## Gaps (what a rebuilder would have to guess)

1. **How the list is given the scope.** The note says only that the list "runs the same rule in
   SQL". A rebuilder needs: the store reads the caller's groups and scope rows just before the
   query; it passes five arrays (`mine_group_ids`, `scope_group_ids`, `scope_category_ids`,
   `scope_type_category_ids`, `scope_type_ids`); whole-category rows go in `scope_category_ids`;
   a type row puts its category and its type at the **same position** of the last two arrays, and
   the query pairs them by ordinality. The visibility block appears twice in the query (main and
   `reply_hits`) and must stay in step. If this lives in [[ticket-list-views-and-filters]], link
   the exact heading.
2. **The `mine` and `assigned_to_me` predicates.** Not stated. `mine` is "assigned to me or to one
   of my groups"; `assigned_to_me` is "assignee user is me"; under scoped visibility `mine`
   becomes everything the scope admits.
3. **Refusal codes of the queue rules.** An unknown `scope` is 400 "unknown scope". `all` for a
   non-administrator is 403 `forbidden` "only admins can use this scope"; the same words answer a
   closed Available queue.
4. **Half-signed-in sessions.** `KindOfRole(role, fullySignedIn)`: a session that owes MFA or a
   password change is a requester. This decides visibility and belongs in Rule 15, or a link to
   where [[viewer-layer]] states it.
5. **The delete's event.** Webhooks only, staff mail suppressed. The response is 204. The count of
   moved tickets is logged, not returned.
6. **`group_members` response shape.** `GET .../members` returns full user objects, and skips
   deleted users. A rebuilder is not told the shape.
7. **Machine callers and scope.** Rule 26 implies it, but no rule states that an OAuth client is
   scoped through its service user's memberships.

## Diagram check

The flow chart matches `KindOfRole`, `Server.finish` and `CanView`: role, then the switch, then
reporter, assignee, assignee group, then the scope rows. Two notes. The "requester: reported
tickets only" box also holds a half-signed-in session (gap 4). The 404 box is right for the single
ticket; in a list the ticket is simply absent.

## Required fixes

1. Rule 8, second sentence. Old: "Administrators, requesters and every request under
   enforcement-off read no group rows." New: "For administrators, requesters and every request
   under enforcement-off, the viewer build reads no group rows. The ticket list is separate: for
   the queues `mine` and `my_groups` the store reads the caller's groups for every caller." Cite
   `backend/internal/server/viewer.go#Server.loadScope`, and drop the `TestResolveQueue_...`
   citation from this rule or say that no test pins it.
2. Rule 18. Add: "A request that names `reporter_id`, `requester` or `assignee_group_id` is not on
   a queue: for `mine`, `unassigned`, `all` and `visible` the scope is then not applied and not
   refused, and only `assigned_to_me` and `my_groups` still apply. Without such a filter, `all` is
   refused to everyone but an administrator, and `unassigned` to staff unless the Available queue
   is open. Under enforcement, `mine` lists everything the staff member's scope admits." Cite
   `backend/internal/domain/ticket/scope.go#queueFor`.
3. Data fact and Edge case 7: `000001_init.up.sql:89` to `000001_init.up.sql:60`.
4. Events, last item: cite `handleUpdateSettings`, not `handleGetSecurityWarnings`.
6. UI, first bullet. Old: "Create, rename, delete, members, and the scope list." New: "Create,
   rename, delete and members. The page does not show or change scope rows; those are managed in
   the classification editor ([[cti-linked-groups]])." Security note 1 says "attaching a group to a
   node" is a session-only write; that stays true, but say where it is done.
5. Flows, first sentence: add that the list re-reads the caller's groups and scope rows in the
   store (gap 1).

## What I could not check

- The contents of the settings and ticket list pages beyond their routes and one label.
- The server-package tests were not run (review rules). Every claim they pin was traced in code,
  and the domain and database tests that pin the same rules were run and pass.
