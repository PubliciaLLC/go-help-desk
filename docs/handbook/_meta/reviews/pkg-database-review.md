---
title: "Review: pkg-database"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-database

Accuracy review of [[pkg-database]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 15 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Fifteen claims, all true. One diagram branch and one citation form need a touch.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports (Imports) | TRUE | `go list`: migrate and its two drivers, uuid, pgxpool, `dbgen`. | none |
| 2 | `dbretry` imports only `pgconn` (Imports) | TRUE | `dbretry.go`. | none |
| 3 | `Attempts` is 3 (Key types) | TRUE | `const Attempts = 3`. | none |
| 4 | Retryable codes `40P01` and `40001` (rule 14) | TRUE | `IsRetryable`. | none |
| 5 | `Pause` waits 10 ms plus 0 to 40 ms (Key types, rule 16) | TRUE | `10*time.Millisecond + rand.N(40*time.Millisecond)`. | none |
| 6 | `Do` returns the first non-retryable error, the last error, or the context error (rule 15) | TRUE | `Do`. | none |
| 7 | `ReplySearchSchemaSQL` reads migration 000062 (Key types) | TRUE | `migrations/000062_reply_search.up.sql`. | none |
| 8 | `MigrateReport`: `Up` once, `ErrNoChange` is not an error, `From = To` on no change (rules 4, 5) | TRUE | `migrate.go`. | none |
| 9 | Version 0 for a database never migrated (rule 6) | TRUE | `schemaVersion` maps `ErrNilVersion` to 0. | none |
| 10 | `InSnapshot`: REPEATABLE READ, read-only; nil database runs directly (rules 9, 10) | TRUE | `tx.go`. | none |
| 11 | `LockForFactorWrite` maps `sql.ErrNoRows` to false, nil (rule 11) | TRUE | `tx.go`. | none |
| 12 | `ON CONFLICT (name) DO NOTHING` at `instance_secrets.sql:2` (rule 12) | TRUE | Line 2. | none |
| 13 | Ten converters (Key types) | TRUE | `convert.go` has the ten functions. | none |
| 14 | Callers: `main.go`, `unlock.go`, `resetfactors.go`, `prepare_reply_search.go`, testutil (Who calls it) | TRUE | grep. | none |
| 15 | `TestMigrateReport_SaysWhatRan` runs from 21 (Tests) | TRUE | `m.Migrate(21)`. | none |

## Gaps

- The Flows caption cites `cmd/server/main.go` "lines around 219 and 225". The numbers are right today, but the conventions forbid citing Go by line; cite `main.go#run`.

## Diagram check

One nit. In the diagram the second `schemaVersion` read sits only in the "applied" branch. The code reads the version after `Up` on both branches and then sets `From = To` when nothing changed.

## Required fixes

1. Old text:

   ````text
   (`cmd/server/main.go`, lines around 219 and 225)
   ````

   New text:

   ````text
   (`cmd/server/main.go`, function `run`)
   ````

## Not checked

- Postgres tests read, not run.
