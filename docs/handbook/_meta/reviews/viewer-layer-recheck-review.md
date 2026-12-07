---
title: Viewer layer recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Viewer layer recheck review

Second-pass accuracy review of [[viewer-layer]] at the pinned commit, after the note failed the first review ([[viewer-layer-review]]). Reviewer: Fable. Zero-tolerance note (authorization). Every first-round finding was traced again in the code, not in the first review, and a new sample was drawn, weighted to the text the fixer added (rules 20, 38 and 41, the Data table row, and the last open question). The note was not edited.

## Summary verdict

**PASS.** 42 claims checked: 42 true, 0 wrong, 0 imprecise, 0 unverifiable. The one wrong claim of the first round (rule 20) is fixed and true. The three imprecise ones (rule 38, rule 41, the Data table row) are fixed and true, and the open question about MCP `add_reply` is now a correct statement of fact with an owner question. The fixer introduced no new error. Four optional additions are listed; none is needed to pass.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 20: "Three handlers take levels from `Server.levelsOf`" | WRONG | "Four call sites": `GET /api/v1/site` (`handleGetSiteConfig`), the guest create through `guestPick`, `handleGuestFollowUp` through `followUpKeep`, and `meView`, which answers `GET /me`, `PATCH /me/appearance` and `PATCH /me/email-preferences` | FIXED, TRUE | Non-test callers of `levelsOf`: `server/handler_guest.go` (two: the `guestPick` call and the `followUpKeep` call), `server/server.go#Server.handleGetSiteConfig` (`guestLevels := s.levelsOf(..., catalogue.Guest)`, published as `guests_show_types` and `guests_show_items`), `server/handler_me.go#Server.meView` (`CanChooseItem`). `meView` is called by `handleGetMe`, `handleUpdateEmailPreferences` and `handleUpdateAppearance`. The comment above `levelsOf` says "three places" and leaves out the guest follow-up; the note's count of four is the code's |
| Rule 20, second half: each setting read separately; a failed read is off | TRUE | unchanged | TRUE | `levelsOf` is `catalogue.VisibleLevels(ctx, s.adminSvc, who)`; `admin/service.go#Service.UsersShowItems`, `GuestsShowTypes`, `GuestsShowItems` discard the error of `GetBool`, which returns false with it |
| Rule 38: the predicate "is repeated in the reply-search arm and in `CountTicketsFiltered`" | IMPRECISE | 13 times in 9 queries, named, with 13 line citations | FIXED, TRUE | `queries/tickets.sql`: the scoped arm (`NOT unrestricted AND NOT reporter_only AND (...)`) occurs at `ListTicketsFiltered` (2), `CountTicketsFiltered` (2), `TicketVolumeByDay` (2), `KPIPeriod` (2), `KPICreatedByCategory`, `KPICreatedByPriority`, `KPIOpenByAge`, `KPIOpenByAssignee`, `KPIOpenByGroup` (1 each): 13. Each of the 13 cited lines (323, 415, 581, 673, 824, 855, 911, 956, 1013, 1056, 1095, 1133, 1169) is the `assignee_group_id = ANY(scope_group_ids)` line of one occurrence; line 262 is `-- name: ListTicketsFiltered :many`. No other file under `backend/queries` names `scope_group_ids`. `filterParams` has four callers: the list, the count, the volume query (`ticketstore.go`) and the KPI report (`kpi.go`) |
| Data table: group tables "read again by the list query" | IMPRECISE | "read again at query time by `filterParams`, which feeds every query that takes the visibility parameters (rule 38)" | FIXED, TRUE | as above |
| Rule 41: `notFoundFor` "character for character"; two tools ask `Require` first | IMPRECISE | Equal for identifier shape and at most 64 bytes; any other text is `not found: ticket`; over 64 bytes after trimming is `invalid <argument>` before any lookup; three tools ask `Require` first and only the first two refuse a requester there | FIXED, TRUE | `mcp/server.go#notFoundFor`: `len(id) > maxIdentifier or !identifierShape.MatchString(id)` gives `not found: ticket`; `maxIdentifier = 64`; `identifierShape` is `^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$`. `resolveTicket`: `len(strings.TrimSpace(raw)) > maxIdentifier` answers `"invalid " + arg` before `ByIdentifier`. `handleListAttachments`, `handleAssignTicket`, `handleUpdateTicketStatus` call `capability.Require` before `resolveTicket`; the requester cell of `ticket.attachments.read` is `own`, of `ticket.assign` and `ticket.status` refused |
| Open question 3 (routes of rule 20) | incomplete | Names `GET /api/v1/site`, `POST /guest/tickets`, the guest follow-up, `GET /me` and the two `/me` `PATCH` routes | FIXED, TRUE | as rule 20 |
| Open question 4 (MCP `add_reply` order): "I did not run the MCP matrix" | to be made a statement | A paragraph of fact and an owner question | FIXED, TRUE | `server/testdata/parity/mcp.golden`: 18 rows `add_reply#internal` for `req@other`: 17 are `refused:not_found` (the base and the 16 profiles that leave MCP on) and the `mcp_off` row is `404:not_found`. `handleAddReply` calls `resolveTicket` and then `s.doors.AddReply`. `capability/twins.go`: the `add_reply` Twin declares "refusal order" with "the capability check comes first". DESIGN.md, "The capability table and the parity matrix (1.3.0)": "`assign_ticket`, `update_ticket_status` and `add_reply` (an internal note) check the capability before any ticket is looked up". `server/parity_twins_test.go`: `require.Positive(t, ordered, ...)`, one total over the three tools |

The fixer added one sentence the first review did not ask for (rule 41, the `invalid <argument>` answer for over-long text). It is true (above).

## New sample

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | `finish`: one `Snapshot` of the five keys, `Levels`, then `Scope` for `Staff` only; either failure returns the zero viewer and an error | Rule 9 | TRUE | `server/viewer.go#Server.finish`; `viewerSettings` holds five keys |
| 2 | `loadScope`: zero `Scope` and no query while off; `Enforced: true`, every group id, every rule while on | Rule 10 | TRUE | `server/viewer.go#Server.loadScope` |
| 3 | `scopeEnforcedFrom`: a JSON boolean is its value, anything else is on; the stored values `"yes"`, `1`, `null`, `{` and the empty string read as on | Rule 11, edge case 6 | TRUE | `admin/service.go#scopeEnforcedFrom` (`*bool`; an unmarshal error or nil is true); the test iterates exactly those five values |
| 4 | Public catalogue: a nil actor is `Kind: Guest, Via: guest`; the nil actor is `401` while guest submission is off | Rule 12, Interfaces, Configuration | TRUE | `buildCatalogueViewer`; `server.go#Server.requireSignedInOrGuestsEnabled` answers `401 unauthorized` |
| 5 | A half-signed-in session is refused `403 mfa_required` before the viewer is built | Rule 3 | TRUE | `middleware/auth.go#RequireMFA`; `RequireMFA` precedes `BuildViewer` in `ticketRouter` and in `ProtectMCP` |
| 6 | MCP chain order: `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ConnectionAuth`, `mcpChallenge`, `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer`; `mcp_enabled` outside the authenticators | Rule 15, third diagram | TRUE | `server.go#Server.ProtectMCP` |
| 7 | A connection token's viewer: `Machine` true, `oauth_token`, the connection's id, `Via` `mcp` | Rule 16 | TRUE | `mcp_connection_test.go#TestBuildViewer_ConnectionToken` asserts all four (`tok.GrantID`, "the connection, not the token") |
| 8 | `CreateTicket` order, with `403 user_identity_required` and the `500 internal_error` for a required value | Rule 22 | TRUE | `server/doors.go#Server.CreateTicket` in the order given; `writeDoorError` |
| 9 | `AddReply`: `ShapeReply` first; `CreateFollowUp`: `Require(TicketFollowUp)` first; both then `CanView` with the store's not-found error, then `ActorOf` | Rule 23 | TRUE | `doors.go` |
| 10 | Requester follow-up path; the channel from `ChannelFor(false, v.Machine, v.Via, nil, false)` | Rule 24 | TRUE | `doors.go#Server.CreateFollowUp` |
| 11 | `ListTickets` order; 100 and 200 on REST, 20 and 100 on MCP, by `v.Via` | Rule 25 | TRUE | `doors.go#Server.ListTickets`; `handler_tickets.go#pageLimitsFor` and its constants |
| 12 | `TicketView`: staff extras only for staff and admin; thread only with `withThread` | Rule 26 | TRUE | `doors.go#Server.TicketView`, `actorOfViewer`, `addThread`; MCP passes `true` |
| 13 | `ShapeCreate` order; what a non-staff create loses; warnings for a `Requester` only in the order `priority`, `type_id`, `item_id`; `medium` in any case is no warning | Rules 28, 29 | TRUE | `ticket/create_rules.go#ShapeCreate` |
| 14 | `ChannelFor`: `mcp`, `guest` (guest or anonymous), `api`, `web`; a sent value only `"phone"`, on behalf, from none of the four excluded callers | Rule 30 | TRUE | `create_rules.go#ChannelFor`; `ShapeCreate` passes `guest` for `Guest` or `Anonymous` |
| 15 | `ShapeReply` order | Rule 32 | TRUE | `ticket/reply_rules.go#ShapeReply` |
| 16 | `FilterForViewer`; 13, 12 and 7 keys; guest 5 and 3; `type_id` and `item_id` cuts | Rule 33 | TRUE | `ticket/requester_view.go` (counted); `requesterTypeKeys` is `type_id`, `requesterItemKeys` is `item_id` |
| 17 | `RepliesFor`: 5 keys, 4 never, the guest shape for every other kind | Rule 34 | TRUE | `requester_view.go#replyView` |
| 18 | `AttachmentsFor` 11 keys, 2 never; `LinksFor` | Rule 35 | TRUE | `requester_view.go` (5 + 6 keys) |
| 19 | `CanView` and `TicketVisibility` | Rules 36, 37 | TRUE | `ticket/visibility.go` |
| 20 | The scoped arm reads the actor's groups and scope rows at query time, not the viewer's `Scope` | Rule 39 | TRUE | `ticketstore.go#Store.filterParams`: `ListGroupsForUser` and `ListStaffScopeRows` by `f.ActorID`; `queries/tickets.sql:254` |
| 21 | Guest token failures are one `404 not_found`; a failed levels read is `500 internal_error` | Rules 42, 45 | TRUE | `middleware/guestauth.go#GuestAuth`, `guestNotFound` |
| 22 | The tool filter lists nothing to a viewer that is not a requester, staff or admin | Rule 46 | TRUE | `mcp/envelope.go#Server.toolFilter` |
| 23 | `GET /dashboard` answers `401 unauthorized` when `ActorOf` cannot name the viewer | Rule 47 | TRUE | `server/handler_dashboard.go#Server.handleGetDashboard` |
| 24 | `422 follower_cannot_view_ticket` | Edge case 12 | TRUE | `server/handler_followers.go`; the cited test asserts the code |
| 25 | REST flowchart: `RequireRole`, `RequireMFA`, `RequireResource`, then `BuildViewer` on the ticket group; the catalogue group; three `GuestAuth` groups; `GET /guest/fields` builds inside the handler | First diagram, Interfaces table | TRUE | `routes.go#Server.ticketRouter`, `guestRouter`; `server.go` (the `With(...)` chains); `handler_guest.go` |

Counts: 7 first-round items and 10 further claims inside the fixed text (the four call sites, the three `meView` routes, the getters, the 13 lines, the 9 query names, the four `filterParams` callers, the identifier shape, the `invalid` answer, the three `Require`-first tools, the golden rows), plus the 25 rows above: 42.

## Gaps a rebuilder would have to guess (optional additions)

1. Rule 41: `resolveTicket` answers a blank identifier `<argument> is required` before anything else. Not stated.
2. Data table: `filterParams` also reads `group_members` for the `mine` and `my_groups` queues, whatever the visibility mode. The row names only the scoped case.
3. Rule 26: for a Closed ticket `TicketView` adds `follow_up` only when `CanView` admits the follow-up ticket for this viewer. Not stated here ([[requester-view-and-visibility]] may hold it).
4. From the first review, still open and still minor: the form of the `Authorization: Guest <token>` header; the code of the password-change refusal in `RequireMFA`; who is left in rule 30 after the four excluded callers.

One thing for the owner, not a note error: the comment above `server.go#Server.levelsOf` says "three places" and omits the guest follow-up, which also calls it.

## Diagram check

All three diagrams match the code (rows 6 and 25 above; the build sequence is `buildViewer`, `CredentialOf`, `finish`, `Snapshot`, `loadScope` as drawn).

## Required fixes

None. Optional, exact text:

1. Rule 41, after "so it is not a not-found answer at all." add: "A blank identifier is answered `<argument> is required` before that."
2. Data table, `group_members` row, add at the end: "`filterParams` also reads `group_members` for the `mine` and `my_groups` queues."

## The note's open questions

All are real. Question 1 (two files make a viewer, three plant one) matches rule 18. Question 2 (no test compares `CanView` with the scoped SQL arm) stands. Question 3 now names every route. The `add_reply` paragraph is true as written and the owner question that follows it is the right one.

## What I could not check

- No database test was run (another agent holds the shared database). The integration tests the note cites were read, not run.
- That `Snapshot` reads the five keys in one SQL statement was taken from `finish`'s single call and `TestBuildViewer_OneSettingsRead`, not traced into the query.
- The custom-field warning shapes of rule 31 and rules 1, 5 to 8, 13, 14, 17 to 19, 21, 27, 40, 43 and 44 were not re-traced this round (true in the first review, where all 47 rules were traced).
