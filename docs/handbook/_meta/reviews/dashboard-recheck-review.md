---
title: "Review: dashboard (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: dashboard (recheck)

Second-pass accuracy review of [[dashboard]] at the pinned commit, after the first review
([[dashboard-review]], PASS) and a fixer. Reviewer: Fable. The first round required nothing and
recommended one sentence; the fixer added it and wrote two more first-round gaps into rule 23.
All three additions were checked in the code, and a new sample was drawn.

## Summary verdict

**PASS.** The recommended sentence in rule 19 is true by count. The two additions to rule 23 are
true. Nothing sampled is wrong or imprecise.

Counts: 14 new claims checked, 0 wrong, 0 imprecise, 0 unverifiable. First-round findings: none
required; 1 recommended, applied and true.

Method: code read at the worktree HEAD. No Go test was run. Files opened:
`handler_dashboard.go` (`handleGetDashboard` from the actor test to the end, `dashboardAttention`
whole), `domain/dashboard/attention.go` whole, `domain/viewer/viewer.go#Viewer.IsStaff`,
`domain/ticket/ticket.go` line 247, `backend/queries/tickets.sql` (the query names between lines
250 and 1200, a count of `-- visibility: begin`, and the line numbers of the scoped predicate).

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Recommended: say that the scoped predicate occurs 13 times in the nine queries (rule 19) | added | Yes. `-- visibility: begin` occurs 11 times. The predicate line `t.assignee_group_id = ANY(sqlc.arg(scope_group_ids)...` occurs 13 times, at lines 323, 415, 581, 673, 824, 855, 911, 956, 1013, 1056, 1095, 1133 and 1169. Lines 323 and 581 are the unmarked copies in the `reply_hits` arm of `ListTicketsFiltered` (from line 262) and of `CountTicketsFiltered` (from line 554) |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | Eleven blocks: one each in seven queries, two each in `TicketVolumeByDay` and `KPIPeriod` (rule 19) | TRUE | lines 824 and 855 are inside `TicketVolumeByDay` (789 to 874); 911 and 956 inside `KPIPeriod` (875 to 984) |
| N2 | The base filter's `IncludeInternal` is true because the list is built only for staff (rule 23) | TRUE | `IncludeInternal: v.IsStaff()`; `dashboardAttention` is called only inside `if staff`; `IsStaff` is true for the Staff and Admin kinds |
| N3 | Each reason's list holds at most five, so a reopened ticket beyond the five most recently updated never appears (rule 23) | TRUE | `Limit: dashboard.AttentionLimit` on the base filter; the reopened reason sorts `SortUpdated` descending; `PickAttention` only reads the lists it is given |
| N4 | The four reasons, their scopes and when each runs (rule 23) | TRUE | the `reasons` slice: `slaOn`, `slaOn`, `availableOK`, `true` |
| N5 | The ticket object does not carry `last_reopened_at`; the instant reaches the client only as `since` (rule 29) | TRUE | `Ticket.LastReopenedAt` is tagged `json:"-"`; no `last_reopened_at` member in any non-test file of `internal/server` |
| N6 | `AllowedForViewer` is not called on attention filters (rule 24) | TRUE | only `ResolveQueue` in that loop |
| N7 | "Open": every status but the Resolved and Closed system statuses (rule 22) | TRUE | the `done` test in the status loop |
| N8 | `PickAttention`: first appearance wins, stops at five, never `nil` (rule 27) | TRUE | `out := []AttentionItem{}`, the `seen` map, the limit test |
| N9 | `Since` falls back to `CreatedAt`; sent in UTC (rule 28) | TRUE | `since`; `it.Since.UTC()` |
| N10 | The window is 7 × 24 hours; the limit is 5 (rules 23 and 25) | TRUE | `ReopenedWindow`, `AttentionLimit` |
| N11 | For each cell: `ActorID`, `Visibility`, `IncludeInternal`, `AllowedForViewer`, `ResolveQueue`, `CountFiltered` (rule 15) | TRUE | the cell loop, in that order |
| N12 | The trend runs first for staff, with a filter of the actor and the visibility only (rules 7 and 32) | TRUE | `VolumeByDay(ctx, ticket.Filter{ActorID: v.UserID, Visibility: vis}, tz, now)` before `SLAEnabled` |
| N13 | An SLA read failure is logged as a warning and read as off (rule 9) | TRUE | `slog.WarnContext`, `slaOn = false` |
| N14 | `queues` is never `null`; `attention` and `volume` are `null` for a requester (rules 20, 21 and 31) | TRUE | `resp.Queues = []dashboardQueue{}`; the two other members are set only inside `if staff` |

## Gap list

None new. The drift test compares the count's unmarked copy with the list's (whole-text
comparison) and the list's own unmarked copy with nothing; the first review recorded this and
[[viewer-layer]] rule 38 owns it.

## Diagram check

Unchanged and right.

## Required fixes

None.

## What I could not check

- No Go test was run; the `TestDashboard_*` tests were not re-read in this round.
- The page and the health card (rules 39 to 50) were not re-read; the fixer did not change them.
