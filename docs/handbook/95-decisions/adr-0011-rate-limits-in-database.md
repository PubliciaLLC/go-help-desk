---
title: "ADR-0011: Every rate limit on a client counts in Postgres, per key window, and fails closed"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/ratelimit/ratelimit.go
  - backend/internal/ratelimit/tarpit.go
  - backend/internal/middleware/actorlimit.go
  - backend/internal/middleware/ratelimit.go
  - backend/internal/server/respond.go
  - backend/internal/server/server.go
  - backend/internal/config/config.go
  - backend/queries/rate_limit.sql
  - backend/internal/database/ratelimitstore/**
design_sections:
  - Rate limits (#621)
  - Rate limits and client addresses (C-05)
migrations: ["000063"]
openapi_tags: []
aliases: [ADR-0011, rate limits in database]
---
# ADR-0011: Every rate limit on a client counts in Postgres, per key window, and fails closed

- **Decision status:** Proposed
- **Date:** 2026-11-11 (the decision first appears in source in commit 7e940847, "Keep every rate limit in the database, with a window per key (pre-tag: rate limits) (#656)"; DESIGN cites #621 and C-05; the date the decision was taken is not recorded)
- **Decided by:** not recorded. DESIGN gives the reasons and names no owner ruling.

## Context

Before this change, rate limits counted in the memory of the server process. A restart cleared them, and with N replicas each one allowed N times the limit. (spec: DESIGN.md, section "Rate limits (#621)") A single window was also shared by every key, so one window cleared all keys at once. (spec: DESIGN.md, section "Rate limits (#621)")

The session and machine budgets are split for a reason stated in DESIGN. A leaked key can spend the machine budget, and a refused request still counts. The owner must still be able to revoke that key, so the revocation runs in a session, which has its own budget. (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")

## Decision

Every rate limit on a client counts in one table, `rate_limit_counters` (migration "000063"). Each limit is a `ratelimit.Limiter` over the shared store, and each limiter has its own name, which is part of every key. (src: backend/internal/ratelimit/ratelimit.go#New) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Take)

Each attempt is one statement: `TakeRateLimit` is an `INSERT ... ON CONFLICT DO UPDATE ... RETURNING`. The row lock serialises two attempts at once, so each gets its own count. The statement has no read followed by a write. (src: backend/queries/rate_limit.sql:1)

Each key has its own fixed window. The window opens at the key's first attempt, is not stretched by later use, and ends `window_seconds` later. An expired window is replaced in place. The time is read by the Go side (`l.clock()`) and passed to the statement; the database does not read it. A limit of zero or less turns that limiter off: `TakeWithLimit` allows the attempt without touching the store. A refused caller's `Retry-After` is the key's own window end, rounded up, and at least 1 second. (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/queries/rate_limit.sql:1)

A counter that cannot be read or written refuses the request. There is one exception: the sign-in tarpit only delays, so when its count cannot be read the fault is logged and the delay is skipped. The wrong guess that follows still has to be counted, and that refuses. The per-account middleware answers `500 internal_error`. The OAuth endpoints answer `500 server_error` when the counter fails. When a limit is spent, token and revoke answer `429 temporarily_unavailable` with `Retry-After` the key's window end (`oauthAllow`); register answers `429 temporarily_unavailable` with a fixed `Retry-After: 3600`, the whole hourly window (`registerRetryAfter`); authorize is a browser navigation, so it answers `302` to the connect page's `rate_limited` view (`/connect?error=rate_limited`) with no `Retry-After`. A caller with no response to write logs the fault and refuses. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#allowQuietly) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded) (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_register.go#registerRetryAfter) (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (test: backend/internal/server/oauth_register_test.go#TestRegister_Limits) (test: backend/internal/server/oauth_authorize_test.go#TestAuthorize_Limited) (spec: DESIGN.md, section "Rate limits (#621)")

Authenticated writes count per account in two buckets: `actor:user:<id>:session` for a browser session, and `actor:user:<id>:machine` for every API key and OAuth connection of the account together. Reads do not count. Pending sessions do not count. (src: backend/internal/middleware/actorlimit.go#actorBucket) (src: backend/internal/middleware/actorlimit.go#ActorLimit)

The client address is the connecting address, or the forwarded address when the connecting address is in `TRUSTED_PROXIES`. The per-address budgets count an IPv6 client by its `/64`: `ticket.ClientPrefix` masks the address, and an IPv4 address is its own client (#741). (src: backend/internal/middleware/ratelimit.go#ClientAddress) (src: backend/internal/config/config.go#Config.TrustedProxies) (src: backend/internal/domain/ticket/actor.go#ClientPrefix) (test: backend/internal/server/addr_bucket_test.go#TestAddressBudgets_CountAnIPv6ClientByIts64)

At 075d1109 the server builds 23 limiters with `ratelimit.New`, each with its own name in every key: 17 in `server.New` (`auth`, `guest-resend`, `cc-mail`, `cc-mail-staff`, `cc-reply`, `guest-reply`, `requester-reply`, `guest-upload`, `guest-refusal`, `on-behalf`, `password-reset`, `template-test`, `actor`, `cc-add`, `cc-add-staff`, `cc-target`, `cc-add-guest`) and 6 in `buildOAuthLimiters` (`oauth-register`, `oauth-register-addr`, `oauth-authorize`, `oauth-token`, `oauth-revoke`, `connect-page`). The `auth` limiter is shared and has nine keys: the sign-in failure count (keyed by a hash of the typed address), the wrong-current-password count (keyed by the account), and seven per-address form budgets. All nine spend `AUTH_RATE_LIMIT_PER_MINUTE` a minute, each under its own key, except that the guest form and guest follow-up share one key (`guest-submit`). The seven per-address budgets are signup, verify-email, the guest form and follow-up (`guest-submit`), the guest field lookup, guest resend, forgot-password and reset-password. The fixed hourly figures are constants: `guest-reply` 20 an hour per ticket (a reply refused for its body is not charged), `requester-reply` 20 an hour per ticket (#558: charged in the reply door, so REST and MCP share it, for a signed-in requester's own reply after the shape, body and identity checks; staff and copy recipients are not charged it, a reply refused by the shape, body or identity checks is not charged, and a reply the service refuses after the charge, such as one to a Closed ticket (409 `ticket_closed`) or past the reopen window, is not stored but keeps its unit), `guest-refusal` 20 an hour per ticket, `on-behalf` 40 an hour per staff member (also spent by a staff follow-up that mails a guest address), `cc-mail` 10, `cc-mail-staff` 10 and `cc-reply` 20 an hour per copy row, `template-test` 5 per 10 minutes, `guest-resend` and `password-reset` 1 per 5 minutes, and the OAuth endpoints' own figures. The requester and guest copy add budgets (`cc-add`, `cc-target`, `cc-add-guest`) and the guest upload budget read their figure from a setting on each use (`TakeWithLimit`). The staff copy add budget, `cc-add-staff`, is a constant, 60 an hour per staff member (`ticket.CCStaffAddsPerHour`), passed the same way. (src: backend/internal/domain/ticket/cc_service.go#CCStaffAddsPerHour) (src: backend/internal/server/server.go#New) (src: backend/internal/server/connections.go#Server.buildOAuthLimiters) (src: backend/internal/server/cc_mail.go#ccMailPerHour) (src: backend/internal/server/cc_mail.go#guestReplyPerHour) (src: backend/internal/server/handler_tickets.go#onBehalfMailPerHour) (src: backend/internal/server/doors.go#Server.chargeGuestFollowUp) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (test: backend/internal/server/handler_guest_reply_budget_test.go#TestGuestReply_OwnLinkIsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_IsBudgetedPerTicket) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestRequesterReply_RefusedIsNotCharged) (test: backend/internal/server/handler_requester_reply_budget_test.go#TestMCPAddReply_RequesterSharesTheRESTBudget)

`AUTH_RATE_LIMIT_PER_MINUTE` of 0 turns the `auth` limiter off, and a negative value is refused when the configuration loads, because a negative figure used to read as off by accident. `OAUTH_RATE_LIMIT_PER_MINUTE` is refused when negative in the same way. (src: backend/internal/config/config.go#Load) (test: backend/internal/config/config_test.go#TestLoad_AuthRateLimitPerMinuteRefusesNegative)

Three limits are kept outside this table. The first is on the user row, and the other two are in memory and do not survive a restart:

- The MFA attempt count is not in this table. It is on the user row (`mfa_failed_attempts`, `mfa_locked_until`). Each code entered takes one attempt before the code is checked, and a correct code clears the count. Five attempts may be checked (`MFAMaxFailedAttempts`). The fifth sets a lock of a fixed 15 minutes (`MFALockDuration`), and any attempt during the lock, a correct code included, is refused with `429` and a `Retry-After` of the full 15 minutes. Attempts during the lock do not move its end. The first attempt after the lock ends starts the count again at one. The lock length is a constant, not a setting. An accepted code clears the count and the lock (`AcceptTOTPStep`), and so does an administrator's Reset MFA and the console's `reset-factors` (`ClearFactors` also clears them with the secret it removes, S-34, because a kept lock would refuse the re-enrolment the reset exists for). (src: backend/queries/users.sql:860) (src: backend/queries/users.sql:760) (test: backend/internal/database/userstore/factors_test.go#TestClearFactors) (src: backend/internal/domain/user/service.go#Service.ClaimMFAAttempt) (src: backend/internal/domain/user/service.go#MFALockDuration) (src: backend/queries/users.sql:883) (test: backend/internal/database/userstore/mfa_claim_test.go#TestClaimMFAAttempt_TheLockExpiresAndDoesNotSlideAway)
- The sign-in tarpit delays an over-budget key and never refuses it. Its queue of waiting callers lives in the process. (src: backend/internal/ratelimit/tarpit.go#Limiter.Tarpit) (src: backend/internal/server/respond.go#Server.tarpitIfExceeded)
- The attachment reputation lookup's budget against third-party services (daily caps for VirusTotal and MetaDefender, a per-minute cap for VirusTotal, and per-hour caps for PolySwarm and CIRCL) is a courtesy cap on outbound lookups, not a limit on clients. (src: backend/internal/reputation/budget.go#Budget)

> [!question] DESIGN's "Rate limits (#621)" section calls the MFA lock "its own escalating lock", and a comment on `Server.loginLimiter` in `backend/internal/server/server.go` says "a lock of its own with an escalating time". The code locks for a fixed 15 minutes (`MFALockDuration`) and nothing lengthens a later lock. Which is meant? This note states what the code does.

## Consequences

- Limits survive a restart, and every replica shares one count.
- Each attempt is one database write, including refused ones. A refused request also counts.
- A server built without the store refuses every request through a limiter that is on, rather than falling back to memory. `cmd/server` always passes the store. (src: backend/internal/server/server.go#WithRateLimitStore) (src: backend/internal/server/server.go#unconfiguredRateStore)
- The table holds about one row per key used in the last window. A sweep deletes expired rows in batches. (spec: DESIGN.md, section "Rate limits (#621)")

> [!question] No test pins the charged-then-refused case. `TestRequesterReply_RefusedIsNotCharged` covers the blank, oversize, NUL and internal-note refusals, not a reply to a Closed ticket that the service refuses after the charge.

> [!question] DESIGN's "Rate limits (#621)" section says "every rate limit counts in the database", and its "Not here" paragraph lists the three items above (one on the user row, two in memory). The Decision keeps the first sentence for client limits and cites the second. The owner should say whether the outbound reputation budget is a rate limit, so that the sentence can be made exact.

## Since then

Two changes sit beside the limits, and neither changes the rules above.

- The sign-in password budget is per typed email address (the limiter key is a hash of it), and it has an audit trail. When a failed password is the attempt that spends that address's window (`Taken.Reached`) and the address belongs to an account, the server writes a `login_throttled` entry on that account, recording the count and the window length. The write runs off the response path (`writeAuditInBackground`), so the attempt that spends the window answers as fast as one for an address with no account. A failed sign-in is logged with its reason (`invalid_credentials` or `locked`), without the typed address or the limiter key. (#732) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/ratelimit/ratelimit.go#Taken) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLoginThrottle_AuditsOnceWhenTheBudgetIsSpent)
- The MFA budget and the TOTP replay rule interact. A right code whose time step is at or before the last step the account accepted is refused, and the refusal spends an attempt, because `ClaimMFAAttempt` runs before the code is checked (#728). A correct code that is accepted clears the count in the same statement that records its step. (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/queries/users.sql:860) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce) (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce)

## Alternatives rejected

1. In-memory counters. Rejected because a restart clears them and N replicas multiply them. (spec: DESIGN.md, section "Rate limits (#621)")
2. One window shared by every key. Rejected because one window was cleared for all keys at once, which DESIGN calls the old behaviour. (spec: DESIGN.md, section "Rate limits (#621)")
3. A per-address limit on `GET /auth/oidc/login`. Rejected because every OIDC user signs in through that route, and behind a NAT or a proxy without `TRUSTED_PROXIES` a per-address limit would refuse an organisation's ordinary sign-ins. DESIGN bounds the pre-login rows instead. (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
4. Per-key or per-connection budgets for machine credentials. Rejected in DESIGN: the machine budget is one bucket for the account. (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")

## Code that enforces it

- `Limiter.Take`, `Limiter.TakeWithLimit`, `Limiter.Allow` and `Limiter.AllowOnce`: the attempt, the refusal and the once-per-row charge. `AllowOnce` reads a marker, takes, then writes the marker, so it is not one statement: a retry can charge a row twice, and it never lets a row through uncounted. (src: backend/internal/ratelimit/ratelimit.go#Limiter.Take) (src: backend/internal/ratelimit/ratelimit.go#Limiter.TakeWithLimit) (src: backend/internal/ratelimit/ratelimit.go#Limiter.Allow) (src: backend/internal/ratelimit/ratelimit.go#Limiter.AllowOnce)
- `TakeRateLimit`: the one statement. (src: backend/queries/rate_limit.sql:1)
- `ActorLimit` and `actorBucket`: the two per-account buckets. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/actorlimit.go#actorBucket)
- `ClientAddress`: the address the limiter counts by. (src: backend/internal/middleware/ratelimit.go#ClientAddress)
- `allowOrRefuse` and `allowQuietly`: the two fail-closed helpers. (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/respond.go#allowQuietly)
- `oauthAllow`: the token and revoke answer (`500 server_error` or `429 temporarily_unavailable`). Register and authorize answer their own way (above). (src: backend/internal/server/connections.go#oauthAllow)
- `Server.tarpitIfExceeded`: the one fail-open path, for the delay only. (src: backend/internal/server/respond.go#Server.tarpitIfExceeded)
- `Server.resetLoginLimit`: clears the key's budget after a correct password. A failure is logged and does not fail the sign-in. (src: backend/internal/server/respond.go#Server.resetLoginLimit)
- `unconfiguredRateStore`: the store of a server built without one, which refuses. (src: backend/internal/server/server.go#unconfiguredRateStore)

## Tests that pin it

- (test: backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit): four limiters over one database, 25 goroutines each, one key and a limit of 5: exactly 5 are allowed.
- (test: backend/internal/database/ratelimitstore/store_test.go#TestAnExpiredWindowIsReplacedNotAdded): an expired window is replaced, not added to.
- (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed): a counter that cannot be used refuses, and the route answers `500`.
- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_TwoBucketsPerAccount): the session and machine buckets are separate.
- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_ReadsAreNeverCounted): reads are not counted.
- (test: backend/internal/middleware/actorlimit_test.go#TestActorLimit_StoreFailureIs500): a store failure answers `500`.
- (test: backend/internal/ratelimit/tarpit_test.go#TestTarpit_SlowsACallerAndNeverQueuesOneForLong): the tarpit slows a caller and never refuses it.

## Do not "fix"

- Do not move a limit back to process memory, even for speed. A restart and a second replica both reset it.
- Do not let a limit fail open when its count cannot be read. A database fault must refuse, because the limits guard mail to strangers and password guesses. The sign-in tarpit's skipped delay is the one recorded exception: a wrong guess that follows must still be counted through `allowOrRefuse`, which refuses when its counter fails. Do not add another exception.
- Do not merge the session and machine buckets. A leaked key could then spend the budget its owner needs to revoke it.
- Do not add a per-address limit on `GET /auth/oidc/login`. DESIGN explains why it refuses ordinary sign-ins.

## What would reverse it

A decision that a limit may be lost on restart or may differ per replica, for example to remove a database round trip from every attempt. That is a change to DESIGN's C-05 and #621 rules and needs a new ADR that states the exposure.

## Sources

- (spec: DESIGN.md, section "Rate limits (#621)")
- (spec: DESIGN.md, section "Rate limits and client addresses (C-05)")
- (src: backend/queries/rate_limit.sql:1)
- (src: backend/internal/ratelimit/ratelimit.go#Limiter.Take)
- (src: backend/internal/middleware/actorlimit.go#ActorLimit)
- (test: backend/internal/database/ratelimitstore/store_test.go#TestConcurrentAttemptsCannotBothPassTheLimit)
- (test: backend/internal/server/handler_ratelimit_durable_test.go#TestRateLimits_FailClosedWhenTheCounterCannotBeUsed)
- Introducing commit 7e940847 (2026-11-11), cited for the date only.
