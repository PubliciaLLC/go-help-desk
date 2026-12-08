---
title: Users and user management review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Users and user management review

Accuracy review of [[users-and-user-management]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication and identity): all 37 numbered rules and all 8 edge cases were traced to the code. No Go test was run this round; test bodies were not needed beyond their names for most claims. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 66 claims checked (37 rules, 8 edge cases, 16 route rows, 5 open questions): 55 true, 0 wrong, 11 imprecise, 0 unverifiable.

No rule is wrong, but the imprecise rate is 17%, above the 10% bar that fails an ordinary note, and four of the imprecisions are material for a rebuild (rules 6, 11, 13 and 17, and rules 26 and 28). A recheck after the fixes is recommended.

The writer's riskiest claims: rules 8 and 33 (which PATCH bodies need a fresh proof; the `auth_type` label) are true. Rules 11, 13 and 17 (disable, delete and role change) are right about what each ends, but each is described as "one statement" when it is a statement plus sweeps plus audit rows in one transaction, and rule 17's last sentence is not true of the statement.

## Claims table

Paths are under `backend/internal/` unless shown in full.

### Rules

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | `Role.Valid`; `handleUpdateUser` wraps an invalid role in `ErrValidation` | none |
| 2 | TRUE | `server/routes.go#Server.adminRouter`: `RequireRole(admin)`, `RequireMFA` | none |
| 3 | TRUE | the `/users` group: only the two GETs lack `DenyMachineCredentials` | none |
| 4 | IMPRECISE | "No sign-in method" is true only when no password is sent; with one, the account has a password. The rest is true: `Service.newUser` sets `ThemeDevice`, validates, checks 8 to 72 bytes with `len` | Reword; add the `201` answer (see gaps) |
| 5 | TRUE | `Service.CreateByAdmin` takes no domain list | none |
| 6 | IMPRECISE (material) | The release is not general. `CreateReleasingDeleted` is called by the administrator's create (any deleted holder, `samlCreatedOnly` false) and by SAML provisioning (deleted holders SAML created only). OIDC provisioning and the signup verify use `Service.Create`, which does not release: a deleted holder there is `email_taken` or a dead link | Name the two callers and the two that do not release |
| 7 | TRUE | `server/handler_admin_users.go#Server.handleUpdateUser`, in the order given | none |
| 8 | TRUE | `roleChanges` (differs from the stored role), an address that is not the stored one ignoring case, `ResetMFA`, `reEnables`; `auth.RecentAuthWindow = 15 minutes` | none |
| 9 | TRUE | `409 own_account`, `ownSecondFactorMessage` | none |
| 10 | TRUE | pre-check plus the three statements | none |
| 11 | IMPRECISE (material) | Not one statement. `userstore.lifecycleWrite` runs, in one transaction: the guarded statement (sets `disabled`, bumps the epoch, deletes keys, sessions, grants and pending approvals), then a second delete of the account's keys (`DeleteAllAPIKeysForUser`) and of its connections (`DeleteUserConnections`) for rows the first statement's snapshot could not see, then the audit rows. An audit row is written only when its count is above zero. The SQL comment above `DisableUserUnlessLastAdmin` explains why step 2 exists (a key whose create was in flight) | Say "one transaction: a guarded statement, two sweeps, and the audit rows" |
| 12 | TRUE | `EnableUser`: `SET disabled = FALSE` where not deleted | none |
| 13 | IMPRECISE (material) | same as rule 11 for `SoftDeleteUserUnlessLastAdmin`. The handler part is true: service-account refusal first, then `SoftDelete`, `DeleteForUser`, `UnassignForUser` with the failure logged | as rule 11 |
| 14 | IMPRECISE (citation) | The behaviour is true. `queries/users.sql:527` is `ListActiveAdmins` and does not support "stops appearing in the admin list"; the list is `SearchUsersAdmin` at line 554 (`deleted_at IS NULL`) | Cite line 554 |
| 15 | TRUE | `handleDeleteUser` | none |
| 16 | IMPRECISE | Groups are not on this route (the code comment says so); membership is the groups route. The refusals and the accepted fields are otherwise right | Drop "groups" or say where they are written |
| 17 | IMPRECISE (material) | Two points. (a) As rule 11: `SetRoleUnlessLastAdmin` is the statement plus `RevokeAPIKeysOutsideScopes` plus, when the role changed, `DeleteUserConnections`, in one transaction. (b) "A change to the role the account already has changes nothing" is not true of the statement: its `held` CTE makes the account a target, and keys outside the role's ceiling **are deleted**; only sessions, connections and approvals are left alone (the SQL comment says "the keys outside the role's ceiling still go"). Through `PATCH` the statement is not called for an unchanged role (`roleChanges` is false), so the HTTP behaviour is as the note says | Split the sentence: the route does nothing; the statement still removes keys outside the ceiling |
| 18 | TRUE | the condition is `sqlc.arg(role) = 'admin' OR (count of other active administrators) > 0` | none |
| 19 | TRUE | rule 17; the handler deletes sessions again straight after `SetRole` | none |
| 20 | TRUE | `Service.AdminResetPassword`, `AdminSetPassword` SQL (epoch, sessions, grants, pending approvals), `ProductionBcryptCost = 12`; the store returns `ErrNotFound` for a deleted row | none |
| 21 | TRUE | `ClearFactors` SQL: no write to the attempt counter or the lock | none |
| 22 | TRUE | `handleAdminListPasskeys` | none |
| 23 | TRUE | `handleAdminDeletePasskey`; the route carries `RequireRecentAuth` | none |
| 24 | TRUE | routes; "The admin's own MCP connection list" should read "the administrator's view of a person's connections" | Reword |
| 25 | TRUE | `handleListUsersPaged` | none |
| 26 | IMPRECISE (material) | A request without `page` is rewritten to the query `page=1` and **nothing else**: `r.URL.RawQuery = "page=1"`. `q`, `role`, `service_account` and `per_page` are dropped. The code comment says this is deliberate | Add it |
| 27 | TRUE | `SearchUsersAdmin`: `ILIKE` on both, no `disabled` filter, `deleted_at IS NULL` | none (gap: order is `created_at DESC, id`) |
| 28 | IMPRECISE (material) | The answer has three fields, not two: `id`, `display_name` and `assignable` (`user.AssignableStaff`). `assignable` is true only for an enabled staff or administrator account. Disabled staff are listed, and service accounts are not | Add the field and the two rules |
| 29 | TRUE | `userLookupMinQuery = 2` counted in runes; `LIMIT 10`; the three exclusions | none |
| 30 | TRUE | `handleLookupUserByID` | none (gap: `id` and `q` together is `400`) |
| 31 | TRUE | `Theme.Valid` | none |
| 32 | TRUE | the route carries `RequireRole(admin, staff)` | none |
| 33 | TRUE | `authTypeOf` | none |
| 34 | TRUE | `meRouter` has no profile route | none |
| 35 | TRUE | `strings.ToLower(strings.TrimSpace(...))` in the handler | none |
| 36 | TRUE | `meRouter` | none |
| 37 | TRUE | the groups routes | none |

### Edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1, 2 | TRUE | rule 10 and rule 13 |
| 3 | IMPRECISE (citation) | True, but `TestSetRoleUnlessLastAdmin_NilCeilingMeansNoKeySurvives` pins the opposite corner (no ceiling, no key survives). "The others stay" is `database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole` |
| 4 | TRUE | `handleLookupUsers` |
| 5 to 8 | TRUE | by the code paths above; test bodies not read |

### Other claims

| Item | Verdict | Evidence |
|---|---|---|
| Sixteen route rows | TRUE | `routes.go`, `server.go#Server.buildRouter`, `capability/routes.go#RouteCaps` (all nine row names match), operation ids exist |
| Response shape | TRUE | `adminUserSummary`, `adminUserDetail` |
| Events table, `saml_relinked` row | IMPRECISE | the function is `Service.upsertSAMLOnce`; there is no `upsertSAMLUser` |
| Five open questions | real | the handler comment about keys meeting "the same checks" is still in `handleUpdateUser` while the route refuses a key first |

## Gap list

1. `POST /admin/users` answers `201` with the `user.User` JSON, not the admin summary; a taken address is `409 email_taken`.
2. `PATCH /admin/users/{id}` answers `200` with the detail view; the password reset, the delete and the passkey delete answer `204`.
3. The write order inside the PATCH after the checks: disable or enable; MFA reset; role (with sessions deleted at once); then the profile write of address and name.
4. An address that is invalid is accepted when it equals the stored one ignoring case, so an old account can still be renamed.
5. The guard's exact test is "at least one other active administrator" for any target: with no active administrator, disabling or deleting any account is refused.
6. A key with no scopes survives a role change to staff or administrator; a key with a scope outside every ceiling goes on any role change, a promotion included.
7. The admin list is ordered `created_at DESC, id`; a page past the end is an empty array.
8. `lookup?id=` with `q` as well is `400 bad_request`; a bad UUID is `400`.
9. The `mfa_reset` and `password_reset_by_admin` entries are written detached and best effort, not in the transaction ([[adr-0005-account-audit-best-effort]]).

## Diagram check

The state diagram matches the code. "address released when a new account needs it" inherits rule 6's imprecision.

## Required fixes

1. Rules 11, 13 and 17: replace "one statement" with the transaction described above, and say the audit rows are written only when something was removed.
2. Rule 17: old text "A change to the role the account already has changes nothing." New text: "The PATCH route does not call the statement for an unchanged role. The statement itself, given the role the account already holds, ends no session or connection but still deletes keys outside the role's ceiling."
3. Rule 6: name the callers that release and those that do not.
4. Rule 26: add that every other query parameter is dropped.
5. Rule 28: add `assignable`.
6. Rules 4, 14, 16, 24, edge case 3 and the events row: apply the fixes in the table.

## What I could not check

No test was run. `UnassignForUser` (which tickets count as open) and the connections handlers beyond the route line and `handleDeleteUserConnections` were not read.
