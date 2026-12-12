---
title: "Review: pkg-report (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-report (recheck)

Second-pass accuracy review of [[pkg-report]] at the pinned commit, after the fixes for the first review ([[pkg-report-review]]). Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. The three first-round fixes are applied and true. One statement is IMPRECISE (the standard-library import list, a first-round gap that was not filled), and one open question is no longer open. The reason the fixer gave for the 1970 floor is not in the cited code; it is in DESIGN.md and in a test name, so the sentence is true and its citation is thin.

Counts: 22 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run. Files opened: `query.go`, `period.go`, `rate.go`, `buckets.go`, `store.go`, `service.go`, declarations of `day.go`, `compare.go`, `kpi.go`, `query_test.go` (the `TestQueryPeriod` table), `database/tx.go`, `ticketstore/kpi.go`, `ticketstore/ticketstore.go`, `server/handler_reports.go`, `cmd/server/main.go`, `docs/DESIGN.md` section "KPI reports".

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Rule 5: the floor is 1 January 1970 UTC, not the database's earliest date | yes | `earliestFrom = time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)`; `TestQueryPeriod` rows "a range from before 1970 is refused, so the previous period stays a real date" and "1970-01-01 is the earliest from" |
| 2 | Where `ticketstore` implements `Store` | yes | `KPI` at `kpi.go` line 278; `var _ report.Store` at `ticketstore.go` line 991; `Today` at line 994 |
| 3 | Only `main.go` builds the service | yes | `report.NewService(tStore)` at `main.go` line 500 |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Standard library imports are `net/url`, `math`, `slices`, `time` (Imports) | IMPRECISE | `go list`: also `context`, `fmt` and `strings` (`store.go`, `service.go`). First-round gap, not filled | see fix 1 |
| 2 | Module imports: `domain/ticket` and `uuid` only | TRUE | `go list` | none |
| 3 | `Query`: optional from and to, time zone, category, priorities, group | TRUE | struct | none |
| 4 | `Period.Days` counts both ends | TRUE | `... / (24*time.Hour) + 1` | none |
| 5 | Rule 1: default period is `today + 1 - 30` to `today` | TRUE | `today.Add(1 - DefaultDays)` | none |
| 6 | Rule 2: both `ParseQuery` and `Period` refuse one date without the other | TRUE | both return "from and to go together" | none |
| 7 | Rule 4: the message names the 366-day limit | TRUE | "the range is longer than 366 days" | none |
| 8 | Rule 5: the reason for the floor (added text) | TRUE | not in the code: the comment on `earliestFrom` says only "the earliest from a request may name". DESIGN.md, section "KPI reports", gives the reason in these words, and the test row name agrees. The rule cites only the code | see fix 2 |
| 9 | Order of the `Period` checks: after, too early, too long | TRUE | body; rule numbers 3, 5, 4 do not claim an order | none |
| 10 | Rule 7: more than four values refused; a repeat counts toward the four | TRUE | `len(values) > maxPriorities` before `slices.Compact`; empty values dropped first | none |
| 11 | Rule 8: sorted into priority order, duplicates removed | TRUE | `SortFunc` with `comparePriority`, then `Compact` | none |
| 12 | Rule 9: nil on a zero denominator; four decimal places | TRUE | `Rate`, `round4` | none |
| 13 | Rule 10: the four buckets and their bounds; the store caps an age at 31 | TRUE | `BacklogBuckets`; `AgeCount` comment | none |
| 14 | Rule 11: `Previous` ends the day before `From` | TRUE | `Period{From: p.From.Add(-n), To: p.From.Add(-1)}` | none |
| 15 | Rule 12: one read-only repeatable-read transaction | TRUE | `InSnapshot`: `sql.LevelRepeatableRead, ReadOnly: true`; `Store.KPI` calls it once. With a nil `db` (the test harness) it does not open one | none |
| 16 | `handleGetKPI` parses with `ParseQuery` and calls `Service.KPI` | TRUE | `handler_reports.go` lines 147 and 183 | none |
| 17 | `Compare`, `Change`, `ChangeKind`, `ChangeState` in `compare.go` | TRUE | declarations | none |
| 18 | `KPI`, `Measures`, `Volume`, `Backlog`, `Workload`, `Raw` in `kpi.go` | TRUE | declarations | none |
| 19 | `Store` is `Today` and `KPI` | TRUE | `store.go` | none |
| 20 | 22 test functions | TRUE | recounted: 22 | none |
| 21 | The eight tests named exist | TRUE | grep | none |
| 22 | "The DESIGN.md text for the KPI period limits was not compared with Rules 1 and 4" (Open questions) | TRUE as history, no longer open | DESIGN.md, section "KPI reports": 30 days, 366 days, 1970-01-01. All three agree with rules 1, 4 and 5 | see fix 3 |

## Gaps

First-round gaps that are still open; none is wrong, each is something a rebuilder would guess:

- `Service.KPI` takes a `Request` (`kpi.go`), not a `Query`. The type is not in the key table.
- Every refusal is a `*ticket.FilterError` of kind `FilterInvalid` (`invalid` in `query.go`).
- `PriorityOrder` is critical, high, medium, low. Rule 8 says "their order" without giving it.
- The orderings in `Service.KPI`: categories by count then name; holders by count then name, the row with no ID last.
- The rule 12 callout says "(DESIGN #131)"; `#131` is an issue number in the `InSnapshot` comment, not a DESIGN.md heading.

## Diagram check

No diagram in the note.

## Required fixes

1. Imports.

   Old text:

   ````text
   and the standard library (`net/url`, `math`, `slices`, `time`).
   ````

   New text:

   ````text
   and the standard library (`context`, `fmt`, `math`, `net/url`, `slices`, `strings`, `time`).
   ````

2. Rule 5: add the citation that carries the reason, after the two code citations.

   ````text
   (spec: DESIGN.md, section "KPI reports") (test: backend/internal/domain/report/query_test.go#TestQueryPeriod)
   ````

3. Open questions: replace the callout.

   Old text:

   ````text
   > [!question] The DESIGN.md text for the KPI period limits was not compared with Rules 1 and 4 in this note. A reviewer should check the "KPI reports" section.
   ````

   New text:

   ````text
   None. DESIGN.md, section "KPI reports", gives 30 days, 366 days and the 1970-01-01 floor; rules 1, 4 and 5 agree with it.
   ````

## Not checked

- No test was run. The SQL of the KPI queries was not read.
