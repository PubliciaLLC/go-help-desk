---
title: "Code map: backend/internal/version"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/version/**
design_sections:
  - "Update check (opt-in, #170)"
migrations: []
openapi_tags: []
aliases: [version package]
---
# Code map: backend/internal/version

`backend/internal/version`

## Responsibility

This package holds one value, `Version`, the application version string. The server reports it in `GET /api/v1/site`, as the MCP server's implementation version (the name is the fixed string `go-help-desk`), and as the version the update check compares a release against. The package has no logic.

## Imports

- Used: none. The file imports nothing.
- Allowed by [[layering-and-dependencies]]: a leaf package.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Version` | var | The version string, `"1.3.0"` at the pinned sha (src: backend/internal/version/version.go#Version). |

## Who calls it

- `internal/server/server.go` puts `version.Version` in the site configuration response ((src: backend/internal/server/server.go#Server.handleGetSiteConfig), the `"version"` key).
- `internal/server/handler_admin_settings.go` passes it to the update check's `Notice` inside the security-warnings handler (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings).
- `internal/mcp/server.go` uses it as the MCP server's version when it is created (src: backend/internal/mcp/server.go#New).

## Tests

- (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag): runs `git tag --list "v*"` and fails when the newest tag is ahead of `Version`. Version components are compared as numbers, so `1.10.0` is newer than `1.9.0` (src: backend/internal/version/version_test.go#isNewer). It compares only release tags, `vX.Y.Z`: a prerelease tag such as `v1.3.0-rc.1` is not compared, because the constant would fail against it. It skips when git is unavailable or no release tag exists, except under `CI=true`, where either is a failure. The CI jobs that run the Go tests fetch the release tags after checkout, so the comparison runs there. It does not fail when `Version` is ahead of the tags, which the test says is the normal state between a bump and a tag.
- (test: backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder) `Version` does not contain `dev` and is not `0.0.0`.

Both tests run without a database. They were read, and they were not run for this note.

## Chapters it serves

- [[update-check]]: the notice the version feeds.
- [[release-process]]: how the constant is kept in step with the tag.
- [[settings]]: the site response that reports the version.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The release process must bump `Version` before the tag (the test pins this)

## Open questions

> [!question] The package comment (`version/version.go`, lines 1-5) and `CONTRIBUTING.md` (a build command at line 79) show an override with `go build -ldflags "-X ...internal/version.Version=..."`. The comment on the variable (lines 8-19) says no build overrides it, "not backend/Dockerfile, not the CI image job", and calls the `-ldflags` description out of date. The Dockerfile has no `ldflags` (`backend/Dockerfile`). `scripts/screenshots.sh` does pass `-ldflags -X ...Version=...` when it builds the server for the screenshot rig. So the variable comment is right about the release build and wrong about the scripts and CONTRIBUTING. Recorded; not decided here.

The test compares against the tags in the local clone. A shallow clone without tags fails it under `CI=true` and skips it elsewhere. The `backend` and `coverage` jobs in `.github/workflows/ci.yml` fetch the release tags after checkout, so the check runs in CI.
