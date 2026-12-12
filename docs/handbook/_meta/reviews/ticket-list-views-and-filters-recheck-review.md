---
title: "Review: ticket-list-views-and-filters (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ticket-list-views-and-filters (recheck)

Second-pass accuracy review of [[ticket-list-views-and-filters]] at the pinned commit, after the
fixes for the first review ([[ticket-list-views-and-filters-review]]), which was a FAIL. The
chapter states who may use which filter and which queue, so it is held to zero wrong claims.

## Summary verdict

**FAIL, for the second time.** By the review protocol the note goes to a full re-verification by
Opus.

Both WRONG claims of the first review are fixed, and the fixes are true in the code. Every
authorisation rule sampled in this round holds. The note fails on six other statements:

1. **A new error, written by the fix.** The MCP tools section says a summary is "the same ticket
   JSON with `description` present as an empty string". The key is absent. A test asserts it.
2. **Five `> [!question]` callouts say no test pins a behaviour, and a test does.** They are at
   Rule 17 and Edge cases 5, 6, 7 and 8. The first review did not check them. Edge case 6 cites
   the test that holds the subtest it says is missing.

Counts: 40 claims checked, 6 wrong, 2 imprecise, 0 unverifiable. One of the six is about
behaviour (the summary shape). Five are about test coverage. None is a security or data-model
claim.

The six fixes are one line each and are given below as old text and new text.

Method: read whole `filter.go` and `scope.go`; `Server.ListTickets` and `availableQueueOpen` in
`doors.go`; the whole of `ListTicketsFiltered` in `backend/queries/tickets.sql` (lines 262 to
543); in `backend/internal/mcp/server.go` the functions `listQuery`, `listArgString`,
`listArgStrings`, `listArgBool`, `badListArg`, `handleListTickets`, `summaries` and `shapedList`,
and the `list_tickets` schema; `catalogue.VisibleLevels`; `capability/gates.go`; the item keys in
`requester_view.go`; `meView`; `likeEscaper` and its use; `toApiParams`. Eight test bodies were
read. No Go test was run.

## First-round findings

| First-round finding | State now | Is the fix true? |
|---|---|---|
| Claim 22, WRONG: `item_id` and `type_id` open to a requester without condition | Rule 20 has a second paragraph: the level test, the two messages, `users_show_items` off by default. The setting is in Configuration | Yes. `AllowedForViewer` tests `v.Levels` after the `requesterRules` loop. `VisibleLevels` gives a requester `Types: true, Items: s.UsersShowItems(ctx)`. `gates.go` line 21: `"users_show_items": "false"`. One detail: `item_id` is refused when Types **or** Items is not shown (`!(v.Levels.Types && v.Levels.Items)`); for a requester Types is always shown, so the note's wording is true for them |
| Claim 11, WRONG: an empty scope is the default on MCP | Rule 11 now says absent or null is `visible`, and an empty, blank or non-string value is "invalid scope" | Yes. `listQuery`: `if !ok \|\| strings.TrimSpace(sc) == "" { return nil, badListArg("scope") }`. `mcp_list_scope_test.go` line 156 |
| Claim 23, IMPRECISE: "any other filter" | Rule 20 names the ten staff-only filters and says `q` and `search_replies` are open | Yes. Ten rows of `requesterRules` have `requesterOK` false, and they are the ten named |
| Claim 35, IMPRECISE: `awaiting_reply` | Rule 32 states the clause | Yes, against lines 476 to 482 of `tickets.sql` |
| Claim 38, IMPRECISE: the citation of Edge case 2 | Now `TestMCP_ListTickets_RequesterHasNoQueues` | Yes. It loops `unassigned` and `all` as a requester and expects the refusal |
| Claim 49, IMPRECISE: the MCP tool's arguments | Three bullets and a paragraph added | Partly. `status_ids`, the arrays, the type refusals and the priority wording are true. The summary shape is **wrong**: claim 28 below |
| Claim 50: the Closed sentence | Reworded | Yes. `if (!s.closed) p.include_closed = false` |
| Gaps 2 to 5, 7, 8 | Rules 3, 5, 7, 9, 18, 23, 27 | Yes: claims 1 to 5, 10, 16, 17 below |
| Gap 6: DESIGN.md disagrees with itself | A question under Rule 11 | Real. DESIGN.md line 968 "Any other value is `mine`"; line 1057 "`400` "unknown scope"" |
| Diagram: two loose labels | Both fixed | Yes |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | The three booleans take exactly `true` or `false`; anything else is `400 invalid <param>` | Rule 3 | TRUE | `parseBool`; test row "bad bool" |
| 2 | `category_id` is an exact match on the ticket's category | Rule 5 | TRUE | `tickets.sql:458` |
| 3 | A date that does not parse is `400 invalid <param>` | Rule 7 | TRUE | `parseInstant` |
| 4 | The two range messages; equal ends are refused | Rule 7 | TRUE | `rangeOK` uses `after.Before(*before)`; two test rows |
| 5 | Breached at or past 100%; at risk at or past 80% with none breached; 80% is the target in minutes times 48 seconds; a met target keeps its frozen reading; the current record only | Rule 9 | TRUE | The `CASE` at lines 360 to 365 and the `e` lateral; `r.superseded_at IS NULL`. The citation `tickets.sql:357` is the select list, three lines above the `CASE` |
| 6 | REST: absent or empty after trimming is `mine`; case-sensitive; `400 unknown scope` | Rule 11 | TRUE | `ParseScope`; `TestListTickets_EmptyScopeIsMine` has all four rows |
| 7 | MCP: absent or null is `visible`; empty, blank or not a string is "invalid scope"; unknown is "unknown scope" | Rule 11 | TRUE | `listQuery`; the MCP test lines 154 to 157 |
| 8 | DESIGN.md contradicts itself on an unknown scope | Rule 11 question | TRUE | as above |
| 9 | "No test pins the widening of `mine` under enforcement" | Rule 17 question | **WRONG** | `scope_test.go#TestResolveQueue_Pinned`, row "scoped staff mine is everything their scope admits": `ScopeMine`, `VisibilityScoped`, staff, expects `QueueAny` |
| 10 | `403 forbidden` "you are not a member of that group" | Rule 18 | TRUE | `notAMemberWords`, `FilterForbidden` |
| 11 | The ten staff-only filters and the words "<param> is not available to requesters" | Rule 20 | TRUE | `requesterRules`; `AllowedForViewer` |
| 12 | `q` and `search_replies` are open to a requester | Rule 20 | TRUE | neither is in `requesterRules` |
| 13 | The level test and its two messages | Rule 20 | TRUE | `AllowedForViewer`, last two tests |
| 14 | A requester is always shown Types, and Items only while `users_show_items` is on; off by default | Rule 20 | TRUE | `VisibleLevels`; `gates.go` |
| 15 | While Items is not shown the `item_id` key is left out of the requester's ticket JSON | Rule 20 | TRUE | `requester_view.go`: `requesterItemKeys`, `if !v.Levels.Types \|\| !v.Levels.Items` |
| 16 | Deleted and disabled accounts match; `%`, `_` and `\` match literally | Rule 23 | TRUE | no `deleted_at` test in the `ANY(ARRAY(...))` arm; `likeEscaper` |
| 17 | What each sort key orders by | Rule 27 | TRUE | the `ORDER BY` from line 528 |
| 18 | The `awaiting_reply` clause | Rule 32 | TRUE | lines 476 to 482 |
| 19 | A requester gets their own tickets on four scopes and a refusal on two | Rule 19 | TRUE | `queueFor`; the MCP test |
| 20 | A requester sending `scope=all` is refused; the citation | Edge case 2 | TRUE | as above |
| 21 | "No test pins this order for a requester" (a requester's `sort=sla` is 403 with tracking off) | Edge case 5 question | **WRONG** | `handler_tickets_filters_params_test.go#TestListTickets_Validation`: SLA tracking is off in that fixture (its admin rows expect `400` "SLA tracking is off"), and the row "requester: sort by sla" expects `403` "sort by sla is not available to requesters". The row "requester: sla" does the same for the filter |
| 22 | "No test in this chapter pins that `reporter_id` still works for the same key" | Edge case 6 question | **WRONG** | The test the edge case cites, `TestListTickets_RequesterSearchNeedsTheScope`, has the subtest "reporter_id needs no scope": the key without the scope and the client without it both get 200 |
| 23 | "No test pins this" (an id that names nothing is `200 []`) | Edge case 7 question | **WRONG** | `TestListTickets_Validation`, row "an id that names nothing": `?reporter_id=` plus a new UUID, expects an empty list |
| 24 | "No test pins this" (a non-UUID id filter is `400 invalid <param>`) | Edge case 8 question | **WRONG** | `filter_test.go#TestParseListFilter_Invalid`: `reporter_id=nope`, `category_id=nope`, `type_id=nope` expect "invalid reporter_id" and so on |
| 25 | The two new diagram labels | Flows | TRUE | `Server.ListTickets`; `ResolveQueue` |
| 26 | `status_ids`: an array of at most 20, ORed; one string accepted; ORed with `status_id` | MCP tools | TRUE | `listArgStrings`; `listQuery` appends both to `status_id` and drops duplicates |
| 27 | `priority` and `source_channel` take a string or an array of at most 20 | MCP tools | TRUE | `listArgStrings` |
| 28 | Without `include_description` each ticket is "the same ticket JSON with `description` present as an empty string" | MCP tools | **WRONG** | `shapedList` passes `drop = {"description": true}` to `answer`, which leaves the member out of every row. Its comment: "leaving the member out is the safeguard". `summaries` blanks the field only so that it is not marshalled first. `backend/internal/mcp/arg_types_test.go#TestListTickets_SummaryByDefault`: `require.NotContains(t, row, "description")` |
| 29 | A wrong JSON type is refused "invalid <arg>" and never skipped | MCP tools | TRUE | `badListArg`; `limit` and `offset` take `float64` only |
| 30 | "priority must be one of: critical, high, medium, low" | MCP tools | TRUE | `listQuery` |
| 31 | `item_id` and `type_id` are refused on MCP as on REST | MCP tools | TRUE | one door |
| 32 | The page sends `include_closed=false` unless "Include closed" is on | UI | TRUE | `ticketSearch.ts` line 475 |
| 33 | `users_show_items`: boolean, default `false` | Configuration | TRUE | `gates.go` |
| 34 | `/me` carries `can_use_available_queue`, and `sla_enabled` for staff and administrators only | Rule 33 | TRUE | `meView` returns before `SLAEnabled` for `RoleUser` |
| 35 | Administrators always; staff while the setting lists `staff`; else "only admins can use this scope" | Rule 13 | TRUE | `availableQueueOpen`; `queueFor` |
| 36 | The door's order | Rule 2 | TRUE | `Server.ListTickets`, read again |
| 37 | A key without the scope gets `403 insufficient_scope` | Rule 24 | TRUE | `canSearchRequesters`; `FilterMissingScope` |
| 38 | A requester's `updated` and `sla` sorts are 403 | Rule 21 | TRUE | `sortColumns`; two test rows |
| 39 | "C4 settings keys linked: `ticket_scope_enforced`, `available_queue_roles`, `sla_enabled`" | Rebuild checklist | **IMPRECISE** | Configuration now has four keys. `users_show_items` is missing from the line |
| 40 | `sla` sorts "breached, then at risk, then everything else (on track, no SLA, tracking off)" | Rule 27 | **IMPRECISE** | The order is right. "tracking off" cannot reach the sort through this door: `sort=sla` with tracking off is `400` (Rule 9, Configuration). The words are the code comment's, which also serves the dashboard |

## Gaps

1. Rule 20: `item_id` is refused when Types is not shown as well as when Items is not. For a
   requester it makes no difference. Say it in half a sentence so the rule matches the test.
2. MCP tools: `include_description` of the wrong type is refused "invalid include_description".
   The paragraph gives `scope`, `limit` and `offset` as its examples; this one goes through a
   different helper and is worth naming.
3. MCP tools: `status_id` and `status_ids` together may name at most 20 different statuses, because
   the door's parser counts them after they are joined.

## Diagram check

One flowchart. It matches `Server.ListTickets`: parse, viewer check, SLA setting, visibility,
scope, queue, page, store. The branch out of "SLA used?" now reads "no SLA, or tracking on", and
the second refusal of `ResolveQueue` is drawn. Correct.

## Required fixes

1. MCP tools, old: "Without it each ticket is a summary: the same ticket JSON with `description`
   present as an empty string." New: "Without it each ticket is a summary: the same ticket JSON
   with the `description` key left out." Add
   (src: backend/internal/mcp/server.go#shapedList) and
   (test: backend/internal/mcp/arg_types_test.go#TestListTickets_SummaryByDefault).
2. Rule 17: remove the question "No test pins the widening of `mine` under enforcement. The test
   above pins `visible`." Add
   (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue_Pinned).
3. Edge case 5: remove "> [!question] No test pins this order for a requester." Add
   (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation).
4. Edge case 6: remove the question. New last sentence: "The same test pins that `reporter_id`
   needs no scope (its subtest "reporter_id needs no scope")."
5. Edge case 7: remove "> [!question] No test pins this." Add
   (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_Validation).
6. Edge case 8: remove "> [!question] No test pins this." Add
   (test: backend/internal/domain/ticket/filter_test.go#TestParseListFilter_Invalid).
7. Rebuild checklist C4: add `users_show_items`.
8. Rule 27, old: "then everything else (on track, no SLA, tracking off)". New: "then everything
   else (on track, or no SLA record)".
9. Rule 9: cite `backend/queries/tickets.sql:360` for the buckets.

## Open questions check

The three under "Open questions" are real. Edge case 1 (the whole order of the door) and Edge
case 11 (`q` has no cap) are real. Five in-place questions are not: claims 9 and 21 to 24.

## What I could not check

- No Go test was run. Database-backed tests were excluded for this round.
- `translateAddress` and the sidebar's view table beyond `toApiParams`.
- Rules 4, 6, 8, 10, 12, 14 to 16, 22, 25, 26 and 28 to 31 were checked in the first review and
  not traced again.
- The index each filter uses.
