---
title: Sessions and JWT recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Sessions and JWT recheck review

Second-pass accuracy review of [[sessions-and-jwt]] at the pinned commit, after the fixes asked for by the first review ([[sessions-and-jwt-review]], PASS WITH FIXES). Reviewer: Fable. Zero-tolerance note (authentication). Each first-round finding was traced again in the code, and a new sample of 24 claims was drawn, weighted to the changed text (rules 17, 23 and 31 and the first diagram). No Go test was run; code was read. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 24 claims checked: 23 true, 0 wrong, 1 imprecise, 0 unverifiable. All five first-round fixes are applied and true. One sentence of rule 23 (how the client authenticates) is looser than the code; it is one line to fix.

Paths below are under `backend/` unless shown in full.

## First-round findings, re-verified

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 23, the claims and the response | IMPRECISE | `cid`, `scopes`, `sv` (omitted when empty), `sub`, `iat`, `exp`; body `access_token`, `token_type`, `expires_in`, `scope` | FIXED, TRUE | `internal/domain/auth/oauth.go#Claims`: `sv,omitempty`; `IssueAccessToken`: `Subject: client.ID.String()`, `IssuedAt`, `ExpiresAt: now.Add(accessTokenTTL)`; `SecretVersion` returns `""` for a hash shorter than 16. `internal/server/handler_oauth_token.go#Server.grantClientCredentials`: the four-key map, `expires_in: 3600`, `strings.Join(scopes, " ")` |
| Rule 31, which base64 | IMPRECISE | `base64.RawStdEncoding`, no padding | FIXED, TRUE | `internal/domain/auth/jwtsecret.go#ResolveJWTSecret`: `base64.RawStdEncoding.EncodeToString(storedKey)`; `len(env) >= 32`; `InsertIfAbsent(ctx, "jwt_signing", key)` then `Get` |
| First diagram, no direct way into `SignedIn` | IMPRECISE | `[*] --> SignedIn` and `PreLogin --> SignedIn` added | FIXED, TRUE | `handler_auth.go#Server.handleLocalLogin`: `MFAPassed: owed.Passed()`; `signInSSO`: `MFAPassed: true` |
| Rule 17, the epoch and the 204 | gap | Both branches add one to `session_epoch` in `EndSessionsOfUser`; the route answers 204 | FIXED, TRUE | `internal/database/sessionstore/sessionstore.go#Store.EndForUser` runs `EndSessionsOfUser`; `internal/database/connectionstore/store.go:462` runs the same query for the ticked box; `queries/oauth_connections.sql:225`: `UPDATE users SET session_epoch = session_epoch + 1` and the `DELETE FROM sessions` in one statement. `internal/server/handler_me_sessions.go#Server.handleRevokeMySessions` ends with `StatusNoContent` |
| Open questions, the S1 paragraph | to remove | removed; four questions remain | FIXED | |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | "The request can be form-encoded or JSON, and client authentication is by HTTP Basic or by the body." (rule 23) | IMPRECISE | `handler_oauth_token.go#readTokenRequest`: HTTP Basic is read on the form branch only (`readBasic`); the JSON branch never reads the `Authorization` header, on purpose (a proxy's own Basic header must not break a 1.2 client). On a form, a secret in both the header and the body is `400 invalid_request`, and so is a body `client_id` that differs from the header's. Any other media type is `415`. See required fix 1 |
| 2 | Only `client_credentials` is accepted | TRUE | `handleOAuthToken`: `400 unsupported_grant_type` otherwise |
| 3 | Unknown client and wrong secret both answer `401 invalid_client`; a store fault is not a 401 (rule 24) | TRUE | `grantClientCredentials`: `auth.ErrNotFound` and the failed `subtle.ConstantTimeCompare` both call `refuse(401, "invalid_client", ...)`; other errors go to `handleError` |
| 4 | A switched-off client is refused after the secret matches (rule 25) | TRUE | `!u.IsActive() \|\| !u.ServiceAccount` follows the compare |
| 5 | `400 invalid_scope`, the scope capped at 100 bytes; no `scope` means all of the client's (rule 26) | TRUE | `sc[:100] + "..."`; `scopes := client.Scopes` |
| 6 | The `last_used` stamp is best effort (rule 27) | TRUE | `TouchOAuthClient` failure is `slog.WarnContext` only |
| 7 | A bearer token needs a good signature, a client that exists, an active service user, and an equal `sv` when it carries one; a refusal leaves no actor (rule 28) | TRUE | `internal/middleware/auth.go#BearerAuth`: each failure is `next.ServeHTTP(w, r)` with no actor; `claims.SecretVersion != "" && claims.SecretVersion != auth.SecretVersion(c)` |
| 8 | The bearer actor: the service user's id and stored role, `MFAPassed` true, `Machine` true, the claim's scopes (rule 29) | TRUE | the `Actor` literal in `BearerAuth` |
| 9 | A sign-out everywhere with the box ticked that fails answers `500 apps_not_disconnected` with nothing ended; it writes `sessions_revoked_by_owner` with the owner as actor (rule 17, events table) | TRUE | `handleRevokeMySessions` |
| 10 | The load predicate (rule 10) | TRUE | `queries/sessions.sql:1`: `s.expires_at > clock_timestamp()` and `(s.user_id IS NULL OR (u.disabled = FALSE AND u.deleted_at IS NULL AND u.service_account = FALSE AND s.account_epoch = u.session_epoch))` |
| 11 | An expired pending session: `SessionAuth` deletes the row, expires the cookie and carries on with no actor (rule 9) | TRUE | `SessionAuth`: `sd.PendingExpired(time.Now())`, `MaxAge: -1`, `store.Save`, `next.ServeHTTP` |
| 12 | `ApiKey ` and `Bearer ` headers switch the cookie off (rule 14) | TRUE | `hasExplicitCredential` |
| 13 | Minting deletes the incoming row and writes under a new id (rule 13) | TRUE | `handler_auth.go#Server.mintSession`: `s.sessions.Delete`, `session.ID = ""` |
| 14 | A pre-login session gets 10 minutes on the cookie and the row (rule 7) | TRUE | `mintSession`: `opts.MaxAge = int(auth.PreLoginWindow.Seconds())` for `sd.UserID == uuid.Nil`; `PreLoginWindow = 10 * time.Minute` |
| 15 | A half-signed-in session's lifetime is its deadline, rounded up to whole seconds (rule 8) | TRUE | `max(1, int(math.Ceil(time.Until(sd.PendingUntil).Seconds())))` |
| 16 | 7 days, `HttpOnly`, `SameSite=Lax`, `Secure` from `BASE_URL` (rules 4, 5) | TRUE | `cmd/server/main.go`: `MaxAge: 86400 * 7`, `HttpOnly: true`, `SameSite: http.SameSiteLaxMode`, `Secure: auth.SecureCookies(cfg.BaseURL)` |
| 17 | The hourly sweep (rule 22) | TRUE | `main.go`: `time.NewTicker(time.Hour)`, `sessionStore.DeleteExpired` |
| 18 | An example secret is discarded and treated as unset (rule 32) | TRUE | `cmd/server/jwtsecret.go#resolveJWTSecret`: `config.IsExampleSecret(env)` sets `env = ""` and `discarded = true` |
| 19 | `DisableUserUnlessLastAdmin` is at `queries/users.sql:287` (rule 11) | TRUE | the name is on that line |
| 20 | Data table: `sessions.account_epoch` exists | TRUE | `internal/database/migrations/000076_mcp_connections.up.sql:116`: `ALTER TABLE sessions ADD COLUMN account_epoch BIGINT NOT NULL DEFAULT 0` |
| 21 | Enrolling a factor never sets `ProvedAt` (rule 20) | TRUE | `afterTOTPEnrol` returns `afterTOTPFields`, which carries `prev.ProvedAt`; `markPasskeyRegistrationSatisfiesMFA` does not touch it |
| 22 | Security note: deleting the client, disabling its service user or rotating its secret refuses the token on the next request | TRUE | new sample 7 |
| 23 | Open question: a pre-login session reaches `handleMFAVerify` with a nil user id | TRUE (real) | `SessionAuth` builds an actor for a session with no user (`PendingExpired` is false for `uuid.Nil`); `handleMFAVerify` tests only `a == nil` |
| 24 | First diagram, the new edges and the old labels | TRUE | first-round table; new samples 14 to 16 |

## Gaps a rebuilder would still have to guess

1. `BearerAuth` does nothing when an actor is already set (first-round gap 5). Not stated.
2. A 401 from the token route carries `WWW-Authenticate: Basic realm="go-help-desk"` when the client used Basic (first-round gap 6). Not stated.
3. The token response carries `Cache-Control: no-store` and `Pragma: no-cache`. Not stated.
4. Rule 3 says "32 characters"; the test is on bytes (`len`). Noted in the first review; unchanged.

## Diagram check

- Session state diagram: correct now.
- Token sequence: correct.

## Required fixes

1. Rule 23, old text: "The request can be form-encoded or JSON, and client authentication is by HTTP Basic or by the body." New text: "The request is `application/x-www-form-urlencoded` or `application/json`; any other media type answers `415`. On a form the client authenticates by HTTP Basic or by `client_id` and `client_secret` in the body, never both (`400 invalid_request`). On JSON the credentials are in the body and the `Authorization` header is not read." Cite `handler_oauth_token.go#readTokenRequest` and `#readBasic`.
2. Add gaps 1 to 3 to rules 23 and 28.

## What I could not check

- No test was run.
- The warning log for a discarded example secret (rule 32) and `config.IsExampleSecret` were not re-read; the first review traced them.
- The frontend files named under UI were not opened.
