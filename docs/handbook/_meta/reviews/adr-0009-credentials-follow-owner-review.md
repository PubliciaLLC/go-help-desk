---
title: "Review: adr-0009-credentials-follow-owner"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0009-credentials-follow-owner

Accuracy review of [[adr-0009-credentials-follow-owner]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (security, keys, connections): every rule, enforcing symbol and test was opened.

## Verdict

**PASS WITH FIXES.** 26 claims checked: 0 wrong, 2 imprecise, 0 unverifiable. The owner ruling is quoted correctly from DESIGN.md, and the nine tests exist and pin what the note says. Both imprecise claims are omissions that would mislead a rebuilder and must be fixed before the note is marked reviewed.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Owner approval 2026-11-26, quoted from DESIGN (header) | TRUE | DESIGN.md, "A credential's life follows its owner's (C-03, F5)": "Approved by the owner (2026-11-26), replacing \"a change of role keeps the person's keys\" (2026-10-16)." | none |
| 2 | First in source in commit dc91f0d8, 2026-11-28 (header) | TRUE | `git log -1 dc91f0d8` | none |
| 3 | A disabled owner's key was refused and came back on re-enable (Context) | TRUE | DESIGN, "Revoke, not inert" | none |
| 4 | "Keys are cheap to issue again and dangerous to bring back" (Context) | TRUE | DESIGN: "keys are cheap to re-issue and dangerous to resurrect" | none |
| 5 | Role change: keys with a scope outside the new ceiling go; all go for `user`; an unlisted scope string goes on any change (Decision) | TRUE | DESIGN table; `SetUserRoleUnlessLastAdmin` comment in `users.sql`; `TestSetRole_DemotionRevokesKeysOutsideTheRole` | none |
| 6 | The statement deletes "the account's credentials that the new state no longer allows", and for a role change the note lists API keys only (Decision) | IMPRECISE | A role change that changes the role, a promotion included, also ends every session, every MCP connection and every approved request whose code is unspent, whether or not the new role would allow them. DESIGN, "Connections die with the owner's authority, and with recovery": each of these "deletes every connection of the account ... and ends the account's sessions in that statement too", first item "a change of role, only when the role is different". Pinned by `TestLifecycle_DeletesConnectionsAndPendingCodes`, case "role change that is a promotion" | See required fix 1 |
| 7 | Disable and soft delete: all keys, connections, pending codes, sessions (Decision) | TRUE | DESIGN table and the same section; `TestDisable_RevokesKeys_EnableRestoresNone`; lifecycle tests | none |
| 8 | Re-enable restores nothing (Decision) | TRUE | `TestDisable_RevokesKeys_EnableRestoresNone`, `TestLifecycle_ReenableRestoresNothing` | none |
| 9 | The ceiling is `auth.KeyCeiling`, the strings of `auth.ScopesForRole` (Decision) | TRUE | `backend/internal/domain/auth/scope.go`, `KeyCeiling` | none |
| 10 | `user.NewService` panics on a nil ceiling (Decision) | TRUE | `service.go` line 77: `panic("user.NewService: a key ceiling is required")` | none |
| 11 | The key insert reads the owner `FOR SHARE` and refuses disabled, deleted, service account, requester, or a changed role (Decision) | TRUE | `CreateAPIKey` in `backend/queries/auth.sql`, the `owner` CTE | none |
| 12 | A create that overlaps a change is caught by the lifecycle write's second delete (Decision) | TRUE | `lifecycleWrite` step 2, `sweepKeys`; `auth.sql` comment lines 27 to 31 | none |
| 13 | `APIKeyAuth` refuses a key whose owner is not active or whose role has an empty ceiling (Decision) | TRUE | `backend/internal/middleware/auth.go`: `!u.IsActive()` and `len(auth.ScopesForRole(...)) == 0`, both fall through with no actor | none |
| 14 | OAuth tokens read the owner's current role on each request (Decision) | TRUE | `BearerAuth`: `Role: u.Role` from the lookup; it also requires `u.IsActive()` and `u.ServiceAccount` | none |
| 15 | The three lifecycle statements, each with a second delete in the store's transaction (Decision) | TRUE | `users.sql` lines 287, 391, 428; `userstore.go` `lifecycleWrite` | none |
| 16 | "The reason is one of `role_change`, `disabled` or `deleted`" (plus `upgrade` from the migration) (Decision) | IMPRECISE | `api_keys_revoked` is also written with `key_revocation_reason` `password_reset`: `Store.AdminSetPassword` passes `user.ConnReasonPasswordReset` to `lifecycleWrite` and sets `sweepKeys` when the administrator ticks "also revoke API keys". Pinned by `TestAdminPasswordReset_RevokesKeysInItsTransaction`. ADR-0005 records this path | See required fix 2 |
| 17 | The entry is written in the same transaction; if it cannot be written the change is undone (Decision) | TRUE | `lifecycleWrite` step 4; DESIGN "Audited" bullet | none |
| 18 | A disabled account's webhooks pause until re-approved (Consequences) | TRUE | DESIGN, "Disabling pauses the account's webhooks" | none |
| 19 | One key survives: created in the window of a change to a role that still covers its scopes (Consequences) | TRUE | DESIGN: "The one survivor is by design" | none |
| 20 | The 25-key cap counts expired keys (Consequences) | TRUE | DESIGN; `CreateAPIKey` counts all keys of the account | none |
| 21 | Alternatives 1 to 3 are named in DESIGN | TRUE | "replacing \"a change of role keeps the person's keys\""; "Revoke, not inert"; "the alternative, a ceiling that silently revokes every key on every role change" | none |
| 22 | `TestSetRole_DemotionRevokesKeysOutsideTheRole` | TRUE | Three subtests: admin to staff keeps two keys and deletes two with one `role_change` entry; staff to requester deletes all; staff to administrator deletes nothing | none |
| 23 | `TestLifecycle_DeletesConnectionsAndPendingCodes`, `TestLifecycle_ReenableRestoresNothing`, `TestLifecycle_ConcurrentWithATokenSpend` | TRUE | All three exist; the first is table-driven over role change, promotion, disable, delete, password reset, MFA reset, unlock and reset-factors | none |
| 24 | `TestAPIKeyAuth_DisabledUser_AttachesNoActor` | TRUE | Active owner authenticates; disabled owner does not | none |
| 25 | `TestBearerAuth_ActorRoleIsTheUsersStoredRole`, `TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody` | TRUE | Actor role equals the service user's stored role; a requester-owned key and an unrecognised role give no actor | none |
| 26 | `TestCreateAPIKeyFromSession_WaitsForARecoveryOfItsCreator` pins "a create waits for a recovery of its creator" | TRUE | It does. Note that this is the security epoch of the creator (ADR-0007), not the owner's lifecycle that this ADR is about | none |

## Alternatives, reversal, date and decider

- All three alternatives are in DESIGN. Correct.
- "What would reverse it" is accurate and names the owner ruling.
- Date and decider are sourced to DESIGN's own sentence.

## Gaps a rebuilder would have to guess

- The refusal codes of the insert: `409 conflict` for a changed role, `400 user_disabled`, `400 requester_cannot_own_key`, `409 too_many_keys` (DESIGN). The note says "refuses" only.
- Enable, unlock and restore delete nothing (DESIGN). The note covers re-enable only.
- Migration "000072" deletes the keys of deleted, disabled and requester owners at upgrade and writes the `upgrade` entries. The note mentions `upgrade` and has an empty `migrations` list.
- A key with no scopes stays on a role change other than to `user` (query comment). Edge case, not in the note.
- No cited test shows a key create waiting for a disable of its owner; test 26 is about the creator's epoch. Either name such a test or add a question callout.
- The title says "ended in the same statement". The second delete is a second statement in the same transaction; the Decision says so correctly.

## Diagram check

No diagram.

## Required fixes

1. Decision, first bullet. Old: `Role change: the API keys holding a scope outside the new role's ceiling.` New: `Role change, only when the role really changes: the API keys holding a scope outside the new role's ceiling, and every session, every MCP connection and every approved request whose code is unspent, a promotion included.` Cite "Connections die with the owner's authority, and with recovery" and `TestLifecycle_DeletesConnectionsAndPendingCodes`. Also change the lead sentence so it does not say that only what "the new state no longer allows" is deleted.
2. Decision, audit paragraph. Old: `The reason is one of role_change, disabled or deleted, the constants in domain/user/connection_reasons.go.` New: `For the three lifecycle changes the reason is role_change, disabled or deleted. The same entry is written with password_reset when an administrator's password reset also revokes the account's keys (ADR-0005).`
3. Frontmatter. `migrations: ["000072"]`.

## Open questions in the note

The one question (the promotion branch was not traced) can be closed: `SetUserRoleUnlessLastAdmin`'s comment and `TestSetRole_DemotionRevokesKeysOutsideTheRole` ("staff to administrator: nothing goes, nothing is recorded") cover it.

## Not checked

- `RevokeAPIKeysOutsideScopes`, the second-delete statement, line by line.
- The webhook pause rule under Credential Scopes.
- `TestLifecycle_ConcurrentWithATokenSpend` body (existence only).
