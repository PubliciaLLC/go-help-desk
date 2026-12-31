---
title: "ADR-0017: Every route has a recorded class, held by a test and not by the router"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/route_policy_test.go
  - backend/internal/middleware/auth.go
  - backend/internal/server/server.go
  - backend/internal/server/routes.go
  - backend/internal/server/handler_admin_credentials.go
design_sections:
  - "Routes: one table of who may call what"
migrations: []
openapi_tags: []
aliases: [ADR-0017, route policy table]
---

# ADR-0017: Every route has a recorded class, held by a test and not by the router

- **Decision status:** Proposed
- **Date:** 2026-11-28 (the table first appears in source in commit a027cbb0, "feat(routes): the 1.3.0 route rulings, step-up placement, routePolicy table (WP-R, part 1)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded.

## Context

The router admits a machine credential, an API key or an OAuth client, to a route unless that route carries `DenyMachineCredentials`. The middleware is added route by route. Before 1.3.0 some routes predated the rule and still accepted an API key. (spec: DESIGN.md, section "Routes: one table of who may call what")

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks.

## Decision

The runtime default stays as it is: a route admits a machine credential unless it carries `DenyMachineCredentials`. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) Inverting the default was rejected, because it would touch every route group. (spec: DESIGN.md, section "Routes: one table of who may call what")

What changes is that every route the router serves has a recorded row in `routePolicy`, and a test holds the rows to the router. (src: backend/internal/server/route_policy_test.go#routePolicy) Each row has:

- a class: `public` (no credential), `guest` (a per-ticket guest token), `session` (a signed-in session; machine credentials refused), or `machine` with the scopes an API key needs and the scopes an OAuth client needs; (src: backend/internal/server/route_policy_test.go#routeClass)
- a step-up mark: `none`, `always` (the router asks for a fresh proof) or `conditional` (the handler asks, for some bodies). (src: backend/internal/server/route_policy_test.go#stepUp)

The file has 225 rows: 29 `public`, 7 `guest`, 81 `session` and 108 `machine` (counted from the rows of `routePolicy` at this commit, not from running the walk; no test pins the class totals, because the walk measures every row's class and a total on top of it would only make each new route edit four numbers). The copy-recipient routes of #737 account for 7 of them: `GET`, `POST` and `DELETE` under `/api/v1/guest/ccs` are `guest`, `POST /api/v1/me/cc-link` and `POST` and `DELETE` under `/api/v1/tickets/{id}/ccs` are `session`, and `GET /api/v1/tickets/{id}/ccs` is `machine` with `tickets:read`. (src: backend/internal/server/route_policy_test.go#routePolicy) The three `conditional` rows are `PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}` and `PATCH /api/v1/admin/webhooks/{id}`. `TestRoutePolicy_EveryMachineRouteIsListed` walks the real router and fails when a route has no row, when a row has no route, or when the measured class, scopes or step-up answer differs from its row. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) Outside the walk, and so outside the table, are the MCP mounts (`/mcp`, `/mcp/sse`, `/mcp/message`), the SPA and static files, and the root endpoints `/.well-known/*` and `/oauth/*`. Those sit on the bare mux or a router of their own. The MCP tools are covered by the MCP tool table instead. (spec: DESIGN.md, section "Routes: one table of who may call what")

The table is the one source of machine scope for a REST route. The capability table refers to it rather than keeping a second copy. (spec: DESIGN.md, section "Routes: one table of who may call what")

The table lives in a `_test.go` file, and no runtime code reads it. The router is held to it by the test, not by a lookup at run time. (src: backend/internal/server/route_policy_test.go#routePolicy)

**Since then (#730).** `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` moved from `machine` (with `settings:read`) to `session`. Their router entries now carry `DenyMachineCredentials`, as their writes already did, so a key is refused by the route before the handler runs. This is the case the Consequences below describe: a route that should refuse machines needs both a `session` row and the middleware. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

**Since then (1.3.0 beta).** Five rows joined the table. `GET /api/v1/admin/webhooks/message-fields` (the fields a webhook message layout may hold, #697) is `machine` with `webhooks:read`. `POST /api/v1/auth/saml/slo` is `public`. `POST /api/v1/auth/saml/relink` (the confirmation of a parked SAML identity) is `session`, with `DenyMachineCredentials` and `RequireMFA` on its router entry. `DELETE /api/v1/admin/users/{id}/sso-binding` and `PUT /api/v1/admin/users/{id}/domain-exemption` are `session` with step-up `always`. (src: backend/internal/server/route_policy_test.go#routePolicy) (src: backend/internal/server/routes.go#Server.authRouter) (src: backend/internal/server/routes.go#Server.adminRouter)

**A key revokes itself (S-14).** `DELETE /api/v1/admin/api-keys/{id}` stays a `machine` row with `credentials:write`, which is the scope the middleware asks for another key's id. The route's middleware is `RequireResourceUnlessOwnKey`, which lets an API key whose own id is the URL parameter through with no scope, so a leaked key can be switched off without the scope an administrator may have withheld. The id is parsed as a UUID before the comparison, an OAuth client has no key id and is asked for the scope, and the role check in front still refuses a staff key. The walk measures the scope question with another key's id, so the row says `credentials:write`. The scope is not enough on its own: the handler answers `404 not_found` to any machine credential whose own key id is not the URL's, so no API key or OAuth client revokes another key; only a session does. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey) (src: backend/internal/middleware/auth.go#RequireResourceUnlessOwnKey) (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/middleware/require_resource_own_key_test.go#TestRequireResourceUnlessOwnKey)

## Consequences

- A new route cannot ship without a recorded decision. The test prints the row to paste for it.
- A route can still admit a machine credential by default. The protection for that is the row and the test, not the router. A route that should refuse machines has to carry `DenyMachineCredentials` as well as a `session` row.
- The step-up counts are pinned in a test: 25 routes always ask and 3 ask for some bodies. The 25 are the 17 of the request policy, four for connections (approving one, and the administrator's three deletes of them), one for clearing an account's SSO binding one for an account's exemption from the allowed-domain list, and two for clearing the links to an earlier identity provider. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) The walk cannot measure `conditional`, so that test pins the count of those rows and not what their handlers do. The OpenAPI check `TestOpenAPISpec_AuthMatchesRouter` covers the step-up marks in the API document. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter)
- A route with a machine class must name at least one scope. The only exception is `GET /api/v1/me`, which admits any credential. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

## Alternatives rejected

- **Inverting the runtime default to deny machines.** It would touch every route group. (spec: DESIGN.md, section "Routes: one table of who may call what")
- **Exempting routes that predate the rule.** The custom-field routes once carried a comment saying they "predate the rule and still accept an API key". The table holds a recorded decision for each route, so a route's age is never the answer. (spec: DESIGN.md, section "Routes: one table of who may call what")

## Code that enforces it

- The runtime default, a per-route middleware: (src: backend/internal/middleware/auth.go#DenyMachineCredentials).
- The recorded class of every route, and the walk that checks it: (src: backend/internal/server/route_policy_test.go#routePolicy), (src: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed).
- The router the walk measures: (src: backend/internal/server/server.go#Server.buildRouter).

## Tests that pin it

- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: the walk of the real router against the table.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_NamesRealScopes`: every scope a row names is a scope that exists.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts`: the step-up counts, 25 always and 3 conditional.
- `backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap`: every route the router serves has a capability.
- `backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy`: the capability map for routes agrees with this table.
- `backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix`: this table agrees with what the parity matrix recorded for each route.

## Do not "fix"

Do not invert `DenyMachineCredentials` to a default-deny for machines as a cleanup. It touches every route group, and the table already makes each route's class a decision. Do not add a route without a row. Do not put a route in a `public` group to make a test pass.

## What would reverse it

A switch to deny-machine as the runtime default would reverse the runtime half of this decision. That needs a new ADR, because it changes every route group at once.

## Sources

- (spec: DESIGN.md, section "Routes: one table of who may call what")
- (src: backend/internal/middleware/auth.go#DenyMachineCredentials)
- (src: backend/internal/server/route_policy_test.go#routePolicy)
- (src: backend/internal/server/server.go#Server.buildRouter)
- (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
- (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts)
- (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap)
- (test: backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy)
