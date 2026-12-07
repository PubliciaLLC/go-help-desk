---
title: Package dashboard
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/domain/dashboard/**
design_sections:
  - Dashboard
migrations: []
openapi_tags:
  - Tickets
aliases: [dashboard package]
---
# Package dashboard

`backend/internal/domain/dashboard`

## Responsibility

The package holds two rules of the dashboard. The first is which queue cells a role sees in the queue strip, and what each cell counts. The second is how the needs-attention rows are picked from lists that the caller has already read. It does not run any query and does no HTTP. The handler reads the tickets, the statuses and the settings, and it calls the ticket package to build each count's filter and list.

## Imports

- Allowed: `github.com/google/uuid`, the standard library, and two domain packages: `ticket` (the `Scope`, `Filter` and `Ticket` types) and `user` (the role type). Both are allowed by the domain-to-domain rule in [[layering-and-dependencies]].
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Cell` | type | A queue-strip number: a Key that the page uses for its label and link, a `ticket.Scope` and a `ticket.Filter` (src: backend/internal/domain/dashboard/cells.go#Cell) |
| `Cells` | func | The strip for a role, in display order. It takes the role and whether SLA tracking is on (src: backend/internal/domain/dashboard/cells.go#Cells) |
| `AttentionReason` | type | The reason a row needs attention: `breached`, `at_risk`, `unassigned` or `reopened` (src: backend/internal/domain/dashboard/attention.go#AttentionReason) |
| `AttentionLimit` | const | 5 rows (src: backend/internal/domain/dashboard/attention.go#AttentionLimit) |
| `ReopenedWindow` | const | 7 days: how far back a reopened ticket still counts (src: backend/internal/domain/dashboard/attention.go#ReopenedWindow) |
| `AttentionList` | type | One reason and the tickets it picked (src: backend/internal/domain/dashboard/attention.go#AttentionList) |
| `AttentionItem` | type | One row: the reason, the instant its age is measured from, and the ticket (src: backend/internal/domain/dashboard/attention.go#AttentionItem) |
| `PickAttention` | func | Merges the lists in the order given, takes each ticket once, and stops at the limit (src: backend/internal/domain/dashboard/attention.go#PickAttention) |
| `since` | func | The instant a row's age is measured from: the reopen instant for a reopened row that has one, otherwise the creation instant (src: backend/internal/domain/dashboard/attention.go#since) |

## Rules

1. A role that is not staff or administrator gets one cell, `my_tickets`, with the scope "mine" and the `ExcludeClosed` filter (Resolved tickets are kept; only Closed is excluded). (src: backend/internal/domain/dashboard/cells.go#Cells) (test: backend/internal/domain/dashboard/cells_test.go#TestCells)
2. Staff and administrators get `assigned_to_me` and `my_groups`, then the two SLA cells only when SLA tracking is on, then `awaiting_my_reply`, in that order. Every cell excludes closed tickets. (src: backend/internal/domain/dashboard/cells.go#Cells) (test: backend/internal/domain/dashboard/cells_test.go#TestCells)
3. No two cells in the strip share a key. (test: backend/internal/domain/dashboard/cells_test.go#TestCells)
4. `PickAttention` takes the lists in the order given. A ticket that appears in more than one list is listed once, under the first reason that lists it. (src: backend/internal/domain/dashboard/attention.go#PickAttention) (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention)
5. The result stops at the limit. A zero limit returns an empty list. (src: backend/internal/domain/dashboard/attention.go#PickAttention) (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention)
6. `PickAttention` never returns nil, so an empty result is an empty list. (src: backend/internal/domain/dashboard/attention.go#PickAttention) (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention)
7. A reopened row's age runs from its last reopen. A row with no reopen instant falls back to its creation instant. (src: backend/internal/domain/dashboard/attention.go#since) (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention)
8. The handler lists the reasons in the order breached, at risk, unassigned, reopened. It skips breached and at risk unless SLA tracking is on, and skips unassigned unless the available queue is open to the caller. Reopened is always listed. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_AttentionRowsAndSince) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_UnassignedFollowsTheAvailableSetting) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_SLAOffHasNoSLACellAndNoSLAReason)
9. The handler reads each reason's list with a limit of `AttentionLimit`, and the reopened list only for tickets reopened within `ReopenedWindow` of now. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ReopenedRowSinceIsTheReopenInstant) (test: backend/internal/domain/dashboard/attention_test.go#TestAttentionConstants)
10. The handler counts as open every status except the system statuses Resolved and Closed. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ResolvedAndClosedAreNotAttention)

> [!question] No test pins this. The code keeps a status an administrator has since retired in the open set, and no test names that case.
11. The handler answers with the strip and the list, and leaves the two SLA cells out when the SLA setting cannot be read, rather than failing the whole response. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard)

> [!question] No test pins this.

## Edge cases

1. A requester who asks for the dashboard gets only `my_tickets`, with or without SLA tracking. (test: backend/internal/domain/dashboard/cells_test.go#TestCells)
2. A ticket reopened more than seven days ago is not listed under the reopened reason. The handler filters on `ReopenedAfter`; the domain does not check it. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ReopenedRowSinceIsTheReopenInstant)

## Who calls it

- `backend/internal/server/handler_dashboard.go` is the only importer. It serves `GET /api/v1/dashboard` (src: docs/api/openapi.yaml#getDashboard). It builds each `ticket.Filter` from `Cell.Scope` and `Cell.Filter`, and passes the lists to `PickAttention`.

## Tests

- `backend/internal/domain/dashboard/cells_test.go`: `TestCells`, a table over the four role and SLA combinations, and a check that no key repeats.
- `backend/internal/domain/dashboard/attention_test.go`: `TestPickAttention` (a table: order, de-duplication, limit, reopened instants) and `TestAttentionConstants` (the limit is 5 and the window is 7 days).
- `backend/internal/server/handler_dashboard_test.go` pins the endpoint: the attention rows and their order, the reopened window, the unassigned and SLA switches, the open statuses and the count-equals-list rule (`TestDashboard_EachCountEqualsTheList`).

## Chapters it serves

- [[dashboard]]: the queue strip, the needs-attention list and the 30-day trend.
- [[ticket-list-views-and-filters]] for the `ticket.Filter` that each cell and reason reuses.
- [[sla-tracking]] for the breached and at-risk reasons.
- [[requester-view-and-visibility]] for what a requester may see.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] The cells' counts are meant to equal the list GET `/tickets` would return for the same filter (the `Cell` comment). `TestDashboard_EachCountEqualsTheList` pins that equality for the endpoint. The package itself does not check it. Confirm that no cell has a criterion the list does not share.
