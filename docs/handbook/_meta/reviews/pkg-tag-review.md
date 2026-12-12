---
title: "Review: pkg-tag"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-tag

Accuracy review of [[pkg-tag]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

Seventeen of eighteen sampled claims are true, including the two rules the author flagged as surprising (any lookup error leads to a create; the `LIKE` prefix is not escaped). One rule omits that the search prefix is lower-cased. One open question can be closed from the migration.

Counts: 18 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `tag.go`, `service.go`, `store.go`, test names in `backend/internal/domain/tag`; `backend/queries/tags.sql`; `backend/internal/database/tagstore/tagstore.go`; `backend/internal/database/migrations/000004_tags.up.sql`; `backend/internal/server/routes.go`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `Tag`: ID, name, created time, `DeletedAt` omitted from JSON when nil | key table | TRUE | struct tags | none |
| 2 | Imports: `context`, `errors`, `fmt`, `strings`, `time`, `uuid` | Imports | TRUE | import blocks of the three files | none |
| 3 | Rule 1: `Resolve` trims and lower-cases before any lookup | Rules | TRUE | `strings.ToLower(strings.TrimSpace(rawName))` | none |
| 4 | Rule 2: an empty name is `ErrValidation` with no store call | Rules | TRUE | returns before `GetByName` | none |
| 5 | Rule 3: a soft-deleted match is `ErrDeleted`, not restored | Rules | TRUE | `if existing.DeletedAt != nil { return Tag{}, ErrDeleted }` | none |
| 6 | Rule 5: any lookup error leads to `Create`; no comparison with `ErrNotFound` | Rules | TRUE | `if err == nil {...}` then `return s.store.Create(ctx, name)` | none |
| 7 | The store's `GetByName` wraps the query error | Rule 5 callout | TRUE | `fmt.Errorf("getting tag %q: %w", name, err)` | none |
| 8 | Rule 6: an empty prefix lists active tags; otherwise `prefix%` goes to the store | Rules | IMPRECISE | true, and the prefix is also lower-cased: `strings.ToLower(strings.TrimSpace(prefix))`. The note says only "after trimming" | see fix 1 |
| 9 | Rule 7: the pattern is not escaped; at most 20 rows | Rules | TRUE | `name LIKE $1 ORDER BY name LIMIT 20` at `tags.sql` line 7; no escaping in `Search` | none |
| 10 | Rule 8: `AddToTicket` resolves first; a `Resolve` error stops the link | Rules | TRUE | body of `AddToTicket` | none |
| 11 | Rule 9: `Delete` and `Restore` pass the ID to the store | Rules | TRUE | one-line bodies | none |
| 12 | Rule 10: `CreateTag` at `tags.sql` line 13 is the only insert of a tag name | Rules | TRUE | the one `INSERT INTO tags` | none |
| 13 | Edge case 2: an unknown ID is `ErrNotFound` | Edge cases | TRUE | `TestDeleteAndRestore_UnknownTagIsErrNotFound` exists; the `ErrNotFound` comment says the store reports it when no row is touched | none |
| 14 | The package has two tests | Tests | TRUE | `service_test.go` has exactly two `Test` functions | none |
| 15 | Ticket routes: `GET /tags`, `POST /tags`, `DELETE /tags/{tagId}` in `ticketRouter` | REST | TRUE | `routes.go` lines 127 to 129, inside `ticketRouter`. They sit in the per-ticket subroute, so the full paths are under `/tickets/{id}`; the table shows the group-relative path | none |
| 16 | Admin routes under `/tags` behind `RequireResource(auth.ResourceTags)` | REST | TRUE | `routes.go` lines 482 to 487 | none |
| 17 | `cmd/server/main.go` builds the service | Who calls it | TRUE | `tag.NewService` in `run` | none |
| 18 | "Whether the schema makes tag names unique is not checked in this note" | Rule 10 callout | TRUE | true as a statement; the answer is in the gap list | none |

## Gaps a rebuilder would have to guess

- The schema does make names unique: `name TEXT NOT NULL UNIQUE` in `000004_tags.up.sql` (comment "always lowercase"). So two concurrent `Resolve` calls for a new name end with one unique violation from `Create`, which the service returns as it is. The callout under rule 10 should become that fact.
- `GET /api/v1/tags` (`handleListActiveTags`, in `buildRouter`) is a third place the service is used; the REST table lists the ticket and admin groups only.
- `SoftDeleteTag` keeps the original `deleted_at` on a second delete (`COALESCE`), and `AddTicketTag` is `ON CONFLICT DO NOTHING`. Both are store facts a rebuilder needs; a link to the data note would do.

## Diagram check

No diagram in the note (Flows is marked not applicable). Nothing to check.

## Citations and uncited statements

All sampled citations support their sentences. The line citations into `tags.sql` are correct at the pin.

## Open questions in the note

Both open questions are real observations about the code. They are design questions for the owner, not reading gaps.

## Required fixes

1. Rule 6 (claim 8).

Old:

````text
6. `Search` with an empty prefix (after trimming) lists active tags, and with a prefix it passes `prefix%` to the store as a SQL `LIKE` pattern.
````

New:

````text
6. `Search` trims and lower-cases the prefix. An empty result lists active tags; otherwise it passes `prefix%` to the store as a SQL `LIKE` pattern.
````

2. Rule 10 callout: state the constraint.

Old:

````text
> [!question] Whether the schema makes tag names unique is not checked in this note. The service does not check for a duplicate before `Create`.
````

New:

````text
The schema makes the name unique (`name TEXT NOT NULL UNIQUE`, migration 000004), so a concurrent second `Create` fails with a unique violation, and the service returns that error as it is. The service does not check for a duplicate before `Create`.
````

## What could not be checked

No test was run. The handlers and what they answer for `ErrValidation` and `ErrDeleted` were not read.
