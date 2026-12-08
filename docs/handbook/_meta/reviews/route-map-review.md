---
title: "Review: route-map"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: route-map

Accuracy review of [[route-map]] at the pinned commit. The note carries authorization facts (class, roles, scopes, step-up and door for every route), so those were checked with zero tolerance: every one of the 210 route rows and the 48 variant rows was compared with the code by script, not sampled.

## Summary verdict

**PASS WITH FIXES.** Every authorization fact in the note equals the code: 210 of 210 route rows and 48 of 48 variant rows, in all eight columns, with no difference. Every count about routes was recounted and is right. One number that is not an authorization fact is wrong (the "five mounts" of the root mux), and three statements are imprecise.

Counts: 32 claims checked (14 rules, 5 edge cases, 9 recounted numbers, 1 diagram, 2 open questions, 1 scope sentence) plus the 258 table rows. 1 wrong, 3 imprecise, 0 unverifiable.

## Method

- A test file was added to package `server` through `go test -overlay` (nothing written to the worktree, no database, `TEST_DATABASE_URL` unset). It walked the router with `walkRouter(routeOnlyServer(...))`, ran `probeRoute` and `measuredRule` on each route, and printed, per route: the measured class, API key scopes, OAuth client scopes and step-up; the `routePolicy` row; the `capability.RouteCaps` entry; and the OpenAPI `operationId`, `x-ghd-roles`, `x-ghd-handler` and tag. It also printed every `RouteCaps` key with a `#variant` and every OpenAPI operation the router does not serve.
- A script parsed every table row of the note and compared it with that output.
- `routes.go` and `Server.buildRouter` were then read end to end, and more than 40 rows were checked by eye against the middleware written on each route (list below).
- The server tests named by the note were read, not run (another agent holds the shared database).
- This note describes the code at the pinned commit. It says nothing about CI, and nothing about the unmerged MFA work.

## Recounts

| Number in the note | Recount | Result |
|---|---|---|
| 210 routes of the `/api` router | 210 walked | TRUE |
| 209 under `/api/v1`, 1 is `GET /health` | 209 and 1 | TRUE |
| `routePolicy` has one row per route | 210 rows, the same keys | TRUE |
| 28 public, 4 guest, 71 session, 107 machine | 28, 4, 71, 107 | TRUE |
| 36 machine routes admit an OAuth client, 71 refuse | 36 and 71; the 36 are exactly the machine routes whose `x-ghd-roles` include staff | TRUE |
| 21 always, 3 conditional step-up; the three named | 21 and 3; `PATCH /admin/settings`, `PATCH /admin/users/{id}`, `PATCH /admin/webhooks/{id}` | TRUE |
| `RouteCaps` 258 keys: 210 routes and 48 variants | 258, 210, 48 | TRUE |
| 218 OpenAPI operations: 210 and 8 root OAuth operations | 218; the 8 not served by the router are exactly `specOnlyRoutes` | TRUE |
| Per-tag "Routes: N" lines (28 tags) | each equals the rows under it; they sum to 210; each route's tag equals its OpenAPI tag; the tag order equals the file's | TRUE |
| OAuth router: nine paths, eight documented | nine `r.Get`/`r.Post` lines in `OAuthHandler`; eight in `specOnlyRoutes` | TRUE |
| Root mux: "five mounts" | seven patterns registered (`/mcp`, `/mcp/`, `/api/`, `/health`, `/.well-known/`, `/oauth/`, `/`) for four handlers (MCP, the `/api` router, the OAuth router, the app) | WRONG |

## Table check (all rows)

| Table | Rows | Columns compared | Differences |
|---|---|---|---|
| Routes by tag | 210 | operationId, class, roles, API key scopes, OAuth client scopes, step-up, door, tag | 0 |
| Variant keys | 48 | key, capability list in order | 0 |

The handler the router serves each route with also equals the OpenAPI `x-ghd-handler` on all 210 (rule 10).

Rows checked by reading `routes.go` and `Server.buildRouter` (the middleware on the route, not the probe): `GET /health`; the four Site routes and two Setup routes (no gate); `POST /auth/local/mfa/verify` and the two `/auth/local/passkey/*` routes (`DenyMachineCredentials`); `POST /auth/oauth/token`; `GET /tags`, `/staff`, `/reports/kpi` (admin and staff, tickets resource); `GET /users/lookup` (`DenyMachineCredentials`); `GET /categories` and its two children; `GET /statuses`, `/dashboard`; `GET` and `POST /tickets`; `PATCH /tickets/{id}`; the three `/links` routes, `/history`, `/audit`, the three `/tags` routes and `/canned-responses` (admin and staff group); the four follow routes (`DenyMachineCredentials`) and `GET /followers`; the attachment reputation route; `POST /connect/approve` (session, MFA, current password, `RequireRecentAuth`) and the two public `/connect` routes; the eleven `/admin/users` routes; both `/admin/connections` routes; `/admin/audit`; the eleven `/admin/groups` routes; `/admin/custom-fields/order`, `/assignments`, `/usage`; the four `/admin/statuses` routes; the nine `/admin/settings` routes; `/admin/saml` and `/admin/oidc`; the four plugin routes; the three API key routes and four OAuth client routes; the seven webhook routes (redeliver carries `RequireScope(tickets:read)` on top of the webhooks resource, which is the note's two scopes); the six email-template routes; the sixteen `/me` routes and the six `/me` connection routes; the seven guest routes. All agree with the note.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | One `http.ServeMux`; `/mcp` and `/mcp/` to the MCP handler, `/api/` and `/health` to the router, `/.well-known/` and `/oauth/` to the OAuth router, the rest to the app; `/mcp` registered so the mux does not redirect before authentication | Rule 1 | TRUE | `rootmux.go#NewRootMux` and its comment | none |
| 2 | "five mounts" | Rule 1, Scope | WRONG | seven patterns, four handlers (recount above) | fix 1 |
| 3 | 210 method and path pairs; 209 under `/api/v1` | Rule 2 | TRUE | recount | none |
| 4 | `routePolicy` has one row per route and none for an unserved route; class, scopes and `always` step-up equal what the router measures | Rule 3 | TRUE | `TestRoutePolicy_EveryMachineRouteIsListed` compares both directions and each field | none |
| 5 | A machine route names at least one API key scope, except `GET /api/v1/me` | Rule 4 | TRUE | the two `key != "GET /api/v1/me"` checks in that test | none |
| 6 | Every scope in `routePolicy` is one `auth.All` offers | Rule 5 | TRUE | `TestRoutePolicy_NamesRealScopes` | none |
| 7 | 21 always, 3 conditional, pinned because the router cannot measure a conditional step-up | Rule 6 | TRUE | `TestRoutePolicy_StepUpCounts` and its comment | none |
| 8 | Class split; 36 and 71 by OAuth client admission; the 71 are administrator-only | Rule 7 | TRUE | recount; `adminRouter` starts with `RequireRole(user.RoleAdmin)` | none |
| 9 | Every `RouteCaps` key names a served route; a door may not let in a caller the class refuses | Rule 8 | TRUE | `TestCapability_RouteCapsAgreeWithRoutePolicy` (the class switch) | none |
| 10 | 258 keys; "Every route and every MCP tool has a capability" cited to `TestCapability_EveryRouteAndToolHasACap` | Rule 9 | IMPRECISE | the cited test is in package `capability` and cannot see the router: it checks that each key names a row and that the tool maps agree. "Every served route has a key" is `TestCapability_EveryRouteHasACap` in `backend/internal/server/capability_routes_test.go` | fix 2 |
| 11 | 218 operations; `x-ghd-handler` equals the router's handler; roles, MFA and security checked against the middleware | Rule 10 | TRUE | recount; `TestOpenAPISpec_CoversEveryRoute`, `TestOpenAPISpec_AuthMatchesRouter` | none |
| 12 | The OAuth router's nine paths; the `/mcp/` form is not a separate operation | Rule 11 | TRUE | `oauth_server.go#Server.OAuthHandler`; `specOnlyRoutes` | none |
| 13 | MCP handler answers `/mcp`, `/mcp/`, `GET /mcp/sse`, `POST /mcp/message` | Rule 12 | TRUE | the `switch r.URL.Path` in `mcp/server.go#Server.Handler` | none |
| 14 | The walk folds `/x/` into `/x` and fails if both are registered | Rule 13 | TRUE | `canonicalPath`, and the `dup` check in `walkRouter` | none |
| 15 | Sub-routers `/auth`, `/tickets`, `/guest`, `/connect`, `/groups`, `/admin`, `/me` "carry their own gates"; the listed routes outside them carry their own chain | Rule 14 | IMPRECISE | the seven mounts and the list of outside routes are right. But `authRouter` and `connectRouter` have no router-level gate at all (every gate is on a single route), and `guestRouter`'s only router-level middleware is the provenance mark. Only `/tickets`, `/groups`, `/admin` and `/me` gate at the router | fix 3 |
| 16 | A served route with no `routePolicy` row fails the test, which prints the row to paste | Edge case 1 | TRUE | `pasteRow` | none |
| 17 | An OpenAPI operation with a different handler fails, naming both | Edge case 2 | TRUE | the "wrong handler" case of `TestDiffRoutes` | none |
| 18 | `/oauth` without the slash never serves the app shell | Edge case 3 | TRUE | the comment and assertion in `TestRootMux_Paths` | none |
| 19 | An unknown path outside the gated sub-routers is `404 no_such_route` before any credential check; under ticket, admin, groups and me the role gate answers first | Edge case 4 | TRUE | `TestErrorShape_UnknownPathIs404JSON`; `r.Use(RequireRole...)` on those four routers | none |
| 20 | `Allow` on a 405 agrees with the served methods | Edge case 5 | TRUE | `buildAllowProbe` in `buildRouter`; the test named exists and was read | none |
| 21 | Concepts: class definitions, step-up values, door, variant | Concepts | TRUE | `routeClass`, `stepUp` and their comments; `capability.SplitKey` | none |
| 22 | "Roles" is `x-ghd-roles` | Interfaces | TRUE | the column equals `x-ghd-roles` on all 210, and `x-ghd-roles` equals the roles the probe measures on every route that has any | none |
| 23 | Some routes answer 404 while a setting is off (guest routes, OAuth routes) | Configuration | TRUE | `oauthNotFound` while not effective; guest handlers (not re-traced here; see the guest-access review) | none |
| 24 | "Gates are attached per route or per sub-router, never by the root chain" | Security notes | IMPRECISE | the root chain attaches no role, MFA, scope or step-up gate, which is what the sentence means. It does attach the origin guard and the per-actor write limit (`s.origin.wrap`, `ActorLimit`), which refuse requests before the route lookup | fix 4 |
| 25 | The OAuth router and the app are outside the `/api` origin guard and read no session | Security notes | TRUE | `OAuthHandler` comment and stack | none |
| 26 | Flow diagram | Flows | TRUE | see the diagram check | none |
| 27 | Open question 1: only the step-up counts are pinned by a test | Open questions | TRUE | the comment on `TestRoutePolicy_StepUpCounts` says the class totals are deliberately not pinned | none |
| 28 | Open question 2: DESIGN says `users` covers the requester lookup; the route is session-only | Open questions | TRUE | see the disagreements below | none |

## Diagram check

The flowchart is right: four destinations by root-mux path; inside the `/api` router the shared chain runs, then the route lookup, then the per-route gates, then the handler. One detail a reader could misread: for the four gated sub-routers the sub-router's own gates run before the lookup inside that sub-router (edge case 4 says so in words; the diagram shows only the root lookup). Not an error.

## Gaps (what a rebuilder would have to guess)

1. The variant table gives the capabilities of each variant and not what request makes the variant (for example what `#second`, `#target_out`, `#non_field` or `#other_key` send). The names are suggestive only. A rebuilder needs the parity matrix note for that; the note should say so beside the table.
2. A base route's `RouteCaps` entry often names more than one capability (13 routes do, for example `GET /api/v1/tickets` names `list.own`, `list.default_scope`, `list.paging`). The table shows only the door. This is stated under "Door", but the 13 are not listed anywhere in this note.
3. The MFA requirement (`x-ghd-mfa`) is checked by the tests the note cites and is not a column. A rebuilder cannot tell from this note which routes run `RequireMFA`.
4. The public class hides different handler-level gates (for example `POST /connect/deny` needs the binding cookie, `POST /auth/local/logout` reads a session if there is one). The note says the chapters hold that; acceptable.

## Disagreements between DESIGN.md and the code that this review confirms

- **The `users` scope and the requester lookup.** DESIGN.md "Credential Scopes", row `users`, says the scope covers "the requester lookup (`GET /users/lookup`, #444)". The router serves `GET /api/v1/users/lookup` behind `DenyMachineCredentials`, `routePolicy` lists it as `classSession`, and no key or client reaches it. DESIGN.md contradicts itself here: the `requester_search` row of the same table, and the "Scopes for role" text, both say the lookup is session-only since #290. The note's open question is real.

No other disagreement was found: DESIGN's "210 routes ... 107 of them" machine and "twenty-one" routes that always ask both equal the code.

## Required fixes

1. Rule 1, old: `The process serves one `http.ServeMux` with five mounts:` -> new: `The process serves one `http.ServeMux` with seven patterns for four handlers:`. Scope, old: `the root mux and its five mounts` -> new: `the root mux and its four handlers`.
2. Rule 9: add the citation `(test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap)`, and say the capability-package test holds the keys to the table while the server test holds the keys to the router.
3. Rule 14, old: `routes are grouped into sub-routers that carry their own gates: `/auth`, `/tickets`, `/guest`, `/connect`, `/groups`, `/admin` and `/me`.` -> new: `routes are grouped into seven sub-routers: `/auth`, `/tickets`, `/guest`, `/connect`, `/groups`, `/admin` and `/me`. `/tickets`, `/groups`, `/admin` and `/me` carry gates of their own for every route in them; `/auth`, `/connect` and `/guest` gate route by route.`
4. Security notes, old: `Gates are attached per route or per sub-router, never by the root chain` -> new: `Role, MFA, scope and step-up gates are attached per route or per sub-router, never by the root chain (the root chain's origin guard and write limit are the request policy, not who-may-call gates)`.
5. Beside the variant table, add one line pointing to the parity matrix note for what each variant sends.

## What could not be checked

- The server tests were read and not run. The overlay test ran the same walk and probe those tests run, so the numbers and rows do not depend on them.
- Edge case 5 and the Configuration sentence about the guest routes were checked by reading the code and the test body only.
