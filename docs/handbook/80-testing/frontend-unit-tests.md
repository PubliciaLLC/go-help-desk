---
title: Frontend unit tests
type: note
area: testing
owner_area: frontend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - frontend/vite.config.ts
  - frontend/package.json
  - frontend/eslint.config.js
  - frontend/src/test/**
  - frontend/src/**/*.test.ts
  - frontend/src/**/*.test.tsx
  - frontend/src/index-html.test.ts
  - frontend/src/lint-bans.test.ts
design_sections:
  - "Docs, screenshots and tests"
migrations: []
openapi_tags: []
aliases: [vitest, frontend tests, jsdom]
---
# Frontend unit tests

The frontend's unit tests run with Vitest in the jsdom environment, under `frontend/src`. Each
test file sits beside the module or page it tests, and the component and page tests render the
real React tree with Testing Library. Three test files are not about a single module: they read
the source tree, the page source or the ESLint rules, and fail when a colour, a markup marker or a
banned pattern appears. This note covers the runner, its setup, the helpers, and the guard-style
tests. The browser tests are in [[end-to-end-and-csp-tests]].

**Spec:** `DESIGN.md` has no section on the frontend unit-test runner. Its section "Docs, screenshots and tests" covers one feature's tests (the Settings pages), and the design map ties it to this note. This note maps the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the Vitest configuration; the setup file; the shared render helpers; the layout of the test files; the three guard-style tests and the colour test; how to run the suite.
Out: browser tests ([[end-to-end-and-csp-tests]]); the frontend's code map ([[frontend-architecture]]); the colour tokens themselves ([[theme-and-no-flash]]).

## Concepts

- jsdom: a DOM implementation in Node. It has no layout, no CSS engine and no `matchMedia`. Layout is tested in the browser suite instead.
- Guard-style test: a unit test that reads source text or lint results and fails on a pattern, not on a behaviour.
- Theme token: a named colour defined in `frontend/src/index.css`. Components use tokens, not Tailwind palette classes.

## Data

Not applicable: the tests use fixtures in code (`frontend/src/test/kpiFixture.ts` and the inline objects in each test). They read no database.

## Rules

1. `npm test` runs `vitest run`, which runs every file matching `src/**/*.test.ts` and `src/**/*.test.tsx`. (src: frontend/package.json:10) (src: frontend/vite.config.ts#"include: ['src/**/*.test.ts', 'src/**/*.test.tsx']")
2. Vitest runs in jsdom, not Node, because the API client's 401 handler reads `window.location`. (src: frontend/vite.config.ts#"environment: 'jsdom'")
3. The Markdown worker is replaced in tests by an in-thread module, because jsdom has no `Worker`. (src: frontend/vite.config.ts#"markdownBackend.inthread.ts")
4. Each test's DOM is unmounted after it ends. Without this, one test's elements are matched by the next. (src: frontend/src/test/setup.ts#"import { cleanup, configure }")
5. Async queries wait up to 5000 ms, and a test may run for up to 15000 ms, so a failing wait reports the DOM and not a timeout. (src: frontend/src/test/setup.ts#"asyncUtilTimeout: 5000") (src: frontend/vite.config.ts#"testTimeout: 15000")
6. `restoreMocks` is on, so a spy made by one test is restored before the next. (src: frontend/vite.config.ts#"restoreMocks: true")
7. The setup file gives jsdom a `matchMedia` that always reports no match, if the page has none. The breakpoint behaviour is tested in the browser suite. (src: frontend/src/test/setup.ts#"typeof window.matchMedia")
8. `renderWithQuery` renders a component inside a fresh `QueryClient`, so a test's cache does not leak into another test. (src: frontend/src/test/render.tsx#renderWithQuery)
9. `renderNow` renders a component and flushes the React act queue before it returns. (src: frontend/src/test/formatted.tsx#renderNow)
10. The `lint bans` test runs ESLint on 17 snippets, each a way round the renderer's rule that every element comes from the component map. Each snippet must draw a `restricted` rule message. The snippets cover: a JSX `dangerouslySetInnerHTML` attribute, an object key, a string key, a computed key and a JSX spread of that prop; assignments to `innerHTML` and `outerHTML`; `insertAdjacentHTML`; `document.write`; four ways to load `rehype-raw` (import, dynamic import, re-export, `require`); two for `hast-util-raw` (import, dynamic import); and two spellings of `allowDangerousHtml`. The ESLint rules that carry the bans are `no-restricted-syntax`, `no-restricted-imports` and `no-restricted-properties`, configured in `frontend/eslint.config.js`. (src: frontend/src/lint-bans.test.ts#"%s is refused") (test: frontend/src/lint-bans.test.ts#"%s is refused")
11. The colour test fails on any palette class, colour literal or arbitrary colour in a `.ts` or `.tsx` file under `src`, outside the test files, and on a palette utility or literal colour in a stylesheet outside its token blocks. It also fails on a class string that puts a text colour on a tint that measures under 4.5:1 in the light theme. A line that must keep a literal says why, with `theme-ok:` and a reason of at least 10 characters; a block bracketed by `theme-ok-begin: <reason>` and `theme-ok-end` counts as one use. (src: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then")
12. The number of `theme-ok` uses is capped at 8. The cap is a constant in the test, and raising it is a reviewed change. (src: frontend/src/test/theme-colours.test.ts#"uses theme-ok: at most") (test: frontend/src/test/theme-colours.test.ts#"uses theme-ok: at most")
13. The contrast test reads the token definitions from `src/index.css`, resolves `var()` and `color-mix()`, and asserts the contrast of each pair a token is meant to be used in. Four pairs are excluded in the light theme. (src: frontend/src/test/theme-contrast.test.ts#"the engine agrees with known values") (src: frontend/src/test/theme-contrast.test.ts#"NOT_IN_LIGHT")
14. The index test asserts that `frontend/index.html` has the two head markers once each, in order. The build plugin in `vite.config.ts` runs the same check on the built page and fails the build. (src: frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order") (src: frontend/vite.config.ts#ghdHeadMarkers)
15. The screenshot test asserts that the capture script stores the light theme before each page load and refuses a dark page. (src: frontend/src/test/screenshot-light-pin.test.ts#"stores ghd.theme=light before each page load")

## Edge cases

1. A snippet puts `dangerouslySetInnerHTML` on an element through a computed key. The lint rule still refuses it. (test: frontend/src/lint-bans.test.ts#"%s is refused")
2. A `theme-ok` comment with a short reason (`short`) or with no reason does not suppress a violation. (test: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then")
3. A ninth `theme-ok` use fails the cap. (test: frontend/src/test/theme-colours.test.ts#"uses theme-ok: at most")
4. A test file that names a palette class is not scanned. The colour test skips `*.test.ts(x)` files and everything under `src/test/`. (src: frontend/src/test/theme-colours.test.ts#"!p.startsWith") > [!question] No test pins this exclusion.
5. A new `.tsx` file in a directory that has no test file is not checked by the frontend test guard. The guard warns only. See [[test-guards]]. (src: scripts/check-test-coverage.sh#"Not blocking for TypeScript yet")

## Flows

```mermaid
sequenceDiagram
    participant V as vitest run
    participant S as setup.ts
    participant T as test file
    participant R as render helper
    V->>S: load setup file before each file
    V->>T: run describe and it blocks
    T->>R: renderWithQuery or renderNow
    R-->>T: container
    T-->>V: assertions
    V->>S: afterEach cleanup unmounts the DOM
```

Caption: one component test under Vitest, from the setup file to cleanup. (src: frontend/vite.config.ts#"setupFiles: ['./src/test/setup.ts']") (src: frontend/src/test/setup.ts#"import { cleanup, configure }")

## Interfaces

### REST

Not applicable: the tests mock the API client. They define no route.

### MCP tools

Not applicable.

### UI

Not applicable as a page. The test files sit beside the pages and components they test: 157 files under `frontend/src/pages`, 93 under `frontend/src/components`, 39 under `frontend/src/lib`, 18 under `frontend/src/api`, 9 router tests at `frontend/src/router.*.test.tsx`, and 1 each under `frontend/src/hooks` and `frontend/src/store`.

## Configuration

Not applicable: Vitest reads only `frontend/vite.config.ts`. No environment variable is read.

## Events and audit

Not applicable.

## Security notes

- The colour test and the contrast test keep the theme's readable pairs from regressing. They do not test the server's headers.
- The lint-bans test is the only check that the renderer's rule against raw HTML is still enforced. A removed rule fails the snippet that needed it. (test: frontend/src/lint-bans.test.ts#"%s is refused")

## Tests that pin it

- `frontend/src/lint-bans.test.ts#"%s is refused"`: 17 snippets, each refused by a `restricted` rule.
- `frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal"`: the scan finds nothing in `src`.
- `frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined"`: each pair's tokens exist.
- `frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order"`: the page markers.
- `frontend/src/test/screenshot-light-pin.test.ts#"is wired into capture.mjs: a light colour scheme, the pin, and the check before each shot"`: the capture script keeps the pin.

## Counts

Counted at verified_at (77ea943e4f5d), by script.

- Vitest files: 324 (256 `.tsx`, 68 `.ts`), from `find frontend/src -name '*.test.ts' -o -name '*.test.tsx' | wc -l`.
- By top folder: `pages` 157, `components` 93, `lib` 39, `api` 18, `router.*` 9, `test` 3, `hooks` 1, `store` 1, and three at the top of `src` (`dev-proxy`, `index-html`, `lint-bans`).
- Call sites of `it(` or `test(`, including `.each` (counted with the line pattern `^\s*(it|test)(\.\w+)?\(`): 3,053; `.each` call sites: 208; `describe(` call sites: 781. These are lexical counts of source lines, not the number of tests that run, because `.each` expands and loops repeat.
- Tests that are skipped, `.todo`, or `.only` in these files: none, from `grep -E '\.(skip|todo|only)\('`.

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no tool.
- [ ] C4 Not applicable: no setting or variable.
- [ ] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no event.
- [ ] C7 Test helpers are named in Rules 8 and 9.
- [ ] C8 Pinning tests are named above.
- [ ] C9 Related ADR: none.
- [ ] C10 Open questions below.
- [ ] C11 Facts stated above.
- [ ] Feature-specific: `cd frontend && npm test` runs the suite with no backend and no browser.

## Open questions

> [!question] The test-file counts above give 324 files and about 3,000 call sites. No coverage figure is measured in this note. CONTRIBUTING.md does not state a target.

> [!question] No test pins the exclusion of test files and of `src/test/` from the colour scan (Edge case 4). Rule 11 depends on it.
