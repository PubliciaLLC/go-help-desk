---
title: "ADR-0016: The parity matrix is the test contract for who may call what"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/parity_*_test.go
  - backend/internal/server/testdata/parity/**
design_sections:
  - The capability table and the parity matrix (1.3.0)
migrations: []
openapi_tags: []
aliases: [ADR-0016, parity matrix]
---
# ADR-0016: The parity matrix is the test contract for who may call what

- **Decision status:** Proposed
- **Date:** 2026-11-30 (the harness first appears in source in commit d9564d6d, "test(parity): the callers, the fixture and its canaries, the savepoint runner, profile switch (H-b step 1)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded.

## Context

The capability table (see [[adr-0015-capability-table]]) says what each persona may do. A table is only a claim until something calls every door and checks the answer. The 1.3.0 audits found rules that only one surface applied, so the check has to cover every surface and every caller. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Decision

A test harness calls every REST route and every MCP tool and variant, once for each caller, inside a savepoint. It compares the class of each answer with the capability table and with two checked-in golden files. The savepoint test pins only the savepoint: after the writes, the row counts and the list are unchanged (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_NothingEscapesTheSavepoint). The comparison is pinned by the REST and MCP matrix tests (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

- **Callers.** The list is built in `parityCallers`. It covers no credential, a guest token, requester and staff sessions in and out of scope, API keys with each scope set, OAuth clients, an administrator session, a half-signed-in session, a stale-proof session, and MCP connection tokens. It also covers dead and demoted credentials, such as `disabled_owner_key`, `demoted_owner_key` and `demoted_admin_key`, which are how the matrix proves a credential dies with its owner. The list holds 53 callers, the 49 of the pre-CC build and the four copy recipients (`cc`, `cc_link`, `cc_link_ro`, `staff@cc`). `TestParityCallers_AreWhoTheTableDeclares` requires exactly 53. (src: backend/internal/server/parity_harness_test.go#parityCallers) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityCallers_AreWhoTheTableDeclares)
- **Golden files.** `backend/internal/server/testdata/parity/rest.golden` and `mcp.golden` hold the expected class and body keys for each caller and route, committed with no sampling. The REST matrix runs once for the base profile, once for `sso_on` (`paritySSOProfile`) and once for each settings profile except `mcp_off`, which only the MCP matrix runs. (src: backend/internal/server/parity_rest_test.go#paritySSOProfile) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Classes.** An answer's class is its status with the error code where the code says which answer it is. Any other answer, and any `5xx`, fails the run. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Skips are recorded.** The harness does not send a key listed in `harnessSkips`. Each skip has a reason. (src: backend/internal/server/parity_bodies_test.go#harnessSkips) Six skipped keys are the single sign-on routes. They run only in the `sso_on` profile, where an identity provider is wired. (src: backend/internal/server/parity_rest_test.go#paritySSOKeys) The other five answer `5xx` because the harness has no mail server, no reputation service, and no plugin upload or uninstall.
- **Skips are checked.** A self-test checks that each skipped key is a real route and that it answers `5xx`. It runs as the subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks`. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)

DESIGN and the comment above `harnessSkips` name the subtest `TestParityHarness_ReadingChecks/EverySkipIsARealKeyThatAnswers5xx`, which is the check that holds the skips. Before bb366a97 (#721) both named `TestParityHarness_EverySkipIsAKeyWithAReason`, which never existed. (src: backend/internal/server/parity_bodies_test.go#harnessSkips)
- **Route and tool coverage.** A route or tool with neither a golden row nor a declared skip fails the run. A golden row with no route also fails. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **The golden agrees with the table.** Every row the matrix records is checked against the capability table, door by door. A refused cell may answer only `401`, `403` or `404`, unless a declared `capability.Exceptions` entry holds for the row. The check reads the live answers, not the golden file. (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable) The file is tied to the live rows by the REST matrix test. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
- **Other guards.** Five more tests hold the matrix to other rules: `TestParityMatrix_KeyAllowLists` (the keys a body may show), `TestParityMatrix_BodyCaps` (the body capabilities: which gated keys and feed entries a body may carry for its caller and settings, and that an allowed body does carry them), `TestParityMatrix_NoCanaryInForbiddenBody` (canary values must not appear in a forbidden answer), `TestParityTwins_ToolAndRESTTwinAgree` (a tool and its REST twin agree) and `TestParity_RoutePolicyAgreesWithMatrix` (the route policy agrees with the matrix). (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_KeyAllowLists) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_BodyCaps) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody) (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)

A new route, tool or caller is not done until the matrix covers it. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

**Size today.** `rest.golden` holds 34,064 rows over 271 keys (218 routes, and 53 keys that are a route with a variant, `route#variant`), 53 callers and 23 profile names; `mcp.golden` holds 5,473 rows over 33 keys (each `tool#variant` is its own key, and `tools/list` is one of them), 53 callers and 23 profile names (counted from the files at this commit, one row to a line; the profile names include `base`). The REST golden has `sso_on` and no `mcp_off`; the MCP golden has `mcp_off` and no `sso_on`. `capability.Profiles` holds 22 profiles: 15 plain settings profiles (`mcp_off` among them), the five copy profiles (`cc_on`, `cc_guest_only`, `cc_uploads_off`, `cc_scope_on`, `cc_off_position`), `connections_on` and `signup_on`. (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/domain/capability/gates_test.go#TestProfiles_CopyProfilesOpenTheirSwitches) A row is five tab-separated fields: route or tool key, caller, profile, class, and the body keys.

**Since then.** The golden files changed with later pieces of work, and each change shows as a diff a reviewer reads:

- **#729.** The security-warnings golden rows gained the `secrets_at_rest` keys (`key_id`, `plaintext`, `unreadable`, `unreadable_totp_accounts`).
- **#730.** `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` answer `403 session_required` to an API key with `settings:read`, where the golden recorded `2xx`. The key's settings dump lost the SSO keys it showed. The `add_reply` internal-note rows for a requester on another person's ticket changed from `refused:not_found` to `refused:forbidden` for the MCP tool. REST keeps `404 not_found`, and the twin test requires `assign_ticket`, `update_ticket_status` and `add_reply` each to show the declared refusal-order difference, not only the total across tools. (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree)
- **#737 (copy recipients).** Four callers joined the list, `cc`, `cc_link`, `cc_link_ro` and `staff@cc`, which took it from 49 to 53. Three profiles came with them (`cc_on`, `cc_guest_only`, `cc_scope_on`); `cc_uploads_off` followed in #739. Each copy is read as the persona its row makes it, per profile. (src: backend/internal/server/parity_harness_test.go#parityCallers) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityCopyCallers_ReadAsTheCopyTheyAre) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityCopyCallers_OutFollowsTheSwitches)
- **#738.** The retired settings keys `attachment_vt_api_key_set` and `attachment_reputation_api_key_set` left the settings rows of the golden, three rows changed.
- **#739.** Every profile that enforces ticket scope now gets the scope coverage, not only `scope_on`: the harness asks `parityScopeEnforced`, which reads the gate `ticket_scope_enforced`, instead of a profile name. The MCP matrix sends the signed-in copies (`cc`, `staff@cc`) every ticket tool where copies are on. Both goldens grew with the `cc_scope_on` and `cc_uploads_off` rows. (src: backend/internal/server/parity_bodies_test.go#parityScopeEnforced) (test: backend/internal/server/parity_mcp_test.go#TestParityMCPCells_CopiesAreSentEveryTicketToolWhereCopiesAreOn)
- **#748 (group archive).** `DELETE /api/v1/admin/groups/{id}` is sent a spare group that no ticket holds, because a group in use answers `409 group_in_use`, which is not the cell's business. The group list rows changed with the new `active` field. (src: backend/internal/server/parity_bodies_test.go#parityExtras)
- **Since 8e0829e9 (the 1.3.0 beta).** The goldens changed again:
  - **#812.** The profile `cc_off_position` joined the five copy profiles: the copy switch on in the guest position Off, where a copy reaches no ticket, signed in or by its link. `staff@cc` reads as a CC only where scope is enforced, copies are on and the position is not Off. One declared disagreement is kept for it, `cc | POST /api/v1/me/cc-link | cc_off_position`: the account's converted link opens nothing and the route answers the generic 404, which the judge cannot tell from a request the route does not accept. It is the one entry in `parityKnownDisagreements`, and it stays while that limit does. (src: backend/internal/server/parity_copies_test.go#parityCopyOutOfReach) (src: backend/internal/server/parity_leakguard_test.go#parityKnownDisagreements)
  - **#603 (staff-only fields).** Two canaries joined `leakCanaries`, a staff-only field's name and its value on the in-scope ticket, so the walk of every route and tool shows neither to a requester, a copy or a guest. The canary set holds 14 entries. (src: backend/internal/server/parity_leakguard_test.go#leakCanaries) (test: backend/internal/server/parity_leakguard_rules_test.go#TestLeakCanaries_WhoMayRead)
  - **S-14 (a key revokes itself).** `DELETE /api/v1/admin/api-keys/{id}` as a key caller's own key asks for no scope, so `parityScopesFor` returns none for that key; the variant `#other_key` still asks for `credentials:write`. (src: backend/internal/server/parity_leakguard_test.go#parityScopesFor)
  - **#818 and #819 (single sign-on).** `PUT /api/v1/admin/users/{id}/domain-exemption` is sent an administrator who is nobody's caller (`spareAdmin`), and `POST /api/v1/auth/saml/relink` has the declared answer `409:saml_relink_not_pending` for every signed-in caller, because the matrix's sessions park no SAML identity. The known REST row for a refused SAML assertion (`403:?` on `POST /api/v1/auth/saml/acs`) is gone: a refused assertion is a redirect now, and `parityKnownRESTRows` is empty. (src: backend/internal/server/parity_bodies_test.go#parityDeclaredAnswers) (src: backend/internal/server/parity_rest_test.go#parityKnownRESTRows) (test: backend/internal/server/parity_rest_test.go#TestParityKnownRESTRow_ExplainsOnlyItsOwnAnswer)

## Consequences

- A new route needs a row in the route policy and a golden row, or the suite fails. Adding a route is more work than before.
- The golden files are large and committed. A change to an answer shows up as a diff in them, which a reviewer can read.
- The matrix runs against a real database. The project's rule against mocking the database applies. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- A skip hides a route from the matrix. The self-test and the reason text are the only check on skips, so a skip that is not needed stays until someone removes it.

## Alternatives rejected

- **Testing each surface by hand.** Inferred, not recorded as considered: the 1.3.0 audits found gaps in rules that only one surface applied. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Sampling the callers or the routes.** The specification says the cross product is committed with no sampling. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

## Code that enforces it

- The callers: (src: backend/internal/server/parity_harness_test.go#parityCallers).
- The declared skips: (src: backend/internal/server/parity_bodies_test.go#harnessSkips), (src: backend/internal/server/parity_rest_test.go#paritySSOKeys).
- The skip self-test: (src: backend/internal/server/parity_harness_selftest_test.go#parityHarnessEverySkipIsARealKeyThatAnswers5xx).
- The golden files, which the tests read: `backend/internal/server/testdata/parity/rest.golden` and `backend/internal/server/testdata/parity/mcp.golden`. The regenerate switch is `-update-parity` (`updateParity`).

## Tests that pin it

- `backend/internal/server/parity_rest_test.go#TestParityMatrix_REST`: every REST route for every caller, against the golden file.
- `backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTSSO`: the six single sign-on routes, in the `sso_on` profile.
- `backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden`: every MCP tool and variant for every caller, against the golden file.
- `backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable`: the golden rows against the capability table.
- `backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks`: the harness's own checks, including the skip self-test.

## Do not "fix"

Do not add a route, tool or caller without a golden row. Do not add a skip without a reason that names the real cause. Do not replace the database with fakes in the matrix. Do not regenerate a golden file to match a new answer without reading the diff first. `-update-parity` rewrites the golden and returns before the comparison. The guard tests are separate tests and still run, but nothing stops a golden diff from being accepted without a reader.

## What would reverse it

A decision to test only the handlers, without the cross product, would reverse it. So would dropping the golden files in favour of assertions written by hand. Either needs a new ADR that supersedes this one.

## Sources

- (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- (src: backend/internal/server/parity_bodies_test.go#harnessSkips)
- (src: backend/internal/server/parity_harness_test.go#parityCallers)
- (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
- (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden)
- (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable)
- (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)
