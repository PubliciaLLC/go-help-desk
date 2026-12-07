---
title: Security headers and CSP review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Security headers and CSP review

Accuracy review of [[headers-and-csp]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: every numbered rule, every edge case, the diagram and the callout were traced to the code. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 27 claims checked: 24 true, 0 wrong, 3 imprecise, 0 unverifiable. Every header value in the note is the value in the code, character for character, and the mount points are right. The three imprecise items are: rule 8 reads as the full list of `Cache-Control` overrides and is not (five handlers are missing, one of them a real override of `no-store` on an `/api/` path); rule 12 credits `img-src` with allowing something `img-src` does not govern; and the SPA `no-cache` in rule 8 holds only when `index.html` carries the head markers.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: the five headers, HSTS `max-age=31536000` when `BASE_URL` trimmed and lower-cased starts `https://`, `no-store` on `/api/`, `/oauth/`, `/mcp`, `/mcp/` | TRUE | `backend/internal/server/security_headers.go#securityHeaders`, `#noStorePath`; `backend/internal/domain/auth/sessionkeys.go#SecureCookies` (`HasPrefix(ToLower(TrimSpace(baseURL)), "https://")`) | none |
| 2 | Rule 1: CSP is set only when the response has none yet | TRUE | `if h.Get("Content-Security-Policy") == ""` | none |
| 3 | Rule 2: the exact default CSP string, nine directives | TRUE | `#defaultCSP`, compared directive by directive; the same string is in `frontend/scripts/csp-server.mjs` | none |
| 4 | Rule 2: no `worker-src`, `child-src`, `blob:`, `unsafe-eval` | TRUE | the constant; `TestDefaultCSP_AllowsTheSameOriginMarkdownWorker` | none |
| 5 | Rule 3: why `'unsafe-inline'` for styles and `data:` for images | TRUE | the comment on `securityHeaders` says exactly this | none |
| 6 | Rule 4: installed on four stacks; `/health` is on the API router | TRUE | `server.go` `r.Use(securityHeaders(...))` in `buildRouter`; `ProtectMCP` return line; `oauth_server.go#Server.OAuthHandler`; `spa.go#NewSPAHandler`; `rootmux.go#NewRootMux` mounts `/health` on `srv` | none |
| 7 | Rule 4: a `401` on `/mcp` carries the headers | TRUE | `securityHeaders` is outside the auth chain in `ProtectMCP`; test body posts to `/mcp/` unauthenticated and checks `DENY` and `nosniff` | none |
| 8 | Rule 5: HSTS has no `includeSubDomains`, no `preload`; on SPA, MCP, API | TRUE | the constant; `TestSecurityHeaders_HSTSOnlyForHTTPS` checks API paths, `ProtectMCP` and the SPA | none |
| 9 | Rule 6: headers set on the map before `next`, no wrapping writer; SSE still flushes | TRUE | function body; `TestMCPSSE_StillFlushes` | none |
| 10 | Rule 7: `logoCSP` value; used by the logo and the site icon files | TRUE | `#logoCSP`; `handler_logo.go` line 243; `handler_site_icon.go` line 98 (set before the `304` branch, so a `304` carries it too) | none |
| 11 | Rule 8: logo `public, max-age=300` | TRUE | `handler_logo.go#Server.handleServeLogo` | none |
| 12 | Rule 8: icon `public, max-age=31536000, immutable` when `?v=` is the current version, else `no-cache` | TRUE | `handler_site_icon.go#Server.handleServeSiteIcon` | none |
| 13 | Rule 8: attachment `private, no-cache` | TRUE | `handler_attachments.go#Server.handleDownloadAttachment` | none |
| 14 | Rule 8: SPA `index.html` is `no-cache` | IMPRECISE | `spa.go#SPAHandler.serveShell` sets it, but `serveShell` runs only when `s.index != nil` (markers found and a head function given). Without markers the file is served by `http.ServeFileFS` with no `Cache-Control` | see fix F2 |
| 15 | Rule 8: the list of handlers that set their own `Cache-Control` | IMPRECISE (incomplete) | Grep of non-test Go for `Cache-Control` finds five more: `handler_site_icon.go#Server.handleServeManifest` (`no-cache`, on `/api/v1/branding/manifest.webmanifest`, so it replaces the `no-store` default); `spa.go#SPAHandler.ServeHTTP` for `/theme-init.js` (`no-cache` plus an `ETag`); `oauth_authorize.go#Server.handleConnectionAuthorize`, `connections.go#oauthError` and `oauth_revoke.go#Server.handleConnectionRevoke` (`no-store` with `Pragma: no-cache`) | see fix F1 |
| 16 | Rule 8: token endpoint and `oauthJSON` send `no-store` with `Pragma: no-cache` | TRUE | `handler_oauth_token.go#Server.handleOAuthToken`; `oauth_metadata.go#oauthJSON` | none |
| 17 | Rule 9: CORS values, `204` preflight, 600 s, everywhere on the OAuth router except authorize | TRUE | `oauth_server.go#oauthCORS` (the path is compared after trimming one trailing slash) | none |
| 18 | Rule 9: no other stack sends CORS | TRUE | grep of non-test Go for `Access-Control` finds `oauth_server.go` only | none |
| 19 | Rule 10: `/theme-init.js` is a classic script file | TRUE | `frontend/index.html` (`<script src="/theme-init.js">`); `spa.go#themeInitPath` | none |
| 20 | Rule 11: module worker under `script-src 'self'` | TRUE | `frontend/src/lib/markdownBackend.ts` imports `./markdown.worker?worker`; the Go test | The `src:` citation `#BUDGET_MS` proves the file, not the sentence; cite `markdownBackend.ts#runFormat` |
| 21 | Rule 12: no `Blob`, no object URL; saved files are `data:` URLs on a temporary `<a download>` | TRUE | `frontend/src/lib/saveFile.ts#saveDataUrl`; the test greps the whole frontend for `createObjectURL` and `new Blob(` | none |
| 22 | Rule 12: "which `img-src 'self' data:` allows" | IMPRECISE | `img-src` does not govern a download from an `<a download>`; no directive in this policy does. What `img-src data:` allows is the chart's SVG, loaded as a `data:` image and drawn on a canvas before the PNG is saved (`frontend/e2e-csp/reports-image-under-csp.spec.ts` comment) | see fix F3 |
| 23 | Rule 13: preview frame attributes and `PREVIEW_CSP` | TRUE | `EmailTemplatesTab.tsx#PREVIEW_CSP`, `#previewDocument`, `sandbox=""`, `referrerPolicy="no-referrer"` | none |
| 24 | Rule 14: script, port 5199, headers, `index.html` fallback | TRUE | `frontend/package.json` (`test:e2e:csp`), `playwright.csp.config.ts`, `scripts/csp-server.mjs` | none |
| 25 | Rules 15 and 16: the Go drift test; four specs | TRUE | `TestFrontendCSPServerCopiesTheRealPolicy`; `ls frontend/e2e-csp` gives four files | none |
| 26 | Callout: no workflow runs the CSP suite | TRUE at the pin and on `origin/v1.3.0-beta` (203c9bd1, after #722) | grep of `.github/` at both commits for `e2e:csp`, `e2e-csp`, `playwright.csp`: nothing. `ci.yml` lines 69, 72, 80 run lint, `npm test`, `npm run test:e2e` at both | Say which commit: add "at the pinned sha and on the target branch after #722" |
| 27 | Security notes: no `Permissions-Policy` or `Cross-Origin-*` header | TRUE | grep of non-test Go under `backend/` | none |

Edge cases 1 to 5: all TRUE against the cited test bodies (`/admin/users` and `/does/not/exist` are the two paths in `TestSPAHandler_CarriesTheSecurityHeaders`; `http://localhost:8080` gives no HSTS).

## Citations

Every `src:` and `test:` path and symbol exists (the checker confirms). Two citations do not carry their sentence: rule 11's `#BUDGET_MS` (claim 20) and rule 2's worker test, which pins four properties of the policy but not the exact string (the drift test in rule 15 is the one that pins the string, against the copy).

## Diagram

Correct. `NewRootMux` routes `/mcp` and `/mcp/`, `/api/` and `/health`, `/.well-known/` and `/oauth/`, and everything else as drawn. On the API router `securityHeaders` is fifth (after `ClientAddress`, `RequestID`, `jsonRecoverer`, `requestLogger`); on MCP and OAuth it is second. The diagram's "..." hides that difference without stating anything false.

## Gaps a rebuilder would have to guess

1. The full list of `Cache-Control` overrides (claim 15).
2. Hashed build assets get no `Cache-Control` from the SPA handler (plain `http.FileServer`).
3. `/theme-init.js`: `Content-Type: text/javascript; charset=utf-8`, an `ETag` of the first 8 bytes of its SHA-256, and a `404` when the build lacks it.
4. The SPA handler answers `404` for `/api/`, `/mcp/`, `/oauth/` and `/.well-known/` paths that reach it.

## Disagreement between DESIGN.md and the code

DESIGN.md "Other protections" says `no-store` is set "on every `/api/` and `/mcp` response"; `noStorePath` and DESIGN.md "One request policy" both add `/oauth/`. The code follows "One request policy". The note states the code's behaviour and does not flag the difference.

## Required fixes

- **F1 (rule 8).** Old: "the client-credentials token endpoint and the OAuth JSON documents (`oauthJSON`) `no-store` with `Pragma: no-cache`." New: "the web manifest `no-cache`; `/theme-init.js` `no-cache`; the client-credentials token endpoint, the OAuth JSON documents (`oauthJSON`), every OAuth error (`oauthError`), the authorize redirect and the revoke answer `no-store` with `Pragma: no-cache`." Add the three `src:` citations named in claim 15.
- **F2 (rule 8).** Old: "the SPA's `index.html` `no-cache`". New: "the SPA's `index.html` `no-cache` when it is rendered with the head block (the build's markers are present); a build without markers is served as the file, with no `Cache-Control`".
- **F3 (rule 12).** Old: "are `data:` URLs on a temporary `<a download>`, which `img-src 'self' data:` allows." New: "are `data:` URLs on a temporary `<a download>`; no directive of the policy governs that download. `img-src 'self' data:` is what lets the Reports chart be loaded as a `data:` image and drawn on a canvas first."
- **F4 (callout).** Name the commits the CI statement holds at (claim 26).
- **F5.** Flag the DESIGN.md difference above as a `[!question]`.

## What I could not check

The four Playwright specs were read, not run. `TestSecurityHeaders_NoStoreOnAPI`, `_LogoKeepsItsCache`, `_AttachmentIsPrivateNoCache`, `_HSTSOnlyForHTTPS` and `TestMCPSSE_StillFlushes` need the database and were read, not run.
