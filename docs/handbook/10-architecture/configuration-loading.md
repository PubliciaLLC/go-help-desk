---
title: Configuration loading
type: note
area: architecture
owner_area: backend
status: draft
verified_at: c43e71efb1700cbf600935d12177da5c78c9ba94
reviewed_by: ""
code_sources:
  - backend/internal/config/config.go
  - backend/internal/config/insecure.go
  - backend/cmd/server/main.go
  - backend/cmd/server/args.go
  - backend/cmd/server/secrets.go
  - backend/cmd/server/jwtsecret.go
  - backend/cmd/server/passkeys.go
  - backend/internal/domain/auth/sessionkeys.go
  - backend/internal/domain/auth/jwtsecret.go
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
  - Rate limits and client addresses (C-05)
  - Rate limits (#621)
  - Authentication Methods
  - Secrets at rest (1.3.0)
  - First-run setup and signup links (C-16, C-17)
  - SLA Tracking (v1)
  - One request policy
migrations: []
openapi_tags: []
aliases: [config, environment variables, envconfig, config.Load]
---
# Configuration loading

This note says how the server reads its configuration at start: the environment variables,
their types, defaults and validation, what stops the server and what only warns, what each
variable does once it is read, how `BASE_URL` and `TRUSTED_PROXIES` are used, and which
things live in the database settings table instead. Operators and backend engineers use it;
[[env-vars]] is the operator's reference for each variable.

**Spec:** `DESIGN.md`, sections "Settings: one table (C-04, DE-9, C-20)", "Rate limits and
client addresses (C-05)", "Rate limits (#621)", "Authentication Methods", "Secrets at rest
(1.3.0)", "First-run setup and signup links (C-16, C-17)", "SLA Tracking (v1)" and "One
request policy". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: `config.Load`, the `Config` struct, every variable the server and its command-line
commands read, the checks in `Load` and the later checks in `run` that depend on
configuration, the secret warnings, the order of the start, the split between environment
and settings.

Out: one H3 per variable with operator advice ([[env-vars]]); every settings key
([[settings-keys]]); Docker Compose forwarding ([[docker-and-compose]]); secrets handling in
depth ([[secrets-and-crypto]], [[pkg-atrest]]); the rate limits themselves ([[rate-limits]]);
the background goroutines `run` starts ([[background-jobs]]); the step table of the whole
process ([[runtime-and-processes]]).

## Concepts

- **Environment configuration**: read once at process start from the environment by
  `envconfig.Process("", &cfg)`. Changing it needs a restart. There is no configuration
  file.
- **Setting**: a row in the `settings` table, written by an administrator through the API and
  read live on every use. See [[glossary#Setting]].
- **Startup refusal**: `run` returns an error, `main` logs `fatal` at ERROR and exits with
  status 1. (src: backend/cmd/server/main.go#main)
- **Startup warning**: a log line; the server starts.
- **BASE_URL**: the address people type to reach the help desk. See [[glossary#BASE_URL]].
- **Trusted proxies**: see [[glossary#Trusted proxies]].

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `instance_secrets` | `jwt_signing` row inserted if absent and read when `JWT_SECRET` is unset, short or an example | [[data-instance-and-misc]] |
| `settings` | `sla_enabled` set to true at start when `SLA_ENABLED=true`; `attachment_scan_address` read for the scan warning | [[data-instance-and-misc]], [[settings-keys]] |
| `secret_key_check` | read, and written when absent or re-keyed, by the start check that `SESSION_SECRET` opens the stored secrets (rule 9) | [[data-instance-and-misc]] |

## The variables

`Config` has 21 fields, each read from the variable named in its `envconfig` tag (counted
from the struct by script). Two more variables are read by hand: `GHD_ALLOW_ZERO_AUTH_THROTTLE`
by `Load`, and `SESSION_SECRET_PREVIOUS` by the `rotate-secrets` command only, which makes 23.
(src: backend/internal/config/config.go#Config) (src: backend/cmd/server/secrets.go#secretsCommand)

| Variable | Go type | Default | Required | Checked by | Effect |
|---|---|---|---|---|---|
| `DATABASE_URL` | string | none | yes | envconfig; then the migrator and the pool ping | Postgres DSN. For the migrator a leading `postgresql://` or `postgres://` is rewritten to `pgx5://` and any other value is passed as written; the pool takes the value as written. |
| `HTTP_PORT` | int | `8080` | no | envconfig (rule 1) | Listen address `:<port>` (all interfaces). `Load` does not range-check it; any `ListenAndServe` error other than a clean shutdown is returned as `http server: ...` and the process exits 1. |
| `BASE_URL` | string | none | yes | envconfig; parsed by each consumer (rule 12) | Origin guard, cookies, HSTS, passkeys, OAuth issuer, links in mail and webhooks. |
| `AUTH_RATE_LIMIT_PER_MINUTE` | int | `10` | no | `Load`: must be 0 or more | The per-minute figure of the one limiter `Server.loginLimiter`; see rule 4 for what it counts. `0` turns all of it off. |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | int | `600` | no | `Load`: must be 0 or more | `/oauth/token` (the MCP connection endpoint) requests per address (IPv6 per /64) per minute; `0` off. |
| `AUTH_THROTTLE_DELAY` | duration | `1s` | no | `Load`: must be above 0 | Wait before a password is checked for a key over budget. |
| `TRUSTED_PROXIES` | list of IP prefixes | empty | no | `PrefixList.Decode` | Connecting addresses whose `X-Forwarded-For` is read (rule 6). |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | int | `300` | no | `Load`: must be 0 or more | Authenticated writes and MCP calls, per account and credential kind, per minute; `0` off (rule 4). |
| `SETUP_TOKEN` | string | empty | no | `Load`: empty or at least 16 bytes | Required by `POST /api/v1/setup` when set (rule 5). |
| `SESSION_SECRET` | string | none | yes | envconfig; then at least 32 bytes in `run` before the migrations | HKDF input for the session cookie keys and for the secrets-at-rest key (rule 9). |
| `JWT_SECRET` | string | empty | no | `run` (rule 10) | Signing key for OAuth client-credential access tokens. |
| `SMTP_HOST` | string | empty | no | none | The environment's server. Email is on only with `SMTP_HOST` and `SMTP_FROM` (rule 15). |
| `SMTP_PORT` | int | `587` | no | envconfig | Port `465` means implicit TLS; any other port uses STARTTLS (rule 16). |
| `SMTP_USER` | string | empty | no | none | SMTP authentication user. |
| `SMTP_PASSWORD` | string | empty | no | none | SMTP authentication password. |
| `SMTP_FROM` | string | empty | no | none | Sender address. |
| `SLA_ENABLED` | bool | `false` | no | envconfig | `true` sets the `sla_enabled` setting on at every start; never turns it off (rule 17). |
| `ATTACHMENT_DIR` | string | `/data/attachments` | no | probed in `run`, warns only | Upload storage; unwritable disables uploads only (rule 19). |
| `CLAMAV_ADDR` | string | empty | no | none | ClamAV daemon address, used when the `attachment_scan_address` setting is empty (rule 18). |
| `APP_ENV` | string | `production` | no | none | Has no effect; when present at all, start logs that it is ignored. `Config.IsDevelopment` has no caller outside its own package. |
| `LOG_LEVEL` | string | `info` | no | `run`: `slog.Level` text (rule 20) | Log threshold. |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | string | unset | no | `Load` | `1` allows `AUTH_THROTTLE_DELAY=0`. Test-only and undocumented. |
| `SESSION_SECRET_PREVIOUS` | string | unset | no | `rotate-secrets` only | The old `SESSION_SECRET` for `rotate-secrets`, when it is the one source given (the prompt, a file and a flag are the others); no other command and not the server reads it. |

The Go defaults of `AUTH_RATE_LIMIT_PER_MINUTE` (10), `AUTH_THROTTLE_DELAY` (1s) and `LOG_LEVEL`
(info) are `envconfig` tag defaults that no Go test reads back from `Load`; the Compose file's
copies of them are pinned (`TestComposeEnvDefaults`). (src: backend/internal/config/config.go#Config)

Not read by the server:

- `TEST_DATABASE_URL`, `CI` and `TEST_DATABASE_OPTIONAL`, read by the test helper `dbenv.URL`:
  with a URL the test runs; with none, `CI=true` fails the test unless
  `TEST_DATABASE_OPTIONAL=1`, and anywhere else the test is skipped.
  (src: backend/internal/testutil/dbenv/dbenv.go#URL) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestDecide) (test: backend/internal/testutil/dbenv/dbenv_test.go#TestOnlyDbenvReadsTheDatabaseURL)
- `GHD_TEST_MAIN_ARGS`, read by one test of `main` (`TestMainRefusesAStrayArgument`).
- The `prepare-reply-search` command reads only `DATABASE_URL` and never calls `config.Load`
  (rule 8). (src: backend/cmd/server/prepare_reply_search.go#prepareReplySearchCommand)

## Rules

1. `Load` fills `Config` from the environment with `envconfig.Process("", &cfg)` (kelseyhightower/envconfig 1.4.0). A required variable that is **unset** fails with "required key NAME missing value". A variable that is set but does not parse for its type fails with `envconfig.Process: assigning NAME to FIELD: converting 'VALUE' to type TYPE. details: ...`, which names the variable and quotes the value. Integers are parsed with base 0 (`strconv.ParseInt(value, 0, ...)`): `HTTP_PORT=08080` fails with `invalid syntax`, `HTTP_PORT=010` is port 8 and `HTTP_PORT=0x1F90` is 8080. A bool is read by `strconv.ParseBool`, which accepts `1`, `t`, `T`, `TRUE`, `true`, `True` and the false forms `0`, `f`, `F`, `FALSE`, `false`, `False`; `yes` fails. A duration needs a unit (`AUTH_THROTTLE_DELAY=1` fails with "missing unit in duration"). A variable set to the **empty string** counts as set: a string variable takes the empty value (and the default is not used), but an int, bool or duration variable set empty fails to parse, so `HTTP_PORT=`, `SLA_ENABLED=` and `AUTH_THROTTLE_DELAY=` stop the start while `TRUSTED_PROXIES=` and `SESSION_SECRET=` are accepted by `Load`. These behaviours were run against `Load` once; the library source is the authority. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
   `TestLoad_RequiredFields` pins an unset `DATABASE_URL` and an unset `BASE_URL`; the unset `SESSION_SECRET`, the type-parse failures and the empty-string cases are not pinned by any test.

2. `Load` runs `envconfig` first, then these checks in this order, and the first that fails is the error returned: `AUTH_THROTTLE_DELAY`, `AUTH_RATE_LIMIT_PER_MINUTE`, `ACTOR_RATE_LIMIT_PER_MINUTE`, `SETUP_TOKEN`, `OAUTH_RATE_LIMIT_PER_MINUTE`. `run` wraps it as "loading config: ...". (src: backend/internal/config/config.go#Load) (src: backend/cmd/server/main.go#run)
3. `Load` refuses `AUTH_THROTTLE_DELAY` of 0 or less unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`, with "AUTH_THROTTLE_DELAY must be a positive duration such as 1s; 0 removes the sign-in delay for accounts that have used up their failed-attempt budget, which makes online password guessing much faster". The message does not name the test switch, and a test pins that. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
4. The three per-minute budgets are 0 or more, and 0 is the one way to turn each off. A negative value stops the start, so a typo cannot read as "off": "AUTH_RATE_LIMIT_PER_MINUTE must be 0 (no limit) or a positive number a minute, got N; 0 turns off the sign-in count and tarpit and every per-address form budget", "ACTOR_RATE_LIMIT_PER_MINUTE must be 0 or more, not N; 0 turns it off" and "OAUTH_RATE_LIMIT_PER_MINUTE must be 0 (no limit) or a positive number of requests a minute, got N". A limiter built with a limit of zero or less allows everything without a store call, and its tarpit does nothing. (src: backend/internal/config/config.go#Load) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_DoesNothingWhenItShouldNot)
   What each budget governs, read from the handlers:
   - `AUTH_RATE_LIMIT_PER_MINUTE` is the figure of `Server.loginLimiter` (one-minute window, built in `server.New`). Through it: failed password sign-ins, counted per typed address (lower-cased, trimmed, whether or not an account has it), with the tarpit that waits `AUTH_THROTTLE_DELAY` before the password is checked for a key already over budget; failed current-password checks on change-password and `/me/reauth`, counted per account; and one budget per client address (an IPv6 address counted by its /64) for each of signup, verify-email (`GET` and `POST` share it), guest ticket submit (and the guest follow-up, which uses the same key), guest field lookup, guest link resend, forgot-password (the sign-in refusal that mails a reset link spends the same budget), and reset-password. Each key has its own count. Only failures count for sign-in and change-password, and a correct password is always honoured. (src: backend/internal/server/server.go#Server.loginLimiter) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/domain/ticket/actor.go#ClientPrefix)
   - `OAUTH_RATE_LIMIT_PER_MINUTE` is the figure of `oauthTokenLimiter`, used by `/oauth/token` after the "connections are on" check; the other OAuth endpoints (register, authorize, revoke) have fixed budgets. `/api/v1/auth/oauth/token` has no limit by design. (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (test: backend/internal/server/oauth_token_test.go#TestToken_Limited) (test: backend/internal/server/connections_test.go#TestOAuthLimiters_TokenFollowsConfig)
   - `ACTOR_RATE_LIMIT_PER_MINUTE` is the figure of `actorLimiter`: two buckets per account, `user:<id>:session` for a browser session and `user:<id>:machine` for every API key and OAuth connection together. It counts only fully signed-in callers, never `GET`, `HEAD` or `OPTIONS`, and answers 429 `rate_limited` with `Retry-After`, or 500 when the count cannot be taken. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket) (test: backend/internal/server/request_policy_test.go#TestActorLimit_HTTP) (test: backend/internal/server/request_policy_test.go#TestActorLimit_HarnessDefaultIsOff)
   - The test harness passes the sign-in budget in as a parameter that is 0 unless a test turns it on ("a suite logging in hundreds of times a second is not an attack"), leaves the per-account budget at 0, and sets the OAuth token budget to the production 600. (src: backend/internal/server/server_test.go#newHarnessCfg) (test: backend/internal/server/request_policy_test.go#TestActorLimit_HarnessDefaultIsOff)
5. `Load` refuses a `SETUP_TOKEN` that is set and shorter than 16 **bytes** (`len` of the string): "SETUP_TOKEN must be at least 16 characters, not N; use a long random value (for example `openssl rand -hex 24`)". It never echoes the value. When set, `POST /api/v1/setup` answers `409 already_configured` first if any user exists, then `403 setup_token_invalid` ("the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with") unless the body's `setup_token` matches; the comparison hashes both sides with SHA-256 and compares in constant time. `GET /api/v1/setup/status` returns `{"needed": ..., "token_required": ...}`. Unset, setup is as before and a `setup_token` in the body is ignored. The setup route calls no rate limiter, which is why the token must be long. (src: backend/internal/config/config.go#minSetupTokenLen) (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/server/handler_setup.go#setupTokenMatches) (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenMessageNamesTheSetting) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409)

6. `TRUSTED_PROXIES` is split on commas, each entry trimmed and empty entries skipped; a bare address becomes a single-address prefix (IPv4-mapped IPv6 unmapped first), an IPv4-mapped IPv6 range of `/96` or longer becomes its IPv4 form, other ranges are masked to their network, and a bad entry stops the start with "\"ENTRY\" is not an IP address or CIDR range". An empty value gives an empty list, which trusts no header. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies) The same parser, `ParsePrefix`, reads the `trusted_networks` setting.
   The test pins a bare address, a range, IPv6, a trailing comma, a mapped address, a mapped `/104` range, a host name (refused, named) and `10.0.0.0/33` (refused, named). No test pins the refusal of a mapped range wider than `/96` or the masking of a range with host bits set.

7. With `TRUSTED_PROXIES` set, the client address is decided once per request by `ClientAddress`: if the connecting address (unmapped, port stripped) is in the list, every `X-Forwarded-For` line is joined and split on commas and read from the right, skipping entries that are themselves in the list; the first entry that is not in the list is the client; an entry that is not an address (a port or brackets are removed first) stops the walk and the connecting address is the client. With the list empty only the connecting address is used. Only `X-Forwarded-For` is read, never another header. The address-keyed limits then read it through `ClientAddr`. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#ClientAddr) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress_OnlyXForwardedFor) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
8. Which processes call `config.Load`: the server (`run`), `reset-factors`, `unlock`, `email-twins` (the report of accounts that share an address in different capitals, and its `rename` and `retire`, [[cli-subcommands]]) and the three secrets commands (`rotate-secrets`, `adopt-secrets-key`, `unseal-secrets`), so each needs the required variables and passes the same validation. `prepare-reply-search` does not: it reads only `DATABASE_URL`. A command line the binary does not know (the binary's own path repeated, an unknown word, a flag) is refused before anything else with a message naming the commands and exit status 2, so a mistaken `docker run` never starts a server. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/args.go#serverArgsProblem) (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/args.go#serverSubcommands) (test: backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand) (test: backend/cmd/server/args_test.go#TestServerArgsProblem) (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument) (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_NeedsOnlyDATABASE_URL)
9. `SESSION_SECRET` must be at least 32 bytes (`len`, though the message says characters): "SESSION_SECRET must be at least 32 characters". `run` derives the secrets-at-rest key from it right after the logger and the insecure-secret warning, and **before the migrations**, so a short secret stops the start with the database as it was, with "deriving secrets key: SESSION_SECRET must be at least 32 characters". After the migrations and the pool, `atreststore.Open` checks the `secret_key_check` row under that key in one transaction and refuses the start, writing nothing, when the check row is absent or names another key and a stored value is sealed under another key, or when the row names this key and its canary does not open (wrapped "checking secrets at rest: ..."); under a row that names this key, a value sealed under another key is only reported as unreadable; when the stored key id differs but no stored value is sealed under any key other than this one it re-keys the check row and logs a warning; it also logs the key-check write, the count sealed, and the locations that cannot be read. Later `run` derives two 32-byte session cookie keys from the same secret with HKDF-SHA256 and no salt: the HMAC key with the info label `ghd session hmac v1` and the encryption key with `ghd session encrypt v1`; that call uses the same 32-byte minimum, so it cannot fail once the secrets key has passed. Changing either session label logs every session out, which `TestDeriveSessionKeys_GoldenValues` pins. The at-rest labels are `ghd secrets at rest v1` and `ghd secrets key id v1`, and `run` hands the key to the user, admin and auth stores ([[secrets-and-crypto]]). (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#foreignKeyID) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating) (test: backend/cmd/server/atrest_wiring_test.go#TestSecretsAtRest_StoresAreWiredWithTheKey) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_GoldenValues) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")
   > [!question] DESIGN.md, section "Secrets at rest (1.3.0)", Guard, lists these cases: "no check row: write the canary, seal all legacy plaintext, start; check row under this key and the canary opens: seal any plaintext left, start; check row under another key, and no stored value sealed under that key: re-key the canary, log a WARN, start (there is nothing to lose); check row under another key, with a value sealed under it, or a canary that does not open: **refuse to start**. Nothing is written. The message names the two key ids and the commands below, never a secret." The code, when there is no check row or the row names another key, calls `foreignKeyID` with this start's key id, and refuses if any stored value is sealed under a key other than this one. (a) With no check row and a value sealed under another key, the code refuses where the first case says "start". (b) With a row naming key A, a value sealed under a third key B and this start's key C, the code refuses, because `foreignKeyID` looks for any key other than C, where the third case says "re-key", since nothing is sealed under "that key" (A). This note does not decide which is right; [[runtime-and-processes]] rule 14 sets the same disagreement out beside the code comments that contradict the code.

   `TestOpen_NoCheckRowButForeignSealedValueRefuses` and `TestOpen_RefusesTOTPSecretSealedUnderAnotherKey` pin case (a): no check row, a value sealed under another key, the start refused and nothing written. No test pins case (b), and no test pins that, under a row naming this key, a value sealed under another key is only reported as unreadable. (test: backend/internal/database/atreststore/open_test.go#TestOpen_NoCheckRowButForeignSealedValueRefuses) (test: backend/internal/database/atreststore/users_location_test.go#TestOpen_RefusesTOTPSecretSealedUnderAnotherKey)
10. `JWT_SECRET` is resolved after the migrations and the at-rest check: an exact published example value (case-insensitive, surrounding space ignored) is discarded with the warning "JWT_SECRET is an example value from the repository and was ignored; using a generated key instead" and treated as unset; a value of 32 bytes or more is used as is, untrimmed; otherwise a random 32-byte key is inserted into `instance_secrets` under `jwt_signing` if absent (insert-if-absent, so replicas that boot together keep the first), read back, and used base64-encoded with the standard alphabet and no `=` padding (`base64.RawStdEncoding`). When the database key is used, start logs "jwt signing key: using generated key stored in the database (JWT_SECRET unset or under 32 bytes)". After resolution `cfg.JWTSecret` holds the key in use. The stored key is not sealed under `SESSION_SECRET`, on purpose ([[adr-0012-jwt-key-stored-unencrypted]]). The key signs OAuth client-credential access tokens with HS256 and `BearerAuth` verifies them as HS256 only (an HS384 or HS512 token under the right key is refused). (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_RealLongValueStillWins) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleAndStoredKeyAgreeAcrossRestarts) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (test: backend/internal/domain/auth/oauth_signing_method_test.go#TestVerifyAccessToken_OnlyTheIssuedMethod) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_ShortEnv) (spec: DESIGN.md, section "Authentication Methods")
11. A `SESSION_SECRET` that is empty or blank, equals one of the four published example values (`change-me-in-production-this-is-really-insecure`, `change-me-in-production`, `dev-session-secret-change-me-32c`, `dev-jwt-secret-change-me`; case-insensitive, surrounding space ignored), or contains `change-me`, `changeme`, `insecure`, `example` or `placeholder` (case-insensitive) is reported by name at start as "INSECURE CONFIGURATION: example secrets are in use" at ERROR (with the impact and the fix `openssl rand -base64 32`; for `SESSION_SECRET` the fix also says to keep the old value and names `server rotate-secrets --confirm` if any secret is saved, because saved secrets are sealed under it, and the steps URL `https://gohelpdesk.org/docs/getting-started#change-session-secret`; the impact is per value: `SESSION_SECRET` forges sign-in sessions and exposes the sealed secrets, `JWT_SECRET` forges OAuth access tokens) and in `insecure_secrets` of `GET /api/v1/admin/security-warnings`; the server still starts. `JWT_SECRET` is reported only when it is 32 bytes or more, is not an exact example and contains one of the placeholder markers, because a shorter value or an exact example is not the key in use. Only names are returned, never values. The start-time check runs before the key is resolved; the warnings endpoint reads `cfg` later, when `JWTSecret` already holds the key in use. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/internal/config/insecure.go#InsecureSecret) (src: backend/internal/config/insecure.go#IsExampleSecret) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings) (test: backend/internal/config/insecure_test.go#TestInsecureSecret) (test: backend/internal/config/insecure_test.go#TestInsecureSecret_Placeholders) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged) (src: backend/cmd/server/main.go#emitInsecureWarning) (test: backend/cmd/server/insecure_warning_test.go#TestInsecureWarning) (src: frontend/src/components/InsecureConfigBanner.tsx) (test: frontend/src/components/InsecureConfigBanner.session-secret.test.tsx)
12. `BASE_URL` is parsed by each consumer, none of which `Load` calls: the origin guard builds a canonical origin from its scheme and host (lower-case, port always written, only `http` or `https`; an unusable value means every request with an `Origin` header is refused, and a request with none still passes); the OAuth issuer is that origin with the default port dropped and is empty unless `BASE_URL` is `http` or `https` with a host, no userinfo, no path beyond `/`, no query or fragment, and `https` unless the host is `localhost` or a loopback address; cookies get `Secure`, and every response from the API, MCP, OAuth and the SPA shell gets `Strict-Transport-Security: max-age=31536000` (no `includeSubDomains`, no `preload`), when the trimmed, lower-cased `BASE_URL` starts with `https://`. `BASE_URL` is also the base of the links in mail (ticket, verification and password-reset links) and of the staff ticket link in chat and ITSM webhook formats, never the request's `Host`. At the first setup, MCP connections start on only when `BASE_URL` is usable as an issuer. The origin guard covers `/api/` and every route behind `ProtectMCP` and answers `403 origin_not_allowed`; `/oauth/*` and `/.well-known/*` sit outside it by design, and two `POST` routes under `/api/` are exempt: `/api/v1/auth/saml/acs` (the identity provider posts the assertion from its own origin) and `/api/v1/auth/saml/slo` (a landing that reads nothing and redirects to `/login?error=saml_logout_unsupported`). The OIDC callback address is `BASE_URL` plus `/api/v1/auth/oidc/callback`, computed each time the provider is built and never stored, unless an administrator (or an earlier release) stored a redirect URL, which is then used as written; so a change of `BASE_URL` moves the default with it. (src: backend/internal/server/mcp_origin.go#newOriginPolicy) (src: backend/internal/server/origin_guard.go#newOriginGuard) (src: backend/internal/server/oauth_metadata.go#Issuer) (src: backend/internal/server/connections.go#usableBaseURL) (src: backend/internal/server/origin_guard.go#samlSLOPath) (src: backend/internal/server/server.go#Server.oidcRedirectURL) (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (test: backend/internal/server/mcp_origin_test.go#TestOriginPolicy_Allows) (test: backend/internal/server/oauth_issuer_test.go#TestIssuer) (test: backend/internal/server/connections_test.go#TestUsableBaseURL) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLACSIsExempt) (test: backend/internal/server/request_policy_test.go#TestOriginGuard_SAMLSLOIsExempt) (test: backend/internal/server/setup_connections_test.go#TestSetup_WritesConnectionsOn) (test: backend/internal/server/setup_connections_test.go#TestSetup_UnusableBaseURLLeavesOff) (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies) (spec: DESIGN.md, section "One request policy")
13. A `BASE_URL` that cannot be a WebAuthn relying party does not stop the start: passkeys are turned off, "passkeys unavailable: BASE_URL must be a domain name (or localhost) to use passkeys" is logged once at WARN with the reason, and the reason is shown to administrators. The cases pinned are a domain and `localhost` (on) and an IPv4 address, an IPv6 address, a single-label host and a non-ASCII host (off). (src: backend/cmd/server/passkeys.go#configurePasskeys) (test: backend/cmd/server/passkeys_test.go#TestConfigurePasskeys)
14. At start the server logs which browser origin it accepts ("browser requests are accepted only from ORIGIN (BASE_URL); requests from any other origin are refused" at INFO, the default port not shown), or warns "BASE_URL has no usable origin: every request that carries an Origin header is refused" with `base_url`. (src: backend/cmd/server/main.go#emitOriginLine) (test: backend/cmd/server/originline_test.go#TestEmitOriginLine)
15. When the environment sets `SMTP_HOST` or `SMTP_FROM`, email is on only when both are set, and a saved server is not used. Otherwise email is on when the saved server is complete and the Send email switch is on. At start the server logs "email enabled" or "email disabled: ..." at INFO, and at WARN when exactly one of the two is set ("email disabled: SMTP_HOST is set but SMTP_FROM is not" and its mirror). With email off, `NewEmailDispatcher` returns a no-op dispatcher; forgot-password and reset-password answer `503 email_not_configured`, turning on `self_signup_enabled`, `guest_submission_enabled`, `guest_cc_enabled` or `ticket_cc_enabled` through `PATCH /admin/settings` is refused with `400 email_required` unless the key is already on (the copy switches are described in [[copy-recipients]]), and first-run setup leaves the copy switches off. (src: backend/internal/config/config.go#Config.EmailStatus) (src: backend/internal/config/config.go#Config.EmailEnabled) (src: backend/internal/server/notify/email.go#NewEmailDispatcher) (src: backend/internal/server/handler_password_reset.go#Server.passwordResetAvailable) (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/config/email_status_test.go#TestEmailStatus) (test: backend/internal/config/config_test.go#TestConfig_EmailEnabled)
16. The SMTP transport follows the TLS rule in `sendMail`: port 465 is implicit TLS (chosen by port, not by a setting); every other port connects in clear and upgrades with STARTTLS whenever the server offers it. A password is never sent unencrypted to any address: no STARTTLS and `SMTP_PASSWORD` set fails with "SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send". A user name with no password counts as a credential too ("...and SMTP_USER is set: refusing to send credentials unencrypted"). With neither, plain SMTP is allowed only to a loopback, RFC 1918 or `fc00::/7` peer; a public peer fails with "SMTP server does not offer STARTTLS, and the connection is not encrypted, to an address that is not private: refusing to send". With `SMTP_USER` set the server must offer `AUTH` after STARTTLS ("SMTP server does not offer AUTH but a user name is set"); authentication is `PLAIN`. TLS is 1.2 or newer, verified against the system roots. One delivery has a 20-second dial timeout and deadline. (src: backend/internal/server/notify/email.go#sendMail) (src: backend/internal/server/notify/email.go#usesImplicitTLS) (src: backend/internal/server/notify/email.go#smtpTimeout) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PasswordWithoutSTARTTLSSaysWhy) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UserSetButNoAUTHFails) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_UntrustedCertificateIsRefused) (test: backend/internal/server/notify/smtp_timeout_test.go#TestSendMailWithTimeout_GivesUpOnASilentServer)
17. `SLA_ENABLED=true` writes the `sla_enabled` setting to true at every start (through `admin.Service.SetBool`, which writes the setting row and no audit entry), and a failure to write it stops the start ("pre-enabling SLA tracking: ..."); the variable never writes false, so an administrator who turns the setting off finds it on again after the next restart while the variable is still set. Everything else reads the setting live, so the toggle takes effect without a restart. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/admin/service.go#Service.SetBool) (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) (spec: DESIGN.md, section "SLA Tracking (v1)")
    `TestRun_StartEffects` pins that `SLA_ENABLED=true` sets the setting at start; no test pins that a failed write stops the start.

18. The `attachment_scan_address` setting, when not empty after trimming, wins over `CLAMAV_ADDR`, and the address is read for each scan, so moving the scanner needs no restart; an address is `tcp://host:port` or `unix:///path`. A saved address that cannot be read is an error and never "no address": the upload is answered with a 500 and nothing is stored, because with no address the policy would be off and the file would be kept unscanned. With neither set, start warns "attachment scanning is OFF: no scanner address is configured" (with `impact` and `fix`, and on arm64 a note that ClamAV runs under emulation). The warning reads the setting, so it does not warn an instance that scans through the setting alone. (src: backend/internal/server/server.go#Server.scanner) (src: backend/internal/server/server.go#Server.scannerAt) (src: backend/internal/server/handler_attachments.go#Server.scanUpload) (src: backend/cmd/server/main.go#emitScanWarning) (src: backend/internal/antivirus/antivirus.go#New) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_TheSavedAddressWinsOverTheEnvironment) (test: backend/internal/server/handler_attachments_scan_test.go#TestUpload_AnUnreadableScannerAddressIs500NotUnscanned) (test: backend/cmd/server/scanwarning_test.go#TestScanningOffWarning)
19. An `ATTACHMENT_DIR` that cannot take an upload is a warning at start and disables uploads only: staff, requester and guest uploads answer `503 attachments_unavailable` before the body is read, and downloads of stored files keep working. The probe creates the directory and its `tickets` subdirectory (mode `0700`) if absent and writes and removes a scratch file in each, so it is not read-only; an empty `ATTACHMENT_DIR` is refused. It repeats on each upload and each security-warnings read, so fixing the directory needs no restart. Files live under `ATTACHMENT_DIR/tickets/<ticket id>/`, the site logo under `ATTACHMENT_DIR/site/`, which the probe does not cover. (src: backend/internal/server/attachment_storage.go#CheckAttachmentDir) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_RecoversWithoutARestart) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_ProbeCoversTheTicketsDirectory) (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_EmptyDirIsUnwritable) A disk that is almost full (under 1 GiB free, or a tenth of a disk under 10 GiB) disables uploads the same way.
20. `LOG_LEVEL` is read with `slog.Level.UnmarshalText`, which accepts `debug`, `info`, `warn` and `error` in any letter case, optionally with an offset such as `warn+1` or `info-2`; `warning`, `trace`, a number, an empty value and a value with surrounding space are all rejected (checked by running the parser). An invalid value is a warning, "invalid LOG_LEVEL, defaulting to info", written before the JSON logger is installed (so as text on stderr), and the level falls back to `info`; the server then logs JSON to stdout. (src: backend/cmd/server/main.go#run)

    > [!question] No test pins this.

21. `APP_ENV` has no effect. When the variable is present at all, whatever its value (the check is `os.LookupEnv`, because the config default `production` cannot tell unset from set), start logs once at INFO "APP_ENV is set but has no effect; it is ignored". (src: backend/cmd/server/main.go#appEnvNotice) (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)
22. Configuration lives in the environment when it is infrastructure, a secret or needed before the database is open (database, port, `BASE_URL`, proxies, rate limits, storage, scanner address; the SMTP server is here only when the environment sets it, and otherwise it is saved on the screen as settings keys); everything an administrator changes at run time is a settings key, with who may write it decided by one table, `settingPolicy`. `KnownKeys()` returns 78 keys (counted by a throwaway test against the code at the pin): 29 step-up, 3 server-kept, 46 session, with five write-only secrets among them that are stored sealed, and 12 that a machine credential is not shown (`SessionRead`, the single sign-on configuration among them). (src: backend/internal/domain/admin/settings.go#KnownKeys) (src: backend/internal/domain/admin/settings.go#SecretKeys) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
23. Constants that are not configurable, read in `run`: the HTTP server's read timeout is 15 seconds, its write timeout 30 seconds, its idle timeout 120 seconds, and the shutdown wait on SIGINT or SIGTERM 15 seconds (requests and the outbox worker together). The session cookie has path `/`, a max age of 7 days (`86400 * 7`), `HttpOnly`, `SameSite=Lax`, and `Secure` as in rule 12. The pool's `application_name` is `go-help-desk` for the server and `go-help-desk-cli` for the commands. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/db.go#New)

    > [!question] No test pins this.

## Edge cases

1. `JWT_SECRET` unset: start succeeds and uses a generated key from the database. `Load` accepting the absent variable is pinned by `TestLoad_RequiredFields`; the generated key is pinned by `TestResolveJWTSecret_GenerateAndStore`. (test: backend/internal/config/config_test.go#TestLoad_RequiredFields) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore)
2. A trailing comma in `TRUSTED_PROXIES`: tolerated. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
3. A host name in `TRUSTED_PROXIES`: refused at start, naming the entry. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
4. A long `JWT_SECRET` containing "placeholder" that is not an exact example: used as the key, and flagged. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged)
5. A short placeholder `JWT_SECRET` such as `changeme`: replaced by the generated key, and not flagged. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ShortPlaceholderJWTSecretIsNotFlagged)
6. `APP_ENV` set to any value: one INFO line saying it is ignored. (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice)
7. A negative `AUTH_RATE_LIMIT_PER_MINUTE` is refused at start, as `ACTOR_` and `OAUTH_` are; `0` is the documented off. (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)
8. A required variable set to the empty string is present to `envconfig`, so `Load` succeeds for the string variables: an empty `SESSION_SECRET` then fails the 32-byte check before the migrations, and an empty `DATABASE_URL` fails at the migration. (src: backend/internal/config/config.go#Load)

   > [!question] No test pins this.

9. A `SESSION_SECRET` of 31 bytes is refused and one of 32 is accepted, before any migration runs. (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
10. A port that cannot be listened on (in use, for example): `Load` accepts the number; the failure is returned from `ListenAndServe` as `http server: ...` and the process exits 1. (src: backend/cmd/server/main.go#run)

    > [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    A["main: unknown argument?"] -->|yes| X2["exit 2 with the usage text"]
    A --> C["run: config.Load: envconfig + 5 checks"] -->|error| X["exit 1: fatal, loading config"]
    C --> LV["LOG_LEVEL parse, JSON logger on stdout"]
    LV --> AE["APP_ENV notice, ATTACHMENT_DIR probe, insecure secrets ERROR"]
    AE --> SK["Derive secrets key from SESSION_SECRET"] -->|under 32 bytes| X
    SK --> M["Migrate DATABASE_URL"] -->|error| X
    M --> P["Open and ping pool"] -->|error| X
    P --> AR["atreststore.Open: key check, seal plaintext"] -->|key does not open the stored secrets| X
    AR --> J["Resolve JWT_SECRET"] -->|error| X
    J --> SC["Scan warning: setting, else CLAMAV_ADDR"]
    SC --> SL["SLA_ENABLED: set sla_enabled on"] -->|error| X
    SL --> EM["Email dispatcher, template warnings, email status log"] -->|dispatcher error| X
    EM --> ST["System statuses loaded"] -->|error| X
    ST --> SS["Session keys, cookie options from BASE_URL"]
    SS --> PK["Passkeys from BASE_URL: off on failure"]
    PK --> SV["server.New: origin guard, limiters; SAML and OIDC init warn only"]
    SV --> OW["Outbox wiring check"] -->|error| X
    OW --> G["Start background goroutines"]
    G --> O["Origin line from BASE_URL"] --> H["Listen on HTTP_PORT"] -->|listen error| X
```

The order in which configuration is read and checked during start, and which failures stop
the process. Steps that only build services and start goroutines are folded together;
[[runtime-and-processes]] and [[background-jobs]] hold the full list. Two refusals in `run`
do not depend on a variable (the email dispatcher failing to parse its embedded templates, and
loading the system statuses). The session-key derivation is not drawn as a refusal: it uses
the same 32-byte minimum as the secrets key, which has already passed. (src: backend/cmd/server/main.go#run) (src: backend/internal/config/config.go#Load)

## Interfaces

### REST

- `GET /api/v1/admin/security-warnings` (resource `settings`) reports configuration state:
  `insecure_secrets` (names), `attachment_scanning`, `attachment_storage`, `passkeys`,
  `email`, `origin_refused` (up to five origins the guard refused in 24 hours),
  `mcp_connections_need_https`, `trusted_proxies_unset` and `secrets_at_rest` (`key_id`,
  `plaintext`, `unreadable`, `unreadable_totp_accounts`), among others; see [[settings]].
  (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings) (src: docs/api/openapi.yaml#getSecurityWarnings)
- `GET /api/v1/setup/status` reports `needed` and `token_required`; see
  [[setup-and-first-run]].

### MCP tools

Not applicable: no tool reads configuration.

### UI

The admin security warnings banner shows the insecure-secret names and the other entries
above; see [[settings]].

## Configuration

This whole note. Each variable also has its own H3 in [[env-vars]].

## Events and audit

Not applicable: loading configuration raises no event and writes no audit entry. Setting
`sla_enabled` from `SLA_ENABLED` goes through `admin.Service.SetBool`, which writes the row
only. Sealing legacy plaintext secrets at start writes an audit entry of its own, described
in [[secrets-and-crypto]].

## Security notes

- A published example secret starts the server but is shouted about; an example
  `JWT_SECRET` is thrown away, because a token signed with a public key proves nothing.
- A `SESSION_SECRET` that is too short stops the start before the database is touched.
- `TRUSTED_PROXIES` must list only the operator's proxies: a range that includes clients
  lets them choose the address every limit counts against.
- The generated JWT key is stored unencrypted on purpose; see
  [[adr-0012-jwt-key-stored-unencrypted]].
- A short `SETUP_TOKEN` is refused because setup has no rate limit.
- A password is never sent over unencrypted SMTP (rule 16).

## Tests that pin it

- `backend/internal/config/config_test.go#TestLoad_Defaults`: `HTTP_PORT` 8080, `SMTP_PORT` 587, `ATTACHMENT_DIR`, `APP_ENV` production, `SLA_ENABLED` false and `OAUTH_RATE_LIMIT_PER_MINUTE` 600 (not every default).
- `backend/internal/config/trusted_proxies_test.go#TestLoad_ActorRateLimitAndSetupToken`: actor default 300 and token read.
- `backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars`: every variable in `docker/.env.example` is forwarded by the compose file, except those fixed there.
- `backend/internal/config/compose_env_test.go#TestComposeEnvDefaults`: the Compose copies of the four budgets and `LOG_LEVEL`.
- `backend/cmd/server/originline_test.go#TestEmitOriginLine`: the start line about `BASE_URL`.
- `backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating`: a short `SESSION_SECRET` stops `run` before the schema exists (needs `TEST_DATABASE_URL`).
- `backend/cmd/server/atrest_wiring_test.go#TestSecretsAtRest_StoresAreWiredWithTheKey`: the user, admin and auth stores `run` builds (the three that hold a secret) are built with the secrets key.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes that expose configuration listed
- [ ] C3 n/a: no MCP tool
- [x] C4 every environment variable listed with type, default and validation
- [x] C5 rules and edge cases numbered and cited
- [x] C6 no events; the one setting write is named
- [x] C7 UI named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked: [[adr-0012-jwt-key-stored-unencrypted]], [[adr-0019-settings-one-table]], [[adr-0011-rate-limits-in-database]], [[adr-0031-secrets-sealed-under-session-secret]]
- [x] C10 open questions flagged
- [x] C11 every fact a rebuilder needs is stated here
- [x] Operations: all 23 variables appear; each also needs its H3 in [[env-vars]]

## Open questions

None open.
