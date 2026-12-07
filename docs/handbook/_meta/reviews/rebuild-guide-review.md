---
title: "Review: rebuild-guide"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: rebuild-guide

Accuracy review of [[rebuild-guide]] at the pinned sha. Reviewer: Fable. Not a zero-tolerance note. The review had one extra task: check that the milestone order is buildable, with no milestone that depends on a later one. No database-backed test was run.

## Verdict

**FAIL.** 31 claims checked: 1 wrong, 2 imprecise, 0 unverifiable. By count this is 3 of 31, just under the 10% line. The note fails on the one wrong claim, because it is the claim the note exists to make: that the order follows the code's dependencies and has one forward dependency. The import graph at the pinned commit has at least eight more. Every constant, default and citation that was sampled is correct.

## The order is not buildable as gated

The note says a milestone is done when its gate passes (Concepts), that "The order follows the code's own dependencies" (introduction), and that the dotted edge from M3 to M7 "is the one forward dependency" (figure caption). Measured with `go list -f '{{.ImportPath}}: {{.Imports}}'` over the production packages (no test files):

| Milestone | Package | Imports from a later milestone |
|---|---|---|
| M1 (code map) and M3 (authenticators) | `internal/middleware` | `domain/catalogue` (M5), `domain/viewer` (M6), `domain/connection` (M9), `ratelimit` (M3) |
| M2 item 6 (stores) | `database/ticketstore`, `groupstore`, `slastore`, `outboxstore`, `connectionstore`, and the rest | every domain package, M3 to M9. `database/userstore` imports `domain/connection` (M9) |
| M2 item 7 (setting policy) | `domain/admin` | `antivirus` (M8), `domain/auth` (M3), `domain/notification` (M7), `domain/ticket` (M4) |
| M3 | `domain/user` | `domain/audit` (code map in M4, chapter in M8) |
| M3 | `domain/registration`, `domain/passwordreset` | `domain/notification` (M7). This is the one the note declares |
| M4 | `domain/ticket` | `domain/catalogue` (M5), `domain/capability` and `domain/viewer` (M6), `domain/notification` (M7) |
| M6 | `domain/viewer` | `domain/catalogue` (M5): this one is in order |
| M8 | `domain/customfield` | `domain/capability`, `domain/viewer` (M6): in order |

The gates in [[rebuild-acceptance]] show the same thing:

- M1: `TestRootMux_Paths` builds the whole server with `newHarness` on a database (M2), turns connections on and reads the OAuth metadata documents (M9). `TestNoPlainTextErrorWriters` fails ("shrink the allow-list") until `handler_logo.go`, `handler_site_icon.go` (M8) and `spa.go` hold exactly 1, 2 and 2 plain-text writers. `TestHandleError_MapsSentinelsToStatus` names errors of the `ticket`, `group`, `auth`, `plugin`, `category` and `sla` packages (M3 to M8).
- M2: `TestTicketStore_TypeCategoryMismatch` needs the ticket store and domain (M4); `TestGroupStore_ForeignKeyViolations` needs groups (M5).
- M4: `TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA` and `TestReopen_EachFailingStepRollsEverythingBack` need SLA records (M8). `TestRepliesFor_RequesterDropsAuthorIDAndNotify` and `TestAllowedForViewer_FilterByRole` take a `viewer.Viewer` (M6).
- M5: `TestResolveQueue_GroupNotMemberRefused` builds `viewer.Viewer` values (M6).
- M6: `TestRoutePolicy_StepUpCounts` wants exactly 21 and 3 rows, and `TestCapability_EveryRouteHasACap` fails on a `RouteCaps` entry with no served route, so both pass only when every route exists (M9). The note says this for the goldens and not for these two.
- Every gate test in `internal/server` compiles with every other test file of that package. A test file of M3 cannot run "unchanged" while a test file of M9 in the same package does not compile.

A capable team can still build in this order, because a Go package can be built in part and grown. But then a milestone is not a package, the gate of M1 cannot close before M9, and the note must say so. As written, the reader is told there is one exception.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Target is version `1.3.0` (Scope) | TRUE | `backend/internal/version/version.go`: `var Version = "1.3.0"` | none |
| 2 | "The order follows the code's own dependencies" and "The dotted edge is the one forward dependency" (introduction, figure caption) | WRONG | The import table above | see Required fixes 1 |
| 3 | Accepted first arguments: `reset-factors`, `unlock`, `prepare-reply-search`; anything else exits 2 (M1.2) | TRUE | `TestServerArgsProblem`, `TestMainRefusesAStrayArgument` | none |
| 4 | `DATABASE_URL`, `BASE_URL`, `SESSION_SECRET` are required (M1.3) | TRUE | `config.go` lines 16, 20, 86: `required:"true"`; `JWT_SECRET` is not | none |
| 5 | Root mux routing (M1.4) | TRUE | `rootmux.go#NewRootMux`: `/mcp`, `/mcp/`, `/api/`, `/health`, `/.well-known/`, `/oauth/`, `/` | none |
| 6 | Decoder: over 1 MiB is 413, non-JSON type 415, unknown field 400 (M1.7) | TRUE | `respond.go`: `maxJSONBody = 1 << 20`, `MaxBytesReader`, `unsupported_media_type`, `DisallowUnknownFields` | none |
| 7 | Timeouts 15 s read, 30 s write, 120 s idle (M1.9) | TRUE | `cmd/server/main.go` lines 723 to 725 | none |
| 8 | 75 up migrations, `000001` to `000076`, no `000048` (M2.1) | TRUE | Recounted: 75 files; the only gap is before `000049`; last is 76 | none |
| 9 | 46 tables; `000028` creates and drops a temporary table (M2.2) | TRUE | Recounted: 47 distinct `CREATE TABLE` names including `m28_sla_resolution`, which `000028` drops | none |
| 10 | A test migrates to version 21 by hand and the server migrates the rest (M2.3, Rule 10) | TRUE | `TestMigrateReport_SaysWhatRan`: `m.Migrate(21)`, then `MigrateReport` from 21 to latest | none |
| 11 | The two report lines (M2.4) | TRUE | Same test: "database migrated from 21 to N", "database schema at N, no migrations needed" | none |
| 12 | sqlc: queries from `queries/`, package `dbgen`, interface, JSON tags, pointers for null (M2.5) | TRUE | `backend/sqlc.yaml` lines 3 to 12 | none |
| 13 | "One store package per domain area, each implementing the domain's interface", in M2 (M2.6) | IMPRECISE | True of the code. Not buildable in M2: the interfaces and types are in domain packages of M3 to M9 | see Required fixes 2 |
| 14 | Password 8 to 72 bytes (M3.1) | TRUE | `MinPasswordLength = 8`, `MaxPasswordLength = 72`; `TestValidatePassword` has the multi-byte cases | none |
| 15 | Two keys by HKDF; a secret under 32 characters stops the start (M3.2) | TRUE | `sessionkeys.go`: `ErrSessionSecretTooShort`, `len(secret) < sessionKeyLen`, two `hkdf.Key` calls | none |
| 16 | `RequireRole`: 401 with no actor; `RequireMFA`: 403 (M3.4) | TRUE | `TestRequireRole_NoActor_401`, `TestRequireMFA_NotPassed_403` | none |
| 17 | Fresh-proof window 15 minutes (M3.6) | TRUE | `auth/session.go`: `RecentAuthWindow = 15 * time.Minute` | none |
| 18 | The start refuses when `verification` is not queued or a queued channel has no sender (M3, Rule 6) | TRUE | `checkOutboxWiring`; `TestCheckOutboxWiring`, four cases | none |
| 19 | Description and reply limited to 50,000 bytes (M4.2) | TRUE | `MaxDescriptionLength = 50_000`, `MaxReplyLength = MaxDescriptionLength` | none |
| 20 | Three attempts on a deadlock or serialization failure (M4.4) | TRUE | `dbretry.Attempts = 3` | none |
| 21 | Auto-close every 5 minutes, cited to `main.go#autoCloseBatch` (M4.5) | IMPRECISE | The fact is true: `time.NewTicker(5 * time.Minute)` at `main.go` line 664. The citation does not say it: `autoCloseBatch = 500` is the page size | Cite `main.go#run` for the interval, or add "in pages of 500" for `autoCloseBatch` |
| 22 | Six personas: Anonymous, Guest, Requester, CC, Staff, Admin (M6.2) | TRUE | `capability.go` lines 32 to 37 | none |
| 23 | The route policy table lives in a test file (M6.4) | TRUE | `backend/internal/server/route_policy_test.go#routePolicy` | none |
| 24 | Outbox worker: poll 5 s, lease 10 min, send timeout 1 min, 8 attempts, backoff doubling from 30 s to 1 h (M7.3) | TRUE | `notify/outbox.go` lines 145 to 177 | none |
| 25 | 24 templates (M7.4) | TRUE | `ls backend/internal/server/notify/templates | wc -l` is 24; `TestGolden_CoversEveryTemplate` requires 24 | none |
| 26 | MCP body cap 1 MiB (M9.1) | TRUE | `mcp/server.go`: `MaxRequestBody = 1 << 20`; `TestHandler_OversizeBodyIs413WithJSONEnvelope` | none |
| 27 | `npm run build` is `tsc -b` then `vite build`; the six `package.json` lines (M10.1, M10.2) | TRUE | `frontend/package.json` lines 8, 29, 31, 39, 48, 75, 78 | none |
| 28 | SPA handler refuses API, MCP and OAuth paths with 404 (M10.4) | TRUE | `TestSPA_RefusesOAuthPaths`: `/oauth/`, `/.well-known/`, `/api/v1/x`, `/mcp/sse` are 404 | none |
| 29 | Image: three stages, `CGO_ENABLED=0`, uid 100 (M11.1) | TRUE | `backend/Dockerfile` lines 44, 59, 80, 134, 137 | none |
| 30 | Compose services and the `antivirus` profile; `testdb` (M11.2) | TRUE | `docker/docker-compose.yml` lines 8, 33, 39, 60, 113; `docker-compose.test.yml` line 24 | none |
| 31 | Edge case 5: the CSP copy test reads `frontend/scripts/csp-server.mjs` | TRUE | `TestFrontendCSPServerCopiesTheRealPolicy`: `os.ReadFile("../../../frontend/scripts/csp-server.mjs")` | none |

## Gaps a rebuilder would have to guess

- Which packages of a later milestone must exist, at least as types, before an earlier milestone compiles (the table above).
- That the test files of `internal/server` compile as one unit, so the server gates of M1 to M8 run only when the test files of M9 compile, or are brought in file by file.
- M5 item 3 (routing of new tickets) and M4 item 6 have no citation. They are summaries, with the rules in the chapters.

## Diagram check

The flowchart matches the text of the note. It is wrong where the text is wrong: it shows one forward edge.

## DESIGN.md disagreement

None found in the sections named ("Tech Stack", "Versioning Roadmap"). DESIGN.md gives no build order.

## Required fixes

1. Introduction and figure caption. Old: `The order follows the code's own dependencies: the schema before the stores, the stores before the services, identity before anything that asks who is calling, and the permission table before the features that read it.` and `The dotted edge is the one forward dependency`. New: state that the order is a reading and building order, that packages are grown across milestones, and list the forward dependencies of the table above (or reorder: catalogue and the viewer and capability types before tickets core; stores with their domain package, not in M2). Add the edges to the flowchart.
2. M2 item 6. Old: `One store package per domain area, each implementing the domain's interface.` New: `One store package per domain area, each implementing the domain's interface. A store is built with its domain package, in the milestone that builds that package; M2 builds the migration runner, the generated queries and the shared helpers.` Move `TestTicketStore_TypeCategoryMismatch` and `TestGroupStore_ForeignKeyViolations` to the gates of M4 and M5 in [[rebuild-acceptance]], or say that they close later.
3. M6, after "Grow the route map ...": add that `TestRoutePolicy_StepUpCounts` and the reverse half of `TestCapability_EveryRouteHasACap` pass only when every route exists.
4. Claim 21: correct the citation.

## Open questions in the note

Both are real. The first one (M5 before M4) is one case of the wider problem above: `domain/ticket` imports `domain/catalogue`, so the answer is not only about a seeded category.

## What could not be checked

- Whether every note named under "Read" exists and says what the milestone needs: the checker resolves the links (0 errors); the content of those notes is outside this review.
- The S1 / World B MFA work is not merged at the pinned commit. The note does not describe it.
