---
title: "Review: small-screens"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: small-screens

Accuracy review of [[small-screens]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 20 claims checked: 1 wrong, 1 imprecise, 0 unverifiable.

The breakpoint, the drawer, the touch classes and the e2e titles all match. The first open question reports a disagreement between DESIGN.md and the code that is not there: the quoted sentence is about the ticket view links, which do reach 44 px, and it stands under another heading. Image references were checked for structure only.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The sidebar is permanent from `md` (48rem); below it a drawer with the same content (rule 1) | TRUE | `Layout.tsx`: `aside` with `hidden ... md:flex`; the top bar and the Radix dialog with `md:hidden`; both render `SidebarContent`. | none |
| 2 | The drawer is `w-72` and at most 85% of the viewport, with an overlay (rule 2) | TRUE | `w-72 max-w-[85vw]`; `Dialog.Overlay`. | none |
| 3 | The button is labelled "Open navigation menu" (rule 3) | TRUE | `aria-label` at line 457. | none |
| 4 | A link followed in the drawer closes it (rule 4) | TRUE | `onNavigate={() => setDrawerOpen(false)}` passed to `SidebarContent`. | none |
| 5 | Resizing past `md` closes an open drawer (rule 5) | TRUE | The effect on `matchMedia('(min-width: 48rem)')`. | none |
| 6 | Admin section buttons and ticket view links are at least 44 px on a coarse pointer; `NavItem` computes to 36 px (rule 6) | TRUE | `pointer-coarse:min-h-11` at lines 221, 249 and 312; `NavItem`: `dense ? 'py-1 pointer-coarse:py-2' : 'py-2'` with `text-sm`. | none |
| 7 | Row actions are always shown and 44 px square on a coarse pointer (rule 7) | TRUE | `touchTargets.ts`: `min-h-11`, `min-w-11`, `pointer-coarse:opacity-100`. | none |
| 8 | The sidebar switch: 44 px tall, 32 px segments on a coarse pointer (rule 8) | TRUE | `ThemeSwitch.tsx`. | none |
| 9 | The list is a table from `md` and cards below; the bulk bar is `md` and up (rule 9) | TRUE | `TicketListPage.tsx` lines 604, 739, 861. | none |
| 10 | `matchMedia('(min-width: 768px)')`, wide by default (rule 10) | TRUE | `useMediaQuery('(min-width: 768px)', true)`. | none |
| 11 | The four pages fit at 390 pixels (rule 11) | TRUE | `mobile-layout.spec.ts`: viewport 390 by 844; tests `dashboard`, `ticket list (staff)`, `ticket list (reporter)`, `ticket detail`, `new ticket (staff)`, `new ticket (reporter)`. | none |
| 12 | Header actions on their own row below `md`, checked per width (rule 13) | TRUE | The describe `#480` runs at 320, 360, 375, 414 and 767. | none |
| 13 | Admin pages fit at 320 and 375 px (rule 15) | TRUE | The describe `#522: admin pages fit a phone` loops `[320, 375]`. | none |
| 14 | The Hide button check is the test `375px` in its describe (rule 16) | TRUE | Lines 1233 and 1236. | none |
| 15 | The wizard at 320 px (rule 17) | TRUE | `after-upgrade.spec.ts` line 69. | none |
| 16 | The top bar's button is 40 pixels (To rebuild) | TRUE | `h-10 w-10`. | none |
| 17 | 11 screenshots have `mobile` in their name; seven are not shown, as listed (Interfaces, Open questions) | TRUE | Counted 11 in `assets/screenshots/`; the note shows 25, 23, 24 and 46; the seven listed are the rest. | none |
| 18 | The shots were taken at `4109143aecad`, an ancestor of the pinned sha (Open questions) | TRUE | `capture.txt`; `git merge-base --is-ancestor` holds. | none |
| 19 | DESIGN.md, section "Small screens", says "each link is at least 44px tall on a coarse pointer", and the ordinary drawer links are 36 px, so the two disagree (Open questions, first) | WRONG | The sentence is in DESIGN.md under "Ticket list views", in the paragraph that begins **Small screens.**, and reads: "The views are in the navigation drawer below `md` ...; each link is at least 44 px tall on a coarse pointer and closes the drawer when followed." Its subject is the view links. Those have `pointer-coarse:min-h-11` (`Layout.tsx` line 312), which is 44 px. The section headed "Small screens" does not hold the sentence. No disagreement is shown. | See fix 1. |
| 20 | DESIGN.md's "Small screens" section says the drawer's links close it when followed, and "one card per ticket" (Open questions, fourth) | IMPRECISE | "one card per ticket" is in "Small screens". The closing of the drawer is in the "Ticket list views" paragraph quoted above, not in that section. | See fix 2. |

## Gaps a rebuilder would have to guess

- The top bar's other contents (the brand, its height `h-14`) and the page padding (`p-4`, `md:p-6`, `max-w-5xl`).
- The drawer's accessible name (a visually hidden title, "Navigation"); it is in [[accessibility]] and worth one line here.
- Where 44 px is not reached on a coarse pointer, stated as a rule and not only as an open question: `NavItem` links (36 px), the drawer button (40 px), Sign out (`pointer-coarse:h-8`, 32 px).
- The `sm` breakpoint rules DESIGN.md gives for admin rows (a row's badge and buttons go on their own line below 640 px) are not in the note.
- Rule 12 and rule 19 have no `test:` citation because the titles are generated; one fixed title from each describe would do (for example the `375px` form used in rule 16).

## Diagram check

The flowchart matches `Layout.tsx` and `TicketListPage.tsx`.

## DESIGN.md and the code

- The disagreement the note reports (44 px navigation links) is **not confirmed**: see claim 19.
- No other disagreement found in the "Small screens" section: the 390-pixel rule, the drawer, the card list, `wrap-anywhere` down to 320 pixels and the admin pages at 320 pixels all match the code and the e2e spec.

## Required fixes

1. Open questions, first: replace the paragraph with a statement of fact, for example: `DESIGN.md, section "Ticket list views" (the paragraph "Small screens."), says each ticket view link is at least 44 px tall on a coarse pointer; the code agrees (`pointer-coarse:min-h-11`). DESIGN.md sets no height for the other navigation links. By computing the classes they are 36 px, the drawer's button is 40 px, and no test measures either. Whether they should reach 44 px is for the owner to say.`
2. Open questions, fourth, old: `The DESIGN's "Small screens" section says the drawer's links close it when followed, and that the ticket list is "one card per ticket" below `md`.` New: `DESIGN.md says the view links close the drawer when followed (section "Ticket list views") and that the ticket list is "one card per ticket" below `md` (section "Small screens").`
3. [[accessibility]] rule 20 repeats the 36 px figure and points here; keep the two in step after fix 1.

## Not checked

- Image references and captions: structure only, by the checker, as instructed.
- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The 36 px figure is computed from classes, as the note says; it was not measured in a browser.
- Edge cases 2 and 4 were matched to test titles; their bodies were not read.
