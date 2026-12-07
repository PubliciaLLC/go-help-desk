---
title: "Review: rate-limits"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: rate-limits

Accuracy review of [[rate-limits]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (security): every numbered rule, every edge case and every row of the limiter table was traced to the code. The note was not edited.

## Summary verdict

**FAIL.** One WRONG claim in a zero-tolerance note: the fourth open question misstates DESIGN.md. Eight imprecise statements. The limiter table, the budgets, the keys, the order of the guest upload checks, the placement of `ActorLimit` and the tarpit are all right.

Counts: 92 claims checked, 1 wrong, 8 imprecise, 0 unverifiable.

Recounts (all reproduced):

- **Limiters**: 14 calls of `ratelimit.New(` outside tests: 8 in `server.go` (`auth`, `guest-resend`, `guest-upload`, `guest-refusal`, `on-behalf`, `password-reset`, `template-test`, `actor`) and 6 in `connections.go` (`oauth-register`, `oauth-register-addr`, `oauth-authorize`, `oauth-token`, `oauth-revoke`, `connect-page`).
- **`auth:*` keys**: nine (`login`, `change-password`, `signup`, `verify-email`, `guest-submit`, `guest-fields`, `guest-resend`, `forgot-password`, `reset-password`).
- **`authmw.ClientAddr(` call expressions outside tests**: ten, in ten functions (the nine the note names and `oauthLimitKey`).

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 to 22 | The 22 rows of the limiter table: name, stored key, budget, window, where charged, answer over budget | The limiters | TRUE | `server.New`, `Server.buildOAuthLimiters`, the constants (`guestRefusalsPerHour` 20, `onBehalfMailPerHour` 40, `templateTestsPerWindow` 5 per `templateTestWindow` 10 minutes, `oauthRegisterPerHour` 20, `oauthRegisterAddrPerHour` 200, `oauthAuthorizePerMinute` 60, `oauthRevokePerMinute` 600, `connectPagePerMinute` 60), and each call site. `loginRateKey` is the SHA-256 hex of the trimmed, lower-cased email; `nameDigest` is its first 16 hex characters for the client name. Every test named in the table exists | none |
| 23 | One store; `unconfiguredRateStore` errors on every call | Rule 1 | TRUE | `server.New` sets it when no option did; all four methods return `errRateStoreMissing` | none |
| 24 | One statement; window opened when no row or `window_end <= now` | Rule 2 | TRUE | `TakeRateLimit` | none |
| 25 | Allowed while `N <= limit`; a refused attempt still counts | Rule 3 | TRUE | `Limiter.TakeWithLimit` | none |
| 26 | `now` from Go | Rule 4 | TRUE | `Limiter.clock`, `SetClock` | none |
| 27 | Zero or less turns a limiter off | Rule 5 | TRUE | `TakeWithLimit` reads the limit it is given; `AllowOnce`, `Refund`, `Exceeded`, `Reset` and `Tarpit` read the constructor's limit (1 for `guest-upload`, so its refund works) | none |
| 28 | `Retry-After`: whole seconds, rounded up, at least 1, four places | Rule 6 | TRUE | `tooManyAttempts`, `ActorLimit`, `oauthAllow`, `retryAfterSeconds` | none |
| 29 | A window per key | Rule 7 | TRUE | `TakeRateLimit`; the test exists | none |
| 30 | `allowOrRefuse`: `429 rate_limited`, fixed words, `500 internal_error` on a fault | Rule 8 | TRUE | `allowOrRefuse`, `tooManyAttempts`, `handleError` | none |
| 31 | Sign-in order; "on a right password clear the key"; "a correct password therefore always works" | Rule 9 | IMPRECISE | The order is right. A right password of an account that may not use local sign-in (a non-administrator while SAML is on) answers `403 saml_required` before `resetLoginLimit`, so the key is not cleared and the password does not sign in | Required fix 3 |
| 32 | `password_reset_required` is not counted and does not clear; quiet charge of `auth:forgot-password` | Rule 10 | TRUE | `Server.handleLocalLogin`, `allowQuietly` | none |
| 33 | `verifyOwnPassword`: tarpit, check, count a failure only, no clear | Rule 11 | TRUE | `Server.verifyOwnPassword`; called from `handleChangePassword` and the re-authentication handler | none |
| 34 | The tarpit | Rule 12 | TRUE | `Limiter.Tarpit`: one turn at a time on a one-deep channel, the turn held for one delay, a request that waits one delay without the turn goes ahead, the slot deleted when `waiting` is zero; `Exceeded` is `n >= limit` on a read; `tarpitIfExceeded` | none |
| 35 | Feature switch first, then the charge, before the body; verify-email, reset-password and forgot-password "charge first" | Rule 13 | IMPRECISE | True for signup, guest create, guest fields and guest resend. `handleGuestFollowUp` first checks the link and that the ticket is Closed (`404 not_found`), then the switch, then charges. `handleResetPassword` first answers `503 email_not_configured` when the reset service is not wired | Required fix 4 |
| 36 | `AllowOnce`: marker key, 24 hours, order, plain `Allow` outside the worker, match before charge | Rule 14 | TRUE | `Limiter.AllowOnce` (`storeKey("once:" + onceID + ":" + key)`, `onceMarkerWindow`), `allowOncePerRow`, `PrepareGuestLink` | none |
| 37 | Guest upload: order of checks and refunds | Rule 15 | TRUE | `Server.handleGuestUploadAttachment`: setting, link, lifecycle, cap (`409 guest_attachment_limit`), `guest-refusal` taken, `guest-upload` taken with the setting's figure; an hourly refusal or fault refunds the refusal unit; after the upload a status below 400 refunds the refusal unit and `refundable` (`too_large`, `bad_request`, `invalid_filename`, `unsupported_type`, 4xx only) refunds the hourly unit. Not said: the cap refusal that comes from inside the upload transaction also keeps its unit | Gap 2 |
| 38 | `Refund` only in the same window, never below zero | Rule 16 | TRUE | `RefundRateLimit` | none |
| 39 | `on-behalf`: after validation, before the lookup, never refunded; REST generic words, MCP its own sentence | Rule 17 | TRUE | `Server.ResolveOnBehalf`; `writeDoorError` sends a 429 `OnBehalfError` to `tooManyAttempts` | none |
| 40 | Template test: after render, before send, kept on a failed send | Rule 18 | TRUE | `Server.handleTestEmailTemplate` | none |
| 41 | What `ActorLimit` counts; two buckets | Rule 19 | TRUE | `ActorLimit`, `actorBucket`, `isRead` | none |
| 42 | `ActorLimit` placement; the OAuth router has none; answers | Rule 20 | TRUE | `buildRouter`: after `SessionAuth`, `APIKeyAuth`, `BearerAuth`, before `Provenance`. `ProtectMCP`: `RequireRole(RequireMFA(ActorLimit(Provenance(BuildViewer(next)))))`. `OAuthHandler` uses `ClientAddress`, `securityHeaders`, `RequestID`, `jsonRecoverer`, `oauthRequestLogger`, `oauthCORS` and nothing else | none |
| 43 | `ClientAddress` | Rule 21 | TRUE | `clientFor`, `parseEntry`, `parseAddr` | none |
| 44 | Outermost on three entry points | Rule 22 | TRUE | first `r.Use` in `buildRouter` and in `OAuthHandler`; outermost wrapper in `ProtectMCP` | none |
| 45 | `TRUSTED_PROXIES` parsing | Rule 23 | TRUE | `PrefixList.Decode`, `parsePrefix` (a mapped range under 96 bits is refused) | none |
| 46 | IPv4 by address, IPv6 by `/64` | Rule 24 | TRUE | `Server.oauthLimitKey`; DESIGN's Tokens section says "/64 for IPv6" | none |
| 47 | `oauthAllow` answers; token charges after the switch and before the form | Rule 25 | TRUE | `oauthAllow`, `handleConnectionToken` | none |
| 48 | Registration: when charged, what is refunded, fixed 3,600 seconds | Rule 26 | TRUE | `handleOAuthRegister`, `refund`, `registerRetryAfter` | none |
| 49 | Authorize: when charged, 302 to `/connect?error=rate_limited`, fault `500 server_error` | Rule 27 | TRUE | `handleConnectionAuthorize`, `connectPage`, `connection.PageRateLimited` | none |
| 50 | `connect-page`: "charged before any row is read" | Rule 28 | IMPRECISE | `connectOpen` runs first: it reads the connections and MCP settings and the redirect allow-list (`404 unavailable`) and refuses a machine credential (`403 session_required`). The charge is before the handle is read and before any request row is looked up | Required fix 5 |
| 51 | "A store fault refuses everywhere except four places that only log" | Rule 29 | IMPRECISE | Three places log and let the request go on: the tarpit read, the reset after a correct password, a failed refund (guest uploads, registration). The fourth, `allowQuietly`, logs and **refuses** (no reset mail is queued), so it is not an exception to "refuses". The sweep in `main` also only logs a fault | Required fix 2 |
| 52 | The sweep | Rule 30 | TRUE | goroutine in `cmd/server/main.go` on a five-minute ticker; `Store.DeleteExpired`, `SweepBatch` 5,000; `DeleteExpiredRateLimits` repeats the expiry test | none |
| 53 | Same name shares, different names do not | Rule 31 | TRUE | `Limiter.storeKey` | none |
| 54 to 68 | The 15 edge cases | Edge cases | TRUE | Each cited test exists and its body matches (read: `TestLoginThrottle_IsKeyedOnTheAccount`, `TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`, `TestGuestUploadLimits_ARefusalBudget429DoesNotSpendAnHourlyUpload`). Edge 4: `oauthLimitKey` returns the empty string. Edge 5: the flag is a field of the `Server`, set once. Edge 15: `Load` checks the sign of the actor and OAuth limits only | none |
| 69 | Tarpit concept linked to the glossary's "Trusted proxies" | Concepts | IMPRECISE | The glossary has no Tarpit entry; the link points at an unrelated term | Required fix 6 |
| 70 | Sign-in sequence diagram | Flows | TRUE | Matches `handleLocalLogin`. It leaves out the `password_reset_required` and `saml_required` branches | Gap 3 |
| 71 | Client address flowchart | Flows | TRUE | Matches `clientFor` branch by branch | none |
| 72 | REST interface table | Interfaces | TRUE | Each route and limit matches the call sites | none |
| 73 | MCP: every `POST` to `/mcp` counts; `create_ticket` with `reporter_email` spends `on-behalf` | Interfaces | TRUE | `ProtectMCP`; `ResolveOnBehalf`. `ActorLimit` counts every method but `GET`, `HEAD` and `OPTIONS`, so a `DELETE` to `/mcp` counts too | none |
| 74 to 79 | Five variables with defaults, and the setting (1 to 30, default 3) | Configuration | TRUE | `config.Config` (10, `1s`, 300, 600, empty); `GuestAttachmentUploadsPerHour` | none |
| 80 | "Over-budget and fault answers are logged only where the code says so (`allowQuietly`, `ActorLimit`, `oauthAllow`, the tarpit read, the reset, refunds)" | Events and audit | IMPRECISE | No over-budget answer is logged by any of them. Every fault is logged: `handleError` logs the 500 of `allowOrRefuse`, `connectLimit` and the guest upload, and authorize and register log their own | Required fix 7 |
| 81 | "Not limited by `rate_limit_counters`" list | Security notes | IMPRECISE | The four named routes are right (`MFALockDuration` is a fixed 15 minutes; `handleOIDCLogin` writes into the session the browser already has; `handleSetup` and `handleOAuthToken` call no limiter). `SETUP_TOKEN` is optional: 16 characters is required only when it is set. The last clause reads as if every request with no signed-in actor were unlimited; the routes that are in fact uncounted are not named | Required fix 8 |
| 82 to 85 | Accounts not addresses; `TRUSTED_PROXIES` too broad; the tarpit bounds a serial guesser; caller-chosen keys | Security notes | TRUE | `loginRateKey`, `verifyOwnPassword`; `clientFor`; the comment and code of `Tarpit`; the sweep | none |
| 86 to 88 | The three counts under "How the counts were taken" | Open questions | TRUE | reproduced, see Recounts | none |
| 89 | DESIGN writes `auth:login:<email>`; the code hashes; the data note repeats DESIGN | Open question 1 | TRUE | DESIGN's table; `loginRateKey`; see "The data note" below | none |
| 90 | DESIGN says `Retry-After` is the time left; register sends 3,600 and authorize none | Open question 2 | IMPRECISE | The general sentence is in DESIGN's "Rate limits (#621)". DESIGN's own Registration section already says "the whole window (3600 seconds)", and its authorize text says the answer is a redirect. So the code agrees with DESIGN's specific sections. The part about the ADR is right | Required fix 9 |
| 91 | DESIGN says two places and seven callers; the code has three and ten | Open question 3 | TRUE | `OAuthHandler`; ten call expressions | none |
| 92 | "DESIGN.md's table lists 'guest form' as one budget. The code gives ... `GET /guest/fields` its own" | Open question 4 | WRONG | DESIGN's table lists "guest form, guest form field lookup (`GET /guest/fields`), guest resend form" as separate entries, each keyed `auth:<route>:<client address>`. DESIGN does give the field lookup its own budget. What DESIGN does not say is that `POST /guest/follow-up` shares the `guest-submit` key with `POST /guest/tickets` | Required fix 1 |

The fifth open question (the change-password budget is not cleared by a correct password) is a real question: `verifyOwnPassword` has no reset.

## The data note

The writer's claim is confirmed. [[data-instance-and-misc]] is wrong in two places:

- Its `rate_limit_counters` section says "`auth:login:<email>` is one key". The stored key is `auth:login:` and the SHA-256 hex of the trimmed, lower-cased address (`loginRateKey`).
- Its security note says "Some rate-limit keys contain an address that a caller typed into a form, in clear text ... The sign-in limiter keys on the address, and the migration comment says so." No key holds a typed email address in clear text. The migration comment says only that some keys are chosen by the caller. The address keys that are stored in clear are client network addresses (`auth:signup:<addr>` and the like).

## Disagreements between DESIGN.md and the code

Confirmed, as the note states them:

1. The sign-in key: DESIGN writes `auth:login:<email>`; the code stores a hash.
2. Client address: DESIGN names two places for `ClientAddress` and "seven callers"; the code has three places and ten call expressions.
3. [[adr-0011-rate-limits-in-database]] says the OAuth endpoints answer `429 temporarily_unavailable` when a limit is spent; `GET /oauth/authorize` answers a 302.

Not confirmed as stated:

4. `Retry-After` (open question 2): DESIGN's Registration section and its authorize text already describe what the code does. Only the general sentence in "Rate limits (#621)" is too broad.
5. "Guest form" (open question 4): DESIGN lists the field lookup separately. The real residue is that DESIGN does not say the follow-up shares `guest-submit`.

Not flagged by the note, and real:

6. DESIGN's "Rate limits (#621)", bullet "Not here", says the MFA count has "its own escalating lock". The code has a fixed lock (`MFALockDuration`, 15 minutes), as the note and the ADR say.

## Gaps a rebuilder would have to guess

1. Which anonymous or half-signed-in routes have no counter at all. From the routers: `POST /api/v1/guest/replies` and `GET /api/v1/guest/ticket` (link token only), `POST /api/v1/auth/local/mfa/verify` (user-row lock), the two passkey sign-in routes, the SAML routes, `GET /api/v1/auth/oidc/callback`, `GET /api/v1/auth/providers`, `GET /api/v1/auth/signup/status`, `GET /api/v1/setup/status`, `GET /api/v1/site`, `GET /api/v1/logo`, the public catalogue trio, `/health`, and the `/.well-known/*` metadata.
2. The words of the two guest upload 429s differ from the generic ones ("Too many of this ticket's uploads were refused. Please try again later." and "You can attach at most N files an hour to this ticket. Please try again later."). The cap refusal from inside the upload transaction keeps its hourly unit.
3. The sign-in diagram has no branch for `password_reset_required` or `saml_required`.
4. `allowOncePerRow` reads the row id from `notify.RowID(ctx)`; the note does not say where the id comes from.

## Diagram check

- Sign-in sequence: order and calls match `handleLocalLogin` and `tarpitIfExceeded` (`Exceeded` reads `GetRateLimitCount`; a failure calls `TakeRateLimit`; success calls `ResetRateLimit`). Two branches are left out (gap 3).
- Client address flowchart: matches `clientFor`. An empty header gives one empty entry, which does not parse, so the connecting address is used, as the chart shows.

## Required fixes

1. Open question 4. Old: "DESIGN.md's table lists "guest form" as one budget. The code gives `POST /guest/tickets` and `POST /guest/follow-up` one shared key (`guest-submit`) and `GET /guest/fields` its own (`guest-fields`), each with the auth budget. Worth saying in DESIGN." New: "DESIGN.md's table lists the guest form and the guest form field lookup separately and does not say that `POST /guest/follow-up` shares the guest form's key. The code charges `POST /guest/tickets` and `POST /guest/follow-up` to one key (`guest-submit`). Worth saying in DESIGN."
2. Rule 29. Old: "A store fault refuses everywhere except four places that only log: the tarpit's `Exceeded` read (no delay), the reset after a correct password (sign-in goes on), a refund that fails (guest uploads, registration), and `allowQuietly`, which logs and returns "not allowed"." New: "A store fault refuses everywhere except three places that log it and go on: the tarpit's `Exceeded` read (no delay), the reset after a correct password (sign-in goes on) and a refund that fails (guest uploads, registration). `allowQuietly` has no response to write: it logs the fault and refuses, so no reset mail is queued. The sweep logs a fault and tries again five minutes later."
3. Rule 9. Old: "A correct password therefore always works". New: "A correct password is therefore never refused by the counter (an account that may not sign in locally while SAML is on is refused `403 saml_required` before the key is cleared)".
4. Rule 13. After "before reading the body" add: "`POST /guest/follow-up` first checks the link and that the ticket is Closed (`404 not_found`), then the switch, then charges." Old: "`POST /auth/reset-password` and `POST /auth/forgot-password` (after its email check) charge first". New: "`POST /auth/reset-password` (after its check that password reset is wired) and `POST /auth/forgot-password` (after its email check) charge next".
5. Rule 28. Old: "charged before any row is read". New: "charged after the connections switch, the redirect allow-list and the refusal of a machine credential, and before the handle is read or any request row is looked up".
6. Concepts, Tarpit. Remove the link to the glossary's "Trusted proxies" entry, or add a Tarpit entry to the glossary and link that.
7. Events and audit. Old: "Over-budget and fault answers are logged only where the code says so (`allowQuietly`, `ActorLimit`, `oauthAllow`, the tarpit read, the reset, refunds)." New: "No limiter logs an over-budget answer. Every counter fault is logged: `handleError` logs the 500 of `allowOrRefuse`, `connectLimit` and the guest upload, and `ActorLimit`, `oauthAllow`, authorize, registration, `allowQuietly`, the tarpit read, the reset and the refunds log their own."
8. Security notes, first bullet. Old: "`POST /api/v1/setup` (no limit; `SETUP_TOKEN` must be 16 characters or more)". New: "`POST /api/v1/setup` (no limit; `SETUP_TOKEN` is optional and must be 16 characters or more when set)". Replace the last clause with the list in gap 1, and keep the sentence that the actor limit skips every caller who is not fully signed in.
9. Open question 2. Say that DESIGN's Registration section already gives the whole window and that only the general sentence in "Rate limits (#621)" is too broad.
10. Add a question callout for disagreement 6 (the MFA lock is fixed, DESIGN says escalating).
11. In [[data-instance-and-misc]] (another writer's note): replace "`auth:login:<email>` is one key" with "`auth:login:<sha256 hex of the email>` is one key", and rewrite the security note as described under "The data note".

## What I could not check

- No database-backed test was run (the shared database was in use). The limiter, store and server tests were read, not run. The middleware and config packages, which need no database, were run and passed.
- `TestConcurrentAttemptsCannotBothPassTheLimit` was read (4 replicas of 25 goroutines, limit 5), not run.
