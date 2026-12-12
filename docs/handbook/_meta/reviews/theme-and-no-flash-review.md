---
title: "Review: theme-and-no-flash"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: theme-and-no-flash

Accuracy review of [[theme-and-no-flash]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 28 claims checked: 1 wrong, 1 imprecise, 0 unverifiable.

All 22 rules hold against `lib/theme.ts`, `public/theme-init.js`, `ThemeSwitch.tsx` and the SPA handler. The one wrong statement is the first open question, which says the opposite of rule 12 and of the test.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Three values; anything else is not a preference (rule 1) | TRUE | `lib/theme.ts#isPreference`. | none |
| 2 | `ghd.theme` in `localStorage`; nothing stored means `device` (rules 2, 3) | TRUE | `THEME_KEY`, `readStored`, `initialPreference`. | none |
| 3 | Resolved dark when `dark`, or `device` and the browser prefers dark (rule 4) | TRUE | `resolve`. | none |
| 4 | No `matchMedia` is light (rule 5) | TRUE | `systemPrefersDark`. | none |
| 5 | `applyTheme` sets the class, the `color-scheme` meta and the first `theme-color` meta; with two such metas the last holds the light colour (rules 6, 7) | TRUE | `applyTheme`: `tcs[0]` is driven, `tcs[tcs.length - 1]` read when there is more than one. | none |
| 6 | Chrome colours `#ffffff` and `#101828` (rule 8) | TRUE | `THEME_COLOR`; the same two literals in `theme-init.js`. | none |
| 7 | `data-theme-switching` set, style read, removed on the next frame (rule 9) | TRUE | `applyTheme`, only when the class really changes. | none |
| 8 | `withLightTheme` restores the class even on a throw; the image export uses it (rule 10) | TRUE | `try` and `finally` in `withLightTheme`; `exportElement.ts` line 44. | none |
| 9 | The early script reads the key in a `try`, treats other values as `device`, sets the class and both metas (rule 11) | TRUE | `public/theme-init.js`, 21 lines. | none |
| 10 | A test runs the script and `lib/theme.ts` on 13 pairs and needs the same class, scheme and colour (rule 12) | TRUE | `theme-init.test.ts`: the `cases` array has 13 rows; `expected()` calls `resolve(initialPreference(readStored(storage)), systemDark)`. | none |
| 11 | The metas ship as `light dark` and `#ffffff` (rule 13) | TRUE | `frontend/index.html`. | none |
| 12 | `/theme-init.js` is served with a content ETag and `no-cache` (rule 14) | TRUE | `spa.go#SPAHandler.ServeHTTP`. | none |
| 13 | A `fieldset` with legend "Appearance"; "Light", "Dark", "Match my device"; one group name per switch (rule 15) | TRUE | `ThemeSwitch.tsx`: `OPTIONS`, `useId()`. | none |
| 14 | Two forms, `icons` and `labelled`, and where each is used (rule 16) | TRUE | `Layout.tsx` line 394 and `RootShell.tsx` use `icons`; `AppearanceSection.tsx` uses `labelled`. The icon form's options are radio inputs in labels, not buttons. | none |
| 15 | Icon form on a coarse pointer: 32 px wide, 44 px tall (rule 17) | TRUE | `pointer-coarse:h-11 pointer-coarse:w-8`; 28 px square otherwise (`h-7 w-7`), which the note does not state. | none |
| 16 | Checked option: border and fill (rule 18) | TRUE | `has-[:checked]:border-ring has-[:checked]:bg-selected has-[:checked]:text-selected-fg`. | none |
| 17 | Failed save: polite text in the labelled form; tooltip and red frame in the icon form, which stays quiet when a labelled switch is on the page (rule 19) | TRUE | `title` on the fieldset, `border-danger-border`, and `aria-live` only when `labelled or !labelledElsewhere`. | none |
| 18 | "Saved." for 3 seconds (rule 20) | TRUE | `SAVED_FOR_MS = 3000`; a test pins it ("stops saying "Saved." after three seconds"). | none |
| 19 | The root shell shows the icon form on public pages only (rule 21) | TRUE | `RootShell.tsx`. | none |
| 20 | Status colours are made readable against the resolved theme (rule 22) | TRUE | `statusColor.ts#readableStatusColor`, used in `TicketListPage.tsx` and `TicketDetailPage.tsx` with `useResolvedTheme`. | none |
| 21 | Another tab clears storage: no change (edge cases, by the controller) | TRUE | `ThemeController.tsx` `onStorage`. | none |
| 22 | A stored `auto` or `Dark` is in the comparison table (edge case 5) | TRUE | Rows 11 and 12 of `cases`. | none |
| 23 | `frontend/e2e/theme.spec.ts` has the test "the metas follow the theme" (Tests that pin it) | TRUE | Line 242. | none |
| 24 | DESIGN.md says the change is "Not audited" (Events and audit) | TRUE | Section "The choice and where it is stored". | none |
| 25 | The mount order in the sequence diagram: `setSystemDark`, then `adoptServer(user.theme)` (Flows) | TRUE | `ThemeController.tsx`, the first two calls of the effect. | none |
| 26 | "The early script's behaviour is tested by its own cases, not by running the two on the same inputs" (Open questions, first) | WRONG | The test does exactly that: for each of the 13 pairs it runs the script and computes the answer of `lib/theme.ts` for the same input, and compares. The file's own comment says so. The sentence contradicts rule 12. | See fix 1. |
| 27 | DESIGN.md says a failed save puts back "the previous value"; the code puts back the account's value (Open questions, second) | TRUE | See [[state-stores-review]]. | none |
| 28 | "no test pins the sidebar placement; `Layout.theme-switch.test.tsx` covers the sidebar switch" (Open questions, third) | IMPRECISE | The two halves disagree. That file has the tests "has Your account, Sign out and the appearance switch" and "puts the switch in the same row as Sign out, after it", so the sidebar placement is pinned. | See fix 2. |

## Gaps a rebuilder would have to guess

- The icon form's size on a fine pointer (28 px square) and the labelled form's classes.
- The line under the account page's section ("Saved to your account, so it follows you to other devices.") if it is wanted; it is in DESIGN.md, not in this note.
- The CSS rule that makes `data-theme-switching` work (`[data-theme-switching] * { transition: none !important }`, in `index.css`). Rule 9 says the attribute is set but not what reads it.
- The script's size limit: the test requires fewer than 30 lines and no `import` or `require(`.
- `withLightTheme` also sets `data-theme-switching` while it runs and restores it.

## Diagram check

The sequence diagram is right in order. One nit: `H->>M: module script` suggests the module is in the head; in `index.html` it is the last element of the body.

## DESIGN.md and the code

- Confirmed disagreement (the failed save), recorded in [[state-stores-review]].
- Confirmed, not flagged by the note. DESIGN.md, "No flash of the wrong theme": the SPA handler serves the script "like any other file". Code: `spa.go` has a branch for this one file that adds a content ETag and `Cache-Control: no-cache`, and answers `404` instead of the shell when it is missing. The note states the code (rule 14) without a question callout.
- Confirmed, not flagged by the note. DESIGN.md, "The switch": "Targets are 28 px (44 px on a coarse pointer...)". Code: an icon option on a coarse pointer is 32 px wide and 44 px tall (`pointer-coarse:h-11 pointer-coarse:w-8`). The note states the code (rule 17) without a question callout.
- Confirmed, not flagged by the note. DESIGN.md, "The switch", lists nine pre-sign-in pages for the corner switch. Code: `PUBLIC_PATHS` has ten; the tenth is `/connect`.
- Minor. DESIGN.md says the script is "about fifteen lines"; it is 21, and the test allows up to 29.
- Confirmed, belongs to [[ui-components]]. DESIGN.md, "No flash of the wrong theme", Portals: "the select popovers render in Radix portals". Code: `components/ui/select.tsx` is a native `select`; no Radix select is imported anywhere.

## Required fixes

1. Open questions, first: delete the sentence `The early script's behaviour is tested by its own cases, not by running the two on the same inputs.` and write `A test runs both on the same 13 inputs and compares them (rule 12), so a drift in the rules fails the suite. An input outside those 13 is not compared.`
2. Open questions, third, old: `The code matches these three places, but no test pins the sidebar placement; `frontend/src/components/Layout.theme-switch.test.tsx` covers the sidebar switch.` New: `The code matches these three places. `frontend/src/components/Layout.theme-switch.test.tsx` pins the sidebar placement (the switch is in the Sign out row, after it); `RootShell.test.tsx` pins the public-page corner.` Then drop the question or move the two tests to Tests that pin it.

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The `ThemeSwitch.test.tsx` bodies were matched by title.
- The contrast of the checked option was not measured.
