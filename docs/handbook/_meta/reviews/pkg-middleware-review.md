---
title: "Review: pkg-middleware"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-middleware

Accuracy review of [[pkg-middleware]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files. Zero tolerance applies to its security claims.

## Verdict

**PASS.** 11 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

Eleven claims, all true.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Eight module imports (Imports) | TRUE | `go list`. | none |
| 2 | API key last use recorded at most every 5 minutes (Key types) | TRUE | `apiKeyUsedGranularity = 5 * time.Minute`. | none |
| 3 | Connection use marked at most every 5 minutes (Key types) | TRUE | `connectionUsedGranularity`. | none |
| 4 | `RequireRole`: 401 with no actor, 403 `forbidden` (Key types) | TRUE | `auth.go`. | none |
| 5 | `RequireMFA`: `password_change_required`, else `mfa_required` (Key types) | TRUE | `auth.go`. | none |
| 6 | `RequireResource`: GET and HEAD read, the rest write (Key types) | TRUE | `auth.go`. | none |
| 7 | `ActorLimit`: two buckets per account, 429 `rate_limited` with `Retry-After` (Key types) | TRUE | `actorBucket`; OPTIONS also counts as a read. | none |
| 8 | `ActorLimit` skips on `MFAPassed` false or `MustChangePassword` (Open questions) | TRUE | Condition read. | none |
| 9 | Three importers: server, mcp, cmd (Who calls it) | TRUE | grep. | none |
| 10 | 300 pass, the 301st is refused (Tests) | TRUE | Test body. | none |
| 11 | Step-up window constant exists (Key types) | TRUE | `auth.RecentAuthWindow` = 15 minutes; the note names the constant and not the value. | Optional: add "15 minutes". |

## Gaps

- The store failure answer of `ActorLimit` (500 `internal_error`) is only in a test name.
- No Rules section; the guards are described in the table only.

## Diagram check

No diagram in the note.

## Required fixes

None.

## Not checked

- `ClientAddress`, `GuestAuth`, `BearerAuth` bodies were not traced.
