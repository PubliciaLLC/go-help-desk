---
title: Identity provider lockout guard review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Identity provider lockout guard review

Accuracy review of [[idp-lockout-guard]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication and identity): all 23 numbered rules and all 12 edge cases were traced to the code. No Go test was run this round; test bodies were read where a claim rests on one. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 42 claims checked (23 rules, 12 edge cases, 3 route rows, 4 open questions): 40 true, 0 wrong, 2 imprecise, 0 unverifiable.

The writer's riskiest claims, rules 5 and 6 (every administrator stranded against some, and the zero-administrator case), are true. Edge case 5 contradicts rule 1 as it is worded and must be fixed.

## Claims table

Paths are under `backend/internal/` unless shown in full.

### Rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `domain/user/sso_guard.go#StrandedAdmins`: stranded when `PasswordHash == ""` and not (`SAMLSubject != ""` and SAML reachable) and not (`OIDCSubject != ""` and OIDC reachable) |
| 2 | TRUE | the function reads no MFA field |
| 3 | TRUE | follows from the same expression; no test case has all three empty |
| 4 | TRUE | `server/handler_admin_sso_guard.go#Server.refuseIfOrphaning` calls `ListActiveAdmins` (`role = 'admin'`, not deleted, not disabled) |
| 5 | TRUE | `len(stranded) == 0` returns nothing first, so zero administrators is never a refusal; `len(stranded) == len(admins)` returns `ErrWouldOrphanInstance`, which wraps `ErrValidation`; `server/respond.go#handleError` answers `400 bad_request` for it |
| 6 | TRUE | the warning joins the stranded addresses |
| 7 | TRUE | same function |
| 8 | TRUE | `server/handler_admin_sso.go#Server.handleSaveOIDCConfig`: lock, read, refuse, build, guard with `s.samlReachableNow()` and the candidate's `reachable` |
| 9 | TRUE | `Server.handleSaveSAMLConfig`: guard with the candidate's `reachable` and `s.oidcReachableNow()` |
| 10 | TRUE | both builders return `reachable false, commit false` on a build error |
| 11 | TRUE | follows from 10 |
| 12 | TRUE | `server/handler_admin_settings.go#Server.ssoSettingsWarning`: runs only when the body names one of the four SAML keys or `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`; `unmarshalSetting` refuses `null` and a wrong type; ends with `refuseIfOrphaning(samlFieldsLookConfigured(c), oidcFieldsLookConfigured(cfg))` |
| 13 | TRUE | in `handleUpdateSettings` the step-up check is at the `StepUpKeys` test, `ssoSettingsWarning` comes after it and before the `SetRaw` loop, and `reloadSSOAfterSettings` comes after the loop |
| 14 | TRUE | `touchesSAML` and `samlFieldsLookConfigured` do not read `saml_enabled` |
| 15 | TRUE | `errIncompleteOIDCConfig` in both doors |
| 16 | TRUE | the PUT answers the code from `metadataRefusal`; the PATCH wraps the message in `ErrValidation`, so `400 bad_request` |
| 17 | TRUE | by the test name and rule 6; test body not read |
| 18 | TRUE | `queries/users.sql` lines 287, 391 and 428 are the three `...UnlessLastAdmin` statements; each locks the `admins` CTE `FOR UPDATE` ordered by id |
| 19 | TRUE | `ErrLastAdmin` wraps `ErrValidation`; `Service.refusalFor` returns `ErrNotFound` for a deleted row and `ErrServiceAccount` for a service account |
| 20 | TRUE | `server/handler_admin_users.go#Server.handleUpdateUser`: target is an administrator and not disabled, the body disables or sets a non-admin role, and `len(admins) <= 1` |
| 21 | TRUE | `.claude/CLAUDE.md` at the pinned commit has the bullet under "Recorded architecture decisions"; the SQL comment above `DisableUserUnlessLastAdmin` says the same |
| 22 | TRUE | `409 own_account` with `ownSecondFactorMessage` in both handlers |
| 23 | TRUE | `Server.refusePasskeySelfLockout`: returns nil when the new list does not name the role or the stored list already does; otherwise needs `CountForUser > 0`; the error wraps `ErrValidation` |

### Edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1 to 4 | TRUE | rules 5 and 6; `TestUpdateSettings_RefusesWhenItWouldOrphanTheInstance` read: `400` for `{"oidc_enabled": false}` |
| 5 | IMPRECISE (material) | "A SAML-only administrator is stranded when OIDC is disabled" is not what the code or the test says. In `TestStrandedAdmins` the case with that name sets **both** providers unreachable, and the next case ("SAML-only admin fine while SAML stays reachable") has SAML reachable, OIDC unreachable and nobody stranded. Rule 1 has it right: such an account is stranded when SAML is unreachable, whatever OIDC does |
| 6, 7 | TRUE | the test table |
| 8 to 10 | TRUE | rules 18, 19 and 15; test bodies not read |
| 11 | IMPRECISE | "before any stored value is read" is false: `ssoSettingsWarning` reads the stored SAML settings and the stored OIDC config before it decodes `oidc_enabled`. What the test proves is that nothing is **written** (the stored value is still enabled) |
| 12 | TRUE | rule 23 |

### Interfaces and open questions

| Item | Verdict | Evidence |
|---|---|---|
| Three route rows | TRUE | `routes.go`; the SSO keys are step-up keys in `domain/admin/settings.go` |
| Four open questions | real | the race is accepted in the comment above `refuseIfOrphaning`; C-205 is in `docs/handbook/_meta/adr-candidates.md` |

## Gap list

1. The warning's exact text: "This removes the only way to sign in for: " plus the addresses joined with ", ", then ". Their accounts are untouched, but they will not be able to authenticate until this is reversed or their access is restored another way."
2. On the PUT routes a build-failure warning is appended to the stranding warning with a space; on the SAML PUT the Require-SAML-not-loaded warning is joined as well.
3. `PATCH /admin/settings` with only `oidc_redirect_url` does not run the guard (the key is not in `ssoSettingsWarning`'s list), although it reloads the provider afterwards.
4. The handler pre-check in rule 20 does not run for a deleted or already-disabled administrator target; those go to the statement.
5. The statements' guard is "at least one **other** active administrator", for any target: with zero active administrators, disabling or deleting any account is refused too.
6. The "Refusal shape" sentence under Interfaces mixes the refusal and the warning in one clause and is hard to read.

## Diagram check

The flowchart matches the three entry points and the three outcomes. It does not show that a zero-administrator instance takes the "none" branch; rule 5 covers it.

## Required fixes

1. Edge case 5: old text "A SAML-only administrator is stranded when OIDC is disabled, because SAML was never their channel through OIDC." New text: "A SAML-only administrator is stranded when SAML is unreachable, whether or not OIDC is reachable: an OIDC provider is not a way in for an account with no OIDC subject."
2. Edge case 11: old text "is refused before any stored value is read". New text: "is refused before anything is written".
3. Add gaps 3 and 5 as rules or edge cases.

## What I could not check

No test was run. The race the note describes in its security notes was not exercised.
