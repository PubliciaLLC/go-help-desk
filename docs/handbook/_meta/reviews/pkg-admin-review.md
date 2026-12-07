---
title: "Review: pkg-admin"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-admin

Accuracy review of [[pkg-admin]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS WITH FIXES.** 13 claims checked: 1 wrong, 0 imprecise, 0 unverifiable.

The settings rules, the importer list and the numbers are true. One open question says DESIGN.md is silent on the ticket-scope default; it is not.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: uuid, four domain packages (audit, auth, notification, ticket) and `internal/antivirus` (Imports) | TRUE | `go list` on `internal/domain/admin` gives exactly these. | none |
| 2 | Eleven server files import the package (Who calls it) | TRUE | grep of the import path in non-test files gives the same eleven names, no more. | none |
| 3 | adminstore, setupstore, three `cmd/server` files and updatecheck import it (Who calls it) | TRUE | Same grep: `auditretention.go`, `main.go`, `unlock.go`, `adminstore.go`, `setupstore.go`, `updatecheck.go`. | none |
| 4 | Five named `Valid...` functions "and four other" (Key types) | TRUE | Ten `Valid` functions exist; `ValidSiteShortName` has its own row, which leaves the five named and four others (three guest-attachment validators and `ValidMaskRequesterNames`). | none |
| 5 | Default site name "Go Help Desk"; short name at most 30 runes (Key types, rule 10) | TRUE | `service.go#DefaultSiteName`, `service.go#SiteShortNameMaxRunes` = 30. | none |
| 6 | A stored ticket-scope value that is not a boolean reads as on (rule 5) | TRUE | `scopeEnforcedFrom` returns true when the JSON is not a boolean or is null. | none |
| 7 | Ticket scope is off when no row is stored (rule 6) | TRUE | `Service.TicketScopeEnforced` returns false on a store error. The same branch covers a row that cannot be read, which the note does not say. | Optional: "off when no row is stored or the row cannot be read". |
| 8 | Scan policy: valid saved value, else `required` with an address, else `off` (rule 7) | TRUE | `Service.AttachmentScanPolicy`. | none |
| 9 | Unrecognised refresh value reads as biweekly (rule 8) | TRUE | `Service.ReputationRefresh` returns `ReputationRefreshBiweekly`. | none |
| 10 | Invalid infected or mismatch handling is refused at save, and the reader falls back to refusing (edge 2) | TRUE | Doc comments on `ValidInfectedHandling` and `ValidMismatchHandling`; `Service.InfectedHandling` reads the key. | none |
| 11 | The antivirus import is layering rule 14 (Imports) | TRUE | Rule 14 of the layering note says exactly this. | none |
| 12 | Machine credentials are never a writer (rule 2) | TRUE | `Writer` has three values: session, step-up, server. Test body `TestSettingPolicy_TheDecisions` not run; name exists. | none |
| 13 | "DESIGN.md does not state one" [a default for ticket scope] (Open questions, second callout) | WRONG | DESIGN.md, section "Groups & Scope": "Visibility: `ticket_scope_enforced`, off by default", with the same reason the code comment gives. | See fixes. |

## Gaps

- The Tests list names 13 of the 16 test files. Missing: `mcp_enabled_test.go`, `site_logo_test.go`, `sla_alerts_test.go`.
- `design_sections` lists only "Admin-Wide Audit View". The package is the settings package; a rebuilder would expect the settings headings of DESIGN.md too.
- The step-up window (rule 3) and the place an unknown key is refused (edge 1) are declared untraced. A rebuilder must read the settings chapter for both.

## Diagram check

No diagram in the note.

## Required fixes

1. Old text:

   ````text
   Confirm that off is still the intended default, since DESIGN.md does not state one.
   ````

   New text:

   ````text
   DESIGN.md states the same default ("Visibility: `ticket_scope_enforced`, off by default", section "Groups & Scope"), so code and specification agree. Delete this callout, or cite the section in rule 6.
   ````

## Not checked

- Test bodies in `settings_policy_test.go` and `snapshot_test.go` were not run; the names exist (checker).
