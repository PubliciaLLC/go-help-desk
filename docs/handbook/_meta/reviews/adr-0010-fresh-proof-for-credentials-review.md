---
title: "Review: adr-0010-fresh-proof-for-credentials"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0010-fresh-proof-for-credentials

Accuracy review of [[adr-0010-fresh-proof-for-credentials]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, step-up): every rule, enforcing symbol and test was opened.

## Verdict

**FAIL.** 22 claims checked: 1 wrong, 5 imprecise, 0 unverifiable. The window, the proof and the one-function rule are right. The note names the wrong field for one of the conditional triggers, leaves out one of the three conditional routes, states a title that the code contradicts, and cites tests that do not pin the window. This note goes back to its writer.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The window first appears in commit aedad10a, 2026-11-28 (header) | TRUE | `git log -S"RecentAuthWindow" -- backend` gives aedad10a | none |
| 2 | Context: a seven-day session could mint a key that lives two years; incident response must not wait (Context) | TRUE | DESIGN.md, "Fresh proof for actions that make credentials (C-02)", first paragraph | none |
| 3 | `auth.RecentAuthWindow` is 15 minutes, a constant with no setting (Decision) | TRUE | `backend/internal/domain/auth/session.go` line 182 | none |
| 4 | DESIGN's four kinds of action that ask (Decision) | TRUE | DESIGN, same paragraph | none |
| 5 | What sets `ProvedAt`: password sign-in, a factor the account already had, SSO at the provider's time, a password change, `POST /me/reauth` (Decision) | IMPRECISE | The list leaves out two things DESIGN states: signup verification sets it, and an SSO sign-in that leaves the session pending for a second factor is stamped now whatever the provider said. It also leaves out that `PATCH /me/password` sets it only where sign-in would accept a password | Add the three |
| 6 | Enrolling a factor does not set it; a session saved before `ProvedAt` existed fails closed (Decision) | TRUE | DESIGN; tests `TestProvedAt_EnrolmentNeverRefreshesIt`, `TestProvedAt_SessionSavedBeforeTheUpgrade` exist (not cited by the note) | none |
| 7 | `RecentAuth` refuses a missing actor, a machine credential, a zero proof, a proof too far ahead, and one older than the window (Decision) | TRUE | `backend/internal/middleware/reauth.go`: `a == nil`, `a.Machine`, `ProvedAt.IsZero()`, `age < -auth.ProofClockSkew`, `age <= RecentAuthWindow`. The skew is one minute | none |
| 8 | `RequireRecentAuth`: `403 session_required` for a machine credential, `403 reauth_required` for a stale or missing proof (Decision) | TRUE | `RecentAuthOrRefuse`. It also answers `401 unauthorized` when there is no actor, which the note does not say | none |
| 9 | "The admin user update asks for a role or email change, a password reset flag or re-enabling" (Decision) | WRONG | There is no password reset flag on `PATCH /admin/users/{id}`. The third trigger is `reset_mfa: true`, an MFA reset: `handler_admin_users.go` line 418, `roleChanges, email change, body.ResetMFA, reEnables`. DESIGN: "when it changes `role` or `email`, sets `reset_mfa: true`, or sets `disabled: false`" | See required fix 1 |
| 10 | The settings update asks when the body names a step-up key (Decision) | TRUE | `handler_admin_settings.go` line 349: `bodyNamesAny(body, admin.StepUpKeys())` | none |
| 11 | The conditional routes are the admin user update and the settings update (Decision) | IMPRECISE | There are three. `PATCH /admin/webhooks/{id}` asks when the body changes `url` or sends `enabled: true` for a hook that is off: `handleUpdateWebhook`, `handler_admin_credentials.go` lines 1063 to 1066. DESIGN lists it, and `TestRoutePolicy_StepUpCounts` pins three conditional rows. The note lists "Webhooks (C-08, DE-7, C-15)" in `design_sections` and never uses it | See required fix 2 |
| 12 | The always-ask routes are wired in `adminRouter`, `meRouter` and `connectRouter`; nine examples (Decision) | TRUE | `backend/internal/server/routes.go`: 21 uses of `RequireRecentAuth` on routes (lines 190, 217, 223, 229, 233, 234, 241, 391, 397, 426, 438, 439, 454, 461, 476, 541, 542, 563, 564, 565, 612). All nine examples are among them | none |
| 13 | A machine credential never passes these routes (Consequences) | TRUE | `RecentAuth` returns false for `a.Machine`; most always-ask routes also carry `DenyMachineCredentials` | none |
| 14 | DESIGN's sentence says removals never ask, and DESIGN's own list and the code ask for four administrator removals (question) | TRUE | DESIGN, "Routes that always ask (twenty-one)"; `routes.go` lines 229, 233, 234, 241 | none |
| 15 | Title: "...and removing access never does" | IMPRECISE | The code asks for a fresh proof on four administrator removals (above) and on `DELETE /me/passkeys/{id}` (line 565). The note's own question says so. A title is the decision statement, and this half of it does not match the code | See required fix 3 |
| 16 | Alternative 1: "DESIGN says the window is a constant with no setting, because a setting is one an attacker with an administrator session would turn" | IMPRECISE | DESIGN says only "a constant, no setting". The reason is the code comment on `RecentAuthWindow`: "a knob here is a knob an attacker with an admin session turns". The citation is to the code, the sentence credits DESIGN | Credit the code comment |
| 17 | Alternative 2: a missing `auth_time` carries no proof (Alternatives) | TRUE | DESIGN, "An OIDC sign-in whose ID token has no `auth_time` carries no proof at all" | none |
| 18 | `TestReauth_Password_RefusedWhereSignInRefusesAPassword` (Tests) | TRUE | With SAML on, a staff password re-entry is `403 password_not_allowed` and an administrator's is `204`. It pins the `/me/reauth` password rule, not the window | none |
| 19 | `TestReauth_Password_MachineCredentialIsSessionRequired` (Tests) | TRUE | A key on `/me/reauth` is `403 session_required` | none |
| 20 | `TestRoutePolicy_StepUpCounts`: "the count of step-up routes matches the route policy table" (Tests) | IMPRECISE | The test counts rows of the route policy table and requires exactly 21 `always` and 3 `conditional`. It compares the table with two fixed numbers, not with the router | Say what it asserts, with the numbers |
| 21 | `TestRoutes_AlwaysAskRoutesTellAKeyItNeedsASession` (Tests) | TRUE | Eight always-ask routes answer a full administrator key `403 session_required` | none |
| 22 | `TestSessionAuth_CopiesProvedAt` (Tests) | TRUE | The actor's `ProvedAt` equals the session's | none |

## Alternatives, reversal, date and decider

- Alternative 1 is real but credited to the wrong source (claim 16). Alternative 2 is in DESIGN.
- "What would reverse it" is accurate.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- The full list of the 21 always-ask routes. The note gives nine "examples". DESIGN lists all 21 and a test pins the number; the ADR, or the note it links to, must list them.
- The tests that actually pin the rule are not cited: `TestRecentAuth_Window` and `TestRequireRecentAuth_Refusals` in `backend/internal/middleware/reauth_test.go`, `TestProvedAt_SetBySignIn`, `TestProvedAt_EnrolmentNeverRefreshesIt`, `TestProvedAt_CarriedByEveryRewrite` and `TestProvedAt_SessionSavedBeforeTheUpgrade` in `backend/internal/server/stepup_signin_test.go`, and the SSO set in `stepup_sso_test.go`. No cited test fails if the window is changed to an hour.
- `ProofClockSkew` is one minute; `SSOFreshProofWindow` is five minutes and applies when a sign-in was started as a re-authentication. Neither value is in the note.
- No actor at all is `401 unauthorized`.
- `POST /me/reauth`: `204`, session only, behind `RequireMFA`; a wrong password is `400 invalid_current_password` and spends the change-password budget (DESIGN).
- OpenAPI marks the routes `x-ghd-step-up: always` or `conditional` (DESIGN).
- What is not asked: a rename, and disabling (DESIGN: "not for a rename or for disabling"). This is the one place the code does follow "removing access never asks", and the note does not cite it.

## Diagram check

No diagram.

## Required fixes

1. Decision, "Ask for some bodies". Old: `The admin user update asks for a role or email change, a password reset flag or re-enabling.` New: `The admin user update asks when the body changes the role or the email, sets reset_mfa to true, or re-enables a disabled account. It does not ask for a rename or for disabling.`
2. Same bullet. Add: `The webhook update asks when the body changes the url or turns on a hook that is switched off.` Cite `backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook` and the DESIGN webhooks section. Say there are three conditional routes.
3. Title and index row. The second half must be qualified until the owner answers the question, for example: `Making a credential needs a proof of identity from the last 15 minutes; disabling an account never does`. If the title stays, the Decision must say in its first paragraph that five removal routes ask.
4. Decision, the proof paragraph. Add signup verification, the pending-second-factor SSO exception, and the `PATCH /me/password` condition.
5. Alternatives rejected, item 1. Old: `DESIGN says the window is a constant with no setting, because ...`. New: `DESIGN says the window is a constant with no setting. The code comment on RecentAuthWindow gives the reason: "a knob here is a knob an attacker with an admin session turns".`
6. Tests. Add `TestRecentAuth_Window` and `TestRequireRecentAuth_Refusals` first. Reword the `TestRoutePolicy_StepUpCounts` line to `the route policy table has exactly 21 always-ask rows and 3 conditional rows`.
7. List all 21 always-ask routes, or link the note that does.

## Open questions in the note

The one question (the DESIGN sentence against the DESIGN list) is real and needs the owner. It should also name `DELETE /me/passkeys/{id}`, which removes the caller's own factor and asks.

## Not checked

- `admin.StepUpKeys()` contents.
- The bodies of the uncited tests named under Gaps (existence only, from the test list).
- OpenAPI `x-ghd-step-up` values.
