---
title: "Code map: backend/cmd/server"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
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

This package is the `main` package of the one binary. It loads the configuration, opens the database, wires every store, domain service, middleware, HTTP server and background goroutine together, and starts the HTTP listener. It also holds the operator subcommands that run instead of the server: `reset-factors`, `unlock`, `prepare-reply-search`, the three secrets-at-rest commands (`rotate-secrets`, `adopt-secrets-key`, `unseal-secrets`), and the usage check for stray arguments. It owns no rule of the help desk. The rules live in the domain packages; this package decides what is started, in what order, and what happens when a start-up step fails. The layering rules that the wiring must respect are in [[layering-and-dependencies]].

## Imports

- Used: every backend package the server needs. The import block lists the configuration, the at-rest key package (`atrest`), the database and its store packages (including `atreststore`), `dbgen`, the domain services (`admin`, `audit`, `auth`, `cannedresponse`, `category`, `connection`, `customfield`, `group`, `passwordreset`, `plugin`, `registration`, `report`, `sla`, `tag`, `ticket`, `user`), `mcp`, `middleware`, `server`, `server/notify`, `ui` and `updatecheck` (src: backend/cmd/server/main.go#run).
- Allowed by [[layering-and-dependencies]]: the composition root, which imports the infrastructure and the domain packages together.
- Forbidden: none is enforced for this package by the checker. Other packages must not import it; nothing does.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `main` | func | Runs the argument check, then the subcommand that matches `os.Args[1]`, and otherwise `run` (src: backend/cmd/server/main.go#main). |
| `run` | func | Loads the config, derives the at-rest key from `SESSION_SECRET` (`secretsKey`, which calls `atrest.DeriveKey`; a short secret refuses here, before the migrations), sets the JSON logger, checks the attachment directory, migrates, opens the database pool (named `go-help-desk`), checks the secrets at rest (`atreststore.Open`, before any store is built), wires the stores and services (the session store is given the `*sql.DB` by `WithDB`, src: backend/cmd/server/main.go#run), starts the goroutines, and serves HTTP until a signal (src: backend/cmd/server/main.go#run). The stores that hold a secret (`uStore`, `aStore`, `authStore`) are given the key with `WithKey`. |
| `secretsKey` | func | Derives the at-rest key from `SESSION_SECRET` with `atrest.DeriveKey`, and wraps the error for a short secret. It touches no database, and `run` calls it before the migrations (src: backend/cmd/server/main.go#secretsKey) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength). |
| `schedulerContext` | func | Returns a cancellable context stamped with the `system` audit door, for every scheduled job (src: backend/cmd/server/main.go#schedulerContext). |
| `runSLASweepTick` | func | Runs one SLA breach sweep only when the live admin setting says SLA is on (src: backend/cmd/server/main.go#runSLASweepTick). |
| `resolveJWTSecret` | func | Chooses the JWT signing key at start: the configured secret when it is long enough and not the example value, otherwise a key stored in the database (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret). |
| `appEnvNotice` | func | Says whether to log the notice that `APP_ENV` has no effect (src: backend/cmd/server/main.go#appEnvNotice). |
| `emitOriginLine` | func | Logs the origins the request guard accepts, once at start (src: backend/cmd/server/main.go#emitOriginLine). |
| `emitScanWarning` | func | Logs whether attachment scanning is on. The address is the admin setting's when set, otherwise the environment's. On arm64 it also logs what turning scanning on costs (src: backend/cmd/server/main.go#emitScanWarning). |
| `runConnectionCleanup` | func | Calls the MCP connection cleanup every `connectionCleanupEvery` until its context ends (src: backend/cmd/server/main.go#runConnectionCleanup). |
| `runAuditRetention` | func | Runs the audit-log retention sweep shortly after start and then daily (src: backend/cmd/server/auditretention.go#runAuditRetention). |
| `outboxChannels` | func | Lists the outbox channels the transactional runner must wake (src: backend/cmd/server/outbox_wiring.go#outboxChannels). |
| `outboxSenderMap` | func | Maps each outbox channel to its dispatcher (src: backend/cmd/server/outbox_wiring.go#outboxSenderMap). |
| `checkOutboxWiring` | func | Refuses to start when the outbox does not queue the `verification` channel, or when a queued channel has no sender (src: backend/cmd/server/outbox_wiring.go#checkOutboxWiring). |
| `newGatedSLA` | func | Wraps the SLA service so that attaching a policy is skipped while the setting is off (src: backend/cmd/server/sla_wiring.go#newGatedSLA). |
| `serverArgsProblem` | func | Returns the message for an argument the binary does not understand, so that a typo does not start a server. The accepted first arguments are `serverSubcommands`, six names (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/args.go#serverSubcommands). |
| `secretsCommand` | func | The entry for `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets`: parses `--confirm`, loads the config, opens the pool as `go-help-desk-cli`, and dispatches (src: backend/cmd/server/secrets.go#secretsCommand). |
| `rotateSecrets` | func | Re-seals the stored secrets from the key that `SESSION_SECRET_PREVIOUS` derives to the key that `SESSION_SECRET` derives (src: backend/cmd/server/secrets.go#rotateSecrets). |
| `adoptSecretsKey` | func | Clears the stored secrets that `SESSION_SECRET` cannot open, after listing them (src: backend/cmd/server/secrets.go#adoptSecretsKey). |
| `unsealSecrets` | func | Writes every sealed stored secret back as plaintext and reports the count (src: backend/cmd/server/secrets.go#unsealSecrets). |
| `resetFactors` | func | The `reset-factors` subcommand. It lowercases and trims the email, stamps the audit door as `cli`, and resets the account's second factors (src: backend/cmd/server/resetfactors.go#resetFactors). The password is left alone (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone). |
| `unlock` | func | The `unlock` subcommand. It applies its effects together, prints a new password once, and refuses the accounts it cannot unlock (src: backend/cmd/server/unlock.go#unlock) (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt). |
| `prepareReplySearchCommand` | func | The `prepare-reply-search` subcommand: fills and indexes the reply search column (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand). |

## Who calls it

- The binary starts the server when it has no subcommand argument. The subcommand names are listed in `serverSubcommands` (src: backend/cmd/server/args.go#serverSubcommands).
- No Go package imports this package.

## Tests

- `backend/cmd/server/args_test.go` (`TestServerArgsProblem`): which argument lists are refused.
- `backend/cmd/server/appenv_test.go` (`TestAppEnvNotice`): when the `APP_ENV` notice is logged.
- `backend/cmd/server/jwtsecret_test.go` (`TestResolveJWTSecret_ExampleValueNeverSigns`, `TestResolveJWTSecret_RealLongValueStillWins`): the JWT key choice.
- `backend/cmd/server/sla_wiring_test.go` (`TestRunSLASweepTick_SkipsSweepWhenDisabled`, `TestRunSLASweepTick_RunsAndPropagatesWhenEnabled`): the SLA tick gate.
- `backend/cmd/server/auditretention_test.go` (`TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker`): the first audit sweep after start.
- `backend/cmd/server/outbox_wiring_test.go` (`TestCheckOutboxWiring`, `TestOutboxSenderMap`): the outbox sender check.
- `backend/cmd/server/unlock_test.go` (`TestUnlock_AppliesEveryEffectInOneGo`) and `backend/cmd/server/prepare_reply_search_test.go` (`TestPrepareReplySearchCommand_UsageAndExitCodes`): the two subcommands.
- `backend/cmd/server/secrets_test.go` (`TestRotate_ThenStartWithNewKeyReadsSameSecrets`, `TestRotateSecrets_NeedsThePreviousSecret`): `rotate-secrets` end to end, and its refusal without `SESSION_SECRET_PREVIOUS`.
- `backend/cmd/server/secrets_key_test.go` (`TestSecretsKey_MinimumLength`, `TestRun_ShortSessionSecretRefusesBeforeMigrating`): the at-rest key's minimum length, and that a short `SESSION_SECRET` stops `run` before the migrations. The second is database-backed and is skipped without `TEST_DATABASE_URL`.
- `backend/cmd/server/atrest_wiring_test.go` (`TestSecretsAtRest_StoresAreWiredWithTheKey`): parses `main.go` and checks that `uStore`, `aStore` and `authStore` are built with a key. It reads source text, so it does not check the runtime wiring.

No test in this package starts the whole `run` function. `TestRun_ShortSessionSecretRefusesBeforeMigrating` calls `run` with a short `SESSION_SECRET` only, which returns before anything is served. The rest of the start-up order is read from the code, not tested.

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

## Open questions

> [!question] `run` is not covered by any test. The order of the start-up steps is stated in [[runtime-and-processes]] from the code. No test pins that order.
