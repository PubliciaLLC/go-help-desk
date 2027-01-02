---
title: "ADR-0026: The audit log is for administrators only, shown through an allow-list, kept forever by default, and stamped with its door by the store"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: e9ac1582208350309efc3f4e4e926283bb2b7b6c
reviewed_by: ""
code_sources:
  - backend/internal/domain/audit/audit.go
  - backend/internal/domain/audit/provenance.go
  - backend/internal/database/auditstore/auditstore.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/auth/scope.go
  - backend/cmd/server/auditretention.go
  - backend/cmd/server/main.go
  - backend/internal/server/routes.go
design_sections:
  - "Admin-Wide Audit View"
  - "MCP hardening (1.3.0)"
migrations:
  - "000075"
  - "000090"
openapi_tags:
  - "Audit"
aliases: [ADR-0026, audit access, audit retention, audit provenance]
---
# ADR-0026: The audit log is for administrators only, shown through an allow-list, kept forever by default, and stamped with its door by the store

- **Decision status:** Proposed
- **Date:** 2026-11-03 for the access rule (DESIGN: "Erik, 2026-11-03"); provenance shipped in 1.3.0 with migration 000075; the date of the retention default is not recorded
- **Decided by:** Erik, the owner, for the access rule (DESIGN, section "Admin-Wide Audit View"); not recorded for the retention default (the default is "deliberate" in DESIGN and names no decider) and for the provenance rule

## Context

The audit log records every change, and its before and after values can hold personal data, regulated data or secrets. DESIGN says the admin-wide view is built not to display PII or data under FERPA, HIPAA, SOX or PCI-DSS. Staff see the history of tickets they can see, but not the whole log. (spec: DESIGN.md, section "Admin-Wide Audit View")

During the 1.3.0 betas the admin-wide view was open to staff, narrowed to ticket entries in their scope. The owner ruled that staff should not have it, and the narrowing and its SQL were removed. (spec: DESIGN.md, section "Admin-Wide Audit View")

Retention is the other question. A default period would delete the first year of history on any instance older than that, a day after an upgrade, from a setting the operator never touched. An audit log cannot be rebuilt. (spec: DESIGN.md, section "Admin-Wide Audit View")

Provenance is the third question. An entry should say which door made the change, and a writer should not be able to forget to say it. (spec: DESIGN.md, section "MCP hardening (1.3.0)")

## Decision

**Access.** `GET /api/v1/admin/audit` is administrators only, under the admin router, for every credential. A machine credential also needs the `audit:read` scope. No staff role holds that scope, and `WithinRole` refuses it for a key owned by a staff account. The admin router refuses the staff role whatever the credential. Staff read the history of a ticket they can see through `tickets:read`, on the ticket's own audit route. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/domain/auth/scope.go#WithinRole)

**Allow-list.** Every before and after diff passes through `audit.Redact`, which keeps only keys on an allow-list. Free text, nested values and any field not on the list are left out, not shown as a placeholder. A key whose name looks like a secret is shown as `[redacted]`, so a rotated secret still appears as a change. (src: backend/internal/domain/audit/audit.go#Redact)

**Retention.** Retention is opt-in. The `audit_retention_days` setting is a step-up setting. Unset, zero, negative or unreadable means keep forever. The settings endpoint refuses a value above 36,525 days, and the reader clamps a stored value above that to 36,525. When a window is set, the sweep runs two minutes after start and then every 24 hours. Each run hard-deletes older rows in batches of 5,000, oldest first, with `FOR UPDATE SKIP LOCKED`. A shutdown stops the sweep between batches. There is no archive table. (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays) (src: backend/internal/domain/admin/settings.go#AuditRetentionMaxDays) (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (src: backend/cmd/server/auditretention.go#runAuditRetention)

**Provenance.** Each audit entry names the door it came through (`via`) and, for an API key, an OAuth client or an MCP connection token, the credential kind (`api_key`, `oauth_client` or `oauth_token`) and the credential id. The six doors are web, api, mcp, guest, system and cli. The `cli` door is set by the server-console commands. The store fills these from the request's provenance in the context when the entry does not name its own `via`. An entry with no provenance is stored with nulls. It is never stored as `system`. A value outside the closed sets is stored as null, not refused. (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull) The scheduler sets `system` on the context it creates for its own work, so `system` is a value that only the scheduler's roots carry. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (src: backend/internal/domain/audit/provenance.go#Provenance) (src: backend/internal/domain/audit/provenance.go#WithProvenance) (src: backend/cmd/server/main.go#schedulerContext)

## Alternatives rejected

- Showing the admin-wide log to staff, which was open in the 1.3.0 betas and was removed. (spec: DESIGN.md, section "Admin-Wide Audit View")
- A placeholder for a hidden subject. A placeholder on both sides of a diff reads as an edit that never happened. (src: backend/internal/domain/audit/audit.go#Redact)
- A default retention period, including the 365-day figure. (spec: DESIGN.md, section "Admin-Wide Audit View")
- An archive table before a hard delete. Inferred, not recorded as considered: DESIGN states that the sweep "hard-deletes anything older, with no archive table" and does not give a reason.
- Recording a missing provenance as `system`. "System" would be a claim nobody made. (src: backend/internal/domain/audit/provenance.go#WithProvenance)

## Since then

- A spent sign-in budget is audited on the account (#732). When the sign-in budget for an address is spent and the address matches an account, the server writes a `login_throttled` entry on that account, in the background, with `count` and `window_seconds`. The allow-list holds `window_seconds` as `windowseconds`, because keys are compared lower-cased with every non-letter and non-digit removed. The free-text search looks the key up as written, `window_seconds`. Each failed sign-in is logged, not audited. An address with no account is never audited. (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/domain/audit/audit.go#normaliseKey) (src: backend/internal/domain/audit/search.go#searchSpellings) (test: backend/internal/domain/audit/audit_allowlist_internal_test.go#TestRedact_LoginThrottleKeysAreShown) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent)
- **New entries join the allow-list one key at a time (#737, #748).** The decision still holds: a key is shown only because `shownKeys` names it. A role change shows the role before and after and two counts of copy rows whose tier moved with it (`ccgrantswidened`, `ccgrantsnarrowed`). A copy row's entries show its ids, how and by whom it was added and its flags and tier, and never its address. Archiving, restoring or deleting a group or a category, type or item shows the node's name and path (`groupname`, `ctipath`), which is text an administrator wrote and not ticket content, so it is shown for every entity type and no other writer may reuse those key names. (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/internal/domain/audit/audit_allowlist_internal_test.go#TestShownKeys_NoneLooksLikeASecret)
- **A statement that writes its own audit rows takes the same provenance.** The category-node deletes write their audit entries in the SQL statement itself, so they read the door and credential from the context through `ProvenanceFromContext` instead of the store's `Create`. (src: backend/internal/database/auditstore/auditstore.go#ProvenanceFromContext) (test: backend/internal/database/categorystore/provenance_test.go#TestAuditProvenance_CategoryNodeDeleteRecordsIt)
- **More keys joined the allow-list (#603, #697, #818, #819).** The decision stands: each key is shown only because `shownKeys` names it, and each is a flag, an enum word, an id or text an administrator wrote, never ticket content or an address. Since the last pin they are `domainexempt` (whether an administrator is exempt from the allowed-domain list, on `user.domain_exemption_changed` and on a demotion that dropped it), `staffonly`, `lockedonceresolved` and `requiredtoresolve` (the three custom-field rules), `messagelayouts` (a webhook's chat layouts as one text of event and field names), `oidcsubjectchanged` (the OIDC twin of `samlsubjectchanged`, for `oidc_linked` and for `sso_binding_cleared`), `emailreleasereason` (a fixed vocabulary) and `localproof` (a SAML relink the administrator confirmed with their help desk password). The matching spellings were added to the free-text search's list, so the audit page can search inside them. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/audit/search.go#searchSpellings) (test: backend/internal/domain/audit/audit_allowlist_internal_test.go#TestShownKeys_NoneLooksLikeASecret)
- **A group assignee is shown by name (#598).** The two audit views, the ticket Activity feed and the admin Audit Log, resolve `assignee_group_id` to the group's current name, archived groups included, with one query per page. The name is given only to a viewer who may read groups: a signed-in person always, an API key or OAuth client only with `groups:read`, because a name says more than an id. Resolution runs on the diff after `audit.Redact`, so a diff the viewer is not shown yields no names. A group deleted since keeps its bare id. (src: backend/internal/server/audit_names.go#mayReadGroups) (src: backend/internal/server/audit_names.go#auditNameFields) (test: backend/internal/server/handler_audit_names_group_test.go#TestAuditNames_GroupAssigneeResolves) (test: backend/internal/server/handler_audit_names_group_test.go#TestAuditNames_GroupNamesFollowGroupsRead)
- **A migration writes audit rows with no provenance.** Migration 000090 (addresses are lower case, held by the CHECK `users_email_lower`, so the existing unique constraint on `users.email` ignores case) retires a deleted account that shares an address with another row and writes an `email_released` entry for it, with `replaced_by_user_id` and `email_release_reason` `upgrade_case_twin` in `after`. The statement names no door, so `via`, `credential_kind` and `credential_id` stay null, as for any write whose context carries none. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:49)
- **The `credentials` scope comment was corrected (S-31, S-14).** An administrator's credential alone can hold `credentials:*`. With `credentials:write` it can revoke the one API key it authenticated with, and an administrator's key can revoke itself without the scope; it can create no API key and no OAuth client. This does not change who reads the audit log. (src: backend/internal/domain/auth/scope.go#ResourceCredentials)

#888 (1.3.0 beta): an entry also carries the role its actor held when it was written, and the role of each person its diff names. The database stamps new entries at insert. Entries written before migration 000098 are not backfilled: they read the role from a snapshot of the roles taken when the migration ran, through one SQL function, `audit_role_read` (owner decision 2027-01-01: no background fill). The snapshot is kept, so a later role change does not reach an old entry. A role change writes no audit row beyond its own entry. The door and credential are unchanged. The masked views read these stamps through `audit_role_read`: the admin log, the ticket feed, the status timeline, the names inside a change and the search.

## Consequences

- Staff cannot see the whole log. A staff-owned key cannot carry `audit:read`, and the admin router refuses a staff-role credential in any case.
- The allow-list does not make the log secret from people who can read the database. DESIGN says the requester-name mask is applied when an entry is served, not when it is stored, and that anyone with direct database access can read every name. (spec: DESIGN.md, section "Admin-Wide Audit View")
- With retention off, the audit table grows without limit. An operator who wants a window must set one, and the sweep deletes what it deletes.
- Provenance is null on rows written before migration 000075, and on any write whose context carries none.
- The admin-wide view also sends `credential_id`, the key's or client's row id, which is not a secret. DESIGN describes this and the page's filters. (spec: DESIGN.md, section "Admin-Wide Audit View")

## Tests that pin it

- (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_FreeTextAndUndecidedFieldsAreLeftOut): free text and undecided fields are left out of a diff.
- (test: backend/cmd/server/auditretention_test.go#TestRunAuditRetention_NeverPurgesWhenRetentionIsForever): with retention set to forever, the sweep deletes nothing.
- (test: backend/internal/domain/audit/provenance_test.go#TestProvenance_ContextRoundTrip): provenance survives the context round trip the store reads.
- (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext): the store fills `via` and the credential from the context.
- (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_NoneIsNull): an entry with no provenance is stored with nulls.
- (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_ConstantsMatchTheMigration): the Go constants match the migration's CHECK constraints.
- (test: backend/internal/database/migration_000075_audit_provenance_test.go#TestMigration075_AuditProvenance): migration 000075 creates the provenance columns, their CHECK constraints and the `credential_id` index on a test database.
- (test: backend/internal/server/handler_admin_audit_adminonly_test.go#TestAdminAudit_RefusesStaffOnEveryCredential): a staff account gets 403 on the admin audit route with every credential.
- (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAdminAudit_MachineCredentialsNeedAuditRead): a machine credential needs `audit:read`.
- (test: backend/internal/server/handler_admin_audit_hardening_test.go#TestAuditSettings_Validation): the settings endpoint refuses a retention above 36,525 days.
- (test: backend/internal/server/parity_gaps_test.go#TestParityMatrix_TheAuditMaskIsSeen): the requester-name mask (`audit_mask_requester_names`) changes what the ticket's own logs and the admin log show, per profile, for staff and administrators.

## Do not "fix"

- Do not grant staff the admin-wide audit view, or `audit:read` to a staff role, to make a staff report easier. The owner ruled against it.
- Do not add a default retention period, including 365 days. The first sweep would delete history the operator did not choose to lose.
- Do not add an archive table to the retention sweep. The rule is a hard delete.
- Do not write `system` for an entry with no provenance, and do not add a fallback that guesses it.
- Do not let a diff key through `audit.Redact` without an explicit allow-list entry.

## What would reverse it

A new ADR that supersedes this one. Either a new owner ruling on who may read the log, or a new retention rule with its own migration and upgrade note. The access rule is recorded in DESIGN as an owner decision (Erik, 2026-11-03), so changing it needs the owner. The retention default has no recorded decider. DESIGN calls it deliberate and names nobody, so changing it needs a decision that DESIGN does not yet record; this ADR does not settle who makes it.

## Sources

- (spec: DESIGN.md, section "Admin-Wide Audit View")
- (spec: DESIGN.md, section "MCP hardening (1.3.0)")
- (src: backend/internal/domain/audit/audit.go#Redact)
- (src: backend/internal/domain/audit/provenance.go#Provenance)
- (src: backend/internal/database/auditstore/auditstore.go#Store.Create)
- (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan)
- (src: backend/cmd/server/auditretention.go#runAuditRetention)
- (src: backend/internal/domain/admin/service.go#Service.AuditRetentionDays)
- (src: backend/internal/domain/auth/scope.go#WithinRole)
