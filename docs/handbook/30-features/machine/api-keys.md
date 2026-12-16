---
title: API keys
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/auth/scope.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_me_apikeys.go
  - backend/internal/server/routes.go
  - backend/internal/middleware/auth.go
  - backend/internal/middleware/actorlimit.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/server/notify/webhook.go
  - backend/queries/auth.sql
  - backend/queries/users.sql
design_sections:
  - Credential Scopes
  - Authentication Methods
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - "Fresh proof for actions that make credentials (C-02)"
  - "A credential's life follows its owner's (C-03, F5)"
migrations: ["000001", "000021", "000050", "000072"]
openapi_tags: ["Admin: Credentials", "Account"]
aliases: [API keys, API key, GHD key, personal key, staff key]
---
# API keys

An API key is a long-lived bearer credential for a script or a webhook sender. It acts as one account, its owner, at the owner's current role, and it carries a list of scopes that can only narrow that reach. A person (an administrator or a staff member) creates the key in the browser after a fresh proof of identity, or an administrator creates one for a staff member. The key is shown once. After that the server knows it only by its hash, and it stops working when it expires, when its owner is disabled, deleted or moved to a role that cannot hold it, or when it is revoked.

**Spec:** `DESIGN.md`, sections "Credential Scopes", "Authentication Methods", "API hardening (1.3.0): request policy and credential lifecycle", "Fresh proof for actions that make credentials (C-02)" and "A credential's life follows its owner's (C-03, F5)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The scope catalogue and the rules for the other machine credentials are in [[auth-methods-and-scopes]] and [[credential-lifecycle]]. The OAuth client and the service user are in [[oauth-clients-and-service-users]]. The MCP surface is in [[mcp-server]].

## Scope

In: creating, listing, revoking and expiring API keys; the key format and its hash; the scope catalogue as keys see it; the 25-key cap; the lifetime setting; what a key may and may not reach; the owner-change deletions; last-used stamps; and the webhook pause that a dead key causes.

Out: the OAuth client credentials and service users ([[oauth-clients-and-service-users]]); MCP connections and their tokens ([[mcp-connections]]); the fresh-proof rule itself ([[fresh-proof-reauth]]); the request chain order ([[request-policy]]); the table layout ([[data-credentials]]); the webhook delivery itself ([[webhooks]]).

## Concepts

- **API key**: a bearer secret of the form `GHD_` followed by 64 lowercase hex characters. See [[glossary#API key]].
- **Owner**: the account the key acts as (`api_keys.user_id`). It is not always the issuer: an administrator can issue a key for a staff member (`api_keys.created_by`).
- **Ceiling**: the scope strings a role may hold on a key. Admin: 22 strings. Staff: 4 strings. Requester: none. See [[glossary#Scope]].
- **Machine credential**: any key, OAuth client or connection token. See [[glossary#Machine credential]].
- **Expired**: a key whose `expires_at` is at or before now. It keeps its row until something deletes it.
- **Beyond limit**: a key with no expiry, or one that expires later than the current lifetime cap allows from now. It is marked in the lists so that it can be rotated. Nothing stops it working.
- **Fresh proof**: a proof of identity from the last 15 minutes. Creating a key asks for one. See [[glossary#Fresh proof]].

## Data

| Table | Role here | Data note |
|---|---|---|
| `api_keys` | One row per key: hash, name, owner, scopes, expiry, last use, issuer. | [[data-credentials#api_keys]] |
| `users` | The owner row. A key is refused when the owner is disabled, deleted, a service account or a requester. | [[data-identity-and-sessions#users]] |
| `audit_log` | The issue, revoke and owner-change entries. | [[data-audit]] |
| `webhook_configs` | Its `api_key_id` names the key a hook is tied to (a hook a key made or re-pointed before keys lost those routes). It has no foreign key. | [[data-notifications#webhook_configs]] |
| `settings` | `staff_can_create_api_keys` and `api_key_max_lifetime_years`. | [[settings-keys]] |

## Rules

1. A key is the prefix `GHD_` followed by 32 random bytes written as 64 lowercase hex characters. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey)
2. The server stores the SHA-256 hex digest of the whole string, prefix included, and never stores the raw key. The digest is the lookup key. (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/auth/apikey.go#APIKey) (spec: DESIGN.md, section "Authentication Methods")
3. The 201 answer of a create carries the raw key in `token`. No other route returns it. The `hashed_token` field is never serialised. (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/domain/auth/apikey.go#APIKey)
4. A key is presented as `Authorization: ApiKey <key>`. The middleware hashes the presented value before the lookup. (src: backend/internal/middleware/auth.go#APIKeyAuth)
5. A request whose `Authorization` header starts `ApiKey ` or `Bearer ` never uses the session cookie, even a valid one. A bad key makes the request anonymous. (src: backend/internal/middleware/auth.go#hasExplicitCredential) (src: backend/internal/middleware/auth.go#SessionAuth) (test: backend/internal/middleware/auth_test.go#TestSessionAuth_KeyHeaderWins)
6. An accepted key attaches an actor with the owner's id, the owner's stored role, `MFAPassed` set, the key's scopes, and `Machine` set. The actor also carries the key's own id (`APIKeyID`), which the revoke route compares with the id it is asked to delete (rule 28). (src: backend/internal/middleware/auth.go#APIKeyAuth)
7. A key authenticates nobody when the lookup finds no key or no owner, when it is expired (`expires_at` at or before now), when its owner is not active (disabled or deleted), or when the owner's role has an empty ceiling (a requester). A lookup that fails with an error answers 500 `internal_error` ("an internal error occurred") and is logged; the request is refused, not served as anonymous. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/domain/auth/apikey.go#APIKey.Expired) (src: backend/internal/domain/user/user.go#User.IsActive) (spec: DESIGN.md, section "A credential's life follows its owner's (C-03, F5)")
8. Creating a key needs a session, a second factor and a fresh proof. The two create routes test these in different orders. On the administrator route the order is `RequireRole(admin)` and `RequireMFA` (both on `adminRouter`), then `RequireResource(credentials)` (on the `/api-keys` group), then `DenyMachineCredentials` and `RequireRecentAuth` (on the POST). So a staff key or an OAuth client gets `403 forbidden` from the role check, an administrator's key without `credentials:write` gets `403 insufficient_scope`, and only an administrator's key with `credentials:write` reaches `403 session_required`. On the self-service route the order is `RequireRole(admin, staff, user)` (on `meRouter`), then `DenyMachineCredentials` and `RequireMFA` (on the group), then `RequireRole(admin, staff)` and `RequireRecentAuth` (on the POST). So every machine credential gets `403 session_required` there, whatever its owner's role. A session with a stale proof gets `403 reauth_required` on both. Before any of these, the root cleanup gate refuses a restricted session (one that finished its second step but has not proved, in this session, a second factor the account holds now; an SSO sign-in never is) with `403 mfa_cleanup_required` on every key route, because none is on its allow-list. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/middleware/reauth.go#RequireRecentAuth) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotMintABroaderCredential) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)
   > [!question] DESIGN.md, section "Credential Scopes", says "An administrator's API key gets `403 session_required` on both". On the administrator route that holds only for a key that carries `credentials:write`; a key without it gets `403 insufficient_scope` first, because the group's scope check runs before `DenyMachineCredentials`. This note states what the code does. TestMachineCredential_CannotMintABroaderCredential pins `session_required` for a key holding `credentials:write`; TestParity_RoutePolicyAgreesWithMatrix checks the role, scope, session order on the administrator's session-only routes with a sample of the harness's keys.
9. An administrator creates a key for an account with `POST /api/v1/admin/api-keys`. The owner may be the administrator or a staff member. With no `user_id`, or with the caller's own id, the key is the caller's and no owner is looked up. When `user_id` names another account, the handler tests, in this order: an unknown or deleted account (`404 not_found`), a service account (`400 service_account_cannot_own_key`), a requester (`400 requester_cannot_own_key`), another administrator (`400 cannot_issue_for_administrator`), and a disabled account (`400 user_disabled`). The owner is judged before the scopes, and the scopes are then checked against the owner's role, not the caller's. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (test: backend/internal/server/handler_apikey_owner_test.go#TestAdminIssueKey_OnlyStaffAndTheAdministratorThemselvesCanOwnOne) (test: backend/internal/server/handler_admin_apikeys_onbehalf_test.go#TestAdminIssueKey_TheNamedUserMustBeLive)
10. A staff member creates a key for themselves with `POST /api/v1/me/api-keys` only while `staff_can_create_api_keys` is on, and otherwise gets `403 api_keys_not_allowed`. An administrator does not consult the setting. A requester gets `403 forbidden` from the route's role check. The setting is the handler's first check, before the body is read. (src: backend/internal/server/handler_me_apikeys.go#Server.mayCreateAPIKeys) (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey) (src: backend/internal/domain/admin/service.go#Service.StaffCanCreateAPIKeys) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_StaffNeedsTheSetting) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_RequestersNeverGetNewKeys)
11. The self-service create refuses a `user_id` field with `400 bad_request`. It issues the key for the caller only. (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey)
12. The body is decoded first on both create routes (on `/me` after the setting check): it must be `application/json`, and a field the route does not declare is refused (`400 unknown_field`). The name is then the first field checked. It is trimmed, must be 1 to 100 characters (counted in runes), and may not contain a control character, a format character (Cf), or a line or paragraph separator (Zl, Zp). A refused name answers `400 invalid_name`. (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/handler_admin_credentials.go#validateCredentialName) (src: backend/internal/server/handler_admin_credentials.go#unprintableInName) (test: backend/internal/server/handler_credential_metadata_test.go#TestCreateAPIKey_NameRules)
13. Scopes are required and de-duplicated. An empty or missing list answers `400 scopes_required`. Each entry must parse (`resource:action`, a known resource, action `read` or `write`) and must sit in the owner's ceiling. Either failure answers `400 invalid_scope`. (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/domain/auth/scope.go#ParseScope) (src: backend/internal/domain/auth/scope.go#WithinRole) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_ScopesNeverExceedTheOwnersRole)
14. The ceiling for a role is the scope list `ScopesForRole` returns. Admin: all 22 scope strings of `All`. Staff: 4 (`tickets:read`, `tickets:write`, `groups:read`, `requester_search:read`). Requester: none. The table is written out in code and is checked against the router by a test. (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/domain/auth/scope.go#All) (test: backend/internal/server/apikey_role_scopes_test.go#TestScopesForRole_MatchTheRouter)
15. `users:write` and `settings:write` still parse, but `All` does not offer them, so `WithinRole` refuses them for every role. A new key cannot carry either. `audit:write` and `requester_search:write` do not parse. (src: backend/internal/domain/auth/scope.go#offeredWritable) (src: backend/internal/domain/auth/scope.go#ParseScope) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_ScopesNeverExceedTheOwnersRole) (test: backend/internal/server/handler_scope_enforcement_test.go#TestCredentialCreation_RefusesAuditWrite)
16. A scope narrows the role; it never widens it. A route that names a resource (`RequireResource`) needs, from a machine credential, the scope for that resource: read for `GET` and `HEAD`, write for every other method. A session is not scope-checked. A write scope also satisfies read on the same resource. A stored string that does not parse (an unknown resource, `audit:write`, a `*`) grants nothing; there is no wildcard. On the administrator routes the scope check runs after the role check; the ticket routes have their own order (see [[request-policy]]), and the `/me` routes carry no scope check. (src: backend/internal/middleware/auth.go#RequireResource) (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/domain/auth/scope.go#Allows) (spec: DESIGN.md, section "Credential Scopes")
17. `requester_search:read` is not implied by any other scope. It gates the `requester` parameter of `GET /api/v1/tickets` and of the MCP `list_tickets` tool, and the handler checks it: a machine credential without it that sends `requester` gets `403 insufficient_scope`, even one holding `tickets:write`. (src: backend/internal/domain/auth/scope.go#ResourceRequesterSearch) (test: backend/internal/server/handler_tickets_filters_params_test.go#TestListTickets_RequesterSearchNeedsTheScope) (test: backend/internal/server/parameter_scopes_test.go#TestParameterScopes_AreCheckedByAHandlerTest)
18. The lifetime is set by `api_key_max_lifetime_years`: 1 to 5 years, or -1 for no limit. The default is 2. Any other value (zero, six, -2, a string, a fraction, null) is refused when the setting is written. A stored value that is unset, does not parse or is out of range reads as 2. A read that fails when a key is made is `500 internal_error`, and no key is made (it is not taken as 2). (src: backend/internal/domain/admin/settings.go#ValidAPIKeyMaxLifetime) (src: backend/internal/domain/admin/settings.go#APIKeyMaxLifetimeDefault) (src: backend/internal/domain/admin/service.go#Service.APIKeyMaxLifetimeYears) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyMaxLifetimeSetting)
19. While a lifetime applies, `expires_at` is required. It must be an RFC 3339 timestamp (`invalid_expires_at` otherwise), later than now (`invalid_expires_at` otherwise, so an instant equal to now is refused), and no later than the lifetime in calendar years from now. The answers are `expires_at_required`, `invalid_expires_at` and `expires_at_too_far`. When the limit is -1, `expires_at` may be omitted, and then the key never expires. A blank string counts as omitted. (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyLifetime_TheStringMinusOneIsNotAnExpiry)
20. The lifetime is checked when a key is created and never when it is used. Lowering the limit leaves existing keys working, and the lists mark them `beyond_limit`. (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) (src: backend/internal/server/handler_admin_credentials.go#beyondLimit) (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyLifetime_ExistingKeysKeepWorkingAndAreMarked)
21. An account holds at most 25 keys. The count includes expired keys. The insert refuses the 26th, and the handler answers `409 too_many_keys`. The count is in the SQL, not in a table constraint, so two creates at the same instant can both pass it. (src: backend/queries/auth.sql:55) (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25)
22. The insert reads the owner's row `FOR SHARE`. It writes the key only while the owner is not disabled, not deleted, not a service account, not a requester, and still holds the role the scopes were checked against. The check and the insert are one statement. Because the owner's row is read `FOR SHARE`, a create that meets a disable, delete or role change already holding that row waits for it and is then refused. The query's comment records the lock order as the creator's row, then the owner's (the planner runs the creator's check as a one-time filter first). When Postgres kills the statement to break a lock cycle, the store runs it again (`dbretry`); a killed statement wrote nothing. Inside a caller's transaction the kill has already aborted that transaction, so the retry fails with it. (src: backend/queries/auth.sql:1) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey) (test: backend/internal/database/authstore/create_key_deadlock_test.go#TestCreateAPIKeyFromSession_SurvivesADeadlock) (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_WaitsForConcurrentLifecycleChange)
23. A session-made key also needs the creator's security epoch to be the one the asking session carries, read `FOR SHARE`. Any change that moves the creator's epoch while the request is in flight (a password reset, a second-factor reset, a disable, a delete or a role change of the creator, among others) refuses the key, and so does a creator row that no longer exists. The handler reads the epoch from the request's session (`askingEpoch`); if the session cannot be read the epoch is 0, which refuses an account whose epoch has ever moved and admits one whose epoch is still 0. (src: backend/queries/auth.sql:1) (src: backend/internal/database/authstore/authstore.go#Store.CreateAPIKeyFromSession) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/server/handler_admin_credentials.go#Server.askingEpoch)
24. A key cannot make a key. Both create routes refuse a machine credential, and the self-service routes refuse it on the whole group. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_KeysCannotMintKeys) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotMintABroaderCredential)
25. Among the routes that carry `DenyMachineCredentials`, so that a key cannot use them: creating, rotating the secret of, or deleting an OAuth client; every user write under `/admin/users` (create, edit, delete, password reset, passkey and connection routes); changing the caller's own password, second factor or passkeys; saving the SAML or OIDC configuration; creating, editing or reapproving a webhook; and every email template route, reads included. The SAML and OIDC configuration is refused to a key on its read as well as its save (the read was open to a key until #730). This list is not every such route (settings writes, status writes, group membership and others carry it too). The cited test pins the password and second-factor enrolment routes only; TestMachineCredential_CannotSetLoginProvidersByAnyRoute pins the SAML and OIDC reads (403 for a key). (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (spec: DESIGN.md, section "Credential Scopes") (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute)
26. A key can read `GET /api/v1/me` whatever its scopes, because that group carries only `RequireMFA` and no scope check. On the other routes a key reaches only what its owner's role admits and its scopes allow. (src: backend/internal/server/routes.go#Server.meRouter) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CanStillReadItsOwnIdentity) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)
27. `GET /api/v1/admin/api-keys` answers an administrator's session with every key, newest first, each with its owner's `owner_email` and `owner_name` and a `beyond_limit` flag. An administrator's key with `credentials:read` sees only its own key. (src: backend/internal/server/handler_admin_credentials.go#Server.handleListAPIKeys) (test: backend/internal/server/handler_admin_responses_test.go#TestAPIKeys_AKeyListsOnlyItself)
28. An administrator's session revokes any key by id with `DELETE /api/v1/admin/api-keys/{id}`. An id that is not a UUID answers `400 bad_request` first. A machine credential may revoke only its own key: a different id answers `404 not_found`, the same as an unknown id. The route needs `credentials:write` for a machine credential, because `DELETE` is a write for `RequireResource`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey) (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireResource) (test: backend/internal/server/handler_admin_responses_test.go#TestAPIKeys_AKeyRevokesOnlyItself)
29. A person revokes their own key with `DELETE /api/v1/me/api-keys/{id}`. The delete includes the owner in its `WHERE` clause, so another person's key answers `404 not_found`. (src: backend/internal/server/handler_me_apikeys.go#Server.handleDeleteMyAPIKey) (src: backend/queries/auth.sql:74) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_CannotTouchSomeoneElsesKey)
30. Staff keep the right to list and revoke their own keys when the setting is off, because a person must be able to remove a credential that acts as them. The routes behind `/me` still refuse a machine credential. (src: backend/internal/server/handler_me_apikeys.go#Server.mayCreateAPIKeys) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_StaffCanRevokeAKeyIssuedForThemWithTheSettingOff)
31. Disabling the owner deletes every key of the account in the same transaction, and so does a soft delete. The statement's own CTE deletes the keys it can see, and a second `DELETE` (`DeleteAllAPIKeysForUser`) in the same transaction deletes any key whose create committed while the statement waited for the account's row. When at least one key went, both write `api_keys_revoked` on the account with `key_revocation_reason` `disabled` or `deleted`. A refused change (the last administrator) deletes nothing. (src: backend/queries/users.sql:312) (src: backend/queries/users.sql:398) (src: backend/queries/users.sql:416) (src: backend/queries/users.sql:435) (src: backend/internal/database/userstore/userstore.go#Store.DisableUnlessLastAdmin) (src: backend/internal/database/userstore/userstore.go#Store.SoftDeleteUnlessLastAdmin) (src: backend/queries/auth.sql:76) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestDisable_RevokesKeys_EnableRestoresNone) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSoftDelete_RevokesKeys)
32. Setting the owner's role deletes every key whose scopes are not all inside the new role's ceiling (`auth.KeyCeiling` of the new role, passed as `keep_scopes`). For a requester the ceiling is empty, so every key goes. The statement's CTE deletes the keys it can see, and a second `DELETE` (`RevokeAPIKeysOutsideScopes`, same `keep_scopes`) in the same transaction deletes the rest. When at least one key went, `api_keys_revoked` is written with reason `role_change`; a promotion that deletes nothing writes no entry. A promotion still deletes a key that holds a scope string the new ceiling does not list (an unknown or retired string). Three further cases follow from the statement: setting the role the account already holds changes no other row (no session or connection ends) but still deletes the keys outside that role's ceiling (the `held` step); a key with no scopes survives every role change except one to requester (`k.scopes <@ keep` holds for an empty array); and `users:write` and `settings:write` are in no ceiling (`offeredWritable`), so an administrator's key holding either is deleted on any role change. A refused change (the last administrator) deletes nothing. (src: backend/queries/users.sql:453) (src: backend/queries/users.sql:507) (src: backend/queries/users.sql:531) (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole)
33. An administrator's password reset deletes every key of the account, in the reset's transaction, when the body sends `revoke_api_keys` as true. The reason is `password_reset`. Without the flag no key is touched; no other recovery path (second-factor reset, console unlock, the owner's own password change, the owner's own second-factor and passkey changes, an administrator's passkey removal, "sign out everywhere", ending the sessions that did not prove a factor) deletes keys. (src: backend/internal/server/handler_admin_users.go#Server.handleAdminResetPassword) (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword) (test: backend/internal/server/handler_apikey_revoke_on_reset_test.go#TestAdminPasswordReset_CanRevokeEveryKeyAndSaysHowMany)
34. A lifecycle change that deletes at least one key writes its `api_keys_revoked` entry in the same transaction as the change. If the entry cannot be written, the whole change is undone. The transaction is retried on a deadlock or serialization failure. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/domain/user/connection_reasons.go#ConnReasonRoleChange)
35. Enabling a disabled account restores none of its keys. (test: backend/internal/server/handler_disabled_credentials_test.go#TestReEnabledUser_APIKeyStaysGone)
36. The expiry ends a key at the instant it is reached: `Expired` is true when now is at or after `expires_at`. No job deletes an expired key. (src: backend/internal/domain/auth/apikey.go#APIKey.Expired) (src: backend/internal/domain/auth/apikey.go#APIKey)
37. A key's `last_used_at` is written by the request that uses it, inline, when the stored value is missing or at least five minutes old. The write runs with the request's cancellation removed, so a client that hangs up does not stop it. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#apiKeyUsedGranularity) (test: backend/internal/middleware/apikey_last_used_test.go#TestAPIKeyAuth_RecordsLastUsed)
38. Every write a key makes counts against its owner's machine budget, the bucket `user:<owner id>:machine`. The keys of an account share one budget of `ACTOR_RATE_LIMIT_PER_MINUTE` writes a minute (300 by default); a write over it answers `429 rate_limited` with `Retry-After`. That budget is also shared with the account's MCP connection tokens, because a connection token's actor has the same user id and sets `Machine`. An OAuth client's tokens act as the client's own service user, which cannot be given a key, so each client has a machine budget of its own. The account's browser sessions have a second budget of the same size (`user:<id>:session`). GET, HEAD and OPTIONS are not counted. The check runs on the root chain, after authentication and before any route's own checks, so a write that a route then refuses has already been counted. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/config/config.go#Config.ActorRateLimitPerMinute) (src: backend/internal/server/server.go#Server.buildRouter) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount)
39. A webhook whose `api_key_id` is set is paused while that key is missing, expired (by the application's clock, the same rule as `Expired`), or belongs to an owner who is disabled or deleted. A hook with no `api_key_id` is paused only when its stored signing secret cannot be read under the current `SESSION_SECRET` key (`SecretUnreadable`). That pause carries the secret's reason, not the key's, and it applies whatever the key link is. The key pause is judged from the live rows when the hook is read or sent, not stored. (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/authstore/authstore.go#markPaused) (test: backend/internal/database/webhook_atrest_test.go#TestWebhookSecret_UnreadableIsPausedInTheDispatchListing) At the commit in `verified_at` no route writes a non-null `api_key_id`: the create route is refused to keys and stores none, and a re-point clears it (rule 41). Only hooks that a key made or re-pointed before keys lost those routes carry the link. (src: backend/queries/auth.sql:198) (src: backend/internal/database/authstore/authstore.go#markPaused) (src: backend/internal/database/authstore/authstore.go#Store.pausedSet) (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_FailsClosedWhateverEndsTheKey)
40. A paused hook sends nothing: it is skipped when an event is fanned out, a queued retry that finds it paused is dropped with reason `paused`, and a manual redelivery is refused. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.paused) (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.deliverQueued) (src: backend/internal/server/notify/webhook.go#ErrWebhookPaused) (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_ARevokedKeysWebhookStopsFiring)
41. A session lifts a pause in one of two ways, both behind a fresh proof and both refused to a key: `POST /api/v1/admin/webhooks/{id}/reapprove`, or a `PATCH` that changes the hook's URL (a re-point). Each sets `webhook_configs.api_key_id` to NULL, so the hook is tied to no key. A `PATCH` that leaves the URL as it is keeps the link, and so the pause. (src: backend/internal/server/handler_admin_credentials.go#Server.handleReapproveWebhook) (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/queries/auth.sql:194) (test: backend/internal/server/handler_webhook_key_pause_test.go#TestWebhookKeyPause_AKeyCannotReapprove)
42. A key sees only its own key in the admin list, and it can revoke only its own key. It cannot read or revoke another key by id. (src: backend/internal/server/handler_admin_credentials.go#Server.handleListAPIKeys) (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey) (test: backend/internal/server/handler_admin_responses_test.go#TestAPIKeys_AKeyRevokesOnlyItself)

## Edge cases

1. A 26th key for an account is refused with `409 too_many_keys`. (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25)
2. Expired keys count toward the 25-key cap. (src: backend/queries/auth.sql:55)
   > [!question] No test pins this.
3. A key whose create commits while a disable, a delete, a demotion to requester, or a demotion whose ceiling does not hold the key's scopes is waiting for the owner's row is deleted by that change's second `DELETE`, and counted in the number of keys the change reports. A key the new ceiling does hold survives a demotion. (test: backend/internal/database/authstore/create_key_test.go#TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey)
4. An expired key answers as if no credential were sent. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough)
5. A key whose owner is disabled answers `401` on an ordinary route, the same as no credential. (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_DisablingTheOwnerStopsTheKey)
6. A key whose owner is a requester authenticates nobody. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody)
7. A key asking to create a key gets `403 session_required`, on the create route and on the list, scope and revoke routes of `/me/api-keys`. (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_KeysCannotMintKeys)
8. A key that posts to `POST /api/v1/auth/local/mfa/verify` gets `403 session_required` from `DenyMachineCredentials` on that route, so it cannot spend the owner's second-factor budget. The test asserts the `403` on six attempts and that the owner can still sign in; it does not check the code. (src: backend/internal/server/routes.go#Server.authRouter) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSpendTheMFABudget)
9. A staff member whose setting is off gets `403 api_keys_not_allowed` on `POST /api/v1/me/api-keys`. (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_StaffNeedsTheSetting)
10. A name of 100 runes is accepted. A name of 101 runes, an empty name, a name with a right-to-left override, and a name of only a zero-width space are refused with `invalid_name`. (test: backend/internal/server/handler_credential_metadata_test.go#TestCreateAPIKey_NameRules)
11. A scope the owner's role cannot hold, such as `users:write` or `settings:read` for staff, is refused with `invalid_scope` and nothing is stored. (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_ScopesNeverExceedTheOwnersRole)
12. An `expires_at` of the string `-1` is `invalid_expires_at`, not a request for no expiry. (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyLifetime_TheStringMinusOneIsNotAnExpiry)
13. An `expires_at` further away than the lifetime is `expires_at_too_far`, and one just inside it is accepted. (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyLifetime_DefaultIsTwoYearsAndExpiryIsRequired)
14. An administrator's key that holds every scope and calls `DELETE /api/v1/admin/api-keys/{its own id}` is revoked with `204`; the same key gets `404` for another account's key and for its owner's other key. (test: backend/internal/server/handler_admin_responses_test.go#TestAPIKeys_AKeyRevokesOnlyItself) An administrator's key without `credentials:write` answers `403 insufficient_scope` on the same call, and a staff key answers `403 forbidden` (the role check). (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/server/routes.go#Server.adminRouter)
   Not every key is checked by one test: TestParity_RoutePolicyAgreesWithMatrix pins the `403 insufficient_scope` for a key with no scope on every machine route, this one included, and checks keys holding other scopes only with a sample; no test names this call for a key holding other scopes. A staff key cannot revoke itself at all: the admin route refuses its role and `/me/api-keys` refuses every machine credential (TestMeAPIKeys_KeysCannotMintKeys). DESIGN.md, section "Credential Scopes", says "Listing and revoking stay open to a key on the admin routes", which is true only for an administrator's key with `credentials:read` or `credentials:write`.
15. A key with no scopes cannot be created (`scopes_required`). A key that holds no scopes, such as one from before enforcement, is refused with `403 insufficient_scope` by `RequireResource` on each route that names a resource (an administrator's key; a staff key meets the role check first where the route does not admit staff), and `GET /api/v1/me` still answers (rule 26). (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/middleware/auth.go#RequireResource) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix) (test: backend/internal/server/handler_scope_enforcement_test.go#TestScopeEnforcement_CatalogueIsItselfScoped)
16. A key that holds a valid scope but calls a route for another resource is refused with `403 insufficient_scope`. (src: backend/internal/middleware/auth.go#RequireScope)
   Not every key is checked by one test: TestParity_RoutePolicyAgreesWithMatrix checks this on each machine route with a sample of the harness's keys, not with every key; no test names a single route for it.
17. A `PATCH` of a webhook whose stored signing secret cannot be read, sending no `secret` field, answers `409 webhook_secret_unreadable`, whatever else the body changes, once the body has passed the handler's own checks: a field that fails validation, and a re-point or a turn-on without a fresh proof, are answered first, before the write. Sending a new secret lifts the unreadable state (the pause from the secret ends; a key pause still applies). Sending an empty secret clears it. (src: backend/internal/server/handler_admin_credentials.go#webhookPatch.applyTo) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (test: backend/internal/server/handler_webhook_secret_unreadable_http_test.go#TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409) (test: backend/internal/server/handler_webhook_secret_unreadable_test.go#TestWebhookPatch_NewSecretUnpauses)

## Flows

Creating a key from the browser. A staff or administrator session creates the key, and the key is shown once.

```mermaid
sequenceDiagram
    participant B as Browser session
    participant R as Route chain
    participant H as Create handler
    participant S as authstore
    participant DB as Postgres
    B->>R: POST /api/v1/me/api-keys
    R->>R: root chain: SessionAuth, APIKeyAuth, BearerAuth, cleanup gate, ActorLimit (counts the write)
    R->>R: RequireRole(admin, staff, user), DenyMachineCredentials, RequireMFA, RequireRole(admin, staff), RequireRecentAuth
    R->>H: session with a proof from the last 15 minutes
    H->>H: mayCreateAPIKeys (staff need the setting)
    H->>H: decodeJSON, validateCredentialName, refuse user_id, checkKeyScopes, checkKeyExpiry
    H->>H: GenerateToken, prefix GHD_
    H->>S: CreateAPIKeyFromSession(key, role, epoch)
    S->>DB: one INSERT: owner FOR SHARE, creator epoch, count < 25
    DB-->>S: 1 row, or 0 rows
    S-->>H: nil, or (0 rows, re-read in this order) ErrSessionStale, ErrNotFound, ErrUserDisabled, ErrServiceAccount, ErrRequesterCannotOwnKey, ErrRoleChanged, ErrTooManyKeys, else ErrRoleChanged
    H->>H: auditAPIKey (best effort, detached)
    H-->>B: 201 with token, shown once
```

Caption: the create route of a key made by its owner. The administrator route `POST /api/v1/admin/api-keys` has its own route order (rule 8) and owner checks (rule 9), then runs the same `issueAPIKey`. (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/database/authstore/authstore.go#refusal) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/server/routes.go#Server.meRouter)

How a presented key is judged on each request.

```mermaid
flowchart TD
    A[Authorization ApiKey header] --> B{SessionAuth: explicit credential?}
    B -->|yes| C[cookie ignored]
    C --> D[APIKeyAuth: SHA-256 of the value after ApiKey, look up hashed_token, then the owner]
    D -->|lookup fails| X[500 internal_error, logged; not anonymous]
    D -->|no key or no owner| N[no actor: the request goes on as anonymous]
    D -->|found| E{now at or after expires_at?}
    E -->|yes| N
    E -->|no| F{owner active?}
    F -->|no| N
    F -->|yes| G{owner role ceiling not empty?}
    G -->|no, requester| N
    G -->|yes| H[write last_used_at if missing or at least 5 minutes old]
    H --> I[actor: owner id, owner role, MFAPassed, key scopes, Machine, APIKeyID]
    I --> J[ActorLimit for writes, then the route's own checks in its order, then handler]
```

Caption: the order in `APIKeyAuth` and the checks after it. The root chain runs `SessionAuth`, `APIKeyAuth`, `BearerAuth`, the cleanup gate (`CleanupOnlyGate`, which never stops a key: a machine credential is never a restricted session) and `ActorLimit` in that order on `/api/`. The route's own order differs by router (rule 8 and [[request-policy]]). (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/server.go#Server.buildRouter)

The lifecycle of one stored key.

```mermaid
stateDiagram-v2
    [*] --> Usable: issued, row inserted
    Usable --> Refused: expires_at reached (row stays)
    Usable --> Gone: DELETE by owner, admin or itself
    Usable --> Gone: owner disabled, deleted, or moved to a role that cannot hold it
    Usable --> Gone: administrator password reset with revoke_api_keys
    Refused --> Gone: a delete, or the owner's lifecycle change
    Gone --> [*]
```

Caption: a key is either usable, refused while its row remains, or gone. Expiry changes no row. The owner's lifecycle changes delete rows in the same transaction. (src: backend/internal/domain/auth/apikey.go#APIKey.Expired) (src: backend/queries/users.sql:312) (src: backend/queries/users.sql:453)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/api-keys` | `listAPIKeys` | An administrator's session (all keys). An administrator's key with `credentials:read` (its own key only). |
| POST | `/api/v1/admin/api-keys` | `createAPIKey` | An administrator's session with a fresh proof. Refused to every machine credential. |
| DELETE | `/api/v1/admin/api-keys/{id}` | `deleteAPIKey` | An administrator's session (any key). An administrator's key with `credentials:write` (its own key only). |
| GET | `/api/v1/admin/scopes` | `listScopes` | An administrator's session, or an administrator's key with `credentials:read`. `?role=admin` or `?role=staff` narrows the list to that ceiling; any other `role` value is `400 bad_request`. |
| GET | `/api/v1/me/api-keys` | `listMyAPIKeys` | Any signed-in session that has passed the second factor. Refused to a machine credential. |
| POST | `/api/v1/me/api-keys` | `createMyAPIKey` | An administrator's session always. A staff session when `staff_can_create_api_keys` is on. A fresh proof. Refused to a machine credential. |
| GET | `/api/v1/me/api-keys/scopes` | `listMyAPIKeyScopes` | An administrator or staff session. Refused to a machine credential. |
| DELETE | `/api/v1/me/api-keys/{id}` | `deleteMyAPIKey` | Any signed-in session that has passed the second factor. Refused to a machine credential. |

The `/me` routes are in `Server.meRouter` and the administrator routes in `Server.adminRouter`. The capability table cells are in `backend/internal/domain/capability/routes.go`. Operation ids are in docs/api/openapi.yaml. (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/routes.go#Server.adminRouter) (src: docs/api/openapi.yaml#listAPIKeys) (src: docs/api/openapi.yaml#createAPIKey) (src: docs/api/openapi.yaml#deleteAPIKey) (src: docs/api/openapi.yaml#listMyAPIKeys) (src: docs/api/openapi.yaml#createMyAPIKey) (src: docs/api/openapi.yaml#deleteMyAPIKey)

Request fields of both create routes: `name` (required), `scopes` (required list), `expires_at` (RFC 3339, required while a lifetime applies), and on the administrator route `user_id` (the self-service route declares `user_id` only to refuse it). Any other field is `400 unknown_field`. The 201 answer carries `id`, `token` (shown once), `name`, `expires_at`, `user_id` and `created_by`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey)

Errors on create, in the order the code tests them. Before either route's own checks, the root chain can answer for any `/api/` request (the origin guard, the cleanup gate's `403 mfa_cleanup_required` for a restricted session, and `ActorLimit`'s `429 rate_limited` for a signed-in caller over its write budget); see [[request-policy]].

- Administrator route (`POST /api/v1/admin/api-keys`), route level, in order: `401 unauthorized` (no credential), `403 forbidden` (not an administrator: a staff or requester session, a staff key, any OAuth client), `403 password_change_required` (a session that still owes a password change), `403 mfa_required` (a session that has not passed the second factor), `403 insufficient_scope` (a key without `credentials:write`), `403 session_required` (any other machine credential), `403 reauth_required` (a session whose proof is stale).
- Self-service route (`POST /api/v1/me/api-keys`), route level, in order: `401 unauthorized` (no credential), `403 session_required` (any machine credential, whatever its owner's role), `403 password_change_required`, `403 mfa_required`, `403 forbidden` (a requester), `403 reauth_required`. Then, first in the handler, `403 api_keys_not_allowed` (staff with `staff_can_create_api_keys` off).
- Handler, both routes, in order: the body decoder's refusals (an empty body `400 bad_request`, then a type other than `application/json` `415 unsupported_media_type`, then `413 request_too_large`, `400 unknown_field`, or `400 bad_request` for a body that does not decode or has data after the value); `400 invalid_name`; on the administrator route, only when `user_id` names another account, `404 not_found` (an unknown or deleted owner), `400 service_account_cannot_own_key`, `400 requester_cannot_own_key`, `400 cannot_issue_for_administrator`, `400 user_disabled`; on the self-service route, `400 bad_request` (any `user_id` field); then `400 scopes_required`, `400 invalid_scope`, `400 expires_at_required`, `400 invalid_expires_at`, `400 expires_at_too_far`.
- The insert, whose refusal is re-read to say why, in this order: `401 session_ended` (the creator's security epoch moved, or the creator's row is gone), `404 not_found` (the owner is deleted or gone), `400 user_disabled`, `409 service_account`, `400 requester_cannot_own_key`, `409 conflict` (the owner's role changed), `409 too_many_keys`, and `409 conflict` again when none of these holds at the re-read (the cause has passed). Any other store error is `500 internal_error`.

The route orders are in `adminRouter` and `meRouter` (rule 8). The handler's codes for the insert are in `keyCreateError`, which hands `ErrSessionStale` and `ErrServiceAccount` to `handleError`; the store's order is in `refusal`, and `createAPIKey` reads the creator before the owner. The shared error envelope is in backend/internal/apierr/apierr.go. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey) (src: backend/internal/database/authstore/authstore.go#refusal) (test: backend/internal/server/key_create_error_test.go#TestKeyCreateError_AnswersEveryRefusalOfTheInsert) (test: backend/internal/server/parity_routepolicy_test.go#TestParity_RoutePolicyAgreesWithMatrix)

### MCP tools

Not applicable: no MCP tool creates, lists or revokes a key. A key reaches MCP only through its scopes. See [[mcp-server]].

### UI

- `frontend/src/pages/admin/APIKeysPage.tsx`: the administrator's page at `/admin/api-keys` (route guard `requireAdmin`, in `frontend/src/router.tsx`). It lists every key with its owner.
- `frontend/src/components/ApiKeysSection.tsx`: the section on the Account page (`frontend/src/pages/AccountPage.tsx`) that creates and lists a person's own keys.
- `frontend/src/api/apikeys.ts`: the client for the `/me` routes. `frontend/src/api/admin.ts` holds the administrator's calls.

![API keys section of a staff account: the key created notice, permission checkboxes for tickets, groups and requester search, and an existing key](../../assets/screenshots/36-account-api-keys.png)

*Screen: your account, API keys, signed in as Jordan Blake (staff), extras seed. Shot 36-account-api-keys.png, captured at 886631b18f9b.*

## Configuration

- [[settings-keys#staff_can_create_api_keys]]: boolean, default `false`. Staff may create their own keys only while it is on. Changing it needs a fresh proof (step-up).
- [[settings-keys#api_key_max_lifetime_years]]: integer 1 to 5, or -1 for no limit, default `2`; a stored value outside those reads as `2`. Changing it needs a fresh proof.
- [[env-vars#ACTOR_RATE_LIMIT_PER_MINUTE]]: the per-account write budget a minute; all of an account's keys share its machine budget (rule 38). Default `300`; `0` turns it off; a negative value is refused when the configuration loads. (src: backend/internal/config/config.go#Config.ActorRateLimitPerMinute)

## Events and audit

| Action | Entity | When | Written | Fields |
|---|---|---|---|---|
| `api_key_issued` | `api_key` (the key's id) | A key is created | Best effort, detached from the request's cancellation. A failed write is logged, and the key stays. | `owner_user_id`, `on_behalf` (owner is not the actor), `scopes` (comma-joined), `expires_at` when set. The name is not written. |
| `api_key_revoked` | `api_key` | A key is deleted by its owner, an administrator or itself | Best effort, detached, as above | The same fields as `api_key_issued`. |
| `api_keys_revoked` | `user` (the owner) | A lifecycle change deletes one or more keys | In the same transaction as the change; a failure undoes the change | `keys_revoked` (a count) and `key_revocation_reason`: `role_change`, `disabled`, `deleted` or `password_reset`. Migration 000072 writes the same action with reason `upgrade` and no actor. |

(src: backend/internal/server/handler_admin_credentials.go#Server.auditAPIKey) (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:27) (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_IssuingAndRevokingIsAudited)

The webhook events of a paused hook are in [[webhooks]]. The key's id is what the audit view filters on for "everything this key did" (see [[audit]]).

## Security notes

- The server returns the raw key once, in the 201 body, and stores only its SHA-256 digest. A digest leak does not reveal a usable key, because a key is 256 random bits. (src: backend/internal/domain/auth/apikey.go#GenerateToken)
- A key cannot widen its reach, change how its owner signs in, or create another key or OAuth client. A stolen key is therefore bounded by its scopes, its owner's role and its expiry. Revoking the key removes the access it gave. (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/server/routes.go#Server.adminRouter)
- The key is refused the routes that change how an account authenticates, so a leaked key cannot lock the owner out. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotTakeOverTheAccount)
- Keys are refused to requesters. A key whose owner is a requester (for example one the deletions missed) authenticates nobody at request time. (src: backend/internal/middleware/auth.go#APIKeyAuth) (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody)
- `APIKeyAuth` does not refuse a key whose owner is a service account. The create paths refuse such an owner (rules 9 and 22), and migration 000072 does not delete such keys, so a key a service account was given before that rule would still authenticate. (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:20)
- The comment on `ResourceCredentials` in the code disagrees with the routes; see the question under Open questions. Both create routes refuse a machine credential (rule 24). (src: backend/internal/domain/auth/scope.go#ResourceCredentials) (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Credential Scopes")
- A leaked key's use is recorded in `last_used_at` no more often than every five minutes, so `last_used_at` does not show every request. (src: backend/internal/middleware/auth.go#apiKeyUsedGranularity)

## Tests that pin it

- backend/internal/database/authstore/create_key_test.go: `TestCreateAPIKey_CapAt25` (the 26th key is refused and a revoke makes room), `TestCreateAPIKey_WaitsForConcurrentLifecycleChange`, `TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey`.
- backend/internal/server/handler_me_apikeys_test.go: `TestMeAPIKeys_KeysCannotMintKeys` (a staff key, an administrator's key and an OAuth client get `session_required` on all four `/me/api-keys` routes), `TestMeAPIKeys_ScopesNeverExceedTheOwnersRole`, `TestMeAPIKeys_StaffNeedsTheSetting`, `TestMeAPIKeys_RequestersNeverGetNewKeys`, `TestMeAPIKeys_DisablingTheOwnerStopsTheKey`, `TestMeAPIKeys_CannotTouchSomeoneElsesKey`, `TestMeAPIKeys_StaffCanRevokeAKeyIssuedForThemWithTheSettingOff`, `TestMeAPIKeys_IssuingAndRevokingIsAudited`.
- backend/internal/server/handler_me_machine_test.go: `TestMachineCredential_CannotMintABroaderCredential` (an administrator's key holding `credentials:write` gets `session_required` on the admin create route), `TestMachineCredential_CannotTakeOverTheAccount`, `TestMachineCredential_CanStillReadItsOwnIdentity`, `TestMachineCredential_CannotSpendTheMFABudget`.
- backend/internal/server/handler_apikey_owner_test.go: `TestAdminIssueKey_OnlyStaffAndTheAdministratorThemselvesCanOwnOne`; backend/internal/server/handler_admin_apikeys_onbehalf_test.go: `TestAdminIssueKey_TheNamedUserMustBeLive`.
- backend/internal/server/key_create_error_test.go: `TestKeyCreateError_AnswersEveryRefusalOfTheInsert` (the HTTP answer for each insert refusal except `ErrSessionStale` and `ErrServiceAccount`).
- backend/internal/server/handler_scope_enforcement_test.go: `TestCredentialCreation_RefusesAuditWrite`, `TestScopeEnforcement_CatalogueIsItselfScoped`.
- backend/internal/server/parity_routepolicy_test.go: `TestParity_RoutePolicyAgreesWithMatrix` (the first refusal a machine caller meets on each session-only and machine route, with sampled callers; a scopeless key on every machine route; `GET /me` for every live credential; the `/me` session-before-role order).
- backend/internal/server/handler_admin_responses_test.go: `TestAPIKeys_SignedInAdminRevokesAnotherUsersKey`, `TestAPIKeys_AKeyListsOnlyItself`, `TestAPIKeys_AKeyRevokesOnlyItself` (a key holding every scope).
- backend/internal/server/handler_credential_metadata_test.go: `TestCreateAPIKey_NameRules`.
- backend/internal/server/handler_apikey_lifetime_test.go: `TestAPIKeyMaxLifetimeSetting`, `TestAPIKeyLifetime_DefaultIsTwoYearsAndExpiryIsRequired`, `TestAPIKeyLifetime_TheStringMinusOneIsNotAnExpiry`, `TestAPIKeyLifetime_ExistingKeysKeepWorkingAndAreMarked`.
- backend/internal/server/apikey_expiry_test.go: `TestCreateAPIKey_HonoursTheExpiryItWasGiven`.
- backend/internal/server/apikey_role_scopes_test.go: `TestScopesForRole_MatchTheRouter`.
- backend/internal/middleware/auth_test.go: `TestAPIKeyAuth_ExpiredKey_PassesThrough`, `TestAPIKeyAuth_DisabledUser_AttachesNoActor`, `TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody`, `TestSessionAuth_KeyHeaderWins`.
- backend/internal/middleware/apikey_last_used_test.go: `TestAPIKeyAuth_RecordsLastUsed`.
- backend/internal/server/handler_apikey_last_used_test.go: `TestAPIKey_LastUsedIsRecordedOnUse`.
- backend/internal/database/userstore/key_lifecycle_test.go: `TestDisable_RevokesKeys_EnableRestoresNone`, `TestSetRole_DemotionRevokesKeysOutsideTheRole`, `TestSoftDelete_RevokesKeys`.
- backend/internal/database/userstore/session_epoch_test.go: `TestAdminPasswordReset_RevokesKeysInItsTransaction`.
- backend/internal/server/handler_apikey_revoke_on_reset_test.go: `TestAdminPasswordReset_CanRevokeEveryKeyAndSaysHowMany`, `TestAdminPasswordReset_AWeakPasswordRevokesNothing`.
- backend/internal/server/handler_disabled_credentials_test.go: `TestDisabledUser_APIKeyStopsWorking`, `TestReEnabledUser_APIKeyStaysGone`.
- backend/internal/server/handler_webhook_key_pause_test.go: `TestWebhookKeyPause_ARevokedKeysWebhookStopsFiring`, `TestWebhookKeyPause_FailsClosedWhateverEndsTheKey`, `TestWebhookKeyPause_AKeyCannotReapprove`.
- backend/internal/database/migration_000072_api_keys_owner_cleanup_test.go: `TestMigration072_KeyCleanup`.
- backend/internal/middleware/actorlimit_test.go: `TestActorLimit_TwoBucketsPerAccount`.

## Rebuild checklist

- [x] C1 Tables `api_keys`, `users` (owner), `audit_log`, `webhook_configs` (the link) listed and linked.
- [x] C2 Every key route listed with method, path, operationId and who may call.
- [x] C3 MCP twins: none (not applicable, see MCP Tools).
- [x] C4 Settings keys linked; the rate-limit variable linked.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Audit actions and the `api_keys_revoked` reasons listed.
- [x] C7 UI pages named by path.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: [[adr-0008-secrets-stored-as-hashes]], [[adr-0009-credentials-follow-owner]], [[adr-0010-fresh-proof-for-credentials]].
- [x] C10 Open questions flagged.
- [x] C11 Facts stated in this note. The ceilings (22, 4, 0) were counted with `auth.All` and `auth.ScopesForRole` at the commit in `verified_at`.
- [ ] Feature-specific: rebuild `GHD_` plus 64 hex keys, the SHA-256 lookup, the 25 cap in the insert, the step-up on create, the owner-change deletes in one transaction, the 5-minute last-used stamp, and the webhook pause. Pass: the tests in the list above.

## Open questions

> [!question] DESIGN.md, section "Credential Scopes", says "Listing and revoking stay open to a key on the admin routes". The code needs `credentials:read` to list and `credentials:write` to revoke, so a key without `credentials:write` cannot revoke itself, and a staff key cannot revoke itself at all (its `/me` routes refuse machine credentials). The note follows the code. Which is meant?

> [!question] The comment on `ResourceCredentials` (`backend/internal/domain/auth/scope.go`) says: "ResourceCredentials covers API keys and OAuth clients. A credential holding credentials:write can mint another credential, so it is an escalation path by design — treat it as equivalent to the owner's full access, and prefer not to grant it to an integration." The code refuses every machine credential on `POST /api/v1/admin/api-keys`, `POST /api/v1/me/api-keys`, `POST /api/v1/admin/oauth-clients` and `POST /api/v1/admin/oauth-clients/{id}/rotate-secret` (`DenyMachineCredentials`), and DESIGN.md, section "Credential Scopes", says "**Keys can't make keys** (Erik, 2026-10-16). Only a signed-in person creates an API key, on `/me/api-keys` or `POST /admin/api-keys`." This note states what the routes do and does not decide which is meant.

`api_keys` has no index on `user_id`, although the cap and every per-account list filter on it (see [[data-credentials]]).