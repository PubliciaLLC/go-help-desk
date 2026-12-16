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
migrations: ["000001", "000002", "000010", "000015", "000016", "000078"]
openapi_tags: ["Admin: Single sign-on", "Admin: Settings"]
aliases: [lockout guard, #300, SSO guard, last administrator guard]
---
# Identity provider lockout guard

A federated account (SAML or OIDC) can have no local password. Its only way in is its identity provider. Turning that provider off, or clearing its settings, removes the way in and leaves the account, its role and the administrator count unchanged. The last-administrator guard does not see that, because it counts administrator rows, not ways to sign in. The lockout guard closes that gap for the SSO settings. This note also covers the last-administrator guard, since the two are the same kind of check, and the decision about which credentials it covers is recorded in the project's CLAUDE.md.

**Spec:** `DESIGN.md`, section "Identity provider lockout guard (#300)". The last-administrator rule is a bullet in "User Management (Admin)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the stranding rule and its three outcomes (refuse, warn, say nothing); the three routes that run it (`PUT /api/v1/admin/oidc`, `PUT /api/v1/admin/saml` and `PATCH /api/v1/admin/settings`) and the refusals each answers before it; the reachability each route computes; the enabled-but-incomplete OIDC refusal; the last-administrator guard and its three guarded statements; the decision about credentials recorded in CLAUDE.md.

Out: the SSO protocols ([[saml]], [[oidc]]); the statements that change a user ([[users-and-user-management]]); the console command `unlock`, which is the way back in for a locked-out administrator ([[local-auth-and-passwords]]); fresh proof ([[fresh-proof-reauth]]). The passkey self-lockout check for `passkey_required_roles` lives in the same file as the settings guard and is covered briefly here (rule 26); [[passkey-required-roles]] owns it.

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents.

## Concepts

- **Stranded administrator**: an active administrator (role `admin`, not disabled, not deleted) who would have no way to sign in once the SSO reachability changes. See [[glossary#SSO]].
- **Reachability**: whether SAML or OIDC will answer after the change. On the two dedicated `PUT` routes it is the outcome of building the provider or middleware from the candidate settings. On the generic settings `PATCH` it is a check that the fields are filled in.
- **Refusal**: `400` with the code `bad_request` and the error text. The save is not applied.
- **Warning**: a `200` response with a `warning` string. The save is applied.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | the guard reads every active administrator (`role`, `disabled`, `deleted_at` filter the rows; `password_hash`, `saml_subject`, `oidc_subject` decide; `email` names them in the warning); the three last-administrator statements lock every active administrator row and write `disabled`, `deleted_at` or `role` | [[data-identity-and-sessions#users]] |
| `settings` | reads and writes `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url` | [[data-instance-and-misc#settings]] |

## Rules

### The stranding rule

1. An administrator is stranded when they have no password, no SAML subject while SAML is reachable, and no OIDC subject while OIDC is reachable. A password is always a way in. A SAML subject counts only while SAML is reachable, and an OIDC subject only while OIDC is reachable. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
2. Multi-factor (TOTP or passkey) is not consulted. A second factor is not a way in on its own, so it cannot rescue a stranded administrator and cannot strand one. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
3. An administrator with no password and no federated subject is stranded whatever the SSO change. This follows from rule 1. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
> [!question] No test pins this.
4. The guard lists the active administrators (role `admin`, `disabled` false, `deleted_at` null) and computes the stranded ones. (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (src: backend/internal/domain/user/service.go#Service.ListActiveAdmins) (src: backend/queries/users.sql:561)
5. If every active administrator is stranded, and there is at least one, the save is refused with `ErrWouldOrphanInstance`. Its text is "invalid input: this change would leave no administrator able to sign in" (it wraps the validation sentinel), answered as `400 bad_request`. (src: backend/internal/domain/user/sso_guard.go#ErrWouldOrphanInstance) (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesWhenItWouldOrphanTheInstance)
6. If some administrators are stranded and at least one other is not, the save is applied and the response carries a warning naming the stranded administrators' addresses. The warning reads "This removes the only way to sign in for: " followed by the addresses joined with ", ", then ". Their accounts are untouched, but they will not be able to authenticate until this is reversed or their access is restored another way." (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
7. When no administrator is stranded, the guard adds nothing. (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_NoWarningWhenNobodyIsStranded)

### Where it runs

8. The guard runs on exactly three routes: `PUT /api/v1/admin/oidc`, `PUT /api/v1/admin/saml` and `PATCH /api/v1/admin/settings`. No MCP tool and no other route changes an SSO setting. The console commands `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets` rewrite the stored form of `oidc_client_secret` and `saml_key_pem` without running the guard; `adopt-secrets-key` clears a value it cannot open, which already reads as unset (rule 23). (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/database/atreststore/open.go#settingsLocations)
9. `PUT /api/v1/admin/oidc`, in order: decodes the body; refuses a NUL or invalid UTF-8 in `issuer_url`, `client_id` or `client_secret` as `400 bad_request` with "invalid input: <field> must not contain a NUL character" (the same words for both causes), before the lock and any read; takes the OIDC reload lock; reads the stored configuration; keeps the stored client secret when the body's is blank; keeps the stored redirect URL, or uses `BASE_URL` + `/api/v1/auth/oidc/callback` when none is stored; refuses `enabled: true` with a blank issuer, client ID or secret (rule 18); builds the candidate provider (discovery); runs the guard with the candidate's reachability and the live SAML reachability; stores the five OIDC keys; commits the provider it built. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/database/convert.go#StorableText) (test: backend/internal/server/handler_admin_settings_nul_test.go#TestSaveOIDCConfig_ANULIsRefusedAndNothingIsSaved) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesEnabledButIncompleteConfig)
10. `PUT /api/v1/admin/saml`, in order: decodes the body (an omitted field keeps the stored value, a field sent as `""` clears it); refuses `regenerate_cert` together with `cert_pem` or `key_pem` as `400 invalid_cert_key`; refuses a `metadata_url` that is not `https` as `400 invalid_url`; takes the SAML reload lock; merges the body over the stored settings; refuses a certificate and key that do not match as `400 invalid_cert_key`; refuses the metadata (rule 19); generates and stores a service-provider pair when asked or when none is stored and metadata is given (rule 21); builds the candidate middleware; runs the guard with the candidate's reachability and the live OIDC reachability; stores the settings; commits the middleware it built. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS)
11. A candidate that fails to build is not reachable, whatever the live provider says. The live process keeps its running provider or middleware (the build result is not committed) and the settings are still stored when the guard allows it. The guard reasons about what the stored row does at the next cold start. (src: backend/internal/server/server.go#Server.buildOIDCProvider) (src: backend/internal/server/server.go#Server.buildSAMLMiddleware) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsEvenWhenOldMiddlewareIsStillLive)
12. The dedicated routes do not trust filled-in fields. A candidate whose fields are all set but which does not build counts as unreachable, so it is refused when it strands every administrator and warns when it strands some. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenCandidateFailsToBuildEvenIfOldProviderIsLive) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_WarnsEvenWhenFieldsLookComplete) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsEvenWhenFieldsLookComplete)
13. A disabled OIDC candidate, and a SAML candidate that lacks metadata (URL or XML), a certificate or a key, is unreachable and is committed as "nothing loaded": the live provider or middleware is cleared. (src: backend/internal/server/server.go#Server.buildOIDCProvider) (src: backend/internal/server/server.go#Server.buildSAMLMiddleware) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
14. The generic `PATCH /api/v1/admin/settings` runs its own check (`ssoSettingsWarning`) only when the body names one of eight keys: `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id` or `oidc_client_secret`. A body that names only `oidc_redirect_url` is not checked, although the OIDC provider is reloaded after the write. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_sso.go#Server.reloadSSOAfterSettings)
15. The check reads the stored SAML and OIDC settings, then merges each named key over them. For each named key it refuses the JSON literal `null` as `400 bad_request` "invalid input: <key> must not be null" and a value of the wrong type as `400 bad_request` "invalid input: <key> has the wrong type". A named `saml_metadata_url` that is set and is not `https` is refused as `400 bad_request` with "invalid input: saml_metadata_url must be an https URL: the identity provider's metadata decides who can sign in, so it is not fetched over plain http". The metadata check of rule 19 and the incomplete-OIDC check of rule 18 then run on the merged values, which include the stored values of keys the body does not name. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/handler_admin_settings.go#unmarshalSetting) (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesMalformedOIDCEnabledType) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesMalformedSAMLMetadataURLType) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesNullOIDCEnabled) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesNullSAMLField) (test: backend/internal/server/handler_admin_saml_https_test.go#TestPatchSettings_RefusesASAMLMetadataURLThatIsNotHTTPS)
16. The `PATCH` then runs the stranding rule with field-completeness reachability and builds nothing. SAML is reachable when a metadata URL or XML, a certificate and a key are all non-empty. OIDC is reachable when `oidc_enabled` is true and the issuer, client ID and client secret are non-empty. (src: backend/internal/server/handler_admin_sso_guard.go#samlFieldsLookConfigured) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_SAMLFieldBlankWarnsWithoutRefusing) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
17. In the `PATCH`, the refusal of NUL, invalid UTF-8 or a lone surrogate in any value (`refuseUnstorableSettings`, `400 bad_request` "invalid input: <key> must not contain a NUL character, invalid UTF-8 or a lone surrogate") runs before the SSO check. The SSO check runs after the step-up check and before the first write. The SSO reload runs after the writes. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_settings.go#refuseUnstorableSettings) (src: backend/internal/server/handler_admin_sso.go#Server.reloadSSOAfterSettings) (test: backend/internal/server/handler_admin_settings_nul_test.go#TestUpdateSettings_ANULRefusesTheWholeBodyAndWritesNoKey)
18. An enabled OIDC configuration with a blank issuer, client ID or client secret is refused as `400 bad_request` "invalid input: enable OIDC only with an issuer URL, a client id and a client secret", before the stranding rule, on both routes that can set OIDC keys. At the next start such a configuration would load no OIDC, so it is not reachability-checked against the provider still running. (src: backend/internal/server/handler_admin_sso_guard.go#errIncompleteOIDCConfig) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesEnabledButIncompleteConfig) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesEnabledButIncompleteOIDCConfig)
19. SAML metadata is refused before the stranding rule on both SAML routes when a URL and XML are both set (`saml_metadata_conflict`, "give the IdP metadata as a URL or as XML, not both; send the other as an empty string"), when the XML is too large (`saml_metadata_too_large`) and when the XML does not parse as IdP metadata (`invalid_saml_metadata`). `PUT /admin/saml` answers `400` with that code; the `PATCH` answers `400 bad_request` with "invalid input: " and the message. (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_saml_metadata_xml_test.go#TestSaveSAMLConfig_MetadataXML) (test: backend/internal/server/handler_saml_metadata_xml_test.go#TestUpdateSettings_SAMLMetadataXML)
20. A metadata URL already stored is not judged again by the `https` rule: only a URL the request sets is. The `https` rule is described in [[saml]]. (src: backend/internal/server/handler_admin_sso_guard.go#metadataURLRefusal) (test: backend/internal/server/handler_admin_saml_https_test.go#TestSAMLSave_AStoredHTTPURLIsNotJudgedAgain)
21. `PUT /admin/saml` stores a newly generated service-provider pair, with its `saml_cert_generated` or `saml_cert_regenerated` audit entry in the same transaction, before it builds the candidate and runs the guard. A save the guard then refuses leaves that pair and its audit entry stored. (src: backend/internal/server/handler_admin_sso.go#Server.generateSPPair) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig)
> [!question] No test pins this.
22. `saml_enabled` is not one of the keys the guard watches, and SAML reachability has no enabled flag. On `PUT /admin/saml` it is the build outcome of the metadata, certificate and key; on the `PATCH` it is the field check of rule 16. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/server/server.go#Server.buildSAMLMiddleware) (src: backend/internal/server/handler_admin_sso_guard.go#samlFieldsLookConfigured) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_GoesLiveImmediatelyWithNoSeparateEnableStep) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")

### Sealed secrets

23. The stored SSO secrets `oidc_client_secret` and `saml_key_pem` are sealed at rest. A stored client secret that cannot be opened reads as unset: `GetOIDCConfig` returns an empty client secret, and OIDC counts as not configured. (src: backend/internal/domain/admin/service.go#Service.GetOIDCConfig) (src: backend/internal/domain/admin/settings.go#IsSecretKey) (test: backend/internal/server/settings_atrest_test.go#TestOIDC_UnreadableSecretIsNotConfigured)

### The last-administrator guard

24. Disabling, deleting or demoting the last active administrator is refused. The count and the write are one statement that first locks every active administrator row (`FOR UPDATE`, ordered by id), so two requests cannot both pass. The statement counts the other active administrators. A role change to `admin` is never refused on that count. (src: backend/queries/users.sql:308) (src: backend/queries/users.sql:412) (src: backend/queries/users.sql:449) (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved) (spec: DESIGN.md, section "User Management (Admin)")
25. The refusal is `ErrLastAdmin` ("invalid input: this is the only administrator, so it cannot be disabled, demoted or deleted"), answered as `400 bad_request`. When a guarded statement does not apply, the service reads the target again: a deleted target gets `ErrNotFound` (`404 not_found`) and a service user gets `ErrServiceAccount` (`409 service_account`) instead. A role change to the role the target already holds is a no-op, not a refusal. (src: backend/internal/domain/user/service.go#ErrLastAdmin) (src: backend/internal/domain/user/service.go#Service.refusalFor) (src: backend/internal/domain/user/service.go#Service.SetRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_LastAdminRefusalRevokesNothing) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved)
26. `PATCH /api/v1/admin/users/{id}` checks the last-administrator condition before any write. When the target is an active administrator, the change disables or demotes it, and at most one active administrator exists, it answers `ErrLastAdmin`. The check does not run for an already-disabled target, which goes to the statement. A deleted target is answered `404` before the check (rule 14 of [[users-and-user-management]]). `DELETE /api/v1/admin/users/{id}` has no pre-check: it refuses a service user with `409 service_account`, then the delete statement refuses the last administrator. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_users.go#Server.handleDeleteUser) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved)
27. The last-administrator guard counts administrators, not ways to sign in. It is correct only while a password is always a way in. CLAUDE.md records this as an architecture decision: the guard grows its fourth case in the change that introduces passwordless sign-in. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (src: backend/queries/users.sql:308)

### Related self-lockout checks

28. An administrator cannot reset their own second factor from an admin route. A `PATCH /api/v1/admin/users/{id}` with `reset_mfa: true` for the caller's own account is refused `409 own_account`. The admin passkey removal refuses the caller's own account the same way. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminUpdateUser_ResetMFAOnYourselfIsRefused) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_OwnKeyIsRefusedAndPointsToTheAccountPage)
29. A settings `PATCH` whose `passkey_required_roles` newly lists the saver's own role is refused as `400 bad_request` unless the saver holds a passkey. The check is skipped when the stored list already names the saver's role, or the new list does not name it. (src: backend/internal/server/handler_admin_settings.go#Server.refusePasskeySelfLockout) (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout)

## Edge cases

1. A save that would leave every active administrator with no way in is refused with `400`, and the stored settings are unchanged. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance) (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesWhenItWouldOrphanTheInstance)
2. An OIDC save that strands some administrators is applied and warns. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
3. A SAML save that clears the metadata URL, certificate and key while a SAML-only second administrator exists warns, names them, and is saved. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveSAMLConfig_WarnsWithoutRefusingWhenOnlySomeAdminsAreStranded)
4. A SAML-only administrator is stranded when both providers are unreachable (row "SAML-only admin stranded by disabling OIDC, since SAML was never their channel") and is not stranded while SAML is reachable (row "SAML-only admin fine while SAML stays reachable"). The OIDC-only rows are the mirror image. (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins)
5. A SAML-only administrator is stranded when SAML is unreachable and OIDC is reachable: an OIDC provider is not a way in for an account with no OIDC subject. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
> [!question] No test pins this.
6. An administrator with a password is not stranded when both providers are unreachable. The rows "local admin unaffected by either provider" and "one of two admins stranded" cover this. (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins)
7. An administrator with both subjects is stranded only when both providers are unreachable: the row "admin with both subjects needs only one provider reachable" keeps them, and the row "admin with both subjects stranded only when both providers go dark" strands them. (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins)
8. With an unreadable stored client secret, an `enabled: true` save on `PUT /admin/oidc` that leaves the secret blank merges the empty stored value, and is refused as incomplete (rule 18). (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig)
> [!question] No test pins this.
9. A settings `PATCH` that names only a SAML key is still refused as incomplete OIDC when the stored OIDC configuration is enabled with a blank issuer, client ID or secret, because the incomplete check runs on the merged OIDC values whenever any of the eight keys is named. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning)
> [!question] No test pins this.
10. A `PUT /admin/oidc` with `enabled: true` and blank fields is refused while the old provider still runs, and the stored issuer is unchanged. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesEnabledButIncompleteConfig)
11. A `PATCH` that sets `oidc_enabled` to the JSON string `"false"` is refused with `400`, and the stored value stays `true`. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestUpdateSettings_RefusesMalformedOIDCEnabledType)
12. Two last-administrator removals in parallel, of two administrators, leave one administrator, for each of disable, delete and demote. (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
13. A refused last-administrator change deletes no keys and ends no connections. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_LastAdminRefusalRevokesNothing) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_LastAdminRefusalDeletesNothing)
14. The three guarded statements refuse a soft-deleted target, a promotion to `admin` included. (test: backend/internal/database/userstore/last_admin_race_test.go#TestGuardedWrites_RefuseADeletedTarget)
15. With no other active administrator, a disable or delete of any account is refused, whatever the target's role, including on an instance with no active administrator at all: the statement counts the other active administrators and does not look at the target's role. (src: backend/queries/users.sql:308) (src: backend/queries/users.sql:412)
> [!question] No test pins this.
16. Setting `passkey_required_roles` to include the saver's own role without a passkey is refused; a TOTP factor does not count. (test: backend/internal/server/handler_passkey_required_test.go#TestPatchSettings_PasskeyRequiredRoles_RefusesSelfLockout)

## Flows

```mermaid
flowchart TD
    A[SSO write arrives] --> B{route}
    B -->|PUT admin/oidc| C[NUL check, reload lock, read stored, check incomplete]
    C -->|enabled and incomplete| R1[400 bad_request]
    C --> D[build candidate OIDC provider]
    B -->|PUT admin/saml| E[pair and https checks, reload lock, merge, pair, metadata]
    E --> E2[generate SP pair if needed]
    E2 --> F[build candidate SAML middleware]
    B -->|PATCH admin/settings| G[step-up, other checks, NUL check, merge and type checks]
    G -->|bad type, metadata or incomplete OIDC| R3[400 bad_request]
    G --> H[field-completeness reachability]
    D --> I[refuseIfOrphaning with candidate and live reachability]
    F --> I
    H --> J[StrandedAdmins over active admins]
    I --> J
    J -->|every admin stranded| R2[400 bad_request ErrWouldOrphanInstance]
    J -->|some stranded| W[write applied, warning names them]
    J -->|none| OK[write applied]
```

Caption: where the lockout guard runs in each SSO write, and what it can answer. The refusals of `PUT admin/saml` before the build are left out. Drawn from `Server.handleSaveOIDCConfig`, `Server.handleSaveSAMLConfig`, `Server.ssoSettingsWarning` and `Server.refuseIfOrphaning` (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning).

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| PUT | `/api/v1/admin/oidc` | saveOIDCConfig | an administrator's session behind a fresh proof (`AdminSSOWrite`) |
| PUT | `/api/v1/admin/saml` | saveSAMLConfig | an administrator's session behind a fresh proof (`AdminSSOWrite`) |
| PATCH | `/api/v1/admin/settings` | updateSettings | an administrator's session; a fresh proof when the body names a step-up key, and every SSO key is one (`AdminSettingsWrite`) |

The guard has no route of its own. Capability rows: `AdminSSOWrite` and `AdminSettingsWrite` in `backend/internal/domain/capability/table.go`; the mapping is `RouteCaps` in `backend/internal/domain/capability/routes.go`. An API key or OAuth client is refused on all three routes.

Answers:

- Refusal by the guard: `400` with `bad_request` and the refusal text.
- `PUT /admin/oidc`: `200` `{"ok": true}`, with a `warning` when someone is stranded. When the candidate fails to build, `200` `{"warning": ...}`, where the warning is the stranding warning (if any), a space, then "OIDC config saved, but the identity provider could not be reached. Check the issuer URL and the server log."
- `PUT /admin/saml`: `204` with no warning, otherwise `200` `{"warning": ...}`. When the candidate fails to build, the warning is the stranding warning (if any), a space, then "SAML config saved, but the identity provider metadata could not be loaded. Check the metadata URL and the server log." Each `200` also appends, after a space, the warning that `saml_enabled` is on while SAML is not loaded, when it applies.
- `PATCH /admin/settings`: `204`, or `200` `{"warning": ...}` joining the stranding warning with the other warnings of that route.

### MCP tools

None.

### UI

- `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx`: the page that hosts both SSO sections.
- `frontend/src/pages/admin/settings/sections/SAMLSettingsSection.tsx`: shows the `warning` that `PUT /admin/saml` returns.
- `frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx`: shows the error of a refused save. It does not show a warning: `saveOIDCConfig` in `frontend/src/api/admin.ts` discards the response body, so the stranding warning of `PUT /admin/oidc` is not shown.
- `frontend/src/pages/admin/settings/useSettingsDraft.ts` and `SettingsPageShell.tsx`: show the `warning` of a settings `PATCH`.

## Configuration

Settings keys (see [[settings-keys]]) that the guard reads: `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id` and `oidc_client_secret`. `oidc_redirect_url` is in the Data table because `PUT /admin/oidc` stores it, but no stranding decision uses it, and the generic `PATCH` does not check it (rule 14). `saml_enabled` is not read by the guard (rule 22). (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (src: backend/internal/domain/admin/settings.go#KeyOIDCRedirectURL)

Environment variables: the guard reads none. `PUT /admin/oidc` uses `BASE_URL` for the default redirect URL (rule 9); see [[env-vars#BASE_URL]].

## Events and audit

The guard writes no audit entry. A save it refuses stores no setting. One exception: a refused `PUT /admin/saml` keeps a service-provider pair it generated before the guard ran, with that pair's audit entry (rule 21, see [[saml]]).

## Security notes

- **Race.** The last-administrator guard is a single statement that counts and writes, because asking first and writing second lost a race with two administrators demoting each other (rule 24). The SSO guard is not a single statement. `Server.refuseIfOrphaning` reads the administrator list, decides, and then the caller writes the setting. A concurrent user change or a second settings change can slip between. The code comment accepts this for a deliberate, infrequent action that an unauthenticated attacker cannot drive; closing it would need a transaction spanning the `users` and `settings` tables. It is AR-07 in [[accepted-risks]]. (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
- **Fail-safe at the live process.** A failed candidate build keeps the running provider, so a bad edit or an IdP outage does not take sign-in away from a running instance. The guard reasons about the next cold start, not the live process (rule 11). (src: backend/internal/server/server.go#Server.buildOIDCProvider)
- **Enabled but incomplete** OIDC is refused outright, because a cold start would load no OIDC at all (rule 18). (src: backend/internal/server/handler_admin_sso_guard.go#errIncompleteOIDCConfig)
- **Accepted risks.** AR-07 in [[accepted-risks]] records the race above. It cites `Server.refuseIfOrphaning` and the same DESIGN section as this note. The accepted-risks table names no other row for this guard.

## Tests that pin it

- `backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins`: the viability table (nine rows).
- `backend/internal/server/handler_admin_sso_guard_test.go`: refusal, warning and silence on both PUTs and the PATCH; candidate builds that fail; type and `null` refusals; the enabled-but-incomplete refusal.
- `backend/internal/server/handler_saml_metadata_xml_test.go#TestSaveSAMLConfig_MetadataXML` and `#TestUpdateSettings_SAMLMetadataXML`: the metadata refusals on both routes.
- `backend/internal/server/handler_admin_saml_https_test.go`: the `https` rule on both routes, and a stored URL not judged again.
- `backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals`: two removals cannot both pass.
- `backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved`: disable, demote and delete of the sole administrator answer `400`.

## Rebuild checklist

- [ ] C1 tables listed and linked: `users`, `settings`.
- [ ] C2 routes listed with operationId and capability cell (see Interfaces).
- [ ] C3 MCP twins: none.
- [ ] C4 settings keys linked; `BASE_URL` linked.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit: none written by the guard; the SP pair exception stated.
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: [[adr-0009-credentials-follow-owner]] for the credential side of the last-administrator decision, and [[adr-0029-last-admin-credential-guard]] for the guard itself.
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the stranding rule; the three outcomes (refuse when every administrator is stranded, warn when some are, nothing otherwise); the candidate-first build on the dedicated routes; the field-completeness check on the generic route; the enabled-but-incomplete refusal on both OIDC routes.

## Open questions

None at this pin. The items that no test pins carry the `No test pins this.` callout in Rules and Edge cases.
