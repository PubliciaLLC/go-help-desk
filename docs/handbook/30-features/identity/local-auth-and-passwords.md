---
title: Local auth and passwords
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/user.go
  - backend/internal/domain/passwordreset/**
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_password_reset.go
  - backend/internal/server/handler_me.go
  - backend/internal/server/handler_setup.go
  - backend/internal/database/passwordresetstore/passwordresetstore.go
  - backend/internal/database/setupstore/**
  - backend/internal/server/respond.go
  - backend/internal/ratelimit/**
  - backend/internal/server/notify/email.go
  - backend/cmd/server/unlock.go
  - backend/queries/users.sql
  - backend/queries/password_reset.sql
design_sections:
  - Authentication
  - Local Auth (Default)
  - Forgot password (#451)
  - Rate limits (#621)
  - Fresh proof for actions that make credentials (C-02)
  - First-run setup and signup links (C-16, C-17)
migrations: ["000001", "000044", "000045", "000049", "000063", "000076", "000079", "000090", "000091"]
openapi_tags: ["Authentication", "Account", "Setup"]
aliases: [local login, passwords, forgot password, change password, first admin]
---
# Local auth and passwords

Local auth is the username and password way in. A person types an email address and a password,
and the server checks them against a bcrypt hash on the account. This chapter covers the password
itself: its policy, the sign-in step that checks it, the failure limits around that step, the
forgot-password link, the change-password form, the must-change flag set by the server console,
and the first-run administrator. Email addresses ignore case at every one of these steps (rule 41). The second factor that a password sign-in may still owe is in
[[mfa-totp]] and [[passkeys]]. The session the sign-in creates is in [[sessions-and-jwt]]. The
map of every way in is [[authn-overview]].

**Spec:** `DESIGN.md`, sections "Authentication", "Local Auth (Default)", "Forgot password (#451)",
"Rate limits (#621)" and "Fresh proof for actions that make credentials (C-02)". This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the password rule; hashing; the sign-in request and its answers; the failure counter and the
tarpit; the password-too-old refusal (#453); forgot password and reset; change password; the
must-change flag and the server console `unlock`; first-run setup of the administrator.

Out: the second factor a sign-in owes ([[mfa-totp]], [[passkeys]], [[passkey-required-roles]]);
the session row, cookie and lifetimes ([[sessions-and-jwt]]); SAML and OIDC sign-in ([[saml]],
[[oidc]]); the fresh-proof rule for routes that make credentials ([[fresh-proof-reauth]]); the
account lifecycle and admin password reset ([[users-and-user-management]]); the console reset of
factors ([[mfa-totp]]); the limiter store ([[rate-limits]]).

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[email-case]] for how email addresses are stored and compared ignoring case.

## Concepts

- **Password hash**: a bcrypt hash of the password, stored in `users.password_hash`. An empty hash
  means the account has no password. See [[data-identity-and-sessions#users]].
- **Cost**: the bcrypt work factor for new hashes. `ProductionBcryptCost` is the constant
  (src: backend/internal/domain/user/service.go#ProductionBcryptCost).
- **Grace deadline**: the moment after which hashes below the current cost stop signing in
  (`password_rehash_started_at` plus `password_rehash_grace_days`). See [[settings-keys#password_rehash_grace_days]].
- **Tarpit**: a delay in front of the password check for an address that has spent its failure
  budget. It slows a caller and never refuses one.
- **Reset link**: a single-use, 30-minute link mailed to the address on the account. See rules 19 to 25.
- **Must-change flag**: `users.must_change_password`. Set by the console `unlock` and by an administrator's password set (`AdminSetPassword`). While it is set,
  the session may do one thing: change the password. See rule 33.

## Data

| Table | What this chapter reads or writes | Data note |
|---|---|---|
| `users` | reads `email`, `disabled`, `deleted_at`, `service_account`, `role`, `password_hash`, `must_change_password`, `session_epoch`; writes the hash (sign-in rehash, change, reset, unlock), `must_change_password`, `session_epoch` | [[data-identity-and-sessions#users]] |
| `password_reset_tokens` | one row per account (`user_id` is the key); writes `token_hash` (SHA-256), `expires_at`, `sent_to` (the address the mail went to, from migration `000079`) and `account_epoch` (the security epoch at that moment, from `000091`) when the mail is sent (rule 23), not when the request is queued; deletes the row when the link is spent | [[data-identity-and-sessions#password_reset_tokens]] |
| `sessions` | deletes every row of the account when a password is reset or changed; inserts the new session | [[data-identity-and-sessions#sessions]] |
| `oauth_grants`, `oauth_authorization_requests` | deleted when a reset or a change asks to disconnect apps | [[data-mcp-connections]] |
| `rate_limit_counters` | the sign-in and reset counters (`auth:` prefix) | [[data-instance-and-misc]] |
| `settings` | reads `password_rehash_started_at` and `password_rehash_grace_days` | [[settings-keys]] |

## Rules

1. A password is 8 to 72 bytes. `MinPasswordLength` is 8 and `MaxPasswordLength` is 72, and the
   length is measured with `len`, which counts bytes. Accented letters take two bytes, most other
   non-Latin characters three or four. (src: backend/internal/domain/user/service.go#ValidatePassword) (test: backend/internal/domain/user/service_test.go#TestValidatePassword) (spec: DESIGN.md, section "Local Auth (Default)")
2. The same length rule runs on every path that sets a password: first-run setup, administrator
   create, administrator reset, the account change, signup verification and the reset link. The
   callers are `Server.handleSetup`, `Service.newUser` (administrator create, through
   `Service.CreateByAdmin`), `Server.handleChangePassword` and `Service.SetPassword` (the account change;
   both check), `user.CheckNewPassword` (administrator reset, through `Service.AdminResetPassword`),
   `passwordreset.Service.Reset` and the signup verification in `registration/service.go`. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/domain/user/service.go#Service.newUser) (src: backend/internal/domain/user/service.go#Service.SetPassword) (src: backend/internal/domain/user/service.go#CheckNewPassword) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (src: backend/internal/domain/registration/service.go#Service.Verify) (test: backend/internal/server/password_change_test.go#TestPassword_TheMaximumAppliesEverywhere)
3. Hashes are made with bcrypt at the service's cost. The default is `ProductionBcryptCost`, which
   is 12. The unlock command hashes at that constant. The unlock
   test compares the stored cost with the constant, not with the literal 12. (src: backend/internal/domain/user/service.go#Service.HashPassword) (test: backend/internal/domain/user/hash_password_test.go#TestHashPassword_HashesAtTheServicesCost) (test: backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo) (spec: DESIGN.md, section "Local Auth (Default)")
4. A password longer than 72 bytes is refused before hashing, because bcrypt reads only 72 bytes
   and refuses to hash more. Sign-in applies no maximum. A hash made elsewhere by a bcrypt that
   truncated still matches its owner's full password, because only the first 72 bytes are compared.
   (src: backend/internal/domain/user/service.go#Service.verifyPassword) (src: backend/internal/domain/user/service.go#ValidatePassword) (test: backend/internal/domain/user/service_test.go#TestValidatePassword) (spec: DESIGN.md, section "Local Auth (Default)")
5. The sign-in request is `POST /api/v1/auth/local/login` with `email` and `password`. The handler
   first decodes the body with the shared JSON decoder (`decodeJSON`: a body that is not JSON is `400 bad_request`, an empty one `400`, an unknown field `400 unknown_field`, one over 1 MiB `413 request_too_large`, and a `Content-Type` other than `application/json` `415 unsupported_media_type`), and a refused body is not counted or tarpitted; then it computes the sign-in key and runs the tarpit for it, then reads `saml_enabled` (a read that fails answers
   `500`, see rule 9), then calls `Service.VerifyPasswordForSignIn` with that value, then runs the
   checks listed in rules 6 to 10. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/respond.go#readJSON) (src: backend/internal/server/respond.go#refuseJSON) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled)
6. A wrong password, an unknown address, a disabled account, a deleted account and a service
   account all give `401 invalid_credentials`. The service spends the same work on each: a dummy
   bcrypt comparison for an unknown, disabled or deleted account, and a comparison against the
   stored hash for a wrong password. `GetUserByEmail` hides deleted accounts and service accounts
   (a miss), so those two take the unknown-address path. A disabled account returns
   `user.ErrUserDisabled`, which the handler counts as a failure. An account with no password, or
   with a hash bcrypt cannot read, fails the first comparison without hashing and then pays one
   full comparison. An address with a NUL byte is a miss with the same work. A fault reading the account (any error other than `user.ErrNotFound`, `user.ErrInvalidCredentials`, `user.ErrUserDisabled` or `user.ErrLocalAuthNotAllowed`) is not a wrong password: it answers `500 internal_error`, is not counted, and is logged at ERROR as "reading the account for a sign-in failed" with its SQLSTATE only, because the error text names the address. (src: backend/internal/server/handler_auth.go#signInFailureIsFault) (src: backend/internal/server/handler_auth.go#sqlStateOf) (src: backend/internal/domain/user/service.go#Service.verifyPassword) (src: backend/internal/domain/user/service.go#Service.compareAgainstDummyHash) (src: backend/internal/domain/user/service.go#Service.burnCostDifference) (src: backend/queries/users.sql:30) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_EveryFailurePathSpendsTheSameWork) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_AnAccountReadFaultIs500AndIsNotCounted) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_StoreFaultIsLoggedByStateOnly) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_ANULInTheAddressIsANoAndIsCounted)
7. When the account's hash is below the current cost, and the grace deadline has passed, and the
   role is not `admin`, a correct password is refused with `403 password_reset_required`. A wrong
   password on the same account still answers `401 invalid_credentials`. Every administrator is
   exempt. The SAML rule of rule 9 is checked first, so an account it refuses never reaches this one. (src: backend/internal/domain/user/service.go#Service.resetRequired) (src: backend/internal/domain/user/service.go#Service.VerifyPasswordForSignIn) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AfterDeadlineRefusesOldHash) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt) (spec: DESIGN.md, section "Local Auth (Default)")
8. The 403 for rule 7 is refused after the password is verified, so it is not a counted failure and
   it does not clear the failure counter. The handler sends a reset link through the same path as
   "Forgot password" only when email is configured and the per-client-prefix budget has room. Its message
   says whether a link was queued. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#passwordResetRequiredMessage) (test: backend/internal/server/handler_password_reset_test.go#TestLogin_OldHashRefusalPointsAtTheResetThatExists)
9. Under `saml_enabled`, a sign-in by a `staff` or `user` account is answered exactly as a wrong password is: `401 invalid_credentials`, whatever the password. A right password is not told apart from a wrong one (S-19). `VerifyPasswordForSignIn` spends a wrong password's work on the stored hash, `burnCostDifference`, and returns `user.ErrLocalAuthNotAllowed`. The handler then counts the attempt against the address budget and applies the tarpit, exactly as for a wrong password, and writes an operator log line ("password sign-in refused: the account must use SAML"). The route no longer answers `403 saml_required`. This rule runs before rules 7 and 8, so a right password on an old hash is answered as a wrong one too, and no reset link is queued. The `saml_enabled` read that this rule depends on can itself fail. A failed read is never taken as off: the sign-in is refused with `500 internal_error`. `handleError` logs it at ERROR as "internal error", with the error text, which names the setting (`reading saml_enabled: ...`). The read happens after the tarpit and before the password is checked, so no failure is counted. (src: backend/internal/domain/admin/service.go#Service.readFlag) (src: backend/internal/server/respond.go#handleError) Administrators are not affected: `MaySignInWithoutSAML` is true for them. The predicate `IsLocalAuthAllowed` is also what the password reset's send step (rule 20), the re-authentication by password (`password_not_allowed`) and the `ProvedAt` a password change gives (`provedByPassword`, rule 31) use. The reset's send step and the password change both read the setting through `admin.Service.ReadSAMLEnabled`, so a read that fails is an error there too, never "off" (rules 20 and 30). (src: backend/internal/domain/user/service.go#ErrLocalAuthNotAllowed) (src: backend/internal/domain/user/service.go#Service.VerifyPasswordForSignIn) (src: backend/internal/domain/user/user.go#MaySignInWithoutSAML) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordAnswersLikeAWrongOne) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordIsCounted) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_AdministratorStillSignsIn) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_SAMLRefusalSpendsTheSameWorkAsAWrongPassword) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_SAMLRefusalComesBeforeTheResetRefusal) (test: backend/internal/server/signin_policy_fault_test.go#TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
10. A correct password on a hash below the current cost is replaced with a current-cost hash at that
    sign-in. The write is conditional on the old hash, so a password changed meanwhile is not
    overwritten. A failure to write is logged and the sign-in succeeds. (src: backend/internal/domain/user/service.go#Service.rehashIfBelowTarget) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_RehashesLowCostHashOnSuccess) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_RehashFailureDoesNotFailSignIn) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_RehashDoesNotClobberConcurrentPasswordChange)
11. The grace period starts at `password_rehash_started_at`, which migration `000044` writes once.
    It lasts `password_rehash_grace_days` days, default 30, and the setting accepts 1 to 365. An
    out-of-range stored value reads as 30, and one that cannot be decoded as 1. No recorded start, or a failed read of it, means no refusal (a database fault must not lock everyone out); a start that cannot be decoded counts as long past. (src: backend/internal/domain/admin/service.go#Service.PasswordRehashDeadline) (src: backend/internal/domain/admin/service.go#Service.PasswordRehashGraceDays) (src: backend/internal/domain/user/service.go#Service.resetRequired) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_NoDeadlineNoRefusal) (spec: DESIGN.md, section "Local Auth (Default)")
12. A sign-in that gets the password right establishes the proof for the session (`ProvedAt`) and
    clears the failure counter for the address. A `403` from rule 7 does not clear it, and a refusal by rule 9 is counted as a failure. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) A failure to clear the counter is logged ("attempt count could not be cleared") and the sign-in goes on. (src: backend/internal/server/respond.go#Server.resetLoginLimit) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_SuccessClearsTheBudget) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordIsCounted)
13. The failure counter is keyed on `auth:login:` followed by the SHA-256 of the address, trimmed and
    lower-cased, whether or not an account has that address. Only failed attempts are counted. The
    budget is `AUTH_RATE_LIMIT_PER_MINUTE`, default 10 a minute. The limiter's store prefix is `auth`.
    A value of `0` turns the limit off, and the sign-in count, the tarpit and every per-address form
    budget with it. A negative value stops startup with `AUTH_RATE_LIMIT_PER_MINUTE must be 0 (no limit) or a positive number a minute, got %d; 0 turns off the sign-in count and tarpit and every per-address form budget`. The key is a hash, so a long address does not grow the table.
    (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/internal/server/server.go#Server.loginLimiter) (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#Config.AuthRateLimitPerMinute) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_RefusesSustainedWrongGuesses)
14. Once the key's spent count is at least the budget (`Limiter.Exceeded`), every further attempt for
    that key first waits in the tarpit, before the password is checked. The first such attempt is
    also the first that can answer `429`: with a budget of 3, attempts 1 to 3 answer `401` without
    waiting, and attempt 4 waits and then answers `429`. The wait is `AUTH_THROTTLE_DELAY`, default
    `1s`. One waiter at a time holds the key's turn, and a waiter that gets the turn holds it for one
    delay. A waiter that cannot get the turn within one delay stops waiting and goes ahead, so no
    attempt waits longer than twice the delay. A waiter that gives up has already waited one full
    delay. A cancelled request stops waiting. A count that cannot be read is logged and the delay is
    skipped. A limit of zero makes the tarpit do nothing. A delay of zero or less is refused at startup (`Load`) unless the test-only variable `GHD_ALLOW_ZERO_AUTH_THROTTLE=1` is set; the message is "AUTH_THROTTLE_DELAY must be a positive duration such as 1s; 0 removes the sign-in delay for accounts that have used up their failed-attempt budget, which makes online password guessing much faster". (src: backend/internal/config/config.go#Load) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Exceeded) (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (src: backend/internal/config/config.go#Config.AuthThrottleDelay) (test: backend/internal/server/login_tarpit_test.go#TestLoginTarpit_SlowsAnOverBudgetAccount) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsACallerAndNeverQueuesOneForLong)
15. The counter refuses a failed attempt once the budget is spent. A correct password is checked before
    the budget is consulted, so a spent budget never refuses the right password. The refusal is
    `429 rate_limited` with `Retry-After` and the message "too many attempts; please wait and try again". A counter that cannot be read or written answers `500 internal_error`. The sign-in counts through `countFailedSignIn`, the forgot, reset and change-password budgets through `allowOrRefuse`; both answer the same way.
    (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#tooManyAttempts) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_RefusesSustainedWrongGuesses)
16. The counter lives in `rate_limit_counters`, so it survives a restart and every replica shares it.
    The tarpit's queue of waiters lives in the process memory. (src: backend/internal/ratelimit/ratelimit.go#Limiter.Take) (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (spec: DESIGN.md, section "Rate limits (#621)")
17. A sign-in that gets past the password step and needs a second factor, or is stranded without one,
    is decided by `auth.SecondStep` and is covered in [[mfa-totp]] and [[passkeys]]. An account that
    holds a factor is asked for it whatever `mfa_enabled` says. The session the password step writes
    records `ProvedWith` `password` and `ProvedAt` now. The reads that decide the second step happen before that session is written: the count of the account's passkeys; then `MFARequiredFor`, which reads `mfa_enabled` and, only when it is on, `mfa_enforced_roles` and `passkey_required_roles`; then, only while passkeys are available, `passkeyRequiredFor`, which reads `mfa_enabled` and `passkey_required_roles` again. If one of them cannot be read, the answer is `500 internal_error` (rule 9 describes the log), and no session is written: an unreadable policy never reads as no policy. When the second step reports the account stranded (it owes a factor that cannot be used on this server), the answer is `403 passkey_unavailable`, and no session is written. (src: backend/internal/domain/admin/service.go#Service.MFARequiredFor) (src: backend/internal/domain/admin/service.go#Service.PasskeyRequiredFor) (src: backend/internal/server/handler_passkeys.go#Server.passkeyRequiredFor) (test: backend/internal/server/signin_policy_fault_test.go#TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn) The sign-in
    response carries `password_change_required` set from the account's flag, with `user`,
   `mfa_needed`, `passkey_needed`, `mfa_enrollment_needed` and `passkey_enrollment_needed`. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasswordSignIn) (test: backend/internal/server/handler_mfa_instance_off_test.go#TestSecondStep_AHolderIsAskedWhateverTheSetting)
18. Forgot password is `POST /api/v1/auth/forgot-password`. With email off, it answers `503
    email_not_configured`. With email on, it counts every request, before the body is read, against
    the budget `auth:forgot-password:<client prefix>` (the sign-in limiter, `AUTH_RATE_LIMIT_PER_MINUTE`)
    and answers `429` when the budget is spent. The client prefix is the IPv4 address, or the IPv6
    address's /64 (`ticket.ClientPrefix`). A body the decoder refuses answers as rule 5 lists (`400` for one that is not JSON). A well-formed body answers `202` with the
    message "If that address has an account, we have emailed it a link to choose a new password.", whether or not the address has an account. (src: backend/internal/server/handler_password_reset.go#Server.handleForgotPassword) (src: backend/internal/server/handler_password_reset.go#forgotPasswordKey) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_AnswersTheSameForAKnownAndAnUnknownAddress) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_Is503WhileEmailIsOff) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_IsRateLimited) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_AMalformedBodyIs400) (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64) (spec: DESIGN.md, section "Forgot password (#451)")
19. The request looks up nothing. It validates the address (`user.ValidateEmail`) and queues one outbox event,
    `EventPasswordResetRequested`, carrying the address as the validation returns it. A string that is not an address queues
    nothing, and the answer is the same. A fault queueing the event is logged ("password reset request could not be queued") and the answer is still `202`. The worker reads the address from the event when it sends. (src: backend/internal/domain/passwordreset/service.go#Service.Request) (src: backend/internal/server/handler_password_reset.go#Server.requestPasswordReset) (test: backend/internal/domain/passwordreset/service_test.go#TestRequest_QueuesOneEventAndLooksNothingUp) (test: backend/internal/domain/passwordreset/service_test.go#TestRequest_ANonAddressQueuesNothing)
20. The worker decides at send time. `Service.Send` mails nothing, and does not retry, when the
    address matches no account, when the account is disabled or deleted, when the account is a
    service account, when `saml_enabled` limits password sign-in to administrators and the account
    is not one, or when the account has no password and `first_password_allowed` is false (it is true only for an imported account that has not chosen one, #876). A fault looking up the account is returned, and the worker retries the row. The `saml_enabled` value comes from `admin.Service.ReadSAMLEnabled`, wired in `main.go` as the service's `samlEnabled` function, which returns the read's error: a read of the setting that fails is returned to the worker, which retries the row, and is never taken as off. The account's active state is judged first, so a disabled or deleted account is dropped without reading the setting. The statement that spends a link (rule 25) does not read `saml_enabled`, so a link mailed before the setting was turned on still sets the password. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (src: backend/queries/password_reset.sql:57) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_DecidesAtSendTime) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_NoLinkForAnAccountThatCannotHaveOne)
21. An account is mailed at most once per five minutes. The budget key is `password-reset:<account id>`,
    charged once per queued row by `AllowOnce`, and it is charged only for an account that passed rule
    20. A refused send issues no token, so the earlier link stays valid. A count that cannot be taken is returned to the worker, which retries the row. A mail that fails to send is returned for retry too, and the retry makes a new token. (src: backend/internal/server/handler_password_reset.go#Server.SendPasswordReset) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_AnAccountIsMailedAtMostOncePerBudget) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_DecidesAtSendTime) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_AMailFailureIsReturnedForRetry)
22. The link token is 32 random bytes written as 64 hex characters. Only its SHA-256 is stored, in
    `password_reset_tokens.token_hash`. Issuing a new link for an account replaces the row for that
    account, so one account holds at most one live link. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/queries/password_reset.sql:14) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_TheLinkIsStoredHashed) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_MailsALinkWhoseTokenIsStoredHashed)
23. The token is made when the mail is sent, not when the request is queued, so the queued row holds no
    token. The mail link is `BASE_URL` followed by `/reset-password#token=`. The link is built from the
    configured base URL, not from the request. The token row is written before the mail is handed to the dispatcher. If email is off when the worker sends (no complete mail server in force, or the Send email switch off), `SendPasswordResetEmail` sends nothing and returns no error, so the row is settled with no mail. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (src: backend/internal/server/notify/email.go#EmailDispatcher.SendPasswordResetEmail) (spec: DESIGN.md, section "Forgot password (#451)")
24. A link is valid for `passwordreset.TokenTTL`, 30 minutes, judged by the database clock
    (`expires_at > clock_timestamp()`). It is single use. (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL) (src: backend/queries/password_reset.sql:47) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_ALinkWorksOnce) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_ALinkIsGoodForThirtyMinutes)
25. The reset is `POST /api/v1/auth/reset-password` with `token` and `password`. The order is:
    (1) when password reset is not wired, answer `503 email_not_configured`; (2) count the request
    against the budget `auth:reset-password:<client prefix>` (the sign-in limiter; the prefix is as in
    rule 18) and answer `429` when it is spent, all before the body is read; (3) decode the body; (4) the password must pass
    `ValidatePassword` (a refusal answers `400 password_too_short` or `password_too_long` and leaves
    the link working); (5) the link is looked up as live with one indexed read
    (`PasswordResetTokenIsLive`) before any hash is made; (6) the password is hashed; (7)
    `Store.Redeem` runs one transaction, retried on a deadlock or serialization failure. That
    transaction runs three steps. The statement deletes the link, and it sets the new hash, clears
    `must_change_password`, adds one to `session_epoch`, deletes every session of the account, and
    deletes the account's MCP grants and pending approvals, but only when the account is not deleted,
    not disabled, not a service account and has a non-empty hash. The link is deleted either way. Then
    `Store.Redeem` sweeps the connections the statement could not see. Then it writes the
    `connections_revoked` entry (rule 27) when the statement and the sweep together removed any. A link
    that does not work (no row back) answers `422 token_invalid`. That includes a link mailed before the
    account's `session_epoch` last moved (a password set or changed, sign out everywhere, and anything
    else that adds one to it): the statement also requires `session_epoch` to equal the link's
    `account_epoch`, and the link is spent all the same. A change of address moves no epoch.
    The link is refused all the same: it works only while the account's address is the one it was mailed to (`sent_to`, ignoring case; a link with no recorded address is refused), with the same `token_invalid`.
    (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (src: backend/queries/password_reset.sql:47) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_ARefusedPasswordLeavesTheLinkWorking) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_AWrongTokenForARealAccountChangesNothing) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_EndsEverySessionTheAccountHolds)
26. A reset answers `204` with no cookie. The person signs in again, with the new password and any
    second factor. After a successful reset the handler converts the copy-recipient rows that the
    proven address holds into accounts (`convertCopies`, see [[copy-recipients]]) (test: backend/internal/server/handler_proof_conversion_test.go#TestResetPassword_ConvertsCopyAtCompletion). The proven address is
    the one the link was mailed to (`sent_to`), and only when it matches the account's address
    (`provedAddress`). The conversion converts only for an account with role `user` that is live, is not a service account and still holds the address, and it checks the address against `allowed_email_domains` again, when the list is set; an unreadable list fails the conversion, so the copy rows stay as they were and the failure is logged (src: backend/internal/domain/ticket/cc_convert.go#ccConvertible) (test: backend/internal/server/allowed_domains_fault_test.go#TestResetPassword_AnUnreadableDomainListKeepsTheCopy). (src: backend/internal/domain/passwordreset/service.go#provedAddress) (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_SetsThePasswordAndGivesNoSession) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_StillOwesTheSecondFactor)
27. A reset that removes connections writes a `connections_revoked` entry in the same transaction, with
    reason `password_reset`, and no actor. The reset also writes a `password_reset_by_email` entry with
    `sessions_revoked: true` and no actor, after the transaction. A failure to write that entry is logged
    and not reported to the caller. (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_IsRecordedInTheAuditTrail) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ALostAuditEntryDoesNotUndoTheReset)
28. Reset does not work for an account with an empty hash, because the statement requires `password_hash <> ''`.
    The link is spent and nothing changes. (src: backend/queries/password_reset.sql:57) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_ALinkForALocalAccountWithNoPasswordDoesNothing) (test: backend/internal/server/handler_password_reset_test.go#TestResetPassword_ALinkForAnAccountThatLostItsPasswordDoesNothing)
29. Change password is `PATCH /api/v1/me/password` with `current_password` and `new_password`. The
    route is behind `DenyMachineCredentials` and `RequireMFAOrPasswordChange`, so an API key cannot
    use it and a session that has not passed MFA is refused `403 mfa_required`, except a session whose sign-in
    must change its password and whose sign-in had no enrolled factor to verify (no TOTP code and no passkey owed; it may still owe an enrolment), recorded at sign-in as `PasswordChangeNeedsNoFactor`, or a session that must change its password, proved a factor and is owed a first passkey. The deprecated `password` field is read when `new_password` is empty. A restricted session is refused by the cleanup gate before the route runs (`403 mfa_cleanup_required`, see [[sessions-and-jwt]]).
    (src: backend/internal/server/routes.go#Server.meRouter) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (test: backend/internal/server/handler_me_machine_test.go#TestMachineCredential_PasswordChangeDoesNotTakeEffect) (spec: DESIGN.md, section "Local Auth (Default)")
30. The order inside the change is: decode the body; check the new password (`400 bad_request`);
    load the account; read `saml_enabled` (a read that fails answers `500`, with nothing changed and no failure counted); check the current password through the tarpit and the `change-password:<user id>`
    budget. A wrong or missing current password answers `400 invalid_current_password`, not `401`, so
    the web client does not treat it as an expired session. `verifyOwnPassword` answers that code for
    every error its password check returns, a database fault in the account lookup included, and counts
    each one against the budget. A spent budget answers `429`. (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) Then
    `SetPassword` writes the hash only while the account still holds the hash just checked and the
    session's epoch. Two outcomes of that compare-and-set lose. When the account's hash has changed, the answer is
    `400 invalid_current_password`. When the hash is unchanged but the session's epoch is stale (a
    recovery ended the session), the answer is `401 session_ended` (`user.ErrSessionStale`). Neither
    writes anything. The current-password check and its `change-password:<user id>` budget are the same
    ones `POST /me/reauth` uses (`verifyOwnPassword`), so one budget covers both. Before the statement,
    in the same transaction, the store takes the account's row lock, compares the hash and the epoch
    with the same two answers (so a stale caller whose hash also changed gets `400 invalid_current_password`, not `401`), and then, for an account that is not a service account, refuses with
    `401 session_ended`, writing nothing, when the session the change is made from (`PasswordProof.CallerSession`)
    is no longer a live row of the account, does not decode, is restricted, or proved a factor the
    account no longer holds. The epoch alone cannot see that: an owner's first factor ends sessions by id
    and moves no epoch. (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/domain/user/service.go#Service.SetPassword) (src: backend/internal/database/userstore/userstore.go#passwordChangeMayWrite) (src: backend/queries/users.sql:93) (test: backend/internal/server/password_change_test.go#TestChangePassword_FromSessionEndedInFlightWritesNothing) (test: backend/internal/database/userstore/factor_change_test.go#TestSetPassword_CallerEndedOrRestrictedInFlightWritesNothing) A service account is refused: `Service.SetPassword` returns `user.ErrServiceAccount`. (src: backend/internal/domain/user/service.go#Service.SetPassword) (test: backend/internal/domain/user/service_account_test.go#TestServiceAccount_RefusedEveryWayIn)
31. A successful change ends every session of the account in the same statement, adds one to
    `session_epoch`, clears `must_change_password`, and gives the caller a new session with the new
    epoch. That session is minted fresh (`startFreshSession`), because the change has already deleted
    the caller's own row. It keeps the end of the session it replaces (a change is not a sign-in), and it carries the caller's `MFAPassed` and `FactorVerified` (from the actor), `ProvedWith`, `PasskeyOwed` and `PasskeyHeld`, and the pending deadline when the caller has not passed MFA (rule 32). It does not carry `MustChangePassword` or `PasswordChangeNeedsNoFactor`. Its `ProvedAt` is now when sign-in would accept a password for the account (`IsLocalAuthAllowed`, with the `saml_enabled` value read before the check), and otherwise the session's earlier value (`provedByPassword`). The connections are deleted only when `disconnect_apps` is true: in the same statement, and then by a sweep in the same transaction for any the statement could not see. While the must-change flag is set, a new password equal to the current one is `400 password_unchanged` ("choose a password different from the temporary one"), checked after the current password is verified, and nothing changes; a voluntary change may keep the same password. The change answers `204`. (src: backend/queries/users.sql:93) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (src: backend/internal/server/handler_auth.go#Server.startFreshSession) (src: backend/internal/server/handler_me.go#provedByPassword) (src: backend/internal/database/userstore/userstore.go#Store.SetPasswordHash) (test: backend/internal/server/handler_provedwith_test.go#TestProvedWith_PasswordChangeCarriesTheProof) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead) (spec: DESIGN.md, section "Connections die with the owner's authority, and with recovery")
32. The password step of a change keeps the pending deadline its sign-in gave, when the session still
    owes a factor. A change does not extend the time to finish signing in. (src: backend/internal/server/handler_me.go#Server.handleChangePassword) (test: backend/internal/server/handler_passkey_required_sidedoor_test.go#TestPasskeyRequired_PasswordChangeDoesNotExtendThePendingDeadline)
33. The must-change flag (`users.must_change_password`) is set by three statements: `unlock` (`UnlockUser`, rule 34), an administrator's password set (`AdminSetPassword`, a password the administrator chose and so knows) and an emailed temporary password (`SetTemporaryPassword`, #876). Two
    statements clear it: the owner's own change (`SetUserPasswordHash`, rule 31) and the emailed reset
    (`RedeemPasswordResetToken`, rule 25). The owner's change cannot keep the temporary password (rule 31); the emailed reset does not compare. The sign-in rehash (`RehashUserPassword`) does not clear it. While the flag is set,
    `RequireMFA` and `RequirePasswordCurrent` answer `403 password_change_required` for every route
    behind them. `RequireMFAOrPasswordChange` lets the change through for a session that has no enrolled factor to verify,
    enrolment owed or not, as recorded at sign-in in `PasswordChangeNeedsNoFactor`, and for a session that
    proved a factor and is owed a first passkey (`owesFirstKeyWithFactor`). The flag alone never blocks sign-in.
    (src: backend/queries/users.sql:93) (src: backend/queries/users.sql:809) (src: backend/queries/password_reset.sql:51) (src: backend/queries/users.sql:149) (test: backend/internal/server/must_change_password_test.go#TestMustChangePassword_AdminResetSetsTheFlag) (src: backend/internal/middleware/auth.go#RequireMFA) (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) (src: backend/internal/middleware/auth.go#RequirePasswordCurrent) (test: backend/internal/server/must_change_password_test.go#TestMustChangePassword_OnlyThePasswordChangeIsAllowedUntilItIsDone) (test: backend/internal/server/must_change_password_test.go#TestMustChangePassword_DoesNotLockOutAnAccountThatOwesEnrolment) (test: backend/internal/server/must_change_password_factor_test.go#TestMustChangePassword_DoesNotLetAPasswordOnlySessionSkipAnEnrolledFactor)
Temporary passwords (#876). A CSV import in **generate** mode emails one; DESIGN.md explains them under Temporary passwords. `users.temporary_password_expires_at` is 14 days after the send. From then a correct password at sign-in is `403 password_reset_required`, worded "Your temporary password has expired.", with a reset link queued when email is on; administrators are not exempt, and `unlock` recovers them. Every password write clears the expiry; the rehash does not. (Added after verified_at: `Service.IssueTemporaryPassword` in `domain/user/temporary_password.go`, `TestVerifyPasswordForSignIn_TemporaryPasswordExpiry` and `TestTemporaryPassword_ExpiredIsRefusedAndALinkSent`.)

34. The console command `server unlock <email>` runs in one transaction. It clears every second factor,
    ends every session and every MCP connection (`ClearFactors`), re-enables a disabled account, clears
    the TOTP lock, installs a generated 24-character password, sets `must_change_password`, and adds one
    to the epoch (`UnlockUser`). It writes an `account_unlock` entry with no actor and provenance `cli`,
    in the same transaction. For an administrator it also takes `admin` off `passkey_required_roles`,
    and prints and audits the change. It prints the password once. An unknown or deleted address is refused,
    and so is a service account. (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/unlock.go#generatePassword) (Added after verified_at: the generator is `GeneratePassword` in `domain/user/temporary_password.go`, shared with the emailed temporary password.) (test: backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo) (test: backend/cmd/server/unlock_test.go#TestUnlock_PrintsThePasswordOnceAndNeverLogsIt) (test: backend/cmd/server/unlock_test.go#TestUnlock_RefusesWhatItCannotUnlock) (test: backend/cmd/server/unlock_test.go#TestUnlock_RefusesAnOAuthClientsServiceAccount) (test: backend/cmd/server/unlock_test.go#TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing)
35. The generated password comes from `crypto/rand` over an alphabet of 57 characters, with no `0`, `1`,
    `l`, `I` or `O`, drawn with `rand.Int` so no character is favoured. (src: backend/cmd/server/unlock.go#generatePassword) (Added after verified_at: the generator is `GeneratePassword` in `domain/user/temporary_password.go`, shared with the emailed temporary password.) (src: backend/cmd/server/unlock.go#unlockAlphabet)
36. `unlock` does not touch the sign-in failure counter. The counter ends within a minute on its own. (src: backend/cmd/server/unlock.go#unlock) (src: backend/queries/users.sql:149)
37. `GET /api/v1/setup/status` answers `{needed, token_required}`. `POST /api/v1/setup` answers `409
    already_configured` ("setup has already been completed") once any user row exists, and a disabled or deleted row counts. The check counts all
    rows (`CountAllUsers`). (src: backend/internal/server/handler_setup.go#Server.handleSetupStatus) (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/queries/users.sql:592) (test: backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone)
38. When `SETUP_TOKEN` is set, a request without the matching token answers `403 setup_token_invalid`.
    The token is compared as SHA-256 digests in constant time, after the `409` check. (src: backend/internal/server/handler_setup.go#setupTokenMatches) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenIsCheckedAfterThe409) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured)
39. Setup checks, in this order: the account exists (`409 already_configured`, rule 37); the body
    decodes (rule 5 lists the decoder's answers); the token (rule 38); that the email, display name and password are non-empty (`400 bad_request`, "email,
    display_name, and password are required"); the email and display name through `User.Validate`
    (a NUL, or text that is not valid UTF-8, in the display name is a `400`) (test: backend/internal/server/handler_display_name_nul_test.go#TestSetup_ANULInTheNameIs400) (test: backend/internal/server/handler_setup_category_nul_test.go#TestSetup_ANULInTheCategoryIs400); the `category` text
    through `ticket.CheckFreeText`; and the password with the same length rule (`400`). The password is
    hashed before the transaction. The body carries `email`, `display_name` and `password`, and
    optionally `category`, `update_check` and `setup_token`. The transaction (`setupstore.Store.Run`)
    takes an advisory lock and re-checks for any user, and a request that loses answers `409
    already_configured`. It creates the first category only when no category exists, named from
    `category` or `General` when the name is empty. It writes `update_check_enabled` (from
    `update_check`), `post_upgrade_130_seen` (set to true, so the post-upgrade question is not asked
    again) and `mcp_connections_enabled` (on when `BASE_URL` is usable, off otherwise). When email is
    configured it also writes `ticket_cc_enabled` and `guest_cc_enabled` as true (see [[copy-recipients]]).
    Then it creates the administrator with role `admin`. Setup does not start a session. The `201` body
    carries the user with the hash cleared. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (src: backend/internal/database/setupstore/setupstore.go#Store.Run) (test: backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin)
40. With `SETUP_TOKEN` unset, the token check is skipped and setup runs as rule 39 describes. (src: backend/internal/server/handler_setup.go#Server.handleSetup) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenUnsetChangesNothing)
41. Email addresses ignore case. Every stored address is lower case (the CHECK `users_email_lower`, migration `000090`, and the `UNIQUE` constraint on `users.email` from migration `000001`), and the sign-in lookup lowers the typed address (`email = lower($1)`), so an account is found whatever capitals were typed and a second account cannot hold the same address in other capitals. The failure counter's key trims and lower-cases the typed address before hashing (rule 13), so a capital-letter variant shares the budget of the lower-case one. An upgrade stops at migration `000090` while two live accounts hold one address in different capitals; `server email-twins` lists them. (src: backend/queries/users.sql:30) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (src: backend/internal/database/migrations/000001_init.up.sql:12) (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_PasswordSignInInAnyCapitals) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_SchemaRefusesAMixedCaseAddress) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo)

42. Only so many passwords are checked at once. Sign-ins use at most half the processors (`GOMAXPROCS`) and checks of a signed-in person's own password at most a quarter, at least one turn each, so anonymous sign-ins cannot take the signed-in turns. A caller takes its turn before the account is read, so waiting and refusal say nothing about an address. Up to 20 callers wait per turn, first come first served, each for at most 5 seconds; beyond either the answer is `503 sign_in_busy` with `Retry-After: 5`, and it is not counted as a failed attempt. A caller that hangs up while waiting is neither counted nor logged. The write that upgrades an old hash (rule 10) has a 5-second limit, because it holds the turn. (src: backend/internal/domain/user/service.go#Service.verifyPassword) (src: backend/internal/domain/user/service.go#Service.rehashIfBelowTarget) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword)

43. One client address (a /64 for IPv6) holds at most a quarter of the sign-in turns, never less than one, and a quarter of all the places, waiting included; past that the answer is `503 sign_in_busy`. It waits for its own turn first and a general one second. Checks of a signed-in person's own password have no share. A sign-in from an address in the `trusted_networks` setting takes no turn and has no share; failed attempts are still counted and slowed, and a list that cannot be read exempts nobody and is logged. An address is never exempt when it is a proxy in `TRUSTED_PROXIES`, or an unlisted one that sends `X-Forwarded-For`, `X-Real-IP` or `Forwarded`. So an office behind a forward proxy that adds `X-Forwarded-For` can never be exempt. A proxy that is neither cannot be told from a client, so listing it exempts everyone. The exemption at sign-in is tested by `TestTrustedNetworks_ExemptAtSignIn`. Exempt means unlimited: a flood from inside a trusted network can take every processor. (src: backend/internal/domain/user/service.go#Service.VerifyPasswordForSignIn) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin)

## Edge cases

1. A request that changes only its forwarding headers stays on the same failure key, because the key is
   the typed address, not the client address. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount)
2. A forged `X-Forwarded-For` does not get a fresh budget for the address. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount)
3. An address with no account is counted like an address with one. The budget is spent the same way and
   answers the same `429`. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount)
4. A correct password after the budget is spent still signs in, and a correct password clears the counter. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_SuccessClearsTheBudget)
5. A case or padding variant of the address (`"  STAFF@test.local "`) with the right password signs in after the budget of the lower-case address is spent. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount)
6. A link requested for a disabled account is not mailed. A link already mailed still spends when the
   account is disabled later, and changes nothing (src: backend/queries/password_reset.sql:47). (test: backend/internal/domain/passwordreset/service_test.go#TestSend_DecidesAtSendTime) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent)
7. A reset link used after a second link was issued: the second link replaced the row, so the first is
   refused as `token_invalid`. (src: backend/queries/password_reset.sql:14) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_ANewLinkReplacesTheOldOne)
8. A correct password for a hash below the cost, after the grace period, for a staff member: `403
   password_reset_required`, and a link is queued if email is on. (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_StaffAndRequestersAreStillRefused) (test: backend/internal/server/handler_password_reset_test.go#TestLogin_OldHashRefusalPointsAtTheResetThatExists)
9. A change to the new password in which the current password is wrong and the new password is too
   short answers `400 bad_request` for the new password, because the new password is checked first, and the
   current password is never checked. (src: backend/internal/server/handler_me.go#Server.handleChangePassword)
   > [!question] No test pins this.
10. A password of exactly 72 bytes is accepted, and a password of 73 bytes is refused. (test: backend/internal/domain/user/service_test.go#TestValidatePassword)
11. A wrong guess typed as a case or padding variant of the address is counted against the same budget as the lower-case address, because the key is trimmed and lower-cased before it is hashed. (src: backend/internal/server/handler_auth.go#loginRateKey) (Added after verified_at: `TestLoginThrottle_SpellingsOfAnAddressShareOneBudget` (`backend/internal/server/signin_gaps_test.go`).)

## Flows

```mermaid
sequenceDiagram
    participant B as Browser
    participant S as Server
    participant U as user.Service
    participant DB as Postgres
    B->>S: POST /auth/local/login (email, password)
    S->>S: decode the body (refused: 400, 413 or 415)
    S->>S: tarpit if the key spent its budget
    S->>DB: read saml_enabled (fails: 500)
    S->>U: VerifyPasswordForSignIn
    U->>DB: GetUserByEmail
    alt wrong password, unknown, disabled, deleted, no hash
        U->>U: dummy or stored-hash comparison
        U-->>S: invalid credentials
        S->>DB: count the failure (auth:login:hash)
        S-->>B: 401 invalid_credentials
    else password right, account must use SAML (rule 9)
        U-->>S: ErrLocalAuthNotAllowed
        S->>DB: count the failure (auth:login:hash)
        S-->>B: 401 invalid_credentials
    else password right, hash old and grace over, not admin
        U-->>S: password_reset_required
        S-->>B: 403 password_reset_required
    else password right
        U->>DB: rehash below cost (conditional)
        U-->>S: account
        S->>DB: clear failure count, start session
        S-->>B: 200 with the factors owed
    end
```

Password sign-in. The tarpit runs before the password check, and the failure counter is written only
for a failed check. The second-step reads and the `403 passkey_unavailable` branch of rule 17 are left out. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/domain/user/service.go#Service.verifyPassword)

```mermaid
stateDiagram-v2
    [*] --> Reset_requested: POST forgot-password (202, queues event)
    Reset_requested --> Mailed: worker, account eligible, budget allows
    Reset_requested --> Dropped: no account, disabled, service, SAML, no hash, budget spent
    Mailed --> Spent: POST reset-password with a live link
    Mailed --> Expired: 30 minutes pass
    Mailed --> Replaced: a new link is issued for the account
    Spent --> [*]: 204, every session ended
    Expired --> [*]: 422 token_invalid
    Replaced --> [*]: 422 token_invalid for the old link
```

Life of a reset link. The request does no lookup; the worker decides at send time. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (src: backend/queries/password_reset.sql:47)

## Interfaces

### REST

| Method | Path | operationId | Who may call |
|---|---|---|---|
| POST | `/api/v1/auth/local/login` | localLogin | anyone (public, throttled) |
| POST | `/api/v1/auth/forgot-password` | forgotPassword | anyone; `503` while email is off |
| POST | `/api/v1/auth/reset-password` | resetPassword | anyone; a link is the credential |
| GET | `/api/v1/auth/providers` | authProviders | anyone; reports `password_reset`, `passkeys` and `local_admin_only` |
| PATCH | `/api/v1/me/password` | changePassword | a session only (`DenyMachineCredentials`); `RequireMFAOrPasswordChange`; roles admin, staff, user |
| GET | `/api/v1/setup/status` | setupStatus | anyone |
| POST | `/api/v1/setup` | setup | anyone until a user row exists |

Administrator password set is `POST /api/v1/admin/users/{id}/password` (operationId `adminResetPassword`),
session only and behind `RequireRecentAuth`, handled by `Server.handleAdminResetPassword`
(src: backend/internal/server/handler_admin_users.go#Server.handleAdminResetPassword). It is in
[[users-and-user-management]]. The route matrix is in [[route-map]].

### MCP tools

No MCP tool sets or changes a password, and no MCP tool signs in. A connection token cannot reach
`PATCH /me/password`, because the connection token is accepted only on `/mcp`.

### UI

`frontend/src/pages/LoginPage.tsx` (password form, the factor step that follows, "Forgot password?"
link when `password_reset` is true), `frontend/src/pages/ResetPasswordPage.tsx` (the link target),
`frontend/src/pages/AccountPage.tsx` (the change form with the current password). See [[fe-pages]].

![Sign-in form with email and password fields, a Forgot password link and links to create an account or submit a ticket](../../assets/screenshots/01-login.png)

*Screen: sign in, signed out, main seed. Shot 01-login.png, captured at 7ca7e671078d.*

## Configuration

| Key or variable | Default | What it changes here |
|---|---|---|
| `AUTH_RATE_LIMIT_PER_MINUTE` | 10 | the failure budget for sign-in, the change-password check, the client-prefix budget for forgot and reset; `0` turns all of them off; a negative value stops startup |
| `AUTH_THROTTLE_DELAY` | `1s` | the tarpit wait for an over-budget key; `0` or less is refused at startup unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1` (test-only) |
| `BASE_URL` | none (required) | the origin in the reset link |
| `SMTP_HOST`, `SMTP_FROM` | unset | the environment's server: when both are set, email is on. Without them, a saved server and the Send email switch decide. Forgot password works and the sign-in refusal can send a link when email is on |
| `SETUP_TOKEN` | unset | the token `POST /api/v1/setup` must carry. A value shorter than 16 bytes (`minSetupTokenLen`, measured with `len`) stops startup with "SETUP_TOKEN must be at least 16 characters, not N; use a long random value (for example `openssl rand -hex 24`)", where N is the length |
| `TRUSTED_PROXIES` | unset | which forwarded address counts as the client address for the address budgets |
| [[settings-keys#password_rehash_grace_days]] | 30 | days after the start before a below-cost hash is refused |
| [[settings-keys#password_rehash_started_at]] | written by migration `000044` | the start of the grace period; read-only through the API |

See [[env-vars]] and [[settings-keys]]. (src: backend/internal/config/config.go#Config.AuthThrottleDelay) (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#minSetupTokenLen)

## Events and audit

| Event or entry | Entity | Actor | Written by |
|---|---|---|---|
| `EventPasswordResetRequested` (outbox) | the address | none | `passwordreset.Service.Request`; see [[events-and-outbox]] |
| `connections_revoked` (reason `password_reset`) | user | none | `passwordresetstore.Store.Redeem`, same transaction |
| `connections_revoked` (reason `owner_password`) | user | the owner | `userstore.Store.SetPasswordHash`, same transaction, when `disconnect_apps` is true and connections went |
| `connections_revoked` (reason `unlocked`) | user | none | `userstore.Store.ClearFactors` and `userstore.Store.Unlock`, called by `cmd/server/unlock.go#unlock`, each when it removed connections |
| `password_reset_by_email` | user | none; `sessions_revoked: true` | `passwordreset.Service.Reset`, after the transaction |
| `account_unlock` | user | none; `actor: server console`, provenance `cli` | `cmd/server/unlock.go#unlock`, same transaction |
| `login_throttled` | user | none | `Server.countFailedSignIn`, in the background, when the sign-in counter reaches its limit for a known account |

Every failed sign-in that is counted (a wrong password, an unknown address, a disabled account and a
rule 9 refusal) writes one INFO log line, "local sign-in failed", with `client_addr`, the `user_id`
when an account holds the address, and `reason` (`locked` or `invalid_credentials`). The log line
carries no limiter key. When the attempt is the one that reaches the window's limit (`Take` reports
`Reached`) and the account is known, the server writes a `login_throttled` audit entry in the
background, with the count and the window in seconds, so the attempt answers as fast as one for an
address with no account (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Take). A rule 9 refusal also logs at INFO "password sign-in refused: the account must use SAML", with the user id (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin). A store fault while counting a failure is logged at the boundary (src: backend/internal/server/respond.go#handleError).

## Security notes

- Hashes are bcrypt at cost 12, and a hash below that cost is replaced at the next correct password.
  Hashes below the cost are refused after the grace period (rules 7, 10, 11).
- The failure counter is keyed on a hash of the typed address. It does not key on the account
  id, so the counter does not tell an attacker which addresses have accounts (rule 13). The tarpit
  slows a serial guesser and does little against a parallel one; its doc comment in
  `ratelimit/tarpit.go` gives the reasoning (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit).
- In the paths this note describes, the tarpit is the one place where a count that cannot be read lets the attempt go on: it is logged and the delay is skipped. The wrong guess that follows is still counted, and that count refuses on a fault (rule 14). See [[adr-0011-rate-limits-in-database]].
- A reset link is a credential that sits in an inbox. It never gives a session, and it ends every
  session and every MCP connection of the account (rules 25 to 27). It is stored only as a hash
  (rule 22). See [[adr-0008-secrets-stored-as-hashes]].
- The forgot-password event carries the address, and the link token is not in it (see [[events-and-outbox]]).
- Password change, reset and unlock all end sessions in the same statement as the change (rules 25,
  31, 34). A stale request learns that a recovery happened, from `401 session_ended` or `400
  invalid_current_password` (see [[accepted-risks]], AR-11).

## Tests that pin it

- `backend/internal/domain/user/service_test.go#TestValidatePassword`: the 8 and 72 byte limits, measured in bytes.
- `backend/internal/domain/user/rehash_test.go#TestVerifyPassword_EveryFailurePathSpendsTheSameWork`: every failure path does one target-cost comparison of work.
- `backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AfterDeadlineRefusesOldHash`: the grace-period refusal.
- `backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt`: the administrator exemption.
- `backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount`: a correct password is honoured after a spent budget.
- `backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount`: the budget keys on the typed address, and a nonexistent address is counted. (The name says account; the body does not key on an account id.)
- `backend/internal/server/login_tarpit_test.go#TestLoginTarpit_SlowsAnOverBudgetAccount`: the tarpit delays an over-budget account.
- `backend/internal/server/handler_password_reset_test.go#TestForgotPassword_AnswersTheSameForAKnownAndAnUnknownAddress`: the same `202` for both.
- `backend/internal/server/handler_password_reset_test.go#TestResetPassword_EndsEverySessionTheAccountHolds`: the reset ends sessions.
- `backend/internal/server/handler_password_reset_test.go#TestResetPassword_TheLinkIsStoredHashed`: the link is stored as a hash.
- `backend/internal/server/password_change_test.go#TestChangePassword_RequiresTheCurrentPassword`: a wrong or missing current password is `400 invalid_current_password`.
- `backend/internal/server/must_change_password_test.go#TestMustChangePassword_OnlyThePasswordChangeIsAllowedUntilItIsDone`: the must-change gate.
- `backend/cmd/server/unlock_test.go#TestUnlock_AppliesEveryEffectInOneGo`: every unlock effect, in one transaction.
- `backend/internal/server/setup_atomic_test.go#TestSetup_ConcurrentRequestsMakeOneAdmin`: concurrent setup makes one administrator.
- `backend/internal/server/setup_closed_test.go#TestSetup_StaysClosedWhenEveryAccountIsGone`: setup stays closed.

## Rebuild checklist

- [ ] C1 tables listed and linked (`users`, `password_reset_tokens`, `sessions`, `rate_limit_counters`, `settings`)
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings keys and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit actions listed
- [ ] C7 UI pages named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked ([[adr-0006-sessions-are-server-rows]], [[adr-0008-secrets-stored-as-hashes]], [[adr-0010-fresh-proof-for-credentials]], [[adr-0011-rate-limits-in-database]])
- [ ] C10 open questions flagged
- [ ] C11 every fact a rebuilder needs is stated here
- [ ] Feature-specific: the password rule in bytes (8 to 72); bcrypt cost 12; the sign-in order; the failure budget keyed on a hash of the typed address; the tarpit; the grace period and its admin exemption; the reset link (32 random bytes, SHA-256 stored, 30 minutes, single use, no session); the change-password order; the must-change gate; the unlock transaction; the setup 409 and advisory lock.

## Open questions

The items that no test pins are marked with a callout in Rules and Edge cases. No code-versus-comment question is open at this pin.
