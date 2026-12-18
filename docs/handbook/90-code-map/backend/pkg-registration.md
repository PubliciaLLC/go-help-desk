---
title: "Package registration"
type: package
area: code-map
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/registration/**
design_sections:
  - Self-Service Signup (Optional, Off by Default)
migrations: []
openapi_tags: []
aliases: [registration package, self-service signup]
---
# Package registration

`backend/internal/domain/registration`

## Responsibility

The package runs self-service signup. A visitor gives an email address; the package checks the address and its domain, stores a pending registration with a 24-hour life, and queues a verification email. When the visitor follows the link, the package creates the account with the display name and password they chose now, and deletes the pending record. It does not send mail itself: it queues an event, and the verification mailer is wired by `cmd/server`.

**Spec:** `DESIGN.md`, section "Self-Service Signup (Optional, Off by Default)". The feature chapter is [[self-service-signup]]. DESIGN.md wins on conflict.

## Imports

- Allowed: `internal/domain/auth` (token hashing: `auth.HashToken`), `internal/domain/notification` (the dispatcher and the event types), `internal/domain/user` (validation, the user type, `CreateUserInput`), and `github.com/google/uuid`.
- Forbidden: the database, the server and the mail transport. The mailer is an interface (`Mailer`).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `tokenTTL` | const | 24 hours: a pending registration's life. (src: backend/internal/domain/registration/registration.go#tokenTTL) |
| `PendingRegistration` | type | The pending row: ID, email, the legacy token, its hash, expiry and creation time. (src: backend/internal/domain/registration/registration.go#PendingRegistration) |
| `Store` | interface | `Upsert`, `GetByToken`, `GetByTokenHash`, `SetTokenHash`, `GetByID` and `Delete`. (src: backend/internal/domain/registration/registration.go#Store) |
| `Mailer` | interface | Sends the verification mail. (src: backend/internal/domain/registration/registration.go#Mailer) |
| `ErrTokenExpired`, `ErrNotFound`, `ErrInvalidEmail`, `ErrAlreadyRegistered`, `ErrDisplayNameRequired`, `ErrDomainNotAllowed`, `ErrOpenRegistrationRequired` | vars | The refusals of the flow. (src: backend/internal/domain/registration/service.go#ErrTokenExpired) (src: backend/internal/domain/registration/service.go#ErrOpenRegistrationRequired) |
| `Service` | type | Holds the store, the user creator, the mailer, the dispatcher and the base URL. (src: backend/internal/domain/registration/service.go#Service) |
| `NewService` | func | Builds the service. (src: backend/internal/domain/registration/service.go#NewService) |
| `Service.Register` | method | Validates the address and domain, stores a pending row, and queues the verification event. (src: backend/internal/domain/registration/service.go#Service.Register) |
| `Service.SendVerification` | method | Called when the verification event is delivered: checks the row and sends the mail. (src: backend/internal/domain/registration/service.go#Service.SendVerification) |
| `Service.Lookup` | method | Finds a pending row by token for the sign-up form. (src: backend/internal/domain/registration/service.go#Service.Lookup) |
| `Service.Verify` | method | Creates the user and deletes the pending row. (src: backend/internal/domain/registration/service.go#Service.Verify) |
| `Service.find` | method | Resolves a token: a UUID is looked up as the legacy token, anything else as a hash. (src: backend/internal/domain/registration/service.go#Service.find) |
| `isEmailDomainAllowed` | func | The domain rule (Rule 5). (src: backend/internal/domain/registration/service.go#isEmailDomainAllowed) |

## Who calls it

- `cmd/server/main.go` (`run`) builds the service with `NewService` and wires `SendVerification` into the verification dispatcher. (src: backend/cmd/server/main.go#run)
- `internal/server` holds it as `Server.registration` and calls `Register`, `Lookup` and `Verify` from the signup handlers in `internal/server/handler_signup.go` (`handleSignup` calls `Register`, `handleLookupVerification` calls `Lookup` and `handleVerifyEmail` calls `Verify`).
- The verification mailer is `notify.NewVerificationDispatcher(registrationSvc.SendVerification)`, wired in `cmd/server/main.go`. `internal/server/notify/outbox.go` refers to `SendVerification` in a comment only. (src: backend/cmd/server/main.go#run)

## Rules

1. `Register` validates the address with `user.ValidateEmail` before any store call. An invalid address returns `ErrInvalidEmail`. (src: backend/internal/domain/registration/service.go#Service.Register) (test: backend/internal/domain/registration/service_test.go#TestRegister_RefusesAMalformedEmailBeforeStoringAnything)
2. `Register` stores the address that `user.ValidateEmail` returns, not the one the caller sent: trimmed, ASCII only, a bare address with no display name, and lower-cased, so the pending row, the account check and the account that `Verify` creates all use the one spelling (every address is lower case, migration 000090). (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/domain/registration/service_test.go#TestRegister_AcceptsAndNormalisesARealAddress)
3. `Register` refuses an address whose domain is not allowed: with no allowed domains and open registration off, it returns `ErrOpenRegistrationRequired`; with allowed domains and no match, `ErrDomainNotAllowed`. (src: backend/internal/domain/registration/service.go#Service.Register)
4. `Register` writes a pending row with an expiry 24 hours ahead and the creation time. For an address with no pending row the row gets a new UUID. For an address that already has one (the match is on `lower(email)`), the existing row is updated in place: it keeps its ID, takes the new expiry and creation time, and both token columns are cleared, so any earlier link stops working at once (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/internal/domain/registration/registration.go#tokenTTL) (src: backend/queries/pending_registrations.sql:9)
5. `isEmailDomainAllowed` allows every address when the allowed list is empty and open registration is on; with a non-empty list it allows only an address whose domain equals one entry after that entry is trimmed and lower-cased. The address's own domain is not lower-cased here: the cited test pins `a@EXAMPLE.COM` against `example.com` as not allowed. `Register` passes an address that `user.ValidateEmail` has already lower-cased. (src: backend/internal/domain/registration/service.go#isEmailDomainAllowed) (test: backend/internal/domain/registration/service_test.go#TestIsEmailDomainAllowed)
6. `Register` queues a `registration.verify` event (`notification.EventRegistrationVerify`) carrying the pending ID, and does not send the mail. (src: backend/internal/domain/registration/service.go#Service.Register)
7. `Register` checks whether the address already has an account and returns `ErrAlreadyRegistered` after it has stored and queued the pending row. A taken address therefore does the same write and queue work as a free one. (src: backend/internal/domain/registration/service.go#Service.Register) (test: backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork)
8. `Verify` refuses a token whose row has passed its expiry with `ErrTokenExpired`, before it reads the name or the password. (src: backend/internal/domain/registration/service.go#Service.Verify)
9. `Verify` refuses a blank display name (after trimming) with `ErrDisplayNameRequired`, and a password that `user.ValidatePassword` rejects, before creating anything. (src: backend/internal/domain/registration/service.go#Service.Verify)
10. `Verify` creates the user with the role `user` (`RoleUser`) and the stored address. (src: backend/internal/domain/registration/service.go#Service.Verify)
11. A user-creation error for a taken email is returned as `ErrAlreadyRegistered`. (src: backend/internal/domain/registration/service.go#Service.Verify)
11a. A user-creation error that is a refusal of the input (`user.ErrValidation`, for example a NUL character in the display name) is returned as it is, so the handler can answer it as the caller's mistake and not as a fault wrapped with `creating user`; any other error is wrapped as `creating user`. (src: backend/internal/domain/registration/service.go#Service.Verify)

> [!question] No registration test pins the pass-through of `user.ErrValidation`.

12. After the account is created, `Verify` deletes the pending row. The delete's error is discarded with `_ = err`, so a failed delete does not fail the sign-up. (src: backend/internal/domain/registration/service.go#Service.Verify)
13. `find` treats a token that parses as a UUID as the legacy token and looks it up with `GetByToken`. Any other token is lower-cased, hashed with `auth.HashToken` and looked up with `GetByTokenHash`. (src: backend/internal/domain/registration/service.go#Service.find)
14. `SendVerification` mails nothing and returns nil in four cases: the pending row is not found; it has expired; the address now has an account; `SetTokenHash` reports that no live row was updated. Otherwise it makes the link token with `auth.GenerateToken`, stores only its hash with `SetTokenHash` (which replaces any earlier link), and mails the raw token to the address on the row. A mail error is returned so the worker retries, and the retry makes a new token. (src: backend/internal/domain/registration/service.go#Service.SendVerification) (test: backend/internal/domain/registration/service_test.go#TestSendVerification_NoRowUpdatedSendsNothing) (test: backend/internal/domain/registration/service_test.go#TestSendVerification_MailsARawTokenAndStoresItsHash)
15. `Lookup` refuses an expired token with `ErrTokenExpired`, and an address that now has an account with `ErrAlreadyRegistered`. (src: backend/internal/domain/registration/service.go#Service.Lookup) (test: backend/internal/domain/registration/service_test.go#TestLookup_RefusesAnAddressThatNowHasAnAccount)

## Edge cases

1. A malformed address: refused before the store is touched. (test: backend/internal/domain/registration/service_test.go#TestRegister_RefusesAMalformedEmailBeforeStoringAnything)
2. An address that already has an account: `ErrAlreadyRegistered`, with the same work done. (test: backend/internal/domain/registration/service_test.go#TestRegister_StopsWhenTheAddressAlreadyHasAnAccount) (test: backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork)
3. An account that was deleted, while its address stays in use: the address is still treated as taken. (test: backend/internal/domain/registration/service_test.go#TestRegister_ADeletedAccountStillOwnsItsAddress)
4. The queue refuses the event: `Register` returns the error. (test: backend/internal/domain/registration/service_test.go#TestRegister_QueueFailureIsReturned)
5. A verification for a row whose token is expired: `Verify` returns `ErrTokenExpired`. Pinned by the "token expired" subtest of `TestVerify`. (src: backend/internal/domain/registration/service.go#Service.Verify) (test: backend/internal/domain/registration/service_test.go#TestVerify)

6. A failed delete of the pending row after the account is created: the sign-up succeeds and the row stays. No test pins this. (src: backend/internal/domain/registration/service.go#Service.Verify)

> [!question] No test pins this. Rule 12 discards the error; the row would remain until it expires, and the link would then fail with `ErrAlreadyRegistered` or `ErrTokenExpired`. Whether that is the intent is not stated in code or DESIGN.md.

## Flows

```mermaid
sequenceDiagram
    participant V as visitor
    participant H as signup handler
    participant S as registration.Service
    participant D as notification dispatcher
    participant O as outbox delivery
    V->>H: email
    H->>S: Register(email, allowed domains, open)
    S->>S: ValidateEmail, domain rule, EmailIsTaken
    S->>S: Upsert pending row (24h)
    S->>D: queue registration verify event
    S-->>H: nil, or ErrAlreadyRegistered
    D->>O: event delivered later
    O->>S: SendVerification(pending ID)
    V->>H: follows link, sets name and password
    H->>S: Verify(token, name, password)
    S->>S: create user, delete pending row
```

Sign-up in order. The mail is sent by the delivery path, not by `Register`. Drawn from `Register`, `SendVerification` and `Verify`. (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/internal/domain/registration/service.go#Service.Verify)

## Interfaces

### REST

The signup handlers are in `internal/server` (the `Server.registration` field calls `Register`, `Lookup` and `Verify`). The routes, paths and operation IDs were not read for this note. See [[self-service-signup]] and [[moc-api]].

### MCP tools

Not applicable.

### UI

Not applicable here; the sign-up page is in [[self-service-signup]].

## Configuration

The allowed domains and the open-registration switch are passed into `Register` by the caller (`allowedDomains`, `openReg`); this package does not read them. The base URL is passed to `NewService` (`baseURL`). See [[settings-keys]] for the keys the caller reads.

## Events and audit

- Raises `notification.EventRegistrationVerify` with the pending ID in its payload. (src: backend/internal/domain/registration/service.go#Service.Register)
- Writes no audit entries in this package.

## Security notes

- The link token is stored as a hash; the legacy UUID token is read only for rows that have no hash yet. (src: backend/internal/domain/registration/registration.go#Store.GetByToken) (src: backend/internal/domain/registration/service.go#Service.find)
- Rule 7 keeps the response the same whether the address is free or taken; the code does the same store and queue work in both cases, so the work is not a signal. Whether the HTTP response is identical was not traced.
- Rule 1 refuses a malformed address before the store is touched.

## Tests that pin it

- `backend/internal/domain/registration/service_test.go#TestRegister_RefusesAMalformedEmailBeforeStoringAnything`: a malformed address is refused before storage.
- `backend/internal/domain/registration/service_test.go#TestRegister_FreshAndTakenAddressesDoTheSameWork`: free and taken addresses do the same work.
- `backend/internal/domain/registration/service_test.go#TestRegister_ADeletedAccountStillOwnsItsAddress`: a deleted account keeps its address.
- `backend/internal/domain/registration/service_test.go#TestRegister_QueueFailureIsReturned`: a queue error is returned.
- `backend/internal/domain/registration/service_test.go#TestIsEmailDomainAllowed`: the domain rule.
- `backend/internal/domain/registration/service_test.go#TestVerify_HoldsThePasswordLengthRule`: the password rule on verify.
- `backend/internal/domain/registration/service_test.go#TestLookup_RefusesAnAddressThatNowHasAnAccount`: the lookup refusal.

`TestVerify` has the subtests "token not found", "token expired" and "happy path — user created"; "token expired" pins edge case 5. Other tests in `service_test.go`, by name: `TestRegister`, `TestRegister_AcceptsAndNormalisesARealAddress`, `TestRegister_MailsTheStoredAddressNotTheRequestedOne`, `TestRegister_StopsWhenTheAddressAlreadyHasAnAccount`, `TestSendVerification`, `TestSendVerification_MailsARawTokenAndStoresItsHash`, `TestSendVerification_NoRowUpdatedSendsNothing`, `TestLookup`, `TestLookup_ChoosesTheColumnByTheShapeOfTheToken`, `TestVerify_RequiresADisplayName` and `TestVerify_TellsAFaultFromAVerdict`.

## Rebuild checklist

- [ ] C1 the pending-registration table is in [[data-identity-and-sessions]] (not re-listed)
- [ ] C2 routes: see [[self-service-signup]]
- [ ] C3 n/a: no MCP tools
- [ ] C4 settings read by the caller: see [[settings-keys]]
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 the event is named (Events and audit)
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0008-secrets-stored-as-hashes]] (the hash of the link token)
- [ ] C10 open questions flagged
- [ ] C11 the 24-hour life, the refusals, and the verify order are stated here
- [ ] A rebuild refuses the same inputs in the same order (address, domain, taken, then the verify checks), and never mails from the sign-up call itself.

## Open questions

> [!question] The tests in this note were checked by name only, except where a rule says the body was read. A reviewer should read the bodies of the registration tests before the note moves past draft.

> [!question] Rule 12: a failed delete of the pending row is discarded. Is that intended? (src: backend/internal/domain/registration/service.go#Service.Verify)
