---
title: Frontend architecture
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/main.tsx
  - frontend/src/App.tsx
  - frontend/src/router.tsx
  - frontend/index.html
  - frontend/public/**
  - frontend/vite.config.ts
  - frontend/devProxy.ts
  - frontend/headMarkers.ts
  - frontend/package.json
  - frontend/eslint.config.js
  - frontend/components.json
  - frontend/src/index-html.test.ts
  - frontend/src/lint-bans.test.ts
  - backend/internal/ui/**
  - backend/internal/server/spa.go
  - backend/Dockerfile
design_sections: []
migrations: []
openapi_tags: []
aliases: [frontend bootstrap, SPA]
---
# Frontend architecture

The frontend is a React single-page application. It is built with Vite, embedded in the Go binary, and served from the same port as the API. This note covers how the page starts, how the build works, how the built files reach the browser, and which tools the code uses. The other frontend notes cover one part each: [[routing-and-guards]], [[api-client-and-data]], [[state-stores]], [[theme-and-no-flash]], [[markdown-pipeline]], [[settings-shell-and-drafts]], [[ui-components]], [[small-screens]] and [[accessibility]].

**Spec:** `DESIGN.md` has no section on the build or the bootstrap. The theme, markdown and settings sections are described in the notes listed above. This note maps the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the entry files, the root providers, the build and dev server, the embed in the Go binary, the static files under `frontend/public/`, and the stack.
Out: the router and its guards ([[routing-and-guards]]); the API client ([[api-client-and-data]]); the stores ([[state-stores]]); the per-folder code map ([[fe-pages]], [[fe-components]], [[fe-lib]], [[fe-store]], [[fe-api]], [[fe-pages-admin]]); the tests and their commands ([[frontend-unit-tests]], [[end-to-end-and-csp-tests]]).

## Concepts

- **SPA**: one HTML page (`index.html`) that loads one module script; every other address is a route the script draws. See [[glossary]].
- **Head region**: the lines between `<!-- ghd:head -->` and `<!-- /ghd:head -->` in `index.html`. The server replaces them on every request with the instance's icon and name (see rule 9).
- **Theme-init script**: `frontend/public/theme-init.js`, a classic script that sets the theme before first paint (see [[theme-and-no-flash]]).

## Data

Not applicable: the frontend holds no database tables. It reads and writes through the REST API (see [[api-client-and-data]]) and keeps a small amount of browser state (see [[state-stores]]).

## Rules

1. `index.html` loads `/theme-init.js` as a classic, render-blocking script before the module script `/src/main.tsx`. The script sits after the two theme metas and before the module. (spec: DESIGN.md, section "No flash of the wrong theme")

> [!question] No test pins this. The order of the theme-init script and the module script in `index.html` is checked by reading the file only.
2. The entry point, `frontend/src/main.tsx`, renders the root component `App` into the element with id `root`, inside React `StrictMode`. (src: frontend/src/App.tsx#App)
3. `App` creates one TanStack `QueryClient` for the whole page with two defaults: `retry: 1` and `staleTime: 30_000` (30 seconds). Individual queries override both (see [[api-client-and-data]]). (src: frontend/src/App.tsx#queryClient)
4. `App` mounts three things, in this order: `ThemeController` (theme wiring), the `RouterProvider` for the router, and one `ReauthDialog` for the whole page. The API client opens the re-authentication dialog from anywhere, so it is mounted once here. (src: frontend/src/App.tsx#App)
5. The router is one exported object, created in `router.tsx` from one root route whose component is `RootShell`. (src: frontend/src/router.tsx#router) (src: frontend/src/components/theme/RootShell.tsx#RootShell)
6. The production build runs `tsc -b` (type check) and then `vite build`. (src: frontend/package.json:8)
7. The Vite plugin `ghd-head-markers` runs on the built `index.html` and fails the build when the head markers are missing, duplicated, out of order, or enclose anything other than the icon link and the title. (src: frontend/vite.config.ts#ghdHeadMarkers) (src: frontend/headMarkers.ts#headMarkersProblem)
8. The check on the source page is the same function as the build check, run by the frontend test suite. (test: frontend/src/index-html.test.ts#"holds the icon link and the title between them, and the rest of the head outside")
9. The Go server replaces everything between the two markers on each request with a block it builds from the instance's icon and name. Anything inside the markers in the source is only what the Vite dev server shows. (src: backend/internal/server/spa.go#SPAHandler.serveShell) (src: backend/internal/server/handler_site_icon.go#Server.ShellHead)
10. The server answers the shell with `Cache-Control: no-cache`, because the icon can change at any time. (src: backend/internal/server/spa.go#SPAHandler.serveShell)
11. The dev server (`npm run dev`, Vite) forwards `/api`, `/mcp`, `/oauth` and `/.well-known` to `http://localhost:8080`. The proxy entries are built by `devProxy`. Each forwarded request that carries an `Origin` header gets that header rewritten to the target's origin, so the server's origin check accepts sign-in from the dev page. (src: frontend/devProxy.ts#devProxy) (test: frontend/src/dev-proxy.test.ts#"rewrites the Origin a browser sent to the target origin")
12. A request with no `Origin` header keeps none through the dev proxy. (test: frontend/src/dev-proxy.test.ts#"does not invent an Origin where the request had none")
13. The Docker build compiles the frontend in its own Node stage (`npm ci`, then `npm run build`), then copies the output into the Go module at `internal/ui/dist` before the Go build. (src: backend/Dockerfile:44) (src: backend/Dockerfile:69)
14. The Go binary embeds that `dist` directory and serves it as the sub-filesystem `dist`. (src: backend/internal/ui/ui.go#FS)
15. The repository commits a placeholder `backend/internal/ui/dist/index.html`, so a fresh checkout compiles and tests without the frontend being built. The placeholder's own comment says the embed directive fails without a file in that folder. (src: backend/internal/ui/ui.go#FS)
16. The SPA handler serves an existing file as it is. Any path with no file gets `index.html`, so client-side routes work on a reload, except a dotfile, a dot directory or a restricted file name, which gets `404`. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) The refusal is pinned by `TestSPAHandler_RefusesRestrictedPaths` in `backend/internal/server/spa_restricted_test.go`, which this branch adds.
17. The SPA handler never serves `/api/`, `/mcp/`, `/oauth/` or `/.well-known/` paths. It answers them `404`. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/oauth_server_test.go#TestSPA_RefusesOAuthPaths)
18. `/theme-init.js` is served from the build with a content ETag and `no-cache`. A build without the file answers `404`, never `index.html`. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_MissingThemeInitIsNotFound)
19. Every shell response carries the security headers from the same handler (`securityHeaders`). (test: backend/internal/server/security_headers_everywhere_test.go#TestSPAHandler_CarriesTheSecurityHeaders)
20. The lint configuration (`frontend/eslint.config.js`) bans `dangerouslySetInnerHTML`, `allowDangerousHtml`, `rehype-raw`, `hast-util-raw`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write` and `document.writeln`. The property bans (`innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `document.writeln`) are off for test files and `e2e/**/*.ts`, because `no-restricted-properties` is set to `off` there; the syntax and import bans still apply to them. Ticket text reaches the page only as React elements (see [[markdown-pipeline]]). (test: frontend/src/lint-bans.test.ts#"ordinary JSX and ordinary properties are not flagged")
21. The lint ban is pinned by one probe per way round it. Each probe must be refused by a `restricted-*` rule. (test: frontend/src/lint-bans.test.ts#"%s is refused")
22. The stack is React 19, Vite 8, TypeScript 5.9, Tailwind 4, TanStack Router and Query, Zustand, axios, Vitest 5 and Playwright. The versions are the ranges in `frontend/package.json`. (src: frontend/package.json:29) (src: frontend/package.json:78)
23. The unit tests run in a jsdom document, and the setup file `frontend/src/test/setup.ts` is loaded before each test file, as set in the `test` block of `frontend/vite.config.ts`. (test: frontend/src/api/client.test.ts#"runs in a DOM environment")
24. Static files in `frontend/public/` are copied by Vite untouched. `theme-init.js` is one of them and is kept dependency-free. (test: frontend/src/lib/theme-init.test.ts#"needs no imports and stays small")

## Edge cases

1. A build whose `index.html` has two head markers fails. (test: frontend/src/index-html.test.ts#"a repeated opening marker")
2. A script or stylesheet inside the head markers fails the check, because the server would drop it. (test: frontend/src/index-html.test.ts#"a script")
3. An `index.html` without exactly one pair of markers is served unchanged, with the default icon. (src: backend/internal/server/spa.go#splitShell) (test: backend/internal/server/spa_shell_test.go#TestShell_WithoutMarkersIsServedUnchanged)

## Flows

```mermaid
flowchart LR
    B[Browser] -->|GET /| S[SPAHandler]
    S -->|serveShell: head block from ShellHead| I[index.html]
    B -->|GET /theme-init.js| T[SPAHandler: file with ETag]
    B -->|GET /dashboard, any unknown path| F[SPAHandler: index.html]
    B -->|GET /api/v1/...| A[API handlers]
    I --> M[main.tsx: App]
    M --> R[router]
```

Caption: how one page load reaches the Go server and the React app. (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: frontend/src/App.tsx#App)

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

Not applicable: the frontend calls the REST API described in [[api-client-and-data]]; it defines no endpoints.

### MCP tools

Not applicable: the frontend has no MCP surface.

### UI

- `frontend/src/main.tsx` and `frontend/src/App.tsx`: the entry and the root providers.
- `frontend/index.html`: the shell page, with the head region and the theme-init script.
- `frontend/src/router.tsx`: the route table (see [[routing-and-guards]]).
- `frontend/src/components/theme/RootShell.tsx`: the root layout, with the appearance switch on pages that have no sidebar.

## Configuration

Settings keys: none. The frontend reads no `settings` value at build time.

Build aliases (`frontend/vite.config.ts`, `frontend/tsconfig.app.json`): imports in the source use `@/`, which Vite maps to `frontend/src` (the `resolve.alias` entry `@`) and TypeScript maps through the `paths` entry `@/*`. The Vite test configuration also maps `@/lib/markdownBackend` to `frontend/src/lib/markdownBackend.inthread.ts`, so unit tests run the Markdown parser on the page (see [[markdown-pipeline]]). The `resolve.alias` entry for `decode-named-character-reference` points at the package's plain `index.js` build, not its `browser` build. The Markdown parser runs in a Web Worker, which has no `document`, and the browser build needs one to decode character references, so the worker would fail on load.

Environment variables: none read by the frontend code. The Dockerfile's frontend stage uses the `node:24-alpine` image (see rule 13). The dev proxy target `http://localhost:8080` is written into `vite.config.ts`, not read from the environment. See [[env-vars]].

## Events and audit

Not applicable: the frontend raises no server events and writes no audit entries. The server audits the changes the page sends.

## Security notes

- The shell is served with a Content-Security-Policy that allows scripts from the same origin only (`script-src 'self'`). The theme script is a file for this reason; the code comment on it says so. (src: backend/internal/server/spa.go#themeInitPath) (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit)
- Ticket text is shown through React elements only; the lint ban in rule 20 is the first guard. See [[markdown-pipeline]] and [[headers-and-csp]].
- The API paths are never answered by the SPA handler (rule 17), so a fallback to `index.html` cannot hide an API route.

## Tests that pin it

- `frontend/src/index-html.test.ts#"holds the icon link and the title between them, and the rest of the head outside"`: the source page keeps the icon link and title between the markers and the charset and viewport outside.
- `frontend/src/index-html.test.ts#"has the ghd:head markers once each, in order"`: the source page carries exactly one pair of markers in order.
- `frontend/src/lint-bans.test.ts#"%s is refused"`: each banned way of writing raw HTML is refused by lint (one case per probe).
- `frontend/src/dev-proxy.test.ts#"rewrites the Origin a browser sent to the target origin"`: the dev proxy rewrites `Origin`.
- `backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ThemeInitRevalidates`: the script's ETag gives a `304` and a new script gives a new tag.
- `backend/internal/server/spa_shell_test.go#TestBuiltIndexHasMarkers`: the built copy of `index.html` has the markers.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no endpoints; the calls are in [[api-client-and-data]].
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars are read by the frontend.
- [x] C5 Rules and edge cases numbered and cited above.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Entry, root and shell files named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none govern the build. ADR-0004 governs attachments, which the frontend does not render (see [[adr-0004-attachments-download-only]]).
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: a rebuilder needs the Vite project, the `index.html` head region and markers, the `dist` embed, the Dockerfile stage, and the Go SPA handler (rules 1 to 24).

To rebuild: create a Vite React project with the dependencies in `frontend/package.json`; write `index.html` with the head markers and the theme-init script; add the `ghd-head-markers` plugin; add the dev proxy; embed `dist` in a Go package with a committed placeholder; serve it with the SPA handler rules. The proof is the lint, unit and build checks named in the tests above.

## Open questions

> [!question] The dependency list declares more Radix packages than the source imports. Only `@radix-ui/react-dialog` is imported under `frontend/src`, `frontend/e2e` or `frontend/scripts`. `@radix-ui/react-select`, `react-dropdown-menu`, `react-label`, `react-separator`, `react-slot`, `react-toast`, `react-tooltip` and `@tanstack/react-query-devtools` are declared in `frontend/package.json` (lines 21 to 30) and not imported anywhere I searched. Whether they are needed is for the owner to decide. See [[ui-components]].

> [!question] Several comments name `lib/markdownPipeline`, a file that does not exist at verified_at (886631b1). The code lives in `lib/markdownCore.ts`, `lib/markdownComponents.tsx` and `lib/markdownRunner.ts`. Found in `frontend/src/lib/markdownAllowList.ts`, `frontend/src/components/TicketText.tsx`.

> [!question] `frontend/src/index-html.test.ts` checks the markers in the source page and the Go test checks the built page. No test checks that the Go shell replaces the region on a real build. This is a check of wiring across two languages, not a behaviour one test can pin.
