---
title: "ADR-0030: CIRCL's KnownMalicious field and hashlookup:trust are not read, and CIRCL never returns a detection"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/reputation/circl.go
  - backend/internal/reputation/reputation.go
  - backend/internal/reputation/service.go
  - backend/internal/reputation/worst.go
  - backend/internal/reputation/client.go
  - backend/internal/server/reputation.go
  - backend/internal/server/handler_attachments.go
design_sections:
  - "Reputation lookup"
migrations: []
openapi_tags: []
aliases: [ADR-0030, CIRCL KnownMalicious, hashlookup trust, reputation verdict mapping]
---
# ADR-0030: CIRCL's KnownMalicious field and hashlookup:trust are not read, and CIRCL never returns a detection

- **Decision status:** Proposed
- **Date:** 2026-09-24 (the bullet first appears in `.claude/CLAUDE.md` in commit 6e05b818, which added the attachment reputation lookup, #171). (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- **Decided by:** not recorded. No ruling is written in DESIGN.md or CLAUDE.md. The code comment and the test names record the reasoning.

## Context

CIRCL hashlookup is a catalogue of known hash sets, not a scanner. It answers whether a SHA-256 is in one of the sets it republishes. It runs no engine. (src: backend/internal/reputation/circl.go#CIRCL) (spec: DESIGN.md, section "Reputation lookup")

A real CIRCL response carries two fields that look like verdicts:

- `KnownMalicious`, whose value in the recorded responses is the string `"malshare.com"`. The code comment and a test fixture record that it is attached to files that are plainly benign, including a jQuery build and a 1x1 spacer GIF. The comment explains that MalShare's corpus holds every sample submitted to it, benign assets carved out of malware included. So the field means that these bytes appeared in MalShare, and nothing more. (src: backend/internal/reputation/circl.go#clRecord) (test: backend/internal/reputation/circl_test.go#TestCIRCL_KnownMaliciousIsNotADetection)
- `hashlookup:trust`, a number that the code comment, reading the service's source, says starts at 50, adds 5 for each parent archive the file appears in, subtracts 20 for `KnownMalicious` and is capped at 100. A file in 14 or more archives therefore scores 100 whether flagged or not, which is why EICAR scores 100. It counts breadth and holds no opinion. (src: backend/internal/reputation/circl.go#clRecord) (test: backend/internal/reputation/circl_test.go#TestCIRCL_TrustScoreDoesNotChangeTheVerdict)

The comment says that wiring `KnownMalicious` to the `detected` verdict "reports jQuery to staff as malware". The live-service measurements in the comment were not repeated for this note. They are cited from the code and tests, not verified here.

The reputation package states its general rule for every provider. A lookup that fails, times out or runs out of quota reports `unavailable`. It never reports `clean`. `clean` comes only from a completed lookup with no detections. (src: backend/internal/reputation/reputation.go#State) (spec: DESIGN.md, section "Reputation lookup")

DESIGN.md does not name `KnownMalicious` or `hashlookup:trust`. Its "Reputation lookup" section says that CIRCL answers with `known`, `unseen` or `unavailable`, and never `clean`, `detected` or `unscanned`, because no engine runs there. (spec: DESIGN.md, section "Reputation lookup")

## Decision

1. The CIRCL response is decoded into one Go type that declares three fields: `db`, `source` and `ProductCode`. `KnownMalicious` and `hashlookup:trust` are not declared, so no code reads them. (src: backend/internal/reputation/circl.go#clRecord)
2. CIRCL produces only `known`, `unseen` and `unavailable`. It never produces `clean`, `detected` or `unscanned`. (src: backend/internal/reputation/circl.go#CIRCL.Lookup) (test: backend/internal/reputation/circl_test.go#TestCIRCL_NeverClaimsAScanHappened)
3. A MalShare flag, a trust score and any other field of the response do not reach a verdict in the code as it stands. Letting either one reach a verdict needs a new decision, recorded in a new ADR.

### The mapping from a CIRCL answer to a state

| CIRCL answer | State | Error returned |
|---|---|---|
| Input is not 64 hexadecimal characters (no request is sent) | `unavailable` | yes |
| `200`, body decodes, and at least one feed name is present | `known`, with `KnownFeeds` | no |
| `200`, body decodes, and no feed name is present | `unavailable` | yes |
| `200`, body does not decode | `unavailable` | yes |
| `404` | `unseen` | no |
| `400` | `unavailable` | yes |
| any other status | `unavailable` | yes |
| transport error or timeout | `unavailable` | yes |

(src: backend/internal/reputation/circl.go#CIRCL.Lookup) (src: backend/internal/reputation/circl.go#clVerdict) (src: backend/internal/reputation/circl.go#validSHA256) (src: backend/internal/reputation/client.go#unavailable)

The feed names come from `db`, then `source`, then `ProductCode.ProductName`. Duplicates and empty values are dropped. The order is the ranking the reader sees. (src: backend/internal/reputation/circl.go#clFeeds) (src: backend/internal/reputation/circl.go#clProductName) (test: backend/internal/reputation/circl_test.go#TestCIRCL_Feeds)

### Rules after the provider

4. An `unavailable` result is never written to the verdict store. The next lookup asks again. (src: backend/internal/reputation/service.go#Service.doLookup)
5. A provider result whose state is not one of the six known states is refused and returned as `unavailable` with an error, and it is not written to the verdict store. A zero value (State `""`) and an unknown spelling are both refused. (src: backend/internal/reputation/service.go#Service.doLookup) (test: backend/internal/reputation/service_test.go#TestService_AStateTheDatabaseWouldRefuseIsNeitherStoredNorReturned)
6. `known` and `detected` are final. They never expire, and a stored one is not fetched again on read. (src: backend/internal/reputation/service.go#final) (src: backend/internal/reputation/service.go#Service.stale) (test: backend/internal/reputation/known_test.go#TestKnown_NeverExpires)
7. A manual re-check of a final verdict sends no lookup to that provider. A re-check of a verdict that is not final is also refused for a week (`ManualRefreshFloor`) per provider, which the route answers as `429 checked_recently`, with a `Retry-After`, when no provider was re-checked and at least one was refused as too soon. The route answers `409 detection_is_final` when the verdict of every selected provider is final; if one provider is final and another is re-checked, the route does not answer 409. The message is worded differently for `known` than for a detection. A re-check that goes ahead answers `200` with the attachment row shaped for the caller by `ticket.AttachmentFor`, the same shape as the upload's `201` and the list, so the `quarantined` key is present (S-13); the stored verdict is read back from the cache, not looked up a second time. (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (test: backend/internal/server/handler_attachments_recheck_test.go#TestRecheckReputation_AnswersWithTheListsShape) (src: backend/internal/reputation/service.go#Service.Refresh) (src: backend/internal/reputation/service.go#ManualRefreshFloor) (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) (test: backend/internal/server/handler_attachments_recheck_known_test.go#TestRecheckReputation_AKnownVerdictIsNotReChecked) (test: backend/internal/reputation/expiry_test.go#TestService_RefreshIsRefusedOnADetection)
8. The verdict shown for an attachment is the most serious verdict across providers. The order is `detected` above `unseen` above `unscanned` above `clean` above `known`. `unavailable` is not ranked. (src: backend/internal/reputation/worst.go#severity) (src: backend/internal/reputation/worst.go#Worst) (test: backend/internal/reputation/worst_test.go#TestWorst_TheOrdering) (test: backend/internal/reputation/worst_test.go#TestWorst_UnavailableNeverDisplacesAVerdict)
9. The attachment row's summary is a copy of one provider's line, not a combination. The line that produced it is marked inline. (src: backend/internal/server/reputation.go#Server.attachmentReputation)
10. CIRCL needs no key. The provider reports that it does not need one, so the settings layer does not ask for one. (src: backend/internal/reputation/worst.go#NeedsKey) (test: backend/internal/server/reputation_circl_test.go#TestReputationLookup_CIRCLNeedsNoKey) (spec: DESIGN.md, section "Reputation lookup")
11. A lookup is attempted only for an attachment that has a non-empty SHA-256 and a non-nil virus name. (src: backend/internal/server/reputation.go#Server.addReputation) No test pins this (see the question callout below).

## Consequences

- A CIRCL `known` can appear beside a VirusTotal `detected`. The summary shows `detected`, because it is the most serious verdict. (src: backend/internal/reputation/worst.go#Worst)
- `known` is reassurance only because a named feed made a positive claim. Its feed names are shown, and they are the evidence. (src: backend/internal/reputation/reputation.go#Known) (spec: DESIGN.md, section "Reputation lookup")
- A `known` verdict never expires, so a stored `known` is not fetched again automatically. (spec: DESIGN.md, section "Reputation lookup") (src: backend/internal/reputation/service.go#final)
- The fields that could give a misleading verdict are not decoded, so extra fields in CIRCL's response do not reach a verdict. A new field that a developer decodes can, and this ADR forbids that without a new decision.
- Asking CIRCL discloses the hash, the caller's IP and the User-Agent. DESIGN says so and the decision to ask is the operator's. (spec: DESIGN.md, section "Reputation lookup")

> [!question] DESIGN.md and the code differ on when CIRCL answers `known`.
> DESIGN says CIRCL answers `known` when a hash set it republishes carries the hash. The code also requires a named feed (`db`, `source` or a product name). A `200` with no feed name is `unavailable`, not `known`. Owner decision needed on whether DESIGN should say this.

> [!question] No test pins this.
> No test asserts that `addReputation` skips an attachment without a virus name. The gate is in the code only.

> [!question] No test pins this.
> The error text of `ErrDetectionIsFinal` reads "a detection is not re-checked", but `Service.Refresh` also refuses `known`. The HTTP test above pins the `known` wording. The error text is not pinned.

## Tests that pin it

- `backend/internal/reputation/circl_test.go#TestCIRCL_KnownMaliciousIsNotADetection`: a `200` body that carries `KnownMalicious` is `known`, with no detection count, no total and no threat name.
- `backend/internal/reputation/circl_test.go#TestCIRCL_TrustScoreDoesNotChangeTheVerdict`: the trust value, from 0 to 100, does not change a `known` verdict. The test body changes only the trust value.
- `backend/internal/reputation/circl_test.go#TestCIRCL_NeverClaimsAScanHappened`: for each body it lists (a record, a MalShare record, `404`, `400`, `500`, a bad gateway, HTML and truncated JSON), CIRCL does not return `clean`, `detected` or `unscanned`.
- `backend/internal/reputation/circl_test.go#TestCIRCL_ARecordIsKnown`: a catalogue record is `known`, with feed names, and no analysis date.
- `backend/internal/reputation/circl_test.go#TestCIRCL_NotOnRecordIsUnseen`: `404` is `unseen`, with no feeds.
- `backend/internal/reputation/circl_test.go#TestCIRCL_FailuresAreUnavailable`: each failure status it lists, an unparseable `200` and a `200` with no feed name are `unavailable` with an error.
- `backend/internal/reputation/circl_test.go#TestCIRCL_ARecordWithNoNameBehindItIsNotKnown`: a `200` with no feed name is `unavailable`.
- `backend/internal/reputation/circl_test.go#TestCIRCL_Feeds`: feed order is `db`, `source`, product name; repeats and empty values are dropped.
- `backend/internal/reputation/circl_test.go#TestCIRCL_RefusesAMalformedHashWithoutAsking`: a malformed SHA-256 makes no request and returns `unavailable`.
- `backend/internal/reputation/circl_test.go#TestCIRCL_AsksWithNoCredential`: the request carries no authentication header and no query string.
- `backend/internal/reputation/known_test.go#TestKnown_NeverExpires`: a `known` verdict a year old is not fetched again. This test uses a fake provider, not CIRCL.
- `backend/internal/reputation/worst_test.go#TestWorst_TheOrdering`: the severity order.
- `backend/internal/reputation/worst_test.go#TestWorst_UnavailableNeverDisplacesAVerdict`: an `unavailable` result does not displace a verdict.
- `backend/internal/server/reputation_circl_test.go#TestReputationLookup_CIRCLNeedsNoKey`: the CIRCL lookup runs with no key, and a `KnownMalicious` record yields `known` with `NSRL` in the feeds and no detection.
- `backend/internal/server/handler_attachments_recheck_known_test.go#TestRecheckReputation_AKnownVerdictIsNotReChecked`: a re-check of a stored `known` verdict returns `409 detection_is_final`, sends no lookup, and does not say "malicious". The stored verdict in this test belongs to VirusTotal (the rig seeds `ProviderVirusTotal`), not CIRCL.
- `backend/internal/reputation/service_test.go#TestService_AStateTheDatabaseWouldRefuseIsNeitherStoredNorReturned`: a provider's zero value and an unknown state string (`"infected"`) are neither returned to the caller nor written to the store. This test uses a fake provider.

## Do not "fix"

- Do not decode `KnownMalicious` or `hashlookup:trust` into a field, and do not branch on either. Wiring `KnownMalicious` to `detected` reports benign files as malware. (src: backend/internal/reputation/circl.go#clRecord)
- Do not return `clean`, `detected` or `unscanned` from CIRCL. CIRCL holds files and runs no engines, so it cannot say any of them honestly. (test: backend/internal/reputation/circl_test.go#TestCIRCL_NeverClaimsAScanHappened)
- Do not describe `known` as "known good". It means a named feed has the hash on file. (src: backend/internal/reputation/reputation.go#Known)
- Do not add an API key setting for CIRCL. A key box that does nothing invites an operator to fill it in. (src: backend/internal/reputation/circl.go#NewCIRCL) (spec: DESIGN.md, section "Reputation lookup")
- Do not cache `unavailable`. A transient failure would become permanent. (src: backend/internal/reputation/service.go#Service.doLookup)
- Do not let a re-check of a `known` verdict spend the allowance. The refusal happens before the lookup. (src: backend/internal/reputation/service.go#Service.Refresh)

## Sources

- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- (spec: DESIGN.md, section "Reputation lookup")
- (src: backend/internal/reputation/circl.go#CIRCL)
- (src: backend/internal/reputation/circl.go#clRecord)
- (src: backend/internal/reputation/circl.go#CIRCL.Lookup)
- (src: backend/internal/reputation/circl.go#clVerdict)
- (src: backend/internal/reputation/circl.go#clFeeds)
- (src: backend/internal/reputation/reputation.go#Known)
- (src: backend/internal/reputation/service.go#Service.doLookup)
- (src: backend/internal/reputation/service.go#Service.Refresh)
- (src: backend/internal/reputation/service.go#final)
- (src: backend/internal/reputation/worst.go#Worst)
- (src: backend/internal/reputation/worst.go#NeedsKey)
- (src: backend/internal/server/reputation.go#Server.attachmentReputation)
- (src: backend/internal/server/reputation.go#Server.addReputation)
