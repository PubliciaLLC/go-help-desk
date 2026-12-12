---
title: "Review: kpi-reports (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: kpi-reports (recheck)

Second-pass accuracy review of [[kpi-reports]] at the pinned commit, after the first review
([[kpi-reports-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. Each first-round finding
was checked in the code, and a new sample was drawn, weighted to the text the fixer added.

## Summary verdict

**PASS.** The three required fixes are applied and true. The four first-round gaps the fixer
wrote into rules 16, 27, 29 and 32 are true as written. Nothing sampled is wrong or imprecise.
Two sentences read badly (rules 29 and 49) and are listed as style, not as errors.

Counts: 16 new claims checked, 0 wrong, 0 imprecise, 0 unverifiable. First-round findings: 3 of
3 applied, 3 true.

Method: code read at the worktree HEAD. No Go test was run. Files opened:
`backend/queries/tickets.sql` (lines 870 to 1032 and 1070 to 1160, and a count of the scoped
predicate), `domain/report/service.go` (`categories`, `holders`), `domain/report/rate.go`,
`capability/table.go` line 203, `capability/routes.go` line 113, `frontend/src/lib/kpi.ts`
(`comparisonText`, `formulaSafe`, `csvLine`, the two `null` row names),
`frontend/src/lib/format.ts` (`fmtDuration`), `frontend/src/components/reports/ReportCard.tsx`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Edge case 18 and rule 49 cited the quoting test for the formula prefix | citation replaced, callout added | Yes. `formulaSafe` is `/^[=+\-@\t\r]/`, applied to the key and the label in `csvLine`; the quoting test is now cited for quoting only |
| 2 | Interfaces: "rules 3–10" | "rules 5, 7 and 10" | Yes. Those are the rules that hold the `400` messages |
| 3 | Rebuild checklist: "seven KPI SQL statements" | rewritten | Yes. `tickets.sql` names six `KPI*` queries (`KPIPeriod`, `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee`, `KPIOpenByGroup`), `LocalToday` and `TicketVolumeByDay`; `LocalToday` reads no ticket |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | The elapsed seconds are rounded by the `::bigint` cast before the pause is subtracted (rule 16) | TRUE | `GREATEST(0, EXTRACT(EPOCH FROM ...)::bigint - t.sla_paused_seconds)`; the first review evaluated the cast in Postgres (1.6 gives 2) |
| N2 | Ties in `by_category`: count, name, then `category_id`, the Go sort stable over the SQL order (rule 27) | TRUE | `ORDER BY n DESC, c.name, t.category_id`; `slices.SortStableFunc` on count then name |
| N3 | `KPIOpenByAge` can return up to 33 rows; a negative age counts as 0 (rule 29) | TRUE | `LEAST(floor(... / 86400), 31)::int` has no lower bound, so −1 is possible beside 0 to 31. The query's own comment says "at most 32 rows"; the note is right and the comment is not |
| N4 | The workload queries have no `ORDER BY`; rows with equal counts where a name is missing keep the database's order (rule 32) | TRUE | both queries end at `GROUP BY`; `holders` returns 0 when either name is nil |
| N5 | The `null` row is last whatever its count (rule 32) | TRUE | first case of `holders` |
| N6 | A key or label beginning with one of six characters gets a leading `'`; numbers are not prefixed (rule 49) | TRUE | `csvLine` passes only `key` and `label` through `formulaSafe` |
| N7 | `Rate`: `nil` for a zero denominator, four places, a zero written as `+0` (rule 22) | TRUE | `rate.go#round4` returns `0` when the rounded value is zero |
| N8 | Resolved uses the finish instant `COALESCE(resolved_at, closed_at)` (rule 15) | TRUE | the `done` arm's range test |
| N9 | Tracked needs a current record; the breach flags read every record (rule 18) | TRUE | `count(*) FILTER (WHERE r.superseded_at IS NULL) > 0`; the two `bool_or` have no such filter |
| N10 | First response: earliest `first_response_at`, ties by `id`, records with `started_at IS NULL` (rule 17) | TRUE | the `array_agg ... ORDER BY r.first_response_at, r.id FILTER (...)` expression |
| N11 | Capability row: refused to Anonymous, Guest, Requester and CC; Staff and Admin yes; no tool (rule 2) | TRUE | `row("", staffOnlyScreen, no, no, no, no, y, y)` |
| N12 | `comparisonText`: the texts, the decimals and the tone (rule 45) | TRUE | `toFixed(points ? 1 : 0)`; `toneFor` |
| N13 | `fmtDuration` (rule 46) | TRUE | `format.ts` lines 65 to 77 |
| N14 | Ten rows, **Show all (N)**, **Show top 10**; "Nobody" and "No group" (rule 47) | TRUE | `WORKLOAD_ROWS = 10`; `kpi.ts` lines 571 and 576 |
| N15 | Half-open ranges on `since_at` and `until_at` (rule 13) | TRUE | the `w` expression at lines 892 to 893 and each range test |
| N16 | The three filters follow every visibility block (rule 23) | TRUE | read after the blocks of `KPIPeriod`, `KPICreatedByCategory` and the open queries |

## Gap list

1. Style, rule 29: the sentence about a negative age is said twice.
2. Style, rule 49: the citation of "leaves a negative change as a number" now sits after the
   sentence about the formula prefix, where it reads as if it pinned that. Move it to follow
   "so a negative change stays a number".
3. From the first round, still open: a failure other than `400` is retried once by the page.

## Diagram check

Unchanged and right.

## Required fixes

None. Gap 2 is recommended.

## What I could not check

- No Go test was run; the store and REST tests were not re-read in this round.
- No frontend test was run.
- The image export was not traced.
