---
title: "Review: accessibility"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: accessibility

Accuracy review of [[accessibility]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**FAIL.** 21 claims checked: 2 wrong, 1 imprecise, 0 unverifiable.

Two counts are wrong. The audit has 16 page cases, not 17: the count came from a grep that also matched the mock site's `name`, and the list in the note invents a case. 19 non-test files use `focus-visible`, not 18. Two cross-references point at the wrong rule. Everything about the controls themselves is right.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The page title is the site name once the app loads (rule 1) | TRUE | `useSiteBranding.ts`: `document.title = siteTitle(data?.name)`. | none |
| 2 | The audit runs 26 axe rules (rule 2) | TRUE | Recounted `RULES` in `e2e/axe-theme.spec.ts`: 5 general rules and 21 `aria-*` rules. | none |
| 3 | on 17 page cases; the 17 are listed in Interfaces, with "the Workload report card" as one of them (rule 2, Interfaces, Open questions, To rebuild) | WRONG (number) | `CASES` has 16 entries: login, signup, guest submit, dashboard, ticket list, ticket detail, new ticket, reports, your account, and seven admin pages. `grep -c "name: '"` gives 17 because line 52 (`const SITE = { name: 'Go Help Desk', ...`) matches. There is no Workload case: the `reports` case waits for the region named Workload before it runs. | See fix 1. |
| 4 | in both themes at 1280 by 900, and login and ticket list at 375 pixels (rule 2) | TRUE | The two `describe` blocks per theme; the narrow viewport is 375 by 800. | none |
| 5 | A case fails on any violation not in `KNOWN`; `KNOWN` is empty (rule 3) | TRUE | `const KNOWN: string[] = []`; `expect(found).toEqual([])`. | none |
| 6 | The audit checks the page is in the theme it claims (rule 4) | TRUE | The `classList.contains('dark')` assertion before `AxeBuilder`. | none |
| 7 | Contrast: 4.5:1 for text, 3:1 for the ring and chart colours (rule 5) | TRUE | Test titles in `theme-contrast.test.ts`; the ratios are in the pair table, which was not read row by row. | none |
| 8 | The switch is a native radio group, one tab stop (rule 8) | TRUE | `ThemeSwitch.tsx`: `input type="radio"` in a `fieldset`. | none |
| 9 | The toggle has `aria-pressed`; the collapsed post's button has `aria-expanded` (rule 11) | TRUE | `TicketText.tsx` lines 207 and 281. | none |
| 10 | Code blocks and tables are focusable and scroll in their own box (rule 12) | TRUE | `markdownComponents.tsx`: `tabIndex={0}` and `overflow-x-auto` on `pre` and on the table's wrapper. | none |
| 11 | The link `rel` and the isolated host label (rule 13) | TRUE | `renderLink`. | none |
| 12 | The text-limit counter is in no live region (rule 15) | TRUE | `TextLimit.tsx`. | none |
| 13 | 66 non-test files use `role="alert"` (rule 16) | TRUE | Recounted with the quoted command: 66. | none |
| 14 | Focus returns to the opener unless `onCloseAutoFocus` stops it (rule 17) | TRUE | `confirm-dialog.tsx` passes `onCloseAutoFocus` through; the rest is Radix. | none |
| 15 | The drawer is a Radix dialog with a hidden title "Navigation" (rule 18) | TRUE | `Layout.tsx` line 489. | none |
| 16 | 18 non-test files use `focus-visible` (rule 19) | WRONG (number) | `grep -rl 'focus-visible' frontend/src`, excluding tests, lists 19 files. | See fix 2. |
| 17 | 44 px row actions, section buttons and view links; 36 px for the other links (rule 20) | TRUE | See [[small-screens-review]] claims 6 and 7. | none |
| 18 | The page does not read `prefers-reduced-motion` (rule 21) | TRUE | No match under `frontend/src`, `frontend/index.html` or `frontend/e2e`. | none |
| 19 | "The lint bans in rule 8" (Security notes) and "The three specs in rule 5" (Open questions) | IMPRECISE (cross-reference) | The lint bans are rule 7; rule 8 is the switch. The three specs are in Tests that pin it; rule 5 is the contrast test. | See fix 3. |
| 20 | Three more specs run axe with their own rule lists (Tests that pin it) | TRUE | `connect.spec.ts` line 160 and `connected-apps.spec.ts` line 245 each declare `RULES`; `reauth-dialog.spec.ts` passes a six-rule list inline, twice. | none |
| 21 | No skip link (Open questions) | TRUE | No match for a skip link in the source. | none |

## Gaps a rebuilder would have to guess

- The page language. Scope promises "the page language and title"; no rule states that `index.html` has `lang="en"`.
- The 26 rule ids are not listed, only described. The rebuild line says to run "the rule list in rule 2", which is not a list. Give the ids.
- How the audit sets the theme: it writes `ghd.theme` before load and, for a signed-in case, makes `GET /me` answer the theme under test; and it replaces the status colours with three that pass in light.
- The other axe runs' rule lists (connect, connected apps, the re-authentication dialog).
- The labelled regions and landmarks (`main`, the warnings bar's region, the settings tab `nav` label) are not covered.
- Rule 16's first sentence is loose: `role="alert"` is used for errors in many places, not only in a dialog.

## Diagram check

The flowchart matches `violationsOn` and the two loops.

## Required fixes

1. Rule 2, old: `on 17 page cases` New: `on 16 page cases`. Interfaces, old: `The 17 audit cases are: login, signup, guest submit, dashboard, ticket list, ticket detail, new ticket, reports, the Workload report card, your account,` New: `The 16 audit cases are: login, signup, guest submit, dashboard, ticket list, ticket detail, new ticket, reports (it waits for the Workload card), your account,`. Open questions, old: `The audit covers 17 cases` New: `The audit covers 16 cases`. To rebuild, old: `on the 17 cases` New: `on the 16 cases`.
2. Rule 19, old: `18 non-test files use `focus-visible`.` New: `19 non-test files use `focus-visible`.`
3. Security notes, old: `The lint bans in rule 8` New: `The lint bans in rule 7`. Open questions, old: `The three specs in rule 5` New: `The three other specs named in Tests that pin it`.
4. Add a rule for `lang="en"`, or take the page language out of Scope.

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- axe was not run.
- The contrast pair table was not recomputed.
