---
title: Capability table
type: chapter
area: features
owner_area: security
status: stale
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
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

> [!warning] Stale: the `RouteCaps` and `routePolicy` route counts predate the new route `GET /api/v1/admin/webhooks/message-fields` (`webhooks:read`; now 220 routes, 273 keys). Change: the webhook message layouts feature (#697), branch feat/697-layout-ui. Re-check against the code before relying on it.

# Capability table

The capability table is the one statement of what each kind of caller may do. It is Go data in
`internal/domain/capability`: every capability against six personas, with the setting that may open a
cell, the MCP tool that mirrors it, the words of its refusal and the reason for any cell that needs
one. Services and doors ask it through `capability.Require`; the route and tool maps beside it say
which capabilities each REST route and each MCP tool exercises; the parity matrix holds the live
answers of every route and tool to it. There is no database storage and no editor.

**Spec:** `DESIGN.md`, section "The capability table and the parity matrix (1.3.0)". This note maps
the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `Cap`, `Persona`, `Party`, `Cell`, `Rule` and `Refusal` types; the table and how it is built; the 109
capabilities with every cell; `PersonaOf`, `Require`, `RequireWith`, `Allowed` and their callers; how a
refusal becomes a REST or MCP answer; `RouteCaps` and the route policy table; `ToolCaps` and
`ToolScopes`; the declared departures (`Exceptions`, `Quirks`, `Twins`); the profiles and gates; the CC
column and how a copy reads the table (what a copy may do on a ticket and in each guest position is in
[[copy-recipients]]); the tests that force a new capability, route or tool to be recorded.

Out: how a request's caller is built ([[viewer-layer]]); the harness, its callers, its golden files and
its guards in detail ([[parity-matrix]]); what each role is ([[personas-and-roles]]); the route list with
OpenAPI ids ([[route-map]]); the MCP tools themselves ([[mcp-tools]]).

See also [[copy-reach]] for what a copy recipient sees at each copy reach; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Capability**: one thing a caller may be able to do, named by a lower-case dotted string (`ticket.reply.internal`).
- **Persona**: a column of the table ([[glossary#Persona]]).
- **Party**: a viewer's relation to one ticket; `PartyCC` means copied on it.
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
| `Persona` | `int` | `Anonymous` 0, `Guest` 1, `Requester` 2, `CC` 3, `Staff` 4, `Admin` 5. `String()` gives `anonymous`, `guest`, `requester`, `cc`, `staff`, `admin`, and `persona(?)` for any other value. |
| `Party` | `int` | `PartyNone` 0, `PartyCC` 1: a viewer's relation to one ticket. |
| `Cell` | `int` | The seven values below; `Refused` is 0. `String()` gives `cell(?)` for any other value. |
| `Rule` | struct | `Cell`, `Gate` (one settings key or `""`), `MCP` (tool name or `""`), `Why` (reason), `Msg` (refusal words or `""`). |
| `Refusal` | struct, an `error` | `Cap`, `Err` (`ErrForbidden` or `ErrSessionRequired`), `Msg`. `Error()` is `capability <cap>: <err>`; `Unwrap()` returns `Err`. The two sentinels' texts are `forbidden` and `session required`. |
| table | `map[Cap][6]Rule`, unexported var `table = buildTable()` | One `[6]Rule` per capability, indexed by `Persona`. |

(src: backend/internal/domain/capability/capability.go#Persona) (src: backend/internal/domain/capability/capability.go#Party) (src: backend/internal/domain/capability/capability.go#Cell) (src: backend/internal/domain/capability/capability.go#Rule) (src: backend/internal/domain/capability/capability.go#Refusal) (src: backend/internal/domain/capability/capability.go#ErrForbidden) (src: backend/internal/domain/capability/table.go#table)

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
`InScope`, 79 `SessionOnly`, 46 `Gated` and 16 `NoSuchDoor`. 27 cells carry words of their own, all of
them `Refused`. 26 cells carry a gate without being `Gated`: 6 `Own` and 20 `SessionOnly`. No
`NoSuchDoor` cell carries words or a gate. The cells name 15 distinct gate keys. The CC column names
eight tools (every tool but `create_follow_up`, `assign_ticket` and `update_ticket_status`). These counts
come from a throw-away in-package test that read `table` at the commit in `verified_at`.

### How a row is written

`buildTable` writes each row as `row(tool, why, anon, guest, req, cc, staff, admin)`, where each of the
six arguments is a `cell` value made by one of these: `y` (Yes), `no` (Refused), `own`, `scope`
(InScope), `sess` (SessionOnly), `na` (NoSuchDoor), `set(key)` (Gated with gate `key`), `ownSet(key)`
and `sessSet(key)` (Own or SessionOnly that also carry a gate), and `refuse(msg)` (Refused with words).
There is no helper for an InScope cell with a gate, and no InScope cell carries one. `row` then, for
each persona: copies the cell, gate and words; sets `MCP` to the row's tool when the persona is
`Requester` or above and the cell is reachable (`Yes`, `Own`, `InScope`, `SessionOnly`, `Gated`); and
sets `Why` to the row's reason when the cell is `Gated`, carries a gate, is `Refused` or `SessionOnly`
for `Staff` or `Admin`, or is reachable for `Requester` or above with no tool.
(src: backend/internal/domain/capability/table.go#row) (src: backend/internal/domain/capability/table.go#buildTable)

`buildTable` names the 15 gate keys as constants, and six refusal sentences as constants: "only admins
can close tickets", "only staff can edit custom fields", "only staff can post internal notes", "only
staff can file a ticket for someone else", "only staff can reclassify tickets", and the generic "you do
not have permission to perform this action" (written on the requester, guest and CC cells of
`ticket.assign` and `ticket.status`). Four more sentences are written inline on their cells: "users
cannot directly reopen tickets" (`ticket.reopen_closed`, requester and CC), "copy recipients cannot add
others" (`ticket.ccs.add`, CC), "can_reply is set by staff only" (`ticket.ccs.grant_reply`, requester
and CC) and "relation applies to requesters only" (`list.relation`, staff and admin).
(src: backend/internal/domain/capability/table.go#buildTable)

The read-only accessors are `Lookup(c, p)` (false for an unknown capability or persona), `Caps()` (sorted),
`Rows()` (a copy) and `Allowed(v, c)`. Nothing outside the package can write the table.
(src: backend/internal/domain/capability/capability.go#Lookup) (src: backend/internal/domain/capability/capability.go#Caps) (src: backend/internal/domain/capability/capability.go#Rows) (test: backend/internal/domain/capability/capability_test.go#TestCapability_AccessorsAreReadOnly)

## Rules

### Reading the table

1. `PersonaOf(v, party)` maps viewer kind `Guest` to `Guest`; `Requester` to `Requester`, or `CC` when `party` is `PartyCC`; `Staff` to `Staff`, or `CC` when `party` is `PartyCC`; `Admin` to `Admin` whatever the party; and every other kind, the zero viewer included, to `Anonymous`. A guest stays `Guest` whatever the party. (src: backend/internal/domain/capability/capability.go#PersonaOf) (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
2. `RequireWith(v, c, open)` refuses a capability that has no row with `Refusal{ErrForbidden}` and no words; otherwise it reads the cell of `PersonaOf(v, PartyNone)`. (src: backend/internal/domain/capability/capability.go#RequireWith) (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
3. When `open` is not nil and the cell has a gate, `RequireWith` calls `open(gate)` first; false refuses with `ErrForbidden` and the cell's words, before the cell's own answer, so a machine credential is not told to "use a session" for something the persona may not do at all. (src: backend/internal/domain/capability/capability.go#RequireWith) (test: backend/internal/domain/capability/capability_test.go#TestRequireWith_TheGateOfTheCell) (test: backend/internal/domain/capability/capability_test.go#TestRequireWith_EveryGateIsAsked)
4. Then `Yes`, `Own`, `InScope` and `Gated` pass (`nil`); `SessionOnly` passes a session and refuses a machine credential with `ErrSessionRequired` and the cell's words; `Refused`, `NoSuchDoor` and any other value refuse with `ErrForbidden` and the cell's words. (src: backend/internal/domain/capability/capability.go#RequireWith) (test: backend/internal/domain/capability/capability_test.go#TestRequire_TheCellIsThePersonas)
5. `Require(v, c)` is `RequireWith(v, c, nil)`: it never reads a gate. `Allowed(v, c)` is `Require(v, c) == nil`. (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/capability/capability.go#Allowed) (test: backend/internal/domain/capability/capability_test.go#TestAllowed)
6. Outside the package, production code calls `capability.Require` 25 times in 9 files and `capability.Allowed` twice; nothing outside the package calls `RequireWith`. A gate is therefore enforced by each door's own setting reader, not by the table; the parity matrix checks that the two agree. The 25 `Require` calls are: `ticket/create_rules.go` (3: `TicketCreate`, `TicketCreateCC`, `TicketCreateOnBehalf`), `ticket/reply_rules.go` (2: `TicketReplyPublic`, `TicketReplyInternal`), `ticket/service.go` (6: `TicketPriority`, `TicketReclassify`, `TicketAssign`, and `TicketLinksWrite` three times), `ticket/statuses_with_counts.go` (1: `StatusesCounts`), `customfield/viewer_rules.go` (1: `FieldsValuesWrite`), `server/doors.go` (1: `TicketFollowUp`), `server/handler_attachments.go` (2: `TicketAttachmentsRead`), `server/handler_tickets.go` (2: `TicketReopenClosed`, `TicketClose`), `mcp/server.go` (7: `TicketAttachmentsRead` twice, `TicketReplyInternal`, `TicketAssign` twice, `TicketStatus` twice). The two `Allowed` calls are `ShapeReply` (`TicketReplySilent`) and the MCP tool filter. Because the reopen handler asks `Require`, four Exceptions record where its answer departs from the gated cell (rule 24). (src: backend/internal/domain/ticket/create_rules.go#ShapeCreate) (src: backend/internal/domain/ticket/reply_rules.go#ShapeReply) (src: backend/internal/mcp/envelope.go#Server.toolFilter) (src: backend/internal/domain/capability/exceptions.go#Exceptions)
7. On REST, `handleError` answers `ErrSessionRequired` with `403 session_required` and the cell's words, else "this action requires a signed-in session, not an API key or OAuth client"; and `ErrForbidden` with `403 forbidden` and the cell's words, else "you do not have permission to perform this action". `ErrSessionRequired` is tested first. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/middleware/auth.go#SessionRequiredMessage)
8. On MCP, `storeErr` answers either refusal as a tool error result whose text is the cell's words, else the same two sentences. (src: backend/internal/mcp/server.go#storeErr)
9. A copy reads the **Requester** column at its doors. `ticket.Service.Access` sets `Persona: capability.CC, Party: capability.PartyCC` itself for a signed-in requester, or a staff member out of scope, who holds a live copy row on the ticket while copies are on; it does not call `PersonaOf` with `PartyCC`, and no production code does. `requireTicketAccess` and the MCP ticket lookup (`resolveTicket`) then replace the viewer with `CopyViewer` (kind `Requester`, no staff scope, the copy row attached), so a door's `Require(v, c)` reads `PersonaOf(v, PartyNone)` = `Requester`. The CC column differs from the Requester column in 4 rows (of 109): `ticket.attach` and `ticket.reply.public` are `Yes` for CC where the requester's are `Own`; `ticket.follow_up` is `Refused` for CC where the requester's is `Own`; `ticket.ccs.add` is `Refused` with "copy recipients cannot add others" for CC where the requester's is `SessionOnly` gated on `ticket_cc_enabled`. The two narrower cells are enforced by the doors themselves: `CreateFollowUp` asks `ticket.CanView` after `Require`, which a copy does not pass, and `handleAddCCs` refuses a viewer with a copy row `403 forbidden` "copy recipients cannot add others". On the `ticket.*` and `fields.values.*` rows the CC column must equal the requester's or be narrower, except the three differences a test declares by name (`ticket.follow_up`, `ticket.attach`, `ticket.reply.public`); on ten rows a test names, the two columns are equal. (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/mcp/server.go#Server.resolveTicket) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs) (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCEqualsRequesterOffTicket) (spec: DESIGN.md, section "Ticket CC recipients")
10. Three rows have no route key and no `ToolCaps` entry, each listed with a reason in the test's `noDoor` list: `mcp.use` ("served by /mcp, which is not under /api/v1: the switch is mcp_enabled"), `mcp.tools.list` ("the MCP tools/list answer: counted by the tool filter, not a route") and `list.relation` ("the picker's relation= variant: WP-12 adds its route"). The `relation` filter of `GET /tickets` is parsed and refused by the list filter's own rule (`relation applies to requesters only` for staff), not through the table. The test fails when one of the three gains a user or another row loses its last one. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (test: backend/internal/domain/capability/routes_test.go#TestCapability_NoOrphanRows)

### What a row must hold

11. Every capability has exactly six rules; every cell is one of the seven values; only `Gated`, `Own`, `InScope` and `SessionOnly` cells may carry a gate, and a `Gated` cell must; every gate is a settings key `admin.Policy` knows; a tool is named only on a reachable cell of `Requester` or above and only from the list of eleven tools plus `all` and `tools/list`; `Why` is present on every cell `row` sets it on (see "How a row is written"), the cells that carry a gate included; words (`Msg`) appear only on `Refused` or `SessionOnly` cells; the `Anonymous` column has no `Own`, `InScope` or `SessionOnly` cell. (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal)
12. Every string constant in `caps.go` is a row and every row is a constant; every constant value in `caps.go` is a string literal. (test: backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow)
13. Nine tools are named on the requester column and eleven on the staff column; the admin column names the same tools as staff; `assign_ticket` and `update_ticket_status` are not on the requester column. (test: backend/internal/domain/capability/capability_test.go#TestCapability_ToolsPerPersona) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
14. Every gate a cell carries is one `GateOpen` answers for, and some run (the base or a profile) has it open and some has it closed for that cell's persona. (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_KnowsEveryGateThatIsNamed) (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_EveryGatedCellHasBothStates)

### Routes

15. `RouteCaps` maps a key, `"METHOD /path"` or `"METHOD /path#variant"`, to its capabilities. It has 271 keys: 218 routes and 53 variants (counted from `routes.go` at the commit in `verified_at`; the copy routes are among them). The first capability of a key is its door (`Door`); the rest are body capabilities (`BodyCaps`), read from the answer's body by the matrix, and for that key they never decide whether the call is let through. Nine capabilities are body capabilities only (the rows marked "Body:" in the table); the fourteen base keys that carry a body capability are listed in [[route-map]]. A test (`neverADoor`) holds seven of them to never being a door; `audit.requester_names` and `ticket.ccs.account_state` are not in its list. Seven others are a door on one key and a body capability on another: `fields.values.at_create`, `list.paging`, `ticket.create.item`, `ticket.create.priority`, `ticket.create.type`, `ticket.reply.internal` and `ticket.resolve`. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/routes.go#Door) (src: backend/internal/domain/capability/routes.go#BodyCaps) (test: backend/internal/domain/capability/doors_test.go#TestRouteCaps_NoBodyCapIsADoor) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
16. A variant's reach is its own door's reach AND its route's, kind by kind, so a variant is never reachable by a caller its route refuses. `ReachOf` reports four booleans: a caller with no credential (read as the persona `AnonymousAs` names: `Guest` for `POST /api/v1/guest/tickets` and `GET /api/v1/guest/fields`, else `Anonymous`), a guest, a session (true when the requester, staff or admin cell is `Yes`, `Own`, `InScope`, `Gated` or `SessionOnly`), and a machine credential (true when one of those three cells is `Yes`, `Own`, `InScope` or `Gated`). The CC column is not read. A no-credential or guest caller is let in by `Yes`, `Own`, `InScope` or `Gated`. (src: backend/internal/domain/capability/routes.go#ReachOf) (src: backend/internal/domain/capability/routes.go#AnonymousAs) (test: backend/internal/domain/capability/routes_test.go#TestReachOf)
17. `ObjectChecked(key)` is true for every key under `/api/v1/tickets/{id}`, and `OutOfReach(key)` is then `404:not_found`: whatever the cell says, a caller who cannot open the ticket gets `404`. A test holds this to the routes the router puts behind `requireTicketAccess`, both ways. (src: backend/internal/domain/capability/routes.go#ObjectChecked) (src: backend/internal/domain/capability/routes.go#OutOfReach) (test: backend/internal/domain/capability/doors_test.go#TestObjectChecked_IsThePathUnderATicket) (test: backend/internal/server/capability_routes_test.go#TestCapability_ObjectCheckedIsWhatTheRouterDoes)
18. Every route the router serves has a `RouteCaps` entry and every entry's route is served; `RouteCaps` and `routePolicy` name the same 218 routes. (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap) (test: backend/internal/server/capability_routes_test.go#TestCapability_RoutePolicyAndRouteCapsNameTheSameRoutes)
19. What the table says a route's door admits is what the router admits: a `public` route's door lets a caller with no credential in, a `guest` route's lets a guest in, a `session` route's door (and each of its variants) does not reach a machine credential, a `machine` route's does; and the roles a base door's cells admit equal the roles the router's own check admits, except four routes whose door is declared narrower than the router in `narrowerThanRouter` (`POST /tickets/{id}/close`, `POST /tickets/{id}/reopen`, `POST /tickets/{id}/resolve`, `PUT /tickets/{id}/custom-fields`). (test: backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy) (test: backend/internal/server/capability_routes_test.go#TestCapability_BaseDoorsAdmitWhatTheRouterAdmits)
20. Machine scope is not in the table. `routePolicy` (a `_test.go` file in `internal/server`) gives each of the 218 routes a class and a step-up mark: 28 `public`, 7 `guest`, 77 `session`, 106 `machine`; 21 routes `always` ask for a fresh proof and 3 are `conditional` (`PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}`, `PATCH /api/v1/admin/webhooks/{id}`). A `machine` row names the scopes an API key needs and, separately, an OAuth client's; 69 of the 106 `machine` rows give no OAuth scopes (`oauthScopes` nil, the client's role refused). These counts, and the `RouteCaps` counts in rule 15, come from a throw-away in-package test run at the commit in `verified_at`; a test pins the step-up counts (21 and 3). (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
21. The seven `guest` routes are `GET /api/v1/guest/ticket`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, `GET /api/v1/guest/ccs`, `POST /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/{ccId}`. The three `public` `/guest` routes are `POST /guest/tickets`, `GET /guest/fields` and `POST /guest/resend`. Each of the ten has a door whose guest cell carries `guest_submission_enabled` as its gate (`guest_attachments_enabled` for the upload), and an Exception answers `404:not_found` for every caller while that gate is closed. The three copy routes have a second such Exception for `ticket_cc_enabled` closed, and the copy-link rules of `ccLinkMayReach` (the guest position) add the Exceptions that name "the link is a copy's". (src: backend/internal/server/route_policy_test.go#routePolicy) (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/server/handler_guest_position.go#ccLinkMayReach) (test: backend/internal/domain/capability/doors_test.go#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404)

### Tools

22. `ToolCaps` gives each of the eleven MCP tools one capability and `ToolScopes` one machine scope. The tool's capability row names the tool in its MCP column; the registered tools, `ToolCaps` and `ToolScopes` name the same eleven. (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/tools.go#ToolScopes) (test: backend/internal/domain/capability/tools_test.go#TestToolCaps_AreRowsThatNameTheirTool) (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa)
23. `tools/list` shows a caller the tools whose capability `Allowed` admits and, for a machine credential, whose scope it holds; a viewer that is not a requester, staff or admin is shown none. A call to a tool not listed is still refused by the tool's own check. Because `Allowed` reads no gate, no tool's capability may be gated (or carry a gate) for `Requester`, `CC`, `Staff` or `Admin`; a test fails the day one is. (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/domain/capability/tools_test.go#TestToolCaps_NoToolCapIsGatedForAnMCPPersona) (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused)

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

24. `Exceptions` holds 94 entries. Each names a route key, the capability whose cell the answer departs from, a persona (or `EveryPersona`, -1), whether it holds only for a machine credential, a condition (gate states for the run, and an object state in words), the class the door may additionally answer, and why. An Exception adds one permitted class; it never replaces the cell's own answer. An Exception about one persona holds for no other, and it holds in a run only when every gate state it names reads that way by `GateOpen` for that persona. (src: backend/internal/domain/capability/exceptions.go#Exception) (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/exceptions.go#Exception.Holds) (test: backend/internal/domain/capability/routes_test.go#TestException_HoldsOnlyWhereItsConditionIs)
25. Every Exception is traced to a file and a name in the code, and every traced departure is an Exception; every Exception names a key that exercises its capability, a real persona, the golden's class spelling and a reason, and is declared once; in the matrix no row may depart from its cell without an Exception, and every Exception must be needed by some row except the seven listed in `parityUnexercised` with a reason (four on the CC column of routes that are not a ticket's, where a copy is read as a requester, and three step-up Exceptions of the requester, CC and staff sessions, since the matrix's only stale session is the administrator's). (test: backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing) (test: backend/internal/domain/capability/routes_test.go#TestCapability_ExceptionsNameRealCells) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable)
26. `Quirks` holds one body difference: every caller of `GET /api/v1/guest/fields` is answered as the guest form's viewer. `Twins` holds eleven pairs, one per tool, each naming the REST route keys the tool is compared with, at least one of which has the tool's capability as its door, and declaring each way the answers differ, the untrusted-text wrapper on every one. (src: backend/internal/domain/capability/exceptions.go#Quirks) (src: backend/internal/domain/capability/twins.go#Twins) (test: backend/internal/domain/capability/departures_test.go#TestQuirks_AreTracedToTheCode) (test: backend/internal/domain/capability/twins_test.go#TestTwins_NameRealRoutesAndToolsAndShareTheirDoor) (test: backend/internal/domain/capability/twins_test.go#TestTwins_EveryDifferenceSaysWhy)

The 94 Exceptions by the class they permit (from a count over `Exceptions` at the commit in `verified_at`):

| Class | Count | What they are |
|---|---|---|
| `404:not_found` | 36 | 14 keys of the seven guest-form and guest-link routes (the routes and their variants) while their gate (`guest_submission_enabled`, or `guest_attachments_enabled` for the uploads) is closed, for every caller; the four copy keys under `/guest/ccs` (with `#other`) while `guest_submission_enabled` is closed and again while `ticket_cc_enabled` is closed (8); a copy's link that adds or follows up, and a guest link that removes a row it may not; a copy's link on `/guest/ticket`, `/guest/replies` (and `#expired`) and `/guest/attachments` (and `#expired`) while copies are off, and on the uploads while `ticket_cc_attachments_enabled` is off; a signed-in copy's upload (three keys) while `ticket_cc_attachments_enabled` is off; a machine credential deleting another person's key. |
| `2xx` | 17 | A requester's `priority`, `item_id` (with `users_show_items` off) and silent reply, and a copy's silent reply, answered with a warning; the guest form's `priority`, `type_id`, `item_id` and a guest reply's `internal`, accepted and ignored; `scope=assigned_to_me` from a requester or CC, read as their own list; the catalogue's empty answer for a level not shown (6); a copy's link replying in the third guest position. |
| `401` | 6 | The three catalogue routes for anonymous and guest callers while guest submission is off. |
| `403:session_required` | 6 | A key or OAuth client on `POST /connect/request` and `/connect/deny` (requester, staff, admin) while connections are on. |
| `403:signup_disabled` | 6 | `POST /auth/signup` while signup is off, every persona. |
| `400:bad_request` | 5 | `POST /tickets#phone` from a staff or admin machine credential; a requester sending `can_reply` on `POST /tickets/{id}/ccs`; a requester or copy sending `cc_can_reply` on `POST /tickets` while copies are on. |
| `403:forbidden` | 5 | A scoped staff member listing a group they are not in; a requester or copy removing another copy row; a requester adding copies, or filing with copies, while the guest position is Off. |
| `403:reauth_required` | 4 | `POST /connect/approve` from a stale session while connections are off (requester, CC, staff, admin). |
| `404:unavailable` | 3 | The three consent routes while connections are off. |
| `409:ticket_closed` | 2 | `POST /tickets/{id}/reopen` by staff or admin while the reopen policy does not admit them (the handler asks `Require`, not `RequireWith`). |
| `409:ticket_not_closed` | 2 | The same route on a ticket that is not Closed. |
| `403:api_keys_not_allowed` | 1 | A staff member creating a key while `staff_can_create_api_keys` is off. |
| `409:reopen_window_closed` | 1 | A copy's link replying past the reopen window in the third guest position. |

(src: backend/internal/domain/capability/exceptions.go#Exceptions)

### Gates and profiles

27. Cells name 15 distinct gate keys: `audit_mask_requester_names`, `available_queue_roles`, `closed_reopen_policy`, `guest_attachments_enabled`, `guest_submission_enabled`, `guests_show_items`, `guests_show_types`, `mcp_connections_enabled`, `mcp_enabled`, `self_signup_enabled`, `staff_can_create_api_keys`, `staff_can_view_follow_audit`, `staff_can_view_ticket_change_history`, `ticket_cc_enabled`, `users_show_items`. (src: backend/internal/domain/capability/table.go#buildTable)
28. `GateOpen(profile, gate, persona)` answers for 20 keys (`settingDefault`: the 15 gates of rule 27 plus `ticket_scope_enforced`, `sla_enabled`, `open_registration_enabled`, `guest_cc_enabled` and `ticket_cc_attachments_enabled`) from the profile's settings and the shipped defaults. It reads effective values: `guests_show_types` and `guest_attachments_enabled` are open only while `guest_submission_enabled` is, and `guests_show_items` only while both `guest_submission_enabled` and `guests_show_types` are; `closed_reopen_policy` `staff_admin` opens staff and admin, `admin` opens admin, `off` opens nobody; `available_queue_roles` always opens admin and opens staff when it lists `staff`; `closed_reopen_policy` and `available_queue_roles` are closed for every persona but staff and admin; `audit_mask_requester_names` is not a boolean: it is open when its stored value is not `"everywhere"`, so the `audit_mask_admin_log` and `audit_mask_ticket_log` profiles open it; `mcp_enabled` is open by default. An unknown profile or gate is closed. (src: backend/internal/domain/capability/gates.go#GateOpen) (src: backend/internal/domain/capability/gates.go#settingDefault) (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_Answers) (test: backend/internal/domain/capability/gates_test.go#TestCapability_TheAuditMaskIsOpenWhereARequesterIsNamed)
29. `Profiles` holds 21 settings profiles the matrix runs besides the base: `scope_on`, `available_staff`, `guests_on`, `guests_attach`, `guests_types_items`, `users_items`, `mcp_off`, `sla_on`, `reopen_staff`, `reopen_admin`, `history_on`, `follow_audit_on`, `staff_keys_on`, `audit_mask_admin_log`, `audit_mask_ticket_log`, `cc_on`, `cc_guest_only`, `cc_uploads_off`, `cc_scope_on`, `connections_on`, `signup_on`. Each sets only settings `admin.Policy` knows, in the JSON `PATCH /admin/settings` takes. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches) (test: backend/internal/domain/capability/routes_test.go#TestCapability_ProfilesFlipRealSettings)

## Edge cases

1. A capability that is not in the table, asked by an administrator: refused, `ErrForbidden`, no words. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
2. The zero viewer asks `ticket.read`: refused (Anonymous cell). (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
3. A staff API key asks `ticket.follow` (session only): `ErrSessionRequired`; the same staff member's session: allowed. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
4. A requester's machine credential asks `account.api_keys.create`: `ErrForbidden`, not `ErrSessionRequired`, because the cell is refused. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
5. A staff machine credential asks `account.api_keys.create` through `RequireWith` with `staff_can_create_api_keys` off: `ErrForbidden` before the session-only answer; with it on: `ErrSessionRequired`. (test: backend/internal/domain/capability/capability_test.go#TestRequireWith_TheGateOfTheCell)
6. A requester asks `ticket.close`: refused with "only admins can close tickets"; staff and CC cells carry the same words. (test: backend/internal/domain/capability/capability_test.go#TestCapability_CloseWordsOnEveryRefusedCell)
7. `PersonaOf` with `PartyCC`: a requester or a staff member gives `CC`; an administrator stays `Admin`; a guest stays `Guest`. (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)
8. A staff member out of scope who holds a copy row reaches the ticket as the CC persona; the same staff member with copies off, or with no copy row, is out of reach; a requester copied on a staff-granted row gets the reply tier, not notes. (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table)
9. A copy from `Rows()` is changed: the table is unchanged. (test: backend/internal/domain/capability/capability_test.go#TestCapability_AccessorsAreReadOnly)
10. A tool hidden from `tools/list` is called anyway: refused by the tool. (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused)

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

Generated from `table` at the commit in `verified_at` by a throw-away in-package test, and checked
against the cell counts above. Cell notation: `Y` allowed, `N` refused, `N*` refused with words of its
own, `own`, `scope` (in scope), `sess` (session only), `G` (gated), `n/a` (no such door); a backquoted
key after `G`, `own` or `sess` is the cell's gate. The MCP tool column is the tool the row names for its
reachable cells of requester and above (`all` and `tools/list` are the two pseudo-tools); "none" means
no tool. The Meaning column is written by hand from the routes that name the capability.

| Capability | Meaning | Anon | Guest | Req | CC | Staff | Admin | MCP tool |
|---|---|---|---|---|---|---|---|---|
| `account.api_keys.create` | Create one's own API key (`POST /me/api-keys`). | N | N | N | N | sess `staff_can_create_api_keys` | sess | none |
| `account.api_keys.list_revoke` | List and revoke one's own API keys. | N | N | sess | sess | sess | sess | none |
| `account.api_keys.scopes` | Read the scopes one may put on a key. | N | N | N | N | sess | sess | none |
| `account.appearance` | Set one's own theme (`PATCH /me/appearance`). | N | N | sess | sess | sess | sess | none |
| `account.cc_link` | Convert an old copy link to one's account (`POST /me/cc-link`). | N | N | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | none |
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
| `admin.other.session` | Administration with no machine door: email templates, custom-field order, usage and assignments, group member and scope writes, plugin upload, a user's passkey list. | N | N | N | N | N | sess | none |
| `admin.settings.read` | Read settings, the icon, the settings policy, security warnings, statuses (admin view) and the post-upgrade state. | N | N | N | N | N | Y | none |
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
| `fields.form` | List the custom fields a form offers. | N | G `guest_submission_enabled` | Y | Y | Y | Y | `list_ticket_fields` |
| `fields.values.at_create` | Set custom field values when filing. | n/a | Y | Y | Y | Y | Y | `create_ticket` |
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
| `list.relation` | Filter one's list by relation to the ticket (`relation=`). No route key names it yet. | N | N | sess | sess | N* | N* | none |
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
| `ticket.ccs.account_state` | Body: a copy's account state in `GET /tickets/{id}/ccs`. | N | N | N | N | sess | sess | none |
| `ticket.ccs.add` | Add copies (`POST /tickets/{id}/ccs`, `POST /guest/ccs`). | N | own `guest_submission_enabled` | sess `ticket_cc_enabled` | N* | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | none |
| `ticket.ccs.grant_reply` | Set the "Can reply" box of a copy (`can_reply`, `cc_can_reply`). | N | n/a | N* | N* | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | none |
| `ticket.ccs.read` | List a ticket's copies (`GET /tickets/{id}/ccs`, `GET /guest/ccs`). | N | own `guest_submission_enabled` | own `ticket_cc_enabled` | own `ticket_cc_enabled` | scope | Y | none |
| `ticket.ccs.remove` | Remove a copy (`DELETE /tickets/{id}/ccs/{ccId}`, `DELETE /guest/ccs/{ccId}`). | N | own `guest_submission_enabled` | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | sess | sess | none |
| `ticket.close` | Close a ticket by hand. | N | N | N* | N* | N* | Y | `update_ticket_status` |
| `ticket.create` | File a ticket. | n/a | G `guest_submission_enabled` | Y | Y | Y | Y | `create_ticket` |
| `ticket.create.cc` | Name copies when filing (`POST /tickets` with copies). | n/a | N | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | sess `ticket_cc_enabled` | none |
| `ticket.create.item` | Choose an item when filing. | n/a | G `guests_show_items` | G `users_show_items` | G `users_show_items` | Y | Y | `create_ticket` |
| `ticket.create.on_behalf` | File for someone else (`reporter_user_id` or `reporter_email`). | n/a | N* | N* | N* | Y | Y | `create_ticket` |
| `ticket.create.phone` | Record `source_channel: phone` when filing for someone. | n/a | N | N | N | sess | sess | none |
| `ticket.create.priority` | Choose a priority when filing. | n/a | N | N | N | Y | Y | `create_ticket` |
| `ticket.create.type` | Choose a type when filing. | n/a | G `guests_show_types` | Y | Y | Y | Y | `create_ticket` |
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
| `ticket.reopen_closed` | Reopen a Closed ticket by force. | N | N | N* | N* | G `closed_reopen_policy` | G `closed_reopen_policy` | `update_ticket_status` |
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
session-only cell answers a machine credential only `403 session_required`; an out-of-scope ticket
answers only `404`; a closed gated cell is `403 forbidden` unless an Exception declares otherwise and
holds in that run; a cell that lets the caller through never answers `401` or `403 forbidden`.
(spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Adding a capability, a route or a tool

The tests below fail until each step is done. The procedure is also in
(doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)").

**A new capability (a new row).** A new row is a design change: DESIGN.md's table first.

1. Add a `Cap` string constant to `caps.go` and a row to `buildTable`, six cells, with a `Why` wherever `row` sets one and words on refusals that need them. `TestCapability_EveryConstantIsARow` and `TestCapability_TableIsTotal` fail otherwise.
2. A gate must be a settings key `admin.Policy` knows, a key `GateOpen` answers for (`settingDefault`), and be open in some run and closed in another for that persona: `TestCapability_TableIsTotal`, `TestGateOpen_KnowsEveryGateThatIsNamed`, `TestGateOpen_EveryGatedCellHasBothStates`. A new setting may need a new `Profile` (`TestCapability_ProfilesFlipRealSettings`, `TestGateOpen_ReportsEveryFlipAProfileMakes`).
3. Some route key or tool must name it, or it must be added to the `noDoor` list with a reason: `TestCapability_NoOrphanRows`.
4. Call it from the domain rule that decides the action (`capability.Require`), not from a handler.

**A new route.**

1. Add the `routePolicy` row the failing `TestRoutePolicy_EveryMachineRouteIsListed` prints (class, key scopes, OAuth scopes, step-up). A step-up route changes `TestRoutePolicy_StepUpCounts`.
2. Add the `RouteCaps` line `TestCapability_EveryRouteHasACap` prints, door capability first. `TestCapability_RoutePolicyAndRouteCapsNameTheSameRoutes`, `TestCapability_RouteCapsAgreeWithRoutePolicy` and `TestCapability_BaseDoorsAdmitWhatTheRouterAdmits` then hold the door's cells to the router's class and roles; a door narrower than the router needs a `narrowerThanRouter` entry with a reason.
3. A route under `/tickets/{id}` must sit behind `requireTicketAccess`: `TestCapability_ObjectCheckedIsWhatTheRouterDoes`.
4. A `/guest/` route needs a door whose guest cell is gated on guest submission (or guest attachments) and a `404` Exception for every caller: `TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404` (it also counts the ten guest routes).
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

The table has no route of its own. Every route's door capability is in the table above and in
`RouteCaps`; [[route-map]] lists the routes. The answers it produces on REST are `403 forbidden` (a
refused or no-such-door cell, with the cell's words or the generic sentence; a closed gate is answered
by the door's own setting reader, not by the table, see rule 6) and `403 session_required` (a
session-only cell asked by a machine credential). Rules 7 and 8.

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
[[settings-keys#staff_can_view_ticket_change_history]], [[settings-keys#users_show_items]], and
`ticket_cc_enabled` (in the copy-recipient keys of [[settings-keys]]; see [[copy-recipients]]).
The matrix's profiles also set [[settings-keys#ticket_scope_enforced]], [[settings-keys#sla_enabled]],
[[settings-keys#open_registration_enabled]], `guest_cc_enabled` and `ticket_cc_attachments_enabled`,
which gate no cell; the last two appear in Exception conditions. No environment variable is read.

## Events and audit

The table raises no event and writes no audit entry. Three body capabilities (`ticket.audit.diff`,
`ticket.audit.follow`, `audit.requester_names`) describe what the audit feeds carry; [[audit]] owns them.

## Security notes

- **The doors sit behind the cleanup gate**: `CleanupOnlyGate` is mounted after the authenticators on
  the `/api/v1` chain and on the MCP chain, so a restricted session (see [[mfa-totp]]) is answered
  `403 mfa_cleanup_required` on every `/api/v1` route and MCP request outside the gate's allow-list
  before any door there asks the table.
  (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP)
- **A forgotten cell refuses**: `Refused` is the zero value of `Cell`, and a capability with no row is
  refused ([[adr-0014-fail-closed-defaults]]).
- **An undefined viewer kind reads the Anonymous column** (rule 1).
- **No second permission source**: a role comparison in a handler or a tool is what the table replaced
  ([[adr-0015-capability-table]]); machine scope for a REST route is only in `routePolicy`
  ([[adr-0017-route-policy-table]]).
- **Gates are enforced by the doors, not by `Require`** (rule 6). A door that forgot its setting would
  answer where the cell says it should refuse; the parity matrix, run in a profile with the gate closed
  and one with it open, is what catches that ([[adr-0016-parity-matrix-contract]]).
- **A copy is checked against the Requester column** (rule 9). The two cells where the CC column is
  narrower are enforced by the doors' own checks.
- **The MCP tool list is a convenience, not the check**: every tool asks again (rule 23,
  [[adr-0020-mcp-mirrors-the-person]]).
- The threat model's "persona to capability" boundary is defended here ([[threat-model]]).

## Tests that pin it

- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`: every row's shape.
- `backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow`: constants and rows are the same set.
- `backend/internal/domain/capability/capability_test.go#TestRequire_Semantics`, `#TestRequire_TheCellIsThePersonas`, `#TestRequireWith_TheGateOfTheCell`, `#TestRequireWith_EveryGateIsAsked`, `#TestAllowed`, `#TestPersonaOf`: what the functions answer.
- `backend/internal/domain/capability/capability_test.go#TestCapability_RefusalWordsOnTheCells`, `#TestCapability_CloseWordsOnEveryRefusedCell`, `#TestCapability_FieldEditWordsOnTheRequesterAndCCCells`, `#TestCapability_RowsForTheRoutesWithNone`: specific cells.
- `backend/internal/domain/capability/capability_test.go#TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower`, `#TestCapability_CCEqualsRequesterOffTicket`, and `backend/internal/domain/ticket/access_test.go#TestAccess_Table`: the CC column and who reads it.
- `backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap`, `#TestCapability_NoOrphanRows`, `#TestReachOf`, `#TestCapability_ExceptionsNameRealCells`: the maps.
- `backend/internal/domain/capability/doors_test.go#TestRouteCaps_NoBodyCapIsADoor`, `#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404`, `#TestObjectChecked_IsThePathUnderATicket`: doors and the guest routes.
- `backend/internal/domain/capability/gates_test.go#TestGateOpen_Answers`, `#TestProfiles_CopyProfilesOpenTheirSwitches`: gates and profiles.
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
- [x] C2 every route's door capability is given by `RouteCaps` and the table; routes are listed in [[route-map]]
- [x] C3 the eleven tools with capability and scope
- [x] C4 the 15 gate keys named and linked; no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 none of its own (stated)
- [x] C7 n/a: no UI
- [x] C8 pinning tests named
- [x] C9 [[adr-0015-capability-table]], [[adr-0014-fail-closed-defaults]], [[adr-0016-parity-matrix-contract]], [[adr-0017-route-policy-table]], [[adr-0020-mcp-mirrors-the-person]]
- [x] C10 open questions written as callouts
- [x] C11 every cell of every row is in "The whole table"
- [x] Feature-specific (how to add a row): see "Adding a capability, a route or a tool"

## Open questions

> [!question] DESIGN.md says: "`internal/domain/capability` holds persona × capability as Go data: 109 capabilities (`ticket.links.read`, `ticket.custom_fields.write`, `ticket.create.item`, `catalogue.items`, `people.staff_list`, `list.available_queue`, `auth.sign_up`, …) and six personas (anonymous, guest, requester, CC (#696), staff, administrator)." The code has no capability named `ticket.custom_fields.write` or `list.available_queue`; `caps.go` declares `fields.values.write` and `list.available`. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (src: backend/internal/domain/capability/caps.go#FieldsValuesWrite) (src: backend/internal/domain/capability/caps.go#ListAvailable)

> [!question] DESIGN.md says: "`ticket.*` (read, reply, create and its parts, attach, assign, status, priority, reclassify, links, followers, audit and its two gated bodies, custom fields, reopen, follow-up), `list.*` (queues, filters, paging, the default scope), `catalogue.*`, `fields.*`, `people.*`, `statuses.*`, `account.*`, `auth.*` (sign-in, sign-up, second factor, OAuth token), `admin.*`, `groups.*`, `me.*`, `reports.*`, `tags.*`, `public.site`, `setup.*`, `guest.resend`, `mcp.*` and `text.*`." The code has a row named `dashboard`, which is in no family that list names. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (src: backend/internal/domain/capability/caps.go#Dashboard)

> [!question] DESIGN.md says: "**Where an answer is allowed to differ from its cell.** `Exceptions` (63) declare each departure with its reason and the condition it holds in: a refusal cell whose door answers `2xx` with a warning (a requester's `priority`, `item_id` and silent reply); a gated cell whose door answers `409` (reopening with the policy closed for the caller); an input refusal where the cell says yes (`POST /tickets` as phone from a machine credential is `400`); the guest routes' `404` while submission is off; the catalogue's `401` while it is not public; a machine credential deleting a key that is another person's, which is `404`." The code's `Exceptions` holds 94 entries (rule 24). (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (src: backend/internal/domain/capability/exceptions.go#Exceptions)

> [!question] DESIGN.md says, among the residuals of the copy feature: "`capability.Require` checks a copy against the Requester column of the capability table, not its CC column. The CC column is enforced by the parity check. Safe today, because the one cell where a CC is narrower (follow-up) is also blocked by the door's `CanView`;" The code's CC column is narrower than the Requester column in two rows, `ticket.follow_up` and `ticket.ccs.add`; the second is refused by `handleAddCCs` for a viewer with a copy row (rule 9). (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)") (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/server/handler_ccs.go#Server.handleAddCCs)

> [!question] DESIGN.md says: "Staff in scope keep their staff access: `PersonaOf` takes `PartyCC` only when Access chose the CC persona." In the code the only production calls of `PersonaOf` pass `PartyNone` (`RequireWith` and the first branch of `Service.Access`); when `Access` chooses the CC persona it writes `Persona: capability.CC, Party: capability.PartyCC` itself and does not call `PersonaOf` (rule 9). (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/domain/capability/capability.go#PersonaOf) (src: backend/internal/domain/ticket/visibility.go#Service.Access)
