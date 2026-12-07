---
title: "Review: pkg-ui"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-ui

Accuracy review of [[pkg-ui]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS.**

A small note about a 21-line package. All nine checkable claims are true. The note has fewer than twelve falsifiable claims, so the whole note was checked. Its open question can be answered from the Dockerfile.

Counts: 9 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `backend/internal/ui/ui.go`, `backend/internal/server/rootmux.go`, `backend/cmd/server/main.go`, `backend/Dockerfile`. `git ls-files backend/internal/ui` was run.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `embeddedFS` embeds `dist` with `//go:embed dist` | key table | TRUE | `ui.go` | none |
| 2 | `FS` returns `dist` as a sub-file-system and panics if that fails | key table | TRUE | `fs.Sub(embeddedFS, "dist")`, then `panic` | none |
| 3 | Imports are `embed` and `io/fs` only | Imports | TRUE | `ui.go` import block | none |
| 4 | The SPA serves every path not under `/api/`, `/mcp`, `/oauth/`, `/.well-known/` or `/health` | Responsibility | TRUE | `NewRootMux`: `/mcp`, `/mcp/`, `/api/`, `/health`, `/.well-known/`, `/oauth/`, then `/` to the SPA | none |
| 5 | `main.go` passes `ui.FS()` to `server.NewSPAHandler` at line 538 | Who calls it | TRUE | line 538 | none |
| 6 | `backend/internal/ui/dist/index.html` is the only tracked file under `dist` | Build input | TRUE | `git ls-files` lists `dist/index.html` and `ui.go` | none |
| 7 | The package has no test file | Tests | TRUE | `ls backend/internal/ui` shows `dist` and `ui.go` | none |
| 8 | The package comment says the Dockerfile runs `npm run build` before the Go build | Build input | TRUE | comment: "(handled by the Dockerfile)" | none |
| 9 | "Whether a clean checkout builds the release image without a frontend build depends on the Dockerfile, which this note did not read" | Open questions | TRUE | true as a statement of what the author read. The answer: `backend/Dockerfile` runs `npm ci` (line 48) and `npm run build` (line 51) in a frontend stage and copies `/frontend/dist` to `./internal/ui/dist` (line 69) before the Go build | none |

## Gaps a rebuilder would have to guess

- The Dockerfile steps above belong in the note's Build input section, in place of the open question.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

The line number for `main.go` is in prose, not a citation, and is correct at the pin.

## Open questions in the note

Real when written, and answerable (claim 9).

## Required fixes

1. Open questions: replace the callout with the fact.

Old:

````text
> [!question] The `dist` directory is embedded, but only `index.html` is tracked. Whether a clean checkout builds the release image without a frontend build depends on the Dockerfile, which this note did not read in full. [[release-process]] should state it.
````

New:

````text
The release image always holds a real frontend build: `backend/Dockerfile` runs `npm ci` and `npm run build` in a frontend stage and copies `/frontend/dist` to `internal/ui/dist` before the Go build (lines 48, 51 and 69). Only a plain `go build` outside Docker embeds the tracked placeholder `index.html`.
````

## What could not be checked

The tests of the SPA handler in `internal/server` were not read.
