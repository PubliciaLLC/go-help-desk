---
title: Local auth and passwords recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Local auth and passwords recheck review

Second-pass accuracy review of [[local-auth-and-passwords]] at the pinned commit, after the note failed the first review ([[local-auth-and-passwords-review]]). Reviewer: Fable. Zero-tolerance note (authentication). Every first-round finding was traced again in the code, not in the first review, and a new sample of 22 claims was drawn, weighted to the text the fixer added. No Go test was run (the shared database was in use); test bodies and code were read. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 30 claims checked: 29 true, 0 wrong, 1 imprecise, 0 unverifiable. Both first-round wrong claims (rules 30 and 33) are fixed and true. The four imprecise ones are fixed and true. The fixer introduced no wrong statement. One imprecision remains, in text the fixer added to rule 29 and repeated in rule 33: which session `RequireMFAOrPasswordChange` admits.

Paths below are under `backend/` unless shown in full.

## First-round findings, re-verified

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 30, the lost compare-and-set | WRONG | A changed hash answers `400 invalid_current_password`; an unchanged hash with a stale epoch answers `401 session_ended`; neither writes | FIXED, TRUE | `internal/database/userstore/userstore.go#Store.SetPasswordHash`: no row, then `GetByID`; `u.PasswordHash != from.VerifiedHash` returns `user.ErrCurrentPasswordChanged`, otherwise `user.ErrSessionStale`. `internal/server/handler_me.go#Server.handleChangePassword` maps the first to 400; `internal/server/respond.go#handleError` maps `user.ErrSessionStale` to `401 session_ended` |
| Rule 33, what clears the must-change flag | WRONG | Set by `UnlockUser`; cleared by `SetUserPasswordHash` and `RedeemPasswordResetToken`; not by `AdminSetPassword` or `RehashUserPassword`; a `> [!question]` was added | FIXED, TRUE | `queries/users.sql:87` sets `must_change_password = false`; `queries/password_reset.sql:46` is the `SET ... must_change_password = false` line; `queries/users.sql:735` (`AdminSetPassword`) sets `password_hash` and `session_epoch` only; `queries/users.sql:176` (`RehashUserPassword`) sets `password_hash` only; `queries/users.sql:160` is `must_change_password = true` inside `UnlockUser` |
| Rule 14, the threshold and "without waiting" | IMPRECISE | Count at least the budget; with a budget of 3, attempts 1 to 3 answer 401 with no wait and attempt 4 waits then answers 429; nobody waits more than twice the delay | FIXED, TRUE | `internal/ratelimit/ratelimit.go#Limiter.Exceeded`: `n >= l.limit`; `Limiter.TakeWithLimit`: `Allowed: c.N <= limit`. `internal/ratelimit/tarpit.go#Limiter.Tarpit`: returns at once when `l.limit <= 0 \|\| delay <= 0`; one timer of `delay` to get the turn, a second of `delay` to hold it; both selects return on `ctx.Done()` |
| Rule 25, the reset order | IMPRECISE | Seven numbered steps; `Store.Redeem` as one retried transaction of statement, sweep and entry; the four account conditions | FIXED, TRUE | `internal/server/handler_password_reset.go#Server.handleResetPassword`: `s.passwordReset == nil` answers 503, then `allowOrRefuse(... "reset-password:"+ClientAddr)`, then `decodeJSON`. `internal/domain/passwordreset/service.go#Service.Reset`: `ValidatePassword`, `IsLive`, `HashPassword`, `Redeem`. `internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem`: `dbretry.Do` around `database.InTx`; `RedeemPasswordResetToken`, `DeleteUserConnections`, the entry when `row.ConnectionsRevoked + swept > 0`. `queries/password_reset.sql:49` to `:52`: the four conditions |
| Rule 39, setup | IMPRECISE | The three optional body fields, the conditional category, the name `General`, three settings | FIXED, TRUE | `internal/database/setupstore/setupstore.go#Store.Run`: `AnyCategoryExists`, `DefaultCategoryName = "General"`, and a map of three keys. The first review said two settings; the code writes three (`update_check_enabled`, `post_upgrade_130_seen`, `mcp_connections_enabled`), and the note follows the code |
| Concepts, "See rule 30" | IMPRECISE | "See rule 33" | FIXED | |
| Events table, two missing rows | gap | `connections_revoked` with reason `owner_password` (actor the owner) and reason `unlocked` (no actor) | FIXED, TRUE | `SetPasswordHash` calls `lifecycleWrite(ctx, id, &id, user.ConnReasonOwnerPassword, ...)`; `cmd/server/unlock.go#unlock` calls `ClearFactors(ctx, u.ID, nil, user.ConnReasonUnlocked)`; the constants are `"owner_password"` and `"unlocked"` |
| Edge case 6, the second sentence had no source | gap | cites `queries/password_reset.sql:15` | FIXED, TRUE | The sentence is now stated twice in a row ("changes nothing. The link is deleted and the statement changes nothing"); that is a wording fault, not an accuracy one |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | With a right password and an old hash under `saml_enabled`, the SAML refusal comes first and no link is queued (rule 9, new) | TRUE | `internal/server/handler_auth.go#Server.handleLocalLogin`: inside the `ErrPasswordResetRequired` branch the first test is `!user.IsLocalAuthAllowed(...)`, which answers `403 saml_required` and returns before `requestPasswordReset` |
| 2 | A count that cannot be read is logged and the delay is skipped (rule 14) | TRUE | `internal/server/respond.go#Server.tarpitIfExceeded` |
| 3 | The sign-in 200 body carries `user`, `mfa_needed`, `passkey_needed`, `mfa_enrollment_needed`, `passkey_enrollment_needed`, `password_change_required` (rule 17, new) | TRUE | the map at the end of `handleLocalLogin` |
| 4 | The 403 of rule 7 is not counted and does not clear the counter; a link is queued only when email is on and the address budget has room (rule 8) | TRUE | the branch returns before `allowOrRefuse` and `resetLoginLimit`; `queued := resetByEmail && allowQuietly(...) && s.requestPasswordReset(...)` |
| 5 | At most one mail per account per five minutes; key `password-reset:<account id>`; charged once per queued row by `AllowOnce`; charged only for an account that passed rule 20; a refused send leaves the earlier link valid (rule 21) | TRUE | `internal/server/server.go`: `ratelimit.New(s.rateStore, "password-reset", 1, 5*time.Minute)`; `Limiter.storeKey` is `name + ":" + key`; `allowOncePerRow`; in `Service.Send`, `allow(u.ID)` follows the four refusals and precedes `Issue` |
| 6 | A refused password answers `400 password_too_short` or `password_too_long` and leaves the link working (rule 25, step 4) | TRUE | `passwordreset.ErrPasswordTooShort = user.ErrPasswordTooShort`; `Reset` validates before `HashToken` and `IsLive` |
| 7 | A link that does not work answers `422 token_invalid`; the link is deleted either way (rule 25) | TRUE | `Redeem`: `sql.ErrNoRows` commits the spend and returns `ErrTokenInvalid`; the handler answers 422 |
| 8 | `password_reset_by_email` is written after the transaction, with `sessions_revoked: true` and no actor; a failure is logged only (rule 27) | TRUE | `Service.Reset` calls `writeAudit` after `Redeem` returns; `Service.writeAudit` logs and returns |
| 9 | `RequireMFAOrPasswordChange` admits "a session whose sign-in owed no factor (`PasswordChangeNeedsNoFactor`)" (rule 29, new; repeated in rule 33 as "a session that owes no factor") | IMPRECISE | `handleLocalLogin`: `PasswordChangeNeedsNoFactor: u.MustChangePassword && !owed.TOTP && !owed.Passkey`. The flag is true for a session that still owes an **enrolment** (`owed.Enrol` or `owed.PasskeyEnrol`), and that is the case the middleware exists for: its comment says an administrator whose role must enrol would otherwise be deadlocked, and the note's own cited test is `TestMustChangePassword_DoesNotLockOutAnAccountThatOwesEnrolment`. The flag is also false unless the account must change its password. A rebuilder who reads "owed no factor" as "owes nothing" rebuilds the deadlock. See required fix 1 |
| 10 | The deprecated `password` field is read when `new_password` is empty (rule 29, new) | TRUE | `next := body.NewPassword; if next == "" { next = body.Password }` |
| 11 | The change-password check and budget are the ones `POST /me/reauth` uses (rule 30, new) | TRUE | `internal/server/handler_reauth.go` calls `s.verifyOwnPassword`; the key is `"change-password:" + id.String()` on the `auth` limiter |
| 12 | The new password is checked before the current one, `400 bad_request` (rule 30, edge 9) | TRUE | `ValidatePassword(next)` precedes `GetByID` and `verifyOwnPassword` |
| 13 | Connections are deleted in the change statement only when `disconnect_apps` is true (rule 31) | TRUE | `queries/users.sql:87`: both CTEs carry `AND sqlc.arg(disconnect_apps)::bool` |
| 14 | `RequireMFA` and `RequirePasswordCurrent` answer `403 password_change_required` while the flag is set (rule 33) | TRUE | `internal/middleware/auth.go#RequireMFA`, `#RequirePasswordCurrent`, `writePasswordChangeRequired` |
| 15 | `unlock`: one transaction, `ClearFactors`, `UnlockUser`, the `account_unlock` entry with no actor and `source: cli`; a service account is refused (rule 34) | TRUE | `cmd/server/unlock.go#unlock`; `queries/users.sql:143` sets `disabled = false`, the two lock columns, the hash, the flag and the epoch |
| 16 | The generated password: 24 characters, 57-character alphabet without `0`, `1`, `l`, `I`, `O`, from `crypto/rand` (rules 34, 35) | TRUE | `unlockPasswordLength = 24`; `unlockAlphabet`; `rand.Int(rand.Reader, limit)` |
| 17 | Setup: the 409 comes first, then the body, then the token check; the 201 body carries the user with the hash cleared; the category is made before the settings and the administrator last (rules 37 to 39) | TRUE | `internal/server/handler_setup.go#Server.handleSetup`; `Store.Run` |
| 18 | `mcp_connections_enabled` is on when `BASE_URL` is usable (rule 39, new) | TRUE | `usable, _ := usableBaseURL(s.cfg.BaseURL)` is passed as `MCPConnections` |
| 19 | Data table: `password_reset_tokens` is written when the mail is sent, not when the request is queued | TRUE | `Service.Request` only dispatches the event; `Service.Send` calls `Issue` |
| 20 | Interfaces: the administrator's password set is session only and behind `RequireRecentAuth` | TRUE | `internal/server/routes.go#Server.adminRouter`: `r.With(authmw.DenyMachineCredentials, authmw.RequireRecentAuth(time.Now)).Post("/{id}/password", ...)` |
| 21 | Configuration: `AUTH_RATE_LIMIT_PER_MINUTE` is the budget for sign-in, the change-password check and the forgot and reset address budgets | TRUE | all four use `s.loginLimiter`, built from `cfg.AuthRateLimitPerMinute` |
| 22 | Open question (new): `AdminSetPassword` leaves the flag set | TRUE (real) | as rule 33 |

## Gaps a rebuilder would still have to guess

1. `Service.SetPassword` refuses a service account (`user.ErrServiceAccount`, which `handleError` answers itself). First-round gap 5; still not stated.
2. The sign-in sequence diagram still has no `429` answer on the failure branch and no `saml_required` branch. The rules give both.
3. Rule 30 does not say what a change answers when the account was deleted while the request was in flight (`SetPasswordHash` returns the `GetByID` error).
4. Rule 33 names `RehashUserPassword` and cites no line for it (`queries/users.sql:176`). The four line citations it does carry are right.

## Diagram check

- Sign-in sequence: correct in order; see gap 2.
- Reset-link state diagram: correct.

## Required fixes

1. Rule 29, old text: "except a session whose sign-in owed no factor (`PasswordChangeNeedsNoFactor`) or that owes only a first passkey after proving a factor". New text: "except a session that must change its password and whose sign-in had no enrolled factor to verify (no TOTP code and no passkey owed; it may still owe an enrolment), recorded at sign-in as `PasswordChangeNeedsNoFactor`, or a session that must change its password, proved a factor and is owed a first passkey".
2. Rule 33, old text: "lets the change through for a session that owes no factor, as recorded at sign-in in `PasswordChangeNeedsNoFactor`". New text: "lets the change through for a session that has no enrolled factor to verify, enrolment owed or not, as recorded at sign-in in `PasswordChangeNeedsNoFactor`".
3. Edge case 6: delete the repeated sentence.
4. Add gap 1 to rule 30 or to an edge case.

## What I could not check

- No test was run. The throttle, unlock and setup tests were not re-opened this round; the rules were verified against the code.
- The status code `handleError` gives `user.ErrServiceAccount` was not read past the branch that catches it.
- The frontend files named under UI were not opened.
