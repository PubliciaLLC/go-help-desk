---
title: Review of env-vars
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of env-vars

Accuracy review of the note `env-vars` (folder `70-operations`), read against
`backend/internal/config/config.go`, `insecure.go`, `backend/cmd/server/main.go`, `jwtsecret.go`,
`prepare_reply_search.go`, `docker/docker-compose.yml`, `docker/.env.example` and the config tests
at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 77 claims checked: 1 wrong, 5 imprecise, 0 unverifiable (8%).

The variable recount holds. `grep -o 'envconfig:"[A-Z_0-9]*"' backend/internal/config/config.go | sort -u | wc -l`
gives 21, and `Load` reads one more name with `os.Getenv` (`GHD_ALLOW_ZERO_AUTH_THROTTLE`), so the
config package reads 22 names. Every row of the summary table matches the struct tags and the
Compose file. All 18 Compose line citations point at the line they claim. The database-free config
tests were run (`go test -count=1 ./internal/config/`) and pass. No security claim is wrong; one is
imprecise (claim D).

## Recount of environment reads

Every `os.Getenv` and `os.LookupEnv` in non-test Go code under `backend/`:

| Name | Where | In the note |
|---|---|---|
| 21 `envconfig` tags | `config.go`, `Config` | yes, one H4 each |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | `config.go`, `Load` | yes |
| `APP_ENV` (presence only) | `main.go`, `run` | yes |
| `DATABASE_URL` | `prepare_reply_search.go`, `prepareReplySearchCommand` | yes |
| `TEST_DATABASE_URL` | `testutil/testdb.go`, `testutil/isolateddb.go` | yes |

Read by test files only, and not named in the note: `GHD_UPDATE_GOLDEN`
(`internal/server/notify/golden_test.go`), `BENCH_LIST` (`internal/database/ticketlist_scale_test.go`),
`GHD_TEST_MAIN_ARGS` (`cmd/server/args_test.go`).

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1-22 | Summary table: type, default, required, forwarding for 22 names | Configuration, Summary | 21 TRUE, 1 IMPRECISE (A) | `Config` tags; `docker-compose.yml` lines 137 to 188 | see A |
| 23 | Config reads only the environment, through `envconfig.Process` | Rule 1 | TRUE | `Load` | none |
| 24 | 21 tags plus one direct read is 22 names | Rule 2 | TRUE | recount above | none |
| 25 | A `Load` error returns `loading config:`, `main` logs `fatal` at ERROR, exit 1 | Rule 3 | TRUE | `run`, `main` | none |
| 26 | Zero or negative `AUTH_THROTTLE_DELAY` refused unless the switch is `1` | Rule 4 | TRUE | `Load`: `cfg.AuthThrottleDelay <= 0` | none |
| 27 | Negative actor and OAuth limits refused | Rule 5 | TRUE | `Load` | none |
| 28 | `SETUP_TOKEN` shorter than 16 bytes refused, value not echoed | Rule 6 | TRUE | `minSetupTokenLen = 16`; the message prints the length | none |
| 29 | `APP_ENV` has no effect; an INFO line when present | Rule 7 | TRUE | `appEnvNotice`; `IsDevelopment` has no caller | none |
| 30 | Unparseable `LOG_LEVEL` becomes `info` with a WARN line | Rule 8 | TRUE | `run` | none |
| 31 | Compose must forward every name in `.env.example`; five defaults pinned | Rule 9 | IMPRECISE (B) | `compose_env_test.go`: five names are exempt | see B |
| 32-36 | Edge cases 1 to 5 | Edge cases | TRUE | tests named; envconfig v1.4.0 `envconfig.go` reports `required key ... missing value` only when the lookup fails and there is no default; `len()` counts bytes; no check on `AuthRateLimitPerMinute` | none |
| 37 | "the four variables read elsewhere at start or by tools" | Scope | WRONG | three are listed and three exist (`APP_ENV`, `DATABASE_URL`, `TEST_DATABASE_URL`) | see fixes |
| 38 | "the server uses the value in the Type column when the variable is absent" | Summary, lead-in | IMPRECISE (C) | the value is in the Default column | see fixes |
| 39 | `JWT_SECRET` is "used by the bearer-token middleware" | JWT_SECRET | IMPRECISE (E) | also signs: `handler_oauth_token.go` calls `auth.IssueAccessToken(..., s.cfg.JWTSecret)` | see fixes |
| 40 | Example value discarded; 32 bytes or more used as is; else a 32-byte key in `instance_secrets` under `jwt_signing`, `base64.RawStdEncoding` | JWT_SECRET | TRUE | `resolveJWTSecret`, `auth.ResolveJWTSecret` | none |
| 41 | `SMTP_PASSWORD` "is sent only over STARTTLS, or to a private address when the password is empty" | Security notes | IMPRECISE (D) | `sendMail`: port 465 is implicit TLS and AUTH runs over it too; with no password nothing is sent as a credential | see fixes |
| 42 | No STARTTLS and a password or a user set: refused; no credentials: refused unless private | SMTP_PORT | TRUE | `sendMail`, three `else if` branches | none |
| 43 | `SLA_ENABLED` true writes the setting at every start, a failure stops the start, never writes false | SLA_ENABLED | TRUE | `run`: `adminSvc.SetBool(ctx, admin.KeySLAEnabled, true)` | none |
| 44 | `CheckAttachmentDir` creates the directory and `tickets`, probes each; failure is a warning | ATTACHMENT_DIR | TRUE | `CheckAttachmentDir`, `probeWrite` | none |
| 45 | The setting `attachment_scan_address` wins over `CLAMAV_ADDR` | CLAMAV_ADDR | TRUE | `Server.scanner` | none |
| 46 | `SETUP_TOKEN` handler reads it; Compose comment says nothing reads it | SETUP_TOKEN | TRUE | `handler_setup.go`; `docker-compose.yml` line 176 | none |
| 47-64 | 18 Compose line citations (138, 153, 136, 139, 168, 178, 169, 172, 175, 177, 149, 152, 187, 190, 60, 179, 188, 176) | per variable | TRUE | each line read | none |
| 65-77 | 13 descriptions under "Tests that pin it" | Tests that pin it | TRUE | test bodies read; `TestSetup_TokenRequiredWhenConfigured` asserts 403 `setup_token_invalid` for missing, wrong, prefix | none |

Imprecise claims:

- **A.** `APP_ENV` row, column "Read in": `main.go only`. `APP_ENV` is also one of the 21 `Config`
  fields (`AppEnv`, default `production`), which the note's own count includes.
- **B.** Rule 9 omits that `TestComposeForwardedEnvVars` exempts five names: `GHD_VERSION`,
  `COMPOSE_PROFILES`, `DATABASE_URL`, `HTTP_PORT` and `ATTACHMENT_DIR`.

## Gap list

1. Scope promises "the test-only variables". Only `TEST_DATABASE_URL` and
   `GHD_ALLOW_ZERO_AUTH_THROTTLE` are named. `GHD_UPDATE_GOLDEN`, `BENCH_LIST` and
   `GHD_TEST_MAIN_ARGS` are not.
2. `GHD_VERSION` and `COMPOSE_PROFILES` are set in `docker/.env` and named in `.env.example`, and
   the note never names them. They are in `docker-and-compose`; a pointer is enough.
3. A rebuilder is not told the exact error texts of `Load` (four messages). `configuration-loading`
   holds them; the note links there, so this is minor.
4. Only 7 of the 22 variables have a "Since" line. `HTTP_PORT`, `BASE_URL`, `AUTH_THROTTLE_DELAY`,
   `SESSION_SECRET`, the five `SMTP_*`, `SLA_ENABLED`, `ATTACHMENT_DIR`, `CLAMAV_ADDR`, `APP_ENV`,
   `LOG_LEVEL` and `GHD_ALLOW_ZERO_AUTH_THROTTLE` have none, while the map of content says the
   note gives one per variable.
5. The sentence under the summary table ("The field defaults are in `docker/docker-compose.yml`'s
   `app` block where Compose forwards the variable, and in the `envconfig` tags of `Config`
   otherwise") reads as if a forwarded variable had no tag default. Every default is in the tag;
   Compose repeats some.

## Diagram check

No diagram. The Flows section defers to `configuration-loading`. Nothing to check.

## Open questions check

All four are real. The Compose comment at line 176 does contradict `handler_setup.go`. The
`AUTH_RATE_LIMIT_PER_MINUTE` field comment is narrower than the limiter's use. Byte length versus
"characters" is real. No negative check exists for `AUTH_RATE_LIMIT_PER_MINUTE`.

## Required fixes

1. Scope. Old: `the four variables read elsewhere at start or by tools` New:
   `the three variables read outside the config package (APP_ENV, DATABASE_URL by prepare-reply-search, TEST_DATABASE_URL by the test helpers)`
2. Summary lead-in. Old: `so the server uses the value in the Type column when the variable is absent`
   New: `so the server uses the value in the Default column when the variable is absent`
3. Summary table, `APP_ENV` row. Old: `` `main.go` only `` New:
   `` `Config` (field `AppEnv`, unused) and `main.go` (presence only) ``
4. Rule 9. Old: `must forward every variable named in docker/.env.example` New:
   `must forward every variable named in docker/.env.example, except five the test lists as fixed or Compose-only (GHD_VERSION, COMPOSE_PROFILES, DATABASE_URL, HTTP_PORT, ATTACHMENT_DIR)`
5. Security notes. Old: `SMTP_PASSWORD is sent only over STARTTLS, or to a private address when the password is empty.`
   New: `SMTP_PASSWORD is sent only over TLS: implicit TLS on port 465, STARTTLS on any other port. With no user and no password, plain SMTP is allowed only to a private address.`
6. JWT_SECRET. Old: `and then used by the bearer-token middleware` New:
   `and then used to sign OAuth access tokens (handler_oauth_token.go) and to verify them in the bearer-token middleware`
7. Add the three test-only variables of gap 1, or change Scope to say which test variables are in.

## What I could not check

- The "Since" claims rest on the upgrade notes' headings; I checked that the headings exist and name
  the variable, not the release history itself.
- The envconfig behaviour for a required key set to the empty string was read from the library
  source in the module cache (v1.4.0), not exercised.
