---
title: Attachment reputation
type: chapter
area: features
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/reputation/**
  - backend/internal/database/reputationstore/**
  - backend/internal/server/reputation.go
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/server.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/ticket/ticket.go
  - backend/queries/attachment_reputation.sql
  - frontend/src/pages/admin/settings/sections/ReputationSection.tsx
  - frontend/src/components/ticket/AttachmentList.tsx
  - frontend/src/components/ticket/AttachmentReputation.tsx
design_sections:
  - Reputation lookup
migrations: ["000024"]
openapi_tags: ["Attachments", "Admin: Settings"]
aliases: [reputation lookup, VirusTotal, MetaDefender, PolySwarm, CIRCL, known_good]
---
# Attachment reputation

For a file the local scanner has quarantined, staff can ask outside services what
they know about the file's SHA-256. The service sends only the hash. It never sends
the file. Four providers are supported: VirusTotal, MetaDefender, PolySwarm and CIRCL.
Each can be turned on separately. Each answer is cached per hash and provider, with
its own expiry. The row shows the worst answer, and the expanded view shows all of
them. The feature is limited by a per-provider budget that is kept in memory.

**Spec:** `DESIGN.md`, section "Reputation lookup". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict. The spec's own
wording for the difference between a lookup and a link is kept below.

## Scope

In: the four providers and how each answer is read, the verdict states, the cache, the
expiry and the manual re-check, the budgets, the request deadline, the worst-of summary,
the settings, the reputation payload on an attachment, and the UI that shows it.

Out: the local scanner ([[attachment-scanning]]). The upload that creates the quarantined
row ([[attachment-upload-and-storage]]). The outbound request rules for every service
([[ssrf-and-outbound]]). The rate limits in the database for the guest and the API
([[rate-limits]]).

## Concepts

- **Lookup**: this server asks a provider about a hash, with the operator's key and
  budget. It is the thing the per-provider toggles govern.
- **Link**: a URL to a provider's page for the hash, rendered in the browser of the
  person who clicks it. It sends nothing from this server. It is not governed by the
  toggles (see [[glossary#Reputation]]).
- **Verdict**: one provider's answer for one hash, with one of six states (Rule 9).
- **Summary**: the one verdict shown inline on the row, which is the worst of the
  provider verdicts (Rule 48).
- **Final verdict**: a `detected` or `known` verdict. It never expires and cannot be
  re-checked by hand.
- **Floor**: the seven-day minimum between two manual re-checks of one hash and one
  provider (`ManualRefreshFloor`).

## Data

| Table | Role here | Data note |
|---|---|---|
| `attachment_reputation` | One row per (`sha256`, `provider`). Written by a completed lookup, and overwritten by the next one. Read on every render and every re-check. The row is kept after the attachments with that hash are gone. | [[data-attachments#attachment_reputation]] |
| `attachments` | Read for `sha256` and `virus_name`. A hash is needed to look a file up. | [[data-attachments#attachments]] |
| `settings` | The enabled flags, the write-only keys and the refresh interval, read on each request. | [[settings-keys]] |

The table's CHECK constraints allow the four providers and the six states. The
application never writes `unavailable` (Rule 12).

## Rules

### Providers and settings

1. The four providers are `virustotal`, `metadefender`, `polyswarm` and `circl` (`reputation.ProviderNames`, in that order). That order breaks ties in the summary. (src: backend/internal/reputation/worst.go#ProviderNames) (src: backend/internal/reputation/reputation.go#providerByName)
2. Three providers need an API key: VirusTotal, MetaDefender and PolySwarm. CIRCL needs none, and its settings have no key. A provider can look anything up only when `CanLookup` holds: a key is present, or the provider needs none. (src: backend/internal/reputation/reputation.go#CanLookup) (src: backend/internal/reputation/worst.go#NeedsKey) (test: backend/internal/reputation/canlookup_test.go#TestCanLookup) (test: backend/internal/server/handler_admin_reputation_config_test.go#TestSettings_CIRCLNeedsNoKey)
3. Each provider has a boolean toggle, `attachment_reputation_<provider>_enabled`, and the three commercial providers each have a write-only key, `attachment_reputation_<provider>_key`. Every provider is off by default. A provider name the build does not know is off. These readers go through `GetBool` and `GetString`, which swallow a read error and read as off or as no key; only the scan address and policy settings have erroring readers (see [[attachment-scanning]]). (src: backend/internal/domain/admin/settings.go#ReputationSettingKeys) (src: backend/internal/domain/admin/service.go#Service.ReputationEnabled) (src: backend/internal/domain/admin/service.go#Service.ReputationKey)
4. A write that enables a commercial provider without a key is refused with 400 `invalid_reputation_config`. The check applies only to a provider the write mentions. (src: backend/internal/server/handler_admin_settings.go#validateReputationConfig) (test: backend/internal/server/handler_admin_reputation_config_test.go#TestSettings_RefusesEnablingAProviderWithNoKey)
5. The key is trimmed and never returned, logged or wrapped into an error. The settings write-policy marks each key `secret`, so the settings read returns only whether one is stored. (src: backend/internal/domain/admin/service.go#Service.ReputationKey) (test: backend/internal/server/handler_admin_reputation_config_test.go#TestSettings_EveryProviderKeyIsWriteOnly) (test: backend/internal/server/reputation_test.go#TestAddReputation_NeverLogsTheAPIKey)
6. All of the reputation settings need a session. No machine credential can write them. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/handler_admin_reputation_config_test.go#TestSettings_TheReputationSettingsNeedASession)
7. `attachment_reputation_refresh` holds `weekly`, `biweekly`, `monthly`, `quarterly` or `never`. The default is `biweekly`, and an unrecognised value reads as `biweekly`. The settings write refuses any other value with 400 `invalid_reputation_refresh`. The intervals are 7, 14, 30 and 90 days, and `never` is 0, which means no automatic re-check. (src: backend/internal/domain/admin/service.go#Service.ReputationRefreshInterval) (src: backend/internal/domain/admin/service.go#Service.ReputationRefresh) (test: backend/internal/server/handler_admin_reputation_refresh_test.go#TestSettings_RefusesAReputationRefreshNobodyRecognises)
8. Four beta-only settings keys, `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`, were added and retired inside 1.3.0, so they never shipped. No Go constant names them and nothing reads them. An administrator's session that names one in a settings write gets 400 `unknown_setting`, because the write handler checks each key against the known set (a machine credential never reaches the handler: an administrator's key gets `403 insufficient_scope` from the settings scope check, since no key the product mints holds `settings:write`, and a staff member's key or an OAuth client gets `403 forbidden` from the role check). Migration 000080 deletes any stored row for them. (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:8) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

### Verdicts

9. A provider answer has one of six states: `unseen` (no record), `unscanned` (the provider holds the hash but has no verdict), `clean` (a completed scan with no detection), `detected` (at least one engine flagged it), `known` (a named catalogue holds the hash), and `unavailable` (no answer). The six are the database CHECK list. (src: backend/internal/reputation/reputation.go#State) (src: backend/internal/reputation/reputation.go#State.known) (test: backend/internal/reputation/known_test.go#TestKnown_IsStoredAndReturned)
10. `clean` and `detected` carry counts. `known`, `unseen`, `unscanned` and `unavailable` carry none, and their count columns are NULL. (src: backend/internal/database/reputationstore/reputationstore.go#hasCounts) (src: backend/internal/server/reputation.go#Server.providerLine) (test: backend/internal/database/attachment_reputation_test.go#TestAttachmentReputation_NoNumbersMeansNullNotZero)
11. `known` is a positive claim with a named feed, and the feed names are carried with it. A `known` verdict with no feed name is not `known`: it becomes `unscanned` (PolySwarm) or `unavailable` (CIRCL). (src: backend/internal/reputation/polyswarm.go#psVerdict) (src: backend/internal/reputation/circl.go#clVerdict) (test: backend/internal/reputation/circl_test.go#TestCIRCL_ARecordWithNoNameBehindItIsNotKnown) (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_KnownIsReadBeforeTheEmptyAssertions)
12. The `unavailable` state is never written to the cache. A failed or refused lookup returns `unavailable` to the caller and the next lookup asks again. (src: backend/internal/reputation/service.go#Service.doLookup) (test: backend/internal/reputation/service_test.go#TestService_UnavailableIsNeverStored) (test: backend/internal/reputation/service_test.go#TestService_AProviderErrorNeverBecomesAVerdict)
13. Any provider answer whose state is not one of the six becomes `unavailable` with an error, and is not stored. (src: backend/internal/reputation/service.go#Service.doLookup) (test: backend/internal/reputation/service_test.go#TestService_AStateTheDatabaseWouldRefuseIsNeitherStoredNorReturned)

### Providers, one by one

14. **VirusTotal** asks `GET https://www.virustotal.com/api/v3/files/<sha256>` with the key in header `x-apikey`. A 200 is read from `last_analysis_stats`. `malicious` is the detection count and the total is all eight stat keys. If no engine returned a verdict (the four of `malicious`, `suspicious`, `undetected` and `harmless` sum to 0), the answer is `unavailable`. Otherwise `malicious > 0` is `detected`, and anything else is `clean`. The threat name is `popular_threat_classification.suggested_threat_label`. (src: backend/internal/reputation/virustotal.go#vtVerdict) (src: backend/internal/reputation/virustotal.go#vtStats.verdicts) (test: backend/internal/reputation/virustotal_test.go#TestVirusTotal_Lookup_CountsEveryEngineThatRan) (test: backend/internal/reputation/virustotal_test.go#TestVirusTotal_Lookup_CleanKeepsItsDenominator)
15. VirusTotal 404 with error code `NotFoundError` is `unseen`. Any other 404 is `unavailable`. A 429 with `TooManyRequestsError` is a rate limit, and one with `QuotaExceededError` is a quota. Other 429s, 401, 403 and other statuses are `unavailable`. (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup) (test: backend/internal/reputation/virustotal_test.go#TestVirusTotal_Lookup_RateLimitAndQuotaAreDistinguishable) (test: backend/internal/reputation/virustotal_test.go#TestVirusTotal_Lookup_States)
16. **MetaDefender** asks `GET https://api.metadefender.com/v4/hash/<sha256>` with the key in header `apikey`. A 200 with no `scan_results`, a `progress_percentage` below 100, or `total_avs` of 0 or less is `unavailable`. Otherwise `total_detected_avs > 0` is `detected` with the threat name of the first engine in sorted order that has a `threat_found`, and anything else is `clean`. `total` is `total_avs`. (src: backend/internal/reputation/metadefender.go#mdVerdict) (src: backend/internal/reputation/metadefender.go#mdThreatName) (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_CleanKeepsItsDenominator)
17. MetaDefender 404 with code `404003` is `unseen`, and with code `404011` is `unscanned` (a private scan with no stored verdict). Any other 404 is `unavailable`. A 429 with `429001` is a rate limit and with `429000` a quota. (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup) (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_TheTwo404sDoNotCollapse) (test: backend/internal/reputation/metadefender_test.go#TestMetaDefender_Lookup_RateLimitAndQuotaAreDistinguishable)
18. **PolySwarm** asks `GET https://api.polyswarm.network/v3/search/hash/sha256?community=default&hash=<sha256>` (the query is built with `url.Values.Encode`, which writes the keys in sorted order) with the raw key as the whole value of the `Authorization` header, with no `Bearer` prefix. A 200 with an empty `result` is `unseen`. A `KNOWN_GOOD` state with at least one `known_good` feed is `known`; a feed's name is the `tool` field of a `known_good` entry, and the feeds are sorted and de-duplicated (an entry with an empty `tool` is dropped). A `KNOWN_GOOD` state with no feed is `unscanned`. A null or zero-total `detections` is `unscanned`. `malicious > 0` is `detected`, and anything else is `clean`. The threat name is the `malware_family` of the `polyunite` metadata entry. Only the first entry of `result` is read. (src: backend/internal/reputation/polyswarm.go#psVerdict) (src: backend/internal/reputation/polyswarm.go#psFeeds) (src: backend/internal/reputation/polyswarm.go#psThreatName) (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_RequestShape) (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_StateMapping) (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_ThreatNameComesFromPolyunite)
19. PolySwarm 204 is `unseen`. A 429, whichever of its two meanings applies, is a rate limit. A 401 or 403 is `unavailable`, and the message carries the status but not the key. (src: backend/internal/reputation/polyswarm.go#PolySwarm.Lookup) (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_BothMeaningsOf429AreRateLimited) (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_TheKeyIsNeverInAnError)
20. **CIRCL** asks `GET https://hashlookup.circl.lu/lookup/sha256/<sha256>` with no credential header and a three-second timeout. A hash that is not 64 hexadecimal characters is refused before any request. A 200 is `known`, with feed names from `db`, `source` and the product name (`ProductCode.ProductName`), in that order and de-duplicated. A 200 with no name is `unavailable`. A 404 is `unseen`. A 400 and any other status are `unavailable`. CIRCL never returns `clean`, `detected` or `unscanned`. (src: backend/internal/reputation/circl.go#CIRCL.Lookup) (src: backend/internal/reputation/circl.go#clVerdict) (src: backend/internal/reputation/circl.go#clFeeds) (src: backend/internal/reputation/circl.go#validSHA256) (test: backend/internal/reputation/circl_test.go#TestCIRCL_ARecordIsKnown) (test: backend/internal/reputation/circl_test.go#TestCIRCL_NotOnRecordIsUnseen) (test: backend/internal/reputation/circl_test.go#TestCIRCL_NeverClaimsAScanHappened) (test: backend/internal/reputation/circl_test.go#TestCIRCL_RefusesAMalformedHashWithoutAsking)
21. CIRCL's `KnownMalicious` field is not decoded and never changes a verdict. The `hashlookup:trust` score is not decoded either. The project's CLAUDE.md records the reason, and [[adr-0030-circl-known-malicious-unread]] records the decision. (src: backend/internal/reputation/circl.go#clRecord) (test: backend/internal/reputation/circl_test.go#TestCIRCL_KnownMaliciousIsNotADetection) (test: backend/internal/reputation/circl_test.go#TestCIRCL_TrustScoreDoesNotChangeTheVerdict) (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
22. Every provider client refuses redirects, so a redirect is read as a failed answer and the key is not forwarded. Each response body is read up to one mebibyte. (src: backend/internal/reputation/client.go#newClient) (src: backend/internal/reputation/client.go#maxBody) (test: backend/internal/reputation/redirect_test.go#TestProviders_DoNotFollowARedirect)
23. Every HTTP client has a 15-second timeout, except CIRCL, which has three seconds. The request key travels in a header, never in a query string. (src: backend/internal/reputation/client.go#newClient) (src: backend/internal/reputation/circl.go#NewCIRCL) (src: backend/internal/reputation/client.go#client.get)

### Where lookups happen and what is shown

24. A lookup happens only for an attachment that has a hash and a `virus_name` (a quarantined file). An ordinary file is never looked up. (src: backend/internal/server/reputation.go#Server.addReputation) (test: backend/internal/server/reputation_test.go#TestAddReputation_LooksUpOnlyQuarantinedAttachmentsWithAHash) (test: backend/internal/server/handler_attachments_verdict_test.go#TestListAttachments_AnOrdinaryFileIsNotLookedUp)
25. The list of attachments looks up only for staff and administrators. A requester who lists their ticket spends no lookup. (src: backend/internal/server/handler_attachments.go#Server.handleListAttachments) (test: backend/internal/server/handler_attachments_verdict_test.go#TestListAttachments_ACustomerRenderSpendsNoLookup)
26. Upload never looks up. It sets only the link (Rule 30). (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment)
27. The lookup is lazy: a cached verdict is read on render, and a missing or expired one is fetched then. There is no background job (src: backend/internal/server/reputation.go#Server.addReputation).
28. Each request builds the set of enabled providers once and shares it between attachments (`reputationServices`). The toggles, the refresh interval and the keys are read per request, so a change applies without a restart. A provider that is enabled but cannot run is left out. (src: backend/internal/server/reputation.go#Server.reputationServices) (src: backend/internal/server/reputation.go#Server.buildReputationServices) (test: backend/internal/server/reputation_concurrency_test.go#TestReputationServices_CachedOncePerRequest) (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_AnEnabledProviderWithNoKeyIsNotAsked)
29. With no provider enabled, the row has no reputation block at all, and nothing is said about it (src: backend/internal/server/reputation.go#Server.attachmentReputation). (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_NothingEnabledIsNotAFailure)
30. The VirusTotal link (`https://www.virustotal.com/gui/file/<sha256>`) is set on an attachment when `worthLookingUp` holds: the row is quarantined, or its content contradicts its name. It does not depend on the toggles. It is set on every render and on upload, and it needs no key. (src: backend/internal/server/handler_attachments.go#Server.addReputationURL) (src: backend/internal/server/handler_attachments.go#worthLookingUp) (src: backend/internal/reputation/worst.go#HashLink) (test: backend/internal/server/handler_attachments_reputation_test.go#TestAttachments_CarryAHashLinkWhateverIsEnabled) (test: backend/internal/server/handler_attachments_reputation_test.go#TestAttachments_OrdinaryFilesCarryNoLookupLink)
31. The per-provider link is set by each provider's `LinkURL`. The URLs are `https://www.virustotal.com/gui/file/<sha256>` (VirusTotal), `https://metadefender.com/results/hash/<sha256>` (MetaDefender) and `https://polyswarm.network/scan/results/file/<sha256>` (PolySwarm), each built from the hash the server holds. CIRCL has none, and its line omits the link (src: backend/internal/reputation/circl.go#CIRCL.LinkURL) (test: backend/internal/reputation/circl_test.go#TestCIRCL_HasNoPerHashLink)

### Cache and expiry

32. `GetOrLookup` reads the cached verdict. A verdict that is not stale is returned, and no budget is spent. A missing verdict is fetched. A stale one is fetched again, and if that fetch is `unavailable` the stored verdict is returned with its error. A cache read fault that is not a miss returns `unavailable`. A cache write fault returns the verdict with an error ("caching verdict"); the render path shows that verdict and writes a WARN line. (src: backend/internal/reputation/service.go#Service.GetOrLookup) (test: backend/internal/reputation/service_test.go#TestService_ACacheHitCostsNoLookupAndNoBudget) (test: backend/internal/reputation/expiry_test.go#TestService_AFailedRefetchKeepsTheStoredVerdict)
33. A verdict is stale when the refresh interval is above zero, the state is not final, its fetch time is set, and its age is at least the interval (the boundary is inclusive). (src: backend/internal/reputation/service.go#Service.stale) (test: backend/internal/reputation/expiry_test.go#TestService_TheIntervalBoundaryIsInclusive) (test: backend/internal/reputation/expiry_test.go#TestService_NeverMeansNoAutomaticRefetch)
34. `detected` and `known` never expire automatically. (src: backend/internal/reputation/service.go#final) (test: backend/internal/reputation/expiry_test.go#TestService_ADetectionNeverExpires) (test: backend/internal/reputation/known_test.go#TestKnown_NeverExpires)
35. The fetch time (`fetched_at`) is the database's `clock_timestamp()`, written on every write, including one that changes nothing (src: backend/queries/attachment_reputation.sql:40). The fetch time is what both expiry rules are decided on.
36. The cache key is the pair of hash and provider. One provider's verdict is never served as another's. (test: backend/internal/reputation/service_test.go#TestService_TheCacheIsKeyedOnProviderAsWellAsHash) (test: backend/internal/server/reputation_test.go#TestAddReputation_DoesNotServeOneProvidersVerdictAsAnothers)
37. A completed lookup is written with the caller's context, not the deadline context, so a verdict that arrives within the deadline is still stored. (src: backend/internal/reputation/service.go#Service.doLookup)
38. Concurrent lookups of the same provider and hash are collapsed into one outbound request by a shared `singleflight` group. The key is the provider name and the hash. The shared call is detached from each caller's cancellation. (src: backend/internal/reputation/service.go#Service.lookup) (test: backend/internal/reputation/singleflight_cancel_test.go#TestGetOrLookup_OneCallersCancellationDoesNotAbortAnotherLiveCallers) (test: backend/internal/server/reputation_concurrency_test.go#TestAddReputation_ConcurrentLookupsOfTheSameHashCollapse)

### Budget

39. Each provider has an in-memory budget, kept per process and reset on restart (src: backend/internal/reputation/budget.go#Budget). The ceilings are:

    | Provider | Daily | Per minute | Per hour | Whose figure |
    |---|---|---|---|---|
    | VirusTotal | 500, UTC midnight reset | 4 | none | Published by the provider |
    | MetaDefender | 4000 | none | none | Chosen by this project |
    | PolySwarm | none | none | 60 | Published by the provider |
    | CIRCL | none | none | 300 | Chosen by this project |

    (src: backend/internal/reputation/budget.go#virusTotalDailyLimit) (src: backend/internal/reputation/budget.go#virusTotalPerMinuteLimit) (src: backend/internal/reputation/budget.go#metaDefenderDailyLimit) (src: backend/internal/reputation/budget.go#polySwarmPerHourLimit) (src: backend/internal/reputation/budget.go#circlPerHourLimit) (test: backend/internal/reputation/budget_test.go#TestBudget_DailyCapIsThePerProviderCeiling) (test: backend/internal/reputation/budget_test.go#TestBudget_VirusTotalAllowsFourLookupsAMinute) (test: backend/internal/reputation/budget_polyswarm_test.go#TestBudget_PolySwarmHasNoInventedDailyCeiling) (test: backend/internal/reputation/budget_circl_test.go#TestBudget_CIRCLIsMeteredEvenThoughNobodyPublishesALimit)
40. `Spend` refuses a provider that has neither a daily nor an hourly ceiling, with a plain error that is not a rate limit or a quota. A provider name the build does not know gets no allowance. (src: backend/internal/reputation/budget.go#Budget.Spend) (test: backend/internal/reputation/budget_test.go#TestBudget_AnUnknownProviderGetsNoAllowance)
41. A daily refusal is `ErrQuotaExceeded`, and it clears at 00:00 UTC. An hourly or per-minute refusal is `ErrRateLimited`, and it clears within the hour or the minute. (src: backend/internal/reputation/budget.go#Budget.Spend) (test: backend/internal/reputation/budget_circl_test.go#TestBudget_CIRCLsCapResetsOnTheHour)
42. The budget is checked before the provider is called, and a refused lookup spends nothing. A lookup that is sent and then fails has already spent its unit, and the code does not refund it. No test pins the cost of a failed call. (src: backend/internal/reputation/service.go#Service.doLookup) (test: backend/internal/reputation/budget_test.go#TestBudget_ARefusedLookupDoesNotSpendTheDailyAllowance)
43. Each provider's allowance is separate. An exhausted VirusTotal allowance does not stop CIRCL. (test: backend/internal/reputation/budget_test.go#TestBudget_ProvidersDoNotShareAnAllowance) (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_AnExhaustedBudgetDoesNotStopAnotherProvider)
44. The budget is shared by every service the process builds (`Server.repBudget`), so the counts are process-wide. (src: backend/internal/server/reputation.go#Server.buildReputationServices)

### Request deadline

45. Each HTTP request has a shared deadline five seconds from its start (`reputationRequestBudget`), stamped by middleware on every route. Every lookup in the request stops at that instant. (src: backend/internal/server/reputation.go#reputationRequestBudget) (src: backend/internal/server/reputation.go#reputationDeadline) (test: backend/internal/reputation/deadline_test.go#TestService_ADeadlineCutsALookupInFlight)
46. A lookup that starts after the deadline sends nothing, spends nothing, and returns `unavailable` with `ErrDeadlinePassed`. A cached verdict is still served after the deadline. (src: backend/internal/reputation/service.go#Service.doLookup) (test: backend/internal/reputation/deadline_test.go#TestService_APassedDeadlineAsksNobodyAndSpendsNothing) (test: backend/internal/reputation/deadline_test.go#TestService_APassedDeadlineStillServesTheCache)
47. A list with hung providers finishes within the write timeout of the server. (test: backend/internal/server/handler_attachments_deadline_test.go#TestListAttachments_HungProvidersCannotOutlastTheWriteTimeout)

### Summary

48. The summary is the worst verdict of the providers that answered. The severity order is `detected` (5) above `unseen` (4), `unscanned` (3), `clean` (2) and `known` (1). `unavailable` is not ranked, so it never displaces an answer. A tie goes to the earlier provider in Rule 1. If nothing answered, the summary is `unavailable`. (src: backend/internal/reputation/worst.go#Worst) (src: backend/internal/reputation/worst.go#severity) (test: backend/internal/reputation/worst_test.go#TestWorst_TheOrdering) (test: backend/internal/reputation/worst_test.go#TestWorst_UnseenOutranksClean) (test: backend/internal/reputation/worst_test.go#TestWorst_UnavailableNeverDisplacesAVerdict) (test: backend/internal/reputation/worst_test.go#TestWorst_TiesGoToTheFirst)
49. The summary is a copy of one provider's line, with that provider's display name, `provider_key` (the provider's machine name, never an API key) and fetch time, and never a combined number (src: backend/internal/server/reputation.go#Server.attachmentReputation). (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_ShowsTheWorstVerdictInline)
50. A failed provider does not replace a real answer from another provider. (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_AFailedLookupDoesNotDisplaceARealAnswer)
51. A provider's own `Check again` is armed when `recheckable` holds: the state is not `unavailable`, the verdict is not final, and the fetch is at least seven days old (src: backend/internal/reputation/worst.go#Recheckable). The budget is not consulted for this flag. (test: backend/internal/reputation/worst_test.go#TestRecheckable)

### Manual re-check

52. `POST /api/v1/tickets/{id}/attachments/{attachId}/reputation` re-checks one file because a person asked. It is staff and administrator only, and it refuses a machine credential (src: backend/internal/server/routes.go#Server.ticketRouter). It spends the same budget as the automatic lookup. (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_ACustomerCannotSpendTheAllowance) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_TheBudgetStillApplies)
53. A manual re-check is refused for a verdict that cannot change: `detected` and `known` (`ErrDetectionIsFinal`). A refusal for a verdict fetched inside seven days is `ErrTooSoon`. A file with no stored verdict is refused (`ErrNotCached`), because a re-check is never a first lookup. The floor applies whatever the refresh setting says. (src: backend/internal/reputation/service.go#Service.Refresh) (src: backend/internal/reputation/service.go#ManualRefreshFloor) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_TheWeeklyFloorIsIndependentOfTheSetting) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_AFileWithNoVerdictIsNotAWayToLookOneUp) (test: backend/internal/reputation/expiry_test.go#TestService_RefreshIsRefusedInsideTheWeeklyFloor) (test: backend/internal/reputation/expiry_test.go#TestService_RefreshIsAllowedExactlyOnTheFloor)
54. The handler maps the outcomes of all enabled providers, or of the one named by `?provider=`, as follows. The response is `200` with the attachment when at least one provider refreshed. Otherwise: `409 detection_is_final` when every provider is final (the message differs for `known`); `409 no_verdict` when no provider holds a verdict, or the attachment has no hash; `429 checked_recently` with `Retry-After` and the earliest clearing date when some provider is inside its week; and `503 reputation_unavailable` with `Retry-After: 60` otherwise, and when no provider is enabled. An unknown or disabled `?provider=` is `400 invalid_provider`. (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (src: backend/internal/server/handler_attachments.go#onlyProvider) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_ARefusalSaysWhenItCanBeAskedAgain) (test: backend/internal/server/handler_attachments_recheck_known_test.go#TestRecheckReputation_AKnownVerdictIsNotReChecked) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_ADetectionIsNotReChecked)
55. The re-check's 200 body is the attachment shaped by `ticket.AttachmentFor` for the caller's viewer, as the upload's 201 and the list are, so it carries the list's keys, `quarantined` among them. The caller is staff or an administrator, so it is the staff view (the stored attachment plus `quarantined`, true when `virus_name` is set). The row the page swaps in therefore has the same keys as the row it replaces. (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (src: backend/internal/domain/ticket/requester_view.go#AttachmentFor) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_AnswersWithTheListsShape)
56. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused every route in the Interfaces table with `403 mfa_cleanup_required` before the route's own checks run, including the attachment list, the re-check and the settings routes. None of those routes is on the cleanup allow list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Flows

Lookup for one provider, as `Service.GetOrLookup` and `doLookup` run it.

```mermaid
sequenceDiagram
    participant R as Render or re-check
    participant S as reputation.Service
    participant DB as attachment_reputation
    participant B as Budget
    participant P as Provider
    R->>S: GetOrLookup(sha256)
    S->>DB: Get(sha256, provider)
    alt fresh verdict on file
        DB-->>S: verdict
        S-->>R: verdict, no budget spent
    else missing or stale
        S->>S: deadline passed? then unavailable, no spend
        S->>B: Spend(provider)
        alt budget refused
            S-->>R: unavailable (ErrRateLimited or ErrQuotaExceeded)
        else allowed
            S->>P: Lookup(sha256)
            P-->>S: state, counts, feeds or error
            alt error or unavailable
                S-->>R: unavailable, not stored
            else completed
                S->>DB: Put(verdict)
                S-->>R: verdict
            end
        end
    end
```

Caption: the cache, budget and provider order of `Service.GetOrLookup` and
`Service.doLookup`. A stale verdict that the fresh lookup cannot improve is returned
instead of `unavailable`. (src: backend/internal/reputation/service.go#Service.GetOrLookup) (src: backend/internal/reputation/service.go#Service.doLookup)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/tickets/{id}/attachments` | `listAttachments` | `ticket.attachments.read`. Lookups run for staff only (Rule 25). |
| POST | `/api/v1/tickets/{id}/attachments/{attachId}/reputation` | `recheckAttachmentReputation` | `TicketReputationRecheck`: Staff and Admin. Session only; machine credentials are denied. |
| GET, PATCH | `/api/v1/admin/settings` | `getSettings`, `updateSettings` | Settings resource. The reputation keys need a session. |

The recheck is registered in `Server.ticketRouter` (src: backend/internal/server/routes.go#Server.ticketRouter).
The capability row is `TicketReputationRecheck` (src: backend/internal/domain/capability/table.go#buildTable).

The `reputation` block on an attachment (`AttachmentReputation`, src: backend/internal/domain/ticket/ticket.go#AttachmentReputation) has the keys `state`, `detected`, `total`, `threat_name`, `analysed_at`, `provider`, `provider_key`, `known_feeds`, `fetched_at` and `providers`. Its summary keys repeat one entry of `providers`. Each `providers` entry has `provider` (the display name), `provider_key` (the machine name, used by `?provider=`), `state`, `detected`, `total`, `threat_name`, `known_feeds`, `analysed_at`, `fetched_at`, `link_url`, `recheckable` and `inline` (src: backend/internal/domain/ticket/ticket.go#AttachmentProviderVerdict). The attachment's own `reputation_url` is the VirusTotal link (Rule 30).

`analysed_at` is the provider's own analysis time, not the time of the lookup. VirusTotal gives `last_analysis_date` as Unix seconds (a zero value is absent). MetaDefender gives `scan_results.start_time` as RFC 3339. PolySwarm gives `last_scanned` as RFC 3339, or in the same layout without a zone. CIRCL gives none (src: backend/internal/reputation/virustotal.go#VirusTotal.Lookup) (src: backend/internal/reputation/metadefender.go#MetaDefender.Lookup) (src: backend/internal/reputation/polyswarm.go#psAnalysedAt).

### MCP tools

None. No MCP tool reads or re-checks a reputation (src: backend/internal/domain/capability/tools.go#ToolCaps).

### UI

- `frontend/src/components/ticket/AttachmentList.tsx`: the quarantined row, which includes
  `ReputationLine`.
- `frontend/src/components/ticket/AttachmentReputation.tsx`: the summary, the expanded view with every
  provider, and a `Check again` control per provider (armed by `recheckable`). The control calls `recheckAttachmentReputation` in
  `frontend/src/api/tickets.ts`.
- `frontend/src/pages/admin/settings/sections/ReputationSection.tsx`: the four toggles,
  the three keys and the refresh interval.

![Reputation panel for a quarantined file, with the CIRCL catalogue result and the VirusTotal lookup status](../../assets/screenshots/13-attachment-reputation.png)

*Screen: attachment reputation panel, signed in as Jordan Blake (staff), main seed. Shot 13-attachment-reputation.png, captured at 7ca7e671078d.*

## Configuration

| Key | Default | What it changes here |
|---|---|---|
| [[settings-keys#attachment_reputation_virustotal_enabled]] | off | Asks VirusTotal (Rule 3). |
| [[settings-keys#attachment_reputation_virustotal_key]] | unset (write-only) | The VirusTotal key. |
| [[settings-keys#attachment_reputation_metadefender_enabled]] | off | Asks MetaDefender. |
| [[settings-keys#attachment_reputation_metadefender_key]] | unset (write-only) | The MetaDefender key. |
| [[settings-keys#attachment_reputation_polyswarm_enabled]] | off | Asks PolySwarm. |
| [[settings-keys#attachment_reputation_polyswarm_key]] | unset (write-only) | The PolySwarm key. |
| [[settings-keys#attachment_reputation_circl_enabled]] | off | Asks CIRCL. There is no CIRCL key setting. |
| [[settings-keys#attachment_reputation_refresh]] | `biweekly` | The automatic re-check interval (Rule 7). |

The four keys retired in 1.3.0 (Rule 8) are not settings. Migration 000080 removes their rows.

Constants in code, not settings: the five-second request deadline, the 15-second and
three-second client timeouts, the budgets in Rule 39, and the seven-day floor.

## Events and audit

No event, and no `audit_log` entry, for a lookup or a re-check. The manual re-check is a
person's action with no audit row of its own. Lookup failures are written as log lines:
WARN for a provider that failed, and DEBUG for a rate limit, a quota or a passed deadline
(src: backend/internal/server/reputation.go#Server.addReputation). See [[audit]].

## Security notes

- **A lookup sends the hash.** The hash of a customer's file leaves this server for the
  provider, and that is what the toggles and the keys decide. A link sends nothing from
  this server (src: backend/internal/reputation/worst.go#HashLink). This is the
  reason the link is not gated (spec: DESIGN.md, section "Reputation lookup").
- **CIRCL publishes the query.** Asking CIRCL records the caller's address and
  user agent, and its public service publishes a top-hashes list with filenames. The
  spec and the provider's comment both call this a disclosure for the operator to decide
  (src: backend/internal/reputation/circl.go#CIRCL).
- **Keys.** The keys travel in headers, never in a query string, and no error carries
  them (Rule 5). The PolySwarm key is the whole `Authorization` value.
- **Redirects.** A redirect is not followed, so a provider cannot pass the key to another host (Rule 22).
- **`known` is not "known good".** The feed name is the evidence, and a renderer must
  name it. The spec's examples are a signed-Microsoft-binary feed and an NSRL entry, and
  NSRL catalogues hacking tools (spec: DESIGN.md, section "Reputation lookup").
- **Attacker-influenced text.** `threat_name` and the feed names come from third parties. The UI renders them as React text nodes in `ReputationVerdict`, so React escapes them and no HTML is injected for them. That escaping is React's, not a call this server makes (`ReputationVerdict` in `frontend/src/components/ticket/AttachmentReputation.tsx`).
- **A `detected` verdict is never re-fetched.** Neither the render path nor a person's re-check asks again.

## Tests that pin it

Go, `backend/internal/reputation/` (the package's tests are listed by behaviour):

- `budget_test.go#TestBudget_DailyCapIsThePerProviderCeiling`, `#TestBudget_VirusTotalAllowsFourLookupsAMinute`, `#TestBudget_MetaDefenderHasNoPerMinuteBucket`, `#TestBudget_DailyCounterResetsAtMidnightUTC`: the VirusTotal and MetaDefender ceilings and the reset.
- `budget_polyswarm_test.go#TestBudget_PolySwarmAllowsSixtyLookupsAnHour`, `#TestBudget_PolySwarmHasNoInventedDailyCeiling`: the hourly PolySwarm bucket and no daily figure.
- `budget_circl_test.go#TestBudget_CIRCLIsMeteredEvenThoughNobodyPublishesALimit`, `#TestBudget_CIRCLsCapResetsOnTheHour`: CIRCL's hourly cap.
- `service_test.go#TestService_ACacheMissLooksUpSpendsOnceAndStores`, `#TestService_UnavailableIsNeverStored`, `#TestService_AnExhaustedBudgetDoesNotCallTheProvider`: the cache and budget path.
- `expiry_test.go#TestService_ADetectionNeverExpires`, `#TestService_AVerdictPastTheIntervalIsRefetched`, `#TestService_NeverMeansNoAutomaticRefetch`, `#TestService_RefreshIsRefusedInsideTheWeeklyFloor`, `#TestService_RefreshIsRefusedOnADetection`, `#TestService_RefreshStillObeysTheBudget`: expiry and manual re-check.
- `known_test.go#TestKnown_IsStoredAndReturned`, `#TestKnown_NeverExpires`: `known`.
- `worst_test.go#TestWorst_TheOrdering`, `#TestWorst_UnseenOutranksClean`, `#TestWorst_UnavailableNeverDisplacesAVerdict`, `#TestWorst_NothingAnswered`, `#TestWorst_TiesGoToTheFirst`, `#TestRecheckable`, `#TestHashLink`, `#TestNeedsKey`: the summary and the flags.
- `virustotal_test.go#TestVirusTotal_Lookup_States`, `#TestVirusTotal_Lookup_CountsEveryEngineThatRan`, `#TestVirusTotal_Lookup_RateLimitAndQuotaAreDistinguishable`, `#TestVirusTotal_Lookup_SendsTheDocumentedRequest`: VirusTotal.
- `metadefender_test.go#TestMetaDefender_Lookup_States`, `#TestMetaDefender_Lookup_TheTwo404sDoNotCollapse`, `#TestMetaDefender_Lookup_ErrorNeverCarriesTheKey`: MetaDefender.
- `polyswarm_test.go#TestPolySwarm_StateMapping`, `#TestPolySwarm_KnownCarriesTheFeeds`, `#TestPolySwarm_NullDetectionsIsNotZeroOfZero`, `#TestPolySwarm_ZeroEnginesIsNotClean`, `#TestPolySwarm_NoAPIKeyMakesNoRequest`: PolySwarm.
- `circl_test.go#TestCIRCL_ARecordIsKnown`, `#TestCIRCL_NotOnRecordIsUnseen`, `#TestCIRCL_FailuresAreUnavailable`, `#TestCIRCL_AHungServiceGivesUpQuickly`, `#TestCIRCL_AsksWithNoCredential`, `#TestCIRCL_HasNoPerHashLink`: CIRCL.
- `redirect_test.go#TestProviders_DoNotFollowARedirect`: no redirect is followed.
- `deadline_test.go#TestService_APassedDeadlineAsksNobodyAndSpendsNothing`, `#TestService_ADeadlineCutsALookupInFlight`: the deadline.
- `singleflight_cancel_test.go#TestGetOrLookup_OneCallersCancellationDoesNotAbortAnotherLiveCallers`: shared calls survive one caller's cancellation.

Go, `backend/internal/server/`:

- `reputation_test.go#TestAddReputation_LooksUpOnlyQuarantinedAttachmentsWithAHash`, `#TestAddReputation_NeverLogsTheAPIKey`, `#TestAddReputation_DoesNotRefetchACachedVerdict`: the lazy rules.
- `reputation_multi_test.go#TestAddReputation_AsksEveryEnabledProvider`, `#TestAddReputation_ShowsTheWorstVerdictInline`, `#TestAddReputation_EveryProviderFailingReadsAsUnavailable`, `#TestAddReputation_ListsProvidersInCanonicalOrder`: the summary.
- `reputation_refresh_test.go#TestAddReputation_ReChecksAVerdictPastTheInterval`, `#TestAddReputation_ADetectionIsNotReChecked`: the render path's refresh.
- `reputation_known_test.go#TestAddReputation_PutsAKnownVerdictOnTheWire`, `#TestAddReputation_OnlyKnownCarriesFeeds`: `known` on the wire.
- `handler_attachments_recheck_test.go#TestRecheckReputation_StaffCanAskAgain`, `#TestRecheckReputation_ARefusalSaysWhenItCanBeAskedAgain`, `#TestRecheckReputation_AnAttachmentFromAnotherTicketIsNotFound`: the manual re-check.
- `handler_attachments_recheck_known_test.go#TestRecheckReputation_AKnownVerdictIsNotReChecked`: `known` refused.
- `handler_attachments_verdict_test.go#TestListAttachments_AStaffRenderLooksUpAQuarantinedFile`, `#TestListAttachments_AProviderFailureDoesNotFailThePage`: the list.
- `handler_attachments_reputation_test.go#TestAttachments_CarryAHashLinkWhateverIsEnabled`: the link is not gated.
- `handler_admin_reputation_config_test.go#TestSettings_RefusesEnablingAProviderWithNoKey`, `#TestSettings_CIRCLNeedsNoKey`, `#TestSettings_EveryProviderKeyIsWriteOnly`, `#TestSettings_TheReputationSettingsNeedASession`: the settings rules.

## Rebuild checklist

- [x] C1 Tables listed and linked (`attachment_reputation`, `attachments`, `settings`).
- [x] C2 Routes listed with operationId and capability cell.
- [x] C3 MCP twins: none.
- [x] C4 Settings keys linked; the deprecated keys named.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit listed (none; log lines only).
- [x] C7 UI components named by path.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: [[adr-0030-circl-known-malicious-unread]] (Rule 21: CIRCL's `KnownMalicious` field and `hashlookup:trust` score are not read, and CIRCL never returns a detection). [[adr-0011-rate-limits-in-database]] describes the budget as a courtesy cap on outbound lookups.
- [x] C10 Open questions flagged.
- [x] C11 Facts stated in this note.
- [ ] Feature-specific: the four response mappings in Rules 14 to 20, each with its
  state, and the six states with their count rules.
- [ ] Feature-specific: the budget table in Rule 39, with which figures are the
  provider's and which are this project's.

## Edge cases

1. A quarantined file with no provider enabled: no reputation block, and no attempt is recorded. (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_NothingEnabledIsNotAFailure)
2. A provider enabled with no key: not asked. (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_AnEnabledProviderWithNoKeyIsNotAsked)
3. A provider answers 500: `unavailable` for that provider, and the summary shows the other provider. (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_AFailedLookupDoesNotDisplaceARealAnswer)
4. Every provider fails: summary `unavailable`. (test: backend/internal/server/reputation_multi_test.go#TestAddReputation_EveryProviderFailingReadsAsUnavailable)
5. A verdict fetched 3 days ago, under the default biweekly interval: served from the cache, no lookup. (src: backend/internal/reputation/service.go#Service.stale) (test: backend/internal/reputation/expiry_test.go#TestService_AVerdictInsideTheIntervalIsStillTheAnswer) The cited test pins the rule for a verdict inside the interval. It does not pin the three-day case with the biweekly setting.
6. A `detected` verdict is never re-checked, by the render path or by hand. (test: backend/internal/server/reputation_refresh_test.go#TestAddReputation_ADetectionIsNotReChecked)
7. A manual re-check inside the seven-day floor (the test uses a verdict fetched two days ago): 429 `checked_recently` with `Retry-After`. (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_ARefusalSaysWhenItCanBeAskedAgain)
8. A customer re-check: 403, no budget spent. (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_ACustomerCannotSpendTheAllowance)
9. A quarantined file with no stored verdict, re-checked by hand: 409 `no_verdict`. (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_AFileWithNoVerdictIsNotAWayToLookOneUp)
10. An unseen hash under VirusTotal: `unseen`, with no counts. (test: backend/internal/server/reputation_test.go#TestAddReputation_PutsACompletedVerdictOnTheWire)
11. A PolySwarm 429 with no `Retry-After`: `ErrRateLimited`, whichever meaning the status carries. (test: backend/internal/reputation/polyswarm_test.go#TestPolySwarm_BothMeaningsOf429AreRateLimited)
12. A CIRCL record marked `KnownMalicious`: `known` with feeds, not `detected`. (test: backend/internal/reputation/circl_test.go#TestCIRCL_KnownMaliciousIsNotADetection)

## Open questions

- A call that fails after `Spend` keeps its budget unit, so a timed-out request uses a unit of the VirusTotal per-minute bucket. No test pins this (Rule 42).
- The budget is in memory and per process. Each server process has its own allowance, and a restart resets it (Rule 39).
