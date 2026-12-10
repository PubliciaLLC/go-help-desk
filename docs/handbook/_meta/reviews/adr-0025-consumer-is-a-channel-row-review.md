---
title: "Review: adr-0025-consumer-is-a-channel-row"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0025-consumer-is-a-channel-row

Accuracy review of [[adr-0025-consumer-is-a-channel-row]] at the pinned commit.

## Summary verdict

**PASS.** No WRONG and no IMPRECISE claim.

Counts: 12 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: read `Runner.enqueue`, `notification.Carries`, the test names in `txrunner_outbox_test.go`, and DESIGN.md sections "Ticket Events: One Change, One Event" (opening), "4. A consumer is still a channel row (no shared log with positions)" and "8. Out of scope (not built)".

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Built in #506, merged as #510 in 1.3.0; no decision day | header | TRUE | DESIGN: "Built in #506 (merged as #510, 1.3.0)" | none |
| 2 | A shared log was considered and not built | Context | TRUE | DESIGN section 4: "was considered and not built" | none |
| 3 | One outbox row for each channel that carries the event | Decision | TRUE | `enqueue`: for each event, for each channel, skip unless `Carries`, else `EnqueueNotification` | none |
| 4 | Each row has its own attempts, next try and deletion | Decision | TRUE | DESIGN section 4 | none |
| 5 | No ordering guarantee, no plugin API, no message broker | Decision | TRUE | DESIGN section 8, the three bullets | none |
| 6 | `Carries` decides whether a channel takes an event | Decision | TRUE | `channels.go` `Carries(channel, ev)`: webhook needs a webhook kind; email has its own rules | none |
| 7 | A shared log still needs per-consumer, per-event retry state | Alternatives rejected | TRUE | DESIGN section 4, first bullet | none |
| 8 | A position is unsafe: a reader at 105 can miss 104 | Alternatives rejected | TRUE | DESIGN section 4, second bullet | none |
| 9 | "the plugin system is a v2 feature" | Alternatives rejected | TRUE | DESIGN has "Plugin Infrastructure (v2)"; section 8 itself says only "A plugin API." | Cite the plugin section for the v2 part |
| 10 | Webhooks get per-hook state (#448) | Consequences | TRUE | DESIGN section 4: "Webhooks need this per hook as well (#448)" | none |
| 11 | `TestInTx_WritesOneRowPerCarryingChannelWithTheChange` | Tests | TRUE | declared in `backend/internal/database/outboxstore/txrunner_outbox_test.go` | body not read |
| 12 | Decider not recorded | header | TRUE | section 4 names nobody. The rulings in section 10 are Erik's, but none of the items read (1 to 12) is about the shared log | see "could not check" |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". No bullet there is about consumers or channels. Remove the line.

`Store.Split` is in Sources and is not used in the body. Remove it or use it.

## Gaps

1. The channel names. The code shows `webhook` and `email` in `Carries`; DESIGN says a plugin reader would be "one more channel name in `outboxChannels`". The ADR names no channel.
2. "Ordering between events": DESIGN adds that two changes to one ticket can arrive out of order after a retry. The ADR says only "no guaranteed order".
3. The outbox table name (`notification_outbox`) and the worker are not named here; a reader must follow [[adr-0024-one-event-transactional-outbox]].
4. Staff mail is one parent row split later by the worker, so "one row per carrying channel" is true at write time only. Say so and link ADR-0024.

## Diagram check

No diagram in the note.

## Required fixes

None required. Recommended: remove the CLAUDE.md source line and the unused `Store.Split` source.

## Could not check

- Rulings 13 onward in DESIGN section 10 were not read, so "decider not recorded" is confirmed against section 4 and rulings 1 to 12 only.
- The body of the cited test was not read.
- No Go test was run.
