---
title: Rebuild acceptance
type: note
area: rebuild
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/parity_*_test.go
  - backend/internal/server/testdata/parity/**
  - backend/internal/server/notify/golden_test.go
  - backend/internal/server/notify/testdata/golden/**
  - backend/internal/testutil/testdb.go
design_sections:
  - Tests that define done
  - "9. Tests"
migrations: []
openapi_tags: []
aliases: [acceptance checklist, rebuild gates]
---
# Rebuild acceptance

This note lists, for each milestone of [[rebuild-guide]], the existing tests and behaviours
that prove a rebuild of that milestone. A rebuild is accepted when the tests named here pass
against it unchanged, together with the two sets of golden files. Each test below was opened
at the verified commit; the line after it says what its body asserts, not what its name
suggests.

**Spec:** `DESIGN.md`, sections "Tests that define done" and "9. Tests". This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the gate of each milestone (named tests, what each proves, whether it needs Postgres);
the final gate; the goldens; how to run each gate; which test names in DESIGN.md exist.
Out: the build order and what to build ([[rebuild-guide]]); every test of a feature (its
chapter's "Tests that pin it"); how the suites and the harness work ([[moc-testing]],
[[parity-harness]]).

The lists are a selection: each gate names the tests that cover the milestone's main rules.
The full suite is the final gate. The tables hold 207 rows, all distinct: 194 name a Go test
function and 13 name a TypeScript or Playwright test title. By gate: M1 18, M2 12, M3 32,
M4 20, M5 7, M6 18, M7 21, M8 25, M9 16, M10 17, M11 10, final gate 11 (counted from the
tables of this note, which do not include the 12 rows under "Late additions of 1.3.0").

## Concepts

- Gate: the tests and behaviours that prove a milestone's rules. A row stays green from the
  milestone at which it first passes.
- Passes at: the earliest milestone at which the row's test can pass unchanged. It is the
  latest of three milestones: the row's own gate; the milestone that introduces each internal
  package imported by the test's file and by the test-helper files it calls (a whole file has
  to compile, so every import of such a file counts); and the milestone that builds what the
  body asserts, where that is later. A package is introduced at the milestone whose code map
  in [[rebuild-guide]] lists it, a store at its domain package's milestone. Two packages are
  introduced earlier because [[rebuild-guide]] builds part of them earlier: `domain/notification`
  (its event type and dispatcher in M3, its collector in M4) and `domain/admin` (the setting
  policy in M2, which compiles at M4: see below). The column assumes test files are brought
  in one file at a time; see [[rebuild-guide#Packages grow across milestones]]. Introducing a
  later package early, with only the types a test needs, moves the test earlier.
- DB: the test opens a PostgreSQL database through `testutil.NewDB`, `testutil.NewIsolatedDB`,
  the server package's harness (`newHarness`, which calls `testutil.NewDB`) or the parity
  environment, and skips when `TEST_DATABASE_URL` is unset. A dash means the test needs no
  database. This column was read from each test body and the helper it calls.
- Golden file: a checked-in record of what the server answers or sends. See
  [[glossary#Golden file]].

## Gates

A gate row can pass later than its own gate: 154 of the 207 rows pass at their own gate and
53 later. The rows that pass later are named under each table with the reason. Rows that pass
at each milestone: M1 14, M2 8, M3 17, M4 15, M5 1, M6 22, M7 20, M8 26, M9 45, M10 18,
M11 10, final gate 11. The main reason is one test file: every row in `internal/server` that
opens the server harness (`newHarness`, `newBareHarness` and their variants, all in
`server_test.go`) passes at M9 at the earliest, because that file imports the MCP connection
package and its store, which M9 builds, and the harness wires them. (src: backend/internal/server/server_test.go#newHarnessMode)

### M1 Skeleton and configuration

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/config/config_test.go#TestLoad_RequiredFields) | `Load` fails without `DATABASE_URL` or `BASE_URL` and succeeds with the required set | - | M1 |
| (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay) | zero and negative throttle delays are refused unless the test switch is set | - | M1 |
| (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength) | unset is allowed, 16 characters is accepted, shorter is refused | - | M1 |
| (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies) | the parsing table of `TRUSTED_PROXIES` | - | M1 |
| (test: backend/internal/config/email_status_test.go#TestEmailStatus) | email is on only with both `SMTP_HOST` and `SMTP_FROM`, and the log says which half is missing | - | M1 |
| (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged) | a long placeholder `JWT_SECRET` is reported by name, never by value | - | M1 |
| (test: backend/cmd/server/args_test.go#TestServerArgsProblem) | which first arguments the binary accepts | - | M1 |
| (test: backend/cmd/server/args_test.go#TestMainRefusesAStrayArgument) | `main` run as a child process with a stray argument exits 2 | - | M1 |
| (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns) | a published example `JWT_SECRET` is discarded, in any letter case | - | M3 |
| (test: backend/cmd/server/appenv_test.go#TestAppEnvNotice) | `APP_ENV` set logs one notice; unset logs nothing | - | M1 |
| (test: backend/cmd/server/originline_test.go#TestEmitOriginLine) | the start-up line names the accepted origin, or warns that there is none | - | M1 |
| (test: backend/internal/server/oauth_server_test.go#TestRootMux_Paths) | each root path reaches its handler and the OAuth paths never reach the SPA | DB | M9 |
| (test: backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON) | the envelope's shape and content type | - | M1 |
| (test: backend/internal/server/recover_test.go#TestJSONRecoverer_PanicAnswersTheErrorEnvelope) | a panic answers the JSON envelope, not an empty body | - | M1 |
| (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) | `nosniff`, `X-Frame-Options: DENY` and the other headers are set | - | M1 |
| (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals) | the decoder's refusals, by status and code | - | M1 |
| (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters) | no handler writes a plain-text error, except an allow-list of three files | - | M10 |
| (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus) | sixteen domain errors (of the `ticket`, `group`, `auth`, `plugin`, `category` and `sla` packages) and the 500 fall-through; the test's own comment says it does not cover every error `handleError` maps | - | M8 |

Behaviour: `docker run <image> /app/server prepare-reply-search` exits 2 and starts nothing
(the case "the binary repeated" of `TestMainRefusesAStrayArgument`).

Rows that pass after M1:

- `TestResolveJWTSecret_ExampleValueNeverSigns` (M3): it issues and verifies an access token with `domain/auth`.
- `TestHandleError_MapsSentinelsToStatus` (M8): its cases name errors of `domain/plugin` and `domain/sla`.
- `TestRootMux_Paths` (M9): it opens the server harness, and it reads the OAuth metadata documents.
- `TestNoPlainTextErrorWriters` (M10): it fails ("shrink the allow-list") until `handler_logo.go` holds exactly 1 plain-text writer, `handler_site_icon.go` 2 (both M8) and `spa.go` 3 (the SPA handler, M10: the API, MCP and OAuth refusal, the dotfile and restricted-name refusal, and the missing `theme-init.js`).

### M2 Schema and stores

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_SaysWhatRan) | a database at version 21 is migrated to the newest and the line says so; a second run says no migrations were needed | DB | M2 |
| (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_NewDatabaseStartsFromZero) | a new database reports "migrated from 0 to N" | DB | M2 |
| (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_OnlyTheReplicaThatMigratedSaysSo) | of several replicas started at once, exactly one reports the migration | DB | M2 |
| (test: backend/internal/database/migrate_report_test.go#TestMigrateReport_RefusesADirtyDatabase) | a dirty database is refused | DB | M2 |
| (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema) | a database migrated to 90 is refused by a source that stops at 89: golang-migrate's `Up` fails (not `ErrNoChange`), and the build's own check (`migrateReport` over the older files) fails with an error naming 90 and 89 | DB | M2 |
| (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify) | the migration checksum guard, case by case | DB | M2 |
| (test: backend/internal/database/migration_000062_reply_search_test.go#TestMigrate_ConcurrentIndexCannotRunInAMultiStatementFile) | `CREATE INDEX CONCURRENTLY` cannot run in a multi-statement migration file | DB | M2 |
| (test: backend/internal/database/database_test.go#TestTicketStore_TypeCategoryMismatch) | a type from another category is refused by the composite foreign key | DB | M8 |
| (test: backend/internal/database/fkmapping_test.go#TestGroupStore_ForeignKeyViolations) | foreign key violations become domain errors | DB | M5 |
| (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin) | the database refuses a service user any way to sign in | DB | M2 |
| (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow) | every settings key constant is a policy row with a writer and a dump rule, and the reverse | - | M4 |
| (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt) | a key whose name looks secret is flagged or on a named exempt list | - | M4 |

Behaviour: one test per data-changing migration, named `migration_0000NN_*_test.go` in
`backend/internal/database/`, passes. See [[migration-history]].

Rows that pass after M2:

- `TestSettingPolicy_EveryKeyConstantIsARow` and `TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt` (M4): the policy's file imports `domain/audit`. (src: backend/internal/domain/admin/settings.go#Policy)
- `TestGroupStore_ForeignKeyViolations` (M5): it calls the group and category stores.
- `TestTicketStore_TypeCategoryMismatch` (M8): it needs the ticket and category stores (M4, M5), and its file, `database_test.go`, also imports `server/notify` (M7), `slastore` and `adminstore` (M8).

### M3 Identity and authentication

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/domain/user/service_test.go#TestValidatePassword) | 8 to 72 bytes, with multi-byte cases counted in bytes | - | M3 |
| (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_EveryFailurePathSpendsTheSameWork) | every failure path spends the same bcrypt work | - | M3 |
| (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount) | wrong guesses cannot lock the real user out | DB | M9 |
| (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes) | the session cookie's attributes | DB | M3 |
| (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad) | a disabled user's session does not load | DB | M3 |
| (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead) | a session re-minted after a lifecycle change does not load | DB | M9 |
| (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) | an `ApiKey` or `Bearer` header stops the session cookie from being read | - | M3 |
| (test: backend/internal/middleware/auth_test.go#TestRequireRole_NoActor_401) | no actor is 401 | - | M3 |
| (test: backend/internal/middleware/auth_test.go#TestRequireMFA_NotPassed_403) | a session that has not passed its second factor is 403 | - | M3 |
| (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor) | a disabled owner's key attaches no actor | - | M3 |
| (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable) | the TOTP lock is stored on the user row | DB | M9 |
| (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) | the second-step decision table | - | M3 |
| (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce) | a TOTP code accepted once is refused the second time with `ErrMFACodeUsed` | - | M3 |
| (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) | a start under a key that does not open the stored secrets is refused and the database is unchanged | DB | M4 |
| (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_CounterThatDidNotAdvanceIsRefusedAndAudited) | a passkey whose counter did not advance is refused, sessions end, and it is audited | DB | M9 |
| (test: backend/internal/server/handler_saml_e2e_test.go#TestSAMLSignIn_EndToEndWithASignedAssertion) | a signed assertion from a fake identity provider signs in | DB | M9 |
| (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_TokenValidation) | bad ID tokens are refused and create no user | DB | M9 |
| (test: backend/internal/server/handler_signup_token_test.go#TestSignup_LinkTokenIsHashedAtRest) | the signup link token is stored as a hash | DB | M9 |
| (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin) | concurrent setup requests make one administrator | DB | M9 |
| (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured) | `SETUP_TOKEN` is required when configured | DB | M9 |
| (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone) | setup does not reopen | DB | M9 |
| (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins) | which administrators a single sign-on change would strand | - | M3 |
| (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved) | the last administrator cannot be disabled, demoted or deleted | DB | M9 |
| (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25) | the API key cap per user | DB | M3 |
| (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) | a demotion deletes keys outside the new role's ceiling | DB | M4 |
| (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_CannotSignInWithAPassword) | a service user cannot sign in | DB | M9 |
| (test: backend/internal/server/handler_oauth_token_refusals_test.go#TestOAuthToken_Refusals) | the client-credentials token route's refusals | DB | M9 |
| (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window) | the edges of the fresh-proof window | - | M3 |
| (test: backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals) | the fresh-proof refusals, by status and code | - | M3 |
| (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed) | a counter that cannot be used refuses | DB | M9 |
| (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) | the client address table, with and without trusted proxies | - | M3 |
| (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute) | 300 writes pass and the 301st is refused | - | M3 |

Rows that pass after M3:

- `TestSetRole_DemotionRevokesKeysOutsideTheRole` (M4): it builds the user service with the audit store.
- `TestOpen_WrongKeyRefusesAndWritesNothing` (M4): it calls `atreststore`'s `open`, whose package imports `auditstore` and `domain/audit` (M4) and reads the setting policy's secret keys (the policy compiles at M4).
- `TestEpoch_ASessionReMintedAfterTheChangeIsDead` (M9): its file uses `domain/connection` errors, and the user store's test helpers it calls import `connectionstore`.
- The thirteen rows in `internal/server` (`TestLoginThrottle_…`, `TestMFALock_IsDurable`, `TestPasskeySignIn_…`, `TestSAMLSignIn_…`, `TestOIDCCallback_TokenValidation`, `TestSignup_LinkTokenIsHashedAtRest`, the three `TestSetup_…` rows, `TestLastAdministrator_CannotBeRemoved`, `TestServiceAccount_CannotSignInWithAPassword`, `TestOAuthToken_Refusals`, `TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`) (M9): each opens the server harness.

### M4 Tickets core

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestCreate_Validation) | the create refusals | - | M4 |
| (test: backend/internal/domain/ticket/ticket_test.go#TestGenerateTrackingNumber) | the tracking number format | - | M4 |
| (test: backend/internal/domain/ticket/text_format_test.go#TestCreate_DescriptionLimitSaysBytes) | a description one byte over the limit is refused, and the message says bytes | - | M4 |
| (test: backend/internal/domain/ticket/reply_length_test.go#TestAddReply_LengthLimit) | the reply limit in bytes | - | M4 |
| (test: backend/internal/domain/ticket/closed_terminal_test.go#TestClosedIsTerminal_NoStatusChangeLeavesIt) | staff, admin and the system cannot move a Closed ticket by a status change | - | M6 |
| (test: backend/internal/domain/ticket/closed_reopen_policy_test.go#TestForceReopen_Matrix) | every way out of Closed, under every policy, for every role | - | M6 |
| (test: backend/internal/domain/ticket/reopen_test.go#TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA) | each reopen flags the ticket, raises the priority one level and restarts the SLA | - | M8 |
| (test: backend/internal/domain/ticket/service_lifecycle_test.go#TestClose_BypassesTransitionRules) | `Close` closes a New ticket for the system actor. The system actor's role is admin, and the transition rule would let an admin close the ticket too, so the body by itself does not prove that `Close` skips the rule | - | M4 |
| (test: backend/internal/database/reopen_test.go#TestReopen_EachFailingStepRollsEverythingBack) | a failure at any step of a reopen rolls back every write | DB | M8 |
| (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_PassesBothStores) | the callback is handed a ticket store and an audit store, both non-nil, by a runner built with no channels | DB | M4 |
| (test: backend/internal/database/txrunner/retry_test.go#TestInTx_SerializationFailureThenSuccess) | a serialization failure is retried | DB | M4 |
| (test: backend/internal/domain/ticket/create_rules_test.go#TestShapeCreate) | the create rules by persona and channel | - | M6 |
| (test: backend/internal/domain/ticket/followup_requester_test.go#TestRequesterFollowUp_OnePerClosedTicket) | a requester gets one follow-up per Closed ticket | - | M6 |
| (test: backend/internal/domain/ticket/followers_test.go#TestFollow_IsIdempotentAndAuditsOnlyTheChange) | a repeated follow writes nothing | - | M4 |
| (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified) | every ticket JSON key is either shown to requesters or never shown | - | M4 |
| (test: backend/internal/domain/ticket/viewer_shapes_test.go#TestRepliesFor_RequesterDropsAuthorIDAndNotify) | a requester's reply has no author id and no notify flag, and internal notes are gone | - | M6 |
| (test: backend/internal/domain/ticket/filter_test.go#TestAllowedForViewer_FilterByRole) | which filters each role may use | - | M6 |
| (test: backend/internal/database/ticketstore/ticketstore_test.go#TestBuildSearchTSQuery) | the search query's token rules | - | M4 |
| (test: backend/internal/database/database_test.go#TestTicketStore_FullTextSearch) | prefix matching, AND of words, subject ranked above description | DB | M8 |
| (test: backend/internal/domain/tag/service_test.go#TestResolve_EmptyNameIsErrValidation) | an empty or blank tag name is refused | - | M4 |

Rows that pass after M4:

- `TestClosedIsTerminal_NoStatusChangeLeavesIt` (M6): its file asserts `capability.ErrForbidden`.
- `TestForceReopen_Matrix` and `TestRequesterFollowUp_OnePerClosedTicket` (M6): they call helpers in `service_views_test.go`, which imports `domain/capability` and `domain/viewer`.
- `TestShapeCreate`, `TestRepliesFor_RequesterDropsAuthorIDAndNotify` and `TestAllowedForViewer_FilterByRole` (M6): they build `viewer.Viewer` values with `catalogue.Levels`.
- `TestReopen_EveryDoorFlagsBumpsAndRestartsTheSLA` (M8): it asserts the SLA restart (an `sla_restarted` audit entry and a second SLA record), which is SLA behaviour.
- `TestReopen_EachFailingStepRollsEverythingBack` (M8): its helpers use `domain/sla` and `slastore`.
- `TestTicketStore_FullTextSearch` (M8): it seeds a category through `categorystore` (M5), and its file imports `slastore` and `adminstore` (M8).

### M5 Catalogue and groups

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/server/archived_cti_rule_test.go#TestArchivedRule_NobodyCanFileIntoAnArchivedNode) | staff and administrator credentials cannot file into an archived node | DB | M9 |
| (test: backend/internal/server/handler_cti_choice_test.go#TestCTIChoice_RequesterOn_HostileIdsAreRefusedBeforeANumberIsSpent) | a refused classification is a 400 and spends no tracking number | DB | M9 |
| (test: backend/internal/domain/ticket/visibility_test.go#TestCanView_Staff) | the ways a scoped staff member sees a ticket | - | M6 |
| (test: backend/internal/domain/ticket/visibility_test.go#TestTicketVisibility_AgreesWithCanView) | the list rule agrees with the single-ticket rule | - | M6 |
| (test: backend/internal/domain/ticket/scope_test.go#TestResolveQueue_GroupNotMemberRefused) | a scoped staff member may not list a group they are not in | - | M6 |
| (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssign_RefusalWritesNothing) | a routing save with one bad setting writes neither | DB | M9 |
| (test: backend/internal/server/handler_auto_assign_doors_test.go#TestAutoAssign_GuestSubmissionIsRouted) | the guest form routes its ticket | DB | M9 |

No row of this gate passes at M5:

- `TestCanView_Staff`, `TestTicketVisibility_AgreesWithCanView` and `TestResolveQueue_GroupNotMemberRefused` (M6): they build `viewer.Viewer` values.
- The four rows in `internal/server` (M9): each opens the server harness.

### M6 Authorisation layer and parity

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/domain/capability/capability_test.go#TestCapability_TableIsTotal) | every row has one rule per persona and a well-formed name | - | M6 |
| (test: backend/internal/domain/capability/capability_test.go#TestCapability_EveryConstantIsARow) | every capability constant is a row, and the reverse | - | M6 |
| (test: backend/internal/domain/capability/routes_test.go#TestCapability_EveryRouteAndToolHasACap) | every route key names a real row, and the tools' two maps agree | - | M6 |
| (test: backend/internal/domain/capability/routes_test.go#TestCapability_ExceptionsNameRealCells) | each Exception names a real key, capability, persona and state | - | M6 |
| (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole) | the viewer kind for each role and sign-in state | - | M6 |
| (test: backend/internal/domain/viewer/viewer_test.go#TestViewer_ZeroValueIsAnonymous) | the zero viewer is Anonymous | - | M6 |
| (test: backend/internal/middleware/viewer_test.go#TestBuildViewer_ErrorIs500InternalError) | a viewer that cannot be built is a 500 and the handler does not run | - | M6 |
| (test: backend/internal/middleware/credential_test.go#TestCredentialOf) | the credential each kind of actor presented | - | M6 |
| (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) | every route has a policy row and every row a route | - | M6 |
| (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) | the number of routes that always or sometimes ask for a fresh proof | - | M9 |
| (test: backend/internal/server/capability_routes_test.go#TestCapability_EveryRouteHasACap) | every served route has a capability entry and every entry a route | - | M6 |
| (test: backend/internal/server/capability_routes_test.go#TestCapability_RouteCapsAgreeWithRoutePolicy) | the table's doors agree with the route classes | - | M6 |
| (test: backend/internal/server/origin_guard_test.go#TestOriginGuard_Allows) | the origin guard's rule, case by case | - | M6 |
| (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof) | the routes that always ask refuse a stale session | DB | M9 |
| (test: backend/internal/server/parity_harness_selftest_test.go#TestParityCallers_AreWhoTheTableDeclares) | the harness has exactly 53 callers | - | M8 |
| (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTPlanShape) | the REST plan's base and profile selections | - | M8 |
| (test: backend/internal/server/parity_leakguard_unit_test.go#TestParityGuard) | the leak guard's verdicts, row by row | - | M8 |
| (test: backend/internal/server/parity_harness_pure_test.go#TestParityClassify) | the answer classes the goldens record | - | M6 |

The live matrix tests (`TestParityMatrix_REST` and the others in [[rebuild-acceptance#Final gate]])
need every route, so they close the final gate, not this one.

Rows that pass after M6:

- `TestParityCallers_AreWhoTheTableDeclares`, `TestParityMatrix_RESTPlanShape` and `TestParityGuard` (M8): they call helpers in `parity_harness_test.go`, which uses `domain/customfield`.
- `TestRoutePolicy_StepUpCounts` (M9): it wants exactly 25 routes that always ask for a fresh proof and 3 that ask for some bodies; the test's own comment says four of the 25 are connection routes (approving a connection and the administrator's three deletes of connections), which M9 builds, and the other newest are the clearing of an account's SSO binding, an account's exemption from the allowed-domain list, and the two clears of an earlier provider's links.
- `TestRoutes_AlwaysAskForAFreshProof` (M9): it opens the server harness.

`TestRoutePolicy_EveryMachineRouteIsListed` and `TestCapability_EveryRouteHasACap` check both
directions (a route with no row, a row with no route). They pass at M6 only if the route policy
and `RouteCaps` grow with the routes, as [[rebuild-guide]] says; an entry written ahead of its
route fails them until the route exists.

### M7 Notifications and outbox

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/domain/notification/changes_test.go#TestChanges_OneEventPerTicket) | a change that touches two tickets is two events | - | M7 |
| (test: backend/internal/domain/ticket/one_event_test.go#TestOneChange_OneEvent) | each action announces one event with its kinds in the fixed order | - | M7 |
| (test: backend/internal/domain/notification/codec_test.go#TestOutboxRecord_CoversEveryEventField) | every field of an event is stored or left out by decision | - | M7 |
| (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_WritesOneRowPerCarryingChannelWithTheChange) | the outbox rows commit with the change | DB | M7 |
| (test: backend/internal/database/outboxstore/txrunner_outbox_test.go#TestInTx_AnOutboxWriteFailureRollsBackTheChange) | a failed outbox write rolls the change back | DB | M7 |
| (test: backend/internal/database/outboxstore/outboxstore_test.go#TestRetryFailDelete) | rescheduled rows wait, failed rows are not claimed, delivered rows are gone, old failed rows are cleaned up | DB | M7 |
| (test: backend/internal/database/outboxstore/e2e_test.go#TestEndToEnd_AChangeIsAnnouncedOnceAndMailedOncePerPerson) | a change goes from the service through the runner and the worker to the mail | DB | M7 |
| (test: backend/internal/server/notify/outbox_test.go#TestWorker_RunDrainsWakesAndStops) | the worker drains more than one batch, wakes on demand and stops | - | M7 |
| (test: backend/internal/server/notify/outbox_test.go#TestWorker_RetriesWithBackoffThenFails) | a failed send is retried later and given up after the last attempt | - | M7 |
| (test: backend/cmd/server/outbox_wiring_test.go#TestCheckOutboxWiring) | the start-up wiring check | - | M7 |
| (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride) | every mail, with no template edited, equals its golden file byte for byte | - | M7 |
| (test: backend/internal/server/notify/golden_test.go#TestGolden_CoversEveryTemplate) | there are exactly 27 templates and each has a golden case | - | M7 |
| (test: backend/internal/server/notify/staff_test.go#TestStaffFanout_EachSwitchIsHonoured) | each staff email switch decides its own events | - | M7 |
| (test: backend/internal/server/notify/webhook_one_delivery_test.go#TestOneDelivery_AWildcardHookGetsOneDeliveryPerChange) | one webhook delivery per change | - | M7 |
| (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody) | a receiver recomputes the signature | - | M7 |
| (test: backend/internal/server/notify/format_test.go#TestBodyFor_RawIsByteIdenticalRegression) | the raw webhook body against hand-written literals | - | M7 |
| (test: backend/internal/server/notify/webhook_queue_test.go#TestQueue_BlockedAddressIsNeverRetried) | a blocked address is tried once | - | M7 |
| (test: backend/internal/safehttp/safehttp_test.go#TestCheckIP_RefusesInternalAddresses) | the internal addresses the outbound client refuses | - | M7 |
| (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_TLSRule) | the SMTP TLS rule | - | M7 |
| (test: backend/internal/server/notify/email_override_test.go#TestStale_ContentOverrideFailsPermanentlyAndNamesTheTemplate) | an edited template that is no longer valid fails the mail permanently | - | M7 |
| (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_KeyCannotCreateOrEdit) | an API key cannot create or edit a webhook | DB | M9 |

Rows that pass after M7: `TestWebhook_KeyCannotCreateOrEdit` (M9), which opens the server
harness.

### M8 Features

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/domain/sla/crossing_test.go#TestCrossings_BoundariesAndFreshness) | SLA breach and at-risk boundaries | - | M8 |
| (test: backend/cmd/server/sla_wiring_test.go#TestRunSLASweepTick_SkipsSweepWhenDisabled) | the breach sweep skips while SLA is off | - | M8 |
| (test: backend/cmd/server/sla_wiring_test.go#TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar) | the setting alone turns SLA on, without `SLA_ENABLED` | - | M8 |
| (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender) | the download headers that keep an attachment from being rendered | DB | M9 |
| (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered) | a request whose `Sec-Fetch-Dest` says it will be rendered is refused | DB | M9 |
| (test: backend/internal/antivirus/antivirus_test.go#TestScan_NeverReportsCleanWithoutScanning) | no outcome but a completed scan is clean | - | M8 |
| (test: backend/internal/server/handler_attachments_allowlist_test.go#TestUpload_TheTypeIsRefusedBeforeTheContentIsLookedAt) | the type refusal comes before the content is read | DB | M9 |
| (test: backend/internal/server/handler_attachments_limit_test.go#TestUpload_PerFileLimitFollowsTheSetting) | the per-file limit follows the setting | DB | M9 |
| (test: backend/internal/domain/customfield/service_limits_test.go#TestValueLimits_ByFieldType) | 255 characters for single-line text and 10,000 for long text, counted in characters | - | M8 |
| (test: backend/internal/domain/customfield/service_rules_test.go#TestGuestFields_OnlyWhatTheOperatorOffered) | a guest is offered only the fields the operator offered | - | M8 |
| (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Available) | which canned responses the picker offers | - | M8 |
| (test: backend/internal/domain/dashboard/cells_test.go#TestCells) | the dashboard cells per role and SLA switch | - | M8 |
| (test: backend/internal/database/ticketstore/dashboard_sql_test.go#TestSQL_DashboardQueriesShareTheListRule) | the dashboard SQL uses the list's visibility rule (reads the query file) | - | M8 |
| (test: backend/internal/domain/report/query_test.go#TestParseQuery) | the KPI query parser | - | M8 |
| (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) | every guest-token refusal is the same answer | - | M8 |
| (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface) | a guest token is worthless outside the guest router | DB | M9 |
| (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_FreeTextAndUndecidedFieldsAreLeftOut) | free text and unknown fields are left out of the audit view | - | M8 |
| (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever) | retention "keep forever" deletes nothing | - | M8 |
| (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions) | the step-up and other decided key lists, by name | - | M8 |
| (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey) | a machine credential may write no setting | DB | M9 |
| (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver) | an unset or false switch sends no request | - | M8 |
| (test: backend/internal/server/handler_site_icon_test.go#TestUploadSiteIcon_Refusals) | the site icon upload's refusals | DB | M9 |
| (test: backend/internal/domain/user/theme_test.go#TestTheme_Valid) | the three theme choices and nothing else | - | M8 |
| (test: backend/internal/domain/plugin/plugin_json_test.go#TestPlugin_JSONContract) | the plugin JSON keys | - | M8 |
| (test: backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound) | enabling or disabling an unknown plugin is not found | - | M8 |

Rows that pass after M8: the seven rows in `internal/server` (the four attachment rows,
`TestGuest_TokenIsRejectedByEveryOtherSurface`, `TestSettingsPatch_MachineRefusedEveryKey` and
`TestUploadSiteIcon_Refusals`) (M9), each of which opens the server harness.

### M9 MCP server and connections

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/mcp/envelope_test.go#TestToolCaps_EveryRegisteredToolHasARowAndViceVersa) | the registered tools equal the capability and scope maps | - | M9 |
| (test: backend/internal/mcp/envelope_test.go#TestEveryToolSchemaForbidsAdditionalProperties) | every tool schema refuses undeclared arguments | - | M9 |
| (test: backend/internal/server/mcp_envelope_test.go#TestToolsList_PerCaller) | the tool list per caller over the eleven tools | DB | M9 |
| (test: backend/internal/mcp/transport_test.go#TestHandler_RoutesBothTransports) | both transports are routed | - | M9 |
| (test: backend/internal/mcp/body_limit_test.go#TestHandler_OversizeBodyIs413WithJSONEnvelope) | a body over the limit is a 413 in the envelope | - | M9 |
| (test: backend/internal/server/protect_mcp_origin_test.go#TestMCPOrigin_RefusalComesBeforeAuthentication) | a foreign origin is refused the same way whatever the credential | DB | M9 |
| (test: backend/internal/server/handler_mcp_test.go#TestProtectMCP_UnauthenticatedSaysUnauthorized) | no credential on `/mcp` is 401, not 403 | DB | M9 |
| (test: backend/internal/server/oauth_e2e_test.go#TestOAuthE2E_RequesterFlow) | a requester connects an assistant end to end | DB | M9 |
| (test: backend/internal/server/oauth_e2e_test.go#TestOAuthE2E_StaffFlow) | staff consent starts read only; write gives eleven tools | DB | M9 |
| (test: backend/internal/server/oauth_e2e_test.go#TestOAuthE2E_ChangesToThePersonEndTheirConnections) | every lifecycle change to a person ends their connections | DB | M9 |
| (test: backend/internal/server/oauth_e2e_test.go#TestOAuthFlow_LogsNoSecrets) | no secret of the flow reaches the log | DB | M9 |
| (test: backend/internal/domain/connection/rules_test.go#TestParseRedirect) | the redirect address rules | - | M9 |
| (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute) | a connection token is no credential on any `/api/v1` route | DB | M9 |
| (test: backend/internal/server/oauth_token_test.go#TestCode_ReplayRevokesConnection) | a replayed code revokes the connection | DB | M9 |
| (test: backend/internal/server/oauth_token_test.go#TestRefresh_ReuseAfterGraceRevokes) | a refresh token reused after the grace window revokes | DB | M9 |
| (test: backend/internal/server/oauth_metadata_test.go#TestMetadata_AuthorizationServer) | the authorisation server metadata keys | DB | M9 |

DESIGN.md's section "Tests that define done" names 61 distinct test functions for MCP
connections (counted with `grep -oE` over that section). Each one exists at the verified
commit; the ones above are a selection. (spec: DESIGN.md, section "Tests that define done")

### M10 Frontend

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order") | the page's head markers | - | M10 |
| (test: frontend/src/lint-bans.test.ts#"%s is refused") | each banned way of writing raw HTML is refused by lint | - | M10 |
| (test: frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal") | no colour outside the tokens | - | M10 |
| (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") | the contrast pairs' tokens exist | - | M10 |
| (test: frontend/src/store/theme.test.tsx#"is device when nothing is stored") | the theme default | - | M10 |
| (test: frontend/src/api/client.reauth.test.ts#"opens the dialog, and sends the request again once the person has proved it") | the step-up dialog and resend | - | M10 |
| (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL") | download-only in the frontend | - | M10 |
| (test: frontend/src/components/TicketText.xss.test.tsx#"a plain post is never rendered: no links, no elements, even for Markdown text") | plain text is never rendered as markup | - | M10 |
| (test: frontend/src/pages/after-upgrade.test.tsx#"has one h1, then one h2 per step, in the agreed order") | the post-upgrade wizard's steps | - | M10 |
| (test: frontend/src/router.after-upgrade.test.tsx#"sends an administrator on an upgraded install to the wizard") | the wizard redirect | - | M10 |
| (test: frontend/e2e/connect.spec.ts#"staff start on read only, are warned, and can choose to write") | the consent page for staff, in a browser | - | M10 |
| (test: frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post") | the Markdown worker under the production CSP | - | M10 |
| (test: frontend/e2e-csp/email-template-preview.spec.ts#"the sandboxed preview is not blocked by the page policy, and runs nothing") | the template preview frame under the CSP | - | M10 |
| (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy) | the browser tests' CSP server holds the real policy | - | M10 |
| (test: backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker) | the policy admits the same-origin worker | - | M10 |
| (test: backend/internal/server/security_headers_everywhere_test.go#TestSPAHandler_CarriesTheSecurityHeaders) | the SPA shell carries the security headers | - | M10 |
| (test: backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths) | the SPA answers 404 on OAuth paths | - | M10 |

The axe audit runs in `frontend/e2e/axe-theme.spec.ts`, one test per page case under
`test.describe` blocks per theme and width; see [[accessibility]].

### M11 Operations

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/config/compose_env_test.go#TestComposeForwardedEnvVars) | every documented variable is forwarded to `app` in compose | - | M11 |
| (test: backend/internal/config/compose_env_test.go#TestComposeEnvDefaults) | the forwarded variables' defaults | - | M11 |
| (test: backend/cmd/server/prepare_reply_search_test.go#TestPrepareReplySearchCommand_UsageAndExitCodes) | the subcommand's usage and exit codes | - | M11 |
| (test: backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder) | the version is not a development value | - | M11 |
| (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_CoversEveryRoute) | every route has an OpenAPI operation | - | M11 |
| (test: backend/internal/server/openapi_spec_test.go#TestDiffRoutes) | the router and the spec are compared by method, path and handler | - | M11 |
| (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_IsWellFormed) | the spec is OpenAPI 3.1 and well formed | - | M11 |
| (test: backend/cmd/server/scheduler_wiring_test.go#TestAuditProvenance_SchedulerJobsRunOnTheSchedulerRoot) | the scheduled jobs run on the scheduler's context (reads `main.go`) | - | M11 |
| (test: backend/cmd/server/connection_cleanup_test.go#TestConnectionCleanup_EachRunHasADeadline) | each cleanup pass has its own deadline | - | M11 |
| (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts) | the update check's window survives a restart | - | M11 |

Behaviour: the shell guards `scripts/check-test-coverage-test.sh`,
`scripts/check-compose-attachments.sh` and `scripts/image-tags-test.sh` pass. See
[[test-guards]], [[ci-pipelines]] and [[release-process]].

### Final gate

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTGoldenIsComplete) | `rest.golden` has a row for every planned cell and no other | - | Final |
| (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) | the REST plan, but the single sign-on rows, against `rest.golden`, with the guards | DB | Final |
| (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTSSO) | the six single sign-on routes with identity providers wired | DB | Final |
| (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPGolden) | the MCP matrix against `mcp.golden` | DB | Final |
| (test: backend/internal/server/parity_mcp_test.go#TestParityMatrix_MCPOffIsNotFoundForEveryCaller) | with MCP off every caller gets 404 | DB | Final |
| (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_GoldenAgreesWithCapabilityTable) | every row agrees with its cell, and every Exception is used | DB | Final |
| (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody) | no planted value reaches a caller who may not read it | DB | Final |
| (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_KeyAllowLists) | guest and requester bodies hold only the allowed keys | DB | Final |
| (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_ReqOtherIsNotFoundForEveryTicketKey) | a requester is told 404 on every key of a ticket another requester reported | DB | Final |
| (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix) | the route policy against the table, statically and by request | DB | Final |
| (test: backend/internal/server/parity_twins_test.go#TestParityTwins_ToolAndRESTTwinAgree) | each MCP tool and its REST twin decide alike | DB | Final |

#### Late additions of 1.3.0

These rows were added after the table analysis above and are not part of its counts (the totals above and the per-milestone counts under Gates leave them out). They are gated like the others. "Passes at" is worked out by the same rule as above: the latest of the row's own gate, the milestone of each package its file and its helpers import, and, for a test that opens the server harness, M9. By milestone the 12 rows are: M1 1, M2 2, M4 1, M7 1, M8 3, M9 4. Beyond the own gate, the reasons are: the four server tests open the harness (M9); the three `domain/customfield` tests import that package (M8, `domain/viewer` is M6); the two migration tests open a database with `testutil.NewDB`, whose file imports only `database` and `dbgen` (M2).

| Test | What its body asserts | DB | Passes at |
|---|---|---|---|
| (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_CreateTwiceMakesOneTicketAndReplaysIt) | the same `Idempotency-Key` sent twice makes one ticket, the second answer is a replay of the first and announces nothing | DB | M9 |
| (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_DifferentBodyIs422) | the same key with another body is refused, for a create and for a reply | DB | M9 |
| (test: backend/internal/domain/ticket/idempotency_test.go#TestCreate_ATakenKeyRollsBackAndSpendsNoTrackingNumber) | a taken key rolls the change back and spends no tracking number | - | M4 |
| (test: backend/internal/domain/customfield/service_resolve_test.go#TestMissingToResolve) | the fields a ticket must hold before a person resolves it: the active ones whose most specific place requires it and that hold no value | - | M8 |
| (test: backend/internal/domain/customfield/service_locked_test.go#TestCanEditValue_LockedOnceResolved) | a field locked once resolved is staff's until the ticket has been resolved and an administrator's after | - | M8 |
| (test: backend/internal/domain/customfield/service_staffonly_test.go#TestReadable) | a staff-only field is readable by staff and administrators and by no one else | - | M8 |
| (test: backend/internal/server/notify/layout_test.go#TestRender_LayoutDrivesLinesAndOrder) | a chat message is rendered from its layout: lines and order from the layout, header and link kept, in Slack, Discord and Teams | - | M7 |
| (test: backend/internal/server/handler_admin_webhook_layout_test.go#TestAdminWebhook_PatchMessageLayouts_AbsentKeepsNullClearsObjectReplaces) | a PATCH with no `message_layouts` keeps the stored layouts, null clears them and an object replaces them | DB | M9 |
| (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn) | one table of sign-in rows holds SAML and OIDC to the same rules, with each intended difference written into its row | DB | M9 |
| (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins) | two live accounts on one address in other capitals stop migration 000090 and leave every row as it was | DB | M2 |
| (test: backend/internal/testutil/migrationcheck_test.go#TestMigrateAndVerify_PassedVersionIsNotRecorded) | a migration numbered below one already recorded, in a database past it, is refused and not recorded | DB | M2 |
| (test: backend/internal/domain/layering_test.go#TestLayering_DomainImportsNothingOutward) | no non-test file of `internal/domain` imports a package of the module outside it | - | M1 |

Then the whole suites: the Go tests with `-race` against Postgres, `npm run lint`, `npm test`,
`npm run test:e2e` and `npm run test:e2e:csp`.

## Data

Not applicable: the gates own no table. The database tests write into a throwaway database
that [[backend-integration-tests]] describes.

## Rules

1. A test that opens its database through `testutil.NewDB` or `testutil.NewIsolatedDB` skips, and does not fail, when `TEST_DATABASE_URL` is unset; a gate counts only when its DB tests ran. (src: backend/internal/testutil/testdb.go#NewDB) (src: backend/internal/testutil/isolateddb.go#NewIsolatedDB)
2. The server package's harness builds the whole server on a real database, so its tests need the schema of M2 and the packages of every milestone up to M9. (src: backend/internal/server/server_test.go#newHarnessCfg) (src: backend/internal/server/server_test.go#newHarnessMode)
3. The parity goldens are compared, not written, unless the `-update-parity` flag is set; an acceptance run never sets it. (src: backend/internal/server/parity_golden_test.go#updateParity)
4. The email goldens are compared, not written, unless `GHD_UPDATE_GOLDEN` is set; an acceptance run leaves it unset. (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride)
5. The mail templates are exactly 27 (`ls backend/internal/server/notify/templates | wc -l`), each reached by a golden case; there are 30 golden `.eml` files (counted with `ls backend/internal/server/notify/testdata/golden | wc -l`), because some templates have a case without a tracking number or for a guest, and the copy mails have three (`ticket_cc_added`, `ticket_cc_added_notice` and `ticket_cc_added_notice_guest`). (test: backend/internal/server/notify/golden_test.go#TestGolden_CoversEveryTemplate)
6. The parity harness has exactly 53 callers. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityCallers_AreWhoTheTableDeclares)
7. The REST golden holds a row for every planned caller, key and profile and no other, checked without a database. (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_RESTGoldenIsComplete)
8. `npm test` is `vitest run`, `npm run test:e2e` is `playwright test`, and `npm run test:e2e:csp` builds and runs the CSP configuration. (src: frontend/package.json:10) (src: frontend/package.json:12) (src: frontend/package.json:14)

## Edge cases

1. A rebuilt route answers a body that carries a planted value to a caller who may not read it: the canary test fails. (test: backend/internal/server/parity_leakguard_test.go#TestParityMatrix_NoCanaryInForbiddenBody)
2. A rebuilt ticket gains a JSON key nobody classified: the requester key test fails until the key is put on one list. (test: backend/internal/domain/ticket/requester_view_test.go#TestRequesterKeys_EveryTicketKeyIsClassified)
3. A rebuilt event gains a field with no storage decision: the codec test fails. (test: backend/internal/domain/notification/codec_test.go#TestOutboxRecord_CoversEveryEventField)
4. A rebuilt mail differs by one byte from its golden: the golden test fails. (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride)
5. A rebuilt webhook body gains a key: the raw-body test fails against its hand-written literal. (test: backend/internal/server/notify/format_test.go#TestBodyFor_RawIsByteIdenticalRegression)

## Flows

```mermaid
flowchart TD
    U[Go unit tests, no database] --> D[Go tests with TEST_DATABASE_URL]
    D --> P[Parity matrix against rest.golden and mcp.golden]
    D --> E[Email goldens]
    F1[npm run lint and npm test] --> F2[npm run test:e2e]
    F2 --> F3[npm run test:e2e:csp]
    P --> A[Accepted]
    E --> A
    F3 --> A
```

Caption: the order in which an acceptance run proves a rebuild. The database step is where
the gates of M2 on stop skipping. (src: backend/internal/testutil/testdb.go#NewDB) (src: frontend/package.json:10)

## Interfaces

### REST

Not applicable: the tests call the routes; they define none. See [[route-map]].

### MCP tools

Not applicable: see [[mcp-tools]].

### UI

Not applicable: the browser tests are described in [[end-to-end-and-csp-tests]].

## Configuration

- `TEST_DATABASE_URL`: the database the DB tests use. See [[backend-integration-tests]].
- `-update-parity` (Go test flag): rewrites the parity goldens. Not used for acceptance. (src: backend/internal/server/parity_golden_test.go#updateParity)
- `GHD_UPDATE_GOLDEN`: rewrites the email goldens. Not used for acceptance. (test: backend/internal/server/notify/golden_test.go#TestGolden_EveryMailIsByteIdenticalWithNoOverride)

## Events and audit

Not applicable: no event or audit entry outlives a test.

## Security notes

- The parity guards, not the goldens alone, are the evidence: a golden recorded from a wrong
  server agrees with itself. See [[parity-harness]] and [[adr-0016-parity-matrix-contract]].
- The download-only controls of [[adr-0004-attachments-download-only]] are each held by a
  backend test in M8; the frontend test in M10 holds the frontend's side.

## Tests that pin it

The tests are the tables above.

## Test names in DESIGN.md

Counted with `grep -oE '\bTest[A-Z][A-Za-z0-9_]+'` over DESIGN.md and compared with every
`func Test` in a Go test file: 160 distinct names at 35d81b6a9055 (158 at 886631b1, 154 at the
first pinned sha). 13 of the names that match no function are prefixes of test families (for
example `TestSAMLSignIn_` and `TestTwin`), and each prefix matches at least one test. One is a
name of no test at 35d81b6a9055:

- `TestChangePriority_DispatchesNoNotification`, which DESIGN.md itself says was replaced. (spec: DESIGN.md, section "9. Tests")

The first pinned sha's DESIGN.md also named `TestParityHarness_EverySkipIsAKeyWithAReason`, which no test has. Since 886631b1 DESIGN.md no longer names it. The check that exists is the subtest `EverySkipIsARealKeyThatAnswers5xx` of `TestParityHarness_ReadingChecks`. (test: backend/internal/server/parity_harness_selftest_test.go#TestParityHarness_ReadingChecks)

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no MCP tool.
- [ ] C4 The test variables and flags are listed in Configuration.
- [ ] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no event.
- [ ] C7 Not applicable: no page.
- [ ] C8 The tests of each gate are named and were opened.
- [ ] C9 [[adr-0016-parity-matrix-contract]] and [[adr-0004-attachments-download-only]] are linked.
- [ ] C10 Open questions below.
- [ ] C11 What each test asserts is stated in its row.
- [ ] Feature-specific: every referenced test exists at the verified commit.

## Open questions

> [!question] CI runs `npm run test:e2e` and not `npm run test:e2e:csp` (see
> [[end-to-end-and-csp-tests]]). This note puts the CSP suite in the final gate because DESIGN.md
> relies on it for the KPI image download. Should acceptance require it when CI does not?

> [!question] `TestHandleError_MapsSentinelsToStatus` covers sixteen domain errors and the 500
> fall-through; the rest of `handleError`'s map is held only by each handler's own tests. A
> rebuild could map another error to the wrong status and pass this row. [[error-codes]] lists
> the codes.
