---
title: Plugins (stub)
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/domain/plugin/**
  - backend/internal/server/handler_admin_plugins.go
  - backend/queries/plugins.sql
  - backend/cmd/server/main.go
design_sections:
  - "Plugin Infrastructure (v2)"
  - "Capabilities (v2)"
  - "Theming"
  - "Trust Model"
  - "Distribution"
migrations: ["000001"]
openapi_tags: ["Admin: Plugins"]
aliases: [plugins-v2-stub, plugin stub, plugin infrastructure]
---
# Plugins (stub)

Plugins are a v2 feature. Version 1.x has no working plugin system. What 1.x ships is a
registry type in memory, a `plugins` table that nothing writes, and four admin routes. Three of
the routes do nothing useful: two answer `501 not_implemented`, and one changes a flag that no
plugin reads. This note says what exists, what is deferred, and where the boundary is. It does
not design a plugin API. DESIGN wins on conflict.

**Spec:** `DESIGN.md`, section "Plugin Infrastructure (v2)", with its subsections "Capabilities
(v2)", "Theming", "Trust Model" and "Distribution". The Versioning Roadmap section places plugins
in v2.

## Scope

In: the in-memory registry; the `plugins` table and its queries; the four admin routes and what
each answers; what is deferred to v2 and to v4.

Out: any plugin API, manifest format or runtime. None is specified in DESIGN beyond the list of
capabilities below, so none is described here. The notifications that look like plugins are
webhooks, documented in [[webhooks]].

## Concepts

- **Registry**: an in-memory list of plugins, keyed by manifest id.
- **Manifest**: an id, name, version, description, author, the events a plugin subscribes to
  (`hooks`) and a runtime, `native` or `wasm`.
- **Stub**: a route or code path that is present and answers with its final shape, while the
  work behind it is not built. The OpenAPI operations for install and uninstall are marked as
  stubs (`x-ghd-stub`).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `plugins` | Created by migration 000001 with its columns and a `runtime` CHECK. Nothing in Go reads or writes it. | [[data-instance-and-misc#plugins]] |

## Rules

1. The server builds an empty registry at start-up. No code path in non-test Go calls `Register`, so no plugin is registered in 1.x. (src: backend/internal/domain/plugin/registry.go#NewRegistry) (src: backend/cmd/server/main.go#main)
2. The registry keeps its plugins in memory only. Enable and Disable change a flag in memory and write nothing to the database. (src: backend/internal/domain/plugin/registry.go#registry.Enable) (src: backend/internal/domain/plugin/registry.go#registry.Disable)
3. `GET /admin/plugins` returns the registry's list. In 1.x that list is empty, and the response is `[]`. (src: backend/internal/domain/plugin/registry.go#registry.List) (src: backend/internal/server/handler_admin_plugins.go#Server.handleListPlugins)
4. `PATCH /admin/plugins/{id}` reads `enabled`. A `true` calls Enable, and anything else, including an absent field, calls Disable. Success answers `204`. An unknown id answers `404`, because the registry's error wraps `ErrNotFound`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin) (src: backend/internal/domain/plugin/registry.go#registry.Enable)
5. `POST /admin/plugins` refuses API keys and OAuth clients first (`DenyMachineCredentials`, `403 session_required`), and then always answers `501 not_implemented` with the message "WASM plugin upload not yet implemented". (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/server/routes.go#Server.adminRouter)
6. `DELETE /admin/plugins/{id}` always answers `501 not_implemented`, for any caller that passes the route's scope check. The route does not refuse machine credentials, so a key with `plugins:write` reaches the `501`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) (src: backend/internal/server/routes.go#Server.adminRouter)
7. The registry's `Dispatch` method delivers an event to each enabled plugin that subscribes to its type. No non-test code calls `Dispatch`, so no ticket change reaches a plugin. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch)
8. The JSON for a plugin has the keys `manifest`, `enabled` and `installed_at`. The manifest has `id`, `name`, `version`, `description`, `author`, `hooks` and `runtime`. The server-side WASM path is never sent. (src: backend/internal/domain/plugin/plugin.go#Plugin) (test: backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract)
9. The `plugins` queries in `backend/queries/plugins.sql` (create, get, update, delete, list) have generated code but no caller outside that code. No type in Go implements `plugin.Store`. (src: backend/queries/plugins.sql:1) (src: backend/internal/domain/plugin/plugin.go#Store)
10. The `plugins.runtime` column accepts only `native` or `wasm`. (src: backend/internal/database/migrations/000001_init.up.sql:238)

## Edge cases

1. Enable or Disable of an id that was never registered returns `ErrNotFound`, which the HTTP layer answers `404`. (test: backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound)
2. A PATCH of an unknown plugin answers `404 not_found`, for both `enabled: true` and `enabled: false`. (test: backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors)
3. Install and uninstall answer `501`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) > [!question] No test pins the `501` answers. The OpenAPI operations are marked as stubs (docs/api/openapi.yaml#installPlugin, docs/api/openapi.yaml#uninstallPlugin).

## Flows

Not applicable: no plugin is loaded, installed or dispatched in 1.x. The only live flow is the admin list and the enable flag, which the registry rules above describe.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/admin/plugins` | listPlugins | Administrator. A key needs `plugins:read`. Answers `200` with `[]` in 1.x. (src: docs/api/openapi.yaml#listPlugins) |
| POST | `/admin/plugins` | installPlugin | Administrator session only. Keys get `403 session_required`. Otherwise `501 not_implemented`. (src: docs/api/openapi.yaml#installPlugin) |
| PATCH | `/admin/plugins/{id}` | updatePlugin | Administrator. A key needs `plugins:write`. Answers `204`, or `404` for an unknown id. (src: docs/api/openapi.yaml#updatePlugin) |
| DELETE | `/admin/plugins/{id}` | uninstallPlugin | Administrator. A key needs `plugins:write`. Otherwise `501 not_implemented`. (src: docs/api/openapi.yaml#uninstallPlugin) |

The route policy that lists which of these a key may call is in `backend/internal/server/route_policy_test.go` (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed).

### MCP tools

No MCP tool twins this feature: no file under `backend/internal/mcp` mentions a plugin (a case-insensitive grep at the commit in `verified_at` finds none).

### UI

None. `frontend/src` has no plugin page. DESIGN says the same in its Versioning Roadmap: "there is no admin page for them" (spec: DESIGN.md, section "Versioning Roadmap"). Its "Plugin Infrastructure (v2)" section says "there is no admin page" (spec: DESIGN.md, section "Plugin Infrastructure (v2)").

## Configuration

None. No settings key and no environment variable.

## Events and audit

Events raised: none. Plugins receive no events, because `Dispatch` has no caller. Audit entries written: none. (spec: DESIGN.md, section "Plugin Infrastructure (v2)")

## Security notes

- Nothing loads or runs third-party code in 1.x. No upload path exists, and install answers `501`.
- A key with `plugins:write` can change the in-memory flag of a plugin. In 1.x the list is empty, so every id answers `404`, and the flag has no effect on any behaviour.
- The trust model for v2 is in DESIGN: first-party and third-party plugins, the latter sandboxed with a restricted API surface (spec: DESIGN.md, section "Trust Model"). Nothing in 1.x implements it. No ADR records the trust model yet. [[adr-triage]] lists the founding answers, including the plugin trust model, as a later batch.

## Deferred to v2 (not built)

From DESIGN, all deferred. Nothing below exists in code:

- Install and manage plugins from the admin UI, by upload or by URL (spec: DESIGN.md, section "Distribution").
- A WASM runtime. No WASM runtime is linked into the binary.
- Capabilities: react to ticket lifecycle events, add custom fields or UI panels to tickets, and integrate with external systems beyond a webhook payload format (spec: DESIGN.md, section "Capabilities (v2)").
- Theming limited to CSS and branding: logo, colours and fonts. Light and dark mode are not plugin theming (spec: DESIGN.md, section "Theming").
- A plugin registry for discovery and installation, in v4 (spec: DESIGN.md, section "Distribution").

Chat and ITSM messages are not plugins. They ship in v1 as payload formats of [[webhooks]] (spec: DESIGN.md, section "Plugin Infrastructure (v2)").

## Tests that pin it

- `backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound`: enable and disable of an unknown id.
- `backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract`: the exact JSON keys, and no WASM path.
- `backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors`: `404` for a PATCH of an unknown plugin.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: every machine route, including the plugin routes, is listed with its scope.

No test calls install or uninstall.

## Rebuild checklist

- [ ] C1 table listed and linked: `plugins`.
- [ ] C2 routes listed with operationId and who may call (see REST).
- [ ] C3 no MCP twin (stated).
- [ ] C4 no settings key or environment variable (stated).
- [ ] C5 rules 1 to 10 and edge cases 1 to 3 numbered and cited.
- [ ] C6 no events and no audit entries (stated).
- [ ] C7 no UI page (stated).
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: none. The trust-model ADR is in [[adr-triage]] as a later batch.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: a rebuilder must not build a plugin API from this note. The deferred list above is the whole of what DESIGN specifies.

## Open questions

> [!question] Install and uninstall answer `501`, and no test calls them. Should a test pin the `501` answers, or should the stubs be removed in v2?

> [!question] The `plugins` table and its queries exist with no Go caller. DESIGN does not say whether v2 will reuse them or replace them with a new schema.
