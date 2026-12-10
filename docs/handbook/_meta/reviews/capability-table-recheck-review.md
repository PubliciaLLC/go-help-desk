---
title: Capability table recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Capability table recheck review

Second-pass accuracy review of [[capability-table]] at the pinned commit, after the first review ([[capability-table-review]]) passed it with fixes. Reviewer: Fable. Zero-tolerance note (authorization). Every first-round finding was traced again in the code, the whole 101-row table was compared with the code by script again (the fixer edited the table), and a new sample was drawn, weighted to the text the fixer added (rules 15, 26 and 28, the REST paragraph, two meanings). The note was not edited.

## Summary verdict

**PASS.** 38 claims checked, plus the 101-row table (606 cells, 101 tool entries): 38 true, 0 wrong, 0 imprecise, 0 unverifiable. All six first-round imprecisions are fixed and true. The fixer introduced no new error. One wording nit and the first round's rebuild gaps are listed; none is needed to pass.

## Method

- An in-package test was added through `go test -overlay` (nothing was written to the worktree; no database). It printed `table`, `RouteCaps` (door and body use of every capability), `Exceptions`, `Twins`, `ToolCaps`, `ToolScopes`, `Profiles`, `AnonymousAs` and `GateOpen` for five gates in nine profiles.
- A script compared the note's 101 table rows with the print, cell by cell (value, words mark, gate) and the tool column: **0 differences**.
- `routePolicy` was counted from `route_policy_test.go`.
- The server package tests were read, not run.

## First-round findings, re-verified

Paths are under `backend/internal/domain/capability/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 28: `GateOpen` leaves out the audit mask and who the two policy gates are closed to | IMPRECISE (material) | "`audit_mask_requester_names` is not a boolean: it is open when its stored value is not `"everywhere"`, so the `audit_mask_admin_log` and `audit_mask_ticket_log` profiles open it"; "`closed_reopen_policy` and `available_queue_roles` are closed for every persona but staff and admin" | FIXED, TRUE | `gates.go#gateOpenWith`: the mask is unmarshalled as a string and the answer is `where != "everywhere"`; the default is `"everywhere"`; the two profiles set `"admin_log"` and `"ticket_log"`. Printed: the mask is closed in the base and open in exactly those two profiles; `closed_reopen_policy` is false for a requester in every profile, `available_queue_roles` likewise |
| Rule 15: body capabilities "never a door" | IMPRECISE | "for that key they never decide"; eight capabilities are body only; `neverADoor` holds seven; `audit.requester_names` is not in its list; seven others are a door on one key and a body capability on another | FIXED, TRUE | Printed from `RouteCaps`: 83 capabilities are a door only, 8 body only, 7 both, 3 neither. The 8 are exactly the rows the table marks "Body:". `doors_test.go` `neverADoor` has seven names, without `audit.requester_names`. The 7 both: `fields.values.at_create`, `list.paging`, `ticket.create.item`, `ticket.create.priority`, `ticket.create.type`, `ticket.reply.internal`, `ticket.resolve`, as the note lists |
| Rule 26: each Twin names "the REST route keys whose door is the tool's capability" | IMPRECISE | "the REST route keys the tool is compared with, at least one of which has the tool's capability as its door" | FIXED, TRUE | `twins_test.go#TestTwins_NameRealRoutesAndToolsAndShareTheirDoor` sets `door = true` when any route's first capability is the tool's. Printed: `get_ticket` names four routes with doors `ticket.read`, `ticket.read`, `ticket.links.read`, `fields.values.read`; `update_ticket_status` four with four different doors; `list_categories` three |
| Interfaces, REST: `403 forbidden` for "a refused, no-such-door or gate-closed cell" | IMPRECISE | "a refused, no-such-door cell ...; a closed gate is answered by the door's own setting reader, not by the table, see rule 6" | FIXED, TRUE | No non-test code outside the package calls `RequireWith` (grep). Wording nit below |
| Meaning of `admin.other.session`: "group members and scopes" | IMPRECISE | "group member and scope writes" | FIXED, TRUE | Its doors: `POST` and `DELETE` of `/admin/groups/{id}/members` and `/scopes`; the two `GET`s have the door `admin.other` |
| Meaning of `admin.credentials.session` | IMPRECISE | adds "revoke another person's key" | FIXED, TRUE | It is the door of `DELETE /api/v1/admin/api-keys/{id}#other_key` |

## New sample

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | 606 cells: 296, 152, 16, 18, 58, 45, 21; 20 refused cells with words; 14 gates | Data | TRUE | printed counts, the same |
| 2 | `row`: the tool on reachable cells of `Requester` and above; when `Why` is set | Data | TRUE | `table.go#row`: `Persona(i) >= Requester && reachable`; `Gated`, a gate, `Refused` or `SessionOnly` for staff or admin, or reachable with no tool |
| 3 | `Lookup` is false for an unknown capability or persona | Data | TRUE | `capability.go#Lookup` (`p < 0` or beyond the row) |
| 4 | 20 `Require` calls in 9 files and 2 `Allowed`; the per-file split | Rule 6 | TRUE | grep of non-test code outside the package: `customfield/viewer_rules.go` 1, `ticket/create_rules.go` 2, `ticket/reply_rules.go` 2 and one `Allowed`, `ticket/service.go` 6, `ticket/statuses_with_counts.go` 1, `mcp/server.go` 3, `mcp/envelope.go` one `Allowed`, `server/doors.go` 1, `server/handler_attachments.go` 2, `server/handler_tickets.go` 2 |
| 5 | REST and MCP write either refusal with the cell's words, else the two default sentences | Rules 7, 8 | TRUE | `server/respond.go#handleError`; `mcp/server.go#storeErr` (`forbiddenMessage`, `authmw.SessionRequiredMessage`, `r.Msg` when present) |
| 6 | Three rows have no route and no tool | Rule 10 | TRUE | printed: `mcp.tools.list`, `mcp.use`, `ticket.ccs.account_state` are in no `RouteCaps` key |
| 7 | 258 keys: 210 routes and 48 variants | Rule 15 | TRUE | printed |
| 8 | `ReachOf`: the four booleans, the AND with the route for a variant, `AnonymousAs` for two routes | Rule 16 | TRUE | `routes.go#ReachOf`, `reachOfDoor`; `AnonymousAs` has `POST /api/v1/guest/tickets` and `GET /api/v1/guest/fields`, both `Guest` |
| 9 | `ObjectChecked` and `OutOfReach` (`404:not_found`) | Rule 17 | TRUE | `routes.go` |
| 10 | Four routes are declared narrower than the router | Rule 19 | TRUE | `server/capability_routes_test.go` `narrowerThanRouter`: close, reopen, resolve, `PUT .../custom-fields` |
| 11 | `routePolicy`: 210 rows; 28, 4, 71, 107; 21 always and 3 conditional, the three named; 71 machine rows with no OAuth scopes; nil means the client's role is refused | Rule 20 | TRUE | counted: the same; the three conditional rows are the settings, user and webhook `PATCH`; `routeRule.oauthScopes` comment: "nil when the client's role is refused" |
| 12 | The four `guest` routes; the seven base `/guest/` routes' doors carry a guest gate and a `404` Exception for every caller | Rule 21 | TRUE | `classGuest` rows: ticket, follow-up, replies, attachments. Guest cells of the seven doors (`ticket.read`, `ticket.follow_up`, `ticket.reply.public`, `ticket.attach`, `ticket.create`, `fields.form`, `guest.resend`) all carry `guest_submission_enabled`, the upload `guest_attachments_enabled`; the test ends `require.Equal(t, 7, n)` |
| 13 | The tools table | Rule 22 | TRUE | printed `ToolCaps` and `ToolScopes`: the same eleven rows |
| 14 | `tools/list`: `Allowed`, then scope for a machine credential; nothing to a non-account viewer | Rule 23 | TRUE | `mcp/envelope.go#Server.toolFilter` |
| 15 | `Exception` fields; an Exception adds a class | Rule 24 | TRUE | `exceptions.go#Exception`, `Condition`, `Holds`; `EveryPersona` is -1 |
| 16 | The Exceptions by class: 12 classes, 63 | Table under rule 26 | TRUE | printed: `2xx` 15, `404:not_found` 15, `401` 6, `403:session_required` 6, `403:signup_disabled` 6, `403:reauth_required` 4, `404:unavailable` 3, `400:bad_request` 2, `409:ticket_closed` 2, `409:ticket_not_closed` 2, `403:forbidden` 1, `403:api_keys_not_allowed` 1 |
| 17 | `2xx`: 3 requester, 4 guest, 2 `assigned_to_me`, 6 catalogue | same | TRUE | printed rows: requester `priority`, `item` (with `users_show_items` off), `silent`; guest `priority`, `type`, `item`, `replies#internal`; requester and CC `assigned_to_me`; six catalogue rows |
| 18 | `404:not_found`: 14 `/guest` keys for every caller, and one key delete by a machine credential | same | TRUE | 14 rows with `EveryPersona` and one closed gate; `DELETE /admin/api-keys/{id}#other_key`, admin, machine |
| 19 | What the other ten classes are | same | TRUE | each read against its printed rows (routes, personas, machine flag, gate state) |
| 20 | Every Twin declares the untrusted-text wrapper | Rule 26 | TRUE | 11 Twins, `UntrustedText` in each; `TestTwins_EveryDifferenceSaysWhy` requires it |
| 21 | `GateOpen` answers for 17 keys; the three guest gates need submission on; `guests_show_items` needs types; `mcp_enabled` is open by default; an unknown profile or gate is closed | Rule 28 | TRUE | `settingDefault` (17 keys); `gateOpenWith`; printed: `guests_show_items` is open only in `guests_types_items`; `mcp_enabled` open in the base; profile `nosuch` closed everywhere |
| 22 | `closed_reopen_policy`: `staff_admin` opens staff and admin, `admin` opens admin; `available_queue_roles` always opens admin, staff when listed | Rule 28 | TRUE | printed: `reopen_staff` staff and admin, `reopen_admin` admin only; `available_staff` staff, admin in every profile |
| 23 | 17 profiles by name; three settings the profiles set gate no cell | Rule 29, Configuration | TRUE | printed, the same order; `ticket_scope_enforced`, `sla_enabled`, `open_registration_enabled` are set by `scope_on`, `sla_on`, `signup_on` and are none of the 14 gates |
| 24 | Close words on the requester, CC and staff cells | Edge case 6 | TRUE | printed row `ticket.close`; the test loops over those three personas |
| 25 | "four Exceptions record where the reopen handler's answer differs from the gated cell because it asks `Require`" | Open question 2 | TRUE | the four `POST /tickets/{id}/reopen` Exceptions; each `Why` says "the handler asks Require, not RequireWith" |
| 26 | Every test named in "Adding a capability, a route or a tool" exists; the tools test pins eleven | Adding | TRUE | each `func Test...` found; `tools_test.go`: `require.Len(t, capability.ToolCaps, 11)` |
| 27 | Three body capabilities describe the audit feeds | Events and audit | TRUE | `ticket.audit.diff`, `ticket.audit.follow`, `audit.requester_names` are body only (printed) |
| 28 | `Refused` is the zero value of `Cell` | Security notes | TRUE | `capability.go#Cell` |
| 29 | DESIGN's four class rules for the guard | Parity section | TRUE | DESIGN.md, "The capability table and the parity matrix (1.3.0)" |
| 30 | The CC column differs from the requester column in 13 rows, as listed | Rule 9 | TRUE | computed from the print: 13 rows; three refused to CC only (`account.api_keys.list_revoke`, `fields.form`, `ticket.follow_up`), `ticket.reopen_closed` with words on the requester's cell only, `fields.values.at_create` and the six `ticket.create*` rows `NoSuchDoor` for CC, `ticket.attach` and `ticket.reply.public` `Yes` for CC and `Own` for the requester |
| 31 | Nine tools on the requester column, eleven on staff, admin the same as staff; `assign_ticket` and `update_ticket_status` not on the requester column | Rule 13 | TRUE | computed from the print with `all` and `tools/list` left out: 9, 11, equal sets, and the two tools are the difference |
| 32 | 101 rows, 11 Twins, 1 Quirk, 17 Profiles | Rules 12, 26, 29 | TRUE | printed |

Counts: 6 first-round items and 32 rows above: 38.

## The whole table

101 rows in the note, 101 in the code, 0 rows differ in any of the six cells or the tool column. The eight "Body:" meanings are the eight body-only capabilities. The two corrected meanings are right (above). The other meanings were not re-read this round.

## Gaps a rebuilder would have to guess (unchanged from the first review, all minor)

1. `Gates()`, `GateReads`, `ProfileTouches` and `SettingValue` (`gates.go`) are exported and the note names none of them.
2. `SplitKey` and the spelling of a variant (`#name` or `#?query=`) are used and not defined.
3. The 48 variant keys and their doors are in no handbook note yet. A rebuilder needs the list; it belongs in [[parity-matrix]] or [[route-map]].
4. `ticket.create.phone` is `sess` for staff and admin and no code calls `Require` with it.
5. The Exceptions table row `403:session_required` holds only while connections are on (`mcp_connections_enabled` open); the row does not say so.

## Diagram check

Both flowcharts match the code: the order in `RequireWith` (row, persona for `PartyNone`, gate, cell), and every count on the second (101, 210 and 48, 210, 11, 11, 63, 1).

## Required fixes

None. Optional, exact text:

1. Interfaces, REST. Old: "(a refused, no-such-door cell, with the cell's words". New: "(a refused or no-such-door cell, with the cell's words".
2. Exceptions table, `403:session_required` row. Old: "A key or OAuth client on `POST /connect/request` and `/connect/deny` (requester, staff, admin)." New: "A key or OAuth client on `POST /connect/request` and `/connect/deny` while connections are on (requester, staff, admin)."

## The note's open questions

All four are real and unchanged.

## What I could not check

- The server package tests (`TestCapability_*` in `internal/server`, `TestRoutePolicy_*`, the parity tests) were read and not run, because another agent uses the shared database. The note's sentence that the static server tests "passed when run at the pinned commit without a database" is confirmed only for the capability package (my overlay run of that package compiled and passed its dump test; the package's own tests were run in the first review).
- The `Why` text of the 63 Exceptions was not compared with the handlers, apart from the four reopen entries.
- 99 of the 101 meanings in the table were not re-read this round.
