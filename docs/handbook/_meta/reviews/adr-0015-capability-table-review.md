---
title: "Review: adr-0015-capability-table"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0015-capability-table

Accuracy review of [[adr-0015-capability-table]] at the pinned commit. Zero-tolerance area (capability table). Every number was recounted from the code.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Every number is right. One citation supports less than the sentence it is attached to.

Counts: 20 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Recounts:

- **101 capabilities**: `caps.go` holds 101 lines of the form `Name Cap = "..."`, no duplicate string value, and no `Cap` constant is declared in any other non-test file. `TestCapability_EveryConstantIsARow` holds the constants equal to the table's rows. DESIGN says 101.
- **6 personas**: `Anonymous`, `Guest`, `Requester`, `CC`, `Staff`, `Admin`; the table type is `map[Cap][6]Rule`.
- **7 cell values**: `Refused`, `Yes`, `Own`, `InScope`, `SessionOnly`, `Gated`, `NoSuchDoor`.
- **20 calls in 9 non-test files**: `capability.Require(` or `capability.RequireWith(` under `backend/internal` and `backend/cmd`: customfield/viewer_rules.go 1, ticket/create_rules.go 2, ticket/reply_rules.go 2, ticket/service.go 6, ticket/statuses_with_counts.go 1, mcp/server.go 3, server/doors.go 1, server/handler_attachments.go 2, server/handler_tickets.go 2. None is a comment.
- **11 tools** in `ToolCaps` (stated in [[adr-0020-mcp-mirrors-the-person]]; pinned by `TestToolCaps_AreRowsThatNameTheirTool`, `require.Len(..., 11)`).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 101 `Cap` constants | Decision | TRUE | recount above | none |
| 2 | Six personas; CC is a per-ticket party | Decision | TRUE | `Persona` constants; `Party` with `PartyCC`; `PersonaOf` | none |
| 3 | Seven cell values | Decision | TRUE | `Cell` constants | none |
| 4 | A cell may carry gate, MCP tool, refusal words and `Why` | Decision | TRUE | `Rule` struct: `Cell`, `Gate`, `MCP`, `Why`, `Msg` | none |
| 5 | The table is built in code | Decision | TRUE | `table.go` `buildTable()`; `var table = buildTable()` | none |
| 6 | `Require` refuses a refused cell with `ErrForbidden` and its words | Decision | TRUE | `RequireWith` default branch: `Refusal{Err: ErrForbidden, Msg: r.Msg}` | none |
| 7 | `Require` refuses a session-only cell to a machine credential with `ErrSessionRequired` | Decision | TRUE | `case SessionOnly: if v.Machine` | none |
| 8 | `RequireWith` also asks the gate | Decision | TRUE | `open != nil && r.Gate != "" && !open(r.Gate)` refuses first | none |
| 9 | 20 calls in 9 non-test files | Decision | TRUE | recount above | none |
| 10 | Departures are declared in `Exceptions`, `Quirks` and `Twins` | Decision | TRUE | `exceptions.go` vars `Exceptions`, `Quirks`; `twins.go` var `Twins` | none |
| 11 | `RouteCaps` maps routes, `ToolCaps` maps tools | Decision | TRUE | `routes.go`, `tools.go` | none |
| 12 | Machine scope is not in this table | Decision | TRUE | DESIGN: "is **not** in this table: it is the route policy's" | see gap 3 |
| 13 | "Before 1.3.0 ... The 1.3.0 audits found rules that only one surface applied." cited to the capability section | Context | IMPRECISE | The capability section says only "where a handler or a tool used to compare roles". The audits are in section "One rule per question: the viewer layer (1.3.0)" | Add that section as a second citation, or cut the audits sentence |
| 14 | A constant with no row fails a test | Consequences | TRUE | `TestCapability_EveryConstantIsARow` parses `caps.go` and requires equality with `Rows()` | none |
| 15 | A declared departure that nothing uses fails the suite | Consequences | TRUE | DESIGN: "an Exception that no row exercises and needs fails the suite"; `TestParityMatrix_GoldenAgreesWithCapabilityTable` errors on an unexercised Exception | none |
| 16 | `TestCapability_TableIsTotal`: every capability has a row for every persona | Tests | TRUE | `require.Len(rules, len(personas))` plus per-cell checks | none |
| 17 | `TestRequire_Semantics`: what `Require` answers for each cell | Tests | TRUE | 22 cases over all seven cell kinds, including the unknown capability | none |
| 18 | `TestExceptions_EveryOneIsTracedToTheCodeAndNoneIsMissing` | Tests | TRUE | each known departure has a path and a name the file must contain; the set must equal `Exceptions` both ways | none |
| 19 | `TestCapability_ExceptionsNameRealCells` | Tests | TRUE | each Exception's route is a `RouteCaps` key that exercises the cap, has a why, and holds in some run | none |
| 20 | Date 2026-11-29, commit 00e61550; decider not recorded | header | TRUE | `git log`; the commit adds `capability.go` | none |

## Gaps

1. The table's `Require` does not use `Party`: `RequireWith` always calls `PersonaOf(v, PartyNone)`, so the CC column has cells and no caller. DESIGN says so ("the column has cells and no caller"). The ADR does not.
2. A `NoSuchDoor` cell is refused with `ErrForbidden` exactly like `Refused`. Not stated.
3. `ToolScopes` (the scope a machine credential needs for an MCP tool) lives in this package. "Machine scope is not here" is true for REST routes only; the ADR does say "for a REST route", but a rebuilder should be told the tool scopes are here.
4. Counts DESIGN gives and the ADR omits: 210 routes and 48 variants in `RouteCaps`, 63 Exceptions, eleven Twins. They were not recounted in this review because the ADR does not state them.
5. `Allowed`, `Lookup`, `Caps`, `Rows` are the read-only accessors; the table itself is unexported. Worth one line, since "the only permission source" depends on nothing being able to write it.

## Diagram check

No diagram in the note.

## Required fixes

1. Context: fix the citation for the audits sentence (claim 13).

## Could not check

- That no handler or tool still compares roles ("the only permission source"). The sweep test covers the swept handler files only; a repository-wide proof was not attempted.
- No Go test was run.
