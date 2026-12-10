---
title: "Package sla"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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

**Spec:** `DESIGN.md`, section "SLA Tracking (v1)" with its sub-sections "SLA Policies", "Policy Matching", "Timer Mechanics (pause / resume)", "Breach Evaluation" and "Breach and at-risk notifications". DESIGN.md wins on conflict. The feature chapter is [[sla-tracking]].

## Imports

- Allowed: `internal/domain/ticket` (the ticket, its priorities and `ticket.Atomic`), `internal/domain/audit` and `internal/domain/notification` (listed in [[layering-and-dependencies]] rule 13), `github.com/google/uuid`, and the standard library.
- Forbidden: the database and the server. The store is the `Store` interface; the transactional writes go through `ticket.Atomic`, which the service takes in `NewService`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Policy` | type | ID, name, an optional priority, an optional category, and the response and resolution targets in minutes. A nil priority or category applies to all of them. (src: backend/internal/domain/sla/sla.go#Policy) |
| `Record` | type | The SLA state of one ticket: the start time, the pause seconds at start, the first-response and resolution times, the breach stamps, the two at-risk stamps (`ResponseAtRiskAt`, `ResolutionAtRiskAt`), the two frozen elapsed readings at the moment each target was met (`ResponseElapsedAtMetSeconds`, `ResolutionElapsedAtMetSeconds`), and `SupersededAt`. (src: backend/internal/domain/sla/sla.go#Record) |
| `Elapsed`, `ElapsedFrom` | func | Elapsed time from creation, or from a start, less paused time and any open pending interval. (src: backend/internal/domain/sla/sla.go#Elapsed) (src: backend/internal/domain/sla/sla.go#ElapsedFrom) |
| `Record.Elapsed` | method | The record's own elapsed time, from `StartedAt` when set. (src: backend/internal/domain/sla/sla.go#Record.Elapsed) |
| `IsResponseBreached`, `IsResolutionBreached` | funcs | The breach decisions against a policy. (src: backend/internal/domain/sla/sla.go#IsResponseBreached) (src: backend/internal/domain/sla/sla.go#IsResolutionBreached) |
| `StatusFor`, `Status`, `TargetStatus`, `Color` | func and types | The status the indicator shows for a record at a time. (src: backend/internal/domain/sla/status.go#StatusFor) |
| `AlertFreshness` | const | 15 minutes. (src: backend/internal/domain/sla/crossing.go#AlertFreshness) |
| `Crossings`, `Crossed`, `Stamped`, `Announcement`, `Announce` | func and types | Which targets a ticket has crossed at a time, what is newly stamped, and what is announced. (src: backend/internal/domain/sla/crossing.go#Crossings) (src: backend/internal/domain/sla/crossing.go#Announce) |
| `EarlierRecord`, `EarlierView` | func and type | The earlier SLA record of a ticket, for display. (src: backend/internal/domain/sla/earlier.go#EarlierRecord) |
| `Service` | type | Holds the store and the atomic writer. (src: backend/internal/domain/sla/service.go#Service) |
| `NewService` | func | Builds the service. (src: backend/internal/domain/sla/service.go#NewService) |
| `Service.AttachPolicy`, `RecordFirstResponse`, `RecordResolved` | methods | Attach a policy to a ticket, and record the first response and the resolution. (src: backend/internal/domain/sla/service.go#Service.AttachPolicy) (src: backend/internal/domain/sla/service.go#Service.RecordFirstResponse) (src: backend/internal/domain/sla/service.go#Service.RecordResolved) |
| `Service.EvaluateBreaches`, `Service.SweepBreaches` | methods | Evaluate one ticket, and sweep the tickets a getter returns. (src: backend/internal/domain/sla/service.go#Service.EvaluateBreaches) (src: backend/internal/domain/sla/service.go#Service.SweepBreaches) |
| `Service.StatusesFor`, `Service.Earlier` | methods | Statuses for a list of tickets, and the earlier record. (src: backend/internal/domain/sla/service.go#Service.StatusesFor) |
| `Service.CreatePolicy`, `GetPolicy`, `UpdatePolicy`, `DeletePolicy`, `ListPolicies` | methods | Policy management. (src: backend/internal/domain/sla/service.go#Service.CreatePolicy) |
| `ErrValidation` | var | A policy or request failed validation. (src: backend/internal/domain/sla/service.go#ErrValidation) |
| `ErrNoRecord`, `ErrPolicyInUse`, `ErrUnknownCategory`, `ErrRecordSuperseded`, `ErrNotFound` | vars | Store-level refusals. `ErrRecordSuperseded` is `ticket.ErrSLARecordSuperseded`. (src: backend/internal/domain/sla/store.go#ErrPolicyInUse) (src: backend/internal/domain/sla/store.go#ErrRecordSuperseded) |
| `Store` | interface | Persistence of policies and records. (src: backend/internal/domain/sla/store.go#Store) |

## Who calls it

- `cmd/server/sla_wiring.go` and `cmd/server/main.go` construct the service and start a one-minute ticker (`slaSweepInterval`). The ticker is always started and is never gated on `SLA_ENABLED`; each tick runs the sweep only when the `sla_enabled` setting reads true at that moment (`runSLASweepTick`), and whether a sweep announces is decided by `sla_alerts_enabled`. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/cmd/server/main.go#run)
- `internal/server` reads statuses through `StatusesFor` and the policy handlers call the policy methods (handler bodies not read for this note).
- The ticket package's SLA hooks are described in [[pkg-ticket]]; they were not traced in this note.
- `internal/database/slastore` implements `Store`; see [[pkg-database-stores]].

## Rules

1. `Elapsed(t, at)` is `ElapsedFrom(t.CreatedAt, 0, t, at)`. (src: backend/internal/domain/sla/sla.go#Elapsed)
2. `ElapsedFrom` is `at - start`, less the ticket's paused seconds counted from `pausedBase`, and less the open pending interval when `PendingSince` is set and `at` is after it. (src: backend/internal/domain/sla/sla.go#ElapsedFrom)
3. `Record.Elapsed` starts from `StartedAt` when the record has one, and otherwise from the ticket's creation, and passes the record's `PausedSecondsAtStart` as the base. (src: backend/internal/domain/sla/sla.go#Record.Elapsed)
4. `IsResponseBreached` is false when a first response is recorded. Otherwise it is true when the elapsed time is at or past the response target in minutes. The comment says exactly reaching the target counts. (src: backend/internal/domain/sla/sla.go#IsResponseBreached)
5. `IsResolutionBreached` compares against the resolution target, and a resolved record is still judged. While the record is unresolved it is true when the elapsed time is at or past the target. Once `ResolvedAt` is set it is true when the elapsed reading frozen at resolution (`ResolutionElapsedAtMetSeconds`) is at or past the target; when that reading is nil (an older record) it recomputes the elapsed time as of `ResolvedAt`. A late resolution stays a breach. (src: backend/internal/domain/sla/sla.go#IsResolutionBreached)
6. The doc comment on `Elapsed` says the same arithmetic is mirrored in SQL in `ListSLABreachCandidates` and `ListTicketsFiltered`, and that all three change together. (src: backend/internal/domain/sla/sla.go#Elapsed)

> [!question] Rule 6 is a comment. The equality of the Go and SQL forms is pinned, according to the comment, by `TestListFiltered_SLAAgreesWithStatusFor`. That test was not read for this note.

7. `AlertFreshness` is 15 minutes. A crossing is announced only when it is fresh: at most 15 minutes past its own threshold, which is the target for a breach and 80% of the target for at risk. A crossing found later is stamped and not announced. The events are `sla.at_risk` and `sla.breached` (src: backend/internal/domain/sla/crossing.go#AlertFreshness) (src: backend/internal/domain/sla/crossing.go#Event). A record write is tried up to three times (`recordAttempts`) when it races a re-match (src: backend/internal/domain/sla/service.go#recordAttempts).
8. The policy's priority and category are optional; nil means every priority or every category. (src: backend/internal/domain/sla/sla.go#Policy)
9. `ErrPolicyInUse` is the refusal the store returns when a policy that has records is deleted. (src: backend/internal/domain/sla/store.go#ErrPolicyInUse)

## Edge cases

1. A record with no `StartedAt`: it reads exactly as the package-level `Elapsed`. (src: backend/internal/domain/sla/sla.go#Record.Elapsed)
2. A pending interval that is still open: the reading stays at its pre-pending value, because the open interval cancels the base. (src: backend/internal/domain/sla/sla.go#ElapsedFrom) — the comment states it; no test checked by name.

> [!question] No test pins this. The comment on `ElapsedFrom` describes the open-pending case; the tests were not read for it.

3. A response recorded: `IsResponseBreached` is false, whatever the elapsed time. (src: backend/internal/domain/sla/sla.go#IsResponseBreached)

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

The SLA policy and status routes are in the admin and ticket routers; their paths were not read for this note. See [[sla-tracking]] and [[data-sla]].

### MCP tools

Not applicable here.

### UI

Not applicable here; see [[sla-tracking]].

## Configuration

- `SLA_ENABLED` (environment): when true at start, `cmd/server` stores `sla_enabled` as true (see [[pkg-config]]). (src: backend/cmd/server/main.go#run)
- `sla_enabled` and `sla_alerts_enabled` (settings): read through the admin service. See [[settings-keys]].

## Events and audit

`Announce` builds an `Announcement` value from the newly stamped targets. How the sweep sends it to notification was not traced in this note. Policy changes are written through the store; the audit action names are in [[data-audit]].

## Security notes

- The package does not check who calls a policy method; the server applies the capability rules (see [[capability-table]]).

## Tests that pin it

The package has 72 test functions across `sla_test.go`, `crossing_test.go`, `status_test.go`, `earlier_test.go`, `sweep_alerts_test.go`, `record_race_test.go` and `service_test.go`. Named here, not read individually:

- `backend/internal/domain/sla/sla_test.go` (the arithmetic and breach tests).
- `backend/internal/domain/sla/status_test.go` (the indicator).
- `backend/internal/domain/sla/crossing_test.go` (the crossings).
- `backend/internal/domain/sla/record_race_test.go` (the record race).

Database-backed SLA tests live in `backend/internal/database/database_test.go` (for example `TestSLAStore_DeletePolicy_RefusesPolicyWithRecords`, named only).

## Rebuild checklist

- [ ] C1 the SLA tables are in [[data-sla]] (not re-listed)
- [ ] C2 routes: see [[sla-tracking]]
- [ ] C3 n/a: MCP twins not read for this note
- [ ] C4 `SLA_ENABLED`, `sla_enabled`, `sla_alerts_enabled` linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 announcements and audit actions named in [[data-audit]] and [[events-and-outbox]]
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named (most by name)
- [ ] C9 n/a: no ADR governs SLA
- [ ] C10 open questions flagged
- [ ] C11 the elapsed-time arithmetic and the breach comparisons are stated here
- [ ] A rebuild gets the same elapsed time for a given ticket and time, the same at-or-past breach rule, and the same 15-minute freshness.

## Open questions

> [!question] Rule 6: the Go, SQL and tests that keep the elapsed time equal were not all read. The three copies are the subject of a drift risk that the reviewer should check.
