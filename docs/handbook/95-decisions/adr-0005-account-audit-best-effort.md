---
title: "ADR-0005: Account-recovery audit entries are written after the change, best effort and detached"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/service.go
  - backend/internal/domain/passwordreset/service.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/database/userstore/userstore.go
design_sections:
  - Passkeys (WebAuthn)
  - Credential Scopes
  - Forgot password (#451)
migrations: ["000090"]
openapi_tags: []
aliases: [ADR-0005, account audit best effort]
---
# ADR-0005: Account-recovery audit entries are written after the change, best effort and detached

- **Decision status:** Proposed
- **Date:** 2026-09-28 (the decision first appears in source in commit c575c4ed, "Write an audit entry when a second factor is cleared or a password is admin-reset (#306) (#320)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. The `.claude/CLAUDE.md` bullet that records it cites #306 and gives the reasoning, but names no owner ruling.

## Context

Some changes to an account change how a person signs in: an administrator resets their second factor, an administrator sets their password, an administrator removes one of their passkeys, a person removes one of their own passkeys, and a password is reset by a mailed link. Each of these writes an audit entry on the account. The question is whether that entry is written in the same database transaction as the change, as `ticket.Atomic` does for ticket changes (ADR-0003).

The recorded answer is no. The entry is "visibility, not control": whoever can clear a factor or reset a password already holds that capability, so the entry does not gate anything. Failing a reset because a log write failed is the wrong trade. The `audit.Store` contract is to log and continue. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions"). The same reasoning appears in the code comment on `Service.ResetMFA`, which cites #306, and in the passkey and password-reset comments. (src: backend/internal/domain/user/service.go#Service.ResetMFA)

The caller's own context is a second risk. Pgx reports `context canceled` after an autocommit write has already landed, so a caller who hangs up could both suppress the entry and receive a `500` for a change that happened. The code therefore detaches the write from the request. That reasoning is written in the comment on `Service.ResetMFA`, and `Service.AdminResetPassword` follows the same shape. (src: backend/internal/domain/user/service.go#Service.ResetMFA)

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[saml-admin-relink]] for the administrator relink of a new SAML NameID.

## Decision

An account-recovery change commits first. Its audit entry is then written in a separate step, on a context detached from the request with `context.WithoutCancel`. If that write fails, the failure is logged and the change stands. The change is not rolled back and not retried. The owner's own factor changes (passkey self-removal, TOTP replacement, the first-factor and cleanup session endings) write their entries in the change's own transaction (see below). (src: backend/internal/domain/user/service.go#Service.writeAuditEntry)

The detached write covers these entries:

- `mfa_reset`, from `Service.ResetMFA`. The server console's `reset-factors` command writes the same action itself, with no actor and `source: cli`, after `ClearFactors` returns; a failed write is logged and the command still succeeds. (src: backend/cmd/server/resetfactors.go#resetFactors)
- `password_reset_by_admin`, from `Service.AdminResetPassword` (and `Service.AdminSetPassword`, which calls it).
- `passkey_removed_by_admin`, from `Service.AdminRemovePasskey`.
- `passkey_clone_suspected`, from `Service.RecordPasskeyCloneSuspected`, with no actor.
- `email_released` and `replaced_deleted_user`, from `Service.releaseAudit`, written when a new account takes over a deleted account's address. (src: backend/internal/domain/user/service.go#Service.releaseAudit)
- The single-sign-on link entries, written by `Service.writeLinkAudit` on a context detached with `context.WithoutCancel`: `saml_linked` or `oidc_linked` when a first sign-in binds a subject to a local account, and `saml_relinked` when a SAML account is relinked to a new NameID. The actor is the account itself; the entry holds the flag `saml_subject_changed` or `oidc_subject_changed`, never the subject or the address. `Service.upsertSAMLOnce`, `Service.linkLocalAccount` and `Service.upsertOIDCOnce` call it. (src: backend/internal/domain/user/federation.go#Service.writeLinkAudit) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce)
- `saml_relink_prompted`, from `Service.writeRelinkPromptAudit`, when a SAML sign-in under a new NameID reaches an administrator who has a password: nothing is linked and nobody is signed in, so the entry has no actor and no flags. (src: backend/internal/domain/user/federation.go#Service.writeRelinkPromptAudit)
- `saml_relinked` with `local_proof: true`, from `Service.ConfirmSAMLRelink`, after the administrator confirms the new NameID with their password. (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink)
- `sso_binding_cleared`, from `Service.ClearSSOBinding`, after the store has cleared the subjects: the actor is the administrator, the entry holds a flag for each provider that was bound, and nothing is written when nothing was bound. (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding)
- `password_reset_by_email`, from `Service.Reset` in the password-reset domain, through its own `Service.writeAudit`, with no actor (nobody was signed in). `Reset` detaches the context with `context.WithoutCancel` before it redeems the link, and returns the spent link's account and the address the reset proves, which the copy-recipient conversion uses. (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit)
- The per-key entries `api_key_issued` and `api_key_revoked`, written by `Server.auditAPIKey` through `Server.writeAudit`. Both the administrator's route and the owner's own routes (`handleDeleteMyAPIKey`) write `api_key_revoked` this way. (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit) (src: backend/internal/server/handler_me_apikeys.go#Server.handleDeleteMyAPIKey)
- `sessions_revoked_by_owner`, written by the self-service session revoke through `Server.writeAudit`. (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions)

`Server.writeAudit` is the server's best-effort, detached write. The key paths use it, and so do the audit-mask change, the owner's session revoke and the email template test send, which are not all account-recovery entries; the list above is the account-recovery subset that this decision covers.

The passkey self-removal is not detached. `Store.RemoveOwnPasskey` writes `passkey_removed`, with the user as actor, and `sessions_revoked_by_owner` when the sign-out-others box is set, through `writeAudit` on the transaction that does the removal. An audit failure there undoes the removal. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey) `SetSessionMFA` writes `mfa_replaced`, and `SetSessionMFA`, `EndOthersOnFirstFactor` and `EndRestrictedSessions` write `sessions_revoked_by_owner` (scope `other`, `first_factor` or `restricted`) the same way. Only the self-service session revoke (`handleRevokeMySessions`) writes `sessions_revoked_by_owner` detached. (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor) (src: backend/internal/database/userstore/factor_change.go#Store.EndRestrictedSessions) `Service.RemoveOwnPasskey` detaches the context and returns the store's result; it writes nothing itself. (src: backend/internal/domain/user/service.go#Service.RemoveOwnPasskey)

The domain-exemption entry is not detached either. `Store.SetDomainExemption` writes `user.domain_exemption_changed` (actor, account, `domain_exempt` before and after) in the same transaction as the flag, so an entry the database refuses undoes the flag; `Service.SetDomainExemption` only detaches the context. A demotion that drops the exemption says so inside the `user.role_changed` entry (`domain_exempt` before and after) instead of writing a second entry. (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption) (src: backend/internal/domain/user/federation.go#Service.SetDomainExemption)

Migration 000090 writes `email_released` entries for the deleted accounts it retires (no actor, the reason `upgrade_case_twin`) inside the migration, so those entries commit with the change that retires the addresses. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:49)

The role change entry is not detached either. `Store.SetRoleUnlessLastAdmin` writes `user.role_changed` (actor, account, role before and after, and how many of the account's copy rows changed tier) after the role statement and inside the same `lifecycleWrite` transaction, so a role change whose entry cannot be written is undone. (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged)

The entries that describe a bulk end of credentials are not detached. `api_keys_revoked` and `connections_revoked` are written inside the same transaction as the change they describe, by the store. If either entry cannot be written, the whole change is undone. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) This covers the administrator's password reset with "also revoke API keys": when `revokeKeys` is set, `Store.AdminSetPassword` passes a sweep that deletes the account's keys into `lifecycleWrite` as a step after the password statement, so the key deletion and its `api_keys_revoked` entry commit together. The same transaction ends the account's MCP connections and writes `connections_revoked`, so a reset of a factor or a password, an administrator's passkey removal and an emailed-link reset each have two audit writes: the transactional connection entry inside the change and the detached entry after it (`mfa_reset` or `password_reset_by_admin`, `passkey_removed_by_admin` or `password_reset_by_email`). (src: backend/internal/database/userstore/userstore.go#Store.AdminSetPassword) (src: backend/internal/domain/user/service.go#Service.ResetMFA)

## Consequences

- A failed `connections_revoked` entry undoes the change, for each of the account lifecycle operations including the password reset and the MFA reset (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_AuditFailureUndoesTheChange). No test makes the `api_keys_revoked` insert fail on its own; that half rests on the code, on `TestAdminPasswordReset_AKeyRevocationThatFailsChangesNothing` (a failing key revocation) and on DESIGN.
- A change can land without its audit entry. The entry is lost if the process fails between the two writes, or if the write itself fails and is only logged. This is the accepted risk. It is recorded in [[accepted-risks]] as AR-43. It is a visibility gap, not a control gap.
- The detached write is a second guarantee: hanging up after the change cannot suppress the entry, and a change that landed cannot be reported as a failure.
- The exception is wider than the `.claude/CLAUDE.md` bullet says. The bullet names only `writeAuditEntry` for `ResetMFA` and `AdminSetPassword`. The code also detaches the passkey, password-reset-by-email and per-key entries listed above. See the question below.
- The bulk credential-end entries, the role change entry and the passkey self-removal entry are the opposite case. They are part of the change, so an audit failure undoes the change. A rebuilder who treats every account entry as best effort would break that rule.

> [!question] `.claude/CLAUDE.md` calls this "the one exception to the `ticket.Atomic` rule", and DESIGN's passkey and password-reset sections describe the same best-effort shape for other entries. The code detaches the entries listed in the Decision, and most of them are not named in the bullet. Should the bullet name them all? This ADR records what the code does and does not decide the wording.

DESIGN and the code agree on the revoke-on-reset entry at 075d1109. DESIGN, "Credential Scopes", now says `api_keys_revoked` is written in the reset's own transaction and that a revoke that fails undoes the reset, with the whole reset detached from the request. At the earlier pin this ADR carried a question saying DESIGN called the entry best effort and detached; that disagreement no longer exists, so the question is closed here and not repeated. (spec: DESIGN.md, section "Credential Scopes") (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)

## Since then

`Store.lifecycleWrite` runs its transaction under `dbretry.Do`. A transaction that Postgres aborts for a deadlock or a serialization conflict is run again from the start, up to three attempts in all (`dbretry.Attempts`), and it changed nothing the first time. The transactional rule is unchanged: a failed `api_keys_revoked` or `connections_revoked` write still undoes the change, and the detached write for the other entries is still not retried. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) (src: backend/internal/database/dbretry/dbretry.go#Attempts)

## Alternatives rejected

1. Writing the audit entry in the change's transaction, the `ticket.Atomic` shape (ADR-0003). Rejected because a failed log write would fail a reset that the actor is entitled to make. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
2. Using the caller's context for the write. Rejected because a caller who disconnects could suppress the entry, or receive a false `500` for a change that committed. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")

## Code that enforces it

- `Service.writeAuditEntry`: records the entry if an audit store is set, and logs and swallows an error. (src: backend/internal/domain/user/service.go#Service.writeAuditEntry)
- `Service.ResetMFA`: detaches the context, clears factors and ends sessions in the store, then writes `mfa_reset`. (src: backend/internal/domain/user/service.go#Service.ResetMFA)
- `Service.AdminResetPassword`: detaches the context, checks the password, stores the hash, then writes `password_reset_by_admin`. (src: backend/internal/domain/user/service.go#Service.AdminResetPassword)
- `Service.AdminRemovePasskey`: detaches the context, removes the passkey, then writes `passkey_removed_by_admin` after the removal. (src: backend/internal/domain/user/service.go#Service.AdminRemovePasskey)
- `Store.RemoveOwnPasskey`: writes `passkey_removed` (and `sessions_revoked_by_owner`) inside the removal's transaction, so the entry is not best effort. (src: backend/internal/database/userstore/factor_change.go#Store.RemoveOwnPasskey)
- `Service.RecordPasskeyCloneSuspected`: writes the clone entry on a detached context. (src: backend/internal/domain/user/service.go#Service.RecordPasskeyCloneSuspected)
- `Service.writeLinkAudit`, `Service.writeRelinkPromptAudit`, `Service.ConfirmSAMLRelink` and `Service.ClearSSOBinding`: the single-sign-on entries, written through `writeAuditEntry` on a detached context. (src: backend/internal/domain/user/federation.go#Service.writeLinkAudit)
- `Service.writeAudit` in the password-reset domain: the same best-effort shape for `password_reset_by_email`. (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit)
- `Server.writeAudit`: the server's best-effort, detached write. The key paths use it, and so do `auditMaskChange` in `handler_admin_audit.go`, `handleRevokeMySessions` in `handler_me_sessions.go` (`sessions_revoked_by_owner`) and `handleTestEmailTemplate` in `handler_admin_email_templates.go`. (src: backend/internal/server/handler_admin_credentials.go#Server.writeAudit)
- `Store.lifecycleWrite`: the transactional side. It writes `api_keys_revoked` and `connections_revoked` in the same transaction as the change, and the role change entry is written inside it by `Store.SetRoleUnlessLastAdmin`. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)

## Tests that pin it

- (test: backend/internal/domain/user/audit_test.go#TestResetMFA_AuditWriteFailureDoesNotFailTheReset): a failing audit write does not fail the reset.
- (test: backend/internal/server/handler_admin_users_audit_test.go#TestResetMFA_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected): the reset is audited after the caller hangs up.
- (test: backend/internal/server/handler_admin_users_audit_test.go#TestAdminSetPassword_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected): the same for the administrator's password set.
- (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_SucceedsAndIsAuditedEvenIfTheCallerHasDisconnected): the same for the administrator's passkey removal.
- (test: backend/internal/server/handler_apikey_audit_detached_test.go#TestAPIKeyAudit_IsWrittenEvenIfTheRequestWasCancelled): the per-key entry survives a cancelled request.
- (test: backend/internal/database/userstore/session_epoch_test.go#TestAdminPasswordReset_AKeyRevocationThatFailsChangesNothing): a key revocation that fails in the transaction undoes the password reset, which pins the transactional side.
- (test: backend/internal/database/userstore/session_epoch_test.go#TestAdminPasswordReset_RevokesKeysInItsTransaction): the key deletion and its entry commit with the reset.
- (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_AuditFailureUndoesTheChange): a refused `connections_revoked` entry undoes the role change, disable, delete, password reset, MFA reset and the other lifecycle operations.
- (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetDomainExemption_RolledBackWithItsEntry): an entry the database refuses undoes the domain exemption flag.
- (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_WritesOneEntryWithBeforeAndAfter): a role change writes one `user.role_changed` entry with the role before and after.

No test in this list pins the detached write for `password_reset_by_email`, `passkey_clone_suspected` or the single-sign-on entries (`saml_linked`, `oidc_linked`, `saml_relinked`, `saml_relink_prompted`, `sso_binding_cleared`); `TestSAMLSignIn_RelinkAndTombstoneAreAudited` (backend/internal/database/userstore/saml_signin_test.go) shows the relink and tombstone entries appear, not that they are detached. They are stated here from the code only. The passkey self-removal entry is asserted by (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_Case3_TiedSessionsAreDeletedCallerRestricted), but no test in this list pins that it commits with the removal.

## Do not "fix"

- Do not move the account-recovery audit write into the change's transaction. A logging fault would then fail a reset, which the recorded decision rejects.
- Do not use the request's context for these writes. Keep the detach, or a caller can suppress the entry by disconnecting.
- Do not make the bulk credential-end entries (`api_keys_revoked`, `connections_revoked`) or the role change entry (`user.role_changed`) best effort. They are written inside the change on purpose, and an entry that cannot be written undoes the change.

## What would reverse it

A requirement that a recovery action must never happen without a record. That is a control, not visibility. The change would then move each entry into its change's transaction, as `ticket.Atomic` does, and a new ADR would supersede this one. The #306 reasoning would have to be reversed in the same change, and the detach rule would go with it.

## Sources

- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- (spec: DESIGN.md, section "Passkeys (WebAuthn)")
- (spec: DESIGN.md, section "Credential Scopes")
- (spec: DESIGN.md, section "Forgot password (#451)")
- (src: backend/internal/domain/user/service.go#Service.writeAuditEntry)
- (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)
- Introducing commit c575c4ed (2026-09-28), cited for the date only.
