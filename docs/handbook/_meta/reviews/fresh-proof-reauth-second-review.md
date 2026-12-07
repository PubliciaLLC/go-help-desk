---
title: "Review: fresh-proof-reauth (second reviewer)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fresh-proof-reauth (second reviewer)

Accuracy review of [[fresh-proof-reauth]] at the pinned commit. Reviewer: Fable. Zero-tolerance note
(security): every numbered rule and every edge case was traced to the code. The note was not edited.

This record was written at the same time as [[fresh-proof-reauth-review]] by a second reviewer given
the same note. That record replaced this one on disk under the same name, so this one is kept under
its own name. **The two disagree on the verdict.** That record says PASS WITH FIXES and lists under
"What I could not check" that the actor on an MCP request was not opened. This record opened it and
found the one wrong claim (X1 below).

## Summary verdict

**FAIL.** 36 claims checked: 32 true, 1 wrong, 3 imprecise, 0 unverifiable. A zero-tolerance note
passes with 0 wrong.

All 21 rules and all 7 edge cases hold. The two the writer marked as riskiest are right: the 21
always-ask routes match `routes.go` path for path, and `reauth_methods` is built in the order
`password`, `totp`, `passkey`, `sso`.

The wrong claim is one sentence under Interfaces, "MCP tools": "every MCP caller is a machine
credential or a connection token (`Machine` true)". A browser session is admitted on `/mcp`. The
sentence's conclusion (no step-up route is reachable through MCP) is true, but for another reason,
and a rebuilder who believed the premise would leave the session authenticator out of the MCP chain.
The fix is one sentence, given below. Everything else needs only small rewording.

Method: code read at the worktree HEAD. DB-free tests run with `TEST_DATABASE_URL` unset, all
passing: `TestRecentAuth_Window`, `TestRequireRecentAuth_Refusals`, `TestRoutePolicy_StepUpCounts`.
No database-backed test was run; their bodies were read. The note makes no claim about CI. It
describes TOTP and passkey proofs as they are at the pinned commit and nothing from the MFA work
that is not merged.

Paths below are under `backend/internal/` unless shown in full.

## Rules (21)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `domain/auth/session.go#SessionData.ProvedAt` and its comment ("Zero for a session saved before it existed, which fails closed") | none |
| 2 | TRUE | `RecentAuthWindow = 15 * time.Minute`, `SSOFreshProofWindow = 5 * time.Minute`, `ProofClockSkew = time.Minute` | none |
| 3 | TRUE | `middleware/reauth.go#RecentAuth`: false for `a == nil || a.Machine || a.ProvedAt.IsZero()`; false for `age < -ProofClockSkew`; else `age <= RecentAuthWindow`. Test ran | none |
| 4 | TRUE | `#RecentAuthOrRefuse`: the three answers and their words; `#RequireRecentAuth` calls it | none |
| 5 | TRUE | `server/handler_auth.go` (`ProvedAt: now` at the password step), `#afterTOTPProof`, `handler_passkeys.go#passkeyLoginSession`, `handler_signup.go` (`ProvedAt: now`), `handler_reauth.go#Server.handleReauth`. A search for `ProvedAt` in `internal/server` finds no other setter but those of rules 6 and 7 | none |
| 6 | TRUE | `handler_me.go#provedByPassword` | none |
| 7 | TRUE | `session.go#SSOProvedAt` (zero stays zero, later than now becomes now); `handler_auth.go#Server.signInSSO` sets `sd.ProvedAt = now` inside `if !owed.Passed()` | none |
| 8 | TRUE | `handler_auth.go#afterTOTPFields` carries `prev.ProvedAt`; the enrol variant does not set it; the three tests exist | none |
| 9 | TRUE | Recount of `RequireRecentAuth` in `routes.go`: 23 matching lines, 2 of them comments (202, 557), so 21 routes: 217, 223, 229, 233, 234, 241 (users, connections), 391, 397 (SAML, OIDC), 426, 438, 439, 454, 461 (keys, clients, webhooks), 476 (email templates), 190 (`/connect/approve`), 541, 542, 563, 564, 565 (own factors), 612 (`/me/api-keys`). Each path is in the note's list and the list has no other. `TestRoutes_AlwaysAskForAFreshProof` holds 17 routes (recounted); the four it lacks are `/connect/approve` and the three connection deletes | Gap: the three connection deletes are probed in `handler_admin_connections_test.go` (three `reauth_required` assertions); the note says "their own tests" without naming one |
| 10 | TRUE | `route_policy_test.go#TestRoutePolicy_StepUpCounts` requires 21 and 3 (ran, passes). The probe's stale session is `time.Now().Add(-2 * auth.RecentAuthWindow)`, which is 30 minutes (`openapi_spec_test.go`, `probeSessionStore.Get`) | none |
| 11 | IMPRECISE | The behaviour is as stated. But "Most of them also carry `DenyMachineCredentials`" is weaker than the code: all 21 do. Fourteen have it on the route line (or, for `/connect/approve`, in the `With`), and the other seven have it on their group (`/email-templates`, one; the `/me` enrolment and passkey group, five; the `/me/api-keys` group, one) | "Every one of them also carries `DenyMachineCredentials` (on the route line or on its group) ..." |
| 12 | TRUE | `handler_admin_users.go#Server.handleUpdateUser`: `roleChanges`, `body.Email != nil && !emailUnchanged`, `body.ResetMFA`, `reEnables := body.Disabled != nil && !*body.Disabled && target.Disabled`; the comment says "Asked last of the refusals and before the first write" | none |
| 13 | TRUE | `handler_admin_credentials.go#Server.handleUpdateWebhook`: `repoints`, `turnsOn`, then `errNeedsProof` from the locked write answered through `RecentAuthOrRefuse`; `#Server.handleCreateWebhook` calls the rule in the handler | none |
| 14 | TRUE | `handler_admin_settings.go`: `bodyNamesAny(body, admin.StepUpKeys()) && !authmw.RecentAuthOrRefuse(...)`; `domain/admin/settings.go#StepUpKeys` filters on `WriterStepUp` | none |
| 15 | TRUE | `handler_reauth.go#Server.handleReauth`: `decodeJSON`; `409 no_password`; `403 password_not_allowed`; `verifyOwnPassword`; `sd.ProvedAt = time.Now()`; 204. The route sits in the `/me` group that is session only and behind `RequireMFA` (comment at the route) | none |
| 16 | TRUE | `handler_me.go#Server.verifyOwnPassword`: `throttleKey := "change-password:" + id.String()`, tarpit, then the count on a wrong password only; the limiter is `ratelimit.New(s.rateStore, "auth", ...)` and `Limiter.storeKey` joins name, `:` and key | none |
| 17 | TRUE | `domain/auth/oidc.go#OIDCProvider.AuthorizationURLForReauth` (`prompt=login`, `max_age=0`); `handler_oidc.go`: `sd.ReauthRequested`, `auth.SSOFresh`, `fail("reauth_not_proved")`, `fail("reauth_wrong_account")` for `ErrNotFound` or another id, before provisioning | Small gap: the same-account check runs only when the session that asked holds a user (`sd.UserID != uuid.Nil`) |
| 18 | TRUE | `handler_auth.go#Server.handleSAMLLogin` (value copy, `ForceAuthn`), `samlReauthQuery = "reauth=1"`, the hand-over's `SSOFresh` and same-account checks | none |
| 19 | TRUE | `handler_reauth.go#Server.reauthMethods`: appends `password` (hash present and `IsLocalAuthAllowed`), `totp` (`MFAEnabled`), `passkey` (`passkeys > 0 && s.passkeysAvailable()`), then `sso`; SAML first in the `switch`, OIDC only with `MaySignInWithoutSAML`. `handler_me.go#Server.handleGetMe` clears both fields for `a.Machine`; both are `omitempty` | none |
| 20 | TRUE | `handler_me.go#Server.meView`: `u.Role == user.RoleAdmin && u.PasswordHash == "" && noFactor`; `noFactor` is `counted && !u.MFAEnabled && passkeys == 0` | none |
| 21 | TRUE | `frontend/src/api/client.ts`: `PROOF_PATHS = ['/me/reauth', '/auth/local/mfa/verify', '/auth/local/passkey/finish']`, `_reauthRetried`, `reauth.request()`; `frontend/src/lib/reauth.ts` keeps one pending promise | none |

## Edge cases (7)

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | test exists; the `/me` group carries `DenyMachineCredentials` |
| 2 | TRUE | test exists; route comment "a half-signed-in session finishes signing in first" |
| 3 | TRUE | `SSOFresh` is false for a zero time; `fail("reauth_not_proved")` |
| 4 | TRUE | the freshness check is under `sd.ReauthRequested` only; `SSOProvedAt` carries the old time |
| 5 | TRUE | test exists by that name; `auth.SAMLAuthnInstant` is the only source the hand-over reads |
| 6 | TRUE | `reauth_test.go`, row "hours ahead is not a proof", `noon.Add(3 * time.Hour)`, false. Ran |
| 7 | TRUE | `reEnables` needs `target.Disabled`; test exists by that name |

## Other claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| X1 | Interfaces, MCP tools: "every MCP caller is a machine credential or a connection token (`Machine` true), so no step-up route is reachable through MCP" | **WRONG** | `server/server.go#Server.ProtectMCP` puts `authmw.SessionAuth(s.sessions)` first in the MCP chain, and its comment lists "session, API key, OAuth client, then ConnectionAuth". `protect_mcp_origin_test.go`, subtest "a signed-in browser session, the case the check exists for", signs in with a password and calls `list_statuses` over `/mcp` with the cookie. `mcp/server.go` says "Sessions are not scoped: a session is the person". A session actor has `Machine` false. The conclusion holds for another reason: the eleven MCP tools (`domain/capability/tools.go`) are ticket and catalogue tools and none is a twin of a step-up route | Old: "Not applicable: every MCP caller is a machine credential or a connection token (`Machine` true), so no step-up route is reachable through MCP." New: "Not applicable: no MCP tool is a twin of a step-up route (the eleven tools read and write tickets and read the catalogue). A browser session is admitted on `/mcp` as well as machine credentials and connection tokens, so this rests on the tool list, not on who may call." |
| X2 | Data: `rate_limit_counters`, key `auth:change-password:<user id>` | TRUE | see rule 16 | none |
| X3 | Diagram | TRUE | matches `client.ts` and `reauth.ts`; the dialog's proof may be `/me/reauth`, a TOTP or passkey proof, or the SSO redirect | The arrow "S-->>D: 204" was confirmed for `/me/reauth` only; the status of the TOTP and passkey proof routes was not checked |
| X4 | Callout under the REST table: the `x-ghd-step-up` claim "rests on DESIGN.md" | IMPRECISE | It can be closed. `docs/api/openapi.yaml` has exactly 21 `x-ghd-step-up: always` and 3 `x-ghd-step-up: conditional` lines, and `openapi_spec_test.go#TestOpenAPISpec_AuthMatchesRouter` compares each operation's mark with `routePolicy` and with the measured probe ("x-ghd-step-up is %q; the router asks for a fresh proof: %q") | Replace the callout with the statement and a `test:` citation of `TestOpenAPISpec_AuthMatchesRouter` |
| X5 | Callout under Security notes: DESIGN.md's "never ask" sentence against "five removal routes" | IMPRECISE | Three, not five, contradict the sentence. DESIGN.md's rule covers actions that "add, replace or remove a way to sign in", so the two passkey deletes are inside the rule as written. The three administrator deletes of connections remove access only, and DESIGN.md lists them as always-ask in the same section | "... include three routes that only remove access: the three administrator deletes of connections. (The two passkey deletes remove a way to sign in, which the rule names.)" |
| X6 | Callout: DESIGN.md names `409 no_password` but not `403 password_not_allowed` | TRUE | `password_not_allowed` does not occur in `docs/DESIGN.md`; the handler writes it | none |
| X7 | Configuration: no setting; the reason | TRUE | comment on `RecentAuthWindow` | none |
| X8 | Security notes: an SSO-only administrator, `server unlock <email>` | TRUE | DESIGN.md "Fresh proof ...", Break-glass bullet | none |

## Gap list (what a rebuilder would have to guess)

- **G1.** The `403 session_required` message text is not stated (`middleware/auth.go#SessionRequiredMessage`).
- **G2.** Rule 9 does not name the tests that probe the three connection deletes.
- **G3.** Rule 5 says "a passkey sign-in finish". The same route is the mid-session proof the dialog
  uses (`/auth/local/passkey/start` and `/finish` on a signed-in session); the rule should say
  "at sign-in or mid-session", as it does for TOTP.
- **G4.** Rule 19 does not say that the list is never null for a session (`methods = []string{}`),
  or that a failed passkey count leaves `passkey` out.
- **G5.** The `/login?error=...` values are stated; the page text for them is not (DESIGN.md gives
  "Your identity provider did not confirm a fresh sign-in" for `reauth_not_proved`).
- **G6.** The note says no audit entry is written for a proof. That was confirmed for
  `handleReauth` only.
- **G7.** "Tests that pin it" says `TestRoutes_AlwaysAskForAFreshProof` covers "every always-ask
  route"; it covers seventeen, as rule 9 says. (Found by the other record; confirmed here.)

## Diagram check

The sequence diagram matches the interceptor and the store. See X3 for the one status left unchecked.

## Disagreements between DESIGN.md and the code, confirmed

1. DESIGN.md says "Actions that only remove someone else's access never ask". Its own list in the
   same section, and `routes.go`, make the three administrator deletes of connections always ask.
2. DESIGN.md gives `POST /me/reauth` the answers 204, `400 invalid_current_password` and
   `409 no_password`. The code also answers `403 password_not_allowed` where sign-in would not
   accept a password. DESIGN.md states the condition but not the status or code.

## Required fixes

1. X1 (WRONG): replace the MCP tools sentence with the text in the table.
2. Rule 11: "Most of them" becomes "Every one of them".
3. X4: close the callout with the test.
4. X5: three routes, not five.
5. G7: "seventeen of the twenty-one" under "Tests that pin it".

## What I could not check

- Database-backed tests were read, not run.
- The Playwright tests cited by rule 21 were not opened; the checker confirms their titles exist.
