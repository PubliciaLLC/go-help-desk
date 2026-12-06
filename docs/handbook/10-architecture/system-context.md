---
title: System context
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/internal/server/rootmux.go
  - backend/internal/antivirus/**
  - backend/internal/reputation/**
  - backend/internal/updatecheck/**
  - docker/docker-compose.yml
design_sections:
  - Tech Stack
  - MCP Interface
  - One request policy
migrations: []
openapi_tags: []
aliases: [C4 context, containers]
---
# System context

Go Help Desk is one Go process that serves a REST API, an MCP endpoint, the OAuth endpoints MCP clients use to connect, and the built React single-page application, all from one port. It keeps every piece of state in one PostgreSQL database plus one directory of attachment files, and it talks outward to a mail server, an optional virus scanner, optional hash-reputation services, webhook targets, identity providers and one release feed. This note names every party the system talks to, in which direction, over what, and who starts the conversation. It is the first note a rebuilder reads.

**Spec:** `DESIGN.md`, sections "Tech Stack", "MCP Interface" and "One request policy". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the system boundary (C4 level 1) and the containers inside it (C4 level 2): the application process, the database, the attachment directory, the optional ClamAV container; every inbound surface and every outbound integration.
Out: how the process starts and which goroutines it runs ([[runtime-and-processes]]); the path one request takes ([[request-lifecycle]]); the package structure ([[layering-and-dependencies]]); the threat model and trust boundaries ([[threat-model]]); the compose files in detail ([[docker-and-compose]]).

## Concepts

- [[glossary#MCP]]: the Model Context Protocol surface AI clients call at `/mcp`.
- [[glossary#MCP connection]]: an AI client connected by OAuth authorisation code with PKCE, through `/oauth/*` and `/.well-known/*`.
- [[glossary#Machine credential]]: an API key or an OAuth client; it reaches `/api/` and `/mcp`.
- [[glossary#Outbox]]: the table every notification is queued in before a worker sends it.
- [[glossary#Scanner]] and [[glossary#Reputation]]: the two optional outbound checks on uploaded files.
- [[glossary#SSO]], [[glossary#SAML]], [[glossary#OIDC]]: the identity providers the server fetches metadata from and accepts sign-ins from.
- [[glossary#Webhook]]: an outbound HTTP POST to an administrator-configured URL.
- [[glossary#Trusted proxies]]: the reverse proxies whose `X-Forwarded-For` the server believes.

## Data

| Store | Role here | Data note |
|---|---|---|
| PostgreSQL database (all 46 tables) | every piece of durable state, including sessions, rate-limit counters, the notification outbox and settings | [[erd-overview]] |
| Attachment directory (`ATTACHMENT_DIR`, default `/data/attachments`) | uploaded file bytes; the rows that describe them are in the database | [[data-attachments]] |
| Embedded files in the binary | the SQL migrations and the built SPA; read only | [[runtime-and-processes]] |

## Rules

1. One process serves everything on one TCP port (`HTTP_PORT`, default 8080): `/api/` and `/health` go to the chi API router, `/mcp` and `/mcp/` to the guarded MCP handler, `/.well-known/` and `/oauth/` to the OAuth router, and every other path to the SPA handler. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/config/config.go#Config.HTTPPort) (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths)
2. The process speaks plain HTTP only; it never terminates TLS. HTTPS is a reverse proxy's job, and the server learns it is behind HTTPS only from `BASE_URL`'s scheme (secure cookies and HSTS). (src: backend/cmd/server/main.go#run) (src: backend/internal/server/security_headers.go#securityHeaders)
3. PostgreSQL is the only database and holds all durable state: the schema is migrated at every start from SQL files embedded in the binary, before the connection pool opens. (src: backend/internal/database/migrate.go#MigrateReport) (spec: DESIGN.md, section "Tech Stack")
4. The browser loads the SPA from the same origin as the API, and the API refuses any request whose `Origin` header is present and is not `BASE_URL`'s origin (a request with no `Origin` passes this check), so the SPA and the API must be served from the address in `BASE_URL`. (src: backend/internal/server/origin_guard.go#originGuard) (spec: DESIGN.md, section "One request policy")
5. AI clients reach `/mcp` (Streamable HTTP, stateless, no server-side session) or `/mcp/sse` plus `/mcp/message` (SSE transport); both are behind the same authentication as `/api/`, plus MCP connection tokens. (src: backend/internal/mcp/server.go#Server.Handler) (src: backend/internal/server/server.go#Server.ProtectMCP) (spec: DESIGN.md, section "MCP Interface")
6. MCP clients connect through the OAuth endpoints at the root (`/.well-known/oauth-protected-resource`, `/.well-known/oauth-authorization-server`, `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke`); these read no session cookie and allow any origin by CORS, except authorize. (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) The protected-resource metadata is also served at `/.well-known/oauth-protected-resource/mcp`, `/.well-known/oauth-protected-resource/mcp/` and `/.well-known/oauth-protected-resource/mcp/sse`. The client-credentials token endpoint is not at the root: it is `POST /api/v1/auth/oauth/token` on the API router (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken).
7. Outbound mail goes to one SMTP server named by `SMTP_HOST` and `SMTP_PORT`. Notification mail is never sent on the request, only by the outbox worker. The one exception is the administrator's template test (`POST /api/v1/admin/email-templates/{name}/test`), which sends one mail to the caller's own address synchronously. (src: backend/internal/server/notify/email.go#NewEmailDispatcher) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendTest) (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/cmd/server/main.go#run)
8. Uploaded files are scanned by a ClamAV daemon only when a scanner address is set (the saved `attachment_scan_address` setting wins over `CLAMAV_ADDR`); the address is `tcp://host:port` or `unix:///path`. (src: backend/internal/antivirus/antivirus.go#New) (src: backend/cmd/server/main.go#emitScanWarning)
9. Hash-reputation lookups go to up to four public services, each switched on by a setting: CIRCL hashlookup, VirusTotal, MetaDefender and PolySwarm. (src: backend/internal/reputation/circl.go#NewCIRCL) (src: backend/internal/reputation/virustotal.go#NewVirusTotal) (src: backend/internal/reputation/metadefender.go#NewMetaDefender) (src: backend/internal/reputation/polyswarm.go#NewPolySwarm)
10. Webhooks are outbound HTTP POSTs to administrator-configured `http://` or `https://` URLs, sent by the outbox worker through the SSRF-guarded HTTP client. The URL is checked with `safehttp.ValidateURL` when the webhook is created or updated. (src: backend/internal/server/notify/webhook.go#NewWebhookDispatcher) (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook)
11. The server fetches SAML IdP metadata (at start, on save and hourly), fetches OIDC discovery documents and keys, and sends the OIDC authorisation code to the provider's token endpoint to exchange it; both IdPs post or redirect the browser back to `/api/v1/auth/saml/acs` and `/api/v1/auth/oidc/callback`. (src: backend/internal/server/server.go#Server.RefreshSAML) (src: backend/internal/server/server.go#Server.InitOIDC) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange) (src: backend/internal/server/routes.go#Server.authRouter)
12. The opt-in update check asks the GitHub releases API for the latest release at most once every seven days, and only while `update_check_enabled` is on. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/updatecheck/updatecheck.go#Interval)

## Edge cases

1. `/mcp` without a trailing slash: it is registered as well as `/mcp/`, so the client gets the MCP chain's answer (401 without credentials) and not the mux's 307 redirect. (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths) (test: backend/internal/server/handler_mcp_test.go#TestProtectMCP_UnauthenticatedSaysUnauthorized)
2. A path under `/api/`, `/mcp/`, `/oauth/` or `/.well-known/` that reaches the SPA handler is answered 404 and never with `index.html`. The 404 is Go's plain-text `404 page not found`, not the JSON envelope. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths) (test: backend/internal/server/oauth_review_test.go#TestRootMux_AwkwardPathsNeverReachSPAOrAPI)
3. No scanner address is configured: uploads are accepted unscanned and the server logs a warning at every start. (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)

## Flows

```mermaid
flowchart LR
    browser["Browser: staff, requesters, guests"]
    ai["AI client: MCP"]
    script["Script or integration: API key, OAuth client"]
    proxy["Reverse proxy, TLS (operator's)"]
    app["Go Help Desk process: one binary, one port"]
    db[("PostgreSQL")]
    files[("Attachment directory")]
    clam["ClamAV daemon (optional)"]
    smtp["SMTP server"]
    rep["Reputation APIs: CIRCL, VirusTotal, MetaDefender, PolySwarm (optional)"]
    hooks["Webhook targets"]
    idp["SAML / OIDC identity providers"]
    gh["GitHub releases API (opt-in)"]
    browser -->|HTTPS| proxy
    ai -->|HTTPS| proxy
    script -->|HTTPS| proxy
    proxy -->|HTTP| app
    app -->|SQL| db
    app -->|file I/O| files
    app -->|clamd INSTREAM over TCP or unix socket| clam
    app -->|"SMTP (also the admin test mail, sent from a request)"| smtp
    app -->|HTTPS GET| rep
    app -->|"HTTP or HTTPS POST"| hooks
    app -->|"HTTPS: metadata, discovery, keys, code exchange"| idp
    idp -.->|browser redirect or POST back| browser
    app -->|HTTPS GET| gh
```

System context (C4 level 1): who calls the process and whom it calls. The reverse proxy is optional and outside the product. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/cmd/server/main.go#run)

```mermaid
flowchart TB
    subgraph process["Go Help Desk process"]
        mux["Root ServeMux"]
        api["/api/ and /health: chi router + middleware"]
        mcp["/mcp, /mcp/: ProtectMCP + MCP handler"]
        oauth["/.well-known/, /oauth/: OAuth router"]
        spa["Everything else: SPA handler (embedded files)"]
        svc["Domain services"]
        stores["Database stores (sqlc)"]
        workers["Background goroutines: outbox worker, sweeps"]
        mux --> api
        mux --> mcp
        mux --> oauth
        mux --> spa
        api --> svc
        mcp --> svc
        oauth --> svc
        svc --> stores
        workers --> stores
    end
    stores --> pg[("PostgreSQL")]
```

Containers inside the process (C4 level 2). The MCP tools call the same `Server` doors the REST handlers call. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/cmd/server/main.go#run)

## Interfaces

### REST

All REST routes live under `/api/v1/` plus `GET /health`; the route list is in [[route-map]]. `GET /health` answers `200 {"status":"ok"}`. Its handler touches no database, but `/health` sits on the `/api/` chain, so a session cookie or key on the request is still looked up before the handler (see [[request-lifecycle]] rule 2). (src: backend/internal/server/server.go#Server.handleHealth)

### MCP tools

Served at `/mcp` (Streamable HTTP), `/mcp/sse` and `/mcp/message` (SSE). The tool list is in [[mcp-tools]].

### UI

The SPA is built from `frontend/` and embedded in the binary; see [[frontend-architecture]].

## Configuration

| Variable | Effect on the system context | Note |
|---|---|---|
| `HTTP_PORT` | the one listening port, default 8080 | [[env-vars]] |
| `BASE_URL` | the one accepted browser origin, the link host in mail, cookie `Secure` and HSTS, the passkey relying party, the MCP issuer | [[env-vars]] |
| `DATABASE_URL` | the PostgreSQL server | [[env-vars]] |
| `ATTACHMENT_DIR` | the attachment directory, default `/data/attachments` | [[env-vars]] |
| `CLAMAV_ADDR` | the scanner, unless the saved setting overrides it | [[env-vars]] |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | the mail server | [[env-vars]] |
| `TRUSTED_PROXIES` | which connecting addresses are proxies whose `X-Forwarded-For` is believed | [[env-vars]] |

Settings that switch an integration on or off at run time: `mcp_enabled`, `update_check_enabled`, the reputation provider switches and keys, `attachment_scan_address`; see [[settings-keys]].

## Events and audit

Not applicable: this note describes the boundary. Events leave the process only through the outbox worker (mail and webhooks); see [[events-and-outbox]].

## Security notes

- The API router and the MCP chain sit behind the origin guard. The OAuth router does not: it reads no cookie, so a foreign origin can borrow nothing there. The SPA handler does not either; it serves embedded files and the `index.html` shell, whose head block carries the site name and icon. (src: backend/internal/server/handler_site_icon.go#Server.ShellHead) See [[request-policy]].
- Outbound webhook calls go through the SSRF guard; see [[ssrf-and-outbound]]. No other outbound call does: the SAML and OIDC calls, the reputation lookups and the release feed use ordinary HTTP clients. Timeouts: webhook 10 s, release feed 10 s, SAML metadata and OIDC discovery 15 s, CIRCL 3 s, the other reputation calls 15 s, SMTP 20 s. (src: backend/internal/safehttp/safehttp.go#Client) (src: backend/internal/updatecheck/updatecheck.go#DefaultTimeout) (src: backend/internal/domain/auth/saml.go#metadataFetchTimeout) (src: backend/internal/reputation/circl.go#clTimeout) (src: backend/internal/server/notify/email.go#smtpTimeout)
- In the compose stack ClamAV sits on its own network, so it cannot reach the database. (src: docker/docker-compose.yml:4)
- The trust boundaries and threats are in [[threat-model]].

## Tests that pin it

- `backend/internal/server/oauth_server_test.go#TestRootMux_Paths`: each root path reaches the handler named above.
- `backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths`: the SPA never answers an API, MCP or OAuth path.
- `backend/cmd/server/scanwarning_test.go#TestScanningOffWarning`: the start-up warning when no scanner is set.

## Rebuild checklist

- [ ] C1 n/a: no single table; the data store is listed with a link to [[erd-overview]]
- [ ] C2 the root paths are listed; the full route list is [[route-map]]
- [ ] C3 the MCP surface is named; tools are [[mcp-tools]]
- [ ] C4 the environment variables that shape the boundary are listed
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: events are [[events-and-outbox]]
- [ ] C7 n/a: the UI is [[frontend-architecture]]
- [ ] C8 pinning tests named
- [ ] C9 n/a: no ADR decides the boundary
- [ ] C10 open questions flagged
- [ ] C11 every party, direction and protocol is stated here
- [ ] Architecture: a rebuild produces one binary that answers `/api/`, `/health`, `/mcp`, `/mcp/`, `/.well-known/`, `/oauth/` and the SPA on one port; `curl -i http://host:8080/mcp` answers 401 (not 307); `GET /health` answers `{"status":"ok"}`.

## Open questions

> [!question] `GET /health` answers 200 without checking the database, so a container whose database is gone still reports healthy. Is that the intended meaning of the health check? (src: backend/internal/server/server.go#Server.handleHealth)
