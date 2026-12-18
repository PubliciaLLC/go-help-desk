---
title: Passkey required for roles
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/secondstep.go
  - backend/internal/domain/auth/session.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/server/handler_passkeys.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_me.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/middleware/auth.go
  - backend/internal/database/userstore/factor_change.go
migrations: ["000066"]
design_sections:
  - Passkey required for roles (#616 part c)
  - Passkeys (WebAuthn)
  - Restricted sessions and own factor changes
openapi_tags: ["Authentication", "Admin: Settings"]
aliases: [passkey required roles, passkey_required_roles, #616c, passkey policy]
---
# Passkey required for roles

The setting `passkey_required_roles` names the roles whose members must finish every sign-in with a
passkey. For those roles a TOTP code still proves a factor, but it does not pass the second step.
The setting is inert while `mfa_enabled` is off; a person who holds a factor is still asked for it then, as in any role ([[mfa-totp]] rule 1). While passkeys cannot be used on the server, the
requirement is suspended. This chapter covers the setting, the one decision function that works out
what a sign-in owes, the session facts it sets, what a change to the setting does to sessions, the
guard against an administrator locking their own role out, and recovery. The factors themselves are
in [[mfa-totp]] and [[passkeys]]. The sign-in steps that call the decision are in
[[local-auth-and-passwords]], [[oidc]] and [[saml]].

**Spec:** `DESIGN.md`, section "Passkey required for roles (#616 part c)", and the parts of "Passkeys
(WebAuthn)" that describe the same rules. This note maps the spec to the code and states what a
rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the setting and its validation; the effective policy (`MFARequiredFor`, `PasskeyRequiredFor`); the
decision `SecondStep` for a listed role; the session facts `PasskeyOwed` and `PasskeyHeld`; the
suspension while passkeys are unavailable; the self-lockout guard on the setting; recovery; what the policy changes for a restricted session and for the owner's own passkey removal.

Out: the TOTP factor and its lock ([[mfa-totp]]); passkey registration, sign-in and removal
([[passkeys]]); the SSO sign-in steps ([[oidc]], [[saml]]); the step-up rule for the settings
route ([[fresh-proof-reauth]]); the settings page ([[settings]]).

See also [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor; [[login-error-codes]] for the codes carried on the login page address.

## Concepts

- **Listed role**: a role named in `passkey_required_roles`.
- **Gated sign-in**: a sign-in by a listed role while `mfa_enabled` is on and passkeys are available. Its outcome is decided by the passkey branch of `SecondStep`.
- **`PasskeyOwed`**: the sign-in must end with a passkey. A code proves a factor but does not pass MFA.
- **`PasskeyHeld`**: the sign-in owes a key the account already has. The session may neither register nor delete a key until it signs in with that key.
- **Enforced role**: a role that must hold a factor while `mfa_enabled` is on. A listed role is enforced by definition (rule 4).

## Data

| Table or setting | What this chapter reads or writes | Data note |
|---|---|---|
| `settings` (`passkey_required_roles`) | read through `passkeyRequiredFor`, only while passkeys are usable and after `mfa_enabled` reads true, by the password sign-in, the SSO sign-in, signup verification, a restricted session's code and the owner's passkey removal; read directly by the settings save guard (rule 14) and, while passkeys are unavailable and `mfa_enabled` is on, by the security warnings (rule 16); written by `PATCH /api/v1/admin/settings` | [[settings-keys#passkey_required_roles]] |
| `settings` (`mfa_enabled`, `mfa_enforced_roles`) | read to decide whether the policy is in force and which roles are enforced | [[settings-keys#mfa_enabled]] |
| `sessions` | the two facts ride in the session payload, set at the sign-in that creates the session, or by the caller's own act (rule 8) | [[data-identity-and-sessions#sessions]] |
| `webauthn_credentials` | counted to decide whether a sign-in owes a key the account holds, and by the save guard (rule 14) | [[data-identity-and-sessions#webauthn_credentials]] |

## Rules

1. The setting is a JSON array. The seed is `[]`, written by migration `000066`. Each entry must be one of `admin`, `staff` or `user`. Any other entry answers `400 bad_request`, with the message "passkey_required_roles may only list admin, staff or user". A value that is not an array answers `400 bad_request` "invalid input: passkey_required_roles has the wrong type", and `null` answers `400 bad_request` "invalid input: passkey_required_roles must not be null". (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting) (src: backend/internal/domain/admin/settings.go#KeyPasskeyRequiredRoles) (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredRoles) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/database/migrations/000066_passkey_required_roles.up.sql:7) (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles) (spec: DESIGN.md, section "Passkey required for roles (#616 part c)")
2. The setting is a step-up setting. A machine credential cannot change it, and a save that names it asks for fresh proof. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotChangeAuthCriticalSettings) (test: backend/internal/domain/admin/passkey_required_test.go#TestPasskeyRequiredRoles_IsAuthCriticalAndKnown) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
3. The policy is in force only while `mfa_enabled` is on, and that is decided in one place. `PasskeyRequiredFor(role)` is `mfa_enabled` and the role is listed; the server's `passkeyRequiredFor` adds availability (rule 5), and its answer is the `PasskeyRequired` fact. `SecondStep` takes the passkey branch whenever `PasskeyRequired` is true; it has no setting fact of its own. With the setting off, a listed role's sign-in takes the ordinary branch: an account that holds a factor is asked for it (TOTP first), and an account with none owes nothing, because `MFARequiredFor` is false too. (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredFor) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/admin/passkey_required_test.go#TestPasskeyRequiredFor) (test: backend/internal/domain/admin/passkey_required_test.go#TestMFARequiredFor_PasskeyRequiredImpliesEnforced) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting)
4. A listed role is MFA-enforced, computed when read. `MFARequiredFor(role)` is `mfa_enabled` and the role is in `mfa_enforced_roles` or in `passkey_required_roles`. The stored `mfa_enforced_roles` is not written. (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (test: backend/internal/server/handler_passkey_required_test.go#TestPasskeyRequired_DoesNotWriteTheEnforcedList)
5. The server reads the policy only while passkeys are usable. `passkeyRequiredFor` returns false without reading anything when the passkey service is absent; otherwise it returns `PasskeyRequiredFor`'s answer together with that call's error, so a failed read reaches the caller (edge case 5). While passkeys are unavailable, the policy is suspended: TOTP passes again, and a role with no factor still enrols TOTP. (src: backend/internal/server/handler_passkeys.go#Server.passkeyRequiredFor) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequired_SuspendedWhilePasskeysUnavailable) (test: backend/internal/server/handler_passkey_required_sso_test.go#TestOIDCCallback_PasskeyRequired_SuspendedWhilePasskeysUnavailable)
6. The decision for a gated sign-in is `passkeyRequiredStep`. The rows are: a registered key means the key is owed, even when the account also holds TOTP. TOTP only means the code is owed and a key must then be registered. No factor means a key must be registered, and never TOTP enrolment. For SSO, a passkey-grade assertion passes with nothing owed. An assertion that says MFA ran, but is not passkey-grade, owes the key and no code. For OIDC, a passkey-grade assertion is an `amr` value of `fido` or `hwk` (`oidcPasskeyAMR`), and an assertion that MFA ran is an `amr` value of `mfa`, or, under the administrator's `oidc_mfa_profile`, the REFEDS `acr` value (under `standard` or `factors`) or, under `factors` only, an `amr` that names two different factor classes (`OIDCClaims.AssertedMFAUnder`, [[oidc]]). A profile only adds to the `amr` value `mfa` and never makes a sign-in passkey-grade. A provider that sends no `amr` asserts neither. For SAML it is the authentication-methods attribute (`http://schemas.microsoft.com/claims/authnmethodsreferences`, or the bare name `authnmethodsreferences`) holding both `http://schemas.microsoft.com/claims/multipleauthn` and one of `fido` or `hwk`, written bare or under the Entra namespace `http://schemas.microsoft.com/ws/2008/06/identity/authenticationmethod/` (the prefix is removed exactly, so another host, another path or another case is no method) (`SAMLAssertedPasskey`). `multipleauthn` alone says only that a second factor ran (`SAMLAssertedMFA`), and it is not passkey-grade. An `AuthnContextClassRef` counted under the administrator's `saml_mfa_profile` (`SAMLAuthnContextMFA`, [[saml]] rule 47) also says a second factor ran and is never passkey-grade: an authenticator-only account then owes the key and no code (`passkey_enroll`, not `verify_then_passkey_enroll`). (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedPasskey) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/domain/auth/secondstep.go#passkeyRequiredStep) (src: backend/internal/domain/auth/ssofactor.go#oidcPasskeyAMR) (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCClaims.AssertedMFAUnder) (src: backend/internal/domain/auth/ssofactor.go#samlMethodNS) (test: backend/internal/domain/auth/ssofactor_test.go#TestSSOPasskeyGrade) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestOIDCClaims_AClassNeverMakesAPasskey) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_TOTPOnlyVerifiesThenRegistersAKey) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_PasskeyAndTOTPOwesThePasskeyOnly) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_NoFactorRegistersAKeyAndTOTPDoesNotPass)
7. The response shape for a listed role differs from the unlisted case. `passkey_needed` is sent whenever a key is registered, TOTP or not. `mfa_needed` with `passkey_enrollment_needed` means verify the code, then register a key. `mfa_enrollment_needed` is never sent to a listed role. For an unlisted role the first three keep their meanings and `passkey_enrollment_needed` is false. (src: backend/internal/domain/auth/secondstep.go#Owed) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_RoleNotInPasskeyList_Unchanged) (spec: DESIGN.md, section "Passkey required for roles (#616 part c)")
8. A sign-in creates `PasskeyOwed` (when the policy is gated and the key or the enrolment is owed) and `PasskeyHeld` (when a key the account holds is owed). A sign-in sets them when it creates the session. On a session that already exists only the caller's own act sets `PasskeyOwed`: a removal of the account's last factor that leaves the caller owing a passkey enrolment (`OwingEnrolment`), or a restricted session's correct code in a listed role whose account holds no key (`OwingPasskeyAfterCode`, rule 20). Both clear `PasskeyHeld`. A policy change alone does not alter an existing session. (src: backend/internal/domain/auth/session.go#SessionData) (src: backend/internal/domain/auth/secondstep.go#Owed.PasskeyOwed) (src: backend/internal/domain/auth/secondstep.go#Owed.PasskeyHeld) (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) (test: backend/internal/server/handler_passkey_required_test.go#TestPolicyChange_DoesNotRevokeSessions) (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode_PasskeyHeldIsCleared)
9. A TOTP code on a gated session proves a factor (`FactorVerified` is set, which lets a key be registered), but `MFAPassed` is `!PasskeyOwed`, so the session stays unpassed until a passkey is asserted or registered. (src: backend/internal/server/handler_auth.go#afterTOTPFields) (src: backend/internal/server/handler_passkeys.go#markPasskeyRegistrationSatisfiesMFA) (src: backend/internal/server/handler_passkeys.go#passkeyLoginSession) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_TOTPOnlyVerifiesThenRegistersAKey) (test: backend/internal/server/handler_passkey_required_test.go#TestPasskeyLoginFinish_ClearsPasskeyOwed)
10. A session that holds `PasskeyHeld` may not register a key, and may not delete one: `403 passkey_required`, "this account must sign in with a passkey it already has. Use it before adding or removing one, or ask an administrator to remove the key or reset your sign-in factors." The refusal comes from `requirePasskeyNotHeld` on register start, register finish and delete. The flag is set at sign-in and does not change when keys are deleted. (src: backend/internal/server/handler_passkeys.go#requirePasskeyNotHeld) (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestPasskeyRequired_HeldKey_TOTPDoesNotOpenKeyRegistrationOrDeletion) (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestOIDCCallback_PasskeyRequired_HeldKey_MFAAssertionDoesNotOpenKeyRegistration)
11. A session that holds no key and owes a first one may register it after a TOTP code. (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestPasskeyRequired_NoKey_TOTPStillOpensRegistration)
12. A forced password change on a gated session that proved a factor and is owed a first key goes before the key. `RequireMFAOrPasswordChange` admits that session to the change. The change keeps the pending deadline. (src: backend/internal/middleware/auth.go#Actor.owesFirstKeyWithFactor) (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestPasskeyRequired_MustChangePassword_TOTPHolderCanFinishSignIn) (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestPasskeyRequired_PasswordChangeDoesNotExtendThePendingDeadline) (test: backend/internal/server/handler_passkey_required_test.go#TestChangePassword_CarriesPasskeyOwed)
13. A change that makes the policy apply takes effect at the next sign-in, and ends no session. (test: backend/internal/server/handler_passkey_required_test.go#TestPolicyChange_DoesNotRevokeSessions) (spec: DESIGN.md, section "Passkey required for roles (#616 part c)")
14. Saving the setting refuses `400 bad_request` when it newly lists the saver's own role and the saver holds no passkey. The check runs only when the stored list does not already name that role. The message names `BASE_URL` only when passkeys are unavailable (`passkeysAvailable`). With passkeys usable it is "invalid input: your role cannot be listed in passkey_required_roles because you have no passkey: register a passkey on your Account page first, then save again". With passkeys unavailable it is "invalid input: your role cannot be listed in passkey_required_roles because you have no passkey, and passkeys are not available on this instance: BASE_URL must be a domain name (or localhost); fix that, register a passkey on your Account page, then save again". The guard runs after the step-up check and the entry check, and before any key of the body is written, so a refused save writes nothing. A failed read of the saver's passkey count (`counting passkeys: ...`) is not a refusal: it answers `500` through `handleError`. The guard applies whether or not `mfa_enabled` is on, because turning MFA on later would activate the policy under the saver. (src: backend/internal/server/handler_admin_settings.go#Server.refusePasskeySelfLockout) (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout) (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusalNamesBaseURLOnlyWhenPasskeysAreOff) (spec: DESIGN.md, section "Passkey required for roles (#616 part c)")
15. The guard does not apply to an edit that leaves the saver's role out of the new list, or that already listed it. (src: backend/internal/server/handler_admin_settings.go#Server.refusePasskeySelfLockout) (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles)
16. While passkeys are unavailable, `GET /api/v1/admin/security-warnings` lists the roles the requirement is suspended for, in `passkeys.suspended_roles`, when `mfa_enabled` is on and the list is not empty. (src: backend/internal/server/handler_admin_settings.go#passkeyStatus) (test: backend/internal/server/handler_passkey_required_test.go#TestSecurityWarnings_PasskeyPolicySuspended)
17. A listed role's sole administrator with no factor signs in with the password, registers a key and is admitted. (test: backend/internal/server/handler_passkey_required_test.go#TestSoleAdministrator_PasskeyRequiredWithNoFactorCanSelfRecover) A sole administrator in a listed role who holds a key and has lost it has no way in through the server: the sign-in owes that key, and the session's `PasskeyHeld` refuses a new one (rule 10), so the way back is `reset-factors` on the server. (src: backend/internal/server/handler_passkeys.go#requirePasskeyNotHeld) (spec: DESIGN.md, section "Passkey required for roles (#616 part c)")
18. Sign-in through an identity provider applies the same decision. An SSO sign-in for a listed role sends the person to a second step after the SSO (a passkey when a key is held, otherwise a code and then a key registration, or a key registration alone), unless the assertion is passkey-grade. The labels below read what is owed, not what the account holds, and they agree with rule 6. `signInSSO` calls `SecondStep` only when `passkeyRequiredFor` is true for the role, with its facts fixed to the policy (`Enforced`, `PasskeyRequired` and `PasskeysUsable` all true). An SSO sign-in for a role outside the policy does not call `SecondStep`: its session is `MFAPassed` true, whatever the account holds. When something is owed, the session's `ProvedAt` is stamped now whatever the provider asserted about when the person last authenticated, and the redirect is `/login?sso_step=` with `passkey` (a held key is owed), `verify_then_passkey_enroll` (a code is owed, then a key registration: the account holds only TOTP and the provider did not assert MFA) or `passkey_enroll` (a key registration alone: the account holds no factor, or holds only TOTP and the provider asserted MFA) (`ssoStepCode`, which reads what is owed). The pending deadline is 15 minutes when a key must be registered and 5 minutes when a held key is owed (`PendingDeadline`). (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/handler_auth.go#ssoStepCode) (src: backend/internal/domain/auth/session.go#PendingDeadline) (test: backend/internal/server/stepup_sso_test.go#TestProvedAt_SSOPendingEnrolment) (test: backend/internal/domain/auth/session_test.go#TestPendingDeadline) (test: backend/internal/server/handler_passkey_required_sso_test.go#TestOIDCCallback_PasskeyRequired) (test: backend/internal/server/handler_passkey_required_sso_test.go#TestSAMLComplete_PasskeyRequired) (test: backend/internal/server/handler_passkey_required_sso_test.go#TestSAMLComplete_PasskeyRequired_RegisteringAKeyFinishesTheSignIn)
19. Email verification at signup applies the same decision. A signup for a listed role is asked for a key after verifying. (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (test: backend/internal/server/handler_passkey_required_test.go#TestVerifyEmail_PasskeyRequiredUserRole)
20. A restricted session (see [[sessions-and-jwt]]) in a role whose requirement applies cannot lift its restriction with a TOTP code while the account holds a passkey: `POST /api/v1/auth/local/mfa/verify` answers `403 passkey_required`, "Your role requires a passkey. Verify with a passkey, or end the sessions that did not use MFA. If you no longer have your passkey, ask an administrator to remove it.", before the body is read and before an attempt is spent, and the session stays restricted until it asserts a key. When the account holds no passkey, a correct code leaves the session half signed in and owing a first key, with a 15-minute window that never outlasts the proof, and the answer is `200 {"passkey_enrollment_needed": true}`; the enrolment routes then take it. While passkeys are unavailable the requirement is suspended and a code lifts the restriction as in any role. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (test: backend/internal/server/handler_passkey_required_restricted_test.go#TestPasskeyRequiredRole_ARestrictedSessionCannotLiftWithTOTPAlone) (test: backend/internal/server/handler_passkey_required_restricted_test.go#TestPasskeyRequiredRole_PasskeysUnavailableStillLiftsWithTOTP) (test: backend/internal/server/handler_passkey_required_cleanup_enrol_test.go#TestPasskeyRequiredRole_RestrictedSessionWithOnlyTOTPVerifiesThenRegistersAKey) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
21. The owner's own removal of the account's last passkey is refused `409 last_passkey_required`, "Your role requires a passkey. Add another passkey before removing this one.", while the requirement applies to the owner's role and the account still holds a TOTP. With no TOTP left the removal goes ahead and the caller owes a passkey enrolment, unless it signed in through single sign-on, when it owes nothing now and the answer carries `second_step_at_next_sign_in` (see [[passkeys]] rules 27 and 28). The handler reads the requirement through `passkeyRequiredFor`, so it is suspended while passkeys are unavailable. (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_LastPasskeyUnderAPasskeyRoleIs409AndNothingChanges) (test: backend/internal/server/handler_passkey_remove_policy_test.go#TestDeletePasskey_PasskeysOffSuspendsTheRoleRequirement)

## Edge cases

1. A listed role with `mfa_enabled` off: the policy is inert. A sign-in by an account with no factor owes nothing; one by an account that holds a factor owes that factor, as in an unlisted role. (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredFor) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/admin/passkey_required_test.go#TestPasskeyRequiredFor) (test: backend/internal/domain/admin/passkey_required_test.go#TestMFARequiredFor_PasskeyRequiredImpliesEnforced) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting)
2. A listed role whose only factor is a passkey the server cannot check, while passkeys are unavailable: the policy does not apply, and the password sign-in is refused with `403 passkey_unavailable`, "Your passkey can't be used on this server right now. Ask an administrator to reset your sign-in factors.", before any session is written, as for an unlisted role. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequired_SuspendedWhilePasskeysUnavailable) (test: backend/internal/server/passkeys_unavailable_test.go#TestPasskeysUnavailable_PasskeyOnlyNonAdminIsRefused)
3. A listed role with a TOTP and no key: the code is verified, and a key must be registered before the session is whole. (test: backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_TOTPOnlyVerifiesThenRegistersAKey)
4. The saver's own role is newly listed, the saver holds no key, and passkeys are unavailable: refused with a message that names `BASE_URL`. (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusalNamesBaseURLOnlyWhenPasskeysAreOff)
5. The setting is missing, or holds a damaged value (not a JSON array of strings): it reads as no roles. A read that fails (a database fault on `mfa_enabled` or on this setting) is different: `PasskeyRequiredFor` and `MFARequiredFor` return the error, and each caller refuses before it writes anything. The password sign-in, signup verification, the owner's passkey removal and a restricted session's code answer `500 internal_error`; the SAML completion (`/auth/saml/complete`) and the OIDC callback send the browser to `/login?error=internal_error` (`ssoFault`, which logs the fault at ERROR with the error text capped). Each logs the fault. `PasskeyRequiredRoles`, which the security warnings and the save guard's read of the stored list use, still reads a failed row as no roles. (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredFor) (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredRoles) (src: backend/internal/server/sso_signin.go#ssoFault) (test: backend/internal/domain/admin/passkey_required_test.go#TestPasskeyRequiredFor) (test: backend/internal/domain/admin/signin_policy_test.go#TestSignInPolicyReaders_AFailedReadIsAnError) (test: backend/internal/server/signin_policy_fault_test.go#TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn) (test: backend/internal/server/signin_policy_fault_test.go#TestSSO_AnUnreadablePasskeyPolicyRefusesTheSignIn) (test: backend/internal/server/signin_policy_fault_test.go#TestVerifyEmail_AnUnreadablePolicyIs500AndKeepsTheLink) (test: backend/internal/server/signin_policy_fault_test.go#TestRemoveOwnPasskey_AnUnreadablePolicyIs500AndKeepsThePasskey) (test: backend/internal/server/signin_policy_fault_test.go#TestMFAVerify_CleanupWithAnUnreadablePasskeyPolicyIs500)
6. Saving the setting writes no audit entry. `handleUpdateSettings` stores each key of the body with `Service.SetRaw`, which writes the `settings` row and nothing else; the only key it audits is `audit_mask_requester_names` (`saveAuditMask`). (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/service.go#Service.SetRaw)

> [!question] No test pins this.

## Flows

```mermaid
stateDiagram-v2
    [*] --> Unlisted: role not in the list, or mfa_enabled off
    [*] --> Gated: listed, mfa_enabled on, passkeys usable
    [*] --> Suspended: listed, passkeys unavailable (policy off)
    Gated --> Passed: SSO with a passkey-grade assertion
    Gated --> KeyOwed: a key is registered (TOTP or not)
    Gated --> VerifyThenRegister: only TOTP enrolled, and no SSO MFA assertion
    Gated --> RegisterOnly: no factor, or only TOTP with an SSO MFA assertion
    KeyOwed --> Passed: passkey asserted
    VerifyThenRegister --> FactorProved: correct TOTP code (MFAPassed stays false)
    FactorProved --> Passed: key registered
    RegisterOnly --> Passed: key registered
    Passed --> [*]
    Unlisted --> [*]
    Suspended --> [*]
```

What a sign-in by a listed role owes (rule 6). A correct TOTP code moves `VerifyThenRegister` to `FactorProved`: the factor is proved and the key is still owed, so the session is not passed. Registering the key passes the session at once (`markPasskeyRegistrationSatisfiesMFA` sets `MFAPassed`); no later sign-in is needed. (src: backend/internal/domain/auth/secondstep.go#passkeyRequiredStep) (src: backend/internal/server/handler_passkeys.go#Server.passkeyRequiredFor)

```mermaid
sequenceDiagram
    participant A as Administrator
    participant S as Server
    participant DB as Postgres
    A->>S: PATCH /admin/settings (passkey_required_roles)
    S->>S: step-up check (fresh proof)
    S->>S: each entry is admin, staff or user
    S->>S: newly lists own role? then own passkey count
    alt saver has no passkey
        S-->>A: 400 bad_request, nothing written
    else allowed
        S->>DB: write the list
        S-->>A: 200
        Note over S,DB: no session is ended; next sign-in applies it
    end
```

Saving the list, with the self-lockout guard. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#Server.refusePasskeySelfLockout)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| PATCH | `/api/v1/admin/settings` | updateSettings | administrator, session only; fresh proof when the body names a step-up key |
| GET | `/api/v1/admin/settings` | getSettings | administrator; a machine credential needs the settings resource |
| GET | `/api/v1/admin/security-warnings` | getSecurityWarnings | administrator; a machine credential needs the settings resource; reports `passkeys.suspended_roles` |

The sign-in routes that apply the decision are in [[local-auth-and-passwords]], [[oidc]] and [[saml]].

### MCP tools

None. No MCP tool reads or writes the setting.

### UI

`frontend/src/pages/admin/settings/sections/MFASection.tsx` (the role list, with the MFA box shown checked and disabled for a listed role), `frontend/src/components/InsecureConfigBanner.tsx` (the suspension note). See [[fe-pages-admin]].

## Configuration

| Key | Default | What it changes here |
|---|---|---|
| [[settings-keys#passkey_required_roles]] | `[]` | the roles that must sign in with a passkey |
| [[settings-keys#mfa_enabled]] | `false` | when off, the policy is inert |
| [[settings-keys#mfa_enforced_roles]] | `[]` | roles enforced without a passkey requirement |

No environment variable names the roles. `BASE_URL` decides whether passkeys are usable, and so whether the policy is suspended (rule 5; see [[passkeys]]).

## Events and audit

Changing the setting writes no audit entry (edge case 6; [[audit]] lists what is audited). A sign-in
under the policy writes no event of its own. The owner's passkey removal that rule 21 lets through
writes `passkey_removed` like any removal ([[passkeys]]); a refused one writes nothing. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (test: backend/internal/server/handler_factor_change_test.go#TestDeleteOwnPasskey_LastPasskeyUnderAPasskeyRoleIs409AndNothingChanges)

## Security notes

- While the policy is in force (`mfa_enabled` on, passkeys usable), a listed role cannot be let in by a password alone. The session owes a key even when it holds TOTP, so a stolen TOTP code is not enough.
- The policy never locks a role out while passkeys are unavailable. It is suspended, and a passkey-only account is refused, not admitted (rule 5 and edge 2). See [[accepted-risks]].
- The self-lockout guard stops an administrator from making their own role unusable. It does not stop a race with another administrator, because the guard reads the stored list and writes afterwards, with no transaction.
- A held key blocks registration and deletion in a session that signed in with TOTP, so the TOTP code cannot buy a second key (rule 10). See [[threat-model]].
- In a listed role whose account holds no passkey yet, a restricted session's code path spends the account's TOTP attempts like any sign-in, and the owner has no passkey to fall back on while the lock lasts. DESIGN.md lists this as accepted (rule 20). (spec: DESIGN.md, section "Restricted sessions and own factor changes")

## Tests that pin it

- `backend/internal/domain/auth/secondstep_test.go#TestSecondStep`: the decision table, including the passkey rows.
- `backend/internal/domain/auth/secondstep_test.go#TestOwed_PasskeyHeld`: the held flag.
- `backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout`: the self-lockout guard.
- `backend/internal/server/handler_passkey_required_test.go#TestPolicyChange_DoesNotRevokeSessions`: a policy change ends no session.
- `backend/internal/server/handler_passkey_required_sidedoor_test.go#TestPasskeyRequired_HeldKey_TOTPDoesNotOpenKeyRegistrationOrDeletion`: TOTP cannot open key registration for a holder.
- `backend/internal/server/handler_passkey_required_test.go#TestLogin_PasskeyRequired_SuspendedWhilePasskeysUnavailable`: suspension.

## Rebuild checklist

- [ ] C1 tables listed and linked (`settings`, `sessions`, `webauthn_credentials`)
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit actions listed (a save of the setting is not audited)
- [ ] C7 UI pages and components named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked ([[adr-0010-fresh-proof-for-credentials]])
- [ ] C10 open questions flagged
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] Feature-specific: the decision table in rule 6; the response shape in rule 7; the held flag and what it blocks; the guard in rule 14 and its exemption in rule 15; the suspension while passkeys are unavailable.

## Open questions

Edge case 6 (a save of the setting writes no audit entry) carries the one `No test pins this.` callout. No disagreement between DESIGN.md and the code was found at this pin.

