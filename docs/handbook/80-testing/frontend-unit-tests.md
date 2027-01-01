---
title: Frontend unit tests
type: note
area: testing
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/vite.config.ts
  - frontend/package.json
  - frontend/tsconfig.app.json
  - frontend/eslint.config.js
  - frontend/headMarkers.ts
  - frontend/devProxy.ts
  - frontend/src/test/**
  - frontend/src/**/*.test.ts
  - frontend/src/**/*.test.tsx
  - frontend/src/index-html.test.ts
  - frontend/src/lint-bans.test.ts
  - frontend/scripts/screenshots/lightPin.mjs
design_sections:
  - "Docs, screenshots and tests"
  - "Colours: tokens, not palette classes"
migrations: []
openapi_tags: []
aliases: [vitest, frontend tests, jsdom]
---
# Frontend unit tests

The frontend's unit tests run with Vitest in the jsdom environment, under `frontend/src`. Each
test file sits beside the module or page it tests, and the component and page tests render the
real React tree with Testing Library. Twelve of the test files are not about a single module: they
read the source tree, a stylesheet, a script or the OpenAPI file, or run ESLint, and fail when a
colour, a markup marker, a rendering call or a banned pattern appears. This note covers the
runner, its setup, the helpers, the mocking conventions, the guard-style tests, how many tests
there are, and which files pin the 1.3.0 screens (copy recipients, the passkey click, group
archive). The browser tests are in [[end-to-end-and-csp-tests]].

**Spec:** `DESIGN.md` has no section on the frontend unit-test runner. Its section "Docs, screenshots and tests" covers one feature's tests (the Settings pages), and its section "Colours: tokens, not palette classes" states the colour guard and the contrast test. This note maps the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the Vitest configuration; the setup file; the shared render helpers and the fixture; the mocking conventions the tests use; the layout and counts of the test files; the guard-style tests; how the suite runs locally and in CI; which test files cover the 1.3.0 screens.
Out: browser tests ([[end-to-end-and-csp-tests]]); the frontend's code map ([[frontend-architecture]]); the colour tokens themselves ([[theme-and-no-flash]]); the CI jobs in full ([[ci-pipelines]]); the PR guard that asks for tests ([[test-guards]]).

See also [[admin-hubs]] for the admin hub links and tab bar.

## Concepts

- jsdom: a DOM implementation in Node. It has no layout and no CSS engine, and it has no `matchMedia` and no `Worker`. Layout and the Web Worker are tested in the browser suite instead.
- Guard-style test: a unit test that reads source text or lint results and fails on a pattern, not on a behaviour.
- Theme token: a named colour defined in `frontend/src/index.css`. Components use tokens, not Tailwind palette classes. See [[theme-and-no-flash]].
- Held options: the WebAuthn creation options the Account page fetches once and keeps until the person clicks. The passkey tests below pin that flow. See [[passkeys]].

## Data

Not applicable: the tests read no database. They use fixtures in code: the inline objects in each test, and one shared builder, `kpiResponse(over)` in `frontend/src/test/kpiFixture.ts`, which returns what `GET /reports/kpi` answers for a period with data in every card. Only `ReportsPage.test.tsx` imports it. (src: frontend/src/test/kpiFixture.ts#kpiResponse)

## Rules

1. `npm test` runs `vitest run`, which runs every file matching `src/**/*.test.ts` and `src/**/*.test.tsx`. The Playwright specs are named `*.spec.ts` under `e2e/` and `e2e-csp/`, so Vitest does not collect them. (src: frontend/package.json:10) (src: frontend/vite.config.ts#"include: ['src/**/*.test.ts', 'src/**/*.test.tsx']")
2. Vitest runs in jsdom, not Node, because the API client's 401 handler reads `window.location`. (src: frontend/vite.config.ts#"environment: 'jsdom'")
3. The Markdown formatter is replaced in tests by an in-thread module: the alias maps the import `@/lib/markdownBackend` to `src/lib/markdownBackend.inthread.ts`, because jsdom has no `Worker`. The browser build uses `markdownBackend.ts`, a Web Worker with a time budget; the in-thread module has none, so the time budget is measured only in the browser suite. (src: frontend/vite.config.ts#"markdownBackend.inthread.ts") (src: frontend/src/lib/markdownBackend.inthread.ts#runFormat)
4. Vitest runs without `globals`, so Testing Library does not register its own cleanup. The setup file registers `afterEach(cleanup)`, which unmounts each test's DOM; without it one test's elements are matched by the next. (src: frontend/src/test/setup.ts#"import { cleanup, configure }")
5. Async queries wait up to 5000 ms, and a test may run for up to 15000 ms. The test timeout must stay above the query wait, so a failing wait reports the DOM dump and not "Test timed out". (src: frontend/src/test/setup.ts#"asyncUtilTimeout: 5000") (src: frontend/vite.config.ts#"testTimeout: 15000")
6. `restoreMocks` is on, so a spy made by one test is restored before the next. (src: frontend/vite.config.ts#"restoreMocks: true")
7. The setup file gives jsdom a `matchMedia` that reports `matches: false` for every query, if the page has none. The breakpoint behaviour is tested in the browser suite. (src: frontend/src/test/setup.ts#"typeof window.matchMedia")
8. `renderWithQuery(ui)` renders a component inside a fresh `QueryClient` with `retry: false` and `gcTime: 0` for queries and `retry: false` for mutations, so a retrying query does not turn an assertion failure into a timeout and a cache does not leak between tests. It returns the Testing Library result plus the `queryClient`. 216 test files use it. (src: frontend/src/test/render.tsx#renderWithQuery)
9. `renderNow(ui)` renders inside an async `act` so the Markdown formatter, which runs in this thread under test and settles within microtasks, finishes before it returns. 6 test files use it. (src: frontend/src/test/formatted.tsx#renderNow)
10. Assertions use Vitest's `expect` with Testing Library queries and `@testing-library/user-event` (169 test files). `@testing-library/jest-dom` is declared in `package.json` but nothing under `frontend/` outside `node_modules` imports it: the setup file does not register its matchers, and no test calls `toBeInTheDocument`. (src: frontend/package.json:61) (src: frontend/src/test/setup.ts#"import { cleanup, configure }")
11. Component and page tests replace the network, not the component tree. 188 test files spy on the shared axios instance (`vi.spyOn(api, 'get')`, `'post'`, `'patch'`, `'put'`, `'delete'`) and answer by URL; 44 mock a whole `@/api/*` module; 172 mock `@tanstack/react-router`, and 147 of those also set the auth store with `useAuthStore.setState`. Tests of the API client itself swap `api.defaults.adapter` to answer each request. The passkey test drives the real Account page through the real client and replaces only the adapter and the browser's credentials API. (test: frontend/src/components/ticket/CopiedOnCard.staff.test.tsx#"shows every address with the account state and the tier each row gives") (test: frontend/src/api/client.reauth.test.ts#"opens the dialog, and sends the request again once the person has proved it") (test: frontend/src/pages/account-passkey-after-step-up.test.tsx#"after a step-up it fetches the options once, and the click creates the key before anything is awaited")
12. `vitest run` does not type-check. `npm run build` runs `tsc -b`, and `tsconfig.app.json` includes the whole of `src`, so a type error in a test file fails the build job and not the test job. (src: frontend/package.json:8) (src: frontend/tsconfig.app.json:31) (src: frontend/src/pages/attachments-download-only.test.tsx#"stayed green")
13. CI runs `npm ci`, `npm run lint` and `npm test`, in that order, in the job "Frontend (lint, test, e2e)" on Node 24, and `npm run build` in the job "Frontend (build)". (src: .github/workflows/ci.yml:61) (src: .github/workflows/ci.yml:69) (src: .github/workflows/ci.yml:72) (src: .github/workflows/ci.yml:103)
14. Several tests read files by a path relative to the working directory (`src`, `index.html`, `public/theme-init.js`, `scripts/screenshots/capture.mjs`, `node_modules/tailwindcss/theme.css`, and `../docs/api/openapi.yaml`), so the suite is run from `frontend/` after `npm ci`. (src: frontend/src/test/theme-colours.test.ts#SRC) (src: frontend/src/test/theme-contrast.test.ts#"node_modules/tailwindcss/theme.css") (src: frontend/src/pages/admin/WebhooksPage.sla-events.test.tsx#"npm test runs from frontend/")
15. The lint-bans test runs ESLint on 17 snippets, each a way round the renderer's rule that every element comes from the component map. Each snippet must draw a message from a rule whose id contains `restricted`. The snippets are: a JSX `dangerouslySetInnerHTML` attribute, an object key, a string key, a computed key and a JSX spread of that prop; assignments to `innerHTML` and `outerHTML`; `insertAdjacentHTML`; `document.write`; four ways to load `rehype-raw` (import, dynamic import, re-export, `require`); two for `hast-util-raw` (import, dynamic import); and two spellings of `allowDangerousHtml`. A second test requires that ordinary JSX and `document.title` draw no message. (src: frontend/src/lint-bans.test.ts#probes) (test: frontend/src/lint-bans.test.ts#"%s is refused") (test: frontend/src/lint-bans.test.ts#"ordinary JSX and ordinary properties are not flagged")
16. The ESLint rules that carry the bans are `no-restricted-syntax` (selectors for the attribute, the property keys, any string literal or template whose text contains `dangerously` in any case, `allowDangerousHtml`, and `import()`, `require()` and re-exports of `rehype-raw` or `hast-util-raw`), `no-restricted-imports` (the two modules and their subpaths) and `no-restricted-properties` (`innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `document.writeln`). (src: frontend/eslint.config.js#"Literal[value=/dangerously/i]") (src: frontend/eslint.config.js#"no-restricted-imports") (src: frontend/eslint.config.js#"no-restricted-properties")
17. Test files (`**/*.test.{ts,tsx}`) and `e2e/**/*.ts` have `no-restricted-properties` switched off, so a test may read `innerHTML`; every other ban still applies to them. (src: frontend/eslint.config.js#"files: ['**/*.test.{ts,tsx}', 'e2e/**/*.ts']") (test: frontend/src/lint-bans.test.ts#"test files may read innerHTML")
18. The colour test fails on any palette class, colour literal or arbitrary colour in a `.ts` or `.tsx` file under `src`, outside the test files, and on a palette utility, raw palette variable or literal colour in a stylesheet outside its token blocks. Nine line rules cover `.ts` and `.tsx`: a palette colour class; an arbitrary colour value; a colour inside an arbitrary value; an arbitrary property with a colour; a hex colour literal; a hex of six or eight digits inside a string; a colour function in a string; a named colour in an attribute or style; a canvas colour assigned from a literal. Three rules cover a stylesheet: a palette colour class, a raw palette variable, a literal colour in a declaration. (src: frontend/src/test/theme-colours.test.ts#RULES) (src: frontend/src/test/theme-colours.test.ts#CSS_RULES) (spec: DESIGN.md, section "Colours: tokens, not palette classes")
19. The colour test also fails on a class string that puts a text colour on a tint it measures under 4.5:1 on in the light theme. The surfaces are `bg-muted`, `bg-muted-strong`, `bg-selected` and `bg-selected-strong`. On the two `muted` surfaces the failing text colours are `fg-faint`, `danger-fg` and `success-fg`; on the two `selected` surfaces only `fg-faint`. Each string literal is its own unit, so the two branches of a ternary are not mixed. (src: frontend/src/test/theme-colours.test.ts#TINTS) (src: frontend/src/test/theme-colours.test.ts#contrastViolations)
20. A line that must keep a literal says why with `theme-ok:` and a reason of at least 10 characters after it; a shorter reason or none does not suppress the finding. A block bracketed by `theme-ok-begin: <reason>` (reason of at least 10 characters) and `theme-ok-end` is skipped and counts as one use. The escape does not apply to a stylesheet. (src: frontend/src/test/theme-colours.test.ts#ESCAPE) (src: frontend/src/test/theme-colours.test.ts#BLOCK_BEGIN) (test: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then")
21. The number of `theme-ok:` and `theme-ok-begin:` lines in the scanned files is capped at 8 (`MAX_THEME_OK`); raising the cap is a reviewed change. At this commit there are 8: two in `components/charts/exportImage.ts`, and one each in `components/MFAEnrollForm.tsx`, `components/reports/exportElement.ts`, `lib/theme.ts`, `pages/admin/settings/sections/IconSection.tsx`, `pages/admin/settings/EmailTemplatesTab.tsx` (the block) and `pages/admin/StatusesPage.tsx` (counted by script over the scanned files), so the next one fails the test. (src: frontend/src/test/theme-colours.test.ts#MAX_THEME_OK) (test: frontend/src/test/theme-colours.test.ts#"uses theme-ok: at most")
22. In a stylesheet the token blocks (`:root`, `.dark`, `:root.dark`, `@theme inline`, optionally inside `@layer base`) are exempt, and so is any line containing `.hljs-`, whose colours the contrast test checks instead. The scanned stylesheets are `src/index.css` and `src/styles/markdown.css`. (src: frontend/src/test/theme-colours.test.ts#tokenBlockLines) (src: frontend/src/test/theme-colours.test.ts#cssViolation) (test: frontend/src/test/theme-colours.test.ts#"skips the token blocks and nothing else")
23. The probe lists in the colour test are the test of the rules: 41 lines that must be flagged and 28 that must not be (counted by script), plus 5 and 6 for stylesheets. (test: frontend/src/test/theme-colours.test.ts#"flags %s") (test: frontend/src/test/theme-colours.test.ts#"does not flag %s")
24. The contrast test reads the token definitions from the `:root` and `.dark` blocks of `src/index.css` and Tailwind's palette from `node_modules/tailwindcss/theme.css`, resolves `var()` and `color-mix(in oklab, ...)`, composites a translucent token over the card, and asserts a WCAG ratio for each pair a token is meant to be used in: 4.5:1 for text and 3:1 for the focus ring and the five chart colours on the card and the canvas. There are 100 pairs, 100 in the dark theme and 96 in the light theme. (src: frontend/src/test/theme-contrast.test.ts#PAIRS) (test: frontend/src/test/theme-contrast.test.ts#"%s on %s is at least %d:1")
25. Four pairs are not asserted in the light theme because they measure just under 4.5:1: `fg-faint` on `muted`, `danger-fg` on `muted`, `success-fg` on `muted` and `fg-faint` on `selected`. The colour test forbids them in practice (rule 19). (src: frontend/src/test/theme-contrast.test.ts#NOT_IN_LIGHT) (spec: DESIGN.md, section "Colours: tokens, not palette classes")
26. The contrast test also checks that every token a pair names is defined in the light set, that the dark block only overrides names the light block defines, that its colour engine agrees with known values (black on white 21:1, `#767676` on white 4.54:1, Tailwind's gray-500 as `#6a7282`), and that each highlight.js class in `src/styles/markdown.css` has at least 4.5:1 on the code box in both themes, with a dark colour for every class the light set colours. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (test: frontend/src/test/theme-contrast.test.ts#"define the same names in both themes, or inherit them") (test: frontend/src/test/theme-contrast.test.ts#"the engine agrees with known values") (test: frontend/src/test/theme-contrast.test.ts#"has a dark set for every class the light set colours")
27. The index test asserts that `frontend/index.html` has `<!-- ghd:head -->` and `<!-- /ghd:head -->` exactly once each and in that order, and that only the icon `<link>` and the `<title>` stand between them. A link counts as an icon when every token of its `rel` is `icon`, `shortcut` or `apple-touch-icon`. A script, a stylesheet or modulepreload link, a link with no `rel`, a meta tag, a style element, a comment or loose text between the markers is refused with a message that names it; a marker problem is reported before a content problem; markup after the closing marker is not looked at. The build plugin `ghd-head-markers` in `vite.config.ts` runs the same function on the built page and fails the build. (src: frontend/headMarkers.ts#headMarkersProblem) (src: frontend/vite.config.ts#ghdHeadMarkers) (test: frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order") (test: frontend/src/index-html.test.ts#"refuses %s") (test: frontend/src/index-html.test.ts#"reports a marker problem before a content problem")
28. The screenshot test asserts that the capture script stores `ghd.theme=light` before each page load, refuses a page whose root element has the `dark` class (naming the shot), and that `capture.mjs` uses a light colour scheme, calls the pin, and calls the check after the page is prepared and before the picture is taken. (src: frontend/scripts/screenshots/lightPin.mjs#"ghd.theme") (test: frontend/src/test/screenshot-light-pin.test.ts#"stores ghd.theme=light before each page load") (test: frontend/src/test/screenshot-light-pin.test.ts#"refuses a dark page, naming the shot") (test: frontend/src/test/screenshot-light-pin.test.ts#"is wired into capture.mjs: a light colour scheme, the pin, and the check before each shot")
29. The dev-proxy test asserts that the Vite dev proxy rewrites the `Origin` a browser sent to the target's own origin, sends none where the request had none, and uses the target's origin without its path. Without that, the server's one request policy refuses a sign-in posted from the dev server's port. (src: frontend/devProxy.ts#devProxy) (test: frontend/src/dev-proxy.test.ts#"rewrites the Origin a browser sent to the target origin") (test: frontend/src/dev-proxy.test.ts#"does not invent an Origin where the request had none") (test: frontend/src/dev-proxy.test.ts#"uses the origin of the target, not its path")
30. The attachments test reads every non-test `.ts` and `.tsx` file under `src` as text (through Vite's `import.meta.glob` with `?raw`) and holds the download-only rule: a file may hold only as many elements that render remote content (`img`, `image`, `object`, `embed`, `iframe`, `frame`, `video`, `audio`, `source`, `track`, `createElement` of those, `dangerouslySetInnerHTML` or a CSS `url(`) as an allow-list of 9 files says; a listed file that no longer renders anything fails; only `src/api/tickets.ts` spells the `/attachments` path, except that `src/api/guest.ts` spells it once, as the guest upload `POST`; every call of `attachmentDownloadUrl` outside `tickets.ts` sits on an `<a>` with a `download` attribute; and no non-test file contains `createObjectURL` or `new Blob(`. See [[adr-0004-attachments-download-only]]. (test: frontend/src/pages/attachments-download-only.test.tsx#"renders nothing that is not on the list") (test: frontend/src/pages/attachments-download-only.test.tsx#"has exactly one way to build an attachment URL") (test: frontend/src/pages/attachments-download-only.test.tsx#"uses the attachment URL only on a link that downloads") (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL")
31. Four more tests read source or a file to pin a structural rule. `api/pathSegments.test.ts` requires every API helper module to route a path value through `seg`. `pages/admin/settings/EmailTemplatesTab.preview-safety.test.ts` requires the template editor's source to hold one `<iframe`, with `sandbox=""` and no `allow-` token, and none of `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `createContextualFragment` or `DOMParser`. `pages/admin/settings/settings-step-up.test.tsx` requires each key in its own list of 21 step-up keys to appear in a `settingKey` attribute in the settings pages' source (see [[settings-shell-and-drafts]] for the six keys of the server's 27 that the list lacks). `lib/theme-init.test.ts` runs `public/theme-init.js` against a throwaway document and requires the same answer as `lib/theme.ts` for 13 stored-value and system-theme cases, and that the script has no import and under 30 lines (see [[theme-and-no-flash]]). (test: frontend/src/api/pathSegments.test.ts#"finds the helper modules") (test: frontend/src/pages/admin/settings/EmailTemplatesTab.preview-safety.test.ts#"has one iframe, and its sandbox is the empty string") (test: frontend/src/pages/admin/settings/settings-step-up.test.tsx#"is tagged on a row or a save button, or exempt with a reason") (test: frontend/src/lib/theme-init.test.ts#"needs no imports and stays small")
32. Two more tests read a stylesheet or the OpenAPI file. `components/TicketText.lazyLayout.test.tsx` reads `src/index.css` to check the lazy-layout rules (see [[markdown-pipeline]]). `pages/admin/WebhooksPage.sla-events.test.tsx` reads the `WebhookEvent` enum from `docs/api/openapi.yaml` and requires the Webhooks page to offer exactly those events. (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"has a height estimate that needs no lh unit") (test: frontend/src/pages/admin/WebhooksPage.sla-events.test.tsx#"offers sla.breached and sla.at_risk, which All events covers")
33. Nine test files import `axe-core` and run `axe.run` on the rendered DOM in jsdom, expecting an empty `violations` list: `CCChips`, `CanReplyBox`, `CopiedOnCard.views`, `RelationPicker`, `guest-cc-link`, `after-upgrade`, `TicketsSection.cc`, `SubmissionsSection.positions` and `WebhooksPage.layout` (the message layout editor of #697, with an editor open) (the `TicketsSection.cc` run turns the `region` rule off). The browser suite runs axe on whole pages in its own specs. See [[accessibility]]. (test: frontend/src/components/ticket/CCChips.test.tsx#"has no axe violations with a marked chip") (test: frontend/src/components/ticket/CanReplyBox.test.tsx#"has no axe violations") (test: frontend/src/components/ticket/RelationPicker.test.tsx#"has no axe violations") (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"is keyboard operable and has no axe violations with an editor open")
34. Ten tests import the real router (`@/router`) and the auth store and drive the router: `router.after-upgrade`, `router.audit-guard`, `router.connect`, `router.email-templates-guard`, `router.mfa-cleanup`, `router.reports-guard`, `router.return-to`, `router.route-error`, `router.settings-pages` and `router.webhooks-guard`. They pin route behaviour described in [[routing-and-guards]]. An eleventh file, `components/theme/RootShell.test.tsx`, imports `@/router` only to read the root route's component (it does not import the auth store). (test: frontend/src/router.reports-guard.test.tsx#"turns a requester back to the dashboard") (test: frontend/src/router.audit-guard.test.tsx#"lets an administrator in")

## Edge cases

1. A snippet puts `dangerouslySetInnerHTML` on an element through a computed key, or through a JSX spread, with the name built from two strings. The lint rule still refuses it, because the string literal `'dangerously'` matches the selector `Literal[value=/dangerously/i]`. (test: frontend/src/lint-bans.test.ts#"%s is refused")
2. A `theme-ok` comment with a short reason (`short`) or with no reason does not suppress a violation. (test: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then")
3. A ninth `theme-ok` use fails the cap. (test: frontend/src/test/theme-colours.test.ts#"uses theme-ok: at most")
4. The colour scan skips every `*.test.ts(x)` file and everything under `src/test/`. One test asserts that the scan finds more than 100 files, finds `components/ui/button.tsx`, and does not find `test/theme-colours.test.ts`, which holds palette classes as probes. That file satisfies both exclusions, so a test file elsewhere and a helper under `src/test/` are each skipped but not individually pinned. (test: frontend/src/test/theme-colours.test.ts#"scans the source")
5. A colour guard probe such as `// see #443 for the editor` or `const a = '#'` is not a colour: a bare issue number in a comment and a lone `#` are clean, while a quoted `'#6b7280'` is flagged. (test: frontend/src/test/theme-colours.test.ts#"does not flag %s") (test: frontend/src/test/theme-colours.test.ts#"flags %s")
6. A stylesheet line for a highlight.js class, such as `[data-md-body] code .hljs-quote { color: #4b5563; }`, is not flagged by the colour test. (test: frontend/src/test/theme-colours.test.ts#"does not flag %s")
7. `document.writeln` is in the `no-restricted-properties` list in `eslint.config.js`, but the lint-bans test has no snippet for it. (src: frontend/eslint.config.js#"property: 'writeln'")
   > [!question] No test pins this.
8. A new `.tsx` file in a directory that has no test file is not blocked by the pull-request test guard for TypeScript: the guard warns only. A new file in a directory that has tests is blocked unless it has a sibling test, the change touches a test in that directory, or the change only moves code the directory already had. See [[test-guards]]. (src: scripts/check-test-coverage.sh#"Not blocking for TypeScript yet")
   > [!question] No test pins this.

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

Not applicable as a page. The test files sit beside the pages and components they test. A feature variant carries a suffix (`CopiedOnCard.staff.test.tsx`, `AuditFeed.copies.test.tsx`), a page test is usually named for the screen in kebab case (`new-ticket-cc.test.tsx`), and a route test is `router.<topic>.test.tsx`. The count by top folder is under "Counts".

## Configuration

Not applicable: Vitest reads only `frontend/vite.config.ts` and the setup file. No environment variable is read. The commands are `npm test` (`vitest run`) and `npm run test:watch` (`vitest`), both in `frontend/`; `npm run lint` is `eslint .`. (src: frontend/package.json:10) (src: frontend/package.json:11) (src: frontend/package.json:9)

Toolchain, from `package.json`: `vitest` ^5.0.5, `jsdom` ^30.0.1, `@testing-library/react` ^16.3.3, `@testing-library/user-event` ^14.6.7, `axe-core` ^4.14.1, `eslint` ^9.39.4 with `typescript-eslint`, and `vite` ^8.3.5. (src: frontend/package.json:80) (src: frontend/package.json:75)

## Events and audit

Not applicable.

## Security notes

- The colour test and the contrast test keep the theme's readable pairs from regressing. They do not test the server's headers.
- The lint-bans test is the check that the renderer's rule against raw HTML is still enforced. A removed rule fails the snippet that needed it. (test: frontend/src/lint-bans.test.ts#"%s is refused")
- The attachments test reads source text, so it cannot follow a value between files, see a URL assembled from pieces, or see an element built by a function call. Its own header says a green run means nobody did the obvious thing, not proof. Script that fetches the bytes and renders them itself is covered by nothing on the server. The three checks that hold the rule on the server side are in [[adr-0004-attachments-download-only]]. (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL")
- The template-editor test pins the preview iframe as the only frame and its sandbox as empty, because the preview shows markup an administrator typed on the origin staff sessions live on. (test: frontend/src/pages/admin/settings/EmailTemplatesTab.preview-safety.test.ts#"has one iframe, and its sandbox is the empty string")

## Tests that pin it

Guard-style tests (rules 15 to 32):

- `frontend/src/lint-bans.test.ts#"%s is refused"`: 17 snippets, each refused by a `restricted` rule; with the two other tests of the file, 19 tests.
- `frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal"`: the scan finds nothing in `src`.
- `frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined"`: each pair's tokens exist.
- `frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order"`: the page markers.
- `frontend/src/test/screenshot-light-pin.test.ts#"is wired into capture.mjs: a light colour scheme, the pin, and the check before each shot"`: the capture script keeps the pin.
- `frontend/src/pages/attachments-download-only.test.tsx#"renders nothing that is not on the list"`: the allow-list of renderers.

Tests added or extended with the 1.3.0 features. Each row names the files and one test that pins the screen's main rule; the screens themselves are described in the linked notes.

| Area | Test files (under `frontend/src`) | One pinned rule |
|---|---|---|
| Copy recipients: the chips, the card, the box ([[copy-recipients]]) | `components/ticket/CCChips.test.tsx`, `CopiedOnCard.staff.test.tsx`, `CopiedOnCard.views.test.tsx`, `CanReplyBox.test.tsx`, `RelationPicker.test.tsx`, `ReplyComposer.copies.test.tsx`, `AuditFeed.copies.test.tsx` | (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"has no Can reply box, and sends an add as exactly {emails}") |
| Copy recipients: the ticket page and the new-ticket form | `pages/ticket-detail-copy.test.tsx`, `ticket-detail-copy-replies.test.tsx`, `new-ticket-cc.test.tsx` | (test: frontend/src/pages/ticket-detail-copy.test.tsx#"gives a read-only copy no reply composer, and says why") (test: frontend/src/pages/new-ticket-cc.test.tsx#"is hidden from a requester in the guest position Off, and still offered to staff") |
| Copy recipients: the guest link | `pages/guest-cc-link.test.tsx`, `guest-ticket-sides.test.tsx`, `guest-reply-limit.test.tsx`, `lib/replyByline.test.ts` ([[guest-access]]) | (test: frontend/src/pages/guest-cc-link.test.tsx#"notice: a read-only copy gets no reply box and no attach") |
| Copy recipients: the settings | `pages/admin/settings/sections/TicketsSection.cc.test.tsx`, `SubmissionsSection.positions.test.tsx`, `GuestPositionGroup.test.tsx`, `guestPosition.test.ts`, `lib/copyPosition.test.ts` | (test: frontend/src/pages/admin/settings/sections/SubmissionsSection.positions.test.tsx#"Off writes both keys false") |
| Passkey add waits for a click ([[passkeys]], [[fresh-proof-reauth]]) | `pages/account-passkey-after-step-up.test.tsx`, `api/passkeys.test.ts`, `pages/account-step-up.test.tsx` | (test: frontend/src/pages/account-passkey-after-step-up.test.tsx#"after a step-up it fetches the options once, and the click creates the key before anything is awaited") (test: frontend/src/api/passkeys.test.ts#"registrationUsable: fresh, too old, and after a session-rotating call in this tab") |
| Admin hubs and their tabs (#594) | `components/LinkTabs.test.tsx`, `Layout.hub-tabs.test.tsx`, `AdminNavSections.test.tsx`, `Layout.routing-nav.test.tsx`, `Layout.webhooks-nav.test.tsx`, `lib/adminNav.test.ts` | (test: frontend/src/lib/adminNav.test.ts#"lists every admin page once, at the address it has today") (test: frontend/src/components/LinkTabs.test.tsx#"is a nav with the given name, holding one link per tab, in order") |
| Custom field rules: staff only, locked, required to resolve (#603; [[custom-fields]]) | `pages/admin/custom-fields-staff-only.test.tsx`, `custom-fields-required-to-resolve.test.tsx`, `categories-staff-only.test.tsx`, `categories-required-to-resolve.test.tsx`, `components/ticket/CustomFieldsPanel.test.tsx`, `pages/ticket-detail-resolve-refused.test.tsx` | (test: frontend/src/pages/admin/custom-fields-required-to-resolve.test.tsx#"is a checkbox on each place, named for the place, ticked where the place requires it") (test: frontend/src/pages/admin/custom-fields-staff-only.test.tsx#"asks anyway when the count of tickets could not be loaded") |
| Webhook message layouts (#697; [[webhooks]]) | `pages/admin/WebhooksPage.layout.test.tsx` | (test: frontend/src/pages/admin/WebhooksPage.layout.test.tsx#"lists only the subscribed events") |
| Maintenance state and screen (#873; [[fresh-proof-reauth]]) | `lib/maintenance.test.ts`, `api/client.maintenance.test.ts`, `components/MaintenanceScreen.test.tsx`, `components/RouteError.maintenance.test.tsx`, `App.maintenance.test.tsx` | A `503 maintenance` enters the state and never sends the person to sign in; the screen reloads once `/health` says ok |
| Idempotency-Key on ticket create and reply | `lib/idempotencyKey.test.ts`, `components/ticket/ReplyComposer.idempotency.test.tsx`, `pages/new-ticket-idempotency.test.tsx`, `api/tickets.test.ts` | (test: frontend/src/pages/new-ticket-idempotency.test.tsx#"a resubmit after a failure reuses the key") (test: frontend/src/lib/idempotencyKey.test.ts#"is a value the server accepts, and a fresh one each time") |
| Single sign-on parity: SAML relink, OIDC codes, the MFA profile, binding and domain exemption ([[saml]], [[oidc]]) | `pages/login-saml-relink.test.tsx`, `login-sso-oidc-codes.test.tsx`, `pages/admin/saml-section.test.tsx`, `settings/sections/OIDCSettingsSection.test.tsx`, `SSOMFAClaimWarning.test.tsx`, `components/InsecureConfigBanner.oidc.test.tsx`, `pages/admin/user-sso-binding.test.tsx`, `user-domain-exemption.test.tsx` | (test: frontend/src/pages/login-saml-relink.test.tsx#"says why, hides the single sign-on buttons and offers Start over") (test: frontend/src/pages/admin/user-sso-binding.test.tsx#"clears it after a confirmation that says what happens next") |
| Group archive ([[groups-and-scope]]) | `pages/admin/groups-archive.test.tsx`, `categories-archived-group.test.tsx`, `routing-archived-group.test.tsx`, `pages/ticket-detail-archived-group.test.tsx` | (test: frontend/src/pages/admin/groups-archive.test.tsx#"asks first, then sends active false") |

## Counts

Counted at verified_at (075d1109ff3d), by script. The browser suite is counted in [[end-to-end-and-csp-tests]].

- Vitest files: 370 (295 `.tsx`, 75 `.ts`), from `find frontend/src -name '*.test.ts' -o -name '*.test.tsx' | wc -l`.
- By top folder: `pages` 185 (99 under `pages/admin`, 86 elsewhere), `components` 105, `lib` 44, `api` 19, `router.*` 9, `test` 3, `hooks` 1, `store` 1, and three at the top of `src` (`dev-proxy`, `index-html`, `lint-bans`). The nine groups sum to 370.
- Call sites of `it(` or `test(`, including `.each` (counted with the line pattern `^\s*(it|test)(\.\w+)?\(`): 3,376; `.each` call sites: 235 (`^\s*(it|test)\.each`); `describe(` call sites, including `describe.each`: 876 (`^\s*describe(\.\w+)?\(`). These are lexical counts of source lines, not the number of tests that run, because `.each` expands and loops repeat. No test run was made to count executed tests.
- Tests that are skipped, `.todo`, or `.only` in these files: none, from `grep -E '\.(skip|todo|only)\('`.

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: no route.
- [ ] C3 Not applicable: no tool.
- [ ] C4 Not applicable: no setting or variable.
- [x] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no event.
- [x] C7 Test helpers are named in Rules 8 and 9, and the fixture under Data.
- [x] C8 Pinning tests are named above.
- [ ] C9 Related ADR: [[adr-0004-attachments-download-only]].
- [x] C10 Open questions below.
- [x] C11 Facts stated above.
- [x] Feature-specific: `cd frontend && npm ci && npm test` runs the suite with no backend and no browser.
- [x] Feature-specific: the setup file registers cleanup, the 5000 ms query wait and the `matchMedia` stub; `vite.config.ts` sets jsdom, the in-thread Markdown alias, `restoreMocks` and the 15000 ms timeout.
- [x] Feature-specific: the guard-style tests of rules 15 to 32 exist and pass, including the cap of 8 `theme-ok` uses.

## Open questions

No code-versus-DESIGN disagreement was found in this note's sources. Two plain facts for the owner, stated in the rules above: `@testing-library/jest-dom` is declared and never imported (rule 10), and the `theme-ok` cap is fully used (rule 21). The step-up test's key list is described in [[settings-shell-and-drafts]], which holds the question about it.
