---
title: Fresh proof and re-authentication
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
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
SSO re-authentication, `GET /me`'s `reauth_methods`, the SPA dialog and retry.

Out: how a session is created and stored ([[sessions-and-jwt]]); each factor's own
rules ([[mfa-totp]], [[passkeys]], [[local-auth-and-passwords]]); SSO sign-in in
general ([[oidc]], [[saml]]); the settings that are step-up keys ([[settings-keys]],
[[adr-0019-settings-one-table]]); webhook edits ([[webhooks]]).

## Concepts

- [[glossary#Fresh proof]]: `ProvedAt` no older than 15 minutes.
- [[glossary#Step-up]]: a route or body that asks for a fresh proof.
- [[glossary#Machine credential]]: always refused by the rule, with
  `403 session_required`.
- [[glossary#SSO]]: a sign-in through OIDC or SAML; it can also answer a
  re-authentication.

## Data

| Table | Role here | Data note |
|---|---|---|
| `sessions` | `ProvedAt` is a field of the session payload (`auth.SessionData`), so it needs no column | [[data-identity-and-sessions#sessions]] |
| `rate_limit_counters` | `POST /me/reauth` spends the `auth:change-password:<user id>` budget on a wrong password | [[data-instance-and-misc]] |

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
   password for the account (`user.IsLocalAuthAllowed`); otherwise it keeps the
   earlier value. (src: backend/internal/server/handler_me.go#provedByPassword) (test: backend/internal/server/stepup_reauth_test.go#TestChangePassword_ProvesOnlyWhereSignInAcceptsAPassword)
7. An SSO sign-in sets `ProvedAt` to the provider's own time (OIDC `auth_time`, SAML
   `AuthnInstant`), never later than now, and to zero when the provider gave no time;
   except that a sign-in that leaves the session pending for a second factor is
   stamped now. (src: backend/internal/domain/auth/session.go#SSOProvedAt) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_OIDCSignIn) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_SSOPendingEnrolment) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
8. Enrolling a factor does not set the proof: TOTP enrolment confirm and passkey
   registration carry the earlier value, and every other rewrite of a session carries
   it unchanged. A session that an owner's own change leaves owing an enrolment (the
   removal of the account's last factor under a role that requires one, or a correct
   code from a restricted session in a passkey-required role whose account holds no
   passkey) keeps its `ProvedAt` and gets an enrolment deadline of 15 minutes from now,
   cut back to `ProvedAt` plus 15 minutes when that is sooner, so the enrolment routes'
   `RequireRecentAuth` holds for the whole window. (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) (test: backend/internal/domain/auth/owingenrolment_test.go#TestOwingEnrolment) (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode) (src: backend/internal/domain/auth/session.go#SessionData.ProvedAt) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_EnrolmentNeverRefreshesIt) (test: backend/internal/server/stepup_passkey_handler_test.go#TestProvedAt_PasskeyRegisterHandlerNeverRefreshesIt) (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_CarriedByEveryRewrite)

### Routes that always ask

9. Twenty-one routes are wrapped in `RequireRecentAuth` in `routes.go`:
   `POST /admin/users`, `POST /admin/users/{id}/password`,
   `DELETE /admin/users/{id}/passkeys/{credId}`, `DELETE /admin/users/{id}/connections`,
   `DELETE /admin/users/{id}/connections/{grantId}`, `DELETE /admin/connections`,
   `PUT /admin/saml`, `PUT /admin/oidc`, `POST /admin/api-keys`,
   `POST /admin/oauth-clients`, `POST /admin/oauth-clients/{id}/rotate-secret`,
   `POST /admin/webhooks`, `POST /admin/webhooks/{id}/reapprove`,
   `PUT /admin/email-templates/{name}`, `POST /connect/approve`, `POST /me/mfa/enroll`,
   `POST /me/mfa/enroll/confirm`, `POST /me/passkeys/register/start`,
   `POST /me/passkeys/register/finish`, `DELETE /me/passkeys/{id}` and
   `POST /me/api-keys` (all under `/api/v1`). Counted by grep of `RequireRecentAuth` on
   route lines in `routes.go` (23 matches, two of them comments). `TestRoutes_AlwaysAskForAFreshProof`
   probes seventeen of them with a stale session. The other four are `POST /connect/approve`
   and the three administrator deletes of connections (`DELETE /admin/connections`,
   `DELETE /admin/users/{id}/connections`, `DELETE /admin/users/{id}/connections/{grantId}`),
   which `TestAdminConnections_DisconnectEveryoneFromApp`, `TestAdminConnections_DisconnectAll`
   and `TestAdminConnections_DisconnectAPersonAndOne` probe with a `reauth_required` answer. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/routes.go#Server.connectRouter) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof) (test: backend/internal/server/handler_connect_test.go#TestConsent_StaleProofAsks)
10. The route-policy table holds 21 `always` rows and 3 `conditional` rows, pinned by a
    count test, and the router walk refuses an `always` row that does not refuse a
    session whose proof is 30 minutes old. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (test: backend/internal/server/stepup_probe_test.go#TestProbeRoute_MeasuresStepUp)
11. An always-ask route answers a machine credential `403 session_required`. Every one of
    them also carries `DenyMachineCredentials` (on the route line or on its group),
    and `RequireRecentAuth` refuses a machine credential by itself, so a route
    wrongly opened to keys still fails closed. (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskRoutesTellAKeyItNeedsASession)

### Routes that ask for some bodies

12. `PATCH /admin/users/{id}` asks when the body changes the role, changes the email,
    sets `reset_mfa` to true, or sets `disabled` to false on a disabled account; a
    rename and disabling do not ask. The check runs after the other refusals and
    before the first write. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_StepUp)
13. `PATCH /admin/webhooks/{id}` asks when the body sends a `url` different from the
    stored one, or `enabled: true` for a hook that is switched off. The handler asks
    early, then decides again on the locked row inside the write, and refuses with
    `reauth_required` if the hook moved in between. `POST /admin/webhooks` also calls
    the rule in the handler, besides the route. (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
14. `PATCH /admin/settings` asks when the body names any key whose writer is step-up
    (`admin.StepUpKeys`). (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/settings.go#StepUpKeys)

### Proving it again

15. `POST /me/reauth` takes `{"password"}` through `decodeJSON`; it is session only and
    behind `RequireMFA`. It answers `409 no_password` for an account with no password,
    `403 password_not_allowed` where sign-in would not accept a password,
    `400 invalid_current_password` for a wrong password (never 401), `500` through `handleError` when the
    `saml_enabled` read fails (`ReadSAMLEnabled`, before the sign-in check), and `204` after
    rewriting the session with `ProvedAt` now and every other field as it was. (src: backend/internal/server/handler_reauth.go#Server.handleReauth) (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_ProvesAndCarriesEverythingElse) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_NoPasswordIs409) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_RefusedWhereSignInRefusesAPassword)
16. A wrong password at `POST /me/reauth` spends the same per-account budget as a wrong
    current password at `PATCH /me/password`: the limiter key
    `auth:change-password:<user id>`, failures only, behind the same tarpit. (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/ratelimit/ratelimit.go#Limiter.storeKey) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_WrongIsA400SpentAgainstTheChangePasswordBudget)
17. `GET /auth/oidc/login?reauth=1` sends `prompt=login` and `max_age=0` and marks the
    pre-login session; the callback then refuses with `/login?error=reauth_not_proved`
    unless `auth_time` is present, at most 5 minutes old and at most 1 minute ahead,
    and with `/login?error=reauth_wrong_account` when the provider names another
    account or an unknown subject, before anything is provisioned. The same-account
    check runs only when the session that asked holds a user (`sd.UserID` is set); the
    freshness check runs under `sd.ReauthRequested` alone. (src: backend/internal/domain/auth/oidc.go#OIDCProvider.AuthorizationURLForReauth) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/auth/session.go#SSOFresh) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_StaleAuthTimeRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_AnotherAccountIsRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_RefusedBeforeAnythingIsProvisioned)
18. `GET /auth/saml/login?reauth=1` starts the flow on a per-request copy of the
    service provider with `ForceAuthn` true and a return path of
    `/api/v1/auth/saml/complete?reauth=1`; the session hand-over applies the same
    freshness and same-account checks to `AuthnInstant`. (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin) (src: backend/internal/server/handler_auth.go#samlReauthQuery) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_ForceAuthnSent) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_StaleAuthnInstantRefused) (test: backend/internal/server/stepup_sso_test.go#TestSAMLReauth_AnotherAccountIsRefused)
19. `GET /me` reports `reauth_methods`, in the order `password`, `totp`, `passkey`,
    `sso`, possibly empty: `password` when the account has one and sign-in accepts it,
    `totp` when MFA is enabled, `passkey` when it holds a passkey and passkeys work
    here, `sso` when a bound provider is reachable now (SAML preferred when both are,
    OIDC only for a role that may sign in without SAML). `reauth_sso` names the
    provider when `sso` is listed. The list is never null for a session (it starts as an
    empty list), and a failed passkey count leaves `passkey` out. A machine credential gets
    neither field. (src: backend/internal/server/handler_reauth.go#Server.reauthMethods) (src: backend/internal/server/handler_me.go#Server.handleGetMe) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_ReauthMethods) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_ReauthSSO)
20. `GET /me` sets `needs_backup_factor` for an administrator with no password, no
    TOTP and no passkey; it is false when the passkeys could not be counted. (src: backend/internal/server/handler_me.go#Server.meView) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_NeedsBackupFactor) (test: backend/internal/server/stepup_reauth_test.go#TestGetMe_NeedsBackupFactor_IsFalseWhenThePasskeysCannotBeCounted)

### The web client

21. The API client catches `403 reauth_required` (except on the proof calls
    `/me/reauth`, `/auth/local/mfa/verify` and `/auth/local/passkey/finish`), opens
    one shared dialog however many requests were refused, and on success re-sends
    each refused request once, unchanged; on cancel the original refusal goes back to
    the page. A refusal for a request sent before a proof that has since landed is
    re-sent once without asking. (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/reauth.ts#reauth) (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog) (test: frontend/src/lib/reauth.test.ts#"is one pending promise however many ask") (test: frontend/e2e/reauth-dialog.spec.ts#"proving it sends the request again and the confirmation finishes") (test: frontend/e2e/reauth-dialog.spec.ts#"Escape closes it and the page shows the refusal like any other error")

22. Adding a passkey after a proof fetches the registration options before the person has clicked: `prepareRegistration` posts `/me/passkeys/register/start` and decodes the options without touching the browser ceremony, so the ceremony waits for a click. Prepared options are used only while `registrationUsable` holds: younger than `REGISTRATION_MAX_AGE_MS` (3 minutes) and with the session-rotation count unchanged since they were fetched (`rotationCount`). (src: frontend/src/api/passkeys.ts#prepareRegistration) (src: frontend/src/api/passkeys.ts#registrationUsable) (src: frontend/src/api/client.ts#rotationCount) (test: frontend/src/api/passkeys.test.ts#"registrationUsable: fresh, too old, and after a session-rotating call in this tab") (test: frontend/src/pages/account-passkey-after-step-up.test.tsx#"after a step-up it fetches the options once, and the click creates the key before anything is awaited")

## Edge cases

1. A machine credential that reaches `POST /me/reauth`: `403 session_required`. (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired)
2. A half-signed-in session at `POST /me/reauth`: refused by `RequireMFA`, told to
   finish signing in. (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_HalfSignedInIsMFARequired)
3. An OIDC `?reauth=1` callback whose ID token has no `auth_time`: refused
   `reauth_not_proved`, the existing session kept. (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_MissingAuthTimeRefused)
4. An ordinary (not `reauth=1`) OIDC sign-in with an old `auth_time`: it signs in,
   and the proof carries the old time. (test: backend/internal/server/stepup_sso_test.go#TestOIDCSignIn_OldAuthTimeIsNotRefusedWithoutReauth)
5. A SAML attribute that tries to name the authentication time: ignored; only
   `AuthnInstant` counts. (test: backend/internal/server/stepup_sso_test.go#TestSAMLSignIn_AnAttributeCannotChooseTheAuthnInstant)
6. A proof 3 hours in the future (a bad clock): not a proof. (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window)
7. `PATCH /admin/users/{id}` with `disabled: false` on an account that is already
   enabled: asks nothing and writes nothing. (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_DisabledFalseOnAnEnabledAccountWritesNothing)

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
capability cells in [[route-map]] and [[capability-table]]. In OpenAPI they carry
`x-ghd-step-up: always` or `conditional`, which `TestOpenAPISpec_AuthMatchesRouter`
holds to the table, according to DESIGN.md. (spec: DESIGN.md, section "Routes: one table of who may call what")

The OpenAPI document carries 21 operation-level `x-ghd-step-up: always` marks and 3
`conditional` marks. `TestOpenAPISpec_AuthMatchesRouter` compares each operation's mark
with the route policy and with the measured probe. (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter) The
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

> [!question] DESIGN.md says "Actions that only remove someone else's access never
> ask: incident response must not wait for a prompt", yet its own list of always-ask
> routes, and the code, include three routes that only remove access: the three
> administrator deletes of connections (`DELETE /admin/connections`, `DELETE
> /admin/users/{id}/connections`, `DELETE /admin/users/{id}/connections/{grantId}`).
> The two passkey deletes (`DELETE /admin/users/{id}/passkeys/{credId}` and `DELETE
> /me/passkeys/{id}`) remove a way to sign in, which DESIGN.md's rule also names; both
> routes ask. Disabling an account does not ask. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)") (src: backend/internal/server/routes.go#Server.adminRouter)

## Tests that pin it

- `backend/internal/middleware/reauth_test.go#TestRecentAuth_Window`: the window's edges and the clock skew (DB-free).
- `backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals`: the three refusals, from the middleware and the function (DB-free).
- `backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts`: 21 always, 3 conditional (DB-free).
- `backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof`: seventeen of the twenty-one always-ask routes refuse a stale session; the other four have their own tests (rule 9).
- `backend/internal/server/stepup_signin_test.go#TestProvedAt_EnrolmentNeverRefreshesIt`: enrolment is not a proof.
- `backend/internal/server/stepup_sso_test.go#TestOIDCReauth_FreshAuthTimeProves`: a fresh provider time proves.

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
- [ ] A rebuild answers: a 16-minute-old proof gets `403 reauth_required`; a key gets `403 session_required`; enrolment does not refresh the proof; `?reauth=1` with a stale provider time is refused and the session kept

## Open questions

Open: the DESIGN and code disagreement on the administrator's deletes, recorded in Security notes.
