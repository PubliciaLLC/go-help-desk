---
title: "Review: pkg-emailtemplate"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-emailtemplate

Accuracy review of [[pkg-emailtemplate]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 7 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Seven claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports uuid and `audit` (Imports) | TRUE | `go list`. | none |
| 2 | `Reader` has `Overrides`; `Store` adds `List`, `Apply`, `Update`, `Save` (Key types) | TRUE | `emailtemplate.go`. | none |
| 3 | The lock name `*all saves*` is taken first (rule 2) | TRUE | `q.LockEmailTemplateName(ctx, "*all saves*")`. | none |
| 4 | PUT saves through `Save`; revert goes through `Apply` with a nil row (Who calls it) | TRUE | Lines 295 and 360 of `handler_admin_email_templates.go`. | none |
| 5 | Three notify files import it (Who calls it) | TRUE | `templates.go`, `email.go`, `html_joined.go`. | none |
| 6 | `server.go` and the store are the other importers (Who calls it) | TRUE | Six non-test importers in all, all named. | none |
| 7 | One DB-free test (Tests) | TRUE | `TestApplyContract_EntryIsToldWhatWasThereAndMayDeclineToWrite`. | none |

## Gaps

- The note does not give the size limits or the template names; it points to the notify package for both. That is acceptable for a package note.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- Store tests need Postgres; read by name.
