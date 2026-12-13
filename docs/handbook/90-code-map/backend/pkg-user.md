---
title: "Package user"
type: package
area: code-map
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/user/**
design_sections:
  - Users & Roles
  - User Management (Admin)
  - Authentication
migrations: []
openapi_tags: []
aliases: [user package, accounts package]
---
# Package user

`backend/internal/domain/user`

## Responsibility

The package owns accounts: the user type and its three roles, creating and updating users, passwords (hashing, the length rule, expiry and rehash), the second factor (TOTP enrolment, verification, and the failed-attempt lock), federated sign-in records for SAML and OIDC, disabling and deleting, and the rule that an instance cannot lose its last administrator or its last way to sign in. It is the largest service in the domain after `ticket`. This note covers the parts read for it; the rest is named in Tests.

**Spec:** `DESIGN.md`, sections "Users & Roles", "User Management (Admin)" and "Authentication". DESIGN.md wins on conflict. The feature chapters are [[users-and-user-management]], [[local-auth-and-passwords]], [[mfa-totp]] and [[idp-lockout-guard]] (the lockout guard chapter is [[idp-lockout-guard]]).

## Imports

- Allowed: `internal/domain/audit` (the audit writer), `github.com/jackc/pgx/v5/pgconn` (recognising a unique-constraint violation; [[layering-and-dependencies]] rule 15), `github.com/pquerna/otp` with its `totp` and `hotp` subpackages (TOTP codes; `totp.go` matches a code to a time step with `hotp`), `golang.org/x/crypto/bcrypt`, `golang.org/x/net/idna` (the ASCII form of a domain), `net/mail`, `unicode/utf8` (`user.go`), `log/slog`, `sync` and `github.com/google/uuid`. `sso_guard.go` imports only `fmt` and `factor_change.go` only `errors`. `connection_reasons.go` defines the reason strings used when connections end; it imports nothing from the module.
- Forbidden: the database and the server. The store is the `Store` interface.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Role` | type | `admin`, `staff` or `user`. (src: backend/internal/domain/user/user.go#Role) |
| `RoleAdmin`, `RoleStaff`, `RoleUser` | const | The three role values. (src: backend/internal/domain/user/user.go#RoleAdmin) |
| `User` | type | The account, with role, disabled and deleted state, and the service-account flag. (src: backend/internal/domain/user/user.go#User) |
| `User.IsActive` | method | Neither disabled nor soft-deleted (src: backend/internal/domain/user/user.go#User.IsActive) |
| `User.CanReceiveStaffMail` | method | Active, not a service account, has an address, and the role is staff or admin. Every staff-mail recipient passes it, when the mail is queued and again when it is sent (src: backend/internal/domain/user/user.go#User.CanReceiveStaffMail) |
| `Store` | interface | The persistence the service calls; `userstore` implements it (src: backend/internal/domain/user/store.go#Store) |
| `Theme`, `ThemeLight`, `ThemeDark`, `ThemeDevice`, `Theme.Valid` | type, const, method | `light`, `dark` and `device`, and `Valid`, which accepts only those three (src: backend/internal/domain/user/user.go#Theme) (src: backend/internal/domain/user/user.go#Theme.Valid) |
| `ValidateEmail` | func | Checks and normalises an address. (src: backend/internal/domain/user/user.go#ValidateEmail) |
| `User.Validate` | method | Checks the user's fields before a write. (src: backend/internal/domain/user/user.go#User.Validate) |
| `IsLocalAuthAllowed`, `MaySignInWithoutSAML` | funcs | Whether a role may sign in with a local password when SAML is on. (src: backend/internal/domain/user/user.go#IsLocalAuthAllowed) (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) |
| `StrandedAdmins` | func | The administrators who would be left without a way to sign in. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) |
| `ErrWouldOrphanInstance` | var | The refusal from the SSO guard. (src: backend/internal/domain/user/sso_guard.go#ErrWouldOrphanInstance) |
| `ErrLastAdmin`, `ErrServiceAccount`, `ErrNotFound`, `ErrValidation` | vars | Refusals of the service. (src: backend/internal/domain/user/service.go#ErrLastAdmin) |
| `ErrInvalidCredentials`, `ErrUserDisabled`, `ErrPasswordResetRequired`, `ErrEmailTaken`, `ErrAccountLinkRefused`, `ErrDomainNotAllowed`, `ErrSubjectRequired`, `ErrEmailRequired` | vars | The sign-in and federation refusals. `VerifyPasswordForSignIn` returns the account with `ErrInvalidCredentials`, `ErrUserDisabled`, `ErrLocalAuthNotAllowed` or `ErrPasswordResetRequired`, so the caller can name it in its own log. (src: backend/internal/domain/user/service.go#ErrInvalidCredentials) (src: backend/internal/domain/user/service.go#ErrAccountLinkRefused) |
| `KeyCeiling` | type | The scopes an API key owned by a role may hold, handed to `NewService` because this package cannot import `auth`, which owns the table. It is required: `NewService` panics without one. (src: backend/internal/domain/user/service.go#KeyCeiling) |
| `PasswordProof`, `ErrCurrentPasswordChanged`, `ErrSessionStale` | type, vars | What a password change is judged against: the hash that was checked, the session epoch and the caller's session. (src: backend/internal/domain/user/service.go#PasswordProof) |
| `MinPasswordLength`, `MaxPasswordLength` | const | 8 and 72. (src: backend/internal/domain/user/service.go#MinPasswordLength) (src: backend/internal/domain/user/service.go#MaxPasswordLength) |
| `ValidatePassword`, `CheckNewPassword`, `ErrPasswordTooShort`, `ErrPasswordTooLong` | funcs, vars | The length rule (`ErrPasswordTooShort` and `ErrPasswordTooLong` are its two refusals), and the rule with the blank check for a new password. (src: backend/internal/domain/user/service.go#ValidatePassword) (src: backend/internal/domain/user/service.go#CheckNewPassword) |
| `ProductionBcryptCost` | const | 12. (src: backend/internal/domain/user/service.go#ProductionBcryptCost) |
| `MFAMaxFailedAttempts`, `MFALockDuration` | const | 5 failed codes, and a 15-minute lock. (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (src: backend/internal/domain/user/service.go#MFALockDuration) |
| `Service.ClaimMFAAttempt` | method | The second-factor throttle. One statement spends an attempt and sets or clears the lock; the handlers call it BEFORE the code is checked. Returns `ErrMFALocked` ("too many incorrect codes; try again later") once the budget is spent (src: backend/internal/domain/user/service.go#Service.ClaimMFAAttempt) (src: backend/queries/users.sql:859). |
| `ErrMFALocked` | var | The refusal from `ClaimMFAAttempt` while the lock holds (src: backend/internal/domain/user/service.go#ErrMFALocked). |
| `ErrLocalAuthNotAllowed` | var | A correct password on an account that must sign in by SAML. The sign-in handler answers it as a wrong password (src: backend/internal/domain/user/service.go#ErrLocalAuthNotAllowed). |
| `ErrMFACodeUsed`, `ErrMFANotEnabled`, `ErrMFAInvalidCode` | vars | `ErrMFACodeUsed`: the code is right but its time step was already accepted. `ErrMFANotEnabled`: the account has no MFA. `ErrMFAInvalidCode`: a wrong code, or an empty stored secret (src: backend/internal/domain/user/service.go#ErrMFACodeUsed) (src: backend/internal/domain/user/service.go#ErrMFANotEnabled) (src: backend/internal/domain/user/service.go#ErrMFAInvalidCode). |
| `Service` | type | The account service. (src: backend/internal/domain/user/service.go#Service) |
| `NewService` | func | Builds the service with options (bcrypt cost, audit store, logger, password expiry). (src: backend/internal/domain/user/service.go#NewService) |
| `Service.Create`, `CreateByAdmin` | methods | Create an account. (src: backend/internal/domain/user/service.go#Service.Create) |
| `Service.SetRole`, `Disable`, `Enable`, `SoftDelete` | methods | Change role, disable and enable, and soft-delete. (src: backend/internal/domain/user/service.go#Service.SetRole) |
| `Service.SetPassword`, `VerifyPassword`, `VerifyPasswordForSignIn` | methods | Set a password, and check one for sign-in. `VerifyPasswordForSignIn` takes `samlEnabled` and returns `ErrLocalAuthNotAllowed` for a correct password on an account that must use SAML (src: backend/internal/domain/user/service.go#Service.VerifyPasswordForSignIn) (src: backend/internal/domain/user/service.go#Service.verifyPassword) |
| `Service.GenerateMFASecret`, `ConfirmMFAEnrollmentChange`, `VerifyMFACodeSecret`, `ResetMFA`, `ClearMFAFailures` | methods | The TOTP enrolment and checks. `GenerateMFASecret` makes a key and its URL without storing it, and refuses a service account and (without `allowReenroll`) an account that already has MFA. The owner's enrolment goes through `ConfirmMFAEnrollmentChange`, and sign-in through `VerifyMFACodeSecret`, which also returns the secret the code was checked against. `EnrollMFA`, `ConfirmMFAEnrollment`, `ConfirmMFAEnrollmentWith`, `VerifyMFACode`, `CheckMFALock`, `RecordMFAFailure` and `Update` no longer exist (#738) (src: backend/internal/domain/user/service.go#Service.GenerateMFASecret) (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (src: backend/internal/domain/user/service.go#Service.ResetMFA) |
| `Service.AdminSetPassword`, `AdminResetPassword`, `SetPassword`, `HashPassword`, `UpdateProfile`, `ValidateDisplayName` | methods, func | An administrator sets a password (no check that it differs; a service account is refused; the password is checked as `CheckNewPassword`), the owner's own change under a `PasswordProof`, a hash for another package (`passwordreset` uses it), and the profile edits. (src: backend/internal/domain/user/service.go#Service.AdminResetPassword) (src: backend/internal/domain/user/service.go#Service.SetPassword) |
| `Service.GetByEmail`, `GetByID`, `GetByIDs`, `List`, `SearchAdmin`, `LookupRequesters`, `LookupRequesterByID`, `LookupRequesterByEmail`, `ListActiveAdmins`, `ListStaffNames`, `HasUsers`, `AccountsOnOldPasswordHash` | methods | Reads. `LookupRequester*` are the requester picker's lookups. (src: backend/internal/domain/user/service.go#Service.SearchAdmin) |
| `IsEmailDomainAllowed`, `ASCIIDomain` | funcs | The allowed-domains test (empty list allows every address) and the ASCII form of a domain. The ticket package uses the first for copy conversion. (src: backend/internal/domain/user/service.go#IsEmailDomainAllowed) |
| `Service.UpsertSAMLUser`, `UpsertOIDCUser`, `UpsertFederatedUser`, `GetBySAMLSubject`, `GetByOIDCSubject` | methods | Federated account records. `UpsertFederatedUser` is `UpsertSAMLUser`. A new federated account is a `user` role. (src: backend/internal/domain/user/service.go#Service.UpsertSAMLUser) (src: backend/internal/domain/user/service.go#Service.UpsertOIDCUser) |
| `Service.RemoveOwnPasskey`, `AdminRemovePasskey`, `RecordPasskeyCloneSuspected` | methods | Passkey removal and the clone record. (src: backend/internal/domain/user/service.go#Service.RecordPasskeyCloneSuspected) (src: backend/internal/domain/user/service.go#Service.RemoveOwnPasskey) |
| `Service.EndRestrictedSessions`, `Service.FactorHoldersByRole` | methods | Ends the restricted sessions of an account (the cleanup screen's end), and counts the accounts that hold a factor, by role (src: backend/internal/domain/user/service.go#Service.EndRestrictedSessions) (src: backend/internal/domain/user/service.go#Service.FactorHoldersByRole) |
| `FactorChangeEnds`, `FactorChangeResult`, `EndUnverifiedResult` | type | The owner's two boxes, what a factor change did, and what ending the restricted sessions did (src: backend/internal/domain/user/factor_change.go#FactorChangeEnds) (src: backend/internal/domain/user/factor_change.go#FactorChangeResult) (src: backend/internal/domain/user/factor_change.go#EndUnverifiedResult) |
| `ErrLastPasskeyRequired`, `ErrNoSecondFactor`, `ErrAppsBoxNeedsVerifiedCaller` | var | The refusals of a removal that would leave the account weaker than its role allows, of an end with no factor to end over, and of an apps box asked by a restricted caller (src: backend/internal/domain/user/factor_change.go#ErrLastPasskeyRequired) |
| `ConnReasonRoleChange`, `ConnReasonDisabled`, `ConnReasonDeleted`, `ConnReasonPasswordReset`, `ConnReasonMFAReset`, `ConnReasonUnlocked`, `ConnReasonOwnerPassword`, `ConnReasonPasskeyRemoved`, `ConnReasonOwnerFactorChange` | const | The `connection_reason` of a `connections_revoked` audit entry: `role_change`, `disabled`, `deleted`, `password_reset`, `mfa_reset`, `unlocked`, `owner_password`, `passkey_removed_by_admin` and `owner_factor_change`. The owner's apps box on a factor change uses the last one (src: backend/internal/domain/user/connection_reasons.go#ConnReasonOwnerFactorChange) |
| `Service.EmailIsTaken`, `Service.GetByIDAdmin`, `Service.SetEmailPreferences`, `Service.SetTheme`, `CreateUserInput`, `EmailPreferencesPatch`, `AssignableStaff`, `PasswordExpiry`, `Option`, `WithLogger`, `ErrInvalidTheme`, `ErrRoleChanged`, `ErrMFANotStarted`, `ErrMFAAlreadyEnrolled` | methods, types, vars | The registration lookup (a deleted account counts as taken), the admin read by id, the owner's mail and theme preferences, the create input, the staff list entry, the password-expiry interface, the functional option and its logger, and the remaining refusals (src: backend/internal/domain/user/service.go#Service.EmailIsTaken) (src: backend/internal/domain/user/service.go#Service.GetByIDAdmin) (src: backend/internal/domain/user/user.go#ErrInvalidTheme) |

## Who calls it

- `internal/server` calls the service from the auth, user and admin handlers, and holds it as a concrete pointer (see [[adr-0001-concrete-service-pointers]]).
- `cmd/server` builds it and passes the store and the audit store.
- `internal/database/userstore` implements `Store`; see [[pkg-database-stores]].
- The domain packages `auth`, `catalogue`, `connection`, `dashboard`, `passwordreset`, `registration`, `ticket` and `viewer` use the `user` types and some of the service methods; `internal/middleware` and `internal/server/notify` import it too, and so do the seven store packages `authstore`, `passwordresetstore`, `sessionstore`, `setupstore`, `ticketstore`, `userstore` and `webauthnstore`.

## Rules

1. `ValidatePassword` counts bytes with `len`, not characters. It refuses fewer than 8 bytes and more than 72 bytes. (src: backend/internal/domain/user/service.go#ValidatePassword) (src: backend/internal/domain/user/service.go#MinPasswordLength)
2. `CheckNewPassword` refuses a blank password (after trimming) with `ErrValidation`, and otherwise applies `ValidatePassword`. (src: backend/internal/domain/user/service.go#CheckNewPassword)
3. `IsLocalAuthAllowed` is true when SAML is off, or when the role is `admin`. A staff or user account cannot sign in by any means other than SAML while SAML is on: a local password and OIDC are both refused, so the rule is not only about passwords (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML). For a password, `Service.VerifyPasswordForSignIn` applies the rule itself when given `samlEnabled`: a correct password on such an account returns `ErrLocalAuthNotAllowed` after spending the work a wrong password spends, so the answer and its timing do not reveal that the password was right (S-19) (src: backend/internal/domain/user/service.go#Service.verifyPassword).
4. `RoleAdmin`, `RoleStaff` and `RoleUser` are the only roles `Role.Valid` accepts. (src: backend/internal/domain/user/user.go#Role.Valid)
5. When a disable or delete is refused for the last administrator, `refusalFor` returns `ErrNotFound` for an already-deleted account, `ErrServiceAccount` for a service account, and `ErrLastAdmin` otherwise. (src: backend/internal/domain/user/service.go#Service.refusalFor)
6. `SetRole` changes the role and, in the same statement, deletes every key of the account whose scope the new role may not hold. A requester role deletes all of them. (src: backend/internal/domain/user/service.go#Service.SetRole)
7. `ProductionBcryptCost` is 12. (src: backend/internal/domain/user/service.go#ProductionBcryptCost)
8. Five failed TOTP codes lock the account's second-factor checks for 15 minutes. The gate is `Service.ClaimMFAAttempt`, which spends an attempt before the code is checked, so a correct code also spends one, and success clears the counter. The fifth attempt may still verify and sets the lock; the sixth and later get `ErrMFALocked`. The lock does not move while it holds, and when it expires the next attempt starts the count again at one. (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (src: backend/internal/domain/user/service.go#MFALockDuration) (src: backend/internal/domain/user/service.go#Service.ClaimMFAAttempt)

The count and the lock are on the user row (`mfa_failed_attempts`, `mfa_locked_until`), updated by the `ClaimMFAAttempt` statement in `backend/queries/users.sql`. The service methods `CheckMFALock` and `RecordMFAFailure`, the racy check-then-record pair that `ClaimMFAAttempt` replaced, no longer exist; the `Store` interface still declares `RecordMFAFailure` and `GetMFALock`, and `backend/queries/users.sql` still has the `RecordMFAFailure` statement (src: backend/internal/domain/user/store.go#Store). `ClearMFAFailures` resets the count and the lock (src: backend/internal/domain/user/service.go#Service.ClearMFAFailures).

> [!question] DESIGN.md, section "Rate limits (#621)", says the MFA failed-attempt count is on the user row "with its own escalating lock". The code has a fixed lock: `MFALockDuration` is a constant 15 minutes and nothing escalates. The code is stated here; the design text is not changed by this note.

9. `StrandedAdmins` returns the administrators who would have no working way to sign in, given whether SAML and OIDC are reachable. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
10. `ConfirmMFAEnrollmentChange` refuses an empty pending secret (`ErrMFANotStarted`), a code that does not match the pending secret (`ErrMFAInvalidCode`), and an account that already has a factor when `allowReplace` is false (`ErrMFAAlreadyEnrolled`). It records the matched time step with the secret, so the code that enrolled cannot be replayed. (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (test: backend/internal/domain/user/mfa_confirm_test.go#TestConfirmMFAEnrollmentChange_NamesWhatThePersonGotWrong)
11. `VerifyMFACodeSecret` returns the stored TOTP secret the code was checked against, and an error otherwise. The sign-in handler uses it to record which factor the code proved. (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (test: backend/internal/domain/user/mfa_verify_test.go#TestVerifyMFACodeSecret_ReadableSecretVerifies): the returned secret is the stored one.
12. `RemoveOwnPasskey` and `EndRestrictedSessions` hand the decision to the store, which makes it under the account's row lock: they pass the caller's session and, for a removal, the role's two requirements. The service returns the store's result and error unchanged. (src: backend/internal/domain/user/service.go#Service.RemoveOwnPasskey) (src: backend/internal/domain/user/service.go#Service.EndRestrictedSessions) (test: backend/internal/database/userstore/factor_change_test.go#TestRemoveOwnPasskey_LastPasskeyUnderAPasskeyRole_TOTPRemains_Is409) (test: backend/internal/database/userstore/end_unverified_test.go#TestEndRestrictedSessions_NoSecondFactorIsRefusedAndEndsNothing) (DB tests)
13. A TOTP code is accepted once per time step (S-21). `matchTOTPStep` checks the code against the step of the service's clock and the steps on either side of it, in the order now, +1, -1, with six digits and SHA-1, and returns the step it matched (src: backend/internal/domain/user/totp.go#matchTOTPStep). `VerifyMFACodeSecret` then calls `Store.AcceptTOTPStep`, which in one statement records that step as `users.totp_last_step`, clears `mfa_failed_attempts` and `mfa_locked_until`, and writes only while the account is not deleted, has MFA enabled (`mfa_enabled`), still has the same secret (matched by `mfa_fp`), and the step is after the recorded one (src: backend/internal/domain/user/store.go#Store.AcceptTOTPStep) (src: backend/queries/users.sql:836). Zero rows is `ErrMFACodeUsed`. The sign-in handler answers it with the same status and code as a wrong code (401 `invalid_mfa_code`) and a message that says the code was used (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify). Enrolment records the step too: `ConfirmMFAEnrollmentChange` passes it to `SetSessionMFA`. (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_AnEarlierStepAfterALaterOneIsRefused) (test: backend/internal/domain/user/totp_internal_test.go#TestMatchTOTPStep)
14. `VerifyMFACodeSecret` refuses an empty stored secret with `ErrMFAInvalidCode`. An unreadable sealed secret reads as unset, and a code computed from an empty key is one anyone can compute (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (test: backend/internal/domain/user/mfa_verify_test.go#TestVerifyMFACodeSecret_EmptySecretNeverVerifies).

15. `verifyPassword` lower-cases and trims the address, and an address holding a NUL byte is a miss, not a fault: it spends the dummy-hash work and returns `ErrNotFound`, so Postgres never sees it. A miss and a disabled account both spend the dummy-hash work, so neither answers faster than a real check. A wrong password burns the cost difference when the stored hash is below the current cost. (src: backend/internal/domain/user/service.go#Service.verifyPassword) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_NULInAddressIsAMissNotAFault) (test: backend/internal/domain/user/service_test.go#TestVerifyPassword_MissCostsTheSameAsAHit)
16. For sign-in (`VerifyPasswordForSignIn`) the order after a correct password is: the SAML refusal (`ErrLocalAuthNotAllowed`) first, then the reset refusal. Each spends the work a wrong password spends. The reset refusal (`ErrPasswordResetRequired`) applies only to a hash below the current cost once the recorded deadline has passed, and never to an administrator. `VerifyPassword` (confirming the current password while changing it) never applies either rule. A hash below the current cost is replaced at a correct sign-in, on a context that ignores cancellation. (src: backend/internal/domain/user/service.go#Service.resetRequired) (src: backend/internal/domain/user/service.go#Service.rehashIfBelowTarget) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_SAMLRefusalComesBeforeTheResetRefusal) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_StaffAndRequestersAreStillRefused) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPassword_NeverAppliesTheSAMLRule)
17. A display name is required (not blank) and must be valid UTF-8 with no NUL character, on create, on a profile change and in `User.Validate`; the refusal is `ErrValidation`. An email address is ASCII only, has no display name and needs no quotation marks, and is stored lower-cased. (src: backend/internal/domain/user/user.go#checkDisplayText) (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/domain/user/validate_before_write_test.go#TestValidateDisplayName) (test: backend/internal/domain/user/user_test.go#TestUser_Validate)
18. A role change that applies writes one `user.role_changed` entry in the same transaction (actor, role before and after, and how many of the account's copy rows with a staff grant changed tier: widened when the account crosses up the staff line, narrowed when it crosses down; counts only, no address), deletes the account's API keys outside the new role's ceiling, and deletes its MCP connections. A move between staff and administrator moves no copy row. A change to the role the account already holds changes nothing. (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (src: backend/internal/database/userstore/userstore.go#Store.SetRoleUnlessLastAdmin) (src: backend/internal/domain/user/service.go#Service.SetRole)
19. A new SAML or OIDC account is a `user` role. OIDC adopts an existing account by email only when it is not a service account, is active, is not an administrator, is not already federated through SAML and is not bound to a different OIDC subject. The checks run in that order: a service account is `ErrAccountLinkRefused`, an inactive account is `ErrUserDisabled` (so an inactive service account gets `ErrAccountLinkRefused`, and an inactive administrator gets `ErrUserDisabled`), and each later refusal is `ErrAccountLinkRefused`; the statement asks the same rules again at the write, and an account that changed meanwhile is `ErrAccountLinkRefused`. For a SAML subject no account has, the holder of the address decides: a holder SAML did not create, or a service account, is `ErrEmailTaken`; a live holder SAML created is re-linked to the new subject (audited `saml_relinked`) unless it is disabled, which is `ErrUserDisabled`; a deleted holder SAML created is not a refusal, the sign-in creates a new account and the deleted row gives up its address (audited `email_released` and `replaced_deleted_user`). A pass that loses a race is run again, at most three passes in all (`samlSignInAttempts`), and then answers `ErrEmailTaken`. An empty subject is `ErrSubjectRequired` for both providers, and an OIDC identity with no subject match and no address is `ErrEmailRequired`. A new federated account is refused when allowed domains are set and its address is not on them (`ErrDomainNotAllowed`). (src: backend/internal/domain/user/service.go#canAdoptByEmail) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (test: backend/internal/domain/user/service_oidc_test.go#TestUpsertOIDCUser) (test: backend/internal/domain/user/service_saml_test.go#TestUpsertSAMLUser_NeverAdoptsAnAccountByEmail) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_NewSubjectSameAddressRelinks) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_LocalAccountHoldingTheAddressIsNotRelinked) (DB tests)

## Edge cases

1. A password of 7 bytes: `ErrPasswordTooShort`. A password of 73 bytes: `ErrPasswordTooLong`. (src: backend/internal/domain/user/service.go#ValidatePassword) (test: backend/internal/domain/user/service_test.go#TestValidatePassword)
2. A password of 37 two-byte characters (74 bytes, 37 characters): refused as too long, because the count is bytes. (src: backend/internal/domain/user/service.go#ValidatePassword) (test: backend/internal/domain/user/service_test.go#TestValidatePassword)

Edge 1 is pinned by `TestValidatePassword` ("passwor", 7 bytes, is too short; 73 bytes is too long) and edge 2 by its two-byte cases (36 two-byte characters, 72 bytes, are accepted) (test: backend/internal/domain/user/service_test.go#TestValidatePassword). The 72-byte bound is also pinned against bcrypt by `TestHashPassword_RefusesWhatBcryptRefuses` (test: backend/internal/domain/user/hash_password_test.go#TestHashPassword_RefusesWhatBcryptRefuses).

3. A role change to the same role: a no-op that ends no keys. (src: backend/internal/domain/user/service.go#Service.SetRole)

## Flows

Not applicable in this note. The sign-in flow (password, MFA, SSO) is in [[sessions-and-jwt]] and [[local-auth-and-passwords]].

## Interfaces

### REST

The user routes are in the admin and auth routers of `routes.go`. Their paths and operation IDs were not read for this note; see [[users-and-user-management]].

### MCP tools

Not applicable here.

### UI

Not applicable here.

## Configuration

- Bcrypt cost: the option `WithBcryptCost` sets it; the production constant is `ProductionBcryptCost` (12). (src: backend/internal/domain/user/service.go#WithBcryptCost)
- Password expiry: the option `WithPasswordExpiry` supplies the expiry rule. (src: backend/internal/domain/user/service.go#WithPasswordExpiry)

## Events and audit

Account changes write audit entries through the audit store the service is given (`WithAuditStore`). A failed audit write is logged and not returned (see [[layering-and-dependencies]] rule 17). The action names are in [[data-audit]].

## Security notes

- `compareAgainstDummyHash` runs a bcrypt comparison against a fixed hash, to spend the same time as a real check. It is spent on a miss, on an address holding a NUL, on a disabled account, and by `burnCostDifference` on a stored hash bcrypt cannot read (rule 15). The hash is generated on first use at the service's cost, not hard-coded. (src: backend/internal/domain/user/service.go#Service.compareAgainstDummyHash)
- SSO guard: the last way to sign in is kept (Rule 9). (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
- A passkey removal may end other sessions. `RemoveOwnPasskey` passes the caller's session id and security epoch to the store, which decides which sessions end, under the account's lock (rule 12). (src: backend/internal/domain/user/service.go#Service.RemoveOwnPasskey)

## Tests that pin it

The package has 24 test files (counted with `ls *_test.go`), among them `totp_replay_test.go`, `totp_internal_test.go` and `mfa_verify_test.go` (the TOTP replay and empty-secret tests cited in Rules 13 and 14), and `service_test.go`, `service_oidc_test.go`, `service_saml_test.go`, `sso_guard_test.go`, `mfa_confirm_test.go`, `password_expiry_test.go`, `rehash_test.go`, `keyrevocation_test.go` and `validate_before_write_test.go`. Named, not read individually:

- `backend/internal/domain/user/sso_guard_test.go`: the stranded-admin rule.
- `backend/internal/domain/user/mfa_confirm_test.go`: TOTP confirmation.
- `backend/internal/domain/user/password_expiry_test.go`: password expiry.
- `backend/internal/domain/user/hash_password_test.go`: password hashing.
- `backend/internal/domain/user/email_validation_test.go`: email rules.

## Rebuild checklist

- [ ] C1 the user, credential and session tables are in [[data-identity-and-sessions]] and [[data-credentials]]
- [ ] C2 routes: see [[users-and-user-management]]
- [ ] C3 n/a for this note: MCP not read
- [ ] C4 bcrypt cost and password expiry settings linked to [[settings-keys]]
- [ ] C5 rules and edge cases numbered and cited (partial: see Edge cases)
- [ ] C6 audit actions named in [[data-audit]]
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named (most by name)
- [ ] C9 related ADRs: [[adr-0007-security-epoch]], [[adr-0010-fresh-proof-for-credentials]]
- [ ] C10 open questions flagged
- [ ] C11 the password length, the MFA lock, the roles and the last-admin rule are stated here
- [ ] A rebuild has the same role set, the same byte limits, the same lock, and refuses to strand the last administrator.

## Open questions

Rule 1 uses `len`, so the limits are in bytes. The upper limit is bcrypt's: it reads at most 72 bytes and `bcrypt.GenerateFromPassword` refuses more (the comment on `MaxPasswordLength`; DESIGN.md, section "Local Auth (Default)"). Sign-in applies no maximum.
