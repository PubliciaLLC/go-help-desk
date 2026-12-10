---
title: "Review: pkg-capability"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-capability

Accuracy review of [[pkg-capability]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files. Zero tolerance applies to its authorisation claims.

## Verdict

**PASS.** 12 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Twelve claims, all true, including every authorisation statement sampled.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports `auth` and `viewer` only (Imports) | TRUE | `go list`. | none |
| 2 | Six personas (Key types) | TRUE | `Anonymous` to `Admin`. | none |
| 3 | Seven cell values; zero value is `Refused` (Key types) | TRUE | `Refused ... NoSuchDoor`, seven constants from iota. | none |
| 4 | `PersonaOf`: CC is a party of a requester; unknown kind is `Anonymous` (rule 1) | TRUE | `PersonaOf`. | none |
| 5 | `Require` semantics per cell (rule 2) | TRUE | `RequireWith` switch. | none |
| 6 | Unknown capability is `ErrForbidden` (rule 3) | TRUE | `table[c]` miss. | none |
| 7 | A closed gate refuses first, with the cell words (rule 4) | TRUE | Gate test precedes the switch and returns `Msg: r.Msg`. | none |
| 8 | `ToolCaps` has eleven entries (Key types) | TRUE | Counted. | none |
| 9 | A tool is recorded for requester and above, on reachable cells (rule 8) | TRUE | `row`: `Persona(i) >= Requester && reachable(c.c)`. | none |
| 10 | Callers, file by file (Who calls it) | TRUE | The eleven non-test importers are exactly the files named. | none |
| 11 | No file outside the package calls `RequireWith` (Who calls it) | TRUE | grep: only `Require`. | none |
| 12 | Eight test files (Tests) | TRUE | All present. | none |

## Gaps

- `Require` always asks with `PartyNone`, so the `CC` column is never the answer of `Require`. The note says CC is a party but does not draw that consequence.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- The table rows themselves belong to the capability-table note and were not re-checked here.
