---
title: Review of frontend-unit-tests
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of frontend-unit-tests

Accuracy review of the note `frontend-unit-tests` (folder `80-testing`), read against
`frontend/vite.config.ts`, `frontend/package.json`, `frontend/src/test/` (every file),
`frontend/src/lint-bans.test.ts`, `frontend/src/index-html.test.ts` and a recount of the test
files at the pinned commit. Reviewer: Fable. The note was not edited. The Vitest suite was not
run: the worktree has no `node_modules`.

## Summary verdict

**PASS WITH FIXES.** 38 claims checked: 0 wrong, 2 imprecise, 0 unverifiable (5%).

Every count in the note was reproduced exactly. The rules about the runner and the setup file
match the configuration line for line. The two imprecise claims are a rule that describes half of
what the colour test scans, and a spec citation that does not carry the note's subject.

## Recount

| Count | Note | Recount | Verdict |
|---|---|---|---|
| Vitest files | 313 (251 `.tsx`, 62 `.ts`) | 313 (251, 62) | TRUE |
| `pages` | 154 | 154 | TRUE |
| `components` | 92 | 92 | TRUE |
| `lib` | 36 | 36 | TRUE |
| `api` | 15 | 15 | TRUE |
| `router.*` | 8 | 8 | TRUE |
| `test` | 3 | 3 | TRUE |
| `hooks`, `store` | 1, 1 | 1, 1 | TRUE |
| Top of `src` | 3 (`dev-proxy`, `index-html`, `lint-bans`) | 3 | TRUE |
| Sum | 313 | 154+92+36+15+8+3+1+1+3 = 313 | TRUE |
| `it(`/`test(` call sites, with `.each` | 2,922 | 2,728 `it(` + 194 `it.each(` = 2,922 | TRUE |
| `.each` call sites | 202 | 194 `it.each(` + 8 `describe.each(` = 202 | TRUE |
| `describe(` call sites | 747 | 747 | TRUE |
| `.skip`, `.todo`, `.only` | none | none | TRUE |
| Lint-ban snippets | 17 | 17 keys in `probes` | TRUE |
| `theme-ok` cap | 8 | `MAX_THEME_OK = 8` | TRUE |
| Pairs excluded in light | 4 | 4 in `NOT_IN_LIGHT` | TRUE |

## Claims

| # | Claim | Location | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `npm test` is `vitest run`; the two include globs | Rule 1 | TRUE | `package.json` line 10; `include` | none |
| 2 | jsdom, because the 401 handler reads `window.location` | Rule 2 | TRUE | the comment above `environment` | none |
| 3 | The Markdown worker is replaced by an in-thread module | Rule 3 | TRUE | the `alias` on `@/lib/markdownBackend` | none |
| 4 | Each test's DOM is unmounted | Rule 4 | TRUE | `afterEach(cleanup)` | none |
| 5 | 5000 ms async wait, 15000 ms test timeout | Rule 5 | TRUE | `asyncUtilTimeout: 5000`; `testTimeout: 15000` | none |
| 6 | `restoreMocks` on | Rule 6 | TRUE | `restoreMocks: true` | none |
| 7 | A `matchMedia` that never matches, if absent | Rule 7 | TRUE | `setup.ts` | none |
| 8 | `renderWithQuery`: a fresh `QueryClient` | Rule 8 | TRUE | `render.tsx` | none |
| 9 | `renderNow`: render and flush act | Rule 9 | TRUE | `formatted.tsx`: `await act(async () => { result = render(ui) })` | none |
| 10 | 17 snippets, each must draw a `restricted` rule message | Rule 10 | TRUE | `lint()` filters on `/restricted/` and the test wants a non-empty list | none |
| 11 | The colour test fails on a palette class, colour literal or arbitrary colour "in a `.ts` or `.tsx` file under `src`, outside the test files" | Rule 11 | IMPRECISE (A) | `scanned()` also takes `.css` files; the test also fails on low-contrast text-on-tint class strings; there is a block form of the escape | see A |
| 12 | Cap of 8 | Rule 12 | TRUE | `MAX_THEME_OK` | none |
| 13 | Contrast test resolves `var()` and `color-mix()`; four light exclusions | Rule 13 | TRUE | `NOT_IN_LIGHT`; `PAIRS` | none |
| 14 | Head markers once each, in order; the build plugin runs the same check | Rule 14 | TRUE | `ghdHeadMarkers`, `apply: 'build'`, throws on a problem | none |
| 15 | The capture script stores the light theme and refuses a dark page | Rule 15 | TRUE | the three `it` titles of `screenshot-light-pin.test.ts` | none |
| 16-20 | Edge cases 1 to 5 | Edge cases | TRUE | `computedKey` probe; lines 342 to 344; the cap; `!p.startsWith('test/')` and the `.test.` filter; guard script | none |
| 21 | Sequence diagram | Flows | TRUE | `setupFiles`, `afterEach` | none |
| 22-36 | 15 counts | Counts, UI | TRUE | recount table | none |
| 37 | Five tests named | Tests that pin it | TRUE | titles found in the files | none |
| 38 | Spec: DESIGN.md "Docs, screenshots and tests" | Spec line | IMPRECISE (B) | the heading is a sub-section of the Settings pages design (line 2829); it is about that feature's tests, not the Vitest set-up | see B |

- **A.** From the header of `theme-colours.test.ts`: the scan covers `.ts`, `.tsx` and `.css`
  under `src`; in a stylesheet it flags a palette utility or literal colour outside the token
  blocks; it flags a class string that puts a text colour on a tint under 4.5:1 in the light
  theme; and a block bracketed by `theme-ok-begin: <reason>` and `theme-ok-end` counts as one use.
- **B.** The note says "which the design map ties to this note". The design map does list this
  note second for that heading. The heading still does not specify the unit-test layer. Say so:
  DESIGN.md has no section on the frontend test runner.

## Gap list

1. Rule 11's missing half (A). A rebuilder would build a scan that ignores stylesheets.
2. The lint rules themselves: which ESLint rules (`no-restricted-syntax`, `no-restricted-imports`,
   `no-restricted-properties`) carry the bans, and where they are configured. The test proves
   they exist; the note does not say where.
3. The 17 probe names. They are short and are the specification of the ban: JSX attribute, object
   key, string key, computed key, JSX spread, `innerHTML`, `outerHTML`, `insertAdjacentHTML`,
   `document.write`, four ways to load `rehype-raw`, two for `hast-util-raw`, and two spellings of
   `allowDangerousHtml`.
4. The lint-ban test has two more cases the note does not mention: ordinary JSX is not flagged,
   and a test file may read `innerHTML` but nothing else.
5. `renderNow` exists because the in-thread Markdown formatter settles in microtasks. The rule
   says what it does, not when to use it instead of `renderWithQuery`.
6. Vitest has no `globals: true`, so test files import `describe`, `it` and `expect`. That is why
   the setup file registers `cleanup` by hand. Not stated.
7. How the suite is mocked: the note says "the tests mock the API client" and names no pattern
   (`vi.mock('@/api/...')`). A new engineer would look at a neighbour.

## Diagram check

One sequence diagram, four participants. Correct: setup file, test file, helper, cleanup.

## Open questions check

Both are real. No coverage figure is measured anywhere. The exclusion of `src/test/` from the
colour scan has no test of its own.

## Required fixes

1. Rule 11. Old: `in a .ts or .tsx file under src, outside the test files. A line that must keep a literal says why, with theme-ok: and a reason of at least 10 characters.`
   New: `in a .ts or .tsx file under src, outside the test files, and on a palette utility or literal colour in a stylesheet outside its token blocks. It also fails on a class string that puts a text colour on a tint that measures under 4.5:1 in the light theme. A line that must keep a literal says why, with theme-ok: and a reason of at least 10 characters; a block bracketed by theme-ok-begin: and theme-ok-end counts as one use.`
2. Spec line: say that DESIGN.md has no section on the unit-test runner, and that the heading
   cited covers one feature's tests.
3. Add gaps 2 and 3.

## What I could not check

- `npm test` was not run (no `node_modules` in the worktree).
- The ESLint configuration was not opened.
