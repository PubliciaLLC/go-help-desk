---
title: "Code map: backend/internal/version"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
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

- `internal/server/server.go` puts `version.Version` under the `"version"` key of the site configuration response (src: backend/internal/server/server.go#Server.handleGetSiteConfig).
- `internal/server/handler_admin_settings.go` passes it to the update check's `Notice` inside the security-warnings handler (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings).
- `internal/mcp/server.go` uses it as the MCP server's version when it is created (src: backend/internal/mcp/server.go#New).

## Tests

- (test: backend/internal/version/version_test.go#TestVersion_MatchesTheLatestTag): runs `git tag --list "v*" --sort=-v:refname`, takes the newest release tag with `latestRelease`, and fails when that tag is ahead of `Version`. Version components are compared as numbers, so `1.10.0` is newer than `1.9.0` (src: backend/internal/version/version_test.go#isNewer). Only a tag of the form `vX.Y.Z` is a release (src: backend/internal/version/version_test.go#releaseTag): a prerelease tag such as `v1.3.0-rc.1` never decides the version, because `isNewer("1.3.0", "1.3.0-rc.1")` is false and a correct constant would fail against it (src: backend/internal/version/version_test.go#latestRelease). The test skips when git is unavailable, and when the checkout holds no release tag at all (a fork that did not copy the tags, a shallow clone), with a message telling the reader to run `git fetch --tags`. A tag that is ahead of the constant fails everywhere. The `backend` and `coverage` jobs of `.github/workflows/ci.yml` fetch the `v*` tags after checkout (`git fetch --no-tags --depth=1 origin "+refs/tags/v*:refs/tags/v*"`), so the comparison runs there. It does not fail when `Version` is ahead of the tags, which the test says is the normal state between a bump and a tag.
- (test: backend/internal/version/version_test.go#TestLatestRelease) pins `latestRelease` with four table cases: a prerelease sorts before its release, a newer prerelease does not decide, a list holding only a prerelease yields no release, and an empty list yields none.
- (test: backend/internal/version/version_test.go#TestVersion_IsNotAPlaceholder) `Version` does not contain `dev` and is not `0.0.0`.

All three tests run without a database. They were read at the pinned sha, and they were not run for this note.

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

> [!question] The package comment (`version/version.go`) and `CONTRIBUTING.md` (the build command under its build section) show an override with `go build -ldflags "-X ...internal/version.Version=..."`. The comment on the variable says no build overrides it, "not backend/Dockerfile, not the CI image job", and calls the `-ldflags` description out of date. The Dockerfile has no `ldflags` (`backend/Dockerfile`), and the CI workflow does not pass one either. `scripts/screenshots.sh` does pass `-ldflags -X ...Version=...` when it builds the server for the screenshot rig. So the variable comment is right about the release build and wrong about the scripts and CONTRIBUTING. Recorded; not decided here.
