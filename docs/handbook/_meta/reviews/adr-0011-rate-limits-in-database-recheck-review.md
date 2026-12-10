---
title: "Review: adr-0011-rate-limits-in-database (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0011-rate-limits-in-database (recheck)

Second-pass accuracy review of [[adr-0011-rate-limits-in-database]] at the pinned sha, after the note failed its first review ([[adr-0011-rate-limits-in-database-review]]). Reviewer: Fable. Zero-tolerance note (security). Every first-round finding was re-traced in code, the seven cited test bodies were opened, and a new sample of 34 claims was drawn, mostly from text that changed.

## Verdict

**FAIL.** All 4 first-round findings (1 wrong, 2 imprecise, 1 unverifiable) are fixed. New sample: 34 claims checked, 1 wrong, 2 imprecise, 0 unverifiable. The one wrong claim is in a sentence the fix added: the MFA failed-attempt lock is called "escalating", and it is a fixed 15 minutes in code. The first review asked for that sentence in DESIGN's words, and DESIGN is wrong about the code here. The rest of the note is accurate; the repair is one sentence, one citation and a question callout.

## First-round findings

| First-round # | Finding | Fixed? | Is the fix true? | Evidence |
|---|---|---|---|---|
| 8 (wrong) | "never treated as an allowance", with no mention of the tarpit exception | Yes | Yes | `backend/internal/server/respond.go` `tarpitIfExceeded`: on an error from `Exceeded` it logs "attempt count could not be read; not slowing this attempt" and returns. The wrong guess that follows goes through `allowOrRefuse`, which refuses. The "Do not fix" bullet was not updated (new claim 21) |
| 4 (imprecise) | Two in-memory items listed, "three" referred to; the MFA count missing | Yes | Partly. The count is on the user row (true). "Escalating lock" is not what the code does (new claim 4) | `backend/queries/users.sql` `ClaimMFAAttempt`: `mfa_failed_attempts` and `mfa_locked_until` on `users` |
| 10 (imprecise) | The OAuth answer cited to the wrong functions | Yes | Yes | `backend/internal/server/connections.go` `oauthAllow`: `500 server_error` on a fault, `429 temporarily_unavailable` with `Retry-After` when spent |
| 17 (unverifiable) | "DESIGN accepts the cost" | Yes (removed) | Yes | The bullet now says "A refused request also counts", which the statement does (`count + 1` whatever the limit) |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The tarpit is the one exception: the fault is logged, the delay skipped, and the wrong guess that follows refuses (Decision) | TRUE | `tarpitIfExceeded` and its comment | none |
| 2 | OAuth endpoints: `500 server_error` on a counter fault, `429 temporarily_unavailable` when spent (Decision; "Code that enforces it") | TRUE | `oauthAllow` | none |
| 3 | The MFA failed-attempt count is on the user row, not in this table (Decision, first bullet of three) | TRUE | `users.mfa_failed_attempts`, written by `ClaimMFAAttempt` in `backend/queries/users.sql` | none |
| 4 | "with its own escalating lock" (same bullet) | **WRONG** | The lock does not escalate. `backend/internal/domain/user/service.go`: `MFAMaxFailedAttempts = 5`, `MFALockDuration = 15 * time.Minute`, both constants, passed unchanged to the store. `ClaimMFAAttempt` in `backend/queries/users.sql` sets `mfa_locked_until = now() + lock_seconds` once, does not move it while the account is locked ("the deadline does NOT move"), and clears it when it has expired. No statement lengthens the lock on a repeat. DESIGN's "Not here" paragraph and a comment in `backend/internal/server/server.go` both say "escalating"; the code disagrees with both | Required fix 1 |
| 5 | The same bullet cites `Service.RecordMFAFailure` | IMPRECISE | `RecordMFAFailure` is marked `Deprecated` in `service.go` ("Use ClaimMFAAttempt, which counts first") and no handler calls it. The two callers (`handler_auth.go` line 244, `handler_me.go` line 478) call `ClaimMFAAttempt` | Required fix 1 |
| 6 | The time is read by the Go side (`l.clock()`) and passed to the statement | TRUE | `TakeWithLimit`: `now := l.clock()`; `TakeRateLimit` uses `sqlc.arg(now)` and never `now()` | none |
| 7 | A limit of zero or less turns that limiter off without touching the store | TRUE | `TakeWithLimit`: `if limit <= 0 { return Taken{Allowed: true}, nil }` | none |
| 8 | `Retry-After` is the key's own window end, rounded up, at least 1 second | TRUE | `Taken.RetryAfter = max(0, WindowEnd - now)`; `ActorLimit` and `oauthAllow`: `max(1, ceil(seconds))` | none |
| 9 | The window ends `window_seconds` later and is not stretched by use | TRUE | `TakeRateLimit`: `now + make_interval(secs => window_seconds)`; the three `CASE` expressions keep `window_end` while it is live | none |
| 10 | `AllowOnce` reads a marker, takes, then writes the marker; a retry can charge twice and never lets a row through uncounted | TRUE | `AllowOnce` in `backend/internal/ratelimit/ratelimit.go` and its comment | none |
| 11 | `resetLoginLimit` clears the key after a correct password; a failure is logged and does not fail the sign-in | TRUE | `respond.go` `resetLoginLimit` | none |
| 12 | `unconfiguredRateStore` refuses | TRUE | Every method returns `errRateStoreMissing` | none |
| 13 | `cmd/server` always passes the store | TRUE | `backend/cmd/server/main.go` line 508: `server.WithRateLimitStore(rateLimitStore)` | none |
| 14 | A sweep deletes expired rows in batches | TRUE | `ratelimitstore.Store.DeleteExpired` loops `DeleteExpiredRateLimits` by `SweepBatch`; `main.go` runs it every 5 minutes | none |
| 15 | Buckets `actor:user:<id>:session` and `actor:user:<id>:machine` | TRUE | `actorBucket` plus the limiter name `actor` (`server.go` line 680); both strings asserted by `TestActorLimit_TwoBucketsPerAccount` | none |
| 16 | Reads do not count; pending sessions do not count | TRUE | `ActorLimit`: skips `isRead`, `!a.MFAPassed` and `a.MustChangePassword` | none |
| 17 | The client address is the connecting address, or the forwarded one when the connecting address is in `TRUSTED_PROXIES` | TRUE | `clientFor` in `backend/internal/middleware/ratelimit.go` | none |
| 18 | The reputation lookup budget is in memory, a courtesy cap on outbound lookups | TRUE | Comment on `Budget` in `backend/internal/reputation/budget.go`. It also holds per-minute and per-hour caps, which the note's "daily" leaves out (gap) | none |
| 19 | The tarpit never refuses, and its queue lives in the process | TRUE | `Limiter.Tarpit` returns nothing; `slots` is a map on the `Limiter` | none |
| 20 | "A refused request also counts" (Consequences) | TRUE | `count = c.count + 1` runs whether or not the limit is passed | none |
| 21 | "Do not let a limit fail open when its count cannot be read." (Do not fix, second bullet) | IMPRECISE | The Decision now records the tarpit exception; this bullet still states the rule with no exception. First-round fix 1 asked for the exception to be carried here | Required fix 2 |
| 22 | A caller with no response to write logs the fault and refuses | TRUE | `allowQuietly` | none |
| 23 | The per-account middleware answers `500 internal_error` | TRUE | `ActorLimit` | none |
| 24 | Alternative 3: no per-address limit on `GET /auth/oidc/login`; DESIGN bounds the pre-login rows instead | TRUE | DESIGN, "Rate limits and client addresses (C-05)", "New limits" | none |
| 25 | Alternative 4: no per-key or per-connection budget | TRUE | DESIGN, same section, "Per person" | none |
| 26 | `TestConcurrentAttemptsCannotBothPassTheLimit`: four limiters, 25 goroutines each, one key, limit 5, exactly 5 allowed | TRUE | `replicas = 4`, `perProc = 25`, `limit = 5`; `require.Equal(t, limit, allowed)` | none |
| 27 | `TestAnExpiredWindowIsReplacedNotAdded` | TRUE | Five takes two minutes apart on a one-minute window: each count is 1, one row | none |
| 28 | `TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`: refuses, and the route answers `500` | TRUE | Three subtests, each `500`; the first also asserts `internal_error` and no `Retry-After` | none |
| 29 | `TestActorLimit_TwoBucketsPerAccount` | TRUE | Two keys and a bearer share one bucket; the session has its own; exactly two keys in the store | none |
| 30 | `TestActorLimit_ReadsAreNeverCounted` | TRUE | GET, HEAD and OPTIONS leave the store empty | none |
| 31 | `TestActorLimit_StoreFailureIs500` | TRUE | `500`, JSON, and the cause not echoed | none |
| 32 | `TestTarpit_SlowsACallerAndNeverQueuesOneForLong`: slows a caller and never refuses it | TRUE | Twelve callers all delayed, none longer than four delays. "Never refuses" follows from the signature, not from an assertion | none |
| 33 | Date: commit 7e940847, 2026-11-11, with the quoted subject | TRUE | `git log -1 7e940847` | none |
| 34 | Question: "the three items above (one on the user row, two in memory)" | TRUE | The three bullets match DESIGN's "Not here" paragraph in number and place | none |

## Number recounts

- Migration "000063": `000063_rate_limit_counters.up.sql` exists and creates the table. Correct.
- "Three limits are kept outside this table", one on the user row and two in memory: three bullets. Correct.
- Two buckets per account. Correct.
- Four limiters, 25 goroutines each, limit 5. Correct.
- Seven tests listed; seven exist and pin what the note says.
- Four alternatives. Correct.

## Gaps a rebuilder would have to guess

- The table's columns and index. The note names migration "000063" and links no data note. `key text PRIMARY KEY`, `window_start` and `window_end timestamptz NOT NULL`, `count integer NOT NULL CHECK (count >= 0)`, an index on `window_end`.
- The list of limiters, keys and budgets (DESIGN's table; fourteen `ratelimit.New` calls in `backend/internal/server`). The ADR should link the chapter that holds it.
- `RefundRateLimit` and `GetRateLimitCount` are not mentioned.
- The sweep runs every 5 minutes in batches of 5,000 (DESIGN, "Bounded").
- "Code that enforces it", first bullet: the three citations are `AllowOnce`, `Take`, `AllowOnce`. `TakeWithLimit` and `Allow` are named and not cited; one citation is a duplicate.
- A blank line is missing between the fail-closed paragraph and the two-buckets paragraph in the Decision, so they render as one.

## Required fixes

1. Decision, first of the three bullets. Old: `The MFA failed-attempt count is not in this table. It is on the user row, with its own escalating lock.` cited to `Service.RecordMFAFailure`. New: `The MFA failed-attempt count is not in this table. It is on the user row (`mfa_failed_attempts`, `mfa_locked_until`): after 5 wrong codes the account is locked for 15 minutes, the lock is not moved by further attempts, and it clears on its own.` Cite `Service.ClaimMFAAttempt` in `backend/internal/domain/user/service.go` and the `ClaimMFAAttempt` statement in `backend/queries/users.sql`. Add below it: `> [!question] DESIGN's "Rate limits (#621)" section calls this "its own escalating lock". The code locks for a fixed 15 minutes (`MFALockDuration`) and nothing lengthens it. Which is meant?`
2. Do not fix, second bullet. Old: `Do not let a limit fail open when its count cannot be read.` New: `Do not let a limit fail open when its count cannot be read. The sign-in tarpit's skipped delay is the one recorded exception; do not add another.`

## Open questions in the note

The one question (whether the outbound reputation budget is a rate limit) is real and now counts its items correctly. A second question is needed (required fix 1).

## Not checked

- No Go test was run (shared database); the seven test bodies were read.
- `Limiter.Tarpit` below its first 30 lines.
- The reputation budget's use by callers.
