---
title: "Review: ui-components (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ui-components (recheck)

Second-pass accuracy review of [[ui-components]] at the pinned commit, after the first review ([[ui-components-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. Each first-round fix was checked in the code, and a new sample was drawn, weighted to the text the fixer added. Image lines and captions were not reviewed.

## Summary verdict

**PASS WITH FIXES.** The three first-round fixes are applied. Two are true as written. The third, the token list the fixer added to rule 10, is right in 7 of its 8 statements and wrong in one: `attention` does have a `-border` token. One phrase the fixer added to rule 13 can be read two ways.

Counts: 21 new claims checked, 1 wrong, 1 imprecise, 0 unverifiable. First-round findings: 3 of 3 applied, 2 true, 1 true in part.

Method: code read at the worktree HEAD. No test was run. Files opened: `frontend/src/index.css` (the `:root` block, the `.dark` block and `@theme inline`, compared name by name); `lib/textLimit.ts` and `components/TextLimit.tsx` whole; `confirm-dialog.tsx`; `charts/tones.ts`; `VolumeTrend.tsx`; `frontend/package.json` lines 18 to 30; the test titles of the chart, dialog and text-limit tests.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 2: "Each is a plain component, not a wrapper around a library" | reworded | Yes, with one omission. `confirm-dialog.tsx` imports `@radix-ui/react-dialog` and `button.tsx` imports `cva`. `badge.tsx` imports `cva` too, which neither the first review nor the note says |
| 2 | Rule 7: only the cancel button named as disabled | reworded | Yes. Both buttons have `disabled={isPending}`; the confirm label is `isPending ? 'Working…' : confirmLabel` |
| 3 | The token list was missing | added to rule 10 | In part. See N3 to N10: one statement about `attention` is wrong, and the five chart tokens are not in the list |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | Eight plain components, `confirm-dialog` on Radix, `button` on `class-variance-authority` (rule 2) | TRUE | See fix 1 above. `badge` also builds its classes with `class-variance-authority` (gap 5) |
| N2 | Both buttons disabled while pending; "Working…" (rule 7) | TRUE | `confirm-dialog.tsx` lines 60 to 69 |
| N3 | Surfaces: `canvas`, `card`, `popover`, `background`, `subtle`, `muted`, `muted-strong`, `overlay`, `code`, `highlight`, `inverse` (rule 10) | TRUE | All eleven are `--color-*` lines of `@theme inline` |
| N4 | Text: `fg`, `fg-muted`, `fg-soft`, `fg-faint`, `foreground`, `link` (rule 10) | TRUE | All six present |
| N5 | Lines and focus: `border`, `border-strong`, `input`, `ring`; selection: `selected`, `selected-fg`, `selected-strong` (rule 10) | TRUE | All seven present |
| N6 | The brand: `primary`, `primary-foreground`, `primary-hover`, `secondary`, `accent` and their `-foreground` partners (rule 10) | TRUE | Present |
| N7 | Each meaning has a `-soft` and a `-fg` token (rule 10) | TRUE | True for all five |
| N8 | "All but `attention` also have `-border`, `-fg-strong` and `-foreground`" (rule 10) | WRONG | `attention` has a `-border` token: `--attention-border` at lines 88 and 163, mapped as `--color-attention-border` at line 245. What `attention` lacks is the plain token (there is no `--color-attention`, so no `bg-attention`), `-fg-strong` and `-foreground` |
| N9 | `danger` and `success` have `-hover` (rule 10) | TRUE | `danger-hover`, `success-hover`; no other meaning has one |
| N10 | "defined twice ... once for light and once in a `.dark` block" (rule 10) | TRUE (loose) | 70 names in `:root`, 51 in `.dark`. Nineteen are not repeated in `.dark` and are inherited, among them `primary`, `danger`, `success`, `warning`, `info` and their `-foreground` and `-hover` partners. The contrast test's own title says "dark only overrides" |
| N11 | The count appears at 90 percent, 45,000 bytes or more (rule 13) | TRUE | `nearLimit`; the test "is near from 90 percent" has 44,999 false and 45,000 true |
| N12 | Past the limit the text says how many percent over (rule 13) | TRUE | "This is {percent}% over the size limit" |
| N13 | Crossing 90 percent is announced once, "Approaching the size limit", in a polite status region (rule 13) | TRUE | `aria-live="polite"`; the test at line 61 of `TextLimit.test.tsx` |
| N14 | "and dropping back under once, "Back under the size limit"" (rule 13) | IMPRECISE | The sentence reads as dropping back under 90 percent. The code says "Back under the size limit" when the text goes from over the limit to near it (`previous === 'over'` and the level is `near`). Dropping under 90 percent clears the announcement and says nothing |
| N15 | Only `@radix-ui/react-dialog` is imported; seven others and the query devtools are declared and unused (rule 8, Open questions) | TRUE | Six import lines, all the dialog; the seven names match `package.json` lines 22 to 28 |
| N16 | Five tones, each a text class (rule 15) | TRUE | `TONE_CLASS` |
| N17 | The bar chart test titles (rules 17, 18) | TRUE | Lines 12, 32, 45 and 59 of `BarChart.test.tsx` |
| N18 | The area chart test titles (rules 19, 20, 23; edge case 3) | TRUE | Lines 21, 33, 75, 139, 158, 187 |
| N19 | Created blue, Resolved green (rule 21) | TRUE | `VolumeTrend.tsx` lines 32 and 33 |
| N20 | Exactly 50,000 bytes is not over; 50,001 is (edge case 5) | TRUE | `textLimit.test.ts` lines 14 and 15 |
| N21 | Folder counts 9, 8, 3 (Interfaces) | TRUE | Recounted with `find` |

## Gap list

1. The five chart tokens (`chart-blue`, `chart-green`, `chart-amber`, `chart-red`, `chart-gray`) are in `@theme inline` and not in rule 10's families. The first review asked for them.
2. Rule 13 does not name the third announcement: going over the limit is announced by an alert with a fixed sentence.
3. Rule 21 says "two series of 30 days"; the component draws as many days as it is given. The 30 is in its default label.
4. Still open from the first round: the guard test that fails on a palette class; `Badge` variants and `Spinner` sizes; `ChartLegend` and `geometry.ts` are named and not described.

5. Rule 2 names `button` as the file that uses `class-variance-authority`. `badge.tsx` uses it as well.

## Diagram check

Unchanged and right as a sketch.

## Required fixes

1. Rule 10, old: `Each meaning has a `-soft` tone and a `-fg` text token. All but `attention` also have `-border`, `-fg-strong` and `-foreground`, and `danger` and `success` have `-hover`.` New: `Each meaning has a `-soft` tone, a `-fg` text token and a `-border` token. All but `attention` are also a class on their own (`bg-danger`) and have `-fg-strong` and `-foreground`; `attention` has only its three. `danger` and `success` have `-hover`. The five chart colours are `chart-blue`, `chart-green`, `chart-amber`, `chart-red` and `chart-gray`.`
2. Rule 13, old: `and dropping back under once, "Back under the size limit", in a polite status region` New: `and coming back from over the limit to under it once, "Back under the size limit", in a polite status region. Dropping under 90 percent says nothing. Going over the limit is announced by an alert with a fixed sentence`
3. Rule 2, old: `and `button` builds its classes with `class-variance-authority`.` New: `and `button` and `badge` build their classes with `class-variance-authority`.`

## What I could not check

- No test was run; test titles were matched by reading the files.
- The contrast ratios were not recomputed.
- `exportImage.ts` was checked through its test titles only, as in the first round.
