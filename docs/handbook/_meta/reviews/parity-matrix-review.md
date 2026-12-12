---
title: "Review: parity-matrix"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: parity-matrix

Accuracy review of [[parity-matrix]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authorisation, parity matrix): every numbered rule and edge case was traced to the code. The note was not edited.

## Summary verdict

**FAIL.** Two WRONG claims in a zero-tolerance note (rule 1 and rule 19). Five imprecise statements. The rest of the note is accurate, and every count it gives was reproduced.

Counts: 60 claims checked, 2 wrong, 5 imprecise, 0 unverifiable.

Recounts (all reproduced):

- **Callers**: `parityCallers()` returns 49; `TestParityCallers_AreWhoTheTableDeclares` passed with no database. `cut -f2` over each golden gives 49 distinct callers.
- **Catalogue scopes**: `auth.All()` returns **22** scopes, so there are 22 `admin_key:<scope>` callers and `admin_key:none`: 23 `admin_key:` callers in all (counted in `rest.golden`).
- **rest.golden**: 22,677 lines, five fields on every line, 253 keys, 18 profiles, 12,103 `base` rows (49 x 247), 294 `sso_on` rows (49 x 6), connection-token rows 1,235 in `base` and 30 in `sso_on`, 27 classes, 49 rows of `403:?`, no `5xx`, no `429`.
- **mcp.golden**: 4,657 lines, 33 keys, 18 profiles, 1,617 rows in `base` and in `mcp_off`, 10 classes, no `sso_on`.
- **Capability package** (a throwaway test added through a build overlay, nothing written to the worktree): 101 capabilities, 63 Exceptions, 1 Quirk, 11 Twins, 258 `RouteCaps` keys of which 48 are variants, 17 Profiles.
- **Skips**: 11 keys in `harnessSkips`, 6 with `paritySSOWhy`.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | 49 callers in the stated order; "one `admin_key:<scope>` for each scope `auth.All()` returns (23) and `admin_key:none`" | Rule 1 | WRONG | The order and the total are right. `auth.All()` returns 22 scopes, not 23: `rest.golden` holds 22 scoped `admin_key:` callers and `admin_key:none`. With 23 scopes the note's own list adds up to 50. `rpRun.sampleCallers` says "22 of the 40". | See required fix 1 |
| 2 | Twelve `Kind` values; stale proof twenty minutes; half session pending 24 hours; `mint` fails on an unknown kind; the half session is an administrator read as the requester column | Rule 2 | TRUE | `parityEnv.mint` has exactly those twelve cases and `require.FailNow` after the switch; `staleProof` is 20 minutes; `half` has `Role: admin`, `Persona: Requester` | none |
| 3 | `staff@out`, `req@other` and `oauth_user_role` targets | Rule 3 | TRUE | `parityCaller.Out`; `mint` files `tkSvc` and `tkSvcClosed` for the user-role client | none |
| 4 | The fixture's contents | Rule 4 | TRUE | `newParityFixture`. Not listed: a fourth, unassigned field (`spare`), and what `parityAddExtras` and `leakSeed` add afterwards | Gap 3 |
| 5 | Row savepoint, disk snapshot restored after every row, rows listed | Rule 5 | TRUE | `parityEnv.savepointed`, `parityEnv.row`, `undoDisk`, `diskRows` | none |
| 6 | Run stops after `auth.RecentAuthWindow` less 30 seconds | Rule 6 | TRUE | `parityProofLife`; the `Fatalf` in `savepointed` | none |
| 7 | Profiles through `SetRaw` inside `SAVEPOINT parity_profile`; 17 profiles, names and order | Rule 7 | TRUE | `parityEnv.withProfile`; `capability.Profiles` has those 17 in that order | none |
| 8 | Consent-page limit off; no per-account limit, no credential throttle; "the OAuth limits stay on and count inside the transaction" | Rule 8 | IMPRECISE | True as far as it goes. Every other fixed limiter also stays on and counts inside the transaction (`guest-upload`, `guest-refusal`, `guest-resend`, `on-behalf`, `password-reset`, `template-test`): the harness store is `ratelimitstore.New(q)` on the transaction's queries. The matrix sends no `/oauth/*` request; the guest upload rows do spend a unit | Required fix 3 |
| 9 | The REST plan: base cross product (49 x 247) and the per-profile selection | Rule 9 | TRUE | `parityRestPlan`, `parityProfileSelection`, `parityProfileKeys`, `parityRequesterClass`, `parityTicketReading`, `capability.ObjectChecked`; 258 less 11 is 247 | none |
| 10 | 11 skips, their reasons, and the self-test | Rule 10 | TRUE | `harnessSkips`; subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks` | none |
| 11 | `sso_on` rows on their own environment, fake OIDC provider, SAML through `PUT /api/v1/admin/saml` | Rule 11 | TRUE | `TestParityMatrix_RESTSSO`, `paritySSOKeys` | none |
| 12 | The arrangements | Rule 12 | TRUE | `parityArrange`, `parityExpireTicket` (`interval '400 days'`) | none |
| 13 | REST classes | Rule 13 | TRUE | `parityClassify` | none |
| 14 | Body keys | Rule 14 | TRUE | `parityKeys`, `parityCollect` (a JSON body with no key also gives `-`) | none |
| 15 | Golden file format, reader and writer | Rule 15 | TRUE | `readParityGolden`, `writeParityGolden` | none |
| 16 | One row per planned cell, checked with no request | Rule 16 | TRUE | `TestParityMatrix_RESTGoldenIsComplete` passed with no database | none |
| 17 | The plan is sent once and shared; `+`, `-`, `~` lines | Rule 17 | TRUE | `parityRestRecord`, `diffParityRows` | none |
| 18 | The order of checks in `parityJudge` | Rule 18 | IMPRECISE | The order is right, check by check. Three things are missing: the half-session rule applies only on routes of class session or machine (a public route is read against the cell, `TestParityJudge_AHalfSession` pins it); a public route named in `capability.AnonymousAs` is read as the Guest column; and inside `TestParityMatrix_REST` the half caller is judged by `parityHalfAnswer`, not `parityJudge` (`parityRestJudge`) | Required fix 4 |
| 19 | Against the cell: "any other 4xx on an open cell needs an Exception, except `403:reauth_required`" | Rule 19 | WRONG | `parityJudge`, case open: the first branch catches only a 401 whose envelope code is `unauthorized`, and the last branch excludes every 401 (`!leak401(class)`). A 401 with another code on an open cell passes with no Exception. `TestParityJudge_A401IsAStatus` pins it ("a sign-in route's own 401 is not the router's"). The golden holds 154 rows of such classes (`401:invalid_credentials` 49, `401:invalid_client` 98, `401:invalid_mfa_code` 7); how many sit on an open cell was not counted. The other sentences of the rule are right | Required fix 2 |
| 20 | Six unexercised Exceptions (four CC, two step-up); both-ways checks; the two empty maps | Rule 20 | TRUE | `parityUnexercised` has six entries: four with `leakNoCC`, two with `leakOnlyAdminStale`; `parityKnownDisagreements` and `parityKnownLeaks` are empty; `TestParityMatrix_GoldenAgreesWithCapabilityTable` | none |
| 21 | The one known REST row | Rule 21 | TRUE | `parityKnownRESTRows`; the two tests | none |
| 22 | Ten canaries, the echo exception, the pins | Rule 22 | TRUE | `leakCanaries` returns ten; `leakEcho`; `leakPins` | Gap 1 (DESIGN) |
| 23 | Key allow-lists; at least 301 bodies | Rule 23 | TRUE | `require.Greater(t, rows, 300)`; `leakIsJSON` is a JSON `2xx` | none |
| 24 | Body-capability guard | Rule 24 | TRUE | `leakBodyCapProblems`, `TestParityMatrix_BodyCaps` | none |
| 25 | The MCP plan, the seven callers, the two skipped ones | Rule 25 | TRUE | `mcpCells` skips the ids in `mcpRequesterCallers`; `parityMCPRows` adds `tools/list` in `base`, in `mcp_off`, and for the five connection tokens in `connections_on`. `TestParityMatrix_MCPGoldenIsComplete` pins only `base`, `mcp_off` and `connections_on`, not the other profiles' cells | Gap 4 |
| 26 | One MCP row and its classes; what fails the run | Rule 26 | TRUE | `parityMCP.rpc`, `readMCP`, `mcpHTTPClass` | none |
| 27 | The order of `mcpGuard` | Rule 27 | IMPRECISE | The listed steps are in the right order. Missing between "unknown argument" and "the cell": a caller who cannot open the ticket must get `refused:not_found` on a tool that names one (unless the cell refuses the persona). Also missing: `tools/list` must be `ok` for a live caller, and any HTTP class to a live caller fails | Required fix 5 |
| 28 | `tools/list` counts | Rule 28 | TRUE | `mcpExpectedList`: 9, 11, 0, 6 and 9, 6 and 11; dead `401:unauthorized`; half `403:mfa_required`. The test checks `base` and `connections_on` | none |
| 29 | `mcp_off` is `404:not_found` for everybody; same setting the server reads | Rule 29 | TRUE | the two tests | none |
| 30 | Twin comparison in `base` and every settings profile but `mcp_off` | Rule 30 | IMPRECISE | `twinProfiles` is right. The comparison runs only for the cells `mcpCells` names and only for callers `twinCaller` admits: not `anon`, `guest`, the dead keys, the half session or any connection token | Required fix 6 |
| 31 | Route policy check: static, dynamic, five extra credentials, sampling under race, 22 pinned | Rule 31 | TRUE | `parityRoutePolicyStatic`; `rpRun.sampleCallers`; `require.Len(t, unreachable, 22, ...)` | none |
| 32 | Pinned answers | Rule 32 | TRUE | `parityAnswerPins`; the two tests | none |
| 33 | Probes of ignored and partly applied writes | Rule 33 | TRUE | `parityProbes`, `parityRowOf`; read, not run | none |
| 34 | `-update-parity` returns before the comparison; the guards read the live record | Rule 34 | TRUE | `parityRestCheck`, `TestParityMatrix_MCPGolden` | none |
| 35 | Unknown `Kind` fails at once | Edge 1 | TRUE | `mint` | none |
| 36 | A hand-edited golden is refused | Edge 2 | TRUE | `readParityGolden`; test passed | none |
| 37 | A `5xx` or a class ending `?` fails whatever the cell | Edge 3 | TRUE | first two checks of `parityJudge` | none |
| 38 | A skipped key answering below 500 fails | Edge 4 | TRUE | `require.GreaterOrEqual(t, res.Status, 500, ...)` | none |
| 39 | Files put back, keys listed | Edge 5 | TRUE | `TestParityHarness_WhatARouteWritesToDiskIsPutBack` | none |
| 40 | A logout inside a row is undone | Edge 6 | TRUE | `TestParityHarness_NothingEscapesTheSavepoint` | none |
| 41 | MFA and passkey roles: "no matrix row changes" | Edge 7 | IMPRECISE | The test compares five callers (`anon`, `req`, `staff`, `admin`, `half`) over the keys under `/auth/`, `/me`, `/admin/settings`, `/history`, `/audit` and `/admin/audit` in `base`, not the whole matrix | Required fix 7 |
| 42 | SSE: seven callers, same class and keys | Edge 8 | TRUE | the test's list has seven ids | none |
| 43 | Strict JSON: unknown member, `text/plain`, three optional bodies | Edge 9 | TRUE | `TestParityBodies_StrictJSON`, `parityStrictAlt`, `parityOptionalBody` (three keys) | none |
| 44 | Undeclared 400, 404, 409, 415 or 422 on an open cell is a body fault | Edge 10 | TRUE | `parityBodyFault`, `parityDeclaredAnswers` | none |
| 45 | The sequence diagram | Flows | TRUE | `parityRestRecord`, `parityRestRun`, `parityRowOf`, `parityRestCheck`. The judge runs before the write under `-update-parity` too | none |
| 46 | The three commands | Commands | TRUE | CONTRIBUTING.md, the parity section | none |
| 47 | The 17 settings keys the profiles flip | Configuration | TRUE | the `Sets` maps of `capability.Profiles` hold exactly those 17 keys | none |
| 48 | 49 rows for an ungated route, 113 for a new `GET` route | Rebuild checklist | TRUE | 49 + 4 x 16; CONTRIBUTING.md says the same | none |
| 49 to 53 | The five count lines under "How the counts were taken" | Open questions | TRUE | reproduced, see Recounts | none |
| 54 | DESIGN says the 22 rows "are logged, not failed"; the code pins 22 | Open questions | TRUE | DESIGN, "Orders and exceptions the matrix records"; `require.Len(t, unreachable, 22, ...)` | none |
| 55 | `TestParityHarness_EverySkipIsAKeyWithAReason` does not exist | Open questions | TRUE | named in DESIGN and in the comment above `harnessSkips`; no such function | none |
| 56 | Stale numbers in test comments | Open questions | TRUE | "all forty-four" in `parity_gaps_test.go`; "44 credentials" in the self-test and twins files; `leakNoCC` says "the two Exceptions" and four are listed | none |
| 57 | Run times not measured; `parityRunLimit` is 240 seconds | Open questions | TRUE | `parityRunLimit` | none |
| 58 to 60 | The three security notes | Security notes | TRUE | `parityUnexercised` (`leakNoCC`); the guards read `parityRestRecord`; `ConnectPageLimitOffForTest` and the harness config | none |

## Disagreements between DESIGN.md and the code

Confirmed, as the note states them:

1. The 22 unreachable session rows are pinned (`require.Len`), not "logged, not failed".
2. `TestParityHarness_EverySkipIsAKeyWithAReason` is named in DESIGN and in a code comment and does not exist; the check is the subtest `EverySkipIsARealKeyThatAnswers5xx`.
3. Test comments still say 44 callers, and `leakNoCC` says two CC Exceptions where four are listed. (Code comments against code, not DESIGN.)

Not flagged by the note, and real:

4. DESIGN lists the canaries as "a hidden field's value, an internal note, an out-of-scope ticket's id, another requester's name, a reputation verdict". `leakCanaries` has ten and none is a reputation verdict (no parity file mentions reputation as a canary).
5. DESIGN says a session-only cell answers a machine credential "only `403 session_required`". `parityJudge` also accepts `403:forbidden`, `403:insufficient_scope` and a 401, as rule 19 says.
6. DESIGN says a cell that lets the caller through "never answers `401`". `parityJudge` refuses only a 401 whose code is `unauthorized`.

## Gaps a rebuilder would have to guess

1. Who may read each canary (`leakCanaries`: the `May` function of each) is not stated; rule 22 names the values only.
2. The refusal-sentence to class table of MCP (`mcpClassRules`) is not stated; rule 26 names the function only.
3. The fixture's later additions (`parityAddExtras`, `leakSeed`) and the body each key is sent (`parityBodies`, `parityParam`) are named in the checklist and not described.
4. No test pins the per-profile MCP cells against the golden other than the live run.
5. The list of `mcpKeys` (32 tool keys and their twins) is left to [[capability-table]]; the note does not say so in rule 25.

## Diagram check

One sequence diagram. Participants and order match `parityRestRecord`, `parityRestRun`, `parityRowOf` and `parityRestCheck`. The environment is built by `parityRestRecord`, which the test calls; the diagram draws it as the test's own step, which is acceptable. No fix required.

## Required fixes

1. Rule 1. Old: "one `admin_key:<scope>` for each scope `auth.All()` returns (23) and `admin_key:none`". New: "one `admin_key:<scope>` for each of the 22 scopes `auth.All()` returns, and `admin_key:none` (23 `admin_key:` callers)".
2. Rule 19. Old: "any other 4xx on an open cell needs an Exception, except `403:reauth_required`, which is the router's own". New: "any other 4xx on an open cell needs an Exception, except `403:reauth_required`, which is the router's own, and a 401 whose code is not `unauthorized` (a sign-in route's own answer, such as `401:invalid_credentials`), which the judge lets through". Add the test `TestParityJudge_A401IsAStatus` to the rule's citations.
3. Rule 8. Old: "the OAuth limits stay on and count inside the transaction". New: "every other limiter stays on (the OAuth limits and the fixed budgets of guest uploads, refusals, resends, on-behalf filing and password-reset mail) and counts inside the transaction, so a savepoint takes the count back".
4. Rule 18. After "the ten routes `leakHalfAdmitted` lists" add: "and the routes of class public or guest, which read no session". Add one sentence: "A public route named in `capability.AnonymousAs` is read as the Guest column. In `TestParityMatrix_REST` the half caller is judged by `parityHalfAnswer` instead."
5. Rule 27. Old: "then an unknown argument; then the cell of the twin's door". New: "then an unknown argument; then a caller who cannot open the ticket a tool names gets `refused:not_found`, unless the cell refuses the persona; then the cell of the twin's door. `tools/list` must be `ok` for a live caller".
6. Rule 30. After "for the same caller" add: "(the callers the chain admits whole: not `anon`, `guest`, a dead key, the half session or a connection token), for the cells the MCP plan names".
7. Edge case 7. Old: "no matrix row changes". New: "no row changes for five callers (`anon`, `req`, `staff`, `admin`, `half`) over the sign-in, `/me`, settings, history and audit keys".
8. Add three question callouts for disagreements 4, 5 and 6 above.

## What I could not check

- No database-backed test was run (the shared database was in use). The live matrix, the twin comparison, the route-policy dynamic half, the probes and the self-tests were read, not run.
- Tests run with no database and passing: `TestParityCallers_AreWhoTheTableDeclares`, `TestParityMatrix_RESTGoldenIsComplete`, `TestParityMatrix_RESTPlanShape`, `TestParityMatrix_MCPGoldenIsComplete`, `TestParityGuard`, the five `TestParityJudge_*`, `TestMCPGuard`, the five `TestMCPRefusalClass*`, `TestParityClassify`, `TestParityKeys`, the four `TestParityGolden_*`, `TestParityBodyFault`, `TestParityKnownRESTRow_ExplainsOnlyItsOwnAnswer`, `TestLeakCanaries_WhoMayRead`, `TestLeakAllowListCheck_FieldValuesAndMe`.
- DESIGN's run times were not measured.
