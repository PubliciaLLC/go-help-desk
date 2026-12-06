---
title: Configuration loading
type: note
area: architecture
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/config/config.go
  - backend/internal/config/insecure.go
  - backend/cmd/server/main.go
  - backend/cmd/server/jwtsecret.go
  - backend/cmd/server/passkeys.go
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
  - Rate limits and client addresses (C-05)
  - Rate limits (#621)
  - Authentication Methods
  - SLA Tracking (v1)
  - One request policy
migrations: []
openapi_tags: []
aliases: [config, environment variables, envconfig, config.Load]
---
# Configuration loading

This note says how the server reads its configuration at start: the environment variables,
their types, defaults and validation, what stops the server and what only warns, how
`BASE_URL` and `TRUSTED_PROXIES` are parsed, and which things live in the database settings
table instead. Operators and backend engineers use it; [[env-vars]] is the operator's
reference for each variable.

**Spec:** `DESIGN.md`, sections "Settings: one table (C-04, DE-9, C-20)", "Rate limits and
client addresses (C-05)", "Rate limits (#621)", "Authentication Methods" and "SLA Tracking
(v1)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins
on conflict.

## Scope

In: `config.Load`, the `Config` struct, every variable it reads, the checks in `Load` and the
later checks in `run` that depend on configuration, the secret warnings, the split between
environment and settings.

Out: one H3 per variable with operator advice ([[env-vars]]); every settings key
([[settings-keys]]); Docker Compose forwarding ([[docker-and-compose]]); secrets handling
in depth ([[secrets-and-crypto]]); the rate limits themselves ([[rate-limits]]).

## Concepts

- **Environment configuration**: read once at process start from the environment by
  `envconfig.Process("", &cfg)`. Changing it needs a restart. There is no configuration
  file.
- **Setting**: a row in the `settings` table, written by an administrator through the API and
  read live on every use. See [[glossary#Setting]].
- **Startup refusal**: `run` returns an error, `main` logs `fatal` at ERROR and exits with
  status 1.
- **Startup warning**: a log line; the server starts.
- **BASE_URL**: the address people type to reach the help desk. See [[glossary#BASE_URL]].
- **Trusted proxies**: see [[glossary#Trusted proxies]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `instance_secrets` | `jwt_signing` row inserted if absent and read when `JWT_SECRET` is unset, short or an example | [[data-instance-and-misc]] |
| `settings` | `sla_enabled` set to true at start when `SLA_ENABLED=true`; `attachment_scan_address` read for the scan warning | [[data-instance-and-misc]], [[settings-keys]] |

## The variables

`Config` has 21 fields, each read from the variable named in its `envconfig` tag. A 22nd
variable, `GHD_ALLOW_ZERO_AUTH_THROTTLE`, is read directly by `Load`. (src: backend/internal/config/config.go#Config)

| Variable | Go type | Default | Required | Checked by | Effect |
|---|---|---|---|---|---|
| `DATABASE_URL` | string | none | yes | envconfig; then migrations and pool ping | Postgres DSN. `postgres://` and `postgresql://` are rewritten to `pgx5://` for the migrator. |
| `HTTP_PORT` | int | `8080` | no | envconfig (must parse as int) | Listen address `:<port>`. |
| `BASE_URL` | string | none | yes | envconfig; parsed in several places (rule 9) | Origin guard, cookies, HSTS, passkeys, OAuth issuer, links in mail and webhooks. |
| `AUTH_RATE_LIMIT_PER_MINUTE` | int | `10` | no | envconfig only | The per-minute budget of the one limiter (`s.loginLimiter`) behind the counted sign-in, signup and reset actions: failed password attempts per account, signup per address, guest ticket submit, guest field reads and guest resend per address, forgot-password, reset-password and verify-email per address, and failed current-password checks on change-password per account. Each key has its own count. `0` turns all of them off. |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | int | `600` | no | `Load`: must be 0 or more | `/oauth/token` requests per address (IPv6 per /64) per minute; `0` off. |
| `AUTH_THROTTLE_DELAY` | duration | `1s` | no | `Load`: must be above 0 | Wait before a password is checked for an account over budget. |
| `TRUSTED_PROXIES` | list of IP prefixes | empty | no | `PrefixList.Decode` | Connecting addresses whose `X-Forwarded-For` is read. |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | int | `300` | no | `Load`: must be 0 or more | Authenticated writes and MCP calls per account per minute; `0` off. |
| `SETUP_TOKEN` | string | empty | no | `Load`: empty or at least 16 characters | Required by `POST /setup` when set. |
| `SESSION_SECRET` | string | none | yes | envconfig; then at least 32 characters in `run` | HKDF input for the session cookie keys. |
| `JWT_SECRET` | string | empty | no | `run` (rule 6) | Signing key for OAuth client-credential tokens. |
| `SMTP_HOST` | string | empty | no | none | Email is on only with `SMTP_HOST` and `SMTP_FROM`. |
| `SMTP_PORT` | int | `587` | no | envconfig | Port `465` means implicit TLS. |
| `SMTP_USER` | string | empty | no | none | SMTP authentication user. |
| `SMTP_PASSWORD` | string | empty | no | none | SMTP authentication password. |
| `SMTP_FROM` | string | empty | no | none | Sender address. |
| `SLA_ENABLED` | bool | `false` | no | envconfig | `true` sets the `sla_enabled` setting on at every start; never turns it off. |
| `ATTACHMENT_DIR` | string | `/data/attachments` | no | probed in `run`, warns only | Upload storage; unwritable disables uploads only. |
| `CLAMAV_ADDR` | string | empty | no | none | ClamAV daemon address, used when the `attachment_scan_address` setting is empty. |
| `APP_ENV` | string | `production` | no | none | Has no effect; when present at all, start logs that it is ignored. |
| `LOG_LEVEL` | string | `info` | no | `run`: `slog.Level` text | Any text `slog.Level` parses: `debug`, `info`, `warn` or `error` in any letter case, optionally with an offset such as `warn+1`. Anything else warns and uses `info`. |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | string | unset | no | `Load` | `1` allows `AUTH_THROTTLE_DELAY=0`. Test-only and undocumented. |

> [!question] The struct comment on `AuthRateLimitPerMinute` names only failed password
> attempts and signup attempts. The code also applies this budget to the guest, password-reset,
> verify-email and current-password checks listed in the table. Is the wider use intended, and
> should the comment and the variable's description say so?

Not read by the server: `TEST_DATABASE_URL` (read by `testutil` for the integration suite) and
the `prepare-reply-search` subcommand's own read of `DATABASE_URL`.
(src: backend/internal/testutil/testdb.go#NewDB) (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand)

## Rules

1. `Load` fills `Config` from the environment with `envconfig.Process("", &cfg)`; a required variable that is unset fails with envconfig's "required key NAME missing value", and a value that does not parse for its type (an int, a bool, a duration, an IP list) fails with envconfig's error naming the variable. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
2. `Load` refuses `AUTH_THROTTLE_DELAY` of 0 or less unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`, with "AUTH_THROTTLE_DELAY must be a positive duration such as 1s; 0 removes the sign-in delay for accounts that have used up their failed-attempt budget, which makes online password guessing much faster". (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
3. `Load` refuses a negative `ACTOR_RATE_LIMIT_PER_MINUTE` ("ACTOR_RATE_LIMIT_PER_MINUTE must be 0 or more, not N; 0 turns it off") and a negative `OAUTH_RATE_LIMIT_PER_MINUTE` ("OAUTH_RATE_LIMIT_PER_MINUTE must be 0 (no limit) or a positive number of requests a minute, got N"). (src: backend/internal/config/config.go#Load) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative)
4. `Load` refuses a `SETUP_TOKEN` that is set and shorter than 16 bytes: "SETUP_TOKEN must be at least 16 characters, not N; use a long random value (for example `openssl rand -hex 24`)". (src: backend/internal/config/config.go#minSetupTokenLen) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
5. `TRUSTED_PROXIES` is split on commas, each entry trimmed and empty entries skipped; a bare address becomes a single-address prefix, an IPv4-mapped IPv6 address or range becomes its IPv4 form (a mapped range wider than `/96` is refused), other ranges are masked, and a bad entry stops the start with "\"ENTRY\" is not an IP address or CIDR range". (src: backend/internal/config/config.go#PrefixList.Decode) (src: backend/internal/config/config.go#parsePrefix) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
6. `JWT_SECRET` is resolved after migrations: an exact published example value is discarded (with a warning) and treated as unset; a value of 32 bytes or more is used as is; otherwise a random 32-byte key is inserted into `instance_secrets` under `jwt_signing` if absent, read back, and used base64-encoded, so every replica uses the first one stored. The stored key is encoded as base64 with the standard alphabet and no `=` padding (`base64.RawStdEncoding`). (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ExampleJWTSecretIsDiscardedNotFlagged) (spec: DESIGN.md, section "Authentication Methods")
7. `SESSION_SECRET` must be at least 32 characters; a shorter one stops the start with "deriving session keys: SESSION_SECRET must be at least 32 characters". Two 32-byte keys are derived from it with HKDF-SHA256 and no salt: the HMAC key with the info label `ghd session hmac v1`, and the encryption key with `ghd session encrypt v1`. Changing either label logs every session out. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)
8. A secret that is empty, equals one of the four published example values (`change-me-in-production-this-is-really-insecure`, `change-me-in-production`, `dev-session-secret-change-me-32c`, `dev-jwt-secret-change-me`), or contains `change-me`, `changeme`, `insecure`, `example` or `placeholder` (case-insensitive) is reported by name at start as "INSECURE CONFIGURATION: example secrets are in use" at ERROR and on the admin security warnings; the server still starts. For `JWT_SECRET` only a value of 32 bytes or more that is not an exact example is reported, because shorter values and examples are not the key in use. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/internal/config/insecure.go#InsecureSecret) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues)
9. `BASE_URL` is parsed by each consumer: the origin guard takes its scheme and host as a canonical origin with the port always written (an unusable value means every request with an `Origin` header is refused); the OAuth issuer is the same origin with the default port dropped, and is empty unless `BASE_URL` is `http` or `https` with a host, no userinfo, no path beyond `/`, no query or fragment, and `https` unless the host is loopback; cookies get `Secure` and every response gets HSTS when `BASE_URL` starts with `https://`. (src: backend/internal/server/mcp_origin.go#newOriginPolicy) (src: backend/internal/server/oauth_metadata.go#Issuer) (src: backend/internal/server/connections.go#usableBaseURL) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (spec: DESIGN.md, section "One request policy")
10. A `BASE_URL` that cannot be a WebAuthn relying party (not a domain name or localhost) does not stop the start: passkeys are turned off, the reason is logged at WARN and shown to administrators. (src: backend/cmd/server/passkeys.go#configurePasskeys)
11. At start the server logs which browser origin it accepts, or warns that `BASE_URL` has no usable origin and every request with an `Origin` header will be refused. (src: backend/cmd/server/main.go#emitOriginLine)
12. Email is on only when both `SMTP_HOST` and `SMTP_FROM` are set; at start the server logs "email enabled" or "email disabled: ..." at INFO, and at WARN when exactly one of the two is set. (src: backend/internal/config/config.go#Config.EmailStatus) (test: backend/internal/config/email_status_test.go#TestEmailStatus)
13. `SLA_ENABLED=true` writes the `sla_enabled` setting to true at every start and a failure to write it stops the start; the variable never writes false, and everything else reads the setting live. (src: backend/cmd/server/main.go#run) (spec: DESIGN.md, section "SLA Tracking (v1)") (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar)
14. The `attachment_scan_address` setting, when not empty, wins over `CLAMAV_ADDR`; with neither set, start warns that attachment scanning is off (and on arm64 that ClamAV runs under emulation). (src: backend/internal/server/server.go#Server.scanner) (src: backend/cmd/server/main.go#emitScanWarning) (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)
15. An `ATTACHMENT_DIR` that cannot be written is a warning at start and disables uploads only; the probe repeats on each upload, so fixing the directory needs no restart. (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart)
16. `LOG_LEVEL` is read with `slog.Level.UnmarshalText`, which accepts the text described in the table, in any letter case, with an optional offset. An invalid value is a warning, written before the JSON logger is installed, and the level falls back to `info`; the server then logs JSON to stdout. (src: backend/cmd/server/main.go#run)
17. Configuration lives in the environment when it is infrastructure, a secret or needed before the database is open (database, port, `BASE_URL`, proxies, rate limits, SMTP, storage, scanner address); everything an administrator changes at run time is a settings key, with who may write it decided by one table. (src: backend/internal/domain/admin/settings.go#KnownKeys) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
18. Constants that are not settings, read in `run`: the HTTP server's read timeout is 15 seconds, its write timeout 30 seconds and its idle timeout 120 seconds. The session cookie is set next to the session secret with path `/`, a max age of 7 days, `HttpOnly`, `SameSite=Lax`, and `Secure` when `BASE_URL` starts with `https://`. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)

## Edge cases

1. `JWT_SECRET` unset: start succeeds and uses a generated key from the database. (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
2. A trailing comma in `TRUSTED_PROXIES`: tolerated. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
3. A host name in `TRUSTED_PROXIES`: refused at start, naming the entry. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
4. A long `JWT_SECRET` containing "placeholder" that is not an exact example: used as the key, and flagged. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged)
5. `APP_ENV` set to any value: one INFO line saying it is ignored. (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)
6. A negative `AUTH_RATE_LIMIT_PER_MINUTE`: `Load` accepts it, and the limiter treats any limit at or below 0 as off. (src: backend/internal/config/config.go#Load) (src: backend/internal/ratelimit/ratelimit.go#New)

> [!question] No test pins edge case 6. `ACTOR_` and `OAUTH_RATE_LIMIT_PER_MINUTE` refuse a
> negative value because "a negative number would also switch the limit off ... which is a
> typo and not a choice"; `AUTH_RATE_LIMIT_PER_MINUTE` has no such check. Intended?

7. A required variable set to the empty string: envconfig treats it as present, so `Load` succeeds; an empty `SESSION_SECRET` then fails the 32-character check, and an empty `DATABASE_URL` fails at the migration. (src: backend/internal/config/config.go#Load)

> [!question] No test pins edge case 7; it follows from envconfig 1.4.0, which reports a
> required key missing only when it is unset.

## Flows

```mermaid
flowchart TD
    L["config.Load: envconfig + 4 checks"] -->|error| X["exit 1: loading config"]
    L --> LV["LOG_LEVEL parse, JSON logger"]
    LV --> AE["APP_ENV notice, ATTACHMENT_DIR probe, insecure secrets"]
    AE --> M["Migrate DATABASE_URL"] -->|error| X
    M --> P["Open and ping pool"] -->|error| X
    P --> J["Resolve JWT_SECRET"] -->|error| X
    J --> SC["Scan warning: setting, else CLAMAV_ADDR"]
    SC --> SL["SLA_ENABLED: set sla_enabled on"] -->|error| X
    SL --> EM["Email dispatcher, email status log"]
    EM --> SK["Derive session keys from SESSION_SECRET"] -->|too short| X
    SK --> PK["Passkeys from BASE_URL: off on failure"]
    PK --> OW["Outbox wiring check"] -->|error| X
    OW --> O["Origin line from BASE_URL"] --> H["Listen on HTTP_PORT"]
```

The order in which configuration is read and checked during start, and which failures stop
the process. Two more refusals in `run` are not drawn: a failure to initialise the email
dispatcher (`initialising email dispatcher`, after the email status is known) and a failure to
load system statuses (`loading system statuses`). Both stop the start, and neither depends on a
variable. (src: backend/cmd/server/main.go#run) (src: backend/internal/config/config.go#Load)

## Interfaces

### REST

- `GET /api/v1/admin/security-warnings` reports the insecure secrets by name, the attachment
  directory state and the proxies hint; see [[settings]].
- `GET /api/v1/setup/status` reports `token_required` when `SETUP_TOKEN` is set; see
  [[setup-and-first-run]].

### MCP tools

Not applicable: no tool reads configuration.

### UI

The admin security warnings banner shows the insecure-secret names; see [[settings]].

## Configuration

This whole note. Each variable also has its own H3 in [[env-vars]].

## Events and audit

Not applicable: loading configuration raises no event and writes no audit entry. Setting
`sla_enabled` from `SLA_ENABLED` goes through `admin.Service.SetBool` at start.

## Security notes

- A published example secret starts the server but is shouted about; an example
  `JWT_SECRET` is thrown away, because a token signed with a public key proves nothing.
- `TRUSTED_PROXIES` must list only the operator's proxies: a range that includes clients
  lets them choose the address every limit counts against.
- The generated JWT key is stored unencrypted on purpose; see
  [[adr-0012-jwt-key-stored-unencrypted]].
- A short `SETUP_TOKEN` is refused because setup has no rate limit.

## Tests that pin it

- `backend/internal/config/config_test.go#TestLoad_Defaults`: every default.
- `backend/internal/config/trusted_proxies_test.go#TestLoad_ActorRateLimitAndSetupToken`: actor default 300 and token read.
- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: every variable in `docker/.env.example` is forwarded by the compose file.
- `backend/cmd/server/originline_test.go#TestEmitOriginLine`: the start line about `BASE_URL`.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes that expose configuration listed
- [ ] C3 n/a: no MCP tool
- [x] C4 every environment variable listed with type, default and validation
- [x] C5 rules and edge cases numbered and cited
- [x] C6 no events; the one setting write is named
- [x] C7 UI named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0012-jwt-key-stored-unencrypted]], [[adr-0019-settings-one-table]], [[adr-0011-rate-limits-in-database]]
- [x] C10 open questions flagged
- [x] C11 every fact a rebuilder needs is stated here
- [x] Operations: all 22 variables appear; each also needs its H3 in [[env-vars]]

## Open questions

> [!question] The variable count is 22 only if the test-only `GHD_ALLOW_ZERO_AUTH_THROTTLE`
> is counted; `Config` itself has 21 fields. The plan's "22" was taken to mean that.
