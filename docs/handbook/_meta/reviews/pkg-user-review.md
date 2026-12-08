---
title: "Review: pkg-user"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-user

Accuracy review of [[pkg-user]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (security: passwords, the second factor, the last-administrator guard).

## Summary verdict

**FAIL.**

Zero-tolerance note with two wrong statements, both inside question callouts. The first says the second-factor lock is checked by `CheckMFALock`. That method is deprecated, is called by nothing but tests, and is the race the code replaced; the control is `ClaimMFAAttempt`, which spends an attempt BEFORE the code is checked. A rebuilder following the note builds the racy version. The second says neither the code nor DESIGN.md gives the reason for the 72-byte limit; both do. The constants and rules 1 to 7 and 9 are right. Nothing in the note describes the unmerged MFA work.

Counts: 19 claims checked, 2 wrong, 1 imprecise, 1 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `user.go`, `service.go` (the constants, `SetRole`, `refusalFor`, `CheckNewPassword`, `ValidatePassword`, `ClaimMFAAttempt`, `CheckMFALock`) in `backend/internal/domain/user`; `backend/queries/users.sql` (`ClaimMFAAttempt`); `docs/DESIGN.md` sections "Local Auth (Default)" and "Rate limits (#621)". `go list` for the imports.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Three roles; `Role.Valid` accepts only those | key table, rule 4 | TRUE | `r == RoleAdmin \|\| r == RoleStaff \|\| r == RoleUser` | none |
| 2 | `MinPasswordLength` 8, `MaxPasswordLength` 72 | key table | TRUE | constants at `service.go` lines 1660 and 1668 | none |
| 3 | `ProductionBcryptCost` is 12 | key table, rule 7 | TRUE | `const ProductionBcryptCost = 12` | none |
| 4 | `MFAMaxFailedAttempts` 5, `MFALockDuration` 15 minutes | key table | TRUE | lines 1648 and 1649 | none |
| 5 | Rule 1: `ValidatePassword` counts bytes | Rules | TRUE | `len(plain)` against both limits | none |
| 6 | Rule 2: `CheckNewPassword` refuses a blank password with `ErrValidation`, then applies `ValidatePassword` | Rules | TRUE | body of `CheckNewPassword`; the length error is wrapped in `ErrValidation` too | none |
| 7 | Rule 3: local sign-in is allowed when SAML is off or the role is `admin` | Rules | TRUE | `!samlEnabled \|\| role == RoleAdmin`. The function's comment covers more than a password: "by any means other than SAML, a password or OIDC" | none |
| 8 | Rule 5: `refusalFor` returns `ErrNotFound` for a deleted account, `ErrServiceAccount` for a service account, else `ErrLastAdmin` | Rules | TRUE | body of `refusalFor` | none |
| 9 | Rule 6: `SetRole` changes the role and deletes the keys the new role may not hold, in one statement; all of them for a requester | Rules | TRUE | `SetRoleUnlessLastAdmin(ctx, id, role, keep, actorID)` with `keep` from the ceiling; comment on `SetRole` | none |
| 10 | Edge case 3: a change to the same role is a no-op that ends no keys | Edge cases | TRUE | on the not-applied path: `if u, err := s.store.GetByIDAdmin(ctx, id); err == nil && u.DeletedAt == nil && u.Role == role { return nil }` | none |
| 11 | Rule 8: five failed TOTP codes lock the second-factor checks for 15 minutes | Rules | TRUE | true as an outline. Exactly: the fifth attempt is still allowed to verify and sets the lock; the sixth and later are refused (`attempts > MFAMaxFailedAttempts`). The lock does not move while it holds, and it clears itself when it expires | none |
| 12 | Rule 8 callout: "The lock is checked by `CheckMFALock`" | Rules | WRONG | `CheckMFALock` carries a `Deprecated:` comment: "racy when used as a gate ... see ClaimMFAAttempt, which is what the handlers use ... it has no callers outside tests". The control is `ClaimMFAAttempt`: one `UPDATE` that counts the attempt and sets the lock, called before the code is checked, so a correct code also costs an attempt and success clears the counter. The comment gives the measured failure of the old order: forty parallel wrong codes, thirty-six verified, limit five. `ClaimMFAAttempt` is not named anywhere in the note | see fix 1 |
| 13 | Rule 8 callout: the count is on the user row "as the field comment in `config` says" | Rules | UNVERIFIABLE | the count is on the user row (`mfa_failed_attempts`, `mfa_locked_until` in `queries/users.sql`). No field comment in `internal/config` was found that says so; the reference could not be matched to a line | cite the query instead |
| 14 | Open question 2: whether bcrypt's 72-byte input is the reason "is not stated in code or DESIGN.md" | Open questions | WRONG | the comment on `MaxPasswordLength`: "in BYTES, not characters: bcrypt reads at most 72 bytes and bcrypt.GenerateFromPassword refuses anything longer". DESIGN.md, section "Local Auth (Default)": "The upper bound is bcrypt's: it reads only the first 72 bytes and refuses to hash more." | see fix 2 |
| 15 | Edge cases 1 and 2: "No test pins edges 1 and 2 by name in this note" | Edge cases | IMPRECISE | `service_test.go` (about line 919) requires `MaxPasswordLength == 72` and that bcrypt accepts 72 bytes and refuses 73; `hash_password_test.go` hashes `MaxPasswordLength+1` bytes and expects the refusal | cite those tests by name |
| 16 | The package has 20 test files | Tests | TRUE | `ls *_test.go`: 20 | none |
| 17 | The service is about 1,800 lines | Open questions | TRUE | `service.go`: 1,824 lines | none |
| 18 | Imports: `audit`, `pgconn`, `totp`, `bcrypt`, `idna`, `uuid` | Imports | TRUE | `go list` | none |
| 19 | `compareAgainstDummyHash` runs a bcrypt comparison against a fixed hash | Security notes | TRUE | symbol exists; DESIGN.md "Local Auth (Default)" describes the equal-cost refusal. Callers not traced, as the note says | none |

## Gaps a rebuilder would have to guess

- `ClaimMFAAttempt` and `ErrMFALocked` are missing from the key table. They are the second-factor throttle.
- DESIGN.md and the code disagree on the shape of the lock, and the note has no callout for it. DESIGN.md, section "Rate limits (#621)", says the MFA failed-attempt count is on the user row "with its own escalating lock". The code has a fixed lock: `MFALockDuration` is a constant 15 minutes, and the `ClaimMFAAttempt` statement in `backend/queries/users.sql` keeps the deadline where it is while the lock holds and starts the count again at one when it expires. Nothing escalates. Per the conventions the note should state the code, cite both, and add a question callout.
- `NewService` takes a required key-ceiling function (it refuses nil); the note lists only the options.
- Rule 3 says "local password". `MaySignInWithoutSAML` also governs OIDC sign-in.
- `ErrPasswordTooShort` and `ErrPasswordTooLong` are bare errors on purpose (the signup page shows them as they are); `Create`, `SetPassword` and `AdminSetPassword` wrap them in `ErrValidation`.
- The federated upsert paths, account linking and the passkey functions are not covered; the note says so. `ValidateEmail`'s rules (ASCII only, no display name, no quoted local part, lower-cased) are not stated and other notes depend on them.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

Rule 8 cites the two constants, which support the numbers but not the mechanism. The mechanism is in `Service.ClaimMFAAttempt`.

## Open questions in the note

The first (coverage) is real. The second is not a real question: both sources answer it (claim 14).

## Required fixes

1. Rule 8 callout (claim 12).

Old:

````text
> [!question] Rule 8: the failed-attempt count is kept on the user row, as the field comment in `config` says. The lock is checked by `CheckMFALock`; the test for the lock was not read.
````

New:

````text
The count and the lock are on the user row (`mfa_failed_attempts`, `mfa_locked_until`). The gate is `Service.ClaimMFAAttempt`: one `UPDATE` that spends an attempt and sets the lock, called BEFORE the code is checked, so concurrent guesses cannot all pass a read of "not locked". A correct code also spends an attempt, and success clears the counter. The fifth attempt may still verify and sets the lock; later ones get `ErrMFALocked` until the lock expires on its own. `CheckMFALock` is deprecated, racy as a gate, and called only by tests; do not rebuild on it.
````

2. Open questions, second callout (claim 14).

Old:

````text
> [!question] Rule 1 uses `len`, so the limits are in bytes. The error text says "at most 72 bytes". Whether the stored hash limit (bcrypt's 72-byte input) is the reason is not stated in code or DESIGN.md.
````

New:

````text
Rule 1 uses `len`, so the limits are in bytes. The upper limit is bcrypt's: it reads at most 72 bytes and `bcrypt.GenerateFromPassword` refuses more (the comment on `MaxPasswordLength`; DESIGN.md, section "Local Auth (Default)"). Sign-in applies no maximum.
````

## What could not be checked

No test was run. `VerifyPasswordForSignIn`, the rehash path, the federated upserts, `StrandedAdmins` and the passkey functions were not read. Rule 9 was checked only as far as the symbol and its doc sentence.
