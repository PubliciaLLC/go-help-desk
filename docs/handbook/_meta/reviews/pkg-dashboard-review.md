---
title: "Review: pkg-dashboard"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-dashboard

Accuracy review of [[pkg-dashboard]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 9 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Nine claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports uuid, `ticket`, `user` (Imports) | TRUE | `go list`. | none |
| 2 | One cell for a requester (rule 1) | TRUE | `Cells`. | none |
| 3 | Staff cells and their order, SLA cells only when on (rule 2) | TRUE | `Cells`. | none |
| 4 | Limit 5, window 7 days (Key types) | TRUE | `AttentionLimit`, `ReopenedWindow`. | none |
| 5 | Four reasons (Key types) | TRUE | `attention.go`. | none |
| 6 | Handler order and gates (rule 8) | TRUE | `dashboardAttention` table. | none |
| 7 | Limit and reopened window applied by the handler (rule 9) | TRUE | `Limit: dashboard.AttentionLimit`; `now.Add(-dashboard.ReopenedWindow)`. | none |
| 8 | Open means not the system Resolved or Closed status (rule 10) | TRUE | `done := st.Kind == ticket.StatusKindSystem && ...`. | none |
| 9 | `handler_dashboard.go` is the only importer (Who calls it) | TRUE | grep. | none |

## Gaps

- Rule 1 says "the open tickets filter". The filter is `ExcludeClosed`, which keeps Resolved tickets; rule 2 words it correctly.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

Nothing material was left unchecked in the sample.
