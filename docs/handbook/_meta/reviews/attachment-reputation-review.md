---
title: "Review: attachment-reputation"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: attachment-reputation

Accuracy review of [[attachment-reputation]] at the pinned commit. Zero-tolerance area
(attachments, security). Every numbered rule and every edge case was checked.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two imprecise statements and one uncited statement. The budget
table, the four response mappings, the cache and expiry rules, the summary order and the re-check
status mapping all match the code.

Counts: 80 claims checked (55 rules, 12 edge cases, 13 other), 0 wrong, 2 imprecise, 1 unverifiable.

Method: read every source file in `backend/internal/reputation/`, `backend/internal/server/reputation.go`,
`backend/internal/database/reputationstore/reputationstore.go`, `backend/queries/attachment_reputation.sql`,
`Server.handleRecheckAttachmentReputation`, `Server.handleListAttachments`, `Server.addReputationURL`
and `worthLookingUp` in `handler_attachments.go`, `validateReputationConfig`, the admin readers, the
capability row and the route. Ran the package's unit tests for the budget, the summary, `Recheckable`,
the PolySwarm mapping and request shape, the VirusTotal count and two expiry boundaries (no database;
all pass). Built a scratch database from every up migration and read both CHECK constraints.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| R1 | Four providers and their order | TRUE | `ProviderNames` | none |
| R2 | Three need a key; `CanLookup` | TRUE | `providerByName`, `CanLookup` | none |
| R3 | Toggle and key settings; off by default; unknown name is off | TRUE | `ReputationSettingKeys`, `ReputationEnabled` | none |
| R4 | 400 `invalid_reputation_config`; only a provider the write mentions | TRUE | `validateReputationConfig` | none |
| R5 | Key trimmed, write-only | TRUE | `ReputationKey`; `secret(WriterSession)` | none |
| R6 | Session only | TRUE | `settingPolicy` | none |
| R7 | Refresh values, default, intervals 7, 14, 30, 90, 0 | TRUE | `ReputationRefresh`, `ReputationRefreshInterval` | none |
| R8 | Four deprecated keys, read by nothing | TRUE | no reader outside `settings.go` | none |
| R9 | Six states; the CHECK list | TRUE | `State` constants; `attachment_reputation_state_check` in the scratch database | none |
| R10 | Counts for `clean` and `detected` only | TRUE | `hasCounts`; `providerLine` | none |
| R11 | `known` needs a feed name | TRUE | `psVerdict`, `clVerdict` | none |
| R12 | `unavailable` never stored | TRUE | `doLookup` returns before `Put` | none |
| R13 | A state outside the six is not stored | TRUE | `rep.State.known()` in `doLookup` | none |
| R14 | VirusTotal request and 200 mapping; total is all eight keys; four-key sum of 0 is `unavailable` | TRUE | `vtStats.total` (eight fields), `vtStats.verdicts` (four), `vtVerdict` | none |
| R15 | VirusTotal 404 and 429 codes | TRUE | `VirusTotal.Lookup` | none |
| R16 | MetaDefender request and 200 mapping | TRUE | `mdVerdict`, `mdThreatName` | none |
| R17 | MetaDefender `404003`, `404011`, `429001`, `429000` | TRUE | constants and `Lookup` | none |
| R18 | PolySwarm request and mapping; `KNOWN_GOOD` is read before the detections | TRUE | `psVerdict`: the two `KNOWN_GOOD` cases precede the `Detections` cases; raw key in `Authorization` (`TestPolySwarm_RequestShape`) | Minor: the query is built with `url.Values.Encode`, so the wire order is `community=default&hash=<sha256>`, and only the first `result` entry is read. Say both. |
| R19 | PolySwarm 204, 429, 401, 403 | TRUE | `PolySwarm.Lookup` | none |
| R20 | CIRCL request, three-second timeout, hash check, 200, 404, 400, feed order | TRUE | `NewCIRCL`, `validSHA256`, `clVerdict`, `clFeeds` | none |
| R21 | `KnownMalicious` not decoded; recorded in CLAUDE.md | TRUE | `clRecord` has `db`, `source`, `ProductCode` only; the bullet is at line 115 of `.claude/CLAUDE.md` at the pinned commit | none |
| R22 | No redirects; one mebibyte | TRUE | `CheckRedirect` returns `http.ErrUseLastResponse`; `maxBody = 1 << 20` | none |
| R23 | 15 seconds, CIRCL three; key in a header | TRUE | `newClient`, `client.get` | none |
| R24 | Lookup only with a hash and a `virus_name` | TRUE | first line of `addReputation` | none |
| R25 | Staff and administrators only on the list | TRUE | `if v.IsStaff()`; `IsStaff` is Staff or Admin | none |
| R26 | Upload sets only the link | TRUE | `storeUploadedAttachment` calls `addReputationURL` only | none |
| R27 | Lazy, no background job | TRUE | `addReputation` | none |
| R28 | Services built once per request | TRUE | `repServicesCache` with `sync.Once` | none |
| R29 | No provider, no block | TRUE | `addReputation` returns | none |
| R30 | VirusTotal link and `worthLookingUp` | TRUE | `att.VirusName != nil` or `ContentMismatch` true; `HashLink` | none |
| R31 | Per-provider link; CIRCL none | TRUE (gap) | `LinkURL` methods | give the two URLs (gap 1) |
| R32 | `GetOrLookup` | TRUE | code | none |
| R33 | Stale rule, inclusive boundary | TRUE | `Service.stale` uses `>=` | none |
| R34 | `detected` and `known` never expire | TRUE | `final` | none |
| R35 | `fetched_at` is `clock_timestamp()` on every write | TRUE, IMPRECISE (citation) | The cited line 10 is the `-- name: UpsertAttachmentReputation` header. `clock_timestamp()` is on line 40. | cite `backend/queries/attachment_reputation.sql:40` |
| R36 | Cache key is hash and provider | TRUE | primary key `(sha256, provider)` | none |
| R37 | Stored with the caller's context | TRUE | `store := ctx` before `WithDeadline` | none |
| R38 | `singleflight`, key, detached context | TRUE | `Service.lookup` | none |
| R39 | Budget table: VirusTotal 500 a day and 4 a minute; MetaDefender 4,000 a day; PolySwarm 60 an hour; CIRCL 300 an hour; whose figure | TRUE | the five constants and their comment; `dailyLimit`, `hourlyLimit`; unit tests run | none |
| R40 | No meter, no allowance | TRUE | `Budget.Spend` | none |
| R41 | Quota or rate limit | TRUE | `Budget.Spend` | none |
| R42 | Checked before the call; a failed call keeps its unit | TRUE | `doLookup` order | none |
| R43, R44 | Separate allowances; process-wide | TRUE | per-provider maps; `s.repBudget` | none |
| R45 to R47 | Five-second deadline; a passed deadline spends nothing; the cache is still served | TRUE | `reputationRequestBudget`; `r.Use(reputationDeadline)` in `server.go`; `doLookup` checks the deadline before `Spend` | none |
| R48 | Severity 5 to 1; ties to the earlier | TRUE | `severity`, `Worst` (`rank <= bestRank` skips) | none |
| R49 | "a copy of one provider's line, with that provider's name, key and fetch time" | IMPRECISE | "key" here is `provider_key`, the provider's machine name. Next to Rule 5 it reads as the API key. The copy also carries state, counts, threat name, feeds and `analysed_at`. | "name, key and fetch time" -> "display name, `provider_key` (the provider's machine name, never an API key) and fetch time" |
| R50, R51 | Failed provider does not displace; `recheckable` | TRUE | `Worst`; `Recheckable` | none |
| R52 | Route, staff and administrator, no machine credential | TRUE | `routes.go` lines 161 to 162 | none |
| R53 | `ErrDetectionIsFinal`, `ErrTooSoon`, `ErrNotCached`; floor independent of the setting | TRUE | `Service.Refresh` | none |
| R54 | Status mapping: 200; 409 `detection_is_final`; 409 `no_verdict`; 429 `checked_recently`; 503 `reputation_unavailable`; 400 `invalid_provider` | TRUE | the final `switch` in `handleRecheckAttachmentReputation`, in that order | none |
| R55 | 200 body is the bare `ticket.Attachment` | TRUE | `JSON(w, http.StatusOK, att)`; `quarantined` is on `AttachmentView` only | none |
| E1 to E12 | All twelve | TRUE | cited tests exist; four bodies read (E3, E8, E10, E11) | none |
| Data | Table roles; `unavailable` in the CHECK but never written | TRUE | scratch database | none |
| Flows | Sequence diagram | TRUE | see below | none |
| Interfaces | Three rows, capability `TicketReputationRecheck` | TRUE | `row(..., no, no, no, no, sess, sess)` | none |
| Events | No audit; WARN and DEBUG | TRUE | `addReputation` | none |
| Security: escaped text | "`threat_name` and the feed names ... are escaped on the way to a browser" | UNVERIFIABLE | No citation. Nothing in the note or the cited code shows the escaping. | cite the component that renders them, or reword as a requirement on the renderer |
| Security: CIRCL disclosure | Address, user agent, top-hashes list | TRUE | comment on `CIRCL`; DESIGN.md | none |

## Gaps a rebuilder would have to guess

1. The per-provider link URLs: `https://metadefender.com/results/hash/<sha256>` and `https://polyswarm.network/scan/results/file/<sha256>`.
2. Where `analysed_at` comes from: VirusTotal `last_analysis_date` (Unix seconds), MetaDefender `scan_results.start_time` (RFC 3339), PolySwarm `last_scanned` (RFC 3339, or the layout without a zone), CIRCL none.
3. The JSON shape of the `reputation` block. The summary keys are `state`, `detected`, `total`, `threat_name`, `known_feeds`, `analysed_at`, `fetched_at`, `provider`, `provider_key`, with a `providers` list whose lines add `inline`, `recheckable` and `link_url`. A verdict fetched by the rendering call has no stored fetch time, and the line uses the current time.
4. A provider with no key returns `ErrNoAPIKey` and makes no request. A VirusTotal 200 with no `last_analysis_stats` is `unavailable`.
5. The re-check also answers 400 `invalid_id` and 404 `not_found`. `Retry-After` on the 429 is the whole seconds left plus one. The 503 carries `Retry-After: 60`. The date in the 429 message is UTC in the form `2 January 2006`.
6. A verdict whose cache write fails is still returned, with an error that is logged at WARN.
7. Counts are clamped to 0 and the 32-bit maximum on write.

## Diagram check

The sequence diagram matches `GetOrLookup` and `doLookup`: read, freshness, deadline check, `Spend`,
provider call, `Put`. Correct.

## Open questions check

All four are real. The CIRCL bullet is in `.claude/CLAUDE.md` at the pinned commit and is absent from
the file on `main`.

## Required fixes

1. Rule 35: cite line 40.
2. Rule 49: say `provider_key`.
3. Security note on escaping: cite or reword.
4. Add gaps 1 to 3; they are needed to rebuild the payload.

## Not checked

No database-backed test was run this round. No provider was called; each mapping was checked against
the client code and the package's own fixtures, not against the live services.
