---
title: Review of setup-and-first-run
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of setup-and-first-run

Accuracy review of [[setup-and-first-run]] at the pinned commit. Reviewer: Fable. The setup
token and the advisory lock were treated as zero tolerance: every numbered rule and edge case
was checked.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. The check order of `POST /setup`, the token comparison, the
16-byte minimum, the lock, the second test inside the transaction and the three settings are all
as the note says. Two statements are imprecise: the `201` body does not carry an empty
`password_hash` (the field is never serialised), and the sentence about `setupAdmin` describes a
decision that `SetupPage` makes.

Counts: 39 claims checked (14 rules, 9 edge cases, 3 data rows, 2 REST rows, 3 UI bullets,
1 events paragraph, 4 security notes, 3 open questions), 0 wrong, 2 imprecise, 0 unverifiable.

Method: read `handler_setup.go`, `setupstore/setupstore.go`, `queries/setup.sql`, the count
query in `queries/users.sql` (line 549), `config.go` (`Load`, `minSetupTokenLen`),
`connections.go#usableBaseURL`, `user.go` (`ValidateEmail`, `User.Validate`, the `User` struct
tags), `service.go` (`ValidatePassword`, `HasUsers`), `server.go#Server.buildRouter`,
`actorlimit.go#ActorLimit`, `origin_guard.go`, `router.tsx`, `SetupPage.tsx`, `api/setup.ts`, and
the bodies of the cited tests. Ran `go test -run TestLoad_SetupTokenMinimumLength
./internal/config/` (no database): passed. The server tests need the shared database and were
read, not run.

## Claims

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: status body, no credential | TRUE | `handleSetupStatus`; route on `/api/v1` with no guard | none |
| 2 | Rule 2: every row counts | TRUE | `SELECT COUNT(*) FROM users` at `users.sql` line 549; `Service.HasUsers` | none |
| 3 | Rule 3: order 409, decode, token 403, required fields 400, validation | TRUE | `handleSetup` read in order; `TestSetup_TokenIsCheckedAfterThe409` | none |
| 4 | Rule 4: SHA-256 of both, `subtle.ConstantTimeCompare`; the message | TRUE | `setupTokenMatches`; `TestSetup_TokenMessageNamesTheSetting` has the exact text | none |
| 5 | Rule 5: token field ignored when unset | TRUE | the check is guarded by `s.cfg.SetupToken != ""`; test sends "anything" and gets 201 | none |
| 6 | Rule 6: shorter than 16 bytes stops the server; value not echoed | TRUE | `Load`: `len(cfg.SetupToken)`; the error prints the length, not the value | none |
| 7 | Rule 7: address rules, lower case stored; password 8 to 72 bytes | TRUE | `ValidateEmail` returns `strings.ToLower(addr.Address)`; `User.Validate` keeps it; `len(plain)` against 8 and 72 | none |
| 8 | Rule 8: refusals and hash before the transaction | TRUE | `HashPassword` is called before `s.setup.Run` | none |
| 9 | Rule 9: lock, test again, category if none, three settings, administrator | TRUE | `Store.Run` in that order; `setup.sql` lines 5 and 10 | none |
| 10 | Rule 10: category name, `General` default, no other check | TRUE | `DefaultCategoryName`; the handler trims | none |
| 11 | Rule 11: three settings as JSON booleans | TRUE | `strconv.FormatBool` for each; `post_upgrade_130_seen` is always `true` | none |
| 12 | Rule 12: when `BASE_URL` is usable | TRUE | `usableBaseURL`, `loopbackHost` | none |
| 13 | Rule 13: "the `201` body is the user with an empty `password_hash`" | IMPRECISE | `User.PasswordHash` is tagged `json:"-"`. The body has no `password_hash` member at all. The handler does blank the field first | see Required fixes 1 |
| 14 | Rule 14: no role check; origin guard applies; no rate limit | TRUE | `buildRouter`; `ActorLimit` passes a request with a nil actor; `originGuard.refuses` exempts only the SAML ACS path | none |
| 15 | Edge case 1: ten requests, one 201, nine 409, one user, one category | TRUE (read) | `TestSetup_ConcurrentRequestsMakeOneAdmin`, `n = 10`, committed harness, slow-insert trigger | none |
| 16 | Edge case 2: six bad tokens | TRUE | six map entries; "different" is the token in upper case | none |
| 17 | Edge case 3: wrong token after setup is 409 | TRUE | test read | none |
| 18 | Edge case 4: never reopens; last administrator cannot be removed | TRUE | `TestSetup_StaysClosedWhenEveryAccountIsGone` asserts `ErrLastAdmin` twice | none |
| 19 | Edge cases 5 and 6: retry makes one category; first ticket is 201 | TRUE (read) | `setup_first_category_test.go` | none |
| 20 | Edge case 7: absent `update_check` stored `false` | TRUE | case "not asked" wants `"false"` | none |
| 21 | Edge case 8: two unusable addresses | TRUE | the two addresses are the test's | none |
| 22 | Edge case 9: 15 refused, 16 accepted | TRUE | test run | none |
| 23 to 25 | Data rows: `users`, `categories`, `settings` | TRUE | `CreateUserParams` has the seven columns named; `CreateCategory` with `SortOrder: 0, Active: true` | none |
| 26, 27 | REST rows: `setup.status`, `setup.run` | TRUE | `RouteCaps` rows 35, 36; `table.go` rows 245, 247 | none |
| 28 | UI: router sends `/` to `/setup` or `/dashboard`; `/setup` to `/login` once not needed | TRUE | `router.tsx` lines 98 to 105 and 439 to 440 | none |
| 29 | UI: `SetupPage` fields, token field conditions, the update-check text | TRUE | `showToken = tokenRequired || status.isError || tokenRefused`; category state starts `General`; text at line 163 | none |
| 30 | UI: "`setupAdmin` sends `update_check` only when ticked and `setup_token` only when the token is required or typed" | IMPRECISE | `setupAdmin` posts whatever it is given. `SetupPage` decides: it passes `true` or nothing for the box, and the token when it is required, or when the field is shown and not empty. `category` is always sent | see Required fixes 2 |
| 31 | Events: none | TRUE | no audit or outbox call in the handler or the store | none |
| 32 to 35 | Security notes (four) | TRUE, one shares claim 13 | "The response clears `password_hash` before encoding" is true but the field is never encoded anyway | see Required fixes 1 |
| 36 | Open question: characters versus bytes | REAL | DESIGN says "shorter than 16 characters"; the code uses `len` | none |
| 37 | Open question: DESIGN says writes `true` when https; code also writes `false` | REAL | `Store.Run` writes all three keys always | none |
| 38 | Open question: the retry test's comment is out of date | REAL | the comment above `TestSetup_DoesNotAddASecondCategoryOnRetry` says the category is created first so a failure can leave one; a password refusal now writes nothing | none |
| 39 | Flow diagram | TRUE | see Diagram check | none |

## Gaps (what a rebuilder would have to guess)

1. The fields of the `201` body. The note says "the user"; the JSON members of `user.User` are
   not listed and no data note is linked from the rule.
2. The origin guard also refuses a `GET /setup/status` that carries a foreign `Origin` header;
   rule 14 names only the `POST`.
3. A failed user count (`HasUsers` error) answers `500` before any other check; not stated.
4. The test harness passes a nil database handle to `setupstore.New`, in which case `Run` uses
   the caller's transaction. A rebuilder who wants the existing tests to pass needs that
   (`database.InTx`).
5. The setup page copy other than the update-check hint is not given (labels, the mismatch
   message "Passwords do not match").
6. `SETUP_TOKEN` is compared as raw bytes with no trimming; a trailing newline in the variable
   is part of the token. Not stated.

## Disagreements between DESIGN.md and the code that I confirm

- Characters versus bytes for the 16 minimum (open question 1). Confirmed.
- DESIGN: setup "writes `mcp_connections_enabled: true` when `BASE_URL` is https". The code
  writes the row in both cases, `false` included (open question 2). Confirmed. The rule in
  DESIGN also omits the "no path, no query, no user info" conditions that `usableBaseURL` adds.

## Diagram check

The sequence matches: count, 409 or continue, decode, token, fields, validate, hash, `Run`, lock,
second test, category, settings, administrator, commit, 201, the page goes to `/login`. One
detail differs in order only inside one box: the store writes the settings before it inserts the
administrator, and the box says "category if none; 3 settings; insert admin", which is right.

## Required fixes

1. Rule 13, old text: "the `201` body is the user with an empty `password_hash`". New text: "the
   `201` body is the user as JSON, with no password hash: `User.PasswordHash` is tagged
   `json:"-"` and is never serialised, and the handler also blanks it first". In Security notes,
   old text: "**No hash returned.** The response clears `password_hash` before encoding." New
   text: "**No hash returned.** `User.PasswordHash` is never serialised (`json:"-"`); the
   handler also clears it before encoding."
2. UI bullet 3, old text: "`setupAdmin` sends `update_check` only when ticked and `setup_token`
   only when the token is required or typed." New text: "`setupAdmin` posts `email`,
   `display_name`, `password` and `category`, and `update_check` and `setup_token` when its
   caller passes them. `SetupPage` passes `update_check: true` only when the box is ticked, and
   the token only when the status said it is required, or when the field is shown and not
   empty."
3. Add gap 2 to rule 14 and gap 3 to rule 3 (one clause each).

## What I could not check

- The database-backed tests were not run (shared database in use). Their bodies were read.
- The frontend tests were not run.
- The screenshot was not compared with the page.
