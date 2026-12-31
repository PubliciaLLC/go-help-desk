---
title: "ADR-0007: Each account has a security epoch, and a session minted under an older epoch is dead"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/queries/sessions.sql
  - backend/queries/users.sql
  - backend/queries/oauth_connections.sql
  - backend/queries/password_reset.sql
  - backend/queries/webauthn.sql
  - backend/queries/auth.sql
  - backend/internal/domain/user/user.go
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/internal/database/authstore/authstore.go
design_sections:
  - Connections die with the owner's authority, and with recovery
migrations: ["000076"]
openapi_tags: []
aliases: [ADR-0007, security epoch]
---
# ADR-0007: Each account has a security epoch, and a session minted under an older epoch is dead

- **Decision status:** Proposed
- **Date:** 2026-11-30 (the decision first appears in source in commit f3362c0c, "fix(sessions): a per-account security epoch, so no session a recovery should have ended can act after it"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. DESIGN describes the problem and the fix and names no owner ruling.

## Context

ADR-0006 ends sessions by deleting their rows. A delete ends only the rows that exist when the delete runs. DESIGN names two kinds of session that escape it:

- A session written while the change was waiting for the account's row. The change's snapshot is older than the write.
- A session minted after the change commits, by a request that was authenticated before it. A step-up, an enrolment step or a sign-in that read the password hash before a reset can all do this.

Both kinds survive a delete and then act. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") The earlier code had the same gap for the role. A request in flight could mint a new session carrying the role it read before a demotion. The `sessions.sql` comment records a measured case, where a demotion landed 52 ms into a 93 ms request. (src: backend/queries/sessions.sql:1)

DESIGN does not name a rejected alternative. It states the gap and the fix, which is the epoch.

## Decision

Each account carries a security epoch in `users.session_epoch`. Every recovery or lifecycle change adds one to it, in the same statement as the change. Each session row carries the epoch it was minted under, in `sessions.account_epoch`. A session with an owner loads only while its epoch equals the owner's current epoch. A session with no owner yet has no epoch check. A session from before a recovery therefore does not load again, and a write that waits on the account's row re-reads the epoch after the recovery commits. (src: backend/queries/sessions.sql:1) (src: backend/internal/domain/user/user.go#User.SessionEpoch) (src: backend/internal/database/sessionstore/sessionstore.go#epochFrom)

The statements that bump the epoch, with the query that makes each change:

- A role change, only when the role really changes: `SetUserRoleUnlessLastAdmin`. The same statement clears `domain_exempt`, because only an administrator can hold the allowed-domain exemption (the CHECK `users_domain_exempt_admin_only`) and a demotion would otherwise be refused. (src: backend/queries/users.sql:453)
- A disable: `DisableUserUnlessLastAdmin`. A soft delete: `SoftDeleteUserUnlessLastAdmin`.
- An administrator's MFA reset, and the server console's `reset-factors` and `unlock` commands: `ClearFactors`, which clears the authenticator and every passkey, and the TOTP failed-attempt count and lock with them (S-34: a kept lock would refuse the re-enrolment the reset exists for) (`reset-factors` and `unlock` call it on the user store with no actor). The older `ClearMFA` query also adds one to the epoch, but no non-test Go code calls it any more: #738 removed `userstore.Store.ClearMFA`, which was its only caller, and the query is left in `queries/users.sql`. (src: backend/queries/users.sql:760) (src: backend/queries/users.sql:735) (src: backend/cmd/server/resetfactors.go#resetFactors)
- An administrator's password set: `AdminSetPassword`, which also sets `must_change_password`, so the account changes the password the administrator chose at its next sign-in. A password reset by link: `RedeemPasswordResetToken`. (A change of address moves no epoch; a reset link mailed to the old address is refused by comparing the address when it is spent.)
- An unlock: `UnlockUser`, run after `ClearFactors` in the same command (src: backend/cmd/server/unlock.go#unlock).
- The person's own password change: `SetUserPasswordHash`, which writes only while the hash and the epoch are the ones the caller proved.
- An administrator removing a passkey: `RemoveUserPasskey`, called with `end_sessions` true. The statement bumps the epoch only when `end_sessions` is true and a credential went. The owner removing their own passkey does not call that statement. `userstore.RemoveOwnPasskey` deletes the credential, and bumps the epoch (through `signOutOthers`, which runs `BumpSessionEpoch`) only when the owner's "sign out my other sessions" box is set. Without the box it deletes the sessions that do not prove a factor the account still holds, with no bump. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/queries/webauthn.sql:57)
- Sign out everywhere: without the box `Store.EndForUser` runs `EndSessionsOfUser`; with the "Also disconnect connected apps" box the same statement runs inside the connection service's transaction (`Server.endSessionsAndConnections`). A refused sign-in with a suspected cloned key (`Server.refuseSuspectedClone`) ends the sessions and connections the same way. Both pass no `from_epoch`. (src: backend/internal/database/sessionstore/sessionstore.go#Store.EndForUser) (src: backend/internal/server/handler_me_sessions.go#Server.endSessionsAndConnections) (src: backend/internal/server/handler_passkeys.go#Server.refuseSuspectedClone) The first second factor does not bump the epoch (see the first-factor paragraph under Consequences).

Binding an account to a single sign-on identity does not move the epoch and ends no session. That covers the first SAML or OIDC sign-in that links a local account, a SAML relink (including one an administrator confirms with their password), and an administrator's Clear binding (`ClearSSOBinding`): the link and relink statements write the subject and the display name, and Clear binding empties the subjects (and sets `updated_at`); none touches the account's password, factors, role or epoch, so those stay as they were. (src: backend/queries/users.sql:952) (src: backend/queries/users.sql:1002) (src: backend/queries/users.sql:1021) (src: backend/queries/users.sql:1044) (src: backend/queries/users.sql:1068) (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding)

Where each statement is: `SetUserRoleUnlessLastAdmin` (src: backend/queries/users.sql:453), `DisableUserUnlessLastAdmin` (src: backend/queries/users.sql:312), `SoftDeleteUserUnlessLastAdmin` (src: backend/queries/users.sql:416), `ClearFactors` (src: backend/queries/users.sql:760), `AdminSetPassword` (src: backend/queries/users.sql:809), `UnlockUser` (src: backend/queries/users.sql:149), `SetUserPasswordHash` (src: backend/queries/users.sql:93), `RedeemPasswordResetToken` (src: backend/queries/password_reset.sql:20), `EndSessionsOfUser` (src: backend/queries/oauth_connections.sql:225), `BumpSessionEpoch` (src: backend/queries/users.sql:830) and `RemoveUserPasskey` (src: backend/queries/webauthn.sql:57).

The writes that add a way into the account check the epoch under the account's lock. A factor write takes the account's row with `FOR UPDATE` and reads the current epoch in `LockUserForFactorWrite`. An API key insert reads the creator's row `FOR SHARE` and compares the creator's epoch with the one the session was minted under. An OAuth client create, and a client secret rotation, take the acting account's row `FOR SHARE` through `LockUserForCredentialWrite` and refuse with `user.ErrSessionStale` when the epoch has moved (`Store.CreateOAuthClientFromSession`, `Store.RotateOAuthClientSecretFromSession`). `LockUserForFactorWrite` is at (src: backend/queries/users.sql:691), `LockUserForCredentialWrite` at (src: backend/queries/users.sql:718) and the key insert at (src: backend/queries/auth.sql:1); the Go side is (src: backend/internal/database/tx.go#LockForFactorWrite) (src: backend/internal/database/tx.go#LockForCredentialWrite) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey).

An owner's own factor change moves the epoch only when the "sign out my other sessions" box is set and the change ends the other sessions by that box. Removing a passkey does that whenever the box is set (`userstore.RemoveOwnPasskey`). Adding a factor does it only when it replaces an existing authenticator (`userstore.SetSessionMFA`). Both go through `signOutOthers`, which runs `BumpSessionEpoch`. The session the change was made from is kept, and the handler re-mints it under the epoch the change returns. Without the box, the change deletes only the sessions that do not prove a factor the account holds, and does not bump. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") (src: backend/internal/database/userstore/factor_change.go#signOutOthers)

A sign-in reads the epoch in the same row read as the credential it checks (`startSession`), and a re-mint of a session copies it from the session it replaces (`writeSession` through `rotateSession`), so a request authenticated before a recovery mints a session that is dead on arrival. A change that has already ended every session of the account, the caller's own included (the own password change), mints the caller's new session under the epoch that change produced (`startFreshSession`), and an owner's factor change that keeps the caller's row re-mints it under the new epoch (`reissueSession`). Neither is a sign-in: the session keeps its end. The columns are `users.session_epoch` and `sessions.account_epoch`, `BIGINT NOT NULL DEFAULT 0`, both added by migration 000076, `000076_mcp_connections`. (src: backend/internal/server/handler_auth.go#Server.startSession) (src: backend/internal/server/handler_auth.go#Server.writeSession) (src: backend/internal/server/handler_auth.go#Server.startFreshSession) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:115) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:116)

The epoch is internal. No response, cookie or entry shows it. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")

## Consequences

- A session that predates a recovery never loads, and a request with it is refused as unauthenticated. A session that predates a recovery also cannot approve a connection after it: `ApprovingSessionLive` checks that the session exists and that its epoch is the account's. (src: backend/queries/oauth_connections.sql:82)
- A request that was already past authentication when a recovery committed still runs its handler. The writes that matter in such a handler check the epoch at the write, one by one. Other writes from that request land as they would have a moment earlier. DESIGN states this limit. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- A stale request learns that a recovery happened, from the difference between `400 invalid_current_password` and `401 session_ended`. DESIGN accepts this, because the session is dead either way. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- The epoch costs one column compared in the join that the session read already makes.

The first second factor does not bump the epoch, and DESIGN and the code agree on it at 075d1109. DESIGN says a first factor deletes, by id, the sessions that no longer prove a factor the account holds, moves no epoch of its own, and no longer ends connections by itself (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery"). Both first-factor paths do exactly that: a first passkey (`userstore.EndOthersOnFirstFactor`, called from `webauthnstore.CreateFromSession`) and a first TOTP (`userstore.SetSessionMFA`). Each runs under the account's row lock that `LockUserForFactorWrite` takes after the epoch check, so a stale session writes nothing (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing). (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA)

> [!question] The comment on the `EndSessionsOfUser` query still lists "the first second factor" among the flows that call it, and describes a `from_epoch` for that caller. At 075d1109 neither first-factor path calls it, and both of its callers pass no `from_epoch`. Should the comment be corrected to match the code? (src: backend/queries/oauth_connections.sql:225) (src: backend/internal/server/handler_me_sessions.go#Server.endSessionsAndConnections)

## Since then

`ClearUnreadableMFA` is one more statement that bumps the epoch. The operator's `adopt-secrets-key` command runs it for an account whose stored TOTP secret cannot be opened under the current key. It clears the secret and its fingerprint, disables the factor, and adds one to `session_epoch` in the same statement, so the account's sessions stop loading. The rule of the Decision is unchanged: every recovery or lifecycle change bumps the epoch in its own statement. (src: backend/queries/users.sql:211) (src: backend/internal/database/atreststore/adopt.go#adopt) (src: backend/internal/database/atreststore/open.go#usersLocations)

> [!question] No test was read that asserts the epoch bump in `ClearUnreadableMFA`. This paragraph states it from the query text.

## Alternatives rejected

DESIGN names no alternative. It states that deleting session rows alone leaves the two windows described in the Context. The rejected approach is therefore described by its gap, not by a named proposal.

## Code that enforces it

- `GetSession` query: the epoch predicate `s.account_epoch = u.session_epoch`. (src: backend/queries/sessions.sql:1)
- `User.SessionEpoch`: the account's epoch as read. (src: backend/internal/domain/user/user.go#User.SessionEpoch)
- `epochFrom`: reads the epoch from the session payload when a session is saved. (src: backend/internal/database/sessionstore/sessionstore.go#epochFrom)
- `Store.createAPIKey`: refuses a key whose creator has moved on. (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)
- `EndSessionsOfUser`: takes an optional `from_epoch`, and returns no row when that epoch is stale. (src: backend/queries/oauth_connections.sql:225)
- `BumpSessionEpoch`: moves the epoch on for an owner's factor change that signs out the other sessions, without touching anything else. (src: backend/queries/users.sql:830)
- `LockUserForCredentialWrite`: the epoch check for an OAuth client create or secret rotation. (src: backend/queries/users.sql:718)
- `LockUserForFactorWrite`: the epoch check for a factor write. (src: backend/queries/users.sql:691)
- The statements listed in the Decision, each of which bumps the epoch in the same statement as its change. (src: backend/queries/users.sql:760) (src: backend/queries/users.sql:809) (src: backend/queries/users.sql:149)

## Tests that pin it

- (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead): a session written while the change waited is dead afterwards.
- (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionReMintedAfterTheChangeIsDead): a session minted after the change by an in-flight request is dead.
- (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards): a session from before a disable or delete stays dead.
- (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing): the first second factor from a stale session writes nothing.
- (test: backend/internal/database/userstore/factor_epoch_race_test.go#TestFactorWrite_FromTheCurrentEpochIsWritten): a factor write from the current epoch is written.
- (test: backend/internal/database/userstore/factor_epoch_race_test.go#TestFactorWrite_QueuedBehindAnMFAResetWritesNothing): a factor write queued behind an MFA reset writes nothing.
- (test: backend/internal/database/authstore/create_key_epoch_test.go#TestCreateAPIKeyFromSession_WaitsForARecoveryOfItsCreator): a key created from a session waits for a recovery of its creator.

## Do not "fix"

- Do not replace the epoch with session-row deletes alone. DESIGN shows that this leaves the two windows in the Context.
- Do not remove the epoch check from a factor write or from the key insert, even when the write seems to run after its own delete. A request in flight can be past its authentication.
- Do not bump the epoch on the person's own factor changes made without the "Sign out my other sessions" box (a first factor, a later add, a replacement or a removal without it). DESIGN says those keep the session they were made from; with the box, a replacement or a removal bumps through `signOutOthers`.

## What would reverse it

A decision that a recovery may leave in-flight requests alive, with the window that DESIGN describes accepted as a risk. That would be a new ADR, and the `[[accepted-risks]]` note would need the risk listed.

## Sources

- (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- (src: backend/queries/sessions.sql:1)
- (src: backend/queries/users.sql:760)
- (src: backend/queries/oauth_connections.sql:225)
- (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)
- (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead)
- Introducing commit f3362c0c (2026-11-30), cited for the date only.
