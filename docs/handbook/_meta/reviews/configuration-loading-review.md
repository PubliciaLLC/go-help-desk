---
title: Review of configuration-loading
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Review of configuration-loading

Accuracy review of the note `configuration-loading` (folder `10-architecture`), read against
`backend/internal/config/config.go`, `insecure.go`, `backend/cmd/server/main.go` and the
consumers of `BASE_URL` at the pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 46 claims checked: 0 wrong, 2 imprecise, 0 unverifiable (4%).

Every row of the variable table was compared with the struct tags: all 21 names, types,
defaults and `required` flags match, and the 22nd variable is read where the note says. All
four validation messages in `Load` are quoted correctly, word for word. The two imprecise
claims are about what a variable does, not how it is loaded.

The checker reports 0 errors for this note.

## The variable table, row by row

Compared with the `envconfig` tags on `Config`.

| Variable | Default in note | Default in code | Required | Validation in note | Verdict |
|---|---|---|---|---|---|
| `DATABASE_URL` | none | none | yes, both | envconfig; migrator rewrite | TRUE: `MigrateURL` rewrites `postgresql://` and `postgres://` to `pgx5://` |
| `HTTP_PORT` | `8080` | `8080` | no | int | TRUE: `Addr: fmt.Sprintf(":%d", cfg.HTTPPort)` |
| `BASE_URL` | none | none | yes, both | per consumer | TRUE |
| `AUTH_RATE_LIMIT_PER_MINUTE` | `10` | `10` | no | envconfig only | Default TRUE; effect IMPRECISE (claim A) |
| `OAUTH_RATE_LIMIT_PER_MINUTE` | `600` | `600` | no | 0 or more | TRUE |
| `AUTH_THROTTLE_DELAY` | `1s` | `1s` | no | above 0 | TRUE |
| `TRUSTED_PROXIES` | empty | no default | no | `PrefixList.Decode` | TRUE |
| `ACTOR_RATE_LIMIT_PER_MINUTE` | `300` | `300` | no | 0 or more | TRUE |
| `SETUP_TOKEN` | empty | no default | no | empty or 16 or more | TRUE: `minSetupTokenLen = 16` |
| `SESSION_SECRET` | none | none | yes, both | 32 characters in `run` | TRUE: `DeriveSessionKeys` |
| `JWT_SECRET` | empty | no default | no | `run` | TRUE |
| `SMTP_HOST` | empty | no default | no | none | TRUE |
| `SMTP_PORT` | `587` | `587` | no | int; `465` implicit TLS | TRUE: `usesImplicitTLS(port) == (port == 465)` |
| `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | empty | no default | no | none | TRUE |
| `SLA_ENABLED` | `false` | `false` | no | bool | TRUE |
| `ATTACHMENT_DIR` | `/data/attachments` | `/data/attachments` | no | probed, warns | TRUE |
| `CLAMAV_ADDR` | empty | no default | no | none | TRUE |
| `APP_ENV` | `production` | `production` | no | none; no effect | TRUE: `IsDevelopment` has no caller outside the config package |
| `LOG_LEVEL` | `info` | `info` | no | `slog.Level` text | Default TRUE; accepted values IMPRECISE (claim B) |
| `GHD_ALLOW_ZERO_AUTH_THROTTLE` | unset | n/a | no | `Load` reads it with `os.Getenv`, compares with `"1"` | TRUE |

Field count: 21. The only other environment reads in non-test code are `APP_ENV` presence in
`run` (`os.LookupEnv`), `DATABASE_URL` in the `prepare-reply-search` subcommand, and
`TEST_DATABASE_URL` in `testutil`. The note's "Not read by the server" line is right.

## Claims

Rows 1 to 22 are the table above (22 claims: 20 true, 2 imprecise). The rest:

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| A | `AUTH_RATE_LIMIT_PER_MINUTE`: "Failed password attempts per account and signup attempts per address per minute; `0` turns both off." (table) | IMPRECISE | The note repeats the struct comment. The one limiter built from this value (`s.loginLimiter`, `server.go`) is also the budget for `guest-submit:<address>` (two handlers), `guest-fields:<address>`, `guest-resend:<address>`, `forgot-password:<address>`, `reset-password:<address>`, `verify-email:<address>` (two handlers) and `change-password:<user id>` (failed checks of the current password from a session). So `0` turns all of those off too, and the number is the per-minute budget for each. | See fix 1 |
| B | `LOG_LEVEL`: "`debug`, `info`, `warn`, `error`; anything else warns and uses `info`" (table, rule 16) | IMPRECISE | `slog.Level.UnmarshalText` is case-insensitive and also accepts an offset, such as `WARN+1` or `error-2`. Those do not warn. | See fix 2 |
| 23 | Required variable unset: "required key NAME missing value" (rule 1) | TRUE | envconfig v1.4.0 (`go.mod`) | none |
| 24 | `AUTH_THROTTLE_DELAY` message, quoted in full (rule 2) | TRUE | `Load`, identical text | none |
| 25 | `ACTOR_RATE_LIMIT_PER_MINUTE` message "must be 0 or more, not N; 0 turns it off" (rule 3) | TRUE | `Load` | none |
| 26 | `OAUTH_RATE_LIMIT_PER_MINUTE` message "must be 0 (no limit) or a positive number of requests a minute, got N" (rule 3) | TRUE | `Load` | none |
| 27 | `SETUP_TOKEN` message, quoted in full (rule 4) | TRUE | `Load`: "must be at least %d characters, not %d; use a long random value (for example `openssl rand -hex 24`)" | The check is on `len`, so bytes; the message says characters. The note says both. Fine. |
| 28 | `TRUSTED_PROXIES` parsing: commas, trim, skip empty, bare address is a single-address prefix, IPv4-mapped unmapped, mapped range wider than `/96` refused, others masked, error text (rule 5) | TRUE | `PrefixList.Decode`, `parsePrefix` | none |
| 29 | `JWT_SECRET` resolution (rule 6) | TRUE | `resolveJWTSecret` discards an exact example; `auth.ResolveJWTSecret`: `len(env) >= 32` used as is, else 32 random bytes, `InsertIfAbsent("jwt_signing")`, `Get`, base64 | Gap: the encoding is `base64.RawStdEncoding` (standard alphabet, no padding). State it. |
| 30 | `SESSION_SECRET` under 32 stops the start with "deriving session keys: SESSION_SECRET must be at least 32 characters"; two 32-byte keys, HKDF-SHA256, no salt (rule 7) | TRUE | `DeriveSessionKeys`; `run` wraps with "deriving session keys" | Gap: the two HKDF info labels are `ghd session hmac v1` and `ghd session encrypt v1`. A rebuilder who picks other labels logs every session out. State them. |
| 31 | Insecure secret rule and the five markers; ERROR line text; `JWT_SECRET` reported only when 32 bytes or more and not an exact example (rule 8) | TRUE | `InsecureSecret`, `Config.InsecureSecrets`; `run` logs "INSECURE CONFIGURATION: example secrets are in use" | Gap: the four published example values are not listed in the note (they are in `exampleSecrets`). |
| 32 | Origin guard takes scheme and host as a canonical origin; unusable value refuses every request with an `Origin` (rule 9) | TRUE | `newOriginPolicy`; `originPolicy.allows` | none |
| 33 | Issuer conditions: `http` or `https`, host, no userinfo, no path beyond `/`, no query or fragment, `https` unless loopback; default port dropped (rule 9) | TRUE | `usableBaseURL`, `Issuer` | none |
| 34 | `Secure` cookie when `BASE_URL` starts with `https://` (rule 9) | TRUE | `auth.SecureCookies`: lower-cased, trimmed prefix test | none |
| 35 | Passkeys off, WARN, shown to administrators; start continues (rule 10) | TRUE | `configurePasskeys`; `server.WithPasskeysUnavailable(passkeyReason)` | none |
| 36 | Origin line at start (rule 11) | TRUE | `emitOriginLine` | none |
| 37 | Email status lines; WARN when exactly one of the two is set (rule 12) | TRUE | `Config.EmailStatus`; `run` | none |
| 38 | `SLA_ENABLED=true` sets the setting on at every start; failure stops the start; never writes false (rule 13) | TRUE | `run`: `adminSvc.SetBool(ctx, admin.KeySLAEnabled, true)`, error "pre-enabling SLA tracking" | none |
| 39 | Setting wins over `CLAMAV_ADDR`; warning with neither; arm64 note (rule 14) | TRUE | `emitScanWarning` | `Server.scanner` itself was not opened; `emitScanWarning` says it copies that precedence. |
| 40 | Invalid `LOG_LEVEL` warns before the JSON logger is installed (rule 16) | TRUE | `run`: `slog.Warn` before `slog.SetDefault` | none |
| 41 | `JWT_SECRET` unset: start succeeds (edge case 1) | TRUE | `TestLoad_RequiredFields` has the case "JWT_SECRET can be absent (generated from database)" | none |
| 42 | `APP_ENV` set to any value: one INFO line (edge case 5) | TRUE | `appEnvNotice`: "APP_ENV is set but has no effect; it is ignored" | none |
| 43 | Negative `AUTH_RATE_LIMIT_PER_MINUTE` accepted; limiter treats 0 or less as off (edge case 6) | TRUE | No check in `Load`; `ratelimit.go` tests `limit <= 0` | Real question; keep. |
| 44 | A required variable set to the empty string passes `Load` (edge case 7) | TRUE | envconfig v1.4.0 reports a missing key only when the lookup finds none | none |
| 45 | `GET /api/v1/setup/status` reports `token_required` (REST) | TRUE | `handler_setup.go`: `"token_required": s.cfg.SetupToken != ""` | none |
| 46 | `instance_secrets` holds a `jwt_signing` row (Data) | TRUE | Scratch database: `CHECK (name = 'jwt_signing')`, `CHECK (octet_length(value) >= 32)` | none |

## Gaps a rebuilder would have to guess

1. The start-up flow leaves out two refusals that are in `run`: "initialising email
   dispatcher" (the embedded email templates fail to parse) and "loading system statuses"
   (`ticketSvc.LoadSystemStatuses`). Neither depends on a variable, so this is a gap in the
   diagram and not an error; a line under the diagram would do.
2. The HKDF labels and the base64 variant (claims 29 and 30).
3. The four example secret values (claim 31).
4. The session cookie's fixed options are set next to the secret in `run` and are stated
   nowhere in this note: path `/`, max age 7 days, `HttpOnly`, `SameSite=Lax`. They may belong
   to the sessions note; if so, link it.
5. HTTP server timeouts are constants in `run` (read 15 s, write 30 s, idle 120 s). Probably the
   runtime note's job; say where they are.

## Diagram check

The flowchart's order matches `run`: `Load`, log level and JSON logger, `APP_ENV` notice,
attachment directory probe, insecure secrets, migrate, pool, JWT key, scan warning,
`SLA_ENABLED`, email dispatcher and status line, session keys, passkeys, outbox wiring check,
origin line, listen. Every arrow to "exit 1" is a real error return. Two error returns are
missing (gap 1). "config.Load: envconfig + 4 checks" is right: there are four checks after
`envconfig.Process`.

## Required fixes

1. Table, `AUTH_RATE_LIMIT_PER_MINUTE`, Effect, old: "Failed password attempts per account and
   signup attempts per address per minute; `0` turns both off."
   New: "The per-minute budget of the one limiter that counts failed password attempts per
   account, signup attempts per address, guest ticket submissions, guest field reads and guest
   link resends per address, forgot-password, reset-password and verify-email requests per
   address, and failed current-password checks per account. Each key has its own count. `0`
   turns all of them off."
   Add a question callout: the struct comment names only the first two; is the wider use meant?
2. Table and rule 16, `LOG_LEVEL`, old: "`debug`, `info`, `warn`, `error`; anything else warns
   and uses `info`."
   New: "Any text `slog.Level` parses: `debug`, `info`, `warn`, `error` in any letter case,
   optionally with an offset such as `warn+1`. Anything else warns and uses `info`."
3. Rule 6: add "base64 without padding (`RawStdEncoding`)".
4. Rule 7: add the two HKDF info labels.
5. Under the flow diagram: name the two refusals from gap 1.

## What I could not check

- I did not run the cited tests.
- Rule 15 (the attachment directory probe repeats on each upload) was checked only through the
  comment in `run`.
- Rule 17 (which things are settings) and the `KnownKeys` citation were not traced.
- That HSTS is sent "on every response" was checked only through the comment in
  `security_headers.go`.
- `docker/.env.example` and the compose file were not compared with the table.
