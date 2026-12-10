---
title: "Review: moc-code-map"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-code-map

Accuracy review of [[moc-code-map]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

The map lists 42 backend notes and 6 frontend notes, 48 in all; every one exists, every path label is right (each of the 48 was checked against `go list` or `ls`), and all 48 are in the inventory. The opening sentence promises more than the list holds: it says one note per backend package and per top-level frontend source folder, and four frontend folders and `backend/cmd/server` have none. The coordinator has already decided to add three notes for them; they are not yet in the map or the inventory.

Counts: 10 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. The 48 wikilinks were resolved against the two folders and against `_meta/note-inventory.md`; the path labels were compared with `go list ./...` in `backend` and with `ls frontend/src`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 42 backend notes listed | Notes, Backend | TRUE | 42 links; `ls 90-code-map/backend` has 42 files; the names match | none |
| 2 | 6 frontend notes listed | Notes, Frontend | TRUE | 6 links; 6 files | none |
| 3 | Every note is listed in the inventory | introduction | TRUE | each of the 48 names has a row whose map column is `moc-code-map`; the inventory has 49 such rows, the 49th being the map itself | none |
| 4 | The 25 domain labels match packages | Notes, Backend | TRUE | `ls backend/internal/domain` has exactly the 25 folders named | none |
| 5 | The other backend labels match packages | Notes, Backend | TRUE | `go list`: `antivirus`, `apierr`, `config`, `database`, `dbgen`, `mcp`, `middleware`, `ratelimit`, `reputation`, `safehttp`, `server`, `server/notify`, `testutil`, `ui`, `updatecheck`, `version` | none |
| 6 | The six frontend labels match folders | Notes, Frontend | TRUE | `frontend/src/api`, `components`, `lib`, `pages`, `pages/admin`, `store` all exist | none |
| 7 | `pkg-database-stores` label: one table of all store packages | Notes, Backend | TRUE | `backend/internal/database` has 22 subpackages whose name ends in `store`, plus `dbretry`, `txrunner`, `replyindex` and `migrations` | none |
| 8 | `pkg-database` label: "core: migrate, tx, txrunner, dbretry, secretstore" | Notes, Backend | TRUE | `migrate.go`, `tx.go` and `secretstore.go` are files of the package; `txrunner` and `dbretry` are subpackages. The label mixes the two without saying so | none |
| 9 | "One note per backend package and per top-level frontend source folder" | introduction | IMPRECISE | not yet. `frontend/src` has nine folders: `api`, `assets`, `components`, `hooks`, `lib`, `pages`, `store`, `styles`, `test`. Four (`assets`, `hooks`, `styles`, `test`) have no note. `backend/cmd/server`, the package that wires everything and starts every goroutine, has none. The store packages share one note by design, and `database/replyindex` is neither a store nor named in the `pkg-database` label (it is described inside [[pkg-database-stores]]) | see fix 1 |
| 10 | "notes not yet written are `planned` there" | introduction | TRUE | all 48 listed notes are written (`draft`). The map's own frontmatter still says `status: planned` | none |

## Gaps a rebuilder would have to guess

- The three notes the coordinator decided on are missing from the map and from the inventory: `pkg-cmd-server`, `fe-hooks` and `fe-misc` (assets, styles, test). Until they exist the frontend area checklist in the conventions ("every top-level `frontend/src/` folder has a code-map note") is not met.
- `frontend/src/router.tsx`, `App.tsx` and `main.tsx` sit at the top of `src`. The router is covered by [[fe-pages]]; the other two are covered nowhere.
- The map's status is `planned` though its list is complete for what exists. It should move to `draft` when the three notes are added.
- A map of content "holds no rules", and this one holds none. Correct.
- The checker's package coverage does not recognise these notes. `tools/handbookcheck` prints 67 warnings of the form "package backend/internal/domain/tag has no note named pkg-internal-domain-tag": it derives the expected note name from the full path, and the notes are named from the last path element (`pkg-tag`). Only `backend/cmd/server` is a true gap (`pkg-cmd-server`). Either the checker's naming rule or the note names must change, or the warning can never clear. This is a tooling finding, outside this note; it is recorded here because the map is where a reader would look.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

A map carries no citations. None needed.

## Open questions in the note

The note has no open questions. It should have one line for the three planned notes.

## Required fixes

1. Introduction (claim 7).

Old:

````text
One note per backend package and per top-level frontend source folder: what it owns, what it may import, its key symbols, who calls it and which chapters it serves.
````

New:

````text
One note per backend package under `backend/internal` (the database store packages share one note) and one for each of six frontend source folders: what it owns, what it may import, its key symbols, who calls it and which chapters it serves. Not yet covered: `backend/cmd/server`, and the frontend folders `hooks`, `assets`, `styles` and `test`. Three notes are planned for them: `pkg-cmd-server`, `fe-hooks` and `fe-misc`.
````

## What could not be checked

The contents of the 24 notes outside this reviewer's set (packages a to p, and `pkg-notify`) were not read; only their existence and labels were checked.
