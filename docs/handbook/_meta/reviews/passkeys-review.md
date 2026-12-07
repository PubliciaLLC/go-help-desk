---
title: Passkeys review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Passkeys review

Accuracy review of [[passkeys]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication): all 24 numbered rules were read against the code, with the edge cases that restate them, both diagrams, the audit table and the open questions. No Go test was run this round. The note was not edited.

## Summary verdict

**PASS.** 36 claims checked: 36 true, 0 wrong, 0 imprecise, 0 unverifiable. The writer's riskiest claims hold: the clone rule is the library's and reads as the note says (rule 13), the owner's removal keeps the caller's session and leaves the epoch and the connections alone (rule 16), and the administrator's removal ends every session, raises the epoch and ends the connections (rule 18). The gaps below are minor and should be closed, but none sends a rebuilder the wrong way.

Paths below are under `backend/` unless shown in full.

## Claims table: rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `queries/webauthn.sql:1` column list; `handler_passkeys.go`: `maxPasskeyNameBytes = 128`, `capPasskeyName` trims to a valid UTF-8 prefix |
| 2 | TRUE | `internal/database/migrations/000029_webauthn_credentials.up.sql:30`: `credential_id BYTEA NOT NULL UNIQUE` |
| 3 | TRUE | `go.mod`: `github.com/go-webauthn/webauthn v0.18.2`; `internal/domain/webauthn/service.go#NewService`: `RPID: u.Hostname()`, `RPOrigins: []string{u.Scheme + "://" + u.Host}`; `cmd/server/passkeys.go#configurePasskeys` logs a warning and returns nil; `requirePasskeys` answers `503 passkeys_unavailable` |
| 4 | TRUE | `handlePasskeyRegisterStart`, `stagePasskey` writes `sd.PendingPasskey` |
| 5 | TRUE | `maxPasskeyBody = 64 << 10`, 413; `takePasskeyChallenge` and `400 no_challenge`; `challengeTTL = 5 * time.Minute`; `400 challenge_expired`, `400 registration_refused` |
| 6 | TRUE | `routes.go#Server.meRouter`: both in the `DenyMachineCredentials` group, outside `RequireMFA`, with `requirePasskeys` and `RequireRecentAuth` |
| 7 | TRUE | both guards open `handlePasskeyRegisterStart`, `handlePasskeyRegisterFinish` and `handleDeletePasskey`; `requirePasskeyNotHeld` answers `403 passkey_required` |
| 8 | TRUE | `internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession`: `LockForFactorWrite`, `ErrSessionStale` (to `401 session_ended` in `handleError`), `accountHoldsAFactor` for `firstOnly`, `ErrAlreadyProtected` to `403 mfa_required`, `ErrCredentialExists` to `409 credential_exists` |
| 9 | TRUE | `markPasskeyRegistrationSatisfiesMFA`; `writeSessionAfterNewFactor(w, r, sd, !a.FactorVerified)` |
| 10 | TRUE | `authRouter`: `DenyMachineCredentials`, `requirePasskeys`; `handlePasskeyLoginStart` checks only for an actor with a user; `ErrNoCredentials` to `400 no_passkey` |
| 11 | TRUE | `passkeyLoginSession`; `writeSession` mints a new id |
| 12 | TRUE | `passkeyCeremonyError`; `FinishLogin` wraps the library's error in `ErrAssertionRefused` and the handler sends only the sentinel's text |
| 13 | TRUE | go-webauthn v0.18.2 `Authenticator.UpdateCounter`: `authDataCount <= a.SignCount && (authDataCount != 0 \|\| a.SignCount != 0)` sets `CloneWarning`; `Service.FinishLogin` returns `ErrCloneSuspected` on the flag; `refuseSuspectedClone`: `RecordPasskeyCloneSuspected` (no actor), `endSessionsAndConnections(ctx, nil, userID, connection.ReasonPasskeySuspect, nil)`, `401 passkey_suspect`; the handler returns before `Touch`, so the counter is not written |
| 14 | TRUE | `ctx := context.WithoutCancel(r.Context())` in `refuseSuspectedClone` |
| 15 | TRUE | `queries/webauthn.sql:33`: `GREATEST(sign_count, $2)`, `last_used_at = now()`; the `go func` in `handlePasskeyLoginFinish` |
| 16 | TRUE | `handleDeletePasskey` passes `session.ID` as the session to keep; `queries/webauthn.sql:57` `RemoveUserPasskey`: `sessions.id <> keep_session`, `bumped`, `connections` and `pending` all gated on `end_connections`; `userstore.go#Store.RemovePasskey` passes `EndConnections` false for the owner; `Service.RemoveOwnPasskey` writes `passkey_removed` with the user as actor and `passkey_id`; `404 not_found` when nothing was removed |
| 17 | TRUE | the delete route carries `RequireRecentAuth` and no `requirePasskeys`; the handler does not touch `s.passkeys` |
| 18 | TRUE | `routes.go`: `DenyMachineCredentials`, `RequireRecentAuth`; `handler_admin_passkeys.go#Server.handleAdminDeletePasskey`: `409 own_account`; `RemovePasskey` with `endConnections` true runs through `lifecycleWrite` with `user.ConnReasonPasskeyRemoved` (`passkey_removed_by_admin`), keep-session `''`; `Service.AdminRemovePasskey` writes the entry |
| 19 | TRUE | `handleAdminListPasskeys` uses the store only; the route has no `requirePasskeys` |
| 20 | TRUE | `accountHoldsAFactor`, `alreadyProtected`, `SecondStep` (`f.Passkeys > 0`); no count limit anywhere in `CreateFromSession` |
| 21 | TRUE | the group's `r.Use(authmw.DenyMachineCredentials)` |
| 22 | TRUE | `handleAuthProviders`: `Passkeys: s.passkeysAvailable()`; `SecondStep`: `o.Stranded = !f.PasskeysUsable`; `handleLocalLogin` answers `403 passkey_unavailable` after `resetLoginLimit` and before any session |
| 23 | TRUE | `lib.Config` sets no attestation preference |
| 24 | TRUE | both sign-in handlers require an actor with a user id, which only a password or SSO step creates |

## Other claims checked

| Claim | Verdict | Evidence |
|---|---|---|
| Edge 1, 2 | TRUE | the library rule and `Touch` |
| Edge 3 | TRUE | `Staged.expired` |
| Edge 4 | TRUE | `RemoveUserPasskey` keep-session |
| Edge 5 | TRUE | `SecondStep`: `case f.HasTOTP` is first |
| Edge 6 | TRUE | `capPasskeyName` |
| Citations `queries/webauthn.sql:20`, `:25`, `:33`, `:57` | TRUE | the four query names sit on those lines |
| Events table: five rows | TRUE | actions and reasons match `user/service.go`, `connection/entries.go` and `user/connection_reasons.go` |
| Interfaces: eight operationIds | TRUE | `docs/api/openapi.yaml` |
| Sign-in sequence diagram | TRUE | matches `handlePasskeyLoginStart` and `handlePasskeyLoginFinish` |
| Key life diagram | TRUE | `Suspect --> Registered` is right: nothing marks the row |
| Open question: administrator's removal asks for fresh proof | TRUE (real) | `RequireRecentAuth` on the route |

## Gap list (what a rebuilder would have to guess)

1. **The clone refusal raises the security epoch.** `endSessionsAndConnections` ends sessions through `EndSessionsOfUser`, which adds one to `users.session_epoch`. Rule 13 says "ends every session"; rule 16 and rule 18 do say what happens to the epoch, so rule 13 should too.
2. **Order inside the clone refusal.** The audit entry is written first and is best effort; then the sessions and connections end in one transaction; if that fails the answer is 500, not 401. The log line at warn level in `FinishLogin` is not mentioned.
3. **`RequirePasswordCurrent` on the owner's passkey routes.** The whole group answers `403 password_change_required` to a session that owes the console's password change. Rules 6 and 16 list the other guards and not this one.
4. **Status codes of the happy paths.** Register start and sign-in start answer 200 with the library's options object; both finish routes and both deletes answer 204. The 413 code is `too_large`. Not stated.
5. **Events table** has no row for `connections_revoked` with reason `factor_enrolled` (the first passkey, rule 9).
6. **The guard order at registration**: `requireFactorOrFirstEnrolment` runs before `requirePasskeyNotHeld`, and the staged challenge is taken (and cleared from the session) before the ceremony is checked, so a failed finish needs a new start. Rule 5 gives the order of the later steps only.
7. **Relying-party display name** is the site name, defaulting to "Go Help Desk" (`NewService`). Not stated.

## Diagram check

Both diagrams match the code. No change needed.

## Required fixes

None for accuracy. Recommended: close gaps 1, 3, 4 and 5.

## What I could not check

- No test was run. The clone tests were not opened; rule 13 was verified in the library source in the module cache and in the two functions that act on its flag.
- The library's attestation default for rule 23 was not traced beyond the absence of a preference in `lib.Config`.
- The frontend files named under UI were not opened.
