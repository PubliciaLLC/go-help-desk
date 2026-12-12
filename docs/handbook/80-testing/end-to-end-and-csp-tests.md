---
title: End-to-end and CSP browser tests
type: note
area: testing
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/playwright.config.ts
  - frontend/playwright.csp.config.ts
  - frontend/e2e/**
  - frontend/e2e-csp/**
  - frontend/scripts/csp-server.mjs
  - backend/internal/server/security_headers.go
  - backend/internal/server/security_headers_worker_test.go
  - .github/workflows/ci.yml
design_sections:
  - "Docs, screenshots and tests"
migrations: []
openapi_tags: []
aliases: [playwright, e2e, e2e-csp, csp-server]
---
# End-to-end and CSP browser tests

The browser tests drive the production build of the React app in Chromium and WebKit with
Playwright. Every backend call is answered by a mock that the test sets up, so the tests need
neither PostgreSQL nor the Go server. A second, smaller Playwright suite serves the same build
behind a copy of the backend's Content-Security-Policy, to check that the shipped page still
works under it. CI runs the first suite. It does not run the second. This note covers both.

**Spec:** `DESIGN.md`, section "Docs, screenshots and tests", and the references to `e2e` and `e2e-csp` inside the Reports text in section "KPI reports". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the two Playwright configurations; the web server each one starts; the mock helpers; the spec files and what they cover; the CSP server; the skips and the projects; how CI runs the first suite.
Out: Vitest ([[frontend-unit-tests]]); the Content-Security-Policy itself ([[headers-and-csp]]); the CI job list ([[ci-pipelines]]).

## Concepts

- Production build served by `vite preview`: the bundle that ships, served on a port the test chooses. See Rule 4.
- Mock: a Playwright route handler that answers a `/api/v1/**` request from a table in the test. The helpers are in `frontend/e2e/mock.ts`.
- Project: a Playwright browser target. Three exist: `chromium`, `webkit` and `markdown-dos`.

## Data

Not applicable: the tests hold their own fixtures in `frontend/e2e/mock.ts` and in each spec. No database is used.

## Rules

1. The default suite runs the spec files in `frontend/e2e`. The config sets no retries, so a failing test fails the run. (src: frontend/playwright.config.ts#"testDir: './e2e'") (src: frontend/playwright.config.ts#"retries: 0")
2. Tests run in parallel within a file, and the config sets `fullyParallel: true`. (src: frontend/playwright.config.ts#"fullyParallel: true")
3. A trace is kept for a failing test, and a list reporter prints the results. (src: frontend/playwright.config.ts#"reporter: 'list'") (src: frontend/playwright.config.ts#"trace: 'retain-on-failure'")
4. The web server is the production build. Without `PW_DEV=1`, the command builds the app into `dist-e2e-<port>`, then runs `vite preview` on `127.0.0.1` at the same port with `--strictPort`. (src: frontend/playwright.config.ts#"npx vite build --outDir ${outDir}") (src: frontend/playwright.config.ts#"process.env.PW_DEV === '1'")
5. The port is `PW_PORT`, default 5183. A value outside 1 to 65535 stops the config with an error. (src: frontend/playwright.config.ts#"PW_PORT must be a port number")
6. An existing server on the port is reused only when `PW_REUSE=1`. Otherwise Playwright starts its own server and the run fails if the port is held. (src: frontend/playwright.config.ts#"process.env.PW_REUSE === '1'") (doc: CONTRIBUTING.md, section "Frontend tests")
7. The web server has a 180-second start timeout, because a build on a loaded machine can take about a minute. (src: frontend/playwright.config.ts#"timeout: 180_000")
8. The `chromium` project runs every spec except `markdown-dos.spec.ts`. (src: frontend/playwright.config.ts#"testIgnore: /markdown-dos")
9. The `markdown-dos` project runs only `markdown-dos.spec.ts`. It depends on the `chromium` project, so it starts after that project finishes, and it sets `fullyParallel: false`, so its tests in the file run one after another. (src: frontend/playwright.config.ts#"testMatch: /markdown-dos")
10. The `webkit` project runs every spec except `markdown-dos.spec.ts`. (src: frontend/playwright.config.ts#"name: 'webkit'")
11. `mockApi` answers each `/api/v1/**` request with a fixture from its table, or with an empty array for a path it does not name. It never falls through to the network. (src: frontend/e2e/mock.ts#mockApi)
12. `mockAdminApi` first installs `mockApi`, then answers GET requests from its own table and calls `route.fallback()` for every other request. The fallback hands the request to `mockApi`'s handler, which answers it, so no API request reaches the preview server. Playwright runs the most recently registered matching route first. (src: frontend/e2e/mock.ts#mockAdminApi) (src: frontend/e2e/mock.ts#mockApi)
13. `mockCti` answers categories requests and falls back for the rest, to `mockApi` when the spec registered it first. (src: frontend/e2e/mock.ts#mockCti)
14. The axe test runs 17 page cases at 1280 pixels in each of the light and dark themes. At 375 pixels it runs only the `login` and `ticket list` cases, in each theme. A case fails when axe reports a violation that is not in the `KNOWN` list, and that list is empty. (src: frontend/e2e/axe-theme.spec.ts#"const CASES: Case[] = [") (src: frontend/e2e/axe-theme.spec.ts#"test.describe(`axe, ${theme} theme, 375px`") (src: frontend/e2e/axe-theme.spec.ts#"const KNOWN: string[] = []")
15. The axe test's rules are colour contrast, form labels, button names and every `aria-*` rule. (src: frontend/e2e/axe-theme.spec.ts#"Rules: colour contrast, form labels, button names and every aria-* rule")
16. The Markdown timing tests assert wall-clock bounds. One samples six animation-frame round trips on the page while hostile text is formatted, and asserts that the slowest one took less than 1500 ms. Several wait up to 8000 ms for a formatted or collapsed result to appear. (src: frontend/e2e/markdown-dos.spec.ts#"a normal post is still formatted, and soon") (src: frontend/e2e/markdown-dos.spec.ts#"the page stopped answering while the text was formatted")
17. The CSP config serves `dist` through `scripts/csp-server.mjs` on port 5199, and has no reuse. (src: frontend/playwright.csp.config.ts#"node scripts/csp-server.mjs dist 5199") (src: frontend/playwright.csp.config.ts#"reuseExistingServer: false")
18. The CSP server sends the policy on every response and refuses a path that escapes `dist`. A path that is a sibling of `dist` with the same prefix is refused, because the check is `startsWith(dist + sep)`. (src: frontend/scripts/csp-server.mjs#"dist + path.sep") (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"does not reach a sibling of dist")
19. A malformed percent escape is answered `400`, and the server keeps serving. (src: frontend/scripts/csp-server.mjs#"res.statusCode = 400") (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"a malformed percent escape is answered 400 and the server keeps serving")
20. The CSP server's policy is a copy of the backend's `defaultCSP`. A Go test fails when the copy is not a substring of the script. (src: frontend/scripts/csp-server.mjs#"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline';") (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)
21. `npm run test:e2e:csp` builds the app, then runs `playwright test -c playwright.csp.config.ts`. (src: frontend/package.json:14)
22. The CI frontend job runs `npm run test:e2e` and does not run `test:e2e:csp`. (src: .github/workflows/ci.yml:80)

## Edge cases

1. A test in `reports.spec.ts` checks downloads only in Chromium, because the test skips other browsers. (test: frontend/e2e/reports.spec.ts#"the downloads are checked in Chromium")
2. A test in `theme.spec.ts` skips WebKit, because focus rings differ there. (test: frontend/e2e/theme.spec.ts#"focus-visible heuristics differ in WebKit")
3. `axe-theme.spec.ts` says in a comment that it is Chromium only. The spec has no browser check, and the config runs every non-Markdown spec in WebKit as well. (src: frontend/e2e/axe-theme.spec.ts#"axe results do not differ by engine") > [!question] No test pins which engine the axe test runs in. The comment and the config disagree. Which is intended?
4. A CSP that blocks a `data:` image breaks the Reports image download. The CSP suite checks it. CI does not run the CSP suite. (test: frontend/e2e-csp/reports-image-under-csp.spec.ts#"Download image works under the production CSP") > [!question] This is the case DESIGN describes as failing the build. See Open questions.
5. The sandboxed HTML preview of an email template is not blocked by the page's policy, and runs nothing. (test: frontend/e2e-csp/email-template-preview.spec.ts#"the sandboxed preview is not blocked by the page policy, and runs nothing")
6. A hostile post is formatted in the worker under the CSP, and the output degrades to plain text. (test: frontend/e2e-csp/worker-under-csp.spec.ts#"hostile input still degrades to plain text under the CSP")
7. A post that runs over its time budget is shown as written, its worker is terminated, and the next post formats. (test: frontend/e2e/markdown-dos.spec.ts#"a post that overruns the time budget is shown as written, its worker is terminated, and the next post formats")
8. `passkey-step-up.spec.ts` runs only in Chromium: it skips other browsers, because its CDP virtual authenticator is Chromium-only. It goes in by `localhost` and not `127.0.0.1`, because a WebAuthn relying-party id cannot be an IP address. It checks the Account page's click-to-add after a step-up: no options request on load, one after the proof, and the key created by the click. (spec: DESIGN.md, section "Passkeys (WebAuthn)")

## Flows

```mermaid
sequenceDiagram
    participant P as Playwright runner
    participant W as web server
    participant S as spec file
    participant B as browser
    P->>W: start (vite build, then vite preview on PW_PORT)
    W-->>P: ready at origin
    P->>S: run each test
    S->>B: page.route('**/api/v1/**') from mock.ts
    S->>B: goto the page
    B->>W: GET the built app
    B->>B: API calls answered by the mock
    S-->>P: assertions
```

Caption: one browser test in the default suite, from the web server to the mocked API. (src: frontend/playwright.config.ts#"npx vite build --outDir ${outDir}") (src: frontend/e2e/mock.ts#mockApi)

## Interfaces

### REST

Not applicable: the tests define no route. They answer calls to the routes listed in [[route-map]], from fixtures.

### MCP tools

Not applicable.

### UI

The specs under `frontend/e2e/` cover these areas, by file name: mobile layout (`mobile-layout.spec.ts`, 44 `test(` call sites, the largest), Markdown (`markdown.spec.ts`, `markdown-dos.spec.ts`, `long-text.spec.ts`, `lazy-layout.spec.ts`), the ticket list and detail (`ticket-filters.spec.ts`, `ticket-views.spec.ts`, `ticket-followers.spec.ts`), custom fields, reports, theme, the account and connected apps, MCP connections (`connect.spec.ts`, `connected-apps.spec.ts`), SAML (`saml-settings.spec.ts`, `saml-server-problem.spec.ts`), the after-upgrade wizard, email templates, branding, the dashboard, and axe (`axe-theme.spec.ts`). The spec files are named here by area. The Counts section gives how many there are.

## Configuration

These variables belong to the browser tooling. None is read by `backend/internal/config`, and none is in [[env-vars]].

| Name | Read by | Default | Effect |
|---|---|---|---|
| `PW_PORT` | `playwright.config.ts` | 5183 | The port of the web server. (src: frontend/playwright.config.ts#"process.env.PW_PORT ?? 5183") |
| `PW_DEV` | `playwright.config.ts` | unset | `1` runs the Vite dev server instead of the production build. (src: frontend/playwright.config.ts#"process.env.PW_DEV === '1'") |
| `PW_REUSE` | `playwright.config.ts` | unset | `1` reuses a server already on `PW_PORT`. (src: frontend/playwright.config.ts#"process.env.PW_REUSE === '1'") |

The Chromium path `/opt/pw-browsers/chromium-1194/chrome-linux/chrome` is used when it exists, and Playwright's own browser otherwise. (src: frontend/playwright.config.ts#"/opt/pw-browsers/chromium-1194/chrome-linux/chrome")

## Events and audit

Not applicable.

## Security notes

- The CSP suite is the only check that the shipped page runs under the policy. It is not in CI. See Open questions.
- The CSP server refuses a path outside `dist` and answers unknown paths with `index.html`, so a request cannot read a file next to the build. (src: frontend/scripts/csp-server.mjs#"f = path.join")
- The CSP server binds to `127.0.0.1`. (src: frontend/scripts/csp-server.mjs#"listen(port, '127.0.0.1'")

## Tests that pin it

- `frontend/e2e-csp/csp-server-traversal.spec.ts#"a real file inside dist is still served"`: a file in `dist` is served.
- `frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post"`: the same-origin worker loads under the policy.
- `frontend/e2e-csp/email-template-preview.spec.ts#"the sandboxed preview is not blocked by the page policy, and runs nothing"`: the sandboxed preview frame.
- `backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker`: the policy still admits the worker.
- `frontend/e2e/markdown-dos.spec.ts#"220 hostile replies keep the heap bounded, on open and after jumping through them"`: the heap bound on hostile replies.

## Counts

Counted from the tree as it stands when this page is written, not at verified_at (886631b1), which is older.

- Spec files in `frontend/e2e`: 30. In `frontend/e2e-csp`: 4 (`find ... -name '*.spec.ts' | wc -l`).
- Call sites of `test(` across all 34 files: 221 at the start of a line (226 anywhere on a line, by a line regex). `test.describe` call sites: 86. Skipped tests: 3 (`reports.spec.ts`, `theme.spec.ts`, `passkey-step-up.spec.ts`), from `grep -E 'test\.(skip|fixme|only)'`.
- `test(` call sites per spec, largest first: `mobile-layout.spec.ts` 44, `ticket-filters.spec.ts` 15, `theme.spec.ts` 12, `custom-fields.spec.ts` 11, `markdown.spec.ts` 10. The `e2e-csp` files hold 7 call sites in total.
- Axe cases: 17 (the entries of `CASES`, lines 80 to 113 of `axe-theme.spec.ts`; two entries are written over several lines (`guest submit` and `mfa cleanup`; the `mfa cleanup` entry is the one for the restricted-session screen)). Axe tests in all: 38 (17 per theme at 1280 pixels, plus 2 per theme at 375 pixels), from the two `for` loops over `['light', 'dark']` and the `filter` on `login` and `ticket list`. Each browser project runs them, so 76 across `chromium` and `webkit`.
- Files that call `page.route` or a mock helper: 30 of 30 in `frontend/e2e`. 23 call `page.route` directly; the other 7 (`branding-icon`, `dashboard`, `lazy-layout`, `long-text`, `reports`, `select`, `ticket-views`) call `mockApi`, `mockCti`, `mockSiteIcon`, `mockAdminApi` or `mockConnect` from `e2e/mock.ts`, which call `page.route`.

The list of spec files that CONTRIBUTING.md names is incomplete. It names 10 of the 30 files in `frontend/e2e`.

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: the tests define no route.
- [ ] C3 Not applicable: no tool.
- [ ] C4 Browser variables are listed in Configuration.
- [ ] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no event.
- [ ] C7 Spec files are named in the UI section.
- [ ] C8 Pinning tests are named above.
- [ ] C9 Related ADR: none.
- [ ] C10 Open questions below.
- [ ] C11 Facts stated above.
- [ ] Feature-specific: `cd frontend && npx playwright install chromium webkit && npm run test:e2e` runs the default suite; `npm run test:e2e:csp` runs the CSP suite after a build.

## Open questions

> [!question] DESIGN.md, section "KPI reports", says the Reports image download is checked under the production CSP, "so a CSP that blocks the `data:` image fails the build". The CI workflow runs `npm run test:e2e` only, and the CSP suite is not in any workflow at the pinned sha. Which is intended: the CSP suite in CI, or the statement corrected?

> [!question] The axe spec's comment says "Chromium only", and the WebKit project runs it (Edge case 3). The spec's comment at line 13 also says the only entry in `KNOWN` is a design trade-off, but the list is empty (`const KNOWN: string[] = []`). Which statements are intended?
