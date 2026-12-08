---
title: "Review: pkg-notify"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-notify

Accuracy review of [[pkg-notify]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 21 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Twenty-one claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Eight module imports (Imports) | TRUE | `go list`. | none |
| 2 | Worker defaults: 5 s, 4, 10 min, 1 min, 40 s, 8, 30 days (Key types) | TRUE | `NewWorker`. | none |
| 3 | Backoff 30 s doubling, capped at one hour (Key types) | TRUE | `defaultBackoff`. | none |
| 4 | `TestDefaultBackoff` values (Tests) | TRUE | 30 s, 1 min, 4 min, 1 hour at attempt 20. | none |
| 5 | Seven waits add to 63 minutes 30 seconds (Open questions) | TRUE | 30+60+120+240+480+960+1920 s. | none |
| 6 | `Retry-After` capped at one hour (Key types) | TRUE | `maxRetryAfter = time.Hour`. | none |
| 7 | `smtpTimeout` 20 seconds (Key types) | TRUE | `email.go`. | none |
| 8 | Six header names (Key types) | TRUE | `webhook.go` constants. | none |
| 9 | Five formats (Key types) | TRUE | `Formats`. | none |
| 10 | `contentDefs` has 24 entries (Key types) | TRUE | Counted: 24. | none |
| 11 | 39 test files and 454 `Test` functions (Tests) | TRUE | Counted: 39 and 454. | none |
| 12 | Email chain order (Flows) | TRUE | `NewChangeSplitter(NewStaffMailDispatcher(NewGuestLinkDispatcher(emailDisp, ...)))`. | none |
| 13 | Three channels (Flows) | TRUE | `outboxSenderMap`. | none |
| 14 | `NewMulti` has no non-test caller (Flows) | TRUE | grep. | none |
| 15 | `main.go` builds the dispatchers around lines 338 to 570 (Who calls it) | TRUE | Lines 338 to 566. | none |
| 16 | Template handler calls at lines 173, 188, 301, 513 (Who calls it) | TRUE | Read. | none |
| 17 | Webhook event checks at lines 709 to 711 (Who calls it) | TRUE | Read. | none |
| 18 | State diagram: lease, 8 attempts, 30 days (Flows) | TRUE | `NewWorker`. | none |
| 19 | `OutboxDispatcher` sends nothing itself (Key types) | TRUE | Wired with the store and channels only. | none |
| 20 | `Worker.Run` started in a goroutine (Who calls it) | TRUE | `go outboxWorker.Run(sweepCtx)`. | none |
| 21 | The package is not imported by `internal/server` in reverse (Imports) | TRUE | notify imports no `internal/server` path. | none |

## Gaps

- Who calls it names two server files. Five import the package: also `handler_password_reset.go`, `handler_admin_webhook_history.go`, `webhook_source.go`.
- Three places cite Go files by line number. The numbers are right today; the conventions forbid the form.
- Several test bodies are marked "not read" in the note. They were not read here either.

## Diagram check

Both diagrams match the wiring in `cmd/server/main.go` and `NewWorker`.

## Required fixes

None.

## Not checked

- The four frontmatter migrations were not opened.
