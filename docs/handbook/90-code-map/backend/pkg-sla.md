---
title: "Package sla"
type: package
area: code-map
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/sla/**
design_sections:
  - SLA Tracking (v1)
  - SLA Policies
  - Timer Mechanics (pause / resume)
  - Breach Evaluation
migrations: []
openapi_tags: []
aliases: [sla package, SLA timers]
---
# Package sla

`backend/internal/domain/sla`

## Responsibility

The package owns SLA tracking: the policies that set response and resolution targets, the per-ticket record that starts the clock and stops it, the arithmetic of elapsed time with pauses, the breach and at-risk decisions, and the sweep that stamps crossings and announces them. It works on `ticket.Ticket` values and writes through the `Store` interface and `ticket.Atomic`. It does not own the SLA tables (see [[data-sla]]) and does not send mail; alerts go through the notification layer.

**Spec:** `DESIGN.md`, section "SLA Tracking (v1)" with its sub-sections "SLA Policies", "Policy Matching", "Timer Mechanics (pause / resume)", "Breach Evaluation" and "Breach and at-risk notifications". DESIGN.md wins on conflict. The feature chapter is [[sla-tracking]]. (spec: DESIGN.md, section "SLA Tracking (v1)")

## Imports

- Allowed: `internal/domain/ticket` (the ticket, its priorities, `ticket.Atomic`, `ticket.Store`, `ticket.SLAStampRequest`, `ticket.SystemEvent` and `ticket.ErrSLARecordSuperseded`), `internal/domain/audit` and `internal/domain/notification` (both only in `sweep.go`; listed in [[layering-and-dependencies]] rule 13), `github.com/google/uuid`, and the standard library.
- Forbidden: the database and the server. The store is the `Store` interface; the transactional writes go through `ticket.Atomic`, which the service takes in `NewService`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Policy` | type | ID, name, an optional priority, an optional category, and the response and resolution targets in minutes. A nil priority or category applies to all of them. (src: backend/internal/domain/sla/sla.go#Policy) |
| `Record` | type | The SLA state of one ticket: the start time, the pause seconds at start, the first-response and resolution times, the breach stamps, the two at-risk stamps (`ResponseAtRiskAt`, `ResolutionAtRiskAt`, never serialised), the two frozen elapsed readings at the moment each target was met (`ResponseElapsedAtMetSeconds`, `ResolutionElapsedAtMetSeconds`), and `SupersededAt`. (src: backend/internal/domain/sla/sla.go#Record) |
| `ElapsedFrom` | func | Elapsed time as of a moment: `at - start`, less the ticket's pause total counted from a base, less the open pending interval when the ticket is Pending and `at` is after its start. The ticket's own clock is `ElapsedFrom(t.CreatedAt, 0, t, at)`. (src: backend/internal/domain/sla/sla.go#ElapsedFrom) |
| `Record.Elapsed` | method | The record's own elapsed time, from `StartedAt` when set (else the ticket's creation) and the record's `PausedSecondsAtStart`. (src: backend/internal/domain/sla/sla.go#Record.Elapsed) |
| `IsResponseBreached`, `IsResolutionBreached` | funcs | The breach decisions against a policy. (src: backend/internal/domain/sla/sla.go#IsResponseBreached) (src: backend/internal/domain/sla/sla.go#IsResolutionBreached) |
| `StatusFor`, `Status`, `TargetStatus`, `Color` | func and types | The live status the indicator shows for a record at a time. `Color` is `green`, `amber` or `red`. (src: backend/internal/domain/sla/status.go#StatusFor) (src: backend/internal/domain/sla/status.go#TargetStatus) |
| `AlertFreshness` | const | 15 minutes. (src: backend/internal/domain/sla/crossing.go#AlertFreshness) |
| `Target`, `Event`, `Crossing`, `Crossed`, `Stamped`, `Announcement` | types | `Target` is `response` or `resolution`; `Event` is `sla.breached` or `sla.at_risk`; `Crossing` is one threshold (`Due`, `Fresh`); `Crossed` holds the breach and at-risk crossings of both targets, index 0 response and 1 resolution; `Stamped` says which stamp columns one statement newly set; `Announcement` is what one pass raises for one ticket (`Event`, `Targets`, `AtRiskTargets`, `Stale`). (src: backend/internal/domain/sla/crossing.go#Crossed) (src: backend/internal/domain/sla/crossing.go#Announcement) |
| `Crossings`, `Announce` | func | Which thresholds a record has reached at a time, and the one event a pass raises for a ticket. (src: backend/internal/domain/sla/crossing.go#Crossings) (src: backend/internal/domain/sla/crossing.go#Announce) |
| `EarlierRecord`, `EarlierView`, `EarlierOutcome` | func and types | The earlier SLA record of a ticket whose clock restarted, for display; outcome `met` or `breached`. (src: backend/internal/domain/sla/earlier.go#EarlierRecord) |
| `Service` | type | Holds the store and the `ticket.Atomic` writer. (src: backend/internal/domain/sla/service.go#Service) |
| `NewService` | func | Builds the service. `atomic` may be nil for a service that never sweeps; `SweepBreaches` then refuses to stamp. (src: backend/internal/domain/sla/service.go#NewService) |
| `Service.AttachPolicy`, `RecordFirstResponse`, `RecordResolved` | methods | Attach the best matching policy to a new ticket, and record the first response and the resolution. (src: backend/internal/domain/sla/service.go#Service.AttachPolicy) (src: backend/internal/domain/sla/service.go#Service.RecordFirstResponse) (src: backend/internal/domain/sla/service.go#Service.RecordResolved) |
| `Service.SweepBreaches`, `SweepResult`, `TicketGetter` | method, type, interface | Sweep the candidates the store lists, one transaction per ticket; the counts of what the pass did; and what the sweep needs from the ticket layer (the full row by id). (src: backend/internal/domain/sla/service.go#Service.SweepBreaches) (src: backend/internal/domain/sla/service.go#SweepResult) |
| `Service.StatusesFor`, `Service.Earlier` | methods | Statuses for a page of tickets, and the earlier record of one ticket. (src: backend/internal/domain/sla/service.go#Service.StatusesFor) (src: backend/internal/domain/sla/service.go#Service.Earlier) |
| `Service.CreatePolicy`, `GetPolicy`, `UpdatePolicy`, `DeletePolicy`, `ListPolicies` | methods | Policy management. (src: backend/internal/domain/sla/service.go#Service.CreatePolicy) |
| `ErrValidation` | var | A policy failed validation, so the handler can answer 400 and not 500. (src: backend/internal/domain/sla/service.go#ErrValidation) |
| `ErrNoRecord`, `ErrPolicyInUse`, `ErrUnknownCategory`, `ErrRecordSuperseded`, `ErrNotFound` | vars | Store-level refusals. `ErrRecordSuperseded` is `ticket.ErrSLARecordSuperseded`, so the sweep, which stamps through a `ticket.Store`, and the record writes treat a lost race alike. (src: backend/internal/domain/sla/store.go#ErrPolicyInUse) (src: backend/internal/domain/sla/store.go#ErrRecordSuperseded) |
| `Store` | interface | Persistence of policies and records. The writes are addressed by record id (`SetFirstResponse`, `SetResolved`, `SetResolvedAndFirstResponse`, `StampBreaches`), and `UpdateRecord` is deprecated and unused. (src: backend/internal/domain/sla/store.go#Store) |

`EvaluateBreaches` and the package-level `Elapsed` no longer exist: #738 removed them after the sweep stopped calling them, and `Record.Elapsed` and `ElapsedFrom` carry the arithmetic.

## Who calls it

- `cmd/server/sla_wiring.go` and `cmd/server/main.go` construct the service and start a one-minute ticker (`slaSweepInterval`). The ticker is always started and is never gated on `SLA_ENABLED`; each tick runs the sweep only when the `sla_enabled` setting reads true at that moment (`runSLASweepTick`), a failed read skips the tick, and whether a sweep announces is decided by `sla_alerts_enabled` (`sweepSLA`; a failed read of that skips the tick too). (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/cmd/server/sla_wiring.go#sweepSLA)
- `gatedSLA` in `sla_wiring.go` gates only `AttachPolicy` on the live `sla_enabled` setting; the record writes (`RecordFirstResponse`, `RecordResolved`) are never gated, so a ticket that already has a record gets its facts recorded truthfully while the feature is off. (src: backend/cmd/server/sla_wiring.go#gatedSLA) (spec: DESIGN.md, section "Breach Evaluation")
- `internal/server` reads statuses through `StatusesFor` (`ticket_view.go`) and `Earlier`, and `handler_sla.go` calls the policy methods; `respond.go` maps `ErrValidation`, `ErrPolicyInUse` and the other store refusals to HTTP answers.
- `internal/mcp/untrusted.go` imports the package for the status shape.
- The ticket package's SLA hooks (`ticket.SLAService`) are described in [[pkg-ticket]].
- `internal/database/slastore` implements `Store`; see [[pkg-database-stores]].

## Rules

1. `ElapsedFrom(start, pausedBase, t, at)` is `at - start - (t.SLAPausedSeconds - pausedBase)` seconds, less `at - t.PendingSince` when the ticket is Pending and `at` is after that instant. An open interval that began after `at` is clipped away. (src: backend/internal/domain/sla/sla.go#ElapsedFrom) (test: backend/internal/domain/sla/sla_test.go#TestElapsed) (test: backend/internal/domain/sla/sla_test.go#TestElapsedFrom) (spec: DESIGN.md, section "Timer Mechanics (pause / resume)")
2. `Record.Elapsed` starts from `StartedAt` when the record has one, and otherwise from the ticket's creation, and passes the record's `PausedSecondsAtStart` as the base. A record with no `StartedAt` reads the same as one that starts at creation. (src: backend/internal/domain/sla/sla.go#Record.Elapsed) (test: backend/internal/domain/sla/sla_test.go#TestRecord_Elapsed)
3. A restarted record (a reopen) measures from its own start and pause base: the pause time before the restart does not count toward it. (src: backend/internal/domain/sla/sla.go#Record.Elapsed) (test: backend/internal/domain/sla/sla_test.go#TestIsBreached_RestartedRecordMeasuresFromItsOwnStart) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_RestartedRecordCountsFromItsOwnStart)
4. `IsResponseBreached` is false when a first response is recorded. Otherwise it is true when the record's elapsed time is at or past the response target in minutes; reaching it exactly counts. (src: backend/internal/domain/sla/sla.go#IsResponseBreached) (test: backend/internal/domain/sla/sla_test.go#TestIsResponseBreached) (spec: DESIGN.md, section "Breach Evaluation")
5. `IsResolutionBreached` compares against the resolution target, and a resolved record is still judged. While the record is unresolved it is true when the elapsed time is at or past the target. Once `ResolvedAt` is set it is true when the elapsed reading frozen at resolution (`ResolutionElapsedAtMetSeconds`) is at or past the target; when that reading is nil (an older record) it recomputes the elapsed time as of `ResolvedAt`. A late resolution stays a breach. (src: backend/internal/domain/sla/sla.go#IsResolutionBreached) (test: backend/internal/domain/sla/sla_test.go#TestIsResolutionBreached) (test: backend/internal/domain/sla/service_test.go#TestIsResolutionBreached_UsesTheResolutionTime)
6. The doc comment on `ElapsedFrom` says the same arithmetic is mirrored in SQL in `ListSLABreachCandidates` (which must stay at or above the Go reading, so it is a superset) and in `ListTicketsFiltered` (which must be equal, because it decides which tickets show red or amber), and that all three change together. A database test holds the second equal to `StatusFor`. (src: backend/internal/domain/sla/sla.go#ElapsedFrom) (test: backend/internal/database/ticketstore_search_test.go#TestListFiltered_SLAAgreesWithStatusFor) (DB test)
7. The 80% line is one function, `atRisk`: `elapsed*5 >= target*4`, in integer arithmetic with no floating point. The indicator's amber and the sweep's at-risk crossing both read it. Red is at or past 100%, amber at or past 80%, otherwise green. (src: backend/internal/domain/sla/status.go#atRisk) (src: backend/internal/domain/sla/status.go#colorFor) (test: backend/internal/domain/sla/status_test.go#TestColorFor_OddTargetBoundary) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_ResponseColorBoundaries)
8. `StatusFor` never reads the breach stamps or the at-risk stamps: the colour is a live read of elapsed-toward-target, so the indicator does not lag the sweep. (src: backend/internal/domain/sla/status.go#StatusFor) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_IgnoresBreachStamps) (test: backend/internal/domain/sla/crossing_test.go#TestStatusFor_IgnoresAtRiskStamps)
9. A target that is met reads its frozen elapsed number, and stops moving; a late response stays red and an on-time one stays green. A record whose frozen number is nil falls back to a live recompute as of the met time. `ElapsedMin` is the floor of the elapsed minutes and `RemainingMin` is the target less that, negative when over. (src: backend/internal/domain/sla/status.go#targetStatus) (test: backend/internal/domain/sla/status_test.go#TestStatusFor_MetTargetsFreezeAtTheirOwnInstant) (test: backend/internal/domain/sla/status_test.go#TestTargetStatus_UsesFrozenElapsedSeconds_IgnoringTicketChanges) (test: backend/internal/domain/sla/status_test.go#TestTargetStatus_FallsBackToLiveRecomputeWhenFrozenSecondsIsNil)
10. `Crossings` reads the record's own clock. A target that is met never crosses, and neither does one whose breach stamp is set, so a policy loosened in place cannot turn a breached target into an at-risk crossing. At risk is never reported at or past 100%, so a breach and an at-risk crossing of one target are never both due. (src: backend/internal/domain/sla/crossing.go#Crossings) (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_MetTargetNeverCrosses) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BreachStampedTargetNeverCrossesAgain) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
11. A crossing is fresh when it is due and within `AlertFreshness` (15 minutes) of its own threshold, which is the target for a breach and 80% of the target for at risk. The at-risk test multiplies by five so the 80% line stays exact. (src: backend/internal/domain/sla/crossing.go#AlertFreshness) (src: backend/internal/domain/sla/crossing.go#crossingsOf) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness) (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_FreshnessAcrossAPause)
12. `Announce` raises one event for a ticket. Only a crossing that the stamp statement newly set and that is fresh is announced; every other newly stamped crossing counts toward `Stale`. A breach outranks an at-risk crossing, and an at-risk crossing of the other target rides along as `AtRiskTargets` on the breach. (src: backend/internal/domain/sla/crossing.go#Announce) (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce) (spec: DESIGN.md, section "Breach and at-risk notifications")
13. A ticket's sweep reads its record and policy, decides the crossings from `Crossings`, and, when any is due, opens one `ticket.Atomic` transaction: `StampSLACrossings` sets only columns that are still NULL, and the event is raised only for what the statement newly set. When another writer set every column first, nothing is raised. When the record was superseded by a re-match, nothing is stamped and nothing is raised, and the next pass reads the new record. A sweep with `announce` false (`sla_alerts_enabled` off) still stamps and raises nothing. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_OneTransactionStampsAndRaisesOnePerTicket) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AnnouncesOnlyWhatTheStatementSet) (test: backend/internal/domain/sla/record_race_test.go#TestSweepBreaches_ARecordSupersededBeforeTheStampIsSkipped)
14. A sweep with nothing due opens no transaction, a ticket with no record is skipped, and a service built with no transaction runner refuses to stamp. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_NoTransactionWhenNothingIsDue) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_ATicketWithNoRecordIsSkipped) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_WithoutATransactionRunnerItRefusesToStamp)
15. The event carries, in `Payload`, `targets` (the targets that breached, or reached 80% for `sla.at_risk`, in the order response then resolution), `policy_id` and `record_id`, plus `at_risk_targets` on a breach when another target went at risk in the same pass. It has no actor. The typed `SLAAlert` on the event carries the same enums for mail. The event names are the notification package's names. (src: backend/internal/domain/sla/sweep.go#slaEvent) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestEventNamesAreTheNotificationNames) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_OneTransactionStampsAndRaisesOnePerTicket)
16. `SweepBreaches` lists the candidates once, reloads each ticket in full (so the pause fields reach the decision), and sweeps it. A failure on one ticket is collected and the pass goes on, returning the errors joined with the counts of what succeeded. The pass stops early only when the context is done, between candidates. (src: backend/internal/domain/sla/service.go#Service.SweepBreaches) (test: backend/internal/domain/sla/service_test.go#TestSweepBreaches) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AFailedTransactionRaisesNothingAndTheOthersGoOn)
17. `AttachPolicy` asks the store for the best matching policy (priority and category, then priority, then category, then the catch-all) and writes a record with no start, so the clock starts at ticket creation. A ticket no policy matches gets no record and no error. (src: backend/internal/domain/sla/service.go#Service.AttachPolicy) (test: backend/internal/domain/sla/service_test.go#TestSLAService_AttachPolicy_WithPolicy) (test: backend/internal/domain/sla/service_test.go#TestSLAService_AttachPolicy_NoPolicy) (spec: DESIGN.md, section "Policy Matching")
18. `RecordFirstResponse` and `RecordResolved` write to the record they read, by id, with the elapsed seconds frozen as of the moment and the policy's target. A missing record is a no-op, not an error. A record that already holds the fact is a no-op without a policy read. A moment before the record's `StartedAt` (a response from before a reopen restarted the clock) is dropped, and a moment equal to it counts. If a re-match supersedes the record between the read and the write, the call reads the current record and tries again, up to three attempts, then returns `ErrRecordSuperseded`. (src: backend/internal/domain/sla/service.go#Service.recordOnCurrentRecord) (src: backend/internal/domain/sla/service.go#recordAttempts) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_RetriesOnTheRecordThatReplacedIt) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_GivesUpAfterThreeAttempts) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_AReadingFromBeforeTheRecordStartedIsNeverWritten) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_AReadingAtTheRecordStartCounts) (test: backend/internal/domain/sla/record_race_test.go#TestRecordWrite_ARecordRemovedMeanwhileIsNotAnError)
19. `RecordResolved` makes one store call, `SetResolvedAndFirstResponse`, which records the resolution and, when no first response exists, backfills the first response at the same instant, each with its own breach decision, in one statement. A resolution counts as the first response. (src: backend/internal/domain/sla/service.go#Service.RecordResolved) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_FoldsIntoOneStoreCall) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_NoPriorReplyDoesNotShowFalseResponseBreach) (spec: DESIGN.md, section "SLA Policies")
20. A late first response or resolution is stamped as breached at the moment it is recorded, in the same statement, and a target met at exactly its length is recorded as breached. These writes announce nothing; only the sweep raises events. (src: backend/internal/domain/sla/store.go#Store) (test: backend/internal/domain/sla/service_test.go#TestRecordFirstResponseAndResolved_ExactlyAtTargetStamps) (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_LateResolutionEntirelyBetweenSweepTicksStillStamped) (spec: DESIGN.md, section "Breach Evaluation")
21. `StatusesFor` costs two store calls however many tickets it is given (one for the records of the page, one for the policy table), returns an empty map for no tickets, and leaves a ticket with no record or no policy out of the map. (src: backend/internal/domain/sla/service.go#Service.StatusesFor) (test: backend/internal/domain/sla/service_test.go#TestSLAService_StatusesFor)
22. `Service.Earlier` reads one ticket's whole record history and returns the earlier record only when the clock restarted. A restart writes its own `started_at`; a re-match copies the old record's, so the clock start, not the stamps, tells them apart. The outcome is `breached` when a breach stamp is set, `met` when a response or resolution is, and nothing when neither is. (src: backend/internal/domain/sla/earlier.go#EarlierRecord) (test: backend/internal/domain/sla/earlier_test.go#TestEarlierRecord)
23. A policy needs a name that is not empty and holds no NUL byte, a valid priority when one is given, and response and resolution targets above zero and at most `math.MaxInt32` minutes, because the store narrows them to 32 bits and a larger value would silently truncate into a target nobody meant. A failure is `ErrValidation`; a store failure is not. (src: backend/internal/domain/sla/service.go#validatePolicy) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_NameAndTargets) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyPriorityValidation) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyValidation_AcceptsInt32Boundary) (test: backend/internal/domain/sla/nul_text_test.go#TestSLAService_PolicyNameWithANULIsErrValidation) (test: backend/internal/domain/sla/service_test.go#TestSLAService_PolicyStoreFailure_IsNotReportedAsValidation)
24. The policy's priority and category are optional; nil means every priority or every category. (src: backend/internal/domain/sla/sla.go#Policy) (test: backend/internal/domain/sla/sla_test.go#TestPolicy_JSONOmitsAnyPriorityAndCategory)
25. `ErrPolicyInUse` is the refusal the store returns when a policy that has records, current or superseded, is deleted, because `sla_records.policy_id` is `ON DELETE RESTRICT`. `ErrPolicyExists` is the service's refusal of a second policy for one priority and category. `ErrUnknownCategory` is the store's answer to a policy whose category does not exist. (src: backend/internal/domain/sla/store.go#ErrPolicyInUse) (src: backend/internal/domain/sla/store.go#ErrUnknownCategory) (test: backend/internal/database/slastore/policy_in_use_test.go#TestDeletePolicy_RecordReferencingIt_TriggersRealForeignKeyViolation) (test: backend/internal/database/slastore/unknown_category_test.go#TestCreatePolicy_UnknownCategory_ReturnsErrUnknownCategory) (DB tests)

## Edge cases

1. A record with no `StartedAt`: it reads exactly as a record that starts at the ticket's creation. (test: backend/internal/domain/sla/sla_test.go#TestRecord_Elapsed)
2. A pending interval that is still open while the record's clock started inside it: the reading stays at zero, because the open interval taken from its own start cancels the pause base. (test: backend/internal/domain/sla/sla_test.go#TestElapsedFrom)
3. A response recorded: `IsResponseBreached` is false, whatever the elapsed time. (test: backend/internal/domain/sla/sla_test.go#TestIsResponseBreached)
4. A target frozen at its met instant keeps its colour after the ticket pauses again: later pause time is not subtracted from a reading that is final. (test: backend/internal/domain/sla/service_test.go#TestFrozenResponseElapsed_SurvivesLaterPendingCycles)
5. A ticket closed without ever resolving freezes its status instead of growing live. (test: backend/internal/domain/sla/service_test.go#TestRecordResolved_ClosedWithoutResolvingFreezesStatusInsteadOfGrowingLive)
6. A target that jumps past both thresholds between ticks gets one alert, the breach, and the at-risk column is not stamped. (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness)
7. A stale crossing (older than 15 minutes past its threshold, after a long outage or a tightened policy) is stamped and counted in `Stale`, and nothing is announced. (test: backend/internal/domain/sla/crossing_test.go#TestAnnounce)
8. A sweep that finds a target exactly at its length stamps once. (test: backend/internal/domain/sla/service_test.go#TestSweepBreaches_ExactlyAtTargetStampsOnce)

## Flows

```mermaid
stateDiagram-v2
    [*] --> Running: AttachPolicy (record started)
    Running --> Paused: ticket Pending (PendingSince set)
    Paused --> Running: leaves Pending (paused seconds added)
    Running --> Responded: RecordFirstResponse
    Running --> Resolved: RecordResolved
    Responded --> Resolved: RecordResolved
    Resolved --> [*]
```

Simplified lifecycle of one record. Pause and resume are driven by the ticket's Pending state; the transitions named are those in the service methods. (src: backend/internal/domain/sla/service.go#Service.RecordFirstResponse) (src: backend/internal/domain/sla/sla.go#ElapsedFrom)

## Interfaces

### REST

The SLA policy and status routes are in the admin and ticket routers (`handler_sla.go`, `ticket_view.go`). See [[sla-tracking]] and [[data-sla]].

### MCP tools

Not applicable here.

### UI

Not applicable here; see [[sla-tracking]].

## Configuration

- `SLA_ENABLED` (environment): when true at start, `cmd/server` stores `sla_enabled` as true at every start; it never stores false (see [[pkg-config]]). (src: backend/cmd/server/main.go#run)
- `sla_enabled` and `sla_alerts_enabled` (settings): read live through the admin service; `SLAEnabled` and `SLAAlertsEnabled` return the read error, and the sweep skips a tick on a failed read. See [[settings-keys]]. (src: backend/internal/domain/admin/service.go#Service.SLAEnabled) (src: backend/internal/domain/admin/service.go#Service.SLAAlertsEnabled)

## Events and audit

The sweep raises `sla.breached` and `sla.at_risk` through `ticket.Atomic`, so the stamps and the outbox rows commit together or not at all. Both are webhook events and neither is opt-in; the staff mail switch for them is the `sla` switch (see [[pkg-notification]]). Policy changes are written through the store; the audit action names are in [[data-audit]]. (src: backend/internal/domain/sla/sweep.go#slaEvent)

## Security notes

- The package does not check who calls a policy method; the server applies the capability rules (see [[capability-table]]).
- A policy name with a NUL byte and a target above `math.MaxInt32` minutes are refused before the store, so neither reaches the driver. (src: backend/internal/domain/sla/service.go#validatePolicy)

## Tests that pin it

The package has 68 test functions across `sla_test.go`, `crossing_test.go`, `status_test.go`, `earlier_test.go`, `sweep_alerts_test.go`, `record_race_test.go`, `nul_text_test.go`, `policy_exists_test.go` and `service_test.go` (counted from the code, not copied). The ones the rules above cite are named in them. Database-backed SLA tests live in `backend/internal/database/slastore/` (`policy_in_use_test.go`, `unknown_category_test.go`, `slastore_test.go`) and `backend/internal/database/ticketstore_search_test.go` (`TestListFiltered_SLAAgreesWithStatusFor`).

## Rebuild checklist

- [ ] C1 the SLA tables are in [[data-sla]] (not re-listed)
- [ ] C2 routes: see [[sla-tracking]]
- [ ] C3 n/a: MCP twins not read for this note
- [ ] C4 `SLA_ENABLED`, `sla_enabled`, `sla_alerts_enabled` linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 announcements and audit actions named in [[data-audit]] and [[events-and-outbox]]
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named
- [ ] C9 n/a: no ADR governs SLA
- [ ] C10 open questions flagged
- [ ] C11 the elapsed-time arithmetic, the breach comparisons, the 80% line and the 15-minute freshness are stated here
- [ ] A rebuild gets the same elapsed time for a given ticket and time, the same at-or-past breach rule, and the same 15-minute freshness.

## Open questions

Rule 6: the SQL copy in `ListSLABreachCandidates` is a prefilter that must stay a superset of the Go decision. The test that holds `ListTicketsFiltered` equal to `StatusFor` is named, but no test in this package or the database tests named here pins the superset property of `ListSLABreachCandidates` directly.
`Store.UpdateRecord` is deprecated and nothing calls it. The "No breaking changes" rule says to deprecate before removal, so it stays. (src: backend/internal/domain/sla/store.go#Store) (doc: .claude/CLAUDE.md, section "No breaking changes")
