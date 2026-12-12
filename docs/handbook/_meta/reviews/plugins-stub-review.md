---
title: "Review: plugins-stub"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: plugins-stub

Accuracy review of [[plugins-stub]] at the pinned sha. Reviewer: Fable. No Go test was run this round. The negative claims (rules 1, 7 and 9) were re-checked by a fresh search of the tree.

## Verdict

**PASS WITH FIXES.** 20 claims checked: 0 wrong, 1 imprecise, 0 unverifiable. The one fix is a misattributed quotation.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Empty registry at start-up; no non-test Go calls `Register` (rule 1) | TRUE | `cmd/server/main.go` line 393 `plugin.NewRegistry()`, passed to the server at line 494. A search for `.Register(` across `backend` outside `_test.go` finds two calls, both on other types (`s.connections.Register`, `s.registration.Register`). The only uses of the registry outside its package are `List`, `Enable` and `Disable` in `handler_admin_plugins.go`. | none |
| 2 | Enable and Disable change memory only (rule 2) | TRUE | `registry.Enable`, `registry.Disable`. | none |
| 3 | `GET /admin/plugins` returns `[]` in 1.x (rule 3) | TRUE | `List` builds `make([]Plugin, 0, ...)`, which marshals as `[]`. | none |
| 4 | PATCH semantics, `204`, `404` (rule 4) | TRUE | `handleUpdatePlugin`: `Enabled bool`, so absent or false calls `Disable`; `handleError` maps `plugin.ErrNotFound` to 404. | none |
| 5 | POST refuses machines, then `501` with that message (rule 5) | TRUE | Route `r.With(authmw.DenyMachineCredentials).Post("/", ...)`; message text matches exactly. | none |
| 6 | DELETE always `501`; a key with `plugins:write` reaches it (rule 6) | TRUE | Route has no `DenyMachineCredentials`; `route_policy_test.go` line 125 lists `plugins:write`. | none |
| 7 | `Dispatch` delivers to enabled, subscribed plugins; no non-test caller (rule 7) | TRUE | `registry.Dispatch` matches on `event.Type` only. Every `.Dispatch(` call outside tests is on a notification dispatcher (`notify/*.go`, `registration`, `passwordreset`, `ticket/guesttoken.go`, `testutil/txrunner.go`); none has a `plugin.Registry` receiver, and `s.plugins` is used for `List`, `Enable` and `Disable` only. DESIGN says the same. | none |
| 8 | JSON keys; WASM path never sent (rule 8) | TRUE | Struct tags in `plugin.go`; `WASMPath json:"-"`. | none |
| 9 | Queries exist with no caller; nothing implements `plugin.Store` (rule 9) | TRUE | `CreatePlugin`, `GetPlugin`, `UpdatePlugin`, `DeletePlugin`, `ListPlugins` appear only under `internal/dbgen`; `internal/database` has no plugin store package. | none |
| 10 | `runtime` CHECK at 000001:238 (rule 10) | TRUE | Line 238 is the `runtime` column with `CHECK (runtime IN ('native', 'wasm'))`; confirmed on a scratch database. | none |
| 11 | Edge 1 | TRUE | `TestRegistry_UnknownPluginIsErrNotFound` exists; code as claim 4. | none |
| 12 | Edge 2 | TRUE | `TestAdminPluginsAndWebhooks_ClientErrors` read: both PATCH cases answer `404 not_found`. | none |
| 13 | Edge 3 and "No test calls install or uninstall" | TRUE | The only test references are exemption strings in `parity_bodies_test.go` lines 73 to 74 and the policy rows. | none |
| 14 | OpenAPI marks install and uninstall `x-ghd-stub` (Concepts) | TRUE | `openapi.yaml` lines 10395 and 10490. | none |
| 15 | REST table: who may call | TRUE | `route_policy_test.go` lines 123 to 126: GET `plugins:read`; POST session class; PATCH and DELETE `plugins:write`. | none |
| 16 | `TestRoutePolicy_EveryMachineRouteIsListed` | TRUE | Exists at `route_policy_test.go` line 334. | none |
| 17 | UI: none; DESIGN says "there is no admin page for them", cited to section "Plugin Infrastructure (v2)" | IMPRECISE | No plugin page under `frontend/src` (the three matches are editor and scope-name uses). The quoted words are in DESIGN's "Versioning Roadmap" section. "Plugin Infrastructure (v2)" says "there is no admin page" without "for them". | Quote the section's own words, or cite "Versioning Roadmap". |
| 18 | Deferred list: capabilities, theming, trust model, distribution | TRUE | DESIGN section read: three capabilities; CSS and branding (logo, colours, fonts), light and dark not plugin theming; first-party and third-party, the latter sandboxed; v2 admin UI by upload or URL, v4 registry. | none |
| 19 | Chat and ITSM formats are not plugins | TRUE | DESIGN, second paragraph of the section. | none |
| 20 | No MCP twin; no settings key or environment variable | TRUE | No mention under `backend/internal/mcp`; the plugin code reads no setting. The citation `mcp/server.go#sessionOwner` does not show it. | Re-cite. |

## Diagram

None; the note says why. Correct.

## Gaps a rebuilder would have to guess

1. `Register` enables a plugin on registration and refuses a duplicate id with an error. Not stated; harmless in 1.x because nothing calls it.
2. `List` returns plugins in map order (not sorted) and leaves `installed_at` at the zero time. Harmless while the list is empty.
3. PATCH goes through the shared decoder, so an empty body or an unknown field is refused before the registry is asked. For an unknown id with a valid body the answer is `404`.
4. `Dispatch` ignores a handler's error and matches on the event's `Type` only, not on the kinds a change carries.

## Open questions in the note

Both are real.

## Required fixes

1. UI section: fix the quotation or its citation (claim 17).
2. MCP citation: replace `sessionOwner`.

## What I could not check

- No Go test was run.
- The negative claims rest on text search; a call through an interface value of another type would not be found that way. The only place a `plugin.Registry` is held outside its package is `Server.plugins`, and its three uses were read.
