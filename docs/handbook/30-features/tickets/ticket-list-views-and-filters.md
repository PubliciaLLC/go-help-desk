---
title: Ticket list views and filters
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/filter.go
  - backend/internal/domain/ticket/scope.go
  - backend/internal/domain/ticket/list_result.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/doors.go
  - backend/internal/server/ticket_view.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/queries/tickets.sql
  - backend/internal/mcp/server.go
  - frontend/src/lib/ticketSearch.ts
  - frontend/src/pages/TicketListPage.tsx
  - frontend/src/components/ticket/RelationPicker.tsx
  - frontend/src/lib/copyPosition.ts
  - backend/queries/ticket_ccs.sql
design_sections:
  - "Ticket Search"
  - "Ticket list views"
  - "Dashboard"
migrations: ["000060", "000061", "000068"]
openapi_tags: [Tickets]
aliases: [ticket list, queues, views, filters, scope, held_by]
---
# Ticket list views and filters

The ticket list is one query. `GET /api/v1/tickets` and the MCP tool `list_tickets` both call one function, the list door, which parses the filters, checks them against the caller, works out the queue, and asks the store for one page. This chapter covers the parameters, who may use each one, the queues (the `scope` values and the sidebar views), the sort, the paging, and the requester's list. Search over the ticket text is in [[ticket-search]].

**Spec:** `DESIGN.md`, sections "Ticket Search" (its "List filters" part), "Ticket list views" and "Dashboard" (for the Awaiting reply filter). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the parameters of `GET /api/v1/tickets` and MCP `list_tickets`; the role rules for each; the queue and scope rules; the held-by filter; the sort; the paging; the requester's allowed list; the web list page and its address state.
Out: the text search (`q`, `search_replies`) and its indexes, which are in [[ticket-search]] and [[search-and-indexes]]. The dashboard's own counts, which are in [[dashboard]]. Ticket visibility per role, which is in [[requester-view-and-visibility]] and [[viewer-layer]]. Group scope, which is in [[groups-and-scope]].

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Visibility**: what the caller may see at all. Three values: all (admin, or staff with scope enforcement off), scoped (staff with `ticket_scope_enforced` on), and reporter (anyone else, who sees the tickets they reported). Visibility comes from the viewer, never from a parameter. (src: backend/internal/domain/ticket/visibility.go#TicketVisibility)
- **Queue**: the set of tickets a `scope` names: any, mine, assigned to me, my groups' tickets, or unassigned. (src: backend/internal/domain/ticket/filter.go#Queue) See [[glossary#Queue]].
- **Scope (the parameter)**: one of six values that picks a queue. The name is the API word; it is not the group scope of [[groups-and-scope]]. See [[glossary#Scope]].
- **View**: a page address for one queue in the sidebar (Assigned to Me, My Group's Tickets, Available, Search). A view is a web-page concept; the API sees only the `scope` and `held_by` it sends.
- **Named set**: a request that names which tickets it wants with `reporter_id`, `requester` or `assignee_group_id`. The older scopes give way to a named set. The newer two do not.
- **Held by**: who personally holds a ticket, relative to the caller: nobody, me, or someone else.

## Data

| Table | Role here | Data note |
|---|---|---|
| `tickets` | most filters read a column of this table, and the sort reads its sort column | [[data-tickets#tickets]] |
| `statuses` | `include_closed=false` compares `status_id` with the system Closed status | [[data-tickets#statuses]] |
| `users` | the `requester` filter matches the display name and email of the reporting account | [[data-identity-and-sessions#users]] |
| `group_members`, `group_scopes` | the caller's groups, and what they cover, read as arrays before the query | [[data-catalogue-and-groups]] |
| `sla_records`, `sla_policies` | the `sla` filter and the `sort=sla` order | [[data-sla]] |

## Rules

1. `GET /api/v1/tickets` is open to the roles admin, staff and requester, in a session with the second factor, and to a machine credential with the `tickets` resource. Guests and anonymous callers do not reach it. (src: backend/internal/server/routes.go#Server.ticketRouter)
2. `GET /tickets` runs one door for REST and MCP. The door runs in this order: parse the filter, check it against the viewer, read the SLA setting only when the request uses SLA, work out visibility, parse the scope, resolve the queue, read the page, and ask the store for the page. When the reply search ran and the page is not empty, the door asks the store a second time, for the excerpt of the reply each ticket on the page matched through ([[ticket-search]]). (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/server/handler_tickets.go#Server.handleListTickets) (src: backend/internal/mcp/server.go#Server.handleListTickets)
3. An empty value is the same as an absent one. A key that is sent twice where one value is expected uses its first value. Unknown parameters are ignored, `include_internal` included. `include_closed`, `search_replies` and `awaiting_reply` take exactly `true` or `false`; any other non-empty value, `True` and `1` included, is `400 invalid <param>`. (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (src: backend/internal/domain/ticket/filter.go#parseBool) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Valid) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_NeverSetsWhatTheServerDecides) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid)
4. The values of one repeatable filter (`status_id`, `priority`, `source_channel`) are ORed, at most 20 of them. Empty values are skipped and do not count. A twenty-first value is `400` "too many <param> values (max 20)". A value that does not parse is `400 invalid <param>`. Different filters are ANDed. (src: backend/internal/domain/ticket/filter.go#parseRepeated) (src: backend/internal/domain/ticket/filter.go#MaxRepeated) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_RepeatedKeyLimit) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_EmptyValuesDoNotCountTowardTheLimit)
5. Every filter is ANDed with visibility and with the queue, so a filter can only narrow what the caller can already see. `category_id` is an exact match on the ticket's own category (src: backend/queries/tickets.sql:501). Because every ticket carries its category, that also covers every type and item under it. (src: backend/queries/tickets.sql:288) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility)
6. `priority` takes `critical`, `high`, `medium` or `low`. `source_channel` takes `web`, `api`, `mcp`, `guest` or `phone`. Any other value is `400 invalid priority` or `400 invalid source_channel` on REST (MCP words a bad priority differently: see MCP tools). (src: backend/internal/domain/ticket/ticket.go#Priority.Valid) (src: backend/internal/domain/ticket/ticket.go#SourceChannel.Valid) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid)
7. A date filter is an RFC 3339 instant. `created_after` and `updated_after` are inclusive, and `created_before` and `updated_before` are exclusive. A date that does not parse is `400 invalid <param>`, for example `invalid created_after`. A range whose start is not before its end is `400 created_after must be before created_before` (or `updated_after must be before updated_before`). Equal ends are refused. (src: backend/internal/domain/ticket/filter.go#rangeOK) (src: backend/internal/domain/ticket/filter.go#parseInstant) (src: backend/queries/tickets.sql:288) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid)
8. `include_closed` defaults to `true` on the API. `include_closed=false` leaves out the system Closed status, and an explicit `status_id` wins over it. The value is still checked when a `status_id` wins: `include_closed=x&status_id=<id>` is `400 invalid include_closed`. (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (src: backend/queries/tickets.sql:498) (spec: DESIGN.md, section "Ticket list views") (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_IncludeClosed)
9. `sla=breached` and `sla=at_risk` are the buckets the list indicator shows, read from the ticket's current SLA record and not from the breach stamps. A ticket is `breached` when one of its targets is at or past 100%. It is `at_risk` when one target is at or past 80% and none is breached. The 80% line is exactly the target in minutes times 48 seconds. A met target keeps its frozen reading. The parameter is `400 invalid sla` for any other value, and `400 SLA tracking is off` while SLA tracking is off. (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/domain/ticket/filter.go#SLAState.valid) (src: backend/queries/tickets.sql:386) (see [[sla-tracking]]) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_SLAAgreesWithStatusFor) (test: backend/internal/server/handler_patch_list_doors_test.go#TestListDoor_SLAOffOnce) (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation)
10. `held_by` is `nobody` (no assignee user), `me` (the caller is the assignee user) or `others` (an assignee user who is not the caller). Any other value, `Me` included, is `400 invalid held_by`. (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_HeldBy) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid)
11. `scope` takes `mine`, `assigned_to_me`, `my_groups`, `unassigned`, `all` or `visible`. The value is case-sensitive, and a value that is none of the six is refused with `400 unknown scope` on REST (and with the tool error "unknown scope" on MCP). On REST an absent or empty scope, after trimming, is `mine`. On MCP an absent or null scope is `visible`. An empty string, a blank string or a value that is not a string is refused with "invalid scope", and an empty scope is not read as the default there. (src: backend/internal/domain/ticket/scope.go#ParseScope) (src: backend/internal/mcp/server.go#listQuery) (test: backend/internal/domain/ticket/scope_test.go#TestParseScope) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_EmptyScopeIsMine) (test: backend/internal/server/handler_patch_list_doors_test.go#TestListTickets_UnknownScopeIs400) (test: backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_QueuesAreWhatTheDesignSays) (test: backend/internal/mcp/list_filters_test.go#TestListQuery_ScopeTypeChecksAreThisToolsAndTheRestIsTheDoors) (spec: DESIGN.md, section "Ticket Search")
12. `assigned_to_me` is the tickets whose assignee user is the caller. `my_groups` is the tickets whose assignee group is one of the caller's groups. Their union is `mine`. (src: backend/internal/domain/ticket/scope.go#scopeRules) (src: backend/queries/tickets.sql:288) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_NewQueues)
13. `unassigned` is the Available queue: tickets with no assignee user and no assignee group. Administrators may use it. Staff may use it while `available_queue_roles` lists `staff`. Anyone else, a requester included whatever the setting lists, gets `403 forbidden` "only admins can use this scope", unless the request names a set (rule 16). (src: backend/internal/domain/ticket/scope.go#queueFor) (src: backend/internal/server/doors.go#Server.availableQueueOpen) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_Available_FollowsTheSetting) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_Available_DefaultIsAdminsOnly) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_Available_UnderScopeEnforcement)
14. `all` is open to administrators only. Anyone else gets `403 forbidden` "only admins can use this scope", unless the request names a set (rule 16). (src: backend/internal/domain/ticket/scope.go#scopeRules) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_Available_TickedStaffStillRefusedScopeAll)
15. `visible` is every ticket the caller may see. It is what the Search view sends. (src: backend/internal/domain/ticket/scope.go#scopeRules) (spec: DESIGN.md, section "Ticket list views")
16. A named set makes `mine`, `unassigned`, `all` and `visible` yield: the queue becomes "any" and the scope is not refused. `assigned_to_me` and `my_groups` are always applied, narrowed by the named set. (src: backend/internal/domain/ticket/scope.go#queueFor) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_NamedSetStillYieldsForOlderScopes)
17. For a staff member with scope enforcement on, `visible` is everything their scope admits. `mine` is widened the same way, and `assigned_to_me`, `my_groups` and `unassigned` are applied as named. (src: backend/internal/domain/ticket/scope.go#scopeRules) (src: backend/internal/domain/ticket/scope.go#queueFor) (test: backend/internal/server/handler_tickets_search_visible_test.go#TestVisibleNoQuery_ScopedStaffGetOnlyTheirGroups) (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue_Pinned)
18. A staff member held to their groups may not name a group they are not in. The answer is `403 forbidden` "you are not a member of that group". Naming a group is a filter, so an unscoped staff member may name any group. (src: backend/internal/domain/ticket/scope.go#ResolveQueue) (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue_GroupNotMemberRefused)
19. A requester has no queues. Every scope except `unassigned` and `all` gives them their own tickets; those two are refused as in rule 13 and rule 14. (src: backend/internal/domain/ticket/scope.go#queueFor) (src: backend/internal/domain/ticket/visibility.go#TicketVisibility) (test: backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_RequesterHasNoQueues)
20. A requester may filter only on the fields they are sent. The allowed filters are `created_after`, `created_before`, `priority`, `category_id`, `type_id`, `item_id`, `status_id` and `include_closed`. Ten staff-only filters are refused to a requester with `403 forbidden` "<param> is not available to requesters": `reporter_id`, `requester`, `updated_after`, `updated_before`, `assignee_user_id`, `assignee_group_id`, `source_channel`, `sla`, `held_by` and `awaiting_reply`. `q` and `search_replies` are not in that table, so a requester may send them. (src: backend/internal/domain/ticket/filter.go#requesterRules) (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole) (test: backend/internal/domain/ticket/filter_test.go#TestRequesterRules_OnlyAllowedListKeys)
    `item_id` and `type_id` are also checked against what the viewer is shown, after the list above. A viewer who is not shown Types, or is not shown Items, gets `403 forbidden` "item_id is not available to this account" for `item_id`, because an item hangs under a type. A viewer who is not shown Types gets "type_id is not available to this account" for `type_id`. The viewer the server builds for a requester always shows Types, so `type_id` is not refused to one. A requester is shown Items only while `users_show_items` is on, which is off by default. So on a default install a requester who sends `item_id` is refused. While Items is not shown, the `item_id` key is also left out of the requester's ticket JSON. Staff and administrators are never refused on levels. (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/domain/ticket/requester_view.go#FilterForViewer) (see [[settings-keys#users_show_items]]) (test: backend/internal/domain/ticket/filter_levels_test.go#TestAllowedForViewer_Levels) (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_AbsentMeansOff)
21. A requester may sort only on `number`, `subject`, `status`, `priority` and `created`. Sorting on `updated` or `sla` is `403 forbidden`. (src: backend/internal/domain/ticket/filter.go#sortColumns) (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_Sort)
22. Every ticket in a list response, REST and MCP alike, goes through `ticket.FilterForViewer`, which keeps only the allowed keys for a requester (less the type and item keys of a level they are not shown) and leaves a staff member's ticket as built. (src: backend/internal/server/ticket_view.go#viewerJSON) (src: backend/internal/server/ticket_view.go#Server.writeTickets) (src: backend/internal/mcp/server.go#shapedList)
23. The `requester` filter is free text of 2 to 254 characters after trimming, counted in characters and not in bytes. It must be valid UTF-8 with no NUL character, or the request is `400 bad_request`, as for `q`. It matches the reporting account's display name or email, or the ticket's guest name or email, as a substring, ignoring case. Deleted and disabled accounts match too, on purpose, because their tickets still exist and the ticket page still names them. `%`, `_` and `\` in the text match literally. (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (Moved after verified_at: `EscapeLike` in `backend/internal/database/like.go`.) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_RequesterLengthIsCharacters)
24. A browser session may use `requester`. An API key or OAuth client may use it only with the `requester_search:read` scope. Without that scope a staff or administrator credential gets `403 insufficient_scope`; a requester's OAuth client gets `403 forbidden` ("requester is not available to requesters"). (src: backend/internal/domain/ticket/filter.go#canSearchRequesters) (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_RequesterSearchNeedsTheScope)
25. `sort` takes `number`, `subject`, `status`, `priority`, `sla`, `created` or `updated`, and `order` takes `asc` or `desc`. `relevance` is not accepted as a sort. An unknown sort is `400 invalid sort`, and an unknown order is `400 invalid order` even when no `sort` is sent. (src: backend/internal/domain/ticket/filter.go#knownSort) (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid) (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_UnknownSortOrOrderIsInvalidForEveryone)
26. Without a sort, a text search is ranked by relevance and every other list is newest first. With a sort, the sort replaces relevance. Every sort ends with `created_at DESC, id`, so pages are stable. (src: backend/internal/domain/ticket/filter.go#Filter.ResolvedSort) (src: backend/queries/tickets.sql:288) (test: backend/internal/domain/ticket/filter_test.go#TestFilter_ResolvedSort) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_RelevanceUntilAColumnIsChosen)
27. The default order for each column is `created` and `updated` newest first, `priority` and `sla` most urgent first, and the rest first to last. Each key orders as follows: `number` is `tracking_number` as text; `subject` is `lower(subject)`; `status` is the status's place in `(sort_order, name)` across all statuses; `priority` is critical, high, medium, low; `sla` is breached, then at risk, then everything else (on track, or no SLA record); `created` and `updated` are their timestamps. (src: backend/internal/domain/ticket/filter.go#sortColumns) (src: backend/queries/tickets.sql:572)
28. `limit` defaults to 100 on REST and is capped at 200. On MCP it defaults to 20 and is capped at 100. A value above the cap is clamped, not refused. (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#pageLimitsFor) (test: backend/internal/server/page_params_test.go#TestPageParams) (test: backend/internal/server/handler_patch_list_doors_test.go#TestListDoor_PagingIsOneParserWithPerSurfaceLimits)
29. A `limit` that is not a whole number, or is below 1, is `400 invalid_limit` "limit must be a whole number from 1". An `offset` that is not a whole number, or is below 0, is `400 invalid_offset` "offset must be a whole number from 0". Neither falls back to the default. When both are wrong the limit is named. The door refuses the same values in the same words on MCP. (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#refusePaging) (test: backend/internal/server/page_params_test.go#TestPageParams_RefusesABadLimitOrOffset) (test: backend/internal/server/handler_patch_list_doors_test.go#TestListDoor_PagingIsOneParserWithPerSurfaceLimits)
30. An `offset` above the largest 32-bit integer is clamped to it, so a huge offset cannot wrap to page one. (src: backend/internal/server/handler_tickets.go#pageValues) (test: backend/internal/server/page_params_test.go#TestPageParams)
31. `held_by` is staff and administrator only. A requester gets `403 forbidden` "held_by is not available to requesters". (src: backend/internal/domain/ticket/filter.go#requesterRules) (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_HeldBy)
32. `awaiting_reply=true` is staff and administrator only. A requester sending it is `403` "awaiting_reply is not available to requesters". For staff it matches a ticket when all three hold: its status is neither the system Closed status nor the system Resolved status; it has no public reply, or its newest public reply is a copy recipient's (`by_cc`), has no author (a guest's reply) or has an author whose role is not staff or administrator (a requester's reply); and the role is read whether or not the author's account is soft-deleted. Internal notes are never read, so a ticket whose only replies are internal notes matches. (src: backend/internal/domain/ticket/filter.go#requesterRules) (src: backend/queries/tickets.sql:513) (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_AwaitingReply) (test: backend/internal/domain/ticket/filter_test.go#TestRequesterRules_AwaitingReplyIsStaffOnly) (test: backend/internal/database/ticketstore_awaiting_test.go#TestListFiltered_AwaitingReply)
33. `GET /me` tells the web page which views to offer. For a person it carries `can_use_available_queue` (true for an administrator, and for staff while `available_queue_roles` lists `staff`), and `sla_enabled` for staff and administrators only. (src: backend/internal/server/handler_me.go#Server.meView) (test: backend/internal/server/handler_tickets_views_test.go#TestMe_CanUseAvailableQueue)

34. `relation` chooses which of a requester's tickets the list takes: `mine` (the default, their own tickets), `cc` (only the tickets they are copied on) or `all` (both). For a requester in a browser session it is read only as far as the caller's copy reaches (`viewer.CopyReach`, copied into `Filter.Copies` by the door for the reporter visibility): with the switch off or the guest position Off, every value answers the caller's own tickets, and in Copy recipients only the copied tickets of guests are left out of `cc` and `all`. A requester's OAuth client (a requester owns no API key) that asks for `cc` or `all` is refused with 403 `session_required` (`FilterSessionRequired`) whatever the switch says, and nothing is read; `mine` is allowed. Staff and administrators are refused the parameter: it applies to requesters only (400, "relation applies to requesters only"). An unknown value is `400 invalid relation` (code `bad_request`). MCP `list_tickets` takes no `relation`. (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (src: backend/internal/domain/ticket/filter.go#Filter.TakesCopied) (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/queries/ticket_ccs.sql:75) (spec: DESIGN.md, section "Ticket Search") (test: backend/internal/domain/ticket/relation_test.go#TestRelation_TakesWhatTheReachAllows) (test: backend/internal/database/ticketstore_relation_test.go#TestList_RelationCCFollowsReach) (test: backend/internal/server/cc_position_access_test.go#TestCCAccess_SignedInCopyFollowsThePosition)

## Edge cases

1. A request names a staff-only filter and the paging is also invalid. The filter refusal is first, because the door checks the filter before it reads the page. (src: backend/internal/server/doors.go#Server.ListTickets) Tests pin parts of the order: a malformed filter is `400` for a requester too, so the parse comes before the viewer check, and an unknown `sla` value is `400 invalid sla` while tracking is off (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation); the viewer check comes before the SLA setting (test: backend/internal/server/handler_patch_list_doors_test.go#TestListDoor_SLAOffOnce). > [!question] No test pins that a filter or scope refusal comes before a paging refusal.
2. A requester sends `scope=all`. The answer is `403 forbidden` "only admins can use this scope", not a list of their own tickets. (src: backend/internal/domain/ticket/scope.go#queueFor) (test: backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_RequesterHasNoQueues)
3. A staff member sends `scope=unassigned` while `available_queue_roles` does not list `staff`, and `reporter_id` is also present. The named set wins, so the request is answered as a named set and not refused. (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_NamedSetStillYieldsForOlderScopes)
4. The SLA filter is sent while SLA tracking is off. The answer is `400`, never an empty list, so an empty list is not read as "nothing is breached". (src: backend/internal/server/doors.go#Server.ListTickets) (spec: DESIGN.md, section "Ticket list views")
5. A requester sends `sort=sla` or `sla=breached` while SLA tracking is off. The answer is `403 forbidden` "sort by sla is not available to requesters" (or "sla is not available to requesters"), not "SLA tracking is off". The requester check runs before the SLA check. (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src: backend/internal/server/doors.go#Server.ListTickets) (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation) (test: backend/internal/server/handler_patch_list_doors_test.go#TestListDoor_SLAOffOnce)
6. A staff or administrator API key or OAuth client without `requester_search:read` sends `requester`. The answer is `403 insufficient_scope` "this credential does not carry the requester_search:read scope". A key that holds only `tickets:write` is refused the same way. A requester's OAuth client gets `403 forbidden` ("requester is not available to requesters") instead. `reporter_id` needs no scope. (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_RequesterSearchNeedsTheScope) The same test pins that `reporter_id` needs no scope (its subtest "reporter_id needs no scope").
7. An id that names nothing returns `200 []`, with no existence check. (src: backend/queries/tickets.sql:288) (spec: DESIGN.md, section "Ticket Search") (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation) The test's row "an id that names nothing" sends `reporter_id` only.
8. A value that is not a UUID in an id filter, such as a tracking number, is `400 invalid <param>`. (src: backend/internal/domain/ticket/filter.go#parseUUID) (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid) (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation)
9. Staff with scope enforcement on who open the Available view see only the unassigned tickets in a category or type one of their groups covers, and the unassigned tickets they reported. (test: backend/internal/server/handler_tickets_views_test.go#TestListTickets_Available_UnderScopeEnforcement)
10. The page size on the web is 50 (`PAGE_SIZE`), which the page sends. The API default of 100 applies when a client sends no limit. (src: frontend/src/lib/ticketSearch.ts#PAGE_SIZE) (src: backend/internal/server/handler_tickets.go#pageValues)
11. The `q` value has no length cap in `ParseListFilter`. The tracking-number arm uses the whole text (`searchPattern`). (src: backend/internal/domain/ticket/filter.go#ParseListFilter) (src: backend/internal/database/ticketstore/ticketstore.go#searchPattern) > [!question] There is no limit on `q` to pin, and DESIGN.md states none for the ticket list. See [[ticket-search]].

## Flows

```mermaid
flowchart TD
    A[GET /tickets or MCP list_tickets] --> B[ParseListFilter]
    B -->|bad value| X1[400 bad_request]
    B --> C[AllowedForViewer]
    C -->|staff-only or not sent to requester| X2[403 forbidden, insufficient_scope or session_required, 400 relation applies to requesters only]
    C --> D{SLA used?}
    D -->|yes, tracking off| X3[400 SLA tracking is off]
    D -->|no SLA, or tracking on| E[TicketVisibility]
    E --> F[ParseScope]
    F -->|unknown| X4[400 unknown scope]
    F --> G[ResolveQueue]
    G -->|scope not allowed| X5[403 only admins can use this scope]
    G -->|group not held, scope enforced| X7[403 you are not a member of that group]
    G --> H[pageValues]
    H -->|bad limit or offset| X6[400 invalid_limit or invalid_offset]
    H --> I[ListFilteredWithMeta]
    I --> J[ListTicketsFiltered: visibility, queue, filters, sort, page]
    J --> K[writeTickets: requester allowed list]
```

Caption: the order the list door checks a request, from `Server.ListTickets` and the handlers. Refusals come before paging, and the SLA setting is read only when the request uses SLA. (src: backend/internal/server/doors.go#Server.ListTickets) (src: backend/internal/server/ticket_view.go#Server.writeTickets)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/tickets` | `listTickets` | Admin, staff and requester, in a session with the second factor. A key or client needs `tickets:read`. |

Parameters (`docs/api/openapi.yaml#listTickets`): `q`, `search_replies`, `scope`, `relation`, `reporter_id`, `requester`, `created_after`, `created_before`, `updated_after`, `updated_before`, `priority`, `category_id`, `type_id`, `item_id`, `assignee_user_id`, `assignee_group_id`, `held_by`, `awaiting_reply`, `status_id`, `include_closed`, `source_channel`, `sla`, `sort`, `order`, `limit`, `offset`. The OpenAPI `scope` parameter has no enum, so the server's `400` names the problem.

Answers: `200` with a bare JSON array of tickets; `400` (`bad_request`, `invalid_limit`, `invalid_offset`); `401`; `403` (`forbidden`, `insufficient_scope`, `session_required`); reply-search headers `X-Replies-Searched` (`true` when the reply search ran to the end, `false` when it did not) and `X-Reply-Index` are set only when `search_replies` was asked for ([[ticket-search]]).

### MCP tools

`list_tickets` takes the same filters, through the same door (`Server.ListTickets` is the door for both). Its `scope` defaults to `visible`, its page to 20 and its maximum to 100. Its `scope` and `held_by` arguments are enumerations in the tool schema. The tool also takes these arguments, which REST does not name:

- `status_ids`: a JSON array of status ids, at most 20, ORed. A single string is also accepted. It may be combined with `status_id`, which the schema gives as one id and is kept for older callers; the code also accepts an array for it. Both are ORed into one list and an id named twice counts once. More than 20 in one argument is refused "too many <arg> values (max 20)" before any work is done, and more than 20 different ids across the two together is refused "too many status_id values (max 20)" by the door's parser. (test: backend/internal/mcp/list_filters_test.go#TestListQuery_StatusIDStillWorksBesideStatusIDs) (test: backend/internal/mcp/list_filters_bounds_test.go#TestListQuery_LongListsAreRefusedBeforeAnyWork)
- `priority` and `source_channel`: each takes a single string or a JSON array of at most 20 values. (test: backend/internal/mcp/list_filters_test.go#TestListQuery_PriorityIsAStringOrAnArray)
- `include_description`: a JSON boolean, default `false`. Without it each ticket is a summary: the same ticket JSON with the `description` key left out. With `true` the description is returned. A value that is not a boolean is refused "invalid include_description" before the door is called. (src: backend/internal/mcp/server.go#shapedList) (test: backend/internal/mcp/arg_types_test.go#TestListTickets_SummaryByDefault) (test: backend/internal/mcp/arg_types_test.go#TestListTickets_IncludeDescription)

An argument of the wrong JSON type (a `scope` that is not a string, a boolean filter that is not a JSON boolean, or a `limit` or `offset` that is not a number) is refused with a tool error "invalid <arg>" and is never skipped. JSON null is the same as absent. A number for `limit` or `offset` is passed to the door as written, so `20.5` or `0` is refused in REST's words (rule 29). A `priority` value that is not one of the four is refused with "priority must be one of: critical, high, medium, low", which is not REST's wording. `item_id` and `type_id` are refused to a viewer who is not shown those levels, as on REST. (src: backend/internal/mcp/server.go#Server.handleListTickets) (src: backend/internal/mcp/server.go#listQuery) (src: backend/internal/mcp/server.go#summaries) (test: backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_ScopeAndHeldByAgreeWithREST) (test: backend/internal/mcp/list_filters_test.go#TestListQuery_RejectsWhatTheParserRejects) (test: backend/internal/mcp/list_filters_test.go#TestListQuery_PagingIsWrittenAsAnInteger)

### UI

- `frontend/src/pages/TicketListPage.tsx` is the list page. It keeps the search and the filters in the address and writes the view into it.
- `frontend/src/lib/ticketSearch.ts` holds the views, the address translation (`translateAddress`) and the request builder (`toApiParams`). Its request always carries `scope` for staff: `assigned_to_me`, `my_groups`, `unassigned` or `visible`, by view. A requester's request has no view and no `held_by`, and carries `scope=mine`.
- The sidebar views are Assigned to Me, My Group's Tickets (with `held_by` choices All, Group queue, Assigned to me, Assigned to others), Available, and Search. An administrator always sees Available; a staff member sees it while `/me` says `can_use_available_queue` is true. (spec: DESIGN.md, section "Ticket list views")
- `frontend/src/components/ticket/RelationPicker.tsx` is the picker for the `relation` filter (rule 34). The page shows it to a requester only where a copy can reach a ticket (`mayAddCopies(site, false)` in `frontend/src/lib/copyPosition.ts`: `/site` reports `ticket_cc_enabled` and guest submission or guest copies on); in Off the server answers the caller's own tickets for every `relation`. Its capability row is `ListRelation` (`list.relation`), ungated in [[capability-table]] (src: backend/internal/domain/capability/caps.go#ListRelation).
- By default the page hides the Closed status: it sends `include_closed=false` unless "Include closed" is on. The API default is the opposite (rule 8). (src: frontend/src/lib/ticketSearch.ts#toApiParams)

![Staff search list of tickets with subject, status, priority and created and updated dates, one ticket marked Quarantined file](../../assets/screenshots/09-staff-ticket-list.png)

*Screen: ticket search list, signed in as Jordan Blake (staff), main seed. Shot 09-staff-ticket-list.png, captured at 7ca7e671078d.*

![Search page with the filter panel open and four active filter chips, listing matching high-priority printer tickets sorted by last update](../../assets/screenshots/42-ticket-list-filters-and-sort.png)

*Screen: ticket search with filters, signed in as Jordan Blake (staff), extras seed. Shot 42-ticket-list-filters-and-sort.png, captured at 7ca7e671078d.*

![Search list for an administrator: ten tickets, the newest first, including one marked Quarantined file, with Search replies ticked and Include closed cleared](../../assets/screenshots/03-ticket-list.png)

*Screen: ticket search list, signed in as Alex Rivera (admin), main seed. Shot 03-ticket-list.png, captured at 7ca7e671078d.*

## Configuration

- [[settings-keys#ticket_scope_enforced]]: when on, a staff member sees only what their group scope admits.
- [[settings-keys#available_queue_roles]]: a JSON array of `admin` and `staff`. Absent or unreadable reads as `[]`, so only administrators see Available.
- [[settings-keys#sla_enabled]]: when off, `sla` and `sort=sla` are refused with `400`.
- [[settings-keys#users_show_items]]: boolean, default `false`. When on, a requester is shown Items: they may filter on `item_id`, and the `item_id` key is kept in their ticket JSON (rule 20).

No environment variable applies to the list.

## Events and audit

No event is raised and no audit entry is written by a list. A list only reads.

## Security notes

- Visibility is never taken from a parameter. The viewer's role and the scope setting decide it. (src: backend/internal/domain/ticket/visibility.go#TicketVisibility)
- A requester can filter or sort only on what they are sent. Otherwise narrowing a date range would show when staff last touched a ticket. (src: backend/internal/domain/ticket/filter.go#requesterRules) (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole)
- The `requester` filter can map names and addresses to tickets in bulk, so a key needs `requester_search:read` to use it. (src: backend/internal/domain/ticket/filter.go#canSearchRequesters)
- A group a staff member is not in is refused as a filter, because group ids are listed to every staff member. (src: backend/internal/domain/ticket/scope.go#ResolveQueue)
- `available_queue_roles` and `ticket_scope_enforced` are session-only settings, so a leaked key cannot widen who sees which tickets. (src: backend/internal/domain/admin/settings.go#KeyAvailableQueueRoles)

## Tests that pin it

- `backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Valid` and `#TestParseListFilter_Invalid`: the parse rules and refusals.
- `backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole`: every filter against every role.
- `backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_Sort`: the requester's sort columns.
- `backend/internal/domain/ticket/filter_test.go#TestRequesterRules_OnlyAllowedListKeys`: every requester-open filter is on the requester's allowed list.
- `backend/internal/domain/ticket/scope_test.go#TestResolveQueue`: the queue table.
- `backend/internal/domain/ticket/scope_test.go#TestResolveQueue_Pinned`: hand-written rows, including `mine` widened for scoped staff.
- `backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation`: the refusals through the handler, the requester's refusals with SLA tracking off, and an id that names nothing.
- `backend/internal/mcp/arg_types_test.go#TestListTickets_SummaryByDefault`: MCP rows leave out the `description` key.
- `backend/internal/server/handler_tickets_views_test.go#TestListTickets_NewQueues`: the four views.
- `backend/internal/server/handler_tickets_views_test.go#TestListTickets_HeldBy`: the held-by values and the requester refusal.
- `backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_RequesterSearchNeedsTheScope`: `requester` needs the scope, and a requester session is refused.
- `backend/internal/server/handler_tickets_views_test.go#TestListTickets_Available_UnderScopeEnforcement`: the Available view with scope on and off.
- `backend/internal/server/handler_tickets_search_visible_test.go#TestSearchVisible_StaffScopeOnStopsAtTheirGroups`: the Search view under scope.
- `backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_ScopeAndHeldByAgreeWithREST`: REST and MCP agree on the queues.
- `backend/internal/server/page_params_test.go#TestPageParams`: the clamps.
- `backend/internal/database/ticketstore_search_test.go#TestListFiltered_ScopedVisibility`: the store answers for every kind of scope.

## Rebuild checklist

- [ ] C1 tables listed and linked: `tickets`, `statuses`, `users`, group tables, SLA tables.
- [ ] C2 routes listed with operationId and who may call.
- [ ] C3 MCP twin: `list_tickets`.
- [ ] C4 settings keys linked: `ticket_scope_enforced`, `available_queue_roles`, `sla_enabled`, `users_show_items`.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit: none, stated above.
- [ ] C7 UI pages and components named.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0013-viewer-layer]].
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: every filter parameter and its index is listed in [[search-and-indexes]] (the list filter indexes); each scope value is in the queue table above.

## Open questions

> [!question] The door's order (rule 2) is what the code does. Tests pin parts of it (edge cases 1 and 5), but none pins that a filter or scope refusal comes before a paging refusal, so a change there could pass the tests.

> [!question] `q` has no length limit at the door (edge case 11). DESIGN.md does not state one. Should there be one?

> [!question] The DESIGN spec describes `GET /tickets` as taking `limit` default 100 and maximum 200 (rule 28). The web page sends 50 per page. Both are what the code does; the spec does not say the page size is a client choice.
