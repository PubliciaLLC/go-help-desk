---
title: Credential lifecycle recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Credential lifecycle recheck review

Second-pass accuracy review of [[credential-lifecycle]] at the pinned commit, after one of the two first-round records failed it ([[credential-lifecycle-second-review]]; [[credential-lifecycle-review]] passed it with fixes). Reviewer: Fable. Zero-tolerance note (authorization, data model). Every finding of both records was traced to the SQL and the Go again, and a new sample was drawn that is weighted to the text the fixer added. The note was not edited.

## Summary verdict

**PASS.** 30 claims checked: 30 true, 0 wrong, 0 imprecise, 0 unverifiable. The first-round wrong claim (the administrator's key ceiling is "every scope") is fixed: the note now gives the ceiling as `auth.All()`, with the two accepted-but-not-offered scopes named, and the numbers were recounted. Every required and recommended fix of both records is in the note and matches the code.

No scratch database was built and no database-backed test was run (another agent uses the shared database). The claims here are about statements and code, which were read.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| X1, Concepts: "Administrators: every scope." | WRONG | every scope the catalogue offers (`auth.All()`): `:read` for each of the 13 resources and `:write` for 9; `users:write` and `settings:write` are accepted on a stored key but in no ceiling | FIXED, TRUE | `domain/auth/scope.go#All`: one read scope per resource, a write scope when `offeredWritable(r)`; `offeredWritable` is `writable(resource) && resource != ResourceUsers && resource != ResourceSettings`. Recount: 13 resource constants (`tickets`, `users`, `groups`, `categories`, `tags`, `canned_responses`, `sla`, `settings`, `plugins`, `webhooks`, `credentials`, `audit`, `requester_search`); `audit` and `requester_search` have no write scope, so 11 writable, less 2, is 9 |
| Rule 4: "a promotion deletes no key whose scopes are all known" | IMPRECISE | "all in `auth.All()`"; a scope outside every ceiling goes on any change; a promotion to staff deletes a key with a valid scope outside the staff list | FIXED, TRUE | `backend/queries/users.sql`, `SetUserRoleUnlessLastAdmin`: `revoked` deletes where `cardinality(keep_scopes) = 0 OR NOT (k.scopes <@ keep_scopes)`; the ceiling is the only test |
| F2 / G7, rule 1: "unless the account is the last active administrator" | IMPRECISE | "unless no other active administrator exists (the statement counts active administrators other than this account and needs at least one, whatever this account's role)" | FIXED, TRUE | `DisableUserUnlessLastAdmin`, `upd`: `AND (SELECT count(*) FROM admins WHERE admins.admin_id <> sqlc.arg(id)) > 0`, with no test of the target's role |
| F1 / G8, rule 7: the connection sweep "always" | IMPRECISE | skipped when the role statement reports `role_changed` false | FIXED, TRUE | `database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin`: `if !changed { return 0, nil }` in the connection sweep |
| G5, rule 7 and rule 11: which callers sweep keys | gap | disable, delete, role change, and an administrator's password set with "also revoke API keys"; the others pass none | FIXED, TRUE | `lifecycleWrite` callers and their `sweepKeys` argument: `DisableUnlessLastAdmin`, `SoftDeleteUnlessLastAdmin`, `SetRoleUnlessLastAdmin` pass one; `AdminSetPassword` passes one only when `revokeKeys`; `ClearMFA`, `ClearFactors`, `RemovePasskey`, `Unlock` pass `nil`; `SetPasswordHash` passes none |
| X5, Events: `password_reset` not in DESIGN.md's C-03 list | IMPRECISE (not flagged) | a question callout states the difference | FIXED, TRUE | `#Store.AdminSetPassword` passes `user.ConnReasonPasswordReset` |
| X9, Security notes: "cannot revive a key a compromised account made" | IMPRECISE | "a re-enabled account does not get back a key it held when it was disabled or deleted; a key made after it is enabled again is not affected", with a spec citation | FIXED, TRUE | rule 10; the statements delete rows |
| X7, callout: the ADR's "only when the role really changes" | gap | added to the callout | FIXED, TRUE | rule 3: the `held` branch deletes keys outside the ceiling with no role change |
| G1: the connection entry not named | gap | action `connections_revoked` on entity type `user`, `connections_revoked` and `connection_reason` in `after` | FIXED, TRUE | `domain/connection/entries.go#UserRevokedEntry`; `ActionUserRevoked = "connections_revoked"`, `EntityUser = "user"` |
| G2, G3, rule 14: messages, order, the fall-through | gap | the three messages, the order of judgement, and "A refusal whose cause has gone by the re-read is `409 conflict` ... unless the count itself is at the cap" | FIXED, TRUE | `server/handler_admin_credentials.go#keyCreateError` (messages word for word); `database/authstore/authstore.go#Store.createAPIKey` (creator's epoch first), `#refusal` (deleted, disabled, service account, requester, changed role, count, then `ErrRoleChanged`) |
| Rule 12 note: the audit write is best effort | gap | stated | FIXED, TRUE | `server/handler_me_sessions.go#Server.handleRevokeMySessions` calls `s.writeAudit` after the revocation |
| X3, introduction: holds for a role change only when the role really changes | gap | "A role change to the role the account already holds ends no session and no connection." | FIXED, TRUE | `ended`, `connections` and `pending` delete `USING upd` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| 1 | Rule 1: sets `disabled`, adds one to `session_epoch`, deletes keys, sessions, `oauth_grants`, `oauth_authorization_requests` | TRUE | the CTEs `upd`, `revoked`, `ended`, `connections`, `pending`, read in full |
| 2 | Rule 6: every active administrator row locked `FOR UPDATE`, ordered by id | TRUE | the `admins` CTE: `WHERE u.role = 'admin' AND u.deleted_at IS NULL AND u.disabled = FALSE ORDER BY u.id FOR UPDATE` |
| 3 | Rule 5: a nil ceiling list becomes an empty one, because a NULL array deletes nothing | TRUE | `SetRoleUnlessLastAdmin`: `if keepScopes == nil { keepScopes = []string{} }` and its comment |
| 4 | Rule 7: `RevokeAPIKeysOutsideScopes` runs for a role change in every case | TRUE | the `sweepKeys` closure has no `changed` test |
| 5 | Rule 11: an administrator's password set is `password_reset` | TRUE | `AdminSetPassword`: `user.ConnReasonPasswordReset` |
| 6 | Rule 11: the owner's own password change sweeps connections only with the box | TRUE | `SetPasswordHash`: the sweep is replaced when `!disconnectApps`; reason `ConnReasonOwnerPassword` |
| 7 | Rule 11: an administrator removing a passkey | TRUE | `RemovePasskey`: `lifecycleWrite` only when `endConnections`; reason `ConnReasonPasskeyRemoved` |
| 8 | Rule 11: the console unlock has no actor | TRUE (the note does not state it) | `Unlock`: `lifecycleWrite(ctx, id, nil, user.ConnReasonUnlocked, ...)` |
| 9 | Rule 12: `500 apps_not_disconnected`; `sessions_revoked_by_owner` | TRUE | `handler_me_sessions.go` lines 58 and 72 |
| 10 | Rule 14: `409 too_many_keys` and its sentence, 25 from the constant | TRUE | `keyCreateError`: `strconv.Itoa(auth.MaxKeysPerAccount)` |
| 11 | Rule 14: `404` for a deleted owner, `409 service_account`, `401 session_ended` | TRUE | `server/respond.go#handleError` lines 226, 239, 232 |
| 12 | Rule 14: an absent creator row is also `session_ended` | TRUE (the note says "when the creator's session epoch moved") | `createAPIKey`: `errors.Is(err, sql.ErrNoRows) \|\| ... creator.SessionEpoch != creatorEpoch.Int64` |
| 13 | Concepts: staff ceiling; requesters none | TRUE | both first-round records; text unchanged |
| 14 | Edge case 1: `settings:write` goes on a demotion to staff | TRUE | consistent with the corrected ceiling |
| 15 | Events: the reasons of the connection entry "are those of rule 11" | TRUE, read with rule 8 | the lifecycle statements pass `role_change`, `disabled`, `deleted` (rule 8) and the rule 11 callers pass theirs |
| 16 | MCP tools: no tool changes an account's role or state | TRUE | `domain/capability/tools.go#ToolCaps`: eleven ticket and catalogue tools |
| 17 | Diagram | TRUE | `lifecycleWrite`: first statement, key sweep, connection sweep, audit entries, in one transaction |
| 18 | Security-notes callout: the statement deletes every key when the ceiling is empty | TRUE | `cardinality(keep_scopes) = 0` |

## Gaps (minor, no verdict change)

- The Events line says the connection entry's reasons "are those of rule 11". The lifecycle statements also write it, with the reasons of rule 8. Suggested: "the reasons are those of rules 8 and 11".
- First-round gap G4 is still open: the tokens of a deleted `oauth_grants` row go by the foreign key; the note does not say so. A pointer to [[data-mcp-connections]] is in the Data table.
- First-round gap G6 is still open: the deprecated `ClearMFA` also runs in `lifecycleWrite` (`mfa_reset`) and has no caller.
- In "Events and audit" the DESIGN.md question callout sits between two list items; the list still reads correctly.

## Required fixes

None.

## What I could not check

No database-backed test was run and no scratch database was built. The concurrency claims (rules 6, 7 and 15) rest on the SQL, its comments and the named tests' bodies as the first-round records read them. The note makes no claim about CI and none about the S1 multi-factor work, which is not merged.
