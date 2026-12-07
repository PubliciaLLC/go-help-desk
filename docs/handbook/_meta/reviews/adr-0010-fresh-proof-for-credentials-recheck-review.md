---
title: "Review: adr-0010-fresh-proof-for-credentials (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0010-fresh-proof-for-credentials (recheck)

Second-pass accuracy review of [[adr-0010-fresh-proof-for-credentials]] at the pinned sha, after the note failed its first review ([[adr-0010-fresh-proof-for-credentials-review]]). Reviewer: Fable. Zero-tolerance note (security). Every first-round finding was re-traced in code, every cited test body was opened, and a new sample of 32 claims was drawn, mostly from text that changed.

## Verdict

**PASS WITH FIXES.** All 6 first-round findings (1 wrong, 5 imprecise) are fixed, and the fixes are true in code. New sample: 32 claims checked, 0 wrong, 3 imprecise, 0 unverifiable. Three imprecise claims is over the 3% allowed for a clean PASS. One of the three (the SAML sentence, new claim 9) is new text from the fix, and its most natural reading is false; it must be fixed before the note is marked reviewed.

## First-round findings

| First-round # | Finding | Fixed? | Is the fix true? | Evidence |
|---|---|---|---|---|
| 5 (imprecise) | The list of what sets `ProvedAt` left out signup verification, the pending-second-factor SSO exception and the `PATCH /me/password` condition | Yes | Yes, with one new defect (new claim 9) | `handler_signup.go` `handleVerifyEmail` sets `ProvedAt: now`; `handler_auth.go` `signInSSO` sets `sd.ProvedAt = now` when the session is left pending; `handler_me.go` `provedByPassword` returns now only when `user.IsLocalAuthAllowed` holds, otherwise the earlier value |
| 9 (wrong) | "a password reset flag" as a trigger on `PATCH /admin/users/{id}` | Yes | Yes | `handler_admin_users.go` `handleUpdateUser`: `roleChanges`, an email change, `body.ResetMFA`, `reEnables`. The code comment: "Not for a rename and not for disabling" |
| 11 (imprecise) | Two conditional routes named; there are three | Yes | Yes | `handler_admin_credentials.go` `handleUpdateWebhook`: `repoints` (the `url` differs from the stored one) or `turnsOn` (`enabled: true` on a hook that is off). `handler_admin_settings.go` `handleUpdateSettings`: `bodyNamesAny(body, admin.StepUpKeys())`. These three are the only conditional callers of `RecentAuthOrRefuse`; its other three call sites are unconditional or a re-answer |
| 15 (imprecise) | Title said "removing access never does" | Yes | Yes | Title now says "disabling an account never does". Disabling is not a trigger in `handleUpdateUser` |
| 16 (imprecise) | The reason for a constant window credited to DESIGN | Yes | Yes | The quoted words are the comment on `RecentAuthWindow` in `backend/internal/domain/auth/session.go`, verbatim |
| 20 (imprecise) | `TestRoutePolicy_StepUpCounts` described as comparing with the router | Yes | Yes | The test counts rows of `routePolicy` and requires exactly 21 `stepUpAlways` and 3 `stepUpConditional` |
| Gaps | The 21 routes not listed; the tests that pin the window not cited; the two other windows not stated; `401` for no actor; the `/me/reauth` contract | Yes | Yes | See new claims 4, 5, 11 to 13, 15, 20 and 24 to 29 |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Title: "disabling an account never does" | TRUE | `handleUpdateUser`: `reEnables` needs `disabled: false` on a disabled account; `disabled: true` is no trigger | none |
| 2 | Five removal routes ask, and the five named are the ones (Decision, paragraph 3; question) | TRUE | `routes.go` lines 229, 233, 234, 241 and 565; the five `DELETE` rows marked `stepUpAlways` in `route_policy_test.go`. No other `DELETE` row asks | none |
| 3 | The handler names in the question: `handleDeleteUserConnections`, `handleDeleteUserConnection`, `handleDeleteAllConnections`, `handleDeletePasskey` | TRUE | `routes.go`, same lines | none |
| 4 | `SSOFreshProofWindow` is 5 minutes and applies to a sign-in started as a re-authentication | TRUE | `session.go`: `SSOFreshProofWindow = 5 * time.Minute`; `SSOFresh` | none |
| 5 | `ProofClockSkew` is 1 minute, how far ahead of the server's clock a proof may be | TRUE | `session.go`: `const ProofClockSkew = time.Minute`; `RecentAuth` refuses `age < -auth.ProofClockSkew` | none |
| 6 | Signup verification sets the proof | TRUE | `handleVerifyEmail`: `ProvedAt: now`; pinned by the subtest "signup verification, which sets the password" | none |
| 7 | A password change sets it only where sign-in would accept a password; otherwise the earlier value is kept | TRUE | `provedByPassword` | none |
| 8 | An SSO sign-in left pending for a second factor is stamped with the time of the sign-in, whatever the provider said | TRUE | `signInSSO`: `sd.ProvedAt = now` inside `if !owed.Passed()` | none |
| 9 | "an OIDC sign-in whose ID token has no `auth_time` carries no proof, and a SAML assertion's `AuthnInstant` is read the same way" (Decision, the proof paragraph) | IMPRECISE | The sentence reads as if a SAML assertion with no `AuthnInstant` also carries no proof. It does not: `handler_auth.go`, the SAML completion handler, has `if authnAt.IsZero() { authnAt = time.Now() }` with the comment "an assertion without one is malformed and is read as now ... unlike OIDC's optional auth_time". DESIGN says the same: "an assertion without one is malformed and read as now". Only the "never later than now" half is shared (`SSOProvedAt`) | Required fix 1 |
| 10 | An SSO proof is never taken as later than now | TRUE | `SSOProvedAt`: `if asserted.After(now) { return now }` | none |
| 11 | `POST /me/reauth` with a password answers `204` and rewrites the session with `ProvedAt` now | TRUE | `handler_reauth.go` `handleReauth`: `sd.ProvedAt = time.Now()`, `writeSession`, `204` | none |
| 12 | A wrong password is `400 invalid_current_password` and spends the same per-account budget as `PATCH /me/password` | TRUE | `handler_me.go` `verifyOwnPassword`: key `change-password:<id>` on `loginLimiter`, shared by both handlers | none |
| 13 | The route is session only and behind `RequireMFA` | TRUE | `routes.go` `meRouter`: the group uses `DenyMachineCredentials`, then an inner group with `RequireMFA` holds `r.Post("/reauth", ...)`. Pinned by `TestReauth_Password_MachineCredentialIsSessionRequired` | none |
| 14 | "Routes ask in one of two ways", and "`POST /me/reauth` is the way to refresh a proof" (Decision) | IMPRECISE | Three bullets follow "two ways"; the first is not a way a route asks. And `/me/reauth` is the password way only. DESIGN, "Proving it again": with a factor, the mid-session verify routes (`POST /auth/local/mfa/verify`, the passkey start and finish routes); through the identity provider, `GET /auth/oidc/login?reauth=1` or `GET /auth/saml/login?reauth=1`. `handler_reauth.go` lists four methods: `password`, `totp`, `passkey`, `sso` | Required fix 2 |
| 15 | A request with no actor is `401 unauthorized` | TRUE | `RecentAuthOrRefuse`, first case; pinned by `TestRequireRecentAuth_Refusals` "no actor" | none |
| 16 | Three routes call `RecentAuthOrRefuse` for some bodies only | TRUE | Six call sites in `backend/internal/server`; three are conditional (users line 419, settings line 349, webhooks line 1066). The others: `handleCreateWebhook` (unconditional), `refuseMachine`, and the re-answer after `errNeedsProof` | none |
| 17 | `PATCH /admin/users/{id}` asks for a role change, an email change, `reset_mfa` true, or re-enabling; not for a rename or disabling | TRUE | `handleUpdateUser` lines 416 to 421 | none |
| 18 | `PATCH /admin/webhooks/{id}` asks when the body changes the `url` or turns on a hook that is switched off | TRUE | `handleUpdateWebhook` lines 1064 to 1066 | none |
| 19 | `PATCH /admin/settings` asks when the body names a step-up key | TRUE | `handleUpdateSettings` line 349 | none |
| 20 | The 21 always-ask rows are the 21 routes listed | TRUE | Compared one by one with the `stepUpAlways` rows of `routePolicy` (lines 58, 92, 103, 118, 120, 122, 129, 154, 158, 160, 162, 163, 165, 170, 195, 210, 218, 219, 221, 222, 223). No row missing, none extra | none |
| 21 | The 3 conditional rows are `PATCH /api/v1/admin/settings`, `PATCH /api/v1/admin/users/{id}`, `PATCH /api/v1/admin/webhooks/{id}` | TRUE | `routePolicy` lines 133, 157, 167 | none |
| 22 | The always-ask routes are wired in `routes.go`, cited to `adminRouter` and `meRouter` (Decision, last paragraph; "Code that enforces it", fourth bullet) | IMPRECISE | `POST /api/v1/connect/approve` is in the list and is wired in `connectRouter` (`routes.go` line 190), which neither place cites. The first-round note named `connectRouter`; the rewrite lost it | Required fix 3 |
| 23 | Alternative 1 quotes the code comment | TRUE | `session.go`, comment on `RecentAuthWindow` | none |
| 24 | `TestRecentAuth_Window`: the window, its edges and the clock-skew allowance | TRUE | Eleven cases: 14m59 and exactly the window pass, 15m01 fails, exactly the skew ahead passes, a second more fails, zero proof, machine and nil fail | none |
| 25 | `TestRequireRecentAuth_Refusals`: the refusals of the always-ask wrapper | TRUE | Six cases through both the middleware and the function: `403 reauth_required`, `403 session_required`, `401 unauthorized`, with the message text | none |
| 26 | `TestProvedAt_SetBySignIn`: a sign-in sets the proof | TRUE | Subtests for a password sign-in, a pending password sign-in, a code from an existing factor, a password change and signup verification | none |
| 27 | `TestProvedAt_EnrolmentNeverRefreshesIt`: enrolment does not | TRUE | After `enrolTOTP`, `ProvedAt` equals the aged value | none |
| 28 | `TestProvedAt_SessionSavedBeforeTheUpgrade`: a session saved before the field existed fails closed | TRUE | Zero `ProvedAt`, `RecentAuth` false, `GET /me` still 200, `/me/reauth` sets it | none |
| 29 | `TestProvedAt_OIDCAuthTimeShapes`: the `auth_time` shapes an OIDC sign-in reads | TRUE | Seven shapes; a string, null, an array and absent all give a zero `ProvedAt` and the sign-in still succeeds | none |
| 30 | `TestRoutes_AlwaysAskRoutesTellAKeyItNeedsASession` | TRUE | Eight always-ask routes answer a full administrator key `403 session_required` | none |
| 31 | `TestSessionAuth_CopiesProvedAt` | TRUE | The actor's `ProvedAt` equals the session's | none |
| 32 | Date: commit aedad10a, 2026-11-28, with the quoted subject | TRUE | `git log -1 aedad10a` | none |

## Number recounts

- 15 minutes, 5 minutes, 1 minute: read from `session.go`. Correct.
- 21 always-ask rows and 3 conditional rows: counted in `routePolicy`. Correct. `routes.go` has 21 route lines that carry `RequireRecentAuth` (one in `connectRouter`, fourteen in `adminRouter`, six in `meRouter`).
- Five removal routes: counted among the 21. Correct.
- "Three routes do this" (conditional): correct.
- "one of two ways": three bullets follow (new claim 14).
- Tests listed: 13 tests in 9 bullets. All 13 exist and pin what the note says.

## Gaps a rebuilder would have to guess

- How a person proves it again without a password: the factor routes and the `reauth=1` sign-in. DESIGN has both; the note has neither (new claim 14).
- `409 no_password` and `403 password_not_allowed` on `POST /me/reauth` (`handleReauth`). The second is pinned by a test the note cites.
- The contents of `admin.StepUpKeys`. A link to the settings note would do.
- OpenAPI marks: `x-ghd-step-up: always` and `conditional` (DESIGN). Still not in the note.

## Required fixes

1. Decision, the proof paragraph. Old: `(an OIDC sign-in whose ID token has no `auth_time` carries no proof, and a SAML assertion's `AuthnInstant` is read the same way, and never taken as later than now)`. New: `(the OIDC `auth_time` claim or the SAML `AuthnInstant`, never taken as later than now; an OIDC sign-in whose ID token has no `auth_time` carries no proof, but a SAML assertion with no `AuthnInstant` is malformed and is read as now)`. Cite the SAML completion handler in `backend/internal/server/handler_auth.go`.
2. Decision. Move the `POST /me/reauth` bullet out of the "Routes ask in one of two ways" list into its own paragraph, and start it: `A person proves it again in one of three ways: with a password at `POST /me/reauth`; with a factor at the mid-session verify routes (`POST /auth/local/mfa/verify`, the passkey start and finish routes); or through the identity provider at `GET /auth/oidc/login?reauth=1` or `GET /auth/saml/login?reauth=1`, where the provider's time must be present, at most 5 minutes old and at most 1 minute ahead.`
3. Decision, last paragraph, and "Code that enforces it", fourth bullet. Add the citation for `connectRouter` in `backend/internal/server/routes.go`, which wires `POST /connect/approve`.

## Open questions in the note

The one question (DESIGN's sentence against DESIGN's list) is real, and it now names all five routes.

## Not checked

- No Go test was run (shared database); the 13 test bodies were read.
- `admin.StepUpKeys` contents.
- OpenAPI `x-ghd-step-up` values.
- Whether a test pins "a SAML assertion with no `AuthnInstant` is read as now".
