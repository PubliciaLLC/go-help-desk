---
title: "ADR-0015: Persona by capability is one Go table, and the only permission source"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 35d81b6a9055b94482a280c846fa433113b0535e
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

`internal/domain/capability` holds every capability against every persona, as Go data. Nothing is stored in the database, and there is no editor.

- **Capabilities.** The package declares 102 `Cap` constants. (src: backend/internal/domain/capability/capability.go#Cap) The count is from a grep of `caps.go` at HEAD, and `table.go` has one row for each.
- **Personas.** Six columns: anonymous, guest, requester, CC, staff and administrator. (src: backend/internal/domain/capability/capability.go#Persona) CC is a per-ticket party, not a kind of viewer. (src: backend/internal/domain/capability/capability.go#Party)
- **Cells.** Each cell is one of seven values: allowed, refused, own, in scope, session only, gated, or no such door. (src: backend/internal/domain/capability/capability.go#Cell) A cell may also carry the setting that gates it, the MCP tool that mirrors it, the words of its refusal, and a reason (`Why`) that is required for some cells. (src: backend/internal/domain/capability/capability.go#Rule)
- **The table is built in code.** (src: backend/internal/domain/capability/table.go#buildTable)
- **Services ask the table.** `Require(v, c)` answers the role question. It refuses a refused cell with `ErrForbidden` and its words, and it refuses a session-only cell to a machine credential with `ErrSessionRequired`. (src: backend/internal/domain/capability/capability.go#Require) `RequireWith` also asks the gate of a cell. (src: backend/internal/domain/capability/capability.go#RequireWith) The count of call sites is from a grep at HEAD: 21 calls in 9 non-test files.
- **Departures are declared.** An answer that differs from its cell is declared with a reason, in `Exceptions`, `Quirks` and `Twins`. (src: backend/internal/domain/capability/exceptions.go#Exceptions) (src: backend/internal/domain/capability/exceptions.go#Quirks) (src: backend/internal/domain/capability/twins.go#Twins)
- **Routes and tools are mapped.** `RouteCaps` maps each route to the capabilities it exercises, and `ToolCaps` maps each MCP tool to its capability. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/tools.go#ToolCaps)
- **Machine scope is not here.** Which scope a machine credential needs for a REST route is in the route policy. The capability table refers to it. (see [[adr-0017-route-policy-table]])

The specification says the built-in roles are the only personas, and that this is not the v3 custom-roles feature. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

**Since then (#730).** The table gained `AdminSSORead`, which reads the SAML and OIDC configuration. Its cell is session only, the same as `AdminSSOWrite`, so a machine credential holding `settings:read` is refused with `ErrSessionRequired`. The route table maps `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` to it, where they used to map to `AdminSettingsRead`. The MCP `add_reply` internal-note check is one more `Require` call, and its declared refusal order is updated in `Twins`. (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/twins.go#Twins)

## Consequences

- A new capability is one constant and one row. A constant with no row fails a test.
- A forgotten cell refuses, because the zero value of `Cell` is `Refused`.
- A departure from the table has to be declared with a reason. A declared departure that nothing uses fails the suite too. The specification states this. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- Changing a role's answer is a table edit that the parity matrix then checks. It is not a search through handlers.
- The `CC` column has cells but no caller in this table. `RequireWith` always asks for the persona with `PartyNone`, so the party is not used at run time. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (src: backend/internal/domain/capability/capability.go#PersonaOf)
  - Superseded in part (#696, copy recipients): the `CC` column has callers since 1.3.0. A copy's persona is decided per ticket by Access (`requireTicketAccess`, MCP `resolveTicket`), and the column is exercised on the ticket routes. The `parityUnexercised` list records the rest.
- A `NoSuchDoor` cell is refused with `ErrForbidden`, the same as `Refused`. It carries no words of its own. (src: backend/internal/domain/capability/capability.go#RequireWith)
- The scope a machine credential needs for an MCP tool is in this package too, in `ToolScopes`. Only the REST route scope lives in the route policy. (src: backend/internal/domain/capability/tools.go#ToolScopes)
- The table itself is unexported, so nothing outside the package can write it. The read-only accessors are `Allowed`, `Lookup`, `Caps` and `Rows`. (src: backend/internal/domain/capability/capability.go#Allowed) (src: backend/internal/domain/capability/capability.go#Lookup) (src: backend/internal/domain/capability/capability.go#Caps) (src: backend/internal/domain/capability/capability.go#Rows)
- Custom roles stored in the database are not possible under this decision. The specification defers them to v3. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Alternatives rejected

- **Role comparisons in handlers and tools.** This is what the 1.3.0 audits found. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **A second table for machine scope.** The specification keeps machine scope in the route policy only, so that there is one place for it. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Storing roles and their capabilities in the database.** The specification defers this to v3. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Code that enforces it

- The cell and the persona: (src: backend/internal/domain/capability/capability.go#Cell), (src: backend/internal/domain/capability/capability.go#Persona).
- The refusal rule that services call: (src: backend/internal/domain/capability/capability.go#Require), (src: backend/internal/domain/capability/capability.go#RequireWith).
- The rows: (src: backend/internal/domain/capability/table.go#buildTable).
- The declared departures and the MCP tool map: (src: backend/internal/domain/capability/exceptions.go#Exceptions), (src: backend/internal/domain/capability/tools.go#ToolCaps).

## Tests that pin it

- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`: every capability has a row for every persona.
- `backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow`: every `Cap` constant has a row.
- `backend/internal/domain/capability/capability_test.go#TestRequire_Semantics`: what `Require` answers for each cell.
- `backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing`: every declared departure is traced to a file and name in the code, and every traced departure is declared.
- `backend/internal/domain/capability/routes_test.go#TestCapability_ExceptionsNameRealCells`: each declared departure names a real cell.

## Do not "fix"

Do not add a role comparison to a handler or a tool because it is simpler there. Do not give a capability a second home for its answer, such as a map in a handler. Do not make an unfilled cell allowed. Do not add a storage or editor for the table as part of a bug fix.

## What would reverse it

Storing capabilities as data that an administrator can edit would reverse it. That is the v3 custom-roles feature, and it needs a new ADR that supersedes this one. The table tests would change with it.

## Sources

- (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- (src: backend/internal/domain/capability/capability.go#Require)
- (src: backend/internal/domain/capability/capability.go#RequireWith)
- (src: backend/internal/domain/capability/table.go#buildTable)
- (src: backend/internal/domain/capability/exceptions.go#Exceptions)
- (src: backend/internal/domain/capability/tools.go#ToolCaps)
- (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal)
- (test: backend/internal/domain/capability/capability_test.go#TestRequire_Semantics)
- (test: backend/internal/domain/capability/departures_test.go#TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing)
