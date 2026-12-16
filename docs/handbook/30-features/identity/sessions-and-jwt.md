---
title: Sessions and JWT
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/session.go
  - backend/internal/domain/auth/sessionkeys.go
  - backend/internal/database/userstore/factor_change.go
  - backend/internal/domain/auth/oauth.go
  - backend/internal/domain/auth/jwtsecret.go
  - backend/internal/database/sessionstore/**
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/cleanup_gate.go
  - backend/internal/server/cleanup_gate.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_me_sessions.go
  - backend/internal/server/handler_oauth_token.go
  - backend/cmd/server/main.go
  - backend/cmd/server/jwtsecret.go
  - backend/queries/sessions.sql
  - backend/queries/instance_secrets.sql
design_sections:
  - Authentication Methods
  - Connections die with the owner's authority, and with recovery
  - Authentication
  - Restricted sessions and own factor changes
migrations: ["000020", "000036", "000076", "000078"]
openapi_tags: ["Authentication", "Account"]
aliases: [sessions, cookies, JWT, client credentials token, sign out everywhere]
---
# Sessions and JWT

A browser session is a row in Postgres, named by an opaque id that the browser holds in an
encrypted, signed cookie. Revocation works because the row can be deleted, and the next request
finds nothing. A second, separate credential is a JWT: an OAuth client gets a one-hour HS256 token
from the client-credentials grant, and the server checks it on every request. This chapter covers
the session row, the cookie, the lifetimes, the rules that stop a stale session from loading, the
sign-out routes, the proof a session records and the restricted session it can become, the
cleanup gate, the JWT the client-credentials grant issues, and the signing key. The sign-in
steps that create a session are in [[local-auth-and-passwords]], [[mfa-totp]] and [[passkeys]].
The map of every credential is [[authn-overview]].

**Spec:** `DESIGN.md`, sections "Authentication Methods", "Connections die with the owner's
authority, and with recovery", "Authentication" and "Restricted sessions and own factor changes". This note maps the spec to the code and states
what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the `sessions` row and its payload; the cookie and how it is keyed; the browser session
lifetimes (7 days, 10 minutes before sign-in, the 5 and 15 minute second-factor windows); the
checks that make a session stop loading; how a session is re-minted; sign-out and sign-out
everywhere; the security epoch as it applies to sessions; `ProvedWith`, the restricted session, the
cleanup gate and `POST /me/sessions/end-unverified`; the client-credentials JWT and how a request is authenticated with it; the
signing key for that JWT and the session secret.

Out: the proof of identity behind the 15-minute fresh-proof rule ([[fresh-proof-reauth]]); the
MCP connection token, which is an opaque `ghd_at_` token and not a JWT ([[mcp-connections]]); API
keys ([[api-keys]]); OAuth clients and service users ([[oauth-clients-and-service-users]]); the
epoch as it applies to credentials ([[credential-lifecycle]]); which sessions an owner's own factor
change ends ([[mfa-totp]], [[passkeys]]).

See also [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor; [[login-error-codes]] for the codes carried on the login page address.

## Concepts

- **Session**: one row in `sessions`, named by `sessions.id`, which the cookie carries. See [[glossary#Session epoch]] for the epoch it records.
- **Pre-login session**: a session with no user yet. The only writer is `GET /api/v1/auth/oidc/login`, which stores the OIDC state, nonce and PKCE verifier in it. Anyone can create one. A passkey challenge is never staged in one: both passkey ceremonies refuse a session with no user (see Open questions).
- **Half-signed-in session**: a session that has passed the first step (a password, a single sign-on sign-in or a signup) but still owes a second factor. Its `MFAPassed` is false and it has a `PendingUntil` deadline. See [[glossary#MFA]].
- **Fully signed-in session**: `MFAPassed` is true. Routes behind `RequireMFA` accept it, unless it still owes a password change (`403 password_change_required`).
- **Session epoch**: the account's `session_epoch` at the time the session was minted. A session whose epoch no longer matches the account does not load. See [[glossary#Security epoch]].
- **Proof** (`ProvedWith`): the factor the session's holder last proved (rule 35).
- **Restricted session**: a signed-in session that has not proved a factor the account holds now. It may reach only the cleanup gate's allow-list (rules 36 to 38).
- **Client-credentials JWT**: the HS256 token the token endpoint issues to an OAuth client. See [[glossary#OAuth client]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `sessions` | one row per session: `id` (the raw id), `user_id` (denormalised, for revocation), `data` (gob-encoded `SessionData`), `expires_at` (computed by the database), `account_epoch` | [[data-identity-and-sessions#sessions]] |
| `users` | read on every session load for `disabled`, `deleted_at`, `service_account`, `role`, `session_epoch`, `mfa_enabled` and `mfa_fp` (the stored fingerprint of the TOTP secret); locked `FOR KEY SHARE` by a re-mint | [[data-identity-and-sessions#users]] |
| `webauthn_credentials` | the account's credential ids, read on every session load | [[data-identity-and-sessions#webauthn_credentials]] |
| `instance_secrets` | holds the generated JWT signing key under the name `jwt_signing` | [[data-instance-and-misc]] |
| `oauth_clients` | read on every bearer request, for the client row, its secret hash and its service user | [[data-credentials]] |
| `oauth_grants`, `oauth_authorization_requests` | deleted by sign-out everywhere and by `end-unverified`, each only when its body sets `disconnect_apps: true` | [[data-mcp-connections]] |

## Rules

1. A session's id is 32 random bytes, encoded as unpadded base64url. The row's primary key is that
   id, stored as it is. (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_RoundTrip) (spec: DESIGN.md, section "Authentication Methods")
2. The cookie is named `ghd_session`. Its value is the session id, encoded by gorilla `securecookie`
   with a hash key and a block key derived from `SESSION_SECRET` by HKDF-SHA-256, with no salt. The hash
   key uses the info label `ghd session hmac v1` and the block key `ghd session encrypt v1`; each key is
   32 bytes (AES-256 for the block key). The labels are fixed strings, and changing a label ends every
   session. (src: backend/internal/domain/auth/sessionkeys.go#sessionHashKeyLabel) (src: backend/internal/domain/auth/session.go#SessionName) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_GoldenValues) (spec: DESIGN.md, section "Authentication Methods")
3. `SESSION_SECRET` is required and must be at least 32 bytes long (Go `len`); the error text says "SESSION_SECRET must be at least 32 characters". A shorter value stops the server at start-up, before the migrations run: `run` derives the at-rest key first (`secretsKey`, refused with `atrest.ErrSecretTooShort`), and `DeriveSessionKeys` refuses the same value with `ErrSessionSecretTooShort`. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/config/config.go#Config.SessionSecret) (src: backend/cmd/server/main.go#secretsKey) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)
4. The cookie is `HttpOnly`, `SameSite=Lax`, `Path=/`, has no `Domain`, and is `Secure` when `BASE_URL`, trimmed of spaces, starts with `https://` in any letter case. Every cookie the store writes, the deletion cookie included, takes these attributes from the configuration, not from the session's options. The
   store sets `Expires` as well as `Max-Age`. (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (src: backend/internal/database/sessionstore/sessionstore.go#Store.cookie) (src: backend/cmd/server/main.go#run) (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes) (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies) (test: backend/internal/server/handler_logout_cookie_test.go#TestLogout_DeletesTheCookieAtTheSamePathItWasSetOn)
5. A signed-in session lives 7 days, `86400 * 7` seconds, from the time it is written. There is no idle timeout: a request does not refresh the lifetime. The lifetime is a constant in `run`, not a setting. (src: backend/cmd/server/main.go#run) (spec: DESIGN.md, section "Authentication Methods")
> [!question] No test pins this.
6. The database computes `expires_at` from the lifetime in seconds, with `clock_timestamp()`, so no application clock sets a deadline. (src: backend/queries/sessions.sql:60) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_LifetimeIsUnaffectedByTransactionAge) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ExpiredSessionDoesNotLoadInsideALongTransaction)
7. A pre-login session, one with no `UserID`, is written with a 10-minute lifetime, `PreLoginWindow`. The lifetime is set on the cookie and on the row. Anyone can create one through `GET /api/v1/auth/oidc/login` while OIDC is configured (otherwise that route answers `503 oidc_not_configured`); the route adds its state to whatever session the browser already has, so a browser that is signed in keeps its user and its 7-day lifetime and is not a pre-login session (see [[oidc]] edge case 11). The route writes through the re-mint of rule 13, so a browser that already holds a pre-login session has that row replaced by one under a new id: one browser holds one pre-login row however often it starts a sign-in, and a browser without the cookie gets a row of its own. The hourly sweep (rule 22) deletes pre-login rows past their ten minutes. (src: backend/internal/server/handler_auth.go#Server.mintSession) (src: backend/internal/domain/auth/session.go#PreLoginWindow) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestOIDCLogin_AnonymousSessionIsShortLived) (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestOIDCLogin_SignedInSessionKeepsItsLifetime) (test: backend/internal/server/handler_oidc_prelogin_rows_test.go#TestOIDCLogin_ReusesTheVisitorsSession) (test: backend/internal/server/handler_oidc_prelogin_rows_test.go#TestSweep_DeletesExpiredPreLoginSessions) (spec: DESIGN.md, section "Authentication Methods")
8. A half-signed-in session gets a `PendingUntil` deadline where it is created: the password sign-in, the single sign-on sign-in and the signup each call `PendingDeadline`. The deadline is 5 minutes (`MFACodeWindow`) when a code from an existing factor is owed, and 15 minutes (`MFAEnrolWindow`) when the factor must first be set up (a signup always gets 15). Later saves keep the deadline, with two exceptions that set a new one, 15 minutes from now but never later than `ProvedAt` plus `RecentAuthWindow`: `OwingEnrolment` (the owner's own removal left the account owing a factor) and `OwingPasskeyAfterCode` (a restricted session's code in a passkey-required role, rule 39). The cookie and the row get the same lifetime: the seconds left until the deadline, rounded up and at least 1. (src: backend/internal/domain/auth/session.go#PendingDeadline) (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) (src: backend/internal/server/handler_auth.go#Server.mintSession) (test: backend/internal/domain/auth/session_test.go#TestPendingDeadline) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_LoginRecordsTheRightWindow) (test: backend/internal/domain/auth/owingenrolment_test.go#TestOwingEnrolment) (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode)
9. A session with a user, not yet fully signed in, whose deadline has passed (or has no deadline) is "expired". `SessionAuth` deletes its row, expires the cookie (a failed delete is logged at WARN and nothing more), and carries on with no actor, so a route that needs one answers its own `401`. A pre-login session and a fully signed-in session are never expired by this rule. (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/domain/auth/session_test.go#TestSessionData_PendingExpired) (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_PasskeyRoutesRefuseAnExpiredSession)
10. A session loads only when all of these hold: it has not expired (`expires_at > clock_timestamp()`); and either it has no user, or the user is not disabled, not deleted, not a service account, and the session's `account_epoch` equals the user's `session_epoch`. The check is one query, `GetSession`, which also returns the account's factors for rule 37: `mfa_enabled`, `totp_fp` and `passkey_ids` (false, empty and none for a session with no user). (src: backend/queries/sessions.sql:1) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SoftDeletedUsersSessionDoesNotLoad) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ServiceUsersSessionDoesNotLoad) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ExpiredRowDoesNotLoad)
11. The load check is not sticky by itself. A row that survived a disable loads again once the account is re-enabled: `TestStore_ReEnabledUsersSessionLoadsAgain` pins that for the plain `DisableUser` query, which does not touch sessions or the epoch. The application disable path, `DisableUserUnlessLastAdmin`, deletes the account's rows and adds one to `session_epoch` in one statement, so a session minted before the disable does not load after a re-enable. (src: backend/queries/users.sql:308) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ReEnabledUsersSessionLoadsAgain) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards)
12. The role, the epoch and `CleanupOnly` in a loaded session come from the database row, not from the cookie. A
    cookie with an older role does not keep that role. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/queries/sessions.sql:1) (test: backend/internal/server/stale_role_test.go#TestSession_TakesTheRoleFromTheDatabase) 
13. Minting a session replaces the row the request arrived with by a row under a new id. Sign-in,
    privilege changes and factor changes all go through `mintSession`. When the request has a row, the
    replacement is one transaction in the session store (`Store.Rotate`): it takes the account's row
    `FOR KEY SHARE` (so it waits for a factor write that holds the row `FOR UPDATE`), deletes the old
    row, and writes the new one. When the old row is already gone (the session was ended while the
    request was in flight), or the account no longer exists, it writes nothing, sets no cookie, and the
    request answers `401 session_ended`: a re-mint never revives an ended session. A request with no row
    (no id) is saved as a new row. Two writes have already deleted the caller's own row, so they mint
    through `startFreshSession` instead, which deletes the old row if it is still there and does not treat
    its absence as a refusal: the owner's own password change (it ended every session of the account, the
    caller's included), and the owner's passkey removal when it leaves the caller restricted or owing an
    enrolment (`RemoveOwnPasskey` deleted the caller's row). (src: backend/internal/server/handler_auth.go#Server.mintSession) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (src: backend/internal/server/handler_auth.go#Server.startFreshSession) (test: backend/internal/server/handler_session_revocation_test.go#TestSessionFixation_IdRotatesOnPrivilegeChange) (test: backend/internal/database/sessionstore/rotate_test.go#TestRotate_ReplacesTheRowAndTheOldIdStopsLoading) (test: backend/internal/database/sessionstore/rotate_test.go#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow)
14. A request whose `Authorization` header begins `ApiKey ` or `Bearer ` is not authenticated by the cookie,
    even when the cookie is valid. Any other scheme leaves the cookie in play. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins) (test: backend/internal/server/stepup_explicit_credential_test.go#TestSessionAuth_BasicHeaderKeepsTheSession) (spec: DESIGN.md, section "Authentication Methods")
15. A cookie that cannot be decoded, names an unknown id, or names an expired or stale row loads as a new, empty session. The caller cannot tell these apart. A read of the row that fails is not an empty session: `Store.New` returns the error, and `SessionAuth` answers `500 internal_error` for every route except `POST /api/v1/auth/local/logout` (rule 16). A session payload that does not decode is also an empty session. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout) (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError)
16. `POST /api/v1/auth/local/logout` deletes the row and expires the cookie. It needs no session, and it answers `204`; if the row cannot be deleted or read it answers `500 internal_error` (logged). The cookie is always expired, even on that `500`; the server-side session may still exist until it expires or is revoked. A read fault reaches the handler past the session check in two ways: `SessionAuth` lets `POST` to `middleware.LogoutPath` through, and a request whose `Authorization` header names an API key or a bearer token skips `SessionAuth` altogether. The handler reads the cookie itself, so it ends the cookie's session even when the request also carries such a header. Every other route still answers a read fault with `500` and leaves the cookie alone. A save with a negative `Max-Age` deletes the row and expires the cookie, whatever the delete did, and returns the delete's error. (src: backend/internal/server/handler_auth.go#Server.handleLogout) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#LogoutPath) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_NegativeMaxAgeDeletesTheRow) (test: backend/internal/database/sessionstore/logout_fault_test.go#TestSave_ADeleteThatFailsStillClearsTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_ADeleteFaultIs500AndClearsTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie)
17. `POST /api/v1/me/sessions/revoke` ends every session of the account, the caller's included, and
    expires the caller's cookie. The body is optional. With `disconnect_apps: true`, the MCP connections,
    their unspent approvals and the sessions end in one transaction, and a failure answers `500
    apps_not_disconnected` ("Your connected apps could not be disconnected, so nothing was signed out. Try again.") with nothing ended. Without the box, a failure to end the sessions answers through `handleError`. Both branches add one to the account's `session_epoch` in
    the statement that deletes the rows (`EndSessionsOfUser`), so a session that a request in flight
    re-mints afterwards is dead too. The route answers `204`. API keys and OAuth clients are not touched.
    The route asks for no fresh proof. It writes `sessions_revoked_by_owner`. (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/server/handler_me_sessions.go#Server.endSessionsAndConnections) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_EndsEverySessionIncludingThisOne) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_KeysAreUntouched) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_NeedsNoFreshProof) (spec: DESIGN.md, section "Authentication Methods")
18. The sign-out-everywhere route refuses a machine credential with `403 session_required`
    (`DenyMachineCredentials`) and a half-signed-in session with `403 mfa_required` (`RequireMFA`). It is not on the cleanup gate's allow-list, so a restricted
    session is refused it with `403 mfa_cleanup_required`; its way out is `end-unverified` or logout (rule 38). (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_RefusedToMachinesAndToHalfSignedIn) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_GateLetsARestrictedSessionThroughAndNothingBeside)
19. The account's security epoch rises on each recovery, and a session minted under an older epoch does not load.
    The statements that raise it, and the sessions they end, are listed in [[adr-0007-security-epoch]]. (src: backend/queries/sessions.sql:1) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards) (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
20. A session records when its holder last proved identity, `ProvedAt`. The 15-minute window for
    fresh proof is `RecentAuthWindow`. A clock that runs ahead by up to `ProofClockSkew`, one minute, is
    accepted. Enrolling a factor never sets `ProvedAt`. A zero value fails closed. The rule that reads it is in [[fresh-proof-reauth]]. (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/domain/auth/session.go#ProofClockSkew) (src: backend/internal/middleware/reauth.go#RecentAuth) (test: backend/internal/middleware/reauth_test.go#TestRecentAuth_Window) (test: backend/internal/middleware/reauth_test.go#TestSessionAuth_CopiesProvedAt)
21. The session payload is a gob encoding of the session values, stored in `sessions.data`. `user_id` is copied out of the payload into its own column, so every session of an account can be deleted by one statement. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/internal/database/sessionstore/sessionstore.go#userIDFrom) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DeleteForUser)
22. Expired rows are deleted by an hourly sweep (`DeleteExpiredSessions`, `expires_at <= clock_timestamp()`), whose first tick comes an hour after start; a failed sweep is logged at WARN and waits for the next tick. Expired rows do not load even before the sweep. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/sessionstore/sessionstore.go#Store.DeleteExpired) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DeleteExpired) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ExpiredRowDoesNotLoad)

### The client-credentials JWT

23. `POST /api/v1/auth/oauth/token` with `grant_type=client_credentials` returns an HS256 JWT valid for one hour, `accessTokenTTL`. The token carries `cid` (the client's public id), `scopes`, `sv` (the first 16 characters of the stored secret hash, omitted when that value is empty, which happens when the stored hash is shorter than 16 characters), `sub` (the client's row id), `iat` (issue time) and `exp` (issue time plus one hour), and no other claim (no `iss`, `aud` or `jti`). The `200` body is `access_token`, `token_type` (`Bearer`), `expires_in` (`3600`) and `scope` (the granted scopes, space-separated). Any `grant_type` other than `client_credentials` answers `400 unsupported_grant_type`. The request is `application/x-www-form-urlencoded` or `application/json`; any other media type answers `415 unsupported_media_type`. A form is read from the body only (not the query), is capped at 64 KiB (`413 request_too_large`), and may not repeat `grant_type`, `client_id`, `client_secret` or `scope` (`400 invalid_request`). On a form the client authenticates by HTTP Basic, each half form-decoded, or by `client_id` and `client_secret` in the body. A Basic header together with a `client_secret` in the body answers `400 invalid_request`; a body `client_id` beside a Basic header is accepted when it names the same client and refused `400 invalid_request` when it does not; a Basic header that cannot be read answers `401 invalid_client`. On JSON the credentials are in the body and the `Authorization` header is not read. A `401` from this route carries `WWW-Authenticate: Basic realm="go-help-desk"` when the client sent Basic credentials, and every response the handler writes, the `200` included, carries `Cache-Control: no-store` and `Pragma: no-cache`. (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_oauth_token.go#readBasic) (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#Claims) (src: backend/internal/domain/auth/oauth.go#SecretVersion) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/domain/auth/oauth_secret_version_test.go#TestAccessToken_CarriesTheSecretVersion) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_BasicAuth) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormBody) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_BasicAndFormBody) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_JSONIgnoresABasicHeader) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormHygiene) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_OtherContentTypeIs415) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_NoStore) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_UnknownGrantType) (spec: DESIGN.md, section "Authentication Methods") (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
24. The client secret is hashed with SHA-256 before the client is looked up, and compared with the stored hash in constant time. An unknown client and a wrong secret both answer `401 invalid_client` ("invalid client credentials"), with the same body. A `client_id` Postgres cannot hold (a NUL, or bytes that are not UTF-8) names no client and gets the same answer, not a fault. A store fault answers `500`, not `401`, and carries no challenge. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/database/authstore/authstore.go#Store.GetWithUser) (test: backend/internal/server/handler_oauth_token_refusals_test.go#TestOAuthToken_Refusals) (test: backend/internal/server/handler_oauth_token_refusals_test.go#TestOAuthToken_AClientIDPostgresCannotHoldIsInvalidClient) (test: backend/internal/server/handler_oauth_token_lookup_test.go#TestOAuthToken_LookupFailureIsNotBadCredentials)
25. A switched-off client, one whose service user is disabled or deleted or is not a service account, is refused after the secret matches, with `401 invalid_client` ("this client is switched off"). The refusal happens only for a holder of the right secret. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DeletedOrNotAServiceUserRefusedAtIssuance)
26. `scope` is a space-separated list, and each requested scope must be one of the client's scopes; the token carries them as a set, in the order first named. The check runs after the secret check. Otherwise the answer is `400 invalid_scope` with the message `scope "<name>" is not one of this client's scopes`, naming the first scope that is not the client's: a name longer than 100 bytes is cut to its first 100 bytes plus `...`, a `"` in it becomes `'`, and a line break becomes a space. A request without `scope` gets all the client's scopes. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeSubsetNarrowsToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeNotOwnedIs400InvalidScope)
27. A successful issue stamps `last_used` on the client, best effort. A failed stamp does not refuse the token. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_RecordsLastUsed)
28. A bearer token is accepted only when its signature verifies with the signing key, its client still exists, the client's service user is active and is a service account, and, when the token carries `sv`, that value equals the first 16 characters of the client's current stored secret hash. A token with no `sv` predates the claim and is accepted until it expires. A refused token leaves the request without an actor, and the route answers its own refusal. A fault looking up the client answers `500 internal_error` and the request goes no further, logged at ERROR as "looking up an OAuth client failed; refusing". `BearerAuth` does nothing when the request already has an actor: it passes the request on unchanged. How the signing method and the expiry are checked is edge cases 11 and 12. (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_DeletedClient_PassesThrough) (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500)
29. A bearer request's actor is the client's service user: its id, its stored role, `MFAPassed` true, `Machine` true, and the claim's scopes. (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ActorRoleIsTheUsersStoredRole) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ValidJWT_SetsActor)
30. Rotating a client's secret changes `sv`, and so refuses every token issued before the rotation, once the client row is read again. (src: backend/internal/domain/auth/oauth.go#SecretVersion) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (test: backend/internal/domain/auth/oauth_secret_version_test.go#TestSecretVersion_ChangesWithTheSecretAndIsOnlyAPrefix)
31. The signing key is `JWT_SECRET` when that is at least 32 bytes. Any other value, including unset, is replaced by a random 32-byte key, stored once in `instance_secrets` under `jwt_signing` by insert-if-absent. The key is then read back, and the unpadded standard-alphabet base64 text of the stored bytes (`base64.RawStdEncoding`) is used as the HMAC key. A rebuilder who pads the text, or uses the URL alphabet, derives a different key from the same stored row and refuses every token an existing instance issued. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/cmd/server/main.go#run) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_EnvWins) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue) (test: backend/internal/database/secretstore_test.go#TestResolveJWTSecret_AgainstRealStore_SurvivesRestart)
32. A `JWT_SECRET` that is exactly one of the example secrets the repository publishes (compared ignoring letter case and surrounding spaces) is discarded and treated as unset, so the generated key signs instead, and `run` logs the warning "JWT_SECRET is an example value from the repository and was ignored; using a generated key instead". (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/config/insecure.go#IsExampleSecret) (src: backend/cmd/server/main.go#run) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns) (test: backend/internal/config/insecure_test.go#TestIsExampleSecret) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ExampleJWTSecretIsDiscardedNotFlagged) (spec: DESIGN.md, section "Authentication")
33. The generated key is stored unencrypted, on purpose, beside the session rows. The decision and its reasons are in [[adr-0012-jwt-key-stored-unencrypted]] and [[accepted-risks]] AR-03. Nothing rotates it: the only statements on `instance_secrets` are an insert that does nothing when the name exists and a read, and migration 000036 allows no name but `jwt_signing`. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/queries/instance_secrets.sql:1) (spec: DESIGN.md, section "Authentication")
34. A connection token (`ghd_at_`) is opaque and is not a JWT. It is not covered here. See [[mcp-connections]]. (src: backend/internal/middleware/connection.go#ConnectionAuth)

### Proof, restricted sessions and the cleanup gate

35. A session records the factor its holder last proved in `ProvedWith`: `password` (a password sign-in, or a signup), `sso` (a single sign-on sign-in), `totp:<fp>` (a TOTP code at sign-in or mid-session, or a TOTP enrolment), `passkey:<credential row id>` (a passkey assertion or registration), `none` (a proof the owner's own removal withdrew), or empty (a session saved before the field existed). `<fp>` is the first 16 hex characters of the SHA-256 of the plaintext TOTP secret (`auth.TOTPFingerprint`). The writers store it in `users.mfa_fp` in the same statement that seals the secret, and `GetSession` reads that column, so the session check never opens the secret. The field rides in the gob payload, so no migration added it. A re-mint copies it and a password change carries it. (src: backend/internal/domain/auth/session.go#SessionData.ProvedWith) (src: backend/internal/domain/auth/session.go#TOTPFingerprint) (src: backend/queries/sessions.sql:1) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasswordSignIn) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_SSOSignIn) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasswordChangeCarriesTheProof) (test: backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
36. `auth.Restricted(session, account factors)` decides whether a session is restricted. It is false when the account holds no factor, when the session has not passed MFA, or when `ProvedWith` is `sso`. Otherwise it is true when the session has not proved a factor (`FactorVerified` false). Otherwise it is true exactly when the proof is lost: `passkey:X` where X is no longer one of the account's passkeys, `totp:fp` where the account has no TOTP or a different fingerprint, or any other value such as `none`. An empty `ProvedWith` is trusted. The instance setting `mfa_enabled` plays no part. (src: backend/internal/domain/auth/session.go#Restricted) (src: backend/internal/domain/auth/session.go#ProofLost) (test: backend/internal/domain/auth/restricted_test.go#TestRestricted) (test: backend/internal/domain/auth/restricted_test.go#TestProofLost) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
37. The session store computes `CleanupOnly` from `Restricted` and the factors `GetSession` returned, on every load, and overwrites any stored value. `SessionAuth` copies it to `Actor.CleanupOnly`; no machine credential carries it. `GET /api/v1/me` answers `mfa_cleanup_required: true` for such a session and omits the field otherwise. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/server/handler_me.go#meUser) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_CleanupOnlyIsComputedAtLoad) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot)
38. The cleanup gate (`CleanupOnlyGate(cleanupOnlyAllow())`) refuses a restricted session every request whose `METHOD path` is not on its allow-list, with `403 mfa_cleanup_required`. On the `/api` chain it runs after `SessionAuth`, `APIKeyAuth` and `BearerAuth` and before `ActorLimit`, routing and any per-route `RequireMFA`. On the `/mcp` chain it runs inside the authenticators and the challenge and outside `RequireRole` and `RequireMFA`. The path compared is the one chi routes on (`RawPath` when set). An entry is `METHOD path`, matched exactly, or `METHOD prefix/*`, which matches any request whose `METHOD path` begins with `METHOD prefix/` (a longer name such as `/api/v1/brandingx` does not match, and neither does an encoded `%2F` in place of the slash). The refusal's message is "This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it." A request with no actor, and a machine credential, which never carries the flag, pass the gate unchanged. The allow-list holds 21 entries, counted from `cleanupOnlyAllow`: `GET /health`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/*`, `GET /api/v1/setup/status`, `GET /api/v1/me`; `POST /api/v1/me/sessions/end-unverified`, `POST /api/v1/auth/local/logout`; `POST /api/v1/auth/local/mfa/verify`, `POST /api/v1/auth/local/passkey/start`, `POST /api/v1/auth/local/passkey/finish`; and the ten guest routes (`POST /api/v1/guest/tickets`, `GET /api/v1/guest/fields`, `POST /api/v1/guest/resend`, `GET /api/v1/guest/ticket`, `POST /api/v1/guest/follow-up`, `POST /api/v1/guest/replies`, `POST /api/v1/guest/attachments`, and the copy routes of [[copy-recipients]], `GET /api/v1/guest/ccs`, `POST /api/v1/guest/ccs` and the prefix `DELETE /api/v1/guest/ccs/*`), which never read the session. Nothing on it changes a factor. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyAllow_IsPinned) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused) (test: backend/internal/middleware/cleanup_gate_test.go#TestCleanupOnlyGate_RestrictedSessionReachesOnlyTheAllowList) (test: backend/internal/middleware/cleanup_gate_test.go#TestCleanupOnlyGate_PassesEverythingWhenNotRestricted) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_MCPChainRefusesARestrictedSession) (test: backend/internal/server/handler_guest_session_independence_test.go#TestGuestRoutes_AnswerTheSameWhateverTheSessionCookie) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
39. A restricted session leaves the restriction by proving a factor the account holds now: a TOTP code from the current secret, or a passkey assertion with a key the account still has, through the allow-listed verify routes. The next load then finds the proof current. A failed attempt leaves it restricted. In a role whose passkey requirement applies, a code is refused `403 passkey_required`, before an attempt is spent, while the account holds a key ([[passkey-required-roles]] rule 20); when the account holds none, a right code leaves the session half-signed-in and owing a first passkey (`OwingPasskeyAfterCode`, rule 8), and the answer is `200 {"passkey_enrollment_needed": true}`. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_passkeys.go#passkeyLoginSession) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot) (test: backend/internal/server/cleanup_gate_test.go#TestCleanupGate_OldSecretDoesNotEscape) (test: backend/internal/server/handler_passkey_required_restricted_test.go#TestPasskeyRequiredRole_ARestrictedSessionCannotLiftWithTOTPAlone) (test: backend/internal/server/handler_passkey_required_cleanup_enrol_test.go#TestPasskeyRequiredRole_RestrictedSessionWithOnlyTOTPVerifiesThenRegistersAKey)
40. `POST /api/v1/me/sessions/end-unverified` ends, under the account's row lock and in one transaction, every session of the account that is restricted now, and every session whose payload does not decode; the caller's own session is ended too when it is one of them. Verified sessions, single sign-on sessions, half-signed-in sessions and empty-`ProvedWith` sessions that proved a factor stay (none of them is restricted, rule 36). The body is optional (`{"disconnect_apps": true}` also ends the account's connections in the same transaction). It answers `200 {"sessions_ended", "connections_ended", "signed_out"}`; when `signed_out` is true the caller's cookie is expired. Refusals, each ending nothing, in the order they are decided under the lock: `401 session_ended` when the caller's row is gone; `409 no_second_factor` ("This account has no second factor, so there is nothing to end.") when the account holds no factor; `403 mfa_cleanup_required` ("Verify with your second step before disconnecting connected apps. Nothing was ended.") when the apps box is set and the caller's own row is among those to end (decided from that row, not from the load-time flag); and `500 sessions_not_ended` on a failed transaction. When it ended any session it writes `sessions_revoked_by_owner` with `{scope: "restricted", count, caller_ended}`. The route is session only, sits inside `RequireMFA` (which admits a restricted session and refuses a half-signed-in one, `403 mfa_required`), and asks for no fresh proof. (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_RestrictedCallerIsEndedAndSignedOut) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_VerifiedCallerIsKept) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_NoSecondFactorIs409AndEndsNothing) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_RestrictedCallerWithAppsBoxIs403AndEndsNothing) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_HalfSignedInIsRefusedAsMFARequired) (test: backend/internal/database/userstore/factor_change_test.go#TestEndRestrictedSessions_EndsWhatIsRestrictedOnly) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
41. An owner's own first factor, TOTP replacement or passkey removal ends, in its own transaction under the account's lock, every other session of the account that is not a single sign-on session and does not prove a factor the account holds after the write (`auth.ProvesFactor`: a verified `passkey:` id still held, or the current TOTP fingerprint). That takes every other session that would be restricted afterwards, and also every empty-`ProvedWith` session and every half-signed-in session that has not verified a factor the account still holds. A half-signed-in session that verified the account's current TOTP (it still owes a passkey) proves a factor by this test and stays: `ProvesFactor` reads `FactorVerified` and `ProvedWith`, not `MFAPassed`. A row whose payload does not decode is left alone. So it leaves no other session restricted; only the caller can be left restricted (a removal of the key it proved) or owing an enrolment. With the owner's "sign out my other sessions" box, which a TOTP replacement and a passkey removal honour, every other session ends instead and the account's epoch moves. A later factor added to an account that already holds one ends nothing. The rules are in [[mfa-totp]] (rules 10 and 11) and [[passkeys]] (rules 26 to 29). What still restricts a session: a sign-in from before 1.3.0 with no recorded proof on an account that holds a factor, the caller of such a removal, a registration whose post-write lookup failed, and a factor written outside the owner's own change routes (for example a direct database edit). (src: backend/internal/database/userstore/factor_change.go#endOnFactorChange) (src: backend/internal/domain/auth/session.go#ProvesFactor) (src: backend/internal/database/userstore/factor_change.go#signOutOthers) (test: backend/internal/database/userstore/factor_change_test.go#TestOwnFactorWrite_LeavesNoOtherSessionRestricted) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_Replace_EndsAHalfSignedInSessionTiedToTheOldTOTP) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_Replace_LegacySessionsDeleted) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_OtherSessionsBoxBumpsEpochAndEndsOthers) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_LaterAdd_EndsNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestCreateFromSession_LaterPasskey_EndsNothing) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHoldersPasswordSessionFromBeforeIsRestrictedOnce) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
42. A factor write that a session asks for (a TOTP confirm, a passkey registration from a session, or a passkey removal) reads the asking session's row under the account's row lock first. It is refused `401 session_ended`, with nothing written, when that row is gone, does not decode, is restricted, or proved a factor the account no longer holds (`liveCaller`, reached through `SetSessionMFA`, `RemoveOwnPasskey` and `CallerMayAddPasskey`). The account epoch cannot see these cases, because ending or restricting a session by id moves nothing. A first-factor TOTP write (not a replacement) to an account that already holds a factor returns before this check and writes nothing. `SetSessionMFA` and `RemoveOwnPasskey` also refuse `401 session_ended` first when the caller's epoch is no longer the account's. (src: backend/internal/database/userstore/factor_change.go#liveCaller) (src: backend/internal/database/userstore/factor_change.go#CallerMayAddPasskey) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/domain/auth/session.go#ProofLost) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_RestrictedCallerReplacesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestLiveCaller_HalfSignedInWithLostProofIsStale) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_CallerEndedInFlightWritesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_RestrictedCallerRemovesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_StaleEpochChangesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_StaleEpochChangesNothing)

## Edge cases

1. A session whose owner was disabled, then deleted, while the cookie stayed in the browser: the request is anonymous. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SoftDeletedUsersSessionDoesNotLoad)
2. A session written just before its owner was disabled does not authenticate after the disable. (test: backend/internal/server/handler_revocation_test.go#TestDisabledUser_SessionWrittenBeforeDisable_DoesNotAuthenticate)
3. A half-signed-in session whose deadline passes is deleted on the next request, and the holder signs in again with the password. (test: backend/internal/server/mfa_pending_expiry_test.go#TestPendingMFA_CodeEntry)
4. A bearer token for a client that was deleted inside its one-hour life is refused. (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
5. A bearer token with a `sv` that does not match the client's current secret hash is refused. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion)
6. A cookie naming a session that a recovery ended, presented after the recovery: the session does not load, and the request is anonymous. (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead)
7. The cookie that signed the caller out everywhere, replayed afterwards: refused, because its row is gone. (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_ReplayingTheCallersOwnCookieFails)
8. A re-mint queued behind an owner's factor write that ends the caller's row: it writes nothing and leaves no row. (test: backend/internal/database/sessionstore/rotate_test.go#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow)
9. A restricted session asks for the sign-out-everywhere route or the connections list: `403 mfa_cleanup_required`. (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_GateLetsARestrictedSessionThroughAndNothingBeside)
10. An `end-unverified` body that is not valid JSON, has an unknown member, sets the box to a string, is a JSON array, or has trailing data after the object: `400`, and nothing ends; a form body is `415`; no body at all is accepted. (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_BodyIsValidatedAndRefusalsEndNothing)
11. A bearer token signed with `alg: none` (by the library or written out by hand), or signed with a key that is not the server's: no actor, and a route that needs one answers `401`. (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (test: backend/internal/server/hardening_probes_test.go#TestHardeningProbes)
12. How a bearer token's signing method and expiry are checked. `VerifyAccessToken` parses with the JWT library, which refuses a token whose `exp` has passed. It checks the signing method by its type (`*jwt.SigningMethodHMAC`), not by the `alg` name, so a token signed with HS256, HS384 or HS512 under the same key verifies; the server issues only HS256 (rule 23). Any other method is refused as an unexpected signing method. (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (src: backend/internal/middleware/auth.go#BearerAuth)
> [!question] No test pins this.

## Flows

```mermaid
stateDiagram-v2
    [*] --> PreLogin: GET oidc/login with no signed-in session (10 min)
    [*] --> HalfSignedIn: password, SSO or signup accepted (5 min code, 15 min enrol)
    [*] --> SignedIn: sign-in that owes no second factor
    PreLogin --> HalfSignedIn: sign-in, new id minted
    PreLogin --> SignedIn: SSO sign-in that owes nothing
    HalfSignedIn --> SignedIn: second factor verified, id rotated
    SignedIn --> Restricted: account holds a factor the session did not prove (computed at load)
    Restricted --> SignedIn: verify with a current factor, id rotated
    Restricted --> HalfSignedIn: right code in a passkey-required role with no key (owes a first passkey)
    Restricted --> Gone: end-unverified, logout, recovery
    HalfSignedIn --> Gone: deadline passed (deleted by SessionAuth)
    SignedIn --> Gone: sign out, sign out everywhere, recovery, disable, delete
    SignedIn --> Gone: owner's own factor change, unless SSO or it proves a factor held afterwards (rule 41)
    HalfSignedIn --> Gone: owner's own factor change, unless SSO or it proves a factor held afterwards (rule 41)
    Restricted --> Gone: owner's own factor change, when the session would still be restricted (rule 41)
    SignedIn --> Gone: 7 days after write
    Gone --> [*]
```

Session states and what ends each. The id is rotated at each sign-in step and each privilege change, so the state change is a new row. `Restricted` is not stored: the load computes it each time (rule 37). (src: backend/internal/server/handler_auth.go#Server.mintSession) (src: backend/internal/middleware/auth.go#SessionAuth)

```mermaid
sequenceDiagram
    participant C as OAuth client
    participant S as Server
    participant DB as Postgres
    C->>S: POST /auth/oauth/token (client_credentials, secret)
    S->>S: SHA-256 of the presented secret
    S->>DB: GetWithUser (client, service user)
    S->>S: constant-time compare with the stored hash
    S->>S: service user active and a service account
    S->>S: scopes subset of the client's
    S-->>C: HS256 JWT, one hour
    C->>S: request with Authorization Bearer
    S->>S: verify signature
    S->>DB: GetWithUser (client still there)
    S->>S: sv matches, user active, service account
    S-->>C: handler runs as the service user
```

Client-credentials token issue and use. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/middleware/auth.go#BearerAuth)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/auth/local/logout` | logout | anyone; clears the caller's cookie |
| POST | `/api/v1/me/sessions/revoke` | revokeMySessions | a session; `DenyMachineCredentials` and `RequireMFA`; refused to a restricted session by the gate |
| POST | `/api/v1/me/sessions/end-unverified` | endUnverifiedSessions | a session, restricted or not; `DenyMachineCredentials` and `RequireMFA`; no fresh proof (capability row `AccountSecurity`) |
| POST | `/api/v1/auth/oauth/token` | oauthToken | an OAuth client, with its id and secret (Basic or body) |

Every `/api/v1` route passes through `SessionAuth`, `APIKeyAuth`, `BearerAuth` and the cleanup gate, in that order, on the root router (src: backend/internal/server/server.go#Server.buildRouter). Which route accepts which credential is in [[route-map]] and [[auth-methods-and-scopes]].

### MCP tools

None. The MCP routes accept a session, an API key, an OAuth client token and a connection token,
and no MCP tool signs in or ends a session ([[mcp-server]]).

### UI

`frontend/src/pages/AccountPage.tsx` offers sign-out everywhere and the "also disconnect connected
apps" box. `frontend/src/pages/LoginPage.tsx` shows the factor step for a half-signed-in session. `frontend/src/pages/MFACleanupPage.tsx` is the cleanup screen at `/mfa-cleanup`, where the web app sends a browser on any `403 mfa_cleanup_required` or when `GET /me` carries `mfa_cleanup_required`; it offers verifying with the current second step, ending the sessions that did not use it, and signing out. See [[fe-pages]].

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `SESSION_SECRET` | required; at least 32 bytes | derives the cookie's hash and block keys; it also derives the key that seals stored secrets ([[adr-0031-secrets-sealed-under-session-secret]]) |
| `JWT_SECRET` | unset | when at least 32 bytes and not an exact published example, signs the client JWT; otherwise the stored generated key is used |
| `BASE_URL` | required | `https://` (any letter case) makes the cookie `Secure` |

The session lifetime (7 days) and the access-token lifetime (one hour) are constants, not settings. See [[env-vars]].

## Events and audit

| Entry | Entity | Actor | Written by |
|---|---|---|---|
| `sessions_revoked_by_owner` | user | the owner | `Server.handleRevokeMySessions`, after the change |
| `sessions_revoked_by_owner` (`scope: "restricted"`, `count`, `caller_ended`) | user | the owner | `userstore.Store.EndRestrictedSessions`, in its transaction, when it ended a session |
| `connections_revoked` (reason `owner_factor_change`) | user | the owner | `end-unverified`'s transaction, when `disconnect_apps` is true and at least one connection was deleted |
| `connections_revoked` (reason `owner_sign_out`) | user | the owner | the transaction in `endSessionsAndConnections`, when `disconnect_apps` is true and at least one connection was deleted |

Logout writes no audit entry. (src: backend/internal/server/handler_auth.go#Server.handleLogout)

## Security notes

- Revocation is immediate, because every request reads the row and the owner (ADR-0006). See [[adr-0006-sessions-are-server-rows]].
- The row is the only record of the session. A reader of the `sessions` table can act as any signed-in user, which is why [[adr-0012-jwt-key-stored-unencrypted]] and [[accepted-risks]] AR-03 treat the JWT key as a lesser secret than the rows.
- There is no idle timeout. A stolen cookie works for up to seven days unless the session is ended.
- The session cookie's `Secure` flag depends on `BASE_URL`. An instance on `http://` sends the cookie over plain HTTP.
- An OAuth client's token is valid for an hour after it is issued. Deleting the client, disabling its service user or rotating its secret refuses the token on the next request (rules 28 and 30).
- The pre-login session is created by anyone who calls a route that makes one (rule 7). The 10-minute lifetime bounds how many accumulate.
- A restricted session keeps reaching the allow-list (rule 38): it can read `GET /me`, end the owner's restricted sessions (its own included), spend the account's TOTP attempt budget on the verify route, spend the account's actor rate budget on the guest routes, and sign out. DESIGN.md lists these as accepted. A gap in the list gives a broken screen, not an open route.
- Connections are not sessions: a restriction does not reach an MCP connection approved earlier (spec: DESIGN.md, section "Restricted sessions and own factor changes").

## Tests that pin it

- `backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes`: the cookie flags, expiry and `Max-Age`.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad`: a disabled owner's session does not load.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ServiceUsersSessionDoesNotLoad`: a service account's session does not load.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_LifetimeIsUnaffectedByTransactionAge`: the lifetime is set by the database clock.
- `backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead`: a session minted after a recovery does not load.
- `backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins`: an API key header wins over a valid cookie.
- `backend/internal/server/handler_session_revocation_test.go#TestSessionFixation_IdRotatesOnPrivilegeChange`: the id changes on privilege change.
- `backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_EndsEverySessionIncludingThisOne`: sign-out everywhere ends the caller's session too.
- `backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion`: a rotated secret refuses the old token.
- `backend/internal/database/secretstore_test.go#TestResolveJWTSecret_AgainstRealStore_SurvivesRestart`: the generated key survives a restart.
- `backend/internal/server/handler_logout_fault_test.go#TestLogout_AReadFaultIs500AndExpiresTheCookie`: logout expires the cookie even when the row cannot be read.
- `backend/internal/server/handler_oidc_prelogin_session_test.go#TestOIDCLogin_AnonymousSessionIsShortLived`: the pre-login row and cookie live ten minutes.

## Rebuild checklist

- [ ] C1 tables listed and linked (`sessions`, `users`, `instance_secrets`, `oauth_clients`)
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit actions listed
- [ ] C7 UI pages named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked ([[adr-0006-sessions-are-server-rows]], [[adr-0007-security-epoch]], [[adr-0012-jwt-key-stored-unencrypted]])
- [ ] C10 open questions flagged
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] Feature-specific: the cookie attributes; the 7-day, 10-minute, 5-minute and 15-minute lifetimes; the `GetSession` predicate; the sign-out routes; the one-hour JWT claims and checks; the signing-key derivation and the example-secret rule; the re-mint transaction; `ProvedWith`, `Restricted` at load, the 21-entry allow-list and `end-unverified`.

## Open questions

The items that no test pins are marked with a callout in Rules (rule 5) and Edge cases (edge case 12).

> [!question] The comment on `PreLoginWindow` in `backend/internal/domain/auth/session.go` says: "PreLoginWindow is how long a session that belongs to nobody yet (the OIDC state, a passkey challenge) lives. GET /auth/oidc/login is anonymous and writes one per hit, so it must not get the full session lifetime; it only has to outlast one trip to the identity provider." The code stages a passkey challenge only for a session with a user: `handlePasskeyLoginStart` and `handlePasskeyLoginFinish` each begin `if a == nil || a.UserID == uuid.Nil { Error(w, http.StatusUnauthorized, "unauthorized", "sign in with your password first"); return }`, and the registration routes go through `requireFactorOrFirstEnrolment`, which begins `if a == nil || a.UserID == uuid.Nil { Error(w, http.StatusUnauthorized, "unauthorized", "sign in first"); return false }`. The comment names a passkey challenge as a pre-login session; the code writes none. (src: backend/internal/domain/auth/session.go#PreLoginWindow) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginStart) (src: backend/internal/server/handler_passkeys.go#Server.requireFactorOrFirstEnrolment)

> [!question] DESIGN.md, section "Rate limits and client addresses (C-05)" (the "New limits" item), says: "**New limits:** `GET` and `POST /auth/verify-email` (per address), and `POST /me/reauth` (the change-password budget, above). **Not** `GET /auth/oidc/login`: it is every OIDC user's sign-in, and behind a NAT or a proxy without `TRUSTED_PROXIES` a per-address limit of ten a minute would refuse an organisation's ordinary sign-ins. What that route costs is a pre-login session row, so it bounds the row instead: a visitor whose browser already holds a pre-login session reuses it (new state, nonce and verifier in the same row) rather than getting another, and pre-login rows past their ten minutes are deleted by the existing session sweep." The code re-mints the session (rule 13), and the comment in `TestOIDCLogin_ReusesTheVisitorsSession` says: "The row is rotated (writeSession deletes the old one and mints a new id), so each call carries the cookie the last one answered with: one browser, one row, however often it starts a sign-in." DESIGN says the state goes into the same row; the code deletes that row and writes a new one under a new id. (src: backend/internal/server/handler_auth.go#Server.mintSession) (test: backend/internal/server/handler_oidc_prelogin_rows_test.go#TestOIDCLogin_ReusesTheVisitorsSession)

