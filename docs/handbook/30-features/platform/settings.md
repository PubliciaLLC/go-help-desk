---
title: Settings
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/database/adminstore/**
  - backend/queries/settings.sql
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/routes.go
  - backend/internal/middleware/reauth.go
  - backend/internal/database/atreststore/open.go
  - frontend/src/router.tsx
  - frontend/src/pages/admin/settings/**
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
  - "Settings pages under System (#674)"
  - "The pages"
  - "Addresses and redirects"
  - "Who sees what"
  - "Copy that names a place"
  - "Docs, screenshots and tests"
  - "Decisions taken without the owner"
migrations: ["000001", "000002", "000003", "000016", "000044", "000052", "000066", "000067", "000080", "000082"]
openapi_tags: ['Admin: Settings']
aliases: [settings registry, instance settings, settings model, System settings pages]
---
# Settings

Instance configuration that an administrator changes at run time lives in one key/value table,
`settings`. This chapter is the registry: how a setting key is declared, who may write it, how a
write is validated, what an absent key means, what the dump shows, and the System pages that
edit them. The catalogue of every key, with its type, check and default, is
[[settings-keys]]; each feature chapter owns what its keys do.

**Spec:** `DESIGN.md`, sections "Settings: one table (C-04, DE-9, C-20)" and "Settings pages
under System (#674)". This note maps the spec to the code and states what a rebuilder needs.
DESIGN.md wins on conflict.

## Scope

In: the `Key*` constants and the policy table; the writer and dump classes; the three settings
routes; the order of the PATCH's outer checks; how readers default; the store; the System
settings pages, their addresses, redirects and guards.
Out: per-key checks, defaults and the full PATCH check order ([[settings-keys]]); the page
shell, per-page drafts and leave guard ([[settings-shell-and-drafts]]); the logo and icon
uploads under `/admin/settings/logo` and `/admin/settings/icon` ([[branding-and-site-icon]]);
the dedicated SAML and OIDC `PUT` routes ([[saml]], [[oidc]]); environment configuration
([[configuration-loading]]); what the copy-recipient keys do ([[copy-recipients]]).

## Concepts

- **Setting**: one row of `settings`, a key and a JSON value ([[glossary#Setting]]).
- **Policy row**: the entry for a key in `settingPolicy`, holding a `Writer` and a `Dump`.
- **Writer**: `WriterSession` (any administrator session), `WriterStepUp` (a session that
  proved itself in the last 15 minutes, [[glossary#Step-up]]), `WriterServer` (nobody through
  the API).
- **Dump class**: `DumpShown` (the value; for a choice setting, the value in force), `DumpFlag`
  (a write-only secret, reported as `<key>_set`), `DumpHidden` (never shown).
- **Choice setting**: a key whose value is one of a fixed list of strings
  ([[glossary#Choice setting]]).
- **Session-read**: a policy flag (`SessionRead`) on the fourteen SAML and OIDC keys (the five SAML fields, `saml_sign_requests`, `saml_auth_time_attribute`, the five OIDC fields and the two MFA profile keys, `saml_mfa_profile` and `oidc_mfa_profile`). A machine
  credential is not shown those rows in the dump, their `_set` flags included, and the dedicated
  SAML and OIDC `GET` routes refuse it too.
- **Sealed secret**: a row of a `DumpFlag` key, stored as an AES-256-GCM envelope rather than
  plain JSON (rule 27).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | `key` text primary key, `value` JSONB not null; read one key, several keys, or all; written by upsert | [[data-instance-and-misc#settings]] |

The queries file has six statements: `GetSetting` (one key; no row is `admin.ErrSettingNotFound`),
`GetSettingsByKeys` (several keys in one statement, used by `Service.Snapshot` through the
optional `ManyGetter` interface; a key with no row is absent from the result), `ListSettings`
(all rows, ordered by key), `SetSetting` (insert, or update the value on conflict),
`SetSettingIfEmpty` (the same upsert, but on conflict it updates only while the stored value is the
JSON empty string `""`, and it reports the rows affected; a key with no row is inserted) and
`GetSecretSettingsForUpdate` (the rows of the secret keys, ordered by key, under a row lock). Only
`Store.SetSAMLSPPair` uses `SetSettingIfEmpty` ([[saml]]); only `atreststore.Open` uses
`GetSecretSettingsForUpdate` (see Configuration).
(src: backend/queries/settings.sql:2) (src: backend/queries/settings.sql:5) (src: backend/queries/settings.sql:8) (src: backend/queries/settings.sql:17) (src: backend/queries/settings.sql:22) (src: backend/queries/settings.sql:27) (src: backend/internal/domain/admin/service.go#ManyGetter) (src: backend/internal/database/adminstore/adminstore.go#Store.Get) (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair) (src: backend/internal/domain/admin/service.go#Service.Snapshot)

## Rules

### Declaring a key

1. A setting is a `Key*` string constant in the admin domain package plus exactly one row in `settingPolicy`; `KnownKeys`, `IsKnownKey`, `IsServerKeptKey`, `StepUpKeys`, `ServerKeptKeys` and `SecretKeys` are all derived from that one map. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/admin/settings.go#KnownKeys) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
2. A test parses the package's source for every `Key*` string constant and fails when one has no row, or a row has no constant, so a key cannot be added without choosing its writer and dump class. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow) (test: backend/internal/domain/admin/settings_policy_test.go#TestKnownKeys_MatchesTable)
3. The table has 89 rows: 32 step-up (2 of them secrets), 8 route (the outgoing-mail keys and `saml_signed_required`), 3 server and 46 session (3 of them secrets); five secrets in all (`saml_key_pem`, `oidc_client_secret`, and the VirusTotal, MetaDefender and PolySwarm keys), and sixteen rows carry `SessionRead`. The step-up keys added last in 1.3.0 (#538) are `saml_mfa_profile` and `oidc_mfa_profile`, which decide which of an identity provider's claims count as a proved factor and so who may add or replace a factor; both are also session-read. The step-up, server and secret lists are pinned by name and the session count by number, so moving a key between classes fails a test. Four keys that were added and retired inside the 1.3.0 beta (`attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider`, `attachment_reputation_api_key`) are not rows, and the same test pins that. Migration 000080 deletes any row a beta database holds for them. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions) (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:5)
4. Every key that decides who may sign in (SAML, OIDC, MFA, passkey, self-signup, open registration, allowed email domains) is step-up. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_AuthKeysAreStepUp)
5. A key whose name contains `key`, `secret`, `token`, `pass` or `pem` must be a flag or hidden, unless it is one of five keys shown by decision: `saml_cert_pem`, `api_key_max_lifetime_years`, `staff_can_create_api_keys`, `passkey_required_roles`, `password_rehash_grace_days`. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
6. A key is hidden from the dump if and only if the server writes it. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)
7. No declared key ends in `_set` (none does at this commit), because the dump uses that suffix for presence flags; the PATCH refuses any key with that suffix as `readonly_setting`; the refusal is tested, the absence of a declared `_set` key is not. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag)
8. Every key that an `INSERT INTO settings` statement in a migration seeds, and every key the settings page sources send through the draft accessors (`setBool`, `setNum`, `setStr`, `setStrArr`, `toggleStrArr`, `bool`, `num`, `str`, `strArr`, `has`, the secret accessors) or the reputation and staff-email tables, is a known key; two tests read the migration files and the page sources with regular expressions to check it. (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryMigrationSeededKeyIsKnown) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryKeyTheSettingsPageSendsIsKnown)
9. Every secret key is redacted to `[redacted]` in an audit diff, before and after. (src: backend/internal/domain/audit/audit.go#Redact) (test: backend/internal/server/audit_redact_secretsettings_test.go#TestRedact_CoversEverySecretSettingKey)

### Who may write

10. The PATCH route is administrator-only and second-factor-gated (`RequireRole(admin)`, `RequireMFA` on the admin router), needs the settings resource (`RequireResource(ResourceSettings)`), and carries `DenyMachineCredentials`. (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Who sees what")
11. The handler refuses a machine credential itself, with `403 session_required`, before it reads the body, so the rule holds even for a route opened by mistake. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) The message is `an API key or OAuth client cannot change instance settings; this requires a signed-in session`. Through the router an OAuth client never reaches the handler, because its service user is not an administrator and `RequireRole` answers first; a test wraps the handler directly with a lookup that returns an administrator service user and still gets `session_required` before the body is read. (test: backend/internal/server/handler_settings_machine_direct_test.go#TestSettingsHandler_RefusesAMachineWithoutTheRouter) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey) (test: backend/internal/server/handler_admin_settings_policy_table_test.go#TestUpdateSettings_RefusesAnOAuthClientItself)
12. No key is writable by a machine; there is no machine writer class. (src: backend/internal/domain/admin/settings.go#Writer) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")

### Validating a write

13. The outer checks of `PATCH /admin/settings` run in this order, and the first refusal ends the request with nothing written: machine credential (`403 session_required`; through the router only an administrator's API key that holds the legacy `settings:write` scope gets this far, since an administrator's key without it is refused `403 insufficient_scope` by the scope check, and a staff member's key and an OAuth client are refused `403 forbidden` by the role check first); body decode into a map (`415`, `413`, `400`); a server-kept key or any key ending `_set` (`400 readonly_setting`, naming one such key; the check walks a map, so with several such keys the one named is not fixed); any key not in the table (`400 unknown_setting`, naming the first in sorted order, with the message `"<key>" is not a setting; nothing was changed`); any step-up key on a session whose proof is older than 15 minutes (`auth.RecentAuthWindow`), has no time, or is dated more than one minute (`auth.ProofClockSkew`) in the future (`403 reauth_required`, message `Confirm it's you to continue.`); then the per-key checks listed in [[settings-keys#Flows]]; then text that `jsonb` cannot hold in any string of any value, a list element or an object key included: a NUL, a raw byte that is not UTF-8, or a lone surrogate escape (`400 bad_request`, the message `invalid input: <key> must not contain a NUL character, invalid UTF-8 or a lone surrogate`, keys checked in sorted order; the column is `jsonb`); then the SSO guard (which can refuse with `400`, rule 31); then the ticket-scope warning lookup (a failed lookup is `500`). An empty JSON object `{}` passes every check and answers `204`. The two `readonly_setting` messages are `<key> is kept by the server or changed by its own route, not here` for a server-kept key, and `<key> is a read-only presence flag from the settings dump, not a setting; send the key itself to change it` for a `_set` key. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/middleware/reauth.go#RecentAuth) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) (src: backend/internal/domain/auth/session.go#ProofClockSkew) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody) (test: backend/internal/server/handler_admin_settings_nul_test.go#TestUpdateSettings_ANULInAnyStringIsRefusedWhole) (test: backend/internal/server/handler_admin_settings_nul_test.go#TestUpdateSettings_AnUnstorableTextIsRefusedWhole)
14. A body that names one bad key is refused whole: no other key in it is written. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag) (test: backend/internal/server/handler_admin_settings_nul_test.go#TestUpdateSettings_ANULRefusesTheWholeBodyAndWritesNoKey)
15. Most checked booleans, integers, strings and role lists are decoded with `unmarshalSetting`, which refuses a JSON `null` and a wrong type (`user.ErrValidation`, which `handleError` answers as `400 bad_request`, the messages `invalid input: <key> must not be null` and `invalid input: <key> has the wrong type`; the `invalid input` prefix is `user.ErrValidation`'s text). These keys answer with a code of their own instead (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting):
    - the twelve choice settings (table `choiceSettings`; the two MFA profile keys answer `invalid_saml_mfa_profile` and `invalid_oidc_mfa_profile`) answer their own code for a null, a wrong type and a refused string (the row check `choice`);
    - `site_short_name` answers `invalid_site_short_name` for a null, a wrong type or an invalid value;
    - `ticket_prefix`, decoded with a bare `json.Unmarshal`, answers `bad_request` for a non-string and `invalid_ticket_prefix` for a null (which decodes to the empty string) or an invalid string;
    - a reputation toggle or key answers `invalid_reputation_config`;
    - `attachment_scan_address` answers `invalid_scanner_address` for a non-empty value that is not `tcp://host:port` or `unix:///path`, and `bad_request` for a null or a non-string;
    - `attachment_allowed_types` answers `invalid_allowed_types` for an entry that is not a leading dot and 1 to 16 lowercase letters or digits, and `bad_request` for a null or a non-array;
    - `allowed_email_domains` answers `invalid_allowed_email_domains` for an entry with a byte of 0x80 or more, and `bad_request` for a null or a value that is not a list of strings;
    - the two auto-assign keys answer `invalid_auto_assign` for a wrong type, a value that is not a UUID, a group id that names nothing or names an archived group, a user id that names nothing, and (for `auto_assign_user_ids`) a service account or a user who is not staff or an administrator; a JSON `null` for either key is accepted and stored, and a failed lookup is `500`;
    - three more codes refuse a right-typed value in a given state: `site_name_too_long_for_email` (a `site_name` that would push the HTML part of an email over 100 KiB), `email_required` (turning on self sign-up, guest submission or a copy-recipient switch while email is off) and `https_required` (turning on `mcp_connections_enabled` while `BASE_URL` is not usable); see [[settings-keys#Rules]].

    Some keys have no type check; [[settings-keys#Flows]] lists them. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/server/handler_admin_settings.go#Server.validateAutoAssign) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_ChoiceSettingsRefusalsAreUnchanged) (test: backend/internal/server/handler_admin_settings_null_test.go#TestSettings_NullIsRefusedForToggleAddressAndTypes) (test: backend/internal/server/handler_archived_group_pick_test.go#TestAutoAssignGroup_SavingAnArchivedGroupIsRefused) (test: backend/internal/server/service_account_guards_test.go#TestServiceAccount_RefusedInAutoAssignUserIDs)
16. A save is one transaction: once every check passes, `saveSettings` writes all the body's keys with one `SetMany`, so all of them are stored or none is, and a store fault answers through `handleError` (a bare error is `500 internal_error`). The save, the audit entry for a change of `audit_mask_requester_names` and the SSO reload run on a context detached from the request (`context.WithoutCancel`), so a client that disconnects does not stop them. The audit entry is written after the commit, best effort. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/database/adminstore/adminstore.go#Store.inTx) (test: backend/internal/server/handler_audit_mask_setting_test.go#TestAuditMaskSetting_ChangeIsAuditedWhenTheClientHangsUp)

`TestSetMany` pins all or none, and `TestSettingsSaves_UseOneWrite` pins that the PATCH and the two SSO saves use the one write. The hang-up test pins the detached save: it calls `saveSettings` for the mask key with a cancelled context and requires both the saved value and the audit entry. No test pins the SSO reload on a detached context.

17. The answer is `204` with no body, or `200` with `{"warning": "..."}` when the SSO guard, the SSO reload, a newly enforced ticket scope (only when the body switches `ticket_scope_enforced` from off to on and OAuth clients exist whose service user is in no group) or a required-but-unloaded SAML (only when the body sets `saml_enabled` or touches a SAML field) has something to say. Warnings are joined with a space. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

### Defaults and reading

18. There is no table of defaults: each reader on `admin.Service` decides what an absent or unreadable key means. The generic getters (`GetBool`, `GetInt`, `GetString`) return an error for an absent row or a wrong type, and each named reader turns that into its default or passes the error on. (src: backend/internal/domain/admin/service.go#Service.GetBool) (src: backend/internal/domain/admin/service.go#Service.ReopenWindowDays) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
19. Most readers fall back to a default; the readers that return an error instead, and the readers whose fallback is not the default, are listed in [[settings-keys#Rules]] rule 20. A reader that feeds a decision comes in two forms: the display form answers a default when the read fails, and a twin that returns the error. The twins are `ReadSAMLEnabled`, `ReadAllowedEmailDomains`, `ReadAPIKeyMaxLifetimeYears`, `ReadAttachmentScanPolicy`, `ReadAttachmentScanAddress`, `ReadGuestSwitches`, `ReadGuestSubmission` and `ReadMCPConnectionsEnabled`; a decision (a password change, a reset mail, the creation of a key, an upload's scan) reads the twin, so a database fault refuses or retries and is never taken as "off" or as the default. A static test over the server's source fails when a function outside an allow-list of display code calls a quiet reader. (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (test: backend/internal/server/quiet_readers_static_test.go#TestQuietSettingReaders_DecideNothing) (test: backend/internal/domain/admin/decision_readers_test.go#TestReadAPIKeyMaxLifetimeYears)
20. Migrations seed some keys; every other key is absent until written. A seeded value is a starting value, not a default: deleting the row gives the reader's default. The seeds are: 000001 (`saml_enabled` false, `guest_submission_enabled` false, `sla_enabled` false, `mfa_enabled` false, `mfa_enforced_roles` `[]`, `reopen_window_days` 7, `reopen_target_status_name` `"New"`); 000002 (`saml_metadata_url`, `saml_cert_pem`, `saml_key_pem`, each `""`); 000003 (`site_name` `"Go Help Desk"`, `site_logo_url` `""`); 000016 (`oidc_enabled` false and `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url`, each `""`; no `ON CONFLICT`); 000044 (`password_rehash_started_at`, the time of the migration, written once); 000052 (the three `staff_email_assigned_override`, `staff_email_activity_override` and `staff_email_group_override` set to `"off"`, only when a user who is not a service account exists); 000066 (`passkey_required_roles` `[]`); 000067 (`sla_alerts_enabled`, true on a database with no such user and false otherwise, and `staff_email_sla_override` `"off"` when such a user exists); 000082 (`users_show_items`, `guests_show_types` and `guests_show_items`, each true, only when a user who is not a service account exists, so an upgraded install keeps what 1.2 served and a fresh install reads all three as off). The statements of 000002, 000003, 000044, 000052, 000066, 000067 and 000082 end in `ON CONFLICT ... DO NOTHING`; 000001 writes a table it has just created. Migration 000080 only deletes rows. (src: backend/internal/database/migrations/000001_init.up.sql:297) (src: backend/internal/database/migrations/000002_saml_settings.up.sql:3) (src: backend/internal/database/migrations/000003_site_settings.up.sql:2) (src: backend/internal/database/migrations/000016_oidc_settings.up.sql:1) (src: backend/internal/database/migrations/000044_password_rehash_started.up.sql:6) (src: backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql:17) (src: backend/internal/database/migrations/000066_passkey_required_roles.up.sql:7) (src: backend/internal/database/migrations/000067_sla_alerts.up.sql:33) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryMigrationSeededKeyIsKnown)

### The dump and the policy

21. `GET /admin/settings` is an allow-list: a row with no policy row, or a hidden row, is left out; a flag row becomes `<key>_set` (true when the stored JSON is a string that is not blank after trimming, or is any JSON value other than a string or `null`; a stored `null` reads `false`); every declared secret gets a `_set` entry, `false` when there is no row; a choice setting reports the value its reader would use. The response is one flat JSON object: each shown key maps to its stored JSON (a choice setting to the value in force), and each `_set` entry to a boolean. A machine credential gets neither the twelve session-read rows nor the `_set` flags of their secrets; a session gets them all (in practice the machine credential that reaches the dump is an administrator's API key: an OAuth client is refused at the route, rule 11). A stored secret that does not open is left out of the listing, so its `_set` is `false`. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (src: backend/internal/server/handler_admin_settings.go#hasSecretValue) (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)") (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsDump_IsAnAllowList) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DumpReportsEveryChoiceSettingInForce) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly) (test: backend/internal/server/settings_atrest_test.go#TestSettingsDump_UnreadableSecretIsNotSet)
22. `GET /admin/settings/policy` returns `step_up` and `server_kept` (sorted arrays, never null) from the table, and `connections_base_url: {usable, reason}` from `BASE_URL`. DESIGN gives the first two members in "Settings: one table (C-04, DE-9, C-20)" and adds the third where it describes the connections switch (spec: DESIGN.md, section "The person's controls and the administrator's"). `usable` is true when `BASE_URL` parses with an `http` or `https` scheme and a host, has a valid origin and no user info, has no path other than `/`, no query and no fragment, and uses `https`, or `http` with a loopback host (`localhost` or a loopback IP). Otherwise `reason` is one of four fixed sentences, in this order of checks: `BASE_URL is not a web address: it must look like https://help.example.com`; `BASE_URL is not a valid address: check the host and the port`; `BASE_URL must be the address of the help desk alone, with no path, query or fragment`; `BASE_URL must use https: plain http is accepted only for localhost`. `reason` is empty when `usable` is true. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettingsPolicy) (src: backend/internal/server/connections.go#usableBaseURL) (test: backend/internal/server/handler_admin_settings_policy_table_test.go#TestSettingsPolicy_MatchesTable)

### The System pages

23. The settings pages are fifteen flat routes under `/admin/settings/`, each with `beforeLoad: requireAdmin`, which runs `requireAuth` and then checks the role: a visitor whose `GET /me` fails goes to `/login`, a session that is restricted (`mfa_cleanup_required`) goes to `/mfa-cleanup` with its destination remembered, and a staff member or requester goes to `/dashboard`. (src: frontend/src/router.tsx#requireAdmin) (spec: DESIGN.md, section "Who sees what") (test: frontend/src/router.settings-pages.test.tsx#"sends someone signed out to the login page") (test: frontend/src/router.settings-pages.test.tsx#"turns a %s back to the dashboard") (test: frontend/src/router.mfa-cleanup.test.tsx#"a user already loaded that says so is sent to the cleanup screen too") (test: frontend/src/router.settings-pages.test.tsx#"registers one route per page, each with its own component")
24. `/admin/settings` redirects to `/admin/settings/general`, and `/admin/email-templates` to `/admin/settings/email/templates` with its query kept, each with `replace: true` and no user check of its own; the target route guards. (src: frontend/src/router.tsx#adminSettingsRoute) (src: frontend/src/router.tsx#adminEmailTemplatesRoute) (spec: DESIGN.md, section "Addresses and redirects") (test: frontend/src/router.settings-pages.test.tsx#"sends /admin/email-templates to the Templates tab, keeping the query") (test: frontend/src/router.settings-pages.test.tsx#"does not look at who is signed in: the page they land on does")
25. Each page with a draft sends only the keys edited on that page. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"General sends exactly the edited key")
26. Each page says under its title "Changes here need a signed-in browser session; an API key or OAuth client cannot make them.", and a field whose key is in the policy's `step_up` list carries a lock whose text begins "Saving this asks you to confirm it's you". (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell) (src: frontend/src/pages/admin/settings/primitives.tsx#StepUpLock) (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"marks the fields whose key the server lists, and only those")

### Storing secret values

27. A write to a secret key (`admin.IsSecretKey`: a policy row with the `DumpFlag` class, five keys) is sealed before it is stored. `Store.seal` seals the value's JSON text with AES-256-GCM under a key derived from `SESSION_SECRET`, with `settings/<key>` in the associated data (after the envelope version and the key id), so a value moved to another key does not open. The envelope is stored as a JSON string. An empty value is stored as empty, because empty means unset. A store with no key refuses the write with `ErrSecretKeyMissing` and writes nothing in clear. Non-secret keys are stored as plain JSON. `SetSAMLSPPair` seals `saml_key_pem` the same way, in its own transaction. (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/atrest/atrest.go#Key.Seal) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EmptySecretIsStoredAsEmptyString) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_WithoutKeyRefusesSecretWrite) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_NonSecretKeysStayPlain) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_SwappedSecretsReadAsUnreadable)
28. A sealed secret is opened on every read (`Get`, `GetMany`, `List`); a secret stored as legacy plaintext, or unset, is returned as stored (the start seals plaintext, see Configuration). One that does not open is `admin.ErrSecretUnreadable`: a single read returns it, and a listing leaves it out, so a caller reads it as unset. Each key a PATCH saves goes through `SetMany`, and so through `seal`, before the transaction opens, so a missing secrets key writes nothing. (src: backend/internal/database/adminstore/adminstore.go#Store.reveal) (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_SecretRoundTripsThroughGetListGetMany) (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured)

### Checks added in 1.3.0

29. The two MFA profile keys are choice settings: `saml_mfa_profile` is one of `none`, `standard`, `entra` and `entra-pki-only`, and `oidc_mfa_profile` is one of `none`, `standard` and `factors`. A null, a wrong type or any other string is refused `400` with `invalid_saml_mfa_profile` or `invalid_oidc_mfa_profile` and nothing is written; a stored value that is not one of the list reads as `none`, the profile that recognises least, so a damaged row never widens which sign-ins count as having used a second factor. Both are step-up and session-read. What each profile counts is in [[saml]] and [[oidc]]. (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/domain/admin/service.go#Service.SAMLMFAProfile) (src: backend/internal/domain/admin/service.go#Service.OIDCMFAProfile) (src: backend/internal/domain/admin/settings.go#KeySAMLMFAProfile) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)
30. `reopen_target_status_name` refuses the two terminal statuses: a body that names `Resolved` or `Closed` is answered `400 invalid_reopen_target` ("the reopen target cannot be Resolved or Closed; choose New or an active custom status") and writes nothing. An unknown or inactive name is still accepted and falls back to New when a ticket reopens, as does a `Resolved` or `Closed` value stored before the refusal. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_reopen_target_terminal_test.go#TestUpdateSettings_ReopenTargetRefusesTerminalStatuses)
31. The SSO guard of the PATCH runs on more than the SAML and OIDC fields. (a) A body that saves a non-empty `allowed_email_domains` is judged against the active administrators as they will be: it is refused `400 bad_request` (`ErrWouldOrphanInstance`) when no administrator could sign in afterwards, and otherwise answers `200` with a warning that names the administrators the list excludes and says which of them have no password; an empty list is never refused. Only administrators who hold a single sign-on binding can be excluded, and an administrator who has been exempted from the list is not counted. (b) A body that leaves OIDC enabled must load: the provider is built from the merged candidate before anything is written, and one that cannot be loaded answers `400 invalid_oidc_config` with a fixed message (the fetch error goes to the log only). (c) An `oidc_issuer_url` that changes must be an https URL, with no exception for a loopback host: `400 invalid_url`; an issuer left as stored is not judged, so a 1.2 install's http issuer keeps loading and is warned about. (d) A `saml_metadata_url` a body sets must load as identity provider metadata, or the whole body is refused `400`, again with a fixed message. A refusal takes the whole body down with it. (e) Setting `saml_enabled` (require SAML for staff and users) while OIDC is loaded answers `200` with the warning that OIDC sign-in is then limited to administrators too. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard) (src: backend/internal/server/handler_admin_sso_guard.go#oidcIssuerRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#Server.metadataURLLoadRefusal) (src: backend/internal/server/handler_admin_settings.go#requireSAMLStopsOIDCWarning) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_AllowedDomainsWarnsOfExcludedAdministrators) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_AllowedDomainsRefusedWhenEveryAdministratorIsStranded) (test: backend/internal/server/sso_oidc_decisions_test.go#TestPatchSettings_RequireSAMLWarnsThatOIDCStopsForNonAdministrators)

## Edge cases

1. A typo such as `mfa_enabld`, a key in the wrong case (`Site_Name`), or an unknown key beside a valid one: `400 unknown_setting` naming it, and nothing is written. (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody)
2. A page sends back `oidc_client_secret_set: true` from the dump: `400 readonly_setting` naming the flag; nothing is written, not even the valid keys beside it. (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag)
3. A stale session sends a step-up key with a value the validation would refuse: `403 reauth_required`, not a validation error, and nothing is written; a session-only key alone on the same stale session is written. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)
4. A stale session sends a step-up key with an unknown or server-kept key: the unknown or read-only refusal comes first. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)
5. An administrator's API key that holds the legacy `settings:write` scope (the test's harness key; no key minted today holds it, and one without it gets `403 insufficient_scope`) sends any known key, even `null`: `403 session_required`, and the stored values are unchanged. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey)
6. A stray row that no policy row knows, such as one left by an old build: left out of the dump, whatever it holds. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsDump_IsAnAllowList)
7. A choice setting damaged in the database: the dump shows the reader's fallback (or leaves the key out for `attachment_scan_policy`, which has no fixed fallback), and a save of other keys still succeeds. (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DumpReportsEveryChoiceSettingInForce) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DamagedScanPolicyIsReportedUnsetWhateverTheAddress) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DamagedChoiceSettingDoesNotBlockOtherSaves)

## Flows

```mermaid
flowchart TD
    A["PATCH /api/v1/admin/settings"] --> M["admin router: RequireRole admin, RequireMFA"]
    M --> RS["RequireResource settings; DenyMachineCredentials"]
    RS --> H{"handler: machine?"}
    H -- yes --> X1["403 session_required"]
    H -- no --> D{"decode map"}
    D -- bad --> X2["415 / 413 / 400"]
    D -- ok --> RO{"server-kept or _set key?"}
    RO -- yes --> X3["400 readonly_setting"]
    RO -- no --> UK{"unknown key?"}
    UK -- yes --> X4["400 unknown_setting"]
    UK -- no --> SU{"step-up key and proof older than 15 min?"}
    SU -- yes --> X5["403 reauth_required"]
    SU -- no --> PK["per-key checks, then SSO guard"]
    PK -- refused --> X6["400 with the key's code; 500 if a lookup in a check fails"]
    PK -- pass --> W["SetMany, all keys or none; reload SSO; collect warnings"]
    W --> OK["204, or 200 with warning"]
```

Caption: the layers a settings write passes, in the order the router and
`handleUpdateSettings` run them; the per-key order is in [[settings-keys#Flows]].
(src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/routes.go#Server.adminRouter)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/settings` | `getSettings` | `admin.settings.read`: administrator; session or an API key with `settings:read`, which is not shown the SAML and OIDC rows (rule 21) |
| PATCH | `/api/v1/admin/settings` | `updateSettings` | `admin.settings.write`: administrator session only; step-up for the step-up keys |
| GET | `/api/v1/admin/settings/policy` | `getSettingsPolicy` | `admin.settings.read` |

(src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/table.go#table) (src: docs/api/openapi.yaml#getSettings) (src: docs/api/openapi.yaml#updateSettings) (src: docs/api/openapi.yaml#getSettingsPolicy)

`GET /admin/security-warnings` and `GET /admin/post-upgrade` share the settings resource and the
`admin.settings.read` capability; they are described in [[update-check]] and
[[post-upgrade-wizard]]. The Multi-factor authentication section of the Authentication page also
reads `GET /admin/post-upgrade`, for its `factor_holders` count by role. (src: frontend/src/pages/admin/settings/sections/MFASection.tsx#MFASection)

### MCP tools

Not applicable: no MCP tool reads or writes settings.

### UI

The System section of the admin sidebar. Each address is its own route and component, with no
layout route. Pages and their sections, in order, as the components render them:

| Address | Component | Sections |
|---|---|---|
| `/admin/settings/general` | `GeneralSettingsPage` | Tickets (tracking number prefix, Show Items to registered users, and the copy-recipient controls: Allow copy recipients on tickets, Allow file uploads from copy recipients while that is on, and four limits, [[copy-recipients]]), Ticket lifecycle, Updates |
| `/admin/settings/features` | `FeaturesSettingsPage` | tab SLA: SLA |
| `/admin/settings/branding` | `BrandingSettingsPage` | Identity, Icon |
| `/admin/settings/email` | `EmailSettingsPage` | tab Notifications: Unsent email (only when mail was given up on), Staff email about tickets, SLA alerts |
| `/admin/settings/email/templates` | `EmailTemplatesSettingsPage` | tab Templates: the template list and editor |
| `/admin/settings/attachments` | `AttachmentSettingsPage` | Uploads, File size, Malware scanning, Reputation lookup |
| `/admin/settings/guest-access` | `GuestAccessSettingsPage` | Submissions (a radio group, Off, Copy recipients only or Guest submission, that writes the pair `guest_submission_enabled` and `guest_cc_enabled` together; then Guests may attach files, Show Types to guests, Show Items to guests, and the two guest upload limits) |
| `/admin/settings/authentication` | `AuthenticationSettingsPage` | six tabs (#885): General (Allowed email domains, Multi-factor authentication, Passwords, Trusted networks, Registration); `/saml` SAML (its select for the MFA claims profile, `saml_mfa_profile`, and a warning never to send an MFA claim unconditionally); `/oidc` OIDC / OpenID Connect (its MFA claims select, `oidc_mfa_profile`; it also says when the saved configuration is not running); `/api` API keys; `/mcp` AI assistants (MCP) and AI assistant connections; `/connected-apps` Connected apps across the help desk (no Save). Each tab with a draft saves with its own page's Save changes |
| `/admin/settings/privacy` | `PrivacySettingsPage` | Ticket visibility, Available queue, Audit log, Privacy |

The MFA claims selects are in `SAMLSettingsSection` and `OIDCSettingsSection`, which share one warning (`SSOMFAClaimWarning`): never to send an MFA claim unconditionally, because a fixed attribute mapper makes every sign-in count as multi-factor. (src: frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.tsx#SSOMFAClaimWarning) (src: frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx#OIDCSettingsSection) (test: frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.test.tsx#"is on the OIDC section")

Components live in `frontend/src/pages/admin/settings/` and its `sections/` folder. The shell,
the per-page draft (`useSettingsDraft`), the patch (`buildSettingsPatch`) and the leave guard are
described in [[settings-shell-and-drafts]]. A `403 reauth_required` answer is handled by the
shared API client, which asks the person to confirm it is them and retries once
([[fresh-proof-reauth]]).

![System General settings: the tracking number prefix, showing items to registered users, the reopen window and reopening closed tickets](../../assets/screenshots/08-admin-settings.png)

*Screen: system settings, general, signed in as Alex Rivera (admin), main seed. Shot 08-admin-settings.png, captured at 7ca7e671078d.*

The capture predates the copy-recipient controls that now follow Show Items to registered users in the Tickets section.

## Configuration

Every key is catalogued in [[settings-keys]]. Three environment variables feed settings:
[[env-vars#SLA_ENABLED]], [[env-vars#CLAMAV_ADDR]] and [[env-vars#BASE_URL]] (see
[[settings-keys#Configuration]]). `SESSION_SECRET` is not a setting, but the five secret keys are
sealed under a key derived from it (rule 27). `run` derives the key before the migrations, then calls `atreststore.Open` after them and before any store or listener starts. `Open` runs in one transaction under an advisory lock and refuses the start, writing nothing, when a stored value is sealed under another key id or when the `secret_key_check` row does not open under this key. Otherwise it writes the check row (inserting it, or re-keying it when no stored value is sealed under the old key), seals every secret still stored in clear (the secret settings among them), and reports secrets sealed under this key that do not open, which then read as unset. See [[adr-0031-secrets-sealed-under-session-secret]] and [[pkg-atrest]]. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#Report)

## Events and audit

A change to a step-up setting writes `security_settings_changed`, naming the settings and no
value, in the save's transaction ([[audit]] edge case 16). A change of
`audit_mask_requester_names` writes `audit_mask_changed`. No other key writes an audit entry, and
no event is raised. The SAML
service-provider pair is written with its audit entry by its own route. See
[[settings-keys#Events and audit]] and [[audit]].
(src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange)

## Security notes

- **No machine writes configuration.** The route and the handler both refuse a machine
  credential ([[adr-0019-settings-one-table]], [[capability-table]]).
- **Step-up for keys that decide sign-in, acceptance or a standing channel.** A stale or stolen
  session cannot change them without a fresh proof ([[fresh-proof-reauth]]).
- **Secrets are write-only over the API** and redacted in audit diffs. They are stored sealed in
  `settings.value` (rule 27), under a key derived from `SESSION_SECRET`, so a database dump alone
  does not reveal them. Their protection is only as good as that secret. Other keys are plain JSON
  ([[settings-keys#Security notes]], [[accepted-risks]]).
- **The SSO configuration is session-only to read as well as to write.** The dedicated `GET`
  routes and the dump refuse it to a machine credential (rule 21), since the identity provider's
  address and metadata show how sign-in works. (src: backend/internal/server/routes.go#Server.adminRouter)
- **Refuse rather than store.** Unknown keys, presence flags and wrong types are refused by name,
  because a value accepted and then ignored misleads the operator.

## Tests that pin it

- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow`: every key has a row.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions`: the classes, the five secret keys and the 46 session count.
- `backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk`: step-up position and effect.
- `backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey`: no machine writes.
- `backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsDump_IsAnAllowList`: the dump.
- `backend/internal/server/handler_admin_settings_policy_table_test.go#TestSettingsPolicy_MatchesTable`: the policy endpoint.
- `frontend/src/pages/admin/settings/settings-pages.test.tsx#"General sends exactly the edited key"`: per-page saves.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly`: which keys carry the session-read flag.
- `backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute`: the SSO `GET` routes (subtest "reading the configuration is refused too") and the dump (subtest "the generic settings dump") refuse a machine credential.
- `backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed`: every secret key is stored sealed (`TestAdminStore_NonSecretKeysStayPlain`: the others are not).

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with operationId and capability cell
- [x] C3 MCP twins listed (none)
- [x] C4 settings keys and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 events and audit actions listed
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked ([[adr-0019-settings-one-table]], [[adr-0014-fail-closed-defaults]])
- [x] C10 open questions flagged, not guessed
- [x] C11 every fact a rebuilder needs is stated here, not only cited
- [x] Feature-specific: adding a key means a `Key*` constant, a policy row (writer and dump), the
  test lists or session count, a check in `handleUpdateSettings` (a `choiceSettings` entry for a
  choice key), a reader with its default on `admin.Service` (a migration seeds a starting value only when an upgrade must differ from a fresh install, rule 20), an entry in the OpenAPI
  `SettingsValues` schema, and a control in a System page section

## Open questions

> [!question] DESIGN.md, section "The pages", lists these sections for the Authentication page: "SAML · OIDC / OpenID Connect · Multi-factor authentication (with #616's passkey roles) · Passwords · API keys · Registration". `AuthenticationSettingsPage` renders those six in that order and then three more, in this order: AI assistants (MCP), AI assistant connections, Connected apps across the help desk.

> [!question] The test comment above `TestOpenAPISpec_SettingsValuesDeclareTheChoiceSettings` says: "PATCH /admin/settings refuses a name the spec does not list, so a setting the server accepts but components.schemas.SettingsValues does not declare is a document that lies about its own API. #711's three settings are declared as booleans and are session writes in the settings table, and so is mcp_enabled (H4: on when absent). Only these four: other settings are also missing from SettingsValues (the scope, auto-assign and server-kept keys), which is a gap of its own." In `docs/api/openapi.yaml` the `SettingsValues` schema declares 76 of the 78 keys, `ticket_scope_enforced`, `auto_assign_group_id`, `auto_assign_user_ids` and `site_logo_url` among them; the two it omits are `password_rehash_started_at` and `update_check_result`.

> [!question] DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)", describes the session class as: "every other key, including `attachment_max_mb` (it costs disk, it does not let anything in), `ticket_scope_enforced`, the guest switches (`guest_submission_enabled`, `guest_attachments_enabled`) and `ticket_cc_attachments_enabled` (a copy's upload switch, S8), which stay session by the same review, and the eleven keys a key could change until now and the ruling on each: `site_name` (the name the sign-in page shows, a phishing aid), `ticket_prefix` (the numbering every ticket carries), `sla_enabled` and `sla_alerts_enabled` (whether breach mail goes to staff), `reopen_window_days` and `reopen_target_status_name` (who may reopen and to what, the family of `closed_reopen_policy`), the four `staff_email_*_override` keys (mail forced on every staff member), and `post_upgrade_130_seen` (a key must not dismiss the upgrade questions for the administrators)". The comment above `settingPolicy` says: "settingPolicy is every setting there is (docs/DESIGN.md, API hardening -> Settings). KnownKeys, IsKnownKey, IsServerKeptKey, StepUpKeys and SecretKeys are read from it, and a test fails for a Key constant that is not a row, so a setting cannot be added without both decisions. A new setting is one line here. No setting is writable by a machine credential: the review of 1.3.0 found nine keys a key could still change that decide who may reopen, what mail staff get, what the sign-in page says and how tickets are numbered, and none of them was ordinary configuration. A fourth Writer would be added the day one is." The list in `TestSettingPolicy_TheDecisions` under the comment "The nine keys a key could change before 1.3.0 are session writes now, and so is everything else that is not on the lists above." names `site_name`, `ticket_prefix`, `sla_enabled`, `sla_alerts_enabled`, `reopen_window_days`, `reopen_target_status_name`, `staff_email_assigned_override`, `post_upgrade_130_seen` and `mcp_enabled`.
