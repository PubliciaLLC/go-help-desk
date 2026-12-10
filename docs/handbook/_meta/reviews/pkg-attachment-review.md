---
title: "Review: pkg-attachment"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-attachment

Accuracy review of [[pkg-attachment]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files. Zero tolerance applies to its attachments claims.

## Verdict

**PASS.** 13 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Every sampled claim is true. Two small facts a rebuilder needs are missing.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library, mimetype, yeka/zip (Imports) | TRUE | `go list`. | none |
| 2 | Text extensions are `.txt`, `.log`, `.csv`, `.md` (Key types) | TRUE | `textExt`. | none |
| 3 | Empty claimed extension is a mismatch (rule 3) | TRUE | First test in `IsMismatch`. | none |
| 4 | `application/octet-stream` is a mismatch unless the claimed extension is text (rule 5) | TRUE | `return !textExt[claimed]`. | none |
| 5 | `normaliseExt` lower-cases, adds the dot, maps `.jpeg` to `.jpg` (rule 4) | TRUE | `normaliseExt`. | none |
| 6 | Text name accepts any type that descends from `text/plain` (rule 6) | TRUE | `isInertText` walks `Parent()`. | none |
| 7 | `entryName` removes both slashes; empty becomes `attachment` (rule 9) | TRUE | `entryName`. | none |
| 8 | DOS date and time from the wall clock, UTF-8 flag, standard encryption with a password (rules 10, 11) | TRUE | `newEntry`: flag `0x800`, `zip.StandardEncryption`. | none |
| 9 | `QuarantinePassword` is `infected` and a test pins the literal (rule 12) | TRUE | `quarantine.go`; `quarantine_test.go` line 35. | none |
| 10 | `handler_attachments.go` is the only non-test importer (Who calls it) | TRUE | grep: one non-test file. | none |
| 11 | The handler hashes before it wraps; quarantine wrap uses the password, mismatch wrap uses none (rule 2, Who calls it) | TRUE | `SHA256` at line 833, `Wrap(..., QuarantinePassword)` at 906, `Wrap(..., "")` at 988. | none |
| 12 | Thirteen test names across six files (Tests) | TRUE | Every name exists in the file given. | none |
| 13 | `Detect` returns no error and falls back to `application/octet-stream` (rule 1) | TRUE | `detect.go`. | none |

## Gaps

- The entry is compressed with Deflate (`Method: zip.Deflate` in `newEntry`). The note does not say so.
- `isInertText` treats a media type the detector does not know as text when it starts with `text/`. The note gives only the tree walk.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

Nothing material was left unchecked in the sample.
