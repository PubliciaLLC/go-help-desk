---
title: "ADR-0021: Assistants connect through OAuth 2.1 authorization code with PKCE, and their tokens work only at /mcp"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/middleware/connection.go
  - backend/internal/domain/connection/service.go
  - backend/internal/domain/connection/allowlist.go
  - backend/internal/domain/connection/rules.go
  - backend/internal/server/routes.go
  - backend/internal/server/server.go
design_sections:
  - "MCP connections: OAuth authorization code with PKCE (1.3.0)"
  - "Why this shape"
  - "What is supported, and what is not"
  - "Redirect URIs"
  - "A request with a connection token becomes a viewer"
migrations:
  - "000076"
openapi_tags:
  - "MCP connections"
  - "Admin: MCP connections"
aliases: [ADR-0021, MCP connections OAuth, connection tokens]
---
# ADR-0021: Assistants connect through OAuth 2.1 authorization code with PKCE, and their tokens work only at /mcp

- **Decision status:** Proposed
- **Date:** 2026-11-27 (the connection rules first appear in source in commit 5938fb05, "feat(connection): domain rules and service for MCP connections (H6)"; the date the decision was taken is not recorded)
- **Decided by:** the owner ("Owner decision." in DESIGN, section "MCP connections: OAuth authorization code with PKCE (1.3.0)")

## Context

People want AI assistants (MCP clients) to act with their own access. Three ways were on the table. A requester API key is a long-lived bearer secret that the person copies by hand, and keys would reach the least supervised users. A copied session cookie is the whole web session, with no scope and no name, and it can only be revoked by signing out everywhere. A per-app token that the person approves in the browser can be scoped, named and revoked one connection at a time. DESIGN chooses the last. (spec: DESIGN.md, section "Why this shape")

The shape follows MCP's authorization revision. The help desk is both the OAuth resource server and the authorization server, in one program and one database. (spec: DESIGN.md, section "Why this shape")

## Decision

A person approves each MCP connection in the browser, and consent is asked every time. Nothing is remembered silently. The consent page has three routes under `/api/v1/connect`: request, approve and deny. Each of the three handlers begins with the same check: connections are turned on, the redirect allow-list can be read, and the caller is not a machine credential. A turned-off feature, or a stored allow-list that does not parse, answers `404 unavailable`. A failed read of the switch or of the allow-list is not an answer about the feature: it is `500 internal_error`, logged (#742), so an outage does not look like "connections are off". An API key or an OAuth client gets `403 session_required` on all three routes. (src: backend/internal/server/handler_connect.go#Server.connectOpen) (test: backend/internal/server/handler_connect_test.go#TestConsent_MachineCredentialRefused)

The approve route also carries router middleware, which runs before its handler. The caller needs one of the roles `admin`, `staff` or `user` (`RequireRole`) and must not be a machine credential (`DenyMachineCredentials`). The session must have passed the second factor (`RequireMFA`), must owe no password change (`RequirePasswordCurrent`), and must hold a fresh proof from the last 15 minutes (`RequireRecentAuth`). (src: backend/internal/server/routes.go#Server.connectRouter) (src: backend/internal/server/handler_connect.go#Server.handleConnectApprove) (test: backend/internal/server/handler_connect_test.go#TestConsent_StaleProofAsks)

A restricted session (one that the factor rules mark restricted, `auth.Restricted`) is refused by the root `CleanupOnlyGate` before these checks, because the approve route is not in `cleanupOnlyAllow`. The owner's connected apps are not on that list either, so a restricted session neither reads nor disconnects them. (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate)

The request and deny routes carry no router middleware. The holder of the browser's binding cookie may read an error request, or cancel a request, without signing in. Both routes take a per-address rate budget after that first check and before they read any row; over it, the answer is `429` with `Retry-After`. (src: backend/internal/server/handler_connect.go#Server.connectLimit) The request route shows a pending request only to a signed-in caller (`401` otherwise) whose session has finished signing in. The handler runs the `RequireMFA` check itself, so a session that owes the second factor or a password change gets `403`. (src: backend/internal/server/handler_connect.go#Server.handleConnectRequest) (test: backend/internal/server/handler_connect_test.go#TestConsent_HalfSignedInRefused)

An approval creates a connection. The connection gives the app two opaque tokens, both stored only as SHA-256 hashes:

- an access token, `ghd_at_` plus 32 random bytes, valid one hour (`AccessTTL`), capped at the connection's expiry;
- a refresh token, `ghd_rt_` plus 32 random bytes, valid 30 days from issue (`RefreshTTL`), capped at the connection's expiry as well, and rotated on every use;
- the connection itself, valid 90 days from approval (`GrantTTL`), after which the person approves again.

(src: backend/internal/domain/connection/rules.go#AccessTTL) (src: backend/internal/domain/connection/rules.go#HashSecret)

A connection token acts as the person, at the person's current role. The connection stores its audience, the resource `<issuer>/mcp` (`resourcePath` is `/mcp`), and `ConnectionAuth` accepts a token only at that audience. `ConnectionAuth` is the last authenticator in the `ProtectMCP` chain, after the session, API key and OAuth client checks, and it is the only place that reads a connection token. It accepts a token only while connections are on; a refusal sets no actor, so the answer is the `401` of the role check whatever the cause, and a fault reading the switch or the token is a `500`, never a refusal. The token works on every MCP mount (`/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message`). On every `/api/v1` route a connection token is treated as no credential: the answer is the same as for a request with no credential. (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/server.go#Server.ProtectMCP)

> [!question] DESIGN's Authentication Methods table says a connection token is accepted "on `/mcp` only", beside the SSE mounts `/mcp/sse` and `/mcp/message`. The code accepts a connection token on every mount that `ProtectMCP` wraps, and a test opens `/mcp/sse` with one and gets 200. Is "only" meant against `/api/v1`, or against the SSE mounts? (src: backend/internal/server/server.go#Server.ProtectMCP) (spec: DESIGN.md, section "Authentication Methods")

The protocol rules are fixed:

- Only PKCE with method `S256` is accepted. A request with no challenge, or with `plain`, is refused. (src: backend/internal/domain/connection/service.go#Service.Authorize)
- A connection can carry only `tickets:read` and `tickets:write`, and `tickets:write` brings `tickets:read` with it. Any other help desk scope is refused (`invalid_scope`). A string that is not a help desk scope is ignored. A request that names neither grantable scope gets both. (src: backend/internal/domain/connection/rules.go#Grantable) (src: backend/internal/domain/connection/rules.go#Scopes)
- A redirect URI must be `https`, or `http` on `127.0.0.1`, `[::1]` or `localhost`. A fragment, userinfo, a URI over 2,000 bytes or any byte outside printable ASCII is refused, and the help desk's own host is refused as a callback. (src: backend/internal/domain/connection/rules.go#ParseRedirect)
- When the administrator sets `mcp_connection_redirect_hosts`, registration, authorize and approve all check the allow-list. An allow-list that is stored but does not parse fails closed: the three answer "unavailable" and never mean "no restriction". A read that fails is a fault (`500` on the consent routes, `server_error` on the OAuth routes), also never "no restriction". (src: backend/internal/server/oauth_register.go#Server.redirectAllowList) (src: backend/internal/domain/connection/allowlist.go#AllowList.Admits) (test: backend/internal/server/oauth_register_test.go#TestRegister_AllowListUnreadableFailsClosed)
- Limits: an authorization code lives 60 seconds (`CodeTTL`), a pending request 10 minutes (`RequestTTL`), and a person holds at most 20 connections (`MaxGrantsPerUser`). One origin may hold at most 10 live authorization requests per app (`MaxPendingPerOriginClient`) and 100 in all (`MaxPendingPerOrigin`). A registration may carry at most 10 redirect URIs (`maxRedirectURIs`). A client id starts `ghd_pc_` (`clientIDPrefix`), and a PKCE verifier is 43 to 128 characters (`verifierMin`, `verifierMax`). (src: backend/internal/domain/connection/rules.go#CodeTTL)

## Alternatives rejected

Recorded in DESIGN, section "Why this shape" and "What is supported, and what is not":

- Requester API keys (long-lived, hand-copied, given to the least supervised users).
- Copying the session cookie into a tool.
- Client ID metadata documents (an SSRF surface; DESIGN says to revisit in 1.3.x through `safehttp`).
- Private-use redirect schemes such as `cursor://`.
- OpenID Connect. The help desk is not an identity provider, and `openid`, `profile`, `email` and `offline_access` in `scope` are ignored.
- Implicit flow, password grant and `response_type=token`.
- Confidential clients. No client secret is ever issued.
- Token introspection, client configuration, JAR and PAR.
- A `403 insufficient_scope` step-up on `/mcp`. The person reconnects instead.
- Remembered consent.
- Pre-registered public clients. Registration plus the allow-list covers "only these assistants".

## Since then

- An org-wide disconnect takes every account's row before it reads or deletes (#732). `RevokeAll` (every connection) and `RevokeAllForClient` (one app) both call `LockAccountsForConnectionEnd` first. It locks every user row, in id order, with the lock an approval holds, so an approval in flight is waited for and its connection is deleted with the rest. A failed lock deletes nothing. (src: backend/internal/domain/connection/grants.go#Service.RevokeAll) (src: backend/internal/domain/connection/grants.go#Service.RevokeAllForClient) (src: backend/queries/oauth_connections.sql:250) (test: backend/internal/domain/connection/tokens_test.go#TestOrgWideRevokeLocksTheAccountsFirst)
- **Faults are faults (#742).** The OAuth endpoints (`/oauth/register`, authorize, token, the metadata documents and the method-not-allowed answer) read whether connections are on through `connectionsState`, which returns an error. A failed read answers `500 server_error` in the OAuth envelope and is logged. Before, a failed read was answered as if the switch were off, with a `404`. A registration's rate charge is now given back only when it is certain no client row was created: the three refusals decided before any write and an identical registration that created nothing. Any other error may have come after the insert, so the charge stays. (src: backend/internal/server/oauth_register.go#registrationWroteNothing) (src: backend/internal/server/connections.go#oauthConnectionsFault) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableConnectionsSwitchIs500) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableAllowListIs500) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_ADamagedAllowListStaysUnavailable)
- **What a refusal by the rate limit says (S-37).** The three OAuth endpoints that count calls do not answer alike, and the code is the authority. A refused registration answers `429 temporarily_unavailable` with `Retry-After: 3600`, the whole hourly window, an upper bound and never too early. The token endpoint answers `429 temporarily_unavailable` with `Retry-After` as the whole seconds left in the refused key's window (at least 1). The authorize endpoint is a browser page, so a refusal is a `302` to the connect page with the reason `rate_limited` and carries no `Retry-After`. A fault in the limiter's own read answers `500 server_error` on all three and refuses the request, because these endpoints store rows. The consent routes (request and deny) answer the API envelope `429 rate_limited` with `Retry-After` through `tooManyAttempts`, not the OAuth envelope. (src: backend/internal/server/oauth_register.go#registerRetryAfter) (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (test: backend/internal/server/oauth_token_test.go#TestToken_Limited)

## Consequences

- Revocation is immediate. The owner's role is read on every request, and a stored hash means a revoked token stops working at once. (spec: DESIGN.md, section "Tokens (`POST /oauth/token`)")
- An assistant can never reach an `/api/v1` route, so a connection cannot change settings, users or credentials. The API keys and OAuth clients described in [[oauth-clients-and-service-users]] are a separate path and are not changed by this decision.
- Refresh reuse after the 10-second grace period revokes the whole connection. (spec: DESIGN.md, section "What is supported, and what is not")
- An allow-list entry that is a bare host (for example `claude.ai`) admits any `https` path on that host, on any port. DESIGN documents and tests this behaviour (`mcp_connection_redirect_hosts`). The allow-list editor's help tells the administrator to prefer the app's full callback address. DESIGN describes the danger: a page on an allowed host that leaks its own URL could carry a code to whoever registered that path. DESIGN does not record this as an accepted risk, so it is not listed in [[accepted-risks]].

> [!question] Should the bare-host behaviour be recorded as an accepted risk in [[accepted-risks]]? The owner decides. This note does not decide it.

## Tests that pin it

- (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PlainPKCERefused): the authorize endpoint refuses a plain PKCE challenge.
- (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute): on every `/api/v1` route, a request with a connection token gets the same answer as a request with no credential: `401` on a route that needs a credential, and the route's own answer on a public route.
- (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_EveryRefusalIsTheSame401): every refusal of a connection token on `/mcp` is the same 401, so the answer does not reveal which check failed.
- (test: backend/internal/server/oauth_register_test.go#TestRegister_AllowListUnreadableFailsClosed): an allow-list that does not parse refuses registration, with the answer of a feature that is off.
- (test: backend/internal/server/oauth_token_test.go#TestRefresh_Rotates): a refresh token is replaced on use.
- (test: backend/internal/server/oauth_token_test.go#TestRefresh_ReuseAfterGraceRevokes): reuse after the grace window revokes the connection.
- (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_OwnerRoleReadPerRequest): the owner's current role decides what the token reaches.
- (test: backend/internal/server/handler_connect_test.go#TestConsent_MachineCredentialRefused): an API key, an administrator's API key and an OAuth client each get `403 session_required` on the request, deny and approve routes, and the pending request is left unchanged.
- (test: backend/internal/server/handler_connect_test.go#TestConsent_HalfSignedInRefused): a session that owes the second factor or a password change gets `403` on the request and approve routes, sees nothing of the request and gets no connection.

## Do not "fix"

- Do not let a connection token reach `/api/v1`, and do not add a bearer-key path for assistants. Both undo the "works only at /mcp" boundary.
- Do not widen `Grantable` beyond `tickets:read` and `tickets:write` to make an assistant more capable. Reach is decided by the person's role and the capability table, not by this list.
- Do not make an unreadable allow-list mean "no restriction".
- Do not add client ID metadata documents or private-use redirect schemes without a new ADR. Both are listed as rejected.
- Do not remember consent to save the person a click.

## What would reverse it

A new ADR that supersedes this one. The one trigger DESIGN names is client ID metadata documents, which DESIGN says to revisit in 1.3.x through `safehttp`. (spec: DESIGN.md, section "What is supported, and what is not")

## Sources

- (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)")
- (spec: DESIGN.md, section "Why this shape")
- (spec: DESIGN.md, section "What is supported, and what is not")
- (spec: DESIGN.md, section "Redirect URIs")
- (spec: DESIGN.md, section "Tokens (`POST /oauth/token`)")
- (spec: DESIGN.md, section "A request with a connection token becomes a viewer")
- (src: backend/internal/middleware/connection.go#ConnectionAuth)
- (src: backend/internal/domain/connection/service.go#Service.Authorize)
- (src: backend/internal/domain/connection/service.go#Service.Approve)
- (src: backend/internal/domain/connection/allowlist.go#AllowList.Admits)
- (src: backend/internal/domain/connection/rules.go#ParseRedirect)
- (src: backend/internal/domain/connection/rules.go#Grantable)
- (src: backend/internal/server/routes.go#Server.connectRouter)
- (src: backend/internal/server/handler_connect.go#Server.connectOpen)
- (src: backend/internal/server/handler_connect.go#Server.handleConnectRequest)
- (src: backend/internal/domain/connection/rules.go#Scopes)
