---
title: "Review: cti-linked-groups"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: cti-linked-groups

First accuracy review of [[cti-linked-groups]] at the pinned commit. Zero-tolerance area
(authorisation and scoping: routing decides who can see a ticket). Every numbered rule and edge
case was checked.

## Summary verdict

**FAIL**, on three WRONG claims (one of them stated twice). Each has a one-sentence fix.

1. Security note 3 says the save of the round-robin list refuses a disabled account. It does not:
   `validateAutoAssign` accepts a disabled account on purpose.
2. Edge case 7 says a follow-up of a ticket whose type was archived is routed on the category
   alone. That holds for a requester's and a guest's follow-up only. A staff or administrator
   follow-up (REST and MCP) is routed on the original's type, archived or not.
3. Rule 1 and the UI section say the Groups page manages the same scope rows. It does not.
   `GroupsPage.tsx` manages members only and calls no scope route. The classification editor is the
   only screen that adds or removes a scope row.

The writer's riskiest claims all hold: routing picks the first scope-matched group by name
(Rules 9 and 10), offers one candidate and does not fall through (Rule 11), and discards the errors
of the reads that build the candidate list (Rule 12). The session-only scope writes (Rule 3) hold.

Counts: 48 claims checked, 4 wrong (three findings; one is stated in two places), 4 imprecise, 1 unverifiable.

Method: read `Server.Routing`, `Server.roundRobin`, `Server.followUpKeep`, `Server.CreateTicket`,
`Server.CreateFollowUp`, `handleGuestCreateTicket`, `handleGuestFollowUp`, `guestPick`,
`ticket.Service.create`, `checkAssignable`, `validateAutoAssign`, `groupstore.Store`,
`handler_admin_groups.go`, `routes.go#adminRouter`, `backend/queries/groups.sql` and the routing
queries in `backend/queries/tickets.sql`. Built a scratch database from all up files, probed the
scope index and the routing query, and dropped it. Ran
`TestGroupStore_ForeignKeyViolations` (passes, six subtests).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | No primary key; unique index on `(group_id, category_id, COALESCE(type_id, nil UUID))` | Data | TRUE | `000001_init.up.sql` lines 73 and 79; `pg_indexes` shows `group_scopes_unique` | none |
| 2 | `type_id` cascades; composite key refuses a type of another category; skipped when NULL | Data | TRUE | `pg_constraint`: `group_scopes_type_id_fkey ... ON DELETE CASCADE`, `group_scopes_type_category_fk`; probe: insert with a foreign type fails on the composite key | none |
| 3 | The editor shows groups on a category row and a type row; items have none | Rule 1 | TRUE | `CategoriesPage.tsx`: `GroupsSubsection` is rendered at the category row and the type row only | none |
| 3a | "The editor calls the same group-scope routes as the Groups page." | Rule 1, last sentence | **WRONG** | `frontend/src/pages/admin/GroupsPage.tsx` imports `listGroups`, the group create, update and delete calls, and the three member calls. It imports no scope function and has no scope section. `addGroupScope` and `removeGroupScope` are used by `CategoriesPage.tsx` alone; `listGroupScopes` is used by no page. DESIGN.md ("equivalent to using the Groups page") describes a screen the code does not have | see Required fixes 6 |
| 4 | Exact-match lists for a category and for a type | Rule 2 | TRUE | `handleListGroupsForCategory` passes nil, `handleListGroupsForType` passes the type; `groups.sql` `ListGroupsForExactScope` | none |
| 5 | Only an administrator's session may add or remove a scope; a key with `groups:write` is refused | Rule 3 | TRUE | `routes.go#adminRouter`: both writes carry `DenyMachineCredentials`; `route_policy_test.go` rows `POST` and `DELETE /api/v1/admin/groups/{id}/scopes` are `classSession` | none |
| 6 | Reading scope rows: administrator, or a key with `groups:read` | Rule 4 | TRUE | `RequireResource(ResourceGroups)` on the group; policy row `classMachine, groups:read` | none |
| 7 | `ON CONFLICT DO NOTHING`; a repeat is a silent success | Rule 5, Edge case 3 | TRUE | `groups.sql` lines 47 to 49; probe: the repeat inserts 0 rows with no error, and the same insert without the clause fails on `group_scopes_unique` | none |
| 8 | Unknown category or foreign type is 400 `invalid_reference`; unknown group is 404 | Rule 6, Edge case 4 | TRUE | `Store.AddScope`; `respond.go` maps `group.ErrInvalidReference` to 400 `invalid_reference`; test run passes | none |
| 9 | Removing an absent scope is 404; type and category removals match only their own row | Rule 7 | TRUE | `RemoveGroupScope` SQL and `Store.RemoveScope` (`n == 0` is `ErrNotFound`) | none |
| 10 | A row with no type covers every type; a typed row covers that type; items never count | Rule 8 | TRUE | `ListGroupsInScope`: `gs.type_id IS NULL OR gs.type_id = $2` | none |
| 11 | Order: first group by name, catch-all, round robin, nobody | Rule 9 | TRUE | `Server.Routing`, in that order | none |
| 12 | The group that sorts first by name wins; specificity plays no part | Rule 10, Edge case 6 | TRUE | `ORDER BY g.name`, `matched[0]`. Probe: for a Laptop ticket the category group "A category group" is returned before the type group "B type group" | see gap 1 |
| 13 | One candidate from rule (1); no fall-through to the catch-all or round robin | Rule 11 | TRUE | `Routing` returns a one-element slice when any group matches; `create` leaves the ticket unassigned when every candidate is refused | none |
| 14 | The scope lookup's error is discarded; the two settings read as unset on a failed read | Rule 12 | TRUE | `matched, _ := s.groups.GetGroupsForTicket(...)`; `AutoAssignGroupID` and `AutoAssignUserIDs` return nil on any error | none |
| 15 | The create takes the first candidate `checkAssignable` accepts; a refusal is skipped | Rule 13 | TRUE | `create`: `errors.Is(err, ErrValidation)` continues; any other error aborts | none |
| 16 | A user candidate must be active staff or administrator and not a service account; a group must exist | Rule 13 | TRUE | `IsAssignableUser` (`deleted_at IS NULL`, `disabled = FALSE`, role, `NOT service_account`, `FOR SHARE`); `IsAssignableGroup` is an existence test | none |
| 17 | Routed assignment: `assigned` audit entry, no actor, same transaction | Rule 14 | TRUE | `auditEntry(nil, "ticket", t.ID, "assigned", unrouted, routedTo)` inside `InTx` | none |
| 18 | Round robin: one in-memory turn per create, list rotated, restart begins again | Rule 15 | TRUE | `s.rrIdx.Add(1)`; rotation by `(start+i) % len` | none |
| 19 | Every door calls the same routing rule | Rule 16, first sentence | TRUE | `Routing` is called at `doors.go` (create, both follow-up branches) and `handler_guest.go` (create, follow-up); MCP goes through the two doors | none |
| 20 | "A follow-up is routed ... on the original's type only when the follow-up keeps the type." | Rule 16, second sentence | **IMPRECISE** | True for a requester (`CreateFollowUp`, `keep.Types`) and a guest (`handleGuestFollowUp`). A staff or administrator follow-up always passes `orig.TypeID`: `s.Routing(ctx, orig.CategoryID, orig.TypeID)` | see Required fixes 2 |
| 21 | A guest's ticket is routed on the type only while the type level is shown | Rule 17 | TRUE | `guestPick` returns nil for a hidden level; that value is what `Routing` gets | none |
| 22 | `auto_assign_group_id`: existing group, empty or null clears, else 400 `invalid_auto_assign`, lookup fault 500 | Rule 18 | TRUE | `validateAutoAssign`; the handler writes `invalid_auto_assign` for an `autoAssignRefusal` and calls `handleError` otherwise; validation runs before any `SetRaw` | none |
| 23 | `auto_assign_user_ids`: every id an existing staff or administrator, not a service account | Rule 19 | TRUE, incomplete | `validateAutoAssign`. A soft-deleted account is "no user" (`GetUserByID` filters `deleted_at IS NULL`). A **disabled** account is accepted, on purpose (the function's comment) | state it; see claim 31 |
| 24 | Deleting a group removes its scope rows | Rule 20 | TRUE | `group_scopes_group_id_fkey ... ON DELETE CASCADE` | none |
| 25 | No scope match and a catch-all set: the catch-all group | Edge case 1 | TRUE | `Routing` second branch | none |
| 26 | Round robin skips a departed user | Edge case 2 | TRUE | `roundRobin` offers the whole list; `create` skips a refused candidate. The callout (no test) is right | none |
| 27 | A group with no members is still routed tickets | Edge case 5 | TRUE | `IsAssignableGroup` reads `groups` only | none |
| 28 | "A follow-up of a ticket whose type has been archived since is routed on the category alone." | Edge case 7 | **WRONG** | True only for a requester's or a guest's follow-up (`followUpKeep` returns no levels for an archived type). For staff and administrators `CreateFollowUp` calls `s.Routing(ctx, orig.CategoryID, orig.TypeID)` with no archive test, so a group attached to the archived type still takes the ticket. The cited test is the guest one | see Required fixes 1 |
| 29 | Scope rows decide visibility; attaching is a permission change | Security note 1 | TRUE | `CanView` scope arm; session-only writes | none |
| 30 | Routing grants visibility to the group's members under enforcement | Security note 2 | TRUE | `CanView`: `slices.Contains(v.Scope.GroupIDs, *t.AssigneeGroupID)` | none |
| 31 | "The save of the round-robin list and the create both refuse a deleted, disabled, non-staff or service account." | Security note 3 | **WRONG** | The create does (`IsAssignableUser`). The save does not refuse a disabled account: `validateAutoAssign` has no `Disabled` test, and its comment says "A disabled account is accepted: it is skipped while disabled and takes its turn again when re-enabled". `TestAutoAssignUsers_SaveIsChecked` has no disabled case | see Required fixes 3 |
| 32 | REST table: six rows, operationIds, capability cells | Interfaces | TRUE | all six operationIds are in `docs/api/openapi.yaml`; the two category-side lists sit under `RequireResource(ResourceCategories)`; `DenyMachineCredentials` answers 403 `session_required` | none |
| 33 | Body is `{ category_id, type_id }`, `type_id` optional | Interfaces | TRUE | both handlers' body structs | see gap 4 |
| 34 | No MCP tool reads or changes a group | MCP tools | TRUE | `capability/table.go`: `GroupsList` and `AdminOtherSession` rows say "no MCP tool" | none |
| 35 | "The dropdown lists active groups not yet attached to that node." | UI | **IMPRECISE** | A group has no `active` flag (`groups` is id, name, description). The dropdown lists every group not yet attached: `allGroups.filter((g) => !assignedIds.has(g.id))` | drop "active" |
| 36 | Both routing settings are session-only | Configuration | TRUE | `settingPolicy`: `KeyAutoAssignGroupID: session, KeyAutoAssignUserIDs: session` | none |
| 37 | `AutoAssignGroupID` answers nil for an unset, empty or unparseable value | Configuration | TRUE | the function | none |
| 38 | A routed create is announced once, as created and assigned | Events | TRUE | two `ch.Raise` calls for one ticket merge into one event with kinds `ticket.created` and `ticket.assigned` (`notification.Changes.Raise`) | see gap 3 |
| 39 | Scope writes and the two routing settings write no audit entry | Events | TRUE | the handlers call the service and return; the settings save calls `SetRaw` | none |
| 40 | Sequence diagram | Flows | TRUE | see Diagram check | none |
| 41 | Open question 4: an empty group's tickets are "visible only to administrators and the reporter" | Open questions | **IMPRECISE** | Contradicts the note's own Edge case 5, which is right: staff whose own scope rows cover the category, and a direct assignee, also see them | reword to match Edge case 5 |
| 42 | Rule 10 callout: the guest test passes because "A Hardware Laptop" sorts before "B Hardware" | Rule 10 | TRUE | the test asserts the type's group for a typed ticket and the category's group otherwise; nothing in the code prefers the type | none |
| 43 | Rule 12 callout: `checkAssignable` returns its error, the list reads discard theirs | Rule 12 | TRUE | as claims 14 and 15 | none |
| 44 | Rule 11 callout: a scope row cannot name a missing group | Rule 11 | TRUE | the cascade in claim 24 | none |
| 45 | "`/admin/groups`: the Groups page, which does the same attachment from the group's side" | UI | **WRONG** | as claim 3a: the page has a members panel and nothing for scope | see Required fixes 6 |
| 46 | `TestAutoAssign_ALookupFaultIsA500NotA400` and the other routing-save tests exist with the stated meaning | Tests | TRUE | names present in `handler_admin_routing_test.go`; the deleted-account case is at line 101 | none |
| 47 | `/admin/routing` shows "the rules listed in order" | UI | UNVERIFIABLE | `RoutingPage.tsx` was not opened in this review | none |

## Gaps (what a rebuilder would have to guess)

1. **What "by name" means.** The order is `ORDER BY g.name` under the database's collation
   (`en_US.UTF-8` in the scratch database), not a byte or case-folded order. Two instances with
   different collations can route the same ticket to different groups. State it.
2. **A disabled round-robin user.** The save accepts one and the create skips it until the account
   is enabled again. Rule 19 does not say so.
3. **The event kinds.** The note says the create is "announced once, as created and assigned" but
   does not name the kinds `ticket.created` and `ticket.assigned`, nor that the event is flagged as
   a routed assignment so staff mail does not treat it as the creator's act
   (`assigned.RoutedAssignment = true`).
4. **Request details of the scope routes.** A missing `category_id` on the add is 400
   `bad_request` "category_id is required". Both writes answer 204 with no body. The two
   category-side lists do not check that the category or the type exists: an unknown id answers
   `200 []`, and the type list does not check that the type belongs to the category.
5. **Follow-ups by role.** The note does not separate the staff follow-up (copies the whole
   classification, routed on the original's type) from the requester's and the guest's (routed on
   what is kept). See Required fixes 1 and 2.
6. **A stale comment in code.** `CreateInput.AutoAssign` says "Guest and MCP creates pass none".
   Both now pass the routing candidates. The note is right; a reader of the code may be misled.

## Diagram check

The sequence diagram matches `Server.Routing` and `ticket.Service.create`: scope lookup, then the
catch-all, then the round-robin list; the door passes the candidates and the transaction takes the
first one accepted. One detail: the "not set" branch can also return no candidates (an empty
list), which the last line ("unassigned when none is accepted") covers.

## Required fixes

1. Edge case 7. Old: "A follow-up of a ticket whose type has been archived since is routed on the
   category alone." New: "A requester's or a guest's follow-up of a ticket whose type has been
   archived since is routed on the category alone. A staff or administrator follow-up copies the
   archived type and is routed on it." Cite `backend/internal/server/doors.go#Server.CreateFollowUp`
   and add a no-test callout for the staff half.
2. Rule 16, second sentence. New: "A requester's or a guest's follow-up is routed on its original's
   category, and on the original's type only when the follow-up keeps the type. A staff or
   administrator follow-up is always routed on the original's category and type."
3. Security note 3. New: "The create refuses a deleted, disabled, non-staff or service account. The
   save of the round-robin list refuses a deleted, non-staff or service account; it accepts a
   disabled account, which is skipped at routing time until it is enabled again." Add the same
   sentence about disabled accounts to Rule 19.
4. UI: drop "active" from "lists active groups".
6. Rule 1, last sentence. Old: "The editor calls the same group-scope routes as the Groups page."
   New: "The editor calls the group-scope routes `POST` and `DELETE /api/v1/admin/groups/{id}/scopes`.
   It is the only screen that does: the Groups page manages members and has no scope section." Add
   a question callout: "DESIGN.md says adding a group here 'is equivalent to using the Groups page'.
   The Groups page has no scope control. Which is meant?" UI section, second bullet. New:
   "`/admin/groups`: the Groups page. It manages a group's name and members. It does not show or
   change scope rows (see [[groups-and-scope]])." Add the same point to Open questions.
5. Open question 4: replace "visible only to administrators and the reporter" with the wording of
   Edge case 5.

## What I could not check

- The text of `frontend/src/pages/admin/RoutingPage.tsx`.
- The server-package tests cited (routing doors, guest routing) were read, not run: the review
  rules forbid running the whole server package, and the claims they pin were traced in code.
