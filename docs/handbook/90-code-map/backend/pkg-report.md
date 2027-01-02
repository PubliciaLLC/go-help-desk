---
title: "Package report"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/report/**
design_sections:
  - KPI reports
migrations: []
openapi_tags: []
aliases: [report package, KPI package]
---
# Package report

`backend/internal/domain/report`

## Responsibility

The package defines the KPI report: the request a staff member makes (a date period, an optional time zone, category, priorities and assignee group), the parsing and checking of that request from URL values, the period arithmetic, and the shape of the figures the report returns (measures, a comparison with the previous period, volume by day, backlog by age, and workload). It asks the `Store` for the counts. It computes the ratios and buckets itself. It does not own the SQL; the counts come from `ticketstore`, which reads them in one snapshot.

**Spec:** `DESIGN.md`, section "KPI reports" (and "Dashboard" for the shared filters). The feature chapter is [[kpi-reports]]. DESIGN.md wins on conflict.

## Imports

- Allowed: `internal/domain/ticket` (the priority type and the ticket values), `github.com/google/uuid`, and the standard library (`context`, `fmt`, `math`, `net/url`, `slices`, `strings`, `time`).
- Forbidden: the database and the server.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `DefaultDays` | const | 30: the period when no dates are given. (src: backend/internal/domain/report/query.go#DefaultDays) |
| `MaxDays` | const | 366: the longest period. (src: backend/internal/domain/report/query.go#MaxDays) |
| `maxPriorities` | const | 4: the most priority values a request may name. (src: backend/internal/domain/report/query.go#maxPriorities) |
| `Query` | type | The parsed request: from and to (optional), time zone, category, priorities and group. (src: backend/internal/domain/report/query.go#Query) |
| `ParseQuery` | func | Parses URL values into a `Query` and refuses the invalid ones. (src: backend/internal/domain/report/query.go#ParseQuery) |
| `Query.Period` | method | Resolves the request to a `Period` for today. (src: backend/internal/domain/report/query.go#Query.Period) |
| `Period` | type | A from-day and to-day. `Days` counts both ends; `Previous` returns the period of the same length just before. (src: backend/internal/domain/report/period.go#Period) |
| `Day` | type | A calendar day in a time zone, parsed by `ParseDay`. (src: backend/internal/domain/report/day.go#Day) |
| `Rate` | func | A ratio rounded to four decimal places, or nil for a zero denominator. (src: backend/internal/domain/report/rate.go#Rate) |
| `BacklogBuckets`, `Buckets` | var and func | The four age buckets of the backlog, and the counting into them. (src: backend/internal/domain/report/buckets.go#BacklogBuckets) (src: backend/internal/domain/report/buckets.go#Buckets) |
| `Compare`, `Change`, `ChangeKind`, `ChangeState` | func and types | The change between the current and previous value. (src: backend/internal/domain/report/compare.go#Compare) |
| `KPI`, `Measures`, `Volume`, `Backlog`, `Workload`, `Raw` | types | The shape of the figures. (src: backend/internal/domain/report/kpi.go#KPI) |
| `Service` | type | Holds the store. (src: backend/internal/domain/report/service.go#Service) |
| `Service.Today` | method | Today's day in a time zone. (src: backend/internal/domain/report/service.go#Service.Today) |
| `Service.KPI` | method | Builds the report for a request. (src: backend/internal/domain/report/service.go#Service.KPI) |
| `Store` | interface | The counts the report needs. (src: backend/internal/domain/report/store.go#Store) |

## Who calls it

- `internal/server/handler_reports.go` parses the request with `ParseQuery` and calls `Service.KPI`. (src: backend/internal/server/handler_reports.go#Server.handleGetKPI)
- `internal/database/ticketstore` implements `Store`: `Store.KPI` is in `kpi.go`; `Today` and the assertion `var _ report.Store` are in `ticketstore.go`. (src: backend/internal/database/ticketstore/ticketstore.go#Store)
- `cmd/server/main.go` builds the service (`report.NewService(tStore)`) and passes it to `server.New`, which holds it.

## Rules

1. With neither `from` nor `to`, the period is the 30 days ending today: from `today + 1 - 30` to `today`. (src: backend/internal/domain/report/query.go#Query.Period) (test: backend/internal/domain/report/query_test.go#TestQueryPeriod) (name only)
2. `from` and `to` must be given together. `ParseQuery` refuses one without the other, and `Period` refuses it too. (src: backend/internal/domain/report/query.go#ParseQuery) (src: backend/internal/domain/report/query.go#Query.Period)
3. A `from` after `to` is refused. (src: backend/internal/domain/report/query.go#Query.Period)
4. A period longer than `MaxDays` (366) is refused with a message that names the 366-day limit. (src: backend/internal/domain/report/query.go#Query.Period)
5. A `from` before 1 January 1970 UTC (`earliestFrom`) is refused as "from is too early". The floor is a chosen one: the previous period starts as many days before `from`, and a date near year 1 would put it outside the range Postgres can represent. (src: backend/internal/domain/report/query.go#earliestFrom) (src: backend/internal/domain/report/query.go#Query.Period) (spec: DESIGN.md, section "KPI reports") (test: backend/internal/domain/report/query_test.go#TestQueryPeriod)
6. `ParseQuery` refuses an invalid `from` or `to` date, an invalid `category_id`, an invalid `assignee_group_id`, and an invalid priority. (src: backend/internal/domain/report/query.go#ParseQuery)
7. `ParseQuery` refuses more than four priority values. A value repeated is one filter, but both count toward the four. (src: backend/internal/domain/report/query.go#ParseQuery)
8. `ParseQuery` sorts the priorities into their order and removes duplicates. (src: backend/internal/domain/report/query.go#ParseQuery)
9. `Rate` returns nil when the denominator is zero, and otherwise the quotient rounded to four decimal places. (src: backend/internal/domain/report/rate.go#Rate) (src: backend/internal/domain/report/rate.go#round4) (test: backend/internal/domain/report/rate_test.go#TestRate) (name only)
10. The backlog buckets are `0_2` (0 to 2 days), `3_7` (3 to 7), `8_30` (8 to 30) and `over_30` (31 and more). The store caps an age at 31. (src: backend/internal/domain/report/buckets.go#BacklogBuckets) (src: backend/internal/domain/report/buckets.go#AgeCount)
11. `Previous` gives the period of the same number of days that ends the day before `From`. (src: backend/internal/domain/report/period.go#Period.Previous)
12. The store's counts are read in one read-only, repeatable-read transaction, so every figure in a report is one snapshot. (src: backend/internal/database/tx.go#InSnapshot) (src: backend/internal/database/ticketstore/kpi.go#Store.KPI)

> [!question] Rule 12 is stated in the comments of `InSnapshot` and the KPI report (DESIGN #131). That the KPI store methods all run in that snapshot was not traced one by one.

## Edge cases

1. A `from` date before 1 January 1970 UTC: refused as "from is too early". (src: backend/internal/domain/report/query.go#Query.Period)
2. A request with no priority values: no priority filter. (src: backend/internal/domain/report/query.go#ParseQuery)
3. A zero denominator in a ratio: the field is nil, not zero. (src: backend/internal/domain/report/rate.go#Rate)

> [!question] Edge 1 and edge 3 are read from the code; the tests named (`TestQueryPeriod`, `TestRate`) were read by name only.

## Flows

Not applicable: the package is a request parser and a set of pure functions around `Service.KPI`.

## Interfaces

### REST

The KPI report route is served by `handleGetKPI` in `internal/server/handler_reports.go`. The route path, the operation ID and the OpenAPI tag were not read for this note. See [[kpi-reports]].

### MCP tools

Not applicable here.

### UI

Not applicable here; the report page is in [[kpi-reports]].

## Configuration

Not applicable: no setting or environment variable is read here. The SLA figures in the report depend on `sla_enabled` (see [[pkg-sla]]).

## Events and audit

Not applicable: the package writes nothing.

## Security notes

- The report asks the store for counts; the store method that reads them is `Store.KPI` (kpi.go). How that method applies a staff scope was not traced in this note. (src: backend/internal/database/ticketstore/kpi.go#Store.KPI)

## Tests that pin it

The package has 22 test functions. Named here, not read individually:

- `backend/internal/domain/report/query_test.go#TestParseQuery`, `#TestQueryPeriod`: the request rules.
- `backend/internal/domain/report/rate_test.go#TestRate`: the ratio.
- `backend/internal/domain/report/buckets_test.go#TestBacklogBuckets`, `#TestBuckets`: the age buckets.
- `backend/internal/domain/report/period_test.go#TestPeriodPrevious`: the previous period.
- `backend/internal/domain/report/service_test.go#TestServiceKPI_StoreErrorIsWrapped`, `#TestServiceKPI_NothingIsStillFourPrioritiesAndFourBuckets`: the service.

## Rebuild checklist

- [ ] C1 the counts come from the tickets tables in [[data-tickets]]
- [ ] C2 route: see [[kpi-reports]]
- [ ] C3 n/a: MCP not read for this note
- [ ] C4 `sla_enabled` linked to [[settings-keys]]
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named (by name)
- [ ] C9 n/a
- [ ] C10 open questions flagged
- [ ] C11 the period defaults, the limits, and the bucket keys are stated here
- [ ] A rebuild gives the same default period, the same 366-day limit, the same four priority values, and the same four buckets.

## Open questions

None. DESIGN.md, section "KPI reports", gives 30 days, 366 days and the 1970-01-01 floor; rules 1, 4 and 5 agree with it.
