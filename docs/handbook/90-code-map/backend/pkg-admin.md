---
title: Package admin
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/domain/admin/**
  - backend/internal/database/adminstore/**
design_sections:
  - Admin-Wide Audit View
migrations: []
openapi_tags:
  - "Admin: Settings"
aliases: [admin package, settings package]
---
# Package admin

`backend/internal/domain/admin`

## Responsibility

The package is the reader and writer of the instance's settings: the key-and-value table an administrator edits. It owns the table of every setting key and three decisions for each: which kind of session may write it (a signed-in session, a session that has just proved its identity, or nobody), what the settings dump shows of it, and whether a machine credential may read it at all (`SessionRead`, true for the SAML and OIDC keys). It also gives typed readers that fail closed or open as each setting requires, and the validators that refuse a bad value at save time. It does not run the sign-in flows or the reputation checks; it supplies the settings they read.

## Imports

- Allowed: the standard library, `github.com/google/uuid`, four domain packages (`audit`, `auth`, `notification` and `ticket`), and `github.com/publiciallc/go-help-desk/backend/internal/antivirus`, which is an infrastructure package. The package does not import `internal/atrest`: the sealing of secret settings is in `adminstore`, and this package only names the keys and the errors. The antivirus import is a departure from the layering rule (see [[layering-and-dependencies]], rule 14).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`. The store is `Store` here, implemented by `backend/internal/database/adminstore`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Store` | interface | Reads and writes raw setting values (src: backend/internal/domain/admin/settings.go#Store) |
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
| `Snapshot`, `Service.Snapshot` | type, method | Reads several keys in one batch, and answers the typed questions from that batch (src: backend/internal/domain/admin/service.go#Service.Snapshot) |
| `Service.SetSAMLSPPair` | method | Writes the SAML service-provider pair with its audit entry (src: backend/internal/domain/admin/service.go#Service.SetSAMLSPPair) |
| `Service.AttachmentScanPolicy` | method | The scan policy: a valid saved value, else `required` when a scanner address is set, else `off` (src: backend/internal/domain/admin/service.go#Service.AttachmentScanPolicy) |
| `Service.TicketScopeEnforced` | method | Whether staff see only their groups' tickets. It defaults to off (src: backend/internal/domain/admin/service.go#Service.TicketScopeEnforced) |
| `Service.ReputationRefresh`, `Service.ReputationRefreshInterval` | method | The reputation re-check interval, as a name and as a duration (src: backend/internal/domain/admin/service.go#Service.ReputationRefresh) |
| `Service.ReputationEnabled`, `Service.ReputationKey`, `Service.EnabledReputationProviders`, `ReputationProviders`, `ReputationSettingKeys` | method, func | The reputation providers: whether each is on, its key, and the list of providers this build covers (src: backend/internal/domain/admin/service.go#Service.ReputationEnabled) |
| `Service.SiteName`, `Service.SiteNames`, `ValidSiteShortName`, `DefaultSiteName`, `SiteShortNameMaxRunes` | method, func, const | The site's name and short name. The default name is "Go Help Desk", and the short name is at most 30 runes (src: backend/internal/domain/admin/service.go#DefaultSiteName) |
| `Service.GetSAMLConfig`, `Service.SetSAMLConfig`, `Service.SAMLConfigured`, `Service.GetOIDCConfig`, `Service.SetOIDCConfig`, `Service.OIDCConfigured` | method | The single-sign-on settings (src: backend/internal/domain/admin/service.go#Service.GetOIDCConfig) |
| `Service.StaffEmailOverrides`, `Service.StaffEmailSLAOverride` | method | The administrator's on-or-off choice for each staff mail switch (src: backend/internal/domain/admin/service.go#Service.StaffEmailOverrides) |
| `Service.AutoAssignGroupID`, `Service.AutoAssignUserIDs` | method | The auto-assignment target settings (src: backend/internal/domain/admin/service.go#Service.AutoAssignGroupID) |
| `Service.AuditRetentionDays`, `Service.PasswordRehashGraceDays`, `Service.PasswordRehashDeadline`, `Service.APIKeyMaxLifetimeYears` | method | Typed readers of the security and retention settings. `ReadAttachmentScanPolicy` is the upload decision; `AttachmentScanPolicy` is its display wrapper. `APIKeyMaxLifetimeYears` and `AttachmentScanAddress` are display wrappers over `ReadAPIKeyMaxLifetimeYears` and `ReadAttachmentScanAddress`, the decision readers (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) |
| `Service.MFARequiredFor`, `Service.PasskeyRequiredFor`, `Service.ReadSAMLEnabled`, `Service.ReadAllowedEmailDomains`, `Service.ReadAPIKeyMaxLifetimeYears`, `Service.ReadAttachmentScanAddress`, `Service.ReadAttachmentScanPolicy` | method, `(value, error)` | The decision readers. A missing row reads as the default (off, no roles, or for the attachment settings the derived default), and a stored value that does not parse keeps its old reading. A read that fails is returned as an error and never taken as off or as no list, so the caller refuses the sign-in or the upload (the policy fails closed). The display wrapper of the attachment policy keeps the derived default on a fault. The `(value, error)` results replace the older bare readers. |
| `Service.SAMLEnabled`, `Service.AllowedEmailDomains` | method | Display-only wrappers over the decision readers above, for the providers page, signup status and the warnings. They drop the error, so a decision must not call them; a static server test (TestQuietSettingReaders_DecideNothing) holds every caller to that. |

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

## Edge cases

1. A setting name that is not a known key is, according to the doc comment on `KnownKeys`, refused rather than stored (#421). This note does not verify where the refusal happens. (src: backend/internal/domain/admin/settings.go#KnownKeys)
2. An invalid infected-file handling value or mismatch handling value is refused at save time. At read time the reader falls back to refusing. (src: backend/internal/domain/admin/settings.go#ValidInfectedHandling) (src: backend/internal/domain/admin/settings.go#ValidMismatchHandling)
3. A reputation refresh value that does not parse as a duration falls back to biweekly. (test: backend/internal/domain/admin/reputation_refresh_test.go#TestAdminService_ReputationRefresh_UnparseableFallsBackToBiweekly)

## Who calls it

- These server files import the package: `handler_admin_settings.go`, `handler_admin_settings_connections.go`, `handler_admin_sso.go`, `handler_admin_credentials.go`, `handler_admin_audit.go`, `handler_logo.go`, `handler_attachments.go`, `handler_tickets.go`, `viewer.go`, `oauth_register.go` and `server.go`.
- `backend/internal/database/adminstore/adminstore.go` implements `Store`, and `WithKey` gives it the instance key for the secret settings.
- `backend/internal/database/atreststore/open.go`, `userstore/totp_seal.go` and `authstore/authstore.go` import the package: `userstore/totp_seal.go` and `authstore/authstore.go` for `ErrSecretKeyMissing`, and `atreststore/open.go` for `SecretKeys` and the setting keys.
- `backend/internal/database/setupstore/setupstore.go` imports the package for the first-run settings.
- `backend/cmd/server/auditretention.go`, `backend/cmd/server/unlock.go` and `backend/cmd/server/main.go` read and write settings.
- `backend/internal/updatecheck/updatecheck.go` imports the package for its settings.

## Tests

- `backend/internal/domain/admin/settings_policy_test.go`: the table's shape, the decisions, the known keys and the step-up keys (`TestSettingPolicy_EveryKeyConstantIsARow`, `TestSettingPolicy_TheDecisions`, and others).
- `backend/internal/domain/admin/snapshot_test.go`: the batch reader and its fallbacks.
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
