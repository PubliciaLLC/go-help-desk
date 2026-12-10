---
title: Rate limits
type: chapter
area: features
owner_area: security
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/ratelimit/**
  - backend/internal/database/ratelimitstore/**
  - backend/queries/rate_limit.sql
  - backend/internal/middleware/actorlimit.go
  - backend/internal/middleware/ratelimit.go
  - backend/internal/server/respond.go
  - backend/internal/server/connections.go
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

Go Help Desk counts attempts against twenty-two named limiters. Every count lives in one Postgres table,
`rate_limit_counters`, so a restart does not clear it and every replica shares it. Each key has its own
fixed window. A limiter that cannot read or write its count refuses the request rather than allowing it,
with one exception (the sign-in tarpit, which only delays). The limits protect password guessing, mail
sent to strangers, anonymous forms, guest uploads, authenticated writes per account and the OAuth
endpoints of MCP connections. Operators tune three of them with environment variables; the rest are
fixed in code or read from one setting.

**Spec:** `DESIGN.md`, sections "Rate limits (#621)", "Rate limits and client addresses (C-05)" and
"Other protections". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md
wins on conflict.

## Scope

In: the limiter and its store, every limiter's name, key, budget and window, where each is charged, what
a refused or faulted request is answered, `Retry-After`, the tarpit, the per-account (actor) limit, the
client address and `TRUSTED_PROXIES`, the sweep, who is not limited.
Out: the MFA failed-attempt lock on the user row ([[mfa-totp]]); the attachment reputation lookup's
outbound budget ([[attachment-reputation]]); the MCP connection pending-request caps
([[mcp-connections]]); how the per-account limit sits in the middleware order ([[request-lifecycle]]).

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
| `rate_limit_counters` | One row per stored key: `key` (primary key), `window_start`, `window_end`, `count` (CHECK `count >= 0`). Read and written by every limiter; swept every five minutes. | [[data-instance-and-misc#rate_limit_counters]] |

Logged, not `UNLOGGED`: an unlogged table is emptied by a crash. (src: backend/internal/database/migrations/000063_rate_limit_counters.up.sql:19)

### The limiters

Every limiter at the pinned sha. "Auth budget" is `AUTH_RATE_LIMIT_PER_MINUTE` (default 10) a minute.
Store keys are written as stored: the limiter name, a colon, the key.

| Limiter (name) | Stored key | Budget and window | Charged at | Over budget | Test |
|---|---|---|---|---|---|
| `auth` | `auth:login:<sha256 hex of the trimmed, lower-cased email>` | auth budget, 1 minute; failures only; reset by a correct password | `POST /api/v1/auth/local/login` | `429 rate_limited` | `TestLoginThrottle_IsKeyedOnTheAccount` |
| `auth` | `auth:change-password:<user id>` | auth budget, 1 minute; failures only; not reset on success | `PATCH /api/v1/me/password`, `POST /api/v1/me/reauth` | `429 rate_limited` | `TestChangePasswordThrottle_RefusesAfterTheBudgetIsSpent` |
| `auth` | `auth:signup:<addr>` | auth budget, 1 minute | `POST /api/v1/auth/signup` | `429 rate_limited` | `TestSignupThrottle_IsApplied` |
| `auth` | `auth:verify-email:<addr>` | auth budget, 1 minute (GET and POST share it) | `GET` and `POST /api/v1/auth/verify-email` | `429 rate_limited` | `TestVerifyEmail_Limited` |
| `auth` | `auth:guest-submit:<addr>` | auth budget, 1 minute (create and follow-up share it) | `POST /api/v1/guest/tickets`, `POST /api/v1/guest/follow-up` | `429 rate_limited` | `TestRetryAfter_IsTheTimeLeftInTheWindow` |
| `auth` | `auth:guest-fields:<addr>` | auth budget, 1 minute | `GET /api/v1/guest/fields` | `429 rate_limited` | `TestGuestFields_IsThrottled` |
| `auth` | `auth:guest-resend:<addr>` | auth budget, 1 minute | `POST /api/v1/guest/resend` | `429 rate_limited` | `TestRetryAfter_IsTheTimeLeftInTheWindow` |
| `auth` | `auth:forgot-password:<addr>` | auth budget, 1 minute | `POST /api/v1/auth/forgot-password`; also the sign-in refusal `password_reset_required` when it queues a reset | `429 rate_limited`; at sign-in, nothing is queued and the message says so | `TestForgotPassword_IsRateLimited`, `TestLogin_OldHashRefusalIsRateLimitedLikeForgotPassword` |
| `auth` | `auth:reset-password:<addr>` | auth budget, 1 minute | `POST /api/v1/auth/reset-password` | `429 rate_limited` | `TestResetPasswordThrottle_IsApplied` |
| `guest-resend` | `guest-resend:<ticket id>` | 1 per 5 minutes; once per outbox row | outbox worker, `Server.PrepareGuestLink` | no mail, link not rotated | `TestGuestResend_ARetryThatWasNeverChargedIsCounted` |
| `guest-reply` | `guest-reply:<ticket id>` | 20 an hour; a reply refused for its body is not counted | `POST /api/v1/guest/replies`, the guest's own link | `429 rate_limited` with Retry-After; nothing stored | — |
| `guest-resend` | `guest-resend:<ticket id>:<copy id>` | 1 per 5 minutes; once per outbox row (a copy's link resend) | outbox worker, for a copy's link | no mail | `TestGuestResend_ACopysBudgetIsOnePerRowPerFiveMinutes` |
| `cc-add` | `cc-add:<user id>`, `cc-add:guest:<digest of the address>`, `cc-add:ip:<client digest>` | `ticket_cc_adds_per_hour` an hour (default 10); one unit per address, spent by every add that reaches a holder lookup | `POST /api/v1/tickets/{id}/ccs`, `POST /api/v1/guest/ccs`, and ticket create with copies | `429 rate_limited` with `Retry-After` | `TestAddCCs_NeutralRefusalSpendsTheUnit` |
| `cc-add-staff` | `cc-add-staff:<user id>` | 60 an hour (`CCStaffAddsPerHour`) | staff and administrator adds | `429 rate_limited` | `TestAddCCs_NeutralRefusalSpendsTheUnit` |
| `cc-add-guest` | `cc-add-guest:all`, `cc-add-guest:client:<digest>` | `ticket_cc_guest_adds_per_day` a day (default 100) for `all`; `client:` has one client's quarter of it (25 by default, never less than one); spent only by an add that commits | `POST /api/v1/guest/ccs` (a guest's new copy) | `429 rate_limited` | `TestGuestCopies_GlobalGuestDayBudget` |
| `cc-target` | `cc-target:<SHA-256 of the address>` | `ticket_cc_new_per_address_per_day` a day (default 3); staff exempt; spent only by an add that commits | every new address a requester or a guest adds: `POST /api/v1/tickets/{id}/ccs`, `POST /api/v1/guest/ccs`, and ticket create with copies | neutral `422` (not a `429`) | `TestAddCCs_PerAddressDayIsTheNeutral422` |
| `cc-mail` | `cc-mail:<copy id>` | 10 an hour; once per queued row, charged at send | outbox worker, copy mail for a change a copy made | the mail is settled unsent | `TestCopyBudget_EachReceivingCopyIsMailedTenTimes` |
| `cc-mail-staff` | `cc-mail-staff:<copy id>` | 10 an hour; once per queued row, charged at send | outbox worker, copy mail for any other change | the mail is settled unsent | `TestCopyBudget_ACopysRepliesDoNotSpendTheStaffMailBudget` |
| `cc-reply` | `cc-reply:<copy id>` | 20 an hour, shared by the copy's link and its signed-in replies; charged after the body is checked | a reply on a copy's link, or a signed-in copy's reply on the ticket route | `429 rate_limited` | `TestCopyBudget_EachReplyingCopyHasItsOwnReplyBudget`, `TestCopyBudget_ASignedInCopysReplyIsRefusedAfterTwentyAnHour` |
| `password-reset` | `password-reset:<account id>` | 1 per 5 minutes; once per outbox row | outbox worker, `Server.SendPasswordReset` | no mail | `TestSendPasswordReset_ARetryThatWasNeverChargedIsCounted` |
| `guest-upload` | `guest-upload:<ticket id>` | setting `guest_attachment_uploads_per_hour` (1 to 30, default 3), 1 hour | `POST /api/v1/guest/attachments` | `429 rate_limited` | `TestGuestUploadLimits_RateIsPerLinkPerHourAndRecovers` |
| `guest-refusal` | `guest-refusal:<ticket id>` | 20, 1 hour | `POST /api/v1/guest/attachments` | `429 rate_limited` | `TestGuestUploadLimits_RefusedAttemptsHaveTheirOwnBudget` |
| `on-behalf` | `on-behalf:<user id of the caller>` | 40, 1 hour | `POST /api/v1/tickets` and MCP `create_ticket` with `reporter_email`; `POST /api/v1/tickets/{id}/follow-up` and MCP `create_follow_up` of a ticket with a guest address | REST `429 rate_limited`; MCP refusal sentence | `TestCreateTicket_OnBehalf_TypedAddressIsCappedPerHour`, `TestMCPCreateTicket_ReporterEmailIsCappedWithRESTsBudget` |
| `template-test` | `template-test:<administrator id>` | 5, 10 minutes | `POST /api/v1/admin/email-templates/{name}/test` | `429 rate_limited` | `TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes` |
| `actor` | `actor:user:<user id>:session`, `actor:user:<user id>:machine` | `ACTOR_RATE_LIMIT_PER_MINUTE` (default 300), 1 minute each | every authenticated write on `/api` and every `/mcp` POST, by fully signed-in callers | `429 rate_limited` | `TestActorLimit_HTTP` |
| `oauth-register` | `oauth-register:<oauth addr>:<first 16 hex of sha256 of the trimmed, lower-cased client name>` | 20, 1 hour; given back only when no row was certainly created (a refusal, a validation error or identical metadata); an unknown insert outcome keeps the charge | `POST /oauth/register` | `429 temporarily_unavailable` (OAuth shape) | `TestRegister_Limits` |
| `oauth-register-addr` | `oauth-register-addr:<oauth addr>` | 200, 1 hour; given back only when no row was certainly created (a refusal, a validation error or identical metadata); an unknown insert outcome keeps the charge | `POST /oauth/register` | `429 temporarily_unavailable` | `TestRegister_Limits` |
| `oauth-authorize` | `oauth-authorize:<oauth addr>` | 60, 1 minute | `GET /oauth/authorize` | `302` to `/connect?error=rate_limited` | `TestAuthorize_Limited` |
| `oauth-token` | `oauth-token:<oauth addr>` | `OAUTH_RATE_LIMIT_PER_MINUTE` (default 600), 1 minute | `POST /oauth/token` | `429 temporarily_unavailable` | `TestToken_Limited` |
| `oauth-revoke` | `oauth-revoke:<oauth addr>` | 600, 1 minute | `POST /oauth/revoke` | `429 temporarily_unavailable` | `TestRevoke_Limited` |
| `connect-page` | `connect-page:<oauth addr>` | 60, 1 minute (request and deny share it) | `POST /api/v1/connect/request`, `POST /api/v1/connect/deny` | `429 rate_limited` | `TestConsent_RequestAndDenyAreLimitedPerAddress` |

`<addr>` is the client address as `authmw.ClientAddr` returns it. `<oauth addr>` is that address
unmapped and without a zone, as an IPv4 address or, for IPv6, its `/64` prefix (`2001:db8:1:2::/64`).
(src: backend/internal/server/server.go#New) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (src: backend/internal/server/connections.go#Server.oauthLimitKey) (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/internal/server/oauth_register.go#nameDigest)

## Rules

1. Every limiter counts through one `ratelimit.Store`; production passes the Postgres store with `server.WithRateLimitStore`, and a `Server` built without one gets `unconfiguredRateStore`, which errors on every call, so every limiter that is on refuses. (src: backend/internal/server/server.go#WithRateLimitStore) (src: backend/internal/server/server.go#unconfiguredRateStore) (test: backend/internal/server/ratelimit_unconfigured_test.go#TestServerWithoutARateLimitStoreRefuses) (spec: DESIGN.md, section "Rate limits (#621)")
2. One attempt is one statement, `TakeRateLimit`: `INSERT ... ON CONFLICT (key) DO UPDATE ... RETURNING count, window_start, window_end`. When there is no row, or the row's `window_end <= now`, it opens a window at `now` lasting the limiter's window with count 1; otherwise it adds 1 and keeps the window. The row lock serialises concurrent attempts, so with four stores and a hundred goroutines exactly the budget gets through. (src: backend/queries/rate_limit.sql:14) (test: backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit) (spec: DESIGN.md, section "Rate limits (#621)")
3. An attempt is allowed while its count is at most the budget (`N <= limit`); the attempt past the budget is refused and still counted, so a client that ignores the `429` keeps reading as over without stretching the window. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
4. `now` comes from the Go side (`Limiter.clock`, replaceable with `SetClock` in tests), not from the database. (src: backend/internal/ratelimit/ratelimit.go#Limiter.SetClock) (src: backend/queries/rate_limit.sql:11)
5. A budget of zero or less turns a limiter off: `TakeWithLimit` allows without touching the store, and `AllowOnce`, `Refund`, `Exceeded`, `Reset` and `Tarpit` do nothing. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Exceeded) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
6. `Taken.RetryAfter` is `window_end - now`, never negative. Every `Retry-After` header built from it is whole seconds, rounded up, at least 1: `tooManyAttempts`, `ActorLimit`, `oauthAllow` and the guest upload refusals compute it the same way. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/handler_guest.go#retryAfterSeconds) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_RetryAfterIsNeverNegative) (test: backend/internal/server/handler_retryafter_test.go#TestRetryAfter_IsTheTimeLeftInTheWindow)
7. Each key's window is its own: two keys first used 30 minutes apart end 30 minutes apart, and there is no table-wide reset. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_EachKeyHasItsOwnWindow) (spec: DESIGN.md, section "Rate limits (#621)")
8. `allowOrRefuse` answers an over-budget key `429` with code `rate_limited`, the message "too many attempts; please wait and try again" (the same words for every limiter it serves, so the answer does not say which budget was spent) and `Retry-After`; a store error goes to `handleError`, which answers `500 internal_error`. (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#tooManyAttempts) (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
9. Sign-in order: build the key from the email, run the tarpit if the key is already over budget, check the password; on a wrong password count the failure and answer `429` if it is over budget, else `401 invalid_credentials`; on a right password clear the key (`ResetRateLimit` deletes the row). A correct password is therefore never refused by the counter (the tarpit still delays it). An account that may not sign in locally while SAML is on is refused `403 saml_required` before the key is cleared, so its key keeps its count. A nonexistent address is counted the same as a real one. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_CannotLockAUserOutOfTheirOwnAccount) (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_SuccessClearsTheBudget) (spec: DESIGN.md, section "Other protections")
10. A right password whose stored hash must be reset (`password_reset_required`) is neither counted nor clears the key; if email works it spends one unit of `auth:forgot-password:<addr>` quietly (no `429`) and queues a reset only if allowed. (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/respond.go#allowQuietly) (test: backend/internal/server/handler_password_expiry_test.go#TestLogin_OldHashRefusalIsRateLimitedLikeForgotPassword)
11. The change-password form and `POST /me/reauth` share `verifyOwnPassword`: tarpit if over budget, check the password, count only a failure (`400 invalid_current_password`, or `429` when over budget). A right password does not clear the key. (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (test: backend/internal/server/password_change_throttle_test.go#TestChangePasswordThrottle_TheRightPasswordStillWorks) (test: backend/internal/server/password_change_throttle_test.go#TestChangePasswordThrottle_UsersAreIndependent)
12. The tarpit asks `Exceeded` (a read that counts nothing, true when the live window's count is at least the budget) and, when over, makes the request wait its turn for the key: one holder at a time, each holding the turn for `AUTH_THROTTLE_DELAY`, and a request that cannot get the turn within one delay goes ahead without it, so no request waits more than about twice the delay and none is refused. The queue is in process memory and is deleted when its last waiter leaves. (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsACallerAndNeverQueuesOneForLong) (test: backend/internal/server/login_tarpit_test.go#TestLoginTarpit_TheRightPasswordStillGetsIn)
13. The anonymous routes in the limiter table check their own feature switch first (signup off is `403 signup_disabled`; guest submission off is `404 not_found`) and then charge the address budget, before reading the body. `GET` and `POST /auth/verify-email` charge first. `POST /auth/reset-password` charges after its check that password reset is wired (otherwise `503 email_not_configured`). `POST /auth/forgot-password` charges after its email check. `POST /guest/follow-up` first checks the link and that the ticket is Closed (`404 not_found`), then checks the feature switch, then charges. (src: backend/internal/server/handler_signup.go#Server.handleSignup) (src: backend/internal/server/handler_guest.go#Server.handleGuestCreateTicket) (src: backend/internal/server/handler_guest.go#Server.handleGuestFields) (src: backend/internal/server/handler_guest.go#Server.handleGuestResend) (src: backend/internal/server/handler_guest.go#Server.handleGuestFollowUp) (src: backend/internal/server/handler_signup.go#Server.handleLookupVerification) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_password_reset.go#Server.handleForgotPassword) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
14. The guest-link resend (a requester's or a copy's), the forgot-password mail and the two copy mail budgets (`cc-mail`, `cc-mail-staff`) are charged in the outbox worker, once per queued row, by `Limiter.AllowOnce`: if a marker key `<name>:once:<row id>:<key>` (24-hour window) has a count, the row is allowed without a charge; otherwise the attempt is taken and, only if allowed, the marker is written. A marker that cannot be read or written is an error, so the worker retries and the row may be charged twice but never passes uncounted. Outside the worker (no row id) the call is a plain `Allow`. The resend is matched to a ticket before it is charged, so a miss costs nothing. (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce) (src: backend/internal/server/handler_password_reset.go#allowOncePerRow) (src: backend/internal/server/handler_guest.go#Server.PrepareGuestLink) (src: backend/internal/server/handler_password_reset.go#Server.SendPasswordReset) (test: backend/internal/ratelimit/ratelimit_test.go#TestAllowOnce) (spec: DESIGN.md, section "Rate limits (#621)")
15. A guest upload checks, in order: uploads enabled and a valid link (else `404`), the ticket's lifecycle, the per-ticket file cap (`409 guest_attachment_limit`, spending nothing), the refusal budget (`guest-refusal`, charged up front), then the hourly budget (`guest-upload`, read from the setting at each call). An hourly `429` or a fault there refunds the refusal unit. After the upload, an accepted file (status below 400) refunds the refusal unit, and a refusal decided before the scan (`too_large`, `bad_request`, `invalid_filename`, `unsupported_type`) refunds the hourly unit; a post-scan refusal, a malware verdict and a 5xx keep it. (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) (src: backend/internal/server/handler_guest.go#refundable) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_APreScanMistakeIsRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_AMalwareVerdictIsNotRefunded) (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusalBudget429DoesNotSpendAnHourlyUpload)
16. `Refund` gives back one unit only to the window it was counted in (`window_start` must match) and never below zero. (src: backend/queries/rate_limit.sql:32) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
17. Filing on someone's behalf with a typed `reporter_email` takes one `on-behalf` unit of the caller's account after validation and before the address is looked up, and never gives it back; a picked `reporter_user_id` spends nothing. REST answers an over-budget caller with the generic `429` words; MCP with the sentence "too many tickets filed with reporter_email; please wait and try again". (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/server/doors.go#writeDoorError) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_PickedUsersDoNotSpendTheBudget) (test: backend/internal/server/handler_create_on_behalf_limit_test.go#TestCreateTicket_OnBehalf_RefusalsBeforeTheUnitSpendNothing)
18. The template test send spends its unit after the template renders and before the send, and a failed send keeps it. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (test: backend/internal/server/handler_admin_email_templates_test.go#TestEmailTemplates_TestSendIsLimitedToFiveEveryTenMinutes)
19. The per-account limit (`ActorLimit`) counts a request only when there is an actor, the actor has passed its second factor (`MFAPassed`), owes no password change, and the method is not `GET`, `HEAD` or `OPTIONS`. A browser session counts against `actor:user:<id>:session`; every machine credential of the account (all API keys, OAuth client tokens of that user, MCP connections) against `actor:user:<id>:machine`. A refused request still counts. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_PendingSessionsAreNeverCounted) (test: backend/internal/server/request_policy_test.go#TestActorLimit_LeakedKeyCannotLockOutItsOwner) (test: backend/internal/server/mcp_connection_test.go#TestActorLimit_ConnectionSharesTheAccountBucket) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
20. In `buildRouter`, `ActorLimit` is a root middleware after the three authenticators and before `Provenance`, so it runs before any per-route role, scope or MFA check; in `ProtectMCP` it runs after `RequireRole` and `RequireMFA`. The OAuth router (`/oauth/*`, `/.well-known/*`) has no `ActorLimit`. Over budget it answers `429 rate_limited` with `Retry-After`; a store fault `500 internal_error`. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_StoreFailureIs500)
21. `ClientAddress` decides the client address once per request: with `TRUSTED_PROXIES` empty, the connecting address; when the connecting address is in the list, every `X-Forwarded-For` line joined in order and split on commas, read from the right, skipping listed entries; the first entry not in the list is the client; an entry that does not parse (after removing a port or IPv6 brackets) stops the walk and the connecting address is the client; all entries listed also gives the connecting address. Addresses are unmapped and lose their zone. No other header is read. (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/middleware/ratelimit.go#clientFor) (src: backend/internal/middleware/ratelimit.go#parseEntry) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress) (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress_OnlyXForwardedFor) (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
22. `ClientAddress` is the outermost layer of the three entry points: `buildRouter` (`/api`), `ProtectMCP` (`/mcp`) and `OAuthHandler` (`/oauth`, `/.well-known`). A handler called without it reads the connecting address. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/middleware/ratelimit.go#ClientAddr) (test: backend/internal/middleware/ratelimit_test.go#TestClientAddr_IgnoresForwardingHeaders)
23. `TRUSTED_PROXIES` is a comma-separated list of addresses and CIDR ranges, parsed at start: a bare address is a single-address range, empty entries are skipped, an IPv4-mapped address or range becomes the IPv4 one (a mapped range wider than the mapped block is refused), and any entry that is not an address or range stops the server with an error naming it. (src: backend/internal/config/config.go#PrefixList.Decode) (src: backend/internal/config/config.go#parsePrefix) (test: backend/internal/config/trusted_proxies_test.go#TestLoad_TrustedProxies)
24. The OAuth and consent-page limiters key IPv4 callers by address and IPv6 callers by `/64`, and so do the per-address form budgets (`auth:*`): every one of them counts a whole `/64` as one client. (src: backend/internal/server/connections.go#Server.oauthLimitKey) (test: backend/internal/server/oauth_register_test.go#TestRateLimit_IPv6Per64) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (spec: DESIGN.md, section "Tokens (`POST /oauth/token`)")
25. `oauthAllow` (token, revoke) answers an over-budget address `429` in the RFC 6749 shape `{"error":"temporarily_unavailable","error_description":"too many requests; try again later"}` with `Retry-After`, and a store fault `500 server_error`; the token endpoint charges after the connections switch and before the form is read, so a `429` spends no token. (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (test: backend/internal/server/oauth_token_test.go#TestToken_Limited) (test: backend/internal/server/oauth_revoke_test.go#TestRevoke_Limited)
26. Registration charges both buckets after the media type and body are read and before the service runs; any refusal, validation error or repeat that creates no row gives both units back, and an over-budget refusal gives back the unit it just took too. Its `Retry-After` is a fixed 3,600 seconds (`registerRetryAfter`), not the time left in the window. (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) (src: backend/internal/server/oauth_register.go#registerRetryAfter) (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits) (test: backend/internal/server/oauth_review_test.go#TestRegister_ParallelRequestsCannotBeatTheLimits) (spec: DESIGN.md, section "Registration (`POST /oauth/register`)")
27. `GET /oauth/authorize` charges after the connections switch and the redirect allow-list and before the query is parsed; over budget it redirects (`302`) to `/connect?error=rate_limited` and stores nothing; a fault answers `500 server_error`. (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_LimiterFaultRefuses)
28. The consent page's request and deny routes share one `connect-page` budget, charged after the connections switch, the redirect allow-list and the refusal of a machine credential, and before the handle is read or any request row is looked up; over it `429 rate_limited` with `Retry-After`, a fault `500 internal_error`. (src: backend/internal/server/handler_connect.go#Server.connectLimit) (test: backend/internal/server/handler_connect_limit_test.go#TestConsent_RequestAndDenyAreLimitedPerAddress) (test: backend/internal/server/handler_connect_limit_test.go#TestConsent_LimiterFaultRefuses)
29. A store fault refuses everywhere except three places that log it and go on: the tarpit's `Exceeded` read (no delay), the reset after a correct password (sign-in goes on) and a refund that fails (guest uploads, registration). `allowQuietly` has no response to write: it logs the fault and refuses, so no reset mail is queued. The sweep in `main` logs a fault and tries again five minutes later. (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/server/respond.go#Server.resetLoginLimit) (src: backend/internal/server/handler_guest.go#Server.refundGuestUnit) (src: backend/internal/server/oauth_register.go#refund) (src: backend/internal/server/respond.go#allowQuietly) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_StoreErrorIsAnErrorAndNotAnAllow) (spec: DESIGN.md, section "Rate limits (#621)")
30. Every five minutes a goroutine in `main` deletes expired rows (`window_end <= now`) in batches of 5,000, each batch its own statement, repeating while a batch is full; the delete re-tests expiry on the locked row, so a key reopened during the sweep keeps its live window. A key used again after its window is replaced in place, not added. (src: backend/internal/database/ratelimitstore/store.go#Store.DeleteExpired) (src: backend/queries/rate_limit.sql:61) (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDeletesExpiredRowsAndOnlyThose) (test: backend/internal/database/ratelimitstore/store_test.go#TestSweepDoesNotDeleteAWindowReopenedDuringIt) (test: backend/internal/database/ratelimitstore/store_test.go#TestAnExpiredWindowIsReplacedNotAdded) (test: backend/internal/database/ratelimitstore/store_test.go#TestDeleteExpiredRateLimits_NeverDeletesMoreThanItsBatch)
31. Two limiters on one store with the same name share counts (a second replica sees the first one's spending); different names never do. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_CountsAreSharedThroughTheStore) (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter_NamesKeepLimitersApart)

## Edge cases

1. A forged `X-Forwarded-For` on sign-in: ignored, the account's budget stays spent. (test: backend/internal/server/handler_auth_ratelimit_test.go#TestLoginThrottle_IsKeyedOnTheAccount)
2. A client that sends its own `X-Forwarded-For` line before the proxy's: every line is joined, the walk starts at the right, so the spoofed left entry is never reached. (test: backend/internal/middleware/clientaddress_test.go#TestClientAddress)
3. An `X-Forwarded-For` from a peer not in `TRUSTED_PROXIES`: ignored for the OAuth buckets; from the listed proxy, the visitor it names is counted. (test: backend/internal/server/oauth_forwarded_test.go#TestOAuthLimits_HonourTrustedProxies)
4. A request whose client address does not parse as an IP: the OAuth and consent-page key is the empty string, so every such request shares one bucket per limiter. (src: backend/internal/server/connections.go#Server.oauthLimitKey)
   > [!question] No test pins this. In the real server `RemoteAddr` always holds an IP; the case arises only for a handler called with a made-up address.
5. A request that arrives from a private or loopback address while `TRUSTED_PROXIES` is empty and `BASE_URL` names a real host: the OAuth key is still that address, and a process-wide flag raises the `trusted_proxies_unset` security warning. (src: backend/internal/server/connections.go#Server.noteUnlistedProxy) (test: backend/internal/server/security_warnings_connections_test.go#TestSecurityWarnings_TrustedProxiesUnset)
6. A store that fails on reporter_email, guest submission or a wrong password: `500 internal_error` with no `Retry-After`, nothing filed. (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
7. A refund after the window rolled over: ignored, the new window keeps its spend. (test: backend/internal/ratelimit/ratelimit_test.go#TestLimiter)
8. An outbox row retried with no marker (its first attempt never reached the budget): the retry is counted and, when the budget is spent, nothing is sent and no guest link is made. A retry of a row that was charged goes ahead without a second charge, even after its first send failed. (test: backend/internal/server/handler_ratelimit_retry_test.go#TestGuestResend_ARetryThatWasNeverChargedIsCounted) (test: backend/internal/server/handler_ratelimit_retry_test.go#TestSendPasswordReset_ARetryThatWasNeverChargedIsCounted) (test: backend/internal/server/handler_ratelimit_retry_test.go#TestGuestResend_ARetryOfAChargedRowIsNotChargedTwice) (test: backend/internal/server/handler_ratelimit_retry_test.go#TestSendPasswordReset_ARetryOfAChargedRowIsNotChargedTwice)
9. A leaked API key that spends the machine bucket (even on writes it is refused for by scope): its owner can still revoke it and sign out from a session. (test: backend/internal/server/request_policy_test.go#TestActorLimit_LeakedKeyCannotLockOutItsOwner)
10. Signing out is a session write: it spends the session bucket and leaves the machine bucket alone. (test: backend/internal/server/request_policy_test.go#TestActorLimit_LogoutIsNotCountedAgainstTheMachineBucket)
11. Two MCP connections of one account: they share the account's machine bucket. (test: backend/internal/server/mcp_connection_test.go#TestActorLimit_ConnectionSharesTheAccountBucket)
12. A guest upload refused by the per-ticket cap: spends neither budget. (test: backend/internal/server/handler_guest_attachment_limits_test.go#TestGuestUploadLimits_ARefusedByCapUploadDoesNotSpendTheRate)
13. 30 registrations refused for a bad redirect URI: nothing spent. (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits)
14. `AUTH_RATE_LIMIT_PER_MINUTE=-1`, `ACTOR_RATE_LIMIT_PER_MINUTE=-1` or `OAUTH_RATE_LIMIT_PER_MINUTE=-1`: the server refuses to start. `AUTH_THROTTLE_DELAY=0` likewise, unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1`. (test: backend/internal/config/trusted_proxies_test.go#TestLoad_NegativeActorRateLimitIsRefused) (test: backend/internal/config/config_test.go#TestLoad_OAuthRateLimitPerMinuteRefusesNegative) (test: backend/internal/config/config_test.go#TestLoad_AuthThrottleDelay)
15. A negative `AUTH_RATE_LIMIT_PER_MINUTE` is refused at start, so the limiter never sees it. (src: backend/internal/config/config.go#Load)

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
    alt wrong password
        H->>L: Take (TakeRateLimit)
        L->>DB: INSERT ... ON CONFLICT ... RETURNING
        H-->>C: 429 rate_limited + Retry-After, or 401 invalid_credentials
    else right password
        H->>L: Reset (ResetRateLimit)
        H-->>C: 200, session (or second-factor step)
    end
```

The sign-in order that keeps a correct password working while wrong guesses are counted and slowed.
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
| POST | `/api/v1/guest/attachments` | (src: docs/api/openapi.yaml#guestUploadAttachment) | `guest-refusal`, `guest-upload` |
| POST | `/api/v1/tickets` (with `reporter_email`) | (src: docs/api/openapi.yaml#createTicket) | `on-behalf` |
| POST | `/api/v1/admin/email-templates/{name}/test` | (src: docs/api/openapi.yaml#testEmailTemplate) | `template-test` |
| POST | `/api/v1/connect/request` | (src: docs/api/openapi.yaml#connectRequest) | `connect-page` |
| POST | `/api/v1/connect/deny` | (src: docs/api/openapi.yaml#connectDeny) | `connect-page` |
| POST | `/oauth/register` | (src: docs/api/openapi.yaml#oauthRegister) | `oauth-register`, `oauth-register-addr` |
| GET | `/oauth/authorize` | (src: docs/api/openapi.yaml#oauthAuthorize) | `oauth-authorize` |
| POST | `/oauth/token` | (src: docs/api/openapi.yaml#oauthConnectionToken) | `oauth-token` |
| POST | `/oauth/revoke` | (src: docs/api/openapi.yaml#oauthRevoke) | `oauth-revoke` |
| any write | every `/api` route, by a fully signed-in caller | n/a | `actor` |

Who may call each route is its own chapter's ([[route-map]]).

### MCP tools

Every `POST` to `/mcp` (and to the SSE message endpoint) by a fully signed-in caller counts against the
caller's `actor` bucket; `create_ticket` with `reporter_email` also spends `on-behalf`. ([[mcp-server]])

### UI

No page of its own. The web client shows the `429` message of the route that refused.

## Configuration

| Variable | Default | Effect here |
|---|---|---|
| `AUTH_RATE_LIMIT_PER_MINUTE` ([[env-vars]]) | `10` | Budget of every `auth:*` key; `0` turns all nine off; negative stops the server. |
| `AUTH_THROTTLE_DELAY` ([[env-vars]]) | `1s` | The tarpit's delay; must be above zero unless `GHD_ALLOW_ZERO_AUTH_THROTTLE=1` (test only). |
| `ACTOR_RATE_LIMIT_PER_MINUTE` ([[env-vars]]) | `300` | Each actor bucket's budget; `0` off; negative stops the server. |
| `OAUTH_RATE_LIMIT_PER_MINUTE` ([[env-vars]]) | `600` | `oauth-token` budget; `0` off; negative stops the server. |
| `TRUSTED_PROXIES` ([[env-vars]]) | empty | Which connecting addresses' `X-Forwarded-For` is read. |

Setting: `guest_attachment_uploads_per_hour` (integer 1 to 30, default 3; an invalid stored value reads as
the default), read at each guest upload ([[settings-keys#guest_attachment_uploads_per_hour]]).
(src: backend/internal/config/config.go#Config) (src: backend/internal/domain/admin/service.go#Service.GuestAttachmentUploadsPerHour)

## Events and audit

No limiter writes an audit entry or raises an event. No limiter logs an over-budget answer. Every counter fault is logged: `handleError` logs the 500 of `allowOrRefuse`, `connectLimit` and the guest upload, and `ActorLimit`, `oauthAllow`, authorize, registration, `allowQuietly`, the tarpit read, the reset and the refunds log their own.

## Security notes

- **Not limited by `rate_limit_counters`:** the MFA code (failed-attempt count and a fixed 15-minute lock on the user row, [[mfa-totp]]); `GET /api/v1/auth/oidc/login` (it reuses the browser's pre-login session instead); `POST /api/v1/setup` (no limit; `SETUP_TOKEN` is optional and must be 16 characters or more when set); `POST /api/v1/auth/oauth/token` (client credentials: 256-bit secrets, no failure limit by design); and every request with no fully signed-in actor, which the actor limit skips (guest links, anonymous callers, half-signed-in sessions, sessions owing a password change). Routes that reach no counter at all: `GET /api/v1/guest/ticket` (link token only), `POST /api/v1/auth/local/mfa/verify` (user-row lock only), the two passkey sign-in routes, the SAML routes, `GET /api/v1/auth/oidc/callback`, `GET /api/v1/auth/providers`, `GET /api/v1/auth/signup/status`, `GET /api/v1/setup/status`, `GET /api/v1/site`, `GET /api/v1/logo`, `GET /api/v1/branding/icons/{file}`, `GET /api/v1/branding/manifest.webmanifest`, the three public catalogue routes, `/health` and the `/.well-known/*` metadata; and `POST /api/v1/auth/local/logout` when the caller is not fully signed in. (spec: DESIGN.md, section "OAuth token endpoint (C-09)") (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- **Accounts, not addresses, for passwords:** the sign-in and change-password budgets key on the account (a hash of the typed email, or the user id), so a proxy or forged header neither spends nor resets them. The address budgets exist only where there is no account to key on. ([[adr-0011-rate-limits-in-database]])
- **`TRUSTED_PROXIES` too broad:** a listed range that includes clients lets them name any address and mint fresh address buckets. Leaving it empty behind a reverse proxy puts every visitor in the proxy's bucket. (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- **The tarpit bounds a serial guesser, not a parallel one:** a request that cannot get its turn goes ahead, so throughput is about connections divided by the delay. (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit)
- **Caller-chosen keys fill the table** until the next sweep; rows past their window are swept every five minutes. ([[background-jobs]])

## Tests that pin it

- `backend/internal/ratelimit/ratelimit_test.go#TestLimiter`, `#TestAllowOnce`, `#TestLimiter_EachKeyHasItsOwnWindow`: the limiter (needs Postgres).
- `backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit` and the sweep tests.
- `backend/internal/middleware/actorlimit_test.go#TestActorLimit_RefusesThe301stWriteInAMinute`, `clientaddress_test.go#TestClientAddress`: no database.
- `backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed`, `#TestRateLimits_AreCountedInTheDatabase`.
- `backend/internal/server/handler_retryafter_test.go#TestRetryAfter_IsTheTimeLeftInTheWindow`.
- The per-limiter tests in the limiter table above.

## Rebuild checklist

- [x] C1 `rate_limit_counters` linked
- [x] C2 routes listed with operationId and limit
- [x] C3 MCP: actor and on-behalf limits
- [x] C4 env vars and the one setting
- [x] C5 rules and edge cases numbered and cited
- [x] C6 no events or audit
- [x] C7 no UI
- [x] C8 pinning tests named
- [x] C9 [[adr-0011-rate-limits-in-database]]
- [x] C10 open questions flagged
- [x] C11 every budget, key and answer stated in the limiter table
- [ ] Feature-specific, `TRUSTED_PROXIES` parsing: rule 23 and edge cases 1 to 3; a rebuild passes `TestLoad_TrustedProxies` and `TestClientAddress`.

## Open questions

**How the counts were taken:** twenty-two limiters = `grep -rn "ratelimit\.New(" backend | grep -v _test.go`
(16 in `server.go`, 6 in `connections.go`); nine `auth:*` keys = the `allowOrRefuse`/`allowQuietly`/`tarpitIfExceeded`
call sites on `s.loginLimiter` (`grep -rn loginLimiter backend/internal/server | grep -v _test`); twelve
`authmw.ClientAddr(r)` call expressions outside tests (`grep -rn "authmw\.ClientAddr(" backend/internal backend/cmd | grep -v _test.go | wc -l`).
No database-backed test was run for this note; the middleware and config tests, which need none, passed.

> [!question] DESIGN.md's table writes the sign-in key as `auth:login:<email>`. The code stores `auth:login:` plus the SHA-256 hex of the trimmed, lower-cased address (`loginRateKey`), so no address is stored.

> [!question] [[adr-0011-rate-limits-in-database]] says the OAuth endpoints answer `429 temporarily_unavailable` when a limit is spent. `GET /oauth/authorize` redirects to `/connect?error=rate_limited` instead.

> [!question] DESIGN.md (C-05) says the address is decided by one middleware "first in `buildRouter` and in `ProtectMCP`", with "twelve callers today" of `authmw.ClientAddr`. The code installs it in a third place, `OAuthHandler`, and has twelve call expressions outside tests, one in each of twelve functions: `handleGuestCreateTicket`, `handleGuestFields`, `handleGuestFollowUp`, `handleGuestResend`, `handleGuestAddCC`, `forgotPasswordKey`, `handleResetPassword`, `oauthLimitKey`, `countFailedSignIn`, `handleSignup`, `handleLookupVerification`, `handleVerifyEmail`.

> [!question] DESIGN.md's table lists the guest form and the guest form field lookup (`GET /guest/fields`) as separate budgets, and does not say that `POST /guest/follow-up` shares the guest form's key. The code charges `POST /guest/tickets` and `POST /guest/follow-up` to one key (`guest-submit`), and `GET /guest/fields` to its own (`guest-fields`). Worth saying in DESIGN.

> [!question] DESIGN.md's "Rate limits (#621)" section says the MFA failed-attempt count has "its own escalating lock". The code has a fixed lock (`user.MFALockDuration`, 15 minutes).

> [!question] The change-password budget is not reset by a correct current password (`verifyOwnPassword` has no `Reset`), unlike sign-in. Intended?
