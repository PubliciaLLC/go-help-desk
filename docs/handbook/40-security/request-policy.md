---
title: Request policy
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/origin_guard.go
  - backend/internal/server/mcp_origin.go
  - backend/internal/server/respond.go
  - backend/internal/apierr/**
  - backend/internal/server/handler_oauth_token.go
  - backend/internal/server/handler_passkeys.go
  - backend/internal/middleware/auth.go
  - backend/internal/server/spa.go
  - backend/internal/server/handler_logo.go
  - backend/internal/server/handler_site_icon.go
  - backend/internal/server/oauth_register.go
  - backend/internal/server/oauth_token.go
  - backend/internal/server/handler_me_sessions.go
design_sections:
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - One request policy
  - Small items
  - What an existing install or script sees
migrations: []
openapi_tags: []
aliases: [origin guard, CSRF defence, decodeJSON, one request policy]
---
# Request policy

Every request that reaches the REST API or the MCP routes meets the same origin
check before a handler acts on it, and every refusal it or the routing layer makes
uses one error envelope. A REST handler reads its JSON body through one reader with
its own refusals; an MCP body is not read by that reader (it is capped at 1 MiB by
`mcp.limitBody` and parsed by the MCP library; see [[mcp-server]]). This note states
those rules exactly, lists the routes that read a body some other way, and says what
the policy does not cover.
It is the cross-site request forgery (CSRF) defence of the application: there is no
CSRF token.

**Spec:** `DESIGN.md`, sections "API hardening (1.3.0): request policy and credential
lifecycle", "One request policy", "Small items" and "What an existing install or
script sees". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the origin guard (where it is mounted, its rule, its exemption, its refusal, its
memory and log), the `decodeJSON` family and its refusals, the body readers that are
not `decodeJSON`, the error envelope, the rule that an explicit machine credential
beats the session cookie, and the paging refusals that DESIGN files under the same
heading.

Out: the order of every middleware ([[request-lifecycle]]); the security headers and
CSP ([[headers-and-csp]]); fresh proof and step-up ([[fresh-proof-reauth]]); the
credential lifecycle half of the same DESIGN section ([[credential-lifecycle]]);
client addresses and rate limits ([[rate-limits]]); the route table
([[route-map]], [[parity-matrix]]); every error code ([[error-codes]],
[[errors-and-envelope]]); the OAuth endpoints' own CORS and error shape
([[mcp-connections]]).

## Concepts

- [[glossary#BASE_URL]]: its origin is the only browser origin the guard accepts.
- Origin: `scheme://host:port` as a browser sends it in the `Origin` header. The
  guard compares a canonical form that always carries the port.
- `Sec-Fetch-Site`: a header browsers send that says whether a request is
  `same-origin`, `same-site`, `cross-site` or `none` (typed by the user).
- [[glossary#Machine credential]]: an API key or OAuth client token; an explicit
  `Authorization` header that names one wins over the session cookie.

## Data

Not applicable: the request policy reads and writes no table. The origin guard keeps
its memory of refusals in process memory only (rules 10 and 11).

## Rules

### Where the guard runs

1. The origin guard is mounted once in the `/api/` router, before every
   authenticator, and once in the `/mcp` chain, before the `mcp_enabled` check and
   every authenticator. So a foreign-origin request from a restricted session gets
   `403 origin_not_allowed`, not `403 mfa_cleanup_required` (the gate runs after the guard;
   see [[authn-overview#Rules]] rule 27). (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
2. The guard is not mounted on the OAuth router (`/oauth/*`, `/.well-known/*`) or the
   SPA handler; those endpoints read no session cookie. (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/rootmux.go#NewRootMux) (spec: DESIGN.md, section "One request policy")
3. The guard also runs for an `/api/` path that no route answers and for a method no
   route allows, so a foreign origin gets `403 origin_not_allowed` and not the `404`
   or `405`. (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/request_policy_test.go#TestRequestPolicy_AppliesToUnroutedRequests)

### The rule

4. `POST /api/v1/auth/saml/acs` is the one exemption: an exact comparison of method
   `POST` and path `/api/v1/auth/saml/acs` (`samlACSPath`). A `GET` to that path, a
   path below it and the sibling `/api/v1/auth/saml/login` are not exempt: the guard
   checks them like any other request. (src: backend/internal/server/origin_guard.go#samlACSPath) (src: backend/internal/server/origin_guard.go#originGuard.refuses) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLACSIsExempt)
5. When an `Origin` header is present, on any method, the request passes only if
   there is exactly one `Origin` line and it equals `BASE_URL`'s origin after both are
   put in canonical form; otherwise it is refused. (src: backend/internal/server/mcp_origin.go#originPolicy.allows) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RepeatedOriginIsRefused)
6. The canonical form is lower-case `scheme://host:port` with the port always written
   (80 for `http`, 443 for `https`) and IPv6 in brackets in its shortest form. Only
   `http` and `https` are accepted. A value is refused, not interpreted, when it holds
   any byte at or below space or at or above `0x7f`, a `/`, `?`, `#`, `@`, `%` or `\`
   in the authority, a trailing `:`, port 0 or a port above 65535, or brackets that do
   not hold an IPv6 address. `null` is refused. (src: backend/internal/server/mcp_origin.go#canonicalOrigin) (test: backend/internal/server/mcp_origin_test.go#TestOriginPolicy_Allows)
7. `BASE_URL`'s origin is built from its scheme and host only; its path, query and
   userinfo are ignored. When `BASE_URL` yields no usable origin, every request that
   carries an `Origin` header is refused. (src: backend/internal/server/mcp_origin.go#newOriginPolicy) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed)
8. When no `Origin` header is present and the method is not `GET`, `HEAD` or
   `OPTIONS`, a `Sec-Fetch-Site` header, if present, must be exactly `same-origin` or
   `none` (several lines are joined with `, ` first, so two lines never match). A
   request with neither header passes. (src: backend/internal/server/origin_guard.go#originGuard.refuses) (src: backend/internal/server/origin_guard.go#safeMethod) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows)

### The refusal

9. A refusal is `403 origin_not_allowed` in the JSON envelope, with the message
   "This request came from <received>, but this help desk is configured as <BASE_URL
   origin>. If that is not the address in your browser, the administrator must set
   BASE_URL to it." `<received>` is the `Origin` lines joined with `, `, or
   `Sec-Fetch-Site: <value>`, with control bytes (below `0x20` and `0x7f`) removed and
   cut to 200 bytes; invalid UTF-8 left by the cut (an incomplete sequence) is then
   dropped too, so the shown value can be up to 3 bytes shorter than 200. `<BASE_URL origin>` drops the default port (`:443` for https,
   `:80` for http); when `BASE_URL` has no usable origin it is `scheme://host` as
   written, or `BASE_URL` itself (or `(BASE_URL is not set)` when it is empty). (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/origin_guard.go#sanitizeReceived) (src: backend/internal/server/origin_guard.go#showOrigin) (src: backend/internal/server/origin_guard.go#newOriginGuard) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_MessageNamesBothOrigins)
10. The guard remembers refusals per process, for the administrator's security
    warning `origin_refused`: only a single `Origin` line of at most 200 bytes that
    parses as an origin (kept as `scheme://host[:port]` without the default port), or
    a `Sec-Fetch-Site` of `cross-site` or `same-site`; anything else is repeated in the
    message and the log but not remembered. It keeps at most 32 entries and, when
    full, evicts the entry with the fewest refusals (the longest quiet among equals).
    Each remembered entry carries a kind (`origin` or `fetch_site`), which the warning
    uses to word it. The warning lists at most 5 entries seen in the last 24 hours, most
    refused first, and ties are broken by the most recent refusal.
    (src: backend/internal/server/origin_guard.go#originGuard.note) (src: backend/internal/server/origin_guard.go#originGuard.recentRefusals) (src: backend/internal/server/origin_guard.go#originSeenMax) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RefusedListCannotBeCrowdedOrPoisoned) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_SeenIsBounded) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RecentRefusals)
11. The guard logs one `WARN` "origin refused" with the received value, the expected
    origin, the method and the path, at most once a minute per received value; its
    record of logged values holds at most 64, and when it is full of values logged in
    the last minute a new value is not logged. (src: backend/internal/server/origin_guard.go#originGuard.note) (src: backend/internal/server/origin_guard.go#loggedMax) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_WarnRateLimited)
12. At start the server logs "browser requests are accepted only from <origin>
    (BASE_URL); requests from any other origin are refused", or a `WARN` that
    `BASE_URL` has no usable origin. (src: backend/cmd/server/main.go#emitOriginLine)

### Why there is no CSRF token

13. The session cookie is `HttpOnly`, `SameSite=Lax`, path `/`, lives 7 days, and is
    `Secure` when `BASE_URL` starts with `https://` (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies) (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes). `SameSite=Lax` stops other sites
    but not other origins of the same site, which the origin guard covers. The
    state-changing routes this note read are `POST`, `PUT`, `PATCH` or `DELETE` routes,
    except the four `GET` routes that the sign-in flows need, and `GET /oauth/authorize`
    (below). `GET /api/v1/auth/oidc/login`
    adds an OIDC state value to the visitor's session; it adds to the session and does not
    replace it, so it cannot sign anyone out (`Server.handleOIDCLogin`). `GET /api/v1/auth/saml/login`
    starts the SAML flow (`Server.handleSAMLLogin`). `GET /api/v1/auth/oidc/callback`
    (`Server.handleOIDCCallback`) and `GET /api/v1/auth/saml/complete` (`Server.handleSAMLComplete`)
    sign in and write a session. Each of the four is defended by its own state, nonce or
    hand-over check, not by the origin guard. `GET /oauth/authorize` stores a pending
    connect request (capped per client and address) and sets the binding cookie that the
    consent `POST` checks (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize)
    (src: backend/internal/domain/connection/service.go#Service.storeRequest)
    (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PendingRequestStoredAndCookieSet).
    The verify-email lookup `GET /api/v1/auth/verify-email` also spends the `verify-email:`
    budget (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64).
    (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete) (spec: DESIGN.md, section "One request policy")

13a. The MFA enrolment start is a `POST` (`Post("/mfa/enroll")`), not a `GET`, so that
    starting a factor change is not reachable by a `GET`. (src: backend/internal/server/routes.go#Server.meRouter)

> [!question] No test pins this.

### The JSON body

14. `decodeJSON` reads the body through a 1 MiB cap (`maxJSONBody`). It skips leading
    space, tab, CR and LF; a body that is empty or only those bytes is `400
    bad_request` "a JSON body is required", whatever its `Content-Type`. (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/respond.go#maxJSONBody) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
15. Once a non-space byte is found, the media type of `Content-Type` must be exactly
    `application/json` (parameters such as `charset` allowed); otherwise `415
    unsupported_media_type` "send the body as application/json". A missing header, a
    form, multipart and `application/vnd.x+json` are all refused. (src: backend/internal/server/respond.go#readJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
16. A body over 1 MiB is `413 request_too_large` "the request body is larger than 1
    MiB", including when the excess comes after the first JSON value. (src: backend/internal/server/respond.go#refuseJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) (test: backend/internal/server/error_shape_test.go#TestDecodeJSON_OversizeIs413)
17. The decoder disallows unknown fields: a member the target struct does not
    declare, at any depth, is `400 unknown_field` `unknown field "<name>"`, the name
    cut to 100 bytes followed by `...`. A map target takes any key. (src: backend/internal/server/respond.go#refuseJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_AMapTargetTakesAnyKey)
18. A value of the wrong type at a named field is `400 bad_request` `"<field path>"
    must be <a string | a number | true or false | an array | an object | a different
    kind of value>`; the last phrase is the fallback for a target kind outside the
    five. A body that is itself the wrong kind of value (an array where an object is
    wanted) names no field and is answered `400 bad_request` "invalid JSON". Text that
    is not JSON (or nests deeper than Go's decoder allows) is also `400 bad_request`
    "invalid JSON"; any data after the first value is `400 bad_request` "unexpected
    data after the JSON body". (src: backend/internal/server/respond.go#refuseJSON) (src: backend/internal/server/respond.go#wantedType) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
19. `decodeJSONOr` is the same decoder with a route's own message for a wrong type;
    one route uses it, `PATCH /me/email-preferences`. (src: backend/internal/server/respond.go#decodeJSONOr) (src: backend/internal/server/handler_me.go#Server.handleUpdateEmailPreferences) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSONOr_KeepsARoutesWordsForATypeError)
20. `decodeOptionalJSON` reads an empty or space-only body as "no change": it returns
    true and leaves the target untouched. A non-empty body is held to every rule above.
    Five handlers use it: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`,
    `POST /guest/resend`, `POST /me/sessions/revoke` and
    `POST /me/sessions/end-unverified` (counted by grep of `decodeOptionalJSON(` in the
    non-test files of `internal/server`).
    (src: backend/internal/server/respond.go#decodeOptionalJSON) (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_EmptyBodyRoutes) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_BodyIsValidatedAndRefusalsEndNothing)

> [!question] DESIGN.md's section "One request policy" says a body is refused "except on exactly three routes, which read it as `{}`". The code reads an empty body as `{}` on five routes (rule 20). The doc comment on `decodeOptionalJSON` lists four routes. DESIGN.md's section "Connections die with the owner's authority, and with recovery" gives `POST /me/sessions/revoke` an optional body. `TestJSONHygiene_EmptyBodyRoutes` probes three routes; `TestEndUnverified_BodyIsValidatedAndRefusalsEndNothing` probes the empty body of `POST /me/sessions/end-unverified`. (spec: DESIGN.md, section "One request policy") (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") (src: backend/internal/server/respond.go#decodeOptionalJSON)

21. A source scan fails the build when a function in `internal/server` reads a request
    body (`Body`, `ParseForm`, `ParseMultipartForm`, `FormValue`, `PostFormValue`,
    `FormFile`, `MultipartReader`) other than the listed readers: the decoder itself,
    the attachment, logo and site-icon multipart uploads (each with its own size
    cap), the client-credentials token endpoint's form branch (`readTokenRequest`, 64
    KiB, its own `413`), the RFC 7591 registration reader (16 KiB, unknown members
    ignored, RFC 7591 error shape), the root OAuth token and revoke form reader (64
    KiB, RFC 6749 error shape) and the passkey finish reader (rule 22). (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_NoHandlerDecodesABodyItself) (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/oauth_register.go#readRegistration) (src: backend/internal/server/oauth_token.go#readOAuthForm)
    The scan sees only a body selector on an `*http.Request` parameter inside
    `internal/server`. It cannot see a body that a library reads from the request (the
    SAML assertion consumer's form, read by the SAML library) or a body read in another
    package (`internal/mcp`, see the introduction). Each reader answers an
    oversize body in its own way: `readTokenRequest` answers `413 request_too_large`;
    the root OAuth form reader answers `400 invalid_request` "the request is too large or
    could not be read" (RFC 6749 shape, not 413); the registration reader answers
    `400 invalid_client_metadata` "the registration is too large or could not be read".
    (src: backend/internal/server/oauth_token.go#readOAuthForm) (src: backend/internal/server/oauth_register.go#readRegistration)
22. The passkey registration-finish and sign-in-finish handlers read the body through
    `capPasskeyBody`: a 64 KiB cap with `413 too_large` "request body is too large"
    (not `request_too_large`), `400 bad_request` for a read error, and no media-type
    check; the WebAuthn library then parses it. The cap and the 413 are pinned by
    `TestPasskeyFinish_BodyCapIs64KiB` (test: backend/internal/server/passkey_finish_faults_test.go#TestPasskeyFinish_BodyCapIs64KiB), which checks only that the body contains `too_large`, so it does not tell `too_large` from `request_too_large`. (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) (src: backend/internal/server/handler_passkeys.go#maxPasskeyBody)

> [!question] DESIGN.md's "One request policy" section says "One function in `respond.go`
> reads every JSON request body". The passkey finish bodies are JSON and are read by
> `capPasskeyBody`, with a different size, a different 413 code and no `Content-Type`
> check; the test allow-list records this as deliberate. DESIGN.md's "REST API" section
> does record the passkey cap (`413 too_large`), so the spec's own sections disagree. The
> RFC 7591 registration body is JSON too and is read by `readRegistration` (rule 21). (spec: DESIGN.md, section "One request policy") (src: backend/internal/server/handler_passkeys.go#capPasskeyBody)

### One error shape

23. Every refusal from a handler or middleware under `internal/server` and
    `internal/middleware` is written by `apierr.Write` as `application/json`
    `{"error":{"code":"...","message":"..."}}` and a newline; `server.Error` is the same
    function. (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/respond.go#Error) (test: backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes) (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
24. Plain-text error writers (`http.Error`, `http.NotFound`) are allowed only in
    `handler_logo.go` (1), `handler_site_icon.go` (2) and `spa.go` (3: the API, MCP and OAuth refusal, the dotfile and restricted-name refusal, and the missing `theme-init.js`), enforced by a
    source scan; the SAML library writes its own plain-text refusals. (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters) (spec: DESIGN.md, section "One request policy")

### Credentials and paging

25. `SessionAuth` does not read the session cookie when the `Authorization` header
    starts with `ApiKey ` or `Bearer ` (exact case, with the space); any other scheme,
    such as `Basic` from a proxy, leaves the session in force. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#SessionAuth) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession)
26. `GET /tickets`, `GET /admin/audit` and `GET /admin/connections` refuse a `limit`
    that is not a whole number or is below 1 (`400 invalid_limit`) and an `offset` that
    is not a whole number or is below 0 (`400 invalid_offset`); an empty or absent value
    takes the default, and a `limit` above the maximum is clamped. DESIGN.md's "One request
    policy" section names the first two only. (src: backend/internal/server/handler_admin_connections.go#Server.handleListAllConnections) (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#refusePaging) (src: backend/internal/server/handler_admin_audit.go#parseAdminAuditQuery) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/handler_json_hygiene_test.go#TestPaging_RefusedThroughTheRouter)

## Edge cases

1. A text/plain `POST /admin/users` with an administrator's cookie and a sibling
   origin: `403 origin_not_allowed`, and no user is made. (test: backend/internal/server/request_policy_test.go#TestOriginGuard_RegressionProbes)
2. A multipart logo upload with a foreign `Origin`: refused, because the guard does not
   read the body. (test: backend/internal/server/request_policy_test.go#TestOriginGuard_RegressionProbes)
3. A foreign `Origin` with a good key, a bad key and no key: three identical `403`
   bodies, so the answer says nothing about the credential. (test: backend/internal/server/request_policy_test.go#TestOriginGuard_LeavesOthersAlone)
4. `BASE_URL=http://localhost:8080` reached as `http://helpdesk:8080`: sign-in is
   refused with the message naming both origins and no cookie is set; the sign-in and
   setup pages show the message as the server wrote it. (test: backend/internal/server/request_policy_test.go#TestOriginGuard_LoginRefusedWithMismatchedBaseURL) (test: frontend/src/pages/login-reauth-origin.test.tsx#"is shown as the server wrote it") (test: frontend/src/pages/setup-token-origin.test.tsx#"is shown as the server wrote it")
5. `https://help.example.com`, `https://help.example.com:443` and
   `HTTPS://Help.Example.com` all match a `BASE_URL` of `https://help.example.com`.
   (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_MessageNamesBothOrigins)
6. A cross-site `GET` with a cookie: allowed, because `GET` is a safe method. (test: backend/internal/server/request_policy_test.go#TestOriginGuard_LeavesOthersAlone)
7. A body over 1 MiB sent as `text/plain`: `415`, not `413`, because the media type is
   checked before the decoder reads past the cap (a body of over 1 MiB of leading
   white space would be `413`). (src: backend/internal/server/respond.go#readJSON)

> [!question] No test pins this.

8. A JSON body nested 200,000 levels deep: `400 bad_request` "invalid JSON", not a
   stack overflow or a 500. (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
9. `Authorization: apikey x` (lower case) with a session cookie: the scheme does not
   match `ApiKey `, so the session is read and the key is not. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins)

## Flows

```mermaid
flowchart TD
    R["Request on /api/ or /mcp"] --> ACS{"POST /api/v1/auth/saml/acs?"}
    ACS -->|yes| PASS["Pass to authenticators"]
    ACS -->|no| O{"Origin header present?"}
    O -->|yes| ONE{"One line, canonical form equals BASE_URL origin?"}
    ONE -->|yes| PASS
    ONE -->|no| REF["403 origin_not_allowed, note, maybe WARN"]
    O -->|no| SAFE{"GET, HEAD or OPTIONS?"}
    SAFE -->|yes| PASS
    SAFE -->|no| SFS{"Sec-Fetch-Site present?"}
    SFS -->|no| PASS
    SFS -->|yes| VAL{"same-origin or none?"}
    VAL -->|yes| PASS
    VAL -->|no| REF
```

The origin guard's decision, in the order `refuses` makes it. (src: backend/internal/server/origin_guard.go#originGuard.refuses)

## Interfaces

### REST

Every `/api/` route is covered (rule 1). The administrator's security warnings
(`GET /api/v1/admin/security-warnings`, `origin_refused`) read the guard's memory;
see [[settings]]. (src: backend/internal/server/handler_admin_settings.go#originRefusedWarning)

### MCP tools

Every MCP request passes the same guard in `ProtectMCP` (rule 1); see [[mcp-server]].

### UI

The sign-in page and the setup page show an `origin_not_allowed` message as the
server wrote it (edge case 4). See [[local-auth-and-passwords]] and
[[setup-and-first-run]].

## Configuration

- `BASE_URL` (required): its origin is the accepted origin; https also turns on
  `Secure` cookies and HSTS. See [[env-vars]] and [[glossary#BASE_URL]].
- No setting changes the origin rule, the 1 MiB cap or the exemption.

## Events and audit

None. A refusal is logged (rule 11) and remembered in memory (rule 10); no audit
entry is written.

## Security notes

- The guard runs before authentication, so its answer is the same for every caller and
  reveals nothing about a credential (edge case 3).
- Not covered, as DESIGN.md states: a browser that sends neither `Origin` nor
  `Sec-Fetch-Site` and also ignores `SameSite`, and a proxy that strips both headers.
  (spec: DESIGN.md, section "One request policy")
- Duplicate JSON keys are not detected (the last wins), and keys match declared fields
  without regard to case, with Unicode folding. Only declared fields can match. DESIGN
  records this as known and not fixed. (src: backend/internal/server/respond.go#readJSON) (spec: DESIGN.md, section "One request policy")
- A wrong `BASE_URL` locks browsers out of sign-in and setup; nothing inside the
  application can fix it. That is why the refusal, the log, the start-up line and the
  security warning all name both origins.
- The decision record is [[adr-0018-one-request-policy]].

## Tests that pin it

- `backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows`: the rule,
  case by case, including the exemption's exactness.
- `backend/internal/server/origin_guard_test.go#TestOriginGuard_MessageNamesBothOrigins`:
  the message, truncation, control bytes and the default port.
- `backend/internal/server/request_policy_test.go#TestOriginGuard_RegressionProbes`:
  the reviewers' cross-origin probes (needs the test database).
- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: every
  decoder refusal.
- `backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_NoHandlerDecodesABodyItself`:
  no handler reads a body itself outside the list.
- `backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters`:
  one error shape.

## Rebuild checklist

- [ ] C1 n/a: no table
- [ ] C2 n/a: every `/api/` route is covered; routes are in [[route-map]]
- [ ] C3 the `/mcp` chain carries the same guard
- [ ] C4 `BASE_URL` linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit entries
- [ ] C7 sign-in and setup show the refusal's text
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0018-one-request-policy]] linked
- [ ] C10 open questions flagged
- [ ] C11 the rule, the canonical form, the message text and every decoder answer are stated here
- [ ] A rebuild answers: foreign `Origin` 403 before any credential check; `text/plain` JSON 415; 1 MiB 413; unknown field 400 `unknown_field`; neither header passes

## Open questions

Open: the callouts under rules 13a, 20 and 22 and under edge case 7.
