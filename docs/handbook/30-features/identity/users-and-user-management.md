---
title: Users and user management
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/**
  - backend/internal/domain/admin/service.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/handler_admin_passkeys.go
  - backend/internal/server/handler_admin_connections.go
  - backend/internal/server/handler_me.go
  - backend/internal/server/routes.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/users.sql
design_sections:
  - Users & Roles
  - User Management (Admin)
migrations: ["000010", "000053", "000079"]
openapi_tags: ["Admin: Users", "Reference data", "Account"]
aliases: [users, user management, roles]
---
# Users and user management

Every person and every service identity in the instance is a row in `users`. This chapter covers the three roles, the administrator's user operations (create, edit, disable, enable, delete, reset a password, reset second factors, remove a passkey), what each of those does to the account's sessions, keys and connections, the lookups that staff and administrators use to find a person, and the self-service fields a person may change.

**Spec:** `DESIGN.md`, sections "Users & Roles" and "User Management (Admin)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the three roles and what the role does to access; the admin user routes and their rules; the step-up rule for each write; the last-administrator guard; the effects of a role change, disable, delete, password reset, MFA reset and passkey removal on sessions, keys, connections and the address; the staff directory and the requester lookup; the person's own profile-related writes (theme, email preferences, password).

Out: the sign-in methods ([[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]], [[saml]], [[oidc]]); the guard on SSO settings ([[idp-lockout-guard]]); API keys ([[api-keys]]); OAuth clients and service users ([[oauth-clients-and-service-users]]); MCP connections ([[mcp-connections]]); groups and scope ([[groups-and-scope]]); the step-up rule itself ([[fresh-proof-reauth]]); who may call each route ([[capability-table]]).

## Concepts

- **Admin, staff, user**: the three roles. See [[glossary#Role]], [[glossary#Administrator]], [[glossary#Staff]] and [[glossary#Requester]]. A requester is a `user`-role account.
- **Active**: not disabled and not deleted. Only an active account may sign in (`user.User.IsActive`).
- **Soft delete**: the row stays and `deleted_at` is set. See [[glossary#Service user]] for the other kind of account row.
- **Service account**: the identity an OAuth client acts as. Its flag `service_account` is set when the client is created. Persons' admin routes refuse it for most writes.
- **Auth type**: a label the admin view derives from the sign-in methods an account holds (see rule 33).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | the row for every account: `email` (unique, every row), `display_name`, `role`, `disabled`, `deleted_at`, `password_hash`, `mfa_enabled`, `mfa_secret` (sealed at rest), `mfa_fp`, `totp_last_step`, `saml_subject`, `oidc_subject`, `service_account`, `session_epoch`, `theme`, the four email-preference switches | `[[data-identity-and-sessions#users]]` |
| `api_keys` | deleted by a role change (keys the new role may not hold), by disable, by delete, and by a password reset that asks for it | `[[data-credentials]]` |
| `sessions` | deleted for the account by each of these operations | `[[data-identity-and-sessions#sessions]]` |
| `oauth_grants`, `oauth_authorization_requests` | MCP connections and pending approvals end with a disable, delete, role change, password reset, MFA reset and passkey removal by an administrator | `[[data-mcp-connections]]` |
| `webauthn_credentials` | the admin passkey list and removal | `[[data-identity-and-sessions#webauthn_credentials]]` |
| `tickets` | an account's open tickets are unassigned when the account is deleted (`UnassignForUser`) | `[[data-tickets]]` |
| `audit_log` | written only by the entries listed under Events and audit | `[[data-audit]]` |

Migrations: `000010` adds `users.disabled`. `000053` returns the open tickets of accounts deleted before 1.3.0 to the queue, once, with an audit row that has no actor. `000079` adds `ticket_ccs.staff_grant`, which rule 17 counts through `cc_grants_widened` and `cc_grants_narrowed`.

## Rules

1. There are three roles: `admin`, `staff` and `user`. Any other value is refused as `400 bad_request` at create and at update. (src: backend/internal/domain/user/user.go#Role) (src: backend/internal/domain/user/user.go#Role.Valid) (src: backend/internal/domain/user/user.go#User.Validate) (test: backend/internal/domain/user/validate_before_write_test.go#TestRoleValid) (spec: DESIGN.md, section "Users & Roles")
2. Every route under `/api/v1/admin` requires the administrator role and a second factor that has been passed. (src: backend/internal/server/routes.go#Server.adminRouter)
3. The user list and the single-user read accept a machine credential that holds the `users` resource. Every other user route refuses a machine credential at the route (`session_required`), including the passkey and connection lists and every write. (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_EveryRouteRefusesAKey) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_RefusesAMachine)
4. `POST /api/v1/admin/users` creates an account with the role and display name given. The email is validated as a single ASCII address and stored in its bare form; the display name is required, and must be valid UTF-8 with no NUL character (`400 bad_request` otherwise). A password is optional; if given it must be 8 to 72 bytes. The new account has the theme `device`. Without a password it has no sign-in method; with one it has a local password. A fresh proof is required. The create answers `201` with the account's JSON (`user.User`), and an address that a live account holds is `409 email_taken`. (src: backend/internal/server/handler_admin_users.go#Server.handleCreateUser) (src: backend/internal/domain/user/service.go#Service.CreateByAdmin) (src: backend/internal/domain/user/service.go#Service.newUser) (test: backend/internal/server/deleted_user_test.go#TestCreateUser_StoresTheBareAddress) (test: backend/internal/server/deleted_user_test.go#TestCreateUser_ATakenAddressIsAConflict)
5. An administrator's create does not check `allowed_email_domains`. That list is checked at self-service signup, at SAML provisioning and on every OIDC sign-in. (src: backend/internal/domain/user/service.go#Service.CreateByAdmin)
> [!question] No test pins this.
6. An address held only by a deleted account is released for a new account, but only by two creation paths: the administrator's create (`CreateByAdmin`, which releases any deleted holder) and SAML provisioning (`upsertSAMLOnce`, which releases only a deleted account that SAML created). OIDC provisioning and the signup verify use the plain create, which does not release: there a deleted holder makes the sign-in `email_taken` or the verification link dead. A released row's address becomes `deleted-<its id>@invalid`, its SAML and OIDC subjects are cleared, and the two audit rows `email_released` and `replaced_deleted_user` are written after that transaction, best effort. The release and the create run in one transaction. (src: backend/internal/domain/user/service.go#Service.releaseAudit) (src: backend/queries/users.sql:1004) (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (test: backend/internal/database/userstore/admin_create_replaces_deleted_test.go#TestAdminCreate_OverADeletedSAMLAccountMakesALocalAccountSAMLRefuses)
7. `PATCH /api/v1/admin/users/{id}` checks every field before its first write: role value, address and display name, the account's existence and deletion state, the service-account rules, the last-administrator condition, the address being free, and the own-second-factor rule. It then runs the fresh-proof check when needed, and then writes. A refused request changes nothing. An address that does not validate is accepted when it equals the stored address ignoring case, so an account stored before addresses had to be ASCII can still be given a new name or role. The writes run in this order: disable or enable (a disable also deletes the account's sessions); MFA reset (then sessions); role (then sessions); and last the profile write of the address and name. The answer is `200` with the detail view. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_StepUp)
8. The PATCH asks for a fresh proof (15 minutes) only when the body changes the role, changes the address, sets `reset_mfa` to true, or re-enables a disabled account. A rename or a disable asks for nothing. The check runs before any write. A refused request writes no audit entry. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_StepUp)
9. `reset_mfa: true` on the caller's own account is refused `409 own_account`, with a message that sends the administrator to the Account page. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_passkeys.go#ownSecondFactorMessage)
10. A PATCH that disables or demotes the last active administrator is refused as `ErrLastAdmin` (`400 bad_request`). The handler checks first. The three guarded statements check again in the same statement as the write. Their count is of the other active administrators, so with no other active administrator a disable or a delete of any account is refused, including on an instance with no active administrator at all. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/queries/users.sql:308) (src: backend/queries/users.sql:412) (src: backend/queries/users.sql:449) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved)
11. A disable is one transaction with four steps. (1) The guarded statement refuses the last active administrator and otherwise sets `disabled`, bumps `session_epoch`, and deletes the account's API keys, sessions, MCP grants and pending approvals. (2) A sweep deletes the account's API keys again, and (3) a sweep deletes its MCP connections, for rows the statement's snapshot could not see (a key or approval whose create was in flight). (4) The `api_keys_revoked` and `connections_revoked` audit rows are written, each only when its count is above zero. The handler then deletes the account's sessions again. A refused disable writes nothing. (src: backend/queries/users.sql:308) (src: backend/internal/database/userstore/userstore.go#Store.DisableUnlessLastAdmin) (src: backend/internal/domain/user/service.go#Service.Disable) (test: backend/internal/server/handler_disabled_credentials_test.go#TestDisabledUser_APIKeyStopsWorking) (test: backend/internal/server/handler_revocation_test.go#TestDisabledUser_SessionWrittenBeforeDisable_DoesNotAuthenticate)
12. Enable clears `disabled` only. Keys deleted at disable do not come back. (src: backend/internal/domain/user/service.go#Service.Enable) (test: backend/internal/server/handler_disabled_credentials_test.go#TestReEnabledUser_APIKeyStaysGone)
13. A delete is a soft delete, in the same transaction shape as a disable (rule 11): the guarded statement refuses the last active administrator and a service account, and otherwise sets `deleted_at`, bumps `session_epoch`, and deletes the same keys, sessions, grants and approvals; then the same two sweeps and the audit rows. The handler then deletes the account's sessions and returns the account's open tickets to the queue. A failure to unassign is logged and does not fail the request. (src: backend/queries/users.sql:412) (src: backend/internal/server/handler_admin_users.go#Server.handleDeleteUser) (test: backend/internal/server/deleted_user_test.go#TestDeleteUser_ReturnsTheirOpenTicketsToTheQueue)
14. A deleted account keeps its row and its id. It answers `404` to an edit and to a password reset, and it stops appearing in the admin list. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/queries/users.sql:18) (src: backend/queries/users.sql:787) (src: backend/queries/users.sql:588) (test: backend/internal/server/handler_admin_data_integrity_test.go#TestDeletedAccount_SessionAndAPIKeySeeTheSameAnswers)

15. A service account cannot be deleted from the user route: the answer is `409 service_account` and the message names the OAuth client to delete instead. (src: backend/internal/server/handler_admin_users.go#Server.handleDeleteUser) (src: backend/internal/domain/user/service.go#Service.refuseServiceAccount) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_OtherAdminRoutesRefuseIt)

16. A PATCH of a service account refuses an address change, the admin role and `reset_mfa` with `409 service_account`. It accepts the name, the disabled state and the staff or user role. The PATCH body has no groups field; group membership is written through the groups routes (rule 37). (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchRefusesEveryOtherField) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchAllowsStaffAndUserRoleButNeverAdmin) (test: backend/internal/server/service_account_patch_test.go#TestServiceAccount_PatchStillAllowsNameAndDisabled)
17. A role change is one transaction (`SetRoleUnlessLastAdmin`). It has two sweeps of its own, not the two of rule 11: the keys outside the new role's ceiling, and the connections, only when the role changed; it writes the same audit rows, each with the reason `role_change` (`user.ConnReasonRoleChange`): `api_keys_revoked` as `key_revocation_reason`, and `connections_revoked` as its reason. When the role changed, it also writes one `user.role_changed` entry in the same transaction: `before` holds the role the account held, and `after` the new role and the counts `cc_grants_widened` and `cc_grants_narrowed` (the account's copy rows with a staff grant that cross the staff line with the change; see [[copy-recipients]]). A change to the role the account already holds writes none. The guarded statement refuses the last active administrator when the new role is not `admin`. When it applies, it ends every session, bumps `session_epoch`, and deletes the account's MCP grants and pending approvals, and the store then deletes the connections again. It deletes every API key with a scope outside the new role's ceiling (for a requester, every key; a key with no scopes stays when the new role is staff or administrator, and goes with the rest when it is a requester; a key holding a scope outside every ceiling goes on any role change, a promotion included). The `PATCH` route does not call the statement for a role the account already holds. The statement itself, given the role the account already holds, ends no session, connection or approval, but still deletes the keys outside that role's ceiling. (src: backend/queries/users.sql:449) (src: backend/internal/domain/user/service.go#Service.SetRole) (src: backend/internal/domain/auth/scope.go#KeyCeiling) (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (test: backend/internal/domain/user/keyrevocation_test.go#TestSetRole_HandsTheStoreTheCeilingOfTheNewRole) (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRoleUnlessLastAdmin_NilCeilingMeansNoKeySurvives) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_WritesOneEntryWithBeforeAndAfter) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_SameRoleWritesNoEntry) (test: backend/internal/database/userstore/role_changed_audit_test.go#TestRoleChange_CountsWidenedAndNarrowed)
18. The role statement's guard also applies when the new role is `staff` or `user` and the target is not an administrator: the change is refused when no other active administrator exists. The statement is `role = 'admin' OR (count of other active administrators) > 0`. (src: backend/queries/users.sql:449)
    > [!question] No test pins this.
19. A demotion ends the account's keys, its MCP connections and its sessions (rule 17). (test: backend/internal/server/admin_edit_isolation_test.go#TestUpdateUser_ADemotionRevokesEvenWhenTheRestFails) (test: backend/internal/server/handler_key_lifecycle_test.go#TestKeyLifecycle_Demotion) (test: backend/internal/server/connection_lifecycle_http_test.go#TestDemote_DeletesConnectionsSameStatement)
20. An administrator's password reset (`POST /admin/users/{id}/password`) requires a fresh proof and a new password of 8 to 72 bytes. It hashes with the service's bcrypt cost (`ProductionBcryptCost` 12 in production). It bumps `session_epoch`, ends every session and every MCP grant, deletes the account's API keys only when `revoke_api_keys` is true, and writes `password_reset_by_admin`. A deleted account answers `404`. A service account answers `409 service_account`. (src: backend/internal/server/handler_admin_users.go#Server.handleAdminResetPassword) (src: backend/internal/domain/user/service.go#Service.AdminResetPassword) (src: backend/queries/users.sql:787) (test: backend/internal/server/handler_admin_users_audit_test.go#TestAdminPasswordReset_WritesAnAuditEntryNamingTheAdmin) (test: backend/internal/server/handler_admin_users_audit_test.go#TestAdminPasswordReset_ANonexistentTargetFailsAndWritesNoAuditEntry)
21. An administrator's MFA reset clears the TOTP secret, its stored fingerprint and its accepted-step record, sets `mfa_enabled` to false, deletes every passkey, bumps `session_epoch`, deletes sessions, MCP grants and pending approvals, and writes `mfa_reset` with `totp_cleared`, `passkeys_removed` and `sessions_revoked`. Passing `reset_mfa: false` asks for nothing. (src: backend/internal/domain/user/service.go#Service.ResetMFA) (src: backend/queries/users.sql:742) (src: backend/queries/users.sql:145) (test: backend/internal/domain/user/audit_test.go#TestResetMFA_ClearsPasskeysToo) (test: backend/internal/server/handler_admin_users_audit_test.go#TestAdminResetMFA_WritesAnAuditEntryNamingTheAdmin)
22. The admin's passkey list is session-only. An unknown account is `404`. (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminListPasskeys) (src: backend/internal/server/routes.go#Server.adminRouter) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminListPasskeys_UnknownUserIs404)
23. Removing another person's passkey needs a fresh proof. It ends the person's sessions and MCP connections in one transaction, and writes `passkey_removed_by_admin`. An administrator cannot remove a passkey on their own account (`409 own_account`). An id that is not the user's is `404`. (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (src: backend/internal/domain/user/service.go#Service.AdminRemovePasskey) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_OwnKeyIsRefusedAndPointsToTheAccountPage) (test: backend/internal/server/handler_admin_passkeys_test.go#TestAdminRemovePasskey_CredentialOfAnotherUserIsNotFoundAndNothingHappens) (test: backend/internal/domain/user/connection_lifecycle_test.go#TestPasskeyRemoval_AdminEndsConnectionsOwnDoesNot)
24. An administrator's view of a person's MCP connections (the list and the deletes under `/admin/users/{id}/connections`) is session-only. A delete of a person's connection needs a fresh proof. (src: backend/internal/server/handler_admin_connections.go#Server.handleDeleteUserConnections) (src: backend/internal/server/routes.go#Server.adminRouter)
25. `GET /api/v1/admin/users` is paged. `page` defaults to 1 and must be 1 or more; `per_page` defaults to 50 and is capped at 200; `role` must be `admin`, `staff` or `user`; `service_account` must be `true` or `false`. The answer is a bare array with the match count in `X-Total-Count`. A page past the end is an empty array, not an error. The order is `created_at` descending, then `id`. (src: backend/internal/server/handler_admin_users.go#Server.handleListUsersPaged) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PagedModeServesFifty) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PerPageIsClamped) (test: backend/internal/server/handler_admin_users_service_filter_test.go#TestAdminUsers_ServiceAccountFilterRefusesBadValues)
26. A list without `page` is answered as `page=1`, and every other query parameter is dropped: the handler replaces the query with `page=1`, so `q`, `role`, `service_account` and `per_page` have no effect on that request. (src: backend/internal/server/handler_admin_users.go#Server.handleListUsers)
27. The search matches the display name or the address, ignoring case. Disabled accounts stay in the list. Deleted accounts do not appear. (src: backend/queries/users.sql:588) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_SearchMatchesNameOrEmailIgnoringCase) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_DisabledAccountsStayInPagedList)
28. `GET /api/v1/staff` answers an id, a display name and an `assignable` flag for each staff and administrator account, disabled ones included, and for each account that is the assignee of a ticket. `assignable` is true only for an enabled staff or administrator account; a disabled colleague is listed with `assignable` false. Service accounts are not listed. It needs a session or a key with the tickets resource, and staff or administrator. (src: backend/internal/server/handler_admin_users.go#Server.handleListAssignableStaff) (src: backend/internal/domain/user/service.go#Service.ListStaffNames) (src: backend/internal/server/server.go#Server.buildRouter)
29. `GET /api/v1/users/lookup?q=` needs a session (no key) of a staff or administrator account and a `q` of at least two characters. It returns at most ten accounts whose name or address contains `q`, without disabled, deleted or service accounts. (src: backend/internal/server/handler_admin_users.go#Server.handleLookupUsers) (src: backend/queries/users.sql:612) (test: backend/internal/server/handler_user_lookup_test.go#TestUserLookup_IsBounded) (test: backend/internal/server/handler_user_lookup_test.go#TestUserLookup_LeavesOutDeletedAccountsAndServiceIdentities) (test: backend/internal/server/handler_user_lookup_test.go#TestUserLookup_RequesterAndAnonymousAreRefused)
30. `GET /api/v1/users/lookup?id=` answers one account as id, display name and address, and its unknown and excluded cases are one identical `404`. An `id` that is not a UUID is `400`, and `id` with `q` in the same request is `400`. (src: backend/internal/server/handler_admin_users.go#Server.handleLookupUserByID) (test: backend/internal/server/handler_user_lookup_test.go#TestUserLookupByID_UnknownAndExcludedAccountsAreTheSame404)
31. A person changes their own theme with `PATCH /api/v1/me/appearance`, to `light`, `dark` or `device`, and every role may do so. (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) (src: backend/internal/domain/user/user.go#Theme.Valid) (test: backend/internal/domain/user/theme_test.go#TestService_SetTheme)
32. A person may change their own email-notification switches only if they are staff or an administrator (`PATCH /api/v1/me/email-preferences`). A requester has no staff mail. (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/domain/user/user.go#User.CanReceiveStaffMail) (test: backend/internal/domain/user/staff_mail_test.go#TestUser_CanReceiveStaffMail)
33. The admin view's `auth_type` is `service` for a service account. Otherwise it is the sign-in methods held, joined with `+` in the order `local`, `saml`, `oidc`, except that `local+saml` is `both`. An account with none is `local`. (src: backend/internal/server/handler_admin_users.go#authTypeOf) (test: backend/internal/server/handler_admin_responses_test.go#TestAdminUsers_AuthTypeFollowsTheSubjectsPresent) (test: backend/internal/server/service_account_listing_test.go#TestServiceAccount_ListedForAdministratorsWithABadge)
34. A person has no route to change their own display name or address. Those are administrator writes. (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser)
35. An email address is stored lower-cased and trimmed on an administrator's edit. An address changed by an edit never converts a copy (test: backend/internal/server/handler_proof_conversion_test.go#TestEmailChange_NeverConverts). (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/domain/user/user.go#ValidateEmail)
36. A password of a person changes through `PATCH /api/v1/me/password`, which checks the current password and is refused to a machine credential. The store also refuses the change when the session it is made from has ended or been restricted since the request was authenticated (see [[local-auth-and-passwords]] rule 30). (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/database/userstore/userstore.go#passwordChangeMayWrite)
37. Group membership is written through `POST` and `DELETE /api/v1/admin/groups/{id}/members[/{userId}]`, which refuse a machine credential at the route. The admin user detail lists the account's groups. Scope and the visibility a group grants are described in [[groups-and-scope]]. (src: backend/internal/server/routes.go#Server.adminRouter) (src: backend/internal/server/handler_admin_users.go#Server.adminUserDetailFor)

## Edge cases

1. A PATCH that both disables and demotes the only active administrator is refused by the handler's pre-check before any write. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser)

> [!question] No test pins this.
2. A deleted user's tickets go back to the queue. (test: backend/internal/server/deleted_user_test.go#TestDeleteUser_ReturnsTheirOpenTicketsToTheQueue)
3. A key whose scopes the new role may not hold is deleted, and the others stay. (test: backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_DemotionRevokesKeysOutsideTheRole) (the nil-ceiling case, in which no key survives, is pinned by TestSetRoleUnlessLastAdmin_NilCeilingMeansNoKeySurvives)
4. A lookup with a `q` of one character is refused as `400 bad_request`. (src: backend/internal/server/handler_admin_users.go#Server.handleLookupUsers) (test: backend/internal/server/handler_user_lookup_test.go#TestUserLookup_IsBounded)
5. A lookup where most matches are disabled still returns ten in order, without repeats. (test: backend/internal/server/handler_user_lookup_test.go#TestUserLookup_MostlyDisabledMatchesStillAnswerTenInOrderWithoutRepeats)
6. A `per_page` above 200 is clamped to 200. (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PerPageIsClamped)
7. A machine credential cannot delete or lock out an administrator. (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_CannotDeleteOrLockOutAnAdministrator)
8. A `PATCH` with `disabled: false` on an account that is already enabled writes nothing and asks for no proof. (test: backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_DisabledFalseOnAnEnabledAccountWritesNothing)
9. An administrator's MFA reset does not reset the failed-attempt counter or the lock time; `UnlockUser` does (see [[mfa-totp]]). (src: backend/internal/domain/user/service.go#Service.ResetMFA)
> [!question] No test pins this.

## Flows

```mermaid
stateDiagram-v2
    [*] --> Active: created (admin create, SAML or OIDC JIT, signup verify)
    Active --> Disabled: PATCH disabled true (keys, sessions, grants, approvals end)
    Disabled --> Active: PATCH disabled false (keys stay deleted)
    Active --> Deleted: DELETE (soft; keys, sessions, grants end; tickets unassigned)
    Disabled --> Deleted: DELETE
    Deleted --> [*]: row kept; address released only by admin create or SAML provisioning
```

Caption: the life of an account row. Drawn from `Service.Disable`, `Service.Enable`, `Service.SoftDelete` and `Store.CreateReleasingDeleted` (src: backend/internal/domain/user/service.go#Service.SoftDelete). Creation paths are listed in [[data-identity-and-sessions#users]].

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/admin/users` | listUsers | an administrator; a key with `users:read` (`AdminUsers`) |
| POST | `/api/v1/admin/users` | createUser | an administrator's session behind a fresh proof (`AdminUsersWrite`) |
| GET | `/api/v1/admin/users/{id}` | getUser | an administrator; a key with `users:read` (`AdminUsers`) |
| PATCH | `/api/v1/admin/users/{id}` | updateUser | an administrator's session; a fresh proof for the changes in rule 8 (`AdminUsersWrite`) |
| DELETE | `/api/v1/admin/users/{id}` | deleteUser | an administrator's session (`AdminUsersWrite`) |
| POST | `/api/v1/admin/users/{id}/password` | adminResetPassword | an administrator's session behind a fresh proof (`AdminUsersWrite`) |
| GET | `/api/v1/admin/users/{id}/passkeys` | adminListPasskeys | an administrator's session (`AdminOtherSession`) |
| DELETE | `/api/v1/admin/users/{id}/passkeys/{credId}` | adminDeletePasskey | an administrator's session behind a fresh proof (`AdminUsersWrite`) |
| GET | `/api/v1/admin/users/{id}/connections` | adminListUserConnections | an administrator's session (`AdminConnections`) |
| DELETE | `/api/v1/admin/users/{id}/connections` | adminDeleteUserConnections | an administrator's session behind a fresh proof (`AdminConnections`) |
| DELETE | `/api/v1/admin/users/{id}/connections/{grantId}` | adminDeleteUserConnection | an administrator's session behind a fresh proof (`AdminConnections`) |
| GET | `/api/v1/staff` | listAssignableStaff | staff and administrators, with the tickets resource (`PeopleStaffList`) |
| GET | `/api/v1/users/lookup` | lookupUsers | staff and administrators, a session only (`PeopleLookup`) |
| PATCH | `/api/v1/me/appearance` | updateAppearance | every signed-in person, a session only (`AccountAppearance`) |
| PATCH | `/api/v1/me/email-preferences` | updateEmailPreferences | staff and administrators, a session only (`AccountEmailPreferences`) |
| PATCH | `/api/v1/me/password` | changePassword | every signed-in person, a session only (`AccountSecurity`) |

Capability rows are in `backend/internal/domain/capability/table.go`; the route mapping is `RouteCaps` in `backend/internal/domain/capability/routes.go#RouteCaps`. The routes are `backend/internal/server/routes.go#Server.adminRouter` and `Server.meRouter`. The `/users` group inside `adminRouter` applies `RequireResource(users)`; the write routes apply `DenyMachineCredentials`.

Response shapes. `POST /admin/users` answers `201` with the account's `user.User` JSON. `PATCH /admin/users/{id}` answers `200` with the detail view. The password reset, the delete and the passkey delete answer `204`. The admin read's shape is a summary of `id`, `email`, `display_name`, `role`, `disabled`, `auth_type`, `service_account`, `mfa_enabled`, `created_at` and `updated_at`; the detail adds `has_password`, `passkey_count` and `groups`. The password hash, MFA secret and session epoch are never sent (`json:"-"` on `user.User`).

### MCP tools

None for users. The MCP connections an administrator may end are described in [[mcp-connections]].

### UI

- `frontend/src/pages/admin/UsersPage.tsx` (route `/admin/users`): paged list and new-user form.
- `frontend/src/pages/admin/UserDetailPage.tsx` (route `/admin/users/$id`): the profile, the auth type, the MFA reset, the passkey list, enable and disable, delete, password reset, groups and connections.
- `frontend/src/pages/admin/RolesPage.tsx`: the three roles and a role dropdown.
- `frontend/src/pages/AccountPage.tsx` (route `/account`): the person's own password, factors, theme and email switches.

![Users list with name, email, role, login method and joined date, one account marked Disabled](../../assets/screenshots/07-admin-users.png)

*Screen: users, signed in as Alex Rivera (admin), main seed. Shot 07-admin-users.png, captured at 886631b18f9b.*

## Configuration

Settings keys: `staff_can_create_api_keys` and the key ceilings are read by the key routes, not here. `allowed_email_domains` is not checked by admin create (rule 5).

Environment variables: none read by this chapter.

## Events and audit

Audit entries written for the user operations this chapter covers. A person's own factor changes write more entries on the user entity (`passkey_removed`, `mfa_replaced`, `sessions_revoked_by_owner`, and `connections_revoked` with reason `owner_factor_change`); those are listed in [[mfa-totp]], [[passkeys]] and [[sessions-and-jwt]]. (src: backend/internal/database/userstore/factor_change.go#writeAudit)

| Action | Written by | When |
|---|---|---|
| `api_keys_revoked` | `userstore.lifecycleWrite` | a disable, delete, role change or password reset (with revoke) deletes keys; `key_revocation_reason` names the cause |
| `connections_revoked` | `connection.UserRevokedEntry` through `lifecycleWrite` | MCP grants end for any of the same operations |
| `user.role_changed` | `userstore.Store.writeRoleChanged`, called by `SetRoleUnlessLastAdmin` | a role change that applied, in the change's transaction; `before.role`, `after.role`, `after.cc_grants_widened`, `after.cc_grants_narrowed` (see [[copy-recipients]]) |
| `mfa_reset` | `Service.ResetMFA` | an administrator's MFA reset |
| `password_reset_by_admin` | `Service.AdminResetPassword` | an administrator's password reset |
| `passkey_removed_by_admin` | `Service.AdminRemovePasskey` | an administrator removes a passkey |
| `email_released` | `Service.releaseAudit` | a deleted account gives up its address |
| `replaced_deleted_user` | `Service.releaseAudit` | the new account that took the address |
| `saml_relinked` | `Service.upsertSAMLOnce` | a SAML sign-in relinks a subject (see [[saml]]) |

Create, profile edit, disable, enable and delete write no audit row of their own. The rows above and the key and connection rows describe them. The key and connection rows of the lifecycle operations (`lifecycleWrite`) are written inside the transaction that makes the change. The other rows are written after the change, best effort: a failed write is logged and the request still succeeds ([[adr-0005-account-audit-best-effort]]).

Events: none raised by user operations.

## Security notes

- **Keys cannot write users.** Every write route refuses a machine credential at the route (rule 3). Group membership and scope writes count as user writes and are session-only too.
- **Fresh proof.** Changes that could widen access, or that restore a second factor, need a proof no older than 15 minutes. A disable does not (rule 8).
- **Sessions end on every access change.** Disable, delete, role change, password reset and MFA reset each bump `session_epoch` and delete sessions in the same statement (rules 11, 13, 17, 20, 21). Passkey removal ends them in one transaction (rule 23). A session minted under the old epoch does not load.
- **Keys do not come back.** A re-enabled account gets no keys back (rule 12).
- **Last administrator.** Refused in the statement, under a lock on every active administrator row (rule 10). The guard counts administrators, not ways to sign in; see [[idp-lockout-guard]].
- **Address takeover.** The address of a deleted account is released only by an administrator's create and by SAML provisioning, and only when the new account needs it. The old row keeps its id (rule 6).

## Tests that pin it

- `backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved`: disable, demote and delete of the only administrator are `400`.
- `backend/internal/server/handler_admin_users_stepup_test.go#TestAdminUserPatch_StepUp`: which PATCH bodies ask for a proof, and that a refusal writes nothing.
- `backend/internal/server/handler_keys_cannot_write_users_test.go#TestKeysCannotWriteUsers_EveryRouteRefusesAKey`: keys are refused on every write.
- `backend/internal/database/userstore/key_lifecycle_test.go#TestSetRole_LastAdminRefusalRevokesNothing`: a refused role change deletes no key.
- `backend/internal/server/handler_disabled_credentials_test.go#TestReEnabledUser_APIKeyStaysGone`: re-enable does not restore keys.
- `backend/internal/domain/user/audit_test.go#TestResetMFA_ClearsPasskeysToo`: MFA reset clears passkeys.

## Rebuild checklist

- [ ] C1 tables listed and linked: `users`, `api_keys`, `sessions`, `oauth_grants`, `oauth_authorization_requests`, `webauthn_credentials`, `tickets`, `audit_log`.
- [ ] C2 routes listed with operationId and capability cell (see Interfaces).
- [ ] C3 MCP twins: none for user routes.
- [ ] C4 settings keys linked; no environment variable.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit listed (see Events and audit).
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: [[adr-0009-credentials-follow-owner]] (keys and connections end with the owner's authority), [[adr-0010-fresh-proof-for-credentials]] (the proof window).
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: the last-administrator statements; the per-operation effects table is rule-by-rule above; the step-up conditions are rule 8.

## Open questions

> [!question] The comment on `handleUpdateUser` reads "Before the machine check as well, so a session and an API key meet the same checks in the same order: a malformed body is a 400 to both." The route `PATCH /{id}` is wrapped in `DenyMachineCredentials`, which answers a key `session_required` (`403`) before the handler runs.

