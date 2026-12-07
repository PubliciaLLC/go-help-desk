---
title: SLA tracking
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/domain/sla/**
  - backend/internal/database/slastore/**
  - backend/internal/server/handler_sla.go
  - backend/internal/server/sla_wiring.go
  - backend/cmd/server/sla_wiring.go
  - backend/cmd/server/main.go
  - backend/internal/domain/ticket/sla_rematch.go
  - backend/queries/sla.sql
design_sections:
  - SLA Tracking (v1)
  - SLA Policies
  - Policy Matching
  - Re-matching when priority changes
  - Re-matching when the category changes
  - Timer Mechanics (pause / resume)
  - Breach Evaluation
  - Breach and at-risk notifications
  - SLA Indicators
migrations: ["000001", "000019", "000025", "000027", "000043", "000067"]
openapi_tags: ["Admin: SLA"]
aliases: [SLA, service levels]
---
# SLA tracking

SLA tracking gives each ticket two timed targets, a first response and a resolution, chosen by a policy. A background sweep stamps a breach the first time a target runs out, and raises an alert for staff and webhooks when a target is breached or reaches 80% of its time. Staff see a live colour on each ticket. Requesters never see any of it.

**Spec:** `DESIGN.md`, section "SLA Tracking (v1)" and its subsections. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The alert delivery is described in [[notifications-and-email]] and the webhook shape in [[webhook-payloads]].

## Scope

In: the on and off switch, policies and matching, the per-ticket record and its clock, pause on Pending, first response and resolution recording, priority and category re-matching, the breach sweep, the at-risk and breach alerts (their decision and their one-event rule), the indicator, and the policy admin routes.

Out: staff and requester e-mail for the alerts ([[notifications-and-email]]), the webhook formats ([[webhooks]]), the ticket status machine that decides when Pending is entered ([[ticket-lifecycle]]), the ticket queue's SLA filter and sort ([[ticket-list-views-and-filters]]), and the table layout ([[data-sla]]). Escalation tiers and a group lead are not built (spec, "Breach and at-risk notifications").

## Concepts

- **Policy**: a named pair of targets in minutes (response, resolution), optionally narrowed to a priority and a category.
- **Tier**: how specific a policy is. Priority and category beats priority alone, which beats category alone, which beats the catch-all.
- **Record**: one row per ticket and SLA clock (`sla_records`). At most one is current. A superseded record is history and is never evaluated again.
- **Clock**: a record's start (`started_at`, or the ticket's creation when empty) and its pause base (`paused_seconds_at_start`).
- **Pause**: time the ticket spends in the status named `Pending`. It is subtracted from elapsed time.
- **Elapsed**: time since the clock started, minus the pause total, minus any open Pending interval.
- **Breach**: elapsed time reaches the target. Stamped once, in `response_breached_at` or `resolution_breached_at`.
- **At risk**: elapsed time reaches 80% of the target, and the target is not yet breached. Stamped once, in `response_at_risk_at` or `resolution_at_risk_at`.
- **Fresh crossing**: a breach or at-risk crossing that the sweep stamps within 15 minutes of the threshold. Only fresh crossings are announced.

## Data

| Table | Role here | Data note |
|---|---|---|
| `sla_policies` | Name, optional priority and category, two target minutes. A policy is not audited. | [[data-sla]] |
| `sla_records` | One row per clock: policy (ON DELETE RESTRICT), first response, resolution, the four breach and at-risk stamps, `superseded_at`, `started_at`, `paused_seconds_at_start`, and the met-time elapsed snapshots | [[data-sla]] |
| `tickets` | `pending_since` and `sla_paused_seconds` (pause state) | [[data-tickets]] |
| `settings` | `sla_enabled`, `sla_alerts_enabled`, the four `staff_email_*_override` keys (mail side only) | [[settings-keys]] |
| `users` | `email_notify_sla`, the per-person alert switch | [[data-identity-and-sessions]] |

## Rules

Switches

1. SLA tracking runs only while the `sla_enabled` setting is true. The setting is read on each use, so a change needs no restart. (src: backend/internal/domain/admin/service.go#Service.SLAEnabled) (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) (spec: DESIGN.md, section "SLA Tracking (v1)")
2. `SLA_ENABLED=true` sets the setting to true at every start. It never sets it to false. (src: backend/cmd/server/main.go#run) (spec: DESIGN.md, section "SLA Tracking (v1)")
3. A new ticket gets a record only while SLA tracking is on. A read failure on the setting is logged and treated as off for that ticket. (src: backend/cmd/server/sla_wiring.go#gatedSLA.AttachPolicy) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_AttachPolicyNoOpsWhenDisabled) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_AttachPolicyLogsReadFailureAndFailsSafe)
4. Recording a first response or a resolution onto an existing record is not gated on the setting. (src: backend/cmd/server/sla_wiring.go#gatedSLA.RecordFirstResponse) (test: backend/cmd/server/sla_wiring_test.go#TestGatedSLA_RecordMethodsAlwaysDelegateRegardlessOfToggle) (test: backend/cmd/server/sla_wiring_test.go#TestSLAToggleOff_StillStampsALateBreachAtRecordTime)

Policies

5. A policy needs a name, and each target must be more than zero minutes and at most the largest 32-bit integer. The priority, if given, must be one of the four priorities. (src: backend/internal/domain/sla/service.go#validatePolicy) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_NameAndTargets) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyPriorityValidation) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_AcceptsInt32Boundary)
6. A policy is matched by the four tiers, most specific first: priority and category; priority only; category only; then the catch-all. A null column matches any value. If nothing matches, the ticket has no SLA. (src: backend/queries/sla.sql:38) (src: backend/internal/database/slastore/slastore.go#Store.FindPolicy) (spec: DESIGN.md, section "Policy Matching")
   > [!question] Two policies with the same tier and the same match are not refused by a constraint this note found, and `FindSLAPolicy` returns one row with `LIMIT 1` and no tie-break. No test pins which one wins.
7. A policy that any record references cannot be deleted. The refusal is `409 policy_in_use` and names how many tickets depend on it. The store counts first, and the foreign key backs the count up. (src: backend/internal/database/slastore/slastore.go#Store.DeletePolicy) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_sla_test.go#TestDeleteSLAPolicy_InUse_Returns409) (test: backend/internal/database/slastore/policy_in_use_test.go#TestDeletePolicy_RecordReferencingIt_TriggersRealForeignKeyViolation)
8. A policy that no record references can be deleted. (test: backend/internal/server/handler_sla_test.go#TestDeleteSLAPolicy_Unused_Returns204)
9. Editing a policy writes no audit entry. The handler writes the policy and returns it. (src: backend/internal/server/handler_sla.go#Server.handleUpdateSLAPolicy) (spec: DESIGN.md, section "SLA Policies")
10. An edit to a policy changes the targets that later reads use, because the record holds only the policy id. A breach already stamped is not cleared by an edit. (src: backend/internal/domain/sla/service.go#Service.StatusesFor) (test: backend/internal/domain/sla/service_test.go#TestEvaluateBreaches_StampSurvivesPolicyChange)
    > [!question] No test pins that a later read of the indicator uses the edited target. Only the stamp's survival is pinned.

Clock and pause

11. A record's clock starts at its `started_at`, or at the ticket's creation when `started_at` is empty. (src: backend/internal/domain/sla/sla.go#Record.Elapsed) (test: backend/internal/domain/sla/sla_test.go#TestRecord_Elapsed)
12. Elapsed time is the time since the start, minus the pause total counted from the pause base, minus any open Pending interval. (src: backend/internal/domain/sla/sla.go#ElapsedFrom) (test: backend/internal/domain/sla/sla_test.go#TestElapsedFrom)
13. The status named `Pending` is the pause status. Entering it opens an interval. Leaving it, to any status, adds the interval's whole length to `sla_paused_seconds`, and never adds a negative amount. Renaming the status stops pauses from then on. (src: backend/internal/domain/ticket/service.go#applyStatusTimestamps) (src: backend/internal/domain/ticket/ticket.go#StatusNamePending) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestStatusTransitions_MaintainSLAPause)
    > The spec's rule that a deactivated status stops tickets entering Pending is enforced in code: a status change into an inactive status is refused with `ErrStatusInactive`, unless the ticket already holds that status (src: backend/internal/domain/ticket/service.go#Service.updateStatusInTx). A reopen never enters an inactive target: `reopenTargetStatusID` skips it and the reopen goes to `New` (src: backend/internal/server/handler_tickets.go#Server.reopenTargetStatusID).
14. A record a reopen starts records the pause total at the reopen as its base. A record a staff change attaches keeps base 0 when the ticket never had a record and was never reopened. Otherwise a staff-attached record takes the start and base of the newest superseded record, or of the last reopen when that is later. Time paused before the base does not count. (src: backend/internal/domain/ticket/sla_rematch.go#pausedSecondsAt) (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/domain/ticket/service.go#Service.rematchSLA) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPausedSecondsAt)

Recording the first response and the resolution

15. A staff public reply records the first response. An internal note does not, and a requester's reply does not. (src: backend/internal/domain/ticket/service.go#Service.addReply) (spec: DESIGN.md, section "Policy Matching")
16. Resolving or closing a ticket with no earlier staff reply records the first response at the resolution instant. A ticket with an earlier reply keeps that reply. (src: backend/internal/domain/sla/service.go#Service.RecordResolved) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_NoPriorReplyDoesNotShowFalseResponseBreach) (spec: DESIGN.md, section "SLA Policies")
17. The first-response and resolution writes are addressed to the record they were computed from. If that record was superseded, the write does nothing. The recording code retries on the current record up to three attempts, then returns an error that the boundary logs. (src: backend/internal/domain/sla/service.go#Service.recordOnCurrentRecord) (src: backend/internal/domain/sla/service.go#recordAttempts) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_GivesUpAfterThreeAttempts) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_RetriesOnTheRecordThatReplacedIt)
18. A first response or resolution from before the record's clock started is dropped, not written. (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_AReadingFromBeforeTheRecordStartedIsNeverWritten) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_ARestartDropsAReadingFromBeforeIt)
19. The record write stamps the breach in the same statement when the target had already run out at that instant. A target met at exactly its length is stamped breached. (src: backend/queries/sla.sql:81) (test: backend/internal/database/slastore/slastore_test.go#TestSetFirstResponse_StampsBreachAtomicallyWithTheFact) (test: backend/internal/database/slastore/slastore_test.go#TestRecordTimeStatements_ElapsedExactlyAtTargetStampsABreach)
20. A record write never sends an alert. Only the sweep raises alerts. (src: backend/internal/domain/sla/service.go#Service.RecordFirstResponse) (spec: DESIGN.md, section "Breach and at-risk notifications")
    > [!question] No test pins that a record write sends no alert. The sweep's tests pin the sweep's alerts only.
21. A recording failure is logged at the boundary and does not fail the reply or the resolution. (src: backend/cmd/server/sla_wiring.go#loggingSLA.RecordFirstResponse) (test: backend/cmd/server/sla_wiring_test.go#TestLoggingSLA_LogsDiscardedErrorsAtTheBoundary) (test: backend/internal/domain/ticket/service_reply_test.go#TestAddReply_SLAFailureDoesNotLoseTheReply)

Re-matching on a priority or category change (staff changes)

22. A priority change or a category change matches the policy again, by the same four tiers, in the change's own transaction. The outcome is one of `sla_off`, `none`, `attached`, `unchanged`, `rematched` or `removed`. A reopen uses its own plan (`planSLARestart`), whose outcomes are `sla_off`, `none`, `attached`, `removed` and `restarted`; `restarted` is the one that supersedes a record and starts both clocks again from the reopen. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (src: backend/internal/domain/ticket/sla_rematch.go#SLAOutcome) (test: backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARematch) (spec: DESIGN.md, section "Re-matching when priority changes")
23. A staff change never restarts a clock. A new record keeps the old record's start, pause base and met and breach facts. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_StaffChangeNeverRestartsAMetRecord) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_SamePolicyIsUnchanged)
24. A priority with no matching policy supersedes the record and leaves the ticket with none. A later change that gives it a policy again resumes from the later of the last reopen and the newest superseded record's start. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_NoMatchingPolicySupersedesAndStartsNothing) (test: backend/internal/domain/ticket/reopen_test.go#TestReopenWithNoPolicy_TheNewestRestartWins) (spec: DESIGN.md, section "Re-matching when priority changes")
25. A ticket with no record that gets a policy on a staff change starts its record at creation, not at the change, provided the ticket was never reopened. A reopened ticket with no record (the reopen landed on a priority with no policy) starts its record at the last reopen (src: backend/internal/domain/ticket/ticket.go#Ticket.LastReopenedAt) (src: backend/internal/domain/ticket/service.go#Service.rematchSLA). (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_NoRecordYetStartsOneFromTicketCreation) (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_RunningRecordFromCreationStaysFromCreation)
26. A priority change on a Resolved or Closed ticket is refused with `409 ticket_closed`, and changes nothing. (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_ResolvedAndClosedAreRefused)
27. A category change re-matches the policy the same way, and only the category can change the match. A change of type or item alone is audited with no SLA outcome. A closed ticket cannot be reclassified. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARematch) (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_OutcomesFollowThePriorityTable) (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_ATypeOnlyChangeIsAuditedAndLeavesTheSLAAlone) (spec: DESIGN.md, section "Re-matching when the category changes")
28. A superseded record is never evaluated, and its stamps are never changed by the sweep. The sweep and the record writes address the current record by id with `superseded_at` NULL. (src: backend/queries/sla.sql:277) (test: backend/internal/domain/sla/record_race_test.go#TestSweepBreaches_ARecordSupersededBeforeTheStampIsSkipped)

Reopen restarts both clocks

29. A reopen by any door supersedes the current record and starts a new one at the reopen, with no facts. Both targets are timed again. A reopen restarts the clock even when the priority does not change. (src: backend/internal/domain/ticket/sla_rematch.go#planSLARestart) (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA) (test: backend/internal/domain/ticket/priority_change_test.go#TestReopenBump_AtTheSamePriorityStillRestartsBothClocks) (spec: DESIGN.md, section "Re-matching when priority changes")
30. A reopen writes `sla_restarted` when it supersedes a record (outcome `restarted` or `removed`), whether or not a new record starts. A reopen that starts a first clock on a ticket with no record writes none. (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_StartingAFirstClockWritesNoSLARestarted) (test: backend/internal/domain/ticket/reopen_test.go#TestReopenWithNoPolicy_SLARestartedIsWrittenOnlyWhenARecordWasReplaced)
31. The "SLA restarted" badge appears only when a reopen replaced a record with a met or breached fact. `GET /tickets/{id}` carries the earlier record as `sla.earlier`. A list row never carries it. (src: backend/internal/domain/sla/earlier.go#EarlierRecord) (test: backend/internal/domain/sla/earlier_test.go#TestEarlierRecord) (test: backend/internal/server/handler_tickets_sla_earlier_test.go#TestTicketSLA_EarlierRecord_HTTP)

Breach and at-risk crossings

32. A target is breached when elapsed time is at or past the target. Reaching it exactly counts. (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
33. A target is at risk when elapsed time is at or past 80% of the target, computed as `elapsed × 5 ≥ target × 4` with no division. (src: backend/internal/domain/sla/status.go#atRisk) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
34. An at-risk crossing is stamped only while the target is below 100%. A breach and an at-risk stamp are never written for one target in one pass. A breached target never gets an at-risk stamp afterwards. (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BreachStampedTargetNeverCrossesAgain)
35. A met target never crosses. (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_MetTargetNeverCrosses)
36. A breach stamp is kept when the ticket is reopened or its policy changes. It is copied to the record a priority change puts in place. (src: backend/queries/sla.sql:277) (test: backend/internal/domain/sla/service_test.go#TestEvaluateBreaches_StampSurvivesPolicyChange) (spec: DESIGN.md, section "Breach Evaluation")

The sweep

37. The sweep runs every minute, from a goroutine that `run` starts. Each tick reads the setting and does nothing while SLA tracking is off. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#runSLASweepTick) (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled) (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_RunsAndPropagatesWhenEnabled)
38. A tick reads `sla_alerts_enabled` itself. A failed read skips the tick, so no crossing is stamped silently by mistake. (src: backend/cmd/server/sla_wiring.go#sweepSLA) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_AFailedSettingReadSkipsTheTick) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_ReadsTheAlertsSettingPerTickAndPassesItOn)
39. The sweep reads the candidate tickets, then for each ticket reads its current record and policy, decides the crossings, and writes them in one transaction. A failure on one ticket is joined into the pass's error and the others go on. (src: backend/internal/domain/sla/service.go#Service.SweepBreaches) (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AFailedTransactionRaisesNothingAndTheOthersGoOn)
40. The stamp statement sets only the columns still NULL, and only for a target still outstanding. It reports which columns this statement set. Only those are announced. (src: backend/queries/sla.sql:277) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet)
41. A crossing is fresh when the sweep stamps it within 15 minutes of the threshold on the SLA clock: `elapsed − target ≤ 15 min` for a breach, `elapsed − 80% of target ≤ 15 min` for at-risk. Pause time does not make a crossing stale. (src: backend/internal/domain/sla/crossing.go#AlertFreshness) (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_FreshnessAcrossAPause)
42. A stale crossing is stamped silently, counted once per pass, and never announced later. (src: backend/internal/domain/sla/crossing.go#Announce) (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce)
43. Each ticket's pass raises at most one event, in the same transaction as its stamps. A breach outranks an at-risk crossing. A breach with a fresh at-risk of the other target is one `sla.breached` that names both. (src: backend/internal/domain/sla/crossing.go#Announce) (src: backend/internal/domain/sla/sweep.go#slaEvent) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_OneTransactionStampsAndRaisesOnePerTicket) (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce)
44. The event's payload carries `targets`, `policy_id` and `record_id`, with `at_risk_targets` only when an at-risk target rides along. The actor is null. The typed alert field carries the same enums for mail. (src: backend/internal/domain/sla/sweep.go#slaEvent) (test: backend/internal/server/notify/sla_events_test.go#TestRawBody_SLAShapes)
45. When `sla_alerts_enabled` is off, the sweep still stamps and raises nothing. A crossing stamped while it is off is never announced later. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/cmd/server/sla_wiring.go#sweepSLA) (spec: DESIGN.md, section "Breach and at-risk notifications")
    > [!question] The spec's last sentence, "never announced later", follows from the stamp being set. No test pins the second half.
46. Migration `000067` stores `sla_alerts_enabled` as off on an upgrade that already has a person, and as on for a fresh install. An existing value wins. (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:34) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_FreshInstallDefaults) (test: backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_StoredValuesWin)
47. The alert stamps (`response_at_risk_at`, `resolution_at_risk_at`) are write-once and are never cleared. A reopen starts a record with none. (src: backend/queries/sla.sql:277) (spec: DESIGN.md, section "Breach and at-risk notifications")
    > [!question] No test pins "never cleared" for the at-risk stamps. The breach stamps are pinned by TestEvaluateBreaches_StampSurvivesPolicyChange.

Indicator and visibility

48. The indicator is green below 80% of the target, amber from 80% to below 100%, and red at 100% or past it. A target whose time is already recorded shows its frozen colour. (src: backend/internal/domain/sla/status.go#colorFor) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_ResponseColorBoundaries) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_MetTargetsFreezeAtTheirOwnInstant)
49. The indicator reads the live clock, not the breach or at-risk stamps. (src: backend/internal/domain/sla/status.go#StatusFor) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_IgnoresBreachStamps) (test: backend/internal/domain/sla/crossing_test.go#TestStatusFor_IgnoresAtRiskStamps)
50. A ticket with no record, or with a record whose policy no longer exists, has no indicator. The API answers `"sla": null`. (src: backend/internal/domain/sla/service.go#Service.StatusesFor) (test: backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_NoPolicy_NullOnListAndDetail)
51. With SLA tracking off, the indicator is null even when a record exists. (test: backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_DisabledFeature_NullEvenWithRecord)
52. A requester never sees SLA data on their ticket. The API answers `"sla": null`. (test: backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_UserRoleNeverSeesSLA)
53. The policy routes sit in the admin router, which requires the administrator role and MFA. (src: backend/internal/server/routes.go#Server.adminRouter)
    > [!question] The key-scope behaviour of the policy routes was not checked beyond the route group. Check the capability note before relying on it.
54. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused the policy routes with `403 mfa_cleanup_required` before the administrator role check runs, because the cleanup gate sits ahead of routing in `Server.buildRouter`. None of the policy routes is on the cleanup allow list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Edge cases

1. A ticket that reaches Resolved before any staff reply has its response breach judged at the resolution instant, not left open. (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_NoPriorReplyDoesNotShowFalseResponseBreach)
2. A target met at exactly its length is stamped breached when the reply lands at that instant. (test: backend/internal/database/slastore/slastore_test.go#TestRecordTimeStatements_ElapsedExactlyAtTargetStampsABreach)
3. A late breach found by the sweep that is more than 15 minutes old is stamped and not announced. (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
4. A sweep that finds a breach on one target and an at-risk on the other sends one `sla.breached`, with `at_risk_targets` naming the other. (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce)
5. Two sweeps at once on one ticket: the second finds the columns set and announces nothing. (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet)
6. A first response or resolution that finds its record superseded is retried against the record that replaced it. (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_RetriesOnTheRecordThatReplacedIt)

## Flows

The breach sweep, one pass for one ticket:

```mermaid
sequenceDiagram
    participant G as Sweep goroutine (run)
    participant W as sweepSLA / runSLASweepTick
    participant S as sla.Service.SweepBreaches
    participant T as ticket.Atomic transaction
    participant O as Outbox (in the transaction)
    G->>W: tick every minute
    W->>W: sla_enabled? (skip when off or unreadable)
    W->>W: sla_alerts_enabled? (announce flag; skip tick when unreadable)
    W->>S: SweepBreaches(now, announce)
    S->>S: candidates (ListBreachCandidates)
    loop each ticket
        S->>S: current record, policy, Crossings(elapsed)
        S->>T: InTx
        T->>T: StampSLACrossings (sets NULL columns only)
        T->>S: columns this statement set
        S->>S: Announce (fresh crossings only)
        alt something fresh and announce on
            S->>O: one sla.breached or sla.at_risk
        end
        T-->>S: commit (stamps and rows together)
    end
    S-->>W: SweepResult (evaluated, stamped, announced, stale)
```

Caption: one sweep pass, with the decision made from the reading and the stamp statement telling the pass what it set. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/cmd/server/sla_wiring.go#sweepSLA)

The state of one target's clock:

```mermaid
stateDiagram-v2
    [*] --> Green: below 80%
    Green --> Amber: elapsed reaches 80% (at-risk stamp, fresh or silent)
    Amber --> Red: elapsed reaches 100% (breach stamp, fresh or silent)
    Green --> Met: first response or resolution recorded
    Amber --> Met: first response or resolution recorded
    Red --> Met: first response or resolution recorded (breach kept)
    Green --> Superseded: staff re-match or reopen replaces the record
    Amber --> Superseded: staff re-match or reopen replaces the record
    Red --> Superseded: staff re-match or reopen replaces the record
    Met --> [*]
    Superseded --> [*]
```

Caption: the states one target passes through. Pause freezes elapsed time, so a paused target does not move between Green, Amber and Red. (src: backend/internal/domain/sla/status.go#colorFor) (src: backend/internal/domain/sla/crossing.go#crossingsOf)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/admin/sla/policies` | listSLAPolicies | Administrator; `ResourceSLA` scope |
| POST | `/api/v1/admin/sla/policies` | createSLAPolicy | Administrator; `ResourceSLA` scope |
| PATCH | `/api/v1/admin/sla/policies/{id}` | updateSLAPolicy | Administrator; `ResourceSLA` scope |
| DELETE | `/api/v1/admin/sla/policies/{id}` | deleteSLAPolicy | Administrator; `ResourceSLA` scope |

The policy routes sit in the admin router, which requires the administrator role and MFA (src: backend/internal/server/routes.go#Server.adminRouter). The `sla` object on a ticket is part of `GET /api/v1/tickets/{id}` and the ticket list (operationIds in [[ticket-list-views-and-filters]]).

Policy fields in the request: `name`, `priority` (or `clear_priority`), `category_id` (or `clear_category`), `response_target_min`, `resolution_target_min` (src: backend/internal/server/handler_sla.go#Server.handleUpdateSLAPolicy).

### MCP tools

No MCP tool reads or writes SLA policies. The ticket list tool accepts an `sla` filter of `breached` or `at_risk` (src: backend/internal/mcp/server.go#Server.handleListTickets) (spec: DESIGN.md, section "SLA Indicators").

### UI

- `frontend/src/pages/admin/settings/sections/SLASection.tsx`: the switch and the summary on the Features page.
- `frontend/src/pages/admin/settings/sections/SLAPoliciesSection.tsx`: the policy list and editor.
- `frontend/src/pages/admin/settings/sections/SLAAlertsSection.tsx`: the alerts switch.
- `frontend/src/components/ticket/SLAIndicator.tsx`: the indicator and the "SLA restarted" badge on a ticket.

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `sla_enabled` (setting) | off on a fresh install | Whether new tickets get a record and whether the sweep runs. Read live. ([[settings-keys]]) |
| `SLA_ENABLED` (env) | `false` | When `true`, sets `sla_enabled` to true at each start. Never sets it to false. ([[env-vars]]) |
| `sla_alerts_enabled` (setting) | off after an upgrade with people; on for a fresh install (migration 000067) | Whether the sweep announces what it stamps. ([[settings-keys]]) |
| `staff_email_sla_override` (setting) | `user` (on upgrade, `off`) | Whether the SLA switch is forced for every staff member, for mail. ([[notifications-and-email]]) |

The sweep interval is one minute and the freshness window is 15 minutes. Both are constants, not settings (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/internal/domain/sla/crossing.go#AlertFreshness).

## Events and audit

Events raised by the sweep: `sla.breached` and `sla.at_risk`, one per ticket per pass, both in the webhook list (src: backend/internal/domain/notification/channels.go#WebhookEvents). The mail and webhook details are in [[notifications-and-email]] and [[webhooks]]. The event rules are in [[events-and-outbox]].

Audit entries written by the ticket side of this feature:

- `priority_changed`, with `sla_outcome` and the policy and record ids before and after. Written only when the priority moved: a reopen at the same priority writes no `priority_changed` entry (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx). (test: backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_WritesThePriorityAndOneAuditEntry)
- `classified`, with the same outcome vocabulary, on a category change (test: backend/internal/domain/ticket/reclassify_sla_test.go#TestReclassify_IsAuditedWithTheSLAOutcome).
- `sla_restarted`, when a reopen supersedes a record. Before: `sla_record_id` and `sla_policy_id`. After: `previous_sla_record_id`, plus `sla_record_id` and `sla_policy_id` when a new record starts. (src: backend/internal/domain/ticket/service.go#Service.changePriorityInTx) (test: backend/internal/domain/ticket/reopen_test.go#TestReopenWithNoPolicy_SLARestartedIsWrittenOnlyWhenARecordWasReplaced).

The sweep writes no audit entry. Policy create, edit and delete write none (Rule 9). The spec says so (spec: DESIGN.md, section "SLA Policies").

## Security notes

- A requester sees no SLA fact about their own ticket (Rule 52). Staff see the indicator and the breach state.
- The sweep reads the setting each tick and fails safe: a failed read skips the tick, so no stamp is written silently by mistake (Rule 38).
- A breach stamp is a fact about what happened, so no edit, reopen or re-match clears it (Rule 36).
- Alert text never carries ticket content. The typed alert field holds enums only (Rule 44).

## Tests that pin it

- `backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet`: only columns the statement set are announced.
- `backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness`: breach at exactly the target, at-risk at 80%, the 15-minute window.
- `backend/internal/domain/sla/crossing_test.go#TestCrossings_FreshnessAcrossAPause`: pause does not make a crossing stale.
- `backend/internal/domain/sla/record_race_test.go#TestRecordWrite_GivesUpAfterThreeAttempts`: the retry bound.
- `backend/internal/domain/ticket/priority_change_test.go#TestChangePriority_StaffChangeNeverRestartsAMetRecord`: staff changes keep the clock.
- `backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA`: a reopen restarts both clocks.
- `backend/internal/domain/ticket/sla_rematch_internal_test.go#TestPlanSLARematch`: the re-match outcomes.
- `backend/internal/server/handler_tickets_sla_test.go#TestTicketSLA_UserRoleNeverSeesSLA`: requester visibility.
- `backend/internal/server/handler_sla_test.go#TestDeleteSLAPolicy_InUse_Returns409`: the policy in-use refusal.
- `backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_AFailedSettingReadSkipsTheTick`: a failed alerts-setting read skips the tick.
- `backend/internal/database/migration_000067_sla_alerts_test.go#TestMigration067_UpgradedInstallStartsOff`: the upgrade default.

## Rebuild checklist

- [ ] C1 tables listed and linked: `sla_policies`, `sla_records`, `tickets` pause columns ([[data-sla]], [[data-tickets]]).
- [ ] C2 routes listed with operationId and who may call (table above).
- [ ] C3 MCP twins: none for policies; the list filter is in [[ticket-list-views-and-filters]].
- [ ] C4 settings and environment variables linked ([[settings-keys]], [[env-vars]]).
- [ ] C5 rules and edge cases numbered and cited (Rules 1-54, Edge cases 1-6).
- [ ] C6 events and audit actions listed (Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs: [[adr-0024-one-event-transactional-outbox]] for the one-event rule and the transaction.
- [ ] C10 open questions flagged below.
- [ ] C11 every fact a rebuilder needs is stated above.
- [ ] Feature-specific: timer state machine (diagram above); "reached exactly now = breached" (Rule 32, Edge case 2); the 80% rule (Rule 33); the freshness window (Rule 41).

## Open questions

> [!question] Rule 6: a tie within one tier is not broken by any rule in the query, and no constraint found in this pass prevents two equal policies.

> [!question] Rule 20: no test pins that record writes send no alert.

> [!question] Rule 45: the spec says a crossing stamped while alerts are off is "never announced later". The stamp makes that true; no test pins it.

> [!question] Rule 53: the key-scope behaviour of the policy routes is taken from the route group and was not checked further.
