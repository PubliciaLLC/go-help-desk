---
title: "Review: pkg-notification"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-notification

Accuracy review of [[pkg-notification]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS.** 10 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Ten claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library and uuid (Imports) | TRUE | `go list`. | none |
| 2 | 25 `EventType` constants in `notification.go` (Key types) | TRUE | Counted: 25. | none |
| 3 | `Carries("email")` (rule 5) | TRUE | `channels.go`. | none |
| 4 | `Carries("verification")` (rule 6) | TRUE | Same. | none |
| 5 | Unknown channel is passed through (rule 7) | TRUE | Final `return true`. | none |
| 6 | Six domain importers (Who calls it) | TRUE | admin, passwordreset, plugin, registration, sla, ticket. | none |
| 7 | `outboxstore` implements three interfaces (Who calls it) | TRUE | Three assertions. | none |
| 8 | Three channels listed in `outbox_wiring.go` (Who calls it) | TRUE | `outboxChannels`. | none |
| 9 | The actor is skipped before the switch is read (rule 10) | TRUE | `StaffRecipients`. | none |
| 10 | The comment says "after the switches" (Open questions) | TRUE | Doc comment on `StaffRecipients`. | none |

## Gaps

- The Tests list omits `g4_events_test.go`.
- Who calls it does not mention the nine server files, `authstore` and `ticketstore`, which also import the package.
- The 25 event names are not listed here; they are in the events chapter.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

Nothing material was left unchecked in the sample.
