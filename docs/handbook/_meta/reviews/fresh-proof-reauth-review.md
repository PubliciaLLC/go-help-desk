---
title: Fresh proof and re-authentication review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Fresh proof and re-authentication review

Accuracy review of [[fresh-proof-reauth]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authorization): all 21 rules, the counts, the diagram and the callouts were traced to the code. The note was not edited. The S1 multi-factor work is not merged and the note does not describe it.

## Summary verdict

**PASS WITH FIXES.** 30 claims checked: 29 true, 0 wrong, 1 imprecise, 0 unverifiable. The 21 routes were recounted one by one and match the note's list exactly; the windows, the three refusals and every place that sets the proof match the code. The one imprecise item is in "Tests that pin it".

## Claims

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 2: 15 minutes, 5 minutes, 1 minute | TRUE | `domain/auth/session.go#RecentAuthWindow`, `#SSOFreshProofWindow`, `#ProofClockSkew` |
| 2 | Rule 3: `RecentAuth` false for nil, machine, zero; 15 minutes inclusive; up to 1 minute ahead | TRUE | `middleware/reauth.go#RecentAuth`: `age < -ProofClockSkew` false; `age <= RecentAuthWindow` |
| 3 | Rule 4: `401 unauthorized`, `403 session_required`, `403 reauth_required` "Confirm it's you to continue." | TRUE | `#RecentAuthOrRefuse`; `#RequireRecentAuth` calls it |
| 4 | Rule 5: the five setters | TRUE | grep of non-test `ProvedAt` writes in `internal/server`: `handler_auth.go` (password step; `afterTOTPProof`), `handler_passkeys.go` (`passkeyLoginSession`), `handler_signup.go`, `handler_reauth.go` |
| 5 | Rule 6: `PATCH /me/password` proves only where a password is accepted | TRUE | `handler_me.go#provedByPassword` |
| 6 | Rule 7: SSO time, never later than now, zero when absent; pending session stamped now | TRUE | `session.go#SSOProvedAt`; `handler_auth.go` `signInSSO` sets `sd.ProvedAt = now` on the pending branch |
| 7 | Rule 8: enrolment carries the earlier value | TRUE | `handler_auth.go`: `ProvedAt: prev.ProvedAt` in the rewrite helper; no other write found |
| 8 | Rule 9: twenty-one routes, as listed | TRUE | `routes.go`: 23 lines match `RequireRecentAuth`, two are comments. The 21 uses are, by line: connect approve (190); admin users create, password, passkey delete, two connection deletes (217 to 234); `DELETE /admin/connections` (241); SAML and OIDC saves (391, 397); admin API key (426); OAuth client create and rotate (438, 439); webhook create and reapprove (454, 461); email template (476); MFA enrol and confirm (541, 542); passkey register start, finish and delete (563 to 565); `POST /me/api-keys` (612). Every one is in the note and the note names no other |
| 9 | Rule 9: the probe test covers seventeen | TRUE | `route_rules_test.go#TestRoutes_AlwaysAskForAFreshProof`: 17 rows in its table |
| 10 | Rule 10: 21 `always` and 3 `conditional` rows | TRUE | `route_policy_test.go#TestRoutePolicy_StepUpCounts` asserts 21 and 3 |
| 11 | Rule 11: a machine credential gets `session_required` from the rule itself | TRUE | `RecentAuthOrRefuse` tests `a.Machine` before the proof |
| 12 | Rule 12: the four conditions on `PATCH /admin/users/{id}`; after other refusals, before the first write | TRUE | `handler_admin_users.go#Server.handleUpdateUser`: `roleChanges`, a changed email (compared without case), `body.ResetMFA`, `reEnables` |
| 13 | Rule 13: webhook re-point or turn-on; decided again on the locked row | TRUE | `handler_admin_credentials.go#Server.handleUpdateWebhook`: `repoints`, `turnsOn`, then `errNeedsProof` from the write |
| 14 | Rule 13: `POST /admin/webhooks` asks in the handler too | TRUE | `handleCreateWebhook` calls `RecentAuthOrRefuse` |
| 15 | Rule 14: `PATCH /admin/settings` asks for any step-up key | TRUE | `handler_admin_settings.go`: `bodyNamesAny(body, admin.StepUpKeys())` |
| 16 | Rule 15: `409 no_password`, `403 password_not_allowed`, `400 invalid_current_password`, `204` | TRUE | `handler_reauth.go#Server.handleReauth`; `handler_me.go#Server.verifyOwnPassword` |
| 17 | Rule 16: the limiter key `auth:change-password:<user id>` | TRUE | `verifyOwnPassword`: `"change-password:" + id`; `loginLimiter` is named `auth`; `ratelimit.go#Limiter.storeKey` joins with `:` |
| 18 | Rule 17: `prompt=login`, `max_age=0`; the two refusals | TRUE | `oidc.go#OIDCProvider.AuthorizationURLForReauth`; `handler_oidc.go` `fail("reauth_not_proved")`, `fail("reauth_wrong_account")` |
| 19 | Rule 17: `auth_time` at most 5 minutes old, at most 1 minute ahead | TRUE | `session.go#SSOFresh` |
| 20 | Rule 18: `ForceAuthn` on a per-request copy; `reauth=1` return | TRUE | `handler_auth.go#Server.handleSAMLLogin`, `#samlReauthQuery` |
| 21 | Rule 19: `reauth_methods` order and conditions | TRUE | `handler_reauth.go#Server.reauthMethods` |
| 22 | Rule 20: `needs_backup_factor` | TRUE | `handler_me.go`: `u.Role == user.RoleAdmin && u.PasswordHash == "" && noFactor`; `noFactor` is false when the count failed |
| 23 | Rule 21: the three proof paths are not retried; one retry | TRUE | `frontend/src/api/client.ts`: `PROOF_PATHS`, `_reauthRetried` |
| 24 | Edge case 6: three hours ahead is not a proof | TRUE | `RecentAuth` |
| 25 | Configuration: none | TRUE | the windows are constants |
| 26 | MCP: every MCP caller is `Machine` | TRUE for API keys and client tokens (`Machine: true` in `APIKeyAuth`); the connection-token path was not opened here, see below |
| 27 | Callout: DESIGN.md "never ask" sentence against five removal routes | TRUE | the five routes are in claim 8's list |
| 28 | Callout: DESIGN.md does not name `403 password_not_allowed` | TRUE | grep of DESIGN.md for `password_not_allowed` in the fresh-proof section finds nothing; the handler answers it |
| 29 | Data: `ProvedAt` is a payload field, no column | TRUE | `auth.SessionData` |
| 30 | "Tests that pin it": `TestRoutes_AlwaysAskForAFreshProof` covers "every always-ask route" | IMPRECISE | It covers seventeen of the twenty-one, as rule 9 itself says |

## Diagram

Correct for the password, TOTP and passkey paths. The note's sentence under it covers the SSO path, which leaves the page.

## Gaps a rebuilder would have to guess

1. Which always-ask routes lack `DenyMachineCredentials` on the route line (email template, MFA enrol, passkey routes, `POST /me/api-keys`); rule 11 says "most".
2. The four routes not in the seventeen-row probe are named only by kind.

## Disagreements between DESIGN.md and the code (confirmed)

1. DESIGN.md "Fresh proof for actions that make credentials (C-02)" says actions that only remove someone else's access never ask; its own list and `routes.go` make five removal routes ask.
2. DESIGN.md names `409 no_password` for `POST /me/reauth` and not `403 password_not_allowed`, which the handler answers.

The note flags both.

## Required fixes

- **F1 ("Tests that pin it").** Old: "every always-ask route refuses a stale session." New: "seventeen of the twenty-one always-ask routes refuse a stale session; the other four have their own tests (rule 9)."

## What I could not check

The `stepup_*` tests need the database; I read the ones cited for rules 9 and 10 and trusted the names of the rest (the checker confirms they exist). `TestOpenAPISpec_AuthMatchesRouter` was not opened, as the note itself says. The actor built for an MCP connection token was not opened.
