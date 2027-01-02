---
title: "Data model: instance and miscellaneous tables"
type: table-group
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000001_init.up.sql
  - backend/internal/database/migrations/000002_saml_settings.up.sql
  - backend/internal/database/migrations/000003_site_settings.up.sql
  - backend/internal/database/migrations/000012_canned_responses.up.sql
  - backend/internal/database/migrations/000013_type_category_consistency.up.sql
  - backend/internal/database/migrations/000016_oidc_settings.up.sql
  - backend/internal/database/migrations/000022_guest_access_tokens.up.sql
  - backend/internal/database/migrations/000036_instance_secrets.up.sql
  - backend/internal/database/migrations/000044_password_rehash_started.up.sql
  - backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql
  - backend/internal/database/migrations/000063_rate_limit_counters.up.sql
  - backend/internal/database/migrations/000066_passkey_required_roles.up.sql
  - backend/internal/database/migrations/000067_sla_alerts.up.sql
  - backend/internal/database/migrations/000070_site_icon.up.sql
  - backend/internal/database/migrations/000078_secrets_at_rest.up.sql
  - backend/internal/database/migrations/000079_ticket_ccs.up.sql
  - backend/internal/database/migrations/000080_retired_beta_keys.up.sql
  - backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql
  - backend/queries/settings.sql
  - backend/queries/instance_secrets.sql
  - backend/queries/site_icon.sql
  - backend/queries/rate_limit.sql
  - backend/queries/canned_responses.sql
  - backend/queries/guest_tokens.sql
  - backend/queries/secret_key_check.sql
  - backend/internal/database/adminstore/**
  - backend/internal/database/secretstore.go
  - backend/internal/database/siteiconstore/**
  - backend/internal/database/atreststore/**
  - backend/internal/database/ratelimitstore/**
  - backend/internal/database/cannedresponsestore/**
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/auth/jwtsecret.go
  - backend/internal/domain/siteicon/**
  - backend/internal/domain/plugin/**
  - backend/internal/domain/cannedresponse/**
  - backend/internal/domain/ticket/guesttoken.go
  - backend/internal/ratelimit/ratelimit.go
  - backend/cmd/server/jwtsecret.go
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
  - "Authentication Methods"
  - "Icon and home screen (#708)"
  - "Rate limits (#621)"
  - "Plugin Infrastructure (v2)"
  - "Canned Responses"
  - "Closed is terminal and read-only"
  - "Secrets at rest (1.3.0)"
migrations: ["000001", "000002", "000003", "000012", "000013", "000016", "000022", "000036", "000044", "000052", "000063", "000066", "000067", "000070", "000078", "000079", "000080", "000082"]
openapi_tags: []
aliases: [settings table, instance secrets, rate limit counters, site icon table, guest access tokens]
---
# Data model: instance and miscellaneous tables

This group holds nine small tables that do not belong to one ticket or one person. Five are
instance-wide: `settings` (one key and one JSON value each), `instance_secrets` (the generated
JWT signing key), `secret_key_check` (the canary that proves `SESSION_SECRET` for secrets at
rest, added in 1.3.0), and the two site-icon tables `site_icon` and `site_icon_files`. One is the
durable counter for every rate limit, `rate_limit_counters`. Two belong to a feature: `plugins`
is the v2 plugin registry that 1.x never fills, and `canned_responses` holds reply templates. The
last, `guest_access_tokens`, holds the hashed links that let a guest read and answer one ticket,
and a copy recipient read, and where its row allows answer, one ticket by its own link.
Each table is an H2 below, in that order. The features are in [[settings]], [[rate-limits]],
[[branding-and-site-icon]], [[plugins-stub]], [[canned-responses]], and [[guest-access]].

```mermaid
erDiagram
    site_icon ||--o{ site_icon_files : "icon_id CASCADE"
    categories |o--o{ canned_responses : "category_id CASCADE"
    types |o--o{ canned_responses : "type_id CASCADE + composite NO ACTION"
    tickets ||--o{ guest_access_tokens : "ticket_id CASCADE"
    ticket_ccs |o--o{ guest_access_tokens : "cc_id CASCADE, with ticket_id"
    settings {
        text key PK
        jsonb value
    }
    instance_secrets {
        text name PK
        bytea value
        timestamptz created_at
    }
    secret_key_check {
        boolean id PK
        text key_id
        text canary
    }
    rate_limit_counters {
        text key PK
        timestamptz window_start
        timestamptz window_end
        integer count
    }
    plugins {
        text id PK
        text runtime
        text_array hooks
    }
```

Caption: the tables of this group and their foreign keys. `settings`, `instance_secrets`,
`secret_key_check`, `rate_limit_counters` and `plugins` have no foreign key. The `categories`, `types`,
`tickets` and `ticket_ccs` tables are in [[data-catalogue-and-groups]] and [[data-tickets]]. (src: backend/internal/database/migrations/000070_site_icon.up.sql:13) (src: backend/internal/database/migrations/000012_canned_responses.up.sql:5) (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:12)

## settings

One row is one setting: a key and a JSON value. The key is the primary key, and there is no other
column, no CHECK and no foreign key. The server reads a setting by key and writes it by key with an
upsert. Which keys exist, who may write each one, and what each one means are in [[settings-keys]];
the rules for writing them are in [[settings]]. (src: backend/internal/database/migrations/000001_init.up.sql:292)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `key` | `text` | no | none | primary key (`settings_pkey`) | 000001 |
| `value` | `jsonb` | no | none | none. The database accepts any valid JSON, including `null`. | 000001 |

- **Indexes**: `settings_pkey` only.
- **Foreign keys**: none.
- **CHECK constraints**: none.
- **Triggers**: None.
- **Seeded rows**: `000001` seeds seven keys: `saml_enabled` `false`, `guest_submission_enabled` `false`, `sla_enabled` `false`, `mfa_enabled` `false`, `mfa_enforced_roles` `[]`, `reopen_window_days` `7`, `reopen_target_status_name` `"New"`. `000002` seeds `saml_metadata_url`, `saml_cert_pem` and `saml_key_pem` as `""` (`ON CONFLICT DO NOTHING`). `000003` seeds `site_name` `"Go Help Desk"` and `site_logo_url` `""`. `000016` seeds `oidc_enabled` `false` and four `oidc_*` strings `""`; this seed has no `ON CONFLICT` clause. `000044` seeds `password_rehash_started_at` with the UTC time of the migration. `000066` seeds `passkey_required_roles` `[]`. `000067` seeds `sla_alerts_enabled` and `staff_email_sla_override`. `000052` seeds the three `staff_email_*_override` keys as `"off"`, only when a person already exists. `000082` stores `users_show_items`, `guests_show_types` and `guests_show_items` as `true`, only when a non-service account already exists, with `ON CONFLICT DO NOTHING`, so an upgraded install keeps the Item and Type levels that 1.2 served and a fresh install reads all three as off (an absent row reads off). (src: backend/internal/database/migrations/000001_init.up.sql:297) (src: backend/internal/database/migrations/000016_oidc_settings.up.sql:1) (src: backend/internal/database/migrations/000044_password_rehash_started.up.sql:6) (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql:17) (src: backend/internal/database/migrations/000066_passkey_required_roles.up.sql:7) (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:33) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_ShowLevelsOnUpgrade) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_UpgradedInstallSeesThe12Levels)
- **Data-repair migrations**: `000080` deletes the rows of four settings keys that were retired inside the 1.3.0 beta and never shipped: `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`, whether sealed or plaintext. Nothing reads those rows. (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:6) `000052`, `000067` and `000082` are seeds that depend on whether a person exists; they change nothing for a fresh install except `sla_alerts_enabled`, which `000067` sets to `true`.
- **Stored format of the five secret keys**: `saml_key_pem`, `oidc_client_secret`, `attachment_reputation_virustotal_key`, `attachment_reputation_metadefender_key` and `attachment_reputation_polyswarm_key` are write-only and sealed. The stored `value` is a JSON string that holds an `enc:v1:` envelope sealed under the location `settings/<key>`, so the envelope does not open under another key's name. An unset secret is `""` and is never sealed. A stored value without the envelope is read as it is (legacy plaintext). A sealed value that does not open is `admin.ErrSecretUnreadable` (no value) on a single read (`Store.Get`), and is left out of a listing (`Store.List`, `Store.GetMany`), so it reads as unset. A secret written while the store has no key is refused (`admin.ErrSecretKeyMissing`), never stored in clear. The plaintext that is sealed is the value's JSON text (a string keeps its quotes), and `unseal-secrets` writes that text back as the value. Every other key is stored as plain JSON. The envelope and its key are in [[secrets-and-crypto]] and [[pkg-atrest]]. (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/adminstore/adminstore.go#Store.reveal) (src: backend/internal/database/adminstore/adminstore.go#settingLocation) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_NonSecretKeysStayPlain)
- **Queries**: `backend/queries/settings.sql` (`GetSetting`, `SetSetting`, `SetSettingIfEmpty`, `ListSettings`, `GetSettingsByKeys`, `GetSecretSettingsForUpdate` (line 24, the one with `FOR UPDATE`)). The store is `backend/internal/database/adminstore` (`Store.Get`, `Store.GetMany`, `Store.Set`, `Store.SetMany`, `Store.List`, `Store.SetSAMLSPPair`). The domain service is `backend/internal/domain/admin/service.go#Service.SetRaw` (`SetRawMany` for several keys).
- **Second writer**: `atreststore` also writes these rows. It reads the five secret rows with `GetSecretSettingsForUpdate` and writes them with `SetSetting`. The start, `adopt-secrets-key` and `rotate-secrets` seal legacy plaintext; `rotate-secrets` re-seals under the new key; `adopt-secrets-key` sets a secret that does not open to `""` and sets its `attachment_reputation_*_enabled` switch to `false`; `unseal-secrets` writes the plaintext back. (src: backend/internal/database/atreststore/open.go#settingsLocations)
- **Used by**: [[settings]], [[settings-keys]], and every feature that reads a switch or a limit, such as [[rate-limits]] and [[audit]].

## instance_secrets

One row is one generated secret. Only one name is allowed, `jwt_signing`, and it holds the 32-byte
key that the server generates when `JWT_SECRET` is unset or short. The key is stored unencrypted on
purpose; see Rule 9 and [[adr-0012-jwt-key-stored-unencrypted]].

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `name` | `text` | no | none | primary key; CHECK `instance_secrets_name_check` (`name = 'jwt_signing'`) | 000036 |
| `value` | `bytea` | no | none | CHECK `instance_secrets_value_check` (`octet_length(value) >= 32`) | 000036 |
| `created_at` | `timestamptz` | no | `clock_timestamp()` | the wall-clock time of the insert, not the transaction start | 000036 |

- **Indexes**: `instance_secrets_pkey` on `name`.
- **Foreign keys**: none.
- **CHECK constraints**: `instance_secrets_name_check` and `instance_secrets_value_check`, as above. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:5)
- **Triggers**: None.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/instance_secrets.sql` (`InsertInstanceSecretIfAbsent`, `GetInstanceSecret`). The store is `backend/internal/database/secretstore.go` (`SecretStore.InsertIfAbsent`, `SecretStore.Get`).
- **Used by**: [[secrets-and-crypto]], [[data-credentials]] (the key signs OAuth client tokens).

## secret_key_check

One row is the check for secrets at rest: which key sealed the stored secrets, and a canary that
only that key opens. The row holds no secret. It lets the start tell "this `SESSION_SECRET` is the
one the stored secrets were sealed under" from "it is not", before any stored value is read. The
feature is in [[secrets-and-crypto]]; the key is in [[pkg-atrest]]. The table is created by
`000078`, which says the migration does not seal anything: the first start does. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:1)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `boolean` | no | `true` | primary key; CHECK `secret_key_check_id_check` (`id`, so the only row is `true`) | 000078 |
| `key_id` | `text` | no | none | CHECK `secret_key_check_key_id_check` (`key_id ~ '^[0-9a-f]{16}$'`), replaced in 000100 by `secret_key_check_key_or_unsealed`: 16 lower-case hex characters, or empty for the unseal marker | 000078 |
| `canary` | `text` | no | none | CHECK `secret_key_check_canary_check` (`canary LIKE 'enc:v1:%'`, or empty for the unseal marker): a sealed value: the envelope of the fixed plaintext `ghd key check`, sealed under the location `secret_key_check/canary` | 000078 |
| `created_at` | `timestamptz` | no | `clock_timestamp()` | none | 000078 |
| `rotated_at` | `timestamptz` | yes | none | none; set only by a rotation | 000078 |

- **Primary key**: `id`, which is always `true`. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:7)
- **Indexes**: `secret_key_check_pkey` only.
- **Foreign keys**: none.
- **CHECK constraints**: `secret_key_check_id_check`, `secret_key_check_key_id_check` and `secret_key_check_canary_check`, as in the table. Migration 000100 drops the last two and adds `secret_key_check_key_or_unsealed`: a row that names a key (16 hex characters and an `enc:v1:` canary) or the unseal marker (key id and canary both empty). Its down deletes the marker row and restores the two. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:8) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:9)
- **Triggers**: none.
- **Data-repair migrations**: none. The migration creates the row-free table; the first start of 1.3.0 writes the row.
- **Queries**: `backend/queries/secret_key_check.sql`: `GetSecretKeyCheck` (line 1), `InsertSecretKeyCheck` (line 6), `RekeySecretKeyCheck` (line 10), `RotateSecretKeyCheck` (line 15, the only query that sets `rotated_at`), `MarkSecretsUnsealed` (the marker, which replaced `DeleteSecretKeyCheck`), `GetSecretKeyCheckForUpdate` (the row locked until the transaction ends) and `LockSecretKeyCheck` (a share lock, taken by every sealed write). The store is `backend/internal/database/atreststore`. (src: backend/internal/database/atreststore/open.go#open)
- **Writers**: the start (`atreststore.Open`) inserts the row when none exists, or rekeys it when it names another key, unless a stored value is sealed under a key other than this one (then it refuses). `adopt-secrets-key` writes it the same way (`writeAdoptedCheck`). `rotate-secrets` rotates it (`writeRotatedCheck`). `unseal-secrets` replaces it with the unseal marker (`MarkSecretsUnsealed`). Every writer runs in one transaction under the advisory lock `lockKey` (7706601), and takes the row `FOR UPDATE` before any stored value (`lockCheck`). A sealed write takes it `FOR SHARE`. The three operator commands (`adopt-secrets-key`, `rotate-secrets`, `unseal-secrets`) refuse while a running server is connected (`begin`); a waiting server does not count. (src: backend/internal/database/atreststore/open.go#open) (src: backend/internal/database/atreststore/adopt.go#writeAdoptedCheck) (src: backend/internal/database/atreststore/rotate.go#writeRotatedCheck) (src: backend/internal/database/atreststore/unseal.go#unseal) (src: backend/internal/database/atreststore/ops.go#begin)
- **Audit**: the start writes `secrets_sealed` (via `system`) when it seals legacy plaintext. `adopt-secrets-key`, `rotate-secrets` and `unseal-secrets` write `secrets_key_adopted`, `secrets_rotated` and `secrets_unsealed` (via `cli`). Each entry is written in the same transaction as the change it describes, with entity type `secrets` and a nil entity id, and holds counts and ids, never a value. (src: backend/internal/database/atreststore/ops.go#recordVia) (src: backend/internal/database/atreststore/ops.go#recordSealed)
- **Readers**: the start, `adopt-secrets-key` and `rotate-secrets` each read the row with `GetSecretKeyCheck` before they decide. The start checks the canary with `checkCanary` whenever the row names its own key, and `checkCanary` also requires the opened text to equal `ghd key check`. To open an existing row, derive the key from `SESSION_SECRET` ([[pkg-atrest]]) and call its `Open` with the location `secret_key_check/canary` on the `canary` column. The associated data is `enc:v1:<key id>`, a NUL byte, then the location, so a canary sealed under another key or another location does not open. (src: backend/internal/database/atreststore/open.go#checkCanary) (src: backend/internal/atrest/atrest.go#Key.ad)
- **Lifecycle**: created by the first start, rekeyed by an adoption or by a start that finds the row under another key, rotated by `rotate-secrets`, and replaced by the unseal marker by `unseal-secrets`. The row is kept, not deleted, so a start does not find no row and seal again: while the marker is there a start waits (verdict `waiting-unsealed`) and seals nothing, until `adopt-secrets-key` names a key. (test: backend/internal/database/atreststore/open_test.go#TestOpen_FirstStartWritesCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary)
- **Enforced by the database**: a single row; the `key_id` shape; the canary prefix. The database does not check that the canary opens. It cannot: it has no key.
- **Enforced only by the application**: when the row names this key, the canary must open under it (`checkCanary`), or the start refuses. When the row is missing or names another key, the start refuses, and writes nothing, if any stored value is sealed under a key other than this one (`foreignKeyID`, `mismatchError`). (test: backend/internal/database/atreststore/open_test.go#TestOpen_TamperedCanaryRefuses) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing)
- **Used by**: [[secrets-and-crypto]], [[adr-0031-secrets-sealed-under-session-secret]], [[pkg-atrest]], [[runtime-and-processes]], [[cli-subcommands]].

## site_icon

One row holds the metadata of the uploaded site icon. The table is a single row: its key is a
boolean that must be `true`, so no second row can exist. An empty table means that no icon was
uploaded, and the server uses the built-in icon. The eight files are in [[data-instance-and-misc#site_icon_files]].

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `boolean` | no | `true` | primary key; CHECK `site_icon_id_check` (`id`), so only `true` is allowed | 000070 |
| `background` | `text` | no | none | CHECK `site_icon_background_check` (`^#[0-9a-f]{6}$`) | 000070 |
| `version` | `text` | no | none | CHECK `site_icon_version_check` (`^[0-9a-f]{16}$`) | 000070 |
| `source_size` | `integer` | no | none | CHECK `site_icon_source_size_check` (between 512 and 4096, inclusive) | 000070 |
| `source_sha256` | `text` | no | none | CHECK `site_icon_source_sha256_check` (`^[0-9a-f]{64}$`) | 000070 |
| `updated_at` | `timestamptz` | no | `now()` | set by each upsert | 000070 |

- **Indexes**: `site_icon_pkey` on `id`.
- **Foreign keys**: none on this table. `site_icon_files.icon_id` references it, `ON DELETE CASCADE`.
- **CHECK constraints**: the five named above. (src: backend/internal/database/migrations/000070_site_icon.up.sql:5)
- **Triggers**: None.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/site_icon.sql` (`GetSiteIcon`, `LockSiteIcon`, `UpsertSiteIcon`, `DeleteSiteIcon`). The store is `backend/internal/database/siteiconstore` (`Store.Replace`, `Store.Update`, `Store.Delete`, `Store.Get`).
- **Used by**: [[branding-and-site-icon]].

## site_icon_files

One row is one generated file of the site icon: the 512-pixel master and the seven files the
server serves. The name is the primary key and is limited to the eight names; the bytes are the
file.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `name` | `text` | no | none | primary key; CHECK `site_icon_files_name_check` (one of `master.png`, `favicon.ico`, `favicon-16.png`, `favicon-32.png`, `apple-touch-icon.png`, `icon-192.png`, `icon-512.png`, `icon-maskable-512.png`) | 000070 |
| `icon_id` | `boolean` | no | `true` | foreign key to `site_icon(id)`, `ON DELETE CASCADE` | 000070 |
| `data` | `bytea` | no | none | none | 000070 |

- **Indexes**: `site_icon_files_pkey` on `name`.
- **Foreign keys**: `site_icon_files_icon_id_fkey`, `icon_id` references `site_icon(id)`, `ON DELETE CASCADE`. Deleting the icon deletes its files. (src: backend/internal/database/migrations/000070_site_icon.up.sql:18)
- **CHECK constraints**: `site_icon_files_name_check`, as above. The list includes `master.png`, which is never served. (src: backend/internal/database/migrations/000070_site_icon.up.sql:14)
- **Triggers**: None.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/site_icon.sql` (`GetSiteIconFile`, `ListSiteIconFileSizes`, `UpsertSiteIconFile`). The store is `backend/internal/database/siteiconstore`.
- **Used by**: [[branding-and-site-icon]].

## rate_limit_counters

One row is one rate-limit key's count in its current window. The key is the limiter's name and the
caller's key, joined by a colon: `auth:login:<sha256 hex of the trimmed, lower-cased email>` is one key. A key's window opens at its first
attempt (`window_start`) and ends at `window_end`. The row is replaced when the key is used again after its
window has ended, and the periodic sweep deletes the rows nobody used again. (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:21)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `key` | `text` | no | none | primary key (`rate_limit_counters_pkey`) | 000063 |
| `window_start` | `timestamptz` | no | none | none. The database does not check that `window_end` is later. | 000063 |
| `window_end` | `timestamptz` | no | none | none; indexed by `rate_limit_counters_window_end_idx` for the sweep | 000063 |
| `count` | `integer` | no | none | CHECK `rate_limit_counters_count_check` (`count >= 0`) | 000063 |

- **Key families**: a key is `<limiter name>:<caller key>`. The limiter names at the pinned commit are `auth`, `actor`, `guest-resend`, `guest-reply`, `guest-upload`, `guest-refusal`, `upload`, `recipient-mail`, `requester-reply`, `cc-mail`, `cc-mail-staff`, `cc-reply`, `cc-add`, `cc-add-staff`, `cc-target`, `cc-add-guest`, `on-behalf`, `password-reset`, `template-test`, `oauth-register`, `oauth-register-addr`, `oauth-authorize`, `oauth-token`, `oauth-revoke` and `connect-page`. A signed-in requester's replies are budgeted per ticket under `requester-reply:<ticket id>`, 20 an hour, in the reply door, so REST and MCP share one count; staff and copies are not charged it (a copy has `cc-reply` and a guest link has `guest-reply`). (src: backend/internal/server/server.go#Server.requesterReplyLimiter) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (src: backend/internal/server/doors.go#Server.chargeRequesterReply)
- **Indexes**: `rate_limit_counters_pkey` on `key`; `rate_limit_counters_window_end_idx` on `window_end`, not unique, for the sweep. (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:28)
- **Foreign keys**: none.
- **CHECK constraints**: `rate_limit_counters_count_check`. (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:25)
- **Triggers**: None.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/rate_limit.sql` (`TakeRateLimit`, `RefundRateLimit`, `GetRateLimitCount`, `ResetRateLimit`, `DeleteExpiredRateLimits`). The store is `backend/internal/database/ratelimitstore` (`Store.Take`, `Store.Refund`, `Store.Spent`, `Store.Reset`, `Store.DeleteExpired`).
- **Used by**: [[rate-limits]] (the limiter package is `backend/internal/ratelimit`).

## plugins

One row is one registered plugin: a reverse-DNS id, a name, a version, the runtime (`native` or
`wasm`), the hooks it subscribes to, and whether it is enabled. In 1.x the table stays empty. No
application code inserts into it, and the plugin registry is held in memory; the query file is
generated, and its methods have no caller. (src: backend/internal/database/migrations/000001_init.up.sql:232) (src: backend/internal/domain/plugin/registry.go#registry.Enable)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `text` | no | none | primary key (`plugins_pkey`); reverse-DNS by convention, not checked | 000001 |
| `name` | `text` | no | none | none | 000001 |
| `version` | `text` | no | none | none | 000001 |
| `description` | `text` | no | `''` | none | 000001 |
| `author` | `text` | no | `''` | none | 000001 |
| `runtime` | `text` | no | none | CHECK `plugins_runtime_check` (`native` or `wasm`) | 000001 |
| `hooks` | `text[]` | no | `'{}'` | none | 000001 |
| `enabled` | `boolean` | no | `true` | none | 000001 |
| `wasm_path` | `text` | no | `''` | none | 000001 |
| `installed_at` | `timestamptz` | no | `now()` | none | 000001 |

- **Indexes**: `plugins_pkey` on `id`.
- **Foreign keys**: none.
- **CHECK constraints**: `plugins_runtime_check`. (src: backend/internal/database/migrations/000001_init.up.sql:238)
- **Triggers**: None.
- **Data-repair migrations**: none.
- **Queries**: none. The table is kept for v2 and nothing reads or writes it. The registry is `backend/internal/domain/plugin` and the admin handlers are `Server.handleListPlugins`, `Server.handleUpdatePlugin` and `Server.handleUninstallPlugin`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleUpdatePlugin)
- **Used by**: [[plugins-stub]].

## canned_responses

One row is one reusable reply template. Its scope is one of three shapes: global (both columns NULL),
a whole category (`category_id` set), or one type inside a category (both set). A type can never
stand without its category. Rows are hard-deleted. A reply copies the text when it is inserted, so
deleting a template does not change replies that already used it. (spec: DESIGN.md, section "Canned Responses")

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key (`canned_responses_pkey`) | 000012 |
| `name` | `text` | no | none | none; the service requires a non-empty value after trimming | 000012 |
| `body` | `text` | no | none | none; the service requires a non-empty value after trimming | 000012 |
| `category_id` | `uuid` | yes | none | foreign key to `categories(id)`, `ON DELETE CASCADE` | 000012 |
| `type_id` | `uuid` | yes | none | foreign key to `types(id)`, `ON DELETE CASCADE` | 000012 |
| `sort_order` | `integer` | no | `0` | none in the database; the service limits it to the int32 range | 000012 |
| `created_at` | `timestamptz` | no | `now()` | none | 000012 |

- **Indexes**: `canned_responses_pkey` on `id`; `canned_responses_scope_idx` on `(category_id, type_id)`, not unique and not partial. (src: backend/internal/database/migrations/000012_canned_responses.up.sql:17)
- **Foreign keys**:
  - `canned_responses_category_id_fkey`: `category_id` references `categories(id)`, `ON DELETE CASCADE`.
  - `canned_responses_type_id_fkey`: `type_id` references `types(id)`, `ON DELETE CASCADE`.
  - `canned_responses_type_category_fk` (added by `000013`): `(category_id, type_id)` references `types(category_id, id)`, with no `ON DELETE` clause, so `NO ACTION`. A row with `type_id` NULL skips this check (MATCH SIMPLE). (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:16)
  - Deleting a type removes its responses through `canned_responses_type_id_fkey`.
- **CHECK constraints**: `canned_responses_scope_chk`, `type_id IS NULL OR category_id IS NOT NULL`. (src: backend/internal/database/migrations/000012_canned_responses.up.sql:14)
- **Triggers**: None.
- **Data-repair migrations**: none.
- **Queries**: `backend/queries/canned_responses.sql` (`CreateCannedResponse`, `GetCannedResponse`, `ListCannedResponses`, `UpdateCannedResponse`, `DeleteCannedResponse`). The store is `backend/internal/database/cannedresponsestore` (`Store.Create`, `Store.Get`, `Store.Update`, `Store.Delete`, `Store.List`). The service is `backend/internal/domain/cannedresponse/service.go#Service.Create`.
- **Used by**: [[canned-responses]].

## guest_access_tokens

One row is one link token for one ticket. A guest has no account, so the link is the whole
credential. The table stores only the SHA-256 hash of the raw token; the raw token exists in one
email and nowhere else. Rows are created when a link is sent, deleted when an open ticket's guest
link is rotated, and deleted by an hourly sweep after they expire. A copy recipient's own link is a
row too, with `cc_id` set (`000079`): rotating the guest's link leaves those rows alone, rotating one
copy's link deletes that copy's rows. When a copy's address converts to an account, its rows are
revoked (`revoked_at`) and kept, unless the account is the requester (then the copy row and its links
are deleted) or the account already has a copy on the ticket (then the links move to that copy, revoked,
and the row is deleted). Revoked rows are kept on purpose: `GetRevokedCCLinkByTokenHash` lets `POST /me/cc-link` route the converted account to the ticket until the link expires. The hourly sweep removes a revoked row once it has expired, like any other row, whether or not it was revoked. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:12) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:39) (src: backend/queries/ticket_ccs.sql:128) (src: backend/queries/guest_tokens.sql:93)

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | none | primary key (`guest_access_tokens_pkey`). The Go code supplies `uuid.New()`. | 000022 |
| `ticket_id` | `uuid` | no | none | foreign key to `tickets(id)`, `ON DELETE CASCADE` | 000022 |
| `token_hash` | `text` | no | none | UNIQUE (`guest_access_tokens_token_hash_key`); no CHECK on the hex format | 000022 |
| `expires_at` | `timestamptz` | no | none | none. The Go code sets it to now plus 30 days. | 000022 |
| `created_at` | `timestamptz` | no | `now()` | none | 000022 |
| `last_used_at` | `timestamptz` | yes | none | set once, on the first use of the link (a read or a write); a failure to set it is ignored | 000022 |
| `cc_id` | `uuid` | yes | none | null for the guest's link; names the copy row for a copy's link. FK `(cc_id, ticket_id)` to `ticket_ccs(id, ticket_id)`, CASCADE | 000079 |
| `revoked_at` | `timestamptz` | yes | none | set when the copy's row converts to an account or is merged into the account's existing copy on the ticket; a revoked link opens no ticket as a guest link, but it still lets `POST /me/cc-link` find the ticket until it expires (`GetRevokedCCLinkByTokenHash`, `backend/queries/ticket_ccs.sql:128`). CHECK: it may be set only when `cc_id` is set | 000079 |

- **Indexes**: `guest_access_tokens_pkey` on `id`; `guest_access_tokens_token_hash_key` (unique) on `token_hash`; `idx_guest_access_tokens_ticket_id` on `ticket_id`; `idx_guest_access_tokens_expires_at` on `expires_at`, for the sweep; `idx_guest_access_tokens_cc` on `cc_id`, partial (`WHERE cc_id IS NOT NULL`), from `000079`. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:41) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:45)
- **Foreign keys**: `guest_access_tokens_ticket_id_fkey`, `ticket_id` references `tickets(id)`, `ON DELETE CASCADE`. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:17) From `000079`, `guest_access_tokens_cc_fk`: `(cc_id, ticket_id)` references `ticket_ccs(id, ticket_id)`, `ON DELETE CASCADE`, so a copy's row takes its links with it. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:42)
- **CHECK constraints**: `guest_access_tokens_revoked_is_cc` (from `000079`): `revoked_at IS NULL OR cc_id IS NOT NULL`. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:44)
- **Triggers**: None.
- **Data-repair migrations**: `000022` also drops `ticket_replies.guest_token`, a column that was never written. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:50)
- **Queries**: `backend/queries/guest_tokens.sql` (`CreateGuestAccessToken`, `GetTicketByGuestToken`, `TouchGuestAccessToken`, `DeleteGuestAccessTokensForTicket`, `DeleteExpiredGuestAccessTokens`, `GetTicketIDByTrackingAndGuestEmail`, the lookup behind "send me the link again", which reads `tickets` and compares the address with `lower()`). The copy-link queries from `000079` are `CreateCCGuestAccessToken`, `DeleteCCGuestAccessTokens` (one copy's rotation), `backend/queries/ticket_ccs.sql` `RevokeCCGuestTokens`, `RepointCCGuestTokens` and `GetRevokedCCLinkByTokenHash`. The store is `backend/internal/database/ticketstore/ticketstore.go` (`Store.DeleteExpiredGuestTokens` and the guest's token methods). The copy-token methods are in `backend/internal/database/ticketstore/ccs.go` (`CreateCCGuestToken`, `DeleteCCGuestTokens`, `TicketAndCCByGuestToken`, `RevokedCCLinkByToken`) and `backend/internal/database/ticketstore/cc_convert.go` (`RevokeCCTokens`, `RepointCCTokens`). The domain is `backend/internal/domain/ticket/guesttoken.go`.
- **Used by**: [[guest-access]], [[data-tickets]], [[copy-recipients]].

## Rules

Numbered so other notes can cite them. The first group is enforced by the database. The second is
enforced only by the application.

### Enforced by the database

1. `settings` holds at most one row per key, and a key is never NULL. An empty string is a valid key to the database. (src: backend/internal/database/migrations/000001_init.up.sql:293)
2. A value in `settings` must be valid JSON. The schema checks nothing else about it. (src: backend/internal/database/migrations/000001_init.up.sql:294)
3. `instance_secrets` holds only the name `jwt_signing`, and its value is at least 32 bytes. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:5)
4. `site_icon` holds at most one row, because its key is `true` only. (src: backend/internal/database/migrations/000070_site_icon.up.sql:5)
5. `site_icon_files` accepts only the eight file names. It does not require all eight to be present. (src: backend/internal/database/migrations/000070_site_icon.up.sql:14)
6. A rate-limit counter is never negative. (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:25)
7. A canned response that names a type also names a category, and the type belongs to that category. (src: backend/internal/database/migrations/000012_canned_responses.up.sql:14) (src: backend/internal/database/migrations/000013_type_category_consistency.up.sql:16)
8. A guest token names exactly one ticket, and deleting the ticket deletes its tokens. A token hash is unique. A copy's token also names one copy row on that ticket (composite FK, `000079`), and deleting the copy row deletes its tokens. (src: backend/internal/database/migrations/000022_guest_access_tokens.up.sql:17) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:42)

### Enforced only by the application

9. The JWT signing key is stored unencrypted, on purpose. The server does not encrypt it with `SESSION_SECRET`, because DESIGN says that would lock the key out whenever that secret changed and the key would then regenerate. (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
10. At start-up a `JWT_SECRET` of 32 bytes or more is used as given, and the table is not read. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
11. When `JWT_SECRET` is unset or short, the server generates 32 random bytes, inserts them with `ON CONFLICT DO NOTHING`, and reads the stored row back. A second replica that loses the insert reads the winner's value. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/queries/instance_secrets.sql:1)
12. A published example `JWT_SECRET` is discarded before this check, so the stored key is used instead. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/config/insecure.go#IsExampleSecret)
13. A setting is written only by a key the policy table knows. The handler refuses an unknown key with `unknown_setting` before it writes anything. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
14. `PATCH /admin/settings` writes all its keys in one transaction, all or none, and so do the OIDC and SAML saves. The handler checks the whole body for a NUL byte before that, so a body with a NUL writes nothing. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/database/adminstore/adminstore.go#Store.inTx)
15. The handler validates the value of some keys before it writes them, and the service reads each key with a default when the stored value is unreadable. The database does not know the shape of any key. (src: backend/internal/domain/admin/service.go#Service.GetInt)
16. An icon is written with all eight files and its audit entry in one transaction, and a set that is not exactly eight files is refused before any write. (src: backend/internal/database/siteiconstore/siteiconstore.go#Store.Replace) (src: backend/internal/database/siteiconstore/siteiconstore.go#checkSet)
17. The icon's version is a digest of the served files, so a changed file changes the version. (src: backend/internal/domain/siteicon/siteicon.go#Version)
18. A rate-limit attempt is one statement that adds to the count and returns the new value. Two attempts at once each get their own count. (src: backend/queries/rate_limit.sql:1)
19. A key whose window has ended is replaced in place by its next attempt, not added to. (src: backend/queries/rate_limit.sql:1)
20. The sweep deletes only rows whose window has ended at the moment of the delete. (src: backend/queries/rate_limit.sql:49)
21. A rate limit with a limit of zero or less allows every attempt and counts nothing. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit)
22. A canned response's name and body are non-empty after trimming, neither holds a NUL byte, its scope is valid, and its sort order fits in a 32-bit integer. (src: backend/internal/domain/cannedresponse/service.go#Service.Create) (src: backend/internal/domain/cannedresponse/service.go#checkText) (src: backend/internal/domain/cannedresponse/service.go#validateSortOrder)
23. The code sets no maximum length on a canned response's name or body. (src: backend/internal/domain/cannedresponse/service.go#Service.Create)
24. A guest's own token is issued only for a ticket with a guest address. A copy's token is issued only for an email-only copy row on that ticket (`IssueCCLink`), whatever the ticket's guest address. Either raw value is 32 random bytes encoded as 64 hex characters, and only its SHA-256 hash is stored. (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/internal/domain/auth/apikey.go#GenerateToken)
25. On an open ticket, issuing a guest token first deletes every guest token the ticket holds (the rows with `cc_id` NULL), with no grace period. Copy links are kept. On a closed ticket nothing is deleted, and the new token is added beside the others. A copy's link follows the same rule for its own rows: on an open ticket `IssueCCLink` first deletes that copy's links (`DeleteCCGuestTokens`), and on a closed ticket it adds the new one beside them. (src: backend/internal/domain/ticket/guesttoken.go#Service.issueGuestToken) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/queries/guest_tokens.sql:56)
26. A token is valid for reading while `expires_at` is later than the database clock and `revoked_at` is null. The query decides, so an expired or revoked token looks the same as a missing one. (src: backend/queries/guest_tokens.sql:35) (src: backend/queries/guest_tokens.sql:37)
27. A token on a closed ticket reads the ticket. The guest routes that reply, upload or add a copy (`POST /guest/replies`, `POST /guest/attachments`, `POST /guest/ccs`) resolve the token through `GuestLinkForWrite`, which refuses a closed ticket with the same not-found error as a bad token. Two routes that change data resolve through the read lookup and accept a closed ticket on purpose. `POST /guest/follow-up` takes only the guest's own link, requires a closed ticket, and opens a new ticket. `DELETE /guest/ccs/{ccId}` lets a copy remove itself, or the guest remove a copy it added: it deletes the `ticket_ccs` row, and that copy's links go with it. On an open ticket a copy's own link may write as far as its row allows (a reply needs `can_reply`). (src: backend/internal/server/routes.go#Server.guestRouter) (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestLinkForWrite) (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/server/handler_guest.go#Server.handleGuestRemoveCC) (test: backend/internal/domain/ticket/cc_link_reply_test.go#TestAddCopyReplyByLink_TheCopyReplies)
28. The hourly sweep deletes expired tokens in batches of 5,000. The sweep is housekeeping: an expired token already fails the lookup. (src: backend/internal/database/ticketstore/ticketstore.go#Store.DeleteExpiredGuestTokens) (src: backend/cmd/server/main.go#run)

### Secret key check (1.3.0)

29. The database holds at most one `secret_key_check` row, because its key is `true` only, and the key id is 16 lower-case hex characters while the canary is a `v1` envelope. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:7) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:8) (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:9) (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_SecretKeyCheckRow)
30. The start refuses, and writes nothing, when the check row names this key and the canary does not open under it. (src: backend/internal/database/atreststore/open.go#checkCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_TamperedCanaryRefuses)
31. The start refuses, and writes nothing, when the check row is missing or names another key and a stored secret is sealed under a key other than this one. (src: backend/internal/database/atreststore/open.go#foreignKeyID) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing)
32. Sealed writes check the key. Every sealed write (`database.SealSecret`) share-locks the check row in its own transaction and refuses with `secret_key_changed` when the row names another key, or names none: the unseal marker names none. Migration 000100 allows that shape. (new in this change, in `backend/internal/database/seal.go`, symbol `SealSecret`) (new in this change, in `backend/internal/database/atreststore/check.go`, symbol `judge`) (new in this change, in `backend/internal/database/sealed_write_test.go`, symbol `TestSealedWrite_RefusedAfterUnseal`) (new in this change, in `backend/internal/database/sealed_write_test.go`, symbol `TestSealedWrite_RotateWaitsForASaveInFlight`) (new in this change, in `backend/internal/database/migration_000100_secret_key_unsealed_test.go`, symbol `TestMigration000100_UnsealMarker`) (src: backend/internal/database/atreststore/unseal.go#unseal)

> [!question] DESIGN ("Secrets at rest (1.3.0)", Guard) says a start with no check row writes the canary, seals legacy plaintext and starts, and refuses a row under another key only when a value is sealed under that key. The code refuses both when any stored value is sealed under a key other than the current one (`foreignKeyID`), so a missing row with foreign-sealed values does not start. Is the stricter rule intended, and should DESIGN say so? (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/database/atreststore/open.go#open)

## Edge cases

1. A setting that has no row reads as "not found", and the caller falls back to its default. (test: backend/internal/database/adminstore_notfound_test.go#TestAdminStoreGet_UnsetIsNotFound)
2. A setting key that the policy table does not list is refused as `unknown_setting`, and nothing in the body is written. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody) (test: backend/internal/server/handler_admin_settings_retired_keys_test.go#TestSettings_RetiredBetaKeysAreRefusedAndNeverShown)
3. `SetSettingIfEmpty` writes when the key has no row yet, or when its stored value is an empty string (`""`), and two writers racing on the same key cannot both write. (test: backend/internal/database/adminstore_sppair_test.go#TestSetSAMLSPPair_IfAbsentIsAtomic)
4. A fresh install migrates with no people, so `000052` writes no override keys. (test: backend/internal/database/migration_000052_staff_email_off_test.go#TestMigration052_FreshInstallSetsNothing)
5. An upgraded install with a stored staff override keeps the administrator's value. (test: backend/internal/database/migration_000052_staff_email_off_test.go#TestMigration052_KeepsAStoredOverride)
6. Every key constant has a policy row. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow)
7. A `JWT_SECRET` of 32 bytes or more wins, and the database key is not used. (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_EnvWins)
8. The first start generates a key and stores it; a later start reads the same key. (test: backend/internal/database/secretstore_test.go#TestResolveJWTSecret_AgainstRealStore_SurvivesRestart)
9. A replica that loses the insert race reads the winner's key. (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue)
10. A published example secret never signs tokens. (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns)
11. An icon write without all eight files is refused and nothing is written. (test: backend/internal/database/siteiconstore/siteiconstore_test.go#TestReplace_RefusesAnIncompleteOrForeignSet)
12. An icon write and its audit entry commit together. (test: backend/internal/database/siteiconstore/siteiconstore_test.go#TestAtomicWithTheAuditEntry)
13. Concurrent updates and replacements of the icon serialise on its row. (test: backend/internal/database/siteiconstore/siteiconstore_race_test.go#TestUpdateAndReplaceSerialiseOnTheRow)
14. Exactly the budget gets through when many attempts hit one key at once. (test: backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit)
15. A key used after its window ended starts a new window and does not add to the old count. (test: backend/internal/database/ratelimitstore/store_test.go#TestAnExpiredWindowIsReplacedNotAdded)
16. A sweep does not delete a window that was reopened while the sweep ran. (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDoesNotDeleteAWindowReopenedDuringIt)
17. Each key has its own window and its own count. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_EachKeyHasItsOwnWindow)
18. A guest upload charged before a pre-scan mistake is refunded, and a malware verdict is not. (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AMalwareVerdictIsNotRefunded)
19. A refund gives back one attempt in the window it was spent in, never goes below zero, and is ignored once that window has ended. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
20. An unknown plugin id is `ErrNotFound`. (test: backend/internal/domain/plugin/registry_test.go#TestRegistry_UnknownPluginIsErrNotFound)
21. Plugin install and uninstall answer `501 not_implemented`. (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin)

> [!question] No test pins this.
22. A canned response scoped to an unknown category, or to a type of another category, is `ErrUnknownScope`. (test: backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestCreateAndUpdate_UnknownScopeIsErrUnknownScope)
23. A sort order outside the int32 range is refused. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Create_SortOrderOutOfRange)
24. Updating a canned response that does not exist is `ErrNotFound`, because the service reloads the row. (test: backend/internal/domain/cannedresponse/service_test.go#TestService_Update_NotFound)
25. An expired token fails the lookup in the same way as a missing one. (test: backend/internal/server/handler_guest_test.go#TestGuest_AnExpiredRowIsRefusedByTheQuery)
26. A guest token is stored hashed, not raw. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsStoredHashedNotRaw)
27. A closed ticket's link reads the ticket, and the write lookup refuses it (no reply, upload or copy add). (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosedIsReadableAndNeverWritable)
28. Closing a ticket does not rotate or delete the links already sent. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ClosingKeepsTheLinkForReading)
29. A ticket with no guest address gets no token. (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsNeverMintedWithoutARecipient)
30. The sweep deletes expired tokens and reports how many. (test: backend/internal/domain/ticket/followup_limits_test.go#TestSweepExpiredGuestTokens)
31. A sweep of a large backlog never deletes more than one batch per statement. (test: backend/internal/database/guest_token_batch_test.go#TestDeleteExpiredGuestAccessTokens_NeverDeletesMoreThanItsBatch)
32. A guest token cannot be revoked unless it is a copy's link: the database refuses a `revoked_at` on a row with no `cc_id`. (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_RevokedOnlyOnCCTokens)
33. Removing a copy row deletes its link, so the link does not survive as a guest link. (test: backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_DeletingACCRowDeletesItsToken)
34. Every write-only secret setting is stored sealed, and a non-secret setting stays plain JSON. (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_NonSecretKeysStayPlain)

## Flows

Where the signing key comes from at start-up.

```mermaid
sequenceDiagram
    participant Main as run (cmd/server/main.go)
    participant Auth as ResolveJWTSecret
    participant Store as SecretStore
    participant DB as instance_secrets
    Main->>Auth: JWT_SECRET after the example-secret check
    alt 32 bytes or more
        Auth-->>Main: the env value, source environment (no database access)
    else unset or short
        Auth->>Store: InsertIfAbsent jwt_signing, 32 random bytes
        Store->>DB: INSERT ON CONFLICT DO NOTHING
        Auth->>Store: Get jwt_signing
        Store->>DB: SELECT value
        Auth-->>Main: stored key, base64 (raw standard), source database
    end
```

Caption: the two paths of the JWT key at start-up. The random key is generated on every start
that needs one, even when the row already exists, and only the stored value is used. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret)

A guest token's states, from the moment a link is sent.

```mermaid
stateDiagram-v2
    [*] --> Live: link sent (row inserted, hash stored)
    Live --> Live: first read stamps last_used_at
    Live --> Deleted: open ticket sends again (rotation of the guest's link)
    Live --> Deleted: open ticket sends a copy its link again (rotation of that copy's link), or its copy row is removed (cascade)
    Live --> Revoked: copy row converts or merges (copy links only)
    Live --> Expired: 30 days pass
    Revoked --> Expired: 30 days pass
    Revoked --> Deleted: copy row removed (cascade)
    Expired --> Deleted: hourly sweep
    Deleted --> [*]
```

Caption: the life of one `guest_access_tokens` row. A closed ticket leaves its rows in the Live
state; a reply, upload or copy add through one is refused (rule 27). A copy's link also leaves Live
when its row converts or merges (Revoked), when its row is removed (cascade) and when that one
copy's link is rotated. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink) (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/queries/guest_tokens.sql:50) (src: backend/queries/guest_tokens.sql:58) (src: backend/queries/ticket_ccs.sql:112)

## Interfaces

### REST

The routes that read and write these tables are described in the feature chapters: settings in [[settings]], the icon routes (`GET`, `POST`, `PATCH` and `DELETE` on the admin settings icon resource, and the public icon files) in [[branding-and-site-icon]], canned responses in [[canned-responses]], plugins in [[plugins-stub]], and guest routes in [[guest-access]]. Not applicable to the table notes themselves.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

- `JWT_SECRET` (environment): when it is 32 bytes or more, it replaces the stored key, and the table is not read. When it is unset or short, the stored key is used. See [[env-vars]].
- `audit_retention_days` and the other settings in `settings` are described in [[settings-keys]].
- `GuestTokenTTL` is 30 days. The sweep runs every hour; the expired-token batch is 5,000 rows. (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/internal/database/ticketstore/ticketstore.go#expiredTokenBatch)
- The rate-limit sweep runs every five minutes, in batches of 5,000 rows. (src: backend/internal/database/ratelimitstore/store.go#SweepBatch) (src: backend/cmd/server/main.go#run)

## Events and audit

- Setting changes made through `PATCH /admin/settings` are not audited, except step-up settings (by name, `security_settings_changed`) and the audit mask, which writes its own entry. The SAML service-provider certificate writes an entry through its own route. The DESIGN text says so for the visibility switches and for plain settings in general. (spec: DESIGN.md, section "Ticket Classification (Remedy-style Cascading)") (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
- Icon uploads, recolours and removals write audit entries with `entity_type` `setting` and the entity id derived from `site_icon`. (src: backend/internal/server/handler_site_icon.go#iconEntry)
- Canned response changes write no audit entry. (src: backend/internal/domain/cannedresponse/service.go#Service.Create)
- Issuing and rotating a guest token writes no audit entry. (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueGuestLink)

## Security notes

- The JWT signing key is readable by anyone who can read the database, including every backup. The upgrade notes say so and tell operators to protect backups. The key signs OAuth client tokens, so a reader of this table can mint them. The decision is recorded as [[adr-0012-jwt-key-stored-unencrypted]]. (spec: DESIGN.md, section "Authentication Methods") (doc: docs/upgrade-notes-1.3.0.md, section "JWT Secret (`JWT_SECRET`)")
- Guest tokens are stored only as SHA-256 hashes, so a database dump does not give anyone a working link. (src: backend/internal/domain/auth/apikey.go#HashToken)
- Some rate-limit keys are chosen by the caller. The sign-in key holds the SHA-256 hex of the trimmed, lower-cased email, never the address itself. The client-address keys (for example `auth:signup:<addr>`) hold the client network address in clear text, for as long as the row exists. The sweep removes a row once its window has ended, every five minutes. (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/cmd/server/main.go#run) (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:14)

## Tests that pin it

- `backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore`: the generated key is stored.
- `backend/internal/database/migration_000063_rate_limit_counters_test.go#TestMigration063_RateLimitCounters`: the counter table's shape and checks.
- `backend/internal/database/migration_000070_site_icon_test.go#TestMigration_SiteIcon`: the icon tables' checks.
- `backend/internal/database/cannedresponsestore/cannedresponsestore_test.go#TestDelete_UnknownIDIsNotFound`: deleting a missing response.
- `backend/internal/database/ratelimitstore/store_test.go#TestSweepDeletesExpiredRowsAndOnlyThose`: the sweep.
- `backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_SecretKeyCheckRow`: the check row's key, canary and single-row checks.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_RevokedOnlyOnCCTokens`: `revoked_at` only on a copy's link.
- `backend/internal/database/migration_000079_ticket_ccs_test.go#TestMigration000079_DeletingACCRowDeletesItsToken`: a removed copy's link goes with its row.
- `backend/internal/database/migration_000080_retired_keys_test.go#TestMigration080_DeletesRetiredBetaKeysOnly`: the four retired keys go and a live key stays.
- `backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed`: every write-only setting is sealed.

## Rebuild checklist

- [x] Every table in the group is an H2
- [x] Every column: type, null, default, constraint, introducing migration
- [x] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [x] Data-repair migrations explained (`000022` drops a column; `000080` deletes four retired settings rows; no other data repair)
- [x] Query files and store packages named
- [x] Feature chapters that use each table linked
- [x] Diagrams match the foreign keys
- [x] The seeded settings rows and the migration that seeds each are listed
- [x] The signing key's storage and its replacement by an operator are stated

## Open questions

> [!question] The seed in `000016` has no `ON CONFLICT DO NOTHING`, unlike the other seeds after `000001` (see [[migration-history]]). A database that already has one of the `oidc_*` rows would fail this migration. Is that intended?

> [!question] `guest_access_tokens.token_hash` has no hex-format CHECK. [[schema-conventions]] says hex SHA-256 columns added in 1.3.0 carry one, and `site_icon.source_sha256` does. Which columns are meant to carry the CHECK?

> [!question] The install and uninstall routes for plugins answer `501`, and no test pins that answer. Should the 1.x behaviour be pinned before v2 changes it?

