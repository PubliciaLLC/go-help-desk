---
title: Fresh proof and re-authentication
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/middleware/reauth.go
  - backend/internal/domain/auth/session.go
  - backend/internal/server/handler_reauth.go
  - backend/internal/server/routes.go
  - frontend/src/lib/reauth.ts
  - frontend/src/components/ReauthDialog.tsx
  - frontend/src/api/client.ts
design_sections:
  - Fresh proof for actions that make credentials (C-02)
migrations: []
openapi_tags: []
aliases: [step-up, reauth, RequireRecentAuth, ProvedAt]
---
# Fresh proof and re-authentication

A session lasts seven days. The actions that make or replace a way to act as
someone, add or remove a way to sign in, decide who may authenticate, or open a
standing channel ask for a proof of identity from the last 15 minutes. This note
states where the proof is set, the one function that judges it, the routes that ask
always or for some bodies, how a person proves it again, and how the web client
retries. Machine credentials never pass.

**Spec:** `DESIGN.md`, section "Fresh proof for actions that make credentials
(C-02)". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: `SessionData.ProvedAt`, the windows, `RecentAuth`, `RequireRecentAuth` and
`RecentAuthOrRefuse`, the always-ask and conditional routes, `POST /me/reauth`,
SSO re-authentication, `GET /me`'s `reauth_methods`, the SPA dialog and retry, and
how the Account page adds a passkey when a proof interrupted the click (#632).

Out: how a session is created and stored ([[sessions-and-jwt]]); each factor's own
rules ([[mfa-totp]], [[passkeys]], [[local-auth-and-passwords]]); SSO sign-in in
general ([[oidc]], [[saml]]); the settings that are step-up keys ([[settings-keys]],
[[adr-0019-settings-one-table]]); webhook edits ([[webhooks]]).

See also [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor.

## Concepts

- [[glossary#Fresh proof]]: `ProvedAt` no older than 15 minutes.
- [[glossary#Step-up]]: a route or body that asks for a fresh proof.
- [[glossary#Machine credential]]: always refused by the rule when it reaches
  it, with `403 session_required`; rule 11 says which earlier checks answer first.
- [[glossary#SSO]]: a sign-in through OIDC or SAML; it can also answer a
  re-authentication.

## Data

| Table | Role here | Data note |
|---|---|---|
| `sessions` | `ProvedAt` is a field of the session payload (`auth.SessionData`), so it needs no column | [[data-identity-and-sessions#sessions]] |
| `rate_limit_counters` | `POST /me/reauth` spends the `auth:change-password:<user id>` budget on a wrong password | [[data-instance-and-misc]] |
| `settings` | `PATCH /admin/settings` asks for a proof when the body names one of the 32 step-up keys; `POST /me/reauth` and `PATCH /me/password` read `saml_enabled` | [[settings-keys]] |

## Rules

### The proof and the windows

1. The proof is `SessionData.ProvedAt`; a session saved before the field existed
   decodes it as zero and fails the rule. `SessionAuth` copies it onto the actor.
   (src: backend/internal/domain/auth/session.go#SessionData.ProvedAt) (test: backend/internal/middleware/reauth_test.go#TestSessionAuth_CopiesProvedAt) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_SessionSavedBeforeTheUpgrade) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
2. The windows are constants with no setting: `RecentAuthWindow` 15 minutes,
   `SSOFreshProofWindow` 5 minutes, `ProofClockSkew` 1 minute. (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/domain/auth/session.go#SSOFreshProofWindow) (src: backend/internal/domain/auth/session.go#ProofClockSkew)
3. `RecentAuth` is false for no actor, a machine credential or a zero `ProvedAt`;
   otherwise it is true when the proof is at most 15 minutes old (exactly 15 minutes
   passes) and no more than 1 minute in the future (a proof up to 1 minute ahead
   counts as now). (src: backend/internal/middleware/reauth.go#RecentAuth) (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window)
4. `RecentAuthOrRefuse` answers `401 unauthorized` "authentication required" with no
   actor, `403 session_required` to a machine credential, and `403 reauth_required`
   "Confirm it's you to continue." to a stale or missing proof; `RequireRecentAuth`
   is the same function as middleware. Both judge only the actor, so they work on a
   half-signed-in session. The `403 session_required` message is
   `middleware/auth.go#SessionRequiredMessage`: "this action requires a signed-in
   session, not an API key or OAuth client". (src: backend/internal/middleware/auth.go#SessionRequiredMessage) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (test: backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals)

### What sets the proof

5. These set `ProvedAt` to now: a password sign-in at the password step (also on the
   half-signed-in session); a TOTP code at `POST /auth/local/mfa/verify`, at sign-in
   or mid-session; a passkey sign-in finish, at sign-in or mid-session (the same
   `/auth/local/passkey/finish` route, which the dialog uses on a signed-in session);
   signup verification; and `POST /me/reauth`. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#afterTOTPProof) (src: backend/internal/server/handler_passkeys.go#passkeyLoginSession) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_reauth.go#Server.handleReauth) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_SetBySignIn) (test: backend/internal/server/stepup_signin_test.go#TestReauth_MFAVerifyMidSessionRefreshesProvedAt) (test: backend/internal/server/stepup_passkey_handler_test.go#TestProvedAt_PasskeySignInHandlerIsAProof)
6. `PATCH /me/password` sets `ProvedAt` to now only where sign-in would accept a
   password for the account (`user.IsLocalAuthAllowed`); otherwise the change still
   goes through and the session keeps the earlier value. The handler reads
   `saml_enabled` for this with `admin.Service.ReadSAMLEnabled` before it checks the
   current password or writes anything, and a read that fails is `500 internal_error`
   with the password, the sessions and `ProvedAt` unchanged: it is never taken as off.
   (src: backend/internal/server/handler_me.go#provedByPassword) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") (test: backend/internal/server/stepup_reauth_test.go#TestChangePassword_ProvesOnlyWhereSignInAcceptsAPassword)
7. An OIDC sign-in and a SAML re-authentication set `ProvedAt` to the provider's own
   time (`auth_time`, `AuthnInstant` or the attribute named in `saml_auth_time_attribute`), never later than now, and to zero when the
   provider gave no time; an ordinary SAML sign-in sets zero;
   except that a sign-in that leaves the session pending for a second factor is
   stamped now. In the code that pending case arises only for a role that requires a
   passkey, when `auth.SecondStep` says the sign-in has not passed. (src: backend/internal/domain/auth/session.go#SSOProvedAt) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_OIDCSignIn) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_SSOPendingEnrolment) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
8. Enrolling a factor does not set the proof: TOTP enrolment confirm and passkey
   registration carry the earlier value, and every other rewrite of a session carries
   it unchanged. Two paths leave a session owing an enrolment, and both keep its
   `ProvedAt` and set the enrolment deadline (`PendingUntil`) to `MFAEnrolWindow`
   (15 minutes) from now, cut back to `ProvedAt` plus `RecentAuthWindow` when that is
   sooner, so the enrolment routes' `RequireRecentAuth` holds for the whole window:
   `OwingEnrolment`, when the owner's own `DELETE /me/passkeys/{id}` removes the
   account's last factor under a role that requires one; and `OwingPasskeyAfterCode`,
   when a correct code at `POST /auth/local/mfa/verify` comes from a restricted session
   in a passkey-required role whose account holds no passkey (that code has just set
   `ProvedAt` to now). (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (test: backend/internal/domain/auth/owingenrolment_test.go#TestOwingEnrolment) (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode) (src: backend/internal/domain/auth/session.go#SessionData.ProvedAt) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_EnrolmentNeverRefreshesIt) (test: backend/internal/server/stepup_passkey_handler_test.go#TestProvedAt_PasskeyRegisterHandlerNeverRefreshesIt) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_CarriedByEveryRewrite)

### Routes that always ask

9. Twenty-five routes ask every time: twenty-three wrapped in `RequireRecentAuth` in `routes.go`, and `DELETE /admin/saml/links` and `DELETE /admin/oidc/links` wrapped in `RequireLocalProof` (rule 9a). The twenty-three:
   `POST /admin/users`, `POST /admin/users/{id}/password`,
   `DELETE /admin/users/{id}/passkeys/{credId}`, `DELETE /admin/users/{id}/sso-binding`,
   `PUT /admin/users/{id}/domain-exemption`, `DELETE /admin/users/{id}/connections`,
   `DELETE /admin/users/{id}/connections/{grantId}`, `DELETE /admin/connections`,
   `PUT /admin/saml`, `PUT /admin/oidc`, `POST /admin/api-keys`,
   `POST /admin/oauth-clients`, `POST /admin/oauth-clients/{id}/rotate-secret`,
   `POST /admin/webhooks`, `POST /admin/webhooks/{id}/reapprove`,
   `PUT /admin/email-templates/{name}`, `POST /connect/approve`, `POST /me/mfa/enroll`,
   `POST /me/mfa/enroll/confirm`, `POST /me/passkeys/register/start`,
   `POST /me/passkeys/register/finish`, `DELETE /me/passkeys/{id}` and
   `POST /me/api-keys` (all under `/api/v1`). Counted by grep of `RequireRecentAuth` in
   `routes.go` (at `verified_at`, 25 matches, two of them comments). `TestRoutes_AlwaysAskForAFreshProof`
   probes nineteen of them with a stale session. Of the rest, four are `POST /connect/approve`
   and the three administrator deletes of connections (`DELETE /admin/connections`,
   `DELETE /admin/users/{id}/connections`, `DELETE /admin/users/{id}/connections/{grantId}`),
   which `TestAdminConnections_DisconnectEveryoneFromApp`, `TestAdminConnections_DisconnectAll`
   and `TestAdminConnections_DisconnectAPersonAndOne` probe with a `reauth_required` answer. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/routes.go#Server.connectRouter) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof) (test: backend/internal/server/handler_connect_test.go#TestConsent_StaleProofAsks) (test: backend/internal/server/handler_admin_connections_test.go#TestAdminConnections_DisconnectEveryoneFromApp) (test: backend/internal/server/handler_admin_connections_test.go#TestAdminConnections_DisconnectAll) (test: backend/internal/server/handler_admin_connections_test.go#TestAdminConnections_DisconnectAPersonAndOne)
10. The route-policy table (`routePolicy` in `route_policy_test.go`) holds 23 `always` rows and 3
    `conditional` rows, pinned by a count test. The router walk probes every route with
    a session whose proof is 30 minutes old (twice `RecentAuthWindow`); it fails an
    `always` row whose route does not refuse that session with `403 reauth_required`,
    and any other row whose route does. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed) (test: backend/internal/server/stepup_probe_test.go#TestProbeRoute_MeasuresStepUp)
11. An always-ask route answers an API key that reaches it `403 session_required`, never
    `reauth_required`. Every one of them also carries `DenyMachineCredentials` (on the
    route line or on its group), and `RequireRecentAuth` refuses a machine credential by
    itself, so a route wrongly opened to keys still fails closed. Checks that run earlier
    answer first. On the sixteen `/admin/...` always-ask routes the admin router's
    `RequireRole(user.RoleAdmin)` is the router's first middleware, so an API key whose owner is
    not an administrator, and every OAuth client (it acts as a `staff` or `user` service
    user), get `403 forbidden` ("insufficient permissions"); where the route sits in a
    `RequireResource` group, an administrator's key without that resource's scope gets
    `403 insufficient_scope`. On the other seven (`POST /connect/approve`, the five `/me` factor
    routes and `POST /me/api-keys`) an API key and an OAuth client token both get
    `403 session_required`. A connection token is accepted on no `/api` route and gets the
    answer a request with no credential gets (`401`). The cited key test uses an
    administrator's key with every scope. (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireRole) (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskRoutesTellAKeyItNeedsASession) (test: backend/internal/server/handler_apikey_keys_cannot_make_keys_test.go#TestAdminCreateAPIKey_NoMachineCredentialCanCreateAnyKey) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute)

9a. `RequireLocalProof` is for clearing the links to an earlier identity provider; `PUT /admin/saml` and `PUT /admin/oidc` run the same check (`LocalProofOrRefuse`) when the body sends `keep_links_from`. It asks every time: the proof must be a password, a passkey or an authenticator code given on this server in the last two minutes (`LocalProofWindow`). An identity provider's word never counts, so the session records whether its last proof was single sign-on (`ProvedBySSO`, set and carried with `ProvedAt`). It answers `403 reauth_required` as `RequireRecentAuth` does, and the dialog offers no single sign-on for this action. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity") (src: backend/internal/middleware/reauth.go#RequireRecentAuth)

### Routes that ask for some bodies

12. `PATCH /admin/users/{id}` asks when the body changes the role, changes the email,
    sets `reset_mfa` to true, or sets `disabled` to false on a disabled account; a
    rename and disabling do not ask. The role the account already has is no change,
    and neither is its own address (compared trimmed and case-insensitively). The
    check runs after the other refusals (validation, the not-found and service-account
    refusals, the last-administrator and taken-address checks, and `409 own_account`)
    and before the first write, so a body that mixes a rename with a role change does
    neither. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_StepUp)
13. `PATCH /admin/webhooks/{id}` asks when the body sends a `url` different from the
    stored one, or `enabled: true` for a hook that is switched off. Switching a hook
    off, sending the address it already has, or `enabled: true` for a hook that is on
    asks nothing, and neither does a body that sets only `message_layouts` (a layout opens no destination). The handler asks early, after the `404` read and the body decode and
    before the address is judged, then decides again on the locked row inside the
    write (`webhookPatch.applyTo` returns `errNeedsProof`), and refuses with
    `reauth_required`, writing nothing, if the hook moved in between. `POST
    /admin/webhooks` also calls the rule in the handler, besides the route. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)") (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_EnablingADisabledHookAsksForFreshProof) (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_CreateAsksForFreshProof) (test: backend/internal/server/handler_webhook_race_test.go#TestWebhookUpdate_IsBuiltOnTheLockedRow)
14. `PATCH /admin/settings` asks when the body names any key whose writer is step-up
    (`admin.StepUpKeys`: 30 of the keys, two of them the write-only secrets
    `saml_key_pem` and `oidc_client_secret`). It asks after the `unknown_setting` and
    `readonly_setting` refusals and before any value is read, so nothing in the body,
    session-only keys included, is validated or written for a stale session. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/settings.go#StepUpKeys) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)

### Proving it again

15. `POST /me/reauth` takes `{"password"}` through `decodeJSON` (an unknown field is
    `400 unknown_field`); it is session only (`DenyMachineCredentials` on its group)
    and behind `RequireMFA`. In order, it reads the account, then answers
    `409 no_password` "this account has no password; confirm it another way" for an
    account with no password; reads `saml_enabled` with
    `admin.Service.ReadSAMLEnabled`, and a failed read is `500 internal_error` "an
    internal error occurred" through `handleError`, with no session written;
    answers `403 password_not_allowed` "a password cannot be used here; confirm with
    your identity provider" where sign-in would not accept a password
    (`user.IsLocalAuthAllowed`); answers `400 invalid_current_password` "current
    password is incorrect" for a wrong password (never 401); answers
    `401 unauthorized` "authentication required" if the session payload no longer
    decodes; and otherwise answers `204` after rewriting the session with `ProvedAt`
    now and every other field as it was. (src: backend/internal/server/handler_reauth.go#Server.handleReauth) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (src: backend/internal/server/routes.go#Server.meRouter) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_ProvesAndCarriesEverythingElse) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_ReadsOnlyThePassword) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_NoPasswordIs409) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_RefusedWhereSignInRefusesAPassword) (test: backend/internal/server/signin_policy_fault_test.go#TestReauth_AnUnreadableSAMLSwitchIs500)
16. A wrong password at `POST /me/reauth` spends the same per-account budget as a wrong
    current password at `PATCH /me/password`: the limiter key
    `auth:change-password:<user id>` on the sign-in limiter (`AUTH_RATE_LIMIT_PER_MINUTE`
    per minute), failures only, behind the same tarpit. A wrong password over the budget
    is `429 rate_limited` with `Retry-After`; the right password still answers `204`
    after the tarpit delay. (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/ratelimit/ratelimit.go#Limiter.storeKey) (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_WrongIsA400SpentAgainstTheChangePasswordBudget)
17. `GET /auth/oidc/login?reauth=1` sends `prompt=login` and `max_age=0` and marks the
    pre-login session; the callback then refuses with `/login?error=reauth_not_proved`
    unless `auth_time` is present, at most 5 minutes old and at most 1 minute ahead,
    and with `/login?error=reauth_wrong_account` when the provider names another
    account or an unknown subject, before anything is provisioned. The same-account
    check runs only when the session that asked holds a user (`sd.UserID` is set); the
    freshness check runs under `sd.ReauthRequested` alone. A refusal clears the spent
    OIDC state and the flag and keeps the rest of the session; a failed subject lookup
    goes to the callback's internal-failure path. (src: backend/internal/domain/auth/oidc.go#OIDCProvider.AuthorizationURLForReauth) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/auth/session.go#SSOFresh) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_StaleAuthTimeRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_AnotherAccountIsRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_RefusedBeforeAnythingIsProvisioned)
18. `GET /auth/saml/login?reauth=1` starts the flow on a per-request copy of the
    service provider with `ForceAuthn` true. Whether the answer is a re-authentication
    is decided from the request ID in the signed assertion (see [[saml]] rule 7); the
    session hand-over then applies the same
    freshness and same-account checks to `AuthnInstant`, or to the attribute named in `saml_auth_time_attribute` (redirects
    `/login?error=reauth_not_proved` and `/login?error=reauth_wrong_account`) before
    the allowed-domains read and the user upsert. With SAML not configured the login
    route answers `503 saml_not_configured`. (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin) (src: backend/internal/server/handler_auth.go#samlReauthQuery) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_ForceAuthnSent) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_StaleAuthnInstantRefused) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_AnotherAccountIsRefused)
19. `GET /me` reports `reauth_methods`, in the order `password`, `totp`, `passkey`,
    `sso`, possibly empty: `password` when the account has one and sign-in accepts it,
    `totp` when MFA is enabled, `passkey` when it holds a passkey and passkeys work
    here, `sso` when a bound provider is reachable now (SAML preferred when both are,
    OIDC only for a role that may sign in without SAML). `reauth_sso` names the
    provider when `sso` is listed. The list is never null for a session (it starts as an
    empty list). A machine credential gets neither field. The handler reads
    `saml_enabled` with `admin.Service.SAMLEnabled`, which takes a failed read as off
    (edge case 10). A failed passkey count is logged as a warning and leaves `passkey`
    out, and the answer is still `200`. (src: backend/internal/server/handler_reauth.go#Server.reauthMethods) (src: backend/internal/server/handler_me.go#Server.handleGetMe) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_ReauthMethods) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_ReauthSSO) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_NeedsBackupFactor_IsFalseWhenThePasskeysCannotBeCounted)
    SAML is listed, and a SAML sign-in proves anything, only while sign-in requests are signed and an administrator has confirmed that the identity provider refuses unsigned ones (see [[saml]] rule 4).
20. `GET /me` sets `needs_backup_factor` for an administrator with no password, no
    TOTP and no passkey; it is false when the passkeys could not be counted. (src: backend/internal/server/handler_me.go#Server.meView) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_NeedsBackupFactor) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_NeedsBackupFactor_IsFalseWhenThePasskeysCannotBeCounted)

### The web client

21. The API client catches `403 reauth_required` (except on the proof calls
    `/me/reauth`, `/auth/local/mfa/verify` and `/auth/local/passkey/finish`), opens
    one shared dialog however many requests were refused, and on success re-sends
    each refused request once, unchanged; a refusal of that resend is the answer, and
    on cancel the original refusal goes back to the page. Each request records, when it
    is sent, how many session-rotating calls (the proofs, the enrolment routes,
    `PATCH /me/password`, `POST /auth/local/passkey/start` and a passkey delete) have
    settled in the tab; a `reauth_required` for a request sent before a rotation that
    has settled since is re-sent once without asking, and asks as usual if that resend
    is refused too. (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/reauth.ts#reauth) (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog) (test: frontend/src/lib/reauth.test.ts#"is one pending promise however many ask") (test: frontend/src/api/client.reauth.test.ts#"shares one dialog between requests refused at once, and sends both again") (test: frontend/src/api/client.reauth.test.ts#"gives the page the original refusal when the person cancels") (test: frontend/src/api/client.reauth.test.ts#"asks only once for one request: a second refusal after the retry is the answer") (test: frontend/src/api/client.reauth.test.ts#"does not open the dialog for the calls that prove it, which would wait on themselves") (test: frontend/src/api/client.reauth.test.ts#"is sent again without a second dialog") (test: frontend/src/api/client.reauth.test.ts#"still asks, once, when the resend is refused as well") (test: frontend/e2e/reauth-dialog.spec.ts#"proving it sends the request again and the confirmation finishes") (test: frontend/e2e/reauth-dialog.spec.ts#"Escape closes it and the page shows the refusal like any other error")
22. Adding a passkey on the Account page never asks the browser for a passkey in a click
    that a proof interrupted, because Safari refuses `navigator.credentials.create`
    outside a click (#632). `prepareRegistration` posts `/me/passkeys/register/start`
    and decodes the options without touching the browser, and sets `proved` when a
    "Confirm it's you" dialog was answered while it fetched (`proofsAnswered` moved). A
    plain add fetches inside the click and calls the browser at once, unless `proved` is
    set: then it holds the options and shows a panel whose button the person clicks
    again. After the second-factor panel (a `403 mfa_required` answered mid-session) the
    page fetches the options once and waits for that button; nothing is fetched on page
    load or on a timer. Held options are used only while `registrationUsable` holds:
    younger than `REGISTRATION_MAX_AGE_MS` (3 minutes; the server forgets a staged
    challenge after 5) and with `rotationCount` unchanged since they were fetched;
    otherwise the button reads "Prepare again" and fetches afresh. (src: frontend/src/api/passkeys.ts#prepareRegistration) (src: frontend/src/api/passkeys.ts#registrationUsable) (src: frontend/src/api/passkeys.ts#REGISTRATION_MAX_AGE_MS) (src: frontend/src/api/client.ts#rotationCount) (src: frontend/src/api/client.ts#proofsAnswered) (src: frontend/src/pages/AccountPage.tsx#PasskeySection) (test: frontend/src/api/passkeys.test.ts#"prepareRegistration asks the server for options and does not touch the browser") (test: frontend/src/api/passkeys.test.ts#"registrationUsable: fresh, too old, and after a session-rotating call in this tab") (test: frontend/src/pages/account-passkey-after-step-up.test.tsx#"after a step-up it fetches the options once, and the click creates the key before anything is awaited") (test: frontend/src/pages/account-passkey-after-step-up.test.tsx#"options older than the challenge allows are not used: the button prepares again, and the next click adds") (test: frontend/src/pages/account-passkey-after-step-up.test.tsx#"still starts inside the click, and a finished add ends in the list")

## Edge cases

1. A machine credential that reaches `POST /me/reauth`: `403 session_required`. (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired)
2. A half-signed-in session at `POST /me/reauth`: refused by `RequireMFA` with
   `403 mfa_required`, told to finish signing in. (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_HalfSignedInIsMFARequired)
3. An OIDC `?reauth=1` callback whose ID token has no `auth_time`: refused
   `reauth_not_proved`, the existing session kept. (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_MissingAuthTimeRefused)
4. An ordinary (not `reauth=1`) OIDC sign-in with an old `auth_time`: it signs in,
   and the proof carries the old time. (test: backend/internal/server/stepup_sso_test.go#TestOIDCSignIn_OldAuthTimeIsNotRefusedWithoutReauth)
5. A SAML attribute that tries to name the authentication time: ignored; only
   `AuthnInstant` counts. (test: backend/internal/server/stepup_sso_test.go#TestSAMLSignIn_AnAttributeCannotChooseTheAuthnInstant)
6. A proof 3 hours in the future (a bad clock): not a proof. (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window)
7. `PATCH /admin/users/{id}` with `disabled: false` on an account that is already
   enabled: asks nothing and writes nothing. (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_DisabledFalseOnAnEnabledAccountWritesNothing)
8. No session at `POST /me/reauth`: `401 unauthorized`. (test: backend/internal/server/stepup_reauth_test.go#TestReauth_RequiresASession)
9. `PATCH /me/password` with the right current password while the `saml_enabled` read
   fails: `500 internal_error`, logged, and nothing changes: not the password, the
   sessions or `ProvedAt`, and the wrong-password budget is not spent. `POST
   /me/reauth` answers the same fault `500` (rule 15). (test: backend/internal/server/signin_policy_fault_test.go#TestChangePassword_AnUnreadableSAMLSwitchIs500AndChangesNothing) (src: backend/internal/server/handler_me.go#Server.handleChangePassword)

10. `GET /me` while the `saml_enabled` read fails: the failure is read as off, so
    `reauth_methods` can list `password` for a staff or requester account under
    "Require SAML for staff and users", and a `POST /me/reauth` from the dialog then
    meets the same fault as `500`. (src: backend/internal/server/handler_reauth.go#Server.reauthMethods) (src: backend/internal/domain/admin/service.go#Service.SAMLEnabled)

    > [!question] No test pins this.

11. A stale session's `PATCH /admin/webhooks/{id}` that changes only the events, switches
    the hook off, or sends the stored address: `200`, no proof asked. (test: backend/internal/server/handler_webhook_session_only_test.go#TestWebhook_URLChangeAsksForFreshProof)
12. A stale session's `PATCH /admin/settings` that names a step-up key beside an unknown
    or read-only key: `400 unknown_setting` or `400 readonly_setting`, before the proof
    is asked for. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)

## Flows

```mermaid
sequenceDiagram
    participant P as Page
    participant C as API client
    participant S as Server
    participant D as ReauthDialog
    P->>C: POST /api/v1/me/api-keys
    C->>S: request (cookie)
    S-->>C: 403 reauth_required
    C->>D: reauth.request() (shared promise)
    D->>S: POST /me/reauth, or a TOTP or passkey proof, or SSO ?reauth=1
    S-->>D: 204 (session rewritten, ProvedAt now)
    D-->>C: settle(true)
    C->>S: same request again, once
    S-->>C: 201
    C-->>P: result
```

The SPA's step-up retry, as the axios interceptor and the dialog do it. The `204` is
the answer of `POST /me/reauth`; the TOTP and passkey proof routes' answers are not
drawn and were not checked for this diagram. An SSO proof leaves the page; the person
presses the button again on return. (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/reauth.ts#reauth)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/me/reauth` | `reauthenticate` (src: docs/api/openapi.yaml#reauthenticate) | a signed-in session that passed MFA; machine credentials refused |
| GET | `/api/v1/auth/oidc/login?reauth=1` | `oidcLogin` (src: docs/api/openapi.yaml#oidcLogin) | public; see [[oidc]] |
| GET | `/api/v1/auth/saml/login?reauth=1` | `samlLogin` (src: docs/api/openapi.yaml#samlLogin) | public; see [[saml]] |

The always-ask and conditional routes are listed in rules 9 and 12 to 14, with their
capability cells in [[route-map]] and [[capability-table]]. (spec: DESIGN.md, section "Routes: one table of who may call what")

The OpenAPI document carries 23 operation-level `x-ghd-step-up: always` marks and 3
`conditional` marks (counted at the operation's indent; the string also appears in
descriptions). `TestOpenAPISpec_AuthMatchesRouter` requires `always` where the router
refuses a stale session, `conditional` where the route-policy row says so, no mark
anywhere else, and the word `reauth_required` in the `403` description of every marked
operation. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter) The
step-up routes' operationIds are left for [[route-map]].

### MCP tools

Not applicable: no MCP tool is a twin of a step-up route (the eleven tools read and
write tickets and read the catalogue). A browser session is admitted on `/mcp` as well
as machine credentials and connection tokens (`server/server.go#Server.ProtectMCP`
puts `SessionAuth` in the chain), so this rests on the tool list, not on who may call.
(src: backend/internal/server/server.go#Server.ProtectMCP)

### UI

`frontend/src/components/ReauthDialog.tsx` (the dialog, mounted at the app root),
`frontend/src/lib/reauth.ts` (the shared pending promise), `frontend/src/api/client.ts`
(the interceptor). See [[api-client-and-data]].

## Configuration

None. The windows are constants by design: a setting would let a session with
administrator rights widen the window for its own actions. (src: backend/internal/domain/auth/session.go#RecentAuthWindow)

## Events and audit

`POST /me/reauth` writes no audit entry (checked in its handler). The other proof paths
were not checked for audit writes here. The audited actions behind the routes write
their own entries; see [[audit]].

## Security notes

- A borrowed session with no fresh proof cannot mint a key, add a factor, approve a
  connection, open a webhook or change who may sign in. Enrolment routes ask too,
  so a borrowed session cannot enrol its own authenticator to manufacture a proof.
- A restricted session (one that passed MFA but does not prove a factor the account
  holds now) reaches no step-up route and not `POST /me/reauth`: the cleanup gate
  answers them `403 mfa_cleanup_required` before the route. Its way back is a code or
  passkey at the sign-in verify routes, and ending the restricted sessions
  (`POST /me/sessions/end-unverified`) asks for no fresh proof. See
  [[authn-overview#Rules]] rule 27.
- An SSO-only administrator whose provider fails cannot prove anything; the way back
  is another administrator or `server unlock <email>`. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
- The decision record is [[adr-0010-fresh-proof-for-credentials]].

> [!question] DESIGN.md says: "Actions that only remove someone else's access never
> ask: incident response must not wait for a prompt." The same section's list of
> routes that always ask names "the three administrator deletes of connections
> (`DELETE /admin/connections`, `DELETE /admin/users/{id}/connections` and
> `DELETE /admin/users/{id}/connections/{grantId}`)", and the code wraps each of the
> three in `RequireRecentAuth` in `routes.go`. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") (src: backend/internal/server/routes.go#Server.adminRouter)

## Tests that pin it

- `backend/internal/middleware/reauth_test.go#TestRecentAuth_Window`: the window's edges and the clock skew (DB-free).
- `backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals`: the three refusals, from the middleware and the function (DB-free).
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts`: 25 always, 3 conditional (DB-free).
- `backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof`: nineteen of the twenty-five always-ask routes refuse a stale session; the others have their own tests (rule 9).
- `backend/internal/server/stepup_signin_test.go#TestProvedAt_EnrolmentNeverRefreshesIt`: enrolment is not a proof.
- `backend/internal/server/stepup_sso_test.go#TestOIDCReauth_FreshAuthTimeProves`: a fresh provider time proves.
- `backend/internal/server/signin_policy_fault_test.go#TestReauth_AnUnreadableSAMLSwitchIs500`: an unreadable `saml_enabled` at `POST /me/reauth` is `500 internal_error` and writes no session.
- `backend/internal/server/handler_webhook_race_test.go#TestWebhookUpdate_IsBuiltOnTheLockedRow`: the webhook step-up is decided again on the locked row.
- `backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk`: every step-up settings key asks, and nothing beside it is written.
- `frontend/src/api/client.reauth.test.ts` and `frontend/src/pages/account-passkey-after-step-up.test.tsx`: the client's retry and the passkey add after a proof (rules 21 and 22), including the case `after "Confirm it's you" the options are held: create waits for the click, then runs once with the resent options`.

## Rebuild checklist

- [ ] C1 the session payload field listed
- [ ] C2 the re-authentication routes listed with operationIds; the step-up routes listed, their operationIds left to [[route-map]]
- [ ] C3 n/a: no MCP path reaches a step-up route
- [ ] C4 n/a: no setting or environment variable
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 no audit entry for a proof
- [ ] C7 dialog, store and interceptor named
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0010-fresh-proof-for-credentials]] linked
- [ ] C10 open questions flagged
- [ ] C11 windows, setters, routes and refusal codes stated here
- [ ] A rebuild answers: a 16-minute-old proof gets `403 reauth_required`; an administrator's key that holds the route's scope gets `403 session_required` (one without it gets `403 insufficient_scope`); enrolment does not refresh the proof; `?reauth=1` with a stale provider time is refused and the session kept

## Open questions

- Open: the DESIGN.md disagreement on the administrator's deletes of connections,
  recorded in Security notes.
- Open: edge case 10 (a failed `saml_enabled` read taken as off by `GET /me`, where
  `POST /me/reauth` and `PATCH /me/password` answer `500`) is pinned by no test.
