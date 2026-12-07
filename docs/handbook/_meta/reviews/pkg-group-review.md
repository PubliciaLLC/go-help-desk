---
title: "Review: pkg-group"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-group

Accuracy review of [[pkg-group]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 9 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Nine claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library and uuid (Imports) | TRUE | `go list`. | none |
| 2 | Eight importers (Who calls it) | TRUE | All eight named files import it; no other does. | none |
| 3 | `groups.sql:25` is the mailable-members query (rule 8) | TRUE | Line 25 is `-- name: ListMailableGroupMembers`. | none |
| 4 | `groups.sql:63` is the in-scope condition (rule 4) | TRUE | `AND (gs.type_id IS NULL OR gs.type_id = $2)`. | none |
| 5 | `groups.sql:71` is the exact-scope condition (rule 5) | TRUE | `AND (gs.type_id = $2 OR (gs.type_id IS NULL AND $2::uuid IS NULL))`. | none |
| 6 | `groups.sql:74` is `StaffScopeForUser` (rule 7) | TRUE | Line 74. | none |
| 7 | `IsInScope` semantics (rule 3) | TRUE | `group.go`. | none |
| 8 | `groupstore` implements `ScopeLoader` (Who calls it) | TRUE | Comment on `StaffScopeForUser`. | none |
| 9 | Eight domain test names (Tests) | TRUE | All exist. | none |

## Gaps

None material.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- `isGroupNameTaken` was not read.
