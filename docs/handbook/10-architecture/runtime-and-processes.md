---
title: Runtime and processes
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/**
  - backend/internal/ui/**
  - backend/internal/database/migrate.go
  - backend/internal/database/db.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/atreststore/ops.go
  - backend/internal/database/txrunner/txrunner.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/updatecheck/updatecheck.go
  - backend/internal/database/replyindex/replyindex.go
  - backend/Dockerfile
  - docker/**
design_sections:
  - Tech Stack
  - Breach Evaluation
  - Ticket Lifecycle
  - Secrets at rest (1.3.0)
  - Per-file size limit (#673)
migrations: []
openapi_tags: []
aliases: [startup order, goroutines, shutdown, deployment view]
---
# Runtime and processes

The product ships as one container image whose entrypoint is one statically linked Go binary, `/app/server`. Started with no argument, the binary is the server: it loads its configuration from the environment, derives the secrets key, migrates the database, checks the secrets stored in it, wires every store and service by hand, starts its background goroutines and serves HTTP on one port until it receives SIGINT or SIGTERM. Started with one of seven subcommand names, it runs an operator command against the database and exits. This note gives the start-up order, every goroutine with its interval and stop condition, how the runtime wires transactions, the outbox and error answers, shutdown, the image build and the compose deployment. A rebuilder who follows it gets a process that behaves the same from outside.

**Spec:** `DESIGN.md`, sections "Tech Stack", "Breach Evaluation", "Ticket Lifecycle" (auto-close scheduling) and "Secrets at rest (1.3.0)" (the start-up guard). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the binary's command line, `run()`'s start-up order, every goroutine `run()` starts, the wiring that ties the transaction runner, the outbox worker and the error answers together, the root mux and the HTTP timeouts, shutdown, the frontend embedding, the Dockerfile stages and the compose services as runtime processes.
Out: what each background job does to the data in detail ([[background-jobs]]); each environment variable ([[env-vars]], [[configuration-loading]]); each subcommand's procedure ([[cli-subcommands]]); the secrets-at-rest procedures ([[secrets-and-crypto]], [[pkg-atrest]]); compose files and profiles as an operator reads them ([[docker-and-compose]]); the outbox in detail ([[events-and-outbox]]); the transaction runner in detail ([[transactions-and-atomic]]); the error envelope ([[errors-and-envelope]]); the path of one request ([[request-lifecycle]]); package layering ([[layering-and-dependencies]]).

## Concepts

- [[glossary#Migration]]: an embedded SQL file applied at start.
- [[glossary#Outbox]]: the queue the outbox worker drains.
- [[glossary#Setting]]: a value in the `settings` table, read live; several goroutines read one per tick.
- [[glossary#Provenance]]: the "door" stamped on audit entries; every scheduled job runs with the door `system`, and the operator commands that write audit entries run with the door `cli`. See [[glossary#Door]].
- [[glossary#SLA]]: the breach sweep is one of the goroutines.
- **Scheduler context** (`sweepCtx` in `run`): the signal context, made cancellable and stamped with the door `system`; every goroutine but the shutdown watcher runs on it.
- **Secrets key**: the AES key derived from `SESSION_SECRET` that seals the secrets stored in the database. It is derived before the database is touched.
- **Server connection name**: the server's pool sets the Postgres `application_name` to `go-help-desk`, and operator commands set `go-help-desk-cli`; the secrets commands refuse while a connection named `go-help-desk` is open. (src: backend/internal/database/db.go#New) (src: backend/cmd/server/main.go#run) (src: backend/internal/database/atreststore/ops.go#begin)

## Data

| Table | Role here | Data note |
|---|---|---|
| `schema_migrations` | golang-migrate's version row, read and written at start | [[migration-history]] |
| `secret_key_check` | the canary that proves `SESSION_SECRET` opens the stored secrets; read and written at every start | [[data-instance-and-misc]] |
| `settings`, `webhook_configs`, `users` | the write-only setting secrets, the webhook signing secrets and the TOTP secrets that the start seals when found in clear | [[settings-keys]], [[data-identity-and-sessions]] |
| `audit_log` | one `secrets_sealed` entry (door `system`) when a start sealed legacy plaintext; rows older than the retention window deleted daily, when retention is on | [[data-audit]] |
| `instance_secrets` | the generated JWT signing key (name `jwt_signing`) when `JWT_SECRET` is unset, short or a published example | [[data-instance-and-misc]] |
| `sessions` | expired rows deleted hourly | [[data-identity-and-sessions]] |
| `guest_access_tokens` | expired rows deleted hourly (the links of copy recipients included: see [[copy-recipients]]) | [[data-instance-and-misc]] |
| `idempotency_keys` | rows older than 24 hours deleted hourly | [[data-tickets]] |
| `notification_outbox` | claimed and settled by the outbox worker; failed rows older than 30 days deleted hourly | [[data-notifications]] |
| `rate_limit_counters` | expired rows deleted every 5 minutes | [[data-instance-and-misc]] |
| `oauth_authorization_requests`, `oauth_tokens`, `oauth_grants`, `oauth_public_clients` | expired rows deleted every 10 minutes | [[data-mcp-connections]] |
| `tickets`, `sla_records` | written by the auto-close and SLA sweeps | [[data-tickets]], [[data-sla]] |
| `settings` | `sla_enabled` set on at start when `SLA_ENABLED=true`; `update_check_result` written by the update check | [[settings-keys]] |
| `ticket_replies` | the reply-search preparer fills `body_tsv` and builds its indexes | [[data-tickets]] |

## Rules

### Command line

1. The binary refuses any first argument that is not one of `reset-factors`, `unlock`, `prepare-reply-search`, `rotate-secrets`, `adopt-secrets-key`, `unseal-secrets` or `email-twins`: `main` prints `unknown argument "<arg>". The server takes no arguments, and these commands: reset-factors, unlock, prepare-reply-search, rotate-secrets, adopt-secrets-key, unseal-secrets, email-twins.` to stderr and exits with code 2 before anything else runs, adding a hint to leave `/app/server` out when the argument starts with `/` (someone repeated the entrypoint). Only the first argument is examined; names are case-sensitive. (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/args.go#serverSubcommands) (src: backend/cmd/server/main.go#main) (test: backend/cmd/server/args_test.go#TestServerArgsProblem) (test: backend/cmd/server/args_test.go#TestServerArgs_KnowsSecretsSubcommands) (test: backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand) (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
2. `main` handles each of the seven names before it calls `run()`, so no subcommand starts a server, a goroutine of `run()` or the migrations: outside `internal/database` itself and the test-support package `internal/testutil`, `run` is the only caller of `database.MigrateReport` or `database.Migrate` (a search of the non-test source). An error from `reset-factors`, a secrets command or `unlock` is logged at ERROR under the command's name and exits 1; success returns and exits 0. `email-twins` exits 2 on an error (logged at ERROR under its name), 1 when a live pair would stop the upgrade (rule 5a) and 0 otherwise. (src: backend/cmd/server/main.go#main) (src: backend/internal/database/migrate.go#MigrateReport)
3. `reset-factors <email>` and `unlock <email>` stamp the door `cli`, load the full configuration (`config.Load`), open their own pool named `go-help-desk-cli`, find the account by address (trimmed and lower-cased first; the stored address is lower case too since migration 000090, so a row stored in other capitals before the upgrade is found), do their work and exit. `reset-factors` clears every second factor from one account, its sessions and the TOTP failure lock (S-34: a kept lock refused the re-enrolment the reset exists for), and leaves the password and the disabled flag alone; `unlock` also clears whatever else keeps the owner out, prints a new one-time password to stdout (never to the log) and sets the account to change it at its next sign-in. Both run on `context.Background()`, not on a signal-cancelled context. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_ClearsEveryFactorAndNothingElse) (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt) (test: backend/cmd/server/provenance_test.go#TestAuditProvenance_CLIIsCLI) (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone) (test: backend/cmd/server/unlock_test.go#TestConsoleCommands_FindTheAccountInAnyCapitals)
4. `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets` take one flag, `--confirm`; without it each only reports what it would do (a dry run, exit 0). A second argument or an unknown flag is a usage error (`usage: /app/server <name> [--confirm]`, exit 1). They load the full configuration (so `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET` must be set), derive the key from `SESSION_SECRET`, open a pool named `go-help-desk-cli`, and each runs in one transaction under the start lock after a fence: if any other connection named `go-help-desk` is open to the database, the command stops and changes nothing. Only `rotate-secrets` reads `SESSION_SECRET_PREVIOUS` (with `os.Getenv`, outside `config.Load`); the server never reads it. The procedures are in [[cli-subcommands]] and [[secrets-and-crypto]]. (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/secrets.go#rotateSecrets) (src: backend/internal/database/atreststore/ops.go#begin) (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected)
5. `prepare-reply-search [--progress-interval 30s] [--maintenance-work-mem 1GB] [--batch-size 1000]` reads only `DATABASE_URL` (`config.Load` is not called), is interruptible by SIGINT or SIGTERM, applies the reply-search column and trigger without recording migration 000062, fills and indexes, resumes where it stopped, and exits with its own code: 0 when reply search is ready (or on `--help`), 1 on a failure, an interrupt or an unset `DATABASE_URL`, 2 on bad arguments, and 3 when another run holds the lock (nothing is done). (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnotherRunnerHoldsTheLock)
5a. `email-twins` is read-only and never migrates: it runs on the new image against the old database, before the upgrade. It loads the full configuration, opens a pool named `go-help-desk-cli`, and lists every row whose address equals another row's ignoring case, grouped by lower-cased address, ranked as migration 000090 ranks them (a live row first, then the exactly lower-case spelling, then a row SAML did not create, then the oldest, then the lower id), with its id, stored address, live or deleted state, role, creation date, whether SAML created it and what the migration will do with it: `keep`, `retire` (a deleted row after the first: its address becomes `deleted-<id>@invalid` and its SAML and OIDC subjects are cleared) or `BLOCKS UPGRADE` (a group with more than one live row, disabled counted as live). It ends with the number of groups and how many block, and warns when an address holds a character outside ASCII (Postgres `lower()` follows the database locale and Go's does not). It prints "no twins" when there are none. It exits 1 while a group blocks and 0 otherwise, so a script can gate the upgrade on it; the operator resolves a blocking pair by renaming one account or deleting the unwanted one in the running 1.2 or beta web UI, and nothing here chooses for them. The server's own migration step makes the same refusal itself (rule 11a). (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/emailtwins.go#twinRows) (src: backend/cmd/server/main.go#main) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_DeletedTwinsDoNotBlock) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_NoneExitsZero)
6. With no argument the binary runs the server; any error `run()` returns is logged at ERROR as `fatal` (with `slog.Error`, so the level is right whether or not the JSON handler is installed yet) and the process exits with code 1. (src: backend/cmd/server/main.go#main)
   > [!question] No test pins this.

### Start-up order (the server)

7. `run()` performs steps S1 to S26 below in this order. A step marked "fatal" returns an error, `main` logs it as `fatal` and the process exits 1. None of the goroutines of rule 17 has started before S23, so a fatal step before S23 leaves no job running. (src: backend/cmd/server/main.go#run)

| Step | What happens |
|---|---|
| S1 | Install a context cancelled by SIGINT or SIGTERM (`signal.NotifyContext`); `stop` is deferred. |
| S2 | Load configuration from the environment (`config.Load`; fatal as "loading config: ..." on a missing required variable or a failed validation; see [[configuration-loading]]). |
| S3 | Install a JSON `slog` handler on stdout at `LOG_LEVEL`. An unparsable level is logged as a WARN ("invalid LOG_LEVEL, defaulting to info") to the default handler, before the new one is installed, and becomes `info`. |
| S4 | Log an INFO notice, "APP_ENV is set but has no effect; it is ignored", when `APP_ENV` is present in the environment, whatever its value. |
| S5 | Probe `ATTACHMENT_DIR` (`server.CheckAttachmentDir`): create it and its `tickets` subdirectory if absent (mode 0700) and write then remove a scratch file in each. On failure, log a WARN ("ATTACHMENT_DIR is not writable: attachment uploads are disabled until it is fixed"); the server goes on, uploads answer 503 `attachments_unavailable` and each upload repeats the probe, so fixing the directory needs no restart. |
| S6 | Log an ERROR ("INSECURE CONFIGURATION: example secrets are in use") naming each secret that is an example or placeholder: `SESSION_SECRET` when `config.InsecureSecret` says so (empty, an exact published example, or containing `change-me`, `changeme`, `insecure`, `example` or `placeholder`), and `JWT_SECRET` only when it is 32 bytes or more, is not an exact published example (those are discarded at S11) and still looks like a placeholder. Values are never logged. |
| S7 | Derive the secrets key from `SESSION_SECRET` (`secretsKey`, `atrest.DeriveKey`); fatal as "deriving secrets key: SESSION_SECRET must be at least 32 characters" when it is shorter than 32 bytes. No database has been touched, so a refusal leaves the schema as it was. |
| S8 | Run all pending migrations from the embedded files (`database.MigrateReport` on the `DATABASE_URL` rewritten to the `pgx5://` scheme; fatal as "running migrations: ..."; an upgrade across 000090 first refuses two live accounts that share an address in other capitals, rule 11a), and log at INFO "database migrated from N to M" or "database schema at N, no migrations needed" with `from` and `to` attributes. |
| S9 | Open a `pgxpool` pool with `application_name` `go-help-desk` and ping it (fatal as "connecting to database: ..."); wrap it as a `*sql.DB` for the sqlc queries. The pool is closed by a deferred call. |
| S10 | Check the secrets at rest (`atreststore.Open`, fatal as "checking secrets at rest: ..."): see rule 14. Log what it found. |
| S11 | Resolve the JWT signing key (`resolveJWTSecret`; fatal as "resolving jwt signing key: ..."): see rule 15. |
| S12 | Build the stores: user, ticket, category, group, admin-settings, audit, SLA, auth (API keys, webhooks, OAuth clients), custom-field, registration, canned-response, reputation and rate-limit, and then the tag store (`tagstore.New(q)`, built at the head of the domain-services block). The user, admin-settings and auth stores are built `WithKey(atKey)`, so they seal and open stored secrets (rule 16). |
| S13 | Build the domain services (admin settings, user with the audit store and the password-expiry reader, category, group, tag, custom fields, canned responses, the SLA policy service). Log the attachment-scanning state: a WARN ("attachment scanning is OFF: no scanner address is configured") when neither the saved setting `attachment_scan_address` nor `CLAMAV_ADDR` holds an address (the setting wins), and an INFO about emulation when an address is set on arm64; nothing otherwise. |
| S14 | Build the SLA service the ticket service uses: always wired, never nil; a live gate reads the `sla_enabled` setting on every call and a logging wrapper reports what the ticket service would otherwise drop. If `SLA_ENABLED=true`, set the `sla_enabled` setting on (fatal as "pre-enabling SLA tracking: ..."); the variable never turns it off. |
| S15 | Build the email dispatcher (`notify.NewEmailDispatcher`; fatal as "initialising email dispatcher: ..."), attach the stored email templates, WARN about any saved template that no longer validates (it never blocks start), and log the email state: a WARN when exactly one of `SMTP_HOST` and `SMTP_FROM` is set, an INFO otherwise ("email enabled" or "email disabled: ..."). Build the outbox store, the webhook dispatcher with its queue, and the outbox dispatcher over the channels `email`, `webhook` and `verification`. |
| S16 | Build the registration service, the password-reset service and the plugin registry. |
| S17 | Build the transaction runner (over the same channel list), the ticket service, the SLA sweeper (`sla.NewService` with the runner), give the ticket service its live SLA toggle, connect the webhook dispatcher to the ticket service as its event source, and load the system statuses (`LoadSystemStatuses`; fatal as "loading system statuses: ..."). |
| S18 | Register `auth.SessionData` with `gob` (done here, not in an `init()`), derive the two session-cookie keys from `SESSION_SECRET` (`auth.DeriveSessionKeys`; fatal as "deriving session keys: ..." but unreachable after S7, which already enforced the same 32-byte minimum) and build the server-side session store: cookie path `/`, 7-day `MaxAge`, `HttpOnly`, `SameSite=Lax`, `Secure` when `BASE_URL` starts with `https://`. The store is given the pool (`WithDB`), which its session-id rotation transactions begin on. |
| S19 | Build the API-key lookup; configure passkeys from `BASE_URL` and the site name (an unusable `BASE_URL` turns passkeys off with a WARN, "passkeys unavailable: BASE_URL must be a domain name (or localhost) to use passkeys", and the reason is shown to administrators); build the MCP connection service with the issuer derived from `BASE_URL` (`server.Issuer`; empty when `BASE_URL` cannot be an issuer, in which case connections stay off whatever the setting says). |
| S20 | Build the HTTP `Server` (`server.New`: it also finishes wiring the ticket service, builds every rate limiter, the origin guard, the OAuth limiters and the router; see rule 13), hand it the secrets report from S10 for the security warnings, then load SAML (`InitSAML`: a failure is a WARN, "SAML middleware not loaded at startup") and OIDC (`InitOIDC`: a failure is a WARN, "OIDC initialization failed at startup"); neither is ever fatal. |
| S21 | Build the MCP server, wrap its handler in `ProtectMCP`, and build the root mux (`server.NewRootMux`) with the SPA handler. |
| S22 | Make the scheduler context (`schedulerContext`; its cancel is deferred). Build the outbox senders and refuse to start if the `verification` channel is not queued or any queued channel has no sender (`checkOutboxWiring`; fatal as "wiring the notification outbox: ..."). Build the outbox worker. |
| S23 | Start goroutines G1 to G8 of rule 17 in that order. |
| S24 | Log the MCP-connections notice when connections are on (what the OAuth rate limits and pending-request caps are keyed by; `LogConnectionsNotice`) and, unless audit retention is "keep forever", one INFO line saying so (`emitAuditRetentionLog`); then start G9. |
| S25 | Build `http.Server` on `:HTTP_PORT` with ReadTimeout 15 s, WriteTimeout 30 s, IdleTimeout 120 s and the root mux as its handler; start G10, the shutdown watcher. |
| S26 | Log the one accepted browser origin (an INFO), or a WARN when `BASE_URL` has no usable origin; log "go-help-desk listening" with the port; serve. A listen failure other than shutdown (for example, the port in use) returns `http server: ...` and the process exits 1. |

The table has 26 rows, S1 to S26 (counted by script). (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#emitOriginLine) (src: backend/cmd/server/main.go#emitScanWarning) (src: backend/cmd/server/main.go#appEnvNotice) (src: backend/cmd/server/passkeys.go#configurePasskeys) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/server/server.go#Server.InitSAML) (src: backend/internal/server/server.go#Server.InitOIDC) (src: backend/internal/server/connections.go#Server.LogConnectionsNotice) (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice) (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning) (test: backend/cmd/server/passkeys_test.go#TestConfigurePasskeys) (test: backend/cmd/server/originline_test.go#TestEmitOriginLine) (test: backend/cmd/server/auditretention_test.go#TestAuditRetentionStartupLog) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart)

8. The secrets key is derived before the migrations: a `SESSION_SECRET` under 32 bytes stops the start with no `schema_migrations` table created. (src: backend/cmd/server/main.go#secretsKey) (src: backend/cmd/server/main.go#run) (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength)
9. The rest of the order is load-bearing too: the migrations run before the pool is opened; the secrets-at-rest check runs before any store or listener, so a `SESSION_SECRET` that cannot open the stored secrets stops the start with nothing written; and no goroutine starts until the outbox wiring check has passed. (src: backend/cmd/server/main.go#run)
   > [!question] No test pins this.
10. Migrations are safe when several replicas start at once: golang-migrate holds an advisory lock, and a replica that found nothing to apply reports `From` equal to `To` ("no migrations needed") even if another replica migrated meanwhile. A dirty database (a failed or interrupted migration) is refused with golang-migrate's own error, which names the dirty state. (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo) (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase)
11. A build older than the schema refuses to start: when the database's version is higher than the highest embedded up migration, `MigrateReport` returns "database is at schema N, newer than the M this build knows: refusing to start on a schema from a newer release" before it applies anything. (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema) The test pins that a build that knows version 80 refuses a database at 81 and that the error names both numbers; it does not pin the rest of the wording.
11a. An upgrade across migration 000090 (from a schema below 90 to a build that knows 90 or more) first runs `refuseLiveEmailTwins`, on its own connection before golang-migrate marks anything: when `count` of the addresses held by more than one live account (deleted rows excluded, disabled counted as live, compared by `lower(email)`) is above 0, the start fails with "migration 000090: N email address(es) are held by more than one live account, differing only in capitals. Run \"server email-twins\" to list them, and see \"Email addresses ignore case\" in the 1.3.0 upgrade notes. Nothing was changed." and the schema stays at its old version, not dirty. A database with no `users` table passes (an empty database has no twins). The same test sits inside the migration as a belt for a runner that skips the Go step. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (src: backend/internal/database/migrate.go#emailLowerCaseVersion) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:22) (doc: docs/upgrade-notes-1.3.0.md, section "Email addresses ignore case (From 1.2)") (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_DeletedTwinsDoNotBlock) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_TwinCheckOnlyWhen090IsPending) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins)
12. The outbox worker does not exist until S22, but the dispatchers, the webhook queue and the transaction runner are built earlier, each with a wake function that calls `outboxWorker.Wake()` only when `outboxWorker` is non-nil (the variable is assigned at S22, after the server it needs for the send-time guest-link step exists). (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/outbox.go#Worker.Wake)
    > [!question] No test pins this.
13. `server.New` finishes wiring the ticket service that S17 built, so a rebuilder cannot treat that service as complete at S17: it hands it the closed-reopen-policy reader, the copy-recipient catalogue levels, the follow-up custom-field copier, the resolve gate for custom fields required to resolve (`SetResolveGate`, #603; only when the custom-field service exists), the user-email lookup and the copy-recipient dependencies (`SetCCDeps`, whose limiters `server.New` builds; the domain names them as the narrow `CCBudget` interface and does not import `internal/ratelimit`, see [[layering-and-dependencies]]). See [[copy-recipients]]. (src: backend/internal/server/server.go#New) (src: backend/internal/domain/ticket/service.go#Service.SetResolveGate) (src: backend/internal/domain/ticket/cc_service.go#CCDeps) (src: backend/internal/domain/ticket/cc_service.go#CCBudget)
    > [!question] No test pins this.

### Secrets at rest and the signing key

14. The at-rest check (`atreststore.Open`) runs in one transaction under the advisory lock 7706601, so replicas that start together write one canary. With no `secret_key_check` row it writes one; with a row under this key whose canary opens, it carries on; with a row naming another key and no stored value sealed under any other key, it re-keys the row (a WARN, "stored secrets key changed; no stored secrets were affected"); it refuses, writing nothing, when the check row is absent or names another key and a stored value is sealed under a key other than this one, or when the row names this key but its canary does not open. When the row names this key and its canary opens, a stored value sealed under another key does not stop the start: it is one of the sealed values that do not open (below). The key-mismatch refusal names the two key ids and the commands `rotate-secrets` and `adopt-secrets-key`, never a secret; the refusal for a canary that does not open names only `adopt-secrets-key` and no key id. It then seals every legacy plaintext secret (settings secrets, webhook signing secrets, TOTP secrets) and, when it sealed any, writes one `secrets_sealed` audit entry with the door `system`. Sealed values that do not open are reported, not fatal: they read as unset and `run` logs a WARN naming their locations. (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#foreignKeyID) (src: backend/internal/database/atreststore/open.go#mismatchError) (src: backend/internal/database/atreststore/ops.go#recordSealed) (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_NoCheckRowButForeignSealedValueRefuses) (test: backend/internal/database/atreststore/open_test.go#TestOpen_TamperedCanaryRefuses) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_ConcurrentFirstStartsWriteOneCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_SealingWritesAnAuditEntry) (test: backend/internal/database/atreststore/open_test.go#TestOpen_ReportCountsUnreadableAndPlaintext)
    > [!question] DESIGN.md, section "Secrets at rest (1.3.0)", Guard, lists these cases: "no check row: write the canary, seal all legacy plaintext, start; check row under this key and the canary opens: seal any plaintext left, start; check row under another key, and no stored value sealed under that key: re-key the canary, log a WARN, start (there is nothing to lose); check row under another key, with a value sealed under it, or a canary that does not open: **refuse to start**. Nothing is written. The message names the two key ids and the commands below, never a secret." The code, when there is no check row or the row names another key, calls `foreignKeyID` with this start's key id, and refuses if any stored value is sealed under a key other than this one. (a) With no check row and a value sealed under another key, the code refuses where the first case says "start". (b) With a row naming key A, a value sealed under a third key B and this start's key C, the code refuses, because `foreignKeyID` looks for any key other than C, where the third case says "re-key", since nothing is sealed under "that key" (A). This note does not decide which is right.

    `TestOpen_NoCheckRowButForeignSealedValueRefuses` and `TestOpen_RefusesTOTPSecretSealedUnderAnotherKey` pin case (a): no check row, a value sealed under another key, the start refused and nothing written. No test pins case (b), and no test pins that, under a row naming this key, a value sealed under another key is only reported as unreadable. (test: backend/internal/database/atreststore/open_test.go#TestOpen_NoCheckRowButForeignSealedValueRefuses) (test: backend/internal/database/atreststore/users_location_test.go#TestOpen_RefusesTOTPSecretSealedUnderAnotherKey)

    > [!question] The `Open` doc comment says: "Open checks the check row against key and, when nothing would be lost, brings the row up to date. It then seals every legacy plaintext secret. It runs in one transaction under an advisory lock. It refuses, and writes nothing, when the row does not open under key, or when a stored value is sealed under another key." The `sealLocations` comment says: "sealLocations seals each legacy plaintext secret under key and records each sealed value under key that does not open. Values sealed under another key never reach here: the foreign check refused the start first." The code runs the foreign check only when there is no check row or the row names another key; when the row names this key and its canary opens, `open` goes straight to `sealLocations`, and a value sealed under another key is added to `Unreadable` there. This note does not decide which is right.
15. The JWT signing key (the key OAuth access tokens are signed with) is `JWT_SECRET` when that is 32 bytes or more and not one of the published example values (compared ignoring case and surrounding space). Otherwise a random 32-byte key is generated, inserted into `instance_secrets` under the name `jwt_signing` only if absent (so concurrent replicas end on the same stored key), read back, and used base64-encoded (raw standard encoding) on this and every later start; `run` logs a WARN when an example value was discarded and an INFO when the key came from the database. After this step `cfg.JWTSecret` holds the effective key. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/internal/config/insecure.go#IsExampleSecret) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_RealLongValueStillWins) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleAndStoredKeyAgreeAcrossRestarts)
16. The stores that hold a secret are built `WithKey(atKey)` with the key the start check opened. The admin-settings and auth stores refuse to store a secret when they hold no key (`admin.ErrSecretKeyMissing`), never storing it in clear. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (test: backend/cmd/server/atrest_wiring_test.go#TestSecretsAtRest_StoresAreWiredWithTheKey)

### Background goroutines

17. `run()` starts exactly ten goroutines (ten `go` statements in `run`, counted by script); all of them but the shutdown watcher run on the scheduler context (S22), each returns when that context is cancelled, and no setting or environment variable stops one from starting: the settings below only make a pass do nothing. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#schedulerContext) (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot) (test: backend/cmd/server/provenance_test.go#TestAuditProvenance_SchedulerIsSystem)

| # | Goroutine | First run | Interval | What it does | Stops when |
|---|---|---|---|---|---|
| G1 | Outbox worker | at once | drains batches until one is short, then waits for a wake or a 5-second poll; hourly cleanup tick | claims up to 4 rows with a 10-minute lease, sends each with a 1-minute timeout, at most 8 attempts; deletes failed rows older than 30 days on the hourly tick (the first is one hour after start). At start the batch is lowered, with a WARN, when it cannot fit the lease at the send timeout plus the 40-second channel overrun per row (`safeBatch`; the defaults do not need it); a failed row waits 30 seconds before its next attempt, doubling per attempt to at most an hour (`defaultBackoff`) | scheduler context done |
| G2 | Update check | at once | hourly tick | asks the release feed only when `update_check_enabled` is on and 7 days have passed since the last recorded request | scheduler context done |
| G3 | Reply search preparer | at once | retries after 30 s, doubling to at most 10 minutes on repeated failure | fills the reply search column for replies older than migration 000062 and builds its indexes; returns when done (at once on a prepared database). When another runner holds the lock it looks again after the plain 30 seconds, without doubling | done, or scheduler context done |
| G4 | Hourly housekeeping | 1 hour after start | 1 hour | in order: the single sign-on refresh (SAML IdP metadata, then OIDC's retry of a provider that is enabled but not loaded); delete expired guest tokens (a failure is logged and the next step runs); delete Idempotency-Key rows older than 24 hours (a failure is logged and the next step runs); delete expired sessions (a failure is logged and the tick ends) | scheduler context done |
| G5 | SLA breach sweep | 1 minute after start | 1 minute | if `sla_enabled` is on (read each tick; a failed read logs a WARN and skips the tick), reads `sla_alerts_enabled` (a failed read skips the tick) and stamps breaches, announcing them when alerts are on | scheduler context done |
| G6 | Auto-close | 5 minutes after start | 5 minutes | closes Resolved tickets past `reopen_window_days` (read each tick), at most 500 candidates per tick; a failed pass logs a WARN and the next tick runs | scheduler context done |
| G7 | Rate-limit counter sweep | 5 minutes after start | 5 minutes | deletes rate-limit counters whose window has ended, in batches of 5,000; a failed pass logs a WARN and the next tick runs | scheduler context done |
| G8 | MCP connection cleanup | 10 minutes after start | 10 minutes, each pass cut off after 2 minutes | deletes authorisation requests older than a day, expired tokens, dead connections and unused clients; each failure is logged on its own | scheduler context done |
| G9 | Audit retention | 2 minutes after start | 24 hours | when `audit_retention_days` (read each run) is above 0, deletes audit entries older than that many days | scheduler context done |
| G10 | Shutdown watcher | at once | once | on the signal, calls `http.Server.Shutdown` with a 15-second timeout | after Shutdown returns |

The detail of each job is in [[background-jobs]]; the intervals above are the ones in the code. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/notify/outbox.go#NewWorker) (src: backend/internal/server/notify/outbox.go#Worker.safeBatch) (src: backend/internal/server/notify/outbox.go#defaultBackoff) (src: backend/internal/updatecheck/updatecheck.go#Checker.Run) (src: backend/internal/database/replyindex/replyindex.go#Preparer.Run) (src: backend/internal/database/ratelimitstore/store.go#SweepBatch) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops) (test: backend/internal/server/notify/outbox_test.go#TestWorker_ABatchFitsInsideItsLease) (test: backend/internal/server/notify/outbox_test.go#TestDefaultBackoff) (test: backend/internal/database/replyindex/replyindex_test.go#TestRun_WaitsLongerAfterEachFailure)

18. The SLA sweep interval is 1 minute and is not configurable; the goroutine always starts and decides on each tick, from the live setting, whether to sweep. Turning SLA on in Settings takes effect from the next tick with no restart; `SLA_ENABLED=true` only turns the setting on at start. (src: backend/cmd/server/main.go#slaSweepInterval) (src: backend/cmd/server/main.go#runSLASweepTick) (src: backend/cmd/server/sla_wiring.go#sweepSLA) (spec: DESIGN.md, section "Breach Evaluation") (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled) (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) (test: backend/cmd/server/sla_alerts_wiring_test.go#TestSweepSLA_AFailedSettingReadSkipsTheTick)
19. The auto-close sweep runs every 5 minutes with a batch of 500 and reads the reopen window at each tick; a failed read of `reopen_window_days` answers 7 days. (src: backend/cmd/server/main.go#autoCloseBatch) (src: backend/internal/domain/ticket/service.go#Service.AutoClose) (src: backend/internal/domain/admin/service.go#Service.ReopenWindowDays) (spec: DESIGN.md, section "Ticket Lifecycle") (test: backend/internal/domain/admin/service_test.go#TestAdminService_ReopenWindowDays_Default) (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestAutoClose_HonoursLimit) These pin the default of 7 days and that the sweep honours its limit; no test pins the 5-minute interval, the batch of 500 or the per-tick read.
20. The audit retention sweep first runs 2 minutes after start, then every 24 hours, and does nothing while the retention is 0 ("keep forever"). The reader answers "keep forever" for an unset, zero, negative or unreadable value and clamps a larger value to 36525 days, so a bad value never deletes evidence. (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever) (test: backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays)
21. MCP connection cleanup runs every 10 minutes, not at start, and each pass gets at most 2 minutes; a failed statement does not stop the others. (src: backend/cmd/server/main.go#runConnectionCleanup) (src: backend/cmd/server/main.go#connectionCleanupEvery) (src: backend/cmd/server/main.go#connectionCleanupTimeout) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline) (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext)
22. The outbox worker is woken at once by every commit that queued a row in this process (the transaction runner calls the wake function after a commit that wrote rows; the outbox and webhook dispatchers call it after queueing), and otherwise polls every 5 seconds, so another replica's rows are looked at every 5 seconds. The worker sends and settles each claimed row on a context detached from cancellation (`context.WithoutCancel`, with the 1-minute send timeout), so a shutdown does not cancel a send in progress. (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/server/notify/outbox.go#Worker.deliver) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange)
23. The update check records the time of its attempt before it asks the release feed and writes that record on a context shutdown does not cancel, so a process killed during the request does not ask again on every start; a failed request is one INFO line. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/updatecheck/updatecheck.go#Checker.Run) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_WindowIsClaimedBeforeTheRequest) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_ClaimSurvivesACancelledContext)
24. The hourly housekeeping ticker runs the single sign-on refresh first (`Server.RefreshSSO`: SAML, then OIDC) so that a failing session sweep cannot starve it, then the guest-token sweep, then the Idempotency-Key sweep (`sweepIdempotencyKeys`: rows older than 24 hours, in batches of 5,000), then the session sweep; the first two sweeps log a failure and let the next step run. The details are in [[background-jobs]] rules 14 and 15. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys) (src: backend/internal/server/server.go#Server.RefreshSSO) (test: backend/cmd/server/idempotency_sweep_test.go#TestHousekeeping_SweepsIdempotencyKeysAndAFailureDoesNotStopTheRest)
    > [!question] No test pins this.

### Request path, transactions and errors as wired

25. The process serves the root mux: `/mcp` and `/mcp/` go to the MCP handler already wrapped by `ProtectMCP` (both paths are registered because, the code comment says, the mux would otherwise answer an exact `/mcp` with a 307 to `/mcp/` before any handler ran); `/api/` and `/health` go to the `Server`; `/.well-known/` and `/oauth/` go to the OAuth handler; everything else is the SPA handler. The mux sits outside the `Server`'s middleware chain, which is why the MCP handler is never mounted bare. The SPA handler's own rules are in [[request-lifecycle]]. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/factor_routes_session_only_test.go#TestFactorRoutes_NoAPIRouteIsReachableOnMCP)
26. `http.Server` sets `Addr`, `Handler`, ReadTimeout 15 s, WriteTimeout 30 s and IdleTimeout 120 s, and no other timeout or limit field. Two handlers replace their own connection's deadlines through `http.NewResponseController`. The attachment upload handler replaces the read and the write deadline, scaled to the per-file size limit (`transferTimeout(maxBytes)`). The attachment download handler replaces only the write deadline, scaled to the stored file's size (`transferTimeout(att.SizeBytes)`), so a file stored under a higher limit still has time to leave. No other handler sets one. `TestUpload_SlowBodyOutlastingWriteTimeoutIsStillAnswered` pins that the upload outlives both server deadlines, and `TestTransferTimeout` pins the scaling. No test pins the `http.Server` values or the download's write deadline. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (spec: DESIGN.md, section "Per-file size limit (#673)") (test: backend/internal/server/handler_attachments_slowbody_test.go#TestUpload_SlowBodyOutlastingWriteTimeoutIsStillAnswered) (test: backend/internal/server/handler_attachments_transfer_timeout_test.go#TestTransferTimeout)
27. The transaction runner is built once at S17 over the outbox channel list (`email`, `webhook`, `verification`). `InTx` runs a change in one transaction, retried up to 3 attempts in all when Postgres aborts it for a deadlock or a serialization failure (`dbretry.Do`), writes the outbox rows for the events the change raised in that same transaction just before the COMMIT, and wakes the worker after a commit that wrote rows. A COMMIT that returns an error is returned wrapped with `ticket.ErrCommitUnknown`, because the commit may have gone through. REST `handleError` answers it `500` with the code `outcome_unknown` and the message "the change may have been saved; check before trying again" (not `internal_error`, and without the cause), and the MCP tools answer "<operation>: the change may have been saved; check before trying again" and count the call as a fault; the attachment upload keeps its stored file when it sees the error, because the row may point at it. When a copy recipient is added, the same error keeps the spent budget (it is not refunded). The procedure is in [[transactions-and-atomic]]; the answer shapes are in [[errors-and-envelope]]. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown) (src: backend/internal/domain/ticket/cc_service.go#Service.AddCCs) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/mcp/server.go#storeErr) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown) (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesADeadlockUpToThreeAttemptsThenReturnsIt) (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_ARolledBackChangeLeavesNoOutboxRow) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved) (test: backend/internal/server/handler_attachments_outcome_test.go#TestUpload_AnUnknownCommitKeepsTheFileAndSaysSo) (test: backend/internal/mcp/scoped_fault_test.go#TestScoped_OutcomeSeparatesAFaultFromARefusal) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnknownCommitKeepsTheDaySpent)

### Shutdown

28. On SIGINT or SIGTERM the signal context is cancelled: every scheduler goroutine returns at its next select, and the shutdown watcher calls `Shutdown` with 15 seconds for in-flight requests; `run()` then returns Shutdown's error (so an expired 15 seconds exits 1 through `main`'s `fatal` line, and a clean drain exits 0). Nothing waits for the scheduler goroutines to finish. `stop` is deferred, so the signal registration stays in place until `run` returns, and nothing in `run` reads a second signal: the process can take the full 15 seconds. When `run()` returns, its deferred calls cancel the scheduler context, close the database pool and stop the signal context, in that order, while a goroutine may still be using the pool. (src: backend/cmd/server/main.go#run)
    > [!question] No test pins this.
29. Outbox rows still queued at shutdown stay queued and are claimed after the next start; a row claimed but not settled when the process exits is claimable again when its 10-minute lease ends. (src: backend/cmd/server/main.go#run) (src: backend/queries/outbox.sql:8) (test: backend/internal/database/outboxstore/outboxstore_test.go#TestClaim_LeaseHoldsThenExpires)

### Image and embedding

30. The SPA is embedded in the binary: `backend/internal/ui` embeds its `dist` directory with `go:embed`, and the image build copies the frontend's `dist` there before compiling; the repository holds only a placeholder `index.html` there (the rest of `dist` is git-ignored) so a fresh checkout compiles. (src: backend/internal/ui/ui.go#FS) (src: backend/Dockerfile:69)
31. The embedded build must hold no dotfile, no underscore-prefixed file or directory and no file of a restricted kind (the extensions and names `ui.RestrictedFile` lists, for example `.map`, `.env`, `.pem`, `.sql`, `dockerfile` and `docker-compose*.yml`); a test walks the embedded tree and fails otherwise, and the SPA handler refuses dotfile and restricted-kind paths at request time. (src: backend/internal/ui/restricted.go#RestrictedFile) (src: backend/internal/server/spa.go#restrictedRequest) (test: backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable) (test: backend/internal/ui/restricted_test.go#TestBadEmbedPathCatchesRestrictedNames) (test: backend/internal/ui/restricted_test.go#TestBadPathsFindsEachBadName)
32. The image is built in three stages: `node:24-alpine` runs `npm ci --prefer-offline` and `npm run build` (`tsc -b && vite build`) pinned to the build platform; `golang:1.27-alpine`, also pinned to the build platform, cross-compiles `./cmd/server` with `CGO_ENABLED=0` and `-trimpath` and fails the build if the binary's `GOARCH` differs from the target's; `alpine:3.23.5`, built for the target architecture, adds only `ca-certificates` and holds `/app/server`. `ARG BUILDPLATFORM` is declared with no default, on purpose: the file's header comment explains that a default would silently force emulated amd64 builds. (src: backend/Dockerfile:36) (src: backend/Dockerfile:44) (src: backend/Dockerfile:59) (src: backend/Dockerfile:80) (src: backend/Dockerfile:89) (src: backend/Dockerfile:104) (src: backend/Dockerfile:122)
    > [!question] No test pins this.
33. The runtime image runs as user `ghd`, uid 100, gid 101 (pinned, because existing attachment directories are owned by those numbers), with `/data/attachments` owned by that user, exposes port 8080, and has `ENTRYPOINT ["/app/server"]`. It defines no `HEALTHCHECK`, and the `app` service in the default compose file defines none; the `/health` route exists on the server. The compose helper script `scripts/check-compose-attachments.sh` (run in CI) fails if the compose `attachments-init` command and these numbers disagree. (src: backend/Dockerfile:134) (src: backend/Dockerfile:139) (src: backend/Dockerfile:141) (src: backend/Dockerfile:143) (src: backend/Dockerfile:145) (src: docker/docker-compose.yml:79)
    > [!question] No test pins this.

### Compose deployment

34. The default compose file runs `db` (`postgres:17-alpine`, database, user and password `helpdesk`, published only on `127.0.0.1:5432`, data in `./data/postgres`, health check `pg_isready -U helpdesk`), `attachments-init` (the app image as root, no network, all capabilities dropped but `CHOWN` and `DAC_READ_SEARCH`, which makes `./data/attachments` owned by 100:101, walking the tree only when the top directory is not already owned that way, and exits) and `app` (the image `ghcr.io/publiciallc/go-help-desk:${GHD_VERSION:-1.3.0}`, published on `8080:8080`, started after `db` is healthy and `attachments-init` completed successfully, restarting unless stopped, with `DATABASE_URL` fixed to the `db` service). (src: docker/docker-compose.yml:8) (src: docker/docker-compose.yml:60) (src: docker/docker-compose.yml:88) (src: docker/docker-compose.yml:113) (src: docker/docker-compose.yml:130)
    > [!question] No test pins this.
35. ClamAV is a fourth service, `clamav` (`clamav/clamav:stable`, pinned to `linux/amd64`), only under the compose profile `antivirus`; it sits on a separate `antivirus` network that `app` joins and `db` does not. (src: docker/docker-compose.yml:39) (src: docker/docker-compose.yml:193)
    > [!question] No test pins this.
36. `app` refuses to start under compose without `SESSION_SECRET` (compose's `${VAR:?}` with a message); `JWT_SECRET` may be empty. Every variable documented in `docker/.env.example` is forwarded in the `app` service by interpolation, except `GHD_VERSION` and `COMPOSE_PROFILES`, which compose consumes itself. Compose fixes `DATABASE_URL` and `HTTP_PORT` to constants and does not set `ATTACHMENT_DIR` (the app uses its default, `/data/attachments`, where the volume is mounted); the test skips those three as well; `APP_ENV` and `SESSION_SECRET_PREVIOUS` are not forwarded. (src: docker/docker-compose.yml:149) (src: docker/docker-compose.yml:152) (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars) (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults)
    > [!question] `backend/internal/config/compose_env_test.go` comments the `ATTACHMENT_DIR` entry of `composeOnly`: `"ATTACHMENT_DIR":   true, // Fixed in compose`. `docker/docker-compose.yml` does not set `ATTACHMENT_DIR` in the `app` service, so nothing in compose fixes it; the app uses its default, `/data/attachments`. This note does not decide which is right.
37. The test database is a separate compose file with one service, `testdb` (`postgres:17-alpine`, database `helpdesk_test`), on `127.0.0.1` at port `${GHD_TEST_PORT:-5433}` (5433 unless `GHD_TEST_PORT` is set), with its data in tmpfs. (src: docker/docker-compose.test.yml:24) (src: docker/docker-compose.test.yml:39)
    > [!question] No test pins this.

## Edge cases

1. `docker run <image> /app/server prepare-reply-search`: the server is not started; exit 2 with a hint to leave `/app/server` out. (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
2. The outbox queues a channel that has no sender, or does not queue `verification`: the server refuses to start. (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring)
3. `JWT_SECRET` is a published example value: it is ignored, a stored generated key is used, and the log says so. (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns)
4. An administrator turns SLA on in Settings with `SLA_ENABLED` unset: the sweep runs from the next tick without a restart. (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar)
5. One MCP cleanup statement fails: the others still run and each failure is logged on its own line. (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_LogsEachWrappedError)
6. `BASE_URL` has no usable origin: the server starts and logs a WARN that every request carrying an `Origin` header will be refused. (test: backend/cmd/server/originline_test.go#TestEmitOriginLine)
7. `SESSION_SECRET` is 31 bytes: the start stops at S7 with the error "SESSION_SECRET must be at least 32 characters", and an empty database is left unmigrated. (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
8. `SESSION_SECRET` is changed after secrets were stored under the old one: the start stops at S10, writes nothing and names the key ids and the commands `rotate-secrets` and `adopt-secrets-key`. (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_RefusalMessageNamesTheCommandsAndNoSecret)
9. `rotate-secrets` is run without `SESSION_SECRET_PREVIOUS`: it fails with an error naming the variable and changes nothing. (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret)
10. `ATTACHMENT_DIR` cannot be written at start: the server starts, answers uploads 503, and recovers without a restart once the directory is fixed. (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RestOfTheInstanceKeepsRunning)
11. The database was migrated by a newer release: the start stops at S8 and applies nothing. (src: backend/internal/database/migrate.go#MigrateReport) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)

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
    R->>R: config.Load, logger, warnings (S2 to S6)
    R->>R: derive secrets key (S7, no database)
    R->>DB: migrate (advisory lock) (S8)
    R->>DB: open pool, ping (S9)
    R->>DB: secrets-at-rest check (S10)
    R->>DB: resolve JWT key (S11)
    R->>R: stores, services, transaction runner, ticket service (S12 to S17)
    R->>R: session store, passkeys, Server, MCP, root mux (S18 to S21)
    R->>R: check outbox wiring (S22)
    R->>G: start G1..G9 (S23, S24)
    R->>H: G10, then ListenAndServe (S25, S26)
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

Read at start (see [[env-vars]]): `DATABASE_URL`, `HTTP_PORT`, `BASE_URL`, `SESSION_SECRET`, `JWT_SECRET`, `LOG_LEVEL`, `APP_ENV` (only its presence is noticed), `ATTACHMENT_DIR`, `CLAMAV_ADDR`, `SLA_ENABLED`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM`, `TRUSTED_PROXIES`, `AUTH_RATE_LIMIT_PER_MINUTE`, `AUTH_THROTTLE_DELAY`, `ACTOR_RATE_LIMIT_PER_MINUTE`, `OAUTH_RATE_LIMIT_PER_MINUTE`, `SETUP_TOKEN`, and `GHD_ALLOW_ZERO_AUTH_THROTTLE` (a test-only switch: `1` allows a zero auth throttle; it is not documented for operators; `config.Load` reads it). `SESSION_SECRET_PREVIOUS` is read only by `rotate-secrets`. (src: backend/internal/config/config.go#Config) (src: backend/internal/config/config.go#Load) (src: backend/cmd/server/secrets.go#secretsCommand)

Read live by the goroutines (see [[settings-keys]]): `sla_enabled`, `sla_alerts_enabled`, `reopen_window_days`, `audit_retention_days`, `update_check_enabled`. Read once at start: `attachment_scan_address` (for the scanning log line only). None of the intervals in rule 17 is a setting. (src: backend/internal/domain/admin/settings.go#KeySLAEnabled) (src: backend/internal/domain/admin/settings.go#KeyAttachmentScanAddress)

## Events and audit

- The SLA sweep and auto-close raise ticket events through the transaction runner, which writes the outbox rows in the same transaction; see [[events-and-outbox]] and rule 27.
- Every audit entry a scheduled job writes carries the door `system`; every entry an operator command writes carries the door `cli`. (src: backend/cmd/server/main.go#schedulerContext) (src: backend/cmd/server/resetfactors.go#resetFactors)
- A start that sealed legacy plaintext secrets writes one `secrets_sealed` audit entry with the door `system`; the operator commands write their own entries with the door `cli`, in the same transaction as the change. (src: backend/internal/database/atreststore/ops.go#recordSealed) (test: backend/internal/database/atreststore/open_test.go#TestOpen_SealingWritesAnAuditEntry)

## Security notes

- An unknown argument never starts the server, because a started server migrates the database, which can make an older release unable to start against it. (src: backend/cmd/server/args.go#serverArgsProblem)
- A `SESSION_SECRET` shorter than 32 bytes is refused before the database is touched, and one that cannot open the stored secrets is refused before any listener opens. (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/database/atreststore/open.go#Open)
- The runtime image holds only `ca-certificates` besides the binary. (src: backend/Dockerfile:122) The binary never shells out: no non-test Go file in the backend module imports `os/exec` (established by searching the source, not by one symbol).
- The database port is published on loopback only. (src: docker/docker-compose.yml:22)
- The example secrets published in `docker/.env.example` do not stop the server: S6 logs them at ERROR, S11 discards an example `JWT_SECRET` and generates a key instead, and an example `SESSION_SECRET` is still used (it is long enough for S7). (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns)

## Tests that pin it

- `backend/cmd/server/args_test.go#TestServerArgsProblem`, `#TestServerArgs_KnowsSecretsSubcommands`, `#TestMainRefusesAStrayArgument`: the command line.
- `backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating`, `#TestSecretsKey_MinimumLength`: the secrets key comes before the migrations.
- `backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing`: the start-up guard.
- `backend/cmd/server/atrest_wiring_test.go#TestSecretsAtRest_StoresAreWiredWithTheKey`: the stores that hold secrets get the key.
- `backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring`, `#TestOutboxSenderMap`: the outbox start-up check.
- `backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled`: the SLA tick gate.
- `backend/cmd/server/auditretention_test.go#TestRunAuditRetention_ThenKeepsSweepingOnTheTicker`: audit retention timing.
- `backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext`: cleanup timing and stop.
- `backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot`: scheduled jobs are stamped `system`.
- `backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo`: concurrent migration.
- `backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown`, `backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved`: the unknown-commit answer.
- `backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable`: the embedded build holds nothing the server must not serve.
- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: compose forwards every documented variable.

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
- [ ] Architecture: every goroutine started by `main` is listed with its stop condition (rule 17)
- [ ] A rebuild refuses unknown arguments with exit 2 and knows seven subcommands.
- [ ] A rebuild derives the secrets key before migrating, migrates before opening the pool, checks the secrets at rest before any store, and refuses a schema newer than it knows.
- [ ] A rebuild starts G1 to G10 with the intervals above and, on SIGTERM, stops accepting requests and exits within about 15 seconds.
- [ ] A rebuild answers an unknown commit outcome 500 `outcome_unknown`, never `internal_error`.

## Open questions

- Not determined here: whether the 30-second `WriteTimeout` cuts an SSE stream on `/mcp/sse` 30 seconds after it opens. The stream is a long-lived response, and only the attachment handlers extend their own write deadline; no handler under `backend/internal/mcp` sets one. (src: backend/cmd/server/main.go#run) (src: backend/internal/mcp/server.go#Server.Handler)
- Not determined here: whether shutdown should wait for the scheduler goroutines. `run()` returns as soon as `Shutdown` returns, so a sweep in the middle of a transaction is cut off when the process exits (the transaction rolls back). DESIGN.md says nothing about it. (src: backend/cmd/server/main.go#run)

> [!question] `docker/docker-compose.yml` comments the `SETUP_TOKEN` line of the `app` service: "# Reserved: nothing reads it yet. See .env.example." The code comment on `Config.SetupToken` says: "SetupToken, when set, is required by POST /setup. Read by the setup handler; unset leaves first-run setup open to whoever reaches the port first. Load refuses one shorter than 16 characters." The setup handler does compare the body's token with `cfg.SetupToken`. (src: docker/docker-compose.yml:176) (src: backend/internal/config/config.go#Config) (src: backend/internal/server/handler_setup.go#setupTokenMatches)
