---
title: "Review: kpi-reports"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: kpi-reports

Accuracy review of [[kpi-reports]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. `TestSQL_DashboardQueriesShareTheListRule` (no database) was run and passes. Two expressions were evaluated in Postgres with a bare `SELECT` (no table read): the cast in time to resolve and the age of a ticket created after `now`.

## Verdict

**PASS WITH FIXES.** 37 claims checked: 0 wrong, 3 imprecise, 0 unverifiable.

The queries, the periods, the check order, the comparison rules and who may see what are as the note says. The fixes are one citation that names the wrong test, one pointer to the wrong rules, and one count in the rebuild checklist.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Route chain `RequireRole(admin, staff)`, `RequireMFA`, `RequireResource(tickets)`, `BuildViewer` (rule 1) | TRUE | `server.go` lines 964 to 966. | none |
| 2 | Capability row `reports.kpi`: staff and admin only; no tool (rule 2) | TRUE | `table.go` line 203 (`no, no, no, no, y, y`); `routes.go` line 113. | none |
| 3 | Every KPI query carries the list's visibility block, filled by `filterParams` (rule 3) | TRUE | `kpi.go#Store.kpiScope` calls `filterParams` with the actor and visibility; all seven queries that read tickets (six `KPI*` and `TicketVolumeByDay`) carry the marked block, nine blocks in all. With the list's and the count's that is the 11 marked blocks of [[dashboard]] rule 19, and the 13 scoped-predicate occurrences in nine queries of [[viewer-layer]] rule 38. The drift test passes. | none |
| 4 | Check order, seven steps (rule 5) | TRUE | `handleGetKPI`: `parseTZ`, `ParseQuery`, `TicketVisibility`, `now` then `reports.Today` (`400` for `ErrUnknownTimeZone`, else `500`), `query.Period`, `SLAEnabled`, `reports.KPI`. `TestKPI_ChecksRunInOrder` has the three pairs. | none |
| 5 | `ParseQuery` parameters; empty is absent (rule 6) | TRUE | `query.go#ParseQuery`. It also copies `tz` into the query; the handler overwrites it. | none |
| 6 | `ParseQuery` failure order and messages (rule 7) | TRUE | Same function, in the order listed; `invalid` builds a `FilterError` of kind `FilterInvalid`. | none |
| 7 | The count limit counts repeats; duplicates kept once; sorted (rule 8) | TRUE | `len(values) > maxPriorities` (4) on the non-empty values, before validity; `slices.SortFunc` then `slices.Compact`. | none |
| 8 | `ParseDay` (rule 9) | TRUE | `time.Parse("2006-01-02", s)`. | none |
| 9 | `Period`: default 30 days ending today; three refusals in order; 366 allowed; a future `to` allowed (rule 10) | TRUE | `query.go#Query.Period`; `DefaultDays = 30`, `MaxDays = 366`, `earliestFrom` 1970-01-01. | none |
| 10 | `Previous` and `Days` (rule 12) | TRUE | `period.go`. | none |
| 11 | Range tests, `since_at`, `until_at` at `tickets.sql:892` (rule 13) | TRUE | Lines 892 to 893; lines 924 and 969 to 970. | none |
| 12 | Time to resolve: `GREATEST(0, ... − sla_paused_seconds)`, median and p90 rounded (rule 16) | TRUE | Lines 926 to 927 and 974 to 975. The elapsed time is `EXTRACT(EPOCH FROM ...)::bigint`, which rounds to the nearest second (1.6 seconds gives 2 in Postgres); the note's "in whole seconds" does not say rounded. See gap 1. | none |
| 13 | First response: the record with the earliest `first_response_at`, ties by `id`, among `started_at IS NULL` records with both values set; superseded count (rule 17) | TRUE | Lines 936 to 938: `array_agg(... ORDER BY r.first_response_at, r.id) FILTER (...)[1]`, with no test of `superseded_at`. | none |
| 14 | SLA attainment: tracked by a current record; breach flags read every record (rule 18) | TRUE | Lines 933 to 935 and 978 to 981. | none |
| 15 | Reopen rate (rule 20) | TRUE | Line 928 (`t.reopen_count > 0`); `service.go#measures`: `Rate(r.Reopened, r.Resolved)`. | none |
| 16 | Percentile is 0 over no rows in SQL and `nil` in the store (rule 21) | TRUE | `COALESCE(round(percentile_cont(...)), 0)`; `kpi.go#secondsIf`. | none |
| 17 | `Rate` (rule 22) | TRUE | `rate.go`: `nil` when `d == 0`; `round4`. | none |
| 18 | The three filters on every query, the snapshots included (rules 23, 24) | TRUE | The same three lines follow every block, for example lines 921 to 923, 1105 to 1107, 1143 to 1145, 1179 to 1181. | none |
| 19 | `filters` echo (rule 25) | TRUE | `kpiResponseOf`: `filterPriority` is `[]` when nil. | none |
| 20 | `by_category` order: count descending, then name (rule 27) | TRUE | Line 1028 and `service.go#categories`. | none |
| 21 | `by_priority` always four rows (rule 28) | TRUE | `service.go#priorities` over `PriorityOrder`. | none |
| 22 | Backlog: age expression, four buckets, negative age is 0 (rule 29) | TRUE | Line 1078; `buckets.go` (`max(r.Days, 0)`). In Postgres the expression gives −1 for a ticket created five minutes after `now`, so the query can return 33 rows, not "at most 32"; Go puts the −1 row in `0_2`. See gap 2. | none |
| 23 | Workload rows, the `null` row, names (rule 31) | TRUE | Lines 1116 to 1118 and 1152 to 1154 (`LEFT JOIN`). | none |
| 24 | Workload order and the two totals (rule 32) | TRUE | `service.go#holders` (nil id last, then count, then name); `total(byAssignee)`; the backlog sum of the buckets. | none |
| 25 | `as_of` is the handler's one `now`, in UTC (rule 33) | TRUE | `now.UTC()` passed to `kpiResponseOf`. | none |
| 26 | One snapshot: `filterParams` outside, then eight statements in the stated order (rule 34) | TRUE | `Store.KPI`; `tx.go#InSnapshot` (`sql.LevelRepeatableRead`, `ReadOnly: true`, always rolled back). | none |
| 27 | `InSnapshot` with a nil database runs without a transaction (rule 35) | TRUE | `if db == nil { return fn(q) }`. | none |
| 28 | `Compared`: nine measures, order and kinds (rule 37) | TRUE | `compare.go#Compared`. | none |
| 29 | `Compare` rules (rule 38) | TRUE | `compare.go#Compare`, case by case. | none |
| 30 | `/reports` guard; sidebar item (rule 39) | TRUE | `router.tsx#requireStaff` redirects a `user` to `/dashboard`; `Layout.tsx` line 364. | none |
| 31 | Query key, 60 seconds, a `400` is not retried (rule 41) | TRUE | `ReportsPage.tsx` lines 64 to 69 (other failures are retried once, after 300 ms). | none |
| 32 | Seven cards and their empty texts; the SLA-off line (rules 43, 44) | TRUE | `kpi.ts` lines 461 to 561 and `SLA_OFF_LINE`. | none |
| 33 | CSV: header, 16 period rows, the nine change values, order of the rest (rule 48) | TRUE | `kpi.ts#kpiCsv`, `PERIOD_ROWS` (16 entries, 9 with `change`), `CSV_HEADER`. | none |
| 34 | Edge case 18 and the formula half of rule 49, cited to the test "quotes a field with a comma, a quote or a line break, doubling the quotes" | IMPRECISE (citation) | The behaviour is right (`formulaSafe`: `/^[=+\-@\t\r]/` on the key and the label). The cited test checks quoting only. The test that pins the prefix is the `it.each` block titled `prefixes a label that starts with %s`, whose title is a template and cannot be cited by title. | See fix 1. |
| 35 | Image export limits: twice the size, once past 16,384 px; 2 × 1024 × 1024 characters (rule 51) | TRUE | `exportImage.ts`: `MAX_SIDE = 16384`, `MAX_URL = 2 * 1024 * 1024`, repaint at 1, then throw. | none |
| 36 | "Errors: the `400` messages in rules 3–10" (Interfaces) | IMPRECISE | Rules 3 and 4 are scope rules with no `400`. The messages are in rules 5, 7 and 10. | "rules 3–10" -> "rules 5, 7 and 10" |
| 37 | Rebuild checklist: "the seven KPI SQL statements (plus the generalised `TicketVolumeByDay`)" | IMPRECISE | There are six `KPI*` queries (`KPIPeriod`, `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee`, `KPIOpenByGroup`) and `LocalToday`. Seven is right only if `LocalToday` is counted, and it carries no visibility block, so "each with the list's visibility block" is not true of it. | See fix 3. |

The test inventories under "Tests that pin it" were counted: 12 in `kpi_period_test.go`, 9 in `kpi_open_test.go`, 2 in `kpi_plan_test.go`, 11 `TestKPI_*` in `handler_reports_test.go`, 9 `TestService*` in `service_test.go`, 8 in `ticketstore_volume_range_test.go`. All match.

## Diagram

The sequence matches the handler and `Store.KPI`. The `LocalToday` call is drawn as `SELECT now AT TIME ZONE tz`; the query is `(now AT TIME ZONE tz)::date` with `now` as a parameter. Nothing to fix.

## Gaps a rebuilder would have to guess

1. Time to resolve rounds the elapsed seconds to the nearest second before it subtracts the pause (the `::bigint` cast). A rebuilder who truncates differs by one second on some tickets.
2. `KPIOpenByAge` can return a row with age −1 (a ticket created after `now`), so 33 rows are possible; the Go code relies on `max(days, 0)`.
3. `by_category` joins `categories` with an inner join, and the Go sort is stable over the SQL order, so equal counts and equal names keep the SQL's third key, `category_id`.
4. The workload queries have no `ORDER BY`; all ordering is in `holders`, and two rows with the same count where one name is `null` (a missing user row) keep the database's order.
5. A failure other than `400` is retried once by the page before the error shows.

## Open questions in the note

All three are real. DESIGN.md line "3. `s.TicketVisibility(ctx, actor)` → `500` on failure" is there, and the code's step cannot fail. `TestParseQuery` has the case "too many beats an invalid one". `kpiScope` does run before `InSnapshot`.

## Required fixes

1. Edge case 18: replace the `test:` citation with `(src: frontend/src/lib/kpi.ts#kpiCsv)` and add below it: "> [!question] The test that pins this has a title built from a template (`prefixes a label that starts with %s` in `frontend/src/lib/kpi.test.ts`), which a `test:` citation cannot name." In rule 49 keep the quoting test for the quoting half only.
2. Interfaces, old: "the `400` messages in rules 3–10" -> new: "the `400` messages in rules 5, 7 and 10".
3. Rebuild checklist, old: "write the seven KPI SQL statements (plus the generalised `TicketVolumeByDay`) each with the list's visibility block" -> new: "write `LocalToday` and the six `KPI*` statements (plus the generalised `TicketVolumeByDay`); every statement that reads tickets carries the list's visibility block".

## What I could not check

- No database-backed test was run: the store and REST tests were read, not run.
- The image export beyond its limits (`readBoxes`, `inlineSvg`, the context strip) was not traced.
- The frontend and Playwright tests were not run.
