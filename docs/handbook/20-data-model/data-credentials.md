---
title: "Data: credentials"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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
  - backend/internal/database/userstore/userstore.go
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

One row is one API key. The raw key is shown once, when it is created, and the database never
stores it. The owner is `user_id`. `created_by` is the account that issued the key; it differs
from the owner when an administrator made the key on someone's behalf. It is NULL when the
issuer is not known: every key made before migration `000050` (the owner made all of them), or
one whose issuer was later deleted (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:9).

| Column | Type | Null | Default | Constraints | Since migration | Meaning |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 | Key id. The audit entries and the revoke route name a key by this id. |
| `name` | `text` | no | none | none (validated by the application) | 000001 | The label the owner or administrator gave the key. |
| `hashed_token` | `text` | no | none | UNIQUE | 000001 | SHA-256 hex of the whole raw key, prefix included. The only lookup key. |
| `user_id` | `uuid` | no | none | FK `users(id)` ON DELETE CASCADE | 000001 | The owner. The key acts as this account at its role. |
| `scopes` | `text[]` | no | `'{}'` | none | 000001 | Scope strings the key carries. An empty list authenticates nothing. |
| `last_used_at` | `timestamptz` | yes | none | none | 000001 | Last authenticated use, written at most once every five minutes per key. |
| `expires_at` | `timestamptz` | yes | none | none | 000001 | NULL means the key never expires. The application requires an expiry while the lifetime cap is set. |
| `created_at` | `timestamptz` | no | `now()` | none | 000001 | Creation time. The application sets it from the clock when it issues the key; the default is `now()`, the transaction's start. |
| `created_by` | `uuid` | yes | none | FK `users(id)` ON DELETE SET NULL | 000050 | The issuer. NULL when unknown or when the issuer was deleted. |

- **Primary key**: `id` (`api_keys_pkey`).
- **Indexes**: `api_keys_pkey` (on `id`) and `api_keys_hashed_token_key`, the UNIQUE constraint on
  `hashed_token` and the index that backs it. Migration `000001` also created a separate index,
  `api_keys_hashed_token_idx`, on the same column (src: backend/internal/database/migrations/000001_init.up.sql:273).
  Migration `000021` dropped it because it duplicated the constraint's index (src: backend/internal/database/migrations/000021_search_indexes.up.sql:41).
  There is no index on `user_id`. The per-account count (the cap) and the per-account list read the
  table filtered by owner (src: backend/queries/auth.sql:59) (src: backend/queries/auth.sql:81).
- **Foreign keys**: `user_id` -> `users(id)` ON DELETE CASCADE (`api_keys_user_id_fkey`; migration 000001,
  src: backend/internal/database/migrations/000001_init.up.sql:266); `created_by` -> `users(id)`
  ON DELETE SET NULL (`api_keys_created_by_fkey`; migration 000050, src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:15).
  The application never hard-deletes a user, so the CASCADE is a backstop.
- **CHECK constraints**: none on this table. The schema does not limit the scope strings, the
  length or format of `hashed_token`, the presence of an expiry, or the number of keys per
  account. Those rules are in the statements and the handlers (see below).
- **Triggers**: None.
- **Data-repair migrations**: `000072` (1.3.0 hardening, C-03). It deletes every key whose owner is
  soft-deleted, disabled, or has the `user` role (requesters never hold keys) (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:23).
  It writes one `api_keys_revoked` audit entry per affected account, with no actor, the number of keys lost and
  `key_revocation_reason: upgrade` (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:26).
  Keys that hold a scope staff no longer offer (`users:read`) are not touched by this statement,
  because the statement tests only the owner's state (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:7).
  Its down migration is `SELECT 1`: a deleted key cannot come back, because only its hash was ever
  stored (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.down.sql:5).
- **Queries**: `backend/queries/auth.sql` (`CreateAPIKey`, `GetAPIKeyByHash`, `UpdateAPIKeyLastUsed`,
  `DeleteAPIKey`, `DeleteAPIKeyForUser`, `DeleteAllAPIKeysForUser`, `ListAPIKeysByUser`,
  `ListAPIKeysWithOwner`, `CountAPIKeysByUser`) and `backend/queries/users.sql`
  (`DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`,
  `RevokeAPIKeysOutsideScopes`). The store is `authstore` (`Store.CreateAPIKey`,
  `Store.CreateAPIKeyFromSession`, `Store.GetByHash`, `Store.UpdateLastUsed`, `Store.Delete`,
  `Store.DeleteForUser`). The lifecycle deletes run through `userstore`, which also handles the
  administrator's password reset with "revoke API keys" (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword).
  `Store.DeleteAllForUser` in `authstore` has no caller at this commit (src: backend/internal/database/authstore/authstore.go#Store.DeleteAllForUser).
- **Used by**: [[api-keys]], [[data-identity-and-sessions]] (the owner row in `users`),
  [[data-audit]] (`audit_log.credential_id` names a key), [[data-notifications]]
  (`webhook_configs.api_key_id` names a key without a foreign key, so a deleted key pauses its webhook).

### api_keys: lifecycle

- **Creation.** Two routes make a key. The self-service route (`handleCreateMyAPIKey`) makes a key
  for the signed-in person. The administrator's route (`handleCreateAPIKey`) makes a key for the
  caller or for a named account. Both end in `issueAPIKey`
  (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey) (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey).
  `issueAPIKey` takes 32 random bytes, writes them as 64 lowercase hex characters, and prefixes
  `GHD_`. The stored hash is `HashToken` of the whole string with the prefix. The 201 answer carries
  the raw key once (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey)
  (src: backend/internal/domain/auth/apikey.go#GenerateToken).
- **Who may make one.** The self-service route answers `403 api_keys_not_allowed` unless the role is
  an administrator, or staff while the setting `staff_can_create_api_keys` is on (src: backend/internal/server/handler_me_apikeys.go#Server.mayCreateAPIKeys).
  A requester never makes one. The self-service route refuses a `user_id` in the body with `400 bad_request`.
- **The administrator's route** takes an optional `user_id`. Without it the key is the caller's. With
  one that is not the caller's, the target is judged in this order, and the first failure is the answer:
  not found (`404 not_found` if the account is deleted), `400 service_account_cannot_own_key`,
  `400 requester_cannot_own_key`, `400 cannot_issue_for_administrator` (a key may not be issued for another
  administrator), and `400 user_disabled`
  (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey).
  The route is behind `DenyMachineCredentials` and `RequireRecentAuth` (src: backend/internal/server/routes.go#Server.adminRouter).
- **Scopes.** `checkKeyScopes` runs for both routes. It drops repeats and keeps the order given.
  An empty list answers `400 scopes_required`. A scope the server does not know, or one the owner's
  role does not hold, answers `400 invalid_scope`. The check is against the owner's role, not the
  caller's (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes).
- **Name.** `validateCredentialName` trims the name. It must be 1 to 100 characters, counted in
  runes (`maxCredentialNameRunes`), and must hold no control, format (Cf), line-separator or
  paragraph-separator character. A refusal answers `400 invalid_name`. The same check serves API keys
  and OAuth clients (src: backend/internal/server/handler_admin_credentials.go#validateCredentialName).
- **Expiry.** `checkKeyExpiry` runs for both routes. While `api_key_max_lifetime_years` is set, an
  expiry is required and answers `400 expires_at_required` when it is missing. An expiry that does
  not parse as RFC 3339, or is not after now, answers `400 invalid_expires_at`. One further out than the
  cap answers `400 expires_at_too_far`. The default cap is 2 years (`APIKeyMaxLifetimeDefault`), the
  stops are 1 to 5 years, and `-1` means no limit. `0` is refused (`ValidAPIKeyMaxLifetime`)
  (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry)
  (src: backend/internal/domain/admin/settings.go#APIKeyMaxLifetimeDefault)
  (src: backend/internal/domain/admin/settings.go#ValidAPIKeyMaxLifetime).
  The check runs when the key is made and never when it is used, so lowering the cap does not break an existing key
  (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_Expiry).
  The cap is read with the erroring reader `ReadAPIKeyMaxLifetimeYears`: a missing row, an unparsable value or one out of range reads as the default of 2 years, but a read that fails answers `500 internal_error` and makes no key, because the default can be longer than the limit an administrator set
  (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears) (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyLifetime_AnUnreadableLimitIs500AndMakesNoKey).
  A key whose `expires_at` is at or before now is dead: `APIKey.Expired` uses "not before", so the
  stored instant is already too late (src: backend/internal/domain/auth/apikey.go#APIKey.Expired).
- **The insert is one statement.** `CreateAPIKey` writes the row only when the owner row, read
  `FOR SHARE`, is not disabled, not deleted, not a service account, has a role other than `user`,
  and still has the role the scopes were checked against (src: backend/queries/auth.sql:46). It also
  refuses when the account already holds 25 keys (`MaxKeysPerAccount`). The count takes in expired keys as well
  (src: backend/queries/auth.sql:55). When a session made the key, the creator's security epoch must
  still be current (src: backend/queries/auth.sql:49).
  The store runs the statement again if Postgres kills it to break a lock cycle (`createAPIKey` in
  `authstore`, through `dbretry`). A killed statement wrote nothing. On a transaction bound to the
  caller, the kill aborts that transaction, so the retry fails with it (src: backend/internal/database/authstore/authstore.go#Store.createAPIKey)
  (test: backend/internal/database/authstore/create_key_deadlock_test.go#TestCreateAPIKeyFromSession_SurvivesADeadlock).
- **Refused inserts.** A refused insert writes no row and is re-read to say why. The refusal is
  `user.ErrNotFound` (deleted or no such account), `user.ErrUserDisabled`, `user.ErrServiceAccount`,
  `auth.ErrRequesterCannotOwnKey`, `user.ErrRoleChanged` or `auth.ErrTooManyKeys`
  (src: backend/internal/database/authstore/authstore.go#refusal).
  `keyCreateError` answers `409 too_many_keys` (the 26th key), `400 requester_cannot_own_key`,
  `400 user_disabled`, and `409 conflict` for a role change. A session that has ended answers
  `401 session_ended` through `handleError` (src: backend/internal/server/handler_admin_credentials.go#keyCreateError)
  (src: backend/internal/server/respond.go#handleError).
- **Expired keys stay.** No job deletes an expired key. It keeps its row and keeps counting toward
  the 25-key cap until its owner, an administrator, or a lifecycle change deletes it. The only
  statements that delete from `api_keys` are the ones listed under Deletion paths.
- **Use.** `APIKeyAuth` writes `last_used_at` inline, at most once per five minutes per key
  (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#apiKeyUsedGranularity).
  The write runs only after the owner and expiry checks pass. A failed write is logged and the
  request goes on.
- **Deletion paths.**
  1. The owner revokes one of their own keys: `DELETE /me/api-keys/{id}` calls `DeleteForUser`, which
     names the owner in the statement (src: backend/queries/auth.sql:74). Someone else's key matches
     nothing, so the answer is `404 not_found`, the same as for an unknown id
     (src: backend/internal/server/handler_me_apikeys.go#Server.handleDeleteMyAPIKey). A machine
     credential is refused on this route (`DenyMachineCredentials`).
  2. A session revokes any key by id: `DELETE /api/v1/admin/api-keys/{id}` calls `DeleteAPIKey`
     (src: backend/internal/server/handler_admin_credentials.go#Server.handleDeleteAPIKey).
     The route is behind `RequireResourceUnlessOwnKey(credentials, "id")`, which asks for write on the
     `credentials` resource (as `RequireResource` does on a DELETE), except that an API key whose own
     id is the URL id needs no scope at all, so a leaked key can be switched off with nothing but the
     key (S-14) (src: backend/internal/middleware/auth.go#RequireResourceUnlessOwnKey)
     (src: backend/internal/server/routes.go#Server.adminRouter). The administrator router has already
     refused a staff member's key by role, so in practice only an administrator's key is exempt. An OAuth
     client has no key id and is always asked for the scope, but the role check refuses it `403 forbidden` first. A machine credential may revoke only the key
     it authenticated with: with the scope, any other id answers `404 not_found`; without it, another id
     answers `403 insufficient_scope` and learns nothing about other keys. A session is not bound by
     either rule. The carve-out is the DELETE alone: listing keys still needs `credentials:read`. Audit
     `api_key_revoked` (test: backend/internal/server/handler_apikey_keys_cannot_make_keys_test.go#TestAdminAPIKeys_AKeyWithNoCredentialsScopeCanRevokeItself)
     (test: backend/internal/server/handler_apikey_keys_cannot_make_keys_test.go#TestAdminAPIKeys_AKeyCanStillListAndRevoke)
     (test: backend/internal/middleware/require_resource_own_key_test.go#TestRequireResourceUnlessOwnKey).
  3. The owner is disabled or soft-deleted: `DisableUserUnlessLastAdmin` and `SoftDeleteUserUnlessLastAdmin`
     delete every key of the account in their own statement (src: backend/queries/users.sql:374) (src: backend/queries/users.sql:411).
     `userstore` then runs `DeleteAllAPIKeysForUser` in a second statement of the same transaction, so a key
     whose create was in flight when the change began is removed too
     (src: backend/internal/database/userstore/userstore.go#Store.DisableUnlessLastAdmin)
     (src: backend/internal/database/userstore/userstore.go#Store.SoftDeleteUnlessLastAdmin)
     (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite).
  4. The owner's role changes: `SetUserRoleUnlessLastAdmin` deletes the account's keys in its own statement
     (src: backend/queries/users.sql:483). With an empty keep-list (the requester role) it deletes every key.
     Otherwise it deletes each key that holds a scope outside `auth.KeyCeiling` of the new role
     (src: backend/internal/domain/auth/scope.go#KeyCeiling). A promotion deletes nothing of a key whose
     scopes are all in the vocabulary. A key whose scope string no ceiling lists goes on any role change,
     a promotion included. A key with no scopes stays, and every route refuses it. The statement also
     runs when the role is already held (the `held` CTE), so an out-of-ceiling key still goes (src: backend/queries/users.sql:478)
     (src: backend/queries/users.sql:535). `RevokeAPIKeysOutsideScopes` is the second step, in the
     same transaction (src: backend/queries/users.sql:540)
     (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin).
  5. An administrator resets the password and sends `revoke_api_keys: true`: `AdminSetPassword` deletes
     every key the account owns in the same transaction (src: backend/internal/server/handler_admin_users.go#Server.handleAdminResetPassword)
     (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword).
     The reset itself does not change the keys when the flag is false.
  6. Migration `000072`, once, as described above.
- **Audit.** `api_key_issued` and `api_key_revoked` name the entity `api_key`. Their `after` holds
  `owner_user_id`, `on_behalf` (true when the owner is not the actor), `scopes` and, when set,
  `expires_at`. The key name is not written (src: backend/internal/server/handler_admin_credentials.go#Server.auditAPIKey).
  These two entries are best effort: a failed write is logged and the key change stands
  (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit).
  The lifecycle deletes write `api_keys_revoked` on the user, with `keys_revoked` and
  `key_revocation_reason`. The reason is one of `role_change`, `disabled`, `deleted` or
  `password_reset` (src: backend/internal/domain/user/connection_reasons.go#ConnReasonRoleChange)
  (src: backend/internal/domain/user/connection_reasons.go#ConnReasonPasswordReset). Migration `000072`
  writes `upgrade`. The entry is written only when the count is above zero, in the same transaction as
  the change, so a failure undoes the change (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite).

### api_keys: enforced by the application, not the schema

- The `GHD_` prefix and the 64-hex-character body (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey).
- Names, scopes, expiry and the owner rules are checked in the handlers before the insert, as
  listed under Creation. The insert repeats the owner and cap checks.
- A requester never owns a key: the handler refuses it and `CreateAPIKey` refuses it again
  (src: backend/internal/domain/auth/apikey.go#ErrRequesterCannotOwnKey).
- A key authenticates only while its owner is active and the owner's role holds at least one scope.
  A key whose owner is disabled, soft-deleted or missing attaches no actor
  (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/server/credential_lookup.go#APIKeyLookup).

### api_keys: security notes

- Only the SHA-256 hex digest is stored. `auth.APIKey.HashedToken` carries `json:"-"`, so no
  response serialises it (src: backend/internal/domain/auth/apikey.go#APIKey).
- The raw key is 256 bits of randomness. A plain SHA-256 is enough for a lookup key, and the
  lookup is an equality match on `hashed_token`.
- The middleware reads only `Authorization: ApiKey <key>`. It hashes the presented value before any
  lookup (src: backend/internal/middleware/auth.go#APIKeyAuth).
- A database fault during the lookup answers `500 internal_error`. It is never read as "no such key"
  (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500).
- A key cannot create another key. The self-service routes refuse machine credentials
  (`DenyMachineCredentials`), and the test named below pins it.
- The `GHD_` prefix is upper case, unlike the lower-case `ghd_` prefixes of MCP connection
  tokens (src: backend/internal/domain/connection/rules.go#AccessPrefix). Secret scanners that match on `ghd_` will not match a key.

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
  (UNIQUE on `user_id`). Both are the constraints that migrations `000001` and `000041` created
  (src: backend/internal/database/migrations/000001_init.up.sql:281) (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:42).
- **Foreign keys**: `user_id` -> `users(id)` ON DELETE RESTRICT (`oauth_clients_user_id_fkey`; migration 000041). A user with a client cannot be hard-deleted; the client row goes first, then the user is soft-deleted (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:43).
- **CHECK constraints**: none on this table. The rule that makes the service user inert lives on
  `users`: `users_service_account_inert` says a service account is never `admin` and holds no
  password, TOTP secret, SAML subject or OIDC subject (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10).
- **Triggers**: None.
- **Data-repair migrations**: `000041` created one service user per existing client, named after
  the client, with the `staff` role, no groups, and the address `oauth-<oauth_clients.id>@service-account.invalid`.
  The address uses the row's UUID (`oauth_clients.id`), not the public `client_id`
  (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:27).
  The address is reserved (RFC 2606) and cannot receive mail. The migration is written to run again
  safely. Its down migration clears the status-history pointers to service users, turns tickets
  that a service user reported into guest tickets, and then deletes the service users. It is lossy
  (src: backend/internal/database/migrations/000041_oauth_client_service_users.down.sql:6).
- **Queries**: `backend/queries/auth.sql` (`CreateOAuthClient`, `TouchOAuthClient`,
  `GetOAuthClientWithUser`, `DeleteOAuthClient`, `ListOAuthClients`, `GetOAuthClientNameByUser`,
  `GetOAuthClientForUpdate`, `SetOAuthClientSecret`, `ListOAuthClientGroups`,
  `ListOAuthClientsWithoutGroups`), and `backend/queries/users.sql` (`UpdateUserProfile`, which
  renames the client, and `LockUserForCredentialWrite`). The store is `authstore`
  (`Store.CreateOAuthClientAudited`, `Store.TouchOAuthClient`, `Store.GetWithUser`,
  `Store.DeleteOAuthClientAudited`, `Store.RotateOAuthClientSecretAudited`,
  `Store.CreateOAuthClientFromSession`, `Store.RotateOAuthClientSecretFromSession`,
  `Store.ListOAuthClients`). The epoch check that the session variants make is
  `database.LockForCredentialWrite` (src: backend/internal/database/tx.go#LockForCredentialWrite).
- **Used by**: [[oauth-clients-and-service-users]], [[data-identity-and-sessions]] (the service user
  row in `users`), [[data-audit]].

### oauth_clients: lifecycle

- **Creation.** `handleCreateOAuthClient` checks the name (`400 invalid_name`) and the scopes
  against the staff ceiling (`400 scopes_required` or `400 invalid_scope`). It makes the client id
  (the first 16 hex characters of a random hex token) and the secret (64 hex characters)
  (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient).
  `CreateOAuthClientFromSession` then runs one transaction. It first takes the administrator's
  account row `FOR SHARE` and checks that its security epoch equals the epoch of the session the
  request came with. Then one statement inserts the service user and the client
  (src: backend/queries/auth.sql:103) (src: backend/queries/auth.sql:108). Then the audit entry
  `oauth_client_created` is written in the same transaction (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession)
  (src: backend/internal/database/authstore/authstore.go#asker.stillCurrent).
  If a recovery of the account moved the epoch, the write is refused with `user.ErrSessionStale`,
  answered `401 session_ended`, and nothing is written (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor).
  The 201 answer carries the secret once, with the client id and the service user id.
  The route is behind `DenyMachineCredentials` and `RequireRecentAuth`.
- **Rotation.** `handleRotateOAuthClientSecret` checks the session's epoch before it reads the client,
  so a stale session gets `401 session_ended` whether or not the client exists. It then replaces
  `hashed_secret` in place. The client id and the service user do not change. The audit entry
  `oauth_client_secret_rotated` records `credential_replaced: true` and no secret or hash
  (src: backend/internal/server/credentials_audit.go#oauthClientRotatedEntry)
  (src: backend/internal/database/authstore/authstore.go#Store.RotateOAuthClientSecretFromSession)
  (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_AuditedWithoutSecrets).
  An unknown client answers `404 not_found`. The answer is `{id, client_id, client_secret}`.
- **Token issue.** `handleOAuthToken` accepts one grant: `client_credentials`. Any other
  `grant_type` answers `400 unsupported_grant_type`. A form body is read from its body, and HTTP Basic
  is read from the `Authorization` header only on that branch. A body that is neither form nor JSON
  answers `415 unsupported_media_type`. A form over 64 KiB answers `413 request_too_large`. A client
  secret sent both in the header and the body answers `400 invalid_request`
  (src: backend/internal/server/handler_oauth_token.go#readTokenRequest)
  (src: backend/internal/server/handler_oauth_token.go#readBasic)
  (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_OtherContentTypeIs415)
  (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413).
  `grantClientCredentials` hashes the presented secret, then looks the client up. An unknown client
  and a wrong secret both answer `401 invalid_client` with "invalid client credentials", and the hash is
  compared in constant time (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials).
  The service user must be active and a service account. Otherwise the answer is `401 invalid_client`
  with "this client is switched off", after the secret is checked
  (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance).
  A requested scope that the client does not hold answers `400 invalid_scope`. The token is a JWT
  valid for one hour (`expires_in` 3600). The answer carries `Cache-Control: no-store`
  (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_NoStore).
  A failed lookup answers 500, not 401 (test: backend/internal/server/handler_oauth_token_lookup_test.go#TestOAuthToken_LookupFailureIsNotBadCredentials).
- **Last-used stamp.** `TouchOAuthClient` writes `last_used_at` with `clock_timestamp()`, at most once a minute
  per client; the first use always writes (src: backend/queries/auth.sql:121).
  The token issue calls it after the answer is decided. A failed write is logged and the token is still issued
  (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials)
  (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_RecordsLastUsed).
- **Deletion.** `handleDeleteOAuthClient` is behind `DenyMachineCredentials` only. `DeleteOAuthClientAudited`
  locks the client row and runs `DeleteOAuthClient`. That statement deletes the client row and soft-deletes
  its service user (`deleted_at = now()`) (src: backend/queries/auth.sql:144). The user is kept so that the
  tickets and replies it wrote keep an author name. Audit `oauth_client_deleted`. An unknown id answers
  `404 not_found`. Every token the client holds stops working, because `GetOAuthClientWithUser` matches no row
  (src: backend/queries/auth.sql:133) once the client row is gone
  (src: backend/internal/database/authstore/authstore.go#Store.GetWithUser)
  (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_DeleteSoftDeletesTheUserAndKeepsWhatItWrote).
- **Disable.** Disabling the service user from the Users page stops the client: the token endpoint
  refuses to issue, and `BearerAuth` treats the request as unauthenticated
  (test: backend/internal/server/service_account_clients_test.go#TestOAuthClients_DisablingTheUserStopsTheClient).
- **Expiry.** A secret never expires, and no job deletes a client. There is no cleanup for this table.

### oauth_clients: enforced by the application, not the schema

- The secret format (64 hex characters from `GenerateToken`) and the client id format (16 lowercase hex characters).
- The client's scopes must sit inside the staff role's ceiling at creation. The check does not
  repeat when the user's role later changes; the request-time role check still refuses what the
  role cannot use (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes).
- A service user must be a service account. `BearerAuth` refuses a client whose `user_id` names a
  person, even though no constraint stops that (src: backend/internal/middleware/auth.go#BearerAuth).

### oauth_clients: security notes

- `auth.OAuthClient.HashedSecret` carries `json:"-"`. The list route serialises the struct
  directly, so the tag matters (src: backend/internal/domain/auth/oauth.go#OAuthClient).
- The secret is 256 bits of randomness, so a plain SHA-256 is adequate. It is not a password, and
  no work factor applies.
- Each access token is a JWT signed with the server's JWT secret (HS256), and the verifier accepts HS256 only: a token signed with any other algorithm, other HMAC ones such as HS384 and HS512 included, is refused (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (test: backend/internal/domain/auth/oauth_signing_method_test.go#TestVerifyAccessToken_OnlyTheIssuedMethod). Its claims are `cid`
  (the public client id), `scopes`, `sv`, `sub` (the client row id), `iat` (the issue time)
  and `exp` (the issue time plus one hour, `accessTokenTTL`)
  (src: backend/internal/domain/auth/oauth.go#Claims) (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#accessTokenTTL). `sv` is the first 16 hex characters of
  `hashed_secret` (src: backend/internal/domain/auth/oauth.go#SecretVersion). It is how a rotation
  revokes the tokens issued before it. A JWT is signed, not encrypted, so the token holder can read
  those 16 characters, which are 64 bits of a hash of a 256-bit secret.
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

1. A 26th key for an account is refused with `auth.ErrTooManyKeys`, and the route answers `409 too_many_keys`. (test: backend/internal/database/authstore/create_key_test.go#TestCreateAPIKey_CapAt25) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError)
2. A key whose create is still uncommitted when a disable, delete or role change of its owner starts is deleted by that change once the create commits, and the change counts it. (test: backend/internal/database/authstore/create_key_test.go#TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey)
3. An expired key attaches no actor and the request continues unauthenticated. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_ExpiredKey_PassesThrough)
4. A key whose owner is disabled attaches no actor. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_DisabledUser_AttachesNoActor)
5. A key whose owner is soft-deleted attaches no actor. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_SoftDeletedUser_AttachesNoActor)
6. A key owned by a requester authenticates nobody. (test: backend/internal/middleware/auth_test.go#TestAPIKeyAuth_RequesterOwnedKeyAuthenticatesNobody)
7. A key cannot mint a key on the self-service routes: an API key or an OAuth client gets `403 session_required` on the list, the scope list, the create and the revoke. (test: backend/internal/server/handler_me_apikeys_test.go#TestMeAPIKeys_KeysCannotMintKeys)
8. A database fault while looking up a key answers `500 internal_error`. (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500)
9. The token endpoint refuses a client whose service user is disabled or deleted, at issue, after the secret is checked. (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance)
10. A rotated secret revokes the tokens issued before the rotation, and a token with no `sv` claim is accepted until it expires. (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion) (src: backend/internal/middleware/auth.go#BearerAuth)
11. A token for a client whose row was deleted authenticates nobody. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_DeletedClient_PassesThrough)
12. A token for a client whose `user_id` names a person authenticates nobody. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_ClientPointingAtAPerson_PassesThrough)
13. An OAuth client created or rotated from a session whose account has since had a recovery writes nothing and answers `401 session_ended`. A write from the account's current epoch lands. (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor)
14. A database fault while looking up an OAuth client answers `500 internal_error` on a request that bears a token, and not 401. (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500)
15. The 25-key cap counts expired keys. (src: backend/queries/auth.sql:55) (src: backend/queries/auth.sql:59) (Added after verified_at: `TestCreateAPIKey_ExpiredKeysCount` (`backend/internal/database/authstore/create_key_test.go`).)

## Tests that pin it

- backend/internal/database/authstore/create_key_test.go: `TestCreateAPIKey_CapAt25`, `TestCreateAPIKey_RefusesAnOwnerWhoCannotHoldOne`, `TestCreateAPIKey_WaitsForConcurrentLifecycleChange`, `TestCreateAPIKey_RefusesAServiceAccount`, `TestLifecycleChangeStartingDuringACreate_DeletesTheNewKey`.
- backend/internal/database/authstore/create_key_deadlock_test.go: `TestCreateAPIKeyFromSession_SurvivesADeadlock` (skipped unless the database role is a superuser).
- backend/internal/database/authstore/oauth_client_epoch_test.go: `TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor`.
- backend/internal/database/migration_000072_api_keys_owner_cleanup_test.go: `TestMigration072_KeyCleanup`, `TestMigration072_RunnerUpDownUp`.
- backend/internal/database/migration_000074_oauth_clients_last_used_test.go: `TestMigration074_OAuthClientsLastUsed`.
- backend/internal/database/service_account_migration_test.go: `TestUsersServiceAccountInert_RefusesAWayInOrAdmin`.
- backend/internal/server/handler_me_apikeys_test.go: `TestMeAPIKeys_Expiry`, `TestMeAPIKeys_Revoke`, `TestMeAPIKeys_DisablingTheOwnerStopsTheKey`, `TestMeAPIKeys_IssuingAndRevokingIsAudited`, `TestMeAPIKeys_KeysCannotMintKeys`.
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

Facts stated above, with no decision taken: `api_keys` has no index on `user_id`, and the
per-account count and list filter on it (src: backend/queries/auth.sql:59). `authstore.Store.DeleteAllForUser`
has no caller (src: backend/internal/database/authstore/authstore.go#Store.DeleteAllForUser).

> [!question] DESIGN.md, the "OAuth Clients and Service Users" table, says "Each issuance records `last_used_at`." DESIGN.md, the section "OAuth token endpoint (C-09)", says "`last_used_at` is written at most once a minute per client." The code writes it at most once a minute. The comment on `TouchOAuthClient` reads: "Stamps a client's use: a token was issued to it. Best effort at the caller; the column is only there so an administrator can find an integration nobody uses. clock_timestamp(), not now(): now() is the start of the transaction, and one clock decides (see IssuePasswordResetToken). Throttled to once a minute, so a client that polls for tokens is not a row lock a second; a minute is far finer than anyone reading "last used" needs. The first use always writes." (src: backend/queries/auth.sql:112) (src: backend/queries/auth.sql:121)

> [!question] DESIGN.md writes the service user's address as `oauth-<client id>@service-account.invalid` (the "OAuth Clients and Service Users" table) and as `oauth-<id>@service-account.invalid` (the section "Ticket CC recipients"; see [[copy-recipients]]). The code makes it from `oauth_clients.id`, the row's UUID, and not from the 16-character public `client_id` (src: backend/queries/auth.sql:105) (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:27). A test pins the form of the address for the `000041` backfill (test: backend/internal/database/service_account_migration_test.go#TestMigration000041_BackfillsAServiceUserPerClient); no test asserts the address that `CreateOAuthClient` writes.

