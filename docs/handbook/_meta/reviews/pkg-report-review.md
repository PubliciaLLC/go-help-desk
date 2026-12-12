---
title: "Review: pkg-report"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-report

Accuracy review of [[pkg-report]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**FAIL.**

The request parsing, the buckets and the ratio are right, and the count of 22 tests is right. Rule 5 is wrong about the one limit a rebuilder cannot guess: the earliest `from` is 1 January 1970, not "the earliest date the database can represent". Two caller statements are imprecise. Three defects in 18 sampled claims is over the 10% line.

Counts: 18 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: every non-test file in `backend/internal/domain/report`, test names, `backend/internal/database/ticketstore/kpi.go` and `ticketstore.go`, `backend/internal/database/tx.go`, `backend/internal/server/handler_reports.go`, `backend/cmd/server/main.go`, `docs/DESIGN.md` section "KPI reports".

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `DefaultDays` is 30 | key table | TRUE | `const DefaultDays = 30` | none |
| 2 | `MaxDays` is 366 | key table | TRUE | `const MaxDays = 366` | none |
| 3 | `maxPriorities` is 4 | key table | TRUE | `const maxPriorities = 4` | none |
| 4 | Rule 1: with no dates the period is `today + 1 - 30` to `today` | Rules | TRUE | `Period{From: today.Add(1 - DefaultDays), To: today}` | none |
| 5 | Rule 2: `from` and `to` go together, in `ParseQuery` and in `Period` | Rules | TRUE | both return `invalid("from and to go together")` | none |
| 6 | Rule 3: `from` after `to` is refused | Rules | TRUE | "from must not be after to" | none |
| 7 | Rule 4: more than 366 days is refused with a message naming the limit | Rules | TRUE | "the range is longer than 366 days" | none |
| 8 | Rule 5: "A `from` before the earliest date the database can represent is refused" | Rules | WRONG | `earliestFrom = time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)`. The refusal is for a `from` before 1 January 1970 UTC. Postgres can represent dates back to 4713 BC; the 1970 line is a chosen floor that keeps the PREVIOUS period inside Postgres's range. DESIGN.md, section "KPI reports", says the same: "A `from` before 1970-01-01: 'from is too early'" | see fix 1 |
| 9 | Rule 6: an invalid date, `category_id`, `assignee_group_id` or priority is refused | Rules | TRUE | `ParseQuery`, in the order from/to, category, priorities, group | none |
| 10 | Rule 7: more than four priority values is refused; a repeated value counts twice toward the four | Rules | TRUE | `len(values) > maxPriorities` runs before `slices.Compact`. Empty values are dropped first (`nonEmpty`) | none |
| 11 | Rule 8: priorities are sorted into their order and de-duplicated | Rules | TRUE | `slices.SortFunc(..., comparePriority)` then `slices.Compact` | none |
| 12 | Rule 9: `Rate` is nil for a zero denominator, else rounded to four places | Rules | TRUE | `rate.go` | none |
| 13 | Rule 10: buckets `0_2`, `3_7`, `8_30`, `over_30`; the store caps an age at 31 | Rules | TRUE | `BacklogBuckets`; `AgeCount` comment | none |
| 14 | Rule 11: `Previous` is the same number of days ending the day before `From` | Rules | TRUE | `Period{From: p.From.Add(-n), To: p.From.Add(-1)}` | none |
| 15 | Rule 12: the counts are read in one read-only repeatable-read transaction | Rules | TRUE | `ticketstore/kpi.go` calls `database.InSnapshot` once (line 284); `InSnapshot` uses `sql.LevelRepeatableRead, ReadOnly: true`. With a nil `db` (the test harness) it does not | none |
| 16 | The package has 22 test functions | Tests | TRUE | `grep -h '^func Test' *_test.go` counts 22 | none |
| 17 | `ticketstore` implements `Store` (`var _ report.Store`), "in `kpi.go`" | Who calls it | IMPRECISE | the assertion `var _ report.Store = (*Store)(nil)` is in `ticketstore/ticketstore.go` line 991, with `Today`. `KPI` is in `kpi.go` | see fix 2 |
| 18 | "`cmd/server/main.go` and `internal/server/server.go` build the service" | Who calls it | IMPRECISE | only `main.go` builds it: `report.NewService(tStore)` at line 500, passed into `server.New`. `server.go` holds the pointer | see fix 3 |

## Gaps a rebuilder would have to guess

- `Service.KPI` takes a `Request`, not a `Query`. The `Request` type (`kpi.go`) and how the handler turns a `Query` and a `Period` into one are not in the note.
- Errors: every refusal of `ParseQuery` and `Period` is a `*ticket.FilterError` of kind `FilterInvalid`, which is how the handler answers 400. Not stated.
- `PriorityOrder` (critical, high, medium, low) is the order of rule 8 and of the by-priority list. Not stated.
- The orderings in `Service.KPI`: categories by count then name; holders by count then name with the unassigned row last. Not stated.
- The standard-library import list in the note names four packages; the package also uses `context`, `fmt` and `strings`.
- Who may call the route: `GET /reports/kpi` is behind `RequireRole(admin, staff)`, `RequireMFA`, `RequireResource(tickets)` and `BuildViewer` (`server.go`, `buildRouter`). The note says the scope "was not traced".

## Diagram check

No diagram in the note (Flows is marked not applicable). Nothing to check.

## Citations and uncited statements

Rule 5's citation points at the function that holds the check, but the sentence misreads it. The other sampled citations support their sentences.

## Open questions in the note

The last open question asks a reviewer to compare rules 1 and 4 with DESIGN.md. Done: both agree with the section "KPI reports" (30 days, 366 days). Rule 5 does not (claim 8).

## Required fixes

1. Rule 5 (claim 8). Edge case 1 should name the date too.

Old:

````text
5. A `from` before the earliest date the database can represent is refused as "from is too early", so the previous period cannot overflow.
````

New:

````text
5. A `from` before 1 January 1970 UTC (`earliestFrom`) is refused as "from is too early". The floor is a chosen one: the previous period starts as many days before `from`, and a date near year 1 would put it outside the range Postgres can represent.
````

2. Who calls it (claim 17).

Old:

````text
`internal/database/ticketstore` implements `Store` (`var _ report.Store`), in `kpi.go`.
````

New:

````text
`internal/database/ticketstore` implements `Store`: `KPI` is in `kpi.go`; `Today` and the assertion `var _ report.Store` are in `ticketstore.go`.
````

3. Who calls it (claim 18).

Old:

````text
- `cmd/server/main.go` and `internal/server/server.go` build the service.
````

New:

````text
- `cmd/server/main.go` builds the service (`report.NewService(tStore)`) and passes it to `server.New`, which holds it.
````

## What could not be checked

No test was run. The SQL of the KPI queries was not read.
