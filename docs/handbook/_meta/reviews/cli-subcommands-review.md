---
title: Review of cli-subcommands
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of cli-subcommands

Accuracy review of the note `cli-subcommands` (folder `70-operations`), read against
`backend/cmd/server/main.go`, `args.go`, `resetfactors.go`, `unlock.go`, `prepare_reply_search.go`,
`backend/internal/database/userstore/userstore.go`, `backend/queries/users.sql`,
`backend/internal/domain/connection/entries.go` and the tests in `backend/cmd/server/` at the
pinned commit. Reviewer: Fable. The note was not edited.

## Summary verdict

**FAIL.** 69 claims checked: 2 wrong, 2 imprecise, 0 unverifiable (6%).

The percentage alone would be a pass with fixes. The note fails because the two wrong claims are
security claims, and the review rules allow none: the note's list of audit entries is incomplete,
and it says no test pins an audit failure when two do. Both recovery commands write a second audit
entry, `connections_revoked`, when the account had MCP connections. The note's audit table, its
Data table and its checklist item C6 all say one entry per command.

What holds: the dispatch order, the three subcommand names, all exit codes, the flags and their
defaults, the password alphabet (57 characters, counted), bcrypt cost 12, the one-transaction rule
of `unlock`, and all three `users.sql` line citations (29, 143, 690). The database-free tests were
run (`TestServerArgsProblem`, `TestMainRefusesAStrayArgument`, `TestParsePrepareReplySearchFlags`,
the `TestPrepareReplySearchCommand_*` tests) and pass. Database-backed tests were read, not run.

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Any first argument that is not a subcommand name is refused, `unknown argument`, exit 2 | Rule 1 | TRUE | `serverArgsProblem`; `main` | none |
| 2 | Only the first argument is checked | Rule 2 | TRUE | `args[0]` | none |
| 3 | A leading `/` adds the entrypoint hint | Rule 3 | TRUE | `strings.HasPrefix(args[0], "/")` | none |
| 4 | Order: refusal, `reset-factors`, `prepare-reply-search`, `unlock`, `run` | Rule 4 | TRUE | `main` | none |
| 5 | Address lower-cased and trimmed; empty is a usage error, exit 1 | Rule 5 | TRUE | both functions | none |
| 6 | `GetByEmail` matches exactly; no service account, no deleted account | Rule 6 | TRUE | `users.sql` line 29 and its comment | none |
| 7 | `reset-factors` clears factors, bumps the epoch, deletes sessions, grants and pending approvals "in one SQL statement" | Rule 7 | IMPRECISE (A) | the `ClearFactors` query is one statement, but `Store.ClearFactors` runs it inside `lifecycleWrite`: one transaction that also runs `DeleteUserConnections` and may insert an audit entry | see A |
| 8 | `reset-factors` "writes one audit entry, `mfa_reset`" | Rule 8 | WRONG | `lifecycleWrite` inserts `connection.UserRevokedEntry` (action `connections_revoked`, reason `mfa_reset`) when a connection was ended; `TestResetFactors_EndsTheAccountsConnections` pins it | see fixes |
| 9 | Prints the cleared state and the passkey count, exit 0 | Rule 9 | TRUE | `resetFactors` | none |
| 10 | 24 characters from a 57-character alphabet, `crypto/rand`, about 140 bits | Rule 10 | TRUE | alphabet length counted: 57; 24 x log2(57) = 139.99 | none |
| 11 | bcrypt cost 12, hashed before the transaction | Rule 11 | TRUE | `ProductionBcryptCost = 12` | none |
| 12 | Factor clearing, account update and audit in one transaction; password printed after commit | Rule 12 | TRUE | `unlock` | none |
| 13 | The update re-enables, clears the MFA lock, installs the hash, sets `must_change_password` | Rule 13 | TRUE | `users.sql` line 143, `UnlockUser` | none |
| 14 | `account_unlock` records `source`, OS user, host, `was_disabled`; no password or hash | Rule 14 | TRUE | `unlock` | none |
| 15 | "`unlock` prints a note when SAML sign-in is required on the instance" | Rule 15 | IMPRECISE (B) | the note prints when `IsLocalAuthAllowed` is false: SAML required **and** the account is not an administrator; `TestUnlock_SaysSoWhenThePasswordCannotSignThisAccountIn` asserts no note for an administrator | see B |
| 16 | Refuses an OAuth client's service account and names the client | Rule 16 | TRUE | `ServiceAccountName` branch | none |
| 17 | Three flags with defaults 30 s, `1GB`, 1000; bad values exit 2 | Rule 17 | TRUE | `parsePrepareReplySearchFlags` (an empty `--maintenance-work-mem` is refused too) | none |
| 18 | Needs only `DATABASE_URL`; exit 1 without it | Rule 18 | TRUE | `prepareReplySearchCommand` | none |
| 19 | Applies migration 000062's SQL without recording it | Rule 19 | TRUE | `ReplySearchSchemaSQL` reads `000062_reply_search.up.sql` | none |
| 20 | Same advisory lock, before any DDL; exit 3 when held | Rule 20 | TRUE | `res.Locked` branch | none |
| 21 | Exit codes 0, 1, 2, 3; the interruption message | Rule 21 | TRUE | `prepareReplySearchCommand` | none |
| 22 | The memory setting is only raised | Rule 22 | TRUE | test body read | none |
| 23-37 | Edge cases 1 to 15 | Edge cases | TRUE | each cited test exists and its body matches | none |
| 38-43 | Data table, six rows | Data | 5 TRUE, 1 WRONG (same as claim 8) | `audit_log`: "one entry written by each command" | see fixes |
| 44-46 | Audit table, three rows | Events and audit | counted with claim 8 | the `after` keys of `mfa_reset` and `account_unlock` match the code key for key | see fixes |
| 47-48 | Configuration: both account commands call `config.Load` | Configuration | TRUE | both functions | none |
| 49-51 | Three security notes | Security notes | TRUE | comments and `users.sql` line 690 | none |
| 52-68 | 17 distinct tests named under "Tests that pin it" | Tests that pin it | TRUE | all exist; two are listed twice | tidy |
| 69 | "No test pins the audit-failure path of either command" | Open questions | WRONG | `unlock_test.go`, `TestUnlock_AFailureLeavesTheAccountAsItWasAndPrintsNothing` injects a failing `audit_log` trigger (the note's own edge case 11 cites it); `connections_test.go`, `TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing` does the same for `reset-factors` | see fixes |

## Gap list

1. The `connections_revoked` entry: entity `user`, no actor, `after` keys `connections_revoked`
   (a count) and `connection_reason` (`mfa_reset` for `reset-factors`, `unlocked` for `unlock`).
   It is written inside the store's transaction, so a failure to write it fails the command and
   undoes the change. That differs from the `mfa_reset` entry, whose failure is logged and
   swallowed. A rebuilder following the note would build neither the entry nor the difference.
2. `backend/cmd/server/connections_test.go` is not named: `TestUnlock_EndsTheAccountsConnections`,
   `TestResetFactors_EndsTheAccountsConnections`, `TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing`.
3. `reset-factors` builds its store with `userstore.NewWithDB`, so the store owns the transaction.
   `unlock` builds it with `userstore.New` on its own transaction. The note does not say this, and
   it is why the two commands differ.
4. The usage strings (`usage: /app/server reset-factors <email>`) and the text each command prints
   are not given. A rebuilder would have to guess the output the tests match.
5. `prepare-reply-search` prints index-build progress from `pg_stat_progress_create_index` every
   `--progress-interval`. Not stated.

## Diagram check

One flowchart, nine nodes. The order of the branches matches `main`. `RF` says "one statement,
audit, print"; see claim 7. Exit codes on `E1` and `E2` match.

## Open questions check

The one question is half wrong (claim 69). The difference between the two commands' handling of
the `mfa_reset` and `account_unlock` entries is real and the comments do give the reason.

## Required fixes

1. Rule 8. Old: `reset-factors writes one audit entry, mfa_reset, with no actor and source set to cli. If that write fails, the failure is logged and the command still reports success.`
   New: `reset-factors writes the audit entry mfa_reset, with no actor and source set to cli; if that write fails, the failure is logged and the command still reports success. When the account had MCP connections, the store also writes connections_revoked (reason mfa_reset) inside its own transaction; if that entry cannot be written the command fails and nothing changes.`
   Add the test citations for both `connections_test.go` tests.
2. Events and audit table: add a row for each command: action `connections_revoked`, entity
   `user`, actor none, keys `connections_revoked`, `connection_reason`; written only when a
   connection was ended.
3. Data table, `audit_log`. Old: `one entry written by each command that changes an account` New:
   `one entry by each command that changes an account, plus connections_revoked when it ended an MCP connection`
4. Rule 7. Old: `It does this in one SQL statement.` New:
   `The ClearFactors query does this in one SQL statement. The store runs it in one transaction with a second delete of the account's connections (those approved while the statement waited) and the connections_revoked entry.`
5. Rule 15. Old: `unlock prints a note when SAML sign-in is required on the instance` New:
   `unlock prints a note when SAML sign-in is required on the instance and the account is not an administrator`
6. Open questions. Old: `No test pins the audit-failure path of either command.` New: delete the
   sentence and the callout's first sentence. Both paths are pinned by the two tests named in claim 69.
   What no test pins is the swallowed failure of the `mfa_reset` entry.
7. Remove the two duplicate lines under "Tests that pin it".

## What I could not check

- Database-backed tests were read, not run (another agent uses the shared database).
- The advisory lock in `replyindex.Preparer.PrepareWithSchema` was taken on the comment and the
  `res.Locked` branch; I did not read the lock key.
