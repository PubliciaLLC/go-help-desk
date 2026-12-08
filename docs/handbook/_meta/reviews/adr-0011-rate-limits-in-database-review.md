---
title: "Review: adr-0011-rate-limits-in-database"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0011-rate-limits-in-database

Accuracy review of [[adr-0011-rate-limits-in-database]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (ADR-0006 to ADR-0012 set): every rule, enforcing symbol and test was opened.

## Verdict

**FAIL.** 25 claims checked: 1 wrong, 2 imprecise, 1 unverifiable. The table, the single statement, the per-key window, the two per-account buckets and the seven tests are right. The note states the fail-closed rule as an absolute ("never treated as an allowance") and omits the one exception that both the code and DESIGN.md record. A zero-tolerance note passes with 0 wrong.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit 7e940847, 2026-11-11 (header) | TRUE | `git log -S"rate_limit_counters" -- backend` gives 7e940847 | none |
| 2 | Before: counts in process memory; a restart cleared them; N replicas allowed N times the limit; one shared window (Context) | TRUE | DESIGN.md "Rate limits (#621)", first paragraph and "A window per key"; migration `000063` comment | none |
| 3 | The session and machine split exists so a leaked key cannot stop its owner revoking it (Context) | TRUE | DESIGN.md "Rate limits and client addresses (C-05)", "Per person" | none |
| 4 | "Every rate limit on a client counts in one table, `rate_limit_counters`", and the question's "the three in-memory items above" (Decision; question) | IMPRECISE | DESIGN's "Not here" paragraph lists three things, and the first is not in memory and not in this table: "The MFA failed-attempt count is on the user row with its own escalating lock." That is a limit on a client's guesses that does not count in `rate_limit_counters`. The note lists two in-memory items and then refers to three | See required fix 2 |
| 5 | Each limiter has its own name, part of every key (Decision) | TRUE | `ratelimit.go`: `storeKey` returns `l.name + ":" + key` | none |
| 6 | `TakeRateLimit` is one `INSERT ... ON CONFLICT DO UPDATE ... RETURNING`; no read followed by a write (Decision) | TRUE | `backend/queries/rate_limit.sql` lines 1 to 26 | none |
| 7 | Each key has a fixed window, opened at its first attempt, not stretched, replaced in place when expired (Decision) | TRUE | The three `CASE WHEN c.window_end <= EXCLUDED.window_start` expressions | none |
| 8 | "A counter that cannot be read or written refuses the request, and it is never treated as an allowance" (Decision) | WRONG | `Server.tarpitIfExceeded` (`backend/internal/server/respond.go` lines 492 to 501): when `Exceeded` returns an error it logs "attempt count could not be read; not slowing this attempt" and returns, and the sign-in goes on undelayed. DESIGN.md, "Fails closed": "The sign-in tarpit is the one exception: it only delays, so a count that cannot be read there is logged and the delay skipped, because refusing would keep somebody out of their own account over a database fault, and the wrong guess that follows has to be counted and so refuses anyway." The note cites `tarpitIfExceeded` for the tarpit and still says "never" | See required fix 1 |
| 9 | The per-account middleware answers `500 internal_error` (Decision) | TRUE | `ActorLimit` in `backend/internal/middleware/actorlimit.go` | none |
| 10 | "The OAuth endpoints answer `500 server_error`", cited to `allowOrRefuse` and `allowQuietly` (Decision) | IMPRECISE | The fact is true, but neither cited function does it. It is `oauthAllow` in `backend/internal/server/connections.go` (lines 200 to 215), which also answers `429 temporarily_unavailable` in the OAuth error shape | Cite `oauthAllow` |
| 11 | A caller with no response to write logs the fault and refuses (Decision) | TRUE | `allowQuietly` | none |
| 12 | Buckets `actor:user:<id>:session` and `actor:user:<id>:machine`; reads and pending sessions do not count (Decision) | TRUE | `actorBucket`; limiter name "actor" (`server.go` line 680); `ActorLimit` skips `!a.MFAPassed`, `a.MustChangePassword` and GET, HEAD, OPTIONS | none |
| 13 | The client address is the connecting address, or the forwarded one when the connecting address is in `TRUSTED_PROXIES` (Decision) | TRUE | `clientFor` in `backend/internal/middleware/ratelimit.go`; `Config.TrustedProxies` | none |
| 14 | The tarpit delays and never refuses; its queue lives in the process (Decision) | TRUE | `Limiter.Tarpit` returns nothing; DESIGN "Not here" | none |
| 15 | The reputation lookup budget stays in memory, a courtesy cap (Decision) | TRUE | `backend/internal/reputation/budget.go`, comment on `Budget` | none |
| 16 | A server built without the store refuses through any limiter that is on; `cmd/server` always passes the store (Consequences) | TRUE | `unconfiguredRateStore` returns `errRateStoreMissing` from every method; `cmd/server/main.go` line 508 | none |
| 17 | "Each attempt is one database write, including refused ones. DESIGN accepts the cost." (Consequences) | UNVERIFIABLE | Neither cited DESIGN section says the cost is accepted. DESIGN says a key over its budget keeps counting. No citation is attached to the sentence | Remove "DESIGN accepts the cost", or cite where it is said |
| 18 | About one row per key used in the last window; a sweep deletes expired rows in batches (Consequences) | TRUE | DESIGN "Bounded": every five minutes, batches of 5,000 | none |
| 19 | Alternatives 1 to 3 are in DESIGN (Alternatives) | TRUE | In-memory and shared window: "Rate limits (#621)". No limit on `GET /auth/oidc/login`: C-05, "New limits" | none |
| 20 | Alternative 4: per-key or per-connection budgets "Rejected in DESIGN" | TRUE | DESIGN C-05: "there is no per-key or per-connection bucket". DESIGN states the choice, not a rejected proposal; "rejected" is a fair reading | none |
| 21 | `TestConcurrentAttemptsCannotBothPassTheLimit` | TRUE | Four limiters over one database, 25 goroutines each, limit 5; exactly 5 allowed | none |
| 22 | `TestAnExpiredWindowIsReplacedNotAdded` | TRUE | Five attempts two minutes apart on a one-minute window; each count is 1; one row | none |
| 23 | `TestRateLimits_FailClosedWhenTheCounterCannotBeUsed` | TRUE | Three subtests answer 500: `reporter_email` (with `internal_error` and no `Retry-After`), guest submission, a wrong password | none |
| 24 | `TestActorLimit_TwoBucketsPerAccount`, `TestActorLimit_ReadsAreNeverCounted`, `TestActorLimit_StoreFailureIs500` | TRUE | Two keys and one OAuth actor share the machine bucket; the session has its own; exactly the two keys named exist; reads never touch the store; a store error is 500 and the cause is not echoed | none |
| 25 | `TestTarpit_SlowsACallerAndNeverQueuesOneForLong`: "the tarpit slows a caller and never refuses it" | TRUE | Twelve parallel callers are all delayed. "Never refuses" is true by the function's signature; the test does not assert it | none |

## Alternatives, reversal, date and decider

- Four alternatives, all traceable to DESIGN. Item 4 is DESIGN's stated choice, read as a rejection.
- "What would reverse it" is accurate.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- The table: `key text PRIMARY KEY`, `window_start`, `window_end timestamptz NOT NULL`, `count integer NOT NULL CHECK (count >= 0)`, an index on `window_end`, and logged, not `UNLOGGED`. A link to the data note would do.
- `now` is passed in by the Go side, not read by the database (DESIGN, "The clock is the server's"). The note does not say whose clock.
- `Limiter.AllowOnce` is a read of a marker, then a take, then a marker write. It is the one place that is not a single statement, and it can charge twice but never lets a row through uncounted (DESIGN, "Once per queued row"). The note names `AllowOnce` and does not say this.
- `RefundRateLimit`, `ResetRateLimit` (after a successful sign-in) and `GetRateLimitCount` are not mentioned.
- A limit of zero or less turns a limiter off: `TakeWithLimit` returns allowed without touching the store.
- `Retry-After` is the refused key's own `window_end - now`, rounded up, at least 1.
- The list of limiters, keys and budgets (DESIGN's table) is not in the note. It belongs in the rate-limit chapter, and the ADR should link it.
- The OAuth limiters also answer `429 temporarily_unavailable`, not `rate_limited`.

## Diagram check

No diagram.

## Required fixes

1. Decision, fourth paragraph. Old: `A counter that cannot be read or written refuses the request, and it is never treated as an allowance.` New: `A counter that cannot be read or written refuses the request. There is one exception: the sign-in tarpit only delays, so when its count cannot be read the fault is logged and the delay is skipped. The wrong guess that follows still has to be counted, and that refuses.` Cite `backend/internal/server/respond.go#Server.tarpitIfExceeded` and DESIGN "Rate limits (#621)". Carry the exception into the title's reading under "Do not fix" (second bullet).
2. Decision, "Two things stay in memory", and the question. Add a third item before them: `The MFA failed-attempt count is not in this table. It is on the user row, with its own escalating lock.` Change the question's `the three in-memory items above` to `the three items above (one on the user row, two in memory)`.
3. Decision, fourth paragraph. Cite `backend/internal/server/connections.go#oauthAllow` for the OAuth answer.
4. Consequences, second bullet. Remove `DESIGN accepts the cost.` or cite it.

## Open questions in the note

The question (whether the outbound reputation budget is "a rate limit") is real. It miscounts the items it refers to (fix 2).

## Not checked

- `ratelimitstore` implementation beyond its use in the two store tests.
- `Limiter.Tarpit` body (the waiting-queue cap).
- The sweep in `cmd/server/main.go`.
