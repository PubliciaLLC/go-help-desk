---
title: Authentication methods and scopes
type: note
area: api
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/connection.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/domain/auth/scope.go
  - backend/internal/domain/capability/tools.go
  - backend/internal/domain/connection/rules.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_oauth_token.go
design_sections:
  - Authentication Methods
  - Credential Scopes
migrations: []
openapi_tags: []
aliases: [scopes, authorization header, credential schemes]
---
# Authentication methods and scopes

How a program proves who it is to the REST API and to MCP, as the API sees it: the headers and
cookie each method sends, what actor each produces, and the scope model that narrows a machine
credential. It is for client authors and for anyone adding a route that a key may call. How each
credential is made, stored and revoked is in the feature chapters linked below.

**Spec:** `DESIGN.md`, sections "Authentication Methods" and "Credential Scopes". This note maps
the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the five ways a request carries a credential; the order the authenticators run; the actor
each yields; the scope catalogue, its parsing and matching rules; the role ceilings; how a route
asks for a scope; the parameter scope; the tool scopes; how many routes need each scope.

Out, and where it lives: every sign-in method and the session lifecycle ([[authn-overview]],
[[sessions-and-jwt]]); API key issue, expiry and revocation ([[api-keys]]); OAuth clients and
service users ([[oauth-clients-and-service-users]]); MCP connection tokens and their flow
([[mcp-connections]], [[oauth-and-well-known]]); guest links ([[guest-access]]); fresh proof
([[fresh-proof-reauth]]); which route needs which scope, route by route ([[route-map]]).

## Concepts

- **Machine credential**: an API key, an OAuth client token or an MCP connection token; the actor has `Machine` true. See [[glossary#Machine credential]]. (src: backend/internal/middleware/auth.go#Actor.Machine)
- **Scope**: `resource:action` with action `read` or `write`. See [[glossary#Scope]]. (src: backend/internal/domain/auth/scope.go#Scope)
- **Session**: the browser's cookie-backed sign-in; it carries no scopes. See [[sessions-and-jwt]].
- **Role ceiling**: the most scopes a key owned by a role may carry. (src: backend/internal/domain/auth/scope.go#ScopesForRole)
- Also: [[glossary#API key]], [[glossary#OAuth client]], [[glossary#Connection token]], [[glossary#Guest]], [[glossary#DenyMachineCredentials]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `sessions` | the row a session cookie names | [[data-identity-and-sessions#sessions]] |
| `api_keys` | `hashed_token`, `scopes`, `expires_at`, owner | [[data-credentials#api_keys]] |
| `oauth_clients` | `client_id`, hashed secret, `scopes`, service user | [[data-credentials#oauth_clients]] |
| `oauth_tokens` | connection tokens and their `scopes` | [[data-mcp-connections#oauth_tokens]] |
| `guest_access_tokens` | guest links | [[data-instance-and-misc#guest_access_tokens]] |

## Rules

### Methods and their order

1. A request can carry a credential in five ways: the session cookie; `Authorization: ApiKey <token>`; `Authorization: Bearer <jwt>` (an OAuth client's token); `Authorization: Bearer ghd_at_...` (an MCP connection token, on the MCP routes only); and `Authorization: Guest <token>` (a guest link, on the seven guest-token routes only: `GET /api/v1/guest/ticket`, `GET /api/v1/guest/ccs`, `DELETE /api/v1/guest/ccs/{ccId}`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, `POST /api/v1/guest/ccs`). A sixth place a credential travels is `Authorization: Basic` on the form request to `POST /api/v1/auth/oauth/token`, which carries the client id and secret for the client-credentials grant and authenticates no API request (see [[error-codes]], rule 4). The scheme prefixes are compared case-sensitively, with one space. (src: backend/internal/middleware/auth.go#apiKeyScheme) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/guestauth.go#GuestAuth) (spec: DESIGN.md, section "Authentication Methods")
2. On `/api/` the authenticators run in the order `SessionAuth`, `APIKeyAuth`, `BearerAuth`; on the MCP routes `ConnectionAuth` runs after them. Each one does nothing when an earlier one has set an actor. None of them refuses a bad credential: a credential that does not verify leaves the request anonymous, and the route's gate answers `401`. After them (on `/api/` before routing, on the MCP chain after `mcpChallenge` and before `RequireRole`), `CleanupOnlyGate` answers a restricted session `403 mfa_cleanup_required` on every route outside its allow-list; see [[authn-overview#Rules]] rule 27. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth)
3. A request whose `Authorization` header starts `ApiKey ` or `Bearer ` is never authenticated by the session cookie, even a valid one; any other scheme (a proxy's `Basic`) leaves the session alone. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession) (spec: DESIGN.md, section "Authentication Methods")
4. An API key is looked up by the SHA-256 of the text after `ApiKey `. A lookup that fails is a `500 internal_error` (logged), not no actor. It yields no actor when the key does not exist or its owner is gone, the key has expired, the owner is not active, or the owner's role has an empty role ceiling (a requester). Otherwise the actor is the owner, at the owner's role, with `MFAPassed` true, `Machine` true, the key's scopes and the key's id. (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough)
5. An OAuth client token is an HS256 JWT verified with the server's JWT key. It yields no actor when it does not verify, the client is not found or its user is gone (a lookup that fails is a `500`), the token's secret version differs from the client's current one (a token with no version is accepted until it expires), or the client's user is not active or is not a service account. Otherwise the actor is the service user, at its stored role, with `MFAPassed` true, `Machine` true, the token's scopes, and the client's id (`ClientID`) and row id (`OAuthClientRowID`). (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
6. A connection token (`ghd_at_` or `ghd_rt_` after `Bearer `) is read by `ConnectionAuth` only, which sits on the MCP chain only; a refused token sets no actor, so the answer is the `401` of the role gate, with the same body as no credential; while connections are on, its `WWW-Authenticate` challenge also says `error="invalid_token"`, which tells a client to refresh; while connections are off every connection token is refused and the `401` carries no challenge at all. A fault reading the store or the connections switch is `500 internal_error`. On a `/api/v1` route nothing accepts one, so it answers as no credential. (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute) (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_EveryRefusalIsTheSame401)
7. A guest link is read by `GuestAuth` on the guest-token routes only; every failure (no `Guest ` prefix, empty, unknown, expired, rotated away) is one byte-identical `404 not_found`. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/guestauth.go#guestNotFound) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical)
8. Every machine credential counts as having passed MFA (`MFAPassed` true), so `RequireMFA` never refuses one, and none is ever restricted: `Actor.CleanupOnly` is set by `SessionAuth` only, so the cleanup gate passes it. (src: backend/internal/middleware/auth.go#Actor.CleanupOnly) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth)

### Scopes

9. The scope resources are 13: `tickets`, `users`, `groups`, `categories`, `tags`, `canned_responses`, `sla`, `settings`, `plugins`, `webhooks`, `credentials`, `audit` and `requester_search`. (src: backend/internal/domain/auth/scope.go#resources) (spec: DESIGN.md, section "Credential Scopes")
10. The catalogue offers 22 scopes: `read` for all 13 resources, and `write` for nine (every resource except `audit` and `requester_search`, which have no write, and `users` and `settings`, whose write is no longer offered). (src: backend/internal/domain/auth/scope.go#All) (src: backend/internal/domain/auth/scope.go#offeredWritable) (spec: DESIGN.md, section "Credential Scopes")
11. `ParseScope` accepts `resource:action` for a known resource with action `read` or `write`, and also accepts `users:write` and `settings:write`, so a stored credential that names them still parses. It refuses `audit:write`, `requester_search:write`, an unknown resource, any other action and a string without a colon; there is no wildcard, so `*` and `tickets:*` are refused. (src: backend/internal/domain/auth/scope.go#ParseScope) (test: backend/internal/domain/auth/scope_test.go#TestParseScope)
12. `Allows` grants a required scope when a granted scope has the same resource and either the same action or `write`; a granted scope that does not parse is ignored, so a stored `audit:write` grants nothing, not even `audit:read`. An empty list grants nothing. (src: backend/internal/domain/auth/scope.go#Allows) (test: backend/internal/domain/auth/scope_test.go#TestAllows) (spec: DESIGN.md, section "Credential Scopes")
13. A route asks for a scope with `RequireScope` or `RequireResource`, after its role gate. `RequireResource` takes the action from the method: `GET` and `HEAD` need `read`, every other method `write`. With no actor the gate answers `401 unauthorized`; a session passes without a scope check; a machine credential without the scope gets `403 insufficient_scope` "this credential does not carry the <scope> scope". (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#RequireResource) (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
14. `DenyMachineCredentials` refuses every machine credential with `403 session_required` ("this action requires a signed-in session, not an API key or OAuth client"), and a request with no actor with `401`. It guards the routes that change how an account authenticates, the user writes, and the routes the [[route-map]] classes as `session`. The two SSO configuration reads, `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc`, are among those: they are session only, as their writes are, with the door `admin.sso.read`. A key that holds `settings:read` is refused them with `403 session_required`; a key without it is refused first by the resource gate with `403 insufficient_scope`. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/middleware/auth.go#SessionRequiredMessage) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/capability/caps.go#AdminSSORead) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute)
15. The role ceiling is all 22 offered scopes for `admin`; `tickets:read`, `tickets:write`, `groups:read` and `requester_search:read` for `staff`; nothing for `user`. A key is created only with scopes inside its owner's ceiling, and an OAuth client only with scopes inside the `staff` ceiling (its service user is made staff); an empty list is `400 scopes_required` and a scope outside is `400 invalid_scope`. (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/domain/auth/scope.go#WithinRole) (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient) (test: backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_MatchTheRouter)
16. `requester_search:read` gates the free-text `requester` filter on `GET /api/v1/tickets` and on the `list_tickets` tool, not a route: the list door refuses a machine credential without it with `403 insufficient_scope`. Over MCP the same refusal is a tool error that carries the words, not a `403`. No other scope implies it. (src: backend/internal/domain/ticket/filter.go#FilterError) (src: backend/internal/domain/auth/scope.go#ResourceRequesterSearch) (spec: DESIGN.md, section "Credential Scopes")
17. Each MCP tool names one scope a machine credential must hold: the six read tools `tickets:read`, the five write tools `tickets:write`. A session is not asked. See [[mcp-tools]]. (src: backend/internal/domain/capability/tools.go#ToolScopes) (spec: DESIGN.md, section "Credential Scopes")
18. A connection may be granted only `tickets:read` and `tickets:write`. (src: backend/internal/domain/connection/rules.go#Grantable)
19. An OAuth client's token carries the client's scopes, or the subset the token request names in `scope` (space-separated); a named scope the client does not hold is `400 invalid_scope`, and the token's scopes are fixed for its hour. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials)
20. Only `GET /api/v1/me` admits a machine credential that holds no scope. (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (spec: DESIGN.md, section "Credential Scopes")

## Edge cases

1. A key with `tickets:read` creates a ticket: `403 insufficient_scope` "this credential does not carry the tickets:write scope". (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
2. A request with a valid session cookie and an `ApiKey` header for an unknown key: anonymous, so a gated route answers `401`. (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderDoesNotReadTheSession)
3. A connection token sent to a REST route: answered as no credential. (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute)
4. A key with a wildcard or malformed scope lists no MCP tool. (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
5. A key owned by a requester that got past the lifecycle deletes: it authenticates nobody. (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody)

## Flows

```mermaid
flowchart TD
    Q["Request with credential"] --> S{"SessionAuth: cookie, and no ApiKey or Bearer header?"}
    S -->|actor| D["Route gates"]
    S -->|no| K{"APIKeyAuth: ApiKey header verifies?"}
    K -->|actor| D
    K -->|no| B{"BearerAuth: Bearer JWT verifies, client and service user live?"}
    B -->|actor| D
    B -->|no| C{"MCP chain only: ConnectionAuth, ghd_at_ token live?"}
    C -->|actor| D
    C -->|no| D
    D --> G{"CleanupOnlyGate: restricted session, route not allowed?"}
    G -->|yes| GC["403 mfa_cleanup_required"]
    G -->|no| R{"RequireRole"}
    R -->|no actor| U["401 unauthorized"]
    R -->|wrong role| F["403 forbidden"]
    R --> M{"Machine credential?"}
    M -->|no| H["Handler"]
    M -->|yes| X{"Route scope held, and route not session-only?"}
    X -->|no| I["403 insufficient_scope or session_required"]
    X -->|yes| H
```

Caption: the order the authenticators run and the gates that use what they set. The guest
scheme is read only on the guest-token routes. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/middleware/auth.go#RequireScope)

## Interfaces

### REST

How many `machine` routes need each scope from an API key, counted from `routePolicy` (the
smallest set the router admits). `tickets:read` and `webhooks:write` together are needed by one
route, webhook redelivery. `requester_search:read`, `users:write` and `settings:write` are needed
by no route. (src: backend/internal/server/route_policy_test.go#routePolicy)

| Scope | Routes |
|---|---|
| `tickets:read` | 22, plus redelivery |
| `categories:write` | 20 |
| `tickets:write` | 13 |
| `categories:read` | 10 |
| `settings:read` | 6 |
| `groups:read` | 5 |
| `tags:write`, `sla:write`, `groups:write`, `credentials:read`, `canned_responses:write` | 3 each |
| `webhooks:read`, `users:read`, `plugins:write` | 2 each |
| `webhooks:write` | 1, plus redelivery |
| `tags:read`, `sla:read`, `plugins:read`, `credentials:write`, `canned_responses:read`, `audit:read` | 1 each |
| none | 1 (`GET /api/v1/me`) |

`GET /api/v1/admin/scopes` lists the offered scopes (`listScopes`) and
`GET /api/v1/me/api-keys/scopes` the scopes the caller's own key may carry
(`listMyAPIKeyScopes`). The client-credentials token endpoint is
`POST /api/v1/auth/oauth/token` (`oauthToken`). (src: docs/api/openapi.yaml#listScopes) (src: docs/api/openapi.yaml#listMyAPIKeyScopes) (src: docs/api/openapi.yaml#oauthToken)

### MCP tools

Every tool asks the scope in rule 17; the table is in [[mcp-tools]].

### UI

The scope pickers for keys and clients are part of [[api-keys]] and
[[oauth-clients-and-service-users]].

## Configuration

- [[env-vars#JWT_SECRET]]: the key that signs and verifies OAuth client tokens (a generated key is stored when it is unset or short).
- [[env-vars#SESSION_SECRET]]: the session cookie keys.
- [[settings-keys#staff_can_create_api_keys]]: whether staff may create their own keys (see [[api-keys]]).

## Events and audit

Not applicable here: authentication writes no audit entry per request. Credential creation and
deletion are audited; see [[api-keys]] and [[audit]].

## Security notes

- A scope narrows, never grants: the scope gate runs after the role gate, so a key acts at its
  owner's role at most (rule 13). See [[adr-0009-credentials-follow-owner]].
- No wildcard and deny on empty: what a credential can do is legible from its scope list, and a
  resource added later does not widen existing credentials (rules 11 and 12).
- Machine credentials never pass the session-only routes, so a leaked key cannot change its
  owner's password, factors or keys (rule 14). See [[credential-lifecycle]].
- The connection token is confined to the MCP chain; joining `ConnectionAuth` to another chain
  would let it act at an administrator's role with no scope ceiling (rule 6).

## Tests that pin it

- `backend/internal/domain/auth/scope_test.go#TestParseScope` and `#TestAllows`: parsing and matching.
- `backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_MatchTheRouter`: the role ceilings agree with the router.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: route scopes, and the `GET /me` exception.
- `backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins`: an explicit header wins.
- `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount`: session-only routes.
- `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute`: the SSO reads and writes, and the SSO keys through the generic settings write, refused to a key; the settings dump a key reads leaves out the SSO rows and their `_set` flags.
- `backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute`: connection tokens stay on MCP.

## Rebuild checklist

- [x] C1 tables linked
- [x] C2 routes: counts per scope here; route by route in [[route-map]]
- [x] C3 tool scopes stated; tools in [[mcp-tools]]
- [x] C4 settings and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 n/a, see the chapters
- [x] C7 UI linked
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0009-credentials-follow-owner]], [[adr-0010-fresh-proof-for-credentials]], [[adr-0021-mcp-connections-oauth-pkce]]
- [x] C10 open questions flagged
- [x] C11 the methods, the scope list and the matching rules are stated here

## Open questions

> [!question] DESIGN.md "Credential Scopes" says the `users` scope covers "Reading users, and the requester lookup (`GET /users/lookup`, #444)". The code (`routePolicy`) has `GET /api/v1/users/lookup` as session-only, and `users:read` opens two other routes, `GET /api/v1/admin/users` and `GET /api/v1/admin/users/{id}`. (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/server/route_policy_test.go#routePolicy)

> [!question] DESIGN.md "Credential Scopes" says "The two reference tools sit under `tickets`", and the sentence before it lists `list_categories`, `list_statuses` and `list_ticket_fields` among the read tools. The comment on `ToolScopes` in the code says "the reference-data tools (list_categories, list_statuses, list_ticket_fields)", which is three. (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/domain/capability/tools.go#ToolScopes)
