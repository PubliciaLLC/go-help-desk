---
title: Background jobs
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/auditretention.go
  - backend/cmd/server/sla_wiring.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/updatecheck/updatecheck.go
  - backend/internal/database/replyindex/replyindex.go
design_sections:
  - Ticket Lifecycle
  - Breach Evaluation
  - Admin-Wide Audit View
  - Data and cleanup
  - "Update check (opt-in, #170)"
  - Rate limits (#621)
  - Ticket Search
  - Notifications (v1)
migrations: []
openapi_tags: []
aliases: [schedulers, sweeps, goroutines, workers]
---
# Background jobs

This note lists every goroutine the server starts outside a request: what it does, how
often, what stops it, and why running it in several replicas at once is safe. It is for
backend engineers and operators who need to know what the process does when nobody is
asking it anything.

**Spec:** `DESIGN.md`, sections "Ticket Lifecycle" (auto-close scheduling), "Breach
Evaluation", "Admin-Wide Audit View" (retention), "Data and cleanup" (MCP connections),
"Update check (opt-in, #170)", "Rate limits (#621)", "Ticket Search" and "Notifications (v1)".
This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on
conflict.

## Scope

In: the scheduler goroutines started by `run` in `backend/cmd/server/main.go`, their
intervals, the settings they read per tick, their cross-replica safety, the scheduler
context and shutdown. Also the two request-scoped goroutines that outlive their request.

Out: what each job decides in detail: auto-close in [[ticket-lifecycle]], SLA crossings in
[[sla-tracking]], the outbox in [[events-and-outbox]], audit retention in [[audit]], the
update check in [[update-check]], reply search in [[ticket-search]], MCP connections in
[[mcp-connections]]. Process start order is in [[runtime-and-processes]].

## Concepts

- **Scheduler context** (`sweepCtx`): the context every job runs under. It is the process's
  signal context, made cancellable and stamped with audit provenance `via = system`, so an
  audit entry a job writes says the system did it. See [[glossary#Provenance]].
- **Tick**: one pass of a job's loop, driven by a `time.Ticker`. A ticker's first tick
  comes one interval after start, not at start.
- **Live setting**: a settings key read on every tick, so an administrator's change takes
  effect without a restart.

## Data

| Table | Job that writes it | Data note |
|---|---|---|
| `notification_outbox` | outbox worker (claim, delete, retry, fail, cleanup) | [[data-notifications]] |
| `tickets`, `ticket_status_history`, `audit_log` | auto-close | [[data-tickets]], [[data-audit]] |
| `sla_records` | SLA sweep (breach and at-risk stamps) | [[data-sla]] |
| `sessions` | hourly housekeeping (expired rows) | [[data-identity-and-sessions]] |
| `guest_access_tokens` | hourly housekeeping (expired rows) | [[data-instance-and-misc]] |
| `rate_limit_counters` | rate-limit sweep | [[data-instance-and-misc]] |
| `oauth_authorization_requests`, `oauth_tokens`, `oauth_grants`, `oauth_public_clients` | connection cleanup | [[data-mcp-connections]] |
| `audit_log` | audit retention (only when a window is set) | [[data-audit]] |
| `ticket_replies` | reply-search preparer (`body_tsv` and two indexes) | [[data-tickets]] |
| `settings` | update check (`update_check_result`) | [[data-instance-and-misc]] |

## The jobs

| # | Job | Started by | First run | Interval | Live settings read | Stops when |
|---|---|---|---|---|---|---|
| 1 | Outbox worker | `outboxWorker.Run` | at once | poll 5 s, or a wake; failed-row cleanup hourly | none | context done |
| 2 | Update check | `updatecheck.Checker.Run` | at once | hourly tick; a request at most every 7 days | `update_check_enabled` | context done |
| 3 | Reply-search preparer | `replyindex.Preparer.Run` | at once | retry 30 s, doubling to 10 min after a failure | none | reply search is ready, or context done |
| 4 | Hourly housekeeping: SAML metadata refresh, expired guest tokens, expired sessions | anonymous goroutine in `run` | 1 hour | 1 hour | SAML settings | context done |
| 5 | SLA sweep | anonymous goroutine in `run` | 1 minute | 1 minute | `sla_enabled`, `sla_alerts_enabled` | context done |
| 6 | Auto-close | anonymous goroutine in `run` | 5 minutes | 5 minutes | `reopen_window_days` | context done |
| 7 | Rate-limit counter sweep | anonymous goroutine in `run` | 5 minutes | 5 minutes | none | context done |
| 8 | MCP connection cleanup | `runConnectionCleanup` | 10 minutes | 10 minutes, each pass cut off at 2 minutes | none | context done |
| 9 | Audit retention | `runAuditRetention` | 2 minutes | 24 hours | `audit_retention_days` | context done |
| 10 | HTTP shutdown waiter | anonymous goroutine in `run` | on signal | once | none | after `Shutdown` returns |

(src: backend/cmd/server/main.go#run)

## Rules

1. Every scheduled job runs under one scheduler context derived from the process's `SIGINT`/`SIGTERM` context and stamped with audit provenance `via = system`; the request context is never stamped this way. (src: backend/cmd/server/main.go#schedulerContext) (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot)
2. Every job loop selects on the scheduler context and returns when it is done; a job that is mid-pass finishes or fails that pass on the cancelled context first. (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext)
3. The outbox worker runs in every replica; replicas never deliver the same row at the same time because the claim uses `FOR UPDATE SKIP LOCKED` and a 10-minute lease, and rows still queued at shutdown are sent after the next start. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/queries/outbox.sql:21) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_ConcurrentWorkersNeverShareARow)
4. The SLA sweep ticks every minute (the constant `slaSweepInterval`, not a setting); each tick reads `sla_enabled` and skips the pass when it is off or cannot be read, then reads `sla_alerts_enabled` and skips the pass when that cannot be read. (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/cmd/server/sla_wiring.go#sweepSLA) (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled)
5. The SLA sweep is always started, whatever `SLA_ENABLED` says, because the setting is read live. (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar)
6. Two replicas sweeping the same ticket announce a crossing once: each ticket's stamp is one statement that locks the current SLA record `FOR UPDATE`, sets only columns that are still NULL, and reports which it newly set, and only a newly set crossing raises an event. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/queries/sla.sql:277) (test: backend/internal/database/sla_stamp_crossings_race_test.go#TestStampSLACrossings_ConcurrentStampersSetEachColumnOnce) (spec: DESIGN.md, section "Breach Evaluation")
7. Auto-close ticks every 5 minutes, reads `reopen_window_days` afresh, lists at most 500 Resolved tickets whose `resolved_at` is before now minus the window, and closes each as the system actor; tickets beyond 500 wait for the next tick and one failure does not stop the rest. (src: backend/cmd/server/main.go#autoCloseBatch) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (spec: DESIGN.md, section "Ticket Lifecycle")
8. Auto-close is safe in several replicas: each close locks the ticket row `FOR UPDATE` and re-checks that it is still Resolved and past the cutoff, and an already Closed ticket is skipped, so a second replica writes nothing, adds no history row and raises no event. (src: backend/internal/domain/ticket/service.go#Service.close) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SecondSweepLeavesClosedTicketAlone)
9. The hourly housekeeping runs, in this order, the SAML metadata refresh, the expired guest-token sweep (batches of 5,000 that repeat until a batch comes back short, `SKIP LOCKED`), and the expired-session sweep (`expires_at <= clock_timestamp()`); a failed guest-token sweep is logged and the sessions are still swept. (src: backend/cmd/server/main.go#run) (src: backend/queries/sessions.sql:120) (src: backend/queries/guest_tokens.sql:59) (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteExpiredGuestTokens)
10. The rate-limit sweep ticks every 5 minutes and deletes counters whose window has ended in batches of 5,000 until a batch comes back short. (src: backend/internal/database/ratelimitstore/store.go#Store.DeleteExpired) (src: backend/internal/database/ratelimitstore/store.go#SweepBatch) (spec: DESIGN.md, section "Rate limits (#621)")
11. The MCP connection cleanup ticks every 10 minutes with no run at start; each pass has 2 minutes, runs four deletes whatever the others do: authorisation requests older than a day, tokens past their expiry, connections past their expiry or without a live refresh token for over an hour, and clients nobody uses. It logs each failure on its own line. (src: backend/cmd/server/main.go#runConnectionCleanup) (src: backend/internal/domain/connection/grants.go#Service.Cleanup) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline) (spec: DESIGN.md, section "Data and cleanup")
12. Audit retention runs 2 minutes after start, and again at every 24 hours after start (a timer and a ticker that both begin at start, so the second run is 23 hours 58 minutes after the first). Each run reads `audit_retention_days`, does nothing for 0 or less (keep forever, the default), and otherwise deletes entries older than that many calendar days (the cutoff is `time.Now().AddDate(0, 0, -days)`) in batches of 5,000 with `SKIP LOCKED`, checking the context between batches. (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever)
13. The update check runs once at start and then every hour, and makes a request only when `update_check_enabled` is on and no request was made in the last 7 days (a stored attempt time later than now counts as due); it records the attempt time before it asks, on a context that shutdown cannot cancel, so a crash loop does not ask on every start. (src: backend/internal/updatecheck/updatecheck.go#Checker.Run) (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_WindowIsClaimedBeforeTheRequest) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver)
14. The reply-search preparer holds a Postgres advisory lock (`LockKey`) for its whole pass, so only one replica fills `body_tsv` and builds the indexes; a replica that cannot take the lock looks again after 30 seconds, and a failure waits 30 seconds, doubling to at most 10 minutes. (src: backend/internal/database/replyindex/replyindex.go#Preparer.Run) (src: backend/internal/database/replyindex/replyindex.go#LockKey) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_OnlyOneRunnerAtATime) (test: backend/internal/database/replyindex/replyindex_test.go#TestRun_WaitsLongerAfterEachFailure)
15. Every other job takes no cross-replica lock: its writes are idempotent deletes or guarded updates, so two replicas running it at once do the work once and the second finds nothing. (src: backend/cmd/server/main.go#run)
16. On `SIGINT` or `SIGTERM` the server calls `http.Server.Shutdown` with a 15-second timeout, then `run` returns; it does not wait for background goroutines, and the deferred cancel of the scheduler context and close of the database pool run as it returns. (src: backend/cmd/server/main.go#run)
17. Two goroutines outlive a request: recording a passkey's use after sign-in, on a detached context, logged on failure; and, only when a webhook dispatcher has no queue (never in production), a direct send per hook. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch)

## Edge cases

1. `audit_retention_days` turned on while running: the next daily run (or the 2-minute first run after a restart) prunes, with no restart needed. (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_ThenKeepsSweepingOnTheTicker)
2. A connection-cleanup statement hangs: the pass is cut off at 2 minutes and the next tick runs again. (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline)
3. The update check fails (no egress): it logs once at INFO and does not ask again for 7 days. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailuresAreQuietAndConsumeTheWindow)
4. The update check's stored record cannot be read: the tick is skipped rather than treated as "never checked". (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_UnreadableRecordSkipsTheTick)
5. Shutdown in the middle of an outbox drain: the worker returns without logging a claim error. (test: backend/internal/server/notify/outbox_test.go#TestWorker_ShutdownMidDrainLogsNoClaimError)
6. The SLA toggle is turned off after a breach was due: the breach is still stamped at record time when the sweep next runs with it on. (test: backend/cmd/server/sla_wiring_test.go#TestSLAToggleOff_StillStampsALateBreachAtRecordTime)
7. The reply-search pass is interrupted: the next pass resumes and fills what is left. (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_ResumesAfterAnInterruption)

## Flows

```mermaid
sequenceDiagram
    participant OS as Signal
    participant R as run()
    participant J as Job loops
    participant H as http.Server
    OS->>R: SIGTERM, ctx cancelled
    R-->>J: sweepCtx done (child of ctx)
    J-->>J: each loop returns at its next select
    R->>H: Shutdown, 15 s timeout
    H-->>R: ListenAndServe returns ErrServerClosed
    R-->>R: return Shutdown result, deferred stopSweep and pool.Close
```

Shutdown. Nothing waits for the job loops to return. (src: backend/cmd/server/main.go#run)

## Interfaces

### REST

Not applicable: no route starts or stops a job. Settings that jobs read are written through
`PATCH /api/v1/admin/settings`; see [[settings]].

### MCP tools

Not applicable.

### UI

The settings pages that hold the live settings (SLA, reopen window, audit retention, update
check) are described in [[settings]].

## Configuration

- Settings read per tick: `sla_enabled`, `sla_alerts_enabled`, `reopen_window_days`,
  `audit_retention_days`, `update_check_enabled` ([[settings-keys]]).
- Environment: `SLA_ENABLED` only pre-enables `sla_enabled` at start ([[env-vars#SLA_ENABLED]]).
- No interval is configurable; each is a constant chosen against the unit of its window.

## Events and audit

- The SLA sweep raises `sla.breached` or `sla.at_risk` (one per ticket per pass) through
  `ticket.Atomic`; auto-close raises `ticket.closed` with `ticket.status_changed` (src: backend/internal/domain/ticket/events.go#Service.statusKinds). Both go
  through the outbox ([[events-and-outbox]]).
- Audit entries written by jobs carry provenance `via = system`.

## Security notes

- Session, guest-token and connection expiry are enforced when a row is read; the sweeps
  are housekeeping, so a sweep that fails is not a security failure.
- Audit retention is off by default and destroys evidence when on, which is why its
  setting needs a fresh proof ([[adr-0026-audit-access-retention-provenance]]).
- The update check sends one fixed request with no version or identifier, only when an
  administrator opted in.

## Tests that pin it

- `backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops`: the worker loop.
- `backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_RunsAndPropagatesWhenEnabled`: the SLA tick gate.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts`: the 7-day window survives restarts.
- `backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_LogsEachWrappedError`: one log line per failing statement.

## Rebuild checklist

- [x] C1 tables listed and linked
- [ ] C2 n/a: no route of its own
- [ ] C3 n/a: no MCP tool
- [x] C4 settings and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit provenance listed
- [x] C7 UI pointer given
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0026-audit-access-retention-provenance]], [[adr-0024-one-event-transactional-outbox]], [[adr-0011-rate-limits-in-database]]
- [x] C10 open questions flagged
- [x] C11 every fact a rebuilder needs is stated here
- [x] Architecture: every goroutine started by `main` is listed with its stop condition

## Open questions

> [!question] The update check takes no lock across replicas. Two replicas whose hourly
> ticks fall in the same instant could both read an old record and both make a request
> before either saves. No test covers several replicas. Is one extra request a week
> acceptable, or should the claim be a conditional write?

> [!question] Auto-close: DESIGN.md "Ticket Lifecycle" says the sweep "calls the same `Close`
> operation". In code `AutoClose` calls the unexported `close`, and the exported `Close` is
> called only by the close handler (triage finding F2). The behaviour is the same; the
> wording is not. The comment on `Service.Close` now says the scheduler calls `AutoClose`
> (commit bb366a97, #721; true at 886631b1); DESIGN's sentence is unchanged.

> [!question] `run` does not wait for the job goroutines before closing the database pool.
> A job mid-statement at shutdown fails on a closed pool rather than finishing. Every job is
> safe to repeat, so this looks deliberate, but no comment or test says so.
