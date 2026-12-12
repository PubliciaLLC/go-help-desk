---
title: Settings
type: chapter
area: features
owner_area: backend
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/database/adminstore/**
  - backend/queries/settings.sql
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/routes.go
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
migrations: ["000001"]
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
([[configuration-loading]]).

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
- **Session-read**: a policy flag (`SessionRead`) on the ten SAML and OIDC keys. A machine
  credential is not shown those rows in the dump, their `_set` flags included, and the dedicated
  SAML and OIDC `GET` routes refuse it too.
- **Sealed secret**: a row of a `DumpFlag` key, stored as an AES-256-GCM envelope rather than
  plain JSON (rule 27).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `settings` | `key` text primary key, `value` JSONB not null; read one key, several keys, or all; written by upsert | [[data-instance-and-misc#settings]] |

The queries file has five statements: `GetSetting` (one key; no row is `admin.ErrSettingNotFound`),
`GetSettingsByKeys` (several keys in one statement, used by `Service.Snapshot`), `ListSettings`
(all rows, ordered by key), `SetSetting` (insert, or update the value on conflict) and
`SetSettingIfEmpty` (the same upsert, but it updates only while the stored value is the JSON empty
string `""`, and it reports the rows affected). Only `Store.SetSAMLSPPair` uses `SetSettingIfEmpty`
([[saml]]).
(src: backend/queries/settings.sql:2) (src: backend/queries/settings.sql:5) (src: backend/queries/settings.sql:8) (src: backend/queries/settings.sql:17) (src: backend/queries/settings.sql:22) (src: backend/internal/database/adminstore/adminstore.go#Store.Get) (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair) (src: backend/internal/domain/admin/service.go#Service.Snapshot)

## Rules

### Declaring a key

1. A setting is a `Key*` string constant in the admin domain package plus exactly one row in `settingPolicy`; `KnownKeys`, `IsKnownKey`, `IsServerKeptKey`, `StepUpKeys`, `ServerKeptKeys` and `SecretKeys` are all derived from that one map. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/admin/settings.go#KnownKeys) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
2. A test parses the package's source for every `Key*` string constant and fails when one has no row, or a row has no constant, so a key cannot be added without choosing its writer and dump class. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow) (test: backend/internal/domain/admin/settings_policy_test.go#TestKnownKeys_MatchesTable)
3. The table has 80 rows: 27 step-up (2 of them secrets), 3 server and 50 session (5 of them secrets). The step-up, server and secret lists are pinned by name and the session count by number, so moving a key between classes fails a test. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)
4. Every key that decides who may sign in (SAML, OIDC, MFA, passkey, self-signup, open registration, allowed email domains) is step-up. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_AuthKeysAreStepUp)
5. A key whose name contains `key`, `secret`, `token`, `pass` or `pem` must be a flag or hidden, unless it is one of five keys shown by decision: `saml_cert_pem`, `api_key_max_lifetime_years`, `staff_can_create_api_keys`, `passkey_required_roles`, `password_rehash_grace_days`. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
6. A key is hidden from the dump if and only if the server writes it. (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)
7. No declared key ends in `_set` (none does at this commit), because the dump uses that suffix for presence flags; the PATCH refuses any key with that suffix as `readonly_setting`. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag)

> [!question] No test pins that no declared key ends in `_set`. `TestIsKnownKey` shows only that the
> flag `oidc_client_secret_set` is not a known key. The refusal above is tested; the absence of a
> declared `_set` key is true at this commit, and no test checks it.
8. Every key a migration seeds and every key the settings pages send through the draft accessors is a known key; two tests read the migration files and the page sources to check it. (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryMigrationSeededKeyIsKnown) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryKeyTheSettingsPageSendsIsKnown)
9. Every secret key is redacted to `[redacted]` in an audit diff, before and after. (src: backend/internal/domain/audit/audit.go#Redact) (test: backend/internal/server/audit_redact_secretsettings_test.go#TestRedact_CoversEverySecretSettingKey)

### Who may write

10. The PATCH route is administrator-only and second-factor-gated (`RequireRole(admin)`, `RequireMFA` on the admin router), needs the settings resource (`RequireResource(ResourceSettings)`), and carries `DenyMachineCredentials`. (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Who sees what")
11. The handler refuses a machine credential itself, with `403 session_required`, before it reads the body, so the rule holds even for a route opened by mistake. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_settings_machine_direct_test.go#TestSettingsHandler_RefusesAMachineWithoutTheRouter) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey)
12. No key is writable by a machine; there is no machine writer class. (src: backend/internal/domain/admin/settings.go#Writer) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")

### Validating a write

13. The outer checks of `PATCH /admin/settings` run in this order, and the first refusal ends the request with nothing written: machine credential (`403 session_required`); body decode into a map (`415`, `413`, `400`); a server-kept key or any key ending `_set` (`400 readonly_setting`, naming one such key; the check walks a map, so with several such keys the one named is not fixed); any key not in the table (`400 unknown_setting`, naming the first in sorted order); any step-up key on a session whose proof is older than 15 minutes, has no time, or is dated more than the clock-skew allowance in the future (`403 reauth_required`); then the per-key checks listed in [[settings-keys#Flows]]; then text that `jsonb` cannot hold in any string of any value, a list element or an object key included: a NUL, a raw byte that is not UTF-8, or a lone surrogate escape (`400 bad_request`, naming the key, the column is `jsonb`); then the SSO guard. The two `readonly_setting` messages are `<key> is recorded by the server and cannot be changed` for a server-kept key, and `<key> is a read-only presence flag from the settings dump, not a setting; send the key itself to change it` for a `_set` key. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/middleware/reauth.go#RecentAuth) (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody)
14. A body that names one bad key is refused whole: no other key in it is written. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag)
15. Most checked booleans, integers, strings and role lists are decoded with `unmarshalSetting`, which refuses a JSON `null` and a wrong type, and the handler answers `400 bad_request`. Five groups answer with another code: a choice setting with its own code (`refuseChoice`, table `choiceSettings`; null and a wrong type use that code too); `site_short_name` with `invalid_site_short_name` for a null, a wrong type or an invalid value; `ticket_prefix`, decoded with a bare `json.Unmarshal`, with `bad_request` for a non-string and `invalid_ticket_prefix` for a null (which decodes to the empty string) or an invalid string; a reputation toggle or key with `invalid_reputation_config`; the two auto-assign keys with `invalid_auto_assign` for a wrong type, a value that is not a UUID, an id that names nothing, and (for `auto_assign_user_ids`) a service account or a user who is not staff or an administrator; a JSON `null` for either key is accepted and stored, and a failed lookup is `500`. Some keys have no type check; [[settings-keys#Flows]] lists them. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting) (src: backend/internal/server/handler_admin_settings.go#refuseChoice) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_ChoiceSettingsRefusalsAreUnchanged)
16. Writes are not one transaction: once every check passes, the handler writes each key with its own `SetRaw` call, in map order, so a store fault part way leaves the earlier keys written. The SSO reload and the save of a changed `audit_mask_requester_names` run on a context detached from the request (`context.WithoutCancel`), so a client that disconnects does not stop them. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_audit.go#Server.saveAuditMask)
17. The answer is `204` with no body, or `200` with `{"warning": "..."}` when the SSO guard, the SSO reload, a newly enforced ticket scope or a required-but-unloaded SAML has something to say. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

### Defaults and reading

18. There is no table of defaults: each reader on `admin.Service` decides what an absent or unreadable key means. The generic getters (`GetBool`, `GetInt`, `GetString`) return an error for an absent row or a wrong type, and each named reader turns that into its default or passes the error on. (src: backend/internal/domain/admin/service.go#Service.GetBool) (src: backend/internal/domain/admin/service.go#Service.ReopenWindowDays) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
19. Most readers fall back to a default; the readers that return an error instead, and the readers whose fallback is not the default, are listed in [[settings-keys#Rules]] rule 20. (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced)
20. Migrations seed some keys; every other key is absent until written. A seeded value is a starting value, not a default: deleting the row gives the reader's default. (src: backend/internal/database/migrations/000001_init.up.sql:297) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_EveryMigrationSeededKeyIsKnown)

### The dump and the policy

21. `GET /admin/settings` is an allow-list: a row with no policy row, or a hidden row, is left out; a flag row becomes `<key>_set` (true when the stored JSON is a string that is not blank after trimming, or is any JSON value that is not a string); every declared secret gets a `_set` entry, `false` when there is no row; a choice setting reports the value its reader would use. The response is one flat JSON object: each shown key maps to its stored JSON (a choice setting to the value in force), and each `_set` entry to a boolean. A machine credential (an API key or an OAuth client) gets neither the ten session-read rows nor the `_set` flags of their secrets; a session gets them all. A stored secret that does not open is left out of the listing, so its `_set` is `false`. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (src: backend/internal/server/handler_admin_settings.go#hasSecretValue) (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)") (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsDump_IsAnAllowList) (test: backend/internal/server/handler_admin_settings_choice_test.go#TestSettings_DumpReportsEveryChoiceSettingInForce) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotSetLoginProvidersByAnyRoute) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly) (test: backend/internal/server/settings_atrest_test.go#TestSettingsDump_UnreadableSecretIsNotSet)
22. `GET /admin/settings/policy` returns `step_up` and `server_kept` (sorted arrays, never null) from the table, and `connections_base_url: {usable, reason}` from `BASE_URL`. `usable` is true when `BASE_URL` parses with an `http` or `https` scheme and a host, has a valid origin and no user info, has no path other than `/`, no query and no fragment, and uses `https`, or `http` with a loopback host (`localhost` or a loopback IP). Otherwise `reason` is one of four fixed sentences, in this order of checks: `BASE_URL is not a web address: it must look like https://help.example.com`; `BASE_URL is not a valid address: check the host and the port`; `BASE_URL must be the address of the help desk alone, with no path, query or fragment`; `BASE_URL must use https: plain http is accepted only for localhost`. `reason` is empty when `usable` is true. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettingsPolicy) (src: backend/internal/server/connections.go#usableBaseURL) (test: backend/internal/server/handler_admin_settings_policy_table_test.go#TestSettingsPolicy_MatchesTable)

### The System pages

23. The settings pages are nine flat routes under `/admin/settings/`, each with `beforeLoad: requireAdmin`: a signed-out visitor goes to `/login`, a staff member or requester to `/dashboard`. (src: frontend/src/router.tsx#requireAdmin) (spec: DESIGN.md, section "Who sees what") (test: frontend/src/router.settings-pages.test.tsx#"sends someone signed out to the login page") (test: frontend/src/router.settings-pages.test.tsx#"registers one route per page, each with its own component")
24. `/admin/settings` redirects to `/admin/settings/general`, and `/admin/email-templates` to `/admin/settings/email/templates` with its query kept, each with `replace: true` and no user check of its own; the target route guards. (src: frontend/src/router.tsx#adminSettingsRoute) (src: frontend/src/router.tsx#adminEmailTemplatesRoute) (spec: DESIGN.md, section "Addresses and redirects") (test: frontend/src/router.settings-pages.test.tsx#"sends /admin/email-templates to the Templates tab, keeping the query") (test: frontend/src/router.settings-pages.test.tsx#"does not look at who is signed in: the page they land on does")
25. Each page with a draft sends only the keys edited on that page. (src: frontend/src/pages/admin/settings/buildSettingsPatch.ts#buildSettingsPatch) (test: frontend/src/pages/admin/settings/settings-pages.test.tsx#"General sends exactly the edited key")
26. Each page says under its title "Changes here need a signed-in browser session; an API key or OAuth client cannot make them.", and a field whose key is in the policy's `step_up` list carries a lock whose text begins "Saving this asks you to confirm it's you". (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell) (src: frontend/src/pages/admin/settings/primitives.tsx#StepUpLock) (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"marks the fields whose key the server lists, and only those")

### Storing secret values

27. A write to a secret key (`admin.IsSecretKey`: a policy row with the `DumpFlag` class, seven keys) is sealed before it is stored. `Store.seal` seals the value's JSON text with AES-256-GCM under a key derived from `SESSION_SECRET`, with `settings/<key>` in the associated data (after the envelope version and the key id), so a value moved to another key does not open. The envelope is stored as a JSON string. An empty value is stored as empty, because empty means unset. A store with no key refuses the write with `ErrSecretKeyMissing` and writes nothing in clear. Non-secret keys are stored as plain JSON. (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/atrest/atrest.go#Key.Seal) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EmptySecretIsStoredAsEmptyString) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_WithoutKeyRefusesSecretWrite) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_NonSecretKeysStayPlain) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_SwappedSecretsReadAsUnreadable)
28. A sealed secret is opened on every read (`Get`, `GetMany`, `List`). One that does not open is `admin.ErrSecretUnreadable`: a single read returns it, and a listing leaves it out, so a caller reads it as unset. Each key a PATCH saves goes through `SetRaw`, and so through `seal`. (src: backend/internal/database/adminstore/adminstore.go#Store.reveal) (src: backend/internal/database/adminstore/adminstore.go#Store.revealAll) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_SecretRoundTripsThroughGetListGetMany) (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured)

## Edge cases

1. A typo such as `mfa_enabld`, a key in the wrong case (`Site_Name`), or an unknown key beside a valid one: `400 unknown_setting` naming it, and nothing is written. (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody)
2. A page sends back `oidc_client_secret_set: true` from the dump: `400 readonly_setting` naming the flag; nothing is written, not even the valid keys beside it. (test: backend/internal/server/handler_admin_secret_flag_test.go#TestSettings_RefuseAWriteToASecretPresenceFlag)
3. A stale session sends a step-up key with a value the validation would refuse: `403 reauth_required`, not a validation error, and nothing is written; a session-only key alone on the same stale session is written. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)
4. A stale session sends a step-up key with an unknown or server-kept key: the unknown or read-only refusal comes first. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_StepUpKeysAsk)
5. An administrator's API key sends any known key, even `null`: `403 session_required`, and the stored values are unchanged. (test: backend/internal/server/handler_admin_settings_policy_test.go#TestSettingsPatch_MachineRefusedEveryKey)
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
    PK -- pass --> W["SetRaw each key; reload SSO; collect warnings"]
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
| `/admin/settings/general` | `GeneralSettingsPage` | Tickets, Ticket lifecycle, Updates |
| `/admin/settings/features` | `FeaturesSettingsPage` | tab SLA: SLA |
| `/admin/settings/branding` | `BrandingSettingsPage` | Identity, Icon |
| `/admin/settings/email` | `EmailSettingsPage` | tab Notifications: Staff email about tickets, SLA alerts |
| `/admin/settings/email/templates` | `EmailTemplatesSettingsPage` | tab Templates: the template list and editor |
| `/admin/settings/attachments` | `AttachmentSettingsPage` | Uploads, File size, Malware scanning, Reputation lookup |
| `/admin/settings/guest-access` | `GuestAccessSettingsPage` | Submissions |
| `/admin/settings/authentication` | `AuthenticationSettingsPage` | SAML, OIDC / OpenID Connect, Multi-factor authentication, Passwords, API keys, Registration, AI assistants (MCP), AI assistant connections, Connected apps across the help desk |
| `/admin/settings/privacy` | `PrivacySettingsPage` | Ticket visibility, Available queue, Audit log, Privacy |

Components live in `frontend/src/pages/admin/settings/` and its `sections/` folder. The shell,
the per-page draft (`useSettingsDraft`), the patch (`buildSettingsPatch`) and the leave guard are
described in [[settings-shell-and-drafts]]. A `403 reauth_required` answer is handled by the
shared API client, which asks the person to confirm it is them and retries once
([[fresh-proof-reauth]]).

![System General settings: the tracking number prefix, showing items to registered users, the reopen window and reopening closed tickets](../../assets/screenshots/08-admin-settings.png)

*Screen: system settings, general, signed in as Alex Rivera (admin), main seed. Shot 08-admin-settings.png, captured at 886631b18f9b.*

## Configuration

Every key is catalogued in [[settings-keys]]. Three environment variables feed settings:
[[env-vars#SLA_ENABLED]], [[env-vars#CLAMAV_ADDR]] and [[env-vars#BASE_URL]] (see
[[settings-keys#Configuration]]). `SESSION_SECRET` is not a setting, but the seven secret keys are
sealed under a key derived from it (rule 27). A start with a `SESSION_SECRET` that does not open the
stored secrets stops before any store or listener starts, and the check writes nothing (the migrations have already run). (src: backend/cmd/server/main.go#run) (src: backend/internal/database/atreststore/open.go#Open)

## Events and audit

`PATCH /admin/settings` audits only a change of `audit_mask_requester_names`, as
`audit_mask_changed`; no other key writes an audit entry, and no event is raised. The SAML
service-provider pair is written with its audit entry by its own route. See
[[settings-keys#Events and audit]] and [[audit]].
(src: backend/internal/server/handler_admin_audit.go#Server.saveAuditMask)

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
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions`: the classes and the 50 session count.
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
  choice key), a reader with its default on `admin.Service`, an entry in the OpenAPI
  `SettingsValues` schema, and a control in a System page section

## Open questions

> [!question] The writes of one PATCH are not a transaction (rule 16). A store fault part way
> leaves some keys written although the client is told the request failed. DESIGN does not
> address it.

> [!question] DESIGN's page table lists six sections for Authentication; the page also renders the
> MCP sections (`MCPSection`, `MCPConnectionsSection`, `ConnectedAppsOrgSection`), which other
> DESIGN sections place under Authentication. Not a conflict, but the #674 table is incomplete.

> [!question] `TestOpenAPISpec_SettingsValuesDeclareTheChoiceSettings` says the OpenAPI
> `SettingsValues` schema still omits some known keys (scope, auto-assign and the server-kept
> keys). A rebuilder cannot take that schema as the full key list; [[settings-keys]] is.

> [!question] DESIGN describes the policy response in two places. The section "Settings: one table (C-04, DE-9, C-20)" gives `{"step_up": [...], "server_kept": [...]}`; the section "The person's controls and the administrator's" says the route gains `connections_base_url: {"usable": bool, "reason": "…"}`. The code returns all three (rule 22), so DESIGN and the code agree; only the first section is out of date.

> [!question] DESIGN speaks of "the eleven keys a key could change until now". The code comment above
> `settingPolicy` says nine keys, and the two lists differ. No behaviour depends on the count.
