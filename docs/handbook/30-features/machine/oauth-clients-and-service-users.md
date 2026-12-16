---
title: OAuth clients and service users
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/oauth.go
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/user.go
  - backend/internal/server/handler_oauth_token.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/credentials_audit.go
  - backend/internal/server/respond.go
  - backend/internal/server/routes.go
  - backend/internal/middleware/auth.go
  - backend/internal/database/authstore/authstore.go
  - backend/queries/auth.sql
  - backend/queries/users.sql
  - backend/internal/database/migrations/000041_oauth_client_service_users.up.sql
  - backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql
design_sections:
  - OAuth Clients and Service Users
  - OAuth token endpoint (C-09)
  - Authentication Methods
  - Credential Scopes
  - "A credential's life follows its owner's (C-03, F5)"
  - "Fresh proof for actions that make credentials (C-02)"
migrations: ["000001", "000041", "000074"]
openapi_tags: ["Authentication", "Admin: Credentials", "Admin: Users"]
aliases: [OAuth client, client credentials, service user, service account, integration client]
---
# OAuth clients and service users

An OAuth client is an integration's identity. It is a client id and a client secret, which it exchanges for a one-hour bearer token with the client-credentials grant. A client never acts as nobody and never acts as "staff in general". It acts as its **service user**: one `users` row, made with the client, named after it, holding the staff role and no password or second factor. Its token carries the client's scopes, and the scopes narrow what that service user may reach. Ticket visibility comes from the service user's groups.

**Spec:** `DESIGN.md`, sections "OAuth Clients and Service Users", "OAuth token endpoint (C-09)", "Authentication Methods" and "Credential Scopes". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The user-consented connection tokens of MCP are a different credential and are in [[mcp-connections]]. The API key is in [[api-keys]].

## Scope

In: creating, listing, rotating and deleting a client; the service user's role, name, state and restrictions; the client-credentials token endpoint and the token it issues; the per-request check that accepts or refuses a token; the last-used stamp; and the audit entries.

Out: API keys ([[api-keys]]); the authorization-code connections ([[mcp-connections]]); the scope catalogue ([[auth-methods-and-scopes]]); the groups and their scope rules ([[groups-and-scope]]); the table layout ([[data-credentials#oauth_clients]]); the fresh-proof rule ([[fresh-proof-reauth]]).

## Concepts

- **OAuth client**: a `client_id` (16 lowercase hex characters) and a secret (64 lowercase hex characters). See [[glossary#OAuth client]].
- **Service user**: the `users` row a client acts as. `service_account` is true. See [[glossary#Service user]].
- **Client row id**: `oauth_clients.id`, a UUID. It is the subject of the token and the id the audit trail names.
- **Secret version** (`sv`): the first 16 hex characters of the stored secret hash. A rotation changes it.
- **Switched off**: a client whose service user is disabled or deleted. Its token is refused.

## Data

| Table | Role here | Data note |
|---|---|---|
| `oauth_clients` | Client id, secret hash, name, scopes, the service user it acts as, last token issue. | [[data-credentials#oauth_clients]] |
| `users` | The service user row: staff role, `service_account` true, address `oauth-<client row id>@service-account.invalid`, no password or factor. | [[data-identity-and-sessions#users]] |
| `audit_log` | Created, rotated and deleted entries, written in the same transaction as each change. | [[data-audit]] |

## Rules

1. Creating a client makes its service user in the same SQL statement: a `users` row with role `staff`, `service_account` true, the client's name, and the address `oauth-<client row id>@service-account.invalid`. Either both rows exist or neither does. (src: backend/queries/auth.sql:93) (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession) (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:27) (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_CreateMakesItsServiceUser)
2. The client id is the first 16 characters of a random token, so 16 lowercase hex characters. The secret is 32 random bytes as 64 lowercase hex characters, with no prefix. The server stores the SHA-256 hex of the secret, and the raw secret is returned once. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient) (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/auth/oauth.go#OAuthClient)
3. A client's name and its scopes are validated when the client is created. The name follows the same rule as a key's name (1 to 100 runes, no control or invisible characters). Scopes are required and must sit inside the staff role's ceiling, the same ceiling a key owned by staff has. Errors: `400 invalid_name`, `400 scopes_required`, `400 invalid_scope`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient) (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (test: backend/internal/server/handler_credential_metadata_test.go#TestCreateOAuthClient_NameRules) (test: backend/internal/server/handler_oauth_client_scope_ceiling_test.go#TestAdminCreateOAuthClient_ScopesNeverExceedTheServiceUsersRole)
4. The scope check runs only at creation. A later role change of the service user changes no client row, so the client keeps its scopes. The request-time role check still refuses what the role cannot reach. (src: backend/queries/users.sql:453) (src: backend/internal/middleware/auth.go#BearerAuth) (spec: DESIGN.md, section "OAuth Clients and Service Users")
5. Creating a client and rotating its secret need a signed-in session and a fresh proof, and a machine credential is refused both. Deleting a client needs a session, and a machine credential is refused. Listing clients needs a session or a key with `credentials:read`. A create or a rotation is written only while the administrator's account still has the security epoch of the session that asked (`askingEpoch`): the store's transaction first reads the administrator's row `FOR SHARE` (`LockUserForCredentialWrite`) and compares the epoch, and a recovery of that account that landed while the request was in flight (a password reset, for example), or a deleted account, refuses the write with `401 session_ended`, nothing written. The epoch checked is the administrator's, never the service user's. A restricted administrator session (see [[mfa-totp]]) that reaches these routes is refused `403 mfa_cleanup_required` by the root cleanup gate before the handler runs, as [[api-keys]] rule 8 describes for keys. On a rotation the check comes before the client is read, so a stale session is told `session_ended` whether or not the client exists. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/handler_admin_credentials.go#Server.askingEpoch) (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession) (src: backend/internal/database/authstore/authstore.go#Store.RotateOAuthClientSecretFromSession) (src: backend/queries/users.sql:705) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_RefusedRequestsChangeNothing) (test: backend/internal/server/factor_write_epoch_test.go#TestEpoch_AnOAuthClientSecretMintedFromASessionEndedInFlightIsNotWritten) (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor)
6. The token endpoint is `POST /api/v1/auth/oauth/token`. It accepts only `grant_type` `client_credentials`; any other value answers `400 unsupported_grant_type`. (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_UnknownGrantType)
7. The body is a form (`application/x-www-form-urlencoded`) or JSON (`application/json`). Any other media type answers `415`. A form is capped at 64 KiB and answers `413 request_too_large` beyond it. A JSON body is capped at the API's 1 MiB. A form that cannot be parsed is `400 invalid_request` ("the form could not be read"), and a form that sends `grant_type`, `client_id`, `client_secret` or `scope` twice is `400 invalid_request` ("<field> must not be sent more than once"). (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_oauth_token.go#maxTokenForm) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_OtherContentTypeIs415)
8. HTTP Basic carries the client's credentials on the form branch only. On the JSON branch an `Authorization` header is ignored. A `client_secret` in the body together with Basic is `400 invalid_request`, and a `client_id` in the body that differs from the Basic one is `400 invalid_request`. A malformed Basic header is `401 invalid_client` with a `WWW-Authenticate: Basic realm="go-help-desk"` challenge. So is every `401` the grant answers for a request that sent Basic, not only a malformed header. (src: backend/internal/server/handler_oauth_token.go#readBasic) (src: backend/internal/server/handler_oauth_token.go#challengeBasic) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_BasicAndFormBody) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_JSONIgnoresABasicHeader)
9. The secret is hashed before the lookup and compared with the stored hash in constant time. An unknown client and a wrong secret get the same `401 invalid_client`, with the same body. A `client_id` holding a NUL or bytes that are not UTF-8 names no client, and gets the same answer. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_refusals_test.go#TestOAuthToken_Refusals)
10. A failed client lookup answers `500`, not `401`, so an outage does not look like a revoked secret. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_lookup_test.go#TestOAuthToken_LookupFailureIsNotBadCredentials)
11. After the secret matches, the token endpoint refuses a client whose service user is disabled or deleted, or is not a service account, with `401 invalid_client` and the words "this client is switched off". The check comes after the secret, so only a holder of the secret learns that the client is off. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance)
12. The optional `scope` field is split on white space, and a repeated entry is taken once. Every entry must be one of the client's scopes. The token then carries only the requested ones. An entry the client does not hold answers `400 invalid_scope` and names the first one, cut to 100 characters. Without `scope`, or with one that holds only white space, the token carries all the client's scopes. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeSubsetNarrowsToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeNotOwnedIs400InvalidScope)
13. The token is an HS256 JWT signed with the server's JWT secret. It is valid for one hour (`accessTokenTTL`). Its claims are `cid` (the public client id), `scopes`, `sv` (the secret version, omitted when the stored hash is shorter than 16 characters), `sub` (the client row id), `iat` and `exp`. It has no `iss`, `aud` or `jti`. (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#Claims) (src: backend/internal/domain/auth/oauth.go#SecretVersion) (src: backend/internal/domain/auth/oauth.go#accessTokenTTL) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
14. The success answer is `200` with `access_token`, `token_type` "Bearer", `expires_in` 3600, and `scope` (the granted scopes, space-joined). The answer carries `Cache-Control: no-store` and `Pragma: no-cache`. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_NoStore)
15. Each token issue stamps `last_used_at` on the client, at most once a minute. The first issue always writes. A failed stamp is logged, and the token is still issued. (src: backend/queries/auth.sql:121) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_RecordsLastUsed)
16. On each request a client token is verified (signature and expiry, and the algorithm: verification accepts HS256 alone, so a token whose header names HS384, HS512, `none` or any other algorithm is refused even when its signature checks out under the key), then the client is looked up by `cid` again. A client that no longer exists yields no actor, so deleting a client stops its tokens inside the hour. A lookup that fails with an error answers 500 `internal_error` ("an internal error occurred") and is logged; the request is refused, not served as anonymous. (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (src: backend/internal/domain/auth/oauth.go#accessTokenMethod) (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (test: backend/internal/domain/auth/oauth_signing_method_test.go#TestVerifyAccessToken_OnlyTheIssuedMethod) (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
17. A token whose `sv` names a different secret version than the client's current one is refused. A token with no `sv` is accepted until it expires. (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion)
18. A token is accepted only while the service user is active and is a service account. A client row whose `user_id` names a person is refused. (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ClientPointingAtAPerson_PassesThrough) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_DisabledOrDeletedServiceUser_PassesThrough)
19. The actor is the service user: its id, its stored role, `Machine` true, `MFAPassed` true, the token's scopes, and the client row id. Its groups decide what the client can see when ticket scope enforcement is on. (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/server/handler_admin_credentials.go#Server.handleListOAuthClients) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ActorRoleIsTheUsersStoredRole)
20. A service user set to the `user` role is served. Its client acts as a requester, which is how a requester's integration works. The request-time role check then refuses the routes a requester may not reach. (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_UserRoleServiceUserIsServed)
21. A service user's role is `staff` when the client is created. An administrator may set `staff` or `user`. Setting `admin` is refused with `409 service_account`, and the refusal applies no other part of the request. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchRefusesEveryOtherField) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchAllowsStaffAndUserRoleButNeverAdmin)
22. A `PATCH /api/v1/admin/users/{id}` on a service user that carries `email`, `role` `admin` or `reset_mfa` true is refused whole, with `409 service_account` and the list of refused fields, before any write. A rename, a disable, a role of `staff` or `user`, and `reset_mfa` false are accepted. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchRefusesEveryOtherField)
23. A rename of a service user renames its client in the same statement. (src: backend/queries/users.sql:250) (test: backend/internal/server/service_account_clients_test.go#TestServiceAccount_RenameRenamesTheClient)
24. A service user cannot be deleted through its user route. `DELETE /api/v1/admin/users/{id}` answers `409 service_account` and says to delete the client instead. (src: backend/internal/server/handler_admin_users.go#Server.handleDeleteUser) (test: backend/internal/server/service_account_clients_test.go#TestServiceAccount_CannotBeDeletedExceptThroughItsClient)
25. A service user cannot take a password, a second-factor reset, or a passkey. The domain refuses a password and a second-factor reset with `ErrServiceAccount` (`Service.refuseServiceAccount`, called by `Service.AdminResetPassword` and `Service.ResetMFA`). The passkey ceremonies refuse it in the handler (`handler_passkeys.go#Server.accountFor`). The response layer answers all three `409 service_account`. (src: backend/internal/domain/user/service.go#Service.AdminResetPassword) (src: backend/internal/domain/user/service.go#Service.ResetMFA) (src: backend/internal/domain/user/service.go#Service.refuseServiceAccount) (src: backend/internal/server/handler_passkeys.go#Server.accountFor) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_OtherAdminRoutesRefuseIt) (test: backend/internal/server/service_account_guards_test.go#TestServiceAccount_PasskeyCeremoniesRefuseIt) (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole)
26. A service user cannot sign in. The schema makes a service account without a password, a TOTP secret, a SAML subject or an OIDC subject, and never an administrator. A single sign-on sign-in whose address belongs to a service account does not link to it: `linkRefusal` answers `ErrEmailTaken`, the same as for an address that is taken. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (src: backend/internal/domain/user/federation.go#linkRefusal) (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin) (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_CannotSignInWithAPassword)
27. An API key cannot be issued for a service user, and an administrator's key request naming one is refused with `400 service_account_cannot_own_key`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (test: backend/internal/server/handler_apikey_owner_test.go#TestAdminIssueKey_OnlyStaffAndTheAdministratorThemselvesCanOwnOne)
28. Disabling a service user stops its client. Its token issue is refused, and an existing token is refused on the next request. Enabling it again restores the client. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_DisablingTheUserStopsTheClient)
29. Rotating the secret replaces the stored hash at once, with no second valid secret. Tokens issued under the old secret are refused from then on. The audit entry `oauth_client_secret_rotated` is written in the same transaction with `credential_replaced` true and no secret or hash. (src: backend/internal/server/handler_admin_credentials.go#Server.handleRotateOAuthClientSecret) (src: backend/internal/database/authstore/authstore.go#Store.RotateOAuthClientSecretFromSession) (src: backend/internal/server/credentials_audit.go#oauthClientRotatedEntry) (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens) (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_AuditedWithoutSecrets)
30. Deleting a client removes the `oauth_clients` row and soft-deletes the service user (`deleted_at` set) in one statement. The user row stays, so tickets and replies it wrote keep an author name. The audit entry `oauth_client_deleted` is written in the same transaction. A delete of an unknown id is `404`. (src: backend/queries/auth.sql:135) (src: backend/internal/database/authstore/authstore.go#Store.DeleteOAuthClientAudited) (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_DeleteSoftDeletesTheUserAndKeepsWhatItWrote)
31. A deleted client's token stops working on the next request. (test: backend/internal/server/handler_revocation_test.go#TestDeletedOAuthClient_TokenStopsWorking)
32. The client list answers each client with its service user's groups, and the stored secret hash is not serialised. (src: backend/internal/server/handler_admin_credentials.go#Server.handleListOAuthClients) (src: backend/internal/domain/auth/oauth.go#OAuthClient) (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_ListShowsUserAndGroups)
33. Service users appear in the administrator's user list, marked as service accounts. The `service_account` query parameter narrows the list: `true` gives only service users, `false` only people, and absent gives everyone. In paged mode any other value is `400 bad_request`. Without `page` the request is answered as page 1 and the whole query is replaced, so the parameter is ignored, not refused. (src: backend/internal/server/handler_admin_users.go#Server.handleListUsers) (src: backend/internal/server/handler_admin_users.go#Server.handleListUsersPaged) (test: backend/internal/server/handler_admin_users_service_filter_test.go#TestAdminUsers_ServiceAccountFilter) (test: backend/internal/server/handler_admin_users_service_filter_test.go#TestAdminUsers_ServiceAccountFilterIsIgnoredUnpaged) (test: backend/internal/server/service_account_listing_test.go#TestServiceAccount_ListedForAdministratorsWithABadge)

## Edge cases

1. A client secret that is wrong, or empty, is `401 invalid_client`. (test: backend/internal/server/handler_oauth_token_refusals_test.go#TestOAuthToken_Refusals)
2. A `client_secret` in the body alongside a Basic header is refused with `400 invalid_request`. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_BasicAndFormBody)
3. A request whose `scope` names a scope the client does not hold is refused with `400 invalid_scope`. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_ScopeNotOwnedIs400InvalidScope)
4. A token whose secret version was replaced by a rotation is refused. (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens)
5. A token that carries no `sv` is accepted until it expires, which is at most one hour. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion)
6. A token for a client whose service user is disabled is refused on the next request, and a new token is refused at issue. (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_DisablingTheUserStopsTheClient) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance)
7. A token for a client whose service user is deleted or is not a service account is refused at issuance. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DeletedOrNotAServiceUserRefusedAtIssuance)
8. A token for a service user set to the `user` role is served, and its actor is a requester. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_UserRoleServiceUserIsServed)
9. A client whose `user_id` names a person gets no actor. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ClientPointingAtAPerson_PassesThrough)
10. A client may be created with a scope a staff member could hold, and a scope a staff member could not hold is refused with `invalid_scope`. (test: backend/internal/server/handler_oauth_client_scope_ceiling_test.go#TestAdminCreateOAuthClient_ScopesNeverExceedTheServiceUsersRole)
11. An administrator who asks to give a service user a password, an MFA reset or the admin role is refused with `409 service_account`. (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_OtherAdminRoutesRefuseIt) (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_AdminCannotGiveItAPasswordOrMFAOrAdminRole)
12. A password sign-in as a service user is refused. (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_CannotSignInWithAPassword) A session that names a service user does not load. (test: backend/internal/server/service_account_signin_test.go#TestServiceAccount_NoSessionForItLoads)
13. A form body of more than 64 KiB is refused with `413`. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413)
14. A client has no `last_used_at` until its first token issue. A client created before migration `000074` also reads as never used. (src: backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql:5) (test: backend/internal/database/migration_000074_oauth_clients_last_used_test.go#TestMigration074_OAuthClientsLastUsed)
15. A token issue within the same minute as the last stamp does not write the stamp again. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_RecordsLastUsed)

## Flows

Issuing a token, then using it.

```mermaid
sequenceDiagram
    participant C as Integration
    participant T as POST /api/v1/auth/oauth/token
    participant S as authstore
    participant M as BearerAuth
    participant H as Route handler
    C->>T: grant_type, client_id, client_secret (form or JSON, or Basic)
    T->>S: GetWithUser(client_id): client and service user
    S-->>T: not found, or the pair
    T->>T: constant-time compare of SHA-256 digests
    T->>T: service user active and a service account?
    T->>T: scope is a subset of the client's scopes
    T->>S: TouchOAuthClient (throttled to one write a minute, best effort)
    T-->>C: 200 access_token, expires_in 3600
    C->>M: Authorization Bearer, JWT
    M->>M: verify HS256 signature and expiry
    M->>S: GetWithUser(cid), on every request
    M->>M: sv equals the current secret version, or sv is absent
    M->>M: service user active and a service account
    M->>H: actor = service user, scopes from the token
```

Caption: the two halves of the client-credentials flow, in the order the code runs them. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/queries/auth.sql:121) (src: backend/queries/auth.sql:125)

The state of a client as its administrator sees it.

```mermaid
stateDiagram-v2
    [*] --> Active: create: client and service user in one statement
    Active --> Active: rotate secret (new sv; old tokens refused)
    Active --> Switched_off: service user disabled
    Switched_off --> Active: service user enabled
    Active --> Deleted: delete client (user soft-deleted)
    Switched_off --> Deleted: delete client
    Deleted --> [*]
```

Caption: the states of a client. Disabling the service user changes no client row, so the client returns when the user is enabled. Deleting removes the client row. (src: backend/queries/auth.sql:93) (src: backend/queries/auth.sql:135) (src: backend/internal/middleware/auth.go#BearerAuth) (spec: DESIGN.md, section "OAuth Clients and Service Users")

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| POST | `/api/v1/auth/oauth/token` | `oauthToken` | Anyone who holds a client id and secret. No session, no key. It is not on the rate limiter used for MCP connections. |
| GET | `/api/v1/admin/oauth-clients` | `listOAuthClients` | An administrator's session, or a key with `credentials:read`. |
| POST | `/api/v1/admin/oauth-clients` | `createOAuthClient` | An administrator's session with a fresh proof. Refused to every machine credential. |
| POST | `/api/v1/admin/oauth-clients/{id}/rotate-secret` | `rotateOAuthClientSecret` | An administrator's session with a fresh proof. Refused to every machine credential. |
| DELETE | `/api/v1/admin/oauth-clients/{id}` | `deleteOAuthClient` | An administrator's session. Refused to every machine credential. |
| PATCH | `/api/v1/admin/users/{id}` | `updateUser` | An administrator's session. Its restrictions on a service user are rule 22. |
| DELETE | `/api/v1/admin/users/{id}` | `deleteUser` | An administrator's session. A service user is refused (rule 24). |

The administrator routes are in `Server.adminRouter`. The token route is in `Server.authRouter`. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/routes.go#Server.authRouter) (src: docs/api/openapi.yaml#oauthToken) (src: docs/api/openapi.yaml#createOAuthClient) (src: docs/api/openapi.yaml#rotateOAuthClientSecret) (src: docs/api/openapi.yaml#deleteOAuthClient) (src: docs/api/openapi.yaml#listOAuthClients)

Token request fields: `grant_type` (required, `client_credentials`), `client_id`, `client_secret` (unless Basic is used), and `scope` (optional, space-separated). Errors: `400 unsupported_grant_type`, `400 invalid_request` (a form that could not be read, a duplicated field, two ways of sending credentials, or a body `client_id` that differs from the Basic one), `400 invalid_scope`, `401 invalid_client` (unknown client, wrong secret, or switched off), `413 request_too_large`, `415 unsupported_media_type`, `500 internal_error` (a lookup failure). (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials)

Create-client request fields: `name` and `scopes`. The 201 answer carries `id`, `client_id`, `client_secret` (once), `name` and `user_id`. Rotation answers `200` with `id`, `client_id` and `client_secret`. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient) (src: backend/internal/server/handler_admin_credentials.go#Server.handleRotateOAuthClientSecret)

### MCP tools

Not applicable: no MCP tool manages clients. A client's token reaches MCP as its service user, under the scopes in the token. See [[mcp-server]].

### UI

- `frontend/src/pages/admin/OAuthClientsPage.tsx`: the administrator's page at `/admin/oauth-clients` (route guard `requireAdmin`, in `frontend/src/router.tsx`). It creates, rotates and deletes clients and shows each client's groups.
- `frontend/src/pages/admin/UserDetailPage.tsx`: the administrator's view of a user. A service user is listed with a badge (test: backend/internal/server/service_account_listing_test.go#TestServiceAccount_ListedForAdministratorsWithABadge); the page's own controls for it are not checked in this note.

![Collapsed warning banner reading An OAuth client sees no tickets, with a Details link](../../assets/screenshots/38-server-notice-collapsed.png)

*Screen: server notice, collapsed, signed in as Alex Rivera (admin), extras seed. Shot 38-server-notice-collapsed.png, captured at 886631b18f9b.*

![Expanded warning banner explaining that the Reporting export OAuth client acts as a service user in no group, with a link to OAuth clients](../../assets/screenshots/39-server-notice-expanded.png)

*Screen: server notice, expanded, signed in as Alex Rivera (admin), extras seed. Shot 39-server-notice-expanded.png, captured at 886631b18f9b.*

## Configuration

- `JWT_SECRET`: the signing key for client tokens. When it is unset the server keeps a generated key in `instance_secrets`. The key is not described in this note; see [[authn-overview]].
- [[settings-keys#ticket_scope_enforced]]: when on, a client's ticket visibility follows the groups of its service user.
- [[env-vars#OAUTH_RATE_LIMIT_PER_MINUTE]]: applies to the connection token endpoint `/oauth/token`, not to the client-credentials endpoint. The client-credentials endpoint has no limiter (see Open questions).

## Events and audit

| Action | Entity | When | Written |
|---|---|---|---|
| `oauth_client_created` | `oauth_client` | A client is created | In the same transaction as the client and its service user. Fields: `client_name`, `scopes`, `service_user_id`. |
| `oauth_client_secret_rotated` | `oauth_client` | The secret is replaced | In the same transaction as the new hash. Adds `credential_replaced` true. No secret or hash. |
| `oauth_client_deleted` | `oauth_client` | A client is deleted | In the same transaction as the delete. The client's `client_name`, `scopes` and `service_user_id` are written in `before`; `after` is empty. |

(src: backend/internal/server/credentials_audit.go#oauthClientState) (src: backend/internal/server/credentials_audit.go#oauthClientCreatedEntry) (src: backend/internal/server/credentials_audit.go#oauthClientDeletedEntry) (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession) (src: backend/internal/database/authstore/authstore.go#Store.DeleteOAuthClientAudited) (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_AuditedWithoutSecrets)

A token issue writes no audit entry. The stamp on the client is the only trace of a use.

## Security notes

- The secret is 256 random bits and is compared as a SHA-256 digest in constant time. It is not a password, so no work factor applies. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials)
- The token endpoint has no failure limit. The design says a limit keyed on the address or the client id would let one caller stop every integration's refresh, and that a guess against a 256-bit secret is not the threat. (spec: DESIGN.md, section "OAuth token endpoint (C-09)") The MCP connection endpoint `/oauth/token` has its own limiter, which this endpoint does not use. (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken)
- Every client token is valid for an hour. Deleting the client, disabling its service user, or rotating its secret stops a token on the next request, not at expiry. (src: backend/internal/middleware/auth.go#BearerAuth)
- The token is signed with the server's JWT secret. Its `sv` claim reveals 16 characters of the stored hash, not the secret. (src: backend/internal/domain/auth/oauth.go#SecretVersion)
- A client cannot widen its scopes, cannot sign in, and cannot hold a key. At creation its scopes must sit inside the staff ceiling, and its service user can never be an administrator (rule 21). An administrator may set the service user to `user`, which narrows what the requests can reach. (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser)
- Creating and rotating a secret need a fresh proof. A key cannot do either, so a leaked key cannot make a credential that outlives it. A session that a recovery of the administrator's account ended while its request was in flight cannot make one either (rule 5). (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession)

## Tests that pin it

- backend/internal/server/service_account_clients_test.go: `TestOAuthClients_CreateMakesItsServiceUser`, `TestOAuthClients_ListShowsUserAndGroups`, `TestOAuthClients_DeleteSoftDeletesTheUserAndKeepsWhatItWrote`, `TestServiceAccount_RenameRenamesTheClient`, `TestServiceAccount_CannotBeDeletedExceptThroughItsClient`, `TestOAuthClients_DisablingTheUserStopsTheClient`.
- backend/internal/server/service_account_patch_test.go: `TestServiceAccount_PatchAllowsStaffAndUserRoleButNeverAdmin`, `TestServiceAccount_OtherAdminRoutesRefuseIt`.
- backend/internal/server/service_account_signin_test.go: `TestServiceAccount_CannotSignInWithAPassword`, `TestServiceAccount_NoSessionForItLoads`.
- backend/internal/server/handler_oauth_token_test.go: `TestOAuthToken_FormBody`, `TestOAuthToken_BasicAuth`, `TestOAuthToken_BasicAndFormBody`, `TestOAuthToken_JSONIgnoresABasicHeader`, `TestOAuthToken_FormOver64KiBIs413`, `TestOAuthToken_ScopeSubsetNarrowsToken`, `TestOAuthToken_ScopeNotOwnedIs400InvalidScope`, `TestOAuthToken_DisabledServiceUserRefusedAtIssuance`, `TestOAuthToken_DeletedOrNotAServiceUserRefusedAtIssuance`, `TestOAuthToken_RecordsLastUsed`, `TestOAuthToken_NoStore`.
- backend/internal/server/handler_oauth_token_refusals_test.go: `TestOAuthToken_Refusals`.
- backend/internal/server/handler_oauth_token_lookup_test.go: `TestOAuthToken_LookupFailureIsNotBadCredentials`.
- backend/internal/server/handler_oauth_rotate_test.go: `TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens`, `TestRotateOAuthClientSecret_AuditedWithoutSecrets`, `TestRotateOAuthClientSecret_RefusedRequestsChangeNothing`.
- backend/internal/server/handler_revocation_test.go: `TestDeletedOAuthClient_TokenStopsWorking`.
- backend/internal/server/factor_write_epoch_test.go: `TestEpoch_AnOAuthClientSecretMintedFromASessionEndedInFlightIsNotWritten`; backend/internal/database/authstore/oauth_client_epoch_test.go: `TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor`.
- backend/internal/server/handler_oauth_client_scope_ceiling_test.go: `TestAdminCreateOAuthClient_ScopesNeverExceedTheServiceUsersRole`.
- backend/internal/server/handler_credential_metadata_test.go: `TestCreateOAuthClient_NameRules`.
- backend/internal/middleware/auth_test.go: `TestBearerAuth_ValidJWT_SetsActor`, `TestBearerAuth_SecretVersion`, `TestBearerAuth_DisabledOrDeletedServiceUser_PassesThrough`, `TestBearerAuth_ClientPointingAtAPerson_PassesThrough`, `TestBearerAuth_UserRoleServiceUserIsServed`.
- backend/internal/database/service_account_migration_test.go: `TestUsersServiceAccountInert_RefusesAWayInOrAdmin`.

## Rebuild checklist

- [x] C1 Tables `oauth_clients` and `users` (the service user) listed and linked.
- [x] C2 Every client route listed with method, path, operationId and who may call.
- [x] C3 MCP twins: not applicable (see MCP Tools).
- [x] C4 Settings and environment variables linked; the rate-limit variable is linked and marked as not applying to this endpoint.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Audit actions listed, with the transaction each is written in.
- [x] C7 UI pages named by path.
- [x] C8 Pinning tests named.
- [x] C9 Related ADRs: [[adr-0008-secrets-stored-as-hashes]] (the secret hash), [[adr-0009-credentials-follow-owner]] (a client's token ends with its service user's authority, rule 28), [[adr-0010-fresh-proof-for-credentials]] (creating and rotating a secret need a fresh proof, rule 5).
- [x] C10 Open questions flagged.
- [x] C11 Facts stated in this note.
- [ ] Feature-specific: rebuild the client and its service user in one statement, the client-credentials grant with the constant-time digest compare and the one-hour HS256 token with `sv`, the per-request lookup in `BearerAuth`, the service-account restrictions (409 on admin, email, MFA reset and delete), and the audit entries in their transactions. Pass: the tests in the list above.

## Open questions

The stamp is written at most once a minute per client, and a second issue inside that minute leaves it alone (`TouchOAuthClient`, rule 15). This is what DESIGN.md says for the stamp (spec: DESIGN.md, section "OAuth token endpoint (C-09)"). The client-credentials endpoint has no failure limit, which is the design's choice (see Security notes).

> [!question] The address of a service user is written as `oauth-<client row id>@service-account.invalid`, using `oauth_clients.id`, a UUID (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:27). DESIGN.md writes the address as `oauth-<client id>@service-account.invalid` in its Mail row for the OAuth client, and as `oauth-<id>@service-account.invalid` elsewhere. The note follows the code.
