---
title: "Review: adr-0005-account-audit-best-effort"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0005-account-audit-best-effort

Accuracy review of [[adr-0005-account-audit-best-effort]] at the pinned sha. Reviewer: Fable. Not in the zero-tolerance set named for this review (ADR-0006 to ADR-0012), but it describes an audit rule, so every enforcing symbol and every test was opened.

## Verdict

**PASS WITH FIXES.** 22 claims checked: 1 wrong, 1 imprecise, 0 unverifiable. The decision and both sides of it (detached, and transactional for the bulk entries) match the code. The wrong claim is a cross-reference to another note; the imprecise one is an incomplete list.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit c575c4ed, 2026-09-28 (header) | TRUE | `git log -S"func (s *Service) writeAuditEntry"` and `-S"context.WithoutCancel(ctx)"` on `domain/user/service.go` both give c575c4ed | none |
| 2 | Decider not recorded; the CLAUDE.md bullet cites #306 (header) | TRUE | `.claude/CLAUDE.md` at the pin, bullet 4 | none |
| 3 | `writeAuditEntry` records if a store is set, logs and swallows an error (Code) | TRUE | `backend/internal/domain/user/service.go` line 190: nil store returns; an error is logged with `s.log.ErrorContext` and not returned | none |
| 4 | `ResetMFA` detaches, clears factors and ends sessions in the store, then writes `mfa_reset` (Code) | TRUE | `ctx = context.WithoutCancel(ctx)`, `s.store.ClearFactors(...)`, then `writeAuditEntry` with action `mfa_reset` | none |
| 5 | `AdminResetPassword` detaches, checks the password, stores the hash, then writes `password_reset_by_admin` (Code) | TRUE | Function body; it also refuses a service account first | none |
| 6 | `AdminSetPassword` calls `AdminResetPassword` (Decision) | TRUE | One-line body, `revokeKeys` false | none |
| 7 | `passkey_removed_by_admin` from `AdminRemovePasskey`; `passkey_removed` from `RemoveOwnPasskey` with the user as actor (Decision) | TRUE | Both bodies; `ActorID: &userID` in the second | none |
| 8 | `passkey_clone_suspected` from `RecordPasskeyCloneSuspected`, no actor, detached (Decision) | TRUE | Function body | none |
| 9 | `password_reset_by_email` from `passwordreset.Service.Reset` through its own `writeAudit` (Decision) | TRUE | `backend/internal/domain/passwordreset/service.go` lines 148 to 160 and 168 | none |
| 10 | `api_key_issued` and `api_key_revoked` through `Server.auditAPIKey` and `Server.writeAudit`, detached (Decision) | TRUE | `handler_admin_credentials.go`: `writeAudit` does `context.WithoutCancel(reqCtx)`, logs on error | none |
| 11 | "The detached write covers these entries" (the seven bullets) and `Server.writeAudit` is "the best-effort, detached write that the key paths share" (Decision; Code) | IMPRECISE | The list is not complete. `writeAuditEntry` is also called, detached, for `email_released` and `replaced_deleted_user` (`releaseAudit`, service.go lines 252 to 264) and for `saml_relinked` (`upsertSAMLOnce`, line 1279). `Server.writeAudit` is also called from `handler_admin_audit.go` line 331, `handler_me_sessions.go` line 70 and `handler_admin_email_templates.go` line 483, so it is not only the key paths' | Add the three user entries, and say `Server.writeAudit` has other callers, or say the list is the account-recovery subset |
| 12 | `api_keys_revoked` and `connections_revoked` are written inside the change's transaction; a failed entry undoes the change (Decision) | TRUE | `backend/internal/database/userstore/userstore.go`, `lifecycleWrite`, step 4, inside `database.InTx` | none |
| 13 | `Store.AdminSetPassword` passes `revokeKeys` into `lifecycleWrite` (Decision) | TRUE | `sweepKeys` is set to `DeleteAllAPIKeysForUser` when `revokeKeys`; reason `ConnReasonPasswordReset` | none |
| 14 | "This is the accepted risk, and it is listed in [[accepted-risks]]" (Consequences) | WRONG | `40-security/accepted-risks.md` has no row for a lost account audit entry. A search of the note for "audit", "best effort" and "ADR-0005" finds only AR-11 (the two refusal codes) and a to-do line | Add the row to accepted-risks, or write "to be added to [[accepted-risks]]" |
| 15 | `TestResetMFA_AuditWriteFailureDoesNotFailTheReset` (Tests) | TRUE | Failing fake audit store; asserts no error and MFA cleared | none |
| 16 | `TestResetMFA_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected` (Tests) | TRUE | Cancelled context; asserts no error, MFA cleared, one `mfa_reset` entry | none |
| 17 | `TestAdminSetPassword_SucceedsAndIsAuditedEvenIfTheCallerHasAlreadyDisconnected` (Tests) | TRUE | Cancelled context; one `password_reset_by_admin` entry | none |
| 18 | `TestAdminRemovePasskey_SucceedsAndIsAuditedEvenIfTheCallerHasDisconnected` (Tests) | TRUE | Cancelled context; one passkey left, one `passkey_removed_by_admin` entry | none |
| 19 | `TestAPIKeyAudit_IsWrittenEvenIfTheRequestWasCancelled` (Tests) | TRUE | Both actions written on a cancelled context | none |
| 20 | `TestAdminPasswordReset_AKeyRevocationThatFailsChangesNothing` pins the transactional side (Tests) | TRUE | A trigger refuses the key delete; password, epoch, session, connection and key are unchanged. Note: it fails the key delete, not the audit insert | none |
| 21 | `TestAdminPasswordReset_RevokesKeysInItsTransaction` (Tests) | TRUE | Keys gone; one `api_keys_revoked` entry with `keys_revoked` 1 and reason `password_reset` | none |
| 22 | DESIGN "Credential Scopes" says the revoke-on-reset entry is best effort and detached, and other DESIGN text says same transaction (second question) | TRUE | DESIGN.md lines 6299 to 6304 against lines 6374 to 6378 and 6917 to 6921 | none |

## Alternatives, reversal, date and decider

- Both rejected alternatives are in the CLAUDE.md bullet (the `ticket.Atomic` shape; the caller's context). Correct.
- "What would reverse it" is accurate.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- The Context cites the pgx "context canceled after an autocommit write" fact to `Service.AdminResetPassword`. The fact is in the comment on `Service.ResetMFA`; the `AdminResetPassword` comment only points at it.
- No cited test fails the audit insert inside `lifecycleWrite`. The note's claim that a failed entry undoes the change rests on the code and on DESIGN.
- The note says itself that nothing pins the detached write for `password_reset_by_email`, `passkey_clone_suspected` or the passkey self-removal. That is correct for the tests it lists.

## Diagram check

No diagram.

## Required fixes

1. Consequences, first bullet. Old: `This is the accepted risk, and it is listed in [[accepted-risks]].` New: `This is the accepted risk. It is not yet a row in [[accepted-risks]] and must be added there.` (Or add the row and keep the sentence.)
2. Decision, the list. Add: `email_released` and `replaced_deleted_user`, from `Service.releaseAudit`; `saml_relinked`, from `Service.upsertSAMLOnce`.
3. "Code that enforces it", `Server.writeAudit`. Old: `the best-effort, detached write that the key paths share`. New: `the server's best-effort, detached write; the key paths use it, and so do auditMaskChange (the audit mask setting), handleRevokeMySessions (sessions_revoked_by_owner) and handleTestEmailTemplate (email_template_test_sent)`. `sessions_revoked_by_owner` is an account entry and belongs in the Decision's list.
4. Context, third paragraph. Move the pgx citation from `Service.AdminResetPassword` to `Service.ResetMFA`.

## Open questions in the note

Both are real. The second (DESIGN against code on `api_keys_revoked`) needs the owner.

## Not checked

- DESIGN "Passkeys (WebAuthn)" and "Forgot password (#451)" wording on best-effort entries, beyond confirming the headings exist.
- Issue #306 text on GitHub.
