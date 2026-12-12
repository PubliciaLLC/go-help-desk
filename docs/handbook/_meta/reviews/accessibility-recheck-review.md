---
title: "Review: accessibility (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: accessibility (recheck)

Second-pass accuracy review of [[accessibility]] at the pinned commit, after the first review ([[accessibility-review]], FAIL) and a fixer. Reviewer: Fable. Each first-round fix was checked in the code, and a new sample was drawn, weighted to the text the fixer added. Image lines and captions were not reviewed.

## Summary verdict

**PASS WITH FIXES.** The four first-round fixes are applied and true: 16 cases, 19 files, both cross-references, and the page language. One sentence in Edge cases says more than the test does.

Counts: 22 new claims checked, 0 wrong, 1 imprecise, 0 unverifiable. First-round findings: 4 of 4 applied, 4 true.

Method: code read at the worktree HEAD. No test and no browser audit was run. Files opened: `frontend/e2e/axe-theme.spec.ts` whole; `frontend/index.html`; lines 225 to 300 of `theme-contrast.test.ts`; `lint-bans.test.ts`; the rule lists of `connect.spec.ts`, `connected-apps.spec.ts` and `reauth-dialog.spec.ts`; `ThemeSwitch.tsx` and its test; `TicketText.tsx`; `markdownComponents.tsx`; `Layout.tsx`; `touchTargets.ts`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | 17 page cases, with an invented Workload case (four places) | corrected in all four | Yes. `CASES` has 16 entries, lines 79 to 102. The `reports` case waits for the region named Workload. No "17" is left in the note |
| 2 | 18 files use `focus-visible` | corrected to 19 | Yes. Recounted: 19 non-test files |
| 3 | Two wrong cross-references | corrected | Yes. The lint bans are rule 7; the three specs are named in Tests that pin it |
| 4 | The page language was in Scope and in no rule | added to rule 1 | Yes. `index.html` line 2 is `<html lang="en">`; nothing in `frontend/src` sets `lang` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | `lang="en"` on the `html` element, line 2 (rule 1) | TRUE | `frontend/index.html` line 2 |
| N2 | 26 rules in `RULES` (rule 2) | TRUE | Lines 16 to 41: 5 general and 21 `aria-*` |
| N3 | Both themes at 1280 by 900; login and ticket list at 375 (rule 2) | TRUE | The two `describe` blocks inside the theme loop; 375 by 800 |
| N4 | `KNOWN` is empty and each entry needs a reason (rule 3) | TRUE | Lines 44 to 46 |
| N5 | The theme is asserted before axe runs (rule 4) | TRUE | Line 125, before `AxeBuilder` |
| N6 | The ring and the chart colours must reach 3:1 against the card and the page background (rule 5) | TRUE | `['ring', 'card', 3]`, `['ring', 'canvas', 3]`, and the five chart tokens on both |
| N7 | "Each contrast pair is tested in both themes" (edge case 2) | IMPRECISE | `NOT_IN_LIGHT` takes four pairs out of the light run: `fg-faint` on `muted`, `danger-fg` on `muted`, `success-fg` on `muted`, `fg-faint` on `selected`. They are asserted in dark only. The comment says another test (`theme-colours.test.ts`) forbids those pairings in the source |
| N8 | The engine is checked against known values (rule 6) | TRUE | Test at line 298 |
| N9 | The lint bans are pinned by `%s is refused` (rule 7) | TRUE | `lint-bans.test.ts` line 38, 17 probes |
| N10 | One tab stop, arrow keys move and select (rule 8) | TRUE | Test title at line 48 of `ThemeSwitch.test.tsx` |
| N11 | The checked option: border and fill (rule 9, edge case 3) | TRUE | `has-[:checked]:border-ring has-[:checked]:bg-selected` |
| N12 | The icon form stays quiet when a labelled switch is on the page (rule 10) | TRUE | Test title at line 112 |
| N13 | `aria-pressed` on the toggle, `aria-expanded` on the collapsed post's button (rule 11) | TRUE | `TicketText.tsx` line 207 (in `FullText`) and line 281 (in `TicketText`) |
| N14 | The link `rel` and the isolated host label (rule 13) | TRUE | `markdownComponents.tsx` lines 128 and 136 |
| N15 | Hidden tables for both charts (rule 14) | TRUE | Both test titles exist |
| N16 | 66 non-test files use `role="alert"` (rule 16) | TRUE | Recounted: 66 |
| N17 | The drawer's hidden title "Navigation" (rule 18) | TRUE | `Layout.tsx` line 489 |
| N18 | The three ring forms (rule 19) | TRUE | `button.tsx` line 6, `select.tsx` line 15, `ThemeSwitch.tsx` line 77 |
| N19 | 44 px row actions; 36 px for the other links, in step with [[small-screens]] rule 6 (rule 20) | TRUE | `TOUCH_SIZE`; `NavItem` classes; both notes say 36 px |
| N20 | No `prefers-reduced-motion` in the three places (rule 21) | TRUE | No match |
| N21 | Two switches have separate group names (edge case 4) | TRUE | The test "do not share a radio group" |
| N22 | The three other specs do not share one rule list (Open questions) | TRUE | `connect.spec.ts` line 160, `connected-apps.spec.ts` line 245 (20 rules), an inline six-rule list in `reauth-dialog.spec.ts` |

## Gap list

1. Still open from the first round: the 26 rule ids are described, not listed. The rebuild line says "the rule list in rule 2".
2. Still open: how the audit sets the theme (it writes `ghd.theme` before load and makes `GET /me` answer the theme under test) and that it replaces the status colours with three that pass in light.
3. Still open: rule 16's first sentence is loose; `role="alert"` is used for errors in many places, not only in a dialog.
4. Rule 5 does not say that four pairs are not asserted in light (see N7).

## Diagram check

Unchanged and right.

## Required fixes

1. Edge case 2, old: `Each contrast pair is tested in both themes, so a dark page is checked against the same pairs as a light one.` New: `Each contrast pair is tested in dark, and all but four in light. The four (`fg-faint`, `danger-fg` and `success-fg` on `muted`, and `fg-faint` on `selected`) measure just under 4.5:1 in light, are listed in `NOT_IN_LIGHT`, and are kept out of the source by another test.`

## What I could not check

- No Playwright suite and no axe run; test titles were matched by reading the files.
- The contrast ratios were not recomputed.
