---
title: Environment variables
type: note
area: operations
owner_area: ops
status: draft
verified_at: c43e71efb1700cbf600935d12177da5c78c9ba94
reviewed_by: ""
code_sources:
  - backend/internal/config/**
  - backend/cmd/server/main.go
  - backend/cmd/server/jwtsecret.go
  - backend/cmd/server/prepare_reply_search.go
  - backend/cmd/server/secrets.go
  - backend/internal/testutil/dbenv/**
  - backend/internal/server/notify/email.go
  - backend/internal/server/handler_setup.go
  - backend/internal/middleware/ratelimit.go
  - docker/docker-compose.yml
  - docker/docker-compose.build.yml
  - docker/docker-compose.test.yml
  - docker/.env.example
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
  - "Rate limits and client addresses (C-05)"
  - "Rate limits (#621)"
  - "SLA Tracking (v1)"
  - "OAuth token endpoint (C-09)"
  - "First-run setup and signup links (C-16, C-17)"
migrations: []
openapi_tags: []
aliases: [env-vars, environment variables, env]
---
# Environment variables

Every environment variable the server reads, with its type, default, whether it is required, what it
changes, and whether Docker Compose passes it on from `docker/.env`. An operator sets these in
`docker/.env`; a backend engineer finds the one place that reads each of them. The loading order and
the start-up refusals are in [[configuration-loading]]; the settings an administrator changes at run
time, which are not environment variables, are in [[settings-keys]].

**Spec:** `DESIGN.md`, sections "Settings: one table (C-04, DE-9, C-20)", "Rate limits and client
addresses (C-05)", "Rate limits (#621)", "OAuth token endpoint (C-09)", "First-run setup and signup links (C-16, C-17)" and "SLA Tracking (v1)". This
note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: every variable `config.Load` reads (21 fields of `Config` plus one read directly by `Load`, 22
names); the variables read outside `Load` by server code (`SESSION_SECRET_PREVIOUS` by
`rotate-secrets`, `APP_ENV` by `main`, `DATABASE_URL` by `prepare-reply-search`); the variables the
test support code reads (`TEST_DATABASE_URL`, `CI`, `TEST_DATABASE_OPTIONAL`) and the three that
only test files read; each variable's Compose forwarding.

The counts, recomputed from the code: 21 `envconfig` tags in `config.go`; 22 names read by `Load`; 23
names the server and its console commands read in all (the 22 plus `SESSION_SECRET_PREVIOUS`; `APP_ENV`
and `DATABASE_URL` are in the 21 already); 3 names read by `testutil/dbenv`; 3 names read by test
files only. The Compose files and the test script read four more (`GHD_VERSION`, `COMPOSE_PROFILES`, `GHD_TEST_PORT`, `GHD_TEST_INSTANCE`).

Out: the checks `Load` and `run` make in order ([[configuration-loading]]); the runtime settings
([[settings-keys]]); the Compose services and profiles ([[docker-and-compose]]); the console
subcommands ([[cli-subcommands]]); the limiters themselves ([[rate-limits]]).

## Concepts

- **Environment variable**: a value read once at process start. Changing one needs a restart. There
  is no configuration file. See [[glossary#Setting]] for the database settings table that holds the
  run-time choices instead.
- **Required**: the `required:"true"` tag on a `Config` field. envconfig fails `Load` when the
  variable is not present in the environment (edge case 4).
- **Forwarded**: the variable appears in the `app` service's `environment:` block of
  `docker/docker-compose.yml` and takes its value from `docker/.env` through `${NAME}`,
  `${NAME:-default}` or `${NAME:?message}`. A key with a hard-coded value is not forwarded.
- **Load**: `config.Load`, which fills `Config` and applies the checks in rules 3 to 8.

## Data

Not applicable: environment variables are not stored. The database setting one of them can pre-set
(`sla_enabled`, see `SLA_ENABLED`) is described in [[settings-keys]] and [[data-instance-and-misc]].

## Rules

1. `Load` fills `Config` from the process environment with `envconfig.Process("", &cfg)`, with the library's default of no prefix, and there is no configuration file. (src: backend/internal/config/config.go#Load)
2. `Config` declares 21 fields with an `envconfig` tag, and `Load` reads one more name directly with `os.Getenv`, `GHD_ALLOW_ZERO_AUTH_THROTTLE`, so `Load` reads 22 names. (src: backend/internal/config/config.go#Config) (src: backend/internal/config/config.go#Load)
3. `Load` is called by the server (`run`) and by the console commands `reset-factors`, `unlock`, `email-twins`, `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets`, so each of those six needs `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET` and passes the same checks. `prepare-reply-search` does not call `Load`; it reads only `DATABASE_URL`. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL)
4. A `Load` error stops the server: `run` returns `loading config: ...` and `main` logs `fatal` at ERROR and exits with status 1. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#main)
5. `AUTH_THROTTLE_DELAY` of zero or less is refused unless `GHD_ALLOW_ZERO_AUTH_THROTTLE` is exactly `1`; the refusal text does not name that switch. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
6. A negative `AUTH_RATE_LIMIT_PER_MINUTE`, `ACTOR_RATE_LIMIT_PER_MINUTE` or `OAUTH_RATE_LIMIT_PER_MINUTE` is refused, and `0` is the documented off. `Load` tests them in that order, after `AUTH_THROTTLE_DELAY` and, for `OAUTH_RATE_LIMIT_PER_MINUTE`, after `SETUP_TOKEN`. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
7. A `SETUP_TOKEN` that is set and shorter than 16 bytes is refused, and the error names the variable and the length without echoing the value. (src: backend/internal/config/config.go#minSetupTokenLen) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
8. A bad `TRUSTED_PROXIES` entry stops the start, and the error names the entry. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
9. `Load` does not check `SESSION_SECRET`, `JWT_SECRET`, `BASE_URL`, `DATABASE_URL` or any SMTP value beyond type; those are checked later by `run` (the secrets key, `resolveJWTSecret`, the origin and issuer parsers, the migrator). A one-character `SESSION_SECRET` loads. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_Defaults)
10. `APP_ENV` has no effect on behaviour. When it is present in the environment at all, whatever its value, start logs one INFO line, `APP_ENV is set but has no effect; it is ignored`. (src: backend/cmd/server/main.go#appEnvNotice) (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)
11. A `LOG_LEVEL` that `slog.Level.UnmarshalText` cannot parse is replaced by `info` with a WARN line, written before the JSON logger is installed. (src: backend/cmd/server/main.go#run)
12. `docker/docker-compose.yml` must interpolate every name that `docker/.env.example` mentions (commented or not), except seven that the test exempts as fixed or Compose-only (`GHD_VERSION`, `COMPOSE_PROFILES`, `HTTP_BIND`, `DB_PORT`, `DATABASE_URL`, `HTTP_PORT`, `ATTACHMENT_DIR`), and five defaults are pinned by a second test. The tests read the two files; they do not run the server. (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars) (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults) (test: backend/internal/config/compose_env_test.go#TestInterpolates)
13. A database test reads its database through `dbenv.URL`, which reads `TEST_DATABASE_URL`. With no URL, the test fails when `CI` is `true` and `TEST_DATABASE_OPTIONAL` is not `1`, and is skipped otherwise. No other Go file under `backend/` reads `TEST_DATABASE_URL` with `os.Getenv` or `os.LookupEnv`. (src: backend/internal/testutil/dbenv/dbenv.go#URL) (src: backend/internal/testutil/dbenv/dbenv.go#decide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL)

## Edge cases

1. `SETUP_TOKEN` of 15 characters: refused at start; 16 characters: accepted. (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
2. A host name in `TRUSTED_PROXIES`: refused at start, and the error names the entry. A trailing comma is tolerated, a bare address is a single-address prefix, and an IPv4-mapped entry or range is read as its IPv4 form. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
3. An IPv4-mapped `TRUSTED_PROXIES` range wider than `/96` (a prefix length under 96 on a `::ffff:` address) is refused. (src: backend/internal/config/config.go#PrefixList.Decode)

> [!question] No test pins this.

4. A required variable set to the empty string: envconfig counts it as present, because it checks only whether the name is set, so `Load` does not fail on it (checked with a probe test against the library in `backend/go.mod`, envconfig 1.4.0). An empty `SESSION_SECRET` then fails the length check in `secretsKey`, and an empty `DATABASE_URL` fails in the migration step, the first database access. (src: backend/internal/config/config.go#Load) (src: backend/cmd/server/main.go#secretsKey)

> [!question] No test pins this.

5. An int, bool or duration variable set to the empty string does not get its default: `Load` fails with envconfig's parse error naming the variable, for example `AUTH_RATE_LIMIT_PER_MINUTE`. (src: backend/internal/config/config.go#Load)

> [!question] No test pins this.

6. `ATTACHMENT_DIR` set to the empty string does not get its default either: the field is empty, and the storage probe refuses it with `ATTACHMENT_DIR is empty`. (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_EmptyDirIsUnwritable)
7. An int variable is parsed by envconfig 1.4.0 with `strconv.ParseInt(value, 0, 64)`, base 0, so `010` reads as 8 and `0x10` as 16. (src: backend/internal/config/config.go#Config)

> [!question] No test pins this.

8. `SESSION_SECRET` and `SETUP_TOKEN` are measured with `len()`, which counts bytes. DESIGN.md says bytes and the refusal text says "characters"; a 16-character token of two-byte letters is 32 bytes. (src: backend/internal/config/config.go#Load) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")

> [!question] No test pins this.

9. A negative `AUTH_RATE_LIMIT_PER_MINUTE` is refused, `0` and `25` are accepted. (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)
10. A `SESSION_SECRET` of 31 bytes stops the start before the migrations run, with the schema as it was. (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
11. `JWT_SECRET` of 31 bytes is not used: a generated key replaces it. An exact published example is discarded and a warning is logged. A long real value wins. (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_ShortEnv) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_RealLongValueStillWins)
12. `SLA_ENABLED` false or unset never writes `sla_enabled` false at start. (src: backend/cmd/server/main.go#run)

> [!question] No test pins this.

13. `APP_ENV=production` still logs the ignored notice. (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)

## Flows

Not applicable as a diagram: the full start order is in [[configuration-loading]]. The table below lists only when each variable first takes effect in `run`, in the order `run` reaches them. (src: backend/cmd/server/main.go#run)

| Step | Variables used |
|---|---|
| `Load`, then the logger | all 21 fields and `GHD_ALLOW_ZERO_AUTH_THROTTLE`; `LOG_LEVEL` sets the level |
| `APP_ENV` notice | `APP_ENV` (presence only) |
| Attachment directory probe | `ATTACHMENT_DIR`; a failure is a WARN and does not stop the start |
| Insecure-secret ERROR line | `SESSION_SECRET`, `JWT_SECRET` (names only) |
| Secrets key (`secretsKey`) | `SESSION_SECRET`, before any database access |
| Migrations, then the pool | `DATABASE_URL` |
| Secrets-at-rest check | the key from `SESSION_SECRET` |
| JWT key | `JWT_SECRET` |
| Scanner warning | `CLAMAV_ADDR` and the `attachment_scan_address` setting |
| SLA pre-enable | `SLA_ENABLED` |
| Email dispatcher and status line | `SMTP_HOST`, `SMTP_FROM` (and the rest at send time) |
| Webhook dispatcher, registration, SAML, passkeys, issuer, cookies, server | `BASE_URL`, `TRUSTED_PROXIES`, `AUTH_RATE_LIMIT_PER_MINUTE`, `AUTH_THROTTLE_DELAY`, `ACTOR_RATE_LIMIT_PER_MINUTE`, `OAUTH_RATE_LIMIT_PER_MINUTE`, `SETUP_TOKEN`, session keys from `SESSION_SECRET` |
| Listener | `HTTP_PORT`, then the origin line from `BASE_URL` |

## Interfaces

### REST

Not applicable: no endpoint reads an environment variable at request time. Three endpoints report the effect of one: `GET /api/v1/setup/status` reports `token_required` from `SETUP_TOKEN` ([[setup-and-first-run]]), `GET /api/v1/admin/security-warnings` reports the keys listed under "Security warnings fed by variables" below, and `GET /api/v1/admin/settings/policy` reports `connections_base_url` (`usable` and `reason`) from `BASE_URL`. (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettingsPolicy)

### MCP tools

Not applicable: no tool reads an environment variable.

### UI

Not applicable: the variables are not shown in the UI. The admin security warnings name insecure secrets and other unsafe configuration, see below and [[configuration-loading]].

## Configuration

### Summary

Type, default and Compose forwarding for each variable. "Forwarded" means `docker/docker-compose.yml` interpolates it from `docker/.env` into the `app` container. The `app` service sets 19 keys: 17 are forwarded, and `DATABASE_URL` and `HTTP_PORT` are literals. Of the 21 `Config` fields, `APP_ENV` and `ATTACHMENT_DIR` are not set by Compose at all. (method: counted from `docker/docker-compose.yml` lines 137 to 188 and the `envconfig` tags.) (src: docker/docker-compose.yml:137)

| Variable | Type | Default | Required | Forwarded by Compose | Read in |
|---|---|---|---|---|---|
| `DATABASE_URL` | string | none | yes | no: literal, the `db` service | `Config`; also `prepare-reply-search` |
| `HTTP_PORT` | int | `8080` | no | no: literal `8080` | `Config` |
| `BASE_URL` | string | none | yes | yes, default `http://localhost:8080` | `Config` |
| `AUTH_RATE_LIMIT_PER_MINUTE` | int | `10` | no | yes, default `10` | `Config` |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | int | `600` | no | yes, default `600` | `Config` |
| `AUTH_THROTTLE_DELAY` | duration | `1s` | no | yes, default `1s` | `Config` |
| `TRUSTED_PROXIES` | IP and CIDR list | empty | no | yes, default empty | `Config` |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | int | `300` | no | yes, default `300` | `Config` |
| `SETUP_TOKEN` | string | empty | no | yes, default empty | `Config` |
| `SESSION_SECRET` | string | none | yes | yes, no default: Compose refuses to start unset | `Config`; `main` (the at-rest key and the session keys); the console commands |
| `SESSION_SECRET_PREVIOUS` | string | unset | only for `rotate-secrets` | no | `rotate-secrets` only, not `Config` |
| `JWT_SECRET` | string | empty | no | yes, default empty | `Config` |
| `SMTP_HOST` | string | empty | no | yes, default empty | `Config` |
| `SMTP_PORT` | int | `587` | no | yes, default `587` | `Config` |
| `SMTP_USER` | string | empty | no | yes, default empty | `Config` |
| `SMTP_PASSWORD` | string | empty | no | yes, default empty | `Config` |
| `SMTP_FROM` | string | empty | no | yes, default empty | `Config` |
| `SLA_ENABLED` | bool | `false` | no | yes, default `false` | `Config` |
| `ATTACHMENT_DIR` | string | `/data/attachments` | no | no: the image default, with the `attachments` bind mount at that path | `Config` |
| `CLAMAV_ADDR` | string | empty | no | yes, default empty | `Config` |
| `APP_ENV` | string | `production` (field default, has no effect) | no | no | `Config` (field `AppEnv`, unused) and `main` (presence only) |
| `LOG_LEVEL` | string | `info` | no | yes, default `info` | `Config` |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | string | unset | no | no | `Load` only, test-only |

A field's default, where it has one, is in the `envconfig` tag of `Config`. Where Compose forwards a variable, its `app` block repeats the default. (src: backend/internal/config/config.go#Config)

### Read outside the config package

- `APP_ENV`: `main` checks only whether it is set (`os.LookupEnv`), to log the notice in rule 10. (src: backend/cmd/server/main.go#run)
- `DATABASE_URL`: `prepare-reply-search` reads it directly with `os.Getenv`, does not call `Load`, and so needs no other variable; when it is empty the command prints `DATABASE_URL is not set` with the usage and exits 1. (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL)
- `SESSION_SECRET_PREVIOUS`: `rotate-secrets` reads it with `os.LookupEnv` in `secretsCommand`, as one of four sources of the old secret (the prompt, `--previous-secret-file` and `--previous-secret` are the others; two sources refuse). No other code reads it. (src: backend/cmd/server/secrets.go#secretsCommand) (in this change: backend/cmd/server/secrets_previous_test.go, TestReadPrevious_Sources)
- `TEST_DATABASE_URL`, `CI`, `TEST_DATABASE_OPTIONAL`: read by `dbenv.URL` only (rule 13). They are not server settings. In CI, the unit-test step of the `backend` job and the spec-test step of the site workflow set `TEST_DATABASE_OPTIONAL: "1"` because they run without a database on purpose; the integration steps set `TEST_DATABASE_URL`. See [[ci-pipelines]] and [[test-guards]]. (src: backend/internal/testutil/dbenv/dbenv.go#URL) (src: .github/workflows/ci.yml:183) (src: .github/workflows/site-openapi.yml:145)
- Test-only, read by test files and not by the server: `GHD_UPDATE_GOLDEN` (any non-empty value rewrites the golden mail files) (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride), `BENCH_LIST` (any non-empty value runs the list scale test, which is skipped without it) (test: backend/internal/database/ticketlist_scale_test.go#TestListScale), and `GHD_TEST_MAIN_ARGS` (carries the arguments to a child process) (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument).
- Read by Compose or the test script, not by Go: `GHD_VERSION` (the image tag, default `1.3.0-beta` until 1.3.0 is released, in `docker-compose.yml` and `docker-compose.build.yml`), `COMPOSE_PROFILES` (Compose's own profile list; `antivirus` turns the `clamav` service on), `HTTP_BIND` (where the app is published on the host, a port or `address:port`, default `8080`; the server does not read it), `DB_PORT` (the database's host port, always on `127.0.0.1`, default `5432`; the server does not read it), `GHD_TEST_PORT` (the host port of the test database in `docker/docker-compose.test.yml`, default `5433`) and `GHD_TEST_INSTANCE` (read by `scripts/test-db.sh` only). The rules for them are in [[docker-and-compose]]. (src: docker/docker-compose.yml:128) (src: docker/docker-compose.build.yml:19) (src: docker/docker-compose.test.yml:39)

### DATABASE_URL

- Type string. Required (`required:"true"`). No default. (src: backend/internal/config/config.go#Config)
- Read by `run` for the migrator, after `MigrateURL` rewrites a `postgres://` or `postgresql://` prefix to `pgx5://`, removes the `pool_*` parameters and leaves any other value alone, and then for the pool, named `go-help-desk`. The console commands name their pool `go-help-desk-cli`. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#MigrateURL) (src: backend/cmd/server/secrets.go#secretsCommand)
- Pool size: the server's main pool holds at most the larger of 4 and the number of CPUs (pgxpool's default), and `?pool_max_conns=20` in this URL changes that. The second pool, for the reads made inside a ticket change, holds 2 on top whatever the URL says. Keep the total over all servers below Postgres's `max_connections`. (src: backend/internal/database/db.go#New) (src: backend/cmd/server/main.go#run)
- Compose sets it to the `db` service and does not read `.env` for it. (src: docker/docker-compose.yml:106)
- A value that does not parse as a URL stops the start with the whole URL in the error (scheme rewritten to `pgx5://` in the migration step's), password included. The two parse errors differ: the migration step's quotes the URL, the pool's masks the password. See Security notes. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/cmd/server/main.go#run)

### HTTP_PORT

- Type int. Default `8080`. (src: backend/internal/config/config.go#Config)
- `run` listens on `:` followed by this port, with a read timeout of 15 seconds, a write timeout of 30 seconds and an idle timeout of 120 seconds. (src: backend/cmd/server/main.go#run)
- Compose sets `HTTP_PORT: 8080` as a literal, so `docker/.env` cannot change it, and publishes `${HTTP_BIND:-8080}:8080`, so `HTTP_BIND` moves the host side. (src: docker/docker-compose.yml:104) (src: docker/docker-compose.yml:107)

### BASE_URL

- Type string. Required. Compose default `http://localhost:8080`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:107)
- It is the one origin a browser may sign in and write from: a request from another origin is refused (`403 origin_not_allowed`), and `.env.example` says to write it exactly as the address bar shows it, scheme, host and port. A value that starts with `https://` also sends HSTS on every response and marks the session cookie `Secure`. (src: backend/internal/server/server.go#New) (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: docker/.env.example#"It is also the ONLY origin browsers may sign in and write from") (doc: docs/upgrade-notes-1.3.0.md, section "First: `BASE_URL` must be exactly the address people type (From 1.2)")
- Its other consumers: the passkey relying party, the MCP connections issuer, the webhook dispatcher, the registration and password-reset links in mail, the SAML service-provider URLs, the default OIDC callback `BASE_URL` + `/api/v1/auth/oidc/callback`, and `usableBaseURL`, which decides whether a fresh install starts with MCP connections on. The parse rules are in [[configuration-loading]]. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/handler_setup.go#Server.handleSetup)
- Feeds the security warnings `origin_refused`, `passkeys` and `mcp_connections_need_https`. (src: backend/internal/server/handler_admin_settings.go#securityWarnings)

### AUTH_RATE_LIMIT_PER_MINUTE

- Type int. Default `10`. Compose default `10`. `0` turns off, a negative value stops the start (rule 6). (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (src: docker/docker-compose.yml:116)
- Built once by `New` into the `auth` limiter (`loginLimiter`) with a one-minute window. Every figure below is this limiter, and each key keeps its own count. (src: backend/internal/server/server.go#New)
- The code paths that use it, with the keys they count under (the seven client-address keys use the connecting or forwarded address, an IPv6 address counted by its `/64`, `ticket.ClientPrefix`):

| Budget | Key | Counted in |
|---|---|---|
| failed sign-in, per account, with the tarpit | `login:` followed by the hex SHA-256 of the lowercased, trimmed address typed | `Server.countFailedSignIn`, `Server.tarpitIfExceeded` (src: backend/internal/server/handler_auth.go#loginRateKey) |
| a wrong current password: the change form and `POST /me/reauth` | `change-password:<user id>` | `Server.verifyOwnPassword` |
| signup | `signup:<client prefix>` | `Server.handleSignup` |
| verify-email, `GET` and `POST` | `verify-email:<client prefix>` | `Server.handleLookupVerification`, `Server.handleVerifyEmail` |
| guest ticket form | `guest-submit:<client prefix>` | `Server.handleGuestCreateTicket` |
| guest follow-up | `guest-submit:<client prefix>` (the same key as the form) | `Server.handleGuestFollowUp` |
| guest field lookup | `guest-fields:<client prefix>` | `Server.handleGuestFields` |
| guest link resend | `guest-resend:<client prefix>` | `Server.handleGuestResend` |
| forgot password, and the sign-in refusal that mails a reset | `forgot-password:<client prefix>` | `Server.handleForgotPassword`, `Server.handleLocalLogin` |
| reset password | `reset-password:<client prefix>` | `Server.handleResetPassword` |

- The field comment lists the same surfaces: the sign-in failure count and its tarpit, the wrong-current-password count, and every per-address budget that shares the figure. DESIGN.md "Rate limits (#621)" lists the same budgets, with the same keys. (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (spec: DESIGN.md, section "Rate limits (#621)")

- The field comment says the server test harness runs with `0`, because a suite that signs in hundreds of times a second is not an attack; `Load` accepts `0`. (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)
- Since: the upgrade notes list it under the compose-forwarded variables and say a negative value now stops the start. (doc: docs/upgrade-notes-1.3.0.md, section "New Environment Variables (Compose-Forwarded)")

### OAUTH_RATE_LIMIT_PER_MINUTE

- Type int. Default `600`. Compose default `600`. `Load` refuses a negative value; `0` turns the limit off. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:126) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative)
- It is the figure of one limiter, `oauth-token`, which `POST /oauth/token` on the OAuth router (MCP connections, `handleConnectionToken`) checks before it spends a code or refresh token, keyed on the client address with an IPv6 address as its `/64`. Registration, authorization, revocation and the consent page have fixed budgets of their own. (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (src: backend/internal/server/connections.go#Server.oauthLimitKey) (test: backend/internal/server/connections_test.go#TestOAuthLimiters_TokenFollowsConfig) (test: backend/internal/server/connections_test.go#TestOAuthLimitKey)
- Over the budget the answer is `429 temporarily_unavailable` with `Retry-After`; a counter fault is `500 server_error`. (src: backend/internal/server/connections.go#oauthAllow) (test: backend/internal/server/connections_test.go#TestOAuthAllow)
- `POST /api/v1/auth/oauth/token` (client credentials) does not use this figure and has no limiter of its own. (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
- Since 1.3.0, with MCP connections. (doc: docs/upgrade-notes-1.3.0.md, section "New Environment Variables (Compose-Forwarded)")

### AUTH_THROTTLE_DELAY

- Type duration, in `time.ParseDuration` syntax. Default `1s`. Compose default `1s`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:117)
- A value of zero or less is refused unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
- `New` copies it to `loginThrottleDelay`; a sign-in, or a wrong current password, for a key that has spent its `AUTH_RATE_LIMIT_PER_MINUTE` budget waits this long before the password is checked, and the right password still works. (src: backend/internal/server/server.go#New) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded)
- The field comment says the budget caps the status code and that this delay is what limits throughput. (src: backend/internal/config/config.go#Config.AuthThrottleDelay)

### TRUSTED_PROXIES

- Type comma-separated list of IP addresses and CIDR ranges. Default empty, which trusts no header. Compose default empty. (src: backend/internal/config/config.go#PrefixList) (src: docker/docker-compose.yml:120)
- Parsed by `PrefixList.Decode`: entries are trimmed, empty entries are skipped, a bare address is a single-address prefix, an IPv4-mapped address or range is its IPv4 form, a mapped range wider than `/96` is refused, other ranges are masked, and a bad entry stops the start naming it. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
- The client-address middleware is outermost on the main router and on the OAuth router. With no list it reports the connecting address and reads nothing else. When the connecting address is in the list it joins every `X-Forwarded-For` line, splits on commas, reads from the right, skips entries that are themselves listed, and takes the first that is not; an entry may carry a port or brackets; an entry that is not an address stops the walk and the connecting address wins. Only `X-Forwarded-For` is read. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#clientFor) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress_OnlyXForwardedFor) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- With it empty and OAuth requests arriving from a private or loopback address while `BASE_URL` names a real host, the server sets a per-process flag that the security warning `trusted_proxies_unset` reports, and the connections start-up line says the limits count the connecting address. (src: backend/internal/server/connections.go#Server.noteUnlistedProxy) (src: backend/internal/server/connections.go#Server.LogConnectionsNotice) (test: backend/internal/server/connections_test.go#TestOAuthLimitKey_NoticesAnUnlistedProxy)
- It also decides the address behind the sign-in share and the trusted-networks exemption ([[local-auth-and-passwords]]). Without it behind a proxy, everyone together gets one quarter of the sign-in turns.
- What the sign-in check does with an address:

| Situation | At sign-in | On saving trusted networks |
|---|---|---|
| The address is a proxy in `TRUSTED_PROXIES` | never exempt | allowed |
| An unlisted address that sends `X-Forwarded-For`, `X-Real-IP` or `Forwarded` | never exempt, and raises `trusted_proxies_unset` when the address is private | `400 trusted_network_is_proxy` when the list includes it |
| An unlisted proxy or gateway that sends no such header | cannot be recognised: listing it exempts everyone | the page shows the address and warns not to list a shared one |
- Since 1.3.0. (doc: docs/upgrade-notes-1.3.0.md, section "Client addresses and rate limits (From 1.2; the variables are new)")

### ACTOR_RATE_LIMIT_PER_MINUTE

- Type int. Default `300`. Compose default `300`. A negative value is refused; `0` turns it off. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:123) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_ActorRateLimitAndSetupToken)
- Read into the `actor` limiter, built by `New` with a one-minute window; a limit of `0` allows everything without a store call. DESIGN.md gives two buckets per account, `actor:user:<user id>:session` and `actor:user:<user id>:machine`, of this size each. (src: backend/internal/server/server.go#New) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- Since 1.3.0. (doc: docs/upgrade-notes-1.3.0.md, section "Client addresses and rate limits (From 1.2; the variables are new)")

### SETUP_TOKEN

- Type string. Default empty. Compose default empty. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:125)
- A value of 1 to 15 bytes is refused at start. (src: backend/internal/config/config.go#minSetupTokenLen) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
- When set, `POST /api/v1/setup` must carry the same value in `setup_token`. The `409 already_configured` check comes before the token check, so a configured instance answers 409 whatever token is sent. A missing or wrong value is `403 setup_token_invalid` with the message `the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with`. Both values are hashed with SHA-256 and compared in constant time. `GET /api/v1/setup/status` returns `needed` and `token_required`. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/server/handler_setup.go#setupTokenMatches) (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenMessageNamesTheSetting) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing)
- Unset, first-run setup is open to whoever reaches the port first. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")

- Since 1.3.0. (doc: docs/upgrade-notes-1.3.0.md, section "New Environment Variables (Compose-Forwarded)")

### SESSION_SECRET

- Type string. Required. No default. (src: backend/internal/config/config.go#Config)
- Compose gives no default and fails with a message when it is unset, so `docker compose up` refuses to start. (src: docker/docker-compose.yml:110)
- Read first by `secretsKey`, which derives the at-rest key (`atrest.DeriveKey`) before any database access. A value shorter than 32 bytes fails there with `deriving secrets key: SESSION_SECRET must be at least 32 characters` (the message is `atrest.ErrSecretTooShort`) and the schema is left unmigrated. (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/atrest/atrest.go#deriveBytes) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
- Read later to derive the two session cookie keys with HKDF-SHA256, no salt, the labels `ghd session hmac v1` and `ghd session encrypt v1`. `DeriveSessionKeys` has the same 32-byte minimum, with the same message in `ErrSessionSecretTooShort`, wrapped as `deriving session keys: ...`; a short secret never reaches it, because `secretsKey` refuses first. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/domain/auth/sessionkeys.go#ErrSessionSecretTooShort) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret)
- After the migrations the start checks the key against the `secret_key_check` row (`atreststore.Open`). The start refuses and changes nothing when a stored value is sealed under another key (the message names both key ids and the `rotate-secrets` and `adopt-secrets-key` commands), and when the check row names this key but its canary does not open (the message says the row was changed or damaged and names `adopt-secrets-key`). When the row names another key (or is absent) and no stored value is sealed under another key, the row is written (INFO `secrets at rest: key check written`) or re-keyed (WARN `stored secrets key changed; no stored secrets were affected`). A changed `SESSION_SECRET` therefore stops the start only once a stored value is sealed under the old key. (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#mismatchError) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary)
- The insecure-secret check names it when it is empty, equals one of the four published examples (`change-me-in-production-this-is-really-insecure`, `change-me-in-production`, `dev-session-secret-change-me-32c`, `dev-jwt-secret-change-me`, ignoring case and surrounding space), or contains `change-me`, `changeme`, `insecure`, `example` or `placeholder`. The server still starts, logs `INSECURE CONFIGURATION: example secrets are in use` at ERROR, and the security warning `insecure_secrets` lists the name. The value is never printed. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/internal/config/insecure.go#InsecureSecret) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues)

### SESSION_SECRET_PREVIOUS

- Type string. No default. Not in `Config`, not in `docker/.env.example`, not forwarded by Compose. Never put it in `.env`, in a service's environment or in a systemd `EnvironmentFile`: it is read from the environment of the one `rotate-secrets` run and nowhere else. (src: backend/cmd/server/secrets.go#secretsCommand)
- Read only by `rotate-secrets`, from the environment of that one process, and only when it is the source given. The other sources are the hidden prompt, `--previous-secret-file PATH` (or `-` for stdin) and `--previous-secret VALUE` (which warns); exactly one may be given. The server never reads it, and neither do `adopt-secrets-key` and `unseal-secrets`. (src: backend/cmd/server/secrets.go#secretsCommand) (in this change: backend/cmd/server/secrets.go, readPrevious)
- Set but empty counts as unset: the value is not refused, the command takes the next source (the prompt on a terminal, otherwise a usage error), so a leftover `SESSION_SECRET_PREVIOUS=` line does not block a run. The environment value is not newline-trimmed: it is the value as it is, and a trailing newline in it is part of the secret. A value shorter than 32 bytes is refused, and so is one equal to `SESSION_SECRET`. Both values are derived with `atrest.DeriveKey`. (src: backend/cmd/server/secrets.go#rotateSecrets) (in this change: backend/cmd/server/secrets.go, previousFromEnv) (in this change: backend/cmd/server/secrets_previous_test.go, TestPreviousFromEnv_EmptyIsUnset) (in this change: backend/cmd/server/secrets_previous_test.go, TestReadPrevious_Sources)

### JWT_SECRET

- Type string. Default empty. Compose default empty. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:113)
- An exact published example value (case and surrounding space ignored) is discarded and treated as unset, with the WARN `JWT_SECRET is an example value from the repository and was ignored; using a generated key instead`. A value of 32 bytes or more is used as it is. Otherwise a random 32-byte key is inserted into `instance_secrets` under `jwt_signing` if absent, read back, and encoded with `base64.RawStdEncoding`, so replicas share the first one stored; the start logs `jwt signing key: using generated key stored in the database (JWT_SECRET unset or under 32 bytes)`. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleAndStoredKeyAgreeAcrossRestarts) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore)
- Read after the migrations, then `cfg.JWTSecret` holds the effective key. It signs the OAuth client-credentials access tokens and verifies bearer tokens in `ProtectMCP` and on the main router. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/server.go#Server.buildRouter)
- A value of 32 bytes or more that is a placeholder but not an exact example is used, and is flagged by `insecure_secrets`; a shorter one is replaced, so it is not flagged. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ShortPlaceholderJWTSecretIsNotFlagged)
- Since 1.3.0 (optional, generated key). (doc: docs/upgrade-notes-1.3.0.md, section "JWT Secret (`JWT_SECRET`)")

### SMTP_HOST

- Type string. Default empty. (src: backend/internal/config/config.go#Config)
- Setting `SMTP_HOST` or `SMTP_FROM` makes the environment the mail server, and a server saved on System → Email → Sending is then not used. Email is on only when both are set. When exactly one is set, `EmailStatus` says which is missing and flags a misconfiguration; start logs it at WARN, and at INFO otherwise. (src: backend/internal/config/config.go#Config.EmailEnabled) (src: backend/internal/config/config.go#Config.EmailStatus) (test: backend/internal/config/email_status_test.go#TestEmailStatus)
- With email off, `NewEmailDispatcher` parses no templates. The security warning `email` reports `enabled` and names the missing variable in `missing`. (src: backend/internal/server/notify/email.go#NewEmailDispatcher) (src: backend/internal/server/handler_admin_settings.go#Server.emailStatus)
- On a fresh install `POST /api/v1/setup` turns the two copy-recipient switches on only when email is enabled; see [[copy-recipients]]. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/database/setupstore/setupstore.go#FirstAdmin)
- The SMTP address is `SMTP_HOST:SMTP_PORT`. (src: backend/internal/server/notify/email.go#smtpOptionsFor)
- A bracketed IPv6 host (`[::1]`) and a bare one (`::1`) both dial. The dial guard refuses, before connecting, the link-local, cloud-metadata, unspecified and multicast addresses, whatever the name resolves to (the upgrade notes give the message). (src: backend/internal/server/notify/email.go#smtpOptionsFor)


### SMTP_PORT

- Type int. Default `587`. Compose default `587`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:132)
- Port `465` uses implicit TLS (TLS from the first byte, minimum TLS 1.2, the host name verified). Every other port starts in plain text and uses STARTTLS when the server offers it. (src: backend/internal/server/notify/email.go#usesImplicitTLS) (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestUsesImplicitTLS) (test: backend/internal/server/notify/smtp_tls_test.go#TestSMTPOptionsFor_PortDecidesImplicitTLS)
- With no user and no password, plain SMTP is allowed only to a loopback, RFC 1918 (10/8, 172.16/12, 192.168/16) or fc00::/7 address, judged on the address the connection reached; any other address needs STARTTLS. (src: backend/internal/server/notify/email.go#isPrivateIP) (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestIsPrivateIP) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PublicServerWithoutSTARTTLSSaysWhy)
- One delivery has a 20-second budget: the dial and the whole exchange share it, and cancelling the send stops it. (src: backend/internal/server/notify/email.go#smtpTimeout) The test `TestSendMail_StalledRelayIsBoundedByOneBudget` in `smtp_budget_test.go` pins it; that file is new on this branch, so it is named here, not cited.

### SMTP_USER

- Type string. Default empty. When set, the server sends `AUTH PLAIN` after the session is encrypted, and the send fails with `SMTP server does not offer AUTH but a user name is set` when the server does not advertise `AUTH`. With no user, no `AUTH` is sent. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UserSetButNoAUTHFails) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_NoUserNoAUTHDelivers)
- On a port other than 465, when the server does not offer STARTTLS, a set `SMTP_USER` refuses the send at any address, private or not, with `SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send`. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule)

> [!question] `docker/.env.example` has this comment block under the SMTP settings: "Both SMTP_HOST and SMTP_FROM are needed here. Without them, set up email on System → Email → Sending instead." "TLS: port 465 uses TLS from the first byte; any other port uses STARTTLS." "With SMTP_PASSWORD set, TLS is required and a send fails if the server does not offer it. Without a password, plain SMTP is allowed only to a loopback, private (10/8, 172.16/12, 192.168/16) or fc00::/7 address." The code refuses a send over plain SMTP to a private address when `SMTP_USER` is set and `SMTP_PASSWORD` is empty (the case "user only, private, no STARTTLS" in `TestSendMail_TLSRule`).

### SMTP_PASSWORD

- Type string. Default empty. A password saved on the screen is used only when the environment sets no server; the environment's password is never stored. (src: backend/internal/domain/admin/smtp.go#EffectiveSMTP) (src: backend/internal/server/notify/email.go#smtpOptionsFor)
- On a port other than 465, when the server does not offer STARTTLS, a set password refuses the send with `SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send`, so the password is never sent in clear text. The password is used only when `SMTP_USER` is set, because `AUTH` is attempted only then. (src: backend/internal/server/notify/email.go#sendMail) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PasswordWithoutSTARTTLSSaysWhy)

### SMTP_FROM

- Type string. Default empty. The sender, parsed with `net/mail` by `validateSendAddresses` before each send; an unparsable value fails the send with `invalid sender address`. (src: backend/internal/server/notify/email.go#validateSendAddresses)
- Part of the email-on rule (see `SMTP_HOST`). (src: backend/internal/config/config.go#Config.EmailEnabled)
- The help desk's own sending address, taken from this value, may not be added as a copy recipient; see [[copy-recipients]]. (src: backend/internal/server/handler_ccs.go#Server.senderAddress) (src: backend/internal/domain/ticket/cc.go#CheckCCAdd)

### SLA_ENABLED

- Type bool, parsed by `strconv.ParseBool`. Default `false`. Compose default `false`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:137)
- When `true`, `run` writes the `sla_enabled` setting to true at every start, and a failure to write stops the start (`pre-enabling SLA tracking`). It never writes false. (src: backend/cmd/server/main.go#run) (Added after verified_at: `TestRun_StartEffects` (`backend/cmd/server/start_effects_test.go`).)
- The feature is then governed by the setting, which an administrator turns on and off; the setting is read live. A test pins that the setting alone enables the sweep, with the variable unset. (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) (spec: DESIGN.md, section "SLA Tracking (v1)")

### ATTACHMENT_DIR

- Type string. Default `/data/attachments`. Not set by Compose; the `attachments` bind mount `./data/attachments` is mounted at that path. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:140)
- At start `run` calls `CheckAttachmentDir`, which makes the directory and its `tickets` subdirectory if absent and writes and removes a probe file in each; an empty value is refused with `ATTACHMENT_DIR is empty`. A failure is a WARN and uploads are refused until it passes; the check repeats on each upload and on each security-warnings read. (src: backend/cmd/server/main.go#run) (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (src: backend/internal/server/handler_attachments.go#attachSubdir) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_ProbeCoversTheTicketsDirectory) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_EmptyDirIsUnwritable)
- The site logo files are also stored under it, in a `site` subdirectory. (src: backend/internal/server/handler_logo.go#logoSubdir)
- Compose's `attachments-init` service fixes the owner of the bind mount to uid 100 and gid 101 before `app` starts. (src: docker/docker-compose.yml:60) (src: docker/docker-compose.yml:72)
- Feeds the security warning `attachment_storage`, probed on each read. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings)

### CLAMAV_ADDR

- Type string, `tcp://host:port` or `unix:///path/to/socket`. Default empty. Compose default empty. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:129) (src: backend/internal/antivirus/antivirus.go#New)
- Used when the `attachment_scan_address` setting is empty, holds a stored value that is not a JSON string, or has no row; the setting wins when set. A saved address that cannot be read is an error, not "empty": the upload is refused `500 internal_error` instead of being stored unscanned. (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/server/server.go#Server.scannerAt) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress)
- With an address from either source, the scan policy defaults to `required` unless an administrator saved one, and `required` refuses what the scanner cannot scan; with no address it defaults to `off`. (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/domain/attachment/scanpolicy.go#ScanPolicyRequired)
- At start, when neither is set, a WARN says attachment scanning is off and names `CLAMAV_ADDR` only. On arm64 the line adds a note about emulation. (src: backend/cmd/server/main.go#emitScanWarning) (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)
- Setting it needs `COMPOSE_PROFILES=antivirus` for the `clamav` service to run. (src: docker/docker-compose.yml:33)

### APP_ENV

- Type string. Field default `production`. Not forwarded by Compose and not in `.env.example`. (src: backend/internal/config/config.go#Config)
- Has no effect on behaviour (rule 10). The `IsDevelopment` helper reads the field. (src: backend/internal/config/config.go#Config.IsDevelopment) (test: backend/internal/config/config_test.go#TestLoad_WithAPPENV)
- The upgrade notes say it is no longer documented. (doc: docs/upgrade-notes-1.3.0.md, section "`APP_ENV` Variable (Removed from Documentation)")

### LOG_LEVEL

- Type text that `slog.Level.UnmarshalText` parses: `debug`, `info`, `warn` or `error`, in any letter case, with an optional offset (standard library behaviour). Default `info`. Compose default `info`. (src: backend/internal/config/config.go#Config) (src: docker/docker-compose.yml:138)
- Text that does not parse logs the WARN `invalid LOG_LEVEL, defaulting to info` to the default text handler on standard error and falls back to `info`. (src: backend/cmd/server/main.go#run)
- The JSON handler then writes to standard output at that level. (src: backend/cmd/server/main.go#run)

### GHD_ALLOW_ZERO_AUTH_THROTTLE

- Read directly by `Load`, not through `envconfig`. Only the exact value `1` has an effect. Test-only and undocumented. Not in `.env.example` and not forwarded by Compose. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)

### Security warnings fed by variables

`GET /api/v1/admin/security-warnings` reports, among others, these keys that depend on a variable. The warnings are read on each call, except where marked per process. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings) (src: backend/internal/server/handler_admin_settings.go#securityWarnings)

| Key | Variable |
|---|---|
| `insecure_secrets` | `SESSION_SECRET`, `JWT_SECRET` (names only) |
| `attachment_storage` | `ATTACHMENT_DIR` |
| `attachment_scanning` | `CLAMAV_ADDR` and the scanner settings |
| `email` | `SMTP_HOST`, `SMTP_FROM` |
| `origin_refused` | `BASE_URL` (up to five refused origins from the last 24 hours) |
| `passkeys` | `BASE_URL` (a passkey needs a domain name) |
| `mcp_connections_need_https` | `BASE_URL` |
| `trusted_proxies_unset` | `TRUSTED_PROXIES` empty (per process, stays until restart) |
| `secrets_at_rest` | `SESSION_SECRET` (the key id, per process) |

## Events and audit

Reading the environment writes no audit entry and raises no event. The `APP_ENV` notice and the warnings above are log lines only. The one exception is the start's secrets check, which uses the key from `SESSION_SECRET`: when it seals plaintext that was already stored, it writes a `secrets_sealed` entry with the system provenance. (src: backend/internal/database/atreststore/ops.go#recordSealed) (src: backend/internal/database/atreststore/open.go#Open)

## Security notes

- `SESSION_SECRET` and `JWT_SECRET` sign sessions and bearer tokens. The published example values are refused or flagged (`insecure.go`). The rules are in [[configuration-loading]] and [[secrets-and-crypto]].
- `SESSION_SECRET` also seals the stored secrets: the write-only settings (`admin.SecretKeys`), each webhook's signing secret and each TOTP secret. Losing it, or changing it without `rotate-secrets`, leaves those values unreadable. A backup of the database then holds only ciphertext for them. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/database/atreststore/open.go#allLocations) (doc: docs/upgrade-notes-1.3.0.md, section "Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)")
- The old `SESSION_SECRET` is a second copy of a secret. Give it to `rotate-secrets` at its hidden prompt, in a file, or as `SESSION_SECRET_PREVIOUS` in that one command's environment. Never put it in `docker/.env` (Compose reads that file when it resolves `-e SESSION_SECRET_PREVIOUS`) or in `.env`. (src: backend/cmd/server/secrets.go#secretsCommand)
- `SMTP_PASSWORD` is sent only over TLS: implicit TLS on port 465, STARTTLS on any other port. With no user and no password, plain SMTP is allowed only to a private address. (src: backend/internal/server/notify/email.go#sendMail)
- `TRUSTED_PROXIES` decides whose `X-Forwarded-For` counts. A range wide enough to include clients lets them name any address, and with it empty behind a proxy every visitor shares the proxy's address and so one budget per route. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- `SETUP_TOKEN` is the only guard on first-run setup when it is set, and setup has no rate limit. Unset, setup is open to whoever reaches the port first. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/config/config.go#minSetupTokenLen)
- The insecure-secret line, the `SETUP_TOKEN` refusal and the mismatch message name variables and key ids only, never a value. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/internal/database/atreststore/open.go#mismatchError)
- One start failure does print a secret. When `DATABASE_URL` is not a URL Go can parse (for example a port that is not a number), the migration step's error quotes the whole URL with its password: `running migrations: creating migrator: failed to open database: parse "pgx5://<user>:<password>@<host>:<port>/<database>...": invalid port ...`, and `main` logs it at ERROR as `fatal`. The pool's own parse error masks the password (`xxxxxx`), but the migration runs first, so the pool's error is never reached. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrate.go#migrateReport)

> [!question] No test pins this.

## Tests that pin it

- (test: backend/internal/config/config_test.go#TestLoad_RequiredFields): a missing `DATABASE_URL` or `BASE_URL` fails. It does not test a missing `SESSION_SECRET`.
- (test: backend/internal/config/config_test.go#TestLoad_Defaults): the defaults of `HTTP_PORT`, `SMTP_PORT`, `ATTACHMENT_DIR`, `APP_ENV`, `SLA_ENABLED` and `OAUTH_RATE_LIMIT_PER_MINUTE`.
- (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay): zero, negative and the test switch.
- (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative): `-1` and `-10` refused, `0` and `25` accepted.
- (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength): 15 refused, 16 accepted.
- (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinute): a set value is read.
- (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative): negative refused.
- (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies): parsing, names and the IPv4-mapped rule.
- (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused): negative refused.
- (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars): every `.env.example` name is interpolated by the `app` service, bar seven.
- (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults): five Compose defaults.
- (test: backend/internal/config/insecure_test.go#TestInsecureSecret): the example and placeholder rule.
- (test: backend/internal/config/email_status_test.go#TestEmailStatus): the four combinations of `SMTP_HOST` and `SMTP_FROM`.
- (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice): the notice.
- (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning): the scanner warning is WARN when no address is set, and absent when one is.
- (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating): a short `SESSION_SECRET` stops `run` with no migration.
- (in this change: backend/cmd/server/secrets_previous_test.go, TestSecretsCommand_RefusalsAreUsageErrors): `rotate-secrets` refuses with no old-secret source when stdin is not a terminal, and when two sources are given.
- (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured): the status reports `token_required`, and a missing, wrong, empty, prefix, too-long or different token is refused with 403.
- (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart): an upload refused while the directory is broken succeeds after it is fixed, with no restart.
- (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule): every row of the SMTP TLS rule.
- (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide): the seven combinations of `TEST_DATABASE_URL`, `CI` and `TEST_DATABASE_OPTIONAL`.
- (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing): a `SESSION_SECRET` that does not open the stored secrets refuses the start and writes nothing.
- (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary): with nothing sealed under the old key, the start re-keys the check row.

## Rebuild checklist

- [x] C1 Not applicable: no tables. The settings row `sla_enabled` that a variable pre-sets is in [[settings-keys]].
- [x] C2 Not applicable: no routes read a variable at request time.
- [x] C3 Not applicable: no MCP tools.
- [x] C4 Every variable the server reads has an H3: the 22 names `Load` reads, plus `SESSION_SECRET_PREVIOUS`; `APP_ENV` and `DATABASE_URL` have one H3 each and the "Read outside the config package" list says where else they are read. The test-support and Compose-level variables are in that list.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 One audit entry: `secrets_sealed`, written by the start's secrets check, under Events and audit.
- [x] C7 Not applicable: no UI reads a variable.
- [x] C8 Pinning tests named above.
- [x] C9 Related ADRs: [[adr-0012-jwt-key-stored-unencrypted]] for the database-stored JWT key, [[adr-0031-secrets-sealed-under-session-secret]] for the at-rest key.
- [x] C10 Open questions flagged below.
- [x] C11 Each variable's type, default and effect is stated in its H3.
- [x] Feature-specific: the counts (21 tags, 22 names read by `Load`, 23 names read by the server and its commands, 19 keys in the `app` environment, 17 forwarded) are recomputed from `config.go`, the Compose file and the `os.Getenv` and `os.LookupEnv` calls under `backend/`.

## Open questions

- `.env.example` describes plain SMTP without a password as allowed to a private address, and the code refuses it when `SMTP_USER` is set. Both sides are quoted under the `SMTP_USER` H3; this note decides nothing.
- Edge case 8 records that `SESSION_SECRET` and `SETUP_TOKEN` are measured in bytes where the refusal text says characters.
