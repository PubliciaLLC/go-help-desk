---
title: "Review: adr-0007-security-epoch (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0007-security-epoch (recheck)

Second-pass accuracy review of [[adr-0007-security-epoch]] at the pinned sha, after the note failed [[adr-0007-security-epoch-review]]. Reviewer: Fable. Zero-tolerance note. Every first-round finding was re-verified in code, all seven cited test bodies were opened again, the list of epoch-bumping statements was recounted from the SQL, and a new sample of 20 claims was drawn, mostly from changed text. No Go test was run.

## Verdict

**PASS WITH FIXES.** All 3 first-round findings (1 wrong, 1 imprecise, 1 missing citation) are fixed and each fix is true in code. New sample: 20 claims checked, 0 wrong, 1 imprecise, 0 unverifiable. The one imprecise sentence gives `startSession` the behaviour of `writeSession`. The note's open question can now be closed.

## First-round findings

| # | First-round finding | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|---|
| 9 (WRONG) | Administrator's MFA reset attributed to `ClearMFA` | Yes | Yes | The line now names `ClearFactors` for the administrator's reset and for the console's `reset-factors` and `unlock`. Callers of `ClearFactors` outside tests: `user.Service.ResetMFA` (`backend/internal/domain/user/service.go` line 1493), `backend/cmd/server/resetfactors.go` line 102, `backend/cmd/server/unlock.go` line 131. The added sentence about `ClearMFA` is also true: the only non-test declaration is `userstore.Store.ClearMFA`; every caller is in a `_test.go` file; `backend/internal/domain/user/store.go` declares `ClearMFAFailures` and `ClearFactors` but no `ClearMFA`. The SQL statement `ClearMFA` does add one to the epoch (`users.sql` line 676) |
| 21 (IMPRECISE) | "No response, cookie or log entry shows it", uncited | Yes | Yes | Now "No response, cookie or entry shows it" with a DESIGN citation. DESIGN.md: "The epoch is internal: no response, cookie or entry shows it." `User.SessionEpoch` carries the tag `json:"-"` |
| Fix 3 | "Cannot approve a connection" uncited | Yes | Yes | Now names `ApprovingSessionLive` and cites `oauth_connections.sql` line 82, which is that statement's name line; its predicate includes `s.account_epoch = u.session_epoch` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `ClearFactors` clears the authenticator and every passkey (bump list) | TRUE | `users.sql`, `ClearFactors`: sets `mfa_secret = ''`, `mfa_enabled = false`, and the store reports passkeys removed (`passkeysRemoved` in `user.Store.ClearFactors`) | none |
| 2 | "An unlock: `UnlockUser`" (bump list) | TRUE | `users.sql` line 161 bumps; `cmd/server/unlock.go` line 135 calls `users.Unlock` after `ClearFactors` | none |
| 3 | `RemoveUserPasskey` bumps only when `end_connections` is true and a credential went (bump list) | TRUE | `webauthn.sql` lines 97 to 98: `WHERE users.id = $2 AND end_connections AND EXISTS (SELECT 1 FROM gone)` | none |
| 4 | The owner removing their own passkey does not bump; the same statement ends the owner's other sessions and keeps the one it was made from (bump list) | TRUE | Same statement: `ended` deletes `sessions.id <> keep_session` whenever a credential went, with no `end_connections` condition; `RemoveUserPasskey` is at `webauthn.sql` line 57 as the note says | none |
| 5 | Sign out everywhere, a suspected cloned key, and the first second factor use `EndSessionsOfUser` (bump list) | TRUE | `handleRevokeMySessions`: `sessions.EndForUser` without the box, `endSessionsAndConnections` with it; `handler_passkeys.go` line 552 (`ReasonPasskeySuspect`) and line 408 (`ReasonFactorEnrolled`); all reach `connectionstore.Store.EndSessions` or `sessionstore.Store.EndForUser`, which run `EndSessionsOfUser` | none |
| 6 | The four line citations under the list (`users.sql` 428 and 690, `password_reset.sql` 15, `oauth_connections.sql` 225) | TRUE | Name lines of `SetUserRoleUnlessLastAdmin`, `ClearFactors`, `RedeemPasswordResetToken`, `EndSessionsOfUser` | none |
| 7 | A factor write takes the row `FOR UPDATE` and reads the current epoch in `LockUserForFactorWrite`, cited to `users.sql` 638 (Decision) | TRUE | Line 638 is the name line; the statement returns `session_epoch = arg AS current ... FOR UPDATE` | none |
| 8 | A key insert reads the creator's row `FOR SHARE` and compares epochs, cited to `auth.sql` 1 and `Store.createAPIKey` (Decision) | TRUE | `auth.sql` lines 36 to 40 (`creator` CTE, `FOR SHARE`); `createAPIKey` returns `user.ErrSessionStale` when no row came back and the creator's epoch differs | none |
| 9 | "every rewrite of a session copies it from the session it replaces (`writeSession` and `startSession` in `handler_auth.go`)", cited to `Server.startSession` (Decision) | IMPRECISE | `writeSession` copies: `sd.Epoch = replaced.Epoch`. `startSession` does not copy: it takes `epoch` as a parameter (`sd.Epoch = epoch`), the value read in the same statement as the credential or returned by the statement that made the change. It serves sign-in and the two changes that hand the caller a new session (own password change, first second factor). The sentence and its citation pair the copy with the function that does not do it | See required fix 1 |
| 10 | A sign-in reads the epoch in the same row read as the credential (Decision) | TRUE | `startSession` comment: "the account's security epoch read in the same statement as that credential"; DESIGN.md says the same | none |
| 11 | The column is `BIGINT NOT NULL DEFAULT 0` on both tables, migration 000076 (Decision) | TRUE | `000076_mcp_connections.up.sql` lines 115 and 116 | none |
| 12 | A stale request can tell `400 invalid_current_password` from `401 session_ended`; DESIGN accepts it (Consequences) | TRUE | DESIGN.md, same section: "that the two answers tell a stale request which kind of recovery happened is accepted" | none |
| 13 | `EndSessionsOfUser` takes an optional `from_epoch` and returns no row when it is stale (Code) | TRUE | `oauth_connections.sql` lines 237 to 245: the `bumped` CTE is empty when `from_epoch` does not match, so the final `SELECT ... FROM bumped` has no row | none |
| 14 | Line citations `users.sql` 665, 735, 143 (Code) | TRUE | Name lines of `ClearMFA`, `AdminSetPassword`, `UnlockUser` | none |
| 15 | `epochFrom` reads the epoch from the session payload when a session is saved (Code) | TRUE | `sessionstore.go`: `epochFrom` returns `SessionData.Epoch`; `Store.Save` passes it as `AccountEpoch` | none |
| 16 | The owner's later factor changes do not bump (Decision) | TRUE | DESIGN.md: "The owner's later factor changes (a second authenticator or passkey, removing one of their own passkeys) do not" | none |
| 17 | `SetUserPasswordHash` writes only while the hash and the epoch are the ones the caller proved (bump list) | TRUE | `users.sql` lines 120 to 126 | none |
| 18 | First commit f3362c0c, 2026-11-30, with the quoted subject (header) | TRUE | `git show -s f3362c0c` | none |
| 19 | Seven tests pin it, each as described (Tests) | TRUE | Bodies re-read. `ASessionWrittenWhileTheChangeWaits`: per lifecycle operation, a session seeded while the change waits on the row does not load and approves nothing. `ASessionReMintedAfterTheChange`: a session seeded at the old epoch after the change does not load. `ASessionFromBeforeADisableOrDelete`: after enable or restore the old-epoch session stays dead, a fresh one loads. `TheFirstSecondFactorFromAStaleSession`: `ErrSessionEnded`, session, connection and epoch (2) unchanged. `FromTheCurrentEpochIsWritten`: TOTP first, TOTP replacing and a passkey are written at epoch 1. `QueuedBehindAnMFAReset`: four cases, each stale, nothing written. `WaitsForARecoveryOfItsCreator`: blocks on the creator's row, `ErrSessionStale`, no key, then succeeds at the new epoch | none |
| 20 | The question callout: the first-second-factor call path "was not traced in this note" (Consequences) | TRUE | True as a statement about the note, but the path exists and is short: `Server.writeSessionAfterNewFactor` in `backend/internal/server/handler_passkeys.go` passes `&asking.Epoch` to `endSessionsAndConnections`, which calls `connection.Service.EndSessionsAndConnections`, then `Store.EndSessions`, then `EndSessionsOfUser` with `from_epoch` | Close the question; see required fix 2 |

## Number recounts

- Statements in `backend/queries` that write `session_epoch + 1`: `SetUserPasswordHash`, `UnlockUser`, `DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`, `ClearMFA`, `ClearFactors`, `AdminSetPassword` (all `users.sql`), `RedeemPasswordResetToken`, `RemoveUserPasskey`, `EndSessionsOfUser`. Eleven. The note names all eleven and no other.
- 52 ms into a 93 ms request: `sessions.sql` lines 30 to 31. Correct.
- Seven tests: 4 in `session_epoch_test.go`, 2 in `factor_epoch_race_test.go`, 1 in `create_key_epoch_test.go`. Correct.
- Two kinds of escaping session: DESIGN names two. Correct.

## Gaps a rebuilder would have to guess

- `webauthn.sql` is named in the bump list in plain text and not in the citation line under the list.
- Which two writes use `startSession` with a new epoch (the own password change and the first second factor) is in DESIGN and not in the note.

## Diagram check

No diagram.

## Required fixes

1. Decision, the paragraph that starts "A sign-in reads the epoch". Old: `and every rewrite of a session copies it from the session it replaces (`writeSession` and `startSession` in `handler_auth.go`).` New: `and every other rewrite of a session copies it from the session it replaces (`writeSession` in `handler_auth.go`). `startSession` copies nothing: it is given the epoch read with the credential at a sign-in, or the epoch returned by the change that ended the account's sessions (the own password change, the first second factor).` Cite both `Server.writeSession` and `Server.startSession`.
2. Consequences, the question callout. Replace it with a statement: the first second factor calls `EndSessionsOfUser` with the asking session's epoch through `Server.writeSessionAfterNewFactor` and `connection.Service.EndSessionsAndConnections`, and `TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing` pins the stale case.

## Not checked

- Log output for any epoch value.
- The sign-in handlers that pass the epoch to `startSession` (the claim rests on the function comment and DESIGN).
- No Go test was executed in this pass.
