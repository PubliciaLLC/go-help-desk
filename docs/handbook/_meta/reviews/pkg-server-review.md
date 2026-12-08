---
title: "Review: pkg-server"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-server

Accuracy review of [[pkg-server]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (authorisation: the router, its guards and the MCP chain).

## Summary verdict

**FAIL.**

Zero-tolerance note with one wrong claim. The order of the twelve root middlewares and of the MCP chain is exactly right, the four file and test counts are right, and every limiter row is right. But the list of guarded routes that sit directly under `/api/v1` says there are six and leaves out the three public catalogue routes (`GET /categories` and the two below it), which have a guard of their own that appears nowhere in the note. In a note whose job is the route and guard map, that is a wrong count and a missing authorisation rule. Two lists are also incomplete.

Counts: 26 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `server.go` (`New`, `buildRouter`, `ProtectMCP`, `mcpEnabled`, the options), `rootmux.go`, `origin_guard.go`, `security_headers.go`, `respond.go`, `connections.go`, `reputation.go`, `routes.go` in `backend/internal/server`; `backend/internal/config/config.go`; `backend/cmd/server/main.go`. `go list` for the imports.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 73 non-test Go files at the top level | Responsibility | TRUE | `ls *.go` without `_test`: 73 | none |
| 2 | 41 of them are `handler_*.go` | Responsibility | TRUE | 41 | none |
| 3 | 463 test files at the top level | Responsibility | TRUE | `ls *_test.go`: 463 (also 463 tracked files, so the worktree adds none) | none |
| 4 | 2,434 `Test` functions | Responsibility | TRUE | `grep -h '^func Test' *_test.go`: 2,434 | none |
| 5 | The twelve root middlewares, in order | REST router | TRUE | `buildRouter` lines 863 to 889: `ClientAddress`, `RequestID`, `jsonRecoverer`, `requestLogger`, `securityHeaders`, `origin.wrap`, `reputationDeadline`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ActorLimit`, `Provenance` | none |
| 6 | `NotFound` and `MethodNotAllowed` are set before any `Route` or `Mount` | REST router | TRUE | lines 898 and 899, before `/health` at 902 | none |
| 7 | The public routes under `/api/v1`: `GET /site`, `/logo`, `/branding/icons/{file}`, `/branding/manifest.webmanifest`, `/setup/status`, `POST /setup` | REST router | TRUE | lines 906 to 914 | none |
| 8 | The mounted sub-routers: `/auth`, `/tickets`, `/guest`, `/connect`, `/groups`, `/admin`, `/me` | REST router | TRUE | seven `Mount` calls | none |
| 9 | "Six routes sit directly under `/api/v1` with their own guards: `GET /tags`, `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, `GET /staff` and `GET /users/lookup`." | REST router | WRONG | nine do. Lines 946 to 949 add a group of three: `GET /categories`, `GET /categories/{id}/types` and `GET /categories/{id}/types/{typeId}/items`, behind `s.requireSignedInOrGuestsEnabled`, `s.catalogueScope` and `BuildViewer(s.buildCatalogueViewer)`. Neither the routes nor `requireSignedInOrGuestsEnabled` appear anywhere in the note, though the key table lists `buildCatalogueViewer` | see fix 1 |
| 10 | The MCP chain, outermost first | MCP chain | TRUE | `ProtectMCP`: `ClientAddress(securityHeaders(RequestID(jsonRecoverer(requestLogger(origin.wrap(mcpEnabled(chain)))))))`; chain is `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ConnectionAuth`, `mcpChallenge`, `RequireRole(admin, staff, user)`, `RequireMFA`, `ActorLimit`, `Provenance`, `BuildViewer`, handler | none |
| 11 | `mcpEnabled` answers 404 `not_found` while the setting is off and 500 when it cannot be read | key table | TRUE | lines 181 to 195 | none |
| 12 | `originGuard`: an `Origin` other than the configured one is refused whatever the method; the SAML ACS POST is exempt; with no `Origin`, an unsafe method with `Sec-Fetch-Site` other than `same-origin` or `none` is refused; 403 `origin_not_allowed` | key table | TRUE | `refuses` and `wrap` in `origin_guard.go` | none |
| 13 | `securityHeaders` sets `Cache-Control: no-store` for the API, OAuth and MCP paths | key table | TRUE | `noStorePath`: `/api/`, `/oauth/`, `/mcp`, `/mcp/` | none |
| 14 | `decodeJSON`: 1 MiB cap, 415 unless JSON, 400 `unknown_field`, 400 for trailing data | key table | TRUE | comment on `decodeJSON`; `maxJSONBody = 1 << 20`. The comment also lists 413 `request_too_large` and 400 for an empty body, which the note leaves out | none |
| 15 | `Option`: "`WithReputationLookup`, `WithPasskeysUnavailable`, `WithAuditStore`, `WithPasswordReset`, `WithSetupStore`, `WithRateLimitStore`, `WithEmailHealth`, `WithConnections`" | key table | IMPRECISE | eight of eleven. Missing: `WithEmailTemplates` (`handler_admin_email_templates.go`), `WithWebhookRedeliverer` (`handler_admin_webhook_history.go`) and `WithSiteIcons` (`handler_site_icon.go`). [[pkg-siteicon]] relies on the last one | see fix 2 |
| 16 | "the server builds two stores directly (`authstore`, `setupstore`, `ticketstore`, `userstore` are imported)" | Imports | IMPRECISE | the sentence contradicts itself: four database packages are imported (`go list` confirms the four) | see fix 3 |
| 17 | `loginLimiter`: `AUTH_RATE_LIMIT_PER_MINUTE`, default 10, per minute | Limiters | TRUE | `config.go` default 10; `server.go` line 664 | none |
| 18 | `guestResendLimiter` and `passwordResetLimiter`: 1 per 5 minutes | Limiters | TRUE | lines 665 and 676 | none |
| 19 | `guestRefusalLimiter` 20 an hour; `onBehalfMailLimiter` 40 an hour | Limiters | TRUE | `guestRefusalsPerHour = 20`, `onBehalfMailPerHour = 40` | none |
| 20 | `templateTestLimiter`: 5 per 10 minutes | Limiters | TRUE | `templateTestsPerWindow = 5`, `templateTestWindow = 10 * time.Minute` | none |
| 21 | `actorLimiter`: `ACTOR_RATE_LIMIT_PER_MINUTE`, default 300 | Limiters | TRUE | `config.go` default 300 | none |
| 22 | `oauthAuthorizeLimiter` 60 a minute; `oauthTokenLimiter` default 600; `oauthRevokeLimiter` 600; `connectPageLimiter` 60 | Limiters | TRUE | `connections.go` constants; `OAUTH_RATE_LIMIT_PER_MINUTE` default 600 | none |
| 23 | With no store supplied the server uses `unconfiguredRateStore`, which errors on every call | Limiters | TRUE | `errRateStoreMissing` from each method | none |
| 24 | `reputationRequestBudget` is 5 seconds | key table | TRUE | `const reputationRequestBudget = 5 * time.Second` | none |
| 25 | `main.go` calls `server.New` (line 481), `ProtectMCP` (535), `NewRootMux` (538) | Who calls it | TRUE | all three line numbers are right at the pin | none |
| 26 | The package does not import `internal/mcp` | Imports | TRUE | `go list` shows no `internal/mcp` | none |

## Gaps a rebuilder would have to guess

- The two OAuth registration limits are given as "per hour" with no number: `oauthRegisterPerHour` is 20 and `oauthRegisterAddrPerHour` is 200 (`connections.go`).
- `AUTH_THROTTLE_DELAY` (`s.loginThrottleDelay`) is set in `New` next to the limiters and feeds `tarpitIfExceeded`. Not named.
- `requireSignedInOrGuestsEnabled` and `catalogueScope` are route guards the note never mentions (see claim 9).
- `s.allowProbe = buildAllowProbe(r)` is the last step of `buildRouter` and is what `methodNotAllowed` uses. Not named.
- The guards on each of the nine direct routes are "on the route lines"; a rebuilder has to open the code. A five-column table (route, role, MFA, resource, viewer) would close it: `/staff` and `/users/lookup` have no `BuildViewer`, and `/users/lookup` has `DenyMachineCredentials` in place of `RequireResource`.
- No test is named that pins the middleware order. The note says so itself.

## Diagram check

No diagram in the note. The two numbered lists stand in for one and both match the code.

## Citations and uncited statements

Sampled citations support their sentences. The claim about the six routes cites `buildRouter`, which contradicts it.

## Open questions in the note

Both are real. The second repeats the import departure that [[layering-and-dependencies]] owns.

## Required fixes

1. REST router (claim 9).

Old:

````text
Six routes sit directly under `/api/v1` with their own guards: `GET /tags`, `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, `GET /staff` and `GET /users/lookup`.
````

New:

````text
Nine routes sit directly under `/api/v1` with their own guards. Six need a signed-in account: `GET /tags`, `GET /statuses`, `GET /dashboard`, `GET /reports/kpi`, `GET /staff` and `GET /users/lookup`. Three are the public catalogue reads, in one group behind `s.requireSignedInOrGuestsEnabled`, `s.catalogueScope` and `BuildViewer(s.buildCatalogueViewer)`: `GET /categories`, `GET /categories/{id}/types` and `GET /categories/{id}/types/{typeId}/items`.
````

2. Key table, `Option` (claim 15).

Old:

````text
Functional options: `WithReputationLookup`, `WithPasskeysUnavailable`, `WithAuditStore`, `WithPasswordReset`, `WithSetupStore`, `WithRateLimitStore`, `WithEmailHealth`, `WithConnections`
````

New:

````text
Functional options, eleven in all: `WithReputationLookup`, `WithPasskeysUnavailable`, `WithAuditStore`, `WithPasswordReset`, `WithSetupStore`, `WithRateLimitStore`, `WithEmailHealth` (in `server.go`), `WithConnections` (`connections.go`), `WithEmailTemplates` (`handler_admin_email_templates.go`), `WithWebhookRedeliverer` (`handler_admin_webhook_history.go`) and `WithSiteIcons` (`handler_site_icon.go`)
````

3. Imports (claim 16).

Old:

````text
the server builds two stores directly (`authstore`, `setupstore`, `ticketstore`, `userstore` are imported).
````

New:

````text
the server imports four database packages directly (`authstore`, `setupstore`, `ticketstore`, `userstore`).
````

## What could not be checked

No test was run; the server package's tests need Postgres and the review rules forbid running that package. `routes.go` was read only for the tag and passkey groups. `handleError`, `requestLogger`, `jsonRecoverer`, the doors and `spa.go` were not read.
