---
title: "Review: pkg-customfield"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-customfield

Accuracy review of [[pkg-customfield]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 10 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Ten claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports uuid, `audit`, `capability`, `viewer` (Imports) | TRUE | `go list`. | none |
| 2 | 255 and 10,000 characters (Key types) | TRUE | `MaxTextChars`, `MaxLongTextChars`. | none |
| 3 | `MaxChars` by type (Key types) | TRUE | `MaxChars`. | none |
| 4 | Ten `Reason` constants (Key types) | TRUE | Counted in `customfield.go`. | none |
| 5 | Inactive field refused first, a clear included (rule 3) | TRUE | First test in `checkValue`. | none |
| 6 | Length checked before the type rule (rule 1) | TRUE | `tooLong` precedes `checkRest`. | none |
| 7 | Retired option refused with its own reason (rule 4) | TRUE | `ReasonRetiredOption`. | none |
| 8 | Own limit at least 1 and below the type limit; text and textarea only (rule 8) | TRUE | `checkMaxLength`. | none |
| 9 | Only staff edit, on an active field; words quoted (rule 13) | TRUE | `CanEditValue`, `onlyStaffEdit`. | none |
| 10 | Importers (Who calls it) | TRUE | Every file named imports it; `server.go` also does. | none |

## Gaps

- The Tests list omits `viewer_keys_test.go`.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

Nothing material was left unchecked in the sample.
