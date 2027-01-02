---
title: Credential lifecycle
type: note
area: security
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/queries/users.sql
  - backend/queries/auth.sql
  - backend/internal/database/userstore/userstore.go
  - backend/internal/database/userstore/factor_change.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/connection_reasons.go
  - backend/internal/domain/auth/scope.go
  - backend/internal/middleware/auth.go
  - backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/routes.go
  - backend/internal/domain/admin/service.go
  - backend/internal/server/handler_me_sessions.go
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/connection/grants.go
design_sections:
  - "A credential's life follows its owner's (C-03, F5)"
  - Credential Scopes
migrations: ["000072"]
openapi_tags: []
aliases: [C-03, key ceiling, credentials die with their owner]
---
# Credential lifecycle

A credential that acts as a person must not outlive the person's authority. When an
account's role changes, or it is disabled or deleted, the same database statement
that changes the account deletes the API keys the account may no longer hold, its
sessions, its MCP connections and their unspent approvals, and a second statement in
the same transaction catches a key or connection that was being created at that
moment. When a key or connection goes, an audit entry is written in that transaction. A role
change to the role the account already holds ends no session and no connection. Re-enabling restores nothing.
This note states those rules and the checks that back them up at request time.

**Spec:** `DESIGN.md`, section "A credential's life follows its owner's (C-03, F5)".
This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins
on conflict.

## Scope

In: the three lifecycle statements and their second sweep; the key ceiling; the key
insert's owner checks and the 25-key cap; the audit entries; the request-time checks
in `APIKeyAuth` and `BearerAuth`; migration 000072; the other account changes that
run through the same transaction helper.

Out: key creation, scopes and listing ([[api-keys]]); OAuth clients and service users
([[oauth-clients-and-service-users]]); connection tokens and their recovery rules
([[mcp-connections]]); session storage and the security epoch ([[sessions-and-jwt]],
[[adr-0007-security-epoch]]); webhook pausing ([[webhooks]]); the last-administrator
guard as a feature ([[users-and-user-management]]).

## Concepts

- [[glossary#API key]]: a staff or administrator credential with scopes.
- Key ceiling: the scopes a role may hold on a key, `auth.KeyCeiling(role)`, the
  strings of `auth.ScopesForRole`. Administrators: every scope the catalogue offers
  (`auth.All()`): `:read` for each of the 13 resources and `:write` for 9 of them.
  `users:write` and `settings:write` are still accepted on a stored key (`ParseScope`)
  but are in no role's ceiling, so a key holding either is deleted by any role change,
  as a retired scope is. (src: backend/internal/domain/auth/scope.go#All) (test: backend/internal/domain/auth/keyceiling_test.go#TestSettingsWrite_IsAcceptedButNotOffered) Staff:
  `tickets:read`, `tickets:write`, `groups:read`, `requester_search:read`.
  Requesters and any other role: none.
- [[glossary#Service user]]: the account an OAuth client acts as.
- [[glossary#MCP connection]]: a person's grant to an assistant (`oauth_grants`).
- [[glossary#Security epoch]]: `users.session_epoch`; each lifecycle statement adds one.

## Data

| Table | Role here | Data note |
|---|---|---|
| `users` | the lifecycle statements update `role`, `disabled` or `deleted_at`, and `session_epoch` | [[data-identity-and-sessions#users]] |
| `api_keys` | deleted by the lifecycle statements; inserted only while the owner may hold a key | [[data-credentials#api_keys]] |
| `sessions` | deleted by the lifecycle statements | [[data-identity-and-sessions#sessions]] |
| `oauth_grants`, `oauth_authorization_requests` | deleted by the lifecycle statements | [[data-mcp-connections#oauth_grants]], [[data-mcp-connections#oauth_authorization_requests]] |
| `oauth_clients` | read on every bearer request | [[data-credentials#oauth_clients]] |
| `ticket_ccs` | counted (rows naming the account with `staff_grant`) by the role statement for `user.role_changed`; not written | [[data-tickets#ticket_ccs]] |
| `audit_log` | `api_keys_revoked`, a connection revocation entry and `user.role_changed`, in the same transaction | [[data-audit#audit_log]] |

## Rules

### The lifecycle statements

1. Disabling an account runs `DisableUserUnlessLastAdmin`: one statement that sets
   `disabled`, adds one to `session_epoch`, and deletes every API key, every session,
   every `oauth_grants` row and every `oauth_authorization_requests` row of the account,
   unless no other active administrator exists (the statement counts active administrators
   other than this account and needs at least one, whatever this account's role). (src: backend/queries/users.sql:312) (src: backend/internal/domain/user/service.go#Service.Disable) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes)
2. Soft-deleting runs `SoftDeleteUserUnlessLastAdmin`: the same, setting `deleted_at`,
   and it never applies to a service account. (src: backend/queries/users.sql:416) (src: backend/internal/domain/user/service.go#Service.SoftDelete) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSoftDelete_RevokesKeys)
3. A role change runs `SetUserRoleUnlessLastAdmin` with the new role's ceiling. When
   the role really changes, it sets the role, adds one to `session_epoch`, clears `domain_exempt` (only an
   administrator may hold it, so a demotion must clear it or the CHECK
   `users_domain_exempt_admin_only` refuses the write, and a later promotion starts without it), and deletes
   the account's sessions, connections and pending approvals. In every case where the
   account is found (a real change, or the role it already holds) it deletes each key
   whose scopes are not all within the ceiling, and every key when the ceiling is
   empty. A role it already holds is no refusal: the service reads the account again
   and returns success, and no session, connection or approval ends. A real change
   also writes a `user.role_changed` entry in the same transaction (see Events and
   audit). (src: backend/queries/users.sql:453) (src: backend/internal/domain/user/service.go#Service.SetRole) (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) (test: backend/internal/database/userstore/connection_lifecycle_reverse_test.go#TestRoleChange_ToTheSameRoleIsANoOp)
4. A consequence of rule 3: a demotion from administrator to staff keeps a key that
   holds only staff scopes; a change to the requester role deletes every key, a key
   with no scopes included; a promotion to administrator deletes no key whose scopes
   are all in `auth.All()`; a key holding a scope outside every ceiling goes on any
   change, a promotion included: a string that is not a scope at all (such as a legacy
   `*`), or `users:write` or `settings:write`, which `ParseScope` still accepts but no
   role is offered. A promotion to staff also deletes a key holding a valid scope that
   the staff list does not contain. (src: backend/queries/users.sql:453) (src: backend/internal/domain/auth/scope.go#ScopesForRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole)
5. The ceiling comes from `auth`: `user.NewService` takes it as a required argument
   and panics when it is nil, and the service hands the store a non-nil list (empty
   for a requester), because a NULL array would make the statement delete nothing.
   (src: backend/internal/domain/user/service.go#NewService) (src: backend/internal/domain/auth/scope.go#KeyCeiling) (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (test: backend/internal/domain/user/keyrevocation_test.go#TestNewService_RefusesNilCeiling) (test: backend/internal/domain/user/keyrevocation_test.go#TestSetRole_HandsTheStoreTheCeilingOfTheNewRole)
6. Each statement counts the other active administrators from a CTE that locks every
   active administrator row (`FOR UPDATE`, ordered by id), so two concurrent removals
   cannot both leave zero administrators; a refusal changes nothing and deletes
   nothing. A change to the `admin` role skips the count and is never refused by this
   guard. The service then names a refusal: `ErrNotFound` for a deleted account,
   `ErrServiceAccount` for a service account, otherwise `ErrLastAdmin`; the HTTP
   answers are in [[users-and-user-management]]. (src: backend/internal/domain/user/service.go#Service.refusalFor) (src: backend/queries/users.sql:312) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_LastAdminRefusalRevokesNothing) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_LastAdminRefusalDeletesNothing)

### The second sweep and the audit entry

7. The store runs each statement inside one transaction (`lifecycleWrite`), and after
   it a second `DELETE` of the same keys (`DeleteAllAPIKeysForUser` for disable and
   delete, `RevokeAPIKeysOutsideScopes` for a role change) and a connection sweep. The
   key sweep runs for disable, delete and role change, and for the one rule 11 caller
   that asks for it (an administrator's password set with "also revoke API keys"); the
   other callers pass no key sweep. The connection sweep is skipped when the role
   statement reports no change (`role_changed` false), because then no connection was
   meant to end. The second statement starts after the first holds the account's row, so
   it sees a key or approval that committed while the first waited. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/queries/auth.sql:76) (src: backend/queries/users.sql:559) (test: backend/internal/database/authstore/create_key_test.go#TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey)
8. When the two deletes removed at least one key, the same transaction writes an
   `api_keys_revoked` audit entry on the account (`entity_type` `user`) with
   `keys_revoked` (the count) and `key_revocation_reason` (`role_change`, `disabled` or
   `deleted`) and the actor; when connections were removed it writes a connection
   revocation entry with the same reason. A failure to write either entry rolls back
   the whole change. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/domain/user/connection_reasons.go#ConnReasonRoleChange) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestKeyRevocation_AuditIsInTheSameTransaction) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_ConnectionRevocationAudited)
9. The transaction is retried on a deadlock (`40P01`) or a serialization failure
   (`40001`), three attempts in all, with a pause of 10 to 50 ms between them; any
   other error is returned at once. No row from the first statement means "not
   applied" and returns no error. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/dbretry/dbretry.go#Attempts) (src: backend/internal/database/dbretry/dbretry.go#Pause) (test: backend/internal/database/userstore/deadlock_retry_test.go#TestGuardedWrite_SurvivesADeadlock) (test: backend/internal/database/userstore/deadlock_retry_test.go#TestGuardedWrite_SurvivesTwoDeadlocks)
10. Enabling an account restores no key, no connection and no session; it is a plain
    update. (src: backend/internal/domain/user/service.go#Service.Enable) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_ReenableRestoresNothing)

### Other changes that run through the same helper

11. These account changes also run in `lifecycleWrite` and end the account's MCP
    connections with a reason: an administrator's password set (`password_reset`;
    with "also revoke API keys" it deletes every key too and writes
    `api_keys_revoked`), a factor reset (`mfa_reset`), the console unlock
    (`unlocked`), the owner's own password change with the "disconnect apps" box
    (`owner_password`), and an administrator removing someone's passkey
    (`passkey_removed_by_admin`). Among these, only an administrator's password set with
    "also revoke API keys" runs the key sweep of rule 7; the other callers pass no key
    sweep and end connections only. The administrator's passkey removal also ends every
    session of the person and adds one to `session_epoch` in its statement
    (`RemoveUserPasskey` with `end_sessions` and `end_connections` set). The owner's own
    factor changes do not run through this helper; see rule 20. An administrator's password set also sets `must_change_password`, so the account must change the password at its next sign-in (the password was chosen by someone else); the console unlock does the same. A factor reset (`ClearFactors`, used by the administrator's Reset MFA and by `reset-factors`) also clears the TOTP failure count and lock (`mfa_failed_attempts`, `mfa_locked_until`), because they guard guesses against the secret it removes and a kept lock would refuse the re-enrolment the reset exists for. (src: backend/queries/users.sql:809) (src: backend/queries/users.sql:760) (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (src: backend/internal/database/userstore/userstore.go#Store.Unlock) (src: backend/internal/database/userstore/userstore.go#Store.SetPasswordHash) (src: backend/internal/database/userstore/factor_change.go#Store.RemovePasskey) (src: backend/internal/domain/user/connection_reasons.go#ConnReasonPasswordReset) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestOwnPasswordChange_DisconnectAppsBox)
12. `POST /me/sessions/revoke` ends every session of the caller's account, by delete
    and by the security epoch, and leaves API keys and OAuth clients alone; with
    `{"disconnect_apps": true}` it also ends the connections in one transaction or
    nothing (`500 apps_not_disconnected`); the connection entry then carries reason
    `owner_sign_out`. It asks for no fresh proof, answers `204` and expires the
    caller's cookie, and writes `sessions_revoked_by_owner`; that audit write is best
    effort (a failure is logged and the revocation stands), unlike the entries of rule
    8, which roll the change back.
    (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/domain/connection/grants.go#Service.EndSessionsAndConnections) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_KeysAreUntouched) (test: backend/internal/server/connection_lifecycle_http_test.go#TestSignOutEverywhere_DisconnectAppsBox) (test: backend/internal/server/handler_me_sessions_test.go#TestRevokeMySessions_NeedsNoFreshProof)

### The key insert

13. `CreateAPIKey` inserts only while the owner's row, read `FOR SHARE`, is not
    disabled, not deleted, not a service account, not the `user` role and still the
    role the scopes were checked against; when the key is made from a session, the
    creator's row must still have that session's epoch; and the owner must hold fewer
    than 25 keys, expired ones included. The creator's row is read `FOR SHARE` first,
    then the owner's. The insert is run again when Postgres kills it as a deadlock
    victim or for a serialization failure (three attempts in all). (src: backend/queries/auth.sql:1) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey) (test: backend/internal/database/authstore/create_key_deadlock_test.go#TestCreateAPIKeyFromSession_SurvivesADeadlock) (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_RefusesAnOwnerWhoCannotHoldOne) (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_RefusesAKeyCheckedAgainstAnotherRole) (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25)
14. Before the insert, the handler refuses a key for another account, in this order: `404 not_found` for a deleted account, then `400 service_account_cannot_own_key` for a service account, `400 requester_cannot_own_key` for a requester, `400 cannot_issue_for_administrator` for another administrator, and `400 user_disabled` for a disabled account (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey). The insert's own refusals are answered: `409 too_many_keys` "Revoke a key before creating another; an account holds at most 25.", `400 requester_cannot_own_key` "a requester cannot own an API key", `400 user_disabled` "that account is disabled; enable it before issuing it a key", `409 conflict` for a changed role "the account changed (its role, most likely) while the key was being created; try again", `404 not_found` for a deleted or missing owner, `409 service_account` when the insert finds a service account, and `401 session_ended` when the creator's session epoch moved. The reason is judged in this order: creator's session, deleted, disabled, service account, requester, a role other than the one the scopes were checked against, then the count. A refusal whose cause has gone by the re-read is `409 conflict`, not `too_many_keys`, unless the count itself is at the cap. (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) (src: backend/internal/database/authstore/authstore.go#refusal) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_RefusesAServiceAccount) (test: backend/internal/domain/auth/keyceiling_test.go#TestKeyInsertRefusals_AreToldApartThroughWrapping)
15. Because the insert holds the owner's row `FOR SHARE`, a disable, delete or role
    change that starts after the insert waits for it and then deletes the new key in
    its own statement or sweep; a create that starts after the change is refused.
    (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_WaitsForConcurrentLifecycleChange) (test: backend/internal/database/authstore/create_key_test.go#TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey)

Two creates at the same instant can both pass the 25-key count. DESIGN.md accepts this:
it calls the cap "a tidiness limit, not a boundary." (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")

### Checks at request time

16. `APIKeyAuth` attaches no actor for a key that is expired, whose owner is not
    active (disabled or deleted), or whose owner's role has an empty ceiling; the
    request goes on with no actor. A lookup that fails is not "no key": it is logged
    and answered `500 internal_error` ("an internal error occurred"), and the handler
    does not run (see [[authn-overview#Rules]] rule 30). (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/server/stepup_explicit_credential_test.go#TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_SoftDeletedUser_AttachesNoActor) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500)
17. `BearerAuth` looks the OAuth client up on every request and attaches no actor when
    the client is gone, when the token names a secret version other than the client's
    current one (a token with no version is accepted until it expires), or when the
    client's user is not active or not a service account. It reads the service user's
    current role, so a role change applies at once. With no lookup wired it attaches no
    actor. A lookup that fails is answered `500 internal_error`, as in rule 16. (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_DeletedClient_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_DisabledOrDeletedServiceUser_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ClientPointingAtAPerson_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ActorRoleIsTheUsersStoredRole) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_NilLookup_RefusesRatherThanTrusts) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500)
18. A webhook made or last re-pointed with an API key pauses when that key is gone, so
    disabling its owner pauses it, and enabling the owner does not unpause it. The
    paused set is judged from the live rows on every call: a hook whose key row is
    gone, has expired, or whose owner is disabled or deleted. (src: backend/queries/auth.sql:198)
    (test: backend/internal/database/authstore/webhook_owner_disabled_test.go#TestWebhook_PausedWhenOwnerDisabled)

### Upgrade

19. Migration 000072 deletes every key whose owner is deleted, disabled or a requester,
    and writes one `api_keys_revoked` entry per affected account with
    `key_revocation_reason` `upgrade` and no actor, in one statement; it does not touch
    staff keys holding a scope staff are no longer offered. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:19) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)") (test: backend/internal/database/migration_000072_api_keys_owner_cleanup_test.go#TestMigration072_KeyCleanup)

### The owner's own factor changes

20. The owner's own factor changes (confirming a TOTP enrolment, adding a passkey,
    removing one of their own passkeys) take the optional box "Also disconnect connected
    apps" (`disconnect_apps`). A TOTP replacement and an own passkey removal also take the
    optional box "Sign out my other sessions" (`disconnect_other_sessions`). A passkey add
    answers `400 bad_request` to any request that carries `disconnect_other_sessions`,
    whatever its value, before the challenge is taken; a TOTP confirm answers `400
    bad_request` when the box is `true` and the confirm is not a replacement (the
    caller proved no factor, or the account has no TOTP enabled), before anything is
    written. Both boxes are unticked by default. The passkey routes read them as query parameters
    (`POST /me/passkeys/register/finish`, `DELETE /me/passkeys/{id}`); the TOTP confirm
    reads them from its JSON body. Which sessions each change ends is in
    [[authn-overview#Rules]] rule 29. The apps box deletes every MCP connection and
    unspent approval of the account and, when any connection went, writes a
    `connections_revoked` entry with reason `owner_factor_change` and the owner as the
    actor. On a TOTP confirm and an own passkey removal it runs in the change's own
    transaction; on a passkey add it runs in a second transaction after the key is
    stored and the session re-minted, and a failure there answers `500` with the key
    kept. A passkey add with the apps box on a server built without the connection
    service is refused `500` before the challenge is taken, and writes nothing. None of these runs `lifecycleWrite` or a key sweep, and no factor change deletes
    an API key. A factor write whose asking session has ended, or has been restricted,
    since its request was authenticated writes nothing and answers `401 session_ended`
    (the caller check `liveCaller`). (src: backend/internal/database/userstore/factor_change.go#liveCaller) (src: backend/internal/database/userstore/factor_change.go#disconnectApps) (src: backend/internal/domain/connection/grants.go#Service.RevokeAllForFactorChange) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (src: backend/internal/domain/user/connection_reasons.go#ConnReasonOwnerFactorChange) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_AppsBoxDisconnectsWithReason) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_FirstFactor_AppsBox) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_FirstPasskey_AppsBoxEndsTheConnection) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_SessionsBoxOnAFirstFactorIs400AndNothingIsWritten) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_LaterTOTPAdd_SessionsBoxIs400AndNothingIsWritten) (test: backend/internal/server/handler_factor_change_test.go#TestFactorChange_LaterPasskeyAdd_SessionsBoxIs400AndTheChallengeSurvives) (test: backend/internal/server/handler_passkey_apps_box_test.go#TestPasskeyRegister_AppsBoxWithoutTheConnectionServiceWritesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_RestrictedCallerRemovesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestSetSessionMFA_RestrictedCallerReplacesNothing) (spec: DESIGN.md, section "Restricted sessions and own factor changes")
21. `POST /me/sessions/end-unverified` ends every session of the account that is
    restricted now (it passed MFA but does not prove a factor the account still holds;
    see [[authn-overview#Rules]] rule 27), the caller's own included when it is one, and
    leaves API keys and OAuth clients alone. A session whose stored payload does not decode
    counts as restricted and is ended too. With `{"disconnect_apps": true}` it also
    ends the connections in the same transaction, but only for a caller that is not
    itself restricted: a restricted caller that ticks it is refused `403
    mfa_cleanup_required` and nothing ends. An account that holds no second factor is
    `409 no_second_factor`. It asks for no fresh proof and writes
    `sessions_revoked_by_owner` (`scope` `restricted`) in the same transaction when a
    session went. A caller whose own session is no longer the account's (it ended after the request was authenticated) gets `401 session_ended` and nothing ends. A failure to end them answers `500 sessions_not_ended` and nothing ends;
    a success answers `200` with `sessions_ended`, `connections_ended` and `signed_out`
    (whether the caller's own session was one of those ended). (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) (test: backend/internal/database/userstore/end_unverified_test.go#TestEndRestrictedSessions_RestrictedCallerWithAppsBoxEndsNothing) (test: backend/internal/database/userstore/end_unverified_test.go#TestEndRestrictedSessions_NoSecondFactorIsRefusedAndEndsNothing) (test: backend/internal/database/userstore/end_unverified_test.go#TestEndRestrictedSessions_FailureEndsNothing) (test: backend/internal/database/userstore/end_unverified_test.go#TestEndRestrictedSessions_EndedCallerEndsNothing) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_RestrictedCallerWithAppsBoxIs403AndEndsNothing) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_NoSecondFactorIs409AndEndsNothing) (test: backend/internal/server/handler_me_end_unverified_test.go#TestEndUnverified_RestrictedCallerIsEndedAndSignedOut)

### Later rules

22. A key's lifetime limit (`api_key_max_lifetime_years`, 1 to 5 years or no limit, default 2) is read with a reader that returns an error: a read that fails answers `500` and makes no key, because the default can be longer than a limit the administrator set. A missing row and a value out of range read as the default; one that cannot be decoded reads as 1 year. (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey)
23. `DELETE /api/v1/admin/api-keys/{id}` revokes a key and writes `api_key_revoked` (actor the caller, with the owner, the scopes and the expiry). The admin router refuses a caller whose role is not administrator first, so a staff key and an OAuth client's service user never reach it. A machine credential that does reach the handler may revoke only the API key it authenticated with: any other id is `404 not_found`, so the answer does not say which ids exist. An administrator's API key may revoke itself without holding `credentials:write` (S-14), so that a leaked key can be switched off with nothing but the key; for any other id the route asks for `credentials:write`, and a key without it is answered `403 insufficient_scope` before the handler runs. The id is parsed as a UUID, not compared as text, so a key's own id in upper case is still its own. Listing keys needs `credentials:read`, and creating one refuses every machine credential and asks for a fresh proof. (src: backend/internal/middleware/auth.go#RequireResourceUnlessOwnKey) (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey) (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/middleware/require_resource_own_key_test.go#TestRequireResourceUnlessOwnKey) (spec: DESIGN.md, section "Credential Scopes")

## Edge cases

1. Administrator demoted to staff with keys `tickets:read`, `tickets:read,tickets:write`,
   `settings:write` and `tickets:read,users:read`: the first two stay; two are deleted;
   one entry `keys_revoked: 2`, `role_change`. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole)
2. Staff set to staff again, holding a `users:read` key from before that scope left
   staff: no session or connection ends, no `user.role_changed` entry is written, and
   the `users:read` key goes. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) (test: backend/internal/database/userstore/connection_lifecycle_reverse_test.go#TestRoleChange_ToTheSameRoleIsANoOp) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_SameRoleWritesNoEntry)
3. A role change that deletes no key: no `api_keys_revoked` entry. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole)
4. Disabling the last active administrator: refused, nothing deleted, no entry.
   (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_LastAdminRefusalDeletesNothing)
5. A requester's key that exists anyway (made before the rules): it authenticates
   nobody. (test: backend/internal/server/stepup_explicit_credential_test.go#TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer)
6. The audit entry cannot be written: the account change and every deletion roll
   back. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestKeyRevocation_AuditIsInTheSameTransaction)

## Flows

```mermaid
sequenceDiagram
    participant A as Admin handler
    participant U as user.Service
    participant S as userstore lifecycleWrite
    participant DB as PostgreSQL
    A->>U: Disable(id, actor)
    U->>S: DisableUnlessLastAdmin
    S->>DB: BEGIN
    S->>DB: statement: lock admins, update user (epoch+1), delete keys, sessions, grants, pending
    S->>DB: DeleteAllAPIKeysForUser (fresh snapshot)
    S->>DB: connection sweep (fresh snapshot)
    S->>DB: INSERT audit api_keys_revoked / connections entry (if any)
    S->>DB: COMMIT (retried on deadlock)
    S-->>U: applied, keys revoked
    U-->>A: nil, or the refusal (last admin, not found, service account)
```

A disable end to end; delete and role change differ only in the statement and the
sweep. (src: backend/internal/database/userstore/userstore.go#Store.DisableUnlessLastAdmin) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)

## Interfaces

### REST

The routes that reach these statements are the administrator's user routes and the
Roles page's role change; see [[users-and-user-management]] for their methods, paths
and capability cells. `POST /api/v1/me/sessions/revoke` is rule 12; `POST /api/v1/me/sessions/end-unverified`
is rule 21.

### MCP tools

Not applicable: no MCP tool changes an account's role or state.

### UI

The Disable confirmation on the user page names how many keys go; see
[[users-and-user-management]].

## Configuration

- `staff_can_create_api_keys` and `api_key_max_lifetime_years` decide who may create
  keys and for how long; see [[settings-keys]] and [[api-keys]]. Neither changes the
  lifecycle rules here.

## Events and audit

- `api_keys_revoked` on the account, `after` holding `keys_revoked` and
  `key_revocation_reason` (`role_change`, `disabled`, `deleted`, `password_reset` from an administrator's password set with "also revoke API keys", rule 11, or
  `upgrade` from the migration). (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword)
- A connection revocation entry built by `connection.UserRevokedEntry`: action
  `connections_revoked` on entity type `user`, with `connections_revoked` (the count) and
  `connection_reason` in `after`; the reasons here are `role_change`, `disabled` and
  `deleted` (rules 1 to 3), those of rule 11, `owner_sign_out` from rule 12, and
  `owner_factor_change` from rule 20. See [[mcp-connections]]
  and [[audit]]. (src: backend/internal/domain/connection/entries.go#UserRevokedEntry) (src: backend/internal/domain/user/connection_reasons.go#ConnReasonRoleChange)
- `user.role_changed` on the account for a role change that applied (rule 3), written
  in the change's transaction, so a failure to write it rolls the change back: the
  actor, `before` `{"role": <old>}`, and `after` with `role`, `cc_grants_widened` and
  `cc_grants_narrowed`, the number of the account's copy rows with a staff grant whose
  tier moved because the role crossed the staff line (staff and administrator on one
  side, requester on the other); a move between staff and administrator counts zero.
  The role it already holds writes no entry. Copy rows are [[copy-recipients]].
  (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_WritesOneEntryWithBeforeAndAfter) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_CountsWidenedAndNarrowed)
- `api_key_revoked` on the key (entity type `api_key`, actor the caller) from `DELETE /api/v1/admin/api-keys/{id}` (rule 23). (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey)
- `sessions_revoked_by_owner` from `POST /me/sessions/revoke`, and (written in the
  change's transaction) from `POST /me/sessions/end-unverified` (`scope` `restricted`)
  and the owner's factor changes (`scope` `first_factor` or `other`); see rules 20 and 21.

## Security notes

- On a change to a role with a non-empty ceiling, a key whose scopes all fit that
  ceiling survives; it belongs to a person who still holds that role. A change to the
  requester role deletes every key (rules 3 and 4). (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- Revoking rather than leaving keys inert means a re-enabled account does not get back a
  key it held when it was disabled or deleted; a key made after it is enabled again is
  not affected by these statements. (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
- Decision record: [[adr-0009-credentials-follow-owner]]; the epoch is
  [[adr-0007-security-epoch]].


## Tests that pin it

- `backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole`: the ceiling in each direction.
- `backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone`: disable deletes, enable restores nothing.
- `backend/internal/database/authstore/create_key_test.go#TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey`: the second sweep.
- `backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25`: the cap.
- `backend/internal/domain/user/keyrevocation_test.go#TestNewService_RefusesNilCeiling`: the wiring panic (DB-free).

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 routes left to [[users-and-user-management]]; `POST /me/sessions/revoke` stated
- [ ] C3 n/a: no MCP twin
- [ ] C4 settings linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit actions listed
- [ ] C7 the Disable confirmation named by note
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0009-credentials-follow-owner]] and [[adr-0007-security-epoch]] linked
- [ ] C10 open questions flagged
- [ ] C11 the statements' effects, the ceiling, the insert's conditions and the refusal codes are stated here
- [ ] A rebuild answers: disable deletes every key and connection and enable restores none; demotion keeps only keys within the new ceiling; a key create racing a disable never survives it

## Open questions

None open.
