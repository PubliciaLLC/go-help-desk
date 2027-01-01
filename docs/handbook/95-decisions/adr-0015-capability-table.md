---
title: "ADR-0015: Persona by capability is one Go table, and the only permission source"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/capability/**
design_sections:
  - The capability table and the parity matrix (1.3.0)
migrations: []
openapi_tags: []
aliases: [ADR-0015, capability table]
---
# ADR-0015: Persona by capability is one Go table, and the only permission source

- **Decision status:** Proposed
- **Date:** 2026-11-29 (the package first appears in source in commit 00e61550, "feat(viewer): viewer and capability domain types, CanView(t, v), settings snapshot (H3-H5 WP-A1)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. The specification describes the table as one table with no storage and no editor. It does not name who decided it.

## Context

Before 1.3.0, each handler and each tool compared the caller's role with a constant, so the answer to "may this caller do this" lived in many places. The 1.3.0 audits found rules that only one surface applied. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

## Decision

`internal/domain/capability` holds every capability against every persona, as Go data. Nothing is stored in the database, and there is no editor. What only tests read (`RouteCaps`, the gates, `Exceptions`, `Quirks` and `Twins`) is in `internal/domain/capability/captest`.

- **Capabilities.** The package declares 110 `Cap` constants, in `caps.go`, and `table.go` has one row for each (110 rows). Seven were added by the copy-recipient work (#737): `TicketCCsRead`, `TicketCCsAdd`, `TicketCCsRemove`, `TicketCCsGrantReply`, `TicketCreateCC`, `ListRelation` and `AccountCCLink`. One more came with the SAML relink confirmation: `AuthSAMLRelink` (`POST /auth/saml/relink`), whose cells are refused to anonymous and guest and session-only to the other four personas. The count is from a grep of `Cap = "` in `caps.go` at 075d1109 and from `len(Caps())` (109 at 8e0829e9). (src: backend/internal/domain/capability/capability.go#Cap) (src: backend/internal/domain/capability/caps.go#TicketCCsRead) (src: backend/internal/domain/capability/caps.go#AccountCCLink) (src: backend/internal/domain/capability/caps.go#AuthSAMLRelink)
- **Personas.** Six columns: anonymous, guest, requester, CC, staff and administrator. (src: backend/internal/domain/capability/capability.go#Persona) CC is a per-ticket party, not a kind of viewer. (src: backend/internal/domain/capability/capability.go#Party)
- **Cells.** Each cell is one of seven values: allowed, refused, own, in scope, session only, gated, or no such door. (src: backend/internal/domain/capability/capability.go#Cell) A cell may also carry the setting that gates it, the MCP tool that mirrors it, the words of its refusal, and a reason (`Why`) that is required for some cells. (src: backend/internal/domain/capability/capability.go#Rule)
- **The table is built in code.** (src: backend/internal/domain/capability/table.go#buildTable)
- **Services ask the table.** `Require(v, c)` answers the role question. It refuses a refused cell with `ErrForbidden` and its words, and it refuses a session-only cell to a machine credential with `ErrSessionRequired`. It reads the CC column for a viewer whose `CC` party is set (a copy recipient, which only `Access.AsCopy` makes) and the persona's own column for every other viewer. (src: backend/internal/domain/capability/capability.go#Require) `Require` does not read a cell's gate; each door asks its own setting reader, and the parity matrix fails where a door and the table disagree. The `RequireWith` function that took a reader for the gate had no caller outside the package and was removed in 1.3.0 (S-18). The count of call sites is from a grep of `capability.Require(` outside tests at 075d1109: 26 calls in 10 files (25 in 9 files at 8e0829e9, 21 at the earlier pin). The number is a prompt, not a rule: it moves whenever a door adds a check.
- **Departures are declared.** An answer that differs from its cell is declared with a reason, in `Exceptions` (94 entries at 075d1109), `Quirks` (1) and `Twins` (11, one per MCP tool). (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/exceptions.go#Quirks) (src: backend/internal/domain/capability/twins.go#Twins)
- **Routes and tools are mapped.** `RouteCaps` maps each route to the capabilities it exercises (276 keys at 075d1109; 271 at 8e0829e9), and `ToolCaps` maps each MCP tool to its capability (11 tools). (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/tools.go#ToolCaps)
- **Machine scope is not here.** Which scope a machine credential needs for a REST route is in the route policy. The capability table refers to it. (see [[adr-0017-route-policy-table]])

The specification says the built-in roles are the only personas, and that this is not the v3 custom-roles feature. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

**Since then (#730).** The table gained `AdminSSORead`, which reads the SAML and OIDC configuration. Its cell is session only, the same as `AdminSSOWrite`, so a machine credential holding `settings:read` is refused with `ErrSessionRequired`. The route table maps `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` to it, where they used to map to `AdminSettingsRead`. The MCP `add_reply` internal-note check is one more `Require` call, and its declared refusal order is updated in `Twins`. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/twins.go#Twins)

**Since then (single sign-on and webhooks).** Five routes joined `RouteCaps` after the 8e0829e9 pin, with no new capability but one: `POST /api/v1/auth/saml/slo` maps to `AuthSignIn`; `POST /api/v1/auth/saml/relink` maps to `AuthSAMLRelink`; `DELETE /api/v1/admin/users/{id}/sso-binding` and `PUT /api/v1/admin/users/{id}/domain-exemption` map to `AdminUsersWrite`; `GET /api/v1/admin/webhooks/message-fields` maps to `AdminWebhooksRead`. The capability table's settings profile for the parity matrix gained a `cc_off_position` profile (the copy switch on in the guest position Off) and `cc_scope_on` now also sets the Copy recipients only position. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/routes.go#Profiles)

## Consequences

- A new capability is one constant and one row. A constant with no row fails a test.
- A forgotten cell refuses, because the zero value of `Cell` is `Refused`.
- A departure from the table has to be declared with a reason. A declared departure that nothing uses fails the suite too. The specification states this. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- Changing a role's answer is a table edit that the parity matrix then checks. It is not a search through handlers.
- The `CC` column is read through the party. `PersonaOf(v, party)` returns `CC` only when the party is `PartyCC`, and the party is passed only when access chose the CC persona: `Service.Access` returns it for a requester or staff viewer with a live copy row who is not otherwise in reach, and `Access.AsCopy` then makes the viewer a Requester with the copy attached (`v.CC` set). `Require` reads that party off the viewer: when `v.CC` is set it answers from the CC column, so a copy recipient is refused where the CC cell refuses even though the Requester cell would admit (the follow-up and adding copies are the two rows where the CC cell refuses and the Requester's admits; attaching and replying publicly are Own for the requester and Yes for a copy); off a ticket `v.CC` is nil and the viewer answers as the Requester it is (#795). A test holds the CC column to the Requester's cell, whole, on ten rows off a ticket, and to the Requester's cell or narrower on a ticket's own keys, apart from three differences the design keeps on purpose and the test names; two more tests hold `Require` to the CC column. (src: backend/internal/domain/capability/capability.go#PersonaOf) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCEqualsRequesterOffTicket) (test: backend/internal/domain/capability/capability_test.go#TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower) (test: backend/internal/domain/capability/capability_test.go#TestRequire_ACopyReadsTheCCColumn) (test: backend/internal/domain/capability/capability_test.go#TestRequire_ACopyAndTheCCColumnAgree)
- A `NoSuchDoor` cell is refused with `ErrForbidden`, the same as `Refused`. It carries no words of its own. (src: backend/internal/domain/capability/capability.go#Require)
- The scope a machine credential needs for an MCP tool is in this package too, in `ToolScopes`. Only the REST route scope lives in the route policy. (src: backend/internal/domain/capability/tools.go#ToolScopes)
- The table itself is unexported, so nothing outside the package can write it. The read-only accessors are `Allowed`, `Lookup`, `Caps` and `Rows`. (src: backend/internal/domain/capability/capability.go#Allowed) (src: backend/internal/domain/capability/capability.go#Lookup) (src: backend/internal/domain/capability/capability.go#Caps) (src: backend/internal/domain/capability/capability.go#Rows)
- Custom roles stored in the database are not possible under this decision. The specification defers them to v3. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Alternatives rejected

- **Role comparisons in handlers and tools.** This is what the 1.3.0 audits found. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **A second table for machine scope.** The specification keeps machine scope in the route policy only, so that there is one place for it. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Storing roles and their capabilities in the database.** The specification defers this to v3. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Code that enforces it

- The cell and the persona: (src: backend/internal/domain/capability/capability.go#Cell), (src: backend/internal/domain/capability/capability.go#Persona).
- The refusal rule that services call: (src: backend/internal/domain/capability/capability.go#Require).
- The rows: (src: backend/internal/domain/capability/table.go#buildTable).
- The declared departures and the MCP tool map: (src: backend/internal/domain/capability/exceptions.go#Exceptions), (src: backend/internal/domain/capability/tools.go#ToolCaps).

## Tests that pin it

- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`: every capability has a row for every persona.
- `backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow`: every `Cap` constant has a row.
- `backend/internal/domain/capability/capability_test.go#TestRequire_Semantics`: what `Require` answers for each cell.
- `backend/internal/domain/capability/captest/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing`: every declared departure is traced to a file and name in the code, and every traced departure is declared.
- `backend/internal/domain/capability/captest/routes_test.go#TestCapability_ExceptionsNameRealCells`: each declared departure names a real cell.
- `backend/internal/domain/capability/capability_test.go#TestCapability_CCEqualsRequesterOffTicket`: off a ticket the CC column answers as the requester's.
- `backend/internal/domain/capability/capability_test.go#TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower`: on a ticket's own keys the CC cell is the requester's or narrower, with the three intended differences pinned by name.

## Do not "fix"

Do not add a role comparison to a handler or a tool because it is simpler there. Do not give a capability a second home for its answer, such as a map in a handler. Do not make an unfilled cell allowed. Do not add a storage or editor for the table as part of a bug fix.

## What would reverse it

Storing capabilities as data that an administrator can edit would reverse it. That is the v3 custom-roles feature, and it needs a new ADR that supersedes this one. The table tests would change with it.

## Sources

- (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- (src: backend/internal/domain/capability/capability.go#Require)
- (src: backend/internal/domain/capability/table.go#buildTable)
- (src: backend/internal/domain/capability/exceptions.go#Exceptions)
- (src: backend/internal/domain/capability/tools.go#ToolCaps)
- (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal)
- (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
- (test: backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing)
