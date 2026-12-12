---
title: "Review: ticket-list-views-and-filters"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ticket-list-views-and-filters

First accuracy review of [[ticket-list-views-and-filters]] at the pinned commit. The chapter states
who may use which filter and which queue, so every numbered rule and edge case was checked.

## Summary verdict

**FAIL**, on two WRONG claims. Four more are imprecise.

1. Rule 20 lists `item_id` among the filters a requester may always use. On a default install a
   requester who sends `item_id` gets `403 forbidden` "item_id is not available to this account",
   because `users_show_items` is off by default. `type_id` has the same test. The setting is not in
   the Configuration section.
2. Rule 11 says an empty scope is the surface's default on MCP. On MCP an empty-string `scope` is
   refused ("invalid scope"). Only an absent or null one is `visible`. A test and DESIGN.md both
   say so.

The writer's riskiest claims otherwise hold. The door runs in the order of Rule 2 and refuses
before it reads the page. A named set makes `mine`, `unassigned`, `all` and `visible` yield and
never `assigned_to_me` or `my_groups` (Rule 16). The requester's allowed list in Rule 20 matches
`requesterRules` name for name; what is wrong is the missing second test.

Counts: 52 claims checked, 2 wrong, 4 imprecise, 0 unverifiable.

Method: read `filter.go` whole, `scope.go` whole, `TicketVisibility`, `Server.ListTickets`,
`Server.availableQueueOpen`, `handleListTickets`, `pageValues`, `pageLimitsFor`, `refusePaging`,
`writeFilterError`, `writeTickets`, `Server.meView`, `Service.AvailableQueueAllowed`,
`catalogue.VisibleLevels`, `Store.filterParams`, the whole of `ListTicketsFiltered` in
`backend/queries/tickets.sql`, `listQuery` and `handleListTickets` in `backend/internal/mcp/server.go`
with the `list_tickets` schema, and `toApiParams` in `frontend/src/lib/ticketSearch.ts`. No Go test
was run this round; four test bodies were read.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The route is open to the three roles with the second factor, and to a machine credential with the `tickets` resource | Rule 1 | TRUE | `ticketRouter`: `RequireRole(admin, staff, user)`, `RequireMFA`, `RequireResource(tickets)` | none |
| 2 | One door; order: parse, check against the viewer, SLA setting only when used, visibility, scope, queue, page, store | Rule 2 | TRUE | `Server.ListTickets`, statement by statement. `pageValues` is called after `ResolveQueue` | none |
| 3 | Empty is absent; a repeated single key uses the first; unknown parameters ignored | Rule 3 | TRUE | `q.Get` throughout `ParseListFilter` | none |
| 4 | Repeatable values ORed, at most 20; the twenty-first is 400 with the quoted words | Rule 4 | TRUE | `parseRepeated`, `MaxRepeated = 20` | none |
| 5 | Every filter is ANDed with visibility and the queue | Rule 5 | TRUE | The `WHERE` of `ListTicketsFiltered` is one chain of `AND` | none |
| 6 | Priority and source-channel values | Rule 6 | TRUE | `Priority.Valid`, `SourceChannel.Valid` | none |
| 7 | Dates are RFC 3339; after inclusive, before exclusive; a range that does not run forward is 400 | Rule 7 | TRUE | `parseInstant`; `>=` and `<` in the SQL; `rangeOK` uses `after.Before(*before)`, so equal ends are refused | none |
| 8 | `include_closed` defaults to `true`; an explicit `status_id` wins | Rule 8 | TRUE | `parseBool(q, "include_closed", true)`; `f.ExcludeClosed = !includeClosed && len(f.StatusIDs) == 0` | none |
| 9 | `sla` values; `400 invalid sla`; `400 SLA tracking is off` | Rule 9 | TRUE | `SLAState.valid`; the door's `FilterInvalid` with that message | none |
| 10 | `held_by` values and `400 invalid held_by` | Rule 10 | TRUE | `HeldBy.valid`; the three SQL arms read only `assignee_user_id` | none |
| 11 | "An absent or empty scope is the surface's default: `mine` on REST and `visible` on MCP." | Rule 11 | **WRONG** (MCP half) | REST: true (`ParseScope` trims, empty is `def`). MCP: `listQuery` refuses a present, non-null `scope` that is not a string or is empty after trimming: `badListArg("scope")`, "invalid scope". `mcp_list_scope_test.go` line 156: `mcpList(t, staff, {"scope": ""})` must contain "invalid scope". DESIGN.md, "Ticket list views": "An empty string or any other JSON type is refused" | See fix 2 |
| 12 | Six scope values; an unknown one is `400 unknown scope`; case-sensitive | Rule 11 | TRUE | `scopeRules`, `ParseScope` | See gap 6 |
| 13 | `assigned_to_me`, `my_groups`, and their union `mine` | Rule 12 | TRUE | The three queue arms of the SQL | none |
| 14 | `unassigned`: no user and no group; administrators, and staff while the setting lists `staff`; else 403 with the quoted words | Rule 13 | TRUE | `needsAvailable`; `availableQueueOpen`; `AvailableQueueAllowed` | none |
| 15 | `all` is administrator only | Rule 14 | TRUE | `adminOnly: true` | none |
| 16 | `visible` is every ticket the caller may see | Rule 15 | TRUE | `QueueAny` with no refusal flag | none |
| 17 | A named set makes the four older scopes yield without refusal; the two newer are always applied | Rule 16 | TRUE | `queueFor`: `if r.yieldsToNamedSet && namesWho { return QueueAny, nil }` precedes the refusal test. `yieldsToNamedSet` is true on `mine`, `unassigned`, `all`, `visible` only | none |
| 18 | Under scope enforcement `visible` and `mine` are everything the scope admits; the other three as named | Rule 17 | TRUE | `anyWhenScoped` is on `mine` only; `visible` is already `QueueAny` | none |
| 19 | A scoped staff member may not name a group they are not in; an unscoped one may name any | Rule 18 | TRUE | `ResolveQueue`: `v.Kind == Staff && v.Scope.Enforced && ...` | none |
| 20 | A requester has no queues; `unassigned` and `all` are refused | Rule 19 | TRUE | `queueFor` reaches the refusal before `VisibilityReporter`; the MCP test loops both lists | none |
| 21 | The requester's allowed filters are the eight named | Rule 20 | TRUE as a list | `requesterRules`: `requesterOK` is true for exactly `created_after`, `created_before`, `priority`, `category_id`, `type_id`, `item_id`, `status_id`, `include_closed` | none |
| 22 | A requester may use `item_id` and `type_id` (stated without condition) | Rule 20 | **WRONG** | `AllowedForViewer`, after the `requesterRules` loop: `if f.ItemID != nil && !(v.Levels.Types && v.Levels.Items)` returns `FilterForbidden` "item_id is not available to this account"; `type_id` the same when `!v.Levels.Types`. `catalogue.VisibleLevels` gives a requester `Items: s.UsersShowItems(ctx)`, and `users_show_items` defaults to `false` (`capability/gates.go`). So `item_id` is refused to a requester on a default install | See fix 1 |
| 23 | "Any other filter is `403 forbidden`" | Rule 20 | **IMPRECISE** | `q` and `search_replies` are parameters of the same route that are not in `requesterRules`, and a requester may send both. `scope` is not a filter either. The sentence should say "any other filter in the table" or name the staff-only ones | Name the ten staff-only parameters |
| 24 | A requester may sort on five columns; `updated` and `sla` are 403 | Rule 21 | TRUE | `sortColumns.requesterOK`; message "sort by updated is not available to requesters" | none |
| 25 | Every listed ticket goes through the viewer's allowed list | Rule 22 | TRUE | `writeTickets` ends in `viewerJSON(authmw.GetViewer(r), views)` | none |
| 26 | `requester`: 2 to 254 characters after trimming, counted in characters; substring, ignoring case, over four fields | Rule 23 | TRUE | `utf8.RuneCountInString`; `ILIKE` on `guest_name`, `guest_email`, `display_name`, `email`; the pattern is LIKE-escaped by `likeEscaper` | See gap 4 |
| 27 | A session may use `requester`; a key needs `requester_search:read`, else `403 insufficient_scope` | Rule 24 | TRUE | `canSearchRequesters`; `writeFilterError` maps `FilterMissingScope` | none |
| 28 | Sort and order values; `relevance` not accepted; an unknown order is 400 even without a sort | Rule 25 | TRUE | `knownSort` reads `sortColumns`, which has no relevance row; the order check is unconditional | none |
| 29 | Default order; a sort replaces relevance; every sort ends `created_at DESC, id` | Rule 26 | TRUE | `ResolvedSort`; the tail of `ORDER BY` | none |
| 30 | Each column's default direction | Rule 27 | TRUE | `sortColumns.defaultOrder` | none |
| 31 | Limits: REST 100 and 200, MCP 20 and 100, clamped | Rule 28 | TRUE | The four constants; `pageLimitsFor` reads `v.Via` | none |
| 32 | A bad limit or offset is refused, not defaulted | Rule 29 | TRUE | `pageValues`, `refusePaging` | none |
| 33 | An offset above the 32-bit maximum is clamped | Rule 30 | TRUE | `min(n, math.MaxInt32)` | none |
| 34 | `held_by` is refused to a requester with the quoted words | Rule 31 | TRUE | `requesterRules` row `HeldBy` | none |
| 35 | "`awaiting_reply=true` ... the store reads the role of the newest public reply's author." | Rule 32 | **IMPRECISE** | True but not enough to rebuild. The clause is: status is not Closed and not Resolved, AND the newest public reply's author is not staff or admin. A ticket with no public reply matches. A guest's reply (no author) matches. A soft-deleted author's role is still read. Internal notes are never read | See fix 4 |
| 36 | `/me` carries `can_use_available_queue` and, for staff and administrators, `sla_enabled` | Rule 33 | TRUE | `meView` lines 159 to 167. The key is absent when the setting cannot be read | none |
| 37 | Filter refusal comes before a paging refusal | Edge case 1 | TRUE | Order in `Server.ListTickets` | none |
| 38 | A requester sending `scope=all` gets 403 | Edge case 2 | **IMPRECISE** (citation) | The behaviour is true. `TestListTickets_Available_TickedStaffStillRefusedScopeAll` tests a staff member. The requester case is pinned by `mcp_list_scope_test.go#TestMCP_ListTickets_RequesterHasNoQueues` | Swap the citation |
| 39 | Unticked staff with `scope=unassigned` and `reporter_id` is answered as a named set | Edge case 3 | TRUE | The cited test has the row "unticked staff, reporter_id, scope=unassigned" expecting 200 | none |
| 40 | The SLA filter with tracking off is 400 | Edge case 4 | TRUE | As claim 9 | none |
| 41 | A requester's `sort=sla` is 403 before the SLA check | Edge case 5 | TRUE | `AllowedForViewer` runs before the SLA read; the code comment says why | none |
| 42 | A key without the scope sending `requester` gets `403 insufficient_scope` | Edge case 6 | TRUE | As claim 27 | none |
| 43 | An id that names nothing gives `200 []` | Edge case 7 | TRUE | No existence read in the door or the store | none |
| 44 | A non-UUID id filter is `400 invalid <param>` | Edge case 8 | TRUE | `parseUUID` | none |
| 45 | Scoped staff in Available see covered unassigned tickets and the ones they reported | Edge case 9 | TRUE | Queue `unassigned` ANDed with the scoped visibility arm, which includes `reporter_user_id = actor` | none |
| 46 | The web page size is 50 | Edge case 10 | TRUE | `PAGE_SIZE = 50` | none |
| 47 | `q` has no length cap; the tracking arm uses the whole text | Edge case 11 | TRUE | `ParseListFilter` trims only; `searchPattern` | none |
| 48 | The flowchart | Flows | TRUE | Order matches the door | See diagram check |
| 49 | "`list_tickets` takes the same filters ... Its `scope` and `held_by` arguments are enumerations" | MCP tools | **IMPRECISE** | The enumerations are there. The tool also takes `status_ids` (an array; `status_id` is kept and the two are ORed), `priority` as a string or an array, and `include_description`. Without `include_description` each ticket is a summary with no description. A wrong JSON type is refused with "invalid <arg>", never skipped | See fix 5 |
| 50 | The Closed status is hidden on the page by default; the API default is the opposite | UI | TRUE | `if (!s.closed) p.include_closed = false`. The sentence reads two ways; see fix 6 | Reword |
| 51 | `available_queue_roles` absent or unreadable reads as `[]` | Configuration | TRUE | `AvailableQueueRoles` returns nil on either error | none |
| 52 | Security notes 1 to 5 | Security notes | TRUE | As claims 19, 22 (with the same omission), 27; `KeyAvailableQueueRoles` is session-only | none |

## Gaps a rebuilder would have to guess

1. **`users_show_items` and the level test** (claim 22). Missing from Rules and from Configuration
   (C4).
2. **Boolean parameters.** `search_replies`, `include_closed` and `awaiting_reply` accept exactly
   `true` and `false`. Anything else is `400 invalid <param>` (`parseBool`). Not stated.
3. **`category_id` is an exact match on the ticket's category.** Stated nowhere; the `Filter`
   comment ("also matches every type and item under it") describes the same thing in other words,
   since every ticket carries its category.
4. **`requester` also matches deleted and disabled accounts**, on purpose, and `%`, `_` and `\` in
   the text match literally.
5. **How each sort key orders.** `number` is the tracking number as text; `subject` is
   `lower(subject)`; `status` is the status's place in `(sort_order, name)`; `priority` is
   critical, high, medium, low; `sla` is breached, at risk, everything else. The chapter gives
   the directions (Rule 27) and not the keys.
6. **DESIGN.md disagrees with itself on an unknown scope.** Under "Ticket Search" (List filters,
   Queue) it says "Any other value is `mine`". Under "Ticket list views" it says `400` "unknown
   scope". The code does the second. Rule 11 cites no spec and raises no `> [!question]`; the
   conventions ask for one.
7. **The SLA buckets.** `breached` is a target at or past 100%; `at_risk` is one at or past 80%
   and not breached, on the current SLA record only. If [[sla-tracking]] holds this, link it from
   Rule 9.
8. **The error body's words for a refused filter** are stated for most rules. They are missing for
   a date (`invalid created_after`), a range ("created_after must be before created_before"), and
   the group refusal's kind (`forbidden`).

## Diagram check

The flowchart matches `Server.ListTickets`. Two labels are loose. The branch out of "SLA used?"
reads "no" on the way to `TicketVisibility`; a request that uses SLA with tracking on takes the
same path. `ResolveQueue` has a second refusal, "you are not a member of that group", that the
diagram does not show.

## Required fixes

1. Rule 20: after the list of allowed filters add: "`type_id` is also refused, `403 forbidden`
   "type_id is not available to this account", to a viewer who is not shown Types, and `item_id`
   the same to a viewer who is not shown Items. A requester is always shown Types and is shown
   Items only while `users_show_items` is on, which is off by default. (src:
   backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src:
   backend/internal/domain/catalogue/catalogue.go#VisibleLevels)". Add
   `[[settings-keys#users_show_items]]` to Configuration.
2. Rule 11, old: "An absent or empty scope is the surface's default: `mine` on REST and `visible`
   on MCP."
   New: "On REST an absent or empty scope is `mine`. On MCP an absent or null scope is `visible`,
   and an empty string or a value that is not a string is refused, "invalid scope". (src:
   backend/internal/mcp/server.go#listQuery)". The test that pins it is
   `backend/internal/server/mcp_list_scope_test.go#TestMCP_ListTickets_QueuesAreWhatTheDesignSays`
   (the `"scope": ""` call near its end).
3. Rule 20: replace "Any other filter is `403 forbidden`" with the list of the staff-only
   parameters, and say `q` and `search_replies` are open to a requester.
4. Rule 32: state the whole clause (claim 35).
5. MCP tools: add `status_ids`, `include_description`, the summary shape and the type refusals.
6. UI, old: "The Closed status is hidden on the page unless "Include closed" is on, which is the
   page's default." New: "By default the page hides the Closed status: it sends
   `include_closed=false` unless "Include closed" is on."
7. Edge case 2: cite the MCP test.
8. Add a `> [!question]` for gap 6.

## Open questions check

All three are real. The first understates one thing: the comment in `Server.ListTickets` documents
the order, and two tests pin parts of it (`TestListDoor_SLAOffOnce` and the named-set test).

## Not checked

- No Go test was run.
- `translateAddress` and the sidebar's view-to-scope table beyond `toApiParams`.
- The index each filter uses; that is [[search-and-indexes]].
