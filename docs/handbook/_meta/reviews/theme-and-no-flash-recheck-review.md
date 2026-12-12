---
title: "Review: theme-and-no-flash (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: theme-and-no-flash (recheck)

Second-pass accuracy review of [[theme-and-no-flash]] at the pinned commit, after the first review ([[theme-and-no-flash-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. Each first-round fix was checked in the code, and a new sample was drawn, weighted to the text the fixer added. Image lines and captions were not reviewed.

## Summary verdict

**PASS WITH FIXES.** Both first-round fixes are applied and true. The fixer also rewrote rule 13 and added a fourth open question; rule 13 is right in every part. The new open question quotes half of a DESIGN.md sentence.

Counts: 19 new claims checked, 0 wrong, 1 imprecise, 0 unverifiable. First-round findings: 2 of 2 applied, 2 true.

Method: code read at the worktree HEAD. No test was run. Files opened: `frontend/index.html`, `frontend/public/theme-init.js`, `frontend/src/lib/theme.ts`, `frontend/src/store/theme.ts`, `ThemeController.tsx`, `RootShell.tsx`, `lib/publicPaths.ts` whole; `ThemeSwitch.tsx` lines 60 to 96; `backend/internal/server/handler_site_icon.go#shellHeadBlock`; `spa.go` lines 12 to 110; the test titles of `theme.test.ts`, `theme-init.test.ts`, `store/theme.test.tsx`, `Layout.theme-switch.test.tsx`, `RootShell.test.tsx`, `statusColor.test.ts` and `spa_theme_init_test.go`; DESIGN.md, section "The switch".

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Open questions, first: said the two rule sets are not run on the same inputs | reworded | Yes. `theme-init.test.ts` has 13 rows in `cases`; `expected()` is computed from `lib/theme.ts` and compared for class, scheme and colour |
| 2 | Open questions, third: said no test pins the sidebar placement | reworded | Yes. `Layout.theme-switch.test.tsx` has "puts the switch in the same row as Sign out, after it"; `RootShell.test.tsx` has "puts it in the top right corner of the page ..." |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | `index.html` loads `/theme-init.js` in the head, before the module script and before the `ghd:head` block (rule 13) | TRUE | Script at line 16; the block at lines 22 to 25; the module script at line 29, in the body |
| N2 | The server writes its second `theme-color` meta inside that block (rule 13) | TRUE | `shellHeadBlock`: `<meta name="theme-color" content="%s" />` only when `icon != nil`, between the two markers |
| N3 | So the script sees one meta, and in light the first meta stays `#ffffff` until `ThemeController` mounts (rule 13) | TRUE | A classic script sees only what is parsed above it; with one meta the script writes `#ffffff`. On mount `setSystemDark` calls `applyTheme` with no condition, which then finds two metas and copies the last one's colour into the first |
| N4 | The two metas ship as `light dark` and `#ffffff` (rule 13) | TRUE | `index.html` lines 8 and 9 |
| N5 | `/theme-init.js` is served with a content ETag and `no-cache`; the test is `TestSPAHandler_ThemeInitRevalidates` (rule 14) | TRUE | `spa.go` lines 90 to 108; the test is declared at line 47 |
| N6 | 13 pairs (rule 12) | TRUE | Counted 13 rows |
| N7 | 32 px wide and 44 px tall on a coarse pointer (rule 17) | TRUE | `pointer-coarse:h-11 pointer-coarse:w-8` |
| N8 | `SAVED_FOR_MS` is 3000 (rule 20) | TRUE | `ThemeSwitch.tsx` line 19 |
| N9 | The root shell shows the icon form on public pages only (rule 21) | TRUE | `isPublicPath(pathname) && ...` |
| N10 | Storage refused: the page follows the device, a signed-in page the account (edge case 4) | TRUE | `readStored` returns `null`; `adoptServer` calls `show` before `writeStored`, which swallows the failure |
| N11 | A stored `dark` with no `matchMedia` is dark (edge case 6) | TRUE | Test at line 83 of `theme-init.test.ts` |
| N12 | The system-follow tests (edge cases 1 to 3) | TRUE | `store/theme.test.tsx` lines 361, 372 and 390 |
| N13 | The dark navy test (rule 22) | TRUE | `statusColor.test.ts` line 15 |
| N14 | The script accepts only the three values; anything else is `device` (Security notes) | TRUE | `if (p !== 'light' && p !== 'dark') p = 'device'` |
| N15 | `TestSPAHandler_ServesThemeInit` exists (Tests that pin it) | TRUE | Line 20 of `spa_theme_init_test.go` |
| N16 | The failed save puts back the account's value; [[state-stores]] rule 7 has the detail (Open questions, second) | TRUE | `useAuthStore.getState().user?.theme ?? prev`; rule 7 of that note says the same |
| N17 | `PUBLIC_PATHS` has ten entries, the tenth `/connect`; DESIGN.md lists nine pages (Open questions, fourth) | TRUE | Ten entries; DESIGN.md, "The switch", names nine |
| N18 | "DESIGN.md, section "The switch", gives the switch's targets as 28 px" against 32 px by 44 px in the code (Open questions, fourth) | IMPRECISE | DESIGN.md says "Targets are 28 px (44 px on a coarse pointer, as elsewhere in the sidebar)". The code is 28 px square on a fine pointer (`h-7 w-7`), which agrees. The difference is on a coarse pointer only: DESIGN.md says 44 px, the code is 44 px tall and 32 px wide |
| N19 | The mount order in the diagram: `setSystemDark`, then `adoptServer(user.theme)` (Flows) | TRUE | `ThemeController.tsx` |

## Gap list

1. Rule 16 calls the icon form's options "icon buttons". They are radio inputs inside labels.
2. Rule 14 states the code and has no question callout, though DESIGN.md, "No flash of the wrong theme", says the script is served "like any other file". The first review recorded this.
3. Still open from the first round: the CSS rule that reads `data-theme-switching`; the icon form's 28 px size on a fine pointer; the script's size limit in the test.

## Diagram check

Unchanged. The nit from the first round stands: `H->>M: module script` shows the module as part of the head; it is the last element of the body.

## Required fixes

1. Open questions, fourth, old: `gives the switch's targets as 28 px and says the corner switch appears on nine pre-sign-in pages. The code makes the icon option 32 px wide and 44 px tall on a coarse pointer (rule 17)` New: `gives the switch's targets as 28 px, and 44 px on a coarse pointer, and says the corner switch appears on nine pre-sign-in pages. The code agrees on a fine pointer (28 px square). On a coarse pointer it makes the icon option 44 px tall but 32 px wide (rule 17)`

## What I could not check

- No test was run; test titles were matched by reading the files.
- No browser was used; N3 rests on how a parser runs a classic script, and on `applyTheme` as written.
