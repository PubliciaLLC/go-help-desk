---
title: Sessions and JWT review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Sessions and JWT review

Accuracy review of [[sessions-and-jwt]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication): all 34 numbered rules were read against the code, with four of the seven edge cases, both diagrams, the tables and the open questions. No Go test was run this round; test bodies were read where a claim rested on one. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 46 claims checked: 43 true, 0 wrong, 3 imprecise, 0 unverifiable. The writer's riskiest claims hold: the `GetSession` predicate (rule 10), the re-enable behaviour (rule 11), the 7-day and 10-minute lifetimes (rules 5 and 7) and the claim names (rule 23, with an omission). The note does not describe the unmerged S1 restricted-session work as existing; its last open question names it as planned, and that paragraph should still be removed (see required fixes).

Paths below are under `backend/` unless shown in full.

## Imprecise claims

| # | Claim in the note | Evidence | Fix |
|---|---|---|---|
| Rule 23 | "The token carries `cid` ..., `scopes`, `sv` ... and `sub` (the client's row id)." | `internal/domain/auth/oauth.go#IssueAccessToken` also sets `iat` (now) and `exp` (now plus `accessTokenTTL`). `sv` is `omitempty` and is empty when the stored hash is shorter than 16 characters (`SecretVersion`). The 200 body is `access_token`, `token_type: "Bearer"`, `expires_in: 3600`, `scope` (space-joined). | "The token carries `cid`, `scopes`, `sv` (omitted when empty), `sub`, `iat` and `exp`." Add the response body. |
| Rule 31 | "the base64 text of the stored bytes is used as the HMAC key" | `internal/domain/auth/jwtsecret.go#ResolveJWTSecret` returns `base64.RawStdEncoding.EncodeToString(storedKey)`: the standard alphabet with no padding. A rebuilder who pads, or uses the URL alphabet, derives a different key from the same stored row and refuses every token an existing instance issued. | "the unpadded standard-alphabet base64 text (`base64.RawStdEncoding`) of the stored bytes" |
| Flows, first diagram | `[*] --> HalfSignedIn: password accepted` and `PreLogin --> HalfSignedIn: sign-in` are the only ways into a user session | A sign-in that owes nothing goes straight to a fully signed-in session (`handler_auth.go#Server.handleLocalLogin`: `MFAPassed: owed.Passed()`; `signInSSO`: `MFAPassed: true`). The diagram shows no edge into `SignedIn` except through `HalfSignedIn`. | Add `[*] --> SignedIn: sign-in that owes no second factor` and `PreLogin --> SignedIn: SSO sign-in`. |

## Claims table: rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `internal/database/sessionstore/sessionstore.go`: `sessionIDBytes = 32`, `base64.RawURLEncoding`; `UpsertSession` stores the id as `sessions.id` |
| 2 | TRUE | `internal/domain/auth/session.go`: `SessionName = "ghd_session"`; `sessionkeys.go#DeriveSessionKeys`: HKDF-SHA-256, labels `ghd session hmac v1` and `ghd session encrypt v1`, 32 bytes each; `securecookie.EncodeMulti` of the id |
| 3 | TRUE | `len(secret) < 32` returns `ErrSessionSecretTooShort`; the test is on bytes (`len`), which the note calls characters, as the error text does |
| 4 | TRUE | `cmd/server/main.go`: `Path: "/"`, `HttpOnly: true`, `SameSite: http.SameSiteLaxMode`, `Secure: auth.SecureCookies(cfg.BaseURL)`; `Store.cookie` sets `Expires` for a positive and a negative `Max-Age` |
| 5 | TRUE | `MaxAge: 86400 * 7` in `main.go`; `Store.Save` is the only writer of `expires_at` and a read does not call it |
| 6 | TRUE | `queries/sessions.sql:52` (`UpsertSession`): `clock_timestamp() + make_interval(secs => ...)` |
| 7 | TRUE | `PreLoginWindow = 10 * time.Minute`; `mintSession` sets `opts.MaxAge` for `sd.UserID == uuid.Nil`; `Save` uses the same value for the row and the cookie |
| 8 | TRUE | `MFACodeWindow = 5 * time.Minute`, `MFAEnrolWindow = 15 * time.Minute`; `PendingDeadline(now, owed.Enrol \|\| owed.PasskeyEnrol)`; `mintSession` rounds up with `math.Ceil`, minimum 1 |
| 9 | TRUE | `SessionData.PendingExpired`; `middleware/auth.go#SessionAuth` saves with `MaxAge: -1` and continues with no actor |
| 10 | TRUE | `queries/sessions.sql:1`: `expires_at > clock_timestamp()` and `(user_id IS NULL OR (disabled = FALSE AND deleted_at IS NULL AND service_account = FALSE AND account_epoch = session_epoch))`, one `LEFT JOIN` |
| 11 | TRUE | `sessionstore_test.go#TestStore_ReEnabledUsersSessionLoadsAgain` calls the plain `q.DisableUser` and `q.EnableUser` (`queries/users.sql:75` and `:78`, neither touches sessions or the epoch); `DisableUserUnlessLastAdmin` (`queries/users.sql:287`) sets `session_epoch = session_epoch + 1` and deletes the sessions in one statement |
| 12 | TRUE | `Store.New` overwrites `sd.Role` with `row.UserRole` and `sd.Epoch` with `row.Session.AccountEpoch` |
| 13 | TRUE | `handler_auth.go#Server.mintSession`: `s.sessions.Delete`, `session.ID = ""`, `Save` |
| 14 | TRUE | `hasExplicitCredential`: prefix `ApiKey ` or `Bearer ` |
| 15 | TRUE | `Store.New` returns the new session on a cookie error, a decode error, a `GetSession` miss and a gob decode error |
| 16 | TRUE | `handleLogout`: `MaxAge: -1`, `Save`, 204; the route has no middleware in `authRouter` |
| 17 | TRUE | `handler_me_sessions.go#Server.handleRevokeMySessions`: `decodeOptionalJSON`, `endSessionsAndConnections` or `EndForUser`, `500 apps_not_disconnected`, `sessions_revoked_by_owner`, cookie expired, 204 |
| 18 | TRUE | `routes.go#Server.meRouter`: the route is in the `DenyMachineCredentials` group, inside `r.Use(authmw.RequireMFA)` |
| 19 | TRUE | the `account_epoch = session_epoch` comparison in `GetSession` |
| 20 | TRUE | `RecentAuthWindow = 15 * time.Minute`, `ProofClockSkew = time.Minute`; `middleware/reauth.go#RecentAuth` refuses a zero `ProvedAt` and an age below minus the skew |
| 21 | TRUE | gob of `session.Values`; `userIDFrom` |
| 22 | TRUE | `main.go`: a `time.Hour` ticker calls `sessionStore.DeleteExpired` |
| 23 | IMPRECISE | see above. HS256, one hour (`accessTokenTTL = time.Hour`), `cid`, `scopes`, `sv`, `sub` are right |
| 24 | TRUE | `handler_oauth_token.go#Server.grantClientCredentials`: `auth.HashToken`, `subtle.ConstantTimeCompare`, `invalid_client` for both, store error to `handleError` |
| 25 | TRUE | `!u.IsActive() \|\| !u.ServiceAccount` after the compare; message "this client is switched off" |
| 26 | TRUE | `invalid_scope`, `sc[:100] + "..."`, default `client.Scopes` |
| 27 | TRUE | `TouchOAuthClient` failure is logged at warn |
| 28 | TRUE | `middleware/auth.go#BearerAuth`; `VerifyAccessToken` accepts any HMAC method and the library checks `exp` |
| 29 | TRUE | the `Actor` built in `BearerAuth` (it also carries `ClientID` and `OAuthClientRowID`) |
| 30 | TRUE | `SecretVersion` is the first 16 characters of the stored hash |
| 31 | IMPRECISE | see above. `len(env) >= 32`, `InsertIfAbsent(ctx, "jwt_signing", key)`, read back: right |
| 32 | TRUE | `cmd/server/jwtsecret.go#resolveJWTSecret`; `main.go` logs one `slog.Warn` when `discarded` |
| 33 | TRUE | no writer of `jwt_signing` other than `InsertIfAbsent` |
| 34 | TRUE | `middleware/connection.go#ConnectionAuth` exists and is separate |

## Edge cases checked

| # | Verdict | Evidence |
|---|---|---|
| 2 | TRUE | `DisableUserUnlessLastAdmin` bumps the epoch; `GetSession` refuses the old epoch |
| 4, 5 | TRUE | `BearerAuth`: a lookup error or an `sv` mismatch passes on with no actor |
| 7 | TRUE | `EndSessionsOfUser` deletes the caller's row; the cookie names a row that is gone |

Edge cases 1, 3 and 6 were not traced to their tests; the rules they restate (10, 9, 19) are true.

## Other claims checked

| Claim | Verdict | Evidence |
|---|---|---|
| Events: `connections_revoked` (reason `owner_sign_out`), actor the owner | TRUE | `connection.ReasonOwnerSignOut = "owner_sign_out"`; `endSessionsAndConnections(ctx, &a.UserID, ...)` |
| Interfaces: `logout`, `revokeMySessions`, `oauthToken` | TRUE | `docs/api/openapi.yaml` |
| Open question: the route comment and `RequireMFA` | TRUE (real) | the comment "a session that cannot prove itself must still be able to leave" sits on a route inside the `RequireMFA` group |
| Open question: `handleMFAVerify` and a session with no user | TRUE (real) | the handler checks `a == nil` and not `a.UserID == uuid.Nil`; `SessionAuth` builds an actor for a pre-login session |
| Open question on S1 | TRUE as to fact | `git branch`: `feat/s1-factor-changes` is at `e732b69b`; no `ProvedWith` in the tree |

## Gap list (what a rebuilder would have to guess)

1. **Sign-out everywhere raises the security epoch.** Both branches end sessions through a statement that adds one to `users.session_epoch` (`queries/oauth_connections.sql` `EndSessionsOfUser`; `sessionstore.go#Store.EndForUser`). Rule 17 says "ends every session" and rule 19 sends the reader to the ADR for the list. The rule should say it, because a rebuilder who only deletes rows leaves the in-flight re-mint window open.
2. **`POST /me/sessions/revoke` answers 204.** Not stated.
3. **Token response body and the `iat` and `exp` claims** (see rule 23).
4. **Which base64** (see rule 31).
5. **`BearerAuth` does nothing when an actor is already set**, so a session wins over a bearer header only in the sense rule 14 gives (the cookie is not read when the header is present). The first is not stated.
6. **Basic-auth challenge on a 401 from the token route** (`challengeBasic` when the client used Basic). Not stated.

## Diagram check

- Session state diagram: imprecise, see above. The 7-day, 10-minute, 5-minute and 15-minute labels are right.
- Token sequence: correct. `GetWithUser` at issue and at use, the compare, the scope subset, `sv`, the active and service-account checks are all in the code in that order.

## Required fixes

1. Rule 23: add `iat`, `exp`, the `omitempty` on `sv` and the response body.
2. Rule 31: name the encoding (`base64.RawStdEncoding`, no padding).
3. First diagram: add the direct edges into `SignedIn`.
4. Rule 17: say the statement adds one to `session_epoch`, and that the answer is 204.
5. Open questions, last paragraph (S1): remove it. It is true that the S1 work is not at the pinned commit, and the note rightly describes none of it. But the paragraph cites a programme file outside the repository and a local branch name, which a vault reader cannot open, and the writing standard rules out statements about planned work beyond DESIGN.md's versioning table. Nothing in the note depends on it.

## What I could not check

- No test was run.
- The tests cited for rules 1, 4, 6, 15, 16, 21 and 22 were not opened; those rules were verified against the code.
- `adr-0012-jwt-key-stored-unencrypted` and `accepted-risks` AR-03 were not re-read for rule 33.
- The frontend files named under UI were not opened.
