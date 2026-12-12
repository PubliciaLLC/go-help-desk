---
title: Layering and dependencies review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Layering and dependencies review

Accuracy review of [[layering-and-dependencies]] at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL (narrowly).** 21 claims checked: 18 true, 1 wrong, 2 imprecise, 0 unverifiable. Three of 21 (14%) is over the 10% line. The measured import graph is right: the package counts, the whole domain table (all 25 rows) and the four listed departures were re-measured and match. The one wrong claim is the Security note ("every query is a sqlc query"); the two imprecise ones are the store-import rule and the diagram's edges. I also found one departure the note does not list (a domain package's tests import the database layer).

## What was re-measured

Run from `backend/` at the pinned commit.

- `go list ./...` gives 67 packages; `go list ./internal/...` 66; `go list ./internal/domain/...` 25; `go list ./internal/database/...` 26 (the root and 25 sub-packages: 22 `*store`, `txrunner`, `dbretry`, `replyindex`).
- `go list -deps` on each of the 25 domain packages, filtered to module paths outside `internal/domain/`: one line only, `admin -> internal/antivirus`. No other in-module violation exists in non-test builds.
- Direct imports of every domain package (`go list -f` with `.Imports`): identical to the table under rule 13, row for row.
- Third-party and notable standard-library imports in the domain: `user` imports `github.com/jackc/pgx/v5/pgconn`; `auth` imports `net/http`, `github.com/crewjam/saml`, `github.com/crewjam/saml/samlsp`, `github.com/coreos/go-oidc/v3/oidc`, `golang.org/x/oauth2`; `webauthn` imports `net/http`; `user`, `passwordreset`, `webauthn`, `connection` import `log/slog`. No domain package imports `database/sql`, `os`, or any pgx package other than `pgconn`.
- `grep` for `func init(` in the module: none.
- No lint or test enforces the rule (no depguard configuration, no test that lists imports).

## Claims

Paths are under `backend/` .

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | 67 packages, 1 `main` and 66 under `internal/`, 25 domain (intro) | TRUE | counts above | none |
| 2 | Four layers; no package imports outward (Rules 1) | TRUE | Full edge list measured: no L2 package imports `server`, `server/notify`, `mcp`, `middleware` or `ui`; no L3 package imports L1 | none |
| 3 | `internal/database` has 25 sub-packages (Rules 1 table) | TRUE | count above | none |
| 4 | `cmd/server` is the only package importing both the stores and the HTTP server (Rules 2) | TRUE | Only `cmd/server` imports `internal/server` | none |
| 5 | No domain package imports `database`, `dbgen`, `server`, `middleware`, `mcp` or `config` (Rules 3) | TRUE for non-test builds | `go list -deps` above. But see the unlisted departure below: `domain/webauthn`'s tests import `internal/testutil` | Add "in non-test builds" and list the test exception |
| 6 | The domain declares its persistence as interfaces (Rules 4) | TRUE | `domain/ticket/store.go` (`Store`, `Atomic`), `domain/audit/audit.go#Store`, `domain/notification` (`Outbox`, `Dispatcher`) | none |
| 7 | "Store packages import the domain ..., `internal/dbgen`, and sometimes `internal/database`, `auditstore` and `dbretry`" (Rules 5) | IMPRECISE | Measured: `ratelimitstore` imports `dbgen` and `internal/ratelimit` and no domain package; `reputationstore` imports `dbgen` and `internal/reputation` and no domain package; `replyindex` imports only `dbgen`; `authstore` also imports `userstore`; `txrunner` also imports `ticketstore` | New: `Store packages import the package whose interface they implement (a domain package, or for ratelimitstore and reputationstore the L2 packages internal/ratelimit and internal/reputation), internal/dbgen, and sometimes internal/database, auditstore, dbretry; authstore also imports userstore and txrunner imports ticketstore.` |
| 8 | `txrunner` is separate to avoid a cycle (Rules 6) | TRUE | `ticketstore` imports `internal/database`; `txrunner` imports `ticketstore` | none |
| 9 | `dbgen` is generated from `queries/` with the migrations as schema, interface emitted, `uuid` mapped; imports nothing in the module (Rules 7) | TRUE | `sqlc.yaml` lines 3 to 18; import list empty | Rebuilder detail: `emit_json_tags` and `emit_pointers_for_null_types` are on, nullable `uuid` maps to `uuid.NullUUID`, `text[]` to `[]string` |
| 10 | `server.Server` holds concrete service pointers; the interface fields are narrow contracts (Rules 8) | TRUE | `internal/server/server.go#Server`; the comment above `ProtectMCP` names `OAuthClientLookup`, `AuthStoreIface`, `APIKeyAuthFunc` | The struct also has other interface-typed fields (`plugin.Registry`, `SessionStore`, `emailtemplate.Store`, `siteicon.Store`, `webauthn.Store`, `audit.Store`, `ratelimit.Store`, `reputation.Store`, `notification.HealthReader`); "stores, the plugin registry, the API key lookup" covers them loosely |
| 11 | `internal/server` imports four store packages: `authstore`, `setupstore`, `ticketstore`, `userstore` (Rules 9) | TRUE | measured import list | Also true and unsaid: `internal/server/notify` imports `authstore` |
| 12 | `internal/mcp` imports the domain, `middleware`, `apierr`, `version`, never the database (Rules 10) | TRUE | measured import list | none |
| 13 | Leaves: `antivirus`, `apierr`, `config`, `dbgen`, `ratelimit`, `reputation`, `safehttp`, `ui`, `version`; `updatecheck` imports only the domain (Rules 11) | TRUE | measured import lists (`dbretry` is a leaf too) | none |
| 14 | No `init()` in the module; `gob.Register` is in `run()` (Rules 12) | TRUE | grep; `cmd/server/main.go#run` | none |
| 15 | Domain-internal import table (Rules 13) | TRUE | all 25 rows match | none |
| 16 | `domain/admin` imports `internal/antivirus` for `Policy`, its constants and `ValidPolicy` (Rules 14) | TRUE | `domain/admin/service.go#Service.AttachmentScanPolicy` and the setter below it | none |
| 17 | `domain/user` imports `pgconn` for SQLSTATE `23505` (Rules 15) | TRUE | `domain/user/service.go#isUniqueViolation` | none |
| 18 | `domain/auth` and `domain/webauthn` import `net/http` and do network I/O (Rules 16) | TRUE | `domain/auth/saml.go#fetchIdPMetadata`, `#onACSError`; `domain/auth/oidc.go` (`oidc.NewProvider`, `Exchange`); `domain/webauthn/service.go#Service.FinishLogin` takes `*http.Request` | `auth` also imports `github.com/crewjam/saml` and `github.com/golang-jwt/jwt/v5`; `onACSError` redirects or delegates to the library's error writer |
| 19 | Three domain services log; `connection` imports `log/slog` only for redaction (Rules 17) | TRUE | `user/service.go` (three `s.log.ErrorContext` calls), `passwordreset/service.go`, `webauthn/service.go`; `connection/logvalue.go` | `user` defaults to `slog.Default()` when no logger is injected |
| 20 | "The layering keeps SQL in one layer, so every query is a sqlc query with bound parameters" (Security notes) | **WRONG** | `internal/database/replyindex/replyindex.go` runs about 20 hand-written statements through `database/sql`, including DDL built by concatenating a constant index name (`CREATE INDEX CONCURRENTLY IF NOT EXISTS ...`, `DROP INDEX CONCURRENTLY IF EXISTS ...`) and `SET LOCAL lock_timeout` built with `fmt.Sprintf` from a duration. `cmd/server/prepare_reply_search.go` (L0) runs one raw `SELECT` on `pg_stat_progress_create_index`. None takes user input, so this is not a defect, but the sentence is false as written | See required fixes 1 |
| 21 | Diagram: "the import edges between them" | IMPRECISE | Missing edges that exist: `cmd/server` to the domain, `config`, `middleware`, `dbgen` and `updatecheck`; `internal/server` to `updatecheck`; `internal/server/notify` to `safehttp` (leaves). `internal/testutil` and `dbretry` are not drawn | Add the edges, or change the caption to "the main import edges" |

Edge case 1 (nothing fails when a domain package imports a store) is TRUE: no test or lint holds the rule.

## A departure the note does not list

`domain/webauthn`'s test files import `internal/testutil`, which imports `internal/database`, `auditstore`, `ticketstore`, `replyindex` and `dbgen`. So `go list -deps -test ./internal/domain/webauthn` shows the database layer. Rule 3 is true only for non-test builds. The test proposed under Edge cases (run `go list -deps` on `internal/domain/...`) would pass with this in place; say whether test imports are meant to be covered.

## Gaps a rebuilder would have to guess

1. Which layer `internal/server/notify` reaches into: it imports `authstore` (L2) as `internal/server` does. Rule 9 names only `internal/server`.
2. Why `ratelimitstore` and `reputationstore` exist as stores for L2 packages, not domain packages (claim 7). A rebuilder following rule 5 would put `ratelimit` and `reputation` in the domain or look for domain interfaces that are not there.
3. The measurement commands under "Tests that pin it" do not cover third-party imports (`pgconn`, `net/http`), which is how rules 15 and 16 were found. Add the command for that, for example listing `.Imports` and filtering for a dot in the path.
4. `internal/testutil` is placed in L2 but is test support imported only from tests; say so.

## Diagram check

Every edge drawn exists. The dotted `domain -> leaves` edge is the `admin -> antivirus` import. Seven real edges are missing (claim 21). `updatecheck -> domain` is drawn; `server -> updatecheck` is not.

## Required fixes

1. Security notes. Old: `The layering keeps SQL in one layer, so every query is a sqlc query with bound parameters. The departures in rules 14 to 16 do not add SQL to the domain.` New: `The layering keeps SQL out of the transports and the domain. Almost every query is a sqlc query with bound parameters; the exception is the reply-search preparation (internal/database/replyindex, and one progress query in cmd/server/prepare_reply_search.go), which runs hand-written statements, including index DDL built from constant names. None of them takes request input. The departures in rules 14 to 16 do not add SQL to the domain.` Cite `backend/internal/database/replyindex/replyindex.go#Preparer.Prepare`.
2. Rules 5 (claim 7).
3. Diagram edges or caption (claim 21).
4. Rules 3: add "in non-test builds" and the `webauthn` test import.

## Open questions in the note

All three are real. The quoted `.claude/CLAUDE.md` sentences are in its sections "Project layout" and "Error handling", and the layout list there omits the nine packages named.

## What I could not check

- Whether the citation `backend/internal/domain/webauthn/service.go#NewService` and the others resolve is the checker's job; I checked that the symbols say what the sentences claim, not the checker's matching.
- I ran no test; this note's claims are structural and were measured with `go list` and `grep`.
