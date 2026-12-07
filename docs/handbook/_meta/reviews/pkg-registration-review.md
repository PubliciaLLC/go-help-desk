---
title: "Review: pkg-registration"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-registration

Accuracy review of [[pkg-registration]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**FAIL.**

The order of `Register` and `Verify` is right, and the security notes hold. Three defects in 23 sampled claims put the note over the 10% line. Rule 5 says the domain match is case-insensitive; the function lower-cases only the allowed entry, and the test the rule cites pins `false` for an upper-case address. Rule 14 leaves out two of the four cases in which nothing is mailed, and the note never says where the link token is made. Edge case 5 says no test pins the expiry branch of `Verify`; `TestVerify` does.

Counts: 23 claims checked, 1 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `backend/internal/domain/registration/registration.go`, `service.go`, `service_test.go` (bodies of `TestIsEmailDomainAllowed`, `TestVerify`), `backend/internal/domain/user/user.go` (`ValidateEmail`), `backend/cmd/server/main.go`, `backend/internal/server/handler_signup.go`, `notify/outbox.go`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `tokenTTL` is 24 hours | key table, rule 4 | TRUE | `const tokenTTL = 24 * time.Hour` | none |
| 2 | `Store` has `Upsert`, `GetByToken`, `GetByTokenHash`, `SetTokenHash`, `GetByID`, `Delete` | key table | TRUE | six methods, as listed | none |
| 3 | `Service` holds the store, the user creator, the mailer, the dispatcher and the base URL | key table | TRUE | struct fields `store`, `users`, `mailer`, `queue`, `baseURL` | none |
| 4 | Rule 1: `ValidateEmail` runs before any store call; an invalid address is `ErrInvalidEmail` | Rules | TRUE | first statement of `Register` | none |
| 5 | Rule 2: the stored address is the one `ValidateEmail` returns | Rules | TRUE | `email, err := user.ValidateEmail(email)`; `ValidateEmail` returns `strings.ToLower(addr.Address)` | none |
| 6 | Rule 3: no allowed domains and open registration off is `ErrOpenRegistrationRequired`; a list with no match is `ErrDomainNotAllowed` | Rules | TRUE | `if len(allowedDomains) == 0 { return ErrOpenRegistrationRequired }; return ErrDomainNotAllowed` | none |
| 7 | Rule 4: the pending row has a new UUID, an expiry 24 hours ahead and the creation time | Rules | TRUE | `PendingRegistration{ID: uuid.New(), ExpiresAt: now.Add(tokenTTL), CreatedAt: now}` | none |
| 8 | Rule 5: with a list, the domain matches one entry, "compared case-insensitively after trimming" | Rules | IMPRECISE | `isEmailDomainAllowed` trims and lower-cases the ALLOWED entry only: `strings.ToLower(strings.TrimSpace(d)) == domain`. The address's domain is compared as given. `TestIsEmailDomainAllowed`, which the rule cites, has the case `{"case insensitive allowed", "a@EXAMPLE.COM", []string{"example.com"}, false, false}`: an upper-case address does NOT match. `Register` is unaffected only because `ValidateEmail` has already lower-cased the address | see fix 1 |
| 9 | Rule 6: `Register` queues `EventRegistrationVerify` carrying the pending ID and sends no mail | Rules | TRUE | payload `{"pending_id": stored.ID.String()}`; the ID is the stored row's, which `Upsert` returns | none |
| 10 | Rule 7: `ErrAlreadyRegistered` is returned after the row is stored and the event queued | Rules | TRUE | `if taken { return ErrAlreadyRegistered }` is the last statement | none |
| 11 | Rule 8: `Verify` refuses an expired row before it reads the name or the password | Rules | TRUE | expiry check follows `find` directly | none |
| 12 | Rule 9: a blank name is `ErrDisplayNameRequired`; then `user.ValidatePassword` | Rules | TRUE | in that order | none |
| 13 | Rule 10: the user is created with `RoleUser` and the stored address | Rules | TRUE | `user.CreateUserInput{Email: pr.Email, Role: user.RoleUser, ...}` | none |
| 14 | Rule 11: a taken email at creation is `ErrAlreadyRegistered` | Rules | TRUE | `errors.Is(err, user.ErrEmailTaken)` | none |
| 15 | Rule 12: the delete error is discarded with `_ = err` | Rules | TRUE | as written | none |
| 16 | Rule 13: a UUID token is looked up with `GetByToken`; any other is lower-cased, hashed and looked up with `GetByTokenHash` | Rules | TRUE | `find` | none |
| 17 | Rule 14: `SendVerification` does nothing when the row is not found or has expired | Rules | IMPRECISE | true, and incomplete. It also returns nil and mails nothing when the address already has an account (`EmailIsTaken`), and when `SetTokenHash` reports that no live row was updated. Between those checks it makes the token: `auth.GenerateToken()`, stores only the hash with `SetTokenHash`, and mails the raw token. A mail failure is returned so the worker retries, and the retry makes a new token. None of that is in the note | see fix 2 |
| 18 | Rule 15: `Lookup` refuses an expired token and an address that now has an account | Rules | TRUE | `ErrTokenExpired`, then `ErrAlreadyRegistered` | none |
| 19 | Edge case 5: `Verify` on an expired row returns `ErrTokenExpired`; "No test pins this" | Edge cases | WRONG | `TestVerify` has the subtest "token expired": a row with `ExpiresAt` one hour ago, and `errors.Is(err, ErrTokenExpired)` is required | see fix 3 |
| 20 | Edge case 4: a queue refusal is returned | Edge cases | TRUE | `TestRegister_QueueFailureIsReturned` exists; the code wraps the dispatch error | none |
| 21 | `cmd/server/main.go` builds the service in `run` and wires `SendVerification` into `notify.NewVerificationDispatcher` | Who calls it | TRUE | `main.go` lines 383 and 560, both in `run` | none |
| 22 | `notify/outbox.go` refers to `SendVerification` in a comment only | Who calls it | TRUE | `outbox.go` line 416 is a comment | none |
| 23 | The link token is stored as a hash; the legacy UUID is read only for rows with no hash | Security notes | TRUE | `Store.GetByToken` comment: "only while it has no hash"; `PendingRegistration.TokenHash` comment | none |

## Gaps a rebuilder would have to guess

- Where and when the token is made (see claim 17). A rebuilder would guess that `Register` makes it. It does not: the row has no token until the mail is sent.
- `ErrPasswordTooShort` and `ErrPasswordTooLong` (aliases of the `user` errors) are returned by `Verify` and are not in the list of refusals.
- `Upsert` semantics: a second signup for one address replaces the pending row. The note says "stores" only. The exact rule is the store's and should be linked.
- The signup handlers are `internal/server/handler_signup.go` lines 67, 119 and 190. The note says the handler bodies were not read; the file name at least can be given.

## Diagram check

The sequence diagram matches `Register`, `SendVerification` and `Verify`. It shows `SendVerification` as a single arrow; it would be complete with one more step, "make token, store hash, mail raw token".

## Citations and uncited statements

Rule 5 cites a test that pins the opposite of the sentence for one case (claim 8). The other sampled citations support their sentences.

## Open questions in the note

The first open question (test bodies not read) is real, and edge case 5 is the result. The second (the discarded delete error) is real; the code comment calls it "Non-fatal: stale pending rows are harmless".

## Required fixes

1. Rule 5 (claim 8).

Old:

````text
with a non-empty list it allows only an address whose domain matches one entry, compared case-insensitively after trimming.
````

New:

````text
with a non-empty list it allows only an address whose domain equals one entry after the entry is trimmed and lower-cased. The address's own domain is not lower-cased here (the cited test pins `a@EXAMPLE.COM` against `example.com` as not allowed); `Register` passes an address that `user.ValidateEmail` has already lower-cased.
````

2. Rule 14 (claim 17).

Old:

````text
14. `SendVerification` does nothing (returns nil) when the pending row is not found or has expired.
````

New:

````text
14. `SendVerification` mails nothing and returns nil in four cases: the pending row is not found; it has expired; the address now has an account; `SetTokenHash` reports that no live row was updated. Otherwise it makes the link token with `auth.GenerateToken`, stores only its hash with `SetTokenHash` (which replaces any earlier link), and mails the raw token to the address on the row. A mail error is returned so the worker retries, and the retry makes a new token.
````

3. Edge case 5 and its callout (claim 19).

Old:

````text
5. A verification for a row whose token is expired: `Verify` returns `ErrTokenExpired`. No test pins this in the names read.
````

New:

````text
5. A verification for a row whose token is expired: `Verify` returns `ErrTokenExpired`. Pinned by the "token expired" subtest of `TestVerify`. (Cite `backend/internal/domain/registration/service_test.go#TestVerify` as a test citation and delete the callout below.)
````

## What could not be checked

No test was run. The bodies of the other registration tests were not read. The HTTP answers (202 for both outcomes of `Register`) are the handler's and were not traced.
