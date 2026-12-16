---
title: Route map
type: note
area: api
owner_area: backend
status: stale
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/rootmux.go
  - backend/internal/server/routes.go
  - backend/internal/server/server.go
  - backend/internal/server/oauth_server.go
  - backend/internal/server/oauth_metadata.go
  - backend/internal/server/route_policy_test.go
  - backend/internal/server/openapi_spec_test.go
  - backend/internal/server/error_shape_test.go
  - backend/internal/mcp/server.go
  - backend/internal/domain/capability/routes.go
  - docs/api/openapi.yaml
design_sections:
  - "Routes: one table of who may call what"
  - REST API
migrations: []
openapi_tags: ["Health", "Site", "Setup", "Authentication", "Single sign-on", "Signup", "Account", "Catalogue", "Reference data", "Tickets", "Attachments", "Guest", "Audit", "Admin: Users", "Admin: Groups", "Admin: Catalogue", "Admin: SLA", "Admin: Statuses", "Admin: Settings", "Admin: Single sign-on", "Admin: Plugins", "Admin: Credentials", "Admin: Email templates", "Admin: Webhooks", "Admin: Tags", "Admin: Canned responses", "MCP connections", "Admin: MCP connections"]
aliases: [routes, route table, route policy]
---

> [!warning] Stale: route, key and operation counts and the webhooks route count (7) predate the new route `GET /api/v1/admin/webhooks/message-fields` (now 220 routes, 107 `machine`, one more `RouteCaps` key, one more OpenAPI operation). Change: the webhook message layouts feature (#697), branch feat/697-layout-ui. Re-check against the code before relying on it.

# Route map

> [!warning] Stale: the custom field rules change (#603) makes this note out of date: the custom field assignment routes take `required_to_resolve`, the field routes take `staff_only` and `locked_once_resolved`, and the ticket routes can answer the new 400 and 403 (custom field rules, #603). Re-read the note against the code and the specification, then set the status back to draft.

Every HTTP route the server answers, where it is mounted, and for each REST route: its OpenAPI
operation, who the router lets in (class, roles, scopes), whether it asks for a fresh proof, and
the capability that is its door. It is for anyone adding a route, writing a client, or checking
who may call what. The feature chapters linked per tag hold the behaviour of each route.

**Spec:** `DESIGN.md`, sections "Routes: one table of who may call what" and "REST API". This
note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the root mux and its four handlers; every route of the `/api` router (218), each with its
operationId, class, roles, API key scopes, OAuth client scopes, step-up mark and door
capability; the 53 variant keys of the capability table; the OAuth router's paths; the MCP
paths; how the three tables (router, `routePolicy`, `capability.RouteCaps`) and the OpenAPI file
are held to each other.

Out: what each route does (the chapters named under each tag); the order of the middleware
([[request-lifecycle]]); the scopes themselves ([[auth-methods-and-scopes]]); the capability
table's cells and gates ([[capability-table]]); what the parity tests assert
([[parity-matrix]]); the error codes ([[error-codes]]); the OAuth endpoints in detail
([[oauth-and-well-known]]); the MCP tools ([[mcp-tools]]).

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks; [[login-error-codes]] for the codes carried on the login page address; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Route key**: `METHOD /path`, with chi's parameter names and no trailing slash, for example
  `PATCH /api/v1/tickets/{id}`. The same spelling is used by the router walk, `routePolicy`,
  `capability.RouteCaps` and the OpenAPI tests.
- **Class**: who the router's own middleware lets in, measured by running each route's
  middleware in front of a stub: `public` (no credential asked for), `guest` (the per-ticket
  guest link), `session` (a signed-in session; every machine credential refused), `machine` (a
  session, or an API key or OAuth client holding the listed scopes). (src: backend/internal/server/route_policy_test.go#routeClass)
- **Step-up**: `always` (the route carries `RequireRecentAuth`), `conditional` (the handler asks
  for some bodies), or none. See [[fresh-proof-reauth]]. (src: backend/internal/server/route_policy_test.go#stepUp)
- **Door**: the first capability of a `RouteCaps` key; it decides who is let through by the
  capability table's cell for the caller's persona. See [[capability-table]] and [[glossary#Capability table]] and [[glossary#Door]].
- **Variant**: a `RouteCaps` key with `#variant` after the route, for the route called a
  particular way (a body, a query). Its first capability is the one the variant exercises.

## Data

Not applicable: routing reads and writes no table.

## Rules

1. The process serves one `http.ServeMux` with seven patterns for four handlers: `/mcp` and `/mcp/` go to the MCP handler wrapped by `ProtectMCP`; `/api/` and `/health` go to the `/api` router; `/.well-known/` and `/oauth/` go to the OAuth router; every other path goes to the single-page app. `/mcp` is registered as well as `/mcp/` so the mux does not answer a bare `/mcp` with a redirect before authentication. (src: backend/internal/server/rootmux.go#NewRootMux) (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths)
2. The `/api` router serves 218 method and path pairs. 217 are under `/api/v1`; the other is `GET /health`. (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
3. `routePolicy` has exactly one row per served route and no row for a route that is not served; each row's class, API key scopes, OAuth client scopes and `always` step-up must equal what the router measures, so a route added, opened or closed without a row fails the build. (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (spec: DESIGN.md, section "Routes: one table of who may call what")
4. A `machine` route must name at least one API key scope, except `GET /api/v1/me`, which admits any credential with no scope. (src: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
5. Every scope named in `routePolicy` is a scope `auth.All` offers. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_NamesRealScopes)
6. 21 routes ask for a fresh proof always and 3 ask for some bodies (`PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}`, `PATCH /api/v1/admin/webhooks/{id}`); the test pins both numbers because the router cannot measure a conditional step-up. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts)
7. The 218 routes split by class into 28 `public`, 7 `guest`, 77 `session` and 106 `machine`. Of the `machine` routes, 37 also admit an OAuth client (their OpenAPI roles include staff); the other 69 list only the `admin` role, and their OAuth client scopes are refused in `routePolicy`. (src: backend/internal/server/route_policy_test.go#routePolicy) (src: backend/internal/middleware/auth.go#RequireRole)
8. Every `capability.RouteCaps` key names a served route (with or without a variant), and each key's door may not let in a caller the route's class refuses: a `session` route's door lets no machine credential through, a `public` route's door admits a caller with no credential, a `guest` route's door admits a guest. (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy)
9. `RouteCaps` has 271 keys: one per served route (218) and 53 variants. Every route and every MCP tool has a capability. The capability package's test holds the keys to the table and the tools to their maps; the server's test holds the keys to the router, so every served route has a key. (src: backend/internal/domain/capability/routes.go#RouteCaps) (test: backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap) (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap)
10. The OpenAPI file documents 226 operations: the 218 routes of the `/api` router, each with an `x-ghd-handler` equal to the handler the router serves it with, and 8 root OAuth operations listed as served elsewhere (`specOnlyRoutes`). The file's `x-ghd-roles`, `x-ghd-mfa` and security requirements are checked against the router's middleware. (src: backend/internal/server/openapi_spec_test.go#specOnlyRoutes) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter)
11. The OAuth router registers nine paths: the four protected-resource documents (`/.well-known/oauth-protected-resource`, its `/mcp`, `/mcp/` and `/mcp/sse` forms), `/.well-known/oauth-authorization-server`, `POST /oauth/register`, `GET /oauth/authorize`, `POST /oauth/token` and `POST /oauth/revoke`. OpenAPI documents eight of them; the `/mcp/` form has no operation of its own, because an OpenAPI path cannot spell the trailing slash and the test's walk folds `/mcp/` into `/mcp` (rule 13). The four documents are not the same document: each names its own `resource`, which is the issuer followed by nothing, `/mcp`, `/mcp/` or `/mcp/sse` ([[oauth-and-well-known]] rule 6). (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/openapi_spec_test.go#specOnlyRoutes) (src: backend/internal/server/oauth_metadata.go#Server.handleProtectedResource) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_ResourceFollowsPath)
12. The MCP handler answers `/mcp` and `/mcp/` (Streamable HTTP), `/mcp/sse` (opens an SSE stream) and `POST /mcp/message` (sends to one); OpenAPI does not describe them. See [[mcp-server]]. (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/server/rootmux.go#NewRootMux)
13. The OpenAPI path of a route mounted at a sub-router root has no trailing slash; the router answers both spellings, so the walk folds `/x/` into `/x` and fails if both are registered. (src: backend/internal/server/openapi_spec_test.go#canonicalPath) (src: backend/internal/server/openapi_spec_test.go#walkRouter)
14. Within `/api/v1`, routes are grouped into seven sub-routers: `/auth`, `/tickets`, `/guest`, `/connect`, `/groups`, `/admin` and `/me`. `/tickets`, `/groups`, `/admin` and `/me` carry a gate of their own for every route in them; `/auth`, `/connect` and `/guest` gate route by route. Routes outside them (`/site`, `/logo`, `/branding/*`, `/setup*`, `/tags`, `/categories*`, `/statuses`, `/dashboard`, `/reports/kpi`, `/staff`, `/users/lookup`) each carry their own chain. The gate order inside each group is in [[request-lifecycle]] rule 16. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/routes.go#Server.adminRouter)

## Edge cases

1. A route a test harness registers but `routePolicy` does not list: the policy test fails and prints the row to paste, measured from the router. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
2. A route documented in OpenAPI with a different handler than the router uses: the coverage test fails naming both. (test: backend/internal/server/openapi_spec_test.go#TestDiffRoutes)
3. `/oauth` without the slash: the mux redirects to `/oauth/` (or answers 404) and never serves the app shell. (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths)
4. An unknown path under `/api/` outside the gated sub-routers answers `404 no_such_route` before any route gate; under the ticket, admin, groups and me sub-routers the group's role gate answers first. A restricted session gets `403 mfa_cleanup_required` instead, because the cleanup gate runs on the shared chain before routing and an unknown path is not on its allow-list. See [[errors-and-envelope]] rule 11. (test: backend/internal/server/error_shape_test.go#TestErrorShape_UnknownPathIs404JSON)
5. The `Allow` header of every route's `405` agrees with the methods the router serves for that path. (test: backend/internal/server/error_shape_test.go#TestErrorShape_AllowAgreesWithEveryRoute)

## Flows

```mermaid
flowchart TD
    R["Request"] --> M{"Root mux path"}
    M -->|"/mcp, /mcp/..."| P["ProtectMCP chain, then MCP transports"]
    M -->|"/api/..., /health"| A["/api router: shared chain, then sub-router gates"]
    M -->|"/.well-known/..., /oauth/..."| O["OAuth router: CORS, OAuth error shape"]
    M -->|"anything else"| S["Single-page app"]
    A --> CG{"Cleanup gate: restricted session and route not allowed?"}
    CG -->|yes| C403["403 mfa_cleanup_required"]
    CG -->|no| T{"Route found?"}
    T -->|no| N["404 no_such_route or 405 method_not_allowed"]
    T -->|yes| G["Per-route gates: role, MFA, scope or resource, session-only, step-up"]
    G --> H["Handler; the door capability decides by persona"]
```

Caption: where a request goes and, for the `/api` router, the order in which the cleanup gate,
the route lookup and the per-route gates run. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.buildRouter)

## Interfaces

### REST

The tables below list every route of the `/api` router, grouped by OpenAPI tag in the file's tag
order. Counted by walking the router with `chi.Walk` (the walk the policy test runs, on a router
built with no database) and joined with `routePolicy`, `capability.RouteCaps` and the OpenAPI
operations on the route key. Columns:

- **Class**: from `routePolicy` (rule 3).
- **Roles**: `x-ghd-roles` in the OpenAPI file, the session roles admitted; empty for public and
  guest routes. A machine credential acts at a role too (an API key at its owner's, an OAuth
  client at its service user's).
- **API key scopes**: the smallest set an API key needs (`machine` routes only). Two scopes
  means both are needed. `none` is the empty set: the route admits a key whatever scopes it
  holds (only `GET /api/v1/me`, rule 4).
- **OAuth client scopes**: the same for an OAuth client; `refused` when the router refuses an
  OAuth client; `none` as above.
- **Step-up**: `always` or `conditional` (rule 6); empty for none.
- **Door**: the first capability of the route's `RouteCaps` key.

(src: backend/internal/server/route_policy_test.go#routePolicy) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: docs/api/openapi.yaml#listTickets)

#### Health

Chapters: [[system-context]]. Routes: 1.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /health` | `health` | public |  |  |  |  | `public.site` |

#### Site

Chapters: [[branding-and-site-icon]], [[settings]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/logo` | `serveLogo` | public |  |  |  |  | `public.site` |
| `GET /api/v1/branding/icons/{file}` | `serveSiteIcon` | public |  |  |  |  | `public.site` |
| `GET /api/v1/branding/manifest.webmanifest` | `getWebManifest` | public |  |  |  |  | `public.site` |
| `GET /api/v1/site` | `getSiteConfig` | public |  |  |  |  | `public.site` |

#### Setup

Chapters: [[setup-and-first-run]]. Routes: 2.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `POST /api/v1/setup` | `setup` | public |  |  |  |  | `setup.run` |
| `GET /api/v1/setup/status` | `setupStatus` | public |  |  |  |  | `setup.status` |

#### Authentication

Chapters: [[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]], [[sessions-and-jwt]], [[oauth-clients-and-service-users]]. Routes: 9.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `POST /api/v1/auth/forgot-password` | `forgotPassword` | public |  |  |  |  | `auth.sign_in` |
| `POST /api/v1/auth/reset-password` | `resetPassword` | public |  |  |  |  | `auth.sign_in` |
| `POST /api/v1/auth/local/login` | `localLogin` | public |  |  |  |  | `auth.sign_in` |
| `POST /api/v1/auth/local/logout` | `logout` | public |  |  |  |  | `auth.sign_out` |
| `POST /api/v1/auth/local/mfa/verify` | `mfaVerify` | session | admin, staff, user |  |  |  | `auth.second_factor` |
| `POST /api/v1/auth/local/passkey/finish` | `passkeyLoginFinish` | session | admin, staff, user |  |  |  | `auth.second_factor` |
| `POST /api/v1/auth/local/passkey/start` | `passkeyLoginStart` | session | admin, staff, user |  |  |  | `auth.second_factor` |
| `POST /api/v1/auth/oauth/token` | `oauthToken` | public |  |  |  |  | `auth.oauth_token` |
| `GET /api/v1/auth/providers` | `authProviders` | public |  |  |  |  | `auth.sign_in` |

#### Single sign-on

Chapters: [[saml]], [[oidc]]. Routes: 6.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/auth/oidc/callback` | `oidcCallback` | public |  |  |  |  | `auth.sign_in` |
| `GET /api/v1/auth/oidc/login` | `oidcLogin` | public |  |  |  |  | `auth.sign_in` |
| `POST /api/v1/auth/saml/acs` | `samlAcs` | public |  |  |  |  | `auth.sign_in` |
| `GET /api/v1/auth/saml/complete` | `samlComplete` | public |  |  |  |  | `auth.sign_in` |
| `GET /api/v1/auth/saml/login` | `samlLogin` | public |  |  |  |  | `auth.sign_in` |
| `GET /api/v1/auth/saml/metadata` | `samlMetadata` | public |  |  |  |  | `auth.sign_in` |

#### Signup

Chapters: [[self-service-signup]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `POST /api/v1/auth/signup` | `signup` | public |  |  |  |  | `auth.sign_up` |
| `GET /api/v1/auth/signup/status` | `signupStatus` | public |  |  |  |  | `auth.sign_in` |
| `GET /api/v1/auth/verify-email` | `lookupVerification` | public |  |  |  |  | `auth.sign_in` |
| `POST /api/v1/auth/verify-email` | `verifyEmail` | public |  |  |  |  | `auth.sign_in` |

#### Account

Chapters: [[sessions-and-jwt]], [[api-keys]], [[mfa-totp]], [[passkeys]], [[appearance-dark-mode]], [[notifications-and-email]], [[fresh-proof-reauth]], [[credential-lifecycle]], [[copy-recipients]]. Routes: 18.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/me` | `getMe` | machine | admin, staff, user | none | none |  | `me.read` |
| `GET /api/v1/me/api-keys` | `listMyAPIKeys` | session | admin, staff, user |  |  |  | `account.api_keys.list_revoke` |
| `POST /api/v1/me/api-keys` | `createMyAPIKey` | session | admin, staff |  |  | always | `account.api_keys.create` |
| `GET /api/v1/me/api-keys/scopes` | `listMyAPIKeyScopes` | session | admin, staff |  |  |  | `account.api_keys.scopes` |
| `DELETE /api/v1/me/api-keys/{id}` | `deleteMyAPIKey` | session | admin, staff, user |  |  |  | `account.api_keys.list_revoke` |
| `PATCH /api/v1/me/email-preferences` | `updateEmailPreferences` | session | admin, staff |  |  |  | `account.email_preferences` |
| `PATCH /api/v1/me/appearance` | `updateAppearance` | session | admin, staff, user |  |  |  | `account.appearance` |
| `POST /api/v1/me/mfa/enroll` | `mfaEnrollStart` | session | admin, staff, user |  |  | always | `account.security` |
| `POST /api/v1/me/mfa/enroll/confirm` | `mfaEnrollConfirm` | session | admin, staff, user |  |  | always | `account.security` |
| `GET /api/v1/me/passkeys` | `listPasskeys` | session | admin, staff, user |  |  |  | `account.security` |
| `POST /api/v1/me/passkeys/register/finish` | `passkeyRegisterFinish` | session | admin, staff, user |  |  | always | `account.security` |
| `POST /api/v1/me/passkeys/register/start` | `passkeyRegisterStart` | session | admin, staff, user |  |  | always | `account.security` |
| `DELETE /api/v1/me/passkeys/{id}` | `deletePasskey` | session | admin, staff, user |  |  | always | `account.security` |
| `PATCH /api/v1/me/password` | `changePassword` | session | admin, staff, user |  |  |  | `account.security` |
| `POST /api/v1/me/reauth` | `reauthenticate` | session | admin, staff, user |  |  |  | `account.reauth` |
| `POST /api/v1/me/sessions/revoke` | `revokeMySessions` | session | admin, staff, user |  |  |  | `account.sessions.revoke` |
| `POST /api/v1/me/cc-link` | `meCCLink` | session | admin, staff, user |  |  |  | `account.cc_link` |
| `POST /api/v1/me/sessions/end-unverified` | `endUnverifiedSessions` | session | admin, staff, user |  |  |  | `account.security` |

#### Catalogue

Chapters: [[cti-classification]]. Routes: 3.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/categories` | `listPublicCategories` | machine | admin, staff, user | tickets:read | tickets:read |  | `catalogue.categories` |
| `GET /api/v1/categories/{id}/types` | `listPublicTypes` | machine | admin, staff, user | tickets:read | tickets:read |  | `catalogue.types` |
| `GET /api/v1/categories/{id}/types/{typeId}/items` | `listPublicItems` | machine | admin, staff, user | tickets:read | tickets:read |  | `catalogue.items` |

#### Reference data

Chapters: [[groups-and-scope]], [[users-and-user-management]], [[ticket-model-and-statuses]], [[tags]]. Routes: 5.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/groups` | `listGroupsForAssignment` | machine | admin, staff | groups:read | groups:read |  | `groups.list` |
| `GET /api/v1/staff` | `listAssignableStaff` | machine | admin, staff | tickets:read | tickets:read |  | `people.staff_list` |
| `GET /api/v1/statuses` | `listStatuses` | machine | admin, staff, user | tickets:read | tickets:read |  | `statuses.counts` |
| `GET /api/v1/tags` | `listActiveTags` | machine | admin, staff | tickets:read | tickets:read |  | `tags.list` |
| `GET /api/v1/users/lookup` | `lookupUsers` | session | admin, staff |  |  |  | `people.lookup` |

#### Tickets

Chapters: [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[followers-and-activity]], [[follow-ups-and-linked-tickets]], [[tags]], [[custom-fields]], [[canned-responses]], [[dashboard]], [[kpi-reports]], [[copy-recipients]]. Routes: 32.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/dashboard` | `getDashboard` | machine | admin, staff, user | tickets:read | tickets:read |  | `dashboard` |
| `GET /api/v1/reports/kpi` | `getKpiReport` | machine | admin, staff | tickets:read | tickets:read |  | `reports.kpi` |
| `GET /api/v1/tickets` | `listTickets` | machine | admin, staff, user | tickets:read | tickets:read |  | `list.own` |
| `POST /api/v1/tickets` | `createTicket` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.create` |
| `GET /api/v1/tickets/fields` | `resolveFieldsForCTI` | machine | admin, staff, user | tickets:read | tickets:read |  | `fields.form` |
| `GET /api/v1/tickets/{id}` | `getTicket` | machine | admin, staff, user | tickets:read | tickets:read |  | `ticket.read` |
| `PATCH /api/v1/tickets/{id}` | `updateTicket` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.read` |
| `GET /api/v1/tickets/{id}/audit` | `listTicketAudit` | machine | admin, staff | tickets:read | tickets:read |  | `ticket.audit` |
| `PUT /api/v1/tickets/{id}/follow` | `followTicket` | session | admin, staff |  |  |  | `ticket.follow` |
| `DELETE /api/v1/tickets/{id}/follow` | `unfollowTicket` | session | admin, staff |  |  |  | `ticket.follow` |
| `GET /api/v1/tickets/{id}/ccs` | `listTicketCCs` | machine | admin, staff, user | tickets:read | tickets:read |  | `ticket.ccs.read` |
| `POST /api/v1/tickets/{id}/ccs` | `addTicketCCs` | session | admin, staff, user |  |  |  | `ticket.ccs.add` |
| `DELETE /api/v1/tickets/{id}/ccs/{ccId}` | `removeTicketCC` | session | admin, staff, user |  |  |  | `ticket.ccs.remove` |
| `GET /api/v1/tickets/{id}/followers` | `listTicketFollowers` | machine | admin, staff | tickets:read | tickets:read |  | `ticket.followers.read` |
| `PUT /api/v1/tickets/{id}/followers/{userId}` | `addTicketFollower` | session | admin, staff |  |  |  | `ticket.followers.write` |
| `DELETE /api/v1/tickets/{id}/followers/{userId}` | `removeTicketFollower` | session | admin, staff |  |  |  | `ticket.followers.write` |
| `GET /api/v1/tickets/{id}/canned-responses` | `listTicketCannedResponses` | machine | admin, staff | tickets:read | tickets:read |  | `ticket.canned_responses` |
| `POST /api/v1/tickets/{id}/close` | `closeTicket` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.close` |
| `GET /api/v1/tickets/{id}/custom-fields` | `listTicketCustomFields` | machine | admin, staff, user | tickets:read | tickets:read |  | `fields.values.read` |
| `PUT /api/v1/tickets/{id}/custom-fields` | `putTicketCustomFields` | machine | admin, staff, user | tickets:write | tickets:write |  | `fields.values.write` |
| `POST /api/v1/tickets/{id}/follow-up` | `createFollowUp` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.follow_up` |
| `GET /api/v1/tickets/{id}/history` | `listStatusHistory` | machine | admin, staff | tickets:read | tickets:read |  | `ticket.history` |
| `GET /api/v1/tickets/{id}/links` | `listLinks` | machine | admin, staff | tickets:read | tickets:read |  | `ticket.links.read` |
| `POST /api/v1/tickets/{id}/links` | `addLink` | machine | admin, staff | tickets:write | tickets:write |  | `ticket.links.write` |
| `DELETE /api/v1/tickets/{id}/links/{targetId}/{linkType}` | `removeLink` | machine | admin, staff | tickets:write | tickets:write |  | `ticket.links.write` |
| `POST /api/v1/tickets/{id}/reopen` | `reopenTicket` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.reopen_closed` |
| `GET /api/v1/tickets/{id}/replies` | `listReplies` | machine | admin, staff, user | tickets:read | tickets:read |  | `ticket.read` |
| `POST /api/v1/tickets/{id}/replies` | `addReply` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.reply.public` |
| `POST /api/v1/tickets/{id}/resolve` | `resolveTicket` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.resolve` |
| `GET /api/v1/tickets/{id}/tags` | `listTicketTags` | machine | admin, staff | tickets:read | tickets:read |  | `ticket.tags` |
| `POST /api/v1/tickets/{id}/tags` | `addTicketTag` | machine | admin, staff | tickets:write | tickets:write |  | `ticket.tags` |
| `DELETE /api/v1/tickets/{id}/tags/{tagId}` | `removeTicketTag` | machine | admin, staff | tickets:write | tickets:write |  | `ticket.tags` |

#### Attachments

Chapters: [[attachment-upload-and-storage]], [[attachment-download-only]], [[attachment-scanning]], [[attachment-reputation]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/tickets/{id}/attachments` | `listAttachments` | machine | admin, staff, user | tickets:read | tickets:read |  | `ticket.attachments.read` |
| `POST /api/v1/tickets/{id}/attachments` | `uploadAttachment` | machine | admin, staff, user | tickets:write | tickets:write |  | `ticket.attach` |
| `GET /api/v1/tickets/{id}/attachments/{attachId}` | `downloadAttachment` | machine | admin, staff, user | tickets:read | tickets:read |  | `ticket.attachments.read` |
| `POST /api/v1/tickets/{id}/attachments/{attachId}/reputation` | `recheckAttachmentReputation` | session | admin, staff |  |  |  | `ticket.reputation_recheck` |

#### Guest

Chapters: [[guest-access]], [[copy-recipients]]. Routes: 10.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `POST /api/v1/guest/follow-up` | `guestFollowUp` | guest |  |  |  |  | `ticket.follow_up` |
| `POST /api/v1/guest/replies` | `guestAddReply` | guest |  |  |  |  | `ticket.reply.public` |
| `POST /api/v1/guest/resend` | `guestResend` | public |  |  |  |  | `guest.resend` |
| `GET /api/v1/guest/ticket` | `guestGetTicket` | guest |  |  |  |  | `ticket.read` |
| `GET /api/v1/guest/ccs` | `guestListCCs` | guest |  |  |  |  | `ticket.ccs.read` |
| `POST /api/v1/guest/ccs` | `guestAddCCs` | guest |  |  |  |  | `ticket.ccs.add` |
| `DELETE /api/v1/guest/ccs/{ccId}` | `guestRemoveCC` | guest |  |  |  |  | `ticket.ccs.remove` |
| `GET /api/v1/guest/fields` | `guestListFields` | public |  |  |  |  | `fields.form` |
| `POST /api/v1/guest/tickets` | `guestCreateTicket` | public |  |  |  |  | `ticket.create` |
| `POST /api/v1/guest/attachments` | `guestUploadAttachment` | guest |  |  |  |  | `ticket.attach` |

#### Audit

Chapters: [[audit]]. Routes: 1.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/audit` | `listAdminAudit` | machine | admin | audit:read | refused |  | `admin.audit` |

#### Admin: Users

Chapters: [[users-and-user-management]], [[passkeys]]. Routes: 8.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/users` | `listUsers` | machine | admin | users:read | refused |  | `admin.users` |
| `POST /api/v1/admin/users` | `createUser` | session | admin |  |  | always | `admin.users.write` |
| `GET /api/v1/admin/users/{id}` | `getUser` | machine | admin | users:read | refused |  | `admin.users` |
| `PATCH /api/v1/admin/users/{id}` | `updateUser` | session | admin |  |  | conditional | `admin.users.write` |
| `DELETE /api/v1/admin/users/{id}` | `deleteUser` | session | admin |  |  |  | `admin.users.write` |
| `GET /api/v1/admin/users/{id}/passkeys` | `adminListPasskeys` | session | admin |  |  |  | `admin.other.session` |
| `DELETE /api/v1/admin/users/{id}/passkeys/{credId}` | `adminDeletePasskey` | session | admin |  |  | always | `admin.users.write` |
| `POST /api/v1/admin/users/{id}/password` | `adminResetPassword` | session | admin |  |  | always | `admin.users.write` |

#### Admin: Groups

Chapters: [[groups-and-scope]], [[cti-linked-groups]]. Routes: 13.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/categories/{id}/groups` | `listGroupsForCategory` | machine | admin | categories:read | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}/types/{typeId}/groups` | `listGroupsForType` | machine | admin | categories:read | refused |  | `admin.other` |
| `GET /api/v1/admin/groups` | `listGroups` | machine | admin | groups:read | refused |  | `admin.other` |
| `POST /api/v1/admin/groups` | `createGroup` | machine | admin | groups:write | refused |  | `admin.other` |
| `GET /api/v1/admin/groups/{id}` | `getGroup` | machine | admin | groups:read | refused |  | `admin.other` |
| `PATCH /api/v1/admin/groups/{id}` | `updateGroup` | machine | admin | groups:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/groups/{id}` | `deleteGroup` | machine | admin | groups:write | refused |  | `admin.other` |
| `GET /api/v1/admin/groups/{id}/members` | `listGroupMembers` | machine | admin | groups:read | refused |  | `admin.other` |
| `POST /api/v1/admin/groups/{id}/members` | `addGroupMember` | session | admin |  |  |  | `admin.other.session` |
| `DELETE /api/v1/admin/groups/{id}/members/{userId}` | `removeGroupMember` | session | admin |  |  |  | `admin.other.session` |
| `GET /api/v1/admin/groups/{id}/scopes` | `listGroupScopes` | machine | admin | groups:read | refused |  | `admin.other` |
| `POST /api/v1/admin/groups/{id}/scopes` | `addGroupScope` | session | admin |  |  |  | `admin.other.session` |
| `DELETE /api/v1/admin/groups/{id}/scopes` | `removeGroupScope` | session | admin |  |  |  | `admin.other.session` |

#### Admin: Catalogue

Chapters: [[cti-classification]], [[custom-fields]]. Routes: 31.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/categories` | `listCategories` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/categories` | `createCategory` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}` | `getCategory` | machine | admin | categories:read | refused |  | `admin.other` |
| `PATCH /api/v1/admin/categories/{id}` | `updateCategory` | machine | admin | categories:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/categories/{id}` | `deleteCategory` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}/fields` | `listCategoryFieldAssignments` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/categories/{id}/fields` | `createCategoryFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/categories/{id}/fields/{assignmentId}` | `updateCategoryFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/categories/{id}/fields/{assignmentId}` | `deleteCategoryFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}/types` | `listTypes` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/categories/{id}/types` | `createType` | machine | admin | categories:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/categories/{id}/types/{typeId}` | `updateType` | machine | admin | categories:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/categories/{id}/types/{typeId}` | `deleteType` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}/types/{typeId}/fields` | `listTypeFieldAssignments` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/categories/{id}/types/{typeId}/fields` | `createTypeFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}` | `updateTypeFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/categories/{id}/types/{typeId}/fields/{assignmentId}` | `deleteTypeFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}/types/{typeId}/items` | `listItems` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/categories/{id}/types/{typeId}/items` | `createItem` | machine | admin | categories:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}` | `updateItem` | machine | admin | categories:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}` | `deleteItem` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields` | `listItemFieldAssignments` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields` | `createItemFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}` | `updateItemFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/categories/{id}/types/{typeId}/items/{itemId}/fields/{assignmentId}` | `deleteItemFieldAssignment` | machine | admin | categories:write | refused |  | `admin.other` |
| `GET /api/v1/admin/custom-fields` | `listFieldDefs` | machine | admin | categories:read | refused |  | `admin.other` |
| `POST /api/v1/admin/custom-fields` | `createFieldDef` | machine | admin | categories:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/custom-fields/{id}` | `updateFieldDef` | machine | admin | categories:write | refused |  | `admin.other` |
| `PUT /api/v1/admin/custom-fields/order` | `reorderFieldDefs` | session | admin |  |  |  | `admin.other.session` |
| `GET /api/v1/admin/custom-fields/{id}/assignments` | `listFieldDefPlacements` | session | admin |  |  |  | `admin.other.session` |
| `GET /api/v1/admin/custom-fields/{id}/usage` | `getFieldDefUsage` | session | admin |  |  |  | `admin.other.session` |

#### Admin: SLA

Chapters: [[sla-tracking]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/sla/policies` | `listSLAPolicies` | machine | admin | sla:read | refused |  | `admin.other` |
| `POST /api/v1/admin/sla/policies` | `createSLAPolicy` | machine | admin | sla:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/sla/policies/{id}` | `updateSLAPolicy` | machine | admin | sla:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/sla/policies/{id}` | `deleteSLAPolicy` | machine | admin | sla:write | refused |  | `admin.other` |

#### Admin: Statuses

Chapters: [[ticket-model-and-statuses]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/statuses` | `adminListStatuses` | machine | admin | settings:read | refused |  | `admin.settings.read` |
| `POST /api/v1/admin/statuses` | `createStatus` | session | admin |  |  |  | `admin.settings.write` |
| `PATCH /api/v1/admin/statuses/{id}` | `updateStatus` | session | admin |  |  |  | `admin.settings.write` |
| `DELETE /api/v1/admin/statuses/{id}` | `deleteStatus` | session | admin |  |  |  | `admin.settings.write` |

#### Admin: Settings

Chapters: [[settings]], [[branding-and-site-icon]], [[post-upgrade-wizard]]. Routes: 11.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/security-warnings` | `getSecurityWarnings` | machine | admin | settings:read | refused |  | `admin.settings.read` |
| `GET /api/v1/admin/post-upgrade` | `getPostUpgrade` | machine | admin | settings:read | refused |  | `admin.settings.read` |
| `GET /api/v1/admin/settings` | `getSettings` | machine | admin | settings:read | refused |  | `admin.settings.read` |
| `PATCH /api/v1/admin/settings` | `updateSettings` | session | admin |  |  | conditional | `admin.settings.write` |
| `GET /api/v1/admin/settings/policy` | `getSettingsPolicy` | machine | admin | settings:read | refused |  | `admin.settings.read` |
| `GET /api/v1/admin/settings/icon` | `getSiteIcon` | machine | admin | settings:read | refused |  | `admin.settings.read` |
| `POST /api/v1/admin/settings/icon` | `uploadSiteIcon` | session | admin |  |  |  | `admin.settings.write` |
| `PATCH /api/v1/admin/settings/icon` | `updateSiteIcon` | session | admin |  |  |  | `admin.settings.write` |
| `DELETE /api/v1/admin/settings/icon` | `deleteSiteIcon` | session | admin |  |  |  | `admin.settings.write` |
| `POST /api/v1/admin/settings/logo` | `uploadLogo` | session | admin |  |  |  | `admin.settings.write` |
| `DELETE /api/v1/admin/settings/logo` | `deleteLogo` | session | admin |  |  |  | `admin.settings.write` |

#### Admin: Single sign-on

Chapters: [[saml]], [[oidc]], [[idp-lockout-guard]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/oidc` | `getOIDCConfig` | session | admin |  |  |  | `admin.sso.read` |
| `PUT /api/v1/admin/oidc` | `saveOIDCConfig` | session | admin |  |  | always | `admin.sso.write` |
| `GET /api/v1/admin/saml` | `getSAMLConfig` | session | admin |  |  |  | `admin.sso.read` |
| `PUT /api/v1/admin/saml` | `saveSAMLConfig` | session | admin |  |  | always | `admin.sso.write` |

#### Admin: Plugins

Chapters: [[plugins-stub]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/plugins` | `listPlugins` | machine | admin | plugins:read | refused |  | `admin.other` |
| `POST /api/v1/admin/plugins` | `installPlugin` | session | admin |  |  |  | `admin.other.session` |
| `PATCH /api/v1/admin/plugins/{id}` | `updatePlugin` | machine | admin | plugins:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/plugins/{id}` | `uninstallPlugin` | machine | admin | plugins:write | refused |  | `admin.other` |

#### Admin: Credentials

Chapters: [[api-keys]], [[oauth-clients-and-service-users]]. Routes: 8.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/api-keys` | `listAPIKeys` | machine | admin | credentials:read | refused |  | `admin.credentials` |
| `POST /api/v1/admin/api-keys` | `createAPIKey` | session | admin |  |  | always | `admin.credentials.session` |
| `DELETE /api/v1/admin/api-keys/{id}` | `deleteAPIKey` | machine | admin | credentials:write | refused |  | `admin.credentials` |
| `GET /api/v1/admin/oauth-clients` | `listOAuthClients` | machine | admin | credentials:read | refused |  | `admin.credentials` |
| `POST /api/v1/admin/oauth-clients` | `createOAuthClient` | session | admin |  |  | always | `admin.credentials.session` |
| `POST /api/v1/admin/oauth-clients/{id}/rotate-secret` | `rotateOAuthClientSecret` | session | admin |  |  | always | `admin.credentials.session` |
| `DELETE /api/v1/admin/oauth-clients/{id}` | `deleteOAuthClient` | session | admin |  |  |  | `admin.credentials.session` |
| `GET /api/v1/admin/scopes` | `listScopes` | machine | admin | credentials:read | refused |  | `admin.credentials` |

#### Admin: Email templates

Chapters: [[email-templates]]. Routes: 6.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/email-templates` | `listEmailTemplates` | session | admin |  |  |  | `admin.other.session` |
| `GET /api/v1/admin/email-templates/{name}` | `getEmailTemplate` | session | admin |  |  |  | `admin.other.session` |
| `PUT /api/v1/admin/email-templates/{name}` | `saveEmailTemplate` | session | admin |  |  | always | `admin.other.session` |
| `DELETE /api/v1/admin/email-templates/{name}` | `revertEmailTemplate` | session | admin |  |  |  | `admin.other.session` |
| `POST /api/v1/admin/email-templates/{name}/preview` | `previewEmailTemplate` | session | admin |  |  |  | `admin.other.session` |
| `POST /api/v1/admin/email-templates/{name}/test` | `testEmailTemplate` | session | admin |  |  |  | `admin.other.session` |

#### Admin: Webhooks

Chapters: [[webhooks]]. Routes: 7.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/webhooks` | `listWebhooks` | machine | admin | webhooks:read | refused |  | `admin.webhooks.read` |
| `POST /api/v1/admin/webhooks` | `createWebhook` | session | admin |  |  | always | `admin.webhooks.create` |
| `PATCH /api/v1/admin/webhooks/{id}` | `updateWebhook` | session | admin |  |  | conditional | `admin.webhooks.update` |
| `DELETE /api/v1/admin/webhooks/{id}` | `deleteWebhook` | machine | admin | webhooks:write | refused |  | `admin.webhooks.delete` |
| `POST /api/v1/admin/webhooks/{id}/reapprove` | `reapproveWebhook` | session | admin |  |  | always | `admin.webhooks.reapprove` |
| `GET /api/v1/admin/webhooks/{id}/deliveries` | `listWebhookDeliveries` | machine | admin | webhooks:read | refused |  | `admin.webhooks.read` |
| `POST /api/v1/admin/webhooks/{id}/deliveries/{delivery}/redeliver` | `redeliverWebhook` | machine | admin | tickets:read, webhooks:write | refused |  | `admin.webhooks.redeliver` |

#### Admin: Tags

Chapters: [[tags]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/tags` | `adminListTags` | machine | admin | tags:read | refused |  | `admin.other` |
| `POST /api/v1/admin/tags` | `adminCreateTag` | machine | admin | tags:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/tags/{id}` | `adminDeleteTag` | machine | admin | tags:write | refused |  | `admin.other` |
| `POST /api/v1/admin/tags/{id}/restore` | `adminRestoreTag` | machine | admin | tags:write | refused |  | `admin.other` |

#### Admin: Canned responses

Chapters: [[canned-responses]]. Routes: 4.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/canned-responses` | `adminListCannedResponses` | machine | admin | canned_responses:read | refused |  | `admin.other` |
| `POST /api/v1/admin/canned-responses` | `adminCreateCannedResponse` | machine | admin | canned_responses:write | refused |  | `admin.other` |
| `PATCH /api/v1/admin/canned-responses/{id}` | `adminUpdateCannedResponse` | machine | admin | canned_responses:write | refused |  | `admin.other` |
| `DELETE /api/v1/admin/canned-responses/{id}` | `adminDeleteCannedResponse` | machine | admin | canned_responses:write | refused |  | `admin.other` |

#### MCP connections

Chapters: [[mcp-connections]]. Routes: 6.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `POST /api/v1/connect/request` | `connectRequest` | public |  |  |  |  | `mcp.connect.request` |
| `POST /api/v1/connect/approve` | `connectApprove` | session | admin, staff, user |  |  | always | `mcp.connect` |
| `POST /api/v1/connect/deny` | `connectDeny` | public |  |  |  |  | `mcp.connect.request` |
| `GET /api/v1/me/connections` | `listMyConnections` | session | admin, staff, user |  |  |  | `account.connections` |
| `DELETE /api/v1/me/connections` | `deleteMyConnections` | session | admin, staff, user |  |  |  | `account.connections` |
| `DELETE /api/v1/me/connections/{id}` | `deleteMyConnection` | session | admin, staff, user |  |  |  | `account.connections` |

#### Admin: MCP connections

Chapters: [[mcp-connections]]. Routes: 5.

| Route | operationId | Class | Roles | API key scopes | OAuth client scopes | Step-up | Door |
|---|---|---|---|---|---|---|---|
| `GET /api/v1/admin/connections` | `adminListConnections` | session | admin |  |  |  | `admin.connections` |
| `DELETE /api/v1/admin/connections` | `adminDeleteConnections` | session | admin |  |  | always | `admin.connections` |
| `GET /api/v1/admin/users/{id}/connections` | `adminListUserConnections` | session | admin |  |  |  | `admin.connections` |
| `DELETE /api/v1/admin/users/{id}/connections` | `adminDeleteUserConnections` | session | admin |  |  | always | `admin.connections` |
| `DELETE /api/v1/admin/users/{id}/connections/{grantId}` | `adminDeleteUserConnection` | session | admin |  |  | always | `admin.connections` |

#### Variant keys

The 53 `RouteCaps` keys that name a route called a particular way, and the capabilities each
exercises (the first is its door). Listed from `capability.RouteCaps`. (src: backend/internal/domain/capability/routes.go#RouteCaps) This table gives what each variant exercises, not the request that makes it (the suffixes such as `#second` and `#target_out` are suggestive only); the request each variant sends is built by `parityBuild` (src: backend/internal/server/parity_bodies_test.go#parityBuild); how the plan uses the keys is in [[parity-matrix]].

| Variant key | Capabilities |
|---|---|
| `DELETE /api/v1/admin/api-keys/{id}#other_key` | `admin.credentials.session` |
| `DELETE /api/v1/guest/ccs/{ccId}#other` | `ticket.ccs.remove` |
| `DELETE /api/v1/tickets/{id}/ccs/{ccId}#other` | `ticket.ccs.remove` |
| `GET /api/v1/admin/audit#?credential_id=x` | `admin.audit` |
| `GET /api/v1/admin/audit#?via=bogus` | `admin.audit` |
| `GET /api/v1/tickets#?assignee_group_id=other` | `list.group_not_member` |
| `GET /api/v1/tickets#?item_id=` | `catalogue.items` |
| `GET /api/v1/tickets#?limit=0` | `list.paging` |
| `GET /api/v1/tickets#?limit=1000` | `list.paging` |
| `GET /api/v1/tickets#?reporter_id=x` | `list.reporter_id` |
| `GET /api/v1/tickets#?requester=x` | `list.requester_search` |
| `GET /api/v1/tickets#?scope=all` | `list.all` |
| `GET /api/v1/tickets#?scope=assigned_to_me` | `list.queues` |
| `GET /api/v1/tickets#?scope=unassigned` | `list.available` |
| `GET /api/v1/tickets#?scope=visible` | `list.own` |
| `PATCH /api/v1/tickets/{id}#assignee` | `ticket.assign` |
| `PATCH /api/v1/tickets/{id}#clear_assignee` | `ticket.assign` |
| `PATCH /api/v1/tickets/{id}#cti` | `ticket.reclassify` |
| `PATCH /api/v1/tickets/{id}#priority` | `ticket.priority` |
| `PATCH /api/v1/tickets/{id}#status` | `ticket.status` |
| `POST /api/v1/auth/oauth/token#wrong_secret` | `auth.oauth_token` |
| `POST /api/v1/guest/attachments#closed` | `ticket.attach` |
| `POST /api/v1/guest/attachments#expired` | `ticket.attach` |
| `POST /api/v1/guest/follow-up#second` | `ticket.follow_up` |
| `POST /api/v1/guest/replies#closed` | `ticket.reply.public` |
| `POST /api/v1/guest/replies#expired` | `ticket.reply.public` |
| `POST /api/v1/guest/replies#internal` | `ticket.reply.internal` |
| `POST /api/v1/guest/tickets#item` | `ticket.create.item` |
| `POST /api/v1/guest/tickets#priority` | `ticket.create.priority` |
| `POST /api/v1/guest/tickets#type` | `ticket.create.type` |
| `POST /api/v1/tickets#cc` | `ticket.create.cc` |
| `POST /api/v1/tickets#cc_can_reply` | `ticket.ccs.grant_reply` |
| `POST /api/v1/tickets#hidden_field` | `fields.values.at_create` |
| `POST /api/v1/tickets#item` | `ticket.create.item`, `ticket.create.type` |
| `POST /api/v1/tickets#on_behalf_email` | `ticket.create.on_behalf` |
| `POST /api/v1/tickets#on_behalf_id` | `ticket.create.on_behalf` |
| `POST /api/v1/tickets#phone` | `ticket.create.phone` |
| `POST /api/v1/tickets#plain` | `ticket.create` |
| `POST /api/v1/tickets#priority` | `ticket.create.priority` |
| `POST /api/v1/tickets/{id}/attachments#closed` | `ticket.attach` |
| `POST /api/v1/tickets/{id}/attachments#expired` | `ticket.attach` |
| `POST /api/v1/tickets/{id}/ccs#can_reply` | `ticket.ccs.grant_reply` |
| `POST /api/v1/tickets/{id}/follow-up#second` | `ticket.follow_up` |
| `POST /api/v1/tickets/{id}/links#resolve_as_duplicate` | `ticket.links.write`, `ticket.resolve` |
| `POST /api/v1/tickets/{id}/links#target_out` | `ticket.links.write` |
| `POST /api/v1/tickets/{id}/replies#closed` | `ticket.reply.public` |
| `POST /api/v1/tickets/{id}/replies#expired` | `ticket.reply.public` |
| `POST /api/v1/tickets/{id}/replies#internal` | `ticket.reply.internal` |
| `POST /api/v1/tickets/{id}/replies#public` | `ticket.reply.public` |
| `POST /api/v1/tickets/{id}/replies#silent` | `ticket.reply.silent` |
| `PUT /api/v1/tickets/{id}/custom-fields#form_field` | `fields.values.write` |
| `PUT /api/v1/tickets/{id}/custom-fields#hidden_field` | `fields.values.write` |
| `PUT /api/v1/tickets/{id}/custom-fields#non_field` | `fields.values.write` |

#### Body capabilities of base keys

Fourteen base keys carry capabilities after their door; every other base key has its door only. Listed from `capability.RouteCaps`. (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/routes.go#BodyCaps)

| Route key | Door | Body capabilities |
|---|---|---|
| `GET /api/v1/admin/audit` | `admin.audit` | `audit.requester_names` |
| `GET /api/v1/categories` | `catalogue.categories` | `catalogue.archived` |
| `GET /api/v1/categories/{id}/types` | `catalogue.types` | `catalogue.archived` |
| `GET /api/v1/categories/{id}/types/{typeId}/items` | `catalogue.items` | `catalogue.archived` |
| `GET /api/v1/tickets` | `list.own` | `list.default_scope`, `list.paging` |
| `GET /api/v1/tickets/{id}` | `ticket.read` | `ticket.staff_view` |
| `GET /api/v1/tickets/{id}/audit` | `ticket.audit` | `ticket.audit.diff`, `ticket.audit.follow`, `audit.requester_names` |
| `GET /api/v1/tickets/{id}/ccs` | `ticket.ccs.read` | `ticket.ccs.account_state` |
| `GET /api/v1/tickets/{id}/history` | `ticket.history` | `audit.requester_names` |
| `GET /api/v1/tickets/{id}/replies` | `ticket.read` | `ticket.internal_notes.read` |
| `POST /api/v1/guest/replies` | `ticket.reply.public` | `ticket.reply.internal` |
| `POST /api/v1/guest/tickets` | `ticket.create` | `ticket.create.type`, `ticket.create.item`, `ticket.create.priority`, `fields.values.at_create` |
| `POST /api/v1/tickets` | `ticket.create` | `text.default_format` |
| `POST /api/v1/tickets/{id}/replies` | `ticket.reply.public` | `text.default_format` |

#### Routes outside the `/api` router

| Mount | Paths | Note |
|---|---|---|
| OAuth router | the nine paths of rule 11 | [[oauth-and-well-known]] |
| MCP handler | `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` | [[mcp-server]], [[mcp-tools]] |
| Single-page app | every other path | [[routing-and-guards]] |

### MCP tools

Not applicable here: the tools and their REST twins are in [[mcp-tools]].

### UI

Not applicable: this note lists server routes. The app's own routes are in [[routing-and-guards]].

## Configuration

The router reads no setting to decide which routes exist. Some routes answer `404` while a
setting is off (the guest routes while `guest_submission_enabled` is off, the OAuth routes while
MCP connections are not effective); those are in [[guest-access]] and [[mcp-connections]].

## Events and audit

Not applicable: routing raises no event and writes no audit entry.

## Security notes

- The route policy is a measured table, not a hand-kept list: a route that is opened to a
  machine credential, or loses its step-up, without a matching row change fails the build
  (rule 3). See [[adr-0017-route-policy-table]].
- Role, MFA, scope and step-up gates are attached per route or per sub-router, never by the root chain (the root chain's origin guard and per-actor write limit are request policy, not who-may-call gates), so the route lookup
  runs before them outside the gated sub-routers (edge case 4). See [[request-lifecycle]].
- The OAuth router and the single-page app are outside the `/api` origin guard and read no
  session; see [[oauth-and-well-known]] and [[request-policy]].

## Tests that pin it

- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: the policy table equals the router, both ways.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts`: 21 always and 3 conditional.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_NamesRealScopes`: every scope is real.
- `backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy`: doors agree with classes.
- `backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap`: every route and tool has a capability.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute`: OpenAPI and router agree on routes and handlers.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter`: OpenAPI roles, MFA and security agree with the router.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes`: the root OAuth operations.
- `backend/internal/server/oauth_server_test.go#TestRootMux_Paths`: the root mux mounts.

## Rebuild checklist

- [x] C1 n/a: no table
- [x] C2 every route listed with method, path, operationId and its door capability
- [x] C3 MCP tools: see [[mcp-tools]]
- [x] C4 no settings decide routing; the 404-while-off routes are linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 n/a: no events or audit
- [x] C7 n/a: server routes only
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0017-route-policy-table]], [[adr-0015-capability-table]], [[adr-0016-parity-matrix-contract]]
- [x] C10 open questions flagged
- [x] C11 the route list, classes, scopes and doors are stated here
- [x] API: every OpenAPI tag maps to a chapter (the "Chapters" line under each tag)

## Open questions

- No test pins the route total (218), the class totals (28, 7, 77, 106), the OAuth-admitted
  count (37), the `RouteCaps` total (271) or its variant count (53), or the OpenAPI operation
  count (226) as numbers. The equality tests hold each table to the router, so adding a route
  by decision changes these counts without a count test failing. The step-up counts are pinned
  (rule 6). (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts)

> [!question] DESIGN.md "Credential Scopes", the `users` row, says the scope covers "Reading
> users, and the requester lookup (`GET /users/lookup`, #444). **Read only for keys:** keys
> can't write users, so `users:write` is no longer offered by the catalogue or the pickers (it
> still parses, so a stored key or a script that names it keeps working, and it opens nothing)".
> The code serves
> `GET /api/v1/users/lookup` with class `session` and no API key scope or OAuth client scope
> (`routePolicy`), and the comment in `ScopesForRole` reads: "No users:read. GET /users/lookup, the
> one staff-reachable route that needed it (#514), is session-only since #290: keys have no user
> lookup. A key files for someone with reporter_email."
> (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/server/route_policy_test.go#routePolicy)

> [!question] The comment above `TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes` reads: "The endpoints the spec documents outside /api are the ones OAuthHandler serves,
> no more and no fewer: specOnlyRoutes would otherwise let the spec describe a
> route that does not exist. The /mcp/ form of the protected resource metadata
> is the same document as /mcp's, which a path of the spec (no trailing slash)
> cannot spell, so both walk to one key." The comment on `handleProtectedResource` reads: "handleProtectedResource serves RFC 9728 metadata. Claude requires the
> resource to equal the URL the person entered, path included, so each of the
> four documents names its own (suffix is "" for the root document, which names
> the origin). Everything comes from BASE_URL, never from Host." The code registers `/mcp/` with the suffix `/mcp/`, so its `resource` is the issuer followed by `/mcp/`, and differs from `/mcp`'s (rule 11), as `TestMetadata_ResourceFollowsPath` pins.
> (src: backend/internal/server/oauth_metadata.go#Server.handleProtectedResource) (src: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RootEndpointsAreWhatOAuthHandlerServes) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_ResourceFollowsPath)
