---
title: Passkey required for roles recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Passkey required for roles recheck review

Second-pass accuracy review of [[passkey-required-roles]] at the pinned commit, after the note failed the first review ([[passkey-required-roles-review]]). Reviewer: Fable. Zero-tolerance note (authentication). Every first-round finding was traced again in the code, and a new sample of 25 claims was drawn, weighted to the text the fixer added (rule 3, rule 6, rule 18, the first diagram). No Go test was run; test bodies and code were read. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 25 claims checked: 24 true, 0 wrong, 1 imprecise, 0 unverifiable. Both first-round wrong claims (rule 3 and the first diagram) are fixed and true, and so is the imprecise rule 6. The fixer introduced no wrong statement. One imprecision is in text the fixer added to rule 18: what the three `sso_step` codes stand for.

Paths below are under `backend/` unless shown in full.

## First-round findings, re-verified

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 3, where `mfa_enabled` is checked | WRONG | Checked in two places; `SecondStep` takes the passkey branch only for `PasskeyRequired && MFAOn`; otherwise it falls through and owes nothing with `MFAOn` false | FIXED, TRUE | `internal/domain/auth/secondstep.go#SecondStep`: `if f.PasskeyRequired && f.MFAOn { return passkeyRequiredStep(f) }`, then `if f.SSO { return Owed{} }`, then `if !f.MFAOn { return Owed{} }`. `internal/domain/admin/service.go#Service.PasskeyRequiredFor`: `s.MFAEnabled(ctx) && slices.Contains(...)` |
| First diagram and caption | WRONG | `VerifyThenRegister --> FactorProved`, `FactorProved --> Passed: key registered`, `RegisterOnly --> Passed: key registered`; the caption says registering passes the session at once | FIXED, TRUE | `internal/server/handler_auth.go#afterTOTPFields`: `MFAPassed: !prev.PasskeyOwed`, `FactorVerified: true`. `internal/server/handler_passkeys.go#markPasskeyRegistrationSatisfiesMFA`: `MFAPassed = true`, both passkey flags cleared. `handler_passkey_required_sso_test.go#TestSAMLComplete_PasskeyRequired_RegisteringAKeyFinishesTheSignIn`: register, then `requireSignedIn` |
| Rule 6, the SAML rule was missing | IMPRECISE | The attribute's two names, `multipleauthn` together with `fido` or `hwk`, and `multipleauthn` alone as MFA only | FIXED, TRUE | `internal/domain/auth/ssofactor.go`: `samlAuthnMethodsKeys` holds the full name and `authnmethodsreferences`; `SAMLAssertedPasskey` needs `samlMultipleAuthn` and one of `samlPasskeyMethods` (`fido`, `hwk`); `SAMLAssertedMFA` is `multipleauthn` alone |
| Edge case 1, the pointer to rule 3 | carried the error | kept; rule 3 is now right | FIXED | |
| Rule 18, first-round gaps 2 to 4 | gap | what `signInSSO` passes, the unlisted case, the `ProvedAt` stamp, the three codes, the two deadlines | FIXED; one part IMPRECISE | see new sample 5 to 9 |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | The rows of `passkeyRequiredStep`: a key held owes the key, with TOTP or without; TOTP only owes the code then a registration; nothing held owes a registration and never TOTP enrolment (rule 6) | TRUE | the `switch` in `passkeyRequiredStep`; `default` sets `PasskeyEnrol` and never `Enrol` |
| 2 | An SSO assertion that says MFA ran and is not passkey-grade owes the key and no code (rule 6) | TRUE | `o.TOTP = !(f.SSO && f.SSOFactorProved)`; the key rows do not read the assertion |
| 3 | OIDC passkey-grade is `amr` holding `fido` or `hwk` (rule 6) | TRUE | `oidcPasskeyAMR`; `OIDCClaims.AssertedPasskey` |
| 4 | `passkeyRequiredFor` is `PasskeyRequiredFor` and the passkey service present (rule 5) | TRUE | `handler_passkeys.go#Server.passkeyRequiredFor`: `s.passkeysAvailable() && s.adminSvc.PasskeyRequiredFor(ctx, role)`; `passkeysAvailable` is `s.passkeys != nil` |
| 5 | `signInSSO` calls `SecondStep` only when `passkeyRequiredFor` is true, with `MFAOn`, `Enforced`, `PasskeyRequired` and `PasskeysUsable` all true (rule 18, new) | TRUE | `handler_auth.go#Server.signInSSO` |
| 6 | An SSO sign-in outside the policy does not call `SecondStep` and is `MFAPassed` true whatever the account holds (rule 18, new) | TRUE | `sd` starts with `MFAPassed: true`; the call is inside the `if` |
| 7 | When something is owed, `ProvedAt` is stamped now whatever the provider asserted (rule 18, new) | TRUE | `sd.ProvedAt = now` inside `if !owed.Passed()`; outside it `ProvedAt` is `auth.SSOProvedAt(asserted, now)` |
| 8 | "the redirect is `/login?sso_step=` with `passkey` (a key is held), `verify_then_passkey_enroll` (only TOTP) or `passkey_enroll` (no factor)" (rule 18, new) | IMPRECISE | `handler_auth.go#ssoStepCode` switches on what is **owed**, not on what the account holds: `o.Passkey` gives `passkey`, `o.TOTP` gives `verify_then_passkey_enroll`, anything else gives `passkey_enroll`. An account with only TOTP whose provider asserted MFA has `o.TOTP` false (new sample 2), so it is sent to `passkey_enroll`, not to `verify_then_passkey_enroll`. The same sentence's earlier half ("otherwise a code and then a key registration, or a key registration alone") has the same hole. Rule 6 in the note gives the right decision; rule 18's labels contradict it for this one case. See required fix 1 |
| 9 | The pending deadline is 15 minutes when a key must be registered and 5 minutes when a held key is owed (rule 18, new) | TRUE | `auth.PendingDeadline(now, owed.PasskeyEnrol)`; `MFAEnrolWindow = 15 * time.Minute`, `MFACodeWindow = 5 * time.Minute` |
| 10 | `MFARequiredFor` is `mfa_enabled` and the role in either list; the stored enforced list is not written (rule 4) | TRUE | `Service.MFARequiredFor` |
| 11 | `PasskeyOwed` is the gated outcome with a key or an enrolment owed; `PasskeyHeld` is the gated outcome with a held key owed (rule 8) | TRUE | `Owed.PasskeyOwed`: `o.gated && (o.Passkey \|\| o.PasskeyEnrol)`; `Owed.PasskeyHeld`: `o.gated && o.Passkey` |
| 12 | A passkey assertion clears both flags and passes (rule 9) | TRUE | `handler_passkeys.go#passkeyLoginSession` |
| 13 | A session with `PasskeyHeld` is refused `403 passkey_required` on register and delete (rule 10) | TRUE | `requirePasskeyNotHeld`; `handleDeletePasskey` calls it after `requireFactorOrFirstEnrolment` |
| 14 | `owesFirstKeyWithFactor` admits the forced change; the change keeps the deadline and carries both flags (rule 12) | TRUE | `internal/middleware/auth.go#Actor.owesFirstKeyWithFactor`: `PasskeyOwed && !PasskeyHeld && FactorVerified && MustChangePassword`; `internal/server/handler_me.go#Server.handleChangePassword`: `sd.PendingUntil = prev.PendingUntil` |
| 15 | The self-lockout guard: only a newly listed own role; no passkey means `400`; the `BASE_URL` message only when passkeys are unavailable (rules 14, 15) | TRUE | `internal/server/handler_admin_settings.go#Server.refusePasskeySelfLockout`: returns nil when the new list lacks the role or the stored list has it; `n > 0` returns nil; two messages under `user.ErrValidation` |
| 16 | `passkeys.suspended_roles` lists the roles while passkeys are unavailable and `mfa_enabled` is on (rule 16) | TRUE | `Server.passkeyStatus`. The field is an empty list, never absent, in every other case (first-round gap 6, still unstated) |
| 17 | Signup verification applies the same decision (rule 19) | TRUE | `internal/server/handler_signup.go`: `auth.SecondStep` with `PasskeyRequired: s.passkeyRequiredFor(...)` |
| 18 | The seed is `[]` from migration `000066`; a bad entry answers `400` with the quoted message (rule 1) | TRUE | `internal/database/migrations/000066_passkey_required_roles.up.sql:7` is the `INSERT`; `handler_admin_settings.go:602` holds the message. The note cites line 1 of the migration, which is a comment (citation fault, see required fix 2) |
| 19 | The key is a step-up key, and no machine credential can change it (rule 2) | TRUE | `internal/domain/admin/settings.go:588`: `KeyPasskeyRequiredRoles: stepUp`; `handleUpdateSettings`: `bodyNamesAny(body, admin.StepUpKeys()) && !authmw.RecentAuthOrRefuse(...)`; `handler_me_machine_test.go#TestMachineCredential_CannotChangeAuthCriticalSettings` requires 403 for every setting |
| 20 | Second diagram: step-up, then validation, then the guard, then the write | TRUE | the step-up test is at line 349 of `handler_admin_settings.go`, the key's own block at 593 |
| 21 | Edge case 2: a listed role with only a passkey, while passkeys are unavailable, is refused `403 passkey_unavailable` | TRUE by code | `passkeyRequiredFor` is false, so the ordinary branch gives `Stranded = !f.PasskeysUsable`. The cited test (`TestPasskeysUnavailable_PasskeyOnlyNonAdminIsRefused`) sets up an MFA-enforced role, not a listed one, so it pins the refusal and not the "listed role" half |
| 22 | Edge case 5: a damaged value reads as no roles | TRUE | `Service.PasskeyRequiredRoles` returns nil on a read or unmarshal error |
| 23 | Configuration defaults: `mfa_enabled` false, `mfa_enforced_roles` `[]` | TRUE | `internal/database/migrations/000001_init.up.sql:301` and `:302` |
| 24 | UI paths | TRUE (exist) | `frontend/src/pages/admin/settings/sections/MFASection.tsx`, `frontend/src/components/InsecureConfigBanner.tsx` |
| 25 | First-diagram caption (new): `markPasskeyRegistrationSatisfiesMFA` sets `MFAPassed`; no later sign-in is needed | TRUE | first-round table above |

## Gaps a rebuilder would still have to guess

1. What makes an OIDC assertion say "MFA ran": `amr` holding `mfa` (`internal/domain/auth/oidc.go#OIDCClaims.AssertedMFA`). Rule 6 now gives the SAML test and the two passkey-grade tests, and not this one.
2. The self-lockout guard applies whether or not `mfa_enabled` is on (the comment on `refusePasskeySelfLockout`: turning MFA on later would activate the policy under the saver). Not stated.
3. `passkeys.suspended_roles` is always present (first-round gap 6).
4. The settings audit entry is still declared untraced (C6).

## Diagram check

- First diagram: correct now. It shows the password path only; the SSO shortcuts (a passkey-grade assertion passes at once; an MFA assertion skips the code) are in rules 6 and 18.
- Second diagram: correct.

## Required fixes

1. Rule 18, old text: "with `passkey` (a key is held), `verify_then_passkey_enroll` (only TOTP) or `passkey_enroll` (no factor) (`ssoStepCode`)". New text: "with `passkey` (a held key is owed), `verify_then_passkey_enroll` (a code is owed, then a key registration: the account holds only TOTP and the provider did not assert MFA) or `passkey_enroll` (a key registration alone: the account holds no factor, or holds only TOTP and the provider asserted MFA) (`ssoStepCode`, which reads what is owed)".
2. Rule 1: the migration citation `000066_passkey_required_roles.up.sql:1` becomes `:7`.
3. Add gaps 1 and 2 to rules 6 and 14.

## What I could not check

- No test was run.
- The step-up refusal itself (`RecentAuthOrRefuse`) is reviewed with the fresh-proof note.
- The frontend files were checked for existence only.
