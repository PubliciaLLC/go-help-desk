---
title: Layering and dependencies recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Layering and dependencies recheck review

Second-pass accuracy review of [[layering-and-dependencies]] at the pinned commit, after the note failed the first review ([[layering-and-dependencies-review]]). Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 25 claims checked: 24 true, 0 wrong, 1 imprecise, 0 unverifiable. All four first-round findings are fixed and true. The import graph was measured again from scratch and matches the note in every row and every drawn edge. The one imprecise sentence is new text in rule 17 about which services fall back to the default logger; the fix is a few words.

## What was re-measured

Run from `backend/` at the pinned commit: `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...`, reduced to in-module paths, and the same for `.TestImports` and `.XTestImports` on `./internal/domain/...`.

- 67 packages in all; 25 under `internal/domain/`; `internal/database` has 25 sub-packages.
- The direct in-module imports of every package were listed and compared with rules 5, 9, 10, 11 and 13 and with every edge of the diagram.

## First-round findings, re-verified

| First-round # | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| 20 | WRONG: "every query is a sqlc query with bound parameters" | Security notes name the exception: the reply-search preparation in `internal/database/replyindex` and one progress query in `cmd/server/prepare_reply_search.go`; DDL from constant names; `SET LOCAL lock_timeout` built with `fmt.Sprintf` from a duration | FIXED, TRUE | `replyindex.go`: `DROP INDEX CONCURRENTLY IF EXISTS` plus `ix.name`; `fmt.Sprintf("SET LOCAL lock_timeout = '%dms'", ...)`; `prepare_reply_search.go` reads `pg_stat_progress_create_index`. None takes request input |
| 7 | IMPRECISE: what store packages import | Rule 5 names `ratelimitstore` and `reputationstore` (L2 interfaces), `authstore` to `userstore`, `txrunner` to `ticketstore`, `replyindex` to `dbgen` only | FIXED, TRUE | Measured: `ratelimitstore: dbgen, ratelimit`; `reputationstore: dbgen, reputation`; `authstore: database, auditstore, dbretry, userstore, dbgen, domain`; `txrunner: auditstore, dbretry, ticketstore, dbgen, domain`; `replyindex: dbgen` |
| 21 | IMPRECISE: diagram edges missing | Diagram adds the seven edges; caption says "the main import edges" and that `dbretry` and `testutil` are not drawn | FIXED, TRUE | See diagram check |
| 5 | Test builds not covered | Rule 3 says "in a non-test build" and names the `webauthn` test import | FIXED, TRUE | `go list` with `.TestImports`: only `domain/webauthn` imports `internal/testutil` |

## New claims sampled (not checked before, or text that changed)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `internal/server/notify` imports `authstore` too (Rule 9) | TRUE | Measured: `notify: config, authstore, domain, safehttp` | none |
| 2 | `internal/server` imports four store packages (Rule 9) | TRUE | Measured: `authstore`, `setupstore`, `ticketstore`, `userstore` | none |
| 3 | `internal/mcp` imports the domain, `middleware`, `apierr` and `version`, never the database (Rule 10) | TRUE | Measured exactly so | none |
| 4 | Nine leaves import nothing in the module (Rule 11) | TRUE | `antivirus`, `apierr`, `config`, `dbgen`, `ratelimit`, `reputation`, `safehttp`, `ui`, `version`: all empty | none |
| 5 | `updatecheck` imports only `domain/admin` (Rule 11) | TRUE | Measured | none |
| 6 | `cmd/server` is the only package that imports both the stores and `internal/server` (Rule 2) | TRUE for non-test builds | No other package imports `internal/server`; `internal/testutil` imports stores but not the server | none |
| 7 | sqlc: package `dbgen`, interface emitted, JSON tags, pointers for nullable columns; `uuid` to `uuid.UUID` or `uuid.NullUUID`; `text[]` to `[]string`; cited to lines 3, 8 and 14 (Rule 7) | TRUE | `backend/sqlc.yaml`: line 3 engine, line 8 package, line 14 first override; `emit_interface`, `emit_json_tags`, `emit_pointers_for_null_types` all true | none |
| 8 | No `init()` in the module; `gob.Register(auth.SessionData{})` is in `run()` (Rule 12) | TRUE | `grep 'func init()'`: none; `cmd/server/main.go` line 429 | none |
| 9 | The domain import table, all 25 rows (Rule 13) | TRUE | Measured row for row; `admin` is the only row with a path outside the domain | none |
| 10 | `domain/admin` uses `antivirus.Policy`, its constants and `ValidPolicy` (Rule 14) | TRUE | `domain/admin/service.go#Service.AttachmentScanPolicy` | none |
| 11 | `domain/user` imports `pgconn` to match SQLSTATE `23505` (Rule 15) | TRUE | `domain/user/service.go#isUniqueViolation` | none |
| 12 | `domain/auth` imports `net/http`, `crewjam/saml`, `samlsp`, `go-oidc`, `oauth2` and `golang-jwt/jwt/v5` (Rule 16) | TRUE | Measured third-party imports of the domain; `jwt/v5` is there and was not in the first-round list | none |
| 13 | `domain/webauthn` imports `net/http` to read the ceremony's request (Rule 16) | TRUE | `FinishRegistration` and `FinishLogin` take `*http.Request` | none |
| 14 | `user` logs a failed audit write and a failed rehash; `passwordreset` a failed audit write; `webauthn` a refused sign-in for a counter that did not advance (Rule 17) | TRUE | `user/service.go` lines 197, 660, 665; `passwordreset/service.go` line 172; `webauthn/service.go` line 212 | none |
| 15 | "`user` falls back to `slog.Default()` when no logger is injected" (Rule 17) | IMPRECISE | True of `user`, but stated of `user` alone. `passwordreset.NewService` and `webauthn.NewService` do the same when passed a nil logger (`if log == nil { log = slog.Default() }`). A reader takes the sentence to mean the other two require a logger | See required fix 1 |
| 16 | `connection` imports `log/slog` only to redact its inputs (Rule 17) | TRUE | `domain/connection/logvalue.go`: `LogValue` methods only; no logging call | none |
| 17 | No domain package imports `database/sql` or `os`; third-party list (Tests that pin it) | TRUE | Measured | none |

## Gaps a rebuilder would have to guess

None material. The note still has no test that holds the rule; it says so and gives the commands.

## Diagram check

All 31 edges were compared with the measured imports. Every edge drawn exists: `main` to `server`, `mcp`, stores, `notify`, `ui`, `cfg`, `mw`, `dbgen`, `upd` and the domain; `server` to `mw`, `notify`, stores, leaves, `cfg`, `upd`; `mcp` to `mw` and leaves (`apierr`, `version`); `mw` to leaves (`apierr`, `ratelimit`); `notify` to `cfg`, stores (`authstore`) and leaves (`safehttp`); stores to `dbgen` and leaves (`ratelimit`, `reputation`); five edges into the domain plus `upd`; the dotted `domain` to leaves edge is `admin` to `antivirus`. No drawn edge is false. `cmd/server` imports no leaf package directly and none is drawn.

## Required fixes

1. Rule 17. Old: `` `user` falls back to `slog.Default()` when no logger is injected. `` New: `All three fall back to slog.Default() when no logger is injected.`

## Open questions in the note

All three remain real.

## What I could not check

- I ran no test; the claims are structural and were measured with `go list` and `grep`.
- Whether each citation's symbol resolves is the checker's job.
