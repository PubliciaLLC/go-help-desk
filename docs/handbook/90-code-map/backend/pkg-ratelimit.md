---
title: "Code map: backend/internal/ratelimit"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/ratelimit/**
design_sections:
  - "Rate limits (#621)"
  - "Rate limits and client addresses (C-05)"
migrations: ["000063"]
openapi_tags: []
aliases: [ratelimit package, limiter code map]
---
# Code map: backend/internal/ratelimit

`backend/internal/ratelimit`

## Responsibility

This package is a fixed-window attempt counter. A `Limiter` permits a number of attempts per window for each key and counts them in a `Store`, so the counts survive a restart and are shared by every replica. It also holds the in-process tarpit that slows an over-budget login down without refusing it. The package decides nothing about which key to use; each caller picks the key, because the right key differs per endpoint (src: backend/internal/ratelimit/ratelimit.go#Limiter).

It does not own the database. The `Store` is an interface, and the implementation is `internal/database/ratelimitstore`, which is wired in `cmd/server` (`cmd/server/main.go`, `ratelimitstore.New(q)`).

## Imports

- Used: the standard library only (`context`, `fmt`, `sync`, `time`).
- Allowed by [[layering-and-dependencies]]: the package is infrastructure and imports nothing internal, so no rule is at stake.
- Forbidden: none beyond the layering rule. The package must not import `internal/database`; the store comes in through the `Store` interface.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Store` | interface | `Take` (count one attempt, opening a window if none is live), `Refund`, `Spent` (count without counting an attempt), `Reset` (src: backend/internal/ratelimit/ratelimit.go#Store). |
| `Count` | type | The attempt's count `N`, and the window's start and end (src: backend/internal/ratelimit/ratelimit.go#Count). |
| `Limiter` | type | A limit, a window, a name that keeps keys apart from other limiters, a clock, and the tarpit's slots (src: backend/internal/ratelimit/ratelimit.go#Limiter). |
| `New` | func | Returns a limiter. A limit of zero or less disables it (src: backend/internal/ratelimit/ratelimit.go#New). |
| `Limiter.Take`, `Limiter.TakeWithLimit` | method | Counts an attempt and reports whether it is allowed, the window it was counted in, and the time until the key's window ends. `TakeWithLimit` takes the limit from the caller, for a limit an administrator can change while the server runs (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit). |
| `Limiter.Allow` | method | `Take`, returning only the allowed flag (src: backend/internal/ratelimit/ratelimit.go#Limiter.Allow). |
| `Limiter.AllowOnce` | method | Charges a queued send once per row id, even when the worker runs the row again (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce). |
| `Limiter.Refund` | method | Gives back one attempt in the window it was counted in (src: backend/internal/ratelimit/ratelimit.go#Limiter.Refund). |
| `Limiter.Exceeded` | method | Asks whether the budget is spent, without counting (src: backend/internal/ratelimit/ratelimit.go#Limiter.Exceeded). |
| `Limiter.Reset` | method | Clears a key after a successful authentication (src: backend/internal/ratelimit/ratelimit.go#Limiter.Reset). |
| `Limiter.Tarpit` | method | Makes an over-budget caller wait for its turn, one at a time per key, and never refuses it (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit). |
| `Taken` | type | The outcome of a `Take`: `Allowed`, `Window`, `RetryAfter` (src: backend/internal/ratelimit/ratelimit.go#Taken). |
| `onceMarkerWindow` | const | 24 hours, how long the charged-row marker is kept (src: backend/internal/ratelimit/ratelimit.go#onceMarkerWindow). |

### Behaviour the code states

- A store error is returned, and it is never read as an allow. `Take` wraps it as "counting an attempt" (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit).
- `RetryAfter` is `max(0, window end - now)`, so it is never negative (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit).
- `Tarpit` lets a caller wait at most one delay for its turn, and then holds the turn for one delay. Its doc comment says nobody waits longer than twice the delay. A caller that cannot get its turn within one delay goes ahead without a turn: it has waited one delay and does not wait a second (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit). The slots are in memory, and a slot is removed when its last waiter leaves (src: backend/internal/ratelimit/tarpit.go#tarpitSlot). The slots are keyed by the caller's key alone, without the limiter's name, while the counts are keyed by name and key (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit).
- `AllowOnce` returns an error when its marker cannot be written, and the retry counts again (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce).
- `SetClock` replaces the limiter's clock; the tests use it to move the window (src: backend/internal/ratelimit/ratelimit.go#Limiter.SetClock).
- The limit is per key and per name. Two limiters with different names use different keys in the same store (src: backend/internal/ratelimit/ratelimit.go#Limiter.storeKey).

## Who calls it

- `internal/server` constructs the limiters (src: backend/internal/server/server.go#New) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) and calls `Allow`, `Take`, `TakeWithLimit`, `Refund`, `Exceeded`, `Reset`, `AllowOnce` and `Tarpit` from the handlers (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/server/handler_password_reset.go#allowOncePerRow).
- `internal/middleware` takes a `*ratelimit.Limiter` in `ActorLimit` (src: backend/internal/middleware/actorlimit.go#ActorLimit).
- `internal/database/ratelimitstore` implements `Store`.

## Tests

- (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsACallerAndNeverQueuesOneForLong): twelve concurrent callers over an over-budget key are each slowed by at least 90% of one delay, and the longest wait is under four delays. The bound in the test is four delays; the `Tarpit` doc comment says two. Like the other two tarpit tests it builds its limiter on `testutil.NewDB` (through `newLimiter` and `newStore`), so it needs Postgres and skips when `TEST_DATABASE_URL` is unset.
- (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsASerialCaller) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_DoesNothingWhenItShouldNot): the serial case and the no-op case.
- (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter) (test: backend/internal/ratelimit/ratelimit_test.go#TestAllowOnce) (test: backend/internal/ratelimit/ratelimit_test.go#TestExceeded_DoesNotCount) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_StoreErrorIsAnErrorAndNotAnAllow): and the other counting tests. All but two open a database with `testutil.NewDB` and skip when `TEST_DATABASE_URL` is unset. `TestLimiter_StoreErrorIsAnErrorAndNotAnAllow` and `TestLimiter_RetryAfterIsNeverNegative` use in-memory stores (`failingStore`, `fixedStore`) and run without Postgres. They were read, not run, for this note.

## Chapters it serves

- [[rate-limits]]: which key each endpoint uses and what each limit is.
- [[attachment-scanning]] and [[guest-access]]: the guest upload and refusal budgets.
- [[local-auth-and-passwords]]: the login and password-reset budgets.
- [[adr-0011-rate-limits-in-database]]: why the counts are in the database.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The database schema for the counts is in [[data-instance-and-misc]] (`rate_limit_counters`) (C1)

## Open questions

> [!question] The `Tarpit` doc comment describes a wait of at most twice the delay. DESIGN.md gives no bound. The `TestTarpit_SlowsACallerAndNeverQueuesOneForLong` bound is four delays. Which one is the promise is not stated in the code. The code's own waits are one delay for a turn and one delay for the hold, so two delays is the bound the code shape gives.
