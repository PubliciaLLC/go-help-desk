---
title: "Review: adr-0028-no-breaking-changes"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0028-no-breaking-changes

Accuracy review of [[adr-0028-no-breaking-changes]] at the pinned commit.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. One quotation is not verbatim, and one reason is attributed to DESIGN.md that DESIGN does not give. The note is careful to record the disagreement between its sources and not to decide it.

Counts: 14 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: read `.claude/CLAUDE.md` at the pin (section "No breaking changes"), `docs/code-conventions.md` (same section), the headings of `docs/upgrade-notes-1.3.0.md`, `backend/internal/server/ticket_access.go` (`ticketNotFound` and its comment), DESIGN.md sections "MCP Interface" (the #174 paragraph), "Admin-Wide Audit View" (retention), "Closed is terminal and read-only", "Ticket list views" (the default), and `_meta/adr-triage.md` finding F7.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | The CLAUDE.md quotation | Context | TRUE | verbatim: "When extending a feature, existing behavior must not change. Tests that pass before your change must still pass after it. If something must be removed, deprecate with an explicit comment explaining why, then remove in a separate commit." | none |
| 2 | `docs/code-conventions.md` repeats the section with the same text | Context | TRUE | heading "No breaking changes", same paragraph | none |
| 3 | Neither states an exception | Context | TRUE | neither does | none |
| 4 | DESIGN "MCP Interface": 404 not 403 for a ticket the caller may not see; the quoted phrase; #174 | Context | TRUE | DESIGN: "a breaking change to the REST API's published contract, made deliberately in this beta's bug-fix branch rather than deferred to a major version" and "#174" | none |
| 5 | DESIGN "Admin-Wide Audit View": a 365-day default "breaks 'existing behaviour must not change'" | Context | IMPRECISE | The quotation marks claim words DESIGN does not use. DESIGN: "a 365-day default would delete the first year of history ... from a setting the operator never touched (the \"existing behaviour must not change\" rule)". The word "breaks" is the ADR's | Quote DESIGN exactly, or drop the outer quotation marks: DESIGN names the "existing behaviour must not change" rule as the reason |
| 6 | The upgrade notes open with "Breaking changes (read first)" | Context | TRUE | `docs/upgrade-notes-1.3.0.md`: the first second-level heading is "Breaking changes (read first)" | none |
| 7 | Item 2: an absent `closed_reopen_policy` reads as `off` | Decision | TRUE | `ClosedReopenPolicy`; DESIGN's "Closed reopen policy" bullet | The words are in the ticket lifecycle bullet, not in "Closed is terminal and read-only"; fix the citation as in the review of [[adr-0023-closed-is-terminal]] |
| 8 | Item 2: an absent `audit_retention_days` means keep forever | Decision | TRUE | `AuditRetentionDays`; DESIGN | none |
| 9 | Item 2: a ticket-list setting whose key is absent reads as admins only, with no migration | Decision | TRUE | DESIGN "Ticket list views": "**Default: admins only.** The key is absent on every install ... There is **no migration**" | none |
| 10 | Item 3 comes from DESIGN and the upgrade notes; CLAUDE.md does not contain it | Decision | TRUE | as read | none |
| 11 | `ticketNotFound` is the helper that answers not found | Decision | TRUE | `ticket_access.go` `ticketNotFound`; its comment repeats the breaking-change sentence | none |
| 12 | Alternative: "Deferring ... DESIGN rejects it because the leak stays open until then." | Alternatives rejected | IMPRECISE | DESIGN says the change was made "rather than deferred to a major version" and gives no reason there. The reason is in the code comment on `ticketNotFound`: "the probe this closes was judged worse than the break" | Cite the code comment for the reason, and use its words |
| 13 | Open finding F7 in the triage note | Consequences | TRUE | `_meta/adr-triage.md` has finding F7 with this content | none |
| 14 | "No test pins this" | Tests | TRUE | nothing checks that a break is listed in the upgrade notes | none |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". This rule is in "No breaking changes", which is cited separately. The extra line supports nothing; remove it.

`code_sources` is one file (`ticket_access.go`). That is right for the one place item 3 is carried out in code.

## Gaps

1. The note gives three examples of the pattern in item 2 and one of item 3. The upgrade notes' breaking list has many entries; the note says it does not sort them. A reader cannot tell from this ADR how many 1.3.0 breaks there are. One count, or a link to the operations note that lists them, would close this.
2. "Removal is deprecated first" (item 4) has no example. If the codebase has one (the two deprecated reputation settings "read by nothing, still writable" in `settingPolicy` look like one), name it.
3. The decision status question is real and correctly raised as a callout. Nothing to add.

## Diagram check

No diagram in the note.

## Required fixes

1. Fix the retention quotation (claim 5).
2. Re-attribute the reason for not deferring (claim 12).
3. Fix the citation for the `closed_reopen_policy` default (claim 7).

## Could not check

- The first entry of the upgrade notes' breaking list ("an API hardening change that refuses what keys and clients used to do"). The heading was confirmed; the entry text was not read.
