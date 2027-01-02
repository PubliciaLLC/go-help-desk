---
title: Outbound fetch of identity-provider documents
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/idpfetch.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/domain/auth/oidc.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/server/handler_admin_sso.go
  - backend/internal/server/server.go
  - backend/internal/server/handler_auth.go
design_sections:
  - "SAML (Optional, Off by Default)"
  - "OIDC (Optional, Off by Default)"
  - "Other protections"
  - "Small items"
migrations: []
openapi_tags: ["Admin: Single sign-on", "Admin: Settings"]
aliases: [idpfetch, idpClient, cappedTransport, IdP fetch, metadata fetch, discovery fetch, SAMLart]
---
# Outbound fetch of identity-provider documents

The server fetches four kinds of document from an identity provider: SAML metadata, the OIDC discovery document, the OIDC key set (JWKS), and the OIDC token response. All four go through one client, built by `idpClient` in `backend/internal/domain/auth/idpfetch.go`, so the rules are written once: the process's TLS roots, a 15-second timeout, a cap on every body, and a rule that an https URL never redirects to anything but https. The fetch is deliberately **not** address-guarded: a self-hosted identity provider on a private network is a normal setup. This note states the client's rules, the https rule at save time, the "a save must load" rule, the hourly retry that follows a failed load, the refusal of the SAML artifact binding, the codes and warnings an administrator sees, and what remains unbounded.

**Spec:** `DESIGN.md`, sections "SAML (Optional, Off by Default)" (IdP metadata, the artifact binding), "OIDC (Optional, Off by Default)" (the issuer is https, a save must load), "Other protections" (IdP URLs are restricted by who may set them) and "Small items" (the 4 MiB and 1 MiB caps). This note maps the spec to the code. DESIGN.md wins on conflict. The address-guarded half of the outbound rules (webhook targets) is [[ssrf-and-outbound]] and the decision is [[adr-0027-outbound-address-checks]].

## Scope

In: `idpClient` and `cappedTransport`; the https rule for a metadata URL and an issuer; refusing a save that does not load; the sweeps that retry a configuration that is not live; the SAML artifact refusal; the codes `invalid_url`, `invalid_oidc_config` and `invalid_saml_metadata` as the fetch rules produce them; the notices in the warnings bar that these rules cause; what is not bounded.

Out: the sign-in flows themselves ([[saml]], [[oidc]]); the lockout guard on a save ([[idp-lockout-guard]]); address guarding of webhooks and the other outbound clients ([[ssrf-and-outbound]]); the full error-code catalogue ([[error-codes]]); the one-time handover and single-use assertion rules of SAML ([[saml]]).

See also [[login-error-codes]] for the codes carried on the login page address.

## Concepts

- **IdP document**: SAML metadata, OIDC discovery, OIDC key set or OIDC token response.
- **`idpClient`**: the one function that builds the HTTP client for a fetch. It takes the caller's client (for TLS roots), a timeout, a byte cap and the start URL. (src: backend/internal/domain/auth/idpfetch.go#idpClient)
- **`cappedTransport`**: a round tripper that wraps each response body so that a read fails once more than the cap has been read. (src: backend/internal/domain/auth/idpfetch.go#cappedTransport)
- **Start URL**: the URL a fetch begins at: the SAML metadata URL, the OIDC issuer, or the token endpoint. Whether the redirect rule applies depends on whether it is https.
- **Save-must-load**: a save that sets a URL fetches it first, and is refused (nothing stored) when it does not load.
- **Sweep**: the hourly tick that retries a configuration that should be live and is not. (src: backend/internal/server/server.go#Server.RefreshSSO)
- **Stored legacy URL**: an `http` metadata URL or issuer held by an install from before the https rule. It keeps loading, with warnings.

## Data

No table of its own. The documents are fetched from the addresses held in settings.

| Setting | Role here | Note |
|---|---|---|
| `saml_metadata_url` | The URL fetched for IdP metadata. Alternative to `saml_metadata_xml`; when XML is set the URL is ignored and nothing is fetched. | [[settings-keys#saml_metadata_url]] |
| `oidc_issuer_url` | The issuer whose discovery document is fetched. | [[settings-keys#oidc_issuer_url]] |

### The numbers

| Constant | Value | Applies to |
|---|---|---|
| `metadataFetchTimeout` | 15 seconds | One SAML metadata fetch (both the context and the client timeout) (src: backend/internal/domain/auth/saml.go#metadataFetchTimeout) |
| `maxMetadataBytes` | 4 MiB (`4 << 20`) | A SAML metadata document read from a URL (src: backend/internal/domain/auth/saml.go#maxMetadataBytes) |
| `MaxIdPMetadataXMLBytes` | 256 KiB (`256 << 10`) | Pasted metadata XML (not fetched; a separate cap) (src: backend/internal/domain/auth/saml_metadata.go#MaxIdPMetadataXMLBytes) |
| `oidcFetchTimeout` | 15 seconds | Discovery, the key set and the token exchange (src: backend/internal/domain/auth/oidc.go#oidcFetchTimeout) |
| `oidcMaxResponseBytes` | 1 MiB (`1 << 20`) | A discovery document, a key set and a token response (src: backend/internal/domain/auth/oidc.go#oidcMaxResponseBytes) |
| `maxIdPRedirects` | 10 | Redirects an https start URL may follow (src: backend/internal/domain/auth/idpfetch.go#maxIdPRedirects) |
| `maxOIDCRetrySkip` | 7 sweeps | Most sweeps skipped between OIDC retries (src: backend/internal/server/server.go#maxOIDCRetrySkip) |

## Rules

### The client

1. SAML metadata (`fetchIdPMetadata`), OIDC discovery and the key set (`NewOIDCProvider`) and the OIDC token exchange (`OIDCProvider.Exchange`) each build their client with `idpClient`. In the application's own code no other call fetches an IdP document; the one outside path is the SAML library's artifact resolution, which the ACS refuses (rule 27). (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_RedirectPolicy)
2. The client takes its TLS roots, and any proxy setting, from the caller's client (`base.Transport`; nil means the default transport). The caller's client is copied, never changed. In production the server passes none, so the process's roots are used; a test passes a client that trusts its test server. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_TimeoutCapAndTheCallersClient)
3. The timeout is 15 seconds for a metadata fetch and for each OIDC fetch, covering the whole request including redirects and the body read. A shorter timeout on the caller's client is kept; a longer one is cut to 15 seconds. The token exchange takes its timeout from the provider (`fetchTimeout`, 15 seconds unless a test shortens it). (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.exchangeTimeout) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_TimeoutCapAndTheCallersClient)
4. Every response body is capped. The cap wraps the body, so the check happens as the body is read: a read that passes the cap by one byte fails with an error that names the cap ("larger than 4 MiB", "larger than 1 MiB", or a byte count when the cap is not a whole number of MiB). The wrapper exists because go-oidc reads discovery and the key set with `io.ReadAll`, so the client it is given is the only place a bound can go. (src: backend/internal/domain/auth/idpfetch.go#cappedTransport) (src: backend/internal/domain/auth/idpfetch.go#cappedBody.Read) (src: backend/internal/domain/auth/idpfetch.go#responseTooLarge) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_TimeoutCapAndTheCallersClient) (test: backend/internal/domain/auth/saml_metadata_cap_test.go#TestNewSAMLMiddleware_MetadataOver4MiBIsRefused)
5. A SAML metadata document over 4 MiB is refused with an error saying "IdP metadata is larger than 4 MiB". An OIDC discovery document or key set over 1 MiB fails the load, at start-up, at either save, or at a sign-in's key fetch. (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (spec: DESIGN.md, section "Small items")
6. A start URL that is https is never redirected to anything but https, at any load. The redirect check refuses a hop whose scheme is not `https` with an error that names the host, says the URL redirects to a non-https address, and tells the administrator to change the saved URL to its final https address. It also stops after 10 redirects ("stopped after 10 redirects"). The refused hop is never requested. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_RedirectPolicy) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
7. A start URL that is not https (a stored legacy `http` URL) keeps the redirect policy of the client it was given (net/http's default when none is passed), so it may redirect to https. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (test: backend/internal/domain/auth/idpfetch_internal_test.go#TestIdPClient_RedirectPolicy)
8. The redirect rule covers the OIDC discovery document, the key set and the token exchange: a discovery URL that redirects to http fails the load and requests nothing over http; a `jwks_uri` that redirects to http fails the sign-in's token verification; a `token_endpoint` that redirects to http fails the exchange, so the authorisation code and the client secret are never sent in the clear. (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_DoesNotFollowAnHTTPSToHTTPRedirect) (test: backend/internal/server/sso_oidc_fetch_test.go#TestInitOIDC_DoesNotFollowAnHTTPSToHTTPRedirect)
9. The fetch is not address-guarded, and so does not use `internal/safehttp`: a self-hosted identity provider on a private network is a normal topology, and refusing private addresses would break working installs. The exposure is bounded by the timeout, the cap, the https rule, by who may set the URL (an administrator), and by never echoing a fetch error to the caller. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (spec: DESIGN.md, section "Other protections")

### https at save time

10. A metadata URL that a save sets must be `https`: `metadataURLRefusal` parses it and refuses any other scheme, none, or a URL that does not parse. An empty value is a clear and is not refused. The refusal comes before the lock, the merge, the key generation and any fetch. `PUT /api/v1/admin/saml` answers `400 invalid_url`; `PATCH /api/v1/admin/settings` answers `400 bad_request` with the message. (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS) (test: backend/internal/server/handler_admin_saml_https_test.go#TestPatchSettings_RefusesASAMLMetadataURLThatIsNotHTTPS)
11. An OIDC issuer that a save sets must be `https` with a non-empty host, **with no exception for `localhost` or a loopback address**. `oidcIssuerRefusal` refuses `http://127.0.0.1:9`, `http://localhost:9`, an upper-case `HTTP://` scheme, `ftp://`, no scheme and a scheme-relative `//host`. A blank issuer (switching OIDC off) and the issuer already stored are not judged. `PUT /api/v1/admin/oidc` and `PATCH /api/v1/admin/settings` both answer `400 invalid_url`, the PATCH with a message that names `oidc_issuer_url`. Nothing is fetched or stored. (src: backend/internal/server/handler_admin_sso_guard.go#oidcIssuerRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#codeInvalidURL) (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_RefusesAnIssuerThatIsNotHTTPS) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
12. A stored legacy `http` issuer keeps loading, with the endpoints its own document names, and a save that does not set the issuer is not refused over it. The same holds for a stored `http` metadata URL at start-up and when the sweep loads changed settings: only the hourly refresh of unchanged settings is https-only. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/server/server.go#samlLoad) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_AnHTTPIssuerKeepsLoadingWithItsHTTPEndpoints) (test: backend/internal/server/sso_oidc_fetch_test.go#TestSaveOIDCConfig_AStoredHTTPIssuerIsNotJudgedAgain)
13. An https issuer whose discovery document names an `authorization_endpoint`, a `token_endpoint` or a `jwks_uri` that is not https is refused when the provider is built, and the error names the field. The document decides where the code and the client secret go, so a cleartext endpoint is never accepted from an https issuer. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_RefusesEndpointsThatAreNotHTTPSOnAnHTTPSIssuer) (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_RefusesADiscoveryDocumentWithEndpointsThatAreNotHTTPS)
14. A save is never allowed to send an https URL on to an http address: a metadata URL or an issuer that redirects to http is refused and the http target is never requested. (test: backend/internal/server/handler_admin_saml_redirect_test.go#TestSaveSAMLConfig_AnHTTPSURLThatRedirectsToHTTPIsNotFollowed) (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_DoesNotFollowAnHTTPSToHTTPRedirect)

### A save must load

15. A SAML metadata URL that a save sets is fetched before anything is generated or stored, under the rules above (https only, no redirect to http, 15 seconds, 4 MiB) and with the metadata checks: it parses, and it has at least one signing certificate that parses. A URL that does not load is refused: `PUT /api/v1/admin/saml` answers `400 invalid_saml_metadata`, the settings PATCH `400 bad_request`. The message is fixed ("<field> could not be loaded as identity provider metadata, so nothing was saved. Check the URL and the server log. For an identity provider whose certificate comes from a private CA, paste the metadata XML instead."). The fetch error goes only to the server log. Nothing in the request is stored, no key pair is generated, and the running configuration is kept. A settings PATCH refuses the whole body. (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) (src: backend/internal/domain/auth/saml.go#LoadIdPMetadataURL) (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatCannotBeLoaded) (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestPatchSettings_RefusesASAMLMetadataURLThatCannotBeLoaded) (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestSaveSAMLConfig_ARefusedFirstSaveGeneratesNoPair)
16. A save that does not set the metadata URL is not judged by it. A stored URL that is down is a warning on that save ("could not be loaded"), not a refusal. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestSaveSAMLConfig_AStoredURLThatIsDownIsNotJudgedAgain)
17. The check and the build are two fetches. A URL that loads for the check and then fails the build (an identity provider behind a balancer with one bad node) is stored, the running configuration is kept, and the save answers `200` with a warning that the metadata could not be loaded; the next restart or hourly refresh retries. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
18. An OIDC configuration that a save leaves enabled must load. `PUT /api/v1/admin/oidc` builds the provider (discovery, the https endpoint rule) from the candidate configuration before anything is stored. A build that fails is `400 invalid_oidc_config` with the fixed message "issuer_url could not be loaded as an OpenID Connect provider, so nothing was saved. Check the issuer URL, that its discovery document names https endpoints, and the server log. For a provider whose certificate comes from a private CA, add that CA to the server's trust store (SSL_CERT_FILE)." Nothing is stored and the running provider is kept. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso_guard.go#oidcLoadRefusalMessage) (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_RefusesAnIssuerThatCannotBeLoaded) (test: backend/internal/server/sso_oidc_fetch_test.go#TestSaveOIDCConfig_RefusalBodiesAreFixed)
19. The same rule holds on the settings PATCH when the body touches `oidc_enabled`, the issuer, the client id or the client secret and the merged configuration is enabled: `400 invalid_oidc_config`, the whole body refused. Switching OIDC off needs no discovery. The PUT commits the very provider it built, so there is no second fetch; the PATCH builds once to check and once to reload, and a provider that answers the first and not the second is stored with a warning and the running provider kept. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_sso_guard.go#codeInvalidOIDCConfig) (test: backend/internal/server/sso_oidc_fetch_test.go#TestPatchSettings_RefusesAnOIDCSaveThatCannotBeLoaded) (test: backend/internal/server/handler_admin_settings_sso_reload_test.go#TestPatchSettings_OIDCReloadFailureWarnsAndKeepsTheLiveProvider)
20. No save route returns a fetch error to the caller. The error can carry the body of whatever the URL reached, and the text distinguishes a closed port from a listening one, so echoing it would make the form a port scanner. The error is logged and the answer is a fixed sentence. (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#oidcLoadRefusalMessage) (test: backend/internal/server/handler_admin_saml_spcert_test.go#TestSaveSAMLConfig_MetadataFailureIsNotEchoed) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_DiscoveryFailureIsNotEchoed)

### The retry sweeps

21. One goroutine in `main` ticks every hour and calls `RefreshSSO` first, before the other sweeps: SAML's refresh, then OIDC's retry. Each is bounded by its fetch timeout. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#Server.RefreshSSO)
22. SAML sweep (`RefreshSAML`). When nothing is loaded, or the stored settings differ from what the running middleware was built from, it loads the stored settings as a save would (the administrator's own choice, with no certificate or EntityID rule), so an identity provider that was down at boot comes back without a restart. A stored `http` URL still loads this way. There is no backoff: it tries every hour. Every load, start-up included, refuses an https URL that redirects to http. (src: backend/internal/server/server.go#Server.RefreshSAML) (test: backend/internal/server/handler_admin_saml_redirect_test.go#TestRefreshSAML_ARetryWithNothingLoadedRefusesARedirectToHTTP) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_AppliesSettingsSavedElsewhere)
23. SAML sweep, when the settings are the ones already running. Only an https URL is re-fetched; with an `http` URL the refresh does nothing and the warnings say so. Fresh metadata is applied only if its EntityID is the one in use and it adds no signing certificate (removal applies; any addition applies nothing and shows the new certificate's SHA-256 fingerprint and expiry until an administrator re-saves). Metadata with no usable signing certificate is not applied. A fetch that fails keeps the running configuration and is not a warning. Pasted XML has nothing to refetch. (src: backend/internal/server/server.go#Server.RefreshSAML) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNothingForAnHTTPURLAndSaysWhy) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_RefusesAChangedEntityID) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNotApplyACertificateAddedBesideTheOneInUse) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_KeepsTheLiveConfigurationWhenTheIdPIsDown)
24. OIDC sweep (`RefreshOIDC`). While OIDC is enabled and complete but the loaded provider is not the saved one (none, or built from other settings, as another replica's save leaves it), it loads the saved settings. A provider that is already loaded and built from the saved settings is not fetched again: its key set keeps itself fresh. A provider still loaded while the saved settings have OIDC off (or incomplete) is unloaded. A settings read that fails changes nothing. (src: backend/internal/server/server.go#Server.RefreshOIDC) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCSweep_LoadsAConfigThatIsNotLive) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_DoesNotRefetchALoadedProvider) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_LoadsSettingsThatAreNotTheLoadedOnes)
25. OIDC backoff. A failed sweep load counts a failure (the count stops at 8) and sets the number of sweeps to skip to `2^(failures-1) - 1`, never more than 7. The sweeps that try are therefore the first after the start-up failure, then the 2nd, 4th, 8th and 16th, and then every 8th: a provider that stays down is asked about once in eight hours, not every hour. Any commit of a provider (a save, a restart, a sweep that loads) resets the backoff, so the next outage is retried at once. (src: backend/internal/server/server.go#oidcRetryState) (src: backend/internal/server/server.go#Server.commitOIDCProvider) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_BacksOffWhileTheProviderStaysDown) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_ASuccessfulLoadForgetsTheBackoff)
26. `GET /api/v1/admin/oidc` reports `live` only when a provider is loaded and was built from the settings that are saved now; a saved issuer the running provider was not built from is not live. (src: backend/internal/server/server.go#Server.oidcLiveNow) (test: backend/internal/server/sso_oidc_decisions_test.go#TestGetOIDCConfig_LiveIsHonest)

### The SAML artifact binding

27. The artifact binding is neither supported nor advertised. The ACS (`POST /api/v1/auth/saml/acs`) caps its body at 256 KiB, parses the form, and refuses any request that carries `SAMLart`, in the query or the body, before the SAML library sees it. The library would resolve an artifact by calling the identity provider's artifact endpoint with `http.DefaultClient`, which has no timeout and no body cap, for whoever posts one. The refusal goes through the same `OnError` as every other ACS refusal, so it is logged once and answered like the rest: a `303` to `/login?error=saml_refused`, and the identity provider is never called. (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS) (src: backend/internal/server/handler_auth.go#errSAMLArtifact) (test: backend/internal/server/handler_saml_artifact_test.go#TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt)
28. A real signed `SAMLResponse` that rides along with an artifact is refused too, as is an artifact with an empty value: the artifact is checked first, and the refusal logs one line that says "artifact". (test: backend/internal/server/handler_saml_artifact_test.go#TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt)

### Codes and notices

29. The codes these rules produce are `invalid_url` (400: a metadata URL or issuer that is not https, on the PUT doors; the OIDC PATCH carries it too), `invalid_saml_metadata` (400: a metadata URL that does not load, or pasted XML that does not parse, on `PUT /admin/saml`), `invalid_oidc_config` (400: an enabled OIDC configuration that does not load) and `bad_request` (400: the same SAML refusals on the settings PATCH). `saml_metadata_too_large` and `saml_metadata_conflict` are the pasted-XML codes. (src: backend/internal/server/handler_admin_sso_guard.go#codeInvalidURL) (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal)
30. `GET /api/v1/admin/security-warnings` carries `oidc_issuer_http: {problem: "http_url"}` while OIDC is enabled and the stored issuer is not https. It reads the stored issuer, so the notice shows the moment the issuer is saved and clears the moment it is fixed. (src: backend/internal/server/handler_admin_sso.go#Server.oidcIssuerWarning) (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_AStoredHTTPIssuerIsKeptWithAWarning)
31. The same route carries `saml_metadata_refresh` with a `problem`: `http_url` (the stored metadata URL is not https and no XML is stored: the refresh never fetches it; this one is read from the stored URL, so it shows when saved and clears when fixed), `entity_id_changed`, `metadata_invalid` and `new_certificate` (with each new certificate's SHA-256 and expiry). The last three are set by the sweep and cleared by the next commit of a configuration. (src: backend/internal/server/server.go#Server.samlMetadataRefreshWarning) (src: backend/internal/server/server.go#samlRefreshState) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNothingForAnHTTPURLAndSaysWhy)
32. The administrators' warnings bar (`InsecureConfigBanner`) turns those into notices: "The OIDC issuer URL is not https" (severity config, id `oidc-issuer-http`); "SAML metadata is not refreshed automatically" (`http_url`, config); "The SAML identity provider entity ID changed", "The SAML metadata could not be used" and "The identity provider published a new signing certificate" (failure, one id per problem, `saml-metadata-refresh:<problem>`). The text for each says what to change under System, Authentication. (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner) (test: frontend/src/components/InsecureConfigBanner.oidc.test.tsx#"names an issuer that is not https and what to do") (test: frontend/src/components/InsecureConfigBanner.saml-cert.test.tsx#"tells an administrator an http metadata URL is never refreshed") (test: frontend/src/components/InsecureConfigBanner.saml-cert.test.tsx#"shows the new certificate fingerprint and expiry and says to re-save to trust it")

## Edge cases

1. A metadata URL `https://idp.test/%zz` (does not parse), `file:///etc/passwd`, `gopher://`, `ftp://`, an upper-case `HTTP://`, a bare host and a scheme-relative `//host/m` are each `400 invalid_url` on the SAML save, and nothing is fetched. (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS)
2. A refused http metadata URL generates no SP certificate. (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_ANonHTTPSURLGeneratesNoCertificate)
3. A `localhost` or `127.0.0.1` issuer over http is `400 invalid_url`. (test: backend/internal/server/sso_oidc_decisions_test.go#TestSaveOIDCConfig_RefusesAnIssuerThatIsNotHTTPS)
4. An identity provider that is down at boot leaves OIDC off. The sweep tries on sweeps 1, 2, 4, 8 and 16, and loads when the provider returns. (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_BacksOffWhileTheProviderStaysDown)
5. A save that works starts the OIDC sweep's backoff over: the first sweep after a later outage tries at once. (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_ASuccessfulLoadForgetsTheBackoff)
6. An https issuer whose discovery document is served through a redirect to http fails with "redirects to http" and the plain server sees no request. (test: backend/internal/domain/auth/oidc_fetch_test.go#TestNewOIDCProvider_DoesNotFollowAnHTTPSToHTTPRedirect)
7. Metadata with no signing certificate, or one that does not parse, is refused at a save (`400 invalid_saml_metadata`) and at start-up (not loaded) and is not applied by the sweep (`metadata_invalid`). (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestSaveSAMLConfig_AURLWithNoSigningCertificateIsRefusedAndTheLiveConfigKept) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestInitSAML_AURLWithNoSigningCertificateIsNotLoaded) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNotApplyMetadataWithNoSigningCertificate)
8. A metadata URL that answers HTTP 500 is an error. (test: backend/internal/domain/auth/saml_metadata_url_test.go#TestLoadIdPMetadataURL)
9. A POST to the ACS with `SAMLart` set, in the query or the body, never reaches the identity provider's artifact endpoint. (test: backend/internal/server/handler_saml_artifact_test.go#TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt)

## Flows

```mermaid
sequenceDiagram
    participant A as Administrator
    participant S as Server (save handler)
    participant C as idpClient
    participant I as Identity provider
    A->>S: PUT /admin/oidc or /admin/saml
    S->>S: https rule on the URL set (400 invalid_url)
    S->>C: build client (roots, 15 s, cap, https start)
    C->>I: GET discovery or metadata
    I-->>C: body (capped) or redirect (https only)
    C-->>S: document or error
    alt does not load
        S-->>A: 400 invalid_oidc_config or invalid_saml_metadata, fixed message, nothing stored
    else loads
        S->>S: store settings, commit the provider already built
        S-->>A: 204 or 200 with a warning
    end
```

Caption: a save checks the scheme, fetches through the one client, and is refused with a fixed message when the document does not load. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/domain/auth/idpfetch.go#idpClient)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| PUT | `/api/v1/admin/oidc` | saveOIDCConfig | Administrator; the route policy is in [[route-map]]. (src: docs/api/openapi.yaml#saveOIDCConfig) |
| PUT | `/api/v1/admin/saml` | saveSAMLConfig | Administrator; the route policy is in [[route-map]]. (src: docs/api/openapi.yaml#saveSAMLConfig) |
| PATCH | `/api/v1/admin/settings` | updateSettings | Administrator; this note covers only the `saml_*` and `oidc_*` keys. (src: docs/api/openapi.yaml#updateSettings) |
| GET | `/api/v1/admin/security-warnings` | getSecurityWarnings | Administrator; the route policy is in [[route-map]]. (src: docs/api/openapi.yaml#getSecurityWarnings) |
| POST | `/api/v1/auth/saml/acs` | samlAcs | Public (the identity provider's browser post); refuses `SAMLart`. (src: docs/api/openapi.yaml#samlAcs) |

The routes are described in full in [[saml]], [[oidc]] and [[route-map]].

### MCP tools

Not applicable: no MCP tool configures single sign-on.

### UI

The Authentication settings (System, Authentication) hold the SAML and OIDC forms, on their own SAML and OIDC tabs; the warnings bar is `frontend/src/components/InsecureConfigBanner.tsx`. See [[fe-components]].

## Configuration

- Settings: `saml_metadata_url`, `saml_metadata_xml`, `oidc_issuer_url` ([[settings-keys#saml_metadata_url]], [[settings-keys#oidc_issuer_url]]).
- Environment: `SSL_CERT_FILE` is the standard way to add a private certificate authority to the process's trust store; the refusal message names it. No variable of the application changes a timeout or a cap: they are constants.

## Events and audit

No event. The audit entries of the save itself (settings changes, `saml_cert_generated`) are in [[saml]] and [[oidc]]. A refused save writes nothing, and a refusal is logged at WARN with the fetch error (server log only).

## Security notes

- A cleartext fetch of what decides who may sign in is refused at every point the code controls: at a save (https rule), at the hourly refresh (https only), at each redirect (no hop to http) and at an endpoint a discovery document names. A stored legacy `http` URL is the one exception, and it is shown as a warning until it is fixed. (src: backend/internal/domain/auth/idpfetch.go#idpClient) (src: backend/internal/server/handler_admin_sso_guard.go#oidcIssuerRefusal)
- The fetch can be made to reach a private or loopback address by an administrator, by design, so the exposure is limited to someone who may change the single sign-on settings. The timeout, the cap and the fixed answers limit what it can be used for. See the accepted-risk reading in [[ssrf-and-outbound]]. (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata)
- The refreshed metadata can change what the server trusts, so the unattended refresh is restricted (rule 23); an administrator's own save is not.
- The artifact binding is refused so that no unauthenticated request can make the server call out without a bound (rule 27).

### What is not bounded

- The SAML library's artifact resolution (`ServiceProvider.HTTPClient`, falling back to `http.DefaultClient`) has no timeout and no body cap, and its path through the library is the only code in the application that makes an IdP request outside `idpClient`. The application never sets the library's `HTTPClient`, so if a request reached it, the call would be unbounded. It is not reachable: the ACS is the only entry and it refuses `SAMLart` first (rule 27). (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS)
- The address of every IdP fetch is unrestricted (rule 9).
- The token response is capped by the client at 1 MiB and, independently, by `golang.org/x/oauth2`. No test in this repository sends an over-cap token response. (src: backend/internal/domain/auth/oidc.go#oidcMaxResponseBytes)
- The cap is checked as the body is read, not from `Content-Length`: a server may send headers and part of a body before the read fails. (src: backend/internal/domain/auth/idpfetch.go#cappedBody.Read)

## Tests that pin it

- `backend/internal/domain/auth/idpfetch_internal_test.go`: `TestIdPClient_RedirectPolicy` (https to http refused, https to https allowed, a loop stops at 10, a stored http URL keeps the default) and `TestIdPClient_TimeoutCapAndTheCallersClient` (timeout rules, the caller's client unchanged, TLS roots, a body over the cap fails and names it).
- `backend/internal/domain/auth/oidc_fetch_test.go`: the client the provider is given, https issuers and https endpoints, a legacy http issuer, and the redirect rule for discovery, the key set and the token exchange.
- `backend/internal/domain/auth/saml_metadata_cap_test.go` and `saml_metadata_url_test.go`: the 4 MiB cap, the signing-certificate check, a 500, and the redirect rule for metadata.
- `backend/internal/server/handler_admin_saml_https_test.go`, `handler_admin_saml_load_refusal_test.go`, `handler_admin_saml_redirect_test.go`: the https rule, save-must-load and the redirect rule for SAML.
- `backend/internal/server/sso_oidc_decisions_test.go`, `sso_oidc_fetch_test.go`, `handler_admin_sso_guard_test.go`: the issuer rules, save-must-load, the sweep and its backoff, and the fixed refusal bodies for OIDC.
- `backend/internal/server/handler_saml_refresh_rules_test.go`: the SAML sweep's rules.
- `backend/internal/server/handler_saml_artifact_test.go`: the artifact refusal.
- `frontend/src/components/InsecureConfigBanner.oidc.test.tsx` and `InsecureConfigBanner.saml-cert.test.tsx`: the notices.

## Rebuild checklist

- [ ] C1 tables: n/a, settings only ([[settings-keys]])
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: n/a
- [ ] C4 settings keys listed; no environment variable of the application
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit: none written by a refused save
- [ ] C7 UI: the warnings bar notices named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0027-outbound-address-checks]]
- [ ] C10 open questions flagged
- [ ] C11 facts stated here: the constants, the redirect rule, the https rule, the codes, the backoff series
- [ ] Feature-specific: one client for all four documents; 15 s; 4 MiB and 1 MiB caps; no https-to-http redirect; no loopback exception on the issuer; a save that does not load is refused with a fixed message; the OIDC sweep tries on sweeps 1, 2, 4, 8, 16 and every 8th; `SAMLart` is refused at the ACS

## Open questions

> [!question] DESIGN.md says (section "SAML (Optional, Off by Default)") that a metadata URL a save sets "must also load" and that both the PUT and the PATCH refuse one that does not; the code does, and the tests pin it. DESIGN.md does not say that a stored legacy `http` metadata URL is still loaded at start-up and by the sweep's reload of changed settings (only the refresh of unchanged settings is https-only); the code does that (`HTTPSOnly` is true only for `samlLoadRefreshed`). Whether that is intended is the owner's to say. (src: backend/internal/server/server.go#samlLoad) (src: backend/internal/server/server.go#Server.buildSAMLMiddleware)

> [!question] No test sends an OIDC token response larger than the cap, so the 1 MiB cap on the token exchange is pinned only through the shared `idpClient` cap test, not through `Exchange`. (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange)
