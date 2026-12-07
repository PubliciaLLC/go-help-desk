---
title: "Review: small-screens (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: small-screens (recheck)

Second-pass accuracy review of [[small-screens]] at the pinned commit, after the first review ([[small-screens-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. Each first-round fix was checked in the code and in DESIGN.md, and a new sample was drawn, weighted to the text the fixer added. Image lines and captions were not reviewed.

## Summary verdict

**PASS WITH FIXES.** Both first-round fixes are applied as the first review wrote them. The second is true. The first carries a sentence that the first review supplied and that is false: DESIGN.md does speak of the height of the other sidebar links, in three places. The fixer copied the reviewer's text; the error is the first review's.

Counts: 17 new claims checked, 1 wrong, 0 imprecise, 0 unverifiable. First-round findings: 2 of 2 applied, 1 true, 1 true in part.

Method: code and DESIGN.md read at the worktree HEAD. No test was run. Files opened: `frontend/src/components/Layout.tsx` (`NavItem`, lines 208 to 320, lines 440 to 500); `touchTargets.ts`; `lib/useMediaQuery.ts`; the `md` lines of `TicketListPage.tsx`; `frontend/e2e/mobile-layout.spec.ts` (titles and describes); `after-upgrade.spec.ts` line 69; DESIGN.md at every match for `44 px`, `44px` and `coarse`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Open questions, first: quoted a 44 px sentence as if it were about every navigation link, under the wrong section | replaced with the first review's text | In part. The quoted sentence is in "Ticket list views", is about the view links, and the code agrees (`pointer-coarse:min-h-11`, `Layout.tsx` line 312). But the new sentence "DESIGN.md sets no height for the other navigation links" is false: see N1 |
| 2 | Open questions, fourth: both statements placed in "Small screens" | reworded | Yes. The drawer closing is in "Ticket list views"; "one card per ticket" is in "Small screens" |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | "DESIGN.md sets no height for the other navigation links" (Open questions, first) | WRONG | DESIGN.md, section "The switch": "Targets are 28 px (44 px on a coarse pointer, as elsewhere in the sidebar)". Section "Sidebar": "The link rows are not made any denser. A finger needs their height, and so does the 44 px coarse-pointer rule." Section "Phone layout": the System links "are full height on a coarse pointer". So DESIGN.md treats 44 px on a coarse pointer as the sidebar's rule. The code gives a `NavItem` link 36 px there, by its classes. The original note was right that the two differ; it cited the wrong sentence |
| N2 | The view links reach 44 px and DESIGN.md says so in "Ticket list views" (Open questions, first) | TRUE | DESIGN.md line 1101, under the heading "Ticket list views"; `Layout.tsx` line 312 |
| N3 | A `NavItem` link computes to 36 px on a coarse pointer (rule 6, Open questions) | TRUE | `text-sm` with `py-2`, or `py-1 pointer-coarse:py-2` when dense: 8 + 20 + 8 |
| N4 | The drawer's button is `h-10 w-10` with no coarse-pointer size (Open questions, To rebuild) | TRUE | `Layout.tsx` line 458 |
| N5 | The view links close the drawer (section "Ticket list views"); "one card per ticket" (section "Small screens") (Open questions, fourth) | TRUE | DESIGN.md lines 1101 and 4145 |
| N6 | The drawer is `w-72` and at most 85% of the viewport (rule 2) | TRUE | `w-72 max-w-[85vw]` |
| N7 | The drawer test title (rule 4) | TRUE | `mobile-layout.spec.ts` line 107 |
| N8 | The resize test title (rule 5, edge case 1) | TRUE | Line 131 |
| N9 | Table from `md`, cards below (rule 9) | TRUE | `hidden ... md:block` at line 739; `md:hidden` on the list at line 861 |
| N10 | `matchMedia('(min-width: 768px)')`, wide when there is no `matchMedia` (rule 10) | TRUE | `useMediaQuery('(min-width: 768px)', true)`; the hook returns the fallback |
| N11 | The 390-pixel tests `dashboard` and `ticket detail` (rule 11) | TRUE | Viewport 390 by 844; lines 54 and 78 |
| N12 | The five describes named in rules 12, 13, 15, 19 and edge case 3 | TRUE | Lines 249, 311, 1068, 405 and 461, each character for character |
| N13 | The test `375px` in the server-warnings describe (rule 16) | TRUE | Line 1233 |
| N14 | The wizard test title (rule 17) | TRUE | `after-upgrade.spec.ts` line 69 |
| N15 | Edge cases 2 and 4 test titles | TRUE | Lines 882 and 631 |
| N16 | 11 screenshot files have `mobile` in the name (Interfaces) | TRUE | Counted 11 |
| N17 | The shots were taken at `4109143aecad` (Open questions) | TRUE | `capture.txt`: `sha 4109143aecad8f7e...` |

## Gap list

1. Still open from the first round: where 44 px is not reached on a coarse pointer is stated only as an open question (links 36 px, the drawer button 40 px, Sign out 32 px by `pointer-coarse:h-8`). Sign out is not named in the note at all.
2. Still open: the `sm` rule for admin rows (a row's badge and buttons go on their own line below 640 px).
3. Still open: the top bar's height (`h-14`) and the drawer's hidden title.

## Diagram check

Unchanged and right.

## Required fixes

1. Open questions, first, old: `DESIGN.md sets no height for the other navigation links.` New: `For the other sidebar links DESIGN.md gives no figure of their own, but it treats 44 px on a coarse pointer as the sidebar's rule: section "The switch" says the switch's targets are "44 px on a coarse pointer, as elsewhere in the sidebar", section "Sidebar" names "the 44 px coarse-pointer rule" as a reason not to make the link rows denser, and section "Phone layout" says the System links "are full height on a coarse pointer". The code and DESIGN.md therefore differ for those links.` The rest of the paragraph stands.
2. [[accessibility]] rule 20 repeats the 36 px figure and points here; it needs no change.

## What I could not check

- Image references and captions, as instructed.
- No Playwright suite was run; titles were matched by reading the files.
- The 36 px figure is computed from classes, not measured in a browser.
