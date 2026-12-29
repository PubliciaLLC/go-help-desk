---
title: "Code map: backend/internal/ratelimit"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type.

## Imports

- Used: the standard library (`context`, `fmt`, `sync`, `time`) and one internal package, `internal/domain/attempt`, which declares the type `Taken` (the outcome of an attempt). The domain names what it reads and the limiter fills it, so the domain does not import this package. (src: backend/internal/ratelimit/ratelimit.go#Taken) (src: backend/internal/domain/attempt/attempt.go#Taken)
- Allowed by [[layering-and-dependencies]]: the package is infrastructure and may import a domain package; it imports nothing else internal.
- Forbidden: none beyond the layering rule. The package must not import `internal/database`; the store comes in through the `Store` interface.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Store` | interface | `Take` (count one attempt atomically, opening a window at now if none is live, keeping a live window's end), `Refund` (give one back in the window that opened at the given start; nothing when that window is over or the count is zero), `Spent` (the count in the live window, without counting), `Reset` (forget the key) (src: backend/internal/ratelimit/ratelimit.go#Store). |
| `Count` | type | The attempt's count `N`, and the window's start and end (src: backend/internal/ratelimit/ratelimit.go#Count). |
| `Limiter` | type | A limit, a window, a name that keeps keys apart from other limiters, a clock, and the tarpit's slots (src: backend/internal/ratelimit/ratelimit.go#Limiter). |
| `New` | func | Returns a limiter. A limit of zero or less disables it: `Allow`, `Take`, `Exceeded`, `Refund`, `Reset` and `AllowOnce` then return at once without a store call. `Refund` reads the constructor's limit, so a limiter whose real limit comes from `TakeWithLimit` is built with a nominal limit of 1 (src: backend/internal/ratelimit/ratelimit.go#New) (src: backend/internal/domain/ticket/cc_service.go#CCBudget). |
| `Limiter.Take`, `Limiter.TakeWithLimit` | method | Counts an attempt and reports whether it is allowed, the window it was counted in, and the time until the key's window ends. `TakeWithLimit` takes the limit from the caller, for a limit an administrator can change while the server runs; a limit of zero or less allows everything without a store call (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit). |
| `Limiter.Allow` | method | `Take`, returning only the allowed flag (src: backend/internal/ratelimit/ratelimit.go#Limiter.Allow). |
| `Limiter.AllowOnce` | method | Charges a queued send once per row id, even when the worker runs the row again. A failure to read the marker ("reading a charge marker") or to write it ("recording a charge") is returned as an error, so the retry counts again (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce). |
| `Limiter.Refund` | method | Gives back one attempt in the window it was counted in (src: backend/internal/ratelimit/ratelimit.go#Limiter.Refund). |
| `Limiter.Exceeded` | method | Asks whether the budget is spent, without counting (src: backend/internal/ratelimit/ratelimit.go#Limiter.Exceeded). |
| `Limiter.Reset` | method | Clears a key after a successful authentication (src: backend/internal/ratelimit/ratelimit.go#Limiter.Reset). |
| `Limiter.Tarpit` | method | Makes a caller wait for its turn, one at a time per key, and never refuses it. It does not read the count: the caller decides the key is over budget first (`Server.tarpitIfExceeded` asks `Exceeded`) (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded). |
| `Taken` | type | An alias of `attempt.Taken` (so a domain package can read the outcome without importing this package; a test pins that the limiter fills the domain's type) (test: backend/internal/domain/attempt/attempt_test.go#TestTaken_IsTheLimitersType). The outcome of a `Take`: `Allowed`, `Count` (the attempt count in the window, this attempt included; zero when the limiter is off), `Reached` (true only for the one attempt whose `Count` equals the limit, so never again in the same window and never when the limiter is off), `Window`, `RetryAfter` (src: backend/internal/ratelimit/ratelimit.go#Taken) (src: backend/internal/domain/attempt/attempt.go#Taken). |
| `Limiter.Window` | method | How long a key's window lasts, as set at construction (src: backend/internal/ratelimit/ratelimit.go#Limiter.Window). |
| `Limiter.SetClock` | method | Replaces the clock under the limiter's mutex; for tests (src: backend/internal/ratelimit/ratelimit.go#Limiter.SetClock). |
| `OnceMarkerWindow` | const | seven days, how long the charged-row marker is kept (src: backend/internal/ratelimit/ratelimit.go#onceMarkerWindow). |

### Behaviour the code states

- A store error is returned, and it is never read as an allow. `Take` wraps it as "counting an attempt" (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit).
- `RetryAfter` is `max(0, window end - now)`, so it is never negative (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit).
- `Tarpit` lets a caller wait at most one delay for its turn, and then holds the turn for one delay. Its doc comment says nobody waits longer than twice the delay. A caller that cannot get its turn within one delay goes ahead without a turn: it has waited one delay and does not wait a second (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit). The slots are in memory, and a slot is removed when its last waiter leaves (src: backend/internal/ratelimit/tarpit.go#tarpitSlot). The slots map belongs to the limiter and is keyed by the caller's key alone (the counts in the store are keyed by name and key), so two limiters never share a slot (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit).
- `AllowOnce` returns an error when its marker cannot be written, and the retry counts again (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce).
- `SetClock` replaces the limiter's clock; the tests use it to move the window (src: backend/internal/ratelimit/ratelimit.go#Limiter.SetClock).
- `Reached` is `Count == limit`, where the limit is the one passed to `TakeWithLimit`. The attempt that takes the count to the limit is the only one that sees it, which lets a caller act once per window (one audit entry, not one per refused guess). The login handler uses it to write a `login_throttled` audit entry, off the response path, for an address that has an account (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn).
- `AllowOnce` skips the charge when a marker for the row exists (`Spent` of the marker key above zero). Otherwise it takes one attempt, and if that is allowed it writes the marker with a 24-hour window, using the store's `Take` directly (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce).
- `Exceeded` is true when the count in the live window is at least the limiter's own limit; it takes no per-call limit (src: backend/internal/ratelimit/ratelimit.go#Limiter.Exceeded).
- The limit is per key and per name. Two limiters with different names use different keys in the same store. The store key is `<name>:<key>`, and the `AllowOnce` charge marker is `<name>:once:<onceID>:<key>` (src: backend/internal/ratelimit/ratelimit.go#Limiter.storeKey) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce).

## Who calls it

- `internal/server` constructs the limiters (src: backend/internal/server/server.go#New) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) and calls `Allow`, `Take`, `TakeWithLimit`, `Refund`, `Exceeded`, `Reset`, `AllowOnce` and `Tarpit` from the handlers (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/server/handler_password_reset.go#allowOncePerRow).
- `internal/middleware` takes a `*ratelimit.Limiter` in `ActorLimit` (src: backend/internal/middleware/actorlimit.go#ActorLimit).
- `internal/domain/ticket` does not import the package. It declares `CCBudget`, the two calls its copy-recipient budgets make (`TakeWithLimit` and `Refund`), and reads the outcome as `attempt.Taken`; `CCDeps` holds four `CCBudget` fields (`Hourly`, `Daily`, `Staff`, `GuestDay`), and the copy writes spend and refund units through `takeCCUnit` and `refundCCUnit`. The server builds the limiters and passes them in (`Server.ccAddLimiter`, `ccTargetLimiter`, `ccStaffLimiter`, `ccGuestLimiter`), so the dependency points inward as `.claude/CLAUDE.md` requires. (src: backend/internal/domain/ticket/cc_service.go#CCBudget) (src: backend/internal/domain/ticket/cc_service.go#CCDeps) (src: backend/internal/domain/ticket/cc_service.go#takeCCUnit) (src: backend/internal/domain/ticket/cc_service.go#refundCCUnit) (src: backend/internal/server/handler_ccs.go#Server.ccDeps)
- The importers of this package outside tests are `internal/server` (`respond.go`, `server.go`, `handler_guest.go`, `handler_password_reset.go`, `connections.go`, `oauth_register.go`), `internal/middleware` (`actorlimit.go`) and `internal/database/ratelimitstore`.
- `internal/database/ratelimitstore` implements `Store`.

## Tests

Every test in `ratelimit_test.go` that uses `newLimiter` or `newStore` opens a database with `testutil.NewDB` and a rolled-back transaction (`testutil.TxQueries`) and skips when no test database is configured (see [[pkg-testutil]]). The tests are in package `ratelimit_test` and import `internal/database/ratelimitstore` and `internal/testutil`; the package itself imports neither. They were read at the pinned sha, and they were not run for this note.

- (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsACallerAndNeverQueuesOneForLong): twelve concurrent callers over an over-budget key (80 ms delay) are each slowed by at least 90% of one delay, and the longest wait is under four delays. The bound in the test is four delays; the `Tarpit` doc comment says two. Needs Postgres.
- (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsASerialCaller): ten serial attempts at a 20 ms delay take at least nine delays.
- (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_DoesNothingWhenItShouldNot): a limiter that is off, a zero delay and a cancelled context each return without sitting out the delay.
- (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_TakeWithLimitAndInjectedClock) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_RetryAfterIsTheTimeLeftInTheKeysWindow) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_EachKeyHasItsOwnWindow) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_CountsAreSharedThroughTheStore) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_NamesKeepLimitersApart): counting, windows, the per-key window, shared counts and name separation.
- (test: backend/internal/ratelimit/ratelimit_test.go#TestExceeded_DoesNotCount) (test: backend/internal/ratelimit/ratelimit_test.go#TestAllowOnce): `Exceeded` counts nothing, and `AllowOnce` charges a row once across retries.
- (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_ReachedMarksTheAttemptThatTakesTheCountToTheLimit): `Count` rises by one per attempt, `Reached` is true only for the attempt that takes the count to the limit (the third of a limit of three), another key starts its own count, a limit of zero never reaches, and `Window()` returns the construction window. Needs Postgres.
- (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_StoreErrorIsAnErrorAndNotAnAllow) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_RetryAfterIsNeverNegative): these two use in-memory stores (`failingStore`, `fixedStore`) and run without Postgres.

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

> [!question] The `Tarpit` doc comment promises a wait of at most twice the delay (one wait for a turn, one hold), and the code's shape gives exactly that. `TestTarpit_SlowsACallerAndNeverQueuesOneForLong` asserts under four delays, a looser bound than the promise, so a regression to three delays would pass the test. DESIGN.md gives no bound.
