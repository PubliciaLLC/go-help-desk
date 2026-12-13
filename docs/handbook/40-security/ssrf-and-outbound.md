---
title: SSRF and outbound requests
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/safehttp/**
  - backend/internal/server/notify/webhook.go
  - backend/internal/reputation/client.go
  - backend/internal/domain/auth/saml.go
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
it is dialled. This note lists every outbound client found in the backend, states
which are address-guarded and which are not and why, and gives the guard's exact
rules.

**Spec:** `DESIGN.md`, sections "Other protections" (webhook targets are
address-checked; IdP URLs are not) and "Small items" (the SAML metadata cap). This
note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on
conflict.

## Scope

In: the `safehttp` package (the guard), its use for webhooks, and the bounds on every
other outbound client.

Out: webhook delivery, signing, retries and payloads ([[webhooks]],
[[events-and-outbox]]); reputation providers ([[attachment-reputation]]); scanning
([[attachment-scanning]]); SAML and OIDC sign-in ([[saml]], [[oidc]]); the update check
([[update-check]]); mail ([[notifications-and-email]]); secrets used on these
connections ([[secrets-and-crypto]]).

## Concepts

- [[glossary#SSRF guard]]: the dialer in `safehttp` that refuses internal addresses.
- [[glossary#Webhook]]: an operator-configured URL that receives ticket events.
- Internal address: one the guard refuses (rule 3).

## Data

| Table | Role here | Data note |
|---|---|---|
| `webhook_configs` | the target URL, checked on save | [[data-notifications#webhook_configs]] |
| `webhook_deliveries` | the stored error class of a failed delivery | [[data-notifications#webhook_deliveries]] |
| `settings` | `saml_metadata_url`, `oidc_issuer_url`, `attachment_scan_address` | [[settings-keys]] |

## Rules

### The guard

1. `safehttp.Client(timeout)` returns an `http.Client` whose dialer resolves the host,
   checks every address it resolved to, refuses the connection if any one is
   internal, errors when the name resolved to no address, and otherwise dials the first
   resolved address by IP, so the name is not resolved a second time. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_DialsTheVettedAddressNotTheName) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_AnEmptyAnswerIsAnError)
2. The client follows no redirect (a `3xx` is returned as the response), uses no proxy
   (so `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` are ignored), dials with a 10-second
   timeout, and applies its timeout to the whole request, the TLS handshake and the
   wait for response headers. (src: backend/internal/safehttp/safehttp.go#newClient) (src: backend/internal/safehttp/safehttp.go#newGuard) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_IgnoresProxyEnvironment)
3. An address is internal, in this order of checks, when it is loopback, private
   (RFC 1918 or IPv6 unique-local), link-local unicast or multicast (which covers
   `169.254.169.254`), unspecified, inside one of 17 extra ranges (`100.64.0.0/10`,
   `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `64:ff9b::/96`, `0.0.0.0/8`,
   `2002::/16`, `2001::/32`, `64:ff9b:1::/48`, `::/96`, `fec0::/10`, `100::/64`,
   `2001:db8::/32`, `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`,
   `192.88.99.0/24`), or multicast or interface-local multicast; an IPv4-mapped IPv6
   address is unwrapped and checked as IPv4. The 17 are counted from
   `extraInternalRanges`. (src: backend/internal/safehttp/safehttp.go#checkIP) (src: backend/internal/safehttp/safehttp.go#extraInternalRanges) (spec: DESIGN.md, section "Other protections") (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges)
4. Every refusal wraps `ErrBlockedAddress` ("refusing to connect"), so a caller can
   tell it from a network failure. (src: backend/internal/safehttp/safehttp.go#ErrBlockedAddress) (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusalsWrapErrBlockedAddress)
5. `ValidateURL` is a save-time convenience, not the boundary: it refuses a URL that
   does not parse, a scheme other than `http` or `https`, no host, a name that does not
   resolve within 10 seconds, or any resolved address that is internal. Unlike the dialer,
   it accepts a name that resolves to no address. (src: backend/internal/safehttp/safehttp.go#ValidateURL) (src: backend/internal/safehttp/safehttp.go#ValidateURLContext) (test: backend/internal/safehttp/safehttp_test.go#TestValidateURL) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestValidateURL_RefusesLiteralSpellings)
6. Outbound ports are not restricted by the guard or by `ValidateURL`. (src: backend/internal/safehttp/safehttp.go#ValidateURLContext) (spec: DESIGN.md, section "Other protections")

### Webhooks: the guarded caller

7. The webhook dispatcher sends every delivery through `safehttp.Client` with a
   10-second timeout. It is the only caller of `safehttp.Client` in non-test code.
   (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_RefusesALoopbackServer)
8. `POST /admin/webhooks`, and `PATCH /admin/webhooks/{id}` when the body sends `url`,
   call `ValidateURL` and answer `400 invalid_url` with its error text. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook)
9. A failed delivery stores one error class: `http_status` when a non-2xx answer came
   back (a redirect included); otherwise, from the error, in this order,
   `blocked_address` (the guard refused), `timeout`, `dns`, `tls`, `connection`, or
   `other`. A blocked address is never retried.
   (src: backend/internal/server/notify/webhook.go#classifyDeliveryError) (src: backend/internal/server/notify/webhook.go#shouldRetry) (test: backend/internal/server/notify/webhook_test.go#TestClassifyDeliveryError) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried) (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_RedirectIsRecordedWithItsRealCodeAndNotFollowed)

### Outbound clients that are not address-guarded

10. The SAML metadata fetch is not address-guarded, by decision: a self-hosted
    identity provider on a private network is normal. It is bounded by a 15-second
    timeout and a 4 MiB body cap, and the save handler tells the administrator only
    that the metadata could not be loaded, not the fetch error. (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) The same rule is pinned for SAML by `TestSaveSAMLConfig_MetadataFailureIsNotEchoed` in `handler_admin_saml_spcert_test.go`. (src: backend/internal/domain/auth/saml.go#maxMetadataBytes) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (spec: DESIGN.md, section "Other protections") (spec: DESIGN.md, section "Small items")
11. A load that an administrator chose fetches the URL as given. A save refuses a URL that
    is not `https` (`metadataURLRefusal`, answered `400 invalid_url`; see [[saml]]), before anything is fetched; the settings PATCH refuses the same URL with `400 bad_request` (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning). On every load (a
    save, the `PATCH /admin/settings` reload, the hourly refresh and start-up), an `https` URL
    refuses a redirect away from `https` or past 10 redirects, so an `https` URL that redirects to
    `http` is not loaded and SAML stays off until the redirect stops or an administrator fixes the URL (the upgrade note
    says so). An `http` URL saved by an earlier version is still fetched at start-up and at the
    reloads, following redirects with Go's default policy, and the `http_url` warning asks for `https`. The loads are the save (`PUT /admin/saml`,
    `handleSaveSAMLConfig`), the `PATCH /admin/settings` door (`reloadSSOAfterSettings`),
    start-up (`InitSAML`), and the hourly `RefreshSAML` when nothing is loaded yet or the
    stored settings differ from the ones the running middleware was built from. The unattended
    re-read of unchanged settings (the other branch of `RefreshSAML`) also refuses an
    `http` URL without fetching it. (src: backend/internal/domain/auth/saml.go#SAMLConfig.HTTPSOnly) (src: backend/internal/server/server.go#Server.RefreshSAML) (src: backend/internal/server/server.go#Server.reloadSAMLLocked)
12. OIDC discovery, the key set fetch and the token exchange are not address-guarded,
    for the same reason, and each is bounded by 15 seconds. Discovery and the key set read at most 1 MiB; the token exchange's response is read by `golang.org/x/oauth2`, which stops at 1 MiB. The save routes tell the administrator only that the provider could not be reached, not the error. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#oidcFetchTimeout)
13. Reputation lookups go only to each provider's fixed `https` base URL (VirusTotal,
    MetaDefender, PolySwarm, CIRCL hashlookup); the override `WithBaseURL` is for tests
    and no production caller passes it. The client has a 15-second timeout, follows no
    redirect (so a provider's key header cannot be carried to another host), sends the
    key in a header, never the URL (CIRCL has no key and sends no credential header), and
    reads at most 1 MiB. (src: backend/internal/reputation/client.go#newClient) (src: backend/internal/reputation/client.go#WithBaseURL) (src: backend/internal/reputation/client.go#maxBody)
14. The update check, when an administrator turns it on, calls one fixed GitHub URL
    with a 10-second timeout and reads at most 1 MiB. It follows redirects with Go's
    default policy. (The OIDC and SAML clients also follow redirects; only the webhook and
    reputation clients refuse them.) (src: backend/internal/updatecheck/updatecheck.go#ReleasesURL) (src: backend/internal/updatecheck/updatecheck.go#DefaultTimeout)
15. The virus scanner is dialled at `unix://<path>` or `tcp://<host>:<port>` from the
    `attachment_scan_address` setting, or `CLAMAV_ADDR` when the setting is empty; the
    save checks only the address's shape (`400 invalid_scanner_address`), not where it
    points. The setting is a step-up key. The dialer treats any address that does not start
    `unix://` as TCP, which matters for a `CLAMAV_ADDR` that the save-time shape check
    never saw. (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/server/handler_admin_settings.go#validScannerAddr) (src: backend/internal/antivirus/antivirus.go#Scanner.dial)
    The reply is read up to clamd's NUL terminator. A reply cut off before the terminator,
    or a read that fails after some of it arrived, is `Unavailable` and never `Clean`, and
    a ping is alive only on a terminated `PONG`; the attachment policy decides what
    `Unavailable` means for the upload. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (src: backend/internal/antivirus/antivirus.go#Scanner.Ping) (test: backend/internal/antivirus/antivirus_test.go#TestScan_AnUnterminatedReplyIsNotAVerdict) (test: backend/internal/antivirus/antivirus_test.go#TestScan_ACancelAfterAPartialReplyIsUnavailable) (test: backend/internal/antivirus/antivirus_test.go#TestPing_AnUnterminatedPongIsNotAlive)
16. Mail goes to `SMTP_HOST:SMTP_PORT` from the environment. A password is never sent
    without TLS (implicit TLS on port 465, STARTTLS elsewhere, failing when STARTTLS is
    not offered); with no password and no user name, plain SMTP is allowed only when the
    connection reached a loopback, RFC 1918 or IPv6 unique-local address (the address the
    connection actually reached, not the configured name). A user name with no password is
    refused without TLS like a password. The whole delivery is bounded by 20 seconds
    (`smtpTimeout`), and TLS is at least 1.2. (src: backend/internal/server/notify/email.go#smtpTimeout) (src: backend/internal/server/notify/email.go#sendMail) (src: backend/internal/server/notify/email.go#isPrivateIP)

> [!question] The package comment at the top of `safehttp.go` says "Webhook targets, SAML
> metadata URLs and the OIDC issuer are all fetched by the server from a URL someone typed
> into an admin form. Without a guard that is a request forgery primitive". The only caller
> of `safehttp.Client` is the webhook dispatcher (rule 7); the SAML and OIDC fetches are not
> address-guarded (rules 10 and 12). (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher)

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
    else none resolved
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

`POST /api/v1/admin/webhooks` and `PATCH /api/v1/admin/webhooks/{id}` (rule 8); the
SAML and OIDC configuration routes; `PATCH /api/v1/admin/settings` for the scanner
address. Capability cells are in [[route-map]].

### MCP tools

Not applicable: no MCP tool makes an outbound request.

### UI

The Webhooks page shows `invalid_url` from the save; see [[webhooks]].

## Configuration

- Settings: `saml_metadata_url`, `oidc_issuer_url`, `attachment_scan_address` (step-up),
  the reputation provider keys and switches, the update check switch. See
  [[settings-keys#saml_metadata_url]], [[settings-keys#oidc_issuer_url]],
  [[settings-keys#attachment_scan_address]].
- Environment: `CLAMAV_ADDR`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`.
  See [[env-vars]]. No variable turns the guard off.

## Events and audit

Not applicable here: webhook delivery results are recorded by the webhook feature
([[webhooks]]).

## Security notes

- The guard lives in the dialer, not in URL parsing, so a name that resolves to an
  internal address and DNS rebinding are caught at connection time. A redirect is never
  followed by the guarded client, so a redirect to an internal address is not reached; it
  would be vetted like any dial if redirects were ever turned on. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial)
- The list cannot be complete: an operator's own NAT64 prefix or an ISATAP address
  looks public. Accepted by DESIGN.md. (spec: DESIGN.md, section "Other protections")
- The stored error class tells the administrator who configured a hook whether a host
  and port answered; accepted, because only an administrator can configure a hook.
- The unguarded clients are reachable only through administrator settings (most of
  them step-up keys) or the environment; see [[settings-keys]].
- Decision record: [[adr-0027-outbound-address-checks]].

## Tests that pin it

- `backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses`: the internal addresses (DB-free).
- `backend/internal/safehttp/safehttp_ranges_test.go#TestCheckIP_RefusesTheC15Ranges`: the 1.3.0 ranges (DB-free).
- `backend/internal/safehttp/safehttp_ranges_test.go#TestClient_RefusesALoopbackServer`: end to end, no connection (DB-free).
- `backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried`: one attempt, no retry.

## Rebuild checklist

- [ ] C1 tables listed
- [ ] C2 the webhook routes named; cells in [[route-map]]
- [ ] C3 n/a: no MCP outbound request
- [ ] C4 settings and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: delivery results belong to [[webhooks]]
- [ ] C7 Webhooks page named by note
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0027-outbound-address-checks]] linked
- [ ] C10 open questions flagged
- [ ] C11 the refused ranges, the client settings and every outbound client's bounds are stated here
- [ ] A rebuild answers: a hook at `http://127.0.0.1` is refused on save and at delivery; a redirect is not followed; a hook whose name resolves to `10.0.0.5` never connects; SAML metadata on a private address still loads

## Open questions

None beyond the callout under the package comment.
