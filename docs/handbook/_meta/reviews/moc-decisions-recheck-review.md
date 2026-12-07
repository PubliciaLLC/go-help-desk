---
title: "Review: moc-decisions (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: moc-decisions (recheck)

Second-pass accuracy review of the whole of [[moc-decisions]] at the pinned commit, after the two first-round records ([[moc-decisions-rows-one-to-twelve-review]] and [[moc-decisions-second-batch-review]]). Reviewer: Fable. This pass covers all 28 rows, the Notes list and the paragraphs around them.

## Verdict

**FAIL** under the zero-tolerance rule: one cell is wrong. The ADR-0021 row gives the date as "not recorded", and the ADR body now gives 2026-11-27 with its commit. Every first-round finding is fixed and each fix is true. 151 claims checked: 1 wrong, 1 imprecise, 1 unverifiable. The repair is one cell and one sentence; nothing else in the note needs a change.

## First-round findings

| Source | Finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| Rows 1 to 12, fix 1 | ADR-0002 date source | yes | TRUE | Row: "2026-04-10 (initial commit; called a recorded decision from 2026-09-12 ...)". `git log`: bd4dc33b is 2026-04-10, 0047230f is 2026-09-12; the ADR body says the same |
| Both, next free number | "The next free number is ADR-0005" | yes | TRUE | Now ADR-0031. Files ADR-0001 to ADR-0028 exist; [[note-inventory]] lists ADR-0029 and ADR-0030 as planned and nothing higher |
| Rows 1 to 12, fix 3 | ADR-0011 Notes line dropped "on a client" | yes | TRUE | The line now equals the ADR's H1 |
| Both | "Further ADRs (about 24 ...)" sentence | yes | TRUE | Removed |
| Rows 1 to 12, fix 5 | ADR-0010 title | yes | TRUE | Row and Notes line equal the ADR's current H1: "... disabling an account never does" |
| Second batch, 5 | "including the four above" | yes | TRUE | Now "including the four that come from CLAUDE.md" |
| Rows 1 to 12, gap | Rows ADR-0001 to ADR-0004 lacked "(decider not recorded)" | yes | TRUE | All four ADR headers say the decider is not recorded |
| Second batch, gap 2 | ADR-0021, ADR-0025 and ADR-0027 say "not recorded" though each has a first commit | no | n/a | ADR-0021 has since taken its first-in-source date, which makes its row wrong (claim 1 below). ADR-0025, ADR-0027 and ADR-0028 still say "not recorded" in their bodies; see claim 2 |

## New claims

Per row, four things were compared with the ADR file: the title with the H1 (by script, ignoring code formatting), the decision status, the date cell with the body's Date line, and the area with `owner_area`. Each date's source was then checked independently: commit dates with `git log`, DESIGN dates by search.

| Rows | Title | Status | Date | Area | Verdict |
|---|---|---|---|---|---|
| ADR-0001 to ADR-0020 | all equal | all Proposed | all equal the body; commits e67f74f7, bd4dc33b, a00efa84, 8574a4b4, c575c4ed, f80295b1, f3362c0c, dc91f0d8, aedad10a, 7e940847, 739016fe, 00e61550, 1725fb8e, d9564d6d, a027cbb0, 907141b5, 0eae6ddd and d0cab37d carry the stated days and are ancestors of the pin; "Approved by the owner (2026-11-26)" is in DESIGN | all agree | TRUE x80 |
| ADR-0021 | equal | Proposed | **row says "not recorded"; the body says "2026-11-27 (the connection rules first appear in source in commit 5938fb05 ...)"**, and 5938fb05 is dated 2026-11-27 | agrees | TRUE x3, WRONG x1 |
| ADR-0022 to ADR-0028 | all equal | all Proposed | all equal the body; DESIGN has "Decided on #468 (2026-10-13)", "in Erik's words (2026-10-14)", "Ruled by Erik, 2026-10-15" and "Erik, 2026-11-03" | all agree | TRUE x28 |

Statements outside the table:

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | ADR-0021: "not recorded" (Index) | **WRONG** | See the row above. The ADR was changed after its first review and the index was not | `2026-11-27 (decider: owner, per DESIGN)` or simply `2026-11-27`, to match the body |
| 2 | ""Not recorded" means neither source gives a day." (paragraph under the table) | IMPRECISE | For ADR-0023 it holds (DESIGN says "Decided in #349" with no day). For ADR-0025, ADR-0027 and ADR-0028 a first-in-source day exists in git, as it does for every other row; those ADR bodies did not look it up. The sentence explains the cells as if no day could be found | ""Not recorded" means the ADR body gives no day: DESIGN states none, and the ADR does not name a first commit." Or give those three rows their first-in-source day |
| 3 | A date marked DESIGN: ADR-0022, ADR-0024 and ADR-0026; ADR-0009's approval date is DESIGN's too (same paragraph) | TRUE | The four DESIGN strings above | none |
| 4 | An owner ruling is cited for ADR-0009, ADR-0013, ADR-0020, ADR-0021, ADR-0024 and ADR-0026; every other ADR names no decider or says not recorded (same paragraph) | TRUE | The 28 "Decided by" lines were read: those six cite the owner; the other 22 say not recorded | none |
| 5 | The 28 Notes lines link the right files and give the titles | TRUE x28 | 26 equal the H1; ADR-0001 and ADR-0004 are reworded with the same meaning. All 28 files exist | none |
| 6 | ADR-0029 (planned): the last-administrator guard does not cover credentials; it gains a fourth case with passwordless sign-in | TRUE | `.claude/CLAUDE.md` at the pin, sixth bullet: "The guard grows its fourth case in the change that introduces passwordless" | none |
| 7 | ADR-0029: "Owner call needed." | UNVERIFIABLE | Neither CLAUDE.md nor `adr-triage` says so in those words | Drop the sentence or say where the call is recorded |
| 8 | ADR-0030 (planned): CIRCL hashlookup's `KnownMalicious` field is read by nothing, on purpose | TRUE | CLAUDE.md at the pin, seventh bullet, same words | none |
| 9 | CLAUDE.md at the pinned sha has seven bullets; the checkout on `main` has four (How decisions are numbered) | TRUE | Seven at the pin (Server, Close, Atomic, writeAuditEntry, attachments, last-administrator guard, CIRCL); `git show main:.claude/CLAUDE.md` has four | none |
| 10 | ADR-0001 to ADR-0004 come from bullets 1, 2, 3 and 5; bullet 4 is ADR-0005; the last two are the planned ADR-0029 and ADR-0030 | TRUE | Bullet order above; the three ADR titles match their bullets | none |
| 11 | The next free number is ADR-0031 | TRUE | See first-round table | none |
| 12 | Every note below is listed in [[note-inventory]] | TRUE | 30 `adr-` rows in the inventory (28 draft, 2 planned), plus `adr-candidates` and `moc-decisions` | none |
| 13 | Every ADR is Proposed; only the owner sets Accepted | TRUE | All 28 bodies say "Decision status: Proposed"; [[conventions#Status values]] states the rule | none |

Totals: 112 row cells (1 wrong), 28 Notes lines (claim 5) and 11 other statements (claims 2 to 4 and 6 to 13; claim 1 is the wrong row cell) make 151 claims: 1 wrong, 1 imprecise, 1 unverifiable.

## Number recounts

- Index rows: 28. ADR files in `95-decisions/`: 28, plus this map. Notes lines: 28 written, 2 planned, 1 pointer to `adr-candidates`.
- CLAUDE.md bullets at the pin: 7. On `main`: 4.
- Next free number: ADR-0031.

## Gaps

1. The table still has no column for a note's review state. After this round at least ADR-0027 is failed a second time; a reader of the index cannot tell. That is a design choice, not an error.
2. ADR-0021's title has `/mcp` in code formatting in the row and plain in the ADR's H1. Harmless.

## Diagram check

No diagram.

## Required fixes

1. Index, ADR-0021, date cell. Old: `not recorded`. New: `2026-11-27`.
2. Paragraph under the table: reword the "Not recorded" sentence (claim 2), or date ADR-0025, ADR-0027 and ADR-0028 by their first commit.
3. Notes, ADR-0029: drop "Owner call needed." or cite where it is recorded.

## Could not check

- Whether the other reviewers' second-pass findings will change any ADR title or date again; the rows were compared with the ADR files as they stood when this record was written.
