---
title: "Review: pkg-sla"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-sla

Accuracy review of [[pkg-sla]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**FAIL.**

Two claims are wrong and both would mislead a rebuilder. Rule 5 says the resolution breach works "in the same way" as the response breach; it does not: a resolved ticket is still judged, by the elapsed time frozen when it was resolved. And the note says the sweep runs whether or not the SLA setting is on; only the ticker does, and each tick runs the sweep only when the setting reads true. The arithmetic rules 1 to 4 are right, and the count of 72 tests is right.

Counts: 18 claims checked, 2 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `sla.go`, `crossing.go`, `store.go`, declarations of `service.go`, `sweep.go`, `status.go`, `earlier.go` in `backend/internal/domain/sla`; `backend/cmd/server/main.go` and `sla_wiring.go`. `go list` for the imports.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `Policy`: ID, name, optional priority, optional category, two targets in minutes; nil means all | key table, rule 8 | TRUE | struct and field comments | none |
| 2 | Rule 1: `Elapsed(t, at)` is `ElapsedFrom(t.CreatedAt, 0, t, at)` | Rules | TRUE | one-line body | none |
| 3 | Rule 2: `ElapsedFrom` is `at - start`, less paused seconds from the base, less the open pending interval when `at` is after `PendingSince` | Rules | TRUE | body of `ElapsedFrom` | none |
| 4 | Rule 3: `Record.Elapsed` starts from `StartedAt` when set and passes `PausedSecondsAtStart` | Rules | TRUE | body of `Record.Elapsed` | none |
| 5 | Rule 4: `IsResponseBreached` is false once a first response is recorded; otherwise true at or past the target | Rules | TRUE | `>=` comparison | none |
| 6 | Rule 5: "`IsResolutionBreached` uses the resolution target in the same way." | Rules | WRONG | it does not return false for a resolved record. When `ResolvedAt` is set it returns `ResolutionElapsedAtMetSeconds >= target` (the reading frozen at resolution), or, when that is nil, `Elapsed(t, *ResolvedAt) >= target`. The code comment: "Treating any resolved ticket as met would hide every late resolution". A rebuilder who follows rule 5 builds exactly that defect | see fix 1 |
| 7 | Rule 6: the arithmetic is mirrored in SQL in `ListSLABreachCandidates` and `ListTicketsFiltered` | Rules | TRUE | doc comments on `Elapsed` and `ElapsedFrom`. The comment is stricter than the note: the breach-candidate SQL must be greater than or equal to the Go value (a superset), the list SQL must be equal | none |
| 8 | Rule 7: `AlertFreshness` is 15 minutes | Rules | TRUE | `const AlertFreshness = 15 * time.Minute` | none |
| 9 | Rule 9: `ErrPolicyInUse` is the refusal for deleting a policy that has records | Rules | TRUE | comment: `sla_records.policy_id` is `ON DELETE RESTRICT` | none |
| 10 | `ErrRecordSuperseded` is `ticket.ErrSLARecordSuperseded` | key table | TRUE | `var ErrRecordSuperseded = ticket.ErrSLARecordSuperseded` | none |
| 11 | `Service` holds the store and the atomic writer | key table | TRUE | `NewService(store Store, atomic ticket.Atomic)` | none |
| 12 | Imports: `ticket`, `audit`, `notification`, `uuid`, standard library | Imports | TRUE | `go list` | none |
| 13 | The package has 72 test functions across the seven files named | Tests | TRUE | recount: 9 + 8 + 9 + 1 + 7 + 7 + 31 = 72 | none |
| 14 | "the sweep runs whether or not the SLA setting is on (the comment at the sweep start says so)" | Who calls it | WRONG | `main.go` line 611: "Always started, never gated on cfg.SLAEnabled", and the next lines: whether a tick sweeps is decided in `runSLASweepTick`, which "runs one breach-sweep pass if and only if enabled(ctx)" and returns `ran == false` otherwise. `enabled` reads `adminSvc.SLAEnabled`. The goroutine always runs; the sweep does not | see fix 2 |
| 15 | `SLA_ENABLED` true at start stores `sla_enabled` as true | Configuration | TRUE | `main.go` lines 331 to 332: `adminSvc.SetBool(ctx, admin.KeySLAEnabled, true)` | none |
| 16 | Edge case 2: an open pending interval cancels the base | Edge cases | TRUE | comment on `ElapsedFrom` | none |
| 17 | State diagram: Running, Paused, Responded, Resolved | Flows | TRUE | a fair simplification; see the diagram check | none |
| 18 | `Record`: "the start time, the pause seconds at start, the first-response and resolution times, and the breach stamps" | key table | IMPRECISE | five more fields carry rules: the two at-risk stamps, the two frozen elapsed-at-met readings, and `SupersededAt`. The frozen readings are what claim 6 turns on | list them |

## Gaps a rebuilder would have to guess

- The at-risk line is 80% of the target (`crossing.go`, `status.go`). The number is nowhere in the note.
- What `AlertFreshness` means: a crossing is announced only when it is at most 15 minutes past its threshold. The note gives the number without the rule.
- The sweep interval is one minute (`slaSweepInterval` in `cmd/server/main.go`).
- `recordAttempts` is 3 (`service.go`): a record write races a re-match and is retried.
- A priority re-match supersedes a record and starts a new one (`StartedAt`, `SupersededAt`). The state diagram and the rules leave it out.
- The two event names: `sla.breached` and `sla.at_risk` (`crossing.go`).
- Three service values are built in `main.go`: one with a nil `Atomic` for policies, one gated and logged for the ticket hooks, one with the transaction runner for the sweep. A rebuilder needs to know the sweep is the one that needs `Atomic`.

## Diagram check

The state diagram is consistent with the service methods as a simplification. It omits the superseded state and does not show that a resolved record is still judged for a breach. Its caption cites `RecordFirstResponse` and `ElapsedFrom`, which support it.

## Citations and uncited statements

Rule 5 cites the right function and misstates it. The sweep sentence cites `main.go#run` and misreads the comment there.

## Open questions in the note

The rule 6 question is real. The test it names, `TestListFiltered_SLAAgreesWithStatusFor`, was not read by this review either.

## Required fixes

1. Rule 5 (claim 6).

Old:

````text
5. `IsResolutionBreached` uses the resolution target in the same way.
````

New:

````text
5. `IsResolutionBreached` compares against the resolution target, and a resolved record is still judged. While the record is unresolved it is true when the elapsed time is at or past the target. Once `ResolvedAt` is set it is true when the elapsed reading frozen at resolution (`ResolutionElapsedAtMetSeconds`) is at or past the target; when that reading is nil (an older record) it recomputes the elapsed time as of `ResolvedAt`. A late resolution stays a breach.
````

2. Who calls it (claim 14).

Old:

````text
construct the service and run the sweep on a timer; the sweep runs whether or not the SLA setting is on (the comment at the sweep start says so).
````

New:

````text
construct the service and start a one-minute ticker. The ticker is always started and is never gated on `SLA_ENABLED`; each tick runs the sweep only when the `sla_enabled` setting reads true at that moment (`runSLASweepTick`), and whether a sweep announces is decided by `sla_alerts_enabled`.
````

## What could not be checked

No test was run. The bodies of `service.go`, `sweep.go` and `status.go` were read only at declaration level, so `AttachPolicy`, the sweep's stamping and `StatusFor` were not checked beyond what the note cites. The SQL mirrors were not compared with the Go arithmetic.
