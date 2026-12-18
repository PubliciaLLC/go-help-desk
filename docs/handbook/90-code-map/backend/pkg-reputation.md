---
title: "Code map: backend/internal/reputation"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/reputation/**
  - backend/internal/server/reputation.go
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
| `Store` | interface | The verdict cache: `Get` and `Put` keyed by hash and provider; `Get` returns `ErrNotCached` on a miss (src: backend/internal/reputation/service.go#Store). |
| `ManualRefreshFloor` | const | 7 days, the shortest gap between two staff re-checks of one hash (src: backend/internal/reputation/service.go#ManualRefreshFloor). |
| `Service.Provider` | method | The provider's name, so a caller holding several services can attribute each answer (src: backend/internal/reputation/service.go#Service.Provider). |
| `Service.GetOrLookup` | method | Returns the cached verdict, or asks the provider when there is none or the stored one is past its interval (src: backend/internal/reputation/service.go#Service.GetOrLookup). |
| `Service.Refresh` | method | A person's re-check. It refuses within `ManualRefreshFloor` (7 days), for a detection or a known file, and when nothing is cached (src: backend/internal/reputation/service.go#Service.Refresh). |
| `Service.doLookup` | method | Spends budget, makes the call under the deadline, refuses a state outside the six, and writes the verdict unless it is `unavailable` (src: backend/internal/reputation/service.go#Service.doLookup). |
| `Budget` | type | Per-provider allowances in memory, daily or hourly, and per minute for VirusTotal (src: backend/internal/reputation/budget.go#Budget). |
| `Budget.Spend` | method | Takes one lookup, or returns `ErrRateLimited` (within the hour or minute) or `ErrQuotaExceeded` (the day) (src: backend/internal/reputation/budget.go#Budget.Spend). |
| `Option` | type | A functional option for a provider's constructor, such as `WithBaseURL` (src: backend/internal/reputation/client.go#Option). |
| `NewBudget` | func | Builds the one `Budget` the process shares (src: backend/internal/reputation/budget.go#NewBudget). |
| `VirusTotal`, `MetaDefender`, `PolySwarm`, `CIRCL` | type | The four providers. Each embeds the shared `client` (src: backend/internal/reputation/virustotal.go#VirusTotal) (src: backend/internal/reputation/metadefender.go#MetaDefender) (src: backend/internal/reputation/polyswarm.go#PolySwarm) (src: backend/internal/reputation/circl.go#CIRCL). |
| `Unseen`, `Unscanned`, `Clean`, `Detected`, `Unavailable`, `Known` | const | The Go names of the six states, with the strings in the `State` row (src: backend/internal/reputation/reputation.go#Unseen). |
| `Service.RefreshAfter`, `Service.Deadline`, `Service.Group`, `Service.Now` | field | `RefreshAfter`: the age after which a verdict is re-checked, zero or less meaning never. `Deadline`: bounds the outbound call. `Group`: the `singleflight.Group` that collapses callers. `Now`: the clock (src: backend/internal/reputation/service.go#Service.RefreshAfter) (src: backend/internal/reputation/service.go#Service.Deadline) (src: backend/internal/reputation/service.go#Service.Group) (src: backend/internal/reputation/service.go#Service.Now). |
| `Reputation.KnownFeeds` | field | The feed names that carry the file, set only for `known` (src: backend/internal/reputation/reputation.go#Reputation.KnownFeeds). |
| `ErrTooSoon`, `ErrDetectionIsFinal`, `ErrNotCached`, `ErrRateLimited`, `ErrQuotaExceeded`, `ErrNoAPIKey`, `ErrDeadlinePassed` | var | The refusals a caller can tell apart. `ErrDetectionIsFinal` is returned for a `known` verdict as well as a detection (src: backend/internal/reputation/service.go#ErrTooSoon) (src: backend/internal/reputation/service.go#ErrDetectionIsFinal) (src: backend/internal/reputation/client.go#ErrRateLimited) (src: backend/internal/reputation/client.go#ErrNoAPIKey). |
| `NewVirusTotal`, `NewMetaDefender`, `NewPolySwarm`, `NewCIRCL` | func | The four provider constructors (src: backend/internal/reputation/virustotal.go#NewVirusTotal) (src: backend/internal/reputation/metadefender.go#NewMetaDefender) (src: backend/internal/reputation/polyswarm.go#NewPolySwarm) (src: backend/internal/reputation/circl.go#NewCIRCL). |

### The six states and where each comes from

| State | Provider answer (and where the code returns it) |
|---|---|
| `unseen` | VirusTotal 404 whose body carries its not-found code (any other 404 is `unavailable`) (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup); MetaDefender 404 with code 404003 (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup); PolySwarm no instance (src: backend/internal/reputation/polyswarm.go#PolySwarm.Lookup); CIRCL 404 (src: backend/internal/reputation/circl.go#CIRCL.Lookup). |
| `unscanned` | MetaDefender 404 with code 404011, "scanned as a private file" (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup); PolySwarm's `KNOWN_GOOD` state with no feed name, and any PolySwarm instance with no detections object or a total of zero (src: backend/internal/reputation/polyswarm.go#psVerdict). |
| `clean` | A completed lookup with no engine flagging the file (src: backend/internal/reputation/virustotal.go#vtVerdict) (src: backend/internal/reputation/metadefender.go#mdVerdict) (src: backend/internal/reputation/polyswarm.go#psVerdict). A VirusTotal answer with no `last_analysis_stats`, or whose stats hold no verdict at all (every engine timed out, failed or could not read the type), and a MetaDefender answer with no scan results, a scan under 100% or no engine run (`total_avs` 0), are `unavailable`, not `clean`. |
| `detected` | At least one engine flagged the file (the same three functions). VirusTotal counts `malicious` only; `suspicious` is not a detection. |
| `known` | A named feed lists the hash. PolySwarm needs at least one feed name (src: backend/internal/reputation/polyswarm.go#psVerdict). CIRCL returns `known` for any record that names at least one catalogue, and attributes its feeds; a record naming none is `unavailable` (src: backend/internal/reputation/circl.go#CIRCL.Lookup). |
| `unavailable` | Transport failure, rate limit, quota, bad key, unexpected status, or a provider state outside the six. Never cached (src: backend/internal/reputation/service.go#Service.doLookup). |

### Provider wire contract

The request each provider makes, so that a rebuilder can reproduce it. `<sha256>` is the lower-case SHA-256 of the file.

| Provider | Base URL | Lookup request | Key goes in | Per-hash link page |
|---|---|---|---|---|
| VirusTotal | `https://www.virustotal.com` | `GET /api/v3/files/<sha256>` | the `x-apikey` header | `https://www.virustotal.com/gui/file/<sha256>` |
| MetaDefender | `https://api.metadefender.com` | `GET /v4/hash/<sha256>` | the `apikey` header | `https://metadefender.com/results/hash/<sha256>` |
| PolySwarm | `https://api.polyswarm.network` | `GET /v3/search/hash/sha256?hash=<sha256>&community=default` | the `Authorization` header, as the whole value (no `Bearer ` prefix) | `https://polyswarm.network/scan/results/file/<sha256>` |
| CIRCL | `https://hashlookup.circl.lu` | `GET /lookup/sha256/<sha256>` | no key | none: `HashLink` points at VirusTotal's page |

(src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup) (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup) (src: backend/internal/reputation/polyswarm.go#PolySwarm.Lookup) (src: backend/internal/reputation/circl.go#CIRCL.Lookup) (src: backend/internal/reputation/virustotal.go#VirusTotal.LinkURL) (src: backend/internal/reputation/metadefender.go#MetaDefender.LinkURL) (src: backend/internal/reputation/polyswarm.go#PolySwarm.LinkURL)

Status codes that the provider answers with, and how each is classed:

- VirusTotal: 404 with its not-found code is `unseen`; any other 404 is `unavailable`. A 429 with `TooManyRequestsError` is `unavailable` wrapping `ErrRateLimited`, with `QuotaExceededError` it is `unavailable` wrapping `ErrQuotaExceeded`, and any other 429 code is `unavailable`.
- MetaDefender: 404 with 404003 is `unseen`, with 404011 is `unscanned`, and any other 404 is `unavailable`. A 429 with code 429001 is `unavailable` wrapping `ErrRateLimited`, and with 429000 it wraps `ErrQuotaExceeded`.
- PolySwarm: 204 is "no instance" (`unseen`). Every 429 is `unavailable` wrapping `ErrRateLimited`, on purpose: both meanings of 429 are treated as a rate limit.
- All three commercial providers: 401 or 403 is `unavailable` with "rejected the API key", and the key itself is never put in the error, because the error reaches the server log; any status not listed above is `unavailable` ("unexpected status"). A MetaDefender 429 with any other code is `unavailable`. (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup) (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup) (src: backend/internal/reputation/polyswarm.go#PolySwarm.Lookup)

### CIRCL: what is read and what is not

- `CIRCL` needs no key and sends no credential header (the shared client's `get` is called with an empty header name). Its client timeout is 3 seconds (`clTimeout`), where the other three use 15 seconds, so a CIRCL outage degrades to `unavailable` instead of holding a ticket page open (src: backend/internal/reputation/circl.go#clTimeout) (src: backend/internal/reputation/client.go#newClient).
- `Lookup` refuses a value that is not 64 hexadecimal characters before it asks (`unavailable`), because CIRCL's own validation is looser and answers 404 for a malformed hash. A 400 from CIRCL is `unavailable`, not `unseen`, and so is any status other than 200, 404 or 400 (src: backend/internal/reputation/circl.go#validSHA256) (src: backend/internal/reputation/circl.go#CIRCL.Lookup).
- A 200 is `known` only when the record names at least one catalogue. The feeds are `db`, `source` and the object form of `ProductCode.ProductName`, in that order (the order is the ranking), de-duplicated, empties dropped. A record with no name at all is `unavailable`, because `known` is final and an unattributed one would never be re-checked (src: backend/internal/reputation/circl.go#clFeeds) (src: backend/internal/reputation/circl.go#clVerdict).
- Two fields of the real response are deliberately not decoded: `KnownMalicious` (it means these bytes have appeared in MalShare, and the files carrying it include `jquery-1.12.4.min.js`) and `hashlookup:trust` (a breadth counter: it starts at 50, adds 5 per parent archive, subtracts 20 for `KnownMalicious` and is capped at 100, so EICAR scores 100). Neither may change a verdict. This is a recorded architecture decision (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (src: backend/internal/reputation/circl.go#clRecord).
- `LinkURL` is empty for CIRCL because it has no per-hash web page, and `HashLink` always points at VirusTotal's public report page whatever is enabled (src: backend/internal/reputation/circl.go#CIRCL.LinkURL) (src: backend/internal/reputation/worst.go#HashLink).
- `NewCIRCL` takes only options, no key (src: backend/internal/reputation/circl.go#NewCIRCL).

### The shared HTTP client

- Each provider embeds `client`: one `http.Client` with a 15-second timeout, and `CheckRedirect` returning `http.ErrUseLastResponse`, so a redirect is never followed (a custom key header would travel with it). The 3xx answer itself comes back, and each `Lookup` classes a status it does not list as `unavailable` with the reason "unexpected status" (for example `virustotal: unexpected status 302`); only a 200 body is decoded as a report, and a 3xx body is never read (a 404 or 429 body is read only for the provider's error code, as described above). The comment in `newClient` says the body fails to decode, which is not what the code does (src: backend/internal/reputation/client.go#newClient) (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup).
- The key goes in a header (`x-apikey` for VirusTotal, `apikey` for MetaDefender, `Authorization` for PolySwarm), never the URL, and no error text carries it. Every request carries `Accept: application/json`. At most 1 MiB of body is read (`maxBody`) (src: backend/internal/reputation/client.go#client.get).
- A provider built with an empty key returns `unavailable` wrapping `ErrNoAPIKey` without a request (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup).
- `WithBaseURL` points a provider at another origin for tests; it is not wired to a setting and must not be without going through `internal/safehttp` (src: backend/internal/reputation/client.go#WithBaseURL).

### Expiry and refresh

- `Service.stale` returns false when `RefreshAfter` is zero or less (automatic re-checking off), when the verdict is final (`detected` or `known`), or when it has no fetch time. Otherwise a verdict is stale once `now - FetchedAt >= RefreshAfter` (src: backend/internal/reputation/service.go#Service.stale).
- A stored verdict that is stale is re-fetched; if the fresh answer is `unavailable`, the stored one is returned instead. A store read error other than `ErrNotCached` is returned as `unavailable` ("reading cached verdict") without asking any provider (src: backend/internal/reputation/service.go#Service.GetOrLookup).
- `Service.lookup` collapses concurrent callers for the same provider and hash through `singleflight.Group`, and runs the call on a context detached from the first caller's cancellation (src: backend/internal/reputation/service.go#Service.lookup).
- `Service.Deadline` bounds only the outbound call. A deadline that has already passed means nobody is asked and nothing is spent (src: backend/internal/reputation/service.go#Service.doLookup).

### Budget ceilings (counted, not copied)

The constants are in `reputation/budget.go`: `virusTotalDailyLimit` (500), `virusTotalPerMinuteLimit` (4), `metaDefenderDailyLimit` (4000), `polySwarmPerHourLimit` (60) and `circlPerHourLimit` (300). The file's comment says which figures are published and which are this project's own. VirusTotal's 500 a day and 4 a minute and PolySwarm's 60 an hour are the providers' published limits. MetaDefender's 4,000 a day and CIRCL's 300 an hour are courtesy caps chosen in this code, because neither provider publishes a figure; the comment warns that a reader must not take them as published limits, in either direction. None of the five is configurable. The budget is per UTC day, UTC hour and UTC minute (src: backend/internal/reputation/budget.go#dailyLimit) (src: backend/internal/reputation/budget.go#hourlyLimit). A provider with neither a daily nor an hourly limit is refused (src: backend/internal/reputation/budget.go#Budget.Spend).

## Who calls it

- `internal/server` builds one `Service` per enabled provider ((src: backend/internal/server/reputation.go#Server.reputationServices), which builds through (src: backend/internal/server/reputation.go#Server.buildReputationServices)) with the server's `Budget` ((src: backend/internal/server/server.go#New), `repBudget: reputation.NewBudget()`). The provider constructors are chosen in (src: backend/internal/server/handler_attachments.go#Server.newReputationProvider).
- `internal/server` stamps every request with a shared lookup deadline of 5 seconds (`reputationRequestBudget`) in the `reputationDeadline` middleware and caches the built services for the life of the request, so one page render asking many providers about many attachments is bounded in total. The middleware is installed for every route (src: backend/internal/server/reputation.go#reputationDeadline) (src: backend/internal/server/reputation.go#reputationRequestBudget) (src: backend/internal/server/server.go#Server.buildRouter). The server reads the provider toggles, keys and refresh interval from the settings on each request, builds a `Service` for a provider only when `CanLookup` allows it, and shares one `Budget` and one `singleflight.Group` across every service for the life of the process (`repBudget`, `repGroup`) (src: backend/internal/server/reputation.go#Server.buildReputationServices).
- `cmd/server` wires the store with `server.WithReputationLookup(repStore)`, and a test passes `reputation.WithBaseURL` through the same option (src: backend/internal/server/server.go#WithReputationLookup).
- `internal/server` calls `Service.GetOrLookup`, `Worst` and `Recheckable` when it renders a verdict (`server/reputation.go`), and `Service.Refresh` for the manual re-check and `HashLink` for the report link (`server/handler_attachments.go`).
- `internal/database/reputationstore` implements `Store`.

## Tests

The package's tests do not need a database; they use fake providers and stores. Those read for this note:

- (test: backend/internal/reputation/deadline_test.go#TestService_APassedDeadlineAsksNobodyAndSpendsNothing): a passed deadline asks nobody, spends nothing and returns `unavailable`.
- (test: backend/internal/reputation/expiry_test.go#TestService_ADetectionNeverExpires): a detection from over a year ago is returned and not re-checked.
- (test: backend/internal/reputation/budget_test.go#TestBudget_ARefusedLookupDoesNotSpendTheDailyAllowance): a refused lookup does not use the daily allowance.
- (test: backend/internal/reputation/budget_circl_test.go#TestBudget_CIRCLIsMeteredEvenThoughNobodyPublishesALimit) (test: backend/internal/reputation/budget_polyswarm_test.go#TestBudget_PolySwarmAllowsSixtyLookupsAnHour): the hourly meters.
- (test: backend/internal/reputation/redirect_test.go#TestProviders_DoNotFollowARedirect): a provider's redirect is not followed.
- (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_States) (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_TheTwo404sDoNotCollapse): the MetaDefender state table, and the two 404 codes (404003 `unseen`, 404011 `unscanned`) staying apart.
- (test: backend/internal/reputation/canlookup_test.go#TestCanLookup) (test: backend/internal/reputation/displayname_test.go#TestDisplayName): the key rule and the names.
- (test: backend/internal/reputation/circl_test.go#TestCIRCL_NeverClaimsAScanHappened) (test: backend/internal/reputation/circl_test.go#TestCIRCL_RefusesAMalformedHashWithoutAsking): CIRCL's `known` is not a scan.
- (test: backend/internal/reputation/circl_test.go#TestCIRCL_KnownMaliciousIsNotADetection) (test: backend/internal/reputation/circl_test.go#TestCIRCL_TrustScoreDoesNotChangeTheVerdict): a record carrying `KnownMalicious` is still `known` with no detections, and `hashlookup:trust` of 0, 20, 50 or 100 changes nothing.
- (test: backend/internal/reputation/circl_test.go#TestCIRCL_ARecordWithNoNameBehindItIsNotKnown) (test: backend/internal/reputation/circl_test.go#TestCIRCL_AHungServiceGivesUpQuickly) (test: backend/internal/reputation/circl_test.go#TestCIRCL_FailuresAreUnavailable): a record with no catalogue name is `unavailable`, the 3-second CIRCL timeout, and a 400 or a 5xx is `unavailable`.
- (test: backend/internal/reputation/known_test.go#TestKnown_NeverExpires) (test: backend/internal/reputation/known_feeds_test.go#TestKnown_WithNoFeedIsNotKnown): a `known` verdict is never re-fetched, and a `known` answer with no feed is not `known`.
- (test: backend/internal/reputation/singleflight_cancel_test.go#TestGetOrLookup_OneCallersCancellationDoesNotAbortAnotherLiveCallers) (test: backend/internal/reputation/deadline_put_test.go#TestService_AVerdictInsideTheBudgetIsStillCached): the detached context under `Group.Do`, and the cache write using the caller's context rather than the deadline-bound one.
- (test: backend/internal/reputation/worst_test.go#TestWorst_TheOrdering) (test: backend/internal/reputation/worst_test.go#TestRecheckable): the severity order and the re-check predicate.

No test in this package was run for this note. The edits to `budget_test.go`, `polyswarm_test.go` and `reputation_test.go` since the old pin only reword comments (the retired `attachment_reputation_provider` setting became "the per-provider reputation settings").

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
