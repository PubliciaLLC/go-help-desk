---
title: Identity provider lockout guard
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/server/handler_admin_sso.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/server.go
  - backend/internal/domain/user/sso_guard.go
  - backend/internal/domain/user/service.go
  - backend/queries/users.sql
design_sections:
  - Identity provider lockout guard (#300)
  - User Management (Admin)
migrations: ["000002", "000016", "000078"]
openapi_tags: ["Admin: Single sign-on", "Admin: Settings"]
aliases: [lockout guard, #300, SSO guard, last administrator guard]
---
# Identity provider lockout guard

A federated account (SAML or OIDC) can have no local password. Its only way in is its identity provider. Turning that provider off, or clearing its settings, removes the way in and leaves the account, its role and the administrator count unchanged. The existing last-administrator guard does not see that, because it counts administrator rows, not ways to sign in. The lockout guard closes that gap for SSO settings. This note also covers the last-administrator guard, since the two are the same kind of check and the decision about which credentials it covers is recorded in the project's CLAUDE.md.

**Spec:** `DESIGN.md`, section "Identity provider lockout guard (#300)". The last-administrator rule is a bullet in "User Management (Admin)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the stranding rule and its two outcomes (refuse, or warn); where the guard runs (the two dedicated SSO writes and the generic settings write); the reachability each route computes; the enabled-but-incomplete refusal; the last-administrator guard and its three guarded statements; the decision about credentials recorded in CLAUDE.md.

Out: the SSO protocols ([[saml]], [[oidc]]); the statements that change a user ([[users-and-user-management]]); the passkey self-lockout check for `passkey_required_roles`, which is in the same file as the settings guard and is covered briefly here; fresh proof ([[fresh-proof-reauth]]).

## Concepts

- **Stranded administrator**: an active administrator who would have no way to sign in once the SSO reachability changes. See [[glossary#SSO]].
- **Reachability**: whether SAML or OIDC will answer after the change. It is decided by building the provider or middleware against the candidate settings, not by checking that the fields are filled, on the dedicated routes.
- **Refusal**: a `400` with `bad_request` (the error wraps the validation sentinel). The save is not applied.
- **Warning**: a `200` response carrying a `warning` string. The save is applied.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | reads every active administrator: `role`, `disabled`, `deleted_at`, `password_hash`, `saml_subject`, `oidc_subject`; the last-administrator statements lock these rows | `[[data-identity-and-sessions#users]]` |
| `settings` | reads and writes `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url` | `[[data-instance-and-misc]]` |

## Rules

1. An account is stranded when it has no password and no subject for a provider that is reachable. A password is always a way in. A SAML subject counts only while SAML is reachable, and an OIDC subject only while OIDC is reachable. A SAML-only account is stranded when SAML is unreachable, whatever OIDC does. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
2. Multi-factor (TOTP or passkey) is deliberately not consulted: a second factor is not a way in on its own. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
3. An administrator with no password and no federated subject is stranded whatever the SSO change. This follows from rule 1, and no test covers that case. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) > [!question] No test pins this.
4. The guard lists the active administrators (not disabled, not deleted) and computes the stranded ones. (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (src: backend/internal/domain/user/service.go#Service.ListActiveAdmins)
5. If at least one active administrator exists and every active administrator is stranded, the save is refused with `ErrWouldOrphanInstance`, which wraps the validation sentinel and answers `400 bad_request`. (src: backend/internal/domain/user/sso_guard.go#ErrWouldOrphanInstance) (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesWhenItWouldOrphanTheInstance)
6. If some administrators are stranded and at least one other can sign in, the save is applied and the warning names the stranded administrators' addresses. The warning reads: "This removes the only way to sign in for: " followed by the addresses joined with ", ", then ". Their accounts are untouched, but they will not be able to authenticate until this is reversed or their access is restored another way." (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
7. When no administrator is stranded, the guard says nothing. (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_NoWarningWhenNobodyIsStranded)
8. `PUT /api/v1/admin/oidc` first refuses a NUL in `issuer_url`, `client_id` or `client_secret` as `400 bad_request` ("must not contain a NUL character"), before the lock and any read. It then takes the OIDC reload lock, reads the stored config, and refuses `enabled: true` with a blank issuer, client ID or secret as `400 bad_request`. Only then does it build the candidate provider (discovery). The guard runs with the candidate's reachability and the live SAML reachability. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso_guard.go#errIncompleteOIDCConfig) (src: backend/internal/database/convert.go#StorableText) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesEnabledButIncompleteConfig)
9. `PUT /api/v1/admin/saml` runs the guard after building the candidate middleware, with the candidate's reachability and the live OIDC reachability. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsEvenWhenOldMiddlewareIsStillLive)
10. A candidate that fails to build is not reachable, whatever the live provider says. A build failure does not commit the candidate, and the live provider stays. (src: backend/internal/server/server.go#Server.buildOIDCProvider) (src: backend/internal/server/server.go#Server.buildSAMLMiddleware) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive)
11. A candidate whose fields are filled but whose provider does not build is refused by a `PUT` that would strand every administrator. The guard does not rely on the fields being non-empty. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive)
12. The generic `PATCH /api/v1/admin/settings` runs its own check (`ssoSettingsWarning`) before any write. A `PATCH` that names only `oidc_redirect_url` is not checked: the key is not in this list, although the provider is reloaded after the write (`reloadSSOAfterSettings`). It merges the keys the body names over the stored values, refuses a value of the wrong type or `null` for each SSO key it reads (the four SAML keys and the four OIDC keys without `oidc_redirect_url`), then runs the same stranding rule with the field-completeness reachability: SAML reachable means a metadata URL or XML, a certificate and a key are all non-empty, and OIDC reachable means `oidc_enabled` and its issuer, client ID and secret. It does not build a provider. A `saml_metadata_url` that is set and is not `https` is refused here as `400 bad_request` ("saml_metadata_url must be an https URL"), and a metadata URL or XML set on both sides is refused as `400 bad_request`. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesMalformedOIDCEnabledType) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesNullOIDCEnabled) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesNullSAMLField)
13. The generic PATCH refuses any NUL, invalid UTF-8 or lone surrogate in a value before the SSO check and before the first write (`refuseUnstorableSettings`, answered `400 bad_request`). The settings check then runs after the step-up check and before the write loop. The SSO reload runs after the write. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#refuseUnstorableSettings) (src: backend/internal/server/handler_admin_sso.go#Server.reloadSSOAfterSettings)
14. `saml_enabled` is not one of the keys this guard watches. The guard treats SAML reachability as depending only on the three SAML fields. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_sso_guard.go#samlFieldsLookConfigured) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
15. An enabled OIDC configuration with a blank issuer, client ID or secret is refused as `400 bad_request` on every route that can set OIDC keys, because at the next start it would load no OIDC. (src: backend/internal/server/handler_admin_sso_guard.go#errIncompleteOIDCConfig) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesEnabledButIncompleteOIDCConfig)
16. SAML metadata with both a URL and XML is refused before the guard runs: `400 saml_metadata_conflict` on `PUT /admin/saml`, and `400 bad_request` on the settings PATCH. A metadata URL that is not `https` is refused before the guard on `PUT /admin/saml` as `400 invalid_url`. A URL already stored is not judged again by the guard's metadata check. The `https` rule is described in [[saml]]. (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_saml_metadata_xml_test.go#TestSaveSAMLConfig_MetadataXML) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS)
17. The generic PATCH that blanks a SAML field warns without refusing when only some administrators are stranded. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_SAMLFieldBlankWarnsWithoutRefusing)
18. Last-administrator guard: disabling, deleting or demoting the last active administrator is refused. The count and the write are one statement that locks every active administrator row first, so two requests cannot both pass. The count is of the other active administrators, whatever the target's role, so with no other active administrator any disable or delete is refused, including on an instance with no active administrator at all. A role change to a role other than `admin` is refused on the same count (`SetUserRoleUnlessLastAdmin`). (src: backend/queries/users.sql:308) (src: backend/queries/users.sql:412) (src: backend/queries/users.sql:449) (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
19. The refusal is `ErrLastAdmin`, which wraps the validation sentinel and answers `400 bad_request`. A target that is not found, or a service user, gets its own answer instead: `ErrNotFound` or `ErrServiceAccount`. (src: backend/internal/domain/user/service.go#ErrLastAdmin) (src: backend/internal/domain/user/service.go#Service.refusalFor) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_LastAdminRefusalRevokesNothing)
20. The admin PATCH checks the last-administrator condition before any write: when the target is an active administrator and the change disables or demotes it and only one active administrator exists, it answers `ErrLastAdmin`. The check does not run for a deleted or already-disabled target; those go to the statement. The `DELETE` route has the same effect through the statement. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved)
21. The last-administrator guard counts administrators, not ways to sign in. It is correct only while a password is always a way in. CLAUDE.md records this as an architecture decision: when passwordless sign-in is introduced, the guard must gain a case for it. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (src: backend/queries/users.sql:308)
22. The administrator's own second factor cannot be reset from an admin route. A PATCH with `reset_mfa: true` for the caller's own account is refused `409 own_account`. The admin passkey removal refuses the caller's own account the same way. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_OwnKeyIsRefusedAndPointsToTheAccountPage)
23. A save that newly lists the saver's own role in `passkey_required_roles` is refused as `400 bad_request` unless the saver holds a passkey. The check is skipped when the list already names the role or does not name it. (src: backend/internal/server/handler_admin_settings.go#Server.refusePasskeySelfLockout) (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout)
24. The stored SSO secrets are sealed at rest (`oidc_client_secret` and `saml_key_pem`). A stored secret that cannot be opened reads as unset: `GetOIDCConfig` then returns an empty client secret. A save that leaves the client secret blank keeps the stored value, so with an unreadable stored secret an `enabled: true` OIDC save has a blank secret and is refused as incomplete (rule 8, rule 15), and the guard counts OIDC as not configured. No test pins the `PUT` path for an unreadable secret; the read is pinned by TestOIDC_UnreadableSecretIsNotConfigured. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/domain/admin/service.go#Service.GetOIDCConfig) (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured)

## Edge cases

1. A save that would leave every active administrator with no way in is refused with `400`, and the stored settings are unchanged. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance)
2. A save that strands some administrators is applied and warns. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
3. A SAML save with only a second administrator stranded warns and is saved. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
4. An OIDC save that is refused by the guard does not persist the candidate. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance)
5. A SAML-only administrator is stranded when SAML is unreachable, whether or not OIDC is reachable: an OIDC provider is not a way in for an account with no OIDC subject. The test row "SAML-only admin stranded by disabling OIDC, since SAML was never their channel" sets both providers unreachable. The row "SAML-only admin fine while SAML stays reachable" has SAML reachable and nobody stranded. (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins) (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
6. An administrator with a password and any SSO state is never stranded. The rows "local admin unaffected by either provider" and "one of two admins stranded" (the first admin has a password and is not stranded) cover this. (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins) (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
7. An administrator with both subjects is stranded only when both providers are unreachable: the row "admin with both subjects needs only one provider reachable" keeps the administrator, and the row "admin with both subjects stranded only when both providers go dark" strands them. (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins) (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
8. A last-administrator demotion or disable in parallel, from two requests, leaves one administrator. (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
9. A refused last-administrator change deletes no keys and ends no connections. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_LastAdminRefusalRevokesNothing) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_LastAdminRefusalDeletesNothing)
10. An SSO settings write is refused for an incomplete enabled OIDC configuration even when the old provider still runs. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesEnabledButIncompleteConfig)
11. A `PATCH` that sets `oidc_enabled` to a JSON string is refused before anything is written. The stored SAML and OIDC configuration is read before the body's `oidc_enabled` is decoded, so the read happens; the write does not. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesMalformedOIDCEnabledType)
12. Setting `passkey_required_roles` to include the saver's own role without a passkey is refused. (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout)

## Flows

```mermaid
flowchart TD
    A[SSO write arrives] --> B{route}
    B -->|PUT admin/oidc| C[reload lock, read stored, check incomplete]
    C -->|enabled and incomplete| R1[400 bad_request]
    C --> D[build candidate OIDC provider]
    B -->|PUT admin/saml| E[reload lock, merge, check pair, check metadata]
    E --> F[build candidate SAML middleware]
    B -->|PATCH admin/settings| G[step-up, merge keys, check types]
    G --> H[field-completeness reachability]
    D --> I[refuseIfOrphaning with candidate and live reachability]
    F --> I
    H --> J[StrandedAdmins over active admins]
    I --> J
    J -->|every admin stranded| R2[400 bad_request ErrWouldOrphanInstance]
    J -->|some stranded| W[warning naming them, write applied]
    J -->|none| OK[write applied]
```

Caption: where the lockout guard runs in each SSO write, and what it can answer. Drawn from `Server.handleSaveOIDCConfig`, `Server.handleSaveSAMLConfig`, `Server.ssoSettingsWarning` and `Server.refuseIfOrphaning` (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning).

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| PUT | `/api/v1/admin/oidc` | saveOIDCConfig | an administrator's session behind a fresh proof (`AdminSSOWrite`) |
| PUT | `/api/v1/admin/saml` | saveSAMLConfig | an administrator's session behind a fresh proof (`AdminSSOWrite`) |
| PATCH | `/api/v1/admin/settings` | (see the settings note) | an administrator's session; step-up when an SSO key is named (`AdminSettingsWrite`) |

The guard has no route of its own. Capability rows: `AdminSSOWrite` and `AdminSettingsWrite` in `backend/internal/domain/capability/table.go`; the mapping is `RouteCaps` in `backend/internal/domain/capability/routes.go#RouteCaps`.

Refusal: `400` with `bad_request` and the refusal text in the error. Warning: `200` with a `warning` string that names the stranded administrators. On the two dedicated PUTs a build-failure warning is joined to a stranding warning: on the OIDC PUT with a space, on the SAML PUT with the shared join, which also carries the Require-SAML-not-loaded warning.

### MCP tools

None.

### UI

- `frontend/src/pages/admin/settings/sections/SAMLSettingsSection.tsx` and `frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx`: show the warnings the responses carry.
- `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx`: the page that hosts both sections.

## Configuration

Settings keys (see [[settings-keys]]) that the guard reads: `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id` and `oidc_client_secret`. `oidc_redirect_url` is in the Data table because `PUT /admin/oidc` stores it, but no stranding decision uses it, and the generic PATCH does not check it (rule 12). `saml_enabled` is read by the login route, not by the guard (rule 14). (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/domain/admin/settings.go#KeyOIDCRedirectURL)

Environment variables: none read by this guard.

## Events and audit

The guard writes no audit entry. The writes it allows are audited through their own paths (the SP pair, see [[saml]]). A refused write writes nothing.

## Security notes

- **Race.** The last-administrator guard is a single statement that counts and writes, because asking first and writing second lost a race with two administrators demoting each other (`queries/users.sql`, the `...UnlessLastAdmin` statements, see rule 18). The SSO guard is not a single statement. `Server.refuseIfOrphaning` reads the administrator list, decides, and then the caller writes the setting. This is a narrow race against a concurrent user change or a second settings change, accepted in the code comment for a rare, deliberate action (see Open questions). (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning)
- **Fail-safe at the live process.** A failed candidate build keeps the running provider, so a bad edit or an IdP outage does not take sign-in away from a running instance. The guard reasons about the next cold start, not the live process (rule 10). (src: backend/internal/server/server.go#Server.buildOIDCProvider)
- **Enabled but incomplete** is refused outright, because a cold start would load no OIDC at all (rule 15). (src: backend/internal/server/handler_admin_sso_guard.go#errIncompleteOIDCConfig)
- **Accepted risks.** AR-07 in [[accepted-risks]] records the race above. It cites `Server.refuseIfOrphaning` and the same DESIGN section as this note. The accepted-risks table names no other row for this guard.

## Tests that pin it

- `backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins`: the viability table.
- `backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance`: the refusal leaves the stored setting enabled.
- `backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive`: a candidate that does not build is unreachable.
- `backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals`: two removals cannot both pass.

## Rebuild checklist

- [ ] C1 tables listed and linked: `users`, `settings`.
- [ ] C2 routes listed with operationId and capability cell (see Interfaces).
- [ ] C3 MCP twins: none.
- [ ] C4 settings keys linked; no environment variable.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit: none written by the guard.
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: [[adr-0009-credentials-follow-owner]] for the credential side of the last-administrator decision, and [[adr-0029-last-admin-credential-guard]] for the guard itself.
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the stranding rule; the three outcomes (refuse for every admin, warn for some, nothing); the candidate-first build on the dedicated routes; the field-completeness check on the generic route.

## Open questions

> [!question] The generic PATCH route decides reachability from field completeness, not from a real build. DESIGN.md says so too, and it adds that the PATCH loads the saved settings only after the write. A PATCH that saves a broken SAML metadata URL is therefore not refused, and the guard sees the three fields as present. Is that acceptable for the generic route?

> [!question] The guard is not atomic with the write (see the security notes). The code comment accepts a narrow race for a rare action and says it may be revisited. No test pins the race.

> [!question] An administrator with no password and no subject is counted as stranded for every SSO change (rule 3). No test pins that case. Should such an account count?

> [!question] CLAUDE.md says the guard's not covering credentials "is correct only while a password is always a way in", and DESIGN's "Passkeys (WebAuthn)" section says the guard's fourth case (removing the last way to authenticate) belongs with passwordless sign-in. At the pin, passkeys are a second factor only: the passkey sign-in routes are behind the password (`/local/passkey/start` and `/local/passkey/finish`, `backend/internal/server/routes.go`; `handlePasskeyLoginFinish` answers `sign in with your password first` when no password session exists). A passkey alone does not sign anyone in at the pin. [[adr-0029-last-admin-credential-guard]] records this and is still Proposed: no owner decision is recorded. Owner: accept or amend ADR-0029.
