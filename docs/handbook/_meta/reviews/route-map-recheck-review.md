---
title: "Review: route-map (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: route-map (recheck)

Second-pass accuracy review of [[route-map]] at the pinned commit, after its first review
([[route-map-review]], PASS WITH FIXES) and a fixer applied the findings. Reviewer: Fable. The note
carries authorization facts for every route, so they were checked with zero tolerance: all 210
route rows and all 48 variant rows were compared with the code again by a new script, not sampled.

## Summary verdict

**PASS WITH FIXES.** Every authorization fact in the note equals the code: 210 of 210 route rows
in eight columns and 48 of 48 variant rows, with no difference. Every count is right. All five
first-round fixes are applied. Four are true as written. The fifth, the pointer the fixer added
beside the variant table, promises more than the note it points to holds, and is counted
IMPRECISE. No claim is WRONG.

Counts: 30 claims checked (5 first-round fixes, 13 recounted numbers, 12 newly sampled claims)
plus the 258 table rows. 0 wrong, 1 imprecise, 0 unverifiable.

## Method

- A new test file was added to package `server` through `go test -overlay` (nothing written to the
  worktree, no database, `TEST_DATABASE_URL` unset). It walked the router with
  `walkRouter(routeOnlyServer(...))`, ran `probeRoute` and `measuredRule` on each route, and
  wrote, per route: the measured class, API key scopes, OAuth client scopes and step-up; the
  `routePolicy` row; the door from `capability.RouteCaps`; the OpenAPI `operationId`,
  `x-ghd-roles`, `x-ghd-handler` and tag; then every `RouteCaps` key that is not a route, and
  every OpenAPI operation the router does not serve.
- A new script parsed every table row of the note and compared it with that output.
- `rootmux.go`, `Server.buildRouter`, `routes.go`, `oauth_server.go` and the two capability tests
  were read for the sentences the fixer changed.
- No database-backed test was run. This note describes the code at the pinned commit. It says
  nothing about CI and nothing about the unmerged MFA work.

## First-round fixes, checked in the code

| # | First-round finding | Applied | True in the code |
|---|---|---|---|
| 1 | Rule 1 and Scope: "five mounts" | yes: "seven patterns for four handlers", "its four handlers" | TRUE. `NewRootMux` registers `/mcp`, `/mcp/`, `/api/`, `/health`, `/.well-known/`, `/oauth/` and `/` for the MCP handler, the `/api` router, the OAuth router and the app |
| 2 | Rule 9: which test holds what | yes | TRUE. `capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap` checks each key's capabilities are rows of the table and the tool maps agree; `server/capability_routes_test.go#TestCapability_EveryRouteHasACap` walks the router and fails on a served route with no key and on a key whose route is not served |
| 3 | Rule 14: which sub-routers gate at the router | yes | TRUE. `ticketRouter`, `adminRouter`, `groupsRouter` and `meRouter` each start with `r.Use(authmw.RequireRole(...))`; `authRouter` and `connectRouter` have no router-level gate; `guestRouter` has none that decides who may call |
| 4 | Security notes: the root chain | yes | TRUE. The root chain of `buildRouter` holds `s.origin.wrap` and `ActorLimit` and no role, MFA, scope or step-up gate |
| 5 | A line beside the variant table pointing to the parity matrix | yes | IMPRECISE, see N1 |

## Recounts

| Number in the note | Recount | Result |
|---|---|---|
| 210 routes of the `/api` router | 210 walked | TRUE |
| 209 under `/api/v1`, 1 is `GET /health` | 209 and 1 | TRUE |
| `routePolicy` has one row per route | 210 rows, the same keys; class, key scopes, OAuth scopes and `always` step-up of each row equal what the router measures | TRUE |
| 28 public, 4 guest, 71 session, 107 machine | 28, 4, 71, 107 | TRUE |
| 36 machine routes admit an OAuth client, 71 refuse | 36 and 71 | TRUE |
| 21 always, 3 conditional step-up | 21 and 3 | TRUE |
| `RouteCaps` 258 keys: 210 routes and 48 variants | 258, 210, 48; every variant's route is served | TRUE |
| 218 OpenAPI operations: 210 and 8 root OAuth operations | 218; the 8 not served by the router are all in `specOnlyRoutes` | TRUE |
| Per-tag "Routes: N" lines | 28 tags; each equals the rows under it; they sum to 210; each route's tag equals its OpenAPI tag | TRUE |
| Route rows in the note | 210, no duplicate, none missing | TRUE |
| Variant rows in the note | 48, none missing, capabilities equal in order | TRUE |
| OAuth router: nine paths | nine `r.Get` and `r.Post` lines in `OAuthHandler` | TRUE |
| Root mux: seven patterns, four handlers | 7 and 4 | TRUE |

## Table check (all rows)

| Table | Rows | Columns compared | Differences |
|---|---|---|---|
| Routes by tag | 210 | operationId, class, roles, API key scopes, OAuth client scopes, step-up, door, tag | 0 |
| Variant keys | 48 | key, capability list in order | 0 |

The roles column equals `x-ghd-roles`, and `x-ghd-roles` equals the roles the probe measures, on
every route that has any. `x-ghd-handler` equals the handler the router serves on all 210.

## New claims sampled

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| N1 | "what each variant sends is in [[parity-matrix]]" | Variant keys | IMPRECISE | [[parity-matrix]] says how the plan uses the keys and describes four variants that need the database arranged first (its rule 12: `#second`, `#expired`, the guest `#closed`, the guest follow-up). It does not say what each of the 48 sends. That is in the code: `backend/internal/server/parity_bodies_test.go#parityBuild` builds the request for a key. A rebuilder following the pointer does not find what it promises |
| N2 | `/mcp` is registered as well as `/mcp/` so the mux does not redirect before authentication | Rule 1 | TRUE | `NewRootMux` and its comment |
| N3 | The capability package's test holds the keys to the table and the tools to their maps | Rule 9 | TRUE | the test body: `isRow` on every capability; `ToolCaps` against `ToolScopes` both ways |
| N4 | The server's test holds the keys to the router | Rule 9 | TRUE | `TestCapability_EveryRouteHasACap`, both loops |
| N5 | `/tickets`, `/groups`, `/admin`, `/me` carry a gate for every route in them | Rule 14 | TRUE | the first `r.Use` of each of the four routers |
| N6 | The routes outside the sub-routers that the rule lists | Rule 14 | TRUE | the `r.Get` and `r.With` lines of `buildRouter` under `/api/v1` before and after the mounts |
| N7 | The origin guard and the per-actor write limit are on the root chain | Security notes | TRUE | `r.Use(s.origin.wrap)`, `r.Use(authmw.ActorLimit(s.actorLimiter))` |
| N8 | The OAuth router's nine paths as named | Rule 11 | TRUE | `oauth_server.go`: four protected-resource forms, the authorization-server document, register, authorize, token, revoke |
| N9 | The MCP handler answers `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` | Rule 12 | TRUE | `switch r.URL.Path` in `mcp/server.go` |
| N10 | `GET /api/v1/me` is the one machine route with no scope | Rule 4 | TRUE | the dump: one machine route with empty key scopes |
| N11 | The three conditional step-up routes as named | Rule 6 | TRUE | the three `stepUpConditional` rows of `routePolicy` |
| N12 | Every test the note names exists | Rules, edge cases | TRUE | all thirteen are declared in the files named |

## Diagram check

Unchanged since the first review and still right: four destinations by root-mux path; inside the
`/api` router the shared chain, the route lookup, the per-route gates, the handler.

## Gaps (what a rebuilder would have to guess)

1. What each variant sends (N1). The fix below closes it with a citation.
2. The 13 base routes whose `RouteCaps` entry names more than one capability are still not listed
   (first review, gap 2). Minor.
3. `x-ghd-mfa` is still not a column (first review, gap 3). Minor; [[request-lifecycle]] holds the
   gate order.

## Disagreements between DESIGN.md and the code

Unchanged: DESIGN.md "Credential Scopes", row `users`, says the scope covers the requester lookup;
the router serves `GET /api/v1/users/lookup` to sessions only (measured `session`, OAuth client and
API key refused). The note's open question is real.

## Required fixes

1. Variant keys, old: "what each variant sends is in [[parity-matrix]]." -> new: "the request each
   variant sends is built by `parityBuild` (src: backend/internal/server/parity_bodies_test.go#parityBuild);
   how the plan uses the keys is in [[parity-matrix]]."

## What could not be checked

- The server tests were read and not run. The overlay test ran the same walk and probe those tests
  run, so the numbers and rows do not depend on them.
- Edge cases 3, 4 and 5 were not re-traced in this pass; the first review traced them and the
  fixer did not change them.
