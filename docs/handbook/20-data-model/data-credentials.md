---
title: "Data: credentials"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000021_search_indexes.up.sql
  - backend/internal/database/migrations/000041_oauth_client_service_users.up.sql
  - backend/internal/database/migrations/000050_api_keys_created_by.up.sql
  - backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql
  - backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql
  - backend/queries/auth.sql
  - backend/queries/users.sql
  - backend/internal/database/authstore/**
  - backend/internal/database/userstore/**
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/auth/oauth.go
  - backend/internal/middleware/auth.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/handler_me_apikeys.go
  - backend/internal/server/handler_oauth_token.go
  - backend/internal/server/credentials_audit.go
design_sections:
  - "API hardening (1.3.0): request policy and credential lifecycle"
  - "A credential's life follows its owner's (C-03, F5)"
  - "Fresh proof for actions that make credentials (C-02)"
  - "OAuth Clients and Service Users"
  - "OAuth token endpoint (C-09)"
  - "Credential Scopes"
migrations: ["000001", "000021", "000041", "000050", "000072", "000074"]
openapi_tags: ["Admin: Credentials"]
aliases: [credential tables, api_keys, oauth_clients]
---
# Data: credentials

The two tables that hold machine credentials an administrator or a person issues: `api_keys`,
a bearer key that acts as one account, and `oauth_clients`, a client-credentials identity that
acts as its own service user. Both store the secret as a SHA-256 hash only. The features that
own them are [[api-keys]] and [[oauth-clients-and-service-users]]. The MCP connection tables
(a different credential, issued to an AI assistant after a person approves it) are in
[[data-mcp-connections]].

```mermaid
erDiagram
    users ||--o{ api_keys : "user_id CASCADE"
    users |o--o{ api_keys : "created_by SET NULL"
    users ||--o| oauth_clients : "user_id UNIQUE, RESTRICT"
```

Caption: the two credential tables and the `users` rows they point at. A key is owned by one
account; a client is bound to one service user, one-to-one. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:42) (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:15)

## api_keys

One row is one API key. The raw key is shown once, when it is created, and never stored. The
owner is `user_id`. `created_by` is the account that issued the key; it differs from the owner
when an administrator made the key on someone's behalf, and it is NULL when the issuer is not
known (every key made before migration `000050`, or one whose issuer was later deleted).

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Key id. The audit entries and the revoke route name a key by this id. |
| `name` | `text` | no | none | none (validated by the application) | 000001 | The label the owner or administrator gave the key. |
| `hashed_token` | `text` | no | none | UNIQUE | 000001 | SHA-256 hex of the whole raw key, prefix included. The only lookup key. |
| `user_id` | `uuid` | no | none | FK `users(id)` ON DELETE CASCADE | 000001 | The owner. The key acts as this account at its role. |
| `scopes` | `text[]` | no | `'{}'` | none | 000001 | Scope strings the key carries. An empty list authenticates nothing. |
| `last_used_at` | `timestamptz` | yes | none | none | 000001 | Last authenticated use, written at most once every five minutes per key. |
| `expires_at` | `timestamptz` | yes | none | none | 000001 | NULL means the key never expires. The application requires an expiry while the lifetime cap is set. |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 | Creation time, from the transaction's start. |
| `created_by` | `uuid` | yes | none | FK `users(id)` ON DELETE SET NULL | 000050 | The issuer. NULL when unknown or when the issuer was deleted. |

- **Primary key**: `id` (`api_keys_pkey`).
- **Indexes**: `api_keys_hashed_token_key`, the UNIQUE constraint on `hashed_token`, and its
  index. Migration `000021` dropped a second index on the same column,
  `api_keys_hashed_token_idx`, which duplicated it (src: backend/internal/database/migrations/000021_search_indexes.up.sql:41). There is no index on `user_id`, so the
  per-account count (the cap) and the per-account list read the table filtered by owner.
- **Foreign keys**: `user_id` -> `users(id)` ON DELETE CASCADE (migration 000001); `created_by` ->
  `users(id)` ON DELETE SET NULL (migration 000050). The application never hard-deletes a user,
  so the CASCADE is a backstop.
- **CHECK constraints**: none on this table. The schema does not limit the scope strings, the
  length or format of `hashed_token`, the presence of an expiry, or the number of keys per
  account. Those rules are in the statements (see below).
- **Triggers**: None.
- **Data-repair migrations**: `000072` (1.3.0 hardening, C-03). It deletes every key whose owner is
  soft-deleted, disabled, or has the `user` role (requesters never hold keys). It writes one
  `api_keys_revoked` audit entry per affected account, with no actor, the number of keys lost and
  `key_revocation_reason: upgrade` (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:20). Keys that hold a scope staff no longer
  offer (`users:read`) are not touched. Its down migration is `SELECT 1`: a deleted key cannot
  come back, because only its hash was ever stored.
- **Queries**: `backend/queries/auth.sql` (`CreateAPIKey`, `GetAPIKeyByHash`, `UpdateAPIKeyLastUsed`,
  `DeleteAPIKey`, `DeleteAPIKeyForUser`, `DeleteAllAPIKeysForUser`, `ListAPIKeysByUser`,
  `ListAPIKeysWithOwner`, `CountAPIKeysByUser`) and `backend/queries/users.sql`
  (`DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`,
  `RevokeAPIKeysOutsideScopes`). The store is `authstore` (`Store.CreateAPIKey`,
  `Store.CreateAPIKeyFromSession`, `Store.GetByHash`, `Store.UpdateLastUsed`, `Store.Delete`,
  `Store.DeleteForUser`). The lifecycle deletes run through `userstore`, which also handles the
  administrator's password reset with "revoke API keys" (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword).
  `Store.DeleteAllForUser` in `authstore` has no caller outside its package at this commit; the
  reset path calls `DeleteAllAPIKeysForUser` directly.
- **Used by**: [[api-keys]], [[data-identity-and-sessions]] (the owner row in `users`),
  [[data-audit]] (`audit_log.credential_id` names a key), [[data-notifications]]
  (`webhook_configs.api_key_id` names a key without a foreign key, so a deleted key pauses its webhook).

### api_keys: lifecycle

- **Creation.** Both the self-service route (`handleCreateMyAPIKey`) and the administrator's route
  (`handleCreateAPIKey`) end in `issueAPIKey`. It makes 32 random bytes, writes them as 64
  lowercase hex characters, and prefixes `GHD_`. The stored hash is `HashToken` of the whole
  string with the prefix (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/domain/auth/apikey.go#GenerateToken). The 201 answer carries the raw key once.
- **The insert is one statement.** `CreateAPIKey` writes the row only when the owner row, read
  `FOR SHARE`, is not disabled, not deleted, not a service account, has a role other than `user`,
  and still has the role the scopes were checked against. It also refuses when the account already
  holds 25 keys (`MaxKeysPerAccount`), expired keys included. When a session made the key, the
  creator's security epoch must still be current (src: backend/queries/auth.sql:1).
  The store runs the statement again if Postgres kills it to break a lock cycle (`createAPIKey` in
  `authstore`, through `dbretry`). A killed statement wrote nothing. On a transaction bound to the
  caller, the kill aborts that transaction, so the retry fails with it (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)
  (test: backend/internal/database/authstore/create_key_deadlock_test.go#TestCreateAPIKeyFromSession_SurvivesADeadlock).
- **Expiry.** An expiry is required while `api_key_max_lifetime_years` is set; the default is 2
  years, the range is 1 to 5 years, and -1 means "never" (`ValidAPIKeyMaxLifetime` in src: backend/internal/domain/admin/settings.go#ValidAPIKeyMaxLifetime; 0 is refused). The check runs when the key is made and
  never when it is used, so lowering the cap does not break an existing key
  (src: backend/internal/domain/admin/settings.go#APIKeyMaxLifetimeDefault). A key whose `expires_at` is at or before now is dead:
  `APIKey.Expired` uses "not before", so the stored instant is already too late
  (src: backend/internal/domain/auth/apikey.go#APIKey.Expired).
- **Expired keys stay.** No job deletes an expired key. It keeps its row and keeps counting toward
  the 25-key cap until its owner, an administrator, or a lifecycle change deletes it. The only
  statements that delete from `api_keys` are the ones listed under Deletion paths.
- **Use.** `APIKeyAuth` writes `last_used_at` at most once per five minutes per key
  (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#apiKeyUsedGranularity).
- **Deletion paths.**
  1. The owner revokes one of their own keys: `DeleteAPIKeyForUser`. Someone else's key matches nothing, so the answer is the same as for an unknown id.
  2. A session revokes any key by id: `DeleteAPIKey` (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey). Audit `api_key_revoked`. The same route also serves a machine credential, which may revoke only itself: any other id is answered as not found (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey).
  3. The owner is disabled or soft-deleted: `DisableUserUnlessLastAdmin` and `SoftDeleteUserUnlessLastAdmin` delete every key of the account in the same statement as the change (src: backend/queries/users.sql:287).
  4. The owner's role changes: `SetUserRoleUnlessLastAdmin` deletes every key whose scopes are not all in the new role's ceiling, and every key when the new role is `user`. `RevokeAPIKeysOutsideScopes` is the second step of that pair (src: backend/queries/users.sql:428).
  5. An administrator resets the password and ticks "revoke API keys": `AdminSetPassword` with `revokeKeys` deletes every key of the account in the same transaction (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword).
  6. Migration `000072`, once, as described above.
- **Audit.** `api_key_issued` and `api_key_revoked` name the entity `api_key`; the lifecycle
  deletes write `api_keys_revoked` on the user, with `keys_revoked` (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite). (src: backend/internal/server/handler_admin_credentials.go#Server.auditAPIKey)

### api_keys: enforced by the application, not the schema

- The `GHD_` prefix and the 64-hex-character body (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey).
- Names: `validateCredentialName` (src: backend/internal/server/handler_admin_credentials.go#validateCredentialName). The name is trimmed; it must not be empty, must be at most 100 characters (`maxCredentialNameRunes`, counted in runes, not bytes), and must hold no control, format (Cf) or line- and paragraph-separator characters (`unprintableInName`). The same check serves API keys and OAuth clients.
- Scopes must sit inside the owner's role ceiling when the key is made (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes).
- A requester never owns a key: the handler refuses it and `CreateAPIKey` refuses it again
  (src: backend/internal/domain/auth/apikey.go#ErrRequesterCannotOwnKey).
- A key authenticates only while its owner is active and the owner's role holds at least one scope.
  A key whose owner is disabled or deleted attaches no actor (src: backend/internal/middleware/auth.go#APIKeyAuth).

### api_keys: security notes

- Only the SHA-256 hex digest is stored. `auth.APIKey.HashedToken` carries `json:"-"`, so no
  response serialises it (src: backend/internal/domain/auth/apikey.go#APIKey).
- The raw key is 256 bits of randomness. A plain SHA-256 is enough for a lookup key, and the
  lookup is an equality match on `hashed_token`.
- A key is accepted only in the form `Authorization: ApiKey <key>`. The middleware hashes the
  presented value before any lookup (src: backend/internal/middleware/auth.go#APIKeyAuth).
- A key cannot create another key. Key creation refuses machine credentials
  (`DenyMachineCredentials`), and the test named below pins it.
- The `GHD_` prefix is upper case, unlike the lower-case `ghd_` prefixes of MCP connection
  tokens. Secret scanners that match on `ghd_` will not match a key.

## oauth_clients

One row is one OAuth client-credentials client: an identity an integration uses to obtain a
one-hour bearer token. The client acts as `user_id`, its own service user, so its requests get
that user's role, groups and audit identity. The client id is public. The secret is random,
shown once, and kept only as a SHA-256 hash.

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Client row id, named in the audit entries and the admin routes. |
| `client_id` | `text` | no | none | UNIQUE | 000001 | The public client id: 16 lowercase hex characters (the first 16 of a random hex string). No format CHECK. |
| `hashed_secret` | `text` | no | none | none | 000001 | SHA-256 hex of the client secret (64 hex characters, no prefix). Replaced in place by a rotation. |
| `name` | `text` | no | none | none | 000001 | The client's name. Renamed with its service user (`UpdateUserProfile` writes both in one statement). |
| `scopes` | `text[]` | no | `'{}'` | none | 000001 | Scopes the client may ask tokens for. Checked against the staff role's ceiling at creation. |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 | Creation time. |
| `user_id` | `uuid` | no | none | UNIQUE; FK `users(id)` ON DELETE RESTRICT | 000041 | The service user the client acts as. One user per client, never shared. |
| `last_used_at` | `timestamptz` | yes | none | none | 000074 | Last token issue. NULL for a client that has never been used. |

- **Primary key**: `id` (`oauth_clients_pkey`).
- **Indexes**: `oauth_clients_client_id_key` (UNIQUE on `client_id`) and `oauth_clients_user_id_key`
  (UNIQUE on `user_id`). Both are the constraints that migrations `000001` and `000041` created.
- **Foreign keys**: `user_id` -> `users(id)` ON DELETE RESTRICT (migration 000041). A user with a client cannot be hard-deleted; the client row goes first, then the user is soft-deleted (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:43).
- **CHECK constraints**: none on this table. The rule that makes the service user inert lives on
  `users`: `users_service_account_inert` says a service account is never `admin` and holds no
  password, TOTP secret, SAML subject or OIDC subject (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10).
- **Triggers**: None.
- **Data-repair migrations**: `000041` created one service user per existing client, named after
  the client, with the `staff` role, no groups and the address `oauth-<oauth_clients.id>@service-account.invalid`. The address uses the row's UUID (`oauth_clients.id`), not the public `client_id` (src: backend/queries/auth.sql:105) (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:27).
  The address is reserved (RFC 2606) and cannot receive mail. The migration is written to run again
  safely. Its down migration clears the status-history pointers to service users, turns tickets
  that a service user reported into guest tickets, and then deletes the service users. It is lossy
  (src: backend/internal/database/migrations/000041_oauth_client_service_users.down.sql:6).
- **Queries**: `backend/queries/auth.sql` (`CreateOAuthClient`, `TouchOAuthClient`,
  `GetOAuthClientWithUser`, `DeleteOAuthClient`, `ListOAuthClients`, `GetOAuthClientNameByUser`,
  `GetOAuthClientForUpdate`, `SetOAuthClientSecret`, `ListOAuthClientGroups`,
  `ListOAuthClientsWithoutGroups`), and `backend/queries/users.sql` (`UpdateUserProfile`, which
  renames the client). The store is `authstore` (`Store.CreateOAuthClientAudited`,
  `Store.TouchOAuthClient`, `Store.GetWithUser`, `Store.DeleteOAuthClientAudited`,
  `Store.RotateOAuthClientSecretAudited`, `Store.CreateOAuthClientFromSession`,
  `Store.RotateOAuthClientSecretFromSession`, `Store.ListOAuthClients`). The epoch check that the session
  variants make is the `LockUserForCredentialWrite` query in `backend/queries/users.sql`, read through
  `database.LockForCredentialWrite`.
- **Used by**: [[oauth-clients-and-service-users]], [[data-identity-and-sessions]] (the service user
  row in `users`), [[data-audit]].

### oauth_clients: lifecycle

- **Creation.** `handleCreateOAuthClient` makes the secret and the client id, then
  `CreateOAuthClientFromSession` writes the service user and the client in one statement, with audit
  `oauth_client_created` (src: backend/queries/auth.sql:93) (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession).
  Before that write, the administrator's account row is locked `FOR SHARE` and its security epoch must
  equal the epoch of the session the request came with. If a recovery of the account moved the epoch,
  the write is refused with `user.ErrSessionStale` (401 `session_ended`), and nothing is written
  (src: backend/internal/database/authstore/authstore.go#asker.stillCurrent) (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor).
  The secret is returned once. `CreateOAuthClientAudited`, which skips that check, has no caller outside the store's interface and the tests; the routes use the `FromSession` variant.
- **Rotation.** `handleRotateOAuthClientSecret` replaces `hashed_secret` in place. The client id and
  the service user do not change. Audit `oauth_client_secret_rotated` (src: backend/internal/server/handler_admin_credentials.go#Server.handleRotateOAuthClientSecret).
  It calls `RotateOAuthClientSecretFromSession`, which runs the same epoch check as the creation
  before the client row is read, so a stale session gets 401 `session_ended` whether or not the client exists
  (src: backend/internal/database/authstore/authstore.go#Store.RotateOAuthClientSecretFromSession).
- **Token issue.** `handleOAuthToken` hashes the presented secret before the lookup, so an unknown
  client and a wrong secret cost the same and get the same answer. It compares the two hashes in
  constant time. Only after that does it check that the service user is active and is a service
  account. It then issues a JWT valid for one hour and calls `TouchOAuthClient`
  (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials).
- **Last-used stamp.** `TouchOAuthClient` writes `last_used_at` with `clock_timestamp()`, at most once a minute
  per client; the first use always writes (src: backend/queries/auth.sql:112).
- **Deletion.** `DeleteOAuthClient` deletes the client row and soft-deletes the service user
  (`deleted_at = now()`) in one statement. The user is kept so that the tickets and replies it
  wrote keep an author name. Audit `oauth_client_deleted`. Every token the client holds stops
  working, because `GetOAuthClientWithUser` matches no row (src: backend/queries/auth.sql:125) once the client row is gone (src: backend/queries/auth.sql:135).
- **Disable.** Disabling the service user from the Users page stops the client: the token endpoint
  refuses to issue, and `BearerAuth` treats the request as unauthenticated.
- **Expiry.** A secret never expires, and no job deletes a client. There is no cleanup for this table.

### oauth_clients: enforced by the application, not the schema

- The secret format (64 hex characters from `GenerateToken`) and the client id format.
- The client's scopes must sit inside the staff role's ceiling at creation. The check does not
  repeat when the user's role later changes; the request-time role check still refuses what the
  role cannot use (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes).
- A service user must be a service account. `BearerAuth` refuses a client whose `user_id` names a
  person, even though no constraint stops that (src: backend/internal/middleware/auth.go#BearerAuth).

### oauth_clients: security notes

- `auth.OAuthClient.HashedSecret` carries `json:"-"`; the list route serialises the struct
  directly, so the tag matters (src: backend/internal/domain/auth/oauth.go#OAuthClient).
- The secret is 256 bits of randomness, so a plain SHA-256 is adequate. It is not a password, and
  no work factor applies.
- Each access token is a JWT signed with the server's JWT secret (HS256). It carries `cid`, the
  granted `scopes`, and `sv`, the first 16 hex characters of `hashed_secret`. `sv` is how a rotation
  revokes the tokens issued before it. The design accepts that a token holder can read those 16
  characters, which is 64 bits of a hash of a 256-bit secret (src: backend/internal/domain/auth/oauth.go#SecretVersion).
- Rotation takes effect at once. There is no period when two secrets are valid.

## Rules

Invariants the schema enforces, numbered and cited. Rules that live in statements or in Go are in
the sections above.

1. Every API key has exactly one owner, and the key is removed when the owner row is hard-deleted. (src: backend/internal/database/migrations/000001_init.up.sql:266)
2. A key's hash is unique, so one hash identifies at most one key. (src: backend/internal/database/migrations/000001_init.up.sql:265)
3. The issuer of a key is optional and is cleared, not cascaded, when the issuer is deleted. (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:15)
4. `api_keys.scopes` is never NULL; the default is the empty array, which authenticates nothing. (src: backend/internal/database/migrations/000001_init.up.sql:267)
5. An OAuth client has exactly one service user, never shared, and that user cannot be hard-deleted while the client exists. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:42) (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:43)
6. A service account is never an administrator and holds no password, TOTP secret, SAML subject or OIDC subject. This is a CHECK on `users`, and it is the backstop for the handlers. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin)
7. `oauth_clients.client_id` is unique. Nothing in the schema checks its shape. (src: backend/internal/database/migrations/000001_init.up.sql:281)
8. `last_used_at` on `oauth_clients` has no default, so a client that predates migration `000074` reads as never used. (src: backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql:5)

## Edge cases

1. A 26th key for an account is refused. (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25) The count includes expired keys (src: backend/queries/auth.sql:55).
   > [!question] No test pins this. The test named above creates no expired key, so the counting of expired keys is pinned only by the SQL.
2. A key created while its owner's account is being disabled or deleted is deleted again by that change. (test: backend/internal/database/authstore/create_key_test.go#TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey)
3. An expired key attaches no actor and the request is treated as unauthenticated. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough)
4. A key whose owner is disabled attaches no actor. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor)
5. A key owned by a requester authenticates nobody. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody)
6. A key cannot mint a key. (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_KeysCannotMintKeys)
7. The token endpoint refuses a client whose service user is disabled or deleted, at issue, after the secret is checked. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance)
8. A rotated secret revokes the tokens issued before the rotation. (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens)
9. A token that carries no `sv` claim is accepted until it expires. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (src: backend/internal/middleware/auth.go#BearerAuth)
   > [!question] Confirm that accepting a claim-less token for up to one hour is still the owner's decision (DESIGN.md, "OAuth Clients and Service Users", the rotation row, says so).
10. A token for a client whose row was deleted is refused. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_DeletedClient_PassesThrough)
11. A token for a client whose `user_id` names a person is refused. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ClientPointingAtAPerson_PassesThrough)
12. An OAuth client created or rotated from a session whose account has since had a recovery writes nothing and answers 401 `session_ended`. A write from the account's current epoch lands. (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor)

## Tests that pin it

- backend/internal/database/authstore/create_key_test.go: `TestCreateAPIKey_CapAt25`, `TestCreateAPIKey_RefusesAnOwnerWhoCannotHoldOne`, `TestCreateAPIKey_WaitsForConcurrentLifecycleChange`, `TestCreateAPIKey_RefusesAServiceAccount`.
- backend/internal/database/authstore/create_key_deadlock_test.go: `TestCreateAPIKeyFromSession_SurvivesADeadlock` (skipped unless the database role is a superuser).
- backend/internal/database/authstore/oauth_client_epoch_test.go: `TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor`.
- backend/internal/database/migration_000072_api_keys_owner_cleanup_test.go: `TestMigration072_KeyCleanup`, `TestMigration072_RunnerUpDownUp`.
- backend/internal/database/migration_000074_oauth_clients_last_used_test.go: `TestMigration074_OAuthClientsLastUsed`.
- backend/internal/database/service_account_migration_test.go: `TestUsersServiceAccountInert_RefusesAWayInOrAdmin`.
- backend/internal/server/handler_me_apikeys_test.go: `TestMeAPIKeys_Expiry`, `TestMeAPIKeys_Revoke`, `TestMeAPIKeys_DisablingTheOwnerStopsTheKey`, `TestMeAPIKeys_IssuingAndRevokingIsAudited`.
- backend/internal/server/handler_oauth_token_refusals_test.go, handler_oauth_token_test.go, handler_oauth_rotate_test.go, service_account_clients_test.go (`TestOAuthClients_DeleteSoftDeletesTheUserAndKeepsWhatItWrote`, `TestOAuthClients_DisablingTheUserStopsTheClient`).
- backend/internal/middleware/auth_test.go: `TestAPIKeyAuth_*`, `TestBearerAuth_*`.

## Rebuild checklist

- [x] Every table in the group is an H2: `api_keys`, `oauth_clients`.
- [x] Every column: type, null, default, constraint and introducing migration.
- [x] Every index, foreign key with ON DELETE, and CHECK listed; no triggers exist.
- [x] Data-repair migrations `000041` and `000072` explained, with their down behaviour.
- [x] Query files and store packages named.
- [x] Chapters that use each table linked.
- [x] Diagram matches the foreign keys.

## Open questions

> [!question] `api_keys` has no index on `user_id`, but the 25-key cap and every per-account list filter on it. At 25 keys per account the cost is small. Is the absence deliberate?

> [!question] `authstore.Store.DeleteAllForUser` has no caller outside its package at this commit. Remove it, or is a route planned?

> [!question] DESIGN.md, the "OAuth Clients and Service Users" table, says "each issuance records `last_used_at`". The code writes it at most once a minute (`TouchOAuthClient`, `clock_timestamp()`), and the first use always writes. The note follows the code. Is the throttle intended?
