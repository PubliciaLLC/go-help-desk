---
title: "Review: parity-harness (third review)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: parity-harness (third review)

Third accuracy review of the note `parity-harness` (folder `80-testing`) at the pinned commit, after the first review (`parity-harness-review`, FAIL), the second (`parity-harness-recheck-review`, FAIL) and a rewrite. Reviewer: Fable. Zero tolerance: every numbered rule and edge case was checked, every number was recounted, and the note was compared with the note `parity-matrix`. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 54 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

The two wrong claims of the second review (Rule 28) are fixed, and the new text matches `parityProfileSelection`, `parityProfileKeys` and `parityRestPlan` line for line. All thirty rules, the eight edge cases and all eight Counts lines are true. One edge case (8) says something of all five connection tokens that is true of four. It is a statement about a credential, so it must be corrected before the note is marked reviewed; the text is under Required fixes. One open question is answered by the code and by the `parity-matrix` note, and should be closed.

Method: code read at the worktree HEAD. Files read: `parity_golden_test.go` whole; `parity_rest_test.go` lines 1 to 900 and the known-row tests; `parity_harness_test.go` (callers, kinds, environment, savepoints, profiles, disk); `parity_leakguard_test.go` lines 40 to 1082 and the body-cap test; `parity_bodies_test.go` (skips, out bodies, request builder, body-fault rule); `parity_mcp_test.go` (reader, cells, rows, class rules, guard head, golden tests); `parity_twins_test.go` (allow lists, `twinCaller`, both tests); `parity_routepolicy_test.go` (both halves, the pinned 22); `parity_probes_test.go`; `parity_gaps_test.go`; the self-tests and pure tests the note cites; `capability/routes.go`, `gates.go`, `exceptions.go` for the helpers the harness calls. A script matched all 103 cited symbols and tests against their files.

Tests run, none with a database (`TEST_DATABASE_URL` unset): a throwaway count test added with `go test -overlay` from the scratchpad (no file written to the worktree; `git status` unchanged), together with `TestParityCallers_AreWhoTheTableDeclares`, `TestParityMatrix_RESTGoldenIsComplete`, `TestParityMatrix_RESTPlanShape`, `TestParityMatrix_MCPGoldenIsComplete` and `TestParityMatrix_RESTKnownRowsStillHappen`. All passed. The matrix itself was not run.

## Recount

| Count | Note | Recount | Verdict |
|---|---|---|---|
| Callers | 49 | 49 (`len(parityCallers())`; 49 distinct in each golden) | TRUE |
| `rest.golden`, `mcp.golden` lines | 22,677 and 4,657 | 22,677 and 4,657; no line without five fields | TRUE |
| Distinct keys | 253 and 33 | 253 and 33 | TRUE |
| Profiles | 17 entries; 18 names in each golden | 17; 18 and 18 | TRUE |
| `rest.golden` by part | base 12,103; profiles 10,280; `sso_on` 294 | 12,103; 10,280 (sum of the 16); 294 | TRUE |
| `rest.golden` per profile | 3,210; 537; 524 ×2; 531 ×3; 455; 450 ×2; 425 ×4; 424; 413 | the same sixteen figures, from the golden and from the rebuilt plan | TRUE |
| `mcp.golden` per profile | 1,617 ×2; 234; 146; 90 ×2; 83; 76 ×3; 69 ×8 | the same, from the golden and from the rebuilt plan | TRUE |
| Connection callers | REST 1,235 + 30; MCP 165 base of 495 | 1,235 + 30; 165 base, 165 `mcp_off`, 165 `connections_on` | TRUE |
| `RouteCaps` 258, skips 11 (6 SSO), unskipped 247, `GET` 92, under a ticket 45 | as stated | 258, 11, 6, 247, 92, 45 | TRUE |
| `auth.All` 22, Exceptions 63, `parityUnexercised` 6 | as stated | 22, 63, 6 | TRUE |
| Tool keys 32, 14 read | as stated | 32, 14 | TRUE |
| `leakCanaries` 10, `leakPins` 28, `parityArrange` 9, `parityOutBodies` 4, `parityProbes` 7, `leakHalfAdmitted` 10 | as stated | 10, 28, 9, 4, 7, 10 | TRUE |
| Rebuilt plans | 22,677 and 4,657 cells | 22,677 and 4,657 | TRUE |

## Earlier findings

| Review | Finding | State now | True in the code? |
|---|---|---|---|
| First | Rule 6 classes | `5xx` listed; `<status>:?` for the rest | Yes, `parityClassify` |
| First | Open question on the skip check | Says what the subtest checks | Yes, `parityHarnessEverySkipIsARealKeyThatAnswers5xx` |
| First | Open question 5 | Deleted | n/a |
| First | Rule 12 proof window | `parityProofLife`, the window less 30 seconds | Yes |
| Second, 13 | "A connection token has no REST rows beyond the base's" | Rule 28: the base's and the six `sso_on` rows | Yes. `parityProfileSelection` returns nil; `parityRestPlan` adds `paritySSOKeys()` for every caller; golden 1,235 + 30 |
| Second, 15 | "Every other caller sends the keys `parityProfileKeys` returns" | Rule 28 adds the Guest persona's keys for an Anonymous caller and every `GET` key for the requester class | Yes, lines 97 to 120 of `parity_rest_test.go` |
| Second, 10 | "a `?` variant sends that query" | "unless the key's body entry gives a query of its own" | Yes, `parityBuild` |
| Second, gap 1 | `sso_on` rows run last on their own environment | Rule 5 | Yes, `TestParityMatrix_RESTSSO` |
| Second, gap 2 | MCP refusal kinds not listed | Rule 8 lists thirteen | Yes, the thirteen classes of `mcpClassRules`, in order |
| Second, gap 3 | The command and the flag | Configuration | Yes, CONTRIBUTING.md |
| Second, gap 4 | Edge case 6 callout on the item's line | On its own lines | Yes |

## Claims

| # | Claim | Verdict | Evidence |
|---|---|---|---|
| R1 | The plan's three parts, 247 of 258, no cell twice | TRUE | `parityRestPlan`; `require.Len(planned, len(plan))` |
| R2 | 49 callers, the order, the kinds; the test pins 14 personas | TRUE | `parityCallers`; the map in the self-test has 14 entries |
| R3 | Administrator keys follow `auth.All`, plus one | TRUE | `require.Equal(len(auth.All())+1, adminKeys)` |
| R4 | 17 profiles; `withProfile` savepoint, `SetRaw`, roll back, release; base writes nothing; `sso_on` writes nothing | TRUE | `withProfile`, `paritySets`; `parityRestRun` replaces `inProfile` for the SSO rows |
| R5 | What each golden holds | TRUE | Goldens; `parityMCPRows` |
| R6 | Class list and `<status>:?` | TRUE | `parityClassify` |
| R7 | A 401 keeps its code; `parityStatusClass` | TRUE | lines 291 to 296 |
| R8 | `readMCP`, the thirteen kinds, what is a fault | TRUE | `readMCP`, `mcpHTTPClass`, `mcpClassRules`, `mcpRefusalClass`; faults are `t.Error` in `TestParityMatrix_MCPGolden` |
| R9 | `parityKeys` | TRUE | `parityKeys`, `parityCollect` |
| R10 | Row savepoint | TRUE | `savepointed` |
| R11 | Disk put back and the key recorded | TRUE | `parityDisk.restore`; `e.diskRows` |
| R12 | Proof life and `Fatalf`; 240-second run limit | TRUE | lines 468, 676 to 685; `parityRunLimit` |
| R13 | Five tab-separated fields | TRUE | `parityRow.line` |
| R14 | Part comparison; `~`, `+`, `-` | TRUE | `parityRestCheck`, `parityGoldenPart`, `diffParityRows` |
| R15 | `-update-parity`: merge, errors do not stop the write, the MCP row-count check does | TRUE | `parityRestCheck` lines 569 to 574; `TestParityMatrix_MCPGolden` |
| R16 | Writer and reader refusals, mode 0644, rename | TRUE | `writeParityGolden`, `readParityGolden` |
| R17 | Ten canaries (seven constants, the ticket id, two archived names), `leakEcho`, 28 pins, every canary carried | TRUE | `leakCanaries`, `leakPins`, `TestParityMatrix_NoCanaryInForbiddenBody` |
| R18 | `parityJudge`, steps (a) to (i), the body-fault rule, Exceptions | TRUE | Lines 110 to 265 read against each step; `parityBodyFault`; `parityOutOfReach`; `AnonymousAs` has two routes, both Guest |
| R19 | Allow-list check, classes, `/me` lists, 300 bodies, six pins | TRUE | `leakListClass`, `leakAllowListCheck`, `TestParityMatrix_KeyAllowLists` |
| R20 | `parityRestJudge`, `parityHalfAnswer`, the two lists, the second test | TRUE | lines 435 to 455, 258 to 275, 553 to 566; `TestParityMatrix_GoldenAgreesWithCapabilityTable` |
| R21 | The one known REST row and its two tests | TRUE | `parityKnownRESTRows`; lines 992 to 1029 |
| R22 | Six unexercised of 63; the four failure cases | TRUE | `parityUnexercised`; lines 651 to 671 |
| R23 | 11 skips, 6 + 5, the subtest | TRUE | `harnessSkips`; the subtest |
| R24 | Twins: the key test, `twinCaller`'s seven kinds, the two tests | TRUE | `TestMCPKeys_AreTheTwinsVariants`, `twinCaller`, lines 613 to 708 |
| R25 | Route-policy check: static rules, 40 machine callers pinned, five own callers, six subtests | TRUE | `parityRoutePolicyStatic`, `parityRoutePolicyDynamic` |
| R26 | Seven probes, `parityApplied`, the pins, three rows | TRUE | `parity_probes_test.go` |
| R27 | `parityBuild`, `parityParam`, `parityTicket`, out bodies (4), `parityRequest`, nine arranged keys | TRUE | `parity_bodies_test.go` lines 491 to 657; `parityArrange` |
| R28 | `parityProfileSelection` and `parityProfileKeys` | TRUE | lines 75 to 121 and 209 to 238; `ObjectChecked`; `ProfileTouches`; `Exception.Holds` |
| R29 | A 5xx is a fault; the `half` rows | TRUE | `parityJudge` line 116; `parityHalfAnswer` |
| R30 | The MCP plan | TRUE | `mcpCells`, `mcpSensitive`, `parityMCPRows`; rebuilt plan 4,657 |
| E1 | `req@other` is `404:not_found` on every ticket key, base and 16 profiles | TRUE | `TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey` |
| E2 | The MFA and passkey role settings change nothing; the control | TRUE | `TestParityProfiles_MFAAndPasskeyRolesChangeNothingTheMatrixSees` |
| E3 | A normal run leaves every table and the directory as they were | TRUE | the self-test (it sends every key; `e.row` drops the skipped ones) |
| E4 | `401:?` and the judge | TRUE | `TestParityClassify` line 38; `parityJudge` line 113 |
| E5 | Reader refusals | TRUE | four subtests |
| E6 | "no golden: run with -update-parity", REST and MCP; no test pins the message | TRUE | `parityRestCheck` line 576; `TestParityMatrix_MCPGolden` |
| E7 | OIDC login is `3xx` with a provider, on the OIDC harness | TRUE | `TestParityHarness_ALoginRouteWithAnIdentityProviderIsA3xx` |
| E8 | "on MCP the guard expects it refused unless the `mcp_connections_enabled` gate is open in the profile" | **IMPRECISE** | True of the four tokens of kind `connection`. `req_oauth/demoted` is kind `demoted_connection`, which `parityMCPDead` returns true for in every profile; `mcp.golden` has it at `401:unauthorized` on all 33 keys in `connections_on`. Rule 2 counts it among the "five connection tokens", so the sentence covers it and is not true of it |
| N1 to N8 | The eight Counts lines | TRUE | Recount table |
| D1 | The sequence diagram | TRUE | See Diagram check |
| G1 | Configuration: the two commands; which tests need no database | TRUE | CONTRIBUTING.md lines 150 to 167; the five tests named above ran with no database |
| S1 | Security notes: three lists, two empty maps and one slice of one; a stale entry fails | TRUE | lines 371 and 802 of `parity_leakguard_test.go`; `parityKnownRESTRows` |
| T1 | Tests that pin it: the descriptions | TRUE | Each test read; `TestParityMatrix_BodyCaps` and `TestParityHarness_ReadingChecks` (six subtests) match |
| Q1, Q2, Q4 | Open questions 1, 2 and 4 are real | TRUE | DESIGN.md line 9370; CONTRIBUTING.md line 154 (165, 19, 45 and 120 seconds); line 171 (49 and 113; 49 + 4 × 16 = 113) |
| Q3 | Open question 3 | TRUE as written, but answerable | See Gap 1 |

## Agreement with the parity-matrix note

Every number the two notes share agrees: 49 callers; 22 scopes and 23 `admin_key:` callers; 258 keys, 247 unskipped, 11 skips (6 SSO); 17 profiles; 22,677 and 4,657 lines; 253 and 33 distinct keys; 18 profile names each; 12,103 base and 294 `sso_on` rows; 1,235 and 30 connection rows; 63 Exceptions, six unexercised; ten canaries; ten `leakHalfAdmitted` routes; seven `twinCaller` kinds; five `rp:` callers; 113 rows for a new `GET` route. The allow-list threshold is "300 bodies or fewer" here and "fewer than 301" there: the same test (`require.Greater(rows, 300)`).

One difference, not of fact: this note's third open question says the count of 22 session rows "was not checked" and "the code path for the log was not traced". The `parity-matrix` note states the answer (the count is pinned by `require.Len(t, unreachable, 22, ...)` in `rpRun.sessionRows`, so a 23rd fails; DESIGN.md's "logged, not failed" is out of date). I confirmed that line in `parity_routepolicy_test.go`. The two notes should say the same thing.

## Gap list

1. Open question 3 can be closed with the fact in the paragraph above (Required fix 2).
2. Rule 18 (f) says "the route's scope". The judge asks for the route's scopes and the variant's (`parityScopesFor`): `GET /api/v1/tickets#?requester=x` also needs `requester_search:read`.
3. Rule 18 (i) does not give the order in which two cells of a variant combine (`parityState`: refused if either refuses; otherwise closed if either gate is closed; otherwise session-only for a machine credential; otherwise open).
4. Security notes say the canary values are fixed strings; one of the ten, the out-of-scope ticket's id, is the fixture's (Rule 17 says so).
5. Rule 11 says the snapshot is taken "when the fixture was built". It is taken in `newParityEnv` after the fixture and the credentials, and before `parityAddExtras` and `leakSeed`.

None of these makes a rule false.

## Diagram check

The sequence diagram matches `parityRestRecord`, `parityRestRun`, `parityRowOf` and `parityRestCheck`: the record is built once and reused; the base profile comes first; arrange, send and probe happen inside the row's savepoint; the disk is put back and the row classified after the rollback; the guard's extras run inside the profile after its rows, and both entries of `leakExtras` are in the base; the judge and the known lists come before the golden is read.

## Required fixes

1. Edge case 8. Old: `and on MCP the guard expects it refused unless the `mcp_connections_enabled` gate is open in the profile;` New: `and on MCP the guard expects a token of kind `connection` to be refused (`401:unauthorized`) unless the `mcp_connections_enabled` gate is open in the profile, and `req_oauth/demoted` (kind `demoted_connection`) to be refused in every profile;`
2. Open question 3. Replace the body with: `DESIGN.md says twenty-two session rows "cannot answer 403 session_required to any credential the product can mint", and that they are logged and not failed. The code pins the number: `require.Len(t, unreachable, 22, ...)` in `rpRun.sessionRows` (`parity_routepolicy_test.go`), so a twenty-third fails the test. DESIGN.md should say "pinned at 22". (The same question is in [[parity-matrix]].)`
3. Rule 18 (f) (recommended). Old: `without the route's scope` New: `without the route's scope, or the variant's (`parityScopesFor`)`

## What I could not check

- The matrix was not run: no database-backed test was allowed in this review. That the goldens are what the server answers at this commit is taken from the checked-in files and the no-database completeness tests.
- Where the fixture plants the two archived names ("Retired type", "Retired item") was not traced past the `tree` field of the fixture.
- The timings in open question 2 were not measured.
