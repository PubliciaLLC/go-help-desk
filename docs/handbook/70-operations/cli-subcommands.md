---
title: Server subcommands
type: note
area: operations
owner_area: ops
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/args.go
  - backend/cmd/server/resetfactors.go
  - backend/cmd/server/unlock.go
  - backend/cmd/server/prepare_reply_search.go
  - backend/cmd/server/secrets.go
design_sections:
  - Passkeys (WebAuthn)
migrations: []
openapi_tags: []
aliases: [subcommands, cli, reset-factors, unlock, prepare-reply-search, rotate-secrets, adopt-secrets-key, unseal-secrets]
---
# Server subcommands

The server binary has six subcommands that run on the server's own command line and then exit:
`reset-factors`, `unlock` and `prepare-reply-search`, and three commands for the secrets at rest,
`rotate-secrets`, `adopt-secrets-key` and `unseal-secrets`. Each one is a recovery, preparation or
secrets tool for an operator who has shell access. None of them is reachable over the network. Any
other first argument stops the binary before it starts a server.

**Spec:** `DESIGN.md`, section "Passkeys (WebAuthn)" describes the lockout that the recovery commands
answer; its sub-section "The way back in" says the way back in is a command run on the server. This
note maps that to the code. DESIGN.md wins on conflict.

## Scope

In: the dispatch in `main`, the argument refusal, and the six commands with their flags, exit codes,
writes and output.

Out: the web paths that do similar things (an administrator's reset of another account, and a
person's own factor changes), which are in the authentication chapters; the environment the commands
read ([[env-vars]]); the start of the server ([[configuration-loading]]); what the stored secrets are
and how they are sealed ([[secrets-and-crypto]]), which the three secrets commands change.

## Concepts

- **Console command**: a subcommand run on the server with access to its database and environment. It is audited with the provenance `cli`, so the audit log records that it came from the server and not a session. The provenance values are in [[data-audit]].
- **Factor**: a second factor: a passkey, or the authenticator-app (TOTP) secret.
- **Reset**: remove every second factor and end every session. The password is unchanged.
- **Unlock**: a reset plus a new generated password, enabled account and cleared MFA lockout.
- **Secrets command**: one of `rotate-secrets`, `adopt-secrets-key` or `unseal-secrets`. Each changes the secrets sealed under `SESSION_SECRET` and is a dry run unless `--confirm` is given.

## Data

| Table | Role here | Data note |
|---|---|---|
| `users` | read by email; factors cleared, sessions ended, password replaced and `must_change_password` set (`unlock` only) | [[data-identity-and-sessions]] |
| `webauthn_credentials` | every passkey of the account deleted | [[data-identity-and-sessions]] |
| `sessions` | every session of the account deleted | [[data-identity-and-sessions]] |
| `oauth_grants`, `oauth_authorization_requests` | MCP connections and pending approvals of the account deleted | [[data-mcp-connections]] |
| `audit_log` | one entry by each command that changes an account, plus `connections_revoked` when it ended an MCP connection | [[data-audit]] |
| `settings`, `webhook_configs`, `users` (`mfa_secret`, `mfa_fp`, `mfa_enabled`, `session_epoch`), `secret_key_check` | the stored secrets named in the three secrets commands: re-sealed (`rotate-secrets`); unreadable ones cleared, which for a TOTP secret also disables the factor and ends the account's sessions, for a webhook also sets `enabled` false, and for a reputation key also switches its provider off (`adopt-secrets-key`); written back as plaintext and the check row deleted (`unseal-secrets`) | [[secrets-and-crypto]] |
| `schema_migrations` | not read or written by any subcommand; `prepare-reply-search` applies migration 000062's SQL without recording it | [[migration-history]] |

## Rules

1. The binary refuses any first argument that is not one of the six subcommand names, before it reads configuration or opens a database. It prints `unknown argument`, and exits with status 2. (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/args.go#serverSubcommands) (src: backend/cmd/server/main.go#main)
2. The refusal checks only the first argument. Words after a valid subcommand are passed on to it. (src: backend/cmd/server/args.go#serverArgsProblem)
3. A first argument that starts with `/`, such as `/app/server`, gets a hint that the image's entrypoint is already the server. (src: backend/cmd/server/args.go#serverArgsProblem)
4. The subcommands are dispatched in `main` in this order: argument refusal, `reset-factors`, `prepare-reply-search`, the three secrets commands, `unlock`, and then `run` for the server. (src: backend/cmd/server/main.go#main)
5. `reset-factors` and `unlock` lower-case and trim the address before the lookup. An empty address is a usage error, and the command exits with status 1. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock)
6. `reset-factors` and `unlock` look the account up with `GetByEmail`, which matches the address exactly. The lookup query does not return a service account or a deleted account. Nothing is searched. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/database/userstore/userstore.go#Store.GetByEmail) (src: backend/queries/users.sql:30)
7. `reset-factors` clears the passkeys, the TOTP secret, its fingerprint and the last accepted TOTP step, and the TOTP enabled flag, bumps the session epoch, deletes the sessions, and deletes the MCP grants and pending approvals of the account. The `ClearFactors` query does this in one SQL statement. The store runs it in one transaction, retried on a deadlock or serialization failure, with a second delete of the account's connections (those approved while the statement waited) and the `connections_revoked` entry. (src: backend/queries/users.sql:729) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) Afterwards the account holds no factor, so it is asked for a second step only when its role requires one (the rule in [[pkg-auth]]).
8. `reset-factors` writes the audit entry `mfa_reset`, with no actor and `source` set to `cli`; if that write fails, the failure is logged and the command still reports success. When the account had MCP connections, the store also writes `connections_revoked` (reason `mfa_reset`) inside its own transaction; if that entry cannot be written the command fails and nothing changes. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (test: backend/cmd/server/connections_test.go#TestResetFactors_EndsTheAccountsConnections) (test: backend/cmd/server/connections_test.go#TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing)
9. `reset-factors` prints the cleared state and the passkey count to standard output, and exits with status 0. (src: backend/cmd/server/resetfactors.go#resetFactors)
10. `unlock` generates a 24-character password from a 57-character alphabet with `crypto/rand`. The alphabet leaves out `0`, `O`, `1`, `l` and `I`. The password is about 140 bits. (src: backend/cmd/server/unlock.go#unlockAlphabet) (src: backend/cmd/server/unlock.go#generatePassword)
11. `unlock` hashes the password with bcrypt at cost 12 before it opens the transaction. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/domain/user/service.go#ProductionBcryptCost)
12. `unlock` runs the factor clearing, the account update and the audit write in one transaction, and prints the password only after the commit. (src: backend/cmd/server/unlock.go#unlock)
13. The `unlock` account update re-enables the account, clears the MFA failed-attempt count and lockout time, installs the new password hash, and sets `must_change_password`. (src: backend/queries/users.sql:145) (src: backend/internal/database/userstore/userstore.go#Store.Unlock)
14. The `unlock` audit entry, `account_unlock`, records `source: cli`, the operating-system user, the host, and whether the account was disabled. It does not record the password or its hash. (src: backend/cmd/server/unlock.go#unlock)
15. `unlock` prints a note when SAML sign-in is required on the instance and the account is not an administrator, because a password cannot sign in such an account then. Administrators keep local sign-in and get no note. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/domain/user/user.go#IsLocalAuthAllowed)
16. `unlock` refuses the service account of an OAuth client, and names the client. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/database/userstore/userstore.go#Store.ServiceAccountName)
17. `prepare-reply-search` takes three flags: `--progress-interval` (default 30 seconds), `--maintenance-work-mem` (default `1GB`) and `--batch-size` (default 1000). Positional arguments and zero or negative values are refused with status 2. (src: backend/cmd/server/prepare_reply_search.go#parsePrepareReplySearchFlags)
18. `prepare-reply-search` needs only `DATABASE_URL`. It does not call `config.Load`. Without the variable it exits with status 1. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand)
19. `prepare-reply-search` applies the reply-search column and trigger, the SQL of migration 000062, without recording the migration. Every statement in that SQL is idempotent. (src: backend/internal/database/migrate.go#ReplySearchSchemaSQL) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch)
20. `prepare-reply-search` takes the same advisory lock as the server's own background preparation, before any DDL. If another process holds it, the command changes nothing and exits with status 3. (src: backend/internal/database/replyindex/replyindex.go#Preparer.PrepareWithSchema) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch)
21. `prepare-reply-search` exits with status 0 when reply search is ready, 1 on an error or an interruption, 2 on bad arguments and 3 when another run holds the lock. An interruption by SIGINT or SIGTERM prints that the run can be repeated. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/main.go#main)
22. `prepare-reply-search` raises the index-build memory setting only to the value given. A larger value the administrator set stays. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AServerSettingLargerThanTheFlagStays)
23. The three secrets commands run in `main` after `prepare-reply-search` and before `unlock`. Each loads the configuration with `config.Load`, opens a pool whose connection is named `go-help-desk-cli`, and exits with status 0 on success and 1 on any error, a usage error included. (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/main.go#main)
24. Each secrets command is a dry run unless `--confirm` is given. The dry run reports what the change would do and changes nothing. The only flag is `--confirm`, and a positional argument is a usage error. (src: backend/cmd/server/secrets.go#secretsCommand) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_WithoutConfirmChangesNothing) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_WithoutConfirmListsAndChangesNothing) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_WithoutConfirmChangesNothing)
25. `rotate-secrets` reads `SESSION_SECRET_PREVIOUS` from its own environment and refuses without it. It re-seals every stored secret from the key that `SESSION_SECRET_PREVIOUS` derives to the key that `SESSION_SECRET` derives, and seals any plaintext value under the new key, in one transaction. A sealed value that opens under neither key is left as it is and listed. It refuses, and changes nothing, when neither key opens the check canary, and with `ErrNoCheck` when there is no `secret_key_check` row. When the check row already names the current key it reports that there is nothing to do. (src: backend/cmd/server/secrets.go#rotateSecrets) (src: backend/internal/database/atreststore/rotate.go#Rotate) (src: backend/internal/database/atreststore/rotate.go#rotate) (src: backend/internal/database/atreststore/ops.go#ErrNoCheck) (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhenNeitherKeyOpens) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_SecondRunIsANoOp)
26. `adopt-secrets-key` clears each stored secret that `SESSION_SECRET` cannot open, lists the locations of those it clears, and seals any plaintext under `SESSION_SECRET`. It refuses with `ErrNothingToAdopt` when the check canary already opens under `SESSION_SECRET`. A cleared TOTP secret goes through `ClearUnreadableMFA`, which also disables the factor and ends the account's sessions. A cleared webhook signing secret also disables the webhook (`DisableUnreadableWebhook`), and a cleared reputation-provider key also switches that provider's enabled setting off. (src: backend/cmd/server/secrets.go#adoptSecretsKey) (src: backend/internal/database/atreststore/adopt.go#Adopt) (src: backend/queries/users.sql:207) (src: backend/queries/auth.sql:272) (src: backend/internal/database/atreststore/open.go#settingFlags) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_DiscardsOnlyUnreadable) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhenKeyAlreadyOpens)
27. `unseal-secrets` writes every sealed stored secret back as plaintext and deletes the `secret_key_check` row. It refuses, and changes nothing, when any stored secret does not open under `SESSION_SECRET`; the error lists those locations. (src: backend/cmd/server/secrets.go#unsealSecrets) (src: backend/internal/database/atreststore/unseal.go#Unseal) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_LeavesPlaintextAndNoCanary)
28. All three secrets commands refuse, and change nothing, while a connection named `go-help-desk` exists in the same database. The fence in `begin` counts those connections in `pg_stat_activity` and returns `ErrServerConnected`. Connections named `go-help-desk-cli` do not count. The dry run and the confirmed run are both fenced. The `adopt-secrets-key` and `unseal-secrets` tests check the fence for both runs. The `rotate-secrets` test checks only the confirmed run; its dry run reaches the same `begin` (src: backend/internal/database/atreststore/rotate.go#rotate), but no test pins that. No test pins the exclusion of `go-help-desk-cli` connections. (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/ops.go#serverAppName) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected)

## Edge cases

1. An unknown word as the first argument, for example `serve`: refused with status 2 and no server started. (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
2. The binary path repeated before a subcommand, for example `/app/server prepare-reply-search`: refused with status 2 and the entrypoint hint. (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
3. A subcommand name in capitals, for example `Unlock`: refused. (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
4. `reset-factors` with an address that matches no account, or an empty address: an error is returned. `main` then exits with status 1. (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_RefusesAnAddressItCannotFind)
5. `reset-factors` leaves the password, the must-change flag, the disabled state and the MFA failure count and lockout time unchanged. Those are `unlock`'s to change. (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone)
6. `reset-factors` on an account whose session survives: the sessions are ended in the same statement, so a session cannot keep its earlier MFA pass. (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_RevokesTheSessionsOpenedUnderTheOldFactor)
7. `reset-factors` when its statement fails: the factors stay in place. (test: backend/cmd/server/resetfactors_atomic_test.go#TestResetFactors_AFailureEndingSessionsLeavesTheFactorsInPlace)
8. `unlock` on a deleted or unknown address: refused with an error, nothing written. (test: backend/cmd/server/unlock_test.go#TestUnlock_RefusesWhatItCannotUnlock)
9. `unlock` on an OAuth client's service account: refused, and the message names the client. (test: backend/cmd/server/unlock_test.go#TestUnlock_RefusesAnOAuthClientsServiceAccount)
10. `unlock` on an instance with SAML required: the account is unlocked, and the console says the password will not sign it in. (test: backend/cmd/server/unlock_test.go#TestUnlock_SaysSoWhenThePasswordCannotSignThisAccountIn)
11. `unlock` when its audit write fails: the transaction rolls back, and the password is not printed. (test: backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing)
12. `unlock` prints the password once and the log never contains it. (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt)
13. `prepare-reply-search` run again after success: says there is nothing to do. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_RunAgainSaysThereIsNothingToDo)
14. `prepare-reply-search` while another process holds the lock: exit status 3, nothing done. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnotherRunnerHoldsTheLock)
15. `prepare-reply-search --help`: prints the usage and exits with status 0. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes)


## Flows

```mermaid
flowchart TD
    A["main: args refused? (serverArgsProblem)"] -->|yes| X2["stderr, exit 2"]
    A -->|no| R{"first argument"}
    R -->|reset-factors| RF["resetFactors: load config, one statement, audit, print"]
    R -->|prepare-reply-search| PR["prepareReplySearchCommand: flags, DATABASE_URL, lock, fill, build"]
    R -->|rotate-secrets, adopt-secrets-key, unseal-secrets| SC["secretsCommand: flags, load config, pool, dry run unless --confirm"]
    R -->|unlock| UL["unlock: load config, bcrypt, one transaction, print password"]
    R -->|none| RUN["run: the server"]
    RF --> E1["exit 0, or 1 on error"]
    PR --> E2["exit 0, 1, 2 or 3"]
    SC --> E1
    UL --> E1
```

The dispatch order in `main` and what each subcommand returns. Drawn from the code order in `main` and the exit codes the commands return. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/secrets.go#secretsCommand)

## Interfaces

### REST

Not applicable: the subcommands expose no HTTP route.

### MCP tools

Not applicable.

### UI

Not applicable. The output is printed to the terminal. The administrator's web reset is in [[settings]] and the authentication chapters.

## Configuration

- `reset-factors`, `unlock` and the three secrets commands call `config.Load`, so they need the same required variables as the server: `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET`. The secrets commands derive the at-rest key from `SESSION_SECRET`. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/secrets.go#secretsCommand)
- `prepare-reply-search` reads only `DATABASE_URL`. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand)
- `rotate-secrets` also reads `SESSION_SECRET_PREVIOUS`, from its own process environment, and no other command reads it. (src: backend/cmd/server/secrets.go#rotateSecrets)
- Variables are described in [[env-vars]].

## Events and audit

| Command | Audit action | Entity | Actor | Keys in `after` |
|---|---|---|---|---|
| `reset-factors` | `mfa_reset` | `user` | none | `source`, `os_user`, `host`, `passkeys_removed`, `totp_cleared`, `sessions_revoked` |
| `unlock` | `account_unlock` | `user` | none | `actor`, `source`, `os_user`, `host`, `passkeys_removed`, `totp_cleared`, `sessions_revoked`, `was_disabled`, `mfa_lockout_cleared`, `password_replaced`, `must_change_password` |
| `reset-factors` and `unlock`, when the account had MCP connections | `connections_revoked` | `user` | none | `connections_revoked` (a count), `connection_reason` (`mfa_reset` for `reset-factors`, `unlocked` for `unlock`) |
| `prepare-reply-search` | none | none | none | none |
| `rotate-secrets` (with `--confirm`) | `secrets_rotated` | `secrets` (no row) | none | `rotated`, `sealed`, `unreadable` (a count), `locations` (count per location prefix) |
| `adopt-secrets-key` (with `--confirm`) | `secrets_key_adopted` | `secrets` (no row) | none | `discarded` (the locations cleared), `sealed` |
| `unseal-secrets` (with `--confirm`) | `secrets_unsealed` | `secrets` (no row) | none | `unsealed` (a count) |

The `connections_revoked` entry is written inside the store's transaction, so if it cannot be written the command fails and the change is undone. The `mfa_reset` entry differs: its failure is logged and swallowed. (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (test: backend/cmd/server/connections_test.go#TestUnlock_EndsTheAccountsConnections)

The `reset-factors` and `unlock` entries carry the provenance `cli`. The three secrets entries are written with the `cli` provenance and the `secrets` entity, which has no row. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/database/atreststore/ops.go#record)

## Security notes

- These commands grant nothing a remote caller can use. Whoever can run them already has the database credentials and the server's filesystem. The comment in `resetfactors.go` gives this reasoning and rejects a recovery code, which would be a stored secret. (src: backend/cmd/server/resetfactors.go#resetFactors)
- The generated password is shown once and is not stored in readable form. It is hashed with bcrypt before the transaction. (src: backend/cmd/server/unlock.go#unlock)
- A session is ended in the same statement as the factor is cleared, so a session cannot keep the MFA pass it had before the reset. (src: backend/queries/users.sql:729)
- The console commands connect under the application name `go-help-desk-cli`. The secrets commands' fence counts only connections named `go-help-desk`, so a running server is what blocks them. (src: backend/internal/database/atreststore/ops.go#begin)

## Tests that pin it

- `backend/cmd/server/args_test.go#TestServerArgsProblem`: which arguments pass and which are refused.
- `backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument`: a child process run with a stray argument exits 2. Pinned with no database.
- `backend/cmd/server/prepare_reply_search_test.go#TestParsePrepareReplySearchFlags`: the flag rules.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes`: the usage and the exit codes.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_WithoutDATABASE_URL`: the missing-variable message.
- `backend/cmd/server/resetfactors_test.go#TestResetFactors_ClearsEveryFactorAndNothingElse`: database-backed. Clears the TOTP secret, the passkey and the enabled flag.
- `backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo`: database-backed. Checks every effect of `unlock`, including the bcrypt cost of the new hash and that another account's session survives.
- `backend/cmd/server/unlock_test.go#TestUnlock_RefusesWhatItCannotUnlock`: database-backed. An unknown, empty or deleted address is refused and prints nothing.
- `backend/cmd/server/unlock_test.go#TestUnlock_RefusesAnOAuthClientsServiceAccount`: database-backed.
- `backend/cmd/server/unlock_test.go#TestUnlock_SaysSoWhenThePasswordCannotSignThisAccountIn`: database-backed.
- `backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing`: database-backed. An injected audit failure rolls everything back.
- `backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt`: database-backed.
- `backend/cmd/server/resetfactors_test.go#TestResetFactors_WritesAnAuditEntryWithNoActorButNamingTheProcess`: database-backed. Pins the `mfa_reset` entry with `source` `cli` and no actor.
- `backend/cmd/server/resetfactors_atomic_test.go#TestResetFactors_AFailureEndingSessionsLeavesTheFactorsInPlace`: database-backed. An injected failure in the session delete leaves the factors in place.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnotherRunnerHoldsTheLock`: database-backed. Exit 3 with no DDL run.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AServerSettingLargerThanTheFlagStays`: database-backed.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_RunAgainSaysThereIsNothingToDo`: database-backed.
- `backend/cmd/server/connections_test.go#TestUnlock_EndsTheAccountsConnections`: database-backed. The `connections_revoked` entry with reason `unlocked`.
- `backend/cmd/server/connections_test.go#TestResetFactors_EndsTheAccountsConnections`: database-backed. The `connections_revoked` entry with reason `mfa_reset`.
- `backend/cmd/server/connections_test.go#TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing`: database-backed. An injected failure on the `connections_revoked` entry leaves the account unchanged.
- `backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret`: database-backed. `rotate-secrets` refuses without `SESSION_SECRET_PREVIOUS`.
- `backend/cmd/server/secrets_test.go#TestRotate_ThenStartWithNewKeyReadsSameSecrets`: database-backed. After `rotate-secrets`, a start under the new secret opens the same stored value.
- The store tests of the three secrets commands (`atreststore` `rotate_test.go`, `adopt_test.go`, `unseal_test.go`) are cited in rules 24 to 28.

The tests marked database-backed were read, not run, for this note: their bodies were checked against the claims above. The database-free tests were run and pass at e732b69b; they were not re-run at verified_at.

## Rebuild checklist

- [x] C1 Tables listed above, linked to their data notes.
- [x] C2 Not applicable: no routes.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Variables linked to [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Audit actions listed.
- [x] C7 Not applicable: no UI.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: [[adr-0026-audit-access-retention-provenance]] covers the provenance field the `cli` entries use.
- [x] C10 Open questions flagged.
- [x] C11 Each command's flags, exit codes and writes are stated here.

## Open questions

The `reset-factors` audit write failure is logged and the command still reports success. `unlock` fails instead. The code comments give the reason for each (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock).

> [!question] No test pins the swallowed failure of the `mfa_reset` entry. Is the difference between the two commands wanted? The two comments say it is.
