---
title: "Review: ui-components"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: ui-components

Accuracy review of [[ui-components]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 23 claims checked: 1 wrong, 1 imprecise, 0 unverifiable.

The component set, the button variants, the dialog defaults, the text limit and the chart shapes are right, and the three folder counts were recounted (9, 8, 3). Rule 2 contradicts rule 6, and the token list a rebuilder needs is not in the note.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | shadcn configuration: `default` style, `neutral`, CSS variables, the five aliases, no server components (rule 1) | TRUE | `frontend/components.json` (one line of JSON). | none |
| 2 | Nine component files in `components/ui` (rule 2, first sentence) | TRUE | `badge`, `button`, `card`, `confirm-dialog`, `input`, `label`, `select`, `spinner`, `textarea`; the tenth file is a test. | none |
| 3 | "Each is a plain component, not a wrapper around a library" (rule 2, second sentence) | WRONG | `confirm-dialog.tsx` wraps `@radix-ui/react-dialog` (rule 6 says so), and `button.tsx` builds its classes with `class-variance-authority`. Eight of the nine are plain. | See fix 1. |
| 4 | Six button variants and four sizes; both defaults are `default` (rule 3) | TRUE | `button.tsx#buttonVariants`. | none |
| 5 | A focus-visible ring on every button; disabled has no pointer events and half opacity (rule 4) | TRUE | The base class string. | none |
| 6 | The native select's focus ring is an outline, for WebKit (#561) (rule 5) | TRUE | `select.tsx` and its comment. | none |
| 7 | `ConfirmDialog` defaults: `Delete`, `Cancel`, destructive on; the error line is `role="alert"` (rule 6) | TRUE | `confirm-dialog.tsx`. | none |
| 8 | The cancel button is disabled while `isPending` (rule 7) | IMPRECISE | Both buttons are disabled while pending, and the confirm button's label becomes "Working…". | See fix 2. |
| 9 | Only `@radix-ui/react-dialog` is imported; seven other Radix packages are declared; line 21 (rule 8) | TRUE | Six import lines, one package. `package.json` line 21 is the dialog; lines 22 to 28 are the seven. | none |
| 10 | `cn` is `twMerge(clsx(inputs))` (rule 9) | TRUE | `lib/utils.ts`. | none |
| 11 | Tokens are defined for light and in a `.dark` block and mapped in `@theme inline`; the dark variant follows the class (rule 10) | TRUE | `index.css`: `:root` at line 21, `.dark` at line 117, `@theme inline` at line 188, `@custom-variant dark` at line 9. | none |
| 12 | The contrast test's titles (rules 11, 12) | TRUE | `theme-contrast.test.ts` lines 280, 291, 298. A fourth test checks that both themes define the same names. | none |
| 13 | `TextLimit`: silent for short text, a byte count near the limit, an explanation past it; UTF-8 bytes; 50,000 (rule 13) | TRUE | `TextLimit.tsx`, `textLimit.ts` (`MAX_TEXT_BYTES = 50_000`). Near means from 90 percent, which the note does not say. | none |
| 14 | The count is in no live region (rule 14) | TRUE | The visible count is a plain `p`; the live regions hold fixed sentences. | none |
| 15 | Five tones; a tone is a text class (rule 15) | TRUE | `tones.ts#TONE_CLASS`. | none |
| 16 | An image is read in the light theme (rule 16) | TRUE | `exportElement.ts` line 44. | none |
| 17 | `BarChart`: 28 px row, 18 px bar (rule 17) | TRUE | `ROW = 28`, `BAR = 18`. | none |
| 18 | `AreaChart` test titles (rules 19, 20, 23) | TRUE | Lines 21, 33, 75, 158, 171, 187 of `AreaChart.test.tsx`. | none |
| 19 | `VolumeTrend`: Created blue, Resolved green (rule 21) | TRUE | `VolumeTrend.tsx` lines 32 to 33. The 30 days are in the default label; the component draws however many days it is given. | none |
| 20 | The export skips `.sr-only`, `[data-export=skip]` and hidden subtrees (rule 22) | TRUE | Test titles at lines 284 and 318 of `exportImage.test.ts`. | none |
| 21 | Exactly 50,000 bytes is not over; 50,001 is (edge case 5) | TRUE | `textLimit.test.ts` lines 14 to 15. | none |
| 22 | Folder counts: `components/ui` 9, `components/charts` 8, `components/editor` 3 (Interfaces) | TRUE | Recounted with `find`, non-test `.ts` and `.tsx`: 9, 8, 3. | none |
| 23 | `card.tsx` exports `Card`, `CardHeader`, `CardTitle`, `CardContent`, `CardFooter` (Interfaces) | TRUE | Five exports, no others. | none |

## Gaps a rebuilder would have to guess

- **The token names.** The note says tokens exist "such as `primary` or `danger`". A rebuilder needs the list: the surfaces, text, lines, selection, the five meaning families with their six levels, `highlight`, and the five chart tokens. DESIGN.md, "Colours: tokens, not palette classes", names the families; the note should list them or the values, or say plainly that `index.css` is the list.
- The guard test that fails on a palette class or colour literal (DESIGN.md, the Guard bullet). It is the rule that keeps the tokens in use, and the note does not mention it.
- `Badge` variants, `Spinner` sizes (`md` is the default), and the classes of `Input`, `Label`, `Textarea`.
- The 90 percent threshold of `TextLimit`, its three announcements ("Approaching the size limit", "Back under the size limit", the alert), and the percent shown past the limit.
- `ConfirmDialog`'s `onCloseAutoFocus` and the "Working…" label.
- `ChartLegend`, `geometry.ts` (`niceCeiling` and the point functions) and `index.ts` are named but not described.

## Diagram check

The flowchart is right as a sketch. The edge from pages to `exportImage` applies to the report cards only.

## DESIGN.md and the code

- Confirmed, not flagged by the note. DESIGN.md, "No flash of the wrong theme", Portals: "Dialogs, the mobile drawer and the select popovers render in Radix portals". Code: the select is a native `select` (`components/ui/select.tsx`), and `@radix-ui/react-select` is declared in `package.json` and imported nowhere. The dialogs and the drawer are Radix dialogs, as DESIGN.md says.

## Required fixes

1. Rule 2, old: `Each is a plain component, not a wrapper around a library.` New: `Eight are plain components over a native element. `confirm-dialog` wraps the Radix dialog (rule 6), and `button` builds its classes with `class-variance-authority`.`
2. Rule 7, old: `and the cancel button is disabled while `isPending` is true.` New: `and both buttons are disabled while `isPending` is true; the confirm button then reads "Working…".`
3. List the tokens, or the families with their levels (see Gaps).

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The contrast ratios were not recomputed; the test's pair table was not read row by row.
- `exportImage.ts` was checked through its test titles only.
