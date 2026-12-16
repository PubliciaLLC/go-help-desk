---
title: Product and scope
type: note
area: overview
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/args.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/spa.go
  - backend/internal/ui/**
  - backend/internal/domain/plugin/**
  - backend/internal/server/handler_admin_plugins.go
  - backend/internal/domain/capability/tools.go
  - backend/go.mod
  - backend/Dockerfile
  - docker/docker-compose.yml
design_sections:
  - Overview
  - Versioning Roadmap
  - Tech Stack
  - Users & Roles
  - Plugin Infrastructure (v2)
  - MCP hardening (1.3.0)
migrations: []
openapi_tags: []
aliases: [product scope, v1 scope, what the product is]
---
# Product and scope

Go Help Desk is an open-source, self-hosted help desk for one organisation. People file
tickets, staff work them, and administrators configure the instance. It is reached through a
browser, a REST API and an MCP interface for AI assistants. This note says what the product
is, who it is for, what version 1 holds, what is deferred to later versions, and what is
deliberately not built. A rebuilder uses it to draw the outer boundary before reading any
feature chapter.

**Spec:** `DESIGN.md`, sections "Overview", "Versioning Roadmap" and "Tech Stack", and the
founding answers in `docs/design-questions.md`. This note maps the spec to the code and states
what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the product's purpose and audience, its technology choices, the surfaces it exposes and how
the root mux divides them, the v1 feature boundary and where each part is documented, the later
versions, and the explicit non-goals.

Out: who may do what inside the product ([[personas-and-roles]]); how a caller proves who it
is ([[authn-overview]]); the threats and controls ([[threat-model]]); the runtime processes,
start-up order and container layout ([[system-context]], [[runtime-and-processes]],
[[docker-and-compose]]).

## Concepts

- **Instance**: one deployment, one organisation, one database. There is no tenant column: a search of the migrations and queries for "tenant" finds nothing.
- **Ticket**: the unit of work. See [[glossary#Ticket]].
- **CTI**: the Category, Type and Item tree every ticket is filed under. See [[glossary#CTI]].
- **Requester**: the person a ticket is for; the `user` role. See [[glossary#Requester]].
- **Staff** and **administrator**: the two working roles. See [[glossary#Staff]] and [[glossary#Administrator]].
- **Guest**: an anonymous person who filed a ticket by email address, when the instance allows it. See [[glossary#Guest]].
- **Copy recipient**: a person copied on a ticket by email address, new in 1.3.0. The roadmap row does not name it; the feature ships. See [[copy-recipients]].
- **MCP**: the Model Context Protocol interface that lets an AI assistant act for a person. See [[glossary#MCP]].
- **Door**: the entry point a request came through (web, API, MCP, guest, system, cli). See [[glossary#Door]].

## Data

Not applicable: this note draws the product boundary and owns no table. The schema is in
[[erd-overview]]. One table is worth naming here because it looks like a feature and is not:
`plugins` exists since migration 000001, and no Go code reads or writes it (rule 11).

## Rules

1. The product serves one organisation per instance; multi-tenancy and SaaS are v4. (spec: DESIGN.md, section "Versioning Roadmap") (doc: docs/design-questions.md, section "3. Multi-tenancy")
2. The backend is Go, compiled to a single binary that serves the REST API, the MCP endpoints, the OAuth endpoints and the React single-page app from one listener. The port is `HTTP_PORT`, default `8080`. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/config/config.go#Config) (src: backend/cmd/server/main.go#run) (spec: DESIGN.md, section "Tech Stack")
3. The same binary runs seven console subcommands: `reset-factors`, `unlock`, `prepare-reply-search`, `rotate-secrets`, `adopt-secrets-key`, `unseal-secrets` and `email-twins` (run before the upgrade to 1.3.0: a read-only listing of accounts that share an address in different capitals, and `rename` and `retire`, each a dry run unless `--confirm` is given, that resolve a pair). Each is handled in `main` before `run` starts anything; the three secrets commands share one dispatch (`secretsCommand`). Any other first argument prints a message naming the commands and exits with status 2, so a mistyped container command never starts a server. The commands are described in [[cli-subcommands]]. (src: backend/cmd/server/args.go#serverSubcommands) (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/secrets.go#secretsSubcommands) (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/main.go#main) (test: backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand) (test: backend/cmd/server/args_test.go#TestServerArgsProblem) (test: backend/cmd/server/args_test.go#TestServerArgs_KnowsSecretsSubcommands) (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
4. The React app is built with Vite and embedded in the Go binary with `//go:embed dist`, so the API and the app share one origin. The Docker build runs `npm run build` and copies `frontend/dist` over `backend/internal/ui/dist`. A fresh checkout holds only a placeholder `index.html` there, which says the frontend is not built, so `go build` and `go test` work before any frontend build. (src: backend/internal/ui/ui.go#FS) (src: backend/Dockerfile:44) (src: backend/Dockerfile:69) (spec: DESIGN.md, section "Tech Stack")
5. The database is PostgreSQL. DESIGN gives the reasons: JSONB, native full-text search, row-level security as a future multi-tenancy tool, and managed hosting. In the code JSONB holds settings values, audit before and after images, custom-field select options and outbox and delivery events; custom-field values are `TEXT`. Full-text search is `tsvector` columns on tickets and replies. No migration enables row-level security or creates a policy. The compose file runs `postgres:17-alpine`, and a migration comment names 17 as the supported minimum. (src: backend/internal/database/migrations/000001_init.up.sql:294) (src: backend/internal/database/migrations/000009_custom_fields.up.sql:28) (src: backend/internal/database/migrations/000014_ticket_search.up.sql:7) (src: backend/internal/database/migrations/000056_ticket_source_channel.up.sql:18) (src: docker/docker-compose.yml:9) (spec: DESIGN.md, section "Tech Stack")
6. Deployment is Docker with `docker-compose`. The file defines four services: `db` (Postgres, published on `127.0.0.1:5432` only), `app`, `attachments-init` (a one-shot root container that makes `./data/attachments` writable by uid 100, gid 101) and `clamav`, which only starts under the `antivirus` profile. DESIGN's row says "Go app + Postgres"; ClamAV is opt-in: scanning happens only when a scanner address is set, and the saved `attachment_scan_address` setting wins over `CLAMAV_ADDR` (see [[system-context]] rule 19). Kubernetes is the v4 upgrade path. (src: docker/docker-compose.yml:8) (src: docker/docker-compose.yml:22) (src: docker/docker-compose.yml:33) (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:60) (src: docker/docker-compose.yml:113) (spec: DESIGN.md, section "Tech Stack") (doc: docs/design-questions.md, section "9. Deployment target")
7. The root mux sends `/mcp` and `/mcp/` to the MCP handler, `/api/` and `/health` to the API router, `/.well-known/` and `/oauth/` to the OAuth handler, and everything else to the single-page app. `/mcp` is registered as well as `/mcp/` because the mux would otherwise answer `/mcp` with a 307 before any handler or authentication runs. In production `main` passes the handler `ProtectMCP` wrapped, because the mux sits outside the API's middleware chain. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths) (test: backend/internal/server/factor_routes_session_only_test.go#TestFactorRoutes_NoAPIRouteIsReachableOnMCP)
8. The API router holds `GET /health` and everything under `/api/v1`, and nothing else. `GET /health` needs no credential and answers `200` with `{"status":"ok"}`. An unknown path or a wrong method under the router answers in the JSON error envelope. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.handleHealth) (spec: DESIGN.md, section "REST API")
9. The single-page app handler answers 404 for any path under `/api/`, `/mcp/`, `/oauth/` or `/.well-known/`, so those prefixes are never answered with the app shell. It also answers 404, before its shell fallback and whether or not the file exists, for any path with an element that starts with a dot and for a file of a restricted kind: the extensions `.env .pem .key .crt .p12 .pfx .sql .db .sqlite .sqlite3 .bak .log .map .zip .gz`, the names `id_rsa id_dsa id_ecdsa id_ed25519 dockerfile .htpasswd compose.yml compose.yaml` (compared in lower case), and any `docker-compose*.yml` or `docker-compose*.yaml`. Any other path that is not a file in the build is answered with the shell, so client-side routes work. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/spa.go#restrictedRequest) (src: backend/internal/ui/restricted.go#RestrictedFile) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_ServesOrdinaryPaths)
10. A build that holds a dotfile, a file with an underscore-prefixed path element or a file of a restricted kind fails a test, so a source map or a key cannot ship inside the binary by accident. (src: backend/internal/ui/restricted.go#RestrictedFile) (test: backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable) (test: backend/internal/ui/restricted_test.go#TestBadEmbedPathCatchesRestrictedNames)
11. The plugin system is a v2 feature and does not work in 1.x. At start-up `main` builds an empty registry and hands it to the server; no non-test code calls `Register`, so the list `GET /api/v1/admin/plugins` answers is always `[]`. `PATCH /api/v1/admin/plugins/{id}` answers `404 not_found` for every id once its body decodes; the body is read first, so a body the JSON decoder refuses (an empty one is `400 bad_request` "a JSON body is required") is answered `400` before any id is looked up. `POST` (after the session-only check) and `DELETE` answer `501 not_implemented`. The registry's `Dispatch` is never called from the notification chain, so no event reaches a plugin. Enabled state lives in memory only. The `plugins` table and its generated queries have no caller. There is no admin page: the frontend source never requests `/admin/plugins`. (src: backend/internal/domain/plugin/registry.go#NewRegistry) (src: backend/internal/domain/plugin/registry.go#registry.Dispatch) (src: backend/internal/server/handler_admin_plugins.go#Server.handleListPlugins) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin) (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) (src: backend/internal/server/respond.go#handleError) (src: backend/queries/plugins.sql:1) (spec: DESIGN.md, section "Versioning Roadmap") (spec: DESIGN.md, section "Plugin Infrastructure (v2)"). The route detail is in [[plugins-stub]].
12. `POST /api/v1/admin/plugins` is session-only; `PATCH` and `DELETE` on `/api/v1/admin/plugins/{id}` stay machine-writable (a key with `plugins:write`), and `GET` takes `plugins:read`. The route comment gives the reason: "Installing is a standing change to what the server runs. Enabling and removing stay machine-writable for now (R-16, the owner's call)." The routes are in the OpenAPI contract and in the route-policy table, so a rebuild that leaves them out fails those tests. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/route_rules_test.go#TestRoutes_SessionOnlyRefuseAKeyHoldingEveryScope)
13. Version 1 holds: core ticketing (KPI reports, linked tickets, follow-ups from Closed tickets, auto-assignment, optional SLA tracking with breach and at-risk alerts); local, SAML and OIDC sign-in; self-service signup; guest submission; MFA by TOTP or passkey; custom fields; CTI-linked group management; canned responses; full-text search in Postgres; attachments with malware scanning and hash-reputation lookup; an admin audit view with retention; the REST API; the MCP interface; email and webhook notifications delivered through a database outbox, with Slack, Teams, Discord and JIRA payload formats, per-hook ticket filters and, for the three chat formats, per-event message layouts; Docker deployment. The table "Where each part of version 1 is written down" below maps each to its chapter. (src: backend/internal/server/notify/format.go#FormatSlack) (src: backend/internal/server/notify/format.go#FormatJIRA) (spec: DESIGN.md, section "Versioning Roadmap")
14. Custom fields, CTI-linked group management, canned responses and full-text search were built ahead of their original schedule and are shipped as part of v1. (spec: DESIGN.md, section "Versioning Roadmap") (doc: docs/design-questions.md, section "1. Ticket scope")
15. The part of the plugin idea kept in v1 is chat and ITSM notifications, which ship as webhook payload formats: `raw`, `slack`, `teams`, `discord` and `jira`. (src: backend/internal/database/migrations/000026_webhook_payload_format.up.sql:12) (spec: DESIGN.md, section "Versioning Roadmap")
16. The built-in roles are fixed at three (`admin`, `staff`, `user`), enforced by a CHECK on `users.role` and by the `Role` type; custom admin-defined roles are v3. (src: backend/internal/database/migrations/000001_init.up.sql:14) (src: backend/internal/domain/user/user.go#RoleAdmin) (spec: DESIGN.md, section "Users & Roles")
17. MCP mirrors the person: an assistant does over MCP what its person can do on the web, and nothing more. There are eleven tools: `get_ticket`, `list_tickets`, `list_attachments`, `list_categories`, `list_statuses`, `list_ticket_fields`, `create_ticket`, `add_reply`, `create_follow_up`, `assign_ticket` and `update_ticket_status`. Each names the capability it mirrors in `ToolCaps` and the scope a machine credential needs in `ToolScopes` (`tickets:read` for the six reads, `tickets:write` for the five writes). A caller is listed only the tools it could call: a requester nine (not `assign_ticket` or `update_ticket_status`), a credential with `tickets:read` only six, staff and administrators eleven. (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/tools.go#ToolScopes) (src: backend/internal/domain/capability/capability.go#Rule.MCP) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
18. A capability row that is reachable for a requester, copy recipient, staff member or administrator and has no tool must say why in `Rule.Why`; such rows are declared narrowings, not gaps. The rows without a tool include `tags.list`, `ticket.tags`, `ticket.followers.read` and `.write`, `ticket.priority`, `ticket.reclassify`, `ticket.links.write`, `fields.values.write`, `ticket.attach`, `ticket.history`, `ticket.audit`, `people.lookup`, `dashboard`, `reports.kpi` and the `admin.*` rows. DESIGN's list also names downloads and resolution notes: there is no download tool because `list_attachments` returns metadata only. (src: backend/internal/domain/capability/capability.go#Rule.Why) (src: backend/internal/domain/capability/table.go#buildTable) (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
19. MCP speaks two transports from one handler: Streamable HTTP at `/mcp` (and `/mcp/`, the URL the 1.2 documentation gave), stateless, and the deprecated HTTP+SSE transport at `/mcp/sse` and `/mcp/message`, kept so existing client configurations work. The server advertises tools only: `resources/list` and `prompts/list` (and the other resource and prompt methods) answer JSON-RPC `-32601`, method not found. (src: backend/internal/mcp/server.go#Server.Handler) (test: backend/internal/server/mcp_doors_test.go#TestMCP_ResourcesAndPromptsStillUnsupported) (spec: DESIGN.md, section "MCP Interface")
20. An administrator can turn MCP off with the `mcp_enabled` setting, which is on when absent. Off, every MCP request answers `404 not_found` ("MCP is turned off on this help desk") after the origin check and before authentication, whatever the credential; a failed read of the setting answers `500 internal_error`. Turning it off revokes nothing: sessions, keys and OAuth clients stay valid for the REST API. A connection token (`ghd_at_`) is accepted on `/mcp` only, and only while `mcp_connections_enabled` is on; see [[mcp-connections]]. (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/domain/admin/settings.go#KeyMCPEnabled) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPOffIsNotFoundForEveryCaller)
21. Settings are a closed set of 78 keys: 29 that need fresh proof (step-up), 3 that only the server writes and 46 that a signed-in session may write. Five of the keys hold write-only secrets. The counts come from `KnownKeys`, `StepUpKeys`, `ServerKeptKeys` and `SecretKeys`. (src: backend/internal/domain/admin/settings.go#KnownKeys) (src: backend/internal/domain/admin/settings.go#StepUpKeys) (src: backend/internal/domain/admin/settings.go#ServerKeptKeys) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow)
22. The schema at this release is 88 up migrations, numbered `000001` to `000090`, with `000048` and `000086` absent, creating 50 tables (counted as the distinct `CREATE TABLE` names in the up files, less one `TEMP` table that migration 000028 creates and drops). The OpenAPI file documents 231 operations (its `operationId` entries). The numbers are for orientation; the notes named in the table below own them. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:1) (src: backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql:228) (src: docs/api/openapi.yaml#installPlugin)

### Where each part of version 1 is written down

| Version 1 capability | Chapter |
|---|---|
| Ticket model, statuses, lifecycle, submission by role | [[ticket-model-and-statuses]], [[ticket-lifecycle]], [[ticket-submission-by-role]], [[cti-classification]] |
| Linked tickets, follow-ups from Closed tickets | [[follow-ups-and-linked-tickets]] |
| Copies (1.3.0) | [[copy-recipients]] |
| Auto-assignment, CTI-linked groups | [[cti-linked-groups]], [[groups-and-scope]] |
| SLA tracking, KPI reports | [[sla-tracking]], [[kpi-reports]] |
| Local, SAML and OIDC sign-in; signup; sessions | [[local-auth-and-passwords]], [[saml]], [[oidc]], [[self-service-signup]], [[sessions-and-jwt]] |
| MFA by TOTP or passkey | [[mfa-totp]], [[passkeys]] |
| Guest submission | [[guest-access]] |
| Custom fields, canned responses, search | [[custom-fields]], [[canned-responses]], [[ticket-search]] |
| Attachments, scanning, reputation | [[attachment-upload-and-storage]], [[attachment-scanning]], [[attachment-reputation]] |
| Audit view and retention | [[audit]] |
| REST API, keys, OAuth clients | [[route-map]], [[api-keys]], [[oauth-clients-and-service-users]] |
| MCP interface and connections | [[mcp-server]], [[mcp-tools]], [[mcp-connections]] |
| Email and webhook notifications, outbox | [[notifications-and-email]], [[webhooks]], [[events-and-outbox]] |
| Docker deployment | [[docker-and-compose]] |

### Technology as built

| Layer | Choice at this release |
|---|---|
| Backend language | Go 1.27 (`go 1.27.3` in `go.mod`; `golang:1.27-alpine` builds it with `CGO_ENABLED=0`). (src: backend/Dockerfile:59) |
| HTTP router, database driver, migrations | (all from `backend/go.mod`) `go-chi/chi/v5`, `jackc/pgx/v5`, `golang-migrate/migrate/v4` (migrations run before the pool opens), queries generated by sqlc into `internal/dbgen`. |
| MCP, WebAuthn, SAML, OIDC | `mark3labs/mcp-go`, `go-webauthn/webauthn`, `crewjam/saml`, `coreos/go-oidc/v3`. |
| Frontend | React 19, Vite 8, TypeScript, Tailwind 4, TanStack Router and Query, Zustand, shadcn-style components over Radix, built on `node:24-alpine`. (src: frontend/package.json:39) (src: frontend/package.json:79) (src: frontend/package.json:76) (src: frontend/package.json:31) (src: backend/Dockerfile:44) |
| Runtime image | `alpine:3.23.5` with `ca-certificates` only, user `ghd` (uid 100, gid 101), `EXPOSE 8080`, entrypoint `/app/server`. (src: backend/Dockerfile:104) |

## Edge cases

1. A request for an inbound-email channel: `email` is not a source channel. The Go type and the database CHECK allow five values (`web`, `api`, `mcp`, `guest`, `phone`), and DESIGN reserves the name `email` for inbound mail, which is not built and would need a migration. A create with `email` is refused with the domain's validation error, and the database refuses it too. (src: backend/internal/domain/ticket/ticket.go#SourceChannel) (src: backend/internal/domain/ticket/ticket.go#ErrInvalidSourceChannel) (test: backend/internal/domain/ticket/source_channel_test.go#TestSourceChannel_Valid) (test: backend/internal/domain/ticket/source_channel_test.go#TestCreate_RefusesAnEmptyOrUnknownSourceChannel) (test: backend/internal/database/migration_000056_source_channel_test.go#TestMigration056_SourceChannel) (spec: DESIGN.md, section "Tickets (v1)")
2. A plugin install request from an administrator's session: answered `501 not_implemented` with the message "WASM plugin upload not yet implemented", because 1.x has no plugin runtime. From an administrator's API key that holds `plugins:write` the answer is `403 session_required`, before the `501`; an OAuth client is refused `403 forbidden` by the administrator role check, which runs first, because its service user is never an administrator. A test pins the `403`; for the `501` a test pins only that `POST /api/v1/admin/plugins` and `DELETE /api/v1/admin/plugins/{id}` answer a 5xx in the parity harness, not the exact status or message. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (test: backend/internal/server/route_rules_test.go#TestRoutes_SessionOnlyRefuseAKeyHoldingEveryScope) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks) (spec: DESIGN.md, section "Versioning Roadmap")
3. A plugin enable or disable request for any id: `404 not_found`, because the registry holds no plugin. (src: backend/internal/domain/plugin/registry.go#registry.Enable) (test: backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors)
4. A request for a dotfile, a source map or a key file from the app handler: `404`, never the shell, with the security headers still set. (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) (src: backend/internal/server/spa.go#restrictedRequest)
5. An MCP client that asks for `resources/list` or `prompts/list`: JSON-RPC error `-32601`, for staff and requesters alike. (test: backend/internal/server/mcp_doors_test.go#TestMCP_ResourcesAndPromptsStillUnsupported) (src: backend/internal/mcp/server.go#Server.Handler)
6. A client that retries a ticket change whose commit may or may not have happened: the server answers `500 outcome_unknown` with the message "the change may have been saved; check before trying again", never `internal_error`, and the error text is not shown. A client that sent an `Idempotency-Key` on `POST /tickets` or `POST /tickets/{id}/replies` (MCP: `idempotency_key`) repeats the same request with the same key and gets what was saved, or saves it once; without a key, and on every other write, there is no `ETag`, `If-Match` or key to make a retry safe, so the client looks before repeating. A ticket's custom field values and SLA clock are written after its commit, so a ticket replayed after an unknown outcome (or after the connection was lost in between) can lack them, a required value included, and the `201` does not say so: the person checks the ticket. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (spec: DESIGN.md, section "One request policy")

## Flows

```mermaid
flowchart LR
    B[Browser SPA] -->|/api/v1| API[Go server]
    S[Scripts and integrations] -->|/api/v1| API
    A[AI assistant] -->|/mcp| API
    A -->|/oauth, /.well-known| API
    G[Guest] -->|/api/v1/guest| API
    API --> PG[(PostgreSQL)]
    API -->|SMTP| M[Mail server]
    API -->|HTTPS webhooks| W[Receivers: Slack, Teams, Discord, JIRA, raw]
    API -->|clamd| C[ClamAV]
    API -->|HTTPS| R[Reputation APIs]
    API -->|SAML, OIDC| I[Identity providers]
```

The product's surfaces and the outside systems it talks to. Drawn from the root mux and the
v1 roadmap row; the full context diagram is [[system-context]]. (src: backend/internal/server/rootmux.go#NewRootMux)

## Interfaces

### REST

Every route of the REST API lives under `/api/v1` except `/health` (rule 8); the OAuth endpoints
and MCP are at the root (rule 7). The map of routes is [[route-map]]; the OpenAPI file
`docs/api/openapi.yaml` is the contract.

### MCP tools

Eleven tools at `/mcp` (Streamable HTTP) and `/mcp/sse` with `/mcp/message` (the deprecated
HTTP+SSE transport); rules 17 to 20. See [[mcp-server]] and [[mcp-tools]].

### UI

The React single-page app, embedded in the binary (`backend/internal/ui`); rules 4, 9 and 10. See
[[frontend-architecture]].

## Configuration

The instance is configured by environment variables ([[env-vars]]) and by settings rows
edited from the admin pages ([[settings-keys]]). The two that decide where the product answers are
`HTTP_PORT` (default `8080`) and `BASE_URL`, which is required and is the one origin that browser
requests are accepted from. (src: backend/internal/config/config.go#Config)

## Events and audit

Not applicable: this note draws the product boundary. Events are in [[events-and-outbox]];
audit is in [[audit]].

## Security notes

The 1.3.0 upgrade notes state the principle behind the boundary: a key, a client, a script or an
MCP call never sees or does more than the person it acts for could in their own browser session
(doc: docs/upgrade-notes-1.3.0.md, section "API hardening: the address check, fresh proof, and what keys can no longer do (read this one first)").
The code enforces it route by route, not by one switch: session-only routes refuse machine credentials,
and the MCP tool list follows the capability table (rules 12 and 17). See [[threat-model]] and
[[capability-table]].

## Non-goals (deliberately not built)

Each item below is a decision, not a gap. Adding any of them is a design change that starts in
DESIGN.md. A test that pins the item is named in the last column.

| Not built | Why, and where it is recorded | Pinned by |
|---|---|---|
| Attachment previewer, thumbnails, lightbox, inline PDF | Rendering uploaded files on the help desk origin makes every upload a stored-XSS candidate. [[adr-0004-attachments-download-only]]. (spec: DESIGN.md, section "Attachment scanning") | `TestAttachmentDownload_IsAlwaysADownloadNeverARender` (backend/internal/server/handler_attachments_download_test.go) |
| Multi-tenancy | v4. (spec: DESIGN.md, section "Versioning Roadmap") | No test pins this. |
| Knowledge base | v3. (spec: DESIGN.md, section "Versioning Roadmap") | No test pins this. |
| Custom roles | v3; the capability table is Go data with no storage or editor, and `users.role` is a CHECK on three values. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") | `TestUser_Validate` (backend/internal/domain/user/user_test.go) refuses an unknown role; `TestSetupStore_AllOrNothing` (backend/internal/database/setupstore_test.go) shows the database refusing one. |
| Working plugins | v2. (spec: DESIGN.md, section "Plugin Infrastructure (v2)") | `TestAdminPluginsAndWebhooks_ClientErrors` (404 on every id); see edge case 2 for the 501. |
| Inbound email | `email` is not a source channel (edge case 1). (spec: DESIGN.md, section "Tickets (v1)") | `TestSourceChannel_Valid`, `TestMigration056_SourceChannel`. |
| Passwordless passkey sign-in | A passkey is asserted after the password, never instead of it: `POST /auth/local/passkey/start` answers `401` "sign in with your password first" to a caller with no actor, and refuses machine credentials. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginStart) (spec: DESIGN.md, section "Passkeys (WebAuthn)") | `TestParityMatrix_REST` (backend/internal/server/parity_rest_test.go) compares the row `POST /api/v1/auth/local/passkey/start  anon  base  401:unauthorized` in `testdata/parity/rest.golden`, which holds the status and the code and not the message; `signInWithKey` in backend/internal/server/passkey_clone_test.go runs start and finish only on a session that passed the password. |
| Passkey attestation | Deliberately not built (#616 part a): no non-test code in `backend/internal` asks for an attestation. (spec: DESIGN.md, section "Passkeys (WebAuthn)") | No test pins this. |
| IdP-initiated SAML | Sign-in always starts at the service provider. (spec: DESIGN.md, section "SAML (Optional, Off by Default)") | `TestNewSAMLMiddleware_RefusesIdPInitiatedResponses` (backend/internal/domain/auth/saml_test.go). |
| Editing or deleting a reply | Replies are append-only; a correction is a new reply. The router has `POST` and `GET` on `/tickets/{id}/replies` and nothing else. [[adr-0022-replies-append-only]]. (spec: DESIGN.md, section "Tickets (v1)") | No test pins this. |
| Hard delete or anonymisation of a user | Delete is soft (`User.SoftDelete`); tickets keep the person's name. (src: backend/internal/domain/user/service.go#Service.SoftDelete) (spec: DESIGN.md, section "User Management (Admin)") | `TestAdminCreate_OverDeletedRowReleasesTheAddress` (backend/internal/database/userstore/admin_create_replaces_deleted_test.go) shows the deleted row, its ticket and its display name staying. |
| MCP `resources/list` and `prompts/list` | Unsupported on purpose (rule 19). (spec: DESIGN.md, section "MCP hardening (1.3.0)") | `TestMCP_ResourcesAndPromptsStillUnsupported`. |
| Optimistic concurrency (ETag, `If-Match`) and idempotency keys | `ETag` and `If-Match` are not offered on PATCH. An `Idempotency-Key` is offered on ticket create and reply only (REST and MCP; not the guest form or link, follow-up, uploads or copy adds); `ETag` appears only on the site icon, the manifest and `theme-init.js`. A commit of unknown outcome answers `500 outcome_unknown` (edge case 6). [[adr-0018-one-request-policy]]. (spec: DESIGN.md, section "One request policy") | `TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved` pins the `outcome_unknown` answer; no test pins the absence of `If-Match`. |

## Later versions

| Version | Holds |
|---|---|
| v1.4 | ITSM ticket types (Incident, Service Request, Problem, Change), an Impact by Urgency priority matrix, a default ticket type per CTI (#135); incident management (#408); monitoring events (#411); scheduled reports and channel and agent cuts (#131); asset reference (#415); continual improvement (#405); suppliers (#406); relationship management (#407). |
| v2 | The plugin system: first and third party, sandboxed, installed from the admin UI; the plugin runtime (#416); a Snipe-IT reference plugin (#403). |
| v3 | Knowledge base; custom admin-defined roles. |
| v4 | Multi-tenancy and SaaS; a plugin registry. |

(spec: DESIGN.md, section "Versioning Roadmap")

## Audience and scale

The founding answers size v1 for dozens of agents and about 1,000 tickets a month per
instance. The SaaS target (v4) is thousands of agents and millions of tickets, though most
instances are expected to stay small. (doc: docs/design-questions.md, section "17. Scale expectations")
The founding answer on API authentication (question 14) was "OAuth2 client credentials", with a
note that it needed another discussion. The product ships API keys, OAuth client credentials and,
since 1.3.0, OAuth authorization code with PKCE for MCP connections ([[api-keys]],
[[oauth-clients-and-service-users]], [[mcp-connections]]). (doc: docs/design-questions.md, section "14. API auth")

## Scope guards for contributors

`.claude/CLAUDE.md` asks three questions before anything is added: is it in DESIGN.md; does v1
need it or is it deferred; can the existing data model hold it without a new abstraction. It
forbids building v2+ features ahead of schedule, and says that v1 scope is defined in DESIGN.md.
(doc: .claude/CLAUDE.md, section "Scope Guards")

## Tests that pin it

- `backend/internal/server/oauth_server_test.go#TestRootMux_Paths`: where each path prefix goes, and that the OAuth paths never fall through to the app.
- `backend/internal/server/factor_routes_session_only_test.go#TestFactorRoutes_NoAPIRouteIsReachableOnMCP`: no API route reaches the MCP handler, and the four MCP paths do.
- `backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths`: dotfiles and restricted kinds are `404`.
- `backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable`: the embedded build holds no file the app refuses to serve.
- `backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument`: a stray argument exits without starting a server.
- `backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender`: the download-only non-goal.
- `backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller`: which tools each caller sees, so "no tool" stays no tool.
- `backend/internal/server/mcp_doors_test.go#TestMCP_ResourcesAndPromptsStillUnsupported`: no resources or prompts.
- `backend/internal/domain/ticket/source_channel_test.go#TestSourceChannel_Valid`: `email` is not a source channel.

## Rebuild checklist

- [x] C1 tables: n/a, this note owns none
- [x] C2 routes: n/a, the route map is [[route-map]]
- [x] C3 MCP twins: n/a, see [[mcp-tools]]
- [x] C4 settings and env vars: n/a, linked to [[env-vars]] and [[settings-keys]]
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit: n/a
- [x] C7 UI: n/a, see [[frontend-architecture]]
- [x] C8 pinning tests named
- [x] C9 related ADRs linked (ADR-0004, ADR-0018, ADR-0022)
- [x] C10 open questions flagged
- [x] C11 the v1 list, the later versions and the non-goals are stated here
- [x] Feature-specific: v1 against v1.4/v2/v3/v4 table; non-goals table; root mux route table (rule 7); seven subcommands (rule 3)

## Open questions

> [!question] The comment on the plugin registry type in `backend/internal/domain/plugin/registry.go` says: "registry is the in-memory implementation of Registry. Plugins are loaded once at startup for native plugins; WASM plugins are loaded on install and reloaded on restart." The code at start-up is `pluginRegistry := plugin.NewRegistry()` in `backend/cmd/server/main.go`, no non-test code calls `Register`, install answers `501 not_implemented`, and nothing reads the `plugins` table, so no plugin is loaded at start-up, on install or on restart.
