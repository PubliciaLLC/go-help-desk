---
title: Rate limits
type: chapter
area: features
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/ratelimit/**
  - backend/internal/database/ratelimitstore/**
  - backend/queries/rate_limit.sql
  - backend/internal/middleware/actorlimit.go
  - backend/internal/middleware/ratelimit.go
  - backend/internal/middleware/cleanup_gate.go
  - backend/internal/server/respond.go
  - backend/internal/server/connections.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/doors.go
  - backend/internal/server/cc_mail.go
  - backend/internal/server/oauth_register.go
  - backend/internal/domain/ticket/cc_service.go
  - backend/internal/config/config.go
design_sections:
  - Rate limits (#621)
  - Rate limits and client addresses (C-05)
  - Other protections
migrations: ["000063"]
openapi_tags: []
aliases: [rate limits, throttling, actor limit, tarpit, client address]
---
# Rate limits

Go Help Desk counts attempts against twenty-three named limiters. Every count lives in one Postgres table,
`rate_limit_counters`, so a restart does not clear it and every replica shares it. Each key has its own
fixed window. A limiter that cannot read or write its count refuses the request rather than allowing it,
with four places that only log the fault and go on: the tarpit read, the reset after a correct password, the guest-upload refund and the registration refund (rule 29). The limits protect password guessing, mail
sent to strangers, anonymous forms, guest uploads and replies, copy recipients, authenticated writes per
account and the OAuth endpoints of MCP connections. Operators tune three of them with environment
variables and four more through settings; the rest are fixed in code.

**Spec:** `DESIGN.md`, sections "Rate limits (#621)", "Rate limits and client addresses (C-05)" and
"Other protections". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md
wins on conflict.

## Scope

In: the limiter and its store, every limiter's name, key, budget and window, where each is charged, what
a refused or faulted request is answered, `Retry-After`, the tarpit, the per-account (actor) limit, the
client address and `TRUSTED_PROXIES`, the sweep, who is not limited.
Out: the MFA failed-attempt lock on the user row ([[mfa-totp]]); the attachment reputation lookup's
outbound budget ([[attachment-reputation]]); the MCP connection pending-request caps
([[mcp-connections]]); how the per-account limit sits in the middleware order ([[request-lifecycle]]);
what a copy recipient is and every other rule of adding one ([[copy-recipients]]); what the sign-in
audit entry means ([[audit]], [[local-auth-and-passwords]]).

See also [[pkg-attempt]] for the attempt package that holds the counted-attempt outcome type; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[copy-reach]] for what a copy recipient sees at each copy reach.

## Concepts

- **Limiter**: a `ratelimit.Limiter` with a name, a budget (`limit`) and a window length. The name is the first part of every store key, so two limiters never share a count. (src: backend/internal/ratelimit/ratelimit.go#Limiter)
- **Key**: what the caller is counted as (an account id, a ticket id, an address). The stored key is `<limiter name>:<key>`.
- **Window**: fixed, per key, opened by the key's first attempt. Not sliding.
- **Tarpit**: a delay before the password check for a key that has spent its budget.
- **Client address**: the address `authmw.ClientAddr` returns, decided once per request. [[glossary#Trusted proxies]]
- **Machine credential**: an API key, an OAuth client token or an MCP connection token. [[glossary#Machine credential]]

## Data

| Table | Role here | Data note |
|---|---|---|
| `rate_limit_counters` | One row per stored key: `key` (primary key), `window_start`, `window_end`, `count` (CHECK `count >= 0`), and an index on `window_end` for the sweep. Read and written by every limiter; swept every five minutes. | [[data-instance-and-misc#rate_limit_counters]] |

The table is logged, not `UNLOGGED`: an unlogged table is emptied by a crash. (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:19) The table and its index are created in (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:21) and (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:28).

### The limiters

Every limiter at the verified commit. "Auth budget" is `AUTH_RATE_LIMIT_PER_MINUTE` (default 10) a minute.
Store keys are written as stored: the limiter name, a colon, the key. A refused attempt is counted too, so
the stored count of a key reads one more than its budget on the first refusal (DESIGN gives 41 for
`on-behalf` and 21 for `guest-reply` and `requester-reply`).

| Limiter (name) | Stored key | Budget and window | Charged at | Over budget | Test |
|---|---|---|---|---|---|
| `auth` | `auth:login:<sha256 hex of the trimmed, lower-cased email>` | auth budget, 1 minute; failures only; reset by a correct password | `POST /api/v1/auth/local/login` | `429 rate_limited` | `TestLoginThrottle_IsKeyedOnTheAccount` |
| `auth` | `auth:change-password:<user id>` | auth budget, 1 minute; failures only; not reset on success | `PATCH /api/v1/me/password`, `POST /api/v1/me/reauth` | `429 rate_limited` | `TestChangePasswordThrottle_RefusesAfterTheBudgetIsSpent` |
| `auth` | `auth:signup:<addr>` | auth budget, 1 minute | `POST /api/v1/auth/signup` | `429 rate_limited` | `TestSignupThrottle_IsApplied` |
| `auth` | `auth:verify-email:<addr>` | auth budget, 1 minute (GET and POST share it) | `GET` and `POST /api/v1/auth/verify-email` | `429 rate_limited` | `TestVerifyEmail_Limited` |
| `auth` | `auth:guest-submit:<addr>` | auth budget, 1 minute (create and follow-up share it) | `POST /api/v1/guest/tickets`, `POST /api/v1/guest/follow-up` | `429 rate_limited` | `TestGuestFollowUp_SharesTheGuestSubmissionBudget` |
| `auth` | `auth:guest-fields:<addr>` | auth budget, 1 minute | `GET /api/v1/guest/fields` | `429 rate_limited` | `TestGuestFields_IsThrottled` |
| `auth` | `auth:guest-resend:<addr>` | auth budget, 1 minute | `POST /api/v1/guest/resend` | `429 rate_limited` | `TestRetryAfter_IsTheTimeLeftInTheWindow` |
| `auth` | `auth:forgot-password:<addr>` | auth budget, 1 minute | `POST /api/v1/auth/forgot-password`; also the sign-in refusal `password_reset_required` when it queues a reset | `429 rate_limited`; at sign-in, nothing is queued and the message says so | `TestForgotPassword_IsRateLimited`, `TestLogin_OldHashRefusalIsRateLimitedLikeForgotPassword` |
| `auth` | `auth:reset-password:<addr>` | auth budget, 1 minute | `POST /api/v1/auth/reset-password` | `429 rate_limited` | `TestResetPasswordThrottle_IsApplied` |
| `guest-resend` | `guest-resend:<ticket id>` | 1 per 5 minutes; once per outbox row | outbox worker, `Server.PrepareGuestLink` | no mail, link not rotated | `TestGuestResend_ARetryThatWasNeverChargedIsCounted` |
| `recipient-mail` | `recipient-mail:signup:<digest of the address>` | 10 (`recipientMailPerHour`), 1 hour | `POST /api/v1/auth/signup`, before the pending row is written | the same `202`; nothing written or sent | `TestSignup_MailPerAddressIsLimited` |
| `recipient-mail` | `recipient-mail:filing:<digest>`, `recipient-mail:resend:<digest>` | 10 each, 1 hour; once per outbox row | outbox worker: the first mail of a ticket filed on the public form; a guest's or a copy's link resend | no mail; the ticket stands | `TestGuestFiling_MailPerAddressIsLimited`, `TestGuestResend_MailPerAddressIsLimited` |
| `guest-resend` | `guest-resend:<ticket id>:<copy id>` | 1 per 5 minutes; once per outbox row (a copy's link resend) | outbox worker, `Server.prepareCCResend` | no mail | `TestGuestResend_ACopysBudgetIsOnePerRowPerFiveMinutes` |
| `guest-reply` | `guest-reply:<ticket id>` | 20 an hour; a reply refused for its body is not counted | `POST /api/v1/guest/replies`, the guest's own link | `429 rate_limited` with `Retry-After`; nothing stored | `TestGuestReply_OwnLinkIsBudgetedPerTicket`, `TestGuestReply_OwnLinkRefusedBodyIsNotCharged` |
| `requester-reply` | `requester-reply:<ticket id>` | 20 an hour (`requesterReplyPerHour`), REST and MCP together; staff and copies are not charged it (a copy has `cc-reply`); charged after the shape, the body rules and the identity check, so a reply refused for those is not counted; a replay of an `Idempotency-Key` reply spends nothing | a signed-in requester's reply on the reply door (`POST /api/v1/tickets/{id}/replies` and MCP `add_reply`) | `429 rate_limited` with `Retry-After`; nothing stored | `TestRequesterReply_IsBudgetedPerTicket`, `TestRequesterReply_RefusedIsNotCharged`, `TestRequesterReply_StaffAreNotCharged`, `TestMCPAddReply_RequesterSharesTheRESTBudget` |
| `cc-add` | `cc-add:<user id>`; for a guest's link `cc-add:guest:<digest of the guest address>` (`cc-add:guest:<ticket id>` when the ticket holds no guest address) and `cc-add:ip:<client digest>` | `ticket_cc_adds_per_hour` an hour (default 10, 1 to 50); one unit per address, spent by every add that reaches a holder lookup | `POST /api/v1/tickets/{id}/ccs`, `POST /api/v1/guest/ccs`, and ticket create with copies | `429 rate_limited` with `Retry-After` | `TestAddCCs_NeutralRefusalSpendsTheUnit`, `TestAddCCs_UnitsOfAddressesThatReachALookupStaySpent`, `TestGuestCopies_ClientBudgetIsNotMintedByAddresses` |
| `cc-add-staff` | `cc-add-staff:<user id>` | 60 an hour (`CCStaffAddsPerHour`), instead of the `cc-add` unit | staff and administrator adds | `429 rate_limited` with `Retry-After` | — |
| `cc-add-guest` | `cc-add-guest:all`, `cc-add-guest:client:<digest>` | `ticket_cc_guest_adds_per_day` a day (default 100, 4 to 1000) for `all`; `client:` has one client's quarter of it (25 by default, never less than one); spent only by an add that commits | `POST /api/v1/guest/ccs` (a guest's new copy) | `429 rate_limited` with `Retry-After` | `TestGuestCopies_GlobalGuestDayBudget`, `TestGuestCopies_ClientDayShareIsSmallerThanTheGlobalDay` |
| `cc-target` | `cc-target:<SHA-256 of the address>` | `ticket_cc_new_per_address_per_day` a day (default 3, 1 to 20); staff exempt; spent only by an add that commits | every new address a requester or a guest adds: `POST /api/v1/tickets/{id}/ccs`, `POST /api/v1/guest/ccs`, and ticket create with copies | neutral `422 cc_address_unavailable` (not a `429`) | `TestAddCCs_PerAddressDayIsTheNeutral422` |
| `cc-mail` | `cc-mail:<copy id>` | 10 an hour; once per queued row, charged at send | outbox worker, copy mail for a change a copy made | the mail is settled unsent | `TestCopyBudget_EachReceivingCopyIsMailedTenTimes` |
| `cc-mail-staff` | `cc-mail-staff:<copy id>` | 10 an hour; once per queued row, charged at send | outbox worker, copy mail for any other change | the mail is settled unsent | `TestCopyBudget_ACopysRepliesDoNotSpendTheStaffMailBudget` |
| `cc-reply` | `cc-reply:<copy id>` | 20 an hour, shared by the copy's link and its signed-in replies; charged after the body is checked | a reply on a copy's link, or a signed-in copy's reply on the reply door (REST `POST /api/v1/tickets/{id}/replies` and MCP `add_reply`) | `429 rate_limited` | `TestCopyBudget_EachReplyingCopyHasItsOwnReplyBudget`, `TestCopyBudget_ASignedInCopysReplyIsRefusedAfterTwentyAnHour`, `TestCopyBudget_TheSignedInAndLinkRepliesShareOneBudget` |
| `password-reset` | `password-reset:<account id>` | 1 per 5 minutes; once per outbox row | outbox worker, `Server.SendPasswordReset` | no mail | `TestSendPasswordReset_ARetryThatWasNeverChargedIsCounted` |
| `guest-upload` | `guest-upload:<ticket id>` | setting `guest_attachment_uploads_per_hour` (1 to 30, default 3), 1 hour | `POST /api/v1/guest/attachments` (the guest's own link or a copy's link) | `429 rate_limited` | `TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers` |
| `upload` | `upload:<user id>` | 20 (`uploadsPerHour`), 1 hour; every attempt by an account with the role user; staff are not charged | `POST /api/v1/tickets/{id}/attachments` | `429 rate_limited` with `Retry-After` | tested by `TestAttachmentUploads_ARequesterHasAnHourlyBudget` |
| `guest-refusal` | `guest-refusal:<ticket id>` | 20 (`guestRefusalsPerHour`), 1 hour | `POST /api/v1/guest/attachments` | `429 rate_limited` | `TestGuestUploadLimits_RefusedAttemptsHaveTheirOwnBudget` |
| `on-behalf` | `on-behalf:<user id of the caller>` | 40 (`onBehalfMailPerHour`), 1 hour | `POST /api/v1/tickets` and MCP `create_ticket` with `reporter_email`; `PUT /api/v1/tickets/{id}/requester` with `reporter_email`; `POST /api/v1/tickets/{id}/follow-up` and MCP `create_follow_up` by staff of a closed ticket that holds a guest address | REST `429 rate_limited`; MCP refusal sentence | `TestCreateTicket_OnBehalf_TypedAddressIsCappedPerHour`, `TestMCPCreateTicket_ReporterEmailIsCappedWithRESTsBudget`, `TestFollowUp_StaffFollowUpOfAGuestTicketSpendsTheOnBehalfBudget`, `TestChangeRequester_TypedAddressSpendsOnBehalfUnit` |
| `template-test` | `template-test:<administrator id>` | 5, 10 minutes | `POST /api/v1/admin/email-templates/{name}/test` | `429 rate_limited` | `TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes` |
| `smtp-test` | `smtp-test:<administrator id>` | 5, 10 minutes | `POST /api/v1/admin/email/smtp/test` | `429 rate_limited` | `TestSMTPTest_LimitedToFive` |
| `actor` | `actor:user:<user id>:session`, `actor:user:<user id>:machine` | `ACTOR_RATE_LIMIT_PER_MINUTE` (default 300), 1 minute each | every authenticated write on `/api` and every `/mcp` POST, by fully signed-in callers | `429 rate_limited` | `TestActorLimit_RefusesThe301stWriteInAMinute` |
| `oauth-register` | `oauth-register:<oauth addr>:<first 16 hex of sha256 of the trimmed, lower-cased client name>` | 20, 1 hour; given back only when no row was certainly created (a refusal, a validation error or identical metadata); an unknown insert outcome keeps the charge | `POST /oauth/register` | `429 temporarily_unavailable` (OAuth shape) | `TestRegister_Limits` |
| `oauth-register-addr` | `oauth-register-addr:<oauth addr>` | 200, 1 hour; given back on the same terms as `oauth-register` | `POST /oauth/register` | `429 temporarily_unavailable` | `TestRegister_Limits` |
| `oauth-authorize` | `oauth-authorize:<oauth addr>` | 60, 1 minute | `GET /oauth/authorize` | `302` to `/connect?error=rate_limited` | `TestAuthorize_Limited` |
| `oauth-token` | `oauth-token:<oauth addr>` | `OAUTH_RATE_LIMIT_PER_MINUTE` (default 600), 1 minute | `POST /oauth/token` | `429 temporarily_unavailable` | `TestToken_Limited` |
| `oauth-revoke` | `oauth-revoke:<oauth addr>` | 600, 1 minute | `POST /oauth/revoke` | `429 temporarily_unavailable` | `TestRevoke_Limited` |
| `connect-page` | `connect-page:<oauth addr>` | 60, 1 minute (request and deny share it) | `POST /api/v1/connect/request`, `POST /api/v1/connect/deny` | `429 rate_limited` | `TestConsent_RequestAndDenyAreLimitedPerAddress` |

`<addr>` is `ticket.ClientPrefix` of the client address `authmw.ClientAddr` returns: an IPv4 address
as it is, an IPv6 address as its `/64` prefix (`2001:db8:1:2::/64`), unmapped, and a string that does not
parse as an address kept as it is. `<oauth addr>` is `oauthLimitKey`: the same IPv4 address or `/64` prefix,
without a zone, and the empty string for an address that is not an IP. (src: backend/internal/server/server.go#New) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (src: backend/internal/server/connections.go#Server.oauthLimitKey) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/internal/server/oauth_register.go#nameDigest) (src: backend/internal/domain/ticket/actor.go#Actor.budgetKey)

The fixed figures are constants: (src: backend/internal/server/cc_mail.go#ccMailPerHour) (src: backend/internal/server/cc_mail.go#ccStaffMailPerHour) (src: backend/internal/server/cc_mail.go#ccReplyPerHour) (src: backend/internal/server/cc_mail.go#guestReplyPerHour) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (src: backend/internal/server/handler_guest.go#guestRefusalsPerHour) (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) (src: backend/internal/server/handler_admin_email_templates.go#templateTestsPerWindow) (src: backend/internal/server/handler_admin_email_templates.go#templateTestWindow) (src: backend/internal/server/connections.go#oauthRegisterPerHour) (src: backend/internal/server/connections.go#oauthRegisterAddrPerHour) (src: backend/internal/server/connections.go#oauthAuthorizePerMinute) (src: backend/internal/server/connections.go#oauthRevokePerMinute) (src: backend/internal/server/connections.go#connectPagePerMinute) (src: backend/internal/domain/ticket/cc_service.go#CCStaffAddsPerHour).

## Rules

1. Every limiter counts through one `ratelimit.Store`; production passes the Postgres store with `server.WithRateLimitStore`, and a `Server` built without one gets `unconfiguredRateStore`, which errors on every call, so every limiter that is on refuses. The four copy budgets count in the same table through a store on the ticket lookup pool ([[transactions-and-atomic]], rule 26). (src: backend/internal/server/server.go#WithRateLimitStore) (src: backend/internal/server/server.go#unconfiguredRateStore) (test: backend/internal/server/ratelimit_unconfigured_test.go#TestServerWithoutARateLimitStoreRefuses) (spec: DESIGN.md, section "Rate limits (#621)")
2. One attempt is one statement, `TakeRateLimit`: `INSERT ... ON CONFLICT (key) DO UPDATE ... RETURNING count, window_start, window_end`. When there is no row, or the row's `window_end <= now`, it opens a window at `now` lasting the limiter's window with count 1; otherwise it adds 1 and keeps the window. The row lock serialises concurrent attempts, so with four stores and a hundred goroutines (four replicas of twenty-five against a budget of five) exactly the budget gets through. (src: backend/queries/rate_limit.sql:14) (test: backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit) (spec: DESIGN.md, section "Rate limits (#621)")
3. An attempt is allowed while its count is at most the budget (`N <= limit`); the attempt past the budget is refused and still counted, so a client that ignores the `429` keeps reading as over without stretching the window. `Taken.Count` is that count (`Taken` is an alias of `attempt.Taken`, which lives in the domain so the copy budgets can name it without importing this package), and `Taken.Reached` is true for the one attempt whose count equals the limit and false when the limiter is off. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/ratelimit/ratelimit.go#Taken) (src: backend/internal/domain/attempt/attempt.go#Taken) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_ReachedMarksTheAttemptThatTakesTheCountToTheLimit)
4. `now` comes from the Go side (`Limiter.clock`, replaceable with `SetClock` in tests), not from the database. (src: backend/internal/ratelimit/ratelimit.go#Limiter.SetClock) (src: backend/queries/rate_limit.sql:11) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_TakeWithLimitAndInjectedClock)
5. A budget of zero or less turns a limiter off: `TakeWithLimit` allows without touching the store, and `AllowOnce`, `Refund`, `Exceeded`, `Reset` and `Tarpit` do nothing. `Refund`, `Reset`, `Exceeded` and `AllowOnce` test the limit the limiter was built with, not one passed to `TakeWithLimit`, which is why the limiters whose figure is read from a setting are built with a nominal limit of 1. The copy budgets reach the domain as the `CCBudget` interface (two methods, `TakeWithLimit` and `Refund`), so the ticket package does not import the limiter; a budget left unset must be left out, never filled with a nil `*ratelimit.Limiter`, because that is a non-nil interface. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Exceeded) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Refund) (src: backend/internal/domain/ticket/cc_service.go#CCDeps) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_DoesNothingWhenItShouldNot)
6. `Taken.RetryAfter` is `window_end - now`, never negative. Every `Retry-After` header built from it is whole seconds, rounded up, at least 1: `tooManyAttempts`, `ActorLimit`, `oauthAllow`, the guest upload refusals and the copy refusal `ccAnswerErr` compute it the same way. Registration is the exception (rule 26). (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/handler_guest.go#retryAfterSeconds) (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_RetryAfterIsNeverNegative) (test: backend/internal/server/handler_retryafter_test.go#TestRetryAfter_IsTheTimeLeftInTheWindow)
7. Each key's window is its own: two keys first used 30 minutes apart end 30 minutes apart, and there is no table-wide reset. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_EachKeyHasItsOwnWindow) (spec: DESIGN.md, section "Rate limits (#621)")
8. `allowOrRefuse` answers an over-budget key `429` with code `rate_limited`, the message "too many attempts; please wait and try again" (the same words for every limiter it serves, so the answer does not say which budget was spent) and `Retry-After`; a store error goes to `handleError`, which answers `500 internal_error`. (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#tooManyAttempts) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
9. Sign-in order: build the key `login:<sha256 hex of the trimmed, lower-cased address>`; run the tarpit if the key is already over budget; read `saml_enabled` (a read fault is a `500` and counts nothing); check the password. A fault reading the account (any error other than not found, wrong password, disabled account and the SAML refusal) answers `500 internal_error`, is logged by its SQLSTATE alone and counts nothing. A wrong password, an address with no account (a NUL byte in the address included), a disabled account and the right password of an account that may not sign in locally while `saml_enabled` is on (anyone but an administrator) are one case: the failure is counted, and the answer is `429` if the count is over budget, else `401 invalid_credentials`. A right password clears the key (`ResetRateLimit` deletes the row; a fault clearing it is logged and the sign-in goes on) and moves on to the second-factor step. A correct password is therefore never refused by the counter (the tarpit still delays it). (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#signInFailureIsFault) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/domain/user/service.go#Service.VerifyPasswordForSignIn) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_SuccessClearsTheBudget) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordIsCounted) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_AnAccountReadFaultIs500AndIsNotCounted) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_ANULInTheAddressIsANoAndIsCounted) (spec: DESIGN.md, section "Other protections")
10. A right password whose stored hash must be reset (`password_reset_required`) is neither counted nor clears the key; if email works it spends one unit of `auth:forgot-password:<addr>` quietly (no `429`) and queues a reset only if allowed, and the `403` message says whether a link was sent. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_auth.go#passwordResetRequiredMessage) (src: backend/internal/server/respond.go#allowQuietly) (test: backend/internal/server/handler_password_expiry_test.go#TestLogin_OldHashRefusalIsRateLimitedLikeForgotPassword)
11. The change-password form and `POST /me/reauth` share `verifyOwnPassword`: tarpit if over budget, check the password, count any failure of the check (`400 invalid_current_password`, or `429` when over budget). A right password does not clear the key. (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (test: backend/internal/server/password_change_throttle_test.go#TestChangePasswordThrottle_TheRightPasswordStillWorks) (test: backend/internal/server/password_change_throttle_test.go#TestChangePasswordThrottle_UsersAreIndependent)
12. The tarpit asks `Exceeded` (a read that counts nothing, true when the live window's count is at least the budget) and, when over, makes the request wait its turn for the key: one holder at a time, each holding the turn for `AUTH_THROTTLE_DELAY`, and a request that cannot get the turn within one delay goes ahead without it, so no request waits more than about twice the delay and none is refused. A cancelled request leaves at once. The queue is in process memory and is deleted when its last waiter leaves. (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsACallerAndNeverQueuesOneForLong) (test: backend/internal/server/login_tarpit_test.go#TestLoginTarpit_TheRightPasswordStillGetsIn)
13. The anonymous routes in the limiter table check their own feature switch first (signup off is `403 signup_disabled`; guest submission off is `404 not_found`, and a fault reading the guest switch is a `500`) and then charge the address budget, before reading the body. `GET` and `POST /auth/verify-email` charge first. `POST /auth/reset-password` charges after its check that password reset is wired (otherwise `503 email_not_configured`). `POST /auth/forgot-password` charges after its email check (the same `503`). `POST /guest/resend` answers `404 not_found` when the guest position is Off, then charges. `POST /guest/follow-up` is admitted by `admitGuest` only for the guest's own link on a Closed ticket while guest submission is on (every other outcome is the generic `404`), and then charges. (src: backend/internal/server/handler_signup.go#Server.handleSignup) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/server/handler_signup.go#Server.handleLookupVerification) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_password_reset.go#Server.handleForgotPassword) (test: backend/internal/server/handler_follow_up_requester_test.go#TestGuestFollowUp_SharesTheGuestSubmissionBudget) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
14. The guest-link resend (a requester's or a copy's), the forgot-password mail and the two copy mail budgets (`cc-mail`, `cc-mail-staff`) are charged in the outbox worker, once per queued row, by `Limiter.AllowOnce`: if a marker key `<name>:once:<row id>:<key>` (24-hour window) has a count, the row is allowed without a charge; otherwise the attempt is taken and, only if allowed, the marker is written. A marker that cannot be read or written is an error, so the worker retries and the row may be charged twice but never passes uncounted. Outside the worker (no row id) the call is a plain `Allow`. The resend is matched to a ticket before it is charged, so a miss costs nothing. (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (src: backend/internal/server/handler_password_reset.go#allowOncePerRow) (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/server/handler_password_reset.go#Server.SendPasswordReset) (src: backend/internal/server/cc_mail.go#Server.PrepareCCMail) (test: backend/internal/ratelimit/ratelimit_test.go#TestAllowOnce) (test: backend/internal/server/handler_guest_cc_budget_test.go#TestCopyBudget_ARetryOfACharged_RowIsNotChargedAgain) (spec: DESIGN.md, section "Rate limits (#621)")
15. A guest upload checks, in order: uploads enabled and a valid link (else `404`; a copy's link is admitted only at a tier that may attach), the ticket's lifecycle, the per-ticket file cap (`409 guest_attachment_limit`, spending nothing), the refusal budget (`guest-refusal`, charged up front, `429` "Too many of this ticket's uploads were refused. Please try again later."), then the hourly budget (`guest-upload`, read from the setting at each call, `429` "You can attach at most N files an hour to this ticket. Please try again later."). An hourly `429` or a fault there refunds the refusal unit. After the upload, an accepted file (status below 400) refunds the refusal unit, and a refusal decided before the scan (`too_large`, `bad_request`, `invalid_filename`, `unsupported_type`, status 400 to 499) refunds the hourly unit; a post-scan refusal, a malware verdict and a 5xx keep it. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_guest.go#refundable) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AMalwareVerdictIsNotRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusalBudget429DoesNotSpendAnHourlyUpload) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AnHourly429DoesNotSpendTheRefusalBudget)
16. `Refund` gives back one unit only to the window it was counted in (`window_start` must match) and never below zero. (src: backend/queries/rate_limit.sql:32) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
17. Filing on someone's behalf with a typed `reporter_email` takes one `on-behalf` unit of the caller's account after validation and before the address is looked up, and never gives it back; a picked `reporter_user_id` spends nothing, and neither does naming yourself. Changing a ticket's requester (`PUT /api/v1/tickets/{id}/requester`, #857) is charged the same way for a typed `reporter_email`, whether or not the change changes anything. REST answers an over-budget caller with the generic `429` words; MCP with the sentence "too many tickets filed with reporter_email; please wait and try again". A staff (or administrator) follow-up of a Closed ticket that holds a guest address takes one unit of the same budget before the follow-up is created (a follow-up the service would refuse spends nothing; a follow-up of an account's ticket spends nothing); MCP reads the sentence "too many tickets filed for a guest address; please wait and try again". (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/server/doors.go#Server.chargeGuestFollowUp) (src: backend/internal/server/doors.go#Server.CreateFollowUp) (src: backend/internal/server/doors.go#writeDoorError) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_PickedUsersDoNotSpendTheBudget) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_RefusalsBeforeTheUnitSpendNothing) (test: backend/internal/server/on_behalf_enumeration_test.go#TestOnBehalf_AccountAddressSpendsAUnit) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_StaffFollowUpOfAGuestTicketSpendsTheOnBehalfBudget) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_StaffFollowUpOfAnAccountTicketIsNotCharged) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestFollowUp_RefusedGuestFollowUpSpendsNothing) (test: backend/internal/server/handler_followup_onbehalf_test.go#TestMCPFollowUp_SharesTheOnBehalfBudget)
18. The template test send spends its unit after the template renders and before the send, and a failed send keeps it. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes)
19. The per-account limit (`ActorLimit`) counts a request only when there is an actor, the actor has passed its second factor (`MFAPassed`), owes no password change, and the method is not `GET`, `HEAD` or `OPTIONS`. A browser session counts against `actor:user:<id>:session`; every machine credential of the account (all API keys, OAuth client tokens of that user, MCP connections) against `actor:user:<id>:machine`. A refused request still counts. A restricted session (`CleanupOnly`) is refused every route outside the cleanup allow-list by `CleanupOnlyGate` (`403 mfa_cleanup_required`) before `ActorLimit` runs; on a route the gate lets through it counts like any other session write. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket) (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted) (test: backend/internal/server/request_policy_test.go#TestActorLimit_LeakedKeyCannotLockOutItsOwner) (test: backend/internal/server/mcp_connection_test.go#TestActorLimit_ConnectionSharesTheAccountBucket) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
20. In `buildRouter`, `ActorLimit` is a root middleware after the three authenticators and `CleanupOnlyGate` and before `Provenance`, so it runs before any per-route role, scope or MFA check. In `ProtectMCP` the authenticators are four (session, API key, OAuth client, then the connection token), `CleanupOnlyGate` sits outside the role and MFA checks, and `ActorLimit` runs after `RequireRole` and `RequireMFA`. The OAuth router (`/oauth/*`, `/.well-known/*`) has no `ActorLimit`. Over budget it answers `429 rate_limited` with "too many attempts; please wait and try again" and `Retry-After`; a store fault `500 internal_error`. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_StoreFailureIs500)
21. `ClientAddress` decides the client address once per request: with `TRUSTED_PROXIES` empty, the connecting address; when the connecting address is in the list, every `X-Forwarded-For` line joined in order and split on commas, read from the right, skipping listed entries; the first entry not in the list is the client; an entry that does not parse (after removing a port or IPv6 brackets) stops the walk and the connecting address is the client; all entries listed also gives the connecting address. Addresses are unmapped and lose their zone. No other header is read. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#clientFor) (src: backend/internal/middleware/ratelimit.go#parseEntry) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress_OnlyXForwardedFor) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)") `AddrIsClient` says whether that address is the client's own or a proxy's; the sign-in exemption for trusted networks is withheld when it is not ([[local-auth-and-passwords]]).
22. `ClientAddress` is the outermost layer of the three entry points: `buildRouter` (`/api`), `ProtectMCP` (`/mcp`) and `OAuthHandler` (`/oauth`, `/.well-known`). A handler called without it reads the connecting address, port removed and unmapped. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/middleware/ratelimit.go#ClientAddr) (test: backend/internal/middleware/ratelimit_test.go#TestClientAddr_IgnoresForwardingHeaders)
23. `TRUSTED_PROXIES` is a comma-separated list of addresses and CIDR ranges, parsed at start: a bare address is a single-address range, a range has its host bits cleared, empty entries are skipped, an IPv4-mapped address or range becomes the IPv4 one (a mapped range wider than the mapped block is refused), and any entry that is not an address or range stops the server with an error of the form `"<entry>" is not an IP address or CIDR range`. (src: backend/internal/config/config.go#PrefixList.Decode) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies) The parser is exported as `ParsePrefix` and reads the `trusted_networks` setting too.
24. The OAuth and consent-page limiters key IPv4 callers by address and IPv6 callers by `/64`, and so do the per-address form budgets (`auth:*`) and the guest side of the copy budgets (`cc-add:ip:` and `cc-add-guest:client:`): every one of them counts a whole `/64` as one client. (src: backend/internal/server/connections.go#Server.oauthLimitKey) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (test: backend/internal/server/oauth_register_test.go#TestRateLimit_IPv6Per64) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (test: backend/internal/domain/ticket/cc_guest_budget_test.go#TestGuestCopies_IPv6ClientIsCountedPerSixtyFourBits) (spec: DESIGN.md, section "Tokens (`POST /oauth/token`)")
25. `oauthAllow` (token, revoke) answers an over-budget address `429` in the RFC 6749 shape `{"error":"temporarily_unavailable","error_description":"too many requests; try again later"}` with `Retry-After`, and a store fault `500 server_error` (logged; the client hears nothing of the cause). The token endpoint charges after the connections switch (`connectionsState`: off is a plain `404`, a fault reading it `500 server_error`) and before the form is read, so a `429` spends no token. The revoke endpoint asks only that a connection service exists, so it is limited and works while connections are off. (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (src: backend/internal/server/oauth_revoke.go#Server.handleConnectionRevoke) (test: backend/internal/server/oauth_token_test.go#TestToken_Limited) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_Limited)
26. Registration reads the switch (off or an unparseable allow-list is a plain `404`; a fault `500 server_error`), then the media type and body, then charges both buckets before the service runs; any refusal, validation error or repeat that creates no row gives both units back, and an over-budget refusal gives back every unit taken so far, the one it just took included. Its `Retry-After` is a fixed 3,600 seconds (`registerRetryAfter`), not the time left in the window. A fault taking a unit gives back the units taken before it and answers `500 server_error`. (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) (src: backend/internal/server/oauth_register.go#registerRetryAfter) (src: backend/internal/server/oauth_register.go#registrationWroteNothing) (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits) (test: backend/internal/server/oauth_review_test.go#TestRegister_ParallelRequestsCannotBeatTheLimits) (spec: DESIGN.md, section "Registration (`POST /oauth/register`)")
27. `GET /oauth/authorize` charges after the connections switch (off redirects to the unavailable page; a fault is `500 server_error`) and the redirect allow-list, and before the query is parsed; over budget it redirects (`302`) to `/connect?error=rate_limited` and stores nothing; a counter fault answers `500 server_error` as JSON, with no redirect. (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/server/oauth_authorize.go#connectPage) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_LimiterFaultRefuses)
28. The consent page's request and deny routes share one `connect-page` budget, charged after the connections switch, the allow-list read and the refusal of a machine credential (`403 session_required`), and before the handle is read or any request row is looked up; over it `429 rate_limited` with `Retry-After`, a fault `500 internal_error`. The approve route does not charge it. (src: backend/internal/server/handler_connect.go#Server.connectLimit) (src: backend/internal/server/handler_connect.go#Server.connectOpen) (test: backend/internal/server/handler_connect_limit_test.go#TestConsent_RequestAndDenyAreLimitedPerAddress) (test: backend/internal/server/handler_connect_limit_test.go#TestConsent_LimiterFaultRefuses)
29. A store fault refuses everywhere except four places that log it and go on: the tarpit's `Exceeded` read (no delay), the reset after a correct password (sign-in goes on), a refund that fails in the guest upload and a refund that fails in registration. `allowQuietly` has no response to write: it logs the fault and refuses, so no reset mail is queued. A refund that fails inside a copy add is returned as an error and fails the add. The sweep started by `run` in `cmd/server` logs a fault and tries again five minutes later. (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/server/respond.go#Server.resetLoginLimit) (src: backend/internal/server/handler_guest.go#Server.refundGuestUnit) (src: backend/internal/server/oauth_register.go#refund) (src: backend/internal/server/respond.go#allowQuietly) (src: backend/internal/domain/ticket/cc_service.go#refundCCUnit) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_StoreErrorIsAnErrorAndNotAnAllow) (spec: DESIGN.md, section "Rate limits (#621)")
30. Every five minutes a goroutine started by `run` in `cmd/server` deletes expired rows (`window_end <= now`) in batches of 5,000, each batch its own statement, repeating while a batch is full; the delete re-tests expiry on the locked row, so a key reopened during the sweep keeps its live window. A key used again after its window is replaced in place, not added. (src: backend/cmd/server/main.go#run) (src: backend/internal/database/ratelimitstore/store.go#Store.DeleteExpired) (src: backend/queries/rate_limit.sql:61) (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDeletesExpiredRowsAndOnlyThose) (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDoesNotDeleteAWindowReopenedDuringIt) (test: backend/internal/database/ratelimitstore/store_test.go#TestAnExpiredWindowIsReplacedNotAdded) (test: backend/internal/database/ratelimitstore/store_test.go#TestDeleteExpiredRateLimits_NeverDeletesMoreThanItsBatch)
31. Two limiters on one store with the same name share counts (a second replica sees the first one's spending); different names never do. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_CountsAreSharedThroughTheStore) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_NamesKeepLimitersApart)
32. A failed sign-in that takes the key's count to the budget (`Taken.Reached`) on an address that belongs to an account writes one `login_throttled` audit entry on that account (entity `user`, no actor, `after` holding `count` and `window_seconds`), in a background goroutine so the attempt answers as fast as one for an address with no account; an address with no account is never audited, and every failed sign-in is logged at info with `reason` `invalid_credentials` or `locked`, the client address and the account id when known, and never the limiter key or the typed address. This is the only place a limiter writes an audit entry. (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/handler_auth.go#Server.writeAuditInBackground) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_NonexistentAddressIsNeverAudited) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_LogCarriesNoValueDerivedFromTheTypedAddress)
33. Adding a copy spends, for each address that reaches the holder lookup, one unit of the adder's hourly budget (`cc-add`, or `cc-add-staff` for staff and administrators), and keeps it whatever the add does next; a guest's add spends a second unit under `cc-add:ip:` for the client. A budget that is spent refunds the units this add took and answers `429 rate_limited` with "copies are being added too fast; try again later" and `Retry-After`. A malformed address spends nothing. (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (src: backend/internal/domain/ticket/cc_service.go#takeCCUnits) (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_UnitsOfAddressesThatReachALookupStaySpent) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_MalformedAddressSpendsNothing) (test: backend/internal/domain/ticket/cc_guest_budget_test.go#TestGuestCopies_AddressBudgetIsNotMintedByTickets)
34. The staff hourly budget is a constant 60, not a setting: `cc-add-staff:<user id>` is charged in place of `cc-add:<user id>` for a staff or administrator add. (src: backend/internal/domain/ticket/cc_service.go#CCStaffAddsPerHour) (src: backend/internal/domain/ticket/cc_service.go#Service.planCopy) (Added after verified_at: `TestAddCCs_StaffBudgetIsSixtyAnHourEach` (`backend/internal/domain/ticket/cc_staff_budget_test.go`).)
35. The address's day (`cc-target`) is spent only after the whole add has passed its checks, only for a requester-side new copy (staff are exempt), and is given back when the add does not commit; a refused day is the neutral `422 cc_address_unavailable`, not a `429`, and the refused unit is not spent. A guest's new copy also spends `cc-add-guest:all` and its client's share, with the same give-back. (src: backend/internal/domain/ticket/cc_service.go#guestDayUnits) (src: backend/internal/domain/ticket/cc_service.go#guestClientShare) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_PerAddressDayIsTheNeutral422) (test: backend/internal/domain/ticket/cc_service_test.go#TestAddCCs_RolledBackAddRefundsTheDay) (test: backend/internal/domain/ticket/cc_guest_budget_test.go#TestGuestCopies_ANonCommittedAddGivesTheGuestDayBack)

36. A signed-in requester's reply spends one unit of `requester-reply:<ticket id>` in the reply door (`Server.AddReply`), so REST and MCP share it. The door charges it only when the caller is neither staff nor a copy, after `ShapeReply`, the body rules (`CheckReplyText`) and the identity check, and before anything is stored: a reply refused for its shape, body or identity spends nothing, and a refused reply is not stored. Over budget it answers `429 rate_limited` with the generic words and `Retry-After` (MCP reads the same words as a refusal sentence). A replay of a reply that carries an already-used `Idempotency-Key` returns before the charge and spends nothing. (src: backend/internal/server/doors.go#Server.AddReply) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (spec: DESIGN.md, section "Rate limits (#621)") (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_RefusedIsNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_StaffAreNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_ACopyIsChargedItsRowOnly) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestMCPAddReply_RequesterSharesTheRESTBudget) (test: backend/internal/server/requester_reply_refusal_test.go#TestRequesterReply_TheRefusalCarriesWordsForMCP)

    > [!question] No test pins that a replay spends no requester-reply unit; `TestIdempotencyKey_ReplaySpendsNoCopyReplyUnit` pins it for a copy's reply budget, and the code path (the key is looked up before the charge) is the same.

The bound on how many passwords are checked at once is not a limiter: nothing is counted, it is held in each process, and it answers `503 sign_in_busy`, not `429` ([[local-auth-and-passwords]]).

## Edge cases

1. A forged `X-Forwarded-For` on sign-in: ignored, the account's budget stays spent. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount)
2. A client that sends its own `X-Forwarded-For` line before the proxy's: every line is joined, the walk starts at the right, so the spoofed left entry is never reached. (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress)
3. An `X-Forwarded-For` from a peer not in `TRUSTED_PROXIES`: ignored for the OAuth buckets; from the listed proxy, the visitor it names is counted. (test: backend/internal/server/oauth_forwarded_test.go#TestOAuthLimits_HonourTrustedProxies)
4. A request whose client address does not parse as an IP: `oauthLimitKey` is the empty string, so every such request shares one key per OAuth and consent-page limiter. The pending-request cap built on the same key is pinned to one shared bucket; no test drives a limiter bucket with such an address. (src: backend/internal/server/connections.go#Server.oauthLimitKey) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_PendingCaps)
5. A request that arrives from a private or loopback address while `TRUSTED_PROXIES` is empty and `BASE_URL` names a real host: the OAuth key is still that address, and a process-wide flag raises the `trusted_proxies_unset` security warning. (src: backend/internal/server/connections.go#Server.noteUnlistedProxy) (test: backend/internal/server/security_warnings_connections_test.go#TestSecurityWarnings_TrustedProxiesUnset) A password sign-in raises the same flag when an unlisted private address sends a forwarding header.
6. A store that fails on reporter_email, guest submission or a wrong password: `500 internal_error` with no `Retry-After`, nothing filed. (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
7. A refund after the window rolled over: ignored, the new window keeps its spend. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
8. An outbox row retried with no marker (its first attempt never reached the budget): the retry is counted and, when the budget is spent, nothing is sent and no guest link is made. A retry of a row that was charged goes ahead without a second charge, even after its first send failed. (test: backend/internal/server/handler_ratelimit_retry_test.go#TestGuestResend_ARetryThatWasNeverChargedIsCounted) (test: backend/internal/server/handler_ratelimit_retry_test.go#TestSendPasswordReset_ARetryThatWasNeverChargedIsCounted) (test: backend/internal/server/handler_ratelimit_retry_test.go#TestGuestResend_ARetryOfAChargedRowIsNotChargedTwice) (test: backend/internal/server/handler_ratelimit_retry_test.go#TestSendPasswordReset_ARetryOfAChargedRowIsNotChargedTwice)
9. A leaked API key that spends the machine bucket (even on writes it is refused for by scope): its owner can still revoke it and sign out from a session. (test: backend/internal/server/request_policy_test.go#TestActorLimit_LeakedKeyCannotLockOutItsOwner)
10. Signing out is a session write: it spends the session bucket and leaves the machine bucket alone. When the session cannot be read, `SessionAuth` lets only the sign-out route through with no actor, so `ActorLimit` does not count it. (test: backend/internal/server/request_policy_test.go#TestActorLimit_LogoutIsNotCountedAgainstTheMachineBucket) (src: backend/internal/middleware/auth.go#SessionAuth)
11. Two MCP connections of one account: they share the account's machine bucket. (test: backend/internal/server/mcp_connection_test.go#TestActorLimit_ConnectionSharesTheAccountBucket)
12. A guest upload refused by the per-ticket cap: spends neither budget. (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusedByCapUploadDoesNotSpendTheRate)
13. 30 registrations refused for a bad redirect URI: nothing spent. (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits)
14. `AUTH_RATE_LIMIT_PER_MINUTE=-1`, `ACTOR_RATE_LIMIT_PER_MINUTE=-1` or `OAUTH_RATE_LIMIT_PER_MINUTE=-1`: the server refuses to start; `0` turns the limit off. `AUTH_THROTTLE_DELAY=0` likewise refuses to start, unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
15. The right password of an account that must use SAML (`saml_enabled` on, not an administrator) is answered byte for byte as a wrong one, with no `saml_required` or `password_reset_required` word and no session cookie, and it is counted and audited like a wrong one. (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordAnswersLikeAWrongOne) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_SAMLOnlyRightPasswordIsAuditedLikeAWrongOne)
16. An address spelled with angle brackets, a quoted local part or padding inside the brackets cannot sign in and spends no account's budget, so no `login_throttled` entry is written for the account it resembles. (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_VariantsThatCannotSignInAreNeverAudited)
17. A guest reply refused for its body (blank, over the byte limit, a NUL byte) is `400` and is not counted. (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkRefusedBodyIsNotCharged)
18. `AUTH_RATE_LIMIT_PER_MINUTE=0` turns off the sign-in count and its tarpit, the wrong-current-password count and every `auth:*` per-address budget together, because they share one limiter. (src: backend/internal/config/config.go#Config) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit)
    That a limiter whose limit is `0` is off is pinned in general. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_DoesNothingWhenItShouldNot) That this one setting turns all of the `auth:*` keys off together is not.
    > [!question] No test pins this.

## Flows

```mermaid
sequenceDiagram
    participant C as Client
    participant H as handleLocalLogin
    participant L as auth limiter
    participant U as user.Service
    participant DB as rate_limit_counters
    C->>H: POST /auth/local/login {email, password}
    H->>L: Exceeded(login:<sha256(email)>)
    L->>DB: GetRateLimitCount
    alt over budget
        H->>L: Tarpit (wait for the key's turn, at most about 2 x delay)
    end
    H->>U: VerifyPasswordForSignIn
    alt account read fault
        H-->>C: 500 internal_error (nothing counted)
    else wrong password, no such address, disabled, or SAML-only account
        H->>L: Take (TakeRateLimit)
        L->>DB: INSERT ... ON CONFLICT ... RETURNING
        H-->>C: 429 rate_limited + Retry-After, or 401 invalid_credentials
    else right password
        H->>L: Reset (ResetRateLimit)
        H-->>C: 200, session (or second-factor step)
    end
```

The sign-in order that keeps a correct password working while wrong guesses are counted and slowed. (The `password_reset_required` refusal, rule 10, is left out.)
(src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded)

```mermaid
flowchart TD
    A[connecting address, port removed, unmapped] --> B{TRUSTED_PROXIES empty?}
    B -- yes --> Z[client = connecting address]
    B -- no --> C{connecting address in list?}
    C -- no --> Z
    C -- yes --> D[join every X-Forwarded-For line, split on commas]
    D --> E[take the right-most entry not yet read]
    E --> F{entry parses?}
    F -- no --> Z
    F -- yes --> G{entry in list?}
    G -- no --> Y[client = entry]
    G -- yes --> H{entries left?}
    H -- yes --> E
    H -- no --> Z
```

How `ClientAddress` picks the address every address-keyed limit reads.
(src: backend/internal/middleware/ratelimit.go#clientFor)

**Changing the requester (#857).** A typed address (`reporter_email`) in a change spends one unit of the caller's on-behalf budget of 40 an hour, before the address is looked up, and the unit is not given back. It is spent whether or not the address has an account, and a repeated address spends again. A picked account spends nothing. The 41st typed address in the hour is `429 rate_limited` with `Retry-After`, and the message is the same as on create.

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Limit |
|---|---|---|---|
| POST | `/api/v1/auth/local/login` | (src: docs/api/openapi.yaml#localLogin) | `auth:login` |
| POST | `/api/v1/auth/signup` | (src: docs/api/openapi.yaml#signup) | `auth:signup` |
| GET | `/api/v1/auth/verify-email` | (src: docs/api/openapi.yaml#lookupVerification) | `auth:verify-email` |
| POST | `/api/v1/auth/verify-email` | (src: docs/api/openapi.yaml#verifyEmail) | `auth:verify-email` |
| POST | `/api/v1/auth/forgot-password` | (src: docs/api/openapi.yaml#forgotPassword) | `auth:forgot-password`, then `password-reset` in the worker |
| POST | `/api/v1/auth/reset-password` | (src: docs/api/openapi.yaml#resetPassword) | `auth:reset-password` |
| PATCH | `/api/v1/me/password` | (src: docs/api/openapi.yaml#changePassword) | `auth:change-password` |
| POST | `/api/v1/me/reauth` | (src: docs/api/openapi.yaml#reauthenticate) | `auth:change-password` |
| POST | `/api/v1/guest/tickets` | (src: docs/api/openapi.yaml#guestCreateTicket) | `auth:guest-submit` |
| POST | `/api/v1/guest/follow-up` | (src: docs/api/openapi.yaml#guestFollowUp) | `auth:guest-submit` |
| GET | `/api/v1/guest/fields` | (src: docs/api/openapi.yaml#guestListFields) | `auth:guest-fields` |
| POST | `/api/v1/guest/resend` | (src: docs/api/openapi.yaml#guestResend) | `auth:guest-resend`, then `guest-resend` in the worker |
| POST | `/api/v1/guest/replies` | (src: docs/api/openapi.yaml#guestAddReply) | `guest-reply` (own link), `cc-reply` (a copy's link) |
| POST | `/api/v1/guest/attachments` | (src: docs/api/openapi.yaml#guestUploadAttachment) | `guest-refusal`, `guest-upload` |
| POST | `/api/v1/guest/ccs` | (src: docs/api/openapi.yaml#guestAddCCs) | `cc-add`, `cc-target`, `cc-add-guest` |
| POST | `/api/v1/tickets` (with `reporter_email`, or with copies) | (src: docs/api/openapi.yaml#createTicket) | `on-behalf`; `cc-add`, `cc-add-staff`, `cc-target` |
| POST | `/api/v1/tickets/{id}/ccs` | (src: docs/api/openapi.yaml#addTicketCCs) | `cc-add` or `cc-add-staff`, `cc-target` |
| POST | `/api/v1/tickets/{id}/replies` | (src: docs/api/openapi.yaml#addReply) | `cc-reply` (a signed-in copy) |
| POST | `/api/v1/tickets/{id}/follow-up` | (src: docs/api/openapi.yaml#createFollowUp) | `on-behalf` (staff, guest-address ticket) |
| POST | `/api/v1/admin/email-templates/{name}/test` | (src: docs/api/openapi.yaml#testEmailTemplate) | `template-test` |
| POST | `/api/v1/admin/email/smtp/test` | (src: docs/api/openapi.yaml#testSMTP) | `smtp-test` |
| POST | `/api/v1/connect/request` | (src: docs/api/openapi.yaml#connectRequest) | `connect-page` |
| POST | `/api/v1/connect/deny` | (src: docs/api/openapi.yaml#connectDeny) | `connect-page` |
| POST | `/oauth/register` | (src: docs/api/openapi.yaml#oauthRegister) | `oauth-register`, `oauth-register-addr` |
| GET | `/oauth/authorize` | (src: docs/api/openapi.yaml#oauthAuthorize) | `oauth-authorize` |
| POST | `/oauth/token` | (src: docs/api/openapi.yaml#oauthConnectionToken) | `oauth-token` |
| POST | `/oauth/revoke` | (src: docs/api/openapi.yaml#oauthRevoke) | `oauth-revoke` |
| any write | every `/api` route, by a fully signed-in caller | n/a | `actor` |

Who may call each route is its own chapter's ([[route-map]]). The `/tickets/{id}/ccs` route refuses machine credentials, so its limits are spent by sessions only. (src: backend/internal/server/routes.go#Server.ticketRouter)

### MCP tools

Every `POST` to `/mcp` (and to the SSE message endpoint) by a fully signed-in caller counts against the
caller's `actor` bucket. `create_ticket` with `reporter_email` also spends `on-behalf`; `create_follow_up`
by staff of a closed guest-address ticket spends `on-behalf`; `add_reply` by a signed-in copy spends
`cc-reply`. ([[mcp-server]])

### UI

No page of its own. The web client shows the `429` message of the route that refused.

## Configuration

| Variable | Default | Effect here |
|---|---|---|
| `AUTH_RATE_LIMIT_PER_MINUTE` ([[env-vars]]) | `10` | Budget of every `auth:*` key; `0` turns all nine off (and the sign-in tarpit with them); negative stops the server. |
| `AUTH_THROTTLE_DELAY` ([[env-vars]]) | `1s` | The tarpit's delay; must be above zero unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1` (test only). |
| `ACTOR_RATE_LIMIT_PER_MINUTE` ([[env-vars]]) | `300` | Each actor bucket's budget; `0` off; negative stops the server. |
| `OAUTH_RATE_LIMIT_PER_MINUTE` ([[env-vars]]) | `600` | `oauth-token` budget; `0` off; negative stops the server. |
| `TRUSTED_PROXIES` ([[env-vars]]) | empty | Which connecting addresses' `X-Forwarded-For` is read. |

Settings that feed a budget, each read at the moment of use so a change applies at once (an invalid or
unreadable stored value reads as the default): `guest_attachment_uploads_per_hour` (integer 1 to 30,
default 3, [[settings-keys#guest_attachment_uploads_per_hour]]), `ticket_cc_adds_per_hour` (1 to 50,
default 10, [[settings-keys#ticket_cc_adds_per_hour]]), `ticket_cc_new_per_address_per_day` (1 to 20,
default 3, [[settings-keys#ticket_cc_new_per_address_per_day]]) and `ticket_cc_guest_adds_per_day` (4 to 1000,
default 100, [[settings-keys#ticket_cc_guest_adds_per_day]]).
(src: backend/internal/config/config.go#Config) (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentUploadsPerHour) (src: backend/internal/domain/admin/service.go#Service.TicketCCAddsPerHour) (src: backend/internal/domain/admin/service.go#Service.TicketCCNewPerAddressPerDay) (src: backend/internal/domain/admin/service.go#Service.TicketCCGuestAddsPerDay)

## Events and audit

One limiter writes an audit entry: a failed sign-in that takes the key to its budget writes
`login_throttled` on the account (rule 32). No limiter raises an event. No limiter logs an over-budget
answer except the failed-sign-in log line, which records `locked` when the budget refused the attempt.
Every counter fault is logged: `handleError` logs the 500 of `allowOrRefuse`, `connectLimit` and the
guest upload, and `ActorLimit`, `oauthAllow`, authorize, registration, `allowQuietly`, the tarpit read, the
reset and the refunds log their own.

## Security notes

- **Not limited by `rate_limit_counters`:** the MFA code (failed-attempt count and a lock on the user row that lasts 15, 30, then 60 minutes, [[mfa-totp]]); `GET /api/v1/auth/oidc/login` (it has no per-address limit, because it is every OIDC user's sign-in; it adds a state to the browser's existing pre-login session instead of making another row, so a browser costs one row); `POST /api/v1/setup` (no limit; `SETUP_TOKEN` is optional and must be 16 characters or more when set); `POST /api/v1/auth/oauth/token` (client credentials: no failure limit by design); and every request with no fully signed-in actor, which the actor limit skips (guest links, anonymous callers, half-signed-in sessions, sessions owing a password change). Routes that reach no counter at all: `GET /api/v1/guest/ticket` (link token only), `GET /api/v1/guest/ccs` and `DELETE /api/v1/guest/ccs/{ccId}`, `POST /api/v1/auth/local/mfa/verify` (user-row lock only), the two passkey sign-in routes, the SAML routes, `GET /api/v1/auth/oidc/callback`, `GET /api/v1/auth/providers`, `GET /api/v1/auth/signup/status`, `GET /api/v1/setup/status`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/icons/{file}`, `GET /api/v1/branding/manifest.webmanifest`, the three public catalogue routes, `/health` and the `/.well-known/*` metadata; and `POST /api/v1/auth/local/logout` when the caller is not fully signed in. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (test: backend/internal/server/handler_oidc_prelogin_rows_test.go#TestOIDCLogin_ReusesTheVisitorsSession) (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- **Accounts, not addresses, for passwords:** the sign-in and change-password budgets key on the account (a hash of the typed email, or the user id), so a proxy or forged header neither spends nor resets them. The address budgets exist only where there is no account to key on. ([[adr-0011-rate-limits-in-database]])
- **`TRUSTED_PROXIES` too broad:** a listed range that includes clients lets them name any address and mint fresh address buckets. Leaving it empty behind a reverse proxy puts every visitor in the proxy's bucket. (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- **The tarpit bounds a serial guesser, not a parallel one:** a request that cannot get its turn goes ahead, so throughput is about connections divided by the delay. (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit)
- **Caller-chosen keys fill the table** until the next sweep; rows past their window are swept every five minutes. ([[background-jobs]])
- **The sign-in key is a hash, not a secret:** the key is an unsalted SHA-256 of the typed address, so anyone who can read `rate_limit_counters` can test a guessed address against it. For that reason no log line carries it. (src: backend/internal/server/handler_auth.go#loginRateKey) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignInFailure_LogCarriesNoValueDerivedFromTheTypedAddress)

## Tests that pin it

- `backend/internal/ratelimit/ratelimit_test.go#TestLimiter`, `#TestAllowOnce`, `#TestLimiter_EachKeyHasItsOwnWindow`, `#TestLimiter_ReachedMarksTheAttemptThatTakesTheCountToTheLimit`: the limiter (needs Postgres).
- `backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit` and the sweep tests.
- `backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute`, `clientaddress_test.go#TestClientAddress`: no database.
- `backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`, `#TestRateLimits_AreCountedInTheDatabase`.
- `backend/internal/server/handler_retryafter_test.go#TestRetryAfter_IsTheTimeLeftInTheWindow`.
- `backend/internal/server/handler_auth_signin_failure_test.go` and `handler_auth_saml_required_test.go`: the sign-in count, its audit entry and its log line.
- `backend/internal/server/handler_guest_reply_budget_test.go`, `handler_followup_onbehalf_test.go`, `handler_guest_cc_budget_test.go`, `backend/internal/domain/ticket/cc_guest_budget_test.go`: the guest reply, follow-up and copy budgets.
- The per-limiter tests in the limiter table above.

## Rebuild checklist

- [x] C1 `rate_limit_counters` linked
- [x] C2 routes listed with operationId and limit
- [x] C3 MCP: actor, on-behalf and copy-reply limits
- [x] C4 env vars and the settings
- [x] C5 rules and edge cases numbered and cited
- [x] C6 the one audit entry (`login_throttled`) and no events
- [x] C7 no UI
- [x] C8 pinning tests named
- [x] C9 [[adr-0011-rate-limits-in-database]]
- [x] C10 open questions flagged
- [x] C11 every budget, key and answer stated in the limiter table
- [ ] Feature-specific, `TRUSTED_PROXIES` parsing: rule 23 and edge cases 1 to 3; a rebuild passes `TestLoad_TrustedProxies` and `TestClientAddress`.
- [ ] Feature-specific, one limiter per name: build the twenty-three limiters of the table with the names, budgets and windows shown, count them through one store, and a rebuild passes `TestRateLimits_AreCountedInTheDatabase` and `TestServerWithoutARateLimitStoreRefuses`.

## Open questions

**How the counts were taken:** twenty-three limiters = `grep -rn "ratelimit.New(" backend | grep -v _test.go | wc -l`
(17 in `server.go`, 6 in `connections.go`); nine `auth:*` keys = the key prefixes used with `s.loginLimiter`
(`login`, `change-password`, `signup`, `verify-email`, `guest-submit`, `guest-fields`, `guest-resend`,
`forgot-password`, `reset-password`); twelve `authmw.ClientAddr(r)` call expressions outside tests
(`grep -rn "authmw\.ClientAddr(" backend/internal backend/cmd | grep -v _test.go | wc -l`), in
`handleGuestCreateTicket`, `handleGuestFields`, `handleGuestFollowUp`, `handleGuestResend`, `handleGuestAddCC`,
`forgotPasswordKey`, `handleResetPassword`, `oauthLimitKey`, `countFailedSignIn`, `handleSignup`,
`handleLookupVerification` and `handleVerifyEmail`. No test was run for this refresh: every cited test was
checked to exist as a `Test` function; the tests added since the first writing were read for what they assert.
