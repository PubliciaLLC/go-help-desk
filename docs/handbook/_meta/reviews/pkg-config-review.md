---
title: "Review: pkg-config"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-config

Accuracy review of [[pkg-config]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**FAIL.** 21 claims checked: 1 wrong, 2 imprecise, 0 unverifiable.

Twenty-one claims checked: 1 wrong and 2 imprecise (14%), above the 10% limit. The table of 22 variables and every validation rule are right, so the repair is three sentences: what `TestLoad_Defaults` pins, where the 32-byte rule lives, and a test citation that does not support its rule.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | 21 `envconfig` tags (Key types, Configuration) | TRUE | Counted: 21. | none |
| 2 | Ten defaults (rule 3, table) | TRUE | Struct tags read one by one. | none |
| 3 | Three required variables (rule 2) | TRUE | `required:"true"` on three fields. | none |
| 4 | Order of extra checks: throttle, actor limit, setup token, OAuth limit (Flows) | TRUE | `Load`. | none |
| 5 | Zero throttle refused unless `GHD_ALLOW_ZERO_AUTH_THROTTLE` is `1` (rule 4) | TRUE | `Load`. | none |
| 6 | Negative actor limit refused; message says 0 turns it off (rule 5) | TRUE | Error text. | none |
| 7 | `SETUP_TOKEN` under 16 bytes refused, empty accepted (rule 9) | TRUE | `minSetupTokenLen = 16`, `len()`. | none |
| 8 | `parsePrefix`: unmap, full-length prefix, mapped range under 96 refused, `Masked` (rules 11, 12) | TRUE | `parsePrefix`. | none |
| 9 | `IsDevelopment` is an exact comparison (rule 13) | TRUE | `c.AppEnv == "development"`. | none |
| 10 | Five placeholder markers (rule 15) | TRUE | `InsecureSecret`. | none |
| 11 | `JWT_SECRET` named only at 32 bytes or more, not an exact example (rule 16) | TRUE | `Config.InsecureSecrets`. | none |
| 12 | Four example secrets (Key types) | TRUE | `exampleSecrets`. | none |
| 13 | Callers: four `cmd/server` files, `server.go`, `notify/email.go` (Who calls it) | TRUE | grep: these six files. | none |
| 14 | `IsDevelopment` has no caller outside the package (Configuration) | TRUE | grep. | none |
| 15 | `SLA_ENABLED` true stores `sla_enabled` true at start, never false (Configuration) | TRUE | `main.go`: `if cfg.SLAEnabled { SetBool(..., true) }`. | none |
| 16 | Edge 5: `0`, `0s`, `-1s` refused (Edge cases) | TRUE | Test table. | none |
| 17 | "`TestLoad_Defaults` pins the first six listed and `OAUTH_RATE_LIMIT_PER_MINUTE`" (rule 3) | WRONG | The test asserts `HTTPPort`, `SMTPPort`, `AttachmentDir`, `AppEnv`, `SLAEnabled` and `OAuthRateLimitPerMinute`. It does not assert `LogLevel`. The note's own "Tests that pin it" has the right list. | See fixes. |
| 18 | "`cmd/server` decides the signing key ... a value shorter than 32 bytes is replaced by a generated key" (rule 8) | IMPRECISE | `cmd/server` only discards an exact example. The 32-byte rule and the generation are in `auth.ResolveJWTSecret`. | See fixes. |
| 19 | `Load` does not range-check `AUTH_RATE_LIMIT_PER_MINUTE`, with `TestLoad_RequiredFields` cited (rule 17) | IMPRECISE | The statement is true (`Load` has no such check). The cited test has four cases (all set, no `DATABASE_URL`, no `BASE_URL`, no `JWT_SECRET`) and never sets this variable; no config test does. The citation does not support the sentence. | See fixes. |
| 20 | `TestLoad_RequiredFields` clears `SAML_ENABLED`, which `Config` does not have (Open questions) | TRUE | `SAML_ENABLED` appears only in `config_test.go`. | none |
| 21 | Test list (Tests that pin it) | TRUE | All ten names exist. | none |

## Gaps

- `LOG_LEVEL` default has no test; add it to the callout that lists unpinned defaults.

## Diagram check

The flowchart matches `Load`.

## Required fixes

1. Old text:

   ````text
   `TestLoad_Defaults` pins the first six listed and `OAUTH_RATE_LIMIT_PER_MINUTE`
   ````

   New text:

   ````text
   `TestLoad_Defaults` pins `HTTP_PORT`, `SMTP_PORT`, `ATTACHMENT_DIR`, `APP_ENV`, `SLA_ENABLED` and `OAUTH_RATE_LIMIT_PER_MINUTE`; no test pins the `LOG_LEVEL` default
   ````

2. Old text:

   ````text
   `cmd/server` decides the signing key: an exact published example is discarded, and a value shorter than 32 bytes is replaced by a generated key stored in the database.
   ````

   New text:

   ````text
   `cmd/server` discards an exact published example, then `auth.ResolveJWTSecret` keeps a value of 32 bytes or more and otherwise generates a key and stores it in the database.
   ````

3. Old text:

   ````text
   a negative value is accepted as read. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_RequiredFields)
   ````

   New text:

   ````text
   a negative value is accepted as read. (src: backend/internal/config/config.go#Load) No test pins this.
   ````

## Not checked

Nothing material was left unchecked in the sample.
