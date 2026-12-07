---
title: "Review: pkg-ratelimit (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-ratelimit (recheck)

Second-pass accuracy review of [[pkg-ratelimit]] at the pinned commit, after the fixes for the first review ([[pkg-ratelimit-review]]). Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.** The three first-round fixes are applied. One of them carried an error from the first review into the note: the first review said "No test in the package runs without Postgres", the fixer wrote "Like every test in this package", and that is WRONG. Two tests use in-memory stores and pass with `TEST_DATABASE_URL` unset. The same error is stated a second time in the last Tests bullet. One older sentence about the tarpit is IMPRECISE. The tarpit tests themselves do need Postgres, so the original first-round finding stands.

Counts: 28 claims checked, 1 wrong (stated in two places), 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). One run, with `TEST_DATABASE_URL` unset so that no database was touched: `go test -count=1 -v -run 'TestLimiter_StoreErrorIsAnErrorAndNotAnAllow|TestLimiter_RetryAfterIsNeverNegative|TestTarpit_SlowsASerialCaller' ./internal/ratelimit/`. Result: the first two PASS, the third SKIP. Callers found by grep of the method names in `internal/server` and `internal/middleware`.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | "This test does not need a database" (the tarpit test) | yes for the tarpit test; the replacement sentence over-reaches | all three tarpit tests call `newLimiter`, which calls `newStore`, which calls `testutil.NewDB`. See claim 24 for the over-reach |
| 2 | Open question named DESIGN.md wrongly | yes | the callout now says DESIGN.md gives no bound |
| 3 | `Allow` missing from the caller list | yes | grep: the server calls `Allow` (2), `Take` (8), `TakeWithLimit` (1), `Refund` (2), `Exceeded` (1), `Reset` (1), `AllowOnce` (1), `Tarpit` (1) |

The fixer also filled the three first-round gaps (slot keys, `SetClock`, the `AllowOnce` marker). All three are true: claims 17 to 19.

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `Store`: `Take`, `Refund`, `Spent`, `Reset` | TRUE | four methods | none |
| 2 | `Count`: `N`, window start and end | TRUE | struct | none |
| 3 | `Limiter` fields | TRUE | store, name, limit, window, clock, mutex, slots | none |
| 4 | A limit of zero or less disables it | TRUE | every method returns early on `limit <= 0` | none |
| 5 | `Take` reports allowed, the window and the time to its end | TRUE | `Taken` | none |
| 6 | `TakeWithLimit` takes the limit from the caller | TRUE | signature | none |
| 7 | `Allow` is `Take` returning the flag | TRUE | body | none |
| 8 | `AllowOnce` charges once per row id | TRUE | marker key | none |
| 9 | `Refund` gives back one attempt in its window | TRUE | passes the window start to the store | none |
| 10 | `Exceeded` asks without counting | TRUE | `store.Spent`, `n >= l.limit` | none |
| 11 | `Reset` clears a key | TRUE | body | none |
| 12 | `onceMarkerWindow` is 24 hours | TRUE | constant | none |
| 13 | A store error is wrapped as "counting an attempt" and is not an allow | TRUE | `TakeWithLimit` | none |
| 14 | `RetryAfter` is `max(0, window end - now)` | TRUE | body; `TestLimiter_RetryAfterIsNeverNegative` | none |
| 15 | `Tarpit` waits at most one delay for a turn, then holds it one delay | TRUE | two timers of `delay` | none |
| 16 | "A caller that cannot get its turn in time goes ahead without a delay" | IMPRECISE | that caller has already waited one full delay (the `wait` timer) before it returns. What it skips is the turn and the second delay. The note's own Tests bullet says every one of twelve callers is slowed by at least 90% of a delay | see fix 2 |
| 17 | Slots keyed by the bare key; counts keyed by name and key (added text) | TRUE | `l.slots[key]`; `storeKey` is `name + ":" + key` | none |
| 18 | `AllowOnce` returns an error when the marker cannot be written, and the retry counts again (added text) | TRUE | "recording a charge" error; doc comment | none |
| 19 | `SetClock` replaces the clock (added text) | TRUE | body | none |
| 20 | Imports: `context`, `fmt`, `sync`, `time` | TRUE | `go list` | none |
| 21 | `ratelimitstore.New(q)` in `cmd/server/main.go` | TRUE | line 266 | none |
| 22 | `middleware.ActorLimit` takes a `*ratelimit.Limiter` | TRUE | `actorlimit.go` | none |
| 23 | Twelve callers, 90% of a delay, longest under four delays (Tests) | TRUE | `parallel = 12`, `require.Less(t, longest, 4*delay)` | none |
| 24 | "Like every test in this package it builds its limiter on `testutil.NewDB`" (Tests, first bullet, added text) and "These open a database with `testutil.NewDB`" said of a list that includes `TestLimiter_StoreErrorIsAnErrorAndNotAnAllow` (Tests, last bullet) | WRONG | `TestLimiter_StoreErrorIsAnErrorAndNotAnAllow` builds `ratelimit.New(failingStore{boom}, ...)`; `TestLimiter_RetryAfterIsNeverNegative` builds `ratelimit.New(fixedStore{...}, ...)`. Neither calls `newLimiter` or `newStore`. Both passed in the run above with no database. The other eleven tests do call `newLimiter` or `newStore` | see fixes 1 and 3 |
| 25 | The serial and no-op tarpit tests exist | TRUE | `TestTarpit_SlowsASerialCaller`, `TestTarpit_DoesNothingWhenItShouldNot` | none |
| 26 | `allowOrRefuse`, `tarpitIfExceeded`, `allowOncePerRow`, `buildOAuthLimiters` exist where cited | TRUE | `respond.go`, `handler_password_reset.go`, `connections.go` | none |
| 27 | `ratelimitstore` implements `Store` | TRUE | it imports the package; `newStore` passes it to `ratelimit.New` | none |
| 28 | The open question: comment says two delays, test bound is four | TRUE | `Tarpit` doc comment; test | none |

## Gaps

- The package has 13 test functions. The note names seven and says "the other counting tests".

## Diagram check

No diagram in the note.

## Required fixes

1. Tests, first bullet.

   Old text:

   ````text
   Like every test in this package it builds its limiter on `testutil.NewDB` (through `newLimiter` and `newStore`), so it needs Postgres and skips when `TEST_DATABASE_URL` is unset.
   ````

   New text:

   ````text
   Like the other two tarpit tests it builds its limiter on `testutil.NewDB` (through `newLimiter` and `newStore`), so it needs Postgres and skips when `TEST_DATABASE_URL` is unset.
   ````

2. Behaviour, tarpit bullet.

   Old text:

   ````text
   A caller that cannot get its turn in time goes ahead without a delay
   ````

   New text:

   ````text
   A caller that cannot get its turn within one delay goes ahead without a turn: it has waited one delay and does not wait a second
   ````

3. Tests, last bullet.

   Old text:

   ````text
   and the other counting tests. These open a database with `testutil.NewDB` and skip when `TEST_DATABASE_URL` is unset. They were read, not run, for this note.
   ````

   New text:

   ````text
   and the other counting tests. All but two open a database with `testutil.NewDB` and skip when `TEST_DATABASE_URL` is unset. `TestLimiter_StoreErrorIsAnErrorAndNotAnAllow` and `TestLimiter_RetryAfterIsNeverNegative` use in-memory stores (`failingStore`, `fixedStore`) and run without Postgres.
   ````

## Not checked

- The database-backed tests were not run. The store implementation belongs to another note.
