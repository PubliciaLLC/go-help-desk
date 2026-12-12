---
title: "Review: adr-0024-one-event-transactional-outbox"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0024-one-event-transactional-outbox

Accuracy review of [[adr-0024-one-event-transactional-outbox]] at the pinned commit.

## Summary verdict

**PASS.** No WRONG and no IMPRECISE claim. One source line cites a document for something it does not say directly.

Counts: 16 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: read `backend/internal/database/txrunner/txrunner.go` (`InTx` comment, `runOnce`, `enqueue`), the `Atomic` interface and its comment, `Changes.Raise`, `OutboxDispatcher.Dispatch`, the names of the tests in `txrunner_outbox_test.go`, the opening of `TestOneChange_OneEvent`, and DESIGN.md sections "Ticket Events: One Change, One Event", "3. The outbox write is inside the change's transaction", "7. Events that are not ticket changes" and "10. Rulings".

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The goal dated 2026-10-14, "in Erik's words" | header | TRUE | DESIGN: "**The goal, in Erik's words (2026-10-14):**" | none |
| 2 | The in-transaction write was ruled 2026-10-15, ruling 1 | header | TRUE | DESIGN "10. Rulings": "**Ruled by Erik, 2026-10-15**", item 1 | none |
| 3 | Before, rows were written after the commit on a context that could not be cancelled, and a crash lost the notification | Context | TRUE | `Runner.InTx` comment, almost word for word | none |
| 4 | One `notification.Event` per ticket per transaction, with kinds, field changes and the ticket as the transaction leaves it | Decision | TRUE | `Changes.Raise` merges by `TicketID`: kinds as a set, changes keyed by field with first from and last to, the last ticket raised | none |
| 5 | A change to two tickets produces two events | Decision | TRUE | ruling 8; `Raise` keys by ticket id | none |
| 6 | The callback gets a collector as its third argument | Decision | TRUE | `Atomic.InTx(ctx, fn func(Store, audit.Store, *notification.Changes) error)` | none |
| 7 | The runner writes the outbox rows inside the same transaction, just before the commit | Decision | TRUE | `runOnce`: `fn`, then `enqueue` on the transaction's queries, then `tx.Commit()` | none |
| 8 | The collector is created again for each attempt | Decision | TRUE | `runOnce`: `changes := &notification.Changes{}` with the comment about deadlock retries; `TestInTx_ADeadlockRetryAnnouncesOnlyTheAttemptThatCommitted` exists | Cite that test |
| 9 | The split is one transaction that deletes the parent first; only the call that deleted it queues | Decision | TRUE | DESIGN section 3, "The transaction deletes the change's row **first**" (#513) | none |
| 10 | Alternative: a second, non-announcing way in was rejected | Alternatives rejected | TRUE | `Atomic` comment: "A second, non-announcing way in was rejected"; DESIGN section 3 | none |
| 11 | The detached dispatch is kept for the guest link resend and the signup verification | Alternatives rejected | TRUE | DESIGN section 7: `guest.link_resent` and `registration.verify`; `Dispatch` comment "Detached" | none |
| 12 | A failed staff lookup retries with nothing queued; mailing the found ones was rejected | Alternatives rejected | TRUE | DESIGN section 3, ruling 15 | Add the citation; the bullet has none |
| 13 | A failing lookup holds back every mail; tried eight times over about an hour; the quoted log line | Consequences | TRUE | DESIGN section 3: "tried 8 times in all over about an hour", "staff email: could not work out who to notify" | none |
| 14 | `TestOneChange_OneEvent` | Tests | TRUE | a table of changes, each with the kinds of each event expected | none |
| 15 | The three `txrunner_outbox_test.go` tests | Tests | TRUE | `TestInTx_ARolledBackChangeLeavesNoOutboxRow`, `TestInTx_AnOutboxWriteFailureRollsBackTheChange`, `TestStore_SplitIsAllOrNothing` are declared in that file | bodies not read; see "could not check" |
| 16 | "Do not reorder the split": a split that outlasts its lease lets a second worker queue the same children | Do not fix | TRUE | DESIGN section 3, the 10-minute claim lease | none |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". The bullet there is "`ticket.Atomic` takes both a `Store` and an `audit.Store`", which DESIGN says "extends to the change's events". That link is real but the ADR never states it. Either say so in one sentence and link [[adr-0003-atomic-takes-audit-store]], or remove the line.

## Gaps

1. The channel list: `enqueue` writes one row per configured channel that `notification.Carries` the event. This ADR leaves it to [[adr-0025-consumer-is-a-channel-row]] without saying so in the Decision.
2. An event with no kinds is not announced (`Raise` returns early). A rebuilder would otherwise write an empty row.
3. `EncodeEvent` refuses an event carrying a raw guest token (DESIGN section 3). Not mentioned.
4. Children's ids derive from the parent row id (`uuid.NewSHA1`), which is why a repeat after a crash does not queue twice. Not mentioned.
5. The worker is woken after a commit that wrote rows (`r.wake()`); otherwise it polls. Not mentioned.
6. `Split` on a store built without a database handle returns an error (`TestStore_SplitWithoutADatabaseHandleRefuses`).

## Diagram check

No diagram in the note.

## Required fixes

None required. Recommended: cite the retry test (claim 8), cite ruling 15 (claim 12), and resolve the CLAUDE.md source line.

## Could not check

- The bodies of the three outbox tests were not read; their names and file were confirmed.
- `Store.Split` itself was not read; the delete-first order is taken from DESIGN.
- No Go test was run.
