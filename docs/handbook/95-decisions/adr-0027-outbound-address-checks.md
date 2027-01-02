---
title: "ADR-0027: Webhook targets are checked at connect time, and identity-provider URLs are not"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/safehttp/safehttp.go
  - backend/internal/server/notify/webhook.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_webhooks.go
  - backend/internal/domain/auth/oidc.go
  - backend/internal/domain/auth/idpfetch.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/domain/admin/settings.go
design_sections:
  - "Other protections"
  - "Notifications (v1)"
migrations: []
openapi_tags:
  - "Admin: Webhooks"
  - "Admin: Single sign-on"
aliases: [ADR-0027, safehttp, SSRF guard, outbound address checks]
---
# ADR-0027: Webhook targets are checked at connect time, and identity-provider URLs are not

- **Decision status:** Proposed
- **Date:** 2026-09-14 (the connect-time check first appears in source in commit f9bd8ff3, "fix: decompression bombs, SMTP hang, unreachable email, MFA lockout, SSRF", which adds `safehttp` with `guardedDial` and gives the webhook dispatcher the guarded client. The DESIGN sentence that exempts the identity-provider URLs first appears in commit b682ac4d, 2026-09-15. The three C-15 ranges were added in commit 635ca570, 2026-11-28. The date the decision was taken is not recorded.)
- **Decided by:** not recorded. The three extra refused ranges `0.0.0.0/8`, `2002::/16` and `2001::/32` come from commit 635ca570 (2026-11-28, "refuse 0/8, 6to4 and Teredo"), whose message cites C-15. The comment on `TestCheckIP_RefusesTheC15Ranges` says only "C-15: three ranges Go's IsPrivate and the old list did not cover". DESIGN names C-15 only in the heading "Webhooks (C-08, DE-7, C-15)", and the text under that heading does not mention address ranges. DESIGN's "Other protections" dates the newer ranges to "the 1.3.0 hardening" and gives no day or decider. (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)

## Context

An administrator configures webhook targets, and the server then makes outbound requests to them. A hostname can resolve to an internal address, a redirect can point at one, and DNS can change between the check and the connection (rebinding). A check made only when the URL is saved does not stop any of these. (spec: DESIGN.md, section "Other protections")

The identity-provider URLs (SAML metadata and the OIDC issuer) are also outbound fetches. A self-hosted identity provider on a private network is a normal setup, so an address check would break it. DESIGN decides these URLs are restricted by who may set them instead. (spec: DESIGN.md, section "Other protections")

See also [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents.

## Decision

Outbound webhook requests use `safehttp.Client`, built with a 10-second timeout. (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) Its dialer resolves the host, checks every resolved address against the refused ranges, and dials the vetted addresses in turn, by IP, until one connects, never by name. This refuses an internal hostname, a redirect to an internal address and DNS rebinding. The client returns a redirect's 3xx to the caller and does not follow it, and it has no proxy, so `HTTP_PROXY` and similar variables are ignored. (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/safehttp/safehttp.go#newClient) (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment)

The guarded client is not the only outbound client in the code. The reputation lookups do not use it: their provider base URLs are fixed in code, and a comment on the base-URL option says an operator-typed base URL must go through `internal/safehttp`. (src: backend/internal/reputation/client.go#WithBaseURL)

The refused ranges are a closed list. `checkIP` refuses loopback, private (RFC 1918 and IPv6 unique-local), link-local unicast and multicast, unspecified, and multicast and interface-local multicast addresses. An IPv4-mapped IPv6 address is judged as its IPv4 address, so `::ffff:10.0.0.5` is refused. `extraInternalRanges` adds 18 CIDRs: `100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`, `0.0.0.0/8`, `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `::ffff:0:0:0/96`, `fec0::/10`, `100::/64`, `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24` and `192.88.99.0/24`. `2001::/23` is not refused as a whole. (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#extraInternalRanges) (spec: DESIGN.md, section "Other protections") (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)

A name that resolves to no address is an error. (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_AnEmptyAnswerIsAnError)

A URL is also checked when it is saved, by `ValidateURL`, in the webhook create and update handlers. `ValidateURL` accepts only `http` and `https`, needs a host, resolves the name with its lookup bounded at 10 seconds, and runs `checkIP` on every address, so the same ranges apply. The dial-time check is the one that counts. (src: backend/internal/safehttp/safehttp.go#ValidateURLContext) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/safehttp/safehttp.go#ValidateURL)

Ports are not restricted. The delivery error class stored for a failed delivery tells the administrator who configured the hook whether a host and port answered. DESIGN accepts this, because only an administrator configures a hook. (spec: DESIGN.md, section "Other protections")

The stored class is one of seven values: `http_status`, `timeout`, `dns`, `tls`, `blocked_address`, `connection` and `other` (`DeliveryErrors`). These are the same seven that DESIGN lists for a webhook's last delivery. DESIGN's "Other protections" names three of them, `timeout`, `connection` and `tls`, as the classes that show whether a host and port answered. That is not a full list. (src: backend/internal/server/notify/webhook.go#DeliveryErrors) (spec: DESIGN.md, section "Notifications (v1)") For a request that failed, `classifyDeliveryError` picks one of the six classes other than `http_status`. An error that wraps `safehttp.ErrBlockedAddress` is `blocked_address`; it is tested first. `http_status` is stored when a response came back with a status outside 2xx. (src: backend/internal/server/notify/webhook.go#classifyDeliveryError) (src: backend/internal/server/notify/webhook.go#DeliveryHTTPStatus)

The SAML metadata URL and the OIDC issuer URL are not address-checked. They are restricted by the step-up settings that set them, and by the `PUT /api/v1/admin/saml` and `PUT /api/v1/admin/oidc` routes, which need a session and always step up. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider)

## Alternatives rejected

- Checking only at save time. A rebinding or a redirect would get past it. Inferred: DESIGN says the target is checked "at the moment of connection" and gives this reason, but does not say a save-time-only check was considered and rejected. (spec: DESIGN.md, section "Other protections")
- Restricting ports. Not built. DESIGN records the cost: the stored error class shows whether a host and port answered. DESIGN accepts that cost, because only an administrator configures a hook. (spec: DESIGN.md, section "Other protections")
- Address-checking the identity-provider URLs. A self-hosted provider on a private network is a normal topology, and the step-up rule already limits who can set the URL. (spec: DESIGN.md, section "Other protections")
- Refusing all of `2001::/23`. DESIGN gives the reason: the range holds globally reachable assignments. (spec: DESIGN.md, section "Other protections")

## Since then

- The identity-provider reads are session only (#730). `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` refuse machine credentials (`DenyMachineCredentials`), and their capability is `admin.sso.read`, which a key does not hold. A key holding `settings:read` could read them before. The metadata URL and issuer show how sign-in is wired, and the handler blanks only the secrets. The address rule is unchanged: these URLs are still not address-checked, and their protection is still who may set them. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/domain/capability/table.go#buildTable)
- The settings dump hides the same `saml_*` and `oidc_*` rows, flags included, from a machine credential (`SessionRead`). (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly)
- The REST parity matrix pins the refusal: its golden file, `backend/internal/server/testdata/parity/rest.golden`, records `403 session_required` for a key holding `settings:read` on both reads, and the test fails when the server answers otherwise. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
- **The identity-provider fetches got scheme and size rules, not an address check (#744, #746).** A SAML metadata URL that is saved must be `https`, on both `PUT /api/v1/admin/saml` and the settings `PATCH`; a URL already stored as `http` is not judged again at a save (a security warning covers it). An `https` metadata URL that redirects to `http` is refused at every load (start-up, a save, the hourly refresh), because the metadata decides whose signature signs anyone in; the refresh also refuses any URL that is not `https`. The OIDC discovery document and key set are each read through a client that fails once a response passes 1 MiB. A fetched SAML metadata document over 4 MiB is refused (`maxMetadataBytes`), and the metadata fetch stops after 10 redirects (an explicit limit for an `https` URL, Go's default for an `http` one). (src: backend/internal/domain/auth/saml.go#maxMetadataBytes) None of this checks the address the host resolves to, so these URLs can still name an internal host, and the rule that only an administrator with a fresh proof may set them is still the protection. (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/domain/auth/idpfetch.go#cappedTransport) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS) (test: backend/internal/server/handler_admin_saml_redirect_test.go#TestSaveSAMLConfig_AnHTTPSURLThatRedirectsToHTTPIsNotFollowed)
- **One client for every identity-provider fetch, and refusals at save (#818, #819).** Every document the app fetches from an identity provider (SAML metadata, OIDC discovery, the OIDC key set and the OIDC token exchange) goes through `idpClient`, so the rules are written once. The client takes the caller's TLS roots (a test gives one that trusts its server), a timeout (15 seconds for metadata, discovery and the key set; the token exchange uses the same 15 seconds, read by `exchangeTimeout`; only a test overrides it, through the `fetchTimeout` field), a cap on every body (4 MiB for SAML metadata, 1 MiB for OIDC, enforced as the body is read, so the library that reads with `io.ReadAll` is bounded too), and, for a start URL that is `https`, a refusal of any redirect that leaves `https` and a stop after 10 redirects. A start URL that is not `https` (a stored legacy one) keeps the default redirect policy. The client is still not address-guarded and is not `safehttp`: a self-hosted provider on a private network is a normal setup, and the exposure is bounded by the timeout, the cap, the rule on who may set the URL, and the handlers answering with fixed sentences instead of the fetch error. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/idpfetch.go#maxIdPRedirects) (src: backend/internal/domain/auth/saml.go#metadataFetchTimeout) (src: backend/internal/domain/auth/oidc.go#oidcMaxResponseBytes) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_RedirectPolicy) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_TimeoutCapAndTheCallersClient)
- **An `https` OIDC issuer must name `https` endpoints.** After discovery, `NewOIDCProvider` refuses an issuer whose document gives an `authorization_endpoint`, `token_endpoint` or `jwks_uri` that is not an `https` URL, because the document decides where the code and the client secret go. A stored issuer that is not `https` keeps the endpoints its own document names. The token exchange also uses `idpClient`, so the code and the secret go only to an `https` token endpoint that stays `https`. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_RefusesEndpointsThatAreNotHTTPSOnAnHTTPSIssuer) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_AnHTTPIssuerKeepsLoadingWithItsHTTPEndpoints)
- **A save that cannot load is refused, with a fixed message.** An OIDC issuer a save sets must be `https` unless it is the issuer already stored (`400 invalid_url`), and an OIDC configuration the save leaves enabled must load: discovery runs on the candidate before anything is stored, and a failure answers `400 invalid_oidc_config` and leaves the running provider alone. Both the dedicated `PUT /api/v1/admin/oidc` and the settings `PATCH` do this. A SAML metadata URL a save sets must also load (`LoadIdPMetadataURL`: fetch, parse and the signing-certificate check), on both doors. The refusal text is fixed and the fetch error goes to the log only, because echoing it would make the form a port scanner. A stored OIDC redirect URL is the administrator's; when none is stored the callback is computed from `BASE_URL` at each load and never stored. (src: backend/internal/server/handler_admin_sso_guard.go#oidcIssuerRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#oidcLoadRefusalMessage) (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) (src: backend/internal/domain/auth/saml.go#LoadIdPMetadataURL) (src: backend/internal/server/server.go#Server.oidcRedirectURL) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_DiscoveryFailureIsNotEchoed) (test: backend/internal/server/handler_admin_saml_spcert_test.go#TestSaveSAMLConfig_MetadataFailureIsNotEchoed)

## Consequences

- The refused list cannot be complete. A NAT64 prefix an operator chose for their own network, or an ISATAP address, looks like a public address and is not refused. DESIGN accepts that. (spec: DESIGN.md, section "Other protections")
- A webhook to a private host is refused, even when the operator wants it. The operator has no switch for that in this decision.
- Identity-provider URLs can reach internal addresses. Their protection is the rule on who may set them, so any change to that step-up rule changes the risk.
- The stored delivery error class tells an administrator whether a host and port answered. DESIGN accepts this.

## Tests that pin it

- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_DialsTheVettedAddressNotTheName): the dialer connects to the checked IP, not to the name, so there is no second lookup to rebind.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked): every address a name resolves to is checked, not only the first.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects): the client returns a redirect instead of following it.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges): 23 addresses in the extra ranges and internal IPv4 addresses embedded in IPv6 forms (6to4, Teredo, NAT64, IPv4-mapped and IPv4-compatible) are each refused with `ErrBlockedAddress`. The test's comment names three of the ranges as review item C-15.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_C15RangesDoNotSwallowPublicNeighbours): the extra ranges do not swallow the public addresses beside them, such as the rest of `2001::/23`.
- (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment): the client ignores proxy environment variables.

## Do not "fix"

- Do not follow redirects in the webhook client. A redirect is the receiver saying "not here", and following it turns a POST into a bodyless GET.
- Do not dial by name, and do not re-resolve after the check.
- Do not add a proxy to the webhook client. The guard vets the address that is dialed, and a proxy would dial a different one.
- Do not address-check the SAML or OIDC URLs as a fix. Restrict who may set them instead, and see "What would reverse it" below.
- Do not drop the save-time `ValidateURL` on the webhook handlers as redundant. It gives the administrator an error when they save a bad URL.

## What would reverse it

A new ADR that supersedes this one. The likely triggers are a deployment that needs webhooks to reach internal hosts, which would need an explicit allow-list rather than a removed check, or a change to who may set the identity-provider URLs, which would reopen the SSRF question for those fetches.

## Sources

- (spec: DESIGN.md, section "Other protections")
- (src: backend/internal/safehttp/safehttp.go#Client)
- (src: backend/internal/safehttp/safehttp.go#guard.guardedDial)
- (src: backend/internal/safehttp/safehttp.go#checkIP)
- (src: backend/internal/safehttp/safehttp.go#ValidateURLContext)
- (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
- (spec: DESIGN.md, section "Notifications (v1)")
- (src: backend/internal/server/notify/webhook.go#classifyDeliveryError)
- (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher)
