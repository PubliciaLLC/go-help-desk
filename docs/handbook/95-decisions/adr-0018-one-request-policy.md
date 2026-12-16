---
title: "ADR-0018: One origin guard, one body rule and one error shape for every request"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/origin_guard.go
  - backend/internal/server/mcp_origin.go
  - backend/internal/server/respond.go
  - backend/internal/server/server.go
design_sections:
  - One request policy
migrations: []
openapi_tags: []
aliases: [ADR-0018, one request policy]
---
# ADR-0018: One origin guard, one body rule and one error shape for every request

- **Decision status:** Proposed
- **Date:** 2026-11-27 (the origin guard first appears in source in commit 907141b5, "feat(server): origin guard, cache and HSTS headers, no cookie in the log (C-01, F8, C-10, DE-8)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. The specification cites review items C-01 and F8 as the findings behind it. It does not name a decider.

## Context

A signed-in browser's cookie is `SameSite=Lax`. That stops other sites but not other origins on the same site: a page on a sibling subdomain, or on another port of the same host, sends the cookie with a "simple" cross-origin `POST`. Before this decision, the server ran that request on the REST API. The review created an administrator that way. The MCP routes already refused a foreign `Origin`. The REST API did not. (spec: DESIGN.md, section "One request policy")

## Decision

Three things every request meets, each in one function, installed once.

**1. Origin.** The `originGuard` runs before authentication, in front of `/api/` and in front of the MCP routes. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) The rules, for every request it covers:

- An `Origin` header, if present, must be exactly the origin of `BASE_URL`. The comparison is on scheme, host and port, with one header and no path, userinfo or escapes. `null` is refused. Any method and any caller. (src: backend/internal/server/mcp_origin.go#originPolicy.allows)
- A method other than `GET`, `HEAD` and `OPTIONS`, with no `Origin` but a `Sec-Fetch-Site` header, must say `same-origin` or `none`. (src: backend/internal/server/origin_guard.go#originGuard.refuses)
- A request with neither header passes. SDKs, `curl` and scripts cannot be made to send a forged browser request, so they are not refused.
- The refusal is `403 origin_not_allowed`. It is sent before authentication, the same for every caller. (src: backend/internal/server/origin_guard.go#originGuard.wrap)
- Two routes are exempt, both `POST` and both one constant comparison in the guard, not a pattern. `POST /api/v1/auth/saml/acs` is the identity provider's assertion post: the request is authenticated by the signed assertion, not by a cookie. `POST /api/v1/auth/saml/slo` is the single-logout landing: single logout is not supported, the metadata does not advertise it, but metadata from before 1.3.0 did, so a provider registered from it may still post there. The handler reads no body and no cookie, ends no session and answers a constant `303` to `/login?error=saml_logout_unsupported`, so exempting it from the origin check exposes nothing. (src: backend/internal/server/origin_guard.go#samlACSPath) (src: backend/internal/server/origin_guard.go#samlSLOPath) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSLO) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLACSIsExempt) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLSLOIsExempt)
- The guard also runs for an unrouted `/api/` path, so a `404` or `405` answer is refused the same way when the origin is wrong. (test: backend/internal/server/request_policy_test.go#TestRequestPolicy_AppliesToUnroutedRequests)

The `/oauth/*` and `/.well-known/*` endpoints sit outside the guard. They read no session cookie and are called cross-origin by their clients. (spec: DESIGN.md, section "One request policy")

The refusal message names the origin that was received and the one `BASE_URL` gives. The guard logs a warning at most once a minute per received value (`originWarnEvery`). It remembers up to 32 origins (`originSeenMax`), each cut to 200 bytes (`originReceivedMax`). The administrator's security warnings show up to 5 of the origins refused in the last 24 hours (`originRecentMax`, `originRecentFor`). (src: backend/internal/server/origin_guard.go#originGuard.note) (src: backend/internal/server/origin_guard.go#originGuard.recentRefusals)

**2. The body.** `decodeJSON` reads a JSON body into the handler's target. When it refuses, it has already answered:

- `400 bad_request` "a JSON body is required" for no body, or white space alone.
- `415 unsupported_media_type` when the media type is not `application/json`. Parameters such as `charset` are fine. The media type is checked only once a byte that is not white space is found, so an empty body with any `Content-Type` is the `400` above.
- `413 request_too_large` over 1 MiB (`maxJSONBody`).
- `400 unknown_field` for a member the target does not declare, nested objects included.
- `400 bad_request` for anything after the first JSON value, and for a value of the wrong type, naming the field. `invalid JSON` is the answer for text that is not JSON.

A target that is a map takes any key, so the unknown-member rule does not apply to it. The settings `PATCH` relies on this. (see [[adr-0019-settings-one-table]]) `decodeOptionalJSON` treats no body as `{}`, and `decodeJSONOr` takes the message for a wrong type. (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/respond.go#decodeOptionalJSON) (src: backend/internal/server/respond.go#decodeJSONOr) (test: backend/internal/server/error_shape_test.go#TestDecodeJSON_OversizeIs413)

**3. The error shape.** Every refusal is written by one function, which writes one envelope with a code and a message. (src: backend/internal/server/respond.go#Error) That function is a thin name for `apierr.Write`, which the middleware calls directly, so a refusal from the router and one from a handler have the same shape. (src: backend/internal/apierr/apierr.go#Write) `handleError` also maps the domain's refusals to their codes, for example `409 own_account` when an administrator changes their own domain exemption and `400 bad_request` when the exemption is set on an account that is not an administrator. A fault is in the same envelope: `handleError` answers an error it does not recognise as `500 internal_error`, and a commit whose outcome is unknown as `500 outcome_unknown` (so a client does not retry it blindly). (src: backend/internal/server/respond.go#handleError) (src: backend/internal/domain/user/sso_guard.go#ErrExemptNeedsAdmin)

Concurrency is not part of this. There is no `ETag` or `If-Match` on `PATCH`, on purpose. A retry that must not file twice is the `Idempotency-Key` header on ticket create and reply, which is a separate mechanism (see ADR-0024 and ADR-0022). (spec: DESIGN.md, section "One request policy") (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")

## Consequences

- A cookie-carrying cross-origin request is refused before the handler and before any credential is read, so the answer does not say whether a credential was good.
- Scripts, SDKs and `curl` keep working with no change, because a request with neither header passes.
- An install whose `BASE_URL` is not the address people type cannot sign in. The guard refuses sign-in and setup, and nothing inside the application can fix it. The message and the logs say what to change. (spec: DESIGN.md, section "One request policy")
- The guard does not read the body, so multipart uploads are covered too. (spec: DESIGN.md, section "One request policy")
- `PATCH` has no `ETag` or `If-Match` check, so the server does not detect a concurrent change from the request. (spec: DESIGN.md, section "One request policy")

## Alternatives rejected

- **Requiring `Origin` or `Sec-Fetch-Site` on every unsafe request.** That would refuse only clients that cannot be made to send a forged request in the first place. (spec: DESIGN.md, section "One request policy")
- **A pattern-based exemption list.** The two exemptions are each a single constant comparison, each held by its own test. (spec: DESIGN.md, section "One request policy")
- **`ETag` and `If-Match` on `PATCH`.** The specification records this as "not done, deliberately". (spec: DESIGN.md, section "One request policy")

## Code that enforces it

- The guard and its rules: (src: backend/internal/server/origin_guard.go#originGuard.refuses), (src: backend/internal/server/origin_guard.go#originGuard.wrap).
- The origin match against `BASE_URL`: (src: backend/internal/server/mcp_origin.go#originPolicy.allows).
- The mount point, before authentication: (src: backend/internal/server/server.go#Server.buildRouter).
- The body rule and the error envelope: (src: backend/internal/server/respond.go#decodeJSON), (src: backend/internal/server/respond.go#Error).

## Tests that pin it

- `backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows`: which requests pass.
- `backend/internal/server/origin_guard_test.go#TestOriginGuard_RepeatedOriginIsRefused`: a repeated `Origin` header is refused.
- `backend/internal/server/origin_guard_test.go#TestOriginGuard_MessageNamesBothOrigins`: the refusal names both origins.
- `backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication`: the MCP refusal happens before authentication.
- `backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed`: with no usable `BASE_URL`, a request that carries an `Origin` is refused.
- `backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLACSIsExempt` and `#TestOriginGuard_SAMLSLOIsExempt`: the assertion post and the single-logout landing are the two exempt paths.
- `backend/internal/server/handler_json_hygiene_test.go#TestJSONHygiene_ProbesAreRefused`: the body probes, including `unknown_field` and `unsupported_media_type`, get the answers above.

## Do not "fix"

Do not require `Origin` or `Sec-Fetch-Site` on requests that carry neither, because that breaks scripts and SDKs. Do not widen the `/api/v1/auth/saml/acs` and `/api/v1/auth/saml/slo` exemptions to a pattern. Do not run the origin check after authentication. Do not add an `ETag` or `If-Match` requirement to `PATCH` as a drive-by change.

## What would reverse it

Exempting another route, or moving the guard behind authentication, would reverse it. Either needs a new ADR that supersedes this one, because each reopens the login CSRF that this guard closes.

## Sources

- (spec: DESIGN.md, section "One request policy")
- (spec: DESIGN.md, section "What an existing install or script sees")
- (src: backend/internal/server/origin_guard.go#originGuard)
- (src: backend/internal/server/origin_guard.go#originGuard.refuses)
- (src: backend/internal/server/mcp_origin.go#originPolicy.allows)
- (src: backend/internal/server/respond.go#decodeJSON)
- (src: backend/internal/server/respond.go#Error)
- (src: backend/internal/server/server.go#Server.buildRouter)
- (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows)
- (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed)
