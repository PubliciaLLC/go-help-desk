---
title: OAuth and well-known endpoints
type: note
area: api
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/oauth_server.go
  - backend/internal/server/oauth_metadata.go
  - backend/internal/server/oauth_register.go
  - backend/internal/server/oauth_authorize.go
  - backend/internal/server/oauth_token.go
  - backend/internal/server/oauth_revoke.go
  - backend/internal/server/connections.go
  - backend/internal/server/mcp_challenge.go
  - backend/internal/server/handler_oauth_token.go
  - backend/internal/domain/connection/rules.go
  - backend/internal/domain/connection/service.go
  - backend/internal/domain/connection/tokens.go
design_sections:
  - Endpoints
  - Metadata
  - Registration (`POST /oauth/register`)
  - OAuth token endpoint (C-09)
migrations: ["000076"]
openapi_tags: ["MCP connections"]
aliases: [well-known, OAuth endpoints, discovery]
---
# OAuth and well-known endpoints

An endpoint-by-endpoint reference for the OAuth surface: the discovery documents under
`/.well-known/`, the four `/oauth/*` endpoints an MCP client uses to connect on a person's behalf,
and the separate client-credentials token endpoint under `/api/v1`. For each: method, what it
reads, what it answers, its limits and its refusals. It is for the author of an MCP client or an
integration. The rules behind the flow (who may approve, how codes and tokens are spent, the
allow-list, revocation) are in [[mcp-connections]] and [[oauth-clients-and-service-users]]; this
note links to them rather than repeating them.

**Spec:** `DESIGN.md`, sections "Endpoints", "Metadata", "Registration (`POST /oauth/register`)"
and "OAuth token endpoint (C-09)". This note maps the spec to the code and states what a
rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the OAuth router (its stack, CORS, 404 and 405); each discovery document; register,
authorize, token and revoke as wire contracts; the client-credentials endpoint
`POST /api/v1/auth/oauth/token`.

Out: when connections are effective and the issuer ([[mcp-connections]] rules 1 to 3); the
consent routes `/api/v1/connect/*` and the consent page ([[mcp-connections]]); token storage
([[data-mcp-connections]]); OAuth clients and service users ([[oauth-clients-and-service-users]]);
the rate-limit budgets ([[rate-limits]]); the error codes as a list ([[error-codes]]).

See also [[login-error-codes]] for the codes carried on the login page address.

## Concepts

- **Effective**: MCP connections are on. Four things must hold: the connection service is wired,
  `BASE_URL` is usable as an issuer, the administrator's `mcp_connections_enabled` setting is on
  (absent means off), and `mcp_enabled` is on (absent means on). Any one off is "off": every route
  below answers as if it did not exist, except authorize, which redirects to `/connect?error=unavailable`
  (rule 13), and revoke, which works while connections are off (rule 20). A setting that cannot be read is a fault, not "off": the answer is `500 server_error`
  (rule 3). (src: backend/internal/server/mcp_challenge.go#Server.connectionsState) (src: backend/internal/server/connections.go#Server.connectionsEffective) (src: backend/internal/domain/admin/service.go#Service.ReadMCPConnectionsEnabled) (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableConnectionsSwitchIs500)
- **Issuer**: the origin of `BASE_URL`, lower case, default port dropped, no trailing slash. (src: backend/internal/server/oauth_metadata.go#Issuer)
- **Public client**: an MCP client registered with no secret; every client of `/oauth/*` is one.
- Also: [[glossary#MCP connection]], [[glossary#Connection token]], [[glossary#OAuth client]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `oauth_public_clients` | written by register | [[data-mcp-connections#oauth_public_clients]] |
| `oauth_authorization_requests` | written by authorize | [[data-mcp-connections#oauth_authorization_requests]] |
| `oauth_grants`, `oauth_tokens` | spent and written by token; deleted by revoke | [[data-mcp-connections]] |
| `oauth_clients` | read by the client-credentials endpoint | [[data-credentials#oauth_clients]] |

## Rules

### The OAuth router

1. The root mux sends `/.well-known/` and `/oauth/` to the OAuth router. Its stack, outermost first, is client address (`TRUSTED_PROXIES`), security headers, request id, panic guard, a request logger that logs method, path, status and duration only, then CORS. It has no origin guard and reads no session cookie. (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/oauth_server.go#oauthRequestLogger) (test: backend/internal/server/oauth_server_test.go#TestOAuthHandler_OuterStack) (test: backend/internal/server/oauth_server_test.go#TestOAuthHandler_IgnoresCookies)
2. Every path except `/oauth/authorize` answers with `Access-Control-Allow-Origin: *` and `Access-Control-Expose-Headers: Retry-After, WWW-Authenticate`; an `OPTIONS` request there answers `204` with `Access-Control-Allow-Methods: GET, POST`, `Access-Control-Allow-Headers: Content-Type, Authorization, MCP-Protocol-Version` and `Access-Control-Max-Age: 600`. No `Access-Control-Allow-Credentials` is sent. (src: backend/internal/server/oauth_server.go#oauthCORS) (test: backend/internal/server/oauth_server_test.go#TestOAuthCORS) (test: backend/internal/server/oauth_review_test.go#TestOAuthCORS_ExposesRetryAfterAndChallenge)
3. An unknown path is `404 {"error":"not_found"}`. A known path with the wrong method is `405 invalid_request` "method not allowed" with `Allow: POST` (register, token, revoke) or `Allow: GET` (the others), but only while connections are effective. While they are off it is the same `404`. If reading whether connections are on fails, it is `500 server_error` (rule 4's shape). (src: backend/internal/server/oauth_server.go#oauthNotFound) (src: backend/internal/server/oauth_server.go#Server.oauthMethodNotAllowed) (test: backend/internal/server/oauth_register_test.go#TestRegister_WrongMethodIs405WhileOn) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableConnectionsSwitchIs500)
4. Errors use `{"error", "error_description"}` (the description left out when empty) with `Content-Type: application/json`, `Cache-Control: no-store` and `Pragma: no-cache`. A fault reading whether connections are on, or the redirect allow-list, is `500 server_error` with an empty description, logged once at the boundary; the client hears nothing of the cause. (src: backend/internal/server/connections.go#oauthError) (src: backend/internal/server/connections.go#oauthConnectionsFault) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableAllowListIs500) (spec: DESIGN.md, section "Endpoints")
5. A rate-limit refusal on token and revoke is `429 temporarily_unavailable` "too many requests; try again later" with `Retry-After` in whole seconds, at least 1, the seconds left in the window. A fault in the counter is `500 server_error`, and the request is refused. (Authorize is not in this rule: its refusal is a `302`, rule 13.) (src: backend/internal/server/connections.go#oauthAllow) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_Limited) (test: backend/internal/server/oauth_token_test.go#TestToken_Limited)

### Discovery

6. While connections are effective, `GET /.well-known/oauth-protected-resource` and its `/mcp`, `/mcp/` and `/mcp/sse` forms answer `200` with `resource` (the issuer followed by the form's own path; the root form names the bare issuer), `authorization_servers` (the issuer), `scopes_supported` (`tickets:read`, `tickets:write`, from the connection package's grantable list), `bearer_methods_supported` (`header`) and `resource_name` (the site name). (src: backend/internal/server/oauth_metadata.go#Server.handleProtectedResource) (src: backend/internal/domain/connection/rules.go#Grantable) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_ResourceFollowsPath) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_ResourceNameIsTheSiteName)
7. `GET /.well-known/oauth-authorization-server` answers `issuer`, `authorization_endpoint`, `token_endpoint`, `registration_endpoint` and `revocation_endpoint` (the issuer plus `/oauth/authorize`, `/oauth/token`, `/oauth/register`, `/oauth/revoke`), `response_types_supported` `["code"]`, `grant_types_supported` `["authorization_code","refresh_token"]`, `code_challenge_methods_supported` `["S256"]`, `token_endpoint_auth_methods_supported` and `revocation_endpoint_auth_methods_supported` `["none"]`, `scopes_supported` (`tickets:read`, `tickets:write`), and `authorization_response_iss_parameter_supported` `true`. `client_credentials` is not listed. (src: backend/internal/server/oauth_metadata.go#Server.handleAuthorizationServer) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_AuthorizationServer) (spec: DESIGN.md, section "Metadata")
8. Every metadata URL is built from `BASE_URL`, never from `Host`; every document is sent with `no-store`. While connections are off each path answers the same `404` as a path that does not exist; a fault reading the switches answers `500 server_error` (rule 4). (src: backend/internal/server/oauth_metadata.go#oauthJSON) (src: backend/internal/server/oauth_metadata.go#Server.effectiveIssuer) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_FromBaseURLNotHost) (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_OffIs404)

### Register

9. `POST /oauth/register` (RFC 7591, public clients) checks in order: connections effective, else `404` (a fault, `500`); the redirect allow-list readable and parseable, else `404` when it is stored but does not parse, `500` when it cannot be read; `Content-Type` `application/json`, else `400 invalid_client_metadata`; the body at most 16 KiB and a JSON object, else `400 invalid_client_metadata`; `redirect_uris` an array of strings, else `400 invalid_redirect_uri`; `client_name`, `software_id`, `software_version` strings when present, else `400 invalid_client_metadata`. Other members are ignored. (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) (src: backend/internal/server/oauth_register.go#readRegistration) (src: backend/internal/server/oauth_register.go#maxRegisterBody) (src: backend/internal/server/oauth_register.go#Server.redirectAllowList) (src: backend/internal/server/oauth_register.go#errAllowListUnusable) (test: backend/internal/server/oauth_register_test.go#TestRegister_NotJSONRefused) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_ADamagedAllowListStaysUnavailable) (spec: DESIGN.md, section "Registration (`POST /oauth/register`)")
10. Register then charges two hourly buckets before the service runs: one keyed on the address and a digest of the client name, limit 20 per hour (`oauthRegisterPerHour`); one keyed on the address alone, limit 200 per hour (`oauthRegisterAddrPerHour`). Over either it is `429 temporarily_unavailable` "too many requests; try again later" with `Retry-After: 3600` (a fixed whole window, not the seconds left). A bucket that cannot be read is `500 server_error`, and any charge already taken is refunded. (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) (src: backend/internal/server/oauth_register.go#registerRetryAfter) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits)
11. A charge is given back only when it is certain that no row was created: a validation refusal (`invalid_redirect_uri` for `ErrRedirectNotAllowed` or `ErrInvalidRedirect`, `invalid_client_metadata` for `ErrInvalidClientMetadata`) and an identical registration (the same client comes back, nothing created) are refunded. Any other error from the service, including one raised after the insert was sent, keeps the charge: the attempt fails closed. A request refused by the limiter itself is not charged further. (src: backend/internal/server/oauth_register.go#registrationWroteNothing) (src: backend/internal/server/oauth_register.go#refund) (test: backend/internal/server/oauth_register_internal_test.go#TestRegistrationWroteNothing) (test: backend/internal/server/oauth_review_test.go#TestRegister_NothingCreatedRefundsTheCharge)
12. A created client answers `201` with `client_id`, `client_id_issued_at` (Unix seconds), `redirect_uris`, `grant_types` `["authorization_code","refresh_token"]`, `response_types` `["code"]`, `token_endpoint_auth_method` `none`, and `client_name` when it has one. Identical metadata again returns the same client. (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) (test: backend/internal/server/oauth_register_test.go#TestRegister_Created) (test: backend/internal/server/oauth_register_test.go#TestRegister_SameMetadataSameClient)

### Authorize

13. `GET /oauth/authorize` is a browser navigation. Every answer except a fault is a `302` to the help desk's own `/connect` page with a relative `Location`, never to the app: a page problem to `/connect?error=<code>`, a stored request to `/connect?request=<handle>` with the binding cookie set. It sets `no-store` and reads no session. Order: connections effective (off, or an allow-list that does not parse, is `302` to `/connect?error=unavailable`; a fault is `500 server_error`); the address's authorize budget, 60 per minute (`oauthAuthorizePerMinute`), which is charged before the query is read (over it is `302` to `/connect?error=rate_limited`, a fault in the counter is `500 server_error` with no cookie); the query; the service. A service error is `500 server_error`. (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/server/oauth_authorize.go#connectPage) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_ErrorsNeverRedirect) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PendingRequestStoredAndCookieSet) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_LimiterFaultRefuses)
14. It reads `client_id`, `redirect_uri`, `response_type`, `code_challenge`, `code_challenge_method`, `state`, `scope` and `resource` from the query; a `request` or `request_uri` parameter or a repeated parameter is noted for the service to refuse. Only PKCE `S256` is accepted. (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PlainPKCERefused) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_RepeatedParam)
15. The binding cookie is `__Host-ghd_connect` (Secure) when `BASE_URL` starts with `https://`, else `ghd_connect`; `Path=/`, `HttpOnly`, `SameSite=Lax`, `Max-Age` 600 (`connection.RequestTTL`, ten minutes). It is set only when the answer is a stored request. (src: backend/internal/server/oauth_authorize.go#connectCookie) (src: backend/internal/domain/connection/rules.go#RequestTTL) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_CookieAttributes)

### Token

16. `POST /oauth/token` serves the `authorization_code` and `refresh_token` grants for public clients. It checks in order: connections effective, else `404` (a fault, `500 server_error`); the address's token budget, `OAUTH_RATE_LIMIT_PER_MINUTE` per minute, else `429` (rule 5); the body is `application/x-www-form-urlencoded`, at most 64 KiB, with no parameter repeated (query parameters are not read), else `400 invalid_request`; `grant_type` present, else `400 invalid_request`, and one of the two, else `400 unsupported_grant_type` "only authorization_code and refresh_token are supported here"; the client. (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (src: backend/internal/server/oauth_token.go#readOAuthForm) (src: backend/internal/server/oauth_token.go#maxTokenBody) (test: backend/internal/server/oauth_token_test.go#TestToken_FormOnly) (test: backend/internal/server/oauth_token_test.go#TestToken_OffIs404)
17. `client_id` is the body's, else the HTTP Basic username; a Basic password and a `client_secret` are never read. A body `client_id` that differs from the Basic username is `400 invalid_request`. An unknown client is `401 invalid_client` "unknown client", with `WWW-Authenticate: Basic realm="oauth"` only when Basic was sent. A fault finding the client is `500 server_error`. (src: backend/internal/server/oauth_token.go#oauthClientID) (test: backend/internal/server/oauth_token_test.go#TestToken_UnknownClientIsInvalidClient) (test: backend/internal/server/oauth_token_test.go#TestToken_IgnoresClientSecretAndBasicPassword) (test: backend/internal/server/oauth_review_test.go#TestToken_BasicUsernameMustMatchBodyClientID)
18. `authorization_code` needs `code` and `code_verifier` (else `400 invalid_request`) and reads `redirect_uri` and `resource`; `refresh_token` needs `refresh_token` and reads `resource` and `scope`. A bad `resource` is `400 invalid_target`, a scope the connection does not hold `400 invalid_scope`; every refused grant (a wrong, spent, replayed or in-grace grant) is the one `400 invalid_grant` "the authorization grant is invalid, expired or already used". An app that stops existing between the handler's check and the grant is `401 invalid_client` "unknown client", with no challenge. (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (src: backend/internal/server/oauth_token.go#invalidGrantDesc) (test: backend/internal/server/oauth_token_test.go#TestCode_ReplayRevokesConnection) (test: backend/internal/server/oauth_token_test.go#TestToken_InvalidTargetSpendsNothing) (test: backend/internal/server/oauth_token_test.go#TestRefresh_InvalidScopeKeepsToken)
19. Success is `200` with `no-store`: `access_token`, `token_type` `Bearer`, `expires_in`, `refresh_token`, and `scope` (space-separated). A service fault is `500 server_error`. The token lifetimes and how codes and refresh tokens are spent are in [[mcp-connections]]. (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (test: backend/internal/server/oauth_token_test.go#TestToken_IssuesAPair)

### Revoke

20. `POST /oauth/revoke` (RFC 7009) answers `404` only when the server has no connection service; it works while connections are switched off and does not read the connections switch at all. It charges the address's revoke budget, 600 per minute (`oauthRevokePerMinute`), reads the same form as the token endpoint, and needs `token` (else `400 invalid_request`). Unlike the token endpoint it does not refuse a body `client_id` that differs from the Basic username; the body's `client_id` is used. A store fault is `500 server_error`. (src: backend/internal/server/oauth_revoke.go#Server.handleConnectionRevoke) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_WorksWhileOff) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_BadRequestsAreInvalidRequest) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_RevokeKeepsWorkingWhenTheSwitchCannotBeRead)
21. Any token answers `200` with an empty body and `no-store`, whether or not it was found or belonged to the presenting client; a token of either kind (access or refresh) presented by its own client deletes the whole connection. A `client_id` that is malformed names no client, and the answer is still `200`. (src: backend/internal/domain/connection/tokens.go#Service.Revoke) (src: backend/internal/server/oauth_revoke.go#Server.handleConnectionRevoke) (src: backend/queries/oauth_connections.sql:199) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_Always200AndDeletes) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_OtherClientNoop)

### Client credentials (`/api/v1/auth/oauth/token`)

22. `POST /api/v1/auth/oauth/token` serves the `client_credentials` grant only (else `400 unsupported_grant_type` "only client_credentials is supported") and answers in the `/api` envelope, not the OAuth shape. It sets `Cache-Control: no-store` and `Pragma: no-cache`. Being on the `/api` router, it is behind the cleanup gate: a request that carries a restricted session cookie is refused `403 mfa_cleanup_required` before the handler runs. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_NoStore) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_UnknownGrantType) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
23. It takes a form (at most 64 KiB, `413 request_too_large` above; a repeated `grant_type`, `client_id`, `client_secret` or `scope` is `400 invalid_request`; credentials in the body or in HTTP Basic with each half form-decoded) or a JSON body (the shared decoder; any `Authorization` header is ignored); another media type is `415 unsupported_media_type`. A `client_secret` in the body beside Basic, or a body `client_id` that differs from Basic, is `400 invalid_request`. (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_oauth_token.go#readBasic) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_JSONIgnoresABasicHeader) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_OtherContentTypeIs415)
24. An unknown client and a wrong secret are both `401 invalid_client` "invalid client credentials" (with `WWW-Authenticate: Basic realm="go-help-desk"` when Basic was used). A disabled or non-service-account service user is `401 invalid_client` "this client is switched off", told only after the secret matched. A lookup that fails is not a `401`: it is `handleError`'s answer, `500 internal_error` with no challenge. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_oauth_token_lookup_test.go#TestOAuthToken_LookupFailureIsNotBadCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance)
25. Success is `200` with `access_token` (an HS256 JWT signed with `JWT_SECRET`), `token_type` `Bearer`, `expires_in` 3600 and `scope`. A `scope` the client does not hold is `400 invalid_scope` "scope <name> is not one of this client's scopes" (a name longer than 100 bytes is cut to its first 100 bytes and `...` is added; then the name is quoted). An accepted client's `last_used` stamp is written best effort: a failed write is logged and the token is still issued. See [[auth-methods-and-scopes]] rule 19 for the `scope` subset. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeSubsetNarrowsToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeNotOwnedIs400InvalidScope) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_RecordsLastUsed)

## Edge cases

1. `GET /oauth/register` while connections are on: `405` with `Allow: POST`; while off: `404`. (test: backend/internal/server/oauth_register_test.go#TestRegister_WrongMethodIs405WhileOn) (test: backend/internal/server/oauth_register_test.go#TestRegister_OffIs404)
2. A metadata request with a forged `Host` header: the document still names `BASE_URL`. (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_FromBaseURLNotHost)
3. A token request sent as JSON: `400 invalid_request`. (test: backend/internal/server/oauth_token_test.go#TestToken_FormOnly)
4. Revoking another client's token: `200` and nothing deleted. (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_OtherClientNoop)
5. A cross-origin request to `/oauth/authorize`: no CORS headers. (test: backend/internal/server/oauth_server_test.go#TestOAuthCORS)
6. The grant_type `client_credentials` sent to `/oauth/token`: `400 unsupported_grant_type`. (test: backend/internal/server/oauth_token_test.go#TestToken_ClientCredentialsUnsupported)
7. An unreadable connections switch: the two discovery documents, register, authorize, token, a wrong-method request and the consent-route call that the test makes answer `500 server_error`, not `404` and not a redirect; revoke still answers `200` (the test pins these paths only). (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableConnectionsSwitchIs500) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_RevokeKeepsWorkingWhenTheSwitchCannotBeRead)

## Flows

```mermaid
sequenceDiagram
    participant C as MCP client
    participant B as Browser
    participant H as Help desk
    C->>H: GET /.well-known/oauth-protected-resource/mcp
    C->>H: GET /.well-known/oauth-authorization-server
    C->>H: POST /oauth/register (JSON)
    H-->>C: 201 client_id
    C->>B: open /oauth/authorize?client_id&redirect_uri&code_challenge (S256)
    B->>H: GET /oauth/authorize
    H-->>B: 302 /connect?request=handle, binding cookie
    B->>H: /api/v1/connect/request, then /approve (signed-in person)
    H-->>B: redirect_to app's redirect_uri?code&iss&state
    B->>C: code
    C->>H: POST /oauth/token grant_type=authorization_code (form)
    H-->>C: 200 access_token, refresh_token
    C->>H: POST /mcp, Authorization: Bearer ghd_at_...
```

Caption: the order a client walks the endpoints in this note; the consent steps are in
[[mcp-connections]]. (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| `GET` | `/.well-known/oauth-protected-resource` (and `/mcp`, `/mcp/sse`; `/mcp/` served, not documented) | `oauthProtectedResourceRoot`, `oauthProtectedResourceMcp`, `oauthProtectedResourceMcpSse` | anyone, while effective |
| `GET` | `/.well-known/oauth-authorization-server` | `oauthAuthorizationServer` | anyone, while effective |
| `POST` | `/oauth/register` | `oauthRegister` | anyone, while effective |
| `GET` | `/oauth/authorize` | `oauthAuthorize` | a browser |
| `POST` | `/oauth/token` | `oauthConnectionToken` | a registered public client |
| `POST` | `/oauth/revoke` | `oauthRevoke` | anyone; deletes only for the token's own client |
| `POST` | `/api/v1/auth/oauth/token` | `oauthToken` | an OAuth client with its secret |

(src: docs/api/openapi.yaml#oauthRegister) (src: docs/api/openapi.yaml#oauthConnectionToken) (src: docs/api/openapi.yaml#oauthToken)

### MCP tools

Not applicable: these endpoints issue the tokens MCP accepts; see [[mcp-tools]].

### UI

The consent page `/connect` is in [[mcp-connections]].

## Configuration

- [[env-vars#BASE_URL]]: the issuer and every metadata URL; whether the binding cookie is `__Host-` and Secure.
- [[env-vars#TRUSTED_PROXIES]]: the address the OAuth budgets count.
- [[env-vars#OAUTH_RATE_LIMIT_PER_MINUTE]]: the token endpoint's budget (see [[rate-limits]]).
- [[settings-keys#mcp_connections_enabled]], [[settings-keys#mcp_enabled]], [[settings-keys#mcp_connection_redirect_hosts]]: whether connections are effective and which redirect URIs are allowed (see [[mcp-connections]]).
- [[env-vars#JWT_SECRET]]: signs the client-credentials token.

## Events and audit

Register and authorize write no audit entry, and neither does a successful code exchange or a
refresh. The token endpoint writes one only when it deletes a connection because a code was
replayed or a refresh token was reused. Revoke writes one when it deletes a connection. These
entries are described in [[mcp-connections]]. The client-credentials endpoint records the
client's last use, not an audit entry. (src: backend/internal/domain/connection/tokens.go#Service.Revoke) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials)

## Security notes

- The OAuth router reads no cookie and sends no `Access-Control-Allow-Credentials`, so a foreign
  origin gains nothing by calling it (rules 1 and 2). Authorize is a navigation and gets no CORS.
- While connections are off, an unavailable feature and a missing path give the same `404` bytes
  (rules 3 and 8). A fault reading the switch is a `500`, and it is not the same bytes as a `404`.
- One `invalid_grant` answer for every refused grant leaves no oracle (rule 18).
- The request logger never logs a query string, which holds the app's state and challenge (rule 1).
- See [[adr-0021-mcp-connections-oauth-pkce]] and [[threat-model]].

## Tests that pin it

- `backend/internal/server/oauth_server_test.go#TestOAuthCORS`, `#TestOAuthHandler_OuterStack`, `#TestOAuthHandler_IgnoresCookies`.
- `backend/internal/server/oauth_metadata_test.go#TestMetadata_AuthorizationServer`, `#TestMetadata_FromBaseURLNotHost`, `#TestMetadata_OffIs404`.
- `backend/internal/server/oauth_register_test.go#TestRegister_Created`, `#TestRegister_Limits`, `#TestRegister_WrongMethodIs405WhileOn`.
- `backend/internal/server/oauth_review_test.go#TestRegister_NothingCreatedRefundsTheCharge`; `backend/internal/server/oauth_register_internal_test.go#TestRegistrationWroteNothing`.
- `backend/internal/server/oauth_authorize_test.go#TestAuthorize_ErrorsNeverRedirect`, `#TestAuthorize_CookieAttributes`, `#TestAuthorize_Limited`, `#TestAuthorize_LimiterFaultRefuses`.
- `backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableConnectionsSwitchIs500`, `#TestOAuth_AnUnreadableAllowListIs500`, `#TestOAuth_ADamagedAllowListStaysUnavailable`, `#TestOAuth_RevokeKeepsWorkingWhenTheSwitchCannotBeRead`.
- `backend/internal/server/oauth_token_test.go#TestToken_FormOnly`, `#TestToken_UnknownClientIsInvalidClient`, `#TestToken_IssuesAPair`, `#TestToken_Limited`.
- `backend/internal/server/oauth_revoke_test.go#TestRevoke_Always200AndDeletes`, `#TestRevoke_WorksWhileOff`, `#TestRevoke_Limited`.
- `backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413`, `#TestOAuthToken_NoStore`, `#TestOAuthToken_ScopeNotOwnedIs400InvalidScope`.

## Rebuild checklist

- [x] C1 tables linked
- [x] C2 every endpoint with method, path, operationId and who may call
- [x] C3 n/a: no tool
- [x] C4 settings and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 audit linked
- [x] C7 UI linked
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0021-mcp-connections-oauth-pkce]], [[adr-0011-rate-limits-in-database]]
- [x] C10 open questions flagged
- [x] C11 every endpoint's contract is stated here

## Open questions

- None open for this note's rules. The two token endpoints use different HTTP Basic realms
  (`Basic realm="oauth"` on `/oauth/token`, `Basic realm="go-help-desk"` on
  `/api/v1/auth/oauth/token`); both are stated in DESIGN.md and both are in the code (rules 17 and 24).
