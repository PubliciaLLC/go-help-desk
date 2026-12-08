---
title: "Review: moc-rebuild"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-rebuild

Accuracy review of [[moc-rebuild]] at the pinned sha. Reviewer: Fable. A map of content holds no rules; it has fewer than twelve claims, so every one was checked.

## Verdict

**PASS.** 8 claims checked: 0 wrong, 0 imprecise, 0 unverifiable.

## Claims

| # | Claim | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The build order has eleven milestones | TRUE | [[rebuild-guide]] has M1 to M11 | none |
| 2 | The milestone names in item 1, in order | TRUE | They match the eleven H3 headings of [[rebuild-guide]] | none |
| 3 | Each milestone ends at its gate in [[rebuild-acceptance]] | TRUE | Each milestone has a `Gate:` line; [[rebuild-acceptance]] has the eleven headings and "Final gate" | none |
| 4 | [[rebuild-acceptance]] says whether each test needs Postgres | TRUE | The DB column | none |
| 5 | The final gate is parity and email goldens and the full suites | TRUE | The final gate table (11 parity tests) and the line after it. The email goldens are in the M7 gate and Rule 4, not in the final gate table | none |
| 6 | [[rebuild-acceptance]] says which test names in DESIGN.md exist | TRUE | Section "Test names in DESIGN.md" | none |
| 7 | Every note below is in [[note-inventory]] | TRUE | Rows `moc-rebuild`, `rebuild-guide`, `rebuild-acceptance` | none |
| 8 | DESIGN.md sections "Tech Stack", "Tests that define done", "9. Tests" exist | TRUE | Headings found in `docs/DESIGN.md` | none |

## Gaps

- [[rebuild-guide]] names "Versioning Roadmap" in its `design_sections`; this map does not list it under related sections.
- The map repeats the phrase "the build order". [[rebuild-guide-review]] finds that the order has undeclared forward dependencies. Nothing in this map needs to change for that.

## Diagram check

No diagram.

## What could not be checked

Nothing.
