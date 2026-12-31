---
title: "ADR-0010: Making a credential needs a proof of identity from the last 15 minutes; disabling an account never does"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/middleware/reauth.go
  - backend/internal/domain/auth/session.go
  - backend/internal/server/routes.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_settings.go
design_sections:
  - Fresh proof for actions that make credentials (C-02)
  - Webhooks (C-08, DE-7, C-15)
migrations: []
openapi_tags: []
aliases: [ADR-0010, fresh proof for credentials]
---
# ADR-0010: Making a credential needs a proof of identity from the last 15 minutes; disabling an account never does

- **Decision status:** Proposed
- **Date:** 2026-11-28 (the window first appears in source in commit aedad10a, "feat(auth): step-up core, explicit credential wins, requester keys authenticate nobody (C-02, UXP-13, C-03)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. DESIGN names the review finding that raised it (C-02, 1.3.0) and no owner ruling.

## Context

A session lasts seven days. A borrowed session, from an unlocked laptop or a stolen cookie, could mint an API key that lives up to two years and survives the session's revocation. DESIGN gives that as the reason. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")

Incident response must not wait for a prompt. Removing someone's access is the action that has to be quick, and DESIGN says so. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")

## Decision

An action that makes or replaces a way to act as someone needs a proof of identity from the last 15 minutes. The window is `auth.RecentAuthWindow`, a constant with no setting. (src: backend/internal/domain/auth/session.go#RecentAuthWindow)

DESIGN lists the actions that ask:

- creating or replacing a way to act as someone (API keys, OAuth clients and their secrets);
- adding, replacing or removing a way to sign in (MFA enrolment, passkey registration and removal, an administrator's password set);
- deciding who may authenticate (SAML and OIDC configuration, creating users, clearing an account's single sign-on binding, and exempting an administrator from the allowed-domain list);
- opening a standing channel that outlives the session (a webhook, a connection approval, an email template).

Removing someone else's access is a different rule. DESIGN's general sentence says that actions which only remove someone else's access never ask, but five removal routes do ask: `DELETE /admin/users/{id}/passkeys/{credId}`, `DELETE /admin/users/{id}/connections`, `DELETE /admin/users/{id}/connections/{grantId}`, `DELETE /admin/connections` and the person's own `DELETE /me/passkeys/{id}`. (`DELETE /admin/users/{id}/sso-binding` asks as well; it clears a binding so the next single sign-on links the account again, which is not a plain removal.) Disabling an account does not ask. See the question below. The window constants are `RecentAuthWindow` (15 minutes), `SSOFreshProofWindow` (5 minutes, for a sign-in started as a re-authentication) and `ProofClockSkew` (1 minute, how far ahead of the server's clock a proof may be). (src: backend/internal/domain/auth/session.go#ProofClockSkew) (src: backend/internal/domain/auth/session.go#SSOFreshProofWindow)

The proof is `SessionData.ProvedAt`. It is set by a password sign-in; a second-factor code or passkey from a factor the account already had; an OIDC sign-in or a SAML re-authentication at the moment the provider says it authenticated the person (the OIDC `auth_time` claim or the SAML `AuthnInstant`, never taken as later than now; an OIDC sign-in whose ID token has no `auth_time` carries no proof, and an ordinary SAML sign-in carries none whatever its assertion says); a password change on the Account page, but only where sign-in would accept a password for the account (otherwise the earlier value is kept); signup verification, which sets the password; and `POST /me/reauth`. One SSO exception: an SSO sign-in that leaves the session pending for a second factor is stamped with the time of the sign-in, whatever the provider said. Enrolling a factor does not set it. A session saved before `ProvedAt` existed has a zero value and fails closed. (src: backend/internal/server/handler_me.go#provedByPassword) (test: backend/internal/server/signin_policy_fault_test.go#TestChangePassword_AnUnreadableSAMLSwitchIs500AndChangesNothing) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/domain/auth/session.go#SSOProvedAt) (src: backend/internal/domain/auth/session.go#SessionData) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")

The password-change case above holds only where `saml_enabled` says sign-in accepts a password for the account. `handleChangePassword` reads that setting with the erroring reader (`ReadSAMLEnabled`) before it checks the password or writes anything, so a failed read answers 500 with nothing changed, and is never taken as "SAML off" (a read that fails used to stamp a fresh proof for an account whose sign-in refuses a password; #755 closed it). `GET /me`'s list of reauth methods still reads the setting with the fail-open reader, which lists one method fewer on a fault. (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (src: backend/internal/server/handler_reauth.go#Server.reauthMethods) (src: backend/internal/server/handler_me.go#provedByPassword)

The rule itself is one function. `RecentAuth` refuses a missing actor, a machine credential and a zero proof. It refuses a proof more than the clock-skew allowance ahead, and a proof older than the window. (src: backend/internal/middleware/reauth.go#RecentAuth)

A person refreshes the proof in one of three ways. With a password, `POST /me/reauth` answers `204` and rewrites the session with `ProvedAt` now; a wrong password is `400 invalid_current_password` and spends the same per-account budget as `PATCH /me/password`. That route is session only and sits behind `RequireMFA`. It answers `409 no_password` for an account with no password and `403 password_not_allowed` where sign-in would refuse a password for the account; the setting that decides this (`saml_enabled`) is read with an error return, so a failed read is a `500` and not a guess. (src: backend/internal/server/handler_reauth.go#Server.handleReauth) With a factor the account already holds, a second-factor code or a passkey sets the proof as listed above. Through the identity provider, `GET /auth/oidc/login?reauth=1` or `GET /auth/saml/login?reauth=1` asks the provider again, and the answer counts only if the provider's time is present, at most 5 minutes old and at most 1 minute ahead (`SSOFresh`). (src: backend/internal/domain/auth/session.go#SSOFresh) `GET /me` lists which of the four methods (`password`, `totp`, `passkey`, `sso`) the account can use now. (src: backend/internal/server/handler_reauth.go#Server.reauthMethods) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")

Routes ask in one of two ways:

- Always ask: `RequireRecentAuth` wraps the route. It refuses a machine credential with `403 session_required`, and a stale or missing proof with `403 reauth_required`. A request with no actor at all is answered `401 unauthorized`. (src: backend/internal/middleware/reauth.go#RequireRecentAuth)
- Ask for some bodies: the handler calls `RecentAuthOrRefuse`, the same function, only when the body changes a sensitive field. Three routes do this. `PATCH /admin/users/{id}` asks when the body changes the role or the email, sets `reset_mfa` to true, or re-enables a disabled account; a rename and disabling do not ask. `PATCH /admin/webhooks/{id}` asks when the body changes the `url` or turns on a hook that is switched off; a change to the message layouts (#697) asks for nothing, because a layout opens no destination. `PATCH /admin/settings` asks when the body names a step-up key (`admin.StepUpKeys`); at 075d1109 that is 29 of the 78 known settings keys (every key whose writer is `WriterStepUp`), the two newest being `saml_mfa_profile` and `oidc_mfa_profile`. (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

The always-ask routes are wired with `RequireRecentAuth` in `routes.go`. The route-policy test table lists 25 always-ask rows and 3 conditional rows: `POST /api/v1/admin/api-keys`, `PUT /api/v1/admin/email-templates/{name}`, `POST /api/v1/admin/oauth-clients`, `POST /api/v1/admin/oauth-clients/{id}/rotate-secret`, `PUT /api/v1/admin/oidc`, `PUT /api/v1/admin/saml`, `DELETE /api/v1/admin/oidc/links`, `DELETE /api/v1/admin/saml/links`, `POST /api/v1/admin/users`, `DELETE /api/v1/admin/users/{id}/connections`, `DELETE /api/v1/admin/users/{id}/connections/{grantId}`, `DELETE /api/v1/admin/users/{id}/passkeys/{credId}`, `DELETE /api/v1/admin/users/{id}/sso-binding`, `PUT /api/v1/admin/users/{id}/domain-exemption`, `POST /api/v1/admin/users/{id}/password`, `POST /api/v1/admin/webhooks`, `POST /api/v1/admin/webhooks/{id}/reapprove`, `DELETE /api/v1/admin/connections`, `POST /api/v1/connect/approve`, `POST /api/v1/me/api-keys`, `POST /api/v1/me/mfa/enroll`, `POST /api/v1/me/mfa/enroll/confirm`, `POST /api/v1/me/passkeys/register/start`, `POST /api/v1/me/passkeys/register/finish`, `DELETE /api/v1/me/passkeys/{id}`. The conditional rows are `PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}` and `PATCH /api/v1/admin/webhooks/{id}`. (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter)

## Consequences

- A person who wants to make a key, add a factor or approve a connection enters their password or code again if their last proof is over 15 minutes old.
- A machine credential never passes these routes, so an API key cannot make a credential even while it is valid.
- The window is the same for every route. A rebuilder cannot tune it per action.

> [!question] DESIGN says "Actions that only remove someone else's access never ask: incident response must not wait for a prompt." DESIGN's own list of always-ask routes includes the five removal routes named in the Decision: the administrator's passkey removal, the three administrator connection deletes (`handleDeleteUserConnections`, `handleDeleteUserConnection` and `handleDeleteAllConnections`), and the person's own passkey removal (`handleDeletePasskey`). The code follows the list, not the sentence. The owner needs to decide which is meant.

## Since then

A second-factor code sets the proof only once it is accepted. Since the TOTP replay rule (#728), a code whose time step is at or before the last step the account accepted is refused, even when it is right. The refusal does not set `ProvedAt`, and it spends an attempt. A fresh code from a later step is accepted as before. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_TheNextStepIsAccepted) (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce)

The client side of one step: after the proof is refreshed, adding a passkey needs a user gesture that the browser accepts (Safari refuses the prompt when it is started from a verify request's callback). The Account page therefore fetches `POST /me/passkeys/register/start` once the proof is fresh, holds the decoded options in memory, and shows a second button whose click calls `navigator.credentials.create` before anything is awaited. Held options are not used once 3 minutes old (`REGISTRATION_MAX_AGE_MS`, under the server's 5-minute challenge) or once a session-rotating call has settled in the tab. The server side of the rule, the 15-minute proof and the routes that ask, did not change (#750). (src: frontend/src/api/passkeys.ts#REGISTRATION_MAX_AGE_MS) (src: frontend/src/api/passkeys.ts#prepareRegistration) (src: frontend/src/api/passkeys.ts#registrationUsable)

## Alternatives rejected

1. A configurable window. DESIGN says the window is a constant, no setting. The code comment on `RecentAuthWindow` gives the reason: "a knob here is a knob an attacker with an admin session turns". (src: backend/internal/domain/auth/session.go#RecentAuthWindow)
2. Treating a missing `auth_time` from the identity provider as "just now". DESIGN says a sign-in with no `auth_time` carries no proof, because a silent round trip through a borrowed browser would otherwise mint a fresh proof without asking. (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")

## Code that enforces it

- `RecentAuthWindow`: the 15-minute constant. (src: backend/internal/domain/auth/session.go#RecentAuthWindow)
- `SessionData.ProvedAt`: the proof, carried on the session. (src: backend/internal/domain/auth/session.go#SessionData)
- `RecentAuth`, `RequireRecentAuth` and `RecentAuthOrRefuse`: the rule, once. (src: backend/internal/middleware/reauth.go#RecentAuth) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse)
- Route wiring for the always-ask routes. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter)

## Tests that pin it

- (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_RefusedWhereSignInRefusesAPassword): a password re-entry is refused where sign-in refuses a password.
- (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired): a machine credential reaching the reauth route is refused as session-only.
- (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window): the 15-minute window, its edges and its clock-skew allowance.
- (test: backend/internal/middleware/reauth_test.go#TestRequireRecentAuth_Refusals): the refusals of the always-ask wrapper.
- (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_SetBySignIn): a sign-in sets the proof. (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_EnrolmentNeverRefreshesIt): enrolment does not. (test: backend/internal/server/stepup_signin_test.go#TestProvedAt_SessionSavedBeforeTheUpgrade): a session saved before the field existed fails closed.
- (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_OIDCAuthTimeShapes): the `auth_time` shapes that an OIDC sign-in reads.
- (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts): the route-policy test table has exactly 25 always-ask rows and 3 conditional rows.
- (test: backend/internal/server/route_rules_test.go#TestRoutes_AlwaysAskRoutesTellAKeyItNeedsASession): an always-ask route tells a key it needs a session.
- (test: backend/internal/middleware/reauth_test.go#TestSessionAuth_CopiesProvedAt): the session copies its proof onto the actor.

## Do not "fix"

- Do not make the window a setting. A setting would let a session with administrator rights widen the window for its own actions.
- Do not treat a missing proof as recent. A zero `ProvedAt` must keep failing closed.
- Do not let a machine credential set the proof. Only the session routes in DESIGN's list set it.
- Do not add a step-up on a route that only removes someone else's access, unless the owner has decided the DESIGN sentence is wrong. The sentence exists so that incident response is not delayed. Note that the code already asks on five removal routes (see the question).

## What would reverse it

A decision that a credential can be made on the strength of an older sign-in, or that a window should differ by action. That is a change to DESIGN's C-02 rule and needs a new ADR. The removal question above is separate, and the owner can settle it without reversing the rule.

## Sources

- (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
- (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
- (src: backend/internal/domain/auth/session.go#RecentAuthWindow)
- (src: backend/internal/middleware/reauth.go#RequireRecentAuth)
- (src: backend/internal/server/routes.go#Server.adminRouter)
- (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_RefusedWhereSignInRefusesAPassword)
- (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_StepUpCounts)
- Introducing commit aedad10a (2026-11-28), cited for the date only.
