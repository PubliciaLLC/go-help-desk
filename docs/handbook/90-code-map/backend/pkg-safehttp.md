---
title: "Code map: backend/internal/safehttp"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/safehttp/**
design_sections:
  - "Webhooks (C-08, DE-7, C-15)"
migrations: []
openapi_tags: []
aliases: [safehttp package, outbound guard code map, SSRF guard]
---
# Code map: backend/internal/safehttp

`backend/internal/safehttp`

## Responsibility

This package builds an HTTP client that refuses to connect to internal addresses, and checks a URL an operator typed before it is saved. The check is made in the dialer, at the moment of connection, on every address the name resolves to. It is not a URL-string check, because a name can resolve to a private address, a redirect can point at one, and a name can resolve differently the second time (src: backend/internal/safehttp/safehttp.go#guard.guardedDial).

It owns the address policy and nothing else. It does not log, does not know about webhooks or identity providers, and does not decide which URLs an administrator may set. The decision about which outbound URLs are guarded is in [[adr-0027-outbound-address-checks]].

## Imports

- Used: the standard library only (`context`, `errors`, `fmt`, `net`, `net/http`, `net/url`, `time`).
- Allowed by [[layering-and-dependencies]]: infrastructure with no internal imports.
- Forbidden: none beyond the layering rule.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `ErrBlockedAddress` | var | Wrapped by every refusal to dial an internal address, so a caller can tell it from a network failure (src: backend/internal/safehttp/safehttp.go#ErrBlockedAddress). |
| `Client` | func | The guarded client, with the real resolver and dialer. Its transport sets `TLSHandshakeTimeout` and `ResponseHeaderTimeout` to the timeout it is given (src: backend/internal/safehttp/safehttp.go#Client). |
| `newClient` | func | The client with the guard supplied, for tests (src: backend/internal/safehttp/safehttp.go#newClient). |
| `guard` | type | A resolver and a dialer, as fields, so a test can answer a lookup and see what would have been dialed (src: backend/internal/safehttp/safehttp.go#guard). |
| `newGuard` | func | A guard that resolves with the given function and dials for real, with a 10-second dial timeout (src: backend/internal/safehttp/safehttp.go#newGuard). |
| `guard.guardedDial` | method | Resolves the host, refuses if any address is internal, and dials the first resolved address, not the name. A name that resolves to no address is refused ("resolved to no addresses"); `ValidateURLContext` does not refuse it, so an empty answer passes the save-time check (src: backend/internal/safehttp/safehttp.go#guard.guardedDial). |
| `checkIP` | func | The address policy: loopback, private, link-local, unspecified, the extra internal ranges, multicast, and an IPv4-mapped IPv6 address checked as IPv4 (src: backend/internal/safehttp/safehttp.go#checkIP). |
| `extraInternalRanges` | var | Seventeen CIDR blocks that `net.IP.IsPrivate` does not cover, for example carrier-grade NAT `100.64.0.0/10` and the documentation ranges (src: backend/internal/safehttp/safehttp.go#extraInternalRanges). |
| `ValidateURL` | func | A URL check with a 10-second lookup bound, for a caller with no context (src: backend/internal/safehttp/safehttp.go#ValidateURL). |
| `ValidateURLContext` | func | The URL check with the lookup tied to a context. It requires the scheme to be `http` or `https` and a host, and refuses when any resolved address is internal (src: backend/internal/safehttp/safehttp.go#ValidateURLContext). |

### What the client does, by construction

- It does not follow redirects. A `3xx` is returned to the caller as the response ((src: backend/internal/safehttp/safehttp.go#newClient), `CheckRedirect`).
- It sets no proxy. The comment says `HTTP_PROXY` and similar variables must stay ignored, because a proxy would move the dial to the proxy's address ((src: backend/internal/safehttp/safehttp.go#newClient), `Transport`).
- It dials the vetted address and not the name a second time, so a name that resolves differently on the second lookup cannot reach a different address.
- `ValidateURL` is a convenience at save time. The comment says the dialer is the boundary and the URL check is not.

## Who calls it

- `internal/server/notify/webhook.go` builds the webhook dispatcher's client with `safehttp.Client(10 * time.Second)` (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher), and maps `ErrBlockedAddress` to the delivery error `blocked_address` (src: backend/internal/server/notify/webhook.go#classifyDeliveryError).
- `internal/server/handler_admin_credentials.go` calls `safehttp.ValidateURL` when a webhook is created (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) and when it is updated with a new URL (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook).
- `internal/reputation` does not import this package. Its provider clients are built with their own `http.Client` (see [[pkg-reputation]]).

## Tests

- (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses) (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_AllowsPublicAddresses) (test: backend/internal/safehttp/safehttp_test.go#TestValidateURL): the address policy and the URL check.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_C15RangesDoNotSwallowPublicNeighbours): the extra ranges, and that the ranges do not take in public neighbours.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_DialsTheVettedAddressNotTheName): the dial goes to the first vetted address, not the name, and the recording dial shows the address.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked): every resolved address is checked.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment): proxy variables are ignored; the test sets them and asserts that the proxy receives no connection.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_RefusesALoopbackServer): the redirect rule and an end-to-end refusal.
- No test in this package needs a database.

## Chapters it serves

- [[ssrf-and-outbound]]: the outbound-request rules across the product.
- [[webhooks]]: the webhook target check and the `blocked_address` delivery error.
- [[adr-0027-outbound-address-checks]]: which URLs are checked and which are not.
- [[threat-model]]: the server-side request forgery boundary.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The full list of the seventeen extra ranges is in the code (src: backend/internal/safehttp/safehttp.go#extraInternalRanges); a rebuilder copies the list from there

## Open questions

> [!question] The package comment (`safehttp/safehttp.go`, lines 1-15) says "Webhook targets, SAML metadata URLs and the OIDC issuer are all fetched by the server ... through this guard". The code does not do that. `domain/auth/saml.go` and `domain/auth/oidc.go` use their own `http.Client` with no address check, deliberately (the comments in both files say so), and [[adr-0027-outbound-address-checks]] records the decision. The comment in this package is out of date; the code and the ADR agree with each other.

> [!question] `ValidateURLContext` checks the addresses the resolver returns at save time. An address that resolves differently later is refused by the dialer, not here, so a saved URL can still be refused at delivery time. That is what the package comment describes; it is not a gap, but a rebuilder should not expect a save-time refusal to be final.
