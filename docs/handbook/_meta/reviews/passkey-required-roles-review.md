---
title: Passkey required for roles review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Passkey required for roles review

Accuracy review of [[passkey-required-roles]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication): all 19 numbered rules and the 5 edge cases were read against the code, with both diagrams and the tables. No Go test was run this round. The note was not edited.

## Summary verdict

**FAIL.** 30 claims checked: 27 true, 2 wrong, 1 imprecise, 0 unverifiable. One rule misstates the decision function (rule 3) and the first diagram shows a sign-in that registers a key as still unpassed (it passes at once). The decision table itself (rule 6), the writer's riskiest claim, is right for every row it gives, and incomplete on what makes a SAML assertion passkey-grade.

Paths below are under `backend/` unless shown in full.

## Wrong claims

| # | Claim in the note | Evidence | Fix |
|---|---|---|---|
| Rule 3 | "`SecondStep` itself does not check `mfa_enabled` for the passkey branch, so the server's flag is what makes it inert." | `internal/domain/auth/secondstep.go#SecondStep` opens with `if f.PasskeyRequired && f.MFAOn { return passkeyRequiredStep(f) }`. The passkey branch is taken only when `MFAOn` is true. With `PasskeyRequired` true and `MFAOn` false the function falls through to `if !f.MFAOn { return Owed{} }` (or to the SSO return). So the policy is inert twice over: `Service.PasskeyRequiredFor` is `MFAEnabled && listed`, and `SecondStep` checks `MFAOn` again. A rebuilder following the note would write a `SecondStep` that gates a listed role whenever a caller passes `PasskeyRequired` without having folded the toggle in. | "The policy is in force only while `mfa_enabled` is on, and that is checked in two places: `PasskeyRequiredFor(role)` is `mfa_enabled` and the role is listed, and `SecondStep` takes the passkey branch only when `PasskeyRequired` and `MFAOn` are both true." |
| Flows, first diagram | `KeyRegistered --> Passed: passkey asserted at next sign-in`, and the caption's "A TOTP code moves `VerifyThenRegister` to `KeyRegistered` without passing MFA" | Registering the key passes the session there and then: `handler_passkeys.go#markPasskeyRegistrationSatisfiesMFA` sets `MFAPassed = true`, `FactorVerified = true` and clears `PasskeyOwed` and `PasskeyHeld`, and `handlePasskeyRegisterFinish` writes that session (`handler_passkey_required_sso_test.go#TestSAMLComplete_PasskeyRequired_RegisteringAKeyFinishesTheSignIn` is named for it). No later assertion is needed. The TOTP code moves the session to "factor proved, key still owed", not to `KeyRegistered`. The note's own rule 9 says "until a passkey is asserted or registered", which is right and contradicts the diagram. | Replace the three edges with: `VerifyThenRegister --> FactorProved: correct code (MFAPassed stays false)`, `FactorProved --> Passed: key registered`, `RegisterOnly --> Passed: key registered`. Fix the caption to match. |

## Imprecise claims

| # | Claim in the note | Evidence | Fix |
|---|---|---|---|
| Rule 6 | "A passkey-grade assertion is the OIDC `amr` value `fido` or `hwk` (`oidcPasskeyAMR`)." | True for OIDC. SAML has its own test, which the rule leaves out though rule 18 says SAML applies the same decision: `internal/domain/auth/ssofactor.go#SAMLAssertedPasskey` needs the authentication-methods attribute (`http://schemas.microsoft.com/claims/authnmethodsreferences`, or the bare name `authnmethodsreferences`) to hold both `http://schemas.microsoft.com/claims/multipleauthn` and one of `fido` or `hwk` (`samlPasskeyMethods`). `SAMLAssertedMFA` is the `multipleauthn` value alone. A rebuilder has to guess the SAML rule, and guessing "fido or hwk alone" would be weaker than the code. | Add: "For SAML it is the authentication-methods attribute holding `multipleauthn` and one of `fido` or `hwk` (`SAMLAssertedPasskey`); `multipleauthn` alone says only that MFA ran (`SAMLAssertedMFA`)." Cite `ssofactor.go#SAMLAssertedPasskey`. |

## Claims table: rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `internal/database/migrations/000066_passkey_required_roles.up.sql`: `('passkey_required_roles', '[]') ON CONFLICT DO NOTHING`; `handler_admin_settings.go:602`: "passkey_required_roles may only list admin, staff or user" under `user.ErrValidation` (400 `bad_request`) |
| 2 | TRUE | `internal/domain/admin/settings.go:588`: `KeyPasskeyRequiredRoles: stepUp` |
| 3 | WRONG | see above. The first two sentences are right |
| 4 | TRUE | `Service.MFARequiredFor`: `MFAEnabled` and (in `MFAEnforcedRoles` or in `PasskeyRequiredRoles`) |
| 5 | TRUE | `handler_passkeys.go#Server.passkeyRequiredFor`: `s.passkeysAvailable() && s.adminSvc.PasskeyRequiredFor(ctx, role)`; with it false `SecondStep` takes the ordinary branch, and `Enforced` still includes the listed role, so a role with no factor enrols TOTP |
| 6 | IMPRECISE | see above. Rows checked against `passkeyRequiredStep`: a key held, key owed (with or without TOTP); TOTP only, `TOTP = !(SSO && SSOFactorProved)` and `PasskeyEnrol`; nothing held, `PasskeyEnrol` and never `Enrol`; `SSO && SSOPasskeyGrade`, nothing owed |
| 7 | TRUE | the five keys in the 200 body of `handleLocalLogin`; `passkeyRequiredStep` never sets `Enrol` |
| 8 | TRUE | `Owed.PasskeyOwed` is `gated && (Passkey \|\| PasskeyEnrol)`; `Owed.PasskeyHeld` is `gated && Passkey`; the `SessionData` comments say nothing sets them on an existing session, and `afterTOTPFields` and `handleChangePassword` only carry them |
| 9 | TRUE | `afterTOTPFields`: `MFAPassed: !prev.PasskeyOwed`, `FactorVerified: true`; `markPasskeyRegistrationSatisfiesMFA`; `passkeyLoginSession` |
| 10 | TRUE | `requirePasskeyNotHeld` answers `403 passkey_required` in register start, register finish and delete; it reads the actor's flag, which comes from the session |
| 11 | TRUE | `requireFactorOrFirstEnrolment` admits `FactorVerified`; `PasskeyHeld` is false when no key was held |
| 12 | TRUE | `middleware/auth.go#Actor.owesFirstKeyWithFactor`: `PasskeyOwed && !PasskeyHeld && FactorVerified && MustChangePassword`; `handleChangePassword` keeps `prev.PendingUntil` and carries both flags |
| 13 | TRUE | nothing in the settings write touches sessions; rule 8 |
| 14 | TRUE | `Server.refusePasskeySelfLockout`: returns nil unless the new list names the saver's role and the stored list does not; counts the saver's passkeys; two messages, the `BASE_URL` one only when `!s.passkeysAvailable()`; `ErrValidation` |
| 15 | TRUE | the first `if` in the guard |
| 16 | TRUE | `Server.passkeyStatus`: `SuspendedRoles` is filled only when passkeys are unavailable and `MFAEnabled`; route `/security-warnings` in `adminRouter`. The field is always present, as an empty list when nothing is suspended |
| 17 | TRUE | first sentence: `passkeyRequiredStep` default row and the enrolment routes outside `RequireMFA`. Second sentence: TOTP held with a key registered means `Passkey` is owed and `PasskeyHeld` blocks registration, so only an administrator's removal or `reset-factors` helps; a sole administrator has no other administrator |
| 18 | TRUE | `handler_auth.go#Server.signInSSO` calls `SecondStep` with `SSO: true` under `passkeyRequiredFor`, sets `MFAPassed = false`, the two flags, a pending deadline and `ProvedAt = now`, and redirects to `/login?sso_step=...` |
| 19 | TRUE | `handler_signup.go#Server.handleVerifyEmail` calls `auth.SecondStep` with `PasskeyRequired: s.passkeyRequiredFor(...)` |

## Claims table: edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `PasskeyRequiredFor` and `SecondStep` both refuse the branch with MFA off. The pointer "see rule 3" carries rule 3's error. `secondstep_test.go#TestSecondStep` has an "mfa off" row, but without `PasskeyRequired` set, so the note is right that no row pins a listed role with MFA off |
| 2 | TRUE | `passkeyRequiredFor` is false, so the ordinary branch runs: `Passkeys > 0`, `Stranded = !PasskeysUsable`, `403 passkey_unavailable` |
| 3 | TRUE | rule 6 row |
| 4 | TRUE | rule 14 |
| 5 | TRUE | `Service.PasskeyRequiredRoles` returns nil on a read or unmarshal error |

## Other claims checked

| Claim | Verdict | Evidence |
|---|---|---|
| Interfaces: `updateSettings`, `getSettings`, `getSecurityWarnings` | TRUE | `docs/api/openapi.yaml` |
| Second diagram (saving the list) | TRUE | validation, then the guard, then the write; a refusal writes nothing |
| Security note: "A listed role cannot be let in by a password alone" | TRUE while the policy is in force | suspended while passkeys are unavailable, as the next bullet says |

## Gap list (what a rebuilder would have to guess)

1. **The SAML passkey-grade and MFA tests** (see rule 6).
2. **What `signInSSO` passes to `SecondStep`.** It hard-codes `MFAOn`, `Enforced`, `PasskeyRequired` and `PasskeysUsable` to true, because the call is already inside `passkeyRequiredFor`. An SSO sign-in for a role outside the policy never calls `SecondStep` and is `MFAPassed` true. Rule 18 does not say that an SSO sign-in outside the policy owes nothing whatever the account holds.
3. **The SSO redirect.** A pending SSO session goes to `/login?sso_step=` with `passkey`, `verify_then_passkey_enroll` or `passkey_enroll` (`ssoStepCode`), and its `ProvedAt` is stamped now whatever the provider asserted. Neither the three codes nor the stamp is in the note.
4. **The pending deadline for a gated session**: 15 minutes when a key must be registered (`owed.PasskeyEnrol`), 5 minutes when a held key is owed. The note leaves this to [[sessions-and-jwt]] without a link from a rule.
5. **The settings audit entry** is declared untraced (C6). That is honest, and still a gap for this chapter.
6. **`passkeys.suspended_roles` is always present** (an empty list when nothing is suspended), with `available` and `reason` beside it. Rule 16 reads as if the field appears only when roles are suspended.

## Diagram check

- First diagram: wrong, see above.
- Second diagram: correct.

## Required fixes

1. Rule 3: rewrite the third sentence (text above).
2. First diagram and its caption: registering the key passes the session; a code alone does not.
3. Rule 6: add the SAML rule and cite `SAMLAssertedPasskey`.
4. Edge case 1: drop "see rule 3" or keep it once rule 3 is fixed.
5. Add gaps 2 and 3 to rule 18.

## What I could not check

- No test was run. `TestSecondStep` was read for its rows; the handler tests were not opened, and the rules they are cited for were verified against the code.
- The step-up behaviour of the settings route (rule 2) was checked only as far as the key's class in `settings.go`; the route's own refusal is reviewed with the fresh-proof note.
- The frontend files named under UI were not opened.
