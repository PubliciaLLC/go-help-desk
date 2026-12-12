---
title: "Review: adr-0003-atomic-takes-audit-store"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0003-atomic-takes-audit-store

Accuracy review of [[adr-0003-atomic-takes-audit-store]] at the pinned sha. Reviewer: Fable. Not a zero-tolerance note.

## Verdict

**PASS WITH FIXES.** 17 claims checked: 0 wrong, 1 imprecise, 0 unverifiable. Every pinning test exists and pins what the note says.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit a00efa84, 2026-09-12 (header) | TRUE | `git log -S"type Atomic interface" -- backend` gives a00efa84, 2026-09-12 | none |
| 2 | Before #86 the writes were independent statements and history and audit errors were discarded (Context) | TRUE | Doc comment on `Atomic`, `backend/internal/domain/ticket/store.go` lines 17 to 21 | none |
| 3 | `InTx(ctx, fn func(Store, audit.Store, *notification.Changes) error) error` (Decision, Code) | TRUE | `store.go` line 33 | none |
| 4 | "An audit entry committed apart from the change it describes is not an audit trail" is the reason (Decision) | TRUE | `store.go` lines 23 to 24 | none |
| 5 | The collector is a third argument that the CLAUDE.md wording leaves out (Decision) | TRUE | Signature above; `.claude/CLAUDE.md` bullet 3 | none |
| 6 | "The comment on `ticket.Atomic` says it hands out only a `Store` and an `audit.Store`" (Consequences) | IMPRECISE | The words "hands out only a Store and an audit.Store" are not in the `Atomic` comment. They are in two comments inside the `Store` interface, on the SLA re-match group (`store.go` line 186) and on `StampSLACrossings` (line 222). The second half of the sentence ("so an audit write outside the change's transaction has to be made deliberately") is the note's inference and is in neither comment | Attribute the words to the `Store` interface comments, and mark the inference as the note's own |
| 7 | A separate "announcing" `InTx` was rejected, with the quoted reason (Consequences) | TRUE | DESIGN.md, "3. The outbox write is inside the change's transaction": "A separate \"announcing\" `InTx` was rejected: a producer would have had two ways in, and one of them would not announce." | none |
| 8 | The runner retries lock cycles and serialisation failures, so a callback can run more than once (Consequences) | TRUE | `backend/internal/database/txrunner/txrunner.go`, `Runner.InTx`: `dbretry.Do(ctx, nil, ...)`; comment "fn runs again from the start" | none |
| 9 | `Runner.InTx` binds both stores to one `sql.Tx`, writes outbox rows before commit (Code) | TRUE | `runOnce`: `dbgen.New(tx)`, `fn(ticketstore.New(q), auditstore.New(q), changes)`, `r.enqueue` then `tx.Commit()` | none |
| 10 | `JoiningTxRunner.InTx` runs the callback against the caller's transaction (Code) | TRUE | `backend/internal/testutil/txrunner.go` lines 47 to 63 | none |
| 11 | `TestCreate_AuditFailureRollsBackTheTicket` (Tests) | TRUE | Asserts error, zero creates, one rollback, no commit, no event | none |
| 12 | `TestUpdateStatus_AuditFailureLeavesTheStatusAlone` (Tests) | TRUE | Asserts status unchanged, one rollback | none |
| 13 | `TestResolve_AuditFailureLeavesTheTicketOpen` (Tests) | TRUE | Asserts status and `ResolvedAt` unchanged | none |
| 14 | `TestOperations_CommitOnce`: each operation runs exactly one transaction (Tests) | TRUE | Seven operations; asserts `commits == 1`, `rollbacks == 0` | none |
| 15 | `TestChangePriority_EachFailingStepRollsEverythingBack`, real rows (Tests) | TRUE | Six failing steps, the audit step among them; asserts ticket, SLA rows and audit actions unchanged | none |
| 16 | `TestAddReply_AuditFailureRollsTheReplyBackOnRealRows` (Tests) | TRUE | Failing audit step; asserts no reply and no audit action | none |
| 17 | `TestReopen_EachFailingStepRollsEverythingBack` (Tests) | TRUE | Six failing steps; asserts status, reopen count, SLA rows and audit actions unchanged | none |

## Alternatives, reversal, date and decider

- The one alternative named (a second, non-announcing way in) is in DESIGN.md and in the `Atomic` comment. Correct.
- "What would reverse it" is a fair statement and promises nothing that is not in the sources.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- "Every composite ticket write goes through `InTx`" is a universal the note does not cite. The seven operations in `TestOperations_CommitOnce` are the evidence; naming them would close it.
- The note does not say that `JoiningTxRunner` does not commit or roll back, so the HTTP tests do not exercise rollback (the type's own comment says so). A rebuilder writing the harness needs that.
- Outbox rows are written one per channel per event, filtered by `notification.Carries`. Belongs to the outbox ADR, not here.

## Diagram check

No diagram.

## Required fixes

1. Consequences, second bullet. Old: `The comment on ticket.Atomic says it hands out only a Store and an audit.Store, so an audit write outside the change's transaction has to be made deliberately, not by accident.` New: `Two comments inside the ticket Store interface (on the SLA re-match methods and on StampSLACrossings) say that ticket.Atomic "hands out only a Store and an audit.Store". It follows that an audit write outside the change's transaction has to be made deliberately; that is this note's reading, not the comment's words.`

## Open questions in the note

None written. None needed.

## Not checked

- `audit.Store` interface body (the checker confirms the symbol; the note makes no claim about its methods).
- Issue #86 and #506 text on GitHub.
