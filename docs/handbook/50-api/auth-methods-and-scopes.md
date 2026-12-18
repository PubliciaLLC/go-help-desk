---
title: Authentication methods and scopes
type: note
area: api
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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
  - backend/internal/server/mcp_challenge.go
  - backend/internal/server/route_policy_test.go
design_sections:
  - Authentication Methods
  - Credential Scopes
migrations: ["000076"]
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
| `oauth_grants` | a connection and the `scopes` it was granted | [[data-mcp-connections#oauth_grants]] |
| `oauth_tokens` | connection tokens and their `scopes` | [[data-mcp-connections#oauth_tokens]] |
| `guest_access_tokens` | guest links | [[data-instance-and-misc#guest_access_tokens]] |

## Rules

### Methods and their order

1. A request can carry a credential in five ways: the session cookie; `Authorization: ApiKey <token>`; `Authorization: Bearer <jwt>` (an OAuth client's token); `Authorization: Bearer ghd_at_...` (an MCP connection token, on the MCP routes only: `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message`); and `Authorization: Guest <token>` (a guest link, on the seven guest-token routes only: `GET /api/v1/guest/ticket`, `GET /api/v1/guest/ccs`, `DELETE /api/v1/guest/ccs/{ccId}`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, `POST /api/v1/guest/ccs`). A guest link is either the guest's own or a copy recipient's own link; the resolver returns the copy row for the second (see [[copy-recipients]]). The prefixes `ApiKey ` and `Bearer ` are compared case-sensitively with exactly one space, and the rest of the header is the token as sent. `Guest ` is compared case-sensitively too, and the text after it is trimmed of surrounding white space. Two token endpoints also read `Authorization: Basic`, and neither authenticates an API request: on a form request to `POST /api/v1/auth/oauth/token` it carries the client id and secret for the client-credentials grant, its scheme name compared case-insensitively (see [[error-codes#Rules]] rule 6); `POST /oauth/token`, the MCP connection token endpoint, takes only the client id from its user name and never reads a password (see [[oauth-and-well-known]]). (src: backend/internal/middleware/auth.go#apiKeyScheme) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/server/routes.go#Server.resolveGuestToken) (src: backend/internal/server/handler_oauth_token.go#readBasic) (src: backend/internal/server/oauth_token.go#oauthClientID) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (spec: DESIGN.md, section "Authentication Methods")
2. On `/api/` the authenticators run in the order `SessionAuth`, `APIKeyAuth`, `BearerAuth`; on the MCP routes `ConnectionAuth` runs after them, and the Origin guard and the `mcp_enabled` switch run before all of them (while the switch is off every MCP request is `404 not_found` "MCP is turned off on this help desk", whatever its credential). Each one does nothing when an earlier one has set an actor. None of them refuses a bad credential: a credential that does not verify (an unknown key, a bad signature, a session cookie that does not decode) leaves the request anonymous, and the route's gate answers `401`. A session row that holds no user (what `GET /api/v1/auth/oidc/login` leaves for ten minutes while the state, nonce and PKCE verifier wait, and where a passkey sign-in keeps its challenge) is not a sign-in either: `SessionAuth` lets the request on with no actor, so the route's own `401` answers and not a `403` from an actor with no role. A fault is different: a session row, key, client or connection token that the store cannot read is answered `500 internal_error` and logged, never treated as no credential. The one exception is `POST /api/v1/auth/local/logout`, which `SessionAuth` lets through on a session read fault so that the handler can expire the cookie. After them (on `/api/` before routing, on the MCP chain after `mcpChallenge` and before `RequireRole`), `CleanupOnlyGate` answers a restricted session `403 mfa_cleanup_required` on every route outside its allow-list; see [[authn-overview#Rules]] rule 27. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/auth.go#Actor) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout) (test: backend/internal/server/credential_faults_test.go#TestCredentials_ASessionLookupFaultIs500) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnAPIKeyLookupFaultIs500) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_KeyHeaderWins)
3. A request whose `Authorization` header starts `ApiKey ` or `Bearer ` is never authenticated by the session cookie, even a valid one; any other scheme (a proxy's `Basic`) leaves the session alone. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession) (spec: DESIGN.md, section "Authentication Methods")
4. An API key is looked up by the SHA-256 of the text after `ApiKey `. A lookup that fails is a `500 internal_error` (logged), not no actor. It yields no actor when the key does not exist or its owner is gone, the key has expired, the owner is not active, or the owner's role has an empty role ceiling (a requester). Otherwise the actor is the owner, at the owner's role, with `MFAPassed` true, `Machine` true, the key's scopes and the key's id. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/server/credential_lookup.go#APIKeyLookup) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ValidKey_SetsActor) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500) (test: backend/internal/server/stepup_explicit_credential_test.go#TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer)
5. An OAuth client token is a JWT the server signs with HS256 and its JWT key, valid for one hour; verification accepts HS256 only (`jwt.WithValidMethods`), so a token signed with HS384 or HS512 under the same key is refused as well as every non-HMAC method. It yields no actor when it does not verify, the client is not found or its user is gone (a lookup that fails is a `500`), the token's secret version differs from the client's current one (a token with no version is accepted until it expires), or the client's user is not active or is not a service account. Otherwise the actor is the service user, at its stored role, with `MFAPassed` true, `Machine` true, the token's scopes, and the client's id (`ClientID`) and row id (`OAuthClientRowID`). Unlike an API key, the token is served when the service user's role has an empty role ceiling: an administrator may set a service user to the `user` role (never `admin`), and the client then acts at a requester's reach, still held to its scopes. (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (src: backend/internal/domain/auth/oauth.go#accessTokenMethod) (test: backend/internal/domain/auth/oauth_signing_method_test.go#TestVerifyAccessToken_OnlyTheIssuedMethod) (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500) (test: backend/internal/server/stepup_explicit_credential_test.go#TestRequesterOAuthClient_IsStillScopeLimited)
6. A connection token (`ghd_at_` or `ghd_rt_` after `Bearer `) is read by `ConnectionAuth` only, which sits on the MCP chain only; a refused token sets no actor, so the answer is the `401` of the role gate, with the same body as no credential; while connections are on, its `WWW-Authenticate` challenge also says `error="invalid_token"`, which tells a client to refresh; while connections are off every connection token is refused and the `401` carries no challenge at all. Connections are on when `BASE_URL` is usable (`usableBaseURL`), `mcp_connections_enabled` is on and `mcp_enabled` is on; the token's stored audience must be exactly the issuer made from `BASE_URL` followed by `/mcp`, and when no issuer can be made every token is refused. A fault reading the store or the connections switch is `500 internal_error`. On a `/api/v1` route nothing accepts one, so it answers as no credential, even beside a valid session cookie. (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (src: backend/internal/server/mcp_challenge.go#Server.connectionsState) (src: backend/internal/server/mcp_challenge.go#Server.mcpAudience) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_WithASessionCookieIsStillRefusedOnREST) (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_EveryRefusalIsTheSame401) (test: backend/internal/server/mcp_connection_test.go#TestMCP401_NoChallengeWhileConnectionsAreOff) (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_AStoreFaultIs500)
7. A guest link is read by `GuestAuth` on the guest-token routes only; every failure (no `Guest ` prefix, empty or white space, unknown, expired, rotated away, a closed ticket on the three write routes, an id that is not a ticket id) is one byte-identical `404 not_found` "not found". A fault looking the token up, or reading the guest's catalogue levels, is `500 internal_error`. A guest sets no actor: it gets a guest viewer bound to the one ticket, so no actor gate admits it. (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/guestauth.go#guestNotFound) (src: backend/internal/server/routes.go#Server.resolveGuestTokenForWrite) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_AResolverFaultIs500) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_DoesNotProduceAnActor)
8. Every machine credential counts as having passed MFA (`MFAPassed` true) and never owes a password change (`MustChangePassword` is set by `SessionAuth` only), so `RequireMFA` never refuses one; and none is ever restricted: `Actor.CleanupOnly` is set by `SessionAuth` only, so the cleanup gate passes it. (src: backend/internal/middleware/auth.go#Actor.CleanupOnly) (src: backend/internal/middleware/auth.go#Actor.MustChangePassword) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ValidKey_SetsActor) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ValidJWT_SetsActor) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AValidTokenIsAMachineActorAtTheOwnersRole)

### Scopes

9. The scope resources are 13: `tickets`, `users`, `groups`, `categories`, `tags`, `canned_responses`, `sla`, `settings`, `plugins`, `webhooks`, `credentials`, `audit` and `requester_search`. (src: backend/internal/domain/auth/scope.go#resources) (spec: DESIGN.md, section "Credential Scopes")
10. The catalogue offers 22 scopes: `read` for all 13 resources, and `write` for nine (every resource except `audit` and `requester_search`, which have no write, and `users` and `settings`, whose write is no longer offered). (src: backend/internal/domain/auth/scope.go#All) (src: backend/internal/domain/auth/scope.go#offeredWritable) (test: backend/internal/domain/auth/scope_test.go#TestAll_IsSelfConsistent) (test: backend/internal/domain/auth/scope_test.go#TestUsersWriteIsNotOfferedButStillParses) (spec: DESIGN.md, section "Credential Scopes")
11. `ParseScope` accepts `resource:action` for a known resource with action `read` or `write`, and also accepts `users:write` and `settings:write`, so a stored credential that names them still parses. It refuses `audit:write`, `requester_search:write`, an unknown resource, any other action and a string without a colon; there is no wildcard, so `*` and `tickets:*` are refused. (src: backend/internal/domain/auth/scope.go#ParseScope) (test: backend/internal/domain/auth/scope_test.go#TestParseScope)
12. `Allows` grants a required scope when a granted scope has the same resource and either the same action or `write`; a granted scope that does not parse is ignored, so a stored `audit:write` grants nothing, not even `audit:read`. An empty list grants nothing. (src: backend/internal/domain/auth/scope.go#Allows) (test: backend/internal/domain/auth/scope_test.go#TestAllows) (spec: DESIGN.md, section "Credential Scopes")
13. A route asks for a scope with `RequireScope` or `RequireResource`, after its role gate where it has one. `RequireResource` takes the action from the method: `GET` and `HEAD` need `read`, every other method `write`. With no actor the gate answers `401 unauthorized` "authentication required"; a session passes without a scope check; a machine credential without the scope gets `403 insufficient_scope` "this credential does not carry the <scope> scope". The three catalogue routes (`GET /api/v1/categories`, `GET /api/v1/categories/{id}/types`, `GET /api/v1/categories/{id}/types/{typeId}/items`) have no role gate: `requireSignedInOrGuestsEnabled` decides first whether an anonymous caller may read them, and then `catalogueScope` asks `tickets:read` of an actor only, so a request with no actor passes it. (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/server/server.go#Server.catalogueScope) (src: backend/internal/server/server.go#Server.requireSignedInOrGuestsEnabled) (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON) (spec: DESIGN.md, section "Credential Scopes")
14. `DenyMachineCredentials` refuses every machine credential with `403 session_required` ("this action requires a signed-in session, not an API key or OAuth client"), and a request with no actor with `401`. It guards the routes that change how an account authenticates and the user writes, among the routes the [[route-map]] classes as `session`. A handler that refuses a machine credential itself (a capability refusal, `capability.ErrSessionRequired`, or the connect flow) answers the same code and words, from the shared `SessionRequiredMessage`. The two SSO configuration reads, `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc`, are among those: they are session only, as their writes are, with the door `admin.sso.read`. An administrator's key that holds `settings:read` is refused them with `403 session_required`; an administrator's key without it is refused first by the resource gate with `403 insufficient_scope`. On every `/api/v1/admin` route a staff member's key and an OAuth client (whose service user is never an administrator) are refused before any of this by the role gate with `403 forbidden` "insufficient permissions". (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/middleware/auth.go#SessionRequiredMessage) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_connect.go#Server.connectOpen) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/capability/caps.go#AdminSSORead) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute)
15. The role ceiling is all 22 offered scopes for `admin`; `tickets:read`, `tickets:write`, `groups:read` and `requester_search:read` for `staff`; nothing for `user`. A key is created only with scopes inside its owner's ceiling, and an OAuth client only with scopes inside the `staff` ceiling (its service user is made staff). Repeats in the list are dropped. An empty list is `400 scopes_required` "scopes is required: a credential with no scopes is refused on every route. See GET /api/v1/admin/scopes for the available scopes."; a scope that does not parse, or one outside the ceiling, is `400 invalid_scope` with the parse or ceiling error as its message. (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/domain/auth/scope.go#WithinRole) (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient) (test: backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_MatchTheRouter) (test: backend/internal/domain/auth/scope_test.go#TestScopesForRole) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_ScopesNeverExceedTheOwnersRole)
16. `requester_search:read` gates the free-text `requester` filter on `GET /api/v1/tickets` and on the `list_tickets` tool, not a route: for a staff or administrator viewer the list door refuses a machine credential without it with `403 insufficient_scope` "this credential does not carry the requester_search:read scope". Over MCP the same refusal is a tool error that carries the words, not a `403`. No other scope implies it, `tickets:write` included. A requester viewer is refused the filter whatever it holds, with `403 forbidden` "requester is not available to requesters". One more list rule reads the credential and not a scope: a machine credential acting for a requester that asks for `relation=cc` or `relation=all` (the tickets it is copied on, see [[copy-recipients]]) is refused `403 session_required` "relation=<value> needs a signed-in session". (src: backend/internal/domain/ticket/filter.go#Filter.AllowedForViewer) (src: backend/internal/domain/ticket/filter.go#canSearchRequesters) (src: backend/internal/server/handler_tickets.go#writeFilterError) (src: backend/internal/domain/auth/scope.go#ResourceRequesterSearch) (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_RequesterSearchNeedsTheScope) (test: backend/internal/server/mcp_list_filters_test.go#TestMCP_ListTickets_RequesterTextNeedsTheScope) (test: backend/internal/domain/ticket/relation_test.go#TestList_RelationMachineIs403) (spec: DESIGN.md, section "Credential Scopes")
17. Each MCP tool names one scope a machine credential must hold: the six read tools (`get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`) `tickets:read`, the five write tools (`create_ticket`, `add_reply`, `create_follow_up`, `assign_ticket`, `update_ticket_status`) `tickets:write`. A session is not asked. A call without the scope is a tool error "this credential does not carry the <scope> scope", checked before the arguments; `tools/list` leaves out the tools whose scope the credential lacks. See [[mcp-tools]]. (src: backend/internal/domain/capability/tools.go#ToolScopes) (src: backend/internal/mcp/server.go#checked) (src: backend/internal/mcp/envelope.go#Server.toolFilter) (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused) (test: backend/internal/mcp/envelope_test.go#TestScoped_ScopeIsAskedBeforeArguments) (spec: DESIGN.md, section "Credential Scopes")
18. A connection may be granted only `tickets:read` and `tickets:write`. The database holds the same rule: `oauth_grants.scopes` and `oauth_tokens.scopes` each carry a CHECK that the list has at least one entry and is contained in those two. (src: backend/internal/domain/connection/rules.go#Grantable) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:29) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:92)
19. An OAuth client's token carries the client's scopes, or the subset the token request names in `scope` (separated by white space, repeats dropped); a named scope the client does not hold is `400 invalid_scope` "scope \"<name>\" is not one of this client's scopes" (a name over 100 bytes is cut to 100 and `...` added). The answer's `scope` field lists what the token carries and `expires_in` is `3600`. `BearerAuth` reads the scopes from the token, so they are fixed for its hour. The scope is checked only after the client secret, so a caller without the secret learns nothing about the client's scopes. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeSubsetNarrowsToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeNotOwnedIs400InvalidScope)
20. Of the REST routes that ask for a credential, only `GET /api/v1/me` admits a machine credential that holds no scope. `routePolicy` lists 223 routes and classes them as 107 `machine` (a session, or a machine credential by scope), 80 `session`, 29 `public` and 7 `guest`. A `public` route asks for no credential, so it answers a scopeless key as it answers anybody. Over MCP the chain admits a scopeless credential, but `tools/list` lists it no tool and every tool call is refused for the missing scope. (src: backend/internal/server/route_policy_test.go#routePolicy) (src: backend/internal/mcp/server.go#checked) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller) (test: backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused) (spec: DESIGN.md, section "Credential Scopes")
21. The `credentials` scope covers the scope catalogue, API keys and OAuth clients, and only an administrator's credential can hold it (`ScopesForRole`). With `credentials:read` a key lists the catalogue, API keys and OAuth clients. With `credentials:write` it may revoke the one API key it authenticated with: `DELETE /api/v1/admin/api-keys/{id}` asks `credentials:write` through `RequireResourceUnlessOwnKey`, which lets the request through with no scope when the URL id, parsed as a UUID, is the id of the API key that authenticated the request, so a leaked administrator's key can be switched off with nothing but the key; any other id asks for the scope as every other route does, and an OAuth client, which has no key id, is always asked. Past the scope, the handler answers a machine credential with `404 not_found` for any id but the key it authenticated with, so a key revokes only itself and an OAuth client revokes none. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey) A key cannot make a credential: creating an API key, creating an OAuth client, rotating a client secret and deleting a client refuse every machine credential whatever its scopes (`DenyMachineCredentials`), so the scope is no longer a way to mint a successor. (src: backend/internal/middleware/auth.go#RequireResourceUnlessOwnKey) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/auth/scope.go#ResourceCredentials) (src: backend/internal/server/route_policy_test.go#routePolicy) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (spec: DESIGN.md, section "Credential Scopes")

## Edge cases

1. A key with `tickets:read` creates a ticket: `403 insufficient_scope` "this credential does not carry the tickets:write scope". (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
2. A request with a valid session cookie and an `ApiKey` header for an unknown key, or a `Bearer` header that is not a valid token: anonymous, so a gated route answers `401`; the session is not even read. (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderDoesNotReadTheSession)
3. A connection token sent to a REST route: answered as no credential. (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute)
4. A key with no scope, a wildcard or a malformed scope lists no MCP tool. (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller)
5. A key owned by a requester that got past the lifecycle deletes: it authenticates nobody, so `GET /api/v1/tickets` answers `401`. (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody) (test: backend/internal/server/stepup_explicit_credential_test.go#TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer)
6. An OAuth client whose service user was set to the `user` role, holding `tickets:read`: `GET /api/v1/tickets` answers `200`, and creating a ticket answers `403 insufficient_scope`. (test: backend/internal/server/stepup_explicit_credential_test.go#TestRequesterOAuthClient_IsStillScopeLimited)
7. A live connection token on `/mcp` while `mcp_connections_enabled` is off: `401` with no `WWW-Authenticate` header. (test: backend/internal/server/mcp_connection_test.go#TestMCP401_NoChallengeWhileConnectionsAreOff)
8. A guest link header of `Guest ` followed only by spaces: the same `404 not_found` as an unknown token. (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical)
9. A token request that names a scope the client does not hold, with a wrong secret: `401 invalid_client` "invalid client credentials", not `400 invalid_scope`. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeNotOwnedIs400InvalidScope)

## Flows

```mermaid
flowchart TD
    Q["Request with credential"] --> S{"SessionAuth: cookie, and no ApiKey or Bearer header?"}
    S -->|actor| D["After the authenticators"]
    S -->|no| K{"APIKeyAuth: ApiKey header verifies?"}
    K -->|actor| D
    K -->|no| B{"BearerAuth: Bearer JWT verifies, client and service user live?"}
    B -->|actor| D
    B -->|no| C{"MCP chain only: ConnectionAuth, ghd_at_ token live?"}
    C -->|actor| D
    C -->|no| D
    S -->|store fault| E5["500 internal_error"]
    K -->|store fault| E5
    B -->|store fault| E5
    C -->|store or switch fault| E5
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

Caption: the order the authenticators run and the gates that use what they set. On the MCP
chain `mcpChallenge` sits between `ConnectionAuth` and `CleanupOnlyGate`, and the Origin guard and
the `mcp_enabled` switch come before `SessionAuth`. The three catalogue routes have no role gate
(rule 13). The guest scheme is read only on the guest-token routes. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/middleware/auth.go#RequireScope)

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
| `tags:write`, `sla:write`, `groups:write`, `credentials:read`, `canned_responses:write`, `webhooks:read` | 3 each |
| `users:read`, `plugins:write` | 2 each |
| `webhooks:write` | 1, plus redelivery |
| `tags:read`, `sla:read`, `plugins:read`, `credentials:write`, `canned_responses:read`, `audit:read` | 1 each |
| none | 1 (`GET /api/v1/me`) |

`GET /api/v1/admin/scopes` (`listScopes`, an administrator, `credentials:read` for a key) lists
the 22 offered scopes; `?role=admin` or `?role=staff` narrows the list to that role's ceiling,
and any other `role` value is `400 bad_request` "role must be admin or staff: no other role can
own an API key". `GET /api/v1/me/api-keys/scopes` (`listMyAPIKeyScopes`, a staff or administrator
session) lists the ceiling of the caller's own role. Both answer an array of
`{"scope", "resource", "action"}` objects in catalogue order. The client-credentials token
endpoint is `POST /api/v1/auth/oauth/token` (`oauthToken`). (src: backend/internal/server/handler_admin_credentials.go#Server.handleListScopes) (src: backend/internal/server/handler_me_apikeys.go#Server.handleListMyAPIKeyScopes) (src: docs/api/openapi.yaml#listScopes) (src: docs/api/openapi.yaml#listMyAPIKeyScopes) (src: docs/api/openapi.yaml#oauthToken)

### MCP tools

Every tool asks the scope in rule 17; the table is in [[mcp-tools]].

### UI

The scope pickers for keys and clients are part of [[api-keys]] and
[[oauth-clients-and-service-users]].

## Configuration

- [[env-vars#JWT_SECRET]]: the key that signs and verifies OAuth client tokens (a generated key is stored when it is unset or under 32 bytes).
- [[env-vars#SESSION_SECRET]]: the session cookie keys.
- [[env-vars#BASE_URL]]: the issuer a connection token's audience is checked against (rule 6).
- [[settings-keys#mcp_enabled]] and [[settings-keys#mcp_connections_enabled]]: both must be on for a connection token to be accepted (rule 6); `mcp_enabled` off closes every MCP route (rule 2).
- [[settings-keys#staff_can_create_api_keys]]: whether staff may create their own keys (see [[api-keys]]).

## Events and audit

Not applicable here: authentication writes no audit entry per request. Credential creation and
deletion are audited; see [[api-keys]] and [[audit]].

## Security notes

- A scope narrows, never grants: the scope gate runs after the role gate where a route has one,
  so a key acts at its owner's role at most (rule 13). See [[adr-0009-credentials-follow-owner]].
- A store fault while checking a credential is a `500`, never "no credential": an outage must not
  look like a revoked key and send a person to sign in (rule 2).
- No wildcard and deny on empty: what a credential can do is legible from its scope list, and a
  resource added later does not widen existing credentials (rules 11 and 12).
- Machine credentials never pass the session-only routes, so a leaked key cannot change its
  owner's password, factors or keys (rule 14). See [[credential-lifecycle]].
- The connection token is confined to the MCP chain. The comment on `ConnectionAuth` warns that
  on a REST route the token could act at an administrator's role with no scope ceiling, so
  mounting it on another chain is a security change, not a wiring one (rule 6).

## Tests that pin it

- `backend/internal/domain/auth/scope_test.go#TestParseScope` and `#TestAllows`: parsing and matching.
- `backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_MatchTheRouter`: the role ceilings agree with the router.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: route scopes, and the `GET /me` exception.
- `backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins`: an explicit header wins.
- `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount`: session-only routes.
- `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute`: the SSO reads and writes, and the SSO keys through the generic settings write, refused to a key; the settings dump a key reads leaves out the SSO rows and their `_set` flags.
- `backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute`: connection tokens stay on MCP.
- `backend/internal/middleware/credential_fault_test.go` and `backend/internal/server/credential_faults_test.go`: a store fault while checking a session, key or client is a `500`.
- `backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_RequesterSearchNeedsTheScope`: the parameter scope.
- `backend/internal/mcp/envelope_test.go#TestToolsList_ACallToAToolNotListedIsStillRefused`: the tool scopes.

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

> [!question] DESIGN.md "Credential Scopes" says: "The read tools (`get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`) need `tickets:read` and the write tools (`create_ticket`, `add_reply`, `assign_ticket`, `update_ticket_status`, `create_follow_up`) need `tickets:write`. The two reference tools sit under `tickets` rather than `categories`/`settings` because they exist to compose a ticket and are available to every role, unlike the administrative category and status endpoints." The comment on `ToolScopes` in the code reads: "ToolScopes is the scope a machine credential must carry to use each tool. The MCP surface is a ticket surface: the reference-data tools (list_categories, list_statuses, list_ticket_fields) are open to every role and sit under tickets:read, not under the administrative scopes of the same data. A session carries no scopes and is not asked." DESIGN.md speaks of two reference tools; the comment names three. (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/domain/capability/tools.go#ToolScopes)

> [!question] DESIGN.md "Authentication Methods", in the MCP row of its table, says: "Served at `/mcp` (Streamable HTTP) and `/mcp/sse` + `/mcp/message` (SSE), behind the authentication methods of `/api/` (a session, an API key, an OAuth client) and, on `/mcp` only, a connection token; scopes are enforced per tool." The code mounts one handler, wrapped by `ProtectMCP` with `ConnectionAuth` in its chain, on both `/mcp` and `/mcp/`, and `/mcp/` serves `/mcp/`, `/mcp/sse` and `/mcp/message`; `TestMCPSSE_ConnectionsAreSeparateOwners` opens SSE streams with connection tokens and expects `200`. (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/mcp_connection_test.go#TestMCPSSE_ConnectionsAreSeparateOwners)
