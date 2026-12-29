---
title: Single sign-on MFA profiles
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/saml_authncontext.go
  - backend/internal/domain/auth/oidc_mfa_profile.go
  - backend/internal/domain/auth/ssofactor.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/domain/auth/oidc.go
  - backend/internal/domain/auth/secondstep.go
  - backend/internal/domain/auth/session.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_oidc.go
  - frontend/src/pages/admin/settings/sections/SAMLSettingsSection.tsx
  - frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx
  - frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.tsx
design_sections:
  - SAML (Optional, Off by Default)
  - OIDC (Optional, Off by Default)
  - Passkeys (WebAuthn)
  - Passkey required for roles (#616 part c)
migrations: []
openapi_tags: ["Admin: Settings", "Single sign-on"]
aliases: [saml_mfa_profile, oidc_mfa_profile, authn context, amr, acr, MFA claims]
---
# Single sign-on MFA profiles

An identity provider (IdP) does the sign-in for a SAML or OIDC login, including any second factor. The help desk cannot see what the IdP did; it can only read what the IdP says. This note records what it reads, how an administrator chooses what to believe, and what a recognised claim buys. Two settings, `saml_mfa_profile` and `oidc_mfa_profile`, let an administrator pick a fixed profile that recognises more of what a provider sends. Whatever is chosen, an SSO sign-in still counts as having passed MFA for access (the IdP's job); the claim decides whether the session is marked as having proved a factor, which lets it add or replace a factor on the account, and, for a role that must use a passkey, whether a code before registering a first key can be skipped. A claim never makes a sign-in passkey-grade.

**Spec:** `DESIGN.md`, sections "SAML (Optional, Off by Default)" (the paragraph "MFA read from the authentication context (#538)") and "OIDC (Optional, Off by Default)" (the bullets "An OIDC sign-in counts as having passed MFA" and "MFA read from `amr` and `acr`"). This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the two settings and their refusals; the SAML hand-over carrier of the authentication context; the four SAML profiles and the OIDC profiles; the Entra attribute and its namespaced passkey values; how `amr` and `acr` are read; the log lines; how a recognised factor is used; what stays refused; the two settings sections.

Out: the SAML protocol half ([[saml]]) and OIDC protocol half ([[oidc]]); passkey-required roles in full ([[passkey-required-roles]]); the factor-change rules ([[mfa-totp]], [[passkeys]]); the shared sign-in code ([[sso-shared-signin]]).

## Concepts

- **Proved a factor** (`SessionData.FactorVerified`): the session proved a second factor, by a TOTP code, a passkey, a factor it just enrolled, or an IdP that asserted MFA. It is not the same as `MFAPassed`, which is also true when a sign-in owed nothing. (src: backend/internal/domain/auth/session.go#SessionData)
- **Passkey-grade**: an assertion or token that says the person signed in with a FIDO2 credential. It is read only from the Entra attribute (SAML) or from `fido` or `hwk` in `amr` (OIDC), never from a class. (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedPasskey) (src: backend/internal/domain/auth/ssofactor.go#OIDCClaims.AssertedPasskey)
- **Profile**: a fixed rule in code that the administrator chooses by name. The administrator never types a class or a method value. (src: backend/internal/domain/auth/saml_authncontext.go#SAMLMFAProfile) (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCMFAProfile)
- **Authentication context class reference** (`AuthnContextClassRef`): the URI inside each `AuthnStatement` of a SAML assertion that names how the person authenticated. **`amr`** (RFC 8176, a list of method names) and **`acr`** (a string) are the OIDC equivalents.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | reads and writes `saml_mfa_profile` and `oidc_mfa_profile`. Neither has a seeded row: an unset key reads as `none` | [[settings-keys]] |
| `sessions` | the result is stored in the session payload as `FactorVerified` (and `ProvedWith` `sso`) | [[data-identity-and-sessions#sessions]] |

No migration belongs to these settings. (src: backend/internal/domain/admin/settings.go#KeySAMLMFAProfile)

## Rules

### The two settings

1. `saml_mfa_profile` takes `none`, `standard`, `entra` or `entra-pki-only`; `oidc_mfa_profile` takes `none`, `standard` or `factors`. Both default to `none`, the profile that recognises least. A value written to the row that is not one of its list, whatever the reason, reads as `none`. (src: backend/internal/domain/auth/saml_authncontext.go#ValidSAMLMFAProfile) (src: backend/internal/domain/auth/oidc_mfa_profile.go#ValidOIDCMFAProfile) (src: backend/internal/domain/admin/service.go#Service.SAMLMFAProfile) (src: backend/internal/domain/admin/service.go#Service.OIDCMFAProfile) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestValidSAMLMFAProfile) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestValidOIDCMFAProfile)
2. Each is a step-up setting read in a session only: a write needs a signed-in session whose last proof is at most 15 minutes old, no machine credential may write it, and a machine credential is not shown it by `GET /admin/settings`. The profile decides who may add or replace a factor on an account, so it asks like the rest of the SSO configuration. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSettings_SAMLMFAProfile) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestSettings_OIDCMFAProfile)
3. `PATCH /api/v1/admin/settings` refuses a null, a wrong JSON type, an empty string and any value outside the list with `400` and the setting's own code: `invalid_saml_mfa_profile` ("saml_mfa_profile must be one of: none, standard, entra, entra-pki-only") or `invalid_oidc_mfa_profile` ("oidc_mfa_profile must be one of: none, standard, factors"). Matching is exact: `Standard`, `entra-pki` and `both` are refused. The check for the SAML profile runs before the OIDC one, after the reputation-refresh check, and before the staff-email overrides. (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/server/handler_admin_settings.go#refuseChoice) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSettings_SAMLMFAProfile) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestSettings_OIDCMFAProfile)
4. The settings dump reports the value in force: a stored value the PATCH would refuse is reported as `none`. A key with no stored row is absent from the dump, and the page reads an absent key as `none`. (src: backend/internal/server/handler_admin_settings.go#choiceSetting.inForce) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSettings_SAMLMFAProfile)
5. A change to either setting writes a `security_settings_changed` audit entry that names it and holds no value, as for every step-up setting ([[audit]] edge case 16). (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
6. The SAML profile never applies to OIDC and the OIDC profile never applies to SAML: they are separate settings because the providers send different things, and an instance can run both. (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCMFAProfile) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestSettings_OIDCMFAProfile)

### SAML: reading the authentication context

7. The ACS hand-over codec records, for each `AuthnStatement` of the validated assertion, the trimmed `AuthnContextClassRef` value in the hand-over token attribute `ghd:authn_context_class`, one entry per statement, in order, and `""` for a statement that has no class. An assertion with no statement records nothing, and the classes then read as absent. (src: backend/internal/domain/auth/saml_authncontext.go#setSAMLAuthnContext) (src: backend/internal/domain/auth/saml.go#HandoverCodec.New) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestHandoverCodec_CarriesTheAuthnContextClasses)
8. Every attribute the IdP sent whose key begins with `ghd:` is deleted from the hand-over claims before the server writes its own, so an IdP cannot choose what the server read from the assertion; the library files an attribute under its FriendlyName when it has one, so the check covers either key. A forged `ghd:authn_context_class` attribute is not believed. (src: backend/internal/domain/auth/saml_authncontext.go#dropReservedSAMLAttrs) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestHandoverCodec_DropsEveryProviderGhdAttribute) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference)
9. `SAMLAuthnContextMFA(attrs, profile)` is true when there is at least one recorded class and every recorded class is in the profile's list. A statement with no class, or one weaker class beside a strong one, fails the whole assertion. Matching is exact: the class is compared as recorded (trimmed), case matters, and a padded entry or the bare prefix is not a listed value. (src: backend/internal/domain/auth/saml_authncontext.go#SAMLAuthnContextMFA) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAuthnContextMFA)
10. The profiles are fixed lists. `none` lists nothing, so only the Entra attribute (rule 13) can say MFA ran. `standard` lists exactly four values: `urn:oasis:names:tc:SAML:2.0:ac:classes:MobileTwoFactorContract`, `urn:oasis:names:tc:SAML:2.0:ac:classes:MobileTwoFactorUnregistered`, `https://refeds.org/profile/mfa` and `http://schemas.microsoft.com/claims/multipleauthn`. `entra` adds `urn:oasis:names:tc:SAML:2.0:ac:classes:TimeSyncToken` (authenticator code, OATH token) and `urn:oasis:names:tc:SAML:2.0:ac:classes:SmartcardPKI` (FIDO2 key, device-bound passkey, Windows Hello, multi-factor certificate). `entra-pki-only` adds `SmartcardPKI` alone. An unknown profile name lists nothing. (src: backend/internal/domain/auth/saml_authncontext.go#samlMFAClassesStandard) (src: backend/internal/domain/auth/saml_authncontext.go#SAMLMFAProfile.classes) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAuthnContextMFA)
11. These never count under any profile: `unspecified`, `Password`, `PasswordProtectedTransport`, `PreviousSession`, `InternetProtocol`, `InternetProtocolPassword`, `Kerberos`, `X509`, `TLSClient`, `Smartcard`, `SoftwarePKI`, `MobileOneFactorContract`, `MobileOneFactorUnregistered`, `Telephony`, `NomadTelephony`, `PersonalTelephony`, `AuthenticatedTelephony`, `SecureRemotePassword` (all under the `urn:oasis:names:tc:SAML:2.0:ac:classes:` prefix), `https://refeds.org/profile/sfa`, an empty class and a blank class. The lists are allow-lists, so these need no code; the test holds the lists to it. (src: backend/internal/domain/auth/saml_authncontext.go#samlMFAClassesStandard) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAuthnContextMFA_NeverSingleFactor)
12. The default class a library-built assertion carries (`PasswordProtectedTransport`) and Keycloak's `unspecified` after a real one-time code are not recognised under `standard`; an administrator whose provider sends those has no profile that counts them. (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference)
13. The Entra attribute is the second, independent signal and is read under every profile: the attribute `http://schemas.microsoft.com/claims/authnmethodsreferences`, or the same claim filed under its FriendlyName `authnmethodsreferences`, holds the exact value `http://schemas.microsoft.com/claims/multipleauthn`. A bare `multipleauthn` is not that value. For an app other than Salesforce, the Entra administrator must add the `amr` optional claim with `include_granular_amr`, or the attribute is not sent. (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedMFA) (test: backend/internal/domain/auth/ssofactor_test.go#TestSAMLAssertedMFA) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAssertedMFA_IsUnchangedByAClassReference)
14. A SAML sign-in has proved a factor when the Entra attribute says so or the authentication context does under the chosen profile. The profile is read at each sign-in, so a re-authentication recomputes it and an earlier sign-in's answer does not carry over. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLReauth_FactorVerifiedIsRecomputed)
15. Each SAML sign-in writes one `DEBUG` line, `SAML sign-in authentication context`, with the classes the assertion carried and `factor_proved`. They name a method, not a person (no address, no NameID). It runs at debug level because it runs on every sign-in. (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession)

### Passkey-grade, including Entra's namespaced values

16. A SAML sign-in is passkey-grade only when the attribute above holds `multipleauthn` and at least one method value that, after removing the exact prefix `http://schemas.microsoft.com/ws/2008/06/identity/authenticationmethod/`, is `fido` or `hwk`. Entra sends every method value except `multipleauthn` under that namespace, so `fido` and `hwk` match both bare and as `.../authenticationmethod/fido` (or `/hwk`). The prefix is removed exactly: another host, another path, another case (`FIDO`) or another namespace (`.../claims/fido`) is no method, and `fido` or `multipleauthn` alone does not count. (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedPasskey) (src: backend/internal/domain/auth/ssofactor.go#samlMethodNS) (test: backend/internal/domain/auth/ssofactor_test.go#TestSSOPasskeyGrade)
17. An OIDC sign-in is passkey-grade when `amr` contains `fido` or `hwk`, matched exactly in lower case. `amr` may be a JSON array or a single string. A provider that sends no `amr` fails closed. (src: backend/internal/domain/auth/ssofactor.go#OIDCClaims.AssertedPasskey) (src: backend/internal/domain/auth/oidc.go#OIDCClaims) (test: backend/internal/domain/auth/ssofactor_test.go#TestSSOPasskeyGrade) (test: backend/internal/domain/auth/oidc_amr_test.go#TestOIDCClaims_AMRDecodesFromStringOrArray)
18. A class never makes a sign-in passkey-grade, whatever the profile: a class such as `SmartcardPKI` covers smartcards and certificates as well as passkeys, and `["pwd","otp"]`, two classes of any kind and the REFEDS `acr` prove a factor and not a key. Okta and Google Workspace values are not recognised (none is invented); a user of such a provider in a passkey-required role is not refused but falls through to the local passkey step. (src: backend/internal/domain/auth/saml_authncontext.go#SAMLAuthnContextMFA) (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCClaims.AssertedMFAUnder) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAssertedPasskey_AClassReferenceIsNeverPasskeyGrade) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestOIDCClaims_AClassNeverMakesAPasskey)

### OIDC: reading `amr` and `acr`

19. `AssertedMFAUnder(profile)` is true when `amr` contains the literal `mfa` under any profile. Under `standard` it is also true when `acr` is exactly `https://refeds.org/profile/mfa`. Under `factors` it is also true when `acr` is that value or `amr` names two different factor classes. A profile only adds to what is read without it. An unrecognised profile reads as `none`. (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCClaims.AssertedMFAUnder) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestOIDCClaims_AssertedMFAUnder) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestOIDCClaims_AssertedMFAUnder_UnknownProfileRecognisesLeast)
20. The factor classes (RFC 8176, matched exactly in lower case) are: knowledge `pwd`, `pin`, `kba`; possession `otp`, `swk`, `hwk`, `sc`; inherence `face`, `fpt`, `iris`, `retina`, `vbm`. Two values of one class (`pwd` and `pin`) are one factor, and a repeated value is one value. `["pwd","otp"]`, which Keycloak's AMR mapper sends after a one-time code, is knowledge plus possession and counts under `factors`. (src: backend/internal/domain/auth/oidc_mfa_profile.go#oidcAMRClasses) (src: backend/internal/domain/auth/oidc_mfa_profile.go#twoFactorClasses) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestOIDCClaims_AssertedMFAUnder)
21. These never count, in any profile: `sms` and `tel` (a phone network is the weakest possession), `mca`, `geo`, `rba`, `user`, `wia`, `x509`, `rsa`, any value a provider invents (`totp`, `hotp`), upper-case spellings (`MFA`, `PWD`), a lone password, and a missing claim. An `acr` that is a number, a list or `null` reads as absent and is never an error; `acr` with padding is not the REFEDS value; the single-factor REFEDS profile, `0`, `1`, `2` and SAML's `unspecified` are not recognised. `fido` is no factor class, and `fido` or `hwk` on its own is one value, not two classes, so neither alone makes `AssertedMFAUnder` true; both are passkey-grade, read apart, and a passkey-grade sign-in is also a proved factor (rule 23). (src: backend/internal/domain/auth/oidc_mfa_profile.go#acrValue) (test: backend/internal/domain/auth/oidc_mfa_profile_test.go#TestOIDCClaims_AssertedMFAUnder)
22. Each OIDC sign-in writes one `DEBUG` line, `OIDC sign-in authentication context`, with the `acr` and `amr` values the provider sent and `factor_proved`. At most 16 `amr` values are logged, each cut to 64 bytes, and `acr` is cut to 64 bytes, because the provider chooses them. Method names, never a person. (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCClaims.MFAValuesForLog) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

### What a recognised factor buys, and what stays refused

23. Every SSO sign-in writes a session with `MFAPassed` true and `ProvedWith` `sso`, whatever the claims say, except for a role in `passkey_required_roles` while passkeys are available on the instance, which is let in only when the sign-in is passkey-grade. The session's `FactorVerified` is `factorProved || passkeyGrade`. (src: backend/internal/server/handler_auth.go#Server.signInSSO) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_FactorVerifiedFollowsTheProfile)
24. `FactorVerified` is what lets a session add or replace a factor on the account. The routes that add or remove a passkey or an authenticator ask `requireFactorOrFirstEnrolment`: a caller that has not proved a factor and whose account already holds one is refused `403 mfa_required`; a caller that has may go on. The replacement of an authenticator that may end other sessions also asks for it. So a sign-in the IdP vouched for as multi-factor can change factors without a local code, and one it did not cannot. (src: backend/internal/server/handler_passkeys.go#Server.requireFactorOrFirstEnrolment) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
25. For a role that must use a passkey, the second step is decided by `SecondStep` with the facts `SSO`, `SSOFactorProved` and `SSOPasskeyGrade`. A passkey-grade sign-in owes nothing. Otherwise the session is pending with a passkey owed; when the account holds a passkey it must use it; when it holds only an authenticator, a proved factor spares the code that would otherwise come before registering a key (`TOTP` owed is `!(SSO && SSOFactorProved)`) and the key is still owed; with nothing held, a first key is owed. The authenticator code alone proves a factor but never passes MFA in such a role. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/domain/auth/secondstep.go#passkeyRequiredStep) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLComplete_PasskeyRequired_AClassReferenceNeverMakesAPasskey) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_PasskeyRequired_AClassNeverMakesAPasskey)
26. A session whose proof is `sso` is never restricted to the cleanup screen and loses no proof when an account's factors change: the IdP's word is its proof. (src: backend/internal/domain/auth/session.go#Restricted) (src: backend/internal/domain/auth/session.go#ProofLost)
27. The provider is believed whenever it sends a recognised value. An IdP configured to send it unconditionally (a hard-coded claim mapper, a fixed authentication context, a step given a reference it does not perform) makes every sign-in count, password-only ones included, and a sign-in that counts can add or replace a factor on the account. That is why the default is `none`, and why the settings page carries a warning beside both selects. (src: frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.tsx#SSOMFAClaimWarning) (test: frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.test.tsx#"says what not to do and what to do instead, in full")
28. A Keycloak recipe: Keycloak sends no `amr` by default, and its `acr` is `"0"` or `"1"` (a level, which no profile reads). To have it say MFA ran, add the Authentication Method Reference (AMR) mapper to the client's scope with "Add to ID token" on; give the Username Password Form the reference `pwd` and the OTP Form (or the WebAuthn authenticator) the reference `otp`, and nothing else any reference; then choose `factors`, or leave the profile at `none` and give the OTP step the reference `mfa`. Never give the password step `mfa`. (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")

### The screens

29. Admin → Settings, the SAML section, shows a select labelled "MFA claims from your identity provider" with the options "Do not read the authentication context" (`none`), "Standard: the four contexts that say two factors", "Microsoft Entra ID: standard, plus one-time codes and hardware-bound keys" (`entra`) and "Microsoft Entra ID: standard, plus hardware-bound keys (no one-time codes)" (`entra-pki-only`). The description says Entra's `authnmethodsreferences` claim always counts and a context never makes a sign-in a passkey. An unset value shows `none`. (src: frontend/src/pages/admin/settings/sections/SAMLSettingsSection.tsx#SAMLSettingsSection)
30. The OIDC section shows a select labelled "MFA claims from your OIDC provider" with "Read the amr value mfa only" (`none`), "Standard: mfa, and the REFEDS MFA context" and "Two factors: standard, plus two different kinds of method in amr" (`factors`). The description says the `amr` value `mfa` always counts, so do `fido` and `hwk` (which also count as a passkey), what `standard` and `factors` add, and that a password alone, `sms`, `tel` and a numeric `acr` never count. Both selects are saved by the page's own **Save changes**, not by the provider forms' own save buttons, and a choice is handed to the page draft without saving anything itself. (src: frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx#OIDCSettingsSection) (test: frontend/src/pages/admin/settings/sections/OIDCSettingsSection.test.tsx#"offers the three profiles, with none until one is chosen") (test: frontend/src/pages/admin/settings/sections/OIDCSettingsSection.test.tsx#"hands the choice to the page draft, and saves nothing itself")

> [!question] DESIGN.md says `GET /admin/settings` "shows it as `none` until set". At the pin an unset key has no row, so the dump leaves it out, and the page treats the absent key as `none` (rule 4; the tests assert the key is absent from the dump). The two agree in effect (the profile in force is `none`) but not in the dump's shape. Which is meant?

## Edge cases

1. A SAML assertion with two `AuthnStatement`s, one `MobileTwoFactorContract` and one `Password`: not MFA under `standard`, because every statement must be listed. (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAuthnContextMFA)
2. A statement with no `AuthnContextClassRef` beside a strong one: not MFA. (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference)
3. A class with surrounding whitespace in the assertion: trimmed when recorded, so it counts. A class padded after recording (the carrier's own value) does not. (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference) (test: backend/internal/domain/auth/saml_authncontext_test.go#TestSAMLAuthnContextMFA)
4. The Entra attribute counts under `none`, and beside a `Password` class under `standard`. (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference)
5. OIDC `["pwd","otp"]` under `none` or `standard`: not a proved factor; under `factors`: proved. `["pwd","pin"]`: one factor. (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_FactorVerifiedFollowsTheProfile)
6. A stored profile name that is not in the list (a row written by hand) reads as `none`. (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_FactorVerifiedFollowsTheProfile)
7. An earlier sign-in that proved a factor does not carry over to a later one that did not. (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_FactorVerifiedIsRecomputedAtEachSignIn)
8. A passkey-required role signs in through an IdP whose assertion carries a recognised class only: it still owes a key (a class never makes a passkey). (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLComplete_PasskeyRequired_AClassReferenceNeverMakesAPasskey) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_PasskeyRequired_AClassNeverMakesAPasskey)
9. `PATCH` with `{"saml_mfa_profile": null}`, `42`, `true`, `""`, `"bogus"` or `"Standard"`: `400 invalid_saml_mfa_profile`. (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSettings_SAMLMFAProfile)

## Flows

```mermaid
flowchart TD
  A[IdP sign-in accepted] --> B{SAML or OIDC?}
  B -- SAML --> C[Entra attribute says multipleauthn?]
  B -- SAML --> D[Every statement class listed by the saml_mfa_profile?]
  B -- OIDC --> E[amr has mfa, or oidc_mfa_profile adds acr or two classes?]
  C --> F[factorProved]
  D --> F
  E --> F
  A --> G{Passkey-grade? Entra attribute with fido or hwk, or amr fido or hwk}
  F --> H[FactorVerified = factorProved or passkey-grade]
  G --> H
  H --> I[Session: MFAPassed true, ProvedWith sso]
```

Caption: How the two signals become `FactorVerified` on the session; a passkey-required role additionally needs the passkey-grade branch to pass MFA. (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| PATCH | `/api/v1/admin/settings` | see [[settings]] | administrator, signed-in session, fresh proof (step-up keys); no machine credential |
| GET | `/api/v1/admin/settings` | see [[settings]] | administrator; a machine credential is not shown these two keys |

### MCP tools

Not applicable: the profiles are read at sign-in and set in a session.

### UI

`frontend/src/pages/admin/settings/sections/SAMLSettingsSection.tsx`, `OIDCSettingsSection.tsx` and `SSOMFAClaimWarning.tsx` (the warning: never configure the IdP to send an MFA claim unconditionally). (src: frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.tsx#SSOMFAClaimWarning)

## Configuration

`saml_mfa_profile` (default `none`) and `oidc_mfa_profile` (default `none`) ([[settings-keys]]). `passkey_required_roles` and `mfa_enabled` decide whether the claim matters ([[passkey-required-roles]]). No environment variable.

## Events and audit

The setting change is audited by name (rule 5); no outbox event. The two `DEBUG` lines of rules 15 and 22 are the operator's evidence of what a provider sent and whether it counted.

## Security notes

- The profile is trust in the IdP, not proof: a recognised claim from a mis-set IdP makes a password-only sign-in count. Choose the narrowest profile that matches the provider; `entra-pki-only` leaves out the one-time code class for that reason. (src: backend/internal/domain/auth/saml_authncontext.go#SAMLMFAProfile)
- A class is never passkey-grade, so a recognised class cannot satisfy a passkey-required role. (src: backend/internal/domain/auth/saml_authncontext.go#SAMLAuthnContextMFA)
- The IdP cannot forge the carrier: `ghd:` attributes are dropped before the server writes its own. (src: backend/internal/domain/auth/saml_authncontext.go#dropReservedSAMLAttrs)
- The setting is step-up and session-read because a profile chosen wrongly decides who may change factors. (src: backend/internal/domain/admin/settings.go#settingPolicy)

## Tests that pin it

- `backend/internal/domain/auth/saml_authncontext_test.go`, `oidc_mfa_profile_test.go`, `ssofactor_test.go`, `oidc_amr_test.go`: the lists and readers.
- `backend/internal/server/handler_saml_mfa_profile_test.go`, `handler_oidc_mfa_profile_test.go`: end to end through the callbacks, and the settings.
- `frontend/src/pages/admin/settings/sections/OIDCSettingsSection.test.tsx`, `SSOMFAClaimWarning.test.tsx`: the page.

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 routes listed with who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit: none (stated)
- [ ] C7 UI sections named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: none specific
- [ ] C10 open question flagged
- [ ] C11 facts stated, not only cited
- [ ] The three lists (four SAML classes, the Entra additions, the OIDC factor classes) are exactly as above
- [ ] `ghd:` attributes dropped before the server writes the carrier
- [ ] A class is never passkey-grade; an unknown stored profile reads as `none`

## Open questions

> [!question] See the callout in "The screens" (the dump's shape for an unset profile).
