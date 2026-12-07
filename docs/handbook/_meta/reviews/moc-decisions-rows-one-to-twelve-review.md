---
title: "Review: moc-decisions, index rows for ADR-0001 to ADR-0012"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-decisions, index rows for ADR-0001 to ADR-0012

Accuracy review of the first twelve rows of the Index table in [[moc-decisions]], the matching lines of its Notes list, and the paragraphs that describe them, at the pinned sha. Reviewer: Fable. The rows for ADR-0013 to ADR-0028 are outside this review. This record has its own file name so that a review of the other rows cannot overwrite it.

## Verdict

**PASS WITH FIXES** for the twelve rows. 53 claims checked: 2 wrong, 3 imprecise, 0 unverifiable. Each row's title, status and date were compared with the ADR body, and each date with git or DESIGN.md.

## Claims

Per row, three claims were checked: the title equals the ADR's H1, the decision status is Proposed in the ADR body, and the date equals the ADR body's date and that date's source holds.

| Row | Title | Status | Date and source | Verdict |
|---|---|---|---|---|
| ADR-0001 | matches | Proposed | 2026-09-12; commit e67f74f7 is that day and is where the comment first appears | TRUE x3 |
| ADR-0002 | matches | Proposed | 2026-09-12 matches the ADR body, but the body's source is wrong: the behaviour and its comment are in the initial commit bd4dc33b (2026-04-10). See the review of ADR-0002 | TRUE x2, WRONG x1 |
| ADR-0003 | matches | Proposed | 2026-09-12; commit a00efa84 | TRUE x3 |
| ADR-0004 | matches | Proposed | 2026-09-23; commit 8574a4b4 | TRUE x3 |
| ADR-0005 | matches | Proposed | 2026-09-28, decider not recorded; commit c575c4ed | TRUE x3 |
| ADR-0006 | matches | Proposed | 2026-09-13, decider not recorded; commit f80295b1 | TRUE x3 |
| ADR-0007 | matches | Proposed | 2026-11-30, decider not recorded; commit f3362c0c | TRUE x3 |
| ADR-0008 | matches | Proposed | "2026-04-10 for API keys"; commit bd4dc33b. The ADR body names three later commits for the rest of the rule, which the row does not show; acceptable in a table cell | TRUE x3 |
| ADR-0009 | matches | Proposed | owner approval 2026-11-26 per DESIGN; first in source 2026-11-28, commit dc91f0d8. DESIGN.md, "A credential's life follows its owner's (C-03, F5)": "Approved by the owner (2026-11-26)" | TRUE x3 |
| ADR-0010 | matches the ADR's H1, and the H1's second half ("removing access never does") does not match the code: five removal routes ask for a fresh proof. See the review of ADR-0010 | Proposed | 2026-11-28, decider not recorded; commit aedad10a | IMPRECISE x1, TRUE x2 |
| ADR-0011 | matches | Proposed | 2026-11-11, decider not recorded; commit 7e940847 | TRUE x3 |
| ADR-0012 | matches (the row adds code formatting to `instance_secrets`) | Proposed | 2026-10-13, decider not recorded; commit 739016fe | TRUE x3 |

Other claims in the note that concern these twelve:

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 37 to 48 | The twelve lines of the Notes list link the right files and summarise the titles | TRUE x11, IMPRECISE x1 | All twelve wikilinks resolve to the files in `95-decisions/`. The ADR-0011 line says "Every rate limit counts in Postgres", dropping "on a client", which the ADR's title and its question depend on | Use the ADR's title |
| 49 | "A plain date is the day the decision first appears in source, not the day it was taken; the ADR body names the commit" (paragraph under the table) | TRUE | True of ADR-0001 and ADR-0003 to ADR-0008 and ADR-0010 to ADR-0012; ADR-0002's commit is the wrong one (row above) | none here |
| 50 | "An owner ruling is cited for ADR-0009 ..." and every other ADR of these twelve names no decider (same paragraph) | TRUE | ADR-0009 quotes DESIGN's approval sentence; the other eleven say "not recorded" | none |
| 51 | "`.claude/CLAUDE.md` at the pinned sha has seven bullets ... ADR-0001 to ADR-0004 come from bullets 1, 2, 3 and 5 ... Bullet 4 is the `writeAuditEntry` exception, ADR-0005" (How decisions are numbered) | TRUE | `.claude/CLAUDE.md` at the pin: Server, Close, Atomic, writeAuditEntry, attachments, last-administrator guard, CIRCL. Seven, in that order | none |
| 52 | "The next free number is ADR-0005, and triage assigns it." (How decisions are numbered) | WRONG | ADR-0005 to ADR-0028 exist as files and index rows in this same note, and ADR-0029 and ADR-0030 are listed as planned. The next free number is ADR-0031 | See required fix 2 |
| 53 | "Further ADRs (about 24, work packages K1-K3) are named after triage and added here" (Notes) | IMPRECISE | The 24 are already in the list above this sentence (ADR-0005 to ADR-0028) | Delete the sentence or rewrite it in the past tense |

Totals: 36 row claims, 12 Notes lines and 5 other statements. Wrong: the source of ADR-0002's date, and the next free number. Imprecise: the ADR-0010 title, the ADR-0011 Notes line, and the "Further ADRs" sentence.

## Gaps

- Rows ADR-0001 to ADR-0004 give a bare date. Rows ADR-0005 onward add "(decider not recorded)". The paragraph under the table covers it, but the four should read the same as the rest.
- The table has no column for the note's review verdict. After this round five of the twelve (ADR-0006, ADR-0007, ADR-0008, ADR-0010 and ADR-0011) are failed and returned to their writer; a reader of the index cannot tell.
- "Every ADR starts Proposed, including the four above" still reads as if only four existed.

## Diagram check

No diagram.

## Required fixes

1. Index row ADR-0002. Old: `2026-09-12`. New: `2026-04-10 (initial commit; called a recorded decision from 2026-09-12)`, once the ADR body is corrected.
2. "How decisions are numbered", last sentence. Old: `The next free number is ADR-0005, and triage assigns it.` New: `The next free number is ADR-0031.`
3. Notes list, ADR-0011. Old: `Every rate limit counts in Postgres, per key window, and fails closed.` New: `Every rate limit on a client counts in Postgres, per key window, and fails closed.` Revisit after the ADR's fail-closed exception is written in.
4. Notes list, last paragraph. Remove or rewrite `Further ADRs (about 24, work packages K1-K3) are named after triage and added here and to [[note-inventory]].`
5. Index row and Notes line for ADR-0010: follow whatever title the ADR takes after its review.

## Not checked

- Rows ADR-0013 to ADR-0028 and the statements about ADR-0020 to ADR-0026.
- The planned ADR-0029 and ADR-0030 lines.
- `adr-candidates` and `adr-triage` in the meta folder.
