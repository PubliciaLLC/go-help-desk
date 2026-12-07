---
title: "Review: adr-0017-route-policy-table"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0017-route-policy-table

Accuracy review of [[adr-0017-route-policy-table]] at the pinned commit. Zero-tolerance area (route policy). Every number was recounted from the code.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Every number is right. One pinning test is described as holding more than it holds.

Counts: 17 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Recounts, from the `routePolicy` map literal in `backend/internal/server/route_policy_test.go`:

- **210 rows**, no duplicate key.
- By class: 28 `public`, 4 `guest`, 71 `session`, 107 `machine` (sum 210). DESIGN says 107 machine-reachable.
- **21** rows with `stepUpAlways`, **3** with `stepUpConditional`: `PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}`, `PATCH /api/v1/admin/webhooks/{id}`. DESIGN names the same three.
- Exactly one `machine` row has no key scope: `GET /api/v1/me`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | A route admits a machine credential unless it carries `DenyMachineCredentials` | Decision | TRUE | `middleware/auth.go` `DenyMachineCredentials`: 401 with no actor, `session_required` when `a.Machine`; added per route | none |
| 2 | Inverting the default was rejected because it would touch every route group | Decision | TRUE | DESIGN: "That runtime default stays (inverting it would touch every route group)" | none |
| 3 | Every route has a row in `routePolicy`, held by a test | Decision | TRUE | the walk reports a served route with no row and a row with no route | none |
| 4 | Four classes with the stated meanings | Decision | TRUE | `classPublic`, `classGuest`, `classSession`, `classMachine` and their comments | none |
| 5 | Three step-up marks | Decision | TRUE | `stepUpNone`, `stepUpAlways`, `stepUpConditional` | none |
| 6 | 210 rows | Decision | TRUE | recount | none |
| 7 | The walk fails for a missing row, a row with no route, or a differing class, scopes or step-up answer | Decision | TRUE | test body: class, `keyScopes`, `oauthScopes`, and for `always` a stale session must get `403 reauth_required`; a router refusal on a non-`always` row fails too | none |
| 8 | Outside the walk: the MCP mounts, the SPA and static files, `/.well-known/*` and `/oauth/*` | Decision | TRUE | DESIGN, "Outside the walk"; `ProtectMCP` comment: MCP is on the bare mux | none |
| 9 | The table is the one source of machine scope | Decision | TRUE | DESIGN; comment above `routeClass` | none |
| 10 | The test prints the row to paste | Consequences | TRUE | `pasteRow` | none |
| 11 | 21 always, 3 conditional, pinned | Consequences | TRUE | `TestRoutePolicy_StepUpCounts` | none |
| 12 | A machine row must name a scope, except `GET /api/v1/me` | Consequences | TRUE | the two `bad(...)` checks on empty scopes with the `/me` exception | none |
| 13 | `TestRoutePolicy_NamesRealScopes` | Tests | TRUE | every scope in a row must be in `auth.All()` | none |
| 14 | `backend/internal/domain/capability/routes_test.go` `TestCapability_EveryRouteAndToolHasACap`: "every route and tool has a capability" | Tests | IMPRECISE | That test loops over the keys of `RouteCaps` and `ToolCaps`. It never sees the router or `routePolicy`, so a served route missing from `RouteCaps` passes it. The tests that hold the router and this table to the capability map are `backend/internal/server/capability_routes_test.go` `TestCapability_EveryRouteHasACap` and `TestCapability_RouteCapsAgreeWithRoutePolicy` | Replace with those two, or keep it and say "every `RouteCaps` key names capabilities that are rows of the table" |
| 15 | The two rejected alternatives | Alternatives rejected | TRUE | DESIGN: the quoted comment "predate the rule and still accept an API key"; "Kept for machine credentials, by listing rather than by age" | none |
| 16 | The router the walk measures is `Server.buildRouter` | Code | TRUE | `server.go` `buildRouter` | none |
| 17 | Date 2026-11-28, commit a027cbb0; decider not recorded | header | TRUE | `git log`; the commit adds `route_policy_test.go` | none |

## Gaps

1. The class totals (28, 4, 71, 107) are not in the ADR. DESIGN gives 107 for machine. They are not pinned by a test on purpose, and the ADR could say that in one line.
2. The three conditional routes are not named. DESIGN names them.
3. `conditional` cannot be probed by the walk; handler tests and OpenAPI (`x-ghd-step-up`, `TestOpenAPISpec_AuthMatchesRouter`) hold it. Not mentioned.
4. `TestParity_RoutePolicyAgreesWithMatrix` holds the table to what the matrix saw. Not mentioned.
5. The stale-session probe is 30 minutes old (DESIGN: twice the window). Not mentioned.
6. The table lives in a `_test.go` file. That is the point of the title ("held by a test and not by the router") but a rebuilder should be told plainly that no runtime code reads it.

## Diagram check

No diagram in the note.

## Required fixes

1. Tests that pin it, last bullet: cite the two server tests (claim 14).

## Could not check

- The walk was not run (it needs the server package). The row count is a count of the map literal's keys, which is what the ADR says it is.
