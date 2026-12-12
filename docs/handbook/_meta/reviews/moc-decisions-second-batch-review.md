---
title: "Review: moc-decisions, Index rows ADR-0013 to ADR-0028"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-decisions, Index rows ADR-0013 to ADR-0028

Accuracy review of sixteen rows of the Index table in [[moc-decisions]], and of the paragraph below the table as far as it speaks of those rows. The rows for ADR-0001 to ADR-0012 are not covered here.

## Summary verdict

**PASS WITH FIXES** for the sixteen rows: every title, status, date and area agrees with its ADR. Outside the table, three sentences of the same note are out of date and one of them is WRONG as written; they are listed below because they concern these ADRs.

Counts: 21 claims checked (16 rows, 5 statements around them), 1 wrong, 2 imprecise, 0 unverifiable.

Method: each row compared, by script for the title and by reading for the rest, with the H1, the "Decision status", "Date" and "Decided by" lines and the `owner_area` of its ADR file. The dates were checked against `git log` for the commits the ADRs name and against DESIGN.md where the ADR cites DESIGN.

## Rows

| Row | Title equals the ADR's H1 | Status | Date and its source | Area | Verdict |
|---|---|---|---|---|---|
| ADR-0013 | yes | Proposed | 2026-11-29: commit 00e61550, 2026-11-29 | backend, authorisation | TRUE |
| ADR-0014 | yes | Proposed | 2026-11-29: commits 00e61550 and 1725fb8e, both 2026-11-29 | security, authorisation | TRUE |
| ADR-0015 | yes | Proposed | 2026-11-29: commit 00e61550 | backend, authorisation | TRUE |
| ADR-0016 | yes | Proposed | 2026-11-30: commit d9564d6d, 2026-11-30 | backend, testing | TRUE |
| ADR-0017 | yes | Proposed | 2026-11-28: commit a027cbb0, 2026-11-28 | security, API | TRUE |
| ADR-0018 | yes | Proposed | 2026-11-27: commit 907141b5, 2026-11-27 | security, API | TRUE |
| ADR-0019 | yes | Proposed | 2026-11-28: commit 0eae6ddd, 2026-11-28 | security, settings | TRUE |
| ADR-0020 | yes | Proposed | 2026-11-29: commit d0cab37d, 2026-11-29 | security, MCP | TRUE |
| ADR-0021 | yes, apart from code formatting of `/mcp` in the row | Proposed | not recorded: the ADR says so | security, MCP | TRUE |
| ADR-0022 | yes | Proposed | 2026-10-13 (DESIGN, "Decided on #468"): DESIGN has "Decided on #468 (2026-10-13)" | backend, tickets | TRUE |
| ADR-0023 | yes | Proposed | not recorded: DESIGN has "Decided in #349" and no day | backend, tickets | TRUE |
| ADR-0024 | yes | Proposed | 2026-10-14 goal, ruled 2026-10-15: DESIGN has both dates | backend, events | TRUE |
| ADR-0025 | yes | Proposed | not recorded | backend, events | TRUE |
| ADR-0026 | yes | Proposed | 2026-11-03 for the access rule; the other dates not recorded: DESIGN has "Erik, 2026-11-03" | security, audit | TRUE |
| ADR-0027 | yes | Proposed | not recorded | security, SSRF | TRUE |
| ADR-0028 | yes | Proposed | not recorded | backend, compatibility | TRUE |

## Statements around the rows

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | "A plain date is the day the decision first appears in source, not the day it was taken; the ADR body names the commit." | paragraph under the table | TRUE for ADR-0013 to ADR-0020 | each of those eight ADR headers names its commit and says the decision day is not recorded | none |
| 2 | "An owner ruling is cited for ADR-0009, ADR-0013 (the principle), ADR-0020, ADR-0021, ADR-0024 and ADR-0026 (the access rule). Every other ADR names no decider, or says it is not recorded." | paragraph under the table | TRUE for the sixteen | ADR-0013, 0020, 0021, 0024, 0026 cite the owner; 0014 to 0019, 0022, 0023, 0025, 0027, 0028 say not recorded | none |
| 3 | "The next free number is ADR-0005, and triage assigns it." | How decisions are numbered | **WRONG** | ADR-0005 to ADR-0028 exist in this folder, and ADR-0029 and ADR-0030 are named as planned in the same note. The next free number is ADR-0031 | "The next free number is ADR-0031." |
| 4 | "Further ADRs (about 24, work packages K1-K3) are named after triage and added here" | Notes | IMPRECISE | the 24 further ADRs (0005 to 0028) are written and listed above this sentence | Delete the sentence, or say what is still to come (ADR-0029 and ADR-0030) |
| 5 | "Every ADR starts Proposed, including the four above." | Proposed to Accepted | IMPRECISE | there are 28 above, not four | "including the four that come from CLAUDE.md" |

## Gaps

1. The table has a "Date and its source" column, but for ADR-0013 to ADR-0020 the cell holds the date only; the source is in the paragraph below. That is consistent and explained. A reader who sorts the table loses the explanation.
2. The dates of ADR-0021, ADR-0025 and ADR-0027 are "not recorded" although each has a first commit in source, the measure the other rows use. The MOC explains "not recorded" as "neither source gives a day". Either apply the first-in-source date to all, or say these three chose not to.
3. Several ADR verdicts in this batch are FAIL (see the reviews of ADR-0013, 0014, 0021, 0026 and 0027). None of the failures changes a title, a date or an area, so no row needs a change when they are fixed.

## Required fixes

1. "How decisions are numbered": the next free number (statement 3).
2. Remove or rewrite the "Further ADRs (about 24 ...)" sentence (statement 4).
3. "including the four above" (statement 5).
4. Optional: write `/mcp` the same way in the ADR-0021 row and in the ADR's title.

## Could not check

- The rows for ADR-0001 to ADR-0012 and the rest of the note; they belong to another review.
