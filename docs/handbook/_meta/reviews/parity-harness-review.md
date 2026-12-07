---
title: Review of parity-harness
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of parity-harness

Accuracy review of the note `parity-harness` (folder `80-testing`), read against the 17
`parity_*_test.go` files in `backend/internal/server`, `testdata/parity/rest.golden` and
`mcp.golden`, `backend/internal/domain/capability/routes.go`, `gates.go` and `twins.go`,
`docs/DESIGN.md` (section "The capability table and the parity matrix (1.3.0)") and
`CONTRIBUTING.md` at the pinned commit. Reviewer: Fable. The note was not edited. The matrix needs
the shared database and was not run; test bodies and the goldens were read.

## Summary verdict

**FAIL.** 58 claims checked: 3 wrong, 2 imprecise, 0 unverifiable.

This is an authorisation note (the parity matrix), so one wrong claim fails it. All 26 numbered
rules were checked, not sampled.

1. **Rule 6 lists the classes wrongly.** It omits `5xx`, which `parityClassify` returns with
   `ok` true, and it says an unlisted answer "has class `?`". The class is `<status>:?`
   (`418:?`, `400:?`). The test the rule cites pins both.
2. **Open question 1 says the skip check "does not check that each skip has a reason".** It
   does: `require.NotEmpty(t, why)`.
3. **Open question 5 says both directions are enforced "for the REST rows only".** All three
   lists are enforced both ways.

Everything else in the note is true, and the recount of the goldens matches to the row.

## Recount

| Count | Note | Recount | Method | Verdict |
|---|---|---|---|---|
| Callers | 49 | 49 | distinct column 2 of each golden; `require.Len(t, cs, 49, ...)` | TRUE |
| Composition of the 49 | 2+2+1+2+4+3+1+1+22+1+1+1+3+5 | same | caller ids listed and grouped by hand | TRUE |
| `rest.golden` rows | 22,677 | 22,677 | `wc -l` and `grep -c .` | TRUE |
| `mcp.golden` rows | 4,657 | 4,657 | same | TRUE |
| Route keys in `rest.golden` | 253 | 253 | `awk -F'\t' '{print $1}' \| sort -u \| wc -l` | TRUE |
| Tool keys in `mcp.golden` | 33 | 33 | same | TRUE |
| Profiles in `capability.Profiles` | 17 | 17 | the 17 non-base names in `mcp.golden`; the literal read | TRUE |
| Profile names in `rest.golden` | 18 (base, `sso_on`, 16) | 18 | column 3; `mcp_off` absent, `sso_on` 294 rows | TRUE |
| Profile names in `mcp.golden` | 18 (base, 17) | 18 | column 3; no `sso_on` | TRUE |
| Connection-caller rows in base | 1,235 of 1,265 | 1,235 of 1,265 in `rest.golden`; 165 of 495 in `mcp.golden` | callers matching `req_oauth/` | IMPRECISE: the note does not say which golden |
| `harnessSkips` | 11 (6 + 5) | 11 (6 with `paritySSOWhy`, 5 others) | the map read | TRUE |
| `parityUnexercised` | 6 | 6 | the map read | TRUE |
| Fields per row | 5 | 5 in every row | `awk '{print NF}' \| sort -u` | TRUE |

## Every numbered rule

| Rule | Verdict | Evidence |
|---|---|---|
| 1 Each caller, each key, base and each changing profile | TRUE | `parityRestPlan` |
| 2 49 callers and their composition | TRUE | recount; `TestParityCallers_AreWhoTheTableDeclares` |
| 3 Administrator keys follow `auth.All`, plus one | TRUE | `require.Equal(t, len(auth.All())+1, adminKeys, ...)` |
| 4 Profiles set their settings; the runner puts them back; base sets nothing | TRUE | `withProfile`: `SAVEPOINT parity_profile`, `SetRaw`, rollback; `paritySets` |
| 5 REST golden: base, `sso_on`, all but `mcp_off`; MCP golden: base and all 17 | TRUE | `parityRestPlan` skips `mcp_off`; golden columns |
| 6 The list of REST classes; "an answer outside this list has class `?`" | **WRONG** | `parityClassify`: `5xx` for 500 to 599 with `ok` true; any other status, or a listed refusal with no envelope, is `strconv.Itoa(status) + ":?"`. `TestParityClassify` rows "500 is 5xx", "503 is 5xx", "a status the contract has no class for" (`418:?`) |
| 7 A 401 keeps its code | TRUE | the two 401 rows of `TestParityClassify` |
| 8 MCP class: `ok`, `refused:<kind>`, or the HTTP class; an unknown sentence fails | TRUE | `mcpRefusalClass` returns `"unclassified", false`; golden classes `ok`, `refused:*`, `401:unauthorized`, `403:mfa_required`, `404:not_found` |
| 9 Keys: depth two, sorted, `bytes`, `-`, tilde, `<id>` | TRUE | `parityKeys`, `parityCollect` |
| 10 `SAVEPOINT parity_row` and rollback per row | TRUE | `savepointed` (it also releases the savepoint) |
| 11 The attachments directory is restored after the row | TRUE | `undoDisk`; `row` appends to `diskRows` |
| 12 Fails when the run outlasts the proof window | IMPRECISE | the limit is `parityProofLife`, which is `auth.RecentAuthWindow` less 30 seconds; the message is as quoted |
| 13 Five tab-separated fields | TRUE | `parityRow.line` |
| 14 Committed goldens; the failure message names `-update-parity` | TRUE | `parityRestCheck` |
| 15 The flag writes even when a guard objects | TRUE | the guards call `t.Errorf` and the write follows |
| 16 Temporary file, then rename | TRUE | `writeParityGolden`: `os.CreateTemp(dir, ".parity-*.tmp")` |
| 17 The canaries | TRUE | seven constants: hidden value, note, person, item, hook, two field names; the out-of-scope ticket id |
| 18 Refused cell: only 401, 403, 404; open cell: never 401 or `403:forbidden` | TRUE | the comment block above `parityRouteClass`, and `parityJudge` |
| 19 Key allow-lists for the `req` and `guest` classes | TRUE | `leakListClass` returns `guest`, `requester` or nothing |
| 20 Flagged rows fail unless listed; the list key; a stale entry fails; the list is empty | TRUE | `parityRestCheck` lines 553 to 566; `map[string]string{}` |
| 21 One known REST row: SAML ACS in `sso_on`, 403 as `text/plain` | TRUE | `parityKnownRESTRows`; 49 golden rows `403:?` with keys `bytes` |
| 22 Six unexercised Exceptions | TRUE | the map |
| 23 Eleven skips, six and five; the subtest | TRUE | `harnessSkips`; `parityHarnessEverySkipIsARealKeyThatAnswers5xx` |
| 24 Twins | TRUE | `capability.Twins`; `TestParityTwins_ToolAndRESTTwinAgree` |
| 25 Route policy against the matrix | TRUE | `TestParity_RoutePolicyAgreesWithMatrix` |
| 26 Probes of ignored writes | TRUE | `TestParityMatrix_IgnoredWritesAreIgnored` |

## Other claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 27-33 | Edge cases 1 to 7 | Edge cases | TRUE | each cited test exists; `TestParityClassify` row "a 401 with no envelope" gives `401:?`; "no golden: run with -update-parity" is the `require.NoError` message | none |
| 34 | Sequence diagram | Flows | TRUE | `row`: savepoint, send, rollback, classify, keys | none |
| 35-37 | Security notes: three lists and their contents | Security notes | TRUE | two empty maps, one slice of one | none |
| 38-52 | 15 tests named under "Tests that pin it" | Tests | TRUE | all 15 exist in the files named | none |
| 53-56 | Counts (13 figures, grouped) | Counts | 12 TRUE, 1 IMPRECISE | recount table | see fixes |
| 57 | "It does not check that each skip has a reason" | Open question 1 | **WRONG** | `parityHarnessEverySkipIsARealKeyThatAnswers5xx`: `require.NotEmpty(t, why)` for every entry | see fixes |
| 58 | "Both directions are enforced for the REST rows only, in `parityRestCheck`" | Open question 5 | **WRONG** | `parityKnownDisagreements`: stale entries fail in `parityRestCheck` (lines 562 to 566) and in `parity_leakguard_test.go` (lines 640 to 649); `parityKnownLeaks`: lines 835 to 844; `parityKnownRESTRows`: `TestParityMatrix_RESTKnownRowsStillHappen`, not `parityRestCheck`. The note's own Rule 20 says a stale disagreement fails | see fixes |

## Disagreements between DESIGN.md and the code that I confirm

1. DESIGN.md names `TestParityHarness_EverySkipIsAKeyWithAReason`. No function of that name
   exists (`grep -rn` over `backend`: one hit, a comment in `parity_bodies_test.go` that repeats
   the name). The check is the subtest `EverySkipIsARealKeyThatAnswers5xx` of
   `TestParityHarness_ReadingChecks`. The note's open question 1 is right about the name and wrong
   about what the subtest checks.
2. DESIGN.md says the five routes are "each listed with its reason in `harnessSkips`". True: the
   map has eleven entries, five with their own reason and six with the shared single sign-on one.
   No disagreement; recorded because the note counts eleven and DESIGN.md counts five plus six.

The timings (45 s, 120 s, 165 s) and the "twenty-two session rows" are in DESIGN.md and
`CONTRIBUTING.md` as the note says. I did not measure them.

## Gap list

1. The `5xx` class and what happens to it: the classifier accepts it, and `parityJudge` fails
   any 5xx row whatever the cell says. A rebuilder following Rule 6 would write a classifier that
   rejects it at the wrong layer.
2. The refusal kinds of the MCP classifier are not listed. The golden holds six
   (`forbidden`, `invalid_argument`, `not_found`, `scope`, `state`, `unknown_argument`); the rule
   table has thirteen (those six and `validation`, `field_value`, `on_behalf`, `no_identity`,
   `rate_limited`, `session_required`, `fault`). A sentence classed `fault` fails the matrix like
   an unknown one.
3. How a caller is built: the `parityCaller` fields (id, kind, persona), and how each credential
   is minted. Rule 2 gives the list, not the construction.
4. How a request is built for a key: `parityRequest`, `parityBuild`, the `#variant` suffix on a
   key. The note says "send the request as the caller" and no more. This is the largest gap: the
   checklist's claim that a rebuilder "can regenerate the goldens ... and get the same rows"
   cannot hold without the request bodies.
5. Which keys a profile runs: `parityProfileSelection` picks a subset per caller and profile (the
   row counts per profile range from 413 to 3,210). Rule 1 says "each profile that changes the
   answer" and does not say how the subset is chosen.
6. The golden is sorted and refuses a duplicate row id on write as well as on read.
7. The `sso_on` rows are sent last on an environment of their own, because the identity provider
   lives in the server's memory and a savepoint cannot undo it (`paritySSOProfile`).
8. The command. `CONTRIBUTING.md` gives `./scripts/test-db.sh test ./internal/server/ ./internal/domain/capability/`
   and says not to narrow it with `-run`. The note cites the section and gives no command, and
   does not say where `-update-parity` goes on it.

## Diagram check

One sequence diagram, five participants. It matches `parityEnv.row` and `parityRestCheck`. It
omits `RELEASE SAVEPOINT` and the disk restore, which the rules state.

## Open questions check

Questions 2, 3 and 4 are honest "not verified" notes and are real. Question 1 is half wrong
(claim 57). Question 5 is wrong (claim 58).

## Required fixes

1. Rule 6. Old: ``The class of a REST answer is one of `2xx`, `3xx`, `400:<code>`, `401:<code>`, `403:<code>`, `404:<code>`, `405:<code>`, `409:<code>`, `413`, `415`, `422:<code>`, `429`, or `403:?` for a refusal that is not the error envelope. An answer outside this list has class `?`, and the matrix fails on it.``
   New: ``The class of a REST answer is one of `2xx`, `3xx`, `5xx`, `400:<code>`, `401:<code>`, `403:<code>`, `404:<code>`, `405:<code>`, `409:<code>`, `413`, `415`, `422:<code>` or `429`. Any other status, and a 400, 401, 403, 404, 405, 409 or 422 whose body is not the error envelope, has the class `<status>:?` and is reported as unclassified. The matrix fails on an unclassified row unless it is a known row (Rule 21), and the judge fails every `5xx` row.``
2. Open question 1. Old: `It does not check that each skip has a reason.` New:
   `It checks that each skip is a real key, has a non-empty reason and answers 5xx.`
3. Open question 5. Old: `Both directions are enforced for the REST rows only, in parityRestCheck.`
   New: delete the question. All three lists are enforced both ways: the disagreements in
   `parityRestCheck` and in the leak guard's own test, the leaks in the canary test, the REST rows
   in `TestParityMatrix_RESTKnownRowsStillHappen`.
4. Counts. Old: `Rows for the five connection callers in base: 1,235, of 1,265 across all profiles`
   New: `Rows for the five connection callers in rest.golden: 1,235 in base, of 1,265 across all profiles (mcp.golden: 165 of 495)`
5. Rule 12. Old: `has run longer than the proof window of its sessions` New:
   `has run longer than the proof window of its sessions less 30 seconds (parityProofLife)`
6. Rule 17 repeats its two citations; remove the second pair.
7. Add gaps 1, 4 and 5. The feature-specific checklist item is not met without them.

## What I could not check

- The matrix was not run: it needs the shared database, which another agent is using.
- The row counts CONTRIBUTING.md expects for a new route (49 and 113).
- The bodies of `parityRequest` and `parityProfileSelection` were not read in full.
