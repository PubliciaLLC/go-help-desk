---
title: Authentication overview review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Authentication overview review

Accuracy review of [[authn-overview]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: the table of every way in was checked row by row against `routes.go`, `server.go`, `oauth_server.go` and the middleware; every numbered rule and edge case was traced. The note was not edited.

## Summary verdict

**FAIL.** 61 claims checked: 51 true, 3 wrong, 6 imprecise, 1 unverifiable. A zero-tolerance note passes with 0 wrong. The authenticator order, the credential formats and lifetimes and all 26 rules hold in substance. The wrong claims are two sentences under Security notes ("every bearer secret … stored as SHA-256 only" and "removing access never does") and one edge case whose cited test pins something else.

## The table of every way in

Checked against `server/routes.go#Server.authRouter`, `#Server.guestRouter`, `#Server.connectRouter`, `#Server.meRouter`, `server/server.go#Server.buildRouter`, `#Server.ProtectMCP` and `server/oauth_server.go#Server.OAuthHandler`. Paths are under `backend/internal/` unless shown in full.

| # | Way in | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Local password | TRUE | `POST /local/login`; `server/handler_auth.go#Server.handleLocalLogin` writes `MFAPassed: owed.Passed()` | none |
| 2 | TOTP | TRUE | `POST /local/mfa/verify` behind `DenyMachineCredentials`; `#Server.handleMFAVerify` | none |
| 3 | Passkey (second factor) | TRUE | `/local/passkey/start`, `/finish` behind `DenyMachineCredentials` and `requirePasskeys` | none |
| 4 | OIDC | TRUE | `GET /oidc/login`, `GET /oidc/callback`; `domain/auth/oidc.go` sends `oidc.Nonce` and `oauth2.S256ChallengeOption` | none |
| 5 | SAML | TRUE | `GET /saml/login`, `POST /saml/acs`, `GET /saml/complete`; `spent_saml_handovers.token_hash` | none |
| 6 | Self-service signup | TRUE | `POST /signup`, `POST /verify-email`; `domain/registration/registration.go#tokenTTL` = 24 h | `GET /verify-email` (lookup) is in the Interfaces table but not in this row |
| 7 | First-run setup | TRUE | `server/handler_setup.go#Server.handleSetup` | none |
| 8 | API key | TRUE | `middleware/auth.go#APIKeyAuth` on both chains | none |
| 9 | OAuth client credentials | TRUE | `POST /api/v1/auth/oauth/token`; `domain/auth/oauth.go#accessTokenTTL` = 1 h, `SigningMethodHS256` | none |
| 10 | MCP connection: "`/mcp` only; every `/api/v1` route answers `401`" | IMPRECISE | `mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute`: a token is answered "exactly as a request with no credential: 401 on every route that needs one, and the public routes' own answer on the public ones" | "every `/api/v1` route answers as it would with no credential (`401` wherever one is needed)" |
| 11 | Guest link | TRUE | `#Server.guestRouter`: `GET /ticket`, `POST /follow-up`, `POST /replies`, `POST /attachments` behind `GuestAuth` | Say all of them are 404 while `guest_submission_enabled` is off |
| 12 | Password reset link | TRUE | `domain/passwordreset/passwordreset.go#TokenTTL` = 30 min; handler answers 204; package comment "The link never signs anybody in" | none |
| 13 | Re-authentication: "`POST /api/v1/me/reauth`, or `?reauth=1` on the SSO login routes" presenting "password, TOTP, passkey or a fresh SSO sign-in" | IMPRECISE (material) | `server/handler_reauth.go#Server.handleReauth` reads `{"password"}` and nothing else (`TestReauth_Password_ReadsOnlyThePassword`). A TOTP proof mid-session is `POST /api/v1/auth/local/mfa/verify` (`handler_auth.go#afterTOTPProof` sets `ProvedAt`; `stepup_signin_test.go#TestReauth_MFAVerifyMidSessionRefreshesProvedAt`); a passkey proof is `/auth/local/passkey/start` and `/finish`. `?reauth=1` on `/saml/login` and `/oidc/login`: true | Entry point: "`POST /api/v1/me/reauth` (password only); `POST /auth/local/mfa/verify` (TOTP) and `/auth/local/passkey/start`, `/finish` (passkey) on the signed-in session; `?reauth=1` on the SSO login routes" |
| 14 | Server console | TRUE | `cmd/server/args.go#serverSubcommands`; `unlock.go` and `resetfactors.go` stamp `audit.ViaCLI` | none |

## Rules (26)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `server.go#Server.buildRouter`: `ClientAddress`, `RequestID`, `jsonRecoverer`, `requestLogger`, `securityHeaders`, `origin.wrap`, `reputationDeadline`, `SessionAuth`, `APIKeyAuth`, `BearerAuth`, `ActorLimit`, `Provenance`, in that order | none |
| 2 | TRUE | `#Server.ProtectMCP`; `middleware/connection.go#ConnectionAuth` | Gap: `mcpChallenge` between `ConnectionAuth` and `RequireRole` |
| 3 | TRUE | `middleware/auth.go#hasExplicitCredential`, `#SessionAuth` | Add the tests that pin it: `middleware/auth_test.go#TestSessionAuth_KeyHeaderWins`, `server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession` |
| 4 | TRUE | `cmd/server/main.go` (`MaxAge: 86400 * 7`, `SameSiteLaxMode`, `Secure: auth.SecureCookies`); `domain/auth/session.go#SessionName` = `ghd_session` | The cookie value is the id signed and encrypted with keys derived from `SESSION_SECRET` (`sessionstore.New`, `domain/auth/sessionkeys.go#DeriveSessionKeys`); "carries only an opaque id" should say so, a rebuilder needs it |
| 5 | TRUE | `backend/queries/sessions.sql` `GetSession` comments and join; both tests exist | none |
| 6 | TRUE | `session.go#PreLoginWindow` 10 min, `#MFACodeWindow` 5 min, `#MFAEnrolWindow` 15 min; `SessionAuth` deletes on `PendingExpired` | `PendingExpired` is false for a session with no user, so the 10-minute pre-login session is not deleted by `SessionAuth`; say what ends it |
| 7 | TRUE | `auth.go#RequireMFA`, `#RequirePasswordCurrent`; test read | none |
| 8 | TRUE | `domain/user/service.go#ProductionBcryptCost` = 12, `#MinPasswordLength` = 8, `#MaxPasswordLength` = 72 | none |
| 9 | TRUE | `#MFAMaxFailedAttempts` = 5, `#MFALockDuration` = 15 min | none |
| 10 | TRUE | DESIGN "Passkeys (WebAuthn)": "asserted after the password, never instead of it" | none |
| 11 | IMPRECISE | "An OIDC sign-in counts as having passed MFA": `server/handler_auth.go#Server.signInSSO` says "with one exception: a role that must use a passkey (#616c)"; for such a role without a passkey-grade assertion the session is written `MFAPassed: false, PasskeyOwed: true`. The `amr` values are right (`FactorVerified: factorProved || passkeyGrade`), but the citation `OIDCClaims.AssertedMFA` returns true for `mfa` only; `fido` and `hwk` are `domain/auth/ssofactor.go#oidcPasskeyAMR` | State the exception; cite `signInSSO` and `ssofactor.go` |
| 12 | TRUE | `domain/user/service.go#canAdoptByEmail` (five refusals, in the order the rule lists) | none |
| 13 | TRUE | three tests read or named in DESIGN "SAML" | none |
| 14 | TRUE | `domain/user/user.go#MaySignInWithoutSAML` | none |
| 15 | TRUE | `domain/auth/apikey.go#GenerateToken` (32 bytes, hex), `#HashToken` | none |
| 16 | TRUE | `auth.go#APIKeyAuth`: `Expired`, `!IsActive`, `len(ScopesForRole) == 0` | none |
| 17 | TRUE | `server/handler_oauth_token.go#Server.grantClientCredentials` (`subtle.ConstantTimeCompare` on the hash); `oauth.go#Claims.SecretVersion` | none |
| 18 | TRUE | `auth.go#BearerAuth` | none |
| 19 | TRUE | `connection.go#ConnectionAuth`; `server/mcp_challenge.go#Server.mcpAudience` = issuer + `/mcp` | none |
| 20 | TRUE | `domain/connection/rules.go#Grantable`, `AccessTTL` 1 h, `RefreshTTL` 30 d, `GrantTTL` 90 d, `#VerifyPKCE` | none |
| 21 | TRUE | `middleware/guestauth.go#GuestAuth`, `guestNotFound`; `routes.go#Server.resolveGuestTokenForWrite` | none |
| 22 | TRUE | `domain/ticket/guesttoken.go#GuestTokenTTL` = 30 d | On a Closed ticket the previous link is not deleted ("closing stops rotating the link"): say so |
| 23 | TRUE | `passwordreset.go#TokenTTL`; `service.go#Service.Reset`; `connection_lifecycle_test.go` case "emailed-link password reset" | none |
| 24 | TRUE | `routes.go#Server.meRouter`, `#Server.authRouter`; `auth.go#DenyMachineCredentials` | none |
| 25 | IMPRECISE (incomplete) | True as far as it goes. DESIGN "Fresh proof…": also "remove a way to sign in, decide who may authenticate, or open a standing channel". `routes.go` asks on passkey deletes, the administrator's connection deletes, webhook create and reapprove and the reset-mail template | State the full class |
| 26 | TRUE | `handler_setup.go#Server.handleSetup` (409 first, then the token), `#setupTokenMatches` | none |

## Edge cases (7)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | IMPRECISE (citation) | The behaviour is true. The cited `middleware/auth_test.go#TestAPIKeyAuth_SkipsWhenActorAlreadySet` pins the opposite precedence (an actor already set wins over a key). The callout says "A test named for that exact case was not located"; it exists twice: `middleware/auth_test.go#TestSessionAuth_KeyHeaderWins` and `server/stepup_explicit_credential_test.go#TestSessionAuth_KeyHeaderWins` | Cite those two and delete the callout |
| 2 | TRUE | `handler_disabled_credentials_test.go#TestReEnabledUser_APIKeyStaysGone` | none |
| 3 | TRUE | `handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking` | none |
| 4 | TRUE | as way in 10 | none |
| 5 | TRUE | `handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface` (five staff routes 401; `Bearer` on a guest route 404) | none |
| 6 | **WRONG** (citation) | "An API key tries to verify a TOTP code: `403 session_required`" is cited to `handler_machine_cannot_set_credentials_test.go#TestMachineCredential_CannotTakeOverAnAccountThroughItsSecondFactor`. That test sends `PATCH /admin/users/{id}` with `reset_mfa: true`; it never calls `/auth/local/mfa/verify`. The pin is `handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget` | Replace the citation |
| 7 | TRUE (by name) | `setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin` exists | none |

## Other claims

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| Flowchart of the chain | TRUE | matches rule 1 and `ProtectMCP`; request id, panic guard, log and the reputation stamp are left out, which the caption does not say | Say the diagram shows the security-relevant layers only |
| Sequence diagram, password then TOTP | TRUE | `handleLocalLogin` (`PendingDeadline`), response key `mfa_needed`; `handleMFAVerify` (`ClaimMFAAttempt`, `VerifyMFACode`, `afterTOTPProof`); `mintSession` deletes the old row and mints a new id | none |
| Interfaces: `/api/v1/connect/request`, `/approve`, `/deny`: "the browser holding the binding cookie" | IMPRECISE | `routes.go#Server.connectRouter`: approve also needs a role, `DenyMachineCredentials`, `RequireMFA`, `RequirePasswordCurrent` and `RequireRecentAuth` | "…; approve also needs a full session with a fresh proof" |
| Interfaces: OAuth endpoints "anyone (read no cookie)" | TRUE | `oauth_server.go#Server.OAuthHandler` | none |
| Interfaces: `/me/reauth` and `/me/sessions/revoke` session only | TRUE | `meRouter`, inside the `DenyMachineCredentials` group | none |
| MCP: every MCP route accepts the four credentials | TRUE | `ProtectMCP` | none |
| Configuration: settings keys | TRUE | all twelve named keys are constants in `domain/admin/settings.go`; `APIKeyMaxLifetimeDefault` = 2 | none |
| Configuration: environment | TRUE | `config/config.go`; `domain/auth/jwtsecret.go#ResolveJWTSecret` (`len(env) >= 32`) | none |
| Events: "Sign-in failures are logged, not audited" | UNVERIFIABLE | no citation; not traced | Cite or cut |
| Security note: revocation is immediate, every credential checked against a stored row | TRUE | `GetSession` join, `APIKeyAuth`, `BearerAuth` lookup, `connectionLookup` | none |
| Security note: "Every bearer secret the server issues is random and stored as SHA-256 only" | **WRONG** | The session id is a bearer secret the server issues and it is stored as itself: `database/migrations` `CREATE TABLE sessions (id TEXT PRIMARY KEY` "Opaque random id; the cookie carries this"; `sessionstore.Save` writes `ID: session.ID`. DESIGN "Authentication Methods" relies on it: the JWT key "sits in the same database as session tokens, which are more sensitive: a reader of this table could already act as any signed-in user". [[adr-0008-secrets-stored-as-hashes]] lists API keys, client secrets, guest, reset and signup links and connection tokens, and does not list sessions. (The cookie is also signed and encrypted, so the row id alone is not the cookie; that is a different protection.) | Required fix 1 |
| Security note: "Making a credential needs fresh proof; removing access never does" | **WRONG** | `routes.go`: `DELETE /me/passkeys/{id}`, `DELETE /admin/users/{id}/passkeys/{credId}`, `DELETE /admin/users/{id}/connections`, `DELETE /admin/users/{id}/connections/{grantId}` and `DELETE /admin/connections` all carry `RequireRecentAuth`. `route_policy_test.go#TestRoutePolicy_StepUpCounts` comment: "four more: approving a connection and the administrator's three deletes of connections". DESIGN says a narrower thing: "Actions that only remove someone else's access never ask", and lists "remove a way to sign in" among the actions that do | Required fix 2 |
| Security notes: epoch, owner's authority, JWT key, `/mcp` only | TRUE | as rules 5, 16, 18, 19 and DESIGN "Authentication Methods" | none |
| Tests that pin it (seven names) | TRUE | all exist in the named files | none |

## Gaps a rebuilder would have to guess

1. That `/me/reauth` takes a password only, and where the other proofs are given (way in 13).
2. How the session cookie value is protected (signed and encrypted id) and that the id itself is stored unhashed.
3. `mcpChallenge` and the `WWW-Authenticate` answer on the MCP 401.
4. What ends a pre-login (no user) session at 10 minutes.
5. The passkey-required exception for SSO sign-ins (rule 11).
6. Which removals ask for a fresh proof.

## Diagram check

Flowchart: order correct for both chains; simplified as noted. Sequence diagram: correct, including the id rotation and `ProvedAt`.

## Required fixes

1. Security notes, old: "Every bearer secret the server issues is random and stored as SHA-256 only ([[adr-0008-secrets-stored-as-hashes]])." New: "API keys, OAuth client secrets, connection tokens, guest, reset and signup links and SAML hand-overs are random and stored as SHA-256 only ([[adr-0008-secrets-stored-as-hashes]]). A session id is random and stored as itself in `sessions.id`; the cookie carries it signed and encrypted with keys derived from `SESSION_SECRET`."
2. Security notes, old: "Making a credential needs fresh proof; removing access never does". New: "Making a credential, and adding, replacing or removing a way to sign in, needs fresh proof. Removing your own access (revoking your key, disconnecting your app, signing out everywhere) never does; an administrator deleting a person's passkey or connections is asked."
3. Edge case 6: cite `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget`.
4. Edge case 1: cite `backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins`; remove the callout.
5. Way in 13, way in 10, rule 11, rule 25, the connect row: as in the tables.

## The note's open questions

Both are real: DESIGN "Passkeys (WebAuthn)" does open with "later an alternative to the password itself", and `accessTokenTTL` is a constant with no setting.

## What I could not check

- "No idle timeout" beyond the absence of any refresh of `MaxAge` in `SessionAuth`.
- The sign-in failure logging claim.
- The frontend pages named under UI.
- No server-package test was run; three middleware tests were (pass).
