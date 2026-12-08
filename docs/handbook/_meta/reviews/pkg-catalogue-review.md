---
title: "Review: pkg-catalogue"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-catalogue

Accuracy review of [[pkg-catalogue]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 9 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Nine claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports uuid, `category`, `user` (Imports) | TRUE | `go list`. | none |
| 2 | `Who` values and zero value (Key types) | TRUE | `Unknown` is iota 0. | none |
| 3 | Staff see every level (rule 1) | TRUE | `VisibleLevels`. | none |
| 4 | Requester: types always, items by `UsersShowItems` (rule 2) | TRUE | Same. | none |
| 5 | Guest: both gates for types, a third for items (rule 3) | TRUE | Same. | none |
| 6 | Unknown caller sees nothing (rule 4) | TRUE | Default return `Levels{}`. | none |
| 7 | `WhoOfRole` (rule 5) | TRUE | Admin and staff map to `Staff`, the rest to `Requester`. | none |
| 8 | Nine importers and what each uses (Who calls it) | TRUE | grep of `catalogue.` in each named file matches the stated use. | none |
| 9 | `admin.Service` satisfies `Settings` by shape (Open questions) | TRUE | `domain/admin` does not import `catalogue`. | none |

## Gaps

- `design_sections` names only "CTI-Linked Group Management"; the visibility rule is specified elsewhere in DESIGN.md.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- `tree.go` rules 6 to 11 were not traced line by line.
