---
title: Self-service signup
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/database/registrationstore/registrationstore.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/registration/**
  - backend/internal/domain/ticket/actor.go
  - backend/internal/server/handler_proof_convert.go
  - backend/internal/server/handler_signup.go
  - backend/internal/server/notify/outbox.go
  - backend/internal/server/routes.go
  - backend/queries/pending_registrations.sql
design_sections:
  - Self-Service Signup (Optional, Off by Default)
  - First-run setup and signup links (C-16, C-17)
migrations: ["000011", "000032", "000033", "000073", "000090"]
openapi_tags: ["Signup"]
aliases: [signup, self signup, registration]
---
# Self-service signup

Self-service signup lets a visitor create a `user`-role account for themselves. The visitor gives an address, and the server mails a link to it. Opening the link lets the visitor choose a display name and a password, and the account is created and the visitor is signed in. The address has to be proved before the account exists. The feature is off by default and is switched on in the administrator's settings.

**Spec:** `DESIGN.md`, section "Self-Service Signup (Optional, Off by Default)" and the signup paragraph of "First-run setup and signup links (C-16, C-17)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the signup settings and the status route; the signup request and its single answer; the pending registration and its lifetime; the verification link, its token and its hash; the mail, which is sent from the outbox at send time; the verification lookup and the verify POST; the account and session created at verify.

Out: the notification outbox and the mail transport ([[notifications-and-email]], [[events-and-outbox]]); the password rules and sign-in after this ([[local-auth-and-passwords]]); the factors a new account owes ([[mfa-totp]], [[passkeys]]); the setup wizard, which shares the link-token design ([[setup-and-first-run]]); the table ([[data-identity-and-sessions#pending_registrations]]).

See also [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[email-case]] for how email addresses are stored and compared ignoring case.

## Concepts

- **Pending registration**: one row per address that has asked for an account and not yet verified it. See [[glossary#Requester]] for the role the account gets.
- **Verification link**: `{BASE_URL}/verify-email?token=…`. Its token is 32 random bytes, written as 64 lower-case hex characters.
- **Legacy link**: a link mailed before 1.3.0, whose token is a UUID. It works until its own 24-hour expiry (rule 14). The code's comments mark the legacy lookup and the `token` column for removal after 2027-01-31; that is a comment, not a runtime deadline.
- **Verdict**: an answer about the link itself: unknown or used, expired, or an address that has since gained an account. A verdict is `422`. A fault is `500`.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `pending_registrations` | inserts or updates one row per address (`email`, `expires_at`, `created_at`); writes `token_hash` when a mail is about to go; reads by `token_hash`, by legacy `token`, and by `id`; deletes the row when the account is created | `[[data-identity-and-sessions#pending_registrations]]` |
| `users` | creates the `user`-role account at verify (through the user service); reads `email` for the taken check | `[[data-identity-and-sessions#users]]` |
| `settings` | reads `self_signup_enabled`, `open_registration_enabled`, `allowed_email_domains`, `saml_enabled` (status), and the MFA and passkey settings used at verify | `[[settings-keys]]` |

Migrations: `000011` creates the table with a `password_hash`, a `display_name` and a `token` UUID column. `000032` and `000033` stop writing the first two and clear their values. `000073` adds `token_hash` with a partial unique index, and makes `token` nullable with no default.

## Rules

1. Signup is refused with `403 signup_disabled` while `self_signup_enabled` is off. This check comes before the rate limit and before the body is read. The same answer is given while `saml_enabled` is on, with the message "sign in with single sign-on: this help desk does not take email signups", because the account would have only a password, which sign-in refuses. Both verify-email routes give it too, after the token's shape is checked and before the link is looked up or spent, so the link works again if the setting is switched off in time. A read of `saml_enabled` that fails is `500 internal_error`. (src: backend/internal/server/handler_signup.go#Server.handleSignup) (spec: DESIGN.md, section "Self-Service Signup (Optional, Off by Default)")
2. The status route reports `enabled`, `open_registration`, `restricted_by_domain_list` and `saml_enabled`. `enabled` is true only when `self_signup_enabled` is on and `saml_enabled` is off. `open_registration` is true only when the setting is on and no domain list is set, because a non-empty list overrides it. The status route reads the list with `AllowedEmailDomains`, which reports no list when the read fails, so a read fault shows the instance as unrestricted. That answer is display only: the signup decision reads the list with `ReadAllowedEmailDomains` (rule 5). (src: backend/internal/server/handler_signup.go#Server.handleSignupStatus) (src: backend/internal/domain/admin/service.go#Service.AllowedEmailDomains) (spec: DESIGN.md, section "Self-Service Signup (Optional, Off by Default)")
3. A signup request is counted against the auth limiter under the key `signup:` plus the client prefix: the IPv4 address, or the /64 of an IPv6 address (`ticket.ClientPrefix`). The limiter takes its per-minute budget from `AUTH_RATE_LIMIT_PER_MINUTE` (default 10; `0` turns it off). An exhausted budget answers `429` with `Retry-After`. The verify-email routes use the same limiter under the key `verify-email:` plus the same client prefix; the test pins that side. (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (src: backend/internal/server/handler_signup.go#Server.handleSignup) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/config/config.go#Config) (test: backend/internal/server/handler_signup_token_test.go#TestVerifyEmail_Limited) (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64)
4. The address is validated as a single bare address before anything is stored. A quoted local part or a non-ASCII address is refused as `400 bad_request`. (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/domain/registration/service_test.go#TestRegister_RefusesAMalformedEmailBeforeStoringAnything)
5. The domain is checked before anything is stored. With a non-empty list, only listed domains may sign up (`422 domain_not_allowed`). With an empty list, signup is refused as `422 domain_not_allowed` unless `open_registration_enabled` is on. The list is read before `Register` runs, and a read that fails answers `500 internal_error` with nothing stored (the handler logs it at ERROR through `handleError`). (src: backend/internal/server/handler_signup.go#Server.handleSignup) The match compares the lower-cased, trimmed list entry with the domain part of the address as `ValidateEmail` returned it. It does not apply the IDNA conversion that the user package's domain check (used by OIDC and SAML sign-in) applies, and it does not apply an administrator's exemption from the list (`users.domain_exempt`): the exemption skips the comparison for an administrator's single sign-on only and never widens who may sign up. (src: backend/internal/domain/user/federation.go#AdmitsDomain) (src: backend/internal/domain/registration/service.go#isEmailDomainAllowed) (src: backend/internal/domain/registration/service.go#Service.Register) (test: backend/internal/domain/registration/service_test.go#TestIsEmailDomainAllowed) (spec: DESIGN.md, section "Self-Service Signup (Optional, Off by Default)") (test: backend/internal/server/allowed_domains_fault_test.go#TestSignup_AnUnreadableDomainListIs500)
6. Every signup that passes those checks does the same work: the address is checked for an existing account, a pending row is written, and one verification event is queued. The response is `202` with the same body, `{"message": "Check your email to complete registration."}`, whether or not the address already has an account. The check for an existing account ignores case, deleted accounts included: every stored address is lower case and the lookup lowers its parameter (`EmailIsTaken`, migration `000090`), so an address in other capitals of an existing account counts as taken and no mail is sent. (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/internal/server/handler_signup.go#signupAccepted) (src: backend/queries/users.sql:44) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_SignupForAnExistingAddressInOtherCapitalsMailsNothing) (test: backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork) (test: backend/internal/domain/registration/service_test.go#TestRegister_StopsWhenTheAddressAlreadyHasAnAccount)
7. The pending row is upserted on `lower(email)`. A repeat signup keeps the row's `id`, sets a new 24-hour expiry, and clears both `token` and `token_hash`. The older link stops working at once. (src: backend/queries/pending_registrations.sql:1) (src: backend/internal/database/registrationstore/registrationstore.go#Store.Upsert) (test: backend/internal/server/handler_signup_token_test.go#TestSignup_RepeatInvalidatesOlderLink) (spec: DESIGN.md, section "Self-Service Signup (Optional, Off by Default)")
8. The 24-hour lifetime is `tokenTTL` in `registration.go`. (src: backend/internal/domain/registration/registration.go#tokenTTL)
9. A signup queues one `registration.verify` event naming only the row's id. The mail is sent by the outbox worker, not on the request. (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/internal/server/notify/outbox.go#VerificationDispatcher.Dispatch) (test: backend/internal/domain/registration/service_test.go#TestRegister_QueueFailureIsReturned)
10. When the worker sends the mail, `SendVerification` re-reads the row. It sends nothing when the row is gone, the row has expired, or the address now has an account (deleted accounts count as having one). (src: backend/internal/domain/registration/service.go#Service.SendVerification) (test: backend/internal/domain/registration/service_test.go#TestSendVerification) (test: backend/internal/domain/registration/service_test.go#TestSendVerification_NoRowUpdatedSendsNothing)
11. The link's token is 32 random bytes from `crypto/rand`, written as 64 lower-case hex characters. Only its SHA-256 (hex) is stored, in `token_hash`. The raw token exists only in the mail. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (test: backend/internal/server/handler_signup_token_test.go#TestSignup_LinkTokenIsHashedAtRest) (test: backend/internal/domain/registration/service_test.go#TestSendVerification_MailsARawTokenAndStoresItsHash)
12. A new token is made each time a mail is sent, and `SetTokenHash` replaces the stored hash. The `expires_at > now()` guard is in the same statement, so an expired row gets no link. (src: backend/internal/domain/registration/service.go#Service.SendVerification) (src: backend/queries/pending_registrations.sql:18)
13. A token with the 64-hex shape is looked up by `token_hash`. Its input is lower-cased before hashing, so an upper-case copy works. (src: backend/internal/domain/registration/service.go#Service.find) (test: backend/internal/server/handler_signup_token_test.go#TestSignup_UpperCaseLinkTokenWorks)
14. A UUID token is a legacy link. It is looked up only in the old `token` column and only on a row that has no hash. A hashed row's link is the hash, so a legacy UUID cannot reach it. (src: backend/internal/domain/registration/service.go#Service.find) (src: backend/queries/pending_registrations.sql:28) (test: backend/internal/server/handler_signup_token_test.go#TestSignup_LegacyUUIDLinkStillWorks) (test: backend/internal/server/handler_signup_token_test.go#TestSignup_LegacyLookupIgnoredOnceHashed)
15. A token that `uuid.Parse` accepts (the canonical form, the braces form, the `urn:uuid:` form, or 32 hex digits without hyphens) or that is 64 hex characters passes this check. Any other token is refused as `422 token_invalid` before any lookup. (src: backend/internal/server/handler_signup.go#validLinkToken) (test: backend/internal/server/handler_signup_token_test.go#TestSignup_MalformedTokenIs422)
16. `GET /api/v1/auth/verify-email?token=` returns the address the link names, and nothing else, without using the link. A verdict is `422` (`token_expired` or `token_invalid`). (src: backend/internal/server/handler_signup.go#Server.handleLookupVerification) (src: backend/internal/domain/registration/service.go#Service.Lookup) (test: backend/internal/server/handler_signup_verify_test.go#TestVerifyEmailLookup) (test: backend/internal/server/handler_signup_verify_test.go#TestVerifyEmailLookup_AddressThatNowHasAnAccountIs422)
17. `POST /api/v1/auth/verify-email` takes `token`, `display_name` and `password`. It refuses a malformed token as `422 token_invalid`, a blank display name as `400 display_name_required`, and a display name holding a NUL or not valid UTF-8 as `400 bad_request`. The token lookup runs before the name and password checks, so an unknown token with a blank name is answered `422 token_invalid`, not `400`. A password under 8 bytes is `400 password_too_short` and one over 72 bytes is `400 password_too_long`. These refusals come before anything is written, so the link still works. (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/domain/registration/service.go#Service.Verify) (src: backend/internal/domain/user/service.go#ValidatePassword) (test: backend/internal/domain/registration/service_test.go#TestVerify_RequiresADisplayName) (test: backend/internal/domain/registration/service_test.go#TestVerify_HoldsThePasswordLengthRule)
18. Verify creates the account with role `user`, the address from the row, and the chosen name and password, through the user service. The create does not release a deleted account's address, so a link whose address a deleted account still holds is dead (edge case 2). It then deletes the pending row. A failed delete is discarded, so a row can remain. (src: backend/internal/domain/registration/service.go#Service.Verify)
19. An address that gained an account after the link was mailed is refused as a verdict, `422 token_invalid`, and not as a fault. (src: backend/internal/domain/registration/service.go#Service.Verify) (test: backend/internal/server/handler_signup_verify_test.go#TestVerifyEmail_AnAddressThatGainedAnAccountIsADeadLink)
20. A verify fault that is not a verdict is `500 internal_error`, so the page keeps its form. (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_signup.go#isVerificationVerdict) (test: backend/internal/server/handler_signup_verify_test.go#TestVerifyEmail_AFaultIsNotADeadLink) (test: backend/internal/domain/registration/service_test.go#TestVerify_TellsAFaultFromAVerdict)
21. The new session's `ProvedAt` is now, because the person just chose a password, and its `ProvedWith` is `password`. A new account holds no factor, so the session owes only the enrolment steps that the role requires (`MFARequiredFor` and the passkey requirement, each of which folds in its instance setting). A session that still owes a factor gets a pending deadline of the 15-minute enrolment window (`PendingDeadline(now, true)`), because a new account can owe only an enrolment. (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/domain/auth/session.go#PendingDeadline) (test: backend/internal/server/handler_signup_verify_test.go#TestVerifyEmail_ASessionThatOwesEnrolmentCanEnrol)
22. The response to a successful verify carries `user`, `mfa_enrollment_needed` and `passkey_enrollment_needed`. (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail)
23. The pending row of an expired link is not removed. Nothing sweeps the table: the only delete is the one in Verify. (src: backend/internal/domain/registration/service.go#Service.Verify) (src: backend/queries/pending_registrations.sql:34)
24. The verify step does not check the domain list again (it does check `saml_enabled`, rule 1). The list is checked when the request is made, so a link mailed before the list was narrowed still creates an account when it is used. (`Service.Verify` never reads `allowed_email_domains`.) (src: backend/internal/domain/registration/service.go#Service.Verify) (src: backend/internal/domain/registration/service.go#Service.Register)
25. A signup request ignores any `password` and `display_name` the client sends. Both are declared in the body and not used. (src: backend/internal/server/handler_signup.go#Server.handleSignup) (test: backend/internal/server/handler_signup_verify_test.go#TestSignup_PasswordIsChosenAtVerificationNotAtSignup)
26. A successful verify converts the copy-recipient rows of the verified address into the new account, through `convertCopies` with `ticket.ConvertedBySignup`. The conversion runs after the session is written; OIDC (rule 38 of [[oidc]]) and SAML (rule 45 of [[saml]]) run it before the session. `convertCopies` never fails the proof: a failure is logged. See [[copy-recipients]]. (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_proof_convert.go#Server.convertCopies) (test: backend/internal/server/handler_proof_conversion_test.go#TestVerifyEmail_Converts)

## Edge cases

1. A signup for an address that already has an account: `Register` returns `ErrAlreadyRegistered`, the handler answers `202`, and no verification mail is sent. (test: backend/internal/domain/registration/service_test.go#TestRegister_StopsWhenTheAddressAlreadyHasAnAccount)
2. A signup for an address whose account was deleted: `Register` returns `ErrAlreadyRegistered` and sends no mail, because the deleted row still owns the address. The handler answers `202`. (test: backend/internal/domain/registration/service_test.go#TestRegister_ADeletedAccountStillOwnsItsAddress)
3. A signup with a queue failure returns the error to the handler. (test: backend/internal/domain/registration/service_test.go#TestRegister_QueueFailureIsReturned)
4. A link opened after its 24 hours is answered `422 token_expired` (the test drives the verify POST). (test: backend/internal/server/handler_signup_verify_test.go#TestVerifyEmail_AnExpiredLinkIsADeadLink)
5. The verification mail goes to the address stored on the pending row, read when it is sent, not to any address the signup request carried. (test: backend/internal/domain/registration/service_test.go#TestRegister_MailsTheStoredAddressNotTheRequestedOne) (test: backend/internal/domain/registration/service_test.go#TestRegister_MailsTheStoredAddressNotTheRequestedOne)
6. A pending row that expires and is never used stays in the table. (src: backend/queries/pending_registrations.sql:34) (see rule 23)

> [!question] No test pins this.

## Flows

```mermaid
stateDiagram-v2
    [*] --> Pending: POST /auth/signup (valid, allowed, not refused)
    Pending --> Pending: POST /auth/signup again (keeps id, clears link, new expiry)
    Pending --> Linked: outbox sends mail (SetTokenHash, address free)
    Pending --> Expired: 24 hours pass (row stays, not swept)
    Linked --> Verified: POST /auth/verify-email (token ok, name and password ok)
    Linked --> Dead: address gains an account (verdict 422)
    Linked --> Expired: 24 hours pass
    Verified --> [*]: account created, row deleted, session written
    Expired --> Pending: POST /auth/signup again
```

Caption: the life of a pending registration. Drawn from `Service.Register`, `Service.SendVerification`, `Service.Lookup` and `Service.Verify` (src: backend/internal/domain/registration/service.go#Service.Verify). The `Linked` state is a row with a `token_hash`; a row with a taken address is never linked.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/auth/signup/status` | signupStatus | anyone (`AuthSignIn`) |
| POST | `/api/v1/auth/signup` | signup | anyone while `self_signup_enabled` is on and `saml_enabled` is off (`AuthSignUp`; `403 signup_disabled` otherwise) |
| GET | `/api/v1/auth/verify-email` | lookupVerification | anyone (`AuthSignIn`) |
| POST | `/api/v1/auth/verify-email` | verifyEmail | anyone (`AuthSignIn`) |

Capability rows: `AuthSignUp` and `AuthSignIn` in `backend/internal/domain/capability/table.go`. Route mapping: `RouteCaps` in `backend/internal/domain/capability/routes.go#RouteCaps`. The routes are in `backend/internal/server/routes.go#Server.authRouter`.

Error codes of this surface: `403 signup_disabled`; `202` for every accepted signup; `422 domain_not_allowed`; `400 bad_request` for an invalid address; `429` from the limiter; `422 token_invalid`, `422 token_expired`; `403 signup_disabled` from both verify-email routes while `saml_enabled` is on; `400 display_name_required`, `400 password_too_short`, `400 password_too_long`; `500 internal_error`.

### MCP tools

None.

### UI

- `frontend/src/pages/SignupPage.tsx` (the route `/signup` in `frontend/src/router.tsx`): asks for the address only. It reads the status route to decide whether to show itself.
- `frontend/src/pages/VerifyEmailPage.tsx` (the route `/verify-email`): takes the token from the address and removes it from the address bar, shows the address from the lookup, then asks for the name and the password. On `403 signup_disabled` it shows the server's message and a link to sign in instead of the form.
- `frontend/src/pages/LoginPage.tsx`: offers **Create one** from the status route.

![Create an account form with a single email field and a Create account button](../../assets/screenshots/20-signup.png)

*Screen: self sign-up, email step, signed out, main seed. Shot 20-signup.png, captured at 7ca7e671078d.*

![Finish creating your account form with email, display name, password and confirm password fields](../../assets/screenshots/21-verify-email.png)

*Screen: self sign-up, finish account, signed out, main seed. Shot 21-verify-email.png, captured at 7ca7e671078d.*

## Configuration

Settings keys (see [[settings-keys]]):

- `self_signup_enabled` (boolean, default `false`): the switch. Turning it on is refused with `400 email_required` while email is not configured. See [[settings-keys#self_signup_enabled]].
- `open_registration_enabled` (boolean, default off): allows signup for any domain when the domain list is empty.
- `allowed_email_domains` (list): when non-empty, only these domains may sign up. It overrides open registration. A list that cannot be read refuses the signup with `500`; it is never taken as unrestricted.
- `saml_enabled` refuses signup and verification while it is on (rule 1), and the status route reports it.

Environment variables: `BASE_URL` for the link, and `AUTH_RATE_LIMIT_PER_MINUTE` for the signup and verify budget (`backend/internal/config/config.go`).

## Events and audit

- Queued: `registration.verify` (the event type `EventRegistrationVerify`), with the payload `pending_id` only (`backend/internal/domain/notification/notification.go`).
- Sent by the outbox worker through `registration.Service.SendVerification` (`backend/internal/server/notify/outbox.go`).
- Audit: none is written by signup or verify. The new account's creation writes no user audit entry in the user service (see [[users-and-user-management]]).

## Security notes

- **No address oracle.** The `202` answer, the work done and the timing are the same for a taken and a free address on the request. The mail is decided off the request (rule 6, rule 10).
- **Token at rest.** For links mailed since 1.3.0, the raw token is never stored. Only the SHA-256 is (rule 11). The legacy UUID column is still read for a row that has no hash (rule 14), so a table read can still complete a link mailed before 1.3.0 until that row expires. The code's comments mark the column for removal after 2027-01-31; no code enforces that date.
- **Single key.** For a row with a hash, the hash of the link is the only key that finds it (rules 13 and 14).
- **Brute force.** The verify lookup and the verify POST share one budget under the key `verify-email:` plus the client prefix (IPv4 address or IPv6 /64), not a budget per address (src: backend/internal/server/handler_signup.go#Server.handleLookupVerification) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail). A malformed token is refused before a lookup (rule 15). (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64)
- **Password at verify.** The password is chosen by the person who holds the inbox, not at signup, so a second signup cannot set it (rule 25).
- **No sweep.** Expired pending rows are not deleted (rule 23). Their hash is still a row a lookup could match until the address signs up again or the row is verified; a lookup refuses an expired one by time.

## Tests that pin it

- `backend/internal/server/handler_signup_token_test.go#TestSignup_LinkTokenIsHashedAtRest`: the row stores only the hash; the raw token is nowhere in the row; the hash is not a link.
- `backend/internal/server/handler_signup_token_test.go#TestSignup_LegacyUUIDLinkStillWorks`: a UUID link still works.
- `backend/internal/server/handler_signup_verify_test.go#TestSignup_PasswordIsChosenAtVerificationNotAtSignup`: a signup body with a password creates no password.
- `backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork`: the same write work for both addresses.
- `backend/internal/domain/registration/service_test.go#TestVerify_TellsAFaultFromAVerdict`: a fault is not reported as a dead link.

## Rebuild checklist

- [ ] C1 tables listed and linked: `pending_registrations`, `users`, `settings`.
- [ ] C2 routes listed with operationId and capability cell (see Interfaces).
- [ ] C3 MCP twins: none.
- [ ] C4 settings keys and environment variables linked.
- [ ] C5 rules and edge cases numbered and cited.
- [ ] C6 events and audit: `registration.verify` queued; no audit.
- [ ] C7 UI pages named by path.
- [ ] C8 pinning tests named.
- [ ] C9 related ADRs linked: [[adr-0008-secrets-stored-as-hashes]] (the link token is stored as its hash).
- [ ] C10 open questions flagged.
- [ ] C11 every fact a rebuilder needs is stated here.
- [ ] Feature-specific: 32 random bytes, hex-encoded, SHA-256 stored; a repeat signup clears both token columns; verify checks name, then password, then creates the user; the legacy UUID path only for rows with no hash.

## Open questions

> [!question] The comment on `ErrNotFound` in `registration/service.go` reads in full: "ErrNotFound is a pending registration that no longer exists: verified, replaced by a later signup for the same address, or swept after expiry." The code has no sweep: the only delete is the one in Verify, and an expired row stays until the address signs up again or verifies. See [[data-identity-and-sessions#pending_registrations]].

> [!question] DESIGN.md, section "Self-Service Signup (Optional, Off by Default)", the "The display name and password are chosen at verification" bullet, says: "`400 password_too_short` for a password under 8 characters and `400 password_too_long` for one over 72 bytes". The code's `user.ValidatePassword`, which the verify step calls, reads `if len(plain) < MinPasswordLength { return ErrPasswordTooShort }` and `if len(plain) > MaxPasswordLength { return ErrPasswordTooLong }`: `len` counts bytes for both limits, and `ErrPasswordTooShort` reads "password must be at least %d characters". A seven-character password with one accented letter is eight bytes and passes the minimum. Which unit is intended for the minimum?

