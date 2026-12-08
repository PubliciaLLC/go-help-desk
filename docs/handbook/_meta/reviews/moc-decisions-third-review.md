---
title: "Review: moc-decisions (third pass)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-decisions (third pass)

Third-pass accuracy review of [[moc-decisions]] at the pinned sha, after [[moc-decisions-recheck-review]]. Reviewer: Fable. Every one of the 28 Index rows was compared with the title, decision status, date line, decided-by line and `owner_area` of its ADR file; the paragraph under the table, the numbering section and the two commits it names were checked against git and against `.claude/CLAUDE.md` at the pinned sha.

## Verdict

**FAIL**, on the letter of the zero-tolerance rule this pass was given. 28 rows (112 cells) and 14 further statements checked: 1 wrong, 1 imprecise, 0 unverifiable. Both recheck findings are fixed and true. Every Index row agrees with its ADR.

The one wrong statement is a count: "Every ADR starts Proposed, including the four that come from CLAUDE.md." Five ADRs come from `.claude/CLAUDE.md` at the pinned sha, and the note's own numbering section says so. The fix is one word. The words "the four that come from CLAUDE.md" were proposed by an earlier review ([[moc-decisions-second-batch-review]], statement 5) and passed by the recheck; the author followed the reviewer. The coordinator may judge that this does not merit another rewrite; the rule as given says FAIL.

## Recheck findings

| Recheck item | Fixed? | Is the new text true? | Evidence |
|---|---|---|---|
| Claim 1 (wrong): the ADR-0021 row said "not recorded" | Yes | Yes | Row: `2026-11-27`. ADR body: "2026-11-27 (the connection rules first appear in source in commit 5938fb05 ...)"; the commit is dated 2026-11-27 |
| Claim 2 (imprecise): ""Not recorded" means neither source gives a day" | Yes | Yes | Now "the ADR body gives no day: DESIGN states none, and the ADR does not name a first commit", with the two first commits that exist in git named. See statements 5 to 7 |

## Index rows against the ADR files

Checked for each row: title, decision status, date and its source, area.

| Row | Title | Status | Date cell against the ADR's Date line | Area against `owner_area` |
|---|---|---|---|---|
| ADR-0001 | equal | Proposed | 2026-09-12: equal (commit e67f74f7) | backend: agrees |
| ADR-0002 | equal | Proposed | 2026-04-10, called a recorded decision from 2026-09-12: equal | backend: agrees |
| ADR-0003 | equal | Proposed | 2026-09-12: equal | backend: agrees |
| ADR-0004 | equal | Proposed | 2026-09-23: equal | security: agrees |
| ADR-0005 | equal | Proposed | 2026-09-28: equal | backend: agrees |
| ADR-0006 | equal | Proposed | 2026-09-13: equal | security: agrees |
| ADR-0007 | equal | Proposed | 2026-11-30: equal | security: agrees |
| ADR-0008 | equal ("with two exceptions") | Proposed | 2026-04-10 for API keys: equal | security: agrees |
| ADR-0009 | equal | Proposed | owner approval 2026-11-26, first in source 2026-11-28: equal | security: agrees |
| ADR-0010 | equal | Proposed | 2026-11-28: equal | security: agrees |
| ADR-0011 | equal | Proposed | 2026-11-11: equal; commit 7e940847 is dated 2026-11-11 | backend: agrees |
| ADR-0012 | equal | Proposed | 2026-10-13: equal | security: agrees |
| ADR-0013 | equal | Proposed | 2026-11-29: equal; commit 00e61550 is dated 2026-11-29 | backend: agrees |
| ADR-0014 | equal | Proposed | 2026-11-29: equal | security: agrees |
| ADR-0015 | equal | Proposed | 2026-11-29: equal | backend: agrees |
| ADR-0016 | equal | Proposed | 2026-11-30: equal | backend: agrees |
| ADR-0017 | equal | Proposed | 2026-11-28: equal | security: agrees |
| ADR-0018 | equal | Proposed | 2026-11-27: equal | security: agrees |
| ADR-0019 | equal | Proposed | 2026-11-28: equal | security: agrees |
| ADR-0020 | equal | Proposed | 2026-11-29: equal | security: agrees |
| ADR-0021 | equal | Proposed | 2026-11-27: equal; commit 5938fb05 is dated 2026-11-27 | security: agrees |
| ADR-0022 | equal | Proposed | 2026-10-13 (DESIGN, "Decided on #468"): equal | backend: agrees |
| ADR-0023 | equal | Proposed | not recorded: equal | backend: agrees |
| ADR-0024 | equal | Proposed | 2026-10-14 goal, ruled 2026-10-15: equal | backend: agrees |
| ADR-0025 | equal | Proposed | not recorded: equal | backend: agrees |
| ADR-0026 | equal | Proposed | 2026-11-03 for the access rule; the rest not recorded: equal | security: agrees |
| ADR-0027 | equal | Proposed | 2026-09-14: equal; commit f9bd8ff3 is dated 2026-09-14. The row was "not recorded" before the ADR was rewritten and now follows it | security: agrees |
| ADR-0028 | equal | Proposed | not recorded: equal | backend: agrees |

28 rows, 28 ADR files in the folder, 28 links under "Notes" plus two planned and the candidates line. No row is missing and none is extra.

## Other statements

| # | Statement (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Every ADR is Proposed (intro) | TRUE | All 28 bodies carry "Decision status: Proposed" | none |
| 2 | Every note below is listed in the note inventory (intro) | TRUE | 30 `adr-` rows in `note-inventory.md`; ADR-0029 and ADR-0030 are `planned` | none |
| 3 | A plain date is the day the decision first appears in source; the ADR body names the commit | TRUE | Every plain-date row's Date line names a commit (rows 1 to 8, 10 to 21, 27) | none |
| 4 | A date marked DESIGN: ADR-0022, ADR-0024, ADR-0026; ADR-0009's approval date is DESIGN's too | TRUE | The four Date lines quote DESIGN | none |
| 5 | "Not recorded" means the ADR body gives no day; for ADR-0023 DESIGN says only "Decided in #349" | TRUE | Date lines of ADR-0023, ADR-0025 and ADR-0028 | none |
| 6 | The per-channel outbox rows of ADR-0025 first appear in commit cbe98585 (2026-10-16, #510) | TRUE | `git log -1 cbe98585`: 2026-10-16, "#506: one change, one event (transactional outbox, one delivery per hook) (#510)". Whether an earlier commit holds per-channel rows was not searched | none |
| 7 | The "No breaking changes" rule of ADR-0028 first appears in `.claude/CLAUDE.md` in commit 1760c785 (2026-04-11) | TRUE | `git log -S"No breaking changes"` on the file: the oldest commit is 1760c785, 2026-04-11, which is also the commit that adds the file | none |
| 8 | An owner ruling is cited for ADR-0009, ADR-0013, ADR-0020, ADR-0021, ADR-0024 and ADR-0026; every other ADR names no decider or says it is not recorded | TRUE | The 28 decided-by lines: those six cite the owner; the other 22 say "not recorded" | none |
| 9 | "The table has no decided-by column" | IMPRECISE | True of the columns. But rows ADR-0001 to ADR-0012 carry "(decider not recorded)" or the owner inside the date cell, and of rows ADR-0013 to ADR-0028 only ADR-0024 and ADR-0026 mention the owner; the other fourteen carry nothing about the decider, the owner-decided ADR-0013, ADR-0020 and ADR-0021 included. A reader of the table alone sees "decider not recorded" on eleven rows and may take the silence of the fourteen to mean something | Take the decider out of the date cells, or put it in all 28 |
| 10 | `.claude/CLAUDE.md` at the pinned sha has seven bullets under "Recorded architecture decisions"; the checkout on `main` has four | TRUE | Seven bullets in the worktree file (lines 5, 12, 15, 17, 46, 59, 81 of the section); four in the `main` checkout |  none |
| 11 | ADR-0001 to ADR-0004 come from bullets 1, 2, 3 and 5; bullet 4 is the `writeAuditEntry` exception, ADR-0005; the last two bullets are the planned ADR-0029 and ADR-0030 | TRUE | Bullets in order: concrete pointers, `Close`, `Atomic`, `writeAuditEntry`, attachments, the last-administrator guard, CIRCL `KnownMalicious` | none |
| 12 | The next free number is ADR-0031 | TRUE | Highest written is ADR-0028; ADR-0029 and ADR-0030 are planned | none |
| 13 | "Every ADR starts Proposed, including the four that come from CLAUDE.md." (Proposed to Accepted) | **WRONG** | Five ADRs come from `.claude/CLAUDE.md` at the pinned sha: ADR-0001 to ADR-0005. The numbering section two paragraphs above says bullets 1, 2, 3 and 5 give ADR-0001 to ADR-0004 and bullet 4 gives ADR-0005, and the body of ADR-0005 says "The `.claude/CLAUDE.md` bullet that records it". "Four" is the count for the `main` checkout, which the note itself sets aside. The first half of the sentence is true | Required fix 1 |
| 14 | The note's status is separate from the decision status | TRUE | Conventions, "Status values" | none |

## Number recounts

- Index rows: 28. ADR files: 28. Notes list: 28, plus two planned and one candidates line.
- Seven CLAUDE.md bullets at the pinned sha; four on `main`.
- ADRs that come from CLAUDE.md bullets: five (the note says four in one place and shows five in another).
- Owner-ruling ADRs: six named, six found.
- "Not recorded" date rows: three (ADR-0023, ADR-0025, ADR-0028). "For two of these a first commit exists": two named, both commits exist with the stated dates.

## Gaps

- The link text for ADR-0001 says "concrete *Service pointers" and for ADR-0004 "download-only; there is no previewer"; the titles say "concrete service pointers" and "download-only, with no previewer". The meaning is the same.
- The paragraph under the table is long and carries six separate facts; a reader looking for one decider has to read all of it.

## Diagram check

No diagram in the note.

## Required fixes

1. Proposed to Accepted. Old: `Every ADR starts Proposed, including the four that come from CLAUDE.md.` New: `Every ADR starts Proposed, including the five that come from CLAUDE.md (ADR-0001 to ADR-0005).`
2. Index (statement 9): make the date cells uniform about the decider, either none or all 28.

## Open questions in the note

None.

## Not checked

- The `Sources` and bodies of the 23 ADRs outside this pass were read only for their title, status, date, decided-by and `owner_area` lines. Whether each of those dates is itself right was not re-traced, except for ADR-0008, ADR-0011, ADR-0013, ADR-0021 and ADR-0027, whose commits were checked in their own third-pass records.
- Whether `design-map` maps every DESIGN.md heading.
- Whether an earlier commit than cbe98585 holds per-channel outbox rows.
