---
title: "Review: pkg-audit"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-audit

Accuracy review of [[pkg-audit]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS WITH FIXES.** 12 claims checked: 1 wrong, 0 imprecise, 0 unverifiable.

The redaction, search and provenance rules are true. One caller is named that does not import the package.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: standard library and uuid (Imports) | TRUE | `go list`. | none |
| 2 | `Store` has five methods, named (Key types) | TRUE | `audit.go#Store`. | none |
| 3 | `TotalCap` is 10,000 (Key types) | TRUE | `const TotalCap = 10000`. | none |
| 4 | 90 days, and 90 days plus one hour (Key types, rule 6) | TRUE | `DetailsSearchMaxDays = 90`; span adds `time.Hour`. | none |
| 5 | Six doors, three credential kinds (Key types, rule 8) | TRUE | `provenance.go`. | none |
| 6 | Eight secret fragments, listed (rule 3) | TRUE | `sensitiveFragments` has exactly those eight. | none |
| 7 | The store fills an empty `Via` from the context (rule 9) | TRUE | `auditstore.Store.Create`. | none |
| 8 | Unknown door or kind is stored null (rule 8) | TRUE | `provenanceColumns` sets `Valid` from `ValidVia` and drops an invalid kind. | none |
| 9 | `Store.Create` ignores the two encode errors (rule 10) | TRUE | `before, _ := marshalMap(...)`. | none |
| 10 | The `Store` comment says implementations must not return errors (Open questions) | TRUE | `audit.go` lines 31-32. | none |
| 11 | "`backend/cmd/server/main.go` and `backend/cmd/server/auditretention.go` import the package" (Who calls it) | WRONG | `auditretention.go` imports `domain/admin` only. The `cmd/server` importers are `main.go`, `resetfactors.go` and `unlock.go`. | See fixes. |
| 12 | `middleware/provenance.go` imports it (Who calls it) | TRUE | grep. | none |

## Gaps

- Rule 3 says "plus a list of suffixes" and does not give them. They are `key` and `pass` (`sensitiveSuffixes`). A rebuilder must have them.
- Who calls it names two server files. Ten import the package: also `credentials_audit.go`, `handler_admin_credentials.go`, `handler_admin_email_templates.go`, `handler_admin_sso.go`, `handler_site_icon.go`, `handler_tickets.go`, `routes.go`, `server.go`. `internal/mcp/server.go` and nine store packages import it too.
- The Tests list omits `audit_siteicon_test.go`.
- `Store.Create` stamps `created_at` with the store clock (`time.Now()`), not the entry time. Not stated.

## Diagram check

No diagram in the note.

## Required fixes

1. Old text:

   ````text
   `backend/cmd/server/main.go` and `backend/cmd/server/auditretention.go` import the package. The retention sweep calls `DeleteOlderThan`
   ````

   New text:

   ````text
   `backend/cmd/server/main.go`, `backend/cmd/server/resetfactors.go` and `backend/cmd/server/unlock.go` import the package. `auditretention.go` does not; the retention sweep reaches `DeleteOlderThan` through a value passed to it
   ````

2. Old text:

   ````text
   plus a list of suffixes
   ````

   New text:

   ````text
   plus the suffixes `key` and `pass`
   ````

## Not checked

- Where the sweep obtains its `DeleteOlderThan` caller was not traced past the import list.
- Store tests need Postgres; read, not run.
