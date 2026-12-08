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

The package has no logic beyond the embed and the sub-directory.

## Imports

- Used: `embed`, `io/fs`. No internal package.
- Allowed by [[layering-and-dependencies]]: a leaf package.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `embeddedFS` | var | The embedded `dist` directory ((src: backend/internal/ui/ui.go#embeddedFS), `//go:embed dist`). |
| `FS` | func | Returns `dist` as a sub-file-system. It panics if the sub-file-system cannot be made, which the comment says only a bad build can cause (src: backend/internal/ui/ui.go#FS). |

## Who calls it

- `cmd/server/main.go` passes `ui.FS()` to `server.NewSPAHandler` (line 538).

## Build input

- `dist/` is the output of the frontend build. The package comment says the Dockerfile runs `npm run build` in `frontend/` before the Go build. `backend/internal/ui/dist/index.html` is tracked in git at the pinned sha (`git ls-files`), which means a Go build without a frontend build still compiles and serves that one file.
- The other files under `dist/` (the built assets) are not in git at the pinned sha; the frontend build produces them. 
- The release image always holds a real frontend build. `backend/Dockerfile` runs `npm ci` and `npm run build` in a frontend stage and copies `/frontend/dist` to `internal/ui/dist` before the Go build (lines 48, 51 and 69). Only a plain `go build` outside Docker embeds the tracked placeholder `index.html`. [[release-process]] should state it.

## Tests

- No test file in this package. `go list` reports zero `_test.go` files for `internal/ui`.
- The SPA handler that serves this file system is (src: backend/internal/server/spa.go#NewSPAHandler). Its tests are in `server` and are not listed in this note.

## Chapters it serves

- [[runtime-and-processes]] and [[system-context]]: the one binary that serves the SPA and the API on one port.
- [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]]: the frontend build that produces `dist`.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named (none in this package)
- [ ] Chapters linked
- [ ] The frontend build must run before `go build`; otherwise the embedded `dist` holds only the tracked `index.html`

## Open questions

None.
