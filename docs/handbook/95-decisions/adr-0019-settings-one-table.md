---
title: "ADR-0019: Every setting key is one row that says who may write it and what the dump shows"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/admin/settings.go
  - backend/internal/server/handler_admin_settings.go
design_sections:
  - "Settings: one table (C-04, DE-9, C-20)"
migrations: []
openapi_tags: []
aliases: [ADR-0019, settings one table]
---
# ADR-0019: Every setting key is one row that says who may write it and what the dump shows

- **Decision status:** Proposed
- **Date:** 2026-11-28 (the table first appears in source in commit 0eae6ddd, "feat(settings): one settings table; no setting is machine-writable; step-up keys; allow-list dump; security warnings (C-04, DE-9, C-20)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. The specification cites review items C-04, DE-9 and C-20 for the decision. It does not name a decider.

## Context

Before 1.3.0, only the keys that decided who could sign in were refused to a machine credential. Other keys could still change the sign-in page's name, the ticket numbering, who may reopen a ticket and what mail staff must receive. The 1.3.0 review ruled that none of these was ordinary configuration. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")

## Decision

`settingPolicy` (a package variable built once, which nothing writes to; `Policy` returns a copy of a row) holds one row for each setting key. A row holds two decisions. (A third field, `SessionRead`, came later; see Since then.) (src: backend/internal/domain/admin/settings.go#SettingPolicy)

- **Writer.** Who may change the key through `PATCH /admin/settings`. There are four values: `session` (a signed-in session), `step-up` (a session that proved itself in the last 15 minutes), `server` (nobody; the server writes it) and `route` (the outgoing-mail keys, #872: only their own route, which does not exist yet). (src: backend/internal/domain/admin/settings.go#Writer)
- **Dump.** What `GET /admin/settings` shows. There are three values: `shown` (the value), `flag` (a write-only secret, reported only as `<key>_set`) and `hidden`. (src: backend/internal/domain/admin/settings.go#Dump)

The table holds 89 keys (85 at the pinned commit; `saml_sign_requests`, `trusted_networks` and `saml_auth_time_attribute`, step-up, and `saml_signed_required`, route-written, came after), counted by reading `settingPolicy` and grouping the rows by writer and dump: 32 are step-up (30 plain, 2 secret), 3 are server-written, 46 are session (43 plain, 3 secret), and 8 are route-written (7 hidden, 1 secret). The 14 SSO step-up rows (eight SAML, six OIDC) are step-up rows that also carry `SessionRead`, and 2 of the 14 are secret. The three session secrets are the VirusTotal, MetaDefender and PolySwarm reputation keys. (src: backend/internal/domain/admin/settings.go#settingPolicy) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)") The 32 step-up keys are not listed here; they are the rows whose writer is `step-up`. No key is writable by a machine credential. The code comment says the review found nine keys that decided who may reopen, what mail staff receive, what the sign-in page says and how tickets are numbered, and that none of them was ordinary configuration. The specification says "the eleven keys a key could change until now" and lists eleven. The code comment and the specification disagree on the count.

> [!question] The code comment in `settingPolicy` says nine keys, and the specification's "Settings: one table (C-04, DE-9, C-20)" section says eleven. This note quotes the code comment and does not decide which count is right. The owner should confirm. (src: backend/internal/domain/admin/settings.go#settingPolicy) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")

How a `PATCH` is handled:

1. The route class is `session`, so a machine credential is refused by the route. (src: backend/internal/server/route_policy_test.go#routePolicy)
2. The handler refuses a machine credential with `403 session_required` before it reads the body, as its own check. Through the router only an administrator's API key that holds the legacy `settings:write` scope reaches it (no key minted today does; an administrator's key without it gets `403 insufficient_scope`); a staff member's key and an OAuth client are refused `403 forbidden` earlier, by the role check. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
3. The body is decoded into a map, so the decoder's `unknown_field` answer never applies. A key the server keeps, or a key ending in `_set`, is refused with `400 readonly_setting`, naming the key. This check runs before the unknown-key check, so a body holding one such key and one unknown key is answered `readonly_setting`. (src: backend/internal/domain/admin/settings.go#IsServerKeptKey) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
4. Any key that is not a row is refused by name with `400 unknown_setting`. The whole body is refused, nothing is written. (src: backend/internal/domain/admin/settings.go#IsKnownKey)
5. If the body names a step-up key, the request needs a recent proof of identity. Otherwise it is refused. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
6. After the per-key checks and before the first write, a NUL byte, text that is not UTF-8 or a lone surrogate anywhere in the body (a list element or an object key included) is refused with `400 bad_request` naming the setting, so a refused body writes nothing, not even the keys beside the bad one. The settings column is `jsonb`, which cannot hold any of them. (src: backend/internal/server/handler_admin_settings.go#refuseUnstorableSettings)

`GET /admin/settings/policy` returns the step-up keys and the server-kept keys from the same table, so a page can show which keys need a fresh proof. (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettingsPolicy) The dump is an allow-list: a stored row with no table entry is left out of it, not echoed. (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")

`audit_retention_days` is step-up because it is "the one setting that destroys evidence". (src: backend/internal/domain/admin/settings.go#settingPolicy)

**Since then.** Later changes touch the table.

- **Session-only reads (#730).** `SettingPolicy` has a `SessionRead` field. The twelve SSO rows (the SAML and OIDC keys, six each, two of them secret) carry it. The test requires `SessionRead` on every `saml_*` and `oidc_*` key and on no other key. The dump does not show them to a machine credential, and it leaves out their `<key>_set` flags too. The dedicated routes `GET /admin/saml` and `GET /admin/oidc` refuse an administrator's API key that holds `settings:read` with `403 session_required` (an administrator's key without it gets `403 insufficient_scope`), as their writes always did; a staff member's key and an OAuth client get `403 forbidden` from the administrator role check, which runs first. A session still sees the rows. The rule is that the SSO configuration is a map of the sign-in, so a key may not read it, and the handler is not the only layer that says so. (src: backend/internal/domain/admin/settings.go#SettingPolicy) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (test: backend/internal/server/route_policy_test.go#TestRoutePolicy_EveryMachineRouteIsListed)
- **Secrets sealed at rest (#729).** A row whose `Dump` is `flag` is stored sealed under `SESSION_SECRET`. `IsSecretKey` reports that, and the store seals and opens the value. The dump still shows only the presence flag. The write-only rule did not change. (src: backend/internal/domain/admin/settings.go#IsSecretKey) (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (see [[adr-0031-secrets-sealed-under-session-secret]])

- **Copy-recipient keys (#737) and retired keys (#738).** Seven copy-recipient keys joined as session rows: `guest_cc_enabled`, `ticket_cc_enabled`, `ticket_cc_max_per_ticket`, `ticket_cc_adds_per_hour`, `ticket_cc_new_per_address_per_day`, `ticket_cc_guest_adds_per_day` and `ticket_cc_attachments_enabled`. That made 80 rows. Four beta-only keys (`attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider`, `attachment_reputation_api_key`) were retired in the same release, so their rows left the table and migration 000080 deletes any stored row for them. That left 76; the two MFA-profile keys of the next bullet make the 78 above. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:6)

- **The MFA-profile keys (#538).** `saml_mfa_profile` and `oidc_mfa_profile` joined as step-up rows with `SessionRead`, because they decide which of an identity provider's claims count as a proved factor and so who may add or replace a factor. Their values are fixed lists: `none`, `standard`, `entra`, `entra-pki-only` for SAML and `none`, `standard`, `factors` for OIDC. The `PATCH` refuses any other value, and null or a wrong type, by name with `400 invalid_saml_mfa_profile` or `400 invalid_oidc_mfa_profile`. The reader falls back to `none`, the profile that recognises least, for an unset or damaged row, so a damaged row cannot widen who is counted. (src: backend/internal/domain/admin/settings.go#KeySAMLMFAProfile) (src: backend/internal/domain/admin/settings.go#KeyOIDCMFAProfile) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/domain/admin/service.go#Service.SAMLMFAProfile) (src: backend/internal/domain/admin/service.go#Service.OIDCMFAProfile) (test: backend/internal/domain/admin/saml_mfa_profile_test.go#TestAdminService_SAMLMFAProfile_UnrecognisedFallsBackToNone) (test: backend/internal/server/handler_saml_mfa_profile_test.go#TestSettings_SAMLMFAProfile)
- **Checks the `PATCH` gained.** `reopen_target_status_name` set to `Resolved` or `Closed` is refused with `400 invalid_reopen_target` (S-6); any other name that is unknown or inactive is accepted and falls back to New when read. A save of `allowed_email_domains`, or of any SSO key, runs the SSO settings guard before the save: an OIDC issuer must be `https` (a stored `http` issuer from 1.2 keeps loading and shows as a security warning), an OIDC configuration the body leaves enabled must load (discovery runs on the merged candidate and a failure refuses the whole body), a SAML metadata URL the body sets must load, and a domain list or provider change that would leave no active administrator able to sign in is refused with `user.ErrWouldOrphanInstance` (a `400`); a list that excludes only some administrators is saved and answers `200` with a `warning` naming them. A refusal takes the whole body, so nothing is written. Turning on "Require SAML for staff and users" while OIDC is loaded answers `200` with a `warning` that OIDC sign-in is limited to administrators too. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_settings.go#requireSAMLStopsOIDCWarning) (test: backend/internal/server/handler_reopen_target_terminal_test.go#TestUpdateSettings_ReopenTargetRefusesTerminalStatuses)
- **Decisions read the erroring form (#755).** A reader that gates a decision no longer turns a failed settings read into "off" or a default. `ReadAPIKeyMaxLifetimeYears`, `ReadAttachmentScanPolicy` and `ReadAttachmentScanAddress` return the error, and the caller refuses (a key is not created, an upload is not stored unscanned). The display readers (`APIKeyMaxLifetimeYears`, `AttachmentScanPolicy`, `AttachmentScanAddress`) keep the old fallback for the page that shows them. (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanPolicy) (src: backend/internal/domain/admin/service.go#Service.ReadAttachmentScanAddress) (test: backend/internal/domain/admin/decision_readers_test.go#TestReadAPIKeyMaxLifetimeYears)

## Consequences

- A new setting needs one line in the table, with both a writer and a dump. A `Key` constant without a row fails a test.
- A setting that ships with a feature gets its row in the change that adds the feature. The copy-recipient keys are the example: they are session rows, and DESIGN no longer lists them as planned. (src: backend/internal/domain/admin/settings.go#settingPolicy) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
- A setting that a machine credential needs to change is not possible under this decision. A machine credential can read the settings it has the scope for, through `GET /admin/settings`, except the SSO rows described under Since then. (src: backend/internal/server/route_policy_test.go#routePolicy)
- A `PATCH` that touches a step-up key asks for a fresh proof, even from a signed-in session.

## Alternatives rejected

- **Refusing only the keys that decide sign-in, as before 1.3.0.** The review found the other keys were not ordinary configuration. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
- **A second "auth-critical keys" list beside the table.** The table holds both decisions, so a second list is a second place to get them wrong. (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
- **A machine writer for some keys.** The code comment says a fourth writer would be added the day one key needs it. No machine writer exists now. (src: backend/internal/domain/admin/settings.go#settingPolicy)

## Code that enforces it

- The rows and the two decisions each one holds: (src: backend/internal/domain/admin/settings.go#settingPolicy), (src: backend/internal/domain/admin/settings.go#SettingPolicy).
- The unknown-key and server-kept-key checks: (src: backend/internal/domain/admin/settings.go#IsKnownKey), (src: backend/internal/domain/admin/settings.go#IsServerKeptKey).
- The `PATCH` handler, which refuses machines and asks for a fresh proof for step-up keys: (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings).
- The route class that refuses machine credentials: (src: backend/internal/server/route_policy_test.go#routePolicy).

## Tests that pin it

- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow`: every `Key` constant has a row.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt`: a key whose name looks like a secret is a write-only flag, or is on the short exempt list.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_AuthKeysAreStepUp`: the keys that decide sign-in need a fresh proof to change.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions`: the three lists of decisions are pinned by name, so a key that moves between them shows in a test.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly`: every `saml_*` and `oidc_*` row (twelve at this commit) carries `SessionRead`, and no other row does.

## Do not "fix"

Do not add a machine writer for a setting to make an integration easier. Do not move a step-up key to `session` to make a test pass. Do not show a secret key in the dump, and do not echo a key that has no row. Do not write a second list of keys that need a fresh proof.

## What would reverse it

A decision to let a machine credential write some settings would reverse it. That adds a fourth writer, as the code comment anticipates, and needs a new ADR that supersedes this one.

## Sources

- (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
- (src: backend/internal/domain/admin/settings.go#settingPolicy)
- (src: backend/internal/domain/admin/settings.go#SettingPolicy)
- (src: backend/internal/domain/admin/settings.go#IsKnownKey)
- (src: backend/internal/domain/admin/settings.go#IsServerKeptKey)
- (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettingsPolicy)
- (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)
- (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_EveryKeyConstantIsARow)
- (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions)
