---
title: "Review: pkg-database-stores"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-database-stores

Accuracy review of [[pkg-database-stores]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**FAIL.** 17 claims checked: 8 wrong, 1 imprecise, 0 unverifiable.

Seven of 17 sampled claims are wrong and one is imprecise. The stores table has two wrong import cells and one wrong assertion cell, the two counts of stores with an assertion contradict each other and are both wrong, and a test folder is said to be empty that is not.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | 22 store packages (heading, table) | TRUE | `ls -d internal/database/*store` gives 22. | none |
| 2 | Constructor column, 22 rows | TRUE | Function names match. `auditstore` also has `NewWithPurgeBatchForTest`, not listed. | none |
| 3 | Every store is wired by `cmd/server` (Wired column) | TRUE | `<name>store.New` appears once for each of the 22 in `main.go`. | none |
| 4 | "`ticketstore` ... `ticket`, `group`, `notification`, `report`, `sla`" (table) | WRONG | `ticketstore` imports `group`, `notification`, `report`, `ticket`. It does not import `sla`. | See fixes. |
| 5 | "`webauthnstore` ... `webauthn`, `user`" (table) | WRONG | `webauthnstore` imports `domain/webauthn` only. | See fixes. |
| 6 | "`connectionstore` ... `connection`" (table) | IMPRECISE | It also imports `domain/audit`. The column is defined as the non-test imports. | See fixes. |
| 7 | "`connectionstore` ... `connection.Store`, `connection.Atomic` (`Runner`)" under "Interface assertion found" (table) | WRONG | No `var _` line exists in `connectionstore`. Only a comment says the runner "is a connection.Atomic". | See fixes. |
| 8 | "Only six stores have an interface assertion" (callout under the table) | WRONG | Four have one in code: `outboxstore`, `reputationstore`, `ticketstore`, `webauthnstore`. | See fixes. |
| 9 | "Twenty of the 22 stores have no compile-time interface assertion" (Open questions) | WRONG | Eighteen. The sentence also contradicts the "six" above. | See fixes. |
| 10 | "The domain package is the only domain import a store makes." (Imports) | WRONG | The table itself shows otherwise: `authstore` imports `audit`, `auth`, `notification` and `user`; `userstore` imports four. | See fixes. |
| 11 | "The callers found by grep are `setupstore`, `ticketstore`, `passwordresetstore`, `webauthnstore` and `userstore`." (rule 2) | WRONG | `database.InTx` is called from `setupstore`, `passwordresetstore`, `webauthnstore` and `userstore`. `ticketstore` does not call it. | See fixes. |
| 12 | Nine stores and `txrunner` import `dbretry` (rule 5, table) | TRUE | adminstore, authstore, connectionstore, customfieldstore, emailtemplatestore, outboxstore, passwordresetstore, siteiconstore, userstore. | none |
| 13 | `runOnce`: one transaction, both stores on it, `enqueue`, commit, wake only when rows were queued (rules 3, 4, edge 1) | TRUE | `txrunner.go`. | none |
| 14 | `outboxstore` asserts three interfaces (rule 6) | TRUE | Three `_ notification.X = (*Store)(nil)` lines. | none |
| 15 | `replyindex` is started with `go ... Run` (edge 2) | TRUE | `main.go` line 575. | none |
| 16 | "`backend/internal/database/txrunner` has no test file of its own in the folder listing" (Tests that pin it) | WRONG | The folder holds `retry_test.go` and `txrunner_test.go`. | See fixes. |
| 17 | `setupstore` and `siteiconstore` are wired as server options (table) | TRUE | `server.WithSetupStore`, `server.WithSiteIcons`. | none |

## Gaps

- The table does not name the interface each store implements. The note says so in a callout; a rebuilder needs it, and `cmd/server/main.go` gives it.
- `sessionstore` and `setupstore` rows are right, but the note does not say which stores write audit rows in their own transaction; it lists the question as open.

## Diagram check

The sequence diagram matches `Runner.runOnce` and `Runner.InTx`.

## Required fixes

1. Old text:

   ````text
   | `ticketstore` | `New`, `NewWithDB` | `ticket`, `group`, `notification`, `report`, `sla` |
   ````

   New text:

   ````text
   | `ticketstore` | `New`, `NewWithDB` | `ticket`, `group`, `notification`, `report` |
   ````

2. Old text:

   ````text
   | `webauthnstore` | `New`, `NewWithDB` | `webauthn`, `user` |
   ````

   New text:

   ````text
   | `webauthnstore` | `New`, `NewWithDB` | `webauthn` |
   ````

3. Old text:

   ````text
   | `connectionstore` | `New` (Store), `NewRunner` (Runner) | `connection` | `connection.Store`, `connection.Atomic` (`Runner`) |
   ````

   New text:

   ````text
   | `connectionstore` | `New` (Store), `NewRunner` (Runner) | `connection`, `audit` | comment only: the runner "is a connection.Atomic" |
   ````

4. Old text:

   ````text
   Only six stores have an interface assertion
   ````

   New text:

   ````text
   Only four stores have an interface assertion (`outboxstore`, `reputationstore`, `ticketstore`, `webauthnstore`)
   ````

5. Old text:

   ````text
   Twenty of the 22 stores have no compile-time interface assertion
   ````

   New text:

   ````text
   Eighteen of the 22 stores have no compile-time interface assertion
   ````

6. Old text:

   ````text
   The domain package is the only domain import a store makes.
   ````

   New text:

   ````text
   A store also imports the other domain packages whose types its rows carry (the table lists them); it implements the interface of one.
   ````

7. Old text:

   ````text
   The callers found by grep are `setupstore`, `ticketstore`, `passwordresetstore`, `webauthnstore` and `userstore`.
   ````

   New text:

   ````text
   The callers found by grep are `setupstore`, `passwordresetstore`, `webauthnstore` and `userstore`.
   ````

8. Old text:

   ````text
   `backend/internal/database/txrunner` has no test file of its own in the folder listing; the runner is exercised through the top-level tests (not traced).
   ````

   New text:

   ````text
   `backend/internal/database/txrunner` has two test files, `txrunner_test.go` and `retry_test.go`.
   ````

## Not checked

- The three `database_test.go` tests are cited by name only, as the note says.
- Whether each store shares its audit row transaction was not traced.
