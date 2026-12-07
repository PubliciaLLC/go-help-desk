---
title: "Review: adr-0030-circl-known-malicious-unread"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0030-circl-known-malicious-unread

Accuracy review of [[adr-0030-circl-known-malicious-unread]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, attachments). Every numbered rule was checked. No database-backed test was run; test bodies were read.

## Verdict

**FAIL.** 27 claims checked: 1 wrong, 1 imprecise, 0 unverifiable. The decision itself, the mapping table, the date and the "no ruling recorded" claim are correct. One statement is wrong, and it is made twice: the note says no test pins the refusal of an unknown provider state, and a test does. In a zero-tolerance note one wrong claim is a fail. The fix is small.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Date 2026-09-24, commit 6e05b818, which added the reputation lookup (#171) (header) | TRUE | `git log -S'KnownMalicious' -- .claude/CLAUDE.md` gives one commit, 6e05b818, 2026-09-24, "feat(attachments): content detection, quarantine, and an optional reputation lookup (#171)". The same commit adds `circl.go` | none |
| 2 | No ruling is written in DESIGN.md or CLAUDE.md (header) | TRUE | `.claude/CLAUDE.md` lines 115 to 129 give the reasoning and no decider; DESIGN "Reputation lookup" does not name either field | none |
| 3 | CIRCL is a catalogue, runs no engine (Context) | TRUE | `circl.go` comment on `CIRCL`; DESIGN "Reputation lookup": "a catalogue and not a scanner" | none |
| 4 | `KnownMalicious` holds `"malshare.com"` and is on plainly benign files (Context) | TRUE | `clRecord` comment; fixture `clKnownMaliciousBody` (a jQuery file). The spacer GIF is in the comment only; the GIF fixture has no `KnownMalicious` | none |
| 5 | `hashlookup:trust` described as a count of parent archives adjusted by `KnownMalicious` (Context) | TRUE | `clRecord` comment: starts at 50, plus 5 per parent archive, minus 20, capped at 100 | none |
| 6 | Failure is `unavailable`, never `clean` (Context) | TRUE | `reputation.go` package comment, line 9; `client.go#unavailable` | none |
| 7 | DESIGN: CIRCL answers `known`, `unseen` or `unavailable`, never `clean`, `detected` or `unscanned` (Context) | TRUE | DESIGN "Reputation lookup", the paragraph that starts "CIRCL is a **catalogue and not a scanner**" | none |
| 8 | Decision 1: three declared fields `db`, `source`, `ProductCode` | TRUE | `clRecord` has `DB`, `Source`, `ProductCode json.RawMessage` and nothing else | none |
| 9 | Decision 2: only `known`, `unseen`, `unavailable` | TRUE | `CIRCL.Lookup` and `clVerdict`; `TestCIRCL_NeverClaimsAScanHappened` over nine bodies | none |
| 10 | Mapping row: input not 64 hex characters, no request, `unavailable` with an error | TRUE | `validSHA256`; `TestCIRCL_RefusesAMalformedHashWithoutAsking` | none |
| 11 | Mapping rows: `200` with a feed is `known`; `200` with no feed and `200` undecodable are `unavailable` with an error | TRUE | `clVerdict` | none |
| 12 | Mapping rows: `404` is `unseen` with no error; `400`, any other status and a transport error are `unavailable` with an error | TRUE | `CIRCL.Lookup` switch and the `c.get` error path | none |
| 13 | Feed order `db`, `source`, product name; duplicates and empties dropped | TRUE | `clFeeds`; `TestCIRCL_Feeds`, four cases | none |
| 14 | Rule 4: `unavailable` is never stored | TRUE | `Service.doLookup`: `if err != nil || rep.State == Unavailable { return unavailable(err) }` before the write | none |
| 15 | Rule 5 and the second question callout: "No test pins this"; "A search of the test files for a test about an unknown state found none" | WRONG | `backend/internal/reputation/service_test.go#TestService_AStateTheDatabaseWouldRefuseIsNeitherStoredNorReturned` gives a fake provider the zero value and `State("infected")`, and asserts that the state does not reach the caller and that nothing is written. That is the refusal in `doLookup` | see Required fixes 1 |
| 16 | Rule 5: six known states | TRUE | `State.known()`: `Unseen, Unscanned, Clean, Detected, Known, Unavailable` | none |
| 17 | Rule 6: `known` and `detected` are final and never expire | TRUE | `final`; `Service.stale` returns false for a final state; `TestKnown_NeverExpires` (fake provider, as the note says) | none |
| 18 | Rule 7: "A manual re-check of a final verdict is refused with `409 detection_is_final` ... No CIRCL lookup is sent." | IMPRECISE | `Service.Refresh` returns `ErrDetectionIsFinal` before the lookup: true. The handler answers `409 detection_is_final` only when every selected provider refused for that reason (`case final == len(svcs)`). With two providers, one final and one refreshed, the answer is not 409. The cited HTTP test seeds the `known` verdict on VirusTotal (`rig.setKey(t, "vt-key")`), so it shows that no lookup of any kind is sent, not a CIRCL one | see Required fixes 2 |
| 19 | Rule 7: the message differs for `known` | TRUE | `handler_attachments.go` lines 1268 to 1274; the test asserts "known", "catalogue" and no "malicious" | none |
| 20 | Rule 8: order `detected` > `unseen` > `unscanned` > `clean` > `known`; `unavailable` not ranked | TRUE | `worst.go#severity` returns 5, 4, 3, 2, 1 and `false` for anything else; matches the DESIGN block | none |
| 21 | Rule 9: the summary is a copy of one provider's line, marked inline | TRUE | `server/reputation.go`: `lines[worst].Inline = true`, `w := lines[worst]` | none |
| 22 | Rule 10: CIRCL needs no key | TRUE | `reputation.go` line 141 `needsKey: false`; `worst.go#NeedsKey`; `TestReputationLookup_CIRCLNeedsNoKey` | none |
| 23 | Rule 11: a lookup needs a non-empty SHA-256 and a non-nil virus name | TRUE | `addReputation`: `att.SHA256 == nil || *att.SHA256 == "" || att.VirusName == nil` returns | none |
| 24 | Fourth question callout: `ErrDetectionIsFinal` reads "a detection is not re-checked" and `Refresh` also refuses `known` | TRUE | `service.go` line 39 and `final(stored.State)` | none |
| 25 | `TestCIRCL_TrustScoreDoesNotChangeTheVerdict`: trust from 0 to 100, only the trust value changes | TRUE | Values "0", "20", "50", "100", by `strings.Replace` on `clKnownBody` | none |
| 26 | `TestCIRCL_FailuresAreUnavailable`: each failure status, an unparseable `200` and a `200` with no feed | TRUE | Six cases: 500, 502, 503, 400, non-JSON 200, a 200 with no `db` or `source` | none |
| 27 | First question callout: DESIGN says `known` when a set carries the hash; the code also needs a named feed | TRUE | DESIGN "Reputation lookup"; `clVerdict` returns `unavailable` when `clFeeds` is empty | none |

## Alternatives, reversal, date and decider

- Date and commit: correct.
- "Decided by: not recorded": correct.
- The rejected alternative (decode and ignore) is stated under Consequences and "Do not fix". Acceptable.

## Gaps a rebuilder would have to guess

- The CIRCL timeout is 3 seconds (`clTimeout`), not the 15 seconds of the other providers. The note does not state it; `TestCIRCL_AHungServiceGivesUpQuickly` covers the timeout (its body was not read for this review).
- The request path is `/lookup/sha256/<hash>` on `https://hashlookup.circl.lu`. Not in the note.
- `insert-timestamp` is also not read, so a `known` verdict has no analysis date. The note mentions the missing date only under one test.
- The code comment in `doLookup` says both "outside the five" and "one of the six". The test name also says "five". `known()` has six. The note is right to say six.

## Diagram check

No diagram. The mapping table was checked row by row (claims 10 to 12).

## DESIGN.md disagreement

Confirmed: DESIGN "Reputation lookup" says CIRCL answers `known` "when a hash set it re-publishes carries the hash". The code answers `unavailable` for a `200` record that names no feed (`clVerdict`), and `TestCIRCL_ARecordWithNoNameBehindItIsNotKnown` pins it. The note's first question callout states this correctly.

## Required fixes

1. Rule 5. Old: `No test pins this (see the question callout below).` New: `(test: backend/internal/reputation/service_test.go#TestService_AStateTheDatabaseWouldRefuseIsNeitherStoredNorReturned)`. Delete the second question callout (`No test asserts the refusal of a provider state outside the six known states ...`). Add the test to "Tests that pin it": `a provider's zero value and an unknown state string are neither returned nor stored (fake provider)`.
2. Rule 7. Old: `A manual re-check of a final verdict is refused with `409 detection_is_final`. The message is worded differently for `known` than for a detection. No CIRCL lookup is sent.` New: `A manual re-check of a final verdict sends no lookup for that provider. The route answers `409 detection_is_final` when the verdict of every selected provider is final. The message is worded differently for `known` than for a detection.`
3. "Tests that pin it", last row: say that the stored `known` verdict in the test belongs to VirusTotal, not CIRCL.

## Open questions in the note

The first, third and fourth are real. The second is not: the test exists (claim 15).

## What could not be checked

- The live-service measurements in the code comment (which files carry `KnownMalicious`, how the trust score is computed). The note says it did not repeat them.
- `TestReputationLookup_CIRCLNeedsNoKey` and `TestRecheckReputation_AKnownVerdictIsNotReChecked` use the server harness; they were read, not run.
