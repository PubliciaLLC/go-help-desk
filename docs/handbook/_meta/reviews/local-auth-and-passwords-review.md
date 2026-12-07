---
title: Local auth and passwords review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Local auth and passwords review

Accuracy review of [[local-auth-and-passwords]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication): all 40 numbered rules and all 10 edge cases were read against the code, plus the concepts, the two diagrams, the interface, configuration and audit tables, the security notes and the open questions. No Go test was run this round (the shared database was in use); test bodies were read instead. The note was not edited.

## Summary verdict

**FAIL.** 58 claims checked: 52 true, 2 wrong, 4 imprecise, 0 unverifiable. Two rules state something the code does not do (rule 30, rule 33). The writer's riskiest claims (rule 13 and edges 1 to 3, rule 9, rules 26 and 27, edge 9) are true. Rule 14 and rule 25 are true in outline and imprecise in detail.

Paths below are under `backend/` unless shown in full.

## Wrong claims

| # | Claim in the note | Evidence | Fix |
|---|---|---|---|
| Rule 30 | "`SetPassword` writes the hash only while the account still holds the hash just checked and the session's epoch. A change that loses that race answers `400 invalid_current_password`." | `internal/database/userstore/userstore.go#Store.SetPasswordHash`: when no row comes back it re-reads the account; a changed hash returns `user.ErrCurrentPasswordChanged`, anything else returns `user.ErrSessionStale`. `internal/server/handler_me.go#Server.handleChangePassword` maps only `ErrCurrentPasswordChanged` to `400 invalid_current_password`; `ErrSessionStale` goes to `internal/server/respond.go#handleError`, which answers `401 session_ended` ("Your session has ended. Sign in again."). The note's own security bullet ("from `401 session_ended` or `400 invalid_current_password`") says the same as the code and contradicts the rule. | Replace the last sentence with: "A change that finds the hash changed answers `400 invalid_current_password`. A change that finds the hash unchanged but the session's epoch stale answers `401 session_ended`. Neither writes anything." |
| Rule 33 | "The must-change flag is set by `unlock` and cleared by any password set." | Only two statements clear it: `queries/users.sql` `SetUserPasswordHash` (line 87, the owner's change) and `queries/password_reset.sql` `RedeemPasswordResetToken` (line 15, the emailed link). The administrator's reset, `queries/users.sql` `AdminSetPassword` (line 735), sets `password_hash` and `session_epoch` and does not touch `must_change_password`. The sign-in rehash (`RehashUserPassword`) does not touch it either. So an administrator resetting the password of an unlocked account leaves the flag set. | "The must-change flag is set by `unlock`. The owner's own change (`SetUserPasswordHash`) and the emailed reset (`RedeemPasswordResetToken`) clear it. An administrator's password reset (`AdminSetPassword`) does not." Add a `> [!question]` asking whether the administrator's reset is meant to leave it set. |

## Imprecise claims

| # | Claim in the note | Evidence | Fix |
|---|---|---|---|
| Rule 14 | "When a failed attempt is over the budget, the next attempt for the same key first waits in the tarpit." | `internal/ratelimit/ratelimit.go#Limiter.Exceeded` is `n >= limit`; `Take` allows `N <= limit`. With a limit of 3, attempts 1 to 3 answer 401 and attempt 4 is the first that both waits and answers 429 (`handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount` shows the 401, 401, 401, 429 sequence). The wait starts once the count has reached the budget, one attempt earlier than "over the budget, the next attempt" reads. | "Once the key's count has reached the budget (`Exceeded`: count >= limit), every further attempt first waits in the tarpit; the first such attempt is also the first that can answer 429." |
| Rule 14 | "A waiter that cannot get its turn within one delay goes ahead without waiting." | `internal/ratelimit/tarpit.go#Limiter.Tarpit`: the waiter that gives up has already waited one full delay for the turn; it then goes ahead without holding the turn. A waiter that gets the turn late waits up to two delays in all (the doc comment: "nobody waits longer than twice the delay"). The call is a no-op when the limit or the delay is zero or less, and it returns early when the request context ends. | "A waiter holds the turn for one delay. A waiter that cannot get the turn within one delay stops waiting and goes ahead, so no attempt waits longer than twice the delay. A cancelled request stops waiting. With a limit or delay of zero the tarpit does nothing." |
| Rule 25 | "then `Service.Redeem` runs one SQL statement in a transaction" and the order given for the request | `internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem` runs, in one transaction retried on a deadlock or serialization failure (`dbretry.Do`): the statement, then `DeleteUserConnections` (the sweep for a connection approved while the statement waited), then the `connections_revoked` entry when the statement and the sweep together removed any. `Redeem` is on the store, not on `Service`. Before any of it, `internal/server/handler_password_reset.go#Server.handleResetPassword` answers `503 email_not_configured` when the feature is not wired and counts the request against `auth:reset-password:<client address>` (429 when spent) before the body is decoded. The statement changes the account only when it is not deleted, not disabled, not a service account and has a non-empty hash; the link is deleted either way. | State the 503 and the address budget as steps 1 and 2. Say "`Store.Redeem` runs one transaction: the statement, a sweep of connections the statement could not see, and the `connections_revoked` entry". List the four account conditions in the rule (rule 28 gives only the empty hash, edge 6 only disabled). |
| Rule 39 | "The transaction takes an advisory lock, re-checks for any user, and creates the category and the administrator." | `internal/database/setupstore/setupstore.go#Store.Run`: the category is created only when no category exists (`AnyCategoryExists`), with a default name when the request gives none; the transaction also writes settings (`SetSetting` for the update check and for MCP connections, the second derived from whether `BASE_URL` is usable). The request body also carries `category`, `update_check` and `setup_token`. | Add the "only when none exists" condition, the default name, the two settings written, and the three body fields. |
| Concepts | "Must-change flag ... See rule 30." | Rule 30 is the change-password order. The flag is rule 33. | "See rule 33." |

(The two rule 14 items are counted as one imprecise claim.)

## Claims table: rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `internal/domain/user/service.go`: `MinPasswordLength = 8`, `MaxPasswordLength = 72`, `ValidatePassword` uses `len` |
| 2 | TRUE | `handler_setup.go#Server.handleSetup`, `Service.SetPassword`, `CheckNewPassword`, `passwordreset.Service.Reset`; `Service.newUser` applies it for administrator create |
| 3 | TRUE | `ProductionBcryptCost = 12`; `NewService` sets `hashCost` to it; `cmd/server/unlock.go#unlock` hashes at the constant |
| 4 | TRUE | `verifyPassword` calls `s.compare` (bcrypt) with no length check |
| 5 | TRUE | `handler_auth.go#Server.handleLocalLogin`: decode, `tarpitIfExceeded`, `VerifyPasswordForSignIn` |
| 6 | TRUE | `verifyPassword`, `compareAgainstDummyHash`, `burnCostDifference`; `queries/users.sql` `GetUserByEmail` hides deleted rows and service accounts |
| 7 | TRUE | `Service.resetRequired`: expiry set, cost below target, deadline passed, role not admin |
| 8 | TRUE | the `ErrPasswordResetRequired` branch returns before `allowOrRefuse` and before `resetLoginLimit`; `queued` needs `passwordResetAvailable()` and `allowQuietly(... forgotPasswordKey(r))` |
| 9 | TRUE | `user.go#MaySignInWithoutSAML` is `!samlEnabled \|\| role == RoleAdmin`; `handleLocalLogin` checks `IsLocalAuthAllowed` only after the password verified; a wrong password takes the `err != nil` branch (401). The SAML check also precedes the `password_reset_required` answer, which rule 7 does not say (see gaps) |
| 10 | TRUE | `Service.rehashIfBelowTarget`, `RehashUserPassword` is conditional on the old hash |
| 11 | TRUE | `internal/domain/admin/service.go#Service.PasswordRehashGraceDays`, `PasswordRehashDeadline`; migration `000044` inserts with `ON CONFLICT DO NOTHING` |
| 12 | TRUE | `ProvedAt: now`; `resetLoginLimit` runs after the SAML check and before the stranded refusal |
| 13 | TRUE | `loginRateKey`: SHA-256 hex of the trimmed, lower-cased address; key `"login:" + ...`; limiter name `auth` (`server.go`: `ratelimit.New(s.rateStore, "auth", cfg.AuthRateLimitPerMinute, time.Minute)`); `AUTH_RATE_LIMIT_PER_MINUTE` default 10; `allowOrRefuse` is called only in the failure branch |
| 14 | IMPRECISE | see above |
| 15 | TRUE | `allowOrRefuse`, `tooManyAttempts` (429 `rate_limited`, `Retry-After`), store error to `handleError` (500) |
| 16 | TRUE | `ratelimit.go` package comment and `Limiter.slots` |
| 17 | TRUE | `auth.SecondStep` call and the `password_change_required` key in the 200 body |
| 18 | TRUE | `handleForgotPassword`: 503, then `allowOrRefuse`, then decode, then 202 |
| 19 | TRUE | `passwordreset.Service.Request`: `ValidateEmail`, one `Dispatch`, `ErrNotAnAddress` otherwise |
| 20 | TRUE | `Service.Send`: not found, `!IsActive()`, `!IsLocalAuthAllowed`, empty hash, budget |
| 21 | TRUE | `ratelimit.New(s.rateStore, "password-reset", 1, 5*time.Minute)`; `allowOncePerRow`; `allow` runs before `Issue` |
| 22 | TRUE | `internal/domain/auth/apikey.go#GenerateToken`: 32 bytes, hex; `IssuePasswordResetToken` upserts on `user_id` |
| 23 | TRUE | `Send` makes the token; `notify/email.go`: `baseURL + "/reset-password?token=" + token` |
| 24 | TRUE | `TokenTTL = 30 * time.Minute`; `expires_at > clock_timestamp()` |
| 25 | IMPRECISE | see above. The statement's contents as listed are right: link deleted, hash set, flag cleared, epoch plus one, sessions deleted, grants and pending approvals deleted |
| 26 | TRUE | 204, no session written |
| 27 | TRUE | `connection.ActionUserRevoked = "connections_revoked"`, reason `password_reset`, no actor, inside the transaction; `password_reset_by_email` is written by `Service.writeAudit` after `Redeem` returns, failure logged only |
| 28 | TRUE | `AND users.password_hash <> ''`; the link is deleted by the first CTE regardless |
| 29 | TRUE | `routes.go#Server.meRouter`: `DenyMachineCredentials` group, `RequireMFAOrPasswordChange`; `Actor.owesFirstKeyWithFactor` also needs `MustChangePassword` |
| 30 | WRONG | see above. The order (decode, new password 400 `bad_request`, load, `verifyOwnPassword` with tarpit and `change-password:<id>`) is right |
| 31 | TRUE | `SetUserPasswordHash`; `startSession(w, r, sd, epoch)` |
| 32 | TRUE | `sd.PendingUntil = prev.PendingUntil` |
| 33 | WRONG | see above |
| 34 | TRUE | `cmd/server/unlock.go#unlock`: one transaction holding `ClearFactors`, `Unlock`, the audit entry; `queries/users.sql` `UnlockUser` |
| 35 | TRUE | `unlockAlphabet` has 57 characters (8 digits, 25 lower, 24 upper), `crypto/rand` through `rand.Int` |
| 36 | TRUE | `UnlockUser` and `unlock` touch no rate-limit row |
| 37 | TRUE | `handleSetupStatus`, `CountAllUsers` (`queries/users.sql:536`) |
| 38 | TRUE | `setupTokenMatches`; the check follows the 409 and the body decode |
| 39 | IMPRECISE | see above |
| 40 | TRUE | `s.cfg.SetupToken != ""` guards the check |

## Claims table: edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1, 2, 3 | TRUE | `handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount`: forged `X-Forwarded-For` and `X-Real-IP` still 429; `ghost@test.local` answers 401, 401, 401, 429 |
| 4, 5 | TRUE | `TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount` uses case and padding variants |
| 6 | TRUE | `Send` returns nil for a disabled account; the statement deletes the link and changes nothing for a disabled account. The cited test pins the first sentence only; the second follows from `queries/password_reset.sql:15` and should cite it |
| 7 | TRUE | the upsert replaces `token_hash`; the note's question is real |
| 8 | TRUE | `resetRequired` and the handler branch |
| 9 | TRUE | `handleChangePassword` validates `next` before `verifyOwnPassword` |
| 10 | TRUE | `len(plain) > MaxPasswordLength` |

## Other claims checked

| Claim | Verdict | Evidence |
|---|---|---|
| Interfaces: the seven operationIds | TRUE | `docs/api/openapi.yaml`: `localLogin`, `forgotPassword`, `resetPassword`, `authProviders`, `changePassword`, `setupStatus`, `setup`, `adminResetPassword` |
| Configuration: `AUTH_THROTTLE_DELAY` default `1s`, zero refused unless the test switch is set | TRUE | `internal/config/config.go`: default `1s`; `GHD_ALLOW_ZERO_AUTH_THROTTLE` |
| "Failed sign-in writes no audit entry and no log line" | TRUE | no log or audit call on the failure branch of `handleLocalLogin` or in `verifyPassword` (the `slog.Debug` in `SessionAuth` is not about the failure) |
| Security note: the tarpit is the one fail-open path for a count | TRUE | `respond.go#Server.tarpitIfExceeded` logs and returns; `allowOrRefuse` fails closed |
| Open question on `authn-overview` rule 8 | TRUE (real) | that rule says "counted per account"; the key is the typed address |
| Open question on the forgot-password budget counted before the body | TRUE (real) | `allowOrRefuse` precedes `decodeJSON` |

## Gap list (what a rebuilder would have to guess)

1. **Audit entries missing from "Events and audit" (C6).** The owner's change with `disconnect_apps: true` writes `connections_revoked` with reason `owner_password` and the owner as actor, in the same transaction (`userstore.go#Store.SetPasswordHash` through `lifecycleWrite`, `user.ConnReasonOwnerPassword`). `unlock` writes `connections_revoked` with reason `unlocked` through `ClearFactors`. Neither is in the table.
2. **Order of the two 403 answers.** For a correct password on an old hash, the SAML check comes first: a non-administrator under `saml_enabled` gets `403 saml_required`, never `password_reset_required`, and no link is queued. Rule 7 and rule 9 do not say which wins.
3. **The reset route's own budget and 503** (see rule 25).
4. **The change-password counter's full key** is `auth:change-password:<user id>` and it is shared with `POST /me/reauth` (`verifyOwnPassword`). The note gives the key without the limiter name and does not name the sharing.
5. **`SetPassword` refuses a service account** (`ErrServiceAccount`, 409 `service_account`). Not stated.
6. **Setup**: the settings written, the conditional category and the body fields (see rule 39).
7. **The sign-in 200 body** carries `user`, `mfa_needed`, `passkey_needed`, `mfa_enrollment_needed`, `passkey_enrollment_needed` and `password_change_required`. Rule 17 names only the last.
8. **Data table**: `password_reset_tokens` is written when the mail is sent, not when the request is queued. "when a link is queued and sent" reads as two writes; rule 23 has it right.

## Diagram check

- Sign-in sequence: correct in order. It leaves out the 429 answer on the failure branch, the `saml_required` branch, and the stranded refusal. Add at least the 429.
- Reset-link state diagram: correct. `Dropped` lists the right reasons.

## Required fixes

1. Rule 30: split the two race outcomes (400 for a changed hash, 401 `session_ended` for a stale epoch).
2. Rule 33: name the two statements that clear the flag and say the administrator's reset does not.
3. Rule 14: fix the threshold and the "without waiting" sentence.
4. Rule 25: add the 503, the address budget, the sweep and the retry; name `Store.Redeem`.
5. Rule 39: add the settings, the conditional category and the body fields.
6. Concepts: "See rule 30" becomes "See rule 33".
7. Events table: add the two `connections_revoked` rows.
8. Edge case 6: add `(src: backend/queries/password_reset.sql:15)` for the second sentence.

## What I could not check

- No test was run. Every test citation was checked by reading the test where the claim rested on it (the throttle tests) and otherwise by reading the code the test exercises.
- `TestSend_DecidesAtSendTime`, the unlock tests and the setup tests were not opened; the rules they are cited for were verified against the code instead.
- The frontend files named under UI were not opened.
