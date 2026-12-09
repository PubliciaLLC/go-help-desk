---
title: "Code map: backend/internal/ui"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/ui/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [ui package, embedded spa code map]
---
# Code map: backend/internal/ui

`backend/internal/ui`

## Responsibility

This package embeds the compiled single-page app into the Go binary and returns it as a file system. `embed` reads the `dist` directory at build time, and `FS` returns that directory as the root of an `fs.FS`. The server serves the result for every path that is not under `/api/`, `/mcp`, `/oauth/`, `/.well-known/` or `/health` (see [[pkg-server]], (src: backend/internal/server/rootmux.go#NewRootMux)).

Besides the embed and the sub-directory, the package names the files the web server must never serve, even when a request asks for one by name. `RestrictedFile` reports whether the last element of a path is a restricted kind: a restricted extension, a restricted whole name (compared in lower case), or a `docker-compose*.yml` or `docker-compose*.yaml` file. It does not look at the other elements of the path; the caller checks every element for a dot (see [[pkg-server]]). (in `restricted.go`)

## Imports

- Used: `embed`, `io/fs` (in `ui.go`); `path`, `strings` (in `restricted.go`). No internal package.
- Allowed by [[layering-and-dependencies]]: a leaf package.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `embeddedFS` | var | The embedded `dist` directory ((src: backend/internal/ui/ui.go#embeddedFS), `//go:embed dist`). |
| `FS` | func | Returns `dist` as a sub-file-system. It panics if the sub-file-system cannot be made, which the comment says only a bad build can cause (src: backend/internal/ui/ui.go#FS). |
| `restrictedExts` | var | The restricted extensions: `.env`, `.pem`, `.key`, `.crt`, `.p12`, `.pfx`, `.sql`, `.db`, `.sqlite`, `.sqlite3`, `.bak`, `.log`, `.map`, `.zip`, `.gz` (in `restricted.go`). |
| `restrictedNames` | var | The restricted whole names, compared in lower case: `id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`, `dockerfile`, `.htpasswd`, `compose.yml`, `compose.yaml` (in `restricted.go`). |
| `RestrictedFile` | func | Reports whether the last element of a path is a restricted name, a restricted extension, or a `docker-compose*.yml` or `docker-compose*.yaml` file (in `restricted.go`). |

## Who calls it

- `cmd/server/main.go` passes `ui.FS()` to `server.NewSPAHandler` (line 538).
- `server/spa.go` (`restrictedRequest`) calls `ui.RestrictedFile` on every request path, after its own check of every element for a leading dot (`restrictedRequest` in `spa.go`, added with this note's branch).

## Build input

- `dist/` is the output of the frontend build. The package comment says the Dockerfile runs `npm run build` in `frontend/` before the Go build. `backend/internal/ui/dist/index.html` is tracked in git at the pinned sha (`git ls-files`), which means a Go build without a frontend build still compiles and serves that one file.
- The other files under `dist/` (the built assets) are not in git at the pinned sha; the frontend build produces them. 
- The release image always holds a real frontend build. `backend/Dockerfile` runs `npm ci` and `npm run build` in a frontend stage and copies `/frontend/dist` to `internal/ui/dist` before the Go build (lines 48, 51 and 69). Only a plain `go build` outside Docker embeds the tracked placeholder `index.html`. [[release-process]] should state it.

## Tests

- `restricted_test.go` (package `ui`) has three tests:
  - `TestEmbeddedFilesAreServable` walks `FS()` and fails if the embedded build holds a dotfile, a dot directory, an underscore-prefixed element or a restricted name.
  - `TestBadEmbedPathCatchesRestrictedNames` is a table over `badEmbedPath` (the dot, underscore and restricted-name rules) and `RestrictedFile`, with ordinary paths as negatives.
  - `TestBadPathsFindsEachBadName` runs `badPaths` over an in-memory `fstest.MapFS` and checks it reports exactly the bad paths.
- The dot and underscore branches of `badEmbedPath` cannot fire on the real build: `//go:embed dist` has no `all:` prefix, so the go tool already leaves out every file and directory whose name starts with `.` or `_`. On `FS()`, only the restricted-name check can refuse a path. The dot and underscore branches would become live if the directive were changed to `all:dist`.
- The SPA handler that serves this file system is (src: backend/internal/server/spa.go#NewSPAHandler). Its restricted-path tests are in `server/spa_restricted_test.go`: `TestSPAHandler_RefusesRestrictedPaths` and `TestSPAHandler_ServesOrdinaryPaths`. Its other tests are not listed in this note.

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
