---
title: "Data: identity and sessions"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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
  - backend/internal/database/migrations/000089_admin_domain_exemption.up.sql
  - backend/internal/database/migrations/000090_email_lower_case.up.sql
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
  - backend/internal/domain/user/federation.go
  - backend/internal/server/handler_saml_relink.go
design_sections:
  - Data Model
  - Local Auth (Default)
  - Forgot password (#451)
  - Passkeys (WebAuthn)
  - Self-Service Signup (Optional, Off by Default)
  - Authentication Methods
migrations: ["000001", "000010", "000011", "000015", "000017", "000018", "000020", "000021", "000029", "000032", "000033", "000035", "000041", "000042", "000045", "000049", "000067", "000071", "000073", "000076", "000077", "000078", "000079", "000089", "000090", "000091"]
openapi_tags: []
aliases: [identity tables, session tables, users table]
---
# Data: identity and sessions

This group holds the six tables that describe people and how they sign in: `users`, `sessions`,
`webauthn_credentials`, `pending_registrations`, `password_reset_tokens` and
`spent_saml_handovers`. The feature chapters that read and write them are
[[local-auth-and-passwords]], [[sessions-and-jwt]], [[mfa-totp]], [[passkeys]],
[[self-service-signup]], [[saml]] and [[users-and-user-management]]. Every column, default and
constraint below was read from the up migrations `000001` to `000091`, applied in order (89
files; `000048` and `000086` do not exist). The last migrations that touch these tables are
`000079` (`password_reset_tokens.sent_to`), `000089` (`users.domain_exempt`) and `000090` (the
`users_email_lower` CHECK) and `000091` (`password_reset_tokens.account_epoch`); `000080` to `000088`
do not touch them.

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
| `email` | `text` | no | none | unique `users_email_key`; CHECK `users_email_lower`: `email = lower(email)` (000090) | The address, always in lower case. Because the column can hold only the lower-case spelling and is unique over every row (deleted ones included), an address is unique ignoring case. The application lower-cases what it stores and every lookup lowers its parameter (see Rule 27). | "000001" (CHECK "000090") |
| `display_name` | `text` | no | none | none | The name shown on tickets and in the UI. | "000001" |
| `role` | `text` | no | none | CHECK `users_role_check`: `admin`, `staff` or `user` | The account's role. | "000001" |
| `password_hash` | `text` | no | `''` | none | A bcrypt hash. The empty string means the account has no password: it signs in through an identity provider, it is a service user, or it has not chosen one yet (`first_password_allowed`). | "000001" |
| `first_password_allowed` | `boolean` | no | `false` | CHECK `users_first_password_allowed_check`: only with an empty `password_hash`, no `saml_subject` or `oidc_subject`, and `service_account = false` | An imported account may set its first password through forgot password (#876). Only the CSV import sets it; every password write and SSO link write clears it. | "000099" |
| `mfa_secret` | `text` | no | `''` | none | The TOTP secret, sealed at rest by the start-up seal (see Security notes). | "000001" |
| `mfa_enabled` | `boolean` | no | `false` | none | Whether a TOTP factor is confirmed. | "000001" |
| `saml_subject` | `text` | no | `''` | partial unique index `users_saml_subject_idx` over live accounts | The SAML NameID that the account signs in with. | "000001" |
| `saml_provider` | `text` | no | `''` | in `users_saml_subject_idx` | The entity ID of the SAML provider the NameID came from. | "000095" |
| `created_at` | `timestamptz` | no | `now()` | none | When the row was made. | "000001" |
| `updated_at` | `timestamptz` | no | `now()` | none | Set on insert. Most later statements set it again; eight leave it alone (see Rule 29). | "000001" |
| `deleted_at` | `timestamptz` | yes | none | none | Soft delete. NULL means live. | "000001" |
| `disabled` | `boolean` | no | `false` | none | An administrator's suspension. The row still exists and can be enabled again. | "000010" |
| `oidc_subject` | `text` | no | `''` | partial unique index `users_oidc_subject_idx` where `oidc_subject <> ''` | The OIDC subject that the account signs in with. | "000015" (index "000017") |
| `oidc_provider` | `text` | no | `''` | in `users_oidc_subject_idx` | The issuer the OIDC subject came from. | "000095" |
| `mfa_failed_attempts` | `integer` | no | `0` | none | Failed TOTP attempts in the current window. | "000018" |
| `mfa_locked_until` | `timestamptz` | yes | none | none | The time until which TOTP is refused. NULL means no lock. | "000018" |
| `mfa_lock_count` | `integer` | no | `0` | none | Locks since the last accepted code or reset; sets how long the next one lasts. | "000094" |
| `service_account` | `boolean` | no | `false` | CHECK `users_service_account_inert` | True for the user an OAuth client acts as. | "000041" |
| `email_notify_assigned` | `boolean` | no | `true` | none | Staff email: a ticket is assigned to me. | "000042" |
| `email_notify_activity` | `boolean` | no | `true` | none | Staff email: a requester replies on a ticket assigned to me. | "000042" |
| `email_notify_group` | `boolean` | no | `true` | none | Staff email: a ticket is assigned to a group I belong to. | "000042" |
| `must_change_password` | `boolean` | no | `false` | none | Set by the server console's unlock command, by an administrator's password reset (`AdminSetPassword`) and by an emailed temporary password (`SetTemporaryPassword`), because someone other than the person knows it. The next sign-in may only change the password. Cleared by the owner's own password change and by the emailed reset link. (src: backend/queries/users.sql:816) | "000045" |
| `temporary_password_expires_at` | `timestamptz` | yes | none | CHECK `users_temporary_password_check`: only with a non-empty `password_hash` and `must_change_password` | When an emailed temporary password stops signing in (#876). Set by `SetTemporaryPassword`; cleared by every other password write, not by the rehash. Changing the address while it is set clears the password too and queues a new one (`RevokeTemporaryPassword`). | "000102" |
| `email_notify_sla` | `boolean` | no | `true` | none | Staff email about SLA breaches and at-risk tickets. | "000067" |
| `theme` | `text` | no | `'device'` | CHECK `users_theme_valid`: `light`, `dark` or `device` | The person's appearance choice. | "000071" |
| `session_epoch` | `bigint` | no | `0` | none | The account's security epoch. A recovery adds one. Internal, never sent to a client. | "000076" |
| `totp_last_step` | `bigint` | yes | none | none | The TOTP time step of the last code the account accepted, so a code is accepted once: a code whose step is at or before this one is refused. NULL means no code has been accepted for the current secret. Written by the statement that accepts a code (`AcceptTOTPStep`) and by the two enrolment writes (`SetUserMFA`, `SetFirstUserMFA`, with the step of the confirming code); set to NULL by `ClearFactors`. (src: backend/queries/users.sql:860) (src: backend/internal/database/migrations/000077_totp_last_step.up.sql:7) | "000077" |
| `domain_exempt` | `boolean` | no | `false` | CHECK `users_domain_exempt_admin_only`: `NOT domain_exempt OR role = 'admin'` | An administrator's exemption from the allowed-domain list at single sign-on. Only an administrator can hold it, and only another administrator sets it (`SetDomainExemption`, audited). The migration set it true on every administrator row that existed at upgrade, disabled and deleted ones included, and a fresh install exempts nobody (the first administrator, made at `/setup`, takes the default). A demotion clears it in the same statement (`SetUserRoleUnlessLastAdmin`), and `CreateUser` does not name the column. Never sent on its own (`User.DomainExempt` is tagged `json:"-"`). (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:17) (src: backend/queries/users.sql:545) (src: backend/internal/domain/user/user.go#User.DomainExempt) | "000089" |
| `mfa_fp` | `text` | no | `''` | CHECK `users_mfa_fp_matches_secret`: `(mfa_secret = '') = (mfa_fp = '')` | The first 16 hex characters of the SHA-256 of the plaintext TOTP secret, kept beside the sealed secret so a session can compare factors. The writers compute it in Go (`auth.TOTPFingerprint`) and write it in the statement that writes the secret. Empty when there is no secret. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:18) (src: backend/internal/domain/auth/session.go#TOTPFingerprint) | "000078" |

- **Primary key**: `id` (`users_pkey`).
- **Indexes**: `users_email_key` (unique on `email`); `users_oidc_subject_idx` (unique on `(oidc_provider, oidc_subject)`, partial, `oidc_subject <> ''`, so two accounts cannot hold one subject of one provider); `users_saml_subject_idx` (unique on `(saml_provider, saml_subject)`, partial, `saml_subject <> '' AND deleted_at IS NULL`: one live account per NameID of a provider; a deleted account may keep one). Migration `000095` added the provider to both. The `000001` index `users_email_idx` was dropped by `000021` because the unique constraint already indexes `email`. (src: backend/internal/database/migrations/000001_init.up.sql:12) (src: backend/internal/database/migrations/000001_init.up.sql:25) (src: backend/internal/database/migrations/000017_oidc_subject_unique.up.sql:4) (src: backend/internal/database/migrations/000021_search_indexes.up.sql:40)
- **Foreign keys owned**: none.
- **Foreign keys that point here**: 18, fifteen from other groups and three from this one (the ON DELETE action is what the database does on a hard delete, which the application never runs):
  - `group_members.user_id`, CASCADE (see [[data-catalogue-and-groups]]). (src: backend/internal/database/migrations/000001_init.up.sql:66)
  - `tickets.assignee_user_id` and `tickets.reporter_user_id`, SET NULL (see [[data-tickets]]). (src: backend/internal/database/migrations/000001_init.up.sql:119)
  - `ticket_replies.author_id`, SET NULL (see [[data-tickets]]). (src: backend/internal/database/migrations/000001_init.up.sql:164)
  - `audit_log.actor_id`, SET NULL (see [[data-audit]]). (src: backend/internal/database/migrations/000001_init.up.sql:217)
  - `api_keys.user_id`, CASCADE; `api_keys.created_by`, SET NULL (see [[data-credentials]]). (src: backend/internal/database/migrations/000001_init.up.sql:266) (src: backend/internal/database/migrations/000050_api_keys_created_by.up.sql:15)
  - `oauth_clients.user_id`, RESTRICT (see [[data-credentials]]). (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:43)
  - `ticket_followers.user_id`, CASCADE (see [[data-tickets]]). (src: backend/internal/database/migrations/000046_ticket_followers.up.sql:11)
  - `ticket_ccs.user_id`, CASCADE, and `ticket_ccs.added_by_user_id`, SET NULL (see [[copy-recipients]]). (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:9) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:17)
  - `ticket_status_history.changed_by_user_id`, NO ACTION (see [[data-tickets]]). (src: backend/internal/database/migrations/000008_ticket_status_history.up.sql:6)
  - `email_template_overrides.updated_by`, SET NULL (see [[data-notifications]]). (src: backend/internal/database/migrations/000057_email_template_overrides.up.sql:20)
  - `oauth_grants.user_id` and `oauth_authorization_requests.user_id`, CASCADE (see [[data-mcp-connections]]). (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:27) (src: backend/internal/database/migrations/000076_mcp_connections.up.sql:67)
  - `sessions.user_id`, `webauthn_credentials.user_id` and `password_reset_tokens.user_id`, CASCADE (see below).
- **CHECK constraints**:
  - `users_role_check`: `role` is one of `admin`, `staff`, `user`. (src: backend/internal/database/migrations/000001_init.up.sql:14)
  - `users_mfa_fp_matches_secret`: a TOTP secret and its fingerprint are both set or both empty, so a clear that forgets the fingerprint fails. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:23)
  - `users_service_account_inert`: `NOT service_account OR (role <> 'admin' AND password_hash = '' AND mfa_secret = '' AND mfa_enabled = false AND saml_subject = '' AND oidc_subject = '')`. A service user is never an administrator and holds nothing that would let anybody sign in as it. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (test: backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin)
  - `users_theme_valid`: `theme` is one of `light`, `dark`, `device`. (src: backend/internal/database/migrations/000071_user_theme.up.sql:15)
  - `users_domain_exempt_admin_only`: `NOT domain_exempt OR role = 'admin'`. Added by `000089` after the column and its backfill, so the constraint is created on rows that already satisfy it. (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:19) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestDomainExemptCheck)
  - `users_email_lower`: `email = lower(email)`. Added by `000090` last, after the twin check, the retirement of deleted twins and the lower-casing of every other row. Its down file drops only this rule: the addresses stay lower case and the original spellings are not kept. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (src: backend/internal/database/migrations/000090_email_lower_case.down.sql:6) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_SchemaRefusesAMixedCaseAddress) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_DownDropsOnlyTheRule)
- **Triggers**: none.
- **Data-repair and data migrations that touched this table**:
  - `000041` inserted one service user per existing OAuth client, named after the client, with the address `oauth-<oauth_clients.id>@service-account.invalid` (the row UUID, not the public `client_id`). (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:26)
  - `000078` backfills `mfa_fp` on every row with a TOTP secret, from the plaintext secret, as `left(encode(sha256(convert_to(mfa_secret,'UTF8')),'hex'),16)`, and leaves `updated_at` alone. Its comment calls this "the expression sessions.sql has always used"; at the pinned commit `GetSession` no longer computes it and reads `mfa_fp` instead. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:19) (src: backend/queries/sessions.sql:51)
  - `000089` sets `domain_exempt` true on every row with role `admin`, deleted and disabled ones included, so an administrator who signs in only through single sign-on with an address outside the allowed-domain list is not locked out by the upgrade. It runs only the UPDATE on rows that exist, so a fresh install (no users at migration time) exempts nobody. (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:18) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestMigration000089_ExemptsExistingAdministrators)
  - `000090` first stops, with nothing changed, when two live accounts (disabled ones count as live) hold one address in other capitals: the operator runs `server email-twins` to list them and decides which survives. The same check runs in Go before golang-migrate marks anything (`database.migrateReport`), so the usual refusal leaves the schema at its version and not dirty. Then every deleted row that shares its address (ignoring case) with another row gives it up: its address becomes `deleted-<id>@invalid` and both subjects are cleared, keeping its id; the row that keeps the address is the first by this order: live, then the exactly lower-case spelling, then a row SAML did not create, then the oldest, then the lower id. It writes one `email_released` audit entry per retired row (see [[data-audit]]). Then every other address is lower-cased, without touching `updated_at` and with no audit entry. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:29) (src: backend/internal/database/migrate.go#migrateReport) (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RetiresDeletedTwinsAndAuditsEach) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_LowerCasesLegacyAddresses)
  - `000052`, `000053`, `000067`, `000072` and `000082` read `users` to decide what to do; they do not change user rows. `000072` deletes API keys of deleted, disabled and requester-role (`role = 'user'`) owners. (src: backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql:19)
- **Queries**: `backend/queries/users.sql` (66 named queries, for example `CreateUser`, `SetUserPasswordHash`, `DisableUserUnlessLastAdmin`, `SetUserRoleUnlessLastAdmin`, `ClaimMFAAttempt`, `AdoptUserByOIDCSubject`, `ReleaseDeletedUserEmail`, `AcceptTOTPStep`). Added in 1.3.0 (S1, and #721 for `LockUserForCredentialWrite`) are `BumpSessionEpoch` (the owner's sign-out-others box), `LockUserForCredentialWrite` (the lock for credential writes) and `CountFactorHoldersByRole` (the settings count). Added for single sign-on and the domain exemption are `SetDomainExemption` (the exemption flag, live administrators only), `LinkLocalUserToSAMLSubject` (the first SAML sign-in binds a local account), `RelinkSAMLSubjectFrom` (an administrator's confirmed relink, a compare-and-swap on the old subject that also refuses a subject another account holds), `ClearSSOBinding` (clears both subjects of a live account, refusing an administrator with no password, and says which subjects were there) and `ReleaseDeletedOIDCSubject` (retires the deleted holder of an OIDC subject). `LiveUserHoldsEmail` no longer exists: `000090` made the unique index answer it. (src: backend/queries/users.sql:545) (src: backend/queries/users.sql:1044) (src: backend/queries/users.sql:1021) (src: backend/queries/users.sql:1068) (src: backend/queries/users.sql:1119) Also `backend/queries/setup.sql#AnyUserExists`, `backend/queries/auth.sql#CreateOAuthClient` (inserts a service user) and `#DeleteOAuthClient` (soft-deletes it), `backend/queries/password_reset.sql#RedeemPasswordResetToken` and `backend/queries/webauthn.sql#RemoveUserPasskey` (both change `users` in the same statement), and `backend/queries/oauth_connections.sql#EndSessionsOfUser`.
- **Store packages**: `backend/internal/database/userstore` (`Store`) for almost every write; `setupstore` writes the first administrator; `authstore` creates and retires service users; `passwordresetstore` writes through `RedeemPasswordResetToken`, which also changes `users`; `webauthnstore` takes the account's row lock (`LockUserForFactorWrite`) before it writes a passkey. `RemoveUserPasskey`, which also moves the epoch, runs from `userstore`.
- **Used by**: [[users-and-user-management]], [[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]], [[passkey-required-roles]], [[saml]], [[oidc]], [[self-service-signup]], [[idp-lockout-guard]], [[data-tickets]], [[data-catalogue-and-groups]], [[data-credentials]], [[data-mcp-connections]], [[data-audit]], [[data-notifications]].

### users: lifecycle

- **Created** by five paths. The setup wizard writes the first administrator (`setupstore`, `Store.Run`), in the same transaction as the first category and the setup settings. A self-service signup writes a `user`-role account when its link is verified (`registration/service.go#Service.Verify`). An administrator creates an account (`user.Service.CreateByAdmin`). An OAuth client creates its service user with the client (`auth.sql#CreateOAuthClient`). A first SAML or OIDC sign-in can create an account too (`user.Service.upsertSAMLOnce`, `user.Service.UpsertOIDCUser`).
- **Changed** by the statements listed in [[users-and-user-management]] and in the factor and sign-in chapters. A recovery statement that ends the account's sessions also moves `session_epoch` (see the Rules). The owner's factor changes end sessions by id under the account's row lock and move the epoch only when the sign-out-others box is ticked; Rule 15 names each one.
- **Soft deleted** by `users.sql#SoftDeleteUserUnlessLastAdmin`, which also revokes API keys and ends sessions and MCP connections, and by `auth.sql#DeleteOAuthClient` for a service user. Nothing in the application runs a `DELETE FROM users`. The only `DELETE FROM users` in the migrations is the `down` file of `000041`.
- **Address reuse**: when a new account needs the address of a deleted one, `users.sql#ReleaseDeletedUserEmail` rewrites the deleted row's address to `deleted-<id>@invalid` and clears its SAML and OIDC subjects. The OIDC subject is unique across every row, deleted rows included, so clearing it frees the subject for the new account. The row keeps its id, so tickets and audit entries that name it still resolve. The statement takes a `created_by` scope: empty (an administrator creating an account) frees any deleted row that holds the address; `saml` frees only a deleted row that holds a SAML subject and `oidc` only one that holds an OIDC subject, so a SAML or OIDC sign-in recreates a person its own provider created and a deleted local account keeps blocking the address. A deleted row that holds the OIDC subject being signed in with is freed whatever its address is. It lowers the address it is given and returns every id it freed, so each can be audited. `ReleaseDeletedOIDCSubject` does the same for the holder of an OIDC subject alone. (src: backend/queries/users.sql:1088) (src: backend/queries/users.sql:1119) (src: backend/internal/domain/user/federation.go#recreatesAfterDelete) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_OtherDeletedAccountsKeepTheirAddress)
- **Restored**: Nothing restores a deleted account: there is no query or store method for it.
- **Retention**: none. No job removes user rows.

### users: what the database enforces and what the application enforces

The database enforces: unique `email`, with the lower-case CHECK, so unique ignoring case over every row; unique `(oidc_provider, oidc_subject)` among non-empty subjects; the role list; the theme list; the service-user rule; the domain exemption only on an administrator; the TOTP secret and fingerprint pairing; not-null on every column.

The application enforces, and the database does not: ASCII bare addresses (`user.ValidateEmail`, which also lower-cases; the database then refuses any other spelling); the last-administrator guard (inside the statements `DisableUserUnlessLastAdmin`, `SoftDeleteUserUnlessLastAdmin` and `SetUserRoleUnlessLastAdmin`, not as a constraint); the password length rules; the bcrypt cost; the TOTP lockout; and the rule that a session loads only while the account's epoch equals its own.

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[email-case]] for how email addresses are stored and compared ignoring case.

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
- **Queries**: `backend/queries/sessions.sql` (`GetSession`, `UpsertSession`, `DeleteSession`, `DeleteExpiredSessions`, `SpendSAMLHandover`, `DeleteStaleSAMLHandovers`, and the S1 statements `ListSessionsOfUserForUpdate`, `DeleteSessionsByID` and `LockUserForKeyShare`). `GetSession` also returns the account's factor columns (`mfa_enabled`, `totp_fp`, `passkey_ids`) for the restricted check, and `DeleteSession` reports its row count. Also `users.sql`, `password_reset.sql`, `webauthn.sql` and `oauth_connections.sql` statements that delete or re-epoch sessions in the same transaction as a change. Store: `backend/internal/database/sessionstore` (`Store`).
- **Used by**: [[sessions-and-jwt]], [[mfa-totp]], [[passkeys]], [[saml]], [[oidc]], [[users-and-user-management]], [[credential-lifecycle]], [[fresh-proof-reauth]].

### sessions: lifecycle

- **Created or replaced**: when the request's session has no id yet, `sessionstore.go#Store.Save` makes a new id, writes the row with `UpsertSession` and sets the cookie. When the request's session already has an id, every write through the server's session writers (`server/handler_auth.go#Server.mintSession`) calls `sessionstore.go#Store.Rotate`, which replaces the row in one transaction: it takes the account's row `FOR KEY SHARE` (`LockUserForKeyShare`), deletes the old row by id, and inserts the new row under a new id. An id planted before login therefore never becomes the authenticated one. If the old row is already gone (a factor write or a recovery ended it while the request was in flight), or the account row no longer exists, the rotation writes nothing and the mint refuses with `errSessionEnded`, which `handleError` answers 401 `session_ended`. `startFreshSession` handles a change that has already ended the caller's own row: it deletes that row with `Store.Delete` and mints a new one. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Rotate) (src: backend/internal/server/respond.go#handleError)
- **Loaded**: `sessionstore.go#Store.New` reads the row with `GetSession`. No cookie, a cookie that does not decode or verify, and an id with no loadable row all give a fresh, empty session. A gob payload that does not decode also gives a fresh session. A read that fails for any other reason (a database fault) is returned as an error, not as a signed-out session. (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession)
- **Lifetime**: 7 days (`domain/auth/session.go#SessionLifetime`) from the sign-in for a session with a user. There is no idle timeout; a re-mint keeps the end (`SessionData.EndsAt`, which the load of a complete session takes from the row's `expires_at`). A session with no user lasts 10 minutes (`domain/auth/session.go#PreLoginWindow`). A half-signed-in session's row lasts to its `PendingUntil`, rounded up to whole seconds and at least one: 5 minutes when a code from an existing factor is owed (`domain/auth/session.go#MFACodeWindow`) and 15 minutes for a first enrolment (`domain/auth/session.go#MFAEnrolWindow`). `mintSession` sets these shorter lifetimes. The database computes `expires_at` from `clock_timestamp()` and caps it at `EndsAt`. `DeleteSession` does not count an expired row, so a session that ran out in flight cannot be re-minted. (src: backend/queries/sessions.sql:60)
- **Ended**: by `Store.Save` with a negative `MaxAge` (logout, and the cookie expiry after sign-out everywhere and after a cleanup that ended the caller), which deletes the row with `DeleteSession` and always sets an expired cookie, returning the delete's error after the cookie is set; by `Store.Delete` (the fresh start described above; it reports whether a row went); by the old-row delete inside `Store.Rotate`; by the statements that change an account (they delete the account's rows in the same statement; `ClearUnreadableMFA` and `BumpSessionEpoch` delete none and only move the epoch); by the owner's factor writes and the restricted-session cleanup, which delete the sessions they end by id (`DeleteSessionsByID`); by an epoch change that leaves a row behind (the row then never loads); and by expiry. (test: backend/internal/database/sessionstore/logout_fault_test.go#TestSave_ADeleteThatFailsStillClearsTheCookie) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_NegativeMaxAgeDeletesTheRow)
- **Expiry sweep**: `Store.DeleteExpired` runs every 5 minutes on its own ticker in `cmd/server/main.go#run` and deletes rows whose `expires_at` has passed, 5,000 at a time until a batch comes back short. A failed sweep is logged and waits for the next tick. An expired row is refused on read anyway: `GetSession` checks `expires_at > clock_timestamp()`. (src: backend/queries/sessions.sql:1) (src: backend/queries/sessions.sql:127)
- **Retention**: while the sweep succeeds, no row outlives `expires_at` by more than one sweep interval (one hour).

### sessions: the stored payload (gob)

The `data` column holds a gob encoding of a map. The map has one entry that matters, keyed by `auth.SessionDataKey` (`"session"`), whose value is an `auth.SessionData` (src: backend/internal/domain/auth/session.go#SessionData). While a SAML relink waits for an administrator's password, the same map carries a second string entry under the key `saml_relink`: the JSON of a `user.PendingSAMLRelink` (the account, the subject it held, the new NameID, the display name and a deadline `auth.SAMLRelinkWindow`, 25 minutes, after the prompt). It is a map key of its own and not a `SessionData` field, so it survives every re-mint of the session, and the confirm route (`POST /api/v1/auth/saml/relink`) deletes it before it decides, whatever the outcome. (src: backend/internal/server/handler_saml_relink.go#samlRelinkKey) (src: backend/internal/domain/auth/session.go#SAMLRelinkWindow) (src: backend/internal/domain/user/federation.go#PendingSAMLRelink) (test: backend/internal/domain/user/relink_proof_internal_test.go#TestPendingSAMLRelinkExpired) `cmd/server/main.go#run` registers the type with `gob.Register`. Gob encodes only exported fields and omits zero values, so a field that was never set costs nothing and decodes as its zero value.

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
| `ProvedWith` | `string` | The factor the holder last proved: `password`, `sso`, `totp:<fingerprint>` (the first 16 hex characters of the SHA-256 of the account's TOTP secret), `passkey:<credential id>`, or `none` once a proof is withdrawn. Empty for a session saved before the field existed, which is trusted at load. `auth.Restricted` never restricts a session on an account with no factor, a session that has not passed MFA, or a session whose `ProvedWith` is `sso`. Otherwise it restricts a session that proved no factor (`FactorVerified` false), and a session whose proof the account no longer holds (`auth.ProofLost`: `none`, an unknown value, a passkey that is gone, or a TOTP fingerprint that no longer matches); an empty value is not a lost proof (src: backend/internal/domain/auth/session.go#Restricted) (src: backend/internal/domain/auth/session.go#ProofLost) (src: backend/internal/domain/auth/session.go#TOTPFingerprint). |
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
| `EndsAt` | `time.Time` | When the session ends whatever is done with it: 7 days after the sign-in. Zero before sign-in, and in a session saved before the field existed. |

Every field is in `auth.SessionData` (src: backend/internal/domain/auth/session.go#SessionData). The `Epoch` field is documented there as set by the session writers only (src: backend/internal/domain/auth/session.go#SessionData.Epoch). The payload is not encrypted by the store: `sessionstore.go#Store.Save` writes the gob bytes to the column as they are. The cookie carries only the id, signed and encrypted: production always passes a block key from `auth.DeriveSessionKeys`, and `sessionstore.New` encrypts only when one is given.

## webauthn_credentials

One row is one passkey or hardware security key that a person registered. A person may have several. The row holds verification material only: a leaked row does not let anybody sign in.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key `webauthn_credentials_pkey` | Row id. Used by the owner-scoped delete. | "000029" |
| `user_id` | `uuid` | no | none | foreign key to `users(id)`, ON DELETE CASCADE | The owner. | "000029" |
| `credential_id` | `bytea` | no | none | unique `webauthn_credentials_credential_id_key` | The authenticator's credential id, raw bytes. Unique across every account. | "000029" |
| `public_key` | `bytea` | no | none | none | The COSE-encoded public key. Verification material, not a secret. | "000029" |
| `sign_count` | `bigint` | no | `0` | none | The signature counter as of the last accepted assertion. The WebAuthn library compares each sign-in's counter with it: a counter at or below the stored one (except when both are zero) is refused as a suspected copy of the key (`webauthn.ErrCloneSuspected`, answered 401 `passkey_suspect`, which also ends the account's sessions and MCP connections), and the counter is not written then. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) (src: backend/internal/server/handler_passkeys.go#Server.refuseSuspectedClone) | "000029" |
| `transports` | `text[]` | no | `'{}'` | none | How the authenticator is reached: `usb`, `nfc`, `ble`, `internal`, `hybrid`. Sent back on sign-in. | "000029" |
| `aaguid` | `bytea` | yes | none | none | The authenticator model id. Loaded with the credential and handed to the WebAuthn library; no rule of the application uses it (the domain field's comment: "AAGUID names the authenticator model. Nothing reads it yet; it is free at registration and unrecoverable afterwards."). (src: backend/internal/domain/webauthn/credential.go#Credential.AAGUID) | "000029" |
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

- **Created** by `webauthnstore.go#Store.CreateFromSession` after the registration ceremony has been verified, in one transaction. It takes the account's row lock (`LockForFactorWrite`) and checks the caller's epoch: a stale session gets `webauthn.ErrSessionStale` and nothing is written. When the write is asked to be a first factor only, it refuses if the account already holds a factor (`webauthn.ErrAlreadyProtected`). It checks that the asking session is still live and not restricted (`userstore.CallerMayAddPasskey`), writes the key, and, when the account held no factor before, ends every other session that is not SSO and does not prove a factor the account holds (`userstore.EndOthersOnFirstFactor`). (src: backend/queries/users.sql:691) (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession)
- **Touched** after a successful sign-in by `TouchWebAuthnCredential`, off the sign-in path. It sets `last_used_at` and moves `sign_count` with `GREATEST(sign_count, $2)`, so a late write cannot put the counter back. A sign-in refused as a suspected clone does not touch the row. (src: backend/queries/webauthn.sql:33)
- **Deleted** on three paths. The owner's own removal (`user.Service.RemoveOwnPasskey`, called from `handler_passkeys.go`) runs in `userstore.RemoveOwnPasskey`, in one transaction under the account's row lock. It deletes the key with `DeleteWebAuthnCredential`, deletes the other sessions that are not SSO and no longer prove a factor the account holds, and keeps the caller's own session (or re-mints it as `none` when the caller proved this key and another factor remains; a caller saved before `ProvedWith` existed is treated the same way). When the removal leaves an MFA-required role with no factor and the caller did not sign in with SSO, the caller's row is replaced by a session that owes enrolment (`EnrolRequired`). (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) A passkey-required role may not remove its last passkey while TOTP remains: the removal is refused with `ErrLastPasskeyRequired`. It moves `users.session_epoch` (`BumpSessionEpoch`) and deletes every other session only when the sign-out-others box is ticked, and ends the MCP connections only when the apps box is ticked. An administrator's removal (`user.Service.AdminRemovePasskey`, `userstore.RemovePasskey`) runs `RemoveUserPasskey` with `end_sessions` and `end_connections` set: it deletes the key, every session of the account, moves the epoch and ends the MCP connections. `ClearFactors`, which removes every passkey of an account in a recovery, is the third path. `webauthnstore.Store.Delete` (scoped to the owner in the statement) has no caller outside tests.
- **Retention**: none. A passkey stays until someone removes it.

### webauthn_credentials: what the database enforces and what the application enforces

The database enforces that every credential id is unique across all accounts, that a credential belongs to an existing account, and that it is removed with the account. The application enforces that a credential is written only after attestation has been verified, that the first factor is written once (`accountHoldsAFactor`), and that the counter never goes down (in SQL, `GREATEST`).

## pending_registrations

One row is one self-service signup that is waiting for its address to be verified. The row exists before any account does. A repeat signup for the same address updates the same row, and it keeps the row's original id.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key `pending_registrations_pkey` | Row id. The application supplies it on insert. The queued verification event names this id (payload `pending_id`); the mail itself carries the token. | "000011" |
| `email` | `text` | no | none | unique index on `lower(email)` | The address that signed up. | "000011" |
| `display_name` | `text` | yes | none | none (was NOT NULL until "000033") | Unused. Cleared by `000033`; the column is still in the table. | "000011" |
| `password_hash` | `text` | yes | none | none (was NOT NULL until "000032") | Unused. Cleared by `000032`; the column is still in the table. | "000011" |
| `token` | `uuid` | yes | none (the default was dropped by "000073") | unique index `pending_registrations_token_idx` | The raw link token of a link mailed before 1.3.0. Written by nothing now, except that a repeat signup sets it to NULL. Read only on a row with no `token_hash` (`GetPendingRegistrationByToken`, marked "DELETE AFTER 2027-01-31 with the token column"). (src: backend/queries/pending_registrations.sql:28) | "000011" |
| `expires_at` | `timestamptz` | no | none | none | The deadline, 24 hours after the signup. | "000011" |
| `created_at` | `timestamptz` | no | `now()` | none | When the signup was last made. | "000011" |
| `token_hash` | `text` | yes | none | partial unique index `pending_registrations_token_hash_idx` where `token_hash IS NOT NULL` | The SHA-256 (hex) of the current link token. | "000073" |

- **Primary key**: `id`.
- **Indexes**: `pending_registrations_email_idx` (unique on `lower(email)`, so one pending row per address whatever its case); `pending_registrations_token_idx` (unique on `token`; NULLs are distinct, so rows without a raw token do not collide); `pending_registrations_token_hash_idx` (unique, partial). (src: backend/internal/database/migrations/000011_pending_registrations.up.sql:11) (src: backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql:6)
- **Foreign keys**: none.
- **CHECK constraints**: none.
- **Triggers**: none.
- **Data-repair migrations**: `000032` and `000033` set `password_hash` and `display_name` to NULL on every row (src: backend/internal/database/migrations/000032_pending_registrations_no_password.up.sql:9) (src: backend/internal/database/migrations/000033_pending_registrations_no_display_name.up.sql:10). `000073` leaves the rows that have a raw UUID token in place and makes new rows store only a hash.
- **Queries**: `backend/queries/pending_registrations.sql` (`UpsertPendingRegistration`, `SetPendingRegistrationTokenHash`, `GetPendingRegistrationByTokenHash`, `GetPendingRegistrationByToken` for the legacy column, `DeletePendingRegistration`, `DeleteExpiredPendingRegistrations`, `GetPendingRegistrationByID`). Store: `backend/internal/database/registrationstore` (`Store`).
- **Used by**: [[self-service-signup]], [[data-notifications]] (the verification event names the row by id).

### pending_registrations: lifecycle

- **Created or refreshed** by `registrationstore.go#Store.Upsert` when someone signs up (`registration/service.go#Service.Register`). A repeat signup for the same address keeps the row and its `id`, sets a new expiry, and clears `token` and `token_hash`, so the older link stops working at once. (src: backend/queries/pending_registrations.sql:1)
- **Link made** when the verification mail is about to be sent: `registration/service.go#Service.SendVerification` re-reads the row, makes a random 32-byte token, and stores only its SHA-256 with `Store.SetTokenHash` (`SetPendingRegistrationTokenHash`, which writes only while `expires_at > now()`). A row that is gone or has expired, or whose address now has an account (deleted accounts included), gets no link and no mail. A failed send is returned for the outbox worker to retry, and the retry makes a new token. (src: backend/queries/pending_registrations.sql:18)
- **Deleted** when the link is used to create the account (`registration/service.go#Service.Verify`). The delete error is discarded (`_ = err`), so a failed delete leaves a row behind that the address's next signup replaces.
- **Expired rows are removed after a week.** The hourly housekeeping deletes rows whose `expires_at` passed more than 7 days ago (`DeleteExpiredPendingRegistrations`). Until then the row stays; `Verify` refuses it (`ErrTokenExpired`) and leaves it in place. (src: backend/cmd/server/main.go#run)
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
| `sent_to` | `text` | yes | none | none | The address the link was mailed to. An empty address is stored as NULL, and a NULL proves nothing when the link is spent. NULL also for every link sent before 000079. A spent link proves an address (used to convert copy entries, see [[copy-recipients]]) only when `sent_to` equals the account's address at the moment of the spend, ignoring case. When they differ, or `sent_to` is NULL, the link is refused. (src: backend/queries/password_reset.sql:9) (src: backend/internal/domain/passwordreset/service.go#provedAddress) | "000079" |
| `account_epoch` | `bigint` | no | `0` | none | The account's `users.session_epoch` when the link was issued. The link works only while the account still holds that number. Rows that existed at `000091` were given the account's epoch at upgrade. (Added by `000091_password_reset_epoch`.) | "000091" |

- **Primary key**: `user_id`.
- **Indexes**: the primary key and `password_reset_tokens_token_hash_key` (unique on `token_hash`, which the lookup uses). No other index.
- **Foreign keys owned**: `password_reset_tokens_user_id_fkey`, `user_id` references `users(id)`, ON DELETE CASCADE. (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:19)
- **CHECK constraints**: none. The schema does not check that `token_hash` is 64 hex characters.
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/password_reset.sql` (`IssuePasswordResetToken`, `RedeemPasswordResetToken`, `PasswordResetTokenIsLive`). Store: `backend/internal/database/passwordresetstore` (`Store`).
- **Used by**: [[local-auth-and-passwords]] (the section on forgot password), [[credential-lifecycle]].

### password_reset_tokens: lifecycle

- **Issued** by `IssuePasswordResetToken`, which inserts the row or replaces the row of the same account (a new `token_hash`, `expires_at`, `sent_to`, `account_epoch` and `created_at`). The database computes `expires_at` from `clock_timestamp()` plus the lifetime in seconds. It is written when the reset mail is sent, not when the request arrives, so the outbox never holds a token. No row is written for an unknown address, a disabled or deleted account, a non-administrator while `saml_enabled` is on, an account with no password, or an account whose mail budget is spent. (src: backend/queries/password_reset.sql:1) (src: backend/internal/domain/passwordreset/service.go#Service.Send)
- **Checked** by `PasswordResetTokenIsLive` before the password is hashed. The check reads the link only (the hash and the deadline), not the account.
- **Spent** by `RedeemPasswordResetToken`, which deletes the row in the same statement that changes the password (and clears `must_change_password`), moves the epoch, ends the sessions, and ends the MCP connections. An unexpired link's row is deleted whether or not the account can take the change, so a link for an account that was disabled, deleted or left without a password after the mail went out, or whose security epoch has moved since (`account_epoch`) or whose address is no longer `sent_to`, is spent and does nothing. An expired link matches nothing and is not deleted. (src: backend/queries/password_reset.sql:20) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent)
- **Expired rows are not removed.** The migration comment says there is at most one row per account and the next request replaces it. Nothing else sweeps it. (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:13)
- **Lifetime**: 30 minutes (`passwordreset.go#TokenTTL`).

## spent_saml_handovers

One row is a SAML item that has already been used once. The table is a replay guard: the first use inserts the row, and a second use finds it. It records two kinds of item through the same statement: a hand-over cookie, spent at `GET /api/v1/auth/saml/complete`, and (since #618) a SAML assertion, spent at the assertion consumer service (`POST /api/v1/auth/saml/acs`) after the library has validated it and before a session is made.

| Column | Type | Null | Default | Constraints | Meaning | Since migration |
|---|---|---|---|---|---|---|
| `token_hash` | `bytea` | no | none | primary key `spent_saml_handovers_pkey`; CHECK `octet_length(token_hash) = 32` | The SHA-256 of the spend key. For a hand-over cookie the key is the cookie's signed input (header and payload, not the signature). For an assertion it is `saml-assertion`, a NUL byte, the issuer, a NUL byte and the assertion id, a prefix no cookie input can produce. | "000035" |
| `spent_at` | `timestamptz` | no | `clock_timestamp()` | none | When the item was first used, from the database's clock. | "000035" |

- **Primary key**: `token_hash`, which decides the race: two concurrent uses cannot both insert.
- **Indexes**: `idx_spent_saml_handovers_spent_at` (btree on `spent_at`), for the purge. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:20)
- **Foreign keys**: none.
- **CHECK constraints**: `spent_saml_handovers_token_hash_check`, `octet_length(token_hash) = 32`. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:15)
- **Triggers**: none.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/sessions.sql#SpendSAMLHandover` (inserts with `ON CONFLICT DO NOTHING` and reports whether a row was written) and `#DeleteStaleSAMLHandovers` (deletes rows with `spent_at` older than one day). Store: `sessionstore.go#Store.SpendSAMLHandover`.
- **Used by**: [[saml]].

### spent_saml_handovers: lifecycle

- **Written** on the first use of a hand-over cookie at `/api/v1/auth/saml/complete`; a second use is redirected to `/login?error=sso_session_used`. The row is the hash of the cookie's signed input, not the cookie (`sessionstore.go#Store.SpendSAMLHandover`). (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete)
- **Written** also for every SAML assertion the library accepts (`samlAssertionSpender`). An assertion with an empty id, a second use, and a failed write are all refused as an invalid assertion, so a database outage fails closed. The write has its own 5-second timeout, because the library hands it no request context. (src: backend/internal/server/saml_assertion_spender.go#samlAssertionSpender.HandleAssertion) (test: backend/internal/server/saml_assertion_spender_test.go#TestSAMLAssertionSpender)
- **Purged** lazily: each call to `SpendSAMLHandover`, for either kind, first deletes rows older than one day. Nothing else writes this table, so the hourly sweep does not touch it.
- **Retention**: one day after the spend. The cookie itself lives 5 minutes (`auth.SAMLHandoverMaxAge`); the query comment explains the margin for clock differences between replicas. (src: backend/queries/sessions.sql:137)

## Rules

The schema enforces these (numbered and cited). Rules that only the application enforces are marked "application".

1. Every user id is a UUID. The column defaults to `gen_random_uuid()`, and `CreateUser` passes the id the application made. (src: backend/queries/users.sql:1) (src: backend/internal/database/migrations/000001_init.up.sql:11)
2. A user's email is unique over every row, and, because the column holds only lower case (rule 30), unique ignoring case. (src: backend/internal/database/migrations/000001_init.up.sql:12) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_UniqueIgnoringCaseOverDeletedRows)
3. The role is `admin`, `staff` or `user`, and nothing else. (src: backend/internal/database/migrations/000001_init.up.sql:14)
4. A service user holds no password, no TOTP secret, no SAML or OIDC subject and is not an administrator. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10) (spec: DESIGN.md, section "OAuth Clients and Service Users")
5. A user's OIDC subject is unique among non-empty values of one provider (migration `000095`), and a SAML or OIDC subject always has a provider (the CHECKs `users_saml_subject_has_provider` and `users_oidc_subject_has_provider`, migration `000097`). (src: backend/internal/database/migrations/000017_oidc_subject_unique.up.sql:4)
6. A session row belongs to at most one account, and deleting the account deletes its sessions. (src: backend/internal/database/migrations/000020_sessions.up.sql:20)
7. A passkey's credential id is unique across all accounts, and deleting its account deletes the passkey. (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:30) (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:16)
8. A spent SAML hand-over or SAML assertion is recorded once, by the hash of its spend key, and the hash is exactly 32 bytes. (src: backend/internal/database/migrations/000035_spent_saml_handovers.up.sql:15) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_ConcurrentSpendsExactlyOneWins)
9. An account has at most one live password reset link, because its row is keyed by the account. (src: backend/internal/database/migrations/000049_password_reset_tokens.up.sql:19)
10. A pending registration's address is unique ignoring case. (src: backend/internal/database/migrations/000011_pending_registrations.up.sql:11)
11. The theme is `light`, `dark` or `device`. (src: backend/internal/database/migrations/000071_user_theme.up.sql:15) (test: backend/internal/database/userstore/theme_test.go#TestTheme_DatabaseRefusesAnUnknownValue)
12. A session that has a `user_id` loads only when its account exists, is not deleted, is not disabled, is not a service user, and its `account_epoch` equals the account's `session_epoch`. A session with no `user_id` loads on the same expiry check (Edge case 4). The check is in one statement: `sessionstore` reads the row with `GetSession`, and `GetSession` joins `users`. A session that loads may be restricted (`CleanupOnly`, see the payload section); it still loads. (src: backend/queries/sessions.sql:1) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SoftDeletedUsersSessionDoesNotLoad)
13. A session row whose `expires_at` has passed does not load, even before the sweep removes it. (src: backend/queries/sessions.sql:1) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ExpiredRowDoesNotLoad)
14. The sessions `expires_at` is computed by the database from `clock_timestamp()`, and the application's clock is not used. (src: backend/queries/sessions.sql:60) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_LifetimeIsUnaffectedByTransactionAge)
15. Every recovery statement that ends an account's sessions also adds one to `users.session_epoch` in the same statement, so a session minted by a request that was already in flight carries an old epoch and never loads. Twelve statements move it: the password reset redeem (`RedeemPasswordResetToken`), the owner's password set (`SetUserPasswordHash`), the unlock (`UnlockUser`), the disable, the delete and the role change (the three `...UnlessLastAdmin` statements; the role change only when the role really changes), the at-rest adoption of an unreadable TOTP secret (`ClearUnreadableMFA`), the factor clear (`ClearFactors`), the administrator's password set (`AdminSetPassword`), the administrator's passkey removal (`RemoveUserPasskey` with `end_sessions`), `EndSessionsOfUser`, and the owner's sign-out-others box on a factor change (`BumpSessionEpoch`). All but two also delete the account's session rows in the same statement; `ClearUnreadableMFA` deletes none and lets the epoch end them, and after `BumpSessionEpoch` the store deletes the other sessions by id. Two session-ending paths do not move it. The owner's factor writes (`userstore.RemoveOwnPasskey`, `EndOthersOnFirstFactor`, `SetSessionMFA`) and the restricted-session cleanup (`EndRestrictedSessions`) delete the sessions they end by id under the account's row lock, and the epoch is left alone unless the sign-out-others box is ticked. A session deleted by id cannot be re-minted: `Store.Rotate` deletes the old row by id and writes nothing when that deletes no row. Its `FOR KEY SHARE` on the account waits for a factor write's `FOR UPDATE`; `EndRestrictedSessions` takes `FOR NO KEY UPDATE`, which does not block it, and there the session rows' own `FOR UPDATE` (`ListSessionsOfUserForUpdate`) orders the two. (spec: DESIGN.md, section "Restricted sessions and own factor changes") (src: backend/queries/users.sql:128) (src: backend/queries/users.sql:167) (src: backend/queries/users.sql:216) (src: backend/queries/users.sql:392) (src: backend/queries/users.sql:428) (src: backend/queries/users.sql:490) (src: backend/queries/users.sql:793) (src: backend/queries/users.sql:816) (src: backend/queries/users.sql:835) (src: backend/queries/password_reset.sql:51) (src: backend/queries/webauthn.sql:102) (src: backend/queries/oauth_connections.sql:233) (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards)
16. A disable, a delete and a role change refuse to leave the instance without an active administrator, and they check this and write in one statement. An active administrator is a row with role `admin`, not deleted and not disabled; the statement locks every such row `FOR UPDATE` in id order before it counts the others. A role change to `admin` skips the count. (src: backend/queries/users.sql:312) (src: backend/queries/users.sql:416) (src: backend/queries/users.sql:453) (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
17. Soft delete sets `deleted_at` and nothing removes the row. (src: backend/queries/users.sql:416)
18. A TOTP attempt is counted before the code is checked, in one update of the account's row, so concurrent attempts take numbers in order and the lock is decided by the count. (src: backend/queries/users.sql:883) (test: backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_HoldsTheBudgetUnderConcurrentAttempts)
19. The TOTP budget is five failed attempts, and a lock lasts 15 minutes, each further one twice as long, up to an hour (`mfa_lock_count`) (application). While the lock holds, more attempts keep counting and do not move the deadline; the first attempt after the lock has passed counts as one and clears the lock. A code accepted by `AcceptTOTPStep` sets both counts to zero and clears the lock. (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (src: backend/internal/domain/user/service.go#MFALockDuration) (src: backend/queries/users.sql:883) (test: backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway)
20. Passwords are hashed with bcrypt at cost 12 (application). A new password shorter than 8 bytes or longer than 72 bytes (Go `len`, so bytes, not characters) is refused wherever a password is set; sign-in does not apply the maximum (application). A hash made at a lower cost is re-hashed at cost 12 at the next sign-in (`RehashUserPassword`, written only while the row still holds the old hash). (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (src: backend/internal/domain/user/service.go#MinPasswordLength) (src: backend/internal/domain/user/service.go#MaxPasswordLength) (spec: DESIGN.md, section "Local Auth (Default)")
21. A session id is 32 random bytes from `crypto/rand`, encoded as unpadded base64url (application). (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID) (src: backend/internal/database/sessionstore/sessionstore.go#sessionIDBytes)
22. A reset or verification token is 32 random bytes, stored as the lower-case hex SHA-256 of its hex text (application). (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken)
23. A pending registration expires 24 hours after the signup (application). (src: backend/internal/domain/registration/registration.go#tokenTTL) (src: backend/internal/domain/registration/service.go#Service.Verify)
24. A reset link expires 30 minutes after it is issued (application). (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL)
25. A webauthn credential is written only after the account's row lock and the epoch check pass, for a session that is still live and not restricted, and a first factor is written once (application). (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) (test: backend/internal/database/userstore/first_factor_race_test.go#TestFirstFactor_FirstPasskeyIsWrittenAndTheNextGuardedOneRefused)
26. A sign counter only goes up in storage (`GREATEST`). (src: backend/queries/webauthn.sql:33)
27. A new or changed email address must be ASCII and a bare address (no display name, no quoted local part that needs its quotes), and is stored lower-cased (application). Every statement that looks an address up lowers its parameter (`GetUserByEmail`, `GetUserByEmailAnyState`, `EmailIsTaken`, `GetServiceAccountNameByEmail`, `ReleaseDeletedUserEmail`, the two link statements, `LookupRequesterByEmail`), so a caller that passes another spelling still finds the row and the lookup uses the unique index. (src: backend/internal/domain/user/user.go#ValidateEmail) (src: backend/queries/users.sql:30) (src: backend/queries/users.sql:991) (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_StoreLookupsLowerTheInput) (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_LookupsUseTheIndex)
28. A password reset is one statement: the link is spent and, when the account can take the change (live, enabled, not a service user, holding a password or allowed to choose a first one), the password changes, `must_change_password`, `first_password_allowed` and `temporary_password_expires_at` are cleared, the epoch moves, and the account's sessions and connections end. (src: backend/queries/password_reset.sql:20) (spec: DESIGN.md, section "Forgot password (#451)")
29. `updated_at` is set on insert, and most later statements that update `users` set it to `now()`. Seven statements leave it alone: `RehashUserPassword`, `SetUserMFASecret` (the start-up seal), `SetUserTheme` and `SetUserEmailPreferences` (the account itself did not change), `BumpSessionEpoch`, the epoch move in `RemoveUserPasskey`, and `EndSessionsOfUser`. (src: backend/queries/users.sql:182) (src: backend/queries/users.sql:201) (src: backend/queries/users.sql:256) (src: backend/queries/users.sql:263) (src: backend/queries/users.sql:830) (src: backend/queries/webauthn.sql:102) (src: backend/queries/oauth_connections.sql:233)
30. The database holds every address in lower case: the CHECK `users_email_lower` refuses any other spelling, whoever writes it. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_SchemaRefusesAMixedCaseAddress)
31. Only an administrator can hold the domain exemption: the CHECK `users_domain_exempt_admin_only` refuses it on any other role, so `SetUserRoleUnlessLastAdmin` clears it in the statement that changes the role, and `SetDomainExemption` matches only a live administrator and only a change of value. (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:19) (src: backend/queries/users.sql:490) (src: backend/queries/users.sql:545) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetUserRoleUnlessLastAdmin_DemotionClearsExemption) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetDomainExemption_OnlyALiveAdministrator)
32. A SAML or OIDC sign-in binds a new subject to an existing local account only when the account is a live, enabled person, is not an administrator, and holds no subject of either provider; the same rule is asked in Go (`user.linkRefusal`) to say which refusal applies, and again in the write (`LinkLocalUserToSAMLSubject`, `AdoptUserByOIDCSubject`), which also requires that the account still holds the address. A refusal for an administrator, a bound account or an account bound to the other provider is `ErrAccountLinkRefused` (the one answer for both providers); a disabled account is `ErrUserDisabled`; a service account or a deleted account is `ErrEmailTaken`. Linking writes the subject and the name and nothing else: password, MFA, passkeys, role and the security epoch stay, and no session ends. (src: backend/internal/domain/user/federation.go#linkRefusal) (src: backend/queries/users.sql:952) (src: backend/queries/users.sql:1044) (test: backend/internal/database/userstore/sso_link_writes_test.go#TestLinkWritesAskTheSameRules) (test: backend/internal/database/userstore/saml_link_local_test.go#TestSAMLSignIn_LocalAccountsThatAreNotLinked) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_LocalAccountsThatAreNotLinked)
33. `ClearFactors`, the statement an administrator's Reset MFA and the `reset-factors` command run, clears the TOTP failed-attempt count and lock together with the secret it removes, so a kept lock cannot refuse the re-enrolment that the reset exists for (S-34). `UnlockUser` is the other recovery statement that clears them; a correct code clears them too (`AcceptTOTPStep`, `ClearMFAFailures`). (src: backend/queries/users.sql:793) (src: backend/internal/database/userstore/userstore.go#Store.ClearFactors) (test: backend/internal/database/userstore/factors_test.go#TestClearFactors)

## Edge cases

1. A session row written while the account's epoch moved (the write waited for the account row) does not load afterwards. (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead)
2. The first second factor from a stale session changes nothing. (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_TheFirstSecondFactorFromAStaleSessionChangesNothing)
3. A service user's session never loads, even if one is written. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ServiceUsersSessionDoesNotLoad)
4. A session with no user loads, so the OIDC state can be read before anyone has signed in. The `SessionAuth` middleware then treats it as no session at all (it attaches no actor and carries on), so a route's own 401 answers and not a 403 "insufficient permissions" for an actor with no role. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SessionWithoutAUserSaves) (src: backend/internal/middleware/auth.go#SessionAuth)
5. A second use of a SAML hand-over finds the row and is refused; concurrent uses let exactly one through. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_FirstUseOnly) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_ConcurrentSpendsExactlyOneWins)
6. A hand-over row older than one day is purged on the next spend, and a newer one is kept. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_SpendSAMLHandover_PurgesOnlyPastRetention)
7. A deleted account still owns its address: `EmailIsTaken` counts every row, deleted ones included, so a signup for that address writes a pending row and queues the event like any other, but the service reports it as taken (`ErrAlreadyRegistered`, which the handler does not show: it answers 202 either way) and no verification mail is sent. (src: backend/queries/users.sql:44) (test: backend/internal/domain/registration/service_test.go#TestRegister_ADeletedAccountStillOwnsItsAddress)
8. An address that already has an account gets a pending row, is never mailed, and the response is the same as for a new address. (test: backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork)
9. A verification link whose display name is blank is refused, and the link still works. (test: backend/internal/domain/registration/service_test.go#TestVerify_RequiresADisplayName)
10. A link mailed before 1.3.0 (a raw UUID) is found in the legacy column, and only on a row without a hash. (test: backend/internal/domain/registration/service_test.go#TestLookup_ChoosesTheColumnByTheShapeOfTheToken)
11. A reset for an unknown address and for a known one does the same database work. (test: backend/internal/database/password_reset_timing_test.go#TestPasswordResetRequest_KnownAndUnknownAddressesDoTheSameDatabaseWork)
12. A reset link for an unknown token does no bcrypt work. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_UnknownTokenDoesNoBcrypt)
13. A reset link for an account that cannot take the change (disabled, deleted, a service user, or with no password and no permission to choose a first one) is refused, spent, and changes nothing: no password, no session ended, no audit entry. (test: backend/internal/database/passwordresetstore_test.go#TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_ADisabledOrDeletedAccountIsNotChanged) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_AnAccountWithNoPasswordIsNotChanged) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ALinkThatDoesNotWorkChangesNothing)
14. A first SAML sign-in for an address held by a live, enabled local staff or requester account with no subject binds that account (same id, the stored address, password, MFA and role unchanged, no session ended), also when the provider sends the address in other capitals or with spaces. The same sign-in for an address held by a local administrator is refused with `ErrAccountLinkRefused` and the account is untouched. (test: backend/internal/database/userstore/saml_link_local_test.go#TestSAMLSignIn_FirstSignInLinksALocalAccount) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_LocalAccountHoldingTheAddressIsNotRelinked)
    Refusals that write nothing: an administrator, a disabled account, a service account or a deleted account (`ErrEmailTaken`), an account bound to an OIDC identity, and an address the allowed-domain list does not admit (`ErrDomainNotAllowed`). (test: backend/internal/database/userstore/saml_link_local_test.go#TestSAMLSignIn_LocalAccountsThatAreNotLinked)
15. A deleted SAML-created account is replaced by a new account on the next sign-in, and the old row is tombstoned. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_DeletedSAMLAccountIsTombstonedAndRecreated)
16. An address the provider sends in other capitals is the same address: a live SAML-created row is relinked and not duplicated, a deleted SAML-created row gives up its address, a local administrator's row is still refused, and a deleted local account keeps blocking. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_AddressInOtherCapitalsIsTheSameAddress)
17. A repeat signup for an address that already has a pending row clears the earlier link, so the older link stops working at once. (test: backend/internal/server/handler_signup_token_test.go#TestSignup_RepeatInvalidatesOlderLink) (src: backend/queries/pending_registrations.sql:1)
18. A repeat signup for an address that already has a pending row keeps the row's original `id` and sets a new deadline. (src: backend/queries/pending_registrations.sql:1)

> [!question] No test pins this.

19. A reset link past its deadline does not work, changes no password and ends no session; the row stays. (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_AnExpiredLinkDoesNotWork)
20. A second reset request for the same account replaces the first link, which then does not work. (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_ANewLinkReplacesTheOldOne)
21. A session read that fails with a database fault is an error, not a fresh session; a cookie that does not verify, or an id with no row, is a fresh session. (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError) (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_ANotFoundRowIsStillAFreshSession)
22. A logout whose row delete fails still sends the expired cookie, and the store returns the delete's error. (test: backend/internal/database/sessionstore/logout_fault_test.go#TestSave_ADeleteThatFailsStillClearsTheCookie)
23. A passkey sign-in whose signature counter did not advance past the stored one is refused 401 `passkey_suspect`, ends every session of the account, writes `passkey_clone_suspected`, and leaves `sign_count` unchanged; a key that reports zero every time still signs in. (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_CounterThatDidNotAdvanceIsRefusedAndAudited) (test: backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_ZeroCounterForeverStillSignsIn)
24. A TOTP code whose time step is at or before `users.totp_last_step` is refused. (test: backend/internal/database/userstore/totp_step_test.go#TestAcceptTOTPStep_RefusesAStepAtOrBeforeTheLast)
25. A SAML-bound administrator who has a password and arrives with a new NameID is not relinked by the sign-in: nothing is written, the NameID is parked in the browser's session (`saml_relink`), and the browser is sent to the sign-in page. The relink is written only after that browser signs in locally as the same account, with the password (a session proved by single sign-on, or by nothing, is refused `saml_relink_needs_password`), through `RelinkSAMLSubjectFrom`, which swaps only while the account still holds the subject it held at the prompt. A prompt that went stale answers 409 `saml_relink_not_pending`; another account answers 403 `saml_relink_wrong_account`. (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestSAMLSignIn_AdminWithPasswordRelinkNeedsLocalProof) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestRelinkSAMLSubjectFrom) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink) (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink)
26. An OIDC sign-in for the person of a deleted OIDC-created account makes a new account, retiring the old row's address and subject; a deleted local account or a deleted account only SAML created keeps its address and the sign-in is refused. (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_OtherDeletedAccountsKeepTheirAddress)
27. Clearing an account's SSO binding clears both subjects, says which were there, and writes nothing else (no role, password, factor, session or epoch change); it refuses an administrator who has no password, because the binding is their only way in. (src: backend/queries/users.sql:1068) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (test: backend/internal/server/sso_oidc_decisions_test.go#TestAdminClearsAnSSOBinding)

## Flows

Session row states, drawn from the store and the statements that change it. The states are rows and their conditions, not handler steps.

```mermaid
stateDiagram-v2
    [*] --> Written : Store.Save upserts the row (user_id and account_epoch set)
    Written --> Loads : GetSession finds it, unexpired, account live and epoch equal
    Loads --> Written : a save rewrites the payload and expires_at
    Written --> Refused : account disabled, deleted or a service user, or account_epoch differs from session_epoch
    Written --> Expired : expires_at passes
    Loads --> Loads : each load recomputes CleanupOnly from the account's factors
    Written --> Deleted : logout, rotation (Store.Rotate), a factor write that ends the session by id, or a statement that ends the sessions
    Refused --> Deleted : a statement or store call that deletes the account's rows
    Refused --> Expired : expires_at passes
    Expired --> Deleted : the DeleteExpired sweep, every 5 minutes
    Deleted --> [*]
```

Caption: the states of one `sessions` row; a refused row that is not deleted stays until the sweep after its expiry. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/queries/sessions.sql:1) (src: backend/queries/sessions.sql:127)

Password reset token states for one account.

```mermaid
stateDiagram-v2
    [*] --> Live : IssuePasswordResetToken inserts the row
    Live --> Live : another request replaces token_hash and expires_at
    Live --> Spent : RedeemPasswordResetToken deletes the row, and changes the password only if the account can take it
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
    Pending --> Expired : expires_at passes, and the sweep deletes the row a week later
    Linked --> Expired : expires_at passes, and no sweep removes the row
    Expired --> Pending : a repeat signup refreshes expires_at and keeps the id
    Verified --> [*]
```

Caption: the states of one `pending_registrations` row. (src: backend/queries/pending_registrations.sql:1) (src: backend/queries/pending_registrations.sql:18) (src: backend/internal/domain/registration/service.go#Service.Verify)

## Security notes

- **Session ids are bearer tokens stored as they are.** `sessions.id` holds the session id itself, not a hash. The store looks up only an id that arrives in a cookie signed with the hash key and encrypted with the block key, both derived from `SESSION_SECRET`. So a reader of the table who also holds `SESSION_SECRET` can build a cookie for any id that is still unexpired and whose account is live; the table alone is not enough. (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID) (src: backend/internal/database/sessionstore/sessionstore.go#New) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)
- **The session payload is not encrypted.** The gob bytes in `sessions.data` include `PendingMFASecret`, a TOTP secret not yet confirmed, and `PendingPasskey`. `Store.Save` writes the bytes as they are, and the at-rest seal (`atrest`) does not cover `sessions.data`. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)
- **TOTP secrets are sealed at rest.** The user store seals every secret it writes, with the account id in the associated data (`users.mfa_secret/<id>`), and refuses to write a secret when no key is loaded. `users.mfa_secret` is also one of the locations the start-up seal covers, so a plaintext secret left from before is sealed when the server starts. A stored value that does not open reads as no secret, so a code check fails closed. The session check reads the fingerprint `users.mfa_fp` (returned as `totp_fp` by `GetSession`), not the secret. The domain type keeps the secret out of its JSON (`user.go#User`, field `MFASecret` is tagged `json:"-"`). (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (src: backend/internal/database/userstore/totp_seal.go#revealMFA) (src: backend/internal/database/atreststore/open.go#usersLocations) (src: backend/queries/sessions.sql:51)
- **Reset and verification tokens are stored as SHA-256 hashes.** The raw token exists only in the mail. There is no salt. The one exception is `pending_registrations.token`, which still holds the raw UUID of a verification link mailed before 1.3.0. (src: backend/internal/domain/auth/apikey.go#HashToken) (spec: DESIGN.md, section "Forgot password (#451)")
- **The domain type keeps password hashes and federated subjects out of its JSON.** `user.go#User` tags `PasswordHash`, `MFASecret`, `SAMLSubject`, `OIDCSubject`, `DeletedAt` and `SessionEpoch` with `json:"-"`. The `SessionEpoch` field is documented as "Internal; never sent." (src: backend/internal/domain/user/user.go#User)
- **Disabled and deleted accounts lose their sessions in the same statement that changes them.** `DisableUserUnlessLastAdmin` deletes the account's sessions and connections in one statement, and the join in `GetSession` refuses a disabled or deleted account even if a row survived. (src: backend/queries/sessions.sql:1)
- **The role comes from the database, not from the cookie.** A session that was minted with an old role gets the current role on each load. `CleanupOnly` is recomputed the same way from the account's factors. (src: backend/internal/database/sessionstore/sessionstore.go#Store.New)
- **Recovery statements end MCP connections too.** The password reset redeem, the unlock, the disable, the delete, the role change, the MFA clear, the factor clear, the administrator's password set and the administrator's passkey removal delete the account's MCP connections and unspent approvals in the same statement; see [[data-mcp-connections]]. The owner's own password change and factor changes end them only when the apps box is ticked, and `ClearUnreadableMFA` ends none. (src: backend/queries/users.sql:312) (src: backend/queries/password_reset.sql:20) (src: backend/queries/users.sql:211)
- **Passkeys are verification material.** Losing `webauthn_credentials` does not let anybody sign in: the rows hold public keys. (src: backend/internal/database/migrations/000029_webauthn_credentials.up.sql:32)

Session ids are stored unhashed (`sessions.id`), while the other tokens in this group are stored as SHA-256 hashes. The cookie carries only the id, signed with the hash key and encrypted with the block key (`sessionstore.go#New`). The payload in the row is not encrypted.

## Tests that pin it

- `backend/internal/database/service_account_migration_test.go#TestUsersServiceAccountInert_RefusesAWayInOrAdmin`: the service-user CHECK.
- `backend/internal/database/service_account_migration_test.go#TestMigration000041_BackfillsAServiceUserPerClient`: the `000041` backfill.
- `backend/internal/database/migration_000073_pending_registration_token_hash_test.go#TestMigration073_TokenHash`: the hashed link column.
- `backend/internal/database/migration_000076_mcp_connections_test.go#TestMigration076_MCPConnections`: the epoch columns.
- `backend/internal/database/migration_000071_user_theme_test.go#TestMigrationTheme_UserTheme`, `backend/internal/database/migration_000077_totp_last_step_test.go#TestMigration077_TOTPLastStep`, `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_BackfillsFingerprintOverPlaintext`: the theme, last-step and fingerprint columns.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_DisabledUsersSessionDoesNotLoad`, `#TestStore_SoftDeletedUsersSessionDoesNotLoad`, `#TestStore_ServiceUsersSessionDoesNotLoad`, `#TestStore_ExpiredSessionDoesNotLoadInsideALongTransaction`, `#TestStore_DeleteExpired`, `#TestStore_NegativeMaxAgeDeletesTheRow`.
- `backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError`, `#TestNew_ANotFoundRowIsStillAFreshSession`; `backend/internal/database/sessionstore/logout_fault_test.go#TestSave_ADeleteThatFailsStillClearsTheCookie`; `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession`.
- `backend/internal/database/passwordresetstore_test.go`: `TestPasswordResetStore_RedeemSetsThePasswordAndEndsEverySession`, `TestPasswordResetStore_ALinkWorksOnce`, `TestPasswordResetStore_ANewLinkReplacesTheOldOne`, `TestPasswordResetStore_AnExpiredLinkDoesNotWork`, `TestPasswordResetStore_ADisabledOrDeletedAccountIsNotChanged`, `TestPasswordResetStore_AnAccountWithNoPasswordIsNotChanged`, `TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent`, `TestRedeem_ReturnsTheAddressMailedAndTheCurrentOne`.
- `backend/internal/server/passkey_clone_test.go#TestPasskeySignIn_CounterThatDidNotAdvanceIsRefusedAndAudited`, `#TestPasskeySignIn_ZeroCounterForeverStillSignsIn`.
- `backend/internal/server/saml_assertion_spender_test.go#TestSAMLAssertionSpender`.
- `backend/internal/database/userstore/totp_step_test.go#TestAcceptTOTPStep_RefusesAStepAtOrBeforeTheLast`, `#TestAcceptTOTPStep_OnlyOneOfTwoConcurrentAcceptsWins`, `#TestClearFactors_ForgetsTheLastTOTPStep`; `backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway`.
- `backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals`; `backend/internal/database/userstore/theme_test.go#TestTheme_DatabaseRefusesAnUnknownValue`.
- `backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead`, `#TestEpoch_ASessionFromBeforeADisableOrDeleteStaysDeadAfterwards`, `#TestAdminPasswordReset_ASessionEndThatFailsChangesNothing`.
- `backend/internal/database/userstore/service_account_test.go#TestServiceUser_LoginLookupsDoNotSeeIt`, `#TestServiceUser_WritesThatGiveAWayInAreRefused`.
- `backend/internal/database/userstore/factors_test.go#TestClearFactors`.
- `backend/internal/database/userstore/factor_change_test.go`: `TestRemoveOwnPasskey_StaleEpochChangesNothing`, `TestRemoveOwnPasskey_OtherSessionsBoxBumpsEpochAndEndsOthers`, `TestOwnFactorWrite_LeavesNoOtherSessionRestricted`, `TestSetSessionMFA_FirstFactor_EndsEveryOtherUnprovenSessionKeepsSSO`, `TestEndRestrictedSessions_EndsWhatIsRestrictedOnly`.
- `backend/internal/database/userstore/first_factor_race_test.go#TestFirstFactor_FirstPasskeyIsWrittenAndTheNextGuardedOneRefused`.
- `backend/internal/database/userstore/factor_holders_test.go#TestFactorHoldersByRole`.
- `backend/internal/database/sessionstore/rotate_test.go#TestRotate_ReplacesTheRowAndTheOldIdStopsLoading`, `#TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow`.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_CleanupOnlyIsComputedAtLoad`, `#TestStore_StoredCleanupOnlyIsOverwritten`.
- `backend/internal/domain/auth/restricted_test.go#TestRestricted`, `#TestProofLost`.
- `backend/internal/database/userstore/narrow_writes_test.go#TestNarrowWrites_TouchOnlyWhatTheyName`.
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
- [x] Data-repair migrations explained (`000032`, `000033`, `000041`, `000078`)
- [x] Query files and store packages named
- [x] Chapters that use each table linked
- [x] Diagram matches the foreign keys
- [x] The session payload fields listed (`auth.SessionData`) and the two epoch columns explained
- [x] `pending_registrations` sweep: stated in its lifecycle

## Open questions

> [!question] DESIGN.md, section "Notifications (v1)", says: "`pending_registrations.password_hash` and `display_name` are no longer written and are dropped in a later migration." In the code, no statement writes either column, and both stay in the table as nullable columns, set to NULL on every existing row by `000032` and `000033`; no migration up to `000090` drops them. (spec: DESIGN.md, section "Notifications (v1)") (src: backend/queries/pending_registrations.sql:9) (src: backend/internal/database/migrations/000033_pending_registrations_no_display_name.up.sql:10) (src: backend/internal/database/migrations/000032_pending_registrations_no_password.up.sql:9)

`webauthnstore.Store.Delete` has no caller outside tests; the owner's passkey removal calls the `DeleteWebAuthnCredential` query through `userstore.RemoveOwnPasskey`.
