---
title: Threat model
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/server.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/server/origin_guard.go
  - backend/internal/server/mcp_origin.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/ticket_access.go
  - backend/internal/server/doors.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/actorlimit.go
  - backend/internal/middleware/cleanup_gate.go
  - backend/internal/middleware/provenance.go
  - backend/internal/middleware/ratelimit.go
  - backend/internal/middleware/reauth.go
  - backend/internal/middleware/viewer.go
  - backend/internal/domain/viewer/viewer.go
  - backend/internal/domain/capability/capability.go
  - backend/internal/domain/ticket/visibility.go
  - backend/internal/domain/ticket/actor.go
  - backend/internal/domain/catalogue/catalogue.go
  - backend/internal/domain/customfield/viewer_rules.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/ticket/idempotency.go
  - backend/internal/safehttp/safehttp.go
  - backend/internal/mcp/untrusted.go
  - backend/internal/database/auditstore/auditstore.go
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
  - Ticket CC recipients
  - Field Definitions
  - Who sees a field
  - Idempotency-Key (1.3.0)
  - Who may be linked to a single sign-on identity
  - SAML (Optional, Off by Default)
  - Fresh proof for actions that make credentials (C-02)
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

See also [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents.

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
| `ticket_ccs` | copy recipients: addresses and accounts copied on a ticket, and how far each may act ([[copy-recipients]]) | [[data-tickets]] |
| `users`, `sessions`, `webauthn_credentials` | identities, password hashes, TOTP secrets, live sessions | [[data-identity-and-sessions]] |
| `api_keys`, `oauth_clients`, `oauth_tokens`, `oauth_grants` | credential hashes and grants | [[data-credentials]], [[data-mcp-connections]] |
| `guest_access_tokens`, `password_reset_tokens`, `pending_registrations` | link hashes (a guest access token with `cc_id` set is a copy recipient's link) | [[data-identity-and-sessions]], [[data-instance-and-misc]] |
| `settings`, `instance_secrets` | configuration that decides who may sign in; the JWT signing key (`instance_secrets` admits the one name `jwt_signing`) | [[data-instance-and-misc]] |
| `audit_log` | the record of who did what, through which door | [[data-audit]] |
| `webhook_configs` | outbound targets and their signing secrets | [[data-notifications]] |

## Assets

| Asset | What harm looks like |
|---|---|
| Ticket content and internal notes | A requester, guest, copy recipient or script reads another person's ticket, or reads staff-only notes or the value of a staff-only custom field. |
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
| Guest | the guest's own link: `Authorization: Guest <token>` on `/api/v1/guest/*` | one ticket, the requester-shaped guest answer, while `guest_submission_enabled` is on |
| Copy recipient by link | a copy's own link (a guest access token with `cc_id` set), on the same guest routes | one ticket, while `ticket_cc_enabled` is on and the guest position is not Off (a guest's ticket needs guest submission); it never follows up and never adds a copy; see [[copy-recipients]] |
| Requester (`user` role) | session, OAuth client with a `user` service user, connection token; a requester never holds an API key | their own tickets, and tickets they are copied on, as far as the copy reach allows: nothing while `ticket_cc_enabled` is off or the guest position is Off; an account's ticket in Copy recipients; any ticket in Guest submission |
| Staff | session, API key, OAuth client with a `staff` service user, connection token | tickets in scope (all while scope enforcement is off); a ticket they are copied on outside their scope, as a requester, as far as the copy reach allows (the same condition as the Requester row) |
| Administrator | session, API key, connection token | everything; user writes, settings and identity providers only in a session |
| API key | `Authorization: ApiKey …` | its owner's current role (only staff and administrators own keys), narrowed by its scopes; never session-only routes |
| OAuth client | `Authorization: Bearer <jwt>` | its service user's role (`staff` or `user`), narrowed by its scopes |
| MCP connection | `Authorization: Bearer ghd_at_…` on `/mcp` only | the approving person's current role, `tickets:*` scopes only |
| Service user | never authenticates itself; it is the identity an OAuth client acts as | what its role allows |
| Operator | the host shell, environment variables, the database, the reverse proxy | everything; `server unlock` and `server reset-factors` write audit entries with door `cli`, and so do `server rotate-secrets`, `server adopt-secrets-key` and `server unseal-secrets` when they change something |
| Sibling origin on the same site | a page on another subdomain or port whose requests carry the `SameSite=Lax` cookie | nothing |
| Identity provider | SAML assertions and OIDC tokens | the subject and attributes it asserts, as configured by an administrator |
| Webhook receiver, mail server, ClamAV, reputation API | outbound only | nothing inbound |

(spec: DESIGN.md, section "Authentication Methods") (spec: DESIGN.md, section "Credential Scopes") (spec: DESIGN.md, section "Ticket CC recipients") (src: backend/internal/server/handler_guest_position.go#guestLinkMayReach) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey)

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
    IDPP -->|POST saml/acs and slo only| OG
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
provider's `POST /api/v1/auth/saml/acs` and the single-logout landing `POST /api/v1/auth/saml/slo`. The OAuth router and the single-page app sit outside the
guard by design: they read no cookie. Each outbound arrow is a request the server makes. Drawn from
the root mux and the two middleware chains. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/origin_guard.go#originGuard.refuses) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler)

| Boundary | Crossed by | Defended in |
|---|---|---|
| Browser origin to API | every `/api/` request (and `/health`) except `POST /api/v1/auth/saml/acs` and `POST /api/v1/auth/saml/slo`, and every `/mcp` request; the OAuth router and the single-page app are outside it | [[request-policy]], [[headers-and-csp]] |
| Unauthenticated to authenticated | the authenticators | [[authn-overview]], [[sessions-and-jwt]] |
| Half-signed-in to signed-in | `RequireMFA`, `RequirePasswordCurrent` | [[mfa-totp]], [[passkeys]] |
| Restricted to signed-in | `CleanupOnlyGate` and its allow-list; the session store recomputes the restriction on every load | [[authn-overview]], [[credential-lifecycle]] |
| Person to machine credential | scopes, `DenyMachineCredentials`, fresh proof | [[auth-methods-and-scopes]], [[fresh-proof-reauth]], [[credential-lifecycle]] |
| Caller to ticket | `requireTicketAccess` and MCP's `resolveTicket`, both through `ticket.Service.Access`; viewer functions, doors; the guest-link gates | [[viewer-layer]], [[requester-view-and-visibility]], [[copy-recipients]] |
| Persona to capability | `capability.Require` | [[capability-table]], [[parity-matrix]] |
| REST to MCP | the same viewer, doors and table; untrusted-text envelope | [[mcp-server]], [[mcp-connections]] |
| Upload to stored file to download | type allow-list, scanner, download-only response | [[attachment-scanning]], [[attachment-download-only]], [[xss-and-content]] |
| Server to outside network | `safehttp` for webhooks; administrator-only IdP URLs | [[ssrf-and-outbound]] |
| Operator to application | environment, console commands | [[secrets-and-crypto]], [[cli-subcommands]] |

## Entry points

| Entry point | Paths | Authenticated by | Note |
|---|---|---|---|
| REST API | `/api/v1/*` | session, API key, OAuth client JWT | [[route-map]] |
| Public REST | `/health`, `/api/v1/site`, `/logo`, `/branding/*`, `GET /setup/status` and `POST /setup`, the sign-in, sign-up, verification and reset routes under `/auth/*`, guest submit (`POST /api/v1/guest/tickets`) and guest form fields (`GET /api/v1/guest/fields`), which answer `404` while `guest_submission_enabled` is off, and guest resend (`POST /api/v1/guest/resend`), which answers `404` while the guest position is Off; the catalogue lists (`/api/v1/categories…`) while guest submission is on | none | [[route-map]] |
| Guest REST | `/api/v1/guest/ticket`, `/replies`, `/follow-up`, `/attachments`, and the copy routes `GET` and `POST /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/{ccId}` | the guest's own link or a copy's link | [[guest-access]], [[copy-recipients]] |
| Copy link exchange | `POST /api/v1/me/cc-link` | session (user role); trades a converted copy's link for its ticket | [[copy-recipients]] |
| MCP | `/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message` | session, API key, OAuth client JWT, connection token | [[mcp-server]] |
| OAuth authorization server | `/.well-known/*`, `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke` | none: no session is read (`GET /oauth/authorize` stores a pending request and sets the consent binding cookie) | [[oauth-and-well-known]] |
| Consent | `/api/v1/connect/*`, page `/connect` | binding cookie plus a session to approve | [[mcp-connections]] |
| SSO callbacks | `/api/v1/auth/oidc/callback`, `/api/v1/auth/saml/acs`, the SAML hand-over `/api/v1/auth/saml/complete`, the single-logout landing `POST /api/v1/auth/saml/slo` and the administrator's `POST /api/v1/auth/saml/relink` | the provider's token or assertion (`acs`, `callback`); the one-use hand-over cookie (`complete`); none, a constant redirect (`slo`); a local password session that has finished its second step if it owes one (`RequireMFA`), never an SSO session and never a machine credential (`relink`) | [[oidc]], [[saml]] |
| Webhooks out | configured URLs | HMAC-SHA256 signatures (V2 covers timestamp and delivery id) | [[webhooks]] |
| Email out | SMTP | n/a; links in mail carry bearer tokens | [[notifications-and-email]] |
| Email in | none: inbound mail is not built | n/a | [[product-and-scope]] |
| Attachments | upload routes for staff, requesters and guests; download route | the caller's credential and ticket access | [[attachment-upload-and-storage]] |
| Single-page app | everything else on the root mux | none (embedded files; the shell reads the site name and icon from the database on each shell response, and embedded assets do not) | [[frontend-architecture]] |
| Server console | `server reset-factors`, `server unlock`, `server prepare-reply-search`, `server email-twins`, `server rotate-secrets`, `server adopt-secrets-key`, `server unseal-secrets` | host shell | [[cli-subcommands]] |

## Rules

Each rule names a control and the one place that enforces it.

1. The origin guard runs on every `/api/` request (and on `/health`) except `POST /api/v1/auth/saml/acs` and `POST /api/v1/auth/saml/slo` (the single-logout landing, which reads nothing and answers a constant redirect), and on every MCP route, before authentication and the same for every caller. An `Origin` header, if present, must be the only `Origin` header and must equal `BASE_URL`'s origin, for any method. Both sides are compared in one canonical form (lower case, the default port written out), and a value that is not `scheme://host[:port]` with scheme `http` or `https` is refused: `null`, a path, query or fragment, a trailing slash, userinfo, a `%`, a backslash, port 0 and any byte outside printable ASCII (src: backend/internal/server/mcp_origin.go#canonicalOrigin). With no `Origin`, a method other than `GET`, `HEAD` or `OPTIONS` whose `Sec-Fetch-Site` is anything but `same-origin` or `none` is refused, so `cross-site`, `same-site` and any value the guard does not know are all refused. A refusal is `403 origin_not_allowed`, whose message names what the request came from and the origin the help desk is configured as. The OAuth router and the single-page app are not covered (see the trust boundaries). (src: backend/internal/server/origin_guard.go#originGuard.refuses) (src: backend/internal/server/origin_guard.go#samlSLOPath) (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) (spec: DESIGN.md, section "One request policy")
2. If `BASE_URL` has no usable origin, every request that carries an `Origin` is refused. (src: backend/internal/server/origin_guard.go#newOriginGuard) (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_NoBaseURLFailsClosed)
3. The MCP handler is mounted on the root mux outside the API router, so `ProtectMCP` wraps it, outermost first, in client address, security headers, request id, panic guard, request log, the origin guard, the `mcp_enabled` switch (`404 not_found` "MCP is turned off on this help desk" while off, before any credential is read; a switch that cannot be read is `500 internal_error`, neither on nor off), the authenticators (session, API key, OAuth client, connection token), then `mcpChallenge` (which, while MCP connections are on and `BASE_URL` yields an issuer, adds the `WWW-Authenticate` challenge to the `401` a caller with no actor receives), the cleanup gate `CleanupOnlyGate` (rule 28), `RequireRole`, `RequireMFA`, `ActorLimit`, `Provenance` and `BuildViewer`. (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/server/rootmux.go#NewRootMux) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_OffIs404ForEveryCredential) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_AnUnreadableSwitchIs500)
4. Security headers come from one function, `securityHeaders`, installed on the API router, the MCP chain, the OAuth router and the single-page app handler: the default content security policy (`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`) unless the handler set its own (the logo and site icon routes set a stricter one), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, `Cache-Control: no-store` on paths under `/api/`, `/oauth/`, `/mcp` and `/mcp/`, and `Strict-Transport-Security: max-age=31536000` when `BASE_URL` starts with `https://`. The attachment download replaces the cache header with `private, no-cache` (rule 17). The origin guard is not on the OAuth router or the single-page app. (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/security_headers.go#defaultCSP) (src: backend/internal/server/security_headers.go#noStorePath) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_AttachmentIsPrivateNoCache) (spec: DESIGN.md, section "Other protections")
5. On REST, scopes are enforced by middleware on the route, not inside handlers: mostly `RequireResource` on a whole route group (`r.Use`), so a route added to the group later cannot forget it, and on a few single routes with `r.With`. `RequireResource` takes the action from the HTTP method (`GET` and `HEAD` need read; every other method needs write, so a `POST` that only reads is over-restricted). A webhook redelivery also needs `tickets:read`. On MCP, each tool's scope is checked before its handler runs. Only machine credentials are scoped: a session passes. A missing scope is `403 insufficient_scope` naming the scope. (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/mcp/server.go#checked) (test: backend/internal/middleware/scope_test.go#TestRequireScope) (test: backend/internal/middleware/scope_test.go#TestRequireScope_NamesTheMissingScope) (spec: DESIGN.md, section "Credential Scopes")
6. Each router installs its role check before its scope check (`RequireRole`, then `RequireResource`, in the ticket, admin and groups routers), so a scope narrows and never grants: a key whose owner's role is refused gets `403 forbidden` "insufficient permissions" whatever scopes it carries. A narrower role check on a nested group (the staff-only ticket routes, `GET /api/v1/tags`) runs after the ticket scope; that changes which refusal a caller sees, never what it reaches, because every check must pass. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/middleware/auth.go#RequireScope) (test: backend/internal/middleware/scope_test.go#TestRequireScope_CannotGrantBeyondTheRole) (spec: DESIGN.md, section "Credential Scopes")
7. Every route of the API router (`/api/` and `/health`; not MCP, not the OAuth router) has a row in one test table, `routePolicy`: its class (public, guest, session, or machine with the smallest scopes an API key and an OAuth client need) and its step-up mark (none, always, or conditional). At this commit it has 227 rows: 29 public, 7 guest, 83 session and 108 machine. The test walks the router and probes each route: a route with no row, a row with no route, or a class, scope set or "always" mark that differs from what the router measures fails the suite. A conditional mark (the handler asks for some bodies) cannot be measured, so the totals are pinned instead: 23 always and 3 conditional. A machine route that admits a credential with no scope fails too, except `GET /api/v1/me`. At run time a route admits machine credentials unless it carries `DenyMachineCredentials`. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (spec: DESIGN.md, section "Routes: one table of who may call what")
> [!question] DESIGN "Routes: one table of who may call what" says the table has 220 routes, 107 of them machine-reachable. The code's `routePolicy` holds 227 rows (29 public, 7 guest, 83 session, 108 machine): the five routes added since DESIGN's count are `DELETE /admin/saml/links`, `DELETE /admin/oidc/links`, `DELETE /admin/users/{id}/sso-binding`, `PUT /admin/users/{id}/domain-exemption` and `POST /auth/saml/relink`. DESIGN's section also says the counts of `always` (21) and `conditional` (3) rows stay pinned, while DESIGN "Fresh proof for actions that make credentials (C-02)" and `TestRoutePolicy_StepUpCounts` say 23 `always`. This rule states the code's counts (225 rows, 23 always, 3 conditional). Which numbers are meant for DESIGN? (src: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (spec: DESIGN.md, section "Routes: one table of who may call what") (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")

8. Among the routes `DenyMachineCredentials` closes to every machine credential are user writes, group membership and scope writes, settings writes, logo and icon uploads and deletes, identity-provider configuration (read and write), API key and OAuth client creation, webhook creation and edits, every `/me` route but `GET /api/v1/me`, and second-factor verification at sign-in. An administrator's API key that holds the route's scope gets `403 session_required` there; an administrator's key without it gets `403 insufficient_scope` first, which is every administrator's key minted today on the settings, user, logo and icon writes, since no key can be issued `settings:write` or `users:write`. A staff member's key and an OAuth client are refused first by the role check: a key acts at its owner's role, and an OAuth client acts as a `staff` or `user` service user, never an administrator, so every `/api/v1/admin` route answers them `403 forbidden`. On the admin-only ticket routes (closing a ticket, and listing with `scope=all` or `scope=unassigned`) the tickets scope is checked before the role, so a key or client without it gets `403 insufficient_scope` there. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_EveryRouteRefusesAKey) (test: backend/internal/server/handler_apikey_keys_cannot_make_keys_test.go#TestAdminCreateAPIKey_NoMachineCredentialCanCreateAnyKey) (spec: DESIGN.md, section "Credential Scopes")
9. Every route under `/tickets/{id}` resolves the ticket once, by UUID or tracking number, and asks `ticket.Service.Access` whether the caller may open it; a ticket the caller may not open answers the same `404` as one that does not exist, with the same message for the same identifier. MCP's tools that name one ticket ask the same function in `resolveTicket` and answer the same refusal as a missing ticket. `Access` opens the ticket to an administrator, to staff in scope (every staff member while scope enforcement is off) and to the reporter (`ticket.CanView`); failing that, to a signed-in requester or staff member who has a live copy row on the ticket, as far as the copy reach allows (`viewer.CopyReach`, set when the viewer is built from `admin.CopyReachOf`): nothing while `ticket_cc_enabled` is off or the guest position is Off; an account's ticket only, in Copy recipients; any ticket, a guest's included, in Guest submission. That person then reaches it as a copy recipient: a viewer shaped as a requester with the copy row attached (on REST the actor's role is also set to `user` for the rest of the request). The doors that must stay with `CanView` alone (follow-up, links, history, followers among them) are named in a test, and a new call site fails it. The guest routes decide on the guest link instead (the guest's own link, or a copy's). (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (src: backend/internal/server/ticket_access.go#ticketNotFound) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (src: backend/internal/mcp/server.go#Server.resolveTicket) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey) (test: backend/internal/domain/ticket/access_test.go#TestAccess_Table) (test: backend/internal/domain/ticket/access_test.go#TestAccess_CopyFollowsReach) (test: backend/internal/server/ticket_access_sites_test.go#TestAccess_CallSitesAreNamed) (spec: DESIGN.md, section "MCP Interface") (spec: DESIGN.md, section "Ticket CC recipients")
10. Who is asking is built once per request into a viewer and passed explicitly to the doors and domain functions that decide what to show or accept. REST and MCP call the same doors (`CreateTicket`, `AddReply`, `CreateFollowUp`, `TicketView` and `ListTickets` in `doors.go`); the guest routes have their own handlers, which call the ticket service directly (the link routes after the guest-link gates admit the viewer `GuestAuth` builds from the link). (src: backend/internal/server/handler_guest_position.go#Server.admitGuest) (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/doors.go#Server.CreateTicket) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")
11. The capability table is the one statement of who may do what. A capability that is not in the table, and a Refused, NoSuchDoor or undefined cell, answers `403 forbidden` (in the cell's own words when it has some); a SessionOnly cell answers `403 session_required` to a machine credential (src: backend/internal/server/respond.go#handleError). Other layers enforce the same rules: `RequireRole` on each route group, `capability.Require` in the doors (Yes, Own, InScope and Gated cells pass through to the object check and the setting reader), and `ticket.Service.Access` (rule 9). A copy recipient (a viewer whose copy row is set, which only `Access` attaches) is answered from the table's CC column and not the Requester one; off a ticket it is still a requester. The parity matrix (rule 12) fails when they disagree. (src: backend/internal/domain/capability/capability.go#Require) (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
12. A parity harness calls every REST route and every MCP tool as each caller, holds each answer to the capability table (the leak guard) and compares the answers with the golden files `testdata/parity/rest.golden` and `testdata/parity/mcp.golden` under `backend/internal/server`. The six SSO sign-in routes run in their own test, with an identity provider wired (`TestParityMatrix_RESTSSO`). (src: backend/internal/domain/capability/capability.go#Require) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTSSO) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
13. Actions that create or replace a way to act as someone, add, replace or remove a way to sign in, decide who may authenticate, or open a standing channel that outlives the session need a proof of identity from the last 15 minutes (`auth.RecentAuthWindow`). A stale or missing proof is `403 reauth_required` "Confirm it's you to continue."; a machine credential that reaches the rule is `403 session_required` (on an administrator route the role check runs first, so an OAuth client and a non-administrator's API key are refused `403 forbidden`, rule 8, and a connection token is accepted on no `/api` route and gets the `401` of no credential; [[fresh-proof-reauth]] rule 11). Twenty-three routes always ask; three ask in the handler for some bodies, through the same function: `PATCH /api/v1/admin/settings` when the body names one of the 29 step-up keys, `PATCH /api/v1/admin/users/{id}` for a role change, an address change, an MFA reset or re-enabling, and `PATCH /api/v1/admin/webhooks/{id}` for an address change or turning a switched-off hook back on. Removing your own access (a key, an app connection, a session) does not ask. The administrator's delete of another person's passkey and the three administrator deletes of connections do ask; see [[fresh-proof-reauth#Security notes]]. (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
14. A role change, disable or delete ends, in the same statement, the account's sessions, its MCP connections and pending codes, and its API keys: on a disable or a delete every key goes; on a role change, the keys the new role could not hold go. Re-enabling restores no key. (src: backend/internal/domain/user/service.go#Service.SetRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
15. Writes by a fully signed-in caller are counted per account in two buckets (stored under the limiter's name, `actor:`), `user:<id>:session` for a browser session and `user:<id>:machine` shared by every machine credential of the account (REST and MCP alike), `ACTOR_RATE_LIMIT_PER_MINUTE` a minute each (300 by default; 0 turns it off). `GET`, `HEAD` and `OPTIONS`, a request with no actor, and a session that still owes a second factor or a password change are not counted. When the counter cannot be used the write is refused with `500 internal_error`, not with `429`; an account over its budget gets `429 rate_limited` with `Retry-After` in whole seconds. Every limiter the server builds counts in the store `WithRateLimitStore` passes (the database, from `cmd/server`); in a server built without one, every limiter that is switched on refuses. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/server.go#WithRateLimitStore) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_StoreFailureIs500) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed) (spec: DESIGN.md, section "Rate limits (#621)")
16. The client address used for limits comes from `X-Forwarded-For` only when the connecting address is listed in `TRUSTED_PROXIES`; `RemoteAddr` is never rewritten. An IPv6 client is counted by its /64 in the per-address budgets: the guest, sign-up, verification and password-reset budgets key on `ticket.ClientPrefix`, and the OAuth budgets on `Server.oauthLimitKey`. Rotating addresses inside one /64 does not multiply a budget, and a whole /64 shares one bucket. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (src: backend/internal/server/connections.go#Server.oauthLimitKey) (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)") The same address decides the sign-in share and the trusted-networks exemption; the exemption is withheld from an address that looks like a proxy. An exempt network has no bound on password checks, so only a step-up administrator can name one.
17. Every attachment download is `application/octet-stream` with `Content-Disposition: attachment` and `Vary: Sec-Fetch-Dest` and `Cache-Control: private, no-cache`. A request whose `Sec-Fetch-Dest` is present and is neither `document` nor `empty` is refused with `403 not_downloadable` "attachments can only be downloaded, not rendered in the page"; an absent header is allowed, so command-line clients and older browsers download. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_AttachmentIsPrivateNoCache) (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
18. A scanner that cannot scan never reports a file as clean: `Clean` comes only from a completed scan that found nothing, and every other path of `Scan` (no scanner configured, a failed dial, a failed write, or a read that fails even after part of the reply arrived) returns the `Unavailable` verdict. (src: backend/internal/antivirus/antivirus.go#Scanner.Scan) (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning) (spec: DESIGN.md, section "Attachment scanning")
19. Webhook requests resolve the host, check every resolved address against a closed list of internal and special ranges, dial the checked address, follow no redirects and ignore proxy variables. (src: backend/internal/safehttp/safehttp.go#guard.guardedDial) (src: backend/internal/safehttp/safehttp.go#checkIP) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestGuardedDial_EveryResolvedAddressIsChecked) (test: backend/internal/safehttp/safehttp_ranges_test.go#TestClient_DoesNotFollowRedirects) (spec: DESIGN.md, section "Other protections")
20. Creating or editing a webhook is session-only, so no key can point the server at a new address. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
21. No webhook format carries the text of an internal note. A staff-only note is its own event, `ticket.note_added`, and the ticket service leaves the reply text out of the event for it, so the raw JSON format has none to send; `summarize` treats `ticket.note_added` as internal whatever the payload says and reads reply text only for a public reply, for the rendered formats; and a redelivery reads only a public reply's text again. (src: backend/internal/domain/ticket/service.go#Service.addReply) (src: backend/internal/server/notify/format.go#summarize) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.rebuild) (test: backend/internal/domain/ticket/internal_note_event_test.go#TestReplyEvent_InternalNoteBodyNeverLeavesTheServer) (test: backend/internal/server/notify/format_note_test.go#TestRenderNoteAdded_NeverCarriesABody) (test: backend/internal/server/notify/format_test.go#TestRender_InternalNoteBodyNeverLeavesTheServer) (spec: DESIGN.md, section "Other protections")
22. Every string in an MCP tool's answer is wrapped where it stands as `{"untrusted_text": …}`, empty strings included, unless its key has a rule and the value passes it: `id` and every `*_id` must be a UUID in its 36-character form, every `*_at` an RFC 3339 time, and a short list of other keys a value from the set or shape the server chooses. Object keys are never wrapped. So ticket text reaches an assistant marked as data. It is a marker, not a boundary. The wrapping runs on the marshalled bytes of every answer (`answer`); a refusal (`errResult`) is plain text, and the ticket refusal echoes the caller's identifier only when it has the shape of a UUID or tracking number. (src: backend/internal/mcp/untrusted.go#ruleFor) (src: backend/internal/mcp/untrusted.go#rewriteText) (src: backend/internal/mcp/server.go#answer) (src: backend/internal/mcp/server.go#notFoundFor) (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_WrapsAtAnyDepth) (test: backend/internal/mcp/untrusted_test.go#TestUntrusted_StructuralOnlyWhenTheValueIsTheServers) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
23. On both MCP transports the acting identity comes from each HTTP request; an SSE stream is bound to the account and credential that opened it, and a message to it from anyone else, or naming an unknown, missing or closed stream, is the one answer `403 forbidden` "session not available to this caller", so it cannot be used to learn which stream ids exist. (src: backend/internal/mcp/server.go#sseSessionIDs.ownedBy) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPSSE_SessionBoundToActor) (spec: DESIGN.md, section "MCP Interface")
24. A JSON request body on the API is capped at 1 MiB by the shared decoder, and every MCP request body at 1 MiB on both transports; over the cap is `413 request_too_large`. Uploads have their own limits ([[attachment-upload-and-storage]]), and `POST /api/v1/auth/oauth/token` caps its body at 64 KiB. (src: backend/internal/server/respond.go#refuseJSON) (src: backend/internal/mcp/server.go#limitBody) (src: backend/internal/server/respond.go#maxJSONBody) (src: backend/internal/mcp/server.go#MaxRequestBody) (test: backend/internal/server/protect_mcp_limits_test.go#TestMCPBodyLimit) (spec: DESIGN.md, section "MCP Interface")
25. Markdown is rendered in the browser through an allow-list of elements, attributes and URL schemes (`http`, `https`, `mailto`). (src: frontend/src/lib/markdownAllowList.ts#ALLOWED_PROTOCOLS) (test: frontend/src/lib/markdownAllowList.test.ts#"allows only http, https and mailto, and the 13 languages") (spec: DESIGN.md, section "Ticket text formatting")
26. The audit store fills the door and credential of an entry from the request's provenance, so no writer can forget it. The middleware only stamps the request context; the fill is in the audit store. An entry that names its own door keeps it; an entry that names none takes the context's (`server unlock` puts `cli` in the context at its root); with no provenance in the context the three columns are `NULL`, and a value the column checks would refuse is stored `NULL` rather than failing the write. Every audit write in the query files goes through `CreateAuditEntry` or through the three category-node delete statements that read the same provenance (`ProvenanceFromContext`), and a test counts those four `INSERT INTO audit_log` statements in the query files and requires each to name `via`, `credential_kind` and `credential_id`. (src: backend/internal/middleware/provenance.go#Provenance) (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/database/auditstore/auditstore.go#ProvenanceFromContext) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditInsertsNameProvenance) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
27. What the code does not recognise refuses, and an unreadable redirect allow-list fails closed. An unknown role is a requester (`KindOfRole`), and so is any session that is not fully signed in. A stored `mcp_connection_redirect_hosts` value that does not parse makes `GET /oauth/authorize` answer `302` to the help desk's own page `/connect?error=unavailable`, never to the client's `redirect_uri`, and setting no cookie, and makes `POST /oauth/register` answer `404 not_found`; a read of the setting that fails is a fault, and both answer `500 server_error` with no `Location` and no cookie. Either way the failure is logged with the setting's name and never its value (src: backend/internal/server/oauth_register.go#Server.redirectAllowList) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_AnUnreadableAllowListIs500) (test: backend/internal/server/oauth_faults_test.go#TestOAuth_ADamagedAllowListStaysUnavailable). An unreadable setting or scope while the viewer is built answers `500 internal_error` before the handler (src: backend/internal/middleware/viewer.go#BuildViewer). Two readers narrow instead: `levelsOf`, used by the `meView` answer (`GET /api/v1/me`, `PATCH /me/appearance` and `PATCH /me/email-preferences`; `can_choose_item`) and by `GET /api/v1/site` (the guest levels), and the copy-levels reader that `tickets.SetCopyLevels` installs, both through the `adminSvc` getters, which read a failure as off: a failed read shows a requester or copy recipient no items and a guest no type or item. The guest ticket submit reads its levels through `guestLevels`, one settings read for every key the viewer needs, and a failed read there answers `500 internal_error`. (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/domain/admin/service.go#Service.UsersShowItems) (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) (src: backend/internal/server/server.go#Server.levelsOf) (src: backend/internal/server/server.go#Server.handleGetSiteConfig) (src: backend/internal/server/viewer.go#Server.guestLevels) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_AllowListUnreadableFailsClosed) (spec: DESIGN.md, section "One rule per question: the viewer layer (1.3.0)")

28. A session that passed MFA but does not prove a second factor the account holds now (it proved none, or the factor it proved was replaced or removed) is restricted; an SSO sign-in and an account with no factor are never restricted: the session store recomputes this from the account's factors on every load, and `CleanupOnlyGate`, after the authenticators and before routing on `/api/` and before `RequireRole` on the MCP chain, answers it `403 mfa_cleanup_required` ("This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it.") on every route outside a fixed allow-list, matched on the method and the path chi routes on. The list: `GET /health`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/*`, `GET /api/v1/setup/status`, `GET /api/v1/me`, `POST /api/v1/me/sessions/end-unverified`, `POST /api/v1/auth/local/logout`, `POST /api/v1/auth/local/mfa/verify`, `POST /api/v1/auth/local/passkey/start`, `POST /api/v1/auth/local/passkey/finish`, and the guest routes `POST /api/v1/guest/tickets`, `GET /api/v1/guest/fields`, `POST /api/v1/guest/resend`, `GET /api/v1/guest/ticket`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, `GET` and `POST /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/*` (an entry ending `/*` admits every path that starts with the text before the `*`). No MCP route is on it. A first factor, a TOTP replacement or an own passkey removal deletes, in its transaction, every other session that is not SSO and does not prove a factor the account holds after the change, half-signed-in and legacy sessions included, so no other session is left restricted; a session whose stored payload does not decode is left alone. Machine credentials are never restricted. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
29. A signed-in requester's own replies on one ticket are counted per ticket, 20 an hour (`requesterReplyPerHour`, a constant), in the reply door that REST and MCP share, after the shape, the body rules and the identity checks and before anything is stored, so a refused reply spends nothing. Staff replies and copy recipients' replies are not charged this budget (a copy has its own). Over the budget the answer is `429 rate_limited` "too many attempts; please wait and try again" with `Retry-After`. (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_StaffAreNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_RefusedIsNotCharged)
30. A single sign-on identity takes over an existing local account by address only under one rule, the same for SAML and OIDC (`linkRefusal`): the account is a live, enabled person who is not an administrator and holds no SAML or OIDC subject. An administrator is never linked by address. A SAML-created account is a different case, a relink and not a link: a new NameID for a live, enabled SAML-created account replaces its subject on the identity provider's word, by address, for any non-administrator and for an administrator who has no password (the trust DESIGN states under "SAML (Optional, Off by Default)", step 2). The one exception is an administrator who has a password (`relinkNeedsLocalProof`): nothing is written until that administrator signs in locally with the password and confirms. Otherwise an account bound to either provider is moved only by an administrator's clear-binding action. (src: backend/internal/domain/user/federation.go#linkRefusal) (src: backend/internal/domain/user/federation.go#relinkNeedsLocalProof) (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn) (test: backend/internal/server/handler_saml_link_local_test.go#TestSAMLSignIn_LocalAccountsThatCannotBeLinkedAreRefusedByReason) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity") (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
31. A client-credentials access token verifies with HS256 only; a token whose header names another algorithm is refused whatever its signature. (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (test: backend/internal/domain/auth/oauth_signing_method_test.go#TestVerifyAccessToken_OnlyTheIssuedMethod) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
32. A custom field marked staff only does not exist for anyone who is not staff or an administrator: a requester, a copy recipient at any tier and a guest are sent neither its definition, its name, its id nor a value it holds, on any route or tool (`GET /api/v1/tickets/fields`, `GET /api/v1/tickets/{id}/custom-fields`, MCP `list_ticket_fields` and `get_ticket`), and that includes a value the ticket still holds on a field that is deactivated, detached or reached by reclassifying the ticket. `customfield.Readable` states the rule and is asked first by `ValuesFor` and `creationFields`; `FormFieldsFor` (through `shownOnForm`), `CopyValues` and `GuestFields` test `FieldDef.StaffOnly` themselves, to the same effect, so a change to the rule is made in all five places. The one other place a field's name appears, the `custom_field_changed` entry of a ticket's audit feed, is staff only. A guest is offered only fields an administrator switched on for guests, and `GuestFields` leaves a staff-only field out whatever the attachment says; the service refuses `visible_to_guests` on a staff-only field and refuses to make a field staff only while any place offers it to guests. A value a requester sends for such a field at creation is dropped with the reason `not_on_ticket`, the answer for an id that names no field, so the reason does not say the id is one. (src: backend/internal/domain/customfield/viewer_rules.go#Readable) (src: backend/internal/domain/customfield/viewer_rules.go#shownOnForm) (src: backend/internal/domain/customfield/service.go#Service.GuestFields) (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestReadable) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestValuesFor_StaffOnlyHiddenFromRequesterAndCC) (test: backend/internal/domain/customfield/service_staffonly_test.go#TestStaffOnly_RefusedWhileOfferedToGuests) (test: backend/internal/server/handler_custom_fields_staffonly_test.go#TestStaffOnly_RequesterNeverSeesIt) (spec: DESIGN.md, section "Who sees a field")

> [!question] DESIGN "Who sees a field" says `FormFieldsFor`, `ValuesFor`, `creationFields` and `CopyValues` all ask `customfield.Readable`. In the code only `ValuesFor` and `creationFields` do; `FormFieldsFor` (through `shownOnForm`), `CopyValues` and `GuestFields` test `StaffOnly` inline. This rule states the code. Should the code route them through `Readable`, or DESIGN be reworded? (src: backend/internal/domain/customfield/viewer_rules.go#shownOnForm) (src: backend/internal/domain/customfield/service.go#Service.CopyValues) (spec: DESIGN.md, section "Who sees a field")

33. A key sent as `Idempotency-Key` (REST `POST /api/v1/tickets` and `POST /api/v1/tickets/{id}/replies`) or `idempotency_key` (MCP `create_ticket` and `add_reply`) belongs to the account the request acts as and to the door (`tickets.create`, `tickets.reply`, `mcp.create_ticket`, `mcp.add_reply`): the table `idempotency_keys` has the primary key `(user_id, scope, key)`, so another account sending the same key makes its own ticket and never learns that the key exists, and a session and an API key of one account share it. No other route or tool reads a key, and the guest routes take none (a guest has no account to scope it to). A replay is answered only while the caller may still open the ticket (a ticket they may no longer open answers `404`, as a read would; for a reply, while the caller may still read the reply), and the same key with a different request is `422 idempotency_key_reused` on REST and the same refusal as a tool error on MCP. See [[api-conventions]]. (src: backend/internal/server/doors.go#Server.lookupKey) (src: backend/internal/domain/ticket/idempotency.go#ScopeCreate) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:27) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_OtherAccountSameKeyMakesItsOwn) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplayOfATicketTheCallerCanNoLongerOpenIs404) (spec: DESIGN.md, section "Idempotency-Key (1.3.0)")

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
| A18 | An identity provider (OIDC or SAML) asserts an address to adopt a federated or administrator account | the link rule (rule 30) | `handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere`; `handler_oidc_test.go#TestOIDCCallback_DoesNotLinkOntoAdmin` (the administrator account) |
| A19 | A rate counter's outage is used to brute force sign-in | limits fail closed | `handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed` |
| A20 | An unreachable scanner lets malware through as "clean" | cannot scan is not clean | `antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning` |
| A21 | A new route or tool is added without anyone deciding who may call it | route policy table, parity matrix | `route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`, `parity_rest_test.go#TestParityMatrix_REST` |
| A22 | A forwarded consent link is approved by someone else's browser | the binding cookie (`__Host-ghd_connect` on an `https` install, `ghd_connect` otherwise) | `handler_connect_test.go#TestConsent_OtherBrowserRefused` (the request, approve and deny refused from a browser without the binding cookie) |
| A23 | Someone who signed in with the password alone, before the owner added a second factor (or with a factor the owner has since replaced or removed), keeps using that session | the first factor, replacement or removal ends such sessions in its transaction; a session restricted at load reaches only the cleanup screen. A request already in flight when the first factor lands is the residual case: [[accepted-risks]] AR-37 | `handler_mfa_instance_off_test.go#TestSecondStep_AHoldersPasswordSessionFromBeforeIsRestrictedOnce`; `factor_change_test.go#TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO` |
| A24 | An identity provider asserts a new NameID for the address of a SAML-created administrator who has a password | the relink waits for that password, signed in locally by the ordinary form | `handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn`; `handler_saml_relink_test.go#TestSAMLRelink_SSOSessionIsNotAProof` |
| A25 | A forged access token names another HMAC algorithm or `none` | HS256 only | `oauth_signing_method_test.go#TestVerifyAccessToken_OnlyTheIssuedMethod` |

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
| Spoofing | server-side sessions with rotation and epoch; hashed bearer secrets; PKCE; spent SAML hand-overs; verified OIDC email; sign-in throttles keyed on the typed address; MFA and passkeys, asked of every account that holds one; restricted sessions |
| Tampering | strict JSON bodies; origin guard; settings writable only by a session (30 keys need step-up); append-only replies; webhook V2 signatures |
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

Admin → Security warnings (`GET /api/v1/admin/security-warnings`) lists what the server
believes is unsafe in the current configuration; among its entries are refused origins,
example secrets, the attachment directory's state, `TRUSTED_PROXIES` not set, MCP connections
that need `https`, and the state of secrets at rest. See [[settings]].

## Configuration

`BASE_URL` (origin guard, cookie `Secure`, HSTS), `TRUSTED_PROXIES`, `JWT_SECRET`,
`SESSION_SECRET`, `SETUP_TOKEN`, `AUTH_RATE_LIMIT_PER_MINUTE`, `ACTOR_RATE_LIMIT_PER_MINUTE`,
`OAUTH_RATE_LIMIT_PER_MINUTE` and `CLAMAV_ADDR` in [[env-vars]]; `ticket_scope_enforced`,
`mfa_*`, `saml_*`, `oidc_*`, `mcp_enabled`, `mcp_connections_enabled`,
`mcp_connection_redirect_hosts`, `guest_submission_enabled`, `guest_cc_enabled`,
`ticket_cc_enabled`, `ticket_cc_attachments_enabled`, `users_show_items`, `guests_show_types`,
`guests_show_items` and the attachment policy keys in [[settings-keys]]. Of the 78 settings keys,
29 need a fresh proof to change, 3 only the server writes, and 46 a session may change (five of
the 78 are write-only secrets). (src: backend/internal/domain/admin/settings.go#StepUpKeys)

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

- The three administrator deletes of connections ask for a fresh proof, while DESIGN's rule says actions that only remove someone else's access never ask. That disagreement between DESIGN's rule and DESIGN's own list is recorded once, at [[fresh-proof-reauth#Security notes]].

