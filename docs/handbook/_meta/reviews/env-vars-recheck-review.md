---
title: "Review: env-vars (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: env-vars (recheck)

Second-pass accuracy review of the note `env-vars` (folder `70-operations`) at the pinned commit,
after the fixes for the first review (`env-vars-review`, PASS WITH FIXES). Read against
`backend/internal/config/config.go`, `compose_env_test.go`, `backend/cmd/server/main.go`,
`jwtsecret.go`, `prepare_reply_search.go`, `backend/internal/server/server.go`,
`handler_oauth_token.go`, `backend/internal/server/notify/email.go` and `docker/docker-compose.yml`.
The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 30 claims checked: 0 wrong, 2 imprecise (minor), 0 unverifiable.

All seven required fixes of the first review are in and true. Two sentences the first review
listed as gaps or left alone are still loose. No security claim is wrong.

Recount: 21 `envconfig` tags; non-test reads with `os.Getenv` or `os.LookupEnv` are `APP_ENV`
(`main.go:192`), `DATABASE_URL` (`prepare_reply_search.go:79`), `GHD_ALLOW_ZERO_AUTH_THROTTLE`
(`config.go:168`) and `TEST_DATABASE_URL` (two test helpers). Test files read three more:
`GHD_TEST_MAIN_ARGS`, `BENCH_LIST`, `GHD_UPDATE_GOLDEN`. The note now names all of them.

## First-round findings

| First-round finding | State now | Is the fix true in code? |
|---|---|---|
| Scope: "four variables" (WRONG) | three, named | yes |
| "Type column" (IMPRECISE) | "Default column" | yes |
| `APP_ENV` row (IMPRECISE) | `Config` (field `AppEnv`, unused) and `main.go` (presence only) | yes |
| Rule 9: exemptions (IMPRECISE) | five names listed | yes. `compose_env_test.go` lines 56 to 60: `GHD_VERSION`, `COMPOSE_PROFILES`, `DATABASE_URL`, `HTTP_PORT`, `ATTACHMENT_DIR` |
| `SMTP_PASSWORD` security note (IMPRECISE) | TLS: implicit on 465, STARTTLS elsewhere; plain only to a private address with no user and no password | yes. `sendMail`: `o.Implicit`; three `else if` branches |
| `JWT_SECRET` use (IMPRECISE) | signs in `grantClientCredentials`, verified in the bearer middleware | yes. `handler_oauth_token.go:206` is inside `grantClientCredentials`; `authmw.BearerAuth(s.cfg.JWTSecret, ...)` at `server.go:139` (`ProtectMCP`) and `:881` (`buildRouter`) |
| Test-only variables (gap) | three added with the test that reads each | yes: `TestGolden_EveryMailIsByteIdenticalWithNoOverride`, `TestListScale`, `TestMainRefusesAStrayArgument` |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | Three variables read outside the config package | Scope | TRUE | recount |
| 2 | Five exempt names | Rule 9 | TRUE | the map in the test |
| 3 | Five compose defaults pinned | Rule 9 | TRUE | `TestComposeEnvDefaults` cases |
| 4 | `GHD_UPDATE_GOLDEN` read in the golden test | Read outside | TRUE | `golden_test.go:139` |
| 5 | `BENCH_LIST` read in `TestListScale` | Read outside | TRUE | `ticketlist_scale_test.go:24` |
| 6 | `GHD_TEST_MAIN_ARGS` read in `TestMainRefusesAStrayArgument` | Read outside | TRUE | `args_test.go:54` |
| 7 | `APP_ENV`: `os.LookupEnv`, presence only | Read outside | TRUE | `main.go:192` |
| 8 | `DATABASE_URL` read by `prepare-reply-search` with `os.Getenv` | Read outside | TRUE | line 79 |
| 9 | Signs OAuth access tokens in `grantClientCredentials` | JWT_SECRET | TRUE | `auth.IssueAccessToken(client, scopes, s.cfg.JWTSecret)` |
| 10 | Verified in the bearer-token middleware | JWT_SECRET | TRUE | `ProtectMCP`; also `buildRouter`, which the note does not cite |
| 11 | `SMTP_PASSWORD` only over TLS | Security notes | TRUE | `sendMail` |
| 12 | Plain SMTP only to a private address, with no user and no password | Security notes | TRUE | `else if !isPrivateIP(peerIP(conn))` |
| 13 | Port 465 is implicit TLS | SMTP_PORT | TRUE | `usesImplicitTLS` |
| 14 | "Used for SMTP AUTH PLAIN after STARTTLS" | SMTP_USER | IMPRECISE (A) | also after implicit TLS on port 465 |
| 15 | "The field defaults are in docker-compose.yml's app block where Compose forwards the variable, and in the envconfig tags of Config otherwise" | Summary | IMPRECISE (B) | every default is in the tag; Compose repeats some. First review, gap 5; not changed |
| 16-29 | Fourteen Compose lines: 138, 139, 149, 152, 153, 168, 169, 172, 175, 177, 178, 179, 187, 188 (and the comment at 176 that the open question quotes) | per variable | TRUE | each line read; the SMTP five are forwarded at lines 181 to 185 |
| 30 | Invalid `LOG_LEVEL` logs WARN and falls back to `info` | LOG_LEVEL | TRUE | `main.go` lines 186 to 189 |

## Gap list

1. "Since" lines: still on some variables only (first review, gap 4).
2. `GHD_VERSION` and `COMPOSE_PROFILES` are named only as exemptions in Rule 9; what they do is in `docker-and-compose`.

## Required fixes (wording)

1. Summary. Old: `The field defaults are in docker/docker-compose.yml's app block where Compose forwards the variable, and in the envconfig tags of Config otherwise`
   New: `Every field default is in the envconfig tags of Config. Where Compose forwards a variable, its app block repeats the default.`
2. SMTP_USER. Old: `Used for SMTP AUTH PLAIN after STARTTLS.` New:
   `Used for SMTP AUTH PLAIN once the session is encrypted (implicit TLS on port 465, STARTTLS otherwise).`

## What I could not check

- The "Since" claims rest on the upgrade notes' headings.
