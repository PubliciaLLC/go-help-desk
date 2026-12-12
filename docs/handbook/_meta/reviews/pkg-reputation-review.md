---
title: "Review: pkg-reputation"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-reputation

Accuracy review of [[pkg-reputation]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (attachments).

## Summary verdict

**FAIL.**

Zero-tolerance note with one wrong claim. The note says the budget file's comment calls the per-minute figure "the operator's own cap". The comment says the opposite: 4 a minute and 500 a day are VirusTotal's published figures. The comment exists to stop exactly this confusion. Three rows of the state table are also incomplete. The service, the expiry rules and the budget arithmetic are right.

Counts: 23 claims checked, 1 wrong, 3 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `service.go`, `budget.go`, `worst.go`, `reputation.go`, `client.go`, `virustotal.go`, `metadefender.go`, `polyswarm.go`, `circl.go` in `backend/internal/reputation`; `backend/internal/server/reputation.go`, `handler_attachments.go`, `server.go`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Six states: `unseen`, `unscanned`, `clean`, `detected`, `unavailable`, `known` | key table | TRUE | six `State` constants | none |
| 2 | `CanLookup`: always for CIRCL, the other three only with a key | key table | TRUE | `!p.needsKey \|\| apiKey != ""`; an unknown name is false | none |
| 3 | `NeedsKey` answers true for an unknown name | key table | TRUE | `if !ok { return true }` | none |
| 4 | `ProviderNames` order | key table | TRUE | virustotal, metadefender, polyswarm, circl | none |
| 5 | `Worst` returns the index of the most serious verdict, ties to the earliest | key table | TRUE | `rank <= bestRank` continues, so a tie keeps the earlier index. It returns -1 when no state has a rank | none |
| 6 | `Refresh` refuses within 7 days, for a detection or a known file, and when nothing is cached | key table | TRUE | order in code: not cached, final state (`ErrDetectionIsFinal`), then the floor (`ErrTooSoon`) | none |
| 7 | `doLookup` spends budget, calls under the deadline, refuses a state outside the six, writes unless `unavailable` | key table | TRUE | as written; the deadline check comes first, so a passed deadline spends nothing | none |
| 8 | `Budget.Spend` returns `ErrRateLimited` (hour or minute) or `ErrQuotaExceeded` (day) | key table | TRUE | three refusals, as described | none |
| 9 | The ceilings: 500 a day and 4 a minute (VirusTotal), 4,000 a day (MetaDefender), 60 an hour (PolySwarm), 300 an hour (CIRCL) | Budget ceilings | TRUE | the five constants in `budget.go` | none |
| 10 | "The file's comment says the VirusTotal daily figure is the provider's, and the MetaDefender, CIRCL and per-minute figures are the operator's own caps" | Budget ceilings | WRONG | the comment: "VirusTotal publishes 4 requests a minute and 500 a day, resetting at 00:00 UTC. That one is theirs." The per-minute figure is VirusTotal's. PolySwarm's 60 an hour is also published. Only MetaDefender's 4,000 and CIRCL's 300 are "OURS", and "ours" is this project's choice in the code, not a figure an operator sets | see fix 1 |
| 11 | A provider with neither a daily nor an hourly limit is refused | Budget ceilings | TRUE | `unknown provider` error before the lock | none |
| 12 | `unseen`: "VirusTotal 404" | state table | IMPRECISE | only a 404 whose body carries VirusTotal's not-found code. Any other 404 is `unavailable` ("unrecognised 404"). The MetaDefender cell in the same row is exact about its code; this one is not | see fix 2 |
| 13 | `unscanned`: MetaDefender code 404011; PolySwarm `KNOWN_GOOD` with no feed | state table | IMPRECISE | both true, and one case is missing: a PolySwarm instance whose `Detections` is nil or whose total is zero or less is also `unscanned` (`psVerdict`) | see fix 3 |
| 14 | `known`: PolySwarm needs at least one feed name; CIRCL returns `known` for any record | state table | TRUE | `inst.State == psStateKnownGood && len(feeds) > 0`; `clVerdict` returns `Known` | none |
| 15 | `unavailable` is never cached | state table, Responsibility | TRUE | `doLookup` returns before `store.Put` | none |
| 16 | `stale` is false when `RefreshAfter <= 0`, the verdict is final, or there is no fetch time | Expiry | TRUE | `Service.stale` | none |
| 17 | A stale verdict whose fresh answer is `unavailable` returns the stored one | Expiry | TRUE | `GetOrLookup`, second case | none |
| 18 | `lookup` collapses callers through singleflight on a context detached from cancellation | Expiry | TRUE | `context.WithoutCancel(ctx)`; key `provider:sha256`. Only when `Group` is set | none |
| 19 | `Budget.Spend` increments the hourly counter before it checks the per-minute bucket | Open questions | TRUE | order in `Spend`: day check, hour check and increment, minute check and increment, day increment | none |
| 20 | `internal/server` calls `Service.Refresh` ... and `Worst`, `Recheckable` and `HashLink` (`server/reputation.go`) | Who calls it | IMPRECISE | `Worst` and `Recheckable` are in `server/reputation.go` (lines 195, 266). `Refresh` and `HashLink` are called from `server/handler_attachments.go` (lines 1208, 1669). `GetOrLookup` is called at `reputation.go` line 133 and is not named | see fix 4 |
| 21 | The server builds one `Service` per enabled provider with the server's `Budget` | Who calls it | TRUE | `buildReputationServices` line 359; `repBudget: reputation.NewBudget()` in `New` | none |
| 22 | The package's tests do not need a database | Tests | TRUE | no `testutil` or `TEST_DATABASE_URL` reference in any test file of the package | none |
| 23 | Migration 000024 is the reputation table | frontmatter | TRUE | `000024_attachment_reputation.up.sql` | none |

## Gaps a rebuilder would have to guess

- The severity order `Worst` uses is not in the note: detected (5), unseen (4), unscanned (3), clean (2), known (1); `unavailable` has no rank. A rebuilder cannot choose the worst verdict without it.
- `clean` needs at least one engine to have run. VirusTotal with no engine verdict and MetaDefender with zero engines or a scan under 100% are `unavailable`, not `clean`. The note says only "a completed lookup".
- PolySwarm's own `clean` and `detected` arms are not cited; the row cites VirusTotal and MetaDefender only.
- The budget is per UTC day, UTC hour and UTC minute, held in memory, reset on restart. The note says "in memory" and no more.
- `HashLink` returns the empty string for an empty hash.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

The citation on the budget sentence points at `dailyLimit` and `hourlyLimit`, which hold the numbers, not at the comment the sentence reports. The comment is above the constants.

## Open questions in the note

Both are real.

## Required fixes

1. Budget ceilings (claim 10).

Old:

````text
The file's comment says the VirusTotal daily figure is the provider's, and the MetaDefender, CIRCL and per-minute figures are the operator's own caps
````

New:

````text
The file's comment says which figures are published and which are this project's own: VirusTotal's 500 a day and 4 a minute and PolySwarm's 60 an hour are the providers' published limits; MetaDefender's 4,000 a day and CIRCL's 300 an hour are courtesy caps chosen in this code, because neither provider publishes a figure. None of the five is a setting
````

2. State table, `unseen` (claim 12).

Old:

````text
VirusTotal 404 (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup);
````

New:

````text
VirusTotal 404 whose body carries its not-found code; any other 404 is `unavailable` (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup);
````

3. State table, `unscanned` (claim 13).

Old:

````text
PolySwarm's `KNOWN_GOOD` state with no feed and no verdict (src: backend/internal/reputation/polyswarm.go#psVerdict).
````

New:

````text
PolySwarm's `KNOWN_GOOD` state with no feed name, and any PolySwarm instance with no detections object or a total of zero (src: backend/internal/reputation/polyswarm.go#psVerdict).
````

4. Who calls it (claim 20).

Old:

````text
- `internal/server` calls `Service.Refresh` for the manual re-check and `Worst`, `Recheckable` and `HashLink` to render the verdict (`server/reputation.go`).
````

New:

````text
- `internal/server` calls `Service.GetOrLookup`, `Worst` and `Recheckable` when it renders a verdict (`server/reputation.go`), and `Service.Refresh` for the manual re-check and `HashLink` for the report link (`server/handler_attachments.go`).
````

## What could not be checked

No test was run. The rule that only quarantined attachments are looked up is the server's and was not traced here. The provider JSON shapes were not compared with the providers' documentation.
