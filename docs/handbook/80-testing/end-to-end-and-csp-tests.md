---
title: End-to-end and CSP browser tests
type: note
area: testing
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/playwright.config.ts
  - frontend/playwright.csp.config.ts
  - frontend/package.json
  - frontend/e2e/**
  - frontend/e2e-csp/**
  - frontend/scripts/csp-server.mjs
  - frontend/src/lib/ccLink.ts
  - frontend/src/lib/markdownBackend.ts
  - frontend/src/lib/markdownLimits.ts
  - backend/internal/server/security_headers.go
  - backend/internal/server/security_headers_worker_test.go
  - .github/workflows/ci.yml
design_sections:
  - "Docs, screenshots and tests"
  - "KPI reports"
  - "Passkeys (WebAuthn)"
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

**Spec:** `DESIGN.md`, section "Docs, screenshots and tests", the e2e text inside the Reports bullet of section "KPI reports", and section "Passkeys (WebAuthn)" for the click flow. This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the two Playwright configurations; the web server each one starts; the mock helpers in `frontend/e2e/mock.ts`; every spec file and what it covers, including the copy-recipients spec (the copy feature itself is in [[copy-recipients]]) and the passkey click spec; the CSP server; the skips and the projects; how CI runs the first suite.
Out: Vitest ([[frontend-unit-tests]]); the Content-Security-Policy itself ([[headers-and-csp]]); the CI job list ([[ci-pipelines]]); the passkey feature ([[passkeys]]); the phone-width rules the layout specs check ([[small-screens]]); the accessibility rules ([[accessibility]]).

See also [[admin-hubs]] for the admin hub links and tab bar.

## Concepts

- Production build served by `vite preview`: the bundle that ships, served on a port the test chooses. See Rule 4.
- Mock: a Playwright route handler that answers a `/api/v1/**` request from a table in the test. The helpers are in `frontend/e2e/mock.ts`. See Rules 11 to 16.
- Maintenance (#873): `e2e/maintenance.spec.ts` drives an open tab through a `503 maintenance` answer, the maintenance screen, the reload once `/health` says ok, and the sign-in after it. It installs Playwright's clock so the screen's 15-second check runs without a wait. The server's own page (`backend/internal/maintenance/maintenance.html`, served for any request while the secrets wait) has a test in the same file: a `/health` check that never answers is aborted after 5 seconds and the page polls again. Both tests are mocked like the rest; a run against a real `rotate-secrets` is a manual check.
- Project: a Playwright browser target. The default config has three: `chromium`, `markdown-dos` and `webkit`. The CSP config has one, `chromium`.
- Fixture users: `ME_STAFF`, `ME_REPORTER` and `ME_ADMIN` in `mock.ts` are the `GET /me` answers for a staff member (Sam Staff), a requester (Rita Reporter) and an administrator (Ada Admin). `mockApi` answers `ME_STAFF` unless the test passes `me`. (src: frontend/e2e/mock.ts#ME_STAFF) (src: frontend/e2e/mock.ts#ME_REPORTER) (src: frontend/e2e/mock.ts#ME_ADMIN)

## Data

Not applicable: the tests hold their own fixtures in `frontend/e2e/mock.ts` and in each spec. No database is used.

## Rules

### The default suite

1. The default suite runs the spec files in `frontend/e2e`. The config sets `retries: 0`, so a failing test fails the run. Its comment: "No retries, here or on CI. A retry turns a flaky test into a green run that nobody investigates; a test that fails once should fail the run. (CI used to retry once with no recorded reason.)" (src: frontend/playwright.config.ts#"testDir: './e2e'") (src: frontend/playwright.config.ts#"retries: 0")
2. The config sets `fullyParallel: true`, so tests in one file run in parallel. It sets `forbidOnly` to true when the `CI` environment variable is set, so a committed `test.only` fails a CI run. (src: frontend/playwright.config.ts#"fullyParallel: true") (src: frontend/playwright.config.ts#"forbidOnly: !!process.env.CI")
3. The reporter is `list`. A trace is kept for a failing test (`trace: 'retain-on-failure'`), because there is no retry to take one on. (src: frontend/playwright.config.ts#"reporter: 'list'") (src: frontend/playwright.config.ts#"trace: 'retain-on-failure'")
4. The web server is the production build. Without `PW_DEV=1`, the command is `npx vite build --outDir dist-e2e-<port> --emptyOutDir && npx vite preview --outDir dist-e2e-<port> --host 127.0.0.1 --port <port> --strictPort`. It skips `tsc -b` because the build job type-checks. The output directory is per port because `dist` belongs to the CSP project and to the backend embed, and two runs on different ports must not empty each other's files. `frontend/.gitignore` ignores `dist-e2e-*`. With `PW_DEV=1` the command is `npm run dev -- --host 127.0.0.1 --port <port> --strictPort` instead. The base URL of every test is `http://127.0.0.1:<port>`. (src: frontend/playwright.config.ts#"npx vite build --outDir ${outDir}") (src: frontend/playwright.config.ts#"process.env.PW_DEV === '1'")
5. The port is `PW_PORT`, default 5183. A value that is not an integer from 1 to 65535 stops the config with the error `PW_PORT must be a port number (1-65535), got "<value>"`. (src: frontend/playwright.config.ts#"PW_PORT must be a port number")
6. An existing server on the port is reused only when `PW_REUSE=1`. The config comment says why: a fixed port plus reuse "meant a run silently tested whatever other checkout already held it". Without reuse, Playwright starts its own server, and CONTRIBUTING.md says the run fails if something already holds the port. (src: frontend/playwright.config.ts#"process.env.PW_REUSE === '1'") (doc: CONTRIBUTING.md, section "Frontend tests")
7. The web server has a 180-second start timeout. The comment: "Covers the build when there is one (about a minute on a loaded runner)." The config pipes the server's stdout and stderr. (src: frontend/playwright.config.ts#"timeout: 180_000")
8. The `chromium` project uses the `Desktop Chrome` device and runs every spec except `markdown-dos.spec.ts`. (src: frontend/playwright.config.ts#"testIgnore: /markdown-dos")
9. The `markdown-dos` project uses `Desktop Chrome`, runs only `markdown-dos.spec.ts`, lists `dependencies: ['chromium']` and sets `fullyParallel: false`, so its tests in the file run one after another. (src: frontend/playwright.config.ts#"testMatch: /markdown-dos")
10. The `webkit` project uses the `Desktop Safari` device and runs every spec except `markdown-dos.spec.ts`. It lists no `dependencies`. (src: frontend/playwright.config.ts#"name: 'webkit'")
11. The `chromium` and `markdown-dos` projects launch the pinned browser at `/opt/pw-browsers/chromium-1194/chrome-linux/chrome` when that file exists, and Playwright's own browser otherwise. The `webkit` project sets no executable path. The comment says CI finds its own browser and this only fills in for a sandbox. (src: frontend/playwright.config.ts#"/opt/pw-browsers/chromium-1194/chrome-linux/chrome")
12. Three places skip a browser. `reports.spec.ts` skips the whole "Reports exports" group outside Chromium, with the reason "the downloads are checked in Chromium". `passkey-step-up.spec.ts` skips the whole file outside Chromium, with the reason "CDP virtual authenticator is Chromium-only". `theme.spec.ts` skips one test, after its arrow-key assertions and before its focus-visible assertions, in WebKit, with the reason "focus-visible heuristics differ in WebKit". No other spec file calls `test.skip`, `test.fixme` or `test.only`. (src: frontend/e2e/reports.spec.ts#"the downloads are checked in Chromium") (src: frontend/e2e/passkey-step-up.spec.ts#"CDP virtual authenticator is Chromium-only") (src: frontend/e2e/theme.spec.ts#"focus-visible heuristics differ in WebKit")

### The mocks

13. `mockApi` registers one route on `**/api/v1/**`. It answers every request, whatever its method, with status 200: the fixture for the request's path (the path, not the query string) when its table names the path, and an empty array `[]` for any other path. It never falls through to the network. It takes the options `me`, `ticket`, `replies`, `kpi`, `categories` and `warnings`. The comment says the table is "a table of path -> response, falling back to an empty array/object rather than a network error for anything not named". (src: frontend/e2e/mock.ts#mockApi)
14. The `mockApi` table answers these paths by default: `/api/v1/me` (the `me` option), `/api/v1/site` (`{ name: 'Go Help Desk', logo_url: '', version: '1.3.0' }`, with none of the copy or guest flags), `/api/v1/statuses`, `/api/v1/dashboard` (the requester board when the `me` role is `user`, the staff board otherwise), `/api/v1/tickets`, `/api/v1/categories`, `/api/v1/reports/kpi`, the mock ticket and its attachments, replies, history, links, tags, custom-fields and canned-responses, the linked ticket (`/api/v1/tickets/<LINKED_TICKET.id>`), `/api/v1/staff`, `/api/v1/groups`, `/api/v1/admin/users`, `/api/v1/admin/settings/policy`, `/api/v1/tickets/fields`, and `/api/v1/admin/settings`. The settings answer is `{ post_upgrade_130_seen: true }`, because without it an administrator who opens the dashboard is sent to `/after-upgrade`. `/api/v1/admin/security-warnings` is in the table only when the test passes `warnings`. (src: frontend/e2e/mock.ts#mockApi)
15. `mockAdminApi` first installs `mockApi` with `me: ME_ADMIN`, then registers a second route on `**/api/v1/**`. That route answers only GET requests that name a path in its own table, and calls `route.fallback()` for every other request. Its table holds long-data fixtures (300-character names, descriptions and URLs) for the admin pages: users, groups, categories with types and items, statuses, tags, canned responses, custom fields with assignments and usage, API keys, OAuth clients, webhooks (one `slack` hook with a custom message layout, so the layout editor of #697 is on screen, and the `/api/v1/admin/webhooks/message-fields` catalogue of fields and per-event defaults), SLA policies, scopes, the icon, settings, SAML, OIDC, audit, staff and groups. The `short` option swaps the long values for short ones. The `settings` option is merged over the settings answer, and `warnings` is passed to `mockApi`. The `GET /api/v1/admin/users` answer honours a `role` query parameter and sets `X-Total-Count` to the number of rows it returns. The mock's comment says it is "Registered after it, so these win (Playwright matches the most recent route first)". (src: frontend/e2e/mock.ts#mockAdminApi)
16. `mockCti` registers a route on `**/api/v1/categories**`. By the number of path parts it answers the category list (`/api/v1/categories`), the types of a category and the items of a type, and calls `route.fallback()` for any other shape. Its comment: "Registered after mockApi, whose catch-all would otherwise answer with an empty list (Playwright runs the most recently registered matching route first)." (src: frontend/e2e/mock.ts#mockCti)
17. `mockSiteIcon(page, { set })` keeps the site icon in a variable. It answers `**/api/v1/admin/settings/icon`: a POST stores an icon (the colour is read from the multipart `background` field), a PATCH changes the colour, a DELETE clears it and answers 204, and every other method answers the current status. It answers `**/api/v1/branding/icons/**` with a 1 by 1 transparent PNG. It returns the requests it saw. The comment says to call it after `mockAdminApi`. (src: frontend/e2e/mock.ts#mockSiteIcon)
18. `mockConnect` answers `**/api/v1/connect/*`: `/connect/request` with the pending-request details (or a given status and body), and the other two calls with `{ redirect_to: <callback>?code=abc&state=s&iss=... }`, or `error=access_denied` for `/connect/deny`. It answers the app's callback address with 204 so the page stays put. (src: frontend/e2e/mock.ts#mockConnect)
19. A spec that needs state or a status the helpers do not give registers its own `page.route` calls. 25 of the 33 default-suite spec files do (see Counts). `copy-recipients.spec.ts` and `after-upgrade.spec.ts` do: the first because a visitor has no session, so `GET /me` must not answer a user; the second because the settings answer must change as the wizard patches it. (src: frontend/e2e/copy-recipients.spec.ts#catchAll) (src: frontend/e2e/after-upgrade.spec.ts#mockUpgradedInstall)

### The accessibility and timing specs

20. The axe spec (`axe-theme.spec.ts`) has 18 page cases. It runs all 18 at a 1280 by 900 viewport in each of the `light` and `dark` themes, and only the `login` and `ticket list` cases at 375 by 800 in each theme. Every test sets `colorScheme: 'light'`, stores the theme in `localStorage` under `ghd.theme` before the page loads, for a signed-in case makes `GET /me` answer the theme under test, replaces the status colours with three that the spec's comment calls "AA on white", waits for `networkidle`, and asserts that `<html>` has the class `dark` exactly when the dark theme is under test. (src: frontend/e2e/axe-theme.spec.ts#"const CASES: Case[] = [") (src: frontend/e2e/axe-theme.spec.ts#"test.describe(`axe, ${theme} theme, 375px`") (src: frontend/e2e/axe-theme.spec.ts#violationsOn)
21. The 18 axe cases are: `login`, `signup`, `guest submit`, `dashboard`, `ticket list`, `ticket detail`, `new ticket`, `reports`, `mfa cleanup` (the restricted-session screen, with `mfa_cleanup_required: true`), `your account`, and the admin pages `admin: general settings`, `admin: branding`, `admin: authentication`, `admin: categories`, `admin: users`, `admin: statuses`, `admin: webhooks` and `admin: routing`. (src: frontend/e2e/axe-theme.spec.ts#CASES)
22. The axe rules are the 26 in `RULES`: `color-contrast`, `label`, `button-name`, `link-name`, `select-name`, and 21 rules whose names start `aria-`. A case fails when axe reports a violation on a rule in that list whose `<case name> <theme> <rule> <target>` string is not in `KNOWN`. `KNOWN` is the empty list. (src: frontend/e2e/axe-theme.spec.ts#RULES) (src: frontend/e2e/axe-theme.spec.ts#"const KNOWN: string[] = []")
23. Four spec files call axe: `axe-theme.spec.ts`, `connect.spec.ts`, `connected-apps.spec.ts` and `reauth-dialog.spec.ts`. `copy-recipients.spec.ts` runs no axe. (src: frontend/e2e/axe-theme.spec.ts#"import AxeBuilder from '@axe-core/playwright'")
24. `markdown-dos.spec.ts` has 20 hostile inputs, each run against a reply and against a ticket description (40 tests), plus four more tests: 44 tests in all. Each of the 40 sets a 30-second test timeout, samples six animation-frame round trips on the page while the text is formatted, and asserts that the slowest took less than 1500 ms. A body over 50,000 characters must show a "Show full text" button and a note containing "only part of the post". A shorter body must show a "Plain text" button within 8000 ms, and the button must toggle `aria-pressed`. (src: frontend/e2e/markdown-dos.spec.ts#responsive) (src: frontend/e2e/markdown-dos.spec.ts#inputs) (test: frontend/e2e/markdown-dos.spec.ts#"a normal post is still formatted, and soon")
25. The 50,000-character limit in that spec is `MAX_FORMATTED_CHARS`, and the 3-second budget its overrun test refers to is `BUDGET_MS`. The overrun test serves the worker script with an appended hook that spins forever on the text `OVERRUN-ME`, so it forces the budget instead of relying on a slow parse. (src: frontend/src/lib/markdownLimits.ts#MAX_FORMATTED_CHARS) (src: frontend/src/lib/markdownBackend.ts#BUDGET_MS) (test: frontend/e2e/markdown-dos.spec.ts#"a post that overruns the time budget is shown as written, its worker is terminated, and the next post formats")
26. The heap test builds 220 replies of 12,400 hard-break lines, waits for the first formatted post (15 s limit), then asserts fewer than 25 formatted posts and a heap under 500 MB after a 3-second wait. It then jumps through the page in 60 steps of 400 ms, returns to the top, and asserts no crash, fewer than 40 formatted posts, the note "Shown as plain text: this page already shows a lot of formatted text", and a heap under 900 MB. The heap is read after a forced garbage collection over the Chrome DevTools protocol. (test: frontend/e2e/markdown-dos.spec.ts#"220 hostile replies keep the heap bounded, on open and after jumping through them")

### The CSP suite

27. The CSP config serves `dist` through `scripts/csp-server.mjs` on port 5199 (`node scripts/csp-server.mjs dist 5199`), has the single `chromium` project (`Desktop Chrome`), sets `reuseExistingServer: false`, and sets no retries, no `forbidOnly` and no trace option. Its test directory is `./e2e-csp` and its base URL is `http://127.0.0.1:5199`. (src: frontend/playwright.csp.config.ts#"node scripts/csp-server.mjs dist 5199") (src: frontend/playwright.csp.config.ts#"reuseExistingServer: false")
28. The CSP server sets three headers on every response, before it reads the path: `Content-Security-Policy` (the policy below), `X-Content-Type-Options: nosniff` and `X-Frame-Options: DENY`. It does not set the backend's `Referrer-Policy` or `Strict-Transport-Security` or `Cache-Control: no-store` headers, and the backend's middleware leaves a policy that a handler set first (its code comment names the logo, attachment downloads and the site icons as handlers that set their own values). The suite therefore checks the default policy only. (src: frontend/scripts/csp-server.mjs#"Content-Security-Policy") (src: backend/internal/server/security_headers.go#securityHeaders)
29. The policy is: `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`. It is a copy of the backend's `defaultCSP`. A Go test reads the script and fails when the policy string is not a substring of it. (src: frontend/scripts/csp-server.mjs#"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline';") (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)
30. The server takes the path from `new URL(req.url, 'http://x').pathname`, percent-decodes it, and joins it to the resolved `dist` directory (the first argument, `dist` by default, resolved against the current directory of the process). A path that is not inside `dist`, does not exist, or is a directory is answered with `dist/index.html`, so an unknown path is the single-page app. The check is `startsWith(dist + path.sep)`, because the comment says `f.startsWith(dist)` "also accepts a sibling such as dist-private". Content types come from a table of `.js`, `.css`, `.html`, `.svg`, `.png`, `.ico` and `.woff2`; any other extension is `application/octet-stream`. (src: frontend/scripts/csp-server.mjs#"dist + path.sep") (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"does not reach a sibling of dist")
31. A malformed percent escape in the path is answered `400` with the body `bad request`, and the server keeps serving. (src: frontend/scripts/csp-server.mjs#"res.statusCode = 400") (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"a malformed percent escape is answered 400 and the server keeps serving")
32. The server binds `127.0.0.1` on the port given as its second argument (default 5199). (src: frontend/scripts/csp-server.mjs#"listen(port, '127.0.0.1'")
33. `npm run test:e2e:csp` runs `npm run build` (which is `tsc -b && vite build`), then `playwright test -c playwright.csp.config.ts`. `npm run test:e2e` runs `playwright test`. (src: frontend/package.json:14) (src: frontend/package.json:12)
34. The CI job `frontend-lint-test` runs `npm ci`, `npm run lint`, `npm test`, `npx playwright install --with-deps chromium webkit` and `npm run test:e2e`, in that order, on Node 24, and does not run `test:e2e:csp`. (src: .github/workflows/ci.yml:80)

## Edge cases

1. A CSP that blocks a `data:` image breaks the Reports image download. The CSP suite clicks the board's **Download image** and the Volume card's **Download Volume as an image** under the real policy, checks each download starts with the PNG signature, collects console messages matching `Content Security Policy` or `Refused to` and page errors, and expects none. CI does not run the CSP suite. (test: frontend/e2e-csp/reports-image-under-csp.spec.ts#"Download image works under the production CSP")
2. The sandboxed HTML preview of an email template is not blocked by the page's policy, and runs nothing. The test serves a hostile preview (a `<script>` and an `<img onerror>` that post a message to the parent) and asserts the frame has `sandbox=""`, the frame's `contentDocument` is `null`, the visible text renders, and no message arrives within 800 ms. The test's own comment says it does not prove the sandbox alone, because `script-src 'self'` would also stop an inline script; the sandbox alone is proven in `email-templates.spec.ts`. (test: frontend/e2e-csp/email-template-preview.spec.ts#"the sandboxed preview is not blocked by the page policy, and runs nothing") (test: frontend/e2e/email-templates.spec.ts#"the HTML preview sandbox alone keeps a script from running")
3. The Markdown worker loads under the policy: the worker's URL starts `http://127.0.0.1:5199/assets/`, a post is formatted, and nothing is reported as blocked. (test: frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post")
4. A hostile post is formatted in the worker under the policy, and the output degrades to plain text with the note "Shown as plain text: too long to format" or "Shown as plain text: too complex to format". (test: frontend/e2e-csp/worker-under-csp.spec.ts#"hostile input still degrades to plain text under the CSP")
5. A post that runs over its time budget is shown as written with a "too complex to format" note, its worker is terminated, and the next post formats in a new worker. (test: frontend/e2e/markdown-dos.spec.ts#"a post that overruns the time budget is shown as written, its worker is terminated, and the next post formats")
6. A post at the length limit on a slow machine is still formatted. The test adds a 1.2-second busy loop to the worker and asserts the post is formatted and no "too complex to format" note appears. (test: frontend/e2e/markdown-dos.spec.ts#"a post at the length limit on a slow machine is still formatted, not called too complex")
7. Adding a passkey after a step-up waits for a click. In `passkey-step-up.spec.ts` the page goes in by `localhost` and not `127.0.0.1`, because a WebAuthn relying-party id cannot be an IP address (the test's comment). The test attaches a Chromium virtual authenticator over the DevTools protocol and mocks `GET /me/passkeys`, `POST /auth/local/mfa/verify` (204), `POST /me/passkeys/register/start` and `register/finish`. `register/start` answers `403` with the code `mfa_required` until the verify call has happened, then answers registration options. The test asserts: no start call on page load; the click on **Add a passkey** makes the first start call (refused); after the code `123456` is verified there is a second start call, the button **Verified, add the passkey** is enabled and focused, and the authenticator holds no credential; the click on that button finishes with the name `Work laptop`, with the start-call count still 2 at the finish, and the authenticator then holds one credential. The test cannot show Safari's behaviour, and DESIGN.md says so. (test: frontend/e2e/passkey-step-up.spec.ts#"add a passkey after step-up: options fetched once after the proof, prompt only on the click") (spec: DESIGN.md, section "Passkeys (WebAuthn)") The feature is in [[passkeys]].
8. The after-upgrade wizard ends with a **Copy recipients** step. The first test walks an install with no guest setting through six steps; step 6, **Copy recipients**, has the box **Allow copy recipients on tickets** unticked, and the wizard sends exactly three patches: `{ update_check_enabled: true }`, `{ mcp_connections_enabled: true }` and `{ post_upgrade_130_seen: true }`, with none for the copy box. With `guest_submission_enabled` on, the page says "Step 1 of 7" and step 7 is **Guest file uploads**; with it off it says "Step 1 of 6", and the wizard says guest file uploads stay off. All three tests run at 320 by 640 and check that nothing is wider than the screen. (test: frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission on, the guest uploads step fits at 320px and saves") (test: frontend/e2e/after-upgrade.spec.ts#"with guest submission off there is no guest step, and the wizard says why")
9. The guest attach test (`guest-attach.spec.ts`) reads the uploaded file where the browser hands it over (it wraps `XMLHttpRequest.prototype.send`), because Linux WebKit gives an intercepted multipart request to the mock without the file's bytes. It asserts the bytes on the wire (`paper jam log`) only when the browser is not WebKit. Its mock also answers `GET /api/v1/guest/ccs` with `{ ccs: [], total: 0 }`, because the guest page reads the copy list. (test: frontend/e2e/guest-attach.spec.ts#"a guest attaches a small file at 320px")
10. On WebKit on macOS the admin navigation keyboard test (Tab reaches Admin, the three hub links, then System; #594) presses `Alt+Tab` and not `Tab`, because Safari's Tab skips buttons and links unless full keyboard access is on. Everywhere else it presses `Tab`. (test: frontend/e2e/admin-nav-sections.spec.ts#"Tab reaches Admin, then the three hub links, then System; Enter and Space toggle them")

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

```mermaid
sequenceDiagram
    participant P as Playwright runner
    participant C as csp-server.mjs
    participant S as e2e-csp spec
    participant B as browser
    P->>C: node scripts/csp-server.mjs dist 5199
    S->>B: page.route from e2e/mock.ts, console and pageerror listeners
    S->>B: goto the page on port 5199
    B->>C: GET the built app
    C-->>B: file from dist or index.html, with the policy headers
    B->>C: GET the worker under /assets/
    B->>B: API calls answered by the mock
    S-->>P: no message about Content Security Policy
```

Caption: one CSP test. The mocks are the same ones as in the default suite, imported from `e2e/mock.ts`, and the page is served by the CSP server and not by `vite preview`. (src: frontend/scripts/csp-server.mjs#"Content-Security-Policy") (src: frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post")

## Interfaces

### REST

Not applicable: the tests define no route. They answer calls to the routes listed in [[route-map]], from fixtures.

### MCP tools

Not applicable.

### UI

The default suite has 33 spec files. The call-site count after each name is the number of `test(` calls at the start of a line in that file (see Counts); loops make the number of tests that run larger.

| File | `test(` calls | What it checks |
|---|---|---|
| `admin-hubs.spec.ts` | 9 | The hub tab bar (#594): every hub page shows its tabs and every tab opens its page, a user's page is under People, no bar on Audit Log or a settings page, the keyboard (focus stays on the bar), the two deep links, and the phone layout at 320 px. |
| `admin-nav-sections.spec.ts` | 7 | The Admin item (#594: People, Tickets and Integrations are one link each, System is one section): the links and System fit with headroom, every admin page is reachable through its hub link and then its tab (or its System link), keyboard (Tab reaches Admin, the three hub links, then System), no Admin menu for staff and requesters, the phone drawer. |
| `after-upgrade.spec.ts` | 3 | The 1.3.0 wizard at 320 px (Edge case 8). |
| `axe-theme.spec.ts` | 2 | axe in both themes (Rules 20 to 22); 40 tests per browser. |
| `branding-icon.spec.ts` | 7 | System, Branding: the seven icon previews and the home-screen name, uploading, colour, removing, at phone width. |
| `categories-touch-targets.spec.ts` | 2 | #571: on a touch screen the expanded Categories panels show Remove group, Remove assignment and the drag handles at least 44 px square at 320, 375 and 390 px; on a mouse Remove assignment stays hidden until the row is hovered or focused. |
| `categories-archive.spec.ts` | 8 | Archive and restore buttons on the Categories tree: layout at phone widths and one round trip. |
| `connect.spec.ts` | 8 | The OAuth consent page at 320 px, plus axe in both themes. |
| `connected-apps.spec.ts` | 8 | Connected apps (Account, the authentication page, a user's page) at 320 px, plus axe. |
| `copy-recipients.spec.ts` | 7 | Copy recipients in the browser (below). |
| `cti-choice.spec.ts` | 6 | The Item selector for requesters, the Type and Item selectors on the guest form, and their two switches. |
| `cti-description.spec.ts` | 7 | The Category, Type or Item description under the chooser at 320 px. |
| `custom-fields.spec.ts` | 11 | The Custom Fields admin page: reorder by keyboard and pointer, creating a field, staying in step with the Categories page, phone layout. |
| `dashboard.spec.ts` | 3 | The dashboard for each role at 375 px and 1280 px; it does not scroll as a whole. |
| `email-templates.spec.ts` | 7 | The email template editor at 320 px in both engines, the live check, the HTML preview sandbox, 44 px targets. |
| `idempotency-key.spec.ts` | 2 | The page puts an `Idempotency-Key` header on a new ticket and on a reply: a first answer of `500 outcome_unknown` makes the page say it could not confirm the save and offer a retry, and the retry carries the same key as the first request, which matches `^[\x21-\x7E]{1,128}$`. |
| `guest-attach.spec.ts` | 1 | A guest attaches a file at 320 px (Edge case 9). |
| `lazy-layout.spec.ts` | 1 | Long plain posts in English and Chinese, in two engines, do not move the page under the reader. |
| `long-text.spec.ts` | 2 | A reply over 50,000 characters is collapsed and expands to exactly the stored text; the reply form refuses over 50,000 characters. |
| `markdown-dos.spec.ts` | 5 | Hostile Markdown, the time budget, the heap (Rules 24 to 26); 44 tests. |
| `markdown.spec.ts` | 10 | Markdown in a real browser: no sideways scroll, paste makes no request, the editor, the toolbar on a touch screen, the worker that cannot start. |
| `mobile-layout.spec.ts` | 44 | Phone layout: the shell and pages at 390 px, the drawer, bulk selection, tap targets, the ticket list toolbar, long URLs at 320, 375 and 414 px, truncated text with titles, admin pages, server warnings. The largest file. |
| `passkey-step-up.spec.ts` | 1 | The click flow of adding a passkey (Edge case 7). |
| `reauth-dialog.spec.ts` | 5 | The "Confirm it's you" dialog on a `403` with `reauth_required`, at 320 px, in both themes, with axe, over another dialog, and on cancel. |
| `reports.spec.ts` | 8 | The Reports page at 375 and 1280 px, the address (`range=7&priority=high`), the PNG and CSV downloads (Chromium only). |
| `saml-server-problem.spec.ts` | 5 | The server problems bar and health card when "Require SAML for staff and users" is on and SAML is not loaded. |
| `saml-settings.spec.ts` | 7 | The SAML and OIDC sections of the authentication page at phone width: the form and the identity provider's values, Save and the server's warning, the SAML MFA profile (#538) and the OIDC MFA profile, each chosen with the page Save beside the warning against a hard-coded claim, the generated certificate, Replace, Regenerate. |
| `select.spec.ts` | 2 | The compact native select: tall enough for its text, a focus ring outside its border. |
| `theme-pages.spec.ts` | 7 | The theme switch in the drawer and sidebar, a chosen status colour, Your account's save, every main page in dark. |
| `theme.spec.ts` | 12 | Dark mode: the switch, persistence, the class on `<html>` before first paint, storage events between tabs. |
| `ticket-filters.spec.ts` | 15 | The ticket list filters, sort and reply matches at 1440, 1280 and 390 px. |
| `ticket-followers.spec.ts` | 6 | The Followers panel. |
| `ticket-views.spec.ts` | 3 | The Tickets views in the drawer at 320 px, and the My Group's Tickets toolbar. |

The CSP suite has 4 spec files: `csp-server-traversal.spec.ts` (3 call sites), `email-template-preview.spec.ts` (1), `reports-image-under-csp.spec.ts` (1) and `worker-under-csp.spec.ts` (2). Their tests are in Rules 27 to 32 and Edge cases 1 to 4.

#### The copy-recipients spec

`copy-recipients.spec.ts` has one group, "copy recipients", of seven tests. It sets no viewport, so each project's device viewport applies, and it runs no axe. Its header says the rules (who may be copied, mail, budgets, the 404s) belong to the server and are tested against PostgreSQL in the Go suite; the browser tests check what the page does with each answer. The feature is described in [[copy-recipients]]. The helpers in the file:

- `catchAll` answers every `/api/v1/**` path with `[]` and `/api/v1/categories` with the category fixture, so a visitor has no session (`GET /me` is not answered with a user).
- `siteWith(page, cfg)` answers `/api/v1/site` with `{ name: 'Go Help Desk', logo_url: '', version: '1.3.0' }` plus `cfg`, which carries the flags `ticket_cc_enabled`, `guest_cc_enabled` and `guest_submission_enabled`.
- `mockStaffCopies` answers `/tickets/<id>/ccs`: a POST appends a row with `added_by: 'staff'` and `access` `'reply'` or `'read'` by the body's `can_reply`, and answers `201` with `{ ccs, total }`; a GET answers the same list. It keeps every POST body.
- `mockGuestLink(page, ccs, { ticketStatus })` answers the guest calls: `GET /guest/ticket` (a ticket, or an error body with the code `not_found` and the given status), `GET /guest/ccs` (`{ ccs, total }`), `POST /guest/replies` (`201`), and any DELETE (`204`). It records the writes.

The seven tests:

| Test | What it arranges | What it asserts |
|---|---|---|
| `staff copy someone: the Can reply box starts unticked, and the copy is listed` | Staff session, `ticket_cc_enabled` and `guest_cc_enabled` on, `mockStaffCopies`, the staff ticket page. | The **Can reply** checkbox starts unticked; **Add** sends `{ emails: ['pat@example.com'], can_reply: false }`; the row **Remove pat@example.com** appears; ticked, the next add sends `can_reply: true`. |
| `a copy's own link: the notice, a reply by the link, and Remove me asks first` | `/g#e2e-copy-token` with one copy row `self: true`, `access: 'reply'`. | The heading "You were copied on this ticket"; the **Add a reply** editor takes keystrokes and **Send reply** posts the body once; **Remove me** shows **Yes, remove me** and sends nothing yet; confirming sends a DELETE and shows a status "You have been removed". |
| `a read-only copy has no reply box and no Add files` | The same with `access: 'read'`. | **Remove me** is shown; no **Add a reply** box, no **Send reply**, no **Add files**; the text "You can read this ticket." |
| `a restricted session on /g: the copy link still opens, and the page stays on /g` | `GET /me` answers a requester with `mfa_cleanup_required: true`. | The copy notice and **Remove me** show and the path stays `/g`. |
| `an old copy link, once signed up, leads to the ticket, and Copied to me lists it` | A requester session; the guest copy list is empty (`mockGuestLink(page, [])`); `POST /me/cc-link` answers `{ ticket_id }`; the browser's `sessionStorage` is seeded with the key `ghd:cc-link` holding the old token. | The page posts `{ token: <old token> }` once and ends on `/tickets/<id>`; on `/tickets`, the **Copied to me** radio lists the copied ticket and not the ordinary one, and a list request carried `relation=cc`. |
| `copy recipients without the public form: the form is refused, and a copy link still works` | `guest_submission_enabled: false`, copy flags on; `POST /guest/tickets` answers `404` with the code `not_found`. | Submitting `/submit` makes one attempt and never shows "Ticket submitted"; then a copy link on `/g` opens. |
| `a staff member copied outside their scope sees the copy marker, and no staff controls` | Staff session; the site answers `ticket_cc_enabled` and `guest_cc_enabled` both on (the copy needs a guest position that is not Off to reach a ticket); the copy list holds the staff member's own address as `self: true`, `access: 'reply'`. | "You were copied on this ticket" shows; no **Ticket status** combobox; no "Add work log entry"; **Send reply** is visible. |

The key `ghd:cc-link` is `CC_LINK_KEY`. (src: frontend/src/lib/ccLink.ts#CC_LINK_KEY) (test: frontend/e2e/copy-recipients.spec.ts#"staff copy someone: the Can reply box starts unticked, and the copy is listed") (test: frontend/e2e/copy-recipients.spec.ts#"a read-only copy has no reply box and no Add files") (test: frontend/e2e/copy-recipients.spec.ts#"a restricted session on /g: the copy link still opens, and the page stays on /g") (test: frontend/e2e/copy-recipients.spec.ts#"an old copy link, once signed up, leads to the ticket, and Copied to me lists it") (test: frontend/e2e/copy-recipients.spec.ts#"copy recipients without the public form: the form is refused, and a copy link still works") (test: frontend/e2e/copy-recipients.spec.ts#"a staff member copied outside their scope sees the copy marker, and no staff controls")

## Configuration

These variables belong to the browser tooling. None is read by `backend/internal/config`, and none is in [[env-vars]]. `CI` is read by `forbidOnly` (Rule 2).

| Name | Read by | Default | Effect |
|---|---|---|---|
| `PW_PORT` | `playwright.config.ts`, `passkey-step-up.spec.ts` | 5183 | The port of the web server (Rule 5). The passkey spec builds its `localhost` address from it. (src: frontend/playwright.config.ts#"process.env.PW_PORT ?? 5183") |
| `PW_DEV` | `playwright.config.ts` | unset | `1` runs the Vite dev server instead of the production build. (src: frontend/playwright.config.ts#"process.env.PW_DEV === '1'") |
| `PW_REUSE` | `playwright.config.ts` | unset | `1` reuses a server already on `PW_PORT`. (src: frontend/playwright.config.ts#"process.env.PW_REUSE === '1'") |
| `CI` | `playwright.config.ts` | unset | Any non-empty value turns on `forbidOnly`. (src: frontend/playwright.config.ts#"forbidOnly: !!process.env.CI") |

The CSP server takes its directory and port as arguments, not variables (Rule 30).

## Events and audit

Not applicable.

## Security notes

- Of the suites in this note, the CSP suite is the one that loads the built page under the policy. It is not in CI. See Open questions.
- The CSP server answers a path outside `dist` with `index.html`, so a request cannot read a file next to the build. (src: frontend/scripts/csp-server.mjs#"dist + path.sep")
- The CSP server binds to `127.0.0.1`. (src: frontend/scripts/csp-server.mjs#"listen(port, '127.0.0.1'")
- The traversal test creates its sibling directory with `mkdtemp` under the parent of `dist`, named from the prefix `dist-private-`, writes a secret file into it, and removes it afterwards. It requests `/..%2f<sibling>/secret.txt` and `/%2e%2e%2f<sibling>/secret.txt` and asserts the response body does not contain the secret. It does not assert a status. (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"does not reach a sibling of dist")

## Tests that pin it

- `frontend/e2e-csp/csp-server-traversal.spec.ts#"a real file inside dist is still served"`: `/index.html` answers `200` with a `text/html` content type.
- `frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post"`: the same-origin worker loads under the policy.
- `frontend/e2e-csp/email-template-preview.spec.ts#"the sandboxed preview is not blocked by the page policy, and runs nothing"`: the sandboxed preview frame.
- `backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker`: `script-src` is exactly `'self'`; a `worker-src`, if present, contains `'self'`; a `child-src`, if present, contains `'self'`; the policy holds neither `blob:` nor `unsafe-eval`.
- `backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy`: the script contains the backend policy string.
- `frontend/e2e/markdown-dos.spec.ts#"220 hostile replies keep the heap bounded, on open and after jumping through them"`: the heap bound on hostile replies.
- `frontend/e2e/copy-recipients.spec.ts#"a staff member copied outside their scope sees the copy marker, and no staff controls"`: the copy marker for staff copied outside their scope.
- `frontend/e2e/passkey-step-up.spec.ts#"add a passkey after step-up: options fetched once after the proof, prompt only on the click"`: the click flow.
- `frontend/e2e/after-upgrade.spec.ts#"an upgraded install is walked through the wizard once, at 320px"`: the wizard's sixth step and the three patches.

Not pinned by any test: the Playwright configuration (the projects, the port rules, the timeout, the skips) and the steps of the frontend job in `ci.yml`.

> [!question] No test pins this.

## Counts

Counted at the verified commit by the commands shown, from `frontend`.

- Spec files in `frontend/e2e`: 33. In `frontend/e2e-csp`: 4 (`ls e2e/*.spec.ts | wc -l`, `ls e2e-csp/*.spec.ts | wc -l`).
- Call sites of `test(` across all 37 files: 238 at the start of a line (`cat e2e/*.spec.ts e2e-csp/*.spec.ts | grep -cE '^\s*test\('`), 243 anywhere on a line (`grep -cE '\btest\('`). `test.describe` call sites: 91. Skip calls: 3 (`grep -nE 'test\.(skip|fixme|only)'`), in `reports.spec.ts`, `theme.spec.ts` and `passkey-step-up.spec.ts`.
- `test(` call sites in the default suite: 231; in the CSP suite: 7.
- `test(` call sites per spec, largest first: `mobile-layout.spec.ts` 44, `ticket-filters.spec.ts` 15, `theme.spec.ts` 12, `custom-fields.spec.ts` 11, `markdown.spec.ts` 10. The per-file numbers are in the table under Interfaces.
- Axe cases: 18 (the entries of `CASES`). Axe tests in `axe-theme.spec.ts`: 40 (18 per theme at 1280 pixels, plus 2 per theme at 375 pixels), from the two `for` loops over `['light', 'dark']` and the `filter` on `login` and `ticket list`. Each of `chromium` and `webkit` runs them, so 80 across the two projects.
- `markdown-dos.spec.ts`: 20 inputs, run in two places, plus four tests: 44 tests (5 `test(` call sites).
- Files that call `page.route` or a mock helper: 33 of 33 in `frontend/e2e`. 25 call `page.route` directly; the other 8 (`admin-hubs`, `branding-icon`, `dashboard`, `lazy-layout`, `long-text`, `reports`, `select`, `ticket-views`) call `mockApi`, `mockCti`, `mockSiteIcon`, `mockAdminApi` or `mockConnect` from `e2e/mock.ts`, which call `page.route`.
- `test.use(` call sites in the default suite: 49.

The test counts do not include tests that a loop writes once and runs many times, other than the two loops given above. The list of spec files that CONTRIBUTING.md names is incomplete: it names 10 of the 33 files in `frontend/e2e`. (doc: CONTRIBUTING.md, section "Frontend tests")

## Rebuild checklist

- [ ] C1 Not applicable: no table.
- [ ] C2 Not applicable: the tests define no route.
- [ ] C3 Not applicable: no tool.
- [x] C4 Browser variables are listed in Configuration.
- [x] C5 Rules and edge cases are numbered and cited.
- [ ] C6 Not applicable: no event.
- [x] C7 Spec files are listed in the UI section, with the copy-recipients spec in full.
- [x] C8 Pinning tests are named above.
- [ ] C9 Related ADR: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated above.
- [x] `frontend/playwright.config.ts` with the three projects, the production-build web server on `PW_PORT`, `retries: 0` and `forbidOnly` on `CI` (Rules 1 to 11).
- [x] `frontend/e2e/mock.ts` with `mockApi`, `mockAdminApi`, `mockCti`, `mockSiteIcon`, `mockConnect` and the fixture users (Rules 13 to 18).
- [x] `frontend/playwright.csp.config.ts`, `frontend/scripts/csp-server.mjs` carrying the exact policy string of the backend, and the four `e2e-csp` specs (Rules 27 to 32).
- [x] The Go test `TestFrontendCSPServerCopiesTheRealPolicy`, which keeps the copy honest.
- [x] Proof: `cd frontend && npx playwright install chromium webkit && npm run test:e2e` runs the default suite and `npm run test:e2e:csp` runs the CSP suite after a build; the default suite is the only one CI runs.

## Open questions

> [!question] DESIGN.md, section "KPI reports", says in its e2e bullet: "Reports at 375 px and 1280 px for an administrator and a staff member, with a 120-character category name: no horizontal scroll, buttons at least 44 px on a touch profile; **Download image** for one card and for the board in Chromium yields a PNG (signature checked, and its width twice the card's or the board's on-screen width, so the image is the screen's layout) and **Download CSV** a file whose header row is as specified; the same image download under the production CSP (`e2e-csp`), so a CSP that blocks the `data:` image fails the build." The CI frontend job has one browser-test step, `npm run test:e2e`, and no workflow file in the repository mentions `test:e2e:csp` or `playwright.csp.config.ts`.

> [!question] The comment at the top of `axe-theme.spec.ts` reads in full: "#709: the token contrast test proves the palette; this proves the pages use it. A token on the wrong surface (text-fg-faint on bg-muted-strong), a light-only colour that slipped past the guard, an icon button with no name: axe sees what the page really paints. Every key page, in both themes, against the mocked API. Chromium only (axe results do not differ by engine). Rules: colour contrast, form labels, button names and every aria-* rule. A violation is fixed at the token or in the component, never silenced here; the only entry in KNOWN is a design trade-off that is reported instead." The spec has no browser check, and the `webkit` project in `playwright.config.ts` runs every spec except `markdown-dos.spec.ts`. The comment at the top of `connect.spec.ts` reads in full: "The consent page an app sends a person to. Everything the server says is mocked (the shapes of the /connect calls), so this is about the page: it fits a 320 px phone, the flow works end to end in the browser, and axe finds nothing in either theme. Chromium only for axe, as in axe-theme.spec.ts." That spec has no browser check either.

> [!question] The comment on the `markdown-dos` project in `playwright.config.ts` says: "The hostile-Markdown timing tests assert wall-clock bounds (the page keeps answering within 1.5 s; a post settles within 8 s). They run after every other test and one at a time, so another worker's CPU load cannot make them fail, and the bounds stay as tight as they are." The project lists `dependencies: ['chromium']`, and the `webkit` project lists no dependency.
