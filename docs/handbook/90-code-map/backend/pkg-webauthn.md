---
title: "Package webauthn"
type: package
area: code-map
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/webauthn/**
design_sections:
  - Passkeys (WebAuthn)
  - Passkey required for roles (#616 part c)
migrations: []
openapi_tags: []
aliases: [passkey package]
---
# Package webauthn

`backend/internal/domain/webauthn`

## Responsibility

The package runs the passkey (WebAuthn) ceremonies: the registration of a credential and the sign-in assertion. It wraps the `go-webauthn` library, hands the in-progress ceremony state to the caller as a plain JSON string (`Staged.Encode`; it is not signed or encrypted), which the caller keeps in the server-side session and never sends to the browser, maps the library's credential to its own `Credential` type, and refuses a sign-in whose signature counter did not advance. It does not decide whether a user must have a passkey; that is the auth and user rules.

**Spec:** `DESIGN.md`, sections "Passkeys (WebAuthn)" and "Passkey required for roles (#616 part c)". DESIGN.md wins on conflict. The feature chapters are [[passkeys]] and [[passkey-required-roles]].

## Imports

- Allowed: `github.com/go-webauthn/webauthn` (the library), `net/http` (the sign-in request is read from it), `encoding/json`, `net/url` and `github.com/google/uuid`. The package imports no logger: it returns errors and the handler logs them at the boundary. The package is in L3 but imports `net/http`, the one domain package besides `auth` to do so ([[layering-and-dependencies]] rule 16).
- Forbidden: the database and the server. The store is the `Store` interface (`webauthnstore` implements it).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Credential` | type | One registered passkey: its library ID, public key, sign count, transports, backup flags, and its owner. (src: backend/internal/domain/webauthn/credential.go#Credential) |
| `Credential.Synced` | method | True when the credential is backup-eligible. (src: backend/internal/domain/webauthn/credential.go#Credential.Synced) |
| `Store` | interface | Persistence of credentials. `CreateFromSession` writes a credential only while the caller's session may still make the change, and returns how many other sessions the write ended: a first factor ends the other sessions that proved no factor, except single sign-on sessions, and any other write ends none (src: backend/internal/domain/webauthn/credential.go#Store) (src: backend/internal/domain/webauthn/credential.go#Store.CreateFromSession) |
| `ErrCredentialExists`, `ErrAlreadyProtected`, `ErrSessionStale`, `ErrNotFound` | vars | Refusals: a duplicate credential, an account that already has a second factor, a session that an account change ended or restricted (or whose security epoch moved), and an unknown credential. (src: backend/internal/domain/webauthn/credential.go#ErrSessionStale) |
| `challengeTTL` | const | Five minutes. (src: backend/internal/domain/webauthn/service.go#challengeTTL) |
| `Service` | type | Holds the library instance and nothing else (the logger it once held is gone, rule 2). (src: backend/internal/domain/webauthn/service.go#Service) |
| `NewService` | func | `NewService(baseURL, siteName)` builds the library instance from the base URL and site name. It refuses a base URL with no host. (src: backend/internal/domain/webauthn/service.go#NewService) |
| `Account` | type | The user as the ceremony sees it: ID, email, display name, and its credentials. (src: backend/internal/domain/webauthn/service.go#Account) |
| `Staged` | type | The ceremony state with its expiry. `Encode` and `DecodeStaged` turn it to and from a string. (src: backend/internal/domain/webauthn/service.go#Staged) |
| `Service.BeginRegistration`, `Service.FinishRegistration` | methods | The two halves of registration. (src: backend/internal/domain/webauthn/service.go#Service.BeginRegistration) (src: backend/internal/domain/webauthn/service.go#Service.FinishRegistration) |
| `Service.BeginLogin`, `Service.FinishLogin` | methods | The two halves of sign-in. (src: backend/internal/domain/webauthn/service.go#Service.BeginLogin) (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) |
| `ErrCloneSuspected` | var | The assertion's counter did not advance. (src: backend/internal/domain/webauthn/service.go#ErrCloneSuspected) |
| `ErrChallengeExpired`, `ErrNoCredentials`, `ErrNoChallenge`, `ErrRegistrationRefused`, `ErrAssertionRefused` | vars | An expired ceremony; an account with no passkey; a response to a challenge this session never issued (`DecodeStaged` of an empty or unreadable value); and the two library refusals, whose detail is in the message text only. (src: backend/internal/domain/webauthn/service.go#ErrChallengeExpired) (src: backend/internal/domain/webauthn/service.go#ErrNoChallenge) (src: backend/internal/domain/webauthn/service.go#ErrAssertionRefused) |
| `libUser` | type | Adapts an `Account` to the library's user interface. (src: backend/internal/domain/webauthn/libuser.go#libUser) |

## Who calls it

- `cmd/server/passkeys.go` builds the service with `NewService` (`configurePasskeys`). (src: backend/cmd/server/passkeys.go#configurePasskeys)
- `internal/server` passkey login handlers call `BeginLogin` and `FinishLogin` (the handler bodies were not read for this note). (src: backend/internal/server/routes.go#Server.authRouter)
- `internal/database/webauthnstore` implements `Store`; see [[pkg-database-stores]].
- `internal/database/userstore` imports the package for the credential type.

## Rules

1. `NewService` refuses a base URL that does not parse or has no host, with an error that quotes it. Otherwise the relying-party ID is the URL's host name without the port, the one accepted origin is scheme, host and port, and an empty site name becomes "Go Help Desk" (src: backend/internal/domain/webauthn/service.go#NewService). A refusal does not stop the server: `cmd/server` runs with passkeys off, shows the reason to administrators, and the passkey routes answer 503 (src: backend/cmd/server/passkeys.go#configurePasskeys). (src: backend/internal/domain/webauthn/service.go#NewService) (test: backend/internal/domain/webauthn/service_test.go#TestNewService_BindsToTheInstancesOwnOrigin)
2. The package takes no logger and writes no log line; `NewService` has two parameters. The warning about a counter that did not advance, which the package once logged itself, is now logged by the passkey login handler when it sees `ErrCloneSuspected` (user id, passkey id and the stored count), in line with "domain code returns errors; it does not log". (src: backend/internal/domain/webauthn/service.go#NewService) (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyLoginFinish)
3. A staged ceremony expires `challengeTTL` after it is created, and the expiry does not slide when it is decoded or used. (src: backend/internal/domain/webauthn/service.go#Staged.expired) (test: backend/internal/domain/webauthn/service_test.go#TestStagedChallenge_ExpiresAndDoesNotSlide)
4. `FinishLogin` refuses an expired staged ceremony with `ErrChallengeExpired`. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)
5. `BeginLogin` and `FinishLogin` both refuse an account with no credentials with `ErrNoCredentials`. (src: backend/internal/domain/webauthn/service.go#Service.BeginLogin) (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) (test: backend/internal/domain/webauthn/service_test.go#TestBeginLogin_RefusesAnAccountWithNoCredentials), which pins `BeginLogin`; the `FinishLogin` check has no test of its own.
6. A library refusal of the assertion is returned as `ErrAssertionRefused`. The library's own error is put in the message text only (`%s`), so a caller can match `ErrAssertionRefused` and cannot unwrap the library's error; the detail is for the log. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)
7. When the matching stored credential's counter did not advance (the library's `CloneWarning`), `FinishLogin` returns `ErrCloneSuspected` together with the credential and logs nothing. The library flags an asserted count at or below the stored one, except when both are zero (most authenticators report zero forever). The comment says the check uses the library's verdict, not a comparison of the two counters. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin) (test: backend/internal/domain/webauthn/clone_test.go#TestFinishLogin_RefusesACounterThatDidNotAdvance)
8. On `ErrCloneSuspected` the function returns the credential as well as the error. The caller has to check the error before it uses the credential. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)
9. The library user's ID is the account ID and nothing else. (test: backend/internal/domain/webauthn/service_test.go#TestUserHandle_IsTheAccountIDAndNothingElse)
10. The display name falls back to the email address when the account has no display name. (test: backend/internal/domain/webauthn/service_test.go#TestDisplayName_FallsBackToTheAddress)
11. `FinishRegistration` refuses an expired staged ceremony with `ErrChallengeExpired`, and a library refusal of the attestation is `ErrRegistrationRefused` (library text in the message only). It persists nothing: the caller stores the returned credential, through `Store.CreateFromSession`. `DecodeStaged` of an empty or unreadable string is `ErrNoChallenge`. (src: backend/internal/domain/webauthn/service.go#Service.FinishRegistration) (src: backend/internal/domain/webauthn/service.go#DecodeStaged) (test: backend/internal/domain/webauthn/service_test.go#TestStagedChallenge_ExpiresAndDoesNotSlide)

## Edge cases

1. A counter that did not advance: `ErrCloneSuspected` with the credential, and no log line from this package. (test: backend/internal/domain/webauthn/clone_test.go#TestFinishLogin_RefusesACounterThatDidNotAdvance)
2. An account with no passkey asking to sign in: `ErrNoCredentials`. (test: backend/internal/domain/webauthn/service_test.go#TestBeginLogin_RefusesAnAccountWithNoCredentials)
3. An assertion whose credential ID is not among the account's credentials: the loop in `FinishLogin` does nothing and returns the credential with no error. No test pins this. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)

> [!question] No test pins this. The loop `for _, known := range a.Credentials` leaves `used.ID` unset when no stored credential matches. Whether the library rejects an unknown credential before this point was not traced.

## Flows

```mermaid
sequenceDiagram
    participant H as passkey handler
    participant S as webauthn.Service
    participant L as go-webauthn library
    H->>S: BeginLogin(account)
    S->>L: BeginLogin(libUser)
    S-->>H: request options, Staged (encoded)
    H->>S: FinishLogin(account, staged, request)
    alt staged expired
        S-->>H: ErrChallengeExpired
    else
        S->>L: FinishLogin(libUser, session, request)
        alt library refuses
            S-->>H: ErrAssertionRefused
        else CloneWarning on the matching credential
            S-->>H: credential + ErrCloneSuspected
        else
            S-->>H: credential
        end
    end
```

Sign-in ceremony. The handler stores the encoded `Staged` between the two calls (the handler code is not read in this note). Drawn from `FinishLogin` and `BeginLogin`. (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)

## Interfaces

### REST

The passkey login routes are in `routes.go`, under the local login group: `POST /local/passkey/start` and `POST /local/passkey/finish`, both behind `DenyMachineCredentials` and `requirePasskeys`. The admin list `GET /{id}/passkeys` is behind `DenyMachineCredentials`. (src: backend/internal/server/routes.go#Server.authRouter) (src: backend/internal/server/routes.go#Server.adminRouter) The handler bodies and OpenAPI operation IDs were not read for this note; see [[passkeys]].

### MCP tools

Not applicable.

### UI

Not applicable here; the sign-in and enrolment screens are in [[passkeys]].

## Configuration

- `BASE_URL` (through the `baseURL` argument of `NewService`): the origin the passkeys are bound to. See [[pkg-config]]. (src: backend/internal/domain/webauthn/service.go#NewService)
- The site name is passed in and used as the relying-party name. (src: backend/internal/domain/webauthn/service.go#NewService)

## Events and audit

The package writes no audit entries and no log lines. The refused sign-in is logged, and audited, by the handler that receives `ErrCloneSuspected` (Rule 2).

## Security notes

- A sign-in whose counter did not advance is refused by the library's verdict. This is the clone check (Rule 7).
- The ceremony state is a value the caller stores and passes back; the package does not keep it in memory. It is plain JSON, so its integrity depends on where the caller keeps it: the server-side session. (src: backend/internal/domain/webauthn/service.go#Staged.Encode)
- Passkey origin binding is the base URL (Rule 1).

## Tests that pin it

- `backend/internal/domain/webauthn/clone_test.go#TestFinishLogin_RefusesACounterThatDidNotAdvance`: a clone refusal.
- `backend/internal/domain/webauthn/service_test.go#TestNewService_BindsToTheInstancesOwnOrigin`: the origin.
- `backend/internal/domain/webauthn/service_test.go#TestStagedChallenge_ExpiresAndDoesNotSlide`: expiry.
- `backend/internal/domain/webauthn/service_test.go#TestBeginLogin_RefusesAnAccountWithNoCredentials`: no credentials.
- `backend/internal/domain/webauthn/service_test.go#TestUserHandle_IsTheAccountIDAndNothingElse` and `#TestDisplayName_FallsBackToTheAddress`: the user handle and the display-name fallback (bodies read). `#TestCredentialRoundTrip_KeepsTransportsAndBackupFlags` and `#TestNewService_WhichHostsTheLibraryAccepts` were not read.
- `backend/internal/domain/webauthn/clone_test.go`: the clone tests (not read).

## Rebuild checklist

- [ ] C1 the credential table is in [[data-identity-and-sessions]] (not re-listed)
- [ ] C2 routes: see [[passkeys]]
- [ ] C3 n/a: no MCP tools
- [ ] C4 `BASE_URL` linked to [[pkg-config]]
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no audit entries and no log lines; the handler's warning is stated (rule 2)
- [ ] C7 n/a: no pages here
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0010-fresh-proof-for-credentials]]
- [ ] C10 open questions flagged
- [ ] C11 the ceremony rules, the expiry, and the clone refusal are stated here
- [ ] A rebuild uses a WebAuthn library, binds to the base URL, refuses a counter that did not advance, and never uses the credential returned with a clone error.

## Open questions

> [!question] Edge 3: an assertion that names an unknown credential returns a credential with an unset ID and no error. Is that reachable? (src: backend/internal/domain/webauthn/service.go#Service.FinishLogin)
