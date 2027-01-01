---
title: "Package config"
type: package
area: code-map
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/config/**
design_sections:
  - Tech Stack
  - Rate limits and client addresses (C-05)
migrations: []
openapi_tags: []
aliases: [config package, environment loading]
---
# Package config

`backend/internal/config`

## Responsibility

The package reads the process environment into one `Config` struct, checks a short list of values that must not start a server with a silent mistake, and answers three small questions about that configuration: whether email is on, whether a secret is a placeholder, and whether the app runs in development. It owns no file reading and no defaults outside its struct tags. It does not resolve the JWT signing key (that is in `cmd/server`), and it does not check the length of `SESSION_SECRET` (that is checked twice later: first by `atrest.DeriveKey`, which `cmd/server` calls before the migrations, then by `auth.DeriveSessionKeys`).

**Spec:** `DESIGN.md`, section "Tech Stack" (Docker deployment, one binary), and section "Rate limits and client addresses (C-05)" for `TRUSTED_PROXIES`. This note maps the spec to the package. DESIGN.md wins on conflict. The loading order is in [[configuration-loading]]; the variables are listed in [[env-vars]].

## Imports

- Allowed: `fmt`, `net/netip`, `os`, `strings`, `time` (standard library) and `github.com/kelseyhightower/envconfig` (the environment decoder). The package is an L2 leaf and imports no other module package (`[[layering-and-dependencies]]` rule 11).
- Forbidden: the domain. A domain package that read the environment would bypass the one place that validates it (see [[layering-and-dependencies]] rule 3).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Config` | type | The configuration: 21 fields, each tagged with one environment variable name, and the defaults. (src: backend/internal/config/config.go#Config) |
| `Config.DatabaseURL` | field | `DATABASE_URL`, required. (src: backend/internal/config/config.go#Config.DatabaseURL) |
| `Config.BaseURL` | field | `BASE_URL`, required. (src: backend/internal/config/config.go#Config.BaseURL) |
| `Config.SessionSecret` | field | `SESSION_SECRET`, required. Its length is checked elsewhere (Rule 7). (src: backend/internal/config/config.go#Config.SessionSecret) |
| `Config.JWTSecret` | field | `JWT_SECRET`, optional. `cmd/server` replaces it at start (Rule 8). (src: backend/internal/config/config.go#Config.JWTSecret) |
| `Config.TrustedProxies` | field | `TRUSTED_PROXIES`, decoded by `PrefixList`. (src: backend/internal/config/config.go#Config.TrustedProxies) |
| `PrefixList` | type | A slice of `netip.Prefix` that decodes a comma-separated list. (src: backend/internal/config/config.go#PrefixList) |
| `PrefixList.Decode` | method | Parses the list. It implements envconfig's decoder interface. (src: backend/internal/config/config.go#PrefixList.Decode) |
| `ParsePrefix` | func | Parses one entry: an address or a CIDR range, with IPv4-mapped IPv6 turned into IPv4. (src: backend/internal/config/config.go#PrefixList.Decode) |
| `Load` | func | Runs envconfig and the extra checks, and returns the `*Config`. (src: backend/internal/config/config.go#Load) |
| `minSetupTokenLen` | const | The shortest `SETUP_TOKEN` accepted: 16. (src: backend/internal/config/config.go#minSetupTokenLen) |
| `Config.IsDevelopment` | method | True when `APP_ENV` is exactly `development`. (src: backend/internal/config/config.go#Config.IsDevelopment) |
| `Config.EmailEnabled` | method | True when both `SMTP_HOST` and `SMTP_FROM` are set. (src: backend/internal/config/config.go#Config.EmailEnabled) |
| `Config.EmailStatus` | method | One line that says whether email is on and what is missing. (src: backend/internal/config/config.go#Config.EmailStatus) |
| `InsecureSecret` | func | Reports whether a string is empty, an example, or contains a placeholder marker. (src: backend/internal/config/insecure.go#InsecureSecret) |
| `IsExampleSecret` | func | Reports whether a string is exactly one of the published example values. (src: backend/internal/config/insecure.go#IsExampleSecret) |
| `Config.InsecureSecrets` | method | Returns the names, never the values, of the secrets that are placeholders. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) |
| `exampleSecrets` | var | The four published example values. (src: backend/internal/config/insecure.go#exampleSecrets) |

## Who calls it

- `cmd/server` (`main.go`, `unlock.go`, `resetfactors.go` and `secrets.go`) calls `Load` and reads the fields it needs; the `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets` commands read `SessionSecret` from it, and `SESSION_SECRET_PREVIOUS` is read there with `os.Getenv`, not through `Config`. `resolveJWTSecret` also calls `IsExampleSecret`. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret)
- `internal/server` reads the fields it needs: the throttle delay, the trusted proxies, the rate limits, the setup token, the JWT secret, `BaseURL`, `AttachmentDir` (upload health), `ClamAVAddr` (the scanner address when no setting is saved), and `EmailEnabled`, `SMTPHost` and `SMTPFrom` (the email status), and `InsecureSecrets()` (the security warnings). (src: backend/internal/server/server.go#New)
- `internal/server/notify` (`EmailDispatcher`) is built from the whole `Config` and reads the base URL and the SMTP fields. (src: backend/internal/server/notify/email.go#NewEmailDispatcher) (src: backend/internal/server/notify/email.go#smtpOptionsFor)
- At start, `run` parses `LogLevel` (an invalid value logs a warning and falls back to info), logs a notice when `APP_ENV` is present in the environment because it has no effect (`appEnvNotice`), checks `AttachmentDir` is writable, logs the names from `InsecureSecrets` at ERROR, and logs `EmailStatus` at warning when misconfigured and at info otherwise. (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#appEnvNotice)
- `internal/server` returns `InsecureSecrets()` in the admin security-warnings answer. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings)

## Rules

1. `Load` reads the environment through envconfig with no prefix and returns the error envconfig returns for a missing required variable or an unparseable value. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
2. `DATABASE_URL`, `BASE_URL` and `SESSION_SECRET` are required by struct tag. (src: backend/internal/config/config.go#Config.DatabaseURL) (src: backend/internal/config/config.go#Config.BaseURL) (src: backend/internal/config/config.go#Config.SessionSecret) (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
3. The defaults come from the struct tags: `HTTP_PORT` 8080, `SMTP_PORT` 587, `ATTACHMENT_DIR` `/data/attachments`, `APP_ENV` `production`, `LOG_LEVEL` `info`, `SLA_ENABLED` false, `OAUTH_RATE_LIMIT_PER_MINUTE` 600, `AUTH_RATE_LIMIT_PER_MINUTE` 10, `AUTH_THROTTLE_DELAY` 1s, `ACTOR_RATE_LIMIT_PER_MINUTE` 300. The Configuration section lists each. The tests pin some of these: `TestLoad_Defaults` pins `HTTP_PORT`, `SMTP_PORT`, `ATTACHMENT_DIR`, `APP_ENV`, `SLA_ENABLED` and `OAUTH_RATE_LIMIT_PER_MINUTE`; no test pins the `LOG_LEVEL` default in `Config` (`TestComposeEnvDefaults` in `compose_env_test.go` requires `info` in the `LOG_LEVEL` value of the app service in `docker/docker-compose.yml`; that is the compose value, not the struct default); `TestLoad_ActorRateLimitAndSetupToken` pins 300. (src: backend/internal/config/config.go#Config) (test: backend/internal/config/config_test.go#TestLoad_Defaults) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_ActorRateLimitAndSetupToken)

> [!question] No test pins the defaults of `AUTH_RATE_LIMIT_PER_MINUTE` (10), `AUTH_THROTTLE_DELAY` (1s) and `LOG_LEVEL` (info). `TestLoad_AuthThrottleDelay` loads the unset case and checks only that it is accepted.
4. `AUTH_THROTTLE_DELAY` of zero or less is refused, unless the environment variable `GHD_ALLOW_ZERO_AUTH_THROTTLE` is exactly `1`. The refusal names `AUTH_THROTTLE_DELAY`. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
5. `ACTOR_RATE_LIMIT_PER_MINUTE` below zero is refused. The message names the variable and says that 0 turns the limit off. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused)
6. `OAUTH_RATE_LIMIT_PER_MINUTE` below zero is refused. Zero is the documented off value. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative)
7. `SESSION_SECRET` has no length check in `Load`. `cmd/server` checks it before the migrations through `atrest.DeriveKey` (32 bytes minimum, #736), and `auth.DeriveSessionKeys` refuses a secret shorter than the session key length later in the start. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)
8. `JWT_SECRET` has no check in `Load`. `cmd/server` discards an exact published example, then `auth.ResolveJWTSecret` keeps a value of 32 bytes or more and otherwise generates a key and stores it in the database. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/internal/config/config.go#Config.JWTSecret)
9. A non-empty `SETUP_TOKEN` shorter than 16 characters is refused, and the message names the variable. An empty one is accepted. The length is `len()` of the string, which counts bytes, not characters. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
10. `TRUSTED_PROXIES` is split on commas. Each entry is trimmed, and an empty entry is skipped. An entry that is neither an address nor a CIDR range is refused, and the error quotes the entry. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
11. A bare address becomes a prefix of its full length (`/32` or `/128`). An IPv4-mapped IPv6 address or range becomes the IPv4 one, with the prefix length reduced by 96. A range that is not IPv4-mapped is masked to its network. A mapped range is unmapped without masking. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
12. An IPv4-mapped range whose prefix is shorter than 96 bits is refused, because it would cover more than the IPv4 block. (src: backend/internal/config/config.go#PrefixList.Decode)
13. `IsDevelopment` compares `APP_ENV` with the exact string `development`. (src: backend/internal/config/config.go#Config.IsDevelopment) (test: backend/internal/config/config_test.go#TestLoad_WithAPPENV)
14. `EmailEnabled` is true only when both `SMTP_HOST` and `SMTP_FROM` are non-empty. `EmailStatus` says `email enabled` in that case. When exactly one of the two is set it reports a misconfiguration; when neither is set it reports a choice, not a mistake. (src: backend/internal/config/config.go#Config.EmailStatus) (test: backend/internal/config/email_status_test.go#TestEmailStatus) (test: backend/internal/config/config_test.go#TestConfig_EmailEnabled)
15. `InsecureSecret` returns true for an empty string, for an exact example value (case-insensitive, trimmed), and for any string that contains one of the markers `change-me`, `changeme`, `insecure`, `example` or `placeholder`. (src: backend/internal/config/insecure.go#InsecureSecret) (test: backend/internal/config/insecure_test.go#TestInsecureSecret_Placeholders) (test: backend/internal/config/insecure_test.go#TestInsecureSecret_AcceptsRealSecrets)
16. `InsecureSecrets` names `SESSION_SECRET` when `InsecureSecret` is true for it. It names `JWT_SECRET` only when the value is at least 32 bytes, is not an exact example, and passes `InsecureSecret`. It returns names, never values. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ExampleJWTSecretIsDiscardedNotFlagged) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ShortPlaceholderJWTSecretIsNotFlagged)
17. `Load` refuses a negative `AUTH_RATE_LIMIT_PER_MINUTE`, as it does the other rate-limit variables (#741); `0` is the documented off. The message names the variable and says 0 turns off the sign-in count and tarpit and every per-address form budget. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)
18. `AUTH_RATE_LIMIT_PER_MINUTE` is the one figure behind the sign-in failure count and its tarpit, the wrong-current-password count (the change-password form and `/me/reauth`), and every per-address budget that shares it: signup, verify-email GET and POST, the guest form, guest field lookup, guest follow-up, guest resend, forgot-password with the sign-in mail, and reset-password. (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute)

## Edge cases

1. `DATABASE_URL` missing: `Load` returns an error. (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
2. `BASE_URL` missing: `Load` returns an error. (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
3. `JWT_SECRET` absent: `Load` succeeds. (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
4. `SESSION_SECRET` missing: `Load` returns an error. No test pins this. (src: backend/internal/config/config.go#Config.SessionSecret)

> [!question] No test pins this. `TestLoad_RequiredFields` has no case without `SESSION_SECRET`. The tag `required:"true"` is the only check.

5. `AUTH_THROTTLE_DELAY` set to `0`, `0s` or `-1s`: refused, naming the variable. (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
6. `AUTH_THROTTLE_DELAY` set to `0` with `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`: accepted. (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
7. `SETUP_TOKEN` of 15 characters: refused. Of 16: accepted. (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength)
8. `TRUSTED_PROXIES` with a trailing comma: accepted. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
9. `TRUSTED_PROXIES` with a hostname (`proxy.internal`): refused, and the error contains the name. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
10. `TRUSTED_PROXIES` with a prefix length of 33 (`10.0.0.0/33`): refused. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
11. `TRUSTED_PROXIES` with a range that is not a network address (for example `172.16.5.0/12`): masked to its network. No test pins this. (src: backend/internal/config/config.go#PrefixList.Decode)

> [!question] No test pins this. `ParsePrefix` calls `Masked` on a CIDR range, and no test case uses an unmasked range.

12. `TRUSTED_PROXIES` with an IPv4-mapped range shorter than 96 bits: refused. No test pins this. (src: backend/internal/config/config.go#PrefixList.Decode)

> [!question] No test pins this. The refusal in `ParsePrefix` for a mapped prefix under 96 bits has no test case.

13. An exact published example as `JWT_SECRET`: `InsecureSecrets` does not name it. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ExampleJWTSecretIsDiscardedNotFlagged)
14. A placeholder of 32 bytes or more that is not an exact example as `JWT_SECRET`: named. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged)
15. A short placeholder (under 32 bytes) as `JWT_SECRET`: not named, because it is replaced by a generated key. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ShortPlaceholderJWTSecretIsNotFlagged)
16. `APP_ENV` set to `Development` (capital D): not development. No test pins this. (src: backend/internal/config/config.go#Config.IsDevelopment)

> [!question] No test pins this. `IsDevelopment` is a case-sensitive comparison, and no test uses a different case.

17. `AUTH_RATE_LIMIT_PER_MINUTE` set to `-1` or `-10`: refused, naming the variable. `0` and `25`: accepted. (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)

## Flows

```mermaid
flowchart TB
    env["process environment"] --> ep["envconfig.Process (no prefix)"]
    ep -->|"missing required or bad value"| err["Load returns error"]
    ep --> extra{"extra checks"}
    extra -->|"AUTH_THROTTLE_DELAY <= 0 and not GHD_ALLOW_ZERO_AUTH_THROTTLE=1"| err
    extra -->|"AUTH_RATE_LIMIT_PER_MINUTE < 0"| err
    extra -->|"ACTOR_RATE_LIMIT_PER_MINUTE < 0"| err
    extra -->|"SETUP_TOKEN 1 to 15 bytes"| err
    extra -->|"OAUTH_RATE_LIMIT_PER_MINUTE < 0"| err
    extra -->|"all pass"| cfg["*Config returned to cmd/server"]
```

The order of checks inside `Load` after envconfig: the throttle delay, the sign-in limit, the actor limit, the setup token, then the OAuth limit. The first failure is returned. Drawn from `Load`. (src: backend/internal/config/config.go#Load)

## Interfaces

### REST

Not applicable: the package has no routes. `SETUP_TOKEN` is read by the setup handler (`internal/server/handler_setup.go`); the settings keys are in [[settings-keys]] and the variables in [[env-vars]].

### MCP tools

Not applicable.

### UI

Not applicable. The admin security-warnings screen reads the insecure-secret names through the server (`internal/server/handler_admin_settings.go`, field `InsecureSecrets`).

## Configuration

Every variable the package reads. The default is the struct tag, and empty means no default.

| Variable | Default | Field | What it changes |
|---|---|---|---|
| `DATABASE_URL` | required | `DatabaseURL` | the Postgres connection |
| `HTTP_PORT` | 8080 | `HTTPPort` | the listen port (`:N` on all interfaces) |
| `BASE_URL` | required | `BaseURL` | the public base URL; the server uses it for cookies, the origin guard, OIDC and SAML URLs, and email links |
| `AUTH_RATE_LIMIT_PER_MINUTE` | 10 | `AuthRateLimitPerMinute` | the figure behind the sign-in failure count and tarpit, the wrong-current-password count and every per-address form budget (Rule 18), a minute; 0 off; negative refused |
| `AUTH_THROTTLE_DELAY` | 1s | `AuthThrottleDelay` | the wait before a password check for an account over its budget; must be positive unless the test switch is set |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | 600 | `OAuthRateLimitPerMinute` | requests a minute to the MCP connection endpoint `/oauth/token` from one address (an IPv6 address counts as its /64); 0 off; negative refused. `/api/v1/auth/oauth/token` has no limit by design |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | 300 | `ActorRateLimitPerMinute` | authenticated writes and MCP calls per account per minute; 0 off; negative refused |
| `TRUSTED_PROXIES` | empty | `TrustedProxies` | the reverse proxies whose `X-Forwarded-For` is read |
| `SETUP_TOKEN` | empty | `SetupToken` | required by `POST /api/v1/setup` when set (`GET /api/v1/setup/status` reports `token_required`); 16 bytes minimum |
| `SESSION_SECRET` | required | `SessionSecret` | the session cookie key material |
| `JWT_SECRET` | empty | `JWTSecret` | the JWT signing key; `cmd/server` may replace it |
| `SMTP_HOST` | empty | `SMTPHost` | with `SMTP_FROM`, turns email on |
| `SMTP_PORT` | 587 | `SMTPPort` | SMTP port |
| `SMTP_USER` | empty | `SMTPUser` | SMTP login |
| `SMTP_PASSWORD` | empty | `SMTPPassword` | SMTP password |
| `SMTP_FROM` | empty | `SMTPFrom` | the sender address; with `SMTP_HOST`, turns email on |
| `SLA_ENABLED` | false | `SLAEnabled` | when true, `cmd/server` stores `sla_enabled` as true at start (it never stores false) |
| `ATTACHMENT_DIR` | `/data/attachments` | `AttachmentDir` | where attachment bytes are stored |
| `CLAMAV_ADDR` | empty | `ClamAVAddr` | the scanner address when no saved address exists |
| `APP_ENV` | production | `AppEnv` | read by `IsDevelopment`; no caller outside this package was found in the backend |
| `LOG_LEVEL` | info | `LogLevel` | the log level, parsed at start; an invalid value logs a warning and falls back to info |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | unset | none (read with `os.Getenv`) | when exactly `1`, allows `AUTH_THROTTLE_DELAY` of zero; test-only and undocumented in the struct |

The struct has 21 `envconfig` tags, which is the count of variables the decoder reads (counted by grep on `envconfig:"` in `config.go`). The table above has 22 rows because `GHD_ALLOW_ZERO_AUTH_THROTTLE` is read directly. The settings-keys and env-vars notes link here for each variable.

The field comments say 0 switches each limit off, and `Load` refuses a negative value for all three rate-limit variables (Rules 5, 6 and 17), so a negative number never reaches the limiter. The limiter treats any limit at or below zero as unlimited, which is why a typo is refused. (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit)

`SESSION_SECRET_PREVIOUS` is read by `cmd/server` with `os.LookupEnv` (in `secretsCommand`) for the `rotate-secrets` command only, as one source of the old secret, and `GHD_ALLOW_ZERO_AUTH_THROTTLE` is read by `Load` with `os.Getenv`; neither is a `Config` field.

## Events and audit

Not applicable: the package writes no events and no audit entries.

## Security notes

- `Config` holds secrets as plain strings. `Load` does not print them. `InsecureSecrets` returns names only, and a test pins that (Rule 16). (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues)
- A placeholder is flagged by substring, which is broad on purpose: the comment accepts a false warning over a missed one. (src: backend/internal/config/insecure.go#InsecureSecret)
- `TRUSTED_PROXIES` decides whose `X-Forwarded-For` is believed. The field comment warns that a range broad enough to include clients lets them choose their address. The package does not check the width of a range; it only refuses a mapped range wider than the IPv4 block (Rule 12). (src: backend/internal/config/config.go#Config.TrustedProxies)
- `AUTH_THROTTLE_DELAY` zero is refused because it removes the sign-in delay that limits online guessing; the field comment gives the measurement. (src: backend/internal/config/config.go#Config.AuthThrottleDelay)

## Tests that pin it

- `backend/internal/config/config_test.go#TestLoad_RequiredFields`: missing `DATABASE_URL` and missing `BASE_URL` fail; `JWT_SECRET` may be absent.
- `backend/internal/config/config_test.go#TestLoad_Defaults`: the defaults for `HTTP_PORT`, `SMTP_PORT`, `ATTACHMENT_DIR`, `APP_ENV`, `SLA_ENABLED` and `OAUTH_RATE_LIMIT_PER_MINUTE`.
- `backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinute`: a value of 1200 is read.
- `backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay`: accepted and refused values, and the test switch.
- `backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative`: `-1` and `-10` refused with the variable named, `0` and `25` accepted.
- `backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative`: the same for the OAuth limit.
- `backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength`: 15 refused, 16 accepted.
- `backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies`: list parsing, IPv6, mapped entries, and the two refusals.
- `backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused`: a negative actor limit.
- `backend/internal/config/email_status_test.go#TestEmailStatus`: the four email states.
- `backend/internal/config/insecure_test.go#TestIsExampleSecret`: exact matching is case-insensitive and trimmed.
- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: every variable in `docker/.env.example` is forwarded by the app service in `docker/docker-compose.yml`, or is in a short list of compose-only names.

## Rebuild checklist

- [ ] C1 n/a: no tables
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 every variable in the Configuration table is linked to [[env-vars]] (the link is planned, not yet written)
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0012-jwt-key-stored-unencrypted]] (the JWT key that `cmd/server` resolves)
- [ ] C10 open questions flagged
- [ ] C11 the 21 variables, the defaults, the required three, and the refusals are stated here
- [ ] A rebuild reads the same variables with the same defaults, refuses the same values, and returns names, not values, for insecure secrets.

## Open questions

> [!question] `Config.ClamAVAddr` is commented "When empty, virus scanning is skipped." Empty means no scanner is configured; whether scanning is skipped depends on the policy (see [[pkg-antivirus]] Configuration). (src: backend/internal/config/config.go#Config.ClamAVAddr)

> [!question] The test `TestLoad_RequiredFields` sets `SAML_ENABLED` in its clearing list, but `Config` has no such field. The test is harmless, but the variable is not read anywhere in this package. (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)

> [!question] `CLAUDE.md` says configuration comes from "env vars, file", and the layout lists `config` as "config loading (env vars, file)". At the pinned commit this package reads only the environment. Which is intended? (doc: .claude/CLAUDE.md, section "Project layout")
