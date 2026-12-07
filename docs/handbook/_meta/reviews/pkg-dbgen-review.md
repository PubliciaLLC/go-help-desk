---
title: "Review: pkg-dbgen"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-dbgen

Accuracy review of [[pkg-dbgen]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**FAIL.** 14 claims checked: 0 wrong, 2 imprecise, 0 unverifiable.

Fourteen claims checked: 0 wrong, 2 imprecise (14%), above the 10% limit. Every count is right (369 queries and methods, 46 structs, 31 files). The CI statement is true at the pinned sha and is still true on `origin/v1.3.0-beta` after the CI sharding change (#722). The two repairs are one line each.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | 369 `-- name:` lines and 369 `Querier` methods (Key types, rule 5) | TRUE | Both counted: 369. | none |
| 2 | 46 structs in `models.go` (Key types) | TRUE | Counted: 46. | none |
| 3 | 31 query files and 31 generated files (Key types) | TRUE | Counted. | none |
| 4 | sqlc v1.31.1 (Responsibility) | TRUE | `db.go` header. | none |
| 5 | Imports (Imports) | TRUE | `go list`: context, database/sql, encoding/json, time, uuid, pq, pqtype. | none |
| 6 | `DBTX` has four methods (Key types) | TRUE | `db.go`. | none |
| 7 | `sqlc.yaml` lines 4, 5, 8, 9 (rule 1) | TRUE | Read. | none |
| 8 | `sqlc.yaml` lines 10, 11, 12 (rule 2) | TRUE | Read. | none |
| 9 | `sqlc.yaml` lines 14 and 19 for the uuid overrides, 25 for `text[]` (rules 3, 4) | TRUE | Read. | none |
| 10 | No file under `.github` or `scripts` runs sqlc; `backend/Makefile` does not exist (rule 7) | TRUE | `git grep sqlc` at the pinned sha finds one line, an exclusion in `scripts/check-test-coverage.sh`. The same on `origin/v1.3.0-beta` (203c9bd1, the CI sharding). | none |
| 11 | No test in the package (Tests) | TRUE | No `_test.go` file. | none |
| 12 | `tx.go` calls a query directly (Who calls it) | TRUE | `q.LockUserForFactorWrite`. | none |
| 13 | "`replyindex`, `txrunner` (which uses it through the stores)" (Who calls it) | IMPRECISE | `txrunner.go` imports `dbgen` and calls `dbgen.New(tx)` and `q.EnqueueNotification` itself. | See fixes. |
| 14 | "Whether the team regenerates by hand before each commit is not written down." (rule 7 callout) | IMPRECISE | `CONTRIBUTING.md` tells a contributor to run `sqlc generate` from `backend/` for a schema change and to review the diff. Nothing enforces it, which is the real point. | See fixes. |

## Gaps

- The note does not say which sqlc command regenerates the package or from which folder; `CONTRIBUTING.md` does.

## Diagram check

No diagram in the note.

## Required fixes

1. Old text:

   ````text
   `replyindex`, `txrunner` (which uses it through the stores)
   ````

   New text:

   ````text
   `replyindex` and `txrunner`, which both import it directly (`txrunner` builds `dbgen.New(tx)` for each transaction)
   ````

2. Old text:

   ````text
   Whether the team regenerates by hand before each commit is not written down.
   ````

   New text:

   ````text
   `CONTRIBUTING.md` tells contributors to run `sqlc generate` from `backend/` after a schema or query change; nothing checks that they did.
   ````

## Not checked

- The claim that no generated statement concatenates input was not checked file by file.
