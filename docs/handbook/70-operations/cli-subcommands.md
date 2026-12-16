---
title: Server subcommands
type: note
area: operations
owner_area: ops
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/cmd/server/main.go
  - backend/cmd/server/args.go
  - backend/cmd/server/resetfactors.go
  - backend/cmd/server/unlock.go
  - backend/cmd/server/prepare_reply_search.go
  - backend/cmd/server/secrets.go
  - backend/cmd/server/emailtwins.go
  - backend/internal/database/atreststore/ops.go
  - backend/internal/database/atreststore/rotate.go
  - backend/internal/database/atreststore/adopt.go
  - backend/internal/database/atreststore/unseal.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/replyindex/replyindex.go
design_sections:
  - Passkeys (WebAuthn)
  - Secrets at rest (1.3.0)
  - User Management (Admin)
migrations: ["000062", "000078", "000090"]
openapi_tags: []
aliases: [subcommands, cli, reset-factors, unlock, prepare-reply-search, rotate-secrets, adopt-secrets-key, unseal-secrets, email-twins]
---
# Server subcommands

The server binary has seven subcommands that run on the server's own command line and then exit:
`reset-factors`, `unlock`, `prepare-reply-search` and `email-twins`, and three commands for the secrets at rest,
`rotate-secrets`, `adopt-secrets-key` and `unseal-secrets`. Each one is a recovery, preparation, pre-upgrade check or
secrets tool for an operator who has shell access. None of them is reachable over the network. Any
other first argument stops the binary before it starts a server.

**Spec:** `DESIGN.md`, section "Passkeys (WebAuthn)" describes the lockout that the recovery commands
answer; its sub-section "The way back in" says the way back in is a command run on the server. The
section "Secrets at rest (1.3.0)" describes the three secrets commands. `DESIGN.md` does not
describe `prepare-reply-search`; the upgrade notes do
(doc: docs/upgrade-notes-1.3.0.md, section "Search Can Include Replies (Migration 000062)").
This note maps the code. DESIGN.md wins on conflict.

## Scope

In: the dispatch in `main`, the argument refusal, and the seven commands with their flags, exit codes,
writes and output, and the store functions the secrets commands call.

Out: the web paths that do similar things (an administrator's reset of another account, and a
person's own factor changes), which are in the authentication chapters; the environment the commands
read ([[env-vars]]); the start of the server ([[configuration-loading]]); what the stored secrets are
and how they are sealed at start ([[secrets-and-crypto]]), which the three secrets commands change;
the upgrade and rollback steps that call these commands ([[upgrade-and-rollback]]); the code map of
the package ([[pkg-cmd-server]]).

See also [[email-case]] for how email addresses are stored and compared ignoring case.

## Concepts

- **Console command**: a subcommand run on the server with access to its database and environment. It is audited with the provenance `cli`, so the audit log records that it came from the server and not a session. The provenance values are in [[data-audit]].
- **Factor**: a second factor: a passkey, or the authenticator-app (TOTP) secret.
- **Reset**: remove every second factor and end every session. The password is unchanged.
- **Unlock**: a reset plus a new generated password, enabled account and cleared MFA lockout.
- **Secrets command**: one of `rotate-secrets`, `adopt-secrets-key` or `unseal-secrets`. Each changes the secrets sealed under `SESSION_SECRET` and is a dry run unless `--confirm` is given.
- **Fence**: the check at the start of each secrets command that refuses while a server is connected to the same database (rule 31).
- **Check row, canary**: the single row of `secret_key_check`: the id of the key the stored secrets were sealed under, and a known text sealed under that key. The secrets commands read and rewrite it.
- **Location**: the name of one stored secret, `settings/<key>`, `webhook_configs.secret/<webhook id>` or `users.mfa_secret/<user id>`. A location names a row and never holds a value; the commands print and audit locations, not secrets.

## Data

| Table | Role here | Data note |
|---|---|---|
| `users` | read by email (`email-twins` reads `id`, `email`, `role`, `saml_subject`, `created_at`, `deleted_at` only); factors cleared, sessions ended, password replaced and `must_change_password` set (`unlock` only) | [[data-identity-and-sessions#users]] |
| `webauthn_credentials` | every passkey of the account deleted | [[data-identity-and-sessions#webauthn_credentials]] |
| `sessions` | every session of the account deleted | [[data-identity-and-sessions#sessions]] |
| `oauth_grants`, `oauth_authorization_requests` | MCP connections and pending approvals of the account deleted | [[data-mcp-connections]] |
| `audit_log` | one entry by each command that changes an account or the secrets, plus `connections_revoked` when it ended an MCP connection | [[data-audit#audit_log]] |
| `settings` (the five write-only keys), `webhook_configs` (`secret`, `enabled`), `users` (`mfa_secret`, `mfa_fp`, `mfa_enabled`, `session_epoch`) | the stored secrets of the three secrets commands: re-sealed (`rotate-secrets`); unreadable ones cleared, which for a TOTP secret also switches the factor off and bumps the account's session epoch, for a webhook also sets `enabled` false, and for a reputation key also switches its provider off (`adopt-secrets-key`); written back as plaintext (`unseal-secrets`) | [[data-instance-and-misc#settings]], [[data-notifications#webhook_configs]], [[data-identity-and-sessions#users]] |
| `secret_key_check` | rewritten by `rotate-secrets` and `adopt-secrets-key`; deleted by `unseal-secrets` | [[data-instance-and-misc#secret_key_check]] |
| `ticket_replies` | `prepare-reply-search`: the `body_tsv` column and its trigger added when absent, the column filled, two indexes built | [[data-tickets#ticket_replies]], [[search-and-indexes]] |
| `schema_migrations` | not written by any subcommand; `prepare-reply-search` applies migration 000062's SQL without recording it | [[migration-history]] |
| `pg_stat_activity` (a Postgres view) | read by the fence of the three secrets commands | not a table of ours |

## Rules

Rules 1 to 7 apply to every subcommand (rule 5 has one exception, `email-twins`). Rules 8 to 12 are `reset-factors`, 13 to 20 are `unlock`, 21 to 28 are `prepare-reply-search`, 29 to 36 are the three secrets commands, and 37 to 42 are `email-twins`.

1. The binary refuses any first argument that is not one of the seven subcommand names, before it reads configuration or opens a database. It prints `unknown argument "<the word>". The server takes no arguments, and these commands: reset-factors, unlock, prepare-reply-search, rotate-secrets, adopt-secrets-key, unseal-secrets, email-twins.` to standard error and exits with status 2. The word is printed with Go's `%q` quoting. (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/args.go#serverSubcommands) (src: backend/cmd/server/main.go#main) (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument) (test: backend/cmd/server/args_test.go#TestServerArgs_KnowsSecretsSubcommands) (test: backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand)
2. The refusal checks only the first argument, and the match is exact and case-sensitive. Words after a valid subcommand are passed on to it. (src: backend/cmd/server/args.go#serverArgsProblem) (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
3. A first argument that starts with `/`, such as `/app/server`, gets a hint appended: ``The container's entrypoint is already the server binary: leave /app/server out, for example `docker run --rm <image> prepare-reply-search`.`` The image's entrypoint is `/app/server`, so `docker run <image> unlock <email>` reaches the command. (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/Dockerfile:145)
4. The subcommands are dispatched in `main` in this order: argument refusal, `reset-factors`, `prepare-reply-search`, the three secrets commands (any name in `secretsSubcommands`), `email-twins`, `unlock`, and then `run` for the server. Each of the five dispatches returns or exits before `run`, so no subcommand starts a server, the migrations, the schedulers or a listener. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/secrets.go#secretsSubcommands)
5. `reset-factors`, `unlock` and the three secrets commands report a failure as one `slog.Error` line named after the command, with the error, and exit with status 1; `email-twins` logs the same kind of line and exits with status 2 (rule 41). No handler has been installed on those paths, so the line is the default text form on standard error. `prepare-reply-search` does not use `slog.Error` for its own failures: it prints them on its output writer, which is standard output, and returns its own exit code (rule 26). (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/emailtwins.go#emailTwins)
6. `reset-factors`, `unlock`, `email-twins` and the three secrets commands call `config.Load`, so they need `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET` (the three variables the loader marks required) and they refuse to run on any value the loader refuses: `AUTH_THROTTLE_DELAY` not positive (unless the test-only switch `GHD_ALLOW_ZERO_AUTH_THROTTLE=1` is set), a negative `AUTH_RATE_LIMIT_PER_MINUTE`, `ACTOR_RATE_LIMIT_PER_MINUTE` or `OAUTH_RATE_LIMIT_PER_MINUTE`, and a `SETUP_TOKEN` shorter than 16 characters. They also refuse a `TRUSTED_PROXIES` entry that is not an IP address or CIDR range (`"<entry>" is not an IP address or CIDR range`) and a value that `envconfig` cannot parse as the type of its variable (an integer, a boolean or a duration); [[env-vars]] has the variables. A console command therefore fails on a bad value that has nothing to do with it. `prepare-reply-search` does not call the loader (rule 22). (src: backend/internal/config/config.go#Load) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/emailtwins.go#emailTwins)
7. Every subcommand that opens the database names its connection `go-help-desk-cli` (`application_name`), where the server names its own `go-help-desk`. The name is how a console connection is told from a running server (rule 31). (src: backend/internal/database/db.go#New) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/emailtwins.go#emailTwins)
8. `reset-factors` and `unlock` read the address from the second command-line word only (a later word is ignored), lower-case and trim it before the lookup, and treat an empty address as a usage error (`usage: /app/server reset-factors <email>` or `usage: /app/server unlock <email>`), which exits with status 1. The usage check runs before the configuration is loaded. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock)
9. `reset-factors` and `unlock` look the account up with `GetByEmail`, which matches `email = lower($1)` (every address is stored in lower case, migration 000090, so an address typed in any capitals finds its account), and the query skips a deleted account and a service account. Nothing is searched. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/database/userstore/userstore.go#Store.GetByEmail) (src: backend/queries/users.sql:30)
10. `reset-factors` clears the passkeys, the TOTP secret, its fingerprint, the last accepted TOTP step, the TOTP failed-attempt count and lock, and the TOTP enabled flag, bumps the session epoch, deletes the sessions, and deletes the MCP grants and pending approvals of the account. The `ClearFactors` query does all of that in one SQL statement and also matches a disabled account. `reset-factors` builds the store with a database handle, so the store runs the statement in one transaction of its own, tried up to three times (`dbretry.Attempts`) when Postgres aborts it for a deadlock or a serialization failure, then deletes the account's connections again (those approved while the statement waited) and writes the `connections_revoked` entry in the same transaction. It clears the failed-attempt count and the lock because they guard guesses against the secret it removes and a kept lock would refuse the re-enrolment (S-34). It does not change the password or re-enable the account: those are `unlock`'s. Afterwards the account holds no factor, so it is asked for a second step only when the rules in [[pkg-auth]] still require one. (src: backend/queries/users.sql:760) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/dbretry/dbretry.go#Attempts) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone)
11. `reset-factors` writes the audit entry `mfa_reset`, with no actor and `source` set to `cli`, after the store call has returned, in its own write; if that write fails, the failure is logged (`writing audit entry for reset-factors failed`) and the command still prints its report and exits with status 0. When the account had MCP connections, the store has already written `connections_revoked` (reason `mfa_reset`) inside its own transaction; if that entry cannot be written the command fails and nothing changes. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (test: backend/cmd/server/connections_test.go#TestResetFactors_EndsTheAccountsConnections) (test: backend/cmd/server/connections_test.go#TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing)
12. `reset-factors` prints the account's address and display name, `TOTP authenticator: cleared`, the count of passkeys removed, `Sessions revoked:   all of them`, and two closing lines: `They can now sign in with their password and will be asked to enrol again.` and `Their password is unchanged. They are signed out everywhere and must sign in again.` It prints to standard output, not to the log, and exits with status 0. Whether the person is in fact asked to enrol depends on the second-step rule of rule 10, not on this text. (src: backend/cmd/server/resetfactors.go#resetFactors)
13. `unlock` generates a 24-character password from a 57-character alphabet with `crypto/rand`, one `rand.Int` draw per character (no modulo of random bytes). The alphabet is the digits 2 to 9, the lower-case letters except `l`, and the upper-case letters except `I` and `O`; it leaves out `0`, `O`, `1`, `l` and `I`. The password is about 140 bits. (src: backend/cmd/server/unlock.go#unlockAlphabet) (src: backend/cmd/server/unlock.go#unlockPasswordLength) (src: backend/cmd/server/unlock.go#generatePassword)
14. `unlock` hashes the password with bcrypt at cost 12 (`user.ProductionBcryptCost`) before it opens the transaction, so the row lock is not held during the hash. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (test: backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo)
15. `unlock` runs the factor clearing, the account update and the audit write in one transaction, and prints the password only after the commit. It builds its store without a database handle, so `ClearFactors` and `Unlock` run on the command's own transaction and not in transactions of their own; the connection sweep and the `connections_revoked` entry therefore commit or roll back with it. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (test: backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing)
16. The `unlock` account update re-enables the account, clears the MFA failed-attempt count and lockout time, installs the new password hash, sets `must_change_password`, bumps the session epoch, and deletes the sessions, MCP grants and pending approvals again (the statement repeats what `ClearFactors` did). It matches only an account that is not deleted. It does not touch the sign-in throttle (`rate_limit_counters`), which only delays a sign-in and ends within a minute. (src: backend/queries/users.sql:149) (src: backend/internal/database/userstore/userstore.go#Store.Unlock) (src: backend/cmd/server/unlock.go#unlock)
17. The `unlock` audit entry, `account_unlock`, has no actor id and records `actor` `server console`, `source` `cli`, the operating-system user, the host (each `unknown` when it cannot be read), and whether the account was disabled. It does not record the password or its hash. If the write fails the transaction rolls back and the command fails. (src: backend/cmd/server/unlock.go#unlock) (test: backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo) (test: backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing)
18. `unlock` prints the account, the line `New password: <password>` (two spaces before it) and a closing paragraph saying the password is shown once and must be changed at the next sign-in. When SAML sign-in is required on the instance and the account is not an administrator, it adds a note that the password above will not get the account in, because a password cannot sign in such an account. Administrators keep local sign-in and get no note. The command reads the setting with `SAMLEnabled`, which answers off when the read fails, so a failed read prints no note. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/domain/user/user.go#IsLocalAuthAllowed) (src: backend/internal/domain/admin/service.go#Service.SAMLEnabled)
19. `unlock` refuses the service account of an OAuth client, and names the client: `this is the service account for OAuth client "<name>"; manage it through the client`. It tries the service-account lookup only after `GetByEmail` found nothing. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/database/userstore/userstore.go#Store.ServiceAccountName) (src: backend/queries/users.sql:24)
20. `unlock` writes the new password to the writer `main` gives it (standard output) and nowhere else: not the log, not the audit entry. (src: backend/cmd/server/unlock.go#unlock) (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt)
21. `prepare-reply-search` takes three flags: `--progress-interval` (a duration, default 30 seconds), `--maintenance-work-mem` (a string, default `1GB`) and `--batch-size` (default 1000). A positional argument, an unknown flag, a progress interval or batch size of zero or less, and an empty memory value are refused with status 2 and the usage text. The memory value is otherwise not parsed here. (src: backend/cmd/server/prepare_reply_search.go#parsePrepareReplySearchFlags) (test: backend/cmd/server/prepare_reply_search_test.go#TestParsePrepareReplySearchFlags)
22. `prepare-reply-search` needs only `DATABASE_URL`, read straight from the environment. It does not call `config.Load`, so a missing `BASE_URL` or `SESSION_SECRET` does not stop it. Without the variable it prints `prepare-reply-search: DATABASE_URL is not set` and the usage, and exits with status 1. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_WithoutDATABASE_URL)
23. `prepare-reply-search` does these steps, in this order: (a) it asks `ReplySearchReady`, which is true when both indexes `ticket_replies_body_tsv_idx` and `ticket_replies_created_at_idx` exist and are valid and ready; if so it does nothing more; (b) it takes the advisory lock (rule 25); (c) if the column, its trigger function (the one that cuts the text at 50,000 characters) and the trigger `ticket_replies_body_tsv_trg` are not all present, it applies the SQL of migration 000062 in a transaction with a short `lock_timeout` (rule 24); (d) it fills `ticket_replies.body_tsv`, as `to_tsvector('english', left(body, 50000))`, for every reply where it is NULL; (e) it builds the indexes. It does not record the migration, and every statement in that SQL is idempotent. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch) (src: backend/internal/database/migrate.go#ReplySearchSchemaSQL) (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare) (src: backend/queries/ticket_reply_search.sql:37) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AppliesTheSchemaFillsAndBuildsWithoutRecordingTheMigration)
24. The schema step asks Postgres for the locks in short attempts so it does not queue ahead of every new reply behind a long transaction: each attempt sets `lock_timeout` to 2 seconds (`LockTimeout`), an attempt that fails with SQLSTATE 55P03 is followed by a 10-second pause (`LockPause`), and after 30 attempts (`LockAttempts`) the command gives up with an error (about six minutes in all). When the column and trigger are already present it runs no DDL and takes no table lock. (src: backend/internal/database/replyindex/replyindex.go#Preparer.EnsureSchema) (src: backend/internal/database/replyindex/replyindex.go#Preparer.schemaPresent) (src: backend/internal/database/replyindex/replyindex.go#New)
25. `prepare-reply-search` takes the advisory lock `pg_try_advisory_lock(0x47484452504C59)` (`replyindex.LockKey`), the same lock the server's own background preparation takes, before any DDL. If another process holds it, the command changes nothing, prints `Reply search is already being prepared by another process (the 1.3.0 server, or another run of this command). Nothing was done. Let it finish, or stop it, then run this again.` and exits with status 3. (src: backend/internal/database/replyindex/replyindex.go#LockKey) (src: backend/internal/database/replyindex/replyindex.go#Preparer.PrepareWithSchema) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearch) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnotherRunnerHoldsTheLock)
26. `prepare-reply-search` exits with status 0 when reply search is ready (`--help` included), 1 on an error or an interruption, 2 on bad arguments or flags and 3 when another run holds the lock. An interruption by SIGINT or SIGTERM (the context `main` hands it) prints `Interrupted. Run the command again to carry on where it stopped.` The fill resumes from the committed batches. All of its output, errors and usage included, goes to standard output. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/main.go#main) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes)
27. `prepare-reply-search` raises the index-build memory setting only to the value given: the build session runs `set_config('maintenance_work_mem', ...)` only while the value is larger than the session's current setting, then prints `building <index> with maintenance_work_mem <value>` with the value the session reports, and resets the setting afterwards. A larger value the administrator set stays. The recency index (`ticket_replies_created_at_idx`) is built first, then the GIN index (`ticket_replies_body_tsv_idx`), each with `CREATE INDEX CONCURRENTLY`; an index a failed build left invalid is dropped and rebuilt. (src: backend/internal/database/replyindex/replyindex.go#Preparer.buildIndex) (src: backend/internal/database/replyindex/replyindex.go#Preparer.buildIndexes) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AServerSettingLargerThanTheFlagStays)
28. The fill walks the table in physical (ctid) windows of 100 heap blocks (`blocksPerWindow`) and fills at most `--batch-size` rows per statement, pausing 250 milliseconds between batches (the `New` default; the command does not change it) and 10 milliseconds after an empty window. A reply whose text still cannot be made into a vector (SQLSTATE 54000) gets an empty vector, a warning that names it, and is not searched. While an index builds, the command prints `building an index: <phase>, <done> of <total> blocks` every `--progress-interval`. (src: backend/internal/database/replyindex/replyindex.go#fillBatch) (src: backend/internal/database/replyindex/replyindex.go#blocksPerWindow) (src: backend/internal/database/replyindex/replyindex.go#New) (src: backend/internal/database/replyindex/replyindex.go#Preparer.fillRowsOneByOne) (src: backend/cmd/server/prepare_reply_search.go#reportIndexBuild)
29. The three secrets commands run in `main` after `prepare-reply-search` and before `unlock`. Each parses its flags, loads the configuration with `config.Load`, opens a pool named `go-help-desk-cli`, and exits with status 0 on success and 1 on any error, a usage error included. The only flag is `--confirm`; `--help` and a positional argument are usage errors (`usage: /app/server <name> [--confirm]`). (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/main.go#main)
30. Each secrets command is a dry run unless `--confirm` is given. A dry run does all of its work and writes its audit entry inside the transaction, then rolls the transaction back, so the report says what a confirmed run would do and nothing changes. A confirmed run commits. (src: backend/internal/database/atreststore/rotate.go#rotate) (src: backend/internal/database/atreststore/adopt.go#adopt) (src: backend/internal/database/atreststore/unseal.go#unseal) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_WithoutConfirmChangesNothing) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_WithoutConfirmListsAndChangesNothing) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_WithoutConfirmChangesNothing)
31. All three secrets commands refuse, and change nothing, while a connection named `go-help-desk` exists in the same database. `begin` opens the transaction, takes the transaction advisory lock `pg_advisory_xact_lock(7706601)` that also serialises server starts, and counts the rows of `pg_stat_activity` for this database whose `application_name` is `go-help-desk`, other than its own backend; a count above zero returns `ErrServerConnected`, which names the count of connections. Connections named `go-help-desk-cli` do not count. The dry run and the confirmed run are both fenced. The `adopt-secrets-key` and `unseal-secrets` tests check the fence for both runs. The `rotate-secrets` test checks only the confirmed run; its dry run reaches the same `begin`, but no test pins that. No test pins the exclusion of `go-help-desk-cli` connections. (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/ops.go#serverAppName) (src: backend/internal/database/atreststore/ops.go#ErrServerConnected) (src: backend/internal/database/atreststore/open.go#open) (src: backend/internal/database/atreststore/rotate.go#rotate) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected)
32. The three commands derive their key from `SESSION_SECRET` with `atrest.DeriveKey`, which refuses a secret shorter than 32 bytes with `ErrSecretTooShort`; `rotate-secrets` also derives the old key from `SESSION_SECRET_PREVIOUS` and wraps a refusal with the variable's name. The server derives its key with the same function (`secretsKey`) before it runs the migrations. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/cmd/server/main.go#secretsKey) (src: backend/cmd/server/secrets.go#rotateSecrets) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength)
33. `rotate-secrets` reads `SESSION_SECRET_PREVIOUS` from its own environment and refuses without it (`SESSION_SECRET_PREVIOUS must hold the SESSION_SECRET the stored secrets were sealed under`). In one transaction it re-seals every stored secret from the key that `SESSION_SECRET_PREVIOUS` derives to the key that `SESSION_SECRET` derives, seals any plaintext value under the new key, rewrites the check row with a canary under the new key, and writes `secrets_rotated`. It refuses with `ErrNoCheck` when there is no `secret_key_check` row; when the check row already names the new key it reports `The stored secrets are already under this SESSION_SECRET: nothing to do.` and writes nothing; it refuses with `ErrNeitherKey` when the row names neither key or the old key does not open the canary. A sealed value that opens under neither key is left as it is and listed (`Left as they are (they open under neither key):`). A failure part way rolls back every row. After a confirmed run it prints `Next: start the replicas with this SESSION_SECRET, then remove SESSION_SECRET_PREVIOUS.` (src: backend/cmd/server/secrets.go#rotateSecrets) (src: backend/internal/database/atreststore/rotate.go#Rotate) (src: backend/internal/database/atreststore/rotate.go#rotate) (src: backend/internal/database/atreststore/ops.go#ErrNoCheck) (src: backend/internal/database/atreststore/ops.go#ErrNeitherKey) (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhenNeitherKeyOpens) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWithoutACheckRow) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_SecondRunIsANoOp) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_FailureMidwayChangesNothing)
34. `adopt-secrets-key` is the recovery for a lost `SESSION_SECRET`. It clears each stored secret that `SESSION_SECRET` cannot open, lists the locations it clears, seals any plaintext under `SESSION_SECRET`, writes the check row under that key (an insert when there is no row, a rekey that keeps `rotated_at` when there is one), and writes `secrets_key_adopted`. It refuses with `ErrNothingToAdopt` when the check canary already opens under `SESSION_SECRET`. Clearing means: a setting is set to the empty string, and the `<provider>_enabled` setting of a reputation provider (VirusTotal, MetaDefender, PolySwarm) is set to false with its key; a webhook has its `secret` cleared and `enabled` set false, only when it held a sealed secret, so a webhook with no secret is never touched; a TOTP secret goes through `ClearUnreadableMFA`, which clears the secret and its fingerprint, sets `mfa_enabled` false and bumps `session_epoch`, which refuses the account's existing sessions from then on. (src: backend/cmd/server/secrets.go#adoptSecretsKey) (src: backend/internal/database/atreststore/adopt.go#adopt) (src: backend/internal/database/atreststore/open.go#settingsLocations) (src: backend/internal/database/atreststore/open.go#settingFlags) (src: backend/queries/users.sql:211) (src: backend/queries/auth.sql:272) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_DiscardsOnlyUnreadable) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_NeverDisablesAnUnsignedHook) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhenKeyAlreadyOpens)
35. `unseal-secrets` writes every sealed stored secret back as plaintext and deletes the `secret_key_check` row. It refuses, and changes nothing, when any stored secret does not open under `SESSION_SECRET` (a sealed value under another key counts); the error is `ErrUnreadableSecrets` and lists those locations. It does not read the check row. It is the step to take before the down migration of 000078, which refuses while anything is sealed. (src: backend/cmd/server/secrets.go#unsealSecrets) (src: backend/internal/database/atreststore/unseal.go#unseal) (src: backend/internal/database/atreststore/ops.go#ErrUnreadableSecrets) (doc: docs/upgrade-notes-1.3.0.md, section "Procedure") (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_LeavesPlaintextAndNoCanary)
36. The stored secrets the three commands work on are exactly the locations `allLocations` lists: the write-only settings (`saml_key_pem`, `oidc_client_secret`, `attachment_reputation_virustotal_key`, `attachment_reputation_metadefender_key`, `attachment_reputation_polyswarm_key`: the five keys `admin.SecretKeys` returns), the `secret` of every webhook that has one, and the `mfa_secret` of every account that has one. A setting is sealed as the JSON text of its value; each value is sealed with its location as associated data. (src: backend/internal/database/atreststore/open.go#allLocations) (src: backend/internal/database/atreststore/open.go#settingsLocations) (src: backend/internal/domain/admin/settings.go#SecretKeys) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_ReencryptsEveryLocationAndCanary)
37. `email-twins` lists the accounts that hold one address in different capitals, before an upgrade to the schema of migration 000090, and says what that migration will do with each. It writes nothing, never migrates and writes no audit entry. It runs on this build against a database that is not migrated yet, because its query reads only columns that exist at every schema version (`id`, `email`, `role`, `saml_subject`, `created_at`, `deleted_at`). (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/emailtwins.go#twinRows) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo)
38. The query selects every row whose address, compared lower-cased, is held by more than one row, deleted rows included, and ranks the rows of each group in the order the migration ranks them: a live row first, then the exactly lower-case spelling, then a row SAML did not create (`saml_subject` empty), then the oldest `created_at`, then the lower id. Rank 1 keeps the address. (src: backend/cmd/server/emailtwins.go#twinRows) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:38)
39. Each row prints its id, address, state (`live` or `deleted`), role, creation date, whether SAML created it, and the action: `keep` for the first row of a group that holds at most one live row (in a group with no live row that first row is a deleted one, and it keeps its address); `retire` for every deleted row after it (the migration renames its address to `deleted-<id>@invalid` and clears its SAML and OIDC subjects); `BLOCKS UPGRADE` for every live row of a group that holds more than one live row, the first row included. The summary line is `<n> groups, <m> blocks the upgrade.`, and a blocking group adds the instruction to rename one account of it or delete the one not wanted, then run the command again. (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo)
40. When no group exists it prints `no twins: no two accounts hold one address in different capitals (migration 000090 makes the schema refuse them).` When any address holds a character outside ASCII, whatever the groups, it adds a line naming how many do, because Postgres `lower()` follows the database's locale and Go's does not, so the two could disagree about those spellings. (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/emailtwins.go#nonASCIIRows)
41. The exit status is 0 when no group holds more than one live account, 1 when at least one does (the upgrade would be refused, so a script can gate the upgrade on it), and 2 when the command could not run (configuration, connection or query error, logged as `email-twins` with the error). (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_NoneExitsZero)
42. The operator resolves a blocking group with the web interface of the version that is running, by renaming one account or deleting the unwanted one: nothing merges or deletes a live account for them. The upgrade itself refuses while twins remain: `migrateReport` runs the same count in Go (`refuseLiveEmailTwins`) before the migrator writes a version, whenever the database is below version 90 and the build carries 90 or more, so the schema stays at the version it was at and is not left dirty; the error reads `migration 000090: <n> email address(es) are held by more than one live account, differing only in capitals. Run "server email-twins" to list them ... Nothing was changed.` The SQL of the migration asks the same question as a second guard. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:29) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (spec: DESIGN.md, section "User Management (Admin)")

## Edge cases

1. An unknown word as the first argument, for example `serve`: refused with status 2 and no server started. (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument)
2. The binary path repeated before a subcommand, for example `/app/server prepare-reply-search`: refused with status 2 and the entrypoint hint. (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
3. A subcommand name in capitals, for example `Unlock`: refused. (test: backend/cmd/server/args_test.go#TestServerArgsProblem)
4. `reset-factors` with an address that matches no account, or an empty address: an error is returned. `main` then exits with status 1. (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_RefusesAnAddressItCannotFind)
5. `reset-factors` leaves the password, the must-change flag and the disabled state unchanged, and clears the MFA failure count and lockout time. The first three are `unlock`'s to change. (test: backend/cmd/server/unlock_test.go#TestResetFactors_StillLeavesThePasswordAndTheFlagAlone)
6. `reset-factors` on an account whose session survives: the sessions are ended in the same statement, so a session cannot keep its earlier MFA pass, and another account's session stays. (test: backend/cmd/server/resetfactors_test.go#TestResetFactors_RevokesTheSessionsOpenedUnderTheOldFactor)
7. `reset-factors` when its statement fails: the factors stay in place and the same command can be run again. (test: backend/cmd/server/resetfactors_atomic_test.go#TestResetFactors_AFailureEndingSessionsLeavesTheFactorsInPlace)
8. `reset-factors` on an account with an MCP connection: the connection is deleted and one `connections_revoked` entry, reason `mfa_reset`, is written. (test: backend/cmd/server/connections_test.go#TestResetFactors_EndsTheAccountsConnections)
9. `reset-factors` when the `connections_revoked` entry cannot be written: the command fails and the factors, the session and the connection are as they were. (test: backend/cmd/server/connections_test.go#TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing)
10. `reset-factors` when the `mfa_reset` entry cannot be written: the failure is logged and the command reports success. (src: backend/cmd/server/resetfactors.go#resetFactors)

    > [!question] No test pins this.
11. `unlock` on a deleted or unknown address, or an empty one: refused with an error, nothing written, nothing printed. (test: backend/cmd/server/unlock_test.go#TestUnlock_RefusesWhatItCannotUnlock)
12. `unlock` on an OAuth client's service account: refused, and the message names the client. (test: backend/cmd/server/unlock_test.go#TestUnlock_RefusesAnOAuthClientsServiceAccount)
13. `unlock` on an instance with SAML required: the account is unlocked, and the console says the password will not sign it in; for an administrator it does not say so. (test: backend/cmd/server/unlock_test.go#TestUnlock_SaysSoWhenThePasswordCannotSignThisAccountIn)
14. `unlock` when its audit write fails: the transaction rolls back, the account is as it was (still disabled, factors, old hash, session, MFA failure count) and the password is not printed. (test: backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing)
15. `unlock` prints the password once, the log never contains it, and two runs print different passwords. (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt)
16. `unlock` on an account with an MCP connection: the connection is deleted, another account's connection stays, and exactly one `connections_revoked` entry, reason `unlocked`, is written. (test: backend/cmd/server/connections_test.go#TestUnlock_EndsTheAccountsConnections)
17. `unlock` and `reset-factors` entries both carry the provenance `cli`. (test: backend/cmd/server/provenance_test.go#TestAuditProvenance_CLIIsCLI)
18. `prepare-reply-search` run again after success: says `Reply search is already prepared; nothing to do.` (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_RunAgainSaysThereIsNothingToDo)
19. `prepare-reply-search` while another process holds the lock: exit status 3, at once, and not even the column is added. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnotherRunnerHoldsTheLock)
20. `prepare-reply-search --help`: prints the usage and exits with status 0; a bad flag prints the usage and exits with status 2. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes)
21. `prepare-reply-search` with a memory size Postgres cannot read, for example `a lot`: the flag parser accepts it, the build fails, and the command returns status 1. (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnInvalidMemorySizeIsAnError)
22. `rotate-secrets` with no `SESSION_SECRET_PREVIOUS`: refused, naming the variable. (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret)
23. `rotate-secrets` with no check row, or with a previous secret that does not match the stored key: refused, nothing changed. (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWithoutACheckRow) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhenNeitherKeyOpens)
24. `rotate-secrets` run a second time with the same keys: reports nothing to do and changes nothing, `rotated_at` included. (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_SecondRunIsANoOp)
25. `rotate-secrets` that fails part way: every row is as it was and a rerun completes. (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_FailureMidwayChangesNothing)
26. After `rotate-secrets --confirm`, a start under the new secret opens the same stored value. (test: backend/cmd/server/secrets_test.go#TestRotate_ThenStartWithNewKeyReadsSameSecrets)
27. `adopt-secrets-key` when the current key already opens the canary: refused, nothing changed. (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhenKeyAlreadyOpens)
28. `adopt-secrets-key` with a webhook that has no signing secret: left enabled and unchanged. (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_NeverDisablesAnUnsignedHook)
29. `unseal-secrets` when any value does not open: refused, the error lists the locations and says the operator must fix each through the admin API first, and nothing is restored. (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable)
30. A secrets command while a connection named `go-help-desk` is open: refused with `ErrServerConnected` and nothing changed (adopt and unseal: dry run too). (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected)
31. `email-twins` against a database with no two addresses that differ only in capitals: prints `no twins: ...` and exits 0. (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_NoneExitsZero)
32. `email-twins` with two live accounts on one address: lists both, marks them `BLOCKS UPGRADE` and exits 1; a pair of which one is deleted does not block. (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_DeletedTwinsDoNotBlock)

## Flows

```mermaid
flowchart TD
    A["main: args refused? (serverArgsProblem)"] -->|yes| X2["stderr, exit 2"]
    A -->|no| R{"first argument"}
    R -->|reset-factors| RF["resetFactors: usage check, load config, one statement, audit, print"]
    R -->|prepare-reply-search| PR["prepareReplySearchCommand: flags, DATABASE_URL, lock, schema, fill, build"]
    R -->|rotate-secrets, adopt-secrets-key, unseal-secrets| SC["secretsCommand: flags, load config, pool, fence, dry run unless --confirm"]
    R -->|email-twins| ET["emailTwins: load config, one read-only query, print, exit 0, 1 or 2"]
    R -->|unlock| UL["unlock: usage check, load config, bcrypt, one transaction, print password"]
    R -->|none| RUN["run: the server"]
    RF --> E1["exit 0, or 1 on error"]
    PR --> E2["exit 0, 1, 2 or 3"]
    SC --> E1
    UL --> E1
```

The dispatch order in `main` and what each subcommand returns. Drawn from the code order in `main` and the exit codes the commands return. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (src: backend/cmd/server/secrets.go#secretsCommand)

```mermaid
sequenceDiagram
    participant Op as Operator
    participant Cmd as secretsCommand
    participant DB as Postgres
    Op->>Cmd: rotate-secrets, adopt-secrets-key or unseal-secrets, with or without --confirm
    Cmd->>Cmd: parse flags, config.Load, derive the key(s)
    Cmd->>DB: BEGIN
    Cmd->>DB: pg_advisory_xact_lock(7706601)
    Cmd->>DB: count connections named go-help-desk
    alt a server is connected
        Cmd-->>Op: ErrServerConnected, rollback, nothing changed
    else none
        Cmd->>DB: read the check row and every location under row locks
        Cmd->>DB: write the changes and the audit entry
        alt --confirm
            Cmd->>DB: COMMIT
            Cmd-->>Op: the report, applied
        else dry run
            Cmd->>DB: ROLLBACK
            Cmd-->>Op: the report, Nothing was changed
        end
    end
```

One run of a secrets command. Drawn from the shared transaction in the store functions. (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/rotate.go#rotate) (src: backend/internal/database/atreststore/adopt.go#adopt) (src: backend/internal/database/atreststore/unseal.go#unseal)

## Interfaces

### REST

Not applicable: the subcommands expose no HTTP route.

### MCP tools

Not applicable.

### UI

Not applicable. The output is printed to the terminal. The administrator's web reset is in [[settings]] and the authentication chapters.

### Command line

How an operator reaches the commands. The image's entrypoint is `/app/server`, so `docker run <image> <command>` passes the command as the first argument, while `docker compose exec app /app/server <command>` runs the binary inside the running container (the compose service is `app`, from the `docker/` directory). (src: backend/Dockerfile:145) (doc: docs/upgrade-notes-1.3.0.md, section "The Server Refuses Command-Line Arguments It Does Not Know")

| Command | Arguments | Reads | Exit codes |
|---|---|---|---|
| `reset-factors` | `<email>` | the loader's variables (rule 6) | 0 done; 1 any error, usage included |
| `unlock` | `<email>` | the loader's variables | 0 done, password printed; 1 any error, usage included |
| `prepare-reply-search` | `[--progress-interval 30s] [--maintenance-work-mem 1GB] [--batch-size 1000]` | `DATABASE_URL` only | 0 ready or already prepared, and `--help`; 1 error or interruption; 2 bad arguments; 3 lock held |
| `rotate-secrets` | `[--confirm]` | the loader's variables, and `SESSION_SECRET_PREVIOUS` | 0 done or dry run; 1 any error, a refusal included |
| `adopt-secrets-key` | `[--confirm]` | the loader's variables | 0 done or dry run; 1 any error |
| `unseal-secrets` | `[--confirm]` | the loader's variables | 0 done or dry run; 1 any error |
| `email-twins` | none | the loader's variables | 0 no live twins; 1 a group holds more than one live account (the upgrade would be refused); 2 could not run |
| any other first word | none | nothing | 2, nothing started |

The three secrets commands refuse while the server runs (rule 31), so stop the server first. `docker/docker-compose.yml` does not pass `SESSION_SECRET_PREVIOUS` to the `app` service: it is set in the environment of the one command that reads it, and removed afterwards (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)").

The secrets commands print these lines (src: backend/cmd/server/secrets.go#rotateSecrets) (src: backend/cmd/server/secrets.go#adoptSecretsKey) (src: backend/cmd/server/secrets.go#unsealSecrets):

- `rotate-secrets`: `Rotated <n> secrets to this SESSION_SECRET, and sealed <m> plaintext secrets.` (dry run: `Would rotate <n> secrets ... and seal <m> plaintext secrets.`), the count per location prefix (`settings/`, `webhook_configs.secret/`, `users.mfa_secret/`), the unreadable list, and for a dry run `Nothing was changed. Run again with --confirm to rotate.`
- `adopt-secrets-key`: `No stored secret needs clearing.`, or `Cleared these stored secrets, which this SESSION_SECRET cannot open:` (dry run: `Would clear`) with the locations, then four guidance lines (webhooks disabled and to be given a new signing secret, TOTP accounts must enrol again, reputation providers whose keys were cleared are off, SAML and OIDC secrets are unset); then `Adopted this SESSION_SECRET; sealed <n> plaintext secrets.` or the dry-run line `Nothing was changed. Run again with --confirm to adopt this SESSION_SECRET.`
- `unseal-secrets`: `Unsealed <n> stored secrets and removed the secret key check.` or `Would unseal <n> stored secrets. Nothing was changed. Run again with --confirm to unseal.`

## Configuration

- `reset-factors`, `unlock`, `email-twins` and the three secrets commands call `config.Load`, so they need the same required variables as the server: `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET`, and fail on the loader's other refusals (rule 6). The secrets commands derive the at-rest key from `SESSION_SECRET`. (src: backend/internal/config/config.go#Load) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/secrets.go#secretsCommand)
- `prepare-reply-search` reads only `DATABASE_URL`. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand)
- `rotate-secrets` also reads `SESSION_SECRET_PREVIOUS`, from its own process environment, and no other command reads it; the server does not. (src: backend/cmd/server/secrets.go#rotateSecrets)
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

The `connections_revoked` entry is written inside the store's transaction, so if it cannot be written the command fails and the change is undone. The `mfa_reset` entry differs: its failure is logged and swallowed. (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (src: backend/internal/domain/connection/entries.go#UserRevokedEntry) (test: backend/cmd/server/connections_test.go#TestUnlock_EndsTheAccountsConnections)

The `reset-factors` and `unlock` entries carry the provenance `cli`, set on the context at the start of each command. The three secrets entries are written with the `cli` provenance and the `secrets` entity, which has no row (`entity_id` is the nil UUID); they are written in the command's transaction, so a dry run leaves none. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/database/atreststore/ops.go#record) (test: backend/cmd/server/provenance_test.go#TestAuditProvenance_CLIIsCLI)

## Security notes

- These commands grant nothing a remote caller can use. Whoever can run them already has the database credentials and the server's filesystem. The comment in `resetfactors.go` gives this reasoning and rejects a recovery code, which would be a stored secret. (src: backend/cmd/server/resetfactors.go#resetFactors)
- The generated password is shown once and is not stored in readable form. It is hashed with bcrypt before the transaction, and the new account state is the only record of it. (src: backend/cmd/server/unlock.go#unlock)
- A session is ended in the same statement as the factor is cleared, so a session cannot keep the MFA pass it had before the reset. (src: backend/queries/users.sql:760)
- `email-twins` is read-only and prints addresses of accounts to the operator's terminal; it needs the same shell and database access as the other commands. (src: backend/cmd/server/emailtwins.go#emailTwins)
- The console commands connect under the application name `go-help-desk-cli`. The secrets commands' fence counts only connections named `go-help-desk`, so a running server is what blocks them. (src: backend/internal/database/atreststore/ops.go#begin)
- The secrets commands print locations and counts, never a value; the `secrets_*` entries hold the same. (src: backend/internal/database/atreststore/ops.go#record) (src: backend/cmd/server/secrets.go#printList)
- `unlock` reads no throttle or counter before it runs: the only guard is shell access to the server. (src: backend/cmd/server/unlock.go#unlock)

## Tests that pin it

- `backend/cmd/server/args_test.go#TestServerArgsProblem`: which arguments pass and which are refused.
- `backend/cmd/server/args_test.go#TestServerArgs_KnowsSecretsSubcommands`: the three secrets commands pass the argument guard and are listed in it.
- `backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand`: `email-twins` passes the argument guard and is listed in `serverSubcommands` (database-free).
- `backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo`, `#TestEmailTwinsCommand_DeletedTwinsDoNotBlock` and `#TestEmailTwinsCommand_NoneExitsZero`: database-backed. The listing, the actions and the exit status.
- `backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument`: a child process run with a stray argument exits 2. Pinned with no database.
- `backend/cmd/server/prepare_reply_search_test.go#TestParsePrepareReplySearchFlags`: the flag rules.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes`: the usage and the exit codes.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_WithoutDATABASE_URL`: the missing-variable message.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL`: database-backed. No other server variable is needed.
- `backend/cmd/server/resetfactors_test.go#TestResetFactors_ClearsEveryFactorAndNothingElse`: database-backed. Clears the TOTP secret, the passkey and the enabled flag, and leaves the password, role, disabled flag and address.
- `backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo`: database-backed. Checks every effect of `unlock`, including the bcrypt cost of the new hash and that another account's session survives.
- `backend/cmd/server/unlock_test.go#TestUnlock_RefusesWhatItCannotUnlock`: database-backed. An unknown, empty or deleted address is refused and prints nothing.
- `backend/cmd/server/unlock_test.go#TestUnlock_RefusesAnOAuthClientsServiceAccount`: database-backed.
- `backend/cmd/server/unlock_test.go#TestUnlock_SaysSoWhenThePasswordCannotSignThisAccountIn`: database-backed.
- `backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing`: database-backed. An injected audit failure rolls everything back.
- `backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt`: database-backed.
- `backend/cmd/server/resetfactors_test.go#TestResetFactors_WritesAnAuditEntryWithNoActorButNamingTheProcess`: database-backed. Pins the `mfa_reset` entry with `source` `cli` and no actor.
- `backend/cmd/server/resetfactors_atomic_test.go#TestResetFactors_AFailureEndingSessionsLeavesTheFactorsInPlace`: database-backed. An injected failure in the session delete leaves the factors in place.
- `backend/cmd/server/provenance_test.go#TestAuditProvenance_CLIIsCLI`: database-backed. `account_unlock` and `mfa_reset` carry the provenance `cli`.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AppliesTheSchemaFillsAndBuildsWithoutRecordingTheMigration`: database-backed. The schema, the fill and the indexes, with `schema_migrations` unchanged.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AnotherRunnerHoldsTheLock`: database-backed. Exit 3 with no DDL run.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_AServerSettingLargerThanTheFlagStays`: database-backed.
- `backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearch_RunAgainSaysThereIsNothingToDo`: database-backed.
- `backend/cmd/server/connections_test.go#TestUnlock_EndsTheAccountsConnections`: database-backed. The `connections_revoked` entry with reason `unlocked`.
- `backend/cmd/server/connections_test.go#TestResetFactors_EndsTheAccountsConnections`: database-backed. The `connections_revoked` entry with reason `mfa_reset`.
- `backend/cmd/server/connections_test.go#TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing`: database-backed. An injected failure on the `connections_revoked` entry leaves the account unchanged.
- `backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret`: database-backed. `rotate-secrets` refuses without `SESSION_SECRET_PREVIOUS`.
- `backend/cmd/server/secrets_test.go#TestRotate_ThenStartWithNewKeyReadsSameSecrets`: database-backed. After `rotate-secrets`, a start under the new secret opens the same stored value.
- `backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength`: a `SESSION_SECRET` of 31 characters is refused and 32 accepted by the key derivation the commands share.
- The store tests of the three secrets commands (`atreststore` `rotate_test.go`, `adopt_test.go`, `unseal_test.go`) are cited in rules 30 to 36 and edge cases 22 to 30. All of them are database-backed.

Database-backed tests call `dbenv.URL`: without `TEST_DATABASE_URL` they skip, and with `CI=true` and no `TEST_DATABASE_OPTIONAL=1` they fail (see [[backend-integration-tests]]). The database-backed tests were read, not run, for this note: their bodies were checked against the claims above. The database-free tests were run and pass at 075d1109ff3d: `TestServerArgsProblem`, `TestServerArgs_KnowsSecretsSubcommands`, `TestServerArgs_EmailTwinsIsACommand`, `TestMainRefusesAStrayArgument`, `TestParsePrepareReplySearchFlags`, `TestPrepareReplySearchCommand_UsageAndExitCodes`, `TestPrepareReplySearchCommand_WithoutDATABASE_URL` and `TestSecretsKey_MinimumLength`.

## Rebuild checklist

- [x] C1 Tables listed above, linked to their data notes.
- [x] C2 Not applicable: no routes.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Variables linked to [[env-vars]].
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Audit actions listed.
- [x] C7 Not applicable: no UI.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: [[adr-0026-audit-access-retention-provenance]] covers the provenance field the `cli` entries use; [[adr-0031-secrets-sealed-under-session-secret]] covers the sealing the three secrets commands operate on.
- [x] C10 Open questions flagged.
- [x] C11 Each command's flags, exit codes and writes are stated here.

To rebuild: a `main` that refuses an unknown first argument with status 2 and otherwise dispatches in the order of rule 4; `email-twins` as one read-only query that exits 0, 1 or 2 (rules 37 to 42); five commands (`reset-factors`, `unlock` and the three secrets commands) that load the configuration, name their connection `go-help-desk-cli` and exit 1 on any error; `ClearFactors` as one statement that also clears the TOTP failure lock; `unlock` as one transaction with the password printed after the commit; `prepare-reply-search` with the exit codes 0 to 3 and the advisory lock; and the three secrets commands over one fenced, dry-run-by-default transaction. The tests in the list above are the acceptance checks.

## Open questions

Two behaviours above are stated from the code and no test pins them: the swallowed failure of the `mfa_reset` entry (edge case 10), and the dry run of `rotate-secrets` meeting the fence (rule 31).
