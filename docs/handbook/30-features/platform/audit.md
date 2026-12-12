---
title: Audit log
type: chapter
area: features
owner_area: security
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/domain/audit/**
  - backend/internal/database/auditstore/**
  - backend/queries/audit.sql
  - backend/queries/audit_feed.sql
  - backend/internal/server/handler_admin_audit.go
  - backend/internal/server/audit_names.go
  - backend/internal/server/credentials_audit.go
  - backend/internal/middleware/provenance.go
  - backend/cmd/server/auditretention.go
  - frontend/src/pages/admin/AdminAuditPage.tsx
  - frontend/src/components/AuditProvenance.tsx
  - frontend/src/lib/auditDoors.ts
  - frontend/src/lib/auditSearch.ts
design_sections:
  - "Admin-Wide Audit View"
  - "Ticket Activity Feed"
  - "MCP connections: OAuth authorization code with PKCE (1.3.0) > Audit"
  - "Custom Fields > Audit"
migrations: ["000001", "000030", "000053", "000072", "000075"]
openapi_tags: [Audit]
aliases: [audit trail, audit view, admin audit, audit log page]
---
# Audit log

The audit log is the server's record of who changed what, when, and through which door and credential. Many features write an entry, most of them in the same transaction as the change. Administrators read the whole log on the Audit Log page (`GET /api/v1/admin/audit`); staff and administrators read one ticket's entries in its activity feed. This chapter states what is written, what a reader is shown, how the log is searched, and how long it is kept.

**Spec:** `DESIGN.md`, sections "Admin-Wide Audit View", "Ticket Activity Feed", "MCP connections: OAuth authorization code with PKCE (1.3.0) > Audit" and "Custom Fields > Audit". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the catalogue of action names and who writes them; how an entry is written (transactional or best effort) and how its provenance is filled; the allow-list (`audit.Redact`) and the search allow-list (`audit.SearchableKeys`); the admin-wide view (filters, search, count cap, paging, names, actor masking); who may read which entries; the requester-name mask and its own audit entry; the retention sweep; immutability; export.
Out: the table's columns, indexes and CHECKs ([[data-audit]]); the per-ticket feed's follow and diff gates in detail ([[followers-and-activity]]); what each feature's entry means in its own terms ([[ticket-lifecycle]], [[custom-fields]], [[mcp-connections]], [[api-keys]], [[oauth-clients-and-service-users]], [[webhooks]], [[users-and-user-management]], [[email-templates]], [[branding-and-site-icon]], [[saml]]); the console commands ([[cli-subcommands]]).

## Concepts

- **Audit entry**: one row of `audit_log`, one action by one actor on one entity. [[glossary#Audit entry]].
- **Action**: the text name of what happened (`status_changed`). The database does not constrain it; each writer chooses it.
- **Entity**: `entity_type` plus `entity_id`. A setting or an email template has no row id, so its entity id is a UUID derived from its name.
- **Door** (`via`) and **credential** (`credential_kind`, `credential_id`): the provenance of an entry. [[glossary#Door]], [[glossary#Provenance]].
- **Shown key**: a `before`/`after` key on the allow-list in `audit.Redact`. Every other key is left out of every response.
- **Requester-name mask**: the setting `audit_mask_requester_names`, which replaces a requester's name with "Requester" in the audit views it names.

## Data

| Table | Role here | Data note |
|---|---|---|
| `audit_log` | written by every writer below; read by the admin view and the ticket feed; deleted from only by the retention sweep | [[data-audit#audit_log]] |
| `users` | read for actor names, roles and the `q` name/email match (rows with `deleted_at IS NULL` only) | [[data-identity-and-sessions]] |
| `statuses`, `categories`, `types`, `items` | read to resolve ids in a diff to current names | [[data-tickets]], [[data-catalogue-and-groups]] |
| `settings` | `audit_retention_days`, `audit_mask_requester_names`, `staff_can_view_ticket_change_history`, `staff_can_view_follow_audit` | [[settings-keys]] |

## Rules

### What is written

1. The code writes 81 distinct action names on 15 entity types, listed in the catalogue below (1.3.0: the four new `group`, `category`, `type` and `item` rows, 12 names, are built by concatenation, `<entity> + "_archived"` and so on, so `grep -F` finds only the one literal). The count is of the catalogue table (`sessions_revoked_by_owner` is in two rows and counts once), and each name was checked with `grep -F` against non-test Go. The writers include the `Action:` fields, `auditEntry(...)` calls and the at-rest command recorder. (src: backend/internal/domain/ticket/service.go#auditEntry) (src: backend/internal/domain/customfield/audit.go#newEntry) (src: backend/internal/domain/connection/entries.go#UserRevokedEntry) (src: backend/internal/server/credentials_audit.go#credentialEntry) (src: backend/internal/database/atreststore/ops.go#recordVia)
2. Every write in Go goes through `auditstore.Store.Create`. Four SQL statements in `backend/queries` insert into `audit_log`: `CreateAuditEntry`, which `Store.Create` runs, and the three category-node deletes, which insert on their own; a test fails if a fifth appears or one of them omits a provenance column. Migrations `000053` and `000072` also inserted rows once. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/queries/categories.sql:34) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditInsertsNameProvenance)
3. The store stamps `created_at` with the Go clock and ignores the entry's own `CreatedAt`. (src: backend/internal/database/auditstore/auditstore.go#Store.Create)
4. An entry with an empty `Via` takes the provenance the context carries; with none, `via`, `credential_kind` and `credential_id` are NULL. A door outside the six, or a credential kind outside the three, is stored as NULL rather than refused, so a bad value cannot roll back the change. (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull) (spec: DESIGN.md, section "MCP hardening (1.3.0)")
5. Provenance is set at each root: the `Provenance` middleware stamps `web` for a session or no actor and `api` plus the credential for a machine credential; the guest router stamps `guest`; the MCP transport rewrites the door to `mcp` and keeps the credential; the scheduler's context carries `system`; `reset-factors` and `unlock` stamp `cli`. The at-rest commands (`rotate-secrets`, `adopt-secrets-key`, `unseal-secrets`) name `cli` in their own entries (`record` passes `audit.ViaCLI` to `recordVia`), and the server start names `system` for `secrets_sealed` (`recordSealed`), so neither depends on the context. (src: backend/internal/middleware/provenance.go#Provenance) (src: backend/internal/middleware/provenance.go#WithProvenanceVia) (src: backend/internal/mcp/server.go#requestActor) (src: backend/cmd/server/main.go#schedulerContext) (src: backend/internal/database/atreststore/ops.go#recordSealed) (test: backend/internal/server/audit_provenance_test.go#TestAuditProvenance_MCPRecordsMCP)
6. Three connection entries name their own provenance (`via` `api`, kind `oauth_token`, id the connection) because they are written on the OAuth router, where no actor is stamped: a client revoke, a reused refresh token and a replayed code. (src: backend/internal/domain/connection/entries.go#clientRevokedEntry) (src: backend/internal/domain/connection/entries.go#refreshReusedEntry) (src: backend/internal/domain/connection/entries.go#codeReplayedEntry)
7. A transactional entry is written in the change's own transaction, and a failed write rolls the change back. Ticket, custom-field, connection, OAuth-client, webhook, email-template save and revert, site-icon, SAML-certificate, account-lifecycle (`api_keys_revoked`, `connections_revoked`) and `account_unlock` entries are of this kind. So are the at-rest entries: `secrets_rotated`, `secrets_key_adopted` and `secrets_unsealed` are written in their command's transaction, which a dry run (no confirm) rolls back, and `secrets_sealed` is written in the start's transaction when the start sealed legacy plaintext. (src: backend/internal/domain/ticket/service.go#auditEntry) (src: backend/internal/database/authstore/authstore.go#writeEntry) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/database/atreststore/rotate.go#rotate) (src: backend/internal/database/atreststore/adopt.go#adopt) (src: backend/internal/database/atreststore/unseal.go#unseal) (src: backend/internal/database/atreststore/open.go#open) (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0) > Audit")
8. A best-effort entry is written after the change, a failure is logged and the change stands. The server-side ones are detached from the request (`context.WithoutCancel`) so a caller who hangs up cannot suppress them: API key issue and revoke, `sessions_revoked_by_owner`, `email_template_test_sent` and `audit_mask_changed` (`Server.writeAudit`); the user-service entries (`user.Service.writeAuditEntry`); `password_reset_by_email`; and the console `mfa_reset`. See [[adr-0005-account-audit-best-effort]]. (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit) (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit) (test: backend/internal/server/handler_apikey_audit_detached_test.go#TestAPIKeyAudit_IsWrittenEvenIfTheRequestWasCancelled)
9. An entry written by nobody signed in has no actor: routing at creation, a guest's reply or ticket, a password reset by email, a suspected passkey clone, the three app-side connection revocations, a `connections_revoked` entry the server writes alone (a password reset by email, for example), the rows written by migrations `000053` and `000072`, and the console commands (which write `source: cli`, `os_user` and `host` instead). (src: backend/internal/domain/ticket/service.go#auditEntry) (src: backend/internal/domain/user/service.go#Service.RecordPasskeyCloneSuspected) (src: backend/cmd/server/resetfactors.go#resetFactors)

### What a reader is shown

10. `audit.Redact` returns copies of `before` and `after` keeping a key only when its normalised name (lower case, letters and digits only) is on the allow-list `shownKeys` and its value is not a map or a list. A nil map stays nil. (src: backend/internal/domain/audit/audit.go#Redact) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_FreeTextAndUndecidedFieldsAreLeftOut) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_AnAllowListedKeyWithANestedValueIsLeftOut) (spec: DESIGN.md, section "Admin-Wide Audit View")
11. A key whose normalised name contains `password`, `passwd`, `secret`, `token`, `hash`, `keypem`, `recoverycode` or `backupcode`, or ends in `key` or `pass`, is shown as the string `[redacted]` whether or not it is allow-listed, so a rotated secret still shows as a change. (src: backend/internal/domain/audit/audit.go#isSensitive) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_SecretNamedFieldsShowAsRedacted) (test: backend/internal/server/audit_redact_secretsettings_test.go#TestRedact_CoversEverySecretSettingKey)
12. `shownKeys` has 86 entries (counted with `len(shownKeys)` in a throw-away in-package test). The ticket `subject`, which `ticketMap` writes into both sides of most ticket entries, is not one of them. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/ticket/service.go#ticketMap) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RedactsSensitiveValuesThroughBothReaders)
13. Both readers run every diff they send through `audit.Redact`; the admin view sends every entry's diff, the ticket feed only to viewers its gates allow. (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RedactsSensitiveValuesThroughBothReaders)
14. Each response entry carries `names`, built from the diffs as sent (after `Redact`): ids under `status_id`, `assignee_user_id`, `follower_user_id`, `category_id`, `type_id` and `item_id` resolve to `{"name": ...}`; an id that no longer resolves is absent, except a user id, which reads `{"name": "Deleted account"}`. The lookup is one statuses read, one users query and one query per catalogue table for the page; a failed lookup drops those names and keeps the page. (src: backend/internal/server/audit_names.go#auditNameFields) (src: backend/internal/server/audit_names.go#Server.resolveAuditNames) (test: backend/internal/server/handler_audit_names_batch_test.go#TestAuditNames_CatalogueLookupIsOneQueryPerTable) (test: backend/internal/server/handler_audit_names_test.go#TestAuditNames_DeletedUserIsNotNamed)
15. An actor is named by display name, except: a requester (role `user` now, when the entry is read) in a view the mask covers is `"Requester"` with `actor_masked: true`; an account not found (deleted, `deleted_at` set) is `"Deleted account"` of any role; a lookup that fails for another reason leaves `actor_name` out. `actor_id` is always kept. (src: backend/internal/server/handler_admin_audit.go#auditActorName) (src: backend/internal/server/handler_admin_audit.go#deletedAccountName) (test: backend/internal/server/handler_audit_mask_test.go#TestAudit_RequesterMaskReadsTheActorsCurrentRole) (test: backend/internal/server/handler_audit_mask_test.go#TestAudit_MaskedActorIsFlaggedSoARealRequesterNameIsNot) (spec: DESIGN.md, section "Admin-Wide Audit View")
16. The mask setting reads `admin_log`, `ticket_log` or `everywhere`; unset or unrecognised reads as `everywhere`. The admin view masks under `admin_log` or `everywhere`; the ticket feed and the status timeline under `ticket_log` or `everywhere`. The same rule masks user names inside `names`. (src: backend/internal/domain/admin/service.go#Service.AuditMaskRequesterNames) (src: backend/internal/server/handler_admin_audit.go#Server.masksRequestersIn) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RequesterNameMasking) (test: backend/internal/server/handler_audit_names_test.go#TestAuditNames_RequesterStaysMaskedWhereTheSettingMasks)
17. A change to the mask writes `audit_mask_changed` (entity `setting`, id derived from the key, `requester_name_mask` before and after, the administrator as actor) only when the value in force changed. The save and the entry are detached from the request. (src: backend/internal/server/handler_admin_audit.go#Server.auditMaskChange) (src: backend/internal/server/handler_admin_audit.go#Server.saveAuditMask) (test: backend/internal/server/handler_audit_mask_setting_test.go#TestAuditMaskSetting_ChangeIsAudited) (test: backend/internal/server/handler_audit_mask_setting_test.go#TestAuditMaskSetting_ChangeIsAuditedWhenTheClientHangsUp)

### Who may read which entries

18. `GET /api/v1/admin/audit` sits on the admin router: role administrator and a passed second factor, then `RequireResource("audit")`, which lets a session through and asks a machine credential for `audit:read`. Staff and requesters get `403` on every credential. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/middleware/auth.go#RequireResource) (test: backend/internal/server/handler_admin_audit_adminonly_test.go#TestAdminAudit_RefusesStaffOnEveryCredential) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAdminAudit_MachineCredentialsNeedAuditRead) (spec: DESIGN.md, section "Admin-Wide Audit View")
19. `audit:read` is in no role's ceiling but the administrator's, so a staff-owned key cannot be issued it; there is no `audit:write` scope. (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/domain/auth/scope.go#writable) (test: backend/internal/server/handler_admin_audit_adminonly_test.go#TestAdminAudit_StaffKeyCannotBeIssuedAuditRead)
20. An administrator sees every entity type and is never narrowed by ticket scope. (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) (test: backend/internal/server/handler_admin_audit_adminonly_test.go#TestAdminAudit_AdministratorsSeeEveryEntityAndAreNeverScoped)
21. `GET /tickets/{id}/audit` and `GET /tickets/{id}/history` are for staff and administrators on a ticket in reach (`404` first for one out of reach, then `403` for a requester); a machine credential needs `tickets:read`. Guests have neither route. The feed holds only `ticket` entries. Details are in [[followers-and-activity]]. (src: backend/internal/server/routes.go#Server.ticketRouter) (test: backend/internal/server/handler_admin_audit_adminonly_test.go#TestAdminAudit_StaffKeepTheirTicketsHistory) (spec: DESIGN.md, section "Ticket Activity Feed")
22. In the ticket feed the diff goes to an administrator always and to staff only while `staff_can_view_ticket_change_history` is on; follow entries go to staff only while `staff_can_view_follow_audit` is on, and a viewer who is sent a follow entry is always sent its diff, whatever the change-history setting. The admin view ignores both settings. (src: backend/internal/server/handler_tickets.go#Server.handleListTicketAudit) (test: backend/internal/server/handler_ticket_audit_test.go#TestListTicketAudit_DiffHiddenFromStaffWhenSettingOff) (test: backend/internal/server/handler_admin_audit_test.go#TestAdminAudit_DiffAlwaysShownToAdmin)
23. The admin view sends `via`, `credential_kind` and `credential_id`; the ticket feed sends `via` and `credential_kind` and never `credential_id`. (src: backend/internal/server/handler_admin_audit.go#adminAuditEntryView) (src: backend/internal/server/handler_tickets.go#ticketAuditEntryView) (test: backend/internal/server/handler_audit_provenance_test.go#TestListTicketAudit_CarriesDoorAndKindNeverTheCredentialID)

### Filters, search, count and paging (admin view)

24. `limit` defaults to 100 and is clamped to 200; a `limit` below 1 or not a whole number is `400 invalid_limit`, an `offset` below 0 or not a whole number is `400 invalid_offset`. (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#refusePaging)
25. `entity_type`, `action`, `q` and `via` are trimmed; a NUL byte or invalid UTF-8 in any of them, or in an `exclude_action`, is `400 bad_request`. (src: backend/internal/server/handler_admin_audit.go#parseAdminAuditQuery) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAdminAudit_NulInAFilterIsABadRequest) (test: backend/internal/server/handler_reply_audit_test.go#TestReplyAudit_ExcludeActionRefusesBadText)
26. `via` must be one of `web`, `api`, `mcp`, `guest`, `system`, `cli`; `actor_id` and `credential_id` must be UUIDs; `from` and `to` must be RFC 3339; each failure is `400 bad_request`. (src: backend/internal/server/handler_admin_audit.go#parseAdminAuditQuery) (test: backend/internal/server/handler_audit_provenance_test.go#TestAdminAudit_ViaFilterRefusesUnknownDoors) (test: backend/internal/server/handler_admin_audit_test.go#TestAdminAudit_RejectsMalformedFilters) (test: backend/internal/server/handler_audit_provenance_test.go#TestAdminAudit_CredentialIDFilterRefusesNonUUID)
27. `q` is at most 200 characters (runes, not bytes); a longer one is `400 bad_request`. (src: backend/internal/server/handler_admin_audit.go#maxAuditQueryRunes) (test: backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QLengthIsBounded)
28. `entity_type`, `action`, `actor_id`, `via` and `credential_id` match exactly; `from` and `to` are inclusive; `exclude_action` (repeatable) drops those actions in the query, so the page, `total` and `has_more` describe one sequence. (src: backend/queries/audit.sql:15) (test: backend/internal/server/handler_reply_audit_test.go#TestReplyAudit_ExcludeActionKeepsPagingAndTotalConsistent)
29. `q` is a case-insensitive literal substring (`%`, `_` and `\` are escaped) matched against the entity type, the action, and the display name and email of an actor whose account is not deleted, leaving out role `user` while the admin view masks requesters. (src: backend/internal/database/auditstore/auditstore.go#likeLiteral) (src: backend/queries/audit.sql:34) (test: backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QFindsAnActorByNameAndEmail) (test: backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QDoesNotFindAMaskedRequesterByName)
30. `q` also matches the string values in `before` or `after` at the keys `audit.SearchableKeys` returns, only when both `from` and `to` are sent and `to - from` is at most 90 days and one hour. The keys are the 86 exact spellings in `searchSpellings` that normalise to a shown key and do not look like a secret; a list, a map, a number or a flag is not searched. (src: backend/internal/domain/audit/search.go#SearchableKeys) (src: backend/internal/domain/audit/audit.go#Filter.SearchesDetails) (src: backend/internal/database/auditstore/auditstore.go#diffPath) (test: backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QSearchesShownDetailsNotHiddenOnes) (test: backend/internal/domain/audit/audit_searchable_test.go#TestSearchableKeys_EveryShownKeyHasASpelling) (test: backend/internal/domain/audit/audit_factor_change_test.go#TestSearchableKeys_FactorChangeKeys)
31. With `q`, a `from` later than `to` is `400 invalid_date_range`, and a span over 90 days and an hour is `400 date_range_too_long`; without `q` any range is a date filter and a reversed one returns an empty page. (src: backend/internal/domain/audit/audit.go#Filter.DateRangeTooLong) (src: backend/internal/domain/audit/audit.go#Filter.DateRangeReversed) (test: backend/internal/server/handler_admin_audit_details_range_test.go#TestAdminAudit_ReversedRangeIsRefusedWithTextAndEmptyWithout) (test: backend/internal/server/handler_admin_audit_details_range_test.go#TestAdminAudit_ChangeDetailsAreSearchedOnlyInsideADateRange)
32. The response always carries `details_searched` (true only when the details were searched) and, when `q` came without both bounds, `details_skipped_reason: "no_date_range"`. (src: backend/internal/domain/audit/audit.go#Filter.DetailsSkippedReason) (test: backend/internal/server/handler_admin_audit_details_range_test.go#TestAdminAudit_ChangeDetailsAreSearchedOnlyInsideADateRange)
33. Entries are ordered newest first, ties broken by id descending. A search with `q` uses `SearchAuditLogText`, the same filter with `ORDER BY created_at + INTERVAL '0 seconds'` so the planner does not walk the `created_at` index. (src: backend/queries/audit.sql:65) (src: backend/queries/audit.sql:128) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAdminAudit_TiedTimestampsHaveOneOrder)
34. The store reads `limit + 1` rows and sets `has_more` from the extra row. The count stops at 10,001 matches: `total` is exact up to 10,000; above, `total` is 10,000 and `total_capped` is true. `total_capped` is always sent. (src: backend/internal/database/auditstore/auditstore.go#Store.Search) (src: backend/internal/domain/audit/audit.go#TotalCap) (test: backend/internal/server/handler_admin_audit_total_cap_test.go#TestAdminAudit_TotalCapBoundary) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAdminAudit_AdminHasMore)

### Retention, immutability, export

35. Retention is off by default: an unset, zero, negative or unreadable `audit_retention_days` keeps every entry, and a stored value above 36,525 is read as 36,525. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (src: backend/internal/domain/admin/settings.go#AuditRetentionMaxDays) (test: backend/internal/domain/admin/service_test.go#TestAdminService_AuditRetentionDays) (spec: DESIGN.md, section "Admin-Wide Audit View")
36. `PATCH /admin/settings` refuses a retention above 36,525, a null, a string or a fraction with `400`; it accepts 0 and negatives as "forever". The key is step-up, so no machine credential writes it. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/domain/admin/settings.go#settingPolicy) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAuditSettings_Validation) (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAuditSettings_RefusedToAMachineCredential)
37. The sweep runs two minutes after start and then on a 24-hour ticker that starts at boot, reading the setting on every run; with a window of N days it hard-deletes rows with `created_at` before now minus N days, in batches of 5,000, oldest first, `FOR UPDATE SKIP LOCKED`, checking for cancellation between batches. (src: backend/cmd/server/auditretention.go#runAuditRetention) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (src: backend/queries/audit.sql:187) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_SweepsShortlyAfterStartNotOnlyOnTheTicker) (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever)
38. No query updates an `audit_log` row and the retention batch is the only DELETE; the schema has no trigger or privilege that enforces this. (src: backend/queries/audit.sql:174) (src: backend/internal/database/migrations/000001_init.up.sql:215)
39. There is no export route and no MCP tool for the audit log. (src: backend/internal/server/routes.go#Server.adminRouter) (spec: DESIGN.md, section "Admin-Wide Audit View")

## Edge cases

1. A ticket subject planted in `before` and `after`, with `password_hash` and `token` beside an allow-listed key: the subject is absent, the secrets read `[redacted]`, the allow-listed value is shown, through both readers. (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RedactsSensitiveValuesThroughBothReaders)
2. An account named "Requester" by display name: shown as "Requester" with no `actor_masked`; a masked requester carries `actor_masked: true`. (test: backend/internal/server/handler_audit_mask_test.go#TestAudit_MaskedActorIsFlaggedSoARealRequesterNameIsNot)
3. A staff member demoted to requester: their earlier entries are masked; a requester promoted to staff: named. (test: backend/internal/server/handler_audit_mask_test.go#TestAudit_RequesterMaskReadsTheActorsCurrentRole)
4. A search for a ticket's subject, or for a value under a secret-looking key, inside a valid range: no hit. (test: backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QSearchesShownDetailsNotHiddenOnes)
5. 200 characters of `é` (400 bytes) in `q`: allowed; 201 characters: `400`. (test: backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QLengthIsBounded)
6. Ninety calendar days across a daylight-saving change (90 days and an hour): allowed and searched; one second more: `400 date_range_too_long`. (test: backend/internal/server/handler_admin_audit_details_range_test.go#TestAdminAudit_NinetyCalendarDaysAcrossAClockChangeIsAllowed) (test: backend/internal/server/handler_admin_audit_details_range_test.go#TestAdminAudit_NinetyDaysAnHourAndASecondIsRefused)
7. Exactly 10,000 matches: `total` 10,000 and `total_capped` false; 10,001: `total_capped` true; `has_more` follows the table, not the count. (test: backend/internal/server/handler_admin_audit_total_cap_test.go#TestAdminAudit_TotalCapBoundary)
8. A `via` of `API`, `oauth_token`, `web,api` or `%`: `400` naming the six doors. (test: backend/internal/server/handler_audit_provenance_test.go#TestAdminAudit_ViaFilterRefusesUnknownDoors)
9. A mask save that repeats the value in force, or saves another setting: no entry; a refused value: no entry. (test: backend/internal/server/handler_audit_mask_setting_test.go#TestAuditMaskSetting_ChangeIsAudited) (test: backend/internal/server/handler_audit_mask_setting_test.go#TestAuditMaskSetting_RefusedValueIsNotAudited)
10. A diff id whose status or user row is gone: the status id has no `names` entry; the user id reads "Deleted account". (test: backend/internal/server/handler_audit_names_test.go#TestAuditNames_MissingRowsFallBackToTheId)
11. Staff with the change-history setting off: no diff and no `names` in the ticket feed. (test: backend/internal/server/handler_audit_names_test.go#TestAuditNames_StaffDiffSettingStillGatesThem)
12. Retention 0, -1 or the forever constant: the sweep never calls the purge. (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever)
13. A purge cancelled mid-way: it stops between batches and reports what it deleted. (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_StopsBetweenBatchesWhenCancelled)
14. The `account_unlock` entry: `password_replaced` and `must_change_password` contain "password", so they show as `[redacted]`; `actor`, `was_disabled` and `mfa_lockout_cleared` are not allow-listed and are left out. (src: backend/cmd/server/unlock.go#unlock) (src: backend/internal/domain/audit/audit.go#isSensitive)

> [!question] No test pins this.

## Flows

```mermaid
sequenceDiagram
    participant C as Client
    participant R as Root middlewares
    participant A as adminRouter
    participant H as handleListAdminAudit
    participant S as auditstore.Store
    participant DB as PostgreSQL
    C->>R: GET /api/v1/admin/audit?q=...&from=...&to=...
    R->>R: origin guard (403 origin_not_allowed for a foreign Origin), identify caller, stamp provenance
    R->>A: route
    A->>A: RequireRole(admin), RequireMFA
    A->>A: RequireResource(audit): session passes, key needs audit:read
    A->>H: request
    H->>H: parseAdminAuditQuery (paging, text, via, q length, ids, dates, range)
    H->>H: masksRequestersIn(admin_log)
    H->>S: Search(filter, limit, offset)
    S->>DB: SearchAuditLog or SearchAuditLogText (limit+1 rows)
    S->>DB: CountAuditLog (stops at 10,001)
    S-->>H: page, total, total_capped, has_more
    H->>H: per entry: Redact, actor name (cached per actor)
    H->>DB: resolveAuditNames (statuses, users, catalogue: one query each)
    H-->>C: 200 entries, total, total_capped, details_searched, has_more
```

Caption: one admin-view request in the order the code runs it; any 400 from the parser returns before the store is called. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) (src: backend/internal/database/auditstore/auditstore.go#Store.Search)

```mermaid
sequenceDiagram
    participant W as Writer (service or handler)
    participant S as auditstore.Store.Create
    participant DB as audit_log
    W->>S: Entry (Via empty, or set by the writer)
    alt Via empty
        S->>S: ProvenanceFrom(ctx)
    end
    S->>S: provenanceColumns: invalid door or kind becomes NULL
    S->>DB: INSERT with created_at = time.Now()
    DB-->>W: error rolls back a transactional change; best-effort writers log it
```

Caption: the write path; the caller decides whether a failure undoes the change. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns)

The retention sweep's flow is drawn in [[data-audit#Flows]].

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| GET | `/api/v1/admin/audit` | `listAdminAudit` | Administrator with a passed second factor; a key or OAuth client needs `audit:read`. Capability `admin.audit`, admin cell only. |
| GET | `/api/v1/tickets/{id}/audit` | `listTicketAudit` | Staff (ticket in scope) and administrator; machine credential needs `tickets:read`. Capability `ticket.audit` (plus `ticket.audit.diff`, `ticket.audit.follow`). See [[followers-and-activity]]. |
| GET | `/api/v1/tickets/{id}/history` | `listStatusHistory` | As the feed. Capability `ticket.history`; masked by `audit.requester_names`. |
| PATCH | `/api/v1/admin/settings` | see [[settings]] | Writes the retention (step-up) and mask (session) settings. |

(src: docs/api/openapi.yaml#listAdminAudit) (src: docs/api/openapi.yaml#listTicketAudit) (src: docs/api/openapi.yaml#listStatusHistory) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: backend/internal/domain/capability/table.go#table)

Admin view query parameters: `limit`, `offset`, `entity_type`, `action`, `exclude_action` (repeatable), `q`, `actor_id`, `via`, `credential_id`, `from`, `to`. Response: `entries` (each `id`, `entity_type`, `entity_id`, `action`, `actor_id`, `actor_name`, `actor_masked` only when true, `created_at`, `before`, `after`, `names`, `via`, `credential_kind`, `credential_id`; `before`, `after`, `names` and the provenance fields are omitted when empty), `total`, `total_capped`, `details_searched`, `details_skipped_reason` (omitted when empty), `has_more`. (src: backend/internal/server/handler_admin_audit.go#adminAuditListResponse)

Error codes in `handleListAdminAudit`: `400 invalid_limit`, `400 invalid_offset`, `400 date_range_too_long`, `400 invalid_date_range`, `400 bad_request`; a store error goes to `handleError`. The root chain's origin guard adds `403 origin_not_allowed` for a request carrying an `Origin` the policy does not allow (a GET included), before authentication. The router adds `401`/`403` (`insufficient_scope` for a key without `audit:read`). See [[error-codes]].

### MCP tools

None. No MCP tool reads the audit log; the capability table records "no MCP tool" for each audit capability. (src: backend/internal/domain/capability/table.go#table)

### UI

- `/admin/audit`, `frontend/src/pages/admin/AdminAuditPage.tsx`, guarded by `requireAdmin`; nav entry "Audit Log". Filters: Entity type (a fixed list), Action, Actor (a search over `GET /admin/users`, at least 2 characters), From and To (local date-times sent as RFC 3339), Door, Credential (only from `?credential_id=`, set by "What this key did" and "What this client did"), Search, and "Hide replies and notes" (`exclude_action=reply_added&exclude_action=note_added`). 50 entries a page; Next follows `has_more`; a capped total shows as "10,000+". Under the filters it says "Pick a date range of up to 90 days to also search inside change details" when the server skipped the details. A masked actor shows as *Requester (name hidden)* with an eye-off icon. (src: frontend/src/pages/admin/AdminAuditPage.tsx#AdminAuditPage) (test: frontend/src/pages/admin/AdminAuditPage.test.tsx#"shows a capped total as n+")
- Provenance chips: `frontend/src/components/AuditProvenance.tsx` shows a door chip for `mcp`, `guest`, `system` and `cli` only, and a credential chip ("via API key", "via OAuth client", "via assistant"); a key's or client's chip links to its row. (src: frontend/src/components/AuditProvenance.tsx#AuditProvenance)
- `?credential_id=` that is not a UUID is dropped. (src: frontend/src/lib/auditSearch.ts#parseAuditSearch) (test: frontend/src/lib/auditSearch.test.ts#"drops one that is not, whatever else is in the address")
- Settings: Admin → System → Privacy (`/admin/settings/privacy`): `AuditLogSettingsSection` (the two staff toggles and Retention in days) and `PrivacyMaskSection` (the mask). Code map: [[fe-pages-admin]].

![Audit log table with filter fields above rows of ticket and account changes, each with its actor and time](../../assets/screenshots/16-admin-audit-log.png)

*Screen: audit log, signed in as Alex Rivera (admin), main seed. Shot 16-admin-audit-log.png, captured at 886631b18f9b.*

## Configuration

- [[settings-keys#audit_retention_days]]: integer, default unset (keep forever), cap 36,525, step-up.
- [[settings-keys#audit_mask_requester_names]]: `admin_log`, `ticket_log` or `everywhere`, default `everywhere`, session write.
- [[settings-keys#staff_can_view_ticket_change_history]]: boolean, default `false`; gates the diff in the ticket feed.
- [[settings-keys#staff_can_view_follow_audit]]: boolean, default `false`; gates follow entries in the ticket feed.
- Fixed in code: `TotalCap` 10,000; `DetailsSearchMaxDays` 90 and `DetailsSearchMaxSpan` 90 days plus one hour; `q` at most 200 characters; feed cap 500 per list; purge batch 5,000; first sweep after 2 minutes, then every 24 hours. (src: backend/internal/domain/audit/audit.go#DetailsSearchMaxSpan) (src: backend/internal/domain/ticket/service.go#ticketAuditCap) (src: backend/cmd/server/auditretention.go#auditRetentionFirstRun)

No environment variable changes this feature.

## Events and audit

The catalogue of action names, grouped by entity type. "Tx" is written in the change's transaction; "best effort" is written after it and only logged on failure.

| Entity type | Actions | Writer | Written |
|---|---|---|---|
| `ticket` | `created`, `assigned`, `unassigned`, `status_changed`, `reopened`, `priority_changed`, `sla_restarted`, `resolved`, `closed`, `classified`, `reply_added`, `note_added`, `followed`, `unfollowed`, `custom_field_changed` | ticket service; `custom_field_changed` by the custom-field service; migration `000053` (`unassigned`) | tx |
| `custom_field` | `custom_field_created`, `custom_field_renamed`, `custom_field_type_changed`, `custom_field_deactivated`, `custom_field_reactivated`, `custom_field_reordered`, `custom_field_max_length_changed`, `custom_field_option_added`, `custom_field_option_moved`, `custom_field_option_retired`, `custom_field_option_restored`, `custom_field_option_deleted`, `custom_field_attached`, `custom_field_attachment_changed`, `custom_field_detached` | custom-field service; `custom_field_detached` also by the three category-node deletes in SQL | tx |
| `user` | `api_keys_revoked`, `connections_revoked`, `account_unlock` | userstore lifecycle, connection service, password-reset store and the owner's factor changes (`connections_revoked`), `unlock` command; migration `000072` (`api_keys_revoked`) | tx |
| `user` | `passkey_removed`, `mfa_replaced`, `sessions_revoked_by_owner` | the owner's own factor changes in the userstore (`RemoveOwnPasskey`, `SetSessionMFA`, `EndRestrictedSessions`, and `EndOthersOnFirstFactor`, which the passkey store calls for a first passkey) | tx |
| `user` | `mfa_reset`, `passkey_removed_by_admin`, `passkey_clone_suspected`, `password_reset_by_admin`, `email_released`, `replaced_deleted_user`, `saml_relinked`, `password_reset_by_email`, `sessions_revoked_by_owner` | user service, password-reset service, `reset-factors` command (`mfa_reset`), sign-out-everywhere handler (`sessions_revoked_by_owner` with no details) | best effort |
| `api_key` | `api_key_issued`, `api_key_revoked` | `Server.auditAPIKey` | best effort |
| `oauth_client` | `oauth_client_created`, `oauth_client_deleted`, `oauth_client_secret_rotated` | authstore `*Audited` methods | tx |
| `webhook` | `webhook_created`, `webhook_updated`, `webhook_deleted`, `webhook_reapproved` | authstore `*Audited` methods | tx |
| `oauth_grant` | `connection_approved`, `connection_revoked` | connection service | tx |
| `oauth_connections` | `all_connections_revoked` | connection service | tx |
| `group` | `group_archived`, `group_restored`, `group_deleted` | `groupstore` `Update` and `Delete`, in their transaction (the entry names the group and, for an archive, the active flag) | tx |
| `category` | `category_archived`, `category_restored`, `category_deleted` | `categorystore` `UpdateCategory` and `DeleteCategory`, in their transaction; `cti_path` and `active` | tx |
| `type` | `type_archived`, `type_restored`, `type_deleted` | `categorystore` `UpdateType` and `DeleteType`, in their transaction | tx |
| `item` | `item_archived`, `item_restored`, `item_deleted` | `categorystore` `UpdateItem` and `DeleteItem`, in their transaction | tx |
| `setting` | `saml_cert_generated`, `saml_cert_regenerated`, `site_icon_uploaded`, `site_icon_background_changed`, `site_icon_removed` | adminstore, siteiconstore | tx |
| `setting` | `audit_mask_changed` | `Server.auditMaskChange` | best effort |
| `email_template` | `email_template_saved`, `email_template_reverted` | emailtemplatestore | tx |
| `email_template` | `email_template_test_sent` | email-template handler | best effort |
| `secrets` | `secrets_rotated`, `secrets_key_adopted`, `secrets_unsealed`, `secrets_sealed` | `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets` (`atreststore`, `cli`); `secrets_sealed` by the server start (`system`) | tx |

(src: backend/internal/domain/ticket/service.go#auditEntry) (src: backend/internal/domain/ticket/followers.go#AuditActionFollowed) (src: backend/internal/domain/customfield/audit.go#ActionValueChanged) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/domain/user/service.go#Service.writeAuditEntry) (src: backend/internal/database/userstore/factor_change.go#writeAudit) (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor) (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) (src: backend/internal/server/credentials_audit.go#auditActionWebhookReapproved) (src: backend/internal/domain/connection/entries.go#ActionAllRevoked) (src: backend/internal/server/handler_admin_sso.go#auditActionSAMLCertRegenerated) (src: backend/internal/server/handler_site_icon.go#auditSiteIconRemoved) (src: backend/internal/server/handler_admin_email_templates.go#emailTemplateEntityID)

What the entries carry, by group (keys outside `shownKeys` are written but never shown):

- Most ticket entries carry `ticketMap`: `id`, `status_id`, `priority`, `subject` (subject never shown), plus what the action adds: `follow_up_of` on a follow-up's `created`; the assignee ids on routing. `reply_added`, `note_added`, `followed`, `unfollowed`, `custom_field_changed`, `sla_restarted` and the bulk `unassigned` (written for a departing user; entries from earlier group deletes remain) carry only their own keys: `reply_id` and `internal` on `reply_added`/`note_added`; `field_def_id`, `field_name`, `value_set` on `custom_field_changed` (never the value); `sla_record_id`, `sla_policy_id` and `previous_sla_record_id` on `sla_restarted`; only `assignee_user_id` or `assignee_group_id` on the bulk `unassigned`. Details in [[ticket-lifecycle]] and [[followers-and-activity]]. (src: backend/internal/domain/ticket/service.go#ticketMap) (src: backend/internal/domain/customfield/audit.go#entriesForValueChange) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_ReplyEntryShowsIdAndFlagButNeverText)
- `api_key_*`: `owner_user_id`, `on_behalf`, `scopes` (comma-joined), `expires_at`; never the name. (src: backend/internal/server/handler_admin_credentials.go#Server.auditAPIKey)
- The owner's own factor changes: `passkey_removed` carries `passkey_id`, `sessions_ended`, `caller_restricted` and `enrolment_required`; `mfa_replaced` carries `sessions_ended`; the transactional `sessions_revoked_by_owner` carries `scope` (`first_factor`, `other` or `restricted`), `count` and `caller_ended`; scopes `first_factor` and `restricted` are written only when at least one session ended, scope `other` whenever the owner asked to sign out their other sessions with a passkey removal or a TOTP replacement. Apart from the removed key's id and the scope word, all are counts and flags; no session id and nothing a session proved is written. Details in [[mfa-totp]] and [[passkeys]]. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) (test: backend/internal/domain/audit/audit_factor_change_test.go#TestRedact_FactorChangeKeysAreShown)
- Connection entries: `client_name`, `redirect_host`, `redirect_kind`, `scopes`, `owner_user_id`, and `connection_reason` on revocations; `connections_revoked` counts. Details in [[mcp-connections]]. (src: backend/internal/domain/connection/entries.go#grantState)
- `secrets_*`: the entity is `secrets` with the nil UUID as its id (the instance has no row). The `after` holds counts and location names (`rotated`, `sealed`, `unreadable`, `locations`, `discarded`, `unsealed`), never a value. None of those keys is on the allow-list, so the admin view shows the entry with no `before` or `after` ([[data-audit]]). (src: backend/internal/database/atreststore/ops.go#recordVia) (src: backend/internal/domain/audit/audit.go#Redact)
- Settings entries use entity ids derived as `uuid.NewSHA1(NameSpaceOID, "setting:"+key)`; email templates use `"email_template:"+name`. (src: backend/internal/server/handler_admin_audit.go#settingEntityID) (src: backend/internal/server/handler_admin_email_templates.go#emailTemplateEntityID)

Not audited, among others: any settings change other than the mask (so a change to `audit_retention_days` writes no entry), token refreshes, connection expiry and cleanup, client registration. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (spec: DESIGN.md, section "MCP connections: OAuth authorization code with PKCE (1.3.0) > Audit")

The retention sweep writes no audit entry; it logs `purged expired audit entries` with the count when it deleted rows, and a warning on failure. Events: the audit log raises no outbox event ([[events-and-outbox]]).

## Security notes

- The allow-list is the protection against personal and regulated data in the view: free text such as a ticket subject is left out, and adding a key to `shownKeys` is a decision that its values never carry such data. A search looks only at shown keys, so it cannot confirm a hidden value. See [[adr-0026-audit-access-retention-provenance]].
- The mask is display only: `actor_id` stays on every entry, the names are in `users`, and an administrator can look a masked actor up. It is not an access control. (spec: DESIGN.md, section "Admin-Wide Audit View")
- `audit_retention_days` is step-up because shortening it destroys evidence; a change to it is not itself audited (see Open questions).
- Append-only is a rule of the code, not of the database: a role with UPDATE or DELETE on `audit_log` can change the trail unseen ([[data-audit#Security notes]]).
- Best-effort entries can be lost on a crash between the change and the write; the reasoning is in [[adr-0005-account-audit-best-effort]]. Transactional entries follow [[adr-0003-atomic-takes-audit-store]].
- `credential_id` is a row id, not a secret; the admin view sends it, the ticket feed does not.
- Threats and trust boundaries: [[threat-model]].

## Tests that pin it

- `backend/internal/domain/audit/audit_redact_test.go#TestRedact_FreeTextAndUndecidedFieldsAreLeftOut`: free text and unknown keys are dropped.
- `backend/internal/domain/audit/audit_allowlist_internal_test.go#TestShownKeys_NoneLooksLikeASecret`: no shown key trips the deny-list.
- `backend/internal/domain/audit/audit_searchable_test.go#TestSearchableKeys_EveryKeyIsShownByRedact`: every searched key is shown.
- `backend/internal/domain/audit/details_search_test.go#TestDetailsSearchMaxSpan_IsNinetyDaysAndAnHour`: the span constant.
- `backend/internal/server/handler_admin_audit_adminonly_test.go#TestAdminAudit_RefusesStaffOnEveryCredential`: staff get 403 on every credential.
- `backend/internal/server/handler_admin_audit_hardening_test.go#TestAudit_RequesterNameMasking`: each mask value in each view.
- `backend/internal/server/handler_admin_audit_search_test.go#TestAdminAudit_QDoesNotFindAMaskedRequesterByName`: the search respects the mask.
- `backend/internal/server/handler_admin_audit_details_range_test.go#TestAdminAudit_ChangeDetailsAreSearchedOnlyInsideADateRange`: the range rule and the response flags.
- `backend/internal/server/handler_admin_audit_total_cap_test.go#TestAdminAudit_TotalCapBoundary`: the count cap and `has_more`.
- `backend/internal/server/handler_audit_provenance_test.go#TestAdminAudit_ViaAndCredentialNarrowTogether`: the provenance filters.
- `backend/internal/database/auditstore/provenance_test.go#TestAuditInsertsNameProvenance`: four SQL inserts, each naming the provenance columns.
- `backend/cmd/server/auditretention_test.go#TestRunAuditRetention_ThenKeepsSweepingOnTheTicker`: the sweep keeps running.
- `backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_DeletesInBatchesAndReportsTheTotal`: batched purge.
- `frontend/src/pages/admin/AdminAuditPage.test.tsx#"enables Next from has_more, not from the count"`: the page pages on `has_more`.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with operationId and capability cell
- [x] C3 MCP twins listed (none)
- [x] C4 settings keys linked; no environment variable
- [x] C5 rules and edge cases numbered and cited
- [x] C6 audit actions listed (81 names, 15 entity types)
- [x] C7 UI pages and components named
- [x] C8 pinning tests named
- [x] C9 related ADRs linked (0003, 0005, 0026)
- [x] C10 open questions flagged
- [x] C11 facts stated here
- [ ] Feature-specific: build `audit.Redact` with the 103-key allow-list and the deny-list, and prove it with the `audit` package tests (they need no database).
- [ ] Feature-specific: build the admin view so the tests in `handler_admin_audit*_test.go` and `handler_audit_*_test.go` pass.
- [ ] Feature-specific: build the sweep so `auditretention_test.go` and `purge_test.go` pass.

## Open questions

> [!question] DESIGN ("Names in the diff") says only `status_id` and `assignee_user_id` are resolved and that category, type and item ids are "neither written to audit entries nor allow-listed", but the same paragraph mentions a query per category, type and item table. The code allow-lists and resolves `category_id`, `type_id`, `item_id` (written by `classified`) and `follower_user_id` as well. The OpenAPI description of `listAdminAudit` still says "each status and assignee id". Which text is meant to be current?

> [!question] The `audit.Store` interface comment says implementations "must not return errors for individual entry failures — log and continue". `auditstore.Store.Create` returns the insert's error, and the transactional writers depend on that to roll back. The comment looks stale.

> [!question] A change to `audit_retention_days` writes no audit entry, though DESIGN calls shortening it "the one setting that destroys evidence". Only `audit_mask_changed` is written by the settings handler. Is an entry intended?

> [!question] The Audit Log page's Entity type list offers `group`, `category`, `type` and `item` (1.3.0), and `sla_policy`, which no writer uses; it omits `setting`, `api_key`, `email_template` and `secrets`, which writers do use. The filter still accepts any typed value through the API, but the page offers only the list.

> [!question] `account_unlock` writes five keys that are not allow-listed; two of them show as `[redacted]` because their names contain "password", which reads as a secret change rather than a flag. Is that the intended display?
