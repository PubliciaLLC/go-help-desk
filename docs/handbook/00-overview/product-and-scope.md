---
title: Product and scope
type: note
area: overview
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/internal/server/rootmux.go
  - backend/internal/ui/**
  - backend/internal/domain/plugin/**
  - backend/internal/server/handler_admin_plugins.go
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

In: the product's purpose and audience, its technology choices, the surfaces it exposes, the
v1 feature boundary, the later versions, and the explicit non-goals.

Out: who may do what inside the product ([[personas-and-roles]]); how a caller proves who it
is ([[authn-overview]]); the threats and controls ([[threat-model]]); the runtime processes and
container layout ([[system-context]], [[runtime-and-processes]]).

## Concepts

- **Instance**: one deployment, one organisation, one database. There is no tenant column.
- **Ticket**: the unit of work. See [[glossary#Ticket]].
- **CTI**: the Category, Type and Item tree every ticket is filed under. See [[glossary#CTI]].
- **Requester**: the person a ticket is for; the `user` role. See [[glossary#Requester]].
- **Staff** and **administrator**: the two working roles. See [[glossary#Staff]] and [[glossary#Administrator]].
- **Guest**: an anonymous person who filed a ticket by email address, when the instance allows it. See [[glossary#Guest]].
- **MCP**: the Model Context Protocol interface that lets an AI assistant act for a person. See [[glossary#MCP]].

## Data

Not applicable: this note draws the product boundary and owns no table. The schema is in
[[erd-overview]].

## Rules

1. The product serves one organisation per instance; multi-tenancy and SaaS are v4. (spec: DESIGN.md, section "Versioning Roadmap") (doc: docs/design-questions.md, section "3. Multi-tenancy")
2. The backend is Go, compiled to a single binary that serves the REST API, the MCP endpoints, the OAuth endpoints and the React single-page app from one port. The same binary also runs console subcommands (`unlock`, `reset-factors`, `prepare-reply-search`; see [[cli-subcommands]]). (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/cmd/server/args.go#serverSubcommands) (spec: DESIGN.md, section "Tech Stack")
3. The React app is built with Vite and embedded in the Go binary, so the API and the app share one origin. (src: backend/internal/ui/ui.go#FS) (spec: DESIGN.md, section "Tech Stack")
4. The database is PostgreSQL, chosen for JSONB (custom field values), native full-text search, and row-level security as a future multi-tenancy tool. (spec: DESIGN.md, section "Tech Stack")
5. Deployment is Docker with `docker-compose`: the Go app and Postgres. Kubernetes is the v4 upgrade path. (spec: DESIGN.md, section "Tech Stack") (doc: docs/design-questions.md, section "9. Deployment target") (the Kubernetes path is the DESIGN row, and the doc supports Docker only)
6. The root mux sends `/mcp` and `/mcp/` to the MCP handler, `/api/` and `/health` to the API router, `/.well-known/` and `/oauth/` to the OAuth handler, and everything else to the single-page app. (src: backend/internal/server/rootmux.go#NewRootMux)
7. Version 1 holds: core ticketing (KPI reports, linked tickets, follow-ups from Closed tickets, auto-assignment, optional SLA tracking with breach and at-risk alerts); local, SAML and OIDC sign-in; self-service signup; guest submission; MFA by TOTP or passkey; custom fields; CTI-linked group management; canned responses; full-text search in Postgres; attachments with malware scanning and hash-reputation lookup; an admin audit view with retention; the REST API; the MCP interface; email and webhook notifications delivered through a database outbox, with Slack, Teams, Discord and JIRA payload formats and per-hook ticket filters; Docker deployment. (spec: DESIGN.md, section "Versioning Roadmap")
8. Custom fields, CTI-linked group management, canned responses and full-text search were built ahead of their original schedule and are shipped as part of v1. (spec: DESIGN.md, section "Versioning Roadmap")
9. The plugin system is a v2 feature and does not work in 1.x: the admin plugin routes exist with no admin page, nothing registers a plugin, so the list is always empty, enable and disable fail for every id, install and uninstall answer `501`, and the registry's `Dispatch` is never called from the notification chain. `POST /api/v1/admin/plugins` is session-only; `PATCH` and `DELETE` on `/api/v1/admin/plugins/{id}` stay machine-writable (`routes.go`, "R-16, the owner's call"). The routes are in the OpenAPI contract and the route-policy table, so a rebuild that leaves them out fails those tests. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/domain/plugin/registry.go#registry.Dispatch) (spec: DESIGN.md, section "Versioning Roadmap")
10. The part of the plugin idea kept in v1 is chat and ITSM notifications, which ship as webhook payload formats. (spec: DESIGN.md, section "Versioning Roadmap")
11. The built-in roles are fixed at three (administrator, staff, user); custom admin-defined roles are v3. (spec: DESIGN.md, section "Users & Roles")
12. MCP mirrors the person: an assistant does over MCP what its person can do on the web, and nothing more. Features with no MCP tool (tags, followers, priority, reclassification, links, custom-field edits, resolution notes, uploads, downloads, history and audit, people lookup, the dashboard, reports, administration) are recorded as "no tool" cells in the capability table. (src: backend/internal/domain/capability/tools.go#ToolCaps) (src: backend/internal/domain/capability/capability.go#Rule.MCP) (spec: DESIGN.md, section "MCP hardening (1.3.0)")

## Edge cases

1. A request for an inbound-email channel: `email` is not a source channel. The Go type and the database CHECK allow five values (`web`, `api`, `mcp`, `guest`, `phone`), and DESIGN reserves the name `email` for inbound mail, which is not built and would need a migration. (src: backend/internal/domain/ticket/ticket.go#SourceChannel) (spec: DESIGN.md, section "Tickets (v1)")
> [!question] No test pins the absence of inbound email; the source-channel CHECK pins only the allowed values.
2. A plugin install request: answered `501`, because 1.x has no plugin runtime. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (spec: DESIGN.md, section "Versioning Roadmap")
> [!question] No test was found that pins the `501`; check `backend/internal/server/*plugins*_test.go` when the plugin chapter is written.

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

Every route of the REST API lives under `/api/v1` except `/health`; the OAuth endpoints and MCP are at the root (rule 6). The map of routes is [[route-map]]; the
OpenAPI file `docs/api/openapi.yaml` is the contract.

### MCP tools

Eleven tools at `/mcp` (Streamable HTTP) and `/mcp/sse` with `/mcp/message` (the deprecated
HTTP+SSE transport). See [[mcp-server]] and [[mcp-tools]].

### UI

The React single-page app, embedded in the binary (`backend/internal/ui`); see
[[frontend-architecture]].

## Configuration

The instance is configured by environment variables ([[env-vars]]) and by settings rows
edited from the admin pages ([[settings-keys]]).

## Events and audit

Not applicable: this note draws the product boundary. Events are in [[events-and-outbox]];
audit is in [[audit]].

## Security notes

The product's security boundary is "one person, one browser session": a key, a client, a
script or an MCP call never sees or does more than the person it acts for could in their own
browser session (doc: docs/upgrade-notes-1.3.0.md, section "API hardening: the address check, fresh proof, and what keys can no longer do (read this one first)").
See [[threat-model]].

## Non-goals (deliberately not built)

Each item below is a decision, not a gap. Adding any of them is a design change that starts in
DESIGN.md.

| Not built | Why, and where it is recorded |
|---|---|
| Attachment previewer, thumbnails, lightbox, inline PDF | Rendering uploaded files on the help desk origin makes every upload a stored-XSS candidate. [[adr-0004-attachments-download-only]]. (spec: DESIGN.md, section "Attachment scanning") |
| Multi-tenancy | v4. (spec: DESIGN.md, section "Versioning Roadmap") |
| Knowledge base | v3. (spec: DESIGN.md, section "Versioning Roadmap") |
| Custom roles | v3; the capability table is Go data with no storage or editor. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)") |
| Working plugins | v2. (spec: DESIGN.md, section "Plugin Infrastructure (v2)") |
| Inbound email | `email` is not a source channel: the CHECK and the Go type allow five values, and DESIGN reserves the name for inbound mail, which would need a migration. (spec: DESIGN.md, section "Tickets (v1)") |
| Passwordless passkey sign-in | A passkey is asserted after the password, never instead of it. (spec: DESIGN.md, section "Passkeys (WebAuthn)") |
| Passkey attestation | Deliberately not built (#616 part a). (spec: DESIGN.md, section "Passkeys (WebAuthn)") |
| IdP-initiated SAML | Sign-in always starts at the service provider. (spec: DESIGN.md, section "SAML (Optional, Off by Default)") |
| Editing or deleting a reply | Replies are append-only; a correction is a new reply. [[adr-0022-replies-append-only]]. (spec: DESIGN.md, section "Tickets (v1)") |
| Hard delete or anonymisation of a user | Delete is soft; tickets keep the person's name. (spec: DESIGN.md, section "User Management (Admin)") |
| MCP `resources/list` and `prompts/list` | Unsupported on purpose. (spec: DESIGN.md, section "MCP hardening (1.3.0)") |
| Optimistic concurrency (ETag, `If-Match`) | Not offered on PATCH. [[adr-0018-one-request-policy]]. (spec: DESIGN.md, section "One request policy") |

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

## Scope guards for contributors

`.claude/CLAUDE.md` asks three questions before anything is added: is it in DESIGN.md; does v1
need it or is it deferred; can the existing data model hold it without a new abstraction. It
forbids building v2+ features ahead of schedule. (doc: .claude/CLAUDE.md, section "Scope Guards")

## Tests that pin it

- `backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender`: the download-only non-goal.
- `backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller`: which tools each caller sees, so "no tool" stays no tool.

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
- [x] Feature-specific: v1 against v1.4/v2/v3/v4 table; non-goals table

## Open questions

> [!question] `.claude/CLAUDE.md` ("Scope Guards") forbids building v2+ features ahead of schedule, but DESIGN.md ("Versioning Roadmap") records that custom fields, CTI-linked groups, canned responses and full-text search were built ahead of schedule and moved into v1. The founding answers placed custom fields and canned responses in v2 and search in v3. The roadmap table now says v1; the guard's wording does not mention that the table was moved.

> [!question] `docs/design-questions.md` answers question 14 (API auth) with "OAuth2 client credentials" and asks for a further discussion. The product shipped API keys, OAuth client credentials and, in 1.3.0, OAuth authorization code with PKCE for MCP connections. No record of that discussion was found in the repository.
