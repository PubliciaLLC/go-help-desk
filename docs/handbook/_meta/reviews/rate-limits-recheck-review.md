---
title: "Review: rate-limits (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: rate-limits (recheck)

Second-pass accuracy review of [[rate-limits]] at the pinned sha, after the note failed its first review ([[rate-limits-review]]). Reviewer: Fable. Zero-tolerance note (security). Every first-round finding was re-traced in the code, and a new sample of 26 claims was drawn, weighted to the text the fixer added. The note was not edited. The `rate_limit_counters` rows of the data note are reviewed in [[data-instance-and-misc-recheck-review]].

## Verdict

**PASS WITH FIXES.** All 9 first-round findings (1 wrong, 8 imprecise) are fixed and the fixes are true in code; the question callout for the MFA lock was added and is true. New sample: 26 claims checked, 0 wrong, 1 imprecise, 0 unverifiable. The imprecise claim is in the list of uncounted routes that the fix added to the first security note: it reads as complete and leaves out two public routes.

## First-round findings

| First-round # | Finding | Fixed? | Is the fix true in code? | Evidence |
|---|---|---|---|---|
| 92 (wrong) | Open question 4 said DESIGN lists "guest form" as one budget | Yes | Yes | DESIGN.md line 3101 lists "guest form, guest form field lookup (`GET /guest/fields`), guest resend form" and does not mention the follow-up. `handleGuestCreateTicket` and `handleGuestFollowUp` both charge `"guest-submit:" + ClientAddr`; `handleGuestFields` charges `"guest-fields:"` |
| 31 (imprecise) | Rule 9: "a correct password therefore always works" | Yes | Yes | `handleLocalLogin`: `IsLocalAuthAllowed` answers `403 saml_required` and returns before `resetLoginLimit`. The fixer also added "(the tarpit still delays it)": `tarpitIfExceeded` runs before `VerifyPasswordForSignIn` whatever the password, so that is right too |
| 35 (imprecise) | Rule 13: order of switch and charge on follow-up, reset and forgot | Yes | Yes | `handleGuestFollowUp`: link and `IsClosed` (`404`), then `GuestSubmissionEnabled` (`404`), then the charge. `handleResetPassword`: `s.passwordReset == nil` answers `503 email_not_configured` first. `handleForgotPassword`: `passwordResetAvailable()` first. The two verify-email handlers charge on their first line |
| 50 (imprecise) | Rule 28: "charged before any row is read" | Yes | Yes | `connectOpen` (connections switch, redirect allow-list, `403 session_required` for a machine actor) runs before `connectLimit` in both callers; the handle is read after |
| 51 (imprecise) | Rule 29: four places that only log | Yes | Yes | `tarpitIfExceeded`, `resetLoginLimit`, `refundGuestUnit` and `refund` log and go on; `allowQuietly` logs and returns false; `main` logs a sweep fault at warning level and the ticker fires again in 5 minutes |
| 69 (imprecise) | Tarpit concept linked to an unrelated glossary entry | Yes | Yes | The Tarpit bullet has no link now |
| 80 (imprecise) | Events and audit: which answers are logged | Yes | Yes for every site named | `handleError` ends in `slog.Error("internal error", ...)`; `ActorLimit`, `oauthAllow`, `handleConnectionAuthorize`, `allowQuietly`, `tarpitIfExceeded`, `resetLoginLimit`, `refundGuestUnit` and `refund` each log their fault. No over-budget branch logs |
| 81 (imprecise) | Security notes: `SETUP_TOKEN` and the uncounted routes | Yes | `SETUP_TOKEN` yes. The route list is true for every route it names and leaves two out (new claim 9) | `config.Load`: `if n := len(cfg.SetupToken); n > 0 && n < minSetupTokenLen`, with `minSetupTokenLen = 16` |
| 90 (imprecise) | Open question 2 misstated DESIGN on `Retry-After` | Yes | Yes | The question now only says the ADR's sentence does not cover `GET /oauth/authorize`. [[adr-0011-rate-limits-in-database]] still says the OAuth endpoints answer `429 temporarily_unavailable`; `handleConnectionAuthorize` redirects with `http.StatusFound` |
| Fix 10 | A question callout for the MFA lock | Yes | Yes | DESIGN.md line 3118: "its own escalating lock". `user.MFALockDuration = 15 * time.Minute`, passed unchanged to `ClaimMFAAttempt` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Fourteen named limiters (summary) | TRUE | Eight `ratelimit.New` in `server.go`, six in `connections.go` | none |
| 2 | Operators tune three with environment variables; the rest are fixed or read from one setting (summary) | TRUE | `cfg.AuthRateLimitPerMinute`, `cfg.ActorRateLimitPerMinute`, `s.cfg.OAuthRateLimitPerMinute`; `guest-upload` reads `GuestAttachmentUploadsPerHour` at each call; the others are constants | none |
| 3 | An account refused `403 saml_required` keeps its count (rule 9) | TRUE | `handleLocalLogin`, as above | none |
| 4 | A right password is never refused by the counter; the tarpit still delays it (rule 9) | TRUE | `allowOrRefuse` is only in the `err != nil` branch | none |
| 5 | `password_reset_required` is neither counted nor clears the key, and spends one quiet unit of the forgot-password key (rule 10) | TRUE | `allowQuietly(ctx, s.loginLimiter, forgotPasswordKey(r))`, evaluated only when `passwordResetAvailable()` | none |
| 6 | Follow-up: link and Closed, then the switch, then the charge (rule 13) | TRUE | `handleGuestFollowUp` | none |
| 7 | The consent routes charge after the three checks of `connectOpen` and before the handle is read (rule 28) | TRUE | `connectOpen`, `connectLimit`, `readHandle` | none |
| 8 | Three places log and go on; `allowQuietly` refuses; the sweep retries in five minutes (rule 29) | TRUE | As above; `time.NewTicker(5 * time.Minute)` in `main` | none |
| 9 | "Routes that reach no counter at all: ..." (security notes, first bullet) | IMPRECISE | Every route named is right: none of their handlers is among the limiter call sites, and `ActorLimit` skips a caller who is not fully signed in. The list reads as complete and is not. `routePolicy` has two more public routes with no limiter: `GET /api/v1/branding/icons/{file}` and `GET /api/v1/branding/manifest.webmanifest` (`handleServeSiteIcon`, `handleServeManifest`). `POST /api/v1/auth/local/logout` by a caller who is not fully signed in also reaches none | Required fix 1 |
| 10 | `SETUP_TOKEN` is optional and must be 16 characters or more when set (security notes) | TRUE | `config.Load` | none |
| 11 | The MFA code has a fixed 15-minute lock on the user row (security notes) | TRUE | `MFALockDuration` | none |
| 12 | The actor limit skips guest links, anonymous callers, half-signed-in sessions and sessions owing a password change (security notes) | TRUE | `ActorLimit`: `a == nil`, `!a.MFAPassed`, `a.MustChangePassword` | none |
| 13 | No limiter logs an over-budget answer (events and audit) | TRUE | `tooManyAttempts`, `ActorLimit`, `oauthAllow` and the guest upload write the answer and return without a log call | none |
| 14 | `0` turns all nine `auth:*` keys off (configuration) | TRUE | Nine key prefixes on `s.loginLimiter`: `login`, `change-password`, `signup`, `verify-email`, `guest-submit`, `guest-fields`, `guest-resend`, `forgot-password`, `reset-password` | none |
| 15 | `Exceeded` is true when the live window's count is at least the budget (rule 12) | TRUE | `return n >= l.limit, nil`; `GetRateLimitCount` filters `window_end > now` | none |
| 16 | The marker key is `<name>:once:<row id>:<key>` with a 24-hour window (rule 14) | TRUE | `l.storeKey("once:" + onceID + ":" + key)`; `onceMarkerWindow = 24 * time.Hour` | none |
| 17 | A refund needs the same `window_start` and never goes below zero (rule 16) | TRUE | `RefundRateLimit` at line 32 of `rate_limit.sql` | none |
| 18 | `ActorLimit` is after the three authenticators and before `Provenance` in `buildRouter`, and after `RequireRole` and `RequireMFA` in `ProtectMCP`; the OAuth router has none (rule 20) | TRUE | `buildRouter` lines 879 to 889; `ProtectMCP`; `OAuthHandler` | none |
| 19 | `ClientAddress` is outermost in all three entry points (rule 22) | TRUE | First `r.Use` in `buildRouter` and `OAuthHandler`; outermost wrap in `ProtectMCP` | none |
| 20 | Negative actor and OAuth budgets stop the server; a zero throttle delay does unless the test variable is 1 (edge case 14) | TRUE | `config.Load` lines 167 to 188 | none |
| 21 | A negative `AUTH_RATE_LIMIT_PER_MINUTE` is accepted and reads as off (edge case 15) | TRUE | `Load` has no check on it; `TakeWithLimit`: `limit <= 0` allows | none |
| 22 | The sweep deletes in batches of 5,000 and re-tests expiry on the locked row (rule 30) | TRUE | `SweepBatch = 5000`; `DeleteExpiredRateLimits` at line 61 repeats `window_end <= now` in the outer WHERE | none |
| 23 | MCP `create_ticket` with `reporter_email` answers the sentence "too many tickets filed with reporter_email; please wait and try again"; REST answers the generic words (rule 17) | TRUE | `ResolveOnBehalf` builds `OnBehalfError` with that message; `writeDoorError` sends a 429 one to `tooManyAttempts` | none |
| 24 | Ten `authmw.ClientAddr(` call expressions outside tests (open questions) | TRUE | `grep` gives 10 | none |
| 25 | Question: DESIGN says "escalating lock"; the code has a fixed one | TRUE | DESIGN.md line 3118; `MFALockDuration` | none |
| 26 | Question: DESIGN lists the field lookup separately and does not say the follow-up shares the form's key | TRUE | DESIGN.md line 3101; the two handlers | none |

## Gaps a rebuilder would have to guess

1. The words of the two guest upload 429s differ from the generic ones ("Too many of this ticket's uploads were refused. Please try again later." and "You can attach at most N files an hour to this ticket. Please try again later."). The limiter table gives only the code. Carried over from the first review.
2. The sign-in diagram has no branch for `password_reset_required` or `saml_required`. Rules 9 and 10 state both. Carried over.
3. `allowOncePerRow` reads the row id from `notify.RowID(ctx)`; rule 14 says "no row id" without saying where the id comes from. Carried over.

## Diagram check

Neither diagram was changed by the fix. Both still match `handleLocalLogin`, `tarpitIfExceeded` and `clientFor`.

## Required fixes

1. Security notes, first bullet. Old: "`GET /api/v1/site`, `GET /api/v1/logo`, the three public catalogue routes, `/health` and the `/.well-known/*` metadata." New: "`GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/icons/{file}`, `GET /api/v1/branding/manifest.webmanifest`, the three public catalogue routes, `/health` and the `/.well-known/*` metadata; and `POST /api/v1/auth/local/logout` when the caller is not fully signed in."

## Not checked

- No database-backed test was run (the shared database was in use). The limiter, store and server tests were read, not run.
- "Every counter fault is logged" was traced for each site the sentence names. The outbox worker's handling of an error returned by `PrepareGuestLink` and `SendPasswordReset` was not traced.
- Rules 1 to 8, 15, 21, 23 to 27 and 31 were traced in the first review and not re-traced here beyond the claims listed.
