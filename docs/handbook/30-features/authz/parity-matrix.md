---
title: Parity matrix
type: chapter
area: features
owner_area: security
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/server/parity_*_test.go
  - backend/internal/server/mcp_list_parity_test.go
  - backend/internal/server/testdata/parity/**
design_sections:
  - The capability table and the parity matrix (1.3.0)
migrations: []
openapi_tags: []
aliases: [parity matrix, parity tests, golden files]
---
# Parity matrix

The parity matrix is the test contract for who may call what. A harness in `backend/internal/server`
sends every REST route and every MCP tool, as each of a fixed list of callers, in each settings profile
that can change the answer, inside a database savepoint. It records the class of each answer and the keys
of its body in two committed golden files, and a set of guards holds every live answer to the
[[capability-table]], to the route policy, to planted canary values and to each tool's REST twin. It is
test code only: nothing in it runs in production. Developers and reviewers use it; the decision to work
this way is [[adr-0016-parity-matrix-contract]].

**Spec:** `DESIGN.md`, section "The capability table and the parity matrix (1.3.0)". This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the callers, the fixture and its canaries, the savepoint runner, the profiles, the REST and MCP plans,
the golden file format and classes, the declared skips and known rows, the guards, how to regenerate and how
to add a route or tool.
Out: the table, its cells, `RouteCaps`, `Exceptions`, `Quirks`, `Twins` and gates ([[capability-table]]);
how a request's caller is built ([[viewer-layer]]); the route policy table ([[adr-0017-route-policy-table]]);
how the test suites are run in general ([[parity-harness]], [[backend-integration-tests]]).

## Concepts

- **Caller**: one column of the matrix: a credential of a given kind, persona and scope set. [[glossary#Persona]]
- **Key**: a `RouteCaps` key (`"METHOD /path"` or `"METHOD /path#variant"`) on REST; a tool with its variant (`create_ticket#item`) or `tools/list` on MCP. [[glossary#Door]]
- **Profile**: a named set of settings values (`capability.Profiles`), or `base` (nothing changed), or `sso_on` (a server state with an identity provider wired).
- **Class**: the answer's category: `2xx`, `3xx`, `<status>:<error code>`, or on MCP `ok` and `refused:<kind>`.
- **Golden file**: the committed record of every row's class and body keys. [[glossary#Golden file]]
- **Canary**: a value planted in the fixture that only some callers may read. [[glossary#Parity matrix]]

## Data

The matrix writes no table that outlives a row: every row runs between `SAVEPOINT` and
`ROLLBACK TO SAVEPOINT` on the harness transaction, and the fixture itself is inside that transaction.
It reads and writes, inside the savepoint, whatever the route under test touches, and it flips
`settings` rows through `admin.Service.SetRaw` for each profile ([[data-instance-and-misc]]). Rate-limit
counters ([[data-instance-and-misc#rate_limit_counters]]) are written inside the same transaction, so the
savepoint takes them back too.

## Rules

Counts below were taken at the commit in `verified_at` by the methods in [[parity-matrix#Open questions]] ("How the counts
were taken").

1. The callers are the 53 entries of `parityCallers`, in a fixed order: `anon`, `guest`, `req`, `req@other`, `oauth_user_role`, `staff`, `staff@out`, four `staff_key:<scope>` (`tickets:read`, `tickets:write`, `groups:read`, `requester_search:read`), `staff_key:none`, `staff_key:wildcard` (`{"*"}`), `staff_key:malformed`, `oauth` (staff service user), `admin`, one `admin_key:<scope>` for each of the 22 scopes `auth.All()` returns, and `admin_key:none` (23 `admin_key:` callers in all), `admin_stale`, `half`, `disabled_owner_key`, `demoted_owner_key`, `demoted_admin_key`, and five connection tokens `req_oauth/read`, `req_oauth/write`, `req_oauth/staff`, `req_oauth/admin`, `req_oauth/demoted`, and the four copy recipients `cc`, `cc_link`, `cc_link_ro` and `staff@cc`. A test fails unless there are exactly 53, ids are unique, and there is one `admin_key:` caller per catalogue scope plus `none`. (src: backend/internal/server/parity_harness_test.go#parityCallers) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityCallers_AreWhoTheTableDeclares) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
2. Each caller carries the persona whose column it is read against, whether it is a machine credential, and a `Kind` that `parityEnv.mint` knows how to make: `none`, `guest`, `session`, `stale_session` (proof twenty minutes old), `half_session` (owes the second factor, pending for 24 hours so it does not expire mid-run), `key`, `oauth`, `disabled_key`, `demoted_key`, `demoted_admin_key`, `connection`, `demoted_connection`, `cc_account`, `cc_link`, `staff_copy`. `mint` fails the test on a kind it does not know. The half session is an administrator's session read as the requester column. (src: backend/internal/server/parity_harness_test.go#parityEnv.mint) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)
3. `staff@out` is sent to a ticket outside the staff member's groups, and `req@other` to a ticket another requester reported; `oauth_user_role` is its own account and is sent to tickets it reported. (src: backend/internal/server/parity_harness_test.go#parityCaller) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)
4. The fixture is built once per environment, inside the harness transaction: a category tree whose item name is a canary, two groups (one covering the staff member, one empty), a second requester named `Canary Otherperson`, in-scope, out-of-scope, Closed and link-target tickets, an internal note, three custom fields assigned at category, type and item level with a hidden value on the item field, an attachment, links (one to the out-of-scope ticket), a guest ticket and token, a webhook whose URL carries a canary, a tag, a canned response, an SLA policy, a status, a logo and an icon. (src: backend/internal/server/parity_harness_test.go#newParityFixture) (src: backend/internal/server/parity_harness_test.go#canaryHidden)
5. Every row runs between `SAVEPOINT parity_row` and `ROLLBACK TO SAVEPOINT parity_row`, so nothing a route writes to the database survives it and a failed statement does not poison the next row. What a route writes to the attachments directory is restored from a snapshot after every row, and the rows that needed it are listed. (src: backend/internal/server/parity_harness_test.go#parityEnv.savepointed) (src: backend/internal/server/parity_harness_test.go#parityEnv.row) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_NothingEscapesTheSavepoint) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_WhatARouteWritesToDiskIsPutBack) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ANormalRunLeavesEveryTableAsItWas)
6. A run fails with a message rather than recording wrong rows once it has run longer than `auth.RecentAuthWindow` less 30 seconds since the credentials were minted, because the sessions' fresh proof would expire and step-up routes would answer `403 reauth_required`. (src: backend/internal/server/parity_harness_test.go#parityProofLife) (src: backend/internal/server/parity_harness_test.go#parityEnv.savepointed)
7. A profile is applied by writing its settings through `admin.Service.SetRaw` inside `SAVEPOINT parity_profile` and rolled back afterwards; `base` changes nothing. The settings profiles are the 21 entries of `capability.Profiles`: `scope_on`, `available_staff`, `guests_on`, `guests_attach`, `guests_types_items`, `users_items`, `mcp_off`, `sla_on`, `reopen_staff`, `reopen_admin`, `history_on`, `follow_audit_on`, `staff_keys_on`, `audit_mask_admin_log`, `audit_mask_ticket_log`, `cc_on`, `cc_guest_only`, `cc_uploads_off`, `cc_scope_on`, `connections_on`, `signup_on`. (src: backend/internal/server/parity_harness_test.go#parityEnv.withProfile) (src: backend/internal/domain/capability/routes.go#Profiles) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ProfilesAreAppliedAndPutBack)
8. The environment turns off the consent page's per-address limit and keeps the harness default of no per-account limit and no credential throttle, because a rate-limit answer is not a matrix row. Every other limiter stays on: it is built on the harness transaction's store, so a savepoint takes its count back (the OAuth limits, and the fixed budgets of guest uploads, refusals, resends, on-behalf filing, password-reset mail and template tests). (src: backend/internal/server/parity_harness_test.go#newParityEnv) (test: backend/internal/server/request_policy_test.go#TestActorLimit_HarnessDefaultIsOff)
9. The REST plan sends, in `base`, every caller every `RouteCaps` key that `harnessSkips` does not hold: 53 callers by 260 keys. In each settings profile except `mcp_off` it sends a selection: the keys whose door, variant or body capability has a gate the profile flips or touches for the caller's persona (for `anon`, also the guest column's), the keys an Exception holds for only in that profile, every `GET` key for the requester class (`anon`, `guest`, `req`, `oauth_user_role`), in every profile that enforces ticket scope (`scope_on`, `cc_scope_on`) every key that reads tickets, for `staff@out` the keys under a ticket in those profiles only, and for `req@other` the keys under a ticket in every profile. Connection-token callers send REST only in `base` and `sso_on`. (src: backend/internal/server/parity_rest_test.go#parityRestPlan) (src: backend/internal/server/parity_rest_test.go#parityProfileSelection) (src: backend/internal/server/parity_rest_test.go#parityProfileKeys) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTPlanShape)
10. `harnessSkips` holds 11 keys, each with its reason: the six single sign-on routes (OIDC login and callback, SAML login, ACS, complete, metadata), which run only in `sso_on`, and five that answer a 5xx in the harness: `POST /api/v1/auth/forgot-password` and `POST /api/v1/admin/email-templates/{name}/test` (no SMTP), `POST /api/v1/tickets/{id}/attachments/{attachId}/reputation` (no lookup service), `POST /api/v1/admin/plugins` and `DELETE /api/v1/admin/plugins/{id}` (501 not built). A self-test sends each skipped key as the administrator and fails unless it is a real `RouteCaps` key that answers 5xx, and fails if any key not skipped has no request. (src: backend/internal/server/parity_bodies_test.go#harnessSkips) (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)
11. The `sso_on` rows (53 callers by the six single sign-on keys) run last, on an environment of their own, with the fake OIDC provider wired and SAML loaded through `PUT /api/v1/admin/saml`, because the provider lives in server memory that no savepoint takes back. (src: backend/internal/server/parity_rest_test.go#paritySSOKeys) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTSSO)
12. Some keys need the database arranged inside their own savepoint before the request: a guest follow-up needs the guest ticket Closed, `#second` makes a first follow-up in the row, `#expired` makes the ticket Resolved 400 days ago, the guest `#closed` closes the guest ticket. (src: backend/internal/server/parity_rest_test.go#parityArrange)
13. A REST answer's class is `2xx`, `3xx` or `5xx` by status; `413`, `415` and `429` by status alone; and for `400`, `401`, `403`, `404`, `405`, `409` and `422` the status joined to the error envelope's code (`403:forbidden`). Any other answer, or one of those statuses without an envelope code, is `<status>:?` and reported as unclassifiable. (src: backend/internal/server/parity_golden_test.go#parityClassify) (test: backend/internal/server/parity_harness_pure_test.go#TestParityClassify)
14. A row's keys are the body's JSON key paths to depth two, sorted and joined by commas: `-` for no body, `bytes` for a body that is not JSON, `[]` for a top-level list of scalars, `<id>` in place of a map key that is a UUID, and a `~` suffix on a key whose value is MCP's `{"untrusted_text": ...}` wrapper. (src: backend/internal/server/parity_golden_test.go#parityKeys) (test: backend/internal/server/parity_harness_pure_test.go#TestParityKeys)
15. A golden file is tab-separated, five fields a line (key, caller, profile, class, keys), sorted, with no row twice; the reader refuses anything else, and the writer refuses an empty field or one holding a tab or newline and writes through a temporary file renamed into place. (src: backend/internal/server/parity_golden_test.go#readParityGolden) (src: backend/internal/server/parity_golden_test.go#writeParityGolden) (test: backend/internal/server/parity_harness_pure_test.go#TestParityGolden_ReadRefusesWhatItCannotTrust) (test: backend/internal/server/parity_harness_pure_test.go#TestParityGolden_WriteIsAtomicAndLeavesNoTemp)
16. `rest.golden` must hold exactly one row for every cell of the plan and no other row; this is checked without sending a request. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTGoldenIsComplete) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
17. The REST matrix sends the plan once (`parityRestRecord`, shared by the tests in the package), compares the rows with `rest.golden`, and fails on any difference, printing `+`, `-` and `~` lines. The `sso_on` part is compared by its own test. (src: backend/internal/server/parity_rest_test.go#parityRestCheck) (src: backend/internal/server/parity_golden_test.go#diffParityRows) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTSSO)
18. Every live REST row is judged against the table by `parityJudge`, in this order: an unclassifiable class or a `5xx` fails; on a guest route, a caller that is neither guest nor anonymous may get only `404:not_found` or a 401; an anonymous or guest caller on a session or machine route gets a 401 (except the three catalogue routes); a dead credential and every connection token get a 401 on every non-public route; the half session gets `403:mfa_required` except on the ten routes `leakHalfAdmitted` lists and on the routes of class public or guest, which read no session; a key without the route's scope gets `403:insufficient_scope`, `403:forbidden` or a 401; a machine credential on a session route gets one of the router's refusals; a caller who cannot open the ticket under `/tickets/{id}` gets the out-of-reach answer; only then is the cell read (refused, closed gate, session only, open). On a public route named in `capability.AnonymousAs` (the guest form and the guest field lookup) every caller is read as the Guest column, signed in or not: the route builds no viewer from the caller's credential. In `TestParityMatrix_REST` the half caller is judged by `parityHalfAnswer` instead of `parityJudge` (`parityRestJudge`). (src: backend/internal/server/parity_leakguard_test.go#parityJudge) (test: backend/internal/server/parity_leakguard_rules_test.go#TestParityJudge_AHalfSession) (test: backend/internal/server/parity_leakguard_unit_test.go#TestParityGuard)
19. Against the cell: a refused cell may answer only `401`, `403` or `404`; a closed gated cell only `403:forbidden`; a session-only cell answers a machine credential `403:session_required`, `403:forbidden`, `403:insufficient_scope` or a 401; an open cell never answers `401:unauthorized` or `403:forbidden`, and its 400, 404, 409, 415 and 422 answers go to the body-fault rule; any other 4xx on an open cell needs an Exception, except `403:reauth_required`, which is the router's own, and a 401 whose code is not `unauthorized` (a sign-in route's own answer, such as `401:invalid_credentials`), which the judge lets through. An Exception whose condition holds in the run adds its class and never removes one. (src: backend/internal/server/parity_leakguard_test.go#parityJudge) (src: backend/internal/server/parity_leakguard_test.go#parityRouterOwn) (test: backend/internal/server/parity_leakguard_rules_test.go#TestParityJudge_A401IsAStatus) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable) (spec: DESIGN.md, section "The capability table and the parity matrix (1.3.0)")
20. Every Exception must be exercised by some row and needed by some row, unless it is listed in `parityUnexercised` with a reason; seven are listed (five of the CC column, which has no caller, four of them because a copy is read as a requester on a route that is not a ticket's and one because the only stale session is the administrator's; and two step-up Exceptions of requester and staff sessions, for the same stale-session reason). A listed Exception that a row does exercise fails, and so does a listed name that is no Exception. `parityKnownDisagreements` and `parityKnownLeaks` are empty maps and are checked both ways. (src: backend/internal/server/parity_leakguard_test.go#parityUnexercised) (src: backend/internal/server/parity_leakguard_test.go#parityKnownDisagreements) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable)
21. A known REST row explains one answer of one route in one profile for one class of caller: the only entry is `POST /api/v1/auth/saml/acs` in `sso_on`, every caller, `403:?` (the SAML library's own `text/plain` "Forbidden"), and a test fails if it stops happening or if any caller it covers answers anything else. (src: backend/internal/server/parity_rest_test.go#parityKnownRESTRows) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTKnownRowsStillHappen) (test: backend/internal/server/parity_rest_test.go#TestParityKnownRESTRow_ExplainsOnlyItsOwnAnswer)
22. The canary guard searches the whole body of every row for each of ten canary values (a hidden field value, an internal note, the out-of-scope ticket's id, another requester's name, an item name, a webhook URL path, two custom field names, an archived type and an archived item) and fails where the caller may not read it, unless the body is an error that only echoes the caller's own path or request; the converse pins in `leakPins` must each carry their canary. (src: backend/internal/server/parity_leakguard_test.go#leakCanaries) (src: backend/internal/server/parity_leakguard_test.go#leakPins) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody) (test: backend/internal/server/parity_leakguard_rules_test.go#TestLeakCanaries_WhoMayRead)
23. Every JSON `2xx` body of an anonymous, guest or requester-class caller is held to the per-shape key allow-lists (ticket, reply, attachment, field value, `/me`), and the test fails if fewer than 301 such bodies were looked at or a pinned shape was never seen. (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_KeyAllowLists) (test: backend/internal/server/parity_leakguard_rules_test.go#TestLeakAllowListCheck_FieldValuesAndMe)
24. The body-capability guard holds what an answer carries, not its status: a `credential_id` key only in `GET /api/v1/admin/audit` to an administrator; `via` and `credential_kind` only to staff and administrators; the ticket audit and history feeds only to staff and administrators, with entry keys on fixed lists; the audit diff (`before`/`after`) and follow entries only where `staff_can_view_ticket_change_history` and `staff_can_view_follow_audit` open them for staff (always for administrators); and the converse rows must carry them. (src: backend/internal/server/parity_leakguard_test.go#leakBodyCapProblems) (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_BodyCaps)
25. The MCP plan sends, in `base` and in `mcp_off`, all 53 callers every tool key and `tools/list` (33 keys); in each other settings profile the read keys of `anon`, `guest`, `req` and `oauth_user_role`, the profile's sensitive keys (`mcpSensitive`) to seven callers (`staff`, `staff@out`, `oauth`, `staff_key:tickets:read`, `staff_key:tickets:write`, `admin`, `demoted_admin_key`; `mcpProfileCallers` also lists `req` and `oauth_user_role`, and the loop skips them because they are requester-class callers), every tool naming a ticket to `req@other`, and to the copy recipients `cc` and `staff@cc` where `ticket_cc_enabled` is open (`mcpCopyCallers`), and in `connections_on` every key to the five connection tokens. MCP does not run `sso_on`. (src: backend/internal/server/parity_mcp_test.go#mcpCells) (src: backend/internal/server/parity_mcp_test.go#mcpSensitive) (src: backend/internal/server/parity_mcp_test.go#parityMCPRows) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGoldenIsComplete)
26. Each MCP row is one `tools/call` (or `tools/list`) posted to `/mcp` through the real `ProtectMCP` chain and the Streamable HTTP handler, in process, in a savepoint. Its class is `ok`, `refused:<kind>` from the refusal sentence, or the HTTP class when the chain refused before any tool ran (`401:unauthorized`, `403:mfa_required`, `404:not_found`). A `5xx`, a JSON-RPC error, a fault sentence or an unclassified sentence fails the run. (src: backend/internal/server/parity_mcp_test.go#readMCP) (src: backend/internal/server/parity_mcp_test.go#mcpRefusalClass) (test: backend/internal/server/parity_mcp_test.go#TestMCPRefusalClass) (test: backend/internal/server/parity_mcp_test.go#TestMCPRefusalClass_EverySentenceOfTheSourceIsClassified)
27. Every MCP row is judged by `mcpGuard` (mcp_off is `404:not_found` for everybody; a dead credential `401`; the half session `403:mfa_required`; a machine credential without the tool's scope `refused:scope` first, then an unknown argument; then a caller who cannot open a ticket that the tool names gets `refused:not_found`, unless the cell refuses the persona; then the cell of the twin's door; `tools/list` must be `ok` for a live caller, and any HTTP class to a live caller fails) and checked for canaries, and `mcp.golden` is compared like the REST file. (src: backend/internal/server/parity_mcp_test.go#mcpGuard) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) (test: backend/internal/server/parity_mcp_test.go#TestMCPGuard)
28. `tools/list` is held to hand-written counts per caller: a requester session 9 tools, staff and administrator sessions 11, a machine credential without `tickets:read` 0, a requester machine credential 6 with read and 9 with write, any other machine credential 6 with read and 11 with write; dead credentials `401`, the half session `403:mfa_required`; connection tokens are served only in `connections_on`. (src: backend/internal/server/parity_mcp_test.go#mcpExpectedList) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPToolsListPerCaller)
29. `mcp_off` answers `404:not_found` to every caller for `tools/list` and every key, and that gate is the same setting (`mcp_enabled`) the server reads. (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPOffIsNotFoundForEveryCaller) (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPUseIsTheSwitchTheServerReads)
30. Each MCP tool answer is compared with its REST twin's for the same caller, from the same state, in `base` and every settings profile but `mcp_off`, and only for the cells `mcpCells` names and the callers `twinCaller` admits (no caller of kind `none`, `guest`, `disabled_key`, `demoted_key`, `half_session`, `cc_link`, `connection` or `demoted_connection`): the same decision, and when both answer, the same values after flattening, except the differences the `Twin` declares and the test maps to paths; every declared difference must excuse something. The refusal order is one such difference for `assign_ticket`, `update_ticket_status` and `add_reply`, and the test fails when any of the three never shows it (`require.Positive` per tool). On `add_reply` with `internal` true from `req@other`, MCP answers `refused:forbidden` (the capability is asked before the ticket) and REST `404:not_found` (the ticket is looked up first); the MCP golden records that row. (src: backend/internal/server/parity_twins_test.go#twinProfiles) (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree) (test: backend/internal/server/parity_twins_test.go#TestParityTwins_EveryDeclaredDifferenceIsAccountedFor)
31. `TestParity_RoutePolicyAgreesWithMatrix` holds `routePolicy` to the table statically (every row has a `RouteCaps` entry, session rows admit no machine credential, machine rows ask a key for a scope except `GET /api/v1/me`) and dynamically by sending rows to the machine callers plus five extra credentials it mints itself (`rp:user_read`, `rp:oauth_groups`, `rp:users_write`, `rp:settings_write`, `rp:redeliver`), which get no golden rows. Under `-race` it samples the `admin_key:<scope>` callers. It pins at 22 the session rows whose group scope no mintable key holds. (src: backend/internal/server/parity_routepolicy_test.go#rpRun.sampleCallers) (src: backend/internal/server/parity_routepolicy_norace_test.go#rpRace) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)
32. Answers the red team found and no class could show are pinned in words, so that a regenerated golden cannot bless a regression: link targets out of scope, writes to Closed and expired tickets, the one follow-up, a wrong client secret, and `req@other` being not found. (src: backend/internal/server/parity_gaps_test.go#parityAnswerPins) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers) (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey)
33. Writes whose cell is "accepted and ignored" or "applied in part and warned" are probed: after a `2xx`, the stored result is read inside the row's savepoint and held to what the cell says. (src: backend/internal/server/parity_probes_test.go#parityProbes) (test: backend/internal/server/parity_probes_test.go#TestParityMatrix_IgnoredWritesAreIgnored)
34. `-update-parity` rewrites the golden files from what the server answered and returns before the golden comparison; the guards are separate tests that read the live record, not the file, so a regenerated file is not a passing one. (src: backend/internal/server/parity_golden_test.go#updateParity) (src: backend/internal/server/parity_rest_test.go#parityRestCheck) (doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)")

## Edge cases

1. A caller added to `parityCallers` with a `Kind` the harness cannot mint: the environment fails at once instead of recording 401 rows. (src: backend/internal/server/parity_harness_test.go#parityEnv.mint)
   > [!question] No test pins this.
2. A golden file edited by hand so that it is unsorted, has a duplicate row, or a line with four or six fields: reading it fails. (test: backend/internal/server/parity_harness_pure_test.go#TestParityGolden_ReadRefusesWhatItCannotTrust)
3. A route that answers `5xx` in the harness and is not in `harnessSkips`, or an answer with no class (`404:?`): the judge fails the row whatever the cell says. (test: backend/internal/server/parity_leakguard_unit_test.go#TestParityGuard) (src: backend/internal/server/parity_leakguard_test.go#parityJudge)
4. A skipped key that starts answering below 500: the skip self-test fails. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)
5. A route that writes a file (logo delete, attachment upload): the file is put back after the row and the key is listed. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_WhatARouteWritesToDiskIsPutBack)
6. A logout inside a row: the session still works in the next row. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_NothingEscapesTheSavepoint)
7. Turning on MFA with every role in `mfa_enforced_roles` and `passkey_required_roles`: no row changes for five callers (`anon`, `req`, `staff`, `admin`, `half`) over the keys under `/auth/`, `/me`, `/admin/settings` and the history and audit routes, in `base`, so neither setting has a profile; a control setting (the audit mask) must change some row or the comparison is called blind. (test: backend/internal/server/parity_gaps_test.go#TestParityProfiles_MFAAndPasskeyRolesChangeNothingTheMatrixSees)
8. The same tool over the SSE transport: for seven callers, every key and `tools/list` answer the same class and keys as over Streamable HTTP. (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPOverSSEAnswersAsOverStreamableHTTP)
9. A route body with an undeclared member answers `400:unknown_field` (or the route's own code for map bodies), a `text/plain` body answers `415`, and the three optional-body routes accept no body. (test: backend/internal/server/parity_rest_test.go#TestParityBodies_StrictJSON)
10. An open cell that answers a 400, 404, 409, 415 or 422 not declared in `parityDeclaredAnswers` or an Exception: a body fault, which fails. (test: backend/internal/server/parity_rest_test.go#TestParityBodyFault) (test: backend/internal/server/parity_rest_test.go#TestParityBodies_NoYesCellAnswersABodyFault)

## Flows

```mermaid
sequenceDiagram
    participant T as TestParityMatrix_REST
    participant E as newParityEnv
    participant P as parityRestRun
    participant S as Server (h.srv)
    participant J as parityRestJudge
    participant G as rest.golden
    T->>E: build harness tx, fixture, 53 credentials
    T->>P: plan without sso_on rows
    loop each profile in plan order
        P->>P: SAVEPOINT parity_profile, SetRaw settings
        loop each planned cell
            P->>P: SAVEPOINT parity_row (arrange if declared)
            P->>S: ServeHTTP(request with caller credential)
            S-->>P: status, content type, body
            P->>P: probe stored result (if declared), ROLLBACK, restore disk
        end
        P->>P: ROLLBACK TO parity_profile
    end
    T->>J: judge every row against the table
    J-->>T: flagged rows (fail unless known)
    T->>G: compare rows (or write with -update-parity)
```

The REST matrix's order, from the plan to the golden. The other guard tests read the same shared record.
(src: backend/internal/server/parity_rest_test.go#parityRestRun) (src: backend/internal/server/parity_rest_test.go#parityRestCheck)

## Interfaces

### REST

Not applicable: the matrix calls every route; it adds none. The routes and their callers are
[[route-map]] and [[capability-table]].

### MCP tools

Not applicable: the matrix calls every tool and `tools/list` through `/mcp`; the tools are [[mcp-tools]].

### UI

Not applicable: test code.

### Commands

- Full run (both packages, no `-run`): `./scripts/test-db.sh test ./internal/server/ ./internal/domain/capability/`. Without `TEST_DATABASE_URL` the database tests skip and the run still says `ok`.
- Regenerate: `./scripts/test-db.sh test ./internal/server/ -run 'TestParityMatrix' -update-parity`, then rerun without the flag and read `git diff backend/internal/server/testdata/parity/`.
- A narrowed `-run 'TestParity|TestCapability'` misses `TestLeak*`, `TestTwin*` and `TestMCPRefusalClass*`, which are part of the guards.
(doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)")

## Configuration

- `TEST_DATABASE_URL` (test only): the matrix needs Postgres and skips without it. (src: backend/internal/testutil/testdb.go#NewDB)
- `-update-parity` (a `go test` flag registered in package `server_test`). (src: backend/internal/server/parity_golden_test.go#updateParity)
- The profiles flip the settings keys `ticket_scope_enforced`, `available_queue_roles`, `guest_submission_enabled`, `guest_attachments_enabled`, `guests_show_types`, `guests_show_items`, `users_show_items`, `mcp_enabled`, `sla_enabled`, `closed_reopen_policy`, `staff_can_view_ticket_change_history`, `staff_can_view_follow_audit`, `staff_can_create_api_keys`, `audit_mask_requester_names`, `mcp_connections_enabled`, `open_registration_enabled`, `self_signup_enabled`, `ticket_cc_enabled`, `guest_cc_enabled` (19 keys, [[settings-keys]]). (src: backend/internal/domain/capability/routes.go#Profiles)

## Events and audit

Not applicable: rows may write audit entries and outbox rows, and every one is rolled back with its savepoint.

## Security notes

- The matrix is the control that catches a door widened on one surface: a REST route and its MCP twin, a profile that opens a gate, or a body that carries a field it should not. It cannot see a leak in a field it has no canary or allow-list for, and the CC column has no caller (#696). ([[capability-table#Open questions]])
- The guards read the live answers, never the golden file, so regenerating cannot make a leak pass; only reading the diff catches a changed answer that the table still allows. ([[adr-0016-parity-matrix-contract]])
- Rate limits are off or rolled back inside the harness, so the matrix says nothing about them; [[rate-limits]] has their own tests.

## Tests that pin it

- `backend/internal/server/parity_harness_selftest_test.go#TestParityCallers_AreWhoTheTableDeclares`: exactly 53 callers, one admin key per scope plus none, personas.
- `backend/internal/server/parity_rest_test.go#TestParityMatrix_REST`, `#TestParityMatrix_RESTSSO`: the live REST matrix against `rest.golden`.
- `backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTGoldenIsComplete`, `#TestParityMatrix_RESTPlanShape`: the plan and the file agree, no request sent.
- `backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden`, `#TestParityMatrix_MCPGoldenIsComplete`: the live MCP matrix against `mcp.golden`.
- `backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable`, `#TestParityMatrix_NoCanaryInForbiddenBody`, `#TestParityMatrix_KeyAllowLists`, `#TestParityMatrix_BodyCaps`: the four leak guards.
- `backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree`: tool against twin.
- `backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix`: route policy against table and router.
- `backend/internal/server/parity_gaps_test.go#TestParityMatrix_PinnedAnswers`: answers pinned in words.
- `backend/internal/server/mcp_list_parity_test.go#TestMCP_ListTickets_AgreesWithRESTOnTypeItemStatusTimeAndReplies`: the list tool's filters against REST on a richer fixture.

## Rebuild checklist

- [x] C1 tables: none of its own; savepoints over every table; settings via `SetRaw` ([[data-instance-and-misc]])
- [x] C2 routes: n/a, the matrix calls every route ([[route-map]])
- [x] C3 MCP twins: rule 30; the twins themselves are in [[capability-table]]
- [x] C4 settings keys: Configuration lists the 19 keys the profiles flip
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit: n/a (rolled back)
- [x] C7 UI: n/a
- [x] C8 pinning tests named
- [x] C9 ADRs: [[adr-0016-parity-matrix-contract]], [[adr-0015-capability-table]], [[adr-0017-route-policy-table]]
- [x] C10 open questions flagged
- [x] C11 facts stated here
- [ ] Feature-specific, how to add a route or tool: (1) `routePolicy` row as `TestRoutePolicy_EveryMachineRouteIsListed` prints it; (2) `RouteCaps` line as `TestCapability_EveryRouteHasACap` prints it; (3) a body in `parityBodies` and any new path parameter in `parityParam`; (4) the route in `docs/api/openapi.yaml`; (5) regenerate with `-update-parity`, rerun without it; (6) read the diff: a route no setting gates adds one REST row per caller (53 callers), and a new `GET` route adds more: `anon`, `guest`, `req` and `oauth_user_role` (the requester class, `parityRequesterClass`) send every `GET` key in each of the 20 REST settings profiles as well, and no other caller gets a row for a route that is not under `/api/v1/tickets/{id}` and that no setting gates. The pre-CC figure was 113 (49 + 4 × 16); by the same rule the CC build's is 133 (53 + 4 × 20), derived from the code and not run. See CONTRIBUTING.md step 6. A new tool also needs a `mcpKeys` entry with its twin, the literal counts in `mcpExpectedList` and the other count tests, and a `Twin`. The full step list is in [[capability-table#Adding a capability, a route or a tool]].

## Open questions

**How the counts were taken** (re-taken on the beta guards branch, `test/beta-guards`; the golden figures are from `backend/internal/server/testdata/parity/`, the rest from the source):

- 53 callers: `cut -f2 rest.golden | sort -u | wc -l` and the same on `mcp.golden` both give 53. `TestParityCallers_AreWhoTheTableDeclares` (no database needed) passed; it asserts `require.Len(t, cs, 53)`.
- 109 capabilities (`len(table)`), 94 Exceptions, 1 Quirk, 11 Twins, 271 `RouteCaps` keys (218 routes, 53 variants), 21 `Profiles`, 11 `ToolCaps`: printed by a throwaway test in package `capability`, deleted after the run. `grep -cE '^\s+[A-Za-z]+\s+Cap = "' caps.go` gives 109.
- `rest.golden`: 32,962 lines (`wc -l`), all five fields (`awk -F'\t' 'NF!=5'` prints none), 266 distinct keys (`cut -f1 | sort -u | wc -l`), 22 profiles, 13,780 `base` rows (= 53 × 260 keys; the 6 single sign-on keys are not in `base`), 318 `sso_on` rows (= 53 × 6), connection-token rows only in `base` (1,300) and `sso_on` (30). 28 distinct classes, among them 53 rows of `403:?` (the SAML ACS row) and no `5xx` or `429`.
- `mcp.golden`: 5,378 lines, 33 distinct keys, 22 profiles (`base` and `mcp_off` 1,749 each = 53 × 33; no `sso_on`), 10 distinct classes. The connection-token rows are 165 each in `base`, `mcp_off` and `connections_on` (495).
- `harnessSkips`: 11 entries, counted by reading the map (6 with `paritySSOWhy`).
- `TestParityMatrix_RESTGoldenIsComplete`, `TestParityMatrix_RESTPlanShape`, `TestParityMatrix_MCPGoldenIsComplete` and `TestParityCallers_AreWhoTheTableDeclares` passed at `0bf52a24` with no database. No database-backed test was run for this note.

> [!question] DESIGN.md says the 22 session rows that cannot answer `403 session_required` to any mintable credential "are logged, not failed". The code pins the number: `require.Len(t, unreachable, 22, ...)` in `rpRun.sessionRows`, so a 23rd fails the test. DESIGN should say "pinned at 22".

> [!question] DESIGN.md lists the canaries as "a hidden field's value, an internal note, an out-of-scope ticket's id, another requester's name, a reputation verdict". `leakCanaries` holds ten values and none is a reputation verdict.

> [!question] DESIGN.md says a session-only cell answers a machine credential only `403 session_required`. `parityJudge` also accepts `403:forbidden`, `403:insufficient_scope` and a 401.

> [!question] DESIGN.md says a cell that lets the caller through never answers `401` or `403 forbidden`. `parityJudge` refuses only a 401 whose code is `unauthorized`.

> [!question] Stale numbers in test comments: `TestParityProfiles_MFAAndPasskeyRolesChangeNothingTheMatrixSees` says "the matrix sends all forty-four", and `TestParityHarness_ReadingChecks` and `TestParityTwins_ToolAndRESTTwinAgree` speak of "44 credentials"; the callers are 53. `parityUnexercised`'s `leakNoCC` comment says "the two Exceptions of the CC column"; four CC Exceptions are listed.

> [!question] DESIGN.md gives run times (45 s plain, 120 s under race, 19 and 98 measured, about 165 s for the package). They were not measured for this note; `parityRunLimit` is a 240-second deadline per run of the plan.
