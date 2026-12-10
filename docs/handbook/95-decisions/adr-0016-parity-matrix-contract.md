---
title: "ADR-0016: The parity matrix is the test contract for who may call what"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 35d81b6a9055b94482a280c846fa433113b0535e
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
- **Golden files.** `backend/internal/server/testdata/parity/rest.golden` and `mcp.golden` hold the expected class and body keys for each caller and route, committed with no sampling. The REST matrix runs once for the base profile, once for `sso_on` (`paritySSOProfile`) and once for each settings profile. (src: backend/internal/server/parity_rest_test.go#paritySSOProfile) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Classes.** An answer's class is its status with the error code where the code says which answer it is. Any other answer, and any `5xx`, fails the run. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **Skips are recorded.** The harness does not send a key listed in `harnessSkips`. Each skip has a reason. (src: backend/internal/server/parity_bodies_test.go#harnessSkips) Six skipped keys are the single sign-on routes. They run only in the `sso_on` profile, where an identity provider is wired. (src: backend/internal/server/parity_rest_test.go#paritySSOKeys) The other five answer `5xx` because the harness has no mail server, no reputation service, and no plugin upload or uninstall.
- **Skips are checked.** A self-test checks that each skipped key is a real route and that it answers `5xx`. It runs as the subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks`. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)

DESIGN and the comment above `harnessSkips` name the subtest `TestParityHarness_ReadingChecks/EverySkipIsARealKeyThatAnswers5xx`, which is the check that holds the skips. Before bb366a97 (#721) both named `TestParityHarness_EverySkipIsAKeyWithAReason`, which never existed. (src: backend/internal/server/parity_bodies_test.go#harnessSkips)
- **Route and tool coverage.** A route or tool with neither a golden row nor a declared skip fails the run. A golden row with no route also fails. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
- **The golden agrees with the table.** Every row the matrix records is checked against the capability table, door by door. A refused cell may answer only `401`, `403` or `404`. The check reads the live answers, not the golden file. (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable) The file is tied to the live rows by the REST matrix test. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
- **Other guards.** Five more tests hold the matrix to other rules: `TestParityMatrix_KeyAllowLists` (the keys a body may show), `TestParityMatrix_BodyCaps` (the body size limits), `TestParityMatrix_NoCanaryInForbiddenBody` (canary values must not appear in a forbidden answer), `TestParityTwins_ToolAndRESTTwinAgree` (a tool and its REST twin agree) and `TestParity_RoutePolicyAgreesWithMatrix` (the route policy agrees with the matrix). (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_KeyAllowLists) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_BodyCaps) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody) (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)

A new route, tool or caller is not done until the matrix covers it. (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")

**Since then.** The golden files changed with two later pieces of work, and each change shows as a diff a reviewer reads:

- **#730.** `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` answer `403 session_required` to an API key with `settings:read`, where the golden recorded `2xx`. The key's settings dump loses the SSO keys it showed (nine in the golden row). The `add_reply` internal-note rows for a requester on another person's ticket changed from `refused:not_found` to `refused:forbidden` for the MCP tool. REST keeps `not_found`, and the twin test now requires `assign_ticket`, `update_ticket_status` and `add_reply` each to show the declared refusal-order difference, not only the total across tools.
- **#729.** The security-warnings golden rows gained the `secrets_at_rest` keys (`key_id`, `plaintext`, `unreadable`, `unreadable_totp_accounts`).

The whole golden diff since 886631b1 is those rows: 17 MCP `add_reply` rows, two SSO rows, three security-warnings rows and the settings row for the key. The caller list is unchanged in this range. (src: backend/internal/server/parity_harness_test.go#parityCallers) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden)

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
