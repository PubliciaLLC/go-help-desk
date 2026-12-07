---
title: "Review: rebuild-acceptance"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: rebuild-acceptance

Accuracy review of [[rebuild-acceptance]] at the pinned sha. Reviewer: Fable. Not a zero-tolerance note. The review had three extra tasks: check that every named test exists, read at least 40 test bodies against their rows, and recount the tests. No database-backed test was run; bodies and helpers were read.

## Verdict

**PASS WITH FIXES.** Existence: 204 of 204 named tests exist. Bodies read against their rows: 58, of which 1 wrong and 2 imprecise. Other claims (rules, counts, DESIGN test names): 12 checked, 0 wrong. In total 70 claims: 1 wrong, 2 imprecise, 0 unverifiable. The one wrong row is repeated in the second open question.

## Recount

- **Gate rows: 204**, not 186. By gate: M1 18, M2 11, M3 30, M4 20, M5 7, M6 18, M7 21, M8 25, M9 16, M10 17, M11 10, final gate 11. 191 rows name a Go test function and 13 name a TypeScript or Playwright test title. All 204 are distinct. The note itself states no total; the figure 186 is not in the note and matches no subset that was tried (Go rows 191; rows without M10 187; rows without the final gate 193).
- **Final gate: 11 rows**, all parity tests. Correct.
- Existence was checked for all 204: each Go row by `^func <name>(t *testing.T)` in the named file, each frontend row by the title string in the named file. None is missing.
- DB column: compared for every Go row against the helper its body calls (`newHarness`, `newBareHarnessCfg`, `testutil.NewDB`, `testutil.NewIsolatedDB`, `scratchDatabase`, `freshDatabase`, `newParityEnv`, `parityRestRecord`, `leakLive`, and the package helpers that call them). No mismatch found. The `domain/ticket` rows marked "-" call a `newHarness` of that package, which is a fake with no database.

## Claims

Rows are named by the test. "TRUE" means the body asserts what the row says.

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `TestLoad_RequiredFields` (M1) | TRUE | Cases: all set, missing `DATABASE_URL`, missing `BASE_URL`, `JWT_SECRET` absent | none |
| 2 | `TestLoad_SetupTokenMinimumLength` (M1) | TRUE | unset allowed, 16 accepted, 15 and 4 refused; the error names the variable and not the value | none |
| 3 | `TestServerArgsProblem` (M1) | TRUE | accepted: none, `reset-factors`, `unlock`, `prepare-reply-search` | none |
| 4 | `TestMainRefusesAStrayArgument` and the Behaviour line (M1) | TRUE | child process, exit code 2, case "the binary repeated" is `/app/server prepare-reply-search` | none |
| 5 | `TestRootMux_Paths`, DB (M1) | TRUE | 14 path cases through `newHarness`; `/oauth` never reaches the SPA stub | none |
| 6 | `TestNoPlainTextErrorWriters`: allow-list of three files (M1) | TRUE | `handler_logo.go` 1, `handler_site_icon.go` 2, `spa.go` 2 | none |
| 7 | `TestHandleError_MapsSentinelsToStatus`: "four domain errors and the 500 fall-through" (M1, and Open question 2) | WRONG | The table has 16 sentinel cases and the 500 case: `ticket.ErrNotClosed`, `ticket.ErrValidation`, `ticket.ErrNotFound`, `group.ErrNotFound`, `group.ErrValidation`, `group.ErrInvalidReference`, `group.ErrNameTaken`, `auth.ErrNotFound`, `plugin.ErrNotFound`, `category.ErrNotFound`, `category.ErrValidation`, `category.ErrCategoryInUse`, `category.ErrTypeInUse`, `category.ErrItemInUse`, `sla.ErrValidation`, `sla.ErrUnknownCategory`. "Four" is the test's own comment, which is out of date. The row took the comment, not the body | see Required fixes 1 |
| 8 | `TestMigrateReport_SaysWhatRan`, DB (M2) | TRUE | from 21 to latest, then "no migrations needed" | none |
| 9 | `TestMigrateReport_NewDatabaseStartsFromZero`, DB (M2) | TRUE | `Migration{From: 0, To: latest}` | none |
| 10 | `TestMigrateReport_RefusesADirtyDatabase`, DB (M2) | TRUE | error contains "dirty" | none |
| 11 | `TestMigrateAndVerify`, DB (M2) | TRUE | a case table over a second migration tree | none |
| 12 | `TestValidatePassword` (M3) | TRUE | 8 and 72 pass, 7 and 73 fail, two-, three- and four-byte cases | none |
| 13 | `TestSessionAuth_KeyHeaderWins` (M3) | TRUE | `ApiKey x` and `Bearer x` stop the session; `Basic`, `Guest`, `apikey`, bare `ApiKey` do not | none |
| 14 | `TestRequireMFA_NotPassed_403` (M3) | TRUE | `MFAPassed: false` is 403 | none |
| 15 | `TestSetup_TokenRequiredWhenConfigured`, DB (M3) | TRUE | six wrong tokens are `403 setup_token_invalid`; the right one is 201 | none |
| 16 | `TestLastAdministrator_CannotBeRemoved`, DB (M3) | TRUE | disabled, demoted, deleted: each 400 | none |
| 17 | `TestSetRole_DemotionRevokesKeysOutsideTheRole`, DB (M3) | TRUE | keys in the staff ceiling stay, the rest go | none |
| 18 | `TestOAuthToken_Refusals`, DB (M3) | TRUE | posts to `/api/v1/auth/oauth/token` | none |
| 19 | `TestActorLimit_RefusesThe301stWriteInAMinute` (M3) | TRUE | 300 pass, the next is `429 rate_limited` with `Retry-After` | none |
| 20 | `TestClosedIsTerminal_NoStatusChangeLeavesIt` (M4) | TRUE | staff, admin and `SystemActor`, four targets, `ErrClosed`, no write, no event | none |
| 21 | `TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA` (M4) | TRUE | `ReopenCount` 1, medium to high, `sla_restarted`, two SLA rows | none |
| 22 | `TestClose_BypassesTransitionRules`: "`Close` does not consult the transition rules" (M4) | IMPRECISE | The body closes a New ticket with the system actor's role, which is admin; the transition rule would allow that too. [[adr-0002-close-skips-transition-check]] says the same of this test | Row: `Close` closes a New ticket for the system actor; by itself it does not prove the bypass |
| 23 | `TestInTx_PassesBothStores`: "the ticket store and the audit store share one transaction" (M4) | IMPRECISE | The body asserts only that the callback gets a non-nil ticket store and a non-nil audit store, from a runner built with no channels | Row: the callback is handed a ticket store and an audit store |
| 24 | `TestRepliesFor_RequesterDropsAuthorIDAndNotify` (M4) | TRUE | one row left, keys equal `RequesterReplyKeys`, no `author_id`, no `notify_customer` | none |
| 25 | `TestArchivedRule_NobodyCanFileIntoAnArchivedNode`, DB (M5) | TRUE | staff and administrator credentials, 400 naming the id; an active tree is 201 | none |
| 26 | `TestResolveQueue_GroupNotMemberRefused` (M5) | TRUE | enforced staff and another group is refused under every scope value | none |
| 27 | `TestRoutePolicy_EveryMachineRouteIsListed` (M6) | TRUE | walks `routeOnlyServer`, no database | none |
| 28 | `TestRoutePolicy_StepUpCounts` (M6) | TRUE | 21 always, 3 conditional | none |
| 29 | `TestCapability_EveryRouteHasACap` (M6) | TRUE | both directions | none |
| 30 | `TestParityCallers_AreWhoTheTableDeclares`: 49 callers (M6, Rule 6) | TRUE | `require.Len(t, cs, 49, ...)` | none |
| 31 | `TestRetryFailDelete`, DB (M7) | TRUE | the four things the row lists, in that order | none |
| 32 | `TestWorker_RetriesWithBackoffThenFails` (M7) | TRUE | rescheduled past 20 s, not retried early, failed after `MaxAttempts` | none |
| 33 | `TestCheckOutboxWiring` (M7) | TRUE | four cases | none |
| 34 | `TestGolden_EveryMailIsByteIdenticalWithNoOverride` (M7, Rule 4) | TRUE | `GHD_UPDATE_GOLDEN` writes; otherwise `require.Equal` on the file | none |
| 35 | `TestGolden_CoversEveryTemplate`: exactly 24 (M7, Rule 5) | TRUE | `require.Len(t, files, 24)`; suffixes `_no_tracking` and `_guest` are trimmed | none |
| 36 | 27 golden `.eml` files (Rule 5) | TRUE | recounted: 27 | none |
| 37 | `TestValueLimits_ByFieldType` (M8) | TRUE | 255 and 10,000; number and select are 255 too | none |
| 38 | `TestCheck_OffMeansNoRequestEver` (M8) | TRUE | default and explicit off, zero calls | none |
| 39 | `TestTheme_Valid` (M8) | TRUE | light, dark, device; five other spellings refused | none |
| 40 | `TestRedact_FreeTextAndUndecidedFieldsAreLeftOut` (M8) | TRUE | only `status_id` survives | none |
| 41 | `TestToolsList_PerCaller`: eleven tools, DB (M9) | TRUE | `all` has eleven names | none |
| 42 | `TestHandler_OversizeBodyIs413WithJSONEnvelope` (M9) | TRUE | 413, `request_too_large`, `/mcp` and `/mcp/` | none |
| 43 | `TestProtectMCP_UnauthenticatedSaysUnauthorized`, DB (M9) | TRUE | 401, body has "unauthorized" and not "mfa" | none |
| 44 | `TestOAuthE2E_StaffFlow`: read only first, write gives eleven tools, DB (M9) | TRUE | `DefaultScopes` is `tickets:read`; `require.Len(toolNames, 11)` | none |
| 45 | 61 distinct test names in DESIGN "Tests that define done", each exists (M9) | TRUE | recounted: 61 in that section, 0 missing | none |
| 46 | `TestFrontendCSPServerCopiesTheRealPolicy` (M10) | TRUE | reads `frontend/scripts/csp-server.mjs`, contains `defaultCSP` | none |
| 47 | `TestSPAHandler_CarriesTheSecurityHeaders` (M10) | TRUE | `NewSPAHandler` over a `fstest.MapFS`, no database | none |
| 48 | `TestSPA_RefusesOAuthPaths` (M10) | TRUE | eight paths are 404; `/tickets/1` is the shell | none |
| 49 | The 13 frontend test titles (M10) | TRUE | each title string is in its file; the bodies were not read | none |
| 50 | `TestVersion_IsNotAPlaceholder` (M11) | TRUE | not "dev", not "0.0.0" | none |
| 51 | `TestOpenAPISpec_CoversEveryRoute` (M11) | TRUE | `walkRouter(routeOnlyServer(nil))` against the spec | none |
| 52 | `TestParityMatrix_RESTGoldenIsComplete`, no database (final gate, Rule 7) | TRUE | reads the golden and `parityRestPlan()`; reports missing and stale rows | none |
| 53 | `TestParityMatrix_REST`: the plan but the SSO rows (final gate) | TRUE | `parityRestCheck(t, parityRestRecord(t), false)` | none |
| 54 | `TestParityMatrix_RESTSSO`: with identity providers wired (final gate) | TRUE | `newOIDCHarnessOn`, a fake SAML provider, `parityRestRun(e, true, ...)`. The number "six" was not recounted | none |
| 55 | `TestParityMatrix_MCPOffIsNotFoundForEveryCaller` (final gate) | TRUE | `404:not_found` for the list and every key, every caller | none |
| 56 | `TestParityMatrix_GoldenAgreesWithCapabilityTable` (final gate) | TRUE | flags disagreements; every listed disagreement and every Exception must still be used | none |
| 57 | `TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey` (final gate) | TRUE | `req@other`, every object-checked key, every profile but `mcp_off` | none |
| 58 | `TestParity_RoutePolicyAgreesWithMatrix`: statically and by request (final gate) | TRUE | subtests "static" and "dynamic" | none |
| 59 | Rule 3: `-update-parity` | TRUE | `parity_golden_test.go` line 24: `goflag.Bool("update-parity", false, ...)` | none |
| 60 | Rule 8: the three npm scripts | TRUE | `frontend/package.json` lines 10, 12, 14 | none |
| 61 | DESIGN names: 154 distinct | TRUE | recounted with the same expression: 154 | none |
| 62 | 13 names are prefixes of families | TRUE | recounted: 13 (for example `TestSAMLSignIn_`, `TestTwin`, `TestLeak`) | none |
| 63 | Two names match no test | TRUE | `TestParityHarness_EverySkipIsAKeyWithAReason`, `TestChangePriority_DispatchesNoNotification` | none |
| 64 | Concepts: the DB column and the helpers it names | TRUE | see Recount | none |
| 65 to 70 | `TestTicketStore_TypeCategoryMismatch`, `TestGroupStore_ForeignKeyViolations`, `TestUsersServiceAccountInert_RefusesAWayInOrAdmin`, `TestCreateAPIKey_CapAt25`, `TestStore_DisabledUsersSessionDoesNotLoad`, `TestCookie_CarriesTheConfiguredAttributes`: DB column | TRUE | each opens a database through `testutil` or a package helper that does | none |

## Gaps a rebuilder would have to guess

- Several gates cannot close at their own milestone. See [[rebuild-guide-review]] for the list: `TestRootMux_Paths`, `TestNoPlainTextErrorWriters` and `TestHandleError_MapsSentinelsToStatus` in M1; the two store tests in M2; the reopen tests in M4; `TestRoutePolicy_StepUpCounts` in M6. The note says this only for the parity goldens.
- The note says each gate is "a selection" and gives no rule for the selection. This is stated, so it is not an error.
- `GHD_UPDATE_GOLDEN` has no citation under Configuration. Rule 4 has one.

## Diagram check

The flowchart matches the text: Go tests without a database, then with one, then the two golden sets; the frontend chain beside it.

## DESIGN.md disagreement

Confirmed: DESIGN.md names `TestParityHarness_EverySkipIsAKeyWithAReason` (section "The capability table and the parity matrix (1.3.0)"). No such function exists. The check is the subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks`. `TestChangePriority_DispatchesNoNotification` is in DESIGN "9. Tests" as a replaced test, so it is not a disagreement.

## Required fixes

1. M1 table. Old: `four domain errors and the 500 fall-through; the test's own comment says it does not cover every error `handleError` maps`. New: `sixteen domain errors (ticket, group, auth, plugin, category, sla) and the 500 fall-through; the test's own comment says it does not cover every error `handleError` maps`. Open question 2. Old: `covers four domain errors and the 500 fall-through`. New: `covers sixteen domain errors and the 500 fall-through`.
2. M4 table, `TestClose_BypassesTransitionRules` and `TestInTx_PassesBothStores`: the two rows in claims 22 and 23.
3. Add a sentence under "Gates": a gate test that needs a later milestone closes when that milestone is done; name them.

## Open questions in the note

The first is real. The second is real, with the number corrected.

## What could not be checked

- No test was run. The DB tests need the shared database, which another agent was using.
- The bodies of the 13 frontend tests, and the shell guards named under M11.
- The 133 Go rows whose bodies were not read were checked for existence and for the DB column only.
