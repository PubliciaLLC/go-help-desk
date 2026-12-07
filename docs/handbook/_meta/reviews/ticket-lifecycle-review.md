---
title: "Review: ticket-lifecycle"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ticket-lifecycle

Accuracy review of [[ticket-lifecycle]] at the pinned commit. Zero-tolerance note (business
logic): every row of the transition table, every numbered rule and all three diagrams were
checked. The rewritten Flows diagram of [[data-tickets]] was checked against this note and the
code in the same pass.

## Summary verdict

**FAIL**, on one WRONG ordering claim in the transition table (row T11, and by reference T13):
the column is headed "Conditions, checked in this order" and the row puts the policy gate after
T1's locked-row test of the target, where the code runs the gate first. Everything else in the
table, the 39 rules and the diagrams matches the code. The fix is one cell. Three IMPRECISE
claims need a wording fix, the most important being rule 8 (how the actor is built).

Counts: 88 claims checked (14 table rows, 39 rules, 20 edge cases, 3 diagrams, 12 others),
1 wrong, 3 imprecise, 2 unverifiable.

Method: read `updateStatusInTx`, `Update`, `UpdateStatus`, `statusFor`,
`recordResolvedAfterStatus`, `applyStatusTimestamps`, `resolveInTx`, `Resolve`,
`ResolveAsDuplicate`, `Close`, `AutoClose`, `close`, `Reopen`, `addReply`,
`refuseRequesterOnClosed`, `forceReopenGate`, `forcedAudit`, `isReopen`, `markReopened`,
`finishReopenInTx`, `changePriorityInTx`, `rematchSLA`, `planSLARestart`, `statusKinds`,
`CanTransitionStatus`, `CanForceReopen`, `reopenRefusal`, `CanUserUpdate`, `CanGuestUpdate`,
`lifecycleAllowsReply`, `TicketForGuestWrite`, `guestWriteError`, `guestRecipient`,
`guestNotifyTarget`, `ActorOf`, the five REST handlers, `Server.AddReply`,
`reopenTargetStatusID`, `handleError`, MCP `handleUpdateTicketStatus` and `storeErr`, the sweep
in `run`, `ListResolvedTicketsBefore`, the capability rows and `ticketViews`. One targeted run:
`go test -count=1 -run 'TestForceReopen_Matrix|TestSameResolved_IsNotAStatusMoveAtAnyDoorButTheResolveButton|TestReopen_OtherStatusMovesAreNotReopens|TestClosedIsTerminal_ResolveDoesNotLeaveIt|TestForceReopen_Preconditions' ./internal/domain/ticket/`
passed.

## Claims: the transition table

| Row | Verdict | Evidence | Fix |
|---|---|---|---|
| T1 | TRUE | `statusFor` (target read, then `CanTransitionStatus`) before the transaction; `updateStatusInTx` refuses `!newStatus.Active && t.StatusID != newStatusID`; row, history, audit `status_changed`; `statusKinds` gives `status_changed` | none |
| T2 | TRUE | `applyStatusTimestamps` Resolved arm; `recordResolvedAfterStatus` after commit; kinds `status_changed` + `resolved`, sorted by `KindOrder` | none |
| T3 | TRUE | `Resolve` asks `CanTransitionStatus(resolved)`; `resolveInTx` writes `ResolutionNotes = &notes` and audit `resolved` | none |
| T4 | TRUE | `handleAddLink`: target visibility (404), identity, `link_type` (400); `ResolveAsDuplicate`: role, `ticket.links.write`, self link; both rows locked smaller id first; link only when absent; default notes `"Duplicate of " + tracking number` | none |
| T5 | TRUE | `CanTransitionStatus` refuses Closed to non-admin; Closed arm sets `closed_at` only when nil; `guestNotifyTarget(t, closing)` empty, `GuestLink` false | none |
| T6 | TRUE | `handleCloseTicket` asks `ticket.close` ("only admins can close tickets"); `close` returns early on already Closed; audit `closed` | none |
| T7 | TRUE | `AutoClose` cutoff `now.AddDate(0,0,-days)`; query filters `resolved_at IS NOT NULL AND resolved_at < $1 AND status_id = $2 AND closed_at IS NULL`; `stillEligible` on the locked row; `SystemActor` has a nil user id | none |
| T8 | TRUE | `addReply`: check, `reopened := role == user && status name Resolved`, nil target refused, lock via `refuseRequesterOnClosed`, reply, audit, then reopen only if `locked.StatusID == oldStatusID` | none |
| T9 | TRUE | `isReopen`, `markReopened`, second audit entry `reopened`, `finishReopenInTx` | none |
| T10 | TRUE | `resolveInTx` no-op test needs equal notes; else history Resolved -> Resolved, audit `resolved`, kinds forced to `resolved` alone; `Resolve` calls `RecordResolved` | none (the door column could add resolve as duplicate, which re-resolves the same way; rule 25 has it) |
| T11 | **WRONG** (order) | In `updateStatusInTx` the Closed gate (`forceReopenGate`) runs first on the locked row, and the inactive-target test runs after it. The row reads "as T1, and on the locked row the policy gate", under a column headed "checked in this order", which puts the gate last. Observable: staff under policy `off` sending a Closed ticket an inactive status get 409 `ticket_closed`, not 409 `status_inactive` | "target exists; role; on the locked row: the policy gate, then target active or already held" |
| T12 | TRUE | `Reopen`: role, unlocked Closed test, nil target, target read, lock, Closed test, gate; one audit entry `reopened` through `forcedAudit` | Optional: write the order out in full (role; Closed, unlocked; target id not nil; target exists; lock; Closed; gate) |
| T13 | TRUE in content, same order fault as T11 by reference | `updateStatusInTx` gate when leaving Closed; `resolveInTx` gate before the no-op test; old status is not Resolved so `resolved_at` = now and `closed_at` cleared; `isReopen` false | Reword with T11: the gate is the first test on the locked row |
| T14 | TRUE | no same-status short cut in `updateStatusInTx`: `Update`, history row, audit `status_changed` all run; `statusKinds` returns nil for equal ids; `recordResolvedAfterStatus` fires on the new status id alone | none |

## Claims: the rules

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `create`: `StatusID: s.sys.newID`, `statusHistoryEntry(t.ID, nil, ...)` | none |
| 2 | TRUE | `statusFor`; `ErrStatusNotFound` is in the 404 arm of `handleError` | none |
| 3 | TRUE | `CanTransitionStatus(to, role)` takes no source | none |
| 4 | TRUE | `updateStatusInTx` | none |
| 5 | TRUE | `Resolve`, `ResolveAsDuplicate` (role, capability, self link in that order) | none |
| 6 | TRUE | `Close` calls `close(..., nil)`; only caller outside tests is `handleCloseTicket` | none |
| 7 | TRUE | `handleUpdateTicketStatus` asks `capability.TicketStatus` first; the requester cell is `refuse(genericWords)` | none |
| 8 | **IMPRECISE** | Only the reply door, the follow-up door and the MCP tools call `ActorOf`. `handleUpdateTicket`, `handleResolveTicket`, `handleCloseTicket`, `handleReopenTicket` and `handleAddLink` build `ticket.Actor{UserID: &a.UserID, Role: a.Role}` from the middleware actor (`authmw.GetActor`). The outcome is the same because `RequireMFA` refuses a session that is not fully signed in before any of them runs, but "the actor is built from the viewer" is not what those five handlers do, and the citation does not support it for them | "On the reply door, the follow-up door and MCP the actor is built from the viewer (`ActorOf`): ... . The REST status, resolve, close, reopen and link handlers build it from the authenticated actor's id and role; `RequireMFA` on the ticket router means a session that is not fully signed in never reaches them." Keep the scope and `user_identity_required` sentences |
| 9 | TRUE | three call sites of `forceReopenGate`, each after `GetByIDForUpdate`; in `resolveInTx` before the no-op test | none |
| 10 | TRUE | `CanForceReopen` switch | none |
| 11 | TRUE | `forceReopenGate` defaults to `off` with no reader; `admin.Service.ClosedReopenPolicy` | none |
| 12 | TRUE | `reopenRefusal`, `ReopenRefusedError.Is`, the `errors.As` arm in `handleError`, `storeErr` returns `err.Error()` for `ErrClosed` | none |
| 13 | TRUE | `Reopen` first line; capability row `ticket.reopen_closed` requester cell | none |
| 14 | TRUE | `TicketForGuestWrite` returns `ErrGuestTokenNotFound` for Closed; `guestWriteError`; `handleError` 409 arm | none |
| 15 | TRUE | `ValidatePatch` -> `validateOpenAfter`; `changePriorityLocked` on the locked row; `Update` runs the status step first | none |
| 16 | TRUE | `addReply` | none |
| 17 | TRUE | `CanUserUpdate`, `CanGuestUpdate`, `lifecycleAllowsReply` (`AddDate(0, 0, days)`, `time.Now().After(deadline)`) | none |
| 18 | TRUE | same; `AutoClose` cutoff with 0 days is now | none |
| 19 | TRUE | `refuseRequesterOnClosed` returns early for staff and admin; `locked.StatusID != oldStatusID` drops the reopen; no window test in the transaction | none |
| 20 | TRUE | `reopenTargetStatusID`; nil target refused in `addReply` and `Reopen` before the transaction | none |
| 21 | TRUE | `applyStatusTimestamps` in full, including the `delta > 0` clamp | none |
| 22 | TRUE | `markReopened` | none |
| 23 | TRUE | `finishReopenInTx`; `changePriorityInTx` audits only when `changed`; `Update` runs priority last | none |
| 24 | TRUE | `isReopen` = finished to not finished. The cited test covers open to open, open to Resolved and Resolved to Closed, not Closed to Resolved | Say the test does not cover Closed to Resolved, or add `TestForceReopen_StatusChangeAndResolveAreAuditedAsForced` if it shows no `reopened` entry |
| 25 | TRUE | `resolveInTx`, `resolutionNotesMatch`, `sameTarget = alreadyLinked` | none |
| 26 | TRUE | `statusHistoryEntry`; `close` early returns | none |
| 27 | TRUE | `Close`, `AutoClose`, queries/tickets.sql:174 is `ListResolvedTicketsBefore`; the only non-test callers are `handleCloseTicket` and the sweep | none |
| 28 | TRUE | `close` skip path; `errors.Join` | none |
| 29 | TRUE | `run`: `time.NewTicker(5 * time.Minute)`, `ReopenWindowDays` inside the tick, `autoCloseBatch = 500`, `sweepCtx` from `schedulerContext` | none |
| 30 | TRUE | `close` sets no recipient and no guest link; `guestNotifyTarget` | none |
| 31 | TRUE | `Reopen` in the order stated | none |
| 32 | TRUE | `forcedAudit` at all four sites | none |
| 33 | TRUE | `KindOrder` is exactly the order quoted; `Changes.Raise` | none |
| 34 | TRUE | `statusKinds`; the fallback in `resolveInTx` | none |
| 35 | TRUE | the reopen event carries no recipient; the reply event carries `reporterEmail` and `FromRequester` | none |
| 36 | TRUE | `guestRecipient`, `hasGuestRecipient`, `Carries("email", ...)`, `MailsStaff` | none |
| 37 | TRUE | `planSLARestart`, `rematchSLA`, the `SLARestarted || SLARemoved` test for `sla_restarted` | none |
| 38 | TRUE | `recordResolvedAfterStatus`, `resolutionInstant`, the early returns in `Resolve`, `ResolveAsDuplicate` and `close`; no call in `Reopen` or `addReply` | none |
| 39 | TRUE | `ticketMap` (id, status_id, priority, subject), `auditEntry(actor.UserID, "ticket", ...)` | none |

## Claims: edge cases and the rest

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| Edge cases 1, 3 to 18, 20 | TRUE | read against the same functions; 14 and 15 follow from `updateStatusInTx` and `statusFor` as the note says; 16 from `Reopen` calling `markReopened` unconditionally | none |
| Edge case 2, "the handler removes the stored file" | UNVERIFIABLE | the upload handler was not opened in this review | none |
| Edge case 19 | UNVERIFIABLE | the cited server test was not opened | none |
| Interfaces, MCP: "Refusals come back as tool errors with the REST message" | IMPRECISE | true for the policy refusal, the capability words and `forbidden`. For a plain `ErrClosed` and for `ErrNotClosed`, `storeErr` returns `err.Error()` (the wrapped domain text), where REST says "this ticket is closed" and "this applies only to a closed ticket" | "Refusals come back as tool errors: the policy refusal and the permission refusals in REST's words, the other closed-ticket refusals in the domain error's own text" |
| Interfaces: `can_reopen` | TRUE | `ticketViews`: `t.ClosedAt == nil` skips; policy read once | none |
| Configuration table, three keys | TRUE | `ReopenWindowDays` (7 on error), `ReopenTargetStatusName` ("New" on error), `ClosedReopenPolicy`; seeds at 000001:303; no migration seeds `closed_reopen_policy`; negative window 400 `bad_request` | none |
| Events table | TRUE | recipients and guest-link flags per door as read above | none |
| Security notes (6) | TRUE | `GuestTokenTTL = 30 * 24 * time.Hour`; the rest as above | none |
| UI: Close on Resolved only, `can_reopen`, picker `s.active && s.kind !== 'system'`, window floored at 0, badge hidden on Resolved and Closed | TRUE | `TicketDetailPage.tsx`, `TicketLifecycleSection.tsx`, `ReopenedBadge.tsx` (sampled by grep, not read in full) | none |

## Citation check

Citations support their sentences except: rule 8 (`ActorOf` does not describe the five REST
handlers) and rule 24 (the test does not cover Closed to Resolved).

## Gaps

1. The order of the two locked-row tests in `updateStatusInTx` (gate, then inactive target) is
   stated nowhere correctly; see T11.
2. T10 does not say that resolve as duplicate with a new link or new notes on an already
   Resolved source is also a re-resolve (rule 25 implies it).
3. What MCP says for `ErrNotClosed` and plain `ErrClosed` (the domain text) is not stated.
4. The note does not say that the REST lifecycle handlers answer with the ticket re-read after
   the write (`Update` ends with `GetByID`; the close handler reads it back). Minor.

## Diagram check

- State diagram: all 15 edges match the code. `Resolved --> Resolved` is the Resolve button
  with new notes; the caption says repeats and inactive targets are not drawn.
- Reply sequence: matches `Server.AddReply` and `addReply` step for step, including the lock
  for a requester only, the reply and its audit entry before the reopen, and `replied` raised
  last.
- Sweep sequence: matches `run`, `AutoClose` and `close`.
- [[data-tickets]] Flows: the rewritten state diagram has the same 15 edges as this note's,
  each true to the code, and its caption (admin-only Closed, the reopen target fallback to New,
  the policy gate, the inactive-target rule, the undrawn repeat that still writes a history
  row) agrees with rules 2, 4, 9, 20 and row T14 here. No disagreement between the two notes.

## Required fixes

1. T11, conditions cell. Old: "as T1, and on the locked row the policy gate". New: "target
   exists; role; on the locked row: the policy gate first, then target active or already
   held".
2. T13, conditions cell. Old: "as T1, T3 or T4, and on the locked row the policy gate". New:
   "as T1, T3 or T4, with the policy gate as the first test on the locked row".
3. Rule 8: reword as in the table above.
4. MCP paragraph: reword as in the table above.
5. Rule 24: fix or qualify the test citation.

## Could not check

- The handler-side removal of a stored file after a refused upload (edge case 2).
- The server tests cited for edge cases 19 and 20 were not opened; 20 was confirmed from
  `TicketForGuestWrite`.
- The UI components were sampled by search, not read in full.
- No test was run beyond the one targeted domain run named above.
