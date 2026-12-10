---
title: "Review: cli-subcommands (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: cli-subcommands (recheck)

Second-pass accuracy review of the note `cli-subcommands` (folder `70-operations`) at the pinned
commit, after the fixes for the first review (`cli-subcommands-review`). Security note: zero
tolerance. Read against `backend/cmd/server/resetfactors.go`, `unlock.go`, `connections_test.go`,
`backend/internal/database/userstore/userstore.go` (`ClearFactors`, `Unlock`, `lifecycleWrite`),
`backend/internal/domain/connection/entries.go`, `backend/internal/domain/user/user.go` and
`backend/queries/users.sql`. Database-backed tests were read, not run. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 21 claims checked: 0 wrong, 3 imprecise (all minor), 0 unverifiable.

Every finding of the first review is fixed, and each fix is true in the code. The three imprecise
points are wording left behind by the fix, not errors of fact.

## First-round findings

| First-round finding | State now | Is the fix true in code? |
|---|---|---|
| Rule 8: one audit entry (WRONG) | rewritten: `mfa_reset` plus `connections_revoked` when a connection ended | yes. `lifecycleWrite` inserts `connection.UserRevokedEntry` when `conns > 0`, inside its transaction. `resetFactors` builds the store with `userstore.NewWithDB`, so the transaction is the store's own, and a failed entry undoes the change (`TestResetFactors_AnEntryThatCannotBeWrittenChangesNothing`: connection, session, factors and passkey all as they were) |
| Open question: no test pins an audit failure (WRONG) | rewritten: no test pins the swallowed `mfa_reset` failure | yes. The only failure injected for `reset-factors` is on `connections_revoked` and on the session delete; none on `mfa_reset` |
| Rule 7: "one SQL statement" (IMPRECISE) | rewritten: query is one statement, the store adds the sweep and the entry in one transaction | yes. `ClearFactors` passes `s.sweepConnections` (`DeleteUserConnections`) as step 3 |
| Rule 15: SAML note (IMPRECISE) | now says "and the account is not an administrator" | yes. `IsLocalAuthAllowed` is `!samlEnabled || role == RoleAdmin` |
| Data table and Events table | row added, keys `connections_revoked`, `connection_reason` | yes. `UserRevokedEntry`: entity `user`, those two keys; reasons `mfa_reset` and `unlocked` (`connection_reasons.go`) |
| Duplicate test lines | removed | yes |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | The store runs the query in one transaction with a second delete and the entry | Rule 7 | TRUE | `lifecycleWrite` steps 1, 3, 4 |
| 2 | `connections_revoked` reason `mfa_reset`, inside the store's own transaction | Rule 8 | TRUE | `resetFactors`: `NewWithDB`; `ConnReasonMFAReset` |
| 3 | If that entry cannot be written the command fails and nothing changes | Rule 8 | TRUE | test body read |
| 4 | `mfa_reset` failure is logged and the command reports success | Rule 8 | TRUE | `slog.Error(...)`, no return |
| 5 | Note only for a non-administrator under required SAML | Rule 15 | TRUE | `MaySignInWithoutSAML` |
| 6 | `connection_reason` is `unlocked` for `unlock` | Events table | TRUE | `unlock` passes `ConnReasonUnlocked` to `ClearFactors`; `Store.Unlock` uses the same |
| 7 | `connections_revoked` has no actor on both commands | Events table | TRUE | `actorID` nil in both calls |
| 8 | "written inside the store's transaction, so ... the change is undone" | Events, paragraph | IMPRECISE (A) | true for `reset-factors`. `unlock` builds the store with `userstore.New` on its own transaction, so the entry is in the command's transaction, not the store's. The outcome stated is right for both |
| 9 | "Both audit entries carry the provenance `cli`" | Events, last line | IMPRECISE (B) | there are now three entries; `connections_revoked` carries `cli` too, because it is written with the same context (`audit.WithProvenance` at the top of both functions) |
| 10 | Diagram node `RF`: "one statement, audit, print" | Flows | IMPRECISE (C) | the first review pointed at it; Rule 7 now says one transaction |
| 11 | `account_unlock` keys (11) | Events table | TRUE | counted in `unlock` |
| 12 | `mfa_reset` keys (6) | Events table | TRUE | counted in `resetFactors` |
| 13 | 24 characters, 57-character alphabet | Rule 10 | TRUE | constant; alphabet length 57 |
| 14 | bcrypt before the transaction, `ProductionBcryptCost` | Rule 11 | TRUE | order in `unlock` |
| 15 | Factor clearing, account update and audit in one transaction; print after commit | Rule 12 | TRUE | `tx.Commit()` precedes `Fprintf` |
| 16 | Service account refused, client named | Rule 16 | TRUE | `ServiceAccountName` branch |
| 17 | Empty address is a usage error | Rule 5 | TRUE | both functions |
| 18 | `users.sql:690` is `ClearFactors` | Rule 7, Security notes | TRUE | line 690: `-- name: ClearFactors :one` |
| 19 | Three `connections_test.go` tests exist with the stated content | Tests | TRUE | lines 53, 82, 108 |
| 20 | No test pins the swallowed `mfa_reset` failure | Open questions | TRUE | `resetfactors_test.go`, `resetfactors_atomic_test.go`, `connections_test.go` read |
| 21 | `unlock` fails on an audit failure, `reset-factors` does not, and the comments say why | Open questions | TRUE | both comments |

## Gap list

1. Edge case 10 does not repeat Rule 15's condition (non-administrator). Rule 15 has it.
2. The usage strings and the printed text are still not given (first review, gap 4).
3. `prepare-reply-search` progress output is still not stated (first review, gap 5).

## Required fixes (all optional wording)

1. Events paragraph. Old: `The connections_revoked entry is written inside the store's transaction, so if it cannot be written the command fails and the change is undone.`
   New: `The connections_revoked entry is written in the same transaction as the change (the store's own for reset-factors, the command's for unlock), so if it cannot be written the command fails and the change is undone.`
2. Events, last line. Old: `Both audit entries carry the provenance cli.` New: `All three audit entries carry the provenance cli.`
3. Diagram. Old: `resetFactors: load config, one statement, audit, print` New: `resetFactors: load config, one transaction, audit, print`

## What I could not check

- Database-backed tests were read, not run (another agent uses the shared database).
