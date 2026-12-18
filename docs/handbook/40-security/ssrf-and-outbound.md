---
title: SSRF and outbound requests
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/safehttp/**
  - backend/internal/server/notify/webhook.go
  - backend/internal/reputation/client.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/domain/auth/idpfetch.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/domain/auth/oidc.go
  - backend/internal/updatecheck/updatecheck.go
  - backend/internal/antivirus/antivirus.go
  - backend/internal/server/notify/email.go
design_sections:
  - Other protections
  - Small items
migrations: []
openapi_tags: []
aliases: [SSRF, safehttp, outbound requests, address guard]
---
# SSRF and outbound requests

The server makes outbound connections for webhooks, attachment reputation lookups,
SAML metadata, OIDC discovery and token exchange, the update check, the virus
scanner and mail. Where an operator-typed address could point the server at its own
network (server-side request forgery, SSRF), the connection is vetted at the moment
it is dialled. This note lists every outbound HTTP, SMTP and scanner connection found
in the backend (the database connection aside), states which are address-guarded and
which are not and why, and gives the guard's exact rules.

**Spec:** `DESIGN.md`, sections "Other protections" (webhook targets are
address-checked; IdP URLs are not) and "Small items" (the SAML metadata and OIDC
response caps). This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the `safehttp` package (the guard), its use for webhooks, and the bounds on every
other outbound client.

Out: webhook delivery, signing, retries and payloads ([[webhooks]],
[[events-and-outbox]]); reputation providers ([[attachment-reputation]]); scanning
([[attachment-scanning]]); SAML and OIDC sign-in ([[saml]], [[oidc]]); the update check
([[update-check]]); mail ([[notifications-and-email]]); secrets used on these
connections ([[secrets-and-crypto]]).

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents.

## Concepts

- [[glossary#SSRF guard]]: the dialer in `safehttp` that refuses internal addresses.
- [[glossary#Webhook]]: an operator-configured URL that receives ticket events.
- Internal address: one the guard refuses (rule 3).

## Data

| Table | Role here | Data note |
|---|---|---|
| `webhook_configs` | the target URL, checked on save | [[data-notifications#webhook_configs]] |
| `webhook_deliveries` | the stored error class of a failed delivery | [[data-notifications#webhook_deliveries]] |
| `settings` | `saml_metadata_url`, `saml_metadata_xml`, `oidc_issuer_url`, `attachment_scan_address` | [[settings-keys]] |

## Rules

### The guard

1. `safehttp.Client(timeout)` returns an `http.Client` whose dialer resolves the host
   once, checks every address it resolved to, refuses the connection if any one is
   internal, errors when the lookup fails or the name resolved to no address, and
   otherwise dials the first resolved address by IP, so the name is not resolved a
   second time. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_DialsTheVettedAddressNotTheName) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_AnEmptyAnswerIsAnError) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_RefusesANameThatResolvesToLoopback)
2. The client follows no redirect (a `3xx` is returned as the response), uses no proxy
   (so `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` are ignored), dials with a 10-second
   timeout, and applies its timeout to the whole request, the TLS handshake and the
   wait for response headers. (src: backend/internal/safehttp/safehttp.go#newClient) (src: backend/internal/safehttp/safehttp.go#newGuard) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment)
3. An address is internal, in this order of checks, when it is loopback, private
   (RFC 1918 or IPv6 unique-local `fc00::/7`), link-local unicast or link-local multicast
   (which covers `169.254.169.254` and `224.0.0.1`), unspecified, inside one of 17 extra
   ranges (`100.64.0.0/10`, `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`,
   `0.0.0.0/8`, `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `fec0::/10`,
   `100::/64`, `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`,
   `192.88.99.0/24`), or multicast or interface-local multicast. An IPv4-mapped IPv6
   address is judged as its IPv4 address: the standard checks (`IsLoopback`,
   `IsPrivate` and the rest) and the range test (`IPNet.Contains`) convert it
   themselves with `To4`. The function's own re-check of a mapped address
   (`ip.To4() != nil && !ip.Equal(v4)`) never runs, because `net.IP.Equal` treats the
   two forms as equal (the callout below this rule). The 17 are counted from
   `extraInternalRanges`. (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#extraInternalRanges) (spec: DESIGN.md, section "Other protections") (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)

> [!question] The comment above the re-check in `checkIP` says: "IPv6 unique-local
> (fc00::/7) is the v6 equivalent of a private range and IsPrivate covers it, but
> IPv4-mapped v6 addresses arrive as 16 bytes and have to be unwrapped first or every
> check above silently misses." The code runs every check above on the 16-byte form
> and they match it (`::ffff:127.0.0.1` is loopback, `::ffff:10.0.0.1` is private,
> `::ffff:100.64.0.1` is inside `100.64.0.0/10`), and the unwrap below the comment,
> `if v4 := ip.To4(); v4 != nil && !ip.Equal(v4)`, is never true, because
> `net.IP.Equal` reports a mapped address equal to its IPv4 form. (src: backend/internal/safehttp/safehttp.go#checkIP)

4. Every address refusal wraps `ErrBlockedAddress` ("refusing to connect"), so a caller
   can tell it from a network failure. The message is `refusing to connect to <kind>
   address <ip>`, where the kind is `loopback`, `private`, `link-local`, `unspecified`,
   `internal` (the 17 ranges) or `multicast`; an IPv4-mapped address is printed in its
   IPv4 form (`::ffff:127.0.0.1` gives `refusing to connect to loopback address
   127.0.0.1`). (src: backend/internal/safehttp/safehttp.go#ErrBlockedAddress) (src: backend/internal/safehttp/safehttp.go#checkIP) (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusalsWrapErrBlockedAddress)
5. `ValidateURL` is a save-time convenience, not the boundary: it refuses a URL that
   does not parse, a scheme other than `http` or `https`, no host, a name whose lookup
   fails or does not finish within 10 seconds, or any resolved address that is internal
   (by rule 3). It dials nothing. Unlike the dialer, it accepts a name that resolves to
   no address. `ValidateURLContext` is the same check with the lookup tied to the
   caller's context; `ValidateURL` is its only non-test caller. (src: backend/internal/safehttp/safehttp.go#ValidateURL) (src: backend/internal/safehttp/safehttp.go#ValidateURLContext) (src: backend/internal/safehttp/safehttp.go#validateLookupTimeout) (test: backend/internal/safehttp/safehttp_test.go#TestValidateURL) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestValidateURL_RefusesLiteralSpellings) (test: backend/internal/safehttp/safehttp_test.go#TestValidateURLContext_ALookupFollowsTheContext)
6. Outbound ports are not restricted by the guard or by `ValidateURL`. (src: backend/internal/safehttp/safehttp.go#ValidateURLContext) (spec: DESIGN.md, section "Other protections")

### Webhooks: the guarded caller

7. The webhook dispatcher sends every delivery through `safehttp.Client` with a
   10-second timeout. It is the only caller of `safehttp.Client` in non-test code.
   (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post)

   > [!question] No test pins this.

8. `POST /api/v1/admin/webhooks`, and `PATCH /api/v1/admin/webhooks/{id}` when the body
   sends `url`, call `ValidateURL` and answer `400 invalid_url` with its error text as
   the message. A refused edit changes nothing, and a `PATCH` without `url` is not
   checked against the stored address. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (test: backend/internal/server/handler_webhook_url_test.go#TestWebhookUpdate_ChecksTheTargetAddressAsCreateDoes) (test: backend/internal/server/handler_webhook_url_test.go#TestWebhookUpdate_OtherFieldsAreNotGatedOnTheAddress) (test: backend/internal/server/hardening_probes_test.go#TestHardeningProbes)
9. A failed delivery stores one error class: `other` when the request could not be
   built; `http_status` when a non-2xx answer came back (a redirect included);
   otherwise, from the error, in this order, `blocked_address` (the guard refused),
   `timeout`, `dns`, `tls`, `connection`, or `other`. A blocked address is never retried.
   (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (src: backend/internal/server/notify/webhook.go#classifyDeliveryError) (src: backend/internal/server/notify/webhook.go#shouldRetry) (test: backend/internal/server/notify/webhook_test.go#TestClassifyDeliveryError) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed)

### Outbound clients that are not address-guarded

10. Every document the server fetches from an identity provider (SAML metadata, OIDC
    discovery, the OIDC key set and the OIDC token exchange) goes through one client
    (`idpClient`), and none of them is address-guarded, by decision: a self-hosted
    identity provider on a private network is normal. The client uses the caller's TLS
    roots, applies a timeout, caps every response body, and never lets an `https` start
    URL redirect to anything but `https` (rule 11). The exposure is bounded by the
    timeout, the cap, and by not echoing a fetch error back to the caller: the handlers
    answer with fixed sentences. When metadata XML is stored (`saml_metadata_xml`), the
    URL is ignored and nothing is fetched. The SAML fetch is bounded by a 15-second
    timeout and a 4 MiB body cap (4,194,304 bytes; one byte more fails the load), treats
    an answer of `400` or above as a failure, and checks the signing certificates of what
    it parsed. A metadata URL a save sets must load: `PUT /api/v1/admin/saml` answers
    `400 invalid_saml_metadata` and `PATCH /api/v1/admin/settings` answers `400
    bad_request`, both with the fixed sentence "metadata_url could not be loaded as
    identity provider metadata, so nothing was saved. Check the URL and the server log.
    For an identity provider whose certificate comes from a private CA, paste the
    metadata XML instead." (the field name is `saml_metadata_url` on the settings door),
    before anything is stored or generated; the fetch error goes to the log only. A save
    that does not set the URL, and the hourly refresh, can still find the stored
    metadata unloadable: the save then answers `200` with only the warning "SAML config
    saved, but the identity provider metadata could not be loaded. Check the metadata URL
    and the server log.", never the fetch error. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (src: backend/internal/domain/auth/saml.go#LoadIdPMetadataURL) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/domain/auth/saml.go#metadataFetchTimeout) (src: backend/internal/domain/auth/saml.go#maxMetadataBytes) (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_sso.go#Server.reloadSSOAfterSettings) (spec: DESIGN.md, section "Other protections") (spec: DESIGN.md, section "Small items") (test: backend/internal/server/handler_admin_saml_spcert_test.go#TestSaveSAMLConfig_MetadataFailureIsNotEchoed) (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatCannotBeLoaded)
11. A metadata URL that a request sets must be `https`: `PUT /api/v1/admin/saml` refuses
    any other `metadata_url` with `400 invalid_url`, and `PATCH /api/v1/admin/settings`
    refuses any other `saml_metadata_url` with `400 bad_request`, both before anything is
    fetched (`metadataURLRefusal`; an empty value is a clear and is not refused). A URL
    already stored is not judged again, so an `http` URL saved by an earlier version is
    still loaded by start-up (`InitSAML`), by a save or a settings `PATCH` that does not
    set the URL, and by the hourly `RefreshSAML` when nothing is loaded yet or the stored
    settings differ from the ones the running middleware was built from; those loads
    follow its redirects with Go's default policy, and the `http_url` security warning
    asks for `https`. On every load, an `https` URL refuses a redirect away from `https`
    or past 10 redirects (`idpClient`), so an `https` URL that redirects to `http` is not loaded. A
    load that fails commits nothing: at start-up, and whenever no SAML middleware is
    running, SAML stays off until an administrator changes the URL; a server that
    already runs a SAML middleware keeps the one it has, built from the earlier
    settings (`buildSAMLMiddleware` returns `commit` false, and the save, the settings
    `PATCH` and `RefreshSAML` leave the running middleware alone). The unattended re-read of
    unchanged settings (the other branch of `RefreshSAML`) refuses an `http` URL without
    fetching it. (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/domain/auth/saml.go#SAMLConfig.HTTPSOnly) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/server/server.go#Server.InitSAML) (src: backend/internal/server/server.go#Server.RefreshSAML) (src: backend/internal/server/server.go#Server.reloadSAMLLocked) (src: backend/internal/server/server.go#Server.buildSAMLMiddleware) (spec: DESIGN.md, section "Other protections") (doc: docs/upgrade-notes-1.3.0.md, section "SAML: the identity provider's metadata URL must be https (From 1.2)") (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS) (test: backend/internal/server/handler_admin_saml_https_test.go#TestPatchSettings_RefusesASAMLMetadataURLThatIsNotHTTPS) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSAMLSave_AStoredHTTPURLIsNotJudgedAgain) (test: backend/internal/server/handler_admin_saml_redirect_test.go#TestInitSAML_AStoredHTTPSURLThatRedirectsToHTTPIsRefused) (test: backend/internal/server/handler_admin_saml_redirect_test.go#TestSaveSAMLConfig_AnHTTPSURLThatRedirectsToHTTPIsNotFollowed) (test: backend/internal/server/handler_admin_saml_redirect_test.go#TestRefreshSAML_ARetryWithNothingLoadedRefusesARedirectToHTTP) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNothingForAnHTTPURLAndSaysWhy)
12. OIDC discovery, the key set fetch and the token exchange use the same client
    (rule 10) and are each bounded by 15 seconds. Each response is read up to 1 MiB
    (1,048,576 bytes; one byte more is the error "the response is larger than 1 MiB");
    the token exchange's own library also stops at 1 MiB. An `https` issuer is never
    redirected to `http` by any of the three, and when its discovery document names an
    `authorization_endpoint`, `token_endpoint` or `jwks_uri` that is not `https`, the
    provider is not loaded (the client secret and the sign-in code go only to an `https`
    token endpoint). An issuer that is not `https` is a stored 1.2 value: it keeps loading
    with the endpoints its own document names, and the security warnings say so. An
    issuer a save sets must be `https` (no loopback exception): `400 invalid_url` from
    `PUT /api/v1/admin/oidc`, and the same code from `PATCH /api/v1/admin/settings`;
    blank (switching it off) and the issuer already stored are not judged. An enabled
    configuration that does not load is refused, `400 invalid_oidc_config` on both
    doors, with the fixed sentence "issuer_url could not be loaded as an OpenID Connect
    provider, so nothing was saved. Check the issuer URL, that its discovery document
    names https endpoints, and the server log. For a provider whose certificate comes
    from a private CA, add that CA to the server's trust store (SSL_CERT_FILE)." (the
    field name is `oidc_issuer_url` on the settings door); nothing is stored and the
    running provider is left alone, and the fetch error goes to the log only. Switching
    OIDC off needs no discovery. When OIDC is enabled and complete but the provider
    loaded is not the saved one (it was down at start, or another replica saved), the
    hourly sweep loads the saved settings, backing off 0, 1, 3, then 7 sweeps after
    each failure. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange) (src: backend/internal/domain/auth/oidc.go#oidcFetchTimeout) (src: backend/internal/domain/auth/oidc.go#oidcMaxResponseBytes) (src: backend/internal/server/handler_admin_sso_guard.go#oidcIssuerRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#oidcLoadRefusalMessage) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/server.go#Server.RefreshOIDC) (spec: DESIGN.md, section "Small items") (test: backend/internal/domain/auth/oidc_test.go#TestNewOIDCProvider_RefusesAnOversizeDiscoveryDocument) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_RefusesEndpointsThatAreNotHTTPSOnAnHTTPSIssuer) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_DoesNotFollowAnHTTPSToHTTPRedirect) (test: backend/internal/domain/auth/oidc_test.go#TestVerifyIDToken_RefusesAnOversizeKeySet) (test: backend/internal/domain/auth/oidc_exchange_timeout_test.go#TestExchange_DefaultsToTheDocumentedTimeout) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_DiscoveryFailureIsNotEchoed)
13. Reputation lookups go only to each provider's fixed `https` base URL (VirusTotal,
    MetaDefender, PolySwarm, CIRCL hashlookup); the override `WithBaseURL` is for tests
    and no production caller passes it. The client has a 15-second timeout (3 seconds
    for CIRCL), follows no redirect (so a provider's key header cannot be carried to
    another host), sends the key in a header, never the URL (CIRCL has no key and sends
    no credential header), and reads at most 1 MiB. (src: backend/internal/reputation/client.go#newClient) (src: backend/internal/reputation/client.go#WithBaseURL) (src: backend/internal/reputation/client.go#maxBody) (src: backend/internal/reputation/circl.go#clTimeout) (test: backend/internal/reputation/redirect_test.go#TestProviders_DoNotFollowARedirect)
14. The update check, when an administrator turns it on, calls one fixed GitHub URL
    with a 10-second timeout and reads at most 1 MiB. It follows redirects with Go's
    default policy. (The SAML and OIDC clients follow redirects only for a stored `http` URL, with that
    policy; an `https` one refuses a redirect to `http`, and the webhook and reputation
    clients refuse every redirect.)
    (src: backend/internal/updatecheck/updatecheck.go#ReleasesURL) (src: backend/internal/updatecheck/updatecheck.go#DefaultTimeout) (src: backend/internal/updatecheck/updatecheck.go#New)
15. The virus scanner is dialled at `unix://<path>` or `tcp://<host>:<port>` from the
    `attachment_scan_address` setting, or `CLAMAV_ADDR` when the setting is empty; the
    save checks only the address's shape (`400 invalid_scanner_address`), not where it
    points. A saved address that cannot be read is an error, not "no address": the upload is
    refused `500 internal_error` instead of being stored unscanned. The setting is a step-up key. The dialer treats any address that does not start
    `unix://` as TCP, which matters for a `CLAMAV_ADDR` that the save-time shape check
    never saw. The dial has a 5-second timeout, a ping a 5-second deadline, and a scan a
    deadline of one minute per 25 MiB, never less than one minute. (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (src: backend/internal/server/handler_admin_settings.go#validScannerAddr) (src: backend/internal/antivirus/antivirus.go#Scanner.dial) (src: backend/internal/antivirus/antivirus.go#New) (src: backend/internal/antivirus/antivirus.go#scanTimeoutFor) (test: backend/internal/server/handler_attachments_scan_test.go#TestSettings_RefuseAnInvalidScanPolicyAndAddress) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_TheSavedAddressWinsOverTheEnvironment)
    The reply is read up to clamd's NUL terminator. A reply cut off before the terminator,
    or a read that fails after some of it arrived, is `Unavailable` and never `Clean`, and
    a ping is alive only on a terminated `PONG`; the attachment policy decides what
    `Unavailable` means for the upload. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (src: backend/internal/antivirus/antivirus.go#Scanner.Ping) (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable) (test: backend/internal/antivirus/antivirus_test.go#TestPing_AnUnterminatedPongIsNotAlive)
16. Mail goes to `SMTP_HOST:SMTP_PORT` from the environment. A password is never sent
    without TLS (implicit TLS on port 465, STARTTLS elsewhere, failing when STARTTLS is
    not offered); a user name with no password is refused without TLS like a password;
    with no password and no user name, plain SMTP is allowed only when the connection
    reached a loopback, RFC 1918 or IPv6 unique-local address (the address the
    connection actually reached, not the configured name). STARTTLS is used whenever it
    is offered. The whole delivery is bounded by 20 seconds (`smtpTimeout`), and TLS is
    at least 1.2. (src: backend/internal/server/notify/email.go#smtpTimeout) (src: backend/internal/server/notify/email.go#sendMail) (src: backend/internal/server/notify/email.go#isPrivateIP) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule) (test: backend/internal/server/notify/smtp_tls_test.go#TestIsPrivateIP) (test: backend/internal/server/notify/smtp_timeout_test.go#TestSendMailWithTimeout_GivesUpOnASilentServer)
17. The OAuth server for MCP connections fetches no URL that a registrant sends; client
    ID metadata documents are not supported. (src: backend/internal/domain/connection/service.go#Service.Register) (spec: DESIGN.md, section "Threats and what answers each") (spec: DESIGN.md, section "What is supported, and what is not")

> [!question] The package comment at the top of `safehttp.go` says: "Package safehttp
> makes outbound requests to addresses an operator supplies without handing the caller
> a way to reach the network the server sits on. Webhook targets, SAML metadata URLs and
> the OIDC issuer are all fetched by the server from a URL someone typed into an admin
> form. Without a guard that is a request forgery primitive: the app container can reach
> the database, the antivirus daemon, the Docker host and cloud metadata endpoints, none
> of which are reachable from outside. The check lives in the dialer rather than in
> URL parsing on purpose. Checking the string catches "http://127.0.0.1" and nothing
> else: a DNS name that resolves to a private address defeats it, so does a redirect to
> one, and so does a name that resolves differently on the second lookup than the first
> (DNS rebinding). Vetting the IP at the moment of connection catches all three,
> because every one of them has to dial eventually." The comment in `fetchIdPMetadata` says: "NOT
> address-guarded, deliberately: a self-hosted deployment commonly runs its IdP on the
> same private network, so refusing private addresses here would break a normal
> topology on upgrade. The exposure is bounded instead by the timeout and by not echoing
> the fetch error back to the caller — see handleSaveSAMLConfig. Webhook targets ARE
> guarded, because those are external by definition." The code calls `safehttp.Client`
> only from the webhook dispatcher (rule 7). (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher)

## Edge cases

1. A name that resolves to a public and a loopback address: refused, because every
   resolved address is checked. (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked)
2. `::ffff:169.254.169.254` (IPv4-mapped metadata endpoint): refused. (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses)
3. Literal spellings that embed an internal IPv4 address (`0.0.0.1`, 6to4
   `2002:7f00:1::`, a Teredo address, `::ffff:127.0.0.1`, NAT64 forms, `::7f00:1`):
   refused with nothing dialled; decimal, hex, octal and short spellings such as
   `2130706433` and `127.1` either fail to resolve or resolve to `127.0.0.1` and are
   refused. (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_RefusesLiteralSpellings) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_NonLiteralNumericSpellingsNeverReachAnInternalAddress)
4. Public neighbours of the refused ranges (for example `192.0.1.1`, `198.51.99.1`,
   `2001:db7::1`, `64:ff9b:2::1`): allowed. (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_C15RangesDoNotSwallowPublicNeighbours)
5. A receiver that answers `302`: the redirect is not followed; the attempt is
   recorded as `http_status` with code 302. (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed)
6. `HTTP_PROXY` set in the environment: ignored; the target's own address is dialled.
   (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment)
7. A SAML save with `metadata_url` `HTTP://host/m` (upper-case scheme), `ftp://...`, a
   scheme-relative or a scheme-less URL: `400 invalid_url`, nothing fetched, the stored
   configuration unchanged. (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS)
8. A webhook `url` of `http://localhost:9200/hook` on `PATCH`: `400 invalid_url`, the
   stored URL unchanged. (test: backend/internal/server/handler_webhook_url_test.go#TestWebhookUpdate_ChecksTheTargetAddressAsCreateDoes)
9. A SAML or OIDC save whose provider cannot be loaded: `400` with a fixed sentence, nothing stored, the running provider left alone (rules 10 and 12). (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatCannotBeLoaded) (test: backend/internal/server/sso_oidc_fetch_test.go#TestPatchSettings_RefusesAnOIDCSaveThatCannotBeLoaded)
10. A 1.2 install with an `http` OIDC issuer: it keeps loading, and a save that does not set the issuer is accepted; a save that sets another `http` issuer, enabled or not, is `400 invalid_url`. (test: backend/internal/server/sso_oidc_fetch_test.go#TestSaveOIDCConfig_AStoredHTTPIssuerIsNotJudgedAgain)
11. An `https` OIDC issuer that redirects to `http`: the redirect is not followed and the provider does not load. (test: backend/internal/server/sso_oidc_fetch_test.go#TestInitOIDC_DoesNotFollowAnHTTPSToHTTPRedirect)
12. An OIDC provider that stays down: the sweep backs off between tries instead of fetching every hour, and a successful load forgets the backoff. (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_BacksOffWhileTheProviderStaysDown) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_ASuccessfulLoadForgetsTheBackoff)

## Flows

```mermaid
sequenceDiagram
    participant D as Webhook dispatcher
    participant C as safehttp client
    participant R as DNS resolver
    participant T as Target
    D->>C: POST url (10 s)
    C->>R: LookupIPAddr(host)
    R-->>C: addresses
    C->>C: checkIP each address
    alt any internal
        C-->>D: ErrBlockedAddress (class blocked_address, no retry)
    else lookup failed or none resolved
        C-->>D: error
    else all public
        C->>T: dial first address by IP (10 s), send
        T-->>C: response (3xx not followed)
        C-->>D: status
    end
```

One guarded delivery, as `guardedDial` and the client's settings make it. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (src: backend/internal/safehttp/safehttp.go#newClient)

## Interfaces

### REST

`POST /api/v1/admin/webhooks` and `PATCH /api/v1/admin/webhooks/{id}` (rule 8);
`PUT /api/v1/admin/saml`, `PUT /api/v1/admin/oidc` and `PATCH /api/v1/admin/settings`
for the SAML, OIDC and scanner addresses (rules 10, 11, 12 and 15). Capability cells are
in [[route-map]].

### MCP tools

Not applicable: no MCP tool sets an outbound address or makes an outbound request
itself (`list_attachments` makes no reputation lookup). A tool that changes a ticket
raises events that the webhook dispatcher delivers, as every other door does.

### UI

The Webhooks page shows `invalid_url` from the save; see [[webhooks]].

## Configuration

- Settings: `saml_metadata_url`, `saml_metadata_xml`, `oidc_issuer_url`,
  `attachment_scan_address` (all step-up), the reputation provider keys and switches,
  the update check switch. See [[settings-keys#saml_metadata_url]],
  [[settings-keys#oidc_issuer_url]], [[settings-keys#attachment_scan_address]].
- Environment: `CLAMAV_ADDR`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`.
  See [[env-vars]]. No variable turns the guard off.

## Events and audit

Not applicable here: webhook delivery results are recorded by the webhook feature
([[webhooks]]).

## Security notes

- The guard lives in the dialer, not in URL parsing, so a name that resolves to an
  internal address and DNS rebinding are caught at connection time. A redirect is never
  followed by the guarded client, so a redirect to an internal address is not reached.
  (src: backend/internal/safehttp/safehttp.go#guard.guardedDial)
- The list cannot be complete: an operator's own NAT64 prefix or an ISATAP address
  looks public. Accepted by DESIGN.md. (spec: DESIGN.md, section "Other protections")
- The stored error class tells the administrator who configured a hook whether a host
  and port answered; accepted, because only an administrator can configure a hook.
- The unguarded clients take their address from step-up settings (`saml_metadata_url`,
  `oidc_issuer_url`, `attachment_scan_address`), from the environment (`CLAMAV_ADDR`,
  `SMTP_HOST`), or from constants in the code (the reputation providers, the update
  check); see [[settings-keys]].
- Decision record: [[adr-0027-outbound-address-checks]].

## Tests that pin it

- `backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses`: the internal addresses (DB-free).
- `backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges`: the 1.3.0 ranges (DB-free).
- `backend/internal/safehttp/safehttp_ranges_test.go#TestClient_RefusesALoopbackServer`: the real client against a live loopback server, no connection (DB-free).
- `backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried`: one attempt, no retry.
- `backend/internal/server/hardening_probes_test.go#TestHardeningProbes` (subtest `C-15`): literal spellings refused on webhook create and edit.
- `backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS`: SAML metadata URL must be https.
- `backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule`: every row of the SMTP TLS rule.

## Rebuild checklist

- [ ] C1 tables listed
- [ ] C2 the webhook and SSO routes named; cells in [[route-map]]
- [ ] C3 n/a: no MCP outbound request
- [ ] C4 settings and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: delivery results belong to [[webhooks]]
- [ ] C7 Webhooks page named by note
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0027-outbound-address-checks]] linked
- [ ] C10 open questions flagged
- [ ] C11 the refused ranges, the client settings and every outbound client's bounds are stated here
- [ ] A rebuild answers: a hook at `http://127.0.0.1` is refused on save and at delivery; a redirect is not followed; a hook whose name resolves to `10.0.0.5` never connects; SAML metadata on a private address still loads; a new SAML metadata URL that is not `https` is refused

## Open questions

- The comment in `checkIP` says the checks miss an IPv4-mapped address unless it is unwrapped; the checks match it and the unwrap never runs (the callout after rule 3).
- The `safehttp` package comment and the SAML fetch comment disagree on whether SAML and OIDC are fetched through the guard (the callout after rule 17).
- Rule 7: no test builds the production webhook dispatcher and sees a delivery refused by the guard; the tests inject the client.
