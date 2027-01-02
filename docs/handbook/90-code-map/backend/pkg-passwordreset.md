---
title: Package passwordreset
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/passwordreset/**
  - backend/internal/database/passwordresetstore/**
  - backend/queries/password_reset.sql
design_sections:
  - Forgot password (#451)
migrations: ["000049", "000079"]
openapi_tags: []
aliases: [passwordreset package, forgot password package]
---
# Package passwordreset

`backend/internal/domain/passwordreset`

## Responsibility

The package runs "forgot password": it queues a request for an address, decides at send time whether an account may be mailed a link, makes the one live link for the account and records the address it was mailed to, and spends the link when the person sets a new password. A completed reset reports the address it proves, so the caller can convert copy-recipient rows for that address (#737, migration 000079). It never signs anybody in. The service makes no HTTP decision and never reads a request; the handler and the notification worker call it. Persistence is the `Store` here, and the store performs the password change, the session end and the link spend in one statement.

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and four domain packages: `audit`, `auth` (token generation and hashing), `notification` (the queued event), and `user` (address checks, password rules, account state).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. The `log/slog` logger is injected. See [[layering-and-dependencies]].

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `TokenTTL` | const | 30 minutes, the life of a link (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL) |
| `ErrNotAnAddress`, `ErrTokenInvalid` | var | A string that is not an address, and a link that does not work (src: backend/internal/domain/passwordreset/passwordreset.go#ErrTokenInvalid) |
| `ErrPasswordTooShort`, `ErrPasswordTooLong` | var | Aliases of the user package's password errors (src: backend/internal/domain/passwordreset/passwordreset.go#ErrPasswordTooShort) |
| `Store` | interface | `Issue(ctx, userID, tokenHash, sentTo, ttl)`, `Redeem(ctx, tokenHash, passwordHash)` returning a `Spent`, and `IsLive` (src: backend/internal/domain/passwordreset/passwordreset.go#Store) |
| `Spent` | type | What `Redeem` returns for a link it spent: the account id, the address the link was mailed to (empty for a link sent before that was recorded) and the account's address as it is when the link is spent (src: backend/internal/domain/passwordreset/passwordreset.go#Spent) |
| `Result` | type | What `Reset` returns: the account id and `ProvedAddress`, the address the reset proves for copy conversion. It is the address mailed when that is still the account's address (compared without regard to case), lower-cased, and empty otherwise (src: backend/internal/domain/passwordreset/passwordreset.go#Result) |
| `Users` | interface | `GetByEmail` and `HashPassword`, satisfied by the user service (src: backend/internal/domain/passwordreset/passwordreset.go#Users) |
| `Mailer` | interface | `SendPasswordResetEmail` (src: backend/internal/domain/passwordreset/passwordreset.go#Mailer) |
| `Service` | type | The store, users, mailer, the notification queue, the audit store, the SAML switch, the base URL and the logger (src: backend/internal/domain/passwordreset/service.go#Service) |
| `NewService` | func | Builds the service. A nil logger means `slog.Default()`. The SAML switch is passed as a function `func(ctx) (bool, error)`, read at the moment it is asked so a change takes effect without a restart; `cmd/server` passes `adminSvc.ReadSAMLEnabled`, which returns an error for a read that fails and not "off" (src: backend/internal/domain/passwordreset/service.go#NewService) (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) |
| `Service.Request` | method | Validates the address and queues one event. It does not look the account up (src: backend/internal/domain/passwordreset/service.go#Service.Request) |
| `Service.Send` | method | Decides whether to mail, makes and stores the token, and mails the link (src: backend/internal/domain/passwordreset/service.go#Service.Send) |
| `Service.Reset` | method | Checks the password, checks the link, hashes the password, redeems the link, writes the audit entry and returns a `Result` (src: backend/internal/domain/passwordreset/service.go#Service.Reset) |
| `provedAddress` | func | The address a spent link proves: the one it was mailed to, when the account still holds it (src: backend/internal/domain/passwordreset/service.go#provedAddress) |
| `Service.writeAudit` | method | Writes the entry. A failure is logged and not returned (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit) |

## Rules

1. `Request` looks nothing up and writes nothing but the event to the queue. A string that is not an address queues nothing and returns `ErrNotAnAddress`. (src: backend/internal/domain/passwordreset/service.go#Service.Request) (test: backend/internal/domain/passwordreset/service_test.go#TestRequest_QueuesOneEventAndLooksNothingUp) (test: backend/internal/domain/passwordreset/service_test.go#TestRequest_ANonAddressQueuesNothing)
2. The forgot-password handler answers 202 whether or not the address is an account, and it ignores `ErrNotAnAddress`. (src: backend/internal/server/handler_password_reset.go#Server.requestPasswordReset) (src: backend/internal/server/handler_password_reset.go#Server.handleForgotPassword)
3. `Send` mails nothing and returns nil, so the worker does not retry, when the address has no account, the account is not active, or local sign-in is not allowed for it. Local sign-in is allowed when `saml_enabled` is off or the account is an administrator (`user.IsLocalAuthAllowed`, which calls `MaySignInWithoutSAML`). The switch is read only for an active account, so a send that would never mail spends no retry on it. A read of the switch that fails is returned (wrapped, `deciding whether the account may have a reset link`) for the worker to retry, and is never taken as off, because that would mail a reset link, a credential, to an account that SAML says must not have a password route. The address lookup ignores case, since every address is stored in lower case (migration 000090). (src: backend/internal/domain/passwordreset/service.go#Service.Send) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_DecidesAtSendTime) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_AnUnreadableSAMLSwitchIsRetriedNotSent)
4. `Send` also mails nothing, and returns nil, for an account with an empty password hash, which signs in through an identity provider. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_DecidesAtSendTime)
5. `Send` charges the caller's budget with `allow` before it makes a token. If `allow` refuses, nothing is mailed. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_DecidesAtSendTime)
6. `Send` makes a token, stores only its hash with `Issue` together with the account's address (`sent_to`; an empty address stores NULL), and mails the raw token to the account's own address, not the address typed. The link is good for `TokenTTL`. (src: backend/internal/domain/passwordreset/service.go#Service.Send) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_MailsALinkWhoseTokenIsStoredHashed) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_RecordsTheAddressMailed) (src: backend/queries/password_reset.sql:11) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:59)
7. A send failure is returned to the caller, which is the notification worker. (test: backend/internal/domain/passwordreset/service_test.go#TestSend_AMailFailureIsReturnedForRetry)
8. `Send` refuses an event that is not a password reset event. (test: backend/internal/domain/passwordreset/service_test.go#TestSend_RefusesAnEventThatIsNotAReset)
9. `Reset` checks the password against the user rules first. A refused password leaves the link unspent. (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_RefusesAPasswordTheRulesRefuseWithoutSpendingTheLink)
10. `Reset` asks `IsLive` before it hashes the password. A link that is not live returns `ErrTokenInvalid` with no password hash. (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_UnknownTokenDoesNoBcrypt)
11. `IsLive` is a check only. `Redeem` decides, so a link that dies between the two calls is still refused. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_LiveTokenStillRedeemedAtomically)
12. `Redeem` runs in one statement: it deletes the link, sets the password hash, clears `must_change_password`, adds one to `session_epoch`, and deletes the account's sessions, MCP grants and pending MCP authorisations. (src: backend/queries/password_reset.sql:44) (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_RedeemSetsThePasswordAndEndsEverySession) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes) (test: backend/internal/database/userstore/session_epoch_test.go#TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead) (DB tests. `TestPasswordResetStore_RedeemSetsThePasswordAndEndsEverySession` pins the password, the sessions and `must_change_password`; `TestLifecycle_DeletesConnectionsAndPendingCodes` the grant, token and pending-request deletion; `TestEpoch_ASessionWrittenWhileTheChangeWaitsIsDead` that a session minted with the old epoch while the reset waited no longer loads.)
13. `Redeem` also deletes the account's MCP connections that the statement could not see, and writes a connection-revocation audit entry when any were revoked. The statement deletes the grants and pending approvals, as DESIGN.md (section "Forgot password (#451)") says. The store then runs `DeleteUserConnections` in the same transaction for a connection approved while the statement waited, and writes one `connections_revoked` entry (`connection_reason` `password_reset`, no actor) for the sum. (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/userstore/connection_lifecycle_test.go#TestLifecycle_DeletesConnectionsAndPendingCodes) (test: backend/internal/database/userstore/connection_lifecycle_race_test.go#TestLifecycle_SweepsAnApprovalThatWasInFlight) (test: backend/internal/server/connection_lifecycle_http_test.go#TestForgotPasswordReset_DeletesConnections) (DB tests)
14. The reset audit entry has action `password_reset_by_email`, entity type `user`, no actor, and `sessions_revoked: true`. (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_SetsThePasswordAndRecordsIt)
15. A failed audit write is logged, and the reset still succeeds. (src: backend/internal/domain/passwordreset/service.go#Service.writeAudit) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ALostAuditEntryDoesNotUndoTheReset)
16. The audit entry is written with a context that ignores cancellation, so a caller that hung up still gets it. The detached context starts before `Redeem`, so the redeem does not fail with a false 500 for a reset that already landed. (src: backend/internal/domain/passwordreset/service.go#Service.Reset) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_TheAuditEntryIsWrittenEvenIfTheCallerHungUp)
17. `Reset` returns the address the link was mailed to as `ProvedAddress` only when it equals the account's current address (case-insensitively), and returns it lower-cased. The store already refuses a link with no recorded address, or whose account changed address since, so those never reach this check. (src: backend/internal/domain/passwordreset/service.go#provedAddress) (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ConvertsOnlyWhenSentToIsCurrent)
18. The reset handler converts copy-recipient rows for the proved address after the reset commits, and only then answers 204. It gives the person no session. (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (spec: DESIGN.md, section "Forgot password (#451)")
19. `Store.Redeem` runs in a transaction that runs at most three times in all (`dbretry.Attempts`), again only after a deadlock or serialisation failure, and each attempt starts clean. (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/passwordresetstore/redeem_retry_test.go#TestRedeem_SurvivesADeadlock) (DB test)

## Edge cases

1. A link for an account that is disabled, deleted, a service account, or has no password is spent by `Redeem` and refused with `ErrTokenInvalid`. The statement deletes the link before it tests the account. (src: backend/queries/password_reset.sql:44) (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordReset_ALinkForAnAccountThatCannotTakeItIsSpent) (DB test)

2. A link that is unknown, expired, already used or replaced is refused by the store with `ErrTokenInvalid`. (src: backend/internal/database/passwordresetstore/passwordresetstore.go#Store.Redeem) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_AnUnknownLinkChangesNothing) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_AnExpiredLinkDoesNotWork) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_ALinkWorksOnce) (test: backend/internal/database/passwordresetstore_test.go#TestPasswordResetStore_ANewLinkReplacesTheOldOne) (DB tests)
3. A reset that the store refuses with `ErrTokenInvalid` writes no audit entry and returns the error unchanged. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_ALinkThatDoesNotWorkChangesNothing)
4. A fault from `Redeem` is returned as a fault, not as `ErrTokenInvalid`. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_AFaultIsNotAVerdictOnTheLink)

## Who calls it

- `backend/internal/server/handler_password_reset.go`: `Server.requestPasswordReset` calls `Request`, and the reset handler calls `Reset` and passes the result's user id and proved address to `convertCopies`.
- `backend/internal/server/handler_password_reset.go#Server.SendPasswordReset` is the send-time hook. It builds the budget closure and calls `Send`.
- `backend/internal/server/notify/outbox.go` has a case for `password.reset_requested`.
- `backend/internal/database/passwordresetstore/passwordresetstore.go` implements `Store`.
- `backend/cmd/server/main.go` builds the service and passes it to the server.

## Tests

- `backend/internal/domain/passwordreset/service_test.go`: seventeen tests covering request, send, the recorded address, reset, the proved address, the audit fallback, the no-hash path and the atomic redeem. None needs Postgres.
- `backend/internal/database/passwordresetstore/redeem_retry_test.go`: `TestRedeem_SurvivesADeadlock` (Postgres).
- `backend/internal/database/passwordresetstore_test.go`: the store tests for redeem, single use, replacement, expiry, disabled accounts and `IsLive` (Postgres).

## Chapters it serves

- [[local-auth-and-passwords]] for the password rules and the forgot-password flow.
- [[notifications-and-email]] for the queued request and the mail.
- [[sessions-and-jwt]] for the session epoch that `Redeem` advances.
- [[mcp-connections]] for the grants that `Redeem` deletes.
- [[data-identity-and-sessions]] (the `password_reset_tokens` table) and [[data-mcp-connections]].
- [[saml]] for the rule that stops password reset for non-administrators when SAML restricts passwords.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] Edge 1 spends a link for a disabled account, and the store test pins that it does. DESIGN.md (section "Forgot password (#451)") says a link for a disabled or deleted account is refused with `422 token_invalid`. It says a link that reaches an account with no password is also spent; it does not say that for a disabled account. Confirm that spending a disabled account's link is intended.
