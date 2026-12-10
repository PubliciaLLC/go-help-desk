---
title: "Review: adr-0007-security-epoch"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0007-security-epoch

Accuracy review of [[adr-0007-security-epoch]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, sessions): every statement in the bump list, every enforcing symbol and every test was opened.

## Verdict

**FAIL.** 28 claims checked: 1 wrong, 1 imprecise, 0 unverifiable. The mechanism is described correctly and the list of epoch-bumping statements is complete (all eleven statements in `backend/queries` that write `session_epoch + 1` are listed). One line of that list names the wrong statement for the administrator's MFA reset, against both the code and DESIGN.md. A zero-tolerance note passes with 0 wrong.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit f3362c0c, 2026-11-30 (header) | TRUE | `git log -S"session_epoch" -- backend/queries` gives f3362c0c | none |
| 2 | DESIGN names two kinds of session that escape a delete (Context) | TRUE | DESIGN.md, "Connections die with the owner's authority, and with recovery", paragraph "Sessions and the security epoch" | none |
| 3 | The role had the same gap; a demotion landed 52 ms into a 93 ms request (Context) | TRUE | `backend/queries/sessions.sql` lines 23 to 31 | none |
| 4 | DESIGN does not name a rejected alternative (Context; Alternatives) | TRUE | The paragraph states the gap and the fix only | none |
| 5 | `users.session_epoch` and `sessions.account_epoch` (Decision); migration "000076" (frontmatter) | TRUE | `000076_mcp_connections.up.sql` lines 115 and 116, both `BIGINT NOT NULL DEFAULT 0` | none |
| 6 | A session with an owner loads only while its epoch equals the owner's; no owner, no check (Decision) | TRUE | `GetSession`, `sessions.sql` lines 49 to 50 | none |
| 7 | A role change bumps only when the role really changes: `SetUserRoleUnlessLastAdmin` (list) | TRUE | `users.sql` line 462 and the predicate `t.role IS DISTINCT FROM sqlc.arg(role)` | none |
| 8 | Disable and soft delete bump (list) | TRUE | `users.sql` lines 367 and 403 | none |
| 9 | "An administrator's MFA reset: `ClearMFA`. The factor reset that also clears passkeys: `ClearFactors`." (list) | WRONG | The administrator's MFA reset is `user.Service.ResetMFA`, which calls `s.store.ClearFactors` (`backend/internal/domain/user/service.go` line 1493). `ClearMFA` bumps the epoch in its SQL (`users.sql` line 676) but nothing calls it: `Store.ClearMFA` in `userstore.go` has no caller outside tests and is not in the `user.Store` interface. DESIGN.md says the same in the section the note cites: "an administrator's MFA reset (`ClearFactors`, which the server console's `reset-factors` and `unlock` use too; `ClearMFA` has no caller)" | See required fix 1 |
| 10 | `AdminSetPassword` and `RedeemPasswordResetToken` bump (list) | TRUE | `users.sql` line 740; `password_reset.sql` line 46 | none |
| 11 | `UnlockUser` bumps (list) | TRUE | `users.sql` line 161 | none |
| 12 | `SetUserPasswordHash` writes only while the hash and the epoch are the ones the caller proved (list) | TRUE | `users.sql` lines 120 to 126: `password_hash = verified_hash AND session_epoch = arg` | none |
| 13 | An administrator removing a passkey bumps: `RemoveUserPasskey` (list) | TRUE | `webauthn.sql` lines 93 to 99, only when `end_connections` is true and a credential went | none |
| 14 | Sign out everywhere, a suspected cloned key and the first second factor: `EndSessionsOfUser` (list) | TRUE | `oauth_connections.sql` lines 225 to 245 and its comment; callers `sessionstore.Store.EndForUser` and `connectionstore.Store.EndSessions` | none |
| 15 | The list is complete | TRUE | grep for `session_epoch` across `backend/queries/*.sql`: eleven statements add one, and all eleven are in the note | none |
| 16 | The nine `.sql` line citations point at the statements named | TRUE | `users.sql` 143, 428, 638, 665, 690, 735; `password_reset.sql` 15; `oauth_connections.sql` 225; `auth.sql` 1: each is the `-- name:` line of that statement | none |
| 17 | A factor write takes the row `FOR UPDATE` and reads whether the epoch is current in `LockUserForFactorWrite` (Decision) | TRUE | `users.sql` lines 662 to 663: returns `session_epoch = arg AS current ... FOR UPDATE` | none |
| 18 | A key insert reads the creator's row `FOR SHARE` and compares epochs (Decision) | TRUE | `auth.sql` lines 36 to 43, the `creator` CTE | none |
| 19 | `Store.createAPIKey` refuses a key whose creator has moved on (Code) | TRUE | `authstore.go`: zero rows and a changed creator epoch is `user.ErrSessionStale` | none |
| 20 | The owner's later factor changes do not bump (Decision) | TRUE | DESIGN.md, same paragraph; `RemoveUserPasskey` comment "The owner's own removal keeps it" | none |
| 21 | "The epoch is internal. No response, cookie or log entry shows it." (Decision) | IMPRECISE | No citation. DESIGN.md says "no response, cookie or entry shows it"; "log entry" is the note's wording. The cookie part is true (the cookie carries only the id). Logs were not searched | Cite DESIGN and use its word, "entry" |
| 22 | A request already past authentication still runs; only the listed writes check the epoch (Consequences) | TRUE | DESIGN.md, same paragraph | none |
| 23 | A stale request can tell `400 invalid_current_password` from `401 session_ended`; DESIGN accepts it (Consequences) | TRUE | DESIGN.md: "that the two answers tell a stale request which kind of recovery happened is accepted" | none |
| 24 | `TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead` | TRUE | For every lifecycle operation: holds the row, seeds a session while the change waits, asserts it does not load and cannot approve | none |
| 25 | `TestEpoch_ASessionReMintedAfterTheChangeIsDead` | TRUE | Re-mints at the old epoch after the change; does not load | none |
| 26 | `TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards` | TRUE | Disable then enable, delete then restore; the old-epoch session stays dead and a fresh one loads | none |
| 27 | `TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing` | TRUE | `EndSessionsAndConnections` with a stale `from` is `ErrSessionEnded`; session, connection and epoch unchanged | none |
| 28 | `TestFactorWrite_FromTheCurrentEpochIsWritten`, `TestFactorWrite_QueuedBehindAnMFAResetWritesNothing`, `TestCreateAPIKeyFromSession_WaitsForARecoveryOfItsCreator` | TRUE | First: writes succeed at epoch 1 after one reset. Second: four cases (TOTP first, TOTP replacing, passkey first, passkey later) all `ErrSessionStale`, nothing written. Third: the insert blocks on the creator's row, then `ErrSessionStale`, no key; a retry at the new epoch succeeds | none |

## Alternatives, reversal, date and decider

- The note says plainly that DESIGN names no alternative and describes the rejected approach by its gap. That is the correct way to mark it as inferred.
- "What would reverse it" is accurate.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- Column type and default (`BIGINT NOT NULL DEFAULT 0`) are not in the note; a link to the data note would do.
- How a session gets its epoch: a sign-in reads it in the same row read as the credential, and every rewrite copies it from the session being replaced (`writeSession`, `startSession` in `handler_auth.go`; DESIGN says so). The note cites `epochFrom` only.
- `ApprovingSessionLive` (`oauth_connections.sql` line 82) is the epoch check that stops a stale session approving a connection. The Consequences state the effect and cite nothing.
- `EndSessionsOfUser` takes an optional `from_epoch` and returns no row when it is stale. The first-second-factor test depends on it.
- `RemoveUserPasskey` ends the other sessions on the owner's own removal too (keeping one), without bumping the epoch.

## Diagram check

No diagram.

## Required fixes

1. Decision, the bump list. Old: `An administrator's MFA reset: ClearMFA. The factor reset that also clears passkeys: ClearFactors.` New: `An administrator's MFA reset, and the console's reset-factors and unlock: ClearFactors, which clears the authenticator and the passkeys. ClearMFA also adds one to the epoch, but nothing calls it.` Keep both `users.sql` citations.
2. Decision, last paragraph. Old: `No response, cookie or log entry shows it.` New: `No response, cookie or entry shows it.` with a `spec:` citation to "Connections die with the owner's authority, and with recovery".
3. Consequences, first bullet. Cite `backend/queries/oauth_connections.sql:82` for "cannot approve a connection after it".

## Open questions in the note

The one question (the first-second-factor call path was not traced) is real but can be closed: `connection.Service.EndSessionsAndConnections` passes `from` to `st.EndSessions` (`backend/internal/domain/connection/grants.go` line 143), and the test above drives exactly that path. The handler that supplies `from` was not traced in this review either.

## Not checked

- The handlers that call `EndSessionsAndConnections` for the first second factor and the suspected clone.
- Log output for any epoch value.
