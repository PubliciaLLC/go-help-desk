---
title: "ADR-0006: Browser sessions are rows in Postgres, not self-contained tokens"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/queries/sessions.sql
  - backend/internal/middleware/auth.go
  - backend/internal/domain/auth/session.go
  - backend/internal/server/handler_auth.go
  - backend/cmd/server/main.go
design_sections:
  - Authentication Methods
migrations: ["000020"]
openapi_tags: []
aliases: [ADR-0006, sessions are rows]
---
# ADR-0006: Browser sessions are rows in Postgres, not self-contained tokens

- **Decision status:** Proposed
- **Date:** 2026-09-13 (the decision first appears in source in commit f80295b1, "feat(auth): server-side sessions so they can be revoked (#106) (#125)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. DESIGN gives the reason and names no owner ruling.

## Context

A browser signs in to the help desk and then sends a cookie on every request. The question is what the cookie carries. A self-contained cookie or a signed token can be checked without a database read, but it cannot be revoked before it expires. DESIGN states the requirement directly: sessions are rows because only a stored session can be revoked, and logout, a password change, an MFA reset, a role change, a disable and a delete must take effect on the next request. (spec: DESIGN.md, section "Authentication Methods")

The first commit that makes sessions stored rows is f80295b1 (#106). The database table is created in migration `000020` (`000020_sessions.up.sql`). (src: backend/internal/database/migrations/000020_sessions.up.sql:1)

See also [[saml-admin-relink]] for the administrator relink of a new SAML NameID.

## Decision

The browser holds an HttpOnly cookie whose value is a signed, opaque session id. The session itself is a row in the `sessions` table. The database computes the expiry from the lifetime the server sends, so the expiry does not depend on the application host's clock. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)

On each request, the session read loads the row and joins its owner. A session loads only when it has not expired, and either it has no owner yet, or its owner is not disabled, not deleted, not a service account, and the row's `account_epoch` equals the owner's `session_epoch` (the epoch is ADR-0007). A session with no owner yet loads with no join check. (src: backend/queries/sessions.sql:1) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New)

A request that carries an `Authorization` header that begins `ApiKey ` or `Bearer ` (the scheme and the trailing space; the match is exact and case-sensitive) is never authenticated by the cookie. A credential in that header that names nothing (an unknown key, a client that is gone) authenticates nobody and does not fall back to the session. A fault while looking the credential up is a different thing: the API key and OAuth client lookups return `found` apart from `err`, and a fault answers 500 `internal_error`, so an outage cannot look like a revoked credential. Any other scheme leaves the session in place. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#APIKeyAuthFunc) (src: backend/internal/middleware/auth.go#OAuthClientLookupFunc)

A session that holds no user is not a sign-in. The OIDC login state, a passkey challenge and a parked SAML relink all live in such a session for up to ten minutes. `SessionAuth` passes the request on with no actor, so the route's own 401 answers, and not as an actor with no role, which would be a 403 "insufficient permissions". `POST /api/v1/auth/local/mfa/verify` makes the same refusal for an actor with a nil user id: 401 `unauthorized`. (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_ASessionWithoutAUserIsNoActor) (test: backend/internal/server/handler_oidc_prelogin_session_test.go#TestMFAVerify_PreLoginSessionIsUnauthorized) (test: backend/internal/server/sso_oidc_decisions_test.go#TestOIDCPreLoginSession_AnswersUnauthorized)

A session row that cannot be read is a fault and not a signed-out browser. `Store.New` treats only `sql.ErrNoRows` as a fresh session (the normal result after a revoke or an expiry); any other read error comes back as an error, and `SessionAuth` answers it 500 `internal_error` and logs it, so the person is not sent to sign in over a database outage. The one exception is `POST /api/v1/auth/local/logout` (`middleware.LogoutPath`), which is let through so the handler can still expire the cookie. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#LogoutPath) (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError) (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_ReadFaultPassesOnlyPOSTLogout)

Logout always expires the cookie. `Store.Save` with a negative `MaxAge` deletes the row, sets the expiring cookie whatever happened to the row, and then returns the delete error if there was one; `handleLogout` answers a row it could not read or delete as 500 `internal_error`, not 204, because the server may still hold the session. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/internal/server/handler_auth.go#Server.handleLogout) (test: backend/internal/database/sessionstore/logout_fault_test.go#TestSave_ADeleteThatFailsStillClearsTheCookie) (test: backend/internal/server/handler_logout_fault_test.go#TestLogout_ADeleteFaultIs500AndClearsTheCookie)

The session id is 32 random bytes, unpadded base64url, and the cookie carries it encoded by gorilla's `securecookie` with the configured hash and block keys. The cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` when `auth.SecureCookies(BaseURL)` says so. A cookie that does not decode, an unknown id or an expired row, and a stored payload that does not decode, each load as a new, empty session. (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID) (src: backend/internal/database/sessionstore/sessionstore.go#Store.cookie) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/cmd/server/main.go#run)

The session id changes when a person signs in and whenever privilege changes. The old row and the new one are written in one transaction: `Store.Rotate` takes the account's row FOR KEY SHARE, deletes the old row, and inserts the new row under a new id. It returns false, and writes no cookie, when the old row is already gone (the session ended while the request was in flight). (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) `Server.mintSession` refuses that case with `errSessionEnded` and writes nothing. (src: backend/internal/server/handler_auth.go#Server.mintSession)

Lifetimes:

- A signed-in session ends 7 days (`auth.SessionLifetime`) after its sign-in; a re-mint keeps that end. There is no idle timeout: the comment in `main` says refreshing it would mean re-saving on every request. (src: backend/cmd/server/main.go#run)
- A session that belongs to nobody yet, such as the OIDC state or a passkey challenge, lives 10 minutes (`PreLoginWindow`). (src: backend/internal/domain/auth/session.go#PreLoginWindow)
- A SAML relink an administrator must confirm with their password waits `SAMLRelinkWindow`, which is `PreLoginWindow` plus `MFAEnrolWindow` (25 minutes). The pending relink is kept as a string under the key `saml_relink` in a new pre-login session of that browser, not in a field of the session data; the next single sign-on sign-in deletes it. The pre-login row itself lives `PreLoginWindow`; the value survives the password sign-in because the session store carries the separate key through the re-mint, and `Until` bounds it at 25 minutes. (src: backend/internal/server/handler_saml_relink.go#Server.promptSAMLRelink) (src: backend/internal/domain/auth/session.go#SAMLRelinkWindow) (src: backend/internal/server/handler_saml_relink.go#Server.parkSAMLRelink) (src: backend/internal/server/handler_auth.go#Server.signInSSO)
- A half-signed-in session, waiting for a second factor, ends with its pending deadline: 5 minutes for a code, 15 minutes for enrolment. (src: backend/internal/domain/auth/session.go#MFACodeWindow) (src: backend/internal/domain/auth/session.go#MFAEnrolWindow)

## Consequences

- Revocation is immediate. Ending a person's sessions deletes their rows, and the next request finds nothing. The epoch in ADR-0007 closes the cases where a row is written after a delete.
- Every authenticated request costs one database read. The owner join in that read adds no round trip: the `GetSession` comment says the join "costs no extra round trip, since the session lookup already queries the database on every authenticated request". (src: backend/queries/sessions.sql:1)
- The session payload is stored in the `sessions` table. DESIGN treats a reader of that table as able to act as any signed-in user, which is why it counts session rows as more sensitive than the stored JWT signing key. (spec: DESIGN.md, section "Authentication Methods") The session id in the cookie is signed, and the row is keyed by that id. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)
- Any replica that reads the database loads the same session, because the session state is the row and not the process.

`TestRun_StartEffects` reads the 7-day lifetime back from the cookie and the stored session.

> [!question] No test in this note's test list pins the 10-minute pre-login lifetime. The value is cited from `domain/auth/session.go`, and no test reads it back.

## Since then

The factor fingerprint that `GetSession` returns for a TOTP account is now the `users.mfa_fp` column. Each write of a new secret computes the column in Go, from the plaintext secret, in the same statement that stores the sealed secret (#729, [[adr-0031-secrets-sealed-under-session-secret]]). Migration 000078 filled it once, in SQL, for the secrets that existed. The query no longer hashes the secret in SQL. The session's decision and its lookup rules are unchanged. (src: backend/queries/sessions.sql:1) (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:18) (test: backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo)

## Alternatives rejected

1. Self-contained cookies. Rejected because such a session cannot be revoked before it expires. (spec: DESIGN.md, section "Authentication Methods") DESIGN does not name a JWT session; the note's reading is that a signed JWT session is the same kind of cookie.

The OAuth client-credentials JWT is a different credential. It keeps a JWT shape, and it is covered in ADR-0012. (spec: DESIGN.md, section "Authentication Methods")

## Code that enforces it

- `Store.New`: loads the row from the cookie's id, through `GetSession`, decodes the payload, and takes the role and the epoch from the database. It also recomputes `CleanupOnly` (the restricted flag) from the factors the account holds on that load, and never trusts the stored value. `Store.Get` only returns gorilla's per-request cache and calls `Store.New` on a miss. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Get)
- `Store.Save`: upserts the row and writes the signed cookie; with a negative `MaxAge` it deletes the row and always expires the cookie. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)
- `GetSession` query: the only read path, with the owner join, the expiry check and the epoch check. (src: backend/queries/sessions.sql:1)
- `SessionAuth`: reads the cookie, refuses to read it when an explicit credential is present, answers a read fault 500 (except logout), deletes a half-signed-in session past its deadline, and builds the actor from the session payload. (src: backend/internal/middleware/auth.go#SessionAuth)
- `hasExplicitCredential`: reports whether the request has an API key or bearer header. (src: backend/internal/middleware/auth.go#hasExplicitCredential)
- `Store.Rotate`: deletes the old row and writes the new one under a new id, in one transaction. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate)
- `Server.mintSession`: hands the id change to `Store.Rotate` and refuses a session whose row has already ended. (src: backend/internal/server/handler_auth.go#Server.mintSession)

## Tests that pin it

- (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad): a disabled owner's session does not load.
- (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SoftDeletedUsersSessionDoesNotLoad): a deleted owner's session does not load.
- (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ServiceUsersSessionDoesNotLoad): a service account's session does not load.
- (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SessionWithoutAUserSaves): a session with no owner saves, which the OIDC and passkey flows need.
- (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins): an API key header wins over a valid cookie.
- (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderDoesNotReadTheSession): a request with a key header does not read the session.
- (test: backend/internal/server/handler_session_revocation_test.go#TestSessionFixation_IdRotatesOnPrivilegeChange): the id changes on privilege change.
- (test: backend/internal/server/handler_session_revocation_test.go#TestSessionRevocation): revocation takes effect on the next request.
- (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError): a read fault is an error and not a fresh session.
- (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_ANotFoundRowIsStillAFreshSession): a missing row is still a fresh session.
- (test: backend/internal/middleware/credential_fault_test.go#TestSessionAuth_AStoreFaultIs500): a session store fault answers 500.

## Do not "fix"

- Do not replace the session row with a signed cookie, even to save the database read on each request. That removes the only way to revoke a session before it expires.
- Do not let the cookie carry the role or the owner. The role comes from the database on each request (see the `GetSession` comment about role).
- Do not read the session when an `ApiKey` or `Bearer` header is present. `SessionAuth` steps aside for those headers (src: backend/internal/middleware/auth.go#SessionAuth).

## What would reverse it

A decision to accept that a stolen session cannot be revoked before it expires, in exchange for stateless checks. That would be a new ADR, and it would need a different answer to every revocation case in DESIGN's "Authentication Methods" and "Connections die with the owner's authority" sections.

## Sources

- (spec: DESIGN.md, section "Authentication Methods")
- (src: backend/queries/sessions.sql:1)
- (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)
- (src: backend/internal/middleware/auth.go#SessionAuth)
- (src: backend/internal/server/handler_auth.go#Server.mintSession)
- (src: backend/cmd/server/main.go#run)
- (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad)
- Introducing commit f80295b1 (2026-09-13), cited for the date only.
