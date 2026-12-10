---
title: "Review: pkg-ratelimit"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-ratelimit

Accuracy review of [[pkg-ratelimit]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**FAIL.**

The counter, the limiter methods and the tarpit are described correctly. One statement about the tests is wrong: the note says the tarpit test needs no database, and all three tarpit tests open one. Two more statements are imprecise. Three defects in 17 sampled claims is over the 10% line, so the note goes back, but each fix is one sentence.

Counts: 17 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `backend/internal/ratelimit/ratelimit.go`, `tarpit.go`, `ratelimit_test.go`, `tarpit_test.go`, `backend/internal/server/server.go`, `connections.go`, `respond.go`, `backend/internal/middleware/actorlimit.go`, `backend/cmd/server/main.go`, `docs/DESIGN.md` section "Rate limits (#621)".

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | A `Limiter` counts attempts per key in a `Store`; the store has `Take`, `Refund`, `Spent`, `Reset` | Responsibility, key table | TRUE | `ratelimit.go`, `Store` has exactly these four methods | none |
| 2 | A limit of zero or less disables the limiter | key table, `New` | TRUE | `TakeWithLimit`, `AllowOnce`, `Refund`, `Exceeded`, `Reset` and `Tarpit` all return early on `limit <= 0`. The comment on `New` says only "zero"; the code says zero or less | none |
| 3 | `Take` reports allowed, the window and the time until the window ends | key table | TRUE | `Taken{Allowed, Window, RetryAfter}` built in `TakeWithLimit` | none |
| 4 | `TakeWithLimit` takes the limit from the caller | key table | TRUE | signature `TakeWithLimit(ctx, key, limit)`; comment names guest uploads per hour | none |
| 5 | `AllowOnce` charges a queued send once per row id | key table | TRUE | marker key `once:<id>:<key>`, read with `Spent`, written with `store.Take` after an allowed count | none |
| 6 | `onceMarkerWindow` is 24 hours | key table | TRUE | `const onceMarkerWindow = 24 * time.Hour` | none |
| 7 | A store error is returned, wrapped as "counting an attempt", and never read as an allow | Behaviour | TRUE | `fmt.Errorf("counting an attempt: %w", err)` and `Taken{}` (Allowed false) | none |
| 8 | `RetryAfter` is `max(0, window end - now)` | Behaviour | TRUE | `RetryAfter: max(0, c.WindowEnd.Sub(now))` | none |
| 9 | `Tarpit` waits at most one delay for a turn, holds it one delay, and a caller that cannot get a turn goes ahead | Behaviour | TRUE | `tarpit.go`: `wait` timer of `delay`, then `hold` timer of `delay`; `case <-wait.C: return` | none |
| 10 | A slot is removed when its last waiter leaves | Behaviour | TRUE | deferred `slot.waiting--; if 0 delete(l.slots, key)` | none |
| 11 | Two limiters with different names use different store keys | Behaviour | TRUE | `storeKey` is `name + ":" + key`. Note for the rebuilder: the tarpit slots are keyed by the bare key, not the store key | none |
| 12 | `internal/server` calls `Take`, `TakeWithLimit`, `Refund`, `Exceeded`, `Reset`, `AllowOnce` and `Tarpit` | Who calls it | IMPRECISE | the server also calls `Allow` (`respond.go` line 478 and `handler_password_reset.go` line 90); `Allow` is missing from the list | add `Allow` |
| 13 | `ratelimitstore.New(q)` is wired in `cmd/server/main.go` | Responsibility | TRUE | `main.go` line 266 | none |
| 14 | The tarpit test: twelve callers, each slowed by at least 90% of a delay, longest wait under four delays | Tests | TRUE | `tarpit_test.go`: `parallel = 12`, `took >= delay*9/10`, `require.Less(longest, 4*delay)` | none |
| 15 | "This test does not need a database." | Tests, first bullet | WRONG | every tarpit test calls `newLimiter`, which calls `newStore`, which calls `testutil.NewDB` and so skips when `TEST_DATABASE_URL` is unset (`ratelimit_test.go`, `newStore`). No test in the package runs without Postgres | see fix 1 |
| 16 | Migration 000063 is the counters table | frontmatter | TRUE | `000063_rate_limit_counters.up.sql` exists | none |
| 17 | "DESIGN.md and the `Tarpit` doc comment describe a wait of at most twice the delay" | Open questions | IMPRECISE | the doc comment does. `docs/DESIGN.md` has no sentence that bounds the tarpit wait: a search for "twice" near tarpit, throttle or delay finds nothing, and the three places it names the tarpit (sections "Local Auth (Default)", "Rate limits (#621)" and "Fresh proof for actions that make credentials (C-02)") give no bound | see fix 2 |

## Gaps a rebuilder would have to guess

- The tarpit slot map is keyed by the caller's key alone, while the counts are keyed by `name:key`. The note does not say so.
- `SetClock` (the test clock) is not listed. A rebuilder writing the tests needs it.
- `AllowOnce` detail: when the marker cannot be written the call is an error and the retry counts again. The note says only "once per row id".

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

Every sampled citation supports its sentence. The sentence about `cmd/server/main.go` carries a path and a call in inline code, not a citation; it is true.

## Open questions in the note

The one open question is real in its second half (the test bound is four delays, the comment says two). Its first half names DESIGN.md wrongly (claim 17).

## Required fixes

1. Tests, first bullet (claim 15).

Old:

````text
The bound in the test is four delays; the `Tarpit` doc comment says two. This test does not need a database.
````

New:

````text
The bound in the test is four delays; the `Tarpit` doc comment says two. Like every test in this package it builds its limiter on `testutil.NewDB`, so it needs Postgres and skips when `TEST_DATABASE_URL` is unset.
````

2. Open questions (claim 17).

Old:

````text
> [!question] DESIGN.md and the `Tarpit` doc comment describe a wait of at most twice the delay.
````

New:

````text
> [!question] The `Tarpit` doc comment describes a wait of at most twice the delay. DESIGN.md gives no bound.
````

3. Who calls it (claim 12).

Old:

````text
and calls `Take`, `TakeWithLimit`, `Refund`, `Exceeded`, `Reset`, `AllowOnce` and `Tarpit` from the handlers
````

New:

````text
and calls `Allow`, `Take`, `TakeWithLimit`, `Refund`, `Exceeded`, `Reset`, `AllowOnce` and `Tarpit` from the handlers
````

## What could not be checked

The database-backed tests were not run. The store implementation (`ratelimitstore`) was not read; it belongs to another note.
