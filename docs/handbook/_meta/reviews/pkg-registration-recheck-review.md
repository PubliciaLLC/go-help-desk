---
title: "Review: pkg-registration (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-registration (recheck)

Second-pass accuracy review of [[pkg-registration]] at the pinned commit, after the fixes for the first review ([[pkg-registration-review]]). Reviewer: Fable. Its token and enumeration claims were held to zero tolerance.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. The three first-round fixes are applied and true, and the fixer's new text on the upsert (rule 4) matches the SQL line by line. Two statements are IMPRECISE: rule 6 writes the event name with a space where the code has a dot, and the Tests section still says `TestVerify` and `TestRegister_StopsWhenTheAddressAlreadyHasAnAccount` "were not read" while edge cases 5 and 2 now cite them.

Counts: 24 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run. Files opened: `registration.go`, `service.go`, `service_test.go` (test and subtest names), `queries/pending_registrations.sql`, `registrationstore` (the `Upsert` call), `notification/notification.go`, `server/handler_signup.go`, `cmd/server/main.go`, `server/notify/outbox.go`.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Rule 5: only the allowed entry is trimmed and lower-cased | yes | `strings.ToLower(strings.TrimSpace(d)) == domain`; `domain` is `parts[1]` as given |
| 2 | Rule 14: the four silent cases and where the token is made | yes | `SendVerification`: not found, expired, `EmailIsTaken`, `SetTokenHash` false; then `auth.GenerateToken`, `SetTokenHash`, mail the raw token; a mail error is returned |
| 3 | Edge 5: `TestVerify` pins the expiry | yes | subtest "token expired" at `service_test.go` line 257 |

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | An existing pending row is matched on `lower(email)` (rule 4, added text) | TRUE | `ON CONFLICT (lower(email)) DO UPDATE`, `pending_registrations.sql` line 11 | none |
| 2 | The row keeps its ID (rule 4, added text) | TRUE | the `SET` list has no `id`; `Register` queues `stored.ID`, the returned row's | none |
| 3 | It takes the new expiry and creation time (rule 4, added text) | TRUE | `expires_at = EXCLUDED.expires_at, created_at = EXCLUDED.created_at` | none |
| 4 | Both token columns are cleared, so an earlier link stops at once (rule 4, added text) | TRUE | `token = NULL, token_hash = NULL`; both lookups need one of them | none |
| 5 | The citation `pending_registrations.sql:9` supports rule 4 | TRUE | line 9 is the `INSERT`; the conflict clause is lines 11 to 15 | none |
| 6 | The store's `Upsert` runs that query | TRUE | `registrationstore`: `s.q.UpsertPendingRegistration` | none |
| 7 | No allowed list and open registration on allows every address (rule 5) | TRUE | `if len(allowed) == 0 { return openReg }` | none |
| 8 | "`Register` queues a `registration verify` event" (rule 6) | IMPRECISE | the event type is `registration.verify` (`notification.EventRegistrationVerify`). The Events section names the constant correctly | see fix 1 |
| 9 | The payload carries the pending ID (rule 6) | TRUE | `{"pending_id": stored.ID.String()}` | none |
| 10 | `ErrAlreadyRegistered` is returned after the store and the queue (rule 7) | TRUE | last statement of `Register`; `EmailIsTaken` is read before the store, the result used after the queue | none |
| 11 | `Verify`: expiry before name and password (rule 8) | TRUE | order in `Verify` | none |
| 12 | Blank name after trimming, then `user.ValidatePassword`, before creating (rule 9) | TRUE | order in `Verify` | none |
| 13 | `SetTokenHash` replaces any earlier link (rule 14) | TRUE | `UPDATE ... SET token_hash = $2 WHERE id = $1 AND expires_at > now()`; one hash column | none |
| 14 | A mail error is returned and the retry makes a new token (rule 14) | TRUE | error wrapped and returned; `GenerateToken` runs on each call | none |
| 15 | `Lookup`: `ErrTokenExpired`, then `ErrAlreadyRegistered` (rule 15) | TRUE | order in `Lookup`; subtest "expired wins over taken" | none |
| 16 | `find`: a UUID goes to `GetByToken`, anything else is lower-cased, hashed and goes to `GetByTokenHash` (rule 13) | TRUE | body | none |
| 17 | The legacy token is read only for a row with no hash (Security notes) | TRUE | `WHERE token = $1 AND token_hash IS NULL` | none |
| 18 | Edge 3 and 4 tests exist | TRUE | `TestRegister_ADeletedAccountStillOwnsItsAddress`, `TestRegister_QueueFailureIsReturned` | none |
| 19 | Edge 6 callout: a stale row's link fails with `ErrAlreadyRegistered` or `ErrTokenExpired` | TRUE | `Lookup` and `Verify` on a live row whose address is taken; expiry otherwise | none |
| 20 | Call sites at `handler_signup.go` lines 67, 119 and 190 (Who calls it) | TRUE | `Register`, `Lookup`, `Verify` at those lines | none |
| 21 | `notify.NewVerificationDispatcher(registrationSvc.SendVerification)` in `main.go` (Who calls it) | TRUE | line 560; `NewService` at line 383 | none |
| 22 | `outbox.go` names `SendVerification` in a comment only | TRUE | line 416 | none |
| 23 | Sequence diagram order: validate, domain rule, taken check, upsert, queue | TRUE | order in `Register` | none |
| 24 | "Other test names ... (`TestVerify`, ..., `TestRegister_StopsWhenTheAddressAlreadyHasAnAccount`, ...) were not read" (Tests) | IMPRECISE | edge case 5 now cites the "token expired" subtest of `TestVerify` as read, and edge case 2 cites `TestRegister_StopsWhenTheAddressAlreadyHasAnAccount`. The sentence also leaves out four tests that pin rules 13 and 14 | see fix 2 |

## Gaps

- Rules 13 and 14 cite no test. `TestLookup_ChoosesTheColumnByTheShapeOfTheToken` pins rule 13; `TestSendVerification`, `TestSendVerification_MailsARawTokenAndStoresItsHash` and `TestSendVerification_NoRowUpdatedSendsNothing` pin rule 14.
- `ErrPasswordTooShort` and `ErrPasswordTooLong` (aliases of the `user` errors, returned by `Verify`) are still not in the key table. First-round gap, not filled.
- Rule 14 carries the same citation twice.
- The Imports line names `auth.HashToken`; the package also calls `auth.GenerateToken`.

## Diagram check

The sequence diagram matches the code. The `SendVerification` arrow would be complete with "make token, store hash, mail raw token"; rule 14 now states it.

## Required fixes

1. Rule 6.

   Old text:

   ````text
   `Register` queues a `registration verify` event carrying the pending ID
   ````

   New text:

   ````text
   `Register` queues a `registration.verify` event (`notification.EventRegistrationVerify`) carrying the pending ID
   ````

2. Tests, last paragraph.

   Old text:

   ````text
   Other test names in `service_test.go` (`TestRegister`, `TestVerify`, `TestRegister_AcceptsAndNormalisesARealAddress`, `TestRegister_MailsTheStoredAddressNotTheRequestedOne`, `TestRegister_StopsWhenTheAddressAlreadyHasAnAccount`, `TestSendVerification`, `TestLookup`, `TestVerify_Require...`) were not read.
   ````

   New text:

   ````text
   `TestVerify` has the subtests "token not found", "token expired" and "happy path — user created"; the second pins edge case 5. Other tests in `service_test.go`, by name: `TestRegister`, `TestRegister_AcceptsAndNormalisesARealAddress`, `TestRegister_MailsTheStoredAddressNotTheRequestedOne`, `TestRegister_StopsWhenTheAddressAlreadyHasAnAccount`, `TestSendVerification`, `TestSendVerification_MailsARawTokenAndStoresItsHash`, `TestSendVerification_NoRowUpdatedSendsNothing`, `TestLookup`, `TestLookup_ChoosesTheColumnByTheShapeOfTheToken`, `TestVerify_RequiresADisplayName` and `TestVerify_TellsAFaultFromAVerdict`.
   ````

## Not checked

- No test was run. The HTTP answers of the signup handlers were not traced; the note says the same.
