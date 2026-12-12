---
title: Capability table
type: chapter
area: features
owner_area: security
status: stale
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/domain/capability/**
  - backend/internal/server/respond.go
  - backend/internal/mcp/envelope.go
design_sections:
  - The capability table and the parity matrix (1.3.0)
  - "One rule per question: the viewer layer (1.3.0)"
migrations: []
openapi_tags: []
aliases: [capability table, persona by capability, capabilities]
---
# Capability table

The capability table is the one statement of what each kind of caller may do. It is Go data in
`internal/domain/capability`: every capability against six personas, with the setting that may open a
cell, the MCP tool that mirrors it, the words of its refusal and the reason for any cell that needs
one. Services and doors ask it through `capability.Require`; the route and tool maps beside it say
which capabilities each REST route and each MCP tool exercises; the parity matrix holds the live
answers of every route and tool to it. There is no database storage and no editor.

> [!warning] Stale: the CC build (`feat/cc-recipients-build`) adds 7 capabilities (102 to 109), 31 Exceptions (63 to 94) and 7 routes (211 to 218). The cell distribution (654 cells) was recounted from `table.go` for this note and agrees. The Exceptions-by-class table below was counted at `verified_at` and has not been counted again, so it does not reach 94; the totals above and in the diagram are the CC build's.

**Spec:** `DESIGN.md`, section "The capability table and the parity matrix (1.3.0)". This note maps
the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `Cap`, `Persona`, `Cell`, `Rule` and `Refusal` types; the table and how it is built; the 102
capabilities with every cell; `PersonaOf`, `Require`, `RequireWith`, `Allowed` and their callers; how a
refusal becomes a REST or MCP answer; `RouteCaps` and the route policy table; `ToolCaps` and
`ToolScopes`; the declared departures (`Exceptions`, `Quirks`, `Twins`); the profiles and gates; the CC
column (what a copy may do on a ticket and in each guest position is in [[copy-recipients]]); the tests that force a new capability, route or tool to be recorded.

Out: how a request's caller is built ([[viewer-layer]]); the harness, its callers, its golden files and
its guards in detail ([[parity-matrix]]); what each role is ([[personas-and-roles]]); the route list with
OpenAPI ids ([[route-map]]); the MCP tools themselves ([[mcp-tools]]).

## Concepts

- **Capability**: one thing a caller may be able to do, named by a lower-case dotted string (`ticket.reply.internal`).
- **Persona**: a column of the table ([[glossary#Persona]]).
- **Cell**: one persona's answer for one capability ([[glossary#Cell]]).
- **Gate**: the one settings key that opens a cell.
- **Door capability**: the first capability of a route key; its cell decides whether the call is let through.
- **Body capability**: any later capability of a key; it says what the answer carries, never whether the call is let through.
- **Exception**: a declared answer a door may give that its cell does not lead one to expect.
- **Twin**: an MCP tool paired with the REST route or routes that answer the same question.
- **Route policy**: the test-held table of each route's class, machine scopes and step-up ([[adr-0017-route-policy-table]]).

## Data

Not applicable: the table is Go data compiled into the binary. No table in the database holds it. The
settings it names as gates are rows of [[data-instance-and-misc#settings]], read by the doors, not by the
table.

### The types

| Type | Definition | Values |
|---|---|---|
| `Cap` | `string` | 109 constants in `caps.go`, one per row. |
| `Persona` | `int` | `Anonymous` 0, `Guest` 1, `Requester` 2, `CC` 3, `Staff` 4, `Admin` 5. `String()` gives `anonymous`, `guest`, `requester`, `cc`, `staff`, `admin`. |
| `Party` | `int` | `PartyNone` 0, `PartyCC` 1: a viewer's relation to one ticket. |
| `Cell` | `int` | The seven values below; `Refused` is 0. |
| `Rule` | struct | `Cell`, `Gate` (one settings key or `""`), `MCP` (tool name or `""`), `Why` (reason), `Msg` (refusal words or `""`). |
| `Refusal` | struct, an `error` | `Cap`, `Err` (`ErrForbidden` or `ErrSessionRequired`), `Msg`. `Error()` is `capability <cap>: <err>`; `Unwrap()` returns `Err`. |
| table | `map[Cap][6]Rule`, unexported var `table = buildTable()` | One `[6]Rule` per capability, indexed by `Persona`. |

(src: backend/internal/domain/capability/capability.go#Persona) (src: backend/internal/domain/capability/capability.go#Cell) (src: backend/internal/domain/capability/capability.go#Rule) (src: backend/internal/domain/capability/capability.go#Refusal) (src: backend/internal/domain/capability/table.go#table)

### The seven cell values

| Cell | `String()` | Meaning | `Require` answers |
|---|---|---|---|
| `Refused` (0) | `refused` | No. Also the value of a cell nobody filled. | `Refusal{ErrForbidden, Msg}` |
| `Yes` (1) | `allowed` | Yes. | `nil` |
| `Own` (2) | `own` | Yes for the caller's own ticket; the object check decides which. | `nil` |
| `InScope` (3) | `in_scope` | Yes for a ticket `ticket.CanView` admits; the object check decides. | `nil` |
| `SessionOnly` (4) | `session_only` | Yes to a web session; a machine credential is told to use one. | `nil` to a session; `Refusal{ErrSessionRequired, Msg}` when `v.Machine` |
| `Gated` (5) | `gated` | Yes while the cell's setting says so. | `nil`: the caller's own setting reader decides |
| `NoSuchDoor` (6) | `no_such_door` | This persona has no way to ask. | `Refusal{ErrForbidden, Msg}` |

(src: backend/internal/domain/capability/capability.go#Cell) (src: backend/internal/domain/capability/capability.go#RequireWith)

Across the 654 cells (109 rows by 6 personas) the table holds 316 `Refused`, 157 `Yes`, 21 `Own`, 19
`InScope`, 79 `SessionOnly`, 46 `Gated` and 16 `NoSuchDoor`. 27 refused cells carry words of their own;
no `NoSuchDoor` cell carries words or a gate. These counts come from a script that read `table` through
an in-package test at the commit in `verified_at`.

### How a row is written

`buildTable` writes each row as `row(tool, why, anon, guest, req, cc, staff, admin)`, where each of the
six arguments is a `cell` value made by one of these: `y` (Yes), `no` (Refused), `own`, `scope`
(InScope), `sess` (SessionOnly), `na` (NoSuchDoor), `set(key)` (Gated with gate `key`), `ownSet(key)`,
`scopeSet(key)`, `sessSet(key)` (Own, InScope or SessionOnly that also carry a gate), and `refuse(msg)`
(Refused with words). `row` then, for each persona: copies the cell, gate and words; sets `MCP` to the
row's tool when the persona is `Requester` or above and the cell is reachable (`Yes`, `Own`, `InScope`,
`SessionOnly`, `Gated`); and sets `Why` to the row's reason when the cell is `Gated`, carries a gate, is
`Refused` or `SessionOnly` for `Staff` or `Admin`, or is reachable for `Requester` or above with no tool.
(src: backend/internal/domain/capability/table.go#row) (src: backend/internal/domain/capability/table.go#buildTable)

`buildTable` names 15 gate keys as constants and five refusal sentences: "only admins can close
tickets", "only staff can edit custom fields", "only staff can post internal notes", "only staff can file
a ticket for someone else", "only staff can reclassify tickets", plus the generic "you do not have
permission to perform this action". One cell, `ticket.reopen_closed` for the requester, carries its own
sentence, "users cannot directly reopen tickets". (src: backend/internal/domain/capability/table.go#buildTable)

The read-only accessors are `Lookup(c, p)` (false for an unknown capability or persona), `Caps()` (sorted),
`Rows()` (a copy) and `Allowed(v, c)`. Nothing outside the package can write the table.
(src: backend/internal/domain/capability/capability.go#Lookup) (src: backend/internal/domain/capability/capability.go#Rows) (test: backend/internal/domain/capability/capability_test.go#TestCapability_AccessorsAreReadOnly)

## Rules

### Reading the table

1. `PersonaOf(v, party)` maps viewer kind `Guest` to `Guest`, `Requester` to `Requester` (or `CC` when `party` is `PartyCC`), `Staff` to `Staff`, `Admin` to `Admin`, and every other kind, the zero viewer included, to `Anonymous`. A staff viewer stays `Staff` and a guest stays `Guest` whatever the party. (src: backend/internal/domain/capability/capability.go#PersonaOf) (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
2. `RequireWith(v, c, open)` refuses a capability that has no row with `Refusal{ErrForbidden}`; otherwise it reads the cell of `PersonaOf(v, PartyNone)`. (src: backend/internal/domain/capability/capability.go#RequireWith) (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
3. When `open` is not nil and the cell has a gate, `RequireWith` calls `open(gate)` first; false refuses with `ErrForbidden` and the cell's words, before the cell's own answer, so a machine credential is not told to "use a session" for something the persona may not do at all. (src: backend/internal/domain/capability/capability.go#RequireWith) (test: backend/internal/domain/capability/capability_test.go#TestRequireWith_TheGateOfTheCell) (test: backend/internal/domain/capability/capability_test.go#TestRequireWith_EveryGateIsAsked)
4. Then `Yes`, `Own`, `InScope` and `Gated` pass (`nil`); `SessionOnly` passes a session and refuses a machine credential with `ErrSessionRequired` and the cell's words; `Refused`, `NoSuchDoor` and any other value refuse with `ErrForbidden` and the cell's words. (src: backend/internal/domain/capability/capability.go#RequireWith) (test: backend/internal/domain/capability/capability_test.go#TestRequire_TheCellIsThePersonas)
5. `Require(v, c)` is `RequireWith(v, c, nil)`: it never reads a gate. `Allowed(v, c)` is `Require(v, c) == nil`. (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/capability/capability.go#Allowed) (test: backend/internal/domain/capability/capability_test.go#TestAllowed)
6. Outside the package, production code calls `capability.Require` 25 times in 9 files and `capability.Allowed` twice; nothing outside the package calls `RequireWith`. A gate is therefore enforced by each door's own setting reader, not by the table; the parity matrix checks that the two agree. The 25 `Require` calls are: `ticket/create_rules.go` (3: `TicketCreate`, `TicketCreateCC`, `TicketCreateOnBehalf`), `ticket/reply_rules.go` (2: `TicketReplyPublic`, `TicketReplyInternal`), `ticket/service.go` (6: `TicketPriority`, `TicketReclassify`, `TicketAssign`, and `TicketLinksWrite` three times), `ticket/statuses_with_counts.go` (1: `StatusesCounts`), `customfield/viewer_rules.go` (1: `FieldsValuesWrite`), `server/doors.go` (1: `TicketFollowUp`), `server/handler_attachments.go` (2: `TicketAttachmentsRead`), `server/handler_tickets.go` (2: `TicketReopenClosed`, `TicketClose`), `mcp/server.go` (7: `TicketAssign` twice, `TicketAttachmentsRead` twice, `TicketReplyInternal`, `TicketStatus` twice). The two `Allowed` calls are `ShapeReply` (`TicketReplySilent`) and the MCP tool filter. (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/mcp/envelope.go#Server.toolFilter) (src: backend/internal/domain/capability/exceptions.go#Exceptions)
7. On REST, `handleError` answers `ErrSessionRequired` with `403 session_required` and the cell's words, else "this action requires a signed-in session, not an API key or OAuth client"; and `ErrForbidden` with `403 forbidden` and the cell's words, else "you do not have permission to perform this action". (src: backend/internal/server/respond.go#handleError) (src: backend/internal/middleware/auth.go#SessionRequiredMessage)
8. On MCP, `storeErr` answers either refusal as a tool error result whose text is the cell's words, else the same two sentences. (src: backend/internal/mcp/server.go#storeErr)
9. The CC column has a caller now (#696): `ticket.Access` answers `Persona: capability.CC, Party: capability.PartyCC` for a linked copy (`backend/internal/domain/ticket/visibility.go`), and `PersonaOf` maps it to CC. `Require(v, c)` takes no party, though, so a handler's `Require` reads the **Requester** column for a copy. The CC column is therefore enforced by the parity check and the cell-specific tests, not by the handlers. This is a recorded residual (R0 G3): safe today, because the one cell where a copy is narrower (follow-up) is also blocked by the door's `CanView`. The column differs from the requester column in 4 rows (of 109): `ticket.ccs.add` is `SessionOnly` for the requester and `Refused` for CC; `ticket.follow_up` is `Own` for the requester and `Refused` for CC; `ticket.attach` and `ticket.reply.public` are `Yes` for CC where the requester's are `Own`. (src: backend/internal/domain/capability/capability.go#PersonaOf) (src: backend/internal/domain/capability/table.go#buildTable) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
10. `ticket.ccs.account_state` is a body capability only: `GET /api/v1/tickets/{id}/ccs` carries it beside `ticket.ccs.read` and it has no door and no MCP tool (#696). The same is true of `mcp.use` (served by `/mcp`, outside `/api/v1`) and `mcp.tools.list` (the `tools/list` answer); a test lists the three and fails when any gains a user or another row loses its last one. (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/domain/capability/routes_test.go#TestCapability_NoOrphanRows)

### What a row must hold

11. Every capability has exactly six rules; every cell is one of the seven values; only `Gated`, `Own`, `InScope` and `SessionOnly` cells may carry a gate, a `Gated` cell must; every gate is a settings key `admin.Policy` knows; a tool is named only on a reachable cell of `Requester` or above and only from the list of eleven tools plus `all` and `tools/list`; `Why` is present wherever `row` must set it; words (`Msg`) appear only on `Refused` or `SessionOnly` cells; the `Anonymous` column has no `Own`, `InScope` or `SessionOnly` cell. (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal)
12. Every string constant in `caps.go` is a row and every row is a constant; `caps.go` holds string constants and nothing else. (test: backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow)
13. Nine tools are named on the requester column and eleven on the staff column; the admin column names the same tools as staff; `assign_ticket` and `update_ticket_status` are not on the requester column. (test: backend/internal/domain/capability/capability_test.go#TestCapability_ToolsPerPersona) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
14. Every gate a cell carries is one `GateOpen` answers for, and some profile (the base counts) has it open and some has it closed for that cell's persona. (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_KnowsEveryGateThatIsNamed) (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_EveryGatedCellHasBothStates)

### Routes

15. `RouteCaps` maps a key, `"METHOD /path"` or `"METHOD /path#variant"`, to its capabilities. It has 271 keys: 218 routes and 53 variants (counted from `routes.go` at the current commit; the copy routes of #696 are among them). The first capability of a key is its door (`Door`); the rest are body capabilities (`BodyCaps`), read from the answer's body by the matrix, and for that key they never decide whether the call is let through. Eight capabilities are body capabilities only (the rows marked "Body:" in the table). A test (`neverADoor`) holds seven of them to never being a door; `audit.requester_names` is not in its list. Seven others are a door on one key and a body capability on another: `fields.values.at_create`, `list.paging`, `ticket.create.item`, `ticket.create.priority`, `ticket.create.type`, `ticket.reply.internal` and `ticket.resolve`. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/routes.go#Door) (src: backend/internal/domain/capability/routes.go#BodyCaps) (test: backend/internal/domain/capability/doors_test.go#TestRouteCaps_NoBodyCapIsADoor) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
16. A variant's reach is its own door's reach AND its route's, kind by kind, so a variant is never reachable by a caller its route refuses. `ReachOf` reports four booleans: a caller with no credential (read as the persona `AnonymousAs` names: `Guest` for `POST /api/v1/guest/tickets` and `GET /api/v1/guest/fields`, else `Anonymous`), a guest, a session (true when the requester, staff or admin cell is `Yes`, `Own`, `InScope`, `Gated` or `SessionOnly`), and a machine credential (true when one of those three cells is `Yes`, `Own`, `InScope` or `Gated`). The CC column is not read. A no-credential or guest caller is let in by `Yes`, `Own`, `InScope` or `Gated`. (src: backend/internal/domain/capability/routes.go#ReachOf) (src: backend/internal/domain/capability/routes.go#AnonymousAs) (test: backend/internal/domain/capability/routes_test.go#TestReachOf)
17. `ObjectChecked(key)` is true for every key under `/api/v1/tickets/{id}`, and `OutOfReach(key)` is then `404:not_found`: whatever the cell says, a caller who cannot open the ticket gets `404`. A test holds this to the routes the router puts behind `requireTicketAccess`, both ways. (src: backend/internal/domain/capability/routes.go#ObjectChecked) (src: backend/internal/domain/capability/routes.go#OutOfReach) (test: backend/internal/server/capability_routes_test.go#TestCapability_ObjectCheckedIsWhatTheRouterDoes)
18. Every route the router serves has a `RouteCaps` entry and every entry's route is served; `RouteCaps` and `routePolicy` name the same 218 routes. (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap) (test: backend/internal/server/capability_routes_test.go#TestCapability_RoutePolicyAndRouteCapsNameTheSameRoutes)
19. What the table says a route's door admits is what the router admits: a `public` route's door lets a caller with no credential in, a `guest` route's lets a guest in, a `session` route's door does not reach a machine credential, a `machine` route's does; and the roles a base door's cells admit equal the roles the router's own check admits, except four routes whose door is declared narrower than the router (`POST /tickets/{id}/close`, `POST /tickets/{id}/reopen`, `POST /tickets/{id}/resolve`, `PUT /tickets/{id}/custom-fields`). (test: backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy) (test: backend/internal/server/capability_routes_test.go#TestCapability_BaseDoorsAdmitWhatTheRouterAdmits)
20. Machine scope is not in the table. `routePolicy` (a `_test.go` file in `internal/server`) gives each of the routes a class and a step-up mark. **The counts that follow were measured on the CC build (218 routes):** 28 `public`, 7 `guest`, 77 `session`, 106 `machine`; 21 routes `always` ask for a fresh proof and 3 are `conditional` (`PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}`, `PATCH /api/v1/admin/webhooks/{id}`). A `machine` row names the scopes an API key needs and, separately, an OAuth client's; 69 of the 106 `machine` rows give no OAuth scopes (`oauthScopes` nil, the client's role refused). These counts, and the `RouteCaps` counts in rule 15, are from a throw-away in-package test that counted the maps on the CC build. (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
21. The seven `guest` routes are `GET /api/v1/guest/ticket`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments` and, from #696, `GET`, `POST /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/{ccId}`. The three `public` routes are `POST /guest/tickets`, `GET /guest/fields` and `POST /guest/resend`. The first four and the upload have a door whose guest cell is gated on `guest_submission_enabled` (`guest_attachments_enabled` for the upload); the copy routes are gated on `ticket_cc_enabled` and on the guest position (`ccLinkMayReach`, `handler_guest_position.go`), not on submission alone. Each closed gate answers `404:not_found` for every caller (an Exception). (src: backend/internal/server/route_policy_test.go#routePolicy) (CC build, #696, not on beta yet: `backend/internal/server/handler_guest_position.go#ccLinkMayReach`) (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/domain/capability/doors_test.go#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404)

### Tools

22. `ToolCaps` gives each of the eleven MCP tools one capability and `ToolScopes` one machine scope. The tool's capability row names the tool in its MCP column; the registered tools, `ToolCaps` and `ToolScopes` name the same eleven. (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/tools.go#ToolScopes) (test: backend/internal/domain/capability/tools_test.go#TestToolCaps_AreRowsThatNameTheirTool) (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa)
23. `tools/list` shows a caller the tools whose capability `Allowed` admits and, for a machine credential, whose scope it holds; a viewer that is not a requester, staff or admin is shown none. A call to a tool not listed is still refused by the tool's own check. Because `Allowed` reads no gate, no tool's capability may be gated for `Requester`, `CC`, `Staff` or `Admin`; a test fails the day one is. (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/domain/capability/tools_test.go#TestToolCaps_NoToolCapIsGatedForAnMCPPersona) (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused)

| Tool | Capability (`ToolCaps`) | Machine scope (`ToolScopes`) |
|---|---|---|
| `get_ticket` | `ticket.read` | `tickets:read` |
| `list_tickets` | `list.own` | `tickets:read` |
| `list_attachments` | `ticket.attachments.read` | `tickets:read` |
| `list_categories` | `catalogue.categories` | `tickets:read` |
| `list_statuses` | `statuses.counts` | `tickets:read` |
| `list_ticket_fields` | `fields.form` | `tickets:read` |
| `create_ticket` | `ticket.create` | `tickets:write` |
| `add_reply` | `ticket.reply.public` | `tickets:write` |
| `create_follow_up` | `ticket.follow_up` | `tickets:write` |
| `assign_ticket` | `ticket.assign` | `tickets:write` |
| `update_ticket_status` | `ticket.status` | `tickets:write` |

(src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/tools.go#ToolScopes)

### Declared departures

24. `Exceptions` holds 63 entries. Each names a route key, the capability whose cell the answer departs from, a persona (or `EveryPersona`, -1), whether it holds only for a machine credential, a condition (gate states for the run, and an object state in words), the class the door may additionally answer, and why. An Exception adds one permitted class; it never replaces the cell's own answer. (src: backend/internal/domain/capability/exceptions.go#Exception) (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/exceptions.go#Exception.Holds) (test: backend/internal/domain/capability/routes_test.go#TestException_HoldsOnlyWhereItsConditionIs)
25. Every Exception is traced to a file and a name in the code, and every traced departure is an Exception; every Exception names a real cell; and in the matrix every Exception is exercised by some row and needed by some row (an Exception that excuses nothing fails). (test: backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing) (test: backend/internal/domain/capability/routes_test.go#TestCapability_ExceptionsNameRealCells) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable)
26. `Quirks` holds one body difference: every caller of `GET /api/v1/guest/fields` is answered as the guest form's viewer. `Twins` holds eleven pairs, one per tool, each naming the REST route keys the tool is compared with, at least one of which has the tool's capability as its door, and declaring each way the answers differ, the untrusted-text wrapper on every one. (src: backend/internal/domain/capability/exceptions.go#Quirks) (src: backend/internal/domain/capability/twins.go#Twins) (test: backend/internal/domain/capability/departures_test.go#TestQuirks_AreTracedToTheCode) (test: backend/internal/domain/capability/twins_test.go#TestTwins_NameRealRoutesAndToolsAndShareTheirDoor) (test: backend/internal/domain/capability/twins_test.go#TestTwins_EveryDifferenceSaysWhy)

The 63 Exceptions by the class they permit (from a count over `Exceptions` at the commit in `verified_at`):

| Class | Count | What they are |
|---|---|---|
| `2xx` | 15 | A requester's `priority`, `item_id` (with `users_show_items` off) and silent reply, answered with a warning; the guest form's `priority`, `type_id`, `item_id` and a guest reply's `internal`, accepted and ignored; `scope=assigned_to_me` from a requester or CC, read as their own list; the catalogue's empty answer for a level not shown (6). |
| `404:not_found` | 15 | The 14 `/guest` keys while their gate is closed, for every caller; a machine credential deleting another person's key. |
| `401` | 6 | The three catalogue routes for anonymous and guest callers while guest submission is off. |
| `403:session_required` | 6 | A key or OAuth client on `POST /connect/request` and `/connect/deny` (requester, staff, admin). |
| `403:signup_disabled` | 6 | `POST /auth/signup` while signup is off, every persona. |
| `403:reauth_required` | 4 | `POST /connect/approve` from a stale session while connections are off. |
| `404:unavailable` | 3 | The three consent routes while connections are off. |
| `400:bad_request` | 2 | `POST /tickets#phone` from a staff or admin machine credential. |
| `409:ticket_closed` | 2 | `POST /tickets/{id}/reopen` by staff or admin while the reopen policy does not admit them (the handler asks `Require`, not `RequireWith`). |
| `409:ticket_not_closed` | 2 | The same route on a ticket that is not Closed. |
| `403:forbidden` | 1 | A scoped staff member listing a group they are not in. |
| `403:api_keys_not_allowed` | 1 | A staff member creating a key while `staff_can_create_api_keys` is off. |

### Gates and profiles

27. Cells name 15 distinct gate keys: `audit_mask_requester_names`, `available_queue_roles`, `closed_reopen_policy`, `guest_attachments_enabled`, `guest_submission_enabled`, `guests_show_items`, `guests_show_types`, `mcp_connections_enabled`, `mcp_enabled`, `self_signup_enabled`, `staff_can_create_api_keys`, `staff_can_view_follow_audit`, `staff_can_view_ticket_change_history`, `ticket_cc_enabled`, `users_show_items`. (src: backend/internal/domain/capability/table.go#buildTable)
28. `GateOpen(profile, gate, persona)` answers for 19 keys (`settingDefault`: the 15 gates of rule 27 plus `ticket_scope_enforced`, `sla_enabled`, `open_registration_enabled` and `guest_cc_enabled`) from the profile's settings and the shipped defaults. It reads effective values: the three guest gates are open only while `guest_submission_enabled` is, `guests_show_items` only while `guests_show_types` is; `closed_reopen_policy` `staff_admin` opens staff and admin, `admin` opens admin, `off` opens nobody; `available_queue_roles` always opens admin and opens staff when it lists `staff`; `closed_reopen_policy` and `available_queue_roles` are closed for every persona but staff and admin; `audit_mask_requester_names` is not a boolean: it is open when its stored value is not `"everywhere"`, so the `audit_mask_admin_log` and `audit_mask_ticket_log` profiles open it; `mcp_enabled` is open by default. An unknown profile or gate is closed. (src: backend/internal/domain/capability/gates.go#GateOpen) (src: backend/internal/domain/capability/gates.go#settingDefault) (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_Answers) (test: backend/internal/domain/capability/gates_test.go#TestCapability_TheAuditMaskIsOpenWhereARequesterIsNamed)
29. `Profiles` holds 21 settings profiles the matrix runs besides the base: `scope_on`, `available_staff`, `guests_on`, `guests_attach`, `guests_types_items`, `users_items`, `mcp_off`, `sla_on`, `reopen_staff`, `reopen_admin`, `history_on`, `follow_audit_on`, `staff_keys_on`, `audit_mask_admin_log`, `audit_mask_ticket_log`, `cc_on`, `cc_guest_only`, `cc_uploads_off`, `cc_scope_on`, `connections_on`, `signup_on`. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/routes_test.go#TestCapability_ProfilesFlipRealSettings)

## Edge cases

1. A capability that is not in the table, asked by an administrator: refused, `ErrForbidden`, no words. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
2. The zero viewer asks `ticket.read`: refused (Anonymous cell). (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
3. A staff API key asks `ticket.follow` (session only): `ErrSessionRequired`; the same staff member's session: allowed. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
4. A requester's machine credential asks `account.api_keys.create`: `ErrForbidden`, not `ErrSessionRequired`, because the cell is refused. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
5. A staff machine credential asks `account.api_keys.create` through `RequireWith` with `staff_can_create_api_keys` off: `ErrForbidden` before the session-only answer; with it on: `ErrSessionRequired`. (test: backend/internal/domain/capability/capability_test.go#TestRequireWith_TheGateOfTheCell)
6. A requester asks `ticket.close`: refused with "only admins can close tickets"; staff get the same words. (test: backend/internal/domain/capability/capability_test.go#TestCapability_CloseWordsOnEveryRefusedCell)
7. A requester copied on a ticket (`PartyCC`): `PersonaOf` gives `CC`; a staff member copied stays `Staff`. `ticket.Access` passes `PartyCC` for a linked copy (`visibility.go`); `Require` still reads the Requester column (rule 9). (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)
8. A copy from `Rows()` is changed: the table is unchanged. (test: backend/internal/domain/capability/capability_test.go#TestCapability_AccessorsAreReadOnly)
9. A tool hidden from `tools/list` is called anyway: refused by the tool. (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused)

## Flows

```mermaid
flowchart TD
    C[RequireWith v, c, open] --> R{row for c?}
    R -->|no| F1[Refusal ErrForbidden]
    R -->|yes| P[persona = PersonaOf v, PartyNone]
    P --> G{open given and cell has a gate?}
    G -->|yes, open says no| F2[Refusal ErrForbidden, cell words]
    G -->|no gate, nil open, or open says yes| K{cell}
    K -->|Yes, Own, InScope, Gated| OK[nil: object check or reader decides]
    K -->|SessionOnly| M{v.Machine?}
    M -->|yes| S[Refusal ErrSessionRequired, cell words]
    M -->|no| OK
    K -->|Refused, NoSuchDoor| F3[Refusal ErrForbidden, cell words]
    F1 --> H[REST 403 forbidden / MCP error text]
    F2 --> H
    F3 --> H
    S --> H2[REST 403 session_required / MCP error text]
```

What `RequireWith` answers, in the code's order, and how REST and MCP write the refusal. `Require`
passes a nil `open`. (src: backend/internal/domain/capability/capability.go#RequireWith) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/mcp/server.go#storeErr)

```mermaid
flowchart LR
    CAPS[caps.go: 109 Cap constants] --- TAB[table.go: buildTable rows]
    TAB --- RC[routes.go: RouteCaps, 218 routes and 53 variants]
    RC --- RP[route_policy_test.go: routePolicy, 218 rows]
    RP --- RT[the chi router]
    TAB --- TC[tools.go: ToolCaps and ToolScopes, 11 tools]
    TC --- MT[mcp: registered tools]
    TC --- TW[twins.go: 11 Twins]
    TW --- RC
    TAB --- EX[exceptions.go: 94 Exceptions, 1 Quirk]
    EX --- PM[parity matrix: live answers of every route and tool]
    RC --- PM
    TC --- PM
```

What holds what to what. Each line is one or more tests named under Rules. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/exceptions.go#Exceptions)

## The whole table

Generated from `table` at the commit in `verified_at` by an in-package script, and checked against the cell counts
above. Cell notation: `Y` allowed, `N` refused, `N*` refused with words of its own, `own`, `scope` (in
scope), `sess` (session only), `G` (gated), `n/a` (no such door); a backquoted key after `G`, `own` or
`sess` is the cell's gate. The MCP tool column is the tool the row names for its reachable cells of
requester and above (`all` and `tools/list` are the two pseudo-tools); "none" means no tool.

| Capability | Meaning | Anon | Guest | Req | CC | Staff | Admin | MCP tool |
|---|---|---|---|---|---|---|---|---|
| `account.api_keys.create` | Create one's own API key (`POST /me/api-keys`). | N | N | N | N | sess `staff_can_create_api_keys` | sess | none |
| `account.api_keys.list_revoke` | List and revoke one's own API keys. | N | N | sess | N | sess | sess | none |
| `account.api_keys.scopes` | Read the scopes one may put on a key. | N | N | N | N | sess | sess | none |
| `account.appearance` | Set one's own theme (`PATCH /me/appearance`). | N | N | sess | sess | sess | sess | none |
| `account.connections` | List and end one's own MCP connections. | N | N | sess | sess | sess | sess | none |
| `account.email_preferences` | Set one's own staff email preferences. | N | N | N | N | sess | sess | none |
| `account.reauth` | Give a fresh proof (step-up), `POST /me/reauth`. | N | N | sess | sess | sess | sess | none |
| `account.security` | Change one's password, enrol TOTP, list, register and remove one's passkeys, and end the sessions that did not prove a second factor (`POST /me/sessions/end-unverified`). | N | N | sess | sess | sess | sess | none |
| `account.sessions.revoke` | Sign out everywhere: every session of the account, this one included. | N | N | sess | sess | sess | sess | none |
| `admin.audit` | Read the admin-wide audit log (`GET /admin/audit`). | N | N | N | N | N | Y | none |
| `admin.connections` | List and delete every person's MCP connections. | N | N | N | N | N | sess | none |
| `admin.credentials` | List API keys and OAuth clients, list scopes, revoke a key. | N | N | N | N | N | Y | none |
| `admin.credentials.session` | Issue a key, create, rotate or delete an OAuth client (session, step-up); revoke another person's key. | N | N | N | N | N | sess | none |
| `admin.other` | Administration reads and writes open to an admin key: catalogue, groups, custom fields, SLA policies, tags, canned responses, plugins. | N | N | N | N | N | Y | none |
| `admin.other.session` | Administration with no machine door: email templates, field usage and order, group member and scope writes, plugin upload, a user's passkey list. | N | N | N | N | N | sess | none |
| `admin.settings.read` | Read settings (the SAML and OIDC keys only in a session, see `admin.sso.read`), security warnings, statuses (admin view), the post-upgrade state. | N | N | N | N | N | Y | none |
| `admin.settings.write` | Write settings, logo, icon and statuses. | N | N | N | N | N | sess | none |
| `admin.sso.read` | Read the SAML and OIDC configuration (`GET /admin/saml`, `GET /admin/oidc`), in a session only: a key holding `settings:read` is refused. | N | N | N | N | N | sess | none |
| `admin.sso.write` | Write SAML and OIDC configuration. | N | N | N | N | N | sess | none |
| `admin.users` | List and read user accounts. | N | N | N | N | N | Y | none |
| `admin.users.write` | Create, change, delete a user; set a password; remove a passkey. | N | N | N | N | N | sess | none |
| `admin.webhooks.create` | Create a webhook (a person approves the URL). | N | N | N | N | N | sess | none |
| `admin.webhooks.delete` | Delete a webhook. | N | N | N | N | N | Y | none |
| `admin.webhooks.read` | List webhooks and their deliveries. | N | N | N | N | N | Y | none |
| `admin.webhooks.reapprove` | Re-approve a webhook. | N | N | N | N | N | sess | none |
| `admin.webhooks.redeliver` | Redeliver one webhook delivery. | N | N | N | N | N | Y | none |
| `admin.webhooks.update` | Change a webhook. | N | N | N | N | N | sess | none |
| `audit.requester_names` | Body: a requester's name (not the label) in the audit feeds. | N | N | N | N | G `audit_mask_requester_names` | G `audit_mask_requester_names` | none |
| `auth.oauth_token` | Exchange client credentials for a token. | Y | Y | Y | Y | Y | Y | none |
| `auth.second_factor` | Complete the second factor (TOTP or passkey) of a sign-in. | N | N | sess | sess | sess | sess | none |
| `auth.sign_in` | Sign in, list providers, reset a password, signup status, verify an email, the SSO exchanges. | Y | Y | Y | Y | Y | Y | none |
| `auth.sign_out` | Sign out. | Y | Y | Y | Y | Y | Y | none |
| `auth.sign_up` | Ask for an account (self-service signup). | G `self_signup_enabled` | G `self_signup_enabled` | G `self_signup_enabled` | G `self_signup_enabled` | G `self_signup_enabled` | G `self_signup_enabled` | none |
| `catalogue.archived` | Body: archived categories, types and items in the catalogue answer. | N | N | N | N | Y | Y | `list_categories` |
| `catalogue.categories` | List the category tree (`GET /categories`). | G `guest_submission_enabled` | G `guest_submission_enabled` | Y | Y | Y | Y | `list_categories` |
| `catalogue.items` | See the item level of the catalogue. | G `guests_show_items` | G `guests_show_items` | G `users_show_items` | G `users_show_items` | Y | Y | `list_categories` |
| `catalogue.types` | See the type level of the catalogue. | G `guests_show_types` | G `guests_show_types` | Y | Y | Y | Y | `list_categories` |
| `dashboard` | Read the dashboard (`GET /dashboard`). | N | N | own | own | Y | Y | none |
| `fields.form` | List the custom fields a form offers. | N | G `guest_submission_enabled` | Y | N | Y | Y | `list_ticket_fields` |
| `fields.values.at_create` | Set custom field values when filing. | n/a | Y | Y | n/a | Y | Y | `create_ticket` |
| `fields.values.read` | Read a ticket's custom field values. | N | N | own | own | scope | Y | `get_ticket` |
| `fields.values.write` | Change a ticket's custom field values after filing. | N | N | N* | N* | scope | Y | none |
| `groups.list` | List groups for the assignee picker (`GET /groups`). | N | N | N | N | Y | Y | none |
| `guest.resend` | Ask for a guest link to be sent again. | G `guest_submission_enabled` | G `guest_submission_enabled` | G `guest_submission_enabled` | G `guest_submission_enabled` | G `guest_submission_enabled` | G `guest_submission_enabled` | none |
| `list.all` | List every ticket (`scope=all`). | N | N | N | N | N | Y | `list_tickets` |
| `list.available` | Open the Available queue (`scope=unassigned`). | N | N | N | N | G `available_queue_roles` | Y | `list_tickets` |
| `list.default_scope` | Body: the surface's default list scope (REST `mine`, MCP `visible`). | n/a | n/a | own | own | Y | Y | `list_tickets` |
| `list.group_not_member` | List by `assignee_group_id` for a group one is not in. | N | N | N | N | Y | Y | `list_tickets` |
| `list.own` | List one's own visible tickets (`GET /tickets`). | N | n/a | Y | Y | Y | Y | `list_tickets` |
| `list.paging` | Page a list with `limit` and `offset`. | n/a | n/a | Y | Y | Y | Y | `list_tickets` |
| `list.queues` | Use the staff queues (for example `scope=assigned_to_me`). | N | N | N | N | Y | Y | `list_tickets` |
| `list.reporter_id` | Filter a list by `reporter_id`. | N | N | N | N | Y | Y | `list_tickets` |
| `list.requester_search` | Filter a list by free-text `requester`. | N | N | N | N | Y | Y | `list_tickets` |
| `mcp.connect` | Approve an MCP connection (session, step-up). | N | N | sess `mcp_connections_enabled` | sess `mcp_connections_enabled` | sess `mcp_connections_enabled` | sess `mcp_connections_enabled` | none |
| `mcp.connect.request` | Read or cancel a connection request on the consent page. | G `mcp_connections_enabled` | G `mcp_connections_enabled` | G `mcp_connections_enabled` | G `mcp_connections_enabled` | G `mcp_connections_enabled` | G `mcp_connections_enabled` | none |
| `mcp.tools.list` | The MCP `tools/list` answer (no route). | N | N | Y | Y | Y | Y | `tools/list` |
| `mcp.use` | Use the MCP endpoint at all (no route under `/api/v1`). | N | N | G `mcp_enabled` | G `mcp_enabled` | G `mcp_enabled` | G `mcp_enabled` | `all` |
| `me.read` | Read one's own identity (`GET /me`). | N | N | Y | Y | Y | Y | none |
| `people.lookup` | Look up a requester to file for (`GET /users/lookup`). | N | N | N | N | sess | sess | none |
| `people.staff_list` | List assignable staff names (`GET /staff`). | N | N | N | N | Y | Y | none |
| `public.site` | Read site name, logo, icons, manifest, health. | Y | Y | Y | Y | Y | Y | none |
| `reports.kpi` | Read the KPI report. | N | N | N | N | Y | Y | none |
| `setup.run` | Create the first administrator (`POST /setup`). | Y | Y | Y | Y | Y | Y | none |
| `setup.status` | Ask whether setup is needed. | Y | Y | Y | Y | Y | Y | none |
| `statuses.counts` | List statuses with counts (`GET /statuses`). | N | N | own | own | Y | Y | `list_statuses` |
| `tags.list` | List active tags to pick from (`GET /tags`). | N | N | N | N | Y | Y | none |
| `text.default_format` | Body: the surface's default text format (REST `plain`, MCP `markdown`). | n/a | n/a | Y | Y | Y | Y | `all` |
| `ticket.assign` | Assign or unassign a ticket. | N | N* | N* | N* | scope | Y | `assign_ticket` |
| `ticket.attach` | Upload an attachment. | N | G `guest_attachments_enabled` | own | Y | scope | Y | none |
| `ticket.attachments.read` | List and download attachments. | N | N | own | own | scope | Y | `list_attachments` |
| `ticket.audit` | Read a ticket's audit feed. | N | N | N | N | scope | Y | none |
| `ticket.audit.diff` | Body: the field-level diff in an audit entry. | N | N | N | N | G `staff_can_view_ticket_change_history` | Y | none |
| `ticket.audit.follow` | Body: followed and unfollowed entries in the audit feed. | N | N | N | N | G `staff_can_view_follow_audit` | Y | none |
| `ticket.canned_responses` | Read canned responses for a ticket. | N | N | N | N | Y | Y | none |
| `ticket.ccs.account_state` | See a CC's account state (a body capability of `GET /api/v1/tickets/{id}/ccs`, #696). | N | N | N | N | sess | sess | none |
| `ticket.close` | Close a ticket by hand. | N | N | N* | N* | N* | Y | `update_ticket_status` |
| `ticket.create` | File a ticket. | n/a | G `guest_submission_enabled` | Y | n/a | Y | Y | `create_ticket` |
| `ticket.create.item` | Choose an item when filing. | n/a | G `guests_show_items` | G `users_show_items` | n/a | Y | Y | `create_ticket` |
| `ticket.create.on_behalf` | File for someone else (`reporter_user_id` or `reporter_email`). | n/a | N* | N* | n/a | Y | Y | `create_ticket` |
| `ticket.create.phone` | Record `source_channel: phone` when filing for someone. | n/a | N | N | n/a | sess | sess | none |
| `ticket.create.priority` | Choose a priority when filing. | n/a | N | N | n/a | Y | Y | `create_ticket` |
| `ticket.create.type` | Choose a type when filing. | n/a | G `guests_show_types` | Y | n/a | Y | Y | `create_ticket` |
| `ticket.follow` | Follow or unfollow a ticket oneself. | N | N | N | N | sess | sess | none |
| `ticket.follow_up` | Open a follow-up from a Closed ticket. | N | G `guest_submission_enabled` | own | N | scope | Y | `create_follow_up` |
| `ticket.followers.read` | List a ticket's followers. | N | N | N | N | scope | Y | none |
| `ticket.followers.write` | Add or remove another person as a follower. | N | N | N | N | sess | sess | none |
| `ticket.history` | Read a ticket's status timeline. | N | N | N | N | scope | Y | none |
| `ticket.internal_notes.read` | Body: internal notes in the thread. | N | N | N | N | Y | Y | `get_ticket` |
| `ticket.links.read` | Read a ticket's links. | N | N | N | N | scope | Y | `get_ticket` |
| `ticket.links.write` | Add or remove a link. | N | N | N | N | scope | Y | none |
| `ticket.priority` | Change a ticket's priority. | N | N | N | N | scope | Y | none |
| `ticket.read` | Open a ticket and its thread. | N | own `guest_submission_enabled` | own | own | scope | Y | `get_ticket` |
| `ticket.reclassify` | Change a ticket's category, type or item. | N | N* | N* | N* | scope | Y | none |
| `ticket.reopen_closed` | Reopen a Closed ticket by force. | N | N | N* | N | G `closed_reopen_policy` | G `closed_reopen_policy` | `update_ticket_status` |
| `ticket.reply.internal` | Post an internal note. | N | N* | N* | N* | Y | Y | `add_reply` |
| `ticket.reply.public` | Post a public reply. | N | G `guest_submission_enabled` | own | Y | scope | Y | `add_reply` |
| `ticket.reply.silent` | Reply without mailing the requester (`notify_customer: false`). | N | N | N | N | Y | Y | none |
| `ticket.reputation_recheck` | Re-run an attachment's reputation lookup. | N | N | N | N | sess | sess | none |
| `ticket.resolve` | Resolve a ticket. | N | N | N | N | scope | Y | `update_ticket_status` |
| `ticket.staff_view` | Body: the staff-only parts of a ticket answer. | N | N | N | N | Y | Y | `get_ticket` |
| `ticket.status` | Change a ticket's status (`PATCH`). | N | N* | N* | N* | scope | Y | `update_ticket_status` |
| `ticket.tags` | Read, add and remove a ticket's tags. | N | N | N | N | scope | Y | none |

## What the parity matrix needs from the table

[[parity-matrix]] describes the harness. What it takes from this table:

- **The door and its cell.** For each answered row the guard reads the cell of the key's door capability
  for the caller's persona (`AnonymousAs` for the two public guest routes), and holds the answer's class
  to it; an answer the cell does not allow must be an Exception whose condition holds in that run.
  (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable)
- **Out of reach.** Under `/tickets/{id}`, a caller who cannot open the ticket must get `404:not_found`
  whatever the cell (`ObjectChecked`, `OutOfReach`). (src: backend/internal/domain/capability/routes.go#OutOfReach)
- **Body capabilities** are checked with canary values in the body, not by status.
  (src: backend/internal/domain/capability/routes.go#BodyCaps)
- **Gates** are opened and closed per profile with `GateOpen`. (src: backend/internal/domain/capability/gates.go#GateOpen)
- **Twins** decide which tool and route answers are compared, and which differences are allowed.
  (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree)

DESIGN.md states the guard's class rules: a refused cell may answer only `401`, `403` or `404`; a
session-only cell answers a machine credential only `403 session_required`; a closed gated cell is
`403 forbidden` unless an Exception says otherwise; a cell that lets the caller through never answers
`401` or `403 forbidden`. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Adding a capability, a route or a tool

The tests below fail until each step is done. The procedure is also in
(doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)").

**A new capability (a new row).** A new row is a design change: DESIGN.md's table first.

1. Add a `Cap` string constant to `caps.go` and a row to `buildTable`, six cells, with a `Why` wherever `row` sets one and words on refusals that need them. `TestCapability_EveryConstantIsARow` and `TestCapability_TableIsTotal` fail otherwise.
2. A gate must be a settings key `admin.Policy` knows, a key `GateOpen` answers for (`settingDefault`), and be open in some profile and closed in another for that persona: `TestCapability_TableIsTotal`, `TestGateOpen_KnowsEveryGateThatIsNamed`, `TestGateOpen_EveryGatedCellHasBothStates`. A new setting may need a new `Profile` (`TestCapability_ProfilesFlipRealSettings`, `TestGateOpen_ReportsEveryFlipAProfileMakes`).
3. Some route key or tool must name it, or it must be added to the `noDoor` list with a reason: `TestCapability_NoOrphanRows`.
4. Call it from the domain rule that decides the action (`capability.Require`), not from a handler.

**A new route.**

1. Add the `routePolicy` row the failing `TestRoutePolicy_EveryMachineRouteIsListed` prints (class, key scopes, OAuth scopes, step-up). A step-up route changes `TestRoutePolicy_StepUpCounts`.
2. Add the `RouteCaps` line `TestCapability_EveryRouteHasACap` prints, door capability first. `TestCapability_RoutePolicyAndRouteCapsNameTheSameRoutes`, `TestCapability_RouteCapsAgreeWithRoutePolicy` and `TestCapability_BaseDoorsAdmitWhatTheRouterAdmits` then hold the door's cells to the router's class and roles; a door narrower than the router needs a `narrowerThanRouter` entry with a reason.
3. A route under `/tickets/{id}` must sit behind `requireTicketAccess`: `TestCapability_ObjectCheckedIsWhatTheRouterDoes`.
4. A `/guest/` route needs a door gated on guest submission and a `404` Exception for every caller: `TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404` (it also counts the ten guest routes).
5. Add the route to `docs/api/openapi.yaml`: `TestOpenAPISpec_CoversEveryRoute`, `TestOpenAPISpec_AuthMatchesRouter`.
6. Give it a body and a parameter in the parity harness, regenerate the golden, read the diff, and declare any answer that departs from its cell as an Exception traced to the code: `TestParityMatrix_REST`, `TestParityMatrix_GoldenAgreesWithCapabilityTable`, `TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing`, `TestParity_RoutePolicyAgreesWithMatrix`.

**A new MCP tool.**

1. Register it in package `mcp` with its annotations: `TestToolCaps_EveryRegisteredToolHasARowAndViceVersa`, `TestToolAnnotations`.
2. Add it to `ToolCaps` and `ToolScopes` and name it in its row's MCP column: `TestCapability_EveryRouteAndToolHasACap`, `TestToolCaps_AreRowsThatNameTheirTool` (which also pins the count of eleven), `TestCapability_TableIsTotal` (the `mcpNames` list), `TestCapability_ToolsPerPersona` (nine and eleven).
3. Its capability must not be gated for requester and above: `TestToolCaps_NoToolCapIsGatedForAnMCPPersona`.
4. Add a `Twin` naming a REST route whose door is the tool's capability and declaring each difference, the untrusted-text wrapper included: `TestTwins_NameRealRoutesAndToolsAndShareTheirDoor`, `TestTwins_EveryDifferenceSaysWhy`.
5. Regenerate and read the MCP golden: `TestParityMatrix_MCPGolden`, `TestParityTwins_ToolAndRESTTwinAgree`.

(test: backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow) (test: backend/internal/domain/capability/routes_test.go#TestCapability_NoOrphanRows) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute) (test: backend/internal/mcp/envelope_test.go#TestToolAnnotations) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden)

## Interfaces

### REST

The table has no route of its own. Every route's door capability is in the matrix above and in
`RouteCaps`; [[route-map]] lists the routes. The answers it produces on REST are `403 forbidden` (a
refused, no-such-door cell, with the cell's words or the generic sentence; a closed gate is answered by the door's own setting reader, not by the table, see rule 6) and
`403 session_required` (a session-only cell asked by a machine credential). Rules 7 and 8.

### MCP tools

The eleven tools and their capabilities and scopes are in the tools table under Rules. `tools/list`
filters by `Allowed` and by scope (rule 23). [[mcp-tools]] describes each tool.

### UI

Not applicable: the table is server data. The pages do not read it; they read `/me` and the shaped
answers.

## Configuration

The table reads no setting itself. These keys are named as gates on cells (rule 27); each door that
enforces one reads it through its own reader:
[[settings-keys#audit_mask_requester_names]], [[settings-keys#available_queue_roles]],
[[settings-keys#closed_reopen_policy]], [[settings-keys#guest_attachments_enabled]],
[[settings-keys#guest_submission_enabled]], [[settings-keys#guests_show_items]],
[[settings-keys#guests_show_types]], [[settings-keys#mcp_connections_enabled]],
[[settings-keys#mcp_enabled]], [[settings-keys#self_signup_enabled]],
[[settings-keys#staff_can_create_api_keys]], [[settings-keys#staff_can_view_follow_audit]],
[[settings-keys#staff_can_view_ticket_change_history]], [[settings-keys#users_show_items]].
The matrix's profiles also set [[settings-keys#ticket_scope_enforced]], [[settings-keys#sla_enabled]]
and [[settings-keys#open_registration_enabled]], which gate no cell. No environment variable is read.

## Events and audit

The table raises no event and writes no audit entry. Three body capabilities (`ticket.audit.diff`,
`ticket.audit.follow`, `audit.requester_names`) describe what the audit feeds carry; [[audit]] owns them.

## Security notes

- **The table runs after the root cleanup gate**: a restricted session (see [[mfa-totp]]) never reaches a cell for a route outside the gate's allow-list; the gate answers `403 mfa_cleanup_required` first.
- **A forgotten cell refuses**: `Refused` is the zero value of `Cell`, and a capability with no row is
  refused ([[adr-0014-fail-closed-defaults]]).
- **An undefined viewer kind reads the Anonymous column** (rule 1).
- **No second permission source**: a role comparison in a handler or a tool is what the table replaced
  ([[adr-0015-capability-table]]); machine scope for a REST route is only in `routePolicy`
  ([[adr-0017-route-policy-table]]).
- **Gates are enforced by the doors, not by `Require`** (rule 6). A door that forgot its setting would
  answer where the cell says it should refuse; the parity matrix, run in a profile with the gate closed
  and one with it open, is what catches that ([[adr-0016-parity-matrix-contract]]).
- **The MCP tool list is a convenience, not the check**: every tool asks again (rule 23,
  [[adr-0020-mcp-mirrors-the-person]]).
- The threat model's "persona to capability" boundary is defended here ([[threat-model]]).

## Tests that pin it

- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`: every row's shape.
- `backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow`: constants and rows are the same set.
- `backend/internal/domain/capability/capability_test.go#TestRequire_Semantics`, `#TestRequire_TheCellIsThePersonas`, `#TestRequireWith_TheGateOfTheCell`, `#TestRequireWith_EveryGateIsAsked`, `#TestAllowed`, `#TestPersonaOf`: what the functions answer.
- `backend/internal/domain/capability/capability_test.go#TestCapability_RefusalWordsOnTheCells`, `#TestCapability_CloseWordsOnEveryRefusedCell`, `#TestCapability_FieldEditWordsOnTheRequesterAndCCCells`, `#TestCapability_RowsForTheRoutesWithNone`: specific cells.
- `backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap`, `#TestCapability_NoOrphanRows`, `#TestReachOf`, `#TestCapability_ExceptionsNameRealCells`: the maps.
- `backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing`: the Exceptions against the code.
- `backend/internal/domain/capability/tools_test.go#TestToolCaps_AreRowsThatNameTheirTool`, `#TestToolCaps_NoToolCapIsGatedForAnMCPPersona`: the tools.
- `backend/internal/domain/capability/twins_test.go#TestTwins_NameRealRoutesAndToolsAndShareTheirDoor`: the twins.
- `backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap`, `#TestCapability_RouteCapsAgreeWithRoutePolicy`, `#TestCapability_BaseDoorsAdmitWhatTheRouterAdmits`, `#TestCapability_ObjectCheckedIsWhatTheRouterDoes`: the table against the real router.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`, `#TestRoutePolicy_StepUpCounts`: the route policy.
- `backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable`: the live answers against the cells.

The capability package tests and the static server tests above (`TestCapability_*`, `TestRoutePolicy_*`)
passed when run at the commit in `verified_at` without a database.

## Rebuild checklist

- [x] C1 n/a: no table in the database; the gate settings are linked
- [x] C2 every route's door capability is given by `RouteCaps` and the matrix; routes are listed in [[route-map]]
- [x] C3 the eleven tools with capability and scope
- [x] C4 the 15 gate keys linked; no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 none of its own (stated)
- [x] C7 n/a: no UI
- [x] C8 pinning tests named
- [x] C9 [[adr-0015-capability-table]], [[adr-0014-fail-closed-defaults]], [[adr-0016-parity-matrix-contract]], [[adr-0017-route-policy-table]], [[adr-0020-mcp-mirrors-the-person]]
- [x] C10 open questions flagged
- [x] C11 every cell of every row is in "The whole table"
- [x] Feature-specific (how to add a row): see "Adding a capability, a route or a tool"

## Open questions

> [!question] DESIGN.md gives `ticket.custom_fields.write` and `list.available_queue` as example capability names. Neither exists: the code's names are `fields.values.write` and `list.available`. DESIGN.md's list of row families also has no family for the bare `dashboard` row or for `audit.requester_names` (which it names separately). The code is as stated above; the owner should decide whether DESIGN.md's examples are updated.

> [!question] DESIGN.md says services read the table with `capability.Require` and that "`RequireWith` asks the gate too". At the commit in `verified_at` no code outside the package calls `RequireWith`, so no gate is read through the table at run time; each door reads its setting itself, and four Exceptions record where the reopen handler's answer differs from the gated cell because it asks `Require`. This matches DESIGN.md's wording ("gated cells pass to ... the setting reader that already decides them") but a reader could take "`RequireWith` asks the gate too" to mean it is used.

> [!question] DESIGN.md says `Why` is required "for every refusal or session-only cell of staff or administrators, every gated cell and every reachable cell with no tool". The code also requires it on every cell that carries a gate, which includes `Own`, `InScope` and `SessionOnly` cells with a gate (for example the guest cell of `ticket.read`). A stricter rule in code, not a conflict.

> [!question] The CC column (#696) is read by `PersonaOf` when `ticket.Access` answers `PartyCC`, but `capability.Require` takes no party, so the handlers' capability checks read the Requester column for a copy (rule 9). The parity matrix holds the CC column to the table, so a wrong CC cell fails the parity check, and `TestCapability_FieldEditWordsOnTheRequesterAndCCCells` names some cells. Recorded as a residual by gate G3 of the CC build (R0 section 6, item 4): the CC column is not read by `Require` in 1.3.0, and making it live would take a party argument on every call.
