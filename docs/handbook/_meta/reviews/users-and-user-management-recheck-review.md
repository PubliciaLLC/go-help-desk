---
title: Users and user management recheck review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Users and user management recheck review

Second-pass accuracy review of [[users-and-user-management]] at the pinned commit, after the first review ([[users-and-user-management-review]]) passed it with fixes at an imprecise rate of 17% and a fixer applied the findings. Reviewer: Fable. Zero-tolerance note (authentication and identity). Every first-round finding was traced to the code again. A new sample of 22 claims was drawn, weighted to the text the fixer added. No Go test was run (another agent uses the shared database); test bodies were read. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** New sample: 22 claims checked, 21 true, 0 wrong, 1 imprecise, 0 unverifiable.

All eleven first-round imprecise items are fixed, and the fixes are true in the code. The fixer introduced no wrong claim. One clause in rule 17 lost a qualifier and now reads as a contradiction; it is a one-line fix.

## First-round findings, re-verified

Paths are under `backend/internal/` unless shown in full.

| First-round item | Was | Now in the note | Verdict | Evidence |
|---|---|---|---|---|
| Rule 4: "no sign-in method" | IMPRECISE | Both cases, the `201` and the `409` | FIXED, TRUE | `server/handler_admin_users.go#Server.handleCreateUser`: `JSON(w, http.StatusCreated, u)`; `ErrEmailTaken` is `409 email_taken` |
| Rule 6: which paths release a deleted address | IMPRECISE (material) | The two that release, the two that do not | FIXED, TRUE | `domain/user/service.go#Service.CreateByAdmin` calls `CreateReleasingDeleted(ctx, u, false)`; `upsertSAMLOnce` calls it with `true`; `UpsertOIDCUser` and `domain/registration/service.go` call `Create`. `queries/users.sql` line 920, `ReleaseDeletedUserEmail`: `'deleted-' || id::text || '@invalid'`, both subjects cleared, `saml_created_only` |
| Rule 11: "one statement" | IMPRECISE (material) | One transaction with four steps | FIXED, TRUE | `database/userstore/userstore.go#Store.lifecycleWrite` and `#Store.DisableUnlessLastAdmin`: the statement, `DeleteAllAPIKeysForUser`, `sweepConnections`, then the two entries under `if keys > 0` and `if conns > 0` |
| Rule 13: same for delete | IMPRECISE (material) | Refers to rule 11's shape; names the service-account refusal | FIXED, TRUE | `SoftDeleteUserUnlessLastAdmin`: `AND NOT t.service_account`; `Store.SoftDeleteUnlessLastAdmin` passes the same two sweeps |
| Rule 14: citation | IMPRECISE | Cites lines 735 and 554 | FIXED, TRUE | line 554 is `SearchUsersAdmin` (`WHERE deleted_at IS NULL`); line 735 is `AdminSetPassword` |
| Rule 16: groups | IMPRECISE | "The PATCH body has no groups field" | FIXED, TRUE | the body struct of `handleUpdateUser` has five fields, none for groups |
| Rule 17: "one statement"; the unchanged role | IMPRECISE (material) | Transaction, its two sweeps, and the split sentence | FIXED, TRUE (one clause loose, see item 9) | `Store.SetRoleUnlessLastAdmin`: `RevokeAPIKeysOutsideScopes`, and `DeleteUserConnections` only when `changed`. `SetUserRoleUnlessLastAdmin`: the `held` CTE feeds `target`, and `revoked` deletes from `target`; `ended`, `connections` and `pending` delete from `upd` only |
| Rule 24: wording | minor | "An administrator's view of a person's MCP connections" | FIXED | routes at lines 232 to 234 of `server/routes.go` |
| Rule 26: other parameters dropped | IMPRECISE (material) | Stated | FIXED, TRUE | `handleListUsers`: `r.URL.RawQuery = "page=1"` |
| Rule 28: `assignable` | IMPRECISE (material) | The field and both rules | FIXED, TRUE | `ListAssignableStaff`: `(u.disabled = FALSE AND u.role IN ('staff', 'admin')) AS assignable`, `NOT u.service_account`, plus current assignees |
| Edge case 3: citation | IMPRECISE | `TestSetRole_DemotionRevokesKeysOutsideTheRole`, with the nil-ceiling test named beside it | FIXED, TRUE | the sub-test "admin to staff: keys within staff's ceiling stay, the rest go" |
| Events, `saml_relinked` row | IMPRECISE | `Service.upsertSAMLOnce` | FIXED, TRUE | the function exists and writes the entry |

## New sample

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 6: the release and the create run in one transaction; the two audit rows are written after it, best effort | TRUE | `Store.CreateReleasingDeleted` uses `database.InTx`; `Service.releaseAudit` runs after it on `context.WithoutCancel` and writes `email_released` and `replaced_deleted_user` | none |
| 2 | Rule 7: the order of the checks, then the proof, then the writes | TRUE | `handleUpdateUser`: role, address, name, load, deletion, service account, last administrator, address free, own second factor, `RecentAuthOrRefuse`, then writes | none |
| 3 | Rule 7: an address that does not validate is accepted when it equals the stored one ignoring case | TRUE | `emailUnchanged := ... strings.EqualFold(...)`; `if emailErr != nil && !emailUnchanged` | none |
| 4 | Rule 7: write order is disable or enable, MFA reset, role, profile; sessions deleted after a disable, an MFA reset and a role change; `200` with the detail view | TRUE | the four blocks of `handleUpdateUser` in that order; `JSON(w, http.StatusOK, detail)` | none |
| 5 | Rule 10: the count is of the other active administrators, so with none a disable or delete of any account is refused | TRUE | all three statements: `(SELECT count(*) FROM admins WHERE admins.admin_id <> sqlc.arg(id)) > 0` with no test of the target's role | none |
| 6 | Rule 11: audit rows are written only when a count is above zero; a refused disable writes nothing | TRUE | `lifecycleWrite`: `sql.ErrNoRows` from the statement ends the transaction before the sweeps | none |
| 7 | Rule 13: the handler then deletes sessions and unassigns open tickets; a failure to unassign is logged only | TRUE | `Server.handleDeleteUser`: `SoftDelete`, `DeleteForUser`, `UnassignForUser`, `slog.ErrorContext`, `204` | none |
| 8 | Rule 17: the statement, given the role already held, ends no session, connection or approval but deletes the keys outside the ceiling | TRUE | the SQL comment and the CTEs, see the first table | none |
| 9 | Rule 17: "(for a requester, every key; a key with no scopes stays; ...)" | IMPRECISE | A key with no scopes stays only when the new role is staff or administrator. For a requester the ceiling is empty (`domain/auth/scope.go#ScopesForRole` returns nil), `cardinality(keep_scopes) = 0` deletes every key, and the test says so: `TestSetRole_DemotionRevokesKeysOutsideTheRole`, sub-test "staff to requester: every key goes", includes a key with no scopes | "a key with no scopes stays" to "a key with no scopes stays when the new role is staff or administrator, and goes with the rest when it is a requester" |
| 10 | Rule 18: the guard is `role = 'admin' OR (count of other active administrators) > 0` | TRUE | `SetUserRoleUnlessLastAdmin` | none |
| 11 | Rule 25: defaults, cap, the two refusals, the order `created_at` descending then `id`, an empty array past the end | TRUE | `handleListUsersPaged`: `usersDefaultPerPage = 50`, `usersMaxPerPage = 200`; `SearchUsersAdmin`: `ORDER BY created_at DESC, id` | none |
| 12 | Rule 26 | TRUE | see the first table | none |
| 13 | Rule 28: service accounts are not listed; current assignees are | TRUE | `ListAssignableStaff` | none |
| 14 | Rule 30: an `id` that is not a UUID is `400`; `id` with `q` is `400` | TRUE | `Server.handleLookupUserByID`: "give id or q, not both", "id must be a UUID" | none |
| 15 | Data: migration `000010` adds `users.disabled` | TRUE | `ALTER TABLE users ADD COLUMN disabled BOOLEAN NOT NULL DEFAULT FALSE` | none |
| 16 | Data: migration `000053` returns open tickets of deleted accounts to the queue once, with an audit row that has no actor | TRUE | the `moved` CTE and `INSERT INTO audit_log (actor_id, ...) SELECT NULL, 'ticket', ..., 'unassigned'` | none |
| 17 | Interfaces, response shapes: `201`, `200`, and `204` for the password reset, the delete and the passkey delete | TRUE | `handleCreateUser`, `handleUpdateUser`, `handleAdminResetPassword`, `handleDeleteUser`, `handler_admin_passkeys.go` | none |
| 18 | Interfaces: `GET /api/v1/admin/users` and `GET .../{id}` accept a key with `users:read`; every other user route is a session | TRUE | `routes.go`: only the two `GET`s lack `DenyMachineCredentials`; `capability/table.go`: `AdminUsers` has `y` for the administrator | none |
| 19 | Interfaces: the three `/me` rows are session only | TRUE | `Server.meRouter`: the group with `DenyMachineCredentials`; `AccountAppearance`, `AccountEmailPreferences` and `AccountSecurity` are `sess` | none |
| 20 | Events: the key and connection rows are written inside the transaction; the other rows after it, best effort | TRUE | `lifecycleWrite` step 4; `releaseAudit` and `writeAuditEntry` are detached | none |
| 21 | Flow diagram: "address released only by admin create or SAML provisioning" | TRUE | as rule 6 | none |
| 22 | Security notes, Address takeover | TRUE | as rule 6 | none |

## Gap list

1. Rule 17 says the role transaction "writes the same audit rows". The reason they carry is `role_change` (`user.ConnReasonRoleChange`; the test expects `"key_revocation_reason": "role_change"`). The reasons for the other operations are not listed in the note either. A rebuilder needs the strings.
2. The first review's gap 9 (`mfa_reset` and `password_reset_by_admin` are detached and best effort) is now covered by the Events paragraph. Gaps 1 to 8 are in rules 4, 7, 10, 17, 25 and 30.
3. Several `> [!question]` callouts sit on the same line as their list item (rules 5 and 18). A callout must start a line to render.

## Diagram check

The state diagram matches the code, and its last edge now carries rule 6's limit.

## Required fixes

1. Rule 17. Old: "a key with no scopes stays". New: "a key with no scopes stays when the new role is staff or administrator, and goes with the rest when it is a requester".
2. Gap 1: name the reason strings, or link the note that does.
3. Gap 3: move the two callouts to their own lines.

## What I could not check

No test was run. `UnassignForUser` (which tickets count as open) and the connection handlers beyond their route lines were not read, as in the first review.
