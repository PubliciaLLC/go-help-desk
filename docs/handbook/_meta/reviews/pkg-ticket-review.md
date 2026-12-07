---
title: "Review: pkg-ticket"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-ticket

Accuracy review of [[pkg-ticket]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

Fifteen of sixteen sampled claims are true: every rule, both counts and the import list. One edge case says no test pins the 50,000-byte reply boundary; `reply_length_test.go`, which the note lists two sections later, pins exactly that. The note is honest that it covers only part of a large package; the gap list says what a rebuilder still lacks.

Counts: 16 claims checked, 1 wrong, 0 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `ticket.go` (`CanTransitionStatus`, the tracking number, `ReopenRefusedError`), `service.go` (the limits, `CheckFreeText`, `Close`, `SystemActor`), `reply_length_test.go` in `backend/internal/domain/ticket`. `go list` for the imports.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 17 non-test files | Responsibility | TRUE | `ls *.go` without `_test`: 17 | none |
| 2 | 438 test functions | Responsibility, Tests | TRUE | `grep -h '^func Test' *_test.go`: 438 | none |
| 3 | Imports: `audit`, `auth`, `capability`, `catalogue`, `notification`, `user`, `viewer`, `uuid` | Imports | TRUE | `go list`: exactly these seven domain packages and `uuid` | none |
| 4 | Rule 1: `CanTransitionStatus` refuses every change by the `user` role, and Closed by anyone but an administrator | Rules | TRUE | two `if` statements, both `ErrForbidden` | none |
| 5 | Rule 2: `UpdateStatus` applies `CanTransitionStatus` | Rules | TRUE | `service.go` line 1169. It is also applied on the two resolve paths (lines 2354, 2405) | none |
| 6 | Rule 3: `Close` does not call `CanTransitionStatus` | Rules | TRUE | comment on `Close`; the body calls `s.close` only. The comment names the pinning test, `TestClose_BypassesTransitionRules` | none |
| 7 | Rule 4: subject at most 500, description at most 50,000 bytes | Rules | TRUE | `MaxSubjectLength = 500`, `MaxDescriptionLength = 50_000`; both compared with `len`, which counts bytes. The subject's error text says "characters" | none |
| 8 | Rule 5: a reply is at most `MaxReplyLength`, the same 50,000 bytes | Rules | TRUE | `MaxReplyLength = MaxDescriptionLength` | none |
| 9 | Rule 6: `CheckFreeText` refuses invalid UTF-8 and a NUL | Rules | TRUE | `utf8.ValidString`, `strings.ContainsRune(v, 0)` | none |
| 10 | Rule 7: a prefix must match `^[A-Z0-9]{1,8}$` | Rules | TRUE | `trackingPrefixPattern` | none |
| 11 | Rule 8: `GenerateTrackingNumber` falls back to `GHD` | Rules | TRUE | `DefaultTrackingPrefix = "GHD"` | none |
| 12 | Rule 9: `ReopenRefusedError` matches `ErrClosed` | Rules | TRUE | `Is(target) bool { return target == ErrClosed }` | none |
| 13 | `SystemActor`: no user, role admin | key table | TRUE | `Actor{UserID: nil, Role: user.RoleAdmin}` | none |
| 14 | `Close` is used by the auto-close path and by admin override | key table | TRUE | comment on `Close`; `actor` is for attribution only | none |
| 15 | Edge case 3: "No test named here pins the boundary" (and the callout "No test pins this boundary") | Edge cases | WRONG | `reply_length_test.go` has the table cases "exactly the limit" (accepted), "one over" (refused), and two multi-byte cases, and requires the message "body must be at most 50000 bytes". The note lists this file under Tests that pin it | see fix 1 |
| 16 | `txrunner` implements `Atomic`; `ticketstore` implements `Store` | Who calls it | TRUE | the cited symbols exist; `go list` shows both packages import `ticket` | none |

## Gaps a rebuilder would have to guess

- The tracking number format is not stated: `PREFIX-YEAR-NNNNNN`, the sequence zero-padded to six digits (`fmt.Sprintf("%s-%d-%06d", ...)`). Rule 8 gives the fallback and not the format.
- The Flows section has a stray lead-in, "Status change, as the code orders it:", followed by "Not applicable". Delete the lead-in.
- The note says so itself: the reopen window, follow-ups, visibility (`visibility.go`, `requester_view.go`), filters and queues are not covered. That is most of the package. The feature chapters must carry them; this note cannot stand as the package's rebuild source.
- `CheckFreeText` on a create also covers `guest_name` and `guest_phone` (`checkCreateText`).
- The open question about the test that pins rule 3 can be closed: the test is `TestClose_BypassesTransitionRules`.

## Diagram check

No diagram in the note; it points to [[ticket-lifecycle]].

## Citations and uncited statements

All sampled citations support their sentences.

## Open questions in the note

Both are real. The first is answerable (see the gap list).

## Required fixes

1. Edge case 3 and its callout (claim 15).

Old:

````text
3. A reply of exactly 50,000 bytes: accepted; one more byte: `ErrReplyTooLong`. No test named here pins the boundary. (src: backend/internal/domain/ticket/service.go#MaxReplyLength)
````

New:

````text
3. A reply of exactly 50,000 bytes: accepted; one more byte: `ErrReplyTooLong`. The count is bytes, so 25,000 two-byte characters are accepted and 25,001 are refused. Pinned by the table test in `backend/internal/domain/ticket/reply_length_test.go` (cite it by test name; delete the callout below).
````

## What could not be checked

No test was run. Most of `service.go` was not read; the review checked what the note claims and no more. The name of the table test in `reply_length_test.go` was not recorded.
