---
title: "Review: frontend-architecture"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: frontend-architecture

Accuracy review of [[frontend-architecture]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 20 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

The bootstrap, the build, the embed and the SPA handler are as the note says. One list is short by one entry (the lint ban), three citations name a symbol that does not hold the fact, and the Vite aliases a rebuilder needs are missing.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `index.html` loads `/theme-init.js` as a classic script after the two theme metas and before the module script (rule 1) | TRUE | `frontend/index.html`: the two metas, then `<script src="/theme-init.js">` in the head, then `<script type="module" src="/src/main.tsx">` in the body. | none |
| 2 | The entry renders `App` into `#root` inside `StrictMode` (rule 2) | TRUE | `frontend/src/main.tsx`. The citation names `App.tsx#App`, which does not hold this fact; `main.tsx` has no declared symbol to cite. | Say in the sentence that the file is `frontend/src/main.tsx`. |
| 3 | One `QueryClient` with `retry: 1` and `staleTime: 30_000` (rule 3) | TRUE | `App.tsx#queryClient`. | none |
| 4 | `App` mounts `ThemeController`, `RouterProvider`, `ReauthDialog`, in that order (rule 4) | TRUE | `App.tsx#App`, inside `QueryClientProvider`. | none |
| 5 | The router is one exported object from one root route whose component is `RootShell` (rule 5) | TRUE | `router.tsx`: `createRootRoute({ component: RootShell })`, `export const router`. | none |
| 6 | The build is `tsc -b` then `vite build`, at `package.json` line 8 (rule 6) | TRUE | Line 8 is `"build": "tsc -b && vite build"`. | none |
| 7 | `ghd-head-markers` fails the build for missing, duplicated or out-of-order markers, or anything but the icon link and title inside (rule 7) | TRUE | `vite.config.ts#ghdHeadMarkers` (`apply: 'build'`, `order: 'post'`); `headMarkers.ts#headMarkersProblem`. | none |
| 8 | The server replaces the marked region on each request and answers the shell `Cache-Control: no-cache` (rules 9, 10) | TRUE | `spa.go#SPAHandler.serveShell`. Holds only when the markers were found and a head function was given; edge case 3 covers the other case. | none |
| 9 | The dev server forwards `/api`, `/mcp`, `/oauth`, `/.well-known` to `http://localhost:8080` and rewrites a present `Origin` (rules 11, 12) | TRUE | `vite.config.ts` `server.proxy`; `devProxy.ts#devProxy` (`if (req.getHeader('origin')) req.setHeader('origin', origin)`). | none |
| 10 | Docker: a Node stage (`npm ci`, `npm run build`), then a copy to `internal/ui/dist`; lines 44 and 69 (rule 13) | TRUE | Line 44 is `FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend`; line 69 is `COPY --from=frontend /frontend/dist ./internal/ui/dist`. The command is `npm ci --prefer-offline`. | none |
| 11 | The binary embeds `dist` and serves the sub-filesystem (rule 14) | TRUE | `ui.go`: `//go:embed dist`, `fs.Sub(embeddedFS, "dist")`. | none |
| 12 | A placeholder `backend/internal/ui/dist/index.html` is committed (rule 15) | TRUE | `git ls-files backend/internal/ui/dist` lists only `index.html`; its comment says the embed fails without it. | none |
| 13 | An existing file is served as it is; any other path gets `index.html`; `/api/`, `/mcp/`, `/oauth/`, `/.well-known/` are `404` (rules 16, 17) | TRUE | `spa.go#SPAHandler.ServeHTTP`. | none |
| 14 | `/theme-init.js` has a content ETag and `no-cache`; a build without it answers `404` (rule 18) | TRUE | `ServeHTTP`: `sha256` of the body, first 8 bytes in hex, `Cache-Control: no-cache`, `http.NotFound` when the read fails. | none |
| 15 | The lint configuration bans `dangerouslySetInnerHTML`, `allowDangerousHtml`, `rehype-raw`, `hast-util-raw`, `innerHTML`, `outerHTML`, `insertAdjacentHTML` and `document.write` (rule 20) | IMPRECISE | `eslint.config.js` also bans `document.writeln`, and switches `no-restricted-properties` off for `**/*.test.{ts,tsx}` and `e2e/**/*.ts`. The list reads as complete and is not. | See fix 1. |
| 16 | Stack: React 19, Vite 8, TypeScript 5.9, Tailwind 4, Vitest 5 (rule 22) | TRUE | `package.json`: `react ^19.2.4`, `vite ^8.0.16`, `typescript ~5.9.3`, `tailwindcss ^4.2.2`, `vitest ^5.0.0`. Lines 29 and 78 are `@tanstack/react-query` and `vite`: they bracket the list, they do not hold every version. | none |
| 17 | Unit tests run in jsdom with `src/test/setup.ts` loaded first (rule 23) | TRUE | `vite.config.ts` `test` block: `environment: 'jsdom'`, `setupFiles: ['./src/test/setup.ts']`. The cited test only pins the DOM environment. | none |
| 18 | The frontend stage image is `node:24-alpine`; no environment variable is read by the frontend code (Configuration) | TRUE | Dockerfile line 44. No `import.meta.env` or `process.env` under `frontend/src` outside tests. | none |
| 19 | The CSP is `script-src 'self'`, which is why the theme script is a file (Security notes) | TRUE | `security_headers.go` line 67; the comment above `spa.go#themeInitPath`. | none |
| 20 | Only `@radix-ui/react-dialog` is imported; seven other Radix packages and the query devtools are declared at `package.json` lines 21 to 30 and unused (Open questions) | TRUE | Six import lines, all `@radix-ui/react-dialog`. Lines 21 to 28 are the eight Radix packages, line 30 the devtools. | none |

## Gaps a rebuilder would have to guess

- The `@` path alias (`vite.config.ts` `resolve.alias`, and `paths` in `tsconfig.app.json`). Every import in the source uses it; the note never states it.
- The alias of `decode-named-character-reference` to its plain build. Without it the Markdown worker dies on load (the comment in `vite.config.ts` says so). Neither this note nor [[markdown-pipeline]] states it.
- The test-only alias of `@/lib/markdownBackend` to `markdownBackend.inthread.ts`, `restoreMocks: true`, and `testTimeout: 15000`.
- `optimizeDeps.include` (30 entries) and why it is there (a cold dev server reloads the page mid-test).
- The other files in `frontend/public/` (`favicon.svg`, `icons.svg`, `robots.txt`). `code_sources` names the folder; the note names only `theme-init.js`.
- The allowed icon relations inside the head region: `icon`, `shortcut`, `apple-touch-icon` (`headMarkers.ts#ICON_RELS`).
- The frontend area checklist asks for a code-map note per top-level `frontend/src/` folder. `hooks`, `assets`, `styles` and `test` have none yet (`fe-hooks` and `fe-misc` are decided but not written). Not this note's defect; recorded here because this note is the area's entry point.

## Diagram check

Both flowcharts match the code. First: `/`, an unknown path and `index.html` by name all reach `serveShell`; `/theme-init.js` is its own branch; `/api/...` never reaches the SPA handler's file path. Second: `tsc -b`, `vite build`, the marker check as a post transform of `index.html`, then the Docker copy and the embed. One nit: the first diagram labels the fallback box `index.html` where the code serves the rewritten shell, which the edge label already says.

## Required fixes

1. Rule 20, old: `` `innerHTML`, `outerHTML`, `insertAdjacentHTML` and `document.write`. `` New: `` `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write` and `document.writeln`. Test files and `e2e/` may read the DOM properties (`no-restricted-properties` is off there); the other bans still apply to them. ``
2. Edge case 2: the cited title `"what may sit between the markers"` is a `describe`, not a test. Cite a test that pins it; the refusing table is the `it.each` whose rows start with `a script`.
3. Add a rule for the `@` alias and one for the `decode-named-character-reference` alias (see Gaps).

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- `TestSPA_RefusesOAuthPaths`, `TestSPAHandler_CarriesTheSecurityHeaders` and `TestBuiltIndexHasMarkers` were located by name only; their bodies were not read.
- `npm run build` was not run.
