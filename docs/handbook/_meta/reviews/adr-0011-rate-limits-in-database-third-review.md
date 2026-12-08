---
title: "Review: adr-0011-rate-limits-in-database (third pass)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0011-rate-limits-in-database (third pass)

Third-pass accuracy review of [[adr-0011-rate-limits-in-database]] at the pinned sha, after the note failed [[adr-0011-rate-limits-in-database-review]] and [[adr-0011-rate-limits-in-database-recheck-review]] and was rewritten. Reviewer: Fable. Zero-tolerance note (security). The rewritten MFA bullet, the tarpit exception, the reputation caps and the new question callout were each traced in code and SQL, and the newly cited test body was opened.

## Verdict

**PASS.** 31 claims checked: 0 wrong, 0 imprecise, 0 unverifiable. All three recheck fixes are made and each is true. The new question callout is real.

## Recheck findings

| Recheck item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 4 (wrong): "its own escalating lock" | Yes | Yes | The bullet now says a fixed 15 minutes, and a question callout records that DESIGN and a code comment say "escalating". See claims 1 to 12 and 19 |
| Claim 5 (imprecise): cites the deprecated `RecordMFAFailure` | Yes | Yes | Now cites `Service.ClaimMFAAttempt`, `MFALockDuration`, the statement at `users.sql` line 775 and a store test |
| Claim 21 (imprecise): "Do not fix" had no tarpit exception | Yes | Yes | The bullet now names the tarpit's skipped delay as the one exception |
| Gap: the reputation budget is not only daily | Yes | Yes | See claim 18 |

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | The MFA count is on the user row (`mfa_failed_attempts`, `mfa_locked_until`) | TRUE | `ClaimMFAAttempt` in `backend/queries/users.sql` updates both columns of `users` |
| 2 | Each code entered takes one attempt before the code is checked | TRUE | `handler_auth.go` line 244 and `handler_me.go` line 478 call `ClaimMFAAttempt` first. In `handler_auth.go` the next call is `VerifyMFACode`; the `handler_me.go` path was read for order only (claim, check, then clear) |
| 3 | A correct code clears the count | TRUE | `ClearMFAFailures` after a verified code (`handler_auth.go` line 257, `handler_me.go` line 509) |
| 4 | Five attempts may be checked (`MFAMaxFailedAttempts`) | TRUE | `MFAMaxFailedAttempts = 5`; the service refuses only when `attempts > MFAMaxFailedAttempts` |
| 5 | The fifth sets a lock of a fixed 15 minutes (`MFALockDuration`) | TRUE | `MFALockDuration = 15 * time.Minute`; the statement sets `mfa_locked_until` when `mfa_failed_attempts + 1 >= max_attempts` |
| 6 | Any attempt during the lock, a correct code included, is refused with `429` | TRUE | The count keeps rising past five, so `ErrMFALocked` is returned before the code is looked at; `tooManyAttempts` writes `429` |
| 7 | `Retry-After` is the full 15 minutes | TRUE | `tooManyAttempts(w, user.MFALockDuration)` in both handlers: the constant, not the time left |
| 8 | Attempts during the lock do not move its end | TRUE | `WHEN mfa_locked_until IS NOT NULL THEN mfa_locked_until` |
| 9 | The first attempt after the lock ends starts the count again at one | TRUE | `WHEN mfa_locked_until IS NOT NULL AND mfa_locked_until <= now() THEN 1`, and the lock is set to NULL |
| 10 | The lock length is a constant, not a setting | TRUE | A Go constant passed to the store; no settings key |
| 11 | The statement is at `backend/queries/users.sql` line 775 | TRUE | Line 775 is `-- name: ClaimMFAAttempt :one` |
| 12 | `TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway` pins the fixed end and the restart | TRUE | Five claims set a lock; five more raise the count and leave the deadline within a millisecond; after expiry the count is 1 and the lock is nil |
| 13 | The tarpit only delays; when its count cannot be read the fault is logged and the delay skipped | TRUE | `tarpitIfExceeded`: logs "attempt count could not be read; not slowing this attempt" and returns |
| 14 | The wrong guess that follows must still be counted, and that refuses | TRUE | `allowOrRefuse`: an error from `Take` goes to `handleError` and returns false |
| 15 | The per-account middleware answers `500 internal_error` | TRUE | `ActorLimit` |
| 16 | OAuth endpoints: `500 server_error` on a fault, `429 temporarily_unavailable` when spent | TRUE | `oauthAllow` |
| 17 | A caller with no response to write logs the fault and refuses | TRUE | `allowQuietly` |
| 18 | Reputation budget: daily caps for VirusTotal and MetaDefender, a per-minute cap for VirusTotal, per-hour caps for PolySwarm and CIRCL; in memory; a courtesy cap | TRUE | `dailyLimit` (VirusTotal 500, MetaDefender 4,000), `virusTotalPerMinuteLimit = 4`, `hourlyLimit` (PolySwarm 60, CIRCL 300); the comment on `Budget`: "In memory and per process ... a courtesy cap" |
| 19 | Question callout: DESIGN says "its own escalating lock"; a comment on `Server.loginLimiter` says "a lock of its own with an escalating time"; the code locks for a fixed 15 minutes | TRUE | DESIGN line 3118; `server.go` line 259; nothing lengthens a later lock |
| 20 | Do not fix: the tarpit's skipped delay is the one recorded exception | TRUE | Agrees with claims 13 and 14 |
| 21 | Each attempt is one statement, `INSERT ... ON CONFLICT DO UPDATE ... RETURNING` | TRUE | `TakeRateLimit` in `backend/queries/rate_limit.sql`, line 1 |
| 22 | The time is read by the Go side and passed in | TRUE | `now := l.clock()`; the statement uses `sqlc.arg(now)` only |
| 23 | A limit of zero or less turns the limiter off without touching the store | TRUE | `TakeWithLimit`: `if limit <= 0 { return Taken{Allowed: true}, nil }` |
| 24 | `Retry-After` is the key's own window end, rounded up, at least 1 second | TRUE | `Taken.RetryAfter`; `max(1, int(math.Ceil(...)))` in `tooManyAttempts`, `ActorLimit` and `oauthAllow` |
| 25 | Buckets `actor:user:<id>:session` and `actor:user:<id>:machine` | TRUE | `actorBucket`, with the limiter name `actor` (`server.go` line 680) and `storeKey` |
| 26 | Reads do not count; pending sessions do not count | TRUE | `ActorLimit` passes `isRead`, `!a.MFAPassed` and `a.MustChangePassword` through uncounted |
| 27 | The client address is the connecting address, or the forwarded one when the connecting address is in `TRUSTED_PROXIES` | TRUE | `clientFor` |
| 28 | The tarpit never refuses; its queue lives in the process | TRUE | `Limiter.Tarpit` returns nothing; `slots` is a map on the `Limiter` |
| 29 | `AllowOnce` reads a marker, takes, then writes the marker | TRUE | `AllowOnce` in `ratelimit.go` |
| 30 | Second question callout: DESIGN says "every rate limit counts in the database" and lists three items under "Not here" | TRUE | DESIGN line 3096 ("Every rate limit counts in the database, in one table") and line 3118 |
| 31 | Date 2026-11-11, commit 7e940847, quoted subject; migration "000063" | TRUE | `git log -1 7e940847`; `000063_rate_limit_counters.up.sql` |

## Number recounts

- Five attempts, 15 minutes: match `MFAMaxFailedAttempts` and `MFALockDuration`.
- "Three limits are kept outside this table", one on the user row and two in memory: three bullets, and the split is right.
- Reputation caps: five figures in code (two daily, one per minute, two per hour); the note names five caps and no figures.
- Two per-account buckets; four rejected alternatives; seven tests under "Tests that pin it" plus the MFA store test cited in the Decision. All eight exist.
- `TestConcurrentAttemptsCannotBothPassTheLimit` (4 limiters, 25 goroutines, limit 5) was not recounted in this pass; the recheck counted it and the line did not change.

## Gaps a rebuilder would have to guess

- "Each attempt is one database write" is true of `Take`. `AllowOnce` makes up to three statements and `Refund` is a second write; the note describes `AllowOnce` under "Code that enforces it" and does not mention `Refund`.
- The machine bucket holds every credential with `Machine` set: API keys, OAuth clients and MCP connection tokens. The note says "every API key and OAuth connection".
- The forwarded address is the rightmost `X-Forwarded-For` entry that is not itself a trusted proxy (`clientFor`).

## Diagram check

No diagram in the note.

## Required fixes

None.

## Open questions in the note

Two. Both are real. The first (fixed lock in code, "escalating" in DESIGN and in a comment) is a contradiction between the specification and the code and needs the owner. The second (whether the outbound reputation budget is a rate limit) is a wording question for the owner.

## Not checked

- No Go test was run; the one new test body was read.
- The six other tests under "Tests that pin it" were not reopened; they were read in the recheck and their lines did not change.
- The passkey second-factor path was not traced; the note's MFA bullet is about codes (TOTP).
