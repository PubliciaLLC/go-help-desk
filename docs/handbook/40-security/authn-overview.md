---
title: Authentication overview
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/cleanup_gate.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/middleware/connection.go
  - backend/internal/middleware/guestauth.go
  - backend/internal/middleware/reauth.go
  - backend/internal/server/routes.go
  - backend/internal/server/server.go
  - backend/internal/domain/auth/**
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/queries/sessions.sql
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/user/service.go
design_sections:
  - Authentication
  - Local Auth (Default)
  - Forgot password (#451)
  - Passkeys (WebAuthn)
  - SAML (Optional, Off by Default)
  - OIDC (Optional, Off by Default)
  - Self-Service Signup (Optional, Off by Default)
  - Guest Submission (Optional, Off by Default)
  - Authentication Methods
  - Credential Scopes
  - OAuth Clients and Service Users
  - "MCP connections: OAuth authorization code with PKCE (1.3.0)"
  - Fresh proof for actions that make credentials (C-02)
  - Connections die with the owner's authority, and with recovery
  - Restricted sessions and own factor changes
migrations: ["000020", "000022", "000029", "000041", "000049", "000072", "000073", "000076"]
openapi_tags: []
aliases: [authentication, ways in, authn]
---
# Authentication overview

This note is the map of every way a caller proves who it is to Go Help Desk, what credential
each way produces, and what that credential can reach. A person signs in through a browser and
gets a session. A script uses an API key or an OAuth client. An AI assistant uses an MCP
connection token. A guest uses a link. The feature chapters hold the detail; this note holds
the shape that ties them together, so a rebuilder can see the whole set before building one.

**Spec:** `DESIGN.md`, sections "Authentication", "Authentication Methods", "Credential
Scopes" and "MCP connections: OAuth authorization code with PKCE (1.3.0)". This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: every sign-in method, every credential type, the order the authenticators run, what a
half-signed-in session and a restricted session may do, sessions and the security epoch in outline, fresh proof in
outline, and which credential reaches which surface.

Out, and where it lives: passwords, hashing and the console unlock ([[local-auth-and-passwords]]);
session rows and cookies ([[sessions-and-jwt]]); TOTP ([[mfa-totp]]); passkeys ([[passkeys]],
[[passkey-required-roles]]); SAML ([[saml]]); OIDC ([[oidc]]); signup ([[self-service-signup]]);
API keys ([[api-keys]]); OAuth clients ([[oauth-clients-and-service-users]]); MCP connections
([[mcp-connections]]); guest links ([[guest-access]]); fresh proof ([[fresh-proof-reauth]]);
revocation when an owner changes ([[credential-lifecycle]]); scopes on the API
([[auth-methods-and-scopes]]).

## Concepts

- **Session**: a row in Postgres named by an opaque id in an HttpOnly cookie.
- **Half-signed-in session**: a session with a user whose `MFAPassed` is false: it still owes a second step (a code, a passkey, or a first enrolment). See rule 7.
- **Restricted session**: a session that passed MFA but does not prove a second factor the account holds now (it proved none, or the factor it proved was replaced or removed). It reaches only the cleanup screen's routes. See rule 27 and [[glossary#Restricted session]].
- **Machine credential**: an API key, an OAuth client token or a connection token. See [[glossary#Machine credential]].
- **Scope**: `resource:action` on a machine credential; it narrows and never grants. See [[glossary#Scope]].
- **Fresh proof**: a proof of identity from the last 15 minutes. See [[glossary#Fresh proof]].
- **Security epoch**: a counter on the account that kills every older session. See [[glossary#Security epoch]] and [[glossary#Session epoch]].
- Also: [[glossary#API key]], [[glossary#OAuth client]], [[glossary#Service user]], [[glossary#Connection token]], [[glossary#MCP connection]], [[glossary#Guest]], [[glossary#MFA]], [[glossary#TOTP]], [[glossary#Passkey]], [[glossary#SAML]], [[glossary#OIDC]], [[glossary#SSO]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `sessions` | one row per browser session; `account_epoch` | [[data-identity-and-sessions]] |
| `users` | `password_hash`, `mfa_*`, `saml_subject`, `oidc_subject`, `session_epoch`, `service_account` | [[data-identity-and-sessions]] |
| `webauthn_credentials` | registered passkeys | [[data-identity-and-sessions]] |
| `pending_registrations` | signup links (hash only) | [[data-identity-and-sessions]] |
| `password_reset_tokens` | reset links (hash only) | [[data-identity-and-sessions]] |
| `spent_saml_handovers` | SAML hand-overs already used | [[data-identity-and-sessions]] |
| `api_keys` | keys (SHA-256 only), scopes, expiry, owner | [[data-credentials]] |
| `oauth_clients` | client id, secret hash, scopes, service user | [[data-credentials]] |
| `oauth_public_clients`, `oauth_authorization_requests`, `oauth_grants`, `oauth_tokens` | MCP connection registration, consent, grants, tokens | [[data-mcp-connections]] |
| `guest_access_tokens` | guest links (hash only) | [[data-instance-and-misc]] |
| `instance_secrets` | the generated JWT signing key | [[data-instance-and-misc]] |
| `rate_limit_counters` | sign-in, signup, reset and MFA throttles | [[data-instance-and-misc]] |

## Every way in

| # | Way in | Entry point | Presents | Yields | Reaches |
|---|---|---|---|---|---|
| 1 | Local password | `POST /api/v1/auth/local/login` | email, password | session; `MFAPassed` false if a factor is owed (always when the account holds one; see rule 28) | everything the role allows, once fully signed in |
| 2 | TOTP | `POST /api/v1/auth/local/mfa/verify` on the pending session | 6-digit code | the session re-minted under a new id, `MFAPassed` true | as 1 |
| 3 | Passkey (second factor) | `POST /api/v1/auth/local/passkey/start` and `/finish` on the pending session | WebAuthn assertion | the session re-minted under a new id, `MFAPassed` true | as 1 |
| 4 | OIDC | `GET /api/v1/auth/oidc/login`, then `GET /api/v1/auth/oidc/callback` | provider's ID token (code flow, PKCE S256, state, nonce) | a fresh session | as 1 |
| 5 | SAML | `GET /api/v1/auth/saml/login`, `POST /api/v1/auth/saml/acs`, `GET /api/v1/auth/saml/complete` | signed assertion, then a one-use hand-over | a session | as 1 |
| 6 | Self-service signup | `POST /api/v1/auth/signup`, then `GET` (look up the link) and `POST /api/v1/auth/verify-email` | mailed link (24 hours, hashed) | a new `user`-role account and its session | a requester's reach |
| 7 | First-run setup | `POST /api/v1/setup` | email, name, password, optional `SETUP_TOKEN` | the first administrator | `409` once any user row exists |
| 8 | API key | any `/api/v1` route and the MCP routes | `Authorization: ApiKey <token>` | machine actor at the owner's role, with the key's scopes | REST and MCP, never session-only routes |
| 9 | OAuth client credentials | `POST /api/v1/auth/oauth/token` | client id and secret | a 1-hour HS256 JWT; then `Authorization: Bearer <jwt>` | REST and MCP as the client's service user |
| 10 | MCP connection | `/oauth/authorize`, consent at `/connect`, `POST /oauth/token` | PKCE S256 code, then `ghd_at_` access and `ghd_rt_` refresh tokens | machine actor at the approving person's current role, scopes `tickets:read` and optionally `tickets:write` | `/mcp` only; every `/api/v1` route answers as it would with no credential (`401` wherever one is needed) |
| 11 | Guest link | `/api/v1/guest/ticket`, `/guest/replies`, `/guest/follow-up`, `/guest/attachments` | `Authorization: Guest <token>` | guest viewer bound to one ticket | that ticket's guest routes only; all four answer `404` while `guest_submission_enabled` is off |
| 12 | Password reset link | `POST /api/v1/auth/reset-password` | mailed link (30 minutes, hashed) | a new password and `204`; **never a session** | nothing until the person signs in |
| 13 | Re-authentication | `POST /api/v1/me/reauth` (password only); `POST /api/v1/auth/local/mfa/verify` (TOTP) and `/api/v1/auth/local/passkey/start` and `/finish` (passkey) on the signed-in session; `?reauth=1` on `/api/v1/auth/saml/login` and `/api/v1/auth/oidc/login` (a fresh SSO sign-in) | the password, a TOTP code, a passkey or a fresh SSO sign-in | the same session with a new `ProvedAt` | the step-up routes for 15 minutes |
| 14 | Server console | `server unlock <email>`, `server reset-factors <email>` | shell access to the host | a temporary password, or cleared factors | the operator's own act, audited with door `cli` |

(spec: DESIGN.md, section "Authentication Methods") (spec: DESIGN.md, section "Authentication")

## Rules

1. Every `/api/` request passes through, in order: client address, request id, panic guard, request log, security headers, the origin guard, the reputation deadline stamp, then the authenticators `SessionAuth`, `APIKeyAuth`, `BearerAuth`, then the cleanup gate `CleanupOnlyGate`, then `ActorLimit` and `Provenance`. Each authenticator runs only when no earlier one set an actor. (src: backend/internal/server/server.go#Server.buildRouter)
2. The MCP routes use the same authenticators plus one more, `ConnectionAuth`, which runs after them and is installed on the MCP chain and nowhere else. Then `mcpChallenge`, while MCP connections are on and `BASE_URL` yields an issuer, adds the `WWW-Authenticate` challenge to the `401` a caller with no actor receives; then the same `CleanupOnlyGate` as on `/api/`, then `RequireRole`. (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute)
3. A request whose `Authorization` header starts `ApiKey ` or `Bearer ` is never authenticated by the session cookie, even a valid one; if the explicit credential does not verify, the request is anonymous; a lookup that fails is not that outcome (rule 30). Other schemes, such as a proxy's `Basic`, leave the session alone. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession) (spec: DESIGN.md, section "Authentication Methods")
4. A session is a row in `sessions`, whose primary key `sessions.id` is the session id, stored as is. The cookie `ghd_session` carries that id, signed and encrypted with keys derived from `SESSION_SECRET`; it is `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when `BASE_URL` is `https`, and lives 7 days with no idle timeout. (src: backend/internal/domain/auth/session.go#SessionName) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes) (spec: DESIGN.md, section "Authentication Methods")
5. The session read joins the owner, so a session whose owner is disabled, deleted or a service account does not load, and one minted under an older security epoch does not load either. The same read returns the account's factors (whether TOTP is on, a 16-hex-character fingerprint of the TOTP secret, the passkey ids), and the store sets `CleanupOnly` from them on every load (rule 27); a value stored in the payload is never trusted. (src: backend/queries/sessions.sql:1) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_StoredCleanupOnlyIsOverwritten) (test: backend/internal/server/handler_revocation_test.go#TestDisabledUser_SessionWrittenBeforeDisable_DoesNotAuthenticate) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead) (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
6. A session that belongs to nobody yet (OIDC state, a passkey challenge) is written with a 10-minute lifetime (`PreLoginWindow`), set as the cookie's `MaxAge` and so the row's expiry. `PendingExpired` is false for such a session, so `SessionAuth` does not delete it; the row simply stops loading when it expires. A half-signed-in session with a user has a `PendingUntil` deadline: 5 minutes when a code from an existing factor is owed and 15 minutes for first-time enrolment. Past that deadline `SessionAuth` deletes it. (src: backend/internal/domain/auth/session.go#PendingDeadline) (src: backend/internal/domain/auth/session.go#PreLoginWindow) (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/server/handler_auth.go#Server.mintSession) (spec: DESIGN.md, section "Local Auth (Default)")
7. A half-signed-in session reaches only the step it still owes: every route group that serves data carries `RequireMFA`, and a session that still owes a password change set by the console unlock may change the password and nothing else. (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#RequirePasswordCurrent) (test: backend/internal/server/handler_auth_hardening_test.go#TestHalfAuthenticatedSession_CannotReadReferenceData)
8. Passwords are hashed with bcrypt at cost 12, are 8 to 72 bytes, and failed attempts are counted per account in the database, not per address. (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount) (spec: DESIGN.md, section "Local Auth (Default)")
9. Five wrong TOTP codes lock second-factor verification for 15 minutes, counted on the user row, so a restart does not clear it. (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable)
10. A passkey is asserted after the password, never instead of it; passwordless sign-in is not built. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
11. An OIDC sign-in counts as having passed MFA, except for a role listed in `passkey_required_roles`. For that role, unless the provider asserted a passkey-grade sign-in (`amr` `fido` or `hwk`), the session is written pending (`MFAPassed` false, `PasskeyOwed` true) and the person must use or register a passkey before the session is whole. `FactorVerified` is set when the ID token's `amr` says `mfa`, `fido` or `hwk`. The callback builds a fresh session rather than editing the one the browser held. (src: backend/internal/domain/auth/oidc.go#OIDCClaims.AssertedMFA) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/domain/auth/ssofactor.go#oidcPasskeyAMR) (test: backend/internal/server/handler_oidc_fresh_session_test.go#TestOIDCCallback_DoesNotInheritTheBrowsersPreviousSessionFlags) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
12. An OIDC sign-in uses only a provider-verified email, and adopts an existing local account by that address only when it is active, not a service account, not an administrator, not federated through SAML and not bound to another OIDC subject. (src: backend/internal/domain/user/service.go#canAdoptByEmail) (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere) (spec: DESIGN.md, section "Credential Scopes")
13. SAML sign-in starts only at the service provider, accepts no return address, and spends each hand-over once; a replayed assertion is refused and a ledger fault fails closed. (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS) (test: backend/internal/server/handler_saml_e2e_test.go#TestSAMLACS_RefusesAReplayedAssertion) (test: backend/internal/server/handler_saml_e2e_test.go#TestSAMLACS_FailsClosedWhenTheLedgerFails) (test: backend/internal/server/handler_saml_login_test.go#TestSAMLLogin_IgnoresReturnToParameters)
14. With `saml_enabled` on, only administrators may sign in with a password or through OIDC; that is the administrator's failsafe when SAML is down. (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
15. An API key is the prefix `GHD_` and 32 random bytes written as 64 hex characters; the server stores only the SHA-256 of the whole `GHD_…` string and looks a presented key up by that hash. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/middleware/auth.go#APIKeyAuth)
16. An API key authenticates nobody when it is expired, when its owner is disabled or deleted, or when its owner's role may hold no scope (a requester). (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/server/handler_disabled_credentials_test.go#TestDisabledUser_APIKeyStopsWorking) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough)
17. An OAuth client's secret is compared as a SHA-256 digest in constant time; the token it gets is an HS256 JWT valid one hour that names the client and its secret version. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/domain/auth/oauth.go#Claims) (spec: DESIGN.md, section "Authentication Methods")
18. A client JWT is accepted only while its client still exists, its service user is active and is a service account, and the token's secret version matches the client's current secret (a token with no version is accepted until it expires). (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
19. A connection token is accepted only on the MCP chain, only while connections are switched on, only when its stored audience is exactly the server's `/mcp` resource and the owner's role is valid; every other case is the same `401`, and a store fault is a `500`. (src: backend/internal/middleware/connection.go#ConnectionAuth) (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_EveryRefusalIsTheSame401)
20. A connection may be granted only `tickets:read` and `tickets:write`, only PKCE `S256` is accepted, and the access token lives 1 hour, the refresh token 30 days idle (rotated on use), the connection 90 days. (src: backend/internal/domain/connection/rules.go#Grantable) (src: backend/internal/domain/connection/rules.go#VerifyPKCE) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PlainPKCERefused) (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)")
21. A guest link is sent in its own scheme, `Guest`, never `Bearer`; every failure (unknown, expired, rotated away, closed ticket on a write) is one byte-identical `404`. (src: backend/internal/middleware/guestauth.go#GuestAuth) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface)
22. A guest link lives at most 30 days and is rotated whenever the guest is mailed about a change, with no grace period. Closing a ticket stops rotation but does not revoke the link: on a Closed ticket the last link sent still reads the archive until it expires (the guest routes' own comment cites #349). (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/internal/server/routes.go#Server.guestRouter) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
23. A password reset link is 256 random bits made at send time, stored as SHA-256, single use, valid 30 minutes, and on use ends every session and every MCP connection of the account; it never returns a session. (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (spec: DESIGN.md, section "Forgot password (#451)")
24. Every machine credential is refused on the routes that change how an account authenticates (password, MFA enrolment, passkeys, its owner's API keys) and on the second-factor verification routes, with `403 session_required`. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount) (spec: DESIGN.md, section "Credential Scopes")
25. Actions that create or replace a way to act as someone, add, replace or remove a way to sign in, decide who may authenticate, or open a standing channel that outlives the session need a proof of identity no older than 15 minutes; a machine credential never has one. Actions that only remove someone else's access are not in that class by DESIGN's rule; the administrator's deletes of a person's connections ask anyway, as DESIGN's list of always-ask routes names them, and the administrator's passkey delete asks as a removal of a way to sign in (see [[fresh-proof-reauth#Security notes]]). (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
26. First-run setup answers `409 already_configured` once any user row exists, deleted ones included; when `SETUP_TOKEN` is set the token is compared as SHA-256 digests in constant time, after the `409` check. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/server/handler_setup.go#setupTokenMatches) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409) (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
27. A session is restricted (`CleanupOnly`) when it passed MFA, the account holds a second factor, it is not an SSO sign-in, and it either proved no factor (`FactorVerified` false) or proved one the account no longer holds. The session records the factor it proved in `ProvedWith`: `password`, `sso`, `totp:<fingerprint>` (the first 16 hex characters of the SHA-256 of the plaintext TOTP secret, kept in `users.mfa_fp`), `passkey:<credential row id>`, or `none`; an empty value (a session written before the field existed) with `FactorVerified` true is trusted. The instance's MFA setting plays no part. `CleanupOnlyGate` answers every request from a restricted session `403 mfa_cleanup_required`, except the routes in `cleanupOnlyAllow`: `GET /health`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/*`, `GET /api/v1/setup/status`, `GET /api/v1/me`, `POST /api/v1/me/sessions/end-unverified`, `POST /api/v1/auth/local/logout`, `POST /api/v1/auth/local/mfa/verify`, `POST /api/v1/auth/local/passkey/start` and `/finish`, and the ten guest routes (the seven, and the three copy routes). Verifying with a factor the account holds now lifts the restriction, except in a passkey-required role: there a code is refused `403 passkey_required` when the account holds a passkey, and when it holds none a right code leaves the session half-signed-in, owing a first passkey (see [[accepted-risks]] AR-31). A machine credential is never restricted. (src: backend/internal/domain/auth/session.go#Restricted) (src: backend/internal/domain/auth/session.go#ProofLost) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (test: backend/internal/domain/auth/restricted_test.go#TestRestricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyAllow_IsPinned) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
28. A local password sign-in or a signup verification asks an account that holds a second factor for it whatever `mfa_enabled` says. Outside a passkey-required role it asks for TOTP first when the account has both, else a passkey (refused as stranded while passkeys cannot be used on this server); in a passkey-required role it asks for the passkey when the account holds one, and otherwise (TOTP only) for the TOTP code and then a first passkey. `mfa_enabled` with `mfa_enforced_roles` only decides which roles must enrol a first factor, and `passkey_required_roles` applies only while `mfa_enabled` is on. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_PasskeyOnlyHolderIsStrandedWhateverTheSetting) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
29. A change to the owner's own factors decides, in its transaction and under the account's row lock, which of the account's other sessions end: a first factor (TOTP or passkey), a TOTP replacement, or an own passkey removal deletes every other session that is not SSO and does not prove a factor the account holds after the change; a later added factor ends none. A session whose stored payload does not decode is left alone by these changes; [[credential-lifecycle]] rule 21 (`end-unverified`) is what ends it. On a TOTP replacement or a passkey removal the owner's "Sign out my other sessions" box instead deletes every other session and moves the security epoch. A session that ends while its request is in flight cannot be revived: a re-mint replaces the request's own row in one transaction and answers `401 session_ended` when that row is gone. See [[credential-lifecycle]] rules 20 and 21 and [[sessions-and-jwt]]. (src: backend/internal/database/userstore/factor_change.go#endOnFactorChange) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (src: backend/internal/server/handler_auth.go#Server.mintSession) (test: backend/internal/database/userstore/factor_change_test.go#TestOwnFactorWrite_LeavesNoOtherSessionRestricted) (test: backend/internal/database/sessionstore/rotate_test.go#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow)

30. A fault reading a credential answers `500 internal_error` and is logged at ERROR; it is never treated as no credential. A session read that fails (`SessionAuth`), an API key lookup that fails (`APIKeyAuth`) and an OAuth client lookup that fails (`BearerAuth`) each refuse the request. A key that is not found is anonymous. The one exception is `POST /api/v1/auth/local/logout`: it reaches its handler so the cookie can be expired, and there a read fault answers `500` and expires the cookie, and a delete fault answers `500` and clears it. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/auth.go#LogoutPath) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_ADeleteFaultIs500AndClearsTheCookie)

31. A guest token lookup that fails (`GuestAuth`) answers `500 internal_error` and is logged at ERROR, not treated as an anonymous guest. (src: backend/internal/middleware/guestauth.go#GuestAuth)

> [!question] No test pins this.

## Edge cases

1. A browser extension sends an API key while its user is signed in: the request acts as the key, with the key's scopes, not as the session. (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_KeyHeaderWins)
2. A key whose owner was disabled and then re-enabled: the key is gone and stays gone. (test: backend/internal/server/handler_disabled_credentials_test.go#TestReEnabledUser_APIKeyStaysGone)
3. A deleted OAuth client's token is presented inside its hour: refused, because the client is read on every request. (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
4. A connection token is sent to any `/api/v1` route: `401`, as if no credential were sent. (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute)
5. A guest link is sent as `Bearer` or to a staff route: it authenticates nobody. (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface)
6. An API key tries to verify a TOTP code: `403 session_required`, so a leaked key cannot spend the owner's MFA budget and lock them out. (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget)
7. Two first-run setup requests at once: one administrator is made. (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin)

## Flows

```mermaid
flowchart LR
    Q[Request] --> CA[ClientAddress] --> HD[Security headers] --> OG{Origin guard}
    OG -->|refused| X403[403 origin_not_allowed]
    OG --> SA{ApiKey or Bearer header?}
    SA -->|no| SE[SessionAuth: cookie, row, epoch]
    SA -->|yes| AK[APIKeyAuth: SHA-256 lookup]
    SE --> AK
    AK --> BA[BearerAuth: JWT, client, service user]
    BA --> CN[ConnectionAuth: ghd_at_, MCP chain only]
    CN --> CG{CleanupOnlyGate}
    CG -->|restricted, route not allowed| X403C[403 mfa_cleanup_required]
    CG --> AL[ActorLimit and Provenance]
    AL --> RG[Route group: RequireRole, RequireMFA, RequireResource]
    RG --> BV[BuildViewer] --> H[Handler and domain]
```

The authenticators every request meets and their order. On `/api/` `ConnectionAuth` is absent;
on the MCP routes the `mcp_enabled` switch sits after the origin guard and before the
authenticators, and `mcpChallenge` sits between `ConnectionAuth` and the cleanup gate. The diagram shows the security-relevant layers only: request id, panic guard, request log and the reputation stamp are left out. Drawn from the two chain builders. The layers after the authenticators are drawn in the `/api/` order. On the MCP routes `RequireRole` and `RequireMFA` run before `ActorLimit` and `Provenance`, and there is no `RequireResource`; see [[request-lifecycle]] rule 23. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP)

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Server
    participant DB as Postgres
    B->>S: POST /auth/local/login (email, password)
    S->>DB: throttle per account, bcrypt compare
    S->>DB: insert session row (MFAPassed false, PendingUntil now+5 min)
    S-->>B: Set-Cookie ghd_session, mfa_needed
    B->>S: POST /auth/local/mfa/verify (code)
    S->>DB: claim MFA attempt, verify TOTP
    S->>DB: one transaction: lock account FOR KEY SHARE, delete old row, insert new id (MFAPassed true, ProvedWith totp:fp, ProvedAt now)
    S-->>B: Set-Cookie ghd_session (new id)
```

Password then TOTP sign-in. The session id rotates when privilege changes; if the old row is already gone the rotation writes nothing and the answer is `401 session_ended`. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (spec: DESIGN.md, section "Authentication Methods")

## Interfaces

### REST

| Method | Path | Operation (openapi) | Who may call |
|---|---|---|---|
| POST | `/api/v1/auth/local/login` | see [[local-auth-and-passwords]] | anyone (public, throttled) |
| POST | `/api/v1/auth/local/logout` | see [[sessions-and-jwt]] | anyone |
| POST | `/api/v1/auth/local/mfa/verify` | see [[mfa-totp]] | the pending session; machine refused |
| POST | `/api/v1/auth/local/passkey/start`, `/finish` | see [[passkeys]] | the pending session; machine refused |
| GET | `/api/v1/auth/providers` | see [[local-auth-and-passwords]] | anyone |
| GET | `/api/v1/auth/oidc/login`, `/callback` | see [[oidc]] | anyone |
| GET, POST, GET | `/api/v1/auth/saml/login`, `/acs`, `/complete`; GET `/metadata` | see [[saml]] | anyone; `/acs` is the origin-guard exemption |
| GET, POST | `/api/v1/auth/signup/status`, `/signup`, `/verify-email` | see [[self-service-signup]] | anyone, while signup is on |
| POST | `/api/v1/auth/forgot-password`, `/reset-password` | see [[local-auth-and-passwords]] | anyone, while email is configured |
| POST | `/api/v1/auth/oauth/token` | see [[oauth-clients-and-service-users]] | an OAuth client |
| GET, POST | `/api/v1/setup/status`, `/api/v1/setup` | see [[setup-and-first-run]] | anyone until the first user exists |
| POST | `/api/v1/me/reauth` | see [[fresh-proof-reauth]] | a session only |
| POST | `/api/v1/me/sessions/revoke` | see [[sessions-and-jwt]] | a session only |
| POST | `/api/v1/me/sessions/end-unverified` | see [[credential-lifecycle]] rule 21 | a session only, a restricted one included |
| GET, POST | `/.well-known/*`, `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke` | see [[oauth-and-well-known]] | anyone (read no cookie) |
| POST | `/api/v1/connect/request`, `/approve`, `/deny` | see [[mcp-connections]] | the browser holding the binding cookie; approve also needs a role, a full session (`RequireMFA`, `RequirePasswordCurrent`), no machine credential and a fresh proof |

Operation ids and capability cells are listed in each chapter; [[route-map]] is the index.

### MCP tools

MCP adds no way to authenticate except the connection token. Every MCP route accepts a
session, an API key, an OAuth client token and a connection token. See [[mcp-server]].

### UI

The sign-in page (`frontend/src/pages/LoginPage.tsx`), the MFA and passkey steps, the
re-authentication dialog, the cleanup screen a restricted session is sent to
(`frontend/src/pages/MFACleanupPage.tsx`) and the consent page (`/connect`) are in [[fe-pages]].

## Configuration

Settings: `mfa_enabled` (labelled "Require a second step": it only requires a factor of the enforced roles; a holder is asked regardless, rule 28), `mfa_enforced_roles`, `passkey_required_roles`, `saml_enabled` and the
`saml_*` keys, `oidc_enabled` and the `oidc_*` keys, `self_signup_enabled`,
`allowed_email_domains`, `open_registration_enabled`, `password_rehash_grace_days`,
`staff_can_create_api_keys`, `api_key_max_lifetime_years` (default 2 years), the MCP
connection switches, `guest_submission_enabled`. See [[settings-keys]].

The settings that decide a sign-in (`saml_enabled`, `mfa_enabled`, `mfa_enforced_roles`, `passkey_required_roles` and
`allowed_email_domains`) are read at the point of decision: a password sign-in, an SSO sign-in, signup
verification, the TOTP cleanup step, removing your own passkey and `POST /me/reauth`. A read that fails
(a store error) refuses the decision: the local sign-in and the SSO callbacks answer `500 internal_error`
(the OIDC callback redirects to `/login?error=internal_error`), and the read happens before any session is
written. The error names the setting (`reading <key>: …`), and the handler logs it at ERROR (`handleError`; the OIDC callback's `failInternal`). Copy conversion on proof is the exception: a list that cannot be read converts no copy, the copy
stays email-only, the proof itself still succeeds, and the failure is logged. A missing row reads as the
setting's default. A stored value that does not parse reads as it always has: a switch reads off
(`readFlag`) and a list reads empty (`readList`), which for `allowed_email_domains` means no
domain restriction. (src: backend/internal/domain/admin/service.go#Service.readFlag) (src: backend/internal/domain/admin/service.go#Service.readList) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (spec: DESIGN.md, section "Other protections")

The readers that only display a setting (providers, signup status, the security warnings) are unchanged.

Environment: `BASE_URL` (origin, cookie `Secure`, every link), `SESSION_SECRET`, `JWT_SECRET`
(if unset or shorter than 32 bytes, a generated key in `instance_secrets` is used),
`SETUP_TOKEN`, `AUTH_RATE_LIMIT_PER_MINUTE`, `TRUSTED_PROXIES`, `SMTP_HOST` and `SMTP_FROM`
(reset and signup need mail). See [[env-vars]]. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)

## Events and audit

A counted failure, a wrong password, logs an `INFO` line, "local sign-in failed", with the client address, the account's id when the address has an account, and the reason: `invalid_credentials`, or `locked` when the sign-in budget refuses. A store fault while reading the account logs at ERROR, "reading the account for a sign-in failed", with the SQLSTATE only; it is not counted and answers `500 internal_error`. A `403 password_reset_required` or `403 passkey_unavailable` answer is not counted and writes no "local sign-in failed" line. When the attempt reaches the budget for a known account, the server also writes a `login_throttled` audit entry on that account, in a goroutine off the response path, with the keys `count` and `window_seconds` (`Server.countFailedSignIn`, `Server.writeAuditInBackground`). A SAML-only account also logs an `INFO` line, "password sign-in refused: the account must use SAML" (`handleLocalLogin`). A failed attempt on an address with no account writes no audit entry. (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/handler_auth.go#Server.writeAuditInBackground) Credential creation and revocation, factor resets,
password resets, unlocks and connection revocations write audit entries with the door and the
credential recorded by the store. See [[audit]] and [[credential-lifecycle]].

## Security notes

- Revocation is immediate because every credential is checked against a stored row on every
  request: sessions ([[adr-0006-sessions-are-server-rows]]), API keys, OAuth clients and
  connection tokens. The epoch closes the race where a session is written while a recovery
  waits ([[adr-0007-security-epoch]]). The first factor moves no epoch: it deletes the
  sessions it ends by id, and a request already in flight is checked only by the writers
  that re-read the session under the account's lock (see [[accepted-risks]]).
- API keys, OAuth client secrets, connection tokens, guest, password reset and signup links, and SAML hand-overs are random and stored as SHA-256 only ([[adr-0008-secrets-stored-as-hashes]]). A session id is random and stored as itself in `sessions.id`; the cookie carries it signed and encrypted with keys derived from `SESSION_SECRET`.
- A credential dies with its owner's authority ([[adr-0009-credentials-follow-owner]]).
- Making a credential needs fresh proof, and so does adding, replacing or removing a way to sign in ([[adr-0010-fresh-proof-for-credentials]]). Removing your own access (revoking your key, disconnecting your app, signing out everywhere, ending the restricted sessions) never asks. An administrator's deletes of a person's passkey or connections do ask; see [[fresh-proof-reauth#Security notes]].
- The generated JWT key is stored unencrypted on purpose ([[adr-0012-jwt-key-stored-unencrypted]]).
- Connection tokens work only at `/mcp` ([[adr-0021-mcp-connections-oauth-pkce]]).

## Tests that pin it

- `backend/internal/middleware/auth_test.go#TestRequireMFA_NotPassed_403`: half-signed-in sessions are held at the factor.
- `backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes`: cookie flags.
- `backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead`: the epoch.
- `backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute`: connection tokens stay on `/mcp`.
- `backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused`: a restricted session reaches only the allow-list.
- `backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting`: a factor holder is asked with the setting off.
- `backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical`: guest refusals do not leak.
- `backend/internal/server/handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_EveryRouteRefusesAKey`: a key cannot make itself a person.
- `backend/internal/server/handler_apikey_keys_cannot_make_keys_test.go#TestAdminCreateAPIKey_NoMachineCredentialCanCreateAnyKey`: keys cannot make keys.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with who may call; operation ids are in each chapter
- [x] C3 MCP: the connection token is the only MCP-specific credential
- [x] C4 settings and environment variables listed
- [x] C5 rules and edge cases numbered and cited
- [x] C6 audit pointed to [[audit]] and [[credential-lifecycle]]
- [x] C7 UI pages named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked (ADR-0006 to ADR-0010, ADR-0012, ADR-0021)
- [x] C10 open questions flagged
- [x] C11 credential formats, lifetimes, storage and reach stated in the table and rules
- [x] Feature-specific: authenticator order; what each credential yields and reaches

## Open questions

The administrator's deletes of a person's connections and of a person's passkey ask for a fresh proof. The disagreement between DESIGN's rule and DESIGN's list is recorded once, at [[fresh-proof-reauth#Security notes]].
