---
title: Request policy
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/origin_guard.go
  - backend/internal/server/mcp_origin.go
  - backend/internal/server/respond.go
  - backend/internal/apierr/**
  - backend/internal/middleware/auth.go
design_sections:
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - One request policy
  - What an existing install or script sees
migrations: []
openapi_tags: []
aliases: [origin guard, CSRF defence, decodeJSON, one request policy]
---
# Request policy

Every request that reaches the REST API or the MCP routes, except the SAML assertion
post and the single-logout landing (rule 4), meets the same origin check before a handler acts on it, and every refusal it or the routing layer makes
uses one error envelope. A REST handler reads its JSON body through one reader with
its own refusals; an MCP body is not read by that reader (it is capped at 1 MiB by
`mcp.limitBody` and parsed by the MCP library; see [[mcp-server]]). This note states
those rules exactly, lists the routes that read a body some other way, and says what
the policy does not cover.
It is the cross-site request forgery (CSRF) defence of the application: there is no
CSRF token.

**Spec:** `DESIGN.md`, sections "API hardening (1.3.0): request policy and credential
lifecycle", "One request policy" and "What an existing install or script sees"; the
passkey body cap is in "REST API". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the origin guard (where it is mounted, its rule, its two exemptions, its refusal, its
memory and log), the `decodeJSON` family and its refusals, the body readers that are
not `decodeJSON`, the error envelope, the rule that an explicit machine credential
beats the session cookie, the `GET` routes that write and what defends each, and the
paging refusals that DESIGN files under the same heading.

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

Not applicable: the request policy itself reads and writes no table. The origin guard
keeps its memory of refusals in process memory only (rules 10 and 11). The tables that
the `GET` routes of rule 13a write belong to their own features.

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

4. Two routes are exempt, each an exact comparison of method `POST` and path:
   `POST /api/v1/auth/saml/acs` (`samlACSPath`), where the identity provider's sign-in
   form posts the assertion from its own origin and the signed assertion, not a cookie,
   authenticates it, and `POST /api/v1/auth/saml/slo` (`samlSLOPath`), a landing for
   single-logout requests that reads no body and no cookie and answers a constant
   redirect. A `GET` to either path, a path below it and the sibling
   `/api/v1/auth/saml/login` are not exempt: the guard checks them like any other
   request. (src: backend/internal/server/origin_guard.go#samlACSPath) (src: backend/internal/server/origin_guard.go#samlSLOPath) (src: backend/internal/server/origin_guard.go#originGuard.refuses) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLACSIsExempt) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLSLOIsExempt)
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
   `Sec-Fetch-Site: <value>`. That value has the characters below `0x20` and `0x7f`
   removed (other control characters, such as C1, stay), and each byte that is not
   valid UTF-8 replaced by U+FFFD; it is then cut to 200 bytes, and an incomplete
   character left by the cut is dropped, so the shown value can be up to 3 bytes
   shorter than 200. `<BASE_URL origin>` drops the default port (`:443` for https,
   `:80` for http); when `BASE_URL` has no usable origin it is `scheme://host` as
   written, or `BASE_URL` itself (or `(BASE_URL is not set)` when it is empty). (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/origin_guard.go#sanitizeReceived) (src: backend/internal/server/origin_guard.go#showOrigin) (src: backend/internal/server/origin_guard.go#newOriginGuard) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_MessageNamesBothOrigins)
10. The guard remembers refusals per process, for the administrator's security
    warning `origin_refused`: only a single `Origin` line of at most 200 bytes that
    parses as an origin (kept as `scheme://host[:port]` without the default port), or
    a `Sec-Fetch-Site` of `cross-site` or `same-site`; anything else is repeated in the
    message and the log but not remembered. It keeps at most 32 entries and, when
    full, evicts the entry with the fewest refusals (the longest quiet among equals).
    Each remembered entry carries a kind (`origin` or `fetch_site`) so that the page
    can word it. The warning lists at most 5 entries whose last refusal is no more
    than 24 hours old, most refused first, ties broken by the most recent refusal;
    each is `{received, kind, count, last}`, and `received` passes `plainText` on the
    way out (control, format, line-separator and paragraph-separator characters and
    U+FFFD removed, then cut to at most 200 bytes on a character boundary).
    (src: backend/internal/server/origin_guard.go#originGuard.note) (src: backend/internal/server/origin_guard.go#originGuard.recentRefusals) (src: backend/internal/server/origin_guard.go#originSeenMax) (src: backend/internal/server/handler_admin_settings.go#Server.originRefusals) (src: backend/internal/server/handler_admin_settings.go#plainText) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RefusedListCannotBeCrowdedOrPoisoned) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_SeenIsBounded) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RecentRefusals)
11. The guard logs one `WARN` "origin refused" with the received value, the expected
    origin, the method and the path, at most once a minute per received value; its
    record of logged values holds at most 64, and when it is full of values logged in
    the last minute a new value is not logged. (src: backend/internal/server/origin_guard.go#originGuard.note) (src: backend/internal/server/origin_guard.go#loggedMax) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_WarnRateLimited)
12. At start the server logs at `INFO` "browser requests are accepted only from
    <origin> (BASE_URL); requests from any other origin are refused" (`<origin>`
    without the default port), or, when `BASE_URL` has no usable origin, a `WARN`
    "BASE_URL has no usable origin: every request that carries an Origin header is
    refused" with `base_url`. (src: backend/cmd/server/main.go#emitOriginLine) (test: backend/cmd/server/originline_test.go#TestEmitOriginLine)

### Why there is no CSRF token

13. The session cookie (`ghd_session`) is `HttpOnly`, `SameSite=Lax`, path `/`, has a
    `Max-Age` of 7 days (`86400 * 7` seconds), and is `Secure` when `BASE_URL`, with
    surrounding space trimmed, starts with `https://` in any letter case. `main.go`
    sets these options once; the session store copies them onto every cookie it
    writes, a deletion cookie included, and varies only `Max-Age`. `SameSite=Lax`
    stops other sites but not other origins of the same site, which the origin guard
    covers. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/internal/database/sessionstore/sessionstore.go#Store.cookie) (spec: DESIGN.md, section "One request policy") (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies) (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes)

13a. A `GET` with no `Origin` header passes the guard whatever its `Sec-Fetch-Site`
    (rule 8). A browser's top-level `GET` navigation from another site carries no
    `Origin` and does carry the `SameSite=Lax` cookie. So a `GET` that writes is
    defended by something other than the origin guard. These
    are the `GET` routes under `/api/` and `/oauth/` that write, found by reading the
    body of each `GET` handler that `routes.go`, `server.go` and `oauth_server.go`
    register (the MCP transport's `GET` routes are not covered here; see
    [[mcp-server]]):
    - `GET /api/v1/auth/oidc/login` writes the OIDC state, nonce, PKCE verifier and
      re-authentication flag into the visitor's session. It keeps what the session
      already holds, so it cannot sign anyone out. When the session belongs to no
      account yet, the row it writes lives 10 minutes (`auth.PreLoginWindow`), not
      7 days.
      (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/domain/auth/session.go#PreLoginWindow) (test: backend/internal/server/handler_oidc_test.go#TestOIDCLogin_PreservesExistingSession) (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestOIDCLogin_AnonymousSessionIsShortLived)
    - `GET /api/v1/auth/saml/login` starts the SAML library's sign-in flow.
      (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin)
    - `GET /api/v1/auth/oidc/callback` and `GET /api/v1/auth/saml/complete` sign in
      and write a session. The callback is defended by the state value that the login
      `GET` stored; the SAML landing page by the library's cookie and the one-time
      hand-over (`SpendSAMLHandover`).
      (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateMismatch) (test: backend/internal/server/handler_saml_cookie_test.go#TestSAMLComplete_RefusesASpentLibraryCookie)
    - `GET /oauth/authorize` stores a connect request and sets the binding cookie that
      the consent `POST` checks: `__Host-ghd_connect` (`Secure`) when `BASE_URL`
      starts with `https://`, otherwise `ghd_connect`; `HttpOnly`, `SameSite=Lax`,
      path `/`, `Max-Age` 600. It reads no session. Its defences are the per-address
      authorize budget, spent before the request is validated or stored, and the caps
      on live unapproved requests (error requests included): 10 per address and app,
      100 per address, 100,000 in all. Over the budget or a cap the browser goes to
      `/connect?error=rate_limited` and nothing is stored.
      (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/domain/connection/service.go#Service.storeRequest) (src: backend/internal/domain/connection/rules.go#MaxPendingPerOriginClient) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PendingRequestStoredAndCookieSet) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_CookieAttributes) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PendingCaps) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited)
    - `GET /api/v1/auth/verify-email` and `GET /api/v1/guest/fields` each spend one
      unit of a per-address budget (keys `verify-email:` and `guest-fields:` on the
      sign-in limiter), so a counter row is written. `GET /guest/fields` spends it only
      while guest submission is on; otherwise it answers `404 not_found` first.
      (src: backend/internal/server/handler_signup.go#Server.handleLookupVerification) (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64)
    - `GET /api/v1/tickets/{id}/attachments` looks up each quarantined file's hash with
      every enabled reputation provider whose stored answer is missing or past its
      re-check interval, which spends that provider's budget and stores its answer.
      (src: backend/internal/server/handler_attachments.go#Server.handleListAttachments) (src: backend/internal/server/reputation.go#Server.addReputation) (src: backend/internal/reputation/service.go#Service.GetOrLookup)
    - Not a route: on any method, `SessionAuth` deletes the row of a half-signed-in
      session whose deadline has passed.
      (src: backend/internal/middleware/auth.go#SessionAuth)
    - Not a route: on any method, `APIKeyAuth` records the key's use in
      `api_keys.last_used_at` once the key has authenticated, at most once every five
      minutes per key. The request carries an explicit `Authorization` header, not the
      cookie, so no cross-site navigation can cause it.
      (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/middleware/apikey_last_used_test.go#TestAPIKeyAuth_RecordsLastUsed)
    - Not a route: on any method on `/mcp`, `ConnectionAuth` records a connection's use
      in `oauth_grants.last_used_at` once its token has been accepted, at most once
      every five minutes per connection, by an explicit `Authorization` header as well.
      (src: backend/internal/middleware/connection.go#ConnectionAuth) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_MarksUseAtMostEveryFiveMinutes)

    The per-account write budget (`ActorLimit`) does not count `GET`, `HEAD` or
    `OPTIONS`. (src: backend/internal/middleware/actorlimit.go#ActorLimit)

13b. The MFA enrolment start is a `POST` (`Post("/mfa/enroll")`), not a `GET`. The
    comment above its group in full: "MFA enrollment stays outside RequireMFA —
    otherwise a user compelled to enroll cannot complete enrollment. POST, not GET: it
    mints and stages a secret. As a GET it was reachable by top-level navigation from
    any site — the session cookie is SameSite=Lax — so a single link could start
    enrolment for a logged-in victim. RequirePasswordCurrent on all of them: a session
    that owes the password change the console's unlock command imposed (#497) may do
    that and nothing else, enrolment included. The change itself is reachable without
    MFA (below), so this cannot strand anyone." The route-policy walk holds the method:
    its row is `POST /api/v1/me/mfa/enroll`, and it fails both for a served route with
    no row (a `GET` added beside it) and for a row the router does not serve; the
    fresh-proof test sends `POST /api/v1/me/mfa/enroll` and requires
    `403 reauth_required` from a stale session.
    (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof)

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

> [!question] DESIGN.md's section "One request policy" says: "An empty body, or white space alone, is an empty body whatever its `Content-Type` (nothing is read, so no type is named), and an empty body is `400 bad_request` "a JSON body is required" except on exactly three routes, which read it as `{}`: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve` and `POST /guest/resend` (`PATCH /me/appearance` is not one of them)." DESIGN.md's section "Connections die with the owner's authority, and with recovery" says: "**Sign out everywhere** (`POST /me/sessions/revoke`) takes an optional JSON body, `{"disconnect_apps": true}` (an empty body means false; a form body is `415` and an unknown member `400 unknown_field`)." The doc comment on `decodeOptionalJSON` says: "decodeOptionalJSON is decodeJSON for the routes where no body means {}: PATCH /tickets/{id}, POST /tickets/{id}/resolve, POST /guest/resend and POST /me/sessions/revoke (its "Also disconnect connected apps" box), and only those four. An empty body (or white space alone, whatever its Content-Type) returns true and leaves dst untouched; a body is held to every rule above." The code calls it from five handlers (rule 20), the fifth being `POST /me/sessions/end-unverified`. (spec: DESIGN.md, section "One request policy") (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") (src: backend/internal/server/respond.go#decodeOptionalJSON) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions)

21. A source-scanning test fails when a function in `internal/server` reads a request
    body (`Body`, `ParseForm`, `ParseMultipartForm`, `FormValue`, `PostFormValue`,
    `FormFile`, `MultipartReader`), and when a listed reader no longer reads one. The
    eight listed readers are the decoder itself (`readJSON`),
    the attachment, logo and site-icon multipart uploads (each with its own size
    cap), the client-credentials token endpoint's form branch (`readTokenRequest`, 64
    KiB, its own `413`), the RFC 7591 registration reader (16 KiB, unknown members
    ignored, RFC 7591 error shape), the root OAuth token and revoke form reader (64
    KiB, RFC 6749 error shape) and the passkey finish reader (rule 22). (test: backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_NoHandlerDecodesABodyItself) (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/oauth_register.go#readRegistration) (src: backend/internal/server/oauth_token.go#readOAuthForm)
    The scan sees only a body selector on an `*http.Request` parameter inside
    `internal/server`. It cannot see a body that a library reads from the request (the
    SAML assertion consumer's form, read by the SAML library) or a body read in another
    package (`internal/mcp`, see the introduction). Each reader answers an
    oversize body in its own way: `readTokenRequest` answers `413 request_too_large`
    "the request body is larger than 64 KiB";
    the root OAuth form reader answers `400 invalid_request` "the request is too large or
    could not be read" (RFC 6749 shape, not 413); the registration reader answers
    `400 invalid_client_metadata` "the registration is too large or could not be read".
    (src: backend/internal/server/oauth_token.go#readOAuthForm) (src: backend/internal/server/oauth_register.go#readRegistration)
22. The passkey registration-finish and sign-in-finish handlers read the body through
    `capPasskeyBody`: a 64 KiB cap with `413 too_large` "request body is too large"
    (not `request_too_large`), `400 bad_request` "could not read the request body" for
    a read error, and no media-type
    check; the WebAuthn library then parses it. The cap and the 413 are pinned by
    `TestPasskeyFinish_BodyCapIs64KiB` (test: backend/internal/server/passkey_finish_faults_test.go#TestPasskeyFinish_BodyCapIs64KiB), which checks only that the body contains `too_large`, so it does not tell `too_large` from `request_too_large`. (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) (src: backend/internal/server/handler_passkeys.go#maxPasskeyBody)

> [!question] DESIGN.md's section "One request policy" says: "One function in
> `respond.go` reads every JSON request body, and its refusals are its own, so handlers
> no longer write "invalid JSON" for every kind of failure:". DESIGN.md's section
> "REST API" says: "The passkey finish routes read at most 64 KiB (`413 too_large`) and
> answer a fault writing the session as `500`, not `400 no_challenge`." The code reads
> the passkey finish bodies, which are JSON, through `capPasskeyBody` (rule 22), and the
> RFC 7591 registration body, also JSON, through `readRegistration` (rule 21). The test's
> allow-list entry for the passkey reader says: "the WebAuthn library parses the body;
> capped at 64 KiB here, and no media type is checked (the origin guard stops a
> cross-site text/plain post)". (spec: DESIGN.md, section "One request policy") (spec: DESIGN.md, section "REST API") (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) (src: backend/internal/server/oauth_register.go#readRegistration)

### One error shape

23. A refusal from the handlers and middleware of `internal/server` and
    `internal/middleware` is the envelope `{"error":{"code":"...","message":"..."}}`
    and a newline, served as `application/json`, written by `apierr.Write`;
    `server.Error` calls it. The exceptions in those packages are: two answers that add
    members inside `error` (`400 invalid_template`, which adds `field`, `line`, `col`
    and `errors`; and a copy-recipient refusal that names a `field`, see
    [[copy-recipients]]); the root OAuth router (`/oauth/*`, `/.well-known/*`, its
    unknown-path `404` and its `405` included), which answers in RFC 6749's shape
    `{"error":"...","error_description":"..."}` (the description only when there is
    one) through `oauthError`; and the plain-text writers of rule 24.
    (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/respond.go#Error) (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) (src: backend/internal/server/connections.go#oauthError) (test: backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes) (test: backend/internal/server/error_shape_test.go#TestErrorShape_MiddlewareRefusalsAreJSON)
24. Plain-text error writers (`http.Error`, `http.NotFound`) are allowed only in
    `handler_logo.go` (exactly 1), `handler_site_icon.go` (exactly 2) and `spa.go` (exactly 3: the API, MCP and OAuth refusal, the dotfile and restricted-name refusal,
    and the missing `theme-init.js`), in the non-test files of `internal/server` and
    `internal/middleware`, enforced by a source-scanning test that also fails when a file holds fewer, so the allow-list shrinks with the code; the SAML library writes
    its own plain-text refusals. (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters) (spec: DESIGN.md, section "One request policy")

### Credentials and paging

25. `SessionAuth` does not read the session cookie when the `Authorization` header
    starts with `ApiKey ` or `Bearer ` (exact case, with the space); any other scheme,
    such as `Basic` from a proxy, leaves the session in force. A key or token that does
    not authenticate does not fall back to the cookie: the request is `401`.
    (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#SessionAuth) (spec: DESIGN.md, section "One request policy") (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession)
26. `GET /tickets`, `GET /admin/audit` and `GET /admin/connections` refuse a `limit`
    that is not a whole number or is below 1 (`400 invalid_limit`) and an `offset` that
    is not a whole number or is below 0 (`400 invalid_offset`), with the messages
    "limit must be a whole number from 1" and "offset must be a whole number from 0". An
    empty or absent value takes the default (100). A `limit` above the maximum (200) is
    clamped to it, and an `offset` above 2147483647 is clamped to that. DESIGN.md's
    "One request policy" section names the first two routes only, and the tests pin
    those two; no test pins the refusal on `GET /admin/connections`. (src: backend/internal/server/handler_admin_connections.go#Server.handleListAllConnections) (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#refusePaging) (src: backend/internal/server/handler_tickets.go#pageParams) (src: backend/internal/server/handler_admin_audit.go#parseAdminAuditQuery) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/handler_json_hygiene_test.go#TestPaging_RefusedThroughTheRouter)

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
6. `GET /api/v1/me` with a staff cookie, `Sec-Fetch-Site: cross-site` and no `Origin`:
   `200`, because `GET` is a safe method. (test: backend/internal/server/request_policy_test.go#TestOriginGuard_LeavesOthersAlone)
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
    R["Request on /api/ or /mcp"] --> ACS{"POST /api/v1/auth/saml/acs or /slo?"}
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
see [[settings]] and rule 10. (src: backend/internal/server/handler_admin_settings.go#originRefusedWarning) (src: backend/internal/server/handler_admin_settings.go#Server.originRefusals)

### MCP tools

Every MCP request passes the same guard in `ProtectMCP` (rule 1); see [[mcp-server]].

### UI

The sign-in page and the setup page show an `origin_not_allowed` message as the
server wrote it (edge case 4). See [[local-auth-and-passwords]] and
[[setup-and-first-run]].

## Configuration

- `BASE_URL` (required): its origin is the accepted origin; https also turns on
  `Secure` cookies and HSTS. See [[env-vars]] and [[glossary#BASE_URL]].
- No setting changes the origin rule, the 1 MiB cap or the two exemptions.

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
  case by case, including the exactness of the two exemptions.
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
- `backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies` and
  `backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes`:
  when the cookie is `Secure`, and that the store writes the configured attributes.
- `backend/internal/server/oauth_authorize_test.go#TestAuthorize_PendingRequestStoredAndCookieSet`,
  `#TestAuthorize_CookieAttributes` and `#TestAuthorize_PendingCaps`: the one OAuth
  `GET` that stores a row and sets a cookie.
- `backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64`:
  the two `GET` routes that spend a per-address budget, among the other budgets.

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
- [ ] Each `GET` that writes (rule 13a) carries its own defence: state, hand-over, binding cookie, budget or cap

## Open questions

Open: the callouts under rules 20 and 22 and under edge case 7.
