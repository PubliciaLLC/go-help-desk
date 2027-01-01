---
title: Dashboard
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/dashboard/**
  - backend/internal/server/handler_dashboard.go
  - backend/internal/server/tz.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/queries/tickets.sql
  - backend/queries/ticket_ccs.sql
  - backend/internal/database/migrations/000068_tickets_done_at_index.up.sql
  - frontend/src/pages/DashboardPage.tsx
  - frontend/src/components/dashboard/**
  - frontend/src/components/charts/AreaChart.tsx
  - frontend/src/components/charts/VolumeTrend.tsx
  - frontend/src/components/charts/geometry.ts
  - frontend/src/components/charts/tones.ts
  - frontend/src/components/charts/ChartLegend.tsx
  - frontend/src/lib/dashboard.ts
  - frontend/src/lib/adminHealth.ts
  - frontend/src/lib/format.ts
  - frontend/src/api/dashboard.ts
design_sections:
  - "Dashboard"
migrations: ["000068"]
openapi_tags: [Tickets]
aliases: [dashboard, queue strip, needs attention, volume trend, health card]
---

# Dashboard

The dashboard is the page a signed-in person lands on (`/dashboard`). Above the status cards it shows a **queue strip** of counts. For staff and administrators it adds a **needs-attention list** of up to five tickets and a **30-day volume trend**. For administrators it adds a **health card**. The strip, the list and the trend come from one endpoint, `GET /api/v1/dashboard`. Every count and every attention row is computed through the same visibility, queue and SQL `WHERE` as `GET /tickets`; the trend runs its own query, which carries a copy of the list's visibility block. So the dashboard has no second definition of who may see what. The health card is frontend only. A requester's dashboard counts only the tickets they reported: a ticket they are copied on is never in it (see [[copy-recipients]]).

**Spec:** `DESIGN.md`, section "Dashboard". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: `GET /api/v1/dashboard` (queue cells, attention list, trend), the `tz` parameter, the count query and its drift test, the trend query and its index, the dashboard page and its four new blocks, the health card's rules, the chart primitives the trend uses.
Out: the `awaiting_reply` and `held_by` list filters and the list views, which are in [[ticket-list-views-and-filters]]. Copy recipients and their `relation` picker, which are in [[copy-recipients]]. Ticket visibility and scope enforcement, which are in [[viewer-layer]] and [[groups-and-scope]]. SLA buckets (`breached`, `at_risk`), which are in [[sla-tracking]]. The KPI reports, which reuse the trend query and the chart module, are in [[kpi-reports]]. The status cards and By Client are older parts of the page and are named here only to say they are unchanged.

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Queue cell**: one number on the strip. It is a key, a `ticket.Scope` and a `ticket.Filter`; its count is the length of the ticket list its link opens. See [[glossary#Queue]] and [[glossary#Scope]].
- **Attention reason**: why a ticket is on the needs-attention list: `breached`, `at_risk`, `unassigned` or `reopened`.
- **Since**: the instant an attention row's age is measured from. It is `created_at`, or for a `reopened` row `last_reopened_at`.
- **Volume day**: one local calendar day in the caller's time zone, with the count of tickets created and the count resolved on it.
- **Finish instant**: `COALESCE(resolved_at, closed_at)`. A ticket is "resolved on a day" when its finish instant falls on that day.
- **Visibility block**: the first `AND` group of `ListTicketsFiltered`'s `WHERE`, between the comment lines `-- visibility: begin` and `-- visibility: end`. It has three arms: everything (`unrestricted`); the requester arm (`reporter_only`), which admits a ticket the caller reported unless `exclude_reported` is set, or any ticket whose id is in `copied_ticket_ids`; and the scoped arm (neither flag), which admits a ticket the caller reported, is assigned to, or that is assigned to one of their groups or inside a category or type their groups cover. Each of the nine queries in rule 19 carries one or two copies. (src: backend/queries/tickets.sql:416) See [[glossary#Ticket scope enforcement]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `tickets` | reads only: visibility columns (`reporter_user_id`, `assignee_user_id`, `assignee_group_id`, `category_id`, `type_id`), `status_id`, `created_at`, `resolved_at`, `closed_at`, `last_reopened_at`, `updated_at` | [[data-tickets#tickets]] |
| `statuses` | reads: the list of statuses, to build the "open" set for attention rows, and the Closed and Resolved system statuses in SQL | [[data-tickets#statuses]] |
| `ticket_replies` | reads (through the list query) for `awaiting_reply`: the newest public reply (`internal` false), ordered by `created_at` then `id` descending, its copy flag (`by_cc`) and its author | [[data-tickets#ticket_replies]] |
| `users` | reads (through the list query) the role of a reply's author | [[data-identity-and-sessions#users]] |
| `ticket_ccs` | not read: the store reads a caller's copied ticket ids (`ListCopiedTicketIDs`, which takes the user id and a `guest_tickets` flag) only for a request that takes copies (rule 21), which the dashboard never makes | [[data-tickets#ticket_ccs]] |
| `sla_records`, `sla_policies` | reads (through the list query's SLA lateral) for the `sla_*` cells and the SLA reasons | [[data-sla#sla_records]], [[data-sla#sla_policies]] |
| `group_members`, `group_scopes` | reads the caller's groups (for `my_groups` and for scoped visibility) and what they cover (scoped visibility only), through `filterParams` | [[data-catalogue-and-groups#group_members]], [[data-catalogue-and-groups#group_scopes]] |
| `settings` | reads `sla_enabled` and `available_queue_roles` | [[settings-keys]] |

The dashboard writes nothing. Migration `000068` adds one index, `tickets_done_at_idx` on `(COALESCE(resolved_at, closed_at))`, for the trend's resolved arm; it changes no data. (src: backend/internal/database/migrations/000068_tickets_done_at_index.up.sql:14) See [[search-and-indexes]].

## Rules

### The endpoint

1. `GET /api/v1/dashboard` is mounted in the API router with `RequireRole(admin, staff, user)`, `RequireMFA`, `RequireResource(tickets)` and `BuildViewer`, the same per-route chain as `GET /statuses`. An API key or OAuth client needs `tickets:read`. A session that owes a second factor is refused `403` `mfa_required` before the viewer is built. (src: backend/internal/server/server.go#Server.buildRouter) (spec: DESIGN.md, section "Dashboard") (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_NeedsTicketsRead) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/viewer_test.go#TestBuildViewer_NotBuiltForAHalfSignedInSession)
2. In the capability table the `dashboard` row is refused to Anonymous and Guest, `own` for Requester and CC, and allowed for Staff and Admin; no MCP tool is declared for it. `RouteCaps` maps `GET /api/v1/dashboard` to that row. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/routes.go#RouteCaps)
3. The handler reads one query parameter, `tz`. `parseTZ` returns `UTC` when it is absent or empty. Otherwise it accepts at most 64 bytes (`maxTZLen`, Go `len`, so bytes) of `A-Z a-z 0-9 _ + - /` and answers anything else `400 bad_request` "invalid tz". (src: backend/internal/server/tz.go#parseTZ) (src: backend/internal/server/tz.go#validTZ) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZ)
4. The `tz` syntax check runs first, before the viewer is examined, so a requester with a malformed `tz` gets `400` too. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZ)
5. A viewer that `ticket.ActorOf` cannot turn into an actor (no account kind, or a nil user id) is answered `401 unauthorized` "authentication required". (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/domain/ticket/actor.go#ActorOf)
6. Visibility is `ticket.TicketVisibility(viewer)`: `VisibilityAll` for an administrator and for staff while scope enforcement is off, `VisibilityScoped` for staff while it is on, `VisibilityReporter` for everyone else. (src: backend/internal/domain/ticket/visibility.go#TicketVisibility) (spec: DESIGN.md, section "Dashboard")
7. For staff and administrators the trend runs before every other query, so a zone Postgres does not know is refused before other work. `localToday` maps SQLSTATE `22023` to `ticket.ErrUnknownTimeZone`, and the handler answers it `400 bad_request` "unknown time zone". (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/database/ticketstore/ticketstore.go#localToday) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZUnknownToPostgres)
8. A requester runs no trend, so a well-formed but unknown zone is never sent to Postgres and the requester gets `200`. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZ)
9. `sla_enabled` is read once per request. A read failure is logged as a warning and treated as off for this response. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/domain/admin/service.go#Service.SLAEnabled) (spec: DESIGN.md, section "Dashboard")
10. Whether the Available queue is open to the caller is `availableQueueOpen`: always for an administrator; for staff, `admin.Service.AvailableQueueAllowed("staff")`, which is true when `available_queue_roles` contains `staff`; false for everyone else. `AvailableQueueRoles` answers no roles when the read fails or the stored value does not decode, so staff then get no `unassigned` rows. (src: backend/internal/server/doors.go#Server.availableQueueOpen) (src: backend/internal/domain/admin/service.go#Service.AvailableQueueAllowed) (src: backend/internal/domain/admin/service.go#Service.AvailableQueueRoles) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_UnassignedFollowsTheAvailableSetting)
11. A failed count, status list, attention list or trend (other than an unknown time zone, rule 7), and a cell filter that `AllowedForViewer` or `ResolveQueue` refuses, is answered `500 internal_error` "an internal error occurred" for the whole response, and the handler logs the error. The two settings reads in rules 9 and 10 fail soft instead. A fault reading the settings the viewer is built from is answered `500 internal_error` before the handler runs (`BuildViewer`). The handler caches nothing. No server-built cell sets a filter a requester may not send, so the refused-filter path is not reached today. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/middleware/viewer.go#BuildViewer) (spec: DESIGN.md, section "Dashboard") (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError) No test pins the handler's own `500` on a failed count, list or trend.

### The queue strip

12. `dashboard.Cells(role, slaOn)` is the strip as data, in display order. Staff and administrators get `assigned_to_me`, `my_groups`, then `sla_breached` and `sla_at_risk` only while SLA tracking is on, then `awaiting_my_reply`. Any other role gets one cell, `my_tickets`. (src: backend/internal/domain/dashboard/cells.go#Cells) (spec: DESIGN.md, section "Dashboard") (test: backend/internal/domain/dashboard/cells_test.go#TestCells)
13. Each cell is a scope and a filter, every one with `ExcludeClosed` true (the list's `include_closed=false`), as in this table. (src: backend/internal/domain/dashboard/cells.go#Cells)

    | Key | Scope | Extra filter | Page link (`QUEUE_CELLS`) | Label |
    |---|---|---|---|---|
    | `assigned_to_me` | `assigned_to_me` | none | `/tickets?view=me` | Assigned to me |
    | `my_groups` | `my_groups` | none | `/tickets?view=groups` | My groups |
    | `sla_breached` | `assigned_to_me` | `SLA: breached` | `/tickets?view=me&sla=breached` | Breached |
    | `sla_at_risk` | `assigned_to_me` | `SLA: at_risk` | `/tickets?view=me&sla=at_risk` | At risk |
    | `awaiting_my_reply` | `assigned_to_me` | `AwaitingReply: true` | `/tickets?view=me&awaiting_reply=true` | Awaiting my reply |
    | `my_tickets` | `mine` | none | `/tickets` | Your tickets |

    `TestCells` holds each cell's scope and filter equal to what `ParseScope` and `ParseListFilter` make of the parameter string DESIGN gives for it. (src: backend/internal/domain/dashboard/cells.go#Cells) (src: frontend/src/lib/dashboard.ts#QUEUE_CELLS) (test: backend/internal/domain/dashboard/cells_test.go#TestCells) (test: frontend/src/lib/dashboard.test.ts#"has exactly the six keys of the table, each with a label")
14. `ExcludeClosed` excludes only the Closed system status, so the cells count Resolved tickets that are not yet Closed. (src: backend/queries/tickets.sql:483) (src: backend/internal/domain/dashboard/cells.go#Cells)
15. For each cell the handler sets `ActorID`, `Visibility` and `IncludeInternal` (true for staff and administrators), calls `Filter.AllowedForViewer`, resolves the queue with `ticket.ResolveQueue(cell.Scope, f, viewer, availableOK)`, and counts with `ticket.Service.CountFiltered`. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/domain/ticket/scope.go#ResolveQueue)
16. A cell's count equals the number of tickets `GET /tickets` returns for that cell's parameters, for an administrator, staff and a requester, with scope enforcement off and on. (src: backend/internal/database/ticketstore/ticketstore.go#Store.CountFilteredAt) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_EachCountEqualsTheList) (test: backend/internal/database/ticketstore_count_test.go#TestCountFiltered_AgreesWithTheList)
17. `Store.CountFilteredAt` forces `SearchReplies` false, fills the parameters with the list's own `filterParams`, and copies them into the count query with `countParams`, which carries every list parameter except the sort direction, the limit and the offset. (src: backend/internal/database/ticketstore/ticketstore.go#Store.CountFilteredAt) (src: backend/internal/database/ticketstore/ticketstore.go#countParams)
18. `CountTicketsFiltered` is `ListTicketsFiltered` with the select list replaced by `count(*)` and everything from `ORDER BY` to the end removed. `TestSQL_DashboardQueriesShareTheListRule` reads `queries/tickets.sql`, drops comments, collapses whitespace and fails unless that holds and unless every `visibility` block in the file is identical to the list query's one block. It needs no database. (src: backend/queries/tickets.sql:651) (test: backend/internal/database/ticketstore/dashboard_sql_test.go#TestSQL_DashboardQueriesShareTheListRule)
19. `tickets.sql` holds 11 visibility blocks at the pinned commit: one each in `ListTicketsFiltered`, `CountTicketsFiltered`, `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee` and `KPIOpenByGroup`, and two each in `TicketVolumeByDay` and `KPIPeriod`. Each block carries the copy clause of rule 21. The scoped predicate also appears, unmarked, in the `reply_hits` arm of `ListTicketsFiltered` and of `CountTicketsFiltered`, so it occurs 13 times in these nine queries; see [[viewer-layer]] rule 38. (src: backend/queries/tickets.sql:416) (test: backend/internal/database/ticketstore/dashboard_sql_test.go#TestSQL_DashboardQueriesShareTheListRule)
20. The response's `queues` is never `null`; it holds one object `{key, count}` per cell, in `Cells` order. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_KeysAndNullsPerRole)
21. The dashboard never counts a ticket the caller is only copied on. No cell, attention filter or trend filter sets `Relation` or `Copies`, so `filterParams` binds `exclude_reported` false and an empty `copied_ticket_ids`, and the requester arm of the visibility block reduces to the caller's own reported tickets. The store reads the caller's copied ticket ids only when `Filter.TakesCopied` holds, which needs `Filter.Copies` (the viewer's `CopyReach`, set only by the list door for a requester) to reach something and `relation` of `cc` or `all`; the read (`ListCopiedTicketIDs`) leaves out a guest's tickets unless the reach is every ticket. Staff and administrators do not use either parameter. (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams) (src: backend/internal/domain/ticket/filter.go#Filter.TakesCopied) (src: backend/internal/domain/ticket/filter.go#Filter.TakesReported) (src: backend/queries/ticket_ccs.sql:75) (src: backend/queries/tickets.sql:416) (spec: DESIGN.md, section "Ticket CC recipients")

    > [!question] No test pins this.
22. The `awaiting_my_reply` cell reads the newest public reply. A copy recipient's (`by_cc`) is the requester's side whatever the author's role, so it leaves the ticket awaiting the help desk. The clause is in both the list query and the count query, which the drift test holds equal. (src: backend/queries/tickets.sql:511) (Added after verified_at: `TestListFiltered_AwaitingReply_CopyRepliesCountAsTheRequesters` (`backend/internal/database/ticketstore_cc_reply_test.go`) and `TestAwaitingReply_ACopysReplyCounts` (`backend/internal/server/handler_cc_awaiting_reply_test.go`).) (test: backend/internal/database/ticketstore/dashboard_sql_test.go#TestSQL_DashboardQueriesShareTheListRule)

### Needs attention

23. Only staff and administrators get an attention list; for anyone else `attention` is `null`. `null` means "not part of your dashboard"; `[]` means "nothing to show". (src: backend/internal/server/handler_dashboard.go#dashboardResponse) (spec: DESIGN.md, section "Dashboard") (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_KeysAndNullsPerRole)
24. "Open" for the attention list is every status, active or not, except the Resolved and Closed system statuses (by `kind = system` and name), sent as `StatusIDs`. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ResolvedAndClosedAreNotAttention)
25. The base filter is the caller's visibility, the open status set, `IncludeInternal` true (the list is built only for staff, so `v.IsStaff()` is true), `Limit` 5 (`dashboard.AttentionLimit`) and sort `created` ascending. Four reasons run in this order, each one `ListFiltered` call, as in this table. Each reason's list holds at most five tickets and the merged list is capped at five, so only the five most recently updated reopened tickets are candidates for the `reopened` rows. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention)

    | Reason | Scope | Extra | Sort | Runs when |
    |---|---|---|---|---|
    | `breached` | `visible` | `SLA: breached` | created ascending | SLA tracking on |
    | `at_risk` | `visible` | `SLA: at_risk` | created ascending | SLA tracking on |
    | `unassigned` | `unassigned` | none | created ascending | `availableQueueOpen` is true |
    | `reopened` | `visible` | `ReopenedAfter: now − 7 days` | updated descending | always |

    (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (spec: DESIGN.md, section "Dashboard") (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_AttentionRowsAndSince)
26. The handler does not call `AllowedForViewer` on the attention filters; they are built by the server for staff and administrators only. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention)
27. `ReopenedAfter` is a server-only filter field: the SQL keeps a ticket whose `last_reopened_at >= reopened_after`, and a NULL parameter filters nothing. The window is the constant `dashboard.ReopenedWindow`, 7 × 24 hours. (src: backend/queries/tickets.sql:515) (src: backend/internal/domain/dashboard/attention.go#ReopenedWindow) (test: backend/internal/database/ticketstore_awaiting_test.go#TestListFiltered_ReopenedAfter) (test: backend/internal/domain/dashboard/attention_test.go#TestAttentionConstants)
28. The `unassigned` reason resolves its queue with `ResolveQueue(unassigned, …)`, so under scope enforcement it lists only unassigned tickets in the caller's scope, and staff who may not open Available get no `unassigned` rows. (src: backend/internal/domain/ticket/scope.go#ResolveQueue) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_UnassignedFollowsTheAvailableSetting) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ScopeEnforcementNarrowsEverything)
29. `dashboard.PickAttention(lists, 5)` walks the lists in order, takes each ticket the first time it appears, skips it after, and stops at five. It never returns `nil`. (src: backend/internal/domain/dashboard/attention.go#PickAttention) (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_AttentionStopsAtFive)
30. `Since` is the ticket's `CreatedAt` for `breached`, `at_risk` and `unassigned`, and its `LastReopenedAt` for `reopened`; a `reopened` ticket with a nil `LastReopenedAt` falls back to `CreatedAt`. The handler sends `since` in UTC. (src: backend/internal/domain/dashboard/attention.go#since) (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ReopenedRowSinceIsTheReopenInstant)
31. Each row's `ticket` is shaped as `GET /tickets` shapes it for the same caller: one batched `ticketViews` call (SLA status, `can_reopen`, quarantine marker) and then `viewerJSON`. The ticket object does not carry `last_reopened_at`; the reopen instant reaches the client only as `since`. (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (src: backend/internal/server/ticket_view.go#viewerJSON) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_AttentionRowsAndSince) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ReopenedRowSinceIsTheReopenInstant)
32. While SLA tracking is off the two `sla_*` cells are left out of `queues` and neither SLA reason runs. (src: backend/internal/domain/dashboard/cells.go#Cells) (src: backend/internal/server/handler_dashboard.go#Server.dashboardAttention) (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_SLAOffHasNoSLACellAndNoSLAReason)

### The volume trend

33. Only staff and administrators get a trend; for anyone else `volume` is `null`. The trend is `{tz, days}` with 30 entries, oldest first, the last being today in `tz`. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/database/ticketstore/ticketstore.go#Store.VolumeByDay) (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_ThirtyDaysOldestFirstWithZeros)
34. The trend is called with a filter that holds only the actor and the visibility; it carries none of the KPI filters (empty priorities, no category, no group). (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/database/ticketstore/ticketstore.go#Store.VolumeByDay)
35. `Store.VolumeByDay` fills the visibility parameters with `filterParams`, runs `LocalToday` to get today's date in `tz`, then runs `TicketVolumeByDay` from `today − 29` to `today`. (src: backend/internal/database/ticketstore/ticketstore.go#Store.VolumeByDay) (src: backend/queries/tickets.sql:830)
36. In `TicketVolumeByDay` a period starts at `from_day` local midnight (`since_at`) and ends at the local midnight after `to_day` (`until_at`); every range test is `>= since_at AND < until_at`. A day is a local calendar date, so a change to or from summer time is still one day. (src: backend/queries/tickets.sql:844) (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_CountsLocalDays)
37. "Created" on a day counts tickets whose `created_at`, in `tz`, falls on it. "Resolved" on a day counts tickets whose finish instant `COALESCE(resolved_at, closed_at)`, in `tz`, falls on it, which is the current resolution: a reopened ticket leaves its old day, and a later close does not move a resolution. (src: backend/queries/tickets.sql:849) (src: backend/queries/tickets.sql:883) (spec: DESIGN.md, section "Dashboard") (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_ResolvedIsTheCurrentResolution)
38. Every day is present, with zeros: the query joins the events to `generate_series(from_day, to_day, '1 day')`. (src: backend/queries/tickets.sql:918) (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_ThirtyDaysOldestFirstWithZeros)
39. The sum of `created` over the 30 days equals `CountFilteredAt` with the same visibility and `CreatedAfter` and `CreatedBefore` set to the window's first local midnight and the local midnight after today. (src: backend/queries/tickets.sql:849) (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_CreatedSumEqualsTheCreatedRangeCount)
40. The time zone reaches Postgres only as a bind parameter used in `AT TIME ZONE`; text that looks like SQL is an unknown zone. (src: backend/queries/tickets.sql:846) (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_UnknownZone)

### The page

41. The page asks for the summary with the browser's zone, `Intl.DateTimeFormat().resolvedOptions().timeZone`, under the query key `['dashboard', tz]`, with `staleTime` 60 seconds and a refetch on window focus. (src: frontend/src/pages/DashboardPage.tsx#DashboardPage) (src: frontend/src/api/dashboard.ts#getDashboard) (test: frontend/src/pages/dashboard.test.tsx#"asks for the summary in the browser time zone, and not for a requester an admin-only thing")
42. Top to bottom the page shows: the header (the title "Dashboard", "Welcome back, " and the person's display name, and a **New Ticket** link to `/tickets/new`); the health card (administrators); the strip, headed "Your queue" ("Your tickets" for a requester); the status cards; for staff and administrators "Needs attention" and "Tickets in the last 30 days" side by side from `lg`; **View all tickets** (to the Search view for staff and administrators, to `/tickets` for a requester); By Client (administrators). (src: frontend/src/pages/DashboardPage.tsx#DashboardPage) (test: frontend/src/pages/dashboard.test.tsx#"shows an administrator the health card at the top, above the queue strip") (test: frontend/src/pages/dashboard.test.tsx#"keeps the status cards, View all tickets and By Client as they were")
43. While the summary loads each of its blocks shows a `Spinner` in a box of fixed minimum height (`min-h-[5rem]` for the strip, `min-h-[14rem]` for Needs attention and for the trend; a requester has only the strip). If it fails, one alert, "The dashboard summary could not be loaded.", with **Retry**, replaces the strip, the list and the trend; the status cards and By Client still show. (src: frontend/src/pages/DashboardPage.tsx#DashboardPage) (test: frontend/src/pages/dashboard.test.tsx#"replaces the three blocks with one message and keeps the rest") (test: frontend/src/pages/dashboard.test.tsx#"Retry asks again and shows the blocks when it works")
44. The strip is a `<nav>` named by its heading, holding one link per cell in the server's order. Each link reads as one phrase ("4 Assigned to me"), and its target is the cell's address parsed by the ticket list's own `parseTicketSearch`. A key the page does not know is skipped. (src: frontend/src/components/dashboard/QueueStrip.tsx#QueueStrip) (src: frontend/src/lib/dashboard.ts#knownCells) (test: frontend/src/components/dashboard/QueueStrip.test.tsx#"ignores a key it does not know") (test: frontend/src/components/dashboard/QueueStrip.test.tsx#"reads each cell as one phrase")
45. Only the two SLA counts are coloured, and only above zero: `sla_breached` uses the danger tone and `sla_at_risk` the warning tone; at zero they are faint. Other counts use the normal text colour. A zero is shown as `0`. (src: frontend/src/components/dashboard/QueueStrip.tsx#countTone) (test: frontend/src/components/dashboard/QueueStrip.test.tsx#"shows a zero as 0")
46. The strip is two columns at base, three from `sm`, five from `lg`; each cell is at least 44 px tall on a coarse pointer. (src: frontend/src/components/dashboard/QueueStrip.tsx#QueueStrip) (test: frontend/src/components/dashboard/QueueStrip.test.tsx#"lays out two, three and five columns at base, sm and lg") (test: frontend/src/components/dashboard/QueueStrip.test.tsx#"makes every cell at least 44px tall on a coarse pointer")
47. Needs attention is a list of links, never a table. A row shows the tracking number, the reason badge (Breached danger, At risk warning, Unassigned muted, Reopened the existing `ReopenedBadge`), the subject (wrapped, not cut), and "opened " or "reopened " followed by `fmtAgo(since)`, with the full local time in the `title`. An empty list says "Nothing needs attention right now." (src: frontend/src/components/dashboard/NeedsAttention.tsx#NeedsAttention) (test: frontend/src/components/dashboard/NeedsAttention.test.tsx#"is a list of links to the tickets, never a table") (test: frontend/src/components/dashboard/NeedsAttention.test.tsx#"says reopened, from since and not from created_at, on a reopened row") (test: frontend/src/components/dashboard/NeedsAttention.test.tsx#"says nothing needs attention")
48. `fmtAgo(iso, now)` floors to one unit: under 60 seconds, a future instant, or an unreadable date is "just now"; then "N minute(s) ago", "N hour(s) ago", "N day(s) ago", singular at 1, with no weeks, months or years. (src: frontend/src/lib/format.ts#fmtAgo) (test: frontend/src/lib/format.test.ts#"120 days: no larger unit") (test: frontend/src/lib/format.test.ts#"is just now")
49. The trend is `VolumeTrend` over `AreaChart`: Created in blue and Resolved in green, only the first and last day labelled as day and month ("26 Oct"), built from the date's own parts (not a `Date`, so the zone cannot move it), a legend with each series' 30-day total, and, when every day is zero, the box keeps its height and says "No tickets were created or resolved in the last 30 days." (src: frontend/src/components/charts/VolumeTrend.tsx#VolumeTrend) (test: frontend/src/components/charts/VolumeTrend.test.tsx#"labels the first and last day as day and month, from the date alone") (test: frontend/src/components/charts/VolumeTrend.test.tsx#"draws Created in blue and Resolved in green over the 30 days") (test: frontend/src/components/charts/VolumeTrend.test.tsx#"keeps its box and says so when every day is zero")
50. `AreaChart` is inline SVG with no text inside it, 160 px high by default and as wide as its container. It draws the series in order, the first underneath, each as a 2 px line over a fill at 15% opacity, in the tones `text-chart-blue` and `text-chart-green`. Its axis shows only the maximum, which is the largest value rounded up by `niceCeiling` to 1, 2, 5 or 10 times a power of ten (1 when the largest value is zero or less). A visually hidden table holds every day's values, and the SVG's accessible name is "Tickets created and resolved per day, last 30 days". The component throws when a series has a different number of values than there are labels. (src: frontend/src/components/charts/AreaChart.tsx#AreaChart) (src: frontend/src/components/charts/geometry.ts#niceCeiling) (src: frontend/src/components/charts/tones.ts#TONE_CLASS) (src: frontend/src/components/charts/VolumeTrend.tsx#VolumeTrend)

### The health card

51. The health card is shown to administrators only and is frontend only. It reads the banner's security-warnings query and the settings dump under the query key `['admin', 'settings']`; it adds no endpoint. (src: frontend/src/components/dashboard/AdminHealthCard.tsx#AdminHealthCard) (test: frontend/src/pages/dashboard.test.tsx#"makes no request of its own for the card: the banner and the card share one of each")
52. `adminHealthItems(warnings, settings)` returns, in the order of this table, the items whose condition holds; a missing field yields no item. (src: frontend/src/lib/adminHealth.ts#adminHealthItems)

    | id | Shown when | Severity | Text | Link and place |
    |---|---|---|---|---|
    | `update` | `warnings.update` present | info | "Version <latest> is available (you run <current>)." | the release URL from the warning, "Release notes", new tab |
    | `sla-alerts-off` | `settings.sla_enabled === true` and `settings.sla_alerts_enabled === false` | amber | "SLA tracking is on, but breach and at-risk alerts are off." | `/admin/settings/email`, "Email → Notifications → SLA alerts" |
    | `passkey-suspended` | `warnings.passkeys` present and its `suspended_roles` non-empty | amber | "The passkey requirement is suspended for <roles joined by ", ">: passkeys are unavailable (<reason>)." | `/admin/settings/authentication`, "Authentication → Multi-factor authentication" |
    | `saml-required-not-loaded` | `warnings.saml_required_not_loaded` truthy | red | "SAML is required for staff and users but is not working, so they cannot sign in. Administrators can still sign in with a password." | `/admin/settings/authentication`, "Authentication → SAML" |
    | `scanner-down` | `warnings.attachment_scanning` present, its `policy` is not `off` and it is not `reachable` | red | "The attachment scanner is unreachable. " followed by the warning's `effect` sentence, trimmed | `/admin/settings/attachments`, "File Attachments → Malware scanning" |

    (src: frontend/src/lib/adminHealth.ts#adminHealthItems) (spec: DESIGN.md, section "Dashboard") (test: frontend/src/lib/adminHealth.test.ts#"gives all five in the table order") (test: frontend/src/lib/adminHealth.test.ts#"does not infer the SLA item from settings that have not loaded")

    The 1.3.0 upgrade notes describe a card that lists "up to four things" (the release, SLA alerts, passkeys and the scanner); DESIGN.md says five, four from #675 and the SAML item added after. The code has five. (doc: docs/upgrade-notes-1.3.0.md, section "Dashboard: Your Queue, Needs Attention, a 30-Day Trend and a Health Card (#675)") (spec: DESIGN.md, section "Dashboard")
53. If either query has failed the card says "Health checks could not be loaded." with a Retry that refetches both. Otherwise it renders nothing until both queries have data, so "No problems to report." appears only once both have answered. With data and no items the card is that one muted line; with items it is a list, each item a row with its text and a link to where it is fixed. It has no Hide. (src: frontend/src/components/dashboard/AdminHealthCard.tsx#AdminHealthCard) (test: frontend/src/components/dashboard/AdminHealthCard.test.tsx#"is one muted line when there is nothing to report") (test: frontend/src/components/dashboard/AdminHealthCard.test.tsx#"says nothing while the two queries are in flight") (test: frontend/src/components/dashboard/AdminHealthCard.test.tsx#"has no Hide")

## Edge cases

1. `tz` of 65 bytes, a space, a quote, a semicolon, a non-ASCII letter or a backslash: `400 bad_request` "invalid tz". A requester sending a space gets the same answer. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZ)
2. `tz` of exactly 64 bytes that Postgres does not know, or `Mars/Olympus_Mons`, from staff: `400 bad_request` "unknown time zone". (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZUnknownToPostgres)
3. `tz=Etc/GMT%2B5` (a `+` in the name): accepted, and echoed as `Etc/GMT+5`. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_TZ)
4. A ticket that is both breached and unassigned, seen by an administrator: listed once, as `breached`. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_AttentionRowsAndSince)
5. A ticket reopened eight days ago: not in the attention list; one reopened within seven days: listed with `since` equal to its reopen instant. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ReopenedRowSinceIsTheReopenInstant)
6. Seven breached tickets: the five oldest are listed. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_AttentionStopsAtFive)
7. A Resolved or a Closed ticket past its SLA target: not an attention row. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ResolvedAndClosedAreNotAttention)
8. `available_queue_roles` absent or `["admin"]`, as staff: no `unassigned` reason; an administrator gets it whatever the setting says. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_UnassignedFollowsTheAvailableSetting)
9. Scope enforcement on, staff whose group covers no category: attention rows and the trend count only tickets they reported, are assigned, or whose group holds them; adding a category scope brings the rest back; an administrator is never narrowed. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_ScopeEnforcementNarrowsEverything)
10. A ticket created one second before the window's first local midnight: not counted. (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_ThirtyDaysOldestFirstWithZeros)
11. A window that crosses New York's 25-hour day (1 November 2026): each ticket counts on its local day. (test: backend/internal/database/ticketstore_volume_test.go#TestVolumeByDay_CountsLocalDays)
12. A reopened `PickAttention` input with no `LastReopenedAt`: `since` is `CreatedAt`, no panic. (test: backend/internal/domain/dashboard/attention_test.go#TestPickAttention)
13. An API key with only `users:read`: `403`; with `tickets:read`: `200`; no credential: `401`. (test: backend/internal/server/handler_dashboard_test.go#TestDashboard_NeedsTicketsRead)
14. The server sends a queue key the page does not know: the cell is not drawn. (test: frontend/src/lib/dashboard.test.ts#"ignores a key it does not know")
15. Statuses not yet loaded on a reopened attention row: the Reopened badge still shows. (test: frontend/src/components/dashboard/NeedsAttention.test.tsx#"shows the reopened badge even before the statuses have loaded")
16. A requester's dashboard: the strip of one cell and nothing else new. (test: frontend/src/pages/dashboard.test.tsx#"shows a requester the strip of one cell and nothing else new")
17. A requester who is copied on someone else's ticket: the `my_tickets` count does not include it, though `GET /tickets?relation=cc` lists it while a copy reaches that ticket (the copy switch is on and the guest position admits it). (src: backend/internal/database/ticketstore/ticketstore.go#Store.filterParams)

    > [!question] No test pins this.
18. A copy recipient who replies after the help desk: the ticket counts as awaiting the help desk again. A copy's internal note changes nothing. (src: backend/queries/tickets.sql:511) (Added after verified_at: `TestListFiltered_AwaitingReply_CopyRepliesCountAsTheRequesters` (`backend/internal/database/ticketstore_cc_reply_test.go`) and `TestAwaitingReply_ACopysReplyCounts` (`backend/internal/server/handler_cc_awaiting_reply_test.go`).)
19. A staff member who belongs to an archived group: `my_groups` still counts that group's tickets, and under scope enforcement its scope rows still admit tickets, because the two queries `filterParams` reads the caller's groups and scope through do not read `groups.active`. See [[groups-and-scope]]. (src: backend/queries/groups.sql:51) (src: backend/queries/tickets.sql:265)

    > [!question] No test pins this.

## Flows

```mermaid
sequenceDiagram
    participant C as Client
    participant R as Route chain
    participant H as handleGetDashboard
    participant T as ticket.Service
    participant S as ticketstore
    C->>R: GET /api/v1/dashboard?tz=...
    R->>R: RequireRole, RequireMFA, RequireResource(tickets), BuildViewer
    R->>H: request with viewer
    H->>H: parseTZ (400 invalid tz)
    H->>H: ActorOf (401) and TicketVisibility
    alt staff or admin
        H->>T: VolumeByDay(actor, visibility, tz, now)
        T->>S: filterParams, localToday (22023 to ErrUnknownTimeZone), TicketVolumeByDay
        S-->>H: 30 days, or 400 unknown time zone
    end
    H->>H: SLAEnabled (error is off), availableQueueOpen
    loop each dashboard.Cells entry
        H->>H: AllowedForViewer, ResolveQueue
        H->>T: CountFiltered
    end
    alt staff or admin
        H->>T: ListStatuses, then ListFiltered per reason
        H->>H: PickAttention(limit 5), ticketViews, viewerJSON
    end
    H-->>C: 200 {queues, attention, volume}
```

Caption: the order `handleGetDashboard` runs its steps; the per-route middleware runs after the root authentication middleware has identified the caller. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard) (src: backend/internal/server/server.go#Server.buildRouter)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/dashboard` | `getDashboard` (src: docs/api/openapi.yaml#getDashboard) | row `dashboard`: Anonymous no, Guest no, Requester own, CC own, Staff yes, Admin yes; machine credentials need `tickets:read` |

Request: query `tz` (optional, IANA name). Response `200`:

| Field | Type | Requester | Staff, admin |
|---|---|---|---|
| `queues` | array of `{key, count}` | one cell, `my_tickets` | three or five cells (rule 12) |
| `attention` | array of `{reason, since, ticket}` or `null` | `null` | up to five rows; `[]` when none |
| `volume` | `{tz, days: [{date, created, resolved}]}` or `null` | `null` | 30 days |

Errors: `400 bad_request` "invalid tz" or "unknown time zone"; `401`; `403` (role, second factor or credential scope); `500 internal_error` for any store failure. (src: backend/internal/server/handler_dashboard.go#dashboardResponse) (src: backend/internal/domain/ticket/ticket.go#DayVolume)

### MCP tools

Not applicable: no MCP tool mirrors the dashboard; a machine caller counts with `list_tickets`. (src: backend/internal/domain/capability/table.go#buildTable)

### UI

- `frontend/src/pages/DashboardPage.tsx`: the page (route `/dashboard`, guard `dashboardGuard` in `frontend/src/router.tsx`: it requires a signed-in person, takes them back once to a stored return address if the sign-in left one, and sends an administrator to `/after-upgrade` when the post-upgrade wizard is due). See [[fe-pages]] and [[routing-and-guards]].
- `frontend/src/components/dashboard/QueueStrip.tsx`, `NeedsAttention.tsx`, `AdminHealthCard.tsx`; `frontend/src/components/charts/VolumeTrend.tsx`, `AreaChart.tsx`, `ChartLegend.tsx`, `geometry.ts`, `tones.ts`. See [[fe-components]].
- `frontend/src/lib/dashboard.ts` (`QUEUE_CELLS`, `knownCells`, `addressSearch`), `frontend/src/lib/adminHealth.ts`, `fmtAgo` in `frontend/src/lib/format.ts`. See [[fe-lib]].
- `frontend/src/api/dashboard.ts` (`getDashboard(tz?)`). See [[fe-api]].

![Admin dashboard with an SLA notice, the queue counts, the Needs attention list, a 30-day volume chart and the By Client cards](../../assets/screenshots/02-dashboard.png)

*Screen: dashboard, signed in as Alex Rivera (admin), extras seed. Shot 02-dashboard.png, captured at 7ca7e671078d.*

## Configuration

- [[settings-keys#sla_enabled]]: on adds the two `sla_*` cells and the two SLA attention reasons; a failed read is off.
- [[settings-keys#available_queue_roles]]: when it contains `staff`, staff get `unassigned` attention rows.
- [[settings-keys#ticket_scope_enforced]]: on narrows a staff member's counts, rows and trend to their scope (through the viewer).
- [[settings-keys#sla_alerts_enabled]]: read by the health card from the settings dump.

- [[settings-keys#ticket_cc_enabled]]: loaded into the viewer with the guest position as `CopyReach` (`admin.CopyReachOf`), and not used by the dashboard. Its filters never set `Copies`, so copies stay out of every count whatever the switch says (rule 21).

The attention limit (5) and the reopened window (7 days) are constants, not settings. No environment variable is read. (src: backend/internal/domain/dashboard/attention.go#AttentionLimit)

## Events and audit

Not applicable: the dashboard reads only. It raises no event and writes no audit entry. (src: backend/internal/server/handler_dashboard.go#Server.handleGetDashboard)

## Security notes

- **One visibility rule.** Every count, row and trend day is computed from `TicketVisibility`, and every count and row also through `ResolveQueue` and the list query's `WHERE`; the trend carries a copy of the visibility block. The SQL drift test fails the build when any copy of the block differs from the list's in anything but comments and whitespace. See [[viewer-layer]] and [[adr-0013-viewer-layer]].
- **Copies.** A requester's dashboard never reaches a ticket they are only copied on (rule 21), and a copy recipient's public reply counts for `awaiting_my_reply` as the requester's does (rule 22). See [[copy-recipients]].
- **Requesters.** A requester gets one count over their own tickets and nothing else; the `awaiting_reply` filter that would disclose author roles is staff-only (see [[ticket-list-views-and-filters]]), and no requester cell sets it.
- **Reopen instant.** `last_reopened_at` is not on the ticket object; it is sent only as `since` on a `reopened` row, and only to staff and administrators.
- **Time zone input.** `tz` is limited to 64 bytes of a fixed character set before it reaches Postgres, and Postgres receives it as a bind parameter.
- **Capability table.** The `dashboard` row and its cells are in [[capability-table]] ([[adr-0015-capability-table]]).

## Tests that pin it

- `backend/internal/domain/dashboard/cells_test.go#TestCells`: keys and order per role and SLA toggle; each cell's scope, filter and queue match DESIGN's parameter strings.
- `backend/internal/domain/dashboard/attention_test.go#TestPickAttention`, `#TestAttentionConstants`: order, de-duplication, limit, `Since`, constants.
- `backend/internal/database/ticketstore/dashboard_sql_test.go#TestSQL_DashboardQueriesShareTheListRule`: count query and every visibility block equal the list's (no database).
- `backend/internal/database/ticketstore_count_test.go#TestCountFiltered_AgreesWithTheList`, `ticketstore_awaiting_test.go#TestListFiltered_ReopenedAfter`, and the copy-reply tests named in edge case 18.
- `backend/internal/database/ticketstore_volume_test.go`: `TestVolumeByDay_ThirtyDaysOldestFirstWithZeros`, `TestVolumeByDay_CountsLocalDays`, `TestVolumeByDay_ResolvedIsTheCurrentResolution`, `TestVolumeByDay_VisibilityIsTheLists`, `TestVolumeByDay_CreatedSumEqualsTheCreatedRangeCount`, `TestVolumeByDay_UnknownZone`, `TestVolumeByDay_ResolvedArmCanUseItsIndex`.
- `backend/internal/database/migration_000068_done_at_index_test.go#TestMigration068_TicketsDoneAtIndex`.
- `backend/internal/server/handler_dashboard_test.go`: the twelve `TestDashboard_*` functions (keys and nulls per role, counts equal the list, scope enforcement, Available setting, SLA off, attention rows and `since`, reopened `since`, Resolved and Closed, limit five, `tz`, unknown zone, `tickets:read`).
- Frontend: `frontend/src/pages/dashboard.test.tsx`, `components/dashboard/QueueStrip.test.tsx`, `NeedsAttention.test.tsx`, `AdminHealthCard.test.tsx`, `lib/dashboard.test.ts`, `lib/adminHealth.test.ts`, the `fmtAgo` block of `lib/format.test.ts`, `components/charts/VolumeTrend.test.tsx`.
- e2e: `frontend/e2e/dashboard.spec.ts` (no sideways scroll, 44 px cells on touch, per role and width).

## Rebuild checklist

- [x] C1 tables listed and linked (`tickets`, `statuses`, `ticket_replies`, `users`, `ticket_ccs` (not read), `sla_records`, `sla_policies`, `group_members`, `group_scopes`, `settings`)
- [x] C2 route listed with operationId and capability cell
- [x] C3 MCP twins: none, stated
- [x] C4 settings keys linked; no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit: none, stated
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked ([[adr-0013-viewer-layer]], [[adr-0015-capability-table]])
- [x] C10 open questions flagged
- [x] C11 facts stated here
- [ ] Feature-specific: build `Cells` and `PickAttention` as pure data and functions; build `CountTicketsFiltered` as a textual copy of the list query and the drift test that compares them; build `TicketVolumeByDay` with a date range and the three filters (the KPI reports pass them; the dashboard passes none); add `tickets_done_at_idx`. Proof: `TestCells`, `TestPickAttention`, `TestSQL_DashboardQueriesShareTheListRule`, `TestDashboard_EachCountEqualsTheList` and `TestDashboard_ScopeEnforcementNarrowsEverything` pass.

## Open questions

> [!question] DESIGN.md, section "Dashboard", says: "Every number and every row the endpoint returns is computed by the **same path as `GET /tickets`**: the handler resolves the caller's visibility with `Server.TicketVisibility` and the queue with `ticket.ResolveQueue` (#676), builds a `ticket.Filter`, and the store answers it with the list query's own `WHERE` (below)." The handler calls the pure function `ticket.TicketVisibility(v)` on the viewer. A method `Server.TicketVisibility(ctx, a)` exists only in `backend/internal/server/export_test.go`, where it builds a viewer for an actor and returns `ticket.TicketVisibility` of it.

> [!question] DESIGN.md, section "Dashboard", says: "The SLA numbers are red (`text-red-600`) and amber (`text-amber-700`) only when above zero, grey otherwise; no new colours." `QueueStrip.tsx#countTone` uses `text-danger-fg` for `sla_breached` and `text-warning-fg` for `sla_at_risk` above zero, `text-fg-faint` at zero, and `text-fg` for every other cell.

> [!question] DESIGN.md, section "Ticket CC recipients", says: "The choice is in the address (`?relation=mine` or `?relation=cc`; no parameter is `mine`), so it survives a reload and a shared link; the dashboard's "Your tickets" opens `?relation=mine`, the count it shows." DESIGN.md, section "Dashboard", gives the `my_tickets` link in its queue-strip table as `/tickets`. `QUEUE_CELLS.my_tickets.href` in `frontend/src/lib/dashboard.ts` is `/tickets`, and `parseTicketSearch` drops `relation=mine` because an absent relation is mine.
