---
title: "Review: pkg-connection"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-connection

Accuracy review of [[pkg-connection]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files. Zero tolerance applies to its MCP connections claims.

## Verdict

**PASS.** 14 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Fourteen claims, all true, including every number.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports uuid, `audit`, `auth`, `user` (Imports) | TRUE | `go list`. | none |
| 2 | Six lifetimes: 1 hour, 30 days, 90 days, 60 seconds, 10 minutes, 10 seconds (Key types) | TRUE | `rules.go` lines 33 to 38. | none |
| 3 | 20 connections per person; 1,000 unused clients (Key types) | TRUE | `MaxGrantsPerUser`, `MaxUnusedClients`. | none |
| 4 | Pending caps 10, 100, 100,000 (rule 13) | TRUE | `rules.go`. | none |
| 5 | Grantable scopes (Key types) | TRUE | `Grantable`. | none |
| 6 | Allow-list capped at 50 entries (Key types) | TRUE | `MaxAllowListEntries = 50`. | none |
| 7 | Redirect rules, including 2,000 bytes, fragment, userinfo, backslash (rule 3) | TRUE | `ParseRedirect`. It also refuses non-printable bytes and a percent-encoded host. | none |
| 8 | Loopback on the help desk own port refused (rule 4) | TRUE | `isLoopbackHost(...) && effectivePort(...) == ...`. | none |
| 9 | PKCE: 43 to 128 unreserved characters, constant-time compare (rule 8) | TRUE | `VerifyPKCE`. | none |
| 10 | Secret: prefix plus 32 random bytes in unpadded base64url; SHA-256 hex stored (rule 9) | TRUE | `NewSecret`, `HashSecret`. | none |
| 11 | Client ID: `ghd_pc_` and 32 hex digits (rule 10) | TRUE | 16 random bytes, hex. | none |
| 12 | Ten revocation reasons (Key types) | TRUE | `entries.go`. | none |
| 13 | Grace is 10 seconds and is passed to the store (rule 17) | TRUE | `st.SpentRefresh(ctx, tokenHash, RefreshGrace)`. | none |
| 14 | Allow-list tests live in `rules_test.go` (Tests) | TRUE | Four `TestAllowList_*` functions. | none |

## Gaps

- Who calls it lists eight server files. Four more import the package: `handler_admin_settings_connections.go`, `handler_connect.go`, `handler_passkeys.go`, `server.go`.
- `middleware/connection.go` is declared untraced; a rebuilder needs `LookupToken` and `Touch` named there.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- Token tests were read by name; none was run.
