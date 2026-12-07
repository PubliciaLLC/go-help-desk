---
title: Runtime and processes review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Runtime and processes review

Accuracy review of [[runtime-and-processes]] at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 25 claims checked: 23 true, 0 wrong, 2 imprecise, 0 unverifiable. The goroutine list, every interval, the start-up order and the shutdown sequence were re-derived from `backend/cmd/server/main.go#run` and match. The fixes are one loose step in the start-up table, one citation that does not support its sentence, and a short list of omissions.

## Goroutine list, re-derived

`grep` for every `go` statement outside tests finds 13. Ten are in `run()` and are exactly G1 to G10. The other three are not started at boot: one in `cmd/server/prepare_reply_search.go` (the subcommand's progress reporter), one per passkey sign-in in `internal/server/handler_passkeys.go`, and one per hook in the unqueued legacy path of `internal/server/notify/webhook.go#WebhookDispatcher.Dispatch`. `server.New`, `InitSAML`, `InitOIDC` and the rate limiters start none. So "exactly these" holds.

| # | Note says | Code | Verdict |
|---|---|---|---|
| G1 | at once; drain until a short batch; wake or 5 s poll; hourly cleanup; batch 4, lease 10 min, send 1 min, 8 attempts, failed rows kept 30 days | `notify/outbox.go#NewWorker`: `Poll 5s`, `Batch 4`, `Lease 10m`, `SendTimeout 1m`, `MaxAttempts 8`, `KeepFailed 30*24h`; `#Worker.Run` cleanup ticker `time.Hour` | TRUE |
| G2 | at once, hourly tick, 7 days, only when the setting is on | `updatecheck.go#Checker.Run` checks before the first select; ticker `time.Hour`; `Interval` 7 days | TRUE |
| G3 | at once; retry 30 s doubling to 10 min; returns when done | `replyindex.go` defaults `Retry 30s`, `MaxRetry 10m`; `#Preparer.Run`, `#NextRetry` | TRUE |
| G4 | first run after 1 hour; SAML refresh, guest tokens, sessions, in that order | ticker `time.Hour`; `RefreshSAML`, `SweepExpiredGuestTokens`, `sessionStore.DeleteExpired` in that order | TRUE |
| G5 | 1 minute; `sla_enabled` read per tick, failed read skips; `sla_alerts_enabled` per tick | `slaSweepInterval = time.Minute`; `runSLASweepTick`; `sweepSLA(ctx, adminSvc.SLAAlertsEnabled, ...)` | TRUE |
| G6 | 5 minutes; `reopen_window_days` per tick; at most 500 | ticker `5 * time.Minute`; `autoCloseBatch = 500`; `ticket/service.go#Service.AutoClose` lists one page of `limit` | TRUE |
| G7 | 5 minutes | ticker `5 * time.Minute`; `rateLimitStore.DeleteExpired` | TRUE |
| G8 | 10 minutes, not at start, 2 minutes per pass, each failure logged alone | `connectionCleanupEvery = 10m`, `connectionCleanupTimeout = 2m`; `runConnectionCleanup`; `connection/grants.go#Service.Cleanup` | TRUE |
| G9 | 2 minutes after start, then 24 hours; nothing at retention 0 | `auditRetentionFirstRun = 2m`, `auditRetentionEvery = 24h`; `runAuditRetention` | TRUE |
| G10 | on signal, `Shutdown` with 15 s | the last `go func` in `run` | TRUE |

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Unknown first argument: message on stderr, exit 2, hint when it starts with `/` (Rules 1) | TRUE | `args.go#serverArgsProblem`; `main.go#main` | none |
| 2 | `reset-factors` and `unlock` load the full configuration, open a pool, run no migration (Rules 2) | TRUE | `resetfactors.go#resetFactors` and `unlock.go#unlock` call `config.Load` and `database.New` only | none |
| 3 | `prepare-reply-search` flags and defaults (30s, 1GB, 1000); only `DATABASE_URL`; interruptible; own exit code (Rules 3) | TRUE | `prepare_reply_search.go#parsePrepareReplySearchFlags`, `#prepareReplySearchCommand`; `main` wraps it in `signal.NotifyContext` | State the codes: 0 done or `--help`, 1 failure or no `DATABASE_URL`, 2 bad arguments, 3 another run holds the lock |
| 4 | `run()` error is logged at ERROR as `fatal`, exit 1 (Rules 4) | TRUE | `main.go#main` | none |
| 5 | Order S1 to S19 (Rules 5) | TRUE | Read `run` top to bottom; every step is in the stated order | See claims 6 and gaps 1, 2 |
| 6 | S10 "log whether attachment scanning is on" | IMPRECISE | `main.go#emitScanWarning` logs WARN when scanning is off. When it is on it logs nothing, except one INFO on `arm64` | Old: `log whether attachment scanning is on`. New: `log a WARN when no scanner address is configured (nothing is logged when one is, except an INFO about emulation on arm64)` |
| 7 | S9 JWT key: 32 bytes or more used as is; shorter, unset or example replaced by a random 32-byte key stored once (Rules 5) | TRUE | `jwtsecret.go#resolveJWTSecret`; `domain/auth/jwtsecret.go#ResolveJWTSecret` (`InsertIfAbsent` then `Get`) | Rebuilder detail missing: the stored key is used base64-encoded (raw standard encoding), row name `jwt_signing` |
| 8 | S13 session store: path `/`, 7 days, `HttpOnly`, `SameSite=Lax`, `Secure` on https; fatal under 32 bytes (Rules 5) | TRUE | `run` (`MaxAge: 86400 * 7`); `domain/auth/sessionkeys.go#DeriveSessionKeys` | none |
| 9 | S17 outbox wiring check (Rules 5, Edge cases 2) | TRUE | `outbox_wiring.go#checkOutboxWiring` | none |
| 10 | S19 timeouts 15 s, 30 s, 120 s; watcher, origin line, "listening", serve (Rules 5) | TRUE | `run`, the `http.Server` literal and the lines after it | none |
| 11 | Migrations take an advisory lock; a replica that did nothing says "no migrations needed" (Rules 6) | TRUE | `database/migrate.go#MigrateReport` sets `from = to` on `ErrNoChange`; `#Migration.String` | none |
| 12 | Exactly G1 to G10; all but the watcher on one scheduler context stamped `system` (Rules 7) | TRUE | See the table above; `main.go#schedulerContext` | none |
| 13 | Outbox worker woken by every commit that queued a row; else 5 s poll (Rules 12) | TRUE | `txrunner.go#Runner.runOnce` calls `wake` when `queued`; the dispatchers' `Wake` closures in `run` | none |
| 14 | Shutdown: context cancelled, goroutines return at next select, `Shutdown` 15 s, `run` returns its error, nothing joins the goroutines (Rules 13) | TRUE | `run`: `ListenAndServe` returns `ErrServerClosed`, then `return <-shutdownDone` | none |
| 15 | Queued rows stay queued; a sent row is settled on an uncancelled context (Rules 14) | TRUE | `notify/outbox.go#Worker.deliver`: `settle := context.WithoutCancel(ctx)` | none |
| 16 | SPA embedded from `internal/ui/dist`; build copies the frontend `dist`; placeholder `index.html` (Rules 15) | TRUE | `internal/ui/ui.go` (`go:embed dist`); `backend/Dockerfile` line 69; `internal/ui/dist` holds only `index.html` | none |
| 17 | Three stages, images, `CGO_ENABLED=0`, `-trimpath`, architecture check (Rules 16) | TRUE | `backend/Dockerfile` lines 44, 59, 80 to 96, 104 | none |
| 18 | User `ghd` 100:101, `/data/attachments`, port 8080, entrypoint (Rules 17) | TRUE | `backend/Dockerfile` lines 134 to 145 | none |
| 19 | Compose `db`, `attachments-init`, `app` as described (Rules 18) | TRUE | `docker/docker-compose.yml` lines 8 to 31, 60 to 111, 113 to 136 | none |
| 20 | `clamav` only under profile `antivirus`, on its own network (Rules 19) | TRUE | lines 33 to 58, 191 to 193 | none |
| 21 | `SESSION_SECRET` required by compose, `JWT_SECRET` may be empty (Rules 20) | TRUE | lines 149, 152 | none |
| 22 | Test compose: `testdb` on `127.0.0.1:5433`, tmpfs (Rules 21) | TRUE | `docker/docker-compose.test.yml` lines 24, 39, 43 | The port is `${GHD_TEST_PORT:-5433}`; say it is the default |
| 23 | "the binary never shells out", cited to `backend/Dockerfile:122` (Security notes) | IMPRECISE (citation) | The fact is true: no non-test Go file imports `os/exec`. The cited line is `RUN apk add --no-cache ca-certificates`, which supports only the first half of the sentence | Keep the citation for the image contents; for "never shells out" say how it was established (no `os/exec` import outside tests) since no single symbol proves it |
| 24 | The database port is published on loopback only (Security notes) | TRUE | `docker/docker-compose.yml` line 22 | none |
| 25 | An unknown argument never starts the server because a started server migrates (Security notes) | TRUE | `args.go#serverArgsProblem` doc comment and `main` order | none |

## Gaps a rebuilder would have to guess

1. Two start-up log steps are missing from the S table, both between S18 and S19: `srv.LogConnectionsNotice` (what the OAuth rate limits are keyed by, when connections are on) and `emitAuditRetentionLog` (one INFO when retention is not "forever").
2. `ListenAndServe` failing for a reason other than shutdown (port in use) returns `http server: ...` and exits 1. Not stated.
3. G1: the worker lowers its batch at start if `Batch * (SendTimeout + ChannelOverrun)` does not fit the lease (`#Worker.safeBatch`, `ChannelOverrun` 40 s), and retry back-off is 30 s doubling to 1 hour. Fine to defer to [[events-and-outbox]], but the row should say so.
4. G3: when another replica holds the preparation lock (no error, not done) the preparer looks again at the plain 30 s interval without doubling.
5. G4, G6, G7: what a failure does (a WARN line, loop continues) is stated for G4's session sweep only.
6. Configuration: `GHD_ALLOW_ZERO_AUTH_THROTTLE` is read by `config.Load` at start and is not in the list.
7. A second SIGINT or SIGTERM during the 15-second drain is ignored (the `NotifyContext` stop is deferred), so the process can take the full 15 seconds. Worth one sentence under Shutdown.
8. `pool.Close()` and the scheduler's cancel run as deferred calls when `run` returns; the note says nothing waits for the goroutines, which is right, but does not say the pool is closed under them.

## Diagram check

- Deployment diagram: services, networks and volumes match the compose file. The label `only if CLAMAV_ADDR set` is too narrow: the saved setting `attachment_scan_address` also turns scanning on and wins over the variable. New label: `only if a scanner address is set`.
- Start-up and shutdown sequence: matches `run`. `Shutdown's error (exit 0 or 1)` is right.

## Required fixes

1. S10 wording (claim 6).
2. Security notes, second bullet: split the citation (claim 23).
3. Deployment diagram label (above).
4. Add gaps 1, 2 and 6; the rest are recommended.

## Open questions in the note

Both are real. No code sets a write deadline for the SSE stream (only `handler_attachments.go` calls `SetWriteDeadline`), so the 30-second `WriteTimeout` question stands. The scheduler goroutines are not joined.

## What I could not check

- I ran no test; the cited tests were opened and their names and subjects match, but I did not execute them.
- Whether mcp-go's SSE server itself clears the write deadline was not traced into the dependency.
