---
title: "Review: adr-0016-parity-matrix-contract"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0016-parity-matrix-contract

Accuracy review of [[adr-0016-parity-matrix-contract]] at the pinned commit. Zero-tolerance area (parity matrix).

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. Two imprecise statements and one number the ADR declines to state that the code pins.

Counts: 18 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Recounts:

- **Skips**: `harnessSkips` has 11 keys. 6 carry `paritySSOWhy` (OIDC login and callback; SAML login, acs, complete, metadata). 5 others: forgot-password and the email-template test (no SMTP), attachment reputation (no lookup service), plugin upload, plugin uninstall.
- **Callers**: `parityCallers()` returns 49. `TestParityCallers_AreWhoTheTableDeclares` pins it with `require.Len(cs, 49, ...)`. DESIGN says 49.
- **Golden files**: `rest.golden` has 22,677 lines and `mcp.golden` 4,657, the figures DESIGN gives. The ADR states neither.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The harness calls every route and tool for each caller inside a savepoint and compares with the table and two golden files; cited to `TestParityHarness_NothingEscapesTheSavepoint` | Decision, first paragraph | IMPRECISE | That test pins only the savepoint (row counts and the list are unchanged after writing routes). The comparison is pinned by `TestParityMatrix_REST`, `TestParityMatrix_MCPGolden` and the leak guard | Attach the savepoint test to the words "inside a savepoint" and cite the three matrix tests for the rest |
| 2 | Callers list: no credential, guest token, requester and staff sessions in and out of scope, keys, OAuth clients, admin session, half-signed-in, stale-proof, connection tokens | Decision, Callers | TRUE | `parityCallers()`; it also holds three dead-owner or demoted keys the summary leaves out | see gap 1 |
| 3 | "The number of callers is not stated here, because it was not counted." | Decision, Callers | TRUE (as a statement about the note) | The number is 49 and a test pins it | State 49 and cite `TestParityCallers_AreWhoTheTableDeclares` |
| 4 | Golden files hold class and body keys, committed with no sampling | Decision | TRUE | DESIGN, "The cross product is committed, with no sampling" | none |
| 5 | A class is the status with the error code; any other answer and any 5xx fails | Decision | TRUE | DESIGN | none |
| 6 | The harness does not send a key in `harnessSkips`; each skip has a reason | Decision | TRUE | `parityRequest` returns false for a skipped key; map values are the reasons | none |
| 7 | Six skipped keys are the SSO routes, run only in `sso_on` | Decision | TRUE | recount; `paritySSOKeys()` selects by `paritySSOWhy`; `paritySSOProfile = "sso_on"` | none |
| 8 | The other five answer 5xx: no mail server, no reputation service, no plugin upload or uninstall | Decision | TRUE | 503 `email_not_configured` twice, 503 `reputation_unavailable`, 501 `not_implemented` twice | none |
| 9 | The self-test checks each skip is a real route and answers 5xx, as subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks` | Decision | TRUE | `parityHarnessEverySkipIsARealKeyThatAnswers5xx`: key in `RouteCaps`, reason not empty, status at least 500, and every non-skipped key has a request | see gap 2 |
| 10 | A route or tool with neither a golden row nor a skip fails; a golden row with no route fails | Decision | TRUE | DESIGN | none |
| 11 | "Every golden row is checked against the capability table, door by door." | Decision, last bullet | IMPRECISE | `TestParityMatrix_GoldenAgreesWithCapabilityTable` judges the **live** record (`leakLive` is `parityRestRecord`), not the file. DESIGN: "Four checks keep the golden from blessing a leak, and none reads it". The file is tied to the live rows by `TestParityMatrix_REST` | "Every row the matrix records is checked against the capability table, door by door. The check reads the live answers, not the golden file." |
| 12 | A refused cell may answer only 401, 403 or 404 | Decision | TRUE | DESIGN, first of the four checks | none |
| 13 | The matrix runs against a real database | Consequences | TRUE | `newParityEnv` builds on the harness transaction; savepoints | none |
| 14 | `TestParityMatrix_REST` | Tests | TRUE | sends the plan except the SSO rows, compares with `rest.golden` | none |
| 15 | `TestParityMatrix_RESTSSO`: the six SSO routes in `sso_on` | Tests | TRUE | wires the fake OIDC provider and SAML IdP, runs the SSO rows | none |
| 16 | `TestParityMatrix_MCPGolden` | Tests | TRUE | builds the MCP rows, compares with `mcp.golden` | none |
| 17 | The two rejected alternatives | Alternatives rejected | TRUE for "no sampling" (DESIGN). "Testing each surface by hand" is an inference from the audits | Mark the first as inferred, or cite the viewer-layer section where the audits are recorded |
| 18 | Date 2026-11-30, commit d9564d6d; decider not recorded | header | TRUE | `git log`; the commit adds `parity_harness_test.go` | none |

## Gaps

1. The caller list omits the dead and demoted credentials: `disabled_owner_key`, `demoted_owner_key`, `demoted_admin_key`, `req@other`, and the demoted connection. They are how the matrix proves a credential dies with its owner.
2. DESIGN names the skip test `TestParityHarness_EverySkipIsAKeyWithAReason`, and so does the comment above `harnessSkips`. No such test exists; the real one is the subtest the ADR names. The ADR is right and should say DESIGN and the comment are stale, as a question callout.
3. Profiles: DESIGN says eighteen on REST and the MCP set. The ADR mentions `sso_on` only. A rebuilder would not know the matrix runs per settings profile.
4. The other guards (`TestParityMatrix_KeyAllowLists`, `TestParityMatrix_BodyCaps`, `TestParityMatrix_NoCanaryInForbiddenBody`, `TestParityTwins_ToolAndRESTTwinAgree`, `TestParity_RoutePolicyAgreesWithMatrix`) and the canary values are not mentioned.
5. `-update-parity` writes the files even when a guard objects. The "Do not fix" section says to read the diff but not this.

## Diagram check

No diagram in the note.

## Required fixes

1. Move the savepoint citation and add the matrix tests (claim 1).
2. Reword the golden-agrees bullet (claim 11).
3. State 49 callers with its pinning test (claim 3).
4. Add a question callout for the stale test name in DESIGN (gap 2).

## Could not check

- The matrix was not run (rules forbid running the whole server package). Golden row counts are line counts of the files.
- The 253 route keys and 33 tool keys DESIGN gives were not recounted; the ADR does not state them.
