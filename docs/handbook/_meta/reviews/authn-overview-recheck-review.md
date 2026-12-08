---
title: Authentication overview recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Authentication overview recheck review

Second-pass accuracy review of [[authn-overview]] at the pinned commit, after the note failed the first review ([[authn-overview-review]]). Reviewer: Fable. Zero-tolerance note: all 26 numbered rules were read against the code again, every first-round finding was re-traced, and the changed rows of the table of ways in were checked. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 47 claims checked: 45 true, 0 wrong, 2 imprecise, 0 unverifiable. All three first-round wrong claims are fixed and true, and so are the six imprecise ones and the one unverifiable one. Two small imprecisions remain: what `mcpChallenge` does (rule 2, new text) and the order of the later layers in the flow diagram for the MCP chain.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Security note: "every bearer secret ... stored as SHA-256 only" | WRONG | Lists the hashed secrets by name; says a session id is stored as itself in `sessions.id` and the cookie carries it signed and encrypted | FIXED, TRUE | `domain/auth/sessionkeys.go#DeriveSessionKeys` derives an HMAC key and an encryption key from `SESSION_SECRET` by HKDF; `spent_saml_handovers.token_hash` is a 32-byte hash (migration 000035); `domain/auth/apikey.go#GenerateToken` returns the hash for storage |
| Security note: "removing access never does" | WRONG | Own-access removals never ask; adding, replacing or removing a way to sign in does; the administrator's deletes of a passkey or connections do ask | FIXED, TRUE | `server/routes.go#Server.meRouter`: `DELETE /me/api-keys/{id}`, `DELETE /me/connections...` and `POST /me/sessions/revoke` carry no `RequireRecentAuth`; `DELETE /me/passkeys/{id}` does; `adminRouter`: the passkey delete and the three connection deletes do |
| Edge case 6 | WRONG (citation) | `handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget` | FIXED, TRUE | The test posts the MFA verify route from a key and requires 403 |
| Way in 10 | IMPRECISE | "answers as it would with no credential (`401` wherever one is needed)" | FIXED, TRUE | `middleware/connection.go#ConnectionAuth` is installed only in `ProtectMCP` |
| Way in 13 | IMPRECISE (material) | `/me/reauth` is password only; TOTP and passkey proofs go through the sign-in routes on the signed-in session; `?reauth=1` on the SSO login routes | FIXED, TRUE | As the first review traced; `routes.go#Server.authRouter` keeps those routes open to a session (`DenyMachineCredentials` only) |
| Rule 11 | IMPRECISE | States the passkey-required exception and cites `signInSSO` and `ssofactor.go` | FIXED, TRUE | `server/handler_auth.go#Server.signInSSO`: `FactorVerified: factorProved || passkeyGrade`; for a passkey-required role that still owes a step, `MFAPassed = false` and `PasskeyOwed` is set; `domain/auth/ssofactor.go`: `oidcPasskeyAMR = {"fido", "hwk"}` |
| Rule 25 | IMPRECISE (incomplete) | Full class, with the administrator's deletes flagged | FIXED, TRUE | as above |
| Edge case 1 | IMPRECISE (citation) | Cites both `TestSessionAuth_KeyHeaderWins` tests | FIXED | both exist (the checker resolves them) |
| Connect row | IMPRECISE | Approve also needs a role, a full session, no machine credential and a fresh proof | FIXED, TRUE | `routes.go#Server.connectRouter`: `RequireRole`, `DenyMachineCredentials`, `RequireMFA`, `RequirePasswordCurrent`, `RequireRecentAuth` |
| Events: sign-in failures "logged, not audited" | UNVERIFIABLE | "A failed sign-in writes no audit entry"; logging is left as not traced | FIXED, TRUE | `handleLocalLogin` and the rest of `handler_auth.go` up to line 340 hold no audit call; the user service's seven audit callers do not include sign-in |

## Rules, all 26 re-read

| # | Verdict | Evidence (for rules whose text changed, or that I traced afresh) |
|---|---|---|
| 1 | TRUE | `server/server.go#Server.buildRouter`, twelve `r.Use` calls in the order given |
| 2 | IMPRECISE | `ConnectionAuth` after the three authenticators and only on the MCP chain: true. New text: "Then `mcpChallenge` adds the `WWW-Authenticate` challenge to the `401` a caller with no actor receives". `server/mcp_challenge.go#Server.mcpChallenge` sets the header only when MCP connections are effective and `BASE_URL` yields an issuer (`on && ok`); with connections off the 401 carries no challenge |
| 3 | TRUE | first review; text unchanged |
| 4 | TRUE (new detail) | `domain/auth/session.go`: `SessionName = "ghd_session"`; `cmd/server/main.go`: `Path: "/"`, `MaxAge: 86400 * 7`, `HttpOnly`, `SameSiteLaxMode`, `Secure: auth.SecureCookies(cfg.BaseURL)`; keys from `DeriveSessionKeys` |
| 5 | TRUE | `queries/sessions.sql` line 1 is `GetSession`; its comment states the join on the owner (disabled, deleted, service account) |
| 6 | TRUE (new detail) | `PreLoginWindow = 10 * time.Minute`, set as `opts.MaxAge` in `handler_auth.go#Server.mintSession`; `SessionData.PendingExpired` returns false when `UserID == uuid.Nil`; `MFACodeWindow = 5 min`, `MFAEnrolWindow = 15 min` through `PendingDeadline` |
| 7 | TRUE | `middleware/auth.go#RequireMFA`, `#RequirePasswordCurrent` |
| 8 | TRUE | `ProductionBcryptCost = 12`; `MinPasswordLength = 8`, `MaxPasswordLength = 72` |
| 9 | TRUE | `MFAMaxFailedAttempts = 5`, `MFALockDuration = 15 * time.Minute` |
| 10 | TRUE | first review; `authRouter` puts the passkey sign-in routes behind `DenyMachineCredentials` and `requirePasskeys`, on the pending session |
| 11 | TRUE | above |
| 12 | TRUE | `domain/user/service.go#canAdoptByEmail`: service account, inactive, administrator, SAML subject, other OIDC subject each refuse |
| 13 | TRUE | first review; text unchanged |
| 14 | TRUE | `domain/user/user.go#MaySignInWithoutSAML`: `!samlEnabled || role == RoleAdmin` |
| 15 | TRUE | `GenerateToken`: 32 random bytes, hex; `HashToken` |
| 16 | TRUE | `middleware/auth.go#APIKeyAuth`: `key.Expired`, `!u.IsActive()`, `len(auth.ScopesForRole(...)) == 0` |
| 17 | TRUE | `server/handler_oauth_token.go#Server.grantClientCredentials`: `subtle.ConstantTimeCompare` of the presented hash and `client.HashedSecret`; `accessTokenTTL = time.Hour`; `SigningMethodHS256` |
| 18 | TRUE | `BearerAuth`: client lookup on every request; version check skipped for an empty claim; `!u.IsActive() || !u.ServiceAccount` refuses |
| 19 | TRUE | `ConnectionAuth`: refuses when off, when `tok.Resource != audience`, when the role is not valid; a lookup error is 500 |
| 20 | TRUE | `domain/connection/rules.go`: `Grantable()` returns the two scopes; `AccessTTL = time.Hour`, `RefreshTTL = 30 * 24h`, `GrantTTL = 90 * 24h` |
| 21 | TRUE | `middleware/guestauth.go#GuestAuth`: prefix `Guest `; every refusal is `guestNotFound` |
| 22 | TRUE (new detail) | `domain/ticket/guesttoken.go`: `GuestTokenTTL = 30 * 24 * time.Hour`; its comment: closing stops rotating the link instead of revoking it, so the last link reads the archive until it expires (#349) |
| 23 | TRUE | `domain/passwordreset/passwordreset.go#TokenTTL = 30 * time.Minute`; `passwordresetstore.Store.Redeem` sweeps the account's connections |
| 24 | TRUE | `DenyMachineCredentials` answers `403 session_required` to a machine |
| 25 | TRUE | above; `RecentAuthWindow = 15 * time.Minute` |
| 26 | TRUE | `server/handler_setup.go#Server.handleSetup`: the `409 already_configured` answer precedes `setupTokenMatches`, which compares SHA-256 digests with `subtle.ConstantTimeCompare` |

## Other claims sampled

| Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|
| Way in 11: four guest-link routes; all answer 404 while `guest_submission_enabled` is off | TRUE | `routes.go#Server.guestRouter` (`/ticket`, `/follow-up`, `/replies`, `/attachments` under `GuestAuth`); `handler_guest.go` checks `GuestSubmissionEnabled` | none |
| Way in 9: one-hour HS256 JWT from `POST /api/v1/auth/oauth/token` | TRUE | rule 17 | none |
| Way in 14: `unlock` and `reset-factors`, audited with door `cli` | TRUE | `cmd/server/unlock.go`, `resetfactors.go`: `audit.ViaCLI` | none |
| Configuration: `api_key_max_lifetime_years` default 2 | TRUE | `domain/admin/settings.go`: `APIKeyMaxLifetimeDefault = 2` | none |
| Configuration: `JWT_SECRET` unset or shorter than 32 bytes means a generated key in `instance_secrets` | TRUE | `domain/auth/jwtsecret.go#ResolveJWTSecret`: `len(env) >= 32` | none |
| Interfaces: `/api/v1/auth/local/mfa/verify` and the passkey routes refuse a machine | TRUE | `authRouter` | none |
| Sequence diagram: pending session with `PendingUntil` now plus 5 minutes | TRUE | `PendingDeadline(now, false)` | none |
| Flow diagram: "ConnectionAuth, then ActorLimit and Provenance, then the route group (RequireRole, RequireMFA, RequireResource), then BuildViewer" | IMPRECISE | Right for `/api/`. On the MCP chain, the only one that has `ConnectionAuth`, the order after it is `mcpChallenge`, `RequireRole`, `RequireMFA`, then `ActorLimit`, `Provenance`, `BuildViewer`, and there is no `RequireResource` (`server.go#Server.ProtectMCP`). So on MCP the role and MFA gates run before `ActorLimit`, not after. The caption names two differences between the chains and not this one. The comment in `buildRouter` shows the order matters: the `/api/` chain has no `RequireMFA` in front of `ActorLimit`, so `ActorLimit` itself skips a session that has not finished signing in | See required fix 2 |

## Gaps a rebuilder would have to guess

1. When the MCP 401 carries a `WWW-Authenticate` challenge (rule 2).
2. The order of `RequireRole`, `RequireMFA` and `ActorLimit` on the MCP chain, unless the reader goes to [[request-lifecycle]] rule 23, which has it right.

## Diagram check

- Flowchart: the authenticators and their order are right for both chains. The layers after them are drawn in the `/api/` order only (above).
- Sequence diagram: correct, including the id rotation and `ProvedAt`.

## Required fixes

1. Rule 2. Old: `Then mcpChallenge adds the WWW-Authenticate challenge to the 401 a caller with no actor receives, and RequireRole runs.` New: `Then mcpChallenge, while MCP connections are on and BASE_URL yields an issuer, adds the WWW-Authenticate challenge to the 401 a caller with no actor receives, and RequireRole runs.`
2. Flow diagram caption. Add: `The layers after the authenticators are drawn in the /api/ order. On the MCP routes RequireRole and RequireMFA run before ActorLimit and Provenance, and there is no RequireResource; see the request lifecycle note, rule 23.`

## The note's open questions

All three are real. The second (the administrator's deletes ask although DESIGN says removals of someone else's access never ask) matches `adminRouter`.

## What I could not check

- "No idle timeout" beyond the fixed `MaxAge` and the absence of any refresh in `SessionAuth`.
- Whether a failed sign-in is logged; the note now says it did not trace this either.
- The frontend pages named under UI.
- I ran no test of the server package.
