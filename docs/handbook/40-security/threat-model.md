---
title: Threat model
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/server.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/server/origin_guard.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/doors.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/middleware/**
  - backend/internal/domain/viewer/**
  - backend/internal/domain/capability/**
  - backend/internal/safehttp/**
  - backend/internal/mcp/untrusted.go
  - backend/internal/domain/catalogue/**
  - backend/internal/domain/ticket/actor.go
  - backend/internal/database/auditstore/**
design_sections:
  - Other protections
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - One request policy
  - "Routes: one table of who may call what"
  - MCP Interface
  - Threats and what answers each
  - "One rule per question: the viewer layer (1.3.0)"
  - MCP hardening (1.3.0)
  - Restricted sessions and own factor changes
  - The capability table and the parity matrix (1.3.0)
  - Attachment scanning
migrations: []
openapi_tags: []
aliases: [threats, security model, STRIDE]
---
# Threat model

This note names what Go Help Desk protects, from whom, across which boundaries, and which
single piece of code holds each boundary. It is the spine of the security chapter: every
control below is described in full in its own note, and every boundary in the diagram has a
note that defends it. A rebuilder who keeps the controls in the places named here, in the
order named here, keeps the security model.

The rule behind the whole model is the owner's, stated for 1.3.0: **a key, a client, a script
or an MCP call never sees or does more than the person it acts for could in their own browser
session, and every surface gets the answer from one place.** A scope may narrow a credential
below its owner; nothing widens it. (doc: docs/upgrade-notes-1.3.0.md, section "API hardening: the address check, fresh proof, and what keys can no longer do (read this one first)") (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

**Spec:** `DESIGN.md`, sections "Other protections", "API hardening (1.3.0): request policy and
credential lifecycle", "MCP hardening (1.3.0)", "Threats and what answers each" and "One rule per
question: the viewer layer (1.3.0)". This note maps the spec to the code and states what a
rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: assets, actors, trust boundaries, entry points, the controls and where each is enforced,
abuse cases with the tests that pin them, a STRIDE summary, and what is out of scope.

Out, and where it lives: each way in ([[authn-overview]]); the request policy in detail
([[request-policy]]); fresh proof ([[fresh-proof-reauth]]); credential lifecycle
([[credential-lifecycle]]); headers and CSP ([[headers-and-csp]]); content and XSS
([[xss-and-content]]); outbound requests ([[ssrf-and-outbound]]); secrets and hashing
([[secrets-and-crypto]]); risks taken on purpose ([[accepted-risks]]).

## Concepts

- **Viewer**: who is asking, built once per request. [[glossary#Viewer]].
- **Persona** and **cell**: the capability table's column and answer. [[glossary#Persona]], [[glossary#Cell]].
- **Machine credential**: API key, OAuth client token or connection token. [[glossary#Machine credential]].
- **Fresh proof**: a proof of identity from the last 15 minutes. [[glossary#Fresh proof]].
- **Security epoch**: [[glossary#Security epoch]].
- **SSRF guard**: [[glossary#SSRF guard]].
- **`DenyMachineCredentials`**: [[glossary#DenyMachineCredentials]].
- **Provenance**: the door and credential stamped on every audit entry. [[glossary#Provenance]].

## Data

| Table | Why it is an asset | Data note |
|---|---|---|
| `tickets`, `ticket_replies`, `attachments` | customer data, internal notes, uploaded files | [[data-tickets]], [[data-attachments]] |
| `users`, `sessions`, `webauthn_credentials` | identities, password hashes, TOTP secrets, live sessions | [[data-identity-and-sessions]] |
| `api_keys`, `oauth_clients`, `oauth_tokens`, `oauth_grants` | credential hashes and grants | [[data-credentials]], [[data-mcp-connections]] |
| `guest_access_tokens`, `password_reset_tokens`, `pending_registrations` | link hashes | [[data-identity-and-sessions]], [[data-instance-and-misc]] |
| `settings`, `instance_secrets` | configuration that decides who may sign in; the JWT key | [[data-instance-and-misc]] |
| `audit_log` | the record of who did what, through which door | [[data-audit]] |
| `webhook_configs` | outbound targets and their signing secrets | [[data-notifications]] |

## Assets

| Asset | What harm looks like |
|---|---|
| Ticket content and internal notes | A requester, guest or script reads another person's ticket, or reads staff-only notes. |
| Attachments | An uploaded file runs script on the help desk origin, or malware is stored and served. |
| Accounts and their ways in | Takeover: a password, factor, passkey or email address changed by someone other than the owner. |
| Bearer credentials | A leaked key, token or link acts for longer or wider than its owner could. |
| Administrator authority | Anyone else gains a setting, a user write, or an identity-provider change. |
| Instance configuration | A setting that decides who may authenticate, who sees what, or what is kept is changed without a person present. |
| The audit trail | An entry is missing, wrong about its door, or shows data it should not. |
| The internal network | The server is made to reach an internal address. |
| Availability | Lockout of the owner (MFA budget, last administrator), resource exhaustion by uploads, bodies or registrations. |

## Actors

| Actor | How it reaches the server | Trusted with |
|---|---|---|
| Anonymous internet | public routes, `/oauth/*`, `/.well-known/*` | nothing |
| Guest | `Authorization: Guest <token>` on `/api/v1/guest/*` | one ticket, guest subset, while guest submission is on |
| Requester (`user` role) | session, OAuth client with a `user` service user, connection token | their own tickets, allowed keys only |
| Staff | session, API key, connection token | tickets in scope (all while scope enforcement is off) |
| Administrator | session, API key, connection token | everything; user writes, settings and identity providers only in a session |
| API key | `Authorization: ApiKey …` | its owner's current role, narrowed by its scopes; never session-only routes |
| OAuth client | `Authorization: Bearer <jwt>` | its service user's role (`staff` or `user`), narrowed by its scopes |
| MCP connection | `Authorization: Bearer ghd_at_…` on `/mcp` only | the approving person's current role, `tickets:*` scopes only |
| Service user | never authenticates itself; it is the identity an OAuth client acts as | what its role allows |
| Operator | the host shell, environment variables, the database, the reverse proxy | everything; the console commands are audited with door `cli` |
| Sibling origin on the same site | a page on another subdomain or port whose requests carry the `SameSite=Lax` cookie | nothing |
| Identity provider | SAML assertions and OIDC tokens | the subject and attributes it asserts, as configured by an administrator |
| Webhook receiver, mail server, ClamAV, reputation API | outbound only | nothing inbound |

(spec: DESIGN.md, section "Authentication Methods") (spec: DESIGN.md, section "Credential Scopes")

## Trust boundaries

```mermaid
flowchart LR
    subgraph Z1[Untrusted: browsers and the internet]
        BR[Browser on BASE_URL]
        SIB[Sibling origin, same site]
        SC[Script, SDK, curl]
        AI[AI assistant]
        GU[Guest]
        IDPP[Identity provider form POST]
    end
    subgraph Z2[Help desk process]
        OG[Origin guard]
        OR[OAuth router: /.well-known/*, /oauth/*]
        SPAH[Single-page app: embedded files and the page shell]
        AU[Authenticators]
        CG[Cleanup gate: restricted sessions]
        RG[Route groups: role, MFA, scope, session-only, step-up]
        VW[Viewer and capability table]
        DM[Domain doors and rules]
    end
    subgraph Z3[Data]
        PG[(Postgres)]
        FS[(Attachment directory)]
    end
    subgraph Z4[Outbound]
        WH[Webhook receivers]
        IDP[Identity providers]
        SMTP[Mail server]
        AV[ClamAV]
        REP[Reputation APIs]
    end
    OP[Operator: host shell, env, DB]
    BR --> OG
    SIB --> OG
    SC --> OG
    AI --> OG
    GU --> OG
    IDPP -->|POST saml/acs only| OG
    OG --> AU --> CG --> RG --> VW --> DM
    BR --> OR
    AI --> OR
    SC --> OR
    BR --> SPAH
    SPAH --> PG
    OR --> DM
    DM --> PG
    DM --> FS
    DM -->|safehttp| WH
    DM --> IDP
    DM --> SMTP
    DM --> AV
    DM --> REP
    OP --> Z2
    OP --> Z3
```

Trust zones and the path every request takes through the process. A request to `/api/`, to
`/health` or to an MCP route crosses the origin guard before authentication, except the identity
provider's `POST /api/v1/auth/saml/acs`. The OAuth router and the single-page app sit outside the
guard by design: they read no cookie. Each outbound arrow is a request the server makes. Drawn from
the root mux and the two middleware chains. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/origin_guard.go#originGuard.refuses) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler)

| Boundary | Crossed by | Defended in |
|---|---|---|
| Browser origin to API | every `/api/` request (and `/health`) except `POST /api/v1/auth/saml/acs`, and every `/mcp` request; the OAuth router and the single-page app are outside it | [[request-policy]], [[headers-and-csp]] |
| Unauthenticated to authenticated | the authenticators | [[authn-overview]], [[sessions-and-jwt]] |
| Half-signed-in to signed-in | `RequireMFA`, `RequirePasswordCurrent` | [[mfa-totp]], [[passkeys]] |
| Restricted to signed-in | `CleanupOnlyGate` and its allow-list; the session store recomputes the restriction on every load | [[authn-overview]], [[credential-lifecycle]] |
| Person to machine credential | scopes, `DenyMachineCredentials`, fresh proof | [[auth-methods-and-scopes]], [[fresh-proof-reauth]], [[credential-lifecycle]] |
| Caller to ticket | `requireTicketAccess`, viewer functions, doors | [[viewer-layer]], [[requester-view-and-visibility]] |
| Persona to capability | `capability.Require` | [[capability-table]], [[parity-matrix]] |
| REST to MCP | the same viewer, doors and table; untrusted-text envelope | [[mcp-server]], [[mcp-connections]] |
| Upload to stored file to download | type allow-list, scanner, download-only response | [[attachment-scanning]], [[attachment-download-only]], [[xss-and-content]] |
| Server to outside network | `safehttp` for webhooks; administrator-only IdP URLs | [[ssrf-and-outbound]] |
| Operator to application | environment, console commands | [[secrets-and-crypto]], [[cli-subcommands]] |

## Entry points

| Entry point | Paths | Authenticated by | Note |
|---|---|---|---|
| REST API | `/api/v1/*` | session, API key, OAuth client JWT | [[route-map]] |
| Public REST | `/health`, `/api/v1/site`, `/logo`, `/branding/*`, `/setup*`, `/auth/*`, guest submit and resend, guest form fields (`GET /api/v1/guest/fields`); the guest routes answer 404 while guest submission is off | none | [[route-map]] |
| Guest REST | `/api/v1/guest/ticket`, `/replies`, `/follow-up`, `/attachments` | guest link | [[guest-access]] |
| MCP | `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` | session, API key, OAuth client JWT, connection token | [[mcp-server]] |
| OAuth authorization server | `/.well-known/*`, `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke` | none (read no cookie) | [[oauth-and-well-known]] |
| Consent | `/api/v1/connect/*`, page `/connect` | binding cookie plus a session to approve | [[mcp-connections]] |
| SSO callbacks | `/api/v1/auth/oidc/callback`, `/api/v1/auth/saml/acs` | the provider's token or assertion | [[oidc]], [[saml]] |
| Webhooks out | configured URLs | HMAC-SHA256 signatures (V2 covers timestamp and delivery id) | [[webhooks]] |
| Email out | SMTP | n/a; links in mail carry bearer tokens | [[notifications-and-email]] |
| Email in | none: inbound mail is not built | n/a | [[product-and-scope]] |
| Attachments | upload routes for staff, requesters and guests; download route | the caller's credential and ticket access | [[attachment-upload-and-storage]] |
| Single-page app | everything else on the root mux | none (embedded files; the shell reads the site name and icon from the database on each shell response, and embedded assets do not) | [[frontend-architecture]] |
| Server console | `server unlock`, `server reset-factors`, `server prepare-reply-search` | host shell | [[cli-subcommands]] |

## Rules

Each rule names a control and the one place that enforces it.

1. The origin guard runs on every `/api/` request (and on `/health`) except `POST /api/v1/auth/saml/acs`, and on every MCP route, before authentication and the same for every caller. An `Origin` header, if present, must be exactly `BASE_URL`'s origin, for any method; `null` is refused. With no `Origin`, a method other than `GET`, `HEAD` or `OPTIONS` whose `Sec-Fetch-Site` is anything but `same-origin` or `none` is refused, so `cross-site`, `same-site` and any value the guard does not know are all refused. A refusal is `403 origin_not_allowed`. The OAuth router and the single-page app are not covered (see the trust boundaries). (src: backend/internal/server/origin_guard.go#originGuard.refuses) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (spec: DESIGN.md, section "One request policy")
2. If `BASE_URL` has no usable origin, every request that carries an `Origin` is refused. (src: backend/internal/server/origin_guard.go#newOriginGuard) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed)
3. The MCP handler is mounted on the root mux outside the API router, so `ProtectMCP` wraps it, outermost first, in client address, security headers, request id, panic guard, request log, the origin guard, the `mcp_enabled` switch (`404` while off, before any credential is read), the authenticators (session, API key, OAuth client, connection token), then `mcpChallenge` (which, while MCP connections are on and `BASE_URL` yields an issuer, adds the `WWW-Authenticate` challenge to the `401` a caller with no actor receives), the cleanup gate `CleanupOnlyGate` (rule 28), `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance` and `BuildViewer`. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/rootmux.go#NewRootMux)
4. Security headers (a CSP, `nosniff`, `X-Frame-Options: DENY`, a referrer policy, `Cache-Control: no-store` on `/api/`, `/mcp` and `/oauth/` answers, and HSTS when `BASE_URL` is `https`) come from one function, `securityHeaders`, installed on the API router, the MCP chain, the OAuth router and the single-page app handler. The origin guard is not on the OAuth router or the single-page app. (src: backend/internal/server/security_headers.go#securityHeaders) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) (spec: DESIGN.md, section "Other protections")
5. Scopes are enforced per route group, not per handler, with the action taken from the HTTP method (`GET`, `HEAD` read; everything else write), and only on machine credentials. (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/middleware/auth.go#RequireScope) (spec: DESIGN.md, section "Credential Scopes")
6. Scope checks run after the role check, so a scope narrows and never grants. (src: backend/internal/middleware/auth.go#RequireScope) (spec: DESIGN.md, section "Credential Scopes")
7. Every route has a recorded class (public, guest, session or machine with its scopes) and step-up mark in one test table; a route with no row, a row with no route, or a measured answer that differs from the row fails the suite. At run time a route admits machine credentials unless it carries `DenyMachineCredentials`. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (spec: DESIGN.md, section "Routes: one table of who may call what")
8. User writes, group membership and scope writes, settings writes, logo and icon uploads, identity-provider configuration, API key creation and second-factor verification are refused to every machine credential. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_EveryRouteRefusesAKey) (test: backend/internal/server/handler_apikey_keys_cannot_make_keys_test.go#TestAdminCreateAPIKey_NoMachineCredentialCanCreateAnyKey) (spec: DESIGN.md, section "Credential Scopes")
9. Every route under `/tickets/{id}` resolves the ticket once and asks whether the caller may see it; a ticket the caller may not see answers the same `404` as one that does not exist. The rule is the REST subtree's: the MCP tools that name one ticket check `ticket.CanView` themselves, and the guest routes check the guest's ticket id against the viewer. (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/server/ticket_access.go#ticketNotFound) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey) (spec: DESIGN.md, section "MCP Interface")
10. Who is asking is built once per request into a viewer and passed explicitly to every domain function that decides what to show or accept; REST, the guest routes and MCP call the same doors. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/doors.go#Server.CreateTicket) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
11. The capability table is the one statement of who may do what. A refused or unfilled cell refuses, and a session-only cell answers `403 session_required` to a machine credential. Other layers enforce the same rules: `RequireRole` on each route group, `capability.Require` in the doors (Own, InScope and Gated cells pass through to the object check and the setting reader), and `ticket.CanView`. The parity matrix (rule 12) fails when they disagree. (src: backend/internal/domain/capability/capability.go#Require) (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
12. A parity harness calls every REST route and every MCP tool as each caller and compares each answer with the capability table and golden files. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
13. Actions that create or replace a way to act as someone, add, replace or remove a way to sign in, decide who may authenticate, or open a standing channel that outlives the session need a proof of identity from the last 15 minutes. Removing your own access (a key, an app connection, a session) does not ask. The administrator's deletes of another person's passkey or connections do ask; see the open questions. Some routes ask only for some requests: a webhook's address change, or turning a switched-off webhook back on, asks in the handler. (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
14. A role change, disable or delete ends, in the same statement, the account's sessions, its MCP connections and pending codes, and its API keys: on a disable or a delete every key goes; on a role change, the keys the new role could not hold go. Re-enabling restores no key. (src: backend/internal/domain/user/service.go#Service.SetRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
15. Writes by a fully signed-in caller are counted per person in two buckets, one for sessions and one shared by every machine credential, and every limiter counts in Postgres. Reads, and a session that has not finished signing in, are not counted. When the counter cannot be used the write is refused with `500 internal_error`, not with `429`; an account over its budget gets `429 rate_limited`. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed) (spec: DESIGN.md, section "Rate limits (#621)")
16. The client address used for limits comes from `X-Forwarded-For` only when the connecting address is listed in `TRUSTED_PROXIES`; `RemoteAddr` is never rewritten. An IPv6 client is counted by its /64 in the per-address budgets: the guest, sign-up, verification and password-reset budgets key on `ticket.ClientPrefix`, and the OAuth budgets on `Server.oauthLimitKey`. Rotating addresses inside one /64 does not multiply a budget, and a whole /64 shares one bucket. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (src: backend/internal/server/connections.go#Server.oauthLimitKey) (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
17. Every attachment download is `application/octet-stream` with `Content-Disposition: attachment` and `Vary: Sec-Fetch-Dest` and `Cache-Control: private, no-cache`. A request whose `Sec-Fetch-Dest` is present and is neither `document` nor `empty` is refused with `403 not_downloadable`; an absent header is allowed, so command-line clients and older browsers download. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender) (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
18. A scanner that cannot scan never reports a file as clean: with no scanner configured or a failed dial, `Scan` returns the `Unavailable` verdict. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning) (spec: DESIGN.md, section "Attachment scanning")
19. Webhook requests resolve the host, check every resolved address against a closed list of internal and special ranges, dial the checked address, follow no redirects and ignore proxy variables. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (src: backend/internal/safehttp/safehttp.go#checkIP) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects) (spec: DESIGN.md, section "Other protections")
20. Creating or editing a webhook is session-only, so no key can point the server at a new address. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
21. A webhook payload never carries the text of an internal note; a staff-only note is its own event, `ticket.note_added`, which is always internal and carries no reply text. (src: backend/internal/server/notify/format.go#summarize) (test: backend/internal/server/notify/format_note_test.go#TestRenderNoteAdded_NeverCarriesABody) (spec: DESIGN.md, section "Other protections")
22. Every string an MCP tool returns is wrapped as `{"untrusted_text": …}` unless it is a structural value the server wrote or can check, so ticket text reaches an assistant marked as data. (src: backend/internal/mcp/untrusted.go#wrapUntrusted) (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_WrapsAtAnyDepth) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
23. On both MCP transports the acting identity comes from each HTTP request; an SSE stream is bound to the user and credential that opened it, and a message from anyone else is `403`. (src: backend/internal/mcp/server.go#sseSessionIDs.ownedBy) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPSSE_SessionBoundToActor) (spec: DESIGN.md, section "MCP Interface")
24. Request bodies are capped at 1 MiB on the API and on MCP, answered `413 request_too_large`. (src: backend/internal/server/respond.go#maxJSONBody) (src: backend/internal/mcp/server.go#MaxRequestBody) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPBodyLimit) (spec: DESIGN.md, section "MCP Interface")
25. Markdown is rendered in the browser through an allow-list of elements, attributes and URL schemes (`http`, `https`, `mailto`). (src: frontend/src/lib/markdownAllowList.ts#ALLOWED_PROTOCOLS) (test: frontend/src/lib/markdownAllowList.test.ts#"allows only http, https and mailto, and the 13 languages") (spec: DESIGN.md, section "Ticket text formatting")
26. The audit store fills the door and credential of every entry from the request's provenance, so no writer can forget it. The middleware only stamps the request context; the fill is in the audit store. (src: backend/internal/middleware/provenance.go#Provenance) (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/database/auditstore/auditstore.go#ProvenanceFromContext) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
27. What the code does not recognise refuses, and an unreadable redirect allow-list fails closed: an unknown role is a requester (`KindOfRole`), and an unreadable allow-list answers without redirecting. The catalogue levels are the exception. `levelsOf` reads them through `catalogue.VisibleLevels`, which returns the narrower level (no items for a requester or a guest) when a setting cannot be read. Four handlers use it: `GET /api/v1/me`, the guest ticket submit, the guest follow-up and `GET /api/v1/site`. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (src: backend/internal/server/server.go#Server.levelsOf) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_AllowListUnreadableFailsClosed) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

> [!question] DESIGN.md says "A switch that cannot be read is not "off"" and, for the copy routes and the anonymous catalogue, answers `500 internal_error`. The code's `levelsOf` narrows instead, as rule 27 states. Which answer is meant for the catalogue levels? (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/server/server.go#Server.levelsOf)
28. A session that passed MFA but does not prove a second factor the account holds now (it proved none, or the factor it proved was replaced or removed) is restricted: the session store recomputes this from the account's factors on every load, and `CleanupOnlyGate`, after the authenticators and before routing on `/api/` and before `RequireRole` on the MCP chain, answers it `403 mfa_cleanup_required` on every route outside a fixed allow-list (the shell's anonymous reads, `GET /api/v1/me`, the sign-in verify and passkey sign-in routes, sign-out, `POST /me/sessions/end-unverified` and the guest routes). A first factor, a TOTP replacement or an own passkey removal deletes, in its transaction, every other session that is not SSO and does not prove a factor the account holds after the change, half-signed-in and legacy sessions included, so no other session is left restricted; a session whose stored payload does not decode is left alone. Machine credentials are never restricted. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession) (spec: DESIGN.md, section "Restricted sessions and own factor changes")

## Abuse cases

Each case is an attack, the control that answers it, and the test that pins it.

| # | Abuse case | Answered by | Pinned by |
|---|---|---|---|
| A1 | A page on a sibling subdomain posts to the API with the victim's `SameSite=Lax` cookie (the review created an administrator this way) | origin guard | `request_policy_test.go#TestOriginGuard_RegressionProbes` |
| A2 | DNS rebinding or a cross-origin page drives MCP through the deprecated SSE message endpoint | origin guard on every MCP route | `protect_mcp_origin_test.go#TestMCPOrigin_SSEMessageCheckedWhereNothingElseStopsIt` |
| A3 | A requester walks sequential tracking numbers to learn which tickets exist | same `404` for unseen and missing | `parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey` |
| A4 | A leaked API key changes its owner's password or enrols an attacker's authenticator | `DenyMachineCredentials` | `handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount` |
| A5 | A key with user-write scope creates or promotes an account, signs in as it and mints a key that outlives the first | keys cannot write users; keys cannot make keys | `handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_PromoteThenMintFailsAtStepOne` |
| A6 | A leaked key spends the owner's MFA budget and locks them out | second-factor verification is session-only | `handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget` |
| A7 | A borrowed seven-day session mints a two-year key that survives the session's revocation | fresh proof on credential creation | `route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof` (a stale session is asked on each route that makes a key); `stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired` (a key cannot call `/me/reauth`) |
| A8 | A demoted or disabled account's key or assistant keeps working | lifecycle statements revoke in the same transaction | `key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone`, `connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes` |
| A9 | A session is minted while a recovery waits for the row lock, or after it commits | security epoch | `session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead` |
| A10 | A connection token is used on a REST route at an administrator's role with no scope ceiling | `ConnectionAuth` only on the MCP chain | `mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute` |
| A11 | An authorization code is intercepted | PKCE `S256` only | `oauth_authorize_test.go#TestAuthorize_PlainPKCERefused` |
| A12 | A guessed or expired guest link is probed to learn whether it ever existed | one byte-identical `404` | `guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical` |
| A13 | An uploaded HTML or PDF file is opened on the help desk origin, or loaded by `<img src>` | download-only response, `Sec-Fetch-Dest` refusal | `handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered` |
| A14 | A webhook URL resolves, redirects or rebinds to an internal address | `safehttp` | `safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked`; `safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects` |
| A15 | A key re-points a webhook at an address its holder controls | webhook writes are session-only | `handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit` |
| A16 | Text in a ticket instructs the assistant reading it (indirect prompt injection) | untrusted-text envelope; read-only default for staff connections | `untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers` |
| A17 | A replayed SAML assertion signs someone in again | spent hand-over ledger | `handler_saml_e2e_test.go#TestSAMLACS_RefusesAReplayedAssertion` |
| A18 | An OIDC provider asserts an address to adopt a federated or administrator account | adoption rule | `handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere`; `handler_oidc_test.go#TestOIDCCallback_DoesNotLinkOntoAdmin` (the administrator account) |
| A19 | A rate counter's outage is used to brute force sign-in | limits fail closed | `handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed` |
| A20 | An unreachable scanner lets malware through as "clean" | cannot scan is not clean | `antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning` |
| A21 | A new route or tool is added without anyone deciding who may call it | route policy table, parity matrix | `route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`, `parity_rest_test.go#TestParityMatrix_REST` |
| A22 | A forwarded consent link is approved by someone else's browser | the `__Host-` binding cookie | `handler_connect_test.go#TestConsent_OtherBrowserRefused` (the request, approve and deny refused from a browser without the binding cookie) |
| A23 | Someone who signed in with the password alone, before the owner added a second factor (or with a factor the owner has since replaced or removed), keeps using that session | the first factor, replacement or removal ends such sessions in its transaction; a session restricted at load reaches only the cleanup screen. A request already in flight when the first factor lands is the residual case: [[accepted-risks]] AR-37 | `handler_mfa_instance_off_test.go#TestSecondStep_AHoldersPasswordSessionFromBeforeIsRestrictedOnce`; `factor_change_test.go#TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO` |

The test paths above are under `backend/internal/` (`server/`, `middleware/`,
`database/userstore/`, `safehttp/`, `mcp/`, `antivirus/`), as cited in the Rules and Edge cases.

## Edge cases

1. A request with no `Origin` and no `Sec-Fetch-Site` (curl, SDKs, CI): passes the origin guard, because nothing can forge it from a browser. (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoOriginWorks)
2. A request from a foreign origin carrying a valid key: refused before authentication, with the same answer as an invalid key, so the refusal reveals nothing about the key. (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication)
3. A repeated `Origin` header: refused. (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_RepeatedOriginIsRefused)
4. A Streamable HTTP request sent cross-site without a preflight: no surface answers it. (test: backend/internal/server/protect_mcp_streamable_test.go#TestMCPStreamable_NoCrossSiteSurface)
5. A half-signed-in session asks for reference data: refused. (test: backend/internal/server/handler_auth_hardening_test.go#TestHalfAuthenticatedSession_CannotReadReferenceData)
6. A run of hand-written hostile requests (unknown fields, trailing JSON, wrong types): each refused with the documented code. (test: backend/internal/server/hardening_probes_test.go#TestHardeningProbes)

## STRIDE summary

| Threat | Main answers |
|---|---|
| Spoofing | server-side sessions with rotation and epoch; hashed bearer secrets; PKCE; spent SAML hand-overs; verified OIDC email; per-account throttles; MFA and passkeys, asked of every account that holds one; restricted sessions |
| Tampering | strict JSON bodies; origin guard; settings writable only by a session (27 of 76 keys need step-up); append-only replies; webhook V2 signatures |
| Repudiation | audit entries stamped by the store with door and credential; detached writes for account recovery |
| Information disclosure | viewer-keyed allow-lists for requesters and guests; same `404` for unseen and missing; download-only attachments; redacted audit diffs; no internal note in any webhook format |
| Denial of service | durable rate limits; 1 MiB bodies; image decode caps; upload and registration caps; MFA lock that expires on its own |
| Elevation of privilege | capability table; route policy; scopes after roles; `DenyMachineCredentials`; fresh proof; credentials follow the owner; service users can never be administrators |

(spec: DESIGN.md, section "Other protections") (spec: DESIGN.md, section "API hardening (1.3.0): request policy and credential lifecycle")

## Flows

The trust-boundary diagram above is the flow for this note. The per-request chain is drawn in
[[authn-overview#Flows]] and [[request-lifecycle]].

## Interfaces

### REST

Not applicable: this note maps controls, not routes. Each control's routes are in its note.

### MCP tools

Not applicable: see [[mcp-server]] and [[mcp-tools]].

### UI

Admin → Security warnings lists what the server believes is unsafe in the current
configuration (refused origins, example secrets, unwritable attachment directory, missing
`TRUSTED_PROXIES`). See [[settings]].

## Configuration

`BASE_URL` (origin guard, cookie `Secure`, HSTS), `TRUSTED_PROXIES`, `JWT_SECRET`,
`SESSION_SECRET`, `SETUP_TOKEN`, `AUTH_RATE_LIMIT_PER_MINUTE` in [[env-vars]];
`ticket_scope_enforced`, `mfa_*`, `saml_*`, `oidc_*`, `mcp_enabled`, guest and attachment
policy keys in [[settings-keys]].

## Events and audit

Security-relevant audit actions (credential creation and revocation, factor resets, unlocks,
connection revocation, settings changes) are listed in [[audit]].

## Security notes

Out of scope, by the project's security policy: vulnerabilities in third-party dependencies
(report upstream), operator misconfiguration such as running without TLS or exposing the admin
interface without access control, social engineering, physical attacks, and denial of service
against the project's own website. (doc: SECURITY.md, section "Scope")

Also outside this model: an operator with database or host access (they are trusted with
everything, and the JWT key in `instance_secrets` is readable by them on purpose); script
already running on the help desk origin (it can fetch attachment bytes and render them, which
the server cannot tell apart from a download); the browser's own handling of a downloaded file.

Risks taken on purpose are in [[accepted-risks]].

## Tests that pin it

The abuse-case table names one test per case. The suites that hold the model as a whole:

- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`
- `backend/internal/server/parity_rest_test.go#TestParityMatrix_REST`
- `backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden`
- `backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal`
- `backend/internal/server/hardening_probes_test.go#TestHardeningProbes`

## Rebuild checklist

- [x] C1 tables listed and linked (as assets)
- [x] C2 routes: n/a, entry points table points to each chapter's routes
- [x] C3 MCP: the MCP boundary and its controls listed
- [x] C4 settings and environment variables listed
- [x] C5 rules and edge cases numbered and cited
- [x] C6 audit pointed to [[audit]]
- [x] C7 UI: Security warnings named
- [x] C8 pinning tests named per abuse case
- [x] C9 related ADRs: see [[accepted-risks]] and the security notes of each chapter
- [x] C10 open questions flagged
- [x] C11 assets, actors, boundaries and controls stated here
- [x] Security: every boundary in the diagram has a defending note (boundary table)
- [ ] Security: every accepted risk has an ADR (open: see [[accepted-risks]])

## Open questions

> [!question] DESIGN.md says "Actions that only remove someone else's access never ask: incident response must not wait for a prompt." The administrator's deletes of a person's connections (`DELETE /api/v1/admin/users/{id}/connections`, `DELETE /api/v1/admin/users/{id}/connections/{grantId}`, `DELETE /api/v1/admin/connections`) and of a person's passkey ask for a fresh proof (`routes.go#Server.adminRouter`). The code asks; the spec says it should not. (rule 13)

