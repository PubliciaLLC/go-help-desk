---
title: "Code map: backend/internal/ui"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/ui/**
  - backend/internal/server/spa.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [ui package, embedded spa code map]
---
# Code map: backend/internal/ui

`backend/internal/ui`

## Responsibility

This package embeds the compiled single-page app into the Go binary and returns it as a file system. `embed` reads the `dist` directory at build time, and `FS` returns that directory as the root of an `fs.FS`. The server serves the result for every path that is not under `/api/`, `/mcp`, `/mcp/`, `/oauth/`, `/.well-known/` or `/health`: the root mux sends those to the API, MCP and OAuth handlers and everything else to the SPA handler (see [[pkg-server]], (src: backend/internal/server/rootmux.go#NewRootMux)).

Besides the embed and the sub-directory, the package names the files the web server must never serve, even when a request asks for one by name. `RestrictedFile` reports whether the last element of a path is a restricted kind: a restricted extension, a restricted whole name (compared in lower case), or a `docker-compose*.yml` or `docker-compose*.yaml` file. It does not look at the other elements of the path; the caller checks every element for a dot (see [[pkg-server]]) (src: backend/internal/ui/restricted.go#RestrictedFile) (src: backend/internal/server/spa.go#restrictedRequest). The files were added by #735, so that the SPA handler never serves a dotfile, a dot directory or a file of a restricted kind.

## Imports

- Used: `embed`, `io/fs` (in `ui.go`); `path`, `strings` (in `restricted.go`). No internal package.
- Allowed by [[layering-and-dependencies]]: a leaf package.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `embeddedFS` | var | The embedded `dist` directory ((src: backend/internal/ui/ui.go#embeddedFS), `//go:embed dist`). |
| `FS` | func | Returns `dist` as a sub-file-system. It panics if the sub-file-system cannot be made, which the comment says only a bad build can cause (src: backend/internal/ui/ui.go#FS). |
| `restrictedExts` | var | The 15 restricted extensions, matched on the lower-cased last element with `path.Ext`: `.env`, `.pem`, `.key`, `.crt`, `.p12`, `.pfx`, `.sql`, `.db`, `.sqlite`, `.sqlite3`, `.bak`, `.log`, `.map`, `.zip`, `.gz`. The file's comment gives the reason: secrets, data, backups, logs and build internals, since a source map reveals the source the bundle was built from (src: backend/internal/ui/restricted.go#restrictedExts). |
| `restrictedNames` | var | The 8 restricted whole names, compared in lower case: `id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`, `dockerfile`, `.htpasswd`, `compose.yml`, `compose.yaml` (src: backend/internal/ui/restricted.go#restrictedNames). |
| `RestrictedFile` | func | Lower-cases `path.Base` of the argument and reports true for a restricted name, a restricted extension, or a name that starts with `docker-compose` and ends in `.yml` or `.yaml` (src: backend/internal/ui/restricted.go#RestrictedFile). |

## Who calls it

- `cmd/server/main.go` builds the root mux with `server.NewRootMux(srv, mcpHandler, server.NewSPAHandler(ui.FS(), srv.ShellHead, cfg.BaseURL))` (src: backend/cmd/server/main.go#run) (src: backend/internal/server/spa.go#NewSPAHandler).
- `server/spa.go` (`restrictedRequest`) calls `ui.RestrictedFile` on every request path, after its own check that no element of the path starts with a dot (src: backend/internal/server/spa.go#restrictedRequest). The check runs on the decoded `r.URL.Path`, split on `/`, so `..`, `/.env`, `/a/.git/config`, `/%2e%2eenv` and `/.%65nv` are all refused, and a path with a dot element is refused whether or not the file exists.
- The SPA handler answers in this order (src: backend/internal/server/spa.go#SPAHandler.ServeHTTP): (1) a path under `/api/`, `/mcp/`, `/oauth/` or `/.well-known/` is a plain 404; (2) `restrictedRequest` true is a plain 404, before the fallback and never the app shell; (3) `theme-init.js` is served with an ETag and `Cache-Control: no-cache`, or 404 when the build lacks it; (4) the root `/` is read as `index.html`; a request for `index.html`, or for a path that is not in the file system, is the app shell with the head block rewritten, when the shell has exactly one pair of markers and a head function was given; (5) without usable markers, a path that is not in the file system is answered with the raw `index.html` (`http.ServeFileFS`), and any other path by the file server. Every one of these responses carries the security headers, because `NewSPAHandler` wraps the handler in `securityHeaders` (src: backend/internal/server/security_headers.go#securityHeaders).

## Build input

- `dist/` is the output of the frontend build. The package comment says the Dockerfile runs `npm run build` in `frontend/` before the Go build. `backend/internal/ui/dist/index.html` is tracked in git at the pinned sha (`git ls-files`): it is a placeholder, 602 bytes, that says the frontend is not built. Its comment says it exists so that `//go:embed dist` resolves in a fresh checkout, because without a file there `go build ./...` and `go test ./...` fail with "pattern dist: no matching files found". A Go build without a frontend build therefore still compiles and serves that one file.
- The root `.gitignore` ignores `backend/internal/ui/dist/` except `index.html` (see its "Embedded frontend dist" comment), so the other files under `dist/` (the built assets) are not in git; the frontend build produces them.
- The release image always holds a real frontend build. `backend/Dockerfile` runs `npm ci --prefer-offline` and `npm run build` in a frontend stage (`node:24-alpine`) and copies `/frontend/dist` to `internal/ui/dist` before the Go build (`COPY --from=frontend /frontend/dist ./internal/ui/dist`). Only a plain `go build` outside Docker embeds the tracked placeholder `index.html`. [[release-process]] should state it.
- CI does the same through an artifact: the frontend job uploads `frontend/dist` as `frontend-dist`, and each Go job downloads it into `backend/internal/ui/dist` before it builds or tests (src: .github/workflows/ci.yml:150).

## Tests

- `restricted_test.go` (package `ui`) has three tests, with the helpers `badEmbedPath` and `badPaths`:
  - (test: backend/internal/ui/restricted_test.go#TestEmbeddedFilesAreServable) walks `FS()` and fails if the embedded build holds a dotfile, a dot directory, an underscore-prefixed element or a restricted name.
  - (test: backend/internal/ui/restricted_test.go#TestBadEmbedPathCatchesRestrictedNames) is a table of 28 cases over `badEmbedPath` (the dot, underscore and restricted-name rules) and `RestrictedFile`: 23 refused paths and 5 ordinary negatives (`config.yaml`, a bundle, a stylesheet, `index.html`, `favicon.svg`).
  - (test: backend/internal/ui/restricted_test.go#TestBadPathsFindsEachBadName) runs `badPaths` over an in-memory `fstest.MapFS` and checks it reports exactly the bad paths.
- The dot and underscore branches of `badEmbedPath` cannot fire on the real build: `//go:embed dist` has no `all:` prefix, so the go tool already leaves out every file and directory whose name starts with `.` or `_`. On `FS()`, only the restricted-name check can refuse a path. The dot and underscore branches would become live if the directive were changed to `all:dist`.
- The SPA handler that serves this file system is (src: backend/internal/server/spa.go#NewSPAHandler). Its restricted-path tests are in `server/spa_restricted_test.go` and run against an in-memory file system that holds real-looking secrets under the restricted names, so a 404 that still leaked the bytes would show: (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_RefusesRestrictedPaths) checks 11 paths (dotfile, dotfile with a suffix, dotfile in a directory, dot directory, traversal to a dotfile, percent-encoded dots, percent-encoded dot and name, encoded traversal, a `.pem`, a source map and an upper-case extension), each answered 404 with no app shell, no secret in the body, and `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` and a Content-Security-Policy; (test: backend/internal/server/spa_restricted_test.go#TestSPAHandler_ServesOrdinaryPaths) checks that `/`, `/index.html`, assets and a client-side route still answer 200. Its other tests are not listed in this note.
- The three tests in `restricted_test.go` run without a database or a frontend build. They were read at the pinned sha, and they were not run for this note.

## Chapters it serves

- [[runtime-and-processes]] and [[system-context]]: the one binary that serves the SPA and the API on one port.
- [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]]: the frontend build that produces `dist`.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named (`restricted_test.go`, three tests)
- [ ] Chapters linked
- [ ] The frontend build must run before `go build`; otherwise the embedded `dist` holds only the tracked `index.html`

## Open questions

None.
