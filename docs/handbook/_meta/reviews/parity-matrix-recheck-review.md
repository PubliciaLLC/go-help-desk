---
title: "Review: parity-matrix (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: parity-matrix (recheck)

Second-pass accuracy review of [[parity-matrix]] at the pinned sha, after the note failed its first review ([[parity-matrix-review]]). Reviewer: Fable. Zero-tolerance note (authorisation, parity matrix). Every first-round finding was re-traced in the code, not in the first review, and a new sample of 25 claims was drawn, weighted to the text the fixer added. The note was not edited.

## Verdict

**PASS WITH FIXES.** All 7 first-round findings (2 wrong, 5 imprecise) are fixed, and the three question callouts the first review asked for are present and true. New sample: 25 claims checked, 0 wrong, 1 imprecise, 0 unverifiable. The one imprecise claim is in a sentence the fix added to rule 18: it says the Guest-column reading of the two `AnonymousAs` routes applies "for an anonymous caller", and `parityJudge` applies it to every caller. One sentence to change; no rewrite needed.

## First-round findings

| First-round # | Finding | Fixed? | Is the fix true in code? | Evidence |
|---|---|---|---|---|
| 1 (wrong) | Rule 1 gave `auth.All()` 23 scopes | Yes | Yes | The note now says 22 scopes and 23 `admin_key:` callers. `cut -f2 rest.golden`, unique, gives 49 callers, 23 of them `admin_key:` (22 scoped and `admin_key:none`). The rule's own list adds to 49 (7 + 4 + 3 + 1 + 1 + 23 + 5 + 5). `rpRun.sampleCallers` comment: "22 of the 40" |
| 19 (wrong) | Rule 19 said every other 4xx on an open cell needs an Exception, except `403:reauth_required` | Yes | Yes | `parityJudge`, case `open`: the first arm needs `leak401(class) && code == "unauthorized"`; the last arm excludes every 401 (`!leak401(class)`) and `parityRouterOwn` (only `403:reauth_required`). `TestParityJudge_A401IsAStatus` is now cited and asserts that `POST /api/v1/auth/local/login` answering a 401 with code `invalid_credentials` is not flagged |
| 8 (imprecise) | Rule 8 named only the OAuth limits as staying on | Yes | Yes | `newHarness` passes `authRateLimit` 0; the harness config has `OAuthRateLimitPerMinute: 600` and no `ActorRateLimitPerMinute` (`TestActorLimit_HarnessDefaultIsOff` asserts 0); `newParityEnv` calls `ConnectPageLimitOffForTest`. Every limiter is built on `s.rateStore` in `New` and `buildOAuthLimiters`, which the harness sets to the store on its transaction. The fixer's list adds "template tests" to the first review's wording; `template-test` is one of the eight limiters in `New`, so the addition is right |
| 18 (imprecise) | Rule 18 left out the public and guest classes for the half session, the `AnonymousAs` reading, and `parityHalfAnswer` | Yes | Two of three. The half-session clause and the `parityHalfAnswer` sentence are right. The `AnonymousAs` sentence is narrower than the code (new claim 6) | `parityJudge`: the half rule needs route class `machine` or `session`; `parityRestJudge` sends caller `half` to `parityHalfAnswer` and every other caller to `parityJudge`; `parityRestCheck` calls `parityRestJudge` |
| 27 (imprecise) | Rule 27 left out the out-of-reach step, `tools/list` and the HTTP-class check | Yes | Yes | `mcpGuard`: scope, unknown argument, then `parityOutOfReach(c, profile) && mcpNamesTicket(k) && rule.Cell != capability.Refused` wants `refused:not_found`, then the cell. The `tools/list` and HTTP-class checks run before the scope check in code; the note lists them last without claiming an order for them |
| 30 (imprecise) | Rule 30 did not say which cells and callers are compared | Yes | Yes | `twinCaller` returns false for kinds `none`, `guest`, `disabled_key`, `demoted_key`, `half_session`, `connection`, `demoted_connection`: exactly the seven the note lists. The loop is over `mcpCells(profile)` for each of `twinProfiles()` |
| 41 (imprecise) | Edge case 7 said "no matrix row changes" | Yes | Yes | `TestParityProfiles_MFAAndPasskeyRolesChangeNothingTheMatrixSees`: callers `anon`, `req`, `staff`, `admin`, `half`; keys with path prefix `/api/v1/auth/` or `/api/v1/me`, path `/api/v1/admin/settings`, suffix `/history` or `/audit`, or `/api/v1/admin/audit`; `capability.BaseProfile`; the control is `audit_mask_requester_names` and must change a row |
| Fix 8 | Three question callouts for DESIGN disagreements 4, 5 and 6 | Yes | Yes | DESIGN.md lines 9416 to 9424: "a session-only cell only `403 session_required`", "never answers `401` or `403 forbidden`", "a reputation verdict". `leakCanaries` returns ten values and none is a reputation verdict |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | 22 scopes, 23 `admin_key:` callers, 49 in all (rule 1) | TRUE | Golden recount above; `TestParityCallers_AreWhoTheTableDeclares` asserts 49 | none |
| 2 | The environment keeps "no per-account limit and no credential throttle" (rule 8) | TRUE | `newHarness` calls `newHarnessWithRateLimit(t, 0)`; `TestActorLimit_HarnessDefaultIsOff` | none |
| 3 | "Every other limiter stays on: it is built on the harness transaction's store" with the list in brackets (rule 8) | TRUE | `server.New`: eight `ratelimit.New(s.rateStore, ...)`; `buildOAuthLimiters`: six; harness config sets the token budget to 600 | none |
| 4 | The citation `TestActorLimit_HarnessDefaultIsOff` supports the per-account half of rule 8 | TRUE | It asserts `h.cfg.ActorRateLimitPerMinute == 0` and 400 writes with a failing store | none |
| 5 | The half session gets `403:mfa_required` except on the ten `leakHalfAdmitted` routes and on routes of class public or guest (rule 18) | TRUE | `leakHalfAdmitted` has ten keys; the half rule tests `routeClass == "machine" or "session"`; `TestParityJudge_AHalfSession` is cited | none |
| 6 | "A public route named in `capability.AnonymousAs` (the guest form and the guest field lookup) is read for an anonymous caller as the Guest column." (rule 18) | IMPRECISE | `parityJudge`: `if p, ok := capability.AnonymousAs[route]; ok { persona = p }` runs for every caller, with no test of who the caller is. Both routes are class public in `routePolicy`, so a signed-in caller reaches the cell too. `TestParityGuard` pins it: "the guest form, to a signed-in staff member, is the Guest cell: closed in base" (`staff`, `POST /api/v1/guest/tickets`, `base`, `403:forbidden` passes; `2xx` is a leak). A rebuilder following the note would read staff against the Staff column of `ticket.create` and judge those rows differently. The words "for an anonymous caller" come from the doc comment on `AnonymousAs`, not from the judge | Required fix 1 |
| 7 | In `TestParityMatrix_REST` the half caller is judged by `parityHalfAnswer` instead of `parityJudge` (rule 18) | TRUE | `parityRestJudge`: `if r.C.ID == "half"` | none |
| 8 | A 401 whose code is not `unauthorized` passes on an open cell with no Exception (rule 19) | TRUE | `parityJudge`, case `open`, as above. The golden holds 154 such rows (`401:invalid_client` 98, `401:invalid_credentials` 49, `401:invalid_mfa_code` 7) | none |
| 9 | The citation `TestParityJudge_A401IsAStatus` supports that sentence | TRUE | Third assertion in its loop | none |
| 10 | A caller who cannot open a ticket the tool names gets `refused:not_found`, unless the cell refuses the persona (rule 27) | TRUE | `mcpGuard` and its comment (a requester's `assign_ticket` is refused as forbidden first) | none |
| 11 | `tools/list` must be `ok` for a live caller, and any HTTP class to a live caller fails (rule 27) | TRUE | `mcpGuard`: a class holding `:` that is not `refused:` is flagged; `key == mcpToolsListKey` wants `ok` | none |
| 12 | The seven kinds `twinCaller` refuses (rule 30) | TRUE | `twinCaller` | none |
| 13 | Five callers, the listed key families, `base`, and the control setting (edge case 7) | TRUE | The test body | none |
| 14 | Question: DESIGN lists a reputation verdict as a canary; `leakCanaries` has ten and none is one | TRUE | DESIGN.md line 9424; `leakCanaries` | none |
| 15 | Question: DESIGN says session-only answers only `403 session_required`; the judge takes three more | TRUE | DESIGN.md line 9416; case `session_required` accepts `403:session_required`, `403:forbidden`, `403:insufficient_scope` and a 401 | none |
| 16 | Question: DESIGN says an open cell never answers `401`; the judge refuses only code `unauthorized` | TRUE | DESIGN.md line 9419; case `open` | none |
| 17 | The run fails once it is older than `auth.RecentAuthWindow` less 30 seconds (rule 6) | TRUE | `parityProofLife = auth.RecentAuthWindow - 30*time.Second`; `savepointed` calls `Fatalf` | none |
| 18 | Classes: `413`, `415`, `429` by status alone; seven statuses joined to the envelope code; anything else `<status>:?` (rule 13) | TRUE | `parityClassify` | none |
| 19 | `tools/list` counts 9, 11, 0, 6 and 9, 6 and 11 (rule 28) | TRUE | `mcpExpectedList` | none |
| 20 | Six unexercised Exceptions: four CC, two step-up (rule 20) | TRUE | `parityUnexercised`: four `leakNoCC`, two `leakOnlyAdminStale` | none |
| 21 | Fewer than 301 bodies fails the allow-list test (rule 23) | TRUE | `require.Greater(t, rows, 300, ...)` | none |
| 22 | The route-policy test pins 22 unreachable session rows and samples under `-race` (rule 31) | TRUE | `require.Len(t, unreachable, 22, ...)`; `rpRace` is a build-tagged constant | none |
| 23 | A new `GET` route adds 113 rows: 49 plus 4 in each of 16 profiles (checklist) | TRUE | `GET /api/v1/site` has 113 rows in `rest.golden`: 49 in `base`, 4 in each of 16 profiles, none in `mcp_off` | none |
| 24 | `rest.golden` 22,677 lines, 253 keys, 18 profiles, 12,103 `base` rows, 49 rows of `403:?`, no `5xx` or `429`; `mcp.golden` 4,657 lines, 33 keys, 10 classes (open questions) | TRUE | Recounted with `wc`, `cut` and `awk` | none |
| 25 | `parityRunLimit` is a 240-second deadline (last question) | TRUE | `const parityRunLimit = 240 * time.Second` | none |

## Gaps a rebuilder would have to guess

Unchanged from the first review and still minor: who may read each canary, the refusal-sentence table of MCP (`mcpClassRules`), the fixture's later additions (`parityAddExtras`, `leakSeed`) and the bodies sent (`parityBodies`). None blocks a pass.

## Diagram check

The sequence diagram was not changed by the fix and still matches `parityRestRecord`, `parityRestRun` and `parityRestCheck`.

## Required fixes

1. Rule 18. Old: "A public route named in `capability.AnonymousAs` (the guest form and the guest field lookup) is read for an anonymous caller as the Guest column." New: "On a public route named in `capability.AnonymousAs` (the guest form and the guest field lookup) every caller is read as the Guest column, signed in or not: the route builds no viewer from the caller's credential." Add the test `TestParityGuard` to that sentence (already cited on the rule).

## Not checked

- No database-backed test was run (the shared database was in use). The live matrix, the twin comparison and the route-policy dynamic half were read, not run.
- The rules the fix did not touch were all traced in the first review; this pass re-traced rules 6, 13, 20, 23, 28 and 31 from them and left the others.
- DESIGN's run times were not measured.
