---
title: "Data: identity and sessions"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000010_user_disabled.up.sql
  - backend/internal/database/migrations/000011_pending_registrations.up.sql
  - backend/internal/database/migrations/000015_oidc_subject.up.sql
  - backend/internal/database/migrations/000017_oidc_subject_unique.up.sql
  - backend/internal/database/migrations/000018_mfa_failed_attempts.up.sql
  - backend/internal/database/migrations/000020_sessions.up.sql
  - backend/internal/database/migrations/000021_search_indexes.up.sql
  - backend/internal/database/migrations/000029_webauthn_credentials.up.sql
  - backend/internal/database/migrations/000032_pending_registrations_no_password.up.sql
  - backend/internal/database/migrations/000033_pending_registrations_no_display_name.up.sql
  - backend/internal/database/migrations/000035_spent_saml_handovers.up.sql
  - backend/internal/database/migrations/000041_oauth_client_service_users.up.sql
  - backend/internal/database/migrations/000042_staff_email_preferences.up.sql
  - backend/internal/database/migrations/000045_must_change_password.up.sql
  - backend/internal/database/migrations/000049_password_reset_tokens.up.sql
  - backend/internal/database/migrations/000067_sla_alerts.up.sql
  - backend/internal/database/migrations/000071_user_theme.up.sql
  - backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql
  - backend/internal/database/migrations/000076_mcp_connections.up.sql
  - backend/internal/database/migrations/000077_totp_last_step.up.sql
  - backend/internal/database/migrations/000078_secrets_at_rest.up.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/queries/users.sql
  - backend/queries/sessions.sql
  - backend/queries/webauthn.sql
  - backend/queries/password_reset.sql
  - backend/queries/pending_registrations.sql
  - backend/internal/database/userstore/userstore.go
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/internal/database/webauthnstore/webauthnstore.go
  - backend/internal/database/passwordresetstore/passwordresetstore.go
  - backend/internal/database/registrationstore/registrationstore.go
  - backend/internal/domain/auth/session.go
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/registration/service.go
  - backend/internal/domain/passwordreset/service.go
design_sections:
  - Data Model
  - Local Auth (Default)
  - Forgot password (#451)
  - Passkeys (WebAuthn)
  - Self-Service Signup (Optional, Off by Default)
  - Authentication Methods
migrations: ["000001", "000010", "000011", "000015", "000017", "000018", "000020", "000021", "000029", "000032", "000033", "000035", "000041", "000042", "000045", "000049", "000067", "000071", "000073", "000076", "000077", "000078", "000079"]
openapi_tags: []
aliases: [identity tables, session tables, users table]
---
# Data: identity and sessions

This group holds the six tables that describe people and how they sign in: `users`, `sessions`,
`webauthn_credentials`, `pending_registrations`, `password_reset_tokens` and
`spent_saml_handovers`. The feature chapters that read and write them are
[[local-auth-and-passwords]], [[sessions-and-jwt]], [[mfa-totp]], [[passkeys]],
[[self-service-signup]], [[saml]] and [[users-and-user-management]]. Every column, default and
constraint below was read from migrations `000001` to `000079` applied in order (the columns
that the later migrations add are `users.totp_last_step`, `users.mfa_fp` and
`password_reset_tokens.sent_to`), and checked against the catalogue of a database built from
the migration files at the pinned commit.

The `users` table also holds the account's security epoch (`users.session_epoch`), and
`sessions` holds the epoch a session was minted under (`sessions.account_epoch`). Both are
described here because the session check reads them; see [[glossary#Session epoch]].

Foreign keys in this group, all of them to `users` or inside the group: `sessions`,
`webauthn_credentials` and `password_reset_tokens` cascade from `users`. `pending_registrations`
and `spent_saml_handovers` have no foreign key.

```mermaid
erDiagram
    users |o--o{ sessions : "user_id CASCADE"
    users ||--o{ webauthn_credentials : "user_id CASCADE"
    users ||--o| password_reset_tokens : "user_id is PK, CASCADE"
    pending_registrations {
        uuid id PK
    }
    spent_saml_handovers {
        bytea token_hash PK
    }
```

Caption: the foreign keys among the six tables and the two tables with no foreign key. The
other foreign keys that point at `users` are listed under `users`. (src: backend/internal/database/migrations/000020_sessions.up.sql:20) (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:16) (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:19)

## users

One row is one account: a person in the `admin`, `staff` or `user` role, or a service user that an OAuth client acts as (`service_account = true`, see [[data-credentials]]). Application code never removes a row. Deleting an account sets `deleted_at`, and the row keeps its id so that tickets, replies and audit entries that name it still resolve.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key `users_pkey` | The account id. | "000001" |
| `email` | `text` | no | none | unique `users_email_key`, case-sensitive | The address. The application stores it lower-cased (see Rules). | "000001" |
| `display_name` | `text` | no | none | none | The name shown on tickets and in the UI. | "000001" |
| `role` | `text` | no | none | CHECK `users_role_check`: `admin`, `staff` or `user` | The account's role. | "000001" |
| `password_hash` | `text` | no | `''` | none | A bcrypt hash. The empty string means the account has no password: it signs in through an identity provider, or it is a service user. | "000001" |
| `mfa_secret` | `text` | no | `''` | none | The TOTP secret, sealed at rest by the start-up seal (see Security notes). | "000001" |
| `mfa_enabled` | `boolean` | no | `false` | none | Whether a TOTP factor is confirmed. | "000001" |
| `saml_subject` | `text` | no | `''` | partial index `users_saml_subject_idx`, not unique | The SAML NameID that the account signs in with. | "000001" |
| `created_at` | `timestamptz` | no | `now()` | none | When the row was made. | "000001" |
| `updated_at` | `timestamptz` | no | `now()` | none | Set on insert. Only some statements set it again (see Rules). | "000001" |
| `deleted_at` | `timestamptz` | yes | none | none | Soft delete. NULL means live. | "000001" |
| `disabled` | `boolean` | no | `false` | none | An administrator's suspension. The row still exists and can be enabled again. | "000010" |
| `oidc_subject` | `text` | no | `''` | partial unique index `users_oidc_subject_idx` where `oidc_subject <> ''` | The OIDC subject that the account signs in with. | "000015" (index "000017") |
| `mfa_failed_attempts` | `integer` | no | `0` | none | Failed TOTP attempts in the current window. | "000018" |
| `mfa_locked_until` | `timestamptz` | yes | none | none | The time until which TOTP is refused. NULL means no lock. | "000018" |
| `service_account` | `boolean` | no | `false` | CHECK `users_service_account_inert` | True for the user an OAuth client acts as. | "000041" |
| `email_notify_assigned` | `boolean` | no | `true` | none | Staff email: a ticket is assigned to me. | "000042" |
| `email_notify_activity` | `boolean` | no | `true` | none | Staff email: a requester replies on a ticket assigned to me. | "000042" |
| `email_notify_group` | `boolean` | no | `true` | none | Staff email: a ticket is assigned to a group I belong to. | "000042" |
| `must_change_password` | `boolean` | no | `false` | none | Set by the server console's unlock command. The next sign-in may only change the password. | "000045" |
| `email_notify_sla` | `boolean` | no | `true` | none | Staff email about SLA breaches and at-risk tickets. | "000067" |
| `theme` | `text` | no | `'device'` | CHECK `users_theme_valid`: `light`, `dark` or `device` | The person's appearance choice. | "000071" |
| `session_epoch` | `bigint` | no | `0` | none | The account's security epoch. A recovery adds one. Internal, never sent to a client. | "000076" |
| `totp_last_step` | `bigint` | yes | none | none | The TOTP time step of the last code the account accepted, so a code is accepted once. NULL means no code has been accepted for the current secret. Written in the statement that accepts a code. (src: backend/queries/users.sql:849) | "000077" |
| `mfa_fp` | `text` | no | `''` | CHECK `users_mfa_fp_matches_secret`: `(mfa_secret = '') = (mfa_fp = '')` | The first 16 hex characters of the SHA-256 of the TOTP secret, kept beside the secret so a session can compare factors. Empty when there is no secret. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:18) | "000078" |

- **Primary key**: `id` (`users_pkey`).
- **Indexes**: `users_email_key` (unique on `email`); `users_oidc_subject_idx` (unique, partial, `oidc_subject <> ''`, so two accounts cannot hold one OIDC subject); `users_saml_subject_idx` (not unique, partial, `saml_subject <> ''`, a lookup index). The `000001` index `users_email_idx` was dropped by `000021` because the unique constraint already indexes `email`. (src: backend/internal/database/migrations/000001_init.up.sql:10) (src: backend/internal/database/migrations/000017_oidc_subject_unique.up.sql:4) (src: backend/internal/database/migrations/000021_search_indexes.up.sql:40)
- **Foreign keys owned**: none.
- **Foreign keys that point here** (all from other groups; the ON DELETE action is what the database does on a hard delete, which the application never runs):
  - `group_members.user_id`, CASCADE (see [[data-catalogue-and-groups]]). (src: backend/internal/database/migrations/000001_init.up.sql:66)
  - `tickets.assignee_user_id` and `tickets.reporter_user_id`, SET NULL (see [[data-tickets]]). (src: backend/internal/database/migrations/000001_init.up.sql:119)
  - `ticket_replies.author_id`, SET NULL (see [[data-tickets]]). (src: backend/internal/database/migrations/000001_init.up.sql:164)
  - `audit_log.actor_id`, SET NULL (see [[data-audit]]). (src: backend/internal/database/migrations/000001_init.up.sql:217)
  - `api_keys.user_id`, CASCADE; `api_keys.created_by`, SET NULL (see [[data-credentials]]). (src: backend/internal/database/migrations/000001_init.up.sql:266) (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:15)
  - `oauth_clients.user_id`, RESTRICT (see [[data-credentials]]). (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:43)
  - `ticket_followers.user_id`, CASCADE (see [[data-tickets]]).
  - `ticket_ccs.user_id`, CASCADE, and `ticket_ccs.added_by_user_id`, SET NULL (see [[copy-recipients]]). (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:9) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:17)
  - `ticket_status_history.changed_by_user_id`, NO ACTION (see [[data-tickets]]). (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:6)
  - `email_template_overrides.updated_by`, SET NULL (see [[data-notifications]]).
  - `oauth_grants.user_id` and `oauth_authorization_requests.user_id`, CASCADE (see [[data-mcp-connections]]).
  - `sessions.user_id`, `webauthn_credentials.user_id` and `password_reset_tokens.user_id`, CASCADE (see below).
- **CHECK constraints**:
  - `users_role_check`: `role` is one of `admin`, `staff`, `user`. (src: backend/internal/database/migrations/000001_init.up.sql:14)
  - `users_mfa_fp_matches_secret`: a TOTP secret and its fingerprint are both set or both empty, so a clear that forgets the fingerprint fails. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:23)
  - `users_service_account_inert`: `NOT service_account OR (role <> 'admin' AND password_hash = '' AND mfa_secret = '' AND mfa_enabled = false AND saml_subject = '' AND oidc_subject = '')`. A service user is never an administrator and holds nothing that would let anybody sign in as it. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin)
  - `users_theme_valid`: `theme` is one of `light`, `dark`, `device`. (src: backend/internal/database/migrations/000071_user_theme.up.sql:15)
- **Triggers**: none.
- **Data-repair and data migrations that touched this table**:
  - `000041` inserted one service user per existing OAuth client, named after the client, with the address `oauth-<oauth_clients.id>@service-account.invalid` (the row UUID, not the public `client_id`). (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:26)
  - `000078` backfills `mfa_fp` on every row with a TOTP secret, from the plaintext secret, with the same expression the session query uses. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:19)
  - `000052`, `000053`, `000067` and `000072` read `users` to decide what to do; they do not change user rows. `000072` deletes API keys of deleted, disabled and requester-role (`role = 'user'`) owners. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:19)
- **Queries**: `backend/queries/users.sql` (62 named queries, for example `CreateUser`, `SetUserPasswordHash`, `DisableUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`, `ClaimMFAAttempt`, `AdoptUserByOIDCSubject`, `ReleaseDeletedUserEmail`, `AcceptTOTPStep`). Added in 1.3.0 (S1, and #721 for `LockUserForCredentialWrite`) are `BumpSessionEpoch` (the owner's sign-out-others box), `LockUserForCredentialWrite` (the lock for credential writes) and `CountFactorHoldersByRole` (the settings count). Also `backend/queries/setup.sql#AnyUserExists`, `backend/queries/auth.sql#CreateOAuthClient` (inserts a service user) and `#DeleteOAuthClient` (soft-deletes it), `backend/queries/password_reset.sql#RedeemPasswordResetToken` and `backend/queries/webauthn.sql#RemoveUserPasskey` (both change `users` in the same statement), and `backend/queries/oauth_connections.sql#EndSessionsOfUser`.
- **Store packages**: `backend/internal/database/userstore` (`Store`) for almost every write; `setupstore` writes the first administrator; `authstore` creates and retires service users; `passwordresetstore` and `webauthnstore` write through their own statements that also touch `users`.
- **Used by**: [[users-and-user-management]], [[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]], [[passkey-required-roles]], [[saml]], [[oidc]], [[self-service-signup]], [[idp-lockout-guard]], [[data-tickets]], [[data-catalogue-and-groups]], [[data-credentials]], [[data-mcp-connections]], [[data-audit]], [[data-notifications]].

### users: lifecycle

- **Created** by five paths. The setup wizard writes the first administrator (`setupstore`, `Store.Run`), in the same transaction as the first category and the setup settings. A self-service signup writes a `user`-role account when its link is verified (`registration/service.go#Service.Verify`). An administrator creates an account (`user.Service.CreateByAdmin`). An OAuth client creates its service user with the client (`auth.sql#CreateOAuthClient`). A first SAML or OIDC sign-in can create an account too (`user.Service.upsertSAMLOnce`, `user.Service.UpsertOIDCUser`).
- **Changed** by the statements listed in [[users-and-user-management]] and in the factor and sign-in chapters. A recovery statement that ends the account's sessions also moves `session_epoch` (see the Rules). The owner's factor changes end sessions by id under the account's row lock and move the epoch only when the sign-out-others box is ticked; Rule 15 names each one.
- **Soft deleted** by `users.sql#SoftDeleteUserUnlessLastAdmin`, which also revokes API keys and ends sessions and MCP connections, and by `auth.sql#DeleteOAuthClient` for a service user. Nothing in the application runs a `DELETE FROM users`. The only `DELETE FROM users` in the migrations is the `down` file of `000041`.
- **Address reuse**: when a new account needs the address of a deleted one, `users.sql#ReleaseDeletedUserEmail` rewrites the deleted row's address to `deleted-<id>@invalid` and clears its SAML and OIDC subjects. The OIDC subject is unique across every row, deleted rows included, so clearing it frees the subject for the new account. The row keeps its id, so tickets and audit entries that name it still resolve. (src: backend/queries/users.sql:946)
- **Restored**: `users.sql#RestoreUser` exists and the store wraps it. No caller outside tests was found. (src: backend/internal/database/userstore/userstore.go#Store.Restore)
- **Retention**: none. No job removes user rows.

### users: what the database enforces and what the application enforces

The database enforces: unique `email` (case-sensitive); unique `oidc_subject` among non-empty values; the role list; the theme list; the service-user rule; the TOTP secret and fingerprint pairing; not-null on every column.

The application enforces, and the database does not: lower-case ASCII addresses (`user.ValidateEmail`); one account per SAML subject (`saml_subject` has no unique index); the last-administrator guard (inside `DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin` and `SetRoleUnlessLastAdmin`, not as a constraint); the password length rules; the bcrypt cost; the TOTP lockout; and the rule that a session loads only while the account's epoch equals its own.

## sessions

One row is one browser session. The cookie carries only the session id. The row carries the session payload, which the store encodes with `encoding/gob`. The id is the bearer credential: whoever holds it is the session (see Security notes). Rows are removed when the session ends, when it expires, or when a statement that ends the account's sessions deletes them.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `id` | `text` | no | none (the application sets it) | primary key `sessions_pkey` | The session id: 32 random bytes encoded as unpadded base64url. | "000020" |
| `user_id` | `uuid` | yes | none | foreign key to `users(id)`, ON DELETE CASCADE | The account, or NULL for a session that belongs to nobody yet (the OIDC state, the nonce and PKCE verifier). | "000020" |
| `data` | `bytea` | no | none | none | The gob-encoded session values (see the payload section below). | "000020" |
| `expires_at` | `timestamptz` | no | none | none | The deadline. Set from `clock_timestamp()` plus a lifetime in seconds. | "000020" |
| `created_at` | `timestamptz` | no | `now()` | none | When the row was first written. Not changed on later saves. | "000020" |
| `updated_at` | `timestamptz` | no | `now()` | none | Set on every save. | "000020" |
| `account_epoch` | `bigint` | no | `0` | none | The account's `session_epoch` when this session was minted. The session loads only while it equals the account's epoch. | "000076" |

- **Primary key**: `id` (`sessions_pkey`).
- **Indexes**: `idx_sessions_user_id` (btree on `user_id`, partial `WHERE user_id IS NOT NULL`), for revoking every session of an account; `idx_sessions_expires_at` (btree on `expires_at`), for the expiry sweep. (src: backend/internal/database/migrations/000020_sessions.up.sql:32) (src: backend/internal/database/migrations/000020_sessions.up.sql:35)
- **Foreign keys owned**: `sessions_user_id_fkey`, `user_id` references `users(id)`, ON DELETE CASCADE. (src: backend/internal/database/migrations/000020_sessions.up.sql:20)
- **CHECK constraints**: none.
- **Triggers**: none.
- **Data-repair migrations**: none. `000076` adds `account_epoch` with a default of `0`, so every existing session has epoch `0`, and the account's `session_epoch` also starts at `0`, so existing sessions keep loading. (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:116)
- **Queries**: `backend/queries/sessions.sql` (`GetSession`, `UpsertSession`, `DeleteSession`, `DeleteSessionsForUser`, `DeleteExpiredSessions`, `SpendSAMLHandover`, `DeleteStaleSAMLHandovers`, and the S1 statements `ListSessionsOfUserForUpdate`, `DeleteSessionsByID` and `LockUserForKeyShare`). `GetSession` also returns the account's factor columns (`mfa_enabled`, `totp_fp`, `passkey_ids`) for the restricted check, and `DeleteSession` reports its row count. Also `users.sql`, `password_reset.sql`, `webauthn.sql` and `oauth_connections.sql` statements that delete or re-epoch sessions in the same transaction as a change. Store: `backend/internal/database/sessionstore` (`Store`).
- **Used by**: [[sessions-and-jwt]], [[mfa-totp]], [[passkeys]], [[saml]], [[oidc]], [[users-and-user-management]], [[credential-lifecycle]], [[fresh-proof-reauth]].

### sessions: lifecycle

- **Created or replaced**: `sessionstore.go#Store.Save` writes a row with `UpsertSession` and sends the cookie when the request's session has no id yet. When the request already has a row and the session gains authority, `server/handler_auth.go#Server.mintSession` calls `sessionstore.go#Store.Rotate`, which replaces the row in one transaction: it takes the account's row `FOR KEY SHARE`, deletes the old row by id, and inserts the new row under a new id. An id planted before login therefore never becomes the authenticated one. If the old row is already gone (a factor write or a recovery ended it while the request was in flight), the rotation writes nothing and the request is refused with 401 `session_ended`. `startFreshSession` handles a change that has already ended the caller's own row: it deletes that row with `Store.Delete` and mints a new one.
- **Lifetime**: 7 days for a session with a user (`cmd/server/main.go#run` sets `MaxAge` to `86400 * 7`). A session with no user lasts 10 minutes (`domain/auth/session.go#PreLoginWindow`). A half-signed-in session lasts to its `PendingUntil`: 5 minutes when a code from an existing factor is owed (`domain/auth/session.go#MFACodeWindow`) and 15 minutes for a first enrolment (`domain/auth/session.go#MFAEnrolWindow`). The database computes `expires_at` from `clock_timestamp()`, not from the application clock. (src: backend/queries/sessions.sql:60)
- **Ended**: by `Store.Delete` (logout, and the fresh start described above; it reports whether a row went), by the old-row delete inside `Store.Rotate`, by `DeleteSessionsForUser` through `Store.DeleteForUser`, by the statements that change an account (they delete the account's rows in the same statement), by the owner's factor writes that delete the sessions they end by id, by an epoch change that leaves a row behind (the row then never loads), and by expiry.
- **Expiry sweep**: `Store.DeleteExpired` runs every hour from `cmd/server/main.go#run` and deletes rows whose `expires_at` has passed. An expired row is refused on read anyway: `GetSession` checks `expires_at > clock_timestamp()`. (src: backend/queries/sessions.sql:1)
- **Retention**: no row outlives `expires_at` plus one sweep interval (one hour).

### sessions: the stored payload (gob)

The `data` column holds a gob encoding of a map. The map has one entry that matters, keyed by `auth.SessionDataKey` (`"session"`), whose value is an `auth.SessionData` (src: backend/internal/domain/auth/session.go#SessionData). `cmd/server/main.go#run` registers the type with `gob.Register`. Gob encodes only exported fields and omits zero values, so a field that was never set costs nothing and decodes as its zero value.

Three values are overwritten on every load and are never trusted from the payload: `Role` comes from `users.role` through the join in `GetSession`, `Epoch` comes from `sessions.account_epoch`, and `CleanupOnly` is computed by `auth.Restricted` from the account's factors as `GetSession` returns them (`sessionstore.go#Store.New`). On save, the store copies `UserID` into `sessions.user_id` and `Epoch` into `sessions.account_epoch` (`sessionstore.go#userIDFrom`, `sessionstore.go#epochFrom`).

| Field | Go type | Meaning |
|---|---|---|
| `UserID` | `uuid.UUID` | The account. Nil before a sign-in. Also copied to `sessions.user_id`. |
| `Role` | `user.Role` (a string) | The role at sign-in. Replaced on load by the database role. |
| `MFAPassed` | `bool` | The session has passed MFA (or the account owed none). |
| `FactorVerified` | `bool` | The session proved a second factor. Needed to add or remove a factor. |
| `PasskeyOwed` | `bool` | The sign-in must end with a passkey. A TOTP code alone does not pass MFA. `OwingEnrolment` and `OwingPasskeyAfterCode` also set it on a session that already exists. |
| `PasskeyHeld` | `bool` | The owed passkey is one the account already has. The session may neither register nor delete a passkey. |
| `MustChangePassword` | `bool` | Mirrors `users.must_change_password` at sign-in. |
| `PasswordChangeNeedsNoFactor` | `bool` | The password change may skip MFA. Set only when the account owed no second factor at password sign-in. |
| `ProvedWith` | `string` | The factor the holder last proved: `password`, `sso`, `totp:<fingerprint>` (the first 16 hex characters of the SHA-256 of the account's TOTP secret), `passkey:<credential id>`, or `none` once a proof is withdrawn. Empty for a session saved before the field existed. An empty value is trusted only on a session that has `FactorVerified`: `auth.Restricted` restricts any session that passed MFA without proving a factor (`FactorVerified` false) on an account that holds one, whatever `ProvedWith` says (src: backend/internal/domain/auth/session.go#TOTPFingerprint). |
| `CleanupOnly` | `bool` | Restricted: the account holds a factor this session did not prove. Recomputed on every load and never read from the stored payload. A restricted session may use only the cleanup routes (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate). |
| `ProvedAt` | `time.Time` | The last moment the holder proved identity. Zero for a session saved before the field existed. |
| `Epoch` | `int64` | The account's security epoch the session was minted under. Mirrors `sessions.account_epoch`. |
| `ReauthRequested` | `bool` | The pre-login session started an SSO re-authentication. |
| `OIDCState` | `string` | The OAuth state value of an OIDC sign-in in progress. Cleared after the callback. |
| `PendingMFASecret` | `string` | A TOTP secret shown to the person and not yet confirmed. Stored in the payload, not in `users`. |
| `PendingPasskey` | `string` | An opaque JSON WebAuthn challenge. It has its own expiry. |
| `OIDCNonce` | `string` | The nonce sent with the OIDC authorization request. |
| `OIDCCodeVerifier` | `string` | The PKCE verifier for the OIDC token exchange. |
| `PendingUntil` | `time.Time` | When a half-signed-in session stops being usable. Zero when MFA passed or before sign-in. |

Every field is in `auth.SessionData` (src: backend/internal/domain/auth/session.go#SessionData). The `Epoch` field is documented there as set by the session writers only (src: backend/internal/domain/auth/session.go#SessionData.Epoch). The payload is not encrypted by the store: `sessionstore.go#Store.Save` writes the gob bytes to the column as they are. The cookie carries only the id, signed and encrypted: production always passes a block key from `auth.DeriveSessionKeys`, and `sessionstore.New` encrypts only when one is given.

## webauthn_credentials

One row is one passkey or hardware security key that a person registered. A person may have several. The row holds verification material only: a leaked row does not let anybody sign in.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key `webauthn_credentials_pkey` | Row id. Used by the owner-scoped delete. | "000029" |
| `user_id` | `uuid` | no | none | foreign key to `users(id)`, ON DELETE CASCADE | The owner. | "000029" |
| `credential_id` | `bytea` | no | none | unique `webauthn_credentials_credential_id_key` | The authenticator's credential id, raw bytes. Unique across every account. | "000029" |
| `public_key` | `bytea` | no | none | none | The COSE-encoded public key. Verification material, not a secret. | "000029" |
| `sign_count` | `bigint` | no | `0` | none | The signature counter as of the last assertion. Stored and not enforced as a limit. | "000029" |
| `transports` | `text[]` | no | `'{}'` | none | How the authenticator is reached: `usb`, `nfc`, `ble`, `internal`, `hybrid`. Sent back on sign-in. | "000029" |
| `aaguid` | `bytea` | yes | none | none | The authenticator model id. Nothing reads it. | "000029" |
| `backup_eligible` | `boolean` | no | `false` | none | The authenticator-data flag: the credential can be synced. | "000029" |
| `backup_state` | `boolean` | no | `false` | none | The authenticator-data flag: the credential is synced now. | "000029" |
| `name` | `text` | no | `''` | none | The owner's label. Optional. | "000029" |
| `created_at` | `timestamptz` | no | `now()` | none | When the credential was registered. | "000029" |
| `last_used_at` | `timestamptz` | yes | none | none | When it last signed in. NULL until it has. | "000029" |

- **Primary key**: `id`.
- **Indexes**: `webauthn_credentials_credential_id_key` (unique on `credential_id`, for sign-in, which arrives with only the credential id); `webauthn_credentials_user_id_idx` (btree on `user_id`, for the list and the count). (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:94)
- **Foreign keys owned**: `webauthn_credentials_user_id_fkey`, `user_id` references `users(id)`, ON DELETE CASCADE. (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:16)
- **CHECK constraints**: none. `sign_count` and `transports` are not checked by the schema.
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/webauthn.sql` (`CreateWebAuthnCredential`, `ListWebAuthnCredentialsByUser`, `GetWebAuthnCredentialByCredentialID`, `CountWebAuthnCredentialsForUser`, `TouchWebAuthnCredential`, `DeleteWebAuthnCredential`, `RemoveUserPasskey`), and `users.sql#ClearFactors`, which deletes every passkey of an account. Store: `backend/internal/database/webauthnstore` (`Store`).
- **Used by**: [[passkeys]], [[passkey-required-roles]], [[mfa-totp]], [[users-and-user-management]].

### webauthn_credentials: lifecycle

- **Created** by `webauthnstore.go#Store.CreateFromSession` after the registration ceremony has been verified, in one transaction. It takes the account's row lock (`LockForFactorWrite`) and checks the caller's epoch: a stale session gets `webauthn.ErrSessionStale` and nothing is written. It refuses a first passkey when the account already holds a factor (`webauthn.ErrAlreadyProtected`), checks that the asking session is still live and not restricted (`userstore.CallerMayAddPasskey`), writes the key, and, for a first factor, ends every other session that does not prove a factor the account holds (`userstore.EndOthersOnFirstFactor`). (src: backend/queries/users.sql:638) (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession)
- **Touched** after every successful sign-in by `TouchWebAuthnCredential`. It sets `last_used_at` and moves `sign_count` with `GREATEST(sign_count, $2)`, so a late write cannot put the counter back.
- **Deleted** on two paths. The owner's own removal (`user.Service.RemoveOwnPasskey`, called from `handler_passkeys.go`) runs in `userstore.RemoveOwnPasskey`, in one transaction under the account's row lock. It deletes the key with `DeleteWebAuthnCredential`, deletes the sessions that no longer prove a factor the account holds, and keeps the caller's own session (or re-mints it as `none` when the caller proved this key and another factor remains; a caller saved before `ProvedWith` existed is treated the same way). When the removal leaves an MFA-required role with no factor, the caller's row is replaced by a session that owes enrolment (`EnrolRequired`). A passkey-required role may not remove its last passkey while TOTP remains: the removal is refused with `ErrLastPasskeyRequired`. It moves `users.session_epoch` only when the sign-out-others box is ticked, and ends the MCP connections only when the apps box is ticked. An administrator's removal (`user.Service.AdminRemovePasskey`, `userstore.RemovePasskey`) runs `RemoveUserPasskey` with `end_sessions` and `end_connections` set: it deletes the key, every session of the account, moves the epoch and ends the MCP connections. `ClearFactors`, which removes every passkey of an account in a recovery, is the other path. `webauthnstore.Store.Delete` (scoped to the owner in the statement) has no caller outside tests.
- **Retention**: none. A passkey stays until someone removes it.

### webauthn_credentials: what the database enforces and what the application enforces

The database enforces that every credential id is unique across all accounts, that a credential belongs to an existing account, and that it is removed with the account. The application enforces that a credential is written only after attestation has been verified, that the first factor is written once (`accountHoldsAFactor`), and that the counter never goes down (in SQL, `GREATEST`).

## pending_registrations

One row is one self-service signup that is waiting for its address to be verified. The row exists before any account does. A repeat signup for the same address updates the same row, and it keeps the row's original id.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key `pending_registrations_pkey` | Row id. The application supplies it on insert. The verification email names this id. | "000011" |
| `email` | `text` | no | none | unique index on `lower(email)` | The address that signed up. | "000011" |
| `display_name` | `text` | yes | none | none (was NOT NULL until "000033") | Unused. Cleared by `000033`; the column is still in the table. | "000011" |
| `password_hash` | `text` | yes | none | none (was NOT NULL until "000032") | Unused. Cleared by `000032`; the column is still in the table. | "000011" |
| `token` | `uuid` | yes | none (the default was dropped by "000073") | unique index `pending_registrations_token_idx` | The raw link token of a link mailed before 1.3.0. Written by nothing now. | "000011" |
| `expires_at` | `timestamptz` | no | none | none | The deadline, 24 hours after the signup. | "000011" |
| `created_at` | `timestamptz` | no | `now()` | none | When the signup was last made. | "000011" |
| `token_hash` | `text` | yes | none | partial unique index `pending_registrations_token_hash_idx` where `token_hash IS NOT NULL` | The SHA-256 (hex) of the current link token. | "000073" |

- **Primary key**: `id`.
- **Indexes**: `pending_registrations_email_idx` (unique on `lower(email)`, so one pending row per address whatever its case); `pending_registrations_token_idx` (unique on `token`; NULLs are distinct, so rows without a raw token do not collide); `pending_registrations_token_hash_idx` (unique, partial). (src: backend/internal/database/migrations/000011_pending_registrations.up.sql:11) (src: backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql:6)
- **Foreign keys**: none.
- **CHECK constraints**: none.
- **Triggers**: none.
- **Data-repair migrations**: `000032` and `000033` set `password_hash` and `display_name` to NULL on every row (src: backend/internal/database/migrations/000032_pending_registrations_no_password.up.sql:9) (src: backend/internal/database/migrations/000033_pending_registrations_no_display_name.up.sql:10). `000073` leaves the rows that have a raw UUID token in place and makes new rows store only a hash.
- **Queries**: `backend/queries/pending_registrations.sql` (`UpsertPendingRegistration`, `SetPendingRegistrationTokenHash`, `GetPendingRegistrationByTokenHash`, `GetPendingRegistrationByToken` for the legacy column, `DeletePendingRegistration`, `GetPendingRegistrationByID`). Store: `backend/internal/database/registrationstore` (`Store`).
- **Used by**: [[self-service-signup]], [[data-notifications]] (the verification event names the row by id).

### pending_registrations: lifecycle

- **Created or refreshed** by `registrationstore.go#Store.Upsert` when someone signs up (`registration/service.go#Service.Register`). A repeat signup for the same address keeps the row and its `id`, sets a new expiry, and clears `token` and `token_hash`, so the older link stops working at once. (src: backend/queries/pending_registrations.sql:1)
- **Link made** when the verification mail is about to be sent: `registration/service.go#Service.SendVerification` re-reads the row, makes a random 32-byte token, and stores only its SHA-256 with `Store.SetTokenHash`. A row that has expired, or whose address now has an account, gets no link and no mail.
- **Deleted** when the link is used to create the account (`registration/service.go#Service.Verify`). The delete error is discarded (`_ = err`), so a failed delete leaves a row behind that the address's next signup replaces.
- **Expired rows are not removed.** No sweep reads this table. An expired row stays until the same address signs up again, or until it is verified. The domain comment on `ErrNotFound` says a pending registration is "swept after expiry", which the code does not do (see Open questions).
- **Lifetime**: 24 hours (`registration.go#tokenTTL`).

### pending_registrations: what the database enforces and what the application enforces

The database enforces one pending row per address, ignoring case, and one row per token hash. The application enforces the 24-hour deadline, refuses a taken address before it mails a link, and stores only the hash of the token.

## password_reset_tokens

One row is the one live forgot-password link of an account. Requesting a new link replaces the row. The row is keyed by the account, so an account has at most one live link.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `user_id` | `uuid` | no | none | primary key `password_reset_tokens_pkey`; foreign key to `users(id)`, ON DELETE CASCADE | The account. | "000049" |
| `token_hash` | `text` | no | none | unique `password_reset_tokens_token_hash_key` | The SHA-256 (hex) of the link's token. The raw token exists only in the mail. | "000049" |
| `expires_at` | `timestamptz` | no | none | none | The deadline: 30 minutes after the link was issued. | "000049" |
| `created_at` | `timestamptz` | no | `now()` | none | When the link was last issued. | "000049" |
| `sent_to` | `text` | yes | none | none | The address the link was mailed to. An empty address is stored as NULL, and a NULL proves nothing when the link is spent. NULL also for every link sent before 000079. (src: backend/queries/password_reset.sql:9) | "000079" |

- **Primary key**: `user_id`.
- **Indexes**: the primary key and `password_reset_tokens_token_hash_key` (unique on `token_hash`, which the lookup uses). No other index.
- **Foreign keys owned**: `password_reset_tokens_user_id_fkey`, `user_id` references `users(id)`, ON DELETE CASCADE. (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:19)
- **CHECK constraints**: none. The schema does not check that `token_hash` is 64 hex characters.
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/password_reset.sql` (`IssuePasswordResetToken`, `RedeemPasswordResetToken`, `PasswordResetTokenIsLive`). Store: `backend/internal/database/passwordresetstore` (`Store`).
- **Used by**: [[local-auth-and-passwords]] (the section on forgot password), [[credential-lifecycle]].

### password_reset_tokens: lifecycle

- **Issued** by `IssuePasswordResetToken`, which inserts the row or replaces the row of the same account. It is written when the reset mail is sent, not when the request arrives, so the outbox never holds a token. (src: backend/internal/domain/passwordreset/service.go#Service.Send)
- **Checked** by `PasswordResetTokenIsLive` before the password is hashed. The check reads the link only, not the account.
- **Spent** by `RedeemPasswordResetToken`, which deletes the row in the same statement that changes the password, ends the sessions, and ends the MCP connections. The row is deleted whether or not the account can take the change, so a link for an account that was disabled after the mail went out is spent and does nothing. (src: backend/queries/password_reset.sql:20)
- **Expired rows are not removed.** The migration comment says there is at most one row per account and the next request replaces it. Nothing else sweeps it. (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:13)
- **Lifetime**: 30 minutes (`passwordreset.go#TokenTTL`).

## spent_saml_handovers

One row is a SAML hand-over cookie that has already been used once. The table is a replay guard: the first use inserts the row, and a second use finds it.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `token_hash` | `bytea` | no | none | primary key `spent_saml_handovers_pkey`; CHECK `octet_length(token_hash) = 32` | The SHA-256 of the cookie's signed input (header and payload, not the signature). | "000035" |
| `spent_at` | `timestamptz` | no | `clock_timestamp()` | none | When the cookie was first used, from the database's clock. | "000035" |

- **Primary key**: `token_hash`, which decides the race: two concurrent uses cannot both insert.
- **Indexes**: `idx_spent_saml_handovers_spent_at` (btree on `spent_at`), for the purge. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:20)
- **Foreign keys**: none.
- **CHECK constraints**: `spent_saml_handovers_token_hash_check`, `octet_length(token_hash) = 32`. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:15)
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/sessions.sql#SpendSAMLHandover` (inserts with `ON CONFLICT DO NOTHING` and reports whether a row was written) and `#DeleteStaleSAMLHandovers` (deletes rows with `spent_at` older than one day). Store: `sessionstore.go#Store.SpendSAMLHandover`.
- **Used by**: [[saml]].

### spent_saml_handovers: lifecycle

- **Written** on the first use of a hand-over cookie at `/auth/saml/complete`. The row is the hash of the cookie's signed input, not the cookie (`sessionstore.go#Store.SpendSAMLHandover`).
- **Purged** lazily: each call to `SpendSAMLHandover` first deletes rows older than one day. Nothing else writes this table, so the hourly sweep does not touch it.
- **Retention**: one day after the spend. The cookie itself lives 5 minutes; the query comment explains the margin for clock differences between replicas.

## Rules

The schema enforces these (numbered and cited). Rules that only the application enforces are marked "application".

1. Every user id is a UUID. The column defaults to `gen_random_uuid()`, and `CreateUser` passes the id the application made. (src: backend/queries/users.sql:1) (src: backend/internal/database/migrations/000001_init.up.sql:11)
2. A user's email is unique case-sensitively in the table. (src: backend/internal/database/migrations/000001_init.up.sql:12)
3. The role is `admin`, `staff` or `user`, and nothing else. (src: backend/internal/database/migrations/000001_init.up.sql:14)
4. A service user holds no password, no TOTP secret, no SAML or OIDC subject and is not an administrator. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (spec: DESIGN.md, section "OAuth Clients and Service Users")
5. A user's OIDC subject is unique among non-empty values. (src: backend/internal/database/migrations/000017_oidc_subject_unique.up.sql:4)
6. A session row belongs to at most one account, and deleting the account deletes its sessions. (src: backend/internal/database/migrations/000020_sessions.up.sql:20)
7. A passkey's credential id is unique across all accounts, and deleting its account deletes the passkey. (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:30) (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:16)
8. A spent SAML hand-over is recorded once, by the hash of its signed input, and the hash is exactly 32 bytes. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:15) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_ConcurrentSpendsExactlyOneWins)
9. An account has at most one live password reset link, because its row is keyed by the account. (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:19)
10. A pending registration's address is unique ignoring case. (src: backend/internal/database/migrations/000011_pending_registrations.up.sql:11)
11. The theme is `light`, `dark` or `device`. (src: backend/internal/database/migrations/000071_user_theme.up.sql:15)
12. A session that has a `user_id` loads only when its account exists, is not deleted, is not disabled, is not a service user, and its `account_epoch` equals the account's `session_epoch`. A session with no `user_id` loads on the same expiry check (Edge case 4). The check is in one statement: `sessionstore` reads the row with `GetSession`, and `GetSession` joins `users`. A session that loads may be restricted (`CleanupOnly`, see the payload section); it still loads. (src: backend/queries/sessions.sql:1) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad)
13. A session row whose `expires_at` has passed does not load, even before the hourly sweep removes it. (src: backend/queries/sessions.sql:1) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ExpiredRowDoesNotLoad)
14. The sessions `expires_at` is computed by the database from `clock_timestamp()`, and the application's clock is not used. (src: backend/queries/sessions.sql:60) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_LifetimeIsUnaffectedByTransactionAge)
15. Every recovery statement that ends an account's sessions also adds one to `users.session_epoch` in the same statement, so a session minted by a request that was already in flight carries an old epoch and never loads. The statements that move it are the password reset redeem, the password set, the unlock, the disable, the delete, the role change, the MFA clear, the at-rest adoption of an unreadable TOTP secret (`ClearUnreadableMFA`, `users.sql:207`), the factor clear, the administrator's password set, the administrator's passkey removal (`RemoveUserPasskey` with `end_sessions`), `EndSessionsOfUser`, and the owner's sign-out-others box on a factor change (`BumpSessionEpoch`). Three session-ending paths do not move it. `sessionstore.DeleteForUser` (the `DeleteSessionsForUser` query) deletes every session of the account and changes nothing else. The owner's factor writes (`userstore.RemoveOwnPasskey`, `EndOthersOnFirstFactor`, `SetSessionMFA`) and the restricted-session cleanup (`EndRestrictedSessions`) delete the sessions they end by id under the account's row lock, and the epoch is left alone unless the sign-out-others box is ticked. A session deleted by id cannot be re-minted: `Store.Rotate` deletes the old row by id and writes nothing when that deletes no row. Its `FOR KEY SHARE` on the account waits for a factor write's `FOR UPDATE`; `EndRestrictedSessions` takes `FOR NO KEY UPDATE`, which does not block it, and there the session rows' own `FOR UPDATE` (`ListSessionsOfUserForUpdate`) orders the two. (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/queries/users.sql:428) (src: backend/queries/users.sql:707) (src: backend/queries/password_reset.sql:20) (src: backend/queries/webauthn.sql:57) (src: backend/queries/oauth_connections.sql:225) (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards)
16. A disable, a delete and a role change refuse to leave the instance without an active administrator, and they check this and write in one statement. (src: backend/queries/users.sql:287) (src: backend/queries/users.sql:391) (src: backend/queries/users.sql:428)
17. Soft delete sets `deleted_at` and nothing removes the row. (src: backend/queries/users.sql:74) (src: backend/queries/users.sql:412)
18. A TOTP attempt is counted before the code is checked, in one update of the account's row, so concurrent attempts take numbers in order and the lock is decided by the count. (src: backend/queries/users.sql:859) (test: backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_HoldsTheBudgetUnderConcurrentAttempts)
19. The TOTP budget is five failed attempts, and a lock lasts 15 minutes (application). (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (src: backend/internal/domain/user/service.go#MFALockDuration)
20. Passwords are hashed with bcrypt at cost 12 (application). A password shorter than 8 bytes or longer than 72 bytes is refused (application). (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (src: backend/internal/domain/user/service.go#MinPasswordLength) (src: backend/internal/domain/user/service.go#MaxPasswordLength) (spec: DESIGN.md, section "Local Auth (Default)")
21. A session id is 32 random bytes from `crypto/rand`, encoded as unpadded base64url (application). (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID) (src: backend/internal/database/sessionstore/sessionstore.go#sessionIDBytes)
22. A reset or verification token is 32 random bytes, stored as the lower-case hex SHA-256 of its hex text (application). (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken)
23. A pending registration expires 24 hours after the signup (application). (src: backend/internal/domain/registration/registration.go#tokenTTL) (src: backend/internal/domain/registration/service.go#Service.Verify)
24. A reset link expires 30 minutes after it is issued (application). (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL)
25. A webauthn credential is written only after the account's row lock and the epoch check pass, for a session that is still live and not restricted, and a first factor is written once (application). (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) (test: backend/internal/database/userstore/first_factor_race_test.go#TestFirstFactor_FirstPasskeyIsWrittenAndTheNextGuardedOneRefused)
26. A sign counter only goes up in storage (`GREATEST`). (src: backend/queries/webauthn.sql:33)
27. The email address is stored lower-case and must be ASCII and a bare address (application). (src: backend/internal/domain/user/user.go#ValidateEmail)
28. A password reset is one statement: the link is spent, the password changes, and the account's sessions and connections end. (src: backend/queries/password_reset.sql:20) (spec: DESIGN.md, section "Forgot password (#451)")
29. `updated_at` is set on insert, and not every later statement sets it. `SoftDeleteUser` sets only `deleted_at`. `SetUserEmailPreferences` and `SetUserTheme` leave it alone, because the account itself did not change. (src: backend/queries/users.sql:74) (src: backend/queries/users.sql:252) (src: backend/queries/users.sql:259)

## Edge cases

1. A session row written while the account's epoch moved (the write waited for the account row) does not load afterwards. (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead)
2. The first second factor from a stale session changes nothing. (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing)
3. A service user's session never loads, even if one is written. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ServiceUsersSessionDoesNotLoad)
4. A session with no user loads, so the OIDC state can be read before anyone has signed in. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SessionWithoutAUserSaves)
5. A second use of a SAML hand-over finds the row and is refused; concurrent uses let exactly one through. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_FirstUseOnly) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_ConcurrentSpendsExactlyOneWins)
6. A hand-over row older than one day is purged on the next spend, and a newer one is kept. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_PurgesOnlyPastRetention)
7. A deleted account still owns its address: a signup for it is refused. (test: backend/internal/domain/registration/service_test.go#TestRegister_ADeletedAccountStillOwnsItsAddress)
8. An address that already has an account gets a pending row, is never mailed, and the response is the same as for a new address. (test: backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork)
9. A verification link whose display name is blank is refused, and the link still works. (test: backend/internal/domain/registration/service_test.go#TestVerify_RequiresADisplayName)
10. A link mailed before 1.3.0 (a raw UUID) is found in the legacy column, and only on a row without a hash. (test: backend/internal/domain/registration/service_test.go#TestLookup_ChoosesTheColumnByTheShapeOfTheToken)
11. A reset for an unknown address and for a known one does the same database work. (test: backend/internal/database/password_reset_timing_test.go#TestPasswordResetRequest_KnownAndUnknownAddressesDoTheSameDatabaseWork)
12. A reset link for an unknown token does no bcrypt work. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_UnknownTokenDoesNoBcrypt)
13. A reset link for an account that cannot take the change is spent and changes nothing. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ALinkThatDoesNotWorkChangesNothing)
14. A SAML sign-in for an address held by a live local account (not created by SAML) does not relink that account. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_LocalAccountHoldingTheAddressIsNotRelinked)
15. A deleted SAML-created account is replaced by a new account on the next sign-in, and the old row is tombstoned. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_DeletedSAMLAccountIsTombstonedAndRecreated)
16. A mixed-case legacy address is matched ignoring case by the SAML lookup. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_LegacyMixedCaseRows)
17. A repeat signup for an address that already has a pending row clears the earlier link, so the older link stops working at once. (test: backend/internal/server/handler_signup_token_test.go#TestSignup_RepeatInvalidatesOlderLink) (src: backend/queries/pending_registrations.sql:1)
18. A repeat signup for an address that already has a pending row keeps the row's original `id` and sets a new deadline. (src: backend/queries/pending_registrations.sql:1)

> [!question] No test pins this.

## Flows

Session row states, drawn from the store and the statements that change it. The states are rows and their conditions, not handler steps.

```mermaid
stateDiagram-v2
    [*] --> Written : Store.Save upserts the row (user_id and account_epoch set)
    Written --> Loads : GetSession finds it, unexpired, account live and epoch equal
    Loads --> Written : a save rewrites the payload and expires_at
    Written --> Refused : account disabled or deleted, or account_epoch differs from session_epoch
    Written --> Expired : expires_at passes
    Loads --> Loads : each load recomputes CleanupOnly from the account's factors
    Written --> Deleted : logout, rotation (Store.Rotate), DeleteSessionsForUser, a factor write that ends the session by id, or a statement that ends the sessions
    Refused --> Expired : expires_at passes, and the row stays until then
    Expired --> Deleted : the hourly DeleteExpired sweep
    Deleted --> [*]
```

Caption: the states of one `sessions` row. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/queries/sessions.sql:1) (src: backend/queries/sessions.sql:120)

Password reset token states for one account.

```mermaid
stateDiagram-v2
    [*] --> Live : IssuePasswordResetToken inserts the row
    Live --> Live : another request replaces token_hash and expires_at
    Live --> Spent : RedeemPasswordResetToken deletes the row with the password change
    Live --> Expired : expires_at passes, and the row stays
    Expired --> Live : IssuePasswordResetToken replaces the row
    Spent --> [*]
```

Caption: the states of the one `password_reset_tokens` row of an account. (src: backend/queries/password_reset.sql:1) (src: backend/queries/password_reset.sql:20)

Pending registration states for one address.

```mermaid
stateDiagram-v2
    [*] --> Pending : UpsertPendingRegistration writes the row with no link
    Pending --> Linked : SetPendingRegistrationTokenHash stores the hash when the mail goes
    Linked --> Pending : a repeat signup clears token_hash and token
    Linked --> Verified : Verify creates the account and deletes the row
    Pending --> Expired : expires_at passes, and no sweep removes the row
    Linked --> Expired : expires_at passes, and no sweep removes the row
    Verified --> [*]
```

Caption: the states of one `pending_registrations` row. (src: backend/queries/pending_registrations.sql:1) (src: backend/queries/pending_registrations.sql:18) (src: backend/internal/domain/registration/service.go#Service.Verify)

## Security notes

- **Session ids are bearer tokens stored as they are.** `sessions.id` holds the session id itself, not a hash. A reader of the table can present any id that is still unexpired and whose account is live. The cookie is signed and encrypted, but that protects the cookie, not the table. (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID)
- **The session payload is not encrypted.** The gob bytes in `sessions.data` include `PendingMFASecret`, a TOTP secret not yet confirmed, and `PendingPasskey`. `Store.Save` writes the bytes as they are, and the at-rest seal (`atrest`) does not cover `sessions.data`. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)
- **TOTP secrets are sealed at rest at start-up.** `users.mfa_secret` is one of the locations the start-up seal covers, so a stored plaintext secret is sealed when the server starts. The session check reads the fingerprint `users.mfa_fp` (returned as `totp_fp` by `GetSession`, `backend/queries/sessions.sql:51`), not the secret. The domain type keeps the secret out of JSON (`user.go#User`, field `MFASecret` is tagged `json:"-"`). (src: backend/internal/database/atreststore/open.go#usersLocations) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:18)
- **Reset and verification tokens are stored as SHA-256 hashes.** The raw token exists only in the mail. There is no salt. (src: backend/internal/domain/auth/apikey.go#HashToken) (spec: DESIGN.md, section "Forgot password (#451)")
- **Password hashes and federated subjects are never sent.** `user.go#User` tags `PasswordHash`, `SAMLSubject`, `OIDCSubject` and `SessionEpoch` with `json:"-"`. The `SessionEpoch` field is documented as internal and never sent.
- **Disabled and deleted accounts lose their sessions in the same statement that changes them.** `DisableUserUnlessLastAdmin` deletes the account's sessions and connections in one statement, and the join in `GetSession` refuses a disabled or deleted account even if a row survived. (src: backend/queries/sessions.sql:1)
- **The role comes from the database, not from the cookie.** A session that was minted with an old role gets the current role on each load. `CleanupOnly` is recomputed the same way from the account's factors. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New)
- **Recovery statements end MCP connections too.** Each statement that ends sessions for a recovery also ends the account's MCP connections; see [[data-mcp-connections]].
- **Passkeys are verification material.** Losing `webauthn_credentials` does not let anybody sign in: the rows hold public keys. (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:32)

Session ids are stored unhashed (`sessions.id`), while the other tokens in this group are stored as SHA-256 hashes. The cookie carries only the id, encrypted and signed with the block key (`sessionstore.go#New`). The payload in the row is not encrypted.

## Tests that pin it

- `backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin`: the service-user CHECK.
- `backend/internal/database/service_account_migration_test.go#TestMigration000041_BackfillsAServiceUserPerClient`: the `000041` backfill.
- `backend/internal/database/migration_000073_pending_registration_token_hash_test.go#TestMigration073_TokenHash`: the hashed link column.
- `backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_MCPConnections`: the epoch columns.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad`, `#TestStore_SoftDeletedUsersSessionDoesNotLoad`, `#TestStore_ServiceUsersSessionDoesNotLoad`, `#TestStore_ExpiredSessionDoesNotLoadInsideALongTransaction`, `#TestStore_DeleteExpired`, `#TestStore_NegativeMaxAgeDeletesTheRow`.
- `backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead`, `#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards`, `#TestAdminPasswordReset_ASessionEndThatFailsChangesNothing`.
- `backend/internal/database/userstore/service_account_test.go#TestServiceUser_LoginLookupsDoNotSeeIt`, `#TestServiceUser_WritesThatGiveAWayInAreRefused`.
- `backend/internal/database/userstore/factors_test.go#TestClearFactors`.
- `backend/internal/database/userstore/factor_change_test.go`: `TestRemoveOwnPasskey_StaleEpochChangesNothing`, `TestRemoveOwnPasskey_OtherSessionsBoxBumpsEpochAndEndsOthers`, `TestOwnFactorWrite_LeavesNoOtherSessionRestricted`, `TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO`, `TestEndRestrictedSessions_EndsWhatIsRestrictedOnly`.
- `backend/internal/database/userstore/first_factor_race_test.go#TestFirstFactor_FirstPasskeyIsWrittenAndTheNextGuardedOneRefused`.
- `backend/internal/database/userstore/factor_holders_test.go#TestFactorHoldersByRole`.
- `backend/internal/database/sessionstore/rotate_test.go#TestRotate_ReplacesTheRowAndTheOldIdStopsLoading`, `#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow`.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_CleanupOnlyIsComputedAtLoad`, `#TestStore_StoredCleanupOnlyIsOverwritten`.
- `backend/internal/domain/auth/restricted_test.go#TestRestricted`, `#TestProofLost`.
- `backend/internal/database/userstore/narrow_writes_test.go#TestNarrowWrites_TouchOnlyWhatTheyName`, `#TestEnableMFAIfStillEnrolled_ResetWins`.
- `backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_LocalAccountHoldingTheAddressIsNotRelinked`, `#TestSAMLSignIn_DeletedSAMLAccountIsTombstonedAndRecreated`, `#TestSAMLSignIn_LegacyMixedCaseRows`.
- `backend/internal/database/webauthnstore/webauthnstore_test.go#TestWebAuthnStore`.
- `backend/internal/database/passwordresetstore/redeem_retry_test.go#TestRedeem_SurvivesADeadlock`.
- `backend/internal/database/password_reset_timing_test.go#TestPasswordResetRequest_KnownAndUnknownAddressesDoTheSameDatabaseWork`.
- `backend/internal/domain/passwordreset/service_test.go#TestSend_MailsALinkWhoseTokenIsStoredHashed`, `#TestReset_ALinkThatDoesNotWorkChangesNothing`, `#TestReset_UnknownTokenDoesNoBcrypt`.
- `backend/internal/domain/registration/service_test.go#TestSendVerification_MailsARawTokenAndStoresItsHash`, `#TestRegister_StopsWhenTheAddressAlreadyHasAnAccount`, `#TestVerify_RequiresADisplayName`.

No migration test exists for `000011`, `000020`, `000029`, `000035` or `000049`. The schema facts for those tables are pinned only by the store tests above.

## Rebuild checklist

- [x] Every table in the group is an H2: `users`, `sessions`, `webauthn_credentials`, `pending_registrations`, `password_reset_tokens`, `spent_saml_handovers`
- [x] Every column: type, null, default, constraint, meaning and introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed; no triggers in these tables
- [x] Data-repair migrations explained (`000032`, `000033`, `000041`)
- [x] Query files and store packages named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [x] The session payload fields listed (`auth.SessionData`) and the two epoch columns explained
- [ ] `pending_registrations` sweep: the code has none; see Open questions

## Open questions

> [!question] The doc comment on `ErrNotFound` reads: "ErrNotFound is a pending registration that no longer exists: verified, replaced by a later signup for the same address, or swept after expiry." No code removes a `pending_registrations` row after its deadline (see the lifecycle above). (src: backend/internal/domain/registration/service.go#ErrNotFound)

> [!question] DESIGN.md, section "Self-Service Signup (Optional, Off by Default)", says the two columns "are dropped in a later migration". The columns `display_name` and `password_hash` stay in the table, unwritten and NULL, and no migration up to `000081` drops them (src: backend/internal/database/migrations/000033_pending_registrations_no_display_name.up.sql:10) (src: backend/internal/database/migrations/000032_pending_registrations_no_password.up.sql:9).

`users.saml_subject` has a non-unique index (`users_saml_subject_idx`), so the database does not stop two accounts holding one SAML subject. The code relies on the lookup order in the SAML paths. `userstore.Store.Restore` and `users.sql#RestoreUser` have no caller outside tests. `webauthnstore.Store.Delete` has no caller outside tests; the owner's passkey removal calls the `DeleteWebAuthnCredential` query through `userstore.RemoveOwnPasskey`.
