---
title: "Review: pkg-cannedresponse"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-cannedresponse

Accuracy review of [[pkg-cannedresponse]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 8 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Eight claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library and uuid (Imports) | TRUE | `go list`. | none |
| 2 | Five non-test importers (Who calls it) | TRUE | `main.go`, `cannedresponsestore.go`, `handler_cannedresponses.go`, `respond.go`, `server.go`. | none |
| 3 | 400 for `ErrValidation` and `ErrUnknownScope` on create and update (Who calls it) | TRUE | Lines 41 and 72 of `handler_cannedresponses.go`. | none |
| 4 | On delete `ErrNotFound` goes to `handleError` (Who calls it) | TRUE | Line 90; any other error is 500 `delete_failed`, which the note leaves out. | Optional. |
| 5 | `respond.go#handleError` maps `ErrNotFound` (Who calls it) | TRUE | `cannedresponse.ErrNotFound` is in the not-found list. | none |
| 6 | `Service.Delete` does not check the row first (Key types) | TRUE | One line: `return s.store.Delete(ctx, id)`. | none |
| 7 | Three store tests, named (Tests) | TRUE | All three exist. | none |
| 8 | `TestService_Update_NotFound` asserts only that an error is returned (Open questions) | TRUE | `require.Error` only. | none |

## Gaps

- `openapi_tags` is empty although the feature has routes; the chapter carries them.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- Store tests need Postgres; read by name only.
