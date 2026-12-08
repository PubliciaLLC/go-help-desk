---
title: "Review: data-instance-and-misc (recheck, rate_limit_counters rows)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: data-instance-and-misc (recheck, rate_limit_counters rows)

Recheck of the `rate_limit_counters` material in [[data-instance-and-misc]] at the pinned sha, after [[rate-limits-review]] found two statements there wrong and [[data-instance-and-misc-review]] asked for one wording fix. Reviewer: Fable. Zero-tolerance note (data model). Scope: the `rate_limit_counters` section, rules 6 and 18 to 21, edge cases 14 to 17, the sweep line under Configuration, the rate-limit security note, the tests and the open question about `RefundRateLimit`. The rest of the note was not re-read. The note was not edited.

## Verdict

**PASS WITH FIXES.** All 3 earlier findings are fixed and true in code. New sample: 16 claims checked, 0 wrong, 1 imprecise, 0 unverifiable. The imprecise item is a line citation that is off by one, used twice; the fact it is attached to is right.

## Earlier findings

| Source | Finding | Fixed? | Is the fix true in code? | Evidence |
|---|---|---|---|---|
| [[rate-limits-review]], required fix 11 | "`auth:login:<email>` is one key" | Yes | Yes | The section now gives `auth:login:<sha256 hex of the trimmed, lower-cased email>`. `loginRateKey`: `sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))`, hex encoded; the handler's key is `"login:" + loginRateKey(body.Email)` and the limiter's name is `auth` |
| [[rate-limits-review]], "The data note" | The security note said some keys hold a typed address in clear text | Yes | Yes | The note now says the sign-in key holds the hash and never the address, and that the client-address keys hold the client network address in clear text while the row exists. `handleSignup` charges `"signup:" + authmw.ClientAddr(r)`; no handler puts a typed email into a key. The sweep sentence matches `main` (a 5-minute ticker calling `DeleteExpired`) |
| [[data-instance-and-misc-review]], claim 13 | "ends `window_end` later" | Yes | Yes | Now "opens at its first attempt (`window_start`) and ends at `window_end`". `TakeRateLimit` inserts `window_start = now`, `window_end = now + window_seconds` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The stored key is the limiter's name and the caller's key joined by a colon (section intro) | TRUE | `Limiter.storeKey`: `l.name + ":" + key` | none |
| 2 | The row is replaced when the key is used again after its window ended; the sweep deletes the rest (section intro) | TRUE | `TakeRateLimit`: the three CASE arms on `c.window_end <= EXCLUDED.window_start`; migration comment lines 13 to 14 | none |
| 3 | Four columns: `key text` primary key, `window_start` and `window_end` `timestamptz` not null, `count integer` not null, no defaults (column table) | TRUE | Migration `000063` lines 21 to 26 | none |
| 4 | The database does not check that `window_end` is later than `window_start` (column table) | TRUE | No such constraint in the migration; the first review probed it | none |
| 5 | Index `rate_limit_counters_window_end_idx` on `window_end`, not unique, cited to line 28 | TRUE | Line 28: `CREATE INDEX rate_limit_counters_window_end_idx ON rate_limit_counters (window_end);` | none |
| 6 | The CHECK `count >= 0`, cited to line 26 of the migration (CHECK constraints bullet and rule 6) | IMPRECISE | The constraint is right. It is on line 25 (`count integer NOT NULL CHECK (count >= 0)`); line 26 is the closing `);` of the statement, so the cited line does not say it | Required fix 1 |
| 7 | Five queries: `TakeRateLimit`, `RefundRateLimit`, `GetRateLimitCount`, `ResetRateLimit`, `DeleteExpiredRateLimits` | TRUE | `backend/queries/rate_limit.sql` has exactly these five | none |
| 8 | Store methods `Take`, `Refund`, `Spent`, `Reset`, `DeleteExpired` | TRUE | `ratelimitstore/store.go` | none |
| 9 | One statement adds and returns; two attempts at once each get their own count (rule 18) | TRUE | `INSERT ... ON CONFLICT (key) DO UPDATE ... RETURNING c.count, c.window_start, c.window_end` | none |
| 10 | The sweep deletes only rows whose window has ended at the moment of the delete, cited to line 49 (rule 20) | TRUE | `DeleteExpiredRateLimits` starts at line 49; its outer WHERE repeats `window_end <= now` | none |
| 11 | A limit of zero or less allows every attempt and counts nothing (rule 21) | TRUE | `TakeWithLimit`: `if limit <= 0 { return Taken{Allowed: true}, nil }` | none |
| 12 | The sweep runs every five minutes in batches of 5,000 (configuration) | TRUE | `SweepBatch = 5000`; `time.NewTicker(5 * time.Minute)` in `main` | none |
| 13 | "Some rate-limit keys are chosen by the caller", cited to line 14 of the migration (security note) | TRUE | Lines 14 to 16: "some keys are chosen by whoever is calling" | none |
| 14 | The pinning tests named for this table exist and are about what the note says | TRUE | `TestMigration063_RateLimitCounters`; `TestConcurrentAttemptsCannotBothPassTheLimit`, `TestAnExpiredWindowIsReplacedNotAdded`, `TestSweepDeletesExpiredRowsAndOnlyThose`, `TestSweepDoesNotDeleteAWindowReopenedDuringIt` in `store_test.go`; `TestLimiter_EachKeyHasItsOwnWindow` | none |
| 15 | Open question: no store test pins `RefundRateLimit` | TRUE | `grep -ci refund store_test.go` gives 0 | none |
| 16 | The diagram's `rate_limit_counters` entity and "no foreign key" | TRUE | Four columns as in the migration; the table has no REFERENCES | none |

## Gaps a rebuilder would have to guess

None new in these rows. The limiter names and windows are in [[rate-limits]], which the section links.

## Diagram check

The `rate_limit_counters` entity matches the migration. The other entities were not re-checked.

## Required fixes

1. `rate_limit_counters`, CHECK constraints bullet, and rule 6. Old: the citation to `backend/internal/database/migrations/000063_rate_limit_counters.up.sql:26`. New: the same path with `:25`, in both places.

## Not checked

- No scratch database was built and no database-backed test was run; the constraint and index names were probed in the first review and the migration has not changed.
- Everything outside the rate-limit rows.
