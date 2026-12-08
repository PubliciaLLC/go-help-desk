---
title: Runtime and processes
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/cmd/server/**
  - backend/internal/ui/**
  - backend/internal/database/migrate.go
  - backend/internal/database/db.go
  - backend/Dockerfile
  - docker/**
design_sections:
  - Tech Stack
  - Breach Evaluation
  - Ticket Lifecycle
migrations: []
openapi_tags: []
aliases: [startup order, goroutines, shutdown, deployment view]
---
# Runtime and processes

The product ships as one container image whose entrypoint is one statically linked Go binary, `/app/server`. Started with no argument, the binary is the server: it loads its configuration from the environment, migrates the database, wires every store and service by hand, starts its background goroutines and serves HTTP on one port until it receives SIGINT or SIGTERM. Started with one of three subcommand names, it runs an operator command against the database and exits. This note gives the start-up order, every goroutine with its interval and stop condition, shutdown, the image build and the compose deployment. A rebuilder who follows it gets a process that behaves the same from outside.

**Spec:** `DESIGN.md`, sections "Tech Stack", "Breach Evaluation" and "Ticket Lifecycle" (auto-close scheduling). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the binary's command line, `run()`'s start-up order, every goroutine `run()` starts, shutdown, the frontend embedding, the Dockerfile stages and the compose services as runtime processes.
Out: what each background job does to the data in detail ([[background-jobs]]); each environment variable ([[env-vars]], [[configuration-loading]]); each subcommand's procedure ([[cli-subcommands]]); compose files and profiles as an operator reads them ([[docker-and-compose]]); the outbox in detail ([[events-and-outbox]]).

## Concepts

- [[glossary#Migration]]: an embedded SQL file applied at start.
- [[glossary#Outbox]]: the queue the outbox worker drains.
- [[glossary#Setting]]: a value in the `settings` table, read live; several goroutines read one per tick.
- [[glossary#Provenance]]: the "door" stamped on audit entries; every scheduled job runs with the door `system`.
- [[glossary#SLA]]: the breach sweep is one of the goroutines.

## Data

| Table | Role here | Data note |
|---|---|---|
| `schema_migrations` | golang-migrate's version row, read and written at start | [[migration-history]] |
| `instance_secrets` | the generated JWT signing key when `JWT_SECRET` is unset or short | [[data-instance-and-misc]] |
| `sessions` | expired rows deleted hourly | [[data-identity-and-sessions]] |
| `guest_access_tokens` | expired rows deleted hourly | [[data-instance-and-misc]] |
| `notification_outbox` | claimed and settled by the outbox worker; failed rows older than 30 days deleted hourly | [[data-notifications]] |
| `rate_limit_counters` | expired rows deleted every 5 minutes | [[data-instance-and-misc]] |
| `oauth_authorization_requests`, `oauth_tokens`, `oauth_grants`, `oauth_public_clients` | expired rows deleted every 10 minutes | [[data-mcp-connections]] |
| `audit_log` | rows older than the retention window deleted daily, when retention is on | [[data-audit]] |
| `tickets`, `sla_records` | written by the auto-close and SLA sweeps | [[data-tickets]], [[data-sla]] |

## Rules

### Command line

1. The binary refuses any first argument that is not `reset-factors`, `unlock` or `prepare-reply-search`: it prints what it accepts to stderr and exits with code 2 before anything else runs, and adds a hint when the argument starts with `/` (someone repeated the entrypoint). (src: backend/cmd/server/args.go#serverArgsProblem) (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
2. `reset-factors <email>` and `unlock <email>` load the full configuration, open their own pool, do their work, and exit 0 or 1; neither runs migrations nor starts a server. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock)
3. `prepare-reply-search [--progress-interval 30s] [--maintenance-work-mem 1GB] [--batch-size 1000]` reads only `DATABASE_URL`, is interruptible by SIGINT or SIGTERM, resumes where it stopped, and exits with its own code: 0 when reply search is ready (or on `--help`), 1 on a failure, an interrupt or an unset `DATABASE_URL`, 2 on bad arguments, and 3 when another run holds the lock (nothing is done). (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL)
4. With no argument the binary runs the server; any error `run()` returns is logged at ERROR as `fatal` and the process exits with code 1. (src: backend/cmd/server/main.go#main)

### Start-up order (the server)

5. `run()` performs steps S1 to S19 below in this order; a step marked "fatal" returns an error and the process exits 1. (src: backend/cmd/server/main.go#run)

| Step | What happens |
|---|---|
| S1 | Install a context cancelled by SIGINT or SIGTERM. |
| S2 | Load configuration from the environment (fatal on a missing required variable or a failed validation; see [[configuration-loading]]). |
| S3 | Install a JSON `slog` handler on stdout at `LOG_LEVEL`; an unparsable level is logged as a warning and becomes `info`. |
| S4 | Log a notice if `APP_ENV` is present (it has no effect). |
| S5 | Check that `ATTACHMENT_DIR` is writable; if not, log a warning (uploads answer 503 until it is fixed; no restart needed). |
| S6 | Log an ERROR naming every secret that is a published example value. |
| S7 | Run all pending migrations from the embedded files (fatal), and log "database migrated from N to M" or "database schema at N, no migrations needed". |
| S8 | Open a `pgxpool` pool and ping it (fatal); wrap it as a `*sql.DB` for the sqlc queries. |
| S9 | Resolve the JWT signing key (fatal on error): a `JWT_SECRET` of 32 bytes or more is used; a shorter or unset one, or a published example, is replaced by a random 32-byte key stored once in the database and reused on every later start. The key is used base64-encoded (raw standard encoding), stored under the name `jwt_signing` in `instance_secrets`. |
| S10 | Build every store, then the domain services; log a WARN when no scanner address is configured (nothing is logged when one is, except an INFO about emulation on arm64); if `SLA_ENABLED=true`, set the `sla_enabled` setting on (fatal on error; the variable never turns it off). |
| S11 | Build the email dispatcher (fatal on error), warn about any saved email template that no longer validates, and log whether email is configured; build the webhook and outbox dispatchers. |
| S12 | Build the registration, password-reset and plugin services, the transaction runner, the ticket service and the SLA sweeper; load the system statuses (fatal). |
| S13 | Register `auth.SessionData` with `gob`, derive the session cookie keys from `SESSION_SECRET` (fatal if it is shorter than 32 bytes) and build the server-side session store: cookie path `/`, 7-day lifetime, `HttpOnly`, `SameSite=Lax`, `Secure` when `BASE_URL` is https. The store is given the database pool (`WithDB`), which its session-id rotation transactions begin on. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/sessionstore/sessionstore.go#Store.WithDB) |
| S14 | Configure passkeys from `BASE_URL` (an unusable value turns passkeys off with a warning) and the MCP connection service with the issuer derived from `BASE_URL`. |
| S15 | Build the HTTP `Server` (which builds the router, every rate limiter and the origin guard), then load SAML and OIDC (a failure is a warning, never fatal). |
| S16 | Build the MCP server, wrap it in `ProtectMCP`, and build the root mux with the SPA handler. |
| S17 | Build the outbox senders and refuse to start if the `verification` channel is not queued or any queued channel has no sender (fatal). |
| S18 | Start the background goroutines listed in rule 7. Then log the OAuth connections notice (what the OAuth rate limits and pending-request caps are keyed by, when connections are on; `LogConnectionsNotice`) and one INFO line when audit retention is not "keep forever" (`emitAuditRetentionLog`). |
| S19 | Build `http.Server` on `:HTTP_PORT` with ReadTimeout 15 s, WriteTimeout 30 s, IdleTimeout 120 s; start the shutdown watcher; log the one accepted browser origin; log "go-help-desk listening"; serve. A listen failure other than shutdown (for example, the port in use) returns `http server: ...` and the process exits 1. |

6. Migrations run before the pool opens and are safe when several replicas start at once: golang-migrate holds an advisory lock, and a replica that found nothing to do reports "no migrations needed" even if another replica migrated meanwhile. (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo)

### Background goroutines

7. `run()` starts exactly these goroutines; all of them but the shutdown watcher run on one scheduler context derived from the signal context and stamped with the audit door `system`, and each returns when that context is cancelled. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#schedulerContext) (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot)

| # | Goroutine | First run | Interval | What it does | Stops when |
|---|---|---|---|---|---|
| G1 | Outbox worker | at once | drains batches until one is short, then waits for a wake signal or a 5-second poll; hourly cleanup | claims up to 4 rows with a 10-minute lease, sends each with a 1-minute timeout, at most 8 attempts; deletes failed rows older than 30 days every hour. At start the batch is lowered, with a WARN, when it cannot fit the lease at the send timeout plus the channel overrun per row (`safeBatch`); a failed row waits 30 seconds before its next attempt, doubling to at most an hour (`defaultBackoff`) | scheduler context done |
| G2 | Update check | at once | hourly tick | asks the release feed only when `update_check_enabled` is on and 7 days have passed since the last request | scheduler context done |
| G3 | Reply search preparer | at once | retries after 30 s, doubling to at most 10 minutes on repeated failure | fills the reply search column for replies older than migration 000062 and builds its indexes; returns when done (at once on a prepared database). When another replica holds the lock, it looks again after the plain 30 seconds, without doubling | done, or scheduler context done |
| G4 | Hourly housekeeping | 1 hour after start | 1 hour | in order: refresh SAML IdP metadata; delete expired guest tokens; delete expired sessions (a session-sweep failure skips to the next tick) | scheduler context done |
| G5 | SLA breach sweep | 1 minute after start | 1 minute | if `sla_enabled` is on (read each tick; a failed read skips the tick), stamps breaches; `sla_alerts_enabled` read each tick decides whether alerts are raised | scheduler context done |
| G6 | Auto-close | 5 minutes after start | 5 minutes | closes Resolved tickets past `reopen_window_days` (read each tick), at most 500 per tick; a failed pass logs a WARN and the next tick runs | scheduler context done |
| G7 | Rate-limit counter sweep | 5 minutes after start | 5 minutes | deletes rate-limit counters whose window has ended; a failed pass logs a WARN and the next tick runs | scheduler context done |
| G8 | MCP connection cleanup | 10 minutes after start | 10 minutes, each pass cut off after 2 minutes | deletes authorisation requests older than a day, expired tokens, dead connections and unused clients; each failure logged on its own | scheduler context done |
| G9 | Audit retention | 2 minutes after start | 24 hours | when `audit_retention_days` (read each run) is above 0, deletes audit entries older than that many days | scheduler context done |
| G10 | Shutdown watcher | at once | once | on signal, calls `http.Server.Shutdown` with a 15-second timeout | after Shutdown returns |

8. The SLA sweep interval is 1 minute and is not configurable; the goroutine always starts and decides on each tick, from the live setting, whether to sweep. (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/cmd/server/main.go#runSLASweepTick) (spec: DESIGN.md, section "Breach Evaluation") (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled)
9. The auto-close sweep runs every 5 minutes with a batch of 500 and reads the reopen window at each tick. (src: backend/cmd/server/main.go#autoCloseBatch) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (spec: DESIGN.md, section "Ticket Lifecycle")
10. The audit retention sweep first runs 2 minutes after start, then every 24 hours, and does nothing while the retention is 0 ("keep forever"). (src: backend/cmd/server/auditretention.go#runAuditRetention) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever)
11. MCP connection cleanup runs every 10 minutes, not at start, and each pass gets at most 2 minutes. (src: backend/cmd/server/main.go#runConnectionCleanup) (src: backend/cmd/server/main.go#connectionCleanupEvery) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline)
12. The outbox worker is woken at once by every commit that queued a row in this process (the transaction runner and the dispatchers call `Wake`), and otherwise polls every 5 seconds, so another replica's rows are picked up within 5 seconds. (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)

### Shutdown

13. On SIGINT or SIGTERM the signal context is cancelled: every scheduler goroutine returns at its next select, and the shutdown watcher calls `Shutdown` with 15 seconds for in-flight requests; `run()` then returns Shutdown's error. Nothing waits for the scheduler goroutines to finish. A second SIGINT or SIGTERM during the drain is ignored (the signal context's `stop` is deferred), so the process can take the full 15 seconds. When `run()` returns, its deferred calls cancel the scheduler and close the database pool, while a goroutine may still be using it. (src: backend/cmd/server/main.go#run)
14. Outbox rows still queued at shutdown stay queued and are sent after the next start; the worker settles a row it has sent on a context that shutdown does not cancel. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/outbox.go#Worker.Run)

### Image and embedding

15. The SPA is embedded in the binary: `backend/internal/ui` embeds its `dist` directory with `go:embed`, and the build copies the frontend's `dist` there before compiling; the repository holds only a placeholder `index.html` so a fresh checkout compiles. (src: backend/internal/ui/ui.go#FS) (src: backend/Dockerfile:69)
16. The image is built in three stages: `node:24-alpine` runs `npm ci` and `npm run build` (`tsc -b && vite build`) on the build platform; `golang:1.27-alpine` cross-compiles `./cmd/server` with `CGO_ENABLED=0` and `-trimpath` and fails the build if the binary's architecture differs from the target; `alpine:3.23.5` with only `ca-certificates` holds `/app/server`. (src: backend/Dockerfile:44) (src: backend/Dockerfile:59) (src: backend/Dockerfile:84) (src: backend/Dockerfile:104)
17. The runtime image runs as user `ghd`, uid 100, gid 101 (pinned, because existing attachment directories are owned by those numbers), with `/data/attachments` owned by that user, exposes port 8080, and has `ENTRYPOINT ["/app/server"]`. (src: backend/Dockerfile:134) (src: backend/Dockerfile:139) (src: backend/Dockerfile:145)

### Compose deployment

18. The default compose file runs `db` (`postgres:17-alpine`, published only on `127.0.0.1:5432`, data in `./data/postgres`, health check `pg_isready`), `attachments-init` (the app image as root, no network, capabilities `CHOWN` and `DAC_READ_SEARCH` only, which makes `./data/attachments` owned by 100:101 and exits), and `app` (published on `8080:8080`, starts after `db` is healthy and `attachments-init` completed). (src: docker/docker-compose.yml:8) (src: docker/docker-compose.yml:60) (src: docker/docker-compose.yml:113) (src: docker/docker-compose.yml:130)
19. ClamAV is a fourth service, `clamav`, only under the compose profile `antivirus`; it sits on a separate `antivirus` network that `app` joins and `db` does not. (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:193)
20. `app` refuses to start under compose without `SESSION_SECRET` (compose's `${VAR:?}`); `JWT_SECRET` may be empty. (src: docker/docker-compose.yml:149) (src: docker/docker-compose.yml:152)
21. The test database is a separate compose file with one service, `testdb`, on `127.0.0.1` at port `${GHD_TEST_PORT:-5433}` (5433 unless `GHD_TEST_PORT` is set), with its data in tmpfs. (src: docker/docker-compose.test.yml:24) (src: docker/docker-compose.test.yml:39)

## Edge cases

1. `docker run <image> /app/server prepare-reply-search`: the server is not started; exit 2 with a hint to leave `/app/server` out. (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
2. The outbox queues a channel that has no sender, or does not queue `verification`: the server refuses to start. (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
3. `JWT_SECRET` is a published example value: it is ignored, a stored generated key is used, and the log says so. (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns)
4. An administrator turns SLA on in Settings with `SLA_ENABLED` unset: the sweep runs from the next tick without a restart. (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar)
5. One MCP cleanup statement fails: the others still run and each failure is logged on its own line. (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_LogsEachWrappedError)
6. `BASE_URL` has no usable origin: the server starts and logs a WARN that every request carrying an `Origin` header will be refused. (test: backend/cmd/server/originline_test.go#TestEmitOriginLine)

## Flows

```mermaid
flowchart TB
    subgraph host["Docker host"]
        subgraph netb["network: backend"]
            db[("db: postgres:17-alpine")]
        end
        subgraph neta["network: antivirus"]
            clam["clamav (profile antivirus)"]
        end
        init["attachments-init: runs once, network none"]
        app["app: /app/server, port 8080"]
        vpg[("./data/postgres")]
        vatt[("./data/attachments")]
        vclam[("./data/clamav")]
    end
    user["Operator's port 8080 or reverse proxy"] --> app
    app --> db
    app -.->|"only if a scanner address is set"| clam
    db --- vpg
    app --- vatt
    init --- vatt
    clam --- vclam
    init -->|"completed before app starts"| app
```

Deployment view of the default compose file. `app` is on both networks; `db` and `clamav` share none. (src: docker/docker-compose.yml:1) (src: docker/docker-compose.yml:113)

```mermaid
sequenceDiagram
    participant M as main
    participant R as run()
    participant DB as PostgreSQL
    participant G as goroutines
    participant H as http.Server
    M->>M: refuse unknown argument (exit 2)
    M->>R: no subcommand
    R->>R: config.Load, logger, warnings
    R->>DB: migrate (advisory lock)
    R->>DB: open pool, ping
    R->>DB: resolve JWT key
    R->>R: stores, services, Server, MCP, root mux
    R->>R: check outbox wiring
    R->>G: start G1..G10
    R->>H: ListenAndServe
    Note over R,H: SIGINT or SIGTERM
    G-->>G: return at next select
    H->>H: Shutdown, 15 s
    H-->>R: ErrServerClosed
    R-->>M: Shutdown's error (exit 0 or 1)
```

Start-up and shutdown order. (src: backend/cmd/server/main.go#run)

## Interfaces

### REST

Not applicable: this note describes the process. Routes are in [[route-map]].

### MCP tools

Not applicable.

### UI

The SPA's build is `frontend/` (`npm run build`); it is served by the SPA handler from the embedded files. See [[frontend-architecture]].

## Configuration

Read at start (see [[env-vars]]): `DATABASE_URL`, `HTTP_PORT`, `BASE_URL`, `SESSION_SECRET`, `JWT_SECRET`, `LOG_LEVEL`, `APP_ENV`, `ATTACHMENT_DIR`, `CLAMAV_ADDR`, `SLA_ENABLED`, `SMTP_*`, `TRUSTED_PROXIES`, `AUTH_RATE_LIMIT_PER_MINUTE`, `AUTH_THROTTLE_DELAY`, `ACTOR_RATE_LIMIT_PER_MINUTE`, `OAUTH_RATE_LIMIT_PER_MINUTE`, `SETUP_TOKEN`, and `GHD_ALLOW_ZERO_AUTH_THROTTLE` (a test-only switch: `1` allows a zero auth throttle; it is not documented for operators; `config.Load` reads it).

Read live by the goroutines (see [[settings-keys]]): `sla_enabled`, `sla_alerts_enabled`, `reopen_window_days`, `audit_retention_days`, `update_check_enabled`. None of the intervals in rule 7 is a setting.

## Events and audit

- The SLA sweep and auto-close raise ticket events through the transaction runner, which writes the outbox rows in the same transaction; see [[events-and-outbox]].
- Every audit entry a scheduled job writes carries the door `system`. (src: backend/cmd/server/main.go#schedulerContext)

## Security notes

- An unknown argument never starts the server, because a started server migrates the database, which can make an older release unable to start against it. (src: backend/cmd/server/args.go#serverArgsProblem)
- The runtime image holds only `ca-certificates` besides the binary. (src: backend/Dockerfile:122) The binary never shells out: no non-test Go file in the module imports `os/exec` (established by searching the source, not by one symbol).
- The database port is published on loopback only. (src: docker/docker-compose.yml:22)

## Tests that pin it

- `backend/cmd/server/args_test.go#TestServerArgsProblem`, `#TestMainRefusesAStrayArgument`: the command line.
- `backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring`, `#TestOutboxSenderMap`: the outbox start-up check.
- `backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled`: the SLA tick gate.
- `backend/cmd/server/auditretention_test.go#TestRunAuditRetention_ThenKeepsSweepingOnTheTicker`: audit retention timing.
- `backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext`: cleanup timing and stop.
- `backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot`: scheduled jobs are stamped `system`.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo`: concurrent migration.

## Rebuild checklist

- [ ] C1 tables touched at start and by each goroutine listed
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 environment variables and live settings listed
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit door listed
- [ ] C7 n/a: the UI is embedded, not described here
- [ ] C8 pinning tests named
- [ ] C9 n/a: no ADR decides this
- [ ] C10 open questions flagged
- [ ] C11 start-up order, intervals and stop conditions stated here
- [ ] Architecture: every goroutine started by `main` is listed with its stop condition (rule 7)
- [ ] A rebuild refuses unknown arguments with exit 2, migrates before serving, starts G1 to G10 with the intervals above, and on SIGTERM stops accepting requests and exits within about 15 seconds.

## Open questions

> [!question] `http.Server` has a 30-second WriteTimeout, and only the attachment handlers extend their own write deadline. An SSE stream on `/mcp/sse` is a long-lived response; whether the connection is cut 30 seconds after the stream opens was not tested here. (src: backend/cmd/server/main.go#run) (src: backend/internal/mcp/server.go#Server.Handler)

> [!question] The scheduler goroutines are not joined on shutdown: `run()` returns as soon as `Shutdown` returns, so a sweep in the middle of a transaction is cut off when the process exits (the transaction rolls back). Is that intended, or should shutdown wait for them? (src: backend/cmd/server/main.go#run)
