---
title: OIDC single sign-on
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/oidc.go
  - backend/internal/domain/auth/ssofactor.go
  - backend/internal/server/handler_oidc.go
  - backend/internal/server/handler_admin_sso.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/server/handler_proof_convert.go
  - backend/internal/database/convert.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/server.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/user.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/users.sql
  - backend/internal/domain/admin/settings.go
design_sections:
  - OIDC (Optional, Off by Default)
  - Credential Scopes
migrations: ["000015", "000016", "000017", "000078"]
openapi_tags: ["Single sign-on", "Admin: Single sign-on"]
aliases: [oidc, OpenID Connect]
---
# OIDC single sign-on

OIDC lets people sign in with an OpenID Connect provider, such as Entra ID or Okta, instead of a local password. The instance is a confidential client of the provider. An administrator sets the issuer, the client ID, the client secret and the redirect URL; the server finds the provider by discovery and signs people in with the authorization-code flow and PKCE. The feature covers the provider configuration, the login and callback routes, the claims the callback trusts, provisioning and account linking, the proof of identity an ID token gives, and the refusals.

**Spec:** `DESIGN.md`, section "OIDC (Optional, Off by Default)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the OIDC settings and their save rules; discovery and the provider object; the login route and the state it stores; the callback and its checks in order; the claims; the email-verification rule; `allowed_email_domains` for OIDC; the Require-SAML check; account adoption and creation; the MFA and passkey treatment of an ID token; the re-authentication through OIDC.

Out: the SAML path ([[saml]]); the password path and its refusal of a SAML-only account, which answers as a wrong password ([[local-auth-and-passwords]]); the sessions this path writes ([[sessions-and-jwt]]); the guard that stops an orphaning save ([[idp-lockout-guard]]); account lifecycle and role rules ([[users-and-user-management]]); passkeys required for a role ([[passkey-required-roles]]).

## Concepts

- **Issuer**: the provider's base URL. Discovery reads its metadata from it.
- **Client secret**: write-only. A save that leaves it blank keeps the stored one.
- **Redirect URL**: the callback the provider must allow. Stored in `oidc_redirect_url`, or filled in from `BASE_URL` when empty.
- **PKCE**: the login sends an S256 challenge; the callback sends the verifier to the token endpoint.
- **Nonce**: a random value sent with the login and checked against the ID token.
- **Pre-login session**: the browser's own session, which carries the state, nonce and verifier between the login and the callback. Its lifetime is ten minutes (see [[sessions-and-jwt]]).
- **Subject (`sub`)**: the provider's identifier for a person. It is the account's OIDC key.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads `oidc_subject`; writes `oidc_subject` (adoption and creation), `email` and `display_name` (refresh on each known sign-in); reads `role`, `disabled`, `deleted_at`, `saml_subject`, `service_account` | `[[data-identity-and-sessions#users]]` |
| `settings` | reads and writes `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url`, `saml_enabled`, `allowed_email_domains` | `[[data-instance-and-misc]]`, `[[settings-keys]]` |
| `sessions` | writes the pre-login row, the state and the verifier, and the app session at sign-in | `[[data-identity-and-sessions#sessions]]` |

Migrations: `000015` adds `users.oidc_subject` with a default of the empty string; `000016` seeds the five `oidc_*` settings without an `ON CONFLICT` clause (the migration history note records this); `000017` makes `users_oidc_subject_idx` a unique index over non-empty subjects.

## Rules

1. The provider is built from the stored settings when `oidc_enabled` is true and the issuer, client ID and secret are non-empty. A disabled configuration commits a nil provider, which turns OIDC off. (src: backend/internal/server/server.go#Server.buildOIDCProvider) (src: backend/internal/server/server.go#Server.InitOIDC) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
2. A blank redirect URL is replaced with `{BASE_URL}/api/v1/auth/oidc/callback` when the provider is built, and with the same value on a save through `PUT /admin/oidc`. The `PUT` body has no redirect URL field, so the redirect URL can be changed only through `PATCH /admin/settings` (`oidc_redirect_url`). (src: backend/internal/server/server.go#Server.buildOIDCProvider) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
3. Discovery runs with an HTTP client whose timeout is 15 seconds (`oidc.ClientContext`), so the bound applies to each request it makes, not to the context. That client also caps each response body it reads (discovery and the key set) at 1 MiB, so a larger one is refused (`TestNewOIDCProvider_RefusesAnOversizeDiscoveryDocument`). The verifier is built for the configured client ID as the audience. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#cappedTransport.RoundTrip) (test: backend/internal/domain/auth/oidc_test.go#TestNewOIDCProvider_Success) (test: backend/internal/domain/auth/oidc_test.go#TestNewOIDCProvider_DiscoveryFailure)
4. The scopes requested are `openid`, `profile` and `email`. `access_type=offline` is not requested. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.authorizationURL)
5. The login route generates a random state, a random nonce and a PKCE verifier. It stores the state, the nonce and the verifier in the browser's session and redirects with `302` to the provider with an S256 challenge. The verifier is never in the URL. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.authorizationURL) (test: backend/internal/server/handler_oidc_test.go#TestOIDCLogin_SendsPKCEChallenge) (test: backend/internal/domain/auth/oidc_test.go#TestAuthorizationURL_SendsNonceAndPKCE)
6. The login route answers `503 oidc_not_configured` while no provider is loaded. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (test: backend/internal/server/handler_oidc_test.go#TestOIDC_NotConfigured)
7. A reauthentication login (`?reauth=1`) sets `prompt=login` and `max_age=0` on the request and records that it was a reauthentication in the session. An ordinary login clears that flag. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.AuthorizationURLForReauth) (test: backend/internal/domain/auth/oidc_test.go#TestAuthorizationURLForReauth_AsksTheProviderToPromptAndForgetItsSession) (test: backend/internal/server/stepup_sso_test.go#TestOIDCLogin_ReauthAsksProviderToPrompt)
8. The callback takes the state from the browser's session, refuses a missing session as `invalid_session`, and refuses a missing or different state as `invalid_state`. The state is spent on the first callback: every failure after this point clears the state, the nonce and the verifier before the refusal is sent. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateMismatch) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateIsNotReplayable) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_MissingStateParamIsReportedAsInvalidState)
9. An `error` parameter from the provider is refused as `idp_error`. The provider's own text is logged and not shown. A callback with no `code` is refused as `missing_code`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_IdPErrorResponse) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_MissingCode)
10. The code is exchanged with the stored verifier. An exchange error is `internal_error`. An answer with no `id_token` is `missing_id_token`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.Exchange) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_SendsCodeVerifierOnExchange) (test: backend/internal/domain/auth/oidc_exchange_timeout_test.go#TestExchange_GivesUpOnAnIdentityProviderThatNeverAnswers)
11. The exchange is bounded to 15 seconds (`oidcFetchTimeout`). (src: backend/internal/domain/auth/oidc.go#OIDCProvider.exchangeTimeout) (test: backend/internal/domain/auth/oidc_exchange_timeout_test.go#TestExchange_DefaultsToTheDocumentedTimeout)
12. The ID token's signature, issuer, audience and expiry are checked by the verifier. The nonce must match the stored nonce by a constant-time comparison; an empty expected nonce is refused. A token that fails any check is `invalid_id_token`. A nonce mismatch is logged as such. (src: backend/internal/domain/auth/oidc.go#OIDCProvider.VerifyIDToken) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_TokenValidation) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_WrongNonceIsRejected) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_MissingNonceIsRejected)
13. The callback reads these claims: `sub`, `email`, `email_verified`, `name`, `given_name`, `family_name`, `preferred_username`, `amr` (an array or a single string) and `auth_time` (a number of seconds; any other shape reads as absent). (src: backend/internal/domain/auth/oidc.go#OIDCClaims) (src: backend/internal/domain/auth/oidc.go#authTime.UnmarshalJSON) (src: backend/internal/domain/auth/oidc.go#amrList.UnmarshalJSON) (test: backend/internal/domain/auth/oidc_amr_test.go#TestOIDCClaims_AMRDecodesFromStringOrArray)
14. A reauthentication sign-in is refused as `reauth_not_proved` unless `auth_time` is present, at most five minutes old, and at most one minute ahead of the server clock. This check runs before any account is looked up or changed. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/auth/session.go#SSOFresh) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_StaleAuthTimeRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_MissingAuthTimeRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_FreshAuthTimeProves)
15. When the browser's session holds a user, a reauthentication whose subject is bound to no account is refused as `reauth_wrong_account`, and so is one bound to a different account than the browser's. When the browser's session holds no user, this check is skipped, and a reauthentication that passes the freshness check (rule 14) signs in as an ordinary sign-in. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_AnotherAccountIsRefused) (test: backend/internal/server/stepup_sso_test.go#TestOIDCReauth_AnotherExistingAccountIsRefused)
16. A verified email is required to use an address. An address the provider has not marked `email_verified` is dropped to empty before anything else reads it. A subject already bound to an account still signs in with its stored address. A first sign-in with no verified address is refused as `email_not_verified`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_UnverifiedEmailDoesNotLink) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
17. `allowed_email_domains` is checked for every sign-in that carries an address, known subjects included. A disallowed domain is refused as `domain_not_allowed`. An empty list is unrestricted. A known subject whose address is unverified or blank has the address dropped (rule 16), so this check is skipped for it and it signs in with its stored address. A list that cannot be read refuses the sign-in instead: the callback redirects to `/login?error=internal_error`, the failure is logged at ERROR, and nothing is adopted or created. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DomainNotAllowed) (test: backend/internal/server/allowed_domains_fault_test.go#TestOIDC_AnUnreadableDomainListRefusesTheSignIn) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
18. The display name is the first non-blank of `name`, `preferred_username`, the given and family names joined, then the address. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_FallsBackToEmailForDisplayName)
18a. A blank `sub` is refused as `invalid_id_token`. So is a `sub`, `name`, `preferred_username`, `given_name` or `family_name` claim that is not valid UTF-8 or holds a NUL: `storableClaims` checks them with `database.StorableText` when the ID token's claims are read, before the reauthentication check, any account lookup or any write. (src: backend/internal/server/handler_oidc.go#storableClaims) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/database/convert.go#StorableText) (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_BlankSubjectIsAnInvalidToken) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_ANULInTheNameClaimIsRefusedAsInvalidIDToken)
19. With `saml_enabled` on, an OIDC sign-in is refused as `saml_required` before anything is provisioned or adopted, unless the role the subject is already bound to is administrator. A new subject is `user`. The check is made again after the upsert, on the account that gets the session. The refusal logs the role and the first six bytes of the SHA-256 of the subject, never the address. The `saml_enabled` read is made before anything is provisioned, and a read that fails is not taken as off: the callback redirects to `/login?error=internal_error`, logged at ERROR, and no account is created for a new subject. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_oidc.go#samlRequiredRefused) (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_UnknownSubjectWithAnAdminsAddressIsRefused) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)") (test: backend/internal/server/signin_policy_fault_test.go#TestOIDC_AnUnreadableSAMLSwitchRefusesTheSignIn)
20. A Require-SAML refusal calls `fail`, which rewrites the session the browser came with (the pre-login session, or a signed-in session when the login started from a signed-in browser) with the OIDC state cleared, and sends `/login?error=saml_required`. No signed-in session is created for the refused sign-in. The rewrite gives the session a new id: `writeSession` hands it to the session store's `Rotate`, which deletes the row the cookie pointed at and writes the new row in one transaction. A failed rewrite is logged and the refusal redirect is still sent. The first check runs before `UpsertOIDCUser`, so it writes no account. The second check runs after the upsert, on the account that gets the session, so by then the upsert may already have written the account. Its test checks that an existing local account is not adopted. (src: backend/internal/server/handler_oidc.go#samlRequiredRefused) (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_DoesNotAdoptALocalAccount)
21. Provisioning uses `UpsertOIDCUser`. A known subject is signed in and its address and name are refreshed. A disabled account is refused as `account_disabled`. (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DisabledUserGetsNoSession)
22. An unknown subject with a verified address adopts the local account at that address only when the account is active, is not a service account, is not an administrator, is not federated through SAML and is not bound to another OIDC subject. The address lookup hides deleted rows and service accounts (`queries/users.sql#GetUserByEmail`), so for those the create path runs instead (rule 25). `canAdoptByEmail` checks in this order: a service account is `account_link_refused`; a disabled account is `account_disabled` (`ErrUserDisabled`, which the callback maps to that code); an administrator, an account federated through SAML, or an account bound to another OIDC subject is `account_link_refused`. The adoption is written as one statement that asks the same rules again, and an adoption that the statement does not apply is also `account_link_refused`. (src: backend/internal/domain/user/service.go#canAdoptByEmail) (src: backend/queries/users.sql:928) (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DoesNotLinkOntoAdmin) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
23. The address is matched in its parsed form, so a bracketed or quoted address from the provider finds the account it names. (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_AdoptsByEmailWhenTheProviderBracketsTheAddress) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_AdoptsByEmailWhenTheProviderQuotesTheAddress)
24. An unknown subject with no matching account creates a `user`-role account with the subject bound. (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_NewUserGetsRoleUser)
25. `email_taken` is the answer in two cases. (a) A known subject whose refreshed address collides with another account's address: `SyncFederated` maps the unique violation to it. (b) A create, for an unknown subject whose address no live account holds, that collides on the unique index at insert: a deleted account still holds its address and the OIDC create path does not release it. An unknown subject whose address a live account holds is never answered `email_taken`; it is adopted or refused under rule 22. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_EmailTakenRedirects)
26. The session written at the callback is built fresh. It does not carry over flags from the browser's earlier session. The MFA flags come from the claims: `amr` containing `mfa` sets `FactorVerified`, and `fido` or `hwk` sets the passkey grade. The session's `ProvedWith` is `sso`, so it is never restricted to the cleanup screen, whatever factors the account holds (see [[sessions-and-jwt]] rule 36). (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/domain/auth/restricted_test.go#TestRestricted) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_SSOSignIn) (src: backend/internal/domain/auth/oidc.go#OIDCClaims.AssertedMFA) (test: backend/internal/server/handler_oidc_fresh_session_test.go#TestOIDCCallback_DoesNotInheritTheBrowsersPreviousSessionFlags) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_FactorVerifiedOnlyWhenTheProviderAssertsMFA) (test: backend/internal/domain/auth/oidc_amr_test.go#TestOIDCClaims_AssertedMFA)
27. An OIDC sign-in counts as passing MFA for every role, except a role that `passkey_required_roles` lists. For that role a passkey-grade `amr` is needed, and otherwise the session is pending a passkey step. The `fido` and `hwk` values are the RFC 8176 values that `ssofactor.go` documents for Entra ID; no other provider's values are verified. (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/domain/auth/ssofactor.go#OIDCClaims.AssertedPasskey) (test: backend/internal/server/handler_passkey_required_sso_test.go#TestOIDCCallback_PasskeyRequired)
28. The session's `ProvedAt` is the claim `auth_time`, never later than now. A missing `auth_time` leaves `ProvedAt` zero, so the session cannot pass a fresh-proof check. A session left pending for a passkey step (rule 27) gets `ProvedAt` = now whatever `auth_time` said (`signInSSO`). (src: backend/internal/domain/auth/session.go#SSOProvedAt) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_OIDCAuthTimeShapes) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_OIDCSignIn)
29. A successful callback redirects with `303` to `/` (or to `/login?sso_step=…` for a pending step). A refused callback redirects with `303` to `/login?error=<code>`, where the code is one of a fixed list the login page reads. (src: backend/internal/server/handler_oidc.go#loginRefused) (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_HappyPathCreatesSession)
30. The admin read of the OIDC settings never returns the client secret. `GET /api/v1/admin/oidc` returns `enabled`, `issuer_url`, `client_id`, an empty `client_secret`, `redirect_url`, `configured` and `live`. (src: backend/internal/server/handler_admin_sso.go#Server.handleGetOIDCConfig) (test: backend/internal/server/handler_oidc_test.go#TestGetOIDCConfig_NeverReturnsClientSecret) (test: backend/internal/server/handler_oidc_test.go#TestSaveOIDCConfig_BlankSecretPreservesStored)
31. `PUT /api/v1/admin/oidc` refuses `enabled: true` with a blank issuer, client ID or secret as `400 bad_request`, before the provider is built. A NUL or invalid UTF-8 in `issuer_url`, `client_id` or `client_secret` is refused as `400 bad_request` before the reload lock and any read (see [[idp-lockout-guard]] rule 8) (test: backend/internal/server/handler_admin_settings_nul_test.go#TestSaveOIDCConfig_ANULIsRefusedAndNothingIsSaved). It builds the candidate provider, runs the stranded-administrator guard (see [[idp-lockout-guard]]), stores the settings and commits the built provider. When the guard refuses, nothing is stored. A failed build keeps the running provider, stores the settings, and answers `200` with a `warning` that does not include the build error, like the SAML warning and the settings `PATCH`: the error can carry the body of whatever the issuer URL reached, so it goes to the server log. That answer is reached only when the stranded-administrator guard does not refuse. When every active administrator is on OIDC alone and SAML is not reachable, the guard refuses a candidate that does not build (`user.ErrWouldOrphanInstance`, answered `400`), and nothing is stored, even though the running provider is still live. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive) A save that succeeds answers `200` with `{"ok": true}`, plus a `warning` when the guard warned. It does not answer `204`. The no-echo rule is pinned by `TestSaveOIDCConfig_DiscoveryFailureIsNotEchoed` in `handler_admin_sso_guard_test.go`. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso_guard.go#errIncompleteOIDCConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesEnabledButIncompleteConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive)
32. A settings `PATCH` that names an OIDC key is refused with the same incomplete check, and loads the provider after the write (`reloadSSOAfterSettings`). A `PATCH` that names only `oidc_redirect_url` reloads the provider but does not run the stranding guard: `ssoSettingsWarning` looks only at the enabled, issuer, client ID and secret keys. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesEnabledButIncompleteOIDCConfig) (test: backend/internal/server/handler_admin_settings_sso_reload_test.go#TestPatchSettings_ReloadsOIDC)
33. `PUT /api/v1/admin/oidc` requires a fresh proof (`RequireRecentAuth`) and refuses a machine credential at the route. (src: backend/internal/server/routes.go#Server.adminRouter)
34. A reload of the provider holds one lock from the read of the settings to the commit, so a slow older reload cannot commit over a newer one. (src: backend/internal/server/server.go#Server.InitOIDC) (test: backend/internal/server/handler_sso_reload_race_test.go#TestReloadOIDC_ANewerReloadIsNotOverwrittenByAnOlderSlowOne)
35. The OIDC configuration is read in a session only (`AdminSSORead`, the capability row for `GET /admin/oidc`). A machine credential that holds `settings:read` is refused `403` on the `GET`, because `DenyMachineCredentials` sits on the route (#730). The generic settings dump leaves `oidc_*` and the SAML keys out for a machine credential as well (`handleGetSettings`). (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/capability/caps.go#AdminSSORead) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute)
36. After the upsert and the second Require-SAML check, and before the session is written, the callback converts the copy-recipient rows that the provider's verified address holds into accounts (`convertCopies`, `ticket.ConvertedByOIDC`). An address the provider did not verify is empty here, so nothing converts (test: backend/internal/server/handler_proof_conversion_test.go#TestOIDC_UnverifiedNeverConverts) (test: backend/internal/server/handler_proof_conversion_test.go#TestOIDC_UnverifiedClaimForAKnownSubjectNeverConverts). See [[copy-recipients]]. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies) The conversion checks the address against `allowed_email_domains` again, when the list is set, and an unreadable list fails it, so the copy rows stay as they were (src: backend/internal/domain/ticket/cc_convert.go#ccConvertible).
37. A verified address converts the copy rows it holds into accounts (`convertCopies`, `ticket.ConvertedByOIDC`). (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies)
> [!question] No test pins this.

## Edge cases

1. A callback whose state is replayed is refused. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_StateIsNotReplayable)
2. An ID token from an unpublished key, for another audience, expired, or from another issuer is refused as `invalid_id_token` and creates no user. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_TokenValidation)
3. An unverified address on a new subject is refused as `email_not_verified` and does not link to an account with that address. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_UnverifiedEmailDoesNotLink)
4. A disabled account gets no session. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DisabledUserGetsNoSession)
5. An unknown subject whose address belongs to an administrator does not bind the subject to that administrator and gets no administrator session. (test: backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DoesNotLinkOntoAdmin)
6. An account already bound to a SAML subject is not adopted by OIDC. (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere)
7. A provider that sends a blank subject is refused as `invalid_id_token`, even with Require SAML on. (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_BlankSubjectIsAnInvalidToken)
8. An administrator who was demoted to staff is refused at the next sign-in under Require SAML. (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_ADemotedAdminIsRefusedNextTime)
9. A disabled administrator is still refused `account_disabled` under Require SAML. (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_DisabledAdminIsStillDisabled)
10. An administrator's address that the provider now sends from a new subject passes Require SAML, because the subject is bound to an administrator. (test: backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_AdminPassesWithAChangedProviderAddress)
11. A pre-login session lives ten minutes, not the full session lifetime. (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestOIDCLogin_AnonymousSessionIsShortLived)
12. A login that starts from a signed-in browser keeps that session's lifetime. (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestOIDCLogin_SignedInSessionKeepsItsLifetime)
13. A passkey-required role whose `amr` asserts only `mfa` gets a pending session, because only `fido` or `hwk` count as passkey grade (rule 27). (src: backend/internal/domain/auth/ssofactor.go#OIDCClaims.AssertedPasskey) (test: backend/internal/server/handler_passkey_required_sso_test.go#TestOIDCCallback_PasskeyRequired), case "mfa alone is not a passkey" (`amr` of `pwd` and `mfa`), which expects `/login?sso_step=passkey_enroll` and a pending session.
14. A provider that sends `amr` as a string is read as a one-item list. (test: backend/internal/domain/auth/oidc_amr_test.go#TestOIDCClaims_AMRDecodesFromStringOrArray)
15. A provider that sends `auth_time` as a fraction is read as whole seconds, and a string, null or array reads as absent. (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_OIDCAuthTimeShapes)

## Flows

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Server (handlers)
    participant P as Identity provider
    participant D as Postgres
    B->>S: GET /api/v1/auth/oidc/login
    S->>D: write pre-login session (state, nonce, verifier)
    S-->>B: 302 to provider (S256 challenge, nonce)
    B->>P: authorize
    P-->>B: 302 /api/v1/auth/oidc/callback?code&state
    B->>S: GET /api/v1/auth/oidc/callback
    S->>D: read session; refuse a state that does not match
    S->>S: clear state, nonce, verifier (spent)
    S->>P: token exchange (verifier)
    P-->>S: id_token
    S->>S: verify signature, issuer, audience, expiry, nonce
    S->>S: reauth freshness and account check (if reauth)
    S->>S: email_verified, allowed domains, blank subject, Require SAML
    S->>D: UpsertOIDCUser (known, adopt, create)
    S->>D: write fresh app session (signInSSO)
    S-->>B: 303 to / or /login?sso_step=… (or /login?error=…)
```

Caption: the OIDC login and callback, in the order the callback runs its checks. Drawn from `Server.handleOIDCLogin` and `Server.handleOIDCCallback` (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback).

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/auth/oidc/login` | oidcLogin | anyone (`AuthSignIn`); `503 oidc_not_configured` when no provider is loaded |
| GET | `/api/v1/auth/oidc/callback` | oidcCallback | anyone (`AuthSignIn`) |
| GET | `/api/v1/admin/oidc` | getOIDCConfig | an administrator's session only (`AdminSSORead`); `DenyMachineCredentials` on the `GET` (rule 35). The admin router requires the administrator role and MFA. The secret is always blank (rule 30) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute), sub-test "reading the configuration is refused too" |
| PUT | `/api/v1/admin/oidc` | saveOIDCConfig | an administrator's session behind a fresh proof (`AdminSSOWrite`); a machine credential is refused by the route |

Capability row and cell: `AuthSignIn`, `AdminSSORead` and `AdminSSOWrite` in `backend/internal/domain/capability/table.go`; the route-to-row mapping is `RouteCaps` in `backend/internal/domain/capability/routes.go#RouteCaps`. Routes: `backend/internal/server/routes.go#Server.authRouter` and `Server.adminRouter`.

The refusal codes the callback sends on `/login?error=` are: `invalid_session`, `invalid_state`, `idp_error`, `missing_code`, `missing_id_token`, `invalid_id_token`, `reauth_not_proved`, `reauth_wrong_account`, `domain_not_allowed`, `saml_required`, `account_disabled`, `account_link_refused`, `email_taken`, `email_not_verified`, `invalid_email` and `internal_error`. The callback writes the first of these that applies. Its `fail` helper sends the code and clears the spent state. `invalid_session` and `invalid_state` are sent by `loginRefused` directly, before any state is read, and clear nothing. (src: backend/internal/server/handler_oidc.go#loginRefused) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

Two answers are not redirects. While no provider is loaded the callback answers `503 oidc_not_configured` as JSON (test: backend/internal/server/handler_oidc_test.go#TestOIDC_NotConfigured). The callback also answers through `handleError`, with the status that error maps to (an error `handleError` does not classify is a `500` with `internal_error`), when the session store cannot read the browser's session (`sessions.Get` fails). Every other internal failure after that point, including a failure of `signInSSO` after the account is resolved, goes through `fail("internal_error")`: it logs at ERROR ("OIDC callback failed"), clears the spent state and redirects to `/login?error=internal_error` with `303`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/respond.go#handleError)

### MCP tools

None.

### UI

- `frontend/src/pages/LoginPage.tsx`: the **Sign in with OIDC** button shows when `GET /api/v1/auth/providers` reports OIDC enabled, which means a provider is loaded.
- `frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx`: the form for the settings above, inside `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx`.

## Configuration

Settings keys (see [[settings-keys]]):

- `oidc_enabled` (boolean, default `false`), `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret` (write-only), `oidc_redirect_url` (default empty, filled from `BASE_URL`). Each is a step-up key.
- `saml_enabled` (read for Require SAML).
- `passkey_required_roles` (read for rule 27). A read that fails refuses the sign-in as `internal_error`, the same as the Require SAML read: the failure is logged, and no session is written.
- `allowed_email_domains`, applied to every OIDC sign-in that carries a verified address. A list that cannot be read refuses the sign-in (rule 17).

Environment variables: `BASE_URL` for the redirect default (`backend/internal/config/config.go`).

## Events and audit

No audit entry is written by the OIDC callback itself. The account writes it causes are described in [[users-and-user-management]]. The notification event types carry no sign-in event.

## Security notes

- **PKCE and state.** The verifier never travels the front channel. The state is spent on its first use (rule 8).
- **Verified address only** (rule 16). A provider that does not mark an address verified cannot make the server adopt or create an account with it.
- **Adoption.** Adoption hands an active local account to whoever the provider says owns its address (rule 22). The check excludes administrators, service accounts and federated accounts. The accepted risk AR-20 in [[accepted-risks]] records this.
- **Require SAML** (rule 19) is the check that keeps a password-era or OIDC-era account from signing in while SAML is required. The first check runs before any account write; the check is made again on the account that gets the session (rule 19, rule 20). AR-21 in [[accepted-risks]] covers sessions already issued when the setting is turned on.
- **Logged refusals.** The Require-SAML refusal logs a hash prefix of the subject, not the address (rule 19).
- **Secret.** The client secret is write-only and sealed at rest (`oidc_client_secret` is a secret setting, AES-256-GCM under the key derived from `SESSION_SECRET`). The admin read blanks it (rule 30). A stored secret that cannot be opened reads as unset, so OIDC counts as not configured (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured). The OIDC configuration is read in a session only (rule 35).

## Tests that pin it

- `backend/internal/server/handler_oidc_test.go#TestOIDCCallback_TokenValidation`: the four token refusals and no user created.
- `backend/internal/server/handler_oidc_test.go#TestOIDCCallback_DoesNotLinkOntoAdmin`: no admin is bound to an unknown subject.
- `backend/internal/server/handler_oidc_test.go#TestOIDCLogin_SendsPKCEChallenge`: S256 is sent and the verifier is not.
- `backend/internal/server/handler_oidc_require_saml_test.go#TestOIDCCallback_RequireSAML_DoesNotAdoptALocalAccount`: a refused sign-in writes no account change.
- `backend/internal/server/stepup_sso_test.go#TestOIDCReauth_StaleAuthTimeRefused`: a stale `auth_time` is refused.
- `backend/internal/domain/auth/oidc_amr_test.go#TestOIDCClaims_AssertedMFA`: only lower-case `mfa` counts.

## Rebuild checklist

- [ ] C1 tables listed and linked: `users`, `settings`, `sessions`.
- [ ] C2 routes listed with operationId and capability cell (see Interfaces).
- [ ] C3 MCP twins: none.
- [ ] C4 settings keys and environment variables linked.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit: none raised by the callback; account writes linked.
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: [[adr-0010-fresh-proof-for-credentials]] for the re-authentication window.
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the ID token is verified against the issuer's keys with the client ID as audience; a nonce is required; the callback builds a new session; `email_verified` gates adoption and creation; the Require-SAML check runs before the upsert and again after it.

## Open questions

> [!question] DESIGN, "Require SAML covers OIDC", says a refused sign-in gets "no session is set, and nothing is written". Rule 20 says the refusal calls `fail`, which rewrites the session the browser came with, with the OIDC state cleared.
