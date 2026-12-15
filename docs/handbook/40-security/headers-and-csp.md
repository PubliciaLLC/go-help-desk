---
title: Security headers and CSP
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/security_headers.go
  - backend/internal/server/spa.go
  - backend/internal/server/rootmux.go
  - backend/internal/ui/restricted.go
  - backend/internal/server/oauth_server.go
  - backend/internal/server/handler_logo.go
  - backend/internal/server/handler_site_icon.go
  - frontend/scripts/csp-server.mjs
  - frontend/playwright.csp.config.ts
  - frontend/e2e-csp/**
design_sections:
  - Other protections
  - One request policy
migrations: []
openapi_tags: []
aliases: [CSP, content security policy, HSTS, security headers, e2e-csp]
---
# Security headers and CSP

One constructor, `securityHeaders(baseURL)`, sets the browser-facing security
headers on every response the process sends: the content security policy (CSP),
`nosniff`, `X-Frame-Options`, the referrer policy, HSTS on an https install, and
`Cache-Control: no-store` on the API, OAuth and MCP paths. A handler may replace the
CSP or the cache value for its own response. This note gives the exact header values,
where they are mounted, which handlers override them and why, what the frontend must
not do to stay inside the policy, and the end-to-end suite that runs the production
build under the real policy.

**Spec:** `DESIGN.md`, sections "Other protections" (security headers) and "One
request policy" (cache and transport headers). This note maps the spec to the code and
states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the headers and their values, the mount points, per-handler overrides, the OAuth
router's CORS, frontend constraints that follow from the CSP, the email preview
frame's own policy, and the CSP end-to-end suite.

Out: the request policy ([[request-policy]]); attachment download headers in full
([[attachment-download-only]]); the logo and icon upload checks
([[branding-and-site-icon]]); what the Markdown renderer may output
([[xss-and-content]]); the test suites' running instructions ([[end-to-end-and-csp-tests]]).

## Concepts

- CSP: the `Content-Security-Policy` header, which tells the browser which sources a
  page may load script, style, images and frames from.
- HSTS: `Strict-Transport-Security`, which tells the browser to use https only.
- [[glossary#BASE_URL]]: an `https://` value turns on HSTS and `Secure` cookies.

## Data

Not applicable: headers read and write no table.

## Rules

### What is set, and where

1. `securityHeaders` sets these on the response before the handler runs: the default
   CSP when the response has none yet, `X-Content-Type-Options: nosniff`,
   `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`,
   `Strict-Transport-Security: max-age=31536000` when `BASE_URL` (trimmed, any case)
   starts with `https://`, and `Cache-Control: no-store` when the path starts with
   `/api/` or `/oauth/`, or is `/mcp` or starts with `/mcp/`. (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/security_headers.go#noStorePath) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (spec: DESIGN.md, section "Other protections") (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_NoStoreOnAPI)
2. The default CSP is exactly `default-src 'self'; script-src 'self'; style-src 'self'
   'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self';
   frame-ancestors 'none'; base-uri 'none'; form-action 'self'`. It has no `worker-src`,
   no `child-src`, no `blob:` and no `unsafe-eval`. (src: backend/internal/server/security_headers.go#defaultCSP) (test: backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker)
3. `'unsafe-inline'` is allowed for styles only, because Radix, dnd-kit and the status
   colours set inline style attributes; `data:` images are allowed because the TOTP QR
   code is a `data:` URL. Scripts stay `'self'`: the frontend's `index.html` loads one external
   module script and the classic script `/theme-init.js` (rule 10), both from the same
   origin, and has no inline script and no eval. (src: backend/internal/server/security_headers.go#securityHeaders) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet)
4. The constructor is installed on all four stacks of the root mux: the `/api/` router
   (so `/health` too), the `/mcp` chain, the OAuth router (`/oauth/`, `/.well-known/`)
   and the SPA handler. A response refused by an outer layer, such as a `401` on
   `/mcp` or the `403 mfa_cleanup_required` a restricted session gets on `/api` and `/mcp`,
   carries the headers too. (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/server/server.go#Server.ProtectMCP) (src: backend/internal/server/oauth_server.go#Server.OAuthHandler) (src: backend/internal/server/spa.go#NewSPAHandler) (test: backend/internal/server/security_headers_everywhere_test.go#TestSPAHandler_CarriesTheSecurityHeaders) (test: backend/internal/server/security_headers_everywhere_test.go#TestProtectMCP_CarriesTheSecurityHeaders)
5. HSTS carries no `includeSubDomains` and no `preload`, and is sent on the SPA shell
   and MCP as well as the API. (src: backend/internal/server/security_headers.go#securityHeaders) (spec: DESIGN.md, section "Other protections") (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS)
6. The headers are set on the header map before the handler runs, not through a
   wrapping response writer, so a handler overrides a value by setting it again and
   the MCP SSE stream still flushes. (src: backend/internal/server/security_headers.go#securityHeaders) (spec: DESIGN.md, section "One request policy") (test: backend/internal/server/request_policy_test.go#TestMCPSSE_StillFlushes)

### Per-handler overrides

7. The logo file and the site icon files are served with `logoCSP`: `sandbox;
   default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'none'`,
   so bytes that pass the PNG magic check but parse as markup cannot run. (src: backend/internal/server/security_headers.go#logoCSP) (src: backend/internal/server/handler_logo.go#Server.handleServeLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_DoNotOverrideAHandlersOwnPolicy)
8. Handlers that set their own `Cache-Control`: the logo `public, max-age=300`; a site
   icon file `public, max-age=31536000, immutable` when its `?v=` names the current
   version and `no-cache` otherwise; an attachment download `private, no-cache`; the
   SPA's `index.html` `no-cache` when it is rendered with the head block (the build's
   markers are present; a build without markers is served as the file, with no
   `Cache-Control`); the web manifest `no-cache`, which replaces the `no-store` default on
   its path; `/theme-init.js` `no-cache`; the client-credentials token endpoint, the OAuth
   JSON documents (`oauthJSON`), every OAuth error (`oauthError`), the connection authorize
   redirect and the connection revoke answer `no-store` with `Pragma: no-cache`. Hashed
   build assets get no `Cache-Control` from the SPA handler (plain file serving). (src: backend/internal/server/handler_site_icon.go#Server.handleServeManifest) (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/connections.go#oauthError) (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/server/oauth_revoke.go#Server.handleConnectionRevoke) (src: backend/internal/server/handler_logo.go#Server.handleServeLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon) (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (src: backend/internal/server/oauth_metadata.go#oauthJSON) (src: backend/internal/server/spa.go#SPAHandler.serveShell) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_LogoKeepsItsCache) (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_AttachmentIsPrivateNoCache)
9. The OAuth router sends `Access-Control-Allow-Origin: *` (never with credentials)
   and `Access-Control-Expose-Headers: Retry-After, WWW-Authenticate` on every path
   except the authorize endpoint (`/oauth/authorize`, with or without a trailing slash),
   and answers a preflight `OPTIONS` with `204`,
   `GET, POST`, `Content-Type, Authorization, MCP-Protocol-Version` and a 600-second
   max age. No other stack sends CORS headers. (src: backend/internal/server/oauth_server.go#oauthCORS) (test: backend/internal/server/oauth_review_test.go#TestOAuthCORS_NotOnTheRealMCPChain)

### What the frontend must do to stay inside the policy

10. The theme is applied before first paint by a classic script file,
    `/theme-init.js`, not an inline script, because `script-src` is `'self'`.
    (test: backend/internal/server/spa_theme_init_test.go#TestSPAHandler_ServesThemeInit)
11. Markdown is formatted in a same-origin module worker, which falls under
    `script-src 'self'` because the policy has no `worker-src`. (src: frontend/src/lib/markdownBackend.ts#runFormat) (test: backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker) (test: frontend/e2e-csp/worker-under-csp.spec.ts#"the worker loads under the real CSP and formats a post")
12. The frontend makes no `Blob` and no object URL; files it saves itself (a report
    image, a CSV) are `data:` URLs on a temporary `<a download>`. No directive of the
    policy governs that download; `img-src 'self' data:` is what lets the Reports chart
    load as a `data:` image and be drawn on a canvas before the PNG is saved. (src: frontend/src/lib/saveFile.ts#saveDataUrl) (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL") (test: frontend/e2e-csp/reports-image-under-csp.spec.ts#"Download image works under the production CSP")
13. The email template HTML preview is an `iframe` with an empty `sandbox`,
    `referrerPolicy="no-referrer"` and a `srcDoc` that starts (after any doctype) with
    its own `<meta>` CSP `default-src 'none'; style-src 'unsafe-inline'; img-src
    data:` and `<base target="_blank">`. The page policy's `default-src 'self'` does
    not block a `srcdoc` frame. (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#previewDocument) (src: frontend/src/pages/admin/settings/EmailTemplatesTab.tsx#PREVIEW_CSP) (test: frontend/e2e-csp/email-template-preview.spec.ts#"the sandboxed preview is not blocked by the page policy, and runs nothing") (test: frontend/e2e/email-templates.spec.ts#"the HTML preview sandbox alone keeps a script from running")

### The CSP end-to-end proof

14. `npm run test:e2e:csp` builds the frontend and runs `frontend/e2e-csp/` under
    `playwright.csp.config.ts`, which serves `dist/` on `127.0.0.1:5199` with
    `scripts/csp-server.mjs`; that server sends a copy of the default CSP,
    `nosniff` and `X-Frame-Options: DENY`, and falls back to `index.html` for any path
    that is not a file inside `dist/`. (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy) (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"a real file inside dist is still served")
15. A Go test fails when `csp-server.mjs` does not contain the exact default CSP
    string. (test: backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy)
16. The suite has four specs: the Markdown worker, the Reports image download, the
    email preview frame, and a traversal check of the test server itself (a request for
    a sibling of `dist/` is not served; a bad percent escape is `400`). Counted by
    listing `frontend/e2e-csp/`. (test: frontend/e2e-csp/csp-server-traversal.spec.ts#"a malformed percent escape is answered 400 and the server keeps serving")

The CI pipeline does not run this suite. The frontend job in the CI workflow runs
`npm run test:e2e` (the main `e2e/` suite). No workflow file in `.github/workflows/`
names `e2e:csp`, `e2e-csp` or `playwright.csp`, so the CSP suite runs only when someone
starts `npm run test:e2e:csp` by hand. The Go test in rule 15 is the only part of the CSP
proof that CI runs. (src: .github/workflows/ci.yml:80) (src: frontend/package.json:14)

### What the SPA handler never serves

17. The SPA handler answers `404 Not Found` for a path that starts with `/api/`, `/mcp/`,
    `/oauth/` or `/.well-known/`, so those prefixes never fall back to the app shell. The
    root mux sends those prefixes to their own handlers first. (The bare `/mcp` is not in
    this list: the root mux registers it on the MCP handler.) The SPA's `/api/` and `/mcp/`
    answers are pinned by `TestShell_WhichResponsesAreRendered` (test: backend/internal/server/spa_shell_test.go#TestShell_WhichResponsesAreRendered); no test pins the SPA's answer for `/oauth/` or `/.well-known/`.
    (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP) (src: backend/internal/server/rootmux.go#NewRootMux)

18. The SPA handler answers `404 Not Found` for any request path that has an element
    starting with `.` (a dotfile or a dot directory, such as `/.env` or `/.git/config`)
    or whose last element `ui.RestrictedFile` refuses. That check runs before the
    fallback to `index.html`, so a restricted file that exists is not served and does not
    get the shell either. `RestrictedFile` refuses the extensions `.env`, `.pem`, `.key`,
    `.crt`, `.p12`, `.pfx`, `.sql`, `.db`, `.sqlite`, `.sqlite3`, `.bak`, `.log`, `.map`, `.zip`
    and `.gz`, compared in lower case; the names `id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`, `dockerfile`,
    `.htpasswd`, `compose.yml` and `compose.yaml` (compared in lower case); and any
    `docker-compose*.yml` or `docker-compose*.yaml` file. (src: backend/internal/server/spa.go#restrictedRequest) (src: backend/internal/ui/restricted.go#RestrictedFile) (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) (test: backend/internal/ui/restricted_test.go#TestBadEmbedPathCatchesRestrictedNames)

## Edge cases

1. A handler that sets `logoCSP` before writing keeps it; the default does not
   overwrite it. (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_DoNotOverrideAHandlersOwnPolicy)
2. An unauthenticated `POST /mcp/`: `401` with CSP, `DENY` and `nosniff`. (test: backend/internal/server/security_headers_everywhere_test.go#TestProtectMCP_CarriesTheSecurityHeaders)
3. A client-side route such as `/admin/users` and an unknown path `/does/not/exist`:
   both get the shell with every header. (test: backend/internal/server/security_headers_everywhere_test.go#TestSPAHandler_CarriesTheSecurityHeaders)
4. `BASE_URL=http://localhost:8080`: no HSTS anywhere. (test: backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS)
5. Hostile Markdown under the real CSP still degrades to plain text with the note.
   (test: frontend/e2e-csp/worker-under-csp.spec.ts#"hostile input still degrades to plain text under the CSP")

## Flows

```mermaid
flowchart LR
    req["Request"] --> mux{"Root mux"}
    mux -->|"/api/, /health"| api["router: ... securityHeaders ... handler"]
    mux -->|"/mcp, /mcp/"| mcp["ClientAddress, securityHeaders, ... MCP handler"]
    mux -->|"/oauth/, /.well-known/"| oa["ClientAddress, securityHeaders, ..., oauthCORS"]
    mux -->|"other"| spa["securityHeaders, SPA handler"]
    api --> h["handler may Set its own CSP or Cache-Control"]
    mcp --> h
    oa --> h
    spa --> h
```

Where `securityHeaders` sits on each stack; the handler runs after it and may replace
two of its values. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/security_headers.go#securityHeaders)

## Interfaces

### REST

Every route carries the headers (rule 4). Overrides are listed in rules 7 and 8.

### MCP tools

The `/mcp` chain carries the headers (rule 4).

### UI

`frontend/index.html` (loads `/theme-init.js`), `frontend/src/lib/markdown.worker.ts`,
`frontend/src/lib/saveFile.ts`, `frontend/src/pages/admin/settings/EmailTemplatesTab.tsx`
(the preview frame). See [[theme-and-no-flash]] and [[markdown-pipeline]].

## Configuration

- `BASE_URL`: `https://` turns on HSTS. See [[env-vars]].
- No setting changes the policy.

## Events and audit

Not applicable: headers raise no events.

## Security notes

- `frame-ancestors 'none'` and `X-Frame-Options: DENY` stop another site framing the
  admin screens.
- The CSP is a backstop for injected script on the HTML pages; the first line of
  defence is that the renderer never outputs markup from user text ([[xss-and-content]]).
- The site-wide policy is not used to render attachments: they are download-only
  ([[attachment-download-only]], [[adr-0004-attachments-download-only]]).
- No `Permissions-Policy` or `Cross-Origin-*` header is set anywhere in the backend
  (grep of non-test Go code at the pinned sha).

## Tests that pin it

- `backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet`: the header values (DB-free).
- `backend/internal/server/security_headers_worker_test.go#TestDefaultCSP_AllowsTheSameOriginMarkdownWorker`: no `blob:`, no `unsafe-eval`, scripts `'self'` (DB-free).
- `backend/internal/server/security_headers_worker_test.go#TestFrontendCSPServerCopiesTheRealPolicy`: the e2e server's copy (DB-free).
- `backend/internal/server/security_headers_everywhere_test.go#TestSPAHandler_CarriesTheSecurityHeaders`: the SPA shell (DB-free).
- `backend/internal/server/request_policy_test.go#TestSecurityHeaders_HSTSOnlyForHTTPS`: HSTS on every stack.
- `backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths`: dotfiles, dot directories, encoded traversal, restricted extensions and the source map get `404` with the headers and none of the file bytes (DB-free).
- `backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable`, `#TestBadEmbedPathCatchesRestrictedNames` and `#TestBadPathsFindsEachBadName`: no embedded file is a restricted name (DB-free).

## Rebuild checklist

- [ ] C1 n/a: no table
- [ ] C2 every route covered; overrides listed
- [ ] C3 the `/mcp` chain covered
- [ ] C4 `BASE_URL` linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events
- [ ] C7 frontend files named
- [ ] C8 pinning tests named
- [ ] C9 [[adr-0004-attachments-download-only]] linked
- [ ] C10 open questions flagged
- [ ] C11 exact header values stated here
- [ ] A rebuild answers: the exact default CSP; `logoCSP` on the logo and icon files; HSTS only on https; `no-store` on `/api/`, `/oauth/`, `/mcp`; the four `e2e-csp` specs pass against the build

## Open questions

> [!question] DESIGN.md's section "Other protections" says: "Since the 1.3.0 hardening, also `Cache-Control: no-store` on every `/api/` and `/mcp` response whose handler did not choose its own (the logo keeps five minutes; attachment downloads send `private, no-cache`)". DESIGN.md's section "One request policy" says: "`Cache-Control: no-store` on every `/api/`, `/mcp` and `/oauth/` response unless the handler sets its own". The code sets it when the path starts with `/api/` or `/oauth/`, or is `/mcp` or starts with `/mcp/` (`noStorePath`). Which list is meant? (spec: DESIGN.md, section "Other protections") (spec: DESIGN.md, section "One request policy") (src: backend/internal/server/security_headers.go#noStorePath)
