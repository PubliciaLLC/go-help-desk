---
title: Package admin
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/admin/**
  - backend/internal/database/adminstore/**
design_sections:
  - Admin-Wide Audit View
  - Ticket CC recipients
  - Guest Submission (Optional, Off by Default)
migrations: []
openapi_tags:
  - "Admin: Settings"
aliases: [admin package, settings package]
---
# Package admin

`backend/internal/domain/admin`

## Responsibility

The package is the reader and writer of the instance's settings: the key-and-value table an administrator edits. It owns the table of every setting key and three decisions for each: which kind of session may write it (a signed-in session, a session that has just proved its identity, or nobody), what the settings dump shows of it, and whether a machine credential may read it at all (`SessionRead`, true for the SAML and OIDC keys). It also gives typed readers that fail closed or open as each setting requires, and the validators that refuse a bad value at save time. Since 1.3.0 it also holds the copy-recipient (CC) switches and limits and derives the one "guest position" from the two guest switches. It does not run the sign-in flows, the reputation checks or the copy-recipient rules themselves; it supplies the settings they read. At the pinned commit the table holds 76 keys: 27 step-up, 3 server-kept and 46 session-written, with 5 write-only secrets and 10 keys that carry `SessionRead` (counted from `settingPolicy`, not copied). (src: backend/internal/domain/admin/settings.go#settingPolicy)

## Imports

- Allowed: the standard library, `github.com/google/uuid`, four domain packages (`audit`, `auth`, `notification` and `ticket`), and `github.com/publiciallc/go-help-desk/backend/internal/antivirus`, which is an infrastructure package. The package does not import `internal/atrest`: the sealing of secret settings is in `adminstore`, and this package only names the keys and the errors. The antivirus import is a departure from the layering rule (see [[layering-and-dependencies]], rule 14).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`. The store is `Store` here, implemented by `backend/internal/database/adminstore`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Store` | interface | Reads and writes raw setting values: `Get` (one key), `Set` and `List` (src: backend/internal/domain/admin/settings.go#Store) |
| `ManyGetter` | interface | Optional second interface a store may implement to read several keys in one statement (`GetMany`). The database store does; a store without it is read key by key (src: backend/internal/domain/admin/service.go#ManyGetter) |
| `ErrSettingNotFound` | var | What a store's `Get` wraps when a key has no row. That is "unset", not a fault, and every other error from `Get` is a fault (src: backend/internal/domain/admin/service.go#ErrSettingNotFound) |
| `SPPairStore` | interface | Writes the SAML service-provider certificate and key with its audit entry in one transaction (src: backend/internal/domain/admin/settings.go#SPPairStore) |
| `Writer` | type | `WriterSession`, `WriterStepUp` or `WriterServer`. A machine credential is never a writer (src: backend/internal/domain/admin/settings.go#Writer) |
| `Dump` | type | `DumpShown`, `DumpFlag` (a write-only secret reported as `<key>_set`) or `DumpHidden` (src: backend/internal/domain/admin/settings.go#Dump) |
| `SettingPolicy` | type | The writer, the dump and `SessionRead` (a machine credential may not read the key, its dump flag included) for one key (src: backend/internal/domain/admin/settings.go#SettingPolicy) |
| `IsSecretKey` | func | Whether a key is write-only, the same set as `SecretKeys`. The database seals these values at rest (src: backend/internal/domain/admin/settings.go#IsSecretKey) |
| `ErrSecretUnreadable`, `ErrSecretKeyMissing` | var | What a store wraps when a sealed secret does not open (read as unset), and what it returns when it has no key to seal a secret with (the write is refused) (src: backend/internal/domain/admin/service.go#ErrSecretUnreadable) (src: backend/internal/domain/admin/service.go#ErrSecretKeyMissing) |
| `settingPolicy` | func | The table: every known key with its policy (src: backend/internal/domain/admin/settings.go#settingPolicy) |
| `Policy`, `KnownKeys`, `IsKnownKey` | func | The policy row for a key, the sorted list of known keys, and whether a key is known (src: backend/internal/domain/admin/settings.go#Policy) |
| `IsServerKeptKey`, `ServerKeptKeys`, `StepUpKeys`, `SecretKeys` | func | The keys the server writes, the keys that need a fresh proof, and the write-only keys (src: backend/internal/domain/admin/settings.go#IsServerKeptKey) |
| `ValidInfectedHandling`, `ValidMismatchHandling`, `ValidReputationRefresh`, `ValidAPIKeyMaxLifetime`, `ValidAttachmentMaxMB` and four other `Valid…` functions | func | Save-time validators. The readers fall back to a default and do not refuse (src: backend/internal/domain/admin/settings.go#ValidInfectedHandling) |
| `Service`, `NewService` | type, func | Holds the store, and reads the settings (src: backend/internal/domain/admin/service.go#NewService) |
| `Service.GetBool`, `GetInt`, `GetString`, `SetBool`, `SetInt`, `SetString`, `GetRaw`, `SetRaw`, `ListAll` | method | The raw readers and writers (src: backend/internal/domain/admin/service.go#Service.GetBool) |
| `Snapshot`, `Service.Snapshot` | type, method | Reads several keys in one batch when the store is a `ManyGetter`, else one read per key, and answers the typed questions (`GuestSubmissionEnabled`, `GuestsShowTypes`, `GuestsShowItems`, `UsersShowItems`, `TicketCCEnabled`, `TicketCCAttachmentsEnabled`, `TicketScopeEnforced`) from that batch. A read that fails is an error, and a key with no row is off (src: backend/internal/domain/admin/service.go#Service.Snapshot) |
| `Service.SetSAMLSPPair` | method | Writes the SAML service-provider pair with its audit entry. It returns an error when the store does not implement `SPPairStore` (src: backend/internal/domain/admin/service.go#Service.SetSAMLSPPair) |
| `Service.SAMLSettings` | method | Reads the four SAML settings (metadata URL, metadata XML, certificate, key) in one query. An unset one is `""`, but a failed read is an error, so a reload cannot mistake a database fault for "SAML is not configured" (src: backend/internal/domain/admin/service.go#Service.SAMLSettings) |
| `Service.GuestSubmissionEnabled`, `Service.ReadGuestSubmission` | method | The guest-submission switch for display, and for a decision. `ReadGuestSubmission` reads that one key and returns the read error (no row or a non-boolean is off) (src: backend/internal/domain/admin/service.go#Service.ReadGuestSubmission) |
| `GuestSwitches`, `Service.ReadGuestSwitches` | type, method | The five guest switches (`guest_submission_enabled`, `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_attachments_enabled`, `guest_attachments_enabled`) read together through `Snapshot`. A failed read is an error, never "off" (src: backend/internal/domain/admin/service.go#Service.ReadGuestSwitches) |
| `GuestPosition`, `PositionOf`, `GuestSwitches.Position` | type, func, method | The one answer to "what may a guest do here": `off`, `copy_recipients_only` or `guest_submission`, derived from the submission and guest-CC switches (src: backend/internal/domain/admin/service.go#PositionOf) |
| `Service.GuestAttachmentsEnabled`, `Service.GuestUploadsSwitch` | method | `GuestAttachmentsEnabled` is the guest upload switch AND guest submission on. `GuestUploadsSwitch` is the stored switch alone, which a copy's upload does not read (src: backend/internal/domain/admin/service.go#Service.GuestUploadsSwitch) |
| `Service.GuestCCEnabled`, `Service.TicketCCEnabled`, `Service.TicketCCAttachmentsEnabled` | method | The three copy-recipient switches. Each reads off when absent or damaged (src: backend/internal/domain/admin/service.go#Service.TicketCCEnabled) |
| `Service.TicketCCMaxPerTicket`, `TicketCCAddsPerHour`, `TicketCCNewPerAddressPerDay`, `TicketCCGuestAddsPerDay`, `ValidTicketCCMaxPerTicket` and three more `ValidTicketCC…` | method, func | The four copy-recipient limits: per ticket 1 to 25 (default 10), adds per person per hour 1 to 50 (10), new copies of one address per day 1 to 20 (3), copies the whole guest side may add per day 4 to 1000 (100). Absent, unreadable or out of range reads as the default (src: backend/internal/domain/admin/service.go#Service.TicketCCMaxPerTicket) (src: backend/internal/domain/admin/settings.go#ValidTicketCCGuestAddsPerDay) |
| `Service.MCPEnabled` | method | Whether `/mcp` answers. No row is on; a failed read or a non-boolean is an error (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) |
| `Service.MCPConnectionsEnabled`, `Service.ReadMCPConnectionsEnabled`, `Service.MCPConnectionRedirectHosts` | method | The OAuth-connection switch (absent is off) for display and for the `/mcp` path, and the stored redirect-host list as raw JSON with a `present` flag; a failed read is an error, never "no restriction" (src: backend/internal/domain/admin/service.go#Service.ReadMCPConnectionsEnabled) (src: backend/internal/domain/admin/service.go#Service.MCPConnectionRedirectHosts) |
| `Service.AttachmentScanPolicy` | method | The scan policy: a valid saved value, else `required` when a scanner address is set, else `off` (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) |
| `Service.TicketScopeEnforced` | method | Whether staff see only their groups' tickets. It defaults to off (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) |
| `Service.ReputationRefresh`, `Service.ReputationRefreshInterval` | method | The reputation re-check interval, as a name and as a duration (src: backend/internal/domain/admin/service.go#Service.ReputationRefresh) |
| `Service.ReputationEnabled`, `Service.ReputationKey`, `Service.EnabledReputationProviders`, `ReputationProviders`, `ReputationSettingKeys` | method, func | The reputation providers: whether each is on, its key, and the list of providers this build covers (src: backend/internal/domain/admin/service.go#Service.ReputationEnabled) |
| `Service.SiteName`, `Service.SiteNames`, `ValidSiteShortName`, `DefaultSiteName`, `SiteShortNameMaxRunes` | method, func, const | The site's name and short name. The default name is "Go Help Desk", and the short name is at most 30 runes (src: backend/internal/domain/admin/service.go#DefaultSiteName) |
| `Service.GetSAMLConfig`, `Service.SetSAMLConfig`, `Service.SAMLConfigured`, `Service.GetOIDCConfig`, `Service.SetOIDCConfig`, `Service.OIDCConfigured` | method | The single-sign-on settings (src: backend/internal/domain/admin/service.go#Service.GetOIDCConfig) |
| `Service.StaffEmailOverrides`, `Service.StaffEmailSLAOverride` | method | The administrator's on-or-off choice for each staff mail switch (src: backend/internal/domain/admin/service.go#Service.StaffEmailOverrides) |
| `Service.AutoAssignGroupID`, `Service.AutoAssignUserIDs` | method | The auto-assignment target settings (src: backend/internal/domain/admin/service.go#Service.AutoAssignGroupID) |
| `Service.AuditRetentionDays`, `Service.PasswordRehashGraceDays`, `Service.PasswordRehashDeadline`, `Service.APIKeyMaxLifetimeYears` | method | Typed readers of the security and retention settings (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) |
| `Service.MFARequiredFor`, `Service.PasskeyRequiredFor`, `Service.ReadSAMLEnabled`, `Service.ReadAllowedEmailDomains` | method, `(value, error)` | The sign-in decision readers (#741). A missing row reads as the default (off, or no roles), and a stored value that does not parse keeps its old reading. A read that fails is returned as an error, naming the setting, and never taken as off or as no list, so the caller refuses the sign-in (the policy fails closed). They share two unexported readers, `readFlag` and `readList`. The `(value, error)` results replace the older bare readers (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (src: backend/internal/domain/admin/service.go#Service.readFlag) |
| `Service.SAMLEnabled`, `Service.AllowedEmailDomains` | method | Display-only wrappers over the decision readers above, for the providers page, signup status and the warnings. They drop the error, so a decision must not call them (src: backend/internal/domain/admin/service.go#Service.SAMLEnabled) (src: backend/internal/domain/admin/service.go#Service.AllowedEmailDomains) |
| `Service.SiteLogoURL` | method | The stored logo URL only when it is `/api/v1/logo` optionally followed by a query. Anything else, and any control byte, DEL or backslash, reads `""` (src: backend/internal/domain/admin/service.go#Service.SiteLogoURL) |
| `Service.MFAEnabled`, `Service.MFAEnforcedRoles`, `Service.PasskeyRequiredRoles` | method | The bare MFA readers: the switch and the two role lists. A missing or damaged row reads as off or none. `MFARequiredFor` and `PasskeyRequiredFor` are the readers a decision uses (src: backend/internal/domain/admin/service.go#Service.MFAEnforcedRoles) |
| `Service.ClosedReopenPolicy`, `Service.ReopenTargetStatusName`, `Service.ReopenWindowDays` | method | The reopen settings. The policy is `off`, `admin` or `staff_admin` and anything else, or an unreadable row, reads `off`. The target status name defaults to `New`, and the window to 7 days (src: backend/internal/domain/admin/service.go#Service.ClosedReopenPolicy) |
| `Service.AuditMaskRequesterNames`, `ValidMaskRequesterNames` | method, func | Where audit views mask requester names: `admin_log`, `ticket_log` or `everywhere`. Unset, unreadable or unrecognised reads `everywhere`, the most masking (src: backend/internal/domain/admin/service.go#Service.AuditMaskRequesterNames) |
| `Service.AllowedTypes`, `DefaultAllowedTypes`, `Service.InfectedHandling`, `Service.MismatchHandling`, `Service.AttachmentScanAddress` | method, func | The attachment settings: the allowed extensions (default `.pdf .docx .xlsx .txt .log .jpg .jpeg .png .bmp`, `.jpg` and `.jpeg` allowing each other, an empty array meaning none), infected handling and mismatch handling (each defaulting to `refuse`) and the scanner address override (src: backend/internal/domain/admin/service.go#Service.AllowedTypes) |
| `Service.StaffCanViewTicketChangeHistory`, `StaffCanViewFollowAudit`, `StaffCanCreateAPIKeys`, `AvailableQueueRoles`, `AvailableQueueAllowed`, `SLAEnabled`, `SLAAlertsEnabled` | method | Staff-visibility and feature switches. The staff and queue readers default off. `SLAEnabled` and `SLAAlertsEnabled` return the read error, and a missing row is a read error too (not off), because their callers decide whether SLA facts are recorded and the sweep skips a tick on a failed read (src: backend/internal/domain/admin/service.go#Service.SLAEnabled) |

## Rules

1. `Policy` answers for a known key only. An unknown key is not a setting, and `KnownKeys` lists the known keys sorted. (src: backend/internal/domain/admin/settings.go#Policy) (src: backend/internal/domain/admin/settings.go#KnownKeys) (test: backend/internal/domain/admin/settings_policy_test.go#TestKnownKeys_MatchesTable) (test: backend/internal/domain/admin/settings_policy_test.go#TestIsKnownKey)
2. No setting is writable by a machine credential. The writer is a session, a session that proved itself, or the server. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)
3. The settings that decide authentication are step-up keys. This package does not apply the step-up window, and this note does not verify where it is applied or how long it is. (src: backend/internal/domain/admin/settings.go#StepUpKeys) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_AuthKeysAreStepUp)
4. A write-only secret is reported by the dump as `<key>_set`, true or false, and never shown. For a machine credential the flag of a session-only key (rule 13) is omitted as well. (src: backend/internal/domain/admin/settings.go#SecretKeys) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt)
5. A saved value that is not a boolean reads as on for ticket scope, which limits staff to their groups. Any other damaged value on the snapshot path reads as off. (src: backend/internal/domain/admin/service.go#scopeEnforcedFrom) (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ADamagedValueReadsAsEnforced) (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_ADamagedValueReadsAsOff)
6. Ticket scope is off when no row is stored or the row cannot be read (`TicketScopeEnforced` returns false on any store error). The doc comment gives the reason: enabling it during an upgrade would hide tickets from staff mid-conversation. (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) (test: backend/internal/domain/admin/snapshot_test.go#TestTicketScopeEnforced_ValidValuesAndAbsence)
7. Attachment scanning: a valid saved policy wins. Otherwise the policy is `required` when a scanner address is set, and `off` when it is not. An invalid saved value is not a choice. (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicyExplicit) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_DefaultsOnWhetherAScannerIsConfigured) (test: backend/internal/server/handler_attachments_scan_test.go#TestScanPolicy_AnUnrecognisedValueDoesNotDisableScanning)
8. A reputation refresh value that is not recognised reads as biweekly. (src: backend/internal/domain/admin/service.go#Service.ReputationRefresh) (test: backend/internal/domain/admin/reputation_refresh_test.go#TestAdminService_ReputationRefresh_UnrecognisedFallsBackToBiweekly)
9. No reputation provider is on until an administrator turns it on. A provider that authenticates nobody has no key. (test: backend/internal/domain/admin/reputation_providers_test.go#TestReputationEnabled_NothingIsOnByDefault) (test: backend/internal/domain/admin/reputation_providers_test.go#TestReputationKey_CIRCLHasNone)
10. The site short name is at most 30 runes. (src: backend/internal/domain/admin/service.go#ValidSiteShortName) (test: backend/internal/domain/admin/site_short_name_test.go#TestValidSiteShortName)
11. When the site name cannot be read, the readers answer with the defaults and report an error. (test: backend/internal/domain/admin/site_short_name_test.go#TestSiteNames_ReadFailureAnswersWithDefaultsAndAnError)
12. The audit mask on requester names is read through `AuditMaskRequesterNames`. (test: backend/internal/domain/admin/service_test.go#TestAuditMaskRequesterNames)
13. Every `saml_*` and `oidc_*` key has `SessionRead` set, and no other key does. A machine credential is not shown these keys by the settings dump, their `_set` flags included (`handleGetSettings` in `handler_admin_settings.go`, the `hidden` closure). The SSO configuration is read in a session only, as it is written. (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly) (capability: the SSO read route is `AdminSSORead`, see [[pkg-capability]])
14. `IsSecretKey` is true for exactly the keys `SecretKeys` returns. (src: backend/internal/domain/admin/settings.go#IsSecretKey) (test: backend/internal/domain/admin/settings_secret_test.go#TestIsSecretKey) (test: backend/internal/domain/admin/settings_secret_test.go#TestIsSecretKey_MatchesSecretKeys)
15. A secret setting is stored sealed under the instance key by `adminstore`, not by this package. A sealed value that does not open is `ErrSecretUnreadable` and reads as unset, and a secret write with no key is refused with `ErrSecretKeyMissing`. (src: backend/internal/database/adminstore/adminstore.go#Store.WithKey) (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_SwappedSecretsReadAsUnreadable) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_WithoutKeyRefusesSecretWrite) (DB test)
16. A sign-in decision reader answers an error, naming the setting, when its read fails, and never "off" or "no roles". No row is the default, a damaged row reads off or no roles, and with `mfa_enabled` off a failing role list is not read at all. (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredFor) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (test: backend/internal/domain/admin/signin_policy_test.go#TestSignInPolicyReaders_AFailedReadIsAnError)
17. A role whose passkey is required is also a role whose MFA is required: `MFARequiredFor` is true when `mfa_enabled` is on and the role is in the enforced list or the passkey-required list. Neither list is written on behalf of the other. (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (test: backend/internal/domain/admin/passkey_required_test.go#TestMFARequiredFor_PasskeyRequiredImpliesEnforced)
18. The guest position is derived in one place: guest submission on is `guest_submission`, else guest CC on is `copy_recipients_only`, else `off`. Every caller asks for the position and not the switches. (src: backend/internal/domain/admin/service.go#PositionOf) (test: backend/internal/domain/admin/cc_settings_test.go#TestGuestPosition_Table) (spec: DESIGN.md, section "Ticket CC recipients")
19. `ReadGuestSwitches` reads its five keys in one statement when the store can batch, a key with no row or a non-boolean is off, and a failed read is an error. (src: backend/internal/domain/admin/service.go#Service.ReadGuestSwitches) (test: backend/internal/domain/admin/guest_switches_test.go#TestReadGuestSwitches) (test: backend/internal/domain/admin/guest_switches_test.go#TestReadGuestSwitches_ReadsOnceWhenTheStoreCanBatch)
20. The three copy-recipient switches read off when absent or damaged, so an upgrade from 1.2 changes nothing. (src: backend/internal/domain/admin/service.go#Service.TicketCCEnabled) (test: backend/internal/domain/admin/cc_settings_test.go#TestCCSwitches_AbsentAndUnreadableAreOff)
21. Each copy-recipient limit reads its default when absent and its default, not the stored value, when the stored value is outside its range: per ticket 10 (1 to 25), adds per hour 10 (1 to 50), new copies of one address per day 3 (1 to 20), guest adds per day 100 (4 to 1000). The guest minimum of 4 keeps one client's quarter share at 1 or more. (src: backend/internal/domain/admin/settings.go#ValidTicketCCGuestAddsPerDay) (test: backend/internal/domain/admin/cc_settings_test.go#TestCCLimits_DefaultsAndRanges)
22. `/mcp` is on when `mcp_enabled` has no row; only a stored false is off; a failed read or a non-boolean is an error. The connection switch is the opposite: no row is off. (src: backend/internal/domain/admin/service.go#Service.MCPEnabled) (src: backend/internal/domain/admin/service.go#Service.ReadMCPConnectionsEnabled) (test: backend/internal/domain/admin/mcp_enabled_test.go#TestMCPEnabled_AbsentIsOn) (test: backend/internal/domain/admin/mcp_connections_test.go#TestReadMCPConnectionsEnabled)
23. The redirect-host allow-list reads as "no row means no restriction" only for an absent row. A failed read is an error, so the caller fails closed. (src: backend/internal/domain/admin/service.go#Service.MCPConnectionRedirectHosts) (test: backend/internal/domain/admin/mcp_connections_test.go#TestMCPConnectionRedirectHosts)
24. The audit retention window is forever (0) when unset, zero, negative or unreadable, and is clamped to 36,525 days at the top, because a wrapped cutoff would delete the whole log. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (test: backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays)
25. The password rehash deadline reports false, and nothing is refused, when no start is recorded or it cannot be read. This is the one reader that fails open on purpose, because the alternative is locking everyone out over a damaged row. (src: backend/internal/domain/admin/service.go#Service.PasswordRehashDeadline) (test: backend/internal/domain/admin/password_rehash_test.go#TestAdminService_PasswordRehashDeadline)
26. The audit mask on requester names reads `everywhere`, the most masking value, when unset, unreadable or unrecognised. (src: backend/internal/domain/admin/service.go#Service.AuditMaskRequesterNames) (test: backend/internal/domain/admin/service_test.go#TestAuditMaskRequesterNames)
27. The API key lifetime reads 2 years when unset, unreadable or not one of 1 to 5 or -1 (no limit), so a damaged row does not lift the cap. (src: backend/internal/domain/admin/service.go#Service.APIKeyMaxLifetimeYears) (src: backend/internal/domain/admin/settings.go#ValidAPIKeyMaxLifetime)
28. The four settings keys retired inside the 1.3.0 beta (`attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`) are no longer declared, are not in the table, and so are refused by the settings route as unknown keys. Migration 000080 deletes any row a beta database still holds for them. (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:6) (test: backend/internal/server/handler_admin_settings_retired_keys_test.go#TestSettings_RetiredBetaKeysAreRefusedAndNeverShown)
29. The settings table holds 76 keys: 27 step-up, 3 server-kept (`password_rehash_started_at`, `update_check_result`, `site_logo_url`) and 46 session-written. The 5 write-only secrets are `saml_key_pem`, `oidc_client_secret` and the three commercial reputation keys. (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)

## Edge cases

1. A setting name that is not a known key refuses the whole PATCH body with `400 unknown_setting` and writes nothing (#421). The check is in the settings handler, before any validation can write. (src: backend/internal/domain/admin/settings.go#KnownKeys) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (test: backend/internal/server/handler_admin_settings_unknown_test.go#TestUpdateSettings_UnknownKeyRefusesTheWholeBody)
2. An invalid infected-file handling value or mismatch handling value is refused at save time. At read time the reader falls back to refusing. (src: backend/internal/domain/admin/settings.go#ValidInfectedHandling) (src: backend/internal/domain/admin/settings.go#ValidMismatchHandling)
3. A reputation refresh value that does not parse as a duration falls back to biweekly. (test: backend/internal/domain/admin/reputation_refresh_test.go#TestAdminService_ReputationRefresh_UnparseableFallsBackToBiweekly)
4. A `Snapshot` read that fails, on the batch path or the per-key fallback, is an error and not "every setting is off". A key the snapshot was not asked for is read from the store on demand. (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_ABatchFaultIsAnError) (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_AFaultOnTheFallbackPathIsAnError) (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_AKeyNotAskedForIsReadFromTheStore)
5. The zero `Snapshot` answers off for every key. (test: backend/internal/domain/admin/snapshot_test.go#TestSnapshot_ZeroValueAnswersOff)
6. A logo URL that is not `/api/v1/logo` with an optional query reads as no logo, whatever an earlier release stored. (test: backend/internal/domain/admin/site_logo_test.go#TestSite_LogoURLOnlyIfSameSitePath)
7. An empty allowed-types array means this instance takes no attachments, and is not the same as unset. (src: backend/internal/domain/admin/service.go#Service.AllowedTypes)
   > [!question] No test pins this.

## Who calls it

- These files in `backend/internal/server` import the package: `handler_admin_settings.go`, `handler_admin_settings_connections.go`, `handler_admin_sso.go`, `handler_admin_credentials.go`, `handler_admin_audit.go`, `handler_admin_groups_catchall.go`, `handler_logo.go`, `handler_attachments.go`, `handler_tickets.go`, `handler_guest.go`, `handler_guest_position.go`, `handler_ccs.go`, `viewer.go`, `oauth_register.go` and `server.go`. The copy-recipient handlers (`handler_ccs.go`, `handler_guest.go`, `handler_guest_position.go`) read the guest switches through `ReadGuestSwitches` and `ReadGuestSubmission`, and `handler_ccs.go` reads the four limits.
- `backend/internal/database/adminstore/adminstore.go` implements `Store`, and `WithKey` gives it the instance key for the secret settings.
- `backend/internal/database/atreststore/open.go`, `userstore/totp_seal.go` and `authstore/authstore.go` import the package: `userstore/totp_seal.go` and `authstore/authstore.go` for `ErrSecretKeyMissing`, and `atreststore/open.go` for `SecretKeys` and the setting keys.
- `backend/internal/database/setupstore/setupstore.go` imports the package for the first-run settings.
- `backend/cmd/server/auditretention.go`, `backend/cmd/server/unlock.go` and `backend/cmd/server/main.go` read and write settings.
- `backend/internal/updatecheck/updatecheck.go` imports the package for its settings.

## Tests

- `backend/internal/domain/admin/settings_policy_test.go`: the table's shape, the decisions, the known keys and the step-up keys (`TestSettingPolicy_EveryKeyConstantIsARow`, `TestSettingPolicy_TheDecisions`, and others).
- `backend/internal/domain/admin/snapshot_test.go`: the batch reader and its fallbacks.
- `backend/internal/domain/admin/signin_policy_test.go` (`TestSignInPolicyReaders_AFailedReadIsAnError`): the fail-closed decision readers (#741).
- `backend/internal/domain/admin/cc_settings_test.go` and `guest_switches_test.go`: the guest position, the copy-recipient switches and limits, and the one-statement read of the five guest switches.
- `backend/internal/domain/admin/reputation_providers_test.go` and `reputation_refresh_test.go`: providers, keys and refresh intervals.
- `backend/internal/domain/admin/site_short_name_test.go`, `service_test.go`, `attachment_max_test.go`, `passkey_required_test.go`, `password_rehash_test.go`, `mcp_connections_test.go`, `available_queue_test.go`, `sla_settings_test.go` and `staff_email_override_test.go`: the typed readers.
- `backend/internal/domain/admin/settings_secret_test.go`: `TestIsSecretKey` and `TestIsSecretKey_MatchesSecretKeys`.
- `backend/internal/domain/admin/settings_policy_test.go`: `TestSettingPolicy_SSOKeysAreSessionReadOnly` (the `SessionRead` flag).
- `backend/internal/domain/admin/mcp_enabled_test.go`, `site_logo_test.go` and `sla_alerts_test.go`: the MCP switch (absent reads as on, `TestMCPEnabled_AbsentIsOn`), the site logo URL (`TestSite_LogoURLOnlyIfSameSitePath`) and the SLA alert switch (`TestSLAAlertsEnabled`).

## Chapters it serves

- [[settings]]: the settings page and its rules.
- [[settings-keys]] (data note): every key, with its writer and dump.
- [[env-vars]] for the environment variables that seed some settings.
- [[attachment-scanning]], [[sla-tracking]], [[passkey-required-roles]], [[saml]], [[oidc]] and [[update-check]] for the features whose settings this package reads.
- [[adr-0014-fail-closed-defaults]] and [[adr-0019-settings-one-table]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] Rule 7 (attachment scan policy) is pinned by server-package tests, not by a test in this package. The default depends on the scanner address, which comes from configuration. Add a unit test in this package before a rebuild relies on the derivation.

> [!question] Rule 6: the doc comment says the off default is deliberate, because the scoped visibility in DESIGN.md was never implemented in a release. DESIGN.md states the same default (section "Groups & Scope": "Visibility: `ticket_scope_enforced`, off by default"), so code and specification agree.
