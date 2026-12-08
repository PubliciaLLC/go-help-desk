---
title: "Code map: backend/internal/reputation"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/reputation/**
design_sections:
  - "Reputation lookup"
  - "Attachment scanning"
migrations: ["000024"]
openapi_tags: []
aliases: [reputation package, hash lookup code map]
---
# Code map: backend/internal/reputation

`backend/internal/reputation`

## Responsibility

This package asks outside services what they know about a file's SHA-256, and says what it got back. It has four providers (VirusTotal, MetaDefender, PolySwarm and CIRCL), a six-value verdict type, a cache-and-expiry service around one provider, and a per-process budget that keeps the operator's free-tier allowance from being spent by a render loop. It is called only for attachments that the local scanner has already quarantined (the attachment chapters own that rule). It does not store verdicts: the cache is a `Store` interface that `database/reputationstore` implements.

The rule the package exists for is that an absence never reads as safety. Only a completed lookup can say `clean`; `unseen`, `unscanned` and `unavailable` are kept apart, and an `unavailable` answer is never written to the cache (src: backend/internal/reputation/service.go#Service.doLookup).

## Imports

- Used: the standard library and `golang.org/x/sync/singleflight` (src: backend/internal/reputation/service.go#Service.Group). It imports no `internal/` package.
- Allowed by [[layering-and-dependencies]]: infrastructure with no internal imports.
- Forbidden: `internal/database`. The cache comes in as `reputation.Store`, which is declared here so that the database adapter can depend on this package and not the other way round (src: backend/internal/reputation/service.go#Store).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `State` | type | The six verdicts: `unseen`, `unscanned`, `clean`, `detected`, `unavailable`, `known` (src: backend/internal/reputation/reputation.go#State). |
| `Reputation` | type | A verdict: state, engines that flagged it and engines that ran, threat name, feed names, analysis and fetch times (src: backend/internal/reputation/reputation.go#Reputation). |
| `Provider` | interface | `Name`, `Lookup` and `LinkURL` (src: backend/internal/reputation/reputation.go#Provider). |
| `ProviderVirusTotal`, `ProviderMetaDefender`, `ProviderPolySwarm`, `ProviderCIRCL` | const | The provider names, which are also the stored `provider` values and the setting spellings (src: backend/internal/reputation/reputation.go#ProviderVirusTotal). |
| `CanLookup` | func | Whether a provider can be asked: always for CIRCL, and for the three commercial services only with a key (src: backend/internal/reputation/reputation.go#CanLookup). |
| `DisplayName` | func | The name a person reads, or the empty string for an unknown name (src: backend/internal/reputation/reputation.go#DisplayName). |
| `ValidProvider` | func | Whether this build knows the name (src: backend/internal/reputation/reputation.go#ValidProvider). |
| `NeedsKey` | func | Whether a provider needs a key. An unknown name answers true (src: backend/internal/reputation/worst.go#NeedsKey). |
| `ProviderNames` | func | The four names, in the order used for ties (src: backend/internal/reputation/worst.go#ProviderNames). |
| `Worst` | func | The index of the most serious verdict, ties going to the earliest. The severity order is detected (5), unseen (4), unscanned (3), clean (2), known (1); `unavailable` has no rank (src: backend/internal/reputation/worst.go#Worst) (src: backend/internal/reputation/worst.go#severity). |
| `Recheckable` | func | Whether a stored verdict would be re-checked now, without spending budget (src: backend/internal/reputation/worst.go#Recheckable). |
| `HashLink` | func | The VirusTotal report link for a hash. It sends nothing from this server (src: backend/internal/reputation/worst.go#HashLink). |
| `Service` | type | One provider with its store, budget, refresh interval, deadline and singleflight group (src: backend/internal/reputation/service.go#Service). |
| `NewService` | func | Builds a `Service` (src: backend/internal/reputation/service.go#NewService). |
| `Service.GetOrLookup` | method | Returns the cached verdict, or asks the provider when there is none or the stored one is past its interval (src: backend/internal/reputation/service.go#Service.GetOrLookup). |
| `Service.Refresh` | method | A person's re-check. It refuses within `ManualRefreshFloor` (7 days), for a detection or a known file, and when nothing is cached (src: backend/internal/reputation/service.go#Service.Refresh). |
| `Service.doLookup` | method | Spends budget, makes the call under the deadline, refuses a state outside the six, and writes the verdict unless it is `unavailable` (src: backend/internal/reputation/service.go#Service.doLookup). |
| `Budget` | type | Per-provider allowances in memory, daily or hourly, and per minute for VirusTotal (src: backend/internal/reputation/budget.go#Budget). |
| `Budget.Spend` | method | Takes one lookup, or returns `ErrRateLimited` (within the hour or minute) or `ErrQuotaExceeded` (the day) (src: backend/internal/reputation/budget.go#Budget.Spend). |
| `ErrTooSoon`, `ErrDetectionIsFinal`, `ErrNotCached`, `ErrRateLimited`, `ErrQuotaExceeded`, `ErrDeadlinePassed` | var | The refusals a caller can tell apart (src: backend/internal/reputation/service.go#ErrTooSoon) (src: backend/internal/reputation/client.go#ErrRateLimited). |
| `NewVirusTotal`, `NewMetaDefender`, `NewPolySwarm`, `NewCIRCL` | func | The four provider constructors (src: backend/internal/reputation/virustotal.go#NewVirusTotal) (src: backend/internal/reputation/metadefender.go#NewMetaDefender) (src: backend/internal/reputation/polyswarm.go#NewPolySwarm) (src: backend/internal/reputation/circl.go#NewCIRCL). |

### The six states and where each comes from

| State | Provider answer (and where the code returns it) |
|---|---|
| `unseen` | VirusTotal 404 whose body carries its not-found code (any other 404 is `unavailable`) (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup); MetaDefender 404 with code 404003 (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup); PolySwarm no instance (src: backend/internal/reputation/polyswarm.go#PolySwarm.Lookup); CIRCL 404 (src: backend/internal/reputation/circl.go#CIRCL.Lookup). |
| `unscanned` | MetaDefender 404 with code 404011, "scanned as a private file" (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup); PolySwarm's `KNOWN_GOOD` state with no feed name, and any PolySwarm instance with no detections object or a total of zero (src: backend/internal/reputation/polyswarm.go#psVerdict). |
| `clean` | A completed lookup with no engine flagging the file (src: backend/internal/reputation/virustotal.go#vtVerdict) (src: backend/internal/reputation/metadefender.go#mdVerdict). A VirusTotal answer with no `last_analysis_stats`, and a MetaDefender answer with no scan results or a scan under 100%, are `unavailable`, not `clean`. |
| `detected` | At least one engine flagged the file (the same two functions). |
| `known` | A named feed lists the hash. PolySwarm needs at least one feed name (src: backend/internal/reputation/polyswarm.go#psVerdict). CIRCL returns `known` for any record and attributes its feeds (src: backend/internal/reputation/circl.go#CIRCL.Lookup). |
| `unavailable` | Transport failure, rate limit, quota, bad key, unexpected status, or a provider state outside the six. Never cached (src: backend/internal/reputation/service.go#Service.doLookup). |

### Expiry and refresh

- `Service.stale` returns false when `RefreshAfter` is zero or less (automatic re-checking off), when the verdict is final (`detected` or `known`), or when it has no fetch time. Otherwise a verdict is stale once `now - FetchedAt >= RefreshAfter` (src: backend/internal/reputation/service.go#Service.stale).
- A stored verdict that is stale is re-fetched; if the fresh answer is `unavailable`, the stored one is returned instead (src: backend/internal/reputation/service.go#Service.GetOrLookup).
- `Service.lookup` collapses concurrent callers for the same provider and hash through `singleflight.Group`, and runs the call on a context detached from the first caller's cancellation (src: backend/internal/reputation/service.go#Service.lookup).
- `Service.Deadline` bounds only the outbound call. A deadline that has already passed means nobody is asked and nothing is spent (src: backend/internal/reputation/service.go#Service.doLookup).

### Budget ceilings (counted, not copied)

The constants are in `reputation/budget.go`: `virusTotalDailyLimit` (500), `virusTotalPerMinuteLimit` (4), `metaDefenderDailyLimit` (4000), `polySwarmPerHourLimit` (60) and `circlPerHourLimit` (300). The file's comment says which figures are published and which are this project's own. VirusTotal's 500 a day and 4 a minute and PolySwarm's 60 an hour are the providers' published limits. MetaDefender's 4,000 a day and CIRCL's 300 an hour are courtesy caps chosen in this code, because neither provider publishes a figure; the comment warns that a reader must not take them as published limits, in either direction. None of the five is configurable. The budget is per UTC day, UTC hour and UTC minute (src: backend/internal/reputation/budget.go#dailyLimit) (src: backend/internal/reputation/budget.go#hourlyLimit). A provider with neither a daily nor an hourly limit is refused (src: backend/internal/reputation/budget.go#Budget.Spend).

## Who calls it

- `internal/server` builds one `Service` per enabled provider ((src: backend/internal/server/reputation.go#Server.reputationServices), which builds through (src: backend/internal/server/reputation.go#Server.buildReputationServices)) with the server's `Budget` ((src: backend/internal/server/server.go#New), `repBudget: reputation.NewBudget()`). The provider constructors are chosen in (src: backend/internal/server/handler_attachments.go#Server.newReputationProvider).
- `internal/server` calls `Service.GetOrLookup`, `Worst` and `Recheckable` when it renders a verdict (`server/reputation.go`), and `Service.Refresh` for the manual re-check and `HashLink` for the report link (`server/handler_attachments.go`).
- `internal/database/reputationstore` implements `Store`.

## Tests

The package's tests do not need a database; they use fake providers and stores. Those read for this note:

- (test: backend/internal/reputation/deadline_test.go#TestService_APassedDeadlineAsksNobodyAndSpendsNothing): a passed deadline asks nobody, spends nothing and returns `unavailable`.
- (test: backend/internal/reputation/expiry_test.go#TestService_ADetectionNeverExpires): a detection from over a year ago is returned and not re-checked.
- (test: backend/internal/reputation/budget_test.go#TestBudget_ARefusedLookupDoesNotSpendTheDailyAllowance): a refused lookup does not use the daily allowance.
- (test: backend/internal/reputation/budget_circl_test.go#TestBudget_CIRCLIsMeteredEvenThoughNobodyPublishesALimit) (test: backend/internal/reputation/budget_polyswarm_test.go#TestBudget_PolySwarmAllowsSixtyLookupsAnHour): the hourly meters.
- (test: backend/internal/reputation/redirect_test.go#TestProviders_DoNotFollowARedirect): a provider's redirect is not followed.
- (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_States) (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_TheTwo404sDoNotCollapse) (line 188) is the second pin; its body was not read.
- (test: backend/internal/reputation/canlookup_test.go#TestCanLookup) (test: backend/internal/reputation/displayname_test.go#TestDisplayName): the key rule and the names.
- (test: backend/internal/reputation/circl_test.go#TestCIRCL_NeverClaimsAScanHappened) (test: backend/internal/reputation/circl_test.go#TestCIRCL_RefusesAMalformedHashWithoutAsking): CIRCL's `known` is not a scan.

No test in this package was run for this note.

## Chapters it serves

- [[attachment-reputation]]: the rule for showing a verdict, the settings and the re-check control.
- [[attachment-scanning]]: the local scanner, which decides what is quarantined and so looked up.
- [[settings-keys]]: the provider toggles and keys (`attachment_reputation_*_enabled`, and the key settings).
- [[ssrf-and-outbound]]: the providers send requests through `net/http` with their own client; see the note on which outbound calls use `safehttp`.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Tables: `attachment_reputation` in [[data-attachments]] (C1)

## Open questions

> [!question] The provider clients use their own `http.Client` built in (src: backend/internal/reputation/client.go#newClient), and this package does not import `internal/safehttp`. The hosts are fixed constants ((src: backend/internal/reputation/virustotal.go#vtBaseURL) and the other three base URLs), so the address guard is not applied. The code states no rule either way; [[ssrf-and-outbound]] should say which outbound calls use `safehttp`.

> [!question] `Budget.Spend` increments the hourly counter before it checks the per-minute bucket. No provider has both an hourly and a per-minute limit today, so the order is not observable. Recorded in case a provider gains both.
