---
title: Plugins (stub)
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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
(v2)", "Theming", "Trust Model" and "Distribution". The "Versioning Roadmap" section places
plugins in v2. The scope resource `plugins` ("Plugin administration") is in the section
"Credential Scopes".

## Scope

In: the in-memory registry; the `plugins` table and its queries; the four admin routes and what
each answers, to every kind of caller; what is deferred to v2 and to v4.

Out: any plugin API, manifest format or runtime. None is specified in DESIGN beyond the list of
capabilities below, so none is described here. The notifications that look like plugins are
webhooks, documented in [[webhooks]]. The code map of the package is [[pkg-plugin]].

## Concepts

- **Registry**: an in-memory list of plugins, keyed by manifest id (the interface is
  `plugin.Registry`; its only implementation is an unexported type made by `NewRegistry`).
- **Manifest**: an id (reverse DNS by convention, for example `com.example.slack-notifier`), a
  name, a version, a description, an author, the events a plugin subscribes to (`hooks`, a list
  of event types) and a runtime, `native` or `wasm`.
- **Stub**: a route or code path that is present and answers with its final shape, while the
  work behind it is not built. The OpenAPI operations for install and uninstall are marked as
  stubs (`x-ghd-stub`).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `plugins` | Created by migration 000001 with its columns and a `runtime` CHECK. Nothing in Go reads or writes it. No later migration touches it. | [[data-instance-and-misc#plugins]] |

## Rules

### The registry

1. `run`, which `main` calls, builds one empty registry with `plugin.NewRegistry()` and hands it to the server
   constructor, which keeps it in the `plugins` field. Nothing else in non-test Go holds a
   `plugin.Registry`, and no non-test Go calls `Register` on one, so no plugin is registered in
   1.x. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/plugin/registry.go#NewRegistry) (src: backend/internal/server/server.go#Server)
2. The registry is a map from manifest id to a record of the manifest, its handler function and
   an `enabled` flag, guarded by a read-write mutex. `Register` refuses an id that is already
   present with the plain error `plugin "<id>" already registered` (not `ErrNotFound`), and
   stores a new plugin as enabled. Nothing reaches `Register` over HTTP. (src: backend/internal/domain/plugin/registry.go#registry.Register)

> [!question] No test pins this.

3. The registry keeps its plugins in memory only. `Enable` and `Disable` change the flag in
   memory and write nothing to the database. (src: backend/internal/domain/plugin/registry.go#registry.Enable) (src: backend/internal/domain/plugin/registry.go#registry.Disable)

> [!question] No test pins this.

4. `List` returns a new non-nil slice, so an empty registry serialises as `[]`. (src: backend/internal/domain/plugin/registry.go#registry.List) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
5. Each item `List` returns carries the manifest and `Enabled` only: `InstalledAt` is never set,
   so it would be the zero time, and `WASMPath` is never set. The order is the map's iteration
   order, which Go leaves unspecified. (src: backend/internal/domain/plugin/registry.go#registry.List)

> [!question] No test pins this.

6. `Dispatch` takes a read lock and, for each plugin that is enabled and whose `Hooks` contain
   the event's type (exact match), calls its handler synchronously and ignores the handler's
   error. It always returns nil. Plugins are visited in map order. No non-test code calls
   `Dispatch` on a plugin registry (the other `Dispatch` methods in the code base belong to the
   notification queue), so no ticket change reaches a plugin. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch) (src: backend/internal/domain/plugin/registry.go#subscribes)

> [!question] No test pins this.

> [!question] The comment above `registry.Dispatch` says: "Dispatch calls every enabled plugin subscribed to the event type. Plugin errors are logged but do not abort remaining dispatches." The code is `_ = p.handler(ctx, event)`: the error is discarded, and nothing in the method logs. The comment above `Registry.Register` in `plugin.go` says: "Register adds a native plugin. Called at startup for first-party plugins." and the comment above `registry` says: "registry is the in-memory implementation of Registry. Plugins are loaded once at startup for native plugins; WASM plugins are loaded on install and reloaded on restart." `main` calls `NewRegistry` and nothing else, and no code loads a plugin.

### The routes

The four routes are in the admin router, which applies, in this order: `RequireRole(administrator)`,
then `RequireMFA`; then, for the whole `/plugins` group, `RequireResource(plugins)`, which asks a
key for `plugins:read` on `GET` and `HEAD` and `plugins:write` on every other method; then, for
`POST` only, `DenyMachineCredentials`. None of the four asks for a fresh proof (`RequireRecentAuth`). (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireResource)

7. `GET /admin/plugins` answers `200` with the registry's `List`. In 1.x that is `[]`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleListPlugins) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
8. `PATCH /admin/plugins/{id}` decodes the body first, then looks the id up. The body is
   `{"enabled": <bool>}` and the decoder is the shared `decodeJSON`: an empty or white-space body
   is `400 bad_request` "a JSON body is required"; a type other than `application/json` is `415
   unsupported_media_type`; a body over 1 MiB is `413 request_too_large`; a field other than
   `enabled` is `400 unknown_field`; a non-boolean `enabled` is `400 bad_request` `"enabled"
   must be true or false` (a JSON `null` is not refused: it decodes to `false` and calls `Disable`); anything after the value is `400 bad_request`. A body that decodes
   calls `Enable` when `enabled` is `true`, and `Disable` for anything else, including `{}`
   (an absent field is `false`). An error goes through `handleError`: `ErrNotFound` is `404
   not_found` with the message `plugin "<id>": not found`. Success is `204` with no body.
   Because the body is read first, an unknown id with a bad body answers `400`, not `404`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin) (src: backend/internal/server/respond.go#decodeJSON) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) The decoder's refusals are pinned in general (`TestDecodeJSON_Refusals`); the order of the body read and the lookup on this route is not, and no test pins that a `null` `enabled` is accepted.

9. `POST /admin/plugins` refuses every key: the group's scope check lets an administrator's key with
   `plugins:write` through, and `DenyMachineCredentials` then refuses it with `403 session_required`;
   an administrator's key without `plugins:write` gets `403 insufficient_scope` first, and a staff member's key or an OAuth client
   `403 forbidden` from the administrator role check, which runs before both. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/route_rules_test.go#TestRoutes_SessionOnlyRefuseAKeyHoldingEveryScope)
10. Install and uninstall always answer `501 not_implemented`. `POST /admin/plugins` says "WASM
    plugin upload not yet implemented" and `DELETE /admin/plugins/{id}` says "plugin uninstall
    not yet implemented"; the delete does not read the id. Only an administrator's signed-in
    session reaches the install `501` (rule 9 and the role check). The delete route does not
    refuse machine credentials, so a key with `plugins:write` also reaches its `501`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

The self-test pins only that both routes answer a status of 500 or above for an administrator session (see edge case 4). No test pins the status `501`, the code `not_implemented`, the two messages, or that the delete does not read the id. That the delete route is open to a key with `plugins:write` is pinned as a route-policy row by `TestRoutePolicy_EveryMachineRouteIsListed`.

11. Who is refused what, on the two routes the parity harness sends (`GET` and `PATCH`): no
    credential, `401 unauthorized`; a staff or requester session, `403 forbidden`; an OAuth
    client of either role, `403 forbidden`; an administrator's key without the scope, `403
    insufficient_scope`; an administrator's session or a key with the scope, the route's own
    answer. A key with `plugins:write` also passes `GET`. A key acts at its owner's role (the
    comment on `RequireScope`), so a key owned by a non-administrator is refused by the role
    check; the golden has no such key. For `POST` and `DELETE` the harness sends nothing, and
    the same refusals follow from the order of the middleware above. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (src: backend/internal/middleware/auth.go#RequireScope)

### Data and wire shape

12. The JSON for a plugin has the keys `manifest`, `enabled` and `installed_at`. The manifest has
    `id`, `name`, `version`, `description`, `author`, `hooks` and `runtime`. The server-side WASM
    path is never sent. (src: backend/internal/domain/plugin/plugin.go#Plugin) (test: backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract)
13. The `plugins` queries in `backend/queries/plugins.sql` (`CreatePlugin`, `GetPlugin`,
    `UpdatePlugin`, `DeletePlugin`, `ListPlugins`) have generated code but no caller outside that
    code. `plugin.Store` (create, get by id, update, delete, list) has no implementation. (src: backend/queries/plugins.sql:1) (src: backend/internal/domain/plugin/plugin.go#Store)
14. The `plugins.runtime` column accepts only `native` or `wasm`, as the Go constants
    `RuntimeNative` and `RuntimeWASM` do. (src: backend/internal/database/migrations/000001_init.up.sql:238) (src: backend/internal/domain/plugin/plugin.go#RuntimeNative)

## Edge cases

1. Enable or Disable of an id that was never registered returns an error wrapping `ErrNotFound` (the text is `plugin "<id>": not found`), which the HTTP layer answers `404`. (test: backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
2. A PATCH of an unknown plugin answers `404 not_found`, for both `enabled: true` and `enabled: false`. The test pins the status and the code, not the message. (test: backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors)
3. A PATCH with an invalid body answers `400` (or `413`, `415`) whatever the id, because the body is read before the lookup (rule 8). The decoder's refusals are pinned in general; the order on this route is not. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
4. Install and uninstall answer `501`. The parity harness skips both routes and holds each skip to a real answer of 500 or above for an administrator session, so a test pins that they answer a 5xx, and the OpenAPI test pins that a stub operation documents `501` and no success. No test pins the status `501`, the code `not_implemented` or the two messages. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IsWellFormed)
5. A PATCH that succeeds (`204`) and a `List` with entries are reachable only after something calls `Register`, and nothing does. No test reaches them through the server. (src: backend/internal/domain/plugin/registry.go#registry.Register)

> [!question] No test pins this.

## Flows

The only live flow is the flag change, and it always ends in `404` in 1.x because the registry
is empty.

```mermaid
sequenceDiagram
    participant C as Caller
    participant R as Admin router
    participant H as handleUpdatePlugin
    participant G as Registry
    C->>R: PATCH /api/v1/admin/plugins/{id}
    R->>R: role administrator, then MFA, then plugins:write for a key
    R-->>C: 401 or 403 when a check fails
    R->>H: request
    H->>H: decodeJSON (400, 413 or 415 on a bad body)
    H->>G: Enable or Disable (id)
    G-->>H: ErrNotFound (always, in 1.x)
    H-->>C: 404 not_found
```

Caption: the order of the checks on `PATCH /admin/plugins/{id}`. The body is decoded before the
registry is asked, and the registry holds nothing in 1.x.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/admin/plugins` | listPlugins | Administrator session, or a key with `plugins:read` (`plugins:write` also passes). Answers `200` with `[]` in 1.x. OAuth clients get `403 forbidden`. (src: docs/api/openapi.yaml#listPlugins) |
| POST | `/admin/plugins` | installPlugin | Administrator session only. An administrator's key with `plugins:write` gets `403 session_required`; an administrator's key without it gets `403 insufficient_scope`; a staff member's key or an OAuth client gets `403 forbidden`. Otherwise `501 not_implemented`. (src: docs/api/openapi.yaml#installPlugin) |
| PATCH | `/admin/plugins/{id}` | updatePlugin | Administrator session, or a key with `plugins:write`. Answers `204`, or `404` for an unknown id (every id in 1.x). (src: docs/api/openapi.yaml#updatePlugin) |
| DELETE | `/admin/plugins/{id}` | uninstallPlugin | Administrator session, or a key with `plugins:write`. Otherwise `501 not_implemented`. (src: docs/api/openapi.yaml#uninstallPlugin) |

The route policy that lists which of these a key may call is in `backend/internal/server/route_policy_test.go`; it records the four rows (`GET` needs `plugins:read`, `POST` is session only, `PATCH` and `DELETE` need `plugins:write`, and no OAuth scope is named, which the test reads as the client's role being refused). (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) The full route table is [[route-map]] and the scopes are [[auth-methods-and-scopes]].

### MCP tools

No MCP tool twins this feature: no file under `backend/internal/mcp` mentions a plugin (a case-insensitive grep at the commit in `verified_at` finds none). The capability table gives the routes the doors `admin.other` (`GET`, `PATCH`, `DELETE`) and `admin.other.session` (`POST`), and says of the latter that there is no MCP tool. (src: backend/internal/domain/capability/routes.go#RouteCaps)

### UI

None. `frontend/src` has no plugin page and no code that calls the plugin routes. DESIGN says the same in its Versioning Roadmap: "there is no admin page for them" (spec: DESIGN.md, section "Versioning Roadmap"). Its "Plugin Infrastructure (v2)" section says "there is no admin page" (spec: DESIGN.md, section "Plugin Infrastructure (v2)").

## Configuration

None. No settings key and no environment variable.

## Events and audit

Events raised: none. Plugins receive no events, because `Dispatch` has no caller. Audit entries written: none; the PATCH handler writes no entry and the flag is not a stored setting. (spec: DESIGN.md, section "Plugin Infrastructure (v2)")

## Security notes

- Nothing loads or runs third-party code in 1.x. No upload path exists, and install answers `501`.
- Installing is session only even though it answers `501`: DESIGN calls it "a standing change to what the server runs" (spec: DESIGN.md, section "Routes: one table of who may call what"). Enable and delete stay open to a key with `plugins:write`, by listing (same section).
- A key with `plugins:write` can change the in-memory flag of a plugin. In 1.x the list is empty, so every id answers `404`, and the flag has no effect on any behaviour.
- The trust model for v2 is in DESIGN: first-party and third-party plugins, the latter sandboxed with a restricted API surface (spec: DESIGN.md, section "Trust Model"). Nothing in 1.x implements it. No ADR records the trust model yet.

## Deferred to v2 (not built)

From DESIGN, all deferred. Nothing below exists in code:

- Install and manage plugins from the admin UI, by upload or by URL (spec: DESIGN.md, section "Distribution").
- A WASM runtime. No WASM runtime is linked into the binary.
- Capabilities: react to ticket lifecycle events, add custom fields or UI panels to tickets, and integrate with external systems beyond a webhook payload format (spec: DESIGN.md, section "Capabilities (v2)").
- Theming limited to CSS and branding: logo, colours and fonts. Light and dark mode are not plugin theming (spec: DESIGN.md, section "Theming").
- A plugin registry for discovery and installation, in v4 (spec: DESIGN.md, section "Distribution").

Chat and ITSM messages are not plugins. They ship in v1 as payload formats of [[webhooks]] (spec: DESIGN.md, section "Plugin Infrastructure (v2)"). The outbox has no plugin channel; DESIGN lists "Plugin registry" among the consumers as "nothing" and "never called" (spec: DESIGN.md, section "Consumers").

## Tests that pin it

- `backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound`: enable and disable of an unknown id.
- `backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract`: the exact JSON keys, and no WASM path.
- `backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus`: `plugin.ErrNotFound` maps to `404`.
- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: the shared body refusals that `PATCH` inherits.
- `backend/internal/server/handler_admin_clienterrors_misc_test.go#TestAdminPluginsAndWebhooks_ClientErrors`: `404 not_found` for a PATCH of an unknown plugin.
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed`: every route, including the plugin routes, is listed with its class and scopes.
- `backend/internal/server/route_rules_test.go#TestRoutes_SessionOnlyRefuseAKeyHoldingEveryScope`: a key with every scope gets `403 session_required` on `POST /admin/plugins`.
- `backend/internal/server/route_rules_test.go#TestRoutes_ReadsStayOpenToAKey`: a key reads `GET /admin/plugins` with `200`.
- `backend/internal/server/parity_rest_test.go#TestParityMatrix_REST`: the golden rows for `GET` and `PATCH`, one per caller (`[]` for an administrator, `404 not_found` for a `PATCH`, the refusals of rule 11).
- `backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks`: its subtest `EverySkipIsARealKeyThatAnswers5xx` holds `POST` and `DELETE` to a status of 500 or above.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IsWellFormed`: an `x-ghd-stub` operation documents `501` and no success response.

No test pins the status, code or message of the install and uninstall answers.

## Rebuild checklist

- [ ] C1 table listed and linked: `plugins`.
- [ ] C2 routes listed with operationId and who may call (see REST).
- [ ] C3 no MCP twin (stated).
- [ ] C4 no settings key or environment variable (stated).
- [ ] C5 rules 1 to 14 and edge cases 1 to 5 numbered and cited.
- [ ] C6 no events and no audit entries (stated).
- [ ] C7 no UI page (stated).
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: none. No ADR is written for the trust model yet.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: a rebuilder must not build a plugin API from this note. The deferred list above is the whole of what DESIGN specifies.

The boxes above are unticked on purpose: no check against them has been recorded for this note, so a rebuilder should not read them as done.

## Open questions

The open items are the code-versus-comment callout under rule 6 and the `No test pins this.`
callouts above. DESIGN does not say whether v2 reuses the `plugins` table and its queries or
replaces them with a new schema.
