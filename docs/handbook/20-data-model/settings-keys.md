---
title: Settings keys
type: note
area: data-model
owner_area: data
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/handler_admin_settings_connections.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/domain/auth/oidc_mfa_profile.go
  - backend/internal/database/adminstore/adminstore.go
  - backend/internal/database/setupstore/setupstore.go
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
migrations: ["000001", "000002", "000003", "000016", "000044", "000052", "000066", "000067", "000080", "000082"]
openapi_tags: ['Admin: Settings']
aliases: [settings catalogue, setting keys, settings table keys]
---
# Settings keys

Every key the code knows in the `settings` table, with its value type, its validation on write,
what an absent key reads as, who may write it, whether a fresh sign-in is needed, whether the
settings dump shows it, how a secret is held, which code reads it and which feature note owns it.
The table itself is in [[data-instance-and-misc#settings]]. This note is the catalogue; the
feature notes state the behaviour that uses each key.

**Spec:** `DESIGN.md`, section "Settings: one table (C-04, DE-9, C-20)". That section and the code
agree on the counts below (89 keys: 32 step-up, 3 server, 46 session, 8 route; the seven copy-recipient keys of 1.3.0 are session keys). DESIGN.md wins on conflict.

## Scope

In: every `Key*` constant in the admin domain, the rows of the policy table that decides who writes
each one and what the dump shows, the PATCH and GET handlers that validate and report them, the
seeds that migrations write, and the readers that give each key its meaning.
Out: the dedicated SAML and OIDC endpoints (`PUT` routes), which write the SSO keys through their
own validation ([[saml]], [[oidc]]). The per-key feature rules are in the feature notes linked
from each table.

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor; [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents; [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Setting key**: a row in `settings` (`key` text, `value` JSONB), read and written only through
  the admin store. (see [[glossary#Setting]])
- **Policy row**: the one entry in `settingPolicy` that gives a key its writer and its dump class.
  A key with no row is not a setting: PATCH refuses it. (see [[glossary#Setting]])
- **Writer**: who may change a key. `session` means any administrator session. `step-up` means the
  session must have proved identity in the last 15 minutes. `server` means only the server writes it.
- **Dump class**: what `GET /admin/settings` returns for the key. `shown` returns the value. `flag`
  returns only `<key>_set` (true or false) for a write-only secret. `hidden` returns nothing.
- **Session-only read** (`SettingPolicy.SessionRead`): a mark on the twelve SAML and OIDC rows. A
  machine credential (an administrator's API key that may read settings) is not shown these rows
  in the dump, and not their `<key>_set` flags either. A session sees them as their dump class says.
- **Absent**: no row in the table. Each reader says what an absent key means, and that is the
  "absent reads as" column below.

## Data

The settings table is one table with two columns. Its definition and the rows it holds after the
migrations are described in [[data-instance-and-misc#settings]].

| Column | Type | Null | Default | Constraint | Since |
|---|---|---|---|---|---|
| `key` | `text` | no | none | primary key | 000001 |
| `value` | `jsonb` | no | none | none | 000001 |

Seeds written by migrations (each uses `ON CONFLICT DO NOTHING`, so a stored value wins, except `000001`, which runs on an empty table, and `000016`, which has no conflict clause and fails on a database that already holds one of its keys):

| Migration | Keys seeded and value |
|---|---|
| 000001 | `saml_enabled` false, `guest_submission_enabled` false, `sla_enabled` false, `mfa_enabled` false, `mfa_enforced_roles` [], `reopen_window_days` 7, `reopen_target_status_name` "New" (src: backend/internal/database/migrations/000001_init.up.sql:297) |
| 000002 | `saml_metadata_url`, `saml_cert_pem`, `saml_key_pem` as "" (src: backend/internal/database/migrations/000002_saml_settings.up.sql:3) |
| 000003 | `site_name` "Go Help Desk", `site_logo_url` "" (src: backend/internal/database/migrations/000003_site_settings.up.sql:2) |
| 000016 | `oidc_enabled` false, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url` as "" (src: backend/internal/database/migrations/000016_oidc_settings.up.sql:1) |
| 000044 | `password_rehash_started_at` set to the UTC time the migration runs, RFC 3339 (src: backend/internal/database/migrations/000044_password_rehash_started.up.sql:6) |
| 000052 | the three staff email overrides set to "off" on an upgraded install with human accounts (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql:17) |
| 000066 | `passkey_required_roles` [] (src: backend/internal/database/migrations/000066_passkey_required_roles.up.sql:7) |
| 000067 | `sla_alerts_enabled` true on an install with no human account, false otherwise; `staff_email_sla_override` "off" on an upgraded install with human accounts (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:33) |
| 000082 | `users_show_items`, `guests_show_types` and `guests_show_items` `true` on an upgraded install (a non-service account exists), so an upgrade keeps the Item and Type levels that 1.2 served; nothing on a fresh install, where an absent row reads off (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18) (test: backend/internal/database/migration_000082_cti_levels_test.go#TestMigration082_ShowLevelsOnUpgrade) |

After every migration on an empty database the table holds 20 rows (a fresh install migrates with no accounts, so `000052`, `000067`'s override and `000082` add nothing there). Every other key is absent
until an administrator saves it or the setup wizard writes it (see [[setup-and-first-run]]).

## Counts

The 89 keys split four ways by writer. The split is the same in the code and in DESIGN.md.

| Writer | Keys | What the class means |
|---|---|---|
| step-up | 31 | A session must have proved identity within `auth.RecentAuthWindow`, 15 minutes. These keys decide who may sign in, what the instance accepts or keeps, or where data or a credential may go. |
| server | 3 | Only the server writes them. PATCH refuses them with `readonly_setting`, and the dump hides them. |
| session | 46 | Any administrator session may write them, with no fresh proof. |
| route | 8 | `saml_signed_required` (written by `PUT /admin/saml`), and the outgoing-mail keys (#872), written only through the store's own transaction for them; no route calls it yet. PATCH refuses them with `readonly_setting`. The dump hides six and flags the password. |

The dump class is a second, separate split. Six keys are write-only secrets (dump `flag`), three
server keys, six outgoing-mail keys and `saml_signed_required` are `hidden`, and the other 72 are `shown`.

| Writer and dump | Keys | Note |
|---|---|---|
| step-up, shown | 29 | |
| step-up, flag | 2 | `saml_key_pem`, `oidc_client_secret` |
| server, hidden | 3 | `password_rehash_started_at`, `update_check_result`, `site_logo_url` |
| session, shown | 43 | includes the seven copy-recipient keys added in 1.3.0 (below) |
| session, flag | 3 | `attachment_reputation_virustotal_key`, `attachment_reputation_metadefender_key`, `attachment_reputation_polyswarm_key` |
| route, hidden | 6 | `smtp_host`, `smtp_port`, `smtp_user`, `smtp_from`, `smtp_security`, `smtp_enabled` |
| route, hidden | 1 | `saml_signed_required` |
| route, flag | 1 | `smtp_password` |

A third mark, session-only read, sits on sixteen rows: `smtp_password`, `saml_signed_required`, and fourteen step-up rows. The fourteen are every step-up key whose
name starts `saml_` or `oidc_`: twelve shown keys (`saml_enabled`, `saml_sign_requests`, `saml_auth_time_attribute`, `saml_metadata_url`,
`saml_metadata_xml`, `saml_cert_pem`, `saml_mfa_profile`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`,
`oidc_redirect_url`, `oidc_mfa_profile`) and the two step-up secrets (`saml_key_pem`, `oidc_client_secret`). No
other row carries it. (src: backend/internal/domain/admin/settings.go#SettingPolicy.SessionRead) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly)

Counted in the code at the pinned commit: `KnownKeys()` returns 87, `StepUpKeys()` 30, `ServerKeptKeys()` 11 (server and route writers together) and `SecretKeys()` 6. (src: backend/internal/domain/admin/settings.go#KnownKeys) (src: backend/internal/domain/admin/settings.go#StepUpKeys) (src: backend/internal/domain/admin/settings.go#ServerKeptKeys) (src: backend/internal/domain/admin/settings.go#SecretKeys) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow)

### Copy-recipient keys (1.3.0, #696)

The rules these keys govern are in [[copy-recipients]]. Seven keys, all **session** writers and **shown** in the dump (`settingPolicy`, `backend/internal/domain/admin/settings.go`). Each is a row of `settingPolicy` and nothing is seeded for them: an absent key reads as its default, and migration 000079 (`ticket_ccs`) writes no row. The three switches are JSON booleans, checked on write, so a string or a null is refused and never stored (`handler_admin_settings.go`, the loop over `KeyGuestCCEnabled`, `KeyTicketCCEnabled` and `KeyTicketCCAttachmentsEnabled`). The three limits and the guest day are integers, refused with `400 bad_request` outside their range (the loop in `handler_admin_settings.go` over the six integer keys).

| Key | Type and range | Absent or damaged reads as | Reader |
|---|---|---|---|
| `ticket_cc_enabled` | boolean | off (an upgraded install starts with copies off); refused without email | `Service.TicketCCEnabled` (`domain/admin/service.go`) |
| `guest_cc_enabled` | boolean, the guest position "Copy recipients only" | off; refused without email | `Service.GuestCCEnabled`, `Service.ReadGuestSwitches` (the guest position, `GuestSwitches.Position`) |
| `ticket_cc_attachments_enabled` | boolean, "Allow file uploads from copy recipients" (S8) | off, on every install (absent reads off; setup does not write it) | `Service.TicketCCAttachmentsEnabled` |
| `ticket_cc_max_per_ticket` | integer 1 to 25 | 10 | `Service.TicketCCMaxPerTicket` |
| `ticket_cc_adds_per_hour` | integer 1 to 50 | 10 | `Service.TicketCCAddsPerHour` |
| `ticket_cc_new_per_address_per_day` | integer 1 to 20 | 3 | `Service.TicketCCNewPerAddressPerDay` |
| `ticket_cc_guest_adds_per_day` | integer 4 to 1000: the copies the whole guest side may add in a day | 100 | `Service.TicketCCGuestAddsPerDay` |

An unreadable or out-of-range limit reads as its default, never as a permissive value. `guest_cc_enabled` is in the viewer snapshot (`server/viewer.go`) and in `/site`. Setup writes the two position and copies switches on only when email is configured (`setupstore.go`); it does not write `ticket_cc_attachments_enabled`.

**Copy reach.** The copy switch and the guest position together decide how far a copy row reaches its ticket (`admin.CopyReachOf`, carried on the viewer as `viewer.CopyReach`): `none` when `ticket_cc_enabled` is off or the position is Off (neither `guest_submission_enabled` nor `guest_cc_enabled`); `account tickets` when the position is "Copy recipients only" (`guest_cc_enabled` on, `guest_submission_enabled` off), where a copy reaches the tickets of accounts and not a guest's ticket; `all` when guest submission is on. A copy reaches a guest's ticket only under `all`. (src: backend/internal/domain/admin/service.go#CopyReachOf) (src: backend/internal/domain/viewer/viewer.go#CopyReach.Reaches) (test: backend/internal/domain/admin/guest_switches_test.go#TestCopyReachOf) (test: backend/internal/domain/viewer/viewer_test.go#TestCopyReach_Reaches)

## Who may write, and the route

The routes that read and write settings are administrator-only. `GET /api/v1/admin/settings` needs
`admin.settings.read`. `PATCH /api/v1/admin/settings` needs `admin.settings.write`, which the capability table grants to the administrator persona with a session cell and to nothing else (src: backend/internal/domain/capability/table.go#table). Staff and requesters are refused. A machine credential is refused every write. An administrator's API key that holds the `settings:read` scope may call the two GET routes; an OAuth client may not, and gets `403 forbidden` (src: backend/internal/domain/capability/table.go#table). A key that holds `settings:write` (no longer offered, still accepted) reads as one with `settings:read`. A key's dump leaves out the twelve session-only rows (the ten SAML and OIDC values and the two `<key>_set` flags) (rule 7); the policy route is not filtered. The parity record is `backend/internal/server/testdata/parity/rest.golden`, rows for `GET /api/v1/admin/settings` and `GET /api/v1/admin/settings/policy`. `GET /admin/settings/policy` returns the step-up and server-kept key lists so the settings page can show a lock beside each step-up field (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettingsPolicy).

## Rules

1. A key is a setting only if it has a row in the policy table. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow)
2. Every row gives exactly one writer and one dump class, and says whether the key is session-only read (true on the twelve SAML and OIDC rows, false on every other). (src: backend/internal/domain/admin/settings.go#SettingPolicy.SessionRead) (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/domain/admin/settings.go#Writer) (src: backend/internal/domain/admin/settings.go#Dump) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
3. PATCH refuses a body that names any key the table does not know, with `400 unknown_setting`, and stores none of it. The refusal names the first unknown key in sorted order. The read-only check (rule 4) runs first, so a body with both an unknown key and a server-kept key is refused for the server-kept one. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody)
4. PATCH refuses a server-kept key with `400 readonly_setting`, and refuses any key ending in `_set` the same way, because that suffix belongs to the dump's presence flags. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/settings.go#IsServerKeptKey) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag)
5. PATCH asks for a fresh proof of identity when the body names any step-up key, after the unknown-key and read-only checks and before any value is read or validated. A session whose proof of identity is older than 15 minutes, or that has none, gets `403 reauth_required`. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)") (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)
6. A machine credential (API key or OAuth client) is refused every settings write. An administrator's API key that holds `settings:write` passes the scope check and is refused `403 session_required` by `DenyMachineCredentials` on the route. The handler refuses a machine caller with the same `403 session_required` before it reads the body, so the rule holds if the route is ever opened. The route answers the other machine callers first: an administrator's API key without `settings:write` gets `403 insufficient_scope`, and a staff member's API key and an OAuth client get `403 forbidden` (see the parity golden under Interfaces). No key is writable by a machine. (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey)
7. The settings dump is an allow-list. A stored row whose key has no policy row, or whose writer is `server` (`hidden`), is left out. A machine credential (an administrator's API key that may read settings) is also not shown the twelve session-only rows, the SAML and OIDC keys (`SettingPolicy.SessionRead`), nor their `<key>_set` flags; a session is shown them. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (src: backend/internal/domain/admin/settings.go#SettingPolicy.SessionRead) (spec: DESIGN.md, section "Credential Scopes") (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsDump_IsAnAllowList) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
8. A write-only secret never appears in the dump. The dump says whether a non-blank value is stored, as `<key>_set`, and every declared secret gets a flag even when no row exists, except that a machine credential gets no flag for the two session-only secrets (`saml_key_pem`, `oidc_client_secret`; rule 7). A key's dump therefore carries three flags, the three reputation keys. (src: backend/internal/server/handler_admin_settings.go#hasSecretValue) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_ReportWhetherASecretIsSetWithoutReturningIt) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsDump_IsAnAllowList) (test: backend/internal/server/parity_rest_test.go#TestParityMatrix_REST)
9. A stored secret that is only whitespace reads as not set. A stored value that is not a JSON string reads as set. A stored secret that does not open (damaged, or sealed under another `SESSION_SECRET`) is left out of the store's listing, so its flag reads false. (src: backend/internal/server/handler_admin_settings.go#hasSecretValue) (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_ReportWhetherASecretIsSetWithoutReturningIt)
10. Every secret key is redacted in an audit diff, before and after. (src: backend/internal/domain/audit/audit.go#Redact) (test: backend/internal/server/audit_redact_secretsettings_test.go#TestRedact_CoversEverySecretSettingKey)
11. A choice key (a key with a fixed list of values) reports in the dump the value that its reader would use, not the stored bytes. A stored value the list refuses shows as the reader's fallback, or as unset when the setting has no fallback. (src: backend/internal/server/handler_admin_settings.go#choiceSetting.inForce) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DumpReportsEveryChoiceSettingInForce)
12. A damaged choice setting does not block a save of other keys, because the PATCH checks only the keys in the body. (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DamagedChoiceSettingDoesNotBlockOtherSaves)
13. A value the PATCH refuses is refused with `400` and a code, and never silently rewritten to a default. The code for a null, a wrong JSON type, or a value of the right type that the key's rule refuses: the twelve choice settings (the keys in `choiceSettings`) use the setting's own code for all three; a reputation toggle, or a provider's key while that provider is on, uses `invalid_reputation_config`; `site_short_name` uses `invalid_site_short_name` for all three; `ticket_prefix` uses `invalid_ticket_prefix` for a null or a value that fails the rule, and `bad_request` for a value that is not a string; the two auto-assign keys use `invalid_auto_assign` for a wrong type or a refused id, and a null clears them; `attachment_allowed_types`, `attachment_scan_address` and `allowed_email_domains` use their own codes for a value of the right type that fails (`invalid_allowed_types`, `invalid_scanner_address`, `invalid_allowed_email_domains`), and `bad_request` for a null or a wrong type where they check it; `reopen_target_status_name` uses `bad_request` for a null or a non-string and `invalid_reopen_target` for `Resolved` or `Closed`; every other checked key uses `bad_request`. Rule 14, `https_required` and `site_name_too_long_for_email` are refusals of a value of the right type in a given state. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/server/handler_admin_settings.go#refuseNullSetting) (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting) (test: backend/internal/server/handler_admin_settings_null_test.go#TestSettings_NullIsRefusedForToggleAddressAndTypes)
14. Turning on self sign-up, guest submission, or a copy-recipient switch (`guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`) is refused with `400 email_required` while email is not configured, because the person needs an email to finish. The check compares with the stored value, so a save that leaves an already-on switch alone is not refused. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/service.go#Service.SelfSignupEnabled)
15. Turning on a commercial reputation provider is refused with `400 invalid_reputation_config` unless a key for it is saved in the same write or already stored. CIRCL needs no key and is never refused for that reason. (src: backend/internal/server/handler_admin_settings.go#validateReputationConfig) (src: backend/internal/domain/admin/settings.go#ReputationSettingKeys) (test: backend/internal/server/handler_admin_settings_damaged_test.go#TestSettings_ReputationRefusalsAreUnchanged)
16. `Service.TicketScopeEnforced` reads a missing or unreadable `ticket_scope_enforced` as off, and a stored value that is not a boolean (a JSON null included) as on, except the text `"true"` or `"false"`, which says what it says. The viewer snapshot reads a missing row as off and a stored non-boolean as on too, but a read fault there is an error (rule 20). (src: backend/internal/domain/admin/service.go#Snapshot.TicketScopeEnforced) (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom)
17. Four keys were added and retired inside the 1.3.0 beta and never shipped: `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`. They are not known keys: PATCH refuses them as `unknown_setting` (rule 3), and the dump does not list them. Migration 000080 deletes any row a beta database holds for them. (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:5) (src: backend/internal/domain/admin/settings.go#IsKnownKey)
18. A change to a step-up setting is audited as `security_settings_changed`, by name only, in the save's transaction ([[audit]] edge case 16). The `audit_mask_requester_names` change is audited by the PATCH handler itself, as `audit_mask_changed` with entity type `setting` and an entity id derived from the key name. The entry is written only when the value in force (what `Service.AuditMaskRequesterNames` reads) changed and an audit store is wired. (src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
19. The audit-retention value is clamped to 36525 days when read, as well as refused above that when written, so a value that reaches the table by another route cannot wrap the sweep's cutoff. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (src: backend/internal/domain/admin/settings.go#AuditRetentionMaxDays)
20. Most readers answer the key's default when there is no row, the read fails or the value does not parse. The exceptions are listed here so that none is missed. The sign-in, sign-up, guest, key-creation and upload readers answer their default for no row, and an error for a read fault, so that the caller fails closed (#755): `api_key_max_lifetime_years` (`ReadAPIKeyMaxLifetimeYears`, 500 and no key), `attachment_scan_address` and `attachment_scan_policy` (`ReadAttachmentScanAddress` and `ReadAttachmentScanPolicy`, 500 and nothing stored; their display forms fall back to the derived default), `saml_enabled` (`ReadSAMLEnabled`), `mfa_enabled`, `mfa_enforced_roles` and `passkey_required_roles` (through `MFARequiredFor` and `PasskeyRequiredFor`), `guest_submission_enabled` (`ReadGuestSubmission`), the five switches `guest_submission_enabled`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled` and `guest_attachments_enabled` (`ReadGuestSwitches`), and `allowed_email_domains` (`ReadAllowedEmailDomains`). A security setting whose stored value cannot be decoded does not answer its default: `admin.InForce` gives the strict value or refuses (rule 21). (src: backend/internal/domain/admin/service.go#Service.Snapshot) The four SAML configuration keys `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem` and `saml_key_pem`, when read together by `SAMLSettings` for a SAML reload or the hourly refresh, read as `""` for no row or a value that is not a string, and return an error for a read fault, so the reload keeps the SAML that is running rather than unloading it. The eight keys of the viewer snapshot (`viewerSettings` in `server/viewer.go`: `guest_submission_enabled`, `guests_show_types`, `guests_show_items`, `users_show_items`, `ticket_scope_enforced`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`) read as off for no row or a non-boolean (except `ticket_scope_enforced`, below), and a read fault fails the viewer build, which `BuildViewer` answers `500 internal_error`. `site_name` and `site_short_name` (`SiteNames`) always answer a printable name (the defaults for unset, blank or unreadable) and also return the read or parse error, not set for a missing row, for the caller to log. Then: `sla_enabled` and `sla_alerts_enabled` return an error and have no default (the SLA sweep skips its tick); `mcp_enabled` answers true with no row, and returns an error for a stored non-boolean or a read fault; `mcp_connections_enabled` read through `ReadMCPConnectionsEnabled` (the `/mcp` path) answers false with no row, and returns an error for a stored non-boolean or a read fault, while `MCPConnectionsEnabled` reads every error as off; `mcp_connection_redirect_hosts` returns an error on a read fault, so its caller fails closed; `ticket_scope_enforced` reads a stored non-boolean other than the text `"false"` as on, not as its default of off (rule 16); `attachment_scan_policy` has no fixed default (it is `required` where a scanner address exists, else `off`). (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (test: backend/internal/server/quiet_readers_static_test.go#TestQuietSettingReaders_DecideNothing) (src: backend/internal/domain/admin/service.go#Service.SAMLSettings) (src: backend/internal/domain/admin/service.go#Service.Snapshot) (src: backend/internal/server/viewer.go#viewerSettings) (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/domain/admin/service.go#Service.SiteNames) (src: backend/internal/domain/admin/service.go#Service.SLAAlertsEnabled) (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (src: backend/internal/domain/admin/service.go#Service.readFlag) (src: backend/internal/domain/admin/service.go#Service.ReadGuestSwitches)

21. A security setting whose stored value cannot be decoded, a stored `null` included, is enforced strictly: `mfa_enabled`, `saml_enabled`, `saml_sign_requests`, `ticket_scope_enforced` on; `self_signup_enabled`, `open_registration_enabled` off; `mfa_enforced_roles`, `passkey_required_roles` every role; `allowed_email_domains`, `attachment_scan_address` refused; `trusted_networks` nobody; `attachment_allowed_types` nothing; `attachment_scan_policy` `required`; `api_key_max_lifetime_years` 1; `password_rehash_grace_days` 1; `password_rehash_started_at` long past. The security warnings list them, and saving the setting repairs it. A switch among them stored as the text `"true"` or `"false"`, as releases before 1.3.0 accepted, reads as what it says, except `"true"` for `self_signup_enabled` and `open_registration_enabled`, which stays off and is reported. An administrator locked out by one recovers with `server unlock <email>` on the server, which for an administrator also takes `admin` off `passkey_required_roles`, readable or not. (spec: DESIGN.md, section "Other protections")

## Edge cases

1. A PATCH with two bad values names whichever the handler checks first, in the handler's fixed order; the order is part of the response. (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_PatchRefusalPrecedenceIsUnchanged)
2. The older boolean keys given a string or a null are refused, not stored as they are. (test: backend/internal/server/handler_admin_settings_types_test.go#TestSettings_TheOlderKeysAreTypeChecked)
3. A null is refused for every key a client may write except the two auto-assign keys, where a null clears the setting, and not always by its own code. A boolean such as `guest_submission_enabled` gets `bad_request`; a reputation toggle gets `invalid_reputation_config`; a choice key gets its own code (see rule 13). (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssignGroup_SaveIsChecked) (test: backend/internal/server/handler_admin_routing_test.go#TestAutoAssignUsers_SaveIsChecked) (test: backend/internal/server/handler_admin_settings_types_test.go#TestSettings_TheOlderKeysAreTypeChecked) (test: backend/internal/server/handler_guest_submission_settings_test.go#TestUpdateSettings_RejectsNullGuestSubmissionEnabled) (test: backend/internal/server/handler_admin_settings_null_test.go#TestSettings_NullIsRefusedForToggleAddressAndTypes)
4. A new `site_name` is refused with `400 site_name_too_long_for_email` when a stored email template's HTML part would newly pass 100 KiB with that name, because the name is printed in each email's header and footer. The name itself has no length limit: a 1500-character name is accepted when no template prints it. The cases this check lets through are edge case 18. (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ALongSiteNameThatWouldBreakAHeaderIsRefused) (test: backend/internal/server/handler_admin_email_templates_html_test.go#TestEmailTemplatesHTML_ALongSiteNameIsFineWhenNoTemplatePrintsIt)
5. `attachment_max_mb` outside 1 to 100, or not an integer, is refused, not clamped. (test: backend/internal/server/handler_attachment_max_setting_test.go#TestAttachmentMaxMBSetting_RefusesWhatIsNotAnIntegerInRange)
6. `guest_attachment_max_mb` above the instance per-file limit as it will be after this write is refused. Lowering the instance limit later keeps the guest figure, and the handler takes the lower of the two. (test: backend/internal/server/handler_attachment_max_setting_test.go#TestGuestMaxMBSetting_CannotExceedTheOverallLimit)
7. `api_key_max_lifetime_years` of 0 or 6 is refused with `400 bad_request`. Only 1 to 5, or -1 for no limit, is accepted. (test: backend/internal/server/handler_apikey_lifetime_test.go#TestAPIKeyMaxLifetimeSetting)
8. `passkey_required_roles` that would lock the saving administrator out of their own account is refused. (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout)
9. A service user in `auto_assign_user_ids` is refused with `400 invalid_auto_assign`. The same code is given to an id that is not a UUID, an id with no user, and a user who is neither staff nor administrator. A disabled account is accepted. (test: backend/internal/server/service_account_guards_test.go#TestServiceAccount_RefusedInAutoAssignUserIDs)
10. A staff email override that is not `user`, `on` or `off` is refused, and a damaged stored value defers to the person's own switch. (test: backend/internal/server/handler_staff_email_settings_test.go#TestStaffEmailOverride_ADamagedValueDefersToTheUser)
11. After the 1.3.0 migration on an upgraded install, the staff email overrides read `off` until an administrator switches them on. (test: backend/internal/database/migration_000052_staff_email_off_test.go#TestMigration052_UpgradedInstallStartsWithStaffEmailOff) (test: backend/internal/server/handler_staff_email_settings_test.go#TestStaffEmailOverride_AfterUpgradeMigrationShowsOffAndCanBeSwitchedOn)
12. A `ticket_prefix` that fails the rule (lower case, a hyphen, nine characters, empty, punctuation) is refused with `400`, and a stored invalid prefix falls back to `GHD` when a ticket is created. (test: backend/internal/server/handler_ticket_prefix_test.go#TestUpdateSettings_RejectsInvalidTicketPrefix) (test: backend/internal/server/handler_ticket_prefix_test.go#TestTicketPrefix_InvalidFallsBack)
13. Changing `ticket_prefix` does not rewrite numbers already issued. (test: backend/internal/server/handler_ticket_prefix_test.go#TestTicketPrefix_ExistingNumbersAreNotRewritten)
14. `site_short_name` with a control, format or line-separator character (for example a zero-width space or U+2028), a number, a boolean or a null is refused with `400 invalid_site_short_name`. Surrounding space is trimmed first, and the length is counted in characters. (src: backend/internal/domain/admin/service.go#ValidSiteShortName) (test: backend/internal/domain/admin/site_short_name_test.go#TestValidSiteShortName) (test: backend/internal/server/handler_site_icon_test.go#TestUpdateSettings_SiteShortName)
15. An `attachment_allowed_types` entry that is a string but fails `^\.[a-z0-9]{1,16}$` (such as `exe` with no leading dot, `.PDF` in capitals, an empty string, `.` alone, or seventeen characters after the dot) is refused with `400 invalid_allowed_types`, naming the entry, and the whole write is refused. An entry that is not a string, and a value that is not an array, are `400 bad_request`. (src: backend/internal/server/handler_admin_settings.go#attachmentExtPattern) (test: backend/internal/server/handler_attachments_allowlist_test.go#TestSettings_RefusesAnInvalidAllowedTypeAndNamesIt) (test: backend/internal/server/handler_attachments_allowlist_test.go#TestSettings_AnInvalidAllowedTypeRejectsTheWholeWrite)
16. `mcp_connection_redirect_hosts` with more than 50 entries is refused `400 bad_request` naming the count ("may hold at most 50 entries; it was sent N"); an entry the allow-list parser refuses is refused `400 bad_request` naming the first such entry. A null, a non-array and a non-string entry are `400 bad_request`. (test: backend/internal/server/handler_admin_settings_connections_test.go#TestSettings_RedirectHostsValidation)
17. Turning `mcp_connections_enabled` on, from a stored off, while `BASE_URL` cannot be the OAuth address is refused `400 https_required`, and the message names the reason, for example plain `http` on a host that is not a loopback one, or a path. Saving `false` is not refused. (test: backend/internal/server/handler_admin_settings_connections_test.go#TestSettings_HTTPSRequired)
18. The site-name email check does not refuse a save when a stored email template's HTML part was already over 100 KiB with the old name, or when the template list cannot be read. A `site_name` that is not a JSON string passes this check and is refused `bad_request` by the string check (order item 29a). (src: backend/internal/server/handler_admin_email_templates.go#Server.refuseSiteNameTooLongForEmail)

> [!question] No test pins this.

## Key catalogue

Each table row is one key. "Absent reads as" is what its reader returns when there is no row. Each
group cites the policy table, which holds the writer and dump class of every key in it, and
the session-only read mark of the twelve SAML and OIDC keys and the SMTP password.
Groups follow the feature that owns them. A key with two owners is listed once, under the first.

### Sign-in and identity (20 keys)

Policy: (src: backend/internal/domain/admin/settings.go#settingPolicy). Validation in the PATCH handler: (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings).

| Key | Value and PATCH check | Absent reads as | Writer, dump | Read by | Owner |
|---|---|---|---|---|---|
| `saml_enabled` | boolean; a string or null is refused | `false` (seeded `false`) | step-up, shown, session-only read | `Service.SAMLEnabled`, `Service.ReadSAMLEnabled` | [[saml]] |
| `saml_metadata_url` | string; a null, a wrong type, or a non-empty value that is not an https URL is refused (`bad_request`). The SSO guard also runs (see below) | `""` | step-up, shown, session-only read | `Service.SAMLSettings` | [[saml]] |
| `saml_metadata_xml` | string; a null or a wrong type is refused (`bad_request`). The XML is parsed and refused when it does not parse or is too large (see below) | `""` | step-up, shown, session-only read | `Service.SAMLSettings`, `Service.GetSAMLMetadataXML` | [[saml]] |
| `saml_cert_pem` | string; a null or a wrong type is refused (`bad_request`). The SSO guard also runs (see below). Written with `saml_key_pem` by `Store.SetSAMLSPPair` | `""` | step-up, shown, session-only read | `Service.SAMLSettings` | [[saml]] |
| `saml_key_pem` | string, write-only secret; a null or a wrong type is refused (`bad_request`) by the SSO guard (see below) | not set | step-up, flag, session-only read | `Service.SAMLSettings` | [[saml]] |
| `saml_sign_requests` | boolean; a string or null is refused; `false` while it is on is `409 saml_signing_stays_on` (`server saml-signing-off` turns it off) | on from setup; an upgrade has no row, which reads off | step-up, shown, session-only read | `Service.ReadSAMLSignRequests` | [[saml]] |
| `saml_signed_required` | what the administrator's confirmation covers (provider entity ID, sign-on addresses, our entity ID), `""` for none; written only by `PUT /admin/saml`, a PATCH is refused `readonly_setting` | none | route, hidden, session-only read | `Service.ReadSAMLSignedRequired` | [[saml]] |
| `saml_auth_time_attribute` | string; a null or a wrong type is refused `bad_request`; blanks around it are ignored. The SAML attribute that carries the sign-in time a re-authentication is judged by, in seconds since 1970 | none: `AuthnInstant` is read. A stored value that is not a string, or a read that fails, fails the re-authentication | step-up, shown, session-only read | `Service.ReadSAMLAuthTimeAttribute` | [[saml]] |
| `saml_mfa_profile` | `none`, `standard`, `entra` or `entra-pki-only`; null, a wrong type, an empty string and any other value are refused `invalid_saml_mfa_profile` (#538) | `none` (an unset row, or a stored value that is not one of the four, reads as `none`: the profile that recognises least) | step-up, shown, session-only read | `Service.SAMLMFAProfile`, `auth.SAMLAuthnContextMFA` | [[saml]] |
| `oidc_mfa_profile` | `none`, `standard` or `factors`; null, a wrong type, an empty string and any other value are refused `invalid_oidc_mfa_profile`. It sets which of the provider's `amr` and `acr` claims may say a second factor ran: `none` reads `amr` as written (`mfa`, `fido`, `hwk`), `standard` adds the `acr` value of the REFEDS MFA profile, `factors` adds an `amr` that names two different factor classes (as Keycloak sends `pwd` and `otp`) | `none` (an unset row, or a stored value that is not one of the three, reads as `none`: the profile that recognises least) | step-up, shown, session-only read | `Service.OIDCMFAProfile`, `claims.AssertedMFAUnder` | [[oidc]] |
| `oidc_enabled` | boolean; a null or a wrong type is refused (`bad_request`). Also refused by the SSO guard when OIDC would be on with a blank issuer, client id or secret, or when no administrator would be able to sign in (see below) | `false` (seeded `false`) | step-up, shown, session-only read | `Service.OIDCSettings` | [[oidc]] |
| `oidc_issuer_url` | string; a null or a wrong type is refused (`bad_request`). The SSO guard also runs (see below) | `""` (seeded) | step-up, shown, session-only read | `Service.OIDCSettings` | [[oidc]] |
| `oidc_client_id` | string; a null or a wrong type is refused (`bad_request`). The SSO guard also runs (see below) | `""` (seeded) | step-up, shown, session-only read | `Service.OIDCSettings` | [[oidc]] |
| `oidc_client_secret` | string, write-only secret; a null or a wrong type is refused (`bad_request`) by the SSO guard (see below) | `""` (seeded) | step-up, flag, session-only read | `Service.OIDCSettings` | [[oidc]] |
| `oidc_redirect_url` | string; the PATCH refuses a null or a non-string (`bad_request`; `""` clears it), a NUL, invalid UTF-8 and a lone surrogate, and it is not read by the SSO guard | `""` (seeded by 000016) | step-up, shown, session-only read | `Service.OIDCSettings` | [[oidc]] |
| `mfa_enabled` | boolean | `false` (seeded `false`) | step-up, shown | `Service.MFAEnabled`, `Service.MFARequiredFor` | [[mfa-totp]] |
| `mfa_enforced_roles` | JSON array of strings. Each entry must be `admin`, `staff` or `user` (`bad_request`), except a name already in the stored list, which is let through so that the settings page, which sends the list back, can still save | `[]` (seeded); absent reads as none | step-up, shown | `Service.ReadMFAEnforcedRoles`, `Service.MFARequiredFor` | [[mfa-totp]] |
| `passkey_required_roles` | JSON array; each entry must be `admin`, `staff` or `user` (`bad_request`). A save is refused (`bad_request`) only when it newly lists the saver's own role and the saver holds no passkey; a removal, or a list that already named the role, is never refused by this rule | `[]` (seeded) | step-up, shown | `Service.PasskeyRequiredRoles`, `Service.PasskeyRequiredFor` | [[passkey-required-roles]] |
| `self_signup_enabled` | boolean; turning it on is refused while email is off | `false` | step-up, shown | `Service.SelfSignupEnabled` | [[self-service-signup]] |
| `open_registration_enabled` | boolean | `false` | step-up, shown | `Service.OpenRegistrationEnabled` | [[self-service-signup]] |
| `allowed_email_domains` | JSON array of strings; each must be ASCII (`xn--` form for an internationalised name). A null or a value that is not an array of strings is refused (`bad_request`). A save of a non-empty list also runs the SSO guard (see below): the list applies to every SAML and OIDC sign-in, so it is refused when no active administrator would be able to sign in, and it answers a warning that names the administrators it excludes | `[]`, which is unrestricted; a stored value that is not an array of strings, `null` included, refuses | step-up, shown | `Service.ReadAllowedEmailDomains` | [[self-service-signup]] |
| `trusted_networks` | JSON array of at most 50 addresses or CIDR ranges, none wider than /8 (IPv4) or /32 (IPv6; /7 inside `fc00::/7`), else `invalid_trusted_networks`; a list holding the caller's address while that address looks like a proxy is `trusted_network_is_proxy` | `[]`, nobody exempt; an unreadable list exempts nobody (rule 21) | step-up, shown | `Service.ReadTrustedNetworks` at each sign-in | [[local-auth-and-passwords]] |
| `password_rehash_grace_days` | integer 1 to 365; outside that is refused | `30` (`PasswordRehashGraceDefault`) | step-up, shown | `Service.PasswordRehashGraceDays` | [[local-auth-and-passwords]] |
| `password_rehash_started_at` | RFC 3339 string, written once by migration 000044 with the time it ran; the PATCH refuses it | none; then no deadline and nothing is refused | server, hidden | `Service.PasswordRehashDeadline` | [[local-auth-and-passwords]] |

**The SSO guard.** `ssoSettingsWarning` runs on every PATCH, after the per-key checks and before any value is written (see Flows). It does its work when the body names any of `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem` or `saml_key_pem`, any of `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id` or `oidc_client_secret`, or `allowed_email_domains`. It does not act for `oidc_redirect_url`, `saml_enabled` or the two MFA profile keys. It type-checks each of those keys in the body, and a null or a wrong type is `400 bad_request`. Then it refuses:

- A non-empty `saml_metadata_url` that is not an https URL (`bad_request`, naming `saml_metadata_url`), and a metadata URL the body sets that cannot be loaded as identity provider metadata (`bad_request`, a fixed message: the fetch error goes to the log only).
- SAML metadata given both as a URL and as XML, or XML that does not parse or is too large. The refusal text is the one the dedicated SAML endpoint gives, but the PATCH answers with the `bad_request` code, not that endpoint's codes (`saml_metadata_conflict`, `invalid_saml_metadata`, `saml_metadata_too_large`).
- An `oidc_issuer_url` that is not an https URL with a host (`invalid_url`), unless it is blank or the one already stored (a 1.2 install may hold an http issuer, which keeps loading and is warned about).
- `oidc_enabled` true with a blank issuer URL, client id or client secret (`invalid_oidc_config`), and an enabled OIDC configuration whose provider cannot be built from the merged values (`invalid_oidc_config`, a fixed message: the fetch error goes to the log only).
- A change that leaves every active administrator without a way to sign in (`user.ErrWouldOrphanInstance`). The count includes the allowed-domain list as the save leaves it: the list the body carries, or the stored one. The stored list is read only when the body touches SAML or OIDC and does not carry a list, so an unreadable one does not block the save that replaces it. When only some administrators would be left without a way in, the save goes ahead and the response carries a warning that names them, and a saved non-empty domain list adds a warning naming the administrators it takes single sign-on from (those off the list and not exempt), and which of them have no password. A body that carries only the domain list gets the same refusal and warning from the live reachability of SAML and OIDC.

All of these answer `400`; the OIDC refusals carry their own codes (`invalid_url`, `invalid_oidc_config`) and every other refusal is `bad_request`. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard) (src: backend/internal/server/handler_admin_sso_guard.go#oidcIssuerRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_SSOGuardCountsTheDomainList) (test: backend/internal/server/handler_admin_saml_load_refusal_test.go#TestPatchSettings_RefusesASAMLMetadataURLThatCannotBeLoaded) (test: backend/internal/server/sso_oidc_fetch_test.go#TestPatchSettings_RefusesAnOIDCSaveThatCannotBeLoaded)

### Machine access, API keys and MCP (5 keys)

| Key | Value and PATCH check | Absent reads as | Writer, dump | Read by | Owner |
|---|---|---|---|---|---|
| `staff_can_create_api_keys` | boolean | `false` | step-up, shown | `Service.StaffCanCreateAPIKeys` | [[api-keys]] |
| `api_key_max_lifetime_years` | integer 1 to 5, or -1 for no limit; 0 and 6 are refused | `2` (`APIKeyMaxLifetimeDefault`) | step-up, shown | `Service.ReadAPIKeyMaxLifetimeYears` when a key is created (a read fault answers 500 and makes no key, because the default can be longer than the limit an administrator set); `Service.APIKeyMaxLifetimeYears`, its display form that falls back to the default, for `GET /me` and the key lists. Enforced when a key is created, never when one is used | [[api-keys]] |
| `mcp_enabled` | boolean | on: `Service.MCPEnabled` answers true when there is no row; a stored non-boolean is an error | session, shown | `Service.MCPEnabled` (the MCP endpoint and the connections path) | [[mcp-server]] |
| `mcp_connections_enabled` | boolean; turning it on is refused `https_required` when `BASE_URL` cannot be the OAuth address | `false`; setup writes it on a fresh install, `true` when `BASE_URL` is usable and `false` otherwise | step-up, shown | `Service.MCPConnectionsEnabled`, `Service.ReadMCPConnectionsEnabled` | [[mcp-connections]] |
| `mcp_connection_redirect_hosts` | JSON array of at most 50 entries, each an allow-list form that `connection.ParseAllowList` accepts | no restriction; an unreadable value fails closed | step-up, shown | `Service.MCPConnectionRedirectHosts` (src: backend/internal/server/oauth_register.go#Server.redirectAllowList) | [[mcp-connections]] |

Policy and checks: (src: backend/internal/server/handler_admin_settings_connections.go#Server.refuseConnectionSettings) (src: backend/internal/domain/connection/allowlist.go#MaxAllowListEntries).

### Guests, visibility and ticket scope (12 keys)

| Key | Value and PATCH check | Absent reads as | Writer, dump | Read by | Owner |
|---|---|---|---|---|---|
| `guest_submission_enabled` | boolean; null and non-boolean are refused (#177); turning it on is refused while email is off | `false` (seeded `false`) | session, shown | `Service.GuestSubmissionEnabled`, `Service.ReadGuestSubmission`, `Service.ReadGuestSwitches`, `viewerSettings` in `backend/internal/server/viewer.go` | [[guest-access]] |
| `guest_attachments_enabled` | boolean | `false`; always false while guest submission is off | session, shown | `Service.GuestAttachmentsEnabled`, `Service.GuestUploadsSwitch`, `Service.ReadGuestSwitches` | [[attachment-upload-and-storage]] |
| `guest_attachment_max_mb` | integer 1 to the instance per-file limit as it will be after this write; anything else is refused | `5` (`GuestAttachmentMaxMBDefault`); a stored value out of 1 to 100 reads as 5 | session, shown | `Service.GuestAttachmentMaxMB` | [[attachment-upload-and-storage]] |
| `guest_attachment_max_per_ticket` | integer 1 to 50 | `5` | session, shown | `Service.GuestAttachmentMaxPerTicket` | [[attachment-upload-and-storage]] |
| `guest_attachment_uploads_per_hour` | integer 1 to 30 | `3` | session, shown | `Service.GuestAttachmentUploadsPerHour` | [[attachment-upload-and-storage]] |
| `users_show_items` | boolean | `false` on a fresh install; an upgraded install has it stored `true` by 000082 | session, shown | `Service.UsersShowItems`, `viewerSettings`, then `catalogue.VisibleLevels` (src: backend/internal/domain/catalogue/catalogue.go#VisibleLevels) | [[viewer-layer]] |
| `guests_show_types` | boolean | `false` on a fresh install; an upgraded install has it stored `true` by 000082 | session, shown | `Service.GuestsShowTypes`, `viewerSettings`, `catalogue.VisibleLevels` | [[viewer-layer]] |
| `guests_show_items` | boolean; needs `guests_show_types` as well | `false` on a fresh install; an upgraded install has it stored `true` by 000082 | session, shown | `Service.GuestsShowItems`, `viewerSettings`, `catalogue.VisibleLevels` | [[viewer-layer]] |
| `ticket_scope_enforced` | boolean | `false`; a stored non-boolean reads as `true` | session, shown | `Service.TicketScopeEnforced`, `Snapshot.TicketScopeEnforced`, `viewerSettings` | [[groups-and-scope]] |
| `staff_can_view_ticket_change_history` | boolean | `false` | session, shown | `Service.StaffCanViewTicketChangeHistory` | [[audit]] |
| `staff_can_view_follow_audit` | boolean | `false` | session, shown | `Service.StaffCanViewFollowAudit` | [[followers-and-activity]] |
| `available_queue_roles` | JSON array; each entry is `admin` or `staff`, anything else is refused | none: only administrators may open the Available view | session, shown | `Service.AvailableQueueRoles`, `Service.AvailableQueueAllowed` | [[ticket-list-views-and-filters]] |

### Attachments (14 keys)

| Key | Value and PATCH check | Absent reads as | Writer, dump | Read by | Owner |
|---|---|---|---|---|---|
| `attachment_max_mb` | integer 1 to 100; refused otherwise | `25` (`AttachmentMaxMBDefault`) | session, shown | `Service.AttachmentMaxMB` | [[attachment-upload-and-storage]] |
| `attachment_allowed_types` | JSON array; each entry matches `^\.[a-z0-9]{1,16}$`. `null` is refused. An empty array means no attachments | the nine `DefaultAllowedTypes`: `.pdf .docx .xlsx .txt .log .jpg .jpeg .png .bmp`. An absent value means the default; one that cannot be decoded, `null` included, allows nothing | step-up, shown | `Service.AllowedTypes`, which treats `.jpg` and `.jpeg` as one pair | [[attachment-upload-and-storage]] |
| `attachment_scan_policy` | `off`, `required` or `permissive`; any other value is refused `invalid_scan_policy` | `required` where a scanner address exists, else `off`. A stored value that cannot be decoded reads as `required` | step-up, shown | `Service.ReadAttachmentScanPolicy` when an upload is scanned (a read fault refuses the upload with 500, never the derived default); `Service.AttachmentScanPolicy` (display form) and `Service.AttachmentScanPolicyExplicit` | [[attachment-scanning]] |
| `attachment_scan_address` | empty, `tcp://host:port`, or `unix://` followed by any non-empty text. A string in any other form is refused `invalid_scanner_address`. A null or a non-string is refused `bad_request` | the `CLAMAV_ADDR` environment value (`Config.ClamAVAddr`); a stored value that cannot be decoded refuses uploads | step-up, shown | `Service.ReadAttachmentScanAddress` through `Server.scanner` when an upload is scanned (a read fault refuses the upload with 500); `Service.AttachmentScanAddress` (display form) through `Server.scannerAt` | [[attachment-scanning]] |
| `attachment_infected_handling` | `refuse` or `quarantine`; anything else is refused | `refuse` | step-up, shown | `Service.InfectedHandling` | [[attachment-scanning]] |
| `attachment_mismatch_handling` | `refuse` or `wrap`; `quarantine` is refused, not read as `wrap` | `refuse` | step-up, shown | `Service.MismatchHandling` | [[attachment-upload-and-storage]] |
| `attachment_reputation_virustotal_enabled` | boolean; turning it on needs the key | `false` | session, shown | `Service.ReputationEnabled` | [[attachment-reputation]] |
| `attachment_reputation_metadefender_enabled` | boolean; turning it on needs the key | `false` | session, shown | `Service.ReputationEnabled` | [[attachment-reputation]] |
| `attachment_reputation_polyswarm_enabled` | boolean; turning it on needs the key | `false` | session, shown | `Service.ReputationEnabled` | [[attachment-reputation]] |
| `attachment_reputation_circl_enabled` | boolean; there is no key for CIRCL | `false` | session, shown | `Service.ReputationEnabled` | [[attachment-reputation]] |
| `attachment_reputation_virustotal_key` | string, write-only secret; trimmed on read. A null or a non-string is refused: `invalid_reputation_config` while its provider is on, `bad_request` while it is off; `""` clears it | not set | session, flag | `Service.ReputationKey` | [[attachment-reputation]] |
| `attachment_reputation_metadefender_key` | string, write-only secret; trimmed on read. A null or a non-string is refused: `invalid_reputation_config` while its provider is on, `bad_request` while it is off; `""` clears it | not set | session, flag | `Service.ReputationKey` | [[attachment-reputation]] |
| `attachment_reputation_polyswarm_key` | string, write-only secret; trimmed on read. A null or a non-string is refused: `invalid_reputation_config` while its provider is on, `bad_request` while it is off; `""` clears it | not set | session, flag | `Service.ReputationKey` | [[attachment-reputation]] |
| `attachment_reputation_refresh` | `weekly`, `biweekly`, `monthly`, `quarterly` or `never`; any other value is refused `invalid_reputation_refresh` | `biweekly`, which is 14 days. Weekly is 7, monthly 30, quarterly 90 and never 0 (no automatic re-check) | session, shown | `Service.ReputationRefresh`, `Service.ReputationRefreshInterval` | [[attachment-reputation]] |

Policy and PATCH checks for the attachment keys: (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#validateReputationConfig) (src: backend/internal/server/handler_admin_settings.go#validScannerAddr). Defaults: (src: backend/internal/domain/admin/service.go#DefaultAllowedTypes) (src: backend/internal/domain/admin/settings.go#AttachmentMaxMBDefault).

### Tickets, SLA, reopen, routing, audit and staff mail (14 keys)

| Key | Value and PATCH check | Absent reads as | Writer, dump | Read by | Owner |
|---|---|---|---|---|---|
| `ticket_prefix` | string of 1 to 8 uppercase letters or digits (`ValidateTrackingPrefix`); a null or a string that fails is refused `invalid_ticket_prefix`, a value that is not a string `bad_request` | `GHD` (`DefaultTrackingPrefix`) | session, shown | `Service.TicketPrefix` | [[ticket-model-and-statuses]] |
| `closed_reopen_policy` | `off`, `admin` or `staff_admin`; null and other values are refused | `off` | session, shown | `Service.ClosedReopenPolicy` | [[ticket-lifecycle]] |
| `reopen_window_days` | integer 0 or more; negative is refused | `7`, and 000001 seeds `7` | session, shown | `Service.ReopenWindowDays` | [[ticket-lifecycle]] |
| `reopen_target_status_name` | string; a null or a non-string is refused `bad_request`, and `Resolved` or `Closed` is refused `invalid_reopen_target` (reopening into a terminal status is not reopening). An unknown or inactive name is accepted and reads as `New` | `"New"`, seeded by 000001 | session, shown | `Service.ReopenTargetStatusName`; `reopenTargetInactive` reports a target that is not active | [[ticket-lifecycle]] |
| `sla_enabled` | boolean | no default in the reader: an absent row is an error. 000001 seeds `false`. The environment variable `SLA_ENABLED` can set it to `true` at start | session, shown | `Service.SLAEnabled` | [[sla-tracking]] |
| `sla_alerts_enabled` | boolean | no default in the reader: an absent row is an error and the SLA sweep skips its tick. 000067 seeds `true` on an install with no human account, `false` otherwise | session, shown | `Service.SLAAlertsEnabled`, `sweepSLA` in `run` | [[sla-tracking]] |
| `staff_email_assigned_override` | `user`, `on` or `off`; anything else is refused | `user`. 000052 seeds `off` on an upgraded install | session, shown | `Service.StaffEmailOverrides` | [[notifications-and-email]] |
| `staff_email_activity_override` | `user`, `on` or `off` | `user`. 000052 seeds `off` on an upgraded install | session, shown | `Service.StaffEmailOverrides` | [[notifications-and-email]] |
| `staff_email_group_override` | `user`, `on` or `off` | `user`. 000052 seeds `off` on an upgraded install | session, shown | `Service.StaffEmailOverrides` | [[notifications-and-email]] |
| `staff_email_sla_override` | `user`, `on` or `off` | `user`. 000067 seeds `off` on an upgraded install | session, shown | `Service.StaffEmailSLAOverride` | [[notifications-and-email]] |
| `auto_assign_group_id` | a group UUID, or empty or null to turn it off. An id that is not a UUID, a group that does not exist, an archived group, and a non-string are refused `invalid_auto_assign` | none: tickets stay unassigned | session, shown | `Service.AutoAssignGroupID` | [[ticket-submission-by-role]] |
| `auto_assign_user_ids` | JSON array of user UUIDs, each checked by `Server.validateAutoAssign`: an id that is not a UUID, an id with no user, a service account, and a user who is not staff or administrator are refused `invalid_auto_assign`. A disabled account is accepted. Null or `[]` clears it; a string, even `""`, is refused | none | session, shown | `Service.AutoAssignUserIDs`, which drops entries that do not parse | [[ticket-submission-by-role]] |
| `audit_mask_requester_names` | `admin_log`, `ticket_log` or `everywhere`; anything else is refused | `everywhere` | session, shown | `Service.AuditMaskRequesterNames`; the audit views in `handler_admin_audit.go` | [[audit]] |
| `audit_retention_days` | integer; 0 or less keeps every entry; above 36525 is refused | `0` (`AuditRetentionForever`), keep forever | step-up, shown | `Service.AuditRetentionDays`, called by the retention sweep in `run` | [[audit]] |

### Branding, updates and first run (6 keys)

| Key | Value and PATCH check | Absent reads as | Writer, dump | Read by | Owner |
|---|---|---|---|---|---|
| `site_name` | string; a null or a non-string is `bad_request` (`""` clears it); a control, zero-width or direction character is `400 invalid_site_name`; refused `site_name_too_long_for_email` when a stored email template's HTML part would newly pass 100 KiB with it (edge case 4) | `Go Help Desk` (`DefaultSiteName`; seeded by 000003). Blank or unreadable also reads as the default | session, shown | `Service.SiteName`, `Service.SiteNames` | [[branding-and-site-icon]] |
| `site_short_name` | string of at most 30 characters after trim, with no control, format or line-separator character; otherwise `invalid_site_short_name` | empty, which means the site name | session, shown | `Service.SiteNames` | [[branding-and-site-icon]] |
| `site_logo_url` | server-only; a PATCH is refused `readonly_setting` | `""` (seeded by 000003). Read as empty unless the stored value is the upload's own path | server, hidden | `Service.SiteLogoURL`, written by the logo upload and delete | [[branding-and-site-icon]] |
| `update_check_enabled` | boolean | `false`; the checker makes no request. Setup writes it | session, shown | `updatecheck` `Load`, `Notice` and `Checker.Check` | [[update-check]] |
| `update_check_result` | JSON `{checked_at, latest}`; written by the checker only | none | server, hidden | `Load` (src: backend/internal/updatecheck/updatecheck.go#Load); written by `Checker.save` | [[update-check]] |
| `post_upgrade_130_seen` | boolean | not seen: the 1.3.0 questions are asked again. Setup writes `true` on a fresh install | session, shown | read by the frontend, in `frontend/src/lib/afterUpgrade.ts`; setup writes it (src: backend/internal/database/setupstore/setupstore.go#Store.Run) | [[post-upgrade-wizard]] |

### Outgoing email (7 keys)

The model, the store and the routes for #872. `PUT` and `DELETE /admin/email/smtp` write the server, and `PUT /admin/email/sending` writes the switch (see [[route-map]]). When `SMTP_HOST` or `SMTP_FROM` is set, the environment wins: the stored configuration is not in use, and a save is refused (`409 smtp_managed_by_environment`). A save reuses a stored password only while the host and port stay the same. The rules are in `backend/internal/domain/admin/smtp.go`, and the writes in `backend/internal/database/adminstore/adminstore.go`.

| Key | Value | Absent reads as | Writer, dump |
|---|---|---|---|
| `smtp_host` | host name or IP literal, lowercased | not configured | route, hidden |
| `smtp_port` | integer 1 to 65535 | 587 | route, hidden |
| `smtp_user` | string | no authentication | route, hidden |
| `smtp_from` | one mailbox | not configured | route, hidden |
| `smtp_security` | `auto`, `starttls`, `tls` or `none` | `auto` | route, hidden |
| `smtp_password` | string, sealed at rest | none | route, flag, session-only read |
| `smtp_enabled` | boolean, the sending switch | on | route, hidden |

## Key index

One heading per key, so that other notes can link `[[settings-keys#<key>]]`. The catalogue tables above hold the detail.

### allowed_email_domains

Writer step-up, dump shown. Owner [[self-service-signup]]. Catalogue: see the table in its group above.

### api_key_max_lifetime_years

Writer step-up, dump shown. Owner [[api-keys]]. Catalogue: see the table in its group above.

### attachment_allowed_types

Writer step-up, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### attachment_infected_handling

Writer step-up, dump shown. Owner [[attachment-scanning]]. Catalogue: see the table in its group above.

### attachment_max_mb

Writer session, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### attachment_mismatch_handling

Writer step-up, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### attachment_reputation_circl_enabled

Writer session, dump shown. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_metadefender_enabled

Writer session, dump shown. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_metadefender_key

Writer session, dump flag. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_polyswarm_enabled

Writer session, dump shown. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_polyswarm_key

Writer session, dump flag. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_refresh

Writer session, dump shown. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_virustotal_enabled

Writer session, dump shown. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_reputation_virustotal_key

Writer session, dump flag. Owner [[attachment-reputation]]. Catalogue: see the table in its group above.

### attachment_scan_address

Writer step-up, dump shown. Owner [[attachment-scanning]]. Catalogue: see the table in its group above.

### attachment_scan_policy

Writer step-up, dump shown. Owner [[attachment-scanning]]. Catalogue: see the table in its group above.

### audit_mask_requester_names

Writer session, dump shown. Owner [[audit]]. Catalogue: see the table in its group above.

### audit_retention_days

Writer step-up, dump shown. Owner [[audit]]. Catalogue: see the table in its group above.

### auto_assign_group_id

Writer session, dump shown. Owner [[ticket-submission-by-role]]. Catalogue: see the table in its group above.

### auto_assign_user_ids

Writer session, dump shown. Owner [[ticket-submission-by-role]]. Catalogue: see the table in its group above.

### available_queue_roles

Writer session, dump shown. Owner [[ticket-list-views-and-filters]]. Catalogue: see the table in its group above.

### closed_reopen_policy

Writer session, dump shown. Owner [[ticket-lifecycle]]. Catalogue: see the table in its group above.

### guest_attachment_max_mb

Writer session, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### guest_attachment_max_per_ticket

Writer session, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### guest_attachment_uploads_per_hour

Writer session, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### guest_attachments_enabled

Writer session, dump shown. Owner [[attachment-upload-and-storage]]. Catalogue: see the table in its group above.

### guest_cc_enabled

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### guest_submission_enabled

Writer session, dump shown. Owner [[guest-access]]. Catalogue: see the table in its group above.

Also read by on-behalf filing while email is on (#858): a typed address with no account is refused with `400 guest_submission_required` while it is off. With email off the switch is not read by that path.

### guests_show_items

Writer session, dump shown. Owner [[viewer-layer]]. Catalogue: see the table in its group above.

### guests_show_types

Writer session, dump shown. Owner [[viewer-layer]]. Catalogue: see the table in its group above.

### mcp_connection_redirect_hosts

Writer step-up, dump shown. Owner [[mcp-connections]]. Catalogue: see the table in its group above.

### mcp_connections_enabled

Writer step-up, dump shown. Owner [[mcp-connections]]. Catalogue: see the table in its group above.

### mcp_enabled

Writer session, dump shown. Owner [[mcp-server]]. Catalogue: see the table in its group above.

### mfa_enabled

Writer step-up, dump shown. Owner [[mfa-totp]]. Catalogue: see the table in its group above.

### mfa_enforced_roles

Writer step-up, dump shown. Owner [[mfa-totp]]. Catalogue: see the table in its group above.

### oidc_client_id

Writer step-up, dump shown, session-only read. Owner [[oidc]]. Catalogue: see the table in its group above.

### oidc_client_secret

Writer step-up, dump flag, session-only read. Owner [[oidc]]. Catalogue: see the table in its group above.

### oidc_enabled

Writer step-up, dump shown, session-only read. Owner [[oidc]]. Catalogue: see the table in its group above.

### oidc_issuer_url

Writer step-up, dump shown, session-only read. Owner [[oidc]]. Catalogue: see the table in its group above.

### oidc_mfa_profile

Writer step-up, dump shown, session-only read. Owner [[oidc]]. Catalogue: see the table in its group above.

### oidc_redirect_url

Writer step-up, dump shown, session-only read. Owner [[oidc]]. Catalogue: see the table in its group above.

### open_registration_enabled

Writer step-up, dump shown. Owner [[self-service-signup]]. Catalogue: see the table in its group above.

### passkey_required_roles

Writer step-up, dump shown. Owner [[passkey-required-roles]]. Catalogue: see the table in its group above.

### password_rehash_grace_days

Writer step-up, dump shown. Owner [[local-auth-and-passwords]]. Catalogue: see the table in its group above.

### password_rehash_started_at

Writer server, dump hidden. Owner [[local-auth-and-passwords]]. Catalogue: see the table in its group above.

### post_upgrade_130_seen

Writer session, dump shown. Owner [[post-upgrade-wizard]]. Catalogue: see the table in its group above.

### reopen_target_status_name

Writer session, dump shown. Owner [[ticket-lifecycle]]. Catalogue: see the table in its group above.

### reopen_window_days

Writer session, dump shown. Owner [[ticket-lifecycle]]. Catalogue: see the table in its group above.

### saml_cert_pem

Writer step-up, dump shown, session-only read. Owner [[saml]]. Catalogue: see the table in its group above.

### saml_enabled

Writer step-up, dump shown, session-only read. Owner [[saml]]. Catalogue: see the table in its group above.

### saml_key_pem

Writer step-up, dump flag, session-only read. Owner [[saml]]. Catalogue: see the table in its group above.

### saml_mfa_profile

Writer step-up, dump shown, session-only read. Owner [[saml]]. Catalogue: see the table in its group above.

### saml_metadata_url

Writer step-up, dump shown, session-only read. Owner [[saml]]. Catalogue: see the table in its group above.

### saml_metadata_xml

Writer step-up, dump shown, session-only read. Owner [[saml]]. Catalogue: see the table in its group above.

### self_signup_enabled

Writer step-up, dump shown. Owner [[self-service-signup]]. Catalogue: see the table in its group above.

### site_logo_url

Writer server, dump hidden. Owner [[branding-and-site-icon]]. Catalogue: see the table in its group above.

### site_name

Writer session, dump shown. Owner [[branding-and-site-icon]]. Catalogue: see the table in its group above.

### site_short_name

Writer session, dump shown. Owner [[branding-and-site-icon]]. Catalogue: see the table in its group above.

### sla_alerts_enabled

Writer session, dump shown. Owner [[sla-tracking]]. Catalogue: see the table in its group above.

### sla_enabled

Writer session, dump shown. Owner [[sla-tracking]]. Catalogue: see the table in its group above.

### smtp_enabled

Writer route, dump hidden. Catalogue: see Outgoing email above.

### smtp_from

Writer route, dump hidden. Catalogue: see Outgoing email above.

### smtp_host

Writer route, dump hidden. Catalogue: see Outgoing email above.

### smtp_password

Writer route, dump flag, session-only read. Catalogue: see Outgoing email above.

### smtp_port

Writer route, dump hidden. Catalogue: see Outgoing email above.

### smtp_security

Writer route, dump hidden. Catalogue: see Outgoing email above.

### smtp_user

Writer route, dump hidden. Catalogue: see Outgoing email above.

### staff_can_create_api_keys

Writer step-up, dump shown. Owner [[api-keys]]. Catalogue: see the table in its group above.

### staff_can_view_follow_audit

Writer session, dump shown. Owner [[followers-and-activity]]. Catalogue: see the table in its group above.

### staff_can_view_ticket_change_history

Writer session, dump shown. Owner [[audit]]. Catalogue: see the table in its group above.

### staff_email_activity_override

Writer session, dump shown. Owner [[notifications-and-email]]. Catalogue: see the table in its group above.

### staff_email_assigned_override

Writer session, dump shown. Owner [[notifications-and-email]]. Catalogue: see the table in its group above.

### staff_email_group_override

Writer session, dump shown. Owner [[notifications-and-email]]. Catalogue: see the table in its group above.

### staff_email_sla_override

Writer session, dump shown. Owner [[notifications-and-email]]. Catalogue: see the table in its group above.

### ticket_cc_adds_per_hour

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### ticket_cc_attachments_enabled

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### ticket_cc_enabled

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### ticket_cc_guest_adds_per_day

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### ticket_cc_max_per_ticket

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### ticket_cc_new_per_address_per_day

Copy-recipient key. Its type, range, default and reader are in the Copy-recipient keys table above. Session writer, shown in the dump.

### ticket_prefix

Writer session, dump shown. Owner [[ticket-model-and-statuses]]. Catalogue: see the table in its group above.

### ticket_scope_enforced

Writer session, dump shown. Owner [[groups-and-scope]]. Catalogue: see the table in its group above.

### update_check_enabled

Writer session, dump shown. Owner [[update-check]]. Catalogue: see the table in its group above.

### update_check_result

Writer server, dump hidden. Owner [[update-check]]. Catalogue: see the table in its group above.

### users_show_items

Writer session, dump shown. Owner [[viewer-layer]]. Catalogue: see the table in its group above.


## Flows

The order in which `PATCH /admin/settings` checks a body. The checks run in this order, and the first
refusal ends the request with nothing written.

```mermaid
flowchart TD
    A["PATCH /admin/settings"] --> B{"Machine credential?"}
    B -- yes --> R1["403 session_required (the handler's own refusal; the route answers scoped keys and OAuth clients first)"]
    B -- no --> BD{"Body decodes, and is JSON?"}
    BD -- no --> R0["415 unsupported_media_type, or the decoder's 400"]
    BD -- yes --> C{"Server-kept key, or a key ending _set?"}
    C -- yes --> R2["400 readonly_setting"]
    C -- no --> D{"Unknown key in body?"}
    D -- yes --> R3["400 unknown_setting, nothing written"]
    D -- no --> E{"Any step-up key in body?"}
    E -- yes --> F{"Proof of identity under 15 minutes?"}
    F -- no --> R4["403 reauth_required"]
    F -- yes --> G["Per-key checks, in the fixed order listed under Flows"]
    E -- no --> G
    G -- a check fails --> R5["400: the refusal code of that key"]
    G -- all pass --> SSO{"SSO guard refuses?"}
    SSO -- yes --> R6["400 bad_request, invalid_url or invalid_oidc_config"]
    SSO -- no --> H["Write all keys in one transaction (SetMany); audit the mask change"]
    H --> I["Reload SAML and OIDC if their keys changed, collect warnings"]
    I --> J{"Warnings?"}
    J -- yes --> K["200 with warning"]
    J -- no --> L["204"]
```

Caption: the order of checks in `PATCH /admin/settings`, and where each refusal happens. The read-only check runs over the body's keys in map order, so when a body holds two server-kept keys, the one named can differ between requests.

**Per-key check order.** After the step-up check, `handleUpdateSettings` checks each key in the body in this order. The first refusal ends the request. A check that needs only its own value is a row of an ordered table that `refuseSettings` reads; the checks that need more than one key or the database sit between the tables. Keys not in the body are skipped. Where a key has no check of its own, it is not in the list.

1. `site_name`: the email-size check (edge case 4, `site_name_too_long_for_email`).
2. `site_short_name`: `invalid_site_short_name` for a non-string or an invalid value.
3. `guest_submission_enabled`: a null or a non-boolean is `bad_request`.
4. `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`: a null or a non-boolean is `bad_request`.
5. `self_signup_enabled`, `guest_submission_enabled`, `guest_cc_enabled`, `ticket_cc_enabled`, then `ticket_cc_attachments_enabled`: `email_required` when the value is true, email is off and the stored value is not already true.
6. `ticket_prefix`: a value that is not a JSON string is `bad_request`; a null, an empty string or a value that fails the rule is `invalid_ticket_prefix`.
7. `audit_retention_days`: a null or a non-integer is `bad_request`; above 36525 is `bad_request`.
8. `password_rehash_grace_days`: outside 1 to 365 is `bad_request`.
9. `closed_reopen_policy`: `invalid_closed_reopen_policy`.
10. `audit_mask_requester_names`: `invalid_audit_mask_requester_names`.
11. `staff_can_view_ticket_change_history`, `staff_can_view_follow_audit`, `staff_can_create_api_keys`: a non-boolean or null is `bad_request`.
12. `update_check_enabled`, `post_upgrade_130_seen`, `sla_alerts_enabled`, `users_show_items`, `guests_show_types`, `guests_show_items`, `mcp_enabled`: a non-boolean or null is `bad_request`.
13. `mcp_connections_enabled`: a non-boolean or null is `bad_request`; turning it on, when the stored value is off and `BASE_URL` cannot be the OAuth address, is `https_required`. `mcp_connection_redirect_hosts`: a non-array or null is `bad_request`; more than 50 entries is `bad_request` naming the count; an entry the allow-list parser refuses is `bad_request` naming the entry.
14. `mfa_enabled`, `ticket_scope_enforced`, `sla_enabled`, `self_signup_enabled`, `open_registration_enabled`, `saml_enabled`: a non-boolean or null is `bad_request`.
15. `reopen_window_days`: a non-integer or null is `bad_request`; negative is `bad_request`.
16. `mfa_enforced_roles`: a non-array or null is `bad_request`; an entry that is not `admin`, `staff` or `user`, and is not already stored, is `bad_request`.
17. `passkey_required_roles`: a non-array or null is `bad_request`; an entry that is not `admin`, `staff` or `user` is `bad_request`; the self-lockout rule (see its row) is `bad_request`.
18. `available_queue_roles`: a non-array or null is `bad_request`; an entry other than `admin` or `staff` is `bad_request`.
19. `reopen_target_status_name`: a non-string or null is `bad_request`; `Resolved` or `Closed` is `invalid_reopen_target`.
20. `api_key_max_lifetime_years`: a non-integer or null is `bad_request`; any value other than 1 to 5 or -1 is `bad_request`.
21. `attachment_max_mb`: a non-integer or null is `bad_request`; outside 1 to 100 is `bad_request`. If the body omits it, the stored value is the ceiling for the next check.
22. `guest_attachment_max_mb`: a non-integer or null is `bad_request`; outside 1 to the per-file ceiling of this write is `bad_request`.
23. `guest_attachment_max_per_ticket` (1 to 50) and `guest_attachment_uploads_per_hour` (1 to 30): a non-integer or null, or an out-of-range value, is `bad_request`. The four copy limits are in the same loop and the same refusal: `ticket_cc_max_per_ticket` (1 to 25), `ticket_cc_adds_per_hour` (1 to 50), `ticket_cc_new_per_address_per_day` (1 to 20) and `ticket_cc_guest_adds_per_day` (4 to 1000).
24. `guest_attachments_enabled`: a non-boolean or null is `bad_request`.
25. `attachment_scan_policy`: `invalid_scan_policy` for a null, a non-string or an unknown value.
26. `attachment_scan_address`: a null is `bad_request`; a non-string is `bad_request`; a string in the wrong form is `invalid_scanner_address`.
27. `attachment_infected_handling`: `invalid_infected_handling`.
28. `attachment_mismatch_handling`: `invalid_mismatch_handling`.
29. The reputation toggles and keys (`attachment_reputation_virustotal_enabled` and its key, then metadefender, polyswarm and circl, in that order): `invalid_reputation_config` for a wrong type, a null, or a provider that is on with no key, checked only for the providers the body names.
29a. `site_name`, `oidc_redirect_url` and the three reputation keys, when the body names them: a null or a non-string is `bad_request`. A `site_name` with a control or invisible character is `400 invalid_site_name`.
30. `attachment_reputation_refresh`: `invalid_reputation_refresh`. `saml_mfa_profile`: `invalid_saml_mfa_profile`, for null, a wrong type, an empty string and an unlisted value alike (#538); then `oidc_mfa_profile`: `invalid_oidc_mfa_profile`, the same.
31. The four staff email overrides (`staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override`, `staff_email_sla_override`): `invalid_staff_email_override`.
32. `attachment_allowed_types`: a null or a non-array is `bad_request`; an entry that is a string but fails the pattern is `invalid_allowed_types`; a non-string entry is `bad_request`.
33. `allowed_email_domains`: a null or a value that is not an array of strings is `bad_request`; a non-ASCII entry is `invalid_allowed_email_domains`.
34. `auto_assign_group_id` and `auto_assign_user_ids`: `invalid_auto_assign` (see their rows).
35. Any key whose value holds a NUL, invalid UTF-8 or a lone surrogate is `bad_request`, checked over the keys in sorted order (`refuseUnstorableSettings`).
36. The SSO guard (after the per-key checks; see The SSO guard above): `bad_request`, or `invalid_url` / `invalid_oidc_config` for the OIDC refusals.
37. The scope-enforcement warning: no refusal; the save carries a warning.

Every refusal in this list happens before the first write, so a refused body writes nothing. The writes are one transaction (`SetMany`), so a store fault leaves every key as it was. (src: backend/internal/database/adminstore/adminstore.go#Store.inTx)

**Success response.** `204` with no body, or `200` with `{"warning": "..."}`. A warning comes from the SSO guard (a partial strand of administrators, or the administrators a saved allowed-domain list excludes), from a failed SAML or OIDC reload after the write, from a turned-on ticket scope with OAuth clients in no group, from `saml_enabled` being on while SAML is not loaded, or from `saml_enabled` being sent on while OIDC is loaded ("OIDC sign-in is limited to administrators too": the Require SAML switch refuses an OIDC sign-in by anyone but an administrator).
(src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

**The dump.** What `GET /admin/settings` builds from the stored rows.

```mermaid
flowchart TD
    A["GET /admin/settings"] --> B{"Listing the stored rows fails?"}
    B -- yes --> R["the store error, through handleError"]
    B -- no --> C["Each declared secret gets key_set false, unless the caller is a machine and the secret is session-only"]
    C --> D{"For each stored row: has a policy row, and is not session-only for a machine caller?"}
    D -- no --> X["Left out"]
    D -- yes --> E{"Dump class"}
    E -- hidden --> X
    E -- flag --> F["key_set: whether a non-blank value is stored"]
    E -- shown --> G{"A choice setting?"}
    G -- yes --> H["The value in force; left out when the value is refused and there is no fallback"]
    G -- no --> I["The stored value"]
```

Caption: how the settings dump is built, and what a machine credential is not shown. A secret that does not open is not in the store's listing, so its flag stays false. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/admin/settings` | `getSettings` | administrator: a session, or an API key with `settings:read` (`admin.settings.read`); the SAML and OIDC keys and their `<key>_set` flags are left out of a key's dump. An OAuth client is refused (`403 forbidden`) |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | administrator, session (`admin.settings.write`); step-up for the step-up keys |
| GET | `/api/v1/admin/settings/policy` | `getSettingsPolicy` | administrator: a session, or an API key with `settings:read` (`admin.settings.read`); the lists are the same for both. An OAuth client is refused (`403 forbidden`) |

The policy endpoint returns `step_up` and `server_kept` arrays (sorted; empty arrays, not null), and an object `connections_base_url` with `usable` (boolean) and `reason` (text): whether `BASE_URL` can be the OAuth address for MCP connections, and why not. (src: docs/api/openapi.yaml#getSettingsPolicy) (src: docs/api/openapi.yaml#updateSettings) (src: docs/api/openapi.yaml#getSettings)

### MCP tools

No MCP tool reads or writes settings. Machine credentials are refused by the handler and by the route. (src: backend/internal/domain/capability/routes.go#RouteCaps)

### UI

The settings pages under the System menu are described in [[settings-shell-and-drafts]]. They send only the keys that changed, and never a key ending in `_set` (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch). A key absent from the stored dump is always sent. Server-kept keys are hidden from the dump, so a save never sends one back; the code comment says an earlier page sent the whole dump on each save (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings).

## Configuration

Environment variables that feed a setting: `SLA_ENABLED` pre-enables `sla_enabled` at start and never turns it off ([[env-vars#SLA_ENABLED]]). `CLAMAV_ADDR` is the scanner address when `attachment_scan_address` is absent ([[env-vars#CLAMAV_ADDR]]). `BASE_URL` decides whether `mcp_connections_enabled` may be turned on ([[env-vars#BASE_URL]]).

## Events and audit

- The `audit_mask_requester_names` change writes an audit entry from the PATCH handler, as `audit_mask_changed` (src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange). See [[audit]].
- A save that changes a step-up setting writes `security_settings_changed` with the changed names and no value, in the same transaction as the rows (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/database/adminstore/adminstore.go#Store.inTx). No other key writes an audit entry. No middleware on this route was found to write one.
- The SAML service-provider certificate and key are written with their audit entry in one transaction by `Store.SetSAMLSPPair` (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair), through the dedicated endpoint.

## Security notes

- **Secrets are sealed at rest.** The admin store seals each of the five secret keys (`SecretKeys()`) on every write, as an envelope under the at-rest key; an empty JSON string is stored as it is, and a write with no key to seal with is refused (`admin.ErrSecretKeyMissing`). The start-up seal reads each stored secret and writes a plaintext one left from before back as an envelope. The keys are write-only over the API and redacted in audit diffs. (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/adminstore/adminstore.go#Store.Set) (src: backend/internal/database/atreststore/open.go#settingsLocations) (src: backend/internal/database/atreststore/open.go#Open) See [[secrets-and-crypto]].
- **The SSO configuration is read in a session only.** A machine credential is not shown the twelve SAML and OIDC rows of the dump, nor the `saml_key_pem_set` and `oidc_client_secret_set` flags (rule 7), so the dump is no wider for a key than the dedicated SSO routes, which refuse a key. (src: backend/internal/domain/admin/settings.go#SettingPolicy.SessionRead) (spec: DESIGN.md, section "REST API") (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute)
- **Step-up on sign-in and data-moving keys.** The 32 step-up keys include every key that decides who may sign in, the scanner address, the attachment acceptance rules, the MCP connection switch and its redirect allow-list, and audit retention (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)"). The reasons are stated in the DESIGN section and the policy comments.
- **Machine credentials cannot write any key.** The handler refuses them before reading the body, and the route refuses them too, with its own codes for the callers it turns away first (see Interfaces). A test sends a machine every key (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey).
- **Fail closed on damaged values.** A damaged `ticket_scope_enforced` reads as on; a damaged `attachment_infected_handling` reads as refuse; a damaged `attachment_reputation_refresh` reads as biweekly and never as `never`; a damaged `audit_mask_requester_names` reads as `everywhere`; a damaged `saml_mfa_profile` reads as `none` and the dump reports it as `none`.
- **Fail closed on a read fault.** The readers that answer an error rather than a default are listed in rule 20. Two of them are named here as well: `SAMLSettings`, which reads the four SAML configuration keys (`saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`) and returns an error on a read fault, so a reload keeps the SAML that is running; and the viewer snapshot, which reads the eight keys of `viewerSettings` (`server/viewer.go`), where a read fault fails the viewer build and `BuildViewer` answers `500 internal_error`. (src: backend/internal/domain/admin/service.go#Service.SAMLSettings) (src: backend/internal/server/viewer.go#viewerSettings) (src: backend/internal/middleware/viewer.go#BuildViewer)
- **Retired keys.** The four keys retired inside the 1.3.0 beta (rule 17) are gone: migration 000080 deletes their rows, and PATCH refuses them.

## Tests that pin it

- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow`: every `Key*` constant has a row.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt`: a secret-looking key is a flag or on the exempt list.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_AuthKeysAreStepUp`: the sign-in keys are step-up.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions`: the writer and dump of the keys that were decided by review.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly`: every `saml_*` and `oidc_*` key is session-only read, and no other key is.
- `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute`: an administrator's API key reads a dump with no SAML or OIDC row and no SSO flag; a session still sees them.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_SettingsDumpRequiresOnlyWhatAKeyIsSent`: the API document does not promise an SSO flag a key is not sent.
- `backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk`: step-up keys ask for a fresh proof.
- `backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryMigrationSeededKeyIsKnown`: every key a migration seeds is a known key.
- `backend/internal/server/handler_admin_settings_policy_table_test.go#TestSettingsPolicy_MatchesTable`: the GET policy answer matches the table.
- `backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DamagedScanPolicyIsReportedUnsetWhateverTheAddress`: a damaged scan policy is reported (now as `required`, the value in force).
- `backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_ReportWhetherASecretIsSetWithoutReturningIt`: the presence flag, not the value.
- `backend/internal/server/handler_admin_settings_connections_test.go#TestSettings_ConnectionKeysAreStepUp`: the two MCP connection keys are step-up.

## Rebuild checklist

- [x] C1 Table `settings` listed and linked ([[data-instance-and-misc#settings]])
- [x] C2 Routes listed with operationId and who may call (see Interfaces)
- [n/a] C3 No MCP tool reads or writes settings
- [x] C4 Every settings key listed in the catalogue; environment variables linked in Configuration
- [x] C5 Rules and edge cases numbered and cited
- [x] C6 The mask change and step-up changes are audited; see Events and audit
- [x] C7 Settings pages named in Interfaces UI
- [x] C8 Pinning tests named in Tests that pin it and on each rule
- [x] C9 Related ADR: [[adr-0019-settings-one-table]]
- [x] C10 Open questions flagged below
- [x] C11 Every fact a rebuilder needs is stated in the tables and rules, not only cited
- [x] Feature-specific: each of the 78 keys has a row in the catalogue or the copy-recipient table; the counts above match the code

## Open questions
