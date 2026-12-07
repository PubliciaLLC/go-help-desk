---
title: "Review: pkg-sla (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-sla (recheck)

Second-pass accuracy review of [[pkg-sla]] at the pinned commit, after the fixes for the first review ([[pkg-sla-review]]). Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Both first-round WRONG claims are fixed and the new text is true in the code: rule 5 now follows `IsResolutionBreached` branch by branch, and the sweep sentence now says the ticker always runs and each tick is gated on the setting. One sentence the fixer added to rule 7 is IMPRECISE: it applies the 15-minute freshness to the at-risk line only. The code applies it to both thresholds.

Counts: 22 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run. Files opened: `sla.go` (`Policy`, `Record`, the four functions, whole), `crossing.go` (whole), `store.go` (the errors), `service.go` and `status.go` (declarations, `recordAttempts`, `atRisk`, `colorFor`), `cmd/server/main.go` (`slaSweepInterval`, `runSLASweepTick`, the sweep goroutine, the three `sla.NewService` calls), `server/handler_sla.go`, `server/ticket_view.go`. Test functions recounted per file.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Rule 5: a resolved record is still judged | yes | `IsResolutionBreached`: with `ResolvedAt` set, the frozen `ResolutionElapsedAtMetSeconds` against the target; when that is nil, `r.Elapsed(t, *r.ResolvedAt)`; unresolved, `r.Elapsed(t, now)`; all with `>=` |
| 2 | Who calls it: the ticker always runs, the sweep does not | yes | `main.go`: "Always started — never gated on cfg.SLAEnabled"; `runSLASweepTick` returns `ran == false` unless `enabled(ctx)`; `enabled` reads `adminSvc.SLAEnabled`; the sweep closure passes `adminSvc.SLAAlertsEnabled` to `sweepSLA`, which sets the announce flag |
| 3 | `Record` row: the five missing fields | yes | `ResponseAtRiskAt`, `ResolutionAtRiskAt`, `ResponseElapsedAtMetSeconds`, `ResolutionElapsedAtMetSeconds`, `SupersededAt` are all in the struct |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `slaSweepInterval` is one minute (Who calls it, added text) | TRUE | `const slaSweepInterval = time.Minute` | none |
| 2 | `Record` fields as listed (Key types, added text) | TRUE | struct; `PausedSecondsAtStart` and the two at-risk stamps are not in the JSON | none |
| 3 | `Policy`: optional priority and category, two targets in minutes (rule 8) | TRUE | struct and field comments | none |
| 4 | `Elapsed(t, at)` is `ElapsedFrom(t.CreatedAt, 0, t, at)` (rule 1) | TRUE | one-line body | none |
| 5 | `ElapsedFrom` arithmetic (rule 2) | TRUE | body: the open interval is subtracted only when `at` is after `PendingSince` | none |
| 6 | `Record.Elapsed` uses `StartedAt` and `PausedSecondsAtStart` (rule 3) | TRUE | body | none |
| 7 | `IsResponseBreached`: false once responded, otherwise at or past the target (rule 4) | TRUE | body, `>=` | none |
| 8 | Rule 5, each of its four sentences | TRUE | see first-round row 1 | none |
| 9 | "A crossing of the at-risk line (80% of the target) is announced only when it is at most 15 minutes past that line" (rule 7, added text) | IMPRECISE | true, and half the rule. `crossingsOf` sets `Fresh` for a breach as `elapsed-target <= AlertFreshness` and for an at-risk crossing as `elapsed*5-target*4 <= 5*AlertFreshness`. `Announce` announces a newly stamped crossing of either kind only when it is fresh; the rest are counted as `Stale` and stamped silently. A rebuilder who follows the sentence would announce a breach found hours late | see fix 1 |
| 10 | The at-risk line is 80% of the target (rule 7, added text) | TRUE | `atRisk` in `status.go`: at or past 80%, in integer arithmetic | none |
| 11 | The events are `sla.at_risk` and `sla.breached` (rule 7, added text) | TRUE | `EventAtRisk`, `EventBreached` in `crossing.go`; the cited symbol `Event` is the type | none |
| 12 | A record write is tried up to three times when it races a re-match (rule 7, added text) | TRUE | `recordAttempts = 3`; comment above it | none |
| 13 | `ErrPolicyInUse`: a policy with records cannot be deleted (rule 9) | TRUE | comment: `sla_records.policy_id` is `ON DELETE RESTRICT` | none |
| 14 | `ErrRecordSuperseded` is `ticket.ErrSLARecordSuperseded` | TRUE | `store.go` | none |
| 15 | The five store-level errors are in `store.go`; `ErrValidation` is in `service.go` | TRUE | declarations | none |
| 16 | `Service` holds the store and the atomic writer | TRUE | two fields | none |
| 17 | `StatusFor`, `Status`, `TargetStatus`, `Color` in `status.go`; `EarlierRecord`, `EarlierView` in `earlier.go` | TRUE | declarations | none |
| 18 | The service methods named in the key table exist | TRUE | `AttachPolicy`, `RecordFirstResponse`, `RecordResolved`, `EvaluateBreaches`, `SweepBreaches`, `StatusesFor`, `Earlier`, and the five policy methods | none |
| 19 | 72 test functions across the seven files named (Tests) | TRUE | recounted: 9 + 8 + 9 + 1 + 7 + 7 + 31 = 72. An eighth file, `sweep_fakes_test.go`, has none | none |
| 20 | `TestSLAStore_DeletePolicy_RefusesPolicyWithRecords` is in `database_test.go` | TRUE | line 964 | none |
| 21 | `SLA_ENABLED` true stores `sla_enabled` true at start (Configuration) | TRUE | `main.go` lines 331 to 332 | none |
| 22 | `internal/server` reads statuses through `StatusesFor` and the policy handlers call the policy methods | TRUE | `ticket_view.go` line 186; `handler_sla.go` | none |


## Gaps

- A breach outranks an at-risk crossing in one pass, and an at-risk crossing of the other target rides along on the breach event (`Announce`). Not stated.
- A target that is met, or whose breach stamp is set, never crosses again (`Crossings`). Not stated.
- A re-match supersedes a record and starts a new one. The state diagram still omits it; the note's caption says "Simplified".
- Three service values are built in `main.go`: one with a nil `Atomic` for policies and statuses, one gated and logged for the ticket hooks, one with the transaction runner for the sweep. Only the last can stamp.
- A failed read of `sla_enabled` or `sla_alerts_enabled` skips the tick.
- Edge case 2 gives the right result (the reading stays at its value from before Pending) with a loose reason. The reading holds because the open interval is subtracted in full. "Cancels the base" in the code comment is the narrower case of a Pending interval that was already open when the record started.

## Diagram check

The state diagram is consistent with the service methods as a simplification. It does not show the superseded state, nor that a resolved record is still judged; rule 5 now states the second in words.

## Required fixes

1. Rule 7.

   Old text:

   ````text
   A crossing of the at-risk line (80% of the target) is announced only when it is at most 15 minutes past that line; the events are `sla.at_risk` and `sla.breached`
   ````

   New text:

   ````text
   A crossing is announced only when it is fresh: at most 15 minutes past its own threshold, which is the target for a breach and 80% of the target for at risk. A crossing found later is stamped and not announced. The events are `sla.at_risk` and `sla.breached`
   ````

## Not checked

- No test was run. `sweep.go`, `AttachPolicy` and `StatusFor` were read at declaration level only. The SQL mirrors of the elapsed-time arithmetic were not compared with the Go.
