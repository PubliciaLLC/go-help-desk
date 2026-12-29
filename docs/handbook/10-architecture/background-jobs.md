---
title: Background jobs
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/auditretention.go
  - backend/cmd/server/sla_wiring.go
  - backend/cmd/server/outbox_wiring.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/updatecheck/updatecheck.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/domain/sla/sweep.go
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
asking it anything, and for a team that has to rebuild those loops.

**Spec:** `DESIGN.md`, sections "Ticket Lifecycle" (auto-close scheduling), "Breach
Evaluation", "Admin-Wide Audit View" (retention), "Data and cleanup" (MCP connections),
"Update check (opt-in, #170)", "Rate limits (#621)", "Ticket Search" and "Notifications (v1)".
This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on
conflict.

## Scope

In: the scheduler goroutines that `run` in `backend/cmd/server/main.go` starts, their
intervals and constants, the settings they read per tick, their cross-replica safety, the
scheduler context and shutdown. Also the three goroutines a request starts that outlive
that request.

Out: what each job decides in detail: auto-close in [[ticket-lifecycle]], SLA crossings in
[[sla-tracking]], the outbox in [[events-and-outbox]], audit retention in [[audit]], the
update check in [[update-check]], reply search in [[ticket-search]] and
[[search-and-indexes]], the hourly SAML refresh in [[saml]], MCP connections in
[[mcp-connections]], rate-limit budgets in [[rate-limits]]. The full start-up order and the
operator commands are in [[runtime-and-processes]] and [[cli-subcommands]]. The
transaction runner that the SLA sweep and auto-close write through is in
[[transactions-and-atomic]].

See also [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Concepts

- **Scheduler context** (`sweepCtx`): the context every job runs under. It is the process's
  signal context, made cancellable and stamped with audit provenance `via = system`, so an
  audit entry a job writes says the system did it. See [[glossary#Provenance]].
- **Tick**: one pass of a job's loop, driven by a `time.Ticker`. A ticker's first tick
  comes one interval after start, not at start.
- **Live setting**: a settings key read on every tick, so an administrator's change takes
  effect without a restart.
- **Claim and lease**: the outbox worker marks a row as its own for a fixed time
  (`claimed_until`); a row whose lease runs out returns to the pool. See [[events-and-outbox]].
- **Batch**: a delete or update statement limited to a fixed number of rows and repeated
  until a statement comes back short, so a large backlog is many short statements.
- **Replica**: one server process. Every replica runs every job; there is no leader.

## Data

| Table | Job that writes it | Data note |
|---|---|---|
| `notification_outbox` | outbox worker (claim, delete, retry, fail, cleanup) | [[data-notifications]] |
| `tickets`, `ticket_status_history`, `audit_log` | auto-close | [[data-tickets]], [[data-audit]] |
| `sla_records` | SLA sweep (breach and at-risk stamps) | [[data-sla]] |
| `sessions` | hourly housekeeping (expired rows) | [[data-identity-and-sessions]] |
| `guest_access_tokens` | hourly housekeeping (expired rows, including the links of copy recipients: see [[copy-recipients]]) | [[data-instance-and-misc]] |
| `idempotency_keys` | hourly housekeeping (keys older than 24 hours) | [[data-tickets]] |
| `pending_registrations` | hourly housekeeping (links expired more than 7 days ago) | [[data-identity-and-sessions]] |
| `rate_limit_counters` | rate-limit sweep (the counters of every limiter, including the copy-recipient budgets) | [[data-instance-and-misc]] |
| `oauth_authorization_requests`, `oauth_tokens`, `oauth_grants`, `oauth_public_clients` | connection cleanup | [[data-mcp-connections]] |
| `audit_log` | audit retention (only when a window is set) | [[data-audit]] |
| `ticket_replies` | reply-search preparer (`body_tsv` and two indexes) | [[data-tickets]] |
| `settings` | update check (`update_check_result`) | [[data-instance-and-misc]] |

No job writes `spent_saml_handovers`: its stale rows are deleted by the statement that spends
a hand-over (rule 21).

## The jobs

| # | Job | Started by | First run | Interval | Live settings read | Stops when |
|---|---|---|---|---|---|---|
| 1 | Outbox worker | `outboxWorker.Run` | at once | poll 5 s, or a wake; failed-row cleanup hourly | none by the loop | context done |
| 2 | Update check | `updatecheck.Checker.Run` | at once | hourly tick; a request at most every 7 days | `update_check_enabled` | context done |
| 3 | Reply-search preparer | `replyindex.Preparer.Run` | at once | retry 30 s, doubling to 10 min after a failure | none | reply search is ready, or context done |
| 4 | Hourly housekeeping: single sign-on refresh (SAML metadata, OIDC retry), expired guest tokens, expired idempotency keys, expired pending registrations, expired sessions | anonymous goroutine in `run` | 1 hour | 1 hour | the SAML and OIDC settings | context done |
| 5 | SLA sweep | anonymous goroutine in `run` | 1 minute | 1 minute (`slaSweepInterval`) | `sla_enabled`, `sla_alerts_enabled` | context done |
| 6 | Auto-close | anonymous goroutine in `run` | 5 minutes | 5 minutes | `reopen_window_days` | context done |
| 7 | Rate-limit counter sweep | anonymous goroutine in `run` | 5 minutes | 5 minutes | none | context done |
| 8 | MCP connection cleanup | `runConnectionCleanup` | 10 minutes | 10 minutes (`connectionCleanupEvery`), each pass cut off at 2 minutes (`connectionCleanupTimeout`) | none | context done |
| 9 | Audit retention | `runAuditRetention` | 2 minutes (`auditRetentionFirstRun`) | 24 hours (`auditRetentionEvery`) | `audit_retention_days` | context done |
| 10 | HTTP shutdown waiter | anonymous goroutine in `run` | waits at once, acts on the signal | once | none | after `stopServing` returns |

The rows are the ten `go` statements in `run`, in the order the code starts them (a script
count of `go ` statements at the top level of `run` gives 10). Outside tests the server has
four more `go` statements: three start inside a request (rule 25) and one belongs to the
`prepare-reply-search` command, a different process ([[cli-subcommands]]).
(src: backend/cmd/server/main.go#run)

How each job stays correct when several replicas run it:

| # | Job | What keeps two replicas from doing harm |
|---|---|---|
| 1 | Outbox worker | claim with `FOR UPDATE SKIP LOCKED` and a 10-minute lease |
| 2 | Update check | nothing: no lock (rule 17) |
| 3 | Reply-search preparer | a Postgres advisory lock for the whole pass |
| 4 | Hourly housekeeping | the SAML and OIDC refreshes keep their state in each process's memory; the sweeps are deletes of expired rows, the guest-token and idempotency-key ones with `SKIP LOCKED` |
| 5 | SLA sweep | `StampSLACrossings` locks the record `FOR UPDATE` and sets only columns still NULL |
| 6 | Auto-close | the ticket row is locked `FOR UPDATE` and re-checked before the write |
| 7 | Rate-limit sweep | a delete that repeats the expiry test on the locked row |
| 8 | Connection cleanup | idempotent deletes |
| 9 | Audit retention | batches with `SKIP LOCKED` |

## Rules

1. Every scheduled job runs under one scheduler context, `sweepCtx`, made once in `run` from the process's `SIGINT`/`SIGTERM` context and stamped with audit provenance `via = system`. The signal context itself is not stamped, so a write that nobody gave a door to keeps no provenance instead of looking like the scheduler's. Every goroutine `run` starts after the scheduler context is made uses `run`'s own `ctx` only to wait on it (`ctx.Done`, `ctx.Err`). (src: backend/cmd/server/main.go#schedulerContext) (test: backend/cmd/server/provenance_test.go#TestAuditProvenance_SchedulerIsSystem) (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot)
2. `run` starts jobs 1 to 9 in the table's order after everything they need exists, and before the HTTP listener opens: after the configuration and logger, the secrets key (`secretsKey`, no database), the migrations, the connection pool, the at-rest secrets check, the JWT signing key, the stores and services, the `SLA_ENABLED` pre-enable, the outbox dispatchers, the ticket service with `LoadSystemStatuses`, the session store, `server.New`, the SAML and OIDC initialisation and the root mux. A failure in any earlier step returns an error from `run`, `main` logs `fatal` and exits 1, and no job has started. No environment variable and no setting stops a job's goroutine: the settings below only make a pass do nothing. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey) `TestRun_StartsEveryBackgroundJob` pins that each job's goroutine starts, behind no `if`.
   > [!question] No test pins the order.
3. Each job loop selects on the scheduler context and returns when it is done, at its next select. A pass already running ends when its database or network calls fail on the cancelled context, with two deliberate exceptions: the outbox worker sends and settles each claimed row on a context detached from cancellation (`context.WithoutCancel`), and the update check writes its record on a detached context. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/updatecheck/updatecheck.go#Checker.save) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_ClaimSurvivesACancelledContext)
4. The outbox worker runs in every replica. `run` starts it only after `checkOutboxWiring` accepts the channel list (`email`, `webhook`, `verification`): the list must contain `verification`, and every queued channel needs a sender, or `run` returns an error. (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring) (src: backend/cmd/server/outbox_wiring.go#outboxChannels) (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
5. The outbox worker runs one loop per channel. A loop claims one batch of its channel, settles every row in it, and claims again at once while a batch came back full; it then waits for a wake (a buffered channel of one, never blocking), or the 5-second poll. The hourly cleanup is a loop of its own. Production values: batch 4, lease 10 minutes, send timeout 1 minute, channel overrun 40 seconds, 31 attempts for `email` (about 24 hours) and 8 for the other channels, retry delay 30 seconds doubling to at most 1 hour, failed rows kept 30 days. A batch that would not fit the lease is cut at start to `lease / (send timeout + overrun) - 1`, at least 1. A claim error is logged at ERROR unless shutdown caused it. The row-level rules (claim SQL, retry, failure, redaction, at-least-once delivery) are in [[events-and-outbox#Rules]]. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch) (src: backend/internal/server/notify/outbox.go#defaultBackoff) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff)
6. Replicas never deliver the same row at the same time, because the claim takes a page of due rows in a materialised CTE with `FOR UPDATE SKIP LOCKED` and sets `claimed_until` to now plus the lease; a row not yet sent stays in the table and is sent after the next start; a worker that dies after sending and before settling sends the row again once its lease runs out. (src: backend/queries/outbox.sql:8) (src: backend/internal/database/outboxstore/outboxstore.go#Store.Claim) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_ConcurrentWorkersNeverShareARow) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires)
7. The hourly outbox cleanup deletes rows whose `failed_at` is older than 30 days; its first run is one hour after the worker starts. `TestRetryFailDelete` pins the store call: a failed row older than the cutoff is deleted and a newer one kept, and `TestNewWorker_KeepsFailedRowsThirtyDays` pins the 30-day default (`Worker.KeepFailed`). No test pins the hourly tick or the first run one hour after start. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/queries/outbox.sql:62) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete) (test: backend/internal/server/notify/outbox_test.go#TestNewWorker_KeepsFailedRowsThirtyDays)
8. The SLA sweep ticks every minute (the constant `slaSweepInterval`, not a setting). Each tick reads `sla_enabled` and skips the pass when it is off (silently) or cannot be read (a WARN line, "reading SLA enabled setting failed; skipping this sweep tick"); then reads `sla_alerts_enabled` and skips the pass when that cannot be read (the error is returned and logged as a WARN line). A failed read of `sla_enabled` is never taken as "on", and an absent `sla_enabled` row is a read error. (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/cmd/server/sla_wiring.go#sweepSLA) (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_AFailedSettingReadSkipsTheTick) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_ReadsTheAlertsSettingPerTickAndPassesItOn)
9. The SLA sweep goroutine is always started, whatever `SLA_ENABLED` says, because the setting is read live; `SLA_ENABLED` true only writes `sla_enabled` true once at start and never turns it off. (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar)
10. One SLA pass lists the candidate tickets (not Closed, with a current record, with at least one target that is neither met nor stamped as breached and whose pause-aware elapsed time has reached the target, or reached its 80 % line while not yet stamped at risk; oldest ticket first; no row limit), then for each ticket decides the crossings from a fresh read and writes the stamps and the event in one `ticket.Atomic` transaction. A failure on one ticket is collected and the pass goes on; the pass stops early only when the context is done, between tickets. When `sla_alerts_enabled` is off the pass still stamps and raises nothing. A newly stamped crossing is announced only when it is fresh, at most 15 minutes past its threshold; a stale one is stamped silently and counted. At most one event is raised per ticket per pass. The tick logs one INFO line with the counts when anything was stamped, announced or stale, and a WARN line with the counts when the pass returned an error. (src: backend/internal/domain/sla/service.go#Service.SweepBreaches) (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/internal/domain/sla/crossing.go#AlertFreshness) (src: backend/queries/sla.sql:197) (src: backend/cmd/server/sla_wiring.go#logSLASweep) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_OneTransactionStampsAndRaisesOnePerTicket) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_AFailedTransactionRaisesNothingAndTheOthersGoOn) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestLogSLASweep) (spec: DESIGN.md, section "Breach Evaluation")
11. Two replicas sweeping the same ticket announce a crossing once: each ticket's stamp is one statement that locks the current SLA record `FOR UPDATE`, sets only columns that are still NULL, and reports which it newly set, and only a newly set crossing raises an event; a record a re-match superseded after it was read is left alone and the next pass reads its replacement. (src: backend/internal/domain/sla/sweep.go#Service.sweepTicket) (src: backend/queries/sla.sql:277) (test: backend/internal/database/sla_stamp_crossings_race_test.go#TestStampSLACrossings_ConcurrentStampersSetEachColumnOnce) (spec: DESIGN.md, section "Breach Evaluation")
12. Auto-close ticks every 5 minutes, reads `reopen_window_days` afresh (a missing or malformed value counts as 7; when the read fails the tick is skipped with a WARN, and nothing is closed), lists at most 500 (`autoCloseBatch`) tickets that are in the Resolved status with `resolved_at` before now minus that many calendar days and no `closed_at`, oldest `resolved_at` first, and closes each as the system actor; tickets beyond 500 wait for the next tick, and one failure does not stop the rest: the failures are joined and logged at WARN with the tracking number, and a count above zero logs one INFO line. A window of 0, and a stored negative one, make every Resolved ticket eligible at the next tick. (src: backend/cmd/server/main.go#autoCloseBatch) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (src: backend/internal/domain/admin/service.go#Service.ReopenWindowDays) (src: backend/queries/tickets.sql:158) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_HonoursLimit) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_ErrorsAreAccumulated) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_WindowOfZeroClosesOnFirstSweep) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_NegativeWindowBehavesAsZero) (test: backend/internal/domain/admin/service_test.go#TestAdminService_ReopenWindowDays_Default) (spec: DESIGN.md, section "Ticket Lifecycle")
13. Auto-close is safe in several replicas: each close locks the ticket row `FOR UPDATE` and re-checks that it is still Resolved and past the cutoff, and an already Closed ticket is skipped, so a second replica writes nothing, adds no history row, writes no audit entry and raises no event. A close that goes ahead writes the ticket, a status-history row, an audit entry and one event, in one transaction, with no recipient. `AutoClose` calls the unexported `close`, which `Close` shares; neither calls `CanTransitionStatus`, a recorded architecture decision. A person's close goes through `CloseAs`, which asks the resolve gate for the custom fields the ticket's place requires to resolve (#603) and then calls `Close`; `AutoClose` and `Close` never ask the gate, so a required-to-resolve field cannot hold back the scheduler. (src: backend/internal/domain/ticket/service.go#Service.close) (src: backend/internal/domain/ticket/service.go#Service.Close) (src: backend/internal/domain/ticket/service.go#Service.CloseAs) (src: backend/internal/domain/ticket/service.go#Service.gateResolve) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SecondSweepLeavesClosedTicketAlone) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_AttributedToSystem)
14. The hourly housekeeping runs, in this order, the single sign-on refresh (`Server.RefreshSSO`: SAML, then OIDC), the expired guest-token sweep, the expired idempotency-key sweep, the expired pending-registration sweep and the expired-session sweep. The pending-registration sweep deletes signups whose link ran out more than 7 days ago; a failure is logged at WARN and the sessions are still swept. The idempotency-key sweep (`sweepIdempotencyKeys`, `Service.SweepExpiredIdempotencyKeys`) deletes `idempotency_keys` rows created more than 24 hours ago, oldest first, in batches of 5,000 with `SKIP LOCKED`, repeating until a batch comes back short; like the guest-token sweep it logs a failure at WARN and goes on, and it sits before the session sweep so that sweep's failure cannot starve it. The guest-token sweep deletes tokens whose `expires_at` has passed (`clock_timestamp()`), oldest first, in batches of 5,000 with `SKIP LOCKED`, repeating until a batch comes back short; a failure is logged at WARN and the sessions are still swept; a count above zero logs one INFO line. The session sweep is one statement, `expires_at <= clock_timestamp()`. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys) (src: backend/internal/domain/ticket/idempotency.go#Service.SweepExpiredIdempotencyKeys) (src: backend/internal/database/ticketstore/idempotency.go#Store.DeleteExpiredIdempotencyKeys) (src: backend/queries/idempotency_keys.sql:19) (src: backend/internal/domain/ticket/guesttoken.go#Service.SweepExpiredGuestTokens) (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteExpiredGuestTokens) (src: backend/queries/guest_tokens.sql:76) (src: backend/internal/database/sessionstore/sessionstore.go#Store.DeleteExpired) (src: backend/queries/sessions.sql:127) (test: backend/cmd/server/idempotency_sweep_test.go#TestHousekeeping_SweepsIdempotencyKeysAndAFailureDoesNotStopTheRest) (test: backend/internal/database/ticketstore/idempotency_test.go#TestDeleteExpiredIdempotencyKeys_DeletesOnlyOlderThanTheCutoffInBatches) (test: backend/internal/domain/ticket/idempotency_test.go#TestSweepExpiredIdempotencyKeys_TheCutoffIsTheTTLAgo) (test: backend/internal/database/followup_limits_test.go#TestTicketStore_FollowUpLinkFlagAndTheTokenSweep) (test: backend/internal/database/ticketstore/ccs_test.go#TestGuestToken_SweepDeletesRevokedPastExpiry) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DeleteExpired)
15. The hourly single sign-on refresh (`Server.RefreshSSO`) runs SAML's refresh, then OIDC's retry, first in each tick so a failing later sweep cannot starve it. SAML (`Server.RefreshSAML`) first loads settings saved on another replica; otherwise it re-fetches the metadata URL and applies the result only when the EntityID is unchanged, every signing certificate parses and no certificate was added; anything refused keeps the running configuration, and an IdP that is down keeps it too and records no warning. This re-fetch never fetches a URL that is not `https`. Its state lives in the process's memory, so each replica refreshes for itself. The refresh rules, the recorded problem codes (`http_url`, `entity_id_changed`, `metadata_invalid`, `new_certificate`) and the warning are in [[saml#Rules]]. OIDC (`Server.RefreshOIDC`) does something different: while OIDC is enabled and complete but the provider that is loaded is not the saved one (none, or built from other settings, as another replica's save leaves it), it loads the saved settings; a provider that is loaded is not fetched again, a provider still loaded after another replica saved OIDC off is unloaded, and a settings read that fails changes nothing. A failed load backs off by skipping 0, 1, 3, then 7 sweeps at most (`maxOIDCRetrySkip`), so a provider that stays down is asked about once in eight hours. Every commit of a provider starts the backoff over (`commitOIDCProvider` resets `oidcRetryState`): a load that succeeds (at start, on the sweep, or after a settings save), a save or sweep that switches OIDC off, and every accepted `PUT /admin/oidc`, which refuses an enabled configuration it cannot load. A `PATCH /admin/settings` save whose provider then fails to load keeps the running provider and the backoff as they were. (src: backend/internal/server/server.go#Server.RefreshSSO) (src: backend/internal/server/handler_admin_sso.go#Server.reloadSSOAfterSettings) (src: backend/internal/server/server.go#Server.initOIDCLocked) (src: backend/internal/server/server.go#Server.RefreshSAML) (src: backend/internal/server/server.go#Server.RefreshOIDC) (src: backend/internal/server/server.go#maxOIDCRetrySkip) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNothingForAnHTTPURLAndSaysWhy) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_RefusesAChangedEntityID) (test: backend/internal/server/handler_saml_refresh_rules_test.go#TestRefreshSAML_DoesNotApplyACertificateAddedBesideTheOneInUse) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_BacksOffWhileTheProviderStaysDown) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_UnloadsAProviderThatWasSwitchedOffElsewhere) (test: backend/internal/server/sso_oidc_fetch_test.go#TestOIDCSweep_DoesNotRefetchALoadedProvider)
16. The rate-limit sweep ticks every 5 minutes and deletes counters whose `window_end` is at or before now, oldest first, in batches of 5,000 (`SweepBatch`) until a batch comes back short; the delete repeats the expiry test on the row it locks, so a window a request reopened meanwhile is not deleted. A failure logs one WARN line with the count removed so far; the next tick carries on. (src: backend/internal/database/ratelimitstore/store.go#Store.DeleteExpired) (src: backend/internal/database/ratelimitstore/store.go#SweepBatch) (src: backend/queries/rate_limit.sql:49) (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDeletesExpiredRowsAndOnlyThose) (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDoesNotDeleteAWindowReopenedDuringIt) (test: backend/internal/database/ratelimitstore/store_test.go#TestDeleteExpiredRateLimits_NeverDeletesMoreThanItsBatch) (spec: DESIGN.md, section "Rate limits (#621)")
17. The update check runs once at start and then every hour, and makes a request only when `update_check_enabled` is on and no request was made in the last 7 days (a stored attempt time later than now counts as due). It writes the attempt time before it asks, on a context that shutdown cannot cancel, so a crash loop does not ask on every start; the request has a 10-second timeout and the response body is read through a 1 MiB limit. A failed check logs one INFO line and consumes the window. The checker takes no lock across replicas: two replicas whose checks run in the same moment can both read an old attempt time and both make the request. (src: backend/internal/updatecheck/updatecheck.go#Checker.Run) (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/updatecheck/updatecheck.go#Checker.save) (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_WindowIsClaimedBeforeTheRequest) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts) (spec: DESIGN.md, section "Update check (opt-in, #170)")
18. The MCP connection cleanup ticks every 10 minutes with no run at start; each pass has 2 minutes and runs four deletes whatever the others do: authorisation requests older than a day or unapproved and expired; tokens past their expiry; connections past their expiry, or older than an hour with no live refresh token; and public clients that have no connection and no live request and were never used for over 24 hours, or were last used over 30 days ago. It logs each failure on its own WARN line, naming the statement. (src: backend/cmd/server/main.go#runConnectionCleanup) (src: backend/internal/domain/connection/grants.go#Service.Cleanup) (src: backend/queries/oauth_connections.sql:282) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_LogsEachWrappedError) (test: backend/internal/database/connectionstore/store_test.go#TestCleanup_Requests) (test: backend/internal/database/connectionstore/store_test.go#TestCleanup_Tokens) (test: backend/internal/database/connectionstore/store_test.go#TestCleanup_Grants) (test: backend/internal/database/connectionstore/store_test.go#TestCleanup_Clients) (spec: DESIGN.md, section "Data and cleanup")
19. Audit retention runs 2 minutes after start, and again at every 24 hours after start (a timer and a ticker that both begin at start, so the second run is 23 hours 58 minutes after the first). Each run reads `audit_retention_days`, does nothing for 0 or less (keep forever, the default, which is also what an unset, unreadable or negative value reads as), and otherwise deletes entries whose `created_at` is before `time.Now().AddDate(0, 0, -days)` in batches of 5,000, oldest first, with `SKIP LOCKED`, checking the context between batches. The reader caps the value at 36,525 days (`AuditRetentionMaxDays`), so a huge stored value cannot put the cutoff in the future. (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (src: backend/internal/domain/admin/settings.go#AuditRetentionMaxDays) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (src: backend/queries/audit.sql:174) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever) (test: backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays) (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_StopsBetweenBatchesWhenCancelled) (spec: DESIGN.md, section "Admin-Wide Audit View")
20. The reply-search preparer runs once at start and returns when reply search is ready, which on an already prepared database is at once. It holds a Postgres advisory lock (`LockKey`) for its whole pass, so only one replica fills `body_tsv` and builds the two indexes; a replica that cannot take the lock looks again after 30 seconds, and a failed pass waits 30 seconds, doubling to at most 10 minutes. The fill batch, pause and index rules are in [[search-and-indexes#Rules]]. (src: backend/internal/database/replyindex/replyindex.go#Preparer.Run) (src: backend/internal/database/replyindex/replyindex.go#LockKey) (src: backend/internal/database/replyindex/replyindex.go#NextRetry) (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_OnlyOneRunnerAtATime) (test: backend/internal/database/replyindex/replyindex_test.go#TestRun_WaitsLongerAfterEachFailure) (test: backend/internal/database/replyindex/replyindex_test.go#TestRun_ReturnsWhenReady)
21. Of the ten jobs, only the reply-search preparer takes an advisory lock. The others lean on the statement they run (a `SKIP LOCKED` claim or batch, a `FOR UPDATE` row lock, or an idempotent delete), so two replicas running one at once do the work once and the second finds nothing; the update check is the exception, with no lock and no guard (rule 17). The `spent_saml_handovers` table has no job: the statement that spends a hand-over first deletes rows older than a day. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/sessionstore/sessionstore.go#Store.SpendSAMLHandover)
22. The SLA sweep and each auto-close write through `ticket.Atomic`, so a transaction that Postgres aborts with a deadlock (`40P01`) or a serialisation failure (`40001`) runs again, up to 3 attempts in all; the per-attempt state is reset inside the transaction. A COMMIT that fails returns an error that wraps `ticket.ErrCommitUnknown`, which the job logs like any other failure; the next pass re-reads the ticket. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/dbretry/dbretry.go#Attempts) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesADeadlockUpToThreeAttemptsThenReturnsIt) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown)
23. A failed pass is logged and the loop carries on at its next tick: at WARN for jobs 3 to 9 (the SAML refresh logs a changed EntityID and an added certificate at ERROR), at ERROR for the outbox worker, at INFO for the update check. No failed pass ends the process. Only the outbox worker recovers a panic, per row (the row is failed, not retried); no other job goroutine has a `recover`, so a panic in one ends the process. No test pins the absence of `recover` in the other job goroutines. (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/cmd/server/main.go#run) (test: backend/internal/server/notify/outbox_test.go#TestWorker_APanickingSendFailsItsRow)
24. On `SIGINT` or `SIGTERM` the signal context is cancelled, so every job sees its context done at once, as `sweepCtx` is its child. The waiter goroutine calls `stopServing` with a 15-second timeout, `ListenAndServe` returns `http.ErrServerClosed`, and `run` returns what `stopServing` returned. `stopServing` waits, within those 15 seconds, for the outbox worker; `run` does not wait for the other job goroutines: its deferred cancel of the scheduler context, close of the database pool and stop of the signal context run as it returns, and `main` then exits. The pool's `Close` (pgx v5.9.2: "Blocks until all connections are returned to pool and closed") waits for a statement already running: on the cancelled context it ends with a context error, and a statement on a detached context (the outbox's settle calls, the update check's save) completes first. A statement a job starts after the pool has closed fails. A `Shutdown` that times out closes the connections still open and is not an error; a `ListenAndServe` that fails for another reason, such as a port in use, returns at once and stops the jobs the same way. (src: backend/cmd/server/main.go#run)
   > [!question] No test pins the job loops' side of this.
25. Three goroutines outlive a request. Recording a passkey's use after sign-in runs on a context detached from the request, bounded at 10 seconds (`backgroundWriteTimeout`), logged at WARN on failure. The `login_throttled` audit entry a failed sign-in writes when it spends the account's budget runs the same way, logged at ERROR on failure, so the attempt answers as fast as one for an address with no account. And, only when a webhook dispatcher has no queue (never in production: `run` always builds it with one), a direct send per hook on a background context. The first two are counted in `Server.bg`, which only tests wait on (`WaitBackgroundForTest`). No test refers to `backgroundWriteTimeout`. (src: backend/internal/server/handler_passkeys.go#Server.recordPasskeyUse) (src: backend/internal/server/handler_passkeys.go#backgroundWriteTimeout) (src: backend/internal/server/handler_auth.go#Server.writeAuditInBackground) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.Dispatch) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent)

## Edge cases

1. `audit_retention_days` turned on while the server runs: the next run (the daily tick, or the 2-minute first run after a restart) reads it and prunes, with no restart needed. (src: backend/cmd/server/auditretention.go#runAuditRetention)
   > [!question] No test pins this.
2. A connection-cleanup statement hangs: the pass is cut off at 2 minutes and the next tick runs again. (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline)
3. The update check fails (no egress): it logs once at INFO and does not ask again for 7 days. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailuresAreQuietAndConsumeTheWindow)
4. The update check's stored record cannot be read: the tick is skipped rather than treated as "never checked". (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_UnreadableRecordSkipsTheTick)
5. Shutdown in the middle of an outbox drain: the worker returns without logging a claim error. (test: backend/internal/server/notify/outbox_test.go#TestWorker_ShutdownMidDrainLogsNoClaimError)
6. The SLA toggle is off and a late resolution is recorded: the breach is still stamped at record time, because the record-time writers are not gated on the toggle. (test: backend/cmd/server/sla_wiring_test.go#TestSLAToggleOff_StillStampsALateBreachAtRecordTime)
7. The reply-search pass is interrupted: the next pass resumes and fills what is left. (test: backend/internal/database/replyindex/replyindex_test.go#TestPrepare_ResumesAfterAnInterruption)
8. A ticket is reopened between the auto-close listing and the lock: it is left untouched. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_SkipsTicketReopenedAfterListing)
9. A Resolved-looking row in another status, such as a legacy row whose `resolved_at` is set but whose status is not Resolved: it is never listed, so it cannot fill the 500-row page and starve real candidates. (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_LegacyRowWithWrongStatusNeverListed)
10. A guest-token batch meets a row another transaction holds: the sweep skips it and the next sweep takes it. (test: backend/internal/database/followup_limits_test.go#TestTicketStore_FollowUpLinkFlagAndTheTokenSweep)
11. A candidate with no SLA record is skipped with no transaction, and one whose targets are not yet reached on a fresh read opens no transaction either. (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_ATicketWithNoRecordIsSkipped) (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_NoTransactionWhenNothingIsDue)
12. The SLA sweep is built without a transaction runner: it refuses to stamp and returns an error instead of writing without an event. (test: backend/internal/domain/sla/sweep_alerts_test.go#TestSweepBreaches_WithoutATransactionRunnerItRefusesToStamp)

## Flows

```mermaid
sequenceDiagram
    participant OS as Signal
    participant R as run()
    participant J as Job loops
    participant W as Shutdown waiter
    participant H as http.Server
    OS->>R: SIGTERM, ctx cancelled
    R-->>J: sweepCtx done (child of ctx)
    J-->>J: each loop returns at its next select
    OS->>W: ctx.Done()
    W->>H: Shutdown, 15 s timeout, then wait for the outbox worker
    H-->>R: ListenAndServe returns ErrServerClosed
    H-->>W: Shutdown returns (Close if it timed out)
    W-->>R: result on shutdownDone
    R-->>R: return it; deferred stopSweep, pool.Close, stop
```

Shutdown. The jobs and the waiter are woken by the same cancellation; only the outbox worker is waited for. (src: backend/cmd/server/main.go#run)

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
  `audit_retention_days` and `update_check_enabled` ([[settings-keys]]), and the SAML
  and OIDC settings by the hourly refresh. `audit_retention_days` is a step-up setting; the other
  four are session settings. `sla_enabled` has no default in its reader, so an absent row is
  a read error and the SLA sweep skips its tick.
- Written by a job: `update_check_result` (`checked_at` and `latest`), by the update check.
- Environment: `SLA_ENABLED` only pre-enables `sla_enabled` at start ([[env-vars#SLA_ENABLED]]).
- No interval, batch size or timeout is configurable; each is a constant in the code chosen
  against the unit of its window.

## Events and audit

- The SLA sweep raises `sla.breached` or `sla.at_risk` (one per ticket per pass) through
  `ticket.Atomic`, and writes no audit entry; auto-close raises `ticket.closed` with
  `ticket.status_changed` (src: backend/internal/domain/ticket/events.go#Service.statusKinds)
  and writes a `closed` audit entry. Both go through the outbox ([[events-and-outbox]]).
- Audit entries written by jobs carry provenance `via = system`.
- Audit retention deletes entries and writes none of its own; it logs the count.

## Security notes

- Session, guest-token and connection expiry are enforced when a row is read (the session
  lookup, the guest-token lookup and the connection token lookups filter on expiry); the
  sweeps are housekeeping, so a sweep that fails is not a security failure. (src: backend/queries/sessions.sql:1) (src: backend/queries/guest_tokens.sql:36)
- Audit retention is off by default and destroys evidence when on, which is why its
  setting needs a fresh proof ([[adr-0026-audit-access-retention-provenance]]), why an
  unreadable or non-positive value keeps everything, and why the reader caps the value.
- The update check sends one fixed request with no version or identifier, only when an
  administrator opted in. (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_RequestIsExactlyTheFixedOne)
- The SAML refresh cannot add a trusted signing certificate by itself; an administrator
  must save ([[saml]]). The OIDC retry loads only settings an administrator saved; it never changes what is trusted by itself ([[oidc]]).

## Tests that pin it

- `backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops`: the worker loop.
- `backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_RunsAndPropagatesWhenEnabled`: the SLA tick gate.
- `backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts`: the 7-day window survives restarts.
- `backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_LogsEachWrappedError`: one log line per failing statement.
- `backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot`: every job goroutine runs on the scheduler context.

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

> [!question] DESIGN.md "Ticket Lifecycle" says the auto-close sweep "calls the same `Close` operation": "The sweep finds tickets whose `resolved_at` plus the reopen-window setting (in days, as configured at the time the sweep runs) has passed, and calls the same `Close` operation for each — attributed to "System" in the status history, per the existing rule above." The comment on `Service.Close` says: "Close transitions a ticket to Closed for handleCloseTicket, which has already checked capability.TicketClose. The auto-close scheduler does not call it: it calls AutoClose, which shares the same body (close)." The code follows the comment (rule 13). Later in the same DESIGN passage the sweep is said to close each ticket "through the same code path as `Close`".
