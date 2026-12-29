---
title: Frontend architecture
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - frontend/src/main.tsx
  - frontend/src/App.tsx
  - frontend/src/router.tsx
  - frontend/src/components/theme/RootShell.tsx
  - frontend/index.html
  - frontend/public/**
  - frontend/vite.config.ts
  - frontend/devProxy.ts
  - frontend/headMarkers.ts
  - frontend/package.json
  - frontend/eslint.config.js
  - frontend/components.json
  - frontend/tsconfig.json
  - frontend/tsconfig.app.json
  - frontend/tsconfig.node.json
  - frontend/src/index-html.test.ts
  - frontend/src/lint-bans.test.ts
  - frontend/src/dev-proxy.test.ts
  - frontend/src/test/setup.ts
  - backend/internal/ui/**
  - backend/internal/server/spa.go
  - backend/internal/server/rootmux.go
  - backend/internal/server/handler_site_icon.go
  - backend/Dockerfile
design_sections: []
migrations: []
openapi_tags: []
aliases: [frontend bootstrap, SPA]
---
# Frontend architecture

The frontend is a React single-page application. It is built with Vite, embedded in the Go binary, and served from the same port as the API. This note covers how the page starts, how the build works, how the built files reach the browser, which files the server will never serve, and which tools the code uses. The other frontend notes cover one part each: [[routing-and-guards]], [[api-client-and-data]], [[state-stores]], [[theme-and-no-flash]], [[markdown-pipeline]], [[settings-shell-and-drafts]], [[ui-components]], [[small-screens]] and [[accessibility]].

**Spec:** `DESIGN.md` has no section on the frontend build or the bootstrap. Two of its sections describe what the server does to the page: "Icon and home screen (#708)" (the shell rendered per request, the dotfile refusal) and "No flash of the wrong theme" (the theme script). Both are cited below. This note maps the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the entry files, the root providers, the build and dev server, the embed in the Go binary, the Go handler that serves the embedded files (the app shell, the theme script, the refused paths), the static files under `frontend/public/`, and the stack.
Out: the router and its guards ([[routing-and-guards]]); the API client ([[api-client-and-data]]); the stores ([[state-stores]]); the icon and manifest the server renders into the shell ([[branding-and-site-icon]]); the security headers ([[headers-and-csp]]); the Go package `ui` ([[pkg-ui]]); the per-folder code map ([[fe-pages]], [[fe-components]], [[fe-lib]], [[fe-store]], [[fe-api]], [[fe-pages-admin]]); the tests and their commands ([[frontend-unit-tests]], [[end-to-end-and-csp-tests]]). The copy-recipient screens (copies, the opt-out link page) are described in [[copy-recipients]] and [[api-client-and-data]]; they add no bootstrap, build or embed rule.

See also [[admin-hubs]] for the admin hub links and tab bar.

## Concepts

- **SPA**: one HTML page (`index.html`) that loads one module script; every other address is a route the script draws. See [[glossary]].
- **Head region**: the lines between `<!-- ghd:head -->` and `<!-- /ghd:head -->` in `index.html`. The server replaces them on every request with the instance's icon and name (see rule 9).
- **Theme-init script**: `frontend/public/theme-init.js`, a classic script that sets the theme before first paint (see [[theme-and-no-flash]]).
- **Restricted file**: a file the web server never serves, by name or by extension (see rule 26).

The folders of `frontend/` and where each is described:

| Path | Holds | Described in |
|---|---|---|
| `src/main.tsx`, `src/App.tsx`, `src/router.tsx` | entry, root providers, route table | this note, [[routing-and-guards]] |
| `src/pages`, `src/pages/admin` | one file per page, with its unit tests beside it | [[fe-pages]], [[fe-pages-admin]] |
| `src/components` | shared components; `components/ui` holds the base ones (button, card, input, label, select, spinner, textarea, badge, confirm dialog) | [[fe-components]], [[ui-components]] |
| `src/lib`, `src/hooks` | pure rules, helpers and hooks | [[fe-lib]] |
| `src/store` | Zustand stores | [[fe-store]], [[state-stores]] |
| `src/api` | axios client and one module per area | [[fe-api]], [[api-client-and-data]] |
| `src/styles`, `src/index.css`, `src/assets` | CSS (Tailwind entry, colour tokens, Markdown styles) and image assets | [[theme-and-no-flash]], [[markdown-pipeline]] |
| `src/test` | the unit-test setup file and shared fixtures | [[frontend-unit-tests]] |
| `public` | files copied untouched into the build | rule 24 |
| `e2e`, `e2e-csp`, `scripts` | Playwright specs, the CSP specs, the static server and screenshot scripts | [[end-to-end-and-csp-tests]] |

## Data

Not applicable: the frontend holds no database tables. It reads and writes through the REST API (see [[api-client-and-data]]) and keeps a small amount of browser state (see [[state-stores]]).

## Rules

1. `index.html` loads `/theme-init.js` as a classic script (no `type="module"`, no `async`, no `defer`), so it blocks rendering, and the module script `/src/main.tsx` comes after it. (spec: DESIGN.md, section "No flash of the wrong theme") (test: frontend/e2e/theme.spec.ts#"no flash of the wrong theme")
2. The entry point, `frontend/src/main.tsx`, imports `./index.css`, then renders the root component `App` into the element with id `root`, inside React `StrictMode`. (src: frontend/src/App.tsx#App)
3. `App` creates one TanStack `QueryClient` for the whole page with two defaults: `retry: 1` and `staleTime: 30_000` (30 seconds). Individual queries override both (see [[api-client-and-data]]). (src: frontend/src/App.tsx#queryClient)
4. `App` wraps its children in the `QueryClientProvider` and mounts three things inside it, in this order: `ThemeController` (theme wiring: the account's theme, another tab's `storage` event, the operating system's colour-scheme query), the `RouterProvider` for the router, and one `ReauthDialog` for the whole page. The API client opens the re-authentication dialog from anywhere, so it is mounted once here. (src: frontend/src/App.tsx#App) (src: frontend/src/components/theme/ThemeController.tsx#ThemeController)
5. The router is one exported object, created in `router.tsx` from one root route whose component is `RootShell`; its one other option is `defaultErrorComponent: RouteError` (see [[routing-and-guards]], rule 3). `RootShell` draws the matched page and, on the public paths (the 11 pages with no sidebar: `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/connect`, `/mfa-cleanup`, and `/g` with anything under `/g/`; a trailing slash is ignored), the appearance switch in the top right corner. (src: frontend/src/router.tsx#router) (src: frontend/src/components/theme/RootShell.tsx#RootShell) (src: frontend/src/lib/publicPaths.ts#isPublicPath) (test: frontend/src/components/theme/RootShell.test.tsx#"uses the root shell") (test: frontend/src/components/theme/RootShell.test.tsx#"lists the pages that have no sidebar") The pages under `pages/admin/`, the reports page and the after-upgrade wizard are loaded on demand with `lazyRouteComponent`, so their code is not in what every visitor downloads; every other page is in the first download. If such a file is gone after an upgrade, the page is reloaded once. (src: frontend/src/router.tsx#router)
6. The production build runs `tsc -b` (type check) and then `vite build`. `tsc -b` follows the references in `frontend/tsconfig.json`, which has no files of its own: `tsconfig.app.json` covers `src`, and `tsconfig.node.json` covers `vite.config.ts`, `playwright.config.ts` and `e2e/**/*.ts`. Both are `noEmit`, strict, and refuse unused locals and parameters. (src: frontend/package.json:8)
7. The Vite plugin `ghd-head-markers` (build only, run after the other HTML transforms) runs on the built `index.html` and fails the build with `index.html: <problem>` when `headMarkersProblem` finds one: the opening marker is not present exactly once, the closing marker is not present exactly once, the markers are out of order, or the region between them holds anything other than `<title>` and `<link>` tags whose `rel` values are all `icon`, `shortcut` or `apple-touch-icon`. The check on the marker count comes before the check on the content. (src: frontend/vite.config.ts#ghdHeadMarkers) (src: frontend/headMarkers.ts#headMarkersProblem) (test: frontend/src/index-html.test.ts#"reports a marker problem before a content problem")
8. The check on the source page is the same function as the build check, run by the frontend test suite. The Go side checks the built page again: `TestBuiltIndexHasMarkers` reads the embedded `index.html`, checks one marker pair in order, and checks the region with its own helper, which accepts only a `<link>` whose first `rel` value is `icon` (the TypeScript check also accepts `shortcut` and `apple-touch-icon`). (test: frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order") (test: backend/internal/server/spa_shell_test.go#TestBuiltIndexHasMarkers) (test: backend/internal/server/spa_shell_region_test.go#TestHeadRegionProblems)
9. The Go server replaces everything between the two markers on each request with a block it builds from the instance's icon and name: the icon links (or the built-in `/favicon.svg` link when no icon is stored), the manifest link, the `theme-color` meta (only when an icon is stored), the home screen title and the `<title>`, each value HTML-escaped. The markers are cut out of the file and the block, which begins and ends with the markers, takes their place. Anything inside the markers in the source is only what the Vite dev server shows. (src: backend/internal/server/spa.go#SPAHandler.serveShell) (src: backend/internal/server/handler_site_icon.go#shellHeadBlock) (spec: DESIGN.md, section "Icon and home screen (#708)") (test: backend/internal/server/spa_shell_test.go#TestShell_WhichResponsesAreRendered)
10. Building the block never fails the page. `Server.ShellHead` gives the reads behind it 750 milliseconds between them (`shellHeadTimeout`); on a read error or a timeout it logs a warning and uses the built-in name and icon for whatever could not be read. A setting that is merely unset is not a fault and is not logged. (src: backend/internal/server/handler_site_icon.go#Server.ShellHead) (src: backend/internal/server/handler_site_icon.go#shellHeadTimeout) (test: backend/internal/server/spa_shell_limits_test.go#TestShell_ReadsThatNeverReturnAreCutOff) (test: backend/internal/server/spa_shell_limits_test.go#TestShell_NameReadFailureIsLogged) (test: backend/internal/server/spa_shell_test.go#TestShell_StoreErrorFallsBackToTheDefaultBlock)
11. The dev server (`npm run dev`, Vite) forwards `/api`, `/mcp`, `/oauth` and `/.well-known` to `http://localhost:8080`. The proxy entries are built by `devProxy`. Each forwarded request that carries an `Origin` header gets that header rewritten to the target's origin (scheme, host and port, without the target's path), so the server's origin check accepts sign-in from the dev page, which the comment in `devProxy.ts` places on `:5173`. (src: frontend/devProxy.ts#devProxy) (test: frontend/src/dev-proxy.test.ts#"rewrites the Origin a browser sent to the target origin") (test: frontend/src/dev-proxy.test.ts#"uses the origin of the target, not its path")
12. A request with no `Origin` header keeps none through the dev proxy. (test: frontend/src/dev-proxy.test.ts#"does not invent an Origin where the request had none")
13. The Docker build compiles the frontend in its own Node stage (`node:24-alpine`, pinned to the builder's platform; `npm ci --prefer-offline`, then `npm run build`), then copies the output into the Go module at `internal/ui/dist` before the Go build. (src: backend/Dockerfile:44) (src: backend/Dockerfile:48) (src: backend/Dockerfile:51) (src: backend/Dockerfile:69)
14. The Go binary embeds that `dist` directory (`//go:embed dist`) and serves it as the sub-filesystem `dist`; `ui.FS` panics if the sub-filesystem cannot be made. `main` passes `ui.FS()`, `Server.ShellHead` and the configured base URL to `NewSPAHandler`, and `NewRootMux` mounts the handler at `/`. (src: backend/internal/ui/ui.go#FS) (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/cmd/server/main.go#run)
15. The repository commits a placeholder `backend/internal/ui/dist/index.html`, so a fresh checkout compiles and tests without the frontend being built. Its comment says that without a file there `go build ./...` and `go test ./...` fail with `pattern dist: no matching files found`, that the Docker build copies `frontend/dist` over the folder and CI restores it from the frontend job's artifact, and that `.gitignore` ignores everything in the folder except this file. The placeholder has no markers, so the server serves it unchanged (edge case 3). (src: backend/internal/ui/ui.go#FS) (test: backend/internal/server/spa_shell_test.go#TestBuiltIndexHasMarkers)
16. The SPA handler serves an existing file as it is. Any other path gets `index.html`, so client-side routes work on a reload, except a dotfile, a dot directory or a restricted file, which gets `404` first, whether or not the file exists. A response from the fallback is the rendered shell (rule 9) when the page has its markers. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/spa.go#restrictedRequest) (spec: DESIGN.md, section "Icon and home screen (#708)") (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_ServesOrdinaryPaths)
17. The SPA handler never serves paths that begin `/api/`, `/mcp/`, `/oauth/` or `/.well-known/`. It answers them `404`, and this check comes first, before the restricted-path check. In the running process `NewRootMux` registers `/mcp`, `/mcp/`, `/api/`, `/health`, `/.well-known/` and `/oauth/` ahead of the SPA, which gets every other path; the handler's own check also refuses the four prefixes when it is called directly, as the tests do. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/rootmux.go#NewRootMux) (test: backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths) (test: backend/internal/server/spa_shell_test.go#TestShell_WhichResponsesAreRendered)
18. `/theme-init.js` is served from the build with an ETag, `Cache-Control: no-cache` and `Content-Type: text/javascript; charset=utf-8`. The ETag is the hex of the first eight bytes of the SHA-256 of the file, in quotes, so a revalidation is `304` and a changed script is a new tag. A build without the file answers `404`, never `index.html`, because a page of HTML would be run as a script. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/spa.go#themeInitPath) (spec: DESIGN.md, section "No flash of the wrong theme") (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ThemeInitRevalidates) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_MissingThemeInitIsNotFound)
19. Every response from the handler carries the security headers: `NewSPAHandler` wraps itself in `securityHeaders` because the handler is mounted on the bare mux, outside the chain that sets them for `/api/`. This includes the shell, the files, the `404` for a refused path and the `/theme-init.js` answer. (src: backend/internal/server/spa.go#NewSPAHandler) (test: backend/internal/server/security_headers_everywhere_test.go#TestSPAHandler_CarriesTheSecurityHeaders) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit)
20. The lint configuration (`frontend/eslint.config.js`) bans `dangerouslySetInnerHTML` (as a JSX attribute, an object key plain, quoted or computed, or any string or template literal that contains `dangerously`, in any case), `allowDangerousHtml` (as an object key or a JSX attribute), `rehype-raw` and `hast-util-raw` (as an import, a dynamic `import()`, a `require` call or a re-export), `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write` and `document.writeln`. The property bans (`innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `document.writeln`) are off for `**/*.test.{ts,tsx}` and `e2e/**/*.ts`, because `no-restricted-properties` is set to `off` there; the syntax and import bans still apply to them (the test is titled "test files may read innerHTML (a test inspecting the DOM), but not the other bans" and lints a `.test.tsx` file). Ticket text reaches the page only as React elements (see [[markdown-pipeline]]). (test: frontend/src/lint-bans.test.ts#"test files may read innerHTML") (test: frontend/src/lint-bans.test.ts#"ordinary JSX and ordinary properties are not flagged")
21. The lint ban is pinned by one probe per way round it: 17 probes (five spellings of `dangerouslySetInnerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, six ways of importing or re-exporting `rehype-raw` and `hast-util-raw`, and two spellings of `allowDangerousHtml`), each linted as source and each required to produce at least one message from a `restricted-*` rule. (test: frontend/src/lint-bans.test.ts#"%s is refused")
22. The stack is React 19, Vite 8, TypeScript 5.9, Tailwind 4 (through `@tailwindcss/vite`), TanStack Router and Query, Zustand 5, axios, Radix UI Dialog, Milkdown, Vitest 5, jsdom 30, Testing Library, axe-core and Playwright with `@axe-core/playwright`. The versions are ranges (`^` or `~`) in `frontend/package.json`, except the Markdown packages, Milkdown, `highlight.js`, `lowlight`, `@types/hast` and `@types/mdast`, which are exact pins. The file declares 32 runtime and 24 development dependencies. (src: frontend/package.json:29) (src: frontend/package.json:59) (src: frontend/package.json:77) (src: frontend/package.json:79)
23. The unit tests run in a jsdom document (`environment: 'jsdom'`), find files by `src/**/*.test.ts` and `src/**/*.test.tsx`, restore mocks after each test, time out after 15 seconds, and load `frontend/src/test/setup.ts` before each test file. The setup file unmounts each test's DOM (`afterEach(cleanup)`), sets the Testing Library async timeout to 5 seconds (the test timeout must stay above it), and installs a `matchMedia` that never matches when jsdom has none. (test: frontend/src/api/client.test.ts#"runs in a DOM environment")
24. Static files in `frontend/public/` are copied by Vite untouched: `theme-init.js`, `favicon.svg`, `icons.svg` and `robots.txt` (`User-agent: *`, `Disallow: /`). `theme-init.js` is kept dependency-free and under 30 lines. Nothing under `frontend/`, `backend/` or the other repository folders refers to `icons.svg` or `robots.txt` by name. (test: frontend/src/lib/theme-init.test.ts#"needs no imports and stays small")
25. The theme-init script tag stands after the two theme metas (`color-scheme` and `theme-color`) and before the module script. The script looks those metas up when it runs, and a classic script runs where the parser meets it; the comment above the tag in `index.html` says it must stay there. (spec: DESIGN.md, section "No flash of the wrong theme")

> [!question] No test pins this.

26. A file is restricted when its last path element, in lower case, is one of 8 names (`id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`, `dockerfile`, `.htpasswd`, `compose.yml`, `compose.yaml`), has one of 15 extensions (`.env`, `.pem`, `.key`, `.crt`, `.p12`, `.pfx`, `.sql`, `.db`, `.sqlite`, `.sqlite3`, `.bak`, `.log`, `.map`, `.zip`, `.gz`), or starts `docker-compose` and ends `.yml` or `.yaml`. The handler also refuses a path with any element that starts with `.` (so `..`, `/.env`, `/a/.git/config` and, after the server decodes the path, `/%2e%2eenv`). `RestrictedFile` itself looks only at the last element; its callers check the dot elements. (src: backend/internal/ui/restricted.go#RestrictedFile) (src: backend/internal/ui/restricted.go#restrictedExts) (src: backend/internal/ui/restricted.go#restrictedNames) (src: backend/internal/server/spa.go#restrictedRequest) (test: backend/internal/ui/restricted_test.go#TestBadEmbedPathCatchesRestrictedNames) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths)
27. The embedded build itself must hold no such file. `TestEmbeddedFilesAreServable` walks the embedded `dist` and fails on any path with an element that starts with `.` or `_`, or that `RestrictedFile` refuses (a source map included). The server's own refusal covers dot elements and `RestrictedFile` only; the underscore rule is the test's. With the committed placeholder the test passes, so it checks a real build only where CI has restored one. (test: backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable) (test: backend/internal/ui/restricted_test.go#TestBadPathsFindsEachBadName)
28. CI builds the frontend once (the `frontend-build` job: `npm ci`, then `npm run build`, which includes the type check) and uploads `frontend/dist` as the artifact `frontend-dist`; the `backend`, `server` and `coverage` jobs download it into `backend/internal/ui/dist` before they compile. A separate job lints, runs the unit tests and runs the Playwright suite against its own production build. (src: .github/workflows/ci.yml:105) (src: .github/workflows/ci.yml:150) (src: .github/workflows/ci.yml:80)

## Edge cases

1. A build whose `index.html` has two head markers fails. (test: frontend/src/index-html.test.ts#"a repeated opening marker")
2. A script or stylesheet inside the head markers fails the check, because the server would drop it. (test: frontend/src/index-html.test.ts#"a script") (test: frontend/src/index-html.test.ts#"a stylesheet link")
3. An `index.html` without exactly one pair of markers, in order, is served unchanged, with no icon or name rewritten; so is every page when the handler has no head function. (src: backend/internal/server/spa.go#splitShell) (test: backend/internal/server/spa_shell_test.go#TestShell_WithoutMarkersIsServedUnchanged)
4. With no `index.html` at all, a client-side route answers `404`. (test: backend/internal/server/spa_shell_test.go#TestShell_WithoutMarkersIsServedUnchanged)
5. A refused path answers `404` and never the shell, even when the file does not exist (the fixture has no `SECRETS.PEM`; it holds `secrets.pem`), and the body never carries the file's content. (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths)
6. A request for `/theme-init.js` that holds the current ETag in `If-None-Match` gets `304` and an empty body, still with `no-cache`; the same request after the script changed gets `200` and a new tag. (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ThemeInitRevalidates)
7. Files other than `/theme-init.js` keep the file server's headers: the handler sets no `Cache-Control` on them. (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_OtherFilesKeepTheirHeaders)
8. A `<link>` in the head region with `rel="shortcut icon"` or `rel="apple-touch-icon"` is accepted by the TypeScript check, and a `rel` that also names `stylesheet` is refused. (test: frontend/src/index-html.test.ts#"a shortcut icon") (test: frontend/src/index-html.test.ts#"an apple touch icon") (test: frontend/src/index-html.test.ts#"an icon link that is also a stylesheet")
9. A request for `/api` with no trailing slash is not refused by the handler: the prefix test needs the slash, so the path falls to the shell. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP)

> [!question] No test pins this.

10. `document.writeln` is banned by the lint configuration with the same message as `document.write`, but the probe list has no entry for it. (src: frontend/eslint.config.js#banDom)

> [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    B[Browser request] --> P{path starts /api/ /mcp/ /oauth/ /.well-known/ ?}
    P -->|yes| N1[404]
    P -->|no| R{dot element or restricted file?}
    R -->|yes| N2[404]
    R -->|no| T{path is /theme-init.js?}
    T -->|yes| TJ[file with ETag, no-cache, text/javascript; 404 if missing]
    T -->|no| X{index has markers and path is index.html or no such file?}
    X -->|yes| SH[rendered shell: head block from ShellHead, no-cache]
    X -->|no| E{file exists?}
    E -->|yes| F[file server]
    E -->|no| FB[index.html as it is, or 404 if absent]
    SH --> M[main.tsx: App]
    M --> RT[router]
```

Caption: how the SPA handler answers a request, in the order the code tests it. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP)

```mermaid
flowchart LR
    D[npm run build] --> T1[tsc -b]
    T1 --> V[vite build]
    V --> P[ghd-head-markers check]
    P -->|ok| OUT[frontend/dist]
    P -->|missing or wrong markers| FAIL[build fails]
    OUT --> C[Docker copies dist to internal/ui/dist]
    C --> G[go build embeds dist]
```

Caption: the frontend build and where its output goes. (src: frontend/vite.config.ts#ghdHeadMarkers) (src: backend/Dockerfile:69)

## Interfaces

### REST

Not applicable: the frontend calls the REST API described in [[api-client-and-data]]; it defines no endpoints. The Go server serves the built files and the shell (rules 9 to 19).

### MCP tools

Not applicable: the frontend has no MCP surface.

### UI

- `frontend/src/main.tsx` and `frontend/src/App.tsx`: the entry and the root providers.
- `frontend/index.html`: the shell page, with the head region and the theme-init script.
- `frontend/src/router.tsx`: the route table (see [[routing-and-guards]]).
- `frontend/src/components/theme/RootShell.tsx`: the root layout, with the appearance switch on pages that have no sidebar.

## Configuration

Settings keys: none. The frontend reads no `settings` value at build time.

npm scripts (`frontend/package.json`): `dev` (`vite`), `build` (`tsc -b && vite build`), `lint` (`eslint .`), `test` (`vitest run`), `test:watch` (`vitest`), `test:e2e` (`playwright test`), `preview` (`vite preview`) and `test:e2e:csp` (`npm run build && playwright test -c playwright.csp.config.ts`).

Build aliases (`frontend/vite.config.ts`, `frontend/tsconfig.app.json`): imports in the source use `@/`, which Vite maps to `frontend/src` (the `resolve.alias` entry `@`) and TypeScript maps through the `paths` entry `@/*`. The Vite test configuration also maps `@/lib/markdownBackend` to `frontend/src/lib/markdownBackend.inthread.ts`, so unit tests run the Markdown parser on the page (see [[markdown-pipeline]]). The `resolve.alias` entry for `decode-named-character-reference` points at the package's plain `index.js` build, not its `browser` build. The Markdown parser runs in a Web Worker, which has no `document`, and the browser build needs one to decode character references, so the worker would fail on load.

Dev pre-bundling: `optimizeDeps.include` in `vite.config.ts` names 30 modules (Milkdown, `lowlight`, 13 `highlight.js` languages, the `unified` chain and the JSX runtime). The comment above it says that left to discovery a cold dev server finds them only when the page first needs them, re-optimises, and reloads the page in the middle of a test.

TypeScript (`tsconfig.app.json`): target ES2023, `jsx: react-jsx`, bundler module resolution, `verbatimModuleSyntax`, `erasableSyntaxOnly`, `strict`, no unused locals or parameters, no fallthrough. `tsconfig.node.json` carries the same strictness for the Node-side files. `e2e-csp/`, `scripts/` and `playwright.csp.config.ts` are in neither `include`, so `tsc -b` does not check them.

Lint (`frontend/eslint.config.js`): for `**/*.{ts,tsx}`, the ESLint recommended set, the typescript-eslint recommended set, the React hooks recommended flat set and the React refresh Vite set, plus the bans in rule 20; the folders `dist` and `dist-e2e-*` are ignored.

CSS: `frontend/src/index.css` begins `@import "tailwindcss"` and `@import "./styles/markdown.css"`, and declares the `dark` variant as `&:where(.dark, .dark *)`, so `dark:` follows the class on `<html>` that `theme-init.js` and the application set (see [[theme-and-no-flash]]). `frontend/components.json` is the shadcn component generator's configuration (style `default`, `rsc` false, base colour `neutral`, CSS variables on, aliases `@/components`, `@/components/ui`, `@/lib`, `@/lib/utils` and `@/hooks`); the build does not read it.

Environment variables: none read by the frontend code. The Dockerfile's frontend stage uses the `node:24-alpine` image (see rule 13). The dev proxy target `http://localhost:8080` is written into `vite.config.ts`, not read from the environment. See [[env-vars]]. The Playwright configuration reads `PW_PORT`, `PW_DEV` and `PW_REUSE`; see [[end-to-end-and-csp-tests]].

## Events and audit

Not applicable: the frontend raises no server events and writes no audit entries. The server audits the changes the page sends.

## Security notes

- The shell is served with a Content-Security-Policy that allows scripts from the same origin only (`script-src 'self'`). The theme script is a file for this reason; the code comment on it says so. (src: backend/internal/server/spa.go#themeInitPath) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit)
- Ticket text is shown through React elements only; the lint ban in rule 20 is the first guard. See [[markdown-pipeline]] and [[headers-and-csp]].
- The API paths are never answered by the SPA handler (rule 17), so a fallback to `index.html` cannot hide an API route.
- The server never serves a dotfile, a dot directory or a restricted file, so a stray `.env`, key, dump or source map in the embedded folder is not readable over HTTP, and the shipped build is tested for holding none (rules 26 and 27).
- Attachments are download-only; the rules for them are in [[adr-0004-attachments-download-only]].

## Tests that pin it

- `frontend/src/index-html.test.ts#"holds the icon link and the title between them, and the rest of the head outside"`: the source page keeps the icon link and title between the markers and the charset and viewport outside.
- `frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order"`: the source page carries exactly one pair of markers in order.
- `frontend/src/lint-bans.test.ts#"%s is refused"`: each banned way of writing raw HTML is refused by lint (one case per probe).
- `frontend/src/dev-proxy.test.ts#"rewrites the Origin a browser sent to the target origin"`: the dev proxy rewrites `Origin`.
- `frontend/e2e/theme.spec.ts#"a stored dark: <html> is dark by DOMContentLoaded, before the application runs"`: the theme script is requested before the bundle.
- `backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ThemeInitRevalidates`: the script's ETag gives a `304` and a new script gives a new tag.
- `backend/internal/server/spa_shell_test.go#TestBuiltIndexHasMarkers`: the built copy of `index.html` has the markers and nothing else in the region; it skips on the placeholder.
- `backend/internal/server/spa_shell_test.go#TestShell_WhichResponsesAreRendered`: the root, `/index.html` and every unknown path get the rendered shell with `no-cache` and the security headers; a file is the file; `/api/` and `/mcp/` are `404`.
- `backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths`: eleven refused paths (dotfiles, traversal, percent-encoded dots, restricted extensions, a source map) answer `404` with no content and the security headers.
- `backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable`: the embedded build holds no refused file.

At this commit there are 352 unit test files under `frontend/src`, 31 Playwright specs under `frontend/e2e` and 4 under `frontend/e2e-csp` (counted by listing the files). The commands and what each suite covers are in [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]]; the copy-recipient components (`CCChips`, `CopiedOnCard`, `CanReplyBox`, `GuestTicketViewPage`) have unit tests beside them and `frontend/e2e/copy-recipients.spec.ts`, described in [[copy-recipients]].

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no endpoints; the calls are in [[api-client-and-data]].
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars are read by the frontend.
- [x] C5 Rules and edge cases numbered and cited above.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Entry, root and shell files named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none govern the build. ADR-0004 governs attachments (see [[adr-0004-attachments-download-only]]).
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: a rebuilder needs the Vite project, the `index.html` head region and markers, the `dist` embed, the Dockerfile stage, and the Go SPA handler (rules 1 to 28).

To rebuild: create a Vite React project with the dependencies in `frontend/package.json`; write `index.html` with the head markers and the theme-init script after the two metas; add the `ghd-head-markers` plugin; add the dev proxy; embed `dist` in a Go package with a committed placeholder; serve it with the SPA handler rules, the shell rendered from the head block, the dot and restricted refusals and the security headers. The proof is the lint, unit and build checks named in the tests above and the Go tests `TestSPAHandler_RefusesRestrictedPaths`, `TestEmbeddedFilesAreServable`, `TestShell_WhichResponsesAreRendered` and `TestSPAHandler_ThemeInitRevalidates`.

## Open questions

The dependency list declares eight runtime packages that no file under `frontend/src`, `frontend/e2e`, `frontend/e2e-csp`, `frontend/scripts` or the root configuration files imports: `@radix-ui/react-dropdown-menu`, `@radix-ui/react-label`, `@radix-ui/react-select`, `@radix-ui/react-separator`, `@radix-ui/react-slot`, `@radix-ui/react-toast`, `@radix-ui/react-tooltip` and `@tanstack/react-query-devtools` (`frontend/package.json`, lines 22 to 30). Only `@radix-ui/react-dialog` among the Radix packages is imported. A script found these by searching for the quoted package name; whether the eight are needed is an owner decision and the note records the fact only. See [[ui-components]].

No test serves the real built `index.html` through the SPA handler. The frontend test checks the source page, `TestBuiltIndexHasMarkers` reads the embedded copy, and the shell tests render a fixture page. The Playwright CSP suite uses a small Node server (`frontend/scripts/csp-server.mjs`), not the Go handler. The wiring across the two languages is therefore checked in two halves.

The comments in `frontend/src/lib/markdownAllowList.ts` and `frontend/src/components/TicketText.tsx` that name `lib/markdownPipeline` are recorded in [[markdown-pipeline]].
