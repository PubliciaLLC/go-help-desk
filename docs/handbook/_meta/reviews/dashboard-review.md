---
title: "Review: dashboard"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: dashboard

Accuracy review of [[dashboard]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. One test that needs no database was run: `TestSQL_DashboardQueriesShareTheListRule` passes. Every cited line of `backend/queries/tickets.sql` was opened.

## Verdict

**PASS.** 34 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

The cells, the attention reasons, the trend query, the check order and who may see what are all as the note says. One addition is recommended so that this note and [[viewer-layer]] count the same thing in the same words (see claim 14).

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Route chain: `RequireRole(admin, staff, user)`, `RequireMFA`, `RequireResource(tickets)`, `BuildViewer`, as `GET /statuses` (rule 1) | TRUE | `server.go` lines 952 to 953 and 958 to 959 are the same chain. | none |
| 2 | Capability row: no, no, own, own, yes, yes; no tool (rule 2) | TRUE | `table.go` line 202; `routes.go` line 112. | none |
| 3 | `tz`: absent or empty is `UTC`; at most 64 bytes of the listed characters; else `400 bad_request` "invalid tz" (rule 3) | TRUE | `tz.go#parseTZ`, `#validTZ`, `maxTZLen = 64`. | none |
| 4 | The `tz` check runs before the viewer is examined (rule 4) | TRUE | `handleGetDashboard`: `parseTZ` is the first statement after reading the viewer; `TestDashboard_TZ` has a requester case with `400`. | none |
| 5 | No actor: `401 unauthorized` (rule 5) | TRUE | `ticket.ActorOf` returns false for another kind or a nil id; the handler answers `401` "authentication required". | none |
| 6 | Visibility by kind and `Scope.Enforced` (rule 6) | TRUE | `visibility.go#TicketVisibility`. | none |
| 7 | Staff: the trend runs first; `22023` maps to `ErrUnknownTimeZone`, answered `400` "unknown time zone" (rule 7) | TRUE | `handleGetDashboard`; `ticketstore.go#localToday`. | none |
| 8 | A requester runs no trend, so an unknown zone is `200` (rule 8) | TRUE | The trend is inside `if staff`; `TestDashboard_TZ` case "a requester runs no trend". | none |
| 9 | `sla_enabled` read once; failure is logged and read as off (rule 9) | TRUE | `slog.WarnContext`, `slaOn = false`. | none |
| 10 | `availableQueueOpen` (rule 10) | TRUE | `doors.go` line 443; `Service.AvailableQueueAllowed`. | none |
| 11 | Any store failure, or a refusal from `AllowedForViewer` or `ResolveQueue`, is `500 internal_error` (rule 11) | TRUE | Every such branch calls `fail(err)`. | none |
| 12 | `Cells` per role and SLA toggle, in order; each with `ExcludeClosed` (rules 12, 13) | TRUE | `cells.go#Cells`. The table's scopes and filters match line by line; `lib/dashboard.ts#QUEUE_CELLS` has the six links and labels as listed. | none |
| 13 | `ExcludeClosed` excludes only Closed, at `tickets.sql:455` (rule 14) | TRUE | Lines 455 to 456: `NOT exclude_closed OR t.status_id IS DISTINCT FROM (... name = 'Closed' AND kind = 'system')`. | none |
| 14 | `tickets.sql` holds 11 visibility blocks in nine queries, named (rule 19) | TRUE | `grep` for `-- visibility: begin` gives 11: `ListTicketsFiltered` 1, `CountTicketsFiltered` 1, `TicketVolumeByDay` 2, `KPIPeriod` 2, and one each in the five other KPI queries. This agrees with the 13 occurrences of the scoped predicate in the same nine queries that [[viewer-layer]] rule 38 records: the two extra are the unmarked copies in the `reply_hits` arm of the list (line 323) and of the count (line 581). | Recommended, not required: add one sentence saying so (see below). |
| 15 | `CountTicketsFiltered` is the list with `count(*)` and no `ORDER BY`; the drift test, no database (rule 18) | TRUE | `dashboard_sql_test.go#checkDashboardSQL` builds `want` from the list's text and compares every marked block with the list's one block. Run: passes, with its seven drift cases. | none |
| 16 | `CountFilteredAt` forces `SearchReplies` false; `countParams` carries all but direction, limit, offset (rule 17) | TRUE | `ticketstore.go` lines 961 to 972 and 1039. | none |
| 17 | `queues` is never `null` (rule 20) | TRUE | `resp.Queues = []dashboardQueue{}` before the loop. | none |
| 18 | "Open" for attention: every status but the Resolved and Closed system statuses, active or not (rule 22) | TRUE | `dashboardAttention`: `st.Kind == StatusKindSystem && (name Resolved or Closed)`. | none |
| 19 | Base filter and the four reasons, their scopes, sorts and conditions (rule 23) | TRUE | `base` and `reasons` in `dashboardAttention`: limit `AttentionLimit`, `SortCreated` ascending; `reopened` sets `ReopenedAfter = now − ReopenedWindow` and `SortUpdated` descending. | none |
| 20 | `AllowedForViewer` is not called on attention filters (rule 24) | TRUE | Only `ResolveQueue` is called in that loop. | none |
| 21 | `ReopenedAfter` at `tickets.sql:485`; 7 × 24 hours (rule 25) | TRUE | Line 485; `ReopenedWindow = 7 * 24 * time.Hour`. | none |
| 22 | `PickAttention`: first appearance wins, stops at five, never `nil` (rule 27) | TRUE | `attention.go#PickAttention` starts from `[]AttentionItem{}`. | none |
| 23 | `Since` rule; sent in UTC (rule 28) | TRUE | `attention.go#since`; `it.Since.UTC()`. | none |
| 24 | Rows are shaped by one `ticketViews` call and `viewerJSON` (rule 29) | TRUE | `dashboardAttention` tail. | none |
| 25 | Trend: only actor and visibility; `today − 29` to `today`; 30 rows (rules 31 to 33) | TRUE | `Store.VolumeByDay`: `Priorities: []string{}`, no category or group; `today.Add(-29)`. | none |
| 26 | `since_at`, `until_at` and the half-open range, at `tickets.sql:805` (rule 34) | TRUE | Lines 805 to 806, 837, 868. | none |
| 27 | Resolved uses `COALESCE(resolved_at, closed_at)` (rule 35) | TRUE | Line 839 and 868. | none |
| 28 | `generate_series` at `tickets.sql:871` (rule 36) | TRUE | Line 871. | none |
| 29 | `tz` only as a bind parameter of `AT TIME ZONE` (rule 38) | TRUE | `LocalToday` at line 787; every use in `TicketVolumeByDay` is `sqlc.arg(tz)::text` after `AT TIME ZONE`. | none |
| 30 | Page: query key `['dashboard', tz]`, 60 seconds, refetch on focus (rule 39) | TRUE | `DashboardPage.tsx` lines 65 to 68. | none |
| 31 | Strip: `nav` named by its heading, 2, 3 and 5 columns, 44 px on a coarse pointer, tones (rules 42 to 44) | TRUE | `QueueStrip.tsx`: `aria-label={heading}`, `grid-cols-2 sm:grid-cols-3 lg:grid-cols-5`, `pointer-coarse:min-h-11`, `countTone`; the link target is `parseTicketSearch(addressSearch(c.href))`. | none |
| 32 | `fmtAgo` (rule 46) | TRUE | `format.ts` lines 86 to 96: `!(secs >= 60)` is "just now", which covers a future instant and `NaN`. | none |
| 33 | Health card: five items, order, conditions, links (rule 49) | TRUE | `adminHealth.ts#adminHealthItems`, item by item. | none |
| 34 | Health card states (rule 50) | TRUE | `AdminHealthCard.tsx`: `return null` until both have data; "No problems to report."; "Health checks could not be loaded."; the settings query key is `['admin', 'settings']`. | none |

Also confirmed without a row: the response type (`dashboardResponse`, `DayVolume` with `json:"date"`), migration 000068 line 14, the twelve `TestDashboard_*` functions, the seven `TestVolumeByDay_*` functions, and edge cases 1, 2, 3 and 9 against the test bodies.

## Diagram

The sequence matches `handleGetDashboard`: `parseTZ`, `ActorOf` and visibility, the trend for staff, `SLAEnabled` and `availableQueueOpen`, the cell loop, then attention. Nothing to fix.

## Gaps a rebuilder would have to guess

1. The scoped predicate appears 13 times in the nine queries, not 11: the list and the count each carry one more copy in the `reply_hits` arm, outside the markers. The drift test holds the count's copy to the list's (whole-text comparison) but compares the list's arm copy with nothing; the comment at `tickets.sql` lines 300 to 302 says a store test covers it. Recommended sentence for rule 19: "The scoped predicate also appears, unmarked, in the `reply_hits` arm of `ListTicketsFiltered` and of `CountTicketsFiltered`, so it occurs 13 times in these nine queries; see [[viewer-layer]] rule 38."
2. The `reopened` list is limited to five before de-duplication, like the others, so a reopened ticket beyond the five newest never shows even when earlier reasons gave fewer than five rows.
3. `IncludeInternal` is set from `v.IsStaff()` on the attention base filter; it is true there only because the caller is staff.

## Open questions in the note

All four are real. DESIGN.md does name `Server.TicketVisibility` (Dashboard, "One request, one rule"), and no such method exists in `internal/server`; it does name `text-red-600` and `text-amber-700` in the Layout paragraph; `docs/upgrade-notes-1.3.0.md` does say "up to four things" while the code and DESIGN have five. The `500` for a refused cell filter is as the code reads.

## Required fixes

None. The sentence in gap 1 is recommended.

## What I could not check

- No database-backed test was run: the `TestDashboard_*`, `TestVolumeByDay_*` and `TestCountFiltered_*` tests were read, not run.
- The frontend tests were not run; their titles are checked by the checker.
