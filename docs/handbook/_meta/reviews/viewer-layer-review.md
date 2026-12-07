---
title: "Review: viewer-layer"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: viewer-layer

Accuracy review of [[viewer-layer]] at the pinned commit. Zero-tolerance area (authorization): every one of the 47 numbered rules and the 13 edge cases was traced to the code.

## Summary verdict

**FAIL: back to the writer for one rule.** Rule 20 is WRONG: it says three handlers take levels from `Server.levelsOf`; there are four call sites, and the one it leaves out is `GET /api/v1/site`. Everything else in the note is true; three statements are imprecise. The fix is small (see Required fixes) and no other rule depends on it.

Counts: 74 claims checked (47 rules, 13 edge cases, the 10-field table, the 5-row builder table, 3 diagrams, the configuration table, 4 open questions). 1 wrong, 3 imprecise, 0 unverifiable.

The writer's flagged possible issue (open question 4, MCP `add_reply`) is confirmed as a real mismatch between the code and two documents; see "The flagged issue" below. It is not an access leak.

## Method

Read `domain/viewer/viewer.go`, `server/viewer.go`, `middleware/viewer.go`, `middleware/credential.go`, `middleware/guestauth.go`, `server/doors.go`, `server/routes.go`, `server/server.go` (`ProtectMCP`, `buildRouter`, `levelsOf`, the catalogue guards), `domain/ticket/visibility.go`, `create_rules.go`, `reply_rules.go`, `requester_view.go`, `actor.go`, `database/ticketstore/ticketstore.go#Store.filterParams`, `queries/tickets.sql`, `queries/groups.sql`, `mcp/server.go` and the cited tests. `go test ./internal/domain/viewer/ ./internal/middleware/ ./internal/domain/capability/` passed with no database. No database test was run this round (another agent held the shared database); the MCP golden file was read instead.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `KindOfRole`: not fully signed in is `Requester`; unknown role is `Requester` | Rule 1 | TRUE | `viewer.go#KindOfRole` | none |
| 2 | `fullySignedIn = MFAPassed && !MustChangePassword`; the three machine authenticators set `MFAPassed` true and never `MustChangePassword` | Rule 2 | TRUE | `server/viewer.go#Server.buildViewer`; `middleware/auth.go` (the key and bearer actors, `MFAPassed: true`), `connection.go` (`MFAPassed: true`); `MustChangePassword` is set only from the session row | none |
| 3 | Every group that builds a viewer for an actor is behind `RequireMFA` | Rule 3 | TRUE | `ticketRouter`, `/statuses`, `/dashboard`, `/reports/kpi`, `adminRouter`, `ProtectMCP`; the catalogue group through `requireSignedInOrGuestsEnabled`, which wraps `RequireMFA` for any actor | none |
| 4 | No CC kind; no production code sets a party | Rule 4 | TRUE | `Kind` has five values; `PartyCC` is used only inside `capability.go` | none |
| 5 | `IsStaff` and `Who` | Rule 5 | TRUE | `viewer.go` | none |
| 6 | Nil actor: the zero viewer, nothing read | Rule 6 | TRUE | `buildViewer` returns before `finish`; the cited test asserts `viewer.Viewer{}` | none |
| 7 | What `buildViewer` sets, then `finish` | Rule 7 | TRUE | `buildViewer` | none |
| 8 | `CredentialOf` order | Rule 8 | TRUE | `credential.go#CredentialOf`: nil, grant, key, client row, not machine, else none | none |
| 9 | `finish`: one `Snapshot`, levels, scope for `Staff` only, a failure is the zero viewer and an error | Rule 9 | TRUE | `server/viewer.go#Server.finish` | none |
| 10 | `loadScope`; `StaffScopeForUser` is one statement with a left join | Rule 10 | TRUE | `loadScope`; `queries/groups.sql:74` is `-- name: StaffScopeForUser :many` | none |
| 11 | `ticket_scope_enforced`: no row is off, a JSON boolean is its value, anything else is on | Rule 11 | TRUE | `admin/service.go#scopeEnforcedFrom`, `Snapshot.TicketScopeEnforced` | none |
| 12 | `buildCatalogueViewer` | Rule 12 | TRUE | `server/viewer.go`; `server.go` installs it on the three catalogue routes | none |
| 13 | `GuestAuth` builds the guest viewer; `guestLevels` | Rule 13 | TRUE | `guestauth.go#GuestAuth`; `guestLevels` | none |
| 14 | `GET /guest/fields`: `404`, throttle, then `guestFormViewer`, which ignores the actor | Rule 14 | TRUE | `handler_guest.go#Server.handleGuestFields`; `handler_custom_fields.go#Server.guestFormViewer` | none |
| 15 | MCP: `BuildViewer` innermost; `requestActor` sets `Via` to `mcp` | Rule 15 | TRUE | `ProtectMCP`; `mcp/server.go#requestActor` | none |
| 16 | A connection token is accepted only on the MCP chain | Rule 16 | TRUE | `ConnectionAuth` appears once in non-test code, in `ProtectMCP` | none |
| 17 | `viewerForUser` and its two callers | Rule 17 | TRUE | `handler_followers.go` (in `handleAddFollower`), `ticket_scope.go` (in `StillEntitled`) | none |
| 18 | Two files may make a viewer, three may plant one | Rule 18 | TRUE | grep of non-test code: literals only in `server/viewer.go` and `middleware/guestauth.go`; `WithViewer` called in `middleware/viewer.go`, `middleware/guestauth.go`, `mcp/server.go` | none |
| 19 | `VisibleLevels` | Rule 19 | TRUE | `catalogue.go#VisibleLevels` | none |
| 20 | "**Three** handlers take levels from `Server.levelsOf` ...: the guest form's create, a guest's follow-up and `GET /me`" | Rule 20 | **WRONG** | `levelsOf` has four call sites: `handler_guest.go` (guest create, through `guestPick`), `handler_guest.go` (`handleGuestFollowUp`), `handler_me.go` (`meView`) and **`server.go#Server.handleGetSiteConfig`** (`GET /api/v1/site`, the public `guests_show_types` and `guests_show_items`). `meView` also answers `PATCH /me/appearance` and `PATCH /me/email-preferences`, as the comment above `levelsOf` says. The second half of the rule (each setting read separately through `admin.Service`; a failed read is off) is true | Fix 1 |
| 21 | Five shared methods, ten call sites, the handler names | Rule 21 | TRUE | REST: `handler_tickets.go` calls `ListTickets`, `CreateTicket`, `TicketView`, `AddReply`, `CreateFollowUp` once each. MCP: `s.doors.TicketView`, `.CreateTicket`, `.AddReply`, `.ListTickets`, `.CreateFollowUp` once each, in handlers of the same five names. No other non-test caller | none |
| 22 | `CreateTicket` order and the `500` for a required value | Rule 22 | TRUE | `doors.go#Server.CreateTicket`, `writeDoorError` | none |
| 23 | `AddReply` and `CreateFollowUp`: capability first, then `CanView`, then `ActorOf` | Rule 23 | TRUE | `doors.go` | none |
| 24 | Requester follow-up path; channel from the viewer | Rule 24 | TRUE | `CreateFollowUp`: `ChannelFor(false, v.Machine, v.Via, nil, false)` | none |
| 25 | `ListTickets` order; page limits 100/200 and 20/100 | Rule 25 | TRUE | `doors.go#Server.ListTickets`; `handler_tickets.go` constants | none |
| 26 | `TicketView`; REST passes false, MCP true | Rule 26 | TRUE | `doors.go`; the two call sites | none |
| 27 | The guest routes do not call the five doors | Rule 27 | TRUE | `handleGuestCreateTicket` builds `ticket.CreateInput` and calls `s.tickets.Create` | none |
| 28 | `ShapeCreate` order | Rule 28 | TRUE | `create_rules.go#ShapeCreate` | none |
| 29 | What a non-staff create loses; warnings for a `Requester` only, in order | Rule 29 | TRUE | `ShapeCreate` | none |
| 30 | `ChannelFor` | Rule 30 | TRUE | `create_rules.go#ChannelFor` | none |
| 31 | The `warnings` array; custom-field warnings sorted by `field_id` | Rule 31 | TRUE | `withWarnings`; `customfield/service.go` `byField`; `doors.go#customFieldWarnings` | none |
| 32 | `ShapeReply` order | Rule 32 | TRUE | `reply_rules.go#ShapeReply` | none |
| 33 | `FilterForViewer`; 13, 12 and 7 keys; guest 5 and 3 | Rule 33 | TRUE | `requester_view.go` (counted) | none |
| 34 | `RepliesFor`; 5 keys and 4 never; the guest shape | Rule 34 | TRUE | `requester_view.go` | none |
| 35 | `AttachmentsFor` (11 keys, 2 never) and `LinksFor` | Rule 35 | TRUE | `requester_view.go` | none |
| 36 | `CanView` | Rule 36 | TRUE | `visibility.go#CanView` | none |
| 37 | `TicketVisibility` | Rule 37 | TRUE | `visibility.go` | none |
| 38 | The two flags; the scoped arm's five conditions; "the same predicate is repeated in the reply-search arm and in `CountTicketsFiltered`" | Rule 38 | IMPRECISE | The flags and the five conditions are right. The predicate is in 13 places in 9 queries of `queries/tickets.sql`: `ListTicketsFiltered` (2), `CountTicketsFiltered` (2), `TicketVolumeByDay` (2), `KPIPeriod` (2), `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee`, `KPIOpenByGroup`. A rebuilder who repeats it in two queries leaves the dashboard and the KPI reports unscoped | Fix 2 |
| 39 | The scoped arm re-reads the actor's groups and scope rows at query time and does not read the viewer's `Scope` | Rule 39 | TRUE | `filterParams`: `s.q.ListGroupsForUser(ctx, f.ActorID)` and `s.q.ListStaffScopeRows(ctx, f.ActorID)` when `f.Visibility == VisibilityScoped`; the `Filter` carries `ActorID` and `Visibility` only. `queries/tickets.sql:254` is `-- name: ListStaffScopeRows :many`. A typed scope row goes to the paired arrays, an untyped one to `scope_category_ids` | none |
| 40 | `requireTicketAccess`: the same `404` as a missing ticket | Rule 40 | TRUE | `ticket_access.go`; `ticketNotFound` uses `ticketstore.TicketNotFoundError` | none |
| 41 | Six tools call `resolveTicket`; "`notFoundFor`, the store's not-found text character for character"; `assign_ticket` and `update_ticket_status` ask `Require` first | Rule 41 | IMPRECISE | Six callers: right. Two details: (a) `notFoundFor` answers `not found: ticket` with no identifier when the identifier is over the length limit or does not match `identifierShape`, so it equals the store's text only for a well-formed identifier. (b) `handleListAttachments` also asks `capability.Require(v, TicketAttachmentsRead)` before `resolveTicket`; the rule names two tools as if they were the only ones | Fix 3 |
| 42 | Guest token failures are one `404` | Rule 42 | TRUE | `GuestAuth` (`guestNotFound`); `resolveGuestTokenForWrite` refuses a closed ticket with the same error. A missing or empty `Authorization: Guest` header is the same `404` (not stated) | none |
| 43 | The `404` hides existence only | Rule 43 | TRUE | `handleError`; the internal-note cell's words | none |
| 44 | No builder: the zero viewer | Rule 44 | TRUE | `middleware/viewer.go#GetViewer` | none |
| 45 | A failed build is `500 internal_error`, logged, handler not run | Rule 45 | TRUE | `BuildViewer`; `GuestAuth` | none |
| 46 | `deniedDoors`; the tool filter lists nothing to a non-account viewer | Rule 46 | TRUE | `mcp/server.go#deniedDoors` (every method returns `ticket.ErrForbidden`); `toolFilter` | none |
| 47 | `GET /dashboard` answers `401` to a viewer `ActorOf` cannot name | Rule 47 | TRUE | `handler_dashboard.go`; `actor.go#ActorOf`. A bad `tz` is `400` before that (not stated) | none |
| 48 to 60 | Edge cases 1 to 13 | Edge cases | TRUE | Each cited test exists and asserts what the note says. Edge case 13 lists the test's seven paths exactly; note that the test's `POST /api/v1/auth/login` is not a route (the route is `/auth/local/login`), so that row of the test proves nothing | none |
| 61 | `Viewer` has ten fields and two methods | Data | TRUE | `viewer.go#Viewer` | none |
| 62 | `ViaSystem` and `ViaCLI` are declared and never set on a viewer | Data | TRUE | no non-test use on a viewer | none |
| 63 | Builder table row 1: `ticketRouter`, `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, the four `/admin/statuses` routes | Interfaces | TRUE | `routes.go` and `server.go`; `/admin/statuses` has `GET /`, `POST /`, `PATCH /{id}`, `DELETE /{id}` under one `r.Use(BuildViewer)` | none |
| 64 | Builder table rows 2 to 4 | Interfaces | TRUE | `server.go`, `handler_guest.go`, `guestRouter` (three `GuestAuth` groups, four routes) | none |
| 65 | Builder table row "none": the route list | Interfaces | TRUE | No `BuildViewer` on `/health`, `/site`, `/logo`, branding, setup, `authRouter`, `connectRouter`, `/tags`, `/staff`, `groupsRouter`, `/users/lookup`, `meRouter`, the rest of `adminRouter`, `POST /guest/tickets`, `POST /guest/resend`. `GetViewer` is called only in files whose routes build one | none |
| 66 | REST flowchart | Flows | TRUE | root chain order in `buildRouter`: client address, request id, recoverer, logger, security headers, origin guard, reputation deadline, the three authenticators, `ActorLimit`, `Provenance` | none |
| 67 | Build sequence diagram | Flows | TRUE | `buildViewer`, `finish`, `loadScope` | none |
| 68 | MCP chain flowchart | Flows | TRUE | `ProtectMCP`: client address, security headers, request id, recoverer, logger, origin guard, `mcpEnabled`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ConnectionAuth`, `mcpChallenge`, `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer` | none |
| 69 | Data table: `group_members` and `group_scopes` are "read again by the list query" | Data | IMPRECISE | Also read again by the count, the dashboard trend and the six KPI queries (all go through `filterParams`); same point as claim 38 | Fix 2 |
| 70 | Configuration table | Configuration | TRUE | the five keys of `viewerSettings` | none |
| 71 | Open question 1 (DESIGN's "outside the builder") | Open questions | TRUE | claim 18 | none |
| 72 | Open question 2 (no test compares `CanView` with the scoped SQL arm) | Open questions | TRUE | `TestTicketVisibility_AgreesWithCanView` asserts only for the reporter and all modes | none |
| 73 | Open question 3 (rule 20's routes do not fail with `500`) | Open questions | TRUE, but incomplete | The list of routes is short by `GET /site` and the two `/me` writes (claim 20) | Fix 1 |
| 74 | Open question 4 (MCP `add_reply` order) | Open questions | TRUE | see below | Fix 4 |

## The flagged issue: MCP `add_reply` and the internal-note capability

Confirmed. `mcp/server.go#Server.handleAddReply` calls `resolveTicket` (which answers `notFoundFor` when `CanView` is false) and only then `s.doors.AddReply`, whose first step is `ShapeReply` and its `Require(TicketReplyInternal)`.

- The golden records it: every row `add_reply#internal` for the caller `req@other` in `internal/server/testdata/parity/mcp.golden` is `refused:not_found` (the `assign_ticket` rows for the same caller are `refused:forbidden`).
- Two documents say the opposite. DESIGN.md, "The capability table and the parity matrix (1.3.0)": "`assign_ticket`, `update_ticket_status` and `add_reply` (an internal note) check the capability before any ticket is looked up". `capability/twins.go`: the `add_reply` Twin declares a "refusal order" Difference with the same words.
- No test catches it: `twinRefusalOrder` accepts the pair for the three tools, and `TestParityTwins_ToolAndRESTTwinAgree` requires only that the difference was seen at least once in total (`require.Positive(t, ordered)`), which `assign_ticket` and `update_ticket_status` satisfy. `TestTwins_EveryDifferenceSaysWhy` checks only that a reason is written.
- It is not a leak. A requester who asks for an internal note gets "not found" for a ticket they cannot open and for a ticket that does not exist, and "only staff can post internal notes" only for a ticket they can already open. REST behaves the same way. The defect is a declared difference that never happens, and a DESIGN sentence that is untrue for `add_reply`.

The note's own text (rules 23, 32, 41) describes the code correctly. The open question should become a statement of fact and an issue for the owner: either drop the `add_reply` "refusal order" Difference and correct DESIGN, or move the capability check ahead of `resolveTicket` in `handleAddReply`.

## Gaps

1. Rule 38 and the Data table: the full list of queries that repeat the scoped predicate (claim 38).
2. `handleListAttachments` (MCP) asks its capability before the ticket is resolved (claim 41).
3. `GuestAuth`: a missing or empty `Authorization: Guest <token>` header is the same `404`; the header's form is not stated in this note.
4. `RequireMFA` answers a session that owes a password change before it answers one that owes a second factor; rule 3 gives the code `mfa_required` and does not name the code of the password-change refusal.
5. `canViewTicket` (`ticket_scope.go`) is the function `requireTicketAccess` calls; the note does not name it.
6. Rule 30 does not say who is left once the four excluded callers are removed. In practice only staff and administrators, because `Require(TicketCreateOnBehalf)` ran first; one clause would save a rebuilder the inference.

## Diagram check

All three diagrams match the code (claims 66 to 68).

## Required fixes

1. Rule 20, old: "Three handlers take levels from `Server.levelsOf` instead of a viewer's `Levels`: the guest form's create (`POST /guest/tickets`, through `guestPick`), a guest's follow-up (`handleGuestFollowUp`, through `followUpKeep`, although `GuestAuth` built a viewer for that route) and `GET /me` (`can_choose_item`)." New: "Four call sites take levels from `Server.levelsOf` instead of a viewer's `Levels`: `GET /api/v1/site` (`handleGetSiteConfig`: the public `guests_show_types` and `guests_show_items`), the guest form's create (`POST /guest/tickets`, through `guestPick`), a guest's follow-up (`handleGuestFollowUp`, through `followUpKeep`, although `GuestAuth` built a viewer for that route) and `meView` (`can_choose_item`), which answers `GET /me`, `PATCH /me/appearance` and `PATCH /me/email-preferences`." Add `(src: backend/internal/server/server.go#Server.handleGetSiteConfig)` and `(src: backend/internal/server/handler_me.go#Server.meView)`. Make the same change in the callout under rule 20 and in open question 3.
2. Rule 38, old: "The same predicate is repeated in the reply-search arm and in `CountTicketsFiltered`." New: "The same predicate is written 13 times in 9 queries of `queries/tickets.sql`, all fed by `filterParams`: twice each in `ListTicketsFiltered` and `CountTicketsFiltered` (the reply-search arm and the main arm), twice each in `TicketVolumeByDay` and `KPIPeriod` (one per sub-select), and once each in `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee` and `KPIOpenByGroup`." Change the Data table row to "read again by every query that takes the visibility flags".
3. Rule 41: after "character for character" add "for a well-formed identifier (one that is over the length limit or not of the identifier shape is answered `not found: ticket`, with nothing echoed)"; and change "`assign_ticket` and `update_ticket_status` ask `capability.Require` before they call it" to "`assign_ticket`, `update_ticket_status` and `list_attachments` ask `capability.Require` before they call it; the first two refuse a requester there".
4. Open question 4: replace "I did not run the MCP matrix to see which answer its golden records." with "The MCP golden records `refused:not_found` for `add_reply#internal` from a requester on another requester's ticket, so the `add_reply` 'refusal order' Difference and DESIGN's sentence do not describe the code. No test fails, because the twins test asks only that the difference is seen once across the three tools."

## What I could not check

- No database test was run this round. The claims that rest on integration tests (`TestBuildViewer_*`, `TestListFiltered_ScopedVisibility`, the handler tests) were checked by reading the test bodies and the code they exercise.
- That `Snapshot` reads the five keys in one statement was taken from `TestBuildViewer_OneSettingsRead` and not traced into the query.
