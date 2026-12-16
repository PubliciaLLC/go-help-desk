---
title: "ADR-0009: A credential lives only as long as its owner's authority, ended in the same statement"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/service.go
  - backend/internal/domain/auth/scope.go
  - backend/internal/middleware/auth.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/database/authstore/authstore.go
  - backend/queries/users.sql
  - backend/queries/auth.sql
design_sections:
  - A credential's life follows its owner's (C-03, F5)
  - Connections die with the owner's authority, and with recovery
migrations: ["000072"]
openapi_tags: []
aliases: [ADR-0009, credentials follow owner]
---
# ADR-0009: A credential lives only as long as its owner's authority, ended in the same statement

- **Decision status:** Proposed
- **Date:** 2026-11-26 is the owner's approval, as DESIGN records it. The rule first appears in source in commit dc91f0d8 (2026-11-28, "feat(keys): a role change, disable or delete deletes the account's keys in the same statement (C-03/F5, C-13 SQL)").
- **Decided by:** owner, on 2026-11-26. DESIGN records the approval: "Approved by the owner (2026-11-26), replacing 'a change of role keeps the person's keys' (2026-10-16)."

## Context

An API key, an OAuth client's token or an MCP connection acts for a person, or for a service user standing in for a person. Before this rule, a role change, a disable or a delete left the owner's keys in place. A disabled owner's key was refused while disabled, but it came back to life the moment the account was re-enabled. DESIGN records that as the reason for the change. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")

Keys are cheap to issue again and dangerous to bring back. A key that outlives the authority that created it is the problem to avoid. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")

## Decision

A statement that changes an account's role, disables it or deletes it also deletes, in the same transaction, credentials of that account. Which ones depends on the change:

- Role change: the API keys holding a scope outside the new role's ceiling. A change to the `user` role, whose ceiling is empty, deletes every key, a key with no scopes included. A key holding a scope string the table does not list at all is outside every ceiling and goes on any role change, a promotion included. A request for the role the account already holds changes no role and ends no session or connection, but the same statement still deletes the keys outside that role's ceiling. In the same statement, only when the role really changes, the account's MCP connections, its approved requests and its sessions end, a promotion included. The same statement clears `domain_exempt`, because only an administrator can hold the allowed-domain exemption. (src: backend/queries/users.sql:453) (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery") (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole)
- Disable and soft delete: all API keys, all MCP connections and approved requests, and all sessions. (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- Re-enable restores nothing: the keys were deleted, and enabling the account does not recreate them. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone)

The ceiling is `auth.KeyCeiling`, which returns the scope strings of `auth.ScopesForRole`. `user.NewService` requires a ceiling and panics when it is nil, so a wiring mistake shows at start-up, not as a silent deletion. (src: backend/internal/domain/user/service.go#NewService) (src: backend/internal/domain/auth/scope.go#KeyCeiling)

A key insert reads the owner's row `FOR SHARE`. The insert refuses an owner who is disabled, deleted, a service account, a requester, or no longer the role the scopes were checked against. Its refusals are `400 user_disabled` and `400 requester_cannot_own_key` for an owner who changed after the handler looked, `409 conflict` for a changed role, and `409 too_many_keys` at the 26th create (an account holds at most 25 keys, and two creates at one instant can both pass the count). A deleted owner (`user.ErrNotFound`), a service account (`user.ErrServiceAccount`) and a creator whose session epoch has moved (`user.ErrSessionStale`) are refused too, and are answered through `handleError`. (src: backend/internal/database/authstore/authstore.go#refusal) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") A create that starts after a disable waits for it and is refused, and a create that overlaps one is caught by the lifecycle write's second delete. (src: backend/queries/auth.sql:1) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)

A key can end itself. `DELETE /api/v1/admin/api-keys/{id}` is guarded by `RequireResourceUnlessOwnKey`, which lets an API key whose own id is the one in the URL through without the `credentials:write` scope (S-14), so a leaked administrator key can be switched off with nothing but the key. Any other id, and every OAuth client, is asked for the scope as before; the role check in front of it has already refused a staff member's key. (src: backend/internal/middleware/auth.go#RequireResourceUnlessOwnKey) (test: backend/internal/middleware/require_resource_own_key_test.go#TestRequireResourceUnlessOwnKey)

`APIKeyAuth` refuses a key that is expired, a key whose owner is not active, and a key whose owner's role has an empty ceiling. A refused key authenticates nobody. A fault while looking the key up is not a refusal of the key: the lookup reports `found` apart from `err`, and a fault answers 500 `internal_error`, so an outage is not taken for a revoked key. The OAuth tokens read the owner's current role on each request, so a demotion takes effect at once, and an OAuth client lookup fault is a 500 in the same way. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth)

The lifecycle statements are `SetUserRoleUnlessLastAdmin`, `DisableUserUnlessLastAdmin` and `SoftDeleteUserUnlessLastAdmin`. Each has a second `DELETE` of the same credentials, in the store's transaction, with a fresh snapshot taken after the statement holds the account's row. (src: backend/queries/users.sql:453) (src: backend/queries/users.sql:312) (src: backend/queries/users.sql:416) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)

The deletions write an `api_keys_revoked` entry on the account, with the count and the reason. For the three lifecycle changes the reason is `role_change`, `disabled` or `deleted`, the constants in `domain/user/connection_reasons.go`. The same entry is written with `password_reset` when an administrator's password reset also revokes the account's keys (ADR-0005). DESIGN also lists `upgrade`, which migration 000072 writes in its own statement. (src: backend/internal/domain/user/connection_reasons.go#ConnReasonRoleChange) The entry is written in the same transaction, and if it cannot be written the whole change is undone. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") A role change that applies also writes a `user.role_changed` entry in that transaction, with the role before and after, so it too is undone if the entry cannot be written (ADR-0005). (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged)

## Consequences

- A demotion removes some or all of an administrator's keys, and an administrator who needs them must issue new ones after the change.
- A disabled account's webhooks that were set up with its keys pause until an administrator approves them again. DESIGN records this. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- One key survives a role change: a key in the window of a change to a role that still covers its scopes. DESIGN accepts this, because the person still holds that role. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- The 25-key cap per account counts expired keys too. This ADR does not change it. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- Enable, unlock and restore delete nothing. Only the three lifecycle statements above delete keys. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- A key with no scopes holds nothing outside any list, so a role change to a role with a non-empty ceiling leaves it in place. A change to the `user` role (whose ceiling is empty) deletes it with every other key, because that statement deletes every key when the ceiling is empty. The query comment says a key with no scopes is refused on every route already, and the creation form never makes one. (src: backend/queries/users.sql:453)

> [!question] DESIGN says these statements delete the approvals whose code is "unspent" (DESIGN, "Connections die with the owner's authority, and with recovery"). The statements in `users.sql` and `DeleteGrantsForUser` in `oauth_connections.sql` carry no condition on whether the code was spent: each deletes every `oauth_authorization_requests` row of the account, and the `DeleteGrantsForUser` comment now says "spent or not". The effect is the same for safety, because a spent code cannot be spent again. This ADR states what the code does. (src: backend/queries/users.sql:453) (src: backend/queries/oauth_connections.sql:215)

> [!question] DESIGN's table says a role change deletes keys "not every scope is within `auth.ScopesForRole(new role)`", and that a promotion deletes nothing of a key whose scopes are all in the vocabulary. The promotion's key case is pinned by the staff-to-administrator subtest of `TestSetRole_DemotionRevokesKeysOutsideTheRole` (nothing is deleted). The promotion's session and connection case is pinned by the promotion case of `TestLifecycle_DeletesConnectionsAndPendingCodes`. This note does not trace each branch of the statement.

## Since then

`Store.lifecycleWrite` runs its transaction under `dbretry.Do`. A transaction that Postgres aborts for a deadlock or a serialization conflict is started again, up to three attempts in all (`dbretry.Attempts`), and the statement, the second delete and the audit entry all run again in the new transaction. The rule is unchanged: the deletions and their `api_keys_revoked` or `connections_revoked` entry still commit or fail together. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)

## Alternatives rejected

Named in DESIGN, and each is the rule this ADR replaces or refuses:

1. Keeping keys across a role change, which was the earlier rule dated 2026-10-16. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
2. Leaving keys in place but inert while the owner is disabled. A re-enable would bring them back. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
3. A ceiling that defaults to nothing. A missing ceiling would silently delete every key on every role change. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")

## Code that enforces it

- `user.NewService`: requires a ceiling. (src: backend/internal/domain/user/service.go#NewService)
- `user.KeyCeiling`: the type the service is given. (src: backend/internal/domain/user/service.go#KeyCeiling)
- `auth.KeyCeiling`: the table, as strings. (src: backend/internal/domain/auth/scope.go#KeyCeiling)
- `Store.lifecycleWrite`: the transaction, the second delete and the audit entry. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)
- `Store.createAPIKey`: the owner check on insert. (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)
- `APIKeyAuth` and `BearerAuth`: the per-request checks. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth)

## Tests that pin it

- (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole): a demotion revokes only the keys outside the new role.
- (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone): a disable revokes every key, and re-enabling restores none.
- (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes): the lifecycle deletes connections and pending codes.
- (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_ReenableRestoresNothing): re-enabling restores no connection.
- (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_ConcurrentWithATokenSpend): a lifecycle change run against a concurrent token spend.
- (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor): a key of a disabled owner authenticates nobody.
- (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ActorRoleIsTheUsersStoredRole): an OAuth token acts at the owner's stored role.
- (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody): a key owned by a requester authenticates nobody.
- (test: backend/internal/database/authstore/create_key_epoch_test.go#TestCreateAPIKeyFromSession_WaitsForARecoveryOfItsCreator): a create waits for a recovery of its creator.

No test in this list pins a key create waiting for a disable of its owner. The create test cited above is about the creator's security epoch (ADR-0007), not about the owner's lifecycle.

## Do not "fix"

- Do not keep keys across a role change or a disable, even to spare an administrator the reissue. Re-enabling restores nothing by design.
- Do not give the ceiling a default. A nil ceiling must keep refusing construction.
- Do not move the deletions out of the lifecycle statement into a later step. A failure between the two would leave the change applied and the keys live.

## What would reverse it

A decision that keys should survive their owner's demotion or disable, and be reactivated on re-enable. That reopens the 2026-11-26 owner ruling, which DESIGN records as replacing the earlier rule. It would be a new ADR from the owner.

## Sources

- (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
- (src: backend/internal/domain/user/service.go#NewService)
- (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)
- (src: backend/internal/middleware/auth.go#APIKeyAuth)
- (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole)
- Introducing commit dc91f0d8 (2026-11-28), cited for the date only.
