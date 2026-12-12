---
title: MFA TOTP recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# MFA TOTP recheck review

Second-pass accuracy review of [[mfa-totp]] at the pinned commit, after the fixes asked for by the first review ([[mfa-totp-review]], PASS WITH FIXES). Reviewer: Fable. Zero-tolerance note (authentication). Each first-round finding was traced again in the code, and a new sample of 21 claims was drawn, weighted to the changed text (rules 3, 4 and 24 and the events table). No Go test was run; code was read. The note was not edited.

## Summary verdict

**PASS.** 21 claims checked: 21 true, 0 wrong, 0 imprecise, 0 unverifiable. All four first-round fixes are applied and true, and the fixer introduced no error. Three small gaps from the first review remain.

Paths below are under `backend/` unless shown in full.

## First-round findings, re-verified

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 3, TOTP wins | IMPRECISE | "Outside the passkey policy"; for a listed role the passkey is owed and the code is not asked for | FIXED, TRUE | `internal/domain/auth/secondstep.go#SecondStep`: `case f.HasTOTP` precedes `case f.Passkeys > 0`; `passkeyRequiredStep`: `case f.Passkeys > 0` comes first and sets only `Passkey` |
| Rule 4, the response | gap | `200` with `secret`, `qr_url`, `qr_data_url`; a 256-pixel QR at medium error correction; issuer `BASE_URL`; account name the email | FIXED, TRUE | `internal/server/handler_me.go#Server.handleMFAEnrollStart`: `GenerateMFASecret(ctx, a.UserID, s.cfg.BaseURL, a.FactorVerified)`, `qrcode.Encode(qrURL, qrcode.Medium, 256)`, `"data:image/png;base64," + ...`, the three-key map. `internal/domain/user/service.go#Service.GenerateMFASecret`: `totp.GenerateOpts{Issuer: issuer, AccountName: u.Email}` |
| Events table, `connections_revoked` with reason `mfa_reset` | gap | row added: actor the administrator, or none from the console | FIXED, TRUE | `Service.ResetMFA`: `ClearFactors(ctx, id, actorID, ConnReasonMFAReset)`; `cmd/server/resetfactors.go:102`: `ClearFactors(ctx, u.ID, nil, user.ConnReasonMFAReset)`; `internal/database/userstore/userstore.go#Store.lifecycleWrite` writes the entry in the transaction when connections went |
| A reset does not clear the lock | gap | a paragraph under rule 24 and a `> [!question]` | FIXED, TRUE | `queries/users.sql:690` (`ClearFactors`): the `UPDATE users` sets `mfa_secret`, `mfa_enabled`, `session_epoch` and `updated_at`. The only statements that write the two lock columns are `UnlockUser` (`queries/users.sql:143`), `ClaimMFAAttempt` and its older sibling, and `ClearMFAFailures` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | A second start is refused `403 mfa_already_enrolled` unless the session proved a factor (rule 5) | TRUE | `GenerateMFASecret`: `u.MFAEnabled && !allowReenroll`; the handler maps `ErrMFAAlreadyEnrolled` to that answer, after `requireFactorOrFirstEnrolment` |
| 2 | The secret is staged in the session, not the account (rule 4) | TRUE | `sd.PendingMFASecret = secret; s.writeSession(...)` |
| 3 | Confirm order: the guard, the claim, the check, the write, then the count cleared (rule 7) | TRUE | `handleMFAEnrollConfirm`: `requireFactorOrFirstEnrolment`, `ClaimMFAAttempt`, `ConfirmMFAEnrollmentWith`, `ClearMFAFailures` |
| 4 | The write takes the row lock and checks the epoch; a replace writes whatever was there; a first write needs no passkey and no TOTP (rules 8, 11) | TRUE | `userstore.go#Store.SetSessionMFA`: `LockForFactorWrite(ctx, q, id, epoch)`, `ErrSessionStale` when not current, `SetUserMFA` on `replace`, otherwise the passkey count and `SetFirstUserMFA` |
| 5 | A lost confirm answers `403 mfa_required`; a bad code or no staged secret answers `400 invalid_code` (rule 8) | TRUE | the two `Error` calls in `handleMFAEnrollConfirm` |
| 6 | The first factor ends sessions and connections in one transaction with reason `factor_enrolled`; a later one ends sessions only (rule 10) | TRUE | `internal/server/handler_passkeys.go#Server.writeSessionAfterNewFactor`: `endSessionsAndConnections(ctx, &sd.UserID, sd.UserID, connection.ReasonFactorEnrolled, &asking.Epoch)` then `startSession` with the new epoch; otherwise `DeleteForUser` and `writeSession` |
| 7 | The attempt is counted before the code is checked, in one `UPDATE`; the fifth is still allowed to verify (rule 12) | TRUE | `queries/users.sql:775`; `Service.ClaimMFAAttempt` refuses only `attempts > MFAMaxFailedAttempts` |
| 8 | The fifth attempt sets a lock of 15 minutes; attempts during the lock raise the count and do not move the deadline; an expired lock resets the count to one (rule 13) | TRUE | the two `CASE` expressions at `queries/users.sql:801` to `:810` |
| 9 | A correct code during the lock answers `429 rate_limited` with `Retry-After` of the full 15 minutes (rule 14) | TRUE | `handler_auth.go#Server.handleMFAVerify`: `tooManyAttempts(w, user.MFALockDuration)`; `respond.go#tooManyAttempts` writes the header from the duration given |
| 10 | No actor answers `401 unauthorized`; a wrong code answers `401 invalid_mfa_code` (rule 17) | TRUE | `handleMFAVerify` |
| 11 | A correct code sets `MFAPassed` to not `PasskeyOwed`, sets `FactorVerified` and `ProvedAt`, keeps the deadline (rule 17) | TRUE | `afterTOTPFields`, `afterTOTPProof` |
| 12 | A TOTP confirm does not refresh `ProvedAt` (rule 19) | TRUE | `afterTOTPEnrol` returns `afterTOTPFields` unchanged |
| 13 | Reset MFA writes `mfa_reset` with `totp_cleared`, `passkeys_removed`, `sessions_revoked` and the actor (rule 21) | TRUE | `Service.ResetMFA` |
| 14 | `reset-factors` writes `mfa_reset` with no actor and `source: cli`; a failed entry is logged and the reset stands (rule 23) | TRUE | `cmd/server/resetfactors.go:131` to `:142` |
| 15 | The failure count is cleared by a correct code (`ClearMFAFailures`) or by the console unlock (`UnlockUser`) (rule 24, new) | TRUE | `queries/users.sql:838` and `:157`. Rule 13 gives the third way the count falls (back to one after an expired lock); the two rules agree |
| 16 | A lock in force when the factors are reset stays in force (rule 24, new) | TRUE | first-round table |
| 17 | Events table: `connections_revoked` with reason `factor_enrolled`, actor the owner | TRUE | new sample 6 |
| 18 | Configuration defaults: `mfa_enabled` false, `mfa_enforced_roles` `[]` | TRUE | `internal/database/migrations/000001_init.up.sql:301`, `:302` |
| 19 | Security note: `mfa_secret` is a plain `TEXT` column | TRUE | `000001_init.up.sql:16`: `mfa_secret TEXT NOT NULL DEFAULT ''` |
| 20 | Second diagram: claim, then 429 or the check, then 401 or clear, session rewrite, 204 | TRUE | `handleMFAVerify` in that order |
| 21 | Interfaces: enrol start and confirm are behind `DenyMachineCredentials`, `RequirePasswordCurrent` and `RequireRecentAuth`, outside `RequireMFA` | TRUE | `internal/server/routes.go#Server.meRouter` |

## Gaps a rebuilder would still have to guess

1. A stale session at confirm answers `401 session_ended` (`user.ErrSessionStale` through `handleError`). First-round gap 4; rule 8 still says the epoch is checked and not what the refusal is.
2. A confirm with no staged secret still costs an attempt (first-round gap 5).
3. On the later-factor path the epoch is not raised: every row is deleted and the caller's session is re-minted under the same epoch (first-round gap 6).
4. The paragraph added under rule 24 is a second rule inside the same number. It reads correctly; giving it its own number would let other notes point at it.

## Diagram check

- Factor state diagram: correct.
- Sign-in code check: correct.

## Required fixes

None. The gaps above are suggestions.

## What I could not check

- No test was run. The lock tests were not opened; rules 12 to 14 were verified against the SQL and the two Go functions.
- The `pquerna/otp` defaults in rule 15 were not re-read in the module cache.
- The frontend files named under UI were not opened.
