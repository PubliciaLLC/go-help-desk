---
title: Environment variables
type: note
area: operations
owner_area: ops
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/config/**
  - backend/cmd/server/main.go
  - backend/cmd/server/jwtsecret.go
  - backend/cmd/server/prepare_reply_search.go
  - docker/docker-compose.yml
  - docker/.env.example
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
  - "Rate limits and client addresses (C-05)"
  - "Rate limits (#621)"
  - "SLA Tracking (v1)"
migrations: []
openapi_tags: []
aliases: [env-vars, environment variables, env]
---
# Environment variables

Every environment variable the server reads at start, with its type, default, whether it is
required, what it changes, and whether Docker Compose passes it on from `docker/.env`. An operator
sets these in `docker/.env`; a backend engineer finds the one place that reads each of them. The
loading order and the start-up refusals are in [[configuration-loading]]; the settings an
administrator changes at run time, which are not environment variables, are in [[settings-keys]].

**Spec:** `DESIGN.md`, sections "Settings: one table (C-04, DE-9, C-20)", "Rate limits and client
addresses (C-05)", "Rate limits (#621)" and "SLA Tracking (v1)". This note maps the spec to the code
and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: every variable read by `config.Load` (21 fields plus one read directly by `Load`), the variables
read outside the config package (`APP_ENV`, `DATABASE_URL` by prepare-reply-search,
`SESSION_SECRET_PREVIOUS` by rotate-secrets, and `TEST_DATABASE_URL` by the test helpers), each
variable's Compose forwarding, and the test-only
variables (`GHD_ALLOW_ZERO_AUTH_THROTTLE`, and three that only test files read, listed under
"Read outside the config package").

Out: the checks `Load` and `run` make in order ([[configuration-loading]]); the runtime settings
([[settings-keys]]); the Compose services and profiles ([[docker-and-compose]]); the console
subcommands ([[cli-subcommands]]).

## Concepts

- **Environment variable**: a value read once at process start. Changing one needs a restart. There
  is no configuration file. See [[glossary#Setting]] for the database settings table that holds the
  run-time choices instead.
- **Required**: the `required:"true"` tag on a `Config` field. envconfig fails `Load` when the
  variable is not present (see [[configuration-loading]] rule 1 and edge case 7).
- **Forwarded**: the variable appears in the `app` service's `environment:` block of
  `docker/docker-compose.yml`, and takes its value from `docker/.env` through `${NAME}`,
  `${NAME:-default}` or `${NAME:?message}`.

## Data

Not applicable: environment variables are not stored. The database settings they can pre-set
(`sla_enabled`, see `SLA_ENABLED` below) are described in [[settings-keys]] and [[data-instance-and-misc]].

## Rules

1. The server reads its configuration only from the process environment, through `envconfig.Process("", &cfg)`, and has no configuration file. (src: backend/internal/config/config.go#Load)
2. `Config` declares 21 fields with an `envconfig` tag, and `Load` reads one more variable directly, `GHD_ALLOW_ZERO_AUTH_THROTTLE`, so the config package reads 22 names. (src: backend/internal/config/config.go#Config) (src: backend/internal/config/config.go#Load)
3. A `Load` error stops the start: `run` returns `loading config: ...`, and `main` logs `fatal` at ERROR and exits with status 1. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#main)
4. `AUTH_THROTTLE_DELAY` of zero or less is refused unless `GHD_ALLOW_ZERO_AUTH_THROTTLE` is `1`. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
5. A negative `ACTOR_RATE_LIMIT_PER_MINUTE` or `OAUTH_RATE_LIMIT_PER_MINUTE` is refused, because a negative limit would switch the limit off. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative)
6. A `SETUP_TOKEN` that is set and shorter than 16 bytes is refused, and the error names the variable without echoing the value. (src: backend/internal/config/config.go#minSetupTokenLen) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
7. `APP_ENV` has no effect on behaviour. When it is present in the environment at all, start logs one INFO line saying it is ignored. (src: backend/cmd/server/main.go#appEnvNotice) (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)
8. `LOG_LEVEL` that `slog.Level` cannot parse is replaced by `info` with a WARN line. (src: backend/cmd/server/main.go#run)
9. `docker/docker-compose.yml` must forward every variable named in `docker/.env.example`, except five that the test exempts as fixed or Compose-only (`GHD_VERSION`, `COMPOSE_PROFILES`, `DATABASE_URL`, `HTTP_PORT`, `ATTACHMENT_DIR`), and five defaults are pinned by a test. The test reads the two files; it does not run the server. (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars) (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults)

## Edge cases

1. `SETUP_TOKEN` of 15 characters: refused at start; 16 characters: accepted. (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
2. A host name in `TRUSTED_PROXIES`: refused at start, and the error names the entry. A trailing comma is tolerated. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
3. A required variable set to the empty string: envconfig treats it as present, so `Load` does not fail on it. An empty `SESSION_SECRET` then fails the length check in `auth.DeriveSessionKeys`, and an empty `DATABASE_URL` fails at the migration. (src: backend/internal/config/config.go#Load) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)

> [!question] No test pins edge case 3. The claim that envconfig reports a required key only when it is unset comes from the envconfig library version in `backend/go.mod`, which this note did not read.

4. `SESSION_SECRET` and `SETUP_TOKEN` are measured with `len()`, which counts bytes, but their messages say "characters". A 16-character secret with non-ASCII letters can be 32 bytes and pass the session check. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/config/config.go#Load)

> [!question] No test pins edge case 4. Is byte length the intent, and should the messages say bytes?

5. A negative `AUTH_RATE_LIMIT_PER_MINUTE`: `Load` has no check for it and accepts it. The other two rate-limit variables refuse a negative value. (src: backend/internal/config/config.go#Load)

> [!question] No test pins edge case 5. The field comment says nothing about negative values. Is accepting it intended?

## Flows

Not applicable: the order in which these variables are read and checked at start is drawn in [[configuration-loading]].

## Interfaces

### REST

Not applicable: no endpoint reads an environment variable at request time. `GET /api/v1/setup/status` reports whether `SETUP_TOKEN` is set, see [[setup-and-first-run]].

### MCP tools

Not applicable: no tool reads an environment variable.

### UI

Not applicable: the variables are not shown in the UI. The admin security warnings name insecure secrets, see [[configuration-loading]].

## Configuration

### Summary

Type, default and Compose forwarding for each variable. "Forwarded" means `docker/docker-compose.yml` passes it into the `app` container from `docker/.env`. "Not forwarded" means Compose does not set it, so the server uses the value in the Default column when the variable is absent.

| Variable | Type | Default | Required | Forwarded by Compose | Read in |
|---|---|---|---|---|---|
| `DATABASE_URL` | string | none | yes | no: fixed to the `db` service | `Config` |
| `HTTP_PORT` | int | `8080` | no | no: fixed to `8080` | `Config` |
| `BASE_URL` | string | none | yes | yes, default `http://localhost:8080` | `Config` |
| `AUTH_RATE_LIMIT_PER_MINUTE` | int | `10` | no | yes | `Config` |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | int | `600` | no | yes | `Config` |
| `AUTH_THROTTLE_DELAY` | duration | `1s` | no | yes | `Config` |
| `TRUSTED_PROXIES` | IP list | empty | no | yes | `Config` |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | int | `300` | no | yes | `Config` |
| `SETUP_TOKEN` | string | empty | no | yes | `Config` |
| `SESSION_SECRET` | string | none | yes | yes, no default (compose refuses to start unset) | `Config`; also `main` (the at-rest key) and the three secrets commands |
| `SESSION_SECRET_PREVIOUS` | string | unset | only for `rotate-secrets` | no | `secrets.go` only, read by `rotate-secrets` (not `Config`) |
| `JWT_SECRET` | string | empty | no | yes | `Config` |
| `SMTP_HOST` | string | empty | no | yes | `Config` |
| `SMTP_PORT` | int | `587` | no | yes | `Config` |
| `SMTP_USER` | string | empty | no | yes | `Config` |
| `SMTP_PASSWORD` | string | empty | no | yes | `Config` |
| `SMTP_FROM` | string | empty | no | yes | `Config` |
| `SLA_ENABLED` | bool | `false` | no | yes | `Config` |
| `ATTACHMENT_DIR` | string | `/data/attachments` | no | no: the image default, and the `attachments` bind mount | `Config` |
| `CLAMAV_ADDR` | string | empty | no | yes | `Config` |
| `APP_ENV` | string | `production` (field default, has no effect) | no | no | `Config` (field `AppEnv`, unused) and `main.go` (presence only) |
| `LOG_LEVEL` | string | `info` | no | yes | `Config` |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | string | unset | no | no | `Load` only, test-only |

A field's default, where it has one, is in the `envconfig` tag of `Config` (src: backend/internal/config/config.go#Config). Where Compose forwards a variable, its `app` block in `docker/docker-compose.yml` repeats the default.

### Read outside the config package

- `APP_ENV`: `main.go` checks only whether it is set (`os.LookupEnv`), to log the notice in rule 7. (src: backend/cmd/server/main.go#run)
- Test-only, read by test files and not by the server: `GHD_UPDATE_GOLDEN` (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride), `BENCH_LIST` (test: backend/internal/database/ticketlist_scale_test.go#TestListScale), and `GHD_TEST_MAIN_ARGS` (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument).
- `DATABASE_URL`: `prepare-reply-search` reads it directly with `os.Getenv`, and does not call `config.Load`, so it needs no other variable. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL)
- `SESSION_SECRET_PREVIOUS`: `rotate-secrets` reads it with `os.Getenv` in `secretsCommand`, and refuses without it. No other code reads it. (src: backend/cmd/server/secrets.go#secretsCommand) (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret)
- `TEST_DATABASE_URL`: test helpers read it, and it is not a server setting. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)

### DATABASE_URL

- Type string. Required (`required:"true"`). No default. (src: backend/internal/config/config.go#Config)
- Read by `main` for the migrator, after `MigrateURL` rewrites `postgres://` and `postgresql://` to `pgx5://`, and then for the pool. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#MigrateURL)
- Compose sets it to the `db` service and does not read `.env`. (src: docker/docker-compose.yml:138)
- Since: not stated in the upgrade notes.

### HTTP_PORT

- Type int. Default `8080`. (src: backend/internal/config/config.go#Config)
- `main` listens on `:` followed by this port. (src: backend/cmd/server/main.go#run)
- Compose sets `HTTP_PORT: 8080` as a literal, so `docker/.env` cannot change it, and publishes `8080:8080`. (src: docker/docker-compose.yml:153) (src: docker/docker-compose.yml:136)
- The compose test lists it as fixed in Compose, not as forwarded. (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars)

### BASE_URL

- Type string. Required. Compose default `http://localhost:8080`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:139)
- Used for cookie security, HSTS, the passkey relying party, the OAuth issuer, the webhook dispatcher and links in mail. The consumers and their parse rules are in [[configuration-loading]] rule 9. (src: backend/cmd/server/main.go#run)
- Compose forwards it. The upgrade notes say a `BASE_URL` that is not the exact address people type refuses every browser write. (doc: docs/upgrade-notes-1.3.0.md, section "First: `BASE_URL` must be exactly the address people type (From 1.2)")

### AUTH_RATE_LIMIT_PER_MINUTE

- Type int. Default `10`. Compose default `10`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:168)
- Read once into the `auth` limiter that `New` builds. (src: backend/internal/server/server.go#New)

> [!question] The field comment (config.go lines 23 to 33) says the budget caps failed password attempts per account and signup attempts per address. The `auth` limiter is also used by other counted actions (see [[configuration-loading]], the table row for this variable). Should the comment list them?

- Since: the upgrade notes list it under "Client addresses and rate limits" and in the compose-forwarded list. The notes do not say it is new. (doc: docs/upgrade-notes-1.3.0.md, section "New Environment Variables (Compose-Forwarded)")

### OAUTH_RATE_LIMIT_PER_MINUTE

- Type int. Default `600`. Compose default `600`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:178)
- `Load` refuses a negative value. Zero turns the limit off. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative)
- Built into the `oauth-token` limiter, which `/oauth/token` checks before it spends a code or refresh token. (src: backend/internal/server/server.go#Server.oauthTokenLimiter) (src: backend/internal/server/connections.go#oauthAllow)
- Since 1.3.0: the upgrade notes list it among the compose-forwarded variables, "MCP connections". (doc: docs/upgrade-notes-1.3.0.md, section "New Environment Variables (Compose-Forwarded)")

### AUTH_THROTTLE_DELAY

- Type duration. Default `1s`. Compose default `1s`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:169)
- A value of zero or less is refused unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
- Read into the login handler's delay (`loginThrottleDelay`), set by `New`. (src: backend/internal/server/server.go#Server.loginThrottleDelay)
- The sign-in delay is not a limit on the status code. The field comment says so. (src: backend/internal/config/config.go#Config)

### TRUSTED_PROXIES

- Type comma-separated list of IP addresses and CIDR ranges. Default empty, which trusts no header. (src: backend/internal/config/config.go#PrefixList)
- Parsed by `PrefixList.Decode`: entries are trimmed, empty entries are skipped, a bare address is a single-address prefix, an IPv4-mapped entry is its IPv4 form, and a bad entry stops the start. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
- Read by the client-address middleware on the main router (`buildRouter`) and on the OAuth handler (`OAuthHandler`). Only a request from a listed address has its `X-Forwarded-For` read. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler)
- Compose default is empty. (src: docker/docker-compose.yml:172)
- Since 1.3.0. (doc: docs/upgrade-notes-1.3.0.md, section "Client addresses and rate limits (From 1.2; the variables are new)")

### ACTOR_RATE_LIMIT_PER_MINUTE

- Type int. Default `300`. Compose default `300`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:175)
- A negative value is refused. Zero turns it off. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused)
- Read into the `actor` limiter, built by `New`. (src: backend/internal/server/server.go#New)
- Since 1.3.0. (doc: docs/upgrade-notes-1.3.0.md, section "Client addresses and rate limits (From 1.2; the variables are new)")

### SETUP_TOKEN

- Type string. Default empty. Compose default empty. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:177)
- A value of 1 to 15 bytes is refused at start. (src: backend/internal/config/config.go#minSetupTokenLen) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
- When set, `POST /api/v1/setup` must receive the same value, and `GET /api/v1/setup/status` reports `token_required`. (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured)

> [!question] The Compose file has the comment "Reserved: nothing reads it yet" above `SETUP_TOKEN` (docker/docker-compose.yml:176). The handler reads it, and the upgrade notes describe it as working. The comment is wrong at e732b69b. Fix the comment or the notes.

- Since 1.3.0. (doc: docs/upgrade-notes-1.3.0.md, section "New Environment Variables (Compose-Forwarded)")

### SESSION_SECRET

- Type string. Required. No default. (src: backend/internal/config/config.go#Config)
- Compose gives no default and fails with a message when it is unset, so `docker compose up` refuses to start. (src: docker/docker-compose.yml:149)
- Read by `main` to derive the session cookie keys. A value shorter than 32 bytes is refused with `SESSION_SECRET must be at least 32 characters`. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/cmd/server/main.go#run)
- Also read by `main`, before the migrations, to derive the at-rest key that seals stored secrets (`atrest.DeriveKey`, called through `secretsKey`). A value shorter than 32 bytes fails there first, wrapped as `deriving secrets key: SESSION_SECRET must be at least 32 characters`, and the schema is left unmigrated. (src: backend/cmd/server/main.go#run) (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/atrest/atrest.go#deriveBytes) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
- At each start the key is checked against the `secret_key_check` row (`atreststore.Open`). When stored secrets are sealed under another key, the start refuses and changes nothing, and the message names both key ids and the rotate-secrets and adopt-secrets-key commands. When no stored secret is sealed under another key, the row is re-keyed and the start logs `stored secret key changed; no stored secrets were affected`. A changed `SESSION_SECRET` therefore stops the start only once a secret is stored. (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#mismatchError) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary)
- The insecure-secret check names it when it is an example or placeholder. The value is never printed. (src: backend/internal/config/insecure.go#Config.InsecureSecrets)

### SESSION_SECRET_PREVIOUS

- Type string. No default. Not in `Config`, not in `docker/.env.example`, not forwarded by Compose. (src: backend/cmd/server/secrets.go#secretsCommand)
- Read only by `rotate-secrets`, from the environment of that one process. The server never reads it, and neither do the other two secrets commands. (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/secrets.go#rotateSecrets)
- Required by `rotate-secrets`: when it is empty the command refuses with `SESSION_SECRET_PREVIOUS must hold the SESSION_SECRET the stored secrets were sealed under`. (src: backend/cmd/server/secrets.go#rotateSecrets) (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret)
- The value is derived into a key the same way as `SESSION_SECRET`, and it must be at least 32 bytes. (src: backend/internal/atrest/atrest.go#DeriveKey)

### JWT_SECRET

- Type string. Default empty. Compose default empty. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:152)
- An exact published example value is discarded and treated as unset. A value of 32 bytes or more is used as it is. Otherwise a random 32-byte key is generated, inserted into `instance_secrets` under `jwt_signing` if absent, and read back. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
- The key is encoded with `base64.RawStdEncoding`. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
- Read at start after migrations, and then used to sign OAuth access tokens (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) and to verify them in the bearer-token middleware. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/server.go#Server.ProtectMCP)
- Since 1.3.0 (optional, generated key). (doc: docs/upgrade-notes-1.3.0.md, section "JWT Secret (`JWT_SECRET`)")

### SMTP_HOST

- Type string. Default empty. (src: backend/internal/config/config.go#Config)
- Email is on only when `SMTP_HOST` and `SMTP_FROM` are both set. (src: backend/internal/config/config.go#Config.EmailEnabled)
- When exactly one of the two is set, `EmailStatus` says so and reports it as a misconfiguration. (src: backend/internal/config/config.go#Config.EmailStatus) (test: backend/internal/config/email_status_test.go#TestEmailStatus)
- The SMTP address is `SMTP_HOST:SMTP_PORT`. (src: backend/internal/server/notify/email.go#smtpOptionsFor)

### SMTP_PORT

- Type int. Default `587`. (src: backend/internal/config/config.go#Config)
- Port 465 uses implicit TLS. Every other port uses STARTTLS. (src: backend/internal/server/notify/email.go#usesImplicitTLS) (src: backend/internal/server/notify/email.go#sendMail)
- Mail is refused, and no credential is sent, when the server does not offer STARTTLS and either `SMTP_PASSWORD` or `SMTP_USER` is set. Without credentials it is refused unless the server is on a private address. (src: backend/internal/server/notify/email.go#sendMail)

### SMTP_USER

- Type string. Default empty. Used for SMTP AUTH PLAIN once the session is encrypted (implicit TLS on port 465, STARTTLS otherwise). (src: backend/internal/server/notify/email.go#smtpOptionsFor) (src: backend/internal/server/notify/email.go#sendMail)
- See `SMTP_PORT` for the refusal when TLS is not offered.

### SMTP_PASSWORD

- Type string. Default empty. (src: backend/internal/server/notify/email.go#smtpOptionsFor)
- The send is refused when the server does not offer STARTTLS, so the password is never sent in clear text. (src: backend/internal/server/notify/email.go#sendMail)

### SMTP_FROM

- Type string. Default empty. The sender address, checked by `validateSendAddresses` before a send. (src: backend/internal/server/notify/email.go#validateSendAddresses)
- Part of the email-on rule above. (src: backend/internal/config/config.go#Config.EmailEnabled)

### SLA_ENABLED

- Type bool. Default `false`. Compose default `false`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:187)
- When `true`, `main` writes the `sla_enabled` setting to true at every start, and a failure to write stops the start. It never writes false. (src: backend/cmd/server/main.go#run)
- The feature is then governed by the setting, which the admin turns on and off. A test pins that the setting alone enables the sweep, with the variable unset. (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) (spec: DESIGN.md, section "SLA Tracking (v1)")

> [!question] No test pins the start-time write from `SLA_ENABLED`. The test named above covers the setting alone, not the variable.

### ATTACHMENT_DIR

- Type string. Default `/data/attachments`. Not set by Compose; the `attachments` bind mount is mounted at that path. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:190)
- At start `main` calls `CheckAttachmentDir`, which creates the directory and its `tickets` subdirectory if needed and writes a probe file into each. A failure is a warning, and uploads are refused until it passes. The check repeats on each upload. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart)
- Compose's `attachments-init` service fixes the owner of the bind mount to uid 100 and gid 101. (src: docker/docker-compose.yml:60)

### CLAMAV_ADDR

- Type string. Default empty. Compose default empty. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:179)
- Used when the `attachment_scan_address` setting is empty. The setting wins when it is set. (src: backend/internal/server/server.go#Server.scanner)
- At start, when neither is set, a warning says attachment scanning is off. (src: backend/cmd/server/main.go#emitScanWarning) (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)

### APP_ENV

- Type string. Field default `production`. Not forwarded by Compose and not in `.env.example`. (src: backend/internal/config/config.go#Config) (`docker/.env.example`)
- Has no effect. When it is present in the environment, start logs `APP_ENV is set but has no effect; it is ignored` at INFO. (src: backend/cmd/server/main.go#appEnvNotice) (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)
- The upgrade notes say it is no longer documented. (doc: docs/upgrade-notes-1.3.0.md, section "`APP_ENV` Variable (Removed from Documentation)")

### LOG_LEVEL

- Type text that `slog.Level.UnmarshalText` parses. Default `info`. Compose default `info`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:188)
- Text that does not parse logs a WARN line and falls back to `info`. (src: backend/cmd/server/main.go#run)
- The JSON handler writes to standard output at that level. (src: backend/cmd/server/main.go#run)

### GHD_ALLOW_ZERO_AUTH_THROTTLE

- Read directly by `Load`, not through `envconfig`. Only the value `1` has an effect. Test-only and undocumented. (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#Config)
- Not in `.env.example` and not forwarded by Compose.

## Events and audit

Reading the environment writes no audit entry and raises no event. The `APP_ENV` notice and the warnings above are log lines only. The one exception is the start's secrets check, which reads `SESSION_SECRET` through the at-rest key: when it seals plaintext that was already stored, it writes a `secrets_sealed` entry with the system provenance. (src: backend/internal/database/atreststore/ops.go#recordSealed) (src: backend/internal/database/atreststore/open.go#Open)

## Security notes

- `SESSION_SECRET` and `JWT_SECRET` sign sessions and bearer tokens. The published example values are refused or flagged (the `insecure.go` checks). The rules are in [[configuration-loading]] and [[secrets-and-crypto]].
- `SESSION_SECRET` also seals the stored secrets: the write-only settings (`admin.SecretKeys`), each webhook's signing secret and each TOTP secret. Losing it, or changing it without `rotate-secrets`, leaves those values unreadable. A backup of the database then holds only ciphertext for them. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/database/atreststore/open.go#allLocations) (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)")
- `SESSION_SECRET_PREVIOUS` is a second copy of a secret. Set it only in the environment of the one `rotate-secrets` run, and not in `docker/.env`, which Compose does not forward. (src: backend/cmd/server/secrets.go#secretsCommand)
- `SMTP_PASSWORD` is sent only over TLS: implicit TLS on port 465, STARTTLS on any other port. With no user and no password, plain SMTP is allowed only to a private address. (src: backend/internal/server/notify/email.go#sendMail)
- `TRUSTED_PROXIES` decides whose `X-Forwarded-For` counts. A range wide enough to include clients lets them name any address. (src: backend/internal/config/config.go#Config)
- `SETUP_TOKEN` is the only guard on first-run setup when it is set. Unset, setup is open to whoever reaches the port first. (src: backend/internal/server/handler_setup.go#Server.handleSetup)

## Tests that pin it

- `backend/internal/config/config_test.go#TestLoad_RequiredFields`: a missing `DATABASE_URL` or `BASE_URL` fails. It does not test a missing `SESSION_SECRET`.
- `backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay`: zero, negative and the test switch.
- `backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength`: 15 refused, 16 accepted.
- `backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative`: negative refused.
- `backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies`: parsing, names and the IPv4-mapped rule.
- `backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused`: negative refused.
- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: every `.env.example` name is forwarded.
- `backend/internal/config/compose_env_test.go#TestComposeEnvDefaults`: five compose defaults.
- `backend/cmd/server/appenv_test.go#TestAppEnvNotice`: the notice.
- `backend/cmd/server/scanwarning_test.go#TestScanningOffWarning`: the scanner warning is WARN when no address is set, and absent when one is.
- `backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured`: the status reports `token_required`, and a missing, wrong or prefix token is refused with 403.
- `backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart`: an upload refused while the directory is broken succeeds after it is fixed, with no restart.
- `backend/internal/config/email_status_test.go#TestEmailStatus`: the four combinations of `SMTP_HOST` and `SMTP_FROM`.
- `backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing`: a `SESSION_SECRET` that does not open the stored secrets refuses the start and writes nothing.
- `backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary`: with nothing sealed under the old key, the start re-keys the check row.
- `backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret`: `rotate-secrets` refuses without `SESSION_SECRET_PREVIOUS`.

## Rebuild checklist

- [x] C1 Not applicable: no tables. The settings rows the variables pre-set are linked in [[settings-keys]].
- [x] C2 Not applicable: no routes read a variable at request time.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Every variable read is an H3 in this note (the 22 names in the config package, plus `APP_ENV`, which `main` reads, `DATABASE_URL` as read by `prepare-reply-search`, and `SESSION_SECRET_PREVIOUS` as read by `rotate-secrets`).
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 One audit entry: `secrets_sealed`, written by the start's secrets check, under Events and audit.
- [x] C7 Not applicable: no UI reads a variable.
- [x] C8 Pinning tests named above.
- [x] C9 Related ADRs: [[adr-0012-jwt-key-stored-unencrypted]] for the database-stored JWT key.
- [x] C10 Open questions flagged below.
- [x] C11 Each variable's type, default and effect is stated in its H3.
- [x] Feature-specific: the 22-variable count is the number of names `config.go` reads, counted as the envconfig tags (21, by `grep -o 'envconfig:"[A-Z_0-9]*"' backend/internal/config/config.go | sort -u | wc -l`) plus the one `os.Getenv` call in `Load`.

## Open questions

> [!question] `SETUP_TOKEN` in `docker/docker-compose.yml` says nothing reads it. The code reads it. See the `SETUP_TOKEN` H3.

> [!question] The `AUTH_RATE_LIMIT_PER_MINUTE` field comment is narrower than its use. See the H3 for this variable.

> [!question] Edge case 4: length in bytes or characters for `SESSION_SECRET` and `SETUP_TOKEN`.

> [!question] Edge case 5: negative `AUTH_RATE_LIMIT_PER_MINUTE` is accepted. Intended?
