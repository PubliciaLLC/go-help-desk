---
title: MFA TOTP review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# MFA TOTP review

Accuracy review of [[mfa-totp]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication): all 26 numbered rules were read against the code, with the lock question under rule 13, both diagrams, the tables and the security notes. No Go test was run this round. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 38 claims checked: 37 true, 0 wrong, 1 imprecise, 0 unverifiable. The writer's riskiest claims hold exactly: the attempt is charged before the code is checked (rule 12), the lock is a fixed 15 minutes that later attempts do not move (rule 13), and a correct code during the lock answers 429 with the full 15 minutes in `Retry-After` (rule 14).

Paths below are under `backend/` unless shown in full.

## Imprecise claims

| # | Claim in the note | Evidence | Fix |
|---|---|---|---|
| Rule 3 | "TOTP wins when an account holds both a TOTP enrolment and a passkey. The sign-in asks for the code, and the passkey is not asked for." | True only outside the passkey policy. `internal/domain/auth/secondstep.go#passkeyRequiredStep` tests `f.Passkeys > 0` first, so a role in `passkey_required_roles` (with `mfa_enabled` on and passkeys usable) that holds both is asked for the passkey and not the code (`handler_passkey_required_test.go#TestLogin_PasskeyRequiredRole_PasskeyAndTOTPOwesThePasskeyOnly`). The Concepts section gives the exception in general terms; the rule states the opposite without it. | "Outside the passkey policy, TOTP wins when an account holds both ... For a role that must use a passkey the order is reversed: the passkey is asked for and the code is not ([[passkey-required-roles]] rule 6)." |

## Claims table: rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `SecondStep`: `if !f.MFAOn { return Owed{} }`; `handleMFAEnrollStart`, `handleMFAEnrollConfirm` and `handleMFAVerify` do not read the setting |
| 2 | TRUE | `case f.HasTOTP: o.TOTP = true`; `default: o.Enrol = f.Enforced`; `internal/domain/admin/service.go#Service.MFARequiredFor` includes both lists |
| 3 | IMPRECISE | see above |
| 4 | TRUE | `routes.go#Server.meRouter`: `RequirePasswordCurrent`, `RequireRecentAuth`, outside `RequireMFA`; `handler_me.go#Server.handleMFAEnrollStart` stages `sd.PendingMFASecret`; `totp.Generate` default secret size is 20 bytes |
| 5 | TRUE | `Service.GenerateMFASecret`: `u.MFAEnabled && !allowReenroll`; the guard runs first in the handler |
| 6 | TRUE | `handler_passkeys.go#Server.requireFactorOrFirstEnrolment`, `alreadyProtected` (TOTP or a passkey count above zero); it also answers 401 for no actor or a nil user id |
| 7 | TRUE | `handleMFAEnrollConfirm`: guard, decode, `ClaimMFAAttempt`, `ConfirmMFAEnrollmentWith`, `ClearMFAFailures` |
| 8 | TRUE | `userstore.go#Store.SetSessionMFA`: `LockForFactorWrite`, epoch check, `replace` or the passkey count and `SetFirstUserMFA`; `ErrMFAAlreadyEnrolled` to `403 mfa_required`; `ErrMFANotStarted` and `ErrMFAInvalidCode` to `400 invalid_code` |
| 9 | TRUE | the secret is in the session until `SetSessionMFA` |
| 10 | TRUE | `writeSessionAfterNewFactor(w, r, afterTOTPEnrol(sd, a), !a.FactorVerified)`: first, `endSessionsAndConnections(... connection.ReasonFactorEnrolled, &asking.Epoch)` and `startSession` with the new epoch; later, `DeleteForUser` and `writeSession` |
| 11 | TRUE | `if replace { ... SetUserMFA }` |
| 12 | TRUE | `queries/users.sql:775` `ClaimMFAAttempt`: one `UPDATE`; `Service.ClaimMFAAttempt` refuses only `attempts > MFAMaxFailedAttempts`; `ClearMFAFailures` sets the count to 0 and the lock to NULL |
| 13 | TRUE | `MFAMaxFailedAttempts = 5`, `MFALockDuration = 15 * time.Minute`; the CASE keeps `mfa_locked_until` while it is set and in the future, counts on, and resets to 1 with the lock cleared once it has passed. The lock is written when the fifth attempt is claimed, before that attempt's code is checked |
| 13, question | TRUE (real) | `server.go`: the comment on `Server.loginLimiter` says "a lock of its own with an escalating time"; DESIGN.md "Rate limits (#621)", "Not here": "its own escalating lock". The SQL has one fixed interval |
| 14 | TRUE | `handleMFAVerify`: `ClaimMFAAttempt` first; `tooManyAttempts(w, user.MFALockDuration)` gives `Retry-After: 900` whatever is left of the lock |
| 15 | TRUE | `totp.Validate` (pquerna/otp v1.5.0 in `go.mod`): period 30, skew 1, six digits, SHA-1 |
| 16 | TRUE | `Service.VerifyMFACode` reads the secret and validates; nothing stores a step |
| 17 | TRUE | `afterTOTPFields`: `MFAPassed: !prev.PasskeyOwed`, `FactorVerified: true`; `afterTOTPProof` sets `ProvedAt`; `authRouter` puts `DenyMachineCredentials` on the route; `401 unauthorized` for no actor, `401 invalid_mfa_code` for a wrong code |
| 18 | TRUE | the route has no `MFAPassed` test; `afterTOTPProof` sets `ProvedAt = now` |
| 19 | TRUE | `afterTOTPEnrol` returns `afterTOTPFields`, which carries `prev.ProvedAt` |
| 20 | TRUE | `PendingDeadline`; `afterTOTPFields` keeps `prev.PendingUntil`; `SessionAuth` deletes an expired pending session |
| 21 | TRUE | `Service.ResetMFA`: `ClearFactors`, entry `mfa_reset` with `totp_cleared`, `passkeys_removed`, `sessions_revoked`; `handler_admin_users.go`: `409 own_account` when `body.ResetMFA` and the actor is the target. `queries/users.sql:690` `ClearFactors` is one statement; the store runs it in a transaction with a connection sweep and the `connections_revoked` entry |
| 22 | TRUE | `handler_admin_users.go`: `body.ResetMFA` is one of the conditions in front of `RecentAuthOrRefuse` |
| 23 | TRUE | `cmd/server/resetfactors.go#resetFactors`: `users.GetByEmail`, `ClearFactors(ctx, u.ID, nil, user.ConnReasonMFAReset)`, entry with `source: cli`; an audit failure is logged with `slog.Error` and the command goes on |
| 24 | TRUE | `ClearFactors` sets `mfa_secret`, `mfa_enabled` and `session_epoch` only |
| 25 | TRUE | `SecondStep` gives `Enrol` for an enforced role with no factor; the enrol routes are outside `RequireMFA`; the test exists and its comment states the property |
| 26 | TRUE | neither handler logs or audits on a wrong code or a lock |

## Other claims checked

| Claim | Verdict | Evidence |
|---|---|---|
| Edge 1, 2 | TRUE | follow from rules 12 to 14 and `ClearMFAFailures` |
| Edge 3 | TRUE | `DenyMachineCredentials` answers `403 session_required` before the handler runs |
| Edge 6 | TRUE | `requireFactorOrFirstEnrolment` |
| Security note: `mfa_secret` is a plain `TEXT` column | TRUE | `internal/database/migrations/000001_init.up.sql:16`: `mfa_secret TEXT NOT NULL DEFAULT ''` |
| Interfaces: `mfaVerify`, `mfaEnrollStart`, `mfaEnrollConfirm`, `updateUser` | TRUE | `docs/api/openapi.yaml` |
| Events: `connections_revoked` (reason `factor_enrolled`), actor the owner | TRUE | `connection.ReasonFactorEnrolled = "factor_enrolled"`; `endSessionsAndConnections(ctx, &sd.UserID, ...)` |
| Second diagram | TRUE | matches `handleMFAVerify` step for step |
| First diagram | TRUE | the `Locked` state is a column, as the caption says |

## Gap list (what a rebuilder would have to guess)

1. **Enrolment response and the key's labels.** `handleMFAEnrollStart` answers 200 with `secret`, `qr_url` (the `otpauth` URL) and `qr_data_url` (`data:image/png;base64,...`, a 256-pixel QR at medium error correction). The issuer in the URL is `BASE_URL` (`s.cfg.BaseURL` is passed as the issuer) and the account name is the email. Rule 4 names the three things and none of the field names, the issuer or the account name.
2. **Reset MFA and `reset-factors` do not clear the lock.** `ClearFactors` leaves `mfa_failed_attempts` and `mfa_locked_until` alone; only `UnlockUser` and `ClearMFAFailures` reset them. A rebuilder would not know whether a reset should.
3. **Audit rows missing from "Events and audit" (C6).** `ClearFactors` writes `connections_revoked` with reason `mfa_reset` (actor the administrator, or none from the console) when it removes connections (`userstore.go` through `lifecycleWrite`; `user.ConnReasonMFAReset`).
4. **Confirm and verify answer 204; a stale session at confirm answers `401 session_ended`** (`user.ErrSessionStale` through `handleError`). Rule 8 says the epoch is checked and not what the refusal is.
5. **A confirm with no staged secret still costs an attempt** (the claim precedes the check). Rule 7 implies it; say it.
6. **A later factor ends "the other sessions"**: the code deletes every session of the account (`DeleteForUser`) and then re-mints the caller's under the same epoch. The outcome is as the note says; the mechanism matters to a rebuilder because the epoch is not raised on that path.

## Required fixes

1. Rule 3: add the passkey-policy exception.
2. Rule 4: add the response field names, the issuer and the account name.
3. Events table: add `connections_revoked` (reason `mfa_reset`).
4. Add a rule or an edge case for gap 2, with a `> [!question]` if the intent is unknown.

## What I could not check

- No test was run. The lock tests (`TestMFALock_IsDurable`, `TestMFALock_ClearedOnSuccess`) were not opened; rules 12 to 14 were verified against the SQL and the two Go functions, which leave no room for a different reading.
- The pquerna/otp defaults in rule 15 were taken from the library's documented behaviour at v1.5.0, not re-read in the module cache.
- The frontend files named under UI were not opened.
