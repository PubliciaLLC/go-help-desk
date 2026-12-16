---
title: "Code map: backend/cmd/server"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [cmd server, server binary, main package]
---
# Code map: backend/cmd/server

`backend/cmd/server`

## Responsibility

This package is the `main` package of the one binary. It loads the configuration, opens the database, wires every store, domain service, middleware, HTTP server and background goroutine together, and starts the HTTP listener. It also holds the operator subcommands that run instead of the server: `reset-factors`, `unlock`, `prepare-reply-search`, the three secrets-at-rest commands (`rotate-secrets`, `adopt-secrets-key`, `unseal-secrets`), the read-only upgrade check `email-twins`, and the usage check for stray arguments. It owns no rule of the help desk. The rules live in the domain packages; this package decides what is started, in what order, and what happens when a start-up step fails. The layering rules that the wiring must respect are in [[layering-and-dependencies]].

## Imports

- Used, per `go list` at the pinned sha: `internal/atrest`, `internal/config`, `internal/database`, `internal/dbgen`, 25 sub-packages of `internal/database` (`adminstore`, `atreststore`, `auditstore`, `authstore`, `cannedresponsestore`, `categorystore`, `connectionstore`, `customfieldstore`, `emailtemplatestore`, `groupstore`, `outboxstore`, `passwordresetstore`, `ratelimitstore`, `registrationstore`, `replyindex`, `reputationstore`, `sessionstore`, `setupstore`, `siteiconstore`, `slastore`, `tagstore`, `ticketstore`, `txrunner`, `userstore`, `webauthnstore`), the domain packages (`admin`, `audit`, `auth`, `cannedresponse`, `category`, `connection`, `customfield`, `group`, `notification`, `passwordreset`, `plugin`, `registration`, `report`, `sla`, `tag`, `ticket`, `user`, `webauthn`), `internal/mcp`, `internal/server`, `internal/server/notify`, `internal/ui` and `internal/updatecheck` (src: backend/cmd/server/main.go#run). It no longer imports `internal/middleware`: the API-key lookup is `server.APIKeyLookup` (#742). Outside the module it uses `pgx`, `gorilla/sessions`, `golang.org/x/crypto/bcrypt` (the `unlock` password) and `google/uuid`.
- Allowed by [[layering-and-dependencies]]: the composition root, which imports the infrastructure and the domain packages together.
- Forbidden: none is enforced for this package by the checker. Other packages must not import it; nothing does.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `main` | func | Runs the argument check, then the subcommand that matches `os.Args[1]`, and otherwise `run` (src: backend/cmd/server/main.go#main). |
| `run` | func | The server. Its steps are numbered in the next section: it loads the config, sets the JSON logger, derives the at-rest key before the database is touched, migrates, opens the pool (named `go-help-desk`), checks the secrets at rest before any store is built, wires the stores and services, builds the HTTP server, starts the goroutines in the table below, and serves HTTP until a signal (src: backend/cmd/server/main.go#run). The stores that hold a secret (`uStore`, `aStore`, `authStore`) are given the key with `WithKey`, and the session store is given the `*sql.DB` by `WithDB`. |
| `secretsKey` | func | Derives the at-rest key from `SESSION_SECRET` with `atrest.DeriveKey`, and wraps the error for a short secret. It touches no database, and `run` calls it before the migrations (src: backend/cmd/server/main.go#run). |
| `schedulerContext` | func | Returns a cancellable context stamped with the `system` audit door, for every scheduled job (src: backend/cmd/server/main.go#schedulerContext). |
| `runSLASweepTick` | func | Runs one SLA breach sweep only when the live admin setting says SLA is on (src: backend/cmd/server/main.go#runSLASweepTick). |
| `resolveJWTSecret` | func | Chooses the JWT signing key at start: the configured secret when it is long enough and not the example value, otherwise a key stored in the database (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret). |
| `appEnvNotice` | func | Says whether to log the notice that `APP_ENV` has no effect: it is logged whenever the variable is present in the environment, whatever its value, because `Config.AppEnv` defaults to `production` and so cannot tell unset from `production` (src: backend/cmd/server/main.go#appEnvNotice). |
| `configurePasskeys` | func | Builds the WebAuthn service from `BASE_URL`, or returns nil and the reason when `BASE_URL` cannot be a relying-party id (an IP address, a single-label host, a non-ASCII host). That turns passkeys off and does not stop the server (#494); the reason is logged and shown to administrators (src: backend/cmd/server/passkeys.go#configurePasskeys). |
| `emitAuditRetentionLog` | func | Logs once at start that audit retention is on and when the first sweep runs; says nothing when retention is forever (src: backend/cmd/server/auditretention.go#emitAuditRetentionLog). |
| `emitOriginLine` | func | Logs once at start, at INFO, the one origin the request guard accepts, or at WARN that `BASE_URL` has no usable origin, so every request that carries an `Origin` header is refused (src: backend/cmd/server/main.go#emitOriginLine). |
| `emitScanWarning` | func | Logs a WARN when no scanner address is configured (attachment scanning is off). The address is the admin setting's when set, otherwise the environment's. With an address it logs nothing, except on arm64, where it logs at INFO that the scanner runs under emulation; on arm64 the WARN carries the same note (src: backend/cmd/server/main.go#emitScanWarning). |
| `runConnectionCleanup` | func | Calls the MCP connection cleanup every `connectionCleanupEvery` (10 minutes), each run under its own deadline `connectionCleanupTimeout` (2 minutes), until its context ends; each joined error is logged as a warning (src: backend/cmd/server/main.go#runConnectionCleanup). |
| `runAuditRetention` | func | Runs the audit-log retention sweep 2 minutes after start (`auditRetentionFirstRun`) and then every 24 hours (`auditRetentionEvery`), skipping a sweep when retention is forever, and deleting entries older than the configured number of days with `auditstore.DeleteOlderThan` (src: backend/cmd/server/auditretention.go#runAuditRetention). |
| `outboxChannels` | func | Lists the outbox channels the transactional runner must wake (src: backend/cmd/server/outbox_wiring.go#outboxChannels). |
| `outboxSenderMap` | func | Maps each outbox channel to its dispatcher (src: backend/cmd/server/outbox_wiring.go#outboxSenderMap). |
| `checkOutboxWiring` | func | Refuses to start when the outbox does not queue the `verification` channel, or when a queued channel has no sender (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring). |
| `newGatedSLA`, `newLoggingSLA` | func | `newGatedSLA` wraps the SLA service so that attaching a policy is skipped while the live setting is off (the record methods always delegate, so a late breach is still stamped); `newLoggingSLA` logs the errors the ticket service discards at its boundary (src: backend/cmd/server/sla_wiring.go#newGatedSLA) (src: backend/cmd/server/sla_wiring.go#newLoggingSLA). |
| `slaToggle`, `sweepSLA`, `logSLASweep` | func | The live SLA-enabled reader handed to the ticket service (an error counts as off), the sweep wrapper that reads `sla_alerts_enabled` on each tick and skips the tick when the read fails, and the one log line a sweep leaves (src: backend/cmd/server/sla_wiring.go#slaToggle) (src: backend/cmd/server/sla_wiring.go#sweepSLA) (src: backend/cmd/server/sla_wiring.go#logSLASweep). |
| `serverArgsProblem` | func | Returns the message for an argument the binary does not understand, so that a typo does not start a server. The accepted first arguments are `serverSubcommands`, seven names: `reset-factors`, `unlock`, `prepare-reply-search`, `rotate-secrets`, `adopt-secrets-key`, `unseal-secrets` and `email-twins`. A first argument that starts with `/` also gets the hint that the container's entrypoint is already the server binary. The check runs first in `main`, and a refusal exits with code 2 (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/args.go#serverSubcommands) (src: backend/cmd/server/main.go#main). |
| `secretsCommand` | func | The entry for `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets` (`secretsSubcommands`): parses `--confirm` (without it the command only reports what it would do), refuses extra arguments, loads the config, opens the pool as `go-help-desk-cli` (which is how the fence tells the command from a running server), and dispatches (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/secrets.go#secretsSubcommands). |
| `rotateSecrets` | func | Re-seals the stored secrets from the key that `SESSION_SECRET_PREVIOUS` derives to the key that `SESSION_SECRET` derives (src: backend/cmd/server/secrets.go#rotateSecrets). |
| `adoptSecretsKey` | func | Clears the stored secrets that `SESSION_SECRET` cannot open, after listing them (src: backend/cmd/server/secrets.go#adoptSecretsKey). |
| `unsealSecrets` | func | Writes every sealed stored secret back as plaintext, removes the key check, and reports the count; it refuses when any value does not open, and without `--confirm` it only reports (src: backend/cmd/server/secrets.go#unsealSecrets) (src: backend/internal/database/atreststore/unseal.go#Unseal). |
| `resetFactors` | func | The `reset-factors` subcommand. It lowercases and trims the email (an empty one is a usage error; addresses ignore case since migration 000090, so an address typed in any capitals finds the account), stamps the audit door as `cli`, finds the account (`GetByEmail`), and clears every factor, the TOTP failure lock that guarded the removed secret, every session and the account's MCP connections in one transaction (`ClearFactors` with reason `mfa_reset`, which also writes a `connections_revoked` audit entry inside that transaction when the account had at least one connection), so a failure, including a failure of that entry, leaves the account as it was (test: backend/cmd/server/connections_test.go#TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing). It then writes one `mfa_reset` audit entry with no actor and `source`, `os_user`, `host`, `passkeys_removed`, `totp_cleared` and `sessions_revoked` in its detail; the `mfa_reset` entry is written after the transaction, and if it fails it is logged and swallowed, because the recovery already succeeded. It prints the result to standard output (src: backend/cmd/server/resetfactors.go#resetFactors). The password and the disabled flag are left alone, and the TOTP lock goes with the secret it guarded (S-34): a kept lock refused the re-enrolment the reset exists for (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone) (test: backend/cmd/server/unlock_test.go#TestConsoleCommands_FindTheAccountInAnyCapitals). |
| `unlock` | func | The `unlock` subcommand: `reset-factors` plus everything else that keeps somebody out. In one transaction it clears the factors and ends the sessions (reason `unlocked`), enables the account, clears its MFA lockout, sets a new password with `must_change_password`, and writes an `account_unlock` audit entry; the audit write is inside the transaction, so a failed entry rolls the unlock back. The password is 24 characters from a 57-character alphabet that leaves out `0 O 1 l I` (`generatePassword`, `crypto/rand`), hashed at production bcrypt cost before the transaction opens, and printed once to the output writer only after the commit (never to the log or the entry). It refuses an unknown or deleted address and an OAuth client's service account, and, when SAML is required and the account is not an administrator (`user.IsLocalAuthAllowed` is false), prints a note that the password will not get the account in; the unlock still goes ahead (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/unlock.go#generatePassword) (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt). |
| `emailTwins`, `twinRows` | func, const | The `email-twins` subcommand. It is read-only and never migrates: it runs on the new image against the old database, before the upgrade. It lists every account whose address is shared, ignoring case, with another (one group per lower-cased address), ranks the rows the way migration 000090 does (a live row first, then the exactly lower-case spelling, then a row SAML did not create, then the oldest, then the lower id) and says what the migration will do with each: keep (rank 1), retire (a deleted row after it; its address becomes `deleted-<id>@invalid` and its SAML and OIDC subjects are cleared) or BLOCKS UPGRADE (a group with more than one live account). It prints a count of groups and of blocking groups and, when any, how to resolve them (rename one account or delete the unwanted one in the running web UI, then run it again). It also counts the addresses that hold a non-ASCII character, because Postgres `lower()` follows the database locale and Go's does not. The exit status is 0 when nothing blocks, 1 while a group has more than one live account (so a script can gate the upgrade on it) and 2 when the command itself fails. It opens the pool as `go-help-desk-cli` and reads only columns that exist at every schema version (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/emailtwins.go#twinRows) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_DeletedTwinsDoNotBlock) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_NoneExitsZero) (test: backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand). |
| `sweepIdempotencyKeys` | func | One step of the hourly sweep: calls the ticket service's `SweepExpiredIdempotencyKeys`, which deletes the Idempotency-Key rows older than 24 hours (`ticket.IdempotencyKeyTTL`), and logs the count at INFO when it removed any. A failure is logged as a warning (with the count removed before it) and ends this step only, so the sessions sweep after it still runs. A late sweep only keeps a key longer, because a key is looked up without regard to its age (src: backend/cmd/server/idempotency_sweep.go#sweepIdempotencyKeys) (src: backend/internal/domain/ticket/idempotency.go#Service.SweepExpiredIdempotencyKeys) (test: backend/cmd/server/idempotency_sweep_test.go#TestHousekeeping_SweepsIdempotencyKeysAndAFailureDoesNotStopTheRest) |
| `prepareReplySearchCommand` | func | The `prepare-reply-search` subcommand: parses its flags (`--progress-interval`, `--maintenance-work-mem`, `--batch-size`), needs only `DATABASE_URL`, applies the schema, fills and indexes the reply search column with the same code the server's background task runs, and returns an exit code. Defaults: 30 s, 1 GB, 1000. Exit codes: 0 ready, 1 error or interrupted, 2 bad arguments, 3 another run (or the server) holds the lock. It is interruptible and resumes where it stopped (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/prepare_reply_search.go#parsePrepareReplySearchFlags). |

## Start-up order

`run` does these in this order. The first failure returns an error, and `main` logs it at ERROR as `fatal` and exits with code 1 (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#main):

1. Install the signal context (interrupt and SIGTERM).
2. Load the config (`config.Load`); a bad value stops the start here.
3. Set the JSON logger at the configured level (an invalid `LOG_LEVEL` falls back to info), log the `APP_ENV` notice if the variable is present, check `ATTACHMENT_DIR` is writable (a failure is a warning: uploads are refused until it is fixed), and log the names of any example secrets at ERROR.
4. Derive the at-rest key from `SESSION_SECRET` (`secretsKey`). Since #736 this is before the database is touched: a secret too short for the key stops the start with the schema as it was (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating).
5. Run the migrations (`database.MigrateReport`) and log what moved.
6. Open the pool as `go-help-desk` and the `*sql.DB` over it.
7. Check the secrets at rest (`atreststore.Open`): write the key check on a first run; stop when a stored value is sealed under another key, or when the check row names this key and its canary does not open; re-key the check row, with a warning, when it names another key and no stored value is sealed under that key; seal any plaintext secrets; and warn, without stopping, about values sealed under this key that do not open (they read as unset). The key id, the count sealed and the unreadable locations are logged. This is before any store is built.
8. Resolve the JWT signing key (`resolveJWTSecret`): an example value is discarded with a warning; a value of 32 bytes or more wins; otherwise a key is generated and stored in the database.
9. Build the stores, the domain services (logging whether attachment scanning is on, `emitScanWarning`), the SLA service (the gated and logging wrappers; `slaPolicySvc` is built without a transaction runner and is the one the admin blade uses, while `slaSweeper` sweeps through the transaction runner), the email dispatcher (a failure stops the start) with the edited templates (`WarnBrokenTemplates` logs any that no longer validate) and the `EmailStatus` line, the notification dispatchers, the registration and password-reset services, the plugin registry, the transaction runner, the ticket service and the SLA sweeper, then load the system statuses (`LoadSystemStatuses`; a failure stops the start). When `SLA_ENABLED` is true the setting is stored as true (a failed write stops the start); it is never stored as false. The webhook event source is set on the webhook dispatcher (`SetSource`) in this step.
10. Derive the session keys (`auth.DeriveSessionKeys`) and build the session store, the API-key lookup, the passkey service and the connection service. The session cookie options are set here: `MaxAge` 7 days (86400 × 7), `HttpOnly`, `SameSite=Lax`, and `Secure` from `BASE_URL` (`auth.SecureCookies`) (src: backend/cmd/server/main.go#run).
11. Build `server.New` with its options, hand it the secrets-at-rest report, initialise SAML and OIDC (an OIDC failure is a warning), build the MCP server and wrap its handler with `ProtectMCP`, and build the root mux with the SPA handler (src: backend/internal/server/rootmux.go#NewRootMux).
12. Build the outbox worker and its senders, refuse to start when the wiring is wrong (`checkOutboxWiring`), and start the goroutines below; among them, log the connections notice (`LogConnectionsNotice`) and the audit-retention line (`emitAuditRetentionLog`, just before the retention goroutine starts).
13. Build the `http.Server` (read timeout 15 s, write timeout 30 s, idle timeout 120 s), start the shutdown goroutine, log the accepted origin, and call `ListenAndServe`.

## Goroutines started by `run`

All but the last share `sweepCtx`: the signal context, made cancellable and stamped with the `system` audit door by `schedulerContext`. It ends when the process gets a signal or `run` returns (src: backend/cmd/server/main.go#schedulerContext).

| # | Goroutine | Interval | What it does | Stops when |
|---|---|---|---|---|
| 1 | `outboxWorker.Run` | polls every 5 s, and on a wake | Delivers queued notification rows | `sweepCtx` ends; rows still queued stay queued |
| 2 | `updatecheck.Run` | checks at once, then hourly | The opt-in release check; it makes no request unless an administrator turned it on, and then at most once a week | `sweepCtx` ends |
| 3 | `replyindex.Run` | one run; after a failure, or while another replica holds the lock, it waits and tries again (the wait doubles after each failure, up to a maximum) | Fills the reply-search column and builds its indexes in the background; returns when reply search is ready, which on a prepared database is at once | it finishes, or `sweepCtx` ends |
| 4 | Hourly sweep | 1 hour | `RefreshSSO` (SAML's metadata refresh first, then OIDC's retry while its provider is not loaded: a failure backs off by skipping 0, 1, 3 then 7 sweeps, and a provider still loaded after its saved settings turned OIDC off is unloaded), deletes expired guest tokens, deletes expired Idempotency-Key rows (`sweepIdempotencyKeys`), then deletes expired sessions, in that order so a failing session sweep does not starve the others | `sweepCtx` ends |
| 5 | SLA sweep | `slaSweepInterval`, 1 minute | One breach sweep per tick, only when the live SLA setting is on (`runSLASweepTick`); always started, never gated on `SLA_ENABLED` | `sweepCtx` ends |
| 6 | Auto-close | 5 minutes | Closes resolved tickets past the reopen window (read per tick), in batches of `autoCloseBatch` (500) | `sweepCtx` ends |
| 7 | Rate-limit counter sweep | 5 minutes | `rateLimitStore.DeleteExpired` removes counters whose window has ended | `sweepCtx` ends |
| 8 | `runConnectionCleanup` | 10 minutes | Removes expired MCP connection rows: requests, tokens, connections and clients | `sweepCtx` ends |
| 9 | `runAuditRetention` | first after 2 minutes, then 24 hours | Deletes audit entries older than the configured retention | `sweepCtx` ends |
| 10 | Shutdown | n/a | Waits for the signal, then calls `httpSrv.Shutdown` with a 15-second limit | `Shutdown` returns |

(src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#Server.RefreshSSO) (src: backend/internal/server/server.go#Server.RefreshOIDC) (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/cmd/server/main.go#runConnectionCleanup) (src: backend/internal/server/notify/outbox.go#Worker.Run) (src: backend/internal/updatecheck/updatecheck.go#Checker.Run)

## Who calls it

- The binary starts the server when it has no subcommand argument. The subcommand names are listed in `serverSubcommands` (src: backend/cmd/server/args.go#serverSubcommands).
- No Go package imports this package.

## Tests

The tests below were read at the pinned sha; none was run for this note. Those marked database-backed open the test database through `testutil` or `dbenv` (see [[pkg-testutil]]), and skip without one, or fail under `CI=true` unless the job sets `TEST_DATABASE_OPTIONAL=1`.

- `backend/cmd/server/args_test.go` (`TestServerArgsProblem`, `TestServerArgs_KnowsSecretsSubcommands`, `TestMainRefusesAStrayArgument`): which argument lists are refused, that the three secrets commands are accepted, and that `main` refuses a stray argument.
- `backend/cmd/server/appenv_test.go` (`TestAppEnvNotice`): when the `APP_ENV` notice is logged.
- `backend/cmd/server/jwtsecret_test.go` (`TestResolveJWTSecret_ExampleValueNeverSigns`, `TestResolveJWTSecret_RealLongValueStillWins`, `TestResolveJWTSecret_ExampleAndStoredKeyAgreeAcrossRestarts`): the JWT key choice.
- `backend/cmd/server/sla_wiring_test.go` (`TestRunSLASweepTick_SkipsSweepWhenDisabled`, `TestRunSLASweepTick_RunsAndPropagatesWhenEnabled`, `TestGatedSLA_ReadsTheSettingLiveNotOnceAtConstruction`, `TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar`), `sla_alerts_wiring_test.go` (`TestSweepSLA_AFailedSettingReadSkipsTheTick`) and `sla_toggle_test.go` (`TestSLAToggle_ReadsTheLiveSettingAndCountsAnErrorAsOff`): the SLA gate, the sweep tick and the live toggle.
- `backend/cmd/server/auditretention_test.go` (`TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker`, `TestRunAuditRetention_NeverPurgesWhenRetentionIsForever`): the first audit sweep after start, and no purge when retention is forever.
- `backend/cmd/server/connection_cleanup_test.go` (`TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext`, `TestConnectionCleanup_EachRunHasADeadline`): the connection cleanup loop.
- `backend/cmd/server/outbox_wiring_test.go` (`TestCheckOutboxWiring`, `TestOutboxSenderMap`, `TestOutboxChannels_PassTheStartupCheck`): the outbox sender check.
- `backend/cmd/server/passkeys_test.go` (`TestConfigurePasskeys`): a `BASE_URL` that cannot be a relying-party id turns passkeys off with a reason.
- `backend/cmd/server/emailtwins_test.go` (`TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo`, `TestEmailTwinsCommand_DeletedTwinsDoNotBlock`, `TestEmailTwinsCommand_NoneExitsZero`, `TestServerArgs_EmailTwinsIsACommand`): the upgrade check's listing, exit codes and argument acceptance. Database-backed except the last.
- `backend/cmd/server/idempotency_sweep_test.go` (`TestHousekeeping_SweepsIdempotencyKeysAndAFailureDoesNotStopTheRest`): the sweep step and that its failure does not stop the next one.
- `backend/cmd/server/unlock_test.go` (`TestConsoleCommands_FindTheAccountInAnyCapitals`, `TestUnlock_AppliesEveryEffectInOneGo`, `TestUnlock_PrintsThePasswordOnceAndNeverLogsIt`, `TestUnlock_RefusesWhatItCannotUnlock`, `TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing`), `resetfactors_test.go` (`TestResetFactors_ClearsEveryFactorAndNothingElse`, `TestResetFactors_RevokesTheSessionsOpenedUnderTheOldFactor`), `resetfactors_atomic_test.go` (`TestResetFactors_AFailureEndingSessionsLeavesTheFactorsInPlace`) and `connections_test.go` (`TestUnlock_EndsTheAccountsConnections`, `TestResetFactors_EndsTheAccountsConnections`, `TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing`): the two console commands and the connection entry inside the reset. Database-backed.
- `backend/cmd/server/prepare_reply_search_test.go` (`TestParsePrepareReplySearchFlags`, `TestPrepareReplySearchCommand_UsageAndExitCodes`, `TestPrepareReplySearch_RunAgainSaysThereIsNothingToDo`): the `prepare-reply-search` flags, exit codes and idempotence.
- `backend/cmd/server/secrets_test.go` (`TestRotate_ThenStartWithNewKeyReadsSameSecrets`, `TestRotateSecrets_NeedsThePreviousSecret`): `rotate-secrets` end to end, and its refusal without `SESSION_SECRET_PREVIOUS`.
- `backend/cmd/server/secrets_key_test.go` (`TestSecretsKey_MinimumLength`, `TestRun_ShortSessionSecretRefusesBeforeMigrating`): the at-rest key's minimum length, and that a short `SESSION_SECRET` stops `run` before the migrations. The second is database-backed: it reads the URL with `dbenv.URL`. It is the only test that calls `run`, and `run` returns before anything is served.
- `backend/cmd/server/atrest_wiring_test.go` (`TestSecretsAtRest_StoresAreWiredWithTheKey`): parses `main.go` and checks that `uStore`, `aStore` and `authStore` are built with a key. It reads source text, so it does not check the runtime wiring.
- `backend/cmd/server/provenance_test.go` (`TestAuditProvenance_SchedulerIsSystem`, `TestAuditProvenance_CLIIsCLI`) and `scheduler_wiring_test.go` (`TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot`): scheduled jobs write the `system` door and console commands the `cli` door.
- `backend/cmd/server/originline_test.go` (`TestEmitOriginLine`) and `scanwarning_test.go` (`TestScanningOffWarning`): the two start-up log lines.

No test starts `run` through to serving. The rest of the start-up order is read from the code, not tested.

## Chapters it serves

- [[runtime-and-processes]]: the goroutines and the start-up order that `run` sets.
- [[background-jobs]]: the sweeps that `run` starts.
- [[cli-subcommands]]: the subcommands.
- [[secrets-and-crypto]]: the at-rest key that `run` derives, the start check, and the three secrets commands.
- [[configuration-loading]]: the config that `run` loads first.
- [[events-and-outbox]]: the outbox wiring.
- [[sla-tracking]], [[audit]], [[update-check]], [[mcp-connections]], [[sessions-and-jwt]], [[search-and-indexes]]: the features whose start-up or sweep code lives here.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The start-up order (13 steps) and the ten goroutines with their stop conditions are listed
- [ ] The seven subcommands are listed, with the audit entry each console command writes (`mfa_reset`, `account_unlock`)

## Open questions

> [!question] No test pins the order of the start-up steps beyond the first refusal. `TestRun_ShortSessionSecretRefusesBeforeMigrating` pins that the at-rest key is derived before the migrations (#736), and `TestSecretsAtRest_StoresAreWiredWithTheKey` reads `main.go` for the key wiring; nothing else calls `run`. The order is stated above and in [[runtime-and-processes]] from the code.
