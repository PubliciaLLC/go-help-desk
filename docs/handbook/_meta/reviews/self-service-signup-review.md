---
title: Self-service signup review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Self-service signup review

Accuracy review of [[self-service-signup]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (authentication and identity): all 25 numbered rules and all 6 edge cases were traced to the code. No Go test was run this round. The migrations the note names were read as files; no scratch database was needed. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 39 claims checked (25 rules, 6 edge cases, 4 route rows, 4 open questions): 37 true, 0 wrong, 2 imprecise, 0 unverifiable.

Every numbered rule is true. The writer's riskiest claims hold: rule 6 (the same work for a taken and a free address), rule 7 (the upsert clears both token columns) and rules 10 and 12 (the send-time checks and the `SetTokenHash` guard). The one material imprecision is the "until 2027-01-31" statement about legacy links, which appears in Concepts, in the security notes and in open question 4.

## Claims table

Paths are under `backend/internal/` unless shown in full.

### Rules

| # | Verdict | Evidence |
|---|---|---|
| 1 | TRUE | `server/handler_signup.go#Server.handleSignup`: the setting, then `allowOrRefuse`, then `decodeJSON` |
| 2 | TRUE | `Server.handleSignupStatus`: `open_registration` is the setting and not `restricted` |
| 3 | TRUE | key `"signup:" + ClientAddr`; `s.loginLimiter = ratelimit.New(s.rateStore, "auth", cfg.AuthRateLimitPerMinute, time.Minute)`; `AUTH_RATE_LIMIT_PER_MINUTE` default 10; `tooManyAttempts` sets `Retry-After` and answers `429 rate_limited`; both verify routes use `"verify-email:"` |
| 4 | TRUE | `domain/registration/service.go#Service.Register` validates first; `ErrInvalidEmail` is `400 bad_request` in `handleError` |
| 5 | TRUE | `isEmailDomainAllowed`: an empty list returns `openReg`; both refusals answer `422 domain_not_allowed` |
| 6 | TRUE | `Register` calls `EmailIsTaken`, `Upsert` and `Dispatch` for every address, and returns `ErrAlreadyRegistered` only afterwards; the handler answers `signupAccepted` for both |
| 7 | TRUE | `queries/pending_registrations.sql` line 1: `ON CONFLICT (lower(email)) DO UPDATE SET token = NULL, token_hash = NULL, expires_at, created_at`; `id` is not in the update |
| 8 | TRUE | `tokenTTL = 24 * time.Hour` |
| 9 | TRUE | the event payload is `pending_id` only |
| 10 | TRUE | `Service.SendVerification`: gone, expired or taken returns nil with no mail; `EmailIsTaken` counts deleted accounts |
| 11 | TRUE | `domain/auth/apikey.go#GenerateToken`: 32 bytes of `crypto/rand`, hex; `HashToken` is hex SHA-256 |
| 12 | TRUE | line 18: `UPDATE ... SET token_hash = $2 WHERE id = $1 AND expires_at > now()`; a zero row count sends nothing |
| 13 | TRUE | `Service.find` lower-cases before hashing |
| 14 | TRUE | line 28: `WHERE token = $1 AND token_hash IS NULL` |
| 15 | TRUE | `validLinkToken`, called before the service in both handlers |
| 16 | TRUE | `Server.handleLookupVerification` returns `{"email": ...}`; `Lookup` deletes nothing |
| 17 | TRUE | `Service.Verify`: find, expiry, name, password, then create; the handler maps the three `400` codes |
| 18 | TRUE | `s.users.Create` with `RoleUser`; the delete error is discarded |
| 19 | TRUE | `ErrEmailTaken` becomes `ErrAlreadyRegistered`, a verdict, answered `422 token_invalid` |
| 20 | TRUE | `isVerificationVerdict` lists three errors; anything else goes to `handleError` |
| 21 | TRUE | `ProvedAt: now`; `PendingDeadline(now, true)` when a step is owed |
| 22 | TRUE | the three keys, status `200` |
| 23 | TRUE | the only non-test caller of `DeletePendingRegistration` is the store's `Delete`, called from `Verify` |
| 24 | TRUE | `Verify` takes no domain list |
| 25 | TRUE | both fields are `json.RawMessage` and never read |

### Edge cases

| # | Verdict | Evidence |
|---|---|---|
| 1 to 4 | TRUE | rules 6, 10, 9 and 17 |
| 5 | TRUE | the mail goes to `pr.Email` read at send time. The sentence is hard to follow: say "The mail goes to the address stored on the row, read when it is sent" |
| 6 | TRUE | rule 23 |

### Other claims

| Item | Verdict | Evidence |
|---|---|---|
| Four route rows | TRUE | `routes.go` lines 47 to 50; `RouteCaps` gives `AuthSignUp` to the signup POST and `AuthSignIn` to the other three; operation ids exist |
| Migrations paragraph | TRUE | `000032` and `000033` drop NOT NULL and set the columns NULL; `000073` adds `token_hash`, the partial unique index, and makes `token` nullable with no default |
| "Legacy link ... still works until 2027-01-31" (Concepts, security notes) | IMPRECISE (material) | No code enforces that date. `DELETE AFTER 2027-01-31` is a comment telling a developer when the legacy lookup and the column may be removed. At run time a legacy link works exactly as long as its row's `expires_at` allows, which is 24 hours from the signup, and only while no later signup has cleared it |
| Open question 4 | IMPRECISE | same point: nothing "stops accepting" legacy links on a date; the question should be when the lookup is to be deleted |
| Open questions 1 to 3 | real | the "swept after expiry" comment exists and there is no sweep; `ValidatePassword` uses `len`; `Verify` takes no domain list |

## Gap list

1. `validLinkToken` accepts every form `uuid.Parse` accepts (braces, `urn:uuid:`, 32 hex digits without hyphens), not only the canonical one.
2. An unknown token sent with a blank name answers `422 token_invalid`, not `400`: the lookup comes first. The note's order in rule 17 implies it but does not say it.
3. The signup's success body is `{"message": "Check your email to complete registration."}`.
4. A repeat signup also resets `created_at`.
5. The domain match at signup compares the lower-cased, trimmed list entry with the address's domain as `ValidateEmail` returned it. It does not use the IDNA conversion that `user.IsEmailDomainAllowed` uses for OIDC.
6. Verify creates the account with `Create`, which does not release a deleted account's address; that is why a deleted holder makes the link dead (rule 19, edge case 2).
7. The limiter refusal's code is `rate_limited`.

## Diagram check

The state diagram matches the code. "Linked to Dead" also applies to the lookup route, which answers the same verdict.

## Required fixes

1. Concepts, "Legacy link": old text "It still works until 2027-01-31 (the code's own deadline comment)." New text: "It works until its own 24-hour expiry. The code marks the legacy lookup and the `token` column for removal after 2027-01-31."
2. Security notes, "Token at rest": same correction.
3. Open question 4: ask which release removes the lookup and the column, not when links stop.
4. Edge case 5: reword as above.

## What I could not check

No test was run. The outbox dispatcher (`server/notify/outbox.go#VerificationDispatcher.Dispatch`) was not read; rule 9's second sentence rests on `Register` queueing an event and on `SendVerification` being the only sender.
