---
title: "Review: oauth-and-well-known"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: oauth-and-well-known

Accuracy review of [[oauth-and-well-known]] at the pinned commit. Zero-tolerance area (MCP connections, security): all 24 numbered rules and all 6 edge cases were checked against the handlers.

## Summary verdict

**FAIL (one WRONG claim in a zero-tolerance note).** The wire contract is right: all 24 rules and all 6 edge cases equal the code, field for field and status for status. The failure is one sentence under "Events and audit", which says register and authorize write audit entries. They write none. The fix is one sentence (fix 1); nothing else in the note needs more than a small addition.

Counts: 43 claims checked (24 rules, 6 edge cases, 1 diagram, 8 interface rows, 2 configuration lines, 1 events sentence, 1 concepts line; the open questions are covered below). 1 wrong, 2 imprecise, 0 unverifiable.

This note describes the code at the pinned commit. It does not describe the unmerged MFA work and says nothing about CI.

## Method

Read in full: `oauth_server.go`, `oauth_metadata.go`, `oauth_register.go`, `oauth_authorize.go`, `oauth_token.go`, `oauth_revoke.go`, `handler_oauth_token.go`, `oauthAllow` and `oauthError` in `connections.go`, `rootmux.go`, and the audit writes of package `connection` (`service.go`, `tokens.go`, `grants.go`, `entries.go`). The eight operationIds were read from `docs/api/openapi.yaml`. The tests cited were read by name and, where a claim hung on one, by body; none was run (they need the shared database).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Stack: client address, security headers, request id, panic guard, a logger of method, path, status and duration, then CORS; no origin guard; no session | Rule 1 | TRUE | the six `r.Use` lines of `OAuthHandler`; `oauthRequestLogger` logs `method`, `path`, `status`, `ms` | none |
| 2 | CORS headers and the `OPTIONS` answer; none on `/oauth/authorize`; no `Allow-Credentials` | Rule 2 | TRUE | `oauthCORS` | none |
| 3 | Unknown path `404 {"error":"not_found"}`; wrong method `405 invalid_request` with `Allow: POST` or `GET` only while effective, else the same 404 | Rule 3 | TRUE | `oauthNotFound`, `oauthMethodNotAllowed` | none |
| 4 | Error shape, `no-store`, `Pragma: no-cache` | Rule 4 | TRUE | `oauthError` | none |
| 5 | Token and revoke: `429 temporarily_unavailable`, `Retry-After` whole seconds at least 1; a counter fault `500 server_error` | Rule 5 | TRUE | `oauthAllow`: `max(1, ceil(seconds))` | none |
| 6 | Protected-resource document: five members; `resource` is the issuer plus the form's own path | Rule 6 | TRUE | `handleProtectedResource`; `connection.Grantable()` is `tickets:read`, `tickets:write` | none |
| 7 | Authorization-server document: twelve members and their values; no `client_credentials` | Rule 7 | TRUE | `handleAuthorizationServer`, member by member | none |
| 8 | URLs from `BASE_URL`, `no-store`, 404 while not effective | Rule 8 | TRUE | `effectiveIssuer`, `oauthJSON` | none |
| 9 | Register order and refusals; 16 KiB; other members ignored | Rule 9 | TRUE | `handleOAuthRegister`, `readRegistration`, `maxRegisterBody = 16 << 10` | none |
| 10 | Two hourly buckets charged first; `429` with `Retry-After: 3600`; refunded when no client is created | Rule 10 | TRUE | the `charges` loop; `registerRetryAfter = time.Hour`; `if err != nil \|\| !created { refund }` | none |
| 11 | `201` with six members and `client_name` when present; the same metadata returns the same client | Rule 11 | TRUE | the `body` map | none |
| 12 | Authorize: every answer a `302` to the relative `/connect`; fault `500 server_error`; `no-store`; no session | Rule 12 | TRUE | `handleConnectionAuthorize` | none |
| 13 | The eight query parameters; `request`, `request_uri` and a repeated parameter flagged for the service; S256 only | Rule 13 | TRUE | the `AuthorizeInput` literal, `HasRequestObject`, `Repeated` | none |
| 14 | Cookie name by scheme, `Path=/`, `HttpOnly`, `SameSite=Lax`, `Max-Age` 600 | Rule 14 | TRUE | `connectCookie`; `connection.RequestTTL = 10 * time.Minute` | none |
| 15 | Token order: effective, budget, form (64 KiB, no repeat, body only), `grant_type`, client | Rule 15 | TRUE | `handleConnectionToken`, `readOAuthForm`, `maxTokenBody = 64 << 10` | none |
| 16 | `client_id` from the body, else Basic username; secret never read; mismatch `400`; unknown client `401` with the challenge only when Basic was sent | Rule 16 | TRUE | `oauthClientID` | none |
| 17 | Required and optional parameters per grant; `invalid_target`, `invalid_scope`; one `invalid_grant` for every refused grant | Rule 17 | IMPRECISE | all stated outcomes are right. One is left out: the service can also answer `connection.ErrUnknownClient`, which the handler turns into `401 invalid_client` "unknown client" with no challenge | fix 2 |
| 18 | Success `200`, `no-store`, five members, `scope` space-separated | Rule 18 | TRUE | the `connection.Issued` case | none |
| 19 | Revoke: 404 only with no connection service; works while off; budget; `token` required | Rule 19 | TRUE | `handleConnectionRevoke` | none |
| 20 | Any token `200`, empty body, `no-store`; its own client deletes the whole connection | Rule 20 | TRUE | the handler; `connection.Service.Revoke` | none |
| 21 | Client credentials only; `/api` envelope; `no-store` | Rule 21 | TRUE | `handleOAuthToken` uses `Error(...)` | none |
| 22 | Form (64 KiB, `413`, no repeated field, Basic halves form-decoded) or JSON (header ignored); `415` otherwise; secret beside Basic or a differing `client_id` `400` | Rule 22 | TRUE | `readTokenRequest`, `readBasic` | none |
| 23 | Unknown client and wrong secret the same `401`; switched off told only after the secret matched; store fault `500` | Rule 23 | TRUE | `grantClientCredentials`, in that order | none |
| 24 | `200` with an HS256 JWT, `Bearer`, `expires_in` 3600, `scope` | Rule 24 | TRUE | `auth.IssueAccessToken` (`SigningMethodHS256`, `accessTokenTTL = time.Hour`) | none |
| 25 | `GET /oauth/register`: 405 while on, 404 while off | Edge case 1 | TRUE | claim 3 | none |
| 26 | A forged `Host` does not change the document | Edge case 2 | TRUE | the documents read `s.cfg.BaseURL` only | none |
| 27 | A token request sent as JSON: `400 invalid_request` | Edge case 3 | TRUE | `readOAuthForm` media-type check | none |
| 28 | Revoking another client's token: `200`, nothing deleted | Edge case 4 | TRUE | `GrantByTokenAndClient` finds nothing, `Revoke` returns nil | none |
| 29 | Cross-origin request to authorize: no CORS headers | Edge case 5 | TRUE | `oauthCORS` early return | none |
| 30 | `client_credentials` sent to `/oauth/token`: refused | Edge case 6 | TRUE | `400 unsupported_grant_type` | none |
| 31 | Interfaces table: eight operationIds and who may call | Interfaces | TRUE | `oauthProtectedResourceRoot`, `...Mcp`, `...McpSse`, `oauthAuthorizationServer`, `oauthRegister`, `oauthAuthorize`, `oauthConnectionToken`, `oauthRevoke`, `oauthToken` all exist in the OpenAPI file | none |
| 32 | `OAUTH_RATE_LIMIT_PER_MINUTE` is the token endpoint's budget | Configuration | TRUE | `connections.go`: `ratelimit.New(s.rateStore, "oauth-token", s.cfg.OAuthRateLimitPerMinute, time.Minute)` | none |
| 33 | `JWT_SECRET` signs the client-credentials token | Configuration | TRUE | `IssueAccessToken(client, scopes, s.cfg.JWTSecret)` | none |
| 34 | "Register, authorize and the token endpoint write the connection audit entries" | Events and audit | WRONG | `Service.Register` and `Service.Authorize` use the plain store and write no audit entry. The token endpoint writes one only when a code is replayed or a refresh token is reused (`revokeReplay`), never on a successful exchange or refresh. Revoke, which the sentence leaves out, writes `clientRevokedEntry` when it deletes a connection. The connections chapter says the same: "Not audited: registration, authorize, deny, a successful code exchange, a refresh" | fix 1 |
| 35 | The client-credentials endpoint records last use, not an audit entry | Events and audit | TRUE | `TouchOAuthClient`, best effort | none |
| 36 | Issuer: origin of `BASE_URL`, lower case, default port dropped, no trailing slash | Concepts | TRUE | `Issuer` | none |
| 37 | "One `invalid_grant` answer for every refused grant leaves no oracle" | Security notes | TRUE | `invalidGrantDesc` and its comment | none |
| 38 | "The request logger never logs a query string" | Security notes | TRUE | `oauthRequestLogger` logs `r.URL.Path` | none |
| 39 | Rule 10 does not say what a fault in the register counter answers | Rule 10 | IMPRECISE | rule 5 gives the `500 server_error` for token and revoke only. Register and authorize also answer `500 server_error` when a bucket cannot be read (and register refunds the charges already taken) | fix 3 |

## Diagram check

The sequence is right and in code order: both discovery documents, register (`201`), authorize (`302` to `/connect?request=` with the binding cookie), the consent routes, the token exchange, then `/mcp` with a `ghd_at_` bearer (`connection.AccessPrefix`). The approve answer does carry `redirect_to` (`handler_connect.go`). No error.

## Open questions check

1. The two realms: real. `Basic realm="oauth"` in `oauth_token.go`, `Basic realm="go-help-desk"` in `challengeBasic`.
2. `Retry-After: 3600` on register against the seconds left on token and revoke: real, and the code comment on `registerRetryAfter` says it is deliberate ("the whole window, an upper bound and never too early"). DESIGN.md allows it, so this is not a disagreement; the question could be closed by quoting that comment.

## Gaps (what a rebuilder would have to guess)

1. The `error_description` texts are given for some refusals and not others. They are fixed strings a client may show; a rebuilder who wants byte-equal answers needs them (for example "send the registration as application/json", "a parameter was repeated", "grant_type is required").
2. The rate-limit buckets are named only loosely ("the address's budget"). The key is `oauthLimitKey` and the budgets are in the rate-limits note; the note links there, which is enough.
3. Revoke ignores a mismatch between the body `client_id` and the Basic username (it takes the body's). The token endpoint refuses it (rule 16). The note does not say revoke differs.
4. A malformed Basic header on the client-credentials endpoint (not decodable) is `401 invalid_client` with the challenge. Not stated.

## Disagreements between DESIGN.md and the code that this review confirms

None in this note. The register `Retry-After` is within what DESIGN.md "Registration (`POST /oauth/register`)" allows.

## Required fixes

1. Events and audit, old: `Register, authorize and the token endpoint write the connection audit entries described in [[mcp-connections]]; the client-credentials endpoint records the client's last use, not an audit entry.` -> new: `Register and authorize write no audit entry, and neither does a successful code exchange or refresh. The token endpoint writes one only when it deletes a connection because a code was replayed or a refresh token was reused, and revoke writes one when it deletes a connection; both are described in [[mcp-connections]]. The client-credentials endpoint records the client's last use, not an audit entry.` Add `(src: backend/internal/domain/connection/tokens.go#Service.Revoke)`.
2. Rule 17: add `An app that stops existing between the handler's check and the grant is `401 invalid_client` "unknown client", with no challenge.`
3. Rule 10: add `A bucket that cannot be read is `500 server_error`, and any charge already taken is refunded; authorize answers the same `500` for its own bucket.`
4. Rule 19: add `Unlike the token endpoint it does not refuse a body `client_id` that differs from the Basic username; the body's is used.`

## What could not be checked

- No test was run. Every claim was traced to handler code; where a rule cites a test for a behaviour of the connection service (replay revokes the connection, the same metadata returns the same client), the service code was read and the test only by name.
- The service-level validation order inside `Service.Authorize` and `Service.Exchange` belongs to the connections chapter and was not re-traced here.
