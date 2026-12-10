---
title: "Review: sla-tracking"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: sla-tracking

Accuracy review of [[sla-tracking]] at the pinned commit. The functions the writer flagged were read whole: `planSLARematch`, `planSLARestart`, `rematchSLA`, `applyStatusTimestamps`, `crossingsOf`, `Announce`, `sweepTicket`, `slaEvent`, `FindSLAPolicy`. No Go test was run this round.

## Summary verdict

**PASS WITH FIXES.** One WRONG rule (Rule 14, the pause base of a record a staff change attaches). Three IMPRECISE statements. The flagged claims held: Rule 13 (pause accounting and the clamp), Rules 41 and 43 (freshness and one event), Rules 22 to 24 (re-match outcomes), Rule 6 (the tie). Both halves of the Rule 13 open question can be closed from code.

Counts: 46 claims checked, 1 wrong, 3 imprecise, 0 unverifiable.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `SLA_ENABLED=true` sets the setting at each start, never to false | Rule 2 | TRUE | `main.go`: `if cfg.SLAEnabled { adminSvc.SetBool(ctx, admin.KeySLAEnabled, true) }`; default `false` in `config.go` | none |
| 2 | New ticket gets a record only while on; a read failure is logged and treated as off | Rule 3 | TRUE | `gatedSLA.AttachPolicy` | none |
| 3 | Recording onto an existing record is not gated | Rule 4 | TRUE | `gatedSLA.RecordFirstResponse`, `RecordResolved` delegate | none |
| 4 | Name required; targets above zero and at most int32 max; priority valid | Rule 5 | TRUE | `validatePolicy` | none |
| 5 | Four tiers; NULL matches anything; no match means no SLA | Rule 6 | TRUE | `FindSLAPolicy` at `queries/sla.sql:38` | none |
| 6 | A same-tier tie has no tie-break and no constraint | Rule 6 question | TRUE | `ORDER BY` has the tier `CASE` only, then `LIMIT 1`. Migrations 000001 and 000019 are the only ones that shape `sla_policies`; neither adds a unique constraint on priority and category | Keep the question. It is a real gap in the code, not in the note |
| 7 | Delete refused with `409 policy_in_use`, naming the count; count first, foreign key behind | Rule 7 | TRUE | `Store.DeletePolicy`; `respond.go` maps to `policy_in_use` | none |
| 8 | Clock starts at `started_at`, else creation | Rule 11 | TRUE | `Record.Elapsed` | none |
| 9 | Elapsed formula | Rule 12 | TRUE | `ElapsedFrom` | none |
| 10 | Pending by name; entering opens an interval; leaving adds its length; never negative; rename stops pauses | Rule 13 | TRUE | `applyStatusTimestamps`: `newStatus.Name == StatusNamePending`; `if delta > 0`; decided from `t.PendingSince`, so a renamed status still closes the open interval. The amount is whole seconds (`delta / time.Second`) | Optional: say "in whole seconds" |
| 11 | "This note does not verify" that a deactivated Pending cannot be entered and that a reopen cannot enter it | Rule 13 question | TRUE (and resolvable) | Entered: `ticket/service.go`, the status change refuses `!newStatus.Active && t.StatusID != newStatusID` with `ErrStatusInactive`. Reopen: `Server.reopenTargetStatusID` in `handler_tickets.go` skips an inactive target and falls back to `New` | Replace the question with two cited sentences |
| 12 | "A record a reopen starts over, and a record a staff change attaches to a ticket that never had one, record the pause total as their base." | Rule 14 | WRONG | Reopen half is right: `planSLARestart` sets `PausedSecondsAtStart: pausedSecondsAt(t, now)`. Staff half is wrong: `planSLARematch` returns `SLARecordStart{ID, TicketID, PolicyID}` for `cur == nil`, so the start is NULL (creation) and the base is **0**. `rematchSLA` then replaces start and base only from a superseded record or from `t.LastReopenedAt` and `t.PausedSecondsAtLastReopen`. A ticket that never had a record and was never reopened keeps base 0, as Rule 25 requires. `Record.PausedSecondsAtStart` doc: "Zero for a record that starts at ticket creation" | "A record a reopen starts records the pause total at the reopen as its base. A record a staff change attaches keeps base 0 when the ticket never had a record and was never reopened; otherwise it takes the start and base of the newest superseded record, or of the last reopen when that is later." |
| 13 | Staff public reply records the first response; an internal note and a requester's reply do not | Rule 15 | TRUE | `addReply`: `actor.Role != user.RoleUser && !internal` | none |
| 14 | Writes addressed to the record; three attempts | Rule 17 | TRUE | `recordAttempts = 3`; `ErrRecordSuperseded` loops | none |
| 15 | A reading from before the record's start is dropped | Rule 18 | TRUE | `at.Before(*record.StartedAt)` returns nil | none |
| 16 | Recording failure logged, does not fail the reply | Rule 21 | TRUE | `loggingSLA`; `_ = s.sla.RecordFirstResponse(...)` | none |
| 17 | Outcomes of a staff change: `sla_off`, `none`, `attached`, `unchanged`, `rematched`, `removed` | Rule 22 | TRUE | `planSLARematch` returns exactly these six | none |
| 18 | A staff change never restarts; the new record keeps start, pause base, met and breach facts | Rule 23 | TRUE | `planSLARematch` copies `StartedAt`, `PausedSecondsAtStart`, `Facts` (the at-risk stamps too) | none |
| 19 | No matching policy supersedes and starts none; a later attach resumes from the later of the last reopen and the newest superseded record's start | Rule 24 | TRUE | `rematchSLA`, the `SLAAttached && !reopen` block | none |
| 20 | "A ticket with no record that gets a policy on a staff change starts its record at creation" | Rule 25 | IMPRECISE | True only for a ticket that never had a record **and was never reopened**. A reopened ticket with no record (the reopen landed on a priority with no policy) starts at `last_reopened_at` | Add the condition |
| 21 | Sweep and record writes address the current record by id with `superseded_at` NULL | Rule 28 | TRUE | `StampSLACrossings` at `queries/sla.sql:277`; `SetSLAFirstResponse` | none |
| 22 | A reopen supersedes and starts a record at the reopen with no facts | Rule 29 | TRUE | `planSLARestart` | none |
| 23 | "A reopen writes `sla_restarted` only when it replaces a record" | Rule 30 | IMPRECISE | `changePriorityInTx` writes it for `SLARestarted` **or** `SLARemoved`: also when the record is superseded and no new one starts | "only when it supersedes a record, whether or not a new one starts" |
| 24 | Badge only when a reopen replaced a record with a met or breached fact | Rule 31 | TRUE | `EarlierRecord` | none |
| 25 | Breach at or past the target | Rule 32 | TRUE | `elapsed >= target` | none |
| 26 | At risk: `elapsed × 5 ≥ target × 4` | Rule 33 | TRUE | `atRisk` | none |
| 27 | No at-risk at or past 100%; never both for one target in one pass; none after a breach | Rule 34 | TRUE | `crossingsOf` switch; `won` in `StampSLACrossings` | none |
| 28 | Sweep every minute; tick reads the setting | Rule 37 | TRUE | `slaSweepInterval = time.Minute`; `runSLASweepTick` | none |
| 29 | Tick reads `sla_alerts_enabled`; a failed read skips the tick | Rule 38 | TRUE | `sweepSLA` | none |
| 30 | Per ticket: record, policy, crossings, one transaction; failures joined | Rule 39 | TRUE | `SweepBreaches`, `sweepTicket` | none |
| 31 | Stamp sets only NULL columns of an outstanding target and reports what it set | Rule 40 | TRUE | `StampSLACrossings` `won` CTE | none |
| 32 | Fresh: `elapsed − target ≤ 15 min`; `elapsed − 80% of target ≤ 15 min`; on the SLA clock | Rule 41 | TRUE | `AlertFreshness = 15 * time.Minute`; `elapsed-target <= AlertFreshness`; `elapsed*5-target*4 <= 5*AlertFreshness`; `elapsed` is `Record.Elapsed` | none |
| 33 | Stale stamped silently, counted, never announced later | Rule 42 | TRUE | `Announce`; `res.Stale += out.stale`. It counts each stale crossing, so "once per pass" reads better as "once each" | wording only |
| 34 | At most one event per ticket per pass, in the stamp's transaction; breach outranks; at-risk of the other target rides along | Rule 43 | TRUE | `Announce` switch; `ch.Raise` inside `InTx` | none |
| 35 | Payload `targets`, `policy_id`, `record_id`, `at_risk_targets` only when present; no actor | Rule 44 | TRUE | `slaEvent`, `ticket.SystemEvent` | none |
| 36 | Alerts off: stamps, raises nothing | Rule 45 | TRUE | `if a.Event == "" \|\| !announce { return nil }` after the stamp | none |
| 37 | Migration 000067: off on an upgrade with a person, on for a fresh install, stored value wins | Rule 46 | TRUE | `000067_sla_alerts.up.sql:34`; `ON CONFLICT DO NOTHING` | none |
| 38 | Green, amber, red bands; frozen colour once met | Rule 48 | TRUE | `colorFor`, `targetStatus` | none |
| 39 | Indicator ignores the stamps | Rule 49 | TRUE | `StatusFor` | none |
| 40 | No record or no policy: no indicator | Rule 50 | TRUE | `StatusesFor` skips | none |
| 41 | Sweep interval and freshness are constants | Configuration | TRUE | as above | none |
| 42 | `staff_email_sla_override` is `off` on upgrade | Configuration | TRUE | `000067_sla_alerts.up.sql:42` | none |
| 43 | MCP list accepts `sla` of `breached` or `at_risk` | Interfaces | TRUE | `mcp/server.go` list tool, `Enum("breached", "at_risk")` | none |
| 44 | Audit: `priority_changed` with `sla_outcome` and ids; `sla_restarted` | Events and audit | TRUE | `changePriorityInTx` | none |
| 45 | Four policy routes and operationIds | Interfaces | TRUE | `routes.go` `/sla/policies` with `RequireResource(auth.ResourceSLA)`; all four ids in `openapi.yaml` | none |
| 46 | "Edge cases 1-7" | Rebuild checklist | IMPRECISE | The note has six edge cases | "Edge cases 1-6" |

## Gaps

1. Rule 22 lists the six staff outcomes. The reopen path has its own: `restarted`, and also `attached`, `removed`, `none`, `sla_off` (`planSLARestart`). `restarted` appears nowhere in the note as an outcome value, and it is what the audit entry of a reopen carries.
2. The keys of `sla_restarted` are not stated: before `sla_record_id`, `sla_policy_id`; after `previous_sla_record_id` and, when a record starts, `sla_record_id`, `sla_policy_id`.
3. `priority_changed` is written, and `ticket.priority_changed` raised, only when the priority moved. A reopen at the same priority writes neither. Worth a line.
4. The indicator object's keys are not listed: `policy_id`, `policy_name`, `response` and `resolution` each with `color`, `target_min`, `elapsed_min`, `remaining_min`, `met_at`; `earlier` on the one-ticket read. A rebuilder must guess the JSON.
5. A met target reads its frozen `*_elapsed_at_met_seconds`; only a row with no frozen value recomputes. Rule 48 says "frozen colour" without the mechanism.
6. `SweepResult` and the log line (`evaluated`, `stamped`, `announced`, `stale`, logged only when one of the last three is non-zero) are not described.
7. A record superseded between the read and the stamp returns no row, and the pass skips it silently (`ErrRecordSuperseded`). Rule 28 implies it; say it for the sweep.
8. The candidate query (`ListSLABreachCandidates`) must be a superset of the Go decision, and the list filter must equal it. The note does not state this three-copy rule, which the code comments call out as a change-together constraint.
9. The 409 message text for a policy in use is not given ("it is attached to N ticket(s), ...").

## Diagram check

- Sweep sequence: matches `sweepSLA`, `runSLASweepTick`, `SweepBreaches`, `sweepTicket`. One detail: the crossings are decided **before** the transaction opens, and the ticket is re-read inside it for the event; the diagram shows the first and not the second.
- Target state diagram: consistent with `colorFor` and `crossingsOf`. "Red --> Met (breach kept)" is right.

## Citations

- Rule 14 cites `pausedSecondsAt`, which supports only the reopen half.
- Rule 36 and Rule 47 cite `queries/sla.sql:277`. It supports "never cleared by the sweep"; the "copied to the record a priority change puts in place" half is `planSLARematch` (`Facts: cur.Facts`).
- Rule 1 cites `admin.Service.SLAEnabled`; not opened.

## Open questions in the note

- Rule 6: real, confirmed.
- Rule 13: closable (claim 11).
- Rules 20, 45, 53: real.

## Required fixes

1. Rule 14: rewrite as in claim 12.
2. Rule 25: add "and was never reopened".
3. Rule 30: "replaces" -> "supersedes, whether or not a new one starts".
4. Rebuild checklist: "Edge cases 1-7" -> "Edge cases 1-6".
5. Rule 13: replace the question with the two verified sentences.
6. Add `restarted` to the outcome vocabulary (gap 1).

## Not checked

- Rules 1, 8, 9, 10, 16, 19, 20, 26, 27, 35, 36, 51, 52, 53 were not traced line by line; their cited tests were not read. Rule 19's SQL was read only to the statement header.
- No test was run; no schema probe was made (the constraint question was answered from the migration files).
- Frontend paths in "UI" were not opened.
