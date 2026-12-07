---
title: "Review: pkg-category"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-category

Accuracy review of [[pkg-category]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 8 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Eight claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library and uuid (Imports) | TRUE | `go list`. | none |
| 2 | `MaxDescription` is 500 (Key types) | TRUE | `service.go`. | none |
| 3 | Nine importers (Who calls it) | TRUE | Every file named imports the package, and no other does. | none |
| 4 | Category delete counts tickets and SLA records, then maps a foreign-key violation (rule 6) | TRUE | `Store.DeleteCategory`. | none |
| 5 | Type and item delete count tickets (rule 7) | TRUE | `Store.DeleteType`, `Store.DeleteItem`. | none |
| 6 | A delete that matches no row is `ErrNotFound` (rule 8) | TRUE | All three delete methods. | none |
| 7 | The domain comment says "SLA policies" and the store counts records (Open questions) | TRUE | `category.go` line 55 against `CountSLARecordsByCategory`. | none |
| 8 | Test names (Tests) | TRUE | All exist (checker and grep). | none |

## Gaps

None material.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- Postgres tests read by name.
