---
title: "Review: pkg-passwordreset"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-passwordreset

Accuracy review of [[pkg-passwordreset]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files. Zero tolerance applies to its security claims.

## Verdict

**PASS WITH FIXES.** 14 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

Fourteen claims: none wrong, one imprecise. The security rules are all true. The note should also flag one place where DESIGN.md and the code differ.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports uuid, `audit`, `auth`, `notification`, `user` (Imports) | TRUE | `go list`. | none |
| 2 | `TokenTTL` is 30 minutes (Key types) | TRUE | `passwordreset.go`. | none |
| 3 | The handler answers 202 and ignores `ErrNotAnAddress` (rule 2) | TRUE | `handler_password_reset.go`. | none |
| 4 | `Send` mails nothing for an inactive account or one not allowed local sign-in (rule 3) | TRUE | `!u.IsActive() \|\| !user.IsLocalAuthAllowed(...)`. | none |
| 5 | `Send` mails nothing for an empty password hash (rule 4) | TRUE | `u.PasswordHash == ""`. | none |
| 6 | `allow` is charged before the token is made (rule 5) | TRUE | Order in `Send`. | none |
| 7 | Hash stored, raw token mailed to the account address (rule 6) | TRUE | `s.store.Issue(..., hashed, TokenTTL)`; `u.Email`. | none |
| 8 | `Reset` order: password rules, `IsLive`, hash, `Redeem` (rules 9, 10) | TRUE | `service.go`. | none |
| 9 | One statement deletes the link, sets the hash, clears the flag, adds to the epoch, deletes sessions, grants and pending requests (rule 12) | TRUE | `RedeemPasswordResetToken`, lines 39 to 60. | none |
| 10 | `Redeem` then deletes connections the statement could not see and writes a revocation entry (rule 13) | TRUE | `q.DeleteUserConnections`, then `auditstore.New(q).Create` when the total is above zero. | none |
| 11 | Audit entry fields, no actor (rule 14) | TRUE | `service.go`. | none |
| 12 | The audit write ignores cancellation (rule 16) | TRUE | `context.WithoutCancel`. | none |
| 13 | Fourteen tests in `service_test.go` (Tests) | TRUE | Counted: 14. | none |
| 14 | "the note does not know whether DESIGN.md says so" (Open questions, edge 1) | IMPRECISE | DESIGN.md, section "Forgot password (#451)", says a link "for an account disabled, deleted or left with no password since is `422 token_invalid`". It does not say the link is spent; the query comment does. | See fixes. |

## Gaps

- Rule 12 cites `password_reset.sql:37`. Line 37 is a comment line inside the query header. The query is named at line 15 and the statement starts at line 39.
- DESIGN.md says the same statement deletes the MCP connections. The code runs a second statement in the same transaction (rule 13). The conventions ask for a question callout where code and DESIGN.md differ; rule 13 has only "No test pins this".
- The five-minute mail budget per account is in DESIGN.md and is not stated here; `allow` is described without its size.

## Diagram check

No diagram in the note.

## Required fixes

1. Old text:

   ````text
   Confirm that this is the intended behaviour; the note does not know whether DESIGN.md says so.
   ````

   New text:

   ````text
   DESIGN.md (section "Forgot password (#451)") says such a link is refused with `422 token_invalid`. It does not say the link is also spent; the query comment does. Confirm that spending it is intended.
   ````

2. Old text:

   ````text
   (src: backend/queries/password_reset.sql:37)
   ````

   New text:

   ````text
   (src: backend/queries/password_reset.sql:39)
   ````

## Not checked

- Store tests need Postgres; read by name.
