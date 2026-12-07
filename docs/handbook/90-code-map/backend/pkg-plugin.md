---
title: "Package plugin"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/plugin/**
design_sections:
  - Plugin Infrastructure (v2)
migrations: []
openapi_tags: []
aliases: [plugin registry]
---
# Package plugin

`backend/internal/domain/plugin`

## Responsibility

The package keeps an in-memory registry of plugins, keyed by manifest ID. It can register a plugin with a handler, list the registered plugins, enable or disable one, and call the handler of every enabled plugin that subscribes to an event type. It does not load plugin code from disk, run a sandbox, or store anything in the database. The registry is created empty at start-up, and no non-test code in the backend calls `Register` or `Dispatch` on it at the pinned commit. DESIGN.md (section "Plugin Infrastructure (v2)") describes this state: deferred from v1, the data model and admin routes exist, nothing registers a plugin, install and uninstall return `501 not_implemented`, and `Dispatch` is never called from the ticket lifecycle. Install and uninstall routes exist and return 501.

**Spec:** `DESIGN.md`, section "Plugin Infrastructure (v2)". That section is in the v2 part of the versioning table, and this package is in the v1.3.0 code. DESIGN.md wins on conflict. Which features are v1 is in [[product-and-scope]].

## Imports

- Allowed: `internal/domain/notification` (for `notification.Event` and `notification.EventType`), and the standard library (`context`, `errors`, `fmt`, `sync`, `time`).
- Forbidden: the database, the server and the infrastructure packages. The package has no SQL and no HTTP.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `ErrNotFound` | var | Returned by `Enable` and `Disable` for an unknown ID. (src: backend/internal/domain/plugin/plugin.go#ErrNotFound) |
| `Runtime` | type | `native` or `wasm`. (src: backend/internal/domain/plugin/plugin.go#Runtime) |
| `RuntimeNative`, `RuntimeWASM` | const | The two runtime values. Only the constants exist; no code in the package reads `wasm`. (src: backend/internal/domain/plugin/plugin.go#RuntimeWASM) |
| `Manifest` | type | ID, name, version, description, author, the hooks (event types) and the runtime. (src: backend/internal/domain/plugin/plugin.go#Manifest) |
| `Plugin` | type | A manifest with `Enabled`, `WASMPath` (not serialised) and `InstalledAt`. (src: backend/internal/domain/plugin/plugin.go#Plugin) |
| `Handler` | type | `func(ctx, notification.Event) error`. (src: backend/internal/domain/plugin/plugin.go#Handler) |
| `Registry` | interface | `Register`, `Dispatch`, `List`, `Enable`, `Disable`. (src: backend/internal/domain/plugin/plugin.go#Registry) |
| `Store` | interface | Declared for persistence of plugin records. No implementation exists in `internal/database` at the pinned commit. (src: backend/internal/domain/plugin/plugin.go#Store) |
| `NewRegistry` | func | Returns an empty registry. (src: backend/internal/domain/plugin/registry.go#NewRegistry) |
| `registry.Register` | method | Adds a plugin, enabled. (src: backend/internal/domain/plugin/registry.go#registry.Register) |
| `registry.Dispatch` | method | Calls each enabled, subscribed handler synchronously. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch) |
| `registry.List` | method | Returns the manifests and enabled flags. (src: backend/internal/domain/plugin/registry.go#registry.List) |
| `registry.Enable`, `registry.Disable` | methods | Set the enabled flag. (src: backend/internal/domain/plugin/registry.go#registry.Enable) (src: backend/internal/domain/plugin/registry.go#registry.Disable) |
| `subscribes` | func | Reports whether a manifest lists an event type among its hooks. (src: backend/internal/domain/plugin/registry.go#subscribes) |

## Who calls it

- `cmd/server/main.go` (`run`) calls `NewRegistry` and passes the registry to the server. (src: backend/cmd/server/main.go#run)
- `internal/server` holds the registry as `Server.plugins` (of type `plugin.Registry`). The admin plugin handlers call it: `handleListPlugins` calls `List`, and `handleUpdatePlugin` calls `Enable` or `Disable`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleListPlugins) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin) (src: backend/internal/server/server.go#Server)
- No non-test call to `Register` or `Dispatch` on the registry was found (grep of `cmd` and `internal`). Install and uninstall are not implemented (see Interfaces).

## Rules

1. `Register` refuses a second plugin with the same manifest ID, with an error that names the ID. (src: backend/internal/domain/plugin/registry.go#registry.Register)
2. `Register` stores the plugin enabled. (src: backend/internal/domain/plugin/registry.go#registry.Register)
3. `Enable` and `Disable` return an error that wraps `ErrNotFound` for an unknown ID. (src: backend/internal/domain/plugin/registry.go#registry.Enable) (test: backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound)
4. `Dispatch` calls a handler only when the plugin is enabled and its hooks include the event's type. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch) (src: backend/internal/domain/plugin/registry.go#subscribes)
5. `Dispatch` calls the handlers one at a time, while holding the read lock, in the order Go's map iteration gives. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch)
6. `Dispatch` discards each handler's error with `_ =` and always returns nil. Its comment says plugin errors "are logged", but no logging call is present. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch)
7. `List` returns the manifest and enabled flag only; `WASMPath` and `InstalledAt` are not set on the values it returns. (src: backend/internal/domain/plugin/registry.go#registry.List)
8. The JSON form of `Plugin` omits `wasm_path`, so a file path is not sent to a client. (test: backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract)
9. The manifest ID is a reverse-DNS string by the field comment; the registry does not validate its form. (src: backend/internal/domain/plugin/plugin.go#Manifest.ID)

> [!question] Rule 9: the comment says "reverse-DNS identifier" and nothing checks it. No test pins this.

## Edge cases

1. `Enable` on an unknown ID: `ErrNotFound`. (test: backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound)
2. `Register` with an ID already present: an error, the first registration kept. No test pins this. (src: backend/internal/domain/plugin/registry.go#registry.Register)

> [!question] No test pins this. The duplicate check in `Register` has no test that asserts the first registration is kept.

3. `Dispatch` where a handler returns an error: the error is discarded, and the other handlers still run. No test pins this. (src: backend/internal/domain/plugin/registry.go#registry.Dispatch)

> [!question] No test pins this. Rule 6 is the only evidence.

## Flows

```mermaid
stateDiagram-v2
    [*] --> Enabled: Register
    Enabled --> Disabled: Disable
    Disabled --> Enabled: Enable
    Enabled --> [*]: process exits (no removal)
    Disabled --> [*]: process exits (no removal)
```

Lifecycle of one registered plugin. The registry has no unregister method, so a plugin stays until the process ends. (src: backend/internal/domain/plugin/registry.go#registry.Register) (src: backend/internal/domain/plugin/registry.go#registry.Disable)

## Interfaces

### REST

The plugin routes sit in the admin router, under `/plugins`, behind `RequireResource(auth.ResourcePlugins)`. (src: backend/internal/server/routes.go#Server.adminRouter)

| Method | Path | Handler | Behaviour at the pinned commit |
|---|---|---|---|
| GET | `/plugins/` | `handleListPlugins` | Returns the registry's list (manifest and enabled flag). (src: backend/internal/server/handler_admin_plugins.go#Server.handleListPlugins) |
| POST | `/plugins/` | `handleInstallPlugin` | Refused with 501 and code `not_implemented`; behind `DenyMachineCredentials`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) |
| PATCH | `/plugins/{id}` | `handleUpdatePlugin` | Body `{"enabled": bool}`; calls `Enable` or `Disable`; 204 on success; an unknown ID goes through `handleError`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin) |
| DELETE | `/plugins/{id}` | `handleUninstallPlugin` | Refused with 501 and code `not_implemented`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) |

The routes are read from `routes.go`; the OpenAPI operation IDs for them were not looked up in this note.

> [!question] The route comment says "Enabling and removing stay machine-writable for now (R-16, the owner's call)", but `DELETE` is wired to a handler that always refuses, and `PATCH` has no `DenyMachineCredentials`. The comment and the wiring describe the same thing only if removal is meant to be refused for everyone. (src: backend/internal/server/routes.go#Server.adminRouter)

### MCP tools

Not applicable.

### UI

Not applicable: the package has no pages. The admin screens that show the list are not in this note.

## Configuration

Not applicable: the package reads no settings and no environment variables.

## Events and audit

The package consumes `notification.Event` values; it raises none. It writes no audit entries.

## Security notes

- The registry runs handlers in-process, so a handler has the server's full privileges. The DESIGN section for v2 describes a sandboxed WASM runtime, and the code does not implement one. (spec: DESIGN.md, section "Plugin Infrastructure (v2)")
- The `WASMPath` field is excluded from JSON. (test: backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract)

## Tests that pin it

- `backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound`: `Enable` and `Disable` on an unknown ID return `ErrNotFound`.
- `backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract`: the JSON fields, and no `wasm_path`.

No test named here covers `Register` duplicate handling, `Dispatch`, or `Enable` on a known ID. `registry_test.go` holds no other test.

## Rebuild checklist

- [ ] C1 n/a: no tables; the `Store` interface has no implementation
- [ ] C2 the four admin plugin routes are listed in the Interfaces section with their behaviour; OpenAPI operation IDs not yet looked up
- [ ] C3 n/a: no MCP tools
- [ ] C4 n/a: no settings
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit
- [ ] C7 n/a: no pages named here
- [ ] C8 pinning tests named
- [ ] C9 n/a: no ADR
- [ ] C10 open questions flagged
- [ ] C11 the registry rules and the discarded-error behaviour are stated here
- [ ] A rebuild has the same in-memory registry with enable, disable and synchronous dispatch; the WASM runtime is out of scope until DESIGN's v2 work.

## Open questions

> [!question] Rule 6: the comment on `Dispatch` says plugin errors are logged, and the code discards them. Which is intended? (src: backend/internal/domain/plugin/registry.go#registry.Dispatch)
