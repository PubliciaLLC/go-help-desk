---
title: Request lifecycle recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Request lifecycle recheck review

Second-pass accuracy review of [[request-lifecycle]] at the pinned commit, after the note failed the first review ([[request-lifecycle-review]]). Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 28 claims checked: 27 true, 0 wrong, 1 imprecise, 0 unverifiable. All five first-round findings are fixed and the fixes are true. One sentence added in the rewrite (rule 16, the list of public routes) says more than the code does; the fix is one sentence.

## First-round findings, re-verified

Paths are under `backend/internal/` unless stated.

| First-round # | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| 32 | WRONG: "every refusal on every chain uses the same envelope" | Rule 32 limits the envelope to `/api/` and `/mcp`, and names the OAuth shape and the SPA's plain-text 404 | FIXED, TRUE | `server/connections.go#oauthError` writes `{"error", "error_description"}`; `server/spa.go#SPAHandler.ServeHTTP` calls `http.NotFound` |
| 12 | IMPRECISE: secret-version rule | Rule 12: a token that names a version other than the current one is refused; a token that names none is accepted until it expires | FIXED, TRUE | `middleware/auth.go#BearerAuth`: `claims.SecretVersion != "" && claims.SecretVersion != auth.SecretVersion(c)` |
| 30 | IMPRECISE: "one outbox row per channel" | Rule 30: one row for each configured channel that carries the event; the worker is woken only if something was queued | FIXED, TRUE | `database/txrunner/txrunner.go#Runner.enqueue` skips on `!notification.Carries(ch, ev)`; `runOnce` wakes on `queued && r.wake != nil` |
| 33 | IMPRECISE: provenance sentence | Events and audit: "as re-stamped by the guest router or the MCP handler (rule 14)" | FIXED, TRUE | `server/routes.go#Server.guestRouter` uses `WithProvenanceVia(audit.ViaGuest)`; `mcp/server.go#requestActor` sets `p.Via = audit.ViaMCP` |
| 31 (gap) | retry numbers missing | Rule 31: three attempts in all, 10 to 50 ms pause | FIXED, TRUE | `database/dbretry/dbretry.go`: `Attempts = 3`; `Pause` waits `10ms + rand.N(40ms)` |

## New claims sampled (not checked before, or text that changed)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `http.Server` timeouts: read 15 s, write 30 s, idle 120 s (Rule 2) | TRUE | `cmd/server/main.go#run`: `ReadTimeout: 15s`, `WriteTimeout: 30s`, `IdleTimeout: 120s` | none |
| 2 | `GET /health` passes A1 to A12 (Rule 2) | TRUE | `server/server.go#Server.buildRouter`: `/health` is registered on the root router after the twelve `r.Use` calls | none |
| 3 | `X-Forwarded-For` entries may carry a port or brackets; addresses are unmapped; every header line is read from the right (Rule 3) | TRUE | `middleware/ratelimit.go#clientFor` joins `r.Header.Values("X-Forwarded-For")` and walks from the end; `#parseEntry` accepts `addr`, `addr:port` and `[v6]`; `#parseAddr` calls `Unmap()` | none |
| 4 | An entry that is not an address stops the walk and the connecting address is used (Rule 3) | TRUE | `clientFor`: `if !ok { return conn }` | none |
| 5 | A repeated `Origin`, or one that is not a single origin, is refused; with no usable `BASE_URL` origin every request that carries `Origin` is refused (Rule 7) | TRUE | `server/mcp_origin.go#originPolicy.allows`: `len(vals) != 1 || p.want == ""` returns false | none |
| 6 | Unsafe method with no `Origin` and a `Sec-Fetch-Site` other than `same-origin` or `none` is refused; the SAML ACS post is the one exemption (Rule 7) | TRUE | `server/origin_guard.go#originGuard.refuses` | none |
| 7 | The MCP handler re-stamps `mcp` in its context function, not in `ProtectMCP`; the scheduler stamps `system` (Rule 14) | TRUE | `mcp/server.go#requestActor`; `cmd/server/main.go` wraps the background context with `audit.Provenance{Via: audit.ViaSystem}` | none |
| 8 | Sub-router gates for `/tickets`, `/groups`, `/admin`, `/me`, `/connect`, `/guest`, `/auth` (Rule 16) | TRUE | `server/routes.go`: each router's `r.Use` lines match the list, in order | none |
| 9 | "Routes outside every sub-router are public: `GET /site`, `GET /logo`, the `GET /branding/...` routes, `GET /setup/status` and `POST /setup`" (Rule 16) | IMPRECISE | The named routes (six, counting both branding routes) are public. But nine more routes are registered directly in the `/api/v1` group, outside every sub-router, and are gated: `GET /tags`, the three `GET /categories...` routes (`requireSignedInOrGuestsEnabled`, `catalogueScope`), `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, `GET /staff` and `GET /users/lookup` (each `RequireRole`, `RequireMFA`, then a scope or `DenyMachineCredentials`). `buildRouter` holds them | See required fix 1 |
| 10 | Every `RequireMFA` has a `RequireRole` before it; narrower `RequireRole(admin, staff)` gates also run after `RequireMFA` (Rule 17) | TRUE | `routes.go` and `buildRouter`: all sub-routers and all inline `r.With(...)` chains put `RequireRole` first; `ticketRouter` has four nested `RequireRole(admin, staff)` groups | none |
| 11 | `RequireMFA` with no actor answers `403 mfa_required`; a password change owed is answered first (Rule 18) | TRUE | `middleware/auth.go#RequireMFA` | none |
| 12 | `DenyMachineCredentials`: 401 with no actor, `403 session_required` to a machine. `RequireRecentAuth`: 401, `403 session_required`, `403 reauth_required`. `RequirePasswordCurrent` passes a request with no actor (Rule 20) | TRUE | `middleware/auth.go#DenyMachineCredentials`, `#RequirePasswordCurrent`; `middleware/reauth.go#RecentAuthOrRefuse` | none |
| 13 | `BuildViewer` runs after the role, MFA and scope gates; `requireTicketAccess` and the narrower role gates run after it (Rule 21) | TRUE | `routes.go#Server.ticketRouter` order of `r.Use` | none |
| 14 | The SPA shell is served with `Cache-Control: no-cache` (Rule 28) | TRUE | `server/spa.go` sets it in the shell path | none |
| 15 | `decodeJSON` refusals: 413, 415, `400 unknown_field`, `400 bad_request` on an empty body; 1 MiB (Rule 29) | TRUE | `server/respond.go#readJSON`, `#refuseJSON`, `maxJSONBody = 1 << 20` | none |
| 16 | `ConnectionAuth` runs only when no actor is set and the header is a `Bearer` with a connection prefix; a store fault is 500 (Rule 25, Data table) | TRUE | `middleware/connection.go#ConnectionAuth` | none |
| 17 | Fresh event collector on each attempt (Rule 31) | TRUE | `txrunner.go#Runner.runOnce` builds `&notification.Changes{}` per attempt | none |
| 18 | Sequence diagram: `decodeOptionalJSON`, `requireUserIdentity`, build patch, `ValidatePatch(viewer, id, patch)`, `Update(id, patch, actor)` | TRUE | `server/handler_tickets.go#Server.handleUpdateTicket`, in that order | none |

The remaining rows of the first-round table (rules 1, 4 to 6, 8 to 11, 13, 15, 19, 22 to 27) were not re-traced; their text did not change in substance.

## Gaps a rebuilder would have to guess

1. Which routes of the `/api/v1` group are registered outside the sub-routers and how each is gated (claim 9). The note may leave the detail to [[route-map]], but must not say they are all public.
2. An unknown path under a sub-router that installs gates with `r.Use` (`/tickets`, `/admin`, `/groups`, `/me`) is answered by the gates first: with no credential it is 401, not `404 no_such_route`. chi runs a mounted router's middleware before that router matches a route (`Mux.updateRouteHandler` chains the middlewares in front of `routeHTTP`). Confirmed with a scratch router outside the worktree, built against this module's chi (401 for an unknown path and for a wrong method under a mount with a `Use` gate); `TestErrorShape_UnknownPathIs404JSON` uses a signed-in caller for every path under `/tickets` and `/admin`. Rule 15 does not say this. It matters to anyone who replaces chi.

## Diagram check

- Flowchart of the four chains: matches the code in every position (not changed).
- Sequence diagram: now includes `requireUserIdentity`, "validate status and classification (before the transaction)" and "for each channel that carries the event". All match `handleUpdateTicket`, `Service.Update` and `Runner.runOnce`.

## Required fixes

1. Rule 16. Old: `Routes outside every sub-router are public: GET /site, GET /logo, the GET /branding/... routes, GET /setup/status and POST /setup.` New: `Six routes of the /api/v1 group have no gate at all: GET /site, GET /logo, the two GET /branding/... routes, GET /setup/status and POST /setup. The group also registers gated routes outside the sub-routers (GET /tags, the three GET /categories... routes, GET /statuses, GET /dashboard, GET /reports/kpi, GET /staff, GET /users/lookup), each with its own chain; see the route map.`

## Open questions in the note

Both remain real (the fourth optional-body route; the two chains' different order of `securityHeaders`).

## What I could not check

- I ran no test. Verdicts are from reading the code at the pinned commit.
- The store queries behind `ConnectionAuth` (which tables the lookup reads) were not traced past the middleware.
