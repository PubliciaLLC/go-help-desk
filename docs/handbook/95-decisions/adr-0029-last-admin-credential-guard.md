---
title: "ADR-0029: The last-administrator guard counts administrators, not the ways they sign in"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/queries/users.sql
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/sso_guard.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/routes.go
  - backend/internal/server/handler_admin_sso_guard.go
design_sections:
  - "User Management (Admin)"
  - "Passkeys (WebAuthn)"
  - "Identity provider lockout guard (#300)"
migrations:
  - "000041"
openapi_tags: []
aliases: [ADR-0029, last administrator guard, last admin credential guard]
---
# ADR-0029: The last-administrator guard counts administrators, not the ways they sign in

- **Decision status:** Proposed
- **Date:** 2026-09-26 (the recorded-decision bullet first appears in `.claude/CLAUDE.md` in commit 2da52897; the guard itself is older). (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- **Decided by:** not recorded. No ruling is written down in DESIGN.md or CLAUDE.md. The commit that added the bullet is authored by the repository owner, but its message records no ruling.

## Context

Three administrative removals can strand an instance: disabling an administrator, deleting one, or demoting one. Setup does not reopen once any user row exists, so an instance with no active administrator cannot be administered again. DESIGN states this rule and the reason for it. (spec: DESIGN.md, section "User Management (Admin)") The setup gate counts every row, not every live account. (src: backend/queries/users.sql:570) (src: backend/internal/domain/user/service.go#Service.HasUsers)

The guard is three SQL statements. Each one checks the count of other active administrators and writes the change in the same statement. (src: backend/queries/users.sql:308) (src: backend/queries/users.sql:412) (src: backend/queries/users.sql:449) The Go store runs each one in a transaction, with a second sweep of the keys and of the MCP connections the statement could not see, and writes an audit entry in that transaction when keys or connections were deleted. A role change that applies also writes a `user.role_changed` entry there (#737), with the role before and after and counts of the account's copy rows that moved tier; it is written from what the statement itself read, so the lock order is unchanged. (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite) The read-then-write version was replaced after a measured race that left zero administrators. (src: backend/queries/users.sql:308)

`.claude/CLAUDE.md` records the guard as a decision, and it names the limit of the guard. The guard "does not cover credentials, and that is correct only while a password is always a way in." (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") DESIGN says the same. (spec: DESIGN.md, section "Passkeys (WebAuthn)")

### What the guard covers

- Disabling an active administrator, deleting one, and demoting one to any role other than `admin`. (src: backend/queries/users.sql:449)
- Nothing else. The count is skipped for a promotion to `admin`. A promotion is still refused for a deleted target (Rule 3), and the database refuses it for a service account (Rule 11). (src: backend/queries/users.sql:449)

### What the guard does not cover

- **Credentials.** The statements do not look at a password, a second factor or a passkey. Removing an administrator's MFA, passkeys or sign-in method is not refused by the guard. The admin MFA and passkey removal routes do not call a guarded statement. (src: backend/queries/users.sql:742) (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (src: backend/internal/domain/user/service.go#Service.ResetMFA)
- **Federated reachability.** Turning off SAML or OIDC can leave an administrator with no way to sign in. A separate check refuses that settings change. It is not part of the guarded statements. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) (src: backend/internal/domain/user/sso_guard.go#ErrWouldOrphanInstance) (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
- **Console recovery.** The `reset-factors` and `unlock` commands clear factors. `unlock` also sets a generated password on the account and prints it once. Neither calls a guarded statement. (src: backend/cmd/server/resetfactors.go#resetFactors) (src: backend/cmd/server/unlock.go#unlock)
- **Password removal.** No production path found in the code clears an existing password hash. Every password write takes a hash of a validated password of at least `MinPasswordLength` characters. A row created with no password never had a hash (see the next section). (src: backend/internal/domain/user/service.go#Service.AdminSetPassword) (src: backend/internal/domain/user/service.go#ValidatePassword) (src: backend/internal/domain/user/service.go#MinPasswordLength)

### The count is administrators, not administrators who can sign in

The guard counts rows with `role = 'admin'`, `deleted_at IS NULL` and `disabled = FALSE`. It does not check that the row has a password, a factor or a federated subject. (src: backend/queries/users.sql:308)

Two kinds of account make an administrator who has no password:

1. `POST /admin/users` with `role` set to `admin` and no `password`. `User.Validate` accepts the `admin` role. `Service.newUser` stores no hash when the password is empty. (src: backend/internal/server/handler_admin_users.go#Server.handleCreateUser) (src: backend/internal/domain/user/user.go#User.Validate) (src: backend/internal/domain/user/service.go#Service.newUser)
2. A federated account. Just-in-time SAML provisioning (`upsertSAMLOnce`) and OIDC provisioning (`UpsertOIDCUser`) create a `user` row with no password. A later role change to `admin` does not check for a password. (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) (src: backend/internal/domain/user/service.go#Service.SetRole)

An account with no password cannot sign in with one. An empty hash cannot match a password. `Service.compare` is `bcrypt.CompareHashAndPassword`, which returns an error for an empty hash. This is library behaviour and no test here checks it. (src: backend/internal/domain/user/service.go#Service.compare)

DESIGN acknowledges password-less local accounts and says the forgot-password flow does not reach them. (spec: DESIGN.md, section "Forgot password (#451)") The test that covers the SSO guard builds an administrator who signs in only through OIDC. It makes that administrator the last one by demoting the password administrator with `SetRole`, and the guard allows the demotion. (test: backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance)

A password-less administrator can be recovered by the console `unlock` command (which sets a generated password), by another administrator's password reset, or by a federated sign-in that still works. If the last sign-in-capable administrator is removed by a guarded statement, nothing in the guard stops it, and the instance can be left with no one who can sign in. The console `reset-factors` command does not set a password. (src: backend/cmd/server/resetfactors.go#resetFactors)

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption.

## Decision

The last-administrator guard refuses to remove the last active administrator (`role = 'admin'`, live, not disabled) by disabling, deleting or demoting. It decides this in the same statement that writes. It deliberately does not refuse removals of credentials, and it does not check that the remaining administrators can sign in. CLAUDE.md records that choice as correct only while a password is always a way in. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")

Rules, as the code applies them:

1. An administrator is "active" when `role = 'admin'`, `deleted_at IS NULL` and `disabled = FALSE`. (src: backend/queries/users.sql:308)
2. Disable and delete are refused when no active administrator other than the target exists. A demotion is refused by the same count, but only when the new role is not `admin`. The count excludes the target by id. (src: backend/queries/users.sql:308)
3. The target must be live (`deleted_at IS NULL`) in all three statements. A deleted target is refused, including a promotion to `admin`. (src: backend/queries/users.sql:449) (test: backend/internal/database/userstore/last_admin_race_test.go#TestGuardedWrites_RefuseADeletedTarget)
4. The statement locks every active administrator row (`FOR UPDATE`, ordered by id) before it counts. Two removals that run together serialise, and the second one sees the first. (src: backend/queries/users.sql:308) (test: backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals)
5. When a removal applies, its statement also ends the target's sessions, MCP connections and pending approvals in the same transaction. A disable or delete deletes all of the target's API keys. A role change deletes only the keys whose scopes fall outside the new role's ceiling. This is not part of the guard. It is the same change. (src: backend/queries/users.sql:308) (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)
6. A refused removal reports one of three reasons. A missing or deleted target is `ErrNotFound`. A service account is `ErrServiceAccount`. Any other refusal is `ErrLastAdmin`. (src: backend/internal/domain/user/service.go#Service.refusalFor) (test: backend/internal/server/admin_edit_isolation_test.go#TestUserService_ARefusalNamesTheRightReason) The test does not cover the service-account answer.
7. `ErrLastAdmin` wraps `ErrValidation`. The HTTP answer is `400` with code `bad_request` and the message "invalid input: this is the only administrator, so it cannot be disabled, demoted or deleted". (src: backend/internal/domain/user/service.go#ErrLastAdmin) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved)
8. On `PATCH /admin/users/{id}`, the handler first lists active administrators and refuses with `ErrLastAdmin` when there is one or none. This is a check ahead of the writes. It is only for an active administrator who is being disabled or demoted. The statement is the authority. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (test: backend/internal/server/handler_admin_data_integrity_test.go#TestPatchUser_LastAdminRefusalClearsNothingFirst)
9. A refused removal changes nothing: no key, session, connection or audit entry. The key and session deletes are CTEs over the rows the update returned. For a role change they also cover the row that already holds the role (`held`), which is why a no-op can still delete keys outside the role's ceiling. (src: backend/queries/users.sql:449) (test: backend/internal/domain/user/keyrevocation_test.go#TestSetRole_LastAdminRefusalRevokesNothing) The domain test runs against a fake store that re-implements the guard in Go. It does not test the SQL. (src: backend/internal/domain/user/service_test.go#fakeUserStore)
10. Setting the role an account already holds is not a refusal. The statement changes no role and ends no session or connection. It still deletes a key outside the role's ceiling (Rule 9). The service returns nil. (src: backend/internal/domain/user/service.go#Service.SetRole) (test: backend/internal/database/userstore/connection_lifecycle_reverse_test.go#TestRoleChange_ToTheSameRoleIsANoOp)
11. A service account cannot hold the `admin` role. The database CHECK `users_service_account_inert` refuses the row. The guard never counts a service account. (src: backend/internal/database/migrations/000041_oauth_client_service_users.up.sql:10)

```mermaid
sequenceDiagram
    participant Admin as Administrator
    participant H as Server.handleUpdateUser
    participant S as user.Service
    participant DB as Guarded statement (Postgres)
    Admin->>H: PATCH disabled true or role change
    H->>S: ListActiveAdmins (only when disabling or demoting an active admin)
    alt one or no active administrator
        H-->>Admin: 400 bad_request (ErrLastAdmin)
    end
    H->>S: Disable or SetRole
    S->>DB: one transaction: lock admins, count others, write, end sessions
    alt not applied
        S->>S: refusalFor reads the row
        S-->>H: ErrNotFound, ErrServiceAccount or ErrLastAdmin
    end
```

Figure: the PATCH path. DELETE calls `Service.SoftDelete` without the list check. Both end in the same statement.

## Consequences

- The guard prevents the instance from losing its last administrator through a role change, a disable or a delete. Those are the cases that strand an instance today.
- The guard does not prevent the instance from losing its last sign-in method. Passwordless sign-in is not built. Passkeys here are a second factor asserted after the password, and the passkey login routes refuse a request without a password-authenticated session. (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginStart) (spec: DESIGN.md, section "Passkeys (WebAuthn)") So the trigger for the fourth case has not yet happened.
- When passwordless sign-in is added, the guard must grow a credential case in the same change. CLAUDE.md and DESIGN both require this. (doc: .claude/CLAUDE.md, section "Recorded architecture decisions") (spec: DESIGN.md, section "Passkeys (WebAuthn)")
- Whether an administrator without a sign-in method is a stranding risk today is open. See the question callouts below.

> [!question] Is "a password is always a way in" a rule, or an assumption?
> CLAUDE.md says the guard is "correct only while a password is always a way in." The code allows an administrator with no password in two ways (see Context). DESIGN acknowledges password-less local accounts and federated accounts with no password. The guard does not count sign-in ability, so an instance can have administrators who cannot sign in and still pass the guard. Owner decision needed: either the rule becomes "an administrator must have a password or a working federated sign-in" (and the creation and promotion paths are changed), or the guard counts only administrators who can sign in, or the current state is accepted and recorded as an accepted risk in [[accepted-risks]].

> [!question] No test pins this.
> No test asserts that the guard counts only administrators who can sign in. No test asserts that a password-less administrator can or cannot be created through `POST /admin/users`.

> [!question] No test pins this.
> When no active administrator exists at all, the SQL refuses a disable, delete or demotion of any live target, including a staff account, because the count is over other administrators. The domain fake refuses only an administrator target. No test pins the zero-administrator case.

> [!question] No test pins this.
> No test asserts that a promotion to `admin` is never refused by the guard. The promotion path is covered only by the fake store and by handler tests that send `role: admin` with no assertion about the guard.

## Tests that pin it

- `backend/internal/server/last_admin_test.go#TestLastAdministrator_CannotBeRemoved`: over HTTP, a sole administrator cannot be disabled, demoted or deleted; each answers `400`.
- `backend/internal/server/last_admin_test.go#TestAdministrator_CanBeRemovedWhenAnotherRemains`: an administrator is demotable when another administrator remains.
- `backend/internal/database/userstore/last_admin_race_test.go#TestLastAdminGuard_SerialisesTwoRemovals`: two concurrent removals of the two administrators leave one. It needs `TEST_DATABASE_URL` and was not run for this note.
- `backend/internal/database/userstore/last_admin_race_test.go#TestGuardedWrites_RefuseADeletedTarget`: a deleted account cannot be disabled, demoted, promoted or deleted again.
- `backend/internal/server/handler_admin_data_integrity_test.go#TestPatchUser_LastAdminRefusalClearsNothingFirst`: a refused PATCH with `reset_mfa` clears no factor.
- `backend/internal/server/admin_edit_isolation_test.go#TestUserService_ARefusalNamesTheRightReason`: a missing or deleted account is not reported as the last administrator.
- `backend/internal/domain/user/keyrevocation_test.go#TestSetRole_LastAdminRefusalRevokesNothing`: the service refuses a demotion, disable and delete of the sole administrator and revokes nothing (fake store).
- `backend/internal/database/userstore/connection_lifecycle_reverse_test.go#TestRoleChange_ToTheSameRoleIsANoOp`: setting the same role ends no connection, session or key.
- `backend/internal/server/sole_admin_self_recovery_test.go#TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor`: a sole administrator with no working factor can still sign in with the password and reach enrolment. This is why the guard does not need a factor case.
- `backend/internal/server/handler_admin_sso_guard_test.go#TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance`: saving an OIDC setting that would leave no sign-in-capable administrator is refused with `400`.
- `backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins`: which administrators lose sign-in ability for a given provider state.

## Do not "fix"

- Do not move the count out of the statement and into Go. The read-then-write version was replaced after it left zero administrators in measured runs. (src: backend/queries/users.sql:308)
- Do not add a factor or credential check to the guard in order to protect the last administrator from a second-factor reset. Recovery depends on enrolment staying reachable without a factor. (test: backend/internal/server/sole_admin_self_recovery_test.go#TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor)
- Do not add passwordless sign-in without the fourth case of the guard, in the same change. (spec: DESIGN.md, section "Passkeys (WebAuthn)")
- Do not treat the domain fake store as the reference for the guard. Its refusal rule is narrower than the SQL. (src: backend/internal/domain/user/service_test.go#fakeUserStore)
- Do not use the raw store methods `Store.Update`, `Store.SoftDelete` or `Store.Disable` to change a role, delete or disable a person. They bypass the guard and the key and connection revocation. The store interface comment says so. (src: backend/internal/domain/user/store.go#Store)

## Sources

- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- (spec: DESIGN.md, section "User Management (Admin)")
- (spec: DESIGN.md, section "Passkeys (WebAuthn)")
- (spec: DESIGN.md, section "Identity provider lockout guard (#300)")
- (spec: DESIGN.md, section "Forgot password (#451)")
- (src: backend/queries/users.sql:308)
- (src: backend/queries/users.sql:412)
- (src: backend/queries/users.sql:449)
- (src: backend/internal/domain/user/service.go#Service.refusalFor)
- (src: backend/internal/domain/user/service.go#ErrLastAdmin)
- (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
- (src: backend/internal/database/userstore/userstore.go#Store.lifecycleWrite)
- (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser)
- (src: backend/internal/server/routes.go#Server.meRouter)
