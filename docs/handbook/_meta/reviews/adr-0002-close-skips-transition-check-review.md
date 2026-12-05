---
title: "Review: adr-0002-close-skips-transition-check"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0002-close-skips-transition-check

Accuracy review of [[adr-0002-close-skips-transition-check]] at the pinned sha. Reviewer: Fable. Not a zero-tolerance note.

## Verdict

**PASS WITH FIXES.** 15 claims checked: 1 wrong, 0 imprecise, 0 unverifiable. The decision, the enforcing code and the tests are described correctly, and the note is honest that the named test does not by itself prove the bypass. The one wrong claim is the first-appearance date.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | "The decision first appears in source in commit 0047230f", 2026-09-12 (header) | WRONG | The initial commit already has it: `git show bd4dc33b:backend/internal/domain/ticket/service.go` line 320 reads "It does NOT call CanTransitionStatus — the caller decides". bd4dc33b is dated 2026-04-10. The pinning test `TestClose_BypassesTransitionRules` first appears in fbab64f2 (#72, 2026-09-12). 0047230f only adds the "recorded architecture decision" paragraph to the comment | Date: 2026-04-10 (bd4dc33b, initial commit). Say that 0047230f (2026-09-12) is where the comment first calls it a recorded decision, and fbab64f2 is where the test arrives |
| 2 | `CanTransitionStatus` refuses any change by a requester and refuses Closed unless the actor is an administrator (Context) | TRUE | `backend/internal/domain/ticket/ticket.go`, `CanTransitionStatus`: `RoleUser` is `ErrForbidden`; Closed and not `RoleAdmin` is `ErrForbidden` | none |
| 3 | The close route calls `Close`; the sweep calls `AutoClose`, which calls `close` (Context) | TRUE | `handler_tickets.go` `handleCloseTicket` calls `s.tickets.Close`; `cmd/server/main.go` line 674 calls `ticketSvc.AutoClose`; `AutoClose` calls `s.close(ctx, c.ID, SystemActor, stillEligible)` | none |
| 4 | `Close` and `close` close from any status and do not consult the rule (Context, Decision) | TRUE | `service.go` `close`: no call to `CanTransitionStatus`; only an already-Closed ticket and a failed `eligible` are skipped | none |
| 5 | The comment's reason, quoted (Context) | TRUE | `service.go` lines 2557 to 2560 | none |
| 6 | The actor is for attribution only (Decision) | TRUE | `close` uses `actor` in `statusHistoryEntry`, `auditEntry` and `raiseOn` only | none |
| 7 | The handler checks the `TicketClose` capability before `Close` (Consequences) | TRUE | `handleCloseTicket`: `capability.Require(viewer, capability.TicketClose)` is the first statement | none |
| 8 | The capability table row says `Service.Close` is unauthorised by design (Consequences) | TRUE | `backend/internal/domain/capability/table.go` line 163 | none |
| 9 | `SystemActor` carries `Role: user.RoleAdmin` (Consequences) | TRUE | `service.go` line 29 | none |
| 10 | Call sites of `CanTransitionStatus`: `statusFor`, `Resolve`, `ResolveAsDuplicate` (Code that enforces it) | TRUE | `service.go` lines 1169, 2354, 2405, in those three functions; no other non-test caller | none |
| 11 | `RouteCaps` maps `POST /api/v1/tickets/{id}/close` to `TicketClose` (Code that enforces it) | TRUE | `backend/internal/domain/capability/routes.go` line 153 | none |
| 12 | `TestClose_BypassesTransitionRules` closes a New ticket with the system actor's role and so does not by itself prove the bypass (Tests) | TRUE | Test body: `ticket.Actor{UserID: nil, Role: ticket.SystemActor.Role}`, asserts Closed. The role is admin, so the rule would allow it too | none |
| 13 | Staff-actor closes succeed in the three named tests (Tests) | TRUE | `attachment_auth_test.go` line 69, `followup_test.go` line 118, `guesttoken_test.go` line 168: `require.NoError(t, h.svc.Close(..., staff))` with `Role: user.RoleStaff` | none |
| 14 | `TestClose_IsIdempotent`: no history, no event, no update (Tests) | TRUE | Test body asserts all three | none |
| 15 | `main` calls `AutoClose` on a timer (Sources) | TRUE | `cmd/server/main.go` lines 663 to 680, a five-minute ticker | none |

## Alternatives, reversal, date and decider

- No "Alternatives rejected" section. The note states the rejected change under "Do not fix" (calling the rule from `Close`). Acceptable for an ADR taken from `.claude/CLAUDE.md`.
- "What would reverse it" is accurate: moving the administrator rule into the domain would break the staff-actor tests.
- Decider "not recorded" is sourced. The date is wrong (claim 1).

## Gaps a rebuilder would have to guess

- `close` skips a ticket that is already Closed and one that fails `eligible`, returning no error. The note says "from any status" and mentions idempotence only under the test.
- `handleCloseTicket` also calls `requireUserIdentity` after the capability check. Not needed for the decision.

## Diagram check

No diagram.

## Required fixes

1. Header date. Old: `2026-09-12 (the decision first appears in source in commit 0047230f, "fix: maintain ticket lifecycle invariants (#102) (#114)"; ...)`. New: `2026-04-10 (the behaviour and the comment "It does NOT call CanTransitionStatus" are in the initial commit bd4dc33b; commit 0047230f, 2026-09-12, first calls it a recorded architecture decision; the test arrives in fbab64f2, 2026-09-12; the date the decision was taken is not recorded)`.
2. The index row for ADR-0002 in [[moc-decisions]] carries the same date and needs the same change.

## Open questions in the note

Both are real. (1) The comment says "Used by the auto-close scheduler" and the scheduler calls `AutoClose`. (2) No single named test asserts a non-administrator close succeeds.

## Not checked

- Whether any other package calls `Service.Close` through an interface. A text search for `.Close(ctx` and `tickets.Close(` found only the handler.
