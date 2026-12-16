---
title: Package capability
type: package
area: code-map
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/capability/**
design_sections:
  - The capability table and the parity matrix (1.3.0)
  - Capabilities (v2)
migrations: []
openapi_tags: []
aliases: [capability package, capability table package]
---

# Package capability

`backend/internal/domain/capability`

## Responsibility

The package is the one table of what each kind of caller may do. Each row is a capability, each column one of six personas, and each cell says whether the persona reaches the capability, and under what condition. The package also holds the route map (which REST route needs which capability), the MCP tool map and the scope each tool needs, the twin list (which MCP tool mirrors which REST route), the declared departures from the table, and the gates that open a cell while a setting is on. It answers "may this viewer do this?" for a role, from the CC column when the viewer is a copy recipient. It does not read a setting itself, and it does not check an object: a cell that depends on the object is answered with nil here, and the object check (`ticket.CanView` and its neighbours) decides. The parity tests hold the table, the router and the MCP tools to one another. At 075d1109 the table has 110 capability rows, `RouteCaps` has 276 route keys, there are 22 profiles, 20 gate keys, 11 MCP tools and twins, 94 declared exceptions and 1 quirk (counted by running a throwaway test in the package, not copied). (src: backend/internal/domain/capability/capability.go#Caps) (src: backend/internal/domain/capability/routes.go#RouteCaps)

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

## Imports

- Allowed: the standard library, and two domain packages: `auth` (the machine scope type used by `ToolScopes`, in `tools.go`) and `viewer` (the viewer type that `Require` takes, in `capability.go`). See [[layering-and-dependencies]].
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. Settings are read through a `func(gate string) bool` the caller passes.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Persona` | type | Six values: `Anonymous`, `Guest`, `Requester`, `CC`, `Staff` and `Admin`. These are the table's columns (src: backend/internal/domain/capability/capability.go#Persona) |
| `PersonaOf` | func | Maps a viewer and its party on one ticket to a persona. `CC` is a party, not a kind of viewer: a requester or a staff member with `PartyCC` reads the `CC` column, an administrator is always `Admin`, and a guest is never promoted (src: backend/internal/domain/capability/capability.go#PersonaOf) |
| `Party`, `PartyNone`, `PartyCC` | type, const | A viewer's relation to one ticket. `ticket.Service.Access` decides it, and returns the `CC` persona only when the viewer cannot otherwise view the ticket and holds a live copy row while copy recipients are on (src: backend/internal/domain/capability/capability.go#Party) (src: backend/internal/domain/ticket/visibility.go#Service.Access) |
| `Cap` | type | The name of a capability, a lower-case dotted string (src: backend/internal/domain/capability/capability.go#Cap) |
| `Cell` | type | Seven values: `Refused`, `Yes`, `Own`, `InScope`, `SessionOnly`, `Gated` and `NoSuchDoor`. The zero value is `Refused` (src: backend/internal/domain/capability/capability.go#Cell) |
| `Rule` | type | One cell with its gate key, its MCP tool, the reason it needs and the words a refusal uses (src: backend/internal/domain/capability/capability.go#Rule) |
| `TicketCCsRead`, `TicketCCsAccountState`, `TicketCCsAdd`, `TicketCCsRemove`, `TicketCCsGrantReply`, `TicketCreateCC`, `ListRelation`, `AccountCCLink` | const | The copy-recipient capabilities (1.3.0): the copy list, the account state of each copy on the staff screen (a body capability of `GET /api/v1/tickets/{id}/ccs`, `SessionOnly` for staff and the administrator, planned in #696), adding, removing, the staff-only "Can reply" box, copies at creation, the picker's relation filter and a signed-in person converting an old copy link to the account. Rule 17 gives each cell and its gate. None has an MCP tool (src: backend/internal/domain/capability/caps.go#TicketCCsRead) (src: backend/internal/domain/capability/caps.go#AccountCCLink) (src: backend/internal/domain/capability/table.go#buildTable) |
| `Refusal` | type | The error `Require` returns. It wraps `ErrForbidden` or `ErrSessionRequired` (src: backend/internal/domain/capability/capability.go#Refusal) |
| `Require` | func | The role question. It reads the Requester or Staff column, or the CC column when the viewer's `CC` field is set (a copy recipient on this ticket). It returns nil for `Yes`, `Own`, `InScope` and `Gated`, and for `SessionOnly` when the viewer is not a machine credential. It returns a refusal for `Refused`, `NoSuchDoor`, an unknown capability, and `SessionOnly` asked by a machine credential (rule 2). It reads no gate; each door enforces a cell's gate with its own setting reader (src: backend/internal/domain/capability/capability.go#Require) |
| `Allowed` | func | Whether `Require` returns nil, for a listing that filters tools (src: backend/internal/domain/capability/capability.go#Allowed) |
| `Lookup` | func | The rule for one capability and persona (src: backend/internal/domain/capability/capability.go#Lookup) |
| `Caps`, `Rows` | func | Every capability, sorted, and a copy of the table (src: backend/internal/domain/capability/capability.go#Caps) |
| `table`, `buildTable`, `row` | var, func | The table itself, unexported. `row` spreads a row's tool and reason over six cells (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/table.go#row) |
| `RouteCaps` | var | Route key to the capabilities that route needs (src: backend/internal/domain/capability/routes.go#RouteCaps) |
| `Door`, `BodyCaps`, `ObjectChecked`, `OutOfReach`, `ReachOf`, `SplitKey`, `AnonymousAs` | func, var | Reads of the route map: the door, the body capabilities, whether an object check runs, what an out-of-reach route answers, and the reach of a route (src: backend/internal/domain/capability/routes.go#Door) (src: backend/internal/domain/capability/routes.go#AnonymousAs) |
| `Profiles`, `Profile` | var, type | Named settings profiles that flip gates together: 15 settings profiles plus the five copy profiles `cc_on`, `cc_guest_only`, `cc_uploads_off`, `cc_scope_on` and `cc_off_position`, `connections_on` and `signup_on`, 22 in all. `cc_off_position` is the copy switch on in the guest position Off (guest submission and guest copies both off): a copy reaches no ticket, and it is the only profile in that state (src: backend/internal/domain/capability/routes.go#Profiles) |
| `ToolCaps` | var | MCP tool name to capability. It has eleven entries (src: backend/internal/domain/capability/tools.go#ToolCaps) |
| `ToolScopes` | var | MCP tool name to the machine scope it needs. A session carries no scopes and is not asked (src: backend/internal/domain/capability/tools.go#ToolScopes) |
| `Twin`, `Twins`, `UntrustedText` | type, var | An MCP tool and the REST route or routes that answer the same question, with any known difference between them (src: backend/internal/domain/capability/twins.go#Twins) |
| `Exception`, `Exceptions`, `Quirk`, `Quirks`, `Condition`, `GateState`, `EveryPersona` | type, var, const | Declared places where a door's answer departs from its cell, each with a reason, an extra answer class it may give, the persona it is about (or `EveryPersona`), whether it holds only for a machine credential, and the gate states and object state under which it holds. A quirk is a difference in what a body says, not in the class of answer (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/exceptions.go#Exception.Holds) |
| `Gates`, `GateOpen`, `GateReads`, `ProfileTouches`, `SettingValue`, `BaseProfile` | func, const | The 20 gate keys (`Gates` returns the keys only; a key's shipped default and a profile's value are read through `SettingValue`, which is the value `PATCH /admin/settings` takes), whether a gate is open for a persona in a profile, the settings a gate reads, and the profile that changes one. Three gates read more than one setting: `guests_show_types` and `guest_attachments_enabled` need guest submission on, and `guests_show_items` needs guest submission and `guests_show_types` (src: backend/internal/domain/capability/gates.go#GateOpen) (src: backend/internal/domain/capability/gates.go#GateReads) |

The table does not repeat the 110 `Cap` constants (see [[capability-table]]), the `Difference` and `Reach` types, the `String` methods of `Persona` and `Cell`, or the sentinel errors `ErrForbidden` and `ErrSessionRequired`, which `Refusal` wraps.

## Rules

1. `PersonaOf` maps a viewer kind to a persona. A requester or a staff member who is copied on the ticket (`PartyCC`) reads the `CC` column; an administrator stays `Admin` and a guest stays `Guest`. An unknown viewer kind is `Anonymous`. `Require` passes `PartyCC` exactly when the viewer's `CC` field is set, which only `ticket.Access.AsCopy` does, so a copy recipient is answered from the `CC` column and not the Requester one; off a ticket the viewer's `CC` is nil and a copy is still a requester there. The persona for a ticket is decided in `ticket.Service.Access`, which sets `capability.CC` itself. (src: backend/internal/domain/capability/capability.go#PersonaOf) (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf) (test: backend/internal/domain/capability/capability_test.go#TestRequire_ACopyReadsTheCCColumn)
2. `Require` refuses a `Refused` or `NoSuchDoor` cell with `ErrForbidden`. It refuses a `SessionOnly` cell with `ErrSessionRequired` for a machine credential, and allows it for a session. It allows `Yes`, `Own`, `InScope` and `Gated`. (src: backend/internal/domain/capability/capability.go#Require) (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
3. An unknown capability is refused with `ErrForbidden`. (src: backend/internal/domain/capability/capability.go#Require) (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
4. `Require` does not read a cell's gate. A cell that carries a gate (a `Gated` cell, or a `SessionOnly`, `InScope` or `Own` cell open only while a setting is on) is closed or open by that setting at the door, which the parity matrix checks against the table. `RequireWith`, the variant that took a setting reader, no longer exists. Every gated cell is kept honest by the matrix, not by `Require`. (src: backend/internal/domain/capability/capability.go#Require) (src: backend/internal/domain/capability/gates.go#GateOpen) (test: backend/internal/domain/capability/capability_test.go#TestCapability_GatesOnTheCell) (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_EveryGatedCellHasBothStates)
5. `Lookup`, `Caps` and `Rows` read the table and never write it. `Rows` returns a copy. (src: backend/internal/domain/capability/capability.go#Rows) (test: backend/internal/domain/capability/capability_test.go#TestCapability_AccessorsAreReadOnly)
6. Every row has one rule for each of the six personas, and every cell is one of the seven cell values. (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal)
7. Every route in `RouteCaps` and every tool in `ToolCaps` names at least one capability, and each name is a row. (test: backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap) The account's own security routes (`PATCH /api/v1/me/password`, `/api/v1/me/mfa/*` and `/api/v1/me/passkeys*`) and `POST /api/v1/me/sessions/end-unverified` (S1) map to `AccountSecurity` (src: backend/internal/domain/capability/routes.go#RouteCaps); no MCP tool maps to it, which `TestToolCaps_NoToolIsAccountSecurity` in `backend/internal/mcp/factor_tools_test.go` pins.
8. A tool is recorded on a cell only for the personas that can hold an MCP session, which is requester and above, and only where the cell is reachable. (src: backend/internal/domain/capability/table.go#row) (test: backend/internal/domain/capability/capability_test.go#TestCapability_ToolsPerPersona)
9. Each tool in `ToolCaps` has a scope in `ToolScopes`, and the row for its capability names the tool. (src: backend/internal/domain/capability/tools.go#ToolScopes) (test: backend/internal/domain/capability/tools_test.go#TestToolCaps_AreRowsThatNameTheirTool)
10. The `Twins` list names real routes and tools, which share their door. Each difference from the REST route says why. (src: backend/internal/domain/capability/twins.go#Twins) (test: backend/internal/domain/capability/twins_test.go#TestTwins_NameRealRoutesAndToolsAndShareTheirDoor) (test: backend/internal/domain/capability/twins_test.go#TestTwins_EveryDifferenceSaysWhy)
11. Each declared exception is traced to code, and none is missing. (src: backend/internal/domain/capability/exceptions.go#Exceptions) (test: backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing)
12. The guest routes are gated on guest submission and answer 404 when it is off. (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/domain/capability/doors_test.go#TestGuestRoutes_AreGatedOnGuestSubmissionAndSay404)
13. Every name in `AnonymousAs` is a real public route. (src: backend/internal/domain/capability/routes.go#AnonymousAs) (test: backend/internal/domain/capability/routes_test.go#TestCapability_AnonymousAsNamesRealPublicRoutes)
14. Each profile flips real settings. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/routes_test.go#TestCapability_ProfilesFlipRealSettings)
15. `AdminSSORead` is the capability of `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc`. Before the SSO configuration became session-only to read, these two routes needed `AdminSettingsRead`. The `AdminSSORead` row is `Refused` for the five non-admin personas and `SessionOnly` for Admin, so a machine credential is refused the SSO configuration even with the settings read scope. The route class of both routes is `classSession` in `routePolicy` (`backend/internal/server/route_policy_test.go`), and `TestRoutePolicy_EveryMachineRouteIsListed` checks the measured class of each route against that row. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) No test in this package pins the `AdminSSORead` cell itself.
16. Off a ticket, a copy recipient is a requester: on ten rows (`fields.form`, `fields.values.at_create`, `ticket.create`, `.type`, `.item`, `.priority`, `.on_behalf`, `.phone`, `ticket.reopen_closed` and `account.api_keys.list_revoke`) the CC column is the requester's cell, whole. On a ticket's own keys it is the requester's cell, or `Refused` or `NoSuchDoor` where the requester has a cell (the test allows no other answer), except three rows kept on purpose: `ticket.follow_up` is `Refused` for a copy, which the requester has as `Own`, and `ticket.reply.public` and `ticket.attach` are `Yes` for a copy, where a requester has `Own` (the reporter only). (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCEqualsRequesterOffTicket) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower)
17. The copy-recipient cells are these, and the gate is `ticket_cc_enabled` unless stated. Reading the copy list: a guest's cell is `Own`, gated on `guest_submission_enabled`; a requester's and a copy's cells are `Own`, gated on `ticket_cc_enabled`; staff's cell is `InScope` and the administrator's is `Yes`, neither gated. Adding copies: a guest's cell is `Own`, gated on `guest_submission_enabled`; a requester's, staff's and the administrator's cells are `SessionOnly`, gated; a copy's cell is refused (`copy recipients cannot add others`). Removing a copy: a guest's cell is `Own`, gated on `guest_submission_enabled`; a requester's and a copy's cells are `SessionOnly`, gated; staff's and the administrator's cells are `SessionOnly`, not gated. Copies at creation and the copy-link conversion (`AccountCCLink`): a requester's, a copy's, staff's and the administrator's cells are `SessionOnly`, gated; a guest's cell is refused. The "Can reply" box (`TicketCCsGrantReply`): a requester's and a copy's cells are refused (`can_reply is set by staff only`); staff's and the administrator's cells are `SessionOnly`, gated; a guest's cell is `NoSuchDoor`. The account state of a copy (`TicketCCsAccountState`): staff's and the administrator's cells are `SessionOnly`, and every other persona is refused. The picker's relation filter (`ListRelation`) is not gated: a requester's and a copy's cells are `SessionOnly`, staff's and the administrator's are refused (`relation applies to requesters only`), and a guest's is refused. Removing, adding and creating with copies are session acts, so a machine credential is told to use a session. No copy capability has an MCP tool. An anonymous caller is refused every copy capability (`TicketCreateCC` is `NoSuchDoor` for it). (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/domain/capability/capability_test.go#TestCapability_ToolsPerPersona) (spec: DESIGN.md, section "Ticket CC recipients")
18. The copy routes are `GET` and `POST /api/v1/tickets/{id}/ccs` (the `POST` also has a `#can_reply` variant), `DELETE /api/v1/tickets/{id}/ccs/{ccId}` (with a `#other` variant), `GET` and `POST /api/v1/guest/ccs`, and `DELETE /api/v1/guest/ccs/{ccId}` (with a `#other` variant). The `#cc` and `#cc_can_reply` variants of `POST /api/v1/tickets` and `POST /api/v1/me/cc-link` complete the set. A staff member copied outside their scope reads the `CC` column on that ticket (the `cc_scope_on` profile). (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/domain/capability/doors_test.go#TestRouteCaps_AVariantKeepsItsRoutesDoorUnlessItIsDeclared) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches)
19. The gates `ticket_cc_enabled`, `guest_cc_enabled` and `ticket_cc_attachments_enabled` default to closed in every profile that does not set them. `ticket_cc_attachments_enabled` is read by itself; the guest position is checked by the link. (src: backend/internal/domain/capability/gates.go#settingDefault) (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_KnowsEveryGateThatIsNamed) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches)
20. `Exception.Holds` is true only for the persona the exception names (or every persona) and only while every gate state in its condition reads as stated for that persona in the run. The `Machine` flag, which limits an exception to a machine credential, is read by the server's parity tests beside `Holds`, not by `Holds`. (src: backend/internal/domain/capability/exceptions.go#Exception.Holds) (src: backend/internal/domain/capability/exceptions.go#Exception) (test: backend/internal/domain/capability/routes_test.go#TestException_HoldsOnlyWhereItsConditionIs)
21. `AuthSAMLRelink` (`auth.saml_relink`) is the capability of `POST /api/v1/auth/saml/relink`, the step where an administrator who has just signed in locally with their password confirms the new SAML identity their provider sent. Its cells are `Refused` for the anonymous and guest personas and `SessionOnly` for the requester, copy, staff and administrator personas, so a machine credential is refused; a caller with nothing parked is answered 409 `saml_relink_not_pending`; no MCP tool. `POST /api/v1/auth/saml/slo` is mapped to `AuthSignIn`. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/caps.go#AuthSAMLRelink)
22. The 1.3.0 administration routes added since the last pin map to existing capabilities: `DELETE /api/v1/admin/users/{id}/sso-binding` and `PUT /api/v1/admin/users/{id}/domain-exemption` to `AdminUsersWrite`, and `GET /api/v1/admin/webhooks/message-fields` to `AdminWebhooksRead`. (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap)
23. The gate defaults for `guests_show_types`, `guests_show_items` and `users_show_items` read as off in the matrix because its database never had users when it migrated; an upgraded install gets them on from migration 000082 (#711). (src: backend/internal/domain/capability/gates.go#settingDefault) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:1)

## Edge cases

1. A viewer kind the table does not know is `Anonymous`. (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)
2. A machine credential asking for a session-only cell gets `ErrSessionRequired`, not `ErrForbidden`. (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
3. The guest gates hang on guest submission. (test: backend/internal/domain/capability/gates_test.go#TestGateOpen_TheGuestGatesHangOnGuestSubmission)
4. A staff member copied on a ticket reads the `CC` column and an administrator copied on it stays `Admin`. (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)
5. A guest is not promoted by a party: `PersonaOf` with `PartyCC` on a guest viewer is still `Guest`. (test: backend/internal/domain/capability/capability_test.go#TestPersonaOf)

## Who calls it

- `backend/internal/server/doors.go`, `handler_tickets.go`, `handler_attachments.go` and `handler_ccs.go` call `Require` with constants such as `TicketClose`, `TicketReopenClosed`, `TicketFollowUp`, `TicketAttachmentsRead` and `TicketCCsAdd`; `ticket_access.go` and `handler_attachments.go` compare the ticket's persona with `capability.CC`. `TicketLinksWrite` is used by the ticket service, not by a server file. `backend/internal/server/respond.go` maps `Refusal`, `ErrForbidden` and `ErrSessionRequired` to HTTP answers.
- `backend/internal/mcp/envelope.go` uses `Allowed`, `ToolCaps` and `ToolScopes`. `backend/internal/mcp/server.go` uses `Require`, `ToolScopes` and the capability constants.
- `backend/internal/domain/ticket/` (`service.go`, `ticket.go`, `visibility.go`, `create_rules.go`, `reply_rules.go`, `statuses_with_counts.go`) and `backend/internal/domain/customfield/viewer_rules.go` call `Require` or use the constants. `visibility.go` (`Service.Access`) is where the `CC` persona is chosen.
- `RequireWith` no longer exists: `Require` is the only role question, and the gate of a cell is enforced at each door with its own setting reader. The parity matrix compares each door with the cell and its gate.

## Tests

- `backend/internal/domain/capability/capability_test.go`: the table's shape, the accessors, `Require` (including the CC column, `TestRequire_ACopyReadsTheCCColumn` and `TestRequire_ACopyAndTheCCColumnAgree`), the refusal words and the gate keys on the cells.
- `backend/internal/domain/capability/routes_test.go`: the route map, the anonymous routes, the exceptions and the profiles.
- `backend/internal/domain/capability/doors_test.go`: the doors, the guest routes and the object-checked paths.
- `backend/internal/domain/capability/tools_test.go`: the tool map and the no-tool gate.
- `backend/internal/domain/capability/twins_test.go`: the twins and their declared differences.
- `backend/internal/domain/capability/gates_test.go`: the gate answers, the profiles and the audit mask.
- `backend/internal/domain/capability/departures_test.go`: the traced exceptions and quirks.
- `backend/internal/domain/capability/connections_test.go`: the connection cells.
- `backend/internal/domain/capability/capability_test.go` (`TestPersonaOf`, `TestCapability_CCEqualsRequesterOffTicket`, `TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower`) and `gates_test.go` (`TestProfiles_CopyProfilesOpenTheirSwitches`): the CC column and the copy profiles.

## Chapters it serves

- [[capability-table]]: the table as a reader sees it.
- [[parity-matrix]]: the matrix the tests hold the doors to.
- [[viewer-layer]]: the viewer that `Require` takes.
- [[mcp-server]]: the MCP tools and their scopes.
- [[adr-0013-viewer-layer]], [[adr-0015-capability-table]], [[adr-0016-parity-matrix-contract]] and [[adr-0017-route-policy-table]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] DESIGN.md says there are 109 capabilities, that `RouteCaps` maps every route `routePolicy` lists (220) and that `Exceptions` has 63 entries. The code has 110 `Cap` constants in `caps.go`, 276 `RouteCaps` keys (223 routes and 53 variants) and 94 `Exceptions` (Responsibility). This note states the code's figures. The Exceptions figure is also questioned in [[capability-table]] and, with the pinned count of unreachable session rows (DESIGN 22, code 24), in [[parity-harness]]. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (src: backend/internal/domain/capability/caps.go#TicketCCsRead) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/exceptions.go#Exceptions)

> [!question] DESIGN.md's capability section no longer names `RequireWith` and the code has removed it, but the handbook notes [[capability-table]], [[viewer-layer]], [[personas-and-roles]], [[adr-0014-fail-closed-defaults]] and [[adr-0015-capability-table]] still mention it; they belong to another package of the refresh. Which door enforces which gate is for the parity matrix to say, not a function in this package.

> [!question] Rule 9 says the table's row names the tool. The test checks this for the eleven tools in `ToolCaps`. A tool added to `ToolCaps` without a matching row fails the test, but a row that names no tool is not checked against `ToolCaps`. Confirm that this is the intent.

> [!question] `ListRelation` (`list.relation`) is a table row that no `RouteCaps` key names. `backend/internal/domain/capability/routes_test.go` lists it as exempt ("WP-12 adds its route"), yet the ticket list filter already reads `relation` (`backend/internal/domain/ticket/filter.go`). Confirm whether `GET /api/v1/tickets#?relation=cc` should be a route key. (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/domain/capability/routes_test.go#TestCapability_NoOrphanRows)
