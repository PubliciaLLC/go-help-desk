---
title: "Review: pkg-webauthn"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-webauthn

Accuracy review of [[pkg-webauthn]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (security: passkeys).

## Summary verdict

**FAIL.**

Zero-tolerance note with one wrong claim, in its first paragraph: it says the ceremony state is kept "in a signed-and-encoded string". Nothing signs it. `Staged.Encode` is `json.Marshal`, and `DecodeStaged` is `json.Unmarshal`. The value is safe only because the caller keeps it in the server-side session; a rebuilder told it is signed might hand it to the browser. Rules 5 and 6 are also imprecise. Rules 1 to 4 and 7 to 10 are true.

Counts: 20 claims checked, 1 wrong, 2 imprecise, 1 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `service.go` (in full), `credential.go`, test names and the body of `TestUserHandle_IsTheAccountIDAndNothingElse` in `backend/internal/domain/webauthn`; `backend/internal/server/routes.go` (passkey routes); `backend/cmd/server/passkeys.go`. `go list` over the domain packages for `net/http`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The ceremony state is kept "in a signed-and-encoded string the caller stores" | Responsibility | WRONG | `func (s Staged) Encode() (string, error) { b, err := json.Marshal(s) ... return string(b), nil }`. No signature, no MAC, no encryption. The comment says why it is a string at all: so that `internal/domain/auth` need not know the library's types. The type comment says where it lives: "held by the caller in the session and never written to the account" | see fix 1 |
| 2 | `challengeTTL` is five minutes | key table | TRUE | `const challengeTTL = 5 * time.Minute` | none |
| 3 | `Service` holds the library instance and a logger | key table | TRUE | fields `w` and `log` | none |
| 4 | `Credential.Synced` is true when the credential is backup-eligible | key table | TRUE | `return c.BackupEligible` | none |
| 5 | Rule 1: `NewService` refuses a base URL that does not parse or has no host, with an error that quotes it | Rules | TRUE | `fmt.Errorf("BASE_URL %q is not a URL passkeys can be bound to", baseURL)` | none |
| 6 | Rule 2: a nil logger becomes `slog.Default()` | Rules | TRUE | as written | none |
| 7 | Rule 3: a staged ceremony expires `challengeTTL` after it is made and does not slide | Rules | TRUE | `ExpiresAt: time.Now().Add(challengeTTL)` set once in both `Begin` methods | none |
| 8 | Rule 4: `FinishLogin` refuses an expired ceremony with `ErrChallengeExpired` | Rules | TRUE | first statement; `FinishRegistration` does the same | none |
| 9 | Rule 5: `FinishLogin` refuses an account with no credentials with `ErrNoCredentials`, pinned by `TestBeginLogin_RefusesAnAccountWithNoCredentials` | Rules | IMPRECISE | the code is as stated. The cited test pins `BeginLogin`, which has its own check. The sentence about `FinishLogin` has no test behind it | say that both methods refuse, and that the test pins `BeginLogin` |
| 10 | Rule 6: a library refusal is returned as `ErrAssertionRefused` "wrapping the library's error" | Rules | IMPRECISE | `fmt.Errorf("%w: %s", ErrAssertionRefused, err)`: `ErrAssertionRefused` is wrapped with `%w`; the library's error is only printed into the text with `%s`, so `errors.Is` and `errors.As` cannot reach it. The comment says the detail is for the log and is not handed to the caller | see fix 2 |
| 11 | Rule 7: on the library's `CloneWarning`, `FinishLogin` logs a warning and returns `ErrCloneSuspected` with the credential | Rules | TRUE | `if c.Authenticator.CloneWarning { ... return used, ErrCloneSuspected }`; the comment says the check is the library's verdict, not a comparison | none |
| 12 | Rule 8: the credential is returned with the error | Rules | TRUE | `return used, ErrCloneSuspected` | none |
| 13 | Rule 9: the library user's ID is the account ID and nothing else | Rules | TRUE | `TestUserHandle_IsTheAccountIDAndNothingElse`: the handle equals the 16 bytes of the UUID and does not move when email or name change | none |
| 14 | Rule 10: the display name falls back to the email address | Rules | UNVERIFIABLE | `TestDisplayName_FallsBackToTheAddress` exists; its body and `libuser.go` were not read by this review | none |
| 15 | Edge case 1: the warning carries the user ID and the credential ID | Edge cases | TRUE | log attributes `user_id`, `credential`, `stored` | none |
| 16 | Edge case 3: an assertion whose credential ID matches none of the account's returns the credential with no error and an unset `ID` | Edge cases | TRUE | as a reading of the loop, yes. Whether the library can return such a credential was not traced by the note or by this review | none |
| 17 | `POST /local/passkey/start` and `/finish` are behind `DenyMachineCredentials` and `requirePasskeys` | REST | TRUE | `routes.go` lines 30 and 31 | none |
| 18 | `GET /{id}/passkeys` is behind `DenyMachineCredentials` | REST | TRUE | `routes.go` line 228 | none |
| 19 | `cmd/server/passkeys.go` builds the service in `configurePasskeys` | Who calls it | TRUE | line 21 | none |
| 20 | `webauthn` and `auth` are the only domain packages that import `net/http` | Imports | TRUE | `go list` over `./internal/domain/...`: `auth` and `webauthn` | none |

## Gaps a rebuilder would have to guess

- `NewService` sets the relying-party ID to the URL's host name without the port, and the one accepted origin to scheme, host and port. A site name of the empty string becomes "Go Help Desk". None of the three is in the note.
- A refusal from `NewService` does not stop the process (the comment cites #494): the library rejects an IP address, a single-label host other than `localhost`, and a non-ASCII host, and `cmd/server` then runs without passkeys and tells administrators why. The routes answer 503 while passkeys are unavailable. The note says only "refuses".
- The clone rule's exception is not stated: the library does not flag a counter when both the stored and the asserted counts are zero, which is what most authenticators report.
- The registration callers are not listed: `/me/passkeys/register/start` and `/register/finish`, behind `requirePasskeys` and `RequireRecentAuth` (`routes.go` lines 563 and 564), and the two delete routes.
- `ErrNoChallenge` (an empty or unreadable staged value) and `ErrRegistrationRefused` are not in the key table.
- `Store` has seven methods, among them `CreateFromSession(ctx, c, epoch, firstOnly)`, which ties a new credential to the session's security epoch. The note says "Persistence of credentials" and no more.

## Diagram check

The sequence diagram matches `BeginLogin` and `FinishLogin`. It omits the `ErrNoCredentials` branch that both methods have. Its caption cites `FinishLogin`, which supports it.

## Citations and uncited statements

Rule 5's test citation pins a different method (claim 9). The other sampled citations support their sentences.

## Open questions in the note

The edge case 3 question is real and stays open.

## Required fixes

1. Responsibility (claim 1).

Old:

````text
keeps the in-progress ceremony state in a signed-and-encoded string the caller stores,
````

New:

````text
hands the in-progress ceremony state to the caller as a plain JSON string (`Staged.Encode`; it is not signed or encrypted), which the caller keeps in the server-side session and never sends to the browser,
````

2. Rule 6 (claim 10).

Old:

````text
6. A library refusal of the assertion is returned as `ErrAssertionRefused` wrapping the library's error.
````

New:

````text
6. A library refusal of the assertion is returned as `ErrAssertionRefused`. The library's own error is put in the message text only (`%s`), so a caller can match `ErrAssertionRefused` and cannot unwrap the library's error; the detail is for the log.
````

3. Security notes, second bullet: say what protects the state.

Old:

````text
- The ceremony state is a value the caller stores and sends back; the package does not keep it in memory.
````

New:

````text
- The ceremony state is a value the caller stores and passes back; the package does not keep it in memory. It is plain JSON, so its integrity depends on where the caller keeps it: the server-side session.
````

## What could not be checked

No test was run. `libuser.go` was not read (rule 10). The handlers in `handler_passkeys.go` were not read, so where the staged value is stored was taken from the type comment, not traced.
