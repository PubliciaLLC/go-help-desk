---
title: "Review: pkg-dbgen (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-dbgen (recheck)

Second-pass accuracy review of [[pkg-dbgen]] at the pinned commit, after the fixes for the first review ([[pkg-dbgen-review]]). Reviewer: Fable.

## Summary verdict

**PASS WITH FIXES.** Both first-round fixes are applied and true. The new sample found two defects the first review missed, both in text the fixer did not touch: the `Queries` row says the struct holds prepared statements (WRONG; it holds one field), and rule 2 says the configuration gives pointers for nullable columns (IMPRECISE; the option is set and the generated structs have no pointer field at all). Both matter to a rebuilder who writes the methods by hand. Two defects in 22 claims is under the 10% line, and one wrong claim that is fixed is within the limit for this area.

Counts: 22 claims checked, 1 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). Counts redone with `grep -c` and `awk`. Importers by grep of the import path in non-test files. CI checked with `git grep` at the pinned sha and at `origin/v1.3.0-beta`. No Go test was run.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | `txrunner` imports `dbgen` directly | yes | `txrunner.go`: `q := dbgen.New(tx)`; `replyindex.go`: `dbgen.New(db).ReplySearchReady(ctx)` |
| 2 | `CONTRIBUTING.md` does tell contributors to regenerate | yes | `CONTRIBUTING.md`, section "Schema changes", step 3: run `sqlc generate` from `backend/`, review the diff, never hand-edit. The note says "after a schema or query change"; the section is headed for schema changes and its step 2 adds queries, so the wording holds |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `DBTX` has `ExecContext`, `PrepareContext`, `QueryContext`, `QueryRowContext` (Key types) | TRUE | `db.go` | none |
| 2 | "`Queries`: Holds the `DBTX` and the prepared statements." (Key types) | WRONG | `type Queries struct { db DBTX }`. One field. `sqlc.yaml` does not set `emit_prepared_queries`, and no generated file prepares a statement | see fix 1 |
| 3 | `WithTx` returns a `*Queries` bound to a transaction (Key types) | TRUE | `&Queries{db: tx}` | none |
| 4 | 369 `-- name:` lines and 369 `Querier` methods (Key types, rule 5) | TRUE | recounted: 369 and 369 | none |
| 5 | 46 structs in `models.go` (Key types) | TRUE | recounted: 46 | none |
| 6 | 31 query files, one generated file each (Key types) | TRUE | 31 in `queries/`; 34 in `dbgen` less `db.go`, `models.go`, `querier.go` | none |
| 7 | sqlc v1.31.1 in every file header (Responsibility, Open questions) | TRUE | no file in `dbgen` lacks the line | none |
| 8 | Rule 1: queries, schema, package and output, lines 4, 5, 8, 9 | TRUE | `sqlc.yaml` read; the engine is line 3 and is stated, not cited | none |
| 9 | "pointers for nullable columns" (rule 2) | IMPRECISE | `emit_pointers_for_null_types: true` is on line 12, as cited. The generated code does not follow it: `models.go` has 82 fields of `sql.Null*`, `uuid.NullUUID` or `pqtype.Null*` and no pointer field. With `database/sql` the option has no effect. A hand-written rebuild that used pointers would not compile against the stores | see fix 2 |
| 10 | Rule 3: the two `uuid` overrides at lines 14 and 19 | TRUE | read | none |
| 11 | Rule 4: `text[]` at line 25, arrays through `pq.Array` | TRUE | `attachment_reputation.sql.go`: `pq.Array(arg.KnownFeeds)` in `UpsertAttachmentReputation` | none |
| 12 | Rule 5 citation `queries/instance_secrets.sql:4` is a `-- name:` line | TRUE | line 4: `-- name: GetInstanceSecret :one` | none |
| 13 | Rule 6: no transaction or pool is held | TRUE | `Queries` has only `db` | none |
| 14 | Rule 7: no file under `.github` or `scripts` runs sqlc at the pinned commit; no `backend/Makefile` | TRUE | `git grep -i sqlc e732b69b -- .github scripts`: one line, the exclusion in `scripts/check-test-coverage.sh`. The rule names the pinned commit. The same grep on `origin/v1.3.0-beta` (which carries the sharded CI, #722) gives the same one line, so the statement also holds there | none |
| 15 | Every store package, `replyindex` and `txrunner` import it (Who calls it) | TRUE | grep: 22 store packages, `replyindex`, `txrunner` | none |
| 16 | `secretstore.go` and `tx.go` call queries directly (Who calls it) | TRUE | `InsertInstanceSecretIfAbsent`; `LockForFactorWrite` | none |
| 17 | `cmd/server` builds the `*Queries` in `run` (Who calls it) | TRUE | `main.go`: `q := dbgen.New(sqlDB)`. `unlock.go` and `resetfactors.go` build their own for the two subcommands; "the one" is true of `run` only | none |
| 18 | `internal/testutil` builds `Queries` (Who calls it) | TRUE | `testdb.go`, `isolateddb.go` | none |
| 19 | Never imported by a domain package (Imports) | TRUE | no importer under `internal/domain` | none |
| 20 | Hand-written SQL is in `replyindex` and one progress query in `cmd/server` (Security notes) | TRUE | grep for `QueryContext`, `ExecContext`, `QueryRowContext` outside `dbgen` in non-test code: `replyindex.go` and `cmd/server/prepare_reply_search.go` only | none |
| 21 | No test in the package (Tests) | TRUE | no `_test.go` file | none |
| 22 | The callout: nothing checks that contributors regenerated (rule 7 callout, added text) | TRUE | see claim 14 | none |

## Gaps

- The note does not name the nullable types a rebuilder must use. Fix 2 adds them.
- Statements are run with `ExecContext`, `QueryContext` and `QueryRowContext`; Flows names the first two.

## Diagram check

No diagram in the note.

## Required fixes

1. Key types, `Queries` row.

   Old text:

   ````text
   Holds the `DBTX` and the prepared statements. Its methods are the queries.
   ````

   New text:

   ````text
   Holds the `DBTX` and nothing else (no prepared statements: `emit_prepared_queries` is not set). Its methods are the queries.
   ````

2. Rule 2.

   Old text:

   ````text
   The configuration emits an interface (`Querier`), JSON tags on structs, and pointers for nullable columns.
   ````

   New text:

   ````text
   The configuration asks for an interface (`Querier`), JSON tags on structs, and pointers for nullable columns (`emit_pointers_for_null_types`). The last has no effect with `database/sql`: the generated structs use `sql.NullString`, `sql.NullTime`, `sql.NullBool` and the like, `uuid.NullUUID` and `pqtype.NullRawMessage`, and have no pointer field.
   ````

## Not checked

- That no generated statement concatenates input was not checked file by file.
- Nothing else. The type names in fix 2 were counted in `models.go`: `sql.NullTime` 29, `sql.NullString` 22, `uuid.NullUUID` 21, `pqtype.NullRawMessage` 4, `sql.NullInt32` 3, `sql.NullInt64` 2, `sql.NullBool` 1.
