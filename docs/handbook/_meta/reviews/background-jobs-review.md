---
title: Review of background-jobs
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Review of background-jobs

Accuracy review of the note `background-jobs` (folder `10-architecture`), read against
`backend/cmd/server/main.go` and each job's own code at the pinned commit. Reviewer: Fable.
The note was not edited.

## Summary verdict

**PASS.** 33 claims checked: 0 wrong, 1 imprecise, 0 unverifiable (3%).

Every goroutine `run` starts is in the table, with the right interval, first run and stop
condition. I listed every `go` statement in non-test code under `backend/cmd` and
`backend/internal`: ten in `run`, two in request handlers, and one in the
`prepare-reply-search` subcommand, which is not the server. The note has the ten and the two.
The fixes below are small and none of them changes what a rebuilder would build.

The checker reports 0 errors for this note.

## The jobs table, row by row

| # | Job | Interval in note | In code | First run in note | In code | Read each tick | Verdict |
|---|---|---|---|---|---|---|---|
| 1 | Outbox worker | poll 5 s or wake; cleanup hourly | `Poll: 5 * time.Second`; `time.NewTicker(time.Hour)` | at once | `RunOnce` before the first `select` | nothing | TRUE |
| 2 | Update check | hourly tick; request at most every 7 days | `time.NewTicker(time.Hour)`; `Interval = 7 * 24 * time.Hour` | at once | `c.Check(ctx)` before the first `select` | `update_check_enabled`, then the stored record | TRUE |
| 3 | Reply-search preparer | retry 30 s, doubling to 10 min | `Retry: 30 * time.Second`, `MaxRetry: 10 * time.Minute`, `NextRetry` doubles | at once | `Prepare` at loop top | nothing | TRUE |
| 4 | Hourly housekeeping | 1 hour | `time.NewTicker(time.Hour)` | 1 hour | ticker only | SAML settings (`readSAMLSettings`) | TRUE |
| 5 | SLA sweep | 1 minute | `slaSweepInterval = time.Minute` | 1 minute | ticker only | `sla_enabled`, then `sla_alerts_enabled` | TRUE |
| 6 | Auto-close | 5 minutes | `time.NewTicker(5 * time.Minute)` | 5 minutes | ticker only | `reopen_window_days` | TRUE |
| 7 | Rate-limit sweep | 5 minutes | `time.NewTicker(5 * time.Minute)` | 5 minutes | ticker only | nothing | TRUE |
| 8 | Connection cleanup | 10 minutes, pass cut at 2 minutes | `connectionCleanupEvery = 10 * time.Minute`, `connectionCleanupTimeout = 2 * time.Minute` | 10 minutes | ticker only | nothing | TRUE |
| 9 | Audit retention | 24 hours | `auditRetentionEvery = 24 * time.Hour` | 2 minutes | `auditRetentionFirstRun = 2 * time.Minute` | `audit_retention_days` | TRUE |
| 10 | Shutdown waiter | once | one goroutine waiting on `ctx.Done()` | on signal | same | nothing | TRUE |

## Claims

Rows 1 to 10 are the table above. The rest:

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 11 | One scheduler context from the signal context, stamped `via = system`; the request context is not stamped this way (rule 1) | TRUE | `schedulerContext`: `context.WithCancel(audit.WithProvenance(ctx, audit.Provenance{Via: audit.ViaSystem}))` | none |
| 12 | Every loop selects on the scheduler context and returns (rule 2) | TRUE | Each loop in `run`, `runConnectionCleanup`, `runAuditRetention`, `Worker.Run`, `Checker.Run`, `Preparer.Run` | none |
| 13 | Outbox: `FOR UPDATE SKIP LOCKED`, 10-minute lease, queued rows sent after the next start (rule 3) | TRUE | `backend/queries/outbox.sql:21`; `Lease: 10 * time.Minute` | none |
| 14 | SLA tick: skips when `sla_enabled` is off or unreadable; skips when `sla_alerts_enabled` is unreadable (rule 4) | TRUE | `runSLASweepTick`; the closure in `run` returns false on a read error; `sweepSLA` returns the error without sweeping | none |
| 15 | The SLA sweep is always started (rule 5) | TRUE | Comment and code in `run`; no test on `cfg.SLAEnabled` around the goroutine | none |
| 16 | One statement locks the current record, sets only NULL columns, reports what it newly set (rule 6) | TRUE | `backend/queries/sla.sql:277` `StampSLACrossings`; `sweepTicket` raises only when announcing | none |
| 17 | Auto-close: 5 minutes, fresh `reopen_window_days`, at most 500, system actor, one failure does not stop the rest (rule 7) | TRUE | `autoCloseBatch = 500`; `Service.AutoClose` joins per-ticket errors and continues | none |
| 18 | Each close locks the row and re-checks; a Closed ticket is skipped (rule 8) | TRUE | `Service.close`: `GetByIDForUpdate`, `eligible(t)`, `alreadyClosed` | none |
| 19 | Hourly order: SAML refresh, guest tokens, sessions; a failed guest-token sweep does not stop the session sweep (rule 9) | TRUE | The goroutine in `run`; `sessions.sql:96` `expires_at <= clock_timestamp()`; `guest_tokens.sql:59`, materialised CTE with `SKIP LOCKED` | Gap: the guest-token batch size is not stated. |
| 20 | Rate-limit sweep: batches of 5,000 until a short batch (rule 10) | TRUE | `ratelimitstore.SweepBatch = 5000`; `DeleteExpired` loop | none |
| 21 | Connection cleanup: four deletes whatever the others do; one log line per failure (rule 11) | TRUE | `connection.Service.Cleanup` (requests, tokens, connections, clients; `errors.Join`); `runConnectionCleanup` unwraps and logs each at WARN | none |
| 22 | Audit retention: 0 or less does nothing; batches of 5,000 with `SKIP LOCKED`; context checked between batches (rule 12) | TRUE | `runAuditRetention`: `days <= admin.AuditRetentionForever` (0); `purgeBatchSize = 5000`; `DeleteOlderThan` checks `ctx.Err()` at the top of each pass | Gap: the cutoff is `time.Now().AddDate(0, 0, -days)`, calendar days, not `days * 24h`. |
| 23 | "Audit retention runs 2 minutes after start and then every 24 hours" (rule 12) | IMPRECISE | The timer and the ticker both start at start, so the runs are at 2 minutes, 24 hours, 48 hours after start. The second run is 23 hours 58 minutes after the first, not 24 hours. | "runs 2 minutes after start, and at every 24 hours after start" |
| 24 | Update check: attempt time saved before the request, on a context shutdown cannot cancel (rule 13) | TRUE | `Checker.Check` saves `CheckedAt` then fetches; `save` uses `context.WithoutCancel` | Gap: a stored `checked_at` in the future (`since < 0`) is treated as due. |
| 25 | Reply-search: advisory lock for the whole pass; a replica without the lock looks again after 30 s (rule 14) | TRUE | `Preparer.Run`: `default: wait = p.Retry`; unlock is deferred on a detached context | none |
| 26 | Every other job takes no cross-replica lock (rule 15) | TRUE | No advisory lock in the other jobs' code paths | The only citation is `main.go#run`, which shows the absence of a lock only indirectly. Acceptable; the per-job rules carry the real evidence. |
| 27 | Shutdown: `Shutdown` with 15 seconds, `run` returns, nothing waits for jobs (rule 16) | TRUE | `context.WithTimeout(context.Background(), 15*time.Second)`; `return <-shutdownDone`; no `WaitGroup` | none |
| 28 | Two goroutines outlive a request (rule 17) | TRUE | `handler_passkeys.go` (`passkeyStore.Touch` on `context.WithoutCancel`); `notify/webhook.go` direct send when `d.queue == nil` | none |
| 29 | Update check failure logs at INFO and uses up the window (edge case 3) | TRUE | `Check`: "checking for a new release failed; will try again next week" at INFO, after the save | none |
| 30 | Unreadable record skips the tick (edge case 4) | TRUE | `Check`: `Load` error returns false | none |
| 31 | Shutdown diagram | TRUE | See below | none |
| 32 | Auto-close raises `ticket.closed` with `ticket.status_changed` (Events and audit) | TRUE | `Service.close` sets `ev.Kinds = s.statusKinds(oldStatusID, s.sys.closedID)`; `statusKinds` in `ticket/events.go` starts with `EventTicketStatusChanged` and appends `EventTicketClosed` for the Closed status | The bullet has no citation. Cite `statusKinds`. |
| 33 | Open questions 1 to 3 | TRUE | No lock in `updatecheck`; `AutoClose` calls `close`; `run` has no wait before `pool.Close` | All three are real; keep. |

## Gaps a rebuilder would have to guess

1. The HTTP server's own timeouts are constants in `run` and are in neither this note nor
   `configuration-loading`: read 15 s, write 30 s, idle 120 s. If the runtime note has them,
   link it.
2. The guest-token sweep's batch size (claim 19).
3. What each connection-cleanup statement deletes. The note says "four deletes"; the code
   comment has the rule for each: requests older than a day, tokens past expiry, connections
   past expiry or without a live refresh token for over an hour, clients nobody uses. The
   detail may belong to the MCP connections note; one line here would save a lookup.
4. `emitAuditRetentionLog` writes one INFO line at start when a window is set. Minor.
5. The SLA sweep logs one summary line per pass, and only when it stamped, announced or found
   a stale record. Minor.

## Diagram check

The shutdown sequence matches `run`: the signal cancels `ctx`; `sweepCtx` is a child, so the
job loops return at their next `select`; the waiter goroutine calls `Shutdown` with a
15-second timeout; `ListenAndServe` returns `http.ErrServerClosed`; `run` returns the
`Shutdown` result; the deferred `stopSweep` and `pool.Close` run. Nothing waits for the job
loops. Correct.

## Required fixes

1. Rule 12, old: "Audit retention runs 2 minutes after start and then every 24 hours".
   New: "Audit retention runs 2 minutes after start, and again at every 24 hours after start
   (a timer and a ticker that both begin at start)".
2. Events and audit: add a citation for the kinds auto-close raises (`statusKinds`).
3. Optional: add gaps 2 and 3 as one line each.

## What I could not check

- I did not run the cited tests.
- `srv.RefreshSAML` was checked only as far as its call to `readSAMLSettings`; that the
  refresh is "bounded by the metadata fetch timeout" is from a comment.
- The update check's request content ("one fixed request with no version or identifier") was
  checked only in `fetch`: a `GET` with `User-Agent: go-help-desk` and an `Accept` header.
