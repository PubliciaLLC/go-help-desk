---
title: "Review: pkg-config (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-config (recheck)

Second-pass accuracy review of [[pkg-config]] at the pinned commit, after the fixes for the first review ([[pkg-config-review]]). Reviewer: Fable.

## Summary verdict

**PASS WITH FIXES.** The three first-round fixes are applied and true. The fixer added one parenthesis to rule 3 that is WRONG: it says `compose_env_test.go` reads the `LOG_LEVEL` value from `docker/.env.example`; the test reads it from the app service in `docker/docker-compose.yml`. One older sentence in rule 11 is IMPRECISE. Neither is a security claim, and one wrong claim that is fixed is within the limit for this area.

Counts: 24 claims checked, 1 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No database-backed test was run. Files opened: `config.go`, `insecure.go`, `config_test.go`, `trusted_proxies_test.go`, `compose_env_test.go`, `cmd/server/jwtsecret.go`, `cmd/server/main.go`, `internal/server/server.go`, `handler_admin_settings.go`.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Rule 3: what `TestLoad_Defaults` pins | yes | the test asserts `HTTPPort`, `SMTPPort`, `AttachmentDir`, `AppEnv`, `SLAEnabled`, `OAuthRateLimitPerMinute` and nothing else |
| 2 | Rule 8: where the 32-byte rule lives | yes | `resolveJWTSecret` blanks an exact example; `auth.ResolveJWTSecret` keeps `len(env) >= 32` and otherwise generates and stores |
| 3 | Rule 17: test citation that did not support the sentence | yes | the citation is gone; no config test sets `AUTH_RATE_LIMIT_PER_MINUTE` |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | 21 `envconfig` tags (Key types, Configuration) | TRUE | recounted in `config.go`: 21 | none |
| 2 | "`compose_env_test.go` lists it as a value in `docker/.env.example`, not as a default" (rule 3, added text) | WRONG | `TestComposeEnvDefaults` parses `docker/docker-compose.yml`, takes the `environment` of the `app` service and requires the `LOG_LEVEL` value to contain `info`. It never reads `.env.example`. (`TestComposeForwardedEnvVars` reads `.env.example`, for names only.) | see fix 1 |
| 3 | `TestLoad_ActorRateLimitAndSetupToken` pins 300 (rule 3) | TRUE | `require.Equal(t, 300, cfg.ActorRateLimitPerMinute, "the default")` | none |
| 4 | No test pins the defaults 10, 1s and `info` (rule 3 callout) | TRUE | no assertion on those three fields in the package's tests | none |
| 5 | The throttle refusal names `AUTH_THROTTLE_DELAY` (rule 4) | TRUE | error text; the test requires the name | none |
| 6 | The actor refusal says 0 turns it off (rule 5) | TRUE | `"...; 0 turns it off"`; test requires both strings | none |
| 7 | `SETUP_TOKEN`: non-empty under 16 refused, message names it, `len()` in bytes (rule 9) | TRUE | `n > 0 && n < minSetupTokenLen`; the test also requires the value is not echoed | none |
| 8 | Entries trimmed, empty skipped, a bad entry quoted in the error (rule 10) | TRUE | `PrefixList.Decode`, `%q` | none |
| 9 | Bare address becomes `/32` or `/128`; mapped address or range becomes IPv4 with 96 taken off (rule 11) | TRUE | `Unmap`, `BitLen`, `p.Bits()-96`; test rows `::ffff:10.0.0.1` and `::ffff:10.0.0.0/104` | none |
| 10 | "A range that is not masked is masked to its network." (rule 11) | IMPRECISE | `Masked()` is called only on the last line, for a range that is not IPv4-mapped. A mapped range returns `netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)` unmasked, so `::ffff:10.1.2.3/104` becomes `10.1.2.3/8`, not `10.0.0.0/8`. `Contains` gives the same answer either way; the stored value differs | see fix 2 |
| 11 | Mapped range under 96 bits refused (rule 12) | TRUE | `p.Bits() < 96` | none |
| 12 | `EmailStatus`: enabled, two misconfigured cases, one chosen-off case (rule 14) | TRUE | four branches, `misconfigured` true only for the two middle ones | none |
| 13 | Five markers; exact examples compared lower-case and trimmed (rule 15) | TRUE | `InsecureSecret` | none |
| 14 | `JWT_SECRET` named only at 32 bytes or more, not an exact example, and a placeholder (rule 16) | TRUE | `Config.InsecureSecrets` | none |
| 15 | Edge 5 and 6: `0`, `0s`, `-1s` refused; `0` with the switch accepted | TRUE | test table rows | none |
| 16 | Edge 7: 15 refused, 16 accepted | TRUE | test rows | none |
| 17 | Edge 8, 9, 10: trailing comma, `proxy.internal`, `10.0.0.0/33` | TRUE | test rows | none |
| 18 | Order of the extra checks (Flows) | TRUE | throttle, actor limit, setup token, OAuth limit | none |
| 19 | Six importers: four `cmd/server` files, `server.go`, `notify/email.go` (Who calls it) | TRUE | grep | none |
| 20 | `LOG_LEVEL`: an invalid value logs a warning and falls back to info (Configuration) | TRUE | `main.go`: `UnmarshalText` error, `slog.Warn("invalid LOG_LEVEL, defaulting to info")` | none |
| 21 | `SLA_ENABLED` true stores `sla_enabled` true, never false (Configuration) | TRUE | `if cfg.SLAEnabled { adminSvc.SetBool(ctx, admin.KeySLAEnabled, true) }` | none |
| 22 | `IsDevelopment` has no caller outside the package (Configuration) | TRUE | grep of `cmd/server` and `internal/server` | none |
| 23 | The security-warnings screen reads `InsecureSecrets` through `handler_admin_settings.go` (UI) | TRUE | field `InsecureSecrets`, set from `s.cfg.InsecureSecrets()` | none |
| 24 | `TestComposeForwardedEnvVars`: every variable in `.env.example` is forwarded by the app service or is compose-only (Tests) | TRUE | test body | none |

## Gaps

- The Tests list omits `TestComposeEnvDefaults` and `TestInterpolates`, which the corrected rule 3 would now cite.
- The compose file pins `AUTH_RATE_LIMIT_PER_MINUTE` 10, `AUTH_THROTTLE_DELAY` 1s, `ACTOR_RATE_LIMIT_PER_MINUTE` 300 and `OAUTH_RATE_LIMIT_PER_MINUTE` 600 in the same test. That is the only place 10 and 1s are asserted, and it is the compose value, not the struct default.

## Diagram check

The flowchart matches `Load`.

## Required fixes

1. Rule 3.

   Old text:

   ````text
   (`compose_env_test.go` lists it as a value in `docker/.env.example`, not as a default)
   ````

   New text:

   ````text
   (`TestComposeEnvDefaults` in `compose_env_test.go` requires `info` in the `LOG_LEVEL` value of the app service in `docker/docker-compose.yml`; that is the compose value, not the struct default)
   ````

2. Rule 11.

   Old text:

   ````text
   A range that is not masked is masked to its network.
   ````

   New text:

   ````text
   A range that is not IPv4-mapped and is not masked is masked to its network. A mapped range is unmapped without masking.
   ````

## Not checked

- `smtpOptionsFor` in `notify/email.go` was not read.
- The limiter's handling of a negative `AUTH_RATE_LIMIT_PER_MINUTE` is in [[pkg-ratelimit]] (a limit of zero or less turns the limiter off).
