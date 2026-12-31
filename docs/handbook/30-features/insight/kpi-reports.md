---
title: KPI reports
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/report/**
  - backend/internal/server/handler_reports.go
  - backend/internal/server/tz.go
  - backend/internal/database/ticketstore/kpi.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/internal/database/tx.go
  - backend/queries/tickets.sql
  - frontend/src/pages/ReportsPage.tsx
  - frontend/src/components/reports/**
  - frontend/src/components/charts/**
  - frontend/src/lib/kpi.ts
  - frontend/src/lib/saveFile.ts
  - frontend/src/lib/format.ts
  - frontend/src/api/reports.ts
design_sections:
  - "KPI reports"
migrations: []
openapi_tags: [Tickets]
aliases: [reports, KPIs, kpi report, reports page]
---
# KPI reports

The **Reports** page (`/reports`) shows staff and administrators how the desk is doing over a period of local calendar days: tickets created and resolved, time to resolve, time to first response, SLA attainment, reopen rate, backlog by age and workload by person and group, each compared with the previous period of the same length. One endpoint, `GET /api/v1/reports/kpi`, computes every number live on the server, over only the tickets the caller could open, in one read-only snapshot. Nothing new is recorded: the reports read `tickets` and `sla_records` and add no table, no migration and no setting. The browser formats the numbers, draws the charts and builds the CSV and PNG downloads.

**Spec:** `DESIGN.md`, section "KPI reports". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: `GET /api/v1/reports/kpi` (parameters, check order, response), the measure definitions and their SQL, the period and comparison rules, scope enforcement, the `report` domain package, the store's snapshot, the Reports page, its CSV and image export.
Out: the shared `tz` check, the `TicketVolumeByDay` query, `tickets_done_at_idx` and the visibility-block drift test, which are described in [[dashboard]]. Ticket visibility and scope enforcement themselves, in [[viewer-layer]] and [[groups-and-scope]]. SLA records, their stamps and the frozen readings, in [[sla-tracking]]. The reopen counter, in [[ticket-lifecycle]]. Copy recipients, in [[copy-recipients]]: the reports never count a ticket because the caller is copied on it (rule 3). Why no `Blob` is used, in [[attachment-download-only]].

## Concepts

- **Period**: an inclusive run of local calendar days, `from` to `to`, in the caller's zone `tz`. It begins at local midnight at the start of `from` (`since_at`) and ends at local midnight after `to` (`until_at`).
- **Previous period**: the period of the same number of days that ends the day before `from`.
- **Finish instant**: `COALESCE(resolved_at, closed_at)`. A ticket is **finished in the period** when its finish instant is in `[since_at, until_at)`. A reopened ticket has neither column set until it finishes again.
- **Open now**: a ticket whose finish instant is NULL.
- **Tracked**: a finished ticket that has at least one current SLA record (`superseded_at IS NULL`). See [[data-sla#sla_records]].
- **Period measure**: computed for both periods (created, resolved, time to resolve, first response, SLA, reopen). **Snapshot measure**: computed "now", for the current request only (backlog, workload).
- **Change**: the server's period-over-period comparison of one measure: a `kind` (`relative` or `points`), a `state` and a `value`.
- **Visibility block**: the list query's visibility clause, copied into every KPI query. See [[dashboard]] and [[glossary#Ticket scope enforcement]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | reads: visibility columns, `category_id`, `priority`, `assignee_user_id`, `assignee_group_id`, `created_at`, `resolved_at`, `closed_at`, `sla_paused_seconds`, `reopen_count` (the visibility columns are `reporter_user_id`, `assignee_user_id`, `assignee_group_id`, `category_id` and `type_id`) | [[data-tickets#tickets]] |
| `sla_records` | reads per finished ticket: `superseded_at`, `started_at`, `first_response_at`, `response_elapsed_at_met_seconds`, `response_breached_at`, `resolution_breached_at` | [[data-sla#sla_records]] |
| `categories` | reads `name` for the created-by-category rows | [[data-catalogue-and-groups#categories]] |
| `groups` | reads `name` for the workload group rows, archived groups (`active` false, migration `000081`) included; `active` is not read | [[data-catalogue-and-groups#groups]] |
| `users` | reads `display_name` for the workload person rows | [[data-identity-and-sessions#users]] |
| `group_members`, `group_scopes` | reads the caller's groups and what they cover (through `filterParams`) | [[data-catalogue-and-groups#group_members]], [[data-catalogue-and-groups#group_scopes]] |
| `settings` | reads `sla_enabled` | [[settings-keys]] |

The reports write nothing. The finished arms use `tickets_done_at_idx` (migration `000068`, added for the dashboard) and the created arms `tickets_created_at_idx`. (src: backend/internal/database/ticketstore/kpi_plan_test.go#TestKPI_EveryArmCanUseItsIndex)

## Rules

### Access

1. `GET /api/v1/reports/kpi` is mounted in the API router with `RequireRole(admin, staff)`, `RequireMFA`, `RequireResource(tickets)` and `BuildViewer`. A requester gets `403`; an API key or OAuth client needs `tickets:read`. (src: backend/internal/server/server.go#Server.buildRouter) (spec: DESIGN.md, section "KPI reports") (test: backend/internal/server/handler_reports_test.go#TestKPI_RequesterIsRefused) (test: backend/internal/server/handler_reports_test.go#TestKPI_NeedsTicketsRead) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
2. In the capability table the `reports.kpi` row is refused to Anonymous, Guest, Requester and CC and allowed for Staff and Admin; no MCP tool is declared for it. `RouteCaps` maps `GET /api/v1/reports/kpi` to that row. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/routes.go#RouteCaps)
3. Every KPI query carries the list query's visibility block, filled from `ticket.TicketVisibility(viewer)` and the store's `filterParams`, exactly as the ticket list fills it. An administrator counts every ticket; staff count every ticket while `ticket_scope_enforced` is off, and with it on only the tickets their scope admits (reported by them, assigned to them or one of their groups, or in a Category or Type their groups cover). (src: backend/internal/server/handler_reports.go#Server.handleGetKPI) (src: backend/internal/database/ticketstore/kpi.go#Store.kpiScope) (spec: DESIGN.md, section "KPI reports") (test: backend/internal/server/handler_reports_test.go#TestKPI_ScopeEnforcementNarrowsEveryNumber)
   The visibility block has three arms (everything; the requester arm, `reporter_only`, with its copy clause `exclude_reported` and `copied_ticket_ids` from migration `000079`; and the scoped arm). Only the first and third are reachable here: the route admits staff and administrators only, so `reporter_only` is false, and `filterParams` binds `exclude_reported` false and an empty `copied_ticket_ids` because the report's filter has no `Relation` and copies off (`Filter.TakesReported`, `Filter.TakesCopied`). See [[copy-recipients]] and [[dashboard]] rule 21. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/internal/domain/ticket/filter.go#Filter.TakesCopied)
4. Scope narrows every number: the period measures, the daily series, the breakdowns, the backlog and the workload. `KPIPeriod` and `TicketVolumeByDay` each carry the block twice (their created arm and their finished arm); `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee` and `KPIOpenByGroup` once. (src: backend/queries/tickets.sql:945) (src: backend/queries/tickets.sql:993) (src: backend/queries/tickets.sql:1053) (src: backend/queries/tickets.sql:1141) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPI_Visibility) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_Visibility)

### Parameters and check order

5. `handleGetKPI` runs its checks in this order, and the first failure answers:
   (1) `parseTZ` (the dashboard's function): `400 bad_request` "invalid tz" (an absent or empty `tz` is `UTC`; otherwise the first `tz` value must be at most 64 bytes of `A-Z a-z 0-9 _ + - /`, so a NUL byte, a space or any non-ASCII byte is refused here; Postgres, not this check, says whether the name exists);
   (2) `report.ParseQuery`: `400 bad_request` with its message;
   (3) visibility from the viewer (no failure path);
   (4) `now` is read once, then `reports.Today(tz, now)`: `400` "unknown time zone" for `ErrUnknownTimeZone`, `500` otherwise;
   (5) `query.Period(today)`: `400` with its message;
   (6) `SLAEnabled`: an error is logged and read as false;
   (7) `reports.KPI`: `500 internal_error` "an internal error occurred" on failure (the cause is logged as "kpi report"), otherwise `200`.
   (src: backend/internal/server/handler_reports.go#Server.handleGetKPI) (src: backend/internal/server/tz.go#parseTZ) (src: backend/internal/server/tz.go#validTZ) (spec: DESIGN.md, section "KPI reports") (test: backend/internal/server/handler_reports_test.go#TestKPI_ChecksRunInOrder)
6. `ParseQuery` reads `from`, `to`, `category_id`, `priority` (repeatable) and `assignee_group_id`; an empty value is the same as an absent one, and any other parameter is ignored. (src: backend/internal/domain/report/query.go#ParseQuery) (test: backend/internal/domain/report/query_test.go#TestParseQuery) (test: backend/internal/server/handler_reports_test.go#TestKPI_BadRequests)
7. `ParseQuery` checks in this order and returns the first failure as a `*ticket.FilterError` of kind `FilterInvalid`, which `writeFilterError` answers `400 bad_request`: `from` and `to` not both present or both absent, "from and to go together"; `from` not `YYYY-MM-DD`, "invalid from"; `to` not `YYYY-MM-DD`, "invalid to"; `category_id` not a UUID, "invalid category_id"; more than four non-empty `priority` values, "too many priority values"; a `priority` not one of `critical`, `high`, `medium`, `low`, "invalid priority"; `assignee_group_id` not a UUID, "invalid assignee_group_id". (src: backend/internal/domain/report/query.go#ParseQuery) (src: backend/internal/server/handler_tickets.go#writeFilterError) (test: backend/internal/domain/report/query_test.go#TestParseQuery)
8. The priority count limit counts repeats, so five values that are all `low` are "too many priority values", and five values of which one is invalid are too many too, not "invalid priority", because the count is checked before the values; within the limit a repeated value is kept once, and the list is sorted critical, high, medium, low. (src: backend/internal/domain/report/query.go#ParseQuery) (src: backend/internal/domain/report/query.go#PriorityOrder) (test: backend/internal/domain/report/query_test.go#TestParseQuery) (test: backend/internal/server/handler_reports_test.go#TestKPI_BadRequests)
9. `ParseDay` accepts only `YYYY-MM-DD` that `time.Parse` accepts, so `2026-02-29`, `2026-6-5`, a leading space and a timestamp are refused. A `Day` is held as `00:00 UTC` of the date. (src: backend/internal/domain/report/day.go#ParseDay) (test: backend/internal/domain/report/day_test.go#TestParseDay)
10. `Query.Period(today)`: both dates absent is `DefaultDays` (30) ending today. Otherwise, in order: `from` after `to` is "from must not be after to"; `from` before 1970-01-01 is "from is too early"; more than `MaxDays` (366) days, both ends counted, is "the range is longer than 366 days". A `to` after today is allowed; its future days count zero. (src: backend/internal/domain/report/query.go#Query.Period) (spec: DESIGN.md, section "KPI reports") (test: backend/internal/domain/report/query_test.go#TestQueryPeriod) (test: backend/internal/server/handler_reports_test.go#TestKPI_Periods)
11. "Today" is the date of `now` in `tz` as Postgres computes it (`LocalToday`), so the server needs no time-zone database. An unknown zone fails there (SQLSTATE `22023` mapped to `ticket.ErrUnknownTimeZone`), before any KPI query runs. (src: backend/internal/database/ticketstore/ticketstore.go#Store.Today) (src: backend/internal/database/ticketstore/ticketstore.go#localToday) (test: backend/internal/server/handler_reports_test.go#TestKPI_TZ) (test: backend/internal/database/ticketstore_volume_range_test.go#TestToday_UnknownZone)
12. `Period.Days` counts both ends; `Period.Previous` is the same number of days ending the day before `from`. (src: backend/internal/domain/report/period.go#Period.Previous) (test: backend/internal/domain/report/period_test.go#TestPeriodPrevious) (test: backend/internal/domain/report/period_test.go#TestPeriodDays)

### Period measures

13. Every range test is `>= since_at AND < until_at`, with `since_at = from_day::timestamp AT TIME ZONE tz` and `until_at = (to_day + 1)::timestamp AT TIME ZONE tz`; a change to or from summer time is still whole local days. (src: backend/queries/tickets.sql:939) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_LocalDayBoundaries)
14. **Created** is the count of tickets whose `created_at` is in the period. (src: backend/queries/tickets.sql:942) (spec: DESIGN.md, section "KPI reports")
15. **Resolved** is the count of tickets finished in the period. A ticket resolved and later closed finished when it was resolved; one closed without being resolved finished when it was closed; one reopened and not yet finished again is not counted. (src: backend/queries/tickets.sql:1022) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_TimeToResolve)
16. **Time to resolve** for one ticket is `GREATEST(0, (finish instant − created_at) in whole seconds − sla_paused_seconds)`: Pending time is subtracted, time in Resolved before a reopen is included, and the clock starts at creation. The response carries the median (`percentile_cont(0.5)`) and the 90th percentile (`percentile_cont(0.9)`), each rounded to whole seconds, and `count` = resolved. The elapsed seconds are rounded to the nearest second by the `::bigint` cast before the pause is subtracted, so a rebuilder who truncates differs by one second on some tickets. (src: backend/queries/tickets.sql:976) (src: backend/queries/tickets.sql:1027) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_TimeToResolve)
17. **First response** for one finished ticket is the `response_elapsed_at_met_seconds` of its record with the earliest `first_response_at` (ties by `id`) among records with `started_at IS NULL`, `first_response_at` set and a frozen reading set; superseded records count. A record a reopen started is not read. A ticket without such a record is not in the population. The response carries the median and the `count`. (src: backend/queries/tickets.sql:986) (src: backend/queries/tickets.sql:1029) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_FirstResponse)
18. **SLA attainment** counts only tracked tickets (at least one record with `superseded_at IS NULL`). A tracked ticket is response-met when none of its records, superseded ones included, has `response_breached_at`; resolution-met likewise with `resolution_breached_at`; met when both hold. A ticket with only superseded records is neither tracked nor breached. Rates are met / tracked. (src: backend/queries/tickets.sql:983) (src: backend/queries/tickets.sql:1031) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_SLAAttainment)
19. The SLA figures are computed from the records that exist whether `sla_enabled` is on or off; the response only reports the toggle as `sla_enabled`. (src: backend/internal/server/handler_reports.go#Server.handleGetKPI) (test: backend/internal/server/handler_reports_test.go#TestKPI_SLAFiguresAreComputedWhileTrackingIsOff)
20. **Reopen rate** is the number of finished tickets with `reopen_count > 0` over resolved, so it lies between 0 and 1. (src: backend/queries/tickets.sql:978) (src: backend/queries/tickets.sql:1035) (src: backend/internal/domain/report/service.go#measures) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_Reopened)
21. `percentile_cont` over no rows is NULL, which sqlc cannot type, so the SQL returns 0 there and the store turns a median or percentile into `nil` when the count beside it (resolved, or first-response count) is 0. (src: backend/internal/database/ticketstore/kpi.go#secondsIf) (test: backend/internal/server/handler_reports_test.go#TestKPI_NullsWhereThereIsNoData)
22. `report.Rate(n, d)` is `nil` when `d` is 0 and otherwise `n/d` rounded to four decimal places (`math.Round(v·10000)/10000`, a result of zero written as `+0`). (src: backend/internal/domain/report/rate.go#Rate) (test: backend/internal/domain/report/rate_test.go#TestRate)

### Filters

23. The three filters (`category_id`, `priority`, `assignee_group_id`) apply to every query, the snapshots included, on the ticket's current values, written as the list writes them (NULL or an empty array is unfiltered). A UUID that names nothing matches nothing and gives zeros, not `404`. (src: backend/queries/tickets.sql:971) (src: backend/queries/tickets.sql:1019) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPI_FiltersNarrowTheSnapshotsToo) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_FiltersSeeTheCurrentValues) (test: backend/internal/server/handler_reports_test.go#TestKPI_FiltersAreEchoedAndApplied)
24. `category_id` is compared with `tickets.category_id`, so it covers every type and item of that category; two priorities are ORed; the three filters are ANDed. An `assignee_group_id` that names an archived group (migration `000081`) is a filter like any other: the SQL does not test `groups.active`. (src: backend/queries/tickets.sql:971) (src: backend/queries/tickets.sql:1019) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_EveryFilterNarrows)
25. `filters` in the response echoes what was applied: `category_id` and `assignee_group_id` as the UUID or `null`, `priority` as the sorted list, `[]` when none. (src: backend/internal/server/handler_reports.go#kpiResponseOf) (test: backend/internal/server/handler_reports_test.go#TestKPI_FiltersAreEchoedAndApplied) (test: backend/internal/server/handler_reports_test.go#TestKPI_ResponseShape)

### Breakdowns and snapshots

26. `volume.days` is `TicketVolumeByDay` over the current period with the filters: one row per day, oldest first, zeros included. Its created and resolved sums equal the period's `created` and `resolved`. (src: backend/internal/database/ticketstore/kpi.go#kpiVolume) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPI_OneSnapshotIsConsistent)
27. `volume.by_category` holds the categories with tickets created in the period, named as they are now (archived categories too), ordered count descending then name. The SQL orders by count descending, name, then `category_id`; the Go sort is stable and compares count, then name as bytes (`strings.Compare`, not the database's collation), so `category_id` decides only between two categories with the same count and the same name. (src: backend/queries/tickets.sql:1084) (src: backend/internal/domain/report/service.go#categories) (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPICreatedByCategory_NamesAreCurrentAndArchivedCategoriesCount)
28. `volume.by_priority` always has four rows, critical, high, medium, low, zeros included. (src: backend/internal/domain/report/service.go#priorities) (test: backend/internal/domain/report/service_test.go#TestServiceKPI_NothingIsStillFourPrioritiesAndFourBuckets)
29. **Backlog**: `KPIOpenByAge` groups open tickets by `LEAST(floor((now − created_at) / 86400 s), 31)`: ages 0 to 31 give at most 32 rows, and a ticket created after `now` has a negative age (−1 for the next 24 hours) that is a row of its own; the SQL has no lower bound. Go sums the rows into four buckets, `0_2` (0–2 days), `3_7`, `8_30` and `over_30` (31 and more, `max_days` `null`), in that order, with zeros, and counts any negative age as age 0, so it lands in `0_2`. Pending tickets are open. (src: backend/queries/tickets.sql:1137) (src: backend/internal/domain/report/buckets.go#BacklogBuckets) (src: backend/internal/domain/report/buckets.go#Buckets) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPIOpenByAge_Boundaries) (test: backend/internal/domain/report/buckets_test.go#TestBuckets)

> [!question] The comment above `KPIOpenByAge` reads: "The open tickets now (no finish instant: by the invariant migration 000028 repaired, exactly the tickets not in a Resolved or Closed system status) by whole days of age, capped at 31, so at most 32 rows; report.BacklogBuckets are applied to them in Go. Visibility block and filters are KPIPeriod's." DESIGN.md, section "KPI reports", says of the same query: "`KPIOpenByAge :many`: `LEAST(floor(EXTRACT(EPOCH FROM sqlc.arg(now) - t.created_at) / 86400), 31)::int AS age_days, count(*)` over open tickets (`COALESCE(t.resolved_at, t.closed_at) IS NULL`), grouped by it: at most 32 rows." The SQL caps the age above only, so a ticket created after `now` adds a row of age −1 (or lower) to the 32 that ages 0 to 31 give; `TestKPIOpenByAge_Boundaries` creates one and asserts at most 32 rows over its fixture, which has eight.

30. Open now (finish instant NULL) is the same set as "not in a Resolved or Closed system status" on the store test's fixture. (src: backend/queries/tickets.sql:1170) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPIOpenNow_IsTheSameSetAsNotResolvedOrClosed)
31. **Workload** counts open tickets per `assignee_user_id` (named by `users.display_name`) and, separately, per `assignee_group_id` (named by `groups.name`). The tickets with no person form one row with `id` and `name` `null`, and likewise for no group. Names are current, deleted and disabled people included. A group's name is read from `groups.name` whether or not the group is archived (migration `000081`): a group that a ticket holds cannot be deleted (`Store.Delete` refuses it and the foreign key is `ON DELETE RESTRICT`), so it is archived and keeps its tickets and can still be a row. (src: backend/queries/tickets.sql:1178) (src: backend/queries/tickets.sql:1217) (src: backend/internal/database/groupstore/groupstore.go#Store.Delete) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPIWorkload) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPIWorkload_NamesOfDeletedAndDisabledPeople)
32. Workload rows are ordered count descending then name, with the `null` row last whatever its count. `workload.total` is the sum of the person rows; `backlog.total` is the sum of the buckets. The workload queries have no `ORDER BY`; all ordering is in Go, so two rows with equal counts where one name is missing keep the database's order. (src: backend/internal/domain/report/service.go#holders) (src: backend/internal/domain/report/service.go#Service.KPI) (test: backend/internal/domain/report/service_test.go#TestServiceKPI_Workload)
33. `backlog.as_of` and `workload.as_of` are the same instant, the `now` the handler read once, in UTC. (src: backend/internal/server/handler_reports.go#Server.handleGetKPI) (test: backend/internal/server/handler_reports_test.go#TestKPI_ResponseShape)

### One snapshot

34. `Store.KPI` first reads the caller's groups and scope rows (`filterParams`, outside the transaction), then runs eight statements in one read-only `REPEATABLE READ` transaction (`database.InSnapshot`), in this order: `KPIPeriod` for the current period, `KPIPeriod` for the previous period, `TicketVolumeByDay`, `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee`, `KPIOpenByGroup`. So the daily series sums to the headline and the workload total equals the backlog total. (src: backend/internal/database/ticketstore/kpi.go#Store.KPI) (src: backend/internal/database/tx.go#InSnapshot) (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPI_OneSnapshotIsConsistent)
35. `InSnapshot` with no `*sql.DB` (a store built on a bare query set) runs the statements without a transaction. (src: backend/internal/database/tx.go#InSnapshot)
36. `LocalToday` runs outside that transaction, at handler step 4. (src: backend/internal/server/handler_reports.go#Server.handleGetKPI) (src: backend/internal/database/ticketstore/ticketstore.go#Store.Today)

### Comparison

37. `report.Compared` lists the nine compared measures in response order: `created`, `resolved`, `time_to_resolve_median`, `time_to_resolve_p90`, `first_response_median` (kind `relative`), then `sla_met_rate`, `sla_response_met_rate`, `sla_resolution_met_rate`, `reopen_rate` (kind `points`). `Service.KPI` fills `measures.change` with one entry for each. (src: backend/internal/domain/report/compare.go#Compared) (test: backend/internal/domain/report/compare_test.go#TestCompared) (test: backend/internal/domain/report/service_test.go#TestServiceKPI_Change)
38. `Compare(cur, prev, kind)` applies the first rule that holds: `cur` nil is `no_current`, value `null`; `prev` nil is `no_previous`, `null`; equal values is `change`, `0`; `relative` and `prev` 0 is `from_zero`, `null`; otherwise `change` with `(cur − prev) / prev` for `relative` or `cur − prev` for `points`, rounded to four places. A count is compared as a number, so a previous count of 0 gives `from_zero` and a previous rate of 0 gives a `points` change. (src: backend/internal/domain/report/compare.go#Compare) (spec: DESIGN.md, section "KPI reports") (test: backend/internal/domain/report/compare_test.go#TestCompare)

### The page

39. `/reports` is guarded by `requireStaff`, which sends a requester to `/dashboard`. The sidebar item **Reports** (a bar-chart icon) is shown to staff and administrators, after the Tickets group and before Admin. (src: frontend/src/router.tsx#requireStaff) (src: frontend/src/components/Layout.tsx#SidebarContent) (test: frontend/src/components/Layout.reports-nav.test.tsx#"is not offered to a requester") (test: frontend/src/components/Layout.reports-nav.test.tsx#"sits after the Tickets group and before Admin")
40. The address holds the page state: `range=7|30|90` (default 30), or `from` and `to` for a custom range, plus `category_id`, `priority` and `assignee_group_id`. The page writes a preset as a number and one priority as a plain value, and two or more priorities as the router's list form. (src: frontend/src/lib/kpi.ts#kpiSearchToRecord) (src: frontend/src/lib/kpi.ts#kpiSearchFromRecord) (test: frontend/src/lib/kpi.test.ts#"writes one priority as a plain value and several as a list") (test: frontend/src/lib/kpi.test.ts#"round-trips every part")
41. The browser turns a preset into explicit dates from its own local date (`localDay`) and always sends `tz` from `Intl.DateTimeFormat().resolvedOptions().timeZone`. The query key is `['reports', 'kpi', params]`, `staleTime` 60 seconds; a `400` is not retried and any other failure is retried once after 300 ms. (src: frontend/src/pages/ReportsPage.tsx#ReportsPage) (src: frontend/src/lib/kpi.ts#toKpiParams) (test: frontend/src/pages/ReportsPage.test.tsx#"asks for the last 30 days ending today in the browser zone, with no filters")
42. A `400` from a custom range is shown under the date inputs and the cards are not drawn; any other failure replaces the cards with "The reports could not be loaded." and **Retry**, and the controls stay. (src: frontend/src/pages/ReportsPage.tsx#ReportsPage) (test: frontend/src/pages/ReportsPage.test.tsx#"shows the server message under the dates when a custom range is refused") (test: frontend/src/pages/ReportsPage.test.tsx#"replaces the cards with one message and Retry, and keeps the controls")
43. `kpiCardModels(resp)` gives seven cards in this order: Time to resolve, First response, SLA attainment, Reopen rate, Volume, Backlog aging, Workload. Each card shows its empty text instead of zeros: "No tickets were resolved in this period." (Time to resolve, Reopen rate), "No ticket resolved in this period had an SLA first response.", "No ticket resolved in this period was tracked by an SLA.", "No tickets were created or resolved in this period." (Volume), "No open tickets." (Backlog, Workload). (src: frontend/src/lib/kpi.ts#kpiCardModels) (test: frontend/src/lib/kpi.test.ts#"has the seven cards in order") (test: frontend/src/pages/ReportsPage.test.tsx#"says what a card lacks instead of showing zeros")
44. While `sla_enabled` is false the First response and SLA attainment cards add the line "SLA tracking is off, so new tickets are not timed. These figures cover tickets timed while it was on." (src: frontend/src/lib/kpi.ts#SLA_OFF_LINE) (test: frontend/src/lib/kpi.test.ts#"adds the one muted line to first response and SLA attainment only")
45. `comparisonText(change, measure)` does no arithmetic but `× 100`: `change` above 0 is "▲ N%" (`relative`, no decimals) or "▲ N pts" (`points`, one decimal), below 0 the same with "▼", exactly 0 "No change"; `from_zero` is "Up from 0 in the previous period"; `no_previous` is "No data for the previous period"; `no_current` shows nothing. The colour is good or bad by the measure's `better` direction in `KPI_MEASURES` (lower for the durations and the reopen rate, higher for the SLA rates, neutral for created and resolved). (src: frontend/src/lib/kpi.ts#comparisonText) (src: frontend/src/lib/kpi.ts#KPI_MEASURES) (test: frontend/src/lib/kpi.test.ts#"lists the nine compared measures with the direction that counts as better")
46. Durations use `fmtDuration(seconds)`: under 60 is "under 1 min", under an hour "N min", under a day "N h M min" (minutes dropped when 0), otherwise "N d M h" (hours dropped when 0, minutes always dropped). (src: frontend/src/lib/format.ts#fmtDuration) (test: frontend/src/lib/format.test.ts#"1 day 30 minutes drops the minutes")
47. The Workload card shows the ten largest rows of each list and **Show all (N)** when there are more; expanded, the button reads **Show top 10**. The `null` rows are named "Nobody" and "No group". (src: frontend/src/components/reports/ReportCard.tsx#WORKLOAD_ROWS) (test: frontend/src/pages/ReportsPage.test.tsx#"shows the ten largest rows of a list and Show all") (test: frontend/src/pages/ReportsPage.test.tsx#"names the two rows of tickets nobody holds")

### Exports

48. **Download CSV** builds the file in the browser from the response on screen (`kpiCsv`): a UTF-8 byte order mark, CRLF line ends, the header `measure,key,label,current,previous,change,unit`, then eight context rows (`period_from`, `period_to`, `previous_from`, `previous_to`, `tz`, `filter_category`, `filter_priority`, `filter_group`, each with its value in the `label` column and the category and group names, or their ids when the name is not known), then the 16 period-measure rows (the nine compared measures plus the counts `time_to_resolve_count`, `first_response_count`, `sla_tracked`, `sla_met`, `sla_response_met`, `sla_resolution_met` and `reopened`) with both periods and the server's change value on the nine compared rows (empty otherwise), then the current period's rows: `created_by_day` for every day, then `resolved_by_day` for every day, `created_by_category`, `created_by_priority`, `backlog`, `workload_person` and `workload_group`, the last two with the `null` rows named "Nobody" and "No group". (src: frontend/src/lib/kpi.ts#kpiCsv) (test: frontend/src/lib/kpi.test.ts#"starts with a byte order mark and ends every line with CRLF") (test: frontend/src/lib/kpi.test.ts#"writes the period measures with both values and the server change in the nine compared rows")
49. In the CSV a key or label that begins with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading `'` (leading spaces and quotes do not hide the `=`, `+`, `-` or `@`), and so does a `=`, `+`, `-` or `@` after a semicolon, tab or line break inside it; a field with a comma, a quote or a line break is quoted with its quotes doubled; numbers are not prefixed, so a negative change stays a number. (test: frontend/src/lib/kpi.test.ts#"leaves a negative change as a number") (src: frontend/src/lib/kpi.ts#kpiCsv) (test: frontend/src/lib/kpi.test.ts#"quotes a field with a comma, a quote or a line break, doubling the quotes") The prefix is applied to the `key` and `label` columns only, before quoting, by `formulaSafe`. (test: frontend/src/lib/kpi.test.ts#"prefixes a label that starts with %s")
50. Files are saved by `saveDataUrl`, which clicks a temporary `<a download>` with a `data:` URL and removes it. No `Blob` and no object URL is made, so the download-only attachment test passes unchanged. Names are `kpis-<from>-to-<to>.csv`, `kpis-<from>-to-<to>.png` for the board and `kpi-<card>-<from>-to-<to>.png` for a card. (src: frontend/src/lib/saveFile.ts#saveDataUrl) (src: frontend/src/lib/kpi.ts#kpiFileName) (test: frontend/src/lib/saveFile.test.ts#"clicks a temporary download link carrying the URL and name, then removes it") (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL")
51. **Download image** repaints the element as the browser laid it out: it reads the boxes, text and inlined chart SVGs of the card or the board (`readBoxes`, `inlineSvg`), adds a context strip below (period, comparison, filters, "Created <date> · <site name>"), and paints a PNG on a canvas at twice the size, or once when a side would exceed 16,384 px. If the data URL is longer than 2 × 1024 × 1024 characters it repaints at × 1, and if it is still longer it fails. Elements marked `data-export="skip"` and `.sr-only` are left out. (src: frontend/src/components/charts/exportImage.ts#paintPng) (src: frontend/src/components/charts/exportImage.ts#readBoxes) (src: frontend/src/components/reports/exportElement.ts#exportElement) (test: frontend/src/pages/ReportsPage.test.tsx#"marks every control that is not content to be left out of an image")
52. When the image cannot be made the button shows "The image could not be created in this browser. Download the CSV for the same numbers." and nothing is saved; while it is being made the button is disabled with `aria-busy`. (src: frontend/src/components/reports/exportElement.ts#IMAGE_FAILED) (test: frontend/src/pages/ReportsPage.test.tsx#"says so beside the button, and saves nothing, when the image cannot be made") (test: frontend/src/pages/ReportsPage.test.tsx#"is disabled and busy while the image is made, then works again")
53. A restricted session (`auth.Restricted`: the account holds a second factor that the session did not prove now; only a session that passed MFA is restricted, and an SSO sign-in never is) is refused `GET /api/v1/reports/kpi` with `403 mfa_cleanup_required` before the role and MFA checks in rule 1 run, because the cleanup gate sits ahead of routing in `Server.buildRouter`. The route is not on the cleanup allow list. (src: backend/internal/domain/auth/session.go#Restricted) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Edge cases

1. `from` without `to` (or `to` without `from`): `400` "from and to go together". (test: backend/internal/server/handler_reports_test.go#TestKPI_BadRequests)
2. `from=2025-01-01&to=2026-01-01` (366 days): `200`; `to=2026-01-02` (367 days): `400` "the range is longer than 366 days". (test: backend/internal/server/handler_reports_test.go#TestKPI_Periods) (test: backend/internal/server/handler_reports_test.go#TestKPI_BadRequests)
3. `from=1969-12-31`: `400` "from is too early"; `1970-01-01` is accepted. (test: backend/internal/domain/report/query_test.go#TestQueryPeriod)
4. `from=&to=` (empty values): treated as absent, the default 30 days. (test: backend/internal/server/handler_reports_test.go#TestKPI_Periods)
5. A malformed `tz` and a malformed `from`: "invalid tz"; a malformed `from` and an unknown zone: "invalid from"; an unknown zone and a too-long range: "unknown time zone". (test: backend/internal/server/handler_reports_test.go#TestKPI_ChecksRunInOrder)
6. A period in 2020: `created` 0, while `backlog.total` still counts today's open tickets. (test: backend/internal/server/handler_reports_test.go#TestKPI_Periods)
7. No tickets at all: medians and rates `null`, change states `no_current`, lists `[]`. (test: backend/internal/server/handler_reports_test.go#TestKPI_NullsWhereThereIsNoData)
8. Nothing created in the previous period: `created` change is `from_zero` with value `null`. (test: backend/internal/server/handler_reports_test.go#TestKPI_ResponseShape)
9. A pause longer than the elapsed time: time to resolve 0, not negative. (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_TimeToResolve)
10. A ticket finished in the period but created before it: counted in resolved, not in created; and the reverse. (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_TimeToResolve)
11. A breach on a superseded record and a clean current record: breached. Only superseded records: not tracked. (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_SLAAttainment)
12. A reopen-started record with an earlier first response than the original: not read; the original's reading is used. (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_FirstResponse)
13. Daylight saving ends in New York on 1 November 2026, so the local day of 1 November runs from 04:00Z to 05:00Z on 2 November (25 hours). For `from` and `to` both 2026-11-01, a ticket at 03:59Z on 1 November is not counted in `America/New_York` (it is 31 October there) and is counted in `UTC` and `Asia/Tokyo`; a ticket at 04:30Z on 2 November is counted in `America/New_York` and not in `UTC`; one at exactly 05:00Z on 2 November (`until_at`) is not counted. Created and resolved agree for a ticket that has the same instant for both. (test: backend/internal/database/ticketstore/kpi_period_test.go#TestKPIPeriod_LocalDayBoundaries)
14. Open tickets aged 31 and 90 days: both in `over_30`; one created five minutes after `now`: `0_2`. (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPIOpenByAge_Boundaries)
15. A finished ticket with an assignee: not in workload. (test: backend/internal/database/ticketstore/kpi_open_test.go#TestKPIWorkload_FinishedTicketsAreNotHeld)
16. `category_id` that names no category: zeros, including `backlog.total`. (test: backend/internal/server/handler_reports_test.go#TestKPI_FiltersAreEchoedAndApplied)
17. A `Compare` difference that rounds to zero: `change` with `0`, never `-0`. (test: backend/internal/domain/report/compare_test.go#TestCompare)
18. A CSV label starting with one of the six formula characters (`=`, `+`, `-`, `@`, a tab, a carriage return): prefixed with `'`. A label such as `a; -b` also gains one, after the semicolon. (test: frontend/src/lib/kpi.test.ts#"prefixes a label that starts with %s")
19. A NUL byte (`%00`) or other invalid text in a parameter: `400` with that parameter's own message and the parameter never reaches Postgres, because each parameter is parsed before any statement runs (`tz` by its character set, `from` and `to` by `ParseDay`, the two ids by `uuid.Parse`, `priority` by `Priority.Valid`). A NUL in `tz` is "invalid tz", in `from` "invalid from", in `category_id` "invalid category_id", in `priority` "invalid priority". (src: backend/internal/server/tz.go#validTZ) (src: backend/internal/domain/report/query.go#ParseQuery)

> [!question] No test pins this.

20. `category_id` and `assignee_group_id` are read by google/uuid's `uuid.Parse`, which also accepts the `urn:uuid:` prefix, a pair of braces and 32 hex digits without hyphens; the response echoes the canonical hyphenated form. (src: backend/internal/domain/report/query.go#ParseQuery)

> [!question] No test pins this.

21. A member of staff under scope enforcement who is a copy recipient of a ticket their scope does not admit: the ticket is not counted, because the scoped arm reads only reported, assigned, group, category and type, and the copy clause of migration `000079` is in the requester arm, which a staff request never takes. See [[copy-recipients]]. (src: backend/queries/tickets.sql:945) (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams)

> [!question] No test pins this.

22. A ticket held by an archived group (migration `000081`): it is in `workload.by_group` under the group's name and a request with `assignee_group_id` naming that group counts it; the queries do not test `groups.active`. (src: backend/queries/tickets.sql:1217) (src: backend/queries/tickets.sql:1019)

> [!question] No test pins this.

23. A change of the caller's groups or group scopes between the read of those rows and the start of the snapshot transaction: the report uses the rows as read before the transaction (`Store.kpiScope` runs outside `InSnapshot`); the snapshot's own consistency (the daily series sums to the headline, the backlog total equals the workload total) is unaffected. (src: backend/internal/database/ticketstore/kpi.go#Store.KPI) (src: backend/internal/database/ticketstore/kpi.go#Store.kpiScope)

> [!question] No test pins this.

## Flows

```mermaid
sequenceDiagram
    participant C as Client
    participant H as handleGetKPI
    participant RS as report.Service
    participant ST as ticketstore
    participant PG as Postgres
    C->>H: GET /api/v1/reports/kpi (after RequireRole, RequireMFA, RequireResource, BuildViewer)
    H->>H: parseTZ (400 invalid tz)
    H->>H: report.ParseQuery (400, first failure)
    H->>H: TicketVisibility(viewer), now
    H->>RS: Today(tz, now)
    RS->>ST: Today, LocalToday
    ST->>PG: SELECT now AT TIME ZONE tz (22023 to 400 unknown time zone)
    H->>H: query.Period(today) (400), Previous()
    H->>H: SLAEnabled (error is false)
    H->>RS: KPI(request)
    RS->>ST: KPI: filterParams, then InSnapshot
    ST->>PG: 8 statements in one read-only REPEATABLE READ transaction
    ST-->>RS: Raw rows
    RS->>RS: rates, Compare x9, buckets, ordering
    RS-->>H: KPI
    H-->>C: 200 response JSON
```

Caption: the order `handleGetKPI` and `Store.KPI` run their steps; the first failure answers. (src: backend/internal/server/handler_reports.go#Server.handleGetKPI) (src: backend/internal/database/ticketstore/kpi.go#Store.KPI)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/reports/kpi` | `getKpiReport` (src: docs/api/openapi.yaml#getKpiReport) | row `reports.kpi`: Staff yes, Admin yes, every other persona refused; machine credentials need `tickets:read` |

Query parameters: `tz`, `from`, `to`, `category_id`, `priority` (repeatable), `assignee_group_id`.

Response `200` (src: backend/internal/server/handler_reports.go#kpiResponse):

| Field | Content |
|---|---|
| `tz` | the zone used |
| `period`, `previous` | `{from, to, days}` |
| `filters` | `{category_id, priority[], assignee_group_id}` as applied |
| `sla_enabled` | the toggle now (read failure: `false`) |
| `measures.current`, `measures.previous` | `created`, `resolved`, `time_to_resolve {count, median_seconds, p90_seconds}`, `first_response {count, median_seconds}`, `sla {tracked, met, response_met, resolution_met, met_rate, response_met_rate, resolution_met_rate}`, `reopen {reopened, rate}` |
| `measures.change` | nine keys, each `{kind, state, value}` |
| `volume` | `days [{date, created, resolved}]`, `by_category [{id, name, count}]`, `by_priority [{priority, count}]` |
| `backlog` | `{as_of, total, buckets [{key, min_days, max_days, count}]}` |
| `workload` | `{as_of, total, by_assignee [{id, name, count}], by_group [{id, name, count}]}` |

Lists are `[]` when empty, never `null`. Errors: the `400` messages in rules 5, 7 and 10, `401`, `403`, `500 internal_error`. (test: backend/internal/server/handler_reports_test.go#TestKPI_ResponseShape)

### MCP tools

Not applicable: no MCP tool mirrors the reports. (src: backend/internal/domain/capability/table.go#buildTable)

### UI

- `frontend/src/pages/ReportsPage.tsx` (route `/reports`, guard `requireStaff` in `frontend/src/router.tsx`). See [[fe-pages]] and [[routing-and-guards]].
- `frontend/src/components/reports/ReportsControls.tsx` (presets, custom dates, three selects), `ReportCard.tsx`, `exportElement.ts`. See [[fe-components]].
- `frontend/src/components/charts/` (`AreaChart`, `BarChart`, `VolumeTrend`, `ChartLegend`, `exportImage.ts`, `geometry.ts`, `tones.ts`), shared with [[dashboard]].
- `frontend/src/lib/kpi.ts` (`KPI_MEASURES`, `comparisonText`, search state, `kpiCsv`, `kpiCardModels`), `frontend/src/lib/saveFile.ts`, `fmtDuration` in `frontend/src/lib/format.ts`. See [[fe-lib]].
- `frontend/src/api/reports.ts` (`getKpi`, repeated `priority` keys). See [[fe-api]].

![Reports page for the last 30 days with time to resolve, first response, SLA attainment, reopen rate, volume, backlog and workload panels](../../assets/screenshots/48-reports.png)

*Screen: reports, signed in as Alex Rivera (admin), extras seed. Shot 48-reports.png, captured at 7ca7e671078d.*

## Configuration

- [[settings-keys#ticket_scope_enforced]]: on narrows a staff member's numbers to their scope (through the viewer).
- [[settings-keys#sla_enabled]]: reported as `sla_enabled`; it does not change the SLA figures.

`DefaultDays` (30), `MaxDays` (366), the four backlog buckets and the earliest `from` (1970-01-01) are constants in `internal/domain/report`, not settings. No environment variable is read. (src: backend/internal/domain/report/query.go#MaxDays)

## Events and audit

Not applicable: the reports read only. They raise no event and write no audit entry, and the CSV and image are made in the browser without a request. (src: backend/internal/server/handler_reports.go#Server.handleGetKPI)

## Security notes

- **No second scope rule.** Every query carries the list's visibility block, held equal by `TestSQL_DashboardQueriesShareTheListRule`; there is no report-only permission. See [[dashboard]], [[viewer-layer]], [[adr-0013-viewer-layer]].
- **Workload names.** The workload lists name the people and groups that hold the visible open tickets; staff can already read every assignable name through `GET /staff`.
- **Spreadsheet formulas.** CSV text cells that a spreadsheet would read as a formula are prefixed with `'`.
- **No `Blob`.** Exports use `data:` URLs; the attachment download-only decision ([[adr-0004-attachments-download-only]]) is untouched. The image export needs the CSP to allow `data:` images; see [[headers-and-csp]].
- **Service pointer.** The server holds `reports *report.Service`, wired in `cmd/server/main.go` with the ticket store, following [[adr-0001-concrete-service-pointers]]. (src: backend/internal/domain/report/service.go#NewService)

## Tests that pin it

- Domain (`backend/internal/domain/report`, no database): `TestParseQuery`, `TestQueryPeriod`, `TestParseDay`, `TestDayAdd`, `TestPeriodDays`, `TestPeriodPrevious`, `TestRate`, `TestBacklogBuckets`, `TestBuckets`, `TestCompare`, `TestCompared`, `TestComparedValues`, `TestRequestAndRaw`, and the nine `TestService*` functions in `service_test.go`.
- Store (`backend/internal/database/ticketstore`, Postgres): `kpi_period_test.go` (12 tests: time to resolve, first response, SLA, reopened, local day boundaries, unknown zone, filters, visibility, category and priority breakdowns), `kpi_open_test.go` (9 tests: open set, age boundaries, workload, one snapshot, filters on snapshots, visibility, unknown zone), `kpi_plan_test.go#TestKPI_EveryArmCanUseItsIndex`, `#TestKPI_OnARealPool`; `backend/internal/database/ticketstore_volume_range_test.go` (`TestToday`, `TestToday_UnknownZone`, `TestVolumeRange_*`).
- SQL text: `backend/internal/database/ticketstore/dashboard_sql_test.go#TestSQL_DashboardQueriesShareTheListRule`.
- REST (`backend/internal/server/handler_reports_test.go`, Postgres): the eleven `TestKPI_*` functions.
- Frontend: `frontend/src/lib/kpi.test.ts`, `frontend/src/pages/ReportsPage.test.tsx`, `frontend/src/components/charts/BarChart.test.tsx`, `VolumeTrend.test.tsx`, `exportImage.test.ts`, `frontend/src/components/reports/exportElement.test.ts`, `frontend/src/lib/saveFile.test.ts`, the `fmtDuration` block of `frontend/src/lib/format.test.ts`, `frontend/src/components/Layout.reports-nav.test.tsx`.
- e2e: `frontend/e2e/reports.spec.ts` (layout at phone and desktop widths, the address after a click, PNG width twice the on-screen width, dark mode exports the light image, CSV header).

## Rebuild checklist

- [x] C1 tables listed and linked (`tickets`, `sla_records`, `categories`, `groups`, `users`, `group_members`, `group_scopes`, `settings`)
- [x] C2 route listed with operationId and capability cell
- [x] C3 MCP twins: none, stated
- [x] C4 settings keys linked; no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit: none, stated
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked ([[adr-0001-concrete-service-pointers]], [[adr-0004-attachments-download-only]], [[adr-0013-viewer-layer]])
- [x] C10 open questions flagged
- [x] C11 facts stated here
- [ ] Feature-specific: build `report` as a pure package (`ParseQuery`, `Period`, `Compare`, `Compared`, `Buckets`, `Rate`, `Service.KPI`) over a `Store` with `Today` and `KPI`; write `LocalToday` and the six `KPI*` statements (plus the generalised `TicketVolumeByDay`); every statement that reads tickets carries the list's visibility block; run them in one read-only repeatable-read transaction. Proof: the domain tests above, `TestKPI_OneSnapshotIsConsistent`, `TestKPI_ScopeEnforcementNarrowsEveryNumber`, `TestKPI_ChecksRunInOrder` and `TestSQL_DashboardQueriesShareTheListRule` pass.

## Open questions

> [!question] DESIGN.md, section "KPI reports", lists the handler's third step as "3. `s.TicketVisibility(ctx, actor)` → `500` on failure." and says: "Every query carries the ticket list's visibility block (the one between `-- visibility: begin` and `-- visibility: end`, #675), filled from `Server.TicketVisibility` exactly as `GET /tickets` fills it, so a number counts only tickets the caller could open:". The code at step 3 is `vis := ticket.TicketVisibility(authmw.GetViewer(r))`, a pure function of the viewer that the `BuildViewer` middleware built, with no error return, so step 3 has no failure path in the handler. The other six steps and their order match.
