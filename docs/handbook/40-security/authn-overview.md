---
title: Authentication overview
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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
  - backend/internal/server/mcp_challenge.go
  - backend/internal/domain/auth/session.go
  - backend/internal/domain/auth/ssofactor.go
  - backend/internal/domain/auth/saml_authncontext.go
  - backend/internal/domain/auth/oidc_mfa_profile.go
  - backend/internal/domain/user/federation.go
  - backend/internal/server/handler_saml_relink.go
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/queries/sessions.sql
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
  - Who may be linked to a single sign-on identity
migrations: ["000020", "000022", "000029", "000041", "000049", "000072", "000073", "000076", "000078", "000089"]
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

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor.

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
| `users` | `password_hash`, `mfa_*` (with `mfa_fp`, the TOTP fingerprint), `saml_subject`, `oidc_subject`, `session_epoch`, `service_account` | [[data-identity-and-sessions]] |
| `webauthn_credentials` | registered passkeys | [[data-identity-and-sessions]] |
| `pending_registrations` | signup links (hash only) | [[data-identity-and-sessions]] |
| `password_reset_tokens` | reset links (hash only) | [[data-identity-and-sessions]] |
| `spent_saml_handovers` | SAML hand-overs already used | [[data-identity-and-sessions]] |
| `api_keys` | keys (SHA-256 only), scopes, expiry, owner | [[data-credentials]] |
| `oauth_clients` | client id, secret hash, scopes, service user | [[data-credentials]] |
| `oauth_public_clients`, `oauth_authorization_requests`, `oauth_grants`, `oauth_tokens` | MCP connection registration, consent, grants, tokens | [[data-mcp-connections]] |
| `guest_access_tokens` | guest links (hash only) | [[data-instance-and-misc]] |
| `instance_secrets` | the generated JWT signing key | [[data-instance-and-misc]] |
| `rate_limit_counters` | the sign-in, signup, reset, guest, copy, OAuth and per-caller budgets (the MFA attempt count is on the `users` row, rule 9) | [[data-instance-and-misc]] |

## Every way in

| # | Way in | Entry point | Presents | Yields | Reaches |
|---|---|---|---|---|---|
| 1 | Local password | `POST /api/v1/auth/local/login` | email, password | session; `MFAPassed` false if a factor is owed (always when the account holds one; see rule 28) | everything the role allows, once fully signed in |
| 2 | TOTP | `POST /api/v1/auth/local/mfa/verify` on the pending session | 6-digit code | the session re-minted under a new id, `MFAPassed` true | as 1 |
| 3 | Passkey (second factor) | `POST /api/v1/auth/local/passkey/start` and `/finish` on the pending session | WebAuthn assertion | the session re-minted under a new id, `MFAPassed` true | as 1 |
| 4 | OIDC | `GET /api/v1/auth/oidc/login`, then `GET /api/v1/auth/oidc/callback` | provider's ID token (code flow, PKCE S256, state, nonce; an `iss` parameter that names another issuer refuses the response) | a fresh session | as 1 |
| 5 | SAML | `GET /api/v1/auth/saml/login`, `POST /api/v1/auth/saml/acs`, `GET /api/v1/auth/saml/complete` | signed assertion, then a one-use hand-over | a session | as 1 |
| 6 | Self-service signup | `POST /api/v1/auth/signup`, then `GET` (look up the link) and `POST /api/v1/auth/verify-email` | mailed link (24 hours, hashed) | a new `user`-role account and its session | a requester's reach |
| 7 | First-run setup | `POST /api/v1/setup` | email, name, password, optional `SETUP_TOKEN` | the first administrator | `409` once any user row exists |
| 8 | API key | any `/api/v1` route and the MCP routes | `Authorization: ApiKey <token>` | machine actor at the owner's role, with the key's scopes | REST and MCP, never session-only routes |
| 9 | OAuth client credentials | `POST /api/v1/auth/oauth/token` | client id and secret | a 1-hour HS256 JWT; then `Authorization: Bearer <jwt>` | REST and MCP as the client's service user |
| 10 | MCP connection | `/oauth/authorize`, consent at `/connect`, `POST /oauth/token` | PKCE S256 code, then `ghd_at_` access and `ghd_rt_` refresh tokens | machine actor at the approving person's current role, scopes `tickets:read` and optionally `tickets:write` | `/mcp` only; every `/api/v1` route answers as it would with no credential (`401` wherever one is needed) |
| 11 | Guest link (the guest's own, or a copy recipient's own link) | the seven token routes: `GET /api/v1/guest/ticket`, `GET /guest/ccs`, `POST /guest/follow-up`, `DELETE /guest/ccs/{ccId}`, `POST /guest/replies`, `POST /guest/attachments`, `POST /guest/ccs` | `Authorization: Guest <token>` | guest viewer bound to one ticket (and, for a copy's link, to its copy row) | that ticket's token routes only. The guest's own link needs `guest_submission_enabled` on (`guestLinkMayReach`); a copy's link is decided by the copy switches and the guest position. See [[guest-access]] and [[copy-recipients]] |
| 12 | Password reset link | `POST /api/v1/auth/reset-password` | mailed link (30 minutes, hashed) | a new password and `204`; **never a session** | nothing until the person signs in |
| 13 | Re-authentication | `POST /api/v1/me/reauth` (password only); `POST /api/v1/auth/local/mfa/verify` (TOTP) and `/api/v1/auth/local/passkey/start` and `/finish` (passkey) on the signed-in session; `?reauth=1` on `/api/v1/auth/saml/login` and `/api/v1/auth/oidc/login` (a fresh SSO sign-in) | the password, a TOTP code, a passkey or a fresh SSO sign-in | the session re-minted under a new id, with a new `ProvedAt` | the step-up routes for 15 minutes |
| 14 | Server console | `server unlock <email>`, `server reset-factors <email>` | shell access to the host | a temporary password, or cleared factors | the operator's own act, audited with door `cli` |

(spec: DESIGN.md, section "Authentication Methods") (spec: DESIGN.md, section "Authentication")

## Rules

1. Every `/api/` request passes through, in order: client address, request id, panic guard, request log, security headers, the origin guard, the reputation deadline stamp, then the authenticators `SessionAuth`, `APIKeyAuth`, `BearerAuth`, then the cleanup gate `CleanupOnlyGate`, then `ActorLimit` and `Provenance`. Each authenticator runs only when no earlier one set an actor. (src: backend/internal/server/server.go#Server.buildRouter)
2. The MCP routes use the same authenticators plus one more, `ConnectionAuth`, which runs after them and is installed on the MCP chain and nowhere else. Then `mcpChallenge`, while MCP connections are on and `BASE_URL` yields an issuer, adds the `WWW-Authenticate` challenge to the `401` a caller with no actor receives; then the same `CleanupOnlyGate` as on `/api/`, then `RequireRole`. (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute)
3. A request whose `Authorization` header starts `ApiKey ` or `Bearer ` is never authenticated by the session cookie, even a valid one; if the explicit credential does not verify, the request is anonymous; a lookup that fails is not that outcome (rule 30). Other schemes, such as a proxy's `Basic`, leave the session alone. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession) (spec: DESIGN.md, section "Authentication Methods")
4. A session is a row in `sessions`, whose primary key `sessions.id` is the session id, stored as is. The cookie `ghd_session` carries that id, signed and encrypted with keys derived from `SESSION_SECRET`; it is `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when `BASE_URL` is `https`, and lives 7 days with no idle timeout. (src: backend/internal/domain/auth/session.go#SessionName) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes) (spec: DESIGN.md, section "Authentication Methods")
5. The session read joins the owner, so a session whose owner is disabled, deleted or a service account does not load, and one minted under an older security epoch does not load either. The same read returns the account's factors (whether TOTP is on, the 16-hex-character fingerprint `users.mfa_fp` while TOTP is on and an empty one otherwise, the passkey ids), and the store sets `CleanupOnly` from them on every load (rule 27); a value stored in the payload is never trusted. The store also takes the role and the epoch from the row, not from the payload. A cookie that is missing, does not decode or was signed with another key, an id with no live row, and a payload that does not decode all load as a fresh session with no user: no actor, not a fault. (src: backend/queries/sessions.sql:1) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_StoredCleanupOnlyIsOverwritten) (test: backend/internal/server/handler_revocation_test.go#TestDisabledUser_SessionWrittenBeforeDisable_DoesNotAuthenticate) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead) (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
6. A session that belongs to nobody yet (OIDC state, a passkey challenge) is written with a 10-minute lifetime (`PreLoginWindow`), set as the cookie's `MaxAge` and so the row's expiry. `PendingExpired` is false for such a session, so `SessionAuth` does not delete it; the row simply stops loading when it expires. A half-signed-in session with a user has a `PendingUntil` deadline: 5 minutes when a code from an existing factor is owed and 15 minutes for first-time enrolment; the cookie's `MaxAge` is set to the same deadline. Past that deadline `SessionAuth` deletes the row and expires the cookie, and the request goes on with no actor; a failed delete is logged at WARN ("session auth: deleting expired pending session") and the request still goes on with no actor. A pending session with no deadline at all counts as expired. A session that holds no user at all (what `GET /oidc/login` leaves, and a passkey sign-in's challenge) is not a sign-in: `SessionAuth` passes the request on with no actor, so the route's own `401` answers, and not a `403 insufficient permissions` for an actor with no role. (test: backend/internal/middleware/auth_test.go#TestSessionAuth_ASessionWithoutAUserIsNoActor) (src: backend/internal/domain/auth/session.go#PendingDeadline) (src: backend/internal/domain/auth/session.go#PreLoginWindow) (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/server/handler_auth.go#Server.mintSession) (spec: DESIGN.md, section "Local Auth (Default)")
7. A half-signed-in session is held at the step it still owes. `RequireMFA` answers it `403 mfa_required`, and it sits on the ticket, admin, groups and connect-approve routes, on the `/me` routes not named below, and on the reference reads (`/tags`, `/statuses`, `/dashboard`, `/reports/kpi`, `/staff`, `/users/lookup`); the catalogue applies it to any caller with an actor. Outside `RequireMFA`, so that a person compelled to enrol can finish, are the second-step routes (`/auth/local/mfa/verify`, `/auth/local/passkey/start` and `/finish`), the enrolment routes (`POST /me/mfa/enroll` and `/confirm`, `GET /me/passkeys`, the passkey register and delete routes) and `PATCH /me/password` (`RequireMFAOrPasswordChange`). A session that still owes a password change (the account holds a password someone else chose: the console unlock handed one out, or an administrator reset it) is answered `403 password_change_required` by `RequireMFA` and by `RequirePasswordCurrent` on the enrolment routes, so the password change is what it may do. (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#RequirePasswordCurrent) (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/server.go#Server.requireSignedInOrGuestsEnabled) (test: backend/internal/server/handler_auth_hardening_test.go#TestHalfAuthenticatedSession_CannotReadReferenceData)
8. Passwords are hashed with bcrypt at cost 12 and are 8 to 72 bytes. Failed sign-ins are counted in `rate_limit_counters` under a key made from the typed address, `auth:login:` and the hex SHA-256 of the trimmed, lower-cased address, never from the client address, so a forged `X-Forwarded-For` buys no fresh budget and an address with no account is counted the same way. The budget is `AUTH_RATE_LIMIT_PER_MINUTE` failures in a one-minute window (default 10; 0 turns it off; a negative value is refused at start). A sign-in for an address whose budget is spent first waits (the tarpit), then the password is checked: the right password is honoured even then, and resets the count. (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount) (spec: DESIGN.md, section "Local Auth (Default)")
9. Five wrong TOTP codes lock second-factor verification for 15 minutes, longer each further time up to an hour, counted on the user row, so a restart does not clear it. (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (test: backend/internal/server/handler_auth_hardening_test.go#TestMFALock_IsDurable)
10. A passkey is asserted after the password, never instead of it; passwordless sign-in is not built. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish) (spec: DESIGN.md, section "Passkeys (WebAuthn)")
11. An OIDC sign-in counts as having passed MFA, except for a role listed in `passkey_required_roles`. For that role, unless the provider asserted a passkey-grade sign-in (`amr` `fido` or `hwk`), the session is written pending (`MFAPassed` false, `PasskeyOwed` true) and the person must use or register a passkey before the session is whole. `FactorVerified` is set when the ID token's `amr` says `mfa`, `fido` or `hwk`, or when the profile the administrator chose in the `oidc_mfa_profile` setting recognises more: `none` (the default) adds nothing, `standard` adds the `acr` value `https://refeds.org/profile/mfa`, and `factors` adds that value and also an `amr` that names two different factor classes (knowledge `pwd`, `pin`, `kba`; possession `otp`, `swk`, `hwk`, `sc`; inherence `face`, `fpt`, `iris`, `retina`, `vbm`). A profile never makes a sign-in passkey-grade: only `fido` or `hwk` in `amr` does, and a role in `passkey_required_roles` is let in on nothing else. The profile is read at every sign-in, so a changed profile applies at the next one. `email_verified` is read loosely: the boolean `true` and the string `"true"` count, anything else is false and never an error; an `azp` claim naming another client refuses the token. The callback builds a fresh session rather than editing the one the browser held. (src: backend/internal/domain/auth/oidc.go#OIDCClaims.AssertedMFA) (src: backend/internal/domain/auth/oidc_mfa_profile.go#OIDCClaims.AssertedMFAUnder) (src: backend/internal/domain/auth/oidc.go#ErrWrongAuthorizedParty) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_FactorVerifiedFollowsTheProfile) (test: backend/internal/server/handler_oidc_mfa_profile_test.go#TestOIDCCallback_PasskeyRequired_AClassNeverMakesAPasskey) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/domain/auth/ssofactor.go#oidcPasskeyAMR) (test: backend/internal/server/handler_oidc_fresh_session_test.go#TestOIDCCallback_DoesNotInheritTheBrowsersPreviousSessionFlags) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
12. One rule, `linkRefusal`, decides for SAML and OIDC alike whether the account that holds the address a new single sign-on subject arrives with may be bound to it. An OIDC sign-in uses only a provider-verified email. The holder is found ignoring case, in any state. It is linked at its owner's first single sign-on sign-in only when it is a live, enabled person who is not an administrator and holds no SAML subject and no OIDC subject; its password, factors, role, sessions and security epoch are untouched. A disabled holder is refused `account_disabled`; an administrator, an account bound to the other provider and an account bound to another subject of this one are refused `account_link_refused`; a service account, and a deleted account this provider did not create, are `email_taken`. A deleted account this provider created is recreated as a new person (`recreatesAfterDelete`). The write asks every rule again, in one guarded statement per provider, and a row that changed in between decides the sign-in again, up to three passes. A SAML sign-in under a new NameID for a live, enabled account SAML created is a relink, not a link, and `linkRefusal` is not asked: the account's subject is replaced with the new NameID by address, on the identity provider's word, for any non-administrator and for an administrator who has no password. Only an administrator who has a password waits (`relinkNeedsLocalProof`): nothing is written until that administrator signs in locally and confirms with that password (`POST /api/v1/auth/saml/relink`, see rule 13). An administrator clears a binding with `DELETE /api/v1/admin/users/{id}/sso-binding` (session only, fresh proof). (src: backend/internal/domain/user/federation.go#linkRefusal) (src: backend/internal/domain/user/federation.go#recreatesAfterDelete) (src: backend/internal/domain/user/federation.go#relinkNeedsLocalProof) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_adopt_refusals_test.go#TestOIDCCallback_DoesNotAdoptAnAccountAlreadyFederatedElsewhere) (test: backend/internal/server/handler_saml_link_local_test.go#TestSAMLSignIn_LocalAccountsThatCannotBeLinkedAreRefusedByReason) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity") (spec: DESIGN.md, section "Credential Scopes")

> [!question] DESIGN "Credential Scopes" still describes OIDC adoption as applying to an account "not federated through SAML and not bound to another OIDC subject"; the code refuses an account bound to either provider at all, as DESIGN "Who may be linked to a single sign-on identity" says. This rule follows the code.
13. SAML sign-in starts only at the service provider, accepts no return address (`/saml/login` reads only `reauth=1` from its query), gives a proof of identity only for a re-authentication (decided from the request ID inside the signed assertion, never from the return address), spends each assertion once at the ACS and each hand-over cookie once at `/saml/complete`, both in the `spent_saml_handovers` ledger; a replayed assertion is refused and a ledger fault fails closed. The ACS reads at most 256 KiB, refuses a request that carries a `SAMLart` artifact before the library can resolve it, and answers a response the library refuses (one that does not verify, an IdP-initiated one, a missing tracking cookie, a replayed assertion) with a `303` to `/login?error=saml_refused`, or `saml_nameid_format` for a status error about the NameID format, with nothing from the response in either. The service provider metadata advertises one assertion consumer service, HTTP-POST, and no single logout; `POST /api/v1/auth/saml/slo` ends nothing and redirects to `/login?error=saml_logout_unsupported`. A new NameID for an administrator who has a password waits for that password: the sign-in writes nothing and signs nobody in, parks the NameID in a pre-login session for 25 minutes (`SAMLRelinkWindow`), and `POST /api/v1/auth/saml/relink` (a session only, `RequireMFA`) completes the relink once the browser has signed in locally as that same account; it answers `204`, `409 saml_relink_not_pending`, `403 saml_relink_wrong_account`, `403 saml_relink_needs_password` or `403 domain_not_allowed`. Any single sign-on sign-in drops a parked relink. Each refusal at the ACS is logged once, as `SAML sign-in refused` at WARN (an ERROR, `SAML sign-in failed`, when the server itself could not record the assertion) with the path and a short, length-capped reason, and never the response, which holds the person's address and name when the assertion is not encrypted. (src: backend/internal/server/handler_auth.go#Server.handleSAMLACS) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSLO) (src: backend/internal/domain/auth/saml.go#SPMetadata) (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (src: backend/internal/domain/auth/session.go#SAMLRelinkWindow) (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (test: backend/internal/server/handler_saml_relink_test.go#TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn) (test: backend/internal/server/handler_saml_slo_test.go#TestSAMLSLO_EndsNoSession) (test: backend/internal/server/handler_saml_artifact_test.go#TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt) (src: backend/internal/server/saml_refusal_log.go#logSAMLRefusals) (test: backend/internal/server/saml_refusal_log_test.go#TestLogSAMLRefusals) (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin) (src: backend/internal/server/saml_assertion_spender.go#samlAssertionSpender.HandleAssertion) (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete) (src: backend/internal/database/sessionstore/sessionstore.go#Store.SpendSAMLHandover) (test: backend/internal/server/handler_saml_e2e_test.go#TestSAMLACS_RefusesAReplayedAssertion) (test: backend/internal/server/handler_saml_e2e_test.go#TestSAMLACS_FailsClosedWhenTheLedgerFails) (test: backend/internal/server/handler_saml_login_test.go#TestSAMLLogin_IgnoresReturnToParameters)
14. With `saml_enabled` on, only administrators may sign in with a password or through OIDC; that is the administrator's failsafe when SAML is down. (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) (spec: DESIGN.md, section "OIDC (Optional, Off by Default)")
15. An API key is the prefix `GHD_` and 32 random bytes written as 64 hex characters; the server stores only the SHA-256 of the whole `GHD_…` string and looks a presented key up by that hash. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/middleware/auth.go#APIKeyAuth)
16. An API key authenticates nobody when it is expired, when its owner is disabled or deleted, or when its owner's role may hold no scope (a requester). (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/server/handler_disabled_credentials_test.go#TestDisabledUser_APIKeyStopsWorking) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough)
17. An OAuth client's secret is compared as a SHA-256 digest in constant time; the token it gets is an HS256 JWT valid one hour that names the client and its secret version, and verification accepts HS256 only: any other algorithm, other HMAC ones included, is refused. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/domain/auth/oauth.go#Claims) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (src: backend/internal/domain/auth/oauth.go#accessTokenMethod) (spec: DESIGN.md, section "Authentication Methods")
18. A client JWT is accepted only while its client still exists, its service user is active and is a service account, and the token's secret version matches the client's current secret (a token with no version is accepted until it expires). (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
19. A connection token is accepted only on the MCP chain, only while connections are switched on, only when its stored audience is exactly the server's `/mcp` resource and the owner's role is valid; every other case is the same `401`, and a fault in the lookup or in reading the connections switch is a `500` (rule 30). (src: backend/internal/middleware/connection.go#ConnectionAuth) (test: backend/internal/server/mcp_connection_test.go#TestConnectionAuth_EveryRefusalIsTheSame401) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AStoreFaultIs500) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AFaultReadingTheSwitchIs500)
20. A connection may be granted only `tickets:read` and `tickets:write`, only PKCE `S256` is accepted, and the access token lives 1 hour, the refresh token 30 days idle (rotated on use), the connection 90 days. (src: backend/internal/domain/connection/rules.go#Grantable) (src: backend/internal/domain/connection/rules.go#VerifyPKCE) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PlainPKCERefused) (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0)")
21. A guest link is sent in its own scheme, `Guest`, never `Bearer`; every refusal (no `Guest ` header, an empty token, unknown, expired, rotated away, revoked, a closed ticket on a write, an id that is not a ticket id) is one byte-identical `404 not_found`. A fault looking the token up is not a refusal (rule 30). (src: backend/internal/middleware/guestauth.go#GuestAuth) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_EveryRefusalIsIdentical) (test: backend/internal/server/handler_guest_test.go#TestGuest_TokenIsRejectedByEveryOtherSurface)
22. A guest link lives at most 30 days and is rotated whenever the guest is mailed about a change, with no grace period. Closing a ticket stops rotation but does not revoke the link: on a Closed ticket the last link sent still reads the archive until it expires (the guest routes' own comment cites #349). (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/internal/server/routes.go#Server.guestRouter) (spec: DESIGN.md, section "Guest Submission (Optional, Off by Default)")
23. A password reset link is 256 random bits made at send time, stored as SHA-256, single use, valid 30 minutes, and on use ends every session and every MCP connection of the account; it never returns a session. (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (spec: DESIGN.md, section "Forgot password (#451)")
24. An API key and an OAuth client token are refused on the routes that change how an account authenticates (password, MFA enrolment, passkeys, its owner's API keys) and on the second-factor verification routes, with `403 session_required`; a connection token is accepted on no `/api` route and gets the answer a request with no credential gets (`401` on these routes; rule 19 and edge case 4). (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount) (test: backend/internal/server/mcp_connection_test.go#TestConnectionToken_RefusedOnEveryAPIRoute) (spec: DESIGN.md, section "Credential Scopes")
25. Actions that create or replace a way to act as someone, add, replace or remove a way to sign in, decide who may authenticate, or open a standing channel that outlives the session need a proof of identity no older than 15 minutes; a machine credential never has one. Actions that only end access are not in that class, the administrator's deletes of connections among them; the administrator's passkey delete asks as a removal of a way to sign in (see [[adr-0010-fresh-proof-for-credentials]]). (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (test: backend/internal/server/stepup_reauth_test.go#TestReauth_Password_MachineCredentialIsSessionRequired) (spec: DESIGN.md, section "Fresh proof for actions that make credentials (C-02)")
26. First-run setup answers `409 already_configured` once any user row exists, deleted ones included; when `SETUP_TOKEN` is set the token is compared as SHA-256 digests in constant time, after the `409` check. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/server/handler_setup.go#setupTokenMatches) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409) (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
27. A session is restricted (`CleanupOnly`) when it passed MFA, the account holds a second factor, it is not an SSO sign-in, and it either proved no factor (`FactorVerified` false) or proved one the account no longer holds. The session records the factor it proved in `ProvedWith`: `password`, `sso`, `totp:<fingerprint>` (the first 16 hex characters of the SHA-256 of the plaintext TOTP secret, kept in `users.mfa_fp`; the stored `users.mfa_secret` is sealed, and the store writes the fingerprint from the plaintext in the same statement; see the open question on the `TOTPFingerprint` comment), `passkey:<credential row id>`, or `none`; an empty value (a session written before the field existed) with `FactorVerified` true is trusted. The instance's MFA setting plays no part. `CleanupOnlyGate` answers every request from a restricted session `403 mfa_cleanup_required` ("This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it."), except the routes in `cleanupOnlyAllow`: `GET /health`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/*`, `GET /api/v1/setup/status`, `GET /api/v1/me`, `POST /api/v1/me/sessions/end-unverified`, `POST /api/v1/auth/local/logout`, `POST /api/v1/auth/local/mfa/verify`, `POST /api/v1/auth/local/passkey/start` and `/finish` (11 routes), and the ten guest routes, which never read the session: `POST /api/v1/guest/tickets`, `GET /api/v1/guest/fields`, `POST /api/v1/guest/resend`, `GET /api/v1/guest/ticket`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, and the three copy routes `GET /api/v1/guest/ccs`, `POST /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/*` ([[copy-recipients]]). The gate matches the method and the path exactly (the escaped path when the request has one); an entry ending `/*` matches by prefix. Enrolment, passkey registration and the owner's connected apps are not on the list. Verifying with a factor the account holds now lifts the restriction, except in a passkey-required role: there a code is refused `403 passkey_required` when the account holds a passkey, and when it holds none a right code leaves the session half-signed-in, owing a first passkey (see [[accepted-risks]] AR-31). A machine credential is never restricted. (src: backend/internal/domain/auth/session.go#Restricted) (src: backend/internal/domain/auth/session.go#ProofLost) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (test: backend/internal/domain/auth/restricted_test.go#TestRestricted) (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (test: backend/internal/database/userstore/userstore_atrest_test.go#TestUserStore_MFASecretSealedAndFingerprintOverPlaintext) (test: backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyAllow_IsPinned) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
28. A local password sign-in or a signup verification asks an account that holds a second factor for it whatever `mfa_enabled` says. Outside a passkey-required role it asks for TOTP first when the account has both, else a passkey (refused as stranded, `403 passkey_unavailable`, while passkeys cannot be used on this server); in a passkey-required role it asks for the passkey when the account holds one, and otherwise (TOTP only) for the TOTP code and then a first passkey. `mfa_enabled` with `mfa_enforced_roles` only decides which roles must enrol a first factor, and `passkey_required_roles` applies only while `mfa_enabled` is on. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_PasskeyOnlyHolderIsStrandedWhateverTheSetting) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
29. A change to the owner's own factors decides, in its transaction and under the account's row lock, which of the account's other sessions end: a first factor (TOTP or passkey), a TOTP replacement, or an own passkey removal deletes every other session that is not SSO and does not prove a factor the account holds after the change; a later added factor ends none. A session whose stored payload does not decode is left alone by these changes; [[credential-lifecycle]] rule 21 (`end-unverified`) is what ends it. On a TOTP replacement or a passkey removal the owner's "Sign out my other sessions" box instead deletes every other session and moves the security epoch. A session that ends while its request is in flight cannot be revived: a re-mint replaces the request's own row in one transaction and answers `401 session_ended` when that row is gone. See [[credential-lifecycle]] rules 20 and 21 and [[sessions-and-jwt]]. (src: backend/internal/database/userstore/factor_change.go#endOnFactorChange) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (src: backend/internal/server/handler_auth.go#Server.mintSession) (test: backend/internal/database/userstore/factor_change_test.go#TestOwnFactorWrite_LeavesNoOtherSessionRestricted) (test: backend/internal/database/sessionstore/rotate_test.go#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow)
30. A fault looking up a credential is a fault, never "no credential": the authenticator logs it at ERROR, answers `500 internal_error` ("an internal error occurred") and does not run the handler. This holds for every authenticator: `SessionAuth` when the session row cannot be read ("reading the session failed; refusing"), `APIKeyAuth` ("looking up an API key failed; refusing"), `BearerAuth` when the OAuth client cannot be read ("looking up an OAuth client failed; refusing"), `ConnectionAuth` when the token lookup or the connections switch cannot be read, and `GuestAuth` when the guest token lookup cannot be read ("looking up a guest token failed; refusing") or the guest's catalogue levels cannot be read ("reading the guest catalogue levels failed; refusing"). A credential that is not found, or does not verify, is still the refusal it was: no actor (so `401` where one is needed), or the guest `404`. The one exception is a session read fault on exactly `POST /api/v1/auth/local/logout` (`LogoutPath`, matched on the method and the escaped path, so `GET`, a trailing slash or an encoded letter get the `500`): it reaches its handler so the cookie can be expired. The handler answers a read fault `500` and expires the cookie ("reading the session at logout failed"), and a delete fault `500` and clears the cookie ("ending a session at logout failed"); with an `ApiKey` header the middleware skips the session and the handler meets the read fault itself, with the same answer. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/auth.go#LogoutPath) (src: backend/internal/server/handler_auth.go#Server.handleLogout) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500) (test: backend/internal/server/credential_faults_test.go#TestCredentials_ASessionLookupFaultIs500) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnAPIKeyLookupFaultIs500) (test: backend/internal/server/credential_faults_test.go#TestCredentials_AnOAuthClientLookupFaultIs500) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AStoreFaultIs500) (test: backend/internal/middleware/guestauth_test.go#TestGuestAuth_AResolverFaultIs500) (test: backend/internal/middleware/guestauth_viewer_test.go#TestGuestAuth_LevelsAreReadOnlyForAGoodTokenAndAFaultIs500) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_ADeleteFaultIs500AndClearsTheCookie)
31. On the MCP routes the switches read before or during authentication fail the same way: a setting that cannot be read for `mcp_enabled` (`mcpEnabled`, before any authenticator) or for whether connections are on (`ConnectionAuth` for a connection token, `mcpChallenge` for a request with no actor) answers `500 internal_error`, never "off" and never a bare `401`. (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (test: backend/internal/server/protect_mcp_switch_test.go#TestProtectMCP_AnUnreadableSwitchIs500) (test: backend/internal/middleware/connection_test.go#TestConnectionAuth_AFaultReadingTheSwitchIs500) (test: backend/internal/server/mcp_connection_test.go#TestMCPRequest_AnUnreadableConnectionsSwitchIs500)
32. A SAML sign-in counts as having proved a factor (`FactorVerified`) in two ways: the Entra attribute `http://schemas.microsoft.com/claims/authnmethodsreferences` (also read under the short key `authnmethodsreferences`, `samlAuthnMethodsKeys`) holds `http://schemas.microsoft.com/claims/multipleauthn`, or the authentication context classes of the assertion say two factors under the profile in the `saml_mfa_profile` setting. A class counts only when every `AuthnStatement` of the assertion carries a class the profile lists and there is at least one statement: `standard` lists `MobileTwoFactorContract` and `MobileTwoFactorUnregistered` (`urn:oasis:names:tc:SAML:2.0:ac:classes:`), `https://refeds.org/profile/mfa` and the `multipleauthn` value; `entra` adds `TimeSyncToken` and `SmartcardPKI`; `entra-pki-only` adds `SmartcardPKI` alone; `none` (the default, and the reading of any other value) lists nothing. A class never makes a sign-in passkey-grade: only the attribute holding `multipleauthn` together with a `fido` or `hwk` method does, and Entra's namespaced form of the method (`http://schemas.microsoft.com/ws/2008/06/identity/authenticationmethod/fido`) is accepted as well as the bare word. The server drops every assertion attribute the provider sends under the reserved prefix `ghd:` before it writes the classes there. (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedMFA) (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedPasskey) (src: backend/internal/domain/auth/saml_authncontext.go#SAMLAuthnContextMFA) (src: backend/internal/domain/auth/saml_authncontext.go#SAMLMFAProfile) (src: backend/internal/domain/auth/saml_authncontext.go#dropReservedSAMLAttrs) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLSignIn_FactorVerifiedFollowsTheProfileAndTheClassReference) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSAMLComplete_PasskeyRequired_AClassReferenceNeverMakesAPasskey)
33. An administrator can be exempted from `allowed_email_domains` (`users.domain_exempt`, migration 000089): the list is then not asked of that administrator's SAML or OIDC sign-in, and nothing else about the sign-in changes. Only an administrator can hold the flag. `PUT /api/v1/admin/users/{id}/domain-exemption` sets or clears it (session only, fresh proof, never on one's own account). Saving a non-empty list, and clearing an exemption, are refused when no active administrator would be left able to sign in, and otherwise answer a warning naming the administrators the list excludes. (src: backend/internal/domain/user/federation.go#AdmitsDomain) (src: backend/internal/domain/user/federation.go#Service.SetDomainExemption) (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard) (test: backend/internal/domain/user/domain_exempt_test.go#TestAdmitsDomain) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
34. Which credential gets which refusal on `/api/v1`. The route's checks run in the order they are written: role first, then the second factor, then the scope, then the session-only check, then the fresh proof. The first check that fails answers. A request with no credential, or with one that does not verify, gets `401 unauthorized` on every route that needs a credential. A key acts at its owner's role, and the role is checked before the scope: a staff member's key gets `403 forbidden` on every `/api/v1/admin` route, whatever scopes it holds. An OAuth client acts as its service user, who is staff or a requester and never an administrator, so every `/api/v1/admin` route answers an OAuth client `403 forbidden`. An administrator's key that lacks the route's scope gets `403 insufficient_scope`. On a session-only route, a key that holds the route's scope gets `403 session_required`; session-only means no API key or OAuth client is served, whatever its scopes. On a session-only route inside a scoped group, a key without that scope is refused first, with `403 insufficient_scope`. No key can be issued `users:write` or `settings:write`, so on the user-write and settings-write routes every key minted today gets `403 insufficient_scope` (an administrator's key) or `403 forbidden` (a staff member's key); only a key stored with that legacy scope gets `403 session_required`. Neither is a way in. `GET /api/v1/me` serves every API key and OAuth client (2xx) and asks no scope. On every other `/me` route, the sign-in factor routes, `POST /connect/approve`, `GET /users/lookup` and `/admin/connections`, every API key and OAuth client that passes the role check gets `403 session_required`, whatever its scopes. A machine credential never gets `403 reauth_required`: the session-only check runs first and answers `403 session_required`; only a session whose proof is too old gets `reauth_required`. A connection token is accepted on the MCP routes only; on every `/api/v1` route it gets the answer a request with no credential gets, `401 unauthorized` on a route that needs a credential and the route's own answer on a public one, even beside a valid session cookie. On MCP a missing scope or role is a tool refusal (`refused:scope`, then `refused:forbidden`), not an HTTP 403, and `session_required` is never sent. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireRole) (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)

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
    S->>DB: wait if the address's budget is spent, read saml_enabled, bcrypt compare
    S->>DB: write session row (MFAPassed false, ProvedWith password, PendingUntil now+5 min)
    S-->>B: Set-Cookie ghd_session, mfa_needed
    B->>S: POST /auth/local/mfa/verify (code)
    S->>DB: claim MFA attempt, verify TOTP
    S->>DB: one transaction: lock account FOR KEY SHARE, delete old row, insert new id (MFAPassed true, ProvedWith totp:fp, ProvedAt now)
    S-->>B: Set-Cookie ghd_session (new id)
```

Password then TOTP sign-in. A wrong password is counted (rule 8) and writes no session. The first write replaces any session the browser already held under a new id; the session id rotates again when privilege changes, and if the old row is already gone the rotation writes nothing and the answer is `401 session_ended`. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (spec: DESIGN.md, section "Authentication Methods")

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
| GET, POST, GET | `/api/v1/auth/saml/login`, `/acs`, `/complete`; GET `/metadata` | see [[saml]] | anyone; `/acs` and `/slo` are the origin-guard exemptions |
| POST | `/api/v1/auth/saml/slo` | see [[saml]] | anyone; reads nothing, ends no session, redirects to `/login?error=saml_logout_unsupported` |
| POST | `/api/v1/auth/saml/relink` | see [[saml]] | a session only; `RequireMFA`, no machine credential; completes a parked relink |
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
`saml_*` keys (among them `saml_mfa_profile`: `none`, `standard`, `entra` or `entra-pki-only`), `oidc_enabled` and the `oidc_*` keys (among them `oidc_mfa_profile`: `none`, `standard` or `factors`; both are session-only and ask for a fresh proof), `self_signup_enabled`,
`allowed_email_domains`, `open_registration_enabled`, `password_rehash_grace_days`,
`staff_can_create_api_keys`, `api_key_max_lifetime_years` (default 2 years), the MCP
switches `mcp_enabled` and `mcp_connections_enabled`, `guest_submission_enabled`, and the copy switches
`guest_cc_enabled` and `ticket_cc_enabled` ([[copy-recipients]]). See [[settings-keys]].

The settings that decide a sign-in (`saml_enabled`, `mfa_enabled`, `mfa_enforced_roles`, `passkey_required_roles` and
`allowed_email_domains`) are read at the point of decision, with readers that return an error for a read that
fails: the password sign-in (`saml_enabled` before the password check, then the role's MFA and passkey
requirements), the SSO sign-ins (`allowed_email_domains` and the role's passkey requirement; the OIDC callback
also `saml_enabled`), the signup request (`allowed_email_domains`), signup verification (the MFA and passkey
requirements of the `user` role), the TOTP cleanup step (the passkey requirement), removing your own passkey
(the MFA and passkey requirements) `POST /me/reauth` and your own `PATCH /me/password` (`saml_enabled`). A read that fails (a store error)
refuses the decision: these answer `500 internal_error`, the OIDC callback redirects to
`/login?error=internal_error` instead, and the reads come before any session is written. A failed
`saml_enabled` read before the password check is not counted as a failed sign-in. The error names the
setting (`reading <key>: …`); the handler logs it at ERROR (`handleError` logs "internal error"; the OIDC
callback's `failInternal` logs "OIDC callback failed"). Copy conversion on proof is the exception: a list that
cannot be read converts no copy, the copy stays email-only, the proof itself still succeeds, and the failure is
logged at ERROR ("copy conversion failed"); see [[copy-recipients]]. A missing row reads off or empty. A stored
value that cannot be decoded takes the strict side (`admin.InForce`): `mfa_enabled` and `saml_enabled` read
on, the MFA role lists read as every role, and an unreadable domain list refuses. A switch stored as the text `"true"` or `"false"` reads as
what it says. `server unlock` is the way back for an administrator, and replaces an unreadable passkey
list so that none needs a passkey device. An empty `allowed_email_domains` is no domain restriction on an SSO sign-in, and on the signup
request it leaves the decision to `open_registration_enabled`. (src: backend/internal/domain/admin/service.go#Service.readFlag) (src: backend/internal/domain/admin/service.go#Service.readList) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_auth.go#Server.signInSSO) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_signup.go#Server.handleSignup) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_reauth.go#Server.handleReauth) (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies) (src: backend/internal/domain/user/service.go#IsEmailDomainAllowed) (spec: DESIGN.md, section "Other protections")

Other readers read a failure as off or empty. Those only display a setting: the providers list, the
signup status, the security warnings and the methods `GET /me` offers for re-authentication
(`SAMLEnabled`). The signup status reads the domain list with
`ReadAllowedEmailDomains` and reports an unreadable one as restricted. One decides something, in the narrower direction: the signup
request reads `open_registration_enabled` with `OpenRegistrationEnabled`, so a failed read is "closed".
The own password change (`PATCH /me/password`) reads `saml_enabled` with `ReadSAMLEnabled`, before the current
password is checked, to decide whether the password it just checked counts as a fresh proof: a failed read is
`500 internal_error` and changes nothing. (src: backend/internal/domain/admin/service.go#Service.SAMLEnabled) (src: backend/internal/domain/admin/service.go#Service.OpenRegistrationEnabled) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (test: backend/internal/server/signin_policy_fault_test.go#TestChangePassword_AnUnreadableSAMLSwitchIs500AndChangesNothing)

Environment: `BASE_URL` (origin, cookie `Secure`, every link), `SESSION_SECRET`, `JWT_SECRET`
(if unset, shorter than 32 bytes, or one of the published example values, which the server discards with a
warning, a generated key in `instance_secrets` is used; see [[secrets-and-crypto]]),
`SETUP_TOKEN`, `AUTH_RATE_LIMIT_PER_MINUTE` (rule 8), `TRUSTED_PROXIES`, `SMTP_HOST` and `SMTP_FROM`
(reset and signup need mail). See [[env-vars]]. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret)

## Events and audit

A local sign-in counts four outcomes as failures: an address with no account (a NUL in the address included),
a disabled account, a wrong password, and the right password of an account that must use SAML. Each is
answered `401 invalid_credentials` ("invalid email or password") and logs one `INFO` line, "local sign-in
failed", with `client_addr`, `user_id` when the address matched an account, and `reason=invalid_credentials`;
once the budget is spent the answer is `429 rate_limited` with `Retry-After`, and the line says
`reason=locked`. The line never carries the typed address, the password or any hash of the address. The
SAML-only case also logs an `INFO` line, "password sign-in refused: the account must use SAML", with the
account's id. The failure that brings the count exactly to the limit, for an address with an account,
writes one `login_throttled` audit entry on that account (entity `user`, no actor), with the keys `count` and
`window_seconds`, in a goroutine off the response path; an address with no account is never audited. A
failure to write that entry is logged at ERROR ("writing audit entry failed").
(src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/handler_auth.go#signInFailureIsFault) (src: backend/internal/server/handler_auth.go#Server.writeAuditInBackground) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_LogsOneLineWithoutSecrets) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_RefusedOverBudgetIsLoggedAsLocked) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_SAMLOnlyRightPasswordIsLoggedAsAWrongOne) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_LogCarriesNoValueDerivedFromTheTypedAddress) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_NonexistentAddressIsNeverAudited) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_ANULInTheAddressIsANoAndIsCounted)

The outcomes that are not counted write no "local sign-in failed" line and no audit entry:
- a store fault reading the account: logged at ERROR, "reading the account for a sign-in failed", with
  `sqlstate` only (the store's error text names the address, so it is not logged), and answered
  `500 internal_error` (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_StoreFaultIsLoggedByStateOnly) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_AnAccountReadFaultIs500AndIsNotCounted);
- a failed `saml_enabled` read before the check, a fault counting the failure, or a failed read of the
  role's requirements or of the account's passkey count after a right password: `500 internal_error` through `handleError`, which logs
  "internal error" at ERROR;
- `403 password_reset_required` (the right password, on a hash made below the current bcrypt cost, after
  the `password_rehash_grace_days` deadline, for an account that is not an administrator): no log line of its
  own; it neither counts nor resets the budget, and queues a reset mail when mail works and the
  forgot-password budget allows;
- `403 passkey_unavailable` (the right password, but the only factor is a passkey this server cannot use
  now): no log line of its own; the budget was already reset by the right password.

Credential creation and revocation, factor resets,
password resets, unlocks and connection revocations write audit entries with the door and the
credential recorded by the store. A single sign-on link writes `saml_linked` or `oidc_linked` and a relink `saml_relinked` (actor the account; `after` carries a `saml_subject_changed` or `oidc_subject_changed` flag, never the subject or the address; a relink confirmed with the password also carries `local_proof`); a prompt for a relink writes `saml_relink_prompted` (no actor); an administrator clearing a binding writes `sso_binding_cleared`; and a change of the domain exemption writes `user.domain_exemption_changed` in the same transaction as the flag. See [[audit]] and [[credential-lifecycle]].

## Security notes

- Revocation is immediate because every credential is checked against a stored row on every
  request: sessions ([[adr-0006-sessions-are-server-rows]]), API keys, OAuth clients,
  connection tokens and guest links. A check that cannot be made is a `500`, never a pass or a
  refusal (rule 30). The epoch closes the race where a session is written while a recovery
  waits ([[adr-0007-security-epoch]]). The first factor moves no epoch: it deletes the
  sessions it ends by id, and a request already in flight is checked only by the writers
  that re-read the session under the account's lock (see [[accepted-risks]]).
- API keys, OAuth client secrets, connection tokens, guest links, password reset links and signup links are random and stored as SHA-256 only ([[adr-0008-secrets-stored-as-hashes]]), with one exception: a signup link mailed before 1.3.0 is still looked up by its stored raw value, a query marked for removal after 2027-01-31 (src: backend/queries/pending_registrations.sql:28). A SAML assertion and a SAML hand-over cookie are not secrets this server makes; the `spent_saml_handovers` ledger records only a SHA-256 for each (of a key made from the issuer and the assertion id, or of the cookie's signed input). A session id is 32 random bytes, stored as itself in `sessions.id`; the cookie carries it signed and encrypted with keys derived from `SESSION_SECRET`. (src: backend/internal/database/sessionstore/sessionstore.go#sessionIDBytes)
- A credential dies with its owner's authority ([[adr-0009-credentials-follow-owner]]).
- Making a credential needs fresh proof, and so does adding, replacing or removing a way to sign in ([[adr-0010-fresh-proof-for-credentials]]). Removing your own access (revoking your key, disconnecting your app, signing out everywhere, ending the restricted sessions) never asks. An administrator's deletes of connections do not ask either; the delete of a person's passkey does; see [[adr-0010-fresh-proof-for-credentials]].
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
- `backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout`: a session read fault is a `500` everywhere but the logout.
- `backend/internal/server/credential_faults_test.go#TestCredentials_AnOAuthClientLookupFaultIs500`: a credential lookup fault is a `500`, through the real router.
- `backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_LogCarriesNoValueDerivedFromTheTypedAddress`: the failed sign-in line names no address.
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

The administrator's delete of a person's passkey asks for a fresh proof; the deletes of connections do not.

> [!question] The doc comment on `auth.TOTPFingerprint` (`backend/internal/domain/auth/session.go`) says: "TOTPFingerprint is the value a "totp:" ProvedWith carries: the first 16 hex characters of the SHA-256 of the stored secret. It must match the SQL in the GetSession query exactly (see totpfingerprint_db_test.go)." The doc comment on `sealMFA` (`backend/internal/database/userstore/totp_seal.go`) says: "sealMFA returns what the row stores for a TOTP secret and its fingerprint. The fingerprint is taken over the plaintext, so sessions keep matching the proof they carried, and it is written in the same statement as the sealed secret. An empty secret is stored as empty, with no fingerprint. With no key a secret is refused, never written in clear." In the code, `sealMFA` returns `auth.TOTPFingerprint(secret)` over the plaintext while the row stores the sealed value, `GetSession` reads `u.mfa_fp` and computes no hash, and `TestTOTPFingerprint_ColumnMatchesGo` compares the `mfa_fp` column written by the store with `auth.TOTPFingerprint` of the plaintext. Which wording is meant for the `TOTPFingerprint` comment?
